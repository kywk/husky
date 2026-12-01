# FR0 開工交接

狀態：開工文件已完成；FR1–FR9 待實作。審查基準為 main 的 099cf5b。既有 RV1–RV6 已結案，本輪另用 FR 任務編號。

1. 由[分工表](../tasks.md)領取 FR1，依[產品規格](../../requirements/spec.md) RR-01、02 與 AC-09 建立可重複的派送案例。入口為 internal/gitlab/ci.go、internal/orchestration/guard.go 與 internal/release/worker.go。
2. 依[架構設計](../../architecture/recovery-and-reads.md)確認既有正式與一般部署的 guard 呼叫，再實作遷移與續作。實機使用隔離 repo、GitLab、Runner 與 PostgreSQL；模擬回應遺失時要能讀回同一個 operation。
3. 後續讀取與管理任務沿用[介面草案](../../api/recovery-and-reads.md)及[批次計畫](../implementation-plan.md)。使用者可見行為在各批交付時同步更新 docs/guides/user-guide.md。
4. 交接時逐項留下任務、提交、AC、資料集與環境、操作、預期、實際、證據位置及待驗項目。尚待取得先前版本效能基準、實作後數據、瀏覽器與 GitLab 實機結果。
