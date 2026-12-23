// SPDX-License-Identifier: Apache-2.0

package gemaraconv

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/defenseunicorns/go-oscal/src/pkg/uuid"
	oscal12 "github.com/defenseunicorns/go-oscal/src/types/oscal-1-2-2"
	"github.com/gemaraproj/go-gemara"
	oscalUtils "github.com/gemaraproj/go-gemara/internal/oscal"
)

// Gemara MappingDocuments are designed to capture functional relationships
const matchingRationale = "functional"

// The artifacts a MappingDocument maps between are all catalogs: OSCAL's
// resource type names the kind of document, not the kind of entry in it.
const mappingResourceType = "catalog"

// Mapping provenance is always emitted as draft: Gemara has no field to
// record review/approval state, so claiming anything else would be a
// fabricated audit trail.
const mappingStatusDraft = "draft"

// Provenance method values, the only ones OSCAL allows. They are inferred
// from the MappingDocument author's EntityType unless overridden via
// WithHumanMethod/WithAutomationMethod/WithHybridMethod.
const (
	mappingMethodHuman      = "human"
	mappingMethodAutomation = "automation"
	mappingMethodHybrid     = "hybrid"
)

// inferMappingMethod derives the provenance method from the MappingDocument
// author's EntityType. Unset/unrecognized author types default to human,
// since that is the safe assumption absent evidence of automation.
func inferMappingMethod(authorType gemara.EntityType) string {
	switch authorType {
	case gemara.Software:
		return mappingMethodAutomation
	case gemara.SoftwareAssisted:
		return mappingMethodHybrid
	default:
		return mappingMethodHuman
	}
}

// gemaraToOSCALRelationship maps Gemara relationship types to the set-theory
// relationship tokens allowed by the OSCAL mapping model's "relationship" field.
// A no-match only becomes a map when it lists targets, which says the source
// was compared to them and is unrelated. Without targets it goes to the gap
// summary.
var gemaraToOSCALRelationship = map[gemara.RelationshipType]string{
	gemara.RelEquivalent: "equivalent-to",
	gemara.RelSubsumes:   "superset-of",
	gemara.RelRelatesTo:  "intersects-with",
	gemara.RelNoMatch:    "no-relationship",
}

// gemaraDirectionalRelationships have no set-theory equivalent in OSCAL. A map
// keeps their Gemara name as its relationship, with the map's ns set to the
// Gemara namespace: OSCAL's ns qualifies the relationship value, so other
// organizations can define relationships of their own.
var gemaraDirectionalRelationships = map[gemara.RelationshipType]bool{
	gemara.RelImplements:    true,
	gemara.RelImplementedBy: true,
	gemara.RelSupports:      true,
	gemara.RelSupportedBy:   true,
}

// gemaraRelationshipToOSCAL converts a Gemara relationship to an OSCAL mapping
// relationship token and the namespace that qualifies it. The namespace is
// empty for OSCAL's own relationships.
func gemaraRelationshipToOSCAL(rel gemara.RelationshipType) (relationship, ns string, err error) {
	if oscalRel, ok := gemaraToOSCALRelationship[rel]; ok {
		return oscalRel, "", nil
	}
	if gemaraDirectionalRelationships[rel] {
		return rel.String(), oscalUtils.GemaraNamespace, nil
	}
	return "", "", fmt.Errorf("relationship %q has no OSCAL mapping equivalent", rel.String())
}

// oscalItemType returns the OSCAL mapping item type for a Gemara entry type.
// OSCAL mapping items can only be controls or statements. go-gemara converts
// guidelines and assessment requirements to OSCAL controls, so they are
// mapped as controls too. The other entry types have no OSCAL equivalent.
func oscalItemType(t gemara.EntryType) (string, error) {
	switch t {
	case gemara.EntryTypeControl, gemara.EntryTypeAssessmentRequirement, gemara.EntryTypeGuideline:
		return "control", nil
	case gemara.EntryTypeStatement:
		return "statement", nil
	default:
		return "", fmt.Errorf("OSCAL mapping items can only be controls or statements, so %s entries can't be converted", t.String())
	}
}

// MappingDocumentToOSCAL converts a Gemara MappingDocument to an OSCAL MappingCollection.
func MappingDocumentToOSCAL(doc gemara.MappingDocument, opts ...MappingOption) (oscal12.MappingCollection, error) {
	options := defaultMappingOpts()
	for _, opt := range opts {
		opt(&options)
	}

	if len(doc.Mappings) == 0 {
		return oscal12.MappingCollection{}, fmt.Errorf("mapping document has no mappings")
	}

	// Every UUID is derived from the metadata id, so two documents without
	// one would get the same UUIDs.
	if doc.Metadata.Id == "" {
		return oscal12.MappingCollection{}, fmt.Errorf("mapping document: metadata id is required")
	}

	sourceRef, err := resolveMappingReference(doc.Metadata.MappingReferences, doc.SourceReference.ReferenceId)
	if err != nil {
		return oscal12.MappingCollection{}, fmt.Errorf("resolving source reference: %w", err)
	}

	targetRef, err := resolveMappingReference(doc.Metadata.MappingReferences, doc.TargetReference.ReferenceId)
	if err != nil {
		return oscal12.MappingCollection{}, fmt.Errorf("resolving target reference: %w", err)
	}

	sourceType, err := oscalItemType(doc.SourceReference.EntryType)
	if err != nil {
		return oscal12.MappingCollection{}, fmt.Errorf("source reference: %w", err)
	}

	targetType, err := oscalItemType(doc.TargetReference.EntryType)
	if err != nil {
		return oscal12.MappingCollection{}, fmt.Errorf("target reference: %w", err)
	}

	if options.reverseDoc != nil {
		if err := validateReverseDocument(doc, *options.reverseDoc); err != nil {
			return oscal12.MappingCollection{}, fmt.Errorf("reverse mapping document: %w", err)
		}
	}

	metadata := buildMappingMetadata(doc)
	maps, err := buildMappingMaps(doc, sourceType, targetType)
	if err != nil {
		return oscal12.MappingCollection{}, err
	}

	docId := url.PathEscape(doc.Metadata.Id)
	mappedSources, mappedTargets := mappedEntries(maps)
	sourceGaps := unmappedEntries(doc.Mappings, mappedSources)
	sourceGapSummary, err := buildGapSummary(sourceGaps, fmt.Sprintf("gemara:%s/source-gap-summary", docId))
	if err != nil {
		return oscal12.MappingCollection{}, err
	}

	var targetGaps []gemara.Mapping
	if options.reverseDoc != nil {
		targetGaps = unmappedEntries(options.reverseDoc.Mappings, mappedTargets)
	}
	targetGapSummary, err := buildGapSummary(targetGaps, fmt.Sprintf("gemara:%s/target-gap-summary", docId))
	if err != nil {
		return oscal12.MappingCollection{}, fmt.Errorf("reverse mapping document: %w", err)
	}

	mapping := oscal12.Mapping{
		UUID: uuid.NewUUIDWithSource(fmt.Sprintf("gemara:%s/mapping", docId)),
		// The resources point at their back-matter entries rather than at
		// the references' URLs: a URL is optional in Gemara, and it names a
		// Gemara document, not an OSCAL catalog.
		SourceResource: oscal12.MappingResourceReference{
			Href:    "#" + mappingResourceUUID(sourceRef.Id),
			Type:    mappingResourceType,
			Remarks: doc.SourceReference.Remarks,
		},
		TargetResource: oscal12.MappingResourceReference{
			Href:    "#" + mappingResourceUUID(targetRef.Id),
			Type:    mappingResourceType,
			Remarks: doc.TargetReference.Remarks,
		},
		Maps:              maps,
		MatchingRationale: matchingRationale,
		SourceGapSummary:  sourceGapSummary,
		TargetGapSummary:  targetGapSummary,
		Remarks:           gapRemarks(append(sourceGaps, targetGaps...)),
	}

	method := options.methodOverride
	if method == "" {
		method = inferMappingMethod(doc.Metadata.Author.Type)
	}

	provenance := oscal12.MappingProvenance{
		Method:             method,
		Status:             mappingStatusDraft,
		MatchingRationale:  matchingRationale,
		MappingDescription: mappingDescription(doc),
	}

	backMatter, err := buildMappingBackMatter(doc.Metadata.MappingReferences)
	if err != nil {
		return oscal12.MappingCollection{}, err
	}

	return oscal12.MappingCollection{
		UUID:       uuid.NewUUIDWithSource(fmt.Sprintf("gemara:%s/%s/mapping-collection", docId, url.PathEscape(metadata.Version))),
		Metadata:   metadata,
		Mappings:   mapping,
		Provenance: provenance,
		BackMatter: backMatter,
	}, nil
}

// mappingDescription is the provenance's mapping-description, which OSCAL
// requires. The document's remarks are prose about the mapping, and its
// metadata description, the summary of its purpose and scope, is used when
// there are none.
func mappingDescription(doc gemara.MappingDocument) string {
	if doc.Remarks != "" {
		return doc.Remarks
	}
	return doc.Metadata.Description
}

func resolveMappingReference(refs []gemara.MappingReference, refId string) (gemara.MappingReference, error) {
	// The back matter skips references without an id, so an empty one would
	// leave the resource href pointing at nothing.
	if refId == "" {
		return gemara.MappingReference{}, fmt.Errorf("reference id is empty")
	}
	for _, ref := range refs {
		if ref.Id == refId {
			return ref, nil
		}
	}
	return gemara.MappingReference{}, fmt.Errorf("mapping reference %q not found in metadata", refId)
}

func validateReverseDocument(forward, reverse gemara.MappingDocument) error {
	if forward.SourceReference.ReferenceId != reverse.TargetReference.ReferenceId {
		return fmt.Errorf("reverse target-reference %q does not match forward source-reference %q",
			reverse.TargetReference.ReferenceId, forward.SourceReference.ReferenceId)
	}
	if forward.TargetReference.ReferenceId != reverse.SourceReference.ReferenceId {
		return fmt.Errorf("reverse source-reference %q does not match forward target-reference %q",
			reverse.SourceReference.ReferenceId, forward.TargetReference.ReferenceId)
	}
	if forward.SourceReference.EntryType != reverse.TargetReference.EntryType {
		return fmt.Errorf("reverse target entry type %s does not match forward source entry type %s",
			reverse.TargetReference.EntryType, forward.SourceReference.EntryType)
	}
	if forward.TargetReference.EntryType != reverse.SourceReference.EntryType {
		return fmt.Errorf("reverse source entry type %s does not match forward target entry type %s",
			reverse.SourceReference.EntryType, forward.TargetReference.EntryType)
	}
	// Another version of an artifact can have other entries, so its gaps
	// aren't the gaps of this mapping.
	for _, refId := range []string{forward.SourceReference.ReferenceId, forward.TargetReference.ReferenceId} {
		forwardRef, err := resolveMappingReference(forward.Metadata.MappingReferences, refId)
		if err != nil {
			return err
		}
		reverseRef, err := resolveMappingReference(reverse.Metadata.MappingReferences, refId)
		if err != nil {
			return err
		}
		if forwardRef.Version != reverseRef.Version {
			return fmt.Errorf("reverse mapping reference %q has version %q, but the forward one has %q",
				refId, reverseRef.Version, forwardRef.Version)
		}
	}
	return nil
}

func buildMappingMetadata(doc gemara.MappingDocument) oscal12.Metadata {
	now := time.Now()
	published := oscalUtils.GetTime(string(doc.Metadata.Date))

	metadata := oscal12.Metadata{
		Title:        doc.Title,
		OscalVersion: oscal12.Version,
		Version:      defaultVersion(doc.Metadata.Version),
		Published:    published,
		LastModified: now,
	}

	if doc.Metadata.Author.Name != "" {
		authorRole := oscal12.Role{
			ID:          "author",
			Description: "Author and owner of the document",
			Title:       "Author",
		}
		author := oscal12.Party{
			UUID: uuid.NewUUIDWithSource(partyUUIDSource(doc.Metadata.Author)),
			Type: mapPartyType(doc.Metadata.Author.Type),
			Name: doc.Metadata.Author.Name,
		}
		responsibleParty := oscal12.ResponsibleParty{
			PartyUuids: []string{author.UUID},
			RoleId:     authorRole.ID,
		}
		metadata.Parties = &[]oscal12.Party{author}
		metadata.Roles = &[]oscal12.Role{authorRole}
		metadata.ResponsibleParties = &[]oscal12.ResponsibleParty{responsibleParty}
	}

	return metadata
}

func buildMappingMaps(doc gemara.MappingDocument, sourceType, targetType string) ([]oscal12.Map, error) {
	maps := make([]oscal12.Map, 0, len(doc.Mappings))
	// A map's UUID comes from its mapping id and target entry id, so a pair
	// that repeats would give two maps the same UUID.
	seen := map[string]bool{}
	for _, m := range doc.Mappings {
		if isGap(m) {
			continue
		}

		relationship, ns, err := gemaraRelationshipToOSCAL(m.Relationship)
		if err != nil {
			return nil, fmt.Errorf("mapping %q: %w", m.Id, err)
		}

		if len(m.Targets) == 0 {
			return nil, fmt.Errorf("mapping %q has no targets", m.Id)
		}

		// OSCAL keeps confidence and coverage on a map, while Gemara keeps
		// them on each target, so each target gets a map of its own.
		for _, t := range m.Targets {
			coverage, err := mappingCoverage(t.Strength)
			if err != nil {
				return nil, fmt.Errorf("mapping %q target %q: %w", m.Id, t.EntryId, err)
			}
			source := fmt.Sprintf("gemara:%s/mapping=%s/target=%s/map",
				url.PathEscape(doc.Metadata.Id), url.PathEscape(m.Id), url.PathEscape(t.EntryId))
			if seen[source] {
				return nil, fmt.Errorf("mapping %q target %q appears more than once", m.Id, t.EntryId)
			}
			seen[source] = true
			maps = append(maps, oscal12.Map{
				UUID: uuid.NewUUIDWithSource(source),
				Sources: []oscal12.MappingItem{
					{
						IDRef: m.Source,
						Type:  sourceType,
					},
				},
				Targets: []oscal12.MappingItem{
					{
						IDRef:   t.EntryId,
						Type:    targetType,
						Remarks: t.Remarks,
						Props:   applicabilityProps(t.Applicability),
					},
				},
				Relationship:    relationship,
				Ns:              ns,
				ConfidenceScore: mappingConfidenceScore(t.ConfidenceLevel),
				Coverage:        coverage,
				Remarks:         joinRemarks(t.Rationale, m.Remarks),
			})
		}
	}
	if len(maps) == 0 {
		return nil, fmt.Errorf("every mapping is no-match, and an OSCAL mapping needs at least one map")
	}
	return maps, nil
}

// mappingConfidenceScore converts a target's confidence level to an OSCAL
// confidence-score category. Undetermined is also what an unset level reads
// as, so it leaves the score out.
func mappingConfidenceScore(level gemara.ConfidenceLevel) *oscal12.ConfidenceScore {
	switch level {
	case gemara.Low, gemara.Medium, gemara.High:
		return &oscal12.ConfidenceScore{Category: strings.ToLower(level.String())}
	default:
		return nil
	}
}

// mappingCoverage converts a target's strength, the author's 1-10 estimate of
// how completely the source satisfies the target, to OSCAL's target coverage,
// a fraction from 0 to 1. Strength is an estimate, so the generation method
// is arbitrary. A strength of 0 is unset and leaves the coverage out.
func mappingCoverage(strength int64) (*oscal12.Coverage, error) {
	if strength == 0 {
		return nil, nil
	}
	if strength < 1 || strength > 10 {
		return nil, fmt.Errorf("strength %d is outside 1-10", strength)
	}
	return &oscal12.Coverage{
		GenerationMethod: "arbitrary",
		TargetCoverage:   float64(strength) / 10,
	}, nil
}

// applicabilityProps records the contexts a target mapping holds in. OSCAL has
// no field for them, so each is a Gemara property on the target.
func applicabilityProps(applicability []string) *[]oscal12.Property {
	if len(applicability) == 0 {
		return nil
	}
	props := make([]oscal12.Property, 0, len(applicability))
	for _, a := range applicability {
		props = append(props, oscal12.Property{
			Name:  "applicability",
			Value: a,
			Ns:    oscalUtils.GemaraNamespace,
		})
	}
	return &props
}

// joinRemarks joins the non-empty remarks as separate paragraphs, since OSCAL
// remarks are Markdown and a single newline would run them together.
func joinRemarks(remarks ...string) string {
	var paragraphs []string
	for _, r := range remarks {
		if r != "" {
			paragraphs = append(paragraphs, r)
		}
	}
	return strings.Join(paragraphs, "\n\n")
}

// isGap reports whether a mapping says its source has no counterpart in the
// target artifact at all. A no-match that lists targets only says that the
// source is unrelated to those.
func isGap(m gemara.Mapping) bool {
	return m.Relationship == gemara.RelNoMatch && len(m.Targets) == 0
}

// mappedEntries returns the source and target ids that the maps relate to
// something. A no-relationship map relates its ids to nothing, so it doesn't
// count.
func mappedEntries(maps []oscal12.Map) (sources, targets map[string]bool) {
	sources, targets = map[string]bool{}, map[string]bool{}
	for _, m := range maps {
		if m.Relationship == gemaraToOSCALRelationship[gemara.RelNoMatch] {
			continue
		}
		for _, item := range m.Sources {
			sources[item.IDRef] = true
		}
		for _, item := range m.Targets {
			targets[item.IDRef] = true
		}
	}
	return sources, targets
}

// unmappedEntries returns the mappings that mark their source as a gap. OSCAL's
// gap summary is for controls that aren't mapped at all, so a source that one
// of the maps covers is left out.
func unmappedEntries(mappings []gemara.Mapping, mapped map[string]bool) []gemara.Mapping {
	var gaps []gemara.Mapping
	for _, m := range mappings {
		if isGap(m) && !mapped[m.Source] {
			gaps = append(gaps, m)
		}
	}
	return gaps
}

// oscalToken is the pattern OSCAL requires of the control ids in a gap
// summary. The ids in a map can be any string.
var oscalToken = regexp.MustCompile(`^(\p{L}|_)(\p{L}|\p{N}|[.\-_])*$`)

// buildGapSummary lists the sources of the gaps, each once. uuidSource is the
// source of the summary's deterministic UUID.
func buildGapSummary(gaps []gemara.Mapping, uuidSource string) (*oscal12.GapSummary, error) {
	var unmappedIds []string
	seen := map[string]bool{}
	for _, m := range gaps {
		if seen[m.Source] {
			continue
		}
		if !oscalToken.MatchString(m.Source) {
			return nil, fmt.Errorf("mapping %q source %q can't be listed as unmapped: OSCAL control ids must start with "+
				"a letter or underscore, and contain only letters, numbers, periods, hyphens and underscores", m.Id, m.Source)
		}
		seen[m.Source] = true
		unmappedIds = append(unmappedIds, m.Source)
	}
	if len(unmappedIds) == 0 {
		return nil, nil
	}
	return &oscal12.GapSummary{
		UUID: uuid.NewUUIDWithSource(uuidSource),
		UnmappedControls: []oscal12.SelectControlById{
			{WithIds: &unmappedIds},
		},
	}, nil
}

// gapRemarks joins the gaps' remarks, each after the id it is about. They go in
// the mapping's remarks, since OSCAL's gap summary has none of its own.
func gapRemarks(gaps []gemara.Mapping) string {
	var remarks []string
	for _, m := range gaps {
		if m.Remarks != "" {
			remarks = append(remarks, fmt.Sprintf("%s: %s", m.Source, m.Remarks))
		}
	}
	return joinRemarks(remarks...)
}

// mappingResourceUUID is the UUID of the back-matter resource written for the
// mapping reference with this id.
func mappingResourceUUID(refId string) string {
	return uuid.NewUUIDWithSource(fmt.Sprintf("gemara:%s/resource", url.PathEscape(refId)))
}

// buildMappingBackMatter writes a back-matter resource per mapping reference.
// A resource's UUID comes from the reference id, so, as in the guidance
// conversion, a reference without an id is skipped, an exact repeat is
// written once, and an id repeated with a different title or URL fails. So does
// one repeated with a different version, since the resource states it.
func buildMappingBackMatter(refs []gemara.MappingReference) (*oscal12.BackMatter, error) {
	var resources []oscal12.Resource
	kept := make(map[string]gemara.MappingReference, len(refs))
	for _, ref := range refs {
		if ref.Id == "" {
			continue
		}
		if first, exists := kept[ref.Id]; exists {
			if ref.Title != first.Title || ref.Url != first.Url || ref.Version != first.Version {
				return nil, fmt.Errorf("mapping reference %s is duplicated with a different title, version or url", ref.Id)
			}
			continue
		}
		kept[ref.Id] = ref
		props := []oscal12.Property{
			{
				Name:  "id",
				Value: ref.Id,
				Ns:    oscalUtils.GemaraNamespace,
			},
		}
		if ref.Version != "" {
			// OSCAL defines this property for resources, so it needs no ns.
			props = append(props, oscal12.Property{Name: "version", Value: ref.Version})
		}
		resource := oscal12.Resource{
			UUID:        mappingResourceUUID(ref.Id),
			Title:       ref.Title,
			Description: ref.Description,
			Props:       &props,
			Citation:    &oscal12.Citation{Text: fmt.Sprintf("*%s*.", ref.Title)},
		}
		if ref.Url != "" {
			resource.Rlinks = &[]oscal12.ResourceLink{{Href: ref.Url}}
			resource.Citation.Text += " " + ref.Url
		}
		resources = append(resources, resource)
	}
	if len(resources) == 0 {
		return nil, nil
	}
	return &oscal12.BackMatter{Resources: &resources}, nil
}
