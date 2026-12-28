// Husky Official Website interactive script (zero dependencies, bilingual EN / zh-Hant)

const IS_ZH = (document.documentElement.lang || '').toLowerCase().startsWith('zh');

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
  zh: {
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

const L = IS_ZH ? CONTENT.zh : CONTENT.en;

// 1. Responsive Navbar (Modern Web Guidance: measure inline row, toggle is-wide + popover attr)
function initNavbar() {
  const header = document.getElementById('site-header');
  const inner = header?.querySelector('.header-inner');
  const menu = document.getElementById('site-menu');
  if (!header || !inner || !menu) return;

  let lastHeaderWidth = 0;

  const updateLayout = (force = false) => {
    const currentWidth = header.clientWidth;
    const isCurrentlyWide = header.classList.contains('is-wide');
    if (!force && !isCurrentlyWide && currentWidth <= lastHeaderWidth) {
      lastHeaderWidth = currentWidth;
      return;
    }
    lastHeaderWidth = currentWidth;

    const wasOpen = !isCurrentlyWide && menu.matches(':popover-open');
    header.classList.add('is-measuring', 'is-wide');
    menu.removeAttribute('popover');

    const fits = inner.scrollWidth <= inner.clientWidth;
    header.classList.toggle('is-wide', fits);

    if (!fits) {
      menu.setAttribute('popover', 'auto');
      if (wasOpen && typeof menu.showPopover === 'function') {
        try { menu.showPopover(); } catch { /* ignore */ }
      }
    }

    requestAnimationFrame(() => header.classList.remove('is-measuring'));
  };

  menu.addEventListener('click', (event) => {
    const link = event.target.closest('a[href^="#"]');
    if (link && !header.classList.contains('is-wide') && typeof menu.hidePopover === 'function') {
      try { menu.hidePopover(); } catch { /* ignore */ }
    }
  });

  if (typeof ResizeObserver !== 'undefined') {
    const ro = new ResizeObserver(() => updateLayout(false));
    ro.observe(header);
  }
  updateLayout(true);
}

// 2. Accessible Tabs + Sidebar Sync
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

// 3. Cross-service filter & Board filter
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
    showToast(onlyDiff ? L.ui.filterDiff(visible) : L.ui.filterAll(visible));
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

// 4. Pipeline Stage Node Selector
function initPipelinePreview() {
  const nodes = Array.from(document.querySelectorAll('.pipeline-node[data-stage]'));
  const titleEl = document.getElementById('stage-title');
  const bindingEl = document.getElementById('stage-binding');
  const envEl = document.getElementById('stage-env');
  const triggerEl = document.getElementById('stage-trigger');
  const govEl = document.getElementById('stage-governance');

  nodes.forEach((node) => {
    node.addEventListener('click', () => {
      const data = L.stages[node.dataset.stage];
      if (!data) return;
      nodes.forEach((n) => n.setAttribute('aria-pressed', String(n === node)));
      titleEl.textContent = data.title;
      bindingEl.textContent = data.binding;
      envEl.textContent = data.env;
      triggerEl.textContent = data.trigger;
      govEl.textContent = data.governance;
    });
  });
}

// 5. Native Dialog for Ticket Card Details
function initTicketDialog() {
  const dialog = document.getElementById('ticket-dialog');
  if (!dialog) return;

  const idEl = document.getElementById('dialog-ticket-id');
  const titleEl = document.getElementById('dialog-title');
  const serviceEl = document.getElementById('dialog-service');
  const branchEl = document.getElementById('dialog-branch');
  const shaEl = document.getElementById('dialog-sha');
  const envEl = document.getElementById('dialog-env');
  const statusEl = document.getElementById('dialog-status');
  const noteEl = document.getElementById('dialog-note');

  let lastTrigger = null;

  document.addEventListener('click', (event) => {
    const trigger = event.target.closest('[data-ticket]');
    if (!trigger) return;
    const key = trigger.dataset.ticket;
    const info = L.tickets[key];
    if (!info) return;

    lastTrigger = trigger;
    idEl.textContent = key;
    titleEl.textContent = info.title;
    serviceEl.textContent = info.service;
    branchEl.textContent = info.branch;
    shaEl.textContent = info.sha;
    envEl.textContent = info.env;
    statusEl.textContent = info.status;
    noteEl.textContent = info.note;
    noteEl.classList.toggle('is-warn', Boolean(info.warn));

    dialog.showModal();
  });

  const closeDialog = () => {
    dialog.close();
    lastTrigger?.focus();
  };

  document.getElementById('dialog-close')?.addEventListener('click', closeDialog);
  document.getElementById('dialog-ok')?.addEventListener('click', closeDialog);
  dialog.addEventListener('click', (event) => {
    if (event.target === dialog) closeDialog();
  });
}

// 6. Plugin Decoupling Interactive Simulator (Panel 5)
function initPluginSimulator() {
  const buttons = Array.from(document.querySelectorAll('.sim-btn[data-sim]'));
  const resultBadge = document.getElementById('plugin-result-badge');
  const scanBadge = document.getElementById('step-scan-badge');
  const docBadge = document.getElementById('step-doc-badge');
  const notifyBadge = document.getElementById('step-notify-badge');
  const coreImpact = document.getElementById('core-impact-text');
  const footnote = document.getElementById('plugin-footnote');

  buttons.forEach((btn) => {
    btn.addEventListener('click', () => {
      const sim = L.pluginSims[btn.dataset.sim];
      if (!sim) return;
      buttons.forEach((b) => b.setAttribute('aria-pressed', String(b === btn)));
      if (resultBadge) { resultBadge.className = sim.resultClass; resultBadge.textContent = sim.resultText; }
      if (scanBadge) { scanBadge.className = sim.scanClass; scanBadge.textContent = sim.scanText; }
      if (docBadge) { docBadge.className = sim.docClass; docBadge.textContent = sim.docText; }
      if (notifyBadge) { notifyBadge.className = sim.notifyClass; notifyBadge.textContent = sim.notifyText; }
      if (coreImpact) coreImpact.textContent = sim.coreImpact;
      if (footnote) footnote.textContent = sim.footnote;
    });
  });
}

// 7. Copy Buttons + Single role="status" Toast (~3s per DESIGN.md)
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
      try {
        await navigator.clipboard.writeText(target.textContent.trim());
        showToast(L.ui.copied);
      } catch {
        showToast(L.ui.copyFail);
      }
    });
  });
}

initNavbar();
initWorkbenchTabs();
initInteractiveFilters();
initPipelinePreview();
initPluginSimulator();
initTicketDialog();
initCopyButtons();
