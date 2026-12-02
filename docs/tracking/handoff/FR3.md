# FR3 工單摘要批次讀取

`work/fr3` 完成實作及本機驗收，已納入 FR9 整合。摘要在原本的唯讀一致性交易中，先找出可見看板的活動卡與封存分支，再依同一批看板和卡片查指派、部署證據與 legacy 最新組版。共用組版只載入一次。這次沿用既有索引與封存卡片投影。[產品規格](../../requirements/spec.md#發版復原與查詢效能改善) · [FR9 交接](FR9.md)

## 驗收

| 條件 | 操作與預期 | 實際 |
| --- | --- | --- |
| RR-04 | 以同一份資料查多分支、每卡雙目標、只有封存及尚未組版的工單。擴大每個 repo 的分支數，確認摘要資料的 SQL 往返固定。 | 四組摘要 JSON 與基準逐位元組相同。活動卡固定 5 筆資料查詢。僅有封存或未命中時各 1 筆。舊 SIT 綁定、同時間最新組版的 ID 排序、UAT 批次、現行與最近確認回條均通過。 |
| AC-11 | 查詢同工單的 DEV、SIT 衝突、UAT 三個 repo，核對進度、組版明細識別碼與 pipeline 連結，再以只看得到兩個 repo 的身分查詢。 | 三個 repo 各自回傳正確的組版與進度。部分可見身分的內容與全可見結果中的對應兩個 repo 完全相同。 |
| AC-12 | 以 PostgreSQL 與授權替身檢查不可見工單與不存在工單，以及直接查詢未授權看板、組版、封存、其他工作區摘要。 | 不可見和不存在的工單同回 HTTP 200 與 `[]`。越權資源查詢回 404，移卡授權回歸通過。 |

GitLab 實機與替身的共用巡檢案例、瀏覽器走查及正式環境 p95 待整合實測。[既有 AC-12 整合證據](T11.md#ac-12-共用巡檢情境)

Go 回歸使用隔離 PostgreSQL 與 `jit=off`，執行 `go test ./... -count=1`。[摘要回歸](../../../internal/board/ticket_queries_test.go) · [看板存取隔離](../../../internal/board/postgres_test.go) · [部署證據](../../../internal/board/ticket_assignments_test.go)

## 固定資料集基準

基準為 `ebb2318`。兩版在同一台 macOS arm64 主機，以 Go 1.27.2 和 OrbStack 中的 PostgreSQL 17.11 執行同一套 fixture。各組有 3 個 repo、每 repo 1 或 20 條同工單的活動分支、每卡 2 個指派，以及每 repo 1 條舊格式的僅封存分支。每個可見範圍先暖機 5 次，再各量測 30 次。p95 涵蓋 Go HTTP 處理器執行到 JSON 寫入記錄器，包含本機資料庫連線。SQL 次數只計摘要的資料查詢，授權與交易指令另計。[量測程式](../../../internal/board/ticket_summary_benchmark_test.go)

基準版曾在預設查詢計畫設定下逾時。下表使用兩版相同的連線參數 `jit=off`、`join_collapse_limit=1`、`from_collapse_limit=1`、`plan_cache_mode=force_generic_plan`。回應大小為原始 JSON 位元組數。

| 分支／repo | 可見 repo | SQL 筆數（前 → 後） | p95（前 → 後） | 回應大小 |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 3 | 25 → 5 | 327.57 → 16.88 ms | 9,742 B |
| 1 | 2 | 17 → 5 | 552.15 → 11.10 ms | 6,732 B |
| 20 | 3 | 196 → 5 | 831.38 → 34.25 ms | 175,954 B |
| 20 | 2 | 131 → 5 | 1,154.36 → 29.71 ms | 122,062 B |

20 分支、3 repo 的 `EXPLAIN (ANALYZE, BUFFERS)` 中，基準的單目標狀態查詢規劃 98.90 ms、執行 14.66 ms。修改版合併讀取 120 個指派的目標狀態與證據，規劃 24.29 ms、執行 20.82 ms。候選快照的卡片節點執行 7 次，對應資料集中的 7 筆已限定目的地的組版。[基準計畫](../devlog/fr3/before-explain.txt.gz) · [修改後計畫](../devlog/fr3/after-explain.txt.gz)

在隔離 PostgreSQL 設定 `HUSKY_TEST_DATABASE_URL`，附上上述連線參數。於 FR3 版本以及 `ebb2318` 的獨立目錄各執行下列指令，為兩版設定不同的輸出目錄。基準目錄另外放入 FR3 的 `internal/board/ticket_summary_postgres_test.go` 與 `internal/board/ticket_summary_benchmark_test.go`。以 `cmp` 比對同名 JSON，執行計畫寫入 `20-all-repos.plans.txt`。

```sh
HUSKY_TICKET_BENCH_DIR=/tmp/husky-fr3-after \
  go test ./internal/board -run '^TestPostgresTicketSummaryBenchmark$' -v -count=1
```
