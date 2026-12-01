# FR5 封存查詢 API

FR5 已在 `work/fr5` 交付。分頁使用發布時間與封存 ID 的既有索引，回傳摘要與可供同一看板續頁的游標。單筆查詢回傳當時保存的 JSON 快照。三種封存查詢使用同一套看板授權，既有客戶端可繼續呼叫完整清單。[封存 API](../../api/releases.md#封存分頁)

## 驗收

以獨立 PostgreSQL 17 容器和測試專用 schema 執行，另以本機 Git repo 與 CI 替身驗證發版回歸。

| 驗收 | 操作與預期 | 實際結果 |
| --- | --- | --- |
| RR-06 API | 查 51 筆封存，讓同時發布的資料跨頁。翻頁之間插入較新的封存，預期舊資料依原排序回傳且無重漏。另查空清單、頁大小上下限、無效與跨看板游標。 | 依序取得 25、25、1 筆，合併後與插入前的完整清單一致。末頁省略游標，空清單回傳 `items: []`，錯誤參數回傳 400。首批 25 筆摘要為 4,150 bytes，51 筆完整快照為 76,380 bytes。`TestPostgresArchiveReads` 通過。 |
| RR-06 API、AC-10 | 直接開啟第三頁的舊快照，預期保留選填欄位的有無、原工單順序與 SHA。另以本機 Git 刪除工單分支並改寫固定分支後查既有完整清單。 | 單筆明細與完整清單的同一筆 JSON 相符，原工單順序及 SHA 可查。刪除及改寫後，既有清單和工單摘要仍可追溯發版。`TestPostgresArchiveReads`、`TestPublishRecoversAfterMainFastForward`、`TestPublishConfiguredBatchUsesExactApprovalAndKeepsOtherAssignments` 通過。 |
| AC-12 | 以未登入、repo 不可讀、異工作區及錯配看板的請求查封存，預期阻止讀取。 | 未登入回傳 401，越界、錯配或查無快照回傳 404。`TestArchiveReadsRequireIdentity`、`TestPostgresArchiveReads`、`TestPostgresBoardReadIsolation` 通過。 |

## 待驗項目

FR6 接續驗收封存頁初載、切頁、展開快照與工單深連結，並更新操作指南。Lab 的 PostgreSQL 16 與真實 GitLab 屬本次未驗環境。
