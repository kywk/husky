package board

import (
	"os"
	"testing"
)

// 測試固定資料使用的 GitLab 主機與伺服器參照。
func TestMain(m *testing.M) {
	os.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "gitlab.example.test")
	os.Setenv("HUSKY_ALLOWED_SECRET_REFS", "HUSKY_TEST_GITLAB_TOKEN")
	os.Exit(m.Run())
}
