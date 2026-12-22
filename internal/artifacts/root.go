package artifacts

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var replicaPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func replicaName() string {
	name := os.Getenv("HUSKY_REPLICA_ID")
	if name == "" {
		name, _ = os.Hostname()
	}
	if !replicaPattern.MatchString(name) {
		name = "replica"
	}
	return name
}

// ErrRootDivergent means another replica's probe is not visible here, so the
// two nodes are not looking at the same shared storage.
var ErrRootDivergent = errors.New("artifact_root_divergent")

func (s *Service) publishProbe(ctx context.Context, d *directory) error {
	nonce, err := d.writeProbe(s.replica)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO artifact_root_probes (replica, root_id, nonce) VALUES ($1, $2, $3)
		ON CONFLICT (replica) DO UPDATE SET root_id = excluded.root_id, nonce = excluded.nonce, written_at = clock_timestamp()`,
		s.replica, d.rootID, nonce)
	return err
}

// ReadyCheck verifies the configured artifact root for /readyz: the marker
// still matches and every other replica's probe is visible with the same
// bytes. Without HUSKY_ARTIFACT_DIRECTORY it always passes.
func ReadyCheck(pool *pgxpool.Pool) func(context.Context) error {
	return func(ctx context.Context) error {
		dir := os.Getenv("HUSKY_ARTIFACT_DIRECTORY")
		rootID := strings.TrimSpace(os.Getenv("HUSKY_ARTIFACT_ROOT_ID"))
		if dir == "" {
			return nil
		}
		if rootID == "" {
			if os.Getenv("HUSKY_HA_ENABLED") == "true" {
				return errors.New("artifact_root_unverified")
			}
			return nil
		}
		d, err := openRoot(dir, rootID)
		if err != nil {
			return errors.New("artifact_root_unavailable")
		}
		defer d.root.Close()
		return checkProbes(ctx, pool, d, replicaName())
	}
}

func checkProbes(ctx context.Context, pool *pgxpool.Pool, d *directory, self string) error {
	rows, err := pool.Query(ctx, `SELECT replica, nonce FROM artifact_root_probes
		WHERE root_id = $1 AND replica <> $2 AND written_at > clock_timestamp() - interval '30 days'`, d.rootID, self)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var replica, nonce string
		if err := rows.Scan(&replica, &nonce); err != nil {
			return err
		}
		seen, err := d.readProbe(replica)
		if err != nil || seen != nonce {
			slog.Warn("artifact root probe not visible", "peer", replica)
			return ErrRootDivergent
		}
	}
	return rows.Err()
}

// recordAnomaly keeps an object that vanished on a verified root for review.
func (s *Service) recordAnomaly(ctx context.Context, artifactID, key, kind string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	var id any
	if artifactID != "" {
		id = artifactID
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO deployment_artifact_anomalies (artifact_id, object_key, kind, replica)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, id, key, kind, s.replica); err != nil {
		slog.Error("record artifact anomaly", "kind", kind, "error", err)
	}
}
