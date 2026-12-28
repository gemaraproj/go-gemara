package gemara

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPolicy_ToMarkdownChecklist(t *testing.T) {
	tests := []struct {
		name     string
		policy   *Policy
		wantErr  bool
		validate func(*testing.T, string)
	}{
		{
			name: "Single Plan",
			policy: &Policy{
				Metadata: Metadata{
					Id: "test-policy",
					Author: Actor{
						Name:    "Test Author",
						Version: "1.0.0",
					},
				},
				Title: "Test Security Policy",
				Adherence: Adherence{
					AssessmentPlans: []AssessmentPlan{
						{
							Id:            "plan-1",
							RequirementId: "REQ-001",
							Frequency:     "quarterly",
							EvaluationMethods: []AcceptedMethod{
								{
									Type:        MethodIntent,
									Description: "Run automated security scan",
								},
							},
							EvidenceRequirements: "Scan report",
						},
					},
				},
			},
			wantErr: false,
			validate: func(t *testing.T, got string) {
				assert.Contains(t, got, "Test Security Policy")
				assert.Contains(t, got, "[Plan: plan-1]")
				assert.Contains(t, got, "Run automated security scan")
			},
		},
		{
			name: "Multiple Plans",
			policy: &Policy{
				Metadata: Metadata{
					Id: "multi-plan-policy",
					Author: Actor{
						Name: "Multi Author",
					},
				},
				Title: "Multi Plan Policy",
				Adherence: Adherence{
					AssessmentPlans: []AssessmentPlan{
						{
							Id:            "plan-1",
							RequirementId: "REQ-001",
							Frequency:     "monthly",
							EvaluationMethods: []AcceptedMethod{
								{Type: MethodIntent, Description: "Automated check"},
							},
						},
						{
							Id:            "plan-2",
							RequirementId: "REQ-001",
							Frequency:     "quarterly",
							EvaluationMethods: []AcceptedMethod{
								{Type: MethodBehavioral, Description: "Manual review"},
							},
						},
						{
							Id:            "plan-3",
							RequirementId: "REQ-002",
							Frequency:     "annually",
							EvaluationMethods: []AcceptedMethod{
								{Type: MethodIntent},
							},
						},
					},
				},
			},
			wantErr: false,
			validate: func(t *testing.T, got string) {
				assert.Equal(t, 1, strings.Count(got, "## Assessment Requirement: REQ-001"))
				assert.Equal(t, 1, strings.Count(got, "## Assessment Requirement: REQ-002"))
				assert.Contains(t, got, "[Plan: plan-1]")
				assert.Contains(t, got, "[Plan: plan-2]")
			},
		},
		{
			name: "Multiple Methods",
			policy: &Policy{
				Metadata: Metadata{Id: "multi-method-policy"},
				Title:    "Multi Method Policy",
				Adherence: Adherence{
					AssessmentPlans: []AssessmentPlan{
						{
							Id:            "plan-1",
							RequirementId: "REQ-001",
							Frequency:     "monthly",
							EvaluationMethods: []AcceptedMethod{
								{
									Type:        MethodIntent,
									Description: "Primary automated check",
								},
								{
									Type:        MethodBehavioral,
									Description: "Secondary manual review",
								},
							},
						},
					},
				},
			},
			wantErr: false,
			validate: func(t *testing.T, got string) {
				assert.Contains(t, got, "Primary automated check")
				assert.Contains(t, got, "Secondary manual review")
			},
		},
		{
			name: "No Methods Error",
			policy: &Policy{
				Metadata: Metadata{Id: "no-methods-policy"},
				Title:    "No Methods Policy",
				Adherence: Adherence{
					AssessmentPlans: []AssessmentPlan{
						{
							Id:                "plan-1",
							RequirementId:     "REQ-001",
							Frequency:         "quarterly",
							EvaluationMethods: []AcceptedMethod{},
						},
					},
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.policy.ToMarkdownChecklist()
			if tt.wantErr {
				require.Error(t, err, "expected error but got none")
				return
			}
			require.NoError(t, err, "unexpected error generating checklist")
			if tt.validate != nil {
				tt.validate(t, got)
			}
		})
	}
}

func TestPolicy_ToMarkdownChecklistApplicability(t *testing.T) {
	methods := []AcceptedMethod{{Type: MethodIntent, Description: "Review evidence"}}
	policy := &Policy{
		Title:    "Access Policy",
		Metadata: Metadata{Id: "access-policy"},
		Adherence: Adherence{AssessmentPlans: []AssessmentPlan{
			{Id: "plan-production", RequirementId: "REQ-001", EvaluationMethods: methods},
			{Id: "plan-staging", RequirementId: "REQ-002", EvaluationMethods: methods},
		}},
	}
	production := &ControlCatalog{
		Metadata: Metadata{ApplicabilityGroups: []Group{{Id: "production"}, {Id: "staging"}, {Id: "isolated"}}},
		Controls: []Control{{AssessmentRequirements: []AssessmentRequirement{
			{Id: "REQ-001", Applicability: []string{"production", "staging"}},
		}}},
	}
	staging := &ControlCatalog{
		Metadata: Metadata{ApplicabilityGroups: []Group{{Id: "staging"}}},
		Controls: []Control{{AssessmentRequirements: []AssessmentRequirement{
			{Id: "REQ-002", Applicability: []string{"staging"}},
		}}},
	}
	catalogs := map[string]*ControlCatalog{"production-catalog": production, "staging-catalog": staging}
	const heading = "# Policy Checklist: Access Policy (access-policy)\n\n"
	const productionSection = "## Assessment Requirement: REQ-001\n\n- [ ] Review evidence [Plan: plan-production]\n"
	const stagingSection = "## Assessment Requirement: REQ-002\n\n- [ ] Review evidence [Plan: plan-staging]\n"
	const full = heading + productionSection + "\n---\n\n" + stagingSection

	tests := []struct {
		name    string
		options []ChecklistOption
		want    string
		wantErr string
	}{
		{"matching group", []ChecklistOption{WithCatalogs(catalogs), WithApplicability("production")}, heading + productionSection, ""},
		{"multiple catalogs and groups", []ChecklistOption{WithCatalogs(catalogs), WithApplicability("production", "staging")}, full, ""},
		{"declared group without matches", []ChecklistOption{WithCatalogs(catalogs), WithApplicability("isolated")}, heading, ""},
		{"unknown group", []ChecklistOption{WithCatalogs(catalogs), WithApplicability("prodution")}, "", "unknown applicability group \"prodution\""},
		{"omitted filter", []ChecklistOption{WithCatalogs(catalogs)}, full, ""},
		{"no catalogs", []ChecklistOption{WithApplicability("production")}, "", "at least one control catalog is required"},
		{
			name: "missing requirement",
			options: []ChecklistOption{
				WithCatalogs(map[string]*ControlCatalog{"production-catalog": production}), WithApplicability("production"),
			},
			wantErr: "assessment plan \"plan-staging\" references requirement \"REQ-002\" missing from the supplied catalogs",
		},
		{
			name: "ambiguous requirement",
			options: []ChecklistOption{
				WithCatalogs(map[string]*ControlCatalog{"first": production, "second": production}), WithApplicability("production"),
			},
			wantErr: "assessment requirement \"REQ-001\" is ambiguous across supplied catalogs",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := policy.ToMarkdownChecklist(tt.options...)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestPolicy_ToMarkdownChecklistPolicyApplicability(t *testing.T) {
	production := []string{"production"}
	catalog := &ControlCatalog{
		Metadata: Metadata{
			Id:                  "CATALOG",
			ApplicabilityGroups: []Group{{Id: "production"}, {Id: "staging"}},
		},
		Controls: []Control{
			{
				Id: "CTRL",
				AssessmentRequirements: []AssessmentRequirement{
					{Id: "CTRL.OVERRIDDEN", Applicability: []string{"staging"}},
					{Id: "CTRL.RETIRED", Applicability: production, State: LifecycleRetired},
					{Id: "CTRL.EXCLUDED", Applicability: production},
					{Id: "CTRL.REMOVED", Applicability: production},
				},
			},
			{
				Id: "EXCLUDED",
				AssessmentRequirements: []AssessmentRequirement{
					{Id: "EXCLUDED.REQ", Applicability: production},
				},
			},
			{
				Id:    "RETIRED",
				State: LifecycleRetired,
				AssessmentRequirements: []AssessmentRequirement{
					{Id: "RETIRED.REQ", Applicability: production},
				},
			},
		},
	}
	policy := &Policy{Imports: Imports{Catalogs: []CatalogImport{
		{
			ReferenceId: "catalog-alias",
			Exclusions:  []string{"EXCLUDED", "CTRL.EXCLUDED"},
			AssessmentRequirementModifications: []AssessmentRequirementModifier{
				{TargetId: "CTRL.OVERRIDDEN", ModificationType: ModOverride, Applicability: production},
				{TargetId: "CTRL.REMOVED", ModificationType: ModRemove},
				{TargetId: "CTRL.ADDED", ModificationType: ModAdd, Applicability: production},
			},
		},
	}}}
	for _, id := range []string{"CTRL.OVERRIDDEN", "CTRL.RETIRED", "CTRL.EXCLUDED", "CTRL.REMOVED", "EXCLUDED.REQ", "RETIRED.REQ", "CTRL.ADDED"} {
		policy.Adherence.AssessmentPlans = append(policy.Adherence.AssessmentPlans, AssessmentPlan{
			RequirementId:     id,
			EvaluationMethods: []AcceptedMethod{{Type: MethodIntent, Description: "Review evidence"}},
		})
	}
	policyBefore, err := json.Marshal(policy)
	require.NoError(t, err)
	catalogBefore, err := json.Marshal(catalog)
	require.NoError(t, err)

	got, err := policy.ToMarkdownChecklist(
		WithCatalogs(map[string]*ControlCatalog{"catalog-alias": catalog}),
		WithApplicability("production"),
	)
	require.NoError(t, err)
	const expected = "## Assessment Requirement: CTRL.OVERRIDDEN\n\n- [ ] Review evidence\n\n---\n\n## Assessment Requirement: CTRL.ADDED\n\n- [ ] Review evidence\n"
	assert.Equal(t, expected, got)

	policyAfter, err := json.Marshal(policy)
	require.NoError(t, err)
	catalogAfter, err := json.Marshal(catalog)
	require.NoError(t, err)
	assert.Equal(t, policyBefore, policyAfter)
	assert.Equal(t, catalogBefore, catalogAfter)
}
