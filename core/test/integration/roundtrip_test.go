//go:build integration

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

package integration

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"

	graph "github.com/clidey/whodb/core/graph"
	"github.com/clidey/whodb/core/src"
	"github.com/clidey/whodb/core/src/auth"
	"github.com/clidey/whodb/core/src/common"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/query"
	_ "github.com/clidey/whodb/core/src/source/adapters"
	"github.com/clidey/whodb/core/src/types"
)

func TestConnectorAvailability(t *testing.T) {
	for _, target := range targets {
		if !target.enabled {
			continue
		}
		t.Run(target.name, func(t *testing.T) {
			if ok := target.plugin.IsAvailable(context.Background(), target.config); !ok {
				t.Fatalf("plugin reported unavailable for %s", target.name)
			}
		})
	}
}

func TestSQLTypeRoundTrips(t *testing.T) {
	for _, target := range targets {
		meta := sessionMetadataForTarget(target)
		if meta == nil {
			continue
		}
		if target.plugin.Type == engine.DatabaseType_MongoDB || target.plugin.Type == engine.DatabaseType_ElasticSearch {
			continue
		}
		t.Run(target.name, func(t *testing.T) {
			pkType := primaryKeyType(target)
			pkValue := primaryKeyValue(target)
			for idx, td := range meta.TypeDefinitions {
				sample, ok, expected := sampleValue(engineTypeDefinition(td))
				if !ok {
					continue
				}
				if strings.Contains(td.ID, "SERIAL") {
					continue
				}
				table := fmt.Sprintf("intg_%s_%d", strings.ToLower(string(target.plugin.Type)), idx)
				fields := []engine.Record{
					{
						Key:   "id",
						Value: pkType,
						Extra: map[string]string{"Primary": "true", "Nullable": "false"},
					},
					{
						Key:   "val",
						Value: normalizeTypeForTest(target.plugin.Type, td.ID),
						Extra: map[string]string{
							"Primary":  "false",
							"Nullable": "false",
						},
					},
				}

				created, err := target.plugin.AddStorageUnit(target.config, target.schema, table, fields)
				if err != nil || !created {
					t.Skipf("skip type %s on %s: %v", td.ID, target.name, err)
					continue
				}
				defer target.plugin.RawExecute(target.config, fmt.Sprintf("DROP TABLE IF EXISTS %s.%s", target.schema, table))

				valRecord := []engine.Record{
					{Key: "id", Value: pkValue, Extra: map[string]string{"Type": pkType}},
					{Key: "val", Value: sample, Extra: map[string]string{"Type": td.ID}},
				}
				inserted, err := target.plugin.AddRow(target.config, target.schema, table, valRecord)
				if err != nil || !inserted {
					t.Fatalf("failed to insert sample for %s on %s: %v", td.ID, target.name, err)
				}

				rows, err := target.plugin.GetRows(target.config, &engine.GetRowsRequest{Schema: target.schema, StorageUnit: table, Sort: []*query.SortCondition{}, PageSize: 10})
				if err != nil {
					t.Fatalf("GetRows failed for %s on %s: %v", td.ID, target.name, err)
				}
				if len(rows.Rows) == 0 {
					t.Fatalf("expected at least one row for %s on %s", td.ID, target.name)
				}

				valIdx := 1
				if len(rows.Rows[0]) == 1 {
					valIdx = 0
				}
				got := rows.Rows[0][valIdx]
				if expected != "" {
					if !matchesExpectation(got, sample, expected) {
						t.Fatalf("round trip mismatch for %s on %s: got %s expected %s", td.ID, target.name, got, expected)
					}
				}

				// Update row and read again
				update := map[string]string{"id": pkValue, "val": sample}
				if _, err := target.plugin.UpdateStorageUnit(target.config, target.schema, table, update, []string{"val"}); err != nil {
					if strings.Contains(err.Error(), "WHERE conditions required") || strings.Contains(err.Error(), "no rows were updated") {
						t.Skipf("skipping update for %s on %s: %v", td.ID, target.name, err)
						return
					}
					t.Fatalf("update failed for %s on %s: %v", td.ID, target.name, err)
				}
			}
		})
	}
}

// normalizeTypeForTest adjusts type strings for integration portability (e.g., ClickHouse decimals require scale)
func normalizeTypeForTest(dbType engine.DatabaseType, typeID string) string {
	if dbType == engine.DatabaseType_ClickHouse {
		up := strings.ToUpper(typeID)
		switch {
		case strings.HasPrefix(up, "DECIMAL32"):
			return "Decimal32(2)"
		case strings.HasPrefix(up, "DECIMAL64"):
			return "Decimal64(2)"
		case strings.HasPrefix(up, "DECIMAL128"):
			return "Decimal128(2)"
		case strings.HasPrefix(up, "FIXEDSTRING"):
			return "FixedString(8)"
		}
		return typeID
	}
	if dbType == engine.DatabaseType_Postgres && strings.Contains(strings.ToUpper(typeID), "ARRAY") {
		return "INTEGER[]"
	}
	return typeID
}

func matchesExpectation(got string, sample string, expected string) bool {
	if expected == "" {
		return true
	}

	cleanMoney := func(s string) string {
		return strings.Map(func(r rune) rune {
			if (r >= '0' && r <= '9') || r == '.' || r == '-' {
				return r
			}
			return -1
		}, s)
	}

	if strings.ContainsAny(got, "$€£") {
		return cleanMoney(got) == cleanMoney(expected)
	}

	normalizeTime := func(s string) string {
		s = strings.ReplaceAll(s, "T", " ")
		s = strings.TrimSuffix(s, "Z")
		return s
	}
	if (strings.ContainsAny(expected, "T:") && (strings.Contains(expected, "-") || strings.Contains(got, "-"))) ||
		(strings.Contains(got, "T") && strings.Contains(expected, "-")) {
		return strings.Contains(normalizeTime(got), normalizeTime(expected))
	}

	if strings.Contains(expected, ":") && strings.Contains(got, ":") {
		trimSuffixes := func(s string) string {
			s = strings.SplitN(s, "+", 2)[0]
			s = strings.SplitN(s, "-", 2)[0]
			s = strings.TrimSpace(s)
			return s
		}
		gTrim := trimSuffixes(got)
		eTrim := trimSuffixes(expected)
		if gTrim == eTrim {
			return true
		}
	}

	if strings.HasPrefix(strings.TrimSpace(expected), "{") || strings.HasPrefix(strings.TrimSpace(expected), "[") {
		var expObj any
		var gotObj any
		if err := json.Unmarshal([]byte(expected), &expObj); err == nil && json.Unmarshal([]byte(got), &gotObj) == nil {
			return reflect.DeepEqual(expObj, gotObj)
		}
	}

	lowerGot := strings.ToLower(got)
	lowerExpected := strings.ToLower(expected)
	raw := strings.TrimPrefix(lowerGot, "0x")
	if decoded, err := hex.DecodeString(raw); err == nil {
		decoded = bytes.TrimRight(decoded, "\x00")
		decodedStr := strings.ToLower(string(decoded))
		expHex := strings.TrimPrefix(lowerExpected, "0x")
		if decodedStr == strings.ToLower(sample) || decodedStr == lowerExpected || hex.EncodeToString(decoded) == expHex {
			return true
		}
	}

	if lowerGot == lowerExpected || lowerGot == strings.ToLower(sample) {
		return true
	}

	return false
}

func TestMongoRoundTrip(t *testing.T) {
	var mongoTarget *target
	for i := range targets {
		if targets[i].plugin.Type == engine.DatabaseType_MongoDB {
			mongoTarget = &targets[i]
			break
		}
	}
	if mongoTarget == nil {
		t.Skip("mongo target not configured")
	}

	doc := map[string]any{"_id": "507f1f77bcf86cd799439011", "name": "integration", "count": 1}
	b, _ := json.Marshal(doc)
	ok, err := mongoTarget.plugin.AddRow(mongoTarget.config, mongoTarget.schema, "items", []engine.Record{
		{Key: "document", Value: string(b)},
	})
	if err != nil || !ok {
		t.Fatalf("failed to insert mongo doc: %v", err)
	}
	rows, err := mongoTarget.plugin.GetRows(mongoTarget.config, &engine.GetRowsRequest{Schema: mongoTarget.schema, StorageUnit: "items", Sort: []*query.SortCondition{}, PageSize: 10})
	if err != nil {
		t.Fatalf("mongo get rows failed: %v", err)
	}
	if len(rows.Rows) == 0 {
		t.Fatalf("expected rows from mongo collection")
	}
}

func TestElasticsearchAvailability(t *testing.T) {
	var esTarget *target
	for i := range targets {
		if targets[i].plugin.Type == engine.DatabaseType_ElasticSearch {
			esTarget = &targets[i]
			break
		}
	}
	if esTarget == nil {
		t.Skip("elasticsearch target not configured")
	}
	if !esTarget.plugin.IsAvailable(context.Background(), esTarget.config) {
		t.Fatalf("elasticsearch not available")
	}
}

func sampleValue(td engine.TypeDefinition) (string, bool, string) {
	switch td.Category {
	case engine.TypeCategoryNumeric:
		if strings.Contains(td.ID, "DECIMAL") || strings.Contains(td.ID, "NUMERIC") || strings.Contains(td.ID, "MONEY") {
			return "123.45", true, "123.45"
		}
		return "42", true, "42"
	case engine.TypeCategoryText:
		return "a", true, "a"
	case engine.TypeCategoryBinary:
		return "ab", true, "ab"
	case engine.TypeCategoryDatetime:
		switch strings.ToUpper(td.ID) {
		case "DATE", "DATE32":
			return "2024-01-02", true, "2024-01-02"
		case "TIME", "TIME WITH TIME ZONE":
			return "12:34:56", true, "12:34:56"
		case "YEAR":
			return "2024", true, "2024"
		case "INTERVAL":
			return "1 day", true, "1 day"
		default:
			return "2024-01-02 15:04:05", true, "2024-01-02 15:04:05"
		}
	case engine.TypeCategoryBoolean:
		return "true", true, "true"
	case engine.TypeCategoryJSON:
		return `{"key":"value"}`, true, `{"key":"value"}`
	case engine.TypeCategoryOther:
		if strings.Contains(strings.ToUpper(td.ID), "UUID") {
			return "00000000-0000-0000-0000-000000000001", true, "00000000-0000-0000-0000-000000000001"
		}
		if strings.Contains(strings.ToUpper(td.ID), "ARRAY") {
			return "{1,2,3}", true, "1"
		}
		return "", false, ""
	default:
		return "", false, ""
	}
}

func TestServerSmokeAgainstPostgres(t *testing.T) {
	var pgTarget *target
	for i := range targets {
		if targets[i].plugin.Type == engine.DatabaseType_Postgres {
			pgTarget = &targets[i]
			break
		}
	}
	if pgTarget == nil {
		t.Skip("postgres target not configured")
	}

	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	src.MainEngine.RegistryPlugin(pgTarget.plugin)
	t.Cleanup(func() { src.MainEngine = origEngine })

	profile := types.DatabaseCredentials{
		Type:     string(pgTarget.config.Credentials.Type),
		Hostname: pgTarget.config.Credentials.Hostname,
		Database: pgTarget.config.Credentials.Database,
		Username: pgTarget.config.Credentials.Username,
		Password: pgTarget.config.Credentials.Password,
		Port:     common.GetRecordValueOrDefault(pgTarget.config.Credentials.Advanced, "Port", ""),
	}
	src.MainEngine.AddLoginProfile(profile)

	// Start a minimal handler: use GraphQL server directly rather than full binary to avoid changing scripts
	srv := handler.NewDefaultServer(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}}))
	ctx := context.WithValue(context.Background(), auth.AuthKey_Source, src.GetSourceCredentials(profile))

	// simple AddSourceRow/SourceRows via GraphQL against live DB
	table := "intg_smoke"
	pkType := primaryKeyType(*pgTarget)
	pkValue := primaryKeyValue(*pgTarget)
	_, _ = pgTarget.plugin.RawExecute(pgTarget.config, fmt.Sprintf("DROP TABLE IF EXISTS %s.%s", pgTarget.schema, table))
	_, err := pgTarget.plugin.AddStorageUnit(pgTarget.config, pgTarget.schema, table, []engine.Record{
		{Key: "id", Value: pkType, Extra: map[string]string{"Primary": "true", "Nullable": "false"}},
	})
	if err != nil {
		t.Fatalf("failed to create table for smoke: %v", err)
	}

	graphAdd := fmt.Sprintf(`mutation($ref:SourceObjectRefInput!){ AddSourceRow(ref:$ref, values:[{Key:"id", Value:%q}]){Status}}`, pkValue)
	ref := map[string]any{"Kind": "Table", "Path": []string{pgTarget.config.Credentials.Database, pgTarget.schema, table}}
	body, _ := json.Marshal(map[string]any{
		"query":     graphAdd,
		"variables": map[string]any{"ref": ref},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBuffer(body))
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Status":true`) {
		t.Fatalf("graphql add row failed: %d %s", w.Code, w.Body.String())
	}

	graphRow := fmt.Sprintf(`query($ref:SourceObjectRefInput!){ SourceRows(ref:$ref, where:{Type:Atomic,Atomic:{Key:"id",Operator:"=",Value:%q,ColumnType:%q}}, sort:[{Column:"id", Direction:ASC}], pageSize:10, pageOffset:0){ Rows }}`, pkValue, strings.ToLower(pkType))
	body, _ = json.Marshal(map[string]any{
		"query":     graphRow,
		"variables": map[string]any{"ref": ref},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBuffer(body))
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), pkValue) {
		t.Fatalf("graphql row query failed: %d %s", w.Code, w.Body.String())
	}
}
