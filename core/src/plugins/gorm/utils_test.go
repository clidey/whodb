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

package gorm_plugin

import (
	"database/sql"
	"testing"

	"github.com/clidey/whodb/core/src/engine"
)

// newTestPlugin creates a GormPlugin suitable for unit testing.
// It uses the default GormPlugin implementations (no DB needed).
func newTestPlugin() *GormPlugin {
	p := &GormPlugin{}
	p.Type = engine.DatabaseType_Postgres // type doesn't matter for conversion tests
	p.GormPluginFunctions = p             // self-referencing so interface calls resolve to defaults
	return p
}

func TestConvertStringValue_NullableCaseInsensitive(t *testing.T) {
	p := newTestPlugin()

	tests := []struct {
		name       string
		value      string
		columnType string
		isNullable bool
		wantErr    bool
		checkVal   func(t *testing.T, val any)
	}{
		// NULLABLE() and LOWCARDINALITY() wrapper tests are in the ClickHouse plugin
		// test suite since those are ClickHouse-specific type encodings.
		{
			name:       "plain INT32 without nullable",
			value:      "42",
			columnType: "INT32",
			checkVal: func(t *testing.T, val any) {
				iv, ok := val.(int64)
				if !ok {
					t.Fatalf("expected int64, got %T", val)
				}
				if iv != 42 {
					t.Fatalf("expected 42, got %d", iv)
				}
			},
		},
		{
			name:       "empty value for nullable INTEGER via isNullable param",
			value:      "",
			columnType: "INTEGER",
			isNullable: true,
			checkVal: func(t *testing.T, val any) {
				nv, ok := val.(sql.NullInt64)
				if !ok {
					t.Fatalf("expected sql.NullInt64, got %T", val)
				}
				if nv.Valid {
					t.Fatalf("expected NullInt64 with Valid=false, got %+v", nv)
				}
			},
		},
		{
			name:       "empty value for non-nullable INTEGER errors",
			value:      "",
			columnType: "INTEGER",
			isNullable: false,
			wantErr:    true,
		},
		{
			name:       "empty value for nullable FLOAT via isNullable param",
			value:      "",
			columnType: "FLOAT",
			isNullable: true,
			checkVal: func(t *testing.T, val any) {
				nv, ok := val.(sql.NullFloat64)
				if !ok {
					t.Fatalf("expected sql.NullFloat64, got %T", val)
				}
				if nv.Valid {
					t.Fatalf("expected NullFloat64 with Valid=false, got %+v", nv)
				}
			},
		},
		{
			name:       "empty value for nullable TEXT via isNullable param",
			value:      "",
			columnType: "TEXT",
			isNullable: true,
			checkVal: func(t *testing.T, val any) {
				nv, ok := val.(sql.NullString)
				if !ok {
					t.Fatalf("expected sql.NullString, got %T", val)
				}
				if nv.Valid {
					t.Fatalf("expected NullString with Valid=false, got %+v", nv)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, err := p.ConvertStringValue(tt.value, tt.columnType, tt.isNullable)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr = %v", err, tt.wantErr)
			}
			if tt.checkVal != nil {
				tt.checkVal(t, val)
			}
		})
	}
}

func TestConvertStringValue_IntervalPassesThroughAsString(t *testing.T) {
	p := newTestPlugin()

	for _, columnType := range []string{"INTERVAL", "interval", "INTERVAL DAY TO SECOND"} {
		val, err := p.ConvertStringValue("1 day", columnType, false)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", columnType, err)
		}
		if val != "1 day" {
			t.Fatalf("%s: expected the interval text unchanged, got %#v", columnType, val)
		}
	}

	val, err := p.ConvertStringValue("1 day", "INTERVAL", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ns, ok := val.(sql.NullString); !ok || !ns.Valid || ns.String != "1 day" {
		t.Fatalf("expected a valid NullString, got %#v", val)
	}
}

func TestConvertArrayValue_NoInfiniteRecursion(t *testing.T) {
	p := newTestPlugin()

	// Array type handling is now in the ClickHouse plugin's ConvertStringValue.
	// This test verifies the base convertArrayValue helper still works correctly
	// when called directly (it's used by ClickHouse through embedding).
	tests := []struct {
		name       string
		value      string
		columnType string
		wantLen    int
		wantErr    bool
	}{
		{
			name:       "ARRAY(INT32) uppercase",
			value:      "[100, 200]",
			columnType: "ARRAY(INT32)",
			wantLen:    2,
		},
		{
			name:       "Array(Int32) mixed case",
			value:      "[1, 2, 3]",
			columnType: "Array(Int32)",
			wantLen:    3,
		},
		{
			name:       "ARRAY(INT32) empty",
			value:      "[]",
			columnType: "ARRAY(INT32)",
			wantLen:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, err := p.ConvertArrayValue(tt.value, tt.columnType)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr = %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			arr, ok := val.([]any)
			if !ok {
				t.Fatalf("expected []any, got %T", val)
			}
			if len(arr) != tt.wantLen {
				t.Fatalf("expected %d elements, got %d: %v", tt.wantLen, len(arr), arr)
			}
		})
	}
}
