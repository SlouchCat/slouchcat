/* The frame: the mockup bar (screens, Variante A/B, Datenstand), the administration's header and
   side navigation, the page «Fernsehen» with its area tabs, the routes and the start. */
'use strict';

S = freshState('heute');
S.variant = 'A';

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
      <h1 id="page-title" tabindex="-1">Fernsehen</h1>
      <p class="intro">Quellen, Sender, Gruppen und Programmdaten für alle Profile.</p>
    </header>
    <nav class="tabs" aria-label="Bereiche von Fernsehen"><ul>${TABS.map(([k, t, h]) => `<li><a href="${h}" class="tab" data-fid="tab-${k}"${k === tab ? ' aria-current="page"' : ''}>${t}${counts[k] ? `<span class="count">${counts[k]}</span>` : ''}${k === 'programm' && sugg ? `<span class="pill warn">${nf(sugg)}</span>` : ''}</a></li>`).join('')}</ul></nav>
    ${crumb}
    <div class="tabbody">${content}</div>
  </div>`;
}

ROUTES.push(
  [/^\/sender$/, () => tvPage('sender', senderPage())],
  [/^\/quellen$/, () => tvPage('quellen', quellenPage())],
  [/^\/angebot\/(\w+)$/, (m) => (S.offers[m[1]] ? tvPage('quellen', angebotPage(m[1]), {
    crumb: `<p class="crumb"><a href="#/quellen" data-fid="crumb">Quellen</a> <span aria-hidden="true">›</span> Angebot</p>`,
  }) : tvPage('quellen', quellenPage()))],
  [/^\/erste-wahl$/, () => {
    setTimeout(() => {
      history.replaceState(null, '', '#/quellen');
      drawChrome();
      if (S.sources.some((s) => s.id === 'sued')) { toast('«Anbieter Süd» ist schon hinzugefügt. «Mockup zurücksetzen» stellt den Anfang wieder her.'); go('#/angebot/sued'); }
      else if (!dlg.open) ACT.addSource();
    }, 0);
    return tvPage('quellen', quellenPage());
  }],
  [/^\/gruppen$/, () => tvPage('gruppen', gruppenPage())],
  [/^\/programmdaten$/, () => tvPage('programm', programmPage())],
  [/^\/uebersicht$/, () => tvPage('uebersicht', `${prepStrip()}<section class="card"><p>Die Übersicht bleibt, wie sie gebaut ist (Zustand der Quellen, Zuschauer, Probleme). Neu ist nur der Hinweis «Unterwegs» oben, wenn der Server für übernommene Sender noch Logos oder Programmdaten holt.</p></section>`)],
  [/^\/einstellungen$/, () => tvPage('einstellungen', '<section class="card"><p>Die Einstellungen bleiben, wie sie gebaut sind. Nicht Teil dieses Mockups.</p></section>')],
);

/* ---------- mockup bar, header, side navigation ---------- */
function drawChrome() {
  const h = location.hash || '#/sender';
  const screens = [['#/quellen', 'Quellen'], ['#/angebot/nord', 'Angebot'], ['#/erste-wahl', 'Erste Wahl'], ['#/sender', 'Sender'], ['#/gruppen', 'Gruppen'], ['#/programmdaten', 'Programmdaten']];
  document.getElementById('mb-screens').innerHTML = screens.map(([href, t]) => `<a href="${href}" class="mbl" data-fid="mb-${t}"${h === href || (href === '#/angebot/nord' && h.startsWith('#/angebot')) ? ' aria-current="page"' : ''}>${t}</a>`).join('');
  document.getElementById('mb-variant').innerHTML = ['A', 'B'].map((v) => `<button type="button" aria-pressed="${S.variant === v}" data-act="mbVariant" data-v="${v}" data-fid="mb-v-${v}">Variante ${v}${v === 'A' ? ' (Empfehlung)' : ''}</button>`).join('');
  document.getElementById('mb-stand').innerHTML = [['heute', 'Heute: alles hereingekommen'], ['auf', 'Mit Angebot: aufgeräumt']].map(([v, t]) => `<button type="button" aria-pressed="${S.stand === v}" data-act="mbStand" data-v="${v}" data-fid="mb-s-${v}">${t}</button>`).join('');
}
function afterRender() { applyRove(); }

ACT.mbVariant = (d) => {
  S.variant = d.v;
  render();
  toast(`Variante ${d.v}: ${d.v === 'A' ? 'Nach dem Hinzufügen öffnet sich das Angebot der neuen Quelle.' : 'Die erste Wahl steht als zweiter Schritt im Dialog «Quelle hinzufügen».'} Zum Ausprobieren: «Erste Wahl».`);
};
ACT.mbStand = (d) => {
  const v = S.variant;
  S = freshState(d.v);
  S.variant = v;
  resetUi();
  render();
  say(d.v === 'heute' ? 'Datenstand: heute, alles hereingekommen.' : 'Datenstand: mit Angebot, aufgeräumt.');
};
ACT.mbReset = () => {
  const v = S.variant;
  const st = S.stand;
  S = freshState(st);
  S.variant = v;
  resetUi();
  render();
  toast('Mockup zurückgesetzt.');
};
function resetUi() {
  ui.sd = { q: '', f: {}, fq: {}, fall: {}, page: 1, size: 50, sort: 'number', sel: newSel(), narrowOpen: false, lastIdx: null };
  ui.of = ofFresh('nord');
  ui.gr = { q: '', origin: '', show: 'all', page: 1, size: 50, sel: newSel() };
  ui.open = {};
  ui.rove = {};
  suedPreview = null;
  filterCache = { key: '', res: null };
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
  <div class="mbrow"><span class="mbl-lab">Erste Wahl</span><span class="seg mbseg" id="mb-variant" role="group" aria-label="Variante der ersten Wahl"></span>
    <span class="mbl-lab">Datenstand</span><span class="seg mbseg" id="mb-stand" role="group" aria-label="Datenstand"></span>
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
