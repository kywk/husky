# 具名登入整合紀錄

以隔離 PostgreSQL 及 GitLab 執行 226 個 Go 測試及子測試，前端 Playwright 22 項通過。[操作指南](../../guides/user-guide.md#lab-具名登入驗收)

- 兩位測試成員透過 Keycloak 登入，從深層連結返回原頁後仍保有相同使用者 ID。
- 在兩個工作區交叉編輯樣板，版本歷史保有不同的操作人。缺少 CSRF、工作區錯配與過期版本分別回 403、404、409。
- 匿名、舊開發 Token 及撤銷後的工作階段無法存取人員 API；人員 Cookie 呼叫 webhook 與 Runner 驗證端點均回 401。
- 企業 LDAP／AD 與 OIDC／SAML 身分來源驗收另依 [ID6 交接](../handoff/ID6.md) 接續。
