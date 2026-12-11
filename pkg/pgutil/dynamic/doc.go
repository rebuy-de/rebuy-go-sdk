// Package dynamic helps build SELECT queries whose shape is only known at
// runtime, for the cases SQLC cannot express.
//
// It is deliberately small. It derives the column list from the row struct,
// runs the query and scans the result; the application writes the query
// itself, with go-sqlbuilder. There is no filter, sort or pagination model
// here — those belong to the application, which knows its own columns.
//
// SQLC covers any query whose shape is fixed. Reach for this package only
// when the shape depends on the request:
//
//   - Optional predicates. The SQLC workaround is a chain of
//     "sqlc.narg('x') is null or col = sqlc.narg('x')", which grows with every
//     filter and rarely lets the planner use an index.
//   - User-selectable ordering, which SQLC cannot express at all.
//
// Everything else stays in a query_*.sql file.
//
// # Rows and columns
//
// The SELECT list is derived from the `db` struct tags of the row type, so the
// SQLC-generated model is reused as-is and the project's sqlc.yaml must set
// emit_db_tags: true. Rows are scanned with pgx.RowToStructByName.
//
// Queries read one relation and never join. Build the joins and aggregates
// into a view with a repeatable R__*.sql migration and point the query at the
// view, so Postgres plans the join once.
//
// # Usage
//
// The query lives next to the generated code, inside package sqlc, so it can
// reach the connection. One accessor binds the relation to it, which keeps the
// name in a single place and follows WithTx into a transaction:
//
//	func (q *Queries) userPosts() dynamic.Table {
//		return dynamic.Table{DB: q.db, Name: "full_example.user_posts"}
//	}
//
//	type UserPostFilter struct {
//		Search string
//		Order  string
//		Limit  int
//		Offset int
//	}
//
//	func (f UserPostFilter) query(b *sqlbuilder.SelectBuilder) {
//		if f.Search != "" {
//			pattern := "%" + f.Search + "%"
//			b.Where(b.Or(
//				b.ILike("user_name", pattern),
//				b.ILike("post_title", pattern),
//			))
//		}
//	}
//
//	func (q *Queries) ListUserPosts(ctx context.Context, f UserPostFilter) ([]FullExampleUserPost, error) {
//		return q.userPosts().Select[FullExampleUserPost](ctx,
//			f.query,
//			func(b *sqlbuilder.SelectBuilder) {
//				b.OrderBy(f.Order)
//				b.Limit(f.Limit).Offset(f.Offset)
//			},
//		)
//	}
//
// The row type cannot be inferred, because it appears only in the result, so
// Select and One always take an explicit type argument.
//
// Count takes the filtering part alone, so the total matches the list:
//
//	total, err := q.userPosts().Count(ctx, f.query)
//
// # Safety
//
// Values are bound as placeholders, but identifiers and ORDER BY expressions
// are not: go-sqlbuilder writes them into the query as given. Never pass a
// request value into OrderBy, a column name or Expr. Map the request to SQL
// through a lookup the program owns, and fall back to a default on a miss.
//
// Expr is the escape hatch for predicates the typed builder methods cannot
// express, mainly the JSONB operators. Its format must be a constant. It is a
// function rather than a method because it is called from inside a Query,
// where the builder is in scope but the Table is not.
//
// # Wiring mistakes
//
// A row type that is not a struct, or whose fields carry no db tags, panics on
// the first query against that table. That is the symptom of a project whose
// sqlc.yaml is missing emit_db_tags.
package dynamic
