// Husky Official Website interactive script (zero dependencies, single-page EN / zh-TW switching)

const LOCALE_KEY = 'husky.site.locale';

const I18N = {
  en: {
    'meta.title': 'Husky · Deployment Control Center for Self-Hosted GitLab',
    'meta.description': 'Husky is an open-source microservice deployment and release workbench for self-hosted GitLab. Manage multi-service projects on visual Kanban boards and decouple pluggable operational workflows from your core release pipeline.',
    'a11y.skip': 'Skip to main content',
    'nav.toggleOpen': 'Open navigation menu',
    'nav.toggleClose': 'Close navigation menu',
    'nav.brandAria': 'Husky home',
    'nav.aria': 'Primary',
    'nav.langGroup': 'Language switcher',
    'nav.coreValues': 'Core Values',
    'nav.workbench': 'Live UI',
    'nav.workflows': 'Workflows',
    'nav.quickStart': 'Quick Start',
    'nav.demo': 'Live Demo',
    'hero.eyebrow': 'Open-Source Deployment Control Center for Self-Hosted GitLab',
    'hero.title': 'Kanban clarity across services,<br>with plugins decoupled from releases',
    'hero.lead': 'When a single feature spans three GitLab repositories, developers, QA, and release leads shouldn\'t have to dig through chat threads or dozens of pipelines just to know what is live. Husky unifies every service and environment on visual Kanban boards—while keeping operational plugins isolated so extensions never stall your release line.',
    'hero.ctaDemo': 'Live Demo',
    'hero.ctaPreview': 'Explore Live UI',
    'hero.ctaStart': 'Quick Start',
    'hero.factsAria': 'Key product capabilities',
    'hero.fact1Title': 'Multi-Project Kanban',
    'hero.fact1Desc': 'See every project and microservice across LOCAL, DEV, SIT, UAT, and PROD from one source of truth',
    'hero.fact2Title': 'Decoupled CI/CD Plugins',
    'hero.fact2Desc': 'Extend pipelines with scans, docs, and notifications in isolated runners without touching repo CI',
    'hero.fact3Title': 'Evidence-First Governance',
    'hero.fact3Desc': 'Verified CI/CD evidence updates live state—with four-eyes approvals, freeze windows, rollbacks, and LDAP',
    'hero.artAlt': 'Husky Kanban board and deployment pipeline illustration from build and test to verified deployment',
    'hero.captionTitle': 'Husky Deployment Workbench',
    'hero.captionSub': 'Workspace-scoped boards, release lines, and deployment targets',
    'cv.kicker': 'Core Values',
    'cv.title': 'Two problems that slow multi-service teams down—and how Husky solves both',
    'cv.desc': 'Before choosing a release tool, teams running parallel projects usually run into the same two daily bottlenecks.',
    'cv.painAria': 'Current team pain points',
    'cv.pain1Tag': 'Pain Point 01 · Scattered Deploy State',
    'cv.pain1Title': '“Which tickets are actually live on SIT right now?”',
    'cv.pain1Desc': 'When one ticket spans CMS, Staff, and CRM repositories, QA and release leads end up checking three GitLab projects and asking in chat to confirm whether every service reached the same environment—or discovering diverged branches right before UAT.',
    'cv.pain2Tag': 'Pain Point 02 · Bloated & Fragile CI',
    'cv.pain2Title': '“A flaky scan or notification script stalled our release!”',
    'cv.pain2Desc': 'Teams stuff vulnerability scans, doc generators, and QA alerts into every repo\'s CI YAML. Updating a rule means editing dozens of repositories, and a single timeout in an operational script can delay an urgent production deploy.',
    'cv.solutionTitle': 'How Husky solves both with two clear boundaries',
    'cv.p1Badge': 'Solution 01',
    'cv.p1Title': 'Kanban Management Across Services & Projects',
    'cv.p1Lead': 'In Husky, <strong>one parent ticket equals one project</strong>. A single ticket can span CMS, Staff, and CRM GitLab repositories—each repo builds and deploys independently while staying aligned in one global view.',
    'cv.p1Item1Title': 'Track every service',
    'cv.p1Item1Desc': 'Arrange DEV / SIT / UAT deployment intent on each service board, spot merge conflicts and orphan branches early, and rely strictly on verified CI/CD evidence to update live environment state.',
    'cv.p1Item2Title': 'Track every project',
    'cv.p1Item2Desc': 'Roll up all services by parent ticket in Cross-Service Progress—instantly see when <code>COM-248</code> is on SIT in CMS while Staff and CRM are still in DEV, with one-click filtering for diverged tickets.',
    'cv.p1Item3Title': 'Track every environment',
    'cv.p1Item3Desc': 'Inspect the Environment Overview matrix to confirm exactly which tickets are live in each target version, and trace straight down to build runs and downloadable artifacts.',
    'cv.p1Cta': 'Try the Live UI Preview',
    'cv.p2Badge': 'Solution 02',
    'cv.p2Title': 'Decoupled CI/CD: Core Releases vs. Operational Plugins',
    'cv.p2Lead': 'Vulnerability scans, release notes, QA notifications, and compliance checks are <strong>operational workflows</strong>—Husky runs them in isolated workspace runners so they never bloat <code>.gitlab-ci.yml</code> or block production releases.',
    'cv.diagramAria': 'Decoupled core release line and workspace plugin architecture',
    'cv.laneCoreTitle': 'Core Build & Release Line (Core CI/CD)',
    'cv.laneCoreTag': 'Protected Core',
    'cv.laneCoreFlow': 'Assemble → Build Artifact → Deploy Target → Verify Evidence → Approve & Release',
    'cv.laneBridge': 'Read-only trigger from verified event & exact SHA · Zero blocking impact',
    'cv.lanePluginTitle': 'Pluggable Operational Workflows (Workspace Plugins)',
    'cv.lanePluginTag': 'Extensible · Non-Blocking',
    'cv.lanePluginFlow': '[ Vulnerability Scan ∥ Update Docs ] → Artifact Check → Notify QA & Ops',
    'cv.p2Item1Title': 'Extend CI/CD with reusable plugins',
    'cv.p2Item1Desc': 'Workspace admins publish containerized plugin templates; board managers compose parallel and sequential follow-up stages without editing any repo\'s CI files.',
    'cv.p2Item2Title': 'Never disrupt the product release line',
    'cv.p2Item2Desc': 'Plugins run on isolated runners with read-only access to the exact commit SHA and verified artifact—no repo write or deploy permissions. Even if a plugin times out or flags a low score, deployment evidence, approvals, promotions, and rollbacks remain unaffected.',
    'cv.p2Cta': 'Open Plugin Workbench Demo',
    'wb.kicker': 'Actual UI / UX Preview',
    'wb.title': 'From workspace overview down to ticket branches and plugins',
    'wb.desc': 'Built directly with Husky\'s production design tokens and interactive patterns. Switch tabs, filter diverged cross-service tickets, inspect card details, click pipeline nodes, or simulate plugin failures below.',
    'wb.openDemo': 'Open Full Live Demo',
    'wb.tablistAria': 'Husky core views',
    'wb.tabOverview': 'Environment Overview',
    'wb.tabProgress': 'Cross-Service Progress',
    'wb.tabBoard': 'Service Board',
    'wb.tabPipeline': 'Release Lines & Targets',
    'wb.tabPlugins': 'Follow-Up Plugins (Decoupled CI/CD)',
    'wb.sidebarAria': 'Husky workspace sidebar preview',
    'wb.sideWs': 'Workspace · commerce',
    'wb.sideHome': 'Workspace Home',
    'wb.sideProgress': 'Cross-Service Progress',
    'wb.sideBoards': 'Service Boards',
    'wb.sideRelease': 'Release Line Settings',
    'wb.sidePlugins': 'Workspace Plugins',
    'wb.ldapBadge': 'LDAP Session',
    'wb.user': 'Claire Chen',
    'wb.ovTitle': 'Environment Deployment Overview',
    'wb.ovDesc': 'Verify live versions, deployed tickets, and active merge conflicts across every service and target.',
    'wb.sumSvc': 'Services',
    'wb.sumTickets': 'Active Tickets',
    'wb.sumConflicts': 'Merge Conflicts',
    'wb.asof': 'Snapshot · Click any ticket ID to inspect card details',
    'wb.ovTableAria': 'Environment versions table',
    'wb.ovCaption': 'Current deployed versions and tickets per service in the commerce workspace',
    'wb.colService': 'Service / Repo',
    'wb.localSub': 'Undeployed',
    'wb.localDev': 'Local dev',
    'wb.notDeployed': 'Not deployed',
    'wb.mergeConflict': 'Merge Conflict',
    'wb.conflictMeta': 'CMS · DEV stage · Owner: Brian Lin',
    'wb.inspectConflict': 'Inspect Conflict Card',
    'wb.sumParent': 'Parent Tickets',
    'wb.sumDiverged': 'Diverged Across Services',
    'wb.filterDiverged': 'Only show diverged progress',
    'wb.progTableAria': 'Cross-service progress table',
    'wb.progCaption': 'Highest verified deployment environment per service for each parent ticket',
    'wb.colParent': 'Parent Ticket',
    'wb.mainLine': 'Main Release Line',
    'wb.searchLabel': 'Filter tickets',
    'wb.searchPlaceholder': 'Search ticket, title, or branch…',
    'wb.onlyOccupied': 'Only occupied lanes',
    'wb.colLocalNote': 'Branch tracking · Undeployed',
    'wb.colDevNote': 'Target · dev-k8s',
    'wb.colSitNote': 'Target · sit-k8s',
    'wb.colUatNote': 'Target · uat-k8s',
    'wb.colHotfixNote': 'Priority lane · Override reason required',
    'wb.details': 'Details',
    'wb.deployedDev': 'Deployed DEV',
    'wb.deployedSit': 'Deployed SIT',
    'wb.pendingApproval': 'Pending Approval',
    'wb.laneFlow': 'Follow-up · 3 active',
    'wb.laneAdv': 'Advisory 72/85',
    'wb.laneStep1': 'Vuln Scan ∥ Update Docs',
    'wb.laneStep2': 'Notify QA',
    'wb.laneNote': 'On deploy success · Non-blocking',
    'wb.hotfixTitle': 'Hotfix Queue',
    'wb.hotfixEmpty': 'No active Hotfix batches',
    'wb.pipeTitle': 'Deployment Flow · Main Release Line',
    'wb.pipeDesc': 'Select any stage node to inspect its physical deployment target, trigger behavior, and governance rules. Deleting a stage preserves the underlying target and history.',
    'wb.pipeBadge': 'Drafts apply on save',
    'wb.pipeAria': 'Release line stages',
    'wb.nodeLocal': 'Track tickets only',
    'wb.nodeDev': 'Target · dev-k8s',
    'wb.nodeSit': 'Target · sit-k8s',
    'wb.nodeUat': 'Target · uat-k8s',
    'wb.nodeProd': 'Target · prod-tw',
    'wb.stageEnvLabel': 'GitLab Environment',
    'wb.stageTrigLabel': 'Trigger & Verification',
    'wb.stageGovLabel': 'Artifacts & Governance',
    'wb.plCoreTag': 'Core Release Line (Protected)',
    'wb.plCoreTitle': 'CMS · SIT Deployment Evidence',
    'wb.plCoreStatus': 'Deployed · Ready to Promote',
    'wb.plVerLabel': 'Active Version',
    'wb.plTicketLabel': 'Included Ticket',
    'wb.plTicketVal': 'COM-248 Tiered Member Discounts',
    'wb.plImpactLabel': 'Impact on Release Line',
    'wb.plSimLabel': 'Simulate plugin execution outcome:',
    'wb.plSimAria': 'Simulate plugin execution outcome',
    'wb.simAdv': 'Scan 72/85 (Advisory)',
    'wb.simPass': 'All Passed (92/85)',
    'wb.simTimeout': 'Plugin Timeout / Error',
    'wb.plRunTag': 'Isolated Runner · Read-Only Sandbox',
    'wb.plRunTitle': 'SIT Follow-Up Plugins (Zero Repo CI Edits)',
    'wb.plG1Label': 'Group 1 · Parallel Execution',
    'wb.plScanTitle': 'Dependency Vuln Scan v1.0.0',
    'wb.plScanSub': 'Input: exact SHA source (read-only)',
    'wb.plDocTitle': 'Update Release Docs v1.2.0',
    'wb.plDocSub': 'Input: verified build artifact (read-only)',
    'wb.plArrow': '↓ Waits for all Group 1 plugins to finish',
    'wb.plG2Label': 'Group 2 · Operational Notification',
    'wb.plNotifyTitle': 'Notify QA & Stakeholders v2.1.0',
    'wb.plNotifySub': 'Reads upstream <code>scan.json</code> and attaches report links',
    't.COM248': 'Tiered Member Discounts',
    't.COM247': 'Order Allowance Workflow',
    't.COM246': 'Return Reason Taxonomy',
    't.COM245': 'Campaign Schedule Engine',
    't.COM244': 'Coupon Redemption Ledger',
    't.COM242': 'Invoice Re-issue Request',
    't.COM241': 'Channel Reconciliation Export',
    'u.marcus': 'Marcus Wu',
    'wf.kicker': 'Team Workflows & Governance',
    'wf.title': 'Built around how delivery teams actually work',
    'wf.desc': 'Stop chasing chat threads or clicking through dozens of GitLab pipelines—every role acts on the same verified deployment evidence.',
    'wf.r1Title': 'Developers',
    'wf.r1Desc': 'Plan ticket deployments on service boards, resolve merge conflicts directly from cards, jump to GitLab MRs, and leave handoff notes in card threads.',
    'wf.r2Title': 'QA Engineers',
    'wf.r2Desc': 'Verify exactly which tickets are live in each environment from Workspace Home, and filter diverged multi-service projects in one click.',
    'wf.r3Title': 'Release Managers',
    'wf.r3Desc': 'Review UAT candidates, enforce four-eyes approvals, trace production releases back to tickets, runs, and artifacts, and roll back cleanly when needed.',
    'wf.r4Title': 'Administrators',
    'wf.r4Desc': 'Configure GitLab connections, service onboarding, release lines, physical targets, freeze policies, webhooks, LDAP access, and workspace plugins.',
    'wf.govTitle': 'Turn verbal release rules into auditable guardrails',
    'wf.govDesc': 'Every production launch, hotfix override, freeze window, and rollback follows clear workspace rules recorded in a single audit log.',
    'gov.g1Tag': 'Four-Eyes Rule',
    'gov.g1Title': 'Separate Approver & Releaser',
    'gov.g1Desc': 'The approver and releaser for any candidate must be different users, with optional deployment-level enforcement to prevent single-person launches.',
    'gov.g2Tag': 'Freeze Windows & Hotfix',
    'gov.g2Title': 'Scheduled Freezes with Audited Overrides',
    'gov.g2Desc': 'Set timezone-aware freeze windows per board or workspace. Hotfix batches get priority queuing while requiring an explicit override reason on release.',
    'gov.g3Tag': 'Safe Rollback',
    'gov.g3Title': 'Redeploy Verified Artifacts, Keep main Intact',
    'gov.g3Desc': 'Roll back by redeploying a previously verified production artifact without rewriting <code>main</code>, while surfacing a clear "Production behind main" banner across service tabs.',
    'gov.g4Tag': 'Enterprise LDAP / AD',
    'gov.g4Title': 'Encrypted Sign-In & Group Scoping',
    'gov.g4Desc': 'Connect directly via LDAPS or StartTLS with named sessions controlling exactly which workspaces each team member can access.',
    'gov.g5Tag': 'Full Audit Trail',
    'gov.g5Title': 'End-to-End Traceability',
    'gov.g5Desc': 'Every approval, release, rollback, freeze change, and orphan-card archive records actor, timestamp, and reason—linking straight to verified CI artifacts.',
    'gov.g6Tag': 'Workspace Plugins',
    'gov.g6Title': 'Isolated, Non-Blocking Extensions',
    'gov.g6Desc': 'Off by default. When enabled, compose parallel and sequential follow-up plugins on dedicated runners without granting repo write access or risking core releases.',
    'arch.title': 'Simple, self-hosted footprint',
    'arch.desc': 'Run the entire stack on a single host with Docker Compose—Go API (with embedded React UI), background worker, and PostgreSQL, with no external message queue or object store required.',
    'arch.a1Tag': 'Ingress & UI',
    'arch.a1Title': 'TLS Reverse Proxy → Husky API',
    'arch.a1Item1': 'Go HTTP API + embedded React / Vite frontend',
    'arch.a1Item2': 'Enterprise LDAP / AD named session auth',
    'arch.a1Item3': 'Inbound self-hosted GitLab webhook receiver',
    'arch.a2Tag': 'Assembly & Dispatch',
    'arch.a2Title': 'Husky Worker (+ Optional Plugin Runner)',
    'arch.a2Item1': 'Schedules candidate builds and branch integration',
    'arch.a2Item2': 'Reconciles GitLab pipelines and deployment evidence',
    'arch.a2Item3': 'Dispatches outbound webhooks & isolated plugin jobs',
    'arch.a3Tag': 'Persistence',
    'arch.a3Title': 'PostgreSQL 17 + Artifacts Volume',
    'arch.a3Item1': 'Automatic forward-only migrations on startup',
    'arch.a3Item2': 'Workspaces, release lines, and audit history',
    'arch.a3Item3': 'Consistent co-timed database & artifact backups',
    'qs.kicker': 'Quick Start',
    'qs.title': 'Try Husky on your own host in minutes',
    'qs.desc': 'Ready to try Husky with your team? Launch the self-hosted stack with Docker Compose in two simple steps, or browse the repository guides for LDAP, TLS, and backup setup.',
    'qs.step1Title': '1. Clone and prepare environment config',
    'qs.step2Title': '2. Run preflight check and start the stack',
    'qs.copy': 'Copy',
    'qs.docsTitle': 'Need detailed installation, LDAP, or workflow guides?',
    'qs.doc1Title': 'Deployment Guide',
    'qs.doc1Desc': 'LDAP, TLS, release.py & backups',
    'qs.doc2Title': 'User Guide',
    'qs.doc2Desc': 'Boards, releases & rollback steps',
    'qs.doc3Title': 'Product Spec',
    'qs.doc3Desc': 'Governance, roles & acceptance rules',
    'qs.doc4Title': 'Design Spec (DESIGN.md)',
    'qs.doc4Desc': 'Color tokens, UI contracts & WCAG 2.2 AA',
    'footer.desc': 'Deployment & release workbench for self-hosted GitLab teams',
    'footer.aria': 'Footer documentation links',
    'footer.design': 'Design Spec',
    'dlg.closeAria': 'Close ticket details',
    'dlg.service': 'Service / Repo',
    'dlg.branch': 'Branch & Latest SHA',
    'dlg.env': 'Planned / Deployed Environments',
    'dlg.status': 'Owner & Status',
    'dlg.openProto': 'Open in Live Demo',
    'dlg.close': 'Close',
  },
  'zh-TW': {
    'meta.title': 'Husky · 自架 GitLab 微服務部署控制台',
    'meta.description': 'Husky 是自架 GitLab 團隊的部署與發佈管理工作台。以工作區為界，一張主工單串聯跨服務看板、組版候選、實體部署目標與部署證據。',
    'a11y.skip': '跳至主要內容',
    'nav.toggleOpen': '開啟導覽選單',
    'nav.toggleClose': '關閉導覽選單',
    'nav.brandAria': 'Husky 首頁',
    'nav.aria': '主導覽',
    'nav.langGroup': '語言切換',
    'nav.coreValues': '核心價值',
    'nav.workbench': '實際介面',
    'nav.workflows': '協作與治理',
    'nav.quickStart': '快速部署',
    'nav.demo': '線上展示',
    'hero.eyebrow': '自架 GitLab 微服務部署控制台 · 開源',
    'hero.title': '看板化管理多服務發版，<br>並讓外掛擴充不干擾正式發佈線',
    'hero.lead': '當一個需求橫跨三個 GitLab repo 時，開發、測試與發版負責人不必再翻聊天紀錄或逐一打開 Pipeline 才曉得誰上了哪個環境。Husky 以視覺化看板與環境矩陣統整即時進度，同時將外掛流程隔離執行，絕不阻斷正式發佈線。',
    'hero.ctaDemo': '線上展示',
    'hero.ctaPreview': '體驗實際介面',
    'hero.ctaStart': '快速部署',
    'hero.factsAria': '產品核心特性',
    'hero.fact1Title': '多專案 × 多服務看板',
    'hero.fact1Desc': '從單一服務看板到跨服務主工單矩陣，一眼掌握每個專案與服務在各環境的真實進度',
    'hero.fact2Title': '正式包版與外掛抽離',
    'hero.fact2Desc': '透過工作區插件擴充掃描、文件與行政通知，唯讀隔離且絕不阻斷產品發佈線',
    'hero.fact3Title': '部署證據與發版治理',
    'hero.fact3Desc': '核對 CI/CD 證據才更新現況，內建雙人核准、凍結期、退版保留與企業 LDAP',
    'hero.artAlt': 'Husky 看板與部署流程插畫：從開發建置、測試驗證到各環境部署與核對',
    'hero.captionTitle': 'Husky 部署工作台',
    'hero.captionSub': '依工作區切分權限、看板與實體部署目標',
    'cv.kicker': '核心價值',
    'cv.title': '先看微服務團隊每天卡在哪裡，再看 Husky 如何解決',
    'cv.desc': '多專案並行時，開發、QA 與發版團隊最常遇到以下兩個痛點。',
    'cv.painAria': '團隊目前痛點',
    'cv.pain1Tag': '痛點 01 · 環境現況分散難追',
    'cv.pain1Title': '「這張需求到底有沒有全數上到 SIT？」',
    'cv.pain1Desc': '一張主工單常橫跨 CMS、Staff、CRM 多個 repo，測試與發版人員往往要開三個 GitLab 專案或在群組反覆確認，直到接近 UAT 才發現各服務進度不同調或有合併衝突。',
    'cv.pain2Tag': '痛點 02 · CI 腳本膨脹且互相拖累',
    'cv.pain2Title': '「只是通知或掃描失敗，竟然卡住正式發版！」',
    'cv.pain2Desc': '團隊習慣把弱點掃描、文件更新與 QA 通知塞進每個 repo 的 CI 設定裡。規則一改就要改數十個專案，外掛腳本一逾時甚至會延誤緊急上線。',
    'cv.solutionTitle': 'Husky 用兩個清楚的架構邊界一次解決',
    'cv.p1Badge': '解法 01',
    'cv.p1Title': '看板化管理：跨服務、多專案全局透視',
    'cv.p1Lead': '在 Husky 中，<strong>一張主工單就是一個專案</strong>。同一張主工單可橫跨 CMS、Staff、CRM 等多個 GitLab repo，各服務獨立組版與發版，又能從全局視角即時對齊。',
    'cv.p1Item1Title': '看「每個服務」的狀況',
    'cv.p1Item1Desc': '在服務看板拖拉安排 DEV / SIT / UAT 部署意圖，即時掌握合併衝突、MR 狀態與孤兒卡；移卡不偽造結果，僅核對過的部署證據才更新環境版本。',
    'cv.p1Item2Title': '看「每個專案」的狀況',
    'cv.p1Item2Desc': '在「跨服務開發進度」依主單號彙整，一眼看出 <code>COM-248</code> 的 CMS 已到 SIT 而 Staff、CRM 還在 DEV，並一鍵篩出進度不一致的專案。',
    'cv.p1Item3Title': '看「每個環境」的狀況',
    'cv.p1Item3Desc': '在「環境部署總覽」矩陣直接盤點各環境現行版本包含哪些工單，從版本號一路追溯到組版紀錄與實體產物。',
    'cv.p1Cta': '立即操作看板與矩陣預覽',
    'cv.p2Badge': '解法 02',
    'cv.p2Title': 'CI/CD 抽離：正式包版與外掛行政流程解耦',
    'cv.p2Lead': '弱點掃描、文件更新、QA 通知與合規檢查等<strong>外掛與行政作業</strong>，改由獨立的工作區 Runner 唯讀執行，不再污染每個微服務的 <code>.gitlab-ci.yml</code> 或阻斷正式發版。',
    'cv.diagramAria': '正式包版與外掛行政流程抽離示意',
    'cv.laneCoreTitle': '產品正式包版與發佈線（Core CI/CD）',
    'cv.laneCoreTag': '核心主線',
    'cv.laneCoreFlow': '組版整合 → 建置產物 → 部署目標 → 核對證據 → 雙人核准與發版',
    'cv.laneBridge': '僅依核對事件與確切 SHA 唯讀觸發 · 零反向阻斷',
    'cv.lanePluginTitle': '外掛行政與擴充流程（Workspace Plugins）',
    'cv.lanePluginTag': '可插拔 · 不影響發佈線',
    'cv.lanePluginFlow': '[ 弱點掃描 ∥ 文件更新 ] → 產物合規檢查 → 寄送 QA／行政通知',
    'cv.p2Item1Title': '透過插件自由擴充 CI/CD',
    'cv.p2Item1Desc': '工作區集中維護容器化外掛元件庫，看板管理員不改 repo 程式碼就能在各階段編排「同組平行、跨組循序」的後續流程。',
    'cv.p2Item2Title': '不影響產品本身的發佈線',
    'cv.p2Item2Desc': '外掛在獨立 Runner 唯讀取得當次 SHA 與最終產物，無來源 repo 寫權與部署權限；即便外掛掃描低分、失敗或逾時，原有的部署證據、核准、晉級與退版完全不受影響。',
    'cv.p2Cta': '開啟外掛工作台互動原型',
    'wb.kicker': '實際 UI / UX 預覽',
    'wb.title': '以工作區為界，從環境現況一路追到工單與產物',
    'wb.desc': '下方直接採用 Husky 正式介面的設計系統、色票與互動元件。你可以切換分頁、篩選跨服務進度、點選工單卡片檢視詳情，或點擊發佈線節點與模擬外掛失敗。',
    'wb.openDemo': '開啟完整線上展示',
    'wb.tablistAria': 'Husky 核心介面切換',
    'wb.tabOverview': '環境部署總覽',
    'wb.tabProgress': '跨服務開發進度',
    'wb.tabBoard': '服務看板',
    'wb.tabPipeline': '發佈線與實體目標',
    'wb.tabPlugins': '外掛後續流程（CI/CD 抽離）',
    'wb.sidebarAria': 'Husky 工作台示範側欄',
    'wb.sideWs': '工作區 · commerce',
    'wb.sideHome': '工作區首頁',
    'wb.sideProgress': '跨服務開發進度',
    'wb.sideBoards': '服務看板',
    'wb.sideRelease': '發佈線設定',
    'wb.sidePlugins': '工作區外掛管理',
    'wb.ldapBadge': 'LDAP 具名工作階段',
    'wb.user': '陳子晴',
    'wb.ovTitle': '環境部署總覽',
    'wb.ovDesc': '依服務與部署目標核對現行版本、已部署主工單與合併衝突警示。',
    'wb.sumSvc': '服務',
    'wb.sumTickets': '進行中主單',
    'wb.sumConflicts': '待處理衝突',
    'wb.asof': '快照資料 · 點擊單號可開啟工單詳情',
    'wb.ovTableAria': '各環境現行版本表格',
    'wb.ovCaption': 'commerce 工作區各服務環境現行版本與工單清單',
    'wb.colService': '服務 / Repo',
    'wb.localSub': '尚未部署',
    'wb.localDev': '本機開發',
    'wb.notDeployed': '尚無部署',
    'wb.mergeConflict': '合併衝突',
    'wb.conflictMeta': 'CMS · DEV 階段 · 負責人：林柏宇',
    'wb.inspectConflict': '查看衝突卡片',
    'wb.sumParent': '主工單',
    'wb.sumDiverged': '跨服務進度不一',
    'wb.filterDiverged': '只看進度不同',
    'wb.progTableAria': '跨服務開發進度表格',
    'wb.progCaption': '各主工單在不同服務的最高部署環境進度',
    'wb.colParent': '主工單',
    'wb.mainLine': '主發佈線',
    'wb.searchLabel': '篩選工單',
    'wb.searchPlaceholder': '搜尋單號、標題或分支…',
    'wb.onlyOccupied': '只看有工單',
    'wb.colLocalNote': '分支追蹤 · 尚未部署',
    'wb.colDevNote': '目標 · dev-k8s',
    'wb.colSitNote': '目標 · sit-k8s',
    'wb.colUatNote': '目標 · uat-k8s',
    'wb.colHotfixNote': '優先排隊 · 須填覆寫理由',
    'wb.details': '詳情',
    'wb.deployedDev': '已部署 DEV',
    'wb.deployedSit': '已部署 SIT',
    'wb.pendingApproval': '待正式核准',
    'wb.laneFlow': '後續流程 · 3 啟用',
    'wb.laneAdv': '建議改善 72/85',
    'wb.laneStep1': '弱點掃描 ∥ 更新文件',
    'wb.laneStep2': '寄送 QA 通知',
    'wb.laneNote': '觸發：部署成功 · 不影響 SIT 證據',
    'wb.hotfixTitle': 'Hotfix 佇列',
    'wb.hotfixEmpty': '目前沒有進行中的 Hotfix 批次',
    'wb.pipeTitle': '部署流程 · 主發佈線',
    'wb.pipeDesc': '點選任一階段節點檢視對應的實體部署目標、觸發時機與核准規則。刪除階段時實體目標與歷史紀錄仍完整保留。',
    'wb.pipeBadge': '草稿儲存才生效',
    'wb.pipeAria': '發佈線階段節點',
    'wb.nodeLocal': '僅追蹤工單',
    'wb.nodeDev': '目標 · dev-k8s',
    'wb.nodeSit': '目標 · sit-k8s',
    'wb.nodeUat': '目標 · uat-k8s',
    'wb.nodeProd': '目標 · prod-tw',
    'wb.stageEnvLabel': 'GitLab 環境',
    'wb.stageTrigLabel': '觸發與核對方式',
    'wb.stageGovLabel': '產物與治理規則',
    'wb.plCoreTag': '正式包版發佈線（唯讀保護）',
    'wb.plCoreTitle': 'CMS · SIT 部署證據',
    'wb.plCoreStatus': '部署成功 · 可正常晉級',
    'wb.plVerLabel': '現行版本',
    'wb.plTicketLabel': '包含主單',
    'wb.plTicketVal': 'COM-248 會員分級優惠',
    'wb.plImpactLabel': '原發佈線影響',
    'wb.plSimLabel': '模擬外掛執行情境：',
    'wb.plSimAria': '模擬外掛執行情境',
    'wb.simAdv': '掃描 72 分（建議改善）',
    'wb.simPass': '全部通過（92 分）',
    'wb.simTimeout': '外掛逾時／失敗',
    'wb.plRunTag': '獨立 Runner · 唯讀沙箱',
    'wb.plRunTitle': 'SIT 後續外掛流程（不需修改 repo CI）',
    'wb.plG1Label': '第 1 組 · 平行執行',
    'wb.plScanTitle': '套件弱點掃描 v1.0.0',
    'wb.plScanSub': '輸入：確切 SHA 原始碼（唯讀）',
    'wb.plDocTitle': '更新版本文件 v1.2.0',
    'wb.plDocSub': '輸入：已驗證最終產物（唯讀）',
    'wb.plArrow': '↓ 等待第 1 組全部完成後接續',
    'wb.plG2Label': '第 2 組 · 行政通知',
    'wb.plNotifyTitle': '寄送 QA 與行政彙報 v2.1.0',
    'wb.plNotifySub': '讀取上游 <code>scan.json</code> 並附上報告連結',
    't.COM248': '會員分級優惠',
    't.COM247': '訂單折讓流程',
    't.COM246': '退貨原因分類',
    't.COM245': '活動檔期排程',
    't.COM244': '折扣碼兌換明細',
    't.COM242': '發票補寄申請',
    't.COM241': '通路對帳匯出',
    'u.marcus': '吳明哲',
    'wf.kicker': '日常協作與治理',
    'wf.title': '為團隊四種角色設計的單一事實來源',
    'wf.desc': '不再翻查多份聊天紀錄或逐一開啟 GitLab Pipeline，每個角色都能從同一份部署證據快速決策。',
    'wf.r1Title': '開發者',
    'wf.r1Desc': '在服務看板安排工單與部署批次，從卡片直接釐清合併衝突、檢視指向工單分支的 GitLab MR，並在卡片討論串留言交接。',
    'wf.r2Title': '測試人員',
    'wf.r2Desc': '從「環境部署總覽」確認某個環境現行版本包含哪些工單，從「跨服務開發進度」一鍵篩出各服務進度不一致的主工單。',
    'wf.r3Title': '發版負責人',
    'wf.r3Desc': '核對 UAT 驗收候選、執行雙人核准與正式發版，從發版封存追溯主單、服務、run 與實體產物，必要時一鍵退版。',
    'wf.r4Title': '管理者',
    'wf.r4Desc': '維護工作區 GitLab 連線、服務接入、發佈線與實體目標設定，管理凍結期政策、外部 Webhook 與企業 LDAP 權限。',
    'wf.govTitle': '把口頭約定變成可稽核的系統護欄',
    'wf.govDesc': '每次正式上線、緊急覆寫、凍結期與退版都依循工作區規則並留存完整操作紀錄。',
    'gov.g1Tag': '雙人規則',
    'gov.g1Title': '核准者與發版者分離',
    'gov.g1Desc': '同一候選的核准者與發版者必須為不同使用者，並支援由部署層強制啟用，避免單人誤發正式環境。',
    'gov.g2Tag': '凍結期與 Hotfix',
    'gov.g2Title': '時段保護與緊急覆寫',
    'gov.g2Desc': '可針對單一看板或整個工作區設定凍結期並標示時區；緊急 Hotfix 批次享有優先排隊，但發版確認時強制填寫覆寫理由。',
    'gov.g3Tag': '退版與退版保留',
    'gov.g3Title': '重派已驗證產物，不動 main',
    'gov.g3Desc': '退版時將先前成功上線的產物重新派送至正式目標，維持 <code>main</code> 原狀，並在看板頂部以警示色提醒「正式環境落後 main」。',
    'gov.g4Tag': '企業 LDAP / AD',
    'gov.g4Title': '強制加密通道與群組控管',
    'gov.g4Desc': '支援 LDAPS 與 StartTLS，搭配具名工作階段精細控管每位成員可存取的工作區。',
    'gov.g5Tag': '完整操作紀錄',
    'gov.g5Title': '稽核與產物雙向追溯',
    'gov.g5Desc': '所有核准、發版、退版、凍結期異動與孤兒卡封存皆留存時間、操作者與原因，並直接連結至已驗證 CI 產物。',
    'gov.g6Tag': '選配工作區外掛',
    'gov.g6Title': '隔離執行的後續流程',
    'gov.g6Desc': '預設關閉，啟用後可在發佈線階段編排平行或循序外掛（如測試通知），於獨立 Runner 執行且失敗不影響主部署狀態。',
    'arch.title': '簡潔可控的自架拓樸',
    'arch.desc': '單機 Docker Compose 即可啟動完整服務，核心 API 與背景 Worker 由 Go 撰寫並內嵌編譯後的 React 前端，無須額外物件儲存或訊息佇列。',
    'arch.a1Tag': '入口與介面',
    'arch.a1Title': 'TLS 反向代理 → Husky API',
    'arch.a1Item1': 'Go HTTP API + 內嵌 React / Vite 靜態資源',
    'arch.a1Item2': 'LDAP / AD 具名工作階段驗證',
    'arch.a1Item3': '接收自架 GitLab 入站 Webhook',
    'arch.a2Tag': '組版與派送',
    'arch.a2Title': 'Husky Worker（與選配 Plugin Runner）',
    'arch.a2Item1': '背景排程處理組版候選與分支整合',
    'arch.a2Item2': '核對 GitLab Pipeline 與部署證據',
    'arch.a2Item3': '觸發外部 Webhook 與隔離外掛任務',
    'arch.a3Tag': '持久化儲存',
    'arch.a3Title': 'PostgreSQL 17 + Artifacts Volume',
    'arch.a3Item1': '啟動時自動套用往前 Migration',
    'arch.a3Item2': '工作區設定、發佈線與稽核紀錄',
    'arch.a3Item3': '與資料庫同停機時段備份的產物儲存區',
    'qs.kicker': '快速部署',
    'qs.title': '五分鐘在自己的主機體驗 Husky',
    'qs.desc': '想和團隊一起試用 Husky 嗎？用 Docker Compose 兩步驟即可啟動自架服務，進階 LDAP、TLS 與備份設定可參閱 repository 內的操作文件。',
    'qs.step1Title': '1. 下載專案並準備環境設定檔',
    'qs.step2Title': '2. 預檢設定並啟動服務',
    'qs.copy': '複製指令',
    'qs.docsTitle': '需要完整安裝、LDAP 設定或操作流程說明？',
    'qs.doc1Title': '部署手冊',
    'qs.doc1Desc': 'LDAP、TLS、release.py 與備份',
    'qs.doc2Title': '操作指南',
    'qs.doc2Desc': '看板操作、發版與退版步驟',
    'qs.doc3Title': '產品規格',
    'qs.doc3Desc': '發版治理、角色權限與驗收條件',
    'qs.doc4Title': '介面設計規範（DESIGN.md）',
    'qs.doc4Desc': '色彩系統、互動契約與 WCAG 2.2 AA',
    'footer.desc': '自架 GitLab 微服務部署與發佈管理工作台',
    'footer.aria': '頁尾文件連結',
    'footer.design': '介面設計規範',
    'dlg.closeAria': '關閉工單詳情',
    'dlg.service': '服務 / Repo',
    'dlg.branch': '分支與最新 SHA',
    'dlg.env': '規劃位置 / 已部署環境',
    'dlg.status': '負責人與狀態',
    'dlg.openProto': '前往完整線上展示操作',
    'dlg.close': '關閉',
  },
};

const CONTENT = {
  en: {
    tickets: {
      'COM-248': {
        title: 'Tiered Member Discounts',
        service: 'CMS / Staff / CRM',
        branch: 'feat/COM-248-member-tier',
        sha: 'c90e12b',
        env: 'CMS on SIT · Staff & CRM on DEV',
        status: 'Claire Chen · In Progress',
        note: 'Cross-service parent ticket: CMS is verified on sit-k8s while Staff and CRM are still completing DEV integration.',
        warn: false,
      },
      'COM-247': {
        title: 'Order Allowance Workflow',
        service: 'CMS / Staff',
        branch: 'feat/COM-247-allowance',
        sha: 'a17f3c9',
        env: 'CMS on DEV · Staff in LOCAL',
        status: 'Ian Hsu · In Progress',
        note: 'CMS branch is verified on dev-k8s; waiting for Staff field updates before promoting together to SIT.',
        warn: false,
      },
      'COM-246': {
        title: 'Return Reason Taxonomy',
        service: 'CMS (commerce/cms)',
        branch: 'feat/COM-246-return-reason',
        sha: '4e28d7a',
        env: 'Planned: DEV (Merge conflict detected during assembly)',
        status: 'Brian Lin · Merge Conflict',
        note: 'Conflict note (Brian Lin): Return reason fields share validation logic with Order Allowance (COM-247). Coordinate resolution before re-assembling.',
        warn: true,
      },
      'COM-245': {
        title: 'Campaign Schedule Engine',
        service: 'CMS / CRM',
        branch: 'feat/COM-245-campaign',
        sha: 'f52a88d',
        env: 'CMS on UAT (rc-2.14.0-3) · CRM on SIT',
        status: 'Claire Chen · Pending Approval',
        note: 'UAT candidate assembled and artifacts uploaded. Waiting for a second release manager to complete four-eyes approval.',
        warn: false,
      },
      'COM-244': {
        title: 'Coupon Redemption Ledger',
        service: 'CMS / Staff',
        branch: 'feat/COM-244-coupon-detail',
        sha: '7b19e04',
        env: 'CMS & Staff both on DEV',
        status: 'Ian Hsu · Aligned',
        note: 'Both services are verified on dev-k8s and ready to advance together to SIT.',
        warn: false,
      },
      'COM-243': {
        title: 'Store Credit Expiry Notice',
        service: 'CMS / CRM',
        branch: 'feat/COM-243-credit-notify',
        sha: 'd34a11c',
        env: 'CRM on UAT · CMS on DEV',
        status: 'Marcus Wu · In Progress',
        note: 'CRM scheduled notification job is verified on uat-k8s while CMS admin settings are still being finalized in DEV.',
        warn: false,
      },
      'COM-242': {
        title: 'Invoice Re-issue Request',
        service: 'CMS / Staff',
        branch: 'feat/COM-242-invoice-resend',
        sha: 'e81c90a',
        env: 'CMS (v2.13.4) & Staff (v1.9.2) live on PROD',
        status: 'Claire Chen · Released',
        note: 'Approved via four-eyes rule and archived with verified production artifacts for instant traceability or rollback.',
        warn: false,
      },
      'COM-241': {
        title: 'Channel Reconciliation Export',
        service: 'CMS / Staff',
        branch: 'feat/COM-241-export',
        sha: '9c41b0e',
        env: 'CMS in LOCAL · Staff on DEV',
        status: 'Marcus Wu · In Development',
        note: 'CMS feature branch is tracked automatically by Husky and not yet scheduled for DEV deployment.',
        warn: false,
      },
    },
    stages: {
      LOCAL: {
        title: 'LOCAL · Local & Ticket Branch Tracking',
        binding: 'Track tickets only (no target bound)',
        env: 'Extracted via branch naming & ticket rules',
        trigger: 'Polls base branches and ticket patterns configured in onboarding to list known undeployed work.',
        governance: 'Purely tracks undeployed branches. Deleted branches are flagged as orphan cards and can be archived with an audited reason.',
      },
      DEV: {
        title: 'DEV · Development Integration',
        binding: 'Physical Target: dev-k8s',
        env: 'dev/commerce-cms',
        trigger: 'Moving cards to DEV queues branch assembly; merge conflicts surface immediately on the board and Workspace Home.',
        governance: 'Only verified GitLab deployment evidence updates live environment state—moving a card never fakes a deployment.',
      },
      SIT: {
        title: 'SIT · System Integration Testing',
        binding: 'Physical Target: sit-k8s',
        env: 'sit/commerce-cms',
        trigger: 'Moving cards or assembling a batch builds an integration branch and waits for verified GitLab pipeline and deploy job evidence.',
        governance: 'Retains build SHA and execution logs. Optional workspace plugins (scans, docs, notifications) run in isolation without altering deploy status.',
      },
      UAT: {
        title: 'UAT · User Acceptance Testing',
        binding: 'Physical Target: uat-k8s',
        env: 'uat/commerce-cms',
        trigger: 'Builds traceable acceptance candidates and verifies uploaded CI artifacts before enabling authorized downloads.',
        governance: 'Production promotion requires four-eyes approval (distinct approver and releaser) and active freeze-window checks.',
      },
      PROD: {
        title: 'PROD · Production Release & Rollback',
        binding: 'Physical Target: prod-tw',
        env: 'prod/commerce-cms',
        trigger: 'Only approved UAT candidates can deploy to production—or redeploy a previously verified release artifact from Rollback.',
        governance: 'Rollbacks keep main untouched and surface a "Production behind main" warning across tabs, with full audit logging.',
      },
    },
    pluginSims: {
      advisory: {
        resultClass: 'badge badge-warn',
        resultText: 'Succeeded · Advisory',
        scanClass: 'badge badge-warn',
        scanText: '72 / 85 · Advisory',
        docClass: 'badge badge-ok',
        docText: 'Completed',
        notifyClass: 'badge badge-ok',
        notifyText: 'Notification Sent',
        coreImpact: 'Zero impact. Approvals, UAT promotions, and rollbacks continue independently.',
        footnote: 'Score 72 is below the SIT threshold of 85 (overriding workspace 80 / CMS 75). Husky separates execution status from advisory checks—never faking a deploy failure or blocking promotion.',
      },
      pass: {
        resultClass: 'badge badge-ok',
        resultText: 'Succeeded · Passed Threshold',
        scanClass: 'badge badge-ok',
        scanText: '92 / 85 · Passed',
        docClass: 'badge badge-ok',
        docText: 'Completed',
        notifyClass: 'badge badge-ok',
        notifyText: 'Notification Sent',
        coreImpact: 'Zero impact. Core release line remains driven solely by verified GitLab deployment evidence.',
        footnote: 'All Group 1 parallel plugins met thresholds; Group 2 automatically read upstream scan.json to notify QA with an immutable audit snapshot.',
      },
      timeout: {
        resultClass: 'badge badge-error',
        resultText: 'Timed Out · Downstream Stopped',
        scanClass: 'badge badge-error',
        scanText: 'Timed out (600s)',
        docClass: 'badge badge-ok',
        docText: 'Completed (sibling kept)',
        notifyClass: 'badge badge-warn',
        notifyText: 'Skipped (avoid incomplete report)',
        coreImpact: 'Zero impact! SIT remains "Deployed", promotions proceed normally, and plugins can be retried on the exact SHA.',
        footnote: 'Plugins execute on an isolated runner: even if a scan times out and halts downstream notifications, your core release line, live status, and delivery commitments remain untouched.',
      },
    },
    ui: {
      filterDiff: (n) => `Showing diverged parent tickets (${n})`,
      filterAll: (n) => `Showing all parent tickets (${n})`,
      copied: 'Copied command to clipboard',
      copyFail: 'Unable to copy automatically — please select and copy manually',
    },
  },
  'zh-TW': {
    tickets: {
      'COM-248': {
        title: '會員分級優惠',
        service: 'CMS / Staff / CRM',
        branch: 'feat/COM-248-member-tier',
        sha: 'c90e12b',
        env: 'CMS 已達 SIT · Staff 與 CRM 在 DEV',
        status: '陳子晴 · 進行中',
        note: '跨服務主工單：CMS 已於 sit-k8s 核對部署成功，Staff 與 CRM 仍在 DEV 整合測試中。',
        warn: false,
      },
      'COM-247': {
        title: '訂單折讓流程',
        service: 'CMS / Staff',
        branch: 'feat/COM-247-allowance',
        sha: 'a17f3c9',
        env: 'CMS 已部署 DEV · Staff 尚在 LOCAL',
        status: '徐以安 · 進行中',
        note: 'CMS 分支已通過 dev-k8s 組版核對，待 Staff 欄位調整完成後一併推進 SIT。',
        warn: false,
      },
      'COM-246': {
        title: '退貨原因分類',
        service: 'CMS (commerce/cms)',
        branch: 'feat/COM-246-return-reason',
        sha: '4e28d7a',
        env: '規劃位置：DEV（組版偵測合併衝突）',
        status: '林柏宇 · 合併衝突',
        note: '衝突留言（林柏宇）：退貨原因欄位與訂單折讓共用驗證邏輯，請與 COM-247 一起確認後重新觸發組版。',
        warn: true,
      },
      'COM-245': {
        title: '活動檔期排程',
        service: 'CMS / CRM',
        branch: 'feat/COM-245-campaign',
        sha: 'f52a88d',
        env: 'CMS 已達 UAT (rc-2.14.0-3) · CRM 在 SIT',
        status: '陳子晴 · 待正式核准',
        note: '已產生 UAT 驗收候選並上傳產物，等待另一位發版負責人執行雙人核准。',
        warn: false,
      },
      'COM-244': {
        title: '折扣碼兌換明細',
        service: 'CMS / Staff',
        branch: 'feat/COM-244-coupon-detail',
        sha: '7b19e04',
        env: 'CMS 與 Staff 均在 DEV',
        status: '徐以安 · 同步進度',
        note: '兩個服務皆已核對部署至 dev-k8s，準備一起推進至 SIT。',
        warn: false,
      },
      'COM-243': {
        title: '購物金到期通知',
        service: 'CMS / CRM',
        branch: 'feat/COM-243-credit-notify',
        sha: 'd34a11c',
        env: 'CRM 已達 UAT · CMS 在 DEV',
        status: '吳明哲 · 進行中',
        note: 'CRM 排程通知模組已於 uat-k8s 驗證通過，CMS 後台設定頁仍在 DEV 調整。',
        warn: false,
      },
      'COM-242': {
        title: '發票補寄申請',
        service: 'CMS / Staff',
        branch: 'feat/COM-242-invoice-resend',
        sha: 'e81c90a',
        env: 'CMS (v2.13.4) 與 Staff (v1.9.2) 已上線 PROD',
        status: '陳子晴 · 已正式發版',
        note: '已通過雙人核准並封存正式產物，可由發版封存追溯完整 run 與退版版本。',
        warn: false,
      },
      'COM-241': {
        title: '通路對帳匯出',
        service: 'CMS / Staff',
        branch: 'feat/COM-241-export',
        sha: '9c41b0e',
        env: 'CMS 尚在 LOCAL · Staff 已達 DEV',
        status: '吳明哲 · 開發中',
        note: 'CMS 端分支已建立並被 Husky 追蹤，尚未安排部署至 DEV。',
        warn: false,
      },
    },
    stages: {
      LOCAL: {
        title: 'LOCAL · 本機與工單分支追蹤',
        binding: '僅追蹤工單（未綁定目標）',
        env: '依單號比對規則自動擷取',
        trigger: '依服務接入設定的基底分支與分支比對規則巡檢，列出已知尚未部署的工單。',
        governance: '僅表達尚未部署狀態，若分支已刪除會標示為孤兒卡，可填原因封存並保留稽核。',
      },
      DEV: {
        title: 'DEV · 開發整合環境',
        binding: '實體目標：dev-k8s',
        env: 'dev/commerce-cms',
        trigger: '移卡至 DEV 後進入組版排程，合併衝突會即時回報至看板與工作區首頁警示列。',
        governance: '只有經核對的 GitLab 部署證據會更新環境現況，移卡本身不偽造已部署狀態。',
      },
      SIT: {
        title: 'SIT · 系統整合測試',
        binding: '實體目標：sit-k8s',
        env: 'sit/commerce-cms',
        trigger: '移卡或批次組版後自動建立整合分支，等待 GitLab Pipeline 與部署 Job 回傳核對證據。',
        governance: '保留組版 SHA 與執行紀錄，可掛載選配的工作區外掛（如冒煙測試、通知），外掛結果不影響部署狀態。',
      },
      UAT: {
        title: 'UAT · 使用者驗收環境',
        binding: '實體目標：uat-k8s',
        env: 'uat/commerce-cms',
        trigger: '建立可追溯的驗收批次與候選版本，CI 回傳實體產物並完成授權上傳後可下載查驗。',
        governance: '發版前須符合雙人規則（核准者與發版者為不同使用者）與凍結期檢核。',
      },
      PROD: {
        title: 'PROD · 正式環境發版與退版',
        binding: '實體目標：prod-tw',
        env: 'prod/commerce-cms',
        trigger: '僅限已核准的 UAT 候選觸發正式部署，或於退版頁重新派送先前成功上線的歷史產物。',
        governance: '退版時維持 main 原狀並於各分頁警示「正式環境落後 main」；完整寫入操作紀錄。',
      },
    },
    pluginSims: {
      advisory: {
        resultClass: 'badge badge-warn',
        resultText: '執行成功 · 建議改善',
        scanClass: 'badge badge-warn',
        scanText: '72 / 85 · 建議改善',
        docClass: 'badge badge-ok',
        docText: '完成',
        notifyClass: 'badge badge-ok',
        notifyText: '已送出通知',
        coreImpact: '無任何影響。核准、晉級 UAT 與退版皆維持獨立運作。',
        footnote: '掃描低於 SIT 覆寫門檻 85 分（繼承自工作區 80 / CMS 75），系統分開呈現「執行成功」與「建議改善」，不偽造部署失敗，亦不阻斷發版線。',
      },
      pass: {
        resultClass: 'badge badge-ok',
        resultText: '執行成功 · 符合門檻',
        scanClass: 'badge badge-ok',
        scanText: '92 / 85 · 符合門檻',
        docClass: 'badge badge-ok',
        docText: '完成',
        notifyClass: 'badge badge-ok',
        notifyText: '已送出通知',
        coreImpact: '無任何影響。正式發佈線持續以核對過的 GitLab 部署證據為準。',
        footnote: '第 1 組平行元件皆達標，第 2 組行政通知自動讀取上游 scan.json 寄給 QA 並保留完整稽核快照。',
      },
      timeout: {
        resultClass: 'badge badge-error',
        resultText: '元件逾時 · 已停止後續組',
        scanClass: 'badge badge-error',
        scanText: '逾時（600s）',
        docClass: 'badge badge-ok',
        docText: '完成（同組不取消）',
        notifyClass: 'badge badge-warn',
        notifyText: '已略過（避免寄出不完整報告）',
        coreImpact: '無任何影響！SIT 仍維持「部署成功」，可照常核准晉級，亦可針對原 SHA 手動重試外掛。',
        footnote: '外掛於獨立 Runner 隔離執行：即便掃描逾時並依策略停止後續寄信，產品本身的發佈線、部署現況與交付承諾完全不受影響。',
      },
    },
    ui: {
      filterDiff: (n) => `已篩選進度不同的主工單（${n} 筆）`,
      filterAll: (n) => `顯示全部主工單（${n} 筆）`,
      copied: '已複製指令到剪貼簿',
      copyFail: '無法自動複製，請手動選取指令',
    },
  },
};

let currentLocale = 'en';
try {
  if (localStorage.getItem(LOCALE_KEY) === 'zh-TW') currentLocale = 'zh-TW';
} catch { /* ignore storage errors */ }

let currentStage = 'SIT';
let currentPluginSim = 'advisory';
let activeTicketId = null;

const getStrings = () => I18N[currentLocale] ?? I18N.en;
const getContent = () => CONTENT[currentLocale] ?? CONTENT.en;

function renderStageDetail(stageKey) {
  currentStage = stageKey;
  const data = getContent().stages[stageKey];
  if (!data) return;
  const nodes = document.querySelectorAll('.pipeline-node[data-stage]');
  nodes.forEach((n) => n.setAttribute('aria-pressed', String(n.dataset.stage === stageKey)));
  const titleEl = document.getElementById('stage-title');
  const bindingEl = document.getElementById('stage-binding');
  const envEl = document.getElementById('stage-env');
  const triggerEl = document.getElementById('stage-trigger');
  const govEl = document.getElementById('stage-governance');
  if (titleEl) titleEl.textContent = data.title;
  if (bindingEl) bindingEl.textContent = data.binding;
  if (envEl) envEl.textContent = data.env;
  if (triggerEl) triggerEl.textContent = data.trigger;
  if (govEl) govEl.textContent = data.governance;
}

function renderPluginSim(simKey) {
  currentPluginSim = simKey;
  const sim = getContent().pluginSims[simKey];
  if (!sim) return;
  document.querySelectorAll('.sim-btn[data-sim]').forEach((b) => {
    b.setAttribute('aria-pressed', String(b.dataset.sim === simKey));
  });
  const resultBadge = document.getElementById('plugin-result-badge');
  const scanBadge = document.getElementById('step-scan-badge');
  const docBadge = document.getElementById('step-doc-badge');
  const notifyBadge = document.getElementById('step-notify-badge');
  const coreImpact = document.getElementById('core-impact-text');
  const footnote = document.getElementById('plugin-footnote');
  if (resultBadge) { resultBadge.className = sim.resultClass; resultBadge.textContent = sim.resultText; }
  if (scanBadge) { scanBadge.className = sim.scanClass; scanBadge.textContent = sim.scanText; }
  if (docBadge) { docBadge.className = sim.docClass; docBadge.textContent = sim.docText; }
  if (notifyBadge) { notifyBadge.className = sim.notifyClass; notifyBadge.textContent = sim.notifyText; }
  if (coreImpact) coreImpact.textContent = sim.coreImpact;
  if (footnote) footnote.textContent = sim.footnote;
}

function populateTicketDialog(key) {
  const info = getContent().tickets[key];
  if (!info) return;
  activeTicketId = key;
  const idEl = document.getElementById('dialog-ticket-id');
  const titleEl = document.getElementById('dialog-title');
  const serviceEl = document.getElementById('dialog-service');
  const branchEl = document.getElementById('dialog-branch');
  const shaEl = document.getElementById('dialog-sha');
  const envEl = document.getElementById('dialog-env');
  const statusEl = document.getElementById('dialog-status');
  const noteEl = document.getElementById('dialog-note');
  if (idEl) idEl.textContent = key;
  if (titleEl) titleEl.textContent = info.title;
  if (serviceEl) serviceEl.textContent = info.service;
  if (branchEl) branchEl.textContent = info.branch;
  if (shaEl) shaEl.textContent = info.sha;
  if (envEl) envEl.textContent = info.env;
  if (statusEl) statusEl.textContent = info.status;
  if (noteEl) {
    noteEl.textContent = info.note;
    noteEl.classList.toggle('is-warn', Boolean(info.warn));
  }
}

function applyLocale(locale) {
  currentLocale = locale === 'zh-TW' ? 'zh-TW' : 'en';
  document.documentElement.lang = currentLocale === 'zh-TW' ? 'zh-Hant-TW' : 'en';
  try {
    localStorage.setItem(LOCALE_KEY, currentLocale);
  } catch { /* ignore storage errors */ }

  const strings = getStrings();
  document.title = strings['meta.title'];
  const descMeta = document.querySelector('meta[name="description"]');
  if (descMeta) descMeta.setAttribute('content', strings['meta.description']);

  document.querySelectorAll('[data-i18n]').forEach((el) => {
    const val = strings[el.dataset.i18n];
    if (val !== undefined) el.textContent = val;
  });

  document.querySelectorAll('[data-i18n-html]').forEach((el) => {
    const val = strings[el.dataset.i18nHtml];
    if (val !== undefined) el.innerHTML = val;
  });

  document.querySelectorAll('[data-i18n-placeholder]').forEach((el) => {
    const val = strings[el.dataset.i18nPlaceholder];
    if (val !== undefined) el.setAttribute('placeholder', val);
  });

  document.querySelectorAll('[data-i18n-aria]').forEach((el) => {
    const val = strings[el.dataset.i18nAria];
    if (val !== undefined) el.setAttribute('aria-label', val);
  });

  document.querySelectorAll('[data-i18n-alt]').forEach((el) => {
    const val = strings[el.dataset.i18nAlt];
    if (val !== undefined) el.setAttribute('alt', val);
  });

  document.querySelectorAll('.locale-btn[data-locale]').forEach((btn) => {
    const active = btn.dataset.locale === currentLocale;
    btn.setAttribute('aria-pressed', String(active));
  });

  const activeTab = document.querySelector('[role="tab"][aria-selected="true"]');
  const topbarTitle = document.getElementById('topbar-title');
  if (activeTab && topbarTitle) {
    topbarTitle.textContent = activeTab.textContent.trim();
  }

  renderStageDetail(currentStage);
  renderPluginSim(currentPluginSim);

  const dialog = document.getElementById('ticket-dialog');
  if (dialog?.open && activeTicketId) {
    populateTicketDialog(activeTicketId);
  }
}

// 1. Responsive Topbar Navigation (modeled on Bloodhound 960px drawer)
function initNavbar() {
  const navToggle = document.getElementById('nav-toggle');
  const siteNav = document.getElementById('site-nav');
  if (!navToggle || !siteNav) return;

  const narrow = matchMedia('(max-width: 960px)');

  const setExpanded = (expanded) => {
    navToggle.setAttribute('aria-expanded', String(expanded));
    navToggle.setAttribute(
      'aria-label',
      getStrings()[expanded ? 'nav.toggleClose' : 'nav.toggleOpen']
    );
    siteNav.hidden = narrow.matches ? !expanded : false;
  };

  const syncNav = () => setExpanded(false);
  syncNav();
  narrow.addEventListener('change', syncNav);

  navToggle.addEventListener('click', () => {
    const expanded = navToggle.getAttribute('aria-expanded') === 'true';
    setExpanded(!expanded);
    if (!expanded) siteNav.querySelector('a')?.focus();
  });

  siteNav.addEventListener('click', (event) => {
    if (narrow.matches && event.target.closest('a[href^="#"]')) {
      setExpanded(false);
    }
  });

  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && narrow.matches && !siteNav.hidden) {
      setExpanded(false);
      navToggle.focus();
    }
  });

  document.addEventListener('click', (event) => {
    if (
      narrow.matches
      && !siteNav.hidden
      && !navToggle.contains(event.target)
      && !siteNav.contains(event.target)
    ) {
      setExpanded(false);
    }
  });
}

// 2. Language Switcher
function initLocaleSwitcher() {
  document.querySelectorAll('.locale-btn[data-locale]').forEach((btn) => {
    btn.addEventListener('click', () => applyLocale(btn.dataset.locale));
  });
}

// 3. Accessible Tabs + Sidebar Sync
function initWorkbenchTabs() {
  const tablist = document.querySelector('[role="tablist"]');
  const topbarTitle = document.getElementById('topbar-title');
  if (!tablist) return;

  const tabs = Array.from(tablist.querySelectorAll('[role="tab"]'));
  const sideItems = Array.from(document.querySelectorAll('[data-jump-tab]'));

  const selectTab = (targetTab, moveFocus = false) => {
    for (const tab of tabs) {
      const selected = tab === targetTab;
      tab.setAttribute('aria-selected', String(selected));
      tab.tabIndex = selected ? 0 : -1;
      const panel = document.getElementById(tab.dataset.panel);
      if (panel) {
        if (selected) panel.removeAttribute('hidden');
        else panel.setAttribute('hidden', 'until-found');
      }
    }

    if (topbarTitle) topbarTitle.textContent = targetTab.textContent.trim();

    for (const item of sideItems) {
      if (item.dataset.jumpTab === targetTab.id) {
        item.setAttribute('aria-current', 'page');
      } else {
        item.removeAttribute('aria-current');
      }
    }

    targetTab.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    if (moveFocus) targetTab.focus();
  };

  tabs.forEach((tab, index) => {
    tab.addEventListener('click', () => selectTab(tab, false));
    tab.addEventListener('keydown', (event) => {
      let nextIndex = null;
      if (event.key === 'ArrowRight') nextIndex = (index + 1) % tabs.length;
      else if (event.key === 'ArrowLeft') nextIndex = (index - 1 + tabs.length) % tabs.length;
      else if (event.key === 'Home') nextIndex = 0;
      else if (event.key === 'End') nextIndex = tabs.length - 1;
      if (nextIndex !== null) {
        event.preventDefault();
        selectTab(tabs[nextIndex], true);
      }
    });

    const panel = document.getElementById(tab.dataset.panel);
    panel?.addEventListener('beforematch', () => selectTab(tab, false));
  });

  sideItems.forEach((btn) => {
    btn.addEventListener('click', () => {
      const tab = document.getElementById(btn.dataset.jumpTab);
      if (tab) selectTab(tab, false);
    });
  });
}

// 4. Cross-service filter & Board filter
function initInteractiveFilters() {
  const divergentCheckbox = document.getElementById('filter-divergent');
  const progressTbody = document.getElementById('progress-tbody');
  const progressCount = document.getElementById('progress-count');

  divergentCheckbox?.addEventListener('change', () => {
    const onlyDiff = divergentCheckbox.checked;
    let visible = 0;
    for (const row of progressTbody.querySelectorAll('tr')) {
      const show = !onlyDiff || row.dataset.divergent === 'true';
      row.hidden = !show;
      if (show) visible += 1;
    }
    if (progressCount) progressCount.textContent = String(visible);
    const ui = getContent().ui;
    showToast(onlyDiff ? ui.filterDiff(visible) : ui.filterAll(visible));
  });

  const occupiedCheckbox = document.getElementById('filter-occupied');
  const kanban = document.getElementById('demo-kanban');
  const boardSearch = document.getElementById('board-search');

  const updateBoard = () => {
    if (!kanban) return;
    const query = (boardSearch?.value || '').trim().toLowerCase();
    for (const col of kanban.querySelectorAll('.kanban-column')) {
      const cards = Array.from(col.querySelectorAll('.work-card'));
      let count = 0;
      for (const card of cards) {
        const hay = (card.dataset.search || '').toLowerCase();
        const match = !query || hay.includes(query);
        card.hidden = !match;
        if (match) count += 1;
      }
      const badge = col.querySelector('[data-col-count]');
      if (badge) badge.textContent = String(count);
      col.dataset.empty = String(count === 0);
    }
    kanban.dataset.onlyOccupied = String(Boolean(occupiedCheckbox?.checked));
  };

  occupiedCheckbox?.addEventListener('change', updateBoard);
  boardSearch?.addEventListener('input', updateBoard);
}

// 5. Pipeline Stage Node Selector
function initPipelinePreview() {
  document.querySelectorAll('.pipeline-node[data-stage]').forEach((node) => {
    node.addEventListener('click', () => renderStageDetail(node.dataset.stage));
  });
}

// 6. Native Dialog for Ticket Card Details
function initTicketDialog() {
  const dialog = document.getElementById('ticket-dialog');
  if (!dialog) return;

  let lastTrigger = null;

  document.addEventListener('click', (event) => {
    const trigger = event.target.closest('[data-ticket]');
    if (!trigger) return;
    const key = trigger.dataset.ticket;
    if (!getContent().tickets[key]) return;

    lastTrigger = trigger;
    populateTicketDialog(key);
    dialog.showModal();
  });

  const closeDialog = () => {
    dialog.close();
    activeTicketId = null;
    lastTrigger?.focus();
  };

  document.getElementById('dialog-close')?.addEventListener('click', closeDialog);
  document.getElementById('dialog-ok')?.addEventListener('click', closeDialog);
  dialog.addEventListener('click', (event) => {
    if (event.target === dialog) closeDialog();
  });
  dialog.addEventListener('close', () => {
    activeTicketId = null;
  });
}

// 7. Plugin Decoupling Interactive Simulator (Panel 5)
function initPluginSimulator() {
  document.querySelectorAll('.sim-btn[data-sim]').forEach((btn) => {
    btn.addEventListener('click', () => renderPluginSim(btn.dataset.sim));
  });
}

// 8. Copy Buttons + Single role="status" Toast (~3s per DESIGN.md)
let toastTimer;
function showToast(message) {
  const region = document.getElementById('toast-region');
  if (!region) return;
  region.innerHTML = '';
  const pill = document.createElement('div');
  pill.className = 'toast-pill';
  pill.textContent = message;
  region.appendChild(pill);
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    region.innerHTML = '';
  }, 3000);
}

function initCopyButtons() {
  document.querySelectorAll('.copy-btn').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const target = document.getElementById(btn.dataset.copyTarget);
      if (!target) return;
      const ui = getContent().ui;
      try {
        await navigator.clipboard.writeText(target.textContent.trim());
        showToast(ui.copied);
      } catch {
        showToast(ui.copyFail);
      }
    });
  });
}

initNavbar();
initLocaleSwitcher();
initWorkbenchTabs();
initInteractiveFilters();
initPipelinePreview();
initPluginSimulator();
initTicketDialog();
initCopyButtons();
applyLocale(currentLocale);
