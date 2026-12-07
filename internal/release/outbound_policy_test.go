package release

import (
	"os"
	"testing"
)

// 測試固定資料使用的 GitLab 主機與伺服器參照。
func TestMain(m *testing.M) {
	os.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "127.0.0.1:9001,gitlab.example")
	os.Setenv("HUSKY_ALLOWED_SECRET_REFS", "HUSKY_RELEASE_FIXTURE_TOKEN")
	os.Exit(m.Run())
}
