package branchref

import (
	"fmt"
	"path"
	"strings"
)

// Overlap reports whether two names use the same ref or a shared Git ref path.
func Overlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// ValidateSuccessBranch checks a custom short name against Git syntax and the
// namespaces owned by Husky, the release workflow, and ticket tracking.
func ValidateSuccessBranch(branch, base string, ticketPatterns ...string) error {
	if len(branch) > 1024 || !validShortName(branch) {
		return fmt.Errorf("successBranch %q must be a short Git branch name", branch)
	}
	if Overlap(branch, "refs") || isManagedBranch(branch) {
		return fmt.Errorf("successBranch %q uses a reserved Git namespace", branch)
	}
	if Overlap(branch, "main") || Overlap(branch, base) {
		return fmt.Errorf("successBranch %q overlaps a protected base branch", branch)
	}
	for _, ticketPattern := range ticketPatterns {
		if ticketPattern == "" {
			continue
		}
		overlaps, err := ticketOverlap(ticketPattern, branch)
		if err != nil {
			return fmt.Errorf("invalid ticketBranchPattern: %w", err)
		}
		if overlaps {
			return fmt.Errorf("successBranch %q overlaps ticketBranchPattern %q", branch, ticketPattern)
		}
	}
	return nil
}

// MatchesTicketBranch reports whether any configured glob matches a short branch name.
func MatchesTicketBranch(branch string, patterns []string) bool {
	for _, pattern := range patterns {
		if match, _ := path.Match(pattern, branch); match {
			return true
		}
	}
	return false
}

func ticketOverlap(pattern, branch string) (bool, error) {
	for name := branch; ; {
		matched, err := path.Match(pattern, name)
		if err != nil || matched {
			return matched, err
		}
		slash := strings.LastIndexByte(name, '/')
		if slash < 0 {
			break
		}
		name = name[:slash]
	}
	// A branch may occupy a directory that the ticket glob needs. Only a
	// literal (possibly escaped) slash or a character class can match the slash.
	directory := branch + "/"
	for i := 1; i < len(pattern); i++ {
		if pattern[i-1] != '/' && pattern[i-1] != ']' {
			continue
		}
		if matched, _ := path.Match(pattern[:i], directory); matched {
			return true, nil
		}
	}
	return false, nil
}
