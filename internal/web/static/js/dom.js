// Safe DOM builder — always sets text via textContent to prevent XSS.
export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k === 'class' || k === 'className') {
      node.className = v;
    } else if (k === 'style' && typeof v === 'object') {
      Object.assign(node.style, v);
    } else if (k === 'dataset' && typeof v === 'object') {
      for (const [dk, dv] of Object.entries(v)) {
        if (dv !== undefined && dv !== null) node.dataset[dk] = String(dv);
      }
    } else if (k.startsWith('on') && typeof v === 'function') {
      node.addEventListener(k.slice(2).toLowerCase(), v);
    } else if (v === true) {
      node.setAttribute(k, '');
    } else {
      node.setAttribute(k, String(v));
    }
  }
  appendChildren(node, children);
  return node;
}

function appendChildren(parent, children) {
  for (const child of children) {
    if (child === null || child === undefined || child === false) continue;
    if (Array.isArray(child)) {
      appendChildren(parent, child);
    } else if (child instanceof Node) {
      parent.appendChild(child);
    } else {
      parent.appendChild(document.createTextNode(String(child)));
    }
  }
}

export function svgIcon(paths, size = 20) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('width', String(size));
  svg.setAttribute('height', String(size));
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '2');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  for (const d of Array.isArray(paths) ? paths : [paths]) {
    const p = document.createElementNS(ns, 'path');
    p.setAttribute('d', d);
    svg.appendChild(p);
  }
  return svg;
}

export function clear(node) {
  while (node.firstChild) node.removeChild(node.firstChild);
}

export function getThemePref() {
  try {
    const raw = localStorage.getItem('dermlog-theme');
    if (raw === 'dark' || raw === 'auto' || raw === 'light') return raw;
  } catch {
    // ignore storage errors
  }
  return 'light';
}

export function resolveThemeMode(pref) {
  if (pref === 'dark') return 'dark';
  if (pref === 'auto') {
    const h = new Date().getHours();
    return (h >= 20 || h < 7) ? 'dark' : 'light';
  }
  return 'light';
}

export function applyTheme(pref) {
  const normalizedPref = (pref === 'dark' || pref === 'auto') ? pref : 'light';
  const mode = resolveThemeMode(normalizedPref);
  document.documentElement.setAttribute('data-theme', mode);
  document.documentElement.setAttribute('data-theme-pref', normalizedPref);
  try {
    localStorage.setItem('dermlog-theme', normalizedPref);
  } catch {
    // ignore storage errors
  }
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) {
    meta.setAttribute('content', mode === 'dark' ? '#17161a' : '#fbf8f3');
  }
  window.dispatchEvent(new CustomEvent('dermlog:theme-changed', { detail: { pref: normalizedPref, mode } }));
  return mode;
}

export function getPhotoBlurPref() {
  try {
    return localStorage.getItem('dermlog-photo-blur') === 'on';
  } catch {
    return false;
  }
}

export function applyPhotoBlurPref(enabled) {
  const on = Boolean(enabled);
  document.documentElement.setAttribute('data-photo-blur', on ? 'on' : 'off');
  try {
    localStorage.setItem('dermlog-photo-blur', on ? 'on' : 'off');
  } catch {
    // ignore storage errors
  }
  window.dispatchEvent(new CustomEvent('dermlog:photo-blur-changed', { detail: { enabled: on } }));
  return on;
}

export function toast(message, type = 'info', opts = {}) {
  const container = document.getElementById('toast-container');
  if (!container) return;
  const hasAction = Boolean(opts && opts.actionLabel && typeof opts.onAction === 'function');
  const duration = (opts && opts.duration) || (hasAction ? 5000 : 3000);
  let dismissed = false;
  const removeToast = () => {
    if (dismissed) return;
    dismissed = true;
    item.style.opacity = '0';
    item.style.transition = 'opacity 0.25s ease';
    setTimeout(() => item.remove(), 260);
  };
  const item = el('div', { class: `toast ${type}` },
    el('span', { style: { flex: '1', minWidth: '0' } }, message),
    hasAction ? el('button', {
      type: 'button',
      class: 'toast-action',
      onclick: async (e) => {
        e.stopPropagation();
        if (dismissed) return;
        e.currentTarget.disabled = true;
        try {
          await opts.onAction();
        } finally {
          removeToast();
        }
      }
    }, opts.actionLabel) : null
  );
  container.appendChild(item);
  setTimeout(removeToast, duration);
}

export function openModal(contentNode, { onClose, maxWidth } = {}) {
  const root = document.getElementById('modal-root');
  if (!root) return () => {};
  clear(root);

  const card = el('div', { class: 'modal-card' }, contentNode);
  if (maxWidth) card.style.maxWidth = maxWidth;

  const close = () => {
    root.hidden = true;
    clear(root);
    document.removeEventListener('keydown', onKey);
    if (onClose) onClose();
  };

  const onKey = (e) => {
    if (e.key === 'Escape') close();
  };

  root.onclick = (e) => {
    if (e.target === root) close();
  };
  document.addEventListener('keydown', onKey);
  root.appendChild(card);
  root.hidden = false;
  return close;
}

export function openLightbox(url, caption = '') {
  const root = document.getElementById('modal-root');
  if (!root) return;
  clear(root);

  const close = () => {
    root.hidden = true;
    clear(root);
    document.removeEventListener('keydown', onKey);
  };
  const onKey = (e) => {
    if (e.key === 'Escape') close();
  };
  root.onclick = (e) => {
    if (e.target === root || e.target.tagName === 'BUTTON') close();
  };
  document.addEventListener('keydown', onKey);

  const wrap = el('div', { class: 'stack', style: { alignItems: 'center' } },
    el('img', { class: 'lightbox-img', src: url, alt: caption || 'Skin log photo' }),
    caption ? el('div', { style: { color: '#fff', fontSize: '14px' } }, caption) : null,
    el('button', { class: 'btn btn-sm', type: 'button', onclick: close }, 'Close')
  );
  root.appendChild(wrap);
  root.hidden = false;
}

export function confirmDialog(title, message, confirmLabel = 'Delete') {
  return new Promise((resolve) => {
    let settled = false;
    const finish = (val) => {
      if (settled) return;
      settled = true;
      close();
      resolve(val);
    };
    const body = el('div', { class: 'stack' },
      el('h3', { style: { margin: '0' } }, title),
      el('p', { class: 'card-muted', style: { margin: '0' } }, message),
      el('div', { class: 'row', style: { justifyContent: 'flex-end', marginTop: '8px' } },
        el('button', { class: 'btn', type: 'button', onclick: () => finish(false) }, 'Cancel'),
        el('button', { class: 'btn btn-danger', type: 'button', onclick: () => finish(true) }, confirmLabel)
      )
    );
    const close = openModal(body, {
      maxWidth: '380px',
      onClose: () => {
        if (!settled) {
          settled = true;
          resolve(false);
        }
      }
    });
  });
}

export function toLocalDateInput(date = new Date()) {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

export function toLocalTimeInput(date = new Date()) {
  const h = String(date.getHours()).padStart(2, '0');
  const m = String(date.getMinutes()).padStart(2, '0');
  return `${h}:${m}`;
}

export function combineLocalDateTime(dateStr, timeStr) {
  const [y, mo, d] = dateStr.split('-').map(Number);
  const [h, mi] = (timeStr || '12:00').split(':').map(Number);
  const dt = new Date(y, (mo || 1) - 1, d || 1, h || 0, mi || 0, 0, 0);
  return dt.toISOString();
}

export function formatFriendlyDate(ymd) {
  if (!ymd) return '';
  const today = toLocalDateInput(new Date());
  const yestDate = new Date();
  yestDate.setDate(yestDate.getDate() - 1);
  const yesterday = toLocalDateInput(yestDate);
  if (ymd === today) return `Today · ${ymd}`;
  if (ymd === yesterday) return `Yesterday · ${ymd}`;
  const [y, m, d] = ymd.split('-').map(Number);
  const dt = new Date(y, m - 1, d);
  return dt.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric', year: 'numeric' });
}

export function formatTime(iso) {
  if (!iso) return '';
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return '';
  return dt.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
}

export function debounce(fn, wait = 250) {
  let t;
  return (...args) => {
    clearTimeout(t);
    t = setTimeout(() => fn(...args), wait);
  };
}

export function fmtNum(val, suffix = '') {
  if (val === null || val === undefined || Number.isNaN(val)) return '—';
  const rounded = Math.round(val * 10) / 10;
  return `${rounded}${suffix}`;
}

export function fmtDelta(val, suffix = '') {
  if (val === null || val === undefined || Number.isNaN(val)) return '—';
  const rounded = Math.round(val * 100) / 100;
  const sign = rounded > 0 ? '+' : '';
  return `${sign}${rounded}${suffix}`;
}

export function scoreBadgeClass(score) {
  if (score === null || score === undefined) return '';
  if (score <= 3) return 'good';
  if (score <= 6) return 'warn';
  return 'bad';
}

export function symptomBadgeClass(score) {
  if (score === null || score === undefined) return '';
  if (score <= 2) return 'good';
  if (score <= 5) return 'warn';
  return 'bad';
}
