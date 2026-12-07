package metrics

import "sync/atomic"

// GitLab 錯誤分類。查無資源等正常回應不計入。
const (
	GitLabTransport = iota
	GitLabAuth
	GitLabRateLimited
	GitLabServer
)

var gitLabKinds = [...]string{"transport", "auth", "rate_limited", "server"}

var gitLabErrors [len(gitLabKinds)]atomic.Uint64

// GitLabError 累計本行程的 GitLab API 錯誤。
func GitLabError(kind int) {
	gitLabErrors[kind].Add(1)
}
