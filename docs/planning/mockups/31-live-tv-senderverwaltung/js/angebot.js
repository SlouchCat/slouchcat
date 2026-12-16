/* «Quellen» with the offer of a source: what the source has, what the owner took, the first
   choice after adding a source (Variante A: the offer right after the dialog; Variante B: a second
   step inside the dialog), the dialog «Anwenden» and the sync. */
'use strict';

function ofFresh(srcId) {
  return { srcId, gq: '', gprefix: '', show: 'all', group: null, q: '', quality: '', backup: '', logo: '', epg: '', mark: '',
    page: 1, size: 50, gpage: 1, gsize: 50, pend: new Map(), follow: new Map(), firstRun: false };
}
ui.of = ofFresh('nord');

const stripPrefix = (n) => n.replace(/^[A-Z]{2}(:|\s?\|)\s*/, '');
const des = (c) => (ui.of.pend.has(c.id) ? ui.of.pend.get(c.id) : c.taken);
const desFollow = (sg) => (ui.of.follow.has(sg.id) ? ui.of.follow.get(sg.id) : sg.follow);
function groupState(sg) {
  let n = 0;
  for (const c of sg.channels) if (des(c)) n += 1;
  return n === 0 ? false : n === sg.channels.length ? true : 'mixed';
}
function pendingDiff() {
  const adds = [];
  const removes = [];
  for (const [id, v] of ui.of.pend) {
    const c = S.byId.get(id);
    if (v && !c.taken) adds.push(c);
    if (!v && c.taken) removes.push(c);
  }
  const offer = S.offers[ui.of.srcId];
  const newWhole = offer.sgroups.filter((sg) => desFollow(sg) && !sg.follow);
  return { adds, removes, newWhole };
}

/* The fraction: «11 von 24 812». The one bold element of the page. */
function share(taken, total, { label = 'Sendern', small = false } = {}) {
  const pct = total ? Math.max(taken ? 0.6 : 0, (taken / total) * 100) : 0;
  return `<span class="${cls('share', small && 'small')}"><span class="shn"><b>${nf(taken)}</b> von ${nf(total)} ${label}</span>
    <span class="meter" role="img" aria-label="${nf(taken)} von ${nf(total)}"><span style="width:${pct}%"></span></span></span>`;
}

/* ---------- Quellen ---------- */
function quellenPage() {
  const rows = S.sources.map((s) => {
    const off = S.offers[s.id];
    const total = off.channels.length;
    const taken = off.channels.filter((c) => c.taken).length;
    const whole = off.sgroups.filter((g) => g.follow).length;
    const big = s.kind !== 'stream';
    const kind = { xtream: 'Xtream-Zugang', list: 'Senderliste (M3U)', stream: 'Einzelner Strom' }[s.kind];
    const sub = s.kind === 'xtream' ? `Benutzer ${esc(s.user)} · bis ${esc(s.expires)} · 1 von ${s.slots} Verbindungen` : esc(s.origin);
    return `<tr data-row="${s.id}">
      <th scope="row" class="c-name"><div class="nmt"><div class="n1">${esc(s.name)}${s.fresh ? chip('neu hinzugefügt', 'info') : ''}</div><div class="n2">${kind} · ${sub}</div></div></th>
      <td class="c-share">${big ? share(taken, total, { small: true }) : `<span class="shn"><b>${taken}</b> Sender</span>`}</td>
      <td class="c-grp">${big ? `${nf(whole)} ganz übernommen<span class="sub">${nf(off.sgroups.length)} im Angebot${s.newGroups ? ` · <button type="button" class="lnk" data-act="goNew" data-id="${s.id}" data-col="1" data-fid="new-${s.id}">${pl(s.newGroups, 'neue', 'neue')}</button>` : ''}</span>` : '–'}</td>
      <td class="c-slot">${s.slots}</td>
      <td class="c-st">${chip('In Ordnung', 'ok')}<span class="sub">Abgleich ${esc(s.lastSync)}</span></td>
      <td class="c-act">${big ? btn('Angebot', 'goOffer', { kind: 'secondary', data: { id: s.id, col: 2 }, fid: `of-${s.id}`, aria: `Angebot von ${s.name}` }) : ''}
        ${s.kind !== 'stream' ? btn('Abgleichen', 'syncSource', { kind: 'ghost', data: { id: s.id, col: 3 }, fid: `sy-${s.id}`, aria: `${s.name} abgleichen` }) : ''}
        ${btn('Bearbeiten', 'editSource', { kind: 'ghost', data: { id: s.id, col: 4 }, fid: `ed-${s.id}`, aria: `${s.name} bearbeiten` })}
        ${btn('Entfernen', 'removeSource', { kind: 'ghost', data: { id: s.id, col: 5 }, fid: `rm-${s.id}`, aria: `${s.name} entfernen` })}</td></tr>`;
  }).join('');
  return `${prepStrip()}
  <div class="toolbar"><p class="lead">Eine Quelle bringt ihr <b>Angebot</b> mit. Herein kommt nur, was du daraus übernimmst.</p>
    ${btn('Quelle hinzufügen', 'addSource', { kind: 'primary', sm: true, ic: 'plus', fid: 'add-src' })}</div>
  <div class="tblw"><table class="tbl src" aria-label="Quellen">
    <thead><tr><th scope="col">Name</th><th scope="col">Übernommen</th><th scope="col">Gruppen der Quelle</th><th scope="col">Plätze</th><th scope="col">Zustand</th><th scope="col"><span class="sr">Aktionen</span></th></tr></thead>
    <tbody data-rove="src">${rows}</tbody></table></div>`;
}
ACT.goNew = (d) => { ui.of = ofFresh(d.id); ui.of.show = 'new'; go(`#/angebot/${d.id}`); };
ACT.removeSource = (d) => toast(`Entfernen fragt wie heute nach («${esc(src(d.id).name)} entfernen?»). Im Mockup nicht ausgeführt.`);

ACT.syncSource = (d) => {
  const s = src(d.id);
  toast(`Abgleich von «${esc(s.name)}» läuft …`);
  setTimeout(() => {
    const off = S.offers[s.id];
    const msgs = [];
    const alp = off.sgroups.find((g) => /Sport Alpin|SPORT ALPIN/.test(g.name));
    if (s.kind === 'xtream' && alp) {
      const nm = s.id === 'nord' ? `CH: Sport Alpin ${7 + (alp.channels.length - 11)} HD` : `CH| SPORT ALPIN ${7 + (alp.channels.length - 11)} HD`;
      const c = { ...alp.channels[0], id: Math.max(...S.channels.map((x) => x.id)) + 1, name: nm, own: '', taken: false, number: null, vgroups: [], logo: 'fehlt', guide: 'none', watched: '', keepWarm: false };
      alp.channels.push(c); off.channels.push(c); S.channels.push(c); S.byId.set(c.id, c);
      if (alp.follow) {
        const vg = S.vgroups.find((g) => alp.channels.some((x) => x.taken && x.vgroups.includes(g.id)));
        takeChannel(c, { number: nextFree(lastNumber() + 1), groupId: vg?.id });
        startPrep([c.id], s.id === 'nord' ? 'pn' : 'pd');
        msgs.push(`1 neuer Sender in «${esc(alp.name)}» ist übernommen, weil du die Gruppe ganz übernommen hast`);
      } else {
        msgs.push(`1 neuer Sender in «${esc(alp.name)}» steht im Angebot`);
      }
      const ng = { id: `${s.id}:${off.sgroups.length}`, src: s.id, idx: off.sgroups.length, name: s.id === 'nord' ? 'CH: Curling' : 'CH| CURLING', prefix: 'CH', follow: false, isNew: true, channels: [] };
      for (let k = 0; k < 4; k += 1) {
        const x = { ...alp.channels[0], id: Math.max(...S.channels.map((y) => y.id)) + 1, sg: ng.id, alpine: false, name: `${s.id === 'nord' ? 'CH: ' : 'CH| '}Curling ${k + 1} HD`, own: '', taken: false, number: null, vgroups: [], logo: 'fehlt', guide: 'none', watched: '' };
        ng.channels.push(x); off.channels.push(x); S.channels.push(x); S.byId.set(x.id, x);
      }
      off.sgroups.push(ng);
      s.newGroups += 1;
      msgs.push('1 neue Gruppe steht im Angebot; herein kommt sie nicht von selbst');
    }
    s.lastSync = 'gerade eben';
    bump(); render();
    toast(`Abgleich fertig. ${msgs.join('. ')}.`, 'ok');
  }, 1400);
};

/* ---------- the offer ---------- */
function ofGroups() {
  const off = S.offers[ui.of.srcId];
  const q = ui.of.gq.toLowerCase();
  return off.sgroups.filter((g) => {
    if (ui.of.gprefix && g.prefix !== (ui.of.gprefix === '-' ? '' : ui.of.gprefix)) return false;
    if (q && !g.name.toLowerCase().includes(q)) return false;
    if (ui.of.show === 'mine') return g.channels.some((c) => c.taken);
    if (ui.of.show === 'new') return g.isNew;
    if (ui.of.show === 'pending') return g.channels.some((c) => ui.of.pend.has(c.id) && ui.of.pend.get(c.id) !== c.taken);
    return true;
  });
}
function ofChannels() {
  const off = S.offers[ui.of.srcId];
  const base = ui.of.group ? off.sgroups.find((g) => g.id === ui.of.group).channels : off.channels;
  const pq = parseQuery(ui.of.q);
  const qq = pq.inc.length || pq.exc.length;
  return base.filter((c) => {
    if (!ui.of.group && ui.of.gprefix && c.prefix !== (ui.of.gprefix === '-' ? '' : ui.of.gprefix)) return false;
    if (ui.of.quality !== '' && c.quality !== (ui.of.quality === '-' ? '' : ui.of.quality)) return false;
    if (ui.of.backup === 'no' && c.backup) return false;
    if (ui.of.backup === 'yes' && !c.backup) return false;
    if (ui.of.logo === 'yes' && !c.srcLogo) return false;
    if (ui.of.logo === 'no' && c.srcLogo) return false;
    if (ui.of.epg === 'yes' && !c.epgId) return false;
    if (ui.of.epg === 'no' && c.epgId) return false;
    if (ui.of.mark === 'on' && !des(c)) return false;
    if (ui.of.mark === 'off' && des(c)) return false;
    if (qq && !matchQuery(c.name.toLowerCase(), pq)) return false;
    return true;
  });
}

function ofGroupRow(g) {
  const st = groupState(g);
  const taken = g.channels.filter((c) => c.taken).length;
  const nDes = g.channels.filter(des).length;
  const changed = nDes !== taken || desFollow(g) !== g.follow;
  const sel = ui.of.group === g.id;
  let info = taken === g.channels.length && g.follow ? 'ganz übernommen' : taken ? `${nf(taken)} übernommen` : '';
  if (changed) info = nDes > taken ? `wird übernommen${st === true ? ', ganz' : `: ${nf(nDes)}`}` : nDes === 0 ? 'wird entfernt' : `wird geändert: ${nf(nDes)}`;
  return `<li data-row="${esc(g.id)}" class="${cls('grp', sel && 'is-current', changed && 'is-changed')}">
    ${checkbox(st, 'of-group', `${g.name} ganz übernehmen`, { fid: `og-${g.id}`, data: { id: g.id, col: 0 } })}
    <button type="button" class="gname" data-act="of-open" data-id="${esc(g.id)}" data-col="1" data-fid="ogn-${g.id}" aria-current="${sel ? 'true' : 'false'}" aria-label="${esc(g.name)}, ${g.channels.length} Sender${info ? `, ${info}` : ''}: Sender zeigen">
      <span class="gt"><span class="clip">${esc(g.name)}</span>${g.isNew ? chip('neu', 'info') : ''}</span>
      <span class="gm">${nf(g.channels.length)} Sender${info ? ` · <span class="${changed ? 'chg' : 'tk'}">${info}</span>` : ''}</span></button></li>`;
}

function ofChannelRow(c) {
  const d = des(c);
  const changed = d !== c.taken;
  const st = changed ? (d ? 'wird übernommen' : 'wird entfernt') : c.taken ? 'übernommen' : '';
  return `<tr data-row="${c.id}" class="${cls(d && 'is-sel', changed && 'is-changed')}">
    <td class="c-sel">${checkbox(d, 'of-ch', `${c.name} übernehmen`, { fid: `oc-${c.id}`, data: { id: c.id, col: 0 } })}</td>
    <th scope="row" class="c-name"><div class="nm">${logoTile(c.name, c.srcLogo ? 'da' : 'fehlt', 24)}<div class="nmt"><div class="n1"><span class="clip">${esc(c.name)}</span></div>
      ${ui.of.group ? '' : `<div class="n2"><span class="clip">${esc(sgroupOf(c).name)}</span></div>`}</div></div></th>
    <td class="c-y">${c.srcLogo ? 'ja' : '<span class="no">nein</span>'}</td>
    <td class="c-y">${c.epgId ? 'ja' : '<span class="no">nein</span>'}</td>
    <td class="c-st">${st ? `<span class="${changed ? 'chg' : 'tk'}">${st}</span>` : ''}</td></tr>`;
}

function ofSelect(label, key, opts) {
  return `<label class="fld inline"><span>${label}</span><select class="sel sm" data-change="of-set" data-key="${key}" data-fid="of-${key}">
    ${opts.map(([v, t]) => `<option value="${v}"${ui.of[key] === v ? ' selected' : ''}>${t}</option>`).join('')}</select></label>`;
}

function angebotPage(srcId) {
  if (ui.of.srcId !== srcId) ui.of = ofFresh(srcId);
  const s = src(srcId);
  const off = S.offers[srcId];
  const taken = off.channels.filter((c) => c.taken).length;
  const whole = off.sgroups.filter((g) => g.follow).length;
  const groups = ofGroups();
  const gpages = Math.max(1, Math.ceil(groups.length / ui.of.gsize));
  ui.of.gpage = Math.min(ui.of.gpage, gpages);
  const gshow = groups.slice((ui.of.gpage - 1) * ui.of.gsize, ui.of.gpage * ui.of.gsize);
  const chans = ofChannels();
  const pages = Math.max(1, Math.ceil(chans.length / ui.of.size));
  ui.of.page = Math.min(ui.of.page, pages);
  const cshow = chans.slice((ui.of.page - 1) * ui.of.size, ui.of.page * ui.of.size);
  const prefixes = [...new Set(off.sgroups.map((g) => g.prefix))].sort();
  const pcount = (p) => off.sgroups.filter((g) => g.prefix === p).length;
  const cur = ui.of.group ? off.sgroups.find((g) => g.id === ui.of.group) : null;
  const diff = pendingDiff();
  const nChanged = diff.adds.length + diff.removes.length;
  const allCh = cshow.length && cshow.every(des) ? true : cshow.some(des) ? 'mixed' : false;
  const newCount = off.sgroups.filter((g) => g.isNew).length;
  return `${prepStrip()}
  ${ui.of.firstRun ? `<div class="notice info first"><div class="nt">${icon('info', 18)}<div><b>«${esc(s.name)}» ist hinzugefügt: ${nf(off.channels.length)} Sender in ${nf(off.sgroups.length)} Gruppen.</b>
    <p>Noch ist nichts davon übernommen, und der Server holt weder Logos noch Programmdaten. Hake Gruppen oder einzelne Sender an und wähle «Anwenden».</p></div></div></div>` : ''}
  <div class="ofhead">
    <div class="ofh1"><h2 class="h2">Angebot von «${esc(s.name)}»</h2>
      <p class="sub">${s.kind === 'xtream' ? 'Xtream-Zugang' : 'Senderliste'} · Abgleich ${esc(s.lastSync)}${newCount ? ` · ${pl(newCount, 'neue Gruppe', 'neue Gruppen')} seit dem letzten Abgleich` : ''}</p></div>
    <div class="ofshare">${share(taken, off.channels.length)}<span class="shg">${nf(whole)} von ${nf(off.sgroups.length)} Gruppen ganz übernommen</span></div>
    <div class="ofacts">${btn('Abgleichen', 'syncSource', { data: { id: srcId }, fid: 'of-sync', kind: 'ghost' })}${btn('Quelle bearbeiten', 'editSource', { data: { id: srcId }, fid: 'of-edit', kind: 'ghost' })}</div>
  </div>
  <div class="${cls('applybar', nChanged && 'has')}" role="region" aria-label="Änderungen am Angebot">
    ${nChanged ? `<p><b>${diff.adds.length ? `${nf(diff.adds.length)} übernehmen` : ''}${diff.adds.length && diff.removes.length ? ', ' : ''}${diff.removes.length ? `${nf(diff.removes.length)} entfernen` : ''}</b>
      <span class="muted">${diff.newWhole.length ? ` · ${pl(diff.newWhole.length, 'Gruppe ganz', 'Gruppen ganz')}` : ''} · noch nicht angewendet</span></p>
      <span class="aacts">${btn('Nur Änderungen zeigen', 'of-showpending', { kind: 'ghost', fid: 'of-showp' })}${btn('Verwerfen', 'of-discard', { kind: 'ghost', fid: 'of-discard' })}${btn('Anwenden …', 'of-apply', { kind: 'primary', fid: 'of-apply' })}</span>`
      : '<p class="muted">Angehakt = übernommen. Eine ganz angehakte Gruppe bringt beim Abgleich auch ihre neuen Sender; einzeln angehakte Sender kommen allein.</p>'}
  </div>
  <div class="offer">
    <section class="gpane" aria-labelledby="gp-h">
      <div class="paneh"><h3 id="gp-h">Gruppen der Quelle</h3><span class="muted">${nf(groups.length)} von ${nf(off.sgroups.length)}</span></div>
      <div class="pctl">
        <label class="fld"><span class="sr">Gruppen suchen</span><span class="inpw">${icon('search', 16)}<input class="inp" type="search" placeholder="Gruppen suchen, etwa «alpin»" value="${esc(ui.of.gq)}" data-input="of-gq" data-fid="of-gq"></span></label>
        <div class="seg" role="group" aria-label="Gruppen zeigen">${[['all', 'Alle'], ['mine', 'Übernommene'], ['new', `Neue${newCount ? ` (${newCount})` : ''}`]].map(([v, t]) =>
          `<button type="button" aria-pressed="${ui.of.show === v}" data-act="of-show" data-v="${v}" data-fid="of-show-${v}">${t}</button>`).join('')}</div>
        ${ofSelect('Präfix', 'gprefix', [['', `Alle (${nf(prefixes.length)})`], ...prefixes.map((p) => [p || '-', `${p ? `«${p}»` : 'Ohne Präfix'} · ${pcount(p)} Gruppen`])])}
        <div class="gbulk">${btn(`Alle ${nf(groups.length)} anhaken`, 'of-gall', { kind: 'ghost', data: { on: 1 }, fid: 'of-gall-1', disabled: !groups.length })}${btn(`Alle ${nf(groups.length)} abwählen`, 'of-gall', { kind: 'ghost', data: { on: 0 }, fid: 'of-gall-0', disabled: !groups.length })}</div>
      </div>
      <ul class="glist" data-rove="og" aria-label="Gruppen, Seite ${ui.of.gpage} von ${gpages}">${gshow.map(ofGroupRow).join('') || '<li class="empty">Keine Gruppe passt.</li>'}</ul>
      ${gpages > 1 ? `<nav class="pager mini" aria-label="Seiten der Gruppen"><span class="pinfo">Seite ${ui.of.gpage} von ${gpages}</span><span class="pbtns">
        ${btn('Zurück', 'of-gpage', { data: { to: ui.of.gpage - 1 }, fid: 'of-gp-prev', disabled: ui.of.gpage <= 1, aria: 'Vorherige Seite der Gruppen' })}
        ${btn('Weiter', 'of-gpage', { data: { to: ui.of.gpage + 1 }, fid: 'of-gp-next', disabled: ui.of.gpage >= gpages, aria: 'Nächste Seite der Gruppen' })}</span></nav>` : ''}
    </section>
    <section class="cpane" aria-labelledby="cp-h" data-results="of">
      <div class="paneh"><h3 id="cp-h">${cur ? `Sender in «${esc(cur.name)}»` : 'Alle Sender des Angebots'}</h3>
        ${cur ? btn('Alle Gruppen', 'of-open', { kind: 'ghost', data: { id: '' }, fid: 'of-allgroups' }) : ''}</div>
      <div class="pctl row">
        <label class="fld grow"><span class="sr">Sender im Angebot suchen</span><span class="inpw">${icon('search', 16)}<input class="inp" type="search" placeholder="${cur ? 'In dieser Gruppe suchen' : 'Im ganzen Angebot suchen'}" value="${esc(ui.of.q)}" data-input="of-q" data-fid="of-q" aria-describedby="of-qh"></span>
          <span class="hint" id="of-qh">Mehrere Wörter: alle müssen passen; «-backup» schliesst aus.</span></label>
        ${ofSelect('Qualität', 'quality', [['', 'Alle'], ['4K', '4K / UHD'], ['FHD', 'FHD'], ['HD', 'HD'], ['SD', 'SD'], ['HEVC', 'HEVC'], ['-', 'Ohne Angabe']])}
        ${ofSelect('Ersatzsender', 'backup', [['', 'Alle'], ['no', 'Ohne'], ['yes', 'Nur Ersatz']])}
        ${ofSelect('Logo', 'logo', [['', 'Alle'], ['yes', 'Liefert Logo'], ['no', 'Ohne Logo']])}
        ${ofSelect('Programmkennung', 'epg', [['', 'Alle'], ['yes', 'Vorhanden'], ['no', 'Fehlt']])}
        ${ofSelect('Zeigen', 'mark', [['', 'Alle'], ['on', 'Angehakte'], ['off', 'Nicht angehakte']])}
      </div>
      <div class="rhead"><div class="rcount" aria-live="polite"><strong>${pl(chans.length, 'Sender', 'Sender')}</strong><span> ${cur ? 'in dieser Gruppe' : 'im Angebot'}</span></div>
        ${chans.length ? `<span class="aacts">${btn(`Alle ${nf(chans.length)} anhaken`, 'of-call', { kind: 'ghost', data: { on: 1 }, fid: 'of-call-1' })}${btn(`Alle ${nf(chans.length)} abwählen`, 'of-call', { kind: 'ghost', data: { on: 0 }, fid: 'of-call-0' })}</span>` : ''}</div>
      ${chans.length ? `<div class="tblw ofw"><table class="tbl of" aria-label="Sender im Angebot, Seite ${ui.of.page} von ${pages}">
        <thead><tr><th class="c-sel" scope="col">${checkbox(allCh, 'of-chpage', 'Alle Sender dieser Seite anhaken', { fid: 'of-chpage' })}</th><th scope="col" class="c-name">Name</th><th scope="col" class="c-y">Logo</th><th scope="col" class="c-y">Programm&shy;kennung</th><th scope="col" class="c-st"><span class="sr">Zustand</span></th></tr></thead>
        <tbody data-rove="oc">${cshow.map(ofChannelRow).join('')}</tbody></table></div>
        ${pager('of', ui.of.page, pages, ui.of.size, chans.length)}` : '<div class="empty"><p>Kein Sender passt.</p></div>'}
    </section>
  </div>`;
}

INP['of-gq'] = (v) => { ui.of.gq = v.trim(); ui.of.gpage = 1; render(); };
INP['of-q'] = (v) => { ui.of.q = v.trim(); ui.of.page = 1; render(); };
CHG['of-set'] = (v, el) => { ui.of[el.dataset.key] = v; ui.of.page = 1; ui.of.gpage = 1; render(); };
CHG['of-size'] = (v) => { ui.of.size = Number(v); ui.of.page = 1; render(); };
ACT['of-page'] = (d) => { ui.of.page = Number(d.to); render(); };
ACT['of-gpage'] = (d) => { ui.of.gpage = Number(d.to); render(); };
ACT['of-show'] = (d) => { ui.of.show = d.v; ui.of.gpage = 1; render(); };
ACT['of-showpending'] = () => { ui.of.show = 'pending'; ui.of.mark = ''; ui.of.gpage = 1; ui.of.group = null; render(); say('Gezeigt werden nur Gruppen mit Änderungen.'); };
ACT['of-open'] = (d) => { ui.of.group = d.id || null; ui.of.page = 1; ui.of.q = ''; render(); };
function ofSetChannel(c, on) {
  if (on === c.taken) ui.of.pend.delete(c.id); else ui.of.pend.set(c.id, on);
  if (!on) { const sg = sgroupOf(c); if (desFollow(sg)) setFollow(sg, false); }
}
function setFollow(sg, on) { if (on === sg.follow) ui.of.follow.delete(sg.id); else ui.of.follow.set(sg.id, on); }
function ofSetGroup(sg, on) { for (const c of sg.channels) ofSetChannel(c, on); setFollow(sg, on); }
CHG['of-group'] = (on, el) => {
  const sg = S.offers[ui.of.srcId].sgroups.find((g) => g.id === el.dataset.id);
  ofSetGroup(sg, on);
  render();
  say(on ? `«${sg.name}» ganz angehakt: ${nf(sg.channels.length)} Sender, auch neue beim Abgleich.` : `«${sg.name}» abgewählt.`);
};
CHG['of-ch'] = (on, el) => { ofSetChannel(S.byId.get(Number(el.dataset.id)), on); render(); };
CHG['of-chpage'] = (on) => {
  const cs = ofChannels().slice((ui.of.page - 1) * ui.of.size, ui.of.page * ui.of.size);
  cs.forEach((c) => ofSetChannel(c, on));
  render();
};
ACT['of-call'] = (d) => {
  const on = d.on === '1';
  const cs = ofChannels();
  cs.forEach((c) => ofSetChannel(c, on));
  render();
  say(`${nf(cs.length)} Sender ${on ? 'angehakt' : 'abgewählt'}. Noch nicht angewendet.`);
};
ACT['of-gall'] = (d) => {
  const on = d.on === '1';
  const gs = ofGroups();
  gs.forEach((g) => ofSetGroup(g, on));
  render();
  say(`${nf(gs.length)} Gruppen ${on ? 'ganz angehakt' : 'abgewählt'}. Noch nicht angewendet.`);
};
ACT['of-discard'] = () => { ui.of.pend.clear(); ui.of.follow.clear(); if (ui.of.show === 'pending') ui.of.show = 'all'; ui.fallbackFocus = '[data-fid="of-gq"]'; render(); say('Änderungen verworfen.'); };
ACT['of-apply'] = () => {
  const diff = pendingDiff();
  const groups = new Map();
  for (const sg of diff.newWhole) groups.set(sg.id, existingGroupFor(sg) ? String(existingGroupFor(sg).id) : 'new');
  openDialog('apply', { groups, names: new Map(diff.newWhole.map((sg) => [sg.id, stripPrefix(sg.name)])), single: '', start: String(lastNumber() + 1) });
};
function existingGroupFor(sg) {
  const n = stripPrefix(sg.name).toLowerCase();
  return S.vgroups.find((g) => g.name.toLowerCase() === n || g.name.toLowerCase() === sg.name.toLowerCase());
}

DIALOGS.apply = (p) => {
  const diff = pendingDiff();
  const singles = diff.adds.filter((c) => !desFollow(sgroupOf(c)));
  const wholeAdds = diff.adds.length - singles.length;
  const start = Number(p.start);
  const validStart = Number.isInteger(start) && start >= 1 && start <= 99999;
  const used = takenNumbers();
  let n = start;
  let last = start;
  if (validStart) for (let i = 0; i < diff.adds.length; i += 1) { while (used.has(n)) n += 1; last = n; n += 1; }
  const groupsSorted = [...S.vgroups].sort((a, b) => a.name.localeCompare(b.name, 'de'));
  const gsel = (id, val, name) => `<select class="sel" id="ap-${esc(id)}" data-change="ap-group" data-id="${esc(id)}" data-fid="ap-${esc(id)}">
      <option value="new"${val === 'new' ? ' selected' : ''}>Neue Gruppe «${esc(name)}»</option>
      <option value="none"${val === 'none' ? ' selected' : ''}>Keine Gruppe (nur in «Alle»)</option>
      ${groupsSorted.map((g) => `<option value="${g.id}"${String(g.id) === val ? ' selected' : ''}>${esc(g.name)}</option>`).join('')}</select>`;
  const shownWhole = diff.newWhole.slice(0, 5);
  const removedEmpty = emptyAfterRemoval(diff.removes.map((c) => c.id));
  return {
    title: `Angebot von «${esc(src(ui.of.srcId).name)}» anwenden`,
    wide: true,
    body: `${diff.adds.length ? `<section class="apsec"><h3>${nf(diff.adds.length)} Sender übernehmen</h3>
        ${diff.newWhole.length ? `<p class="muted">${pl(diff.newWhole.length, 'Gruppe kommt', 'Gruppen kommen')} ganz (${nf(wholeAdds)} Sender) und ${diff.newWhole.length === 1 ? 'bringt' : 'bringen'} beim Abgleich auch neue Sender. In welche Gruppe für die Zuschauer?</p>
        <div class="apgrid">${shownWhole.map((sg) => `<label for="ap-${esc(sg.id)}">${esc(sg.name)} <span class="muted">${nf(sg.channels.length)} Sender</span></label>${gsel(sg.id, p.groups.get(sg.id), p.names.get(sg.id))}`).join('')}</div>
        ${diff.newWhole.length > 5 ? `<p class="muted">Die übrigen ${nf(diff.newWhole.length - 5)} Gruppen bekommen je eine neue Gruppe mit ihrem Namen ohne Präfix. Ändern kannst du das danach unter «Gruppen».</p>` : ''}` : ''}
        ${singles.length ? `<div class="fld"><label for="ap-single">${pl(singles.length, 'einzelner Sender', 'einzelne Sender')} in Gruppe</label>
          <select class="sel" id="ap-single" data-change="ap-single" data-fid="ap-single"><option value="">Keine Gruppe (nur in «Alle»)</option>
          ${groupsSorted.map((g) => `<option value="${g.id}"${String(g.id) === p.single ? ' selected' : ''}>${esc(g.name)}</option>`).join('')}</select>
          <span class="hint">Einzeln übernommene Sender kommen allein; neue Sender ihrer Gruppe kommen nicht nach.</span></div>` : ''}
        <div class="fld"><label for="ap-start">Nummern ab</label><input id="ap-start" class="inp num" inputmode="numeric" value="${esc(p.start)}" data-input="ap-start" data-delay="250" data-fid="ap-start"${validStart ? '' : ' aria-invalid="true"'}>
          <span class="${validStart ? 'hint' : 'hint err'}">${validStart ? `Die neuen Sender bekommen ${nf(start)} bis ${nf(last)}; vergebene Nummern werden übersprungen.` : 'Eine ganze Zahl von 1 bis 99999.'}</span></div>
        <p class="note">${icon('info', 16)}<span>Danach holt der Server Logos und Programmdaten nur für diese ${nf(diff.adds.length)} Sender. Wie weit er ist, steht oben unter «Unterwegs».</span></p></section>` : ''}
      ${diff.removes.length ? `<section class="apsec"><h3>${nf(diff.removes.length)} Sender entfernen</h3>
        <ul class="facts"><li>Sie verschwinden bei den Zuschauern sofort und bleiben im Angebot.</li>
        ${removedEmpty.length ? `<li>${pl(removedEmpty.length, 'Gruppe wird', 'Gruppen werden')} leer und ${removedEmpty.length === 1 ? 'fällt' : 'fallen'} weg${removedEmpty.length <= 3 ? `: ${removedEmpty.map((g) => `«${esc(g.name)}»`).join(', ')}` : ''}. Eigene Gruppen bleiben.</li>` : ''}
        <li>Eigene Namen und bestätigte Programmdaten bleiben gespeichert, falls du sie wieder übernimmst.</li></ul></section>` : ''}`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${btn('Anwenden', 'applyDo', { kind: diff.removes.length > diff.adds.length ? 'danger' : 'primary', fid: 'dlg-ok', disabled: diff.adds.length > 0 && !validStart })}`,
  };
};
CHG['ap-group'] = (v, el) => { dlgState.props.groups.set(el.dataset.id, v); drawDialog(); };
CHG['ap-single'] = (v) => { dlgState.props.single = v; drawDialog(); };
INP['ap-start'] = (v) => { dlgState.props.start = v; drawDialog(); };
ACT.applyDo = () => {
  const p = dlgState.props;
  closeDialog();
  const r = applyOffer(ui.of.srcId, { groups: p.groups, names: p.names, single: p.single, start: Number(p.start) });
  ui.of.pend.clear(); ui.of.follow.clear(); ui.of.firstRun = false;
  if (ui.of.show === 'pending') ui.of.show = 'all';
  src(ui.of.srcId).fresh = false;
  bump(); render();
  toast(`${r.added ? `${pl(r.added, 'Sender', 'Sender')} übernommen` : ''}${r.added && r.removed ? ', ' : ''}${r.removed ? `${pl(r.removed, 'Sender', 'Sender')} entfernt` : ''}.${r.added ? ' Logos und Programmdaten sind unterwegs.' : ''}`, 'ok');
};

/* Takes and gives back what the offer marks; returns the counts. */
function applyOffer(srcId, { groups = new Map(), names = new Map(), single = '', start = lastNumber() + 1 } = {}) {
  const off = S.offers[srcId];
  const adds = [];
  const removes = [];
  for (const [id, v] of ui.of.pend) {
    const c = S.byId.get(id);
    if (v && !c.taken) adds.push(c);
    if (!v && c.taken) removes.push(c);
  }
  for (const c of removes) untakeChannel(c);
  for (const sg of off.sgroups) if (ui.of.follow.has(sg.id)) sg.follow = ui.of.follow.get(sg.id);
  const target = new Map();
  for (const sg of off.sgroups) {
    if (!sg.follow || !adds.some((c) => c.sg === sg.id)) continue;
    const choice = groups.get(sg.id) ?? 'new';
    if (choice === 'none') continue;
    if (choice === 'new') {
      const g = { id: S.nextGroupId++, name: names.get(sg.id) ?? stripPrefix(sg.name), origin: srcId, hidden: false };
      S.vgroups.push(g);
      target.set(sg.id, g.id);
    } else target.set(sg.id, Number(choice));
  }
  const used = takenNumbers();
  let n = start;
  adds.sort((a, b) => a.sg.localeCompare(b.sg) || a.id - b.id);
  for (const c of adds) {
    while (used.has(n)) n += 1;
    takeChannel(c, { number: n, groupId: target.get(c.sg) ?? (single ? Number(single) : null) });
    used.add(n);
    n += 1;
  }
  dropEmptySourceGroups();
  endLegacyPrep();
  off.sgroups.forEach((g) => { if (g.channels.some((c) => c.taken)) g.isNew = false; });
  const s = src(srcId);
  s.newGroups = off.sgroups.filter((g) => g.isNew).length;
  if (adds.length) startPrep(adds.map((c) => c.id), srcId === 'nord' ? 'pn' : srcId === 'sued' ? 'pd' : 'pk');
  return { added: adds.length, removed: removes.length };
}

/* ---------- the form of a source (one form for adding and changing) ---------- */
ACT.addSource = () => openDialog('source', { mode: 'add', xt: true, name: 'Anbieter Süd', server: 'http://anbieter-sued.example:8080', user: 'familie', pass: 'geheim', checked: false, checking: false, pick: new Set(), gq: '' });
ACT.editSource = (d) => {
  const s = src(d.id);
  openDialog('source', { mode: 'edit', id: s.id, xt: s.kind === 'xtream', name: s.name, server: s.kind === 'xtream' ? `http://${s.id === 'nord' ? 'anbieter-nord' : 'anbieter-sued'}.example:8080` : '', user: s.user ?? '', pass: '', checked: true });
};

DIALOGS.source = (p) => {
  const edit = p.mode === 'edit';
  const s = edit ? src(p.id) : null;
  const off = edit ? S.offers[p.id] : null;
  const variantB = S.variant === 'B' && !edit;
  const result = p.checking ? '<p class="result">Wird geprüft …</p>'
    : p.checked && !edit ? `<div class="notice ok"><div class="nt">${icon('check', 18)}<div><b>Xtream-Zugang erkannt: 9’806 Sender in 263 Gruppen.</b>
        <p>${variantB ? 'Wähle unten, was du davon brauchst. Was du nicht wählst, bleibt im Angebot und kommt nicht herein.' : 'Nach dem Hinzufügen wählst du im Angebot, was du davon brauchst. Bis dahin kommt nichts herein.'}</p></div></div></div>` : '';
  let pickSec = '';
  if (variantB && p.checked) {
    const sued = SUED_PREVIEW();
    const q = p.gq.toLowerCase();
    const list = sued.filter((g) => !q || g.name.toLowerCase().includes(q));
    const chosen = list.filter((g) => p.pick.has(g.name));
    const rest = list.filter((g) => !p.pick.has(g.name)).slice(0, 12);
    const nCh = sued.filter((g) => p.pick.has(g.name)).reduce((a, g) => a + g.n, 0);
    pickSec = `<section class="apsec pick"><h3>Was brauchst du davon? <span class="mockvar">Variante B</span></h3>
      <label class="fld"><span class="sr">Gruppen suchen</span><span class="inpw">${icon('search', 16)}<input class="inp" type="search" placeholder="Gruppen suchen, etwa «alpin»" value="${esc(p.gq)}" data-input="src-gq" data-delay="0" data-fid="src-gq"></span></label>
      <ul class="flist tall">${[...chosen, ...rest].map((g) => `<li>${checkbox(p.pick.has(g.name), 'src-pick', g.name, { fid: `sp-${g.name}`, data: { name: g.name }, visibleLabel: esc(g.name), count: nf(g.n) })}</li>`).join('') || '<li class="muted">Keine Gruppe passt.</li>'}</ul>
      <p class="muted">${list.length > chosen.length + rest.length ? `${nf(list.length - chosen.length - rest.length)} weitere; such genauer. ` : ''}Ganze Gruppen, je mit einer Zuschauergruppe gleichen Namens. Einzelne Sender wählst du danach im Angebot.</p>
      <p><b>${p.pick.size ? `${pl(p.pick.size, 'Gruppe', 'Gruppen')}, ${pl(nCh, 'Sender', 'Sender')}` : 'Noch nichts gewählt'}</b></p></section>`;
  }
  return {
    title: edit ? `«${esc(s.name)}» bearbeiten` : 'Quelle hinzufügen',
    wide: variantB && p.checked,
    body: `<div class="srcform${variantB && p.checked ? ' two' : ''}"><div class="srcmain">
      <div class="fld"><label for="sf-name">Name</label><input id="sf-name" class="inp" value="${esc(p.name)}" data-input="src-text" data-key="name" data-delay="0" data-fid="sf-name"><span class="hint">So heisst die Quelle in der Verwaltung.</span></div>
      ${p.xt ? `<fieldset class="fld"><legend>Xtream-Zugang</legend>
        <div class="fld"><label for="sf-srv">Server</label><input id="sf-srv" class="inp" value="${esc(p.server)}" data-input="src-text" data-key="server" data-delay="0" data-fid="sf-srv"><span class="hint">Die Adresse des Anbieters mit http oder https.</span></div>
        <div class="fld"><label for="sf-user">Benutzer</label><input id="sf-user" class="inp" value="${esc(p.user)}" data-input="src-text" data-key="user" data-delay="0" data-fid="sf-user"></div>
        <div class="fld"><label for="sf-pass">Passwort</label><input id="sf-pass" class="inp" type="password" value="${esc(p.pass)}" data-input="src-text" data-key="pass" data-delay="0" data-fid="sf-pass" autocomplete="off"><span class="hint">${edit ? 'Leer lassen, um das gespeicherte Passwort zu behalten. Es wird nie angezeigt.' : 'Wird verschlüsselt gespeichert und nie mehr angezeigt. Im Mockup vorausgefüllt.'}</span></div>
      </fieldset>` : `<div class="fld"><label for="sf-adr">Adresse oder Datei</label><input id="sf-adr" class="inp" placeholder="${edit ? 'Leer lassen, um die gespeicherte Adresse zu behalten' : ''}" data-fid="sf-adr"></div>`}
      ${!edit && !p.checked ? btn(p.checking ? 'Wird geprüft …' : 'Anmeldung prüfen', 'srcCheck', { kind: 'secondary', fid: 'sf-check', disabled: p.checking }) : ''}
      ${result}
      ${edit && off && s.kind !== 'stream' ? `<div class="srow"><div><b>Angebot</b><span class="sub">${nf(off.channels.filter((c) => c.taken).length)} von ${nf(off.channels.length)} Sendern übernommen, ${nf(off.sgroups.filter((g) => g.follow).length)} Gruppen ganz. Ersetzt «Gruppen, die hereinkommen».</span></div>${btn('Angebot öffnen', 'srcToOffer', { fid: 'sf-offer' })}</div>` : ''}
      ${band('sf-slots', 'Empfangsplätze', `${edit ? s.slots : 1} ${edit && s.slots !== 1 ? 'Plätze' : 'Platz'}`, `<div class="fld"><label for="sf-sl">Plätze</label><input id="sf-sl" class="inp num" value="${edit ? s.slots : ''}" data-fid="sf-sl"><span class="hint">So viele Verbindungen erlaubt der Anbieter gleichzeitig. Leer: die Vorgabe der Art, meist 1.</span></div>`, { level: 'h3' })}
      ${band('sf-home', 'Heimnetz und Kennung', 'auch ausser Haus', '<p class="muted">Unverändert wie heute: «Nur im Heimnetz», Kennung (User-Agent).</p>', { level: 'h3' })}
      </div>${pickSec}</div>`,
    actions: `${btn('Abbrechen', 'closeDialog', { fid: 'dlg-cancel' })}${edit ? btn('Speichern', 'srcSave', { kind: 'primary', fid: 'dlg-ok' })
      : btn(variantB ? (p.pick?.size ? `Hinzufügen und ${pl(p.pick.size, 'Gruppe', 'Gruppen')} übernehmen` : 'Hinzufügen') : 'Hinzufügen und Sender wählen', 'srcAdd', { kind: 'primary', fid: 'dlg-ok', disabled: !p.checked })}`,
  };
};
let suedPreview = null;
function SUED_PREVIEW() {
  if (!suedPreview) {
    const tmp = buildOffer({ id: 'tmp' }, SPECS.sued);
    suedPreview = tmp.sgroups.map((g) => ({ name: g.name, n: g.channels.length }));
  }
  return suedPreview;
}
INP['src-text'] = (v, el) => { dlgState.props[el.dataset.key] = v; };
INP['src-gq'] = (v) => { dlgState.props.gq = v; drawDialog(); };
CHG['src-pick'] = (on, el) => { const s = dlgState.props.pick; if (on) s.add(el.dataset.name); else s.delete(el.dataset.name); drawDialog(); };
ACT.srcCheck = () => {
  dlgState.props.checking = true; drawDialog();
  setTimeout(() => { if (!dlgState) return; dlgState.props.checking = false; dlgState.props.checked = true; drawDialog(); dlg.querySelector('[data-fid="dlg-ok"]')?.focus(); }, 900);
};
ACT.srcSave = () => { closeDialog(); toast('Quelle gespeichert.', 'ok'); };
ACT.srcToOffer = () => { const id = dlgState.props.id; closeDialog(); ACT.goOffer({ id }); };
ACT.srcAdd = () => {
  const p = dlgState.props;
  if (S.sources.some((s) => s.id === 'sued')) { closeDialog(); toast('«Anbieter Süd» gibt es im Mockup schon. «Mockup zurücksetzen» oben stellt den Anfang wieder her.', 'bad'); return; }
  closeDialog();
  const s = addSued(S);
  s.name = p.name.trim() || 'Anbieter Süd';
  bump();
  if (S.variant === 'B') {
    ui.of = ofFresh('sued');
    const off = S.offers.sued;
    const groups = new Map();
    const names = new Map();
    for (const sg of off.sgroups) if (p.pick.has(sg.name)) { ofSetGroup(sg, true); groups.set(sg.id, 'new'); names.set(sg.id, stripPrefix(sg.name)); }
    const r = applyOffer('sued', { groups, names, start: lastNumber() + 1 });
    ui.of.pend.clear(); ui.of.follow.clear();
    s.fresh = false;
    bump();
    go('#/quellen');
    toast(`«${esc(s.name)}» ist hinzugefügt${r.added ? `: ${pl(r.added, 'Sender', 'Sender')} übernommen. Logos und Programmdaten sind unterwegs` : '. Nichts ist übernommen; das Angebot findest du bei der Quelle'}.`, 'ok');
  } else {
    ui.of = ofFresh('sued');
    ui.of.firstRun = true;
    go('#/angebot/sued');
    toast(`«${esc(s.name)}» ist hinzugefügt.`, 'ok');
  }
};
