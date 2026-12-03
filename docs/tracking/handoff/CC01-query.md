# CC01 單號查詢基準

PM 在 7be7c09 使用獨立 PostgreSQL 16 容器與本機 Homebrew Go，執行下列既有基準。每組 30 次請求，2026-12-03 四組均通過。回應是既有單號摘要的 JSON。CC03 交付工作區聚合端點後須單獨量測首頁。

| 分支數 | 可見 repo 數 | 摘要 SQL 次數 | p95（ms） | 回應（bytes） |
| --- | --- | --- | --- | --- |
| 1 | 3 | 5 | 3.052 | 9,742 |
| 1 | 2 | 5 | 2.568 | 6,732 |
| 20 | 3 | 5 | 7.100 | 175,954 |
| 20 | 2 | 5 | 5.284 | 122,062 |

在隔離資料庫設定 HUSKY_TEST_DATABASE_URL，再執行：

```sh
env -u GOROOT HUSKY_TICKET_BENCH_DIR=/private/tmp/husky-cc01-fr3-measure /opt/homebrew/opt/go/bin/go test ./internal/board -run '^TestPostgresTicketSummaryBenchmark$' -v -count=1
```

首次執行繼承 mise Go 1.23 的 GOROOT，缺少 crypto/pbkdf2，未進入測試。上列命令使用 Homebrew 工具鏈後完成。
