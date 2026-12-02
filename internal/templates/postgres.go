package templates

import (
	"context"
	"errors"
	"reflect"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/store"
)

type templateStore struct{ pool *pgxpool.Pool }

const versionFields = `v.template_id, v.workspace_id, v.version, v.name, v.configuration, v.created_by, v.created_at`

func (s templateStore) list(ctx context.Context, workspaceID string) (catalog, error) {
	var result catalog
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT default_deployment_template_id FROM workspaces WHERE id = $1`, workspaceID).
			Scan(&result.DefaultTemplateID); err != nil {
			return notFound(err)
		}
		rows, err := tx.Query(ctx, `SELECT `+versionFields+`
			FROM workspace_deployment_templates t JOIN workspace_deployment_template_versions v
			ON (v.template_id, v.version) = (t.id, t.latest_version)
			WHERE t.workspace_id = $1 ORDER BY lower(v.name), t.id`, workspaceID)
		if err != nil {
			return err
		}
		result.Templates, err = pgx.AppendRows(make([]Version, 0), rows, func(row pgx.CollectableRow) (Version, error) {
			return scanVersion(row)
		})
		return err
	})
	return result, err
}

func (s templateStore) history(ctx context.Context, workspaceID, templateID string) ([]Version, error) {
	id, err := parseID(templateID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+versionFields+` FROM workspace_deployment_template_versions v
		WHERE v.workspace_id = $1 AND v.template_id = $2 ORDER BY v.version DESC`, workspaceID, id)
	if err != nil {
		return nil, err
	}
	versions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Version, error) { return scanVersion(row) })
	if err == nil && len(versions) == 0 {
		err = store.ErrNotFound
	}
	return versions, err
}

func (s templateStore) create(ctx context.Context, workspaceID, actor string, draft Draft) (Version, error) {
	if err := draft.validate(); err != nil {
		return Version{}, err
	}
	var version Version
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `SELECT id FROM workspaces WHERE id = $1 FOR UPDATE`, workspaceID).Scan(&id); err != nil {
			return notFound(err)
		}
		var templateID string
		if err := tx.QueryRow(ctx, `INSERT INTO workspace_deployment_templates (workspace_id, latest_version)
			VALUES ($1, 1) RETURNING id`, workspaceID).Scan(&templateID); err != nil {
			return err
		}
		var err error
		version, err = insertVersion(ctx, tx, workspaceID, templateID, actor, 1, draft)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE workspaces SET default_deployment_template_id = $2
			WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM workspace_deployment_templates
				WHERE workspace_id = $1 AND id <> $2)`, workspaceID, templateID)
		return err
	})
	return version, err
}

func (s templateStore) update(ctx context.Context, workspaceID, templateID, actor string, request updateRequest) (Version, error) {
	id, err := parseID(templateID)
	if err != nil {
		return Version{}, err
	}
	if request.ExpectedVersion <= 0 {
		return Version{}, invalid("expectedVersion must be positive")
	}
	if err := request.Draft.validate(); err != nil {
		return Version{}, err
	}
	var version Version
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var current int64
		if err := tx.QueryRow(ctx, `SELECT latest_version FROM workspace_deployment_templates
			WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, workspaceID, id).Scan(&current); err != nil {
			return notFound(err)
		}
		if current != request.ExpectedVersion {
			return versionConflict{current}
		}
		previous, err := findVersion(ctx, tx, workspaceID, id, current)
		if err != nil {
			return err
		}
		if reflect.DeepEqual(previous.Draft, request.Draft) {
			version = previous
			return nil
		}
		version, err = insertVersion(ctx, tx, workspaceID, previous.TemplateID, actor, current+1, request.Draft)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE workspace_deployment_templates SET latest_version = $2 WHERE id = $1`, id, version.Version)
		return err
	})
	return version, err
}

func (s templateStore) setDefault(ctx context.Context, workspaceID string, templateID *string) error {
	var id pgtype.UUID
	if templateID != nil {
		var err error
		id, err = parseID(*templateID)
		if err != nil {
			return err
		}
	}
	result, err := s.pool.Exec(ctx, `UPDATE workspaces SET default_deployment_template_id = $2
		WHERE id = $1 AND ($2::uuid IS NULL OR EXISTS (
			SELECT 1 FROM workspace_deployment_templates WHERE workspace_id = $1 AND id = $2
		))`, workspaceID, id)
	if err == nil && result.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return err
}

func findVersion(ctx context.Context, tx pgx.Tx, workspaceID string, templateID pgtype.UUID, version int64) (Version, error) {
	return scanVersion(tx.QueryRow(ctx, `SELECT `+versionFields+` FROM workspace_deployment_template_versions v
		WHERE v.workspace_id = $1 AND v.template_id = $2 AND v.version = $3`, workspaceID, templateID, version))
}

func insertVersion(ctx context.Context, tx pgx.Tx, workspaceID, templateID, actor string, version int64, draft Draft) (Version, error) {
	return scanVersion(tx.QueryRow(ctx, `INSERT INTO workspace_deployment_template_versions AS v
		(workspace_id, template_id, version, name, configuration, created_by) VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING `+versionFields, workspaceID, templateID, version, draft.Name, draft.Configuration, actor))
}

func scanVersion(row pgx.Row) (Version, error) {
	var v Version
	err := row.Scan(&v.TemplateID, &v.WorkspaceID, &v.Version, &v.Name, &v.Configuration, &v.CreatedBy, &v.CreatedAt)
	if err == nil {
		v.TicketBranchPatterns = v.branchPatterns()
	}
	return v, notFound(err)
}

func parseID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(value); err != nil || !id.Valid || !strings.EqualFold(id.String(), value) {
		return id, store.ErrNotFound
	}
	return id, nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}
