// SPDX-License-Identifier: Apache-2.0

package gemaraconv

import (
	"errors"
	"fmt"
	"net/url"
	"sort"

	"github.com/defenseunicorns/go-oscal/src/pkg/uuid"
	oscal "github.com/defenseunicorns/go-oscal/src/types/oscal-1-1-3"
	"github.com/gemaraproj/go-gemara"
	oscalUtils "github.com/gemaraproj/go-gemara/internal/oscal"
)

// raciRoles lists the Policy contact roles in the order they are written to
// the profile metadata.
var raciRoles = []struct {
	id          string
	title       string
	description string
	contacts    func(gemara.RACI) []gemara.Contact
}{
	{"responsible", "Responsible", "Executes work to implement the policy", func(r gemara.RACI) []gemara.Contact { return r.Responsible }},
	{"accountable", "Accountable", "Accountable for the outcome of the policy", func(r gemara.RACI) []gemara.Contact { return r.Accountable }},
	{"consulted", "Consulted", "Consulted when assessing or responding to the policy", func(r gemara.RACI) []gemara.Contact { return r.Consulted }},
	{"informed", "Informed", "Notified about changes to the policy", func(r gemara.RACI) []gemara.Contact { return r.Informed }},
}

// PolicyToOSCAL converts a Gemara Policy to an OSCAL Profile.
//
// Each entry in imports.policies, imports.catalogs and imports.guidance becomes
// a profile import. The import href is resolved by reference-id: an entry
// passed with [WithOSCALImports] wins, otherwise the url of the matching
// metadata.mapping-references entry is used. Because mapping references
// usually point at Gemara YAML, pass [WithOSCALImports] with the location of
// the converted OSCAL documents to get a profile that OSCAL tools can resolve.
//
// The import content is tailored as follows:
//
//   - exclusions become exclude-controls on the import.
//   - constraints become an alteration that adds a "constraint" part, in the
//     Gemara namespace, to the targeted control or guideline.
//   - assessment-requirement-modifications alter the assessment requirement,
//     which [CatalogToOSCAL] writes as a child control. Add appends the text
//     as an item of the requirement statement and the recommendation as an
//     extra guidance part. Modify replaces only the fields the modifier sets.
//     Replace and Override replace the statement and guidance parts. Remove
//     excludes the requirement and keeps the modifier id and rationale as a
//     "removed-requirement" metadata property.
//     The modifier id, type and rationale are kept as a property on the
//     alteration.
//
// Guidance ids are normalized the same way [GuidanceToOSCAL] normalizes them,
// so a profile and a catalog produced by this package refer to the same ids.
//
// Policy contacts become parties with responsible, accountable, consulted and
// informed roles. Gemara contacts carry no entity type, so each one is written
// as an OSCAL party of type "person". Scope, implementation-plan, risks and
// adherence have no place in an OSCAL Profile and are not converted.
//
// Returns an error when the policy imports nothing, when a reference-id cannot
// be resolved to an href, when a modifier has an unknown modification type, or
// when a constraint or modifier targets an entry that the same import excludes.
func PolicyToOSCAL(policy gemara.Policy, opts ...GenerateOption) (oscal.Profile, error) {
	options := generateOpts{}
	for _, opt := range opts {
		opt(&options)
	}
	if options.version == "" {
		options.version = policy.Metadata.Version
	}
	options.version = defaultVersion(options.version)

	imports := policy.Imports
	if len(imports.Policies) == 0 && len(imports.Catalogs) == 0 && len(imports.Guidance) == 0 {
		return oscal.Profile{}, fmt.Errorf("policy %s imports no policies, catalogs, or guidance", policy.Metadata.Id)
	}

	hrefs := policyImportHrefs(policy.Metadata.MappingReferences, options.imports)
	resolve := func(referenceId string) (string, error) {
		href := hrefs[referenceId]
		if href == "" {
			return "", fmt.Errorf("policy %s: no href for reference-id %q: add a url to its mapping reference or pass it with WithOSCALImports", policy.Metadata.Id, referenceId)
		}
		return href, nil
	}

	b := profileBuilder{alterations: make(map[string]*oscal.Alteration)}

	for _, p := range imports.Policies {
		href, err := resolve(p.ReferenceId)
		if err != nil {
			return oscal.Profile{}, err
		}
		b.imports = append(b.imports, oscal.Import{Href: href, IncludeAll: &oscal.IncludeAll{}})
	}

	for _, c := range imports.Catalogs {
		href, err := resolve(c.ReferenceId)
		if err != nil {
			return oscal.Profile{}, err
		}
		if err := b.addCatalogImport(href, c); err != nil {
			return oscal.Profile{}, fmt.Errorf("policy %s: catalog import %s: %w", policy.Metadata.Id, c.ReferenceId, err)
		}
	}

	for _, g := range imports.Guidance {
		href, err := resolve(g.ReferenceId)
		if err != nil {
			return oscal.Profile{}, err
		}
		if err := b.addGuidanceImport(href, g); err != nil {
			return oscal.Profile{}, fmt.Errorf("policy %s: guidance import %s: %w", policy.Metadata.Id, g.ReferenceId, err)
		}
	}

	backMatter, _, err := mappingToBackMatterWithUUIDs(policy.Metadata.MappingReferences)
	if err != nil {
		return oscal.Profile{}, fmt.Errorf("policy %s: %w", policy.Metadata.Id, err)
	}

	metadata := createMetadataFromPolicy(policy, options)
	metadata.Props = oscalUtils.NilIfEmpty(b.metadataProps)

	return oscal.Profile{
		UUID:       uuid.NewUUIDWithSource(fmt.Sprintf("gemara:%s/%s/policy-profile", url.PathEscape(policy.Metadata.Id), url.PathEscape(options.version))),
		Metadata:   metadata,
		Imports:    b.imports,
		Modify:     b.modify(),
		BackMatter: backMatter,
	}, nil
}

// policyImportHrefs maps each reference-id to an import href. Explicit
// overrides take precedence over mapping-reference urls.
func policyImportHrefs(refs []gemara.MappingReference, overrides map[string]string) map[string]string {
	hrefs := make(map[string]string, len(refs)+len(overrides))
	for _, ref := range refs {
		if ref.Id != "" && ref.Url != "" {
			hrefs[ref.Id] = ref.Url
		}
	}
	for id, href := range overrides {
		if href != "" {
			hrefs[id] = href
		}
	}
	return hrefs
}

// profileBuilder collects the imports, alterations and metadata properties of
// a profile while the policy imports are walked.
type profileBuilder struct {
	imports       []oscal.Import
	alterations   map[string]*oscal.Alteration
	metadataProps []oscal.Property
}

func (b *profileBuilder) addCatalogImport(href string, c gemara.CatalogImport) error {
	excluded := make(map[string]struct{}, len(c.Exclusions))
	for _, id := range c.Exclusions {
		excluded[id] = struct{}{}
	}

	// Removed requirements are excluded before any target is checked, so a
	// constraint on a removed requirement is reported as a conflict.
	for _, m := range c.AssessmentRequirementModifications {
		if m.ModificationType == gemara.ModRemove {
			excluded[m.TargetId] = struct{}{}
			b.metadataProps = append(b.metadataProps, oscal.Property{
				Name:    "removed-requirement",
				Ns:      oscalUtils.GemaraNamespace,
				Value:   m.TargetId,
				Group:   m.Id,
				Remarks: m.ModificationRationale,
			})
		}
	}

	for _, cst := range c.Constraints {
		if _, ok := excluded[cst.TargetId]; ok {
			return fmt.Errorf("constraint %s targets %s, which is excluded", cst.Id, cst.TargetId)
		}
		b.addConstraint(cst.TargetId, cst)
	}

	for _, m := range c.AssessmentRequirementModifications {
		if m.ModificationType == gemara.ModRemove {
			continue
		}
		if _, ok := excluded[m.TargetId]; ok {
			return fmt.Errorf("modification %s targets %s, which is excluded", m.Id, m.TargetId)
		}
		if err := b.addModification(m); err != nil {
			return err
		}
	}

	b.imports = append(b.imports, newImport(href, excluded))
	return nil
}

func (b *profileBuilder) addGuidanceImport(href string, g gemara.GuidanceImport) error {
	excluded := make(map[string]struct{}, len(g.Exclusions))
	for _, id := range g.Exclusions {
		excluded[oscalUtils.NormalizeControl(id, false)] = struct{}{}
	}

	for _, cst := range g.Constraints {
		target := oscalUtils.NormalizeControl(cst.TargetId, false)
		if _, ok := excluded[target]; ok {
			return fmt.Errorf("constraint %s targets %s, which is excluded", cst.Id, cst.TargetId)
		}
		b.addConstraint(target, cst)
	}

	b.imports = append(b.imports, newImport(href, excluded))
	return nil
}

// newImport returns an import of every control at href except the excluded
// ids, which are sorted so the output does not depend on map order.
func newImport(href string, excluded map[string]struct{}) oscal.Import {
	imp := oscal.Import{Href: href, IncludeAll: &oscal.IncludeAll{}}
	if len(excluded) == 0 {
		return imp
	}
	ids := make([]string, 0, len(excluded))
	for id := range excluded {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	imp.ExcludeControls = &[]oscal.SelectControlById{{WithIds: &ids}}
	return imp
}

func (b *profileBuilder) alteration(controlId string) *oscal.Alteration {
	alt, ok := b.alterations[controlId]
	if !ok {
		alt = &oscal.Alteration{ControlId: controlId}
		b.alterations[controlId] = alt
	}
	return alt
}

func (b *profileBuilder) addConstraint(controlId string, cst gemara.Constraint) {
	addAddition(b.alteration(controlId), oscal.Addition{
		Position: "ending",
		Parts: &[]oscal.Part{{
			Name:  "constraint",
			Ns:    oscalUtils.GemaraNamespace,
			ID:    fmt.Sprintf("%s_cst.%s", controlId, cst.Id),
			Prose: cst.Text,
		}},
	})
}

// errUnknownModType is returned for a modifier whose modification-type is not
// one of the values the schema allows.
var errUnknownModType = errors.New("unknown modification type")

// addModification writes one assessment-requirement-modification as removals
// and additions on the requirement. The part ids match the ones
// [CatalogToOSCAL] writes: {requirement}_smt for the statement and
// {requirement}_gdn for the recommendation.
func (b *profileBuilder) addModification(m gemara.AssessmentRequirementModifier) error {
	target := m.TargetId
	statementId := fmt.Sprintf("%s_smt", target)
	guidanceId := fmt.Sprintf("%s_gdn", target)

	var removes []oscal.Removal
	var parts []oscal.Part

	switch m.ModificationType {
	case gemara.ModAdd:
		if m.Text != "" {
			// The new text joins the existing statement as an item.
			addAddition(b.alteration(target), oscal.Addition{
				ById:     statementId,
				Position: "ending",
				Parts: &[]oscal.Part{{
					Name:  "item",
					ID:    fmt.Sprintf("%s.%s", statementId, m.Id),
					Prose: m.Text,
				}},
			})
		}
		if m.Recommendation != "" {
			parts = append(parts, oscal.Part{
				Name:  "guidance",
				ID:    fmt.Sprintf("%s.%s", guidanceId, m.Id),
				Prose: m.Recommendation,
			})
		}
	case gemara.ModModify:
		if m.Text != "" {
			removes = append(removes, oscal.Removal{ById: statementId})
			parts = append(parts, oscal.Part{Name: "statement", ID: statementId, Prose: m.Text})
		}
		if m.Recommendation != "" {
			removes = append(removes, oscal.Removal{ById: guidanceId})
			parts = append(parts, oscal.Part{Name: "guidance", ID: guidanceId, Prose: m.Recommendation})
		}
	case gemara.ModReplace, gemara.ModOverride:
		removes = append(removes, oscal.Removal{ById: statementId}, oscal.Removal{ById: guidanceId})
		if m.Text != "" {
			parts = append(parts, oscal.Part{Name: "statement", ID: statementId, Prose: m.Text})
		}
		if m.Recommendation != "" {
			parts = append(parts, oscal.Part{Name: "guidance", ID: guidanceId, Prose: m.Recommendation})
		}
	default:
		return fmt.Errorf("modification %s: %w %q", m.Id, errUnknownModType, m.ModificationType.String())
	}

	alt := b.alteration(target)
	if len(removes) > 0 {
		if alt.Removes == nil {
			alt.Removes = &[]oscal.Removal{}
		}
		*alt.Removes = append(*alt.Removes, removes...)
	}

	props := []oscal.Property{{
		Name:    "modification",
		Ns:      oscalUtils.GemaraNamespace,
		Value:   m.Id,
		Class:   m.ModificationType.String(),
		Remarks: m.ModificationRationale,
	}}
	for _, a := range m.Applicability {
		props = append(props, oscal.Property{
			Name:  "applicability",
			Ns:    oscalUtils.GemaraNamespace,
			Value: a,
		})
	}

	addAddition(alt, oscal.Addition{
		Position: "ending",
		Parts:    oscalUtils.NilIfEmpty(parts),
		Props:    &props,
	})
	return nil
}

func addAddition(alt *oscal.Alteration, add oscal.Addition) {
	if alt.Adds == nil {
		alt.Adds = &[]oscal.Addition{}
	}
	*alt.Adds = append(*alt.Adds, add)
}

// modify returns the alterations sorted by control id, or nil when there are
// none.
func (b *profileBuilder) modify() *oscal.Modify {
	if len(b.alterations) == 0 {
		return nil
	}
	ids := make([]string, 0, len(b.alterations))
	for id := range b.alterations {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	alters := make([]oscal.Alteration, 0, len(ids))
	for _, id := range ids {
		alters = append(alters, *b.alterations[id])
	}
	return &oscal.Modify{Alters: &alters}
}

// contactUUIDSource returns the deterministic UUID source for a policy
// contact. Contacts have no id, so name and email identify them. The same
// person listed in two policies gets the same party UUID.
func contactUUIDSource(c gemara.Contact) string {
	email := ""
	if c.Email != nil {
		email = string(*c.Email)
	}
	return fmt.Sprintf("gemara:%s/%s/contact", url.PathEscape(c.Name), url.PathEscape(email))
}

// createMetadataFromPolicy creates OSCAL metadata for a Policy, adding a
// party and a responsible-party entry for each contact role in use.
func createMetadataFromPolicy(policy gemara.Policy, opts generateOpts) oscal.Metadata {
	canonicalHref := ""
	if opts.canonicalHref != "" {
		canonicalHref = fmt.Sprintf(opts.canonicalHref, opts.version)
	}
	metadata := createMetadata(
		policy.Title,
		opts.version,
		oscalUtils.GetTime(string(policy.Metadata.Date)),
		canonicalHref,
		policy.Metadata.Author,
	)

	var roles []oscal.Role
	var partyList []oscal.Party
	var responsible []oscal.ResponsibleParty
	seen := make(map[string]bool)

	for _, role := range raciRoles {
		contacts := role.contacts(policy.Contacts)
		if len(contacts) == 0 {
			continue
		}
		var partyUUIDs []string
		for _, c := range contacts {
			if c.Name == "" {
				continue
			}
			partyUUID := uuid.NewUUIDWithSource(contactUUIDSource(c))
			if !seen[partyUUID] {
				seen[partyUUID] = true
				party := oscal.Party{UUID: partyUUID, Type: "person", Name: c.Name}
				if c.Email != nil && *c.Email != "" {
					party.EmailAddresses = &[]string{string(*c.Email)}
				}
				partyList = append(partyList, party)
			}
			partyUUIDs = append(partyUUIDs, partyUUID)
		}
		if len(partyUUIDs) == 0 {
			continue
		}
		roles = append(roles, oscal.Role{ID: role.id, Title: role.title, Description: role.description})
		responsible = append(responsible, oscal.ResponsibleParty{RoleId: role.id, PartyUuids: partyUUIDs})
	}

	metadata.Roles = appendOrNil(metadata.Roles, roles)
	metadata.Parties = appendOrNil(metadata.Parties, partyList)
	metadata.ResponsibleParties = appendOrNil(metadata.ResponsibleParties, responsible)
	return metadata
}

// appendOrNil appends items to an optional OSCAL list, keeping it nil when
// both are empty.
func appendOrNil[T any](existing *[]T, items []T) *[]T {
	if existing == nil {
		return oscalUtils.NilIfEmpty(items)
	}
	merged := append(*existing, items...)
	return &merged
}
