/* «Gruppen» at scale, «Programmdaten» with loading one source at a time, and the strip «Unterwegs»
   that says what the server still fetches for freshly taken channels. */
'use strict';

/* ---------- Unterwegs ---------- */
function prepStrip() {
  const p = S.prep;
  const loads = S.guideSources.filter((g) => (g.state === 'running' || g.state === 'queued') && !(p?.kind === 'new' && p.guide.id === g.id && p.guide.state !== 'done'));
  if (!p && !loads.length) return '';
  const lines = [];
  const bar = (pct, id = '') => `<span class="pbar"${id ? ` ` : ''}><span${id ? ` id="${id}"` : ''} style="width:${pct}%"></span></span>`;
  let done = false;
  let tail = '';
  if (p?.kind === 'legacy') {
    const gs = S.guideSources.find((g) => g.id === p.guide.id);
    lines.push(`<li><span class="pl">Logos</span><span class="pv"><b id="prep-legacy-n">${nf(p.logosDone)}</b> von ${nf(p.logosTotal)} Sendern geholt</span>${bar((p.logosDone / p.logosTotal) * 100, 'prep-legacy-bar')}</li>`);
    lines.push(`<li><span class="pl">Programmdaten</span><span class="pv">«${esc(gs.name)}» wartet, bis die Logos fertig sind</span></li>`);
    tail = '<p class="muted small">So läuft es heute: Der Server holt Logos für jeden Sender der Quelle, die Programmdaten erst danach. Mit dem Angebot holt er beides nur für übernommene Sender, und die Programmdaten warten nicht auf die Logos.</p>';
  }
  if (p?.kind === 'new') {
    const list = p.ids.map((id) => S.byId.get(id)).filter((c) => c.taken);
    const gs = S.guideSources.find((g) => g.id === p.guide.id);
    done = p.logosDone >= p.logosTotal && p.guide.state === 'done';
    lines.push(`<li><span class="pl">Logos</span><span class="pv"><b>${nf(p.logosDone)}</b> von ${nf(p.logosTotal)} geholt${p.noLogo ? ` · ${pl(p.noLogo, 'Sender liefert', 'Sender liefern')} in der Quelle keins` : ''}</span>${p.logosTotal ? bar((p.logosDone / p.logosTotal) * 100) : ''}</li>`);
    const found = list.filter((c) => c.guide === 'auto' || c.guide === 'manual').length;
    const sugg = list.filter((c) => c.guide === 'suggest').length;
    const none = list.filter((c) => c.guide === 'none');
    const srcNames = [...new Set(list.filter((c) => c.guideSrc).map((c) => S.guideSources.find((x) => x.id === c.guideSrc)?.name))].filter(Boolean);
    const gtxt = p.guide.state === 'queued' ? `«${esc(gs.name)}» wartet auf einen freien Platz`
      : p.guide.state === 'running' ? `«${esc(gs.name)}» wird geladen, ${p.guide.pct} %`
        : `${nf(found)} zugeordnet${sugg ? `, ${nf(sugg)} mit Vorschlag` : ''}${none.length ? `, ${nf(none.length)} ohne` : ''}${srcNames.length ? ` · aus ${srcNames.map((n) => `«${esc(n)}»`).join(' und ')}` : ` · gesucht in «${esc(gs.name)}»`}`;
    lines.push(`<li><span class="pl">Programmdaten</span><span class="pv">${gtxt}</span>${p.guide.state === 'running' ? bar(p.guide.pct) : ''}</li>`);
    if (done && none.length) {
      tail = `<p class="pv small">${pl(none.length, 'Sender hat', 'Sender haben')} noch keine Programmdaten. Vielleicht hat eine andere Programmquelle ${none.length === 1 ? 'ihn' : 'sie'}.</p>
        <span class="aacts">${btn('In anderer Programmquelle suchen …', 'prepGuide', { kind: 'secondary', fid: 'prep-guide' })}${btn('Diese Sender zeigen', 'prepShow', { kind: 'ghost', fid: 'prep-show' })}</span>`;
    }
  }
  for (const g of loads) {
    const k = S.channels.filter((c) => c.taken && c.pendingGuide === g.id).length;
    lines.push(`<li><span class="pl">Programmdaten</span><span class="pv">«${esc(g.name)}» ${g.state === 'queued' ? 'wartet auf einen freien Platz' : `wird geladen, ${g.pct} %`}${k ? ` · für ${pl(k, 'Sender', 'Sender')}` : ''}</span>${g.state === 'running' ? bar(g.pct) : ''}</li>`);
  }
  const n = p?.kind === 'new' ? p.ids.length : 0;
  const title = p?.kind === 'legacy' ? 'Unterwegs: Logos und Programmdaten'
    : p?.kind === 'new' ? (done ? `Fertig vorbereitet: ${pl(n, 'neu übernommener Sender', 'neu übernommene Sender')}` : `Unterwegs: ${pl(n, 'neu übernommener Sender', 'neu übernommene Sender')}`)
      : 'Unterwegs: Programmdaten';
  return `<section class="${cls('prep', done && 'is-done')}" id="prep" aria-label="Unterwegs">
    <div class="preph">${done ? icon('check', 18) : '<span class="pulse" aria-hidden="true"></span>'}<h2>${title}</h2>
      ${done || p?.kind === 'legacy' ? btn('Ausblenden', 'prepHide', { kind: 'ghost', fid: 'prep-hide', aria: 'Hinweis Unterwegs ausblenden' }) : btn('Hintergrundjobs', 'prepJobs', { kind: 'ghost', fid: 'prep-jobs' })}</div>
    <ul class="prepl">${lines.join('')}</ul>${tail}</section>`;
}
ACT.prepHide = () => { S.prep = null; ui.fallbackFocus = '#page-title'; render(); };
ACT.prepJobs = () => toast('Führt zur Seite «Hintergrundjobs» (unverändert).');
ACT.prepGuide = () => {
  const ids = S.prep.ids.filter((id) => S.byId.get(id).guide === 'none');
  openDialog('bulkGuide', { ids, how: 'source', source: 'ps' });
};
ACT.prepShow = () => {
  ui.sd.f = { guide: ['none'], src: [S.byId.get(S.prep.ids[0]).src] };
  ui.sd.q = ''; ui.sd.sel = newSel(); ui.sd.page = 1;
  go('#/sender');
};

/* ---------- Gruppen ---------- */
ui.gr = { q: '', origin: '', show: 'all', page: 1, size: 50, sel: newSel() };

function groupCounts() {
  const m = new Map();
  for (const c of S.channels) if (c.taken) for (const id of c.vgroups) m.set(id, (m.get(id) ?? 0) + 1);
  return m;
}
function grFiltered(counts) {
  const q = ui.gr.q.toLowerCase();
  return S.vgroups.filter((g) => {
    if (q && !g.name.toLowerCase().includes(q)) return false;
    if (ui.gr.origin === 'own' && g.origin !== null) return false;
    if (ui.gr.origin && ui.gr.origin !== 'own' && g.origin !== ui.gr.origin) return false;
    if (ui.gr.show === 'shown' && g.hidden) return false;
    if (ui.gr.show === 'hidden' && !g.hidden) return false;
    if (ui.gr.show === 'empty' && (counts.get(g.id) ?? 0) > 0) return false;
    return true;
  });
}
function grChanged() { const had = ui.gr.sel.all || ui.gr.sel.ids.size; ui.gr.sel = newSel(); ui.gr.page = 1; render(); if (had) say('Die Auswahl ist aufgehoben, weil sich die Filter geändert haben.'); }

function gruppenPage() {
  const counts = groupCounts();
  const list = grFiltered(counts);
  const pages = Math.max(1, Math.ceil(list.length / ui.gr.size));
  ui.gr.page = Math.min(ui.gr.page, pages);
  const rows = list.slice((ui.gr.page - 1) * ui.gr.size, ui.gr.page * ui.gr.size);
  const filtered = ui.gr.q || ui.gr.origin || ui.gr.show !== 'all';
  const sel = ui.gr.sel;
  const n = selCount(sel, list);
  const pageAll = rows.length && rows.every((g) => isSel(sel, g.id));
  const head = rows.some((g) => isSel(sel, g.id)) ? (pageAll ? true : 'mixed') : false;
  const origins = [...new Set(S.vgroups.map((g) => g.origin).filter(Boolean))];
  const hiddenN = S.vgroups.filter((g) => g.hidden).length;
  const emptyN = S.vgroups.filter((g) => !(counts.get(g.id) > 0)).length;
  const originChip = (g) => (g.origin ? `<span class="origin">aus «${esc(src(g.origin)?.name ?? g.origin)}»</span>` : '<span class="origin own">eigene</span>');
  return `<p class="lead">Zuschauer wählen Sender nach Gruppe, in dieser Reihenfolge. Eine Gruppe entsteht, wenn du sie anlegst oder eine Gruppe der Quelle ganz übernimmst; die übrigen Gruppen der Quelle bleiben im Angebot.</p>
  <div class="toolbar">
    <label class="fld grow"><span class="sr">Gruppen suchen</span><span class="inpw">${icon('search', 16)}<input class="inp" type="search" placeholder="Gruppen suchen" value="${esc(ui.gr.q)}" data-input="gr-q" data-fid="gr-q"></span></label>
    <label class="fld inline"><span>Herkunft</span><select class="sel sm" data-change="gr-origin" data-fid="gr-origin">
      <option value="">Alle</option><option value="own"${ui.gr.origin === 'own' ? ' selected' : ''}>Eigene</option>
      ${origins.map((o) => `<option value="${o}"${ui.gr.origin === o ? ' selected' : ''}>Aus «${esc(src(o)?.name ?? o)}»</option>`).join('')}</select></label>
    <div class="seg" role="group" aria-label="Gruppen zeigen">${[['all', `Alle ${nf(S.vgroups.length)}`], ['shown', 'Eingeblendete'], ['hidden', `Ausgeblendete ${nf(hiddenN)}`], ['empty', `Leere ${nf(emptyN)}`]].map(([v, t]) =>
      `<button type="button" aria-pressed="${ui.gr.show === v}" data-act="gr-show" data-v="${v}" data-fid="gr-show-${v}">${t}</button>`).join('')}</div>
    ${btn('Gruppe hinzufügen', 'grAdd', { kind: 'primary', ic: 'plus', fid: 'gr-add' })}
  </div>
  <div class="rhead"><div class="rcount" aria-live="polite"><strong>${pl(list.length, 'Gruppe', 'Gruppen')}</strong><span>${filtered ? ` von ${nf(S.vgroups.length)}` : ''}</span></div>
    ${filtered ? '<span class="muted small">Reihenfolge ändern geht in der ungefilterten Liste.</span>' : ''}</div>
  ${n ? `<div class="bulk" role="region" aria-label="Aktionen für die ausgewählten Gruppen"><div class="bulk1"><strong class="seln">${pl(n, 'Gruppe', 'Gruppen')} ausgewählt</strong>
      ${!sel.all && pageAll && list.length > rows.length ? `<button type="button" class="lnk strong" data-act="gr-allhits" data-fid="gr-allhits">Alle ${nf(list.length)} Treffer auswählen</button>` : ''}
      ${sel.all ? '<span class="selnote">Alle Treffer über alle Seiten.</span>' : ''}
      <button type="button" class="lnk" data-act="gr-selnone" data-fid="gr-selnone">Auswahl aufheben</button></div>
    <div class="bulk2">${btn('Ausblenden', 'grBulk', { data: { kind: 'hide' }, fid: 'grb-hide' })}${btn('Einblenden', 'grBulk', { data: { kind: 'show' }, fid: 'grb-show' })}${btn('Löschen …', 'grBulk', { kind: 'dq', data: { kind: 'del' }, fid: 'grb-del' })}</div></div>` : ''}
  <div class="tblw"><table class="tbl gr" aria-label="Gruppen, Seite ${ui.gr.page} von ${pages}">
    <thead><tr><th class="c-sel" scope="col">${checkbox(head, 'gr-pageall', 'Alle Gruppen dieser Seite auswählen', { fid: 'gr-pageall' })}</th><th class="c-ord" scope="col"><span class="sr">Reihenfolge</span></th>
      <th class="c-name" scope="col">Name</th><th class="c-n" scope="col">Sender</th><th class="c-hid" scope="col">Ausgeblendet</th><th class="c-act" scope="col"><span class="sr">Aktionen</span></th></tr></thead>
    <tbody data-rove="gr">${rows.map((g) => {
      const i = S.vgroups.indexOf(g);
      return `<tr data-row="${g.id}" class="${isSel(sel, g.id) ? 'is-sel' : ''}">
        <td class="c-sel">${checkbox(isSel(sel, g.id), 'gr-row', `${g.name} auswählen`, { fid: `gr-r-${g.id}`, data: { id: g.id, col: 0 } })}</td>
        <td class="c-ord">${btn(icon('up', 16), 'grMove', { kind: 'ghost icon', data: { id: g.id, d: -1, col: 1 }, fid: `gr-u-${g.id}`, aria: `${g.name} nach oben`, disabled: filtered || i === 0 })}${btn(icon('down', 16), 'grMove', { kind: 'ghost icon', data: { id: g.id, d: 1, col: 2 }, fid: `gr-d-${g.id}`, aria: `${g.name} nach unten`, disabled: filtered || i === S.vgroups.length - 1 })}</td>
        <th scope="row" class="c-name"><div class="nmt"><div class="n1"><span class="clip">${esc(g.name)}</span>${g.hidden ? chip('Ausgeblendet', 'warn') : ''}</div><div class="n2">${originChip(g)}</div></div></th>
        <td class="c-n">${nf(counts.get(g.id) ?? 0)}</td>
        <td class="c-hid"><span class="lab">Ausgeblendet</span>${sw(g.hidden, 'grHide', `${g.name} ausgeblendet`, { fid: `gr-h-${g.id}`, data: { id: g.id, col: 3 } })}</td>
        <td class="c-act">${btn('Sender ordnen', 'grArrange', { kind: 'ghost', data: { id: g.id, col: 4 }, fid: `gr-a-${g.id}`, aria: `Sender von ${g.name} ordnen` })}${btn('Umbenennen', 'grRename', { kind: 'ghost', data: { id: g.id, col: 5 }, fid: `gr-n-${g.id}`, aria: `${g.name} umbenennen` })}${btn('Löschen', 'grDelOne', { kind: 'ghost', data: { id: g.id, col: 6 }, fid: `gr-x-${g.id}`, aria: `${g.name} löschen` })}</td></tr>`;
    }).join('') || `<tr><td colspan="6" class="empty">Keine Gruppe passt.</td></tr>`}</tbody></table></div>
  ${pager('gr', ui.gr.page, pages, ui.gr.size, list.length)}`;
}
INP['gr-q'] = (v) => { ui.gr.q = v.trim(); grChanged(); };
CHG['gr-origin'] = (v) => { ui.gr.origin = v; grChanged(); };
ACT['gr-show'] = (d) => { ui.gr.show = d.v; grChanged(); };
ACT['gr-page'] = (d) => { ui.gr.page = Number(d.to); render(); };
CHG['gr-size'] = (v) => { ui.gr.size = Number(v); ui.gr.page = 1; render(); };
CHG['gr-row'] = (on, el) => { setSel(ui.gr.sel, Number(el.dataset.id), on); render(); };
CHG['gr-pageall'] = (on) => {
  const list = grFiltered(groupCounts());
  list.slice((ui.gr.page - 1) * ui.gr.size, ui.gr.page * ui.gr.size).forEach((g) => setSel(ui.gr.sel, g.id, on));
  render();
};
ACT['gr-allhits'] = () => { ui.gr.sel = { all: true, ids: new Set(), except: new Set() }; ui.fallbackFocus = '[data-fid="gr-selnone"]'; render(); };
ACT['gr-selnone'] = () => { ui.gr.sel = newSel(); ui.fallbackFocus = '[data-fid="gr-q"]'; render(); };
ACT.grMove = (d) => {
  const i = S.vgroups.findIndex((g) => g.id === Number(d.id));
  const j = i + Number(d.d);
  if (j < 0 || j >= S.vgroups.length) return;
  [S.vgroups[i], S.vgroups[j]] = [S.vgroups[j], S.vgroups[i]];
  bump(); render();
  say(`«${S.vgroups[j].name}» steht jetzt an Stelle ${j + 1}.`);
};
ACT.grHide = (d) => {
  const g = vgroup(Number(d.id));
  g.hidden = !g.hidden; bump(); render();
  say(g.hidden ? `«${g.name}» ist ausgeblendet.` : `«${g.name}» ist wieder eingeblendet.`);
};
ACT.grArrange = () => toast('«Sender ordnen» bleibt wie gebaut (zwei Spalten).');
ACT.grRename = (d) => { const g = vgroup(Number(d.id)); openDialog('grName', { id: g.id, name: g.name }); };
ACT.grAdd = () => openDialog('grName', { id: null, name: '' });
DIALOGS.grName = (p) => {
  const taken = S.vgroups.some((g) => g.id !== p.id && g.name.toLowerCase() === p.name.trim().toLowerCase());
  return {
    title: p.id ? `«${esc(vgroup(p.id).name)}» umbenennen` : 'Gruppe hinzufügen',
    body: `<div class="fld"><label for="gn">Name</label><input id="gn" class="inp" value="${esc(p.name)}" data-input="dlg-text" data-key="name" data-delay="0" data-fid="gn"${taken ? ' aria-invalid="true"' : ''}>
      <span class="${taken ? 'hint err' : 'hint'}">${taken ? 'Diese Gruppe gibt es schon.' : 'Jeden Namen gibt es nur einmal.'}</span></div>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(p.id ? 'Speichern' : 'Hinzufügen', 'grNameDo', { kind: 'primary', fid: 'dlg-ok', disabled: taken || !p.name.trim() })}`,
  };
};
ACT.grNameDo = () => {
  const p = dlgState.props;
  if (p.id) vgroup(p.id).name = p.name.trim();
  else S.vgroups.push({ id: S.nextGroupId++, name: p.name.trim(), origin: null, hidden: false });
  closeDialog(); bump(); render();
  toast(p.id ? `Umbenannt in «${esc(p.name.trim())}».` : `«${esc(p.name.trim())}» ist hinzugefügt.`, 'ok');
};
ACT.grDelOne = (d) => openDialog('grDel', { ids: [Number(d.id)] });
ACT.grBulk = (d) => {
  const ids = selIds(ui.gr.sel, grFiltered(groupCounts()));
  if (d.kind === 'del') { openDialog('grDel', { ids }); return; }
  ids.forEach((id) => { vgroup(id).hidden = d.kind === 'hide'; });
  ui.gr.sel = newSel(); bump(); ui.fallbackFocus = '[data-fid="gr-q"]'; render();
  toast(`${pl(ids.length, 'Gruppe', 'Gruppen')} ${d.kind === 'hide' ? 'ausgeblendet' : 'eingeblendet'}.`, 'ok');
};
DIALOGS.grDel = ({ ids }) => {
  const set = new Set(ids);
  const counts = groupCounts();
  const chans = mine().filter((c) => c.vgroups.some((id) => set.has(id)));
  const orphan = chans.filter((c) => c.vgroups.every((id) => set.has(id))).length;
  const one = ids.length === 1 ? vgroup(ids[0]) : null;
  return {
    title: one ? `«${esc(one.name)}» löschen?` : `${nf(ids.length)} Gruppen löschen?`,
    body: `<ul class="facts">
      <li>${chans.length ? `${pl(chans.length, 'Sender bleibt', 'Sender bleiben')} übernommen; ${chans.length === 1 ? 'er steht' : 'sie stehen'} danach nur nicht mehr in ${ids.length === 1 ? 'dieser Gruppe' : 'diesen Gruppen'}.` : `In ${ids.length === 1 ? 'der Gruppe' : 'den Gruppen'} ist kein Sender.`}</li>
      ${orphan ? `<li>${pl(orphan, 'Sender steht', 'Sender stehen')} danach in keiner Gruppe mehr und ${orphan === 1 ? 'ist' : 'sind'} nur noch unter «Alle» zu finden.</li>` : ''}
      ${ids.some((id) => vgroup(id).origin) ? '<li>Ganz übernommene Gruppen der Quelle bringen neue Sender danach ohne Gruppe.</li>' : ''}
    </ul>${counts.size ? '' : ''}`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(ids.length === 1 ? 'Löschen' : `${nf(ids.length)} löschen`, 'grDelDo', { kind: 'danger', fid: 'dlg-ok' })}`,
  };
};
ACT.grDelDo = () => {
  const set = new Set(dlgState.props.ids);
  S.vgroups = S.vgroups.filter((g) => !set.has(g.id));
  for (const c of S.channels) if (c.vgroups.some((id) => set.has(id))) c.vgroups = c.vgroups.filter((id) => !set.has(id));
  closeDialog(); ui.gr.sel = newSel(); bump(); ui.fallbackFocus = '[data-fid="gr-q"]'; render();
  toast(`${pl(set.size, 'Gruppe', 'Gruppen')} gelöscht.`, 'ok');
};

/* ---------- Programmdaten ---------- */
function programmPage() {
  const m = mine();
  const cnt = (k) => m.filter((c) => guideKind(c) === k).length;
  const tiles = [['mapped', 'Zugeordnet', cnt('mapped')], ['suggest', 'Mit Vorschlag', cnt('suggest')], ['none', 'Ohne', cnt('none')], ['loading', 'Wird geladen', cnt('loading')]];
  const sugg = m.filter((c) => c.guide === 'suggest').slice(0, 6);
  const rows = S.guideSources.map((g) => {
    const waiting = S.channels.filter((c) => c.taken && c.pendingGuide === g.id).length;
    let state;
    let action;
    if (g.state === 'running') {
      state = `<span class="gload"><span class="pbar"><span style="width:${g.pct}%"></span></span><span>Wird geladen, ${g.pct} %</span></span>`;
      action = btn('Lädt …', 'noop', { fid: `gl-${g.id}`, disabled: true, data: { col: 0 } });
    } else if (g.state === 'queued') {
      state = '<span class="gstate">Wartet auf einen freien Platz</span>';
      action = btn('Wartet …', 'noop', { fid: `gl-${g.id}`, disabled: true, data: { col: 0 } });
    } else if (g.state === 'failed') {
      state = `${chip('Fehlgeschlagen', 'bad')}<span class="sub">${esc(g.error)}</span>`;
      action = btn('Nochmals laden', 'guideLoad', { fid: `gl-${g.id}`, data: { id: g.id, col: 0 }, aria: `${g.name} nochmals laden` });
    } else if (g.state === 'never') {
      state = '<span class="gstate none">Noch nie geladen</span>';
      action = btn('Laden', 'guideLoad', { kind: 'primary', fid: `gl-${g.id}`, data: { id: g.id, col: 0 }, aria: `${g.name} laden` });
    } else {
      state = `${chip('Geladen', 'ok')}<span class="sub">${esc(g.last)}</span>`;
      action = btn('Laden', 'guideLoad', { fid: `gl-${g.id}`, data: { id: g.id, col: 0 }, aria: `${g.name} jetzt laden` });
    }
    return `<tr data-row="${g.id}"><th scope="row" class="c-name"><div class="nmt"><div class="n1">${esc(g.name)}</div><div class="n2">${esc(g.origin)}</div></div></th>
      <td class="c-n">${nf(g.channels)}</td><td class="c-n">${g.programmes ? nf(g.programmes) : '–'}</td>
      <td class="c-st">${state}${waiting ? `<span class="sub">${pl(waiting, 'Sender wartet', 'Sender warten')} darauf</span>` : ''}</td><td class="c-act">${action}</td></tr>`;
  }).join('');
  return `${prepStrip()}
  <div class="stats" role="list">${tiles.map(([k, t, v]) => `<button type="button" class="stat" role="listitem" data-act="guideTile" data-k="${k}" data-fid="gt-${k}" aria-label="${t}: ${nf(v)} Sender, in «Sender» zeigen">
    <span class="v">${nf(v)}</span><span class="l">${t}</span></button>`).join('')}</div>
  <p class="muted small">Gezählt werden nur übernommene Sender. Ein Klick zeigt sie in «Sender», wo du sie gemeinsam zuordnen kannst.</p>
  <section class="card">
    <div class="cardh"><h2>Programmquellen</h2><span class="aacts">${btn('Alle laden', 'guideAll', { fid: 'g-all' })}${btn('Programmquelle hinzufügen', 'noopToast', { kind: 'primary', ic: 'plus', fid: 'g-add' })}</span></div>
    <p class="muted small">Jede Quelle lässt sich einzeln laden; mehrere laden nacheinander. Gespeichert werden nur Sendungen übernommener Sender.</p>
    <div class="tblw"><table class="tbl gs" aria-label="Programmquellen"><thead><tr><th scope="col">Name</th><th scope="col" class="c-n">Kanäle</th><th scope="col" class="c-n">Sendungen</th><th scope="col">Zustand</th><th scope="col"><span class="sr">Aktionen</span></th></tr></thead>
    <tbody data-rove="gs">${rows}</tbody></table></div>
  </section>
  ${band('g-sugg', 'Vorschläge', `${nf(cnt('suggest'))} offen`, sugg.length ? `<p class="muted small">Diese Sender konnte der Server nicht sicher zuordnen. Bestätige den Vorschlag, wähle einen anderen oder «Keine». Viele auf einmal: in «Sender» filtern und «Programmdaten …».</p>
    <ul class="sugg">${sugg.map((c) => `<li><span class="clip"><b>${esc(shown(c))}</b> <span class="muted">→ ${esc(shown(c).replace(/\s(HD|FHD|SD|4K)$/, ''))} (Jetzt: Abendprogramm, 20:15 – 21:45)</span></span>
      <span class="aacts">${btn('Bestätigen', 'suggOk', { data: { id: c.id }, fid: `so-${c.id}`, aria: `Vorschlag für ${shown(c)} bestätigen` })}${btn('Anderer …', 'noopToast', { kind: 'ghost', fid: `sa-${c.id}`, aria: `Anderen Vorschlag für ${shown(c)} wählen` })}${btn('Keine', 'suggNo', { kind: 'ghost', data: { id: c.id }, fid: `sn-${c.id}`, aria: `Keine Programmdaten für ${shown(c)}` })}</span></li>`).join('')}</ul>
    ${cnt('suggest') > 6 ? btn(`Alle ${nf(cnt('suggest'))} in «Sender» zeigen`, 'guideTile', { data: { k: 'suggest' }, fid: 'g-sugg-all' }) : ''}` : '<p class="muted">Keine offenen Vorschläge.</p>', { level: 'h2' })}`;
}
ACT.noop = () => {};
ACT.noopToast = () => toast('Unverändert wie heute; nicht Teil dieses Mockups.');
ACT.guideTile = (d) => { ui.sd.f = { guide: [d.k] }; ui.sd.q = ''; ui.sd.sel = newSel(); ui.sd.page = 1; go('#/sender'); };
ACT.guideLoad = (d) => {
  const g = S.guideSources.find((x) => x.id === d.id);
  g.state = S.guideSources.some((x) => x.state === 'running') ? 'queued' : 'running';
  g.pct = 0;
  bump(); render();
  say(`«${g.name}» ${g.state === 'running' ? 'wird geladen' : 'wartet, bis die laufende Quelle fertig ist'}.`);
};
ACT.guideAll = () => {
  let first = !S.guideSources.some((x) => x.state === 'running');
  for (const g of S.guideSources) if (g.state !== 'running' && g.state !== 'queued') { g.state = first ? 'running' : 'queued'; g.pct = 0; first = false; }
  bump(); render(); say('Alle Programmquellen werden nacheinander geladen.');
};
ACT.suggOk = (d) => { const c = S.byId.get(Number(d.id)); c.guide = 'manual'; bump(); render(); say(`«${shown(c)}» bekommt die Programmdaten des Vorschlags.`); };
ACT.suggNo = (d) => { const c = S.byId.get(Number(d.id)); c.guide = 'none'; c.guideSrc = null; bump(); render(); say(`«${shown(c)}» hat keine Programmdaten.`); };
