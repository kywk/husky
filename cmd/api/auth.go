package main

import (
	"errors"
	"strconv"

	"husky/internal/server"
)

func readAuthOptions(getenv func(string) string) (server.Options, *server.LDAPConfig, error) {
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
	case "ldap":
		if options.DevelopmentAdminEnabled || options.DevelopmentAdminToken != "" {
			return options, nil, errors.New("LDAP requires disabling HUSKY_DEV_ADMIN_ENABLED and unsetting HUSKY_DEV_ADMIN_TOKEN")
		}
		config, err := server.ReadLDAPConfig(getenv)
		return options, config, err
	default:
		return options, nil, errors.New("HUSKY_AUTH_MODE must be development or ldap")
	}
}
