// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package mcpargs_test

import (
	"encoding/json"
	"fmt"

	"github.com/ayode-institute/topi/mcpargs"
)

// Arguments are matched against the target exactly: a key the tool did not
// declare is refused rather than ignored.
func ExampleDecode() {
	type Input struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}

	var ok Input
	err := mcpargs.Decode("example", json.RawMessage(`{"name":"x","count":2}`), &ok)
	fmt.Println(err)
	fmt.Println(ok.Name, ok.Count)

	var undeclared Input
	err = mcpargs.Decode("example", json.RawMessage(`{"name":"x","extra":2}`), &undeclared)
	fmt.Println(err)
	// Output:
	// <nil>
	// x 2
	// invalid arguments for example: json: unknown field "extra" (accepted: count, name)
}
