// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package githubrate

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestControllerNeverExecutesExternalCommands is P-6 test 6, the
// structural half of the P-1 row 12 guard (behavioural half: test 5). A
// lazy reversion could keep the StatusSource parameter and add an
// `if source == nil { exec gh ... }` fallback, which a counting fake
// (test 5) would not observe -- so this walks the package's own non-test
// .go files with go/parser and asserts none imports os/exec. Scoped to
// os/exec alone: os itself is legitimately imported for the default
// os.Stderr logger.
func TestControllerNeverExecutesExternalCommands(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading package directory: %v", err)
	}

	fileSet := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++

		file, err := parser.ParseFile(fileSet, filepath.Join(".", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parsing %s: %v", name, err)
		}
		for _, imp := range file.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if path == "os/exec" {
				t.Fatalf("%s imports os/exec: this package must never shell out (P-1 row 12)", name)
			}
		}
	}

	if checked == 0 {
		t.Fatalf("no non-test .go files found in the package directory -- test cannot verify anything")
	}
}
