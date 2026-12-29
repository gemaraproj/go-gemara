// SPDX-License-Identifier: Apache-2.0

package gemaraconv

import (
	"os"
	"testing"
	"time"

	oscal "github.com/defenseunicorns/go-oscal/src/types/oscal-1-1-3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gemaraproj/go-gemara"
	"github.com/gemaraproj/go-gemara/internal/codec"
	oscalUtils "github.com/gemaraproj/go-gemara/internal/oscal"
)

// fixtureImports points the fixture's reference ids at converted OSCAL
// documents instead of the Gemara YAML urls in its mapping references.
var fixtureImports = map[string]string{
	"ORG-BASELINE": "baseline-profile.json",
	"FINOS-CCC":    "ccc-catalog.json",
	"FINOS-AIR":    "air-catalog.json",
}

func loadPolicyFixture(t *testing.T) gemara.Policy {
	t.Helper()
	data, err := os.ReadFile("../test-data/good-policy-imports.yaml")
	require.NoError(t, err)
	var policy gemara.Policy
	require.NoError(t, codec.UnmarshalYAML(data, &policy))
	return policy
}

func loadCatalogFixture(t *testing.T, path string) gemara.ControlCatalog {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var catalog gemara.ControlCatalog
	require.NoError(t, codec.UnmarshalYAML(data, &catalog))
	return catalog
}

// minimalPolicy returns a policy that imports one catalog through a mapping
// reference with a url.
func minimalPolicy(imp gemara.CatalogImport) gemara.Policy {
	imp.ReferenceId = "CAT"
	return gemara.Policy{
		Title: "Minimal Policy",
		Metadata: gemara.Metadata{
			Id:      "MIN-POLICY",
			Type:    gemara.PolicyArtifact,
			Version: "1.0.0",
			Author:  gemara.Actor{Id: "author", Name: "Author", Type: gemara.Human},
			MappingReferences: []gemara.MappingReference{
				{Id: "CAT", Title: "Catalog", Version: "1.0.0", Url: "catalog.json"},
			},
		},
		Contacts: gemara.RACI{
			Responsible: []gemara.Contact{{Name: "Owner"}},
			Accountable: []gemara.Contact{{Name: "Owner"}},
		},
		Imports: gemara.Imports{Catalogs: []gemara.CatalogImport{imp}},
	}
}

func alterationsById(t *testing.T, profile oscal.Profile) map[string]oscal.Alteration {
	t.Helper()
	out := make(map[string]oscal.Alteration)
	if profile.Modify == nil || profile.Modify.Alters == nil {
		return out
	}
	for _, alt := range *profile.Modify.Alters {
		out[alt.ControlId] = alt
	}
	return out
}

func excludedIds(imp oscal.Import) []string {
	if imp.ExcludeControls == nil {
		return nil
	}
	var ids []string
	for _, sel := range *imp.ExcludeControls {
		if sel.WithIds != nil {
			ids = append(ids, *sel.WithIds...)
		}
	}
	return ids
}

func TestPolicyToOSCAL_Fixture(t *testing.T) {
	policy := loadPolicyFixture(t)

	profile, err := PolicyToOSCAL(policy, WithOSCALImports(fixtureImports))
	require.NoError(t, err)
	require.NoError(t, oscalUtils.Validate(oscal.OscalModels{Profile: &profile}))

	t.Run("imports", func(t *testing.T) {
		require.Len(t, profile.Imports, 3)

		baseline := profile.Imports[0]
		assert.Equal(t, "baseline-profile.json", baseline.Href)
		assert.NotNil(t, baseline.IncludeAll)
		assert.Nil(t, baseline.ExcludeControls)

		ccc := profile.Imports[1]
		assert.Equal(t, "ccc-catalog.json", ccc.Href)
		assert.NotNil(t, ccc.IncludeAll)
		assert.Equal(t, []string{"CCC.C09.TR03", "CCC.C10"}, excludedIds(ccc))

		air := profile.Imports[2]
		assert.Equal(t, "air-catalog.json", air.Href)
		assert.Equal(t, []string{"air-det-015"}, excludedIds(air))
	})

	t.Run("alterations are sorted by control id", func(t *testing.T) {
		require.NotNil(t, profile.Modify)
		require.NotNil(t, profile.Modify.Alters)
		var ids []string
		for _, alt := range *profile.Modify.Alters {
			ids = append(ids, alt.ControlId)
		}
		assert.Equal(t, []string{
			"CCC.C01", "CCC.C01.TR01", "CCC.C06.TR01", "CCC.C08", "CCC.C08.TR02", "air-prev-005",
		}, ids)
	})

	t.Run("constraints", func(t *testing.T) {
		alters := alterationsById(t, profile)
		adds := *alters["CCC.C01"].Adds
		require.Len(t, adds, 1)
		part := (*adds[0].Parts)[0]
		assert.Equal(t, "constraint", part.Name)
		assert.Equal(t, oscalUtils.GemaraNamespace, part.Ns)
		assert.Equal(t, "CCC.C01_cst.CST-ENC-01", part.ID)
		assert.Equal(t, "Keys used for encryption at rest are rotated at least every 90 days.", part.Prose)

		guidance := *alters["air-prev-005"].Adds
		assert.Equal(t, "air-prev-005_cst.CST-AI-01", (*guidance[0].Parts)[0].ID)
	})

	t.Run("removed requirement keeps its rationale", func(t *testing.T) {
		require.NotNil(t, profile.Metadata.Props)
		props := *profile.Metadata.Props
		require.Len(t, props, 1)
		assert.Equal(t, "removed-requirement", props[0].Name)
		assert.Equal(t, "CCC.C09.TR03", props[0].Value)
		assert.Equal(t, "MOD-03", props[0].Group)
		assert.Contains(t, props[0].Remarks, "tamper-proof log store")
	})

	t.Run("metadata", func(t *testing.T) {
		md := profile.Metadata
		assert.Equal(t, "Cloud Storage Policy", md.Title)
		assert.Equal(t, "1.2.0", md.Version)
		require.NotNil(t, md.Published)
		assert.Equal(t, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), md.Published.UTC())

		require.NotNil(t, md.Roles)
		var roleIds []string
		for _, r := range *md.Roles {
			roleIds = append(roleIds, r.ID)
		}
		assert.Equal(t, []string{"author", "responsible", "accountable", "consulted", "informed"}, roleIds)

		// The author party plus four distinct contacts: Platform Security
		// is listed as responsible and consulted but appears once.
		require.NotNil(t, md.Parties)
		assert.Len(t, *md.Parties, 5)

		parties := make(map[string]oscal.Party)
		for _, p := range *md.Parties {
			parties[p.UUID] = p
		}
		for _, rp := range *md.ResponsibleParties {
			for _, id := range rp.PartyUuids {
				assert.Contains(t, parties, id, "role %s names an unknown party", rp.RoleId)
			}
		}
	})

	t.Run("back matter lists the mapping references", func(t *testing.T) {
		require.NotNil(t, profile.BackMatter)
		require.NotNil(t, profile.BackMatter.Resources)
		assert.Len(t, *profile.BackMatter.Resources, 3)
	})
}

// TestPolicyProfileMatchesConvertedCatalogs converts the catalogs the fixture
// imports with this package and checks that every id the profile selects or
// alters exists in them, so the profile resolves against those catalogs.
func TestPolicyProfileMatchesConvertedCatalogs(t *testing.T) {
	ccc, err := CatalogToOSCAL(loadCatalogFixture(t, "../test-data/good-ccc.yaml"))
	require.NoError(t, err)

	aigf, err := goodAIGFExample()
	require.NoError(t, err)
	air, _, err := GuidanceToOSCAL(aigf, "air-catalog.json")
	require.NoError(t, err)

	profile, err := PolicyToOSCAL(loadPolicyFixture(t), WithOSCALImports(fixtureImports))
	require.NoError(t, err)

	controls := map[string]map[string]oscal.Control{
		"ccc-catalog.json": catalogControls(ccc),
		"air-catalog.json": catalogControls(air),
	}

	owner := make(map[string]string)
	for _, imp := range profile.Imports {
		known, ok := controls[imp.Href]
		if !ok {
			continue
		}
		for _, id := range excludedIds(imp) {
			assert.Contains(t, known, id, "%s excludes an id it does not define", imp.Href)
		}
		for id := range known {
			owner[id] = imp.Href
		}
	}

	for _, alt := range *profile.Modify.Alters {
		href, ok := owner[alt.ControlId]
		require.True(t, ok, "alteration targets %s, which no imported catalog defines", alt.ControlId)
		partIds := controlPartIds(controls[href][alt.ControlId])

		if alt.Adds != nil {
			for _, add := range *alt.Adds {
				if add.ById != "" {
					assert.Contains(t, partIds, add.ById, "addition to %s targets a missing part", alt.ControlId)
				}
			}
		}
		if alt.Removes != nil {
			for _, rm := range *alt.Removes {
				// The fixture catalog has no recommendations, so only the
				// statement removal is certain to match.
				if rm.ById == alt.ControlId+"_smt" {
					assert.Contains(t, partIds, rm.ById)
				}
			}
		}
	}
}

func catalogControls(catalog oscal.Catalog) map[string]oscal.Control {
	out := make(map[string]oscal.Control)
	var walk func([]oscal.Control)
	walk = func(cs []oscal.Control) {
		for _, c := range cs {
			out[c.ID] = c
			if c.Controls != nil {
				walk(*c.Controls)
			}
		}
	}
	if catalog.Groups != nil {
		for _, g := range *catalog.Groups {
			if g.Controls != nil {
				walk(*g.Controls)
			}
		}
	}
	return out
}

func controlPartIds(c oscal.Control) map[string]struct{} {
	out := make(map[string]struct{})
	var walk func([]oscal.Part)
	walk = func(ps []oscal.Part) {
		for _, p := range ps {
			out[p.ID] = struct{}{}
			if p.Parts != nil {
				walk(*p.Parts)
			}
		}
	}
	if c.Parts != nil {
		walk(*c.Parts)
	}
	return out
}

func TestPolicyToOSCAL_Modifications(t *testing.T) {
	tests := []struct {
		name        string
		mod         gemara.AssessmentRequirementModifier
		wantRemoves []string
		// wantParts maps each added part id to its name.
		wantParts map[string]string
		wantById  string
	}{
		{
			name: "Add appends text to the statement",
			mod: gemara.AssessmentRequirementModifier{
				Id: "M1", TargetId: "REQ.01", ModificationType: gemara.ModAdd,
				Text: "Extra text.", Recommendation: "Extra advice.",
			},
			wantParts: map[string]string{"REQ.01_smt.M1": "item", "REQ.01_gdn.M1": "guidance"},
			wantById:  "REQ.01_smt",
		},
		{
			name: "Modify text only leaves the guidance alone",
			mod: gemara.AssessmentRequirementModifier{
				Id: "M2", TargetId: "REQ.01", ModificationType: gemara.ModModify, Text: "New text.",
			},
			wantRemoves: []string{"REQ.01_smt"},
			wantParts:   map[string]string{"REQ.01_smt": "statement"},
		},
		{
			name: "Modify recommendation only leaves the statement alone",
			mod: gemara.AssessmentRequirementModifier{
				Id: "M3", TargetId: "REQ.01", ModificationType: gemara.ModModify, Recommendation: "New advice.",
			},
			wantRemoves: []string{"REQ.01_gdn"},
			wantParts:   map[string]string{"REQ.01_gdn": "guidance"},
		},
		{
			name: "Replace removes statement and guidance",
			mod: gemara.AssessmentRequirementModifier{
				Id: "M4", TargetId: "REQ.01", ModificationType: gemara.ModReplace, Text: "Replacement.",
			},
			wantRemoves: []string{"REQ.01_smt", "REQ.01_gdn"},
			wantParts:   map[string]string{"REQ.01_smt": "statement"},
		},
		{
			name: "Override behaves like Replace",
			mod: gemara.AssessmentRequirementModifier{
				Id: "M5", TargetId: "REQ.01", ModificationType: gemara.ModOverride,
				Text: "Override.", Recommendation: "Override advice.",
			},
			wantRemoves: []string{"REQ.01_smt", "REQ.01_gdn"},
			wantParts:   map[string]string{"REQ.01_smt": "statement", "REQ.01_gdn": "guidance"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.mod.ModificationRationale = "Because."
			tt.mod.Applicability = []string{"prod"}
			policy := minimalPolicy(gemara.CatalogImport{
				AssessmentRequirementModifications: []gemara.AssessmentRequirementModifier{tt.mod},
			})

			profile, err := PolicyToOSCAL(policy)
			require.NoError(t, err)
			require.NoError(t, oscalUtils.Validate(oscal.OscalModels{Profile: &profile}))

			alt, ok := alterationsById(t, profile)["REQ.01"]
			require.True(t, ok)

			var removes []string
			if alt.Removes != nil {
				for _, rm := range *alt.Removes {
					removes = append(removes, rm.ById)
				}
			}
			assert.Equal(t, tt.wantRemoves, removes)

			gotParts := make(map[string]string)
			var byIds []string
			var props []oscal.Property
			for _, add := range *alt.Adds {
				if add.ById != "" {
					byIds = append(byIds, add.ById)
				}
				if add.Parts != nil {
					for _, p := range *add.Parts {
						gotParts[p.ID] = p.Name
					}
				}
				if add.Props != nil {
					props = append(props, *add.Props...)
				}
			}
			assert.Equal(t, tt.wantParts, gotParts)
			if tt.wantById != "" {
				assert.Equal(t, []string{tt.wantById}, byIds)
			} else {
				assert.Empty(t, byIds)
			}

			require.Len(t, props, 2)
			assert.Equal(t, "modification", props[0].Name)
			assert.Equal(t, tt.mod.Id, props[0].Value)
			assert.Equal(t, tt.mod.ModificationType.String(), props[0].Class)
			assert.Equal(t, "Because.", props[0].Remarks)
			assert.Equal(t, "applicability", props[1].Name)
			assert.Equal(t, "prod", props[1].Value)
		})
	}
}

func TestPolicyToOSCAL_TwoModificationsShareOneAlteration(t *testing.T) {
	policy := minimalPolicy(gemara.CatalogImport{
		AssessmentRequirementModifications: []gemara.AssessmentRequirementModifier{
			{Id: "M1", TargetId: "REQ.01", ModificationType: gemara.ModModify, ModificationRationale: "r1", Text: "One."},
			{Id: "M2", TargetId: "REQ.01", ModificationType: gemara.ModAdd, ModificationRationale: "r2", Recommendation: "Two."},
		},
		Constraints: []gemara.Constraint{{Id: "C1", TargetId: "REQ.01", Text: "Three."}},
	})

	profile, err := PolicyToOSCAL(policy)
	require.NoError(t, err)
	require.Len(t, *profile.Modify.Alters, 1)
	alt := (*profile.Modify.Alters)[0]
	assert.Len(t, *alt.Adds, 3)
	assert.Len(t, *alt.Removes, 1)
}

func TestPolicyToOSCAL_Errors(t *testing.T) {
	tests := []struct {
		name    string
		policy  func() gemara.Policy
		opts    []GenerateOption
		wantErr string
	}{
		{
			name: "no imports",
			policy: func() gemara.Policy {
				p := minimalPolicy(gemara.CatalogImport{})
				p.Imports = gemara.Imports{}
				return p
			},
			wantErr: "policy MIN-POLICY imports no policies, catalogs, or guidance",
		},
		{
			name: "reference without url or override",
			policy: func() gemara.Policy {
				p := minimalPolicy(gemara.CatalogImport{})
				p.Metadata.MappingReferences[0].Url = ""
				return p
			},
			wantErr: `no href for reference-id "CAT"`,
		},
		{
			name: "reference missing from mapping references",
			policy: func() gemara.Policy {
				p := minimalPolicy(gemara.CatalogImport{})
				p.Imports.Guidance = []gemara.GuidanceImport{{ReferenceId: "UNKNOWN"}}
				return p
			},
			wantErr: `no href for reference-id "UNKNOWN"`,
		},
		{
			name: "constraint on an excluded control",
			policy: func() gemara.Policy {
				return minimalPolicy(gemara.CatalogImport{
					Exclusions:  []string{"CTL.01"},
					Constraints: []gemara.Constraint{{Id: "C1", TargetId: "CTL.01", Text: "x"}},
				})
			},
			wantErr: "constraint C1 targets CTL.01, which is excluded",
		},
		{
			name: "constraint on a removed requirement",
			policy: func() gemara.Policy {
				return minimalPolicy(gemara.CatalogImport{
					Constraints: []gemara.Constraint{{Id: "C1", TargetId: "REQ.01", Text: "x"}},
					AssessmentRequirementModifications: []gemara.AssessmentRequirementModifier{
						{Id: "M1", TargetId: "REQ.01", ModificationType: gemara.ModRemove, ModificationRationale: "r"},
					},
				})
			},
			wantErr: "constraint C1 targets REQ.01, which is excluded",
		},
		{
			name: "modification on an excluded requirement",
			policy: func() gemara.Policy {
				return minimalPolicy(gemara.CatalogImport{
					Exclusions: []string{"REQ.01"},
					AssessmentRequirementModifications: []gemara.AssessmentRequirementModifier{
						{Id: "M1", TargetId: "REQ.01", ModificationType: gemara.ModModify, ModificationRationale: "r", Text: "x"},
					},
				})
			},
			wantErr: "catalog import CAT: modification M1 targets REQ.01, which is excluded",
		},
		{
			name: "unknown modification type",
			policy: func() gemara.Policy {
				return minimalPolicy(gemara.CatalogImport{
					AssessmentRequirementModifications: []gemara.AssessmentRequirementModifier{
						{Id: "M1", TargetId: "REQ.01", ModificationRationale: "r", Text: "x"},
					},
				})
			},
			wantErr: "modification M1: unknown modification type",
		},
		{
			name: "guidance constraint on an excluded guideline matches after normalizing",
			policy: func() gemara.Policy {
				p := minimalPolicy(gemara.CatalogImport{})
				p.Imports.Guidance = []gemara.GuidanceImport{{
					ReferenceId: "CAT",
					Exclusions:  []string{"GL-01(1)"},
					Constraints: []gemara.Constraint{{Id: "C1", TargetId: "gl-01.1", Text: "x"}},
				}}
				return p
			},
			wantErr: "guidance import CAT: constraint C1 targets gl-01.1, which is excluded",
		},
		{
			name: "conflicting mapping references",
			policy: func() gemara.Policy {
				p := minimalPolicy(gemara.CatalogImport{})
				p.Metadata.MappingReferences = append(p.Metadata.MappingReferences,
					gemara.MappingReference{Id: "CAT", Title: "Other", Version: "1.0.0", Url: "other.json"})
				return p
			},
			opts:    []GenerateOption{WithOSCALImports(map[string]string{"CAT": "catalog.json"})},
			wantErr: "mapping reference CAT is duplicated with a different title or url",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := PolicyToOSCAL(tt.policy(), tt.opts...)
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestPolicyToOSCAL_UnknownModTypeIsWrapped(t *testing.T) {
	policy := minimalPolicy(gemara.CatalogImport{
		AssessmentRequirementModifications: []gemara.AssessmentRequirementModifier{
			{Id: "M1", TargetId: "REQ.01", ModificationRationale: "r"},
		},
	})
	_, err := PolicyToOSCAL(policy)
	assert.ErrorIs(t, err, errUnknownModType)
}

func TestPolicyToOSCAL_Hrefs(t *testing.T) {
	t.Run("mapping reference url is the default", func(t *testing.T) {
		profile, err := PolicyToOSCAL(minimalPolicy(gemara.CatalogImport{}))
		require.NoError(t, err)
		assert.Equal(t, "catalog.json", profile.Imports[0].Href)
		assert.Nil(t, profile.Imports[0].ExcludeControls)
		assert.Nil(t, profile.Modify)
		assert.Nil(t, profile.Metadata.Props)
	})

	t.Run("WithOSCALImports takes precedence", func(t *testing.T) {
		profile, err := PolicyToOSCAL(minimalPolicy(gemara.CatalogImport{}),
			WithOSCALImports(map[string]string{"CAT": "converted/catalog.json"}))
		require.NoError(t, err)
		assert.Equal(t, "converted/catalog.json", profile.Imports[0].Href)
	})

	t.Run("an empty override falls back to the url", func(t *testing.T) {
		profile, err := PolicyToOSCAL(minimalPolicy(gemara.CatalogImport{}),
			WithOSCALImports(map[string]string{"CAT": ""}))
		require.NoError(t, err)
		assert.Equal(t, "catalog.json", profile.Imports[0].Href)
	})

	t.Run("exclusions are sorted and deduplicated", func(t *testing.T) {
		profile, err := PolicyToOSCAL(minimalPolicy(gemara.CatalogImport{
			Exclusions: []string{"CTL.02", "CTL.01"},
			AssessmentRequirementModifications: []gemara.AssessmentRequirementModifier{
				{Id: "M1", TargetId: "CTL.02", ModificationType: gemara.ModRemove, ModificationRationale: "r"},
			},
		}))
		require.NoError(t, err)
		assert.Equal(t, []string{"CTL.01", "CTL.02"}, excludedIds(profile.Imports[0]))
	})
}

func TestPolicyToOSCAL_Deterministic(t *testing.T) {
	policy := loadPolicyFixture(t)

	first, err := PolicyToOSCAL(policy, WithOSCALImports(fixtureImports))
	require.NoError(t, err)
	second, err := PolicyToOSCAL(policy, WithOSCALImports(fixtureImports))
	require.NoError(t, err)

	// last-modified is the conversion time; everything else must match.
	first.Metadata.LastModified = time.Time{}
	second.Metadata.LastModified = time.Time{}
	assert.Equal(t, first, second)

	bumped, err := PolicyToOSCAL(policy, WithOSCALImports(fixtureImports), WithVersion("9.9.9"))
	require.NoError(t, err)
	assert.NotEqual(t, first.UUID, bumped.UUID)
	assert.Equal(t, "9.9.9", bumped.Metadata.Version)
	assert.Equal(t, *first.Metadata.Parties, *bumped.Metadata.Parties, "party UUIDs do not depend on the version")
}

func TestPolicyToOSCAL_DefaultVersion(t *testing.T) {
	policy := minimalPolicy(gemara.CatalogImport{})
	policy.Metadata.Version = ""

	profile, err := PolicyToOSCAL(policy)
	require.NoError(t, err)
	assert.Equal(t, oscalUtils.DefaultOSCALVersion, profile.Metadata.Version)

	again, err := PolicyToOSCAL(policy, WithVersion(oscalUtils.DefaultOSCALVersion))
	require.NoError(t, err)
	assert.Equal(t, profile.UUID, again.UUID)
}

func TestPolicyToOSCAL_ContactParties(t *testing.T) {
	email := gemara.Email("owner@example.org")
	policy := minimalPolicy(gemara.CatalogImport{})
	policy.Contacts = gemara.RACI{
		Responsible: []gemara.Contact{{Name: "Owner", Email: &email}, {Name: ""}},
		Accountable: []gemara.Contact{{Name: "Owner", Email: &email}},
	}

	profile, err := PolicyToOSCAL(policy)
	require.NoError(t, err)
	require.NoError(t, oscalUtils.Validate(oscal.OscalModels{Profile: &profile}))

	var contact *oscal.Party
	for _, p := range *profile.Metadata.Parties {
		if p.Name == "Owner" {
			contact = &p
		}
	}
	require.NotNil(t, contact)
	assert.Equal(t, "person", contact.Type)
	assert.Equal(t, []string{"owner@example.org"}, *contact.EmailAddresses)

	// Both roles point at the same party, and the nameless contact is skipped.
	roles := make(map[string][]string)
	for _, rp := range *profile.Metadata.ResponsibleParties {
		roles[rp.RoleId] = rp.PartyUuids
	}
	assert.Equal(t, []string{contact.UUID}, roles["responsible"])
	assert.Equal(t, []string{contact.UUID}, roles["accountable"])
	assert.NotContains(t, roles, "consulted")

	// The same contact in another policy gets the same party UUID.
	other := minimalPolicy(gemara.CatalogImport{})
	other.Metadata.Id = "OTHER"
	other.Contacts = gemara.RACI{Responsible: []gemara.Contact{{Name: "Owner", Email: &email}}}
	otherProfile, err := PolicyToOSCAL(other)
	require.NoError(t, err)
	found := false
	for _, p := range *otherProfile.Metadata.Parties {
		if p.UUID == contact.UUID {
			found = true
		}
	}
	assert.True(t, found)
}

func TestPolicyConverter(t *testing.T) {
	policy := loadPolicyFixture(t)

	direct, err := PolicyToOSCAL(policy, WithOSCALImports(fixtureImports))
	require.NoError(t, err)
	wrapped, err := Policy(policy).ToOSCAL(WithOSCALImports(fixtureImports))
	require.NoError(t, err)

	direct.Metadata.LastModified = time.Time{}
	wrapped.Metadata.LastModified = time.Time{}
	assert.Equal(t, direct, wrapped)
}
