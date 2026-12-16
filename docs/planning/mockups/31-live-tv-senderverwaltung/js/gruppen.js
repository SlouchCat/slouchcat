/* «Gruppen» at scale, «Programmdaten» with loading one source at a time, and the strip «Unterwegs»
   that says what the server still fetches for freshly taken channels. */
'use strict';

/* ---------- Unterwegs ---------- */
function prepStrip({ compact = false } = {}) {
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
    tail = '<p class="muted small">So läuft es heute: Der Server holt Logos für jeden Sender der Quelle, die Programmdaten erst danach. Mit der Senderliste holt er beides nur für Sender im Angebot, und die Programmdaten warten nicht auf die Logos.</p>';
  }
  if (p?.kind === 'new') {
    const list = p.ids.map((id) => S.byId.get(id)).filter((c) => c.taken);
    const gs = S.guideSources.find((g) => g.id === p.guide.id);
    done = p.logosDone >= p.logosTotal && p.guide.state === 'done';
    lines.push(`<li><span class="pl">Logos</span><span class="pv"><b>${nf(p.logosDone)}</b> von ${nf(p.logosTotal)} geholt${p.noLogo ? ` · ${pl(p.noLogo, 'Sender liefert', 'Sender liefern')} in der Quelle keins` : ''}</span>${p.logosTotal ? bar((p.logosDone / p.logosTotal) * 100) : ''}</li>`);
    const found = list.filter((c) => MAPPED.includes(c.guide)).length;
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
    : p?.kind === 'new' ? (done ? `Fertig vorbereitet: ${pl(n, 'Sender', 'Sender')} neu im Angebot` : `Unterwegs: ${pl(n, 'Sender', 'Sender')} neu im Angebot`)
      : 'Unterwegs: Programmdaten';
  if (compact && p?.kind === 'legacy') tail = '';
  const hideBtn = done || p?.kind === 'legacy' ? btn('Ausblenden', 'prepHide', { kind: 'ghost', fid: 'prep-hide', aria: 'Hinweis Unterwegs ausblenden' }) : btn('Hintergrundjobs', 'prepJobs', { kind: 'ghost', fid: 'prep-jobs' });
  const head = `${done ? icon('check', 18) : '<span class="pulse" aria-hidden="true"></span>'}<h2 id="prep-title" tabindex="-1" data-fid="prep-title">${title}</h2>`;
  /* On the Senderliste the strip is one summary line; «Einzelheiten» opens the lines below it. */
  if (compact) {
    const open = !!ui.prepOpen;
    const g = p?.kind === 'new' ? p.guide : p?.kind === 'legacy' ? { state: 'wait' } : null;
    const sum = [
      p ? `Logos ${open ? nf(p.logosDone) : `<b id="prep-legacy-n">${nf(p.logosDone)}</b>`} von ${nf(p.logosTotal)}` : '',
      g ? `Programmdaten ${g.state === 'done' ? 'zugeordnet' : g.state === 'running' ? `${g.pct} %` : 'warten'}` : '',
      ...loads.map((x) => `«${esc(x.name)}» ${x.state === 'queued' ? 'wartet' : `${x.pct} %`}`),
    ].filter(Boolean).join(' · ');
    const body = open ? lines.join('') : '';
    return `<section class="${cls('prep compact', done && 'is-done', open && 'is-open')}" id="prep" aria-labelledby="prep-title">
      <div class="preph">${head}<span class="psum">${sum}</span>
        <span class="pacts"><button type="button" class="btn ghost sm" aria-expanded="${open}" aria-controls="prep-more" data-act="prepOpen" data-fid="prep-open"><span>Einzelheiten</span></button>${hideBtn}</span></div>
      <div id="prep-more"${open ? '' : ' hidden'}>${open ? `<ul class="prepl">${body}</ul>${tail}` : ''}</div></section>`;
  }
  return `<section class="${cls('prep', done && 'is-done')}" id="prep" aria-labelledby="prep-title">
    <div class="preph">${head}
      ${hideBtn}</div>
    <ul class="prepl">${lines.join('')}</ul>${tail}</section>`;
}
ACT.prepOpen = () => { ui.prepOpen = !ui.prepOpen; render(); };
ACT.prepHide = () => { S.prep = null; ui.fallbackFocus = '#page-title'; render(); };
ACT.prepJobs = () => toast('Führt zur Seite «Hintergrundjobs» (unverändert).');
ACT.prepGuide = () => {
  const ids = S.prep.ids.filter((id) => S.byId.get(id).guide === 'none');
  openDialog('bulkGuide', { ids, how: 'source', source: 'ps' });
};
/* Shows exactly those channels: an id filter with its own chip, not a guess by facets. */
ACT.prepShow = () => {
  const ids = S.prep.ids.filter((id) => S.byId.get(id).taken && S.byId.get(id).guide === 'none');
  ui.sd = sdFresh();
  ui.sd.only = { ids: new Set(ids), key: `prep${S.ver}`, label: `Neu im Angebot, ohne Programmdaten (${nf(ids.length)})` };
  go('#/sender');
};

/* ---------- Gruppen ---------- */
const grFresh = () => ({ q: '', origin: '', show: 'all', shown: WINDOW, sel: newSel(), selNote: '', lastIds: [] });
ui.gr = grFresh();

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
/* Same rule as «Sender»: keep what still matches, say on screen how many fell out. */
function grChanged() {
  const had = ui.gr.sel.all || ui.gr.sel.ids.size;
  ui.gr.shown = WINDOW;
  if (had) {
    const r = keepMatching(ui.gr.sel, ui.gr.lastIds, grFiltered(groupCounts()));
    ui.gr.sel = r.sel;
    ui.gr.selNote = r.dropped ? `${pl(r.dropped, 'ausgewählte Gruppe passt', 'ausgewählte Gruppen passen')} nicht zum neuen Filter und ${r.dropped === 1 ? 'ist' : 'sind'} abgewählt.` : '';
  }
  render();
  if (ui.gr.selNote) say(ui.gr.selNote);
}

function gruppenPage() {
  const counts = groupCounts();
  const list = grFiltered(counts);
  ui.gr.lastIds = list.map((g) => g.id);
  const span = spanOf(ui.gr, list.length, grSig());
  const filtered = ui.gr.q || ui.gr.origin || ui.gr.show !== 'all';
  const sel = ui.gr.sel;
  const n = selCount(sel, list);
  const head = n === 0 ? false : n === list.length ? true : 'mixed';
  const origins = [...new Set(S.vgroups.map((g) => g.origin).filter(Boolean))];
  const hiddenN = S.vgroups.filter((g) => g.hidden).length;
  const emptyN = S.vgroups.filter((g) => !(counts.get(g.id) > 0)).length;
  const originChip = (g) => (g.origin ? `<span class="origin">aus «${esc(src(g.origin)?.name ?? g.origin)}»</span>` : '<span class="origin own">eigene</span>');
  return `<p class="lead">Zuschauer wählen Sender nach Gruppe, in dieser Reihenfolge. Eine Gruppe entsteht, wenn du sie anlegst oder in der Senderliste eine Gruppe der Quelle wählst.</p>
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
    ${filtered ? '<span class="muted small">Pfeile gehen in der ungefilterten Liste; «Verschieben …» geht immer.</span>' : ''}</div>
  ${!n && ui.gr.selNote ? `<p class="selinfo">${icon('info', 14)}<span>${ui.gr.selNote}</span></p>` : ''}
  ${n ? `<div class="bulk" role="region" aria-label="Aktionen für die ausgewählten Gruppen"><div class="bulk1"><strong class="seln">${pl(n, 'Gruppe', 'Gruppen')} ausgewählt</strong>
      ${!sel.all && n < list.length ? `<button type="button" class="lnk strong" data-act="gr-allhits" data-fid="gr-allhits">Alle ${nf(list.length)} Treffer auswählen</button>` : ''}
      ${sel.all ? '<span class="selnote">Alle Treffer dieses Filters.</span>' : ''}
      <button type="button" class="lnk" data-act="gr-selnone" data-fid="gr-selnone">Auswahl aufheben</button></div>
    ${ui.gr.selNote ? `<p class="selinfo">${icon('info', 14)}<span>${ui.gr.selNote}</span></p>` : ''}
    <div class="bulk2">${btn('Ausblenden', 'grBulk', { data: { kind: 'hide' }, fid: 'grb-hide' })}${btn('Einblenden', 'grBulk', { data: { kind: 'show' }, fid: 'grb-show' })}${btn('Löschen …', 'grBulk', { kind: 'dq', data: { kind: 'del' }, fid: 'grb-del' })}</div></div>` : ''}
  <div class="tblw"><table class="tbl gr" aria-label="Gruppen" aria-rowcount="${list.length + 1}">
    <thead><tr><th class="c-sel" scope="col">${checkbox(head, 'gr-pageall', `Alle Treffer auswählen (${nf(list.length)})`, { fid: 'gr-pageall' })}</th><th class="c-ord" scope="col"><span class="sr">Reihenfolge</span></th>
      <th class="c-name" scope="col">Name</th><th class="c-n" scope="col">Sender</th><th class="c-hid" scope="col">Ausgeblendet</th><th class="c-act" scope="col"><span class="sr">Aktionen</span></th></tr></thead>
    <tbody data-rove="gr" data-loadns="gr" data-total="${list.length}">${drawSpan(list, span, (g, k) => {
      const i = S.vgroups.indexOf(g);
      return `<tr data-row="${g.id}" data-i="${k}" aria-rowindex="${k + 2}" class="${isSel(sel, g.id) ? 'is-sel' : ''}">
        <td class="c-sel">${checkbox(isSel(sel, g.id), 'gr-row', `${g.name} auswählen`, { fid: `gr-r-${g.id}`, data: { id: g.id, col: 0 } })}</td>
        <td class="c-ord">${btn(icon('up', 16), 'grMove', { kind: 'ghost icon', data: { id: g.id, d: -1, col: 1 }, fid: `gr-u-${g.id}`, aria: `${g.name} nach oben`, disabled: filtered || i === 0 })}${btn(icon('down', 16), 'grMove', { kind: 'ghost icon', data: { id: g.id, d: 1, col: 2 }, fid: `gr-d-${g.id}`, aria: `${g.name} nach unten`, disabled: filtered || i === S.vgroups.length - 1 })}</td>
        <th scope="row" class="c-name"><div class="nmt"><div class="n1"><span class="pos" aria-hidden="true">${i + 1}</span><span class="clip">${esc(g.name)}</span>${g.hidden ? chip('Ausgeblendet', 'warn') : ''}</div><div class="n2">${originChip(g)}</div></div></th>
        <td class="c-n">${nf(counts.get(g.id) ?? 0)}</td>
        <td class="c-hid"><span class="lab">Ausgeblendet</span>${sw(g.hidden, 'grHide', `${g.name} ausgeblendet`, { fid: `gr-h-${g.id}`, data: { id: g.id, col: 3 } })}</td>
        <td class="c-act">${btn('Verschieben …', 'grPlace', { kind: 'ghost', data: { id: g.id, col: 4 }, fid: `gr-p-${g.id}`, aria: `Verschieben: ${g.name}, jetzt an Stelle ${i + 1}` })}${btn('Sender ordnen', 'grArrange', { kind: 'ghost', data: { id: g.id, col: 5 }, fid: `gr-a-${g.id}`, aria: `Sender ordnen: ${g.name}` })}${btn('Umbenennen', 'grRename', { kind: 'ghost', data: { id: g.id, col: 6 }, fid: `gr-n-${g.id}`, aria: `Umbenennen: ${g.name}` })}${btn('Löschen', 'grDelOne', { kind: 'ghost', data: { id: g.id, col: 7 }, fid: `gr-x-${g.id}`, aria: `Löschen: ${g.name}` })}</td></tr>`;
    }, (k) => `<tr class="gaprow"><td colspan="6"><div class="gapin">${gapText(k, span, 'Gruppen')}${gapBtn('gr')}</div></td></tr>`) || `<tr><td colspan="6" class="empty">Keine Gruppe passt.</td></tr>`}</tbody></table></div>
  ${moreRow('gr', span.n, list.length, span)}`;
}
INP['gr-q'] = (v) => { ui.gr.q = v.trim(); grChanged(); };
CHG['gr-origin'] = (v) => { ui.gr.origin = v; grChanged(); };
ACT['gr-show'] = (d) => { ui.gr.show = d.v; grChanged(); };
ACT['gr-more'] = () => { ui.gr.shown += WINDOW; soon(); };
const grSig = () => JSON.stringify([ui.gr.q, ui.gr.origin, ui.gr.show]);
wireSpan('gr', () => ui.gr, grSig, () => grFiltered(groupCounts()).length);
CHG['gr-row'] = (on, el) => { setSel(ui.gr.sel, Number(el.dataset.id), on); ui.gr.selNote = ''; render(); };
CHG['gr-pageall'] = (on) => { if (on) ACT['gr-allhits'](); else ACT['gr-selnone'](); };
ACT['gr-allhits'] = () => { ui.gr.sel = { all: true, ids: new Set(), except: new Set() }; ui.gr.selNote = ''; ui.fallbackFocus = '[data-fid="gr-selnone"]'; render(); };
ACT['gr-selnone'] = () => { ui.gr.sel = newSel(); ui.gr.selNote = ''; ui.fallbackFocus = '[data-fid="gr-q"]'; render(); };
/* 481 groups: arrows alone are too slow. «Verschieben …» takes a position (keyboard: type, Enter). */
ACT.grPlace = (d) => { const g = vgroup(Number(d.id)); openDialog('grPlace', { id: g.id, to: String(S.vgroups.indexOf(g) + 1) }); };
DIALOGS.grPlace = (p) => {
  const g = vgroup(p.id);
  const i = S.vgroups.indexOf(g);
  const to = Number(p.to);
  const ok = Number.isInteger(to) && to >= 1 && to <= S.vgroups.length;
  const rest = S.vgroups.filter((x) => x.id !== g.id);
  const before = ok ? rest[to - 2] : null;
  const after = ok ? rest[to - 1] : null;
  return {
    title: `«${esc(g.name)}» verschieben`,
    body: `<p class="muted">Jetzt an Stelle ${nf(i + 1)} von ${nf(S.vgroups.length)}.</p>
      <div class="fld"><label for="gp-to">An Stelle</label><input id="gp-to" class="inp num" inputmode="numeric" value="${esc(p.to)}" data-input="dlg-text" data-key="to" data-delay="200" data-fid="gp-to"${ok ? '' : ' aria-invalid="true"'}>
        <span class="${ok ? 'hint' : 'hint err'}">${ok ? `Danach zwischen ${before ? `«${esc(before.name)}»` : 'dem Anfang'} und ${after ? `«${esc(after.name)}»` : 'dem Ende'}.` : `Eine ganze Zahl von 1 bis ${nf(S.vgroups.length)}.`}</span></div>
      <div class="qpos">${btn('Ganz nach oben', 'grPlaceSet', { kind: 'ghost', data: { to: 1 }, fid: 'gp-top' })}${btn('Ganz nach unten', 'grPlaceSet', { kind: 'ghost', data: { to: S.vgroups.length }, fid: 'gp-end' })}</div>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(ok ? `An Stelle ${nf(to)} verschieben` : 'Verschieben', 'grPlaceDo', { kind: 'primary', fid: 'dlg-ok', disabled: !ok || to === i + 1 })}`,
  };
};
ACT.grPlaceSet = (d) => { dlgState.props.to = String(d.to); drawDialog(); };
ACT.grPlaceDo = () => {
  const p = dlgState.props;
  const g = vgroup(p.id);
  S.vgroups = S.vgroups.filter((x) => x.id !== g.id);
  S.vgroups.splice(Number(p.to) - 1, 0, g);
  ui.gr.shown = Math.max(ui.gr.shown, Number(p.to));
  ui.rove.gr = String(g.id);
  bump(); closeDialog();
  toast(`«${esc(g.name)}» steht jetzt an Stelle ${nf(Number(p.to))}.`, 'ok');
};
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
ACT.grArrange = () => toast('«Sender ordnen» bleibt, wie es gebaut ist (zwei Spalten).');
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
  else S.vgroups.push({ id: S.nextGroupId++, name: p.name.trim(), origin: null, hidden: false, fromSg: null });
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
      <li>${chans.length ? `${pl(chans.length, 'Sender bleibt', 'Sender bleiben')} im Angebot; ${chans.length === 1 ? 'er steht' : 'sie stehen'} danach nur nicht mehr in ${ids.length === 1 ? 'dieser Gruppe' : 'diesen Gruppen'}.` : `In ${ids.length === 1 ? 'der Gruppe' : 'den Gruppen'} ist kein Sender.`}</li>
      ${orphan ? `<li>${pl(orphan, 'Sender steht', 'Sender stehen')} danach in keiner Gruppe mehr und ${orphan === 1 ? 'ist' : 'sind'} nur noch unter «Alle» zu finden.</li>` : ''}
      ${(() => { const f = ids.map(vgroup).filter((g) => g.fromSg && S.offers[g.origin]?.sgroups.find((x) => x.id === g.fromSg)?.follow); return f.length ? `<li>${f.length === 1 ? `«${esc(f[0].name)}» kommt aus einer gewählten Gruppe der Quelle` : `${nf(f.length)} davon kommen aus gewählten Gruppen der Quelle`}. Bringt der Abgleich dort einen neuen Sender, legt der Server die Gruppe am Ende wieder an (Konzept 9.3). Soll das nicht sein: in der Senderliste «Nur markierte» wählen.</li>` : ''; })()}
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
  const mapped = MAPPED.reduce((a, k) => a + cnt(k), 0);
  const tiles = [['mapped', 'Zugeordnet', mapped, `${nf(cnt('id'))} aus Kennung · ${nf(cnt('name'))} aus Namen · ${nf(cnt('manual'))} von Hand`], ['stale', 'Veraltet', cnt('stale'), 'Zuordnung passt nicht mehr'], ['suggest', 'Mit Vorschlag', cnt('suggest'), ''], ['none', 'Keine', cnt('none'), ''], ['loading', 'Wird geladen', cnt('loading'), '']];
  const sugg = m.filter((c) => c.guide === 'suggest' || c.guide === 'stale').slice(0, 6);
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
  <ul class="stats">${tiles.map(([k, t, v, sub]) => `<li><button type="button" class="stat" data-act="guideTile" data-k="${k}" data-fid="gt-${k}" aria-label="${t}: ${nf(v)} Sender${sub ? ` (${sub})` : ''}. In «Sender» zeigen">
    <span class="v">${nf(v)}</span><span class="l">${t}</span>${sub ? `<span class="s">${sub}</span>` : ''}</button></li>`).join('')}</ul>
  <p class="muted small">Gezählt werden nur Sender im Angebot. Ein Klick zeigt sie in «Sender», wo du sie gemeinsam zuordnen kannst.</p>
  <section class="card">
    <div class="cardh"><h2>Programmquellen</h2><span class="aacts">${btn('Alle laden', 'guideAll', { fid: 'g-all' })}${btn('Programmquelle hinzufügen', 'noopToast', { kind: 'primary', ic: 'plus', fid: 'g-add' })}</span></div>
    <p class="muted small">Jede Quelle lässt sich einzeln laden; mehrere laden nacheinander. Gespeichert werden nur Sendungen von Sendern im Angebot.</p>
    <div class="tblw"><table class="tbl gs" aria-label="Programmquellen"><thead><tr><th scope="col">Name</th><th scope="col" class="c-n">Kanäle</th><th scope="col" class="c-n">Sendungen</th><th scope="col">Zustand</th><th scope="col"><span class="sr">Aktionen</span></th></tr></thead>
    <tbody data-rove="gs">${rows}</tbody></table></div>
  </section>
  ${band('g-sugg', 'Vorschläge und veraltete Zuordnungen', `${nf(cnt('suggest') + cnt('stale'))} offen`, sugg.length ? `<p class="muted small">Diese Sender konnte der Server nicht sicher zuordnen, oder ihre Zuordnung passt nicht mehr. Bestätige den Vorschlag, wähle einen anderen oder «Keine». Viele auf einmal: in «Sender» filtern und «Programmdaten …».</p>
    <ul class="sugg">${sugg.map((c) => `<li><span class="clip"><b>${esc(shown(c))}</b>${c.guide === 'stale' ? ` ${chip('Veraltet', 'warn')}` : ''} <span class="muted">Vorschlag: ${esc(shown(c).replace(/\s(HD|FHD|SD|4K)$/, ''))} (jetzt: Abendprogramm, 20:15 – 21:45)</span></span>
      <span class="aacts">${btn('Bestätigen', 'suggOk', { data: { id: c.id }, fid: `so-${c.id}`, aria: `Bestätigen: Vorschlag für ${shown(c)}` })}${btn('Anderer …', 'noopToast', { kind: 'ghost', fid: `sa-${c.id}`, aria: `Anderer Vorschlag für ${shown(c)}` })}${btn('Keine', 'suggNo', { kind: 'ghost', data: { id: c.id }, fid: `sn-${c.id}`, aria: `Keine Programmdaten für ${shown(c)}` })}</span></li>`).join('')}</ul>
    ${cnt('suggest') + cnt('stale') > 6 ? btn(`Alle ${nf(cnt('suggest'))} mit Vorschlag in «Sender» zeigen`, 'guideTile', { data: { k: 'suggest' }, fid: 'g-sugg-all' }) : ''}` : '<p class="muted">Keine offenen Vorschläge.</p>', { level: 'h2' })}`;
}
ACT.noop = () => {};
ACT.noopToast = () => toast('Unverändert wie heute; nicht Teil dieses Mockups.');
ACT.guideTile = (d) => { ui.sd = sdFresh(); ui.sd.f = { guide: d.k === 'mapped' ? [...MAPPED] : [d.k] }; go('#/sender'); };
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
