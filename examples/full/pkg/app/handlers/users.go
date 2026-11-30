package handlers

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/app/templates"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/dal/sqlc"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/logutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
)

const usersPerPage = 25

// UsersHandler handles the users pages
type UsersHandler struct {
	viewer  *templates.Viewer
	queries *sqlc.Queries
}

// NewUsersHandler creates a new users handler
func NewUsersHandler(
	viewer *templates.Viewer,
	queries *sqlc.Queries,
) *UsersHandler {
	return &UsersHandler{
		viewer:  viewer,
		queries: queries,
	}
}

// Register registers the handler's routes
func (h *UsersHandler) Register(r chi.Router) {
	r.Get("/users", webutil.WrapView(h.handleUsersList))
}

// parseUserPostFilter reads the filters from the query string. It is a
// separate function so that every route rendering this table parses them the
// same way.
func parseUserPostFilter(r *http.Request) sqlc.UserPostFilter {
	filter := sqlc.UserPostFilter{
		Search: r.URL.Query().Get("search"),
	}

	published, err := strconv.ParseBool(r.URL.Query().Get("published"))
	if err == nil {
		filter.Published = &published
	}

	return filter
}

// parseUserPostPage reads the ordering and the window. An unknown sort key
// falls back to the default, so a stale bookmark still renders.
func parseUserPostPage(r *http.Request) sqlc.UserPostPage {
	order := r.URL.Query().Get("sort")

	_, ok := sqlc.UserPostOrders[order]
	if !ok {
		order = sqlc.DefaultUserPostOrder
	}

	number, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || number < 1 {
		number = 1
	}

	return sqlc.UserPostPage{
		Order:      order,
		Descending: r.URL.Query().Get("dir") != "asc",
		Limit:      usersPerPage,
		Offset:     (number - 1) * usersPerPage,
	}
}

// handleUsersList renders the users list page
func (h *UsersHandler) handleUsersList(r *http.Request) webutil.Response {
	ctx := r.Context()
	logger := logutil.Get(ctx)

	filter := parseUserPostFilter(r)
	page := parseUserPostPage(r)

	rows, err := h.queries.ListUserPosts(ctx, filter, page)
	if err != nil {
		logger.Error("failed to fetch user posts from database", "error", err)
		return webutil.ViewError(http.StatusInternalServerError, err)
	}

	total, err := h.queries.CountUserPosts(ctx, filter)
	if err != nil {
		logger.Error("failed to count user posts", "error", err)
		return webutil.ViewError(http.StatusInternalServerError, err)
	}

	usersData := templates.UsersData{
		Rows:  rows,
		Total: total,
		Page:  page,
	}

	return templates.View(http.StatusOK, h.viewer.WithRequest(r).UsersPage(usersData))
}
