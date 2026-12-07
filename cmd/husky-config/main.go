// Command husky-config 檢查啟動設定是否涵蓋資料庫中引用的伺服器參照與 GitLab 主機。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"husky/internal/secrets"
	"husky/internal/store"
)

var errIncomplete = errors.New("白名單有缺漏，請依上列結果調整啟動設定")

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Getenv("HUSKY_DATABASE_URL"), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "husky-config:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, databaseURL string, output io.Writer) error {
	if len(args) != 1 || args[0] != "check" {
		return errors.New("用法：husky-config check")
	}
	if _, err := secrets.RunnerRefs(); err != nil {
		return err
	}
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	references, err := db.ConnectionReferences(ctx)
	if err != nil {
		return fmt.Errorf("讀取連線設定：%w", err)
	}
	return report(references, output)
}

// report 只輸出參照名稱與主機。
func report(references []store.ConnectionReference, output io.Writer) error {
	refs, hosts := map[string]string{}, map[string]string{}
	for _, reference := range references {
		for _, ref := range []string{reference.CredentialRef, reference.WebhookSecretRef} {
			if ref == "" {
				continue
			}
			name := strings.TrimPrefix(ref, "env:")
			switch {
			case secrets.Reserved(name):
				refs[name] = "保留名稱"
			case secrets.CheckRef(ref) != nil:
				refs[name] = "缺漏"
			default:
				refs[name] = "已列入"
			}
		}
		host := "（無法解析的網址）"
		if address, err := url.Parse(reference.BaseURL); err == nil && address.Host != "" {
			host = address.Host
		}
		// 同一主機的不同通訊協定有任一未通過即列為缺漏。
		if secrets.CheckGitLabURL(reference.BaseURL) != nil {
			hosts[host] = "缺漏"
		} else if hosts[host] == "" {
			hosts[host] = "已列入"
		}
	}
	complete := true
	for _, section := range []struct {
		title   string
		entries map[string]string
	}{
		{"伺服器參照（" + secrets.AllowedRefsEnv + "）", refs},
		{"GitLab 主機（" + secrets.AllowedHostsEnv + "）", hosts},
	} {
		fmt.Fprintln(output, section.title)
		if len(section.entries) == 0 {
			fmt.Fprintln(output, "  （沒有使用中的項目）")
		}
		for _, name := range slices.Sorted(maps.Keys(section.entries)) {
			status := section.entries[name]
			complete = complete && status == "已列入"
			fmt.Fprintf(output, "  %s\t%s\n", status, name)
		}
	}
	if !complete {
		return errIncomplete
	}
	return nil
}
