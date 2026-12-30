package mcputil

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/logutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/typeutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
)

// authInfoMiddleware makes webutil.AuthInfoFromContext work in tools.
func authInfoMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		extra := req.GetExtra()
		if extra == nil {
			return next(ctx, method, req)
		}

		info := authInfoFromToken(extra.TokenInfo)
		if info == nil {
			return next(ctx, method, req)
		}

		return next(typeutil.ContextWithValueSingleton(ctx, info), method, req)
	}
}

func logMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		call, ok := req.(*mcp.CallToolRequest)
		if !ok {
			return next(ctx, method, req)
		}

		ctx = logutil.Start(ctx, "mcp_tool")
		ctx = logutil.WithField(ctx, "mcp-tool", call.Params.Name)

		info := webutil.AuthInfoFromContext(ctx)
		if info != nil {
			ctx = logutil.WithField(ctx, "mcp-user", info.Username)
		}

		start := time.Now()
		result, err := next(ctx, method, req)
		logger := logutil.Get(ctx).With("mcp-duration", time.Since(start))

		toolResult, _ := result.(*mcp.CallToolResult)
		switch {
		case err != nil:
			logger.Error("MCP tool call failed", "error", err)
		case toolResult != nil && toolResult.IsError:
			logger.Warn("MCP tool returned an error", "error", toolResult.GetError())
		default:
			logger.Info("MCP tool call succeeded")
		}

		return result, err
	}
}
