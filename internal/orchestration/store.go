package orchestration

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"husky/internal/domain"
)

type Store struct {
	*Queries
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{Queries: NewQueries(pool), pool: pool}
}

const repositoryJoins = `
	JOIN repositories repo ON repo.id = b.repository_id
	JOIN provider_instances instance ON instance.id = repo.instance_id
`

const repositoryColumns = `instance.provider, instance.id::text, repo.project_id`

type repoScope struct {
	boardID string
	repo    domain.RepositoryID
	baseRef string
}

func (scope *repoScope) fields() []any {
	return []any{&scope.boardID, &scope.repo.Provider, &scope.repo.Instance, &scope.repo.ProjectID, &scope.baseRef}
}

func lockBoard(ctx context.Context, tx pgx.Tx, boardID string) error {
	var id string
	return tx.QueryRow(ctx, `SELECT id::text FROM boards WHERE id = $1 FOR UPDATE`, boardID).Scan(&id)
}

var errLeaseLost = errors.New("orchestration lease lost")

func noWork(err error) error {
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errLeaseLost) || errors.Is(err, ErrTargetBusy) {
		return nil
	}
	return err
}

func dbTime(now time.Time) time.Time {
	return now.UTC().Truncate(time.Microsecond)
}
