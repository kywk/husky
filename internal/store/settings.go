package store

import (
	"context"
	"fmt"
	"math"
	"path"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"husky/internal/branchref"
	"husky/internal/domain"
	"husky/internal/message"
)

type Settings struct {
	BaseBranch                     string             `json:"baseBranch"`
	TicketBranchPattern            string             `json:"ticketBranchPattern"`
	AdditionalTicketBranchPatterns []string           `json:"-"`
	TicketKeyPattern               string             `json:"ticketKeyPattern"`
	ScanIntervalSeconds            int                `json:"scanIntervalSeconds"`
	DebounceSeconds                int                `json:"debounceSeconds"`
	DebounceMaxSeconds             int                `json:"debounceMaxSeconds"`
	Environments                   EnvironmentTargets `json:"environments"`
	ProductionEnvironment          string             `json:"productionEnvironment"`
}

type EnvironmentTargets struct {
	DEV string `json:"DEV"`
	SIT string `json:"SIT"`
	UAT string `json:"UAT"`
}

type SettingsPatch struct {
	BaseBranch            *string  `json:"baseBranch"`
	TicketBranchPattern   *string  `json:"ticketBranchPattern"`
	TicketBranchPatterns  []string `json:"ticketBranchPatterns"`
	TicketKeyPattern      *string  `json:"ticketKeyPattern"`
	ScanIntervalSeconds   *int     `json:"scanIntervalSeconds"`
	DebounceSeconds       *int     `json:"debounceSeconds"`
	DebounceMaxSeconds    *int     `json:"debounceMaxSeconds"`
	ProductionEnvironment *string  `json:"productionEnvironment"`
	Environments          struct {
		DEV *string `json:"DEV"`
		SIT *string `json:"SIT"`
		UAT *string `json:"UAT"`
	} `json:"environments"`
}

func defaultSettings() Settings {
	return Settings{
		BaseBranch:                     "main",
		TicketBranchPattern:            "ticket/*",
		AdditionalTicketBranchPatterns: []string{},
		TicketKeyPattern:               `([A-Z][A-Z0-9]*-[0-9]+)`,
		ScanIntervalSeconds:            300,
		DebounceSeconds:                10,
		DebounceMaxSeconds:             60,
		Environments:                   EnvironmentTargets{DEV: "DEV", SIT: "SIT", UAT: "UAT"},
	}
}

func (s *Store) UpdateBoardSettings(ctx context.Context, boardID string, patch SettingsPatch) (Binding, error) {
	var binding Binding
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		binding, err = UpdateBoardSettingsTx(ctx, tx, boardID, patch)
		if err == nil && (patch.BaseBranch != nil || patch.TicketBranchPattern != nil ||
			patch.TicketBranchPatterns != nil || patch.ProductionEnvironment != nil) {
			err = validateCurrentSuccessBranches(ctx, tx, boardID, binding.Settings)
		}
		return err
	})
	return binding, err
}

// UpdateBoardSettingsTx lets a deployment configuration change commit repository settings atomically.
func UpdateBoardSettingsTx(ctx context.Context, tx pgx.Tx, boardID string, patch SettingsPatch) (Binding, error) {
	if !uuidPattern.MatchString(boardID) {
		return Binding{}, ErrNotFound
	}
	current, err := scanBinding(tx.QueryRow(ctx, bindingSelect+` WHERE b.id = $1 FOR UPDATE OF b`, boardID))
	if err != nil {
		return Binding{}, notFound(err)
	}
	updated := patch.apply(current.Settings)
	if err := updated.validate(); err != nil {
		return Binding{}, err
	}
	if updated.BaseBranch != current.Settings.BaseBranch || updated.ProductionEnvironment != current.Settings.ProductionEnvironment {
		var locked bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM release_publish_jobs
				WHERE board_id=$1 AND phase IN ('applying_main','main_applied','deploying','archiving')
				AND (candidate->>'baseRef' <> ('refs/heads/' || $2::text) OR candidate->>'productionEnvironment' <> $3))`,
			boardID, updated.BaseBranch, updated.ProductionEnvironment).Scan(&locked)
		if err != nil {
			return Binding{}, err
		}
		if locked {
			return Binding{}, ErrReleasePublishing
		}
	}
	if reflect.DeepEqual(updated, current.Settings) {
		return current, nil
	}
	mappingChanged := updated.Environments != current.Settings.Environments ||
		updated.ProductionEnvironment != current.Settings.ProductionEnvironment
	current.Settings = updated
	args := append(current.Settings.values(), boardID)
	_, err = tx.Exec(ctx, `UPDATE boards SET
			base_branch = $1, ticket_branch_pattern = $2, ticket_key_pattern = $3,
			scan_interval_seconds = $4, debounce_seconds = $5, debounce_max_seconds = $6,
			dev_environment = $7, sit_environment = $8, uat_environment = $9, production_environment = $10,
			additional_ticket_branch_patterns = $11
			WHERE id = $12`, args...)
	if err != nil {
		return Binding{}, err
	}
	if mappingChanged {
		var topology domain.DeploymentTopology
		if err := tx.QueryRow(ctx, `SELECT c.topology FROM boards b JOIN deployment_line_configs c
			ON (c.board_id, c.revision) = (b.id, b.lines_config_revision) WHERE b.id = $1`, boardID).Scan(&topology); err != nil {
			return Binding{}, err
		}
		if err := topology.ValidateTargetCI(updated.ProductionEnvironment); err != nil {
			return Binding{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	return current, nil
}

func (patch SettingsPatch) apply(settings Settings) Settings {
	settings.BaseBranch = valueOr(settings.BaseBranch, patch.BaseBranch)
	settings.TicketBranchPattern = valueOr(settings.TicketBranchPattern, patch.TicketBranchPattern)
	switch {
	case len(patch.TicketBranchPatterns) > 0:
		settings.TicketBranchPattern = patch.TicketBranchPatterns[0]
		settings.AdditionalTicketBranchPatterns = patch.TicketBranchPatterns[1:]
	case patch.TicketBranchPatterns != nil:
		settings.TicketBranchPattern = ""
	}
	settings.TicketKeyPattern = valueOr(settings.TicketKeyPattern, patch.TicketKeyPattern)
	settings.ScanIntervalSeconds = valueOr(settings.ScanIntervalSeconds, patch.ScanIntervalSeconds)
	settings.DebounceSeconds = valueOr(settings.DebounceSeconds, patch.DebounceSeconds)
	settings.DebounceMaxSeconds = valueOr(settings.DebounceMaxSeconds, patch.DebounceMaxSeconds)
	settings.Environments.DEV = valueOr(settings.Environments.DEV, patch.Environments.DEV)
	settings.Environments.SIT = valueOr(settings.Environments.SIT, patch.Environments.SIT)
	settings.Environments.UAT = valueOr(settings.Environments.UAT, patch.Environments.UAT)
	settings.ProductionEnvironment = valueOr(settings.ProductionEnvironment, patch.ProductionEnvironment)
	return settings
}

func valueOr[T any](current T, replacement *T) T {
	if replacement != nil {
		return *replacement
	}
	return current
}

func (settings Settings) validate() error {
	if err := ValidateRepositoryBranches(settings.BaseBranch, settings.TicketBranchPatterns()...); err != nil {
		return err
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
	for _, target := range []string{settings.Environments.DEV, settings.Environments.SIT, settings.Environments.UAT} {
		if !nonblank(target) {
			return fmt.Errorf("%w: environment targets must be nonempty", ErrInvalid)
		}
		if settings.ProductionEnvironment == target {
			return fmt.Errorf("%w: productionEnvironment must have its own target", ErrInvalid)
		}
	}
	if settings.ProductionEnvironment != "" && !nonblank(settings.ProductionEnvironment) {
		return fmt.Errorf("%w: productionEnvironment must be an environment name or empty", ErrInvalid)
	}
	return nil
}

// ValidateRepositoryBranches checks the branch settings shared by boards and templates.
func ValidateRepositoryBranches(baseBranch string, ticketBranchPatterns ...string) error {
	if err := branchref.ValidateBaseBranch(baseBranch); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	for i, pattern := range ticketBranchPatterns {
		if _, err := path.Match(pattern, ""); err != nil || !nonblank(pattern) {
			return fmt.Errorf("%w: %w", ErrInvalid, message.BranchPatternInvalid.With("position", strconv.Itoa(i+1)).Err())
		}
	}
	return nil
}

func (settings Settings) TicketBranchPatterns() []string {
	return append([]string{settings.TicketBranchPattern}, settings.AdditionalTicketBranchPatterns...)
}

func (settings Settings) values() []any {
	return []any{
		settings.BaseBranch, settings.TicketBranchPattern, settings.TicketKeyPattern,
		settings.ScanIntervalSeconds, settings.DebounceSeconds, settings.DebounceMaxSeconds,
		settings.Environments.DEV, settings.Environments.SIT, settings.Environments.UAT, settings.ProductionEnvironment,
		settings.AdditionalTicketBranchPatterns,
	}
}

func nonblank(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0)
}
