// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import (
	"errors"
	"fmt"
	"time"
)

// ErrRateBudgetRefusal marks a Controller decision that a request must not be
// issued because the relevant budget is unavailable or unobserved. Callers
// must treat it as terminal rather than consuming a retry: retrying cannot
// improve a budget the controller has refused to pace against, and a retry
// loop would turn a loud refusal into silent traffic. Source-fetch failures
// are deliberately NOT wrapped in this sentinel; those remain retryable.
var ErrRateBudgetRefusal = errors.New("githubrate: rate budget refusal")

// graphQLMaxConsecutiveUnobservedResponses bounds how many consecutive
// successful GraphQL responses may omit a usable in-response rateLimit block
// (and a usable header fallback) before the controller refuses to pace.
//
// The bound is what keeps observation-only mode from becoming an unbudgeted
// floor: the FIRST unobserved response is allowed (it is the query that
// carries the observation), but the next BeforeRequest fails unless that
// response supplied a usable block or header. After a block has been
// observed, the same bound limits how long a stale snapshot can be reused.
const graphQLMaxConsecutiveUnobservedResponses = 3

// GraphQLBudget is one authoritative GraphQL budget observation decoded from
// the response's own top-level rateLimit block:
//
//	rateLimit { limit cost remaining resetAt used }
//
// Cost is the point cost of the query that just ran. It is recorded as
// evidence (GraphQLUsage.Cost) and used by V-15; pacing intentionally stays
// Remaining-based because the documented formula needs a budget window, not a
// single query's point cost.
type GraphQLBudget struct {
	Limit     int
	Cost      int
	Remaining int
	Used      int
	ResetAt   time.Time
}

// GraphQLUsage is a snapshot of the Controller's GraphQL observation
// counters. It exists so callers and validation gates can read the evidence
// without reaching into private fields.
//
//	Responses             successful decoded GraphQL responses, block or not
//	Observations          responses that carried a usable cost-bearing block
//	UnobservedResponses   responses that did not
//	ConsecutiveUnobserved current run of responses without a usable block
//	Cost                  sum of observed per-query costs
//	Used                  most recently observed rateLimit.used value
type GraphQLUsage struct {
	Observations          int
	Cost                  int
	Used                  int
	Responses             int
	UnobservedResponses   int
	ConsecutiveUnobserved int
}

// WithGraphQLObservationOnly opts this Controller into the report-history
// wiring: the StatusSource supplies core only, and the GraphQL budget is
// taken from the in-response rateLimit block (with a response-header fallback
// only while no block has been seen). A zero GraphQL Status from the source
// is "no opinion" in this mode rather than an error.
//
// The default (without this option) keeps the fail-loud behaviour every other
// consumer relies on: a zero/missing GraphQL Status from the StatusSource is
// an error, never a silent floor. tools/update-deployment-issues deliberately
// stays on the default path.
func WithGraphQLObservationOnly() Option {
	return func(c *Controller) { c.graphQLObservationOnly = true }
}

// ObserveGraphQL records one successful GraphQL response's in-response
// rateLimit block. It is called by githubsource.Client.GraphQL after Client.do
// has returned, so it never runs while the controller mutex is held by the
// request path.
//
// A block without a positive limit or with no reset instant is not an
// observation: it is counted and logged through the same path as an absent
// block rather than being allowed to overwrite a good status with zeroes.
func (c *Controller) ObserveGraphQL(budget GraphQLBudget) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if budget.Limit <= 0 || budget.ResetAt.IsZero() {
		c.noteUnobservedGraphQLLocked()
		return
	}

	c.graphQLStatus = Status{
		Limit:     budget.Limit,
		Remaining: budget.Remaining,
		ResetAt:   budget.ResetAt.UTC(),
		CheckedAt: c.clock.Now(),
	}
	c.graphQLBlockObserved = true
	c.graphQLUsage.ConsecutiveUnobserved = 0
	c.graphQLUsage.Responses++
	c.graphQLUsage.Observations++
	c.graphQLUsage.Cost += budget.Cost
	c.graphQLUsage.Used = budget.Used
}

// NoteUnobservedGraphQL records one successful GraphQL response that carried
// no usable in-response rateLimit block. It increments the production-visible
// counters and, on the first occurrence and then every
// Settings.StatusRefreshInterval occurrences, writes a controller-log line so
// an indeterminate budget is visible in production rather than silently
// negative.
func (c *Controller) NoteUnobservedGraphQL() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.noteUnobservedGraphQLLocked()
}

func (c *Controller) noteUnobservedGraphQLLocked() {
	c.graphQLUsage.Responses++
	c.graphQLUsage.UnobservedResponses++
	c.graphQLUsage.ConsecutiveUnobserved++

	interval := c.settings.StatusRefreshInterval
	if interval <= 0 {
		interval = 50
	}
	if c.graphQLUsage.UnobservedResponses == 1 || c.graphQLUsage.UnobservedResponses%interval == 0 {
		fmt.Fprintf(
			c.logger,
			"GitHub GraphQL budget was not observed in the response's rateLimit block (unobserved responses: %d, observations: %d, consecutive: %d).\n",
			c.graphQLUsage.UnobservedResponses,
			c.graphQLUsage.Observations,
			c.graphQLUsage.ConsecutiveUnobserved,
		)
	}
}

// GraphQLUsage returns a mutex-protected copy of the GraphQL observation
// counters.
func (c *Controller) GraphQLUsage() GraphQLUsage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.graphQLUsage
}
