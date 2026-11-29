package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"husky/internal/store"
)

// BoardConnector can add workspace defaults to the existing board creation endpoint.
type BoardConnector func(ctx context.Context, workspaceID, name string, gitlab store.GitLabBinding,
	settings store.SettingsPatch, skipWorkspaceTemplate bool) (store.Board, error)

func (s *Server) SetBoardConnector(connect BoardConnector) {
	s.connectBoard = connect
}

type workspaceResponse struct {
	store.Workspace
	CanManageDeploymentTemplates bool `json:"canManageDeploymentTemplates"`
}

func (s *Server) registerManagement() {
	s.Handle("GET /api/v1/workspaces", s.listWorkspaces)
	s.handleAdmin("POST /api/v1/workspaces", s.createWorkspace)
	s.Handle("GET /api/v1/workspaces/{id}/boards", s.listBoards)
	s.handleAdmin("POST /api/v1/workspaces/{id}/boards", s.createBoard)
	s.Handle("GET /api/v1/boards/{id}/settings", s.getBoardSettings)
	s.Handle("PATCH /api/v1/boards/{id}/settings", s.updateBoardSettings)
}

func (s *Server) handleAdmin(pattern string, handler http.HandlerFunc) {
	s.Handle(pattern, func(w http.ResponseWriter, r *http.Request) {
		subject, _ := SubjectFromContext(r.Context())
		if !subject.DevelopmentAdmin {
			WriteError(w, ErrForbidden)
			return
		}
		handler(w, r)
	})
}

func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	subject, _ := SubjectFromContext(ctx)
	workspaces, err := s.db.ListWorkspaces(ctx)
	if err != nil {
		WriteError(w, err)
		return
	}
	visible := make([]workspaceResponse, 0, len(workspaces))
	for _, workspace := range workspaces {
		allowed, err := s.canReadWorkspace(ctx, subject, workspace.ID)
		if err != nil {
			WriteError(w, err)
			return
		}
		if allowed {
			admin, err := s.canManageWorkspace(ctx, subject, workspace.ID)
			if err != nil {
				WriteError(w, err)
				return
			}
			visible = append(visible, workspaceResponse{workspace, admin})
		}
	}
	WriteJSON(w, http.StatusOK, visible)
}

func (s *Server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	request, err := ReadJSON[struct {
		Name string `json:"name"`
	}](w, r)
	if err != nil {
		WriteError(w, err)
		return
	}
	workspace, err := s.db.CreateWorkspace(r.Context(), request.Name)
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, workspaceResponse{workspace, true})
}

func (s *Server) listBoards(w http.ResponseWriter, r *http.Request) {
	boards, err := s.VisibleBoards(r.Context(), r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, boards)
}

func (s *Server) createBoard(w http.ResponseWriter, r *http.Request) {
	request, err := ReadJSON[struct {
		Name                  string              `json:"name"`
		GitLab                store.GitLabBinding `json:"gitlab"`
		Settings              store.SettingsPatch `json:"settings"`
		SkipWorkspaceTemplate bool                `json:"skipWorkspaceTemplate"`
	}](w, r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var board store.Board
	if s.connectBoard == nil {
		board, err = s.db.CreateBoard(r.Context(), r.PathValue("id"), request.Name, request.GitLab, request.Settings)
	} else {
		board, err = s.connectBoard(r.Context(), r.PathValue("id"), request.Name, request.GitLab, request.Settings, request.SkipWorkspaceTemplate)
	}
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusCreated, board)
}

func (s *Server) getBoardSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := s.RequireBoardAdmin(ctx, r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return
	}
	binding, err := s.db.BindingByBoard(ctx, board.ID)
	if err != nil {
		WriteError(w, err)
		return
	}
	writeSettings(w, binding)
}

func (s *Server) updateBoardSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	board, err := s.RequireBoardAdmin(ctx, r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return
	}
	patch, err := ReadJSON[store.SettingsPatch](w, r)
	if err != nil {
		WriteError(w, err)
		return
	}
	binding, err := s.db.UpdateBoardSettings(ctx, board.ID, patch)
	if err != nil {
		WriteError(w, err)
		return
	}
	writeSettings(w, binding)
}

func writeSettings(w http.ResponseWriter, binding store.Binding) {
	type connection struct {
		ID               string `json:"id"`
		BaseURL          string `json:"baseUrl"`
		CredentialRef    string `json:"credentialRef"`
		WebhookSecretRef string `json:"webhookSecretRef,omitempty"`
	}
	WriteJSON(w, http.StatusOK, struct {
		store.Settings
		Connection connection `json:"connection"`
	}{
		Settings: binding.Settings,
		Connection: connection{
			ID:               binding.Connection.ID,
			BaseURL:          binding.Connection.BaseURL,
			CredentialRef:    binding.Connection.CredentialRef,
			WebhookSecretRef: binding.Connection.WebhookSecretRef,
		},
	})
}

func ReadJSON[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	var data *T
	var zero T
	if err := dec.Decode(&data); err != nil || data == nil {
		return zero, fmt.Errorf("%w: expected a JSON object with supported fields", store.ErrInvalid)
	}
	var extra json.RawMessage
	if !errors.Is(dec.Decode(&extra), io.EOF) {
		return zero, fmt.Errorf("%w: expected one JSON object", store.ErrInvalid)
	}
	return *data, nil
}
