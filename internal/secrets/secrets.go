// Package secrets 是伺服器機密參照解析與 GitLab 主機檢查的唯一入口。
// 可引用哪些參照、可連到哪些主機由維運端的啟動設定決定，未設定時一律拒絕。
package secrets

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
)

const (
	AllowedRefsEnv  = "HUSKY_ALLOWED_SECRET_REFS"
	AllowedHostsEnv = "HUSKY_GITLAB_ALLOWED_HOSTS"
	RunnerRefsEnv   = "HUSKY_RUNNER_TOKEN_REFS"
)

var (
	ErrRefNotAllowed  = errors.New("伺服器參照未列入白名單或為保留名稱")
	ErrHostNotAllowed = errors.New("GitLab 主機未列入白名單")

	refPattern    = regexp.MustCompile(`^env:[A-Za-z_][A-Za-z0-9_]*$`)
	reservedNames = []string{"HUSKY_DATABASE_URL", "HUSKY_GITLAB_TOKEN_ENCRYPTION_KEY", "HUSKY_DEV_ADMIN_TOKEN"}
)

// ValidRef 只檢查 env:NAME 格式。
func ValidRef(ref string) bool { return refPattern.MatchString(ref) }

// RunnerRefs 解析維運端的 Runner token 對照，鍵為「實例 UUID／專案 ID」。
func RunnerRefs() (map[string]string, error) {
	raw := os.Getenv(RunnerRefsEnv)
	if raw == "" {
		return nil, nil
	}
	var refs map[string]string
	if err := json.Unmarshal([]byte(raw), &refs); err != nil {
		return nil, errors.New("invalid " + RunnerRefsEnv + " JSON map")
	}
	return refs, nil
}

// Reserved 回報名稱是否屬於 Husky 自身的機密。無法解析 Runner 對照時全部視為保留。
func Reserved(name string) bool {
	if slices.Contains(reservedNames, name) {
		return true
	}
	runners, err := RunnerRefs()
	if err != nil {
		return true
	}
	for _, ref := range runners {
		if strings.TrimPrefix(ref, "env:") == name {
			return true
		}
	}
	return false
}

// CheckRef 檢查操作者填寫的參照能否引用，不讀取其值。
func CheckRef(ref string) error {
	if !ValidRef(ref) {
		return errors.New("invalid secret reference")
	}
	name := strings.TrimPrefix(ref, "env:")
	if Reserved(name) || !slices.Contains(list(AllowedRefsEnv), name) {
		return fmt.Errorf("%w：%s", ErrRefNotAllowed, name)
	}
	return nil
}

// Resolve 解析操作者填寫的參照。
func Resolve(ref string) (string, error) {
	if err := CheckRef(ref); err != nil {
		return "", err
	}
	return read(ref)
}

// ResolveRunnerRef 解析維運端在 Runner 對照指定的參照，不需列入白名單。
func ResolveRunnerRef(ref string) (string, error) {
	if !ValidRef(ref) {
		return "", errors.New("invalid secret reference")
	}
	if slices.Contains(reservedNames, strings.TrimPrefix(ref, "env:")) {
		return "", ErrRefNotAllowed
	}
	return read(ref)
}

func read(ref string) (string, error) {
	value := os.Getenv(strings.TrimPrefix(ref, "env:"))
	if value == "" {
		return "", errors.New("secret reference is unset or empty")
	}
	return value, nil
}

// CheckGitLabURL 檢查網址的主機與連接埠是否列入白名單。
// 未寫連接埠的項目只比對該通訊協定的預設埠。
func CheckGitLabURL(raw string) error {
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.User != nil || target.Hostname() == "" {
		return fmt.Errorf("%w：網址無效", ErrHostNotAllowed)
	}
	defaultPort := "443"
	if target.Scheme == "http" {
		defaultPort = "80"
	}
	host, port := canonicalHost(target.Hostname()), target.Port()
	if port == "" {
		port = defaultPort
	}
	for _, entry := range list(AllowedHostsEnv) {
		allowed, err := url.Parse("//" + entry)
		if err != nil || allowed.User != nil || allowed.Host != entry {
			continue
		}
		allowedPort := allowed.Port()
		if allowedPort == "" {
			allowedPort = defaultPort
		}
		if canonicalHost(allowed.Hostname()) == host && allowedPort == port {
			return nil
		}
	}
	return fmt.Errorf("%w：%s", ErrHostNotAllowed, target.Host)
}

func canonicalHost(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.String()
	}
	return host
}

func list(env string) []string {
	var entries []string
	for entry := range strings.SplitSeq(os.Getenv(env), ",") {
		if entry = strings.TrimSpace(entry); entry != "" {
			entries = append(entries, entry)
		}
	}
	return entries
}
