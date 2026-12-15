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
	"fmt"

	"gorm.io/gorm"

	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/plugins"
	"github.com/clidey/whodb/core/src/sqlident"
)

// ValidateMockDataOverwrite checks every table that the generator will modify.
func (p *GormPlugin) ValidateMockDataOverwrite(config *engine.PluginConfig, schema string, tables []string) error {
	if p.AtomicOverwriteTableQuery == "" {
		return fmt.Errorf("%s does not support atomic mock-data overwrite", p.Type)
	}
	if len(tables) == 0 {
		return nil
	}
	_, err := plugins.WithConnection(config, p.DB, func(db *gorm.DB) (bool, error) {
		for _, table := range tables {
			// Open the relation before checking its catalog entry so an engine
			// change cannot slip between validation and the first delete.
			if config.Transaction != nil {
				query := p.GormPluginFunctions.CreateSQLBuilder(db).GetTableQuery(schema, table)
				rows, err := query.Select("1").Limit(0).Rows()
				if err != nil {
					return false, err
				}
				if err := rows.Close(); err != nil {
					return false, err
				}
			}
			var count int
			if err := db.Raw(p.AtomicOverwriteTableQuery, schema, table).Scan(&count).Error; err != nil {
				return false, err
			}
			if count != 1 {
				return false, fmt.Errorf("table %s does not support atomic mock-data overwrite", table)
			}
		}
		return true, nil
	})
	return err
}

// GetColumnConstraints gets column constraints using GORM's Migrator
func (p *GormPlugin) GetColumnConstraints(config *engine.PluginConfig, schema string, storageUnit string) (map[string]map[string]any, error) {
	return plugins.WithConnection(config, p.DB, func(db *gorm.DB) (map[string]map[string]any, error) {
		builder := p.GormPluginFunctions.CreateSQLBuilder(db)
		migrator := NewMigratorHelper(p.GormPluginFunctions)
		migratorConstraints, err := migrator.GetConstraints(builder.GetTableQuery(schema, storageUnit), schema, storageUnit)
		if err != nil {
			// Fall back to empty constraints if Migrator fails
			// This maintains backward compatibility
			return make(map[string]map[string]any), nil //nolint:nilerr
		}

		constraints := make(map[string]map[string]any)
		for constraintType, columns := range migratorConstraints {
			for _, col := range columns {
				columnName := col.Name()
				if constraints[columnName] == nil {
					constraints[columnName] = make(map[string]any)
				}

				switch constraintType {
				case "PRIMARY":
					constraints[columnName]["primary"] = true
				case "UNIQUE":
					constraints[columnName]["unique"] = true
				case "NOT_NULL":
					constraints[columnName]["nullable"] = false
				}

				constraints[columnName]["type"] = col.DatabaseTypeName()
				if nullable, ok := col.Nullable(); ok {
					constraints[columnName]["nullable"] = nullable
				}
				if unique, ok := col.Unique(); ok {
					constraints[columnName]["unique"] = unique
				}
				if autoIncrement, ok := col.AutoIncrement(); ok && autoIncrement {
					constraints[columnName]["auto_increment"] = true
				}
				if defaultValue, ok := col.DefaultValue(); ok && defaultValue != "" {
					constraints[columnName]["default"] = defaultValue
				}
				if comment, ok := col.Comment(); ok && comment != "" {
					constraints[columnName]["comment"] = comment
				}
				if length, ok := col.Length(); ok && length > 0 {
					constraints[columnName]["length"] = length
				}
				if precision, scale, ok := col.DecimalSize(); ok {
					constraints[columnName]["precision"] = precision
					if scale > 0 {
						constraints[columnName]["scale"] = scale
					}
				}
			}
		}

		// If no constraints found via Migrator, try database-specific implementation
		if len(constraints) == 0 {
			// Each database plugin can still override this method for custom logic
			return p.getColumnConstraintsRaw(db, schema, storageUnit)
		}

		return constraints, nil
	})
}

// getColumnConstraintsRaw is a fallback for when Migrator doesn't provide constraints
func (p *GormPlugin) getColumnConstraintsRaw(db *gorm.DB, schema string, storageUnit string) (map[string]map[string]any, error) {
	// Default implementation - return empty constraints
	// Database-specific plugins should override this method
	return make(map[string]map[string]any), nil
}

// clearTableDataWithDB performs the actual table data clearing using the provided database connection
func (p *GormPlugin) clearTableDataWithDB(db *gorm.DB, schema string, storageUnit string) error {
	builder := p.GormPluginFunctions.CreateSQLBuilder(db)
	result := builder.GetTableQuery(schema, storageUnit).Where("1=1").Delete(nil)
	return result.Error
}

// NullifyFKColumn sets a column to NULL for all rows where it is not already NULL.
// Used to break circular FK constraints during mock data overwrite.
func (p *GormPlugin) NullifyFKColumn(config *engine.PluginConfig, schema string, storageUnit string, column string) error {
	_, err := plugins.WithConnection(config, p.DB, func(db *gorm.DB) (bool, error) {
		builder := p.GormPluginFunctions.CreateSQLBuilder(db)
		columnName, err := sqlident.New("", column)
		if err != nil {
			return false, err
		}
		quotedColumn, err := columnName.SQL(p.IdentifierQuoteStyle())
		if err != nil {
			return false, err
		}
		result := builder.GetTableQuery(schema, storageUnit).Where(quotedColumn+" IS NOT NULL").Update(column, gorm.Expr("NULL"))
		return result.Error == nil, result.Error
	})
	return err
}

// ClearTableData clears all data from a table
func (p *GormPlugin) ClearTableData(config *engine.PluginConfig, schema string, storageUnit string) (bool, error) {
	return plugins.WithConnection(config, p.DB, func(db *gorm.DB) (bool, error) {
		err := p.clearTableDataWithDB(db, schema, storageUnit)
		return err == nil, err
	})
}
