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
	"fmt"
	"sort"
	"strings"

	mapset "github.com/deckarep/golang-set/v3"
)

// CellKind says what an exported column holds. The zero value is free text.
type CellKind uint8

const (
	// CellText is free text, which CSV output guards against spreadsheet formulas.
	CellText CellKind = iota
	// CellNumber is a value of a declared number type.
	CellNumber
	// CellLooseNumber is a column declared as a number on a source whose
	// columns can store any value, so it may still hold text.
	CellLooseNumber
	// CellFloat is a value of a declared floating-point type, whose digits
	// past the 15th are rounding noise rather than data.
	CellFloat
	// CellLooseFloat is CellLooseNumber for a floating-point column.
	CellLooseFloat
	// CellOther is a date, time, boolean or other value produced by the source.
	CellOther
)

// FreeText reports whether a cell of this kind can hold text a spreadsheet
// would read as a formula.
func (k CellKind) FreeText() bool {
	return k == CellText || k == CellLooseNumber || k == CellLooseFloat
}

// Number reports whether a cell of this kind holds a number when its value
// reads as one.
func (k CellKind) Number() bool {
	return k == CellNumber || k == CellLooseNumber || k.Float()
}

// Float reports whether a cell of this kind holds a floating-point number.
func (k CellKind) Float() bool {
	return k == CellFloat || k == CellLooseFloat
}

// FloatTypes are the canonical floating-point type names. common.FloatTypes
// is this set; it lives here because common imports source.
var FloatTypes = mapset.NewSet(
	"REAL", "DOUBLE PRECISION",
	"FLOAT", "DOUBLE",
	"FLOAT32", "FLOAT64",
	"BINARY_FLOAT", "BINARY_DOUBLE",
)

// ExportWriter receives one exported row, header row first. kinds says what
// each cell holds; a nil kinds slice marks every cell as free text.
type ExportWriter func(row []string, kinds []CellKind) error

// ExportSelection is a set of grid rows to export instead of a whole object.
type ExportSelection struct {
	// Columns lists the grid's columns in display order, with the types the
	// grid showed for them.
	Columns []Column
	Rows    []map[string]any
}

// HasRows reports whether the selection names any rows; a nil selection has none.
func (s *ExportSelection) HasRows() bool {
	return s != nil && len(s.Rows) > 0
}

// ColumnNames returns the selection's columns in display order. Without
// declared columns it returns every key used by the rows, sorted, because the
// rows themselves carry no order.
func (s *ExportSelection) ColumnNames() []string {
	if len(s.Columns) > 0 {
		names := make([]string, len(s.Columns))
		for i, column := range s.Columns {
			names[i] = column.Name
		}
		return names
	}

	seen := map[string]bool{}
	names := []string{}
	for _, row := range s.Rows {
		for key := range row {
			if !seen[key] {
				seen[key] = true
				names = append(names, key)
			}
		}
	}
	sort.Strings(names)
	return names
}

// ColumnKinds reports, per column, what its values hold. A column is not free
// text only when its type is declared numeric, date/time or boolean: those
// values are produced by the source and cannot carry a formula. Undeclared
// types count as text so an unknown column is never left unguarded. On a
// source with loose column types a declared type does not constrain the
// stored value, so every column is text, except that a declared number column
// is a CellLooseNumber.
func ColumnKinds(metadata *TypeSessionMetadata, columns []Column) []CellKind {
	kinds := make([]CellKind, len(columns))
	for i, column := range columns {
		kinds[i] = columnKind(metadata, column.Type)
	}
	return kinds
}

func columnKind(metadata *TypeSessionMetadata, typeName string) CellKind {
	if metadata == nil {
		return CellText
	}

	base, parameters, parameterised := strings.Cut(typeName, "(")
	base = strings.ToUpper(strings.TrimSpace(base))
	if canonical, ok := metadata.AliasMap[base]; ok {
		base = strings.ToUpper(canonical)
	}

	for i := range metadata.TypeDefinitions {
		if strings.ToUpper(metadata.TypeDefinitions[i].ID) != base {
			continue
		}
		switch metadata.TypeDefinitions[i].Category {
		case TypeCategoryNumeric:
			float := FloatTypes.Contains(strings.ToUpper(metadata.TypeDefinitions[i].ID))
			switch {
			case metadata.LooseColumnTypes && float:
				return CellLooseFloat
			case metadata.LooseColumnTypes:
				return CellLooseNumber
			case float:
				return CellFloat
			}
			return CellNumber
		case TypeCategoryDatetime, TypeCategoryBoolean:
			if metadata.LooseColumnTypes {
				return CellText
			}
			return CellOther
		}
		return CellText
	}

	// An undeclared type that wraps one other type, such as Nullable(Int32),
	// holds only what the wrapped type can hold.
	if parameterised && strings.HasSuffix(parameters, ")") {
		return columnKind(metadata, strings.TrimSuffix(parameters, ")"))
	}
	return CellText
}

// Write emits the selection as a header row followed by its rows, with values
// exactly as the grid supplied them. kinds follows ExportWriter's contract.
func (s *ExportSelection) Write(writer ExportWriter, kinds []CellKind) error {
	names := s.ColumnNames()
	if err := writer(names, nil); err != nil {
		return fmt.Errorf("failed to write headers: %w", err)
	}

	for i, selected := range s.Rows {
		row := make([]string, len(names))
		for j, name := range names {
			switch value := selected[name].(type) {
			case nil:
			case string:
				row[j] = value
			default:
				row[j] = fmt.Sprint(value)
			}
		}
		if err := writer(row, kinds); err != nil {
			return fmt.Errorf("failed to write row %d: %w", i+1, err)
		}
	}
	return nil
}

// ColumnKinds reports what each of the selection's declared columns holds, or
// nil, marking every cell as free text, when the selection declares no columns.
func (s *ExportSelection) ColumnKinds(metadata *TypeSessionMetadata) []CellKind {
	if len(s.Columns) == 0 {
		return nil
	}
	return ColumnKinds(metadata, s.Columns)
}
