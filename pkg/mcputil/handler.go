package mcputil

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/cmdutil"
)

const (
	Path         = "/mcp"
	metadataPath = "/.well-known/oauth-protected-resource" + Path
	maxBodySize  = 1 << 20
)

type Info struct {
	Name         string
	Title        string
	Instructions string
}

type Handler struct {
	info   Info
	auth   Auth
	server *mcp.Server
}

func NewHandler(info Info, auth Auth, configers ConfigGroup) (*Handler, error) {
	if info.Name == "" {
		return nil, errors.New("mcputil.Info needs a name")
	}

	if auth.wrap == nil {
		return nil, errors.New("mcputil.Auth is not set, use NewAuth, DevAuth or NoAuth")
	}

	server := mcp.NewServer(
		&mcp.Implementation{Name: info.Name, Title: info.Title, Version: cmdutil.Version},
		&mcp.ServerOptions{Instructions: info.Instructions},
	)
	server.AddReceivingMiddleware(authInfoMiddleware, logMiddleware)

	for _, c := range configers.All {
		err := c.Config(server)
		if err != nil {
			return nil, fmt.Errorf("configure MCP server with %T: %w", c, err)
		}
	}

	return &Handler{info: info, auth: auth, server: server}, nil
}

func (h *Handler) Register(router chi.Router) {
	// Stateless, because sessions in memory do not work with several replicas
	// and do not survive a rollout.
	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return h.server },
		&mcp.StreamableHTTPOptions{
			Stateless:           true,
			JSONResponse:        true,
			MaxRequestBodyBytes: maxBodySize,
		},
	)

	router.Handle(Path, h.auth.wrap(handler))

	if h.auth.metadata != nil {
		router.Handle(metadataPath, h.auth.metadata(h.info))
	}
}
