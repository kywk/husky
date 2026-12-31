package artifacts

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"husky/internal/message"
	"husky/internal/server"
	"husky/internal/store"
)

func (s *Service) RegisterRoutes(srv *server.Server) {
	srv.HandlePublic("PUT /api/v1/internal/deployments/{operationID}/artifacts/{uploadID}", http.HandlerFunc(s.put))
	const runs = "/api/v1/boards/{boardID}/runs/{runID}/artifacts"
	srv.Handle("GET "+runs, s.artifactRead(srv, s.list))
	srv.Handle("GET "+runs+"/{artifactID}/download", s.artifactRead(srv, s.download))
}

func (s *Service) put(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || len(auth[0]) > 16<<10 {
		server.WriteError(w, server.ErrUnauthenticated)
		return
	}
	parts := strings.Fields(auth[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		server.WriteError(w, server.ErrUnauthenticated)
		return
	}
	if s.runner == nil || s.audience == "" || s.objects == nil {
		writeError(w, errStorage)
		return
	}
	opID, uploadID := r.PathValue("operationID"), r.PathValue("uploadID")
	query, queryErr := url.ParseQuery(r.URL.RawQuery)
	filePath := query.Get("path")
	if opID == "" || len(opID) > 200 || !uuidText.MatchString(uploadID) || queryErr != nil || len(query["path"]) != 1 {
		server.WriteError(w, store.ErrInvalid)
		return
	}
	if !validPath(filePath) {
		server.WriteError(w, server.ErrForbidden)
		return
	}
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(transferTimeout)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
	op, identity, err := s.authorizeUpload(r.Context(), opID, parts[1], filePath)
	if err != nil {
		writeError(w, err)
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	digest := r.Header.Values("X-Artifact-SHA256")
	if err != nil || contentType != "application/octet-stream" || r.ContentLength < 0 ||
		(r.ContentLength == 0 && r.Header.Get("Content-Length") != "0") ||
		len(digest) != 1 || !digestText.MatchString(digest[0]) {
		server.WriteError(w, store.ErrInvalid)
		return
	}
	if r.ContentLength > s.maxBytes {
		writeError(w, errTooLarge)
		return
	}
	u := upload{requestID: uploadID, Artifact: Artifact{
		BoardID: op.boardID, RunID: op.runID, CandidateID: op.candidateID, TargetID: op.target.TargetID,
		OperationID: opID, PipelineID: identity.PipelineID, JobID: identity.JobID, CandidateSHA: op.sha,
		Path: filePath, SizeBytes: r.ContentLength, SHA256: digest[0],
	}}
	result, created, err := s.receive(r.Context(), u, r.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	server.WriteJSON(w, status, result)
}

func (s *Service) artifactRead(srv *server.Server, handler func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		board, err := srv.Board(r.Context(), r.PathValue("boardID"))
		if err != nil {
			server.WriteError(w, err)
			return
		}
		runID := strings.ToLower(r.PathValue("runID"))
		if !uuidText.MatchString(runID) {
			server.WriteError(w, store.ErrNotFound)
			return
		}
		handler(w, r, board.ID, runID)
	}
}

type artifactPage struct {
	BoardID    string     `json:"boardId"`
	RunID      string     `json:"runId"`
	Items      []Artifact `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

type pageCursor struct {
	BoardID, RunID, TargetID, ID string
	ReceivedAt                   time.Time
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, boardID, runID string) {
	query := r.URL.Query()
	limit, targetID := 25, query.Get("targetId")
	if value := query.Get("limit"); value != "" {
		var err error
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 100 {
			server.WriteError(w, store.ErrInvalid)
			return
		}
	}
	if len(targetID) > 200 {
		server.WriteError(w, store.ErrInvalid)
		return
	}
	var at *time.Time
	var id *string
	if value := query.Get("cursor"); value != "" {
		var cursor pageCursor
		if len(value) > 1024 {
			server.WriteError(w, store.ErrInvalid)
			return
		}
		decoded, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.BoardID != boardID || cursor.RunID != runID ||
			cursor.TargetID != targetID || !uuidText.MatchString(cursor.ID) || cursor.ReceivedAt.IsZero() {
			server.WriteError(w, store.ErrInvalid)
			return
		}
		at, id = &cursor.ReceivedAt, &cursor.ID
	}
	ctx := r.Context()
	var available bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orchestration_runs WHERE board_id = $1 AND id = $2)`, boardID, runID).Scan(&available)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	if !available {
		server.WriteError(w, store.ErrNotFound)
		return
	}
	rows, err := s.pool.Query(ctx, artifactProjection+`
		WHERE a.board_id = $1 AND a.run_id = $2 AND ($3 = '' OR a.target_id = $3)
		  AND ($4::timestamptz IS NULL OR (a.received_at, a.id) < ($4, $5::uuid))
		ORDER BY a.received_at DESC, a.id DESC LIMIT $6`, boardID, runID, targetID, at, id, limit+1)
	if err != nil {
		server.WriteError(w, err)
		return
	}
	defer rows.Close()
	page := artifactPage{BoardID: boardID, RunID: runID, Items: make([]Artifact, 0, limit)}
	for rows.Next() {
		item, err := readRecord(rows)
		if err != nil {
			server.WriteError(w, err)
			return
		}
		if len(page.Items) == limit {
			last := page.Items[limit-1]
			cursor := pageCursor{BoardID: boardID, RunID: runID, TargetID: targetID, ID: last.ID, ReceivedAt: last.ReceivedAt}
			encoded, err := json.Marshal(cursor)
			if err != nil {
				server.WriteError(w, err)
				return
			}
			page.NextCursor = base64.RawURLEncoding.EncodeToString(encoded)
			break
		}
		page.Items = append(page.Items, item.Artifact)
	}
	if err := rows.Err(); err != nil {
		server.WriteError(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, page)
}

func (s *Service) download(w http.ResponseWriter, r *http.Request, boardID, runID string) {
	id := r.PathValue("artifactID")
	if !uuidText.MatchString(id) {
		server.WriteError(w, store.ErrNotFound)
		return
	}
	rec, err := readRecord(s.pool.QueryRow(r.Context(), artifactProjection+` WHERE a.board_id = $1 AND a.run_id = $2 AND a.id = $3`,
		boardID, runID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		err = store.ErrNotFound
	}
	if err != nil {
		server.WriteError(w, err)
		return
	}
	if rec.State == "expired" {
		writeError(w, errExpired)
		return
	}
	if s.objects == nil {
		writeError(w, errStorage)
		return
	}
	file, size, err := s.objects.Open(r.Context(), rec.key)
	if err != nil {
		var expired bool
		// A worker can unlink the file after the metadata query, at the expiry boundary.
		if errors.Is(err, fs.ErrNotExist) && s.pool.QueryRow(r.Context(), `SELECT expires_at <= statement_timestamp()
			FROM deployment_artifacts WHERE id = $1`, rec.ID).Scan(&expired) == nil && expired {
			writeError(w, errExpired)
			return
		}
		if errors.Is(err, fs.ErrNotExist) {
			// The root verified, yet a live object is gone: keep it for review.
			s.recordAnomaly(r.Context(), rec.ID, rec.key, "missing_on_download")
		}
		writeError(w, errors.Join(errStorage, err))
		return
	}
	defer file.Close()
	if size != rec.SizeBytes {
		writeError(w, errors.Join(errStorage, errors.New("saved artifact size changed")))
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(transferTimeout))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": rec.Filename}))
	w.Header().Set("Content-Length", strconv.FormatInt(rec.SizeBytes, 10))
	w.Header().Set("X-Artifact-SHA256", rec.SHA256)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		if _, err := io.CopyN(w, file, rec.SizeBytes); err != nil && r.Context().Err() == nil {
			slog.Error("stream artifact", "artifact", rec.ID, "error", err)
		}
	}
}

func writeError(w http.ResponseWriter, err error) {
	type response struct {
		Code    string `json:"code"`
		Message string `json:"message,omitempty"`
	}
	var status int
	var body response
	switch {
	case errors.Is(err, errPending):
		w.Header().Set("Retry-After", "2")
		status, body = http.StatusConflict, response{Code: "artifact_operation_pending"}
	case errors.Is(err, errContentConflict):
		status, body = http.StatusConflict, response{Code: "artifact_content_conflict"}
	case errors.Is(err, errChecksum):
		status, body = http.StatusUnprocessableEntity, response{Code: "artifact_checksum_mismatch"}
	case errors.Is(err, errTooLarge):
		status, body = http.StatusRequestEntityTooLarge, response{Code: "artifact_too_large"}
	case errors.Is(err, errExpired):
		status, body = http.StatusGone, response{Code: "artifact_expired", Message: message.ArtifactExpired.Reason}
	case errors.Is(err, errStorage):
		slog.Error("artifact storage unavailable", "error", err)
		status, body = http.StatusServiceUnavailable, response{Code: "artifact_storage_unavailable", Message: message.ArtifactStorageUnavailable.Reason}
	case errors.Is(err, errPlatform):
		slog.Error("artifact job verification unavailable", "error", err)
		status, body = http.StatusServiceUnavailable, response{Code: "artifact_platform_unavailable"}
	default:
		server.WriteError(w, err)
		return
	}
	server.WriteJSON(w, status, body)
}
