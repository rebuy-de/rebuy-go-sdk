package dynamic

import (
	"testing"

	sqlbuilder "github.com/huandu/go-sqlbuilder"
	"github.com/stretchr/testify/assert"
)

// The zero DB is deliberate: build must not touch the connection.
func buildWith(queries ...Query) (string, []any) {
	return Table{Name: "example.rows"}.build(columns[row](), queries)
}

func TestSelectsTaggedColumns(t *testing.T) {
	query, args := buildWith()

	assert.Equal(t,
		`SELECT "id", "name", "payload", "user", "when" FROM example.rows`,
		query,
	)
	assert.Empty(t, args)
}

func TestQueriesCompose(t *testing.T) {
	query, args := buildWith(
		func(b *sqlbuilder.SelectBuilder) { b.Where(b.Equal("name", "alice")) },
		func(b *sqlbuilder.SelectBuilder) { b.OrderBy("name asc").Limit(10).Offset(20) },
	)

	assert.Contains(t, query, `WHERE name = $1 ORDER BY name asc LIMIT $2 OFFSET $3`)
	assert.Equal(t, []any{"alice", 10, 20}, args)
}

// Count shares build with Select, so the same Query values produce the same
// WHERE clause with a different projection.
func TestCountSharesFilters(t *testing.T) {
	filter := func(b *sqlbuilder.SelectBuilder) { b.Where(b.Equal("name", "alice")) }

	table := Table{Name: "example.rows"}
	rows, rowArgs := table.build(columns[row](), []Query{filter})
	total, totalArgs := table.build([]string{"count(*)"}, []Query{filter})

	assert.Equal(t, `SELECT "id", "name", "payload", "user", "when" FROM example.rows WHERE name = $1`, rows)
	assert.Equal(t, `SELECT count(*) FROM example.rows WHERE name = $1`, total)
	assert.Equal(t, rowArgs, totalArgs)
}

func TestExprBindsArguments(t *testing.T) {
	query, args := buildWith(func(b *sqlbuilder.SelectBuilder) {
		b.Where(Expr(b, "name = ? and id = ?", "alice", 7))
	})

	assert.Contains(t, query, "name = $1 and id = $2")
	assert.Equal(t, []any{"alice", 7}, args)
}

func TestExprEscapesJSONBOperator(t *testing.T) {
	query, args := buildWith(func(b *sqlbuilder.SelectBuilder) {
		b.Where(Expr(b, "payload->'teams' ?? ?", "platform"))
	})

	assert.Contains(t, query, "payload->'teams' ? $1")
	assert.Equal(t, []any{"platform"}, args)
}

// A literal $ must survive, because $ and not ? is go-sqlbuilder's own
// placeholder character. An unescaped "$0" crashes its compiler outright.
func TestExprPreservesDollar(t *testing.T) {
	query, args := buildWith(func(b *sqlbuilder.SelectBuilder) {
		b.Where(Expr(b, `payload @> '$0'`))
		b.Where(Expr(b, `jsonb_path_exists(payload, '$.items[*] ?? (@.state == "open")')`))
	})

	assert.Contains(t, query, `payload @> '$0'`)
	assert.Contains(t, query, `jsonb_path_exists(payload, '$.items[*] ? (@.state == "open")')`)
	assert.Empty(t, args)
}

func TestExprRejectsArgumentMismatch(t *testing.T) {
	assert.Panics(t, func() {
		buildWith(func(b *sqlbuilder.SelectBuilder) { Expr(b, "a = ? and b = ?", 1) })
	})
	assert.Panics(t, func() {
		buildWith(func(b *sqlbuilder.SelectBuilder) { Expr(b, "a = ?", 1, 2) })
	})
}
