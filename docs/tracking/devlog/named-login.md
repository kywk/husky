# lab-masa 具名登入整合紀錄

2026-11-29 於 lab-masa 部署程式版本 `70a4de7`。入口為 `https://lab-masa.nanshan.com.tw/husky/`，身分來源為 Keycloak 26.0.8 的 `husky-lab` realm。須獲指派 `husky.login` 才能登入；登入成員可管理所有工作區、repo 與任務卡。2026-11-29 本次驗收使用兩個 Keycloak 本機帳號。企業 LDAP／AD、OIDC／SAML 實機驗收依 [ID6 交接](../handoff/ID6.md) 接續。

| Wave | 整合內容 | 證據 |
| --- | --- | --- |
| 1 | ID1 資料綁定、session 與維運 CLI，ID2 身分來源佈建 | 在隔離 PostgreSQL 核對併發首次登入、改名、撤銷、停用與升級。在隔離 Keycloak 驗證兩人授權碼換 token、准入角色、撤角色及停用。實際 lab 建立專用 realm 與 client，通過 discovery 及 TLS 核對。[ID2 紀錄](../handoff/ID2.md) |
| 2 | ID3 瀏覽器 OIDC 與 ID4 全域授權 | 真實 PostgreSQL 配合測試 issuer 驗證登入、回呼、工作階段與 CSRF。兩位具名成員在隔離資料管理看板、移卡、核准、發版並保留不同署名。子路徑瀏覽器測試 3 項通過。[ID3 紀錄](../handoff/ID3.md) · [ID4 紀錄](../handoff/ID4.md) |
| 3 | ID5 實機切換與實際 Chrome 驗收，ID6 企業來源驗收程序 | 完整 Go 測試使用隔離 PostgreSQL 與 GitLab，226 個測試及子測試通過。前端 Playwright 22 項通過。實機證據如下。 |

## 實際操作與觀察結果

- **AUTH-01、02**。Chrome 以入口憑證 SPKI 核對連線。兩位測試成員經實際 Keycloak 登入，其中一人直接開啟另一人的樣板頁，登入返回原路徑，重新整理後保有同一使用者 ID。
- **AUTH-03、04**。批次 `id5-qa-b33d61da-afb9-40a3-9f0c-1d39f8452894` 建立兩個測試工作區，兩人互相編輯對方樣板，版本紀錄可辨識個別操作者。缺少 CSRF 回 403、跨區錯配回 404、過期版本回 409。repo 與發版操作使用隔離測試資料驗證。
- **AUTH-05**。匿名、切換前的開發 Token、登出前的 Cookie 均無法存取人員 API。實機核對新工作階段為 15 分鐘絕對效期，在 API 容器執行 `husky-session revoke <測試成員 UUID>` 後，原 Cookie 下一次讀取工作區即回 401。人員 Cookie 呼叫 webhook 或 Runner 驗證端點都回 401。
- **冷啟動**。首次切換曾在 OIDC callback 收到 503；同版穩定後完整驗收通過。部署腳本已將 API、Web 改為先建立容器、接妥所有網路，再啟動程序；重建後首次登入與撤銷測試通過。最終 release 為 `/nfs/src/husky/releases/20261129T061320Z-70a4de7`。
- **維運**。切換前以 pg_dump 建立 app_husky 備份並以 pg_restore 列出內容。首次切換前的備份位於 `/nfs/var/husky/backups/login.dg6ShFd7/`，保有先前 release 路徑與設定。檢查 Husky API、worker、Web 與既有 Whippet、Corgi、身分代理及 Recruitment Keycloak 路由皆可用。備份驗證未涵蓋實際資料庫還原。

登入與執行驗收指令見[操作指南](../../guides/user-guide.md#lab-具名登入驗收)。部署帳密與個人 Cookie 保留於私有環境。
