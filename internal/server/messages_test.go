package server_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"testing"

	"husky/internal/message"
	"husky/internal/secrets"
	"husky/internal/server"
	"husky/internal/store"
)

// 中文句、狀態碼與原有代碼不變，另附更細的代碼與參數。
func TestWriteErrorAddsMessageCodes(t *testing.T) {
	overlap := &store.SuccessBranchOverlapError{TargetID: "sit", Branch: "a", OtherTargetID: "uat", OtherBranch: "a/b"}
	for _, tc := range []struct {
		err          error
		status       int
		code, reason string
		text         string
		params       map[string]string
	}{
		{store.ErrWorkspaceGitLabChanged, 409, "workspace_gitlab_changed", "", "工作區 GitLab 設定已更新，請重新載入後再試。", nil},
		{store.ErrGitLabTokenKey, 503, "gitlab_token_key_unavailable", "", "伺服器尚未配置有效的 GitLab 權杖加密金鑰。", nil},
		{store.ErrGitLabCredential, 503, "gitlab_credential_unavailable", "", "無法讀取 GitLab 權杖，請檢查伺服器設定或重新儲存權杖。", nil},
		{secrets.ErrRefNotAllowed, 400, "secret_ref_not_allowed", "", "此伺服器參照未列入白名單或屬保留名稱，請洽維運人員確認 HUSKY_ALLOWED_SECRET_REFS。", nil},
		{secrets.ErrHostNotAllowed, 400, "gitlab_host_not_allowed", "", "此 GitLab 主機未列入白名單，請洽維運人員確認 HUSKY_GITLAB_ALLOWED_HOSTS。", nil},
		{overlap, 400, "success_branch_overlap", "", "部署目標「sit」的成功部署分支「a」與「uat」的分支「a/b」衝突。請改用不同路徑的分支名稱。",
			map[string]string{"target": "sit", "branch": "a", "otherTarget": "uat", "otherBranch": "a/b"}},
		{store.ValidateRepositoryBranches("main", "feature/*", "["), 400, "invalid_request", "branch_pattern_invalid",
			"第 2 組分支比對規則須為有效的 glob", map[string]string{"position": "2"}},
		{fmt.Errorf("%w: %w", store.ErrInvalid, message.GitLabTokenInvalid.Err()), 400, "invalid_request", "gitlab_token_invalid", "GitLab Access Token 格式無效", nil},
		{fmt.Errorf("%w: name is required", store.ErrInvalid), 400, "invalid_request", "", "name is required", nil},
		{server.ErrForbidden, 403, "forbidden", "", "", nil},
	} {
		w := httptest.NewRecorder()
		server.WriteError(w, tc.err)
		var got struct {
			Code, Message, Reason string
			Params                map[string]string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != tc.status || got.Code != tc.code || got.Reason != tc.reason || got.Message != tc.text || !reflect.DeepEqual(got.Params, tc.params) {
			t.Errorf("%v: %d %s", tc.err, w.Code, w.Body)
		}
	}
}
