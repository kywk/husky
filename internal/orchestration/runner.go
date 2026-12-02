package orchestration

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
	"husky/internal/server"
	"husky/internal/store"
)

type RunnerTokenSource func(domain.RepositoryID) (string, error)

// RunnerTokenRefs loads a JSON map of "instance UUID/project ID" to env:NAME references.
func RunnerTokenRefs(raw string) (RunnerTokenSource, error) {
	if raw == "" {
		return nil, nil
	}
	var refs map[string]string
	if err := json.Unmarshal([]byte(raw), &refs); err != nil {
		return nil, errors.New("invalid HUSKY_RUNNER_TOKEN_REFS JSON map")
	}
	return func(repo domain.RepositoryID) (string, error) {
		return store.ResolveSecretRef(refs[repo.Instance+"/"+repo.ProjectID])
	}, nil
}

type runnerRequest struct {
	ProjectID    string `json:"projectId"`
	RunID        string `json:"runId"`
	CandidateRef string `json:"candidateRef"`
	CandidateSHA string `json:"candidateSha"`
	Environment  string `json:"environment"`
	ArtifactID   string `json:"artifactId"`
}

func (s *Store) runnerValidation(tokens RunnerTokenSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		header := r.Header.Values("Authorization")
		parts := strings.Fields(r.Header.Get("Authorization"))
		if tokens == nil || len(header) != 1 || len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			server.WriteError(w, server.ErrUnauthenticated)
			return
		}
		opID := r.PathValue("operationID")
		if opID == "" || len(opID) > 200 {
			server.WriteError(w, server.ErrForbidden)
			return
		}
		var supplied runnerRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&supplied); err != nil || decoder.Decode(new(any)) != io.EOF {
			server.WriteError(w, store.ErrInvalid)
			return
		}

		var repo domain.RepositoryID
		var wanted runnerRequest
		err := s.pool.QueryRow(r.Context(), `
			SELECT `+repositoryColumns+`, d.run_id::text, d.candidate_ref, d.candidate_sha,
			       d.target_environment, d.artifact_id
			  FROM boards b `+repositoryJoins+` JOIN orchestration_dispatches d ON d.board_id = b.id
			 WHERE d.operation_id = $1 AND d.dispatch_started_at IS NOT NULL AND d.closed_at IS NULL AND d.rejection_code IS NULL
		`, opID).Scan(&repo.Provider, &repo.Instance, &repo.ProjectID, &wanted.RunID,
			&wanted.CandidateRef, &wanted.CandidateSHA, &wanted.Environment, &wanted.ArtifactID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				err = server.ErrForbidden
			}
			server.WriteError(w, err)
			return
		}
		wanted.ProjectID = repo.ProjectID
		token, err := tokens(repo)
		wantDigest, haveDigest := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(parts[1]))
		if err != nil || token == "" || subtle.ConstantTimeCompare(wantDigest[:], haveDigest[:]) != 1 || supplied != wanted {
			server.WriteError(w, server.ErrForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
