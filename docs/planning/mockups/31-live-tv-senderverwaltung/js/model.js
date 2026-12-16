/* Domain helpers over the state: effective on, filters with facet counts, selection across pages,
   the actions on channels and groups, the preparation of freshly taken channels («Unterwegs»). */
'use strict';

const src = (id) => S.sources.find((s) => s.id === id);
const vgroup = (id) => S.vgroups.find((g) => g.id === id);
const sgroupOf = (c) => S.offers[c.src].sgroups[Number(c.sg.split(':')[1])];
const shown = (c) => c.own || c.name;
const mine = () => S.channels.filter((c) => c.taken);
const bump = () => { S.ver = (S.ver ?? 0) + 1; };

function hiddenOnly(c) {
  return c.vgroups.length > 0 && c.vgroups.every((id) => vgroup(id)?.hidden);
}
function effOn(c) {
  return c.enabled && !c.missing && !c.unplayable && !hiddenOnly(c);
}
function guideKind(c) {
  if (c.guide === 'loading') return 'loading';
  if (c.guide === 'auto' || c.guide === 'manual') return 'mapped';
  if (c.guide === 'suggest') return 'suggest';
  return 'none';
}

/* ---------- search: several words, «-wort» excludes ---------- */
function parseQuery(q) {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  return { inc: words.filter((w) => !w.startsWith('-')), exc: words.filter((w) => w.startsWith('-') && w.length > 1).map((w) => w.slice(1)) };
}
function matchQuery(hay, pq) {
  for (const w of pq.inc) if (!hay.includes(w)) return false;
  for (const w of pq.exc) if (hay.includes(w)) return false;
  return true;
}

/* ---------- facets of «Sender» ---------- */
const STATE_LABEL = { on: 'Wirksam an', off: 'Ausgeschaltet', hidden: 'Gruppe ausgeblendet', missing: 'Fehlt in der Quelle', unplayable: 'Nicht abspielbar' };
const GUIDE_LABEL = { mapped: 'Zugeordnet', suggest: 'Mit Vorschlag', none: 'Ohne Programmdaten', loading: 'Wird geladen' };
const LOGO_LABEL = { da: 'Logo da', kommt: 'Logo wird geholt', fehlt: 'Ohne Logo' };
const QUAL_LABEL = { '4K': '4K / UHD', FHD: 'FHD', HD: 'HD', SD: 'SD', HEVC: 'HEVC', '': 'Ohne Angabe' };

function channelState(c) {
  if (c.missing) return 'missing';
  if (c.unplayable) return 'unplayable';
  if (!c.enabled) return 'off';
  if (hiddenOnly(c)) return 'hidden';
  return 'on';
}

/* Each facet: how to read a channel's values and how to name a value. */
const FACETS = [
  { key: 'src', title: 'Quelle', vals: (c) => [c.src], label: (v) => src(v)?.name ?? v },
  { key: 'sg', title: 'Gruppe der Quelle', vals: (c) => [c.sg], label: (v) => { const [s, i] = v.split(':'); return S.offers[s].sgroups[Number(i)].name; }, search: true },
  { key: 'vg', title: 'Zuschauergruppe', vals: (c) => (c.vgroups.length ? c.vgroups.map(String) : ['none']), label: (v) => (v === 'none' ? 'In keiner Gruppe' : vgroup(Number(v))?.name ?? '?'), search: true },
  { key: 'state', title: 'Zustand', vals: (c) => [channelState(c)], label: (v) => STATE_LABEL[v], order: Object.keys(STATE_LABEL) },
  { key: 'guide', title: 'Programmdaten', vals: (c) => [guideKind(c)], label: (v) => GUIDE_LABEL[v], order: Object.keys(GUIDE_LABEL) },
  { key: 'logo', title: 'Logo', vals: (c) => [c.logo], label: (v) => LOGO_LABEL[v], order: Object.keys(LOGO_LABEL) },
  { key: 'warm', title: 'Bereithalten', vals: (c) => [c.keepWarm ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Bereitgehalten' : 'Nicht bereitgehalten'), order: ['yes', 'no'] },
  { key: 'prefix', title: 'Präfix im Namen', vals: (c) => [c.prefix], label: (v) => (v ? `«${v}»` : 'Ohne Präfix'), hint: 'Der Server liest es vorne im Namen, etwa «DE:» oder «UK |».' },
  { key: 'quality', title: 'Qualität im Namen', vals: (c) => [c.quality], label: (v) => QUAL_LABEL[v], order: Object.keys(QUAL_LABEL), hint: 'HD, FHD, 4K, SD, HEVC am Ende des Namens.' },
  { key: 'backup', title: 'Ersatzsender', vals: (c) => [c.backup ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Nur Ersatzsender' : 'Ohne Ersatzsender'), order: ['no', 'yes'], hint: 'Namen mit «backup», «+1» oder «ALT».' },
];
const facet = (k) => FACETS.find((f) => f.key === k);

function hayOf(c) {
  const sg = sgroupOf(c).name;
  const vg = c.vgroups.map((id) => vgroup(id)?.name ?? '').join(' ');
  return `${c.name} ${c.own} ${sg} ${vg}`.toLowerCase();
}

/* Filters `pool` by query and facet choices; counts every facet's values (each without its own choice). */
let filterCache = { key: '', res: null };
function runFilter(pool, view, poolKey) {
  const key = `${poolKey}|${S.ver ?? 0}|${view.q}|${JSON.stringify(view.f)}`;
  if (filterCache.key === key) return filterCache.res;
  const pq = parseQuery(view.q);
  const active = FACETS.filter((f) => view.f[f.key]?.length);
  const sets = Object.fromEntries(active.map((f) => [f.key, new Set(view.f[f.key])]));
  const counts = Object.fromEntries(FACETS.map((f) => [f.key, new Map()]));
  const hits = [];
  const q = pq.inc.length || pq.exc.length;
  for (const c of pool) {
    if (q && !matchQuery(hayOf(c), pq)) continue;
    let fails = 0;
    let failed = null;
    const vals = {};
    for (const f of FACETS) vals[f.key] = f.vals(c);
    for (const f of active) {
      if (!vals[f.key].some((v) => sets[f.key].has(v))) { fails += 1; failed = f.key; if (fails > 1) break; }
    }
    if (fails > 1) continue;
    for (const f of FACETS) {
      if (fails === 1 && failed !== f.key) continue;
      const m = counts[f.key];
      for (const v of vals[f.key]) m.set(v, (m.get(v) ?? 0) + 1);
    }
    if (fails === 0) hits.push(c);
  }
  const res = { hits, counts };
  filterCache = { key, res };
  return res;
}

/* ---------- selection across pages ---------- */
function newSel() { return { all: false, ids: new Set(), except: new Set() }; }
function selCount(sel, hits) { return sel.all ? hits.length - sel.except.size : sel.ids.size; }
function isSel(sel, id) { return sel.all ? !sel.except.has(id) : sel.ids.has(id); }
function setSel(sel, id, on) {
  if (sel.all) { if (on) sel.except.delete(id); else sel.except.add(id); }
  else if (on) sel.ids.add(id); else sel.ids.delete(id);
}
function selIds(sel, hits) { return sel.all ? hits.filter((c) => !sel.except.has(c.id)).map((c) => c.id) : [...sel.ids]; }

/* ---------- numbers ---------- */
function takenNumbers() { return new Set(mine().map((c) => c.number).filter((n) => n != null)); }
function nextFree(from = 1) {
  const used = takenNumbers();
  let n = from;
  while (used.has(n)) n += 1;
  return n;
}
function lastNumber() { return Math.max(0, ...mine().map((c) => c.number ?? 0)); }

/* ---------- taking and giving back ---------- */
function takeChannel(c, { number, groupId }) {
  c.taken = true;
  c.enabled = true;
  c.number = number;
  if (groupId && !c.vgroups.includes(groupId)) c.vgroups.push(groupId);
  c.logo = c.srcLogo ? 'kommt' : 'fehlt';
  c.guide = 'loading';
  c.guideSrc = null;
}
function untakeChannel(c) {
  c.taken = false;
  c.number = null;
  c.vgroups = [];
  c.keepWarm = false;
  c.logo = 'fehlt';
  c.guide = 'none';
  c.watched = '';
}
/* Viewer groups a source brought that are empty now go (own groups stay, even when empty). */
function dropEmptySourceGroups() {
  const used = new Set();
  for (const c of S.channels) if (c.taken) for (const id of c.vgroups) used.add(id);
  const before = S.vgroups.length;
  S.vgroups = S.vgroups.filter((g) => g.origin === null || used.has(g.id));
  return before - S.vgroups.length;
}
function emptyAfterRemoval(ids) {
  const removing = new Set(ids);
  const used = new Set();
  for (const c of S.channels) if (c.taken && !removing.has(c.id)) for (const id of c.vgroups) used.add(id);
  return S.vgroups.filter((g) => g.origin !== null && !used.has(g.id));
}

/* ---------- «Unterwegs»: logos and programme data of freshly taken channels ---------- */
function startPrep(ids, guideId) {
  const list = ids.map((id) => S.byId.get(id));
  S.prep = {
    kind: 'new',
    ids,
    logosTotal: list.filter((c) => c.srcLogo).length,
    logosDone: 0,
    noLogo: list.filter((c) => !c.srcLogo).length,
    guide: { id: guideId, state: 'queued', pct: 0 },
  };
  const g = S.guideSources.find((x) => x.id === guideId);
  if (g && g.state !== 'running') { g.state = 'queued'; g.pct = 0; }
}
function finishGuideFor(ids, guideId) {
  for (const id of ids) {
    const c = S.byId.get(id);
    if (!c?.taken || c.guide !== 'loading') continue;
    if (c.alpine) { c.guide = 'none'; c.guideSrc = null; continue; }
    if (c.epgId) { c.guide = (c.id % 5 === 0) ? 'suggest' : 'auto'; c.guideSrc = guideId; } else { c.guide = 'none'; }
  }
}
function prepTick() {
  let changed = false;
  const p = S.prep;
  if (p?.kind === 'legacy') {
    p.logosDone = Math.min(p.logosTotal, p.logosDone + 21);
    const el = document.getElementById('prep-legacy-n');
    if (el) el.textContent = nf(p.logosDone);
    const bar = document.getElementById('prep-legacy-bar');
    if (bar) bar.style.width = `${(p.logosDone / p.logosTotal) * 100}%`;
  }
  if (p?.kind === 'new') {
    if (p.logosDone < p.logosTotal) {
      p.logosDone += 1;
      const next = p.ids.map((id) => S.byId.get(id)).find((c) => c.logo === 'kommt');
      if (next) next.logo = 'da';
      changed = true;
    }
    const g = S.guideSources.find((x) => x.id === p.guide.id);
    if (p.guide.state === 'queued') { p.guide.state = 'running'; if (g) g.state = 'running'; changed = true; }
    else if (p.guide.state === 'running') {
      p.guide.pct = Math.min(100, p.guide.pct + 9);
      if (g) g.pct = p.guide.pct;
      if (p.guide.pct >= 100) {
        p.guide.state = 'done';
        if (g) { g.state = 'ok'; g.last = 'gerade eben'; g.pct = 0; }
        finishGuideFor(p.ids, p.guide.id);
      }
      changed = true;
    }
    if (p.logosDone >= p.logosTotal && p.guide.state === 'done') { p.doneAt = p.doneAt ?? Date.now(); }
  }
  // Programme sources loaded one by one.
  for (const g of S.guideSources) {
    if (g.state === 'running' && !(p?.kind === 'new' && p.guide.id === g.id && p.guide.state !== 'done')) {
      g.pct = Math.min(100, g.pct + 12);
      if (g.pct >= 100) {
        if (g.failNext) { g.state = 'failed'; g.error = 'Zeitüberschreitung beim Laden'; g.failNext = false; }
        else { g.state = 'ok'; g.last = 'gerade eben'; g.error = ''; if (g.id === 'ps' && !g.programmes) g.programmes = 1880; }
        g.pct = 0;
        if (g.state === 'ok') applyGuideSource(g.id, true);
      }
      changed = true;
    } else if (g.state === 'queued' && !S.guideSources.some((x) => x.state === 'running')) {
      g.state = 'running'; changed = true;
    }
  }
  if (changed) { bump(); soon(); }
}

/* After a programme source loaded: channels that were waiting on it get their mapping. */
function applyGuideSource(id, silent) {
  const waiting = S.channels.filter((c) => c.taken && c.pendingGuide === id);
  for (const c of waiting) {
    delete c.pendingGuide;
    if (id === 'ps' && c.alpine) {
      const i = sgroupOf(c).channels.indexOf(c);
      c.guide = [8].includes(i) ? 'none' : [6, 10].includes(i) ? 'suggest' : 'auto';
      c.guideSrc = c.guide === 'none' ? null : 'ps';
    } else {
      c.guide = c.epgId ? 'auto' : 'suggest';
      c.guideSrc = id;
    }
  }
  if (waiting.length && !silent) toast(`${pl(waiting.length, 'Sender hat', 'Sender haben')} Programmdaten bekommen.`);
  if (waiting.length && silent) {
    const g = S.guideSources.find((x) => x.id === id);
    const ok = waiting.filter((c) => c.guide !== 'none').length;
    toast(`«${esc(g.name)}» ist geladen: ${nf(ok)} von ${nf(waiting.length)} Sendern haben Programmdaten.`, 'ok');
  }
}

/* Giving back ends the fetching for those channels: the old logo run shrinks to what is still taken. */
function endLegacyPrep() {
  const p = S.prep;
  if (p?.kind !== 'legacy') return;
  const total = S.offers.nord.channels.filter((c) => c.taken && c.srcLogo).length;
  if (total < 2000) S.prep = null;
  else p.logosTotal = total;
}
