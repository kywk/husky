package server_test

import (
	"os"
	"testing"
)

// 測試固定資料使用的 GitLab 主機與伺服器參照。
func TestMain(m *testing.M) {
	os.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "gitlab.example,gitlab.example.test,other-gitlab.example")
	os.Setenv("HUSKY_ALLOWED_SECRET_REFS", "HUSKY_TEST_GITLAB_TOKEN,HUSKY_TEST_HOOK,HUSKY_TEST_WORKSPACE_GITLAB_TOKEN,HUSKY_TEST_TLS_GITLAB_TOKEN,HUSKY_TEST_CATALOG_TOKEN,HUSKY_TEST_GITLAB_CATALOG_QA_TOKEN")
	os.Exit(m.Run())
}
