// SPDX-License-Identifier: Apache-2.0

package gemaraconv

import (
	"encoding/json"
	"testing"

	"github.com/defenseunicorns/go-oscal/src/pkg/uuid"
	oscalValidation "github.com/defenseunicorns/go-oscal/src/pkg/validation"
	oscal12 "github.com/defenseunicorns/go-oscal/src/types/oscal-1-2-2"
	"github.com/gemaraproj/go-gemara"
	oscalUtils "github.com/gemaraproj/go-gemara/internal/oscal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// assertValidMappingCollection checks a collection against the OSCAL 1.2.2
// JSON schema, which holds the allowed values for fields such as the
// provenance method and the mapping item type.
func assertValidMappingCollection(t *testing.T, collection oscal12.MappingCollection) {
	t.Helper()
	data, err := json.Marshal(oscal12.OscalModels{MappingCollection: &collection})
	require.NoError(t, err)
	validator, err := oscalValidation.NewValidatorDesiredVersion(data, oscal12.Version)
	require.NoError(t, err)
	require.NoError(t, validator.Validate())
}

func TestMappingOptionDefaults(t *testing.T) {
	opts := defaultMappingOpts()
	assert.Empty(t, opts.methodOverride)
	assert.Nil(t, opts.reverseDoc)
}

func TestMappingOptionOverrides(t *testing.T) {
	opts := defaultMappingOpts()
	WithAutomationMethod()(&opts)
	reverseDoc := gemara.MappingDocument{Title: "reverse"}
	WithReverseMappingDocument(reverseDoc)(&opts)

	assert.Equal(t, "automation", opts.methodOverride)
	assert.NotNil(t, opts.reverseDoc)
	assert.Equal(t, "reverse", opts.reverseDoc.Title)
}

func TestMappingOptionOverrides_AllMethods(t *testing.T) {
	tests := []struct {
		name string
		opt  MappingOption
		want string
	}{
		{name: "human", opt: WithHumanMethod(), want: "human"},
		{name: "automation", opt: WithAutomationMethod(), want: "automation"},
		{name: "hybrid", opt: WithHybridMethod(), want: "hybrid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := defaultMappingOpts()
			tt.opt(&opts)
			assert.Equal(t, tt.want, opts.methodOverride)
		})
	}
}

func newTestMappingDocument() gemara.MappingDocument {
	return gemara.MappingDocument{
		Title: "Test Mapping",
		Metadata: gemara.Metadata{
			Id:      "test-mapping",
			Version: "1.0.0",
			Author:  gemara.Actor{Name: "Test Author"},
			MappingReferences: []gemara.MappingReference{
				{
					Id:    "source-ref",
					Title: "Source Catalog",
					Url:   "https://example.com/source",
				},
				{
					Id:    "target-ref",
					Title: "Target Catalog",
					Url:   "https://example.com/target",
				},
			},
		},
		SourceReference: gemara.TypedMapping{
			EntryType:   gemara.EntryTypeControl,
			ReferenceId: "source-ref",
		},
		TargetReference: gemara.TypedMapping{
			EntryType:   gemara.EntryTypeControl,
			ReferenceId: "target-ref",
		},
		Mappings: []gemara.Mapping{
			{
				Id:           "map-1",
				Source:       "AC-01",
				Relationship: gemara.RelEquivalent,
				Targets: []gemara.MappingTarget{
					{EntryId: "CC-01", Rationale: "Same control objective"},
				},
			},
		},
		Remarks: "Test mapping remarks",
	}
}

func TestGemaraRelationshipToOSCAL(t *testing.T) {
	tests := []struct {
		name    string
		rel     gemara.RelationshipType
		want    string
		wantNs  string
		wantErr bool
	}{
		{name: "equivalent", rel: gemara.RelEquivalent, want: "equivalent-to"},
		{name: "subsumes", rel: gemara.RelSubsumes, want: "superset-of"},
		{name: "relates-to", rel: gemara.RelRelatesTo, want: "intersects-with"},
		{name: "no-match", rel: gemara.RelNoMatch, want: "no-relationship"},
		{name: "implements", rel: gemara.RelImplements, want: "implements", wantNs: oscalUtils.GemaraNamespace},
		{name: "implemented-by", rel: gemara.RelImplementedBy, want: "implemented-by", wantNs: oscalUtils.GemaraNamespace},
		{name: "supports", rel: gemara.RelSupports, want: "supports", wantNs: oscalUtils.GemaraNamespace},
		{name: "supported-by", rel: gemara.RelSupportedBy, want: "supported-by", wantNs: oscalUtils.GemaraNamespace},
		{name: "invalid", rel: gemara.InvalidRelationshipType, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ns, err := gemaraRelationshipToOSCAL(tt.rel)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantNs, ns)
		})
	}
}

func TestMappingDocumentToOSCAL_DirectionalRelationship(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings[0].Relationship = gemara.RelImplements

	result, err := MappingDocumentToOSCAL(doc)
	require.NoError(t, err)
	m := result.Mappings.Maps[0]
	assert.Equal(t, "implements", m.Relationship)
	assert.Equal(t, oscalUtils.GemaraNamespace, m.Ns)
	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_InvalidRelationship(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings[0].Relationship = gemara.InvalidRelationshipType

	_, err := MappingDocumentToOSCAL(doc)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "relationship")
}

func TestMappingDocumentToOSCAL_MultipleTargets(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings = []gemara.Mapping{
		{
			Id:           "map-1",
			Source:       "AC-01",
			Relationship: gemara.RelSubsumes,
			Targets: []gemara.MappingTarget{
				{EntryId: "CC-01", Rationale: "Covers access control"},
				{EntryId: "CC-02", Rationale: "Covers identity management"},
			},
			Remarks: "Broad coverage",
		},
		{
			Id:           "map-2",
			Source:       "AC-02",
			Relationship: gemara.RelEquivalent,
			Targets: []gemara.MappingTarget{
				{EntryId: "CC-03"},
			},
		},
	}

	result, err := MappingDocumentToOSCAL(doc)
	require.NoError(t, err)

	// One map per target, each with its own rationale and the mapping's remarks.
	require.Len(t, result.Mappings.Maps, 3)
	want := []struct{ source, target, remarks string }{
		{"AC-01", "CC-01", "Covers access control\n\nBroad coverage"},
		{"AC-01", "CC-02", "Covers identity management\n\nBroad coverage"},
		{"AC-02", "CC-03", ""},
	}
	for i, w := range want {
		m := result.Mappings.Maps[i]
		require.Len(t, m.Sources, 1)
		require.Len(t, m.Targets, 1)
		assert.Equal(t, w.source, m.Sources[0].IDRef)
		assert.Equal(t, w.target, m.Targets[0].IDRef)
		assert.Equal(t, w.remarks, m.Remarks)
	}
	assert.Equal(t, "superset-of", result.Mappings.Maps[1].Relationship)
	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_TargetFields(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings[0].Relationship = gemara.RelSubsumes
	doc.Mappings[0].Targets = []gemara.MappingTarget{
		{
			EntryId:         "CC-01",
			Strength:        8,
			ConfidenceLevel: gemara.High,
			Applicability:   []string{"cloud", "on-premises"},
			Rationale:       "Covers access control",
			Remarks:         "Reviewed with the platform team",
		},
		{EntryId: "CC-02", Strength: 10, ConfidenceLevel: gemara.Low},
		{EntryId: "CC-03", ConfidenceLevel: gemara.Undetermined},
	}

	result, err := MappingDocumentToOSCAL(doc)
	require.NoError(t, err)
	require.Len(t, result.Mappings.Maps, 3)

	m := result.Mappings.Maps[0]
	require.NotNil(t, m.ConfidenceScore)
	assert.Equal(t, "high", m.ConfidenceScore.Category)
	require.NotNil(t, m.Coverage)
	assert.InDelta(t, 0.8, m.Coverage.TargetCoverage, 1e-9)
	assert.Equal(t, "arbitrary", m.Coverage.GenerationMethod)
	assert.Equal(t, "Covers access control", m.Remarks)
	assert.Equal(t, "Reviewed with the platform team", m.Targets[0].Remarks)
	require.NotNil(t, m.Targets[0].Props)
	assert.Equal(t, []oscal12.Property{
		{Name: "applicability", Value: "cloud", Ns: oscalUtils.GemaraNamespace},
		{Name: "applicability", Value: "on-premises", Ns: oscalUtils.GemaraNamespace},
	}, *m.Targets[0].Props)

	m = result.Mappings.Maps[1]
	assert.Equal(t, "low", m.ConfidenceScore.Category)
	assert.InDelta(t, 1.0, m.Coverage.TargetCoverage, 1e-9)
	assert.Nil(t, m.Targets[0].Props)

	// Unset strength and an undetermined confidence leave both out.
	m = result.Mappings.Maps[2]
	assert.Nil(t, m.ConfidenceScore)
	assert.Nil(t, m.Coverage)

	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_TargetErrors(t *testing.T) {
	t.Run("strength out of range", func(t *testing.T) {
		doc := newTestMappingDocument()
		doc.Mappings[0].Targets[0].Strength = 11
		_, err := MappingDocumentToOSCAL(doc)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `mapping "map-1" target "CC-01": strength 11 is outside 1-10`)
	})
	t.Run("only no-match mappings", func(t *testing.T) {
		doc := newTestMappingDocument()
		doc.Mappings = []gemara.Mapping{{Id: "map-1", Source: "AC-01", Relationship: gemara.RelNoMatch}}
		_, err := MappingDocumentToOSCAL(doc)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "every mapping is no-match")
	})
	t.Run("no targets", func(t *testing.T) {
		doc := newTestMappingDocument()
		doc.Mappings[0].Targets = nil
		_, err := MappingDocumentToOSCAL(doc)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `mapping "map-1" has no targets`)
	})
}

func TestMappingDocumentToOSCAL_SourceGap(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings = []gemara.Mapping{
		{
			Id:           "map-1",
			Source:       "AC-01",
			Relationship: gemara.RelEquivalent,
			Targets:      []gemara.MappingTarget{{EntryId: "CC-01"}},
		},
		{
			Id:           "map-2",
			Source:       "AC-02",
			Relationship: gemara.RelNoMatch,
		},
		{
			Id:           "map-3",
			Source:       "AC-03",
			Relationship: gemara.RelNoMatch,
		},
		{
			// A second no-match for the same source is listed once.
			Id:           "map-4",
			Source:       "AC-02",
			Relationship: gemara.RelNoMatch,
		},
	}

	result, err := MappingDocumentToOSCAL(doc)
	assert.NoError(t, err)

	// no-match entries excluded from maps
	assert.Len(t, result.Mappings.Maps, 1)

	// source-gap populated
	assert.NotNil(t, result.Mappings.SourceGapSummary)
	assert.NotEmpty(t, result.Mappings.SourceGapSummary.UUID)
	ids := *result.Mappings.SourceGapSummary.UnmappedControls[0].WithIds
	assert.Equal(t, []string{"AC-02", "AC-03"}, ids)

	// no target-gap without reverse mapping
	assert.Nil(t, result.Mappings.TargetGapSummary)
	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_TargetGap(t *testing.T) {
	doc := newTestMappingDocument()

	reverseDoc := gemara.MappingDocument{
		Title: "Reverse Mapping",
		Metadata: gemara.Metadata{
			Id: "reverse-mapping",
			MappingReferences: []gemara.MappingReference{
				{Id: "target-ref", Title: "Target Catalog", Url: "https://example.com/target"},
				{Id: "source-ref", Title: "Source Catalog", Url: "https://example.com/source"},
			},
		},
		SourceReference: gemara.TypedMapping{
			EntryType:   gemara.EntryTypeControl,
			ReferenceId: "target-ref",
		},
		TargetReference: gemara.TypedMapping{
			EntryType:   gemara.EntryTypeControl,
			ReferenceId: "source-ref",
		},
		Mappings: []gemara.Mapping{
			{
				Id:           "rev-1",
				Source:       "CC-01",
				Relationship: gemara.RelEquivalent,
				Targets:      []gemara.MappingTarget{{EntryId: "AC-01"}},
			},
			{
				Id:           "rev-2",
				Source:       "CC-99",
				Relationship: gemara.RelNoMatch,
			},
		},
	}

	result, err := MappingDocumentToOSCAL(doc, WithReverseMappingDocument(reverseDoc))
	assert.NoError(t, err)

	assert.NotNil(t, result.Mappings.TargetGapSummary)
	ids := *result.Mappings.TargetGapSummary.UnmappedControls[0].WithIds
	assert.Equal(t, []string{"CC-99"}, ids)
	assertValidMappingCollection(t, result)
}

// newTestReverseDocument is newTestMappingDocument turned around, with these mappings.
func newTestReverseDocument(mappings ...gemara.Mapping) gemara.MappingDocument {
	doc := newTestMappingDocument()
	doc.SourceReference, doc.TargetReference = doc.TargetReference, doc.SourceReference
	doc.Mappings = mappings
	return doc
}

func TestMappingDocumentToOSCAL_GapLeavesOutMappedEntries(t *testing.T) {
	noMatch := func(id, source string) gemara.Mapping {
		return gemara.Mapping{Id: id, Source: source, Relationship: gemara.RelNoMatch}
	}

	t.Run("some are mapped", func(t *testing.T) {
		doc := newTestMappingDocument()
		doc.Mappings = append(doc.Mappings, noMatch("map-2", "AC-01"), noMatch("map-3", "AC-02"))
		reverse := newTestReverseDocument(noMatch("rev-1", "CC-01"), noMatch("rev-2", "CC-02"))

		result, err := MappingDocumentToOSCAL(doc, WithReverseMappingDocument(reverse))
		require.NoError(t, err)
		require.NotNil(t, result.Mappings.SourceGapSummary)
		assert.Equal(t, []string{"AC-02"}, *result.Mappings.SourceGapSummary.UnmappedControls[0].WithIds)
		require.NotNil(t, result.Mappings.TargetGapSummary)
		assert.Equal(t, []string{"CC-02"}, *result.Mappings.TargetGapSummary.UnmappedControls[0].WithIds)
		assertValidMappingCollection(t, result)
	})
	t.Run("all are mapped", func(t *testing.T) {
		doc := newTestMappingDocument()
		doc.Mappings = append(doc.Mappings, noMatch("map-2", "AC-01"))
		reverse := newTestReverseDocument(noMatch("rev-1", "CC-01"))

		result, err := MappingDocumentToOSCAL(doc, WithReverseMappingDocument(reverse))
		require.NoError(t, err)
		assert.Nil(t, result.Mappings.SourceGapSummary)
		assert.Nil(t, result.Mappings.TargetGapSummary)
		assertValidMappingCollection(t, result)
	})
}

func TestMappingDocumentToOSCAL_GapIdNotAToken(t *testing.T) {
	for _, id := range []string{"6.2.1", "AC-2(1)", "AC 2", ""} {
		t.Run(id, func(t *testing.T) {
			gap := gemara.Mapping{Id: "gap-1", Source: id, Relationship: gemara.RelNoMatch}

			doc := newTestMappingDocument()
			doc.Mappings = append(doc.Mappings, gap)
			_, err := MappingDocumentToOSCAL(doc)
			require.Error(t, err)
			assert.Contains(t, err.Error(), `mapping "gap-1" source "`+id+`" can't be listed as unmapped`)

			_, err = MappingDocumentToOSCAL(newTestMappingDocument(), WithReverseMappingDocument(newTestReverseDocument(gap)))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "reverse mapping document")
			assert.Contains(t, err.Error(), `mapping "gap-1" source "`+id+`" can't be listed as unmapped`)
		})
	}

	// A map can hold any id, so the same one converts when it is mapped.
	doc := newTestMappingDocument()
	doc.Mappings[0].Source = "6.2.1"
	result, err := MappingDocumentToOSCAL(doc)
	require.NoError(t, err)
	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_GapRemarks(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings = append(doc.Mappings,
		gemara.Mapping{Id: "map-2", Source: "AC-02", Relationship: gemara.RelNoMatch, Remarks: "Out of scope for the target."},
		gemara.Mapping{Id: "map-3", Source: "AC-03", Relationship: gemara.RelNoMatch},
	)
	reverse := newTestReverseDocument(
		gemara.Mapping{Id: "rev-1", Source: "CC-99", Relationship: gemara.RelNoMatch, Remarks: "Specific to the target."})

	result, err := MappingDocumentToOSCAL(doc, WithReverseMappingDocument(reverse))
	require.NoError(t, err)
	assert.Equal(t, "AC-02: Out of scope for the target.\n\nCC-99: Specific to the target.", result.Mappings.Remarks)
	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_NoMatchWithTargets(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings = append(doc.Mappings, gemara.Mapping{
		Id:           "map-2",
		Source:       "AC-02",
		Relationship: gemara.RelNoMatch,
		Targets:      []gemara.MappingTarget{{EntryId: "CC-02", Rationale: "Compared and unrelated"}},
	})
	// CC-02 has no counterpart either. A map that says so doesn't make it mapped.
	reverse := newTestReverseDocument(gemara.Mapping{Id: "rev-1", Source: "CC-02", Relationship: gemara.RelNoMatch})

	result, err := MappingDocumentToOSCAL(doc, WithReverseMappingDocument(reverse))
	require.NoError(t, err)
	require.Len(t, result.Mappings.Maps, 2)
	m := result.Mappings.Maps[1]
	assert.Equal(t, "no-relationship", m.Relationship)
	assert.Empty(t, m.Ns)
	assert.Equal(t, "AC-02", m.Sources[0].IDRef)
	assert.Equal(t, "CC-02", m.Targets[0].IDRef)
	assert.Equal(t, "Compared and unrelated", m.Remarks)

	// It was compared to one target only, so it isn't listed as unmapped.
	assert.Nil(t, result.Mappings.SourceGapSummary)
	require.NotNil(t, result.Mappings.TargetGapSummary)
	assert.Equal(t, []string{"CC-02"}, *result.Mappings.TargetGapSummary.UnmappedControls[0].WithIds)
	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_ProvenanceMethodOverride(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Metadata.Author.Type = gemara.Human
	result, err := MappingDocumentToOSCAL(doc, WithAutomationMethod())

	assert.NoError(t, err)
	assert.Equal(t, "automation", result.Provenance.Method)
	assert.Equal(t, "draft", result.Provenance.Status)
}

func TestMappingDocumentToOSCAL_ProvenanceMethodInference(t *testing.T) {
	tests := []struct {
		name       string
		authorType gemara.EntityType
		want       string
	}{
		{name: "human author", authorType: gemara.Human, want: "human"},
		{name: "software author", authorType: gemara.Software, want: "automation"},
		{name: "software-assisted author", authorType: gemara.SoftwareAssisted, want: "hybrid"},
		{name: "unset author type", authorType: gemara.InvalidEntityType, want: "human"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := newTestMappingDocument()
			doc.Metadata.Author.Type = tt.authorType

			result, err := MappingDocumentToOSCAL(doc)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, result.Provenance.Method)
			assert.Equal(t, "draft", result.Provenance.Status)
			assertValidMappingCollection(t, result)
		})
	}
}

func TestMappingDocumentToOSCAL_Errors(t *testing.T) {
	tests := []struct {
		name    string
		doc     gemara.MappingDocument
		opts    []MappingOption
		wantErr string
	}{
		{
			name: "empty mappings",
			doc: gemara.MappingDocument{
				Title:    "Empty",
				Mappings: nil,
			},
			wantErr: "no mappings",
		},
		{
			name: "missing source reference",
			doc: gemara.MappingDocument{
				Title: "Bad Source",
				Metadata: gemara.Metadata{
					Id: "bad-source",
					MappingReferences: []gemara.MappingReference{
						{Id: "target-ref", Url: "https://example.com/target"},
					},
				},
				SourceReference: gemara.TypedMapping{ReferenceId: "nonexistent"},
				TargetReference: gemara.TypedMapping{ReferenceId: "target-ref"},
				Mappings:        []gemara.Mapping{{Id: "m1", Source: "A", Relationship: gemara.RelEquivalent}},
			},
			wantErr: "source reference",
		},
		{
			name: "missing target reference",
			doc: gemara.MappingDocument{
				Title: "Bad Target",
				Metadata: gemara.Metadata{
					Id: "bad-target",
					MappingReferences: []gemara.MappingReference{
						{Id: "source-ref", Url: "https://example.com/source"},
					},
				},
				SourceReference: gemara.TypedMapping{ReferenceId: "source-ref"},
				TargetReference: gemara.TypedMapping{ReferenceId: "nonexistent"},
				Mappings:        []gemara.Mapping{{Id: "m1", Source: "A", Relationship: gemara.RelEquivalent}},
			},
			wantErr: "target reference",
		},
		{
			name: "missing metadata id",
			doc: func() gemara.MappingDocument {
				doc := newTestMappingDocument()
				doc.Metadata.Id = ""
				return doc
			}(),
			wantErr: "metadata id is required",
		},
		{
			name: "empty source reference id",
			doc: func() gemara.MappingDocument {
				doc := newTestMappingDocument()
				doc.SourceReference.ReferenceId = ""
				doc.Metadata.MappingReferences = append(doc.Metadata.MappingReferences,
					gemara.MappingReference{Title: "No id", Url: "https://example.com/no-id"})
				return doc
			}(),
			wantErr: "reference id is empty",
		},
		{
			name: "reverse mapping direction mismatch",
			doc:  newTestMappingDocument(),
			opts: []MappingOption{
				WithReverseMappingDocument(gemara.MappingDocument{
					SourceReference: gemara.TypedMapping{ReferenceId: "wrong-ref"},
					TargetReference: gemara.TypedMapping{ReferenceId: "source-ref"},
				}),
			},
			wantErr: "reverse",
		},
		{
			name: "reverse source entry type mismatch",
			doc:  newTestMappingDocument(),
			opts: []MappingOption{WithReverseMappingDocument(func() gemara.MappingDocument {
				doc := newTestReverseDocument()
				doc.SourceReference.EntryType = gemara.EntryTypeThreat
				return doc
			}())},
			wantErr: "reverse source entry type Threat does not match forward target entry type Control",
		},
		{
			name: "reverse target entry type mismatch",
			doc:  newTestMappingDocument(),
			opts: []MappingOption{WithReverseMappingDocument(func() gemara.MappingDocument {
				doc := newTestReverseDocument()
				doc.TargetReference.EntryType = gemara.EntryTypeGuideline
				return doc
			}())},
			wantErr: "reverse target entry type Guideline does not match forward source entry type Control",
		},
		{
			name: "reverse reference version mismatch",
			doc: func() gemara.MappingDocument {
				doc := newTestMappingDocument()
				doc.Metadata.MappingReferences[1].Version = "1.0"
				return doc
			}(),
			opts: []MappingOption{WithReverseMappingDocument(func() gemara.MappingDocument {
				doc := newTestReverseDocument()
				doc.Metadata.MappingReferences[1].Version = "2.0"
				return doc
			}())},
			wantErr: `reverse mapping reference "target-ref" has version "2.0", but the forward one has "1.0"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := MappingDocumentToOSCAL(tt.doc, tt.opts...)
			assert.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestMappingDocumentConverterWrapper(t *testing.T) {
	doc := newTestMappingDocument()
	converter := MappingDocument(doc)

	result, err := converter.ToOSCAL()
	assert.NoError(t, err)
	assert.Equal(t, "Test Mapping", result.Metadata.Title)
}

func TestMappingDocumentToOSCAL_Basic(t *testing.T) {
	doc := newTestMappingDocument()
	result, err := MappingDocumentToOSCAL(doc)

	assert.NoError(t, err)
	assert.NotEmpty(t, result.UUID)
	assert.Equal(t, "Test Mapping", result.Metadata.Title)
	assert.Equal(t, "1.0.0", result.Metadata.Version)
	assert.Equal(t, oscal12.Version, result.Metadata.OscalVersion)

	// Provenance defaults (Author.Type unset -> inferred as human)
	assert.Equal(t, "human", result.Provenance.Method)
	assert.Equal(t, "draft", result.Provenance.Status)
	assert.Equal(t, "functional", result.Provenance.MatchingRationale)
	assert.Equal(t, "Test mapping remarks", result.Provenance.MappingDescription)

	// Source/target resources
	// Each resource points at its back-matter entry, which holds the URL.
	require.NotNil(t, result.BackMatter)
	resources := map[string]oscal12.Resource{}
	for _, r := range *result.BackMatter.Resources {
		resources["#"+r.UUID] = r
	}
	require.Contains(t, resources, result.Mappings.SourceResource.Href)
	assert.Equal(t, "Source Catalog", resources[result.Mappings.SourceResource.Href].Title)
	assert.Equal(t, "catalog", result.Mappings.SourceResource.Type)
	require.Contains(t, resources, result.Mappings.TargetResource.Href)
	assert.Equal(t, "Target Catalog", resources[result.Mappings.TargetResource.Href].Title)
	assert.Equal(t, "catalog", result.Mappings.TargetResource.Type)

	// Maps
	assert.Len(t, result.Mappings.Maps, 1)
	m := result.Mappings.Maps[0]
	assert.NotEmpty(t, m.UUID)
	assert.Equal(t, "equivalent-to", m.Relationship)
	assert.Len(t, m.Sources, 1)
	assert.Equal(t, "AC-01", m.Sources[0].IDRef)
	assert.Equal(t, "control", m.Sources[0].Type)
	assert.Len(t, m.Targets, 1)
	assert.Equal(t, "CC-01", m.Targets[0].IDRef)
	assert.Equal(t, "control", m.Targets[0].Type)

	// BackMatter
	assert.NotNil(t, result.BackMatter)
	assert.Len(t, *result.BackMatter.Resources, 2)

	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_ItemTypes(t *testing.T) {
	tests := []struct {
		name      string
		entryType gemara.EntryType
		want      string
		wantErr   string
	}{
		{name: "control", entryType: gemara.EntryTypeControl, want: "control"},
		{name: "assessment requirement", entryType: gemara.EntryTypeAssessmentRequirement, want: "control"},
		{name: "guideline", entryType: gemara.EntryTypeGuideline, want: "control"},
		{name: "statement", entryType: gemara.EntryTypeStatement, want: "statement"},
		{name: "threat", entryType: gemara.EntryTypeThreat, wantErr: "Threat entries can't be converted"},
		{name: "vector", entryType: gemara.EntryTypeVector, wantErr: "Vector entries can't be converted"},
		{name: "capability", entryType: gemara.EntryTypeCapability, wantErr: "Capability entries can't be converted"},
		{name: "risk", entryType: gemara.EntryTypeRisk, wantErr: "Risk entries can't be converted"},
		{name: "principle", entryType: gemara.EntryTypePrinciple, wantErr: "Principle entries can't be converted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := newTestMappingDocument()
			doc.SourceReference.EntryType = tt.entryType
			doc.TargetReference.EntryType = tt.entryType

			result, err := MappingDocumentToOSCAL(doc)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "source reference")
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			m := result.Mappings.Maps[0]
			assert.Equal(t, tt.want, m.Sources[0].Type)
			assert.Equal(t, tt.want, m.Targets[0].Type)
			assertValidMappingCollection(t, result)
		})
	}

	t.Run("target threat", func(t *testing.T) {
		doc := newTestMappingDocument()
		doc.TargetReference.EntryType = gemara.EntryTypeThreat
		_, err := MappingDocumentToOSCAL(doc)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "target reference")
		assert.Contains(t, err.Error(), "Threat entries can't be converted")
	})
}

func TestMappingDocumentToOSCAL_DeterministicUUIDs(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Metadata.Author = gemara.Actor{Id: "test-author", Name: "Test Author", Type: gemara.Software}
	doc.Mappings = append(doc.Mappings,
		gemara.Mapping{
			Id:           "map-2",
			Source:       "AC-02",
			Relationship: gemara.RelSubsumes,
			Targets:      []gemara.MappingTarget{{EntryId: "CC-02"}, {EntryId: "CC-03"}},
		},
		gemara.Mapping{Id: "map-3", Source: "AC-03", Relationship: gemara.RelNoMatch},
	)
	reverse := newTestReverseDocument(gemara.Mapping{Id: "rev-1", Source: "CC-99", Relationship: gemara.RelNoMatch})

	first, err := MappingDocumentToOSCAL(doc, WithReverseMappingDocument(reverse))
	require.NoError(t, err)
	second, err := MappingDocumentToOSCAL(doc, WithReverseMappingDocument(reverse))
	require.NoError(t, err)

	// Apart from last-modified, the same document converts to the same output.
	second.Metadata.LastModified = first.Metadata.LastModified
	assert.Equal(t, first, second)

	src := func(s string) string { return uuid.NewUUIDWithSource(s) }
	assert.Equal(t, src("gemara:test-mapping/1.0.0/mapping-collection"), first.UUID)
	assert.Equal(t, src("gemara:test-mapping/mapping"), first.Mappings.UUID)
	assert.Equal(t, src("gemara:test-mapping/mapping=map-1/target=CC-01/map"), first.Mappings.Maps[0].UUID)
	assert.Equal(t, src("gemara:test-mapping/mapping=map-2/target=CC-02/map"), first.Mappings.Maps[1].UUID)
	assert.Equal(t, src("gemara:test-mapping/mapping=map-2/target=CC-03/map"), first.Mappings.Maps[2].UUID)
	assert.Equal(t, src("gemara:test-mapping/source-gap-summary"), first.Mappings.SourceGapSummary.UUID)
	assert.Equal(t, src("gemara:test-mapping/target-gap-summary"), first.Mappings.TargetGapSummary.UUID)
	assert.Equal(t, src("gemara:test-author/party"), (*first.Metadata.Parties)[0].UUID)
	assert.Equal(t, "organization", (*first.Metadata.Parties)[0].Type)
	assert.Equal(t, src("gemara:source-ref/resource"), (*first.BackMatter.Resources)[0].UUID)
	assert.Equal(t, src("gemara:target-ref/resource"), (*first.BackMatter.Resources)[1].UUID)

	// A party or resource UUID matches the one other conversions give the same subject.
	catalog, err := CatalogToOSCAL(gemara.ControlCatalog{Metadata: gemara.Metadata{Id: "c", Author: doc.Metadata.Author}})
	require.NoError(t, err)
	assert.Equal(t, (*catalog.Metadata.Parties)[0].UUID, (*first.Metadata.Parties)[0].UUID)

	// A new version mints a new collection UUID and keeps the rest.
	doc.Metadata.Version = "2.0.0"
	bumped, err := MappingDocumentToOSCAL(doc)
	require.NoError(t, err)
	assert.NotEqual(t, first.UUID, bumped.UUID)
	assert.Equal(t, first.Mappings.Maps[0].UUID, bumped.Mappings.Maps[0].UUID)

	assertValidMappingCollection(t, first)
}

func TestMappingDocumentToOSCAL_RepeatedTarget(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Mappings[0].Targets = append(doc.Mappings[0].Targets, gemara.MappingTarget{EntryId: "CC-01"})

	_, err := MappingDocumentToOSCAL(doc)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `mapping "map-1" target "CC-01" appears more than once`)
}

func TestMappingDocumentToOSCAL_RepeatedReference(t *testing.T) {
	t.Run("exact repeat is written once", func(t *testing.T) {
		doc := newTestMappingDocument()
		refs := doc.Metadata.MappingReferences
		doc.Metadata.MappingReferences = append(refs, refs[0], gemara.MappingReference{Title: "No id"})

		result, err := MappingDocumentToOSCAL(doc)
		require.NoError(t, err)
		require.Len(t, *result.BackMatter.Resources, 2)
		assertValidMappingCollection(t, result)
	})
	t.Run("conflicting repeat fails", func(t *testing.T) {
		doc := newTestMappingDocument()
		doc.Metadata.MappingReferences = append(doc.Metadata.MappingReferences,
			gemara.MappingReference{Id: "source-ref", Title: "Other", Url: "https://example.com/other"})

		_, err := MappingDocumentToOSCAL(doc)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "mapping reference source-ref is duplicated with a different title, version or url")
	})
	t.Run("repeat with another version fails", func(t *testing.T) {
		doc := newTestMappingDocument()
		repeat := doc.Metadata.MappingReferences[0]
		repeat.Version = "2.0"
		doc.Metadata.MappingReferences = append(doc.Metadata.MappingReferences, repeat)

		_, err := MappingDocumentToOSCAL(doc)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "mapping reference source-ref is duplicated with a different title, version or url")
	})
}

func TestMappingDocumentToOSCAL_ResourcesAndDescription(t *testing.T) {
	doc := newTestMappingDocument()
	doc.SourceReference.Remarks = "Only the 2026 edition"
	doc.TargetReference.Remarks = "Draft framework"
	doc.Remarks = ""
	doc.Metadata.Description = "Maps the source catalog to the target catalog."

	result, err := MappingDocumentToOSCAL(doc)
	require.NoError(t, err)
	assert.Equal(t, "Only the 2026 edition", result.Mappings.SourceResource.Remarks)
	assert.Equal(t, "Draft framework", result.Mappings.TargetResource.Remarks)
	assert.Equal(t, "Maps the source catalog to the target catalog.", result.Provenance.MappingDescription)
	assertValidMappingCollection(t, result)
}

func TestMappingDocumentToOSCAL_BackMatter(t *testing.T) {
	doc := newTestMappingDocument()
	doc.Metadata.MappingReferences[0].Version = "2026-02"
	doc.Metadata.MappingReferences[1].Url = ""

	result, err := MappingDocumentToOSCAL(doc)
	require.NoError(t, err)
	resources := *result.BackMatter.Resources
	require.Len(t, resources, 2)

	// The version is a property OSCAL defines for resources, so it has no ns.
	assert.Contains(t, *resources[0].Props, oscal12.Property{Name: "version", Value: "2026-02"})
	require.NotNil(t, resources[0].Rlinks)
	assert.Equal(t, "https://example.com/source", (*resources[0].Rlinks)[0].Href)
	assert.Equal(t, "*Source Catalog*. https://example.com/source", resources[0].Citation.Text)

	// Without a version or a url, neither is written.
	assert.Len(t, *resources[1].Props, 1)
	assert.Nil(t, resources[1].Rlinks)
	assert.Equal(t, "*Target Catalog*.", resources[1].Citation.Text)
	assertValidMappingCollection(t, result)
}
