import { api, setUnauthorizedHandler } from './api.js';
import { el, clear, svgIcon, applyTheme, getThemePref, applyPhotoBlurPref, getPhotoBlurPref } from './dom.js';
import { renderLoginView } from './views/login.js';
import { renderLogView } from './views/log.js';
import { renderHistoryView } from './views/history.js';
import { renderReportView } from './views/report.js';
import { renderSituationsView } from './views/situations.js';
import { renderExploreView } from './views/explore.js';
import { renderSettingsView } from './views/settings.js';
import { mountScenery, applySceneryPref, getActiveScenes, rerollScenery, getMoonPhaseInfo } from './scenery.js';

const ICONS = {
  log: ['M12 20h9', 'M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z'],
  history: ['M12 8v4l3 3', 'M3.05 11a9 9 0 1 1 .5 4m-.5 5v-5h5'],
  situations: ['M4 6h16', 'M4 12h16', 'M4 18h16', 'M8 6a2 2 0 1 0 0 .01', 'M16 12a2 2 0 1 0 0 .01', 'M10 18a2 2 0 1 0 0 .01'],
  explore: ['M3 3v18h18', 'M7 16l4-5 4 3 4-7'],
  settings: ['M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z', 'M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.01a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.01a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z'],
  sun: ['M12 17a5 5 0 1 0 0-10 5 5 0 0 0 0 10z', 'M12 1v2', 'M12 21v2', 'M4.22 4.22l1.42 1.42', 'M18.36 18.36l1.42 1.42', 'M1 12h2', 'M21 12h2', 'M4.22 19.78l1.42-1.42', 'M18.36 5.64l1.42-1.42'],
  moon: ['M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z'],
  sparkle: ['M12 3l1.9 5.8L20 11l-6.1 2.2L12 19l-1.9-5.8L4 11l6.1-2.2L12 3z']
};

const NAV_ITEMS = [
  { id: 'log', label: 'Log' },
  { id: 'history', label: 'History' },
  { id: 'situations', label: 'Triggers' },
  { id: 'explore', label: 'Data' },
  { id: 'settings', label: 'Settings' }
];

const state = {
  user: null,
  authConfig: { googleEnabled: false, devAuthEnabled: false, devAdminEmail: '' },
  pendingInvite: new URLSearchParams(window.location.search).get('invite') || '',
  pendingError: new URLSearchParams(window.location.search).get('error') || ''
};

// Apply saved theme, photo privacy blur & scenic background immediately — defaults to Light unless user chose Dark or Auto.
applyTheme(getThemePref());
applyPhotoBlurPref(getPhotoBlurPref());
applySceneryPref(localStorage.getItem('dermlog-scenery') !== 'off');
mountScenery();

document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible' && getThemePref() === 'auto') {
    applyTheme('auto');
  }
});

let shellCleanup = null;

const appRoot = document.getElementById('app');

function parseRoute() {
  const rawHash = (window.location.hash || '#log').replace(/^#\/?/, '');
  const [pathPart, queryPart] = rawHash.split('?');
  const [name, param] = pathPart.split('/');
  const query = new URLSearchParams(queryPart || '');
  if (['log', 'history', 'report', 'situations', 'explore', 'settings', 'login'].includes(name)) {
    return { name, param: param ? decodeURIComponent(param) : '', query };
  }
  return { name: 'log', param: '', query };
}

function navigate(hash) {
  if (window.location.hash === hash) {
    render();
  } else {
    window.location.hash = hash;
  }
}

setUnauthorizedHandler(() => {
  state.user = null;
  renderLogin();
});

function renderLogin() {
  clear(appRoot);
  renderLoginView(appRoot, {
    authConfig: state.authConfig,
    inviteToken: state.pendingInvite,
    errorCode: state.pendingError,
    onLoggedIn: (user) => {
      state.user = user;
      state.pendingInvite = '';
      state.pendingError = '';
      if (window.location.search) {
        window.history.replaceState({}, '', window.location.pathname + '#log');
      }
      navigate('#log');
    }
  });
}

async function render() {
  if (!state.user) {
    renderLogin();
    return;
  }

  const route = parseRoute();
  if (route.name === 'login') {
    navigate('#log');
    return;
  }

  if (shellCleanup) {
    shellCleanup();
    shellCleanup = null;
  }

  clear(appRoot);
  window.scrollTo({ top: 0, behavior: 'instant' });
  const mainArea = el('main', { class: 'main-area' });

  const toggleQuickTheme = () => {
    const next = document.documentElement.getAttribute('data-theme') === 'dark' ? 'light' : 'dark';
    applyTheme(next);
    if (state.user) {
      state.user.theme = next;
      api.put('/api/me/preferences', { theme: next }).catch(() => {});
    }
  };

  const isDarkNow = () => document.documentElement.getAttribute('data-theme') === 'dark';
  const sidebarThemeBtn = el('button', {
    type: 'button',
    class: 'btn btn-ghost btn-sm',
    style: { padding: '4px 8px', minHeight: '28px', fontSize: '12px', flexShrink: '0' },
    title: 'Toggle light/dark theme',
    onclick: toggleQuickTheme
  }, isDarkNow() ? 'Light' : 'Dark');

  // Mobile quick theme button (no 3 AM flashbang) + quiet sparkle scene button
  const mobileThemeBtn = el('button', {
    type: 'button',
    class: 'mobile-icon-btn',
    title: 'Toggle light/dark theme',
    'aria-label': 'Toggle light/dark theme',
    onclick: toggleQuickTheme
  });
  const syncMobileThemeIcon = () => {
    clear(mobileThemeBtn);
    const dark = isDarkNow();
    mobileThemeBtn.appendChild(svgIcon(dark ? ICONS.sun : ICONS.moon, 17));
    mobileThemeBtn.setAttribute('aria-label', dark ? 'Switch to light mode' : 'Switch to dark mode');
    mobileThemeBtn.title = dark ? 'Switch to light mode' : 'Switch to dark mode';
    sidebarThemeBtn.textContent = dark ? 'Light' : 'Dark';
  };

  // Shared quiet scene popover (strictly click-to-toggle — never auto-opens)
  const scenePopTitle = el('div', { class: 'scene-pop-title' }, '');
  const scenePopCaption = el('div', { class: 'scene-pop-caption' }, '');
  const scenePopMoon = el('div', { class: 'scene-pop-moon' }, '');
  const scenePopover = el('div', { class: 'scene-popover', hidden: true, role: 'dialog', 'aria-label': 'Background scene details' },
    scenePopTitle,
    scenePopCaption,
    scenePopMoon,
    el('div', { class: 'row', style: { marginTop: '8px', justifyContent: 'space-between', gap: '6px' } },
      el('button', {
        type: 'button',
        class: 'btn btn-sm',
        onclick: () => {
          rerollScenery();
          syncSceneUI();
        }
      }, 'New Surprise'),
      el('button', {
        type: 'button',
        class: 'btn btn-ghost btn-sm',
        onclick: () => { scenePopover.hidden = true; }
      }, 'Close')
    )
  );

  const scenePillLabel = el('span', {}, '');
  const toggleScenePopover = (e, mode) => {
    e.stopPropagation();
    const opening = scenePopover.hidden;
    scenePopover.classList.toggle('from-top', mode === 'mobile');
    scenePopover.hidden = !opening;
    if (opening) syncSceneUI();
  };

  const scenePill = el('button', {
    type: 'button',
    class: 'sidebar-scene-pill no-print',
    title: 'About this background scene',
    'aria-label': 'About this background scene',
    onclick: (e) => toggleScenePopover(e, 'desktop')
  },
    el('span', { class: 'scene-pill-dot', 'aria-hidden': 'true' }, '✦'),
    scenePillLabel
  );

  const mobileSceneBtn = el('button', {
    type: 'button',
    class: 'mobile-icon-btn mobile-scene-btn',
    title: 'Background scene',
    'aria-label': 'Background scene',
    onclick: (e) => toggleScenePopover(e, 'mobile')
  }, svgIcon(ICONS.sparkle, 16));

  const syncSceneUI = () => {
    const active = getActiveScenes();
    const dark = isDarkNow();
    const cur = dark ? active.night : active.day;
    scenePillLabel.textContent = cur.title;
    scenePopTitle.textContent = cur.title;
    scenePopCaption.textContent = cur.caption || '';
    if (dark) {
      const moon = getMoonPhaseInfo(new Date());
      scenePopMoon.textContent = `Tonight’s moon: ${moon.name}`;
      scenePopMoon.hidden = false;
    } else {
      scenePopMoon.hidden = true;
    }
  };

  const onOutsideClick = (e) => {
    if (scenePopover.hidden) return;
    if (scenePopover.contains(e.target) || scenePill.contains(e.target) || mobileSceneBtn.contains(e.target)) return;
    scenePopover.hidden = true;
  };
  const onEscKey = (e) => {
    if (e.key === 'Escape' && !scenePopover.hidden) scenePopover.hidden = true;
  };
  const onThemeChanged = () => { syncMobileThemeIcon(); syncSceneUI(); };
  const onSceneryChanged = () => { syncSceneUI(); };
  document.addEventListener('click', onOutsideClick);
  document.addEventListener('keydown', onEscKey);
  window.addEventListener('dermlog:theme-changed', onThemeChanged);
  window.addEventListener('dermlog:scenery-changed', onSceneryChanged);
  shellCleanup = () => {
    document.removeEventListener('click', onOutsideClick);
    document.removeEventListener('keydown', onEscKey);
    window.removeEventListener('dermlog:theme-changed', onThemeChanged);
    window.removeEventListener('dermlog:scenery-changed', onSceneryChanged);
  };
  syncMobileThemeIcon();
  syncSceneUI();

  const mobileTopbar = el('header', { class: 'mobile-topbar no-print' },
    el('a', { href: '#log', class: 'mobile-brand' },
      el('img', { src: '/icons/icon.svg', alt: 'DermLog' }),
      el('span', {}, 'DermLog')
    ),
    el('div', { class: 'row', style: { gap: '6px' } },
      mobileSceneBtn,
      mobileThemeBtn
    )
  );
  mainArea.appendChild(mobileTopbar);

  const sidebar = el('aside', { class: 'sidebar' },
    el('div', { class: 'sidebar-brand' },
      el('img', { src: '/icons/icon.svg', alt: 'DermLog' }),
      el('span', {}, 'DermLog')
    ),
    ...NAV_ITEMS.map((item) =>
      el('a', {
        href: `#${item.id}`,
        class: `nav-item ${route.name === item.id ? 'active' : ''}`
      }, svgIcon(ICONS[item.id], 20), el('span', {}, item.label))
    ),
    el('div', { class: 'sidebar-bottom' },
      scenePill,
      el('div', { class: 'sidebar-footer sidebar-footer-row' },
        el('span', { style: { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } }, state.user.name || state.user.email),
        sidebarThemeBtn
      )
    )
  );

  const bottomNav = el('nav', { class: 'bottom-nav', 'aria-label': 'Primary navigation' },
    ...NAV_ITEMS.map((item) =>
      el('a', {
        href: `#${item.id}`,
        class: `nav-item ${route.name === item.id ? 'active' : ''}`
      }, svgIcon(ICONS[item.id], 22), el('span', {}, item.label))
    )
  );

  const shell = el('div', { class: 'shell' }, sidebar, mainArea, bottomNav, scenePopover);
  appRoot.appendChild(shell);

  const ctx = {
    user: state.user,
    navigate,
    param: route.param,
    query: route.query,
    onLoggedOut: () => {
      state.user = null;
      window.location.hash = '#login';
      renderLogin();
    }
  };

  if (route.name === 'log') {
    await renderLogView(mainArea, ctx);
  } else if (route.name === 'history') {
    await renderHistoryView(mainArea, ctx);
  } else if (route.name === 'report') {
    await renderReportView(mainArea, ctx);
  } else if (route.name === 'situations') {
    await renderSituationsView(mainArea, ctx);
  } else if (route.name === 'explore') {
    await renderExploreView(mainArea, ctx);
  } else if (route.name === 'settings') {
    await renderSettingsView(mainArea, ctx);
  }
}

async function boot() {
  try {
    state.authConfig = await api.get('/auth/config', { ignoreAuth: true });
  } catch {
    state.authConfig = { googleEnabled: false, devAuthEnabled: false, devAdminEmail: '' };
  }

  try {
    const me = await api.get('/api/me', { ignoreAuth: true });
    state.user = me.user;
    if (state.user && (state.user.theme === 'dark' || state.user.theme === 'light' || state.user.theme === 'auto')) {
      applyTheme(state.user.theme);
    }
  } catch {
    state.user = null;
  }

  window.addEventListener('hashchange', render);
  render();

  if ('serviceWorker' in navigator) {
    navigator.serviceWorker.register('/sw.js', { updateViaCache: 'none' }).catch(() => {});
  }
}

boot();
