/* One filter component for «Sender» and for the source's list: search (several words, «-wort»),
   facets with counts («oder» inside a facet, «und» between facets), chips of the active filters
   with «Alle Filter zurücksetzen», and the windowed list (rows load while scrolling, as `DataTable
   … virtual` with `pagedList` in the product; no page buttons). `ns` names the view (`sd`, `of`). */
'use strict';

const FACET_TOP = 8;
const WINDOW = 100;

function facetSummary(view, f) {
  const chosen = view.f[f.key] ?? [];
  if (!chosen.length) return 'alle';
  const names = chosen.map((v) => f.label(v));
  return names.length > 2 ? `${esc(names.slice(0, 2).join(', '))} +${names.length - 2}` : esc(names.join(', '));
}

function facetBody(ns, view, res, f) {
  const counts = res.counts[f.key];
  const chosen = new Set(view.f[f.key] ?? []);
  const fq = (view.fq?.[f.key] ?? '').toLowerCase();
  let vals = [...counts.keys()];
  for (const v of chosen) if (!counts.has(v)) vals.push(v);
  if (f.order) vals.sort((a, b) => f.order.indexOf(a) - f.order.indexOf(b));
  else vals.sort((a, b) => (counts.get(b) ?? 0) - (counts.get(a) ?? 0) || String(f.label(a)).localeCompare(String(f.label(b))));
  if (fq) vals = vals.filter((v) => String(f.label(v)).toLowerCase().includes(fq));
  const showAll = view.fall?.[f.key];
  const rest = vals.filter((v) => !chosen.has(v));
  const top = showAll || fq ? rest : rest.slice(0, FACET_TOP);
  const list = [...vals.filter((v) => chosen.has(v)), ...top];
  const more = rest.length - top.length;
  const search = f.search && (counts.size > FACET_TOP || fq)
    ? `<label class="fld fsearch"><span class="sr">${esc(f.title)} durchsuchen</span>
        <input class="inp sm" type="search" placeholder="${esc(f.title)} suchen" value="${esc(view.fq?.[f.key] ?? '')}" data-input="${ns}-fsearch" data-facet="${f.key}" data-fid="${ns}-fs-${f.key}"></label>`
    : '';
  const items = list.map((v) => `<li>${checkbox(chosen.has(v), `${ns}-facet`, f.label(v), {
    fid: `${ns}-f-${f.key}-${v}`, data: { facet: f.key, val: v }, visibleLabel: esc(f.label(v)), count: nf(counts.get(v) ?? 0),
  })}</li>`).join('');
  return `${f.hint ? `<p class="fhint">${esc(f.hint)}</p>` : ''}${search}
    <ul class="flist">${items || '<li class="muted">Kein Wert passt.</li>'}</ul>
    ${more > 0 ? `<button type="button" class="lnk" data-act="${ns}-fall" data-facet="${f.key}" data-fid="${ns}-fall-${f.key}">Alle ${nf(vals.length)} zeigen</button>` : ''}
    ${showAll && !fq && rest.length > FACET_TOP ? `<button type="button" class="lnk" data-act="${ns}-fall" data-facet="${f.key}" data-fid="${ns}-fall-${f.key}">Weniger zeigen</button>` : ''}`;
}

/* `compact`: the facets open below a «Filter» button (a list pane, or any width below 1100 px);
   otherwise they stand in a column beside the list. The search field is always visible. */
function facetColumn(ns, view, res, keys, { searchLabel = 'Suchen', searchHelp = '', placeholder = '', compact = false } = {}) {
  const active = keys.filter((k) => view.f[k]?.length).length;
  const open = view.narrowOpen;
  const searchField = `<div class="fld fq"><label for="${ns}-q">${searchLabel}</label>
      <div class="inpw">${icon('search', 16)}<input id="${ns}-q" class="inp" type="search" value="${esc(view.q)}" placeholder="${esc(placeholder)}" data-input="${ns}-q" data-fid="${ns}-q" aria-describedby="${ns}-qh" autocomplete="off"></div>
      <span class="hint" id="${ns}-qh">${searchHelp}</span></div>`;
  const toggle = `<button type="button" class="btn secondary ftog" aria-expanded="${open ? 'true' : 'false'}" aria-controls="${ns}-fcol" data-act="${ns}-narrow" data-fid="${ns}-narrow">${icon('filter', 16)}<span>Filter${active ? ` · ${active} aktiv` : ''}</span></button>`;
  const bands = keys.map((k) => {
    const f = facet(k);
    const has = (view.f[k] ?? []).length > 0;
    return band(`${ns}-f-${k}`, esc(f.title), facetSummary(view, f), facetBody(ns, view, res, f), { open: has, cls: cls('fband', has && 'has-choice') });
  }).join('');
  return `<div class="${cls('fbar', compact && 'compact')}">${searchField}${toggle}</div>
  <aside class="${cls('fcol', compact && 'compact', open && 'is-open')}" id="${ns}-fcol" aria-label="Filter">${bands}</aside>`;
}

function chipsRow(ns, view, keys, { extra = [], quiet = false } = {}) {
  const chips = [...extra];
  if (view.q) chips.push([`Suche: «${esc(view.q)}»`, 'q', '', `Suche «${view.q}» entfernen`]);
  for (const k of keys) {
    const f = facet(k);
    for (const v of view.f[k] ?? []) chips.push([`${esc(f.title)}: ${esc(f.label(v))}`, k, v, `Filter ${f.title}: ${f.label(v)} entfernen`]);
  }
  if (!chips.length) return quiet ? '' : '<p class="nofilter">Kein Filter aktiv.</p>';
  return `<div class="chips" role="group" aria-label="Aktive Filter">${chips.map(([t, k, v, aria]) =>
    `<button type="button" class="fchip" data-act="${ns}-chip" data-facet="${k}" data-val="${esc(v)}" data-fid="${ns}-chip-${k}-${esc(v)}" aria-label="${esc(aria)}"><span>${t}</span>${icon('close', 14)}</button>`).join('')}
    <button type="button" class="lnk" data-act="${ns}-reset" data-fid="${ns}-reset">Alle Filter zurücksetzen</button></div>`;
}

/* The windowed list: how many rows are loaded, and the line at its end that loads more. */
function windowOf(view, total) {
  view.shown = Math.min(Math.max(WINDOW, view.shown ?? WINDOW), Math.max(WINDOW, total));
  return Math.min(view.shown, total);
}
/* A jump past the loaded rows (End, PageDown, an arrow at the edge) loads the rows at the target, as
   the product's virtual DataTable does (useVirtualPlaces.ts: the target row comes into view and takes
   the focus; pagedList.ts: the places in between stay empty). Here the first `shown` rows stay, the
   rows from `tailFrom` to the end come after a row that says how many lie between. `sig` names the
   filter the tail belongs to: another filter starts at the top again. */
function spanOf(view, total, sig) {
  const n = windowOf(view, total);
  const from = view.tailSig === sig && view.tailFrom > n && view.tailFrom < total ? view.tailFrom : null;
  return { n, from, total };
}
function drawSpan(list, span, row, gap) {
  const head = list.slice(0, span.n).map((x, i) => row(x, i)).join('');
  if (span.from === null) return head;
  return head + gap(span.from - span.n, span) + list.slice(span.from).map((x, k) => row(x, span.from + k)).join('');
}
function wireSpan(ns, get, sig, total) {
  /* `t`: the index the keys want. Near the loaded rows one block more; else the end block. */
  ACT[`${ns}-reach`] = ({ t }) => {
    const v = get(); const all = total(); const sp = spanOf(v, all, sig());
    const end = sp.from ?? all;
    if (t < sp.n || t >= end) return;
    if (t < sp.n + 10) v.shown = sp.n + WINDOW;
    else if (sp.from !== null && t >= sp.from - 10) v.tailFrom = Math.max(sp.n, sp.from - WINDOW);
    else { v.tailSig = sig(); v.tailFrom = Math.max(sp.n, Math.min(t, all - WINDOW)); }
    if (v.tailFrom !== undefined && v.tailFrom <= v.shown && v.tailSig === sig()) { v.shown = all; v.tailFrom = undefined; }
    render();
  };
  ACT[`${ns}-gap`] = () => { const v = get(); v.shown += WINDOW; if (v.tailFrom <= v.shown) { v.shown = total(); v.tailFrom = undefined; } ui.fallbackFocus = `[data-fid="${ns}-gapbtn"], [data-fid="${ns}-more"]`; render(); };
}
const gapText = (k, sp, word) => `<span><b>${nf(k)} ${word} dazwischen sind nicht geladen</b> (Zeilen ${nf(sp.n + 1)} bis ${nf(sp.from)} von ${nf(sp.total)}).</span>`;
function gapBtn(ns) { return `<button type="button" class="btn ghost sm" data-act="${ns}-gap" data-fid="${ns}-gapbtn"><span>Weitere ${nf(WINDOW)} laden</span></button>`; }
function moreRow(ns, shownN, total, span) {
  if (span && span.from !== null) return `<p class="more done">Geladen: Zeilen 1 bis ${nf(span.n)} und ${nf(span.from + 1)} bis ${nf(total)} von ${nf(total)}.</p>`;
  if (total <= WINDOW) return '';
  if (shownN >= total) return `<p class="more done">Alle ${nf(total)} geladen.</p>`;
  return `<p class="more" data-more="${ns}">${nf(shownN)} von ${nf(total)} geladen · weitere laden beim Scrollen</p>`;
}

/* Wires the shared filter actions of one view. `changed()` runs after a filter change. */
function wireFilters(ns, get, changed) {
  INP[`${ns}-q`] = (v) => { get().q = v.trim(); changed(); };
  INP[`${ns}-fsearch`] = (v, el) => { const w = get(); w.fq = w.fq ?? {}; w.fq[el.dataset.facet] = v; render(); };
  CHG[`${ns}-facet`] = (on, el) => {
    const w = get();
    const k = el.dataset.facet;
    const v = el.dataset.val;
    const cur = new Set(w.f[k] ?? []);
    if (on) cur.add(v); else cur.delete(v);
    w.f[k] = [...cur];
    ui.open = ui.open ?? {};
    ui.open[`${ns}-f-${k}`] = true;
    changed();
  };
  ACT[`${ns}-fall`] = (d) => { const w = get(); w.fall = w.fall ?? {}; w.fall[d.facet] = !w.fall[d.facet]; render(); };
  ACT[`${ns}-chip`] = (d) => {
    const w = get();
    if (d.facet === 'q') w.q = '';
    else if (d.facet === 'only') w.only = null;
    else w.f[d.facet] = (w.f[d.facet] ?? []).filter((x) => x !== d.val);
    ui.fallbackFocus = `[data-fid="${ns}-reset"], [data-fid="${ns}-q"]`;
    changed();
  };
  ACT[`${ns}-reset`] = () => {
    const w = get();
    w.q = '';
    w.only = null;
    for (const k of Object.keys(w.f)) w.f[k] = [];
    w.fq = {};
    ui.fallbackFocus = `[data-fid="${ns}-q"]`;
    changed();
  };
  ACT[`${ns}-narrow`] = () => { const w = get(); w.narrowOpen = !w.narrowOpen; render(); };
  ACT[`${ns}-more`] = () => { const w = get(); w.shown = (w.shown ?? WINDOW) + WINDOW; soon(); };
}

/* Rows load while the end of a list comes into view (and when the arrow keys reach it). */
const moreObserver = new IntersectionObserver((entries) => {
  for (const e of entries) if (e.isIntersecting) ACT[`${e.target.dataset.more}-more`]?.();
}, { rootMargin: '0px 0px 300px 0px' });
function watchMore() {
  moreObserver.disconnect();
  document.querySelectorAll('[data-more]').forEach((el) => moreObserver.observe(el));
}
