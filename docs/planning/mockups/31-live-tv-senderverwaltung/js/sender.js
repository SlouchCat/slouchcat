/* «Sender»: the channels in the Angebot, with filters, chips, selection by filter («Alle n Treffer
   auswählen»), the bulk bar and its dialogs, the dialog of one channel, and the way back into a
   source's Senderliste for one more channel. */
'use strict';

const SD_KEYS = ['src', 'sg', 'vg', 'state', 'guide', 'logo', 'warm', 'prefix', 'quality', 'backup'];
const sdFresh = () => ({ q: '', f: {}, fq: {}, fall: {}, shown: WINDOW, sort: 'number', sel: newSel(), narrowOpen: false, lastIdx: null, only: null, selNote: '', lastHitIds: [], rowErr: null, bulkErr: null });
const sdSig = () => JSON.stringify([ui.sd.q, ui.sd.f, ui.sd.sort, ui.sd.only]);
ui.sd = sdFresh();

/* A filter change keeps the selected channels that still match and says on screen how many fell out. */
function sdChanged() {
  const before = ui.sd.sel;
  const had = selCount(before, ui.sd.lastHitIds.map((id) => ({ id })));
  ui.sd.shown = WINDOW;
  if (had) {
    const r = keepMatching(before, ui.sd.lastHitIds, sdResult().hits);
    ui.sd.sel = r.sel;
    ui.sd.selNote = r.dropped ? (r.kept ? `${pl(r.dropped, 'ausgewählter Sender passt', 'ausgewählte Sender passen')} nicht zum neuen Filter und ${r.dropped === 1 ? 'ist' : 'sind'} abgewählt; ${nf(r.kept)} bleiben ausgewählt.`
      : `Die Auswahl ist aufgehoben: keiner der ${nf(r.dropped)} ausgewählten Sender passt zum neuen Filter.`) : '';
  }
  render();
  if (ui.sd.selNote) say(ui.sd.selNote);
}
wireSpan('sd', () => ui.sd, sdSig, () => sdResult().hits.length);
wireFilters('sd', () => ui.sd, sdChanged);

function sdResult() {
  const only = ui.sd.only;
  const pool = only ? mine().filter((c) => only.ids.has(c.id)) : mine();
  const res = runFilter(pool, ui.sd, only ? `mine:${only.key}` : 'mine', SD_KEYS);
  const hits = [...res.hits];
  const by = ui.sd.sort;
  if (by === 'name') hits.sort((a, b) => shown(a).localeCompare(shown(b), 'de'));
  else if (by === 'source') hits.sort((a, b) => a.src.localeCompare(b.src) || sgroupOf(a).name.localeCompare(sgroupOf(b).name) || (a.number ?? 0) - (b.number ?? 0));
  else hits.sort((a, b) => (a.number ?? 1e9) - (b.number ?? 1e9));
  return { ...res, hits, total: mine().length };
}

function guideCell(c) {
  const g = S.guideSources.find((x) => x.id === c.guideSrc);
  const sub = g ? `<span class="sub">${esc(g.name)}</span>` : '';
  if (c.guide === 'loading') return `<span class="gstate loading"><span class="pulse" aria-hidden="true"></span>Wird geladen</span>`;
  if (c.guide === 'suggest') return `${chip('Vorschlag', 'warn')}${sub}`;
  if (c.guide === 'stale') return `${chip('Veraltet', 'warn')}${sub}`;
  if (c.guide === 'none') return '<span class="gstate none">Keine</span>';
  return `<span class="gstate">${GUIDE_LABEL[c.guide]}</span>${sub}`;
}

function markChips(c) {
  const st = channelState(c);
  if (st === 'missing') return chip(`Fehlt in der Quelle seit ${c.missingDays ?? 1} ${c.missingDays === 1 ? 'Tag' : 'Tagen'}`, 'warn');
  if (st === 'unplayable') return chip('Nicht abspielbar', 'bad');
  if (st === 'hidden') return chip('Gruppe ausgeblendet', 'warn');
  return '';
}

function sdRow(c, i) {
  const sel = isSel(ui.sd.sel, c.id);
  const vg = c.vgroups.map((id) => vgroup(id)).filter(Boolean);
  const sg = sgroupOf(c);
  const err = ui.sd.rowErr?.id === c.id ? ui.sd.rowErr : null;
  return `<tr data-row="${c.id}" data-i="${i}" aria-rowindex="${i + 2}" class="${cls(sel && 'is-sel', err && 'has-err')}">
    <td class="c-sel">${checkbox(sel, 'sd-row', `${shown(c)} auswählen`, { fid: `sd-r-${c.id}`, data: { id: c.id, idx: i, col: 0 } })}</td>
    <td class="c-num">${c.number ?? '–'}</td>
    <th scope="row" class="c-name"><div class="nm">${logoTile(c.name, c.logo)}<div class="nmt">
      <div class="n1"><span class="nmx">${esc(shown(c))}</span>${markChips(c)}${c.watched ? chip('wird geschaut', 'info') : ''}</div>
      <div class="n2"><span class="clip">${esc(src(c.src).name)} · ${esc(sg.name)}${c.own ? ` · in der Quelle «${esc(c.name)}»` : ''}<span class="n2vg"> · Gruppen: ${vg.length ? vg.map((g) => esc(g.name)).join(', ') : 'keine'}</span></span></div></div></div></th>
    <td class="c-vg"><span class="clip">${vg.length ? vg.map((g) => esc(g.name) + (g.hidden ? ' (ausgeblendet)' : '')).join(', ') : '–'}</span></td>
    <td class="c-guide">${guideCell(c)}</td>
    <td class="c-on"><span class="lab">Ein</span>${sw(c.enabled, 'sd-on', `${shown(c)} eingeschaltet`, { fid: `sd-on-${c.id}`, data: { id: c.id, col: 1 } })}</td>
    <td class="c-warm"><span class="lab">Bereithalten</span>${sw(c.keepWarm, 'sd-warm', `${shown(c)} bereithalten`, { fid: `sd-w-${c.id}`, data: { id: c.id, col: 2 } })}</td>
    <td class="c-act">${btn('Bearbeiten', 'sd-edit', { kind: 'ghost', data: { id: c.id, col: 3 }, fid: `sd-e-${c.id}`, aria: `Bearbeiten: ${shown(c)}` })}</td>
  </tr>${err ? `<tr class="errrow"><td class="c-vg errpad"></td><td colspan="7">${refusal(err, 'sd-rowerr-x', `sd-rowerr-${c.id}`)}</td></tr>` : ''}`;
}

const BULK = [
  ['on', 'Einschalten'], ['off', 'Ausschalten'], ['addGroup', 'Zu Gruppe …'], ['removeGroup', 'Aus Gruppe …'],
  ['warmOn', 'Bereithalten'], ['warmOff', 'Nicht bereithalten'], ['number', 'Nummerieren …'], ['guide', 'Programmdaten …'],
  ['remove', 'Aus dem Angebot nehmen …'],
];

function sdBulkBar(res) {
  const sel = ui.sd.sel;
  const n = selCount(sel, res.hits);
  if (n === 0) { ui.sd.bulkErr = null; return ''; }
  const offer = !sel.all && n < res.hits.length
    ? `<button type="button" class="lnk strong" data-act="sd-allhits" data-fid="sd-allhits">Alle ${nf(res.hits.length)} Treffer auswählen</button>` : '';
  const allNote = sel.all ? `<span class="selnote">Alle Treffer dieses Filters${sel.except.size ? `, ohne ${nf(sel.except.size)} abgewählte` : ''}.</span>` : '';
  return `<div class="bulk" role="region" aria-label="Aktionen für die Auswahl">
    <div class="bulk1"><strong class="seln">${nf(n)} ausgewählt</strong>${allNote}${offer}
      <button type="button" class="lnk" data-act="sd-selnone" data-fid="sd-selnone">Auswahl aufheben</button></div>
    ${ui.sd.selNote ? `<p class="selinfo">${icon('info', 14)}<span>${ui.sd.selNote}</span></p>` : ''}
    ${ui.sd.bulkErr ? refusal(ui.sd.bulkErr, 'sd-bulkerr-x', 'sd-bulkerr') : ''}
    <div class="bulk2 wideonly">${BULK.map(([k, t]) => btn(t, 'bulk', { data: { kind: k }, fid: `bulk-${k}`, kind: k === 'remove' ? 'dq' : 'secondary' })).join('')}</div>
    <div class="bulk2 narrowonly"><label class="fld inline"><span>Aktion</span>
      <select class="sel sm" data-change="bulk-pick" data-fid="bulk-pick">${BULK.map(([k, t]) => `<option value="${k}"${ui.sd.pick === k ? ' selected' : ''}>${t.replace(' …', '')}</option>`).join('')}</select></label>
      ${btn('Ausführen', 'bulk-run', { kind: 'primary', fid: 'bulk-run' })}</div>
  </div>`;
}

function cleanupNotice() {
  const big = S.sources.filter((s) => s.kind === 'xtream' && S.offers[s.id] && S.offers[s.id].channels.filter((c) => c.taken).length > 2000);
  return big.map((s) => {
    const n = S.offers[s.id].channels.filter((c) => c.taken).length;
    const g = S.vgroups.filter((x) => x.origin === s.id).length;
    return `<div class="notice warn"><div class="nt">${icon('warn', 18)}<div><b>Von «${esc(s.name)}» sind ${nf(n)} Sender und ${nf(g)} Gruppen im Angebot.</b>
      <p>So kam es vor der Senderliste: alles herein. In der Senderliste «Alle abwählen», die gewünschten Gruppen wählen, übernehmen. Der Rest bleibt in der Senderliste und kostet nichts.</p></div></div>
      <div class="na">${btn('In der Senderliste aufräumen', 'goList', { kind: 'primary', data: { id: s.id, tidy: 1 }, fid: `tidy-${s.id}` })}</div></div>`;
  }).join('');
}

/* Not in the Angebot yet? The same search in the Senderlisten of the sources. */
function listHint() {
  const q = ui.sd.q;
  if (!q) return '';
  const pq = parseQuery(q);
  const per = S.sources.filter((s) => s.kind !== 'stream').map((s) => [s, S.offers[s.id].channels.filter((c) => !c.taken && matchQuery(`${c.name} ${sgroupOf(c).name}`.toLowerCase(), pq)).length]).filter(([, n]) => n);
  if (!per.length) return '';
  return `<p class="listhint">${icon('search', 14)}<span>Nicht im Angebot, aber in der Senderliste: ${per.map(([s, n]) => `<button type="button" class="lnk" data-act="goList" data-id="${s.id}" data-q="${esc(q)}" data-fid="lh-${s.id}">${pl(n, 'Sender', 'Sender')} mit «${esc(q)}» bei «${esc(s.name)}»</button>`).join(' · ')}</span></p>`;
}

function senderPage() {
  const res = sdResult();
  ui.sd.lastHitIds = res.hits.map((c) => c.id);
  const span = spanOf(ui.sd, res.hits.length, sdSig());
  const nSel = selCount(ui.sd.sel, res.hits);
  const head = nSel === 0 ? false : nSel === res.hits.length ? true : 'mixed';
  const onlyChip = ui.sd.only ? [[esc(ui.sd.only.label), 'only', '', `Filter ${ui.sd.only.label} entfernen`]] : [];
  return `${prepStrip()}${cleanupNotice()}
  <div class="work" data-results="sd">
    ${facetColumn('sd', ui.sd, res, SD_KEYS, { searchLabel: 'Suchen', searchHelp: 'Name, eigener Name und Gruppen. Mehrere Wörter: alle müssen passen; <span class="nw">«-backup»</span> schliesst aus.' })}
    <div class="results">
      <div class="rhead">
        <div class="rcount" id="sd-count" tabindex="-1" data-fid="sd-count" aria-live="polite"><strong>${pl(res.hits.length, 'Sender', 'Sender')}</strong><span> von ${nf(res.total)} im Angebot</span></div>
        <span class="aacts"><label class="fld inline sort"><span>Sortieren</span><select class="sel sm" data-change="sd-sort" data-fid="sd-sort">
          ${[['number', 'Nummer'], ['name', 'Name'], ['source', 'Quelle und Gruppe']].map(([v, t]) => `<option value="${v}"${ui.sd.sort === v ? ' selected' : ''}>${t}</option>`).join('')}</select></label>
          ${btn('Sender hinzufügen …', 'sdAddFrom', { kind: 'secondary', ic: 'plus', fid: 'sd-add' })}</span>
      </div>
      ${chipsRow('sd', ui.sd, SD_KEYS, { extra: onlyChip })}
      ${!nSel && ui.sd.selNote ? `<p class="selinfo">${icon('info', 14)}<span>${ui.sd.selNote}</span></p>` : ''}
      ${listHint()}
      ${sdBulkBar(res)}
      ${res.hits.length === 0 ? `<div class="empty"><p>${res.total === 0 ? 'Noch kein Sender im Angebot. Öffne bei einer Quelle die Senderliste und wähle, was du brauchst.' : 'Kein Sender passt zu den Filtern.'}</p>${res.total === 0 ? btn('Zu den Quellen', 'nav', { kind: 'primary', data: { to: '#/quellen' }, fid: 'empty-src' }) : btn('Alle Filter zurücksetzen', 'sd-reset', { fid: 'empty-reset' })}</div>` : `
      <div class="tblw"><table class="tbl sd" aria-label="Sender im Angebot" aria-rowcount="${res.hits.length + 1}">
        <thead><tr>
          <th class="c-sel" scope="col">${checkbox(head, 'sd-allbox', `Alle Treffer auswählen (${nf(res.hits.length)})`, { fid: 'sd-allbox' })}</th>
          <th class="c-num" scope="col">Nr.</th><th class="c-name" scope="col">Name</th><th class="c-vg" scope="col">Gruppen</th>
          <th class="c-guide" scope="col">Programmdaten</th><th class="c-on" scope="col">Ein</th><th class="c-warm" scope="col">Bereithalten</th><th class="c-act" scope="col"><span class="sr">Aktionen</span></th>
        </tr></thead>
        <tbody data-rove="sd" data-loadns="sd" data-total="${res.hits.length}">${drawSpan(res.hits, span, sdRow, (k) => `<tr class="gaprow"><td class="c-vg errpad"></td><td colspan="7"><div class="gapin">${gapText(k, span, 'Sender')}${gapBtn('sd')}</div></td></tr>`)}</tbody></table></div>
      ${moreRow('sd', span.n, res.hits.length, span)}`}
    </div>
  </div>`;
}

/* ---------- row actions ---------- */
CHG['sd-sort'] = (v) => { ui.sd.sort = v; ui.sd.shown = WINDOW; render(); };
CHG['sd-row'] = (on, el) => {
  const id = Number(el.dataset.id);
  const idx = Number(el.dataset.idx);
  const rows = sdResult().hits;
  ui.sd.selNote = '';
  if (shiftHeld() && ui.sd.lastIdx != null) {
    const [a, b] = [Math.min(idx, ui.sd.lastIdx), Math.max(idx, ui.sd.lastIdx)];
    for (let i = a; i <= b; i += 1) setSel(ui.sd.sel, rows[i].id, on);
  } else setSel(ui.sd.sel, id, on);
  ui.sd.lastIdx = idx;
  render();
};
CHG['sd-allbox'] = (on) => { if (on) ACT['sd-allhits'](); else ACT['sd-selnone'](); };
ACT['sd-allhits'] = () => { ui.sd.sel = { all: true, ids: new Set(), except: new Set() }; ui.sd.selNote = ''; render(); say(`Alle ${nf(sdResult().hits.length)} Treffer sind ausgewählt.`); };
ACT['sd-selnone'] = () => { ui.sd.sel = newSel(); ui.sd.selNote = ''; ui.fallbackFocus = '#sd-count'; render(); say('Auswahl aufgehoben.'); };
ACT['sd-on'] = (d) => {
  const c = S.byId.get(Number(d.id));
  if (c.enabled && c.watched) { openDialog('offConfirm', { ids: [c.id] }); return; }
  c.enabled = !c.enabled; bump(); render();
  say(`«${shown(c)}» ist ${c.enabled ? 'eingeschaltet' : 'ausgeschaltet'}.`);
};
ACT['sd-warm'] = (d) => {
  const c = S.byId.get(Number(d.id));
  ui.sd.rowErr = null;
  const no = c.keepWarm ? null : warmRefusal([c.id]);
  if (no) { ui.sd.rowErr = { id: c.id, ...no }; render(); return; }
  c.keepWarm = !c.keepWarm; bump(); render();
  say(`«${shown(c)}» wird ${c.keepWarm ? 'bereitgehalten' : 'nicht mehr bereitgehalten'}.`);
};
ACT['sd-edit'] = (d) => openDialog('channel', { id: Number(d.id), draft: null });
ACT.nav = (d) => go(d.to);

/* A refusal of a row action stands under that row, a refusal of a bulk action in the bulk bar (sticky,
   so in view): where the act happened, role=alert, until dismissed or the next act of the same kind. */
function warmRefusal(ids) {
  const per = {};
  for (const c of mine()) if (c.keepWarm) per[c.src] = (per[c.src] ?? 0) + 1;
  for (const id of ids) { const c = S.byId.get(id); if (!c.keepWarm) per[c.src] = (per[c.src] ?? 0) + 1; }
  const over = Object.entries(per).find(([s, n]) => n > Math.max(0, src(s).slots - 1));
  if (over) {
    const s = src(over[0]);
    const max = Math.max(0, s.slots - 1);
    return { title: 'Bereithalten abgelehnt.', text: `«${esc(s.name)}» hat ${pl(s.slots, 'Empfangsplatz', 'Empfangsplätze')}, also höchstens ${pl(max, 'bereitgehaltenen Sender', 'bereitgehaltene Sender')}; ${max === 1 ? 'er ist' : 'sie sind'} vergeben. Erst einen anderen nicht mehr bereithalten.` };
  }
  return null;
}
function refusal(e, act, fid) {
  return `<div class="notice bad rowerr" role="alert"><div class="nt">${icon('warn', 18)}<div><b>${e.title}</b><p>${e.text}</p></div></div>
    <div class="na">${btn('Schliessen', act, { kind: 'ghost', fid, data: e.id ? { id: e.id } : {} })}</div></div>`;
}
ACT['sd-rowerr-x'] = (d) => { const id = ui.sd.rowErr?.id; ui.sd.rowErr = null; ui.fallbackFocus = `[data-fid="sd-w-${id}"]`; render(); document.querySelector(`[data-fid="sd-w-${id}"]`)?.focus(); };
ACT['sd-bulkerr-x'] = () => { ui.sd.bulkErr = null; render(); [...document.querySelectorAll('[data-fid="bulk-warmOn"], [data-fid="bulk-run"]')].find((e) => e.offsetParent)?.focus(); };

/* ---------- bulk ---------- */
function sdSelected() { return selIds(ui.sd.sel, sdResult().hits).map((id) => S.byId.get(id)); }
function bulkDone(n, text = 'geändert') {
  ui.sd.sel = newSel();
  ui.sd.selNote = '';
  ui.sd.bulkErr = null;
  bump();
  ui.fallbackFocus = '#sd-count';
  render();
  toast(`${pl(n, 'Sender', 'Sender')} ${text}.`, 'ok');
}
CHG['bulk-pick'] = (v) => { ui.sd.pick = v; };
ACT['bulk-run'] = () => ACT.bulk({ kind: ui.sd.pick ?? 'on' });
ACT.bulk = (d) => {
  const list = sdSelected();
  const ids = list.map((c) => c.id);
  switch (d.kind) {
    case 'on': list.forEach((c) => { c.enabled = true; }); bulkDone(list.length, 'eingeschaltet'); break;
    case 'off':
      if (list.some((c) => c.watched && c.enabled)) openDialog('offConfirm', { ids });
      else { list.forEach((c) => { c.enabled = false; }); bulkDone(list.length, 'ausgeschaltet'); }
      break;
    case 'warmOn': { const no = warmRefusal(ids); ui.sd.bulkErr = no; if (!no) { list.forEach((c) => { c.keepWarm = true; }); bulkDone(list.length, 'werden bereitgehalten'); } else render(); break; }
    case 'warmOff': list.forEach((c) => { c.keepWarm = false; }); bulkDone(list.length, 'werden nicht mehr bereitgehalten'); break;
    case 'addGroup': openDialog('bulkGroup', { ids, mode: 'add', target: '' }); break;
    case 'removeGroup': openDialog('bulkGroup', { ids, mode: 'remove', target: '' }); break;
    case 'number': openDialog('bulkNumber', { ids, start: String(lastNumber() + 1), order: 'list' }); break;
    case 'guide': openDialog('bulkGuide', { ids, how: list.some((c) => c.guide === 'suggest') ? 'suggest' : 'source', source: 'ps' }); break;
    case 'remove': openDialog('removeConfirm', { ids }); break;
    default: break;
  }
};
function afterDialog() { if (dlgState) dlgState.opener = null; }

DIALOGS.offConfirm = ({ ids }) => {
  const list = ids.map((id) => S.byId.get(id));
  const watched = list.filter((c) => c.watched && c.enabled);
  return {
    title: list.length === 1 ? `«${esc(shown(list[0]))}» ausschalten?` : `${nf(list.length)} Sender ausschalten?`,
    body: `<p>Gerade wird geschaut. Das Bild stoppt auf diesen Geräten innert Sekunden:</p>
      <ul class="plain">${watched.map((c) => `<li><b>${esc(shown(c))}</b> (Nr. ${c.number}): ${esc(c.watched)}</li>`).join('')}</ul>
      <p class="muted">Einschalten stellt alles wieder her.</p>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(`${pl(list.length, 'Sender', 'Sender')} ausschalten`, 'offDo', { kind: 'primary', fid: 'dlg-ok' })}`,
  };
};
ACT.offDo = () => {
  const { ids } = dlgState.props;
  ids.forEach((id) => { const c = S.byId.get(id); c.enabled = false; c.watched = ''; });
  afterDialog(); closeDialog(); bulkDone(ids.length, 'ausgeschaltet');
};

DIALOGS.bulkGroup = (p) => {
  const n = p.ids.length;
  if (p.mode === 'remove') {
    const counts = new Map();
    for (const id of p.ids) for (const g of S.byId.get(id).vgroups) counts.set(g, (counts.get(g) ?? 0) + 1);
    const only = [...counts.keys()].map(vgroup).filter(Boolean);
    return {
      title: `${nf(n)} Sender aus einer Gruppe nehmen`,
      body: only.length ? `${groupCombo('bg-t', p.target, { label: 'Gruppe', only, none: false, onPick: (v) => { p.target = v; }, hint: `Nur Gruppen, in denen ausgewählte Sender stehen. Die Sender bleiben im Angebot.${p.target ? ` In «${esc(vgroup(Number(p.target))?.name)}» stehen ${nf(counts.get(Number(p.target)) ?? 0)} der Auswahl.` : ''}` })}`
        : '<p>Keiner der ausgewählten Sender steht in einer Gruppe.</p>',
      actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn('Aus der Gruppe nehmen', 'bulkGroupDo', { kind: 'primary', fid: 'dlg-ok', disabled: !p.target })}`,
    };
  }
  return {
    title: `${nf(n)} Sender zu einer Gruppe hinzufügen`,
    body: groupCombo('bg-t', p.target, { label: 'Gruppe', none: false, onPick: (v) => { p.target = v; }, hint: 'Ein Sender kann in mehreren Gruppen stehen. Neue kommen an das Ende der Gruppe. Einen neuen Namen tippen legt die Gruppe an.' }),
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(p.target.startsWith?.('new:') ? `Gruppe anlegen und ${nf(n)} hinzufügen` : 'Hinzufügen', 'bulkGroupDo', { kind: 'primary', fid: 'dlg-ok', disabled: !p.target })}`,
  };
};
CHG['dlg-set'] = (v, el) => { dlgState.props[el.dataset.key] = v; drawDialog(); };
INP['dlg-text'] = (v, el) => { dlgState.props[el.dataset.key] = v; drawDialog(); };
ACT.bulkGroupDo = () => {
  const p = dlgState.props;
  const gid = resolveGroup(p.target);
  for (const id of p.ids) {
    const c = S.byId.get(id);
    if (p.mode === 'add' && !c.vgroups.includes(gid)) c.vgroups.push(gid);
    if (p.mode === 'remove') c.vgroups = c.vgroups.filter((x) => x !== gid);
  }
  const name = vgroup(gid)?.name ?? '';
  afterDialog(); closeDialog(); bulkDone(p.ids.length, p.mode === 'add' ? `in «${esc(name)}»` : `aus «${esc(name)}» genommen`);
};

DIALOGS.bulkNumber = (p) => {
  const list = p.ids.map((id) => S.byId.get(id));
  if (p.order === 'name') list.sort((a, b) => shown(a).localeCompare(shown(b), 'de'));
  else list.sort((a, b) => (a.number ?? 1e9) - (b.number ?? 1e9));
  const start = Number(p.start);
  const valid = Number.isInteger(start) && start >= 1 && start <= 99999;
  const sel = new Set(p.ids);
  const others = new Set(mine().filter((c) => !sel.has(c.id)).map((c) => c.number));
  const plan = [];
  let n = start;
  let skipped = 0;
  if (valid) for (const c of list) { while (others.has(n)) { n += 1; skipped += 1; } plan.push([c, n]); n += 1; }
  const show = plan.length > 6 ? [...plan.slice(0, 4), null, plan[plan.length - 1]] : plan;
  const over = valid && plan.length && plan[plan.length - 1][1] > 99999;
  return {
    title: `${nf(list.length)} Sender nummerieren`,
    body: `<div class="fld"><label for="bn-s">Erste Nummer</label><input id="bn-s" class="inp num" inputmode="numeric" value="${esc(p.start)}" data-input="dlg-text" data-key="start" data-delay="250" data-fid="bn-s" aria-describedby="bn-sh"${valid ? '' : ' aria-invalid="true"'}>
      <span class="hint" id="bn-sh">${valid ? 'Die Senderliste der Zuschauer folgt der Nummer.' : 'Eine ganze Zahl von 1 bis 99999.'}</span></div>
      <fieldset class="fld"><legend>Reihenfolge</legend>
        <label class="rad"><input type="radio" name="bn-o" value="list" data-change="dlg-set" data-key="order" data-fid="bn-o1"${p.order === 'list' ? ' checked' : ''}> Wie bisher nummeriert</label>
        <label class="rad"><input type="radio" name="bn-o" value="name" data-change="dlg-set" data-key="order" data-fid="bn-o2"${p.order === 'name' ? ' checked' : ''}> Nach Name</label></fieldset>
      ${valid ? `<div class="preview"><b>Vorschau</b><ol class="plan">${show.map((x) => (x ? `<li><span class="pn">${x[1]}</span>${esc(shown(x[0]))}${x[0].number != null ? ` <span class="muted">bisher ${x[0].number}</span>` : ''}</li>` : '<li class="gap">…</li>')).join('')}</ol>
        <p class="muted">${skipped ? `${pl(skipped, 'Nummer ist', 'Nummern sind')} schon bei anderen Sendern und ${skipped === 1 ? 'wird' : 'werden'} übersprungen.` : 'Keine Nummer ist schon vergeben.'}</p>
        ${over ? '<p class="err">Die letzte Nummer wäre grösser als 99999. Wähle eine kleinere erste Nummer.</p>' : ''}</div>` : ''}`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(`${pl(list.length, 'Sender', 'Sender')} nummerieren`, 'bulkNumberDo', { kind: 'primary', fid: 'dlg-ok', disabled: !valid || over })}`,
    plan,
  };
};
ACT.bulkNumberDo = () => {
  const { plan } = DIALOGS.bulkNumber(dlgState.props);
  for (const [c, n] of plan) c.number = n;
  afterDialog(); closeDialog(); bulkDone(plan.length, `nummeriert ab ${plan[0]?.[1]}`);
};

DIALOGS.bulkGuide = (p) => {
  const list = p.ids.map((id) => S.byId.get(id));
  const sugg = list.filter((c) => c.guide === 'suggest').length;
  const g = S.guideSources.find((x) => x.id === p.source);
  const opts = S.guideSources.map((x) => `<option value="${x.id}"${x.id === p.source ? ' selected' : ''}>${esc(x.name)}${x.state === 'never' ? ' (noch nie geladen)' : ''}</option>`).join('');
  return {
    title: `Programmdaten für ${pl(list.length, 'Sender', 'Sender')}`,
    body: `<fieldset class="fld"><legend>Was soll geschehen?</legend>
      <label class="rad"><input type="radio" name="bg-h" value="suggest" data-change="dlg-set" data-key="how" data-fid="bgh-1"${p.how === 'suggest' ? ' checked' : ''}${sugg ? '' : ' disabled'}> Vorschläge bestätigen <span class="muted">(${nf(sugg)} der Auswahl haben einen)</span></label>
      <label class="rad"><input type="radio" name="bg-h" value="source" data-change="dlg-set" data-key="how" data-fid="bgh-2"${p.how === 'source' ? ' checked' : ''}> In einer bestimmten Programmquelle suchen</label>
      <label class="rad"><input type="radio" name="bg-h" value="none" data-change="dlg-set" data-key="how" data-fid="bgh-3"${p.how === 'none' ? ' checked' : ''}> Keine Programmdaten</label></fieldset>
      ${p.how === 'source' ? `<div class="fld"><label for="bg-s">Programmquelle</label><select id="bg-s" class="sel" data-change="dlg-set" data-key="source" data-fid="bg-s">${opts}</select>
        <span class="hint">Der Server sucht jeden Sender in dieser Quelle: zuerst nach Kennung, dann nach dem vollen Namen. Was nicht sicher passt, wird ein Vorschlag. Bestätigte Zuordnungen bleiben.</span></div>
        ${g?.state === 'never' ? `<div class="notice info"><div class="nt">${icon('info', 18)}<p>«${esc(g.name)}» ist noch nie geladen worden. Sie wird jetzt geladen; die Sender zeigen bis dahin «Wird geladen».</p></div></div>` : ''}` : ''}
      ${p.how === 'none' ? '<p class="muted">Die Sender zeigen danach keine laufende Sendung, auch nicht nach dem nächsten Laden.</p>' : ''}`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(p.how === 'suggest' ? `${pl(sugg, 'Vorschlag', 'Vorschläge')} bestätigen` : p.how === 'none' ? 'Programmdaten entfernen' : 'Zuordnen', 'bulkGuideDo', { kind: 'primary', fid: 'dlg-ok' })}`,
  };
};
ACT.bulkGuideDo = () => {
  const p = dlgState.props;
  const list = p.ids.map((id) => S.byId.get(id));
  afterDialog(); closeDialog();
  if (p.how === 'suggest') { const s = list.filter((c) => c.guide === 'suggest'); s.forEach((c) => { c.guide = 'manual'; }); bulkDone(s.length, 'haben ihren Vorschlag bestätigt'); return; }
  if (p.how === 'none') { list.forEach((c) => { c.guide = 'none'; c.guideSrc = null; }); bulkDone(list.length, 'haben keine Programmdaten mehr'); return; }
  const g = S.guideSources.find((x) => x.id === p.source);
  list.forEach((c) => { c.guide = 'loading'; c.pendingGuide = g.id; });
  if (g.state === 'never' || g.state === 'failed' || g.state === 'ok') { g.state = S.guideSources.some((x) => x.state === 'running') ? 'queued' : 'running'; g.pct = 0; }
  bulkDone(list.length, `suchen ihre Programmdaten in «${esc(g.name)}»`);
};

DIALOGS.removeConfirm = ({ ids }) => {
  const list = ids.map((id) => S.byId.get(id));
  return {
    title: `${pl(list.length, 'Sender', 'Sender')} aus dem Angebot nehmen?`,
    wide: true,
    body: removalFacts(list),
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(`${pl(list.length, 'Sender', 'Sender')} aus dem Angebot nehmen`, 'removeDo', { kind: 'danger', fid: 'dlg-ok' })}`,
  };
};
/* From «Sender» too, leaving a chosen group makes an exception; the group keeps bringing new channels. */
ACT.removeDo = () => {
  const { ids } = dlgState.props;
  for (const id of ids) untakeChannel(S.byId.get(id));
  const dropped = dropEmptySourceGroups();
  endLegacyPrep();
  afterDialog(); closeDialog();
  bulkDone(ids.length, `aus dem Angebot genommen${dropped ? `, ${pl(dropped, 'Gruppe', 'Gruppen')} weggefallen` : ''}`);
};

/* ---------- one more channel from a source's Senderliste ---------- */
ACT.sdAddFrom = () => openDialog('addFrom', { q: ui.sd.q });
DIALOGS.addFrom = (p) => {
  const pq = parseQuery(p.q ?? '');
  const lists = S.sources.filter((s) => s.kind !== 'stream');
  return {
    title: 'Sender ins Angebot nehmen',
    body: `<p class="muted">Sender kommen aus der Senderliste ihrer Quelle. Such dort, markiere und übernimm.</p>
      <div class="fld"><label for="af-q">Sender suchen</label><input id="af-q" class="inp" type="search" value="${esc(p.q ?? '')}" data-input="dlg-text" data-key="q" data-delay="150" data-fid="af-q" placeholder="Name"></div>
      <ul class="srclist">${lists.map((s) => {
        const off = S.offers[s.id];
        const n = p.q ? off.channels.filter((c) => !c.taken && matchQuery(`${c.name} ${sgroupOf(c).name}`.toLowerCase(), pq)).length : off.channels.filter((c) => !c.taken).length;
        return `<li><span><b>${esc(s.name)}</b><span class="sub">${p.q ? `${pl(n, 'Treffer', 'Treffer')} ausserhalb des Angebots` : `${nf(n)} Sender nicht im Angebot`}</span></span>${btn(p.q ? 'Dort suchen' : 'Senderliste öffnen', 'afGo', { data: { id: s.id }, fid: `af-${s.id}`, aria: `${p.q ? 'Dort suchen' : 'Senderliste öffnen'}: ${s.name}`, disabled: p.q && !n })}</li>`;
      }).join('')}</ul>`,
    actions: btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' }),
  };
};
ACT.afGo = (d) => { const q = dlgState.props.q; afterDialog(); closeDialog(); ACT.goList({ id: d.id, q }); };

/* ---------- one channel ---------- */
DIALOGS.channel = (p) => {
  const c = S.byId.get(p.id);
  if (!p.draft) p.draft = { own: c.own, number: String(c.number ?? ''), groups: [...c.vgroups], add: '' };
  const d = p.draft;
  const sg = sgroupOf(c);
  const num = Number(d.number);
  const clash = d.number && mine().some((x) => x.id !== c.id && x.number === num);
  const badNum = d.number && (!Number.isInteger(num) || num < 1 || num > 99999);
  const chosen = d.groups.map((id) => vgroup(id) ?? { id, name: (p.newNames ?? {})[id] ?? '?' });
  return {
    title: `«${esc(shown(c))}» bearbeiten`,
    body: `<dl class="kv"><dt>Quelle</dt><dd>${esc(src(c.src).name)}</dd><dt>Gruppe der Quelle</dt><dd>${esc(sg.name)}${sg.follow ? ' <span class="muted">(gewählt)</span>' : ''}</dd><dt>Name in der Quelle</dt><dd>${esc(c.name)}</dd><dt>Programmdaten</dt><dd>${guideCell(c)}</dd></dl>
      <div class="fld"><label for="ch-own">Eigener Name</label><input id="ch-own" class="inp" value="${esc(d.own)}" placeholder="${esc(c.name)}" data-input="ch-text" data-key="own" data-delay="0" data-fid="ch-own"><span class="hint">Leer: der Name aus der Quelle, «${esc(c.name)}».</span></div>
      <div class="fld"><label for="ch-num">Nummer</label><input id="ch-num" class="inp num" inputmode="numeric" value="${esc(d.number)}" data-input="ch-text" data-key="number" data-delay="200" data-fid="ch-num"${clash || badNum ? ' aria-invalid="true"' : ''}>
        <span class="${clash || badNum ? 'hint err' : 'hint'}">${clash ? 'Diese Nummer hat schon ein anderer Sender.' : badNum ? 'Eine ganze Zahl von 1 bis 99999.' : 'Jede Nummer gibt es nur einmal; die Senderliste der Zuschauer folgt ihr.'}</span></div>
      <fieldset class="fld"><legend>Gruppen</legend>
        <ul class="flist">${chosen.map((g) => `<li>${checkbox(true, 'ch-group', g.name, { fid: `ch-g-${g.id}`, data: { id: g.id }, visibleLabel: esc(g.name) + (g.hidden ? ' <span class="muted">(ausgeblendet)</span>' : '') })}</li>`).join('') || '<li class="muted">In keiner Gruppe: nur in «Alle».</li>'}</ul>
        ${groupCombo('ch-add', d.add, { label: 'Gruppe hinzufügen', none: false, only: null, onPick: (v) => { const gid = resolveGroup(v); if (gid && !d.groups.includes(gid)) d.groups.push(gid); d.add = ''; }, hint: 'Zuschauer wählen Sender nach Gruppe; ein Sender kann in mehreren sein. Einen neuen Namen tippen legt die Gruppe an.' })}
      </fieldset>`,
    actions: `${btn('Sender prüfen', 'chCheck', { kind: 'ghost', fid: 'ch-check' })}${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn('Speichern', 'chSave', { kind: 'primary', fid: 'dlg-ok', disabled: clash || badNum })}`,
  };
};
INP['ch-text'] = (v, el) => { dlgState.props.draft[el.dataset.key] = v; drawDialog(); };
CHG['ch-group'] = (on, el) => {
  const d = dlgState.props.draft;
  const id = Number(el.dataset.id);
  d.groups = on ? [...d.groups, id] : d.groups.filter((x) => x !== id);
  drawDialog();
};
ACT.chCheck = () => { const c = S.byId.get(dlgState.props.id); toast(`«${esc(shown(c))}» wird geprüft, sobald ein Empfangsplatz frei ist.`); };
ACT.chSave = () => {
  const p = dlgState.props;
  const c = S.byId.get(p.id);
  c.own = p.draft.own.trim();
  c.number = p.draft.number ? Number(p.draft.number) : null;
  c.vgroups = p.draft.groups;
  closeDialog(); bump(); render();
  toast(`«${esc(shown(c))}» ist gespeichert.`, 'ok');
};
