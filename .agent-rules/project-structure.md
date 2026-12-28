# 修改入口

| 工作 | 從這裡開始 |
| --- | --- |
| API、worker、Runner 與工具 | [啟動點](../cmd/) → [模組責任](../docs/architecture/refactoring.md) → [實作](../internal/) |
| 資料結構 | [migration](../internal/store/migrations/)、[歷史收合](../docs/architecture/recovery-and-reads.md#部署歷史的收合) |
| 畫面、路由、契約 | [React 路由](../web/src/App.tsx)、[API client](../web/src/api.ts)、[契約樣本](../web/tests/contracts/) |
| 驗證 | [單元測試](../web/unit/)、[瀏覽器測試](../web/tests/)、[CI](../scripts/ci/)、[整合驗收](../scripts/qa/README.md) |
| 部署 | [正式安裝](../deploy/README.md)、[隔離 GitLab 與 Runner](../lab/README.md) |
