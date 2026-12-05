// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

// Package githubrate is a standalone, budget-aware GitHub API rate
// controller. It paces requests against GitHub's primary (reserve +
// adaptive pacing) and secondary (Retry-After / abuse) rate limits,
// tracking core, GraphQL and REST-search budgets independently, so a
// long-running collection slows down smoothly instead of sprinting to a
// stall.
//
// The package is stdlib-only by design (no go.sum) and never shells out to
// `gh` or issues an HTTP request itself: a caller with a `gh` CLI supplies
// a StatusSource that execs `gh api rate_limit`; a caller with a raw HTTP
// client observes headers directly via Controller.ObserveHeaders. The pacing
// rules below are the extraction's behaviour-preservation contract: the
// observation each rule rests on is stated where the rule appears.
package githubrate

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Settings holds the tunable budget-management parameters. DefaultSettings
// reproduces the constants tools/update-deployment-issues/main.go carried
// before this extraction.
type Settings struct {
	// PrimaryReserve is the number of requests held back from the
	// primary budget as a safety margin.
	PrimaryReserve int
	// ReadMinInterval is the floor spacing between consecutive
	// read-only requests on the same resource.
	ReadMinInterval time.Duration
	// MutativeMinInterval is the floor spacing between consecutive
	// mutating requests on the same resource.
	MutativeMinInterval time.Duration
	// SecondaryRetryDelay is the fixed backoff used when a secondary
	// (abuse) rate limit is hit with no explicit Retry-After value.
	SecondaryRetryDelay time.Duration
	// ResetPadding is added to the time remaining until a budget resets,
	// so pacing/backoff decisions land safely after the actual reset
	// rather than exactly on it.
	ResetPadding time.Duration
	// StatusRefreshInterval is the number of requests after which the
	// cached rate-budget snapshot is refreshed unconditionally.
	StatusRefreshInterval int
	// StatusStaleAfter is the age after which the cached rate-budget
	// snapshot is refreshed unconditionally.
	StatusStaleAfter time.Duration
}

// DefaultSettings returns the constants preserved from
// tools/update-deployment-issues/main.go's gitHub* constants:
// PrimaryReserve 100, ReadMinInterval 250ms, MutativeMinInterval 1s,
// SecondaryRetryDelay 1m, ResetPadding 2s, StatusRefreshInterval 50
// requests, StatusStaleAfter 30s.
func DefaultSettings() Settings {
	return Settings{
		PrimaryReserve:        100,
		ReadMinInterval:       250 * time.Millisecond,
		MutativeMinInterval:   1 * time.Second,
		SecondaryRetryDelay:   1 * time.Minute,
		ResetPadding:          2 * time.Second,
		StatusRefreshInterval: 50,
		StatusStaleAfter:      30 * time.Second,
	}
}

// Clock abstracts time so the Controller is deterministically testable
// with no real sleeps.
type Clock interface {
	Now() time.Time
	Sleep(time.Duration)
}

type realClock struct{}

func (realClock) Now() time.Time        { return time.Now() }
func (realClock) Sleep(d time.Duration) { time.Sleep(d) }

// DefaultClock returns the real wall-clock/time.Sleep-backed Clock.
// Production callers never need any other Clock; tests inject a fake one.
func DefaultClock() Clock { return realClock{} }

// Resource identifies which independent GitHub rate budget a request
// consumes.
type Resource string

const (
	// ResourceCore is the ordinary REST budget, shared by reads and mutations.
	ResourceCore Resource = "core"
	// ResourceGraphQL is the GraphQL points budget, metered apart from the REST core budget.
	ResourceGraphQL Resource = "graphql"
	// ResourceSearch is the search quota, which GitHub meters separately and far more tightly.
	ResourceSearch Resource = "search"
)

// Status is one point-in-time snapshot of a resource's rate budget.
type Status struct {
	Limit     int
	Remaining int
	ResetAt   time.Time
	CheckedAt time.Time
}

// StatusSource fetches the current core and GraphQL rate budgets. This
// package never shells out to `gh` or issues an HTTP request itself to
// obtain one -- the production implementation lives at the caller (e.g.
// tools/update-deployment-issues's ghRateLimitStatusSource, which execs
// `gh api rate_limit` and decodes its caller-specific JSON shape).
//
// The three-value shape is deliberately unchanged (an earlier decision
// D1). What differs is how a zero GraphQL Status is interpreted:
//
//   - default Controllers (githubrate.New without
//     WithGraphQLObservationOnly) treat a zero/missing GraphQL Status as an
//     error. tools/update-deployment-issues keeps this path so its budget
//     never silently floors;
//   - observation-only Controllers (report-history) treat a zero GraphQL
//     Status as "the source has no opinion"; GraphQL is paced from the
//     authoritative in-response rateLimit block (Controller.ObserveGraphQL),
//     with response headers usable only until the first block, and a
//     one-successful-response allowance before the first observation.
type StatusSource interface {
	FetchRateStatus() (core, graphQL Status, err error)
}

// Option configures a Controller at construction time.
type Option func(*Controller)

// WithLogger directs the Controller's operator-visible progress lines to w
// instead of the default os.Stderr.
func WithLogger(w io.Writer) Option {
	return func(c *Controller) { c.logger = w }
}

// WithClock overrides the Controller's Clock. Production callers never
// need this; it exists so tests can run deterministically with no real
// sleeps.
func WithClock(clock Clock) Option {
	return func(c *Controller) { c.clock = clock }
}

// Controller paces GitHub API requests against the primary (reserve +
// adaptive pacing) and secondary (Retry-After / abuse) rate limits,
// tracking the core, GraphQL and REST-search budgets -- and the per-resource
// request spacing -- independently. The zero value is not usable; construct
// with New. A *Controller is safe for concurrent use.
type Controller struct {
	mu sync.Mutex

	settings Settings
	source   StatusSource
	clock    Clock
	logger   io.Writer

	coreStatus    Status
	graphQLStatus Status
	searchStatus  Status
	requestCount  int

	// GraphQL observation state. graphQLObservationOnly is the
	// opt-in report-history mode; graphQLBlockObserved marks that the
	// authoritative in-response block has been seen, after which neither a
	// source snapshot nor response headers may overwrite it;
	// graphQLHeaderObserved marks that a usable response-header fallback has
	// been seen; GraphQLUsage.ConsecutiveUnobserved bounds staleness and
	// initial blindness.
	graphQLObservationOnly bool
	graphQLBlockObserved   bool
	graphQLHeaderObserved  bool
	graphQLUsage           GraphQLUsage

	lastRequestAt map[Resource]time.Time
	decisions     []Decision
}

// New builds a Controller. source supplies fresh rate-budget snapshots on
// demand; opts may override the logger or clock (the clock override is for
// deterministic tests only -- production callers never need it).
func New(settings Settings, source StatusSource, opts ...Option) *Controller {
	c := &Controller{
		settings:      settings,
		source:        source,
		clock:         DefaultClock(),
		logger:        os.Stderr,
		lastRequestAt: make(map[Resource]time.Time),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// BeforeRequest must be called before issuing a request of kind. It blocks
// (via the injected Clock, so a fake clock never really sleeps) until the
// request may proceed at a pace that is sustainable for the resource's
// remaining budget, then records the pacing Decision it made.
//
// requestKind.Resource()'s two kinds that use no budget (RequestKindDirect,
// RequestKindRateLimitStatus) return immediately -- they must never be
// gated by the very budget a rate-limit-status check is querying.
func (c *Controller) BeforeRequest(kind RequestKind) error {
	resource, usesBudget := kind.Resource()
	if !usesBudget {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	status, err := c.rateStatusLocked(resource)
	if err != nil {
		return err
	}

	chosen, budgetInterval, reason := c.intervalForStatus(kind, status)
	slept := c.sleepToRespectIntervalLocked(chosen, resource)

	// Preservation trap (P-4): whenever the primary budget was at or
	// below the reserve, the pre-move behaviour always forced a refresh
	// once it finished waiting, regardless of the exact wait duration --
	// so the *next* decision is computed from the post-reset budget
	// rather than the stale pre-wait one. This is independent of
	// whether sleepToRespectIntervalLocked actually slept (it may have
	// skipped, e.g. on this resource's very first request).
	//
	// Observation-only GraphQL is the exception: its StatusSource
	// cannot supply a GraphQL opinion, so a forced refresh could only fail
	// or return a snapshot this mode deliberately ignores. Skipping it also
	// prevents a futile /rate_limit fetch on every near-reserve request.
	if status.Limit != 0 && !status.ResetAt.IsZero() && status.Remaining <= c.settings.PrimaryReserve {
		if !(c.graphQLObservationOnly && resource == ResourceGraphQL) {
			if err := c.refreshLocked(); err != nil {
				return err
			}
		}
	}

	c.recordDecisionLocked(Decision{
		At:             c.clock.Now(),
		Resource:       resource,
		Kind:           kind,
		MinInterval:    kind.MinimumInterval(c.settings),
		BudgetInterval: budgetInterval,
		ChosenInterval: chosen,
		Slept:          slept,
		Remaining:      status.Remaining,
		Limit:          status.Limit,
		ResetAt:        status.ResetAt,
		Reason:         reason,
	})

	return nil
}

// AfterRequest must be called after a request of kind completes
// successfully. It records the per-resource request timestamp used for
// spacing and advances the refresh-cadence counter. Kinds that consume no
// budget are no-ops, matching BeforeRequest.
func (c *Controller) AfterRequest(kind RequestKind) {
	resource, usesBudget := kind.Resource()
	if !usesBudget {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.lastRequestAt[resource] = c.clock.Now()
	c.requestCount++
}

// WaitForRetryAfterRateLimit is called when a request of kind has just
// failed with a rate-limit error. If retryAfter is positive, it is honoured
// as a hard stop (an explicit Retry-After value observed on a response).
// Otherwise this preserves the pre-move fallback: wait until the primary
// window resets if the primary budget is exhausted, else back off by the
// fixed secondary retry delay.
func (c *Controller) WaitForRetryAfterRateLimit(kind RequestKind, retryAfter time.Duration) error {
	resource, usesBudget := kind.Resource()
	if !usesBudget {
		return fmt.Errorf("githubrate: rate limit was hit for a request kind with no tracked rate budget")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if retryAfter > 0 {
		fmt.Fprintf(c.logger, "GitHub %s rate limit hit. Waiting %s for the requested Retry-After.\n",
			resource, retryAfter.Truncate(time.Second))
		c.clock.Sleep(retryAfter)
		c.recordDecisionLocked(Decision{
			At:             c.clock.Now(),
			Resource:       resource,
			Kind:           kind,
			ChosenInterval: retryAfter,
			Slept:          retryAfter,
			Reason:         ReasonRetryAfter,
		})
		return nil
	}

	if err := c.refreshLocked(); err != nil {
		return err
	}
	status := c.cachedStatusLocked(resource)

	waitDuration := c.settings.SecondaryRetryDelay
	reason := ReasonSecondaryBackoff
	if status.Remaining == 0 {
		if untilReset := status.ResetAt.Sub(c.clock.Now()) + c.settings.ResetPadding; untilReset > 0 {
			waitDuration = untilReset
			reason = ReasonPrimaryReset
		}
	}

	fmt.Fprintf(c.logger, "GitHub %s rate limit hit. Waiting %s for %s.\n",
		resource, waitDuration.Truncate(time.Second), reason)
	c.clock.Sleep(waitDuration)

	c.recordDecisionLocked(Decision{
		At:             c.clock.Now(),
		Resource:       resource,
		Kind:           kind,
		ChosenInterval: waitDuration,
		Slept:          waitDuration,
		Remaining:      status.Remaining,
		Limit:          status.Limit,
		ResetAt:        status.ResetAt,
		Reason:         reason,
	})
	return nil
}

// PreparePhase refreshes and logs the given resource's budget ahead of a
// labelled phase of work. It no longer blocks (the pre-move
// waitForPrimaryBudget call is deleted, not reinstated here -- see P-4):
// pacing is now applied per-request by BeforeRequest, so a phase-level
// block would reinstate exactly the sprint-then-stall this package exists
// to remove.
func (c *Controller) PreparePhase(resource Resource, phaseLabel string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.refreshLocked(); err != nil {
		return err
	}

	status := c.cachedStatusLocked(resource)
	fmt.Fprintf(
		c.logger,
		"GitHub %s budget before %s: %d/%d remaining, reset at %s.\n",
		resource,
		phaseLabel,
		status.Remaining,
		status.Limit,
		status.ResetAt.UTC().Format(time.RFC3339),
	)
	return nil
}

// ObserveHeaders updates resource's cached status directly from observed
// response headers. It is for callers -- such as githubsource's opt-in,
// nil-default Client.RateController hook -- that have no StatusSource
// capable of an independent `gh api rate_limit`-style fetch and must infer
// the budget from the headers already present on every response.
//
// Precedence: once an authoritative in-response rateLimit block
// has been observed, GraphQL headers are stale relative to it and are
// ignored entirely. Before that, a FRESH usable header observation is the
// observation-only bootstrap and resets the consecutive-unobserved bound.
// Fresh means the current headers independently supply Remaining, Used and
// Reset; a header-less or incomplete call must not renew the bound by
// borrowing cached fields, even when the merged status still looks usable
// (F5 R1).
func (c *Controller) ObserveHeaders(resource Resource, headers RateLimitHeaders) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if resource == ResourceGraphQL && c.graphQLBlockObserved {
		return
	}

	status := c.cachedStatusLocked(resource)
	if headers.Remaining != nil {
		status.Remaining = *headers.Remaining
		if headers.Used != nil {
			status.Limit = *headers.Remaining + *headers.Used
		}
	}
	if headers.Reset != nil {
		status.ResetAt = time.Unix(*headers.Reset, 0).UTC()
	}
	status.CheckedAt = c.clock.Now()

	switch resource {
	case ResourceCore:
		c.coreStatus = status
	case ResourceGraphQL:
		c.graphQLStatus = status
		if _, fresh := freshGraphQLHeaderStatus(headers); fresh {
			c.graphQLHeaderObserved = true
			c.graphQLUsage.ConsecutiveUnobserved = 0
		}
	case ResourceSearch:
		c.searchStatus = status
	}
}

// freshGraphQLHeaderStatus builds a Status solely from the CURRENT headers,
// never from the cached status. Remaining+Used are required because together
// they produce Limit (RateLimitHeaders carries no Limit field of its own);
// Reset is required so the observation carries its own window. Any missing
// field means the merged status would borrow a cached value and therefore
// must not reset the observation-only allowance (F5 R1).
func freshGraphQLHeaderStatus(headers RateLimitHeaders) (Status, bool) {
	if headers.Remaining == nil || headers.Used == nil || headers.Reset == nil {
		return Status{}, false
	}
	if *headers.Reset <= 0 {
		return Status{}, false
	}

	status := Status{
		Limit:     *headers.Remaining + *headers.Used,
		Remaining: *headers.Remaining,
		ResetAt:   time.Unix(*headers.Reset, 0).UTC(),
	}
	if status.Limit == 0 || status.ResetAt.IsZero() {
		return Status{}, false
	}
	return status, true
}

// intervalForStatus is the single unified pacing formula that replaces the
// pre-move two-tier design (an unbounded waitForPrimaryBudget block, plus a
// separate sustainableIntervalFromRateStatus that returned 0 at/below the
// reserve). The shape below preserves both rules.
//
//	available  := max(1, status.Remaining - settings.PrimaryReserve)
//	untilReset := status.ResetAt - now + settings.ResetPadding
//	if status.Limit == 0 || status.ResetAt.IsZero() || untilReset <= 0 {
//	    return minInterval(kind), budgetUnavailable   // never 0, never panics
//	}
//	return max(minInterval(kind), untilReset / available), floor|budgetPaced
//
// The max(1, ...) guard is what removes the stall: at remaining == reserve
// the interval becomes the whole remaining window (bounded, self-correcting
// on the next refresh) instead of committing to an unbounded block.
func (c *Controller) intervalForStatus(kind RequestKind, status Status) (chosen, budgetInterval time.Duration, reason Reason) {
	minInterval := kind.MinimumInterval(c.settings)

	if status.Limit == 0 || status.ResetAt.IsZero() {
		return minInterval, 0, ReasonBudgetUnavailable
	}

	untilReset := status.ResetAt.Sub(c.clock.Now()) + c.settings.ResetPadding
	if untilReset <= 0 {
		return minInterval, 0, ReasonBudgetUnavailable
	}

	// PrimaryReserve is calibrated to GitHub's 5,000-request core and
	// GraphQL quotas. Applying the literal 100-request reserve to the
	// 30-request search quota leaves zero usable requests and stretches each
	// call to the entire reset window. Preserve the same 2% safety margin for
	// smaller independent resources, with at least one request reserved.
	reserve := c.settings.PrimaryReserve
	if kind == RequestKindRESTSearch {
		proportionalReserve := status.Limit / 50
		if proportionalReserve < 1 {
			proportionalReserve = 1
		}
		if reserve > proportionalReserve {
			reserve = proportionalReserve
		}
	}
	available := status.Remaining - reserve
	if available < 1 {
		available = 1
	}

	budgetInterval = untilReset / time.Duration(available)
	if budgetInterval > minInterval {
		return budgetInterval, budgetInterval, ReasonBudgetPaced
	}
	return minInterval, budgetInterval, ReasonFloor
}

// sleepToRespectIntervalLocked enforces interval as the minimum spacing
// since resource's last request, sleeping only the remainder. If this
// resource has never had a request recorded via AfterRequest, no wait is
// applied -- there is nothing to space from yet. Callers must hold c.mu.
// Returns the duration actually slept.
func (c *Controller) sleepToRespectIntervalLocked(interval time.Duration, resource Resource) time.Duration {
	if interval <= 0 {
		return 0
	}

	last, ok := c.lastRequestAt[resource]
	if !ok || last.IsZero() {
		return 0
	}

	elapsed := c.clock.Now().Sub(last)
	if elapsed >= interval {
		return 0
	}

	wait := interval - elapsed
	if wait >= time.Second {
		fmt.Fprintf(
			c.logger,
			"Pacing GitHub %s requests: waiting %s before the next call.\n",
			resource,
			wait.Truncate(time.Millisecond),
		)
	}
	c.clock.Sleep(wait)
	return wait
}

// rateStatusLocked returns resource's current budget snapshot, refreshing
// it first if it is missing or stale. It returns an error only when even a
// fresh refresh could not produce a usable snapshot (e.g. the StatusSource
// itself failed) -- distinct from an absent/unparseable *header*, which
// intervalForStatus degrades gracefully instead of erroring. Callers must
// hold c.mu.
//
// Observation-only GraphQL never refreshes from the source: the
// source has no GraphQL opinion in that mode, so freshness comes from the
// in-response block or the pre-block header fallback and staleness is
// bounded by graphQLMaxConsecutiveUnobservedResponses.
func (c *Controller) rateStatusLocked(resource Resource) (Status, error) {
	if c.graphQLObservationOnly && resource == ResourceGraphQL {
		return c.observationOnlyGraphQLStatusLocked()
	}

	status := c.cachedStatusLocked(resource)
	if c.shouldRefreshLocked(status) {
		if err := c.refreshLocked(); err != nil {
			return Status{}, err
		}
		status = c.cachedStatusLocked(resource)
	}

	if status.Limit == 0 || status.ResetAt.IsZero() {
		return Status{}, fmt.Errorf("%w: GitHub %s rate budget is unavailable", ErrRateBudgetRefusal, resource)
	}
	return status, nil
}

// observationOnlyGraphQLStatusLocked implements the observation-only GraphQL
// precedence:
//
//  1. the latest in-response block, while the consecutive-unobserved bound
//     has not been exceeded;
//  2. a usable response-header status, only while no block has been seen;
//  3. exactly one unobserved successful response, which may proceed at the
//     kind's floor so the query that carries the first block can run.
//
// Past the bound it returns ErrRateBudgetRefusal -- loudly, never as a
// silent negative or an indefinite floor. Callers must hold c.mu.
func (c *Controller) observationOnlyGraphQLStatusLocked() (Status, error) {
	status := c.cachedStatusLocked(ResourceGraphQL)

	if c.graphQLUsage.ConsecutiveUnobserved >= graphQLMaxConsecutiveUnobservedResponses {
		return Status{}, fmt.Errorf(
			"%w: GitHub GraphQL budget was not observed in the response; refusing to pace blind after %d consecutive unobserved response(s)",
			ErrRateBudgetRefusal, c.graphQLUsage.ConsecutiveUnobserved,
		)
	}

	if c.graphQLBlockObserved {
		if status.Limit != 0 && !status.ResetAt.IsZero() {
			return status, nil
		}
		return Status{}, fmt.Errorf("%w: GitHub GraphQL budget was observed but is no longer usable", ErrRateBudgetRefusal)
	}

	if c.graphQLHeaderObserved && status.Limit != 0 && !status.ResetAt.IsZero() {
		return status, nil
	}

	if c.graphQLUsage.ConsecutiveUnobserved >= 1 {
		return Status{}, fmt.Errorf(
			"%w: GitHub GraphQL budget was not observed in the response; refusing to pace blind after %d unobserved response(s)",
			ErrRateBudgetRefusal, c.graphQLUsage.ConsecutiveUnobserved,
		)
	}

	// The one-successful-response allowance: no block and no usable header
	// has ever been seen, so the first query proceeds at the kind's floor
	// with ReasonBudgetUnavailable. It must carry the observation.
	return Status{}, nil
}

func (c *Controller) shouldRefreshLocked(status Status) bool {
	if status.Limit == 0 || status.ResetAt.IsZero() {
		return true
	}
	if c.requestCount >= c.settings.StatusRefreshInterval {
		return true
	}
	if c.clock.Now().Sub(status.CheckedAt) >= c.settings.StatusStaleAfter {
		return true
	}
	return false
}

func (c *Controller) refreshLocked() error {
	core, graphQL, err := c.source.FetchRateStatus()
	if err != nil {
		return fmt.Errorf("fetch GitHub rate budget: %w", err)
	}

	now := c.clock.Now()
	core.CheckedAt = now
	c.coreStatus = core

	switch {
	case c.graphQLObservationOnly:
		// The source has no GraphQL opinion in this mode:
		// applying its zero value would be exactly the silent-floor bug.
		// Keep whatever the in-response block or pre-block header supplied.
	case c.graphQLBlockObserved:
		// The authoritative cost-bearing observation wins over every
		// snapshot, including a future default caller that supplies one.
	default:
		// Default mode preserves today's exact behaviour: apply the source
		// GraphQL status unconditionally, including a zero/zero-value
		// Status, so a valid->zero transition reaches rateStatusLocked and
		// errors loudly rather than leaving the old Limit in place.
		graphQL.CheckedAt = now
		c.graphQLStatus = graphQL
	}

	// StatusSource predates GitHub search-resource support and supplies only
	// core and GraphQL. Bootstrap search pacing from the wide core snapshot;
	// the first search response immediately replaces it through
	// ObserveHeaders with the authoritative search quota.
	if c.searchStatus.Limit == 0 || c.searchStatus.ResetAt.IsZero() {
		c.searchStatus = core
		c.searchStatus.CheckedAt = now
	}
	c.requestCount = 0

	if c.graphQLObservationOnly && !c.graphQLBlockObserved && !c.graphQLHeaderObserved {
		fmt.Fprintf(
			c.logger,
			"GitHub rate budget refreshed: core %d/%d until %s, graphql unobserved (observation-only).\n",
			c.coreStatus.Remaining,
			c.coreStatus.Limit,
			c.coreStatus.ResetAt.Format(time.RFC3339),
		)
		return nil
	}

	fmt.Fprintf(
		c.logger,
		"GitHub rate budget refreshed: core %d/%d until %s, graphql %d/%d until %s.\n",
		c.coreStatus.Remaining,
		c.coreStatus.Limit,
		c.coreStatus.ResetAt.Format(time.RFC3339),
		c.graphQLStatus.Remaining,
		c.graphQLStatus.Limit,
		c.graphQLStatus.ResetAt.Format(time.RFC3339),
	)
	return nil
}

func (c *Controller) cachedStatusLocked(resource Resource) Status {
	switch resource {
	case ResourceCore:
		return c.coreStatus
	case ResourceGraphQL:
		return c.graphQLStatus
	case ResourceSearch:
		return c.searchStatus
	default:
		return Status{}
	}
}
