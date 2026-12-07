package gitlabsync

import (
	"os"
	"testing"
)

// 測試固定資料使用的 GitLab 主機與伺服器參照。
func TestMain(m *testing.M) {
	os.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "gitlab.example")
	os.Setenv("HUSKY_ALLOWED_SECRET_REFS", "HUSKY_SYNC_TEST_TOKEN,HUSKY_SYNC_TEST_WEBHOOK,HUSKY_SYNC_PARITY_TOKEN")
	os.Exit(m.Run())
}
