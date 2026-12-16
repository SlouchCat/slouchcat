/* The frame: the mockup bar (screens, Datenstand, reset), the administration's header and side
   navigation, the page «Fernsehen» with its area tabs and lasting messages, the routes, the start. */
'use strict';

S = freshState('heute');

function say(text) {
  const el = document.getElementById('status');
  el.textContent = '';
  setTimeout(() => { el.textContent = text; }, 30);
}

const TABS = [
  ['uebersicht', 'Übersicht', '#/uebersicht'], ['quellen', 'Quellen', '#/quellen'], ['sender', 'Sender', '#/sender'],
  ['gruppen', 'Gruppen', '#/gruppen'], ['programm', 'Programmdaten', '#/programmdaten'], ['einstellungen', 'Einstellungen', '#/einstellungen'],
];

function tvPage(tab, content, { crumb = '' } = {}) {
  const nMine = mine().length;
  const sugg = mine().filter((c) => c.guide === 'suggest').length;
  const counts = { sender: nf(nMine), gruppen: nf(S.vgroups.length) };
  return `<div class="page">
    <header class="phead">
      <h1 id="page-title" tabindex="-1" data-fid="page-title">Fernsehen</h1>
      <p class="intro">Quellen, Sender, Gruppen und Programmdaten für alle Profile.</p>
    </header>
    <nav class="tabs" aria-label="Bereiche von Fernsehen"><ul>${TABS.map(([k, t, h]) => `<li><a href="${h}" class="tab" data-fid="tab-${k}"${k === tab ? ' aria-current="page"' : ''}>${t}${counts[k] ? `<span class="count">${counts[k]}</span>` : ''}${k === 'programm' && sugg ? `<span class="pill warn">${nf(sugg)}</span>` : ''}</a></li>`).join('')}</ul></nav>
    ${crumb}
    ${alertsBox()}
    <div class="tabbody">${content}</div>
  </div>`;
}

ROUTES.push(
  [/^\/sender$/, () => tvPage('sender', senderPage())],
  [/^\/quellen$/, () => tvPage('quellen', quellenPage())],
  [/^\/liste\/(\w+)$/, (m) => (S.offers[m[1]] ? tvPage('quellen', listPage(m[1]), {
    crumb: `<p class="crumb"><a href="#/quellen" data-fid="crumb">Quellen</a> <span aria-hidden="true">›</span> Senderliste</p>`,
  }) : tvPage('quellen', quellenPage()))],
  [/^\/neu-(gross|klein)$/, (m) => {
    setTimeout(() => {
      history.replaceState(null, '', '#/quellen');
      drawChrome();
      const id = m[1] === 'gross' ? 'sued' : 'gast';
      if (S.sources.some((s) => s.id === id)) { notify('warn', 'Diese Quelle gibt es im Mockup schon.', '«Mockup zurücksetzen» oben stellt den Anfang wieder her.'); render(); }
      else if (!dlg.open) (m[1] === 'gross' ? ACT.addBig : ACT.addSmallSrc)();
    }, 0);
    return tvPage('quellen', quellenPage());
  }],
  [/^\/gruppen$/, () => tvPage('gruppen', gruppenPage())],
  [/^\/programmdaten$/, () => tvPage('programm', programmPage())],
  [/^\/uebersicht$/, () => tvPage('uebersicht', `${prepStrip()}<section class="card"><p>Die Übersicht bleibt, wie sie gebaut ist (Zustand der Quellen, Zuschauer, Probleme). Neu ist nur der Hinweis «Unterwegs» oben, wenn der Server für Sender, die neu im Angebot sind, noch Logos oder Programmdaten holt.</p></section>`)],
  [/^\/einstellungen$/, () => tvPage('einstellungen', '<section class="card"><p>Die Einstellungen bleiben, wie sie gebaut sind. Nicht Teil dieses Mockups.</p></section>')],
);

/* ---------- mockup bar, header, side navigation ---------- */
function drawChrome() {
  const h = location.hash || '#/sender';
  const screens = [['#/quellen', 'Quellen'], ['#/liste/nord', 'Senderliste'], ['#/neu-gross', 'Neue Quelle: gross'], ['#/neu-klein', 'Neue Quelle: klein'], ['#/sender', 'Sender'], ['#/gruppen', 'Gruppen'], ['#/programmdaten', 'Programmdaten']];
  document.getElementById('mb-screens').innerHTML = screens.map(([href, t]) => `<a href="${href}" class="mbl" data-fid="mb-${t}"${h === href || (href === '#/liste/nord' && h.startsWith('#/liste')) ? ' aria-current="page"' : ''}>${t}</a>`).join('');
  document.getElementById('mb-stand').innerHTML = [['heute', 'Heute: alles hereingekommen'], ['auf', 'Mit Senderliste: aufgeräumt']].map(([v, t]) => `<button type="button" aria-pressed="${S.stand === v}" data-act="mbStand" data-v="${v}" data-fid="mb-s-${v}">${t}</button>`).join('');
}
function afterRender() { applyRove(); }

ACT.mbStand = (d) => {
  S = freshState(d.v);
  resetUi();
  render();
  say(d.v === 'heute' ? 'Datenstand: heute, alles hereingekommen.' : 'Datenstand: mit Senderliste, aufgeräumt.');
};
ACT.mbReset = () => {
  S = freshState(S.stand);
  resetUi();
  render();
  toast('Mockup zurückgesetzt.');
};
function resetUi() {
  ui.sd = sdFresh();
  ui.of = ofFresh('nord');
  ui.gr = grFresh();
  ui.open = {};
  ui.rove = {};
  ui.cx = {};
  filterCache.clear();
}
ACT.navToggle = (d, el) => {
  const nav = document.getElementById('sidenav');
  const open = nav.classList.toggle('is-open');
  el.setAttribute('aria-expanded', String(open));
};
ACT.sideEntry = (d) => toast(`«${esc(d.t)}» gehört nicht zu diesem Mockup.`);

document.body.insertAdjacentHTML('afterbegin', `
<div id="mockbar">
  <div class="mbt"><span class="mk">Mockup</span><b>Senderverwaltung für grosse Quellen</b><span class="mbs">Konzept 31 · erfundene Daten · <a href="NOTIZEN.md">Notizen</a></span></div>
  <nav class="mbrow" aria-label="Bildschirme des Mockups"><span class="mbl-lab">Bildschirm</span><span id="mb-screens" class="mbls"></span></nav>
  <div class="mbrow"><span class="mbl-lab">Datenstand</span><span class="seg mbseg" id="mb-stand" role="group" aria-label="Datenstand"></span>
    <button type="button" class="btn ghost sm" data-act="mbReset" data-fid="mb-reset">Mockup zurücksetzen</button></div>
</div>
<div class="app">
  <header class="apphead">
    <button type="button" class="btn ghost icon navbtn" aria-expanded="false" aria-controls="sidenav" aria-label="Menü der Verwaltung" data-act="navToggle" data-fid="navbtn">${icon('menu', 20)}</button>
    <span class="brand">Slouchcat</span><span class="brand2">Verwaltung</span>
    <span class="who" aria-hidden="true">M</span>
  </header>
  <nav class="sidenav" id="sidenav" aria-label="Verwaltung">
    <p class="navband">Medien</p>
    <ul>${['Bibliotheken', 'Metadaten', 'Radio', 'Podcasts'].map((t) => `<li><button type="button" class="entry" data-act="sideEntry" data-t="${t}" data-fid="side-${t}">${t}</button></li>`).join('')}
      <li><a class="entry" href="#/sender" aria-current="page" data-fid="side-tv">${icon('tv', 16)}Fernsehen</a></li></ul>
    <p class="navband">Menschen</p>
    <ul>${['Konten', 'Geräte'].map((t) => `<li><button type="button" class="entry" data-act="sideEntry" data-t="${t}" data-fid="side-${t}">${t}</button></li>`).join('')}</ul>
    <p class="navband">System</p>
    <ul>${['Hintergrundjobs', 'Sicherung'].map((t) => `<li><button type="button" class="entry" data-act="sideEntry" data-t="${t}" data-fid="side-${t}">${t}</button></li>`).join('')}</ul>
  </nav>
  <main id="main" class="content"></main>
</div>
<div id="toasts" aria-live="polite"></div>
<div id="status" class="sr" role="status" aria-live="polite"></div>`);
document.body.append(dlg);

setInterval(prepTick, 700);
render();
