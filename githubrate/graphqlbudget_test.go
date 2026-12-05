// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// errorStatusSource always fails, and counts calls. A source error must stay
// retryable and must not destroy an already observed block.
type errorStatusSource struct{ calls int }

func (s *errorStatusSource) FetchRateStatus() (Status, Status, error) {
	s.calls++
	return Status{}, Status{}, errors.New("status source unavailable")
}

func graphQLBlock(remaining int) GraphQLBudget {
	return GraphQLBudget{
		Limit:     5000,
		Cost:      1,
		Remaining: remaining,
		Used:      5000 - remaining,
		ResetAt:   testBaseTime.Add(time.Hour),
	}
}

// ObserveGraphQL is the authoritative observation: it drives the next
// GraphQL decision from the block and never asks the StatusSource for a
// GraphQL opinion.
func TestObserveGraphQLDrivesPacing(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	source := &fixedStatusSource{
		core: Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)},
	}
	controller := New(DefaultSettings(), source, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())

	// The one-successful-response allowance: no block yet, so the first
	// query proceeds at the GraphQLMutate floor with no source fetch.
	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("first GraphQLMutate: %v", err)
	}
	first := lastDecision(controller)
	if first.Limit != 0 || first.Reason != ReasonBudgetUnavailable {
		t.Fatalf("first decision = %+v, want the one-response allowance (limit 0, %s)", first, ReasonBudgetUnavailable)
	}
	if first.MinInterval != time.Second {
		t.Fatalf("first MinInterval = %s, want the GraphQLMutate 1s floor", first.MinInterval)
	}
	if source.calls != 0 {
		t.Fatalf("source calls before any observation = %d, want 0 (observation-only never polls /rate_limit for GraphQL)", source.calls)
	}

	controller.ObserveGraphQL(graphQLBlock(4000))
	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("second GraphQLMutate: %v", err)
	}
	second := lastDecision(controller)
	if second.Limit != 5000 || second.Remaining != 4000 {
		t.Fatalf("second decision budget = %d/%d, want 4000/5000 from the observed block", second.Remaining, second.Limit)
	}
	if second.Kind != RequestKindGraphQLMutate {
		t.Fatalf("second Kind = %v, want GraphQLMutate (POST /graphql)", second.Kind)
	}

	usage := controller.GraphQLUsage()
	if usage.Observations != 1 || usage.Responses != 1 || usage.Cost != 1 || usage.Used != 1000 || usage.ConsecutiveUnobserved != 0 {
		t.Fatalf("usage = %+v, want 1 observation/1 response/cost 1/used 1000", usage)
	}
	if source.calls != 0 {
		t.Fatalf("source calls after observation = %d, want 0", source.calls)
	}
}

// A zero limit or missing reset is not an observation; it must not overwrite
// a good status, and it consumes the one-response allowance.
func TestObserveGraphQLRejectsInvalidBlock(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())

	controller.ObserveGraphQL(GraphQLBudget{Limit: 0, Cost: 1, Remaining: 5000, ResetAt: testBaseTime.Add(time.Hour)})
	controller.ObserveGraphQL(GraphQLBudget{Limit: 5000, Cost: 1, Remaining: 5000})

	usage := controller.GraphQLUsage()
	if usage.Observations != 0 || usage.Responses != 2 || usage.UnobservedResponses != 2 || usage.ConsecutiveUnobserved != 2 {
		t.Fatalf("usage = %+v, want two unobserved responses and zero observations", usage)
	}
	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err == nil {
		t.Fatal("BeforeRequest after two invalid blocks succeeded, want a loud refusal")
	} else if !errors.Is(err, ErrRateBudgetRefusal) {
		t.Fatalf("error = %v, want ErrRateBudgetRefusal", err)
	}
}

// The R1 HIGH pin: the default controller must fail loudly on a zero/missing
// GraphQL Status. Only the explicit observation-only option may treat it as
// "no opinion".
func TestDefaultModeGraphQLZeroStatusFailsLoud(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	source := &fixedStatusSource{core: Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)}}
	controller := New(DefaultSettings(), source, WithClock(clock), WithLogger(io.Discard))

	err := controller.BeforeRequest(RequestKindGraphQLMutate)
	if err == nil {
		t.Fatal("default controller paced a zero GraphQL status, want a loud error")
	}
	if !errors.Is(err, ErrRateBudgetRefusal) {
		t.Fatalf("error = %v, want ErrRateBudgetRefusal", err)
	}
	if source.calls == 0 {
		t.Fatal("default controller did not fetch the source before failing")
	}
}

// A valid snapshot followed by a zero snapshot must reach rateStatusLocked
// and fail loudly in default mode; the observation-only companion proves the
// same zero source cannot weaken pacing that has an observed block.
func TestDefaultModeGraphQLValidThenZeroFailsLoud(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	valid := statusPair{
		core:    Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)},
		graphQL: Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)},
	}
	zero := statusPair{
		core: Status{Limit: 5000, Remaining: 4800, ResetAt: testBaseTime.Add(time.Hour)},
	}
	source := &sequenceStatusSource{responses: []statusPair{valid, zero}}
	controller := New(DefaultSettings(), source, WithClock(clock), WithLogger(io.Discard))

	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("first GraphQLMutate: %v", err)
	}
	clock.Sleep(controller.settings.StatusStaleAfter + time.Second)

	err := controller.BeforeRequest(RequestKindGraphQLMutate)
	if err == nil {
		t.Fatal("valid->zero GraphQL snapshot was silently accepted, want a loud error")
	}
	if !errors.Is(err, ErrRateBudgetRefusal) {
		t.Fatalf("error = %v, want ErrRateBudgetRefusal", err)
	}
	if source.calls < 2 {
		t.Fatalf("source calls = %d, want the zero snapshot to be fetched and applied", source.calls)
	}

	// Observation-only companion: the same zero source is never applied once
	// a block has been observed.
	clock2 := newFakeClock(testBaseTime)
	source2 := &sequenceStatusSource{responses: []statusPair{valid, zero}}
	controller2 := New(DefaultSettings(), source2, WithClock(clock2), WithLogger(io.Discard), WithGraphQLObservationOnly())
	controller2.ObserveGraphQL(graphQLBlock(4000))
	clock2.Sleep(controller2.settings.StatusStaleAfter + time.Second)
	if err := controller2.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("observation-only GraphQLMutate: %v", err)
	}
	if got := lastDecision(controller2); got.Remaining != 4000 || got.Limit != 5000 {
		t.Fatalf("observation-only decision = %d/%d, want 4000/5000 from the block", got.Remaining, got.Limit)
	}
	if source2.calls != 0 {
		t.Fatalf("observation-only source calls = %d, want 0", source2.calls)
	}
}

// The MEDIUM 1 bound: exactly one successful unobserved response may pass;
// the next BeforeRequest refuses instead of pacing blind indefinitely.
func TestObservationOnlyAllowsExactlyOneUnobservedResponse(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())

	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("first GraphQLMutate: %v", err)
	}
	controller.NoteUnobservedGraphQL()

	err := controller.BeforeRequest(RequestKindGraphQLMutate)
	if err == nil {
		t.Fatal("second GraphQLMutate after one unobserved response succeeded, want a loud refusal")
	}
	if !errors.Is(err, ErrRateBudgetRefusal) {
		t.Fatalf("error = %v, want ErrRateBudgetRefusal", err)
	}
	if !strings.Contains(err.Error(), "not observed") {
		t.Fatalf("error = %q, want it to name the absent observation", err)
	}
}

// A usable response-header status is a real (non-blind) fallback: it resets
// the consecutive-unobserved bound, so header-only responses keep pacing
// alive -- but they are still not cost-bearing observations, so V-15 remains
// red for that world.
func TestObservationOnlyHeaderFallbackKeepsPacingAlive(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())

	remaining := 3838
	used := 1162
	reset := testBaseTime.Add(time.Hour).Unix()
	headers := RateLimitHeaders{Remaining: &remaining, Used: &used, Reset: &reset}

	for i := 0; i < 5; i++ {
		controller.ObserveHeaders(ResourceGraphQL, headers)
		controller.NoteUnobservedGraphQL()
		if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
			t.Fatalf("header-backed request %d: %v", i+1, err)
		}
		if got := lastDecision(controller); got.Remaining != 3838 || got.Limit != 5000 {
			t.Fatalf("header-backed decision %d = %d/%d, want 3838/5000", i+1, got.Remaining, got.Limit)
		}
	}

	usage := controller.GraphQLUsage()
	if usage.Observations != 0 || usage.UnobservedResponses != 5 || usage.Responses != 5 {
		t.Fatalf("usage = %+v, want 0 observations / 5 unobserved / 5 responses", usage)
	}

	// A later block supersedes the header fallback, and subsequent headers
	// cannot overwrite it.
	controller.ObserveGraphQL(graphQLBlock(4000))
	controller.ObserveHeaders(ResourceGraphQL, headers)
	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("post-block GraphQLMutate: %v", err)
	}
	if got := lastDecision(controller); got.Remaining != 4000 {
		t.Fatalf("post-block decision Remaining = %d, want 4000 (header must not overwrite an observed block)", got.Remaining)
	}
}

// F5 R1: an empty header observation must NOT renew the allowance merely
// because cached status fields remain usable. After one genuine usable header,
// repeated empty headers plus unobserved responses must reach the 3-response
// refusal instead of staying at ConsecutiveUnobserved == 1 forever.
func TestObservationOnlyStaleHeadersDoNotRenewAllowance(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())

	remaining := 3838
	used := 1162
	reset := testBaseTime.Add(time.Hour).Unix()
	controller.ObserveHeaders(ResourceGraphQL, RateLimitHeaders{Remaining: &remaining, Used: &used, Reset: &reset})
	controller.NoteUnobservedGraphQL() // consecutive == 1

	for i := 0; i < 2; i++ {
		controller.ObserveHeaders(ResourceGraphQL, RateLimitHeaders{})
		controller.NoteUnobservedGraphQL()
	}

	usage := controller.GraphQLUsage()
	if usage.ConsecutiveUnobserved != 3 {
		t.Fatalf("ConsecutiveUnobserved = %d, want 3 (empty headers must not renew the allowance)", usage.ConsecutiveUnobserved)
	}

	err := controller.BeforeRequest(RequestKindGraphQLMutate)
	if err == nil {
		t.Fatal("BeforeRequest after 3 consecutive unobserved responses succeeded, want the loud refusal")
	}
	if !errors.Is(err, ErrRateBudgetRefusal) {
		t.Fatalf("error = %v, want ErrRateBudgetRefusal", err)
	}
	if !strings.Contains(err.Error(), "consecutive unobserved") {
		t.Fatalf("error = %q, want it to name the consecutive-unobserved bound", err)
	}
}

// F5 R1: incomplete headers must not reset the counter even though the merge
// with cached status leaves a usable-looking Limit/ResetAt. Both a
// Remaining-only header and a Remaining+Used header without ResetAt are
// incomplete: at least one field would come from the cache.
func TestObservationOnlyIncompleteHeadersDoNotRenewAllowance(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		headers func() RateLimitHeaders
	}{
		{
			name: "remaining only",
			headers: func() RateLimitHeaders {
				remaining := 3000
				return RateLimitHeaders{Remaining: &remaining}
			},
		},
		{
			name: "limit without resetAt",
			headers: func() RateLimitHeaders {
				remaining := 3000
				used := 2000
				return RateLimitHeaders{Remaining: &remaining, Used: &used}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clock := newFakeClock(testBaseTime)
			controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())

			remaining := 3838
			used := 1162
			reset := testBaseTime.Add(time.Hour).Unix()
			controller.ObserveHeaders(ResourceGraphQL, RateLimitHeaders{Remaining: &remaining, Used: &used, Reset: &reset})
			controller.NoteUnobservedGraphQL() // consecutive == 1

			for i := 0; i < 2; i++ {
				controller.ObserveHeaders(ResourceGraphQL, tc.headers())
				controller.NoteUnobservedGraphQL()
			}

			usage := controller.GraphQLUsage()
			if usage.ConsecutiveUnobserved != 3 {
				t.Fatalf("ConsecutiveUnobserved = %d, want 3 (%s must not renew the allowance)", usage.ConsecutiveUnobserved, tc.name)
			}
			if err := controller.BeforeRequest(RequestKindGraphQLMutate); err == nil {
				t.Fatalf("BeforeRequest succeeded after incomplete headers renewed pacing (%s)", tc.name)
			} else if !errors.Is(err, ErrRateBudgetRefusal) {
				t.Fatalf("error = %v, want ErrRateBudgetRefusal", err)
			}
		})
	}
}

// F5 R1 positive control: a genuine fresh usable header after unobserved
// responses DOES reset the bound (and then its own response counts as the
// first unobserved one, because the header carries no cost-bearing block).
func TestObservationOnlyFreshUsableHeaderResetsAllowance(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())

	controller.NoteUnobservedGraphQL()
	controller.NoteUnobservedGraphQL()
	if got := controller.GraphQLUsage().ConsecutiveUnobserved; got != 2 {
		t.Fatalf("ConsecutiveUnobserved before fresh header = %d, want 2", got)
	}

	remaining := 3838
	used := 1162
	reset := testBaseTime.Add(time.Hour).Unix()
	controller.ObserveHeaders(ResourceGraphQL, RateLimitHeaders{Remaining: &remaining, Used: &used, Reset: &reset})
	if got := controller.GraphQLUsage().ConsecutiveUnobserved; got != 0 {
		t.Fatalf("ConsecutiveUnobserved after fresh usable header = %d, want 0", got)
	}

	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("BeforeRequest after a fresh usable header: %v", err)
	}
	if got := lastDecision(controller); got.Remaining != 3838 || got.Limit != 5000 {
		t.Fatalf("decision = %d/%d, want the fresh header's 3838/5000", got.Remaining, got.Limit)
	}

	controller.NoteUnobservedGraphQL()
	if got := controller.GraphQLUsage().ConsecutiveUnobserved; got != 1 {
		t.Fatalf("ConsecutiveUnobserved after the header response's own unobserved note = %d, want 1", got)
	}
}

// ObserveHeaders after a block observation is ignored outright.
func TestObservationOnlyHeaderIgnoredAfterBlock(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())
	controller.ObserveGraphQL(graphQLBlock(4000))

	remaining := 10
	used := 4990
	reset := testBaseTime.Add(2 * time.Hour).Unix()
	controller.ObserveHeaders(ResourceGraphQL, RateLimitHeaders{Remaining: &remaining, Used: &used, Reset: &reset})

	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("GraphQLMutate: %v", err)
	}
	decision := lastDecision(controller)
	if decision.Remaining != 4000 || decision.Limit != 5000 {
		t.Fatalf("decision = %d/%d, want the block's 4000/5000", decision.Remaining, decision.Limit)
	}
}

// A source refresh (triggered by core or search) cannot overwrite a block.
func TestObservationOnlyBlockSurvivesSourceRefresh(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	source := &fixedStatusSource{core: Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)}}
	controller := New(DefaultSettings(), source, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())
	controller.ObserveGraphQL(graphQLBlock(4000))

	if err := controller.PreparePhase(ResourceCore, "test"); err != nil {
		t.Fatalf("PreparePhase: %v", err)
	}
	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("GraphQLMutate: %v", err)
	}
	if got := lastDecision(controller); got.Remaining != 4000 {
		t.Fatalf("decision Remaining = %d, want the observed block's 4000, not the source's zero", got.Remaining)
	}
}

// A source error after an observation must not destroy the last observed
// block: bounded staleness, not a second budget source and not a failure.
func TestObservationOnlySourceErrorKeepsLastBlock(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	source := &errorStatusSource{}
	controller := New(DefaultSettings(), source, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())
	controller.ObserveGraphQL(graphQLBlock(4000))

	if err := controller.PreparePhase(ResourceCore, "test"); err == nil {
		t.Fatal("PreparePhase with an erroring source succeeded, want the source error")
	}
	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("GraphQLMutate after a source error: %v", err)
	}
	if got := lastDecision(controller); got.Remaining != 4000 {
		t.Fatalf("decision Remaining = %d, want the last observed 4000", got.Remaining)
	}
}

// MEDIUM 3: in observation-only mode a near-reserve GraphQL status must not
// force a futile /rate_limit refresh -- even if the source would error. The
// default path still refreshes.
func TestBeforeRequestObservationOnlyNearReserveSkipsSourceFetch(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	source := &errorStatusSource{}
	controller := New(DefaultSettings(), source, WithClock(clock), WithLogger(io.Discard), WithGraphQLObservationOnly())
	controller.ObserveGraphQL(graphQLBlock(50))

	if err := controller.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("observation-only near-reserve GraphQLMutate: %v", err)
	}
	if source.calls != 0 {
		t.Fatalf("source calls = %d, want 0 (observation-only must not refresh GraphQL near reserve)", source.calls)
	}

	// Default mode keeps the forced post-sleep refresh.
	clock2 := newFakeClock(testBaseTime)
	source2 := &fixedStatusSource{
		core:    Status{Limit: 5000, Remaining: 50, ResetAt: testBaseTime.Add(time.Hour)},
		graphQL: Status{Limit: 5000, Remaining: 50, ResetAt: testBaseTime.Add(time.Hour)},
	}
	controller2 := New(DefaultSettings(), source2, WithClock(clock2), WithLogger(io.Discard))
	if err := controller2.BeforeRequest(RequestKindGraphQLMutate); err != nil {
		t.Fatalf("default near-reserve GraphQLMutate: %v", err)
	}
	if source2.calls < 2 {
		t.Fatalf("default source calls = %d, want >= 2 (initial + forced post-sleep refresh)", source2.calls)
	}
}

// The production-visible counter/log line is rate-limited to the first
// unobserved response and then every StatusRefreshInterval.
func TestUnobservedGraphQLLogLine(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(newFakeClock(testBaseTime)), WithLogger(&buf))
	for i := 0; i < 50; i++ {
		controller.NoteUnobservedGraphQL()
	}

	lines := strings.Count(strings.TrimSpace(buf.String()), "\n") + 1
	if lines != 2 {
		t.Fatalf("log lines = %d, want 2 (first occurrence + 50th); output:\n%s", lines, buf.String())
	}
	if !strings.Contains(buf.String(), "rateLimit") {
		t.Fatalf("log output does not name the absent rateLimit block:\n%s", buf.String())
	}
	if usage := controller.GraphQLUsage(); usage.UnobservedResponses != 50 || usage.ConsecutiveUnobserved != 50 || usage.Responses != 50 {
		t.Fatalf("usage = %+v, want 50/50/50", usage)
	}
}

// Every declared public counter is written.
func TestGraphQLUsageCounts(t *testing.T) {
	t.Parallel()

	controller := New(DefaultSettings(), &fixedStatusSource{}, WithClock(newFakeClock(testBaseTime)), WithLogger(io.Discard), WithGraphQLObservationOnly())
	controller.ObserveGraphQL(GraphQLBudget{Limit: 5000, Cost: 2, Remaining: 4900, Used: 100, ResetAt: testBaseTime.Add(time.Hour)})
	controller.ObserveGraphQL(GraphQLBudget{Limit: 5000, Cost: 3, Remaining: 4800, Used: 200, ResetAt: testBaseTime.Add(time.Hour)})
	controller.NoteUnobservedGraphQL()

	usage := controller.GraphQLUsage()
	if usage.Observations != 2 {
		t.Fatalf("Observations = %d, want 2", usage.Observations)
	}
	if usage.Cost != 5 {
		t.Fatalf("Cost = %d, want 5", usage.Cost)
	}
	if usage.Used != 200 {
		t.Fatalf("Used = %d, want the latest 200", usage.Used)
	}
	if usage.Responses != 3 {
		t.Fatalf("Responses = %d, want 3", usage.Responses)
	}
	if usage.UnobservedResponses != 1 {
		t.Fatalf("UnobservedResponses = %d, want 1", usage.UnobservedResponses)
	}
	if usage.ConsecutiveUnobserved != 1 {
		t.Fatalf("ConsecutiveUnobserved = %d, want 1 after a block then an unobserved response", usage.ConsecutiveUnobserved)
	}
}
