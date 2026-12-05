// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import "time"

// Reason names why a Decision chose the interval it chose.
type Reason string

const (
	// ReasonFloor means the kind's minimum spacing interval was chosen
	// because the budget-derived interval did not exceed it.
	ReasonFloor Reason = "floor"
	// ReasonBudgetPaced means the interval was widened beyond the floor
	// to sustain the remaining budget until reset.
	ReasonBudgetPaced Reason = "budgetPaced"
	// ReasonRetryAfter means an explicit Retry-After value was honoured
	// as a hard stop.
	ReasonRetryAfter Reason = "retryAfter"
	// ReasonSecondaryBackoff means a secondary (abuse) rate limit was
	// hit with no explicit Retry-After value and no primary depletion,
	// so the fixed secondary retry delay was used.
	ReasonSecondaryBackoff Reason = "secondaryBackoff"
	// ReasonPrimaryReset means a rate-limit error was hit with the
	// primary budget already at zero, so the wait is until the primary
	// window resets.
	ReasonPrimaryReset Reason = "primaryReset"
	// ReasonBudgetUnavailable means no valid rate-budget snapshot was
	// available (e.g. absent/unparseable headers, or a StatusSource
	// that could not be reached), so the kind's floor interval was used
	// as a safe degrade rather than pacing at zero or panicking.
	ReasonBudgetUnavailable Reason = "budgetUnavailable"
)

// Decision records one pacing decision the Controller made, so a slow run
// is explainable (from the caller's run record / evidence_json) rather than
// looking hung.
type Decision struct {
	At             time.Time
	Resource       Resource
	Kind           RequestKind
	MinInterval    time.Duration
	BudgetInterval time.Duration
	ChosenInterval time.Duration
	Slept          time.Duration
	Remaining      int
	Limit          int
	ResetAt        time.Time
	Reason         Reason
}

// decisionRingCapacity bounds Controller.decisions so a long-running
// collection cannot grow the ring unboundedly.
const decisionRingCapacity = 256

// Decisions returns a copy of the bounded ring of pacing decisions recorded
// so far, oldest first.
func (c *Controller) Decisions() []Decision {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([]Decision, len(c.decisions))
	copy(out, c.decisions)
	return out
}

// recordDecisionLocked appends d to the ring. Callers must hold c.mu.
func (c *Controller) recordDecisionLocked(d Decision) {
	if len(c.decisions) >= decisionRingCapacity {
		c.decisions = append(c.decisions[1:], d)
		return
	}
	c.decisions = append(c.decisions, d)
}
