// Package pluginsource reads existing Husky and GitLab evidence without modifying it.
package pluginsource

import (
	"context"
	"time"

	"husky/internal/store"
)

type Event struct {
	BoardID, LineID, StageID, TargetID      string
	SourceRunID, AttemptID, PipelineID, SHA string
	Kind, Key                               string
	At                                      time.Time
}

type Reader struct {
	DB          *store.Store
	ArtifactDir string // HUSKY_ARTIFACT_DIRECTORY
}

// Poll returns verified events for one board (empty for all), inclusive terminal
// time cutoff. Periodically use zero for full reconciliation of late CI retries.
// Process valid events even
// alongside an error, then rescan. Cancellation is pipeline.canceled.
func (r Reader) Poll(ctx context.Context, boardID string, since time.Time) ([]Event, error) {
	return r.poll(ctx, boardID, since)
}

// Manual requires an exact dispatch operation ID as attemptID.
func (r Reader) Manual(ctx context.Context, boardID, lineID, stageID, runID, attemptID string) (Event, error) {
	return r.manual(ctx, Event{BoardID: boardID, LineID: lineID, StageID: stageID, SourceRunID: runID, AttemptID: attemptID})
}

type Inputs struct {
	SourceMode string   // sha or none. Prepared scripts require isolated execution elsewhere.
	Job        string   // defaults to the pinned deployment job
	Paths      []string // empty skips artifacts
}

// Prepare creates dir/source and/or dir/artifacts under an existing private
// absolute directory. Call separately for optional inputs to handle failures
// independently. Caller owns cleanup and must mount the results read-only.
func (r Reader) Prepare(ctx context.Context, e Event, in Inputs, dir string) error {
	return r.prepare(ctx, e, in, dir)
}
