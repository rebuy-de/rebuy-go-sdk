---
id: M0012
title: Adopt mcputil for MCP servers
date: 2026-12-30
sdk_version: v10
type: minor
---

# Adopt mcputil for MCP servers

## Reasoning

Projects with an MCP server had their own copy of the transport setup, the Keycloak token check and the OAuth metadata. `pkg/mcputil` contains these parts now. Tools are registered with dig, like workers and handlers.

This applies only to projects that import `github.com/modelcontextprotocol/go-sdk`.

## Hints

- `mcputil.Auth` is mandatory. A server that is open on purpose must provide `mcputil.NoAuth()`.
- The path is always `/mcp`. If the project uses a different path, the clients must change their configuration.
- The server version is now `cmdutil.Version`.
- Request bodies are limited to 1 MiB.
- The SDK logs each tool call. Remove your own log lines only if they do not contain more data.
- `req.Extra.TokenInfo.UserID` still works, but `webutil.AuthInfoFromContext(ctx)` also contains the roles.

## Steps

1. Move each tool into its own file in `pkg/app/mcptools`. Each tool is a type with a `Config(server *mcp.Server) error` method that contains the `mcp.AddTool` call.
2. Remove the HTTP handler, the token verifier and the metadata route.
3. Provide `mcputil.Info` and register the tools and the handler in `cmd/server.go`.
4. Provide `mcputil.Auth` in the runners: `NewAuth` or `NoAuth` for production and `DevAuth` for development.

## Examples

Before:

```go
c.Provide(mcptools.New),
webutil.ProvideHandler(c, handlers.NewMCPHandler),
```

After:

```go
digutil.ProvideValue(c, mcputil.Info{Name: "my-app", Title: "My App", Instructions: mcptools.Instructions}),
digutil.ProvideValue(c, mcputil.NoAuth()),
mcputil.Provide(c, mcptools.NewListUsers),
mcputil.Provide(c, mcptools.NewGetUser),
webutil.ProvideHandler(c, mcputil.NewHandler),
```
