// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package activityregistry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// envelopeDigestPrefix domain-separates an envelope digest from any other digest
// this package computes, so a byte string sealed as one thing cannot verify as
// another.
const envelopeDigestPrefix = "topi-activity-envelope/v1\n"

// EnvelopeVersion is the only envelope version this package accepts.
const EnvelopeVersion = 2

// Envelope is the generic activity record: identity, kind, producer, subject,
// lifecycle, references, an OPAQUE payload, and a digest over all of it.
//
// The payload is deliberately opaque. Which fields it carries, and what their
// values mean, is the client's schema for its Kind; this package enforces the
// envelope's invariants and content integrity, and nothing about the payload.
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

// EnvelopeSubject names what the record is about, as an opaque reference.
type EnvelopeSubject struct {
	Ref string `json:"ref"`
}

// EnvelopeLifecycle bounds the record in time and state. State is the client's
// word; the envelope only requires it to be present.
type EnvelopeLifecycle struct {
	State      string `json:"state"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

// EnvelopeRef is one content-addressed or named reference the record cites.
type EnvelopeRef struct {
	Name string `json:"name"`
	Ref  string `json:"ref"`
}

// ErrEnvelope classifies every envelope this package refuses.
var ErrEnvelope = errors.New("envelope refused")

func envelopeRefuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrEnvelope, fmt.Sprintf(format, args...))
}

// Seal validates the envelope and returns it with its digest set, plus the
// canonical bytes that digest covers. Sealing twice is idempotent.
func Seal(e Envelope) (Envelope, []byte, error) {
	if err := e.validateShape(); err != nil {
		return e, nil, err
	}
	e.Digest = ""
	body, err := canonical(e)
	if err != nil {
		return e, nil, envelopeRefuse("canonical form: %v", err)
	}
	sum := sha256.Sum256(append([]byte(envelopeDigestPrefix), body...))
	e.Digest = hex.EncodeToString(sum[:])
	sealed, err := canonical(e)
	if err != nil {
		return e, nil, envelopeRefuse("canonical form: %v", err)
	}
	return e, sealed, nil
}

// DecodeEnvelope strictly decodes and verifies one envelope, digest included.
func DecodeEnvelope(b []byte) (Envelope, error) {
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	var e Envelope
	if err := decoder.Decode(&e); err != nil {
		return e, envelopeRefuse("%v", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return e, envelopeRefuse("trailing content after the envelope")
	}
	if err := e.Verify(); err != nil {
		return e, err
	}
	return e, nil
}

// Verify checks the envelope's invariants and that its digest covers its bytes.
func (e Envelope) Verify() error {
	if err := e.validateShape(); err != nil {
		return err
	}
	if !shaPattern.MatchString(e.Digest) {
		return envelopeRefuse("digest must be 64 lowercase hex characters")
	}
	claimed := e.Digest
	e.Digest = ""
	body, err := canonical(e)
	if err != nil {
		return envelopeRefuse("canonical form: %v", err)
	}
	sum := sha256.Sum256(append([]byte(envelopeDigestPrefix), body...))
	if hex.EncodeToString(sum[:]) != claimed {
		return envelopeRefuse("digest does not cover these bytes")
	}
	return nil
}

func (e Envelope) validateShape() error {
	if e.Version != EnvelopeVersion {
		return envelopeRefuse("version must be %d", EnvelopeVersion)
	}
	if !isID(e.ID) {
		return envelopeRefuse("id %q is not a valid identifier", e.ID)
	}
	if e.Kind == "" || len(e.Kind) > 128 {
		return envelopeRefuse("kind must name the payload schema the client registered")
	}
	if e.Producer == "" {
		return envelopeRefuse("producer must name the identity that wrote the record")
	}
	if e.Subject.Ref == "" {
		return envelopeRefuse("subject.ref must name what the record is about")
	}
	if e.Lifecycle.State == "" {
		return envelopeRefuse("lifecycle.state must be present")
	}
	if len(e.Payload) == 0 {
		return envelopeRefuse("payload must be present; an empty payload is not a record")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(e.Payload, &object); err != nil || object == nil {
		return envelopeRefuse("payload must be a JSON object, opaque to this package")
	}
	seen := map[string]bool{}
	for _, reference := range e.References {
		if reference.Name == "" || reference.Ref == "" {
			return envelopeRefuse("a reference needs a name and a ref")
		}
		if seen[reference.Name] {
			return envelopeRefuse("reference %q is declared twice", reference.Name)
		}
		seen[reference.Name] = true
	}
	return nil
}
