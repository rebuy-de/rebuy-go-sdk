package sqlc

import (
	"context"

	sqlbuilder "github.com/huandu/go-sqlbuilder"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/pgutil/dynamic"
)

const userPostsTable = "full_example.user_posts"

// UserPostOrders maps the sort keys the page accepts to SQL. The request only
// ever supplies a key, because an ORDER BY expression is not a bound value and
// would otherwise be an injection.
var UserPostOrders = map[string]string{
	"name":    "lower(user_name)",
	"title":   "lower(post_title)",
	"status":  "post_status",
	"created": "post_created_at",
}

const DefaultUserPostOrder = "created"

// UserPostFilter is the set of filters the user posts page offers.
type UserPostFilter struct {
	Search    string
	Published *bool
}

func (f UserPostFilter) where(b *sqlbuilder.SelectBuilder) {
	if f.Search != "" {
		pattern := "%" + f.Search + "%"
		b.Where(b.Or(
			b.ILike("user_name", pattern),
			b.ILike("user_email", pattern),
			b.ILike("post_title", pattern),
		))
	}

	if f.Published != nil {
		b.Where(b.Equal("post_published", *f.Published))
	}
}

// UserPostPage is the window of the listing that is rendered.
type UserPostPage struct {
	Order      string
	Descending bool
	Limit      int
	Offset     int
}

func (p UserPostPage) orderBy() string {
	expr, ok := UserPostOrders[p.Order]
	if !ok {
		expr = UserPostOrders[DefaultUserPostOrder]
	}

	direction := " asc"
	if p.Descending {
		direction = " desc"
	}

	// post_id breaks ties, because none of the sortable columns is unique and
	// LIMIT/OFFSET over a non-unique order repeats rows between pages.
	return expr + direction + ", post_id asc"
}

func (p UserPostPage) window(b *sqlbuilder.SelectBuilder) {
	b.OrderBy(p.orderBy())
	b.Limit(p.Limit).Offset(p.Offset)
}

// userPosts reads q.db at call time, so the binding follows into a transaction
// opened with WithTx.
func (q *Queries) userPosts() dynamic.Table {
	return dynamic.Table{DB: q.db, Name: userPostsTable}
}

func (q *Queries) ListUserPosts(
	ctx context.Context,
	filter UserPostFilter,
	page UserPostPage,
) ([]FullExampleUserPost, error) {
	return q.userPosts().Select[FullExampleUserPost](ctx, filter.where, page.window)
}

func (q *Queries) CountUserPosts(ctx context.Context, filter UserPostFilter) (int, error) {
	return q.userPosts().Count(ctx, filter.where)
}
