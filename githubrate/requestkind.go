// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import (
	"regexp"
	"strings"
	"time"
)

// RequestKind classifies a single GitHub request so the Controller can
// decide which rate budget it consumes (if any) and which floor interval
// applies to it.
type RequestKind int

const (
	// RequestKindDirect is a request that carries no rate-limit
	// implication at all (e.g. `gh auth ...`) and bypasses every gate.
	RequestKindDirect RequestKind = iota
	// RequestKindRESTRead is an ordinary REST read and consumes the core budget.
	RequestKindRESTRead
	// RequestKindRESTSearch consumes GitHub's independent search quota,
	// which is much smaller than the ordinary REST core quota.
	RequestKindRESTSearch
	// RequestKindRESTMutate is a REST write; it consumes the core budget and the mutative
	// floor interval.
	RequestKindRESTMutate
	// RequestKindGraphQLRead is a GraphQL query and consumes the GraphQL points budget.
	RequestKindGraphQLRead
	// RequestKindGraphQLMutate is a GraphQL mutation; it consumes the GraphQL budget and the
	// mutative floor interval.
	RequestKindGraphQLMutate
	// RequestKindRateLimitStatus is the rate-limit status check itself; it
	// must never be gated by the very budget it is querying.
	RequestKindRateLimitStatus
)

// MinimumInterval returns the floor spacing this kind must respect between
// consecutive requests of its own resource, per settings.
func (kind RequestKind) MinimumInterval(settings Settings) time.Duration {
	switch kind {
	case RequestKindRESTMutate, RequestKindGraphQLMutate:
		return settings.MutativeMinInterval
	case RequestKindRESTRead, RequestKindRESTSearch, RequestKindGraphQLRead:
		return settings.ReadMinInterval
	default:
		return 0
	}
}

// Resource reports which independent rate budget this kind consumes, and
// whether it consumes one at all -- RequestKindDirect and
// RequestKindRateLimitStatus consume none.
func (kind RequestKind) Resource() (Resource, bool) {
	switch kind {
	case RequestKindRESTRead, RequestKindRESTMutate:
		return ResourceCore, true
	case RequestKindRESTSearch:
		return ResourceSearch, true
	case RequestKindGraphQLRead, RequestKindGraphQLMutate:
		return ResourceGraphQL, true
	default:
		return "", false
	}
}

// ClassifyGitHubCLIRequest inspects a `gh` CLI argv (as passed to
// exec.Command) and classifies it into a RequestKind. This is the `gh`
// CLI-specific classifier used by callers (such as
// tools/update-deployment-issues) that drive the `gh` binary directly; a
// caller with its own *http.Request (such as githubsource) classifies from
// method/path instead and never needs this function.
func ClassifyGitHubCLIRequest(arguments []string) RequestKind {
	if len(arguments) == 0 {
		return RequestKindDirect
	}

	if arguments[0] == "auth" {
		return RequestKindDirect
	}

	if arguments[0] == "issue" && len(arguments) > 1 && arguments[1] == "edit" {
		return RequestKindRESTMutate
	}

	if arguments[0] != "api" {
		return RequestKindDirect
	}

	if len(arguments) > 1 && arguments[1] == "rate_limit" {
		return RequestKindRateLimitStatus
	}

	if len(arguments) > 1 && arguments[1] == "graphql" {
		if graphQLRequestIsMutation(arguments) {
			return RequestKindGraphQLMutate
		}
		return RequestKindGraphQLRead
	}

	if apiMethodIsMutative(arguments) {
		return RequestKindRESTMutate
	}
	return RequestKindRESTRead
}

func graphQLRequestIsMutation(arguments []string) bool {
	for index := 0; index < len(arguments)-1; index++ {
		if arguments[index] != "-f" {
			continue
		}
		if !strings.HasPrefix(arguments[index+1], "query=") {
			continue
		}
		query := strings.TrimSpace(strings.TrimPrefix(arguments[index+1], "query="))
		return strings.HasPrefix(query, "mutation") || strings.Contains(query, "\nmutation")
	}
	return false
}

func apiMethodIsMutative(arguments []string) bool {
	for index := 0; index < len(arguments)-1; index++ {
		if arguments[index] != "--method" {
			continue
		}

		switch strings.ToUpper(arguments[index+1]) {
		case "POST", "PUT", "PATCH", "DELETE":
			return true
		default:
			return false
		}
	}
	return false
}

var rateLimitErrorPattern = regexp.MustCompile(`(?i)(rate limit exceeded|secondary rate limit)`)

// IsRateLimitErrorMessage reports whether message looks like a GitHub
// primary or secondary rate-limit error, as GitHub renders it in a `gh`
// CLI stderr message.
func IsRateLimitErrorMessage(message string) bool {
	return rateLimitErrorPattern.MatchString(message)
}
