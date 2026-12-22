# HA 整合交接

2026-12-22，Claude Code。整合版 6816f11（feature/ha），基線 7dd950b（develop，含 HA00）。逐批紀錄：[HA01](../devlog/HA01.md)～[HA10](../devlog/HA10.md)。

**結論：實作與模擬／雙程序驗收完成，嚴格模式零 GAP、零 FAIL。兩台 Linux 實機、真實 GitLab 與共享掛載仍為 NOT_RUN，未驗清零前不得宣告服務 HA 已驗收。**

## 版本與環境

macOS arm64、Go 1.25.0、Node 22.24.0、npm 10.9.9、PostgreSQL 17（專用容器，127.0.0.1 埠，bind 位於 `~/workspace/tests/husky/HA-env/docker/postgres`）。在 `~/workspace/worktrees/husky/wave-d` 工作樹執行，快取與證據在 `~/workspace/tests/husky/HA-env/`。Migration 新增 0044 login_attempts、0045 artifact_root（probe、anomaly）、0046 plugin_receipt_events，皆為附加式。

## 命令

| 命令 | 退出碼與結果 |
| --- | --- |
| `go test -p 1 -race -count=1` gitlabsync、store、pluginsource、plugins、plugintransport、pluginrunner、server、artifacts、webhooks、ha | 0 |
| `HUSKY_HA_STRICT=1 bash scripts/ci/go.sh` | 0，516 通過、5 允許略過（既有 lab／bench），非預期 0 |
| `python3 -B -m unittest discover -s scripts/qa` | 0，14 通過 |
| `bash scripts/ci/web.sh` | 0 |
| `npx playwright install chromium --only-shell`；`bash scripts/ci/e2e.sh --workers=3 --reporter=list` | 0；96 通過 |
| `python3 -B scripts/qa/ha.py --strict --old-revision 7dd950b --db-container husky-ha-pg --evidence …/HA10/evidence` | 0，24 PASS、1 NOT_RUN |

## HA-AC 對照

層級：同程序＝兩副本各自連線池與監聽、共用真實 PostgreSQL；雙程序＝兩個獨立 API 程序；實機＝兩台 Linux 主機。

| HA-AC | 結果 | 證據 | 未驗 |
| --- | --- | --- | --- |
| 01 收件 | PASS | 雙程序 webhook-kill-resend（A 204 後 SIGKILL、B 重送 204、一筆、重啟可查）、wrong-secret 401；同程序提交後斷線、503、413 | 真實 GitLab 重送 NOT_RUN |
| 02 觀察 | PASS | TestHAConcurrentObservers（48 次並行觀察生 3 份計畫、影子不回灌）；pluginsource 歸屬不明零派送 | 真實 GitLab 延遲證據 NOT_RUN |
| 03 競領 | PASS | TestHAClaimRace（單一勝者整份計畫、排空不領、排隊原因 nodes_busy／nodes_draining／dispatch_paused）；TestHARunnerFailover 步驟同機有序 | 兩台 Linux Runner NOT_RUN |
| 04 續租切換 | PASS | TestHARunnerFailover、TestHALostStartedAck、TestHALostCompleteAck、TestLeaseReconnectBounded | 實機 mTLS 入口切換 NOT_RUN |
| 05 失聯 | PASS | TestHAPreparingExpiry、TestHARunningExpiry、TestHATransientStatus、TestGateStopsNewSteps、TestClaimRejectsExpiredOrSkewedLease | 實機 Docker 容器終止與節點隔離 NOT_RUN |
| 06 外送與核對 | PASS | TestHADeliveryReceiptsAndUnknown、TestHACommandRace、pluginrunner TestProxy | 可計次真實接收端 NOT_RUN |
| 07 身分 | PASS | 雙程序 login-limit-alternating（第 6 次 429）；TestHABrowserSessionAcrossReplicas（跨副本登出、並行恰 5、DB 斷線 503） | 實際負載平衡器 XFF NOT_RUN |
| 08 產物 | PASS | TestHAArtifactRootMismatch、TestHAArtifactProbeAcrossReplicas、TestPostgresArtifactLifecycle（缺檔記錄） | 兩台主機共享 POSIX 掛載 NOT_RUN |
| 09 撤離與依賴 | PASS | 雙程序 role-readiness、api-drain-sigterm、database-pause-resume；TestHAReplicaDrainStopsClaims | 一般／外掛 Worker 雙程序逐台停止、實機 NOT_RUN |
| 10 升級回退 | PASS | 雙程序 upgrade-ha-rollback（舊版寫入→新版 HA 遷移就緒→舊版回退可查可重送、收件 1、plugin_jobs 0）；TestHAUpgradeFromSingleNodeSchema、TestHAMigrationsAreForwardCompatible | 正式資料量與備份還原演練 NOT_RUN |

## 切換與回退證據

`ha.py` 的 `timeline.jsonl` 記錄每次程序啟停、SIGKILL、SIGTERM、資料庫暫停與恢復；`report.json` 列每案結果；`go-test.jsonl` 保存原始事件。回退以 7dd950b 的 API 直接讀取含 0044～0046 的 schema 並正常服務。

## 本期修正摘要

| 批 | 修正 |
| --- | --- |
| HA02 | HA 開關、`/readyz`、排空延遲、單一遷移負責人 |
| HA04 | PostgreSQL 共用登入限流、信任代理 |
| HA05 | 產物根目錄標記、原子發布、跨副本 probe、缺檔待核對 |
| HA06 | 機器通道 503／409 分類 |
| HA07 | Runner 有限重連、安全期限、暫停閘門、started／complete 確認重送 |
| HA08 | failed 收據可由後續 attempt 重新認領、收據歷程 |
| HA09 | 排隊原因 API、結構化機器紀錄、部署文件 |

## 剩餘風險與重驗條件

1. **實機**：由 Infrastructure 提供兩台 Linux Runner、mTLS TCP 直通入口、共享 POSIX 目錄、時間同步後，以同一整合版重跑 `ha.py --strict` 並補跑 PL 未驗清單中的 GitLab、Docker 與共享掛載項目（[PL 未驗清單](PL-integration.md)）。
2. 資料庫暫停時 API 請求等待到用戶端逾時，不會寫入，但不是立即 503。
3. 排隊原因只有 API，前端尚無畫面。
4. 時鐘偏差容許預設 15 秒，部署需確認 NTP 與資料庫主機時差在此範圍內。
