// Package mcputil serves an MCP server and integrates it with dependency
// injection, authentication and logging.
//
// Tools implement Configer and are registered with Provide:
//
//	digutil.ProvideValue(c, mcputil.Info{Name: "my-app"}),
//	digutil.ProvideValue(c, mcputil.NoAuth()),
//	mcputil.Provide(c, mcptools.New),
//	webutil.ProvideHandler(c, mcputil.NewHandler),
package mcputil
