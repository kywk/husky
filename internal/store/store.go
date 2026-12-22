package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound          = errors.New("resource not found")
	ErrInvalid           = errors.New("invalid input")
	ErrRepoRegistered    = errors.New("repository already registered")
	ErrReleasePublishing = errors.New("release publishing")
	uuidPattern          = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	if strings.TrimSpace(databaseURL) == "" {
		return nil, errors.New("HUSKY_DATABASE_URL is required")
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("invalid HUSKY_DATABASE_URL")
	}
	// Husky 都是短查詢。總覽類查詢的成本估計偏高，會觸發比執行本身還久的 JIT 編譯。
	// 連線字串明確指定 jit 時以它為準。
	if _, set := config.ConnConfig.RuntimeParams["jit"]; !set {
		config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "SET jit = off")
			return err
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open PostgreSQL pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

// Pool 提供業務模組共用 PostgreSQL 交易。
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Migrate 以同一筆交易套用新增的 migration。API 與 worker 可同時啟動。
func (s *Store) Migrate(ctx context.Context) error {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const migrationLock int64 = 0x4855534b595f4d31
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			return err
		}
		for _, file := range files {
			if err := applyMigration(ctx, tx, file); err != nil {
				return fmt.Errorf("apply %s: %w", file, err)
			}
		}
		return nil
	})
}

// SchemaCurrent reports whether every migration this binary embeds is applied.
// Newer migrations from a later release do not make an older binary unready.
func (s *Store) SchemaCurrent(ctx context.Context) (bool, error) {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return false, err
	}
	names := make([]string, len(files))
	for i, file := range files {
		names[i] = strings.TrimPrefix(file, "migrations/")
	}
	var exists bool
	if err = s.pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return false, err
	}
	var missing int
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM unnest($1::text[]) AS m(name)
		WHERE NOT EXISTS (SELECT 1 FROM schema_migrations s WHERE s.name = m.name)`, names).Scan(&missing)
	if err != nil {
		return false, err
	}
	return missing == 0, nil
}

func applyMigration(ctx context.Context, tx pgx.Tx, file string) error {
	name := strings.TrimPrefix(file, "migrations/")
	var applied bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&applied)
	if err != nil || applied {
		return err
	}
	script, err := migrations.ReadFile(file)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, string(script)); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name)
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
