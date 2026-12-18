/* The comparison: device, state and view in the bar; four pictures of the same moment side by
   side, or one with a switch. The address keeps the choice (#d=web&s=behind&v=single&x=a&fs=1),
   so a picture can be opened directly. */

const DEVICES = {
  web: { label: 'Browser', w: 1280, h: 720, cols: 2, kind: 'web', url: 'slouchcat.example/tv/3' },
  webphone: { label: 'Browser, Handybreite', w: 390, h: 844, cols: 4, kind: 'webphone', url: 'slouchcat.example/tv/3' },
  phonep: { label: 'Handy hochkant', w: 412, h: 915, cols: 4, kind: 'phone' },
  phonel: { label: 'Handy quer', w: 915, h: 412, cols: 2, kind: 'phone' },
  tv: { label: 'Fernseher', w: 960, h: 540, cols: 2, kind: 'tv' },
};
const VARIANTS = [
  ['film', 'Film-Player heute', 'Referenz'],
  ['today', 'Live-TV heute', 'wie gebaut'],
  ['a', 'Variante A: Gleicher Rahmen', 'Vorschlag'],
  ['b', 'Variante B: Nur Feinschliff', 'Vorschlag'],
];
const STATES = [
  ['live', 'Eingeblendet, live'],
  ['behind', 'Pausiert, hinter Live'],
  ['hidden', 'Ausgeblendet'],
  ['list', 'Senderliste offen'],
];

/* What changes against today, per device (two or three lines each). */
const LEGEND = {
  web: {
    today: 'Heute: alles in einem Block unten, mit weichem Verlauf über die ganze Höhe. Knöpfe teils mit Rahmen und dunklem Grund, teils ohne.',
    a: ['Oben «Zurück», Sender und laufende Sendung, wo der Film Titel und Jahr zeigt; unten der Verlauf der Sendung an der Stelle der Zeitleiste (Beginn, Ende, nicht ziehbar) und eine Knopfreihe wie beim Film.', '«Zu Live» und «Pausiert» stehen über dem Verlauf, rechts dort, wo der Film «Intro überspringen» zeigt. Ein- und Ausblenden wie beim Film: oben nach oben, unten nach unten.', 'Bei offener Senderliste tritt der Rahmen zurück.'],
    b: ['Der Block unten bleibt. Neu: der Verlauf des Films (dicht hinter der Schrift, klar erst zum Bild hin), Knöpfe ohne Rahmen wie beim Film, Sendername in der Grösse des Filmtitels.', '«Zu Live» bekommt die Form von «Intro überspringen». Ausblenden nach unten wie beim Film.'],
  },
  webphone: {
    today: 'Heute gibt es keine Handy-Anordnung: Der Block bricht in mehrere Zeilen um und deckt das untere Bilddrittel.',
    a: ['Wie der Film am Handy: «Zurück» links, Ton, Senderliste und Programmführer als Symbole rechts, Sender und Sendung darunter.', 'Vorheriger Sender, Pause, nächster Sender gross in der Bildmitte, wo der Film springt und pausiert. Unten der Verlauf der Sendung.'],
    b: ['Der Block bleibt unten. Senderliste und Programmführer werden Symbole, damit alle Knöpfe in eine Zeile passen.', 'Verlauf, Schriftgrössen und Ausblenden wie beim Film.'],
  },
  phonep: {
    today: 'Heute: Bild oben, darunter die Senderliste. Die Knöpfe liegen auf runden dunklen Gründen; Ein- und Ausblenden ohne Übergang.',
    a: ['Das Bild oben bekommt den Rahmen des Film-Players: Titelzeile oben, Senderwechsel und Pause in der Mitte, unten der Verlauf mit Beginn und Ende.', 'Die Senderliste bleibt darunter. Weil das Ausblenden weich wird, behält das Bild seine Höhe und die Liste springt nicht mehr.'],
    b: ['Aufbau wie heute; Knöpfe ohne runden Grund, Pause im dunklen Kreis des Films, Senderwechsel in der Grösse der Sprungknöpfe.', 'Verlauf und weiches Ausblenden wie beim Film.'],
  },
  phonel: {
    today: 'Heute: Knöpfe auf runden dunklen Gründen, Senderwechsel ganz links und rechts, Pause in der Mitte; Ein- und Ausblenden ohne Übergang.',
    a: ['Aufbau des Film-Players: Titelzeile oben, drei grosse Knöpfe in der Mitte, unten der Verlauf (Beginn und Ende statt Zeitcode) und «Tonspur», «Senderliste», «Programmführer» als Werkzeuge wie «Ton» und «Untertitel» beim Film.', '«Zu Live» an der Stelle von «Intro überspringen».'],
    b: ['Aufbau wie heute; Knöpfe, Pause-Kreis, Verlauf und Ausblenden wie beim Film. «Zu Live» in der Form von «Intro überspringen».'],
  },
  tv: {
    today: 'Heute: Einblendung unten links direkt auf dem Bild, ohne Verlauf, ohne Uhr, erscheint und verschwindet ohne Übergang.',
    a: ['Wie der Film: oben Sender und Sendung mit Uhr und «Endet um», unten Pause-Zustand, Verlauf mit Beginn und Ende und die nächste Sendung, wo der Film seine Knöpfe hat.', 'Keine Knöpfe; alle Tasten bleiben, wie sie sind. Weiches Ein- und Ausblenden wie beim Film.'],
    b: ['Der Block bleibt unten links. Neu: der untere Verlauf des Films, Sendername in der Grösse des Filmtitels, weiches Ein- und Ausblenden. Keine Uhr.'],
  },
};

/* ---------- reading and writing the address ---------- */

function readHash() {
  const q = new URLSearchParams(location.hash.slice(1));
  if (DEVICES[q.get('d')]) S.device = q.get('d');
  if (['grid', 'single'].includes(q.get('v'))) S.view = q.get('v');
  if (VARIANTS.some(([k]) => k === q.get('x'))) S.variant = q.get('x');
  S.fullscreen = q.get('fs') === '1';
  setState(q.get('s') || 'live', false);
}
function writeHash() {
  const q = new URLSearchParams({ d: S.device, s: currentState() || 'eigen', v: S.view, x: S.variant });
  if (S.fullscreen) q.set('fs', '1');
  history.replaceState(null, '', `#${q}`);
}

function setState(name, draw = true) {
  if (name === 'list' && !listAllowed()) name = 'live';
  Object.assign(S, { overlay: true, paused: false, behind: false, list: false });
  if (name === 'behind') Object.assign(S, { paused: true, behind: true });
  if (name === 'hidden') S.overlay = false;
  if (name === 'list') S.list = true;
  if (draw) render();
}
function currentState() {
  if (S.list) return 'list';
  if (S.paused && S.behind) return 'behind';
  if (!S.overlay && !S.paused && !S.behind) return 'hidden';
  if (S.overlay && !S.paused && !S.behind) return 'live';
  return null;
}
const listAllowed = () => S.device !== 'tv' && S.device !== 'phonep';

/* ---------- drawing ---------- */

function screen(variant) {
  const d = DEVICES[S.device];
  if (d.kind === 'web') return `<div class="ws sh-screen" style="width:${d.w}px;height:${d.h}px">${webScreen(variant, false)}</div>`;
  if (d.kind === 'webphone') return `<div class="ws sh-screen" data-phone style="width:${d.w}px;height:${d.h}px">${webScreen(variant, true)}</div>`;
  if (d.kind === 'phone') return `<div class="ps sh-screen" style="width:${d.w}px;height:${d.h}px">${phoneScreen(variant, S.device === 'phonel')}</div>`;
  return `<div class="ts sh-screen" style="width:${d.w}px;height:${d.h}px">${tvScreen(variant)}</div>`;
}

/* The device around the screen: a browser window, a phone, a TV with its stand. */
function device(variant) {
  const d = DEVICES[S.device];
  const sc = screen(variant);
  if (d.kind === 'web') return `<div class="dev dev-web"><div class="dev-bar"><i></i><i></i><i></i><span>${variant === 'film' ? 'slouchcat.example/play/tenzing' : d.url}</span></div>${sc}</div>`;
  if (d.kind === 'webphone') return `<div class="dev dev-phone"><div class="dev-addr"><span>${variant === 'film' ? 'slouchcat.example/play/tenzing' : d.url}</span></div>${sc}</div>`;
  if (d.kind === 'phone') return `<div class="dev dev-phone ${S.device === 'phonel' ? 'is-land' : ''}">${sc}</div>`;
  return `<div class="dev dev-tv"><div class="dev-bezel">${sc}</div><div class="dev-stand"><i></i></div></div>`;
}

function cell(key, name, kind) {
  const notes = {
    film: S.list ? 'Der Film-Player hat keine Senderliste; er steht hier zum Vergleich ohne sie.' : '',
  };
  return `<figure class="sh-cell" data-variant="${key}">
    <figcaption><b>${name}</b><span>${kind}</span></figcaption>
    <div class="sh-fit"><div class="sh-scale">${device(key)}</div></div>
    ${notes[key] ? `<p class="sh-cellnote">${notes[key]}</p>` : ''}
  </figure>`;
}

function render() {
  const d = DEVICES[S.device];
  const compare = document.getElementById('compare');
  const shown = S.view === 'grid' ? VARIANTS : VARIANTS.filter(([k]) => k === S.variant);
  compare.dataset.view = S.view;
  compare.style.setProperty('--cols', S.view === 'grid' ? d.cols : 1);
  compare.innerHTML = shown.map(([k, n, kind]) => cell(k, n, kind)).join('');
  drawBar();
  drawLegend();
  fit();
  writeHash();
}

/* Only the overlay changed: switch its class, so each variant fades the way it would. */
function applyOverlay() {
  document.querySelectorAll('#compare [data-ov]').forEach((el) => {
    const hide = !shownNow() || (el.dataset.list === 'hide' && S.list);
    el.classList.toggle(el.dataset.ov, hide);
  });
  drawBar();
  writeHash();
}

function fit() {
  const d = DEVICES[S.device];
  const head = document.getElementById('bar').offsetHeight;
  const maxH = S.view === 'grid' ? (d.cols === 4 ? window.innerHeight - head - 120 : (window.innerHeight - head - 140) / 2 + 80) : window.innerHeight - head - 110;
  document.querySelectorAll('.sh-cell').forEach((c) => {
    const box = c.querySelector('.sh-fit');
    const dev = c.querySelector('.dev');
    const w = dev.offsetWidth;
    const h = dev.offsetHeight;
    const s = Math.min(box.clientWidth / w, Math.max(160, maxH) / h, 1);
    c.querySelector('.sh-scale').style.transform = `translateX(-50%) scale(${s})`;
    box.style.height = `${Math.ceil(h * s)}px`;
    box.style.setProperty('--w', `${Math.ceil(w * s)}px`);
  });
}

/* ---------- the bar ---------- */

function seg(group, items, value, label) {
  return `<div class="sh-seg" role="group" aria-label="${label}">${items.map(([k, n, off]) => `<button type="button" data-${group}="${k}" aria-pressed="${k === value}" ${off ? 'disabled' : ''}>${n}</button>`).join('')}</div>`;
}

function drawBar() {
  const web = S.device === 'web' || S.device === 'webphone';
  document.getElementById('controls').innerHTML = `
    <div class="sh-row">
      <span class="sh-lab">Gerät</span>${seg('device', Object.entries(DEVICES).map(([k, d]) => [k, d.label]), S.device, 'Gerät')}
    </div>
    <div class="sh-row">
      <span class="sh-lab">Zustand</span>${seg('state', STATES.map(([k, n]) => [k, n, k === 'list' && !listAllowed()]), currentState(), 'Zustand')}
      <button type="button" class="sh-btn" data-tool="demo" title="Blendet ein, nach einer Sekunde aus und wieder ein">Ein- und Ausblenden zeigen</button>
    </div>
    <div class="sh-row">
      <span class="sh-lab">Ansicht</span>${seg('view', [['grid', 'Alle vier nebeneinander'], ['single', 'Einzeln mit Umschalter']], S.view, 'Ansicht')}
      ${S.view === 'single' ? seg('variant', VARIANTS.map(([k, n], i) => [k, `${i + 1} ${n.replace('Variante ', '')}`]), S.variant, 'Variante') : ''}
      ${web ? `<button type="button" class="sh-btn sh-toggle" data-tool="fullscreen" aria-pressed="${S.fullscreen}">Vollbild-Knopf in A</button>` : ''}
    </div>`;
}

function drawLegend() {
  const L = LEGEND[S.device];
  const lines = (arr) => arr.map((t) => `<li>${esc(t)}</li>`).join('');
  document.getElementById('legend').innerHTML = `
    <h2>Was sich gegenüber heute ändert: ${DEVICES[S.device].label}</h2>
    <p class="sh-today">${esc(L.today)}</p>
    <div class="sh-legcols">
      <section><h3>Variante A: Gleicher Rahmen</h3><ul>${lines(L.a)}</ul><p class="sh-gives"><b>Gibt auf:</b> den einen Block unten, der heute alles an einem Ort zeigt; Sender und Programm stehen getrennt oben und unten.</p></section>
      <section><h3>Variante B: Nur Feinschliff</h3><ul>${lines(L.b)}</ul><p class="sh-gives"><b>Gibt auf:</b> die gleiche Anordnung wie beim Film; wer vom Film kommt, sucht Titel, Zeitleiste und Knöpfe an anderer Stelle.</p></section>
    </div>
    <p class="sh-same"><b>Derselbe Baustein</b> (die dritte Antwort) sähe aus wie A und unterscheidet sich nur im Code; darum ist er nicht gezeichnet.</p>`;
}

/* ---------- input ---------- */

function step(by) {
  S.ch = (S.ch + by + CHANNELS.length) % CHANNELS.length;
  Object.assign(S, { overlay: true, paused: false, behind: false });
  render();
}

const ACTIONS = {
  pause() {
    S.paused = !S.paused;
    if (S.paused) S.behind = true;
    S.overlay = true;
    render();
  },
  toLive() { Object.assign(S, { paused: false, behind: false, overlay: true }); render(); },
  prev() { step(-1); },
  next() { step(1); },
  openList() { if (listAllowed()) { S.list = true; render(); } },
  closeList() { S.list = false; render(); },
  watch(el) { S.ch = Number(el.dataset.i); Object.assign(S, { list: false, overlay: true, paused: false, behind: false }); render(); },
  none() {},
};

let demoTimers = [];
function demo() {
  demoTimers.forEach(clearTimeout);
  Object.assign(S, { overlay: true, paused: false, list: false });
  render();
  demoTimers = [
    setTimeout(() => { S.overlay = false; applyOverlay(); }, 900),
    setTimeout(() => { S.overlay = true; applyOverlay(); }, 2400),
  ];
}

document.addEventListener('click', (ev) => {
  const t = ev.target.closest('button, [data-act]');
  if (t?.dataset.device) { S.device = t.dataset.device; if (!listAllowed()) S.list = false; render(); return; }
  if (t?.dataset.toolDevice) { S.device = t.dataset.toolDevice; render(); return; }
  if (t?.dataset.state) { setState(t.dataset.state); return; }
  if (t?.dataset.view) { S.view = t.dataset.view; render(); return; }
  if (t?.dataset.variant) { S.variant = t.dataset.variant; render(); return; }
  if (t?.dataset.tool === 'fullscreen') { S.fullscreen = !S.fullscreen; render(); return; }
  if (t?.dataset.tool === 'demo') { demo(); return; }
  if (t?.dataset.act && t.closest('#compare')) { ev.preventDefault(); ACTIONS[t.dataset.act]?.(t); return; }
  // A tap on the picture shows or hides the overlay (not while paused: it stays then).
  const scr = ev.target.closest('.sh-screen');
  if (scr && !ev.target.closest('.lt-layer, .p-panel, .p-list, .p-note')) {
    S.overlay = !shownNow();
    if (S.paused) S.overlay = true;
    applyOverlay();
  }
});

/* Arrow keys move inside a group of the bar; 1 to 4 switch the variant (in «Einzeln»). */
document.addEventListener('keydown', (ev) => {
  const g = ev.target.closest?.('.sh-seg');
  if (g && (ev.key === 'ArrowLeft' || ev.key === 'ArrowRight')) {
    const bs = [...g.querySelectorAll('button:not(:disabled)')];
    const i = bs.indexOf(ev.target);
    const n = bs[(i + (ev.key === 'ArrowRight' ? 1 : -1) + bs.length) % bs.length];
    ev.preventDefault();
    n.focus();
    n.click();
    return;
  }
  if (ev.target.matches?.('input, textarea')) return;
  const k = Number(ev.key);
  if (k >= 1 && k <= 4 && !ev.altKey && !ev.ctrlKey && !ev.metaKey) {
    S.variant = VARIANTS[k - 1][0];
    if (S.view !== 'single') S.view = 'single';
    render();
  }
});

/* After a redraw the focused switch is new: put the focus back on its successor. */
const keepFocus = (fn) => (...args) => {
  const a = document.activeElement;
  const key = a && a.closest('#controls') ? Object.entries(a.dataset)[0] : null;
  fn(...args);
  if (key) document.querySelector(`#controls [data-${key[0].replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`)}="${key[1]}"]`)?.focus();
};
window.render = keepFocus(render);

window.addEventListener('resize', fit);
window.addEventListener('hashchange', () => { readHash(); render(); });
readHash();
render();
