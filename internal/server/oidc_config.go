package server

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
	"unicode"
)

const maxSessionTTL = time.Hour

type OIDCConfig struct {
	PublicBaseURL    string
	Issuer           string
	ClientID         string
	ClientSecretFile string
	CAFile           string
	RequiredRole     string
	// AllowAnyUser 明確宣告接受身分提供者驗過的任何帳號。RequiredRole 有值時仍照常檢查。
	AllowAnyUser bool
	SessionTTL   time.Duration
}

func (config OIDCConfig) publicBase() (*url.URL, error) {
	base, err := httpsURL(config.PublicBaseURL)
	if err != nil || base.RawQuery != "" || base.ForceQuery || base.RawPath != "" {
		return nil, errors.New("HUSKY_PUBLIC_BASE_URL must be an HTTPS URL with a deployment path")
	}
	if base.Path == "" {
		base.Path = "/"
	}
	if !cleanBrowserPath(base.Path) || strings.ContainsAny(base.Path, ",; ") {
		return nil, errors.New("HUSKY_PUBLIC_BASE_URL has an invalid deployment path")
	}
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
	}
	base.Host = strings.ToLower(base.Host)
	if base.Port() == "443" {
		base.Host = strings.TrimSuffix(base.Host, ":443")
	}
	return base, nil
}

func httpsURL(raw string) (*url.URL, error) {
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil ||
		address.Opaque != "" || strings.Contains(raw, "#") {
		return nil, errors.New("expected an HTTPS URL without credentials or a fragment")
	}
	return address, nil
}

func cleanBrowserPath(value string) bool {
	if !strings.HasPrefix(value, "/") || strings.Contains(value, "//") ||
		strings.ContainsAny(value, "\\%") || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	return path.Clean(value) == strings.TrimSuffix(value, "/") || value == "/"
}

func (config OIDCConfig) httpClient() (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if config.CAFile != "" {
		pem, err := os.ReadFile(config.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read HUSKY_OIDC_CA_FILE: %w", err)
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, fmt.Errorf("load system TLS certificates: %w", err)
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("HUSKY_OIDC_CA_FILE contains no PEM certificates")
		}
		transport.TLSClientConfig.RootCAs = roots
	}
	return &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}
