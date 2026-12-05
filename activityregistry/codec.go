// © 2024–2026 ĀYŌDÈ: Organization for the Advancement of Youth through Opportunities in Digital Education.
// SPDX-License-Identifier: MIT
//
// Licensed under the MIT License. See LICENSE in the repository root.
// https://ayode.institute

package activityregistry

import (
	"bytes"
	"encoding/json"
	"regexp"
)

// idPattern is the identifier shape the envelope accepts for its own id.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// shaPattern is a lowercase hex SHA-256, the only digest form the envelope accepts.
var shaPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func isID(s string) bool { return idPattern.MatchString(s) }

// canonical renders a value the one way an envelope is digested: object keys
// sorted, integers preserved verbatim, no HTML escaping. A digest is only useful
// if both sides agree on the bytes it covers, so this is the only encoder the
// envelope uses.
func canonical(v any) ([]byte, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, envelopeRefuse("encode: %v", e)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var tree any
	if e = d.Decode(&tree); e != nil {
		return nil, e
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if e = enc.Encode(tree); e != nil {
		return nil, e
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}
