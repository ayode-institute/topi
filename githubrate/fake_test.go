// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import "time"

// fakeClock is a deterministic Clock: Sleep advances now by exactly the
// requested duration (and records it) rather than sleeping for real, so the
// whole test suite runs in well under a second.
type fakeClock struct {
	now   time.Time
	slept []time.Duration
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start}
}

func (f *fakeClock) Now() time.Time { return f.now }

func (f *fakeClock) Sleep(d time.Duration) {
	f.slept = append(f.slept, d)
	f.now = f.now.Add(d)
}

// fixedStatusSource always returns the same core/graphQL snapshot, and
// counts how many times it was called.
type fixedStatusSource struct {
	core, graphQL Status
	calls         int
}

func (s *fixedStatusSource) FetchRateStatus() (Status, Status, error) {
	s.calls++
	return s.core, s.graphQL, nil
}

// sequenceStatusSource returns a different response on each call (the last
// response repeats once the sequence is exhausted), and counts calls.
type sequenceStatusSource struct {
	responses []statusPair
	calls     int
}

type statusPair struct {
	core, graphQL Status
}

func (s *sequenceStatusSource) FetchRateStatus() (Status, Status, error) {
	index := s.calls
	if index >= len(s.responses) {
		index = len(s.responses) - 1
	}
	s.calls++
	p := s.responses[index]
	return p.core, p.graphQL, nil
}

// lastDecision returns the most recently recorded Decision. Callers must
// only use it when at least one Decision has been recorded.
func lastDecision(c *Controller) Decision {
	decisions := c.Decisions()
	return decisions[len(decisions)-1]
}
