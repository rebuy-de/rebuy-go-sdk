package mcputil

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/rebuy-de/rebuy-go-sdk/v10/pkg/webutil"
)

const authInfoKey = "authInfo"

// Auth decides who can use the MCP server. The zero value is invalid, so that a
// missing configuration does not open the server to everybody.
type Auth struct {
	wrap     func(http.Handler) http.Handler
	metadata func(Info) http.Handler
}

type AuthConfig struct {
	ConfigURL string
	BaseURL   string
	Audience  string

	// Role has the form `client:role` for resource roles, like in
	// webutil.DevAuthMiddleware. Everything else is a realm role.
	Role string
}

// NoAuth lets everybody use the MCP server.
func NoAuth() Auth {
	return Auth{wrap: func(next http.Handler) http.Handler { return next }}
}

// NewAuth accepts access tokens from Keycloak that have the configured audience
// and role.
func NewAuth(ctx context.Context, config AuthConfig) (Auth, error) {
	if config.Audience == "" || config.Role == "" {
		return Auth{}, errors.New("audience and role are required")
	}

	provider, err := oidc.NewProvider(ctx, config.ConfigURL)
	if err != nil {
		return Auth{}, fmt.Errorf("init OIDC provider: %w", err)
	}

	baseURL := strings.TrimRight(config.BaseURL, "/")
	verifier := keycloakVerifier(provider.Verifier(&oidc.Config{ClientID: config.Audience}))

	return Auth{
		wrap: requireToken(verifier, config.Role, baseURL+metadataPath),
		metadata: func(info Info) http.Handler {
			return auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
				Resource:               baseURL + Path,
				ResourceName:           info.Name,
				AuthorizationServers:   []string{config.ConfigURL},
				BearerMethodsSupported: []string{"header"},
			})
		},
	}, nil
}

// DevAuth accepts only the token "dev" and is only for local development.
func DevAuth(role string) Auth {
	verifier := func(_ context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
		if raw != "dev" {
			return nil, auth.ErrInvalidToken
		}

		info := webutil.AuthInfo{Username: "dummy-agent@example.com", Name: "Dummy Agent"}
		client, name, isResource := strings.Cut(role, ":")
		if isResource {
			info.ResourceAccess = map[string]webutil.AuthRoles{client: {Roles: []string{name}}}
		} else {
			info.RealmAccess.Roles = []string{role}
		}

		return tokenInfo(info, time.Now().Add(time.Hour)), nil
	}

	return Auth{wrap: requireToken(verifier, role, "")}
}

func keycloakVerifier(verifier *oidc.IDTokenVerifier) auth.TokenVerifier {
	return func(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
		token, err := verifier.Verify(ctx, raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
		}

		var claims struct {
			webutil.AuthInfo
			Type string `json:"typ"`
		}
		err = token.Claims(&claims)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", auth.ErrInvalidToken, err)
		}

		// Keycloak signs ID tokens with the same key, but they are not meant
		// for API access.
		if claims.Type != "Bearer" {
			return nil, fmt.Errorf("%w: not an access token", auth.ErrInvalidToken)
		}

		if claims.Username == "" {
			return nil, fmt.Errorf("%w: preferred_username is missing", auth.ErrInvalidToken)
		}

		return tokenInfo(claims.AuthInfo, token.Expiry), nil
	}
}

func tokenInfo(info webutil.AuthInfo, expiry time.Time) *auth.TokenInfo {
	return &auth.TokenInfo{
		UserID:     info.Username,
		Expiration: expiry,
		Extra:      map[string]any{authInfoKey: &info},
	}
}

func requireToken(verifier auth.TokenVerifier, role, metadataURL string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return auth.RequireBearerToken(verifier, &auth.RequireBearerTokenOptions{
			ResourceMetadataURL: metadataURL,
		})(requireRole(role, next))
	}
}

// requireRole does not send an "insufficient_scope" challenge, because a new
// login cannot add the role.
func requireRole(role string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hasRole(authInfoFromToken(auth.TokenInfoFromContext(r.Context())), role) {
			http.Error(w, "the role "+role+" is required", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func hasRole(info *webutil.AuthInfo, role string) bool {
	if info == nil {
		return false
	}

	client, name, isResource := strings.Cut(role, ":")
	if isResource {
		return info.HasResourceRole(client, name)
	}

	return info.HasRole(role)
}

func authInfoFromToken(token *auth.TokenInfo) *webutil.AuthInfo {
	if token == nil {
		return nil
	}

	info, _ := token.Extra[authInfoKey].(*webutil.AuthInfo)
	return info
}
