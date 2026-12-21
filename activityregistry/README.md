<!--
© 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
SPDX-License-Identifier: MIT

Licensed under the MIT License. See LICENSE in the repository root.
https://ayode.institute
-->

# Activity registry: the envelope only

This package is part of the `topi` module and imports only the Go standard
library. It supplies **one generic activity-record envelope** and nothing else.
Use Go 1.27.4 or newer.

An envelope carries an identity, a kind, a producer, a subject, a lifecycle, a
list of references, an **opaque** payload and a digest over its exact canonical
bytes. Which fields the payload carries and what their values mean is the
client's schema for its `Kind`; this package never interprets the payload's
fields.

```go
type Envelope struct {
	Version    int               `json:"version"`
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	Producer   string            `json:"producer"`
	Subject    EnvelopeSubject   `json:"subject"`
	Lifecycle  EnvelopeLifecycle `json:"lifecycle"`
	References []EnvelopeRef     `json:"references,omitempty"`
	Payload    json.RawMessage   `json:"payload"`
	Digest     string            `json:"digest,omitempty"`
}
```

`Version` is `EnvelopeVersion` (2), and it is the only version accepted.

## What the envelope guarantees, and what it refuses

`Seal` and `Verify` enforce exactly these invariants, and no others:

| Rule | Refusal |
|---|---|
| `version` is 2 | any other value |
| `id` matches `^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$` | a shape that could not be a path segment or a selector |
| `kind` is present and at most 128 bytes | an unnamed payload schema |
| `producer` is present | a record that does not say who wrote it |
| `subject.ref` is present | a record that is about nothing |
| `lifecycle.state` is present | a record with no state |
| `payload` is a non-empty JSON **object** | an empty payload, a scalar, or an array |
| each reference has a `name` and a `ref`, and names are unique | an unnamed or duplicated reference |
| `digest` is 64 lowercase hex characters covering the canonical bytes | a forged or truncated digest |

Everything else is the client's business. The package has no opinion about
review, vehicles, or any other domain: there is no union record type here, no
kind list, no producer list, and no vocabulary that only one consumer supplies.

## Encoding and content integrity

`Seal` validates the envelope, renders it canonically, and returns the digest plus
the exact bytes it covers. Canonical form means: object keys sorted, integers
preserved verbatim (never round-tripped through `float64`), no HTML escaping.
Sealing twice is idempotent.

The digest is domain-separated by `topi-activity-envelope/v1\n`, so a byte string
sealed as an envelope cannot verify as anything else this package might one day
digest.

`DecodeEnvelope` strictly decodes one envelope — unknown fields and trailing
content are refused — and then verifies the digest. A decoded envelope is
therefore one whose bytes have not changed since it was sealed.

## Ownership moved to the clients

The payload vocabularies that used to live here do not belong in a public package
whose meaning is supplied by one consumer. The consumers that produce these rows
own their schemas and stores; this repository names none of them, because a public
package that lists one client's kinds is that client's private schema published
by mistake.

The bounded spill store, the replay/join index, the snapshot and query surface and
the shared conformance corpus were removed with them. A consumer that needs a
record store owns that store, because only the consumer knows what its rows mean.

Keeping the envelope is deliberate: it is the part that is genuinely reusable, it
says nothing about any domain, and a consumer that wants a digest-covered,
opaque-payload record does not have to restate it.
