// SPDX-License-Identifier: Apache-2.0

package gemaraconv

import (
	"context"

	oscal "github.com/defenseunicorns/go-oscal/src/types/oscal-1-1-3"
	oscal12 "github.com/defenseunicorns/go-oscal/src/types/oscal-1-2-2"
	"github.com/gemaraproj/go-gemara"
)

// EvaluationLogConverter define a converter object for converting EvaluationLog.
type EvaluationLogConverter struct {
	log gemara.EvaluationLog
}

// EvaluationLog creates a new EvaluationLogConverter struct.
func EvaluationLog(log gemara.EvaluationLog) *EvaluationLogConverter {
	return &EvaluationLogConverter{log: log}
}

// ToSARIF converts the EvaluationLog to SARIF format.
func (c *EvaluationLogConverter) ToSARIF(opts ...EvalOption) ([]byte, error) {
	return ToSARIF(c.log, opts...)
}

// ToOSCALAssessmentResults converts the EvaluationLog to an OSCAL Assessment Results document.
func (c *EvaluationLogConverter) ToOSCALAssessmentResults(opts ...EvalOption) (oscal.AssessmentResults, error) {
	return EvaluationLogToOSCALAssessmentResults(c.log, opts...)
}

// ControlCatalogConverter defines a converter for converting ControlCatalog.
type ControlCatalogConverter struct {
	catalog gemara.ControlCatalog
}

// ControlCatalog creates a new ControlCatalogConverter struct.
func ControlCatalog(catalog gemara.ControlCatalog) *ControlCatalogConverter {
	return &ControlCatalogConverter{catalog: catalog}
}

// ToOSCAL converts the ControlCatalog to OSCAL format.
func (c *ControlCatalogConverter) ToOSCAL(opts ...GenerateOption) (oscal.Catalog, error) {
	return CatalogToOSCAL(c.catalog, opts...)
}

// ToMarkdown converts the ControlCatalog to Markdown format.
func (c *ControlCatalogConverter) ToMarkdown(ctx context.Context, opts ...MarkdownOption) ([]byte, error) {
	return CatalogToMarkdown(ctx, c.catalog, opts...)
}

// GuidanceCatalogConverter defines a converter for converting GuidanceCatalog.
type GuidanceCatalogConverter struct {
	guidance gemara.GuidanceCatalog
}

// GuidanceCatalog creates a new GuidanceCatalogConverter struct.
func GuidanceCatalog(guidance gemara.GuidanceCatalog) *GuidanceCatalogConverter {
	return &GuidanceCatalogConverter{guidance: guidance}
}

// ToOSCAL converts the GuidanceCatalog to an OSCAL Catalog and Profile.
func (c *GuidanceCatalogConverter) ToOSCAL(guidanceDocHref string, opts ...GenerateOption) (oscal.Catalog, oscal.Profile, error) {
	return GuidanceToOSCAL(c.guidance, guidanceDocHref, opts...)
}

// ToMarkdown converts the GuidanceCatalog to Markdown format.
func (c *GuidanceCatalogConverter) ToMarkdown(ctx context.Context, opts ...MarkdownOption) ([]byte, error) {
	return GuidanceToMarkdown(ctx, c.guidance, opts...)
}

// MappingDocumentConverter defines a converter for converting MappingDocument.
type MappingDocumentConverter struct {
	mapping gemara.MappingDocument
}

// MappingDocument creates a new MappingDocumentConverter struct.
func MappingDocument(doc gemara.MappingDocument) *MappingDocumentConverter {
	return &MappingDocumentConverter{mapping: doc}
}

// ToOSCAL converts the MappingDocument to an OSCAL MappingCollection.
func (c *MappingDocumentConverter) ToOSCAL(opts ...MappingOption) (oscal12.MappingCollection, error) {
	return MappingDocumentToOSCAL(c.mapping, opts...)
}
