/* «Sender»: only the channels the owner took (his fraction), with filters, chips, selection across
   pages, the bulk bar and its dialogs, and the dialog of one channel. */
'use strict';

const SD_KEYS = ['src', 'sg', 'vg', 'state', 'guide', 'logo', 'warm', 'prefix', 'quality', 'backup'];
ui.sd = { q: '', f: {}, fq: {}, fall: {}, page: 1, size: 50, sort: 'number', sel: newSel(), narrowOpen: false, lastIdx: null };

function sdChanged() {
  const had = selCount(ui.sd.sel, []) > 0 || ui.sd.sel.all;
  ui.sd.sel = newSel();
  ui.sd.page = 1;
  render();
  if (had) say('Die Auswahl ist aufgehoben, weil sich die Filter geändert haben.');
}
wireFilters('sd', () => ui.sd, sdChanged);

function sdResult() {
  const pool = mine();
  const res = runFilter(pool, ui.sd, 'mine');
  const hits = [...res.hits];
  const by = ui.sd.sort;
  if (by === 'name') hits.sort((a, b) => shown(a).localeCompare(shown(b), 'de'));
  else if (by === 'source') hits.sort((a, b) => a.src.localeCompare(b.src) || sgroupOf(a).name.localeCompare(sgroupOf(b).name) || (a.number ?? 0) - (b.number ?? 0));
  else hits.sort((a, b) => (a.number ?? 1e9) - (b.number ?? 1e9));
  return { ...res, hits, total: pool.length };
}

function guideCell(c) {
  const g = S.guideSources.find((x) => x.id === c.guideSrc);
  if (c.guide === 'loading') return `<span class="gstate loading"><span class="pulse" aria-hidden="true"></span>Wird geladen</span>`;
  if (c.guide === 'auto') return `<span class="gstate">Automatisch</span><span class="sub">${esc(g?.name ?? '')}</span>`;
  if (c.guide === 'manual') return `<span class="gstate">Von Hand</span><span class="sub">${esc(g?.name ?? '')}</span>`;
  if (c.guide === 'suggest') return `${chip('Vorschlag', 'warn')}<span class="sub">${esc(g?.name ?? '')}</span>`;
  return '<span class="gstate none">Ohne</span>';
}

function markChips(c) {
  const st = channelState(c);
  if (st === 'missing') return chip('Fehlt in der Quelle', 'warn');
  if (st === 'unplayable') return chip('Nicht abspielbar', 'bad');
  if (st === 'hidden') return chip('Gruppe ausgeblendet', 'warn');
  return '';
}

function sdRow(c, i) {
  const sel = isSel(ui.sd.sel, c.id);
  const vg = c.vgroups.map((id) => vgroup(id)).filter(Boolean);
  const sg = sgroupOf(c);
  return `<tr data-row="${c.id}" class="${sel ? 'is-sel' : ''}">
    <td class="c-sel">${checkbox(sel, 'sd-row', `${shown(c)} auswählen`, { fid: `sd-r-${c.id}`, data: { id: c.id, idx: i, col: 0 } })}</td>
    <td class="c-num">${c.number ?? '–'}</td>
    <th scope="row" class="c-name"><div class="nm">${logoTile(c.name, c.logo)}<div class="nmt">
      <div class="n1"><span class="clip">${esc(shown(c))}</span>${markChips(c)}${c.watched ? chip('wird geschaut', 'info') : ''}</div>
      <div class="n2"><span class="clip">${esc(src(c.src).name)} · ${esc(sg.name)}${c.own ? ` · in der Quelle «${esc(c.name)}»` : ''}<span class="n2vg"> · Gruppen: ${vg.length ? vg.map((g) => esc(g.name)).join(', ') : 'keine'}</span></span></div></div></div></th>
    <td class="c-vg"><span class="clip">${vg.length ? vg.map((g) => esc(g.name) + (g.hidden ? ' (ausgeblendet)' : '')).join(', ') : '–'}</span></td>
    <td class="c-guide">${guideCell(c)}</td>
    <td class="c-on"><span class="lab">Ein</span>${sw(c.enabled, 'sd-on', `${shown(c)} eingeschaltet`, { fid: `sd-on-${c.id}`, data: { id: c.id, col: 1 } })}</td>
    <td class="c-warm"><span class="lab">Bereithalten</span>${sw(c.keepWarm, 'sd-warm', `${shown(c)} bereithalten`, { fid: `sd-w-${c.id}`, data: { id: c.id, col: 2 } })}</td>
    <td class="c-act">${btn('Bearbeiten', 'sd-edit', { kind: 'ghost', data: { id: c.id, col: 3 }, fid: `sd-e-${c.id}`, aria: `${shown(c)} bearbeiten` })}${btn('Prüfen', 'sd-check', { kind: 'ghost', data: { id: c.id, col: 4 }, fid: `sd-c-${c.id}`, aria: `${shown(c)} prüfen` })}</td>
  </tr>`;
}

const BULK = [
  ['on', 'Einschalten'], ['off', 'Ausschalten'], ['addGroup', 'Zu Gruppe …'], ['removeGroup', 'Aus Gruppe …'],
  ['warmOn', 'Bereithalten'], ['warmOff', 'Nicht bereithalten'], ['number', 'Nummerieren …'], ['guide', 'Programmdaten …'],
  ['remove', 'Entfernen …'],
];

function sdBulkBar(res) {
  const sel = ui.sd.sel;
  const n = selCount(sel, res.hits);
  if (n === 0) return '';
  const pageIds = sdPage(res).map((c) => c.id);
  const pageAll = pageIds.length > 0 && pageIds.every((id) => isSel(sel, id));
  const offer = !sel.all && pageAll && res.hits.length > pageIds.length
    ? `<button type="button" class="lnk strong" data-act="sd-allhits" data-fid="sd-allhits">Alle ${nf(res.hits.length)} Treffer auswählen</button>` : '';
  const allNote = sel.all ? `<span class="selnote">Alle Treffer über alle Seiten${sel.except.size ? `, ohne ${nf(sel.except.size)} abgewählte` : ''}.</span>` : '';
  return `<div class="bulk" role="region" aria-label="Aktionen für die Auswahl">
    <div class="bulk1"><strong class="seln">${nf(n)} ausgewählt</strong>${allNote}${offer}
      <button type="button" class="lnk" data-act="sd-selnone" data-fid="sd-selnone">Auswahl aufheben</button></div>
    <div class="bulk2 wideonly">${BULK.map(([k, t]) => btn(t, 'bulk', { data: { kind: k }, fid: `bulk-${k}`, kind: k === 'remove' ? 'dq' : 'secondary' })).join('')}</div>
    <div class="bulk2 narrowonly"><label class="fld inline"><span>Aktion</span>
      <select class="sel sm" data-change="bulk-pick" data-fid="bulk-pick">${BULK.map(([k, t]) => `<option value="${k}"${ui.sd.pick === k ? ' selected' : ''}>${t.replace(' …', '')}</option>`).join('')}</select></label>
      ${btn('Ausführen', 'bulk-run', { kind: 'primary', fid: 'bulk-run' })}</div>
  </div>`;
}

function sdPage(res) {
  const pages = Math.max(1, Math.ceil(res.hits.length / ui.sd.size));
  ui.sd.page = Math.min(ui.sd.page, pages);
  return res.hits.slice((ui.sd.page - 1) * ui.sd.size, ui.sd.page * ui.sd.size);
}

function cleanupNotice() {
  const big = S.sources.filter((s) => s.kind === 'xtream' && S.offers[s.id] && S.offers[s.id].channels.filter((c) => c.taken).length > 2000);
  return big.map((s) => {
    const n = S.offers[s.id].channels.filter((c) => c.taken).length;
    const g = S.vgroups.filter((x) => x.origin === s.id).length;
    return `<div class="notice warn"><div class="nt">${icon('warn', 18)}<div><b>Von «${esc(s.name)}» sind ${nf(n)} Sender und ${nf(g)} Gruppen hereingekommen.</b>
      <p>So kam es vor dem Angebot. Behalte im Angebot nur, was du brauchst: Alles abwählen, die gewünschten Gruppen anhaken, anwenden. Der Rest bleibt im Angebot und kostet nichts.</p></div></div>
      <div class="na">${btn('Im Angebot aufräumen', 'goOffer', { kind: 'primary', data: { id: s.id, tidy: 1 }, fid: `tidy-${s.id}` })}</div></div>`;
  }).join('');
}
ACT.goOffer = (d) => {
  ui.of = ofFresh(d.id);
  if (d.tidy) ui.of.show = 'mine';
  go(`#/angebot/${d.id}`);
};

function senderPage() {
  const res = sdResult();
  const rows = sdPage(res);
  const pages = Math.max(1, Math.ceil(res.hits.length / ui.sd.size));
  const pageIds = rows.map((c) => c.id);
  const nSelPage = pageIds.filter((id) => isSel(ui.sd.sel, id)).length;
  const head = nSelPage === 0 ? false : nSelPage === pageIds.length ? true : 'mixed';
  return `${prepStrip()}${cleanupNotice()}
  <div class="work" data-results="sd">
    ${facetColumn('sd', ui.sd, res, SD_KEYS, { searchLabel: 'Suchen', searchHelp: 'Name, eigener Name und Gruppen. Mehrere Wörter: alle müssen passen; «-backup» schliesst aus.' })}
    <div class="results">
      <div class="rhead">
        <div class="rcount" aria-live="polite"><strong>${pl(res.hits.length, 'Sender', 'Sender')}</strong><span> von ${nf(res.total)} übernommenen</span></div>
        <label class="fld inline sort"><span>Sortieren</span><select class="sel sm" data-change="sd-sort" data-fid="sd-sort">
          ${[['number', 'Nummer'], ['name', 'Name'], ['source', 'Quelle und Gruppe']].map(([v, t]) => `<option value="${v}"${ui.sd.sort === v ? ' selected' : ''}>${t}</option>`).join('')}</select></label>
      </div>
      ${chipsRow('sd', ui.sd, SD_KEYS)}
      ${sdBulkBar(res)}
      ${res.hits.length === 0 ? `<div class="empty"><p>${res.total === 0 ? 'Noch kein Sender übernommen. Öffne bei einer Quelle das Angebot und wähle, was du brauchst.' : 'Kein Sender passt zu den Filtern.'}</p>${res.total === 0 ? btn('Zu den Quellen', 'nav', { kind: 'primary', data: { to: '#/quellen' }, fid: 'empty-src' }) : btn('Alle Filter zurücksetzen', 'sd-reset', { fid: 'empty-reset' })}</div>` : `
      <div class="tblw"><table class="tbl sd" aria-label="Sender, Seite ${ui.sd.page} von ${pages}">
        <thead><tr>
          <th class="c-sel" scope="col">${checkbox(head, 'sd-pageall', 'Alle Sender dieser Seite auswählen', { fid: 'sd-pageall' })}</th>
          <th class="c-num" scope="col">Nr.</th><th class="c-name" scope="col">Name</th><th class="c-vg" scope="col">Zuschauergruppen</th>
          <th class="c-guide" scope="col">Programmdaten</th><th class="c-on" scope="col">Ein</th><th class="c-warm" scope="col">Bereithalten</th><th class="c-act" scope="col"><span class="sr">Aktionen</span></th>
        </tr></thead>
        <tbody data-rove="sd">${rows.map((c, i) => sdRow(c, i)).join('')}</tbody></table></div>
      ${pager('sd', ui.sd.page, pages, ui.sd.size, res.hits.length)}`}
    </div>
  </div>`;
}

/* ---------- row actions ---------- */
CHG['sd-sort'] = (v) => { ui.sd.sort = v; ui.sd.page = 1; render(); };
CHG['sd-row'] = (on, el) => {
  const id = Number(el.dataset.id);
  const idx = Number(el.dataset.idx);
  const rows = sdPage(sdResult());
  if (shiftHeld() && ui.sd.lastIdx != null) {
    const [a, b] = [Math.min(idx, ui.sd.lastIdx), Math.max(idx, ui.sd.lastIdx)];
    for (let i = a; i <= b; i += 1) setSel(ui.sd.sel, rows[i].id, on);
  } else setSel(ui.sd.sel, id, on);
  ui.sd.lastIdx = idx;
  render();
};
CHG['sd-pageall'] = (on) => {
  const rows = sdPage(sdResult());
  for (const c of rows) setSel(ui.sd.sel, c.id, on);
  render();
};
ACT['sd-allhits'] = () => { ui.sd.sel = { all: true, ids: new Set(), except: new Set() }; ui.fallbackFocus = '[data-fid="sd-selnone"]'; render(); say(`Alle ${nf(sdResult().hits.length)} Treffer sind ausgewählt.`); };
ACT['sd-selnone'] = () => { ui.sd.sel = newSel(); ui.fallbackFocus = '[data-fid="sd-q"]'; render(); say('Auswahl aufgehoben.'); };
ACT['sd-on'] = (d) => {
  const c = S.byId.get(Number(d.id));
  if (c.enabled && c.watched) { openDialog('offConfirm', { ids: [c.id] }); return; }
  c.enabled = !c.enabled; bump(); render();
  say(`«${shown(c)}» ist ${c.enabled ? 'eingeschaltet' : 'ausgeschaltet'}.`);
};
ACT['sd-warm'] = (d) => {
  const c = S.byId.get(Number(d.id));
  if (!c.keepWarm && !warmAllowed([c.id])) return;
  c.keepWarm = !c.keepWarm; bump(); render();
  say(`«${shown(c)}» wird ${c.keepWarm ? 'bereitgehalten' : 'nicht mehr bereitgehalten'}.`);
};
ACT['sd-check'] = (d) => { const c = S.byId.get(Number(d.id)); toast(`«${esc(shown(c))}» wird geprüft, sobald ein Empfangsplatz frei ist.`); };
ACT['sd-edit'] = (d) => openDialog('channel', { id: Number(d.id), draft: null });
ACT.nav = (d) => go(d.to);

function warmAllowed(ids) {
  const per = {};
  for (const c of mine()) if (c.keepWarm) per[c.src] = (per[c.src] ?? 0) + 1;
  for (const id of ids) { const c = S.byId.get(id); if (!c.keepWarm) per[c.src] = (per[c.src] ?? 0) + 1; }
  const over = Object.entries(per).find(([s, n]) => n > Math.max(0, src(s).slots - 1));
  if (over) {
    toast(`Bereithalten geht je Zugang nur für so viele Sender, wie er Empfangsplätze hat, weniger einen. «${esc(src(over[0]).name)}» hat ${src(over[0]).slots} Plätze.`, 'bad');
    return false;
  }
  return true;
}

/* ---------- bulk ---------- */
function sdSelected() { return selIds(ui.sd.sel, sdResult().hits).map((id) => S.byId.get(id)); }
function bulkDone(n, text = 'geändert') {
  ui.sd.sel = newSel();
  bump();
  ui.fallbackFocus = '[data-fid="sd-q"]';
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
    case 'warmOn': if (warmAllowed(ids)) { list.forEach((c) => { c.keepWarm = true; }); bulkDone(list.length, 'werden bereitgehalten'); } break;
    case 'warmOff': list.forEach((c) => { c.keepWarm = false; }); bulkDone(list.length, 'werden nicht mehr bereitgehalten'); break;
    case 'addGroup': openDialog('bulkGroup', { ids, mode: 'add', target: '', newName: '' }); break;
    case 'removeGroup': openDialog('bulkGroup', { ids, mode: 'remove', target: '' }); break;
    case 'number': openDialog('bulkNumber', { ids, start: String(lastNumber() + 1), order: 'list' }); break;
    case 'guide': openDialog('bulkGuide', { ids, how: list.some((c) => c.guide === 'suggest') ? 'suggest' : 'source', source: 'ps' }); break;
    case 'remove': openDialog('removeConfirm', { ids }); break;
    default: break;
  }
};

DIALOGS.offConfirm = ({ ids }) => {
  const list = ids.map((id) => S.byId.get(id));
  const watched = list.filter((c) => c.watched && c.enabled);
  return {
    title: list.length === 1 ? `«${esc(shown(list[0]))}» ausschalten?` : `${nf(list.length)} Sender ausschalten?`,
    body: `<p>Gerade wird geschaut. Das Bild stoppt auf diesen Geräten innert Sekunden:</p>
      <ul class="plain">${watched.map((c) => `<li><b>${esc(shown(c))}</b>: ${esc(c.watched)}</li>`).join('')}</ul>
      <p class="muted">Einschalten stellt alles wieder her.</p>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(`${nf(list.length)} ausschalten`, 'offDo', { kind: 'primary', fid: 'dlg-ok' })}`,
  };
};
ACT.offDo = () => {
  const { ids } = dlgState.props;
  ids.forEach((id) => { const c = S.byId.get(id); c.enabled = false; c.watched = ''; });
  closeDialog(); bulkDone(ids.length, 'ausgeschaltet');
};

DIALOGS.bulkGroup = (p) => {
  const n = p.ids.length;
  if (p.mode === 'remove') {
    const counts = new Map();
    for (const id of p.ids) for (const g of S.byId.get(id).vgroups) counts.set(g, (counts.get(g) ?? 0) + 1);
    const opts = [...counts.entries()].sort((a, b) => b[1] - a[1]);
    return {
      title: `${nf(n)} Sender aus einer Gruppe entfernen`,
      body: opts.length ? `<div class="fld"><label for="bg-t">Gruppe</label><select id="bg-t" class="sel" data-change="dlg-set" data-key="target" data-fid="bg-t">
        <option value="">Gruppe wählen</option>${opts.map(([g, k]) => `<option value="${g}"${String(g) === p.target ? ' selected' : ''}>${esc(vgroup(g)?.name)} (${nf(k)} der Auswahl)</option>`).join('')}</select>
        <span class="hint">Die Sender bleiben übernommen; sie stehen danach nur nicht mehr in dieser Gruppe.</span></div>`
        : '<p>Keiner der ausgewählten Sender steht in einer Gruppe.</p>',
      actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn('Entfernen', 'bulkGroupDo', { kind: 'primary', fid: 'dlg-ok', disabled: !p.target })}`,
    };
  }
  const groups = [...S.vgroups].sort((a, b) => a.name.localeCompare(b.name, 'de'));
  return {
    title: `${nf(n)} Sender zu einer Gruppe hinzufügen`,
    body: `<div class="fld"><label for="bg-t">Gruppe</label><select id="bg-t" class="sel" data-change="dlg-set" data-key="target" data-fid="bg-t">
      <option value="">Gruppe wählen</option><option value="new"${p.target === 'new' ? ' selected' : ''}>Neue Gruppe …</option>
      ${groups.map((g) => `<option value="${g.id}"${String(g.id) === p.target ? ' selected' : ''}>${esc(g.name)}${g.hidden ? ' (ausgeblendet)' : ''}</option>`).join('')}</select>
      <span class="hint">Ein Sender kann in mehreren Gruppen stehen. Neue kommen an das Ende der Gruppe.</span></div>
      ${p.target === 'new' ? `<div class="fld"><label for="bg-n">Name der neuen Gruppe</label><input id="bg-n" class="inp" value="${esc(p.newName)}" data-input="dlg-text" data-key="newName" data-delay="0" data-fid="bg-n"></div>` : ''}`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn('Hinzufügen', 'bulkGroupDo', { kind: 'primary', fid: 'dlg-ok', disabled: !p.target || (p.target === 'new' && !p.newName.trim()) })}`,
  };
};
CHG['dlg-set'] = (v, el) => { dlgState.props[el.dataset.key] = v; drawDialog(); };
INP['dlg-text'] = (v, el) => { dlgState.props[el.dataset.key] = v; drawDialog(); };
ACT.bulkGroupDo = () => {
  const p = dlgState.props;
  let gid = Number(p.target);
  if (p.mode === 'add' && p.target === 'new') {
    const g = { id: S.nextGroupId++, name: p.newName.trim(), origin: null, hidden: false };
    S.vgroups.push(g); gid = g.id;
  }
  for (const id of p.ids) {
    const c = S.byId.get(id);
    if (p.mode === 'add' && !c.vgroups.includes(gid)) c.vgroups.push(gid);
    if (p.mode === 'remove') c.vgroups = c.vgroups.filter((x) => x !== gid);
  }
  const name = vgroup(gid)?.name ?? '';
  closeDialog(); bulkDone(p.ids.length, p.mode === 'add' ? `in «${esc(name)}»` : `aus «${esc(name)}» entfernt`);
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
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(`${nf(list.length)} nummerieren`, 'bulkNumberDo', { kind: 'primary', fid: 'dlg-ok', disabled: !valid || over })}`,
    plan,
  };
};
ACT.bulkNumberDo = () => {
  const { plan } = DIALOGS.bulkNumber(dlgState.props);
  for (const [c, n] of plan) c.number = n;
  closeDialog(); bulkDone(plan.length, `nummeriert ab ${plan[0]?.[1]}`);
};

DIALOGS.bulkGuide = (p) => {
  const list = p.ids.map((id) => S.byId.get(id));
  const sugg = list.filter((c) => c.guide === 'suggest').length;
  const g = S.guideSources.find((x) => x.id === p.source);
  const opts = S.guideSources.map((x) => `<option value="${x.id}"${x.id === p.source ? ' selected' : ''}>${esc(x.name)}${x.state === 'never' ? ' (noch nie geladen)' : ''}</option>`).join('');
  return {
    title: `Programmdaten für ${nf(list.length)} Sender`,
    body: `<fieldset class="fld"><legend>Was soll geschehen?</legend>
      <label class="rad"><input type="radio" name="bg-h" value="suggest" data-change="dlg-set" data-key="how" data-fid="bgh-1"${p.how === 'suggest' ? ' checked' : ''}${sugg ? '' : ' disabled'}> Vorschläge bestätigen <span class="muted">(${nf(sugg)} der Auswahl haben einen)</span></label>
      <label class="rad"><input type="radio" name="bg-h" value="source" data-change="dlg-set" data-key="how" data-fid="bgh-2"${p.how === 'source' ? ' checked' : ''}> In einer bestimmten Programmquelle suchen</label>
      <label class="rad"><input type="radio" name="bg-h" value="none" data-change="dlg-set" data-key="how" data-fid="bgh-3"${p.how === 'none' ? ' checked' : ''}> Keine Programmdaten</label></fieldset>
      ${p.how === 'source' ? `<div class="fld"><label for="bg-s">Programmquelle</label><select id="bg-s" class="sel" data-change="dlg-set" data-key="source" data-fid="bg-s">${opts}</select>
        <span class="hint">Der Server sucht jeden Sender in dieser Quelle: zuerst nach Kennung, dann nach dem vollen Namen. Was nicht sicher passt, wird ein Vorschlag. Bestätigte Zuordnungen bleiben.</span></div>
        ${g?.state === 'never' ? `<div class="notice info"><div class="nt">${icon('info', 18)}<p>«${esc(g.name)}» ist noch nie geladen worden. Sie wird jetzt geladen; die Sender zeigen bis dahin «Wird geladen».</p></div></div>` : ''}` : ''}
      ${p.how === 'none' ? '<p class="muted">Die Sender zeigen danach keine laufende Sendung, auch nicht nach dem nächsten Laden.</p>' : ''}`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(p.how === 'suggest' ? `${nf(sugg)} bestätigen` : p.how === 'none' ? 'Entfernen' : 'Zuordnen', 'bulkGuideDo', { kind: 'primary', fid: 'dlg-ok' })}`,
  };
};
ACT.bulkGuideDo = () => {
  const p = dlgState.props;
  const list = p.ids.map((id) => S.byId.get(id));
  closeDialog();
  if (p.how === 'suggest') { const s = list.filter((c) => c.guide === 'suggest'); s.forEach((c) => { c.guide = 'manual'; }); bulkDone(s.length, 'haben ihren Vorschlag bestätigt'); return; }
  if (p.how === 'none') { list.forEach((c) => { c.guide = 'none'; c.guideSrc = null; }); bulkDone(list.length, 'haben keine Programmdaten mehr'); return; }
  const g = S.guideSources.find((x) => x.id === p.source);
  list.forEach((c) => { c.guide = 'loading'; c.pendingGuide = g.id; });
  if (g.state === 'never' || g.state === 'failed' || g.state === 'ok') { g.state = S.guideSources.some((x) => x.state === 'running') ? 'queued' : 'running'; g.pct = 0; }
  bulkDone(list.length, `suchen ihre Programmdaten in «${esc(g.name)}»`);
};

DIALOGS.removeConfirm = ({ ids }) => {
  const list = ids.map((id) => S.byId.get(id));
  const watched = list.filter((c) => c.watched && c.enabled);
  const empty = emptyAfterRemoval(ids);
  const follow = new Set();
  for (const c of list) { const sg = sgroupOf(c); if (sg.follow) follow.add(sg.name); }
  return {
    title: `${nf(list.length)} Sender aus deinen Sendern entfernen?`,
    body: `<ul class="facts">
      <li>Sie verschwinden bei den Zuschauern sofort${watched.length ? `; gerade geschaut: ${watched.map((c) => `«${esc(shown(c))}» (${esc(c.watched)})`).join(', ')}` : ''}.</li>
      <li>Sie bleiben im Angebot ihrer Quelle. Von dort holst du sie jederzeit zurück, samt eigenem Namen und bestätigten Programmdaten.</li>
      <li>Logos und Programmdaten holt der Server für sie nicht mehr.</li>
      ${empty.length ? `<li>${pl(empty.length, 'Gruppe wird', 'Gruppen werden')} leer und ${empty.length === 1 ? 'fällt' : 'fallen'} weg${empty.length <= 4 ? `: ${empty.map((g) => `«${esc(g.name)}»`).join(', ')}` : ''}. Eigene Gruppen bleiben, auch leer.</li>` : ''}
      ${follow.size ? `<li>${pl(follow.size, 'ganz übernommene Gruppe der Quelle bringt', 'ganz übernommene Gruppen der Quelle bringen')} beim Abgleich keine neuen Sender mehr.</li>` : ''}
    </ul>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(`${nf(list.length)} entfernen`, 'removeDo', { kind: 'danger', fid: 'dlg-ok' })}`,
  };
};
ACT.removeDo = () => {
  const { ids } = dlgState.props;
  for (const id of ids) {
    const c = S.byId.get(id);
    const sg = sgroupOf(c);
    untakeChannel(c);
    sg.follow = false;
  }
  const dropped = dropEmptySourceGroups();
  endLegacyPrep();
  closeDialog();
  bulkDone(ids.length, `entfernt${dropped ? `, ${pl(dropped, 'Gruppe', 'Gruppen')} weggefallen` : ''}`);
};

/* ---------- one channel ---------- */
DIALOGS.channel = (p) => {
  const c = S.byId.get(p.id);
  if (!p.draft) p.draft = { own: c.own, number: String(c.number ?? ''), groups: [...c.vgroups], gq: '' };
  const d = p.draft;
  const sg = sgroupOf(c);
  const num = Number(d.number);
  const clash = d.number && mine().some((x) => x.id !== c.id && x.number === num);
  const badNum = d.number && (!Number.isInteger(num) || num < 1 || num > 99999);
  const gq = d.gq.toLowerCase();
  const all = [...S.vgroups].sort((a, b) => a.name.localeCompare(b.name, 'de'));
  const chosen = all.filter((g) => d.groups.includes(g.id));
  const matches = all.filter((g) => !d.groups.includes(g.id) && (!gq || g.name.toLowerCase().includes(gq))).slice(0, 8);
  return {
    title: `«${esc(shown(c))}» bearbeiten`,
    body: `<dl class="kv"><dt>Quelle</dt><dd>${esc(src(c.src).name)}</dd><dt>Gruppe der Quelle</dt><dd>${esc(sg.name)}</dd><dt>Name in der Quelle</dt><dd>${esc(c.name)}</dd><dt>Programmdaten</dt><dd>${guideCell(c)}</dd></dl>
      <div class="fld"><label for="ch-own">Eigener Name</label><input id="ch-own" class="inp" value="${esc(d.own)}" placeholder="${esc(c.name)}" data-input="ch-text" data-key="own" data-delay="0" data-fid="ch-own"><span class="hint">Leer: der Name aus der Quelle, «${esc(c.name)}».</span></div>
      <div class="fld"><label for="ch-num">Nummer</label><input id="ch-num" class="inp num" inputmode="numeric" value="${esc(d.number)}" data-input="ch-text" data-key="number" data-delay="200" data-fid="ch-num"${clash || badNum ? ' aria-invalid="true"' : ''}>
        <span class="${clash || badNum ? 'hint err' : 'hint'}">${clash ? 'Diese Nummer hat schon ein anderer Sender.' : badNum ? 'Eine ganze Zahl von 1 bis 99999.' : 'Jede Nummer gibt es nur einmal; die Senderliste der Zuschauer folgt ihr.'}</span></div>
      <fieldset class="fld"><legend>Gruppen</legend>
        <ul class="flist">${chosen.map((g) => `<li>${checkbox(true, 'ch-group', g.name, { fid: `ch-g-${g.id}`, data: { id: g.id }, visibleLabel: esc(g.name) + (g.hidden ? ' <span class="muted">(ausgeblendet)</span>' : '') })}</li>`).join('') || '<li class="muted">In keiner Gruppe: nur in «Alle».</li>'}</ul>
        <label class="fld fsearch"><span class="sr">Gruppe suchen</span><input class="inp sm" type="search" placeholder="Weitere Gruppe suchen" value="${esc(d.gq)}" data-input="ch-text" data-key="gq" data-delay="0" data-fid="ch-gq"></label>
        <ul class="flist">${matches.map((g) => `<li>${checkbox(false, 'ch-group', g.name, { fid: `ch-g-${g.id}`, data: { id: g.id }, visibleLabel: esc(g.name) })}</li>`).join('')}</ul>
        <span class="hint">Zuschauer wählen Sender nach Gruppe; ein Sender kann in mehreren sein.</span></fieldset>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn('Speichern', 'chSave', { kind: 'primary', fid: 'dlg-ok', disabled: clash || badNum })}`,
  };
};
INP['ch-text'] = (v, el) => { dlgState.props.draft[el.dataset.key] = v; drawDialog(); };
CHG['ch-group'] = (on, el) => {
  const d = dlgState.props.draft;
  const id = Number(el.dataset.id);
  d.groups = on ? [...d.groups, id] : d.groups.filter((x) => x !== id);
  drawDialog();
};
ACT.chSave = () => {
  const p = dlgState.props;
  const c = S.byId.get(p.id);
  c.own = p.draft.own.trim();
  c.number = p.draft.number ? Number(p.draft.number) : null;
  c.vgroups = p.draft.groups;
  closeDialog(); bump(); render();
  toast(`«${esc(shown(c))}» ist gespeichert.`, 'ok');
};
