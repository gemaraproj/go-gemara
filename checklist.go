package gemara

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"
)

// ChecklistItem represents a single checklist item.
type ChecklistItem struct {
	// PlanId is the assessment plan identifier this item belongs to.
	PlanId string
	// MethodDescription provides additional context or a summary about the method.
	MethodDescription string
	// MethodType defines the category the method falls into.
	MethodType string
	// Frequency indicates how often this assessment should be performed.
	Frequency string
	// EvidenceRequirements describes what evidence is required for this assessment.
	EvidenceRequirements string
}

// RequirementSection organizes checklist items by assessment requirement.
type RequirementSection struct {
	// RequirementId is the assessment requirement identifier (e.g., "OSPS-AC-01.01")
	RequirementId string
	// Items are the checklist items for this requirement
	Items []ChecklistItem
}

// Checklist represents the structured checklist data.
type Checklist struct {
	// PolicyId identifies the policy.
	PolicyId string
	// PolicyTitle is the title of the policy.
	PolicyTitle string
	// Author is the name of the policy author.
	Author string
	// AuthorVersion is the version of the authoring tool or system.
	AuthorVersion string
	// Sections are the requirement sections
	Sections []RequirementSection
}

// ChecklistOption configures Markdown checklist rendering.
type ChecklistOption func(*checklistOptions)

type checklistOptions struct {
	catalogs      map[string]*ControlCatalog
	applicability []string
}

// WithCatalogs supplies Layer 2 catalogs keyed by policy catalog import reference ID.
func WithCatalogs(catalogs map[string]*ControlCatalog) ChecklistOption {
	return func(options *checklistOptions) {
		options.catalogs = catalogs
	}
}

// WithApplicability includes plans whose requirements match any given group ID.
// An empty list leaves the checklist unfiltered.
func WithApplicability(groupIDs ...string) ChecklistOption {
	return func(options *checklistOptions) {
		options.applicability = append(options.applicability, groupIDs...)
	}
}

type checklistRequirement struct {
	applicability []string
	omitted       bool
}

func (p *Policy) filterChecklistPlans(options checklistOptions) ([]AssessmentPlan, error) {
	if len(options.catalogs) == 0 {
		return nil, fmt.Errorf("at least one control catalog is required to filter by applicability")
	}

	imports := make(map[string]CatalogImport, len(p.Imports.Catalogs))
	for _, catalogImport := range p.Imports.Catalogs {
		imports[catalogImport.ReferenceId] = catalogImport
	}

	groups := make(map[string]bool)
	for _, group := range p.Metadata.ApplicabilityGroups {
		groups[group.Id] = true
	}

	requirements := make(map[string]checklistRequirement)
	for _, referenceID := range slices.Sorted(maps.Keys(options.catalogs)) {
		catalog := options.catalogs[referenceID]
		if catalog == nil {
			return nil, fmt.Errorf("control catalog %q is nil", referenceID)
		}
		catalogImport, imported := imports[referenceID]
		if len(imports) > 0 && !imported {
			return nil, fmt.Errorf("control catalog %q does not match a policy catalog import", referenceID)
		}
		for _, group := range catalog.Metadata.ApplicabilityGroups {
			groups[group.Id] = true
		}
		scoped, err := checklistCatalogRequirements(catalog, catalogImport)
		if err != nil {
			return nil, fmt.Errorf("catalog %q: %w", referenceID, err)
		}
		for id, requirement := range scoped {
			if _, exists := requirements[id]; exists {
				return nil, fmt.Errorf("assessment requirement %q is ambiguous across supplied catalogs", id)
			}
			requirements[id] = requirement
		}
	}

	for _, group := range options.applicability {
		if !groups[group] {
			return nil, fmt.Errorf("unknown applicability group %q", group)
		}
	}

	var plans []AssessmentPlan
	for _, plan := range p.Adherence.AssessmentPlans {
		requirement, exists := requirements[plan.RequirementId]
		if !exists {
			return nil, fmt.Errorf("assessment plan %q references requirement %q missing from the supplied catalogs", plan.Id, plan.RequirementId)
		}
		if !requirement.omitted && slices.ContainsFunc(requirement.applicability, func(group string) bool {
			return slices.Contains(options.applicability, group)
		}) {
			plans = append(plans, plan)
		}
	}
	return plans, nil
}

// checklistCatalogRequirements applies the import directives that affect checklist membership and applicability.
func checklistCatalogRequirements(catalog *ControlCatalog, catalogImport CatalogImport) (map[string]checklistRequirement, error) {
	exclusions := make(map[string]bool, len(catalogImport.Exclusions))
	for _, id := range catalogImport.Exclusions {
		exclusions[id] = true
	}

	requirements := make(map[string]checklistRequirement)
	for _, control := range catalog.Controls {
		omitControl := control.State == LifecycleRetired || exclusions[control.Id]
		for _, requirement := range control.AssessmentRequirements {
			if _, exists := requirements[requirement.Id]; exists {
				return nil, fmt.Errorf("duplicate assessment requirement %q", requirement.Id)
			}
			requirements[requirement.Id] = checklistRequirement{
				applicability: requirement.Applicability,
				omitted:       omitControl || requirement.State == LifecycleRetired || exclusions[requirement.Id],
			}
		}
	}

	for _, modifier := range catalogImport.AssessmentRequirementModifications {
		id := modifier.TargetId
		requirement, exists := requirements[id]
		if !exists && modifier.ModificationType != ModAdd {
			continue
		}
		switch modifier.ModificationType {
		case ModAdd:
			if exists && !requirement.omitted {
				return nil, fmt.Errorf("add modification %q targets existing requirement %q", modifier.Id, id)
			}
			requirement.applicability = modifier.Applicability
			parent := checklistParentControl(catalog, id)
			requirement.omitted = exclusions[id] || (parent != nil && (parent.State == LifecycleRetired || exclusions[parent.Id]))
		case ModModify, ModOverride:
			if len(modifier.Applicability) > 0 {
				requirement.applicability = modifier.Applicability
			}
		case ModReplace:
			requirement.applicability = modifier.Applicability
		case ModRemove:
			requirement.omitted = true
		}
		requirements[id] = requirement
	}
	return requirements, nil
}

func checklistParentControl(catalog *ControlCatalog, requirementID string) *Control {
	var parent *Control
	for i := range catalog.Controls {
		control := &catalog.Controls[i]
		if strings.HasPrefix(requirementID, control.Id+".") && (parent == nil || len(control.Id) > len(parent.Id)) {
			parent = control
		}
	}
	if parent == nil && len(catalog.Controls) == 1 {
		parent = &catalog.Controls[0]
	}
	return parent
}

// ToMarkdownChecklist converts a policy into a Markdown checklist.
func (p *Policy) ToMarkdownChecklist(opts ...ChecklistOption) (string, error) {
	var options checklistOptions
	for _, opt := range opts {
		opt(&options)
	}
	plans := p.Adherence.AssessmentPlans
	if len(options.applicability) > 0 {
		var err error
		plans, err = p.filterChecklistPlans(options)
		if err != nil {
			return "", err
		}
	}
	checklist, err := p.toChecklist(plans)
	if err != nil {
		return "", fmt.Errorf("failed to build checklist: %w", err)
	}

	tmpl, err := template.New("checklist").Parse(markdownChecklistTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, checklist); err != nil {
		return "", fmt.Errorf("failed to execute template: %w", err)
	}

	return buf.String(), nil
}

// ToMarkdownChecklistForApplicability renders plans for requirements in catalog
// that match the given applicability group ID. Pass an empty applicability to
// render the full checklist with or without a catalog.
func (p *Policy) ToMarkdownChecklistForApplicability(catalog *ControlCatalog, applicability string) (string, error) {
	if applicability == "" {
		return p.ToMarkdownChecklist()
	}
	if catalog == nil {
		return "", fmt.Errorf("control catalog is required to filter the checklist by applicability %q", applicability)
	}

	requirements := catalog.Sugar().GetRequirementForApplicability(applicability)
	matchingIDs := make(map[string]struct{}, len(requirements))
	for _, requirement := range requirements {
		matchingIDs[requirement.Id] = struct{}{}
	}

	filtered := *p
	filtered.Adherence.AssessmentPlans = nil
	for _, plan := range p.Adherence.AssessmentPlans {
		if _, matches := matchingIDs[plan.RequirementId]; matches {
			filtered.Adherence.AssessmentPlans = append(filtered.Adherence.AssessmentPlans, plan)
		}
	}
	return filtered.ToMarkdownChecklist()
}

// toChecklist converts a Policy into a structured Checklist.
func (p *Policy) toChecklist(plans []AssessmentPlan) (Checklist, error) {
	checklist := Checklist{}

	if p.Metadata.Id != "" {
		checklist.PolicyId = p.Metadata.Id
	}
	if p.Title != "" {
		checklist.PolicyTitle = p.Title
	}
	if p.Metadata.Author.Name != "" {
		checklist.Author = p.Metadata.Author.Name
		if p.Metadata.Author.Version != "" {
			checklist.AuthorVersion = p.Metadata.Author.Version
		}
	}

	if len(plans) == 0 {
		return checklist, nil
	}

	// Group assessment plans by requirement-id
	requirementMap := make(map[string][]AssessmentPlan)
	var requirementOrder []string
	for _, plan := range plans {
		if plan.RequirementId == "" {
			continue
		}
		if _, exists := requirementMap[plan.RequirementId]; !exists {
			requirementOrder = append(requirementOrder, plan.RequirementId)
		}
		requirementMap[plan.RequirementId] = append(requirementMap[plan.RequirementId], plan)
	}

	// Build sections from grouped plans in insertion order
	for _, requirementId := range requirementOrder {
		plans := requirementMap[requirementId]
		var allItems []ChecklistItem

		for _, plan := range plans {
			items, err := buildChecklistItems(&plan)
			if err != nil {
				return Checklist{}, fmt.Errorf("failed to build checklist items for requirement %q: %w", requirementId, err)
			}
			allItems = append(allItems, items...)
		}

		if len(allItems) == 0 {
			continue
		}

		section := RequirementSection{
			RequirementId: requirementId,
			Items:         allItems,
		}

		checklist.Sections = append(checklist.Sections, section)
	}

	return checklist, nil
}

// buildChecklistItems converts an AssessmentPlan into checklist items.
// Each evaluation method becomes a checklist item.
func buildChecklistItems(plan *AssessmentPlan) ([]ChecklistItem, error) {
	if plan == nil {
		return nil, fmt.Errorf("assessment plan is nil")
	}

	if len(plan.EvaluationMethods) == 0 {
		return nil, fmt.Errorf("assessment plan %q has no evaluation methods", plan.Id)
	}

	var items []ChecklistItem

	for _, method := range plan.EvaluationMethods {
		item := ChecklistItem{
			PlanId:               plan.Id,
			MethodDescription:    method.Description,
			MethodType:           method.Type.String(),
			Frequency:            plan.Frequency,
			EvidenceRequirements: plan.EvidenceRequirements,
		}

		items = append(items, item)
	}

	return items, nil
}

// markdownChecklistTemplate is the default template for generating markdown checklist output.
// This template is used internally by ToMarkdownChecklist().
const markdownChecklistTemplate = `{{if .PolicyId}}# Policy Checklist: {{.PolicyTitle}} ({{.PolicyId}})

{{end}}{{if .Author}}**Author:** {{.Author}}{{if .AuthorVersion}} (v{{.AuthorVersion}}){{end}}

{{end}}{{range $index, $section := .Sections}}{{if $index}}
---

{{end}}## Assessment Requirement: {{$section.RequirementId}}

{{if eq (len $section.Items) 0}}- [ ] No evaluation methods defined
{{else}}{{range $section.Items}}- [ ] {{if .MethodDescription}}{{.MethodDescription}}{{else if .MethodType}}{{.MethodType}}{{else}}Evaluation Method{{end}}{{if .Frequency}} ({{.Frequency}}){{end}}{{if .PlanId}} [Plan: {{.PlanId}}]{{end}}
{{if .EvidenceRequirements}}    > **Evidence Required:** {{.EvidenceRequirements}}
{{end}}{{end}}{{end}}{{end}}`
