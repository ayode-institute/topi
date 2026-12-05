// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

// Package mcpargs decodes caller-supplied MCP tool-call arguments with
// strict, repository-wide unknown-field rejection.
//
// Before this package existed, every MCP tool in tools/** decoded its
// arguments with a plain json.Unmarshal(params.Arguments, &args), which
// silently drops any field the target struct does not declare. That failure is
// silent and expensive: a caller passes fields it believes the tool accepts, the
// tool ignores them, and the work runs in a degraded mode nobody chose. Decode
// closes that gap for every tool that adopts it: an unknown field is a hard error
// naming the offending field and the full accepted set, not a silent no-op.
package mcpargs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Decode decodes the caller-supplied MCP `arguments` payload into target and
// REJECTS any field target does not declare. A silently-dropped argument is
// indistinguishable from an honored one at the MCP boundary, so the caller
// cannot tell a degenerate run from the one it intended.
//
// Decode deliberately does not special-case absent or empty arguments:
// behaviour for nil/empty/null arguments stays byte-for-byte what
// json.Unmarshal did before this package existed, so unknown-field rejection
// is the only observable behaviour change. Absent or empty arguments still
// produce an error (an empty byte slice has no JSON value to decode), and
// literal JSON null still decodes as a successful no-op, exactly as
// json.Unmarshal(nil, target) and json.Unmarshal([]byte("null"), target)
// behave today.
func Decode(toolName string, arguments json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		acceptedArgumentNames := acceptedArgumentNames(target)
		return fmt.Errorf("invalid arguments for %s: %w (accepted: %s)", toolName, err, strings.Join(acceptedArgumentNames, ", "))
	}
	return nil
}

// acceptedArgumentNames returns the sorted set of JSON field names target
// declares, recursing into embedded (anonymous) structs so a caller sees the
// full decodable surface in one error message rather than having to read Go
// source to self-correct.
func acceptedArgumentNames(target any) []string {
	fieldNames := map[string]struct{}{}
	collectJSONFieldNames(reflect.TypeOf(target), fieldNames)

	sortedFieldNames := make([]string, 0, len(fieldNames))
	for fieldName := range fieldNames {
		sortedFieldNames = append(sortedFieldNames, fieldName)
	}
	sort.Strings(sortedFieldNames)
	return sortedFieldNames
}

// collectJSONFieldNames walks structType's fields, recording each field's
// JSON tag name and recursing into embedded (anonymous) struct fields so
// their promoted fields are included too.
func collectJSONFieldNames(structType reflect.Type, fieldNames map[string]struct{}) {
	for structType != nil && structType.Kind() == reflect.Pointer {
		structType = structType.Elem()
	}
	if structType == nil || structType.Kind() != reflect.Struct {
		return
	}

	for fieldIndex := 0; fieldIndex < structType.NumField(); fieldIndex++ {
		field := structType.Field(fieldIndex)
		if field.Anonymous {
			collectJSONFieldNames(field.Type, fieldNames)
			continue
		}

		jsonTag := field.Tag.Get("json")
		if jsonTag == "" || jsonTag == "-" {
			continue
		}
		fieldName := strings.Split(jsonTag, ",")[0]
		if fieldName == "" {
			continue
		}
		fieldNames[fieldName] = struct{}{}
	}
}

// DeclaresNoArguments reports whether a tool descriptor's inputSchema
// declares no arguments at all: an absent "properties" key, or a
// "properties" value that is present but an empty JSON object. Verified
// bijective against the handler behaviour of the tools that adopt it: every
// tool whose descriptor satisfies this predicate has a handler arm that never
// reads params.Arguments, and every arm that never reads params.Arguments has a
// descriptor satisfying this predicate.
//
// Deliberately NOT keyed on "required": a tool can declare zero REQUIRED
// properties while still decoding several, so a "required"-based predicate
// would wrongly classify it as zero-argument. Only an empty (or absent)
// "properties" object means the tool accepts nothing at all.
func DeclaresNoArguments(inputSchema map[string]any) bool {
	rawProperties, present := inputSchema["properties"]
	if !present {
		return true
	}
	properties, ok := rawProperties.(map[string]any)
	if !ok {
		return false
	}
	return len(properties) == 0
}

// RejectArgumentsForZeroArgumentTool returns an error when toolName's
// descriptor declares NO arguments (per DeclaresNoArguments) but arguments
// carries something other than one of the three legitimate spellings of "no
// arguments": absent/empty, whitespace-only, JSON null, or an empty JSON
// object ("{}", with or without interior whitespace). It returns nil in
// every other case, including whenever the descriptor DOES declare
// arguments — callers install this at a single dispatch seam ahead of the
// per-tool switch, so it must be a no-op for every argument-taking tool.
//
// This closes the gap for zero-argument tools: before it existed, one's
// handler arm never read params.Arguments at all, so a caller that sent a
// stray key (e.g. list_suites {"suite":"17"}) got a full, successful result
// computed from none of its supplied arguments — the exact silent-discard
// defect that Decode fixed for every argument-DECLARING tool, but left
// open for tools that declare none.
func RejectArgumentsForZeroArgumentTool(toolName string, inputSchema map[string]any, arguments json.RawMessage) error {
	if !DeclaresNoArguments(inputSchema) {
		return nil
	}

	trimmed := bytes.TrimSpace(arguments)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return fmt.Errorf("invalid arguments for %s: \"arguments\" must be a JSON object of named arguments, got %s"+
			" — %s accepts no arguments (send {} or omit \"arguments\")",
			toolName, describeJSONKind(trimmed), toolName)
	}
	if len(fields) == 0 {
		return nil
	}

	offendingKeys := make([]string, 0, len(fields))
	for key := range fields {
		offendingKeys = append(offendingKeys, key)
	}
	sort.Strings(offendingKeys)

	quotedKeys := make([]string, 0, len(offendingKeys))
	for _, key := range offendingKeys {
		quotedKeys = append(quotedKeys, fmt.Sprintf("%q", key))
	}

	return fmt.Errorf("invalid arguments for %s: unexpected argument(s) %s — %s accepts no arguments (send {} or omit \"arguments\")",
		toolName, strings.Join(quotedKeys, ", "), toolName)
}

// describeJSONKind names the JSON kind of a raw value for an error message.
// It reads the first byte only: this is for human-readable diagnostics, not
// for validation.
func describeJSONKind(raw []byte) string {
	if len(raw) == 0 {
		return "nothing"
	}
	switch raw[0] {
	case '[':
		return "an array"
	case '"':
		return "a string"
	case 't', 'f':
		return "a boolean"
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return "a number"
	default:
		return "a non-object value"
	}
}
