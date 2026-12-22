// Package pluginrunner executes trusted, frozen plans on a dedicated Docker host.
package pluginrunner

import "context"

type Runner interface {
	Run(context.Context, Plan) (Result, error)
}

// Docker requires an absolute private BaseDir on the daemon host.
// Reserve must enforce a hard byte quota on the supplied empty output directory.
// Release runs after confirmed removal. Nil Reserve refuses execution.
type Docker struct {
	BaseDir     string
	Reserve     func(dir string, bytes int64) (release func() error, err error)
	Proxy       *Proxy
	Parallelism int
	// Gate, when set, must return nil before each step starts. The polling
	// Runner blocks here while its lease is unconfirmed.
	Gate func(context.Context) error
}

type Plan struct {
	WorkspaceID, FamilyID, AttemptID string
	DryRun                           bool
	Source, Artifacts                []File // verified inputs, relative paths, no credentials
	Groups                           [][]Step
}

type File struct {
	Path, Digest string // sha256:<hex>, optional for trusted in-memory inputs
	Data         []byte
}

type Step struct {
	ID, VersionID, Image                             string // local sha256:<hex> or repo@sha256:<hex>
	Enabled                                          bool
	Command, Args                                    []string
	Parameters                                       map[string]any
	TimeoutSeconds, CPUMillis, MemoryMiB, ScratchMiB int
	Source, Artifacts                                string // required, optional, none (default)
	Bindings                                         []Binding
	Outputs                                          []Output
	SuccessExitCodes                                 []int // default [0]
	ResultFile                                       string
	Check                                            *Check
	OnError                                          string // continue (default), stop
	Connections                                      []Connection
}

type Binding struct {
	Input, StepID, Output, MediaType string
	Required                         bool
}

type Output struct {
	Name, Path, MediaType string
	Required              bool
}

type Check struct{ Metric, Operator, Parameter string }

type Result struct {
	Execution, Check string
	Steps            []StepResult // flattened in plan order
}

type StepResult struct {
	ID, Execution, Check, Reason string
	ExitCode                     *int
	Score, Threshold             *float64
	Warnings                     []string
	Outputs                      map[string]File
	Receipts                     []Receipt
}

// Connection selects a preapproved action. No plugin-controlled URL or body.
type Connection struct{ Alias, Action string }
type Delivery struct {
	WorkspaceID, FamilyID, AttemptID, StepID, VersionID string
	Connection
}
type Receipt struct{ Key, Status string }

// Proxy delegates durable deduplication and live authorization to the worker.
// Claim atomically reserves a new key or returns a prior status. Even a pending
// claim prevents resend. Finish persists the outcome. Authorize rechecks grants
// and resolves a fixed HTTPS endpoint and bearer secret immediately before use.
type Proxy struct {
	// Forward is exclusive to polling clients. Never fall back to local dispatch.
	Forward   func(context.Context, Delivery) (Receipt, error)
	Claim     func(context.Context, string, Delivery) (prior string, err error)
	Finish    func(context.Context, Receipt) error
	Authorize func(context.Context, Delivery) (Endpoint, error)
}
type Endpoint struct {
	URL, Bearer string
	AllowedIPs  []string
}
