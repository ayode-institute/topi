// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package activityregistry

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func sampleEnvelope() Envelope {
	return Envelope{
		Version:  EnvelopeVersion,
		ID:       "rec_01",
		Kind:     "client.example.unit",
		Producer: "fixture-producer",
		Subject:  EnvelopeSubject{Ref: "unit/42"},
		Lifecycle: EnvelopeLifecycle{State: "finished", StartedAt: "2026-12-04T00:00:00Z",
			FinishedAt: "2026-12-04T00:05:00Z"},
		References: []EnvelopeRef{{Name: "evidence", Ref: "blob/sha256/abc"}},
		Payload:    json.RawMessage(`{"anything":"the client decides"}`),
	}
}

func TestEnvelopeRoundTrip(t *testing.T) {
	sealed, body, err := Seal(sampleEnvelope())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if len(sealed.Digest) != 64 {
		t.Fatalf("digest = %q; want 64 hex", sealed.Digest)
	}
	if len(body) == 0 {
		t.Fatal("Seal returned no canonical bytes")
	}
	decoded, err := DecodeEnvelope(body)
	if err != nil {
		t.Fatalf("DecodeEnvelope: %v", err)
	}
	if decoded.ID != sealed.ID || decoded.Digest != sealed.Digest {
		t.Fatalf("round trip changed identity: %+v", decoded)
	}
	if string(decoded.Payload) != string(sealed.Payload) {
		t.Fatalf("payload changed: %s", decoded.Payload)
	}
}

func TestEnvelopeRefusalArms(t *testing.T) {
	sealed, body, err := Seal(sampleEnvelope())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		prep   func() []byte
		expect string
	}{
		{"unknown field", func() []byte {
			return []byte(strings.Replace(string(body), `"kind"`, `"extra":1,"kind"`, 1))
		}, "unknown field"},
		{"tampered payload", func() []byte {
			return []byte(strings.Replace(string(body), `{"anything"`, `{"anything2"`, 1))
		}, "digest does not cover"},
		{"no digest", func() []byte {
			return []byte(strings.Replace(string(body), `"digest":"`+sealed.Digest+`"`, `"digest":""`, 1))
		}, "64 lowercase hex"},
		{"bad version", func() []byte {
			return []byte(strings.Replace(string(body), `"version":2`, `"version":3`, 1))
		}, "version must be"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := DecodeEnvelope(test.prep())
			if !errors.Is(err, ErrEnvelope) {
				t.Fatalf("DecodeEnvelope = %v; want ErrEnvelope", err)
			}
			if !strings.Contains(err.Error(), test.expect) {
				t.Fatalf("refusal = %v; want it to name %q", err, test.expect)
			}
		})
	}
}

func TestEnvelopeShapeRefusals(t *testing.T) {
	for name, mutate := range map[string]func(*Envelope){
		"no kind":       func(e *Envelope) { e.Kind = "" },
		"no producer":   func(e *Envelope) { e.Producer = "" },
		"no subject":    func(e *Envelope) { e.Subject.Ref = "" },
		"no state":      func(e *Envelope) { e.Lifecycle.State = "" },
		"empty payload": func(e *Envelope) { e.Payload = nil },
		"array payload": func(e *Envelope) { e.Payload = json.RawMessage(`[1]`) },
		"duplicate ref": func(e *Envelope) { e.References = append(e.References, e.References[0]) },
		"nameless ref":  func(e *Envelope) { e.References[0].Name = "" },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := sampleEnvelope()
			mutate(&candidate)
			if _, _, err := Seal(candidate); !errors.Is(err, ErrEnvelope) {
				t.Fatalf("Seal = %v; want ErrEnvelope", err)
			}
		})
	}
}
