// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import (
	"io"
	"testing"
	"time"
)

var testBaseTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// TestDefaultSettings is the MANDATORY test (raised at the plan-gate cap
// escalation) that actually calls DefaultSettings() and asserts its
// literal values, so a wrong constant inside it cannot pass the suite
// silently -- every other test builds its own custom Settings and would
// never notice. Values confirmed against
// tools/update-deployment-issues/main.go's gitHub* constants at this
// branch's base.
func TestDefaultSettings(t *testing.T) {
	t.Parallel()

	settings := DefaultSettings()

	if settings.PrimaryReserve != 100 {
		t.Errorf("PrimaryReserve = %d, want 100", settings.PrimaryReserve)
	}
	if settings.ReadMinInterval != 250*time.Millisecond {
		t.Errorf("ReadMinInterval = %s, want 250ms", settings.ReadMinInterval)
	}
	if settings.MutativeMinInterval != time.Second {
		t.Errorf("MutativeMinInterval = %s, want 1s", settings.MutativeMinInterval)
	}
	if settings.SecondaryRetryDelay != time.Minute {
		t.Errorf("SecondaryRetryDelay = %s, want 1m", settings.SecondaryRetryDelay)
	}
	if settings.ResetPadding != 2*time.Second {
		t.Errorf("ResetPadding = %s, want 2s", settings.ResetPadding)
	}
	if settings.StatusRefreshInterval != 50 {
		t.Errorf("StatusRefreshInterval = %d, want 50", settings.StatusRefreshInterval)
	}
	if settings.StatusStaleAfter != 30*time.Second {
		t.Errorf("StatusStaleAfter = %s, want 30s", settings.StatusStaleAfter)
	}
}

func TestSearchBudgetUsesProportionalReserve(t *testing.T) {
	settings := DefaultSettings()
	clock := newFakeClock(testBaseTime)
	controller := New(settings, &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard))
	status := Status{Limit: 30, Remaining: 30, ResetAt: clock.Now().Add(time.Minute), CheckedAt: clock.Now()}

	chosen, _, _ := controller.intervalForStatus(RequestKindRESTSearch, status)
	if chosen >= time.Minute {
		t.Fatalf("search interval = %s, want sustainable pacing below one minute", chosen)
	}
	if chosen < 2*time.Second || chosen > 3*time.Second {
		t.Fatalf("search interval = %s, want approximately 60s / 29 available requests", chosen)
	}
}

// TestIntervalWidensUnderTightBudget is P-6 test 1 (acceptance criterion
// 2) and the P-1 row 17/18 (H-A) guard.
func TestIntervalWidensUnderTightBudget(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	source := &fixedStatusSource{
		core:    Status{Limit: 5000, Remaining: 5000, ResetAt: testBaseTime.Add(time.Hour)},
		graphQL: Status{Limit: 5000, Remaining: 5000, ResetAt: testBaseTime.Add(time.Hour)},
	}
	controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

	// Steps 1-5 are the widening sequence from the plan; step 6 (below
	// the reserve) is assertion (d).
	remainders := []int{5000, 2000, 500, 150, 100, 50}
	chosen := make([]time.Duration, 0, len(remainders))

	for _, remaining := range remainders {
		controller.coreStatus = Status{
			Limit:     5000,
			Remaining: remaining,
			ResetAt:   clock.Now().Add(60 * time.Second),
			CheckedAt: clock.Now(),
		}

		before := len(controller.Decisions())
		if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
			t.Fatalf("BeforeRequest(remaining=%d): unexpected error: %v", remaining, err)
		}
		decisions := controller.Decisions()
		if got := len(decisions) - before; got != 1 {
			t.Fatalf("remaining=%d: got %d new decisions, want exactly 1", remaining, got)
		}
		chosen = append(chosen, decisions[len(decisions)-1].ChosenInterval)
		controller.AfterRequest(RequestKindRESTRead)
	}

	// (a) monotonically non-decreasing across the five widening steps,
	// and > ReadMinInterval for the last two.
	for i := 1; i < 5; i++ {
		if chosen[i] < chosen[i-1] {
			t.Fatalf("chosen[%d]=%s < chosen[%d]=%s: expected non-decreasing", i, chosen[i], i-1, chosen[i-1])
		}
	}
	if chosen[3] <= settings.ReadMinInterval {
		t.Fatalf("chosen[3] (remaining=150) = %s, want > floor %s", chosen[3], settings.ReadMinInterval)
	}
	if chosen[4] <= settings.ReadMinInterval {
		t.Fatalf("chosen[4] (remaining=100) = %s, want > floor %s", chosen[4], settings.ReadMinInterval)
	}

	// (b) at Remaining == reserve, the chosen interval is exactly 62s:
	// (60s + 2s) / max(1, 0).
	if chosen[4] != 62*time.Second {
		t.Fatalf("chosen interval at remaining==reserve = %s, want exactly 62s", chosen[4])
	}

	// (c) that step recorded exactly one Decision (already checked
	// above), with Reason == budgetPaced and Slept == 62s -- the
	// pacing-vs-blocking discriminator: a reinstated blocking wait
	// sleeps inside itself and records no Decision at all, even though
	// the fake clock would advance identically either way.
	tightBudgetDecision := controller.Decisions()[4]
	if tightBudgetDecision.Reason != ReasonBudgetPaced {
		t.Fatalf("reason at remaining==reserve = %q, want %q", tightBudgetDecision.Reason, ReasonBudgetPaced)
	}
	if tightBudgetDecision.Slept != 62*time.Second {
		t.Fatalf("slept at remaining==reserve = %s, want exactly 62s", tightBudgetDecision.Slept)
	}

	// (d) below the reserve: same 62s, no panic, never negative or zero.
	if chosen[5] != 62*time.Second {
		t.Fatalf("chosen interval below reserve = %s, want exactly 62s", chosen[5])
	}
	if chosen[5] <= 0 {
		t.Fatalf("chosen interval below reserve must never be zero or negative, got %s", chosen[5])
	}
}

// TestResetPaddingIsIncludedInThePacingInterval is P-6 test 1b, the
// dedicated numeric pin for P-1 row 5 (ResetPadding folded into the
// pacing formula). Sized so padded (3s) and unpadded (2s) differ by a
// margin no rounding can blur.
func TestResetPaddingIsIncludedInThePacingInterval(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	source := &fixedStatusSource{}
	controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

	controller.coreStatus = Status{
		Limit:     5000,
		Remaining: 102,
		ResetAt:   testBaseTime.Add(4 * time.Second),
		CheckedAt: testBaseTime,
	}

	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := lastDecision(controller).ChosenInterval
	if got != 3*time.Second {
		t.Fatalf("ChosenInterval = %s, want exactly 3s ((4s+2s)/2); dropping the padding would yield 2s", got)
	}
}

// TestCoreAndGraphQLBudgetsAreIndependent is P-6 test 2 (acceptance
// criterion 3): core and GraphQL budgets are tracked separately.
func TestCoreAndGraphQLBudgetsAreIndependent(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	source := &fixedStatusSource{
		core:    Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)},
		graphQL: Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)},
	}
	controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

	controller.coreStatus = Status{Limit: 5000, Remaining: 120, ResetAt: clock.Now().Add(60 * time.Second), CheckedAt: clock.Now()}
	controller.graphQLStatus = Status{Limit: 5000, Remaining: 4900, ResetAt: clock.Now().Add(60 * time.Second), CheckedAt: clock.Now()}

	if err := controller.BeforeRequest(RequestKindGraphQLRead); err != nil {
		t.Fatalf("graphQL BeforeRequest: unexpected error: %v", err)
	}
	graphQLDecision := lastDecision(controller)
	if graphQLDecision.Reason != ReasonFloor {
		t.Fatalf("graphQL (wide budget) reason = %q, want %q", graphQLDecision.Reason, ReasonFloor)
	}
	if graphQLDecision.ChosenInterval != settings.ReadMinInterval {
		t.Fatalf("graphQL (wide budget) interval = %s, want floor %s", graphQLDecision.ChosenInterval, settings.ReadMinInterval)
	}

	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("core BeforeRequest: unexpected error: %v", err)
	}
	coreDecision := lastDecision(controller)
	if coreDecision.Reason != ReasonBudgetPaced {
		t.Fatalf("core (tight budget) reason = %q, want %q", coreDecision.Reason, ReasonBudgetPaced)
	}

	// Drain core further; the GraphQL decision must not move.
	controller.coreStatus = Status{Limit: 5000, Remaining: 100, ResetAt: clock.Now().Add(60 * time.Second), CheckedAt: clock.Now()}
	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("core BeforeRequest (drained further): unexpected error: %v", err)
	}

	controller.graphQLStatus = Status{Limit: 5000, Remaining: 4900, ResetAt: clock.Now().Add(60 * time.Second), CheckedAt: clock.Now()}
	if err := controller.BeforeRequest(RequestKindGraphQLRead); err != nil {
		t.Fatalf("graphQL BeforeRequest (after draining core): unexpected error: %v", err)
	}
	graphQLDecisionAfterDrain := lastDecision(controller)
	if graphQLDecisionAfterDrain.Reason != ReasonFloor {
		t.Fatalf("graphQL decision moved after draining core further: got %q, want %q", graphQLDecisionAfterDrain.Reason, ReasonFloor)
	}
}

// TestCoreAndGraphQLSpacingIsIndependent is P-6 test 2b, the regression
// guard for P-1 row 21 (per-resource lastRequestAt). Asserting on
// Reason/ChosenInterval alone cannot detect a shared-lastRequestAt
// coupling; this asserts on the fake clock's observed elapsed time.
func TestCoreAndGraphQLSpacingIsIndependent(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	source := &fixedStatusSource{
		core:    Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)},
		graphQL: Status{Limit: 5000, Remaining: 4900, ResetAt: testBaseTime.Add(time.Hour)},
	}
	controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

	wideCore := func() Status {
		return Status{Limit: 5000, Remaining: 4900, ResetAt: clock.Now().Add(15 * time.Second), CheckedAt: clock.Now()}
	}
	wideGraphQL := func() Status {
		return Status{Limit: 5000, Remaining: 4900, ResetAt: clock.Now().Add(15 * time.Second), CheckedAt: clock.Now()}
	}

	// Core request: floor-only (wide budget). First-ever request on this
	// resource, so no spacing wait yet.
	controller.coreStatus = wideCore()
	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("core BeforeRequest: unexpected error: %v", err)
	}
	controller.AfterRequest(RequestKindRESTRead)

	// Immediately: a GraphQL request. Under a shared lastRequestAt this
	// would still be spaced by core's just-consumed floor; under
	// per-resource spacing it is this resource's own first request and
	// sleeps zero.
	before := clock.Now()
	controller.graphQLStatus = wideGraphQL()
	if err := controller.BeforeRequest(RequestKindGraphQLRead); err != nil {
		t.Fatalf("graphQL BeforeRequest: unexpected error: %v", err)
	}
	elapsedForFirstGraphQL := clock.Now().Sub(before)
	if elapsedForFirstGraphQL != 0 {
		t.Fatalf("first GraphQL request after a core request advanced the clock by %s, want 0 (per-resource spacing regression -- P-1 row 21)", elapsedForFirstGraphQL)
	}
	controller.AfterRequest(RequestKindGraphQLRead)

	// Complementary assertion: a SECOND GraphQL request still sleeps its
	// own floor, so this test cannot pass by disabling spacing outright.
	before = clock.Now()
	controller.graphQLStatus = wideGraphQL()
	if err := controller.BeforeRequest(RequestKindGraphQLRead); err != nil {
		t.Fatalf("second graphQL BeforeRequest: unexpected error: %v", err)
	}
	elapsedForSecondGraphQL := clock.Now().Sub(before)
	if elapsedForSecondGraphQL != settings.ReadMinInterval {
		t.Fatalf("second GraphQL request advanced the clock by %s, want exactly its own floor %s", elapsedForSecondGraphQL, settings.ReadMinInterval)
	}
}

// TestRetryAfterIsAHardStop is P-6 test 3 (acceptance criterion 4).
func TestRetryAfterIsAHardStop(t *testing.T) {
	t.Parallel()

	t.Run("explicit Retry-After is a hard stop", func(t *testing.T) {
		t.Parallel()
		clock := newFakeClock(testBaseTime)
		settings := DefaultSettings()
		source := &fixedStatusSource{
			core: Status{Limit: 5000, Remaining: 5000, ResetAt: testBaseTime.Add(time.Hour)},
		}
		controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

		if err := controller.WaitForRetryAfterRateLimit(RequestKindRESTRead, 90*time.Second); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := clock.Now().Sub(testBaseTime); got < 90*time.Second {
			t.Fatalf("clock advanced by %s, want >= 90s", got)
		}
		decision := lastDecision(controller)
		if decision.Reason != ReasonRetryAfter {
			t.Fatalf("reason = %q, want %q", decision.Reason, ReasonRetryAfter)
		}
	})

	t.Run("no Retry-After, primary exhausted waits until reset plus padding", func(t *testing.T) {
		t.Parallel()
		clock := newFakeClock(testBaseTime)
		settings := DefaultSettings()
		source := &fixedStatusSource{
			core: Status{Limit: 5000, Remaining: 0, ResetAt: testBaseTime.Add(30 * time.Second)},
		}
		controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

		if err := controller.WaitForRetryAfterRateLimit(RequestKindRESTRead, 0); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got := clock.Now().Sub(testBaseTime)
		if got != 32*time.Second {
			t.Fatalf("clock advanced by %s, want exactly 32s (30s + 2s padding)", got)
		}
		decision := lastDecision(controller)
		if decision.Reason != ReasonPrimaryReset {
			t.Fatalf("reason = %q, want %q", decision.Reason, ReasonPrimaryReset)
		}
	})

	t.Run("secondary limit with budget remaining waits the fixed secondary delay", func(t *testing.T) {
		t.Parallel()
		clock := newFakeClock(testBaseTime)
		settings := DefaultSettings()
		source := &fixedStatusSource{
			core: Status{Limit: 5000, Remaining: 4000, ResetAt: testBaseTime.Add(time.Hour)},
		}
		controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

		if err := controller.WaitForRetryAfterRateLimit(RequestKindRESTRead, 0); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got := clock.Now().Sub(testBaseTime)
		if got != settings.SecondaryRetryDelay {
			t.Fatalf("clock advanced by %s, want exactly the secondary retry delay %s", got, settings.SecondaryRetryDelay)
		}
		decision := lastDecision(controller)
		if decision.Reason != ReasonSecondaryBackoff {
			t.Fatalf("reason = %q, want %q", decision.Reason, ReasonSecondaryBackoff)
		}
	})
}

// TestAbsentAndUnparseableHeadersDegradeToFloor is P-6 test 4 (acceptance
// criterion 6).
func TestAbsentAndUnparseableHeadersDegradeToFloor(t *testing.T) {
	t.Parallel()

	header := make(map[string][]string)
	header["X-RateLimit-Remaining"] = []string{""}
	header["X-RateLimit-Used"] = []string{"abc"}
	// X-RateLimit-Reset and Retry-After are absent entirely.
	headers := ParseRateLimitHeaders(header)

	if headers.Remaining != nil {
		t.Errorf("Remaining = %v, want nil (empty header)", *headers.Remaining)
	}
	if headers.Used != nil {
		t.Errorf("Used = %v, want nil (unparseable header)", *headers.Used)
	}
	if headers.Reset != nil {
		t.Errorf("Reset = %v, want nil (absent header)", *headers.Reset)
	}
	if headers.RetryAfter != nil {
		t.Errorf("RetryAfter = %v, want nil (absent header)", *headers.RetryAfter)
	}
	if headers.IsExhausted() {
		t.Errorf("IsExhausted() = true for a nil Remaining, want false")
	}

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	controller := New(settings, &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard))

	chosen, _, reason := controller.intervalForStatus(RequestKindRESTRead, Status{})
	if reason != ReasonBudgetUnavailable {
		t.Fatalf("reason for a zero-value Status = %q, want %q", reason, ReasonBudgetUnavailable)
	}
	if chosen != settings.ReadMinInterval {
		t.Fatalf("chosen interval for a zero-value Status = %s, want exactly the floor %s", chosen, settings.ReadMinInterval)
	}
	if chosen <= 0 {
		t.Fatalf("chosen interval for a zero-value Status must never be zero or negative, got %s", chosen)
	}
}

// TestRefreshUsesTheInjectedStatusSource is P-6 test 5, the behavioural
// half of the P-1 row 12 guard (structural half: test 6).
func TestRefreshUsesTheInjectedStatusSource(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	// A window wide enough that the floor -- not the budget formula --
	// dominates for the whole 51-request run (including the cumulative
	// clock advance from each request's own floor-spacing sleep), so
	// only the StatusRefreshInterval/StatusStaleAfter thresholds this
	// test exists to pin can trigger a second fetch.
	wide := statusPair{
		core:    Status{Limit: 5000, Remaining: 4990, ResetAt: testBaseTime.Add(300 * time.Second)},
		graphQL: Status{Limit: 5000, Remaining: 4990, ResetAt: testBaseTime.Add(300 * time.Second)},
	}
	source := &sequenceStatusSource{responses: []statusPair{wide}}
	controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("request 1: unexpected error: %v", err)
	}
	if source.calls != 1 {
		t.Fatalf("source calls after request 1 = %d, want 1", source.calls)
	}
	controller.AfterRequest(RequestKindRESTRead)

	for i := 2; i <= 50; i++ {
		if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
			t.Fatalf("request %d: unexpected error: %v", i, err)
		}
		controller.AfterRequest(RequestKindRESTRead)
	}
	if source.calls != 1 {
		t.Fatalf("source calls after 50 requests = %d, want still 1 (StatusRefreshInterval not yet reached)", source.calls)
	}

	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("request 51: unexpected error: %v", err)
	}
	if source.calls != 2 {
		t.Fatalf("source calls after request 51 = %d, want 2 (StatusRefreshInterval == 50 reached)", source.calls)
	}

	// Fresh controller: pin StatusStaleAfter == 30s.
	clock2 := newFakeClock(testBaseTime)
	source2 := &sequenceStatusSource{responses: []statusPair{wide}}
	controller2 := New(settings, source2, WithClock(clock2), WithLogger(io.Discard))

	if err := controller2.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("fresh controller request 1: unexpected error: %v", err)
	}
	if source2.calls != 1 {
		t.Fatalf("fresh controller source calls = %d, want 1", source2.calls)
	}
	controller2.AfterRequest(RequestKindRESTRead)

	clock2.now = clock2.now.Add(30 * time.Second)
	if err := controller2.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("fresh controller request after 30s: unexpected error: %v", err)
	}
	if source2.calls != 2 {
		t.Fatalf("fresh controller source calls after advancing 30s = %d, want 2 (StatusStaleAfter == 30s reached)", source2.calls)
	}
}

// TestSleepSpanningResetForcesAStatusRefresh is P-6 test 7, the guard for
// both P-4 preservation traps (the post-sleep refreshRateStatus() call,
// and computing the next interval from the post-refresh status).
func TestSleepSpanningResetForcesAStatusRefresh(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	source := &sequenceStatusSource{
		responses: []statusPair{
			{
				core:    Status{Limit: 5000, Remaining: 100, ResetAt: testBaseTime.Add(60 * time.Second)},
				graphQL: Status{Limit: 5000, Remaining: 5000, ResetAt: testBaseTime.Add(time.Hour)},
			},
			{
				core:    Status{Limit: 5000, Remaining: 5000, ResetAt: testBaseTime.Add(10 * time.Second)},
				graphQL: Status{Limit: 5000, Remaining: 5000, ResetAt: testBaseTime.Add(time.Hour)},
			},
		},
	}
	controller := New(settings, source, WithClock(clock), WithLogger(io.Discard))

	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("BeforeRequest: unexpected error: %v", err)
	}

	// (a) the forced post-sleep refresh: source call count is 2 by the
	// time this single call returns. A tidy-up that drops it leaves the
	// count at 1.
	if source.calls != 2 {
		t.Fatalf("source calls after one BeforeRequest = %d, want 2 (forced post-sleep refresh)", source.calls)
	}
	controller.AfterRequest(RequestKindRESTRead)

	// (b) the NEXT request's Decision carries Remaining == 5000 and
	// Reason == floor -- the interval in force after the wait was
	// computed from the POST-refresh status, not the stale pre-sleep
	// one. Fails independently of (a).
	if err := controller.BeforeRequest(RequestKindRESTRead); err != nil {
		t.Fatalf("next BeforeRequest: unexpected error: %v", err)
	}
	next := lastDecision(controller)
	if next.Remaining != 5000 {
		t.Fatalf("next decision Remaining = %d, want 5000 (post-refresh, not the stale 100)", next.Remaining)
	}
	if next.Reason != ReasonFloor {
		t.Fatalf("next decision Reason = %q, want %q", next.Reason, ReasonFloor)
	}
}
