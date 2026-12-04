// Copyright 2025 Clidey, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package postgres

import "gorm.io/gorm"

// graphQuery reads pg_catalog instead of information_schema because Postgres
// lists a constraint in information_schema.constraint_column_usage only for
// tables the current role owns, which leaves every other user without
// relationships. Joining a series of key positions pairs each referencing
// column with the column it references, so a composite key yields one row per
// column pair; LATERAL unnest would be shorter, but several Postgres-compatible
// databases reject it. 32 is the default Postgres limit on columns in a key.
const graphQuery = `
SELECT DISTINCT
    parent.relname AS table1,
    child.relname AS table2,
    'OneToMany' AS relation,
    child_att.attname AS source_column,
    parent_att.attname AS target_column
FROM pg_constraint con
JOIN pg_class child
    ON child.oid = con.conrelid
JOIN pg_namespace child_ns
    ON child_ns.oid = child.relnamespace
JOIN pg_class parent
    ON parent.oid = con.confrelid
JOIN pg_namespace parent_ns
    ON parent_ns.oid = parent.relnamespace
CROSS JOIN generate_series(1, 32) AS key_position(n)
JOIN pg_attribute child_att
    ON child_att.attrelid = child.oid AND child_att.attnum = con.conkey[key_position.n]
JOIN pg_attribute parent_att
    ON parent_att.attrelid = parent.oid AND parent_att.attnum = con.confkey[key_position.n]
WHERE
    con.contype = 'f'
    AND child_ns.nspname = ?
    AND parent_ns.nspname = ?
`

func (p *PostgresPlugin) GetGraphQueryDB(db *gorm.DB, schema string) *gorm.DB {
	return db.Raw(graphQuery, schema, schema)
}
