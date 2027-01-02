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
	"slices"
	"strconv"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/plugins"
	queryast "github.com/clidey/whodb/core/src/query"
	"github.com/clidey/whodb/core/src/sqlident"
)

type whereTestPlugin struct {
	GormPlugin
	db *gorm.DB
}

func (p *whereTestPlugin) DB(_ *engine.PluginConfig) (*gorm.DB, error) {
	return p.db, nil
}

func (p *whereTestPlugin) GetSupportedOperators() map[string]string {
	return map[string]string{
		"=":           "=",
		"!=":          "!=",
		"<":           "<",
		">":           ">",
		"<=":          "<=",
		">=":          ">=",
		"IN":          "IN",
		"NOT IN":      "NOT IN",
		"BETWEEN":     "BETWEEN",
		"NOT BETWEEN": "NOT BETWEEN",
		"IS NULL":     "IS NULL",
		"IS NOT NULL": "IS NOT NULL",
	}
}

func newWhereTestFixture(t *testing.T) (*whereTestPlugin, *engine.PluginConfig) {
	t.Helper()

	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite test database: %v", err)
	}

	for _, stmt := range []string{
		`CREATE TABLE items (id INTEGER PRIMARY KEY, a INTEGER, b INTEGER, c INTEGER, d INTEGER, tag TEXT)`,
		`INSERT INTO items VALUES (1, 1, 0, 0, 0, 'alpha')`,
		`INSERT INTO items VALUES (2, 0, 1, 0, 0, 'beta')`,
		`INSERT INTO items VALUES (3, 1, 1, 0, 0, 'gamma')`,
		`INSERT INTO items VALUES (4, 1, 0, 1, 0, NULL)`,
		`INSERT INTO items VALUES (5, 0, 0, 1, 1, 'delta')`,
		`INSERT INTO items VALUES (6, 0, 1, 0, 1, 'alpha')`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("failed to seed items table: %v", err)
		}
	}

	plugin := &whereTestPlugin{db: db}
	plugin.Type = engine.DatabaseType_Postgres
	plugin.ConfigureIdentifierQuoting(sqlident.DoubleQuote)
	plugin.PluginFunctions = plugin
	plugin.GormPluginFunctions = plugin

	config := engine.NewPluginConfig(&engine.Credentials{
		Type:     string(engine.DatabaseType_Postgres),
		Database: dsn,
	})

	t.Cleanup(func() {
		plugins.RemoveConnection(config)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	return plugin, config
}

func whereAtom(key, op, value, colType string) *queryast.WhereCondition {
	return &queryast.WhereCondition{
		Type: queryast.WhereConditionTypeAtomic,
		Atomic: &queryast.AtomicWhereCondition{
			Key:        key,
			Operator:   op,
			Value:      value,
			ColumnType: colType,
		},
	}
}

func whereEq(key, value string) *queryast.WhereCondition {
	return whereAtom(key, "=", value, "INTEGER")
}

func whereAnd(children ...*queryast.WhereCondition) *queryast.WhereCondition {
	return &queryast.WhereCondition{
		Type: queryast.WhereConditionTypeAnd,
		And:  &queryast.OperationWhereCondition{Children: children},
	}
}

func whereOr(children ...*queryast.WhereCondition) *queryast.WhereCondition {
	return &queryast.WhereCondition{
		Type: queryast.WhereConditionTypeOr,
		Or:   &queryast.OperationWhereCondition{Children: children},
	}
}

func extractIDs(t *testing.T, result *engine.GetRowsResult) []int {
	t.Helper()

	ids := make([]int, 0, len(result.Rows))
	for _, row := range result.Rows {
		id, err := strconv.Atoi(row[0])
		if err != nil {
			t.Fatalf("failed to parse row id %q: %v", row[0], err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestGetRowsAndRowCountWhereOrConditions(t *testing.T) {
	plugin, config := newWhereTestFixture(t)
	sortByID := []*queryast.SortCondition{{Column: "id", Direction: queryast.SortDirectionAsc}}

	cases := []struct {
		name  string
		where *queryast.WhereCondition
		want  []int
	}{
		{
			name:  "top-level OR",
			where: whereOr(whereEq("a", "1"), whereEq("b", "1")),
			want:  []int{1, 2, 3, 4, 6},
		},
		{
			name:  "OR wrapping single-child AND (web UI shape)",
			where: whereOr(whereAnd(whereEq("a", "1")), whereEq("b", "1")),
			want:  []int{1, 2, 3, 4, 6},
		},
		{
			name:  "AND with trailing OR",
			where: whereAnd(whereEq("a", "1"), whereOr(whereEq("b", "1"), whereEq("c", "1"))),
			want:  []int{3, 4},
		},
		{
			name:  "AND with leading OR",
			where: whereAnd(whereOr(whereEq("a", "1"), whereEq("b", "1")), whereEq("c", "1")),
			want:  []int{4},
		},
		{
			name:  "AND with nested OR of AND (web UI mixed shape)",
			where: whereAnd(whereOr(whereAnd(whereEq("a", "1")), whereEq("b", "1")), whereEq("c", "1")),
			want:  []int{4},
		},
		{
			name:  "OR of AND groups",
			where: whereOr(whereAnd(whereEq("a", "1"), whereEq("b", "1")), whereAnd(whereEq("c", "1"), whereEq("d", "1"))),
			want:  []int{3, 5},
		},
		{
			name:  "AND of OR groups",
			where: whereAnd(whereOr(whereEq("a", "1"), whereEq("b", "1")), whereOr(whereEq("c", "1"), whereEq("d", "1"))),
			want:  []int{4, 6},
		},
		{
			name:  "AND wrapping OR of AND groups",
			where: whereAnd(whereEq("d", "0"), whereOr(whereAnd(whereEq("a", "1"), whereEq("b", "1")), whereAnd(whereEq("a", "1"), whereEq("c", "1")))),
			want:  []int{3, 4},
		},
		{
			name:  "OR with nested AND containing OR (left)",
			where: whereOr(whereAnd(whereOr(whereEq("a", "1"), whereEq("b", "1")), whereEq("c", "1")), whereEq("d", "1")),
			want:  []int{4, 5, 6},
		},
		{
			name:  "OR with nested AND containing OR (right)",
			where: whereOr(whereEq("d", "1"), whereAnd(whereOr(whereEq("a", "1"), whereEq("b", "1")), whereEq("c", "1"))),
			want:  []int{4, 5, 6},
		},
		{
			name:  "nested OR",
			where: whereOr(whereEq("a", "1"), whereOr(whereEq("b", "1"), whereEq("c", "1"))),
			want:  []int{1, 2, 3, 4, 5, 6},
		},
		{
			name:  "single-child OR inside AND",
			where: whereAnd(whereEq("a", "1"), whereOr(whereEq("b", "1"))),
			want:  []int{3},
		},
		{
			name:  "empty OR",
			where: whereOr(),
			want:  []int{1, 2, 3, 4, 5, 6},
		},
		{
			name:  "AND with empty OR",
			where: whereAnd(whereEq("a", "1"), whereOr()),
			want:  []int{1, 3, 4},
		},
		{
			name:  "OR skips nil and empty child groups",
			where: whereOr(nil, whereAnd(), whereEq("b", "1"), whereOr()),
			want:  []int{2, 3, 6},
		},
		{
			name: "OR with IN and IS NULL inside AND",
			where: whereAnd(
				whereEq("a", "1"),
				whereOr(
					whereAtom("tag", "IN", "alpha,gamma", "TEXT"),
					whereAtom("tag", "IS NULL", "", "TEXT"),
				),
			),
			want: []int{1, 3, 4},
		},
		{
			name: "OR with BETWEEN inside AND",
			where: whereAnd(
				whereEq("d", "0"),
				whereOr(
					whereAtom("id", "BETWEEN", "2,3", "INTEGER"),
					whereEq("c", "1"),
				),
			),
			want: []int{2, 3, 4},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := plugin.GetRows(config, &engine.GetRowsRequest{
				StorageUnit: "items",
				Where:       tc.where,
				Sort:        sortByID,
				PageSize:    10,
				PageOffset:  0,
			})
			if err != nil {
				t.Fatalf("GetRows returned error: %v", err)
			}

			gotIDs := extractIDs(t, result)
			if !slices.Equal(gotIDs, tc.want) {
				t.Errorf("GetRows IDs = %v, want %v", gotIDs, tc.want)
			}
			if result.TotalCount != int64(len(tc.want)) {
				t.Errorf("GetRows TotalCount = %d, want %d", result.TotalCount, len(tc.want))
			}

			rowCount, err := plugin.GetRowCount(config, "", "items", tc.where)
			if err != nil {
				t.Fatalf("GetRowCount returned error: %v", err)
			}
			if rowCount != int64(len(tc.want)) {
				t.Errorf("GetRowCount = %d, want %d", rowCount, len(tc.want))
			}
		})
	}
}

func TestGetRowsOrPaginationAndTotalCount(t *testing.T) {
	plugin, config := newWhereTestFixture(t)

	result, err := plugin.GetRows(config, &engine.GetRowsRequest{
		StorageUnit: "items",
		Where:       whereOr(whereEq("a", "1"), whereEq("b", "1")),
		Sort:        []*queryast.SortCondition{{Column: "id", Direction: queryast.SortDirectionAsc}},
		PageSize:    2,
		PageOffset:  1,
	})
	if err != nil {
		t.Fatalf("GetRows returned error: %v", err)
	}

	if got := extractIDs(t, result); !slices.Equal(got, []int{2, 3}) {
		t.Errorf("paginated IDs = %v, want [2 3]", got)
	}
	if result.TotalCount != 5 {
		t.Errorf("TotalCount = %d, want 5", result.TotalCount)
	}
}

func TestApplyWhereConditionsOrPropagatesChildError(t *testing.T) {
	plugin, _ := newWhereTestFixture(t)

	_, err := plugin.ApplyWhereConditions(
		plugin.db.Table("items"),
		whereOr(whereEq("a", "1"), whereAtom("b", "INVALID_OP", "1", "INTEGER")),
		nil,
	)
	if err == nil {
		t.Fatal("expected error for invalid operator inside OR condition, got nil")
	}
}
