package graph

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/clidey/whodb/core/graph/model"
	"github.com/clidey/whodb/core/internal/testutil"
	"github.com/clidey/whodb/core/src"
	"github.com/clidey/whodb/core/src/auth"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/env"
	"github.com/clidey/whodb/core/src/mockdata"
	"github.com/clidey/whodb/core/src/query"
	"github.com/clidey/whodb/core/src/source"
)

func testMockDataContext() context.Context {
	return context.WithValue(context.Background(), auth.AuthKey_Source, &source.Credentials{
		SourceType: "Postgres",
		Values: map[string]string{
			"Database": "app",
		},
	})
}

func testMockDataRef(name string) *model.SourceObjectRefInput {
	return &model.SourceObjectRefInput{
		Kind: model.SourceObjectKindTable,
		Path: []string{"app", "public", name},
	}
}

func TestGenerateMockDataRejectsWhenNotAllowed(t *testing.T) {
	originalFlag := env.DisableMockDataGeneration
	t.Cleanup(func() { env.DisableMockDataGeneration = originalFlag })
	env.DisableMockDataGeneration = "*"

	r := &mutationResolver{}
	_, err := r.GenerateMockData(context.Background(), model.MockDataGenerationInput{
		Ref:               testMockDataRef("users"),
		RowCount:          10,
		Method:            "default",
		OverwriteExisting: false,
	})
	if err == nil {
		t.Fatalf("expected mock data generation to be rejected when disabled")
	}
}

func TestGenerateMockDataHandlesSchemaAndConstraintErrors(t *testing.T) {
	r := &mutationResolver{}
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	columnsCalled := false
	mock.GetColumnsForTableFunc = func(_ *engine.PluginConfig, _, _ string) ([]engine.Column, error) {
		columnsCalled = true
		return nil, errors.New("failed to fetch columns")
	}

	ctx := testMockDataContext()
	src.MainEngine = &engine.Engine{}
	src.MainEngine.RegistryPlugin(mock.AsPlugin())

	_, err := r.GenerateMockData(ctx, model.MockDataGenerationInput{
		Ref:               testMockDataRef("orders"),
		RowCount:          5,
		Method:            "default",
		OverwriteExisting: false,
	})
	if err == nil || !columnsCalled {
		t.Fatalf("expected error when GetColumnsForTable fails and function to be called")
	}
}

func TestGenerateMockDataSucceedsForNoSQLPlugin(t *testing.T) {
	r := &mutationResolver{}
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.GetColumnsForTableFunc = func(_ *engine.PluginConfig, _, _ string) ([]engine.Column, error) {
		return []engine.Column{{Name: "name", Type: "text"}}, nil
	}
	mock.GetColumnConstraintsFunc = func(*engine.PluginConfig, string, string) (map[string]map[string]any, error) {
		return map[string]map[string]any{
			"name": {"nullable": false},
		}, nil
	}

	bulkCalled := false
	mock.BulkAddRowsFunc = func(_ *engine.PluginConfig, _, _ string, rows [][]engine.Record) (bool, error) {
		bulkCalled = true
		if len(rows) != 2 {
			t.Fatalf("expected 2 rows, got %d", len(rows))
		}
		for i, row := range rows {
			if len(row) == 0 || row[0].Key != "name" {
				t.Fatalf("row %d: expected generated value for name column, got %#v", i, row)
			}
		}
		return true, nil
	}

	ctx := testMockDataContext()
	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	src.MainEngine.RegistryPlugin(mock.AsPlugin())
	t.Cleanup(func() { src.MainEngine = origEngine })

	status, err := r.GenerateMockData(ctx, model.MockDataGenerationInput{
		Ref:               testMockDataRef("orders"),
		RowCount:          2,
		Method:            "default",
		OverwriteExisting: false,
	})
	if err != nil {
		t.Fatalf("expected mock data generation to succeed, got %v", err)
	}
	if status == nil || status.AmountGenerated != 2 {
		t.Fatalf("expected two rows generated, got %#v", status)
	}
	if !bulkCalled {
		t.Fatalf("expected BulkAddRows to be called")
	}
}

func TestGenerateMockDataStopsWhenExceedingMax(t *testing.T) {
	r := &mutationResolver{}
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.GetColumnsForTableFunc = func(_ *engine.PluginConfig, _, _ string) ([]engine.Column, error) {
		return []engine.Column{{Name: "name", Type: "text"}}, nil
	}
	mock.GetColumnConstraintsFunc = func(*engine.PluginConfig, string, string) (map[string]map[string]any, error) {
		return map[string]map[string]any{}, nil
	}
	mock.BulkAddRowsFunc = func(_ *engine.PluginConfig, _, _ string, _ [][]engine.Record) (bool, error) { return true, nil }

	ctx := testMockDataContext()
	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	src.MainEngine.RegistryPlugin(mock.AsPlugin())
	t.Cleanup(func() { src.MainEngine = origEngine })

	_, err := r.GenerateMockData(ctx, model.MockDataGenerationInput{
		Ref:               testMockDataRef("orders"),
		RowCount:          mockdata.GetMockDataGenerationMaxRowCount() + 1,
		Method:            "default",
		OverwriteExisting: false,
	})
	if err == nil {
		t.Fatalf("expected error when requested rows exceed max limit")
	}
}

type transactionalMockDataPlugin struct{ *testutil.PluginMock }

func (*transactionalMockDataPlugin) ValidateMockDataOverwrite(*engine.PluginConfig, string, []string) error {
	return nil
}

func TestGenerateMockDataFailsWhenClearTableFails(t *testing.T) {
	r := &mutationResolver{}
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.GetColumnsForTableFunc = func(_ *engine.PluginConfig, _, _ string) ([]engine.Column, error) {
		return []engine.Column{{Name: "name", Type: "text"}}, nil
	}
	mock.GetColumnConstraintsFunc = func(*engine.PluginConfig, string, string) (map[string]map[string]any, error) {
		return map[string]map[string]any{}, nil
	}
	mock.WithTransactionFunc = func(_ *engine.PluginConfig, operation func(any) error) error {
		return operation("test transaction")
	}
	mock.GetGraphFunc = func(*engine.PluginConfig, string) ([]engine.GraphUnit, error) {
		return []engine.GraphUnit{{Unit: engine.StorageUnit{Name: "orders"}}}, nil
	}
	clearCalled := false
	mock.ClearTableDataFunc = func(config *engine.PluginConfig, _, _ string) (bool, error) {
		if config.Transaction != "test transaction" {
			t.Fatal("clear ran outside the transaction")
		}
		clearCalled = true
		return false, errors.New("clear failed")
	}
	mock.BulkAddRowsFunc = func(_ *engine.PluginConfig, _, _ string, rows [][]engine.Record) (bool, error) {
		return true, nil
	}

	ctx := testMockDataContext()
	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	definition := mock.AsPlugin()
	definition.PluginFunctions = &transactionalMockDataPlugin{mock}
	src.MainEngine.RegistryPlugin(definition)
	t.Cleanup(func() { src.MainEngine = origEngine })

	// Overwrite mode requires clearing the table first
	// If clear fails, the entire operation should fail to prevent duplicate data
	_, err := r.GenerateMockData(ctx, model.MockDataGenerationInput{
		Ref:               testMockDataRef("orders"),
		RowCount:          1,
		Method:            "default",
		OverwriteExisting: true,
	})
	if err == nil {
		t.Fatalf("expected error when clear fails in overwrite mode")
	}
	if !clearCalled {
		t.Fatalf("expected ClearTableData to be called")
	}
	if !strings.Contains(err.Error(), "clear") {
		t.Fatalf("expected error message to mention clear failure, got %v", err)
	}
}

func TestOverwriteRefusesShortDatabaseWrite(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType_Postgres)
	ctx := t.Context()
	config := &engine.PluginConfig{Context: ctx}
	mock.WithTransactionFunc = func(_ *engine.PluginConfig, operation func(any) error) error {
		return operation("outer transaction")
	}
	mock.GetGraphFunc = func(*engine.PluginConfig, string) ([]engine.GraphUnit, error) {
		return []engine.GraphUnit{{Unit: engine.StorageUnit{Name: "orders"}}}, nil
	}
	mock.GetColumnsForTableFunc = func(*engine.PluginConfig, string, string) ([]engine.Column, error) {
		return []engine.Column{{Name: "label", Type: "text"}}, nil
	}
	mock.ClearTableDataFunc = func(*engine.PluginConfig, string, string) (bool, error) { return true, nil }
	inserted := false
	mock.BulkAddRowsFunc = func(config *engine.PluginConfig, _, _ string, rows [][]engine.Record) (bool, error) {
		inserted = true
		if config.Context != ctx || config.Transaction != "outer transaction" || len(rows) != 2 {
			t.Fatalf("unexpected insert context, transaction, or row count")
		}
		return true, nil
	}
	mock.GetRowCountFunc = func(config *engine.PluginConfig, _, _ string, _ *query.WhereCondition) (int64, error) {
		if config.Transaction != "outer transaction" {
			t.Fatal("count ran outside the transaction")
		}
		if !inserted {
			return 0, nil
		}
		return 1, nil // A trigger silently discarded one replacement.
	}

	result, err := mockdata.NewGenerator(0).Generate(&transactionalMockDataPlugin{mock}, config, "public", "orders", 2, true)
	if result != nil || err == nil || !strings.Contains(err.Error(), "expected 2 replacement rows in orders, found 1") {
		t.Fatalf("expected a short replacement to abort the transaction, got result %v, error %v", result, err)
	}
}

func TestOverwriteRequiresTransactionBeforeClear(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType_Postgres)
	mock.ClearTableDataFunc = func(*engine.PluginConfig, string, string) (bool, error) {
		t.Fatal("clear ran without a transaction")
		return false, nil
	}
	_, err := mockdata.NewGenerator(0).Generate(&transactionalMockDataPlugin{mock}, &engine.PluginConfig{}, "public", "orders", 1, true)
	if err == nil || !strings.Contains(err.Error(), "does not support atomic") {
		t.Fatalf("expected nontransactional overwrite to be rejected, got %v", err)
	}
}

func TestOverwriteRejectsIncompleteClear(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType_Postgres)
	mock.WithTransactionFunc = func(_ *engine.PluginConfig, op func(any) error) error { return op("tx") }
	mock.GetGraphFunc = func(*engine.PluginConfig, string) ([]engine.GraphUnit, error) {
		return []engine.GraphUnit{{Unit: engine.StorageUnit{Name: "orders"}}}, nil
	}
	mock.ClearTableDataFunc = func(*engine.PluginConfig, string, string) (bool, error) { return true, nil }
	mock.GetRowCountFunc = func(*engine.PluginConfig, string, string, *query.WhereCondition) (int64, error) { return 1, nil }
	mock.BulkAddRowsFunc = func(*engine.PluginConfig, string, string, [][]engine.Record) (bool, error) {
		t.Fatal("replacement started before the original rows were cleared")
		return false, nil
	}
	_, err := mockdata.NewGenerator(0).Generate(&transactionalMockDataPlugin{mock}, &engine.PluginConfig{}, "public", "orders", 1, true)
	if err == nil || !strings.Contains(err.Error(), "still contains 1 rows after clear") {
		t.Fatalf("expected incomplete clear to abort, got %v", err)
	}
}
