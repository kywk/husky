package templates

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/domain"
	"husky/internal/lines"
	"husky/internal/server"
	"husky/internal/store"
)

func (s templateStore) connectBoard(ctx context.Context, workspaceID, name string, gitlab store.GitLabBinding, options server.BoardConnectOptions, actor string) (store.Board, error) {
	workspace, err := parseID(workspaceID)
	if err != nil {
		return store.Board{}, err
	}
	var board store.Board
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var version Version
		patch := options.Settings
		if !options.SkipWorkspaceTemplate && options.Topology == nil {
			var err error
			version, err = defaultVersion(ctx, tx, workspace)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		if version.Version > 0 {
			if patch.BaseBranch == nil {
				patch.BaseBranch = &version.BaseBranch
			}
			if patch.TicketBranchPattern == nil && patch.TicketBranchPatterns == nil {
				patch.TicketBranchPatterns = version.branchPatterns()
			}
		}
		var err error
		board, err = store.CreateBoardTx(ctx, tx, workspaceID, name, gitlab, patch)
		if err != nil || (version.Version == 0 && options.Topology == nil) {
			return err
		}
		topology := version.Topology
		if options.Topology != nil {
			topology = lines.Topology(*options.Topology)
		}
		// DL1 initializes a just-inserted board at revision 1 before any other writer can observe it.
		view, err := lines.UpdateConfigTx(ctx, tx, board, 1, topology)
		if err != nil || version.Version == 0 {
			return err
		}
		return recordApplication(ctx, tx, board, view.Revision, view.ConfigRevision, version, actor)
	})
	return board, err
}

func defaultVersion(ctx context.Context, tx pgx.Tx, workspaceID pgtype.UUID) (Version, error) {
	return scanVersion(tx.QueryRow(ctx, `SELECT `+versionFields+` FROM workspaces w
		JOIN workspace_deployment_templates t ON (t.workspace_id, t.id) = (w.id, w.default_deployment_template_id)
		JOIN workspace_deployment_template_versions v ON (v.template_id, v.version) = (t.id, t.latest_version)
		WHERE w.id = $1`, workspaceID))
}

func (s templateStore) apply(ctx context.Context, board store.Board, request applyRequest, actor string) (boardState, error) {
	id, err := parseID(request.TemplateID)
	if err != nil {
		return boardState{}, err
	}
	if request.Version <= 0 || request.ExpectedRevision <= 0 {
		return boardState{}, invalid("version and expectedRevision must be positive")
	}
	var state boardState
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		version, err := findVersion(ctx, tx, board.WorkspaceID, id, request.Version)
		if err != nil {
			return err
		}
		if err := lines.CheckConfigRevisionTx(ctx, tx, board, request.ExpectedRevision); err != nil {
			return err
		}
		if err := version.Configuration.validate(); err != nil {
			return err
		}
		if _, err := store.UpdateBoardSettingsTx(ctx, tx, board.ID, store.SettingsPatch{
			BaseBranch: &version.BaseBranch, TicketBranchPatterns: version.branchPatterns(),
		}); err != nil {
			return err
		}
		// A repository branch override advances the same CAS revision through the board trigger.
		var revision domain.Revision
		if err := tx.QueryRow(ctx, `SELECT lines_revision FROM boards WHERE id = $1`, board.ID).Scan(&revision); err != nil {
			return err
		}
		view, err := lines.UpdateConfigTx(ctx, tx, board, revision, version.Topology)
		if err != nil {
			return err
		}
		if view.Revision == request.ExpectedRevision {
			// Record a new application even when the selected version matches the effective configuration.
			view.Revision++
			if _, err := tx.Exec(ctx, `UPDATE boards SET lines_revision = $2 WHERE id = $1`, board.ID, view.Revision); err != nil {
				return err
			}
		}
		if err := recordApplication(ctx, tx, board, view.Revision, view.ConfigRevision, version, actor); err != nil {
			return err
		}
		state, err = readBoardState(ctx, tx, board)
		return err
	})
	return state, err
}

func recordApplication(ctx context.Context, tx pgx.Tx, board store.Board, revision, configRevision domain.Revision, version Version, actor string) error {
	_, err := tx.Exec(ctx, `INSERT INTO board_deployment_template_applications
		(board_id, workspace_id, applied_revision, config_revision, template_id, template_version, applied_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, board.ID, board.WorkspaceID, revision, configRevision, version.TemplateID, version.Version, actor)
	return err
}

func readBoardState(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, board store.Board) (boardState, error) {
	state := boardState{BoardID: board.ID}
	err := db.QueryRow(ctx, `SELECT b.lines_revision, b.lines_config_revision, (
		SELECT jsonb_build_object('templateId', a.template_id, 'version', v.version, 'name', v.name,
			'configRevision', a.config_revision, 'appliedAt', a.applied_at, 'appliedBy', a.applied_by)
		FROM board_deployment_template_applications a JOIN workspace_deployment_template_versions v
		ON (v.template_id, v.version) = (a.template_id, a.template_version)
		WHERE a.board_id = b.id ORDER BY a.applied_revision DESC LIMIT 1
	) FROM boards b WHERE b.id = $1 AND b.workspace_id = $2`, board.ID, board.WorkspaceID).
		Scan(&state.Revision, &state.ConfigRevision, &state.Source)
	return state, notFound(err)
}
