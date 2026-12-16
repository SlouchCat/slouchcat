/* «Quellen» and the Senderliste of a source: everything the source has; what is marked is in the
   Angebot (what viewers get, as in Radio). A whole group can be chosen: then its new channels come in
   on a sync, and single channels can be left out of it («alle ausser 1»). Marks are a draft until
   «Übernehmen». Also: the result of a sync on the source, the dialog «Übernehmen», the form of a
   source (one form for adding and changing) with the choice «Alles übernehmen» / «Auswählen …». */
'use strict';

const OF_KEYS = ['mark', 'isnew', 'chg', 'quality', 'backup', 'prefix', 'slogo', 'epg'];
function ofFresh(srcId) {
  return { srcId, gq: '', gprefix: '', show: 'all', group: null, detail: false, q: '', f: {}, fq: {}, fall: {}, narrowOpen: false,
    shown: WINDOW, gshown: WINDOW, pend: new Map(), follow: new Map(), exMemo: new Map(), dv: 0, firstRun: false, barMore: false };
}
ui.of = ofFresh('nord');

/* The suggested name of a group: the source's name without its prefix; a name in capitals gets each
   word capitalised («CH| SPORT ALPIN» becomes «Sport Alpin»), short forms and numbers stay. */
const KEEP_CAPS = /^(TV|HD|FHD|UHD|SD|HEVC|4K|8K|VIP|PPV|XXL)$/;
function stripPrefix(n) {
  const s = n.replace(/^[A-Z]{2}(:|\s?\|)\s*/, '').trim();
  if (s !== s.toUpperCase() || !/[A-ZÄÖÜ]{3}/.test(s)) return s;
  return s.split(/(\s+|-|\/)/).map((w) => (KEEP_CAPS.test(w) || /\d/.test(w) || w.length < 2 ? w : w.charAt(0) + w.slice(1).toLowerCase())).join('');
}
const wide = () => matchMedia('(min-width: 1100px)').matches;
const vgroupFor = (sg) => S.vgroups.find((g) => g.fromSg === sg.id);

/* A group of the source as the draft has it: chosen (follows) with or without exceptions, some
   channels marked (does not follow), or nothing. */
function groupInfo(sg, draft = true) {
  const marked = sg.channels.filter((c) => (draft ? des(c) : c.taken)).length;
  const follow = draft ? desFollow(sg) : sg.follow;
  const n = sg.channels.length;
  return { n, marked, follow, ex: follow ? n - marked : 0, newN: sg.channels.filter((c) => c.isNew).length, mode: follow ? 'all' : marked ? 'marked' : 'none' };
}
function groupWords(gi) {
  if (gi.mode === 'all') return gi.ex ? `alle ausser ${nf(gi.ex)}, neue kommen dazu` : 'alle, neue kommen dazu';
  if (gi.mode === 'marked') return `${nf(gi.marked)} von ${nf(gi.n)} markiert, neue nicht`;
  return '';
}
const groupChanged = (sg) => sg.channels.some((c) => des(c) !== c.taken) || desFollow(sg) !== sg.follow;

function pendingDiff() {
  const adds = [];
  const removes = [];
  for (const [id, v] of ui.of.pend) {
    const c = S.byId.get(id);
    if (v && !c.taken) adds.push(c);
    if (!v && c.taken) removes.push(c);
  }
  const off = S.offers[ui.of.srcId];
  const followOn = off.sgroups.filter((sg) => desFollow(sg) && !sg.follow);
  const followOff = off.sgroups.filter((sg) => !desFollow(sg) && sg.follow);
  return { adds, removes, followOn, followOff };
}
/* The draft in words, for the bar and the dialog: «CH: Sport Alpin alle ausser 1, neue kommen dazu». */
function draftWords(diff) {
  const parts = [];
  const groups = S.offers[ui.of.srcId].sgroups.filter((sg) => desFollow(sg) && groupChanged(sg));
  groups.slice(0, 2).forEach((sg) => parts.push(`«${esc(sg.name)}» ${groupWords(groupInfo(sg))}`));
  if (groups.length > 2) parts.push(`${pl(groups.length - 2, 'weitere Gruppe', 'weitere Gruppen')} gewählt`);
  diff.followOff.slice(0, 1).forEach((sg) => parts.push(`«${esc(sg.name)}» nimmt neue nicht mehr mit`));
  if (diff.followOff.length > 1) parts.push(`${pl(diff.followOff.length - 1, 'weitere Gruppe', 'weitere Gruppen')} nicht mehr gewählt`);
  const singles = diff.adds.filter((c) => !desFollow(sgroupOf(c))).length;
  if (singles) parts.push(`${pl(singles, 'Sender', 'Sender')} einzeln markiert`);
  const adds = diff.adds.length;
  const rem = diff.removes.length;
  return { parts, head: [adds && `${nf(adds)} kommen dazu`, rem && `${nf(rem)} fallen weg`].filter(Boolean).join(', ') };
}

/* The fraction: «11 von 24'812 im Angebot». The one bold element of the page. */
function share(taken, total, { label = 'Sendern im Angebot', small = false } = {}) {
  const pct = total ? Math.max(taken ? 0.6 : 0, (taken / total) * 100) : 0;
  return `<span class="${cls('share', small && 'small')}"><span class="shn"><b>${nf(taken)}</b> von ${nf(total)} ${label}</span>
    <span class="meter" role="img" aria-label="${nf(taken)} von ${nf(total)}"><span style="width:${pct}%"></span></span></span>`;
}

/* ---------- the result of a sync: stays on the source until dismissed or replaced ---------- */
function syncNote(s, where) {
  if (!s.sync) return '';
  const r = s.sync;
  const off = S.offers[s.id];
  const newN = off.channels.filter((c) => c.isNew).length;
  return `<div class="${cls('syncnote', r.tone)}" role="status"><span class="snic">${icon(r.tone === 'bad' ? 'warn' : 'refresh', 16)}</span>
    <p><b>Abgleich ${esc(r.when)}${r.auto ? ' (geplant)' : ''}:</b> ${r.parts.join('; ')}.</p>
    <span class="aacts">${newN && where !== 'list' ? btn('Neue zeigen', 'goNew', { kind: 'secondary', data: { id: s.id }, fid: `sn-new-${s.id}`, aria: `Neue in ${s.name} zeigen` }) : ''}
      ${btn('Schliessen', 'syncDismiss', { kind: 'ghost', data: { id: s.id }, fid: `sn-x-${s.id}-${where}`, aria: `Ergebnis des Abgleichs von ${s.name} schliessen` })}</span></div>`;
}
ACT.syncDismiss = (d) => { src(d.id).sync = null; ui.fallbackFocus = '#page-title'; render(); };

/* ---------- Quellen ---------- */
function quellenPage() {
  const rows = S.sources.map((s) => {
    const off = S.offers[s.id];
    const total = off.channels.length;
    const taken = off.channels.filter((c) => c.taken).length;
    const chosen = off.sgroups.filter((g) => g.follow).length;
    const partly = off.sgroups.filter((g) => !g.follow && g.channels.some((c) => c.taken)).length;
    const newG = off.sgroups.filter((g) => g.isNew).length;
    const newC = off.channels.filter((c) => c.isNew).length;
    const big = s.kind !== 'stream';
    const kind = { xtream: 'Xtream-Zugang', list: 'Senderliste (M3U)', stream: 'Einzelner Strom' }[s.kind];
    const sub = s.kind === 'xtream' ? `Benutzer ${esc(s.user)} · bis ${esc(s.expires)}` : esc(s.origin);
    return `<tr data-row="${s.id}">
      <th scope="row" class="c-name"><div class="nmt"><div class="n1"><span class="clip">${esc(s.name)}</span>${s.fresh ? chip('neu hinzugefügt', 'info') : ''}</div><div class="n2"><span class="clip">${kind} · ${sub}</span></div></div></th>
      <td class="c-share">${big ? share(taken, total, { small: true, label: 'im Angebot' }) : `<span class="shn"><b>${taken}</b> Sender</span>`}</td>
      <td class="c-grp">${big ? `${nf(chosen)} gewählt${partly ? ` · ${nf(partly)} teils markiert` : ''}<span class="sub">${nf(off.sgroups.length)} in der Senderliste${newG || newC ? ` · <button type="button" class="lnk" data-act="goNew" data-id="${s.id}" data-col="1" data-fid="new-${s.id}">${[newG && pl(newG, 'neue Gruppe', 'neue Gruppen'), newC && pl(newC, 'neuer Sender', 'neue Sender')].filter(Boolean).join(', ')}</button>` : ''}</span>` : '–'}</td>
      <td class="c-slot">${s.slots}</td>
      <td class="c-st">${s.syncing ? '<span class="gstate loading"><span class="pulse" aria-hidden="true"></span>Abgleich läuft</span>' : chip('In Ordnung', 'ok')}<span class="sub">Abgleich ${esc(s.lastSync)}</span></td>
      <td class="c-act">${big ? btn('Senderliste', 'goList', { kind: 'secondary', data: { id: s.id, col: 2 }, fid: `ls-${s.id}`, aria: `Senderliste von ${s.name}` }) : ''}
        ${s.kind !== 'stream' ? btn('Abgleichen', 'syncSource', { kind: 'ghost', data: { id: s.id, col: 3 }, fid: `sy-${s.id}`, aria: `${s.name} abgleichen`, disabled: s.syncing }) : ''}
        ${btn('Bearbeiten', 'editSource', { kind: 'ghost', data: { id: s.id, col: 4 }, fid: `ed-${s.id}`, aria: `${s.name} bearbeiten` })}
        ${btn('Entfernen', 'removeSource', { kind: 'ghost', data: { id: s.id, col: 5 }, fid: `rm-${s.id}`, aria: `${s.name} entfernen` })}</td></tr>
      ${s.sync ? `<tr class="syncrow"><td colspan="6">${syncNote(s, 'src')}</td></tr>` : ''}`;
  }).join('');
  return `${prepStrip()}
  <div class="toolbar"><p class="lead">Eine Quelle bringt ihre <b>Senderliste</b> mit. Ins Angebot kommt nur, was du daraus markierst und übernimmst.</p>
    ${btn('Quelle hinzufügen', 'addSource', { kind: 'primary', sm: true, ic: 'plus', fid: 'add-src' })}</div>
  <div class="tblw"><table class="tbl src" aria-label="Quellen">
    <thead><tr><th scope="col">Name</th><th scope="col">Im Angebot</th><th scope="col">Gruppen der Quelle</th><th scope="col">Plätze</th><th scope="col">Zustand</th><th scope="col"><span class="sr">Aktionen</span></th></tr></thead>
    <tbody data-rove="src">${rows}</tbody></table></div>`;
}
ACT.goList = (d) => {
  ui.of = ofFresh(d.id);
  if (d.tidy) ui.of.show = 'mine';
  if (d.q) { ui.of.q = d.q; ui.of.detail = true; }
  go(`#/liste/${d.id}`);
};
ACT.goNew = (d) => {
  ui.of = ofFresh(d.id);
  ui.of.f = { isnew: ['yes'] };
  ui.of.show = 'new';
  ui.of.detail = true;
  go(`#/liste/${d.id}`);
};
ACT.removeSource = (d) => toast(`«${esc(src(d.id).name)}» entfernen fragt nach, wie heute. Im Mockup nicht ausgeführt.`);

/* A sync: new channels of chosen groups come in; everything else new stays in the Senderliste as
   «neu»; missing channels stay 14 days (concept 9.3). The result stands on the source. */
ACT.syncSource = (d) => {
  const s = src(d.id);
  s.syncing = true;
  render();
  say(`Abgleich von «${s.name}» läuft.`);
  setTimeout(() => {
    s.syncing = false;
    const off = S.offers[s.id];
    const parts = [];
    const nextId = () => Math.max(...S.channels.map((x) => x.id)) + 1;
    const mk = (sg, name, base) => {
      const c = { ...base, id: nextId(), sg: sg.id, name, own: '', taken: false, number: null, vgroups: [], logo: 'fehlt', guide: 'none', guideSrc: null, watched: '', keepWarm: false, isNew: true, missing: false, unplayable: false, alpine: false };
      sg.channels.push(c); off.channels.push(c); S.channels.push(c); S.byId.set(c.id, c);
      return c;
    };
    const pre = s.id === 'sued' ? 'CH| ' : s.id === 'nord' ? 'CH: ' : '';
    const came = [];
    const chosen = off.sgroups.find((g) => g.follow && g.channels.length);
    if (chosen) {
      const c = mk(chosen, `${chosen.name.replace(/^[A-Z]{2}(:|\|)\s*/, pre)} ${chosen.channels.length + 1} HD`.replace(/\s+/g, ' '), chosen.channels[0]);
      const vg = vgroupFor(chosen);
      takeChannel(c, { number: nextFree(lastNumber() + 1), groupId: vg?.id });
      came.push(c.id);
      parts.push(`1 neuer Sender in der gewählten Gruppe «${esc(chosen.name)}», im Angebot und eingeschaltet`);
    }
    const partly = off.sgroups.find((g) => !g.follow && g.channels.some((c) => c.taken));
    if (partly) {
      mk(partly, `${partly.channels[0].name.replace(/\s(HD|FHD|SD|4K|HEVC)$/, '')} Plus HD`, partly.channels[0]);
      mk(partly, `${partly.channels[0].name.replace(/\s(HD|FHD|SD|4K|HEVC)$/, '')} Extra`, partly.channels[0]);
      parts.push(`2 neue Sender in der teils markierten Gruppe «${esc(partly.name)}», nur in der Senderliste`);
    }
    if (s.kind !== 'stream' && off.channels.length > 50) {
      const ng = { id: `${s.id}:${off.sgroups.length}`, src: s.id, idx: off.sgroups.length, name: s.id === 'sued' ? 'CH| CURLING' : 'CH: Curling', prefix: 'CH', follow: false, isNew: true, channels: [] };
      off.sgroups.push(ng);
      for (let k = 0; k < 4; k += 1) mk(ng, `${pre}Curling ${k + 1} HD`, off.channels[0]);
      parts.push('1 neue Gruppe mit 4 Sendern, nur in der Senderliste');
    }
    const miss = off.channels.filter((c) => c.missing).length;
    if (miss) parts.push(`${pl(miss, 'Sender fehlt', 'Sender fehlen')} in der Quelle und ${miss === 1 ? 'wird' : 'werden'} nach 14 Tagen entfernt`);
    if (!parts.length) parts.push('nichts Neues');
    const t = new Date();
    s.lastSync = `heute, ${String(t.getHours()).padStart(2, '0')}:${String(t.getMinutes()).padStart(2, '0')}`;
    s.sync = { when: s.lastSync, auto: false, tone: 'info', parts };
    s.newGroups = off.sgroups.filter((g) => g.isNew).length;
    if (came.length) startPrep(came, s.id === 'nord' ? 'pn' : s.id === 'sued' ? 'pd' : 'pk');
    bump(); render();
    say(`Abgleich von «${s.name}» fertig: ${parts.join('; ').replace(/<[^>]+>/g, '')}.`);
  }, 1400);
};

/* ---------- the Senderliste ---------- */
function ofGroups() {
  const off = S.offers[ui.of.srcId];
  const q = ui.of.gq.toLowerCase();
  return off.sgroups.filter((g) => {
    if (ui.of.gprefix && g.prefix !== (ui.of.gprefix === '-' ? '' : ui.of.gprefix)) return false;
    if (q && !g.name.toLowerCase().includes(q)) return false;
    if (ui.of.show === 'mine') return g.follow || desFollow(g) || g.channels.some((c) => c.taken || des(c));
    if (ui.of.show === 'new') return g.isNew || g.channels.some((c) => c.isNew);
    if (ui.of.show === 'pending') return groupChanged(g);
    return true;
  });
}
function ofResult() {
  const off = S.offers[ui.of.srcId];
  const cur = ui.of.group ? off.sgroups.find((g) => g.id === ui.of.group) : null;
  const pool = cur ? cur.channels : off.channels;
  return { cur, res: runFilter(pool, ui.of, `of:${ui.of.srcId}:${ui.of.group ?? '*'}`, cur ? OF_KEYS.filter((k) => k !== 'prefix') : OF_KEYS) };
}

function ofGroupRow(g, i) {
  const gi = groupInfo(g);
  const changed = groupChanged(g);
  const sel = ui.of.group === g.id;
  const words = groupWords(gi);
  const state = gi.mode === 'all' ? true : gi.mode === 'marked' ? 'mixed' : false;
  return `<li data-row="${esc(g.id)}" data-i="${i}" class="${cls('grp', sel && 'is-current', changed && 'is-changed')}">
    ${checkbox(state, 'of-group', `${g.name} wählen: alle Sender, auch neue`, { fid: `og-${g.id}`, data: { id: g.id, col: 0 } })}
    <button type="button" class="gname" data-act="of-open" data-id="${esc(g.id)}" data-col="1" data-fid="ogn-${g.id}" aria-current="${sel ? 'true' : 'false'}">
      <span class="gt"><span class="clip">${esc(g.name)}</span>${g.isNew ? chip('neu', 'info') : gi.newN ? chip(`${nf(gi.newN)} neu`, 'info') : ''}</span>
      <span class="gm">${nf(gi.n)} Sender${words ? ` · <span class="${changed ? 'chg' : 'tk'}">${changed ? 'Entwurf: ' : ''}${words}</span>` : changed ? ' · <span class="chg">Entwurf: nichts</span>' : ''}</span></button></li>`;
}

function ofChannelRow(c, i) {
  const d = des(c);
  const m = markOf(c);
  const changed = changedOf(c);
  const st = d !== c.taken ? (d ? 'kommt dazu' : m === 'ex' ? 'wird Ausnahme' : 'fällt weg')
    : c.taken ? 'im Angebot' : m === 'ex' ? 'ausgenommen' : '';
  return `<tr data-row="${c.id}" data-i="${i}" aria-rowindex="${i + 2}" class="${cls(d && 'is-sel', changed && 'is-changed')}">
    <td class="c-sel">${checkbox(d, 'of-ch', `${c.name} markieren`, { fid: `oc-${c.id}`, data: { id: c.id, col: 0 } })}</td>
    <th scope="row" class="c-name"><div class="nm">${logoTile(c.name, c.srcLogo ? 'da' : 'fehlt', 24)}<div class="nmt"><div class="n1"><span class="clip">${esc(c.name)}</span>${c.isNew ? chip('neu', 'info') : ''}${c.missing ? chip('Fehlt in der Quelle', 'warn') : ''}</div>
      ${ui.of.group ? '' : `<div class="n2"><span class="clip">${esc(sgroupOf(c).name)}</span></div>`}</div></div></th>
    <td class="c-y">${c.srcLogo ? 'ja' : '<span class="no">nein</span>'}</td>
    <td class="c-y">${c.epgId ? 'ja' : '<span class="no">nein</span>'}</td>
    <td class="c-st">${st ? `<span class="${d !== c.taken ? 'chg' : c.taken ? 'tk' : 'muted'}">${st}</span>` : ''}</td></tr>`;
}

function listHead(s, off) {
  const taken = off.channels.filter((c) => c.taken).length;
  const chosen = off.sgroups.filter((g) => g.follow).length;
  const singles = off.channels.filter((c) => c.taken && !sgroupOf(c).follow).length;
  const kind = s.kind === 'xtream' ? 'Xtream-Zugang' : 'Senderliste (M3U)';
  const facts = `${nf(off.channels.length)} Sender in ${nf(off.sgroups.length)} Gruppen · Abgleich ${esc(s.lastSync)}`;
  return `<section class="${cls('lhead', ui.of.firstRun && 'first')}" aria-labelledby="list-title">
    <div class="lh1"><h2 id="list-title" tabindex="-1" data-fid="list-title">Senderliste von «${esc(s.name)}»</h2>
      ${ui.of.firstRun ? `<p class="lfirst">${icon('info', 16)}<span><b>Noch nichts im Angebot.</b> Gruppen wählen oder Sender markieren, dann «Übernehmen».</span></p>`
        : `<p class="sub">${kind} · ${facts} · ${nf(chosen)} ${chosen === 1 ? 'Gruppe' : 'Gruppen'} gewählt · ${nf(singles)} einzeln markiert</p>`}</div>
    <div class="lshare">${share(taken, off.channels.length, { small: true })}</div>
    <div class="lacts">${btn('Abgleichen', 'syncSource', { data: { id: s.id }, fid: 'of-sync', kind: 'ghost', disabled: s.syncing })}${btn('Quelle bearbeiten', 'editSource', { data: { id: s.id }, fid: 'of-edit', kind: 'ghost' })}</div>
    ${s.sync ? `<div class="lsync">${syncNote(s, 'list')}</div>` : ''}
  </section>`;
}

function listPage(srcId) {
  if (ui.of.srcId !== srcId) ui.of = ofFresh(srcId);
  const s = src(srcId);
  const off = S.offers[srcId];
  const groups = ofGroups();
  const gSpan = spanOf(ogView, groups.length, ogSig());
  const { cur, res } = ofResult();
  const hits = res.hits;
  const cSpan = spanOf(ui.of, hits.length, ofSig());
  const prefixes = [...new Set(off.sgroups.map((g) => g.prefix))].sort();
  const pcount = (p) => off.sgroups.filter((g) => g.prefix === p).length;
  const diff = pendingDiff();
  const nChanged = diff.adds.length + diff.removes.length + diff.followOn.length + diff.followOff.length;
  const words = draftWords(diff);
  const newGroups = off.sgroups.filter((g) => g.isNew || g.channels.some((c) => c.isNew)).length;
  const mineN = off.sgroups.filter((g) => g.follow || desFollow(g) || g.channels.some((c) => c.taken || des(c))).length;
  const gi = cur ? groupInfo(cur) : null;
  const exList = cur && gi.mode === 'all' ? cur.channels.filter((c) => !des(c)) : [];
  const memo = cur ? ui.of.exMemo.get(cur.id) : null;
  const memoN = cur && gi.mode !== 'all' && memo ? cur.channels.filter((c) => memo.has(c.id) && !des(c)).length : 0;
  const newInHits = hits.filter((c) => c.isNew).length;
  const onlyChips = cur ? [] : [];
  return `${prepStrip({ compact: true })}
  ${listHead(s, off)}
  <div class="${cls('offer', ui.of.detail && 'is-detail')}">
    <section class="gpane" aria-labelledby="gp-h">
      <div class="paneh"><h3 id="gp-h">Gruppen der Quelle</h3><span class="muted">${nf(groups.length)} von ${nf(off.sgroups.length)}</span></div>
      <div class="pctl">
        <label class="fld"><span class="sr">Gruppen suchen</span><span class="inpw">${icon('search', 16)}<input class="inp" type="search" placeholder="Gruppen suchen, etwa «alpin»" value="${esc(ui.of.gq)}" data-input="of-gq" data-fid="of-gq"></span></label>
        <div class="seg" role="group" aria-label="Gruppen zeigen">${[['all', `Alle ${nf(off.sgroups.length)}`], ['mine', `Im Angebot ${nf(mineN)}`], ['new', `Mit Neuem ${nf(newGroups)}`]].map(([v, t]) =>
          `<button type="button" aria-pressed="${ui.of.show === v}" data-act="of-show" data-v="${v}" data-fid="of-show-${v}">${t}</button>`).join('')}</div>
        <div class="prow">${prefixes.length > 1 ? `<label class="fld inline"><span>Präfix</span><select class="sel sm" data-change="of-gprefix" data-fid="of-gprefix">
          ${[['', `Alle (${nf(prefixes.length)})`], ...prefixes.map((p) => [p || '-', `${p ? `«${p}»` : 'Ohne Präfix'} · ${nf(pcount(p))} Gruppen`])].map(([v, t]) => `<option value="${v}"${ui.of.gprefix === v ? ' selected' : ''}>${t}</option>`).join('')}</select></label>` : ''}
        <span class="gbulk">${btn(`Alle ${nf(groups.length)} wählen`, 'of-gall', { kind: 'ghost', data: { on: 1 }, fid: 'of-gall-1', disabled: !groups.length })}${btn(`Alle ${nf(groups.length)} abwählen`, 'of-gall', { kind: 'ghost', data: { on: 0 }, fid: 'of-gall-0', disabled: !groups.length })}</span></div>
      </div>
      <button type="button" class="${cls('allrow', !ui.of.group && 'is-current')}" data-act="of-open" data-id="" data-fid="of-all" aria-current="${!ui.of.group}">${icon('search', 16)}<span>Alle ${nf(off.channels.length)} Sender der Quelle durchsuchen</span></button>
      <ul class="glist" data-rove="og" data-loadns="og" data-total="${groups.length}" aria-label="Gruppen der Quelle">${drawSpan(groups, gSpan, ofGroupRow, (k) => `<li class="gaprow"><div class="gapin">${gapText(k, gSpan, 'Gruppen')}${gapBtn('og')}</div></li>`) || '<li class="empty">Keine Gruppe passt.</li>'}</ul>
      ${moreRow('og', gSpan.n, groups.length, gSpan)}
    </section>
    <section class="cpane" aria-labelledby="cp-h" data-results="of">
      <div class="paneh">${btn('Alle Gruppen', 'of-back', { kind: 'ghost', ic: 'back', fid: 'of-back' }).replace('class="btn', 'class="backbtn btn')}
        <h3 id="cp-h" tabindex="-1" data-fid="cp-h">${cur ? `«${esc(cur.name)}»` : 'Alle Sender der Quelle'}</h3><span class="muted">${cur ? `${nf(cur.channels.length)} Sender` : ''}</span></div>
      ${cur ? `<fieldset class="mode"><legend>Was aus dieser Gruppe ins Angebot kommt</legend>
        ${[['all', 'Alle Sender, ausser demarkierten', `Neue kommen beim Abgleich dazu.${memoN ? ` ${memoN === 1 ? 'Die Ausnahme von vorher bleibt' : `Die ${nf(memoN)} Ausnahmen von vorher bleiben`} ausgenommen.` : ''}`],
          ['marked', 'Nur markierte', `Neue kommen nicht dazu.${gi.mode === 'all' && gi.ex ? ` ${gi.ex === 1 ? 'Die Ausnahme bleibt' : `Die ${nf(gi.ex)} Ausnahmen bleiben`} gemerkt, falls du zurückwechselst.` : ''}`],
          ['none', 'Nichts', gi.mode === 'all' && gi.ex ? 'Die Ausnahmen bleiben gemerkt, falls du zurückwechselst.' : '']].map(([v, t, h]) =>
          `<label class="rad"><input type="radio" name="of-mode" value="${v}" data-change="of-mode" data-fid="of-mode-${v}"${gi.mode === v ? ' checked' : ''}><span class="radt">${t}${h ? `<span class="sub">${h}</span>` : ''}</span></label>`).join('')}
        ${exList.length ? `<div class="exl"><b>Ausgenommen (${nf(exList.length)})</b><ul>${exList.slice(0, 6).map((c) => `<li><span class="clip">${esc(c.name)}</span>${btn('Wieder markieren', 'of-unex', { kind: 'ghost', data: { id: c.id }, fid: `ux-${c.id}`, aria: `Wieder markieren: ${c.name}` })}</li>`).join('')}</ul>${exList.length > 6 ? `<p class="muted small">und ${nf(exList.length - 6)} weitere; Filter «Markierung: Ausgenommen».</p>` : ''}</div>` : ''}
      </fieldset>` : ''}
      ${facetColumn('of', ui.of, res, cur ? OF_KEYS.filter((k) => k !== 'prefix') : OF_KEYS, { searchLabel: cur ? 'In dieser Gruppe suchen' : 'In der ganzen Senderliste suchen', placeholder: 'Name', searchHelp: 'Mehrere Wörter: alle müssen passen; <span class="nw">«-backup»</span> schliesst aus.', compact: true })}
      ${chipsRow('of', ui.of, OF_KEYS, { extra: onlyChips, quiet: true })}
      <div class="rhead"><div class="rcount" aria-live="polite"><strong>${pl(hits.length, 'Sender', 'Sender')}</strong><span> ${cur ? 'in dieser Gruppe' : 'in der Senderliste'}</span></div>
        ${hits.length ? `<span class="aacts">${btn(`Alle ${nf(hits.length)} markieren`, 'of-call', { kind: 'ghost', data: { on: 1 }, fid: 'of-call-1' })}${btn(`Alle ${nf(hits.length)} demarkieren`, 'of-call', { kind: 'ghost', data: { on: 0 }, fid: 'of-call-0' })}${newInHits ? btn(`Bei ${nf(newInHits)} nicht mehr «neu» zeigen`, 'of-seen', { kind: 'ghost', fid: 'of-seen' }) : ''}</span>` : ''}</div>
      ${hits.length ? `<div class="tblw ofw"><table class="tbl of" aria-label="${cur ? `Sender in ${esc(cur.name)}` : 'Sender der Quelle'}" aria-rowcount="${hits.length + 1}">
        <thead><tr><th class="c-sel" scope="col"><span class="sr">Markiert</span></th><th scope="col" class="c-name">Name</th><th scope="col" class="c-y">Logo</th><th scope="col" class="c-y">Programm&shy;kennung</th><th scope="col" class="c-st"><span class="sr">Zustand</span></th></tr></thead>
        <tbody data-rove="oc" data-loadns="of" data-total="${hits.length}">${drawSpan(hits, cSpan, ofChannelRow, (k) => `<tr class="gaprow"><td colspan="5"><div class="gapin">${gapText(k, cSpan, 'Sender')}${gapBtn('of')}</div></td></tr>`)}</tbody></table></div>
        ${moreRow('of', cSpan.n, hits.length, cSpan)}`
        : `<div class="empty"><p>${Object.values(ui.of.f).some((v) => v?.length) || ui.of.q ? 'Kein Sender passt zu Suche und Filtern.' : 'In dieser Gruppe ist kein Sender.'}</p>${Object.values(ui.of.f).some((v) => v?.length) || ui.of.q ? btn('Alle Filter zurücksetzen', 'of-reset', { fid: 'of-empty-reset' }) : ''}</div>`}
    </section>
  </div>
  <div class="${cls('applybar', nChanged && 'has', ui.of.barMore && 'is-more')}" role="region" aria-label="Entwurf der Senderliste">
    ${nChanged ? `<p class="abt"><b>${words.head || 'Gewählte Gruppen ändern sich'}</b><span class="muted abx"> · noch nicht übernommen</span><span class="dw">${words.parts.join(' · ')}</span></p>
      <span class="aacts"><button type="button" class="btn ghost sm abmore" aria-expanded="${ui.of.barMore}" aria-controls="ab-more" data-act="of-barmore" data-fid="of-barmore"><span>Mehr</span></button>
        <span class="abx2" id="ab-more">${btn('Nur Änderungen zeigen', 'of-showpending', { kind: 'ghost', fid: 'of-showp' })}${btn('Verwerfen', 'of-discard', { kind: 'ghost', fid: 'of-discard' })}</span>${btn('Übernehmen …', 'of-apply', { kind: 'primary', fid: 'of-apply' })}</span>`
      : '<p class="muted">Kein Entwurf. Markieren und Wählen ändert das Angebot erst mit «Übernehmen».</p>'}
  </div>`;
}

wireFilters('of', () => ui.of, () => { ui.of.shown = WINDOW; render(); });
/* The group list keeps its own window (gshown, gtail…). */
const ogView = { get shown() { return ui.of.gshown; }, set shown(v) { ui.of.gshown = v; }, get tailFrom() { return ui.of.gtailFrom; }, set tailFrom(v) { ui.of.gtailFrom = v; }, get tailSig() { return ui.of.gtailSig; }, set tailSig(v) { ui.of.gtailSig = v; } };
const ogSig = () => JSON.stringify([ui.of.srcId, ui.of.gq, ui.of.gprefix, ui.of.show]);
const ofSig = () => JSON.stringify([ui.of.srcId, ui.of.group, ui.of.q, ui.of.f]);
wireSpan('og', () => ogView, ogSig, () => ofGroups().length);
wireSpan('of', () => ui.of, ofSig, () => ofResult().res.hits.length);
INP['of-gq'] = (v) => { ui.of.gq = v.trim(); ui.of.gshown = WINDOW; render(); };
CHG['of-gprefix'] = (v) => { ui.of.gprefix = v; ui.of.gshown = WINDOW; render(); };
ACT['og-more'] = () => { ui.of.gshown += WINDOW; soon(); };
ACT['of-show'] = (d) => { ui.of.show = d.v; ui.of.gshown = WINDOW; render(); };
ACT['of-showpending'] = () => {
  ui.of.show = 'pending'; ui.of.group = null; ui.of.detail = true; ui.of.f = { ...ui.of.f, chg: ['yes'] }; ui.of.shown = WINDOW;
  render(); say('Gezeigt werden nur Gruppen und Sender mit Änderungen. Der Filter «Entwurf» steht bei den Chips.');
};
ACT['of-open'] = (d) => {
  ui.of.group = d.id || null; ui.of.detail = true; ui.of.shown = WINDOW;
  render();
  if (!wide()) { document.getElementById('cp-h')?.focus(); window.scrollTo(0, document.getElementById('cp-h').getBoundingClientRect().top + scrollY - 140); }
};
ACT['of-back'] = () => {
  const id = ui.of.group;
  ui.of.detail = false;
  render();
  (document.querySelector(`[data-fid="ogn-${CSS.escape(id ?? '')}"]`) ?? document.querySelector('[data-fid="of-all"]'))?.focus();
};
const draftTouched = () => { ui.of.dv += 1; };
function ofSetChannel(c, on) { if (on === c.taken) ui.of.pend.delete(c.id); else ui.of.pend.set(c.id, on); draftTouched(); }
function setFollow(sg, on) { if (on === sg.follow) ui.of.follow.delete(sg.id); else ui.of.follow.set(sg.id, on); draftTouched(); }
/* The three modes of a group; switching is always an explicit act, never a side effect of a mark. */
/* Leaving «Alle, ausser demarkierten» remembers the exceptions; coming back restores those that are
   still unmarked, so a detour over «Nur markierte» loses nothing. */
function setMode(sg, mode) {
  if (groupInfo(sg).mode === 'all' && mode !== 'all') {
    const ex = sg.channels.filter((c) => !des(c)).map((c) => c.id);
    if (ex.length) ui.of.exMemo.set(sg.id, new Set(ex)); else ui.of.exMemo.delete(sg.id);
  }
  if (mode === 'all') {
    const memo = ui.of.exMemo.get(sg.id);
    sg.channels.forEach((c) => ofSetChannel(c, !(memo?.has(c.id) && !des(c))));
    setFollow(sg, true);
    ui.of.exMemo.delete(sg.id);
  }
  if (mode === 'marked') setFollow(sg, false);
  if (mode === 'none') { sg.channels.forEach((c) => ofSetChannel(c, false)); setFollow(sg, false); }
}
const curGroup = () => S.offers[ui.of.srcId].sgroups.find((g) => g.id === ui.of.group);
CHG['of-group'] = (on, el) => {
  const sg = S.offers[ui.of.srcId].sgroups.find((g) => g.id === el.dataset.id);
  setMode(sg, on ? 'all' : 'none');
  render();
  say(on ? `«${sg.name}» gewählt: ${nf(sg.channels.length)} Sender, neue kommen beim Abgleich dazu. Noch nicht übernommen.` : `«${sg.name}»: nichts mehr markiert. Noch nicht übernommen.`);
};
CHG['of-mode'] = (v) => {
  const sg = curGroup();
  setMode(sg, v);
  render();
  say({ all: `«${sg.name}»: alle Sender, neue kommen dazu.`, marked: `«${sg.name}»: nur die markierten; neue kommen nicht mehr dazu.`, none: `«${sg.name}»: nichts.` }[v]);
};
CHG['of-ch'] = (on, el) => {
  const c = S.byId.get(Number(el.dataset.id));
  ofSetChannel(c, on);
  render();
  const sg = sgroupOf(c);
  if (!on && desFollow(sg)) say(`«${c.name}» ist eine Ausnahme in «${sg.name}». Neue Sender der Gruppe kommen weiter dazu.`);
};
ACT['of-unex'] = (d) => { ofSetChannel(S.byId.get(Number(d.id)), true); ui.fallbackFocus = '[data-fid="of-mode-all"]'; render(); };
ACT['of-call'] = (d) => {
  const on = d.on === '1';
  const cs = ofResult().res.hits;
  cs.forEach((c) => ofSetChannel(c, on));
  render();
  say(`${nf(cs.length)} Sender ${on ? 'markiert' : 'demarkiert'}. Noch nicht übernommen.`);
};
ACT['of-seen'] = () => {
  const cs = ofResult().res.hits.filter((c) => c.isNew);
  cs.forEach((c) => { c.isNew = false; });
  const off = S.offers[ui.of.srcId];
  off.sgroups.forEach((g) => { if (g.isNew && !g.channels.some((c) => c.isNew)) g.isNew = false; });
  src(ui.of.srcId).newGroups = off.sgroups.filter((g) => g.isNew).length;
  bump(); ui.fallbackFocus = '[data-fid="of-q"]'; render();
  toast(`${pl(cs.length, 'Sender zeigt', 'Sender zeigen')} nicht mehr «neu». Sie bleiben in der Senderliste.`, 'ok');
};
ACT['of-gall'] = (d) => {
  const on = d.on === '1';
  const gs = ofGroups();
  gs.forEach((g) => setMode(g, on ? 'all' : 'none'));
  render();
  say(`${nf(gs.length)} Gruppen ${on ? 'gewählt' : 'abgewählt'}. Noch nicht übernommen.`);
};
ACT['of-barmore'] = () => { ui.of.barMore = !ui.of.barMore; render(); };
ACT['of-discard'] = () => {
  ui.of.pend.clear(); ui.of.follow.clear(); ui.of.exMemo.clear(); ui.of.barMore = false; draftTouched();
  if (ui.of.show === 'pending') ui.of.show = 'all';
  ui.of.f.chg = [];
  ui.fallbackFocus = '#list-title'; render(); say('Entwurf verworfen.');
};
ACT['of-apply'] = () => {
  const diff = pendingDiff();
  const groups = new Map();
  const off = S.offers[ui.of.srcId];
  for (const sg of off.sgroups) {
    if (!desFollow(sg) || !diff.adds.some((c) => c.sg === sg.id)) continue;
    const vg = vgroupFor(sg) ?? S.vgroups.find((g) => g.name.toLowerCase() === stripPrefix(sg.name).toLowerCase());
    groups.set(sg.id, vg ? String(vg.id) : `new:${stripPrefix(sg.name)}`);
  }
  openDialog('apply', { groups, single: 'none', start: String(lastNumber() + 1) });
};

DIALOGS.apply = (p) => {
  const diff = pendingDiff();
  const viaGroup = diff.adds.filter((c) => desFollow(sgroupOf(c)));
  const singles = diff.adds.filter((c) => !desFollow(sgroupOf(c)));
  const start = Number(p.start);
  const validStart = Number.isInteger(start) && start >= 1 && start <= 99999;
  const used = takenNumbers();
  let n = start;
  let last = start;
  if (validStart) for (let i = 0; i < diff.adds.length; i += 1) { while (used.has(n)) n += 1; last = n; n += 1; }
  const off = S.offers[ui.of.srcId];
  const gList = off.sgroups.filter((sg) => p.groups.has(sg.id));
  const shownG = gList.slice(0, 5);
  const words = draftWords(diff);
  const adds = diff.adds.length;
  const rem = diff.removes.length;
  const label = adds && rem ? `Übernehmen: ${nf(adds)} dazu, ${nf(rem)} weg` : rem ? `${pl(rem, 'Sender', 'Sender')} aus dem Angebot nehmen` : adds ? `${pl(adds, 'Sender', 'Sender')} ins Angebot nehmen` : 'Übernehmen';
  return {
    title: `Senderliste von «${esc(src(ui.of.srcId).name)}» übernehmen`,
    wide: true,
    body: `${words.parts.length ? `<p class="dsum">${words.parts.join(' · ')}</p>` : ''}
      ${adds ? `<section class="apsec"><h3>${pl(adds, 'Sender kommt', 'Sender kommen')} ins Angebot</h3>
        ${gList.length ? `<p class="muted">${pl(viaGroup.length, 'Sender kommt', 'Sender kommen')} über gewählte Gruppen; deren neue Sender kommen beim Abgleich dazu. In welche Gruppe der Zuschauer?</p>
        <div class="apgrid">${shownG.map((sg) => `<div class="apg"><b>${esc(sg.name)}</b><span class="muted">${groupWords(groupInfo(sg))}</span></div>${groupCombo(`ap-${sg.id}`, p.groups.get(sg.id), { label: `Gruppe für ${esc(sg.name)}`, suggest: stripPrefix(sg.name), onPick: (v) => { p.groups.set(sg.id, v); } })}`).join('')}</div>
        ${gList.length > 5 ? `<p class="muted">Die übrigen ${nf(gList.length - 5)} Gruppen bekommen je eine neue Gruppe mit ihrem Namen ohne Präfix. Ändern lässt sich das danach unter «Gruppen».</p>` : ''}` : ''}
        ${singles.length ? groupCombo('ap-single', p.single, { label: `Gruppe für ${pl(singles.length, 'einzeln markierten Sender', 'einzeln markierte Sender')}`, onPick: (v) => { p.single = v; }, hint: 'Einzeln markierte Sender kommen allein; neue Sender ihrer Gruppe kommen nicht nach.' }) : ''}
        <div class="fld"><label for="ap-start">Nummern ab</label><input id="ap-start" class="inp num" inputmode="numeric" value="${esc(p.start)}" data-input="ap-start" data-delay="250" data-fid="ap-start"${validStart ? '' : ' aria-invalid="true"'}>
          <span class="${validStart ? 'hint' : 'hint err'}">${validStart ? (adds === 1 ? `Der neue Sender bekommt die Nummer ${start}; vergebene Nummern werden übersprungen.` : `Die neuen Sender bekommen ${start === last ? `die Nummer ${start}` : `${start} bis ${last}`}; vergebene Nummern werden übersprungen.`) : 'Eine ganze Zahl von 1 bis 99999.'}</span></div>
        <p class="note">${icon('info', 16)}<span>Danach holt der Server Logos und Programmdaten nur für ${adds === 1 ? 'diesen Sender' : `diese ${nf(adds)} Sender`}. Wie weit er ist, steht oben unter «Unterwegs».</span></p></section>` : ''}
      ${diff.followOff.length && !rem ? `<section class="apsec"><h3>Gewählte Gruppen</h3><ul class="plain">${diff.followOff.slice(0, 4).map((sg) => `<li>«${esc(sg.name)}» nimmt neue Sender nicht mehr mit; die markierten bleiben im Angebot.</li>`).join('')}</ul></section>` : ''}
      ${rem ? `<section class="apsec"><h3>${pl(rem, 'Sender fällt', 'Sender fallen')} aus dem Angebot</h3>${removalFacts(diff.removes, { followOf: desFollow })}</section>` : ''}`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn(label, 'applyDo', { kind: rem ? 'danger' : 'primary', fid: 'dlg-ok', disabled: adds > 0 && !validStart })}`,
  };
};
INP['ap-start'] = (v) => { dlgState.props.start = v; drawDialog(); };
ACT.applyDo = () => {
  const p = dlgState.props;
  dlgState.opener = null;
  const r = applyOffer(ui.of.srcId, { groups: p.groups, single: p.single, start: Number(p.start) });
  ui.of.pend.clear(); ui.of.follow.clear(); ui.of.exMemo.clear(); ui.of.barMore = false; draftTouched(); ui.of.firstRun = false;
  if (ui.of.show === 'pending') ui.of.show = 'all';
  ui.of.f.chg = [];
  src(ui.of.srcId).fresh = false;
  bump();
  ui.fallbackFocus = r.added ? '#prep-title' : '#list-title';
  closeDialog();
  toast(`Übernommen: ${[r.added && `${pl(r.added, 'Sender', 'Sender')} neu im Angebot`, r.removed && `${pl(r.removed, 'Sender', 'Sender')} aus dem Angebot genommen`].filter(Boolean).join(', ') || 'gewählte Gruppen geändert'}.${r.added ? ' Logos und Programmdaten sind unterwegs.' : ''}`, 'ok');
};

/* A group picker's value to a group id: an existing group, a new one, or none. */
function resolveGroup(v, { origin = null, fromSg = null } = {}) {
  if (!v || v === 'none' || v === 'newask') return null;
  if (v.startsWith('new:')) {
    const name = v.slice(4).trim();
    const ex = S.vgroups.find((g) => g.name.toLowerCase() === name.toLowerCase());
    if (ex) return ex.id;
    const g = { id: S.nextGroupId++, name, origin, hidden: false, fromSg };
    S.vgroups.push(g);
    return g.id;
  }
  return Number(v);
}

/* Takes over the draft: marks into the Angebot, chosen groups follow; returns the counts. */
function applyOffer(srcId, { groups = new Map(), single = 'none', start = lastNumber() + 1 } = {}) {
  const off = S.offers[srcId];
  const { adds, removes } = pendingDiff();
  for (const c of removes) untakeChannel(c);
  for (const sg of off.sgroups) if (ui.of.follow.has(sg.id)) sg.follow = ui.of.follow.get(sg.id);
  const target = new Map();
  for (const sg of off.sgroups) {
    if (!sg.follow || !adds.some((c) => c.sg === sg.id)) continue;
    const v = groups.get(sg.id) ?? (vgroupFor(sg) ? String(vgroupFor(sg).id) : `new:${stripPrefix(sg.name)}`);
    target.set(sg.id, resolveGroup(v, { origin: srcId, fromSg: sg.id }));
  }
  const singleId = resolveGroup(single);
  const used = takenNumbers();
  let n = start;
  adds.sort((a, b) => a.sg.localeCompare(b.sg) || a.id - b.id);
  for (const c of adds) {
    while (used.has(n)) n += 1;
    takeChannel(c, { number: n, groupId: target.has(c.sg) ? target.get(c.sg) : singleId });
    used.add(n);
    n += 1;
  }
  dropEmptySourceGroups();
  endLegacyPrep();
  off.sgroups.forEach((g) => { if (g.channels.some((c) => c.taken)) g.isNew = false; });
  src(srcId).newGroups = off.sgroups.filter((g) => g.isNew).length;
  if (adds.length) startPrep(adds.map((c) => c.id), { nord: 'pn', sued: 'pd' }[srcId] ?? 'pk');
  return { added: adds.length, removed: removes.length };
}
/* «Alles übernehmen»: every group chosen, each with a group of its name. */
function takeAll(srcId) {
  const off = S.offers[srcId];
  let n = nextFree(lastNumber() + 1);
  const ids = [];
  const used = takenNumbers();
  for (const sg of off.sgroups) {
    sg.follow = true;
    const gid = resolveGroup(`new:${stripPrefix(sg.name)}`, { origin: srcId, fromSg: sg.id });
    for (const c of sg.channels) { while (used.has(n)) n += 1; takeChannel(c, { number: n, groupId: gid }); used.add(n); ids.push(c.id); n += 1; }
  }
  startPrep(ids, { nord: 'pn', sued: 'pd' }[srcId] ?? 'pk');
  return ids;
}

/* ---------- the form of a source (one form for adding and changing) ---------- */
const BIG = 500;
ACT.addSource = () => openDialog('source', { mode: 'add', xt: false, name: '', adr: '', server: '', user: '', pass: '', checked: false, checking: false, take: '', done: null });
ACT.addBig = () => openDialog('source', { mode: 'add', xt: true, name: 'Anbieter Süd', server: 'http://anbieter-sued.example:8080', user: 'familie', pass: 'geheim', adr: '', checked: false, checking: false, take: '', done: null, demo: 'sued' });
ACT.addSmallSrc = () => {
  openDialog('source', { mode: 'add', xt: false, name: 'Kabel Gast', adr: 'http://kabel-gast.example/liste.m3u', server: '', user: '', pass: '', checked: false, checking: true, take: '', done: null, demo: 'gast' });
  setTimeout(() => { if (dlgState?.name === 'source') { dlgState.props.checking = false; dlgState.props.checked = true; dlgState.props.take = 'all'; drawDialog(); say('Senderliste erkannt: 38 Sender in 4 Gruppen.'); } }, 800);
};
ACT.editSource = (d) => {
  const s = src(d.id);
  openDialog('source', { mode: 'edit', id: s.id, xt: s.kind === 'xtream', name: s.name, server: s.kind === 'xtream' ? `http://${s.id === 'nord' ? 'anbieter-nord' : 'anbieter-sued'}.example:8080` : '', user: s.user ?? '', pass: '', adr: '', checked: true });
};
const PROBE = { sued: { n: 9806, g: 263, kind: 'Xtream-Zugang' }, gast: { n: 38, g: 4, kind: 'Senderliste' } };

DIALOGS.source = (p) => {
  const edit = p.mode === 'edit';
  const s = edit ? src(p.id) : null;
  const off = edit ? S.offers[p.id] : null;
  if (p.done) {
    const ds = src(p.done);
    const doff = S.offers[p.done];
    const nums = doff.channels.map((c) => c.number).filter(Boolean);
    return {
      title: `«${esc(ds.name)}» ist hinzugefügt`,
      body: `<div class="notice ok"><div class="nt">${icon('check', 18)}<div><b>${pl(doff.channels.length, 'Sender ist', 'Sender sind')} im Angebot, in ${pl(doff.sgroups.length, 'Gruppe', 'Gruppen')}.</b>
        <p>Nummern ${Math.min(...nums)} bis ${Math.max(...nums)}. Alle Gruppen sind gewählt; neue Sender kommen beim Abgleich dazu. Logos und Programmdaten sind unterwegs.</p></div></div></div>`,
      actions: `${btn('Schliessen', 'closeDialog', { fid: 'dlg-cancel' })}${btn('Ersten Sender abspielen', 'playFirst', { kind: 'primary', fid: 'dlg-ok', ic: 'tv' })}`,
    };
  }
  const probe = PROBE[p.demo] ?? (p.xt ? PROBE.sued : PROBE.gast);
  const big = probe.n >= BIG;
  const result = p.checking ? `<p class="result" role="status">${p.xt ? 'Anmeldung wird geprüft …' : 'Adresse wird geprüft …'}</p>`
    : p.checked && !edit ? `<div class="notice ok" role="status"><div class="nt">${icon('check', 18)}<div><b>${probe.kind} erkannt: ${nf(probe.n)} Sender in ${pl(probe.g, 'Gruppe', 'Gruppen')}.</b></div></div></div>
      <fieldset class="fld take"><legend>Was kommt ins Angebot?</legend>
        <label class="rad"><input type="radio" name="sf-take" value="all" data-change="src-take" data-fid="sf-take-all"${p.take === 'all' ? ' checked' : ''}><span>Alles übernehmen <span class="muted">${big ? `${nf(probe.n)} Sender; Logos und Programmdaten holt der Server für alle.` : `${nf(probe.n)} Sender, alle Gruppen gewählt; neue kommen beim Abgleich dazu.`}</span></span></label>
        <label class="rad"><input type="radio" name="sf-take" value="pick" data-change="src-take" data-fid="sf-take-pick"${p.take === 'pick' ? ' checked' : ''}><span>Auswählen … <span class="muted">Danach öffnet sich die Senderliste der Quelle. Bis du übernimmst, kommt nichts ins Angebot.</span></span></label>
        <span class="hint">${big ? `Ab ${nf(BIG)} Sendern ist «Auswählen …» vorgewählt.` : `Unter ${nf(BIG)} Sendern ist «Alles übernehmen» vorgewählt.`}</span>
      </fieldset>` : '';
  const addLabel = p.take === 'pick' ? 'Hinzufügen und auswählen' : 'Hinzufügen';
  return {
    title: edit ? `«${esc(s.name)}» bearbeiten` : 'Quelle hinzufügen',
    body: `<div class="srcform"><div class="srcmain">
      ${p.xt ? `<fieldset class="fld"><legend>Xtream-Zugang</legend>
        <div class="fld"><label for="sf-srv">Server</label><input id="sf-srv" class="inp" value="${esc(p.server)}" data-input="src-text" data-key="server" data-delay="0" data-fid="sf-srv"><span class="hint">Die Adresse des Anbieters mit http oder https.</span></div>
        <div class="fld"><label for="sf-user">Benutzer</label><input id="sf-user" class="inp" value="${esc(p.user)}" data-input="src-text" data-key="user" data-delay="0" data-fid="sf-user"></div>
        <div class="fld"><label for="sf-pass">Passwort</label><input id="sf-pass" class="inp" type="password" value="${esc(p.pass)}" data-input="src-text" data-key="pass" data-delay="0" data-fid="sf-pass" autocomplete="off"><span class="hint">${edit ? 'Leer lassen, um das gespeicherte Passwort zu behalten. Es wird nie angezeigt.' : 'Wird verschlüsselt gespeichert und nie mehr angezeigt. Im Mockup vorausgefüllt.'}</span></div>
      </fieldset>${edit ? '' : btn('Adresse oder Datei statt Xtream', 'src-xt', { kind: 'ghost', fid: 'sf-xt' })}`
      : `<div class="fld"><label for="sf-adr">Adresse oder Datei</label><input id="sf-adr" class="inp" value="${esc(p.adr)}" placeholder="${edit ? 'Leer lassen, um die gespeicherte Adresse zu behalten' : 'http://… oder Datei wählen'}" data-input="src-text" data-key="adr" data-delay="0" data-fid="sf-adr"><span class="hint">Die Prüfung startet selbst, sobald eine Adresse dasteht.</span></div>
        ${edit ? '' : btn('Xtream-Zugang eingeben', 'src-xt', { kind: 'ghost', fid: 'sf-xt' })}`}
      ${!edit && !p.checked && p.xt ? btn(p.checking ? 'Wird geprüft …' : 'Anmeldung prüfen', 'srcCheck', { kind: 'secondary', fid: 'sf-check', disabled: p.checking }) : ''}
      ${result}
      <div class="fld"><label for="sf-name">Name</label><input id="sf-name" class="inp" value="${esc(p.name)}" data-input="src-text" data-key="name" data-delay="0" data-fid="sf-name"><span class="hint">So heisst die Quelle in der Verwaltung.</span></div>
      ${edit && off && s.kind !== 'stream' ? `<div class="srow"><div><b>Senderliste</b><span class="sub">${nf(off.channels.filter((c) => c.taken).length)} von ${nf(off.channels.length)} Sendern im Angebot, ${pl(off.sgroups.filter((g) => g.follow).length, 'Gruppe', 'Gruppen')} gewählt. Ersetzt «Gruppen, die hereinkommen».</span></div>${btn('Senderliste öffnen', 'srcToList', { fid: 'sf-list' })}</div>` : ''}
      ${band('sf-slots', 'Empfangsplätze', `${edit ? s.slots : 1} ${edit && s.slots !== 1 ? 'Plätze' : 'Platz'}`, `<div class="fld"><label for="sf-sl">Plätze</label><input id="sf-sl" class="inp num" value="${edit ? s.slots : ''}" data-fid="sf-sl"><span class="hint">So viele Verbindungen erlaubt der Anbieter gleichzeitig. Leer: die Vorgabe der Art, meist 1.</span></div>`, { level: 'h3' })}
      ${band('sf-home', 'Heimnetz und Kennung', 'auch ausser Haus', '<p class="muted">Unverändert wie heute: «Nur im Heimnetz», Kennung (User-Agent).</p>', { level: 'h3' })}
      </div></div>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${edit ? btn('Speichern', 'srcSave', { kind: 'primary', fid: 'dlg-ok' })
      : btn(addLabel, 'srcAdd', { kind: 'primary', fid: 'dlg-ok', disabled: !p.checked || !p.take })}`,
  };
};
INP['src-text'] = (v, el) => {
  const p = dlgState.props;
  p[el.dataset.key] = v;
  if (el.dataset.key === 'adr' && v.trim().length > 8 && !p.checked && !p.checking) {
    p.checking = true; p.demo = 'gast'; if (!p.name) p.name = 'Kabel Gast'; drawDialog();
    setTimeout(() => { if (dlgState?.name === 'source') { p.checking = false; p.checked = true; p.take = 'all'; drawDialog(); } }, 800);
  }
};
CHG['src-take'] = (v) => { dlgState.props.take = v; drawDialog(); };
ACT['src-xt'] = () => { const p = dlgState.props; p.xt = !p.xt; p.checked = false; p.take = ''; if (p.xt && !p.server) { Object.assign(p, { server: 'http://anbieter-sued.example:8080', user: 'familie', pass: 'geheim', name: p.name || 'Anbieter Süd', demo: 'sued' }); } drawDialog(); };
ACT.srcCheck = () => {
  dlgState.props.checking = true; drawDialog();
  setTimeout(() => {
    if (!dlgState) return;
    const p = dlgState.props;
    const probe = PROBE[p.demo] ?? PROBE.sued;
    p.checking = false; p.checked = true; p.take = probe.n >= BIG ? 'pick' : 'all';
    drawDialog();
    dlg.querySelector('[data-fid="sf-take-pick"], [data-fid="sf-take-all"]:checked')?.focus();
  }, 900);
};
ACT.srcSave = () => { closeDialog(); toast('Quelle gespeichert.', 'ok'); };
ACT.srcToList = () => { const id = dlgState.props.id; closeDialog(); ACT.goList({ id }); };
ACT.playFirst = () => {
  const id = dlgState.props.done;
  const c = S.offers[id].channels.slice().sort((a, b) => a.number - b.number)[0];
  closeDialog();
  toast(`Öffnet den Player mit «${esc(shown(c))}» (Nr. ${c.number}), wie heute.`, 'ok');
};
ACT.srcAdd = () => {
  const p = dlgState.props;
  const id = p.demo === 'gast' || !p.xt ? 'gast' : 'sued';
  if (S.sources.some((s) => s.id === id)) { p.error = `«${id === 'gast' ? 'Kabel Gast' : 'Anbieter Süd'}» gibt es im Mockup schon. «Mockup zurücksetzen» oben stellt den Anfang wieder her.`; drawDialog(); return; }
  const s = id === 'gast' ? addSmall(S) : addSued(S);
  if (p.name.trim()) s.name = p.name.trim();
  bump();
  if (p.take === 'all') {
    takeAll(id);
    s.fresh = false;
    bump();
    p.done = id;
    render();
    drawDialog();
    dlg.querySelector('[data-fid="dlg-ok"]')?.focus();
    say(`«${s.name}» ist hinzugefügt. Alle Sender sind im Angebot.`);
    return;
  }
  dlgState.opener = null;
  ui.of = ofFresh(id);
  ui.of.firstRun = true;
  ui.fallbackFocus = '#list-title';
  closeDialog();
  go(`#/liste/${id}`);
  setTimeout(() => document.getElementById('list-title')?.focus(), 50);
};
