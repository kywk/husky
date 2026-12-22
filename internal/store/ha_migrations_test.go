package store

import (
	"context"
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// lastSingleNode is the newest migration released before HA. Everything after
// it must stay readable by that release while HA is off (mixed versions).
const lastSingleNode = "migrations/0043_plugin_nodes.sql"

var breaking = regexp.MustCompile(`(?i)\b(DROP\s+(TABLE|COLUMN|INDEX|CONSTRAINT|TYPE)|RENAME\s+(TO|COLUMN)|ALTER\s+COLUMN\s+\S+\s+(TYPE|SET\s+NOT\s+NULL)|TRUNCATE)\b`)

func TestHAMigrationsAreForwardCompatible(t *testing.T) {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file <= lastSingleNode {
			continue
		}
		data, _ := migrations.ReadFile(file)
		if m := breaking.FindString(string(data)); m != "" {
			t.Errorf("%s contains %q; HA migrations must be additive", file, m)
		}
	}
}

// HA-AC10: upgrade a database left by the single-node release, keep its rows,
// and only then report the schema as current.
func TestHAUpgradeFromSingleNodeSchema(t *testing.T) {
	ctx, db := context.Background(), openPostgresSchema(t)
	files, _ := fs.Glob(migrations, "migrations/*.sql")
	err := pgx.BeginFunc(ctx, db.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TABLE schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		for _, file := range files {
			if file <= lastSingleNode {
				if err := applyMigration(ctx, tx, file); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w, err := db.CreateWorkspace(ctx, "Before HA")
	if err != nil {
		t.Fatal(err)
	}
	current, err := db.SchemaCurrent(ctx)
	newer := files[len(files)-1] > lastSingleNode
	if err != nil || current == newer {
		t.Fatalf("old schema current=%v newer=%v err=%v", current, newer, err)
	}
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if current, err = db.SchemaCurrent(ctx); err != nil || !current {
		t.Fatalf("after upgrade current=%v err=%v", current, err)
	}
	got, err := db.WorkspaceByID(ctx, w.ID)
	if err != nil || !strings.EqualFold(got.ID, w.ID) {
		t.Fatalf("lost pre-HA row: %v", err)
	}
}
