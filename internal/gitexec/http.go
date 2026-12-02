package gitexec

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
)

func gitHTTPConfig(repo Repository) (env, secrets []string, err error) {
	scheme, _, _ := strings.Cut(repo.Remote, ":")
	if !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") {
		if repo.HTTPToken != "" || repo.HTTPUsername != "" {
			return nil, nil, errors.New("Git HTTP credentials require an HTTP(S) remote")
		}
		return nil, nil, nil
	}
	endpoint, err := url.Parse(repo.Remote)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || strings.ContainsAny(repo.Remote, "?#") {
		return nil, nil, errors.New("Git HTTP remote must be an absolute URL without credentials, query, or fragment")
	}
	env = []string{"GIT_CONFIG_KEY_0=http.followRedirects", "GIT_CONFIG_VALUE_0=false"}
	if repo.SkipTLSVerify && endpoint.Scheme == "https" {
		env = append(env, "GIT_SSL_NO_VERIFY=true")
	}
	if repo.HTTPToken == "" {
		if repo.HTTPUsername != "" {
			return nil, nil, errors.New("Git HTTP username requires a token")
		}
		return append(env, "GIT_CONFIG_COUNT=1"), nil, nil
	}
	username := repo.HTTPUsername
	if username == "" {
		username = "oauth2"
	}
	if strings.TrimSpace(username) == "" || strings.ContainsAny(username, ":\r\n\x00") {
		return nil, nil, errors.New("invalid Git HTTP username")
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(username + ":" + repo.HTTPToken))
	return append(env,
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_1=http."+endpoint.String()+".extraHeader",
		"GIT_CONFIG_VALUE_1=Authorization: Basic "+encoded,
		"GIT_ASKPASS=", "SSH_ASKPASS=",
	), []string{encoded, repo.HTTPToken, url.PathEscape(repo.HTTPToken), url.QueryEscape(repo.HTTPToken)}, nil
}
