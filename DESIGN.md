---
design-version: 1.8.0
navigation-pattern: sidebar
---

# Husky 部署工作台

> **共用設計以 [DogStack](https://github.com/kywk/DogStack) 為準。** 任何介面、版型或樣式工作開始前，必須先讀 DogStack 的 [DESIGN.md](https://github.com/kywk/DogStack/blob/main/DESIGN.md)（本機位於 `~/workspace/DogStack`）。嚴格共用層與本檔衝突時，以 DogStack 為準。本專案的 `web/src/dogstack.css` 與 `web/public/theme.js` 由 DogStack 同步，禁止直接修改；共用元件的異動先改 DogStack，再同步回來。主色由本專案的 `--color-brand-*` 覆寫。

Husky 是自架 GitLab 團隊的部署與發佈管理工作台。以工作區為界，從環境現況查到跨服務主單、分支、組版與部署證據。

## 共用視覺與版本聯動

頁首、分頁、切換鈕、工具列、面板、詳情、狀態、空狀態、看板與下拉選單採用 DogStack 的 `ds-` 元件，規格不在本檔重述。下表是 Husky 覆寫的主色與產品外殼，定義於 [styles.css](web/src/styles.css)。狀態色另配文字，避免把品牌色解讀成已部署。

| 用途 | CSS 變數與值 |
| --- | --- |
| 品牌 | `--color-brand-primary` #326894、`--color-brand-hover` #245276、`--color-brand-subtle` #eff3f6 |
| 畫布 | `--color-surface` #fff、`--color-background` #f5f7fa、`--color-border` #dfe5ec |
| 文字 | `--color-text-primary` #1c293b、`--color-text-secondary` #58677a |
| 狀態（文字／底色） | 成功 #146447／#dcf3e8、警示 #794815／#fff0d6、錯誤 #922c42／#fce7ec，進行中用品牌深色／淡色 |
| 外殼 | `--sidebar-width` 248px、`--sidebar-collapsed-width` 68px、`--header-height` 64px |
| 動態與焦點 | `--ease-out` cubic-bezier(.16, 1, .3, 1)，焦點用品牌色，深色側欄用 `--sidebar-focus` #8cc9ff |

跨全產品變更涵蓋共用色票、字級、間距、回饋與無障礙，須逐產品核對。側欄與抽屜互動變更同步檢查 Whippet、Husky、Corgi、Charlotte、Collie。部署矩陣、發佈線與看板僅在 Husky 調整，特例在對應章節註明操作理由。重大不相容變動升主版，向下相容新增升次版，修正升修訂版。每次同步更新版本、受影響的規範、介面與回歸案例。

### 深色主題

預設跟隨系統，也可在「更多功能」選「系統、淺色、深色」。登入頁由右上角「顯示設定」切換。選單與切換方式依 DogStack 的「主題與語言選單」，內容集中在 [DisplayPrefs.tsx](web/src/DisplayPrefs.tsx)。

- 色彩一律寫成 `light-dark(淺色, 深色)`，底色、文字、邊框的深色值引用 `--ds-dark-*`，狀態色引用 `--ds-success`、`--ds-warning`、`--ds-danger`。品牌色為 #86b9e3，主色實心按鈕用深色文字。
- 側欄固定 #0e1a25，比面板暗，右側以細線分隔。輸入框邊框用 `--field`，深色時對比至少 3:1。
- 登入頁左側的插畫區在兩種主題都用固定淺底 `--ds-art-ground`（#eff3f6），插畫不調色，產品名稱固定用 #17324d。README 的 `docs/assets/brand/hero.png` 由同一張插畫產生。
- 元件類型色、環境圓點、服務標記與儲存用量圖各有深色值，色相與淺色相同。程式碼區在兩種主題都是深底。
- 官網維持淺色，內嵌展示以 `?theme=light` 固定。`lab/` 原型只有淺色。
- `theme.js` 檔名不含雜湊，API 以 `Cache-Control: no-cache` 提供，升級後立即換版。

### 中英文介面

介面提供繁體中文與英文，預設繁體中文，在主題列下方切換，規則與共用譯法依 DogStack 的 DESIGN.md，語言包架構依其 [ARCHITECTURE.md](https://github.com/kywk/DogStack/blob/main/ARCHITECTURE.md)。

- 文字放在語言包 [web/locales](web/locales)，每種語言一個資料夾，依功能分成多個 JSON，只放純資料。新增語言只需加資料夾並登記在 `manifest.json`，不改程式。中文隨主程式載入，其他語言選用時才下載；下載失敗時顯示提示與「重試」，畫面保留原本的語言。
- 元件在渲染時讀取文字，不存進常數或 state；必須存進 state 的訊息用 `live`，錯誤用 `localError`。
- `memo` 元件、依賴文字的 effect 與 `useMemo` 要自行呼叫 `useLocale`。
- 環境、分支、release、代號、階段與發佈線名稱、外掛 manifest 內容照原文。新看板與樣板的預設名稱（預設、正式發版、追蹤）會送往後端，兩種語言都保留中文。
- 後端固定句附代碼與參數，中文顯示原句，其他語言以 `server.json` 翻譯。沒有代碼的舊資料、外部系統回傳的內容與使用者填寫的原因顯示原文。
- 使用者文件的英文版沿用語言包的介面名稱與下表譯法。改介面名稱時一併更新[操作指南](docs/guides/user-guide.md)中英兩份。
- 英文導覽名稱可比頁標題短，例如分頁 Builds 對應 Build history，讓 1440px 寬度容得下全部分頁。

| 中文 | English | 中文 | English |
| --- | --- | --- | --- |
| 服務看板 | Service board | 工單、主單 | Ticket |
| 發佈線、部署線 | Release line | 階段 | Stage |
| 部署目標 | Deployment target | 組版 | Build |
| 候選／產物 | Candidate／Artifact | 批次 | Release batch |
| 指派 | Assignment | 待核對 | Unverified |
| 驗收／核准 | Acceptance／Approval | 正式發版 | Production release |
| 發版封存 | Release archive | 退版 | Rollback |
| 凍結期 | Release freeze | 雙人規則 | Two-person rule |
| 續作／放棄 | Resume／Abandon | 孤兒卡 | Orphan card |
| 接入 | Connect | 樣板、範本 | Template |
| 後續流程 | Follow-up flow | 外掛元件 | Plugin component |
| 隔離試跑 | Isolated test run | 排空 | Drain |

保留的產品差異：

| 項目 | 理由 |
| --- | --- |
| 首頁與跨服務矩陣 | 固定列標、雙向捲動與跳欄焦點是核對部署證據的主要操作，共用表格沒有對應元件。 |
| 後續流程編輯器的點狀畫布與元件類型色 | 使用者以位置與類型辨識流程節點。 |
| 整列可展開的 `.sheet` 清單與 `.surface` 面板 | 列與標題列需貼齊面板邊緣，`ds-panel` 有內距。 |
| 「前往欄位」與「更多功能」清單 | 內含數量、分組與導覽連結，無法用原生下拉選單。外觀比照共用下拉選單。 |
| 登入版型 | 產品插畫與 48 px 登入控制項屬品牌入口。 |
| 後續流程、驗收批次與欄目標設定 | 只有 Husky 的看板欄需要，放在共用欄首之下。 |

[互動原型](lab/ui-options/index.html)供比對版面與操作。正式畫面依工作區配置、權限與部署證據呈現，示範欄位與資料不固定。[產品背景](PRODUCT.md) 定義工單、服務、工作區與部署目標；資料狀態與操作限制以[產品規格](docs/requirements/spec.md)為準。

## 工作區與進入點

- 左上角 Husky 圖示與標題共用一個操作入口，點選回到目前工作區首頁。側欄依序呈現「工作區首頁」、「跨服務開發進度」與服務看板清單。
- 左下角「更多功能」向上展開（收合時向右上），依工作區、管理、個人（主題、語言、身分與登出）分組，列出登入者可進入的所有工作區，逐列顯示名稱，目前項目有勾選。工作區 GitLab、發佈線設定與登出也從這裡進入。切換後回到該區首頁，重新確認記住的工作區仍可存取。
- 頂列顯示目前工作區與頁名，服務頁改用實際看板名稱與 repo 路徑。發佈線設定可切換正在設定的服務。
- 登入頁使用[看板與部署流程插畫](web/src/brand/login-art.webp)，[主品牌圖](web/src/brand/logo.webp)只用於官網，首頁採一般頁首，導覽與 [favicon](web/src/brand/favicon.svg) 共用[核准版圖示](web/src/brand/mark.svg)（#326894），應用內深色側欄直接呈現 SVG，不加白底或外框；專案官網頂列因採用 `--color-brand-primary`（#326894）滿版底色，為維持圖示邊界對比，採 `box-shadow: 0 0 0 1.5px rgb(255 255 255 / 70%); border-radius: 10px` 細線描邊例外（仍維持不加白底）。正式登入頁提供企業 LDAP 帳號與密碼表單，驗證成功後直接返回原頁。

桌機登入左側 55% 淡品牌底，插畫完整置中，下列 Husky 與「部署與發佈管理」。右側白底表單最寬 400 px，欄位與按鈕高 48 px。800 px 以下改上下排列，低高度優先保留表單與錯誤訊息。錯誤後清除密碼並移回焦點。

### 產品側欄共用規則 / Product sidebar

- 桌面頂列高 64px。收合鈕位於主內容頂列首位，距側欄右緣 20px，垂直置中。36×36px 按鈕，1px 分隔色框、8px 圓角、表面底色。沿用 Pointer 雙態圖示，展開時顯示向左的 panel-close「收合側欄」，收合時顯示向右的 panel-open「展開側欄」。SVG 22×22px、viewBox 0 0 24 24、無填色、currentColor 1.8 圓端圓角。切換時更新可讀名稱與 aria-expanded，保留焦點框。
- 展開寬 248px，收合寬 68px。保留品牌、主要導覽與底部功能的圖示、目前位置、鍵盤操作及可讀名稱，滑鼠或鍵盤聚焦時顯示提示。手機保留抽屜。
- 產品側欄品牌圖展開、收合與手機均固定 38×38px（flex: none），用品牌底色與側欄區隔，無常駐邊框、白底外框或外圈陰影。保留鍵盤焦點環。
- 展開時底部功能選單彈層左右各內縮 14px（248px 側欄內為 220px），對齊觸發鈕，長內容可捲動。收合時在圖示旁開啟可讀寬度選單，限制在視窗內。支援 Escape 與外部點擊關閉。

正式版與獨立 Demo 共用上述規格。兩者依權限顯示入口，收合後按「服務看板」選服務，從「更多功能」切換工作區與登出。Demo 偏好另存於 `husky.demo.sidebar`。兩版在 960px 以下使用模態抽屜。官網嵌入預覽隱藏側欄、收合鈕與服務分頁，官網頂列 34px 品牌圖沿用描邊例外。

## 兩張矩陣

| 畫面 | 列與欄 | 儲存格與下一步 |
| --- | --- | --- |
| 環境部署總覽 | 每列一個 repo／服務，每欄一個環境。LOCAL 列出已知尚未部署的工單，其餘欄位依可用目標顯示。 | 左上顯示版本，已核對成功用綠點。右上僅用數字顯示完整工單數，同一主單在單格內計一次。單格至多列五個單號，第六個起用可操作的 `...`。點單號開工單，點版本或展開鈕看該服務與環境的完整清單。 |
| 跨服務開發進度 | 每列一張主工單，顯示主單號與標題，每欄一個環境。 | 在可比較的部署線上，以服務名稱標記該服務目前達到的最高環境。平行部署槽分別標示實體目標，點服務可追到對應工單分支。只保留「只看進度不同」篩選，例如 CMS 在 SIT，Staff 與 CRM 在 DEV。 |

首頁維持一般頁首、服務與主單統計、版本矩陣，以及表格下方的「需要協作」。首頁與跨服務開發進度頁頂部均提供全域工單搜尋欄，可依主單號快速跳轉至工單頁；首頁重載時保留既有矩陣內容並以非侵入式狀態提示更新，避免版面閃爍。警示列顯示合併衝突、單號、標題及可得的服務、階段與負責人，直接開啟衝突卡片。空集合、查詢失敗、部署中、結果待核對與同步中皆須有各自的文案。以來源的確認狀態決定能否顯示成功綠點。多條線或自訂目標的排序與映射由[整合契約](docs/api/control-center.md)定義，原型中的五欄是示範資料。

### 矩陣重製基準

- 首頁依序顯示「環境部署總覽」頁首、「各環境現行版本」與搜尋及重載、統計與資料時間、矩陣、「需要協作」。跨服務頁將搜尋放在頁首，統計列放時間、篩選與重載，續頁控制置於表格下方。快照超過 5 分鐘時提示重載，保留資料時間。
- 表格有可讀名稱、欄標與列標。捲動區最高為 `max(18rem, 70dvh)`，表頭與第一欄固定，交叉處疊在最上層。首頁／跨服務列標寬 10.75／13rem，環境欄最小 9.375rem。760px 以下列標改為 7／8.25rem，LOCAL 欄 6.25rem。只在水平溢位時顯示「前往環境」，跳欄後焦點移到欄標，避免固定列標遮蔽。焦點在捲動區本身時以左右鍵平移，保持子控制項原有鍵盤操作。
- 「本機開發」開服務看板，LOCAL 的單號仍開工單，展開鈕仍開清單。未配置、尚無部署、待核對分別顯示文字。未知總數顯示「—」，已核對為空顯示 0。現行版本依序用標籤、SHA 前 12 碼、產物 ID。最近成功與最近失敗可另列，均可追到組版紀錄。
- 跨服務標記依工作區服務順序輪替三色，同一服務在篩選與續頁後維持相同底色。顏色僅協助辨別服務。單分支直接開啟，多分支顯示數量並展開連結。沒有現行位置的分支在列標下依「待核對」與「歷史分支」列出。
- 用[固定測資](docs/api/control-center-cc01.json)在 390px 寬度開啟減少動態偏好，兩張表各按 → 方向鍵、跳到 `staging/canary`、再回 LOCAL。每次都應看到選定標頭與列標，回到 LOCAL 後水平偏移為零。

## 服務看板與卡片

| 圖示分頁 | 主要操作 |
| --- | --- |
| 看板 | 選擇發佈線，依階段或批次排列卡片，支援「只看有工單」、「前往欄位」以及依單號／分支／異常狀態（合併衝突、分支已刪除）篩選。卡片顯示主單號、主單標題（若有）、分支、SHA 與直覺操作鈕。欄首含名稱、工單數與設定入口。 |
| 環境部署 | 依目標篩選並展開版本、run、SHA、部署時間與完整工單，可由部署紀錄進入同一目標設定。 |
| 組版紀錄 | 保留既有執行狀態、紀錄查詢與明細，提供查明阻塞步驟、核對及重試的路徑。 |
| 發版封存 | 依正式發版紀錄追溯版本、工單及原始服務，保留既有驗收批次、核准與發版入口。部署啟用退版時，本頁與「環境部署」提供「退版」入口，退版頁列出現行版本、可退版版本與退版紀錄；保留期間各服務分頁上方以警示色顯示「正式環境落後 main」。 |
| 操作紀錄 | 以表格由新到舊列出時間、操作者、動作、內容與原因，分頁方式同發版封存。涵蓋核准、發版、續作與放棄正式部署、批次優先權、治理政策、凍結期、GitLab 連線異動。 |
| 接入設定 | 同一頁分四組，不再加一排分頁。「分支與排程」管理基底分支、分支比對規則、單號擷取、巡檢與收集時間，並可回溯重算單號；「GitLab 連線」查閱入站 Webhook；「部署環境」查閱環境映射並送出核對；「發版治理」設定雙人規則，部署層強制時開關停用並說明原因，發版頁同步提示。同組列出本看板與整個工作區的凍結期，可建立與填原因取消；凍結中發版頁顯示解除時間與原因；Hotfix 批次的發版確認另要求覆寫理由。發版頁標題旁可標示或取消 Hotfix，看板欄位、部署佇列與批次清單以警示色「Hotfix」標籤呈現。 |

看板欄、卡片與間距沿用 `ds-board`。欄色依用途固定：LOCAL 灰、DEV 藍、SIT 琥珀、UAT 與正式發版綠。47rem 以下上下排列，搜尋欄占滿一列，預設勾選「只看有工單」，寬版預設不勾選。兩種版面各自保留選擇。「前往欄位」仍列出空欄，選到空欄時解除隱藏。搜尋無結果要顯示清除篩選提示，保留輸入內容。卡片和欄首的觸控按鈕至少 44 × 44px。參考[看板樣式](web/src/board-workspace.css)與[窄版操作測試](web/tests/board.spec.ts)。

拖曳時提示欄內排序及跨欄目的地，邊界可捲動。放下時立即在目的位置預覽並提交既有移卡命令，儲存完成前以虛線框標示且不可再移動；舊修訂與命令失敗時讓使用者看見原因並重新取得看板。鍵盤與觸控可透過卡片操作入口完成移動。雙擊卡片、鍵盤開啟、點擊詳情或由跨服務／工單頁連結進入，均開啟同一個卡片詳情對話框。詳情分成「概要」、「合併請求」、「討論串」三個分頁，三頁資料在開啟時一起讀取，切換分頁保留未送出的留言。實際衝突放在「概要」，從警示連結進入時可立即看見。詳情內顯示服務／repo、主單號、可編輯的主單標題與備註、外部議題連結（若工作區已設定連結範本）、分支、可直連操作的規劃位置（移動卡片／同時發佈）、已部署環境，以及實際衝突、以該分支為目標的 GitLab MR 與可編輯／刪除本人留言的討論串。針對「分支已刪除」的孤兒卡，詳情內提供「封存孤兒卡」，必填原因並保留稽核。分別處理沒有 MR、外部資料讀取失敗及留言送出失敗。

## 發佈線與環境設定

發佈線表單在同一頁分成「部署流程」、「實體目標」兩段，標題列連到「工作區樣板」，儲存列固定在底部。Pipeline 節點第一行顯示階段名稱，第二行顯示「目標 · 名稱」、「僅追蹤工單」或「未綁定部署目標」。點選節點後編輯名稱、用途、目標與組版來源，草稿的名稱與綁定立即反映在圖上。「＋ 新增階段」位於流程末端；「刪除階段」位於所選階段設定標題列右側，無法刪除時顯示實際原因。使用者可捨棄草稿或儲存，儲存衝突時保留辨識差異與重載的資訊。[發佈線配置契約](docs/api/deployment-lines.md)

欄位設定按鈕與實體目標頁共用同一份目標配置。LOCAL 顯示分支追蹤資訊。部署目標對話框分成三個具圖示的分頁：

- **環境與 CI/CD** 顯示環境名稱、GitLab 環境、成功部署分支、觸發時機、部署 Job 及要回傳的檔案。正式發版沿用既有核准條件。
- **產物下載** 以目標、run、版本與 SHA 定位 CI 回傳的檔案。只對實際可取得的檔案顯示下載操作。CI 完成與上傳完成是可分辨的狀態。
- **外部 Webhook** 可新增、編輯、移除多組端點。每組各自設定 URL 與事件條件，例如合併失敗、部署失敗、部署成功。GitLab 入站通知仍歸工作區與服務接入設定。

## 視覺、尺寸與操作回饋

- 深色導覽以 34% 品牌色混合 #091629。琥珀警示、深紅錯誤搭配文字，導覽用 Lucide 20／22 px 線性圖示與可讀名稱。
- 字體、字級、間距與控制項高度依 DogStack，無外部字體請求。導覽字級 15、分組 12 px。觸控裝置的輸入字級為 16 px，避免 iOS 自動放大。表格水平分隔、固定列標，版本、SHA 與單號用等寬字，長名稱保留完整提示。矩陣列高依證據與工單數增加，避免截斷多個部署目標。
- 發佈線設定在桌面採兩欄表單，同列控制項下緣對齊，整頁共用左右內距。Pipeline 節點因包含名稱與目標，採等高雙行配置。窄螢幕表單改為單欄，保留操作順序。
- 主內容頂列最左側切換側欄，180 ms 過渡。1280 px 起預設展開，961–1279 px 預設收合，手動選擇記在 husky.sidebar。960 px 以下改模態抽屜，保留回到頂端。Esc 或點外關閉，鍵盤焦點回觸發鈕。服務分頁、看板與矩陣各自捲動，保留目前服務與欄位跳轉。
- 卡片用於可移動的工單，其餘清單以表格或可展開紀錄呈現。操作成功、錯誤、重試與停用原因靠近操作處。儲存中與短成功通知浮在右上，純文字成功提示由單一可見的 `role="status"` 區域呈現，約三秒收起。含核准證據或後續連結的回覆保留在原處供查閱；衝突與錯誤留在原處。原生對話框支援點擊背景遮罩、關閉鈕與 Esc 關閉，並維持可見鍵盤焦點、回到觸發元件與 `@media (prefers-reduced-motion: reduce)` 減少動態偏好。凍結期日期時間欄位須明確標示輸入時區；Webhook 端點路徑提供一鍵複製；游標分頁提供上一頁與下一頁導覽。

## 可存取名稱與標題

- 按鈕與連結的可存取名稱包含看得到的文字，讓語音操作者唸出畫面文字即可觸發。補充說明接在畫面文字之後，例如畫面為 `UAT` 的按鈕命名為「UAT，查看 QA 的部署目標」。只有圖示時，名稱與滑鼠提示一致。
- 每頁一個 `h1`。服務頁與發佈線設定的 `h1` 在頂列，工作區頁面（含外掛管理與找不到頁面）的 `h1` 在內容區，其下段落由 `h2` 起。對話框標題為該對話框的 `h1`。
- 可捲動的表格以「…表格」命名，不與所在區段同名。

## 資料更新

| 畫面 | 更新方式 |
| --- | --- |
| 看板、部署線、部署目標、組版摘要、工單摘要、發版候選 | 前景每 5 秒輪詢。支援 ETag 的讀取在未變更時沿用畫面資料 |
| 發版、退版與單次組版 | 進行中每 5 秒輪詢，結束後停止 |
| 首頁與跨服務矩陣 | 固定快照，不輪詢。首頁總覽與看板清單平行讀取，不互相等待。使用者重載或重新進入時取得新快照 |
| 組版紀錄清單 | 進入、翻頁或重載時讀取 |
| 設定表單 | 每次進入重新讀取，避免以舊修訂建立草稿 |

離開畫面 5 分鐘內返回時，先顯示上次內容並立即重讀。401、403、404 後停止輪詢。

## 設計驗證取樣

以 WCAG 2.2 AA 為目標，檢查鍵盤順序、可見焦點、文字對比、減少動態、200% 放大及整頁無水平溢位。於 web 執行 `npm run test:unit`、`npm run build` 與 `npm test`。設定 `HUSKY_UI_SCREENS` 至專屬驗收目錄，執行 `npm test -- tests/ui-alignment.spec.ts` 可重取 1920、1440、1280、1024、390 px 等尺寸的合成情境截圖。

以兩個工作區、同名服務、一張跨三個服務的主單、超過五張工單的目標，以及有衝突的服務卡走查。核對切區後的頁面與詳情；對照拖卡前後的部署證據；從首頁版本與警示各追到正確服務；驗證刪除草稿階段後實體目標仍可查詢。桌面與窄螢幕均檢查導覽、手機設定選單、對話框、發佈線表單對齊及矩陣捲動。正式驗收資料與執行證據依[實作計畫](docs/tracking/implementation-plan.md)交付。

## PL｜服務看板的後續流程

[桌面原型](lab/ui-options/index.html)是 PL 操作依據。[驗收條件](docs/requirements/plugin-pipelines.md)與 [API](docs/api/plugin-pipelines.md)決定正式資料及授權。原型重新整理即重設的行為只適用示範。

- 首頁、編輯器、元件庫共用同一側欄、品牌入口和圖示。桌面展開 248 px、收合 68 px。收合後從「服務看板」開啟完整清單，開啟時在選單內捲動至目前看板，保留焦點與滑鼠提示、鍵盤可讀名稱。側欄只列工作區首頁、跨服務進度、服務看板及工作區外掛管理（元件庫、Docker 映像檔、儲存與清理、憑證管理）。Runner 綁定從映像檔管理進入。
- 在 DEV、SIT、UAT 等可部署欄位內直接呈現「後續流程」、啟用數、觸發條件、平行與循序摘要、最近正式結果及草稿提示。點名稱編輯，點結果進入指定執行。LOCAL 不顯示。沒有獨立流程總覽頁。
- 預設沿用上方六個服務分頁。外掛啟用且可讀時，在「發版封存」後加入「執行紀錄」，有設計權限時再於其前加入「流程編輯器」。「組版紀錄」沿用原流程，「執行紀錄」只列該看板外掛。外掛入口不更動實體目標設定的三個分頁。
- 編輯器上方選發佈線及階段，桌面由左至右為元件庫、流程畫布、實例設定。上下組依序，同組水平平行。拖曳、點選與鍵盤均能配置；顯示參數來源、還原、輸入、前組輸出及失敗策略。未儲存變更不影響正式摘要。
- 工作區元件庫顯示版本和有權查看的引用，反查後回原服務與階段。從獨立入口加入前明示目的看板、線和階段。返回首頁、瀏覽器上一頁或切換服務保留同工作階段草稿，以工作區、看板、線、階段分隔，登出清空。失去授權立即移除敏感內容。
- 執行與檢查分欄顯示，缺件、待核對、逾時、過期、已停用及清理保護皆給原因。試跑和手動重跑標明外送範圍。操作異常保留使用者輸入，顯示可採取的下一步。

## 官網設計規範 / Website Design Specification

官網使用下列規格，產品工作台與官網內的預覽沿用上方產品規格。`DESIGN.md` 與 `site/` 維持中英雙語，產品介面維持繁體中文。
These rules cover the marketing site. Product screens, including embedded previews, follow the product rules above.

### 來源與建置 / Source and build

- 來源為 `site/`，由 [pages.sh](scripts/ci/pages.sh) 組裝首頁與 `./demo/`（`web/demo/` 的 Vite 建置）。建置時依內容為本機 CSS 與 JS 加上 `?v=` 雜湊。
- 不載入外部字型、CDN 或第三方腳本。色票與圓角沿用[共用視覺](#共用視覺與版本聯動)的 CSS 變數。
- Build from `site/` with `pages.sh`. Load no external fonts, CDNs or third-party scripts. Reuse the product tokens.

### 共用版心與文字 / Shared frame and type

七站共用同一份 [frame.css](site/frame.css)，最後載入。版心、頂列尺寸、導覽與操作字級、字型順序、合成字重及平滑方式以該檔為準，個站不得覆寫。
All seven sites load the identical `frame.css` last. It owns the frame, header sizes, font stack and text rendering. Sites must not override it.

- 頂列、首屏、各節與頁尾各用一層 `.site-frame`，背景可滿版。寬度為頁寬減 48px，上限 1280px。1440px 時左右界為 80／1360，1280px 時為 24／1256。
- 首屏欄寬 11:9，900px 以下改單欄。預覽內部保留產品版型。
- One centered frame per header, hero, section and footer, capped at 1280px with 24px gutters. The 11:9 hero stacks at 900px or narrower.

| 文字 / Text | 規格 / Spec |
| --- | --- |
| 正文 / Body | 14px/1.6, 400 |
| H1 | `clamp(1.75rem, 1.2rem + 2vw, 2.65rem)`/1.24, 700, -0.025em |
| 導言 / Lead | 0.98rem/1.75, 400 |
| H2 | `clamp(1.3rem, 1.05rem + 0.9vw, 1.7rem)`/1.32, 700, -0.02em |
| H3 | 16px/1.4, 700 |
| 說明、程式碼 / Caption, code | 12px, 13px/1.6. `ui-monospace, "SFMono-Regular", Menlo, Consolas, monospace` |
| 功能分頁 / Feature tabs | 0.9rem/600，高至少 44px，內距 0.55rem 0.95rem，間距 0.35rem，選取時 3px 品牌底線。橫向捲動，支援方向鍵與 Home／End |

驗收以兩種語言比對實際筆畫與計算樣式。Check rendered glyphs and computed styles in both languages.

### 頂部導覽列 / Header

- 64px 黏性頂列，品牌色滿版底、白字與白色焦點框。34px 品牌圖靠左，採[進入點](#工作區與進入點)所列的細線描邊例外，不加白底、內距或版本標籤。
- 章節連結依序為 `Core Values / 核心價值`、`Live UI / 實際介面`、`Workflows / 協作與治理`、`Quick Start / 快速部署`，各有前置 18px 內嵌線性圖示。
- 右側依序為語系切換（`EN`／`繁中`，`role="group"` 與 `aria-pressed`）、`Live Demo / 線上展示`（`./demo/`，含 `data-nav-demo="true"`）與 `GitHub`（`https://github.com/kywk/husky`），兩個連結各有一個 18px 圖示。
- 低於 1280px 時以 `#nav-toggle` 開關右側面板（`#site-nav`、`#site-actions`），同步 `aria-expanded`，點外或 `Escape` 關閉並將焦點退回按鈕。1440×900 與 390×844 皆無水平溢位。
- Keep a 64px sticky brand-colored bar. Section links, locale switch, Live Demo and GitHub collapse into a dismissible panel below 1280px and return focus to the toggle.

### 首頁五段與預設閱讀量 / Homepage content and disclosure

1. **首屏 / Hero**：短標題點出工單部署位置，一句話說明如何核對自架 GitLab 紀錄。保留品牌插畫、線上展示主按鈕與操作預覽次按鈕。插畫下方同框示意合成工單依序前進至各環境，播放一次，偏好減少動態時靜止。
   Show where tickets are deployed. Explain the GitLab evidence in one sentence. Keep the illustration, Live Demo and one secondary link to the preview.
2. **核心價值 / Core values (`#core-values`)**：最多三個預覽實例，省略重複徽章與痛點導言。
   Use up to three examples from the preview, covering COM-248 across services, the COM-246 merge conflict and a plugin timeout.
3. **實際介面 / Live UI (`#workbench`)**：以五個功能分頁直接操作同源 Demo，隱藏重複的側欄與服務導覽，保留工單對話框。
   Embed the interactive demo without duplicate navigation. Keep the ticket dialog and five views for environments, progress, boards, release lines and plugins.
4. **協作與治理 / Workflows (`#workflows`)**：分工、發版規則、自架架構與外掛展示連結按需展開。
   Use closed native `details` elements with localized summaries at `#roles`, `#governance` and `#architecture`. Include the plugin demo in the last one.
5. **快速部署 / Quick start (`#deploy`)**：兩步驟指令之間須完成映像、資料庫與 LDAP 設定。文件連結集中在快速部署，頁尾只保留線上展示與 GitHub。
   Follow `deploy/README.md` for Docker Compose configuration before preflight and startup. Keep deployment, usage, product and design docs here. Limit footer links to Live Demo and GitHub.

### 雙語與線上展示範圍 / Bilingual Scope & Live Demo

- **預設英文與單頁雙語切換 / English Default & Client-Side Switcher**：首頁預設以英文載入（`<html lang="en">`），透過頂列 `EN` / `繁中` 按鈕即時切換全頁五段內容、導覽列、頁尾、預覽分頁與操作提示及 `<title>`；雙語改版範圍僅限官方網站（`site/`）與本設計文件（`DESIGN.md`），產品介面的語言見「中英文介面」。既有 `site/zh/index.html` 保留為設定 `localStorage` `'zh-TW'` 並導向 `../` 的輕量轉址入口。
- 初始英文內容與 `site/locales/en/site.json` 一致。切換語系時保留分頁與展開狀態。Initial English HTML must match `site/locales/en/site.json`. Switching languages preserves the active tab and open disclosures.
- **合成資料展示 / Synthetic Live Demo**：`./demo/` 使用正式 React 的 App、工作區外殼與各頁面。沿用登入頁插畫與版型，改用唯讀、開發、管理三種合成身分，無帳密欄位。頂部說明資料限制並提供切換，登出回到身分選擇。官網同源 iframe 以開發身分直接開啟五個路由，保留正式頁面互動與草稿。內嵌展示與「完整展示」連結以 `?lang=` 帶入官網語言，切換語系時同步且不重新載入。靜態網址使用雜湊路由，重整保留身分與路徑，重設合成變更。Lab 原型僅供比對。

### 跨產品同步 / Cross-product synchronization

字體、間距、語意色票、頂列或側欄模式、登入框架與共用元件的重大調整，須同步更新並核對七個專案：`airedale`（含 Collie）、`bloodhound`、`charlotte`、`corgi`、`husky`、`pointer`、`whippet`。各專案依 SemVer 更新 `DESIGN.md` 並執行回歸。
Synchronize significant shared design changes across all seven projects, with `DESIGN.md` SemVer updates and regression checks.
