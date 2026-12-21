// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

// Command jcshash prints the RFC 8785 canonical form of one JSON or YAML file,
// with its SHA-256 and byte length, as a JSON object on standard output.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gowebpki/jcs"
	"gopkg.in/yaml.v3"
)

type result struct {
	Canonical string `json:"canonical"`
	SHA256    string `json:"sha256"`
	SizeBytes int    `json:"sizeBytes"`
}

func main() {
	filePath := flag.String("file", "", "Path to a JSON or YAML file to canonicalize")
	format := flag.String("format", "auto", "Input format: auto, json, or yaml")
	flag.Parse()

	if *filePath == "" {
		fmt.Fprintln(os.Stderr, "Missing required flag: -file")
		os.Exit(2)
	}

	bytes, err := os.ReadFile(*filePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(2)
	}

	canonicalBytes, err := canonicalize(bytes, *filePath, *format)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(2)
	}

	sum := sha256.Sum256(canonicalBytes)
	out := result{
		Canonical: string(canonicalBytes),
		SHA256:    hex.EncodeToString(sum[:]),
		SizeBytes: len(canonicalBytes),
	}

	encoder := json.NewEncoder(os.Stdout)
	if err := encoder.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(2)
	}
}

func canonicalize(bytes []byte, filePath string, format string) ([]byte, error) {
	switch format {
	case "json":
		return canonicalizeJSON(bytes)
	case "yaml":
		return canonicalizeYAML(bytes)
	case "auto":
		if extension := filepath.Ext(filePath); extension == ".yaml" || extension == ".yml" {
			return canonicalizeYAML(bytes)
		}

		canonicalBytes, err := canonicalizeJSON(bytes)
		if err == nil {
			return canonicalBytes, nil
		}

		canonicalBytes, yamlErr := canonicalizeYAML(bytes)
		if yamlErr == nil {
			return canonicalBytes, nil
		}

		return nil, err
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
}

func canonicalizeJSON(bytes []byte) ([]byte, error) {
	canonicalBytes, err := jcs.Transform(bytes)
	if err != nil {
		if !json.Valid(bytes) {
			return nil, fmt.Errorf("invalid JSON payload")
		}
		return nil, err
	}

	return canonicalBytes, nil
}

func canonicalizeYAML(bytes []byte) ([]byte, error) {
	var payload any
	if err := yaml.Unmarshal(bytes, &payload); err != nil {
		return nil, fmt.Errorf("invalid YAML payload: %w", err)
	}

	normalized, err := normalizeYAMLValue(payload)
	if err != nil {
		return nil, err
	}

	jsonBytes, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal YAML as JSON: %w", err)
	}

	canonicalBytes, err := jcs.Transform(jsonBytes)
	if err != nil {
		return nil, err
	}

	return canonicalBytes, nil
}

func normalizeYAMLValue(value any) (any, error) {
	switch typedValue := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typedValue))
		for key, child := range typedValue {
			normalizedChild, err := normalizeYAMLValue(child)
			if err != nil {
				return nil, err
			}
			result[key] = normalizedChild
		}
		return result, nil
	case map[any]any:
		result := make(map[string]any, len(typedValue))
		for key, child := range typedValue {
			keyString, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("invalid YAML object key type %T", key)
			}
			normalizedChild, err := normalizeYAMLValue(child)
			if err != nil {
				return nil, err
			}
			result[keyString] = normalizedChild
		}
		return result, nil
	case []any:
		result := make([]any, len(typedValue))
		for index, child := range typedValue {
			normalizedChild, err := normalizeYAMLValue(child)
			if err != nil {
				return nil, err
			}
			result[index] = normalizedChild
		}
		return result, nil
	default:
		return typedValue, nil
	}
}
