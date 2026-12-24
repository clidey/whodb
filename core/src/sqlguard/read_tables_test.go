package sqlguard

import (
	"reflect"
	"testing"
)

func TestReadTables(t *testing.T) {
	for _, tc := range []struct {
		sql  string
		want [][]string
	}{
		{`WITH c AS (SELECT * FROM main."a.b") SELECT c.id FROM c JOIN "d"."e"."f""g" AS b ON c.id = b.id`, [][]string{{"MAIN", "a.b"}, {"C"}, {"d", "e", `f"g`}}},
		{`EXPLAIN ANALYZE SELECT * FROM (SELECT * FROM x) AS a, y WHERE EXISTS (SELECT 1 FROM z)`, [][]string{{"X"}, {"Y"}, {"Z"}}},
		{`TABLE "a.csv"; DESCRIBE db.tbl; DESC "d";`, [][]string{{"a.csv"}, {"DB", "TBL"}, {"d"}}},
		{`SELECT 'abc.csv', "x.y" /* FROM fake */`, nil},
	} {
		if got, ok := ReadTables(tc.sql); !ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, %v; want %v", tc.sql, got, ok, tc.want)
		}
	}
	for _, q := range []string{"", "SELECT * FROM x; DELETE FROM x", "SELECT * FROM x JOIN", "SELECT * FROM read_csv('x.csv')"} {
		if got, ok := ReadTables(q); ok || got != nil {
			t.Errorf("partial parse of %q: %v, %v", q, got, ok)
		}
	}
}
