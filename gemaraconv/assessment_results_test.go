// SPDX-License-Identifier: Apache-2.0

package gemaraconv

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	oscal "github.com/defenseunicorns/go-oscal/src/types/oscal-1-1-3"
	"github.com/gemaraproj/go-gemara"
	"github.com/gemaraproj/go-gemara/fetcher"
	oscalUtils "github.com/gemaraproj/go-gemara/internal/oscal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testImportApHref = "#6ba7b810-9dad-11d1-80b4-00c04fd430c8"

func TestEvaluationLogToOSCALAssessmentResults(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{
		Name:    "test-tool",
		Uri:     "https://github.com/test/tool",
		Version: "1.0.0",
		Type:    gemara.Software,
	}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check first requirement", gemara.Failed, "requirement not met", nil),
		makeAssessmentLog("REQ-2", "check second requirement", gemara.Passed, "", nil),
	})
	log.Metadata.Id = "eval-001"
	log.Target = gemara.Resource{Id: "sys-1", Name: "Test System", Type: gemara.Software}

	ar, err := EvaluationLogToOSCALAssessmentResults(log, WithImportApHref(testImportApHref))
	require.NoError(t, err)

	assert.NotEmpty(t, ar.UUID)
	assert.Equal(t, testImportApHref, ar.ImportAp.Href)
	assert.Contains(t, ar.Metadata.Title, "eval-001")
	require.Len(t, ar.Results, 1)

	result := ar.Results[0]
	assert.Contains(t, result.Title, "eval-001")
	require.NotNil(t, result.Findings)
	require.NotNil(t, result.Observations)
	require.Len(t, *result.Findings, 1)
	require.Len(t, *result.Observations, 2)

	finding := (*result.Findings)[0]
	assert.Equal(t, "CTRL-1", finding.Target.TargetId)
	assert.Equal(t, "objective-id", finding.Target.Type)

	require.NotNil(t, result.ReviewedControls.ControlSelections)
	require.Len(t, result.ReviewedControls.ControlSelections, 1)
	sel := result.ReviewedControls.ControlSelections[0]
	require.NotNil(t, sel.IncludeControls)
	require.Len(t, *sel.IncludeControls, 1)
	assert.Equal(t, "CTRL-1", (*sel.IncludeControls)[0].ControlId)

	assertValidOSCAL(t, ar)
}

func TestEvaluationLogToOSCALAssessmentResults_ZeroEvaluations(t *testing.T) {
	tests := []struct {
		name        string
		evaluations []*gemara.ControlEvaluation
	}{
		{name: "nil", evaluations: nil},
		{name: "explicitly empty", evaluations: []*gemara.ControlEvaluation{}},
		{name: "nil entry", evaluations: []*gemara.ControlEvaluation{nil}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := makeEvaluationLog(gemara.Actor{
				Name:    "test-tool",
				Uri:     "https://github.com/test/tool",
				Version: "1.0.0",
				Type:    gemara.Software,
			}, nil)
			log.Metadata.Id = "eval-zero"
			// makeEvaluationLog seeds one CTRL-1 evaluation; the cases under test
			// replace it entirely, so its logs argument is never read.
			log.Evaluations = tt.evaluations

			ar, err := EvaluationLogToOSCALAssessmentResults(log, WithImportApHref(testImportApHref))
			require.NoError(t, err)
			assert.Contains(t, ar.Metadata.Title, log.Metadata.Id)
			require.Len(t, ar.Results, 1)

			result := ar.Results[0]
			assert.Contains(t, result.Title, log.Metadata.Id)
			assert.Nil(t, result.Findings)
			require.NotNil(t, result.LocalDefinitions)
			require.NotNil(t, result.LocalDefinitions.InventoryItems)
			require.Len(t, *result.LocalDefinitions.InventoryItems, 1)
			item := (*result.LocalDefinitions.InventoryItems)[0]
			assert.Equal(t, log.Target.Name, item.Description)
			assert.Equal(t, log.Target.Id, propertyValue(t, item.Props, "gemara-resource-id"))
			assert.Equal(t, log.Target.Name, propertyValue(t, item.Props, "name"))
			require.Len(t, result.ReviewedControls.ControlSelections, 1)
			assert.Nil(t, result.ReviewedControls.ControlSelections[0].IncludeControls)

			data, err := json.Marshal(oscal.OscalModels{AssessmentResults: &ar})
			require.NoError(t, err)
			var document struct {
				AssessmentResults struct {
					Results []struct {
						ReviewedControls struct {
							ControlSelections []map[string]json.RawMessage `json:"control-selections"`
						} `json:"reviewed-controls"`
					} `json:"results"`
				} `json:"assessment-results"`
			}
			require.NoError(t, json.Unmarshal(data, &document))
			require.Len(t, document.AssessmentResults.Results, 1)
			selections := document.AssessmentResults.Results[0].ReviewedControls.ControlSelections
			require.Len(t, selections, 1)
			assert.NotContains(t, selections[0], "include-controls")
			assert.NotContains(t, selections[0], "include-all")
			assertValidOSCAL(t, ar)
		})
	}
}

func TestEvaluationLogToOSCALAssessmentResults_WithCatalogEnrichment(t *testing.T) {
	catalog := makeCatalog("CTRL-1", "Access Control", "Enforce access controls", "REQ-1", "Verify access is restricted", "Use RBAC")

	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check access", gemara.Failed, "access unrestricted", nil),
	})
	log.Metadata.Id = "eval-enriched"

	ar, err := EvaluationLogToOSCALAssessmentResults(log, WithImportApHref(testImportApHref), WithCatalog(catalog))
	require.NoError(t, err)
	require.Len(t, ar.Results, 1)

	finding := (*ar.Results[0].Findings)[0]
	assert.Equal(t, "Access Control", finding.Title)
	assertValidOSCAL(t, ar)
}

func TestEvaluationLogToOSCALAssessmentResults_ResultMapping(t *testing.T) {
	tests := []struct {
		result      gemara.Result
		wantState   string
		wantReason  string
		description string
	}{
		{gemara.Passed, "satisfied", "", "passed maps to satisfied"},
		{gemara.Failed, "not-satisfied", "", "failed maps to not-satisfied"},
		{gemara.NeedsReview, "not-satisfied", "needs-review", "needs-review maps to not-satisfied with reason"},
		{gemara.Unknown, "not-satisfied", "unknown", "unknown maps to not-satisfied with reason"},
		{gemara.NotApplicable, "not-satisfied", "not-applicable", "not-applicable maps to not-satisfied with reason"},
		{gemara.NotRun, "not-satisfied", "not-run", "not-run maps to not-satisfied with reason"},
		{gemara.Result(99), "not-satisfied", "invalid", "unrecognized result maps to not-satisfied with invalid"},
	}

	for _, tt := range tests {
		t.Run(tt.description, func(t *testing.T) {
			log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
				makeAssessmentLog("REQ-1", "check", tt.result, "", nil),
			})
			log.Evaluations[0].Result = tt.result

			ar, err := EvaluationLogToOSCALAssessmentResults(log)
			require.NoError(t, err)

			finding := (*ar.Results[0].Findings)[0]
			assert.Equal(t, tt.wantState, finding.Target.Status.State)
			assert.Equal(t, tt.wantReason, finding.Target.Status.Reason)
			assertValidOSCAL(t, ar)
		})
	}
}

func TestEvaluationLogToOSCALAssessmentResults_DefaultImportApHref(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)
	assert.Equal(t, "#", ar.ImportAp.Href)
}

func TestEvaluationLogToOSCALAssessmentResults_ObservationMethod(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "automated check", gemara.Passed, "", nil),
	})

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	obs := (*ar.Results[0].Observations)[0]
	assert.Contains(t, obs.Methods, "TEST")
}

func TestEvaluationLogToOSCALAssessmentResults_ReusedSkippedAssessment(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, nil)
	c := log.Evaluations[0]
	step := func(payload any) (gemara.Result, string, gemara.ConfidenceLevel) {
		payload.(*gemara.EvidenceCollector).AddEvidence(gemara.Evidence{Id: "run-1"})
		return gemara.Passed, "done", gemara.High
	}
	a := c.AddAssessment("REQ-1", "automated check", []string{"A"}, []gemara.AssessmentStep{step})
	c.Evaluate(&gemara.EvidenceCollector{}, []string{"A"})
	require.Len(t, a.Evidence, 1)

	c.Evaluate(&gemara.EvidenceCollector{}, []string{"B"})
	require.Equal(t, gemara.NotApplicable, a.Result)
	log.Result = c.Result
	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)
	assertValidOSCAL(t, ar)
	require.Len(t, ar.Results, 1)
	require.NotNil(t, ar.Results[0].AssessmentLog)
	require.Len(t, ar.Results[0].AssessmentLog.Entries, 1)
	assert.Nil(t, ar.Results[0].AssessmentLog.Entries[0].End)
	require.NotNil(t, ar.Results[0].Observations)
	require.Len(t, *ar.Results[0].Observations, 1)
	obs := (*ar.Results[0].Observations)[0]
	assert.Equal(t, []string{"EXAMINE"}, obs.Methods)
	assert.Nil(t, obs.RelevantEvidence)
}

func TestEvaluationLogToOSCALAssessmentResults_AssessmentLogEntries(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "first check", gemara.Passed, "", nil),
		makeAssessmentLog("REQ-2", "second check", gemara.Failed, "broke", nil),
	})

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	result := ar.Results[0]
	require.NotNil(t, result.AssessmentLog)
	require.Len(t, result.AssessmentLog.Entries, 2)
	assert.Contains(t, result.AssessmentLog.Entries[0].Title, "REQ-1")
	assert.Contains(t, result.AssessmentLog.Entries[1].Title, "REQ-2")
}

func TestEvaluationLogToOSCALAssessmentResults_TargetInventoryItem(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})
	log.Target = gemara.Resource{Id: "my-sys", Name: "Production System", Description: "The prod system"}

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	result := ar.Results[0]
	require.NotNil(t, result.LocalDefinitions)
	require.NotNil(t, result.LocalDefinitions.InventoryItems)
	require.Len(t, *result.LocalDefinitions.InventoryItems, 1)

	item := (*result.LocalDefinitions.InventoryItems)[0]
	assert.Equal(t, "The prod system", item.Description)
	require.NotNil(t, item.Props)
	props := *item.Props
	assert.Equal(t, "my-sys", props[0].Value)
	assert.Equal(t, "Production System", props[1].Value)
}

func TestEvaluationLogToOSCALAssessmentResults_TargetInventoryItemOmitsEmptyName(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})
	log.Target = gemara.Resource{Id: "my-sys"}

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	item := (*ar.Results[0].LocalDefinitions.InventoryItems)[0]
	require.NotNil(t, item.Props)
	require.Len(t, *item.Props, 1)
	assert.Equal(t, "my-sys", propertyValue(t, item.Props, "gemara-resource-id"))

	assertValidOSCAL(t, ar)
}

// The conversion rejects a log with no target id before it builds the
// inventory item, so targets without an id only reach the helper directly.
func TestBuildTargetInventoryItem_OmitsEmptyProps(t *testing.T) {
	tests := []struct {
		name      string
		target    gemara.Resource
		wantProps map[string]string
	}{
		{
			name:   "empty target",
			target: gemara.Resource{},
		},
		{
			name:      "name only",
			target:    gemara.Resource{Name: "Production System"},
			wantProps: map[string]string{"name": "Production System"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := buildTargetInventoryItem(tt.target)
			if tt.wantProps == nil {
				assert.Nil(t, item.Props)
			} else {
				require.NotNil(t, item.Props)
				require.Len(t, *item.Props, len(tt.wantProps))
				for name, value := range tt.wantProps {
					assert.Equal(t, value, propertyValue(t, item.Props, name))
				}
			}
		})
	}
}

func TestEvaluationLogConverter_ToOSCALAssessmentResults(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software},
		[]*gemara.AssessmentLog{makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil)})
	log.Metadata.Id = "eval-converter"

	converter := EvaluationLog(log)
	ar, err := converter.ToOSCALAssessmentResults(WithImportApHref(testImportApHref))
	require.NoError(t, err)
	require.Len(t, ar.Results, 1)
	assert.Contains(t, ar.Results[0].Title, "eval-converter")
}

func TestEvaluationLogToOSCALAssessmentResults_BackMatter(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})
	log.Metadata.MappingReferences = []gemara.MappingReference{
		{
			Id:          "CNSC",
			Title:       "Cloud Native Security Controls",
			Version:     "1.0.0",
			Description: "CNCF security controls catalog",
			Url:         "https://example.com/cnsc",
		},
	}

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	require.NotNil(t, ar.BackMatter)
	require.NotNil(t, ar.BackMatter.Resources)
	require.Len(t, *ar.BackMatter.Resources, 1)

	resource := (*ar.BackMatter.Resources)[0]
	assert.Equal(t, "Cloud Native Security Controls", resource.Title)
	assert.NotEmpty(t, resource.UUID)
	assertValidOSCAL(t, ar)
}

func TestEvaluationLogToOSCALAssessmentResults_RelevantEvidence(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})
	log.Evaluations[0].AssessmentLogs[0].Evidence = []gemara.Evidence{
		{
			Id:          "ev-1",
			Type:        gemara.EvidenceType("configuration"),
			CollectedAt: "2026-01-02T03:04:05Z",
			Source: gemara.EvidenceMapping{
				ReferenceId: "source-1",
				Coordinate:  "/etc/example.conf",
				Digest:      "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				Remarks:     "collected remotely",
			},
			Description: "The observed configuration.",
		},
		{
			Id:          "ev-2",
			Type:        gemara.EvidenceType("command-output"),
			CollectedAt: "2026-01-02T03:04:06Z",
			Source: gemara.EvidenceMapping{
				ReferenceId: "source-1",
				EntryId:     "entry-1",
			},
			Description: "The observed command output.",
		},
		{
			Id:          "ev-3",
			Type:        gemara.EvidenceType("command-output"),
			CollectedAt: "2026-01-02T03:04:07Z",
			Description: "The observed command output without a source.",
		},
	}
	log.Metadata.MappingReferences = []gemara.MappingReference{{Id: "source-1", Title: "Source"}}

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	obs := (*ar.Results[0].Observations)[0]
	require.NotNil(t, obs.RelevantEvidence)
	require.Len(t, *obs.RelevantEvidence, 3)
	evidence := (*obs.RelevantEvidence)[0]
	assert.Equal(t, "The observed configuration.", evidence.Description)
	assert.Equal(t, "collected remotely", evidence.Remarks)
	require.NotNil(t, evidence.Links)
	require.Len(t, *evidence.Links, 1)
	assert.Equal(t, "resource", (*evidence.Links)[0].Rel)
	require.NotNil(t, ar.BackMatter)
	assert.Equal(t, "#"+(*ar.BackMatter.Resources)[0].UUID, (*evidence.Links)[0].Href)
	require.NotNil(t, evidence.Props)
	props := make(map[string]string, len(*evidence.Props))
	for _, prop := range *evidence.Props {
		assert.Equal(t, "https://github.com/gemaraproj/go-gemara/ns/oscal", prop.Ns)
		props[prop.Name] = prop.Value
	}
	assert.Equal(t, "ev-1", props["id"])
	assert.Equal(t, "configuration", props["type"])
	assert.Equal(t, "2026-01-02T03:04:05Z", props["collected-at"])
	assert.Equal(t, "source-1", props["source-reference-id"])
	assert.Equal(t, "/etc/example.conf", props["source-coordinate"])
	assert.Equal(t, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", props["source-digest"])
	require.NotNil(t, (*ar.BackMatter.Resources)[0].Rlinks)
	hashes := (*(*ar.BackMatter.Resources)[0].Rlinks)[0].Hashes
	assert.Nil(t, hashes)
	secondEvidence := (*obs.RelevantEvidence)[1]
	assert.Equal(t, "The observed command output.", secondEvidence.Description)
	require.NotNil(t, secondEvidence.Links)
	assert.Equal(t, "#"+(*ar.BackMatter.Resources)[0].UUID, (*secondEvidence.Links)[0].Href)
	require.NotNil(t, secondEvidence.Props)
	assert.Len(t, *secondEvidence.Props, 5)
	assert.Equal(t, "entry-1", (*secondEvidence.Props)[4].Value)
	thirdEvidence := (*obs.RelevantEvidence)[2]
	assert.Equal(t, "The observed command output without a source.", thirdEvidence.Description)
	assert.Nil(t, thirdEvidence.Links)
	require.NotNil(t, thirdEvidence.Props)
	assert.Len(t, *thirdEvidence.Props, 3)
	assertValidOSCAL(t, ar)
}

func TestEvaluationLogToOSCALAssessmentResults_OmitsRelevantEvidenceWhenEmpty(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	assert.Nil(t, (*ar.Results[0].Observations)[0].RelevantEvidence)
}

func TestEvaluationLogToOSCALAssessmentResults_OmitsEvidencePayload(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})
	log.Evaluations[0].AssessmentLogs[0].Evidence = []gemara.Evidence{{
		Id:      "ev-1",
		Payload: func() {},
	}}

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	props := *(*(*ar.Results[0].Observations)[0].RelevantEvidence)[0].Props
	for _, prop := range props {
		assert.NotEqual(t, "payload", prop.Name)
	}
}

func TestEvaluationLogToOSCALAssessmentResults_PreservesEvidenceDigest(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})
	log.Evaluations[0].AssessmentLogs[0].Evidence = []gemara.Evidence{
		{Source: gemara.EvidenceMapping{Digest: "sha3-512:arbitrary-encoding=="}},
		{Source: gemara.EvidenceMapping{Digest: "not-a-digest"}},
		{Source: gemara.EvidenceMapping{ReferenceId: "unknown", Digest: "sha256:abc123"}},
		{},
	}
	log.Metadata.MappingReferences = []gemara.MappingReference{{Title: "Unidentified source"}}

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)
	evidence := *(*ar.Results[0].Observations)[0].RelevantEvidence
	require.Len(t, evidence, 4)

	assert.Equal(t, "sha3-512:arbitrary-encoding==", propertyValue(t, evidence[0].Props, "source-digest"))
	assert.Equal(t, "not-a-digest", propertyValue(t, evidence[1].Props, "source-digest"))
	assert.Equal(t, "sha256:abc123", propertyValue(t, evidence[2].Props, "source-digest"))
	assert.Nil(t, evidence[2].Links)
	assert.Nil(t, evidence[3].Props)
	assert.Nil(t, evidence[3].Links)
	assert.Nil(t, ar.BackMatter)
}

func TestEvaluationLogToOSCALAssessmentResults_NoBackMatterWhenEmpty(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)
	assert.Nil(t, ar.BackMatter)
}

func TestEvaluationLogToOSCALAssessmentResults_PartyUUIDConsistency(t *testing.T) {
	log := makeEvaluationLog(gemara.Actor{Name: "tool", Type: gemara.Software}, []*gemara.AssessmentLog{
		makeAssessmentLog("REQ-1", "check", gemara.Passed, "", nil),
	})

	ar, err := EvaluationLogToOSCALAssessmentResults(log)
	require.NoError(t, err)

	require.NotNil(t, ar.Metadata.Parties)
	metadataPartyUUID := (*ar.Metadata.Parties)[0].UUID

	result := ar.Results[0]
	require.NotNil(t, result.Findings)
	finding := (*result.Findings)[0]
	require.NotNil(t, finding.Origins)
	originActorUUID := (*finding.Origins)[0].Actors[0].ActorUuid

	assert.Equal(t, metadataPartyUUID, originActorUUID, "metadata party UUID must match origin actor UUID")

	require.NotNil(t, result.AssessmentLog)
	loggedByUUID := (*result.AssessmentLog.Entries[0].LoggedBy)[0].PartyUuid
	assert.Equal(t, metadataPartyUUID, loggedByUUID, "metadata party UUID must match log entry party UUID")
}

func TestMapActorType(t *testing.T) {
	assert.Equal(t, "person", mapActorType(gemara.Human))
	assert.Equal(t, "tool", mapActorType(gemara.Software))
	assert.Equal(t, "tool", mapActorType(gemara.SoftwareAssisted))
}

func TestMapPartyType(t *testing.T) {
	assert.Equal(t, "person", mapPartyType(gemara.Human))
	assert.Equal(t, "organization", mapPartyType(gemara.Software))
	assert.Equal(t, "organization", mapPartyType(gemara.SoftwareAssisted))
}

// Helpers

func assertValidOSCAL(t *testing.T, ar oscal.AssessmentResults) {
	t.Helper()
	model := oscal.OscalModels{AssessmentResults: &ar}
	data, err := json.MarshalIndent(model, "", "  ")
	require.NoError(t, err)
	require.NotEmpty(t, data)

	var roundtrip oscal.OscalModels
	require.NoError(t, json.Unmarshal(data, &roundtrip))
	require.NotNil(t, roundtrip.AssessmentResults)

	require.NoError(t, oscalUtils.Validate(roundtrip))
}

func propertyValue(t *testing.T, props *[]oscal.Property, name string) string {
	t.Helper()
	require.NotNil(t, props)
	for _, prop := range *props {
		if prop.Name == name {
			return prop.Value
		}
	}
	t.Fatalf("property %q not found", name)
	return ""
}

// TestEvaluationLogToOSCALAssessmentResults_FixtureEvidence is an end-to-end
// pass over the enriched fixture: load test-data/good-evaluation-log.yaml
// through the public loader and verify the evidence blocks (sources, digests,
// coordinates) survive conversion as RelevantEvidence with links back into
// the back-matter resources for their mapping references.
func TestEvaluationLogToOSCALAssessmentResults_FixtureEvidence(t *testing.T) {
	log, err := gemara.Load[gemara.EvaluationLog](context.Background(), &fetcher.File{}, "../test-data/good-evaluation-log.yaml")
	require.NoError(t, err)

	ar, err := EvaluationLogToOSCALAssessmentResults(*log)
	require.NoError(t, err)

	require.Len(t, ar.Results, 1)
	require.NotNil(t, ar.Results[0].Observations)
	observations := *ar.Results[0].Observations
	require.Len(t, observations, 2)

	// The first assessment (OSPS-AC-01.01) carries the fixture's three
	// evidence blocks; the second (OSPS-DO-01.01) has none.
	require.NotNil(t, observations[0].RelevantEvidence)
	relevant := *observations[0].RelevantEvidence
	require.Len(t, relevant, 3)
	assert.Nil(t, observations[1].RelevantEvidence)

	branchProtection := relevant[0]
	assert.Equal(t, "branch-protection", propertyValue(t, branchProtection.Props, "id"))
	assert.Equal(t, "configuration", propertyValue(t, branchProtection.Props, "type"))
	assert.Equal(t, "api", propertyValue(t, branchProtection.Props, "source-reference-id"))
	assert.Equal(t, "/repos/revanite-io/pvtr-github-repo/branches/main/protection", propertyValue(t, branchProtection.Props, "source-coordinate"))
	assert.Equal(t, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", propertyValue(t, branchProtection.Props, "source-digest"))
	assert.Equal(t, "Retrieved through the GitHub REST API", branchProtection.Remarks)
	require.NotNil(t, branchProtection.Links)
	require.Len(t, *branchProtection.Links, 1)
	assertResourceLink(t, ar, (*branchProtection.Links)[0].Href, "https://api.github.com")

	mfaRequirement := relevant[1]
	assert.Equal(t, "mfa-requirement", propertyValue(t, mfaRequirement.Props, "id"))
	assert.Equal(t, "osps", propertyValue(t, mfaRequirement.Props, "source-reference-id"))
	assert.Equal(t, "OSPS-AC-01.01", propertyValue(t, mfaRequirement.Props, "source-entry-id"))
	assert.Equal(t, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", propertyValue(t, mfaRequirement.Props, "source-digest"))
	require.NotNil(t, mfaRequirement.Links)
	require.Len(t, *mfaRequirement.Links, 1)
	assertResourceLink(t, ar, (*mfaRequirement.Links)[0].Href, "https://baseline.openssf.org")

	scanSummary := relevant[2]
	assert.Equal(t, "scan-summary", propertyValue(t, scanSummary.Props, "id"))
	assert.Nil(t, scanSummary.Links, "scan-summary has no source reference, so no resource link")

	assertValidOSCAL(t, ar)
}

// assertResourceLink verifies that an evidence link's "#<uuid>" href resolves
// to a back-matter resource whose rlink points at wantURL.
func assertResourceLink(t *testing.T, ar oscal.AssessmentResults, href, wantURL string) {
	t.Helper()
	require.True(t, strings.HasPrefix(href, "#"), "evidence link must point inside the document: %s", href)
	resourceUUID := strings.TrimPrefix(href, "#")
	require.NotNil(t, ar.BackMatter)
	require.NotNil(t, ar.BackMatter.Resources)
	for _, r := range *ar.BackMatter.Resources {
		if r.UUID == resourceUUID {
			require.NotNil(t, r.Rlinks)
			require.Len(t, *r.Rlinks, 1)
			assert.Equal(t, wantURL, (*r.Rlinks)[0].Href)
			return
		}
	}
	t.Errorf("no back-matter resource with uuid %s", resourceUUID)
}
