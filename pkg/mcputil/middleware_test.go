package mcputil

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestIsClientError(t *testing.T) {
	require.True(t, isClientError(&jsonrpc.Error{Code: jsonrpc.CodeInvalidParams}))
	require.False(t, isClientError(&jsonrpc.Error{Code: jsonrpc.CodeInternalError}))
	require.False(t, isClientError(errors.New("database is down")))
	require.False(t, isClientError(nil))
}

func TestUnknownToolIsClientError(t *testing.T) {
	var got error
	server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "known"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return nil, nil, nil
	})
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if method == "tools/call" {
				got = err
			}
			return result, err
		}
	})

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	_, err := server.Connect(t.Context(), serverTransport, nil)
	require.NoError(t, err)

	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), clientTransport, nil)
	require.NoError(t, err)
	defer session.Close()

	_, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "unknown"})
	require.Error(t, err)
	require.True(t, isClientError(got))
}

func TestNewHandlerNeedsName(t *testing.T) {
	_, err := NewHandler(Info{}, NoAuth(), ConfigGroup{})
	require.ErrorContains(t, err, "needs a name")
}
