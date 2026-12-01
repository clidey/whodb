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
	"regexp"
	"strconv"
	"strings"

	"github.com/clidey/whodb/core/src/source"
)

// excelMaxDigits is how many significant digits an Excel number keeps.
const excelMaxDigits = 15

var plainNumber = regexp.MustCompile(`^-?(\d+)(?:\.(\d+))?(?:[eE][-+]?\d+)?$`)

// ExcelCellValue returns the value to write in an Excel cell: a number for a
// number column whose value reads as one without losing digits, else the text
// as is. A float column has no such limit, since its digits past the 15th are
// rounding noise. Spreadsheets never evaluate either, so neither needs a
// formula guard.
func ExcelCellValue(value string, kind source.CellKind) any {
	if !kind.Number() {
		return value
	}
	parts := plainNumber.FindStringSubmatch(value)
	if parts == nil {
		return value
	}
	significant := strings.TrimLeft(parts[1]+strings.TrimRight(parts[2], "0"), "0")
	if !kind.Float() && len(significant) > excelMaxDigits {
		return value
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return value
	}
	return number
}
