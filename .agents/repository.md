<!--
© 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
SPDX-License-Identifier: MIT

Licensed under the MIT License. See LICENSE in the repository root.
https://ayode.institute
-->

# This repository

Topi holds generic tools that more than one agent host uses, so they live in one
place with one version and one test suite instead of being copied into whichever
host needed them first.

## Layout

| Path | What lives there |
|---|---|
| `mcpargs/` | strict decoding of MCP tool-call arguments |
| `cmd/jcshash` | RFC 8785 canonical JSON and its SHA-256 |
| `githubrate/` | GitHub rate-limit accounting and back-off decisions |
| `activityregistry/` | the generic activity-record envelope and its integrity checks |

## Commands

| Command | What it proves |
|---|---|
| `make check` | `gofmt`, `go vet ./...`, and `go test ./...` |
| `make build` | every package builds |

## Environment

Go 1.27.4. Tests use no network and no credentials.

## Invariants that must hold

- Generic means generic. No client's role names, repository slugs, stack model,
  schema, issue numbers, or vocabulary appear here — not in code, fixtures,
  examples, comments, or documentation.
- A tool that needs such a fact takes it as a parameter or from a configuration
  file. A tool whose interface would differ per client does not belong here.
- Every change is measured: a new behaviour needs a test that fails without it.
- A refusal is a first-class result: name the input that was refused, never
  repair it silently.

## Code search

`.puku.json` configures the curated documentation and source paths used by
puku's semantic and hybrid search. When puku is available, use
`puku query callers|affected|symbol|references|explain` for code-graph
questions and `puku query lexical|exact|semantic|hybrid` for text evidence; the
index must exist (`puku index build` or `puku index refresh`). Puku is a static
index: verify cited files and never treat an unavailable or stale index as
coverage.

## Out of scope

Client-specific tools, and any package whose interface would change per consumer.
