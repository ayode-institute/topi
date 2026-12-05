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

// TestClassifyGitHubCLIRequest migrated from
// tools/update-deployment-issues/main_test.go's TestClassifyGitHubRequest
// (P-6): it will not compile once its symbols leave package main, so it
// moves here against the exported classifier.
func TestClassifyGitHubCLIRequest(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		arguments []string
		want      RequestKind
	}{
		{
			name:      "rest read",
			arguments: []string{"api", "repos/owner/repo/commits/sha/pulls"},
			want:      RequestKindRESTRead,
		},
		{
			name:      "rest mutate",
			arguments: []string{"api", "--method", "POST", "repos/owner/repo/labels"},
			want:      RequestKindRESTMutate,
		},
		{
			name:      "graphql read",
			arguments: []string{"api", "graphql", "-f", "query=query { viewer { login } }"},
			want:      RequestKindGraphQLRead,
		},
		{
			name:      "graphql mutate",
			arguments: []string{"api", "graphql", "-f", "query=mutation { ping }"},
			want:      RequestKindGraphQLMutate,
		},
		{
			name:      "issue edit",
			arguments: []string{"issue", "edit", "123", "--add-label", "DEPLOYED-DEV"},
			want:      RequestKindRESTMutate,
		},
		{
			name:      "rate limit status",
			arguments: []string{"api", "rate_limit"},
			want:      RequestKindRateLimitStatus,
		},
	}

	for _, testCase := range testCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := ClassifyGitHubCLIRequest(testCase.arguments)
			if got != testCase.want {
				t.Fatalf("unexpected request kind: got %v want %v", got, testCase.want)
			}
		})
	}
}

// TestSustainableIntervalFromRateStatus migrated from
// tools/update-deployment-issues/main_test.go (P-6): rewritten against the
// fake clock and the new max(1, ...) semantics (P-1 row 18); its original
// assertion of ~1s for reserve+10 over a 10s window still holds.
func TestSustainableIntervalFromRateStatus(t *testing.T) {
	t.Parallel()

	clock := newFakeClock(testBaseTime)
	settings := DefaultSettings()
	controller := New(settings, &fixedStatusSource{}, WithClock(clock), WithLogger(io.Discard))

	status := Status{
		Limit:     5000,
		Remaining: settings.PrimaryReserve + 10,
		ResetAt:   testBaseTime.Add(10 * time.Second),
	}

	chosen, _, reason := controller.intervalForStatus(RequestKindRESTRead, status)
	// (10s + 2s padding) / 10 == 1.2s; the original test allowed
	// 900ms-1100ms for an un-padded ~1s -- widen the tolerance slightly
	// to account for the now-included ResetPadding (P-1 row 5).
	if chosen < 1100*time.Millisecond || chosen > 1300*time.Millisecond {
		t.Fatalf("unexpected interval: %s", chosen)
	}
	if reason != ReasonBudgetPaced {
		t.Fatalf("reason = %q, want %q", reason, ReasonBudgetPaced)
	}
}
