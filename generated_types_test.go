// SPDX-License-Identifier: Apache-2.0

package gemara

import (
	"encoding/json"
	"testing"

	"github.com/gemaraproj/go-gemara/internal/codec"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOptionalObjectsOmittedWhenUnset checks that an optional object field is
// written only when it is set. encoding/json never treats a struct value as
// empty, so without omitzero an unset one is written as a zero-value object,
// such as an author contact with an empty name or an executor of type Invalid.
func TestOptionalObjectsOmittedWhenUnset(t *testing.T) {
	contact := Contact{Name: "Alice"}
	raci := RACI{Responsible: []Contact{contact}}
	mapping := EntryMapping{ReferenceId: "OSPS-B", EntryId: "OSPS-AC-01"}

	tests := []struct {
		field string
		key   string
		unset any
		set   any
	}{
		{"Actor.Contact", "contact", Actor{}, Actor{Contact: contact}},
		{"Resource.Owner", "owner", Resource{}, Resource{Owner: contact}},
		{"AuditLog.Owner", "owner", AuditLog{}, AuditLog{Owner: raci}},
		{"Risk.Owner", "owner", Risk{}, Risk{Owner: raci}},
		{"AcceptedMethod.Executor", "executor", AcceptedMethod{}, AcceptedMethod{Executor: Actor{Id: "ci"}}},
		{"Policy.ImplementationPlan", "implementation-plan", Policy{}, Policy{ImplementationPlan: ImplementationPlan{NotificationProcess: "email"}}},
		{"Policy.Risks", "risks", Policy{}, Policy{Risks: Risks{Accepted: []AcceptedRisk{{Justification: "low impact"}}}}},
		{"Scope.Out", "out", Scope{}, Scope{Out: Dimensions{Users: []string{"guests"}}}},
		{"AcceptedRisk.Scope", "scope", AcceptedRisk{}, AcceptedRisk{Scope: Scope{In: Dimensions{Users: []string{"guests"}}}}},
		{"AssessmentFinding.Requirement", "requirement", AssessmentFinding{}, AssessmentFinding{Requirement: mapping}},
		{"AssessmentFinding.Plan", "plan", AssessmentFinding{}, AssessmentFinding{Plan: mapping}},
		{"Evidence.Source", "source", Evidence{}, Evidence{Source: EvidenceMapping{ReferenceId: "OSPS-B"}}},
	}

	codecs := []struct {
		name      string
		marshal   func(any) ([]byte, error)
		unmarshal func([]byte, any) error
	}{
		{"json", json.Marshal, json.Unmarshal},
		{"goccy-yaml", codec.MarshalYAML, codec.UnmarshalYAML},
	}

	for _, tt := range tests {
		for _, c := range codecs {
			t.Run(tt.field+"/"+c.name, func(t *testing.T) {
				encode := func(v any) map[string]any {
					data, err := c.marshal(v)
					require.NoError(t, err)
					var fields map[string]any
					require.NoError(t, c.unmarshal(data, &fields))
					return fields
				}

				assert.NotContains(t, encode(tt.unset), tt.key, "an unset optional object must not be written")
				assert.Contains(t, encode(tt.set), tt.key, "a set optional object must be written")
			})
		}
	}
}
