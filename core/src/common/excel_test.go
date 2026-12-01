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

package common

import (
	"testing"

	"github.com/clidey/whodb/core/src/source"
)

func TestExcelCellValue(t *testing.T) {
	cases := []struct {
		value string
		kind  source.CellKind
		want  any
	}{
		{"-1200.50", source.CellNumber, -1200.5},
		{"3", source.CellNumber, float64(3)},
		{"1.5e3", source.CellNumber, 1500.0},
		{"0.000000000000000123", source.CellNumber, 1.23e-16},
		{"123456789012345", source.CellNumber, 123456789012345.0},
		// More than 15 significant digits would be rounded by Excel.
		{"1234567890123456", source.CellNumber, "1234567890123456"},
		{"12345678901234.567", source.CellNumber, "12345678901234.567"},
		{"", source.CellNumber, ""},
		{"NaN", source.CellNumber, "NaN"},
		{"0x10", source.CellNumber, "0x10"},
		{"1e999", source.CellNumber, "1e999"},
		// A float column keeps its rounding digits: they are not data.
		{"0.3333333333333333", source.CellFloat, 0.3333333333333333},
		{"0.10000000149011612", source.CellLooseFloat, 0.10000000149011612},
		{"NaN", source.CellFloat, "NaN"},
		{"=cmd()", source.CellLooseFloat, "=cmd()"},
		// A loose number column holds text too; only numbers become numbers.
		{"42", source.CellLooseNumber, float64(42)},
		{"=cmd()", source.CellLooseNumber, "=cmd()"},
		{"42", source.CellText, "42"},
		{"1", source.CellOther, "1"},
	}
	for _, tc := range cases {
		if got := ExcelCellValue(tc.value, tc.kind); got != tc.want {
			t.Errorf("ExcelCellValue(%q, %v) = %#v, want %#v", tc.value, tc.kind, got, tc.want)
		}
	}
}

func TestEscapeFormulaRowGuardsLooseNumbers(t *testing.T) {
	row := []string{"=1", "=2", "-3", "=4"}
	kinds := []source.CellKind{source.CellText, source.CellLooseNumber, source.CellNumber, source.CellOther}
	got := EscapeFormulaRow(row, kinds)
	want := []string{"'=1", "'=2", "-3", "=4"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("EscapeFormulaRow = %q, want %q", got, want)
		}
	}
}
