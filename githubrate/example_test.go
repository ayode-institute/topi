// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate_test

import (
	"fmt"

	"github.com/ayode-institute/topi/githubrate"
)

// A request is classified by the arguments a caller would pass to the GitHub
// CLI, so a caller can decide which budget it consumes before making the call.
func ExampleClassifyGitHubCLIRequest() {
	kind := githubrate.ClassifyGitHubCLIRequest([]string{"api", "graphql", "-f", "query={}"})
	fmt.Println(kind == githubrate.RequestKindGraphQLRead)
	// Output:
	// true
}
