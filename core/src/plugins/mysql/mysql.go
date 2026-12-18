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

package mysql

import (
	"database/sql"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/clidey/whodb/core/src/common"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/log"
	"github.com/clidey/whodb/core/src/plugins"
	gorm_plugin "github.com/clidey/whodb/core/src/plugins/gorm"
	sourcecatalogspecs "github.com/clidey/whodb/core/src/sourcecatalog/specs"
	"github.com/clidey/whodb/core/src/sqlident"
)

var (
	supportedOperators = sourcecatalogspecs.MySQLSupportedOperators
)

type MySQLPlugin struct {
	gorm_plugin.GormPlugin
}

func (p *MySQLPlugin) GetDatabases(config *engine.PluginConfig) ([]string, error) {
	return plugins.WithConnection(config, p.DB, func(db *gorm.DB) ([]string, error) {
		var allDBs []struct {
			Database string `gorm:"column:Database"`
		}
		if err := db.Raw("SHOW DATABASES").Scan(&allDBs).Error; err != nil {
			return nil, err
		}

		// Verify each database with USE — the only reliable access check in MySQL.
		// INFORMATION_SCHEMA privilege tables are unreliable due to GRANTEE format
		// mismatches, role-based grants, and server-specific defaults.
		// Cost is O(N) but runs once per profile (Apollo caches the result).
		sqlDB, err := db.DB()
		if err != nil {
			return nil, err
		}
		ctx := config.OperationContext()
		conn, err := sqlDB.Conn(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = conn.Close() }()

		var currentDB sql.NullString
		_ = conn.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&currentDB)

		accessible := make([]string, 0, len(allDBs))
		for _, d := range allDBs {
			escaped := strings.ReplaceAll(d.Database, "`", "``")
			if _, err := conn.ExecContext(ctx, "USE `"+escaped+"`"); err == nil {
				accessible = append(accessible, d.Database)
			}
		}

		if currentDB.Valid && currentDB.String != "" {
			escaped := strings.ReplaceAll(currentDB.String, "`", "``")
			_, _ = conn.ExecContext(ctx, "USE `"+escaped+"`")
		}

		return accessible, nil
	})
}

func (p *MySQLPlugin) GetAllSchemasQuery() string {
	return "SELECT SCHEMA_NAME AS schemaname FROM INFORMATION_SCHEMA.SCHEMATA"
}

// GetLastInsertID returns the most recently auto-generated ID using MySQL's LAST_INSERT_ID().
func (p *MySQLPlugin) GetLastInsertID(db *gorm.DB) (int64, error) {
	var id int64
	if err := db.Raw("SELECT LAST_INSERT_ID()").Scan(&id).Error; err != nil {
		return 0, err
	}
	return id, nil
}

func (p *MySQLPlugin) GetSupportedOperators() map[string]string {
	return supportedOperators
}

func (p *MySQLPlugin) GetTableInfoQuery() string {
	return `
		SELECT
			TABLE_NAME,
			TABLE_TYPE,
			(DATA_LENGTH + INDEX_LENGTH) AS total_size,
			DATA_LENGTH AS data_size
		FROM
			INFORMATION_SCHEMA.TABLES
		WHERE
			TABLE_SCHEMA = ?`
}

func (p *MySQLPlugin) GetStorageUnitExistsQuery() string {
	return `SELECT EXISTS(SELECT 1 FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?)`
}

func (p *MySQLPlugin) GetPlaceholder(index int) string {
	return "?"
}

func (p *MySQLPlugin) GetTableNameAndAttributes(rows *sql.Rows) (string, []engine.Record) {
	var tableName, tableType string
	var totalSize, dataSize sql.NullInt64
	if err := rows.Scan(&tableName, &tableType, &totalSize, &dataSize); err != nil {
		log.WithError(err).Error("Failed to scan MySQL table information")
		return "", []engine.Record{}
	}

	attributes := []engine.Record{
		{Key: "Type", Value: tableType},
	}
	if totalSize.Valid {
		attributes = append(attributes, engine.Record{Key: "Total Size", Value: strconv.FormatInt(totalSize.Int64, 10)})
	}
	if dataSize.Valid {
		attributes = append(attributes, engine.Record{Key: "Data Size", Value: strconv.FormatInt(dataSize.Int64, 10)})
	}
	return tableName, attributes
}

func (p *MySQLPlugin) RawExecute(config *engine.PluginConfig, query string, params ...any) (*engine.GetRowsResult, error) {
	return p.ExecuteRawSQL(config, func(cfg *engine.PluginConfig) (*gorm.DB, error) {
		return p.openDB(cfg, true)
	}, query, params...)
}

// CreateSQLBuilder creates a MySQL-specific SQL builder
func (p *MySQLPlugin) CreateSQLBuilder(db *gorm.DB) gorm_plugin.SQLBuilderInterface {
	return NewMySQLSQLBuilder(db, p)
}

func (p *MySQLPlugin) GetForeignKeyRelationships(config *engine.PluginConfig, schema string, storageUnit string) (map[string]*engine.ForeignKeyRelationship, error) {
	query := `
		SELECT
			COLUMN_NAME,
			REFERENCED_TABLE_NAME,
			REFERENCED_COLUMN_NAME
		FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = ?
			AND TABLE_NAME = ?
			AND REFERENCED_TABLE_NAME IS NOT NULL
	`
	return p.QueryForeignKeyRelationships(config, query, schema, storageUnit)
}

// NormalizeType converts MySQL type aliases to their canonical form.
func (p *MySQLPlugin) NormalizeType(typeName string) string {
	return common.NormalizeTypeWithMap(typeName, sourcecatalogspecs.MySQLAliasMap)
}

// MarkGeneratedColumns detects MySQL generated columns (VIRTUAL or STORED)
// and marks them as IsComputed.
func (p *MySQLPlugin) MarkGeneratedColumns(config *engine.PluginConfig, schema string, storageUnit string, columns []engine.Column) error {
	computed, err := p.QueryComputedColumns(config, `
		SELECT COLUMN_NAME FROM INFORMATION_SCHEMA.COLUMNS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND GENERATION_EXPRESSION IS NOT NULL AND GENERATION_EXPRESSION != ''
	`, schema, storageUnit)
	if err != nil {
		return err
	}

	for i := range columns {
		if computed[columns[i].Name] {
			columns[i].IsComputed = true
		}
	}
	return nil
}

// BuildSkipConflictClause returns ON DUPLICATE KEY UPDATE pk = pk for MySQL.
// MySQL's GORM driver can't generate the id=id fallback without schema info when
// using .Table() with map records, so we provide explicit identity assignments.
func (p *MySQLPlugin) BuildSkipConflictClause(pkColumns []string) clause.OnConflict {
	conflictCols := make([]clause.Column, len(pkColumns))
	assignments := make([]clause.Assignment, len(pkColumns))
	for i, col := range pkColumns {
		c := clause.Column{Name: col}
		conflictCols[i] = c
		assignments[i] = clause.Assignment{Column: c, Value: c}
	}
	return clause.OnConflict{
		Columns:   conflictCols,
		DoUpdates: assignments,
	}
}

func init() {
	engine.RegisterPlugin(NewMySQLPlugin())
	engine.RegisterPlugin(NewMyMariaDBPlugin())
	engine.RegisterPlugin(NewTiDBPlugin())
}

// A trigger can write to a nontransactional table. Cross-schema foreign keys
// also fall outside the schema-scoped dependency graph used by the preview.
// With nontransactional engines installed, require visibility of all triggers.
// A schema grant stores a pattern (test\_db, app%), so it is matched with LIKE.
const atomicOverwriteTableQuery = `SELECT COUNT(*) FROM information_schema.tables t
WHERE t.table_schema = COALESCE(NULLIF(?, ''), DATABASE()) AND t.table_name = ? AND t.engine = 'InnoDB'
AND (NOT EXISTS (SELECT 1 FROM information_schema.engines
    WHERE support IN ('DEFAULT', 'YES') AND COALESCE(transactions, 'NO') <> 'YES')
    OR CONCAT(QUOTE(SUBSTRING_INDEX(CURRENT_USER(), '@', 1)), '@', QUOTE(SUBSTRING_INDEX(CURRENT_USER(), '@', -1))) IN (
    SELECT grantee FROM information_schema.user_privileges WHERE privilege_type = 'TRIGGER'
    UNION ALL SELECT grantee FROM information_schema.schema_privileges WHERE privilege_type = 'TRIGGER' AND t.table_schema LIKE table_schema
    UNION ALL SELECT grantee FROM information_schema.table_privileges WHERE privilege_type = 'TRIGGER' AND table_schema = t.table_schema AND table_name = t.table_name))
AND NOT EXISTS (SELECT 1 FROM information_schema.triggers tr
    WHERE tr.event_object_schema = t.table_schema AND tr.event_object_table = t.table_name)
AND NOT EXISTS (SELECT 1 FROM information_schema.key_column_usage k
    WHERE k.table_schema <> k.referenced_table_schema AND
        ((k.table_schema = t.table_schema AND k.table_name = t.table_name) OR
         (k.referenced_table_schema = t.table_schema AND k.referenced_table_name = t.table_name)))`

func NewMySQLPlugin() *engine.Plugin {
	mysqlPlugin := &MySQLPlugin{}
	mysqlPlugin.AtomicOverwriteTableQuery = atomicOverwriteTableQuery
	mysqlPlugin.ConfigureIdentifierQuoting(sqlident.Backtick)
	mysqlPlugin.Type = engine.DatabaseType_MySQL
	mysqlPlugin.PluginFunctions = mysqlPlugin
	mysqlPlugin.GormPluginFunctions = mysqlPlugin
	return &mysqlPlugin.Plugin
}

func NewMyMariaDBPlugin() *engine.Plugin {
	mysqlPlugin := &MySQLPlugin{}
	mysqlPlugin.AtomicOverwriteTableQuery = atomicOverwriteTableQuery
	mysqlPlugin.ConfigureIdentifierQuoting(sqlident.Backtick)
	mysqlPlugin.Type = engine.DatabaseType_MariaDB
	mysqlPlugin.PluginFunctions = mysqlPlugin
	mysqlPlugin.GormPluginFunctions = mysqlPlugin
	return &mysqlPlugin.Plugin
}

func NewTiDBPlugin() *engine.Plugin {
	tidbPlugin := &MySQLPlugin{}
	tidbPlugin.AtomicOverwriteTableQuery = atomicOverwriteTableQuery
	tidbPlugin.ConfigureIdentifierQuoting(sqlident.Backtick)
	tidbPlugin.Type = engine.DatabaseType_TiDB
	tidbPlugin.PluginFunctions = tidbPlugin
	tidbPlugin.GormPluginFunctions = tidbPlugin
	return &tidbPlugin.Plugin
}
