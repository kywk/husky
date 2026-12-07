package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"husky/internal/domain"
)

var (
	errOIDCUnavailable = errors.New("OIDC authentication unavailable")
	errOIDCInvalid     = errors.New("OIDC authentication invalid")
)

type oidcClient struct {
	base           *url.URL
	issuer         string
	requireIssuer  bool
	requiredRole   string
	logoutEndpoint *url.URL
	http           *http.Client
	oauth          oauth2.Config
	verifier       *oidc.IDTokenVerifier
}

func newOIDCClient(ctx context.Context, config OIDCConfig) (*oidcClient, error) {
	base, err := config.publicBase()
	if err != nil {
		return nil, err
	}
	issuer, err := httpsURL(config.Issuer)
	if err != nil || issuer.RawQuery != "" || issuer.ForceQuery {
		return nil, errors.New("HUSKY_OIDC_ISSUER must be an HTTPS issuer URL without a query")
	}
	if config.ClientID == "" || strings.ContainsFunc(config.ClientID, unicode.IsSpace) {
		return nil, errors.New("HUSKY_OIDC_CLIENT_ID must be a nonempty client ID")
	}
	if config.RequiredRole == "" && !config.AllowAnyUser {
		return nil, errors.New("OIDC requires HUSKY_OIDC_REQUIRED_ROLE, or HUSKY_OIDC_ALLOW_ANY_USER=true to admit every authenticated account")
	}
	if config.ClientSecretFile == "" {
		return nil, errors.New("HUSKY_OIDC_CLIENT_SECRET_FILE must be set")
	}
	secret, err := os.ReadFile(config.ClientSecretFile)
	if err != nil {
		return nil, fmt.Errorf("read HUSKY_OIDC_CLIENT_SECRET_FILE: %w", err)
	}
	clientSecret := strings.TrimSpace(string(secret))
	if clientSecret == "" || strings.ContainsFunc(clientSecret, unicode.IsControl) {
		return nil, errors.New("HUSKY_OIDC_CLIENT_SECRET_FILE has an invalid client secret")
	}
	client, err := config.httpClient()
	if err != nil {
		return nil, err
	}
	oidcContext := oidc.ClientContext(ctx, client)
	discovery, err := oidc.NewProvider(oidcContext, config.Issuer)
	if err != nil {
		// The library's discovery errors can include arbitrary upstream response bodies.
		return nil, errors.New("OIDC discovery failed for HUSKY_OIDC_ISSUER")
	}
	var metadata struct {
		JWKSURL       string   `json:"jwks_uri"`
		EndSessionURL string   `json:"end_session_endpoint"`
		AuthMethods   []string `json:"token_endpoint_auth_methods_supported"`
		PKCEMethods   []string `json:"code_challenge_methods_supported"`
		RequireIssuer bool     `json:"authorization_response_iss_parameter_supported"`
	}
	if err := discovery.Claims(&metadata); err != nil {
		return nil, errors.New("OIDC discovery metadata is invalid")
	}
	endpoint := discovery.Endpoint()
	for _, address := range []string{endpoint.AuthURL, endpoint.TokenURL, metadata.JWKSURL} {
		if _, err := httpsURL(address); err != nil {
			return nil, errors.New("OIDC discovery endpoints must use HTTPS")
		}
	}
	if len(metadata.AuthMethods) > 0 && !slices.Contains(metadata.AuthMethods, "client_secret_basic") {
		return nil, errors.New("OIDC provider must support client_secret_basic")
	}
	if len(metadata.PKCEMethods) > 0 && !slices.Contains(metadata.PKCEMethods, "S256") {
		return nil, errors.New("OIDC provider must support PKCE S256")
	}
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	var logoutEndpoint *url.URL
	if metadata.EndSessionURL != "" {
		logoutEndpoint, err = httpsURL(metadata.EndSessionURL)
		if err != nil {
			return nil, errors.New("OIDC end_session_endpoint must use HTTPS")
		}
	}
	return &oidcClient{
		base: base, issuer: config.Issuer, requireIssuer: metadata.RequireIssuer,
		requiredRole: config.RequiredRole, logoutEndpoint: logoutEndpoint, http: client,
		oauth: oauth2.Config{
			ClientID: config.ClientID, ClientSecret: clientSecret, Endpoint: endpoint,
			RedirectURL: base.JoinPath("auth", "callback").String(),
			Scopes:      []string{oidc.ScopeOpenID, "profile", "email"},
		},
		verifier: discovery.VerifierContext(oidcContext, &oidc.Config{ClientID: config.ClientID}),
	}, nil
}

func (c *oidcClient) authorizationURL(attempt loginAttempt) string {
	return c.oauth.AuthCodeURL(attempt.state, oauth2.S256ChallengeOption(attempt.verifier),
		oidc.Nonce(attempt.nonce))
}

func (c *oidcClient) exchange(ctx context.Context, code string, attempt loginAttempt) (domain.OIDCIdentity, error) {
	token, err := c.oauth.Exchange(oidc.ClientContext(ctx, c.http), code, oauth2.VerifierOption(attempt.verifier))
	if err != nil {
		var rejected *oauth2.RetrieveError
		if errors.As(err, &rejected) && rejected.ErrorCode == "invalid_grant" {
			return domain.OIDCIdentity{}, errOIDCInvalid
		}
		return domain.OIDCIdentity{}, errOIDCUnavailable
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return domain.OIDCIdentity{}, errOIDCInvalid
	}
	id, err := c.verifier.Verify(ctx, raw)
	if err != nil || id.Issuer != c.issuer ||
		id.Subject == "" || len(id.Subject) > 255 || id.Subject != strings.TrimSpace(id.Subject) ||
		subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(attempt.nonce)) != 1 {
		return domain.OIDCIdentity{}, errOIDCInvalid
	}
	var claims struct {
		Name            string   `json:"name"`
		Username        string   `json:"preferred_username"`
		Email           string   `json:"email"`
		AuthorizedParty string   `json:"azp"`
		Roles           []string `json:"husky_roles"`
	}
	if err := id.Claims(&claims); err != nil {
		return domain.OIDCIdentity{}, errOIDCInvalid
	}
	if (len(id.Audience) > 1 || claims.AuthorizedParty != "") && claims.AuthorizedParty != c.oauth.ClientID {
		return domain.OIDCIdentity{}, errOIDCInvalid
	}
	if c.requiredRole != "" && !slices.Contains(claims.Roles, c.requiredRole) {
		return domain.OIDCIdentity{}, ErrForbidden
	}
	name := strings.TrimSpace(claims.Name)
	if name == "" {
		name = strings.TrimSpace(claims.Username)
	}
	return domain.OIDCIdentity{Issuer: id.Issuer, Subject: id.Subject, DisplayName: name, Email: claims.Email}, nil
}

func (c *oidcClient) returnPath(raw string) (string, bool) {
	if raw == "" {
		return c.base.Path, true
	}
	if len(raw) > maxReturnPath || !strings.HasPrefix(raw, "/") || strings.ContainsFunc(raw, unicode.IsControl) {
		return "", false
	}
	target, err := url.Parse(raw)
	if err != nil || target.IsAbs() || target.Host != "" || target.Opaque != "" ||
		!cleanBrowserPath(target.Path) || strings.Contains(strings.ToLower(target.EscapedPath()), "%2f") ||
		!strings.HasPrefix(target.Path, c.base.Path) {
		return "", false
	}
	relative := strings.TrimPrefix(target.Path, c.base.Path)
	firstSegment, _, _ := strings.Cut(relative, "/")
	if firstSegment == "auth" || firstSegment == "api" {
		return "", false
	}
	result := target.String()
	if len(result) > maxReturnPath {
		return "", false
	}
	return result, true
}

func (c *oidcClient) logoutURL() string {
	if c.logoutEndpoint == nil {
		return ""
	}
	target := *c.logoutEndpoint
	query := target.Query()
	query.Set("client_id", c.oauth.ClientID)
	query.Set("post_logout_redirect_uri", c.base.String())
	target.RawQuery = query.Encode()
	return target.String()
}
