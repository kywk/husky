package branchref

import (
	"regexp"
	"strings"
)

// TicketKey uses the first capture when present, otherwise the entire match.
func TicketKey(pattern *regexp.Regexp, ref string) string {
	match := pattern.FindStringSubmatch(strings.TrimPrefix(ref, Heads))
	if len(match) > 1 {
		return match[1]
	}
	if len(match) == 1 {
		return match[0]
	}
	return ""
}
