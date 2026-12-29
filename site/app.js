// Husky Official Website interactive script (zero dependencies, single-page EN / zh-TW switching)

const LOCALE_KEY = 'husky.site.locale';

const I18N = {
  en: {
    'meta.title': 'Husky · Deployment Control Center for Self-Hosted GitLab',
    'meta.description': 'See which tickets are deployed in each environment using verified deployment records from self-hosted GitLab.',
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
    'hero.title': 'See which tickets are deployed where',
    'hero.lead': 'A single ticket can span several services that deploy at different times. Husky puts their deployment records from self-hosted GitLab side by side so QA can see which parts are ready for testing.',
    'hero.ctaDemo': 'Live Demo',
    'hero.ctaPreview': 'Try the preview',
    'hero.artAlt': 'Husky Kanban board and deployment pipeline illustration from build and test to verified deployment',
    'cv.title': 'Before you release',
    'cv.progress': 'Which services lag behind?',
    'cv.progressDesc': 'For COM-248, CMS is in SIT, but Staff and CRM are still in DEV. Before integration testing, QA should ask both teams when they plan to deploy to SIT.',
    'cv.conflict': 'Who owns the conflict?',
    'cv.conflictDesc': 'In CMS, COM-246 conflicts with COM-247. 徐以安, the owner of COM-246, should resolve the conflict on the ticket branch and push again.',
    'cv.plugin': 'What if a scan times out?',
    'cv.pluginDesc': 'If a vulnerability scan times out, check the run history and retry the plugin. The original deployment stays in place and GitLab CI/CD won’t run again.',
    'wb.title': 'Try the workbench',
    'wb.openDemo': 'Full demo',
    'wb.tablistAria': 'Husky core views',
    'wb.tabOverview': 'Environment Overview',
    'wb.tabProgress': 'Cross-Service Progress',
    'wb.tabBoard': 'Service Board',
    'wb.tabPipeline': 'Release Lines & Targets',
    'wb.tabPlugins': 'Follow-Up Plugins',
    'wb.search': 'Search tickets or branches',
    'wb.empty': 'No matching tickets',
    'wb.caption': 'In Cross-Service Progress, select CMS in the COM-248 row to open the ticket. Demo in Traditional Chinese · Synthetic data',
    'hero.route': 'Sample ticket D-101 moves from DEV through SIT and UAT to PROD',
    copied: 'Copied command to clipboard',
    copyFail: 'Please select and copy the command manually',
    'wf.title': 'Release workflow',
    'wf.roles': 'Who does what?',
    'wf.rolesDesc': 'Developers plan deployments on the board. QA checks deployed tickets. Release managers review UAT candidates. Admins configure targets and LDAP access.',
    'wf.gov': 'Approvals, freezes and rollback',
    'wf.govDesc': 'Approval and release require different people. Freeze overrides need a recorded reason. Rollback redeploys a verified artifact without rewriting main.',
    'wf.arch': 'Self-hosting and plugins',
    'wf.archDesc': 'Docker Compose runs the API with its built-in UI, a worker and PostgreSQL. Optional plugins use a plugin worker and a dedicated runner on a separate host.',
    'wf.demo': 'Try the plugin demo',
    'qs.title': 'Quick start with Docker Compose',
    'qs.desc': 'Before step 2, follow the deployment guide to set the image, database password and LDAP credentials in your configuration.',
    'qs.step1Title': '1. Prepare configuration files',
    'qs.step2Title': '2. Check and start',
    'qs.copy': 'Copy',
    'qs.doc1Title': 'Deployment Guide',
    'qs.doc2Title': 'User Guide',
    'qs.doc3Title': 'Product Spec',
    'qs.doc4Title': 'Design Spec',
    'footer.aria': 'Footer links',
  },
  'zh-TW': {
    'meta.title': 'Husky · 自架 GitLab 微服務部署控制台',
    'meta.description': '用自架 GitLab 的部署證據，查出各環境已部署哪些工單。',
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
    'hero.title': '一眼看出工單部署到哪了',
    'hero.lead': '同一張工單涉及的服務，往往分批部署。Husky 把自架 GitLab 的部署紀錄放在同一張表上，讓 QA 比對各環境的版本，判斷哪些功能可以先測。',
    'hero.ctaDemo': '線上展示',
    'hero.ctaPreview': '操作預覽',
    'hero.artAlt': 'Husky 看板與部署流程插畫：從開發建置、測試驗證到各環境部署與核對',
    'cv.title': '發版前先確認',
    'cv.progress': '哪些服務進度落後？',
    'cv.progressDesc': 'COM-248 的 CMS 已上 SIT。整合測試前，QA 可向仍在 DEV 的 Staff 和 CRM 團隊確認部署時間。',
    'cv.conflict': '合併衝突找誰處理？',
    'cv.conflictDesc': 'CMS 的 COM-246 與 COM-247 衝突。請 COM-246 負責人徐以安在工單分支修正後重新推送。',
    'cv.plugin': '掃描逾時怎麼辦？',
    'cv.pluginDesc': '若弱點掃描逾時，可從執行紀錄重試外掛。原有部署不受影響，也不會重跑 GitLab CI/CD。',
    'wb.title': '試用部署工作台',
    'wb.openDemo': '完整展示',
    'wb.tablistAria': 'Husky 核心介面切換',
    'wb.tabOverview': '環境部署總覽',
    'wb.tabProgress': '跨服務開發進度',
    'wb.tabBoard': '服務看板',
    'wb.tabPipeline': '發佈線與實體目標',
    'wb.tabPlugins': '外掛後續流程',
    'wb.search': '搜尋工單或分支',
    'wb.empty': '沒有符合的工單',
    'wb.caption': '切到「跨服務開發進度」，點選 COM-248 那一列的 CMS 查看工單詳情。此展示使用合成資料。',
    'hero.route': '示範工單 D-101 從 DEV 經 SIT、UAT 前進至 PROD',
    copied: '已複製指令到剪貼簿',
    copyFail: '無法自動複製，請手動選取指令',
    'wf.title': '發版流程',
    'wf.roles': '團隊如何分工？',
    'wf.rolesDesc': '開發者用看板安排部署，測試人員核對已部署工單，發版負責人審查 UAT 候選版本，管理者設定部署目標與 LDAP 存取權。',
    'wf.gov': '核准、凍結與退版',
    'wf.govDesc': '核准與發版須由不同人執行。凍結期例外須記錄原因。退版會重新部署已驗證的產物，保留 main 分支歷史。',
    'wf.arch': '自架服務與外掛',
    'wf.archDesc': 'Docker Compose 啟動內含網頁的 API、背景工作程序與 PostgreSQL。選用外掛時，另啟用外掛工作程序，並在另一台專用主機執行 Runner。',
    'wf.demo': '試用外掛工作台',
    'qs.title': '用 Docker Compose 快速部署',
    'qs.desc': '執行第 2 步前，請依部署手冊設定映像、資料庫密碼與 LDAP 憑證。',
    'qs.step1Title': '1. 準備設定檔',
    'qs.step2Title': '2. 預檢並啟動',
    'qs.copy': '複製指令',
    'qs.doc1Title': '部署手冊',
    'qs.doc2Title': '操作指南',
    'qs.doc3Title': '產品規格',
    'qs.doc4Title': '設計規範',
    'footer.aria': '頁尾連結',
  },
};

let currentLocale = 'en';
try {
  if (localStorage.getItem(LOCALE_KEY) === 'zh-TW') currentLocale = 'zh-TW';
} catch { /* ignore storage errors */ }

const getStrings = () => I18N[currentLocale] ?? I18N.en;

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
  document.querySelector('#preview iframe').title = activeTab.textContent.trim();
  revealTab(activeTab);
  updateSearchLabels();
  const toggle = document.getElementById('nav-toggle');
  if (toggle.getAttribute('aria-expanded') === 'true') toggle.setAttribute('aria-label', strings['nav.toggleClose']);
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

function revealTab(tab) {
  const list = tab.parentElement;
  const left = tab.offsetLeft - list.offsetLeft;
  if (left < list.scrollLeft) list.scrollLeft = left;
  else if (left + tab.offsetWidth > list.scrollLeft + list.clientWidth) {
    list.scrollLeft = left + tab.offsetWidth - list.clientWidth;
  }
}

// Keep the website's ticket search alongside the demo's occupied-column filter.
function updateSearchLabels() {
  const doc = document.querySelector('#preview iframe').contentDocument;
  const search = doc?.getElementById('board-search');
  if (!search) return;
  search.placeholder = getStrings()['wb.search'];
  search.setAttribute('aria-label', search.placeholder);
  doc.getElementById('board-empty').textContent = getStrings()['wb.empty'];
}

function addBoardSearch(doc) {
  const tools = doc.querySelector('.sv-tools');
  const lanes = doc.querySelector('.sv-lanes');
  if (!tools || !lanes) return;
  const search = doc.createElement('input');
  search.id = 'board-search';
  search.type = 'search';
  const empty = doc.createElement('span');
  empty.id = 'board-empty';
  empty.setAttribute('role', 'status');
  empty.hidden = true;
  tools.append(search, empty);
  updateSearchLabels();

  function filter() {
    const query = search.value.trim().toLowerCase();
    let total = 0;
    for (const col of lanes.querySelectorAll('.hb-col')) {
      let count = 0;
      for (const card of col.querySelectorAll('.hb-card')) {
        card.hidden = !card.textContent.toLowerCase().includes(query);
        if (!card.hidden) count++;
      }
      col.querySelector('header > span').textContent = count;
      total += count;
    }
    empty.hidden = total > 0;
  }
  search.addEventListener('input', filter);
  new MutationObserver(filter).observe(lanes, { childList: true });
}

// Reuse the demo shell's history restoration path in a single workspace.
function initWorkbenchTabs() {
  const tabs = [...document.querySelectorAll('[role="tab"]')];
  const panel = document.getElementById('preview');
  const frame = panel.querySelector('iframe');
  const pages = {
    'tab-overview': 'home',
    'tab-progress': 'project',
    'tab-board': 'service',
    'tab-pipeline': 'settings',
    'tab-plugins': 'flow',
  };
  let initialState;
  function showView(tab) {
    if (!initialState) return;
    const demo = frame.contentWindow;
    const state = { ...initialState, page: pages[tab.id], stage: 'SIT' };
    demo.history.replaceState(state, '', './');
    demo.dispatchEvent(new demo.PopStateEvent('popstate', { state }));
    demo.scrollTo(0, 0);
  }

  frame.addEventListener('load', () => {
    const doc = frame.contentDocument;
    if (!doc?.querySelector('.hs')) return;
    const style = doc.createElement('style');
    style.textContent = `
      #app .hs { display: block }
      #app .hs-side, #app .hs-utility-wrap, #app .sv-tabs { display: none }
      .hs-top { flex-wrap: wrap }
      #board-search { max-width: 100%; padding: 6px 9px; border: 1px solid #b9cbd4; border-radius: 6px }
      .sv-occupied .hb-col:not(:has(.hb-card:not([hidden]))) { display: none }
      @media (max-width: 650px) {
        .hb-grid { grid-template-columns: minmax(0, 1fr) }
        .hb-col { min-height: auto }
      }
    `;
    doc.head.append(style);
    initialState = frame.contentWindow.history.state;
    // The demo can navigate internally via a matrix cell, a flow link or Back.
    new MutationObserver(() => {
      const { page } = frame.contentWindow.history.state;
      const tab = tabs.find(item => pages[item.id] === (page === 'runs' ? 'flow' : page));
      if (tab) markSelected(tab);
      addBoardSearch(doc);
    }).observe(doc.getElementById('app'), { childList: true });
    showView(document.getElementById(panel.getAttribute('aria-labelledby')));
  });
  frame.src = './demo/';

  function markSelected(targetTab) {
    for (const tab of tabs) {
      const selected = tab === targetTab;
      tab.setAttribute('aria-selected', String(selected));
      tab.tabIndex = selected ? 0 : -1;
    }
    panel.setAttribute('aria-labelledby', targetTab.id);
    frame.title = targetTab.textContent.trim();
    revealTab(targetTab);
  }

  function selectTab(targetTab, moveFocus = false) {
    markSelected(targetTab);
    showView(targetTab);
    if (moveFocus) targetTab.focus();
  }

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
  });
}

// Copy commands and announce the result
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
      const ui = getStrings();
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
initCopyButtons();
applyLocale(currentLocale);
