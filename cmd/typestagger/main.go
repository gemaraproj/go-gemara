package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"reflect"
	"slices"
	"strings"
)

func main() {
	filename := os.Args[1]
	if filename == "" {
		fmt.Println("Usage: go run cmd/typestagger/main.go <filename>")
		return
	}
	src, err := os.ReadFile(filename)
	if err != nil {
		panic(err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		panic(err)
	}

	structTypes := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if ts, ok := n.(*ast.TypeSpec); ok {
			if _, ok := ts.Type.(*ast.StructType); ok {
				structTypes[ts.Name.Name] = true
			}
		}
		return true
	})

	ast.Inspect(file, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return true
		}
		for _, field := range st.Fields.List {
			if field.Tag == nil {
				continue
			}
			tag := reflect.StructTag(strings.Trim(field.Tag.Value, "`"))
			jsonTag := tag.Get("json")
			if jsonTag == "" {
				continue
			}
			if tag.Get("yaml") != "" {
				continue // already has yaml tag
			}
			// encoding/json never treats a struct value as empty, so an unset
			// optional object would be written as a zero-value object. omitzero
			// leaves it out. goccy/go-yaml already omits a zero struct under
			// omitempty, so the yaml tag keeps the original options.
			jsonValue := jsonTag
			if ident, ok := field.Type.(*ast.Ident); ok && structTypes[ident.Name] {
				opts := strings.Split(jsonTag, ",")[1:]
				if slices.Contains(opts, "omitempty") && !slices.Contains(opts, "omitzero") {
					jsonValue += ",omitzero"
				}
			}
			// Compose new tag string
			tagParts := []string{}
			for _, part := range strings.Split(string(tag), " ") {
				if strings.HasPrefix(part, "yaml:") {
					continue
				}
				if strings.HasPrefix(part, "json:") {
					part = fmt.Sprintf(`json:"%s"`, jsonValue)
				}
				tagParts = append(tagParts, part)
			}
			tagParts = append(tagParts, fmt.Sprintf(`yaml:"%s"`, jsonTag))
			newTag := "`" + strings.Join(tagParts, " ") + "`"
			field.Tag.Value = newTag
		}
		return true
	})

	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, file); err != nil {
		panic(err)
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		panic(err)
	}

	if err := os.WriteFile(filename, formatted, 0644); err != nil {
		panic(err)
	}
	fmt.Println("YAML tags added to", filename)
}
