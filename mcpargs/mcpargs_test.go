// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package mcpargs

import (
	"strings"
	"testing"
)

type testArgs struct {
	Name  string `json:"name,omitempty"`
	Count int    `json:"count,omitempty"`
}

type testEmbeddedArgs struct {
	testArgs
	Extra string `json:"extra,omitempty"`
}

func TestDecodeRejectsUnknownFieldAndNamesIt(t *testing.T) {
	var args testArgs
	err := Decode("test_tool", []byte(`{"name":"a","bogus":1}`), &args)
	if err == nil {
		t.Fatal("expected an error for an unknown field")
	}
	if !strings.Contains(err.Error(), `unknown field "bogus"`) {
		t.Fatalf("expected error to name the unknown field, got %q", err.Error())
	}
}

func TestDecodeErrorListsAcceptedFieldSet(t *testing.T) {
	var args testArgs
	err := Decode("test_tool", []byte(`{"bogus":1}`), &args)
	if err == nil {
		t.Fatal("expected an error for an unknown field")
	}
	if !strings.Contains(err.Error(), "accepted: count, name") {
		t.Fatalf("expected error to list the accepted field set, got %q", err.Error())
	}
}

func TestDecodeAcceptsFullyDeclaredPayloadUnchanged(t *testing.T) {
	var args testArgs
	if err := Decode("test_tool", []byte(`{"name":"a","count":3}`), &args); err != nil {
		t.Fatalf("expected a fully-declared payload to decode without error, got %v", err)
	}
	if args.Name != "a" || args.Count != 3 {
		t.Fatalf("expected fields to be populated as sent, got %+v", args)
	}
}

func TestDecodeCollectsEmbeddedStructFieldTags(t *testing.T) {
	var args testEmbeddedArgs
	if err := Decode("test_tool", []byte(`{"name":"a","extra":"b"}`), &args); err != nil {
		t.Fatalf("expected embedded and outer fields to decode without error, got %v", err)
	}
	if args.Name != "a" || args.Extra != "b" {
		t.Fatalf("expected embedded and outer fields to be populated, got %+v", args)
	}

	err := Decode("test_tool", []byte(`{"bogus":1}`), &args)
	if err == nil {
		t.Fatal("expected an error for an unknown field")
	}
	if !strings.Contains(err.Error(), "accepted: count, extra, name") {
		t.Fatalf("expected accepted set to include embedded struct fields, got %q", err.Error())
	}
}

func TestDecodeTreatsNullArgumentsAsSuccessfulNoOp(t *testing.T) {
	args := testArgs{Name: "unchanged", Count: 7}
	if err := Decode("test_tool", []byte(`null`), &args); err != nil {
		t.Fatalf("expected null arguments to be a successful no-op, got %v", err)
	}
	if args.Name != "unchanged" || args.Count != 7 {
		t.Fatalf("expected null arguments to leave target unchanged, got %+v", args)
	}
}

func TestDecodeTreatsEmptyArgumentsAsError(t *testing.T) {
	var args testArgs
	if err := Decode("test_tool", nil, &args); err == nil {
		t.Fatal("expected empty/absent arguments to remain an error, matching json.Unmarshal's pre-existing behaviour")
	}
}

// zeroArgumentSchema and nonEmptySchema model the two descriptor shapes
// DeclaresNoArguments must discriminate between: a tool that declares no
// properties at all (the zero-argument set) and a tool that
// declares at least one property (every other tool, unaffected by this
// guard).
var zeroArgumentSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{},
}

var zeroArgumentSchemaAbsentProperties = map[string]any{
	"type": "object",
}

var nonEmptySchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"suite": map[string]any{"type": "string"},
	},
}

func TestDeclaresNoArgumentsTrueForEmptyOrAbsentProperties(t *testing.T) {
	if !DeclaresNoArguments(zeroArgumentSchema) {
		t.Fatal("expected an empty properties object to declare no arguments")
	}
	if !DeclaresNoArguments(zeroArgumentSchemaAbsentProperties) {
		t.Fatal("expected an absent properties key to declare no arguments")
	}
}

func TestDeclaresNoArgumentsFalseWhenPropertiesDeclared(t *testing.T) {
	if DeclaresNoArguments(nonEmptySchema) {
		t.Fatal("expected a schema with at least one property to declare arguments")
	}
}

func TestRejectArgumentsForZeroArgumentToolAcceptsEveryLegitimateNoArgumentsSpelling(t *testing.T) {
	spellings := map[string][]byte{
		"absent":            nil,
		"empty byte slice":  []byte(""),
		"whitespace only":   []byte("   \n\t"),
		"literal null":      []byte("null"),
		"empty object":      []byte("{}"),
		"empty object w/ws": []byte("{ \n }"),
	}
	for name, raw := range spellings {
		t.Run(name, func(t *testing.T) {
			if err := RejectArgumentsForZeroArgumentTool("list_suites", zeroArgumentSchema, raw); err != nil {
				t.Fatalf("expected %s to be accepted for a zero-argument tool, got %v", name, err)
			}
		})
	}
}

func TestRejectArgumentsForZeroArgumentToolRejectsNonEmptyObject(t *testing.T) {
	err := RejectArgumentsForZeroArgumentTool("list_suites", zeroArgumentSchema, []byte(`{"suite":"17"}`))
	if err == nil {
		t.Fatal("expected an error for a non-empty object sent to a zero-argument tool")
	}
	if !strings.Contains(err.Error(), `invalid arguments for list_suites`) {
		t.Fatalf("expected error to name the tool with the error-family prefix, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), `"suite"`) {
		t.Fatalf("expected error to name the offending key, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "accepts no arguments") {
		t.Fatalf("expected error to say the tool accepts no arguments, got %q", err.Error())
	}
}

func TestRejectArgumentsForZeroArgumentToolNamesEveryOffendingKeySorted(t *testing.T) {
	err := RejectArgumentsForZeroArgumentTool("list_suites", zeroArgumentSchema, []byte(`{"zebra":1,"apple":2}`))
	if err == nil {
		t.Fatal("expected an error for multiple unexpected keys")
	}
	appleIndex := strings.Index(err.Error(), `"apple"`)
	zebraIndex := strings.Index(err.Error(), `"zebra"`)
	if appleIndex == -1 || zebraIndex == -1 {
		t.Fatalf("expected both offending keys to be named, got %q", err.Error())
	}
	if appleIndex > zebraIndex {
		t.Fatalf("expected offending keys to be sorted (apple before zebra), got %q", err.Error())
	}
}

func TestRejectArgumentsForZeroArgumentToolRejectsNonObjectPayload(t *testing.T) {
	err := RejectArgumentsForZeroArgumentTool("list_suites", zeroArgumentSchema, []byte(`[1,2]`))
	if err == nil {
		t.Fatal("expected an error for a non-object payload")
	}
	if !strings.Contains(err.Error(), "an array") {
		t.Fatalf("expected error to describe the JSON kind, got %q", err.Error())
	}

	err = RejectArgumentsForZeroArgumentTool("list_suites", zeroArgumentSchema, []byte(`"x"`))
	if err == nil {
		t.Fatal("expected an error for a bare string payload")
	}
	if !strings.Contains(err.Error(), "a string") {
		t.Fatalf("expected error to describe the JSON kind, got %q", err.Error())
	}
}

func TestRejectArgumentsForZeroArgumentToolIsInertWhenSchemaDeclaresProperties(t *testing.T) {
	if err := RejectArgumentsForZeroArgumentTool("run_specs", nonEmptySchema, []byte(`{"suite":"17"}`)); err != nil {
		t.Fatalf("expected the guard to be a no-op for a tool whose descriptor declares properties, got %v", err)
	}
	if err := RejectArgumentsForZeroArgumentTool("run_specs", nonEmptySchema, []byte(`{"bogus":true}`)); err != nil {
		t.Fatalf("expected the guard to be a no-op even for an unknown key, since Decode owns unknown-field rejection for argument-declaring tools, got %v", err)
	}
}
