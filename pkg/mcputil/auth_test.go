package mcputil_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/mcputil"
	"github.com/stretchr/testify/require"
)

func TestKeycloakAuth(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	idp := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "k", Algorithm: oidc.RS256}}}
	idpServer := httptest.NewServer(idp)
	t.Cleanup(idpServer.Close)
	idp.SetIssuer(idpServer.URL)

	token := func(key *rsa.PrivateKey, override map[string]any) string {
		claims := map[string]any{
			"iss":                idpServer.URL,
			"aud":                []string{"account", "app-mcp"},
			"exp":                time.Now().Add(time.Hour).Unix(),
			"typ":                "Bearer",
			"preferred_username": "agent-user",
			"resource_access":    map[string]any{"app": map[string]any{"roles": []string{"manager"}}},
		}
		for name, value := range override {
			claims[name] = value
		}

		raw, err := json.Marshal(claims)
		require.NoError(t, err)
		return oidctest.SignIDToken(key, "k", oidc.RS256, string(raw))
	}

	auth, err := mcputil.NewAuth(t.Context(), mcputil.AuthConfig{
		ConfigURL: idpServer.URL,
		BaseURL:   "https://app.example/",
		Audience:  "app-mcp",
		Role:      "app:manager",
	})
	require.NoError(t, err)

	url, err := serve(t, auth)
	require.NoError(t, err)

	cases := []struct {
		name  string
		token string
		want  int
	}{
		{"valid", token(key, nil), http.StatusOK},
		{"missing", "", http.StatusUnauthorized},
		{"dev-token", "dev", http.StatusUnauthorized},
		{"forged-signature", token(otherKey, nil), http.StatusUnauthorized},
		{"other-audience", token(key, map[string]any{"aud": "app"}), http.StatusUnauthorized},
		{"other-issuer", token(key, map[string]any{"iss": "https://example.com"}), http.StatusUnauthorized},
		{"expired", token(key, map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}), http.StatusUnauthorized},
		{"id-token", token(key, map[string]any{"typ": "ID"}), http.StatusUnauthorized},
		{"no-username", token(key, map[string]any{"preferred_username": ""}), http.StatusUnauthorized},
		{"no-role", token(key, map[string]any{"resource_access": nil}), http.StatusForbidden},
		{"realm-role", token(key, map[string]any{
			"resource_access": nil,
			"realm_access":    map[string]any{"roles": []string{"manager", "app:manager"}},
		}), http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}`
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+mcputil.Path, strings.NewReader(body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, tc.want, resp.StatusCode)

			if tc.want == http.StatusUnauthorized {
				require.Contains(t, resp.Header.Get("WWW-Authenticate"),
					`resource_metadata="https://app.example/.well-known/oauth-protected-resource/mcp"`)
			}
		})
	}

	resp, err := http.Get(url + "/.well-known/oauth-protected-resource/mcp")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"resource": "https://app.example/mcp",
		"resource_name": "test",
		"authorization_servers": ["`+idpServer.URL+`"],
		"bearer_methods_supported": ["header"]
	}`, string(body))
}

func TestNewAuthNeedsAudienceAndRole(t *testing.T) {
	_, err := mcputil.NewAuth(t.Context(), mcputil.AuthConfig{Audience: "app-mcp"})
	require.Error(t, err)

	_, err = mcputil.NewAuth(t.Context(), mcputil.AuthConfig{Role: "app:manager"})
	require.Error(t, err)
}
