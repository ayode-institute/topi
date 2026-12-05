// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

// Package activityregistry is a generic activity-record ENVELOPE, and nothing
// more.
//
// One envelope carries an identity, a kind, a producer, a subject, a lifecycle, a
// list of references, an OPAQUE payload and a digest over its exact canonical
// bytes. Which fields the payload carries, and what their values mean, is the
// client's schema for its Kind: this package never looks inside it.
//
// It used to be much more than this — a union record type naming one client's
// kinds, a bounded spill store, a replay index, a snapshot/query surface and a
// conformance corpus. That vocabulary had exactly one client, and a public package
// whose meaning is supplied by one consumer is not a contract; it is that
// consumer's private schema published by mistake. The record types, the store and
// the read side now live where their meaning does.
//
// Keeping the envelope is deliberate. An envelope is the part that is genuinely
// reusable: it says nothing about review, or vehicles, or anything else, and a
// consumer that wants a digest-covered, opaque-payload record does not need to
// restate it. Both `Seal` and `DecodeEnvelope` are here because the digest is only
// worth having if the same package checks it.
package activityregistry
