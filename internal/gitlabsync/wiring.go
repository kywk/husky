// Package gitlabsync connects GitLab event intake and branch reconciliation to Husky.
package gitlabsync

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"husky/internal/domain"
	"husky/internal/gitlab"
	"husky/internal/provider"
	"husky/internal/secrets"
	"husky/internal/server"
	"husky/internal/store"
)

func NewClient(db *store.Store, httpClient *http.Client) *gitlab.Client {
	repository := func(ctx context.Context, repo domain.RepositoryID) (gitlab.Connection, error) {
		binding, err := db.BindingByRepository(ctx, repo)
		if err != nil {
			return gitlab.Connection{}, err
		}
		access, err := db.ResolveGitLabAccess(ctx, binding.Connection)
		if err != nil {
			return gitlab.Connection{}, err
		}
		environments := binding.Settings.Environments
		return gitlab.Connection{
			BaseURL: binding.Connection.BaseURL, AccessToken: access.Token,
			AllowAnonymous: binding.Connection.WorkspaceManaged, SkipTLSVerify: access.SkipTLSVerify,
			Environments: map[domain.Environment]string{
				domain.EnvDEV: environments.DEV, domain.EnvSIT: environments.SIT, domain.EnvUAT: environments.UAT,
				domain.EnvPROD: binding.Settings.ProductionEnvironment,
			},
		}, nil
	}
	webhook := func(ctx context.Context, connectionID, projectID string) (gitlab.WebhookBinding, error) {
		binding, err := db.BindingByConnection(ctx, connectionID, projectID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && binding.Connection.WebhookSecretRef == "") {
			return gitlab.WebhookBinding{}, gitlab.ErrWebhookUnauthorized
		}
		if err != nil {
			return gitlab.WebhookBinding{}, err
		}
		secret, err := secrets.Resolve(binding.Connection.WebhookSecretRef)
		if err != nil {
			return gitlab.WebhookBinding{}, err
		}
		return gitlab.WebhookBinding{Repository: binding.Board.Repository.RepositoryID, Secret: secret}, nil
	}
	return gitlab.New(httpClient, repository, webhook)
}

func RegisterRoutes(srv *server.Server, db *store.Store, webhook provider.Webhook) {
	srv.HandlePublic("POST /api/v1/hooks/gitlab/{connection}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const bodyLimit = 2 << 20
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bodyLimit))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "webhook exceeds body limit", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "could not read webhook", http.StatusBadRequest)
			}
			return
		}
		ctx := r.Context()
		connection := r.PathValue("connection")
		event, err := webhook.VerifyAndParse(ctx, connection, r.Header, body)
		if err == nil {
			err = db.EnqueueGitLabEvent(ctx, connection, event)
		}
		switch {
		case err == nil, errors.Is(err, gitlab.ErrWebhookIgnored):
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, gitlab.ErrWebhookUnauthorized), errors.Is(err, store.ErrNotFound):
			http.Error(w, "webhook authentication failed", http.StatusUnauthorized)
		case errors.Is(err, gitlab.ErrWebhookInvalid):
			http.Error(w, "invalid GitLab webhook", http.StatusBadRequest)
		default:
			slog.Error("GitLab webhook intake failed", "error", err)
			http.Error(w, "webhook intake unavailable", http.StatusServiceUnavailable)
		}
	}))
	srv.Handle("GET /api/v1/boards/{id}/sync", func(w http.ResponseWriter, r *http.Request) {
		board, err := srv.Board(r.Context(), r.PathValue("id"))
		if err != nil {
			server.WriteError(w, err)
			return
		}
		status, err := db.GitLabSyncStatus(r.Context(), board.ID)
		if err != nil {
			server.WriteError(w, err)
			return
		}
		server.WriteJSON(w, http.StatusOK, status)
	})
}

func RegisterWorker(worker *server.Worker, db *store.Store, repository provider.Repository, wake store.WakePipeline) error {
	sync := NewWorker(db, repository, wake)
	return worker.RegisterJob("gitlab-sync", sync.Run)
}
