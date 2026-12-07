// SPDX-License-Identifier: Apache-2.0

package gemara

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/gemaraproj/go-gemara/internal/codec"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yamlv3 "gopkg.in/yaml.v3"
)

// Issue #130: an older SDK must be able to read a document written against a
// newer Gemara schema. Additive fields are dropped, unrecognized enum values
// load and keep their original string, and logic that computes from an enum
// fails closed.

func TestLoad_NewerSchemaMapping(t *testing.T) {
	for _, src := range []string{
		"test-data/newer-schema-mapping.yaml",
		"test-data/newer-schema-mapping.json",
	} {
		t.Run(src, func(t *testing.T) {
			doc, err := Load[MappingDocument](context.Background(), fileFetcher, src)
			require.NoError(t, err, "additive fields and unknown enum values must not fail the load")

			require.Len(t, doc.Mappings, 2)
			rel := doc.Mappings[0].Relationship
			assert.True(t, rel.IsUnrecognized())
			assert.Equal(t, "subsumed-by", rel.String())
			assert.NotEqual(t, InvalidRelationshipType, rel)

			// Known values next to it are untouched.
			assert.Equal(t, RelImplements, doc.Mappings[1].Relationship)
			assert.False(t, doc.Mappings[1].Relationship.IsUnrecognized())
		})
	}
}

func TestNewerSchemaMapping_RoundTrips(t *testing.T) {
	doc, err := Load[MappingDocument](context.Background(), fileFetcher, "test-data/newer-schema-mapping.yaml")
	require.NoError(t, err)

	t.Run("json", func(t *testing.T) {
		out, err := json.Marshal(doc)
		require.NoError(t, err)
		assert.Contains(t, string(out), `"relationship":"subsumed-by"`)

		var back MappingDocument
		require.NoError(t, json.Unmarshal(out, &back))
		assert.Equal(t, doc.Mappings[0].Relationship, back.Mappings[0].Relationship)
	})
	t.Run("yaml", func(t *testing.T) {
		out, err := codec.MarshalYAML(doc)
		require.NoError(t, err)
		assert.Contains(t, string(out), "relationship: subsumed-by")

		back, err := Decode[MappingDocument](out)
		require.NoError(t, err)
		assert.Equal(t, doc.Mappings[0].Relationship, back.Mappings[0].Relationship)
	})
}

func TestLoad_NewerSchemaEvaluationLog_DoesNotRollUpToPassed(t *testing.T) {
	for _, src := range []string{
		"test-data/newer-schema-evaluation-log.yaml",
		"test-data/newer-schema-evaluation-log.json",
	} {
		t.Run(src, func(t *testing.T) {
			log, err := Load[EvaluationLog](context.Background(), fileFetcher, src)
			require.NoError(t, err)
			require.Len(t, log.Evaluations, 2)

			unrec := log.Evaluations[1].Result
			assert.True(t, unrec.IsUnrecognized())
			assert.Equal(t, "Partially Passed", unrec.String())

			agg := NotRun
			for _, ev := range log.Evaluations {
				agg = UpdateAggregateResult(agg, ev.Result)
			}
			assert.Equal(t, Unknown, agg, "an unrecognized result must rank like Unknown, never Passed")
		})
	}
}

func TestUpdateAggregateResult_Unrecognized(t *testing.T) {
	var unrec Result
	require.NoError(t, unrec.UnmarshalJSON([]byte(`"Partially Passed"`)))

	tests := []struct {
		name     string
		prev     Result
		new      Result
		expected Result
	}{
		{"unrecognized after Passed", Passed, unrec, Unknown},
		{"Passed after unrecognized", unrec, Passed, Unknown},
		{"unrecognized after NotRun", NotRun, unrec, Unknown},
		{"unrecognized after NotApplicable", NotApplicable, unrec, Unknown},
		{"unrecognized after NeedsReview", NeedsReview, unrec, Unknown},
		{"Failed still wins", unrec, Failed, Failed},
		{"Failed is not overwritten", Failed, unrec, Failed},
		{"out-of-range value fails closed", Passed, Result(42), Unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, UpdateAggregateResult(tt.prev, tt.new))
		})
	}
}

func TestCheckEnums(t *testing.T) {
	t.Run("reports unrecognized values with type, value, path and schema version", func(t *testing.T) {
		doc, err := Load[MappingDocument](context.Background(), fileFetcher, "test-data/newer-schema-mapping.json")
		require.NoError(t, err)

		err = CheckEnums(doc)
		require.Error(t, err)

		var ue *UnknownEnumError
		require.True(t, errors.As(err, &ue))
		assert.Equal(t, "RelationshipType", ue.Type)
		assert.Equal(t, "subsumed-by", ue.Value)
		assert.Equal(t, "Mappings[0].Relationship", ue.Path)
		assert.Equal(t, SchemaVersion, ue.SchemaVersion)
		assert.Contains(t, err.Error(), SchemaVersion)
	})

	t.Run("reports every unrecognized value", func(t *testing.T) {
		data := []byte(`
metadata: {id: x, type: FutureCatalog}
mappings:
  - {id: a, source: s, relationship: subsumed-by}
  - {id: b, source: s, relationship: overlaps}
`)
		doc, err := Decode[MappingDocument](data)
		require.NoError(t, err)

		var found []string
		for _, e := range unwrapJoined(CheckEnums(doc)) {
			var ue *UnknownEnumError
			require.True(t, errors.As(e, &ue))
			found = append(found, ue.Type+"="+ue.Value)
		}
		assert.ElementsMatch(t, []string{
			"ArtifactType=FutureCatalog",
			"RelationshipType=subsumed-by",
			"RelationshipType=overlaps",
		}, found)
	})

	t.Run("nil for a document with only known values", func(t *testing.T) {
		doc, err := Load[EvaluationLog](context.Background(), fileFetcher, "test-data/good-evaluation-log.yaml")
		require.NoError(t, err)
		assert.NoError(t, CheckEnums(doc))
	})

	t.Run("nil input", func(t *testing.T) {
		assert.NoError(t, CheckEnums(nil))
		assert.NoError(t, CheckEnums((*EvaluationLog)(nil)))
	})
}

func unwrapJoined(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	if err == nil {
		return nil
	}
	return []error{err}
}

func TestUnrecognizedEnum_Identity(t *testing.T) {
	var a, b, c RelationshipType
	require.NoError(t, a.UnmarshalJSON([]byte(`"identity-test-x"`)))
	require.NoError(t, b.UnmarshalJSON([]byte(`"identity-test-x"`)))
	require.NoError(t, c.UnmarshalJSON([]byte(`"identity-test-y"`)))

	assert.Equal(t, a, b, "the same string must decode to the same value")
	assert.NotEqual(t, a, c, "different strings must stay distinguishable")

	// Each enum type keeps its own table: the same string in another type
	// keeps its own original string.
	var s Severity
	require.NoError(t, s.UnmarshalJSON([]byte(`"identity-test-y"`)))
	assert.Equal(t, "identity-test-y", s.String())
	assert.True(t, s.IsUnrecognized())
}

// The zero value of several enums is a meaningful value (LifecycleActive,
// NotRun, RiskAppetiteMinimal). An unrecognized string must never land on it.
func TestUnrecognizedEnum_NeverAZeroValue(t *testing.T) {
	var l Lifecycle
	require.NoError(t, l.UnmarshalJSON([]byte(`"Sunset"`)))
	assert.NotEqual(t, LifecycleActive, l)
	assert.True(t, l.IsUnrecognized())

	var r Result
	require.NoError(t, r.UnmarshalJSON([]byte(`"Sunset"`)))
	assert.NotEqual(t, NotRun, r)

	var ra RiskAppetite
	require.NoError(t, ra.UnmarshalJSON([]byte(`"Sunset"`)))
	assert.NotEqual(t, RiskAppetiteMinimal, ra)
}

func TestUnrecognizedEnum_YAMLv3TextPath(t *testing.T) {
	var s Severity
	require.NoError(t, yamlv3.Unmarshal([]byte("Catastrophic\n"), &s))
	assert.True(t, s.IsUnrecognized())
	assert.Equal(t, "Catastrophic", s.String())
}

func TestUnrecognizedEnum_NotInternedValueStillFormats(t *testing.T) {
	// A negative value set by hand rather than decoded has no original string.
	r := Result(-999999)
	assert.False(t, r.IsUnrecognized())
	assert.Equal(t, "Result(-999999)", r.String())
}

func TestInternUnrecognized_Cap(t *testing.T) {
	const name = "testOnlyCapEnum"
	for i := 0; i < maxUnrecognizedPerType; i++ {
		_, err := internUnrecognized(name, fmt.Sprintf("v%d", i))
		require.NoError(t, err)
	}
	// Already-seen strings keep resolving after the cap is reached.
	_, err := internUnrecognized(name, "v0")
	require.NoError(t, err)

	_, err = internUnrecognized(name, "one-too-many")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "too many distinct unrecognized")
}
