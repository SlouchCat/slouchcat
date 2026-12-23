/* All screens. Each function returns HTML; app.js wires the actions. */
'use strict';
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const ICONS = {
  close: '<path d="M6 6l12 12M18 6L6 18"/>', chev: '<path d="M9 6l6 6-6 6"/>', up: '<path d="M6 15l6-6 6 6"/>', down: '<path d="M6 9l6 6 6-6"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="M16 16l4.5 4.5"/>', plus: '<path d="M12 5v14M5 12h14"/>', check: '<path d="M5 12.5l4.5 4.5L19 7.5"/>',
  tv: '<rect x="3" y="5" width="18" height="12" rx="2"/><path d="M8 21h8"/>', info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5h.01"/>',
  warn: '<path d="M12 3l9.5 17h-19L12 3z"/><path d="M12 10v4.5M12 17.5h.01"/>', pen: '<path d="M4 20l1-4L16 5l3 3L8 19z"/>', trash: '<path d="M5 7h14M10 7V4h4v3M7 7l1 13h8l1-13"/>',
  grip: '<path d="M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01"/>', arrow: '<path d="M5 12h14M13 6l6 6-6 6"/>', menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  net: '<rect x="9" y="3" width="6" height="5" rx="1"/><rect x="3" y="16" width="6" height="5" rx="1"/><rect x="15" y="16" width="6" height="5" rx="1"/><path d="M12 8v4M6 16v-4h12v4"/>',
  file: '<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4"/>',
};
const icon = (n, s = 18) => `<svg class="ic" width="${s}" height="${s}" viewBox="0 0 24 24" aria-hidden="true" fill="none">${ICONS[n]}</svg>`;
const da = (o) => Object.entries(o).map(([k, v]) => ` data-${k}="${esc(v)}"`).join('');
function btn(label, act, { kind = '', data = {}, ic = '', after = '', aria = '', off = false, sm = false } = {}) {
  const fid = `${act}-${Object.values(data).join('-')}`;
  return `<button type="button" class="btn ${kind}${sm ? ' sm' : ''}${label ? '' : ' icon'}" data-act="${act}" data-fid="${esc(fid)}"${da(data)}${aria ? ` aria-label="${esc(aria)}"` : ''}${off ? ' disabled' : ''}>${ic ? icon(ic, 16) : ''}${label ? `<span>${label}</span>` : ''}${after ? icon(after, 16) : ''}</button>`;
}
const plate = (src, name, size = '') => `<span class="plate ${size}${window.DARK?.has(src) ? ' dk' : ''}">${src ? `<img src="${src}" alt="" loading="lazy" decoding="async" draggable="false">` : `<span class="ini">${esc(name)}</span>`}</span>`;
const logo = (c, size) => plate(c.logo, c.n, size);
const elogo = (e, size) => plate(EPG[e].l ? `img/logo/${EPG[e].l}` : '', EPG[e].n, size);
const strip = (ids, n = 5) => `<span class="strip" aria-hidden="true">${ids.slice(0, n).map((id) => logo(C(id), 'xs')).join('')}${ids.length > n ? `<span class="smore">+${nf(ids.length - n)}</span>` : ''}</span>`;
const fold = (id, title, meta, body) => `<section class="band${S.open[id] ? ' is-open' : ''}"><h3 class="bandh"><button type="button" class="bandt" aria-expanded="${!!S.open[id]}" data-act="fold" data-id="${id}" data-fid="fold-${id}"><span class="chev">${icon('chev', 16)}</span><span class="bt">${title}</span><span class="bm">${meta}</span></button></h3>${S.open[id] ? `<div class="bandb">${body}</div>` : ''}</section>`;
const note = (tone, text, acts = '') => `<div class="notice ${tone}"><div class="nt">${icon(tone === 'warn' ? 'warn' : tone === 'ok' ? 'check' : 'info')}<div>${text}</div></div>${acts ? `<div class="aacts">${acts}</div>` : ''}</div>`;
const nowLine = (e) => { const p = e && EPG[e]; return p?.now ? `<span class="nowl"><b>${p.now[0]}</b> ${esc(p.now[2])}</span>` : '<span class="nowl muted">Gerade keine Sendung gemeldet</span>'; };

/* ---------- frame of the assistant ---------- */
const STEPS = ['Quelle', 'Kanallisten', 'Programm', 'Netzwerk', 'Fertig'];
const skipNet = () => S.kind === 'xt';
function stepper() {
  return `<nav class="steps" aria-label="Schritte"><ol>${STEPS.map((t, i) => {
    const n = i + 1; const skip = n === 4 && skipNet(); const can = !skip && !S.run && (n < 3 || chosen().length > 0) && (n <= S.reached || (S.saved && n < 5)) && n !== S.step;
    const state = n === S.step ? 'now' : skip ? 'skip' : n < S.reached || (S.saved && !S.pendingNet && n < 5) ? 'done' : 'todo';
    const sub = skip ? 'nicht nötig' : [S.kind && S.name, S.lists.length && `${pl(S.lists.length, 'Liste', 'Listen')}, ${kan(chosen().length)}`, S.epgState === 'done' && (S.epgSrc === 'none' ? 'ohne Programm' : 'zugeordnet'), '', ''][i] || '';
    return `<li class="st ${state}"><button type="button" data-act="goto" data-n="${n}" data-fid="goto-${n}"${can ? '' : ' disabled'}${n === S.step ? ' aria-current="step"' : ''}><span class="sn">${state === 'done' ? icon('check', 14) : n}</span><span class="stx"><b>${t}</b><small>${esc(sub)}</small></span></button></li>`;
  }).join('')}</ol></nav>`;
}
function wizard(title, lead, body, foot) {
  return `<div class="page wiz"><header class="whead"><div><h1 id="page-title" tabindex="-1">${S.saved && !S.run && !S.pendingNet && S.step < 5 ? `${esc(S.name)} ändern` : 'Kanäle hinzufügen'}</h1></div>${S.run && !S.run.done ? '' : S.step < 5 ? btn(S.saved ? 'Abbrechen' : 'Später weitermachen', 'later', { kind: 'ghost' }) : ''}</header>
    ${stepper()}
    <section class="wbody" aria-labelledby="st-title"><div class="wtitle"><h2 id="st-title">${title}</h2><p class="lead">${lead}</p></div>${body}</section>
    ${foot ? `<footer class="wfoot">${foot}</footer>` : ''}</div>`;
}
const foot = (info, next, { back = true } = {}) => `<div class="finfo" >${info}</div><div class="aacts">${back && S.step > 1 ? btn('Zurück', 'back') : ''}${next}</div>`;

/* ---------- 1 · source ---------- */
function step1() {
  const p = S.probe;
  let res = '';
  if (p === 'checking') res = `<div class="found wait"><span class="spin"></span><p>Slouchcat schaut sich die Quelle an …</p></div>`;
  if (p === 'web') res = note('warn', '<p><b>Hier liegen keine Kanäle.</b> Die Adresse zeigt eine Webseite. Kopiere beim Anbieter den Link zur Senderliste, er endet oft auf <code>.m3u</code>.</p>');
  if (p === 'bad') res = note('warn', '<p><b>Das ist noch keine gültige Adresse.</b> Sie beginnt mit http://, https://, udp:// oder rtp://.</p>');
  if (p === 'login') {
    res = `<form class="found" data-form="login"><div class="fh"><span class="kind">Unicast</span><h3>Zugang mit Benutzer und Passwort (Xtream)</h3></div>
      <p class="lead">Melde dich mit den Angaben an, die du vom Anbieter bekommen hast.</p>
      <div class="two"><div class="fld"><label for="u">Benutzer</label><input id="u" class="inp" data-in="user" data-fid="u" autocomplete="off" value="${esc(S.user)}"></div><div class="fld"><label for="pw">Passwort</label><input id="pw" type="password" class="inp" data-in="pass" data-fid="pw" autocomplete="off" value="${esc(S.pass)}"></div></div>
      <div>${btn('Anmelden', 'login', { kind: 'primary', off: !S.user || !S.pass })}</div></form>`;
  }
  if (p === 'other') res = note('warn', `<p><b>Das ist eine andere Quelle.</b> Deine Kanallisten gehören zu «${esc(S.name)}» und bleiben unverändert. Füge diese Quelle zusätzlich hinzu.</p>`, btn('Als neue Quelle hinzufügen', 'asNew', { kind: 'primary' }));
  if (p === 'ok') {
    const mc = S.kind === 'mc';
    const show = mc ? MC : fitting('Deutsch').filter((c) => c.logo);
    const groups = mc ? new Set(MC.map((c) => c.g)).size : window.XTREAM.g.length;
    res = `<div class="found ok"><div class="fh"><span class="kind">${icon('check', 14)}${mc ? 'Multicast' : 'Unicast'}</span><h3>${mc ? 'Senderliste' : 'Xtream-Zugang'} mit ${nf(mc ? MC.length : window.XTREAM.raw)} Kanälen</h3></div>
      <p class="lead">${mc ? 'Die Kanäle kommen direkt über das Netz deines Internetanbieters. Das braucht den Multicast-Begleiter. Slouchcat richtet ihn in Schritt 4 für dich ein.' : `Die Kanäle kommen über normale Internetadressen, sortiert in ${nf(groups)} Gruppen. Gleiche Kanäle in mehreren Qualitäten fasst Slouchcat zusammen, übrig bleiben ${nf(XT.length)}. Am Netzwerk musst du nichts einstellen.`}</p>
      <div class="wall" aria-hidden="true">${show.slice(0, 24).map((c) => logo(c, 'sm')).join('')}</div></div>
      <div class="fld narrow"><label for="nm">Name der Quelle</label><input id="nm" class="inp" data-in="name" data-fid="nm" value="${esc(S.name)}"><span class="hint">Nur für dich, damit du sie wiedererkennst.</span></div>
      ${fold('more', 'Weitere Einstellungen', `${mc ? 'nur im Heimnetz' : 'auch ausser Haus'} · ${mc ? 'keine Platzgrenze' : '3 gleichzeitige Kanäle'}`, `<div class="two"><div class="fld"><label for="home">Wo darf geschaut werden?</label><select id="home" class="sel"><option${mc ? ' selected' : ''}>Nur im Heimnetz</option><option${mc ? '' : ' selected'}>Auch ausser Haus</option></select></div><div class="fld"><label for="slots">Gleichzeitige Kanäle</label><input id="slots" class="inp" value="${mc ? '' : '3'}" placeholder="Keine Grenze"><span class="hint">${mc ? 'Multicast kennt keine Grenze beim Anbieter.' : 'So viele erlaubt der Anbieter laut Zugang.'}</span></div></div>`)}`;
  }
  return wizard('Woher kommen deine Kanäle?', 'Füge den Link deines Anbieters ein. Slouchcat erkennt selbst, was dahinter steckt.', `
    <div class="fld"><label for="ad">Link zur Quelle</label><div class="adr"><input id="ad" class="inp big" data-in="addr" data-fid="ad" spellcheck="false" autocomplete="off" placeholder="https://… oder udp://…" value="${esc(S.addr)}">${btn('Datei wählen …', 'file', { ic: 'file' })}</div>
    <span class="tries"><span class="mk">Mockup</span> Zum Ausprobieren: <button type="button" class="lnk" data-act="sample" data-k="mc" data-fid="s-mc">init7 (Multicast)</button><button type="button" class="lnk" data-act="sample" data-k="xt" data-fid="s-xt">grosser Xtream-Zugang (Unicast)</button><button type="button" class="lnk" data-act="sample" data-k="web" data-fid="s-web">falscher Link</button></span></div>
    <div class="resw" aria-live="polite">${res}</div>`,
  foot('', btn(S.saved ? 'Speichern' : 'Weiter: Kanallisten', S.saved ? 'quickSave' : 'next', { kind: 'primary', after: S.saved ? '' : 'arrow', off: S.probe !== 'ok' || !S.name.trim() }), {}));
}

/* ---------- 2 · lists and channels ---------- */
function hits() {
  const l = active(); const q = S.q.trim().toLowerCase(); let r;
  if (S.only === 'fit' && l && !q) r = fitting(l.name); else r = pool();
  if (S.group) r = pool().filter((c) => c.g === S.group);
  if (q) { const w = wordsOf(q); r = r.filter((c) => has(`${c.n} ${c.g}`.toLowerCase(), w)); }
  return r;
}
const suggestions = () => THEMES.filter((t) => !S.lists.some((l) => themeOf(l.name) === t) && fitting(t.key).length);
function listCol() {
  return `<aside class="lcol" aria-label="Deine Kanallisten"><h3>Deine Kanallisten</h3><ul class="llist">${S.lists.map((l) => `<li><button type="button" class="lit" aria-pressed="${l.id === S.active}" data-act="pickList" data-id="${l.id}" data-drop="${l.id}" data-fid="pl-${l.id}"><span class="lt"><b>${esc(l.name)}</b><span>${kan(l.ch.length)}</span></span>${l.ch.length ? strip(l.ch, 4) : '<span class="hint">Noch leer</span>'}</button></li>`).join('')}</ul>
    ${newListForm()}
    <div class="sgg"><span class="hint">Vorschläge</span>${suggestions().slice(0, 6).map((t) => btn(t.key, 'newFrom', { sm: true, ic: 'plus', data: { k: t.key }, aria: `Kanalliste ${t.key} erstellen` })).join('')}</div></aside>`;
}
const newListForm = () => (S.naming ? `<form class="nform" data-form="newList"><label class="sr" for="nl">Name der neuen Kanalliste</label><input id="nl" class="inp" data-fid="nl" placeholder="z. B. Sport" autocomplete="off">${btn('Erstellen', 'submitList', { kind: 'primary' })}${btn('', 'cancelForm', { kind: 'ghost', ic: 'close', aria: 'Abbrechen' })}</form>` : btn('Neue Kanalliste', 'nameList', { ic: 'plus' }));
function tile(c, l) {
  const on = l.ch.includes(c.id); const other = S.lists.filter((x) => x !== l && x.ch.includes(c.id)).map((x) => x.name);
  return `<button type="button" class="tile" draggable="true" aria-pressed="${on}" data-act="toggle" data-id="${c.id}" data-fid="t-${c.id}" data-drag="${c.id}">${logo(c, 'lg')}<span class="tn" title="${esc(c.n)}">${esc(c.n)}</span><span class="tm">${other.length ? `auch in ${esc(other.join(', '))}` : S.kind === 'xt' ? (c.v.length > 1 ? `${c.v.length} Qualitäten, beste: ${c.v[0]}` : esc(c.v[0])) : esc(c.g)}</span><span class="tick">${icon(on ? 'check' : 'plus', 14)}</span></button>`;
}
function addView(l) {
  const r = hits(); const inn = r.filter((c) => l.ch.includes(c.id)).length; const fit = fitting(l.name).length;
  const q = S.q.trim().toLowerCase();
  const groups = S.kind === 'xt' ? (q ? window.XTREAM.g.filter(([g]) => has(g.toLowerCase(), wordsOf(q))).slice(0, 8).map(([g, x]) => [g, x.length]) : [])
    : [...MC.reduce((m, c) => m.set(c.g, (m.get(c.g) ?? 0) + 1), new Map())].filter(([, n]) => n > 1).sort((a, b) => b[1] - a[1]);
  const chip = (label, on, act, data) => `<button type="button" class="fc" aria-pressed="${on}" data-act="${act}"${da(data)} data-fid="${act}-${esc(Object.values(data).join())}">${label}</button>`;
  return `<div class="tools"><div class="inpw">${icon('search', 16)}<label class="sr" for="q">Kanal suchen</label><input id="q" class="inp" data-in="q" data-fid="q" placeholder="${S.kind === 'xt' ? 'Kanal oder Gruppe suchen, z. B. germany sport' : 'Kanal suchen'}" value="${esc(S.q)}" autocomplete="off"></div>
      <div class="fcs" role="group" aria-label="Welche Kanäle zeigen">${fit ? chip(`Passend zu «${esc(l.name)}» <i>${nf(fit)}</i>`, S.only === 'fit' && !S.group && !q, 'only', { v: 'fit' }) : ''}${chip(`Alle <i>${nf(pool().length)}</i>`, S.only === 'all' && !S.group, 'only', { v: 'all' })}${groups.map(([g, n]) => chip(`${esc(g)} <i>${nf(n)}</i>`, S.group === g, 'group', { v: g })).join('')}${S.group && !groups.some(([g]) => g === S.group) ? chip(esc(S.group), true, 'group', { v: S.group }) : ''}</div>${S.kind === 'xt' ? `<select class="sel" aria-label="Gruppe des Anbieters" data-ch="group" data-fid="gsel"><option value="">Nach Gruppe des Anbieters blättern …</option>${window.XTREAM.g.map(([g, x]) => `<option value="${esc(g)}"${S.group === g ? ' selected' : ''}>${esc(g)} (${nf(x.length)})</option>`).join('')}</select>` : ''}</div>
    <div class="bulkl"><p><b>${kan(r.length)}</b>${inn ? `, davon ${nf(inn)} in «${esc(l.name)}»` : ''}</p>${r.length > 1 && r.length <= 2000 ? (inn < r.length ? btn(`${inn ? `Übrige ${nf(r.length - inn)}` : `Alle ${nf(r.length)}`} hinzufügen`, 'allIn', { ic: 'plus' }) : btn(`Alle ${nf(r.length)} herausnehmen`, 'allOut')) : r.length > 2000 ? '<span class="hint">Such nach einem Kanal oder einer Gruppe, um einzugrenzen.</span>' : ''}</div>
    ${r.length ? `<div class="tiles" data-grid>${r.slice(0, S.shown).map((c) => tile(c, l)).join('')}</div>` : `<p class="empty">Kein Kanal passt zu «${esc(S.q)}».</p>`}
    ${r.length > S.shown ? `<div class="morew">${btn(`Mehr zeigen (${nf(r.length - S.shown)} weitere)`, 'more')}</div>` : ''}`;
}
function orderView(l) {
  if (!l.ch.length) return '<p class="empty">Diese Liste ist noch leer. Wechsle zu «Kanäle hinzufügen».</p>';
  return `<div class="bulkl"><p>In dieser Reihenfolge erscheinen die Kanäle auf dem Fernseher. Zieh sie an den richtigen Platz oder tippe die Platznummer ein.</p>${btn('Nach Name sortieren', 'sortName', { sm: true })}</div>
    <ol class="ord">${l.ch.map((id, i) => `<li draggable="true" data-ord="${i}"><span class="grip">${icon('grip', 16)}</span><input class="inp pos" inputmode="numeric" value="${i + 1}" data-pos="${i}" data-fid="pos-${id}" aria-label="Platz von ${esc(C(id).n)}">${logo(C(id), 'sm')}<b class="clip">${esc(C(id).n)}</b><span class="oa">${btn('', 'move', { kind: 'ghost', ic: 'up', data: { id, d: -1 }, aria: `${C(id).n} nach oben`, off: i === 0 })}${btn('', 'move', { kind: 'ghost', ic: 'down', data: { id, d: 1 }, aria: `${C(id).n} nach unten`, off: i === l.ch.length - 1 })}${btn('', 'takeOut', { kind: 'ghost', ic: 'close', data: { id }, aria: `${C(id).n} aus der Liste nehmen` })}</span></li>`).join('')}</ol>`;
}
function step2() {
  const l = active(); let body;
  if (!S.lists.length) {
    body = `<div class="starts">${suggestions().slice(0, 6).map((t) => { const f = fitting(t.key); const w = f.filter((c) => c.logo); return `<button type="button" class="start" data-act="newFrom" data-k="${t.key}" data-fid="nf-${t.key}"><span class="sth"><b>${t.key}</b>${icon('plus', 18)}</span><span class="stl">${w.slice(0, 6).map((c) => logo(c, 'sm')).join('')}</span><span class="hint">${pl(f.length, 'passender Kanal', 'passende Kanäle')}</span></button>`; }).join('')}</div>
      <div class="ownl"><h3>Oder mit eigenem Namen</h3>${newListForm()}</div>`;
  } else {
    body = `<div class="lwork">${listCol()}<div class="lmain" aria-label="Kanäle von ${esc(l.name)}">
      <div class="lhd">${S.renaming ? `<form class="nform" data-form="rename"><label class="sr" for="rn">Neuer Name</label><input id="rn" class="inp" data-fid="rn" value="${esc(l.name)}">${btn('Umbenennen', 'submitRename', { kind: 'primary' })}${btn('', 'cancelForm', { kind: 'ghost', ic: 'close', aria: 'Abbrechen' })}</form>` : `<h3>${esc(l.name)}</h3>${btn('', 'rename', { kind: 'ghost', ic: 'pen', aria: `${l.name} umbenennen` })}${btn('', 'delList', { kind: 'ghost', ic: 'trash', aria: `${l.name} löschen` })}`}
        <span class="seg" role="group" aria-label="Ansicht"><button type="button" aria-pressed="${S.view === 'add'}" data-act="view" data-v="add" data-fid="v-add">Kanäle hinzufügen</button><button type="button" aria-pressed="${S.view === 'order'}" data-act="view" data-v="order" data-fid="v-order">In der Liste (${nf(l.ch.length)})</button></span></div>
      ${S.view === 'add' ? addView(l) : orderView(l)}</div></div>`;
  }
  const n = chosen().length; const empty = S.lists.filter((x) => !x.ch.length).length;
  return wizard(S.lists.length ? 'Fülle deine Kanallisten' : 'Welche Kanallisten möchtest du?', S.lists.length ? 'Klick auf ein Logo legt den Kanal in die gewählte Liste, nochmals klicken nimmt ihn heraus. Ein Kanal darf in mehreren Listen sein.' : 'Eine Kanalliste ist das, was du später am Fernseher durchzappst. Nimm einen Vorschlag oder gib einen eigenen Namen ein.', body,
    foot(n ? `<b>${pl(S.lists.length, 'Liste', 'Listen')} mit ${kanD(n)}</b><span class="hint">${empty ? `${pl(empty, 'Liste ist', 'Listen sind')} noch leer und am Fernseher unsichtbar` : 'Kanäle ohne Liste kommen nicht in dein Fernsehen'}</span>` : '<span class="hint">Leg mindestens einen Kanal in eine Liste.</span>',
      btn(S.saved ? 'Änderungen speichern' : 'Weiter: Programm', S.saved ? 'quickSave' : 'next', { kind: 'primary', after: S.saved ? '' : 'arrow', off: !n })));
}

/* ---------- 3 · programme ---------- */
function mrow(id, check) {
  const c = C(id); const m = S.map[id]; const e = m.e && EPG[m.e];
  return `<li class="mrow${check ? ' chk' : ''}"><span class="mc">${logo(c, 'sm')}<span class="mt"><b>${esc(c.n)}</b><span class="hint">Dein Kanal</span></span></span><span class="marr">${icon('arrow', 16)}</span>
    ${e ? `<span class="mc">${elogo(m.e, 'sm')}<span class="mt"><b>${esc(e.n)}</b>${nowLine(m.e)}</span></span>${check ? (e.p ? `<img class="mimg" src="img/prog/${e.p}" alt="" loading="lazy">` : '<span class="mimg none"></span>') : ''}` : '<span class="mc muted">Kein Programm gefunden</span>'}
    <span class="ma">${check && e ? btn('Stimmt', 'okMatch', { ic: 'check', data: { id }, aria: `${c.n}: Zuordnung stimmt` }) : ''}${btn(e ? 'Ändern' : 'Auswählen', 'pickEpg', { data: { id }, aria: `Programm für ${c.n} ${e ? 'ändern' : 'auswählen'}` })}</span></li>`;
}
const byState = (st) => chosen().filter((id) => !S.map[id]?.hand && (S.map[id]?.st ?? 'none') === st);
const byHand = () => chosen().filter((id) => S.map[id]?.hand);
function rows(key, ids, check) {
  const n = S.open[`n-${key}`] ? ids.length : check || key === 'no' ? 5 : 25;
  return `<ul class="mlist">${ids.slice(0, n).map((id) => mrow(id, check)).join('')}</ul>${ids.length > n ? `<div class="morew">${btn(`Alle ${nf(ids.length)} zeigen`, 'fold', { data: { id: `n-${key}` } })}</div>` : ''}`;
}
function step3() {
  const src = (k, t, d) => `<label class="src${S.epgSrc === k ? ' on' : ''}"><input type="radio" name="epg" value="${k}" data-ch="epgSrc" data-fid="e-${k}"${S.epgSrc === k ? ' checked' : ''}><span><b>${t}</b><span class="hint">${d}</span></span></label>`;
  let body;
  if (S.epgState === 'loading') body = `<div class="found wait"><span class="spin"></span><p>Programm wird geladen und deinen ${kanD(chosen().length)} zugeordnet …</p></div>`;
  else if (S.epgState === 'done' && S.epgSrc !== 'none') {
    const ok = byState('ok'); const ck = byState('check'); const no = byState('none'); const hand = byHand(); const sure = ok.length + hand.filter((id) => S.map[id].st === 'ok').length; const all = chosen().length;
    body = `<div class="score"><div class="big"><b>${nf(sure)}</b> von ${nf(all)} Kanälen haben ein Programm</div><div class="bar" aria-hidden="true"><i class="g" style="flex:${sure}"></i><i class="w" style="flex:${ck.length}"></i><i class="n" style="flex:${all - sure - ck.length}"></i></div>
      <p class="lead">Quelle: ${S.epgSrc === 'tv7' ? 'TV7 EPG' : esc(S.epgUrl)}, Sendungen bis ${EPG_ENDS} <button type="button" class="lnk" data-act="epgAgain" data-fid="ea">Andere Quelle</button></p></div>
      ${ck.length ? `<section class="msec"><div class="toolbar"><h3>Bitte kurz prüfen (${nf(ck.length)})</h3>${ck.length > 1 ? btn('Alle Vorschläge stimmen', 'okAll', { sm: true }) : ''}</div><p class="lead">Die Namen sind ähnlich, aber nicht gleich. Ohne dein OK bleiben sie ohne Programm.</p>${rows('ck', ck, true)}</section>` : note('ok', '<p><b>Nichts zu korrigieren.</b> Jede Zuordnung kannst du unten trotzdem ändern.</p>')}
      ${no.length ? `<section class="msec"><h3>Nicht in dieser Programmquelle (${nf(no.length)})</h3><p class="lead">${S.kind === 'xt' ? 'Hier gilt das Programm deines Anbieters, falls er eines liefert.' : 'Diese Kanäle laufen trotzdem, nur ohne Sendungstitel.'} Du kannst sie so lassen.</p>${rows('no', no, false)}</section>` : ''}
      ${hand.length ? fold('hand', 'Von Hand geändert', kan(hand.length), rows('hand', hand, false)) : ''}
      ${fold('ok', 'Automatisch zugeordnet', kan(ok.length), rows('ok', ok, false))}`;
  } else {
    body = `${S.kind === 'xt' ? note('info', '<p>Das Programm deines Anbieters lädt Slouchcat von selbst mit. Hier ergänzt du, was dort fehlt.</p>') : ''}<fieldset class="srcs"><legend class="sr">Programmquelle</legend>
      ${src('tv7', `TV7 EPG${S.kind === 'mc' ? ' <span class="chip ok">Passt zu deiner Quelle</span>' : ''}`, `Programm für ${nf(EP.length)} Kanäle in mehreren Sprachen, Sendungen bis ${EPG_ENDS}`)}
      ${src('url', 'Eigene Programmquelle', 'Link zu einer XMLTV-Datei, auch gepackt (.xml.gz)')}
      ${S.epgSrc === 'url' ? `<div class="fld sub"><label for="eu">Link zur Programmquelle</label><input id="eu" class="inp" data-in="epgUrl" data-fid="eu" value="${esc(S.epgUrl)}" placeholder="https://…/epg.xml.gz"></div>` : ''}
      ${src('none', 'Ohne Programm', 'Die Kanäle laufen, zeigen aber keine Sendungen. Du kannst das später nachholen.')}</fieldset>`;
  }
  const ready = S.epgState === 'done'; const ck = ready ? byState('check').length : 0; const last = skipNet();
  const next = S.saved && (ready || S.epgSrc === 'none') ? btn('Änderungen speichern', 'quickSave', { kind: 'primary' }) : ready || S.epgSrc === 'none' ? btn(last ? 'Speichern und fertigstellen' : 'Weiter: Netzwerk', last ? 'run' : 'next', { kind: 'primary', after: last ? '' : 'arrow' })
    : btn('Laden und zuordnen', 'loadEpg', { kind: 'primary', off: S.epgState === 'loading' || (S.epgSrc === 'url' && !/^https?:\/\/\S+\.\S+/.test(S.epgUrl)) });
  return wizard('Was läuft auf deinen Kanälen?', ready ? 'Slouchcat hat das Programm über die Namen zugeordnet.' : 'Die Programmquelle liefert Sendungen, Bilder und Zeiten für den Programmführer.', body,
    foot(ck ? `<span class="hint">${pl(ck, 'Vorschlag', 'Vorschläge')} noch offen. Du kannst sie auch später prüfen.</span>` : '', next));
}

/* ---------- 4 · network ---------- */
function step4() {
  if (S.run) return runView();
  const n = nets(); const total = chosen().length; const on = S.companion === 'on';
  const item = (i, t, d) => `<li><span class="sn">${i}</span><div><b>${t}</b><p>${d}</p></div></li>`;
  const plan = [['Alles wird gespeichert', `Quelle, ${pl(S.lists.length, 'Kanalliste', 'Kanallisten')} und Programm. Erst danach geht es weiter.`],
    ['Das Netz wird freigegeben', `Nur für deine ${total === 1 ? 'Auswahl' : `${nf(total)} Kanäle`}. Alles andere bleibt gesperrt.`],
    ...(on ? [] : [['Der Begleiter startet', 'Slouchcat startet dafür neu und ist etwa 12 Sekunden weg. Laufende Wiedergaben brechen ab.']]),
    ['Der Empfang wird geprüft', 'Ein Kanal je Liste, damit du sicher bist, dass Bild ankommt.']];
  return wizard('Netzwerk freigeben', 'Deine Kanäle kommen per Multicast. Slouchcat hat ermittelt, was es dafür braucht.', `
    <div class="netw"><section class="ncard"><h3>${icon('net')} Gefunden in deinen Kanälen</h3>
      <ul class="nets">${n.map(([k, c]) => `<li><code>${k}</code><span>${kan(c)}</span></li>`).join('')}</ul>
      <dl class="kv"><dt>Netzwerkanschluss</dt><dd>${S.iface}<span class="hint">automatisch gewählt</span></dd><dt>Multicast-Begleiter</dt><dd>${on ? 'Läuft schon<span class="hint">kein Neustart nötig</span>' : 'Noch aus<span class="hint">wird jetzt eingeschaltet</span>'}</dd></dl>
      ${fold('net', 'Details', `${nf(total)} Adressen`, `<div class="fld"><label for="if">Netzwerkanschluss</label><select id="if" class="sel" data-ch="iface" data-fid="if"><option${S.iface === 'eth0' ? ' selected' : ''}>eth0</option><option${S.iface === 'eth1' ? ' selected' : ''}>eth1</option></select><span class="hint">Nur ändern, wenn der Fernsehanschluss an einem anderen Kabel hängt.</span></div><ul class="addr">${chosen().slice(0, 200).map((id) => `<li><span class="clip">${esc(C(id).n)}</span><code>${esc(C(id).addr.replace('udp://@', ''))}</code></li>`).join('')}</ul>`)}</section>
    <section class="ncard"><h3>Das passiert, wenn du startest</h3><ol class="plan">${plan.map(([t, d], i) => item(i + 1, t, d)).join('')}</ol></section></div>`,
  foot(on ? '' : `<button type="button" class="lnk" data-act="saveOnly" data-fid="so">Nur speichern, Netzwerk später freigeben</button>`, btn(on ? 'Speichern und freigeben' : 'Speichern und Begleiter starten', 'run', { kind: 'primary' })));
}

/* ---------- the run: save, allow, start, restart, check ---------- */
function runView() {
  const r = S.run;
  const li = r.steps.map((s, i) => { const st = r.failed && i === r.i ? 'bad' : i < r.i || r.done ? 'ok' : i === r.i ? 'run' : 'todo'; return `<li class="${st}"><span class="sn">${st === 'ok' ? icon('check', 14) : st === 'run' ? '<span class="spin s"></span>' : st === 'bad' ? icon('warn', 14) : i + 1}</span><div><b>${s.t}</b><p>${st === 'ok' ? s.ok : st === 'run' ? s.run : ''}</p></div></li>`; }).join('');
  const pr = r.probes?.length ? `<div class="probes">${r.probes.map((p) => { const c = C(p.id); const e = EPG[epgOf(p.id)]; const good = p.st === 'ok'; return `<figure class="probe ${p.st}"><div class="pimg">${good && e?.p ? `<img src="img/prog/${e.p}" alt="">` : ''}${good ? '' : p.st === 'bad' ? `${icon('warn', 24)}<span>Kein Signal</span>` : '<span class="spin"></span>'}<span class="pl">${logo(c, 'xs')}</span></div><figcaption><b>${esc(c.n)}</b><span class="hint">aus «${esc(p.list)}»</span></figcaption></figure>`; }).join('')}</div>` : '';
  const badN = r.probes?.filter((p) => p.st === 'bad') ?? []; const allBad = r.failed && badN.length === r.probes.length;
  const bad = r.failed && !allBad ? note('warn', `<p tabindex="-1" id="badnote"><b>${esc(badN.map((p) => C(p.id).n).join(', '))} liefert kein Bild.</b> Die anderen Kanäle laufen, dein Netzwerk stimmt also. Vermutlich sendet der Kanal gerade nicht. Slouchcat versucht es später von selbst wieder.</p>`, `${btn('Nochmals prüfen', 'retry', { data: { i: S.iface } })}${btn('Fertigstellen', 'finish', { kind: 'primary' })}`) : r.failed ? note('warn', `<p tabindex="-1" id="badnote"><b>Kein Kanal liefert ein Bild.</b> Alles ist gespeichert. Häufigste Gründe: Das Fernsehen kommt über einen anderen Netzwerkanschluss, oder der Router leitet Multicast nicht weiter (IGMP).</p>`, `${btn('Mit eth1 versuchen', 'retry', { kind: 'primary', data: { i: 'eth1' } })}${btn('Nochmals prüfen', 'retry', { data: { i: S.iface } })}${btn('Trotzdem fertig', 'finish')}`) : '';
  return wizard(r.failed ? 'Fast geschafft' : 'Wird eingerichtet', r.failed ? 'Beim Empfang fehlt noch etwas.' : 'Du musst nichts tun. Lass die Seite offen, sie verbindet sich von selbst wieder.', `<div class="runw">${bad}<ol class="plan live" aria-live="polite">${li}</ol>${pr}</div>`, '');
}

/* ---------- 5 · done, as the viewer sees it ---------- */
function step5() {
  if (S.run && !S.run.done) return runView();
  const L0 = S.lists.find((x) => x.ch.length); S.tv ??= { list: L0.id, ch: L0.ch.find((id) => EPG[epgOf(id)]?.p) ?? L0.ch[0] };
  const l = S.lists.find((x) => x.id === S.tv.list); const c = C(S.tv.ch); const e = EPG[epgOf(c.id)];
  return wizard(S.pendingNet ? 'Gespeichert' : 'Deine Kanäle sind bereit', S.pendingNet ? 'Die Kanäle laufen, sobald du das Netzwerk freigibst.' : `${pl(S.lists.length, 'Kanalliste', 'Kanallisten')} mit ${kanD(chosen().length)}. So sieht es am Fernseher aus, klick dich durch.`, `
    ${S.pendingNet ? note('warn', '<p><b>Netzwerk noch nicht freigegeben.</b> Dafür startet Slouchcat kurz neu.</p>', btn('Jetzt freigeben', 'toNet', { kind: 'primary' })) : ''}
    ${weakNote()}<div class="tvset"><div class="tvpic">${e?.p ? `<img src="img/prog/${e.p}" alt="">` : ''}<div class="tvinfo">${logo(c, 'lg')}<div><b class="tvt">${esc(e?.now?.[2] ?? c.n)}</b><span>${e?.now ? `${e.now[0]} bis ${e.now[1]}${e.now[3] ? `, ${esc(e.now[3])}` : ''}` : 'Keine Programmdaten'}</span>${e?.next ? `<span class="nx">Danach ${e.next[0]} ${esc(e.next[1])}</span>` : ''}</div></div></div>
      <div class="tvside"><div class="tvtabs" role="group" aria-label="Kanallisten">${S.lists.filter((x) => x.ch.length).map((x) => `<button type="button" aria-pressed="${x === l}" data-act="tvList" data-id="${x.id}" data-fid="tl-${x.id}">${esc(x.name)}</button>`).join('')}</div>
      <ol class="tvl" tabindex="-1">${l.ch.map((id, i) => { const p = EPG[epgOf(id)]; return `<li><button type="button" aria-pressed="${id === S.tv.ch}" data-act="tvCh" data-id="${id}" data-fid="tc-${id}"><span class="onr">${i + 1}</span>${logo(C(id), 'sm')}<span class="mt"><b class="clip">${esc(C(id).n)}</b><span class="clip hint">${p?.now ? esc(p.now[2]) : 'Ohne Programm'}</span>${p?.now ? `<span class="pg"><i style="width:${p.now[4]}%"></i></span>` : ''}</span></button></li>`; }).join('')}</ol></div></div>`,
  foot('', `${btn('Weitere Quelle hinzufügen', 'another', { ic: 'plus' })}${btn('Zur Übersicht', 'home', { kind: 'primary' })}`, { back: false }));
}

const weakNote = () => (S.weak.length ? note('warn', `<p><b>${esc(S.weak.map((id) => C(id).n).join(', '))}: kein Signal beim letzten Test.</b> Slouchcat versucht es später wieder.</p>`) : '');

/* ---------- the page «Fernsehen» ---------- */
function home() {
  const head = `<header class="whead"><div><h1 id="page-title" tabindex="-1">Fernsehen</h1></div>${S.saved ? btn('Kanäle hinzufügen', 'another', { kind: 'primary', ic: 'plus' }) : ''}</header>`;
  if (!S.saved) {
    return `<div class="page wiz">${head}<section class="hero"><div class="herol" aria-hidden="true">${MC.slice(0, 40).map((c) => logo(c, 'sm')).join('')}</div><div class="herot"><h2>${S.draft ? `${esc(S.name || 'Neue Quelle')}: angefangen` : 'Noch keine Kanäle'}</h2><p class="lead">${S.draft ? `Du warst bei Schritt ${S.step}, ${STEPS[S.step - 1]}. Alles bis dahin ist als Entwurf gespeichert.` : 'Gib den Link deines Anbieters an, stell deine Kanallisten zusammen, fertig. Slouchcat führt dich durch.'}</p><div class="aacts">${S.draft ? `${btn('Weitermachen', 'resume', { kind: 'primary', after: 'arrow' })}${btn('Entwurf verwerfen', 'discard')}` : btn('Kanäle hinzufügen', 'begin', { kind: 'primary', ic: 'plus' })}</div></div></section></div>`;
  }
  const n = chosen().length; const guided = chosen().filter((id) => epgOf(id)).length;
  return `<div class="page wiz">${head}
    ${S.pendingNet ? note('warn', '<p><b>Netzwerk noch nicht freigegeben.</b> Die Kanäle laufen, sobald du es freigibst.</p>', btn('Jetzt freigeben', 'toNet', { kind: 'primary' })) : ''}
    <section class="hs"><div class="toolbar"><h2>Kanallisten</h2>${btn('Kanallisten ändern', 'edit', { data: { n: 2 } })}</div><div class="hls">${S.lists.map((l) => `<button type="button" class="start" data-act="editList" data-id="${l.id}" data-fid="el-${l.id}"><span class="sth"><b>${esc(l.name)}</b>${icon('chev', 18)}</span><span class="stl">${l.ch.slice(0, 6).map((id) => logo(C(id), 'sm')).join('')}</span><span class="hint">${l.ch.length ? kan(l.ch.length) : 'Noch leer, am Fernseher unsichtbar'}</span></button>`).join('')}</div></section>
    <section class="hs"><h2>Quellen</h2><div class="srow"><div><b>${esc(S.name)}</b><span class="hint">${S.kind === 'mc' ? 'Multicast' : 'Unicast, Xtream'}, ${nf(n)} von ${nf(S.kind === 'mc' ? MC.length : window.XTREAM.raw)} Kanälen in Gebrauch</span></div><div><b>${nf(guided)} mit Programm</b><span class="hint">${S.epgSrc === 'none' ? 'Keine Programmquelle' : `Sendungen bis ${EPG_ENDS}`}</span></div><div>${S.pendingNet ? '<span class="chip warn">Wartet auf Freigabe</span>' : S.weak.length ? `<span class="chip warn">${kan(S.weak.length)} ohne Signal</span>` : '<span class="chip ok">Empfängt</span>'}</div><div class="aacts">${btn('Quelle', 'edit', { sm: true, data: { n: 1 }, aria: 'Quelle ändern' })}${btn('Programm', 'edit', { sm: true, data: { n: 3 }, aria: 'Programm ändern' })}${S.kind === 'mc' ? btn('Netzwerk', 'edit', { sm: true, data: { n: 4 }, aria: 'Netzwerk ändern' }) : ''}</div></div></section></div>`;
}

/* ---------- dialog: choose the programme of a channel by hand ---------- */
function pickDialog(id) {
  const c = C(id); const q = plain(S.mq); const list = S.mq.trim() ? EP.filter((e) => e.k.includes(q)).slice(0, 30).map((e) => e.id) : similar(c, 6).map((x) => x.id);
  return `<div class="dlgh"><h2 id="dlg-title">Programm für ${esc(c.n)}</h2>${btn('', 'closeDlg', { kind: 'ghost', ic: 'close', aria: 'Schliessen' })}</div>
    <div class="dlgb"><div class="inpw">${icon('search', 16)}<label class="sr" for="mq">Programm suchen</label><input id="mq" class="inp" data-in="mq" data-fid="mq" autocomplete="off" placeholder="In ${nf(EP.length)} Kanälen der Programmquelle suchen" value="${esc(S.mq)}"></div>
    <p class="hint">${S.mq.trim() ? `${pl(list.length, 'Treffer', 'Treffer')}` : 'Ähnliche Namen'}</p>
    <ul class="picks">${list.map((e) => `<li><button type="button" class="pick" aria-pressed="${S.map[id]?.e === e}" data-act="setEpg" data-id="${id}" data-e="${esc(e)}" data-fid="se-${esc(e)}">${elogo(e, 'sm')}<span class="mt"><b>${esc(EPG[e].n)}</b>${nowLine(e)}</span>${EPG[e].p ? `<img class="mimg" src="img/prog/${EPG[e].p}" alt="" loading="lazy">` : '<span class="mimg none"></span>'}</button></li>`).join('') || '<li class="empty">Nichts gefunden.</li>'}</ul></div>
    <div class="dlgf">${btn('Ohne Programm lassen', 'setEpg', { data: { id, e: '' } })}</div>`;
}
