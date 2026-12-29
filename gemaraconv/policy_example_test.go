// SPDX-License-Identifier: Apache-2.0

package gemaraconv_test

import (
	"context"
	"fmt"

	"github.com/gemaraproj/go-gemara"
	"github.com/gemaraproj/go-gemara/fetcher"
	"github.com/gemaraproj/go-gemara/gemaraconv"
)

// The policy's mapping references point at Gemara YAML. WithOSCALImports
// points each import at the OSCAL document converted from it instead.
func ExamplePolicyToOSCAL() {
	policy, err := gemara.Load[gemara.Policy](context.Background(), &fetcher.File{}, "../test-data/good-policy-imports.yaml")
	if err != nil {
		fmt.Println(err)
		return
	}

	profile, err := gemaraconv.PolicyToOSCAL(*policy, gemaraconv.WithOSCALImports(map[string]string{
		"ORG-BASELINE": "baseline-profile.json",
		"FINOS-CCC":    "ccc-catalog.json",
		"FINOS-AIR":    "air-catalog.json",
	}))
	if err != nil {
		fmt.Println(err)
		return
	}

	for _, imp := range profile.Imports {
		excluded := []string{}
		if imp.ExcludeControls != nil {
			for _, sel := range *imp.ExcludeControls {
				excluded = append(excluded, *sel.WithIds...)
			}
		}
		fmt.Println("import", imp.Href, "excluding", excluded)
	}
	for _, alt := range *profile.Modify.Alters {
		fmt.Println("alter", alt.ControlId)
	}
	// Output:
	// import baseline-profile.json excluding []
	// import ccc-catalog.json excluding [CCC.C09.TR03 CCC.C10]
	// import air-catalog.json excluding [air-det-015]
	// alter CCC.C01
	// alter CCC.C01.TR01
	// alter CCC.C06.TR01
	// alter CCC.C08
	// alter CCC.C08.TR02
	// alter air-prev-005
}
