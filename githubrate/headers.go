// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import (
	"net/http"
	"strconv"
)

// RateLimitHeaders captures the rate-limit headers GitHub returns on every
// REST and GraphQL response. Any missing or unparseable header leaves the
// corresponding field nil rather than a zero value, so "not present" and
// "present as zero" stay distinguishable. This moved verbatim (in
// behaviour) from tools/report-history/internal/githubsource/ratelimit.go,
// which now keeps a type alias to this type -- see that file's doc
// comment.
type RateLimitHeaders struct {
	Remaining  *int
	Reset      *int64
	Used       *int
	RetryAfter *int
}

// ParseRateLimitHeaders reads x-ratelimit-remaining/-reset/-used and
// retry-after from header. The library takes http.Header rather than
// *http.Response so it carries no response-shaped coupling.
func ParseRateLimitHeaders(header http.Header) RateLimitHeaders {
	var headers RateLimitHeaders
	if v, ok := parseIntHeader(header, "X-RateLimit-Remaining"); ok {
		headers.Remaining = &v
	}
	if v, ok := parseInt64Header(header, "X-RateLimit-Reset"); ok {
		headers.Reset = &v
	}
	if v, ok := parseIntHeader(header, "X-RateLimit-Used"); ok {
		headers.Used = &v
	}
	if v, ok := parseIntHeader(header, "Retry-After"); ok {
		headers.RetryAfter = &v
	}
	return headers
}

// IsExhausted reports whether the captured rate limit indicates the
// primary quota is exhausted (remaining == 0).
func (headers RateLimitHeaders) IsExhausted() bool {
	return headers.Remaining != nil && *headers.Remaining == 0
}

func parseIntHeader(header http.Header, name string) (int, bool) {
	raw := header.Get(name)
	if raw == "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return n, true
}

func parseInt64Header(header http.Header, name string) (int64, bool) {
	raw := header.Get(name)
	if raw == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}
