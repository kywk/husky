# LDAP／企業 SSO 設定範本

> 2026-12-22 歸檔。僅供重現 ID 期 Keycloak 佈建與來源准入。現行部署請用 [LDAP 指南](../../guides/user-guide.md#部署企業-ldap-具名登入)與[工作階段契約](../../api/session.md)。下列腳本以原專案根目錄為基準。

首次佈建只開放兩名本機測試帳號。接入企業來源前，請取得測試服務端點、簽發 CA、獲准與未獲准測試身分，以及停權與中斷測試窗口。准入以 `husky.login` 逐人授予，預設角色與群組不授予此角色。以目錄的穩定 ID、OIDC `sub` 或 SAML 的穩定 NameID／屬性核對本人。各來源使用各自的 Keycloak 使用者，同名或同 Email 需先排除衝突。

## LDAP／AD 唯讀 federation

在 `husky` 的 **User federation → Add LDAP providers** 依下表設定。先用企業測試目錄核對連線、來源使用者及憑證，完成後啟用 provider。

| 欄位 | 範本值 |
| --- | --- |
| Console display name、Vendor | 企業測試名稱、實際 LDAP 或 Active Directory 類型 |
| Connection URL、Enable StartTLS | `ldaps://<directory-fqdn>:636` 搭配 Off，或 `ldap://<directory-fqdn>:389` 搭配 On |
| Edit mode、Sync registrations | `READ_ONLY`、Off |
| Bind DN、Bind credential | 限定測試 OU／目錄的唯讀服務帳號與平台機密 |
| Users DN、Username LDAP attribute、UUID LDAP attribute | 核定範圍與實際目錄欄位，例如 AD 的 `sAMAccountName`、`objectGUID` |
| User LDAP filter | 核定範圍的過濾條件。使用 `memberOf` 時先確認目錄的直接與巢狀群組語意 |
| Import users、Use Truststore SPI | On、`Always` |
| Connection pooling、Cache policy | StartTLS 測試採 Off。停權測量期間使用 `NO_CACHE`，正式策略依企業同步與停權期限核定 |

企業 CA 以唯讀方式掛載到 Keycloak，再由 `KC_TRUSTSTORE_PATHS` 納入出站信任。使用和憑證 SAN 相符的 FQDN，分別測試 **Test connection** 及 **Test authentication**。設定後核對來源使用者，再針對核准身分指派 client role；確認未獲准的有效目錄帳號仍然無法登入 Husky。停用來源時先撤角色、清工作階段，再停用 federation；保留既有身分綁定供查核。使用全新工作階段確認該目錄入口已失效。[Keycloak 26.0.8 LDAP 指南](https://www.keycloak.org/docs/26.0.8/server_admin/index.html#_ldap)

## 企業 OIDC／SAML broker

在 **Identity providers** 建立停用的 provider 並填入下表設定。設定正確後才開放不同的測試身分。每個上游 client 或 SAML app 自己也限制核准的成員。

| 欄位 | 範本值 |
| --- | --- |
| Alias | `corp-oidc` 或 `corp-saml`，作為固定連結識別碼 |
| First login flow | `husky-broker-linked-only`，首次出現的未連結身分會被拒絕 |
| Post login flow | `husky-broker-admission`，每次 broker 回來重新檢查 `husky.login` |
| Trust email、Store tokens | Off、Off |
| OIDC | 指定企業 HTTPS issuer，匯入核對過的 discovery。使用上游核發的 client ID 與 secret，啟用 Validate Signatures 與 Use JWKS URL。以 Keycloak 顯示的 `<issuer>/broker/<alias>/endpoint` 登記精確回呼。 |
| SAML | 匯入核對過 entity ID、登入端點與簽章信任的 metadata，打開 Validate Signatures 與 Want Assertions Signed。使用穩定 NameID／Principal Attribute。向上游登記 `<issuer>/broker/<alias>/endpoint` 所對應的 ACS，從 `<issuer>/broker/<alias>/endpoint/descriptor` 取得 SP metadata。 |

先在 Keycloak 準備經核實且無本機密碼的使用者，依上游穩定識別碼建立聯合身分連結。可使用 Admin REST `POST /admin/realms/husky/users/{id}/federated-identity/{alias}`，帶 `identityProvider`、`userId`（上游穩定 ID）與 `userName`。逐人指派 `husky.login` 後啟用 provider。測試已連結有角色、已連結無角色、未連結三種帳號。停用時關閉該 provider，再清除該來源的 Keycloak 和 Husky 工作階段，並撤除對應准入角色。保留聯合身分連結供稽核。[Keycloak 26.0.8 身分 broker 指南](https://www.keycloak.org/docs/26.0.8/server_admin/index.html#_identity_broker)

直接使用企業 OIDC 時沿用 `oidc.env.example` 的 public base URL、issuer、confidential client、CA 與精確回呼／登出契約。企業 IdP 須限制可登入此 client 的人員。沿用 lab 的角色檢查時，ID token 必須在 `husky_roles` 提供 `login`；若企業 IdP 已在應用程式層強制准入，可移除 `HUSKY_OIDC_REQUIRED_ROLE` 並設定 `HUSKY_OIDC_ALLOW_ANY_USER=true`；兩者皆未設定時 API 啟動失敗。使用獲准和未獲准帳號實測後切換。

## 停權與來源故障驗收

1. 記錄停權時間、Keycloak realm 使用者 ID 與 Husky 主體。企業來源先停用來源身分或撤銷應用程式指派。接著在 Keycloak 移除 `husky.login`、停用該帳號並清除使用者的 sessions。以無 cookie 瀏覽器及原本已登入的瀏覽器重試授權碼流程。兩者都應遭拒。
2. 以 Husky 的使用者工作階段撤銷流程清除該主體的所有 session，下一個管理 API 請求應回 `401`。只等自然逾時時，lab 範本採 `HUSKY_SESSION_TTL=15m` 絕對效期。Keycloak 設定 SSO idle 15 分鐘、最長 30 分鐘、授權碼 60 秒。從來源停權起計算上限時，將來源同步或人工處置時間、Keycloak 端不再簽發的時間、已在途的授權碼回呼及 Husky 最大效期一併納入。企業上游的既有 SSO cookie 可能續發登入，必須實測該來源的撤銷傳播與重新驗證，才能核定停權期限。
3. 在隔離環境停用或中斷測試 provider，分別以無 cookie、既有 Keycloak cookie 與既有 Husky session 操作。新驗證遇到目錄、IdP、憑證或 discovery 錯誤時應失敗，並確認同名本機帳號和開發 Token 無法接替。既有工作階段依第 2 步的撤銷與效期規則驗證。恢復來源後核對核准身分可以登入。
4. 記錄開始與結束時間、最後一次成功、第一次拒絕、瀏覽器與 API 觀察，以及來源是否已恢復。企業測試仍需 LDAP／IdP 管理窗口及可在隔離環境安全關閉的測試端點。
