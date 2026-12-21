<!--
© 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
SPDX-License-Identifier: MIT

Licensed under the MIT License. See LICENSE in the repository root.
https://ayode.institute
-->

# topi

Generic tools an agent host uses — one command (`jcshash`) and three libraries —
nothing about any particular client's process, roles, repositories or schemas.

![A male topi in Queen Elizabeth National Park, Uganda](https://upload.wikimedia.org/wikipedia/commons/thumb/2/28/Topi_%28Damaliscus_lunatus_jimela%29_male.jpg/960px-Topi_%28Damaliscus_lunatus_jimela%29_male.jpg)

*A male topi (Damaliscus lunatus jimela) in Queen Elizabeth National Park, Uganda; the topi is an East African savanna antelope of the Serengeti–Mara plains and Uganda's grasslands. Photograph: Charles J. Sharp, CC BY-SA 4.0, via [Wikimedia Commons](https://commons.wikimedia.org/wiki/File:Topi_%28Damaliscus_lunatus_jimela%29_male.jpg).*

`topi` exists so that tools used by more than one agent host live in one place,
with one version and one test suite, instead of being copied into (or hidden
inside) the host that happened to need them first.

| Tool | Package / binary | What it provides |
| --- | --- | --- |
| `mcpargs` | `mcpargs` (package `mcpargs`; library, no binary) | Strict decoding of MCP tool-call arguments: unknown fields refused, zero-argument tools refused, named refusals |
| `jcshash` | `cmd/jcshash` | RFC 8785 canonical JSON and its SHA-256, for one JSON or YAML file |
| `githubrate` | `githubrate` (package `githubrate`) | GitHub rate-limit accounting and back-off decisions, GraphQL budget observation, rate-limit header parsing, request classification |
| `activityregistry` | `activityregistry` | One generic activity-record envelope (identity, kind, producer, subject, lifecycle, references, opaque payload, digest) and its content-integrity verification. It carries no domain vocabulary and no store. |

`mcpargs` also exposes `DeclaresNoArguments` and
`RejectArgumentsForZeroArgumentTool`, which refuse a non-empty argument object
sent to a tool whose descriptor declares no properties at all.

## Contents

- [Install](#install)
- [Commands](#commands)
- [The record envelope](#the-record-envelope)
- [Build and validate](#build-and-validate)
- [The genericity rule](#the-genericity-rule)
- [Status](#status)
- [Documentation](#documentation)
- [License](#license)
- [About ĀYŌDÈ](#about-āyōdè)

## Install

Go 1.27.4 or newer, on any platform Go supports. Nothing here needs network
access, credentials, or a particular operating system; the tests run on Linux in CI.

```sh
go install github.com/ayode-institute/topi/cmd/jcshash@latest
```

The libraries are imported rather than installed:

```sh
go get github.com/ayode-institute/topi/activityregistry \
       github.com/ayode-institute/topi/githubrate \
       github.com/ayode-institute/topi/mcpargs
```

## Commands

### jcshash

```sh
jcshash -file event.json            # -format auto reads the extension
jcshash -file event.yaml            # a YAML document canonicalizes to the same bytes
jcshash -file event.json -format json
```

One JSON object on standard output:

```json
{"canonical":"{\"a\":\"x\",\"b\":1}","sha256":"…","sizeBytes":15}
```

`-format` is `auto`, `json` or `yaml`; `auto` reads `.yaml` and `.yml` as YAML
and otherwise tries JSON first, then YAML. An unreadable file, an unsupported
format, or input that will not canonicalize exits non-zero with the reason on
standard error.

## The record envelope

The public contract is the envelope, not the payload:

```json
{ "version": 2, "id": "…", "kind": "client.declared.kind",
  "producer": "opaque identity", "subject": {"ref": "opaque"},
  "lifecycle": {"state": "…", "startedAt": "…", "finishedAt": "…"},
  "references": [{"name": "…", "ref": "…"}],
  "payload": {"client": "opaque"},
  "digest": "…" }
```

`kind` names the payload schema a client registered; this project enforces the
envelope's invariants and its content digest, and nothing about what the payload
means. A client may therefore change what it records without a release here.

The envelope is all that remains here. The `Record` type that used to sit beside
it — a union of one client's kinds, with a producer list — is gone, and so are the
bounded store, the replay/join index, the snapshot/query surface and the
conformance corpus that served it. Those schemas now live with the clients that
give their kinds meaning. A public package whose meaning is supplied by a single
consumer is that consumer's private schema published by mistake.

## Build and validate

```sh
make check          # gofmt, go vet, go test -count=1 ./...
make build          # compile every package (no executable is written; use go install for jcshash)
```

Each library package carries its own tests; `cmd/jcshash` has no test file. They
use no network and no credentials.

## The genericity rule

Nothing in a package's exported API or user-facing messages may name a client.
No role keys, no repository slugs, no stack, schema, issue or project identifiers,
no client vocabulary in exported names or messages. A tool that needs a client
fact takes it as a parameter or a configuration file; a tool whose interface would
differ per client belongs to that client, not here. Non-exported provenance
comments may record where code came from; they are not part of the contract.

This is why the record vocabulary left. An envelope that says "identity, kind,
producer, subject, lifecycle, references, opaque payload, digest" names nobody; a
union record type that lists `review`, `segment`, `checkpoint`, `findings` and
`posting` names one client twice — once in the kinds and once in the producer
column. The envelope stayed because it is the reusable part, and the domain
schemas went to the clients that produce them.

## Status

`v0.x`, pre-release. The packages are in use and the record envelope is versioned
(`version: 2`), but no compatibility promise is published yet: a breaking change
may land in a minor release, and its commit message says so. The envelope's own
surface is `Seal`, `DecodeEnvelope`, `Verify`, `EnvelopeVersion`, the
`ErrEnvelope` refusal sentinel, and the four envelope types; that is the whole
contract this repository offers for records.

## Documentation

Full API documentation is published on pkg.go.dev:

- [activityregistry](https://pkg.go.dev/github.com/ayode-institute/topi/activityregistry)
- [githubrate](https://pkg.go.dev/github.com/ayode-institute/topi/githubrate)
- [mcpargs](https://pkg.go.dev/github.com/ayode-institute/topi/mcpargs)

Each library package documents every exported declaration; `mcpargs` and
`githubrate` carry runnable examples, and `activityregistry`'s seal/decode round
trip is covered by tests.

Repository workflow and development setup are documented in
[AGENTS.md](AGENTS.md), [.agents/workflow.md](.agents/workflow.md) and
[.agents/repository.md](.agents/repository.md).

## License

MIT; see [LICENSE](LICENSE). Third-party notices are preserved in
[THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt). See
[CONTRIBUTING.md](CONTRIBUTING.md) for contributions and
[SECURITY.md](SECURITY.md) for private security reporting.

## About ĀYŌDÈ

ĀYŌDÈ is a public benefit corporation dedicated to advancing youth through
opportunities in digital education. As part of that public mission, we develop our
internal tooling in the open and release it under the [MIT License](LICENSE), so
that what we build for our own programs can be inspected, reused and improved by
anyone.

This project is one of the components we have chosen to release; our educational
platform and client applications are proprietary. Learn more at
[ayode.institute](https://ayode.institute).
