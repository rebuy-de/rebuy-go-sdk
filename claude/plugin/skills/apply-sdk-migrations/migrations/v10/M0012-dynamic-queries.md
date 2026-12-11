---
id: M0012
title: Use pgutil/dynamic for filtered tables
date: 2026-09-16
sdk_version: v10
type: minor
---

# Use pgutil/dynamic for filtered tables

## Reasoning

SQLC cannot express a query whose shape depends on the request. Two things follow from that, and both are common in a project that renders an HTML table.

Optional predicates have a workaround, and it is a bad one. A filter written as `sqlc.narg('team')::text is null or team = sqlc.narg('team')` reads badly at two filters and is unreadable at five, because every predicate carries its own null-check. It also costs a plan: Postgres rarely uses an index for a disjunction whose left branch is a parameter null-check, so the query degrades to a sequential scan exactly when the filter would have helped most. In practice these queries get written and then quietly bypassed — boombot's `GetActiveAlerts` ended up with four filter parameters that were all no-ops.

User-selectable ordering has no workaround at all. `ORDER BY` cannot be parameterised, so the only way to sort by a column the user picked is to concatenate it into the SQL, which is an injection bug. Tables therefore ship with a hardcoded order, or with sortable headers that are not wired to anything.

`pkg/pgutil/dynamic` covers the plumbing: it derives the column list from the SQLC-generated model, runs the query and scans the result back into that same model. The query itself stays in the project, written with go-sqlbuilder, because the columns and the filters are the project's own.

## Preconditions

- **Go 1.27.** The package exposes `Select`, `One` and `Count` as generic methods on `dynamic.Table`, and a method may only declare its own type parameters from Go 1.27 on. A project on an older Go cannot adopt this.

## Hints

- This is a fallback, not a replacement. Any query SQLC can express stays a `query_*.sql` file. Do not convert working static queries.
- Requires `emit_db_tags: true` in `sqlc.yaml`. It is already the canonical setting; check it before starting, because without it `Select` panics on the first call.
- **A dynamic query reads one relation and never joins.** Put the joins and `jsonb_agg` into a view with a repeatable `R__*.sql` migration and point the query at the view. A jsonb column deserialises straight into a nested struct field.
- The query belongs in package `sqlc`, next to the generated code, because it needs the unexported connection field. Keeping it there also stops go-sqlbuilder leaking into the handler package.
- Give each dynamic table one `func (q *Queries) <table>() dynamic.Table` accessor. The relation name and the connection then meet in exactly one place, and because it reads `q.db` at call time it follows `WithTx` into a transaction for free.
- The row type appears only in the result, so it can never be inferred: always write `Select[RowType](ctx, ...)`.
- **Never pass a request value into `OrderBy`, a column name or `Expr`.** Values are bound as placeholders; identifiers are not. Map the sort key through a lookup the project owns and fall back to a default on a miss.
- End a paginated ordering with a unique tiebreaker. Without one, `LIMIT`/`OFFSET` over a non-unique sort column repeats and drops rows between pages, which looks like data corruption and is hard to reproduce.
- Pass only the filtering `Query` to `Count`. An ordering or a limit would apply there too and make the total disagree with the list.
- Clamp the page size when it comes from the request. An unclamped `per_page` is an easy way to exhaust memory.
- In `dynamic.Expr`, `?` binds a value, `??` is the literal JSONB `?` operator, and `$` is escaped for you. The format must be a constant.

## Steps

### 1. Add the flat view

If the page needs data from more than one table, add a repeatable migration that defines a view doing the joins and aggregates, then regenerate so the model struct exists:

```
CGO_ENABLED=0 go generate ./pkg/dal/sqlc
```

### 2. Add the dependency

```
go get github.com/huandu/go-sqlbuilder
```

### 3. Write the query

Add `pkg/dal/sqlc/dynamic_<table>.go` in package `sqlc` with the filter struct, the order lookup and a wrapper that calls `dynamic.Select`. Follow the *Package pkg/pgutil/dynamic* section of the SDK docs and `examples/full/pkg/dal/sqlc/dynamic_user_posts.go`.

### 4. Parse the request once

Write one `parse<X>Filter(r *http.Request)` per table and call it from every route that renders it, including HTMX frame routes. Resolve the sort key against the lookup there, falling back to the default.

### 5. Wire the headers and the pager

Link each header to the current URL with the `sort` and `dir` parameters replaced, so the filters survive sorting and paging.

### 6. Delete the old query

Remove the `narg` query from `query_*.sql`, regenerate, and delete any now-unused generated function. Then:

```
./buildutil
```

## Examples

Before — four filter parameters, each with its own null-check, and a fixed order:

```sql
-- name: GetActiveAlerts :many
select *
from boombot.combined_alerts
where resolved_at is null
  and (sqlc.arg(filter_only_unacknowledged)::boolean is false)
  and (sqlc.narg(team_filter)::text is null)
  and (sqlc.narg(project_filter)::text is null or project_name = sqlc.narg(project_filter)::text)
order by observed_at desc;
```

After — the filters are ordinary Go conditionals:

```go
const alertsTable = "boombot.combined_alerts"

type AlertFilter struct {
	Unacknowledged bool
	Team           *string
	Project        *string
}

func (f AlertFilter) where(b *sqlbuilder.SelectBuilder) {
	b.Where("resolved_at is null")

	if f.Unacknowledged {
		b.Where("acknowledgement is null")
	}

	if f.Team != nil {
		b.Where(dynamic.Expr(b, "project->'prp_teams' ?? ?", *f.Team))
	}

	if f.Project != nil {
		b.Where(b.Equal("project_name", *f.Project))
	}
}

func (q *Queries) alerts() dynamic.Table {
	return dynamic.Table{DB: q.db, Name: alertsTable}
}

func (q *Queries) ListAlerts(ctx context.Context, f AlertFilter, order string, limit, offset int) ([]CombinedAlert, error) {
	return q.alerts().Select[CombinedAlert](ctx,
		f.where,
		func(b *sqlbuilder.SelectBuilder) {
			b.OrderBy(alertOrders.resolve(order))
			b.Limit(limit).Offset(offset)
		},
	)
}

func (q *Queries) CountAlerts(ctx context.Context, f AlertFilter) (int, error) {
	return q.alerts().Count(ctx, f.where)
}
```
