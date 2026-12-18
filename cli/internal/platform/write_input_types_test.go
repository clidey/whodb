// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

var updateWriteInputs = flag.Bool("update-write-inputs", false, "regenerate the named MCP write input types")

func TestNamedWriteInputTypes(t *testing.T) {
	body, err := os.ReadFile("../../../sdk/spec/platform-schema.graphql")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := gqlparser.LoadSchema(&ast.Source{Input: string(body)})
	if err != nil {
		t.Fatal(err)
	}
	got := WriteInputTypes{Fields: map[string]map[string]string{}, Objects: map[string]map[string]string{}, Enums: map[string][]string{}}
	var collect func(string)
	collect = func(name string) {
		def := schema.Types[name]
		if def == nil {
			t.Fatalf("missing schema type %s", name)
		}
		switch def.Kind {
		case ast.Enum:
			if _, ok := got.Enums[name]; !ok {
				for _, v := range def.EnumValues {
					got.Enums[name] = append(got.Enums[name], v.Name)
				}
			}
		case ast.InputObject:
			if _, ok := got.Objects[name]; ok {
				return
			}
			fields := map[string]string{}
			got.Objects[name] = fields
			for _, f := range def.Fields {
				fields[f.Name] = f.Type.String()
				collect(f.Type.Name())
			}
		}
	}
	for _, w := range NamedWrites() {
		if w.Existing {
			continue
		}
		s := w.Spec
		query := platformMutationSpecs[s.Mutation].Query
		if s.Mutation == "CreateEdgeSchedule" {
			query = edgeOfflineScheduleMutation.Query
		}
		doc, err := parser.ParseQuery(&ast.Source{Input: query})
		if err != nil {
			t.Fatal(err)
		}
		fields := map[string]string{}
		add := func(name string, typ *ast.Type, hasDefault bool) {
			identity := s.IdentityField
			if identity == "" {
				identity = "id"
			}
			if w.Kind == "create" && (s.Mutation == "SaveTransform" || s.Mutation == "SaveLineageProvider") && name == "id" {
				return
			}
			if s.InjectProjectID && name == "projectId" || s.NeedsID && name == identity {
				return
			}
			t := typ.String()
			if hasDefault || name == "orgId" && s.InjectOrgID {
				t = strings.TrimSuffix(t, "!")
			}
			fields[name] = t
			collect(typ.Name())
		}
		switch s.Mode {
		case GenericWriteModeInput:
			input := doc.Operations[0].VariableDefinitions.ForName("input")
			for _, f := range schema.Types[input.Type.Name()].Fields {
				add(f.Name, f.Type, f.DefaultValue != nil)
			}
		case GenericWriteModeDirect:
			for _, v := range doc.Operations[0].VariableDefinitions {
				add(v.Variable, v.Type, v.DefaultValue != nil)
			}
		case GenericWriteModeProjectIDName:
			fields["name"] = "String!"
		}
		if len(fields) > 0 {
			got.Fields[w.Key] = fields
		}
	}
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if *updateWriteInputs {
		if err := os.WriteFile("write_input_types.json", data, 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !bytes.Equal(data, writeInputData) {
		t.Fatal("write input types changed; run go generate ./internal/platform")
	}
}
