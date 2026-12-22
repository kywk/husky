package plugintransport

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"time"

	"husky/internal/pluginrunner"
)

const prefix = "/internal/v1/plugin-runner"
const maxPayload = 256 << 20

var segment = regexp.MustCompile("^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$")
var rejected = errors.New("runner operation rejected")

// ErrUnavailable marks a backend failure the Runner may retry within its lease
// safety window (HTTP 503). Every other backend error is a rejection (409).
var ErrUnavailable = errors.New("runner operation temporarily unavailable")

// ServerConfig returns the mTLS listener configuration used by Serve.
func (f TLSFiles) ServerConfig() (*tls.Config, error) { return f.config(true) }

func (f TLSFiles) config(server bool) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(f.CertFile, f.KeyFile)
	if err != nil {
		return nil, err
	}
	pem, err := os.ReadFile(f.CAFile)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("invalid CA")
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true}
	if server {
		cfg.ClientCAs = roots
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	} else {
		cfg.RootCAs = roots
	}
	return cfg, nil
}

// Serve exposes only the machine API, independent of the application router.
func Serve(ctx context.Context, addr string, files TLSFiles, b Backend) error {
	if addr == "" || b == nil {
		return rejected
	}
	cfg, err := files.config(true)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: addr, TLSConfig: cfg, Handler: handler(b), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	err = srv.ListenAndServeTLS("", "")
	if errors.Is(err, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return err
}

type message struct {
	Lease
	Report   *Report                `json:"report,omitempty"`
	Delivery *pluginrunner.Delivery `json:"delivery,omitempty"`
}
type renewal struct {
	ExpiresAt time.Time `json:"expiresAt"`
}

func decode(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		return rejected
	}
	return nil
}

// Handler exposes the machine routes so HA tests can run several replicas.
func Handler(b Backend) http.Handler { return handler(b) }

// statusWriter remembers the status for the structured access record.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

// Hijack keeps fault-injection wrappers working in tests.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func replicaID() string {
	if id := os.Getenv("HUSKY_REPLICA_ID"); id != "" {
		return id
	}
	host, _ := os.Hostname()
	return host
}

func handler(b Backend) http.Handler {
	mux := http.NewServeMux()
	replica := replicaID()
	call := func(rw http.ResponseWriter, r *http.Request) {
		w := &statusWriter{ResponseWriter: rw, status: http.StatusOK}
		var runID, runner string
		var generation int64
		started := time.Now()
		// One record per machine call, joinable across replicas by runId,
		// runner and generation. No bodies, secrets or certificates.
		defer func() {
			level := slog.LevelInfo
			if w.status < 300 && actionName(r) == "heartbeat" {
				level = slog.LevelDebug // routine renewals every 15s
			}
			slog.Log(r.Context(), level, "plugin machine call", "role", "plugin-worker", "replica", replica, "action", actionName(r),
				"runId", runID, "generation", generation, "runner", runner, "status", w.status, "ms", time.Since(started).Milliseconds())
		}()
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) == 0 {
			w.WriteHeader(403)
			return
		}
		leaf := r.TLS.VerifiedChains[0][0]
		if time.Now().After(leaf.NotAfter) || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(403)
			return
		}
		id := fmt.Sprintf("sha256:%x", sha256.Sum256(leaf.Raw))
		runner = id[:19]
		ctx := r.Context()
		var result any
		var err error
		action := r.PathValue("action")
		if action == "" {
			var q ClaimRequest
			if decode(http.MaxBytesReader(w, r.Body, 4096), &q) != nil || q.Capacity < 1 || q.Capacity > 32 || q.Platform == "" || q.PoolID == "" {
				w.WriteHeader(400)
				return
			}
			var job *Job
			job, err = b.Claim(ctx, id, q)
			if job != nil {
				result = job
				runID, generation = job.AttemptID, job.LeaseGeneration
			}
		} else {
			var m message
			limit := int64(16384)
			if action == "complete" {
				limit = maxPayload
			}
			if decode(http.MaxBytesReader(w, r.Body, limit), &m) != nil || m.AttemptID != r.PathValue("id") || !segment.MatchString(m.AttemptID) || m.LeaseGeneration < 1 || (m.Report != nil) != (action == "complete") || (m.Delivery != nil) != (action == "deliver") {
				w.WriteHeader(400)
				return
			}
			runID, generation = m.AttemptID, m.LeaseGeneration
			switch action {
			case "heartbeat":
				var expiry time.Time
				expiry, err = b.Heartbeat(ctx, id, m.Lease)
				result = renewal{expiry}
			case "started":
				err = b.Started(ctx, id, m.Lease)
			case "complete":
				for _, s := range m.Report.Result.Steps {
					for _, file := range s.Outputs {
						if file.Digest != hash(file.Data) {
							w.WriteHeader(400)
							return
						}
					}
				}
				err = b.Complete(ctx, id, m.Lease, *m.Report)
			case "deliver":
				if m.Delivery.AttemptID != m.AttemptID {
					w.WriteHeader(400)
					return
				}
				result, err = b.Deliver(ctx, id, m.Lease, *m.Delivery)
			default:
				w.WriteHeader(404)
				return
			}
		}
		if errors.Is(err, ErrUnavailable) {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if err != nil {
			w.WriteHeader(409)
			return
		}
		if result == nil {
			w.WriteHeader(204)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	}
	mux.HandleFunc("POST "+prefix+"/claims", call)
	mux.HandleFunc("POST "+prefix+"/attempts/{id}/{action}", call)
	return mux
}

func actionName(r *http.Request) string {
	if a := r.PathValue("action"); a != "" {
		return a
	}
	return "claim"
}
