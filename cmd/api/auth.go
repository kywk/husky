package main

import (
	"errors"
	"strconv"
	"time"

	"husky/internal/server"
)

func readAuthOptions(getenv func(string) string) (server.Options, *server.OIDCConfig, error) {
	var options server.Options
	if value := getenv("HUSKY_DEV_ADMIN_ENABLED"); value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return options, nil, errors.New("HUSKY_DEV_ADMIN_ENABLED must be a boolean")
		}
		options.DevelopmentAdminEnabled = enabled
	}
	options.DevelopmentAdminToken = getenv("HUSKY_DEV_ADMIN_TOKEN")

	switch getenv("HUSKY_AUTH_MODE") {
	case "", "development":
		return options, nil, nil
	case "oidc":
		if options.DevelopmentAdminEnabled || options.DevelopmentAdminToken != "" {
			return options, nil, errors.New("OIDC requires disabling HUSKY_DEV_ADMIN_ENABLED and unsetting HUSKY_DEV_ADMIN_TOKEN")
		}
		sessionTTL := time.Hour
		if value := getenv("HUSKY_SESSION_TTL"); value != "" {
			var err error
			sessionTTL, err = time.ParseDuration(value)
			if err != nil {
				return options, nil, errors.New("HUSKY_SESSION_TTL must be a Go duration")
			}
		}
		allowAnyUser := false
		if value := getenv("HUSKY_OIDC_ALLOW_ANY_USER"); value != "" {
			var err error
			allowAnyUser, err = strconv.ParseBool(value)
			if err != nil {
				return options, nil, errors.New("HUSKY_OIDC_ALLOW_ANY_USER must be a boolean")
			}
		}
		return options, &server.OIDCConfig{
			PublicBaseURL:    getenv("HUSKY_PUBLIC_BASE_URL"),
			Issuer:           getenv("HUSKY_OIDC_ISSUER"),
			ClientID:         getenv("HUSKY_OIDC_CLIENT_ID"),
			ClientSecretFile: getenv("HUSKY_OIDC_CLIENT_SECRET_FILE"),
			CAFile:           getenv("HUSKY_OIDC_CA_FILE"),
			RequiredRole:     getenv("HUSKY_OIDC_REQUIRED_ROLE"),
			AllowAnyUser:     allowAnyUser,
			SessionTTL:       sessionTTL,
		}, nil
	default:
		return options, nil, errors.New("HUSKY_AUTH_MODE must be development or oidc")
	}
}
