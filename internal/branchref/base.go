package branchref

import (
	"errors"
	"fmt"
	"strings"
)

const Heads = "refs/heads/"

// ValidateBaseBranch checks a configured short name for Git syntax and Husky's managed namespaces.
func ValidateBaseBranch(branch string) error {
	if !validShortName(branch) || strings.HasPrefix(branch, Heads) {
		return errors.New("baseBranch must be a Git branch name")
	}
	if isManagedBranch(branch) {
		return fmt.Errorf("baseBranch %q uses a reserved Git namespace", branch)
	}
	return nil
}

// IsManagedBranch reports whether a full ref belongs to a reserved branch namespace.
func IsManagedBranch(ref string) bool {
	name, ok := strings.CutPrefix(ref, Heads)
	return ok && isManagedBranch(name)
}

func isManagedBranch(branch string) bool {
	root, _, _ := strings.Cut(branch, "/")
	return root == "husky" || root == "preview"
}

func validShortName(branch string) bool {
	if branch == "" || branch == "HEAD" || branch == "@" ||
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
