package dynamic

import (
	"context"
	"fmt"
	"strings"

	sqlbuilder "github.com/huandu/go-sqlbuilder"
	"github.com/jackc/pgx/v5"
)

// DBTX is the subset of the sqlc-generated DBTX interface that these helpers
// need. *pgxpool.Pool, pgx.Tx and a sqlc Queries' own connection all satisfy
// it, so a dynamic query works on a pool and inside a transaction alike.
type DBTX interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// Query adds clauses to a select builder. Several of them compose, so a caller
// can keep a base query and a request-dependent part apart.
type Query func(b *sqlbuilder.SelectBuilder)

// Table is a relation to query dynamically, bound to the connection it is
// queried on. Select, One and Count share both, so a listing and its total
// cannot silently disagree about either.
//
// The name is written by the program and interpolated as it is, so it must be
// a constant and schema-qualified.
//
// Build it where the connection is in scope. Reading the connection at that
// point rather than storing it elsewhere is what lets the binding follow into
// a transaction:
//
//	func (q *Queries) userPosts() dynamic.Table {
//		return dynamic.Table{DB: q.db, Name: "full_example.user_posts"}
//	}
type Table struct {
	DB   DBTX
	Name string
}

func (t Table) build(columns []string, queries []Query) (string, []any) {
	b := sqlbuilder.PostgreSQL.NewSelectBuilder()
	b.Select(columns...).From(t.Name)

	for _, query := range queries {
		query(b)
	}

	return b.Build()
}

// Select runs the query and scans every row into T.
//
// The selected columns are the `db` tags of T, so the sqlc-generated model is
// reused as-is. T cannot be inferred, because it appears only in the result:
//
//	rows, err := q.userPosts().Select[FullExampleUserPost](ctx, filter.where)
func (t Table) Select[T any](ctx context.Context, queries ...Query) ([]T, error) {
	query, args := t.build(columns[T](), queries)

	rows, err := t.DB.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("execute %q: %w", query, err)
	}

	result, err := pgx.CollectRows(rows, pgx.RowToStructByName[T])
	if err != nil {
		return nil, fmt.Errorf("scan %q: %w", query, err)
	}

	return result, nil
}

// One works like Select, but returns the only row. It returns pgx.ErrNoRows
// when nothing matches, and fails when more than one row does.
func (t Table) One[T any](ctx context.Context, queries ...Query) (T, error) {
	var zero T

	query, args := t.build(columns[T](), queries)

	rows, err := t.DB.Query(ctx, query, args...)
	if err != nil {
		return zero, fmt.Errorf("execute %q: %w", query, err)
	}

	result, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[T])
	if err != nil {
		return zero, fmt.Errorf("scan %q: %w", query, err)
	}

	return result, nil
}

// Count returns the number of matching rows, so the same Query values that
// select a page can produce its total.
//
// Pass only the filtering part. An ordering or a limit would apply here too
// and make the total disagree with the list.
func (t Table) Count(ctx context.Context, queries ...Query) (int, error) {
	query, args := t.build([]string{"count(*)"}, queries)

	rows, err := t.DB.Query(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("execute %q: %w", query, err)
	}

	total, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
	if err != nil {
		return 0, fmt.Errorf("scan %q: %w", query, err)
	}

	return total, nil
}

// Expr builds a raw SQL fragment for Where or Having, for predicates the typed
// builder methods cannot express — mainly the JSONB operators.
//
// Each "?" binds the matching argument as a placeholder, "??" is a literal "?"
// (the JSONB containment operator), and a literal "$" is escaped, because "$"
// and not "?" is go-sqlbuilder's own placeholder character. Without that
// escaping a fragment containing "$0" crashes its compiler outright.
//
// The format must be a constant. Never assemble it from request data.
//
//	b.Where(dynamic.Expr(b, "project->'prp_teams' ?? ?", team))
func Expr(b *sqlbuilder.SelectBuilder, format string, args ...any) string {
	var (
		out  strings.Builder
		next int
	)

	for i := 0; i < len(format); i++ {
		switch c := format[i]; c {
		case '?':
			if i+1 < len(format) && format[i+1] == '?' {
				out.WriteByte('?')
				i++
				continue
			}

			if next >= len(args) {
				panic(fmt.Sprintf("dynamic: Expr got %d args for more placeholders: %q", len(args), format))
			}

			out.WriteString(b.Var(args[next]))
			next++

		case '$':
			out.WriteString("$$")

		default:
			out.WriteByte(c)
		}
	}

	if next != len(args) {
		panic(fmt.Sprintf("dynamic: Expr got %d args but %d placeholders: %q", len(args), next, format))
	}

	return out.String()
}
