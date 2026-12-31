// Husky Official Website interactive script (zero dependencies, single-page EN / zh-TW switching)

import { createI18n } from './dogstack-i18n.js';

const LOCALE_KEY = 'husky.site.locale';

// The default language is already in index.html. Other packs load when chosen.
const json = async (path) => {
  const response = await fetch(path, { cache: 'no-cache' });
  if (!response.ok) throw new Error(`${path}: ${response.status}`);
  return response.json();
};
const manifest = await json('./locales/manifest.json');
const i18n = createI18n({ manifest, load: async (tag) => ({ site: await json(`./locales/${tag}/site.json`) }) });
const t = (key) => i18n.t(`site.${key}`);

function applyLocale() {
  // Without a pack, the text in index.html stays.
  if (!i18n.has('site.meta.title')) return;
  document.documentElement.lang = i18n.locale;
  document.title = t('meta.title');
  document.querySelector('meta[name="description"]')?.setAttribute('content', t('meta.description'));

  document.querySelectorAll('[data-i18n]').forEach((el) => { el.textContent = t(el.dataset.i18n); });
  document.querySelectorAll('[data-i18n-aria]').forEach((el) => el.setAttribute('aria-label', t(el.dataset.i18nAria)));
  document.querySelectorAll('[data-i18n-href]').forEach((el) => el.setAttribute('href', t(el.dataset.i18nHref)));
  document.querySelectorAll('[data-i18n-alt]').forEach((el) => el.setAttribute('alt', t(el.dataset.i18nAlt)));
  document.querySelectorAll('.locale-btn').forEach((btn) => btn.setAttribute('aria-pressed', String(btn.dataset.locale === i18n.locale)));
  // The full demo opens in the language shown here.
  document.querySelectorAll('a[href^="./demo/"]').forEach((link) => {
    const [path, hash] = link.getAttribute('href').split('#');
    link.setAttribute('href', `${path.split('?')[0]}?lang=${i18n.locale}${hash ? `#${hash}` : ''}`);
  });

  const activeTab = document.querySelector('[role="tab"][aria-selected="true"]');
  const frame = document.querySelector('#preview iframe');
  frame.title = activeTab.textContent.trim();
  // The embedded demo is pinned by its URL. Tell it directly instead of reloading.
  frame.contentWindow.dogstackLocale?.set(i18n.locale);
  revealTab(activeTab);
  const toggle = document.getElementById('nav-toggle');
  if (toggle.getAttribute('aria-expanded') === 'true') toggle.setAttribute('aria-label', t('nav.toggleClose'));
}

async function chooseLocale(tag) {
  try {
    await i18n.set(tag);
  } catch {
    if (!i18n.has('site.locale.notLoaded')) await i18n.start().catch(() => {});
    return showToast(t('locale.notLoaded'), { label: t('locale.retry'), run: () => chooseLocale(tag) });
  }
  try { localStorage.setItem(LOCALE_KEY, tag); } catch { /* ignore storage errors */ }
}

// 1. Responsive top navigation
function initNavbar() {
  const navToggle = document.getElementById('nav-toggle');
  const siteNav = document.getElementById('site-nav');
  if (!navToggle || !siteNav) return;

  const narrow = matchMedia('(max-width: 1279px)');

  const setExpanded = (expanded) => {
    navToggle.setAttribute('aria-expanded', String(expanded));
    navToggle.setAttribute(
      'aria-label',
      t(expanded ? 'nav.toggleClose' : 'nav.toggleOpen')
    );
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
    if (event.key === 'Escape' && narrow.matches && navToggle.getAttribute('aria-expanded') === 'true') {
      setExpanded(false);
      navToggle.focus();
    }
  });

  document.addEventListener('click', (event) => {
    if (
      narrow.matches
      && navToggle.getAttribute('aria-expanded') === 'true'
      && !event.target.closest('.frame-bar')
    ) {
      setExpanded(false);
      navToggle.focus({ preventScroll: true });
    }
  });
}

// 2. Language Switcher
function initLocaleSwitcher() {
  document.querySelector('.locale-switch').replaceChildren(...i18n.locales.map(({ tag, name, short }) => {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'locale-btn';
    btn.dataset.locale = tag;
    btn.lang = tag;
    btn.title = name;
    btn.textContent = short ?? name;
    btn.addEventListener('click', () => chooseLocale(tag));
    return btn;
  }));
}

function revealTab(tab) {
  const list = tab.parentElement;
  const left = tab.offsetLeft - list.offsetLeft;
  if (left < list.scrollLeft) list.scrollLeft = left;
  else if (left + tab.offsetWidth > list.scrollLeft + list.clientWidth) {
    list.scrollLeft = left + tab.offsetWidth - list.clientWidth;
  }
}

function initWorkbenchTabs() {
  const tabs = [...document.querySelectorAll('[role="tab"]')];
  const panel = document.getElementById('preview');
  const frame = panel.querySelector('iframe');
  const home = '/workspaces/commerce';
  const board = home + '/boards/commerce-staff';
  const paths = [home, home + '/tickets', board, board + '/lines/settings', board + '/plugins/flows'];

  let keyboardTimer;
  function showView(tab) {
    const hash = '#' + paths[tabs.indexOf(tab)];
    // Set the hash synchronously once mounted, even for rapid keyboard navigation.
    if (frame.contentWindow.location.search.startsWith('?preview')) frame.contentWindow.location.hash = hash;
    else frame.src = `./demo/?preview&theme=light&lang=${i18n.locale}${hash}`;
  }

  window.addEventListener('message', event => {
    if (keyboardTimer || event.origin !== location.origin || event.source !== frame.contentWindow) return;
    const path = event.data?.huskyPath;
    // A queued React route notification can arrive after the next tab change.
    const current = frame.contentWindow.location.hash.slice(1).split('?')[0];
    if (typeof path !== 'string' || path !== current) return;
    const index = path.includes('/plugins/') ? 4 : path.endsWith('/lines/settings') ? 3
      : path.includes('/boards/') ? 2 : path.includes('/tickets') ? 1 : 0;
    markSelected(tabs[index]);
  });
  frame.addEventListener('load', () => frame.contentWindow.dogstackLocale?.set(i18n.locale));
  showView(tabs[0]);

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
    clearTimeout(keyboardTimer);
    keyboardTimer = undefined;
    if (!moveFocus) return showView(targetTab);
    targetTab.focus();
    // Keep focus in the tablist while the user moves across several tabs.
    keyboardTimer = setTimeout(() => {
      keyboardTimer = undefined;
      showView(targetTab);
    }, 120);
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
function showToast(message, action) {
  const region = document.getElementById('toast-region');
  if (!region) return;
  region.innerHTML = '';
  const pill = document.createElement('div');
  pill.className = 'toast-pill';
  pill.textContent = message;
  if (action) {
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = action.label;
    button.addEventListener('click', () => {
      region.innerHTML = '';
      action.run();
    });
    pill.append(button);
  }
  region.appendChild(pill);
  clearTimeout(toastTimer);
  if (!action) toastTimer = setTimeout(() => {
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
        showToast(t('copied'));
      } catch {
        showToast(t('copyFail'));
      }
    });
  });
}

initNavbar();
initLocaleSwitcher();
initCopyButtons();
let saved;
try { saved = localStorage.getItem(LOCALE_KEY); } catch { /* ignore storage errors */ }
const known = i18n.locales.some(({ tag }) => tag === saved);
if (!known || saved === i18n.locale) await i18n.start().catch(() => {});
else await chooseLocale(saved);
initWorkbenchTabs();
i18n.subscribe(applyLocale);
applyLocale();
delete document.documentElement.dataset.loading;
