package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"husky/internal/message"
	"husky/internal/provider"
	"husky/internal/secrets"
	"husky/internal/store"
)

type Options struct {
	Identity                provider.Identity
	BrowserAuth             *BrowserAuth
	Authorization           provider.Authorization
	ProjectCatalog          WorkspaceProjectCatalog
	DevelopmentAdminEnabled bool
	DevelopmentAdminToken   string

	// NamedUsersAreGlobalAdmins grants global access to subjects authenticated by Identity.
	// It requires Identity and is mutually exclusive with DevelopmentAdminEnabled.
	NamedUsersAreGlobalAdmins bool

	// RequireSecondApprover 讓所有看板強制「核准者不得為發版者」，看板設定無法關閉。
	RequireSecondApprover bool
}

type Server struct {
	mux               *http.ServeMux
	db                *store.Store
	identity          provider.Identity
	authorization     provider.Authorization
	connectBoard      BoardConnector
	projectCatalog    WorkspaceProjectCatalog
	devAdminEnabled   bool
	devAdminTokenHash [sha256.Size]byte
	namedGlobalAdmin  bool
	httpsDeployment   bool
	secondApprover    bool
}

// SecondApproverForced 回報部署層是否強制雙人規則。
func (s *Server) SecondApproverForced() bool { return s.secondApprover }

func New(db *store.Store, options Options) (*Server, error) {
	if options.BrowserAuth != nil {
		if options.DevelopmentAdminEnabled || options.DevelopmentAdminToken != "" {
			return nil, errors.New("LDAP and development administrator credentials are mutually exclusive")
		}
		if options.Identity != nil && options.Identity != options.BrowserAuth {
			return nil, errors.New("LDAP requires its browser identity provider")
		}
		options.Identity = options.BrowserAuth
	}
	if options.NamedUsersAreGlobalAdmins && (options.Identity == nil || options.DevelopmentAdminEnabled) {
		return nil, errors.New("named global administration requires Identity and development admin disabled")
	}
	if options.DevelopmentAdminEnabled && (options.DevelopmentAdminToken == "" || strings.ContainsFunc(options.DevelopmentAdminToken, unicode.IsSpace)) {
		return nil, errors.New("HUSKY_DEV_ADMIN_TOKEN must be a nonempty bearer token when development admin is enabled")
	}
	authorization := options.Authorization
	if authorization == nil {
		authorization = MembershipAuthorization{Store: db}
	}
	s := &Server{
		mux:               http.NewServeMux(),
		db:                db,
		identity:          options.Identity,
		authorization:     authorization,
		projectCatalog:    options.ProjectCatalog,
		devAdminEnabled:   options.DevelopmentAdminEnabled,
		devAdminTokenHash: sha256.Sum256([]byte(options.DevelopmentAdminToken)),
		namedGlobalAdmin:  options.NamedUsersAreGlobalAdmins,
		secondApprover:    options.RequireSecondApprover,
		// LDAP 模式的 HUSKY_PUBLIC_BASE_URL 必為 HTTPS。
		httpsDeployment: options.BrowserAuth != nil,
	}
	s.HandlePublic("GET /healthz", http.HandlerFunc(s.health))
	s.registerBrowserAuth(options.BrowserAuth)
	s.registerManagement()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.SecurityHeaders(Compress(s.mux)).ServeHTTP(w, r)
}

// Handle 註冊需身分驗證的業務路由，資源授權由 handler 依實際資源套用。
func (s *Server) Handle(pattern string, handler http.HandlerFunc) {
	authenticate, writeAuthError := s.authenticate, WriteError
	if browser, ok := s.identity.(*BrowserAuth); ok {
		authenticate, writeAuthError = browser.Authenticate, writeBrowserAuthError
	}
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		subject, err := authenticate(r)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), subjectKey{}, subject)
		handler(w, r.WithContext(ctx))
	})
}

// HandlePublic 註冊健康檢查及由 provider 驗證的 webhook。
func (s *Server) HandlePublic(pattern string, handler http.Handler) {
	s.mux.Handle(pattern, handler)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Pool().Ping(ctx); err != nil {
		WriteJSON(w, http.StatusServiceUnavailable, errorResponse{Code: "database_unavailable"})
		return
	}
	WriteJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "ok"})
}

func ListenAndServe(ctx context.Context, address string, handler http.Handler) error {
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}

type errorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
	// Reason 是比 Code 更細的句子代碼，兩者相同時省略。
	Reason  string                           `json:"reason,omitempty"`
	Params  map[string]string                `json:"params,omitempty"`
	Details *store.SuccessBranchOverlapError `json:"details,omitempty"`
}

func newErrorResponse(code string, body message.Message) errorResponse {
	response := errorResponse{Code: code, Message: body.Reason, Params: body.ReasonParams}
	if body.ReasonCode != code {
		response.Reason = body.ReasonCode
	}
	return response
}

// WriteProblem 回報固定句的錯誤，附上供其他語言翻譯的代碼與參數。
func WriteProblem(w http.ResponseWriter, status int, code string, body message.Message) {
	WriteJSON(w, status, newErrorResponse(code, body))
}

func WriteError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	var body message.Message
	var details *store.SuccessBranchOverlapError
	var overlap *store.SuccessBranchOverlapError
	switch {
	case errors.Is(err, ErrUnauthenticated):
		w.Header().Set("WWW-Authenticate", "Bearer")
		status, code = http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, store.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, store.ErrRepoRegistered):
		status, code = http.StatusConflict, "repository_already_registered"
	case errors.Is(err, store.ErrWorkspaceGitLabChanged):
		status, code = http.StatusConflict, "workspace_gitlab_changed"
		body = message.WorkspaceGitLabChanged
	case errors.Is(err, store.ErrGitLabTokenKey):
		status, code = http.StatusServiceUnavailable, "gitlab_token_key_unavailable"
		body = message.GitLabTokenKeyUnavailable
	case errors.Is(err, store.ErrGitLabCredential):
		status, code = http.StatusServiceUnavailable, "gitlab_credential_unavailable"
		body = message.GitLabCredentialUnreadable
	case errors.Is(err, secrets.ErrRefNotAllowed):
		status, code = http.StatusBadRequest, "secret_ref_not_allowed"
		body = message.SecretRefNotAllowed
	case errors.Is(err, secrets.ErrHostNotAllowed):
		status, code = http.StatusBadRequest, "gitlab_host_not_allowed"
		body = message.GitLabHostNotAllowed
	case errors.Is(err, store.ErrReleasePublishing):
		status, code = http.StatusConflict, "release_publishing"
	case errors.As(err, &overlap):
		status, code = http.StatusBadRequest, "success_branch_overlap"
		body, details = overlap.Message(), overlap
	case errors.Is(err, store.ErrInvalid):
		status, code = http.StatusBadRequest, "invalid_request"
		var problem message.Error
		errors.As(err, &problem)
		body = problem.Message
		body.Reason = strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": ")
	default:
		slog.Error("request failed", "error", err)
	}
	response := newErrorResponse(code, body)
	response.Details = details
	WriteJSON(w, status, response)
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("write JSON response", "error", err)
	}
}
