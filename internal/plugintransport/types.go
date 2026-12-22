// Package plugintransport connects a polling Runner to the worker over mTLS.
// Start the worker with Serve(ctx, addr, TLSFiles{...}, backend).
package plugintransport

import (
	"context"
	"time"

	"husky/internal/pluginrunner"
)

type TLSFiles struct{ CertFile, KeyFile, CAFile string }

// RunnerID is sha256:<lowercase hex> of the verified client leaf DER.
// Backend must check active registration and pool on Claim, then ownership,
// generation, revocation and expiry on EVERY other operation using worker time.
type Backend interface {
	Claim(ctx context.Context, runnerID string, req ClaimRequest) (*Job, error) // nil,nil = 204
	Heartbeat(ctx context.Context, runnerID string, lease Lease) (expiresAt time.Time, err error)
	Started(ctx context.Context, runnerID string, lease Lease) error
	Complete(ctx context.Context, runnerID string, lease Lease, report Report) error
	// Deliver validates against the frozen manifest, denies dry runs and performs
	// the entire controlled action on the worker. Return no credentials to Runner.
	// Use pluginrunner.Proxy.Send(ctx,d) with durable callbacks after validation.
	Deliver(ctx context.Context, runnerID string, lease Lease, d pluginrunner.Delivery) (pluginrunner.Receipt, error)
}

type ClaimRequest struct {
	PoolID   string `json:"poolId"`
	Platform string `json:"platform"` // linux/amd64 etc.
	Capacity int    `json:"capacity"`
}

type Lease struct {
	AttemptID       string `json:"attemptId"` // URL-safe single segment
	LeaseGeneration int64  `json:"leaseGeneration"`
}

type Job struct {
	Lease
	ExpiresAt time.Time         `json:"expiresAt"`
	Plan      pluginrunner.Plan `json:"manifest"` // AttemptID must match Lease
	Images    []Image           `json:"images"`   // one per distinct enabled Step.Image
}

// Reference must equal Step.Image. For a trusted Docker save provide local
// sha256:<image config ID>, Save and SaveDigest (sha256:<tar hex>).
// Registry requires an approved full host/repo@sha256:<hex> and no Save.
type Image struct {
	Reference  string
	Approved   bool
	Save       []byte
	SaveDigest string
}

// Complete is idempotent. Result includes output bytes and digests.
// Failure is a sanitized code for preparation/runner errors, empty otherwise.
type Report struct {
	Result  pluginrunner.Result
	Failure string
}
