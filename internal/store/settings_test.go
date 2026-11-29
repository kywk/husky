package store

import (
	"errors"
	"testing"
)

func TestRepositorySettingsValidateBaseBranch(t *testing.T) {
	for _, tc := range []struct {
		branch  string
		wantErr error
	}{
		{"main", nil},
		{"release/main", nil},
		{"husky-tools/main", nil},
		{"previewing/main", nil},
		{"release/preview", nil},
		{"", ErrInvalid},
		{"HEAD", ErrInvalid},
		{"refs/heads/main", ErrInvalid},
		{"release//main", ErrInvalid},
		{"husky", ErrInvalid},
		{"husky/dev", ErrInvalid},
		{"preview", ErrInvalid},
		{"preview/lines/run", ErrInvalid},
	} {
		t.Run(tc.branch, func(t *testing.T) {
			settings := defaultSettings()
			settings.BaseBranch = tc.branch
			if err := settings.validate(); !errors.Is(err, tc.wantErr) {
				t.Fatalf("validate base branch %q returned %v, want %v", tc.branch, err, tc.wantErr)
			}
		})
	}
}
