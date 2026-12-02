package provider

import "errors"

type ProjectScope struct {
	BaseURL          string
	AccessToken      string
	GroupIdentifier  string
	IncludeSubgroups bool
	SkipTLSVerify    bool
}

type Project struct {
	ID            string
	Name          string
	Path          string
	DefaultBranch string
	Visibility    string
	Archived      bool
}

var (
	ErrProjectCursor       = errors.New("invalid project cursor")
	ErrProjectOutsideGroup = errors.New("project is outside the configured group")
	ErrProjectAccessDenied = errors.New("project catalog access denied")
	ErrProjectNotFound     = errors.New("project or group not found")
	ErrProjectRateLimited  = errors.New("project catalog rate limited")
)
