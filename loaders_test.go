// SPDX-License-Identifier: Apache-2.0

package gemara

// This file contains table-driven tests for loader functions:
// - PolicyDocument.LoadFile
// - GuidanceCatalog.LoadFile and LoadFiles
// - Catalog.LoadFile, LoadFiles, and LoadNestedCatalog
//
// Test data is pulled from ./test-data/

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gemaraproj/go-gemara/fetcher"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var fileFetcher = &fetcher.File{}

func TestLoad_LocalPaths(t *testing.T) {
	data, err := os.ReadFile("test-data/good-ccc.yaml")
	require.NoError(t, err)
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.Mkdir("dir#1", 0700))

	paths := []struct{ name, path string }{
		{"relative hash", "catalog#draft.yaml"},
		{"relative percent", "catalog%draft.yaml"},
		{"hash in directory", filepath.Join("dir#1", "catalog.yaml")},
		{"absolute hash", filepath.ToSlash(filepath.Join(dir, "absolute#draft.yaml"))},
		{"absolute percent", filepath.ToSlash(filepath.Join(dir, "absolute%draft.yaml"))},
	}
	for _, tt := range paths {
		require.NoError(t, os.WriteFile(tt.path, data, 0600))
	}
	for name, f := range map[string]Fetcher{"File": fileFetcher, "URI": &fetcher.URI{}} {
		for _, tt := range paths {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				catalog, err := Load[ControlCatalog](t.Context(), f, tt.path)
				require.NoError(t, err)
				assert.Equal(t, "FINOS-CCC", catalog.Metadata.Id)
			})
		}
	}
}

func TestLoad_FileURI(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "catalog#1.json"), []byte(`{"title":"example"}`), 0600))

	catalog, err := Load[ControlCatalog](t.Context(), &fetcher.URI{BasePath: dir}, "file://catalog%231.json")
	require.NoError(t, err)
	assert.Equal(t, "example", catalog.Title)
}

// ============================================================================
// Policy Tests
// ============================================================================

func TestLoad_Policy(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{
			name:    "File not found",
			source:  "bad-path.yaml",
			wantErr: true,
		},
		{
			name:    "Bad YAML",
			source:  "test-data/bad.yaml",
			wantErr: true,
		},
		{
			name:    "Unsupported file extension",
			source:  "test-data/unsupported.txt",
			wantErr: true,
		},
		{
			name:    "Good YAML — Policy Document",
			source:  "test-data/good-policy.yaml",
			wantErr: false,
		},
		{
			name:    "Good YAML — Security Policy",
			source:  "test-data/good-security-policy.yml",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Load[Policy](context.Background(), fileFetcher, tt.source)
			if tt.wantErr {
				assert.Error(t, err, "expected error but got none")
			} else {
				require.NoError(t, err, "unexpected error loading file")
				assert.NotEmpty(t, p.Metadata.Id, "Policy document ID should not be empty")
				assert.NotEmpty(t, p.Metadata.Version, "Policy document version should not be empty")
			}
		})
	}
}

func TestLoad_Policy_HTTP(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	f := &fetcher.HTTP{Client: srv.Client()}

	_, err := Load[Policy](context.Background(), f, srv.URL+"/nonexistent.yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to fetch URL; response status: 404 Not Found")
}

func TestLoad_URLWithQueryParams(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "test-data/good-policy.yaml")
	}))
	defer srv.Close()
	f := &fetcher.HTTP{Client: srv.Client()}

	p, err := Load[Policy](context.Background(), f, srv.URL+"/policy.yaml?token=abc&ref=main")
	require.NoError(t, err)
	assert.NotEmpty(t, p.Metadata.Id)
}

func TestLoad_URLWithFragment(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "test-data/good-policy.yaml")
	}))
	defer srv.Close()
	f := &fetcher.HTTP{Client: srv.Client()}

	p, err := Load[Policy](context.Background(), f, srv.URL+"/policy.yaml#section")
	require.NoError(t, err)
	assert.NotEmpty(t, p.Metadata.Id)
}

// ============================================================================
// GuidanceCatalog Tests
// ============================================================================

func TestLoad_GuidanceCatalog(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{
			name:    "Bad YAML",
			source:  "test-data/bad.yaml",
			wantErr: true,
		},
		{
			name:    "Unsupported file extension",
			source:  "test-data/unsupported.txt",
			wantErr: true,
		},
		{
			name:    "Good YAML — AIGF",
			source:  "test-data/good-aigf.yaml",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g, err := Load[GuidanceCatalog](context.Background(), fileFetcher, tt.source)
			if tt.wantErr {
				assert.Error(t, err, "expected error but got none")
			} else {
				require.NoError(t, err, "unexpected error loading file")
				assert.NotEmpty(t, g.Metadata.Id, "Guidance document ID should not be empty")
				assert.NotEmpty(t, g.Title, "Guidance document title should not be empty")
				assert.NotEmpty(t, g.Groups, "Guidance document should have at least one family")
				assert.NotEmpty(t, g.Guidelines, "Guidance document should have at least one guideline")
			}
		})
	}
}

func TestGuidanceCatalog_LoadFiles_AppendsData(t *testing.T) {
	singleDoc, err := Load[GuidanceCatalog](context.Background(), fileFetcher, "test-data/good-aigf.yaml")
	require.NoError(t, err)
	require.Greater(t, len(singleDoc.Groups), 0, "expected at least one family")
	require.Greater(t, len(singleDoc.Guidelines), 0, "expected at least one guideline")

	multiDoc := &GuidanceCatalog{}
	err = multiDoc.LoadFiles(context.Background(), fileFetcher, []string{
		"test-data/good-aigf.yaml",
		"test-data/good-aigf.yaml",
	})
	require.NoError(t, err)

	assert.Equal(t, singleDoc.Metadata, multiDoc.Metadata,
		"first document's metadata should be preserved")
	assert.Equal(t, singleDoc.Title, multiDoc.Title,
		"first document's title should be preserved")
	assert.Equal(t, singleDoc.GuidanceType, multiDoc.GuidanceType,
		"first document's type should be preserved")
	assert.Equal(t, singleDoc.FrontMatter, multiDoc.FrontMatter,
		"first document's front matter should be preserved")
	assert.Equal(t, len(singleDoc.Groups)*2, len(multiDoc.Groups),
		"families should be appended across multiple files")
	assert.Equal(t, len(singleDoc.Guidelines)*2, len(multiDoc.Guidelines),
		"guidelines should be appended across multiple files")
}

func TestGuidanceCatalog_LoadFiles_TopLevelFields(t *testing.T) {
	g := &GuidanceCatalog{}
	err := g.LoadFiles(context.Background(), fileFetcher, []string{
		"test-data/good-guidance-catalog-extends-imports.yaml",
		"test-data/fragment-guidance-catalog.yaml",
		"test-data/good-guidance-catalog-extends-imports.yaml",
	})
	require.NoError(t, err)
	assert.Equal(t, "Extending Guidance Catalog", g.Title,
		"first file's title should be preserved")
	assert.Equal(t, "Example front matter.", g.FrontMatter,
		"first file's front matter should be preserved")
	require.Len(t, g.Extends, 2, "extends should be appended across files")
	assert.Equal(t, "FINOS-AIR", g.Extends[0].ReferenceId)
	require.Len(t, g.Imports, 2, "imports should be appended across files")
	assert.Equal(t, "AIR-DET-011", g.Imports[0].Entries[0].ReferenceId)
	assert.Len(t, g.Exemptions, 2, "exemptions should be appended across files")
	assert.Len(t, g.Guidelines, 3, "guidelines should be appended from every source")
}

func TestGuidanceCatalog_LoadFiles_SeededReceiver(t *testing.T) {
	g := &GuidanceCatalog{Title: "Seeded Guidance", Metadata: Metadata{Id: "EXAMPLE-GUIDE"}}
	err := g.LoadFiles(context.Background(), fileFetcher, []string{
		"test-data/fragment-guidance-catalog.yaml",
		"test-data/good-guidance-catalog-extends-imports.yaml",
	})
	require.NoError(t, err)
	assert.Equal(t, "Seeded Guidance", g.Title, "the receiver's identity should be kept")
	assert.Empty(t, g.FrontMatter, "a source with the same id should not overwrite the receiver")
	assert.Len(t, g.Guidelines, 2, "guidelines should be appended from every source")
}

func TestGuidanceCatalog_LoadFiles_DifferentIdentity(t *testing.T) {
	g := &GuidanceCatalog{}
	err := g.LoadFiles(context.Background(), fileFetcher, []string{
		"test-data/good-guidance-catalog-extends-imports.yaml",
		"test-data/good-aigf.yaml",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `metadata.id "FINOS-AIR"`)
	assert.Contains(t, err.Error(), `"EXAMPLE-GUIDE"`)
}

func TestLoad_GuidanceCatalog_HTTP(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	f := &fetcher.HTTP{Client: srv.Client()}

	_, err := Load[GuidanceCatalog](context.Background(), f, srv.URL+"/nonexistent.yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to fetch URL; response status: 404 Not Found")
}

// ============================================================================
// ControlCatalog Tests
// ============================================================================

func TestLoad_ControlCatalog(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{
			name:    "File not found",
			source:  "bad-path.yaml",
			wantErr: true,
		},
		{
			name:    "Bad YAML",
			source:  "test-data/bad.yaml",
			wantErr: true,
		},
		{
			name:    "Unsupported file extension",
			source:  "test-data/unsupported.txt",
			wantErr: true,
		},
		{
			name:    "Good YAML — CCC",
			source:  "test-data/good-ccc.yaml",
			wantErr: false,
		},
		{
			name:    "Good YAML — OSPS",
			source:  "test-data/good-osps.yml",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load[ControlCatalog](context.Background(), fileFetcher, tt.source)
			if tt.wantErr {
				assert.Error(t, err, "expected error but got none")
			} else {
				require.NoError(t, err, "unexpected error loading file")
				assert.NotEmpty(t, c.Groups, "catalog should have at least one family")
				assert.NotEmpty(t, c.Controls, "catalog should have at least one control")
				if len(c.Groups) > 0 {
					assert.NotEmpty(t, c.Groups[0].Title, "family title should not be empty")
					assert.NotEmpty(t, c.Groups[0].Description, "family description should not be empty")
				}
			}
		})
	}
}

func TestControlCatalog_LoadFiles_NilImports(t *testing.T) {
	c := &ControlCatalog{}
	err := c.LoadFiles(context.Background(), fileFetcher, []string{
		"test-data/good-ccc.yaml",
		"test-data/fragment-control-catalog.yaml",
	})
	require.NoError(t, err)
	assert.Nil(t, c.Imports, "imports should remain nil when no source files contain imports")
	assert.NotEmpty(t, c.Controls, "controls should be appended from both files")
}

func TestControlCatalog_LoadFiles_TopLevelFields(t *testing.T) {
	c := &ControlCatalog{}
	err := c.LoadFiles(context.Background(), fileFetcher, []string{
		"test-data/good-control-catalog-extends-imports.yaml",
		"test-data/fragment-control-catalog.yaml",
		"test-data/good-control-catalog-extends-imports.yaml",
	})
	require.NoError(t, err)
	assert.Equal(t, "Extending Control Catalog", c.Title,
		"first file's title should be preserved")
	assert.Equal(t, "EXAMPLE-EXT", c.Metadata.Id,
		"first file's metadata should be preserved")
	require.Len(t, c.Extends, 2, "extends should be appended across files")
	assert.Equal(t, "FINOS-CCC", c.Extends[0].ReferenceId)
	require.Len(t, c.Imports, 2, "imports should be appended across files")
	assert.Equal(t, "CCC.Core.CTL42", c.Imports[0].Entries[0].ReferenceId)
	assert.Len(t, c.Controls, 3, "controls should be appended from every source")
}

func TestControlCatalog_LoadFiles_SeededReceiver(t *testing.T) {
	c := &ControlCatalog{Title: "Seeded Catalog", Metadata: Metadata{Id: "EXAMPLE-EXT"}}
	err := c.LoadFiles(context.Background(), fileFetcher, []string{
		"test-data/fragment-control-catalog.yaml",
		"test-data/good-control-catalog-extends-imports.yaml",
	})
	require.NoError(t, err)
	assert.Equal(t, "Seeded Catalog", c.Title, "the receiver's identity should be kept")
	assert.Empty(t, c.Metadata.Description, "a source with the same id should not overwrite the receiver")
	assert.Len(t, c.Controls, 2, "controls should be appended from every source")
}

func TestControlCatalog_LoadFiles_DifferentIdentity(t *testing.T) {
	tests := []struct {
		name    string
		sources []string
	}{
		{
			name:    "later source has another id",
			sources: []string{"test-data/good-control-catalog-extends-imports.yaml", "test-data/good-ccc.yaml"},
		},
		{
			name:    "first source has no id",
			sources: []string{"test-data/fragment-control-catalog.yaml", "test-data/good-ccc.yaml"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &ControlCatalog{}
			err := c.LoadFiles(context.Background(), fileFetcher, tt.sources)
			require.Error(t, err)
			assert.Contains(t, err.Error(), `metadata.id "FINOS-CCC"`)
		})
	}
}

func TestControlCatalog_LoadFiles(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{
			name:    "File not found",
			source:  "bad-path.yaml",
			wantErr: true,
		},
		{
			name:    "Bad YAML",
			source:  "test-data/bad.yaml",
			wantErr: true,
		},
		{
			name:    "Good YAML — CCC",
			source:  "test-data/good-ccc.yaml",
			wantErr: false,
		},
		{
			name:    "Good YAML — OSPS",
			source:  "test-data/good-osps.yml",
			wantErr: false,
		},
		{
			name:    "Unsupported file extension",
			source:  "test-data/unsupported.txt",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &ControlCatalog{}
			err := c.LoadFiles(context.Background(), fileFetcher, []string{tt.source})
			if tt.wantErr {
				assert.Error(t, err, "expected error but got none")
			} else {
				require.NoError(t, err, "unexpected error loading files")
				assert.NotEmpty(t, c.Groups, "catalog should have at least one family")
				assert.NotEmpty(t, c.Controls, "catalog should have at least one control")
			}
		})
	}
}

func TestControlCatalog_LoadNestedCatalog(t *testing.T) {
	t.Run("Empty field name", func(t *testing.T) {
		c := &ControlCatalog{}
		err := c.LoadNestedCatalog(context.Background(), fileFetcher, "test-data/nested-good-ccc.yaml", "")
		assert.Error(t, err, "empty fieldName should return error")
	})

	tests := []struct {
		name      string
		source    string
		fieldName string
		wantErr   bool
	}{
		{
			name:      "File not found",
			source:    "wonky-file-name.yaml",
			fieldName: "catalog",
			wantErr:   true,
		},
		{
			name:      "Bad YAML",
			source:    "test-data/bad.yaml",
			fieldName: "catalog",
			wantErr:   true,
		},
		{
			name:      "Field not in non-nested file",
			source:    "test-data/good-policy.yaml",
			fieldName: "catalog",
			wantErr:   true,
		},
		{
			name:      "Empty nested catalog",
			source:    "test-data/nested-empty.yaml",
			fieldName: "catalog",
			wantErr:   true,
		},
		{
			name:      "Nested field name present",
			source:    "test-data/nested-good-ccc.yaml",
			fieldName: "catalog",
			wantErr:   false,
		},
		{
			name:      "Nested field name not in file",
			source:    "test-data/nested-good-ccc.yaml",
			fieldName: "doesnt-exist",
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &ControlCatalog{}
			err := c.LoadNestedCatalog(context.Background(), fileFetcher, tt.source, tt.fieldName)
			if tt.wantErr {
				assert.Error(t, err, "expected error but got none")
			} else {
				require.NoError(t, err, "unexpected error loading nested catalog")
				assert.Equal(t, "FINOS Cloud Control Catalog", c.Title,
					"catalog title should match expected value")
				assert.NotEmpty(t, c.Groups,
					"catalog should have at least one family")
				assert.NotEmpty(t, c.Controls,
					"catalog should have at least one control")
				if len(c.Groups) > 0 {
					assert.NotEmpty(t, c.Groups[0].Title,
						"family title should not be empty")
					assert.NotEmpty(t, c.Groups[0].Description,
						"family description should not be empty")
				}
			}
		})
	}
}

// ============================================================================
// Decode Tests
// ============================================================================

func TestDecode_YAML(t *testing.T) {
	data := []byte(`
metadata:
  type: ControlCatalog
  id: test-catalog
controls:
  - id: TEST-01
    title: Test Control
`)

	catalog, err := Decode[ControlCatalog](data)
	require.NoError(t, err)
	assert.Equal(t, ControlCatalogArtifact, catalog.Metadata.Type)
	assert.Equal(t, "test-catalog", catalog.Metadata.Id)
	require.Len(t, catalog.Controls, 1)
	assert.Equal(t, "TEST-01", catalog.Controls[0].Id)
}

func TestDecode_JSON(t *testing.T) {
	data := []byte(`{"metadata":{"type":"ControlCatalog","id":"test-catalog"},` +
		`"controls":[{"id":"TEST-01","title":"Test Control"}]}`)

	catalog, err := Decode[ControlCatalog](data)
	require.NoError(t, err)
	assert.Equal(t, ControlCatalogArtifact, catalog.Metadata.Type)
	assert.Equal(t, "test-catalog", catalog.Metadata.Id)
	require.Len(t, catalog.Controls, 1)
	assert.Equal(t, "TEST-01", catalog.Controls[0].Id)
}

// Artifacts produced against a newer schema carry keys this version does not
// know about. Decoding must drop them rather than fail.
func TestDecode_IgnoresUnknownKeys(t *testing.T) {
	data := []byte(`
future-top-level-key: dropped
metadata:
  type: ControlCatalog
  id: test-catalog
  future-metadata-key: dropped
controls:
  - id: TEST-01
    title: Test Control
    future-control-key: dropped
`)

	catalog, err := Decode[ControlCatalog](data)
	require.NoError(t, err)
	assert.Equal(t, "test-catalog", catalog.Metadata.Id)
	require.Len(t, catalog.Controls, 1)
	assert.Equal(t, "TEST-01", catalog.Controls[0].Id)
}

// Decode goes through the same codec as Load, so the older-schema key
// aliases (families -> groups) apply to in-memory bytes too.
func TestDecode_AppliesSchemaAliases(t *testing.T) {
	data := []byte(`
metadata:
  type: ControlCatalog
  id: test-catalog
families:
  - id: FAM-01
    title: Legacy Family
`)

	catalog, err := Decode[ControlCatalog](data)
	require.NoError(t, err)
	require.Len(t, catalog.Groups, 1)
	assert.Equal(t, "FAM-01", catalog.Groups[0].Id)
}

func TestDecode_GuidanceCatalog(t *testing.T) {
	data := []byte(`
metadata:
  type: GuidanceCatalog
  id: test-guidance
guidelines:
  - id: GL-01
    title: Test Guideline
`)

	guidance, err := Decode[GuidanceCatalog](data)
	require.NoError(t, err)
	assert.Equal(t, "test-guidance", guidance.Metadata.Id)
	require.Len(t, guidance.Guidelines, 1)
	assert.Equal(t, "GL-01", guidance.Guidelines[0].Id)
}

func TestDecode_InvalidYAML(t *testing.T) {
	_, err := Decode[ControlCatalog]([]byte(":\n  bad yaml {{{\n"))
	assert.Error(t, err)
}
