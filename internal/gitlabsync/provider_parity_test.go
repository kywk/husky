package gitlabsync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"husky/internal/domain"
	"husky/internal/provider"
	"husky/internal/store"
)

func TestBranchSyncProviderParity(t *testing.T) {
	lab := os.Getenv("HUSKY_TEST_GITLAB_LAB_STATE")
	if lab == "" || os.Getenv("HUSKY_TEST_DATABASE_URL") == "" {
		t.Skip("set HUSKY_TEST_GITLAB_LAB_STATE and HUSKY_TEST_DATABASE_URL for the isolated AC-12 test")
	}
	const ticket = "AC-12"
	branch := fmt.Sprintf("ticket/%s-provider-parity-%d", ticket, time.Now().UnixNano())
	baseURL, projectID, candidate := prepareParityBranch(t, lab, branch)
	wantRepo := domain.RepositoryID{Provider: "gitlab", Instance: "00000000-0000-4000-8000-000000000012", ProjectID: projectID}
	ref := "refs/heads/" + branch

	for _, tc := range []struct {
		name       string
		repository func(*store.Store) provider.Repository
	}{
		{"gitlab", func(db *store.Store) provider.Repository { return NewClient(db, nil) }},
		{"substitute", func(*store.Store) provider.Repository {
			return &branchProvider{refs: map[domain.RepositoryID]map[string]string{wantRepo: {ref: candidate}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, db := syncDatabase(t)
			execSync(t, ctx, db, `INSERT INTO provider_instances (id, provider, base_url) VALUES ($1, $2, $3)`, wantRepo.Instance, wantRepo.Provider, baseURL)
			workspace, err := db.CreateWorkspace(ctx, "AC-12 provider parity")
			if err != nil {
				t.Fatal(err)
			}
			board, err := db.CreateBoard(ctx, workspace.ID, "AC-12 provider parity", store.GitLabBinding{
				BaseURL: baseURL, ProjectID: projectID, CredentialRef: "env:HUSKY_SYNC_PARITY_TOKEN",
			}, store.SettingsPatch{TicketBranchPattern: &branch})
			if err != nil {
				t.Fatal(err)
			}

			runSync(t, ctx, NewWorker(db, tc.repository(db), nil))

			var repo domain.RepositoryID
			var gotRef, gotTicket, gotSHA, list string
			var present bool
			err = db.Pool().QueryRow(ctx, `SELECT i.provider, i.id, r.project_id, c.branch_ref, c.ticket_key, c.sha, l.kind, c.branch_present
				FROM cards c JOIN board_lists l ON l.id=c.list_id JOIN boards b ON b.id=c.board_id
				JOIN repositories r ON r.id=b.repository_id JOIN provider_instances i ON i.id=r.instance_id
				WHERE b.id=$1`, board.ID).Scan(&repo.Provider, &repo.Instance, &repo.ProjectID, &gotRef, &gotTicket, &gotSHA, &list, &present)
			if err != nil {
				t.Fatal(err)
			}
			if repo != wantRepo || gotRef != ref || gotTicket != ticket || gotSHA != candidate || list != "local" || !present {
				t.Fatalf("unexpected card: repo=%+v ref=%s ticket=%s sha=%s list=%s present=%t", repo, gotRef, gotTicket, gotSHA, list, present)
			}
			checkCount(t, ctx, db, 1, `SELECT count(*) FROM cards WHERE board_id=$1`, board.ID)
			checkCount(t, ctx, db, 0, `SELECT count(*) FROM rebuild_intents WHERE board_id=$1`, board.ID)
			status, err := db.GitLabSyncStatus(ctx, board.ID)
			if err != nil || status.LastSuccessfulScanAt == nil || status.ScanError != "" {
				t.Fatalf("scan status: %+v, err=%v", status, err)
			}
			t.Logf("repo=%s/%s/%s ref=%s ticket=%s sha=%s list=%s present=%t cards=1 rebuild_intents=0",
				repo.Provider, repo.Instance, repo.ProjectID, gotRef, gotTicket, gotSHA, list, present)
		})
	}
}

func prepareParityBranch(t *testing.T, lab, branch string) (baseURL, projectID, sha string) {
	t.Helper()
	metadata, err := os.ReadFile(filepath.Join(lab, "smoke.json"))
	if err != nil {
		t.Fatal(err)
	}
	var smoke struct {
		ProjectID   int64  `json:"project_id"`
		ProjectPath string `json:"project_path"`
		PipelineURL string `json:"pipeline_url"`
		SHA         string
	}
	if err := json.Unmarshal(metadata, &smoke); err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(smoke.PipelineURL)
	if err != nil || address.User != nil || address.Scheme != "http" || !net.ParseIP(address.Hostname()).IsLoopback() ||
		smoke.ProjectID <= 0 || smoke.ProjectPath != "root/husky-t11-smoke" || len(smoke.SHA) != 40 {
		t.Fatal("smoke.json does not identify the isolated GitLab fixture")
	}
	secret, err := os.ReadFile(filepath.Join(lab, "secrets", "gitlab-provider-token"))
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(string(secret))
	t.Setenv("HUSKY_SYNC_PARITY_TOKEN", token)
	base := address.Scheme + "://" + address.Host
	project := strconv.FormatInt(smoke.ProjectID, 10)
	api := base + "/api/v4/projects/" + project + "/repository/branches"
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	request := func(method, suffix string, want int) []byte {
		r, err := http.NewRequestWithContext(context.Background(), method, api+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("PRIVATE-TOKEN", token)
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("GitLab branch fixture %s returned HTTP %d, want %d", method, response.StatusCode, want)
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	query := url.Values{"branch": {branch}, "ref": {smoke.SHA}}
	request(http.MethodPost, "?"+query.Encode(), http.StatusCreated)
	t.Cleanup(func() { request(http.MethodDelete, "/"+url.PathEscape(branch), http.StatusNoContent) })

	// Wait for the lab's branch-list cache before running the shared scenario once.
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		var branches []struct{ Name string }
		if err := json.Unmarshal(request(http.MethodGet, "?page=1&per_page=100", http.StatusOK), &branches); err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(branches, func(item struct{ Name string }) bool { return item.Name == branch }) {
			return base, project, smoke.SHA
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("GitLab did not list the temporary branch")
	return "", "", ""
}
