// skipgate 讀取 `go test -json` 的輸出，讓非預期的略過使 CI 失敗。
//
// 只有需要外部 GitLab lab 或手動量測的測試可以略過；其餘（包含缺少
// HUSKY_TEST_DATABASE_URL 的 PostgreSQL 整合測試）一律視為失敗。
// 測試本身的成敗仍由 go test 的結束碼決定，呼叫端須啟用 pipefail。
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// optIn 是允許略過的測試所提示的環境變數。
var optIn = []string{
	"HUSKY_TEST_GITLAB_LAB_STATE",
	"HUSKY_TEST_GITLAB_CATALOG_QA_STATE",
	"HUSKY_CC03_BENCH_DIR",
	"HUSKY_TICKET_BENCH_DIR",
	"HUSKY_HD09_BENCH",
	"HUSKY_HA_STRICT", // 尚待後續 HA 批次修正的已知缺口，HA10 以嚴格模式清零
}

type event struct {
	Action, Package, Test, Output string
}

func main() {
	unexpected, err := run(os.Stdin, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "skipgate:", err)
		os.Exit(1)
	}
	if len(unexpected) > 0 {
		fmt.Fprintf(os.Stderr, "錯誤：%d 個測試被非預期略過：\n  %s\n", len(unexpected), strings.Join(unexpected, "\n  "))
		os.Exit(1)
	}
}

// run 轉印套件結果與失敗測試的輸出，回傳非預期略過的測試。
func run(in io.Reader, out io.Writer) ([]string, error) {
	logs := map[string]*strings.Builder{}
	var unexpected []string
	passed, skipped, seen := 0, 0, 0
	reader := bufio.NewReader(in)
	for {
		line, readErr := reader.ReadString('\n')
		var e event
		if json.Unmarshal([]byte(line), &e) != nil {
			fmt.Fprint(out, line)
		} else if e.Test == "" {
			seen++
			fmt.Fprint(out, e.Output)
		} else {
			seen++
			name := e.Package + " " + e.Test
			if logs[name] == nil {
				logs[name] = &strings.Builder{}
			}
			switch e.Action {
			case "output":
				logs[name].WriteString(e.Output)
			case "pass":
				passed++
				delete(logs, name)
			case "fail":
				fmt.Fprint(out, logs[name].String())
				delete(logs, name)
			case "skip":
				skipped++
				if !allowed(logs[name].String()) {
					fmt.Fprint(out, logs[name].String())
					unexpected = append(unexpected, name)
				}
				delete(logs, name)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	if seen == 0 {
		return nil, fmt.Errorf("沒有收到任何 go test -json 事件")
	}
	// 逾時或 panic 時測試沒有結束事件，輸出仍需保留供查修。
	for _, log := range logs {
		fmt.Fprint(out, log.String())
	}
	fmt.Fprintf(out, "測試通過 %d、略過 %d（非預期 %d）\n", passed, skipped, len(unexpected))
	return unexpected, nil
}

func allowed(log string) bool {
	for _, name := range optIn {
		if strings.Contains(log, name) {
			return true
		}
	}
	return false
}
