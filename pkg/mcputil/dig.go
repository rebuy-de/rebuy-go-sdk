package mcputil

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/dig"
)

// Configer is implemented by everything that adds tools, resources or prompts
// to the MCP server.
type Configer interface {
	Config(*mcp.Server) error
}

type ConfigGroup struct {
	dig.In
	All []Configer `group:"mcp_configer"`
}

// Provide injects a Configer, which is picked up by NewHandler.
func Provide(c *dig.Container, fn any) error {
	return c.Provide(fn, dig.Group("mcp_configer"), dig.As(new(Configer)))
}
