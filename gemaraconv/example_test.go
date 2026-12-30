package gemaraconv_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/gemaraproj/go-gemara"
	"github.com/gemaraproj/go-gemara/fetcher"
	"github.com/gemaraproj/go-gemara/gemaraconv"
)

// These examples mirror the "Converting to OSCAL" and "Converting to Markdown"
// sections of the README, so `go test` keeps those snippets compiling.

func ExampleControlCatalog() {
	ctx := context.Background()
	f := &fetcher.File{}

	catalog, err := gemara.Load[gemara.ControlCatalog](ctx, f, "../test-data/good-ccc.yaml")
	if err != nil {
		panic(err)
	}

	oscalCatalog, err := gemaraconv.ControlCatalog(*catalog).ToOSCAL()
	if err != nil {
		panic(err)
	}

	fmt.Println(oscalCatalog.Metadata.Title)
	// Output: FINOS Cloud Control Catalog
}

func ExampleGuidanceCatalog() {
	ctx := context.Background()
	f := &fetcher.File{}

	guidance, err := gemara.Load[gemara.GuidanceCatalog](ctx, f, "../test-data/good-aigf.yaml")
	if err != nil {
		panic(err)
	}

	_, oscalProfile, err := gemaraconv.GuidanceCatalog(*guidance).ToOSCAL("relative/path/to/catalog.json")
	if err != nil {
		panic(err)
	}

	fmt.Println(oscalProfile.Metadata.Title)
	// Output: AI Governance Framework
}

func ExampleCatalogToMarkdown() {
	ctx := context.Background()
	f := &fetcher.File{}

	catalog, err := gemara.Load[gemara.ControlCatalog](ctx, f, "../test-data/good-ccc.yaml")
	if err != nil {
		panic(err)
	}

	md, err := gemaraconv.CatalogToMarkdown(ctx, *catalog, gemaraconv.WithTOC(true))
	if err != nil {
		panic(err)
	}

	fmt.Println(strings.SplitN(string(md), "\n", 2)[0])
	// Output: # FINOS Cloud Control Catalog
}

func ExampleGuidanceToMarkdown() {
	ctx := context.Background()
	f := &fetcher.File{}

	guidance, err := gemara.Load[gemara.GuidanceCatalog](ctx, f, "../test-data/good-aigf.yaml")
	if err != nil {
		panic(err)
	}

	md, err := gemaraconv.GuidanceToMarkdown(ctx, *guidance)
	if err != nil {
		panic(err)
	}

	fmt.Println(strings.SplitN(string(md), "\n", 2)[0])
	// Output: # AI Governance Framework
}
