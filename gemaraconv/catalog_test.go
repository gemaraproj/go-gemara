package gemaraconv

import (
	"testing"

	oscalTypes "github.com/defenseunicorns/go-oscal/src/types/oscal-1-1-3"
	"github.com/gemaraproj/go-gemara"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	oscalUtils "github.com/gemaraproj/go-gemara/internal/oscal"
)

var testCases = []struct {
	name          string
	catalog       gemara.ControlCatalog
	controlHREF   string
	wantErr       bool
	expectedTitle string
}{
	{
		name: "Valid catalog with single control family",
		catalog: gemara.ControlCatalog{
			Metadata: gemara.Metadata{
				Id:      "test-catalog",
				Version: "devel",
			},
			Title: "Test Catalog",
			Groups: []gemara.Group{
				{
					Id:          "AC",
					Title:       "access-control",
					Description: "Controls for access management",
				},
			},
			Controls: []gemara.Control{
				{
					Id:    "AC-01",
					Group: "AC",
					Title: "Access Control Policy",
					AssessmentRequirements: []gemara.AssessmentRequirement{
						{
							Id:   "AC-01.1",
							Text: "Develop and document access control policy",
						},
					},
				},
			},
		},
		controlHREF:   "https://baseline.openssf.org/versions/%s#%s",
		wantErr:       false,
		expectedTitle: "Test Catalog",
	},
	{
		name: "Valid catalog with multiple control families",
		catalog: gemara.ControlCatalog{
			Metadata: gemara.Metadata{
				Id:      "test-catalog-multi",
				Version: "devel",
			},
			Title: "Test Catalog Multiple",
			Groups: []gemara.Group{
				{
					Id:          "AC",
					Title:       "access-control",
					Description: "Controls for access management",
				},
				{
					Id:          "BR",
					Title:       "business-requirements",
					Description: "Controls for business requirements",
				},
			},
			Controls: []gemara.Control{
				{
					Id:    "AC-01",
					Group: "AC",
					Title: "Access Control Policy",
					AssessmentRequirements: []gemara.AssessmentRequirement{
						{
							Id:   "AC-01.1",
							Text: "Develop and document access control policy",
						},
					},
				},
				{
					Id:    "BR-01",
					Group: "BR",
					Title: "Business Requirements Policy",
					AssessmentRequirements: []gemara.AssessmentRequirement{
						{
							Id:   "BR-01.1",
							Text: "Define business requirements",
						},
					},
				},
			},
		},
		controlHREF:   "https://baseline.openssf.org/versions/%s#%s",
		wantErr:       false,
		expectedTitle: "Test Catalog Multiple",
	},
}

func TestFromCatalog(t *testing.T) {
	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			oscalCatalog, err := CatalogToOSCAL(tt.catalog, WithControlHref(tt.controlHREF))

			if (err == nil) == tt.wantErr {
				t.Errorf("ToOSCAL() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if tt.wantErr {
				return
			}

			// Wrap oscal catalog
			// Create the proper OSCAL document structure
			oscalDocument := oscalTypes.OscalModels{
				Catalog: &oscalCatalog,
			}

			// Create validation for the OSCAL catalog
			assert.NoError(t, oscalUtils.Validate(oscalDocument))

			// Compare each field
			assert.NotEmpty(t, oscalCatalog.UUID)
			assert.Equal(t, tt.expectedTitle, oscalCatalog.Metadata.Title)
			assert.Equal(t, tt.catalog.Metadata.Version, oscalCatalog.Metadata.Version)
			assert.Equal(t, len(tt.catalog.Groups), len(*oscalCatalog.Groups))

			// Compare each control family
			for i, family := range tt.catalog.Groups {
				groups := (*oscalCatalog.Groups)
				group := groups[i]
				assert.Equal(t, family.Id, group.ID)
				assert.Equal(t, family.Title, group.Title)
			}
		})
	}
}

func TestCatalogToOSCAL_MultilineTitles(t *testing.T) {
	catalog := gemara.ControlCatalog{
		Groups: []gemara.Group{
			{Id: "AC", Title: "  Access Control\n", Description: "Controls for access management"},
		},
		Controls: []gemara.Control{
			{Id: "AC-01", Group: "AC", Title: "  Access Control\nPolicy\n"},
			{Id: "AC-02", Group: "AC", Title: "Review\r\nAccess"},
		},
	}

	result, err := CatalogToOSCAL(catalog)
	require.NoError(t, err)
	require.NotNil(t, result.Groups)
	require.Len(t, *result.Groups, 1)
	group := (*result.Groups)[0]
	assert.Equal(t, "Access Control", group.Title)
	require.NotNil(t, group.Controls)
	require.Len(t, *group.Controls, 2)
	assert.Equal(t, "Access Control Policy", (*group.Controls)[0].Title)
	assert.Equal(t, "Review Access", (*group.Controls)[1].Title)
}
