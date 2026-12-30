package mcputil_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/digutil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/mcputil"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
	"github.com/stretchr/testify/require"
	"go.uber.org/dig"
)

type whoami struct{}

func newWhoami() *whoami { return &whoami{} }

type out struct {
	User string `json:"user"`
}

func (t *whoami) Config(s *mcp.Server) error {
	mcp.AddTool(s, &mcp.Tool{Name: "whoami"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, out, error) {
		info := webutil.AuthInfoFromContext(ctx)
		if info == nil {
			return nil, out{User: "nobody"}, nil
		}
		return nil, out{User: info.Username}, nil
	})
	return nil
}

type failing struct{}

func newFailing() *failing { return &failing{} }

func (t *failing) Config(s *mcp.Server) error {
	mcp.AddTool(s, &mcp.Tool{Name: "fail"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, out, error) {
		return nil, out{}, errors.New("nope")
	})
	return nil
}

type params struct {
	dig.In
	Handlers []webutil.Handler `group:"handler"`
}

func serve(t *testing.T, auth mcputil.Auth) (string, error) {
	c := dig.New()
	require.NoError(t, errors.Join(
		digutil.ProvideValue(c, mcputil.Info{Name: "test"}),
		digutil.ProvideValue(c, auth),
		mcputil.Provide(c, newWhoami),
		mcputil.Provide(c, newFailing),
		webutil.ProvideHandler(c, mcputil.NewHandler),
	))
	router := chi.NewRouter()
	err := c.Invoke(func(p params) {
		for _, h := range p.Handlers {
			h.Register(router)
		}
	})
	s := httptest.NewServer(router)
	t.Cleanup(s.Close)
	return s.URL, err
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, url string) *mcp.ClientSession {
	s, err := mcp.NewClient(&mcp.Implementation{Name: "t"}, nil).Connect(t.Context(),
		&mcp.StreamableClientTransport{Endpoint: url + "/mcp", HTTPClient: &http.Client{Transport: bearer("dev")}}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func TestZeroAuthFails(t *testing.T) {
	_, err := serve(t, mcputil.Auth{})
	require.ErrorContains(t, err, "Auth is not set")
}

func TestUser(t *testing.T) {
	for want, auth := range map[string]mcputil.Auth{
		"nobody":                  mcputil.NoAuth(),
		"dummy-agent@example.com": mcputil.DevAuth("app:manager"),
	} {
		url, err := serve(t, auth)
		require.NoError(t, err)
		s := connect(t, url)
		tools, err := s.ListTools(t.Context(), nil)
		require.NoError(t, err)
		require.Len(t, tools.Tools, 2)
		r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "whoami"})
		require.NoError(t, err)
		require.Contains(t, r.Content[0].(*mcp.TextContent).Text, want)
		r, err = s.CallTool(t.Context(), &mcp.CallToolParams{Name: "fail"})
		require.NoError(t, err)
		require.True(t, r.IsError)
	}
}

func TestNoToken(t *testing.T) {
	url, err := serve(t, mcputil.DevAuth("app:manager"))
	require.NoError(t, err)
	r, err := http.Post(url+"/mcp", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	require.Equal(t, 401, r.StatusCode)
}
