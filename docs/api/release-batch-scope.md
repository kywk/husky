# 部署線與發版批次交接

[English](../en/api/release-batch-scope.md) | 繁體中文

同一看板內的批次沿用 board_lists 的 release 列表 UUID 與 release key。新建自訂線的批次時綁定 lineId、作為驗收來源的 deploy stageId，以及要執行核准、快轉與封存的 releaseStageId。舊版批次固定對應預設線的 uat、release；不得被第二條線以相同 UUID 接管。

| 模組 | 責任 |
| --- | --- |
| DL1 設定與指派 | 接受與目的地線別、驗收階段相符的 releaseListId，寫入指派與重算意圖。防止跨看板、跨階段套用批次。批次呈現線與階段識別。 |
| DL3 執行 | 生成 run 時保存精確的批次 UUID、release key、line/stage/target 及 config revision。相同線的不同批次分別組版，驗收依成功部署證據辨識候選。 |
| DL4 發版 | 建立批次綁定，核准時核對驗收目標的現行版本及相符卡片、候選 SHA、產物與批次。正式發版沿用單一發版 worker、main 快轉及封存流程。 |
| DL2 前端 | 在自訂線提供選擇驗收批次、新建批次及存取發版頁的操作；預設線仍可使用原入口。 |

設定與執行契約分別見 deployment-lines.md 與 deployment-line-runtime.md。實體權重若有值可讀取部署證據的 routing。產品僅呈現可信任 CI 從控制器讀回、已核對候選與目標的部署當時資料。

建立批次沿用 `POST /api/v1/boards/{id}/releases`，自訂線傳入 `{releaseKey,lineId,stageId,releaseStageId,expectedRevision}` 並回傳 Board。設定修訂檢查使用部署線寫入的 revision。沿用舊格式時只傳 `releaseKey`，並使用預設線的 `uat` 與 `release`。目前拓撲缺少任一階段時，建立預設批次回 `400 invalid_release_scope`。DL1 在 0007 建立 `deployment_line_release_batches(board_id,list_id,line_id,stage_id,release_stage_id)` 並解除指派與意圖限定 default/uat 的檢查；DL4 負責上述入口及核准。不相符的批次／線／階段組合須被拒絕。自訂線可在同一驗收階段有一般組版及指定批次，正式核准只採指定批次以 main 及該批已審卡片建立的組版。
