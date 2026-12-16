/* The mockup's small core: helpers, delegated events, redraw that keeps the focus, dialogs, toasts,
   roving focus in long lists, the router. Shares no code with the product. */
'use strict';

const NF = new Intl.NumberFormat('de-CH');
const nf = (n) => NF.format(n);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const cls = (...a) => a.filter(Boolean).join(' ');
const pl = (n, one, other) => `${nf(n)} ${n === 1 ? one : other}`;

const ACT = {};      // click: data-act
const INP = {};      // input: data-input (each keystroke)
const CHG = {};      // change: data-change
const ROUTES = [];   // [regexp, (match) => html]
let S;               // the state (data.js)
const ui = {};       // transient view state, per screen

/* ---------- icons (stroke, 24 grid) ---------- */
const ICONS = {
  close: '<path d="M6 6l12 12M18 6L6 18"/>',
  chev: '<path d="M9 6l6 6-6 6"/>',
  up: '<path d="M6 15l6-6 6 6"/>',
  down: '<path d="M6 9l6 6 6-6"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="M16 16l4.5 4.5"/>',
  filter: '<path d="M4 6h16M7 12h10M10 18h4"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  check: '<path d="M5 12.5l4.5 4.5L19 7.5"/>',
  minus: '<path d="M6 12h12"/>',
  tv: '<rect x="3" y="5" width="18" height="12" rx="2"/><path d="M8 21h8"/>',
  list: '<path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"/>',
  refresh: '<path d="M20 11a8 8 0 1 0-2.3 5.7M20 5v6h-6"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5h.01"/>',
  warn: '<path d="M12 3l9.5 17h-19L12 3z"/><path d="M12 10v4.5M12 17.5h.01"/>',
  grid: '<rect x="4" y="4" width="7" height="7" rx="1"/><rect x="13" y="4" width="7" height="7" rx="1"/><rect x="4" y="13" width="7" height="7" rx="1"/><rect x="13" y="13" width="7" height="7" rx="1"/>',
  guide: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 9h18M8 4v16"/>',
  source: '<path d="M4 18a8 8 0 0 1 16 0"/><path d="M8 18a4 4 0 0 1 8 0"/><circle cx="12" cy="18" r="1"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  gear: '<circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M4.9 4.9l2.1 2.1M17 17l2.1 2.1M4.9 19.1L7 17M17 7l2.1-2.1"/>',
  home: '<path d="M4 11l8-7 8 7v9H4z"/>',
};
const icon = (n, s = 18) => `<svg class="ic" width="${s}" height="${s}" viewBox="0 0 24 24" aria-hidden="true" fill="none">${ICONS[n] ?? ''}</svg>`;

/* A drawn channel logo: initials on a tile. `state`: 'da' | 'kommt' | 'fehlt'. */
const TONES = ['sky', 'teal', 'violet', 'amber', 'lime', 'rose', 'coral'];
function logoTile(name, state = 'da', size = 28) {
  const clean = name.replace(/^[A-Z]{2}(:|\s?\|)\s*/, '').replace(/\b(HD|FHD|SD|4K|HEVC|UHD|ALT)\b|\(backup\)|\+1/g, '').trim();
  const words = clean.split(/\s+/).filter(Boolean);
  const ini = (words.length > 1 ? words[0][0] + (/\d/.test(words[1]) ? words[1] : words[1][0]) : clean.slice(0, 2)).toUpperCase().slice(0, 3);
  let h = 0;
  for (const ch of clean) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  const tone = TONES[h % TONES.length];
  const st = `width:${size}px;height:${size}px;font-size:${Math.round(size * 0.36)}px`;
  if (state === 'kommt') return `<span class="logo is-coming" style="${st}" title="Logo wird geholt"><span class="sr">Logo wird geholt</span></span>`;
  if (state === 'fehlt') return `<span class="logo is-none" style="${st}" title="Die Quelle liefert kein Logo">${esc(ini)}<span class="sr">, kein Logo</span></span>`;
  return `<span class="logo" data-tone="${tone}" style="${st}" aria-hidden="true">${esc(ini)}</span>`;
}

/* ---------- controls ---------- */
const btn = (label, act, { fid, kind = 'secondary', sm = true, data = {}, aria = '', disabled = false, ic = '' } = {}) =>
  `<button type="button" class="${cls('btn', kind, sm && 'sm')}" data-act="${act}" data-fid="${esc(fid ?? act + (data.id ?? ''))}"${Object.entries(data).map(([k, v]) => ` data-${k}="${esc(v)}"`).join('')}${aria ? ` aria-label="${esc(aria)}"` : ''}${disabled ? ' disabled' : ''}>${ic ? icon(ic, 16) : ''}<span>${label}</span></button>`;

function sw(on, act, label, { fid, data = {}, disabled = false } = {}) {
  return `<button type="button" role="switch" class="sw" aria-checked="${on ? 'true' : 'false'}" aria-label="${esc(label)}" data-act="${act}" data-fid="${esc(fid)}"${Object.entries(data).map(([k, v]) => ` data-${k}="${esc(v)}"`).join('')}${disabled ? ' disabled' : ''}><span class="knob"></span></button>`;
}

function checkbox(state, act, label, { fid, data = {}, visibleLabel = '', count = '' } = {}) {
  // state: true | false | 'mixed'
  const attrs = Object.entries(data).map(([k, v]) => ` data-${k}="${esc(v)}"`).join('');
  return `<label class="${cls('cb', visibleLabel && 'withlabel')}"><input type="checkbox" data-change="${act}" data-fid="${esc(fid)}"${attrs}${state === true ? ' checked' : ''}${state === 'mixed' ? ' data-mixed="1"' : ''}${visibleLabel ? '' : ` aria-label="${esc(label)}"`}><span class="box" aria-hidden="true">${icon(state === 'mixed' ? 'minus' : 'check', 14)}</span>${visibleLabel ? `<span class="cbt">${visibleLabel}</span>` : ''}${count !== '' ? `<span class="cbn">${count}</span>` : ''}</label>`;
}

function chip(text, tone = '') {
  return `<span class="${cls('chip', tone)}">${text}</span>`;
}

/* A section that opens and closes; the head always shows its summary (Marco's rule). */
function band(id, title, meta, body, { open = false, level = 'h3', cls: c = '' } = {}) {
  const isOpen = ui.open?.[id] ?? open;
  return `<section class="${cls('band', c, isOpen && 'is-open')}">
    <${level} class="bandh"><button type="button" class="bandt" aria-expanded="${isOpen}" aria-controls="b-${id}" data-act="band" data-id="${id}" data-fid="band-${id}" data-open="${isOpen ? 1 : 0}">
      <span class="chev">${icon('chev', 16)}</span><span class="bt">${title}</span><span class="bm">${meta}</span></button></${level}>
    <div class="bandb" id="b-${id}"${isOpen ? '' : ' hidden'}>${body}</div></section>`;
}
ACT.band = (d) => { ui.open = ui.open ?? {}; ui.open[d.id] = d.open !== '1'; render(); };

/* ---------- redraw keeping the focus ---------- */
let renderQueued = false;
function render() {
  const active = document.activeElement;
  const fid = active?.dataset?.fid;
  const caret = active && 'selectionStart' in active ? [active.selectionStart, active.selectionEnd] : null;
  const view = route();
  document.getElementById('main').innerHTML = view;
  document.querySelectorAll('input[data-mixed="1"]').forEach((el) => { el.indeterminate = true; });
  if (typeof drawChrome === 'function') drawChrome();
  if (typeof afterRender === 'function') afterRender();
  if (fid) {
    const el = document.querySelector(`[data-fid="${CSS.escape(fid)}"]`);
    if (el) {
      el.focus({ preventScroll: true });
      if (caret && 'setSelectionRange' in el) { try { el.setSelectionRange(caret[0], caret[1]); } catch { /* not a text field */ } }
    } else if (ui.fallbackFocus) {
      document.querySelector(ui.fallbackFocus)?.focus({ preventScroll: true });
    }
  }
  ui.fallbackFocus = null;
  if (dlg.open) drawDialog();
}
function soon() {
  if (renderQueued) return;
  renderQueued = true;
  requestAnimationFrame(() => { renderQueued = false; render(); });
}

/* ---------- events ---------- */
document.addEventListener('click', (ev) => {
  const el = ev.target.closest('[data-act]');
  if (!el || el.disabled) return;
  if (el.tagName === 'A' && !el.dataset.keephref) ev.preventDefault();
  const fn = ACT[el.dataset.act];
  if (fn) fn(el.dataset, el, ev);
});
const inputTimers = {};
document.addEventListener('input', (ev) => {
  const el = ev.target;
  const name = el.dataset?.input;
  if (!name || !INP[name]) return;
  clearTimeout(inputTimers[name]);
  inputTimers[name] = setTimeout(() => INP[name](el.value, el, ev), el.dataset.delay ? Number(el.dataset.delay) : 160);
});
document.addEventListener('change', (ev) => {
  const el = ev.target;
  const name = el.dataset?.change;
  if (name && CHG[name]) CHG[name](el.type === 'checkbox' ? el.checked : el.value, el, ev);
});

/* Shift + Space on a row checkbox selects the range from the last one (as Shift + click). */
let lastShift = false;
document.addEventListener('keydown', (ev) => { lastShift = ev.shiftKey; }, true);
document.addEventListener('pointerdown', (ev) => { lastShift = ev.shiftKey; }, true);
const shiftHeld = () => lastShift;

/* ---------- roving focus: one tab stop per long list, arrows move between rows ---------- */
document.addEventListener('keydown', (ev) => {
  const list = ev.target.closest?.('[data-rove]');
  if (!list || !['ArrowDown', 'ArrowUp', 'Home', 'End', 'PageDown', 'PageUp'].includes(ev.key)) return;
  if (ev.target.tagName === 'SELECT') return;
  const rows = [...list.querySelectorAll('[data-row]')];
  const row = ev.target.closest('[data-row]');
  const i = rows.indexOf(row);
  if (i < 0) return;
  const col = ev.target.dataset.col;
  let j = i;
  if (ev.key === 'ArrowDown') j = Math.min(rows.length - 1, i + 1);
  if (ev.key === 'ArrowUp') j = Math.max(0, i - 1);
  if (ev.key === 'PageDown') j = Math.min(rows.length - 1, i + 10);
  if (ev.key === 'PageUp') j = Math.max(0, i - 10);
  if (ev.key === 'Home') j = 0;
  if (ev.key === 'End') j = rows.length - 1;
  ev.preventDefault();
  if (j === i) return;
  setRove(list, rows[j]);
  const target = rows[j].querySelector(`[data-col="${col}"]`) ?? rows[j].querySelector('[data-col]');
  target?.focus();
  target?.scrollIntoView({ block: 'nearest' });
});
function setRove(list, row) {
  list.querySelectorAll('[data-col]').forEach((el) => { el.tabIndex = -1; });
  row.querySelectorAll('[data-col]').forEach((el) => { el.tabIndex = 0; });
  ui.rove = ui.rove ?? {};
  ui.rove[list.dataset.rove] = row.dataset.row;
}
document.addEventListener('focusin', (ev) => {
  const list = ev.target.closest?.('[data-rove]');
  const row = ev.target.closest?.('[data-row]');
  if (list && row && ev.target.dataset.col) setRove(list, row);
});
/* After a redraw: in every roving list only the remembered row (or the first) is tabbable. */
function applyRove() {
  document.querySelectorAll('[data-rove]').forEach((list) => {
    const rows = [...list.querySelectorAll('[data-row]')];
    if (!rows.length) return;
    const want = ui.rove?.[list.dataset.rove];
    const row = rows.find((r) => r.dataset.row === want) ?? rows[0];
    list.querySelectorAll('[data-col]').forEach((el) => { el.tabIndex = -1; });
    row.querySelectorAll('[data-col]').forEach((el) => { el.tabIndex = 0; });
  });
}

/* ---------- dialogs (native <dialog>: Escape closes, the focus goes back to the opener) ---------- */
const DIALOGS = {};
const dlg = document.createElement('dialog');
dlg.className = 'dlg';
dlg.setAttribute('aria-labelledby', 'dlg-title');
let dlgState = null;
function openDialog(name, props = {}) {
  dlgState = { name, props, opener: document.activeElement?.dataset?.fid ?? null };
  drawDialog();
  if (!dlg.open) dlg.showModal();
  const first = dlg.querySelector('[autofocus], input, select, textarea, button:not(.dlgx)');
  first?.focus();
}
function drawDialog() {
  if (!dlgState) return;
  const active = document.activeElement;
  const fid = dlg.contains(active) ? active?.dataset?.fid : null;
  const caret = fid && 'selectionStart' in active ? [active.selectionStart, active.selectionEnd] : null;
  const d = DIALOGS[dlgState.name](dlgState.props);
  dlg.classList.toggle('wide', !!d.wide);
  dlg.innerHTML = `<div class="dlgh"><h2 id="dlg-title">${d.title}</h2>
    <button type="button" class="btn ghost icon dlgx" data-act="closeDialog" data-fid="dlg-x" aria-label="Schliessen">${icon('close', 18)}</button></div>
    <div class="dlgb">${d.body}</div><div class="dlgf">${d.actions}</div>`;
  dlg.querySelectorAll('input[data-mixed="1"]').forEach((el) => { el.indeterminate = true; });
  if (fid) {
    const el = dlg.querySelector(`[data-fid="${CSS.escape(fid)}"]`);
    if (el) { el.focus(); if (caret && 'setSelectionRange' in el) { try { el.setSelectionRange(caret[0], caret[1]); } catch { /* */ } } }
  }
}
function closeDialog() {
  const opener = dlgState?.opener;
  dlgState = null;
  if (dlg.open) dlg.close();
  render();
  if (opener) document.querySelector(`[data-fid="${CSS.escape(opener)}"]`)?.focus();
}
dlg.addEventListener('close', () => { if (dlgState) { dlgState = null; render(); } });
ACT.closeDialog = () => closeDialog();

/* ---------- status line and toasts ---------- */
function toast(html, tone = '') {
  const box = document.getElementById('toasts');
  const t = document.createElement('div');
  t.className = cls('toast', tone);
  t.innerHTML = html;
  box.append(t);
  setTimeout(() => t.classList.add('out'), 4200);
  setTimeout(() => t.remove(), 4700);
}

/* ---------- router ---------- */
function route() {
  const h = location.hash.replace(/^#/, '') || '/sender';
  for (const [re, fn] of ROUTES) {
    const m = h.match(re);
    if (m) return fn(m);
  }
  return ROUTES[0][1]([]);
}
function go(hash) {
  if (location.hash === hash) render(); else location.hash = hash;
}
window.addEventListener('hashchange', () => { render(); window.scrollTo(0, 0); document.getElementById('page-title')?.focus({ preventScroll: true }); });
