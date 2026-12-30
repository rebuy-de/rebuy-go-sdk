package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rebuy-de/rebuy-go-sdk/v10/examples/full/pkg/dal/sqlc"
)

type ListUsers struct {
	queries *sqlc.Queries
}

func NewListUsers(queries *sqlc.Queries) *ListUsers {
	return &ListUsers{queries: queries}
}

func (t *ListUsers) Config(server *mcp.Server) error {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_users",
		Title:       "List users",
		Description: "List all users.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, t.call)

	return nil
}

type User struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type ListUsersOutput struct {
	Users []User `json:"users" jsonschema:"newest first"`
}

func (t *ListUsers) call(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ListUsersOutput, error) {
	users, err := t.queries.ListUsers(ctx)
	if err != nil {
		return nil, ListUsersOutput{}, fmt.Errorf("list users: %w", err)
	}

	output := ListUsersOutput{Users: []User{}}
	for _, user := range users {
		output.Users = append(output.Users, User{
			ID:    user.ID.String(),
			Name:  user.Name,
			Email: user.Email,
		})
	}

	return nil, output, nil
}
