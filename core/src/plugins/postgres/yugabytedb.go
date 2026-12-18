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

package postgres

import (
	"database/sql"

	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/log"
	"github.com/clidey/whodb/core/src/sqlident"
)

// YugabyteDBPlugin reuses the PostgreSQL runtime while using YugabyteDB-safe
// catalog queries for metadata paths that differ from upstream PostgreSQL.
type YugabyteDBPlugin struct {
	PostgresPlugin
}

// GetTableInfoQuery returns a YugabyteDB-compatible table info query.
func (p *YugabyteDBPlugin) GetTableInfoQuery() string {
	return `
		SELECT
			t.table_name,
			t.table_type
		FROM
			information_schema.tables t
		WHERE
			t.table_schema = ?
			AND t.table_type IN ('BASE TABLE', 'VIEW')
		ORDER BY
			t.table_name;
	`
}

// GetTableNameAndAttributes parses YugabyteDB table info rows.
func (p *YugabyteDBPlugin) GetTableNameAndAttributes(rows *sql.Rows) (string, []engine.Record) {
	var tableName, tableType string
	if err := rows.Scan(&tableName, &tableType); err != nil {
		log.WithError(err).Error("Failed to scan YugabyteDB table info row data")
		return "", nil
	}

	return tableName, []engine.Record{
		{Key: "Type", Value: tableType},
	}
}

// GetPrimaryKeyColQuery returns primary key columns in key order from
// pg_constraint. information_schema.table_constraints lists a constraint only
// to the table owner and to roles holding more than SELECT, so a read-only
// user would see no primary key.
func (p *YugabyteDBPlugin) GetPrimaryKeyColQuery() string {
	return `
		SELECT
			att.attname
		FROM pg_constraint con
		JOIN pg_class tbl
			ON tbl.oid = con.conrelid
		JOIN pg_namespace ns
			ON ns.oid = tbl.relnamespace
		CROSS JOIN generate_series(1, 32) AS key_position(n)
		JOIN pg_attribute att
			ON att.attrelid = tbl.oid AND att.attnum = con.conkey[key_position.n]
		WHERE
			con.contype = 'p'
			AND ns.nspname = ?
			AND tbl.relname = ?
		ORDER BY
			key_position.n;
	`
}

// NewYugabyteDBPlugin creates a YugabyteDB plugin that reuses the PostgreSQL
// connection and query runtime with YugabyteDB-specific metadata hooks.
func NewYugabyteDBPlugin() *engine.Plugin {
	yugabyteDBPlugin := &YugabyteDBPlugin{}
	yugabyteDBPlugin.AtomicOverwriteTableQuery = atomicOverwriteTableQuery
	yugabyteDBPlugin.ConfigureIdentifierQuoting(sqlident.DoubleQuote)
	yugabyteDBPlugin.Type = engine.DatabaseType_YugabyteDB
	yugabyteDBPlugin.PluginFunctions = yugabyteDBPlugin
	yugabyteDBPlugin.GormPluginFunctions = yugabyteDBPlugin
	return &yugabyteDBPlugin.Plugin
}

func init() {
	engine.RegisterPlugin(NewYugabyteDBPlugin())
}
