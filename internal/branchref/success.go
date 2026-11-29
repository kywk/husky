package branchref

import (
	"fmt"
	"path"
	"strings"
)

const Heads = "refs/heads/"

func IsManagedBranch(ref string) bool {
	return strings.HasPrefix(ref, Heads+"husky/") || strings.HasPrefix(ref, Heads+"preview/")
}

// Overlap reports whether two names use the same ref or a shared Git ref path.
func Overlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// ValidateSuccessBranch checks a custom short name against Git syntax and the
// namespaces owned by Husky, the release workflow, and ticket tracking.
func ValidateSuccessBranch(branch, base, ticketPattern string) error {
	if !validShortName(branch) {
		return fmt.Errorf("successBranch %q must be a short Git branch name", branch)
	}
	root, _, _ := strings.Cut(branch, "/")
	if root == "refs" || root == "preview" || root == "husky" {
		return fmt.Errorf("successBranch %q uses a reserved Git namespace", branch)
	}
	if Overlap(branch, "main") || Overlap(branch, base) {
		return fmt.Errorf("successBranch %q overlaps a protected base branch", branch)
	}
	if ticketPattern != "" {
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

func validShortName(branch string) bool {
	if branch == "" || branch == "HEAD" || branch == "@" || len(branch) > 1024 ||
		strings.HasPrefix(branch, "-") || strings.HasSuffix(branch, ".") ||
		strings.Contains(branch, "..") || strings.Contains(branch, "@{") ||
		strings.ContainsAny(branch, ` ~^:?*[\`) ||
		strings.ContainsFunc(branch, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return false
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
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
