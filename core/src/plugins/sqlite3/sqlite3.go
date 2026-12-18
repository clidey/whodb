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

package sqlite3

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"gorm.io/gorm"

	"github.com/clidey/whodb/core/src/common"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/env"
	"github.com/clidey/whodb/core/src/log"
	"github.com/clidey/whodb/core/src/plugins"
	gorm_plugin "github.com/clidey/whodb/core/src/plugins/gorm"
	queryast "github.com/clidey/whodb/core/src/query"
	sourcecatalogspecs "github.com/clidey/whodb/core/src/sourcecatalog/specs"
	"github.com/clidey/whodb/core/src/sqlident"
)

// CreateSQLBuilder creates a SQLite-specific SQL builder.
func (p *Sqlite3Plugin) CreateSQLBuilder(db *gorm.DB) gorm_plugin.SQLBuilderInterface {
	return NewSQLiteSQLBuilder(db, p)
}

var (
	supportedOperators = sourcecatalogspecs.SQLiteSupportedOperators
)

type Sqlite3Plugin struct {
	gorm_plugin.GormPlugin
	strictTableCache map[string]bool
	cacheMutex       sync.RWMutex
}

// SetTransactionReadOnly enforces SQLite read-only execution on the transaction's
// pinned connection. The sqlite3 driver ignores sql.TxOptions.ReadOnly.
func (p *Sqlite3Plugin) SetTransactionReadOnly(tx *gorm.DB, readOnly bool) error {
	value := "OFF"
	if readOnly {
		value = "ON"
	}
	return tx.Exec("PRAGMA query_only = " + value).Error
}

func (p *Sqlite3Plugin) GetSupportedOperators() map[string]string {
	return supportedOperators
}

func (p *Sqlite3Plugin) GetAllSchemasQuery() string {
	return ""
}

func (p *Sqlite3Plugin) FormTableName(schema string, storageUnit string) string {
	return storageUnit
}

// GetLastInsertID returns the most recently auto-generated ID using SQLite's last_insert_rowid().
func (p *Sqlite3Plugin) GetLastInsertID(db *gorm.DB) (int64, error) {
	var id int64
	if err := db.Raw("SELECT last_insert_rowid()").Scan(&id).Error; err != nil {
		return 0, err
	}
	return id, nil
}

func (p *Sqlite3Plugin) GetDatabases(config *engine.PluginConfig) ([]string, error) {
	if env.GetIsLocalMode() {
		return []string{}, nil
	}

	directory := getDefaultDirectory()
	entries, err := os.ReadDir(directory)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}

	var databases []string
	for _, e := range entries {
		databases = append(databases, e.Name())
	}

	return databases, nil
}

func (p *Sqlite3Plugin) GetAllSchemas(config *engine.PluginConfig) ([]string, error) {
	return nil, errors.ErrUnsupported
}

func (p *Sqlite3Plugin) GetTableInfoQuery() string {
	return `
		SELECT
			name AS table_name,
			type AS table_type
		FROM
			sqlite_master
		WHERE
			type='table' AND name NOT LIKE 'sqlite_%'
	`
}

func (p *Sqlite3Plugin) GetStorageUnitExistsQuery() string {
	// First param is schema (ignored for SQLite), second is table name
	// LENGTH(IFNULL(?, '')) >= 0 always evaluates to true, consuming the schema param
	return `SELECT LENGTH(IFNULL(?, '')) >= 0 AND EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name = ?)`
}

// IsTableStrict checks if a table is STRICT using PRAGMA table_list
// Returns false if detection fails or SQLite version doesn't support STRICT tables
func (p *Sqlite3Plugin) IsTableStrict(db *gorm.DB, tableName string) bool {
	// Check cache first
	p.cacheMutex.RLock()
	if p.strictTableCache != nil {
		if isStrict, exists := p.strictTableCache[tableName]; exists {
			p.cacheMutex.RUnlock()
			return isStrict
		}
	}
	p.cacheMutex.RUnlock()

	// Query PRAGMA table_list to check if table is STRICT
	// The strict column is available in SQLite 3.37.0+
	var strict int
	err := db.Raw("SELECT strict FROM pragma_table_list WHERE name = ?", tableName).Scan(&strict).Error

	// If error or no result, assume non-STRICT for backward compatibility
	isStrict := err == nil && strict == 1

	// Cache the result
	p.cacheMutex.Lock()
	if p.strictTableCache == nil {
		p.strictTableCache = make(map[string]bool)
	}
	p.strictTableCache[tableName] = isStrict
	p.cacheMutex.Unlock()

	return isStrict
}

func (p *Sqlite3Plugin) GetPlaceholder(index int) string {
	return "?"
}

// getColumnsViaPragma retrieves column information using PRAGMA table_info directly.
// This bypasses GORM's DDL parser which fails on Unicode table/column names because
// its regex uses \w (ASCII-only in Go).
func (p *Sqlite3Plugin) getColumnsViaPragma(db *gorm.DB, storageUnit string) ([]engine.Column, error) {
	builder, ok := p.CreateSQLBuilder(db).(*SQLiteSQLBuilder)
	if !ok {
		return nil, errors.New("failed to create SQLite SQL builder")
	}

	tableInfoQuery, err := builder.PragmaQuery("table_info", storageUnit)
	if err != nil {
		return nil, err
	}

	rows, err := db.Raw(tableInfoQuery).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var columns []engine.Column

	for rows.Next() {
		var cid int
		var name string
		var dataType string
		var notNull int
		var dfltValue any
		var pk int

		if err := rows.Scan(&cid, &name, &dataType, &notNull, &dfltValue, &pk); err != nil {
			continue
		}

		normalizedType := p.NormalizeType(strings.ToUpper(dataType))
		col := engine.Column{
			Name:       name,
			Type:       normalizedType,
			IsNullable: notNull == 0,
			IsPrimary:  pk > 0,
		}
		columns = append(columns, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Enrich with foreign key relationships using the provided db connection directly
	escapedTable := strings.ReplaceAll(storageUnit, "'", "''")
	fkQuery := fmt.Sprintf("PRAGMA foreign_key_list('%s')", escapedTable)
	fkRows, fkErr := db.Raw(fkQuery).Rows()
	if fkErr == nil {
		defer func() { _ = fkRows.Close() }()
		for fkRows.Next() {
			var id, seq int
			var table, from, to, onUpdate, onDelete, match string
			if err := fkRows.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
				continue
			}
			for i := range columns {
				if columns[i].Name == from {
					columns[i].IsForeignKey = true
					columns[i].ReferencedTable = &table
					columns[i].ReferencedColumn = &to
					break
				}
			}
		}
		if fkRows.Err() != nil {
			return nil, fkRows.Err()
		}
	}

	return columns, nil
}

// GetColumnsForTable uses PRAGMA table_info directly instead of GORM's DDL parser,
// which fails on Unicode table/column names due to ASCII-only regex.
func (p *Sqlite3Plugin) GetColumnsForTable(config *engine.PluginConfig, schema, storageUnit string) ([]engine.Column, error) {
	return plugins.WithConnection(config, p.DB, func(db *gorm.DB) ([]engine.Column, error) {
		return p.getColumnsViaPragma(db, storageUnit)
	})
}

// MarkGeneratedColumns detects SQLite auto-increment (INTEGER PRIMARY KEY) and
// generated columns (via PRAGMA table_xinfo hidden flags).
func (p *Sqlite3Plugin) MarkGeneratedColumns(config *engine.PluginConfig, schema string, storageUnit string, columns []engine.Column) error {
	_, err := plugins.WithConnection(config, p.DB, func(db *gorm.DB) (bool, error) {
		builder, ok := p.CreateSQLBuilder(db).(*SQLiteSQLBuilder)
		if !ok {
			return false, errors.New("failed to create SQLite SQL builder")
		}

		// Detect auto-increment: SQLite INTEGER PRIMARY KEY with a single PK column
		// We need PK column types from table_info
		tableInfoQuery, err := builder.PragmaQuery("table_info", storageUnit)
		if err != nil {
			return false, err
		}
		rows, err := db.Raw(tableInfoQuery).Rows()
		if err != nil {
			return false, err
		}
		defer func() { _ = rows.Close() }()

		pkColTypes := make(map[string]string)
		for rows.Next() {
			var cid int
			var name, dataType string
			var notNull int
			var dfltValue any
			var pk int
			if err := rows.Scan(&cid, &name, &dataType, &notNull, &dfltValue, &pk); err != nil {
				continue
			}
			if pk > 0 {
				pkColTypes[name] = strings.ToUpper(dataType)
			}
		}

		if err := rows.Err(); err != nil {
			return false, err
		}

		if len(pkColTypes) == 1 {
			for i := range columns {
				if columns[i].IsPrimary {
					pkType := pkColTypes[columns[i].Name]
					colType := strings.ToUpper(columns[i].Type)
					if pkType == "INTEGER" || colType == "INTEGER" {
						columns[i].IsAutoIncrement = true
					}
				}
			}
		}

		// Detect generated columns via table_xinfo
		tableXInfoQuery, err := builder.PragmaQuery("table_xinfo", storageUnit)
		if err != nil {
			return true, nil
		}
		xrows, xerr := db.Raw(tableXInfoQuery).Rows()
		if xerr != nil {
			return true, nil
		}
		defer func() { _ = xrows.Close() }()
		for xrows.Next() {
			var cid int
			var name, dataType string
			var notNull int
			var dfltValue any
			var pk, hidden int

			if err := xrows.Scan(&cid, &name, &dataType, &notNull, &dfltValue, &pk, &hidden); err != nil {
				continue
			}

			if hidden == 2 || hidden == 3 {
				for i := range columns {
					if columns[i].Name == name {
						columns[i].IsComputed = true
						break
					}
				}
			}
		}
		if xrows.Err() != nil {
			return false, xrows.Err()
		}

		return true, nil
	})
	return err
}

// GetColumnTypes uses PRAGMA table_info directly instead of GORM's DDL parser.
func (p *Sqlite3Plugin) GetColumnTypes(db *gorm.DB, schema, tableName string) (map[string]gorm_plugin.ColumnTypeInfo, error) {
	cols, err := p.getColumnsViaPragma(db, tableName)
	if err != nil {
		return nil, err
	}
	columnTypes := make(map[string]gorm_plugin.ColumnTypeInfo, len(cols))
	for _, col := range cols {
		columnTypes[col.Name] = gorm_plugin.ColumnTypeInfo{
			Type:       col.Type,
			IsNullable: col.IsNullable,
		}
	}
	return columnTypes, nil
}

// GetOrderedColumnsWithTypes uses PRAGMA table_info directly instead of GORM's DDL parser.
func (p *Sqlite3Plugin) GetOrderedColumnsWithTypes(db *gorm.DB, schema, tableName string) ([]engine.Column, map[string]gorm_plugin.ColumnTypeInfo, error) {
	cols, err := p.getColumnsViaPragma(db, tableName)
	if err != nil {
		return nil, nil, err
	}
	types := make(map[string]gorm_plugin.ColumnTypeInfo, len(cols))
	for _, col := range cols {
		types[col.Name] = gorm_plugin.ColumnTypeInfo{
			Type:       col.Type,
			IsNullable: col.IsNullable,
		}
	}
	return cols, types, nil
}

func (p *Sqlite3Plugin) GetTableNameAndAttributes(rows *sql.Rows) (string, []engine.Record) {
	var tableName, tableType string
	if err := rows.Scan(&tableName, &tableType); err != nil {
		log.WithError(err).Error("Failed to scan SQLite table information from rows")
		return "", nil
	}

	attributes := []engine.Record{
		{Key: "Type", Value: tableType},
	}

	return tableName, attributes
}

// GetRows overrides the base GORM implementation to handle SQLite datetime quirks
func (p *Sqlite3Plugin) GetRows(config *engine.PluginConfig, req *engine.GetRowsRequest) (*engine.GetRowsResult, error) {
	schema, storageUnit := req.Schema, req.StorageUnit
	where, sort, pageSize, pageOffset := req.Where, req.Sort, req.PageSize, req.PageOffset
	return plugins.WithConnection(config, p.DB, func(db *gorm.DB) (*engine.GetRowsResult, error) {
		builder := gorm_plugin.NewSQLBuilder(db, p)

		// Start count query in a separate goroutine for parallel execution
		var totalCount int64
		countDone := make(chan error, 1)
		go func() {
			columnTypes, _ := p.GetColumnTypes(db, schema, storageUnit)
			// codeql[go/sql-injection]: table name validated by StorageUnitExists before reaching this code
			countQuery := builder.GetTableQuery("", storageUnit)
			var err error
			countQuery, err = p.ApplyWhereConditions(countQuery, where, columnTypes)
			if err != nil {
				countDone <- err
				return
			}
			countDone <- countQuery.Count(&totalCount).Error
		}()

		// Check if table is STRICT
		isStrict := p.IsTableStrict(db, storageUnit)

		var result *engine.GetRowsResult

		// For STRICT tables, delegate to parent GORM implementation without CAST
		if isStrict {
			// codeql[go/sql-injection]: table name validated by StorageUnitExists before reaching this code
			query := builder.GetTableQuery("", storageUnit)

			// Get column types for WHERE conditions
			columnTypes, _ := p.GetColumnTypes(db, schema, storageUnit)

			query, err := p.ApplyWhereConditions(query, where, columnTypes)
			if err != nil {
				log.WithError(err).Error("Failed to apply where conditions for STRICT table " + storageUnit)
				return nil, err
			}

			// Apply sorting
			if len(sort) > 0 {
				sortList := make([]plugins.Sort, len(sort))
				for i, s := range sort {
					sortList[i] = plugins.Sort{Column: s.Column, Direction: plugins.Down}
					if s.Direction == queryast.SortDirectionAsc {
						sortList[i].Direction = plugins.Up
					}
				}
				query = builder.BuildOrderBy(query, sortList)
			} else {
				if orderBy := p.GormPluginFunctions.GetRowsOrderBy(db, schema, storageUnit); orderBy != "" {
					query = query.Order(orderBy)
				}
			}

			// pageSize <= 0 means fetch all rows, as in the shared GORM GetRows
			if pageSize > 0 {
				query = query.Limit(pageSize).Offset(pageOffset)
			}

			rows, err := query.Rows() //nolint:rowserrcheck
			if err != nil {
				log.WithError(err).Error("Failed to execute SQLite rows query for STRICT table " + storageUnit)
				return nil, err
			}
			defer func() { _ = rows.Close() }()

			// Use parent's ConvertRawToRows for STRICT tables
			result, err = p.GormPlugin.ConvertRawToRows(rows)
			if err != nil {
				return nil, err
			}
		} else {
			// For non-STRICT tables, use custom handling with CAST for date/time types
			orderedColumns, columnTypes, err := p.GetOrderedColumnsWithTypes(db, schema, storageUnit)
			if err != nil {
				log.WithError(err).Error(fmt.Sprintf("Failed to get column types for table %s.%s", schema, storageUnit))
				return nil, err
			}

			selects := make([]string, 0, len(orderedColumns))
			for _, col := range orderedColumns {
				upper := strings.ToUpper(col.Type)
				// Only apply CAST for non-STRICT tables
				if upper == "DATE" || upper == "DATETIME" || upper == "TIMESTAMP" {
					selects = append(selects, fmt.Sprintf("CAST(%s AS TEXT) AS %s", builder.QuoteIdentifier(col.Name), builder.QuoteIdentifier(col.Name)))
				} else {
					selects = append(selects, builder.QuoteIdentifier(col.Name))
				}
			}

			// codeql[go/sql-injection]: table name validated by StorageUnitExists before reaching this code
			query := builder.GetTableQuery("", storageUnit).Select(selects)

			query, err = p.ApplyWhereConditions(query, where, columnTypes)
			if err != nil {
				log.WithError(err).Error(fmt.Sprintf("Failed to apply where conditions for table %s.%s", schema, storageUnit))
				return nil, err
			}

			// Sorting
			if len(sort) > 0 {
				sortList := make([]plugins.Sort, len(sort))
				for i, s := range sort {
					sortList[i] = plugins.Sort{Column: s.Column, Direction: plugins.Down}
					if s.Direction == queryast.SortDirectionAsc {
						sortList[i].Direction = plugins.Up
					}
				}
				query = builder.BuildOrderBy(query, sortList)
			} else {
				if orderBy := p.GormPluginFunctions.GetRowsOrderBy(db, schema, storageUnit); orderBy != "" {
					query = query.Order(orderBy)
				}
			}

			// pageSize <= 0 means fetch all rows, as in the shared GORM GetRows
			if pageSize > 0 {
				query = query.Limit(pageSize).Offset(pageOffset)
			}

			rows, err := query.Rows()
			if err != nil {
				log.WithError(err).Error(fmt.Sprintf("Failed to execute SQLite rows query for table %s.%s", schema, storageUnit))
				return nil, err
			}
			defer func() { _ = rows.Close() }()

			result, err = p.ConvertRawToRows(rows) //nolint:rowserrcheck
			if err != nil {
				return nil, err
			}

			// Overlay schema types from PRAGMA table_info onto result columns,
			// since CAST expressions lose the declared column type in the result set
			schemaTypeMap := make(map[string]string, len(orderedColumns))
			for _, col := range orderedColumns {
				schemaTypeMap[col.Name] = col.Type
			}
			for i, col := range result.Columns {
				if schemaType, ok := schemaTypeMap[col.Name]; ok && col.Type == "" {
					result.Columns[i].Type = schemaType
				}
			}
		}

		// Wait for count query to complete and set TotalCount
		if countErr := <-countDone; countErr != nil {
			log.WithError(countErr).Warn("Failed to get row count for table " + storageUnit)
		} else {
			result.TotalCount = totalCount
		}

		return result, nil
	})
}

func (p *Sqlite3Plugin) executeRawSQL(config *engine.PluginConfig, query string, params ...any) (*engine.GetRowsResult, error) {
	if config != nil && config.ReadOnly {
		protected, err := plugins.ReadOnlyConfig(config, query)
		if err != nil {
			return nil, err
		}
		config = protected
	}

	return plugins.WithConnection(config, p.DB, func(db *gorm.DB) (*engine.GetRowsResult, error) {
		if config != nil && config.ReadOnly {
			tx := db.Begin(&sql.TxOptions{ReadOnly: true})
			if tx.Error != nil {
				return nil, tx.Error
			}
			defer func() { _ = tx.Rollback().Error }()
			if !IsSampleDatabase(config.Credentials.Database) {
				if err := p.SetTransactionReadOnly(tx, true); err != nil {
					return nil, err
				}
				defer func() { _ = p.SetTransactionReadOnly(tx, false) }()
			}
			db = tx
		}

		// For multi-statement scripts, use the underlying *sql.DB directly
		// SQLite's driver supports multi-statement with Exec()
		if config != nil && config.MultiStatement {
			if config.ReadOnly {
				// codeql[go/sql-injection]: RawExecute intentionally runs user-authored SQL against a mode=ro SQLite connection.
				if err := db.Exec(query).Error; err != nil {
					return nil, err
				}
				return &engine.GetRowsResult{Columns: []engine.Column{}, Rows: [][]string{}}, nil
			}
			sqlDB, err := db.DB()
			if err != nil {
				return nil, err
			}
			// codeql[go/sql-injection]: RawExecute intentionally runs user-authored SQL from the query editor/import flow.
			_, err = sqlDB.ExecContext(config.OperationContext(), query)
			if err != nil {
				return nil, err
			}
			return &engine.GetRowsResult{
				Columns: []engine.Column{},
				Rows:    [][]string{},
			}, nil
		}

		// codeql[go/sql-injection]: RawExecute intentionally runs user-authored SQL from the query editor/import flow.
		rows, err := db.Raw(query, params...).Rows() //nolint:rowserrcheck
		if err != nil {
			return nil, err
		}

		// Detect datetime columns that go-sqlite3 auto-parses into time.Time.
		// The driver silently destroys non-datetime text in these columns
		// (returns zero time.Time instead of the original string on parse failure).
		columnTypes, err := rows.ColumnTypes()
		if err != nil {
			_ = rows.Close()
			return nil, err
		}

		var datetimeIndexes []int
		for i, ct := range columnTypes {
			switch strings.ToUpper(ct.DatabaseTypeName()) {
			case "DATE", "DATETIME", "TIMESTAMP":
				datetimeIndexes = append(datetimeIndexes, i)
			}
		}

		// No datetime columns — use the base ConvertRawToRows directly
		if len(datetimeIndexes) == 0 {
			defer func() { _ = rows.Close() }()
			return p.GormPlugin.ConvertRawToRows(rows) //nolint:rowserrcheck
		}

		// Save column names and original types before closing first result set
		columns, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		origTypes := make([]string, len(columnTypes))
		for i, ct := range columnTypes {
			origTypes[i] = ct.DatabaseTypeName()
		}
		_ = rows.Close()

		// Re-execute with CAST(col AS TEXT) for datetime columns to bypass
		// go-sqlite3's datetime parsing. CAST expressions have no declared type
		// (sqlite3_column_decltype returns NULL), so the driver returns raw strings.
		// This is the same technique used in GetRows for non-STRICT tables.
		builder := gorm_plugin.NewSQLBuilder(db, p)
		dtSet := make(map[int]bool, len(datetimeIndexes))
		for _, idx := range datetimeIndexes {
			dtSet[idx] = true
		}
		selects := make([]string, len(columns))
		for i, col := range columns {
			quoted := builder.QuoteIdentifier(col)
			if dtSet[i] {
				selects[i] = fmt.Sprintf("CAST(%s AS TEXT) AS %s", quoted, quoted)
			} else {
				selects[i] = quoted
			}
		}
		castQuery := fmt.Sprintf("SELECT %s FROM (%s)", strings.Join(selects, ", "), trimRawSQLiteSubquery(query))

		castRows, err := db.Raw(castQuery, params...).Rows() //nolint:rowserrcheck
		if err != nil {
			return nil, err
		}
		defer func() { _ = castRows.Close() }()

		result, err := p.GormPlugin.ConvertRawToRows(castRows)
		if err != nil {
			return nil, err
		}

		// Restore original column types that were lost by the CAST expressions
		for i, origType := range origTypes {
			if i < len(result.Columns) {
				result.Columns[i].Type = origType
			}
		}

		return result, nil
	})
}

func (p *Sqlite3Plugin) RawExecute(config *engine.PluginConfig, query string, params ...any) (*engine.GetRowsResult, error) {
	return p.executeRawSQL(config, query, params...)
}

// StreamRawExecute streams a SQLite raw query row by row while preserving
// datetime text values that the driver would otherwise coerce to zero time.
func (p *Sqlite3Plugin) StreamRawExecute(config *engine.PluginConfig, query string, writer engine.QueryStreamWriter, params ...any) error {
	if config != nil && config.MultiStatement {
		return engine.ErrMultiStatementUnsupported
	}

	_, err := plugins.WithConnection(config, p.DB, func(db *gorm.DB) (bool, error) {
		// codeql[go/sql-injection]: StreamRawExecute intentionally runs user-authored SQL from the query editor/import flow.
		rows, err := db.Raw(query, params...).Rows()
		if err != nil {
			return false, err
		}

		columnTypes, err := rows.ColumnTypes()
		if err != nil {
			_ = rows.Close()
			return false, err
		}

		var datetimeIndexes []int
		for i, ct := range columnTypes {
			switch strings.ToUpper(ct.DatabaseTypeName()) {
			case "DATE", "DATETIME", "TIMESTAMP":
				datetimeIndexes = append(datetimeIndexes, i)
			}
		}

		if len(datetimeIndexes) == 0 {
			defer func() { _ = rows.Close() }()
			if err := p.streamSQLiteRows(rows, writer); err != nil {
				return false, err
			}
			return true, nil
		}

		columns, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			return false, err
		}
		origTypes := make([]string, len(columnTypes))
		for i, ct := range columnTypes {
			origTypes[i] = ct.DatabaseTypeName()
		}
		_ = rows.Close()

		builder := gorm_plugin.NewSQLBuilder(db, p)
		dtSet := make(map[int]bool, len(datetimeIndexes))
		for _, idx := range datetimeIndexes {
			dtSet[idx] = true
		}
		selects := make([]string, len(columns))
		for i, col := range columns {
			quoted := builder.QuoteIdentifier(col)
			if dtSet[i] {
				selects[i] = fmt.Sprintf("CAST(%s AS TEXT) AS %s", quoted, quoted)
			} else {
				selects[i] = quoted
			}
		}
		castQuery := fmt.Sprintf("SELECT %s FROM (%s)", strings.Join(selects, ", "), trimRawSQLiteSubquery(query))

		castRows, err := db.Raw(castQuery, params...).Rows()
		if err != nil {
			return false, err
		}
		defer func() { _ = castRows.Close() }()

		if err := p.streamSQLiteRowsWithTypes(castRows, writer, origTypes); err != nil {
			return false, err
		}
		return true, nil
	})
	return err
}

func trimRawSQLiteSubquery(query string) string {
	trimmed := strings.TrimSpace(query)
	return strings.TrimSuffix(trimmed, ";")
}

// ConvertRawToRows overrides the parent to handle SQLite datetime columns specially
// This maintains backward compatibility for non-STRICT tables
func (p *Sqlite3Plugin) ConvertRawToRows(rows *sql.Rows) (*engine.GetRowsResult, error) {
	// Default to non-STRICT handling for backward compatibility
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	columnTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}

	// Check if we have any datetime columns
	hasDateTimeColumns := false
	for _, colType := range columnTypes {
		typeName := strings.ToUpper(colType.DatabaseTypeName())
		if typeName == "DATE" || typeName == "DATETIME" || typeName == "TIMESTAMP" {
			hasDateTimeColumns = true
			break
		}
	}

	// If no datetime columns even in non-STRICT table, use parent implementation
	if !hasDateTimeColumns {
		return p.GormPlugin.ConvertRawToRows(rows)
	}

	// Custom implementation for datetime preservation
	typeMap := make(map[string]*sql.ColumnType, len(columnTypes))
	for _, colType := range columnTypes {
		typeMap[colType.Name()] = colType
	}

	result := &engine.GetRowsResult{
		Columns: make([]engine.Column, 0, len(columns)),
		Rows:    make([][]string, 0, 100),
	}

	// Build columns with type information
	for _, col := range columns {
		if colType, exists := typeMap[col]; exists {
			colTypeName := colType.DatabaseTypeName()
			result.Columns = append(result.Columns, engine.Column{Name: col, Type: colTypeName})
		}
	}

	for rows.Next() {
		columnPointers := make([]any, len(columns))
		row := make([]string, len(columns))

		for i, col := range columns {
			colType := typeMap[col]
			typeName := strings.ToUpper(colType.DatabaseTypeName())

			// Use custom DateTimeString type for datetime columns to prevent parsing
			switch typeName {
			case "DATE", "DATETIME", "TIMESTAMP":
				columnPointers[i] = new(DateTimeString)
			case "BLOB":
				columnPointers[i] = new(sql.RawBytes)
			default:
				columnPointers[i] = new(sql.NullString)
			}
		}

		if err := rows.Scan(columnPointers...); err != nil {
			return nil, err
		}

		for i, colPtr := range columnPointers {
			colType := typeMap[columns[i]]
			typeName := strings.ToUpper(colType.DatabaseTypeName())

			switch typeName {
			case "DATE", "DATETIME", "TIMESTAMP":
				dateStr := colPtr.(*DateTimeString)
				row[i] = string(*dateStr)
			case "BLOB":
				rawBytes := colPtr.(*sql.RawBytes)
				if rawBytes == nil || len(*rawBytes) == 0 {
					row[i] = ""
				} else {
					row[i] = "0x" + hex.EncodeToString(*rawBytes)
				}
			default:
				val := colPtr.(*sql.NullString)
				if val.Valid {
					row[i] = val.String
				} else {
					row[i] = ""
				}
			}
		}

		result.Rows = append(result.Rows, row)
	}

	result.TotalCount = int64(len(result.Rows))
	return result, nil
}

func (p *Sqlite3Plugin) streamSQLiteRows(rows *sql.Rows, writer engine.QueryStreamWriter) error {
	columns, err := rows.Columns()
	if err != nil {
		return err
	}

	columnTypes, err := rows.ColumnTypes()
	if err != nil {
		return err
	}

	typeMap := make(map[string]*sql.ColumnType, len(columnTypes))
	for _, colType := range columnTypes {
		typeMap[colType.Name()] = colType
	}

	resultColumns := make([]engine.Column, 0, len(columns))
	for _, col := range columns {
		if colType, exists := typeMap[col]; exists {
			resultColumns = append(resultColumns, engine.Column{Name: col, Type: colType.DatabaseTypeName()})
		}
	}
	if err := writer.WriteColumns(resultColumns); err != nil {
		return err
	}

	for rows.Next() {
		columnPointers := make([]any, len(columns))
		row := make([]string, len(columns))

		for i, col := range columns {
			colType := typeMap[col]
			typeName := ""
			if colType != nil {
				typeName = colType.DatabaseTypeName()
			}

			columnPointers[i] = gorm_plugin.CreateRawColumnScanner(p.GormPluginFunctions, typeName)
		}

		if err := rows.Scan(columnPointers...); err != nil {
			return err
		}

		for i, colPtr := range columnPointers {
			colType := typeMap[columns[i]]
			typeName := ""
			if colType != nil {
				typeName = colType.DatabaseTypeName()
			}

			value, err := gorm_plugin.FormatScannedRawColumnValue(p.GormPluginFunctions, typeName, colPtr)
			if err != nil {
				row[i] = "ERROR: " + err.Error()
				continue
			}
			row[i] = value
		}

		if err := writer.WriteRow(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (p *Sqlite3Plugin) streamSQLiteRowsWithTypes(rows *sql.Rows, writer engine.QueryStreamWriter, originalTypes []string) error {
	columns, err := rows.Columns()
	if err != nil {
		return err
	}

	columnTypes, err := rows.ColumnTypes()
	if err != nil {
		return err
	}

	typeMap := make(map[string]*sql.ColumnType, len(columnTypes))
	for _, colType := range columnTypes {
		typeMap[colType.Name()] = colType
	}

	resultColumns := make([]engine.Column, 0, len(columns))
	for i, col := range columns {
		columnType := ""
		if i < len(originalTypes) {
			columnType = originalTypes[i]
		}
		resultColumns = append(resultColumns, engine.Column{Name: col, Type: columnType})
	}
	if err := writer.WriteColumns(resultColumns); err != nil {
		return err
	}

	for rows.Next() {
		columnPointers := make([]any, len(columns))
		row := make([]string, len(columns))

		for i, col := range columns {
			colType := typeMap[col]
			typeName := ""
			if colType != nil {
				typeName = strings.ToUpper(colType.DatabaseTypeName())
			}

			switch typeName {
			case "DATE", "DATETIME", "TIMESTAMP":
				columnPointers[i] = new(DateTimeString)
			case "BLOB":
				columnPointers[i] = new(sql.RawBytes)
			default:
				columnPointers[i] = new(sql.NullString)
			}
		}

		if err := rows.Scan(columnPointers...); err != nil {
			return err
		}

		for i, colPtr := range columnPointers {
			colType := typeMap[columns[i]]
			typeName := ""
			if colType != nil {
				typeName = strings.ToUpper(colType.DatabaseTypeName())
			}

			switch typeName {
			case "DATE", "DATETIME", "TIMESTAMP":
				dateStr := colPtr.(*DateTimeString)
				row[i] = string(*dateStr)
			case "BLOB":
				rawBytes := colPtr.(*sql.RawBytes)
				if rawBytes == nil || len(*rawBytes) == 0 {
					row[i] = ""
				} else {
					row[i] = "0x" + hex.EncodeToString(*rawBytes)
				}
			default:
				val := colPtr.(*sql.NullString)
				if val.Valid {
					row[i] = val.String
				} else {
					row[i] = ""
				}
			}
		}

		if err := writer.WriteRow(row); err != nil {
			return err
		}
	}

	return rows.Err()
}

func (p *Sqlite3Plugin) GetForeignKeyRelationships(config *engine.PluginConfig, schema string, storageUnit string) (map[string]*engine.ForeignKeyRelationship, error) {
	return plugins.WithConnection(config, p.DB, func(db *gorm.DB) (map[string]*engine.ForeignKeyRelationship, error) {
		escapedTable := strings.ReplaceAll(storageUnit, "'", "''")
		query := fmt.Sprintf("PRAGMA foreign_key_list('%s')", escapedTable)

		rows, err := db.Raw(query).Rows()
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()

		relationships := make(map[string]*engine.ForeignKeyRelationship)
		for rows.Next() {
			var id, seq int
			var table, from, to, onUpdate, onDelete, match string
			if err := rows.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
				log.WithError(err).Error("Failed to scan foreign key relationship")
				continue
			}
			relationships[from] = &engine.ForeignKeyRelationship{
				ColumnName:       from,
				ReferencedTable:  table,
				ReferencedColumn: to,
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}

		return relationships, nil
	})
}

// NormalizeType converts SQLite type aliases to their canonical form.
func (p *Sqlite3Plugin) NormalizeType(typeName string) string {
	return common.NormalizeTypeWithMap(typeName, sourcecatalogspecs.SQLiteAliasMap)
}

// GetMaxBulkInsertParameters returns 999 for SQLite.
func (p *Sqlite3Plugin) GetMaxBulkInsertParameters() int {
	return 999
}

func init() {
	engine.RegisterPlugin(NewSqlite3Plugin())
}

const atomicOverwriteTableQuery = `SELECT COUNT(*) FROM pragma_table_list WHERE schema = COALESCE(NULLIF(?, ''), 'main') AND name = ? AND type = 'table'`

func NewSqlite3Plugin() *engine.Plugin {
	plugin := &Sqlite3Plugin{}
	plugin.AtomicOverwriteTableQuery = atomicOverwriteTableQuery
	plugin.ConfigureIdentifierQuoting(sqlident.DoubleQuote)
	plugin.Type = engine.DatabaseType_Sqlite3
	plugin.PluginFunctions = plugin
	plugin.GormPluginFunctions = plugin
	return &plugin.Plugin
}
