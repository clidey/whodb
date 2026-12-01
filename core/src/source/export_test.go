/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package source

import (
	"reflect"
	"testing"
)

func TestColumnKindsFollowDeclaredCategories(t *testing.T) {
	metadata := &TypeSessionMetadata{
		AliasMap: map[string]string{"INT4": "INTEGER", "FLOAT8": "DOUBLE PRECISION"},
		TypeDefinitions: []TypeDefinition{
			{ID: "INTEGER", Category: TypeCategoryNumeric},
			{ID: "Int32", Category: TypeCategoryNumeric},
			{ID: "DOUBLE PRECISION", Category: TypeCategoryNumeric},
			{ID: "TIMESTAMP", Category: TypeCategoryDatetime},
			{ID: "BOOLEAN", Category: TypeCategoryBoolean},
			{ID: "TEXT", Category: TypeCategoryText},
			{ID: "String", Category: TypeCategoryText},
			{ID: "JSON", Category: TypeCategoryJSON},
		},
	}

	cases := map[string]CellKind{
		"INTEGER":                          CellNumber,
		"int4":                             CellNumber,
		"TIMESTAMP(6)":                     CellOther,
		"BOOLEAN":                          CellOther,
		"Nullable(Int32)":                  CellNumber,
		"DOUBLE PRECISION":                 CellFloat,
		"float8":                           CellFloat,
		"TEXT":                             CellText,
		"JSON":                             CellText,
		"LowCardinality(Nullable(String))": CellText,
		"Map(String, Int32)":               CellText,
		"SOMETHING_ELSE":                   CellText,
		"":                                 CellText,
	}
	for typeName, want := range cases {
		if got := ColumnKinds(metadata, []Column{{Type: typeName}})[0]; got != want {
			t.Errorf("ColumnKinds(%q) = %v, want %v", typeName, got, want)
		}
	}

	if got := ColumnKinds(nil, []Column{{Type: "INTEGER"}}); !reflect.DeepEqual(got, []CellKind{CellText}) {
		t.Fatalf("expected every column to be free text without metadata, got %v", got)
	}

	loose := *metadata
	loose.LooseColumnTypes = true
	got := ColumnKinds(&loose, []Column{{Type: "INTEGER"}, {Type: "DOUBLE PRECISION"}, {Type: "BOOLEAN"}, {Type: "TEXT"}})
	if want := []CellKind{CellLooseNumber, CellLooseFloat, CellText, CellText}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected a loosely typed source to trust no declared type but numbers, got %v", got)
	}
	for i, kind := range got {
		if !kind.FreeText() {
			t.Fatalf("expected column %d of a loosely typed source to stay guarded", i)
		}
	}
}

func TestExportSelectionColumnNames(t *testing.T) {
	rows := []map[string]any{{"b": 1, "a": 2}, {"c": 3}}

	declared := &ExportSelection{Columns: []Column{{Name: "c"}, {Name: "a"}}, Rows: rows}
	if got := declared.ColumnNames(); !reflect.DeepEqual(got, []string{"c", "a"}) {
		t.Fatalf("expected declared column order, got %v", got)
	}

	undeclared := &ExportSelection{Rows: rows}
	if got := undeclared.ColumnNames(); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("expected sorted row keys, got %v", got)
	}
}
