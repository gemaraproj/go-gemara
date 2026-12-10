package export

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	oscalTypes "github.com/defenseunicorns/go-oscal/src/types/oscal-1-1-3"

	"github.com/gemaraproj/go-gemara"
	"github.com/gemaraproj/go-gemara/fetcher"
	"github.com/gemaraproj/go-gemara/gemaraconv"
)

const (
	// defaultControlHrefFormat is the default URL template for linking to controls
	// in Catalog conversion. Format: controlHREF(version, controlID)
	defaultControlHrefFormat = "https://example/versions/%s#%s"
)

func Guidance(path string, args []string) error {
	cmd := flag.NewFlagSet("guidance", flag.ExitOnError)
	catalogOutputFile := cmd.String("catalog-output", "guidance.json", "Path to output file for OSCAL ExportCatalog")
	profileOutputFile := cmd.String("profile-output", "profile.json", "Path to output file for OSCAL Profile")
	if err := cmd.Parse(args); err != nil {
		return err
	}

	guidanceDocument, err := gemara.Load[gemara.GuidanceCatalog](context.Background(), &fetcher.File{}, path)
	if err != nil {
		return err
	}

	profileDir := filepath.Dir(*profileOutputFile)
	catalogAbsPath, err := filepath.Abs(*catalogOutputFile)
	if err != nil {
		return fmt.Errorf("error resolving absolute path for catalog output: %w", err)
	}
	profileAbsDir, err := filepath.Abs(profileDir)
	if err != nil {
		return fmt.Errorf("error resolving absolute path for profile directory: %w", err)
	}
	relativeCatalogPath, err := filepath.Rel(profileAbsDir, catalogAbsPath)
	if err != nil {
		return fmt.Errorf("error calculating relative path: %w", err)
	}
	relativeCatalogPath = filepath.ToSlash(relativeCatalogPath)

	catalog, profile, err := gemaraconv.GuidanceCatalog(*guidanceDocument).ToOSCAL(relativeCatalogPath)
	if err != nil {
		return err
	}

	catalogModel := oscalTypes.OscalModels{
		Catalog: &catalog,
	}
	if err := WriteOSCALFile(catalogModel, *catalogOutputFile); err != nil {
		return err
	}

	profileModel := oscalTypes.OscalModels{
		Profile: &profile,
	}
	return WriteOSCALFile(profileModel, *profileOutputFile)
}

func Catalog(path string, args []string) error {
	cmd := flag.NewFlagSet("catalog", flag.ExitOnError)
	outputFile := cmd.String("output", "catalog.json", "Path to output file")
	if err := cmd.Parse(args); err != nil {
		return err
	}

	catalog, err := gemara.Load[gemara.ControlCatalog](context.Background(), &fetcher.File{}, path)
	if err != nil {
		return err
	}

	oscalCatalog, err := gemaraconv.ControlCatalog(*catalog).ToOSCAL(gemaraconv.WithControlHref(defaultControlHrefFormat))
	if err != nil {
		return err
	}

	oscalModel := oscalTypes.OscalModels{
		Catalog: &oscalCatalog,
	}

	return WriteOSCALFile(oscalModel, *outputFile)
}

func Evaluation(path string, args []string) error {
	cmd := flag.NewFlagSet("evaluation", flag.ExitOnError)
	outputFile := cmd.String("output", "assessment-results.json", "Path to output file")
	importApHref := cmd.String("import-ap", "#", "URI referencing the governing assessment plan")
	catalogPath := cmd.String("catalog", "", "Optional path to a ControlCatalog for enrichment")
	if err := cmd.Parse(args); err != nil {
		return err
	}

	log, err := gemara.Load[gemara.EvaluationLog](context.Background(), &fetcher.File{}, path)
	if err != nil {
		return err
	}

	var opts []gemaraconv.EvalOption
	opts = append(opts, gemaraconv.WithImportApHref(*importApHref))

	if *catalogPath != "" {
		catalog, err := gemara.Load[gemara.ControlCatalog](context.Background(), &fetcher.File{}, *catalogPath)
		if err != nil {
			return fmt.Errorf("loading catalog %s: %w", *catalogPath, err)
		}
		opts = append(opts, gemaraconv.WithCatalog(catalog))
	}

	ar, err := gemaraconv.EvaluationLogToOSCALAssessmentResults(*log, opts...)
	if err != nil {
		return err
	}

	oscalModel := oscalTypes.OscalModels{
		AssessmentResults: &ar,
	}

	return WriteOSCALFile(oscalModel, *outputFile)
}

// importFlags collects repeated --import values.
type importFlags []string

func (f *importFlags) String() string { return strings.Join(*f, ",") }

func (f *importFlags) Set(value string) error {
	*f = append(*f, value)
	return nil
}

// parseImports turns reference-id=href pairs into the map PolicyToOSCAL
// takes through WithOSCALImports.
func parseImports(values []string) (map[string]string, error) {
	imports := make(map[string]string, len(values))
	for _, v := range values {
		id, href, ok := strings.Cut(v, "=")
		if !ok || id == "" || href == "" {
			return nil, fmt.Errorf("invalid --import %q: want reference-id=href", v)
		}
		if _, dup := imports[id]; dup {
			return nil, fmt.Errorf("invalid --import %q: reference-id %s is given twice", v, id)
		}
		imports[id] = href
	}
	return imports, nil
}

// Policy converts a Gemara Policy to an OSCAL Profile. Each --import flag
// sets the href for one reference-id; references without one use the url
// from the policy's mapping references.
func Policy(path string, args []string) error {
	cmd := flag.NewFlagSet("policy", flag.ExitOnError)
	outputFile := cmd.String("output", "profile.json", "Path to output file for OSCAL Profile")
	var importValues importFlags
	cmd.Var(&importValues, "import", "reference-id=href for an imported catalog, guidance, or policy (repeatable)")
	if err := cmd.Parse(args); err != nil {
		return err
	}

	imports, err := parseImports(importValues)
	if err != nil {
		return err
	}

	policy, err := gemara.Load[gemara.Policy](context.Background(), &fetcher.File{}, path)
	if err != nil {
		return err
	}

	var opts []gemaraconv.GenerateOption
	if len(imports) > 0 {
		opts = append(opts, gemaraconv.WithOSCALImports(imports))
	}

	profile, err := gemaraconv.Policy(*policy).ToOSCAL(opts...)
	if err != nil {
		return err
	}

	return WriteOSCALFile(oscalTypes.OscalModels{Profile: &profile}, *outputFile)
}

func WriteOSCALFile(model oscalTypes.OscalModels, outputFile string) error {
	oscalJSON, err := json.MarshalIndent(model, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(outputFile, oscalJSON, 0600); err != nil {
		return err
	}

	fmt.Printf("Successfully wrote OSCAL content to %s\n", outputFile)
	return nil
}
