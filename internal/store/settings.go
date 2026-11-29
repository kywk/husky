package store

import (
	"context"
	"fmt"
	"math"
	"path"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Settings struct {
	BaseBranch          string             `json:"baseBranch"`
	TicketBranchPattern string             `json:"ticketBranchPattern"`
	TicketKeyPattern    string             `json:"ticketKeyPattern"`
	ScanIntervalSeconds int                `json:"scanIntervalSeconds"`
	DebounceSeconds     int                `json:"debounceSeconds"`
	DebounceMaxSeconds  int                `json:"debounceMaxSeconds"`
	Environments        EnvironmentTargets `json:"environments"`
}

type EnvironmentTargets struct {
	DEV string `json:"DEV"`
	QAS string `json:"QAS"`
	REG string `json:"REG"`
}

type SettingsPatch struct {
	BaseBranch          *string `json:"baseBranch"`
	TicketBranchPattern *string `json:"ticketBranchPattern"`
	TicketKeyPattern    *string `json:"ticketKeyPattern"`
	ScanIntervalSeconds *int    `json:"scanIntervalSeconds"`
	DebounceSeconds     *int    `json:"debounceSeconds"`
	DebounceMaxSeconds  *int    `json:"debounceMaxSeconds"`
	Environments        struct {
		DEV *string `json:"DEV"`
		QAS *string `json:"QAS"`
		REG *string `json:"REG"`
	} `json:"environments"`
}

func defaultSettings() Settings {
	return Settings{
		BaseBranch:          "main",
		TicketBranchPattern: "ticket/*",
		TicketKeyPattern:    `([A-Z][A-Z0-9]*-[0-9]+)`,
		ScanIntervalSeconds: 300,
		DebounceSeconds:     10,
		DebounceMaxSeconds:  60,
		Environments:        EnvironmentTargets{DEV: "DEV", QAS: "QAS", REG: "REG"},
	}
}

func (s *Store) UpdateBoardSettings(ctx context.Context, boardID string, patch SettingsPatch) (Binding, error) {
	if !uuidPattern.MatchString(boardID) {
		return Binding{}, ErrNotFound
	}
	var binding Binding
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := scanBinding(tx.QueryRow(ctx, bindingSelect+` WHERE b.id = $1 FOR UPDATE OF b`, boardID))
		if err != nil {
			return notFound(err)
		}
		current.Settings = patch.apply(current.Settings)
		if err := current.Settings.validate(); err != nil {
			return err
		}
		args := append(current.Settings.values(), boardID)
		_, err = tx.Exec(ctx, `UPDATE boards SET
			base_branch = $1, ticket_branch_pattern = $2, ticket_key_pattern = $3,
			scan_interval_seconds = $4, debounce_seconds = $5, debounce_max_seconds = $6,
			dev_environment = $7, qas_environment = $8, reg_environment = $9
			WHERE id = $10`, args...)
		binding = current
		return err
	})
	return binding, err
}

func (patch SettingsPatch) apply(settings Settings) Settings {
	settings.BaseBranch = valueOr(settings.BaseBranch, patch.BaseBranch)
	settings.TicketBranchPattern = valueOr(settings.TicketBranchPattern, patch.TicketBranchPattern)
	settings.TicketKeyPattern = valueOr(settings.TicketKeyPattern, patch.TicketKeyPattern)
	settings.ScanIntervalSeconds = valueOr(settings.ScanIntervalSeconds, patch.ScanIntervalSeconds)
	settings.DebounceSeconds = valueOr(settings.DebounceSeconds, patch.DebounceSeconds)
	settings.DebounceMaxSeconds = valueOr(settings.DebounceMaxSeconds, patch.DebounceMaxSeconds)
	settings.Environments.DEV = valueOr(settings.Environments.DEV, patch.Environments.DEV)
	settings.Environments.QAS = valueOr(settings.Environments.QAS, patch.Environments.QAS)
	settings.Environments.REG = valueOr(settings.Environments.REG, patch.Environments.REG)
	return settings
}

func valueOr[T any](current T, replacement *T) T {
	if replacement != nil {
		return *replacement
	}
	return current
}

func (settings Settings) validate() error {
	if !validBranchName(settings.BaseBranch) {
		return fmt.Errorf("%w: baseBranch must be a Git branch name", ErrInvalid)
	}
	if _, err := path.Match(settings.TicketBranchPattern, ""); err != nil || !nonblank(settings.TicketBranchPattern) {
		return fmt.Errorf("%w: ticketBranchPattern must be a glob", ErrInvalid)
	}
	if _, err := regexp.Compile(settings.TicketKeyPattern); err != nil || !nonblank(settings.TicketKeyPattern) {
		return fmt.Errorf("%w: ticketKeyPattern must be a regular expression", ErrInvalid)
	}
	for _, field := range []struct {
		name  string
		value int
	}{
		{"scanIntervalSeconds", settings.ScanIntervalSeconds},
		{"debounceSeconds", settings.DebounceSeconds},
		{"debounceMaxSeconds", settings.DebounceMaxSeconds},
	} {
		if field.value < 1 || field.value > math.MaxInt32 {
			return fmt.Errorf("%w: %s must be a positive integer of at most 2147483647", ErrInvalid, field.name)
		}
	}
	for _, target := range []string{settings.Environments.DEV, settings.Environments.QAS, settings.Environments.REG} {
		if !nonblank(target) {
			return fmt.Errorf("%w: environment targets must be nonempty", ErrInvalid)
		}
	}
	return nil
}

func (settings Settings) values() []any {
	return []any{
		settings.BaseBranch, settings.TicketBranchPattern, settings.TicketKeyPattern,
		settings.ScanIntervalSeconds, settings.DebounceSeconds, settings.DebounceMaxSeconds,
		settings.Environments.DEV, settings.Environments.QAS, settings.Environments.REG,
	}
}

func nonblank(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0)
}

func validBranchName(branch string) bool {
	if branch == "" || branch == "@" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "refs/heads/") ||
		strings.HasSuffix(branch, ".") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") ||
		strings.ContainsAny(branch, ` ~^:?*[\`) {
		return false
	}
	if strings.ContainsFunc(branch, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return false
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
