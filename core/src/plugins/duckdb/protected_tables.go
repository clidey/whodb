package duckdb

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// DuckDB can probe paths or load a URL handler even without a file extension.
// Check path-like and qualified names in one catalog query on the same
// connection and snapshot as the protected read.
// A catalog view is a trusted database object, including a file-backed view.
func requireCatalogTables(ctx context.Context, conn *sql.Conn, tables [][]string) error {
	var refs [][]string
	for _, parts := range tables {
		if len(parts) == 1 && !strings.ContainsAny(parts[0], `./\`) {
			continue
		}
		refs = append(refs, parts)
	}
	if len(refs) == 0 {
		return nil
	}

	// A two-part name may qualify by schema or by database. Don't accept a
	// matching table in an unrelated schema. DuckDB folds only ASCII letters
	// in identifiers, so Unicode lower() would conflate distinct objects.
	const check = `
		WITH refs AS (
			SELECT unnest($1::VARCHAR[][]) AS parts
		), objects AS (
			SELECT database_name AS db, schema_name AS sch, table_name AS obj FROM duckdb_tables()
			UNION ALL
			SELECT database_name, schema_name, view_name FROM duckdb_views()
		), names AS (
			SELECT [db, sch, obj] AS parts FROM objects
			UNION ALL SELECT [sch, obj] FROM objects WHERE db IN (current_database(), 'system', 'temp')
			UNION ALL SELECT [db, obj] FROM objects WHERE sch = current_schema()
			UNION ALL SELECT [obj] FROM objects
				WHERE db IN (current_database(), 'system', 'temp') AND sch = current_schema()
		)
		SELECT NOT EXISTS (
			SELECT 1 FROM refs ANTI JOIN names ON
				list_transform(refs.parts, lambda x: translate(x, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz')) =
				list_transform(names.parts, lambda x: translate(x, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz'))
		)`
	var known bool
	if err := conn.QueryRowContext(ctx, check, refs).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errors.New("read-only query rejected: DuckDB requires a known table or view for qualified or path-like names")
	}
	return nil
}
