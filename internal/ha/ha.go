// Package ha holds the optional service HA mode: the shared switch, per-role
// readiness that separates "process alive" from "can take work", draining and
// the single migration owner. With HUSKY_HA_ENABLED unset nothing changes.
package ha

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"husky/internal/store"
)

type Config struct {
	Enabled bool
	// Replica names this process in logs and readiness, default the hostname.
	Replica string
	// MigrationOwner applies migrations. In HA mode exactly one replica owns
	// them; the others wait until the schema is current before they are ready.
	MigrationOwner bool
	// DrainDelay keeps a stopping replica alive but unready, so the load
	// balancer stops routing to it before in-flight requests are drained.
	DrainDelay time.Duration
}

func FromEnv(getenv func(string) string) (Config, error) {
	c := Config{MigrationOwner: true}
	var err error
	if c.Enabled, err = boolEnv(getenv, "HUSKY_HA_ENABLED", false); err != nil {
		return c, err
	}
	if c.Replica = getenv("HUSKY_REPLICA_ID"); c.Replica == "" {
		c.Replica, _ = os.Hostname()
	}
	if !c.Enabled {
		return c, nil
	}
	if c.MigrationOwner, err = boolEnv(getenv, "HUSKY_HA_MIGRATION_OWNER", false); err != nil {
		return c, err
	}
	c.DrainDelay = 5 * time.Second
	if raw := getenv("HUSKY_HA_DRAIN_DELAY"); raw != "" {
		if c.DrainDelay, err = time.ParseDuration(raw); err != nil || c.DrainDelay < 0 || c.DrainDelay > 5*time.Minute {
			return c, errors.New("HUSKY_HA_DRAIN_DELAY must be a duration between 0 and 5m")
		}
	}
	return c, nil
}

func boolEnv(getenv func(string) string, key string, fallback bool) (bool, error) {
	raw := getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean", key)
	}
	return v, nil
}

// PrepareSchema migrates when this replica owns migrations. Other replicas
// leave the schema alone; readiness reports schema_pending until it is current.
func (c Config) PrepareSchema(ctx context.Context, db *store.Store) error {
	if c.MigrationOwner {
		return db.Migrate(ctx)
	}
	slog.Info("HA replica waits for the migration owner", "replica", c.Replica)
	return nil
}

// Check reports why a role cannot take new work, nil when it can.
type Check func(context.Context) error

// Readiness answers GET /readyz for one role.
type Readiness struct {
	Role     string
	Config   Config
	DB       *store.Store
	Checks   []Check
	draining atomic.Bool
}

// Reason codes returned by /readyz.
var (
	ErrDraining      = errors.New("draining")
	ErrDatabase      = errors.New("database_unavailable")
	ErrSchemaPending = errors.New("schema_pending")
)

func (r *Readiness) Ready(ctx context.Context) error {
	if r.draining.Load() {
		return ErrDraining
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := r.DB.Pool().Ping(ctx); err != nil {
		return ErrDatabase
	}
	current, err := r.DB.SchemaCurrent(ctx)
	if err != nil {
		return ErrDatabase
	}
	if !current {
		return ErrSchemaPending
	}
	for _, check := range r.Checks {
		if err := check(ctx); err != nil {
			return err
		}
	}
	return nil
}

// IsDraining reports whether Drain was called.
func (r *Readiness) IsDraining() bool { return r.draining.Load() }

// Drain marks the role unready. New work stops; in-flight work continues.
func (r *Readiness) Drain() { r.draining.Store(true) }

func (r *Readiness) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body := map[string]any{"status": "ready", "role": r.Role, "replica": r.Config.Replica, "ha": r.Config.Enabled}
	status := http.StatusOK
	if err := r.Ready(req.Context()); err != nil {
		body["status"], body["code"], status = "unavailable", err.Error(), http.StatusServiceUnavailable
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Stop drains on ctx cancellation, waits DrainDelay, then returns a context
// that the caller uses to stop listeners and background loops.
func (r *Readiness) Stop(ctx context.Context) context.Context {
	stopped, cancel := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		<-ctx.Done()
		r.Drain()
		slog.Info("draining", "role", r.Role, "replica", r.Config.Replica, "delay", r.Config.DrainDelay)
		time.Sleep(r.Config.DrainDelay)
		cancel()
	}()
	return stopped
}
