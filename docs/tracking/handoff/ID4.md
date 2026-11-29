# ID4 全域管理與稽核

## ID3 接線

```go
options := server.Options{
    Identity:                 oidcIdentity,
    NamedUsersAreGlobalAdmins: true,
}
```

把這兩個欄位併入 OIDC 工廠建立的選項。`server.New` 要求已配置 `Identity`，且 `DevelopmentAdminEnabled` 為 `false`。身分介面以穩定的 Husky 使用者 ID 填入 `domain.Subject.ID`。全域政策沿用此 ID，卡片異動、樣板、核准、發版及封存使用原有的操作者欄位。

`NamedUsersAreGlobalAdmins` 的預設值為 `false`。開發 Token 由既有選項啟用。限制策略透過 `Options.Authorization` 注入，工作區角色沿用 PostgreSQL 的 membership。全域管理權涵蓋工作區與 repo 可見性、樣板能力欄位、移卡策略和管理操作。各 API 仍用服務端查得的工作區及看板限制查詢範圍。

## 驗證

| 驗收 | 隔離 PostgreSQL 與合成身分的結果 |
| --- | --- |
| AUTH-03、AC-11 | 兩人可建立和管理彼此的 workspace、repo、看板設定及樣板。兩人都可見新的 workspace，`canManageDeploymentTemplates` 為真。同工單摘要僅列指定工作區內的看板。跨工作區套用樣板回 404。 |
| AUTH-04、AC-03 | 兩人在同一看板移卡，各自的 ID 存入 `card_moves`，部署線指派及樣板歷史也保存操作者。過期移卡回 409，跨工作區的目的列表回 404。 |
| AUTH-04、AC-09 | 兩人互為核准者及發版者，核准回應、發版工作及封存各自保存對應身分。候選產物、main 基底及正式目標的業務檢查通過回歸測試。 |
| AUTH-05、AC-12 | 全域具名模式拒絕開發 Token。Runner 驗證仍要求 Runner 專用 Token。原有開發模式、限制替身的 repo 過濾及管理能力欄位皆通過回歸測試。 |

身分改名、同信箱不同來源與工作階段撤銷由 ID1／ID3 驗證。實際登入及 lab 走查由 ID3／ID5 整合驗收。
