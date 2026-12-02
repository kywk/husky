# FR0 開工交接

FR0 已交付開工文件，FR1–FR8 已完成實作並合併。FR9 彙整本機驗收、效能量測與 PM 的真實 GitLab／Runner 證據。審查基準為 `099cf5b`。既有 RV1–RV6 已結案，本輪使用 FR 任務編號。[FR9 交接](FR9.md)

## 開工順序

1. 由[分工表](../tasks.md)領取 FR1，依[產品規格](../../requirements/spec.md) RR-01、02 與 AC-09 建立可重複的派送案例。入口為 internal/gitlab/ci.go、internal/orchestration/guard.go 與 internal/release/worker.go。
2. 依[架構設計](../../architecture/recovery-and-reads.md)確認既有正式與一般部署的 guard 呼叫，再實作遷移與續作。實機使用隔離 repo、GitLab、Runner 與 PostgreSQL；模擬回應遺失時要能讀回同一個 operation。
3. 讀取與管理任務依[批次計畫](../implementation-plan.md)與[API 契約](../../api/recovery-and-reads.md)交付。各批的使用者可見行為已納入[操作指南](../../guides/user-guide.md)。
4. 各批基準、實作後數據、驗收操作與結果見[分工表的交付連結](../tasks.md#發版復原與查詢改善分工)。
