package dynamic

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
)

var columnCache sync.Map

// columns returns the database column names of T, derived from its `db` struct
// tags. The result is cached per type.
//
// The rules match pgx.RowToStructByName, so a struct that columns accepts can
// always be scanned: unexported fields and `db:"-"` are skipped, anonymous
// embedded structs are flattened, and a named struct field stays a single
// column so that jsonb values decode into it.
//
// It panics when T is not a struct or has no tagged fields, because both are
// wiring mistakes that would otherwise surface as a confusing SQL syntax error
// at query time.
func columns[T any]() []string {
	t := reflect.TypeFor[T]()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	cached, ok := columnCache.Load(t)
	if ok {
		return append([]string(nil), cached.([]string)...)
	}

	if t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("dynamic: %v is not a struct", t))
	}

	columns := appendColumns(nil, t)
	if len(columns) == 0 {
		panic(fmt.Sprintf("dynamic: %v has no db tags; sqlc.yaml needs emit_db_tags: true", t))
	}

	columnCache.Store(t, columns)

	return append([]string(nil), columns...)
}

func appendColumns(columns []string, t reflect.Type) []string {
	for i := range t.NumField() {
		field := t.Field(i)

		if field.PkgPath != "" && !field.Anonymous {
			continue
		}

		if field.Anonymous && field.Type.Kind() == reflect.Struct {
			columns = appendColumns(columns, field.Type)
			continue
		}

		name, ok := columnName(field)
		if !ok {
			continue
		}

		columns = append(columns, pgx.Identifier{name}.Sanitize())
	}

	return columns
}

// columnName reports the column an exported field maps to. A missing tag is a
// hard error rather than a pgx-style fallback to the field name: the fallback
// only resolves through case-insensitive normalisation at scan time, which
// cannot be reversed into a SELECT list here.
func columnName(field reflect.StructField) (string, bool) {
	tag, ok := field.Tag.Lookup("db")
	if !ok {
		panic(fmt.Sprintf("dynamic: field %v has no db tag; sqlc.yaml needs emit_db_tags: true", field.Name))
	}

	name, _, _ := strings.Cut(tag, ",")
	if name == "-" || name == "" {
		return "", false
	}

	return name, true
}
