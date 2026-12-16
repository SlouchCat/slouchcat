/* Domain helpers over the state: effective on, filters with facet counts (one model for «Sender» and
   the source's list), selection by filter, the actions on channels and groups, the preparation of
   channels that came into the Angebot («Unterwegs»). Words as in Radio: a channel is «im Angebot»;
   in the source's list it is «markiert»; a whole group is «gewählt»; «Übernehmen» commits. */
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

/* ---------- programme data: the product's states of a mapping (concept 13.3, item 5) ---------- */
const GUIDE_LABEL = {
  id: 'Aus Kennung', name: 'Aus Namen', manual: 'Von Hand', stale: 'Veraltet', suggest: 'Mit Vorschlag', none: 'Keine', loading: 'Wird geladen',
};
const MAPPED = ['id', 'name', 'manual'];
const guideKind = (c) => (GUIDE_LABEL[c.guide] ? c.guide : 'none');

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

/* ---------- the draft of a source's list (marks and chosen groups, not yet taken over) ---------- */
const des = (c) => (ui.of.pend.has(c.id) ? ui.of.pend.get(c.id) : c.taken);
const desFollow = (sg) => (ui.of.follow.has(sg.id) ? ui.of.follow.get(sg.id) : sg.follow);
/* A channel's mark: 'in' marked, 'ex' left out of a chosen group, 'out' not marked. */
function markOf(c) {
  if (des(c)) return 'in';
  return desFollow(sgroupOf(c)) ? 'ex' : 'out';
}
const changedOf = (c) => des(c) !== c.taken || desFollow(sgroupOf(c)) !== sgroupOf(c).follow;

/* ---------- facets: one list for «Sender» (sd) and the source's list (of) ---------- */
const STATE_LABEL = { on: 'Wirksam an', off: 'Ausgeschaltet', hidden: 'Gruppe ausgeblendet', missing: 'Fehlt in der Quelle', unplayable: 'Nicht abspielbar' };
const LOGO_LABEL = { da: 'Logo da', kommt: 'Logo wird geholt', fehlt: 'Ohne Logo' };
const QUAL_LABEL = { '4K': '4K / UHD', FHD: 'FHD', HD: 'HD', SD: 'SD', HEVC: 'HEVC', '': 'Ohne Angabe' };
const MARK_LABEL = { in: 'Markiert', ex: 'Ausgenommen aus gewählter Gruppe', out: 'Nicht markiert' };

function channelState(c) {
  if (c.missing) return 'missing';
  if (c.unplayable) return 'unplayable';
  if (!c.enabled) return 'off';
  if (hiddenOnly(c)) return 'hidden';
  return 'on';
}

const FACETS = [
  { key: 'src', title: 'Quelle', vals: (c) => [c.src], label: (v) => src(v)?.name ?? v },
  { key: 'sg', title: 'Gruppe der Quelle', vals: (c) => [c.sg], label: (v) => { const [s, i] = v.split(':'); return S.offers[s].sgroups[Number(i)].name; }, search: true },
  { key: 'vg', title: 'Gruppe', vals: (c) => (c.vgroups.length ? c.vgroups.map(String) : ['none']), label: (v) => (v === 'none' ? 'In keiner Gruppe' : vgroup(Number(v))?.name ?? '?'), search: true },
  { key: 'state', title: 'Zustand', vals: (c) => [channelState(c)], label: (v) => STATE_LABEL[v], order: Object.keys(STATE_LABEL) },
  { key: 'guide', title: 'Programmdaten', vals: (c) => [guideKind(c)], label: (v) => GUIDE_LABEL[v], order: Object.keys(GUIDE_LABEL) },
  { key: 'logo', title: 'Logo', vals: (c) => [c.logo], label: (v) => LOGO_LABEL[v], order: Object.keys(LOGO_LABEL) },
  { key: 'warm', title: 'Bereithalten', vals: (c) => [c.keepWarm ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Bereitgehalten' : 'Nicht bereitgehalten'), order: ['yes', 'no'] },
  { key: 'prefix', title: 'Präfix im Namen', vals: (c) => [c.prefix], label: (v) => (v ? `«${v}»` : 'Ohne Präfix'), hint: 'Der Server liest es vorne im Namen, etwa «DE:» oder «UK |».' },
  { key: 'quality', title: 'Qualität im Namen', vals: (c) => [c.quality], label: (v) => QUAL_LABEL[v], order: Object.keys(QUAL_LABEL), hint: 'HD, FHD, 4K, SD, HEVC am Ende des Namens.' },
  { key: 'backup', title: 'Ersatzsender', vals: (c) => [c.backup ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Nur Ersatzsender' : 'Ohne Ersatzsender'), order: ['no', 'yes'], hint: 'Namen mit «backup», «+1» oder «ALT».' },
  // the source's list
  { key: 'mark', title: 'Markierung', vals: (c) => [markOf(c)], label: (v) => MARK_LABEL[v], order: ['in', 'ex', 'out'] },
  { key: 'chg', title: 'Entwurf', vals: (c) => [changedOf(c) ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Geändert, nicht übernommen' : 'Unverändert'), order: ['yes', 'no'] },
  { key: 'isnew', title: 'Neu', vals: (c) => [c.isNew ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Ja, seit einem Abgleich' : 'Nein, schon bekannt'), order: ['yes', 'no'], hint: '«Neu» bleibt, bis du den Sender markierst oder «Nicht mehr als neu zeigen» wählst.' },
  { key: 'slogo', title: 'Logo in der Quelle', vals: (c) => [c.srcLogo ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Liefert ein Logo' : 'Ohne Logo'), order: ['yes', 'no'] },
  { key: 'epg', title: 'Programmkennung', vals: (c) => [c.epgId ? 'yes' : 'no'], label: (v) => (v === 'yes' ? 'Vorhanden' : 'Fehlt'), order: ['yes', 'no'], hint: 'Mit Kennung findet der Server die Programmdaten sicher.' },
];
const facet = (k) => FACETS.find((f) => f.key === k);

function hayOf(c) {
  const sg = sgroupOf(c).name;
  const vg = c.vgroups.map((id) => vgroup(id)?.name ?? '').join(' ');
  return `${c.name} ${c.own} ${sg} ${vg}`.toLowerCase();
}

/* Filters `pool` by query and the facets `keys`; counts every facet's values (each without its own
   choice), so a count says what choosing that value would show. */
const filterCache = new Map();
function runFilter(pool, view, poolKey, keys) {
  const key = `${poolKey}|${S.ver ?? 0}|${ui.of.dv ?? 0}|${view.q}|${JSON.stringify(view.f)}`;
  const hit = filterCache.get(poolKey);
  if (hit?.key === key) return hit.res;
  const facets = keys.map(facet);
  const pq = parseQuery(view.q);
  const active = facets.filter((f) => view.f[f.key]?.length);
  const sets = Object.fromEntries(active.map((f) => [f.key, new Set(view.f[f.key])]));
  const counts = Object.fromEntries(facets.map((f) => [f.key, new Map()]));
  const hits = [];
  const q = pq.inc.length || pq.exc.length;
  for (const c of pool) {
    if (q && !matchQuery(hayOf(c), pq)) continue;
    let fails = 0;
    let failed = null;
    const vals = {};
    for (const f of facets) vals[f.key] = f.vals(c);
    for (const f of active) {
      if (!vals[f.key].some((v) => sets[f.key].has(v))) { fails += 1; failed = f.key; if (fails > 1) break; }
    }
    if (fails > 1) continue;
    for (const f of facets) {
      if (fails === 1 && failed !== f.key) continue;
      const m = counts[f.key];
      for (const v of vals[f.key]) m.set(v, (m.get(v) ?? 0) + 1);
    }
    if (fails === 0) hits.push(c);
  }
  const res = { hits, counts };
  filterCache.set(poolKey, { key, res });
  return res;
}

/* ---------- selection: a list of ids, or «all hits of this filter, except these» ---------- */
function newSel() { return { all: false, ids: new Set(), except: new Set() }; }
function selCount(sel, hits) { return sel.all ? hits.length - sel.except.size : sel.ids.size; }
function isSel(sel, id) { return sel.all ? !sel.except.has(id) : sel.ids.has(id); }
function setSel(sel, id, on) {
  if (sel.all) { if (on) sel.except.delete(id); else sel.except.add(id); }
  else if (on) sel.ids.add(id); else sel.ids.delete(id);
}
function selIds(sel, hits) { return sel.all ? hits.filter((c) => !sel.except.has(c.id)).map((c) => c.id) : [...sel.ids]; }
/* After a filter change: keep what still matches, say how many fell out (on screen, not only aloud). */
function keepMatching(sel, oldIds, newHits) {
  const now = new Set(newHits.map((x) => x.id));
  const before = sel.all ? oldIds.filter((id) => !sel.except.has(id)) : [...sel.ids];
  const keep = before.filter((id) => now.has(id));
  return { sel: { all: false, ids: new Set(keep), except: new Set() }, dropped: before.length - keep.length, kept: keep.length };
}

/* ---------- numbers ---------- */
function takenNumbers() { return new Set(mine().map((c) => c.number).filter((n) => n != null)); }
function nextFree(from = 1) {
  const used = takenNumbers();
  let n = from;
  while (used.has(n)) n += 1;
  return n;
}
function lastNumber() { return Math.max(0, ...mine().map((c) => c.number ?? 0)); }

/* ---------- into the Angebot and out of it ---------- */
function takeChannel(c, { number, groupId }) {
  c.taken = true;
  c.enabled = true;
  c.isNew = false;
  c.number = number;
  if (groupId && !c.vgroups.includes(groupId)) c.vgroups.push(groupId);
  c.logo = c.srcLogo ? 'kommt' : 'fehlt';
  if (c.keptGuide) { c.guide = 'manual'; c.guideSrc = c.keptGuide; c.keptGuide = null; } else { c.guide = 'loading'; c.guideSrc = null; }
}
/* Lost: number, place in groups, Bereithalten. Kept: own name and a confirmed mapping. */
function untakeChannel(c) {
  c.taken = false;
  c.number = null;
  c.vgroups = [];
  c.keepWarm = false;
  c.logo = 'fehlt';
  c.keptGuide = c.guide === 'manual' ? c.guideSrc : null;
  c.guide = 'none';
  c.watched = '';
}
/* Groups a source brought that are empty now go (own groups stay, even when empty). */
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

/* What leaving the Angebot costs, in words for the dialogs (who watches, what is lost, what stays). */
function removalFacts(list, { followOf = (sg) => sg.follow } = {}) {
  const ids = new Set(list.map((c) => c.id));
  const watched = list.filter((c) => c.watched && c.enabled);
  const numbered = list.filter((c) => c.number != null);
  const own = new Map();
  for (const c of list) for (const g of c.vgroups) { const vg = vgroup(g); if (vg && vg.origin === null) own.set(vg.name, (own.get(vg.name) ?? 0) + 1); }
  const warm = list.filter((c) => c.keepWarm).length;
  const named = list.filter((c) => c.own).length;
  const confirmed = list.filter((c) => c.guide === 'manual').length;
  const empty = emptyAfterRemoval([...ids]);
  const exGroups = new Map();
  for (const c of list) { const sg = sgroupOf(c); if (followOf(sg)) exGroups.set(sg.name, (exGroups.get(sg.name) ?? 0) + 1); }
  const stays = new Map();
  const srcIds = new Set(list.map((c) => c.src));
  for (const c of S.channels) if (c.taken && !ids.has(c.id) && srcIds.has(c.src)) { const k = `${src(c.src).name}|${sgroupOf(c).name}`; stays.set(k, (stays.get(k) ?? 0) + 1); }
  const stayN = [...stays.values()].reduce((a, b) => a + b, 0);
  const stayTop = [...stays.entries()].sort((a, b) => b[1] - a[1]).slice(0, 3).map(([k, n]) => `${esc(k.split('|')[1])} (${nf(n)})`);
  const nums = numbered.map((c) => c.number).sort((a, b) => a - b);
  return `<div class="facts2">
    ${watched.length ? `<div class="fact bad"><b>Gerade geschaut</b><ul class="plain">${watched.slice(0, 4).map((c) => `<li>${esc(c.watched.replace(/ \(.*\)$/, ''))} schaut gerade «${esc(shown(c))}» (Nr. ${c.number}). Das Bild stoppt innert Sekunden${c.watched.includes('(') ? ` auf «${esc(c.watched.match(/\((.*)\)/)[1])}»` : ''}.</li>`).join('')}</ul></div>` : ''}
    <div class="fact"><b>Geht verloren</b><ul class="plain">
      ${numbered.length ? `<li>${numbered.length === 1 ? `Die Nummer ${nums[0]} wird frei.` : `${nf(numbered.length)} Nummern zwischen ${nums[0]} und ${nums[nums.length - 1]} werden frei.`}</li>` : ''}
      ${own.size ? `<li>Der Platz in eigenen Gruppen: ${[...own.entries()].slice(0, 3).map(([n, k]) => `${nf(k)} in «${esc(n)}»`).join(', ')}.</li>` : ''}
      ${warm ? `<li>Bereithalten für ${pl(warm, 'Sender', 'Sender')}.</li>` : ''}
      ${empty.length ? `<li>${pl(empty.length, 'Gruppe, die aus der Quelle entstanden ist und leer wird, fällt', 'Gruppen, die aus der Quelle entstanden sind und leer werden, fallen')} weg${empty.length <= 3 ? `: ${empty.map((g) => `«${esc(g.name)}»`).join(', ')}` : ''}. Eigene Gruppen bleiben, auch leer.</li>` : ''}
      <li>Logos und Programmdaten holt der Server für sie nicht mehr.</li></ul></div>
    <div class="fact"><b>Bleibt gespeichert</b><ul class="plain"><li>${named || confirmed ? `${named ? `${pl(named, 'eigener Name', 'eigene Namen')}` : ''}${named && confirmed ? ' und ' : ''}${confirmed ? `${pl(confirmed, 'bestätigte Zuordnung', 'bestätigte Zuordnungen')} der Programmdaten` : ''}, falls du sie wieder markierst.` : 'Eigene Namen und bestätigte Programmdaten, falls du sie wieder markierst.'}</li>
      <li>Die Sender selbst stehen weiter in der Senderliste ihrer Quelle.</li>
      ${exGroups.size ? `<li>${[...exGroups.keys()].slice(0, 2).map((n) => `«${esc(n)}»`).join(', ')}${exGroups.size > 2 ? ` und ${nf(exGroups.size - 2)} weitere` : ''} ${exGroups.size === 1 ? 'bleibt' : 'bleiben'} gewählt; diese Sender werden dort Ausnahmen, neue Sender kommen weiter dazu.</li>` : ''}</ul></div>
    ${srcIds.size ? `<div class="fact ok"><b>${stayN ? `${pl(stayN, 'Sender bleibt', 'Sender bleiben')} im Angebot` : 'Von dieser Quelle bleibt nichts im Angebot'}</b>${stayN ? `<p>${stayTop.join(', ')}${stays.size > 3 ? ` und ${pl(stays.size - 3, 'weitere Gruppe', 'weitere Gruppen')}` : ''}</p>` : ''}</div>` : ''}
  </div>`;
}

/* ---------- «Unterwegs»: logos and programme data of channels new in the Angebot ---------- */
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
    if (c.epgId) { c.guide = (c.id % 5 === 0) ? 'suggest' : c.id % 7 === 0 ? 'name' : 'id'; c.guideSrc = guideId; } else { c.guide = 'none'; }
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
  }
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
      c.guide = [8].includes(i) ? 'none' : [6, 10].includes(i) ? 'suggest' : i === 3 ? 'name' : 'id';
      c.guideSrc = c.guide === 'none' ? null : 'ps';
    } else {
      c.guide = c.epgId ? 'id' : 'suggest';
      c.guideSrc = id;
    }
  }
  if (waiting.length) {
    const g = S.guideSources.find((x) => x.id === id);
    const ok = waiting.filter((c) => c.guide !== 'none').length;
    toast(`«${esc(g.name)}» ist geladen: ${nf(ok)} von ${nf(waiting.length)} Sendern haben Programmdaten.`, 'ok');
  }
  void silent;
}

/* Leaving the Angebot ends the fetching for those channels: the old logo run shrinks to what is left. */
function endLegacyPrep() {
  const p = S.prep;
  if (p?.kind !== 'legacy') return;
  const total = S.offers.nord.channels.filter((c) => c.taken && c.srcLogo).length;
  if (total < 2000) S.prep = null;
  else p.logosTotal = total;
}

/* ---------- messages that stay: errors and refusals are open until dismissed (Marco's rule) ---------- */
function notify(tone, title, text) {
  S.alerts = S.alerts.filter((a) => a.title !== title);
  S.alerts.unshift({ id: (S.alertSeq = (S.alertSeq ?? 0) + 1), tone, title, text });
  S.alerts = S.alerts.slice(0, 3);
  say(`${title} ${text}`);
}
function alertsBox() {
  if (!S.alerts?.length) return '';
  return S.alerts.map((a) => `<div class="notice ${a.tone === 'bad' ? 'bad' : 'warn'}" role="alert"><div class="nt">${icon('warn', 18)}<div><b>${a.title}</b><p>${a.text}</p></div></div>
    <div class="na">${btn('Schliessen', 'alertClose', { kind: 'ghost', data: { id: a.id }, fid: `al-${a.id}`, aria: `Meldung schliessen: ${a.title.replace(/<[^>]+>/g, '')}` })}</div></div>`).join('');
}
ACT.alertClose = (d) => { S.alerts = S.alerts.filter((a) => a.id !== Number(d.id)); ui.fallbackFocus = '#page-title'; render(); };
