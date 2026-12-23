/* Frame, redraw that keeps the focus, actions, the timed run. */
'use strict';
S = fresh();
let route = 'home'; let timers = [];
const wait = (ms, fn) => timers.push(setTimeout(fn, ms));
const stop = () => { timers.forEach(clearTimeout); timers = []; };

const side = (t) => `<li><button type="button" class="entry" data-act="side" data-t="${t}">${t}</button></li>`;
document.body.insertAdjacentHTML('afterbegin', `
<div id="mockbar"><div class="mbt"><span class="mk">Mockup</span><b>Kanäle hinzufügen</b><span class="mbs">Echte Sender, Logos und Sendungen, Stand 22.12.2026, 20:20 Uhr</span></div><div class="mbrow" id="mb"></div></div>
<div class="app"><header class="apphead"><button type="button" class="btn ghost icon navbtn" aria-label="Menü" aria-expanded="false" data-act="nav">${icon('menu', 20)}</button><span class="brand">Slouchcat</span><span class="brand2">Verwaltung</span><span class="who" aria-hidden="true">M</span></header>
<nav class="sidenav" id="sidenav" aria-label="Verwaltung"><p class="navband">Medien</p><ul>${['Bibliotheken', 'Metadaten', 'Radio', 'Podcasts'].map(side).join('')}<li><button type="button" class="entry" aria-current="page" data-act="home">${icon('tv', 16)}Fernsehen</button></li></ul><p class="navband">Menschen</p><ul>${['Konten', 'Geräte'].map(side).join('')}</ul><p class="navband">System</p><ul>${['Hintergrundjobs', 'Sicherung'].map(side).join('')}</ul></nav>
<main id="main" class="content"></main></div><div id="toasts" role="status"></div><div id="restart" hidden><div role="status"><span class="spin big"></span><h2>Slouchcat startet neu</h2><p>Deine Einstellungen sind gespeichert. In wenigen Sekunden geht es hier von selbst weiter.</p></div></div>`);
const dlg = document.createElement('dialog'); dlg.className = 'dlg wide'; dlg.setAttribute('aria-labelledby', 'dlg-title'); document.body.append(dlg);
function shut() { const id = S.dialog; S.dialog = null; if (dlg.open) dlg.close(); render(); (document.querySelector(`[data-fid="pickEpg-${id}"]`) ?? document.querySelector('.wfoot .primary'))?.focus({ preventScroll: true }); }
dlg.addEventListener('close', () => { if (S.dialog) shut(); });

function render() {
  const a = document.activeElement; const fid = a?.dataset?.fid; const caret = a && 'selectionStart' in a && a.type !== 'password' ? [a.selectionStart, a.selectionEnd] : null;
  document.getElementById('main').innerHTML = route === 'home' ? home() : [step1, step2, step3, step4, step5][S.step - 1]();
  drawBar();
  if (S.dialog) { dlg.innerHTML = pickDialog(S.dialog); if (!dlg.open) dlg.showModal(); }
  document.querySelector('.lit[aria-pressed="true"]')?.closest('li').parentElement.scrollTo({ left: document.querySelector('.lit[aria-pressed="true"]').closest('li').offsetLeft - 20 });
  const el = fid && document.querySelector(`[data-fid="${CSS.escape(fid)}"]`);
  if (el) { el.focus({ preventScroll: true }); if (caret && 'setSelectionRange' in el) try { el.setSelectionRange(...caret); } catch { /* no text field */ } }
}
function show(r, step) {
  route = r; document.getElementById('toasts')?.replaceChildren();
  if (step >= 3 && S.epgState === 'done' && S.epgSrc !== 'none') matchAll();
  if (r === 'wiz' && S.saved && !S.backup && step < 5) backup();
  if (step) { S.step = step; S.reached = Math.max(S.reached, step); }
  render(); window.scrollTo(0, 0); document.getElementById('page-title')?.focus({ preventScroll: true });
}
function drawBar() {
  const at = route === 'home' ? 0 : S.step;
  const seg = (lab, act, val, opts) => `<span class="mbl-lab">${lab}</span><span class="seg mbseg" role="group" aria-label="${lab}">${opts.map(([v, t]) => `<button type="button" aria-pressed="${v === val}" data-act="${act}" data-v="${v}" data-fid="${act}-${v}">${t}</button>`).join('')}</span>`;
  document.getElementById('mb').innerHTML = `${seg('Springen', 'jump', at, [[0, 'Start'], [1, '1 Quelle'], [2, '2 Listen'], [3, '3 Programm'], [4, '4 Netzwerk'], [5, '5 Fertig']])}${seg('Beispiel', 'example', S.kind ?? 'mc', [['mc', 'init7, Multicast'], ['xt', 'Xtream, 28’000 Kanäle']])}${seg('Begleiter', 'comp', S.companion, [['off', 'aus'], ['on', 'läuft schon']])}${seg('Empfangstest', 'signal', S.signal, [['good', 'gut'], ['one', 'ein Kanal fehlt'], ['all', 'alle fehlen']])}<button type="button" class="btn ghost sm" data-act="reset" data-fid="reset">Zurücksetzen</button>`;
}
function toast(text, undo) {
  const t = document.createElement('div'); t.className = 'tst'; t.innerHTML = `<span>${text}</span>`;
  if (undo) { const b = document.createElement('button'); b.className = 'lnk strong'; b.textContent = 'Rückgängig'; b.onclick = () => { t.remove(); undo(); render(); }; t.append(b); }
  const box = document.getElementById('toasts'); box.replaceChildren(t); setTimeout(() => t.remove(), 6000);
}

/* a filled example up to the wanted step, for jumping */
function demo(step, kind) {
  stop(); document.getElementById('restart').hidden = true;
  S = fresh({ companion: S.compSet ?? 'off', compSet: S.compSet, signal: S.signal });
  if (step >= 1) { S.kind = kind; }
  if (step >= 2) { Object.assign(S, { addr: SAMPLE[kind], probe: 'ok', name: kind === 'mc' ? 'init7' : 'Mein Anbieter' }); }
  if (step >= 3) {
    const ids = (n, k) => fitting(n).filter((c) => c.logo).slice(0, k).map((c) => c.id);
    addList('Deutsch', ids('Deutsch', kind === 'mc' ? 92 : 60)); addList('Sport', ids('Sport', 24));
    if (kind === 'mc') addList('Englisch', ids('Englisch', 40)); else addList('Kinder', ids('Kinder', 20));
    focusList(S.lists[0].id);
  }
  if (step >= 4) { S.epgState = 'done'; matchAll(); }
  if (step === 5) { S.saved = true; S.companion = kind === 'mc' ? 'on' : S.companion; }
  if (step === 4 && kind === 'xt') step = 3;
  if (step === 1) S.kind = null;
  if (step === 0) show('home'); else { S.reached = step; show('wiz', step); }
}

/* save, allow the network, start the companion, restart, check one channel per list */
function run() {
  const mc = S.kind === 'mc'; const on = S.companion === 'on';
  const steps = [{ k: 'save', t: 'Alles speichern', run: 'Quelle, Kanallisten und Programm …', ok: 'Gespeichert. Ab hier geht nichts mehr verloren.', ms: 1200 }];
  if (mc) {
    steps.push({ k: 'net', t: 'Netz freigeben', run: 'Nur für deine Kanäle …', ok: `${nets().map(([k]) => k).join(', ')} über ${S.iface}`, ms: 1100 });
    if (!on) steps.push({ k: 'comp', t: 'Begleiter starten', run: 'Der Updater richtet ihn ein …', ok: 'Der Multicast-Begleiter läuft.', ms: 1500 }, { k: 'restart', t: 'Slouchcat neu starten', run: 'Etwa 12 Sekunden (im Mockup 4) …', ok: 'Wieder da.', ms: 4000 });
    steps.push({ k: 'probe', t: 'Empfang prüfen', run: 'Ein Kanal je Liste …', ok: 'Bild kommt an.', ms: 0 });
  } else steps.push({ k: 'load', t: 'Logos und Programm laden', run: 'Für deine gewählten Kanäle …', ok: 'Geladen.', ms: 1800 });
  S.run = { steps, i: 0, probes: [], done: false, failed: false };
  render(); window.scrollTo(0, 0); tick();
}
function tick() {
  const r = S.run; const s = r.steps[r.i];
  if (!s) { finish(); return; }
  document.getElementById('restart').hidden = s.k !== 'restart';
  if (s.k === 'probe') { r.probes = S.lists.filter((l) => l.ch.length).map((l) => ({ id: l.ch.find((id) => EPG[epgOf(id)]?.p) ?? l.ch[0], list: l.name, st: 'run' })); render(); probe(0); return; }
  render();
  wait(s.ms, () => { document.getElementById('restart').hidden = true; if (s.k === 'save') { S.saved = true; S.pendingNet = S.kind === 'mc'; S.backup = null; S.weak = []; } if (s.k === 'restart') S.companion = 'on'; r.i += 1; tick(); });
}
function probe(i) {
  const r = S.run; const p = r.probes[i];
  if (!p) {
    if (r.probes.some((x) => x.st === 'bad')) { r.failed = true; render(); document.getElementById('badnote')?.focus({ preventScroll: true }); window.scrollTo(0, 0); return; }
    r.i += 1; wait(900, tick); return;
  }
  if (p.st === 'ok') { probe(i + 1); return; }
  wait(1100, () => {
    p.st = (S.signal === 'all' && S.iface !== 'eth1') || (S.signal === 'one' && !r.again && i === r.probes.length - 1) ? 'bad' : 'ok'; render(); probe(i + 1);
  });
}
function finish() { stop(); S.weak = S.run?.probes?.filter((p) => p.st === 'bad').map((p) => p.id) ?? []; S.run = null; S.backup = null; S.pendingNet = false; S.saved = true; S.draft = false; S.tv = null; show('wiz', 5); }

let probeTimer;
function check() {
  clearTimeout(probeTimer); const d = detect(S.addr); S.kind = null;
  if (d === 'idle' || d === 'bad') { S.probe = d; render(); return; }
  S.probe = 'checking'; render();
  probeTimer = setTimeout(() => { if (d === 'mc') found('mc', 'init7'); else { S.probe = d; render(); } }, 900);
}
function found(kind, name) {
  const was = S.backup && JSON.parse(S.backup).kind;
  if (S.saved && was && was !== kind) { S.kind = was; S.probe = 'other'; render(); return; }
  if (S.lists.length && S.lists[0].ch[0]?.[0] !== (kind === 'mc' ? 'm' : 'x')) { S.lists = []; S.active = null; S.map = {}; S.epgState = 'idle'; S.reached = 1; toast('Andere Quelle: Die Kanallisten beginnen neu.'); }
  S.kind = kind; S.probe = 'ok'; if (!S.nameTouched) S.name = name; render();
}

const ACT = {
  side: (d) => toast(`«${esc(d.t)}» gehört nicht zu diesem Mockup.`),
  nav: (d, el) => el.setAttribute('aria-expanded', document.getElementById('sidenav').classList.toggle('is-open')),
  jump: (d) => demo(Number(d.v), S.kind ?? 'mc'),
  example: (d) => { const at = route === 'home' ? 2 : Math.max(2, S.step); demo(at, d.v); },
  comp: (d) => { S.companion = d.v; S.compSet = d.v; render(); }, signal: (d) => { S.signal = d.v; render(); },
  reset: () => { stop(); document.getElementById('restart').hidden = true; S = fresh(); show('home'); },
  home: () => { if (S.run) return; leave(); },
  begin: () => show('wiz', 1), resume: () => show('wiz', S.step), discard: () => { S = fresh({ companion: S.companion, signal: S.signal }); show('home'); },
  later: () => leave(),
  asNew: () => { const a = S.addr; ACT.another(); S.addr = a; check(); },
  cancelForm: () => { S.naming = false; S.renaming = false; render(); },
  another: () => { toast('Im Mockup beginnt der Ablauf von vorne. Im Produkt kommt die neue Quelle dazu.'); S = fresh({ companion: S.companion, signal: S.signal }); show('wiz', 1); },
  edit: (d) => { backup(); S.run = null; if (Number(d.n) === 2 && S.lists[0]) focusList(S.lists[0].id); show('wiz', Number(d.n)); },
  editList: (d) => { backup(); focusList(d.id); S.view = 'order'; show('wiz', 2); },
  toNet: () => { S.run = null; show('wiz', 4); },
  quickSave: () => { if (S.epgSrc === 'none') S.epgState = 'done'; else matchAll(); S.backup = null; S.tv = null; show('home'); toast('Änderungen gespeichert.'); },
  goto: (d) => show('wiz', Number(d.n)), back: () => show('wiz', S.step - 1),
  next: () => { if (S.step === 2) {  if (!active()) S.active = S.lists[0].id; } if (S.step === 3 && S.epgSrc === 'none') S.epgState = 'done'; show('wiz', S.step + 1); },
  fold: (d) => { S.open[d.id] = !S.open[d.id]; render(); },
  sample: (d) => { S.addr = SAMPLE[d.k]; S.nameTouched = false; if (d.k === 'xt') { S.user = 'demo'; S.pass = 'demo'; } check(); },
  file: () => { S.addr = SAMPLE.mc; toast('Im Mockup steht hier die Datei von init7.'); check(); },
  login: () => { if (!S.user || !S.pass) return; S.probe = 'checking'; render(); setTimeout(() => found('xt', 'Mein Anbieter'), 1100); },
  nameList: () => { S.naming = true; render(); document.getElementById('nl').focus(); },
  submitList: () => submitForm('newList'), submitRename: () => submitForm('rename'),
  newFrom: (d) => { addList(d.k); S.naming = false; render(); if (S.lists.length === 1) window.scrollTo(0, 0); document.querySelector(`[data-fid="pl-${S.active}"]`)?.focus({ preventScroll: true }); },
  pickList: (d) => { focusList(d.id); render(); },
  view: (d) => { S.view = d.v; render(); }, rename: () => { S.renaming = true; render(); document.getElementById('rn').select(); },
  delList: () => { const l = active(); const at = S.lists.indexOf(l); S.lists = S.lists.filter((x) => x !== l); if (S.lists[0]) focusList(S.lists[0].id); else S.active = null; render(); document.getElementById('page-title').focus({ preventScroll: true }); toast(`«${esc(l.name)}» gelöscht.`, () => { S.lists.splice(at, 0, l); focusList(l.id); }); },
  only: (d) => { S.only = d.v; S.group = ''; S.shown = 120; if (d.v === 'fit') S.q = ''; render(); },
  group: (d) => { S.group = S.group === d.v ? '' : d.v; if (S.group && S.kind === 'xt') S.q = ''; S.shown = 120; render(); },
  toggle: (d) => { const l = active(); l.ch = l.ch.includes(d.id) ? l.ch.filter((x) => x !== d.id) : [...l.ch, d.id]; render(); },
  allIn: () => { const l = active(); const add = hits().map((c) => c.id).filter((id) => !l.ch.includes(id)); l.ch = [...l.ch, ...add]; render(); toast(`${kan(add.length)} zu «${esc(l.name)}» hinzugefügt.`, () => { l.ch = l.ch.filter((id) => !add.includes(id)); }); },
  allOut: () => { const l = active(); const b = l.ch; const out = new Set(hits().map((c) => c.id)); l.ch = l.ch.filter((id) => !out.has(id)); render(); toast(`${kan(out.size)} aus «${esc(l.name)}» genommen.`, () => { l.ch = [...b, ...l.ch.filter((id) => !b.includes(id))]; }); },
  more: () => { S.shown += 240; render(); },
  move: (d) => { const l = active(); const i = l.ch.indexOf(d.id); place(i, i + Number(d.d)); if (document.activeElement === document.body || document.activeElement.disabled) document.querySelector(`[data-fid="move-${d.id}-${-d.d}"]`)?.focus({ preventScroll: true }); },
  takeOut: (d) => { const l = active(); const i = l.ch.indexOf(d.id); l.ch.splice(i, 1); render(); const nx = l.ch[Math.min(i, l.ch.length - 1)]; (document.querySelector(`[data-fid="takeOut-${nx}"]`) ?? document.querySelector('[data-fid="v-add"]'))?.focus({ preventScroll: true }); toast(`${esc(C(d.id).n)} aus «${esc(l.name)}» genommen.`, () => { l.ch.splice(i, 0, d.id); }); },
  sortName: () => { const l = active(); const b = [...l.ch]; l.ch.sort((a, c) => C(a).n.localeCompare(C(c).n, 'de', { numeric: true })); render(); toast('Nach Name sortiert.', () => { l.ch = b; }); },
  loadEpg: () => { S.epgState = 'loading'; render(); wait(1500, () => { matchAll(); S.epgState = 'done'; S.reached = Math.max(S.reached, 3); render(); }); },
  epgAgain: () => { forgetMatches(); render(); },
  okMatch: (d) => { const ids = byState('check'); const nx = ids[ids.indexOf(d.id) + 1]; S.map[d.id].st = 'ok'; render(); (document.querySelector(`[data-fid="okMatch-${nx}"]`) ?? document.querySelector('.wfoot .primary'))?.focus({ preventScroll: true }); },
  okAll: () => { byState('check').forEach((id) => { S.map[id].st = 'ok'; }); render(); toast('Alle Vorschläge übernommen.'); },
  pickEpg: (d) => { S.dialog = d.id; S.mq = ''; render(); document.getElementById('mq').focus(); },
  setEpg: (d) => { S.map[d.id] = d.e ? { e: d.e, st: 'ok', hand: true } : { e: '', st: 'off', hand: true }; shut(); toast(d.e ? `${esc(C(d.id).n)} zeigt jetzt das Programm von ${esc(EPG[d.e].n)}.` : `${esc(C(d.id).n)} bleibt ohne Programm.`); },
  closeDlg: shut,
  run, finish,
  saveOnly: () => { S.saved = true; S.pendingNet = true; S.draft = false; S.tv = null; show('wiz', 5); },
  retry: (d) => { S.iface = d.i; const r = S.run; r.failed = false; r.again = true; const n = r.steps.find((s) => s.k === 'net'); n.ok = `${nets().map(([k]) => k).join(', ')} über ${S.iface}`; r.probes.forEach((p) => { if (p.st === 'bad') p.st = 'run'; }); render(); probe(0); },
  tvList: (d) => { const l = S.lists.find((x) => x.id === d.id); S.tv = { list: l.id, ch: l.ch[0] }; render(); },
  tvCh: (d) => { const y = document.querySelector('.tvl').scrollTop; S.tv.ch = d.id; render(); document.querySelector('.tvl').scrollTop = y; },
};
const KEEP = ['lists', 'map', 'name', 'addr', 'probe', 'kind', 'epgSrc', 'epgUrl', 'epgState', 'iface'];
const state = () => JSON.stringify(Object.fromEntries(KEEP.map((k) => [k, S[k]])));
function backup() { S.backup = state(); }
/* Leaving without saving: a new source stays as a draft, changes to a saved one are undone (and can be brought back). */
function leave() {
  if (!S.saved) { const had = route !== 'home'; if (had) S.draft = S.probe === 'ok'; show('home'); if (had && S.draft) toast('Als Entwurf gespeichert.'); return; }
  const now = state(); const old = S.backup; S.backup = null; S.renaming = false; S.naming = false;
  if (old && old !== now) { Object.assign(S, JSON.parse(old)); show('home'); toast('Änderungen verworfen.', () => { Object.assign(S, JSON.parse(now)); S.tv = null; toast('Änderungen gespeichert.'); }); } else show('home');
}
function submitForm(kind) {
  const el = document.getElementById(kind === 'rename' ? 'rn' : 'nl'); const v = el.value.trim();
  if (!v) { el.focus(); return; }
  if (S.lists.some((l) => l.name.toLowerCase() === v.toLowerCase() && !(kind === 'rename' && l === active()))) { toast(`«${esc(v)}» gibt es schon.`); el.focus(); return; }
  if (kind === 'rename') { const vw = S.view; active().name = v; focusList(S.active); S.view = vw; } else { addList(v); S.naming = false; }
  render(); document.querySelector(`[data-fid="pl-${S.active}"]`)?.focus({ preventScroll: true });
}
function place(from, to) { const l = active(); const [x] = l.ch.splice(from, 1); l.ch.splice(Math.max(0, to), 0, x); render(); }

document.addEventListener('click', (ev) => { const el = ev.target.closest('[data-act]'); if (el && !el.disabled) ACT[el.dataset.act]?.(el.dataset, el); });
document.addEventListener('submit', (ev) => { ev.preventDefault(); if (ev.target.dataset.form === 'login') ACT.login(); else submitForm(ev.target.dataset.form); });
let typing;
document.addEventListener('input', (ev) => {
  const k = ev.target.dataset?.in; if (!k) return; S[k] = ev.target.value;
  if (k === 'name') S.nameTouched = true;
  if (k === 'q') { S.shown = 120; if (S.kind === 'xt') S.group = ''; }
  clearTimeout(typing); typing = setTimeout(k === 'addr' ? check : render, k === 'addr' ? 450 : 120);
});
document.addEventListener('change', (ev) => {
  const k = ev.target.dataset?.ch; const pos = ev.target.dataset?.pos;
  if (pos !== undefined) { const to = parseInt(ev.target.value, 10); if (to > 0) place(Number(pos), to - 1); else render(); return; }
  if (!k) return;
  S[k] = ev.target.value; if (k === 'epgSrc') forgetMatches(); if (k === 'group') { S.q = ''; S.shown = 120; } render();
});
document.addEventListener('keydown', (ev) => {
  if (ev.key === 'Escape' && (S.naming || S.renaming)) { S.naming = false; S.renaming = false; render(); return; }
  const g = ev.target.closest?.('[data-grid]'); if (!g || !ev.key.startsWith('Arrow')) return;
  const t = [...g.children]; const i = t.indexOf(ev.target.closest('.tile')); const cols = getComputedStyle(g).gridTemplateColumns.split(' ').length;
  const j = i + { ArrowRight: 1, ArrowLeft: -1, ArrowDown: cols, ArrowUp: -cols }[ev.key]; if (t[j]) { ev.preventDefault(); t[j].focus(); }
});
/* drag a tile onto a list, or a row to its place */
let drag;
document.addEventListener('dragstart', (ev) => { const t = ev.target.closest?.('[data-drag],[data-ord]'); if (!t) return; drag = t.dataset.drag ? { id: t.dataset.drag } : { ord: Number(t.dataset.ord) }; ev.dataTransfer.setData('text/plain', ''); });
const target = (ev) => drag && ev.target.closest?.(drag.id ? '[data-drop]' : '[data-ord]');
document.addEventListener('dragover', (ev) => { const t = target(ev); document.querySelectorAll('.over').forEach((x) => x !== t && x.classList.remove('over')); if (t) { ev.preventDefault(); t.classList.add('over'); } });
document.addEventListener('drop', (ev) => { const t = target(ev); if (!t) return; ev.preventDefault(); if (drag.id) { const l = S.lists.find((x) => x.id === t.dataset.drop); if (!l.ch.includes(drag.id)) l.ch.push(drag.id); render(); toast(`${esc(C(drag.id).n)} liegt in «${esc(l.name)}».`); } else place(drag.ord, Number(t.dataset.ord)); drag = null; });
document.addEventListener('dragend', () => { drag = null; document.querySelectorAll('.over').forEach((x) => x.classList.remove('over')); });
render();
