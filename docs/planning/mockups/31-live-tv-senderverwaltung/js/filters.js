/* The filter column (facets with counts), the chips of the active filters and the pager. Used by
   «Sender» and by the offer of a source. `ns` names the view (`sd`, `of`). */
'use strict';

const FACET_TOP = 8;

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

function facetColumn(ns, view, res, keys, { searchLabel = 'Suchen', searchHelp = '' } = {}) {
  const active = keys.filter((k) => view.f[k]?.length).length + (view.q ? 1 : 0);
  const open = view.narrowOpen;
  return `<div class="fcol-toggle"><button type="button" class="btn secondary sm" aria-expanded="${open ? 'true' : 'false'}" aria-controls="${ns}-fcol" data-act="${ns}-narrow" data-fid="${ns}-narrow">${icon('filter', 16)}<span>Filter${active ? ` · ${active} aktiv` : ''}</span></button></div>
  <aside class="${cls('fcol', open && 'is-open')}" id="${ns}-fcol" aria-label="Filter">
    <div class="fld"><label for="${ns}-q">${searchLabel}</label>
      <div class="inpw">${icon('search', 16)}<input id="${ns}-q" class="inp" type="search" value="${esc(view.q)}" data-input="${ns}-q" data-fid="${ns}-q" aria-describedby="${ns}-qh" autocomplete="off"></div>
      <span class="hint" id="${ns}-qh">${searchHelp}</span></div>
    ${keys.map((k) => {
      const f = facet(k);
      const has = (view.f[k] ?? []).length > 0;
      return band(`${ns}-f-${k}`, esc(f.title), facetSummary(view, f), facetBody(ns, view, res, f), { open: has, cls: cls('fband', has && 'has-choice') });
    }).join('')}
  </aside>`;
}

function chipsRow(ns, view, keys) {
  const chips = [];
  if (view.q) chips.push([`Suche: «${esc(view.q)}»`, 'q', '', `Suche «${view.q}» entfernen`]);
  for (const k of keys) {
    const f = facet(k);
    for (const v of view.f[k] ?? []) chips.push([`${esc(f.title)}: ${esc(f.label(v))}`, k, v, `Filter ${f.title}: ${f.label(v)} entfernen`]);
  }
  if (!chips.length) return '<p class="nofilter">Kein Filter aktiv.</p>';
  return `<div class="chips" role="group" aria-label="Aktive Filter">${chips.map(([t, k, v, aria]) =>
    `<button type="button" class="fchip" data-act="${ns}-chip" data-facet="${k}" data-val="${esc(v)}" data-fid="${ns}-chip-${k}-${esc(v)}" aria-label="${esc(aria)}"><span>${t}</span>${icon('close', 14)}</button>`).join('')}
    <button type="button" class="lnk" data-act="${ns}-reset" data-fid="${ns}-reset">Alle Filter zurücksetzen</button></div>`;
}

function pager(ns, page, pages, size, total) {
  if (total === 0) return '';
  const from = (page - 1) * size + 1;
  const to = Math.min(total, page * size);
  return `<nav class="pager" aria-label="Seiten">
    <span class="pinfo">${nf(from)}–${nf(to)} von ${nf(total)} · Seite ${nf(page)} von ${nf(pages)}</span>
    <span class="pbtns">
      ${btn('Erste', `${ns}-page`, { data: { to: 1 }, fid: `${ns}-p-first`, disabled: page <= 1, aria: 'Erste Seite' })}
      ${btn('Zurück', `${ns}-page`, { data: { to: page - 1 }, fid: `${ns}-p-prev`, disabled: page <= 1, aria: 'Vorherige Seite' })}
      ${btn('Weiter', `${ns}-page`, { data: { to: page + 1 }, fid: `${ns}-p-next`, disabled: page >= pages, aria: 'Nächste Seite' })}
      ${btn('Letzte', `${ns}-page`, { data: { to: pages }, fid: `${ns}-p-last`, disabled: page >= pages, aria: 'Letzte Seite' })}
    </span>
    <label class="psize"><span>Pro Seite</span><select class="sel sm" data-change="${ns}-size" data-fid="${ns}-size">
      ${[25, 50, 100, 200].map((n) => `<option value="${n}"${n === size ? ' selected' : ''}>${n}</option>`).join('')}</select></label>
  </nav>`;
}

/* Wires the shared filter actions of one view. `get()` returns the view object; `changed()` runs
   after a filter change (selection reset, page 1). */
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
    else w.f[d.facet] = (w.f[d.facet] ?? []).filter((x) => x !== d.val);
    ui.fallbackFocus = `[data-fid="${ns}-reset"], [data-fid="${ns}-q"]`;
    changed();
  };
  ACT[`${ns}-reset`] = () => {
    const w = get();
    w.q = '';
    for (const k of Object.keys(w.f)) w.f[k] = [];
    w.fq = {};
    ui.fallbackFocus = `[data-fid="${ns}-q"]`;
    changed();
  };
  ACT[`${ns}-narrow`] = () => { const w = get(); w.narrowOpen = !w.narrowOpen; render(); };
  ACT[`${ns}-page`] = (d) => { get().page = Number(d.to); render(); document.querySelector(`[data-results="${ns}"]`)?.scrollIntoView({ block: 'start' }); };
  CHG[`${ns}-size`] = (v) => { const w = get(); w.size = Number(v); w.page = 1; render(); };
}
