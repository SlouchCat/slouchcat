/* Rahmen der Ergänzung: Ansichten mit fester Adresse (#gerät/name), Geräterahmen wie V3, Dialoge mit Fokusfalle,
   Rückgabe des Fokus an den Auslöser, räumlicher Fokus auf Android TV, Übersicht aller Ansichten (#uebersicht). */
(function (SC) {
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const esc = SC.esc;
  SC.$ = $; SC.$$ = $$;
  SC.VIEWS = [];
  SC.view = (v) => SC.VIEWS.push(v);
  SC.ACT = {};
  const S = SC.state = { device: 'web', view: null, profile: SC.MAIN, v: {}, noFolder: false };

  SC.isMain = () => S.profile === SC.MAIN;
  // Ob ein Profil ändern darf, sagt im Produkt `canEdit` aus dem Server; das Mockup ahmt es nur nach (Regel 12).
  SC.can = (x) => !!x && (x.creator === S.profile || x.by === S.profile || SC.isMain());
  SC.hasTv = () => S.profile !== 'Ohne TV';
  // Sichtbarkeit nach Alter entscheidet im Produkt der Server (9.3); das Mockup zeigt nur das Ergebnis.
  SC.visible = (x) => S.profile !== 'Kinderprofil' || (x && x.rating === 'ab 0');
  SC.visibleItems = () => SC.ITEMS.filter(SC.visible);

  // Beispieldaten bei jedem Wechsel der Ansicht zurücksetzen, damit jede Adresse denselben Stand zeigt.
  const KEYS = ['GUIDE', 'ITEMS', 'ACTIVE', 'WAITING', 'PLANNED', 'RULES', 'ACCOUNTS'];
  const pristine = JSON.stringify(KEYS.map((k) => SC[k]));
  const resetData = () => JSON.parse(pristine).forEach((d, i) => (SC[KEYS[i]] = d));

  // ---------- Navigation je Gerät ----------
  // Web: Seitenleiste wie V3; «Aufnahmen» in «Meine Medien» direkt nach «Fernsehen», vor «Radio»;
  // nur mit Fernsehrecht und festgelegtem Aufnahmeordner.
  const NAV = [['Start', 'home'], ['Suche', 'search'], ['Merkliste', 'bookmark'], ['Gesehen', 'check'], ['MEINE MEDIEN'], ['Filme', 'film'], ['Serien', 'film'],
    ['Hörbücher', 'layers'], ['Podcasts', 'radio'], ['Dokus', 'film'], ['Fernsehen', 'tv', 'tv'], ['Aufnahmen', 'rec', 'rec'], ['Radio', 'radio'], ['KONTO'],
    ['Einstellungen', 'settings'], ['Profile', 'users']];
  const ADMIN = [['VERWALTUNG'], ['Fernsehen', 'settings', 'admin'], ['Statistiken', 'chart', 'stats']];
  // TV: Leiste der vorhandenen TV-Shell (Start, Suche; Medien; Wünsche, Einstellungen), nur Zeichen. Keine Verwaltung, keine Statistik (E-M7).
  const TVNAV = [['Start', 'home'], ['Suche', 'search'], ['Filme', 'film'], ['Serien', 'film'], ['Fernsehen', 'tv', 'tv'], ['Aufnahmen', 'rec', 'rec'], ['Radio', 'radio'],
    ['Wünsche', 'wish'], ['Einstellungen', 'settings']];
  const TARGET = {
    web: { tv: 'web/fernsehen', rec: 'web/aufnahmen-fertig', admin: 'web/verwaltung', stats: 'web/statistik' },
    tv: { tv: 'tv/fernsehen', rec: 'tv/aufnahmen' },
  };
  const navAllowed = (k) => !((k === 'tv' || k === 'rec') && !SC.hasTv()) && !(k === 'rec' && S.noFolder);

  function sideNav(device, active) {
    let items = (device === 'tv' ? TVNAV : NAV).filter(([, , k]) => navAllowed(k) && (!S.view?.navFilter || S.view.navFilter(k)));
    if (device === 'web' && SC.isMain()) items = items.concat(ADMIN);
    const brand = '<div class="brand"><span class="wordmark"><i></i><span>Slouchcat</span></span></div>';
    const user = '<div class="userbox flex"><span class="avatar">' + esc(S.profile[0]) + '</span><div class="grow"><b>' + esc(S.profile) + '</b><br><small>' + (SC.isMain() ? 'Hauptprofil · Verwaltung' : 'Profil') + '</small></div></div>';
    return brand + user + '<nav aria-label="Hauptnavigation">' + items.map(([label, ic, key]) => {
      if (!ic) return '<div class="navlabel">' + label + '</div>';
      const target = key && TARGET[device]?.[key];
      const on = key && key === active;
      return '<button type="button" title="' + label + '" class="nav' + (on ? ' active' : '') + '"' + (on ? ' aria-current="page"' : '') +
        ' data-act="' + (target ? 'go' : 'outside') + '" data-arg="' + (target || '') + '">' + SC.icon(ic) + '<span>' + label + '</span></button>';
    }).join('') + '</nav>';
  }
  SC.topBar = (v) => topBar(v);
  const topBar = (v) => {
    // Handy im Fernsehen: Zurück führt dorthin, woher das Fernsehen geöffnet wurde (14.8 [A]).
    const back = v.device === 'handy' && !v.appBar && !v.wide && SC.hasTv() ? '<button type="button" class="btn icon ghost back-btn" data-act="outside" aria-label="Zurück" title="Zurück">' + SC.icon('arrow') + '</button>' : '';
    return '<header class="apphead">' + back + '<span class="mob-brand wordmark"><i></i>Slouchcat</span><div class="flex top-text">' + SC.icon('search') + ' Suche</div><div class="flex top-text">' + SC.icon('bell') + ' Benachrichtigungen</div><div class="flex"><span class="avatar">' + esc(S.profile[0]) + '</span><span class="head-profile">' + esc(S.profile) + '</span></div></header>';
  };
  // Handy: innerhalb des Fernsehens die Leiste «Fernsehen», «Programm», «Aufnahmen» an der Stelle der Unterleiste der App (E-M2).
  // Ab 700 dp steht dieselbe Leiste als Seitenspalte (Vorschlag der Ergänzung, 14.8 [A]).
  SC.phoneNav = (...x) => phoneNav(...x);
  function phoneNav(active, appBar, rail) {
    if (appBar || !SC.hasTv()) {
      return '<nav class="phone-nav app-bar" aria-label="Hauptnavigation der App">' + [['Start', 'home'], ['Suche', 'search'], ['Downloads', 'download'], ['Wünsche', 'wish'], ['Mehr', 'dots']]
        .map(([t, i]) => '<button type="button" class="' + (active === t ? 'on' : '') + '"' + (active === t ? ' aria-current="page"' : '') + ' data-act="outside">' + SC.icon(i) + t + '</button>').join('') + '</nav>';
    }
    const items = [['Fernsehen', 'tv', 'tv', 'handy/fernsehen'], ['Programm', 'grid', 'guide', 'handy/programm'], ['Aufnahmen', 'rec', 'rec', 'handy/aufnahmen']].filter(([, , k]) => navAllowed(k));
    return '<nav class="phone-nav' + (rail ? ' tv-rail' : '') + '" aria-label="Fernsehen">' +
      (rail ? '<button type="button" class="rail-back" data-act="outside">' + SC.icon('arrow') + 'Zurück</button>' : '') + items
      .map(([t, i, k, v]) => '<button type="button" class="' + (active === k ? 'on' : '') + '"' + (active === k ? ' aria-current="page"' : '') + ' data-act="go" data-arg="' + (rail && k === 'tv' ? 'handy/breit-fernsehen' : v) + '">' + SC.icon(i) + t + '</button>').join('') + '</nav>';
  }

  // ---------- Darstellung ----------
  const DEVNAME = { web: 'Web', handy: 'Handy', tv: 'Android TV' };
  function render() {
    const v = S.view;
    if (v.overview) return renderOverview();
    S.device = v.device;
    document.title = v.num + ' ' + v.label + ' · Ergänzung K32';
    renderDemo();
    renderList();
    const frame = $('#frame');
    frame.className = 'frame ' + (v.device === 'web' ? '' : v.device === 'handy' ? (v.wide ? 'preview-tablet' : 'preview-phone') : 'preview-tv');
    const blocked = v.admin && !SC.isMain() || v.needsTv !== false && !SC.hasTv() && !v.noTvOk;
    const content = blocked
      ? SC.heading('Seite nicht gefunden') + SC.empty('Diese Seite gibt es nicht.', 'Vielleicht wurde sie entfernt, oder dieses Profil darf sie nicht sehen.', SC.btn('Zur Startseite', 'outside', 'primary'))
      : v.render(S.v);
    const chromeless = typeof v.chromeless === 'function' ? v.chromeless() : v.chromeless;
    if (chromeless) {
      frame.innerHTML = '<div class="shell bare"><div class="app"><main class="content" id="content">' + content + '</main></div></div>';
    } else if (v.wide) {
      frame.innerHTML = '<div class="shell">' + (v.wideNav ? v.wideNav() : phoneNav(v.nav, v.appBar, true)) + '<div class="app">' + topBar(v) + '<main class="content" id="content">' + content + '</main></div></div>';
    } else {
      const navDevice = v.device === 'handy' ? 'web' : v.device;
      frame.innerHTML = '<div class="shell"><aside class="side" aria-label="Seitenleiste">' + sideNav(navDevice, v.nav) + '</aside><div class="app">' + topBar(v) +
        '<main class="content" id="content">' + content + '</main>' + (v.device === 'handy' ? phoneNav(v.nav, v.appBar) : '') + '</div></div>';
    }
    $('#viewtitle').innerHTML = '<span class="vnum">' + esc(v.num) + '</span><b>' + esc(v.label) + '</b><code>#' + esc(v.id) + '</code>';
    $('#origin').innerHTML = '<span class="origin-label">Herkunft</span>' + v.refs.split(';').map((r) => '<span class="origin-chip">' + esc(r.trim()) + '</span>').join('') +
      (v.req && v.req.length ? '<span class="origin-label">Mindestliste</span>' + v.req.map((n) => '<span class="origin-chip req">' + n + '</span>').join('') : '');
    $('#variants').innerHTML = v.variants ? '<span class="origin-label">Weiche: entschieden</span>' + v.variants.map(([k, t]) => '<a href="#' + v.id + '~' + k + '"' + (S.variant === k ? ' aria-current="true"' : '') + '><b>' + k + '</b> ' + esc(t) + SC.decisionMark(v, k) + '</a>').join('') +
      (v.changes ? '<p class="changes"><b>Was sich ändert:</b> ' + esc(v.changes) + '</p>' : '') : '';
    $('#variants').hidden = !v.variants;
    $('#keys').innerHTML = v.keys ? v.keys.map(([k, t]) => '<span><kbd>' + esc(k) + '</kbd>' + esc(t) + '</span>').join('') : '';
    $('#viewnote').innerHTML = '<details><summary>Was ist hier neu gegenüber V3? <span class="sum">' + esc(v.summary || '') + '</span></summary><p>' + v.note + '</p></details>';
    $('#viewtitle').hidden = $('#origin').hidden = $('#viewnote').hidden = false;
    $('#modal').innerHTML = '';
    $('#toast').innerHTML = '';
    $$('body > .pop, body > .menu').forEach((x) => x.remove());
    SC.overlays = [];
    if (v.after && !blocked) v.after(S.v);
    if (v.device === 'tv' && !SC.overlays.length) {
      const first = (v.focus && $(v.focus, frame)) || $('#content button:not(:disabled)', frame);
      first?.focus({ preventScroll: true });
    }
  }
  SC.rerender = () => { const key = document.activeElement?.dataset?.key; render(); if (key) $('[data-key="' + key + '"]')?.focus(); };

  function renderOverview() {
    document.title = 'Übersicht · Ergänzung K32';
    renderDemo(true);
    renderList();
    $('#viewtitle').hidden = $('#origin').hidden = $('#viewnote').hidden = $('#variants').hidden = true;
    $('#keys').innerHTML = '';
    const frame = $('#frame');
    frame.className = 'frame overview';
    frame.innerHTML = SC.overviewHtml ? SC.overviewHtml() : '';
    $('#modal').innerHTML = '';
    $('#toast').innerHTML = '';
    SC.overlays = [];
  }

  function renderDemo(overview) {
    const devs = [['web', 'monitor', 'Web'], ['handy', 'phone', 'Handy'], ['tv', 'tv', 'Android TV']];
    $('#demo').innerHTML = '<button type="button" class="btn sm viewlist-toggle" data-act="toggle-list" aria-controls="viewlist" aria-expanded="false">' + SC.icon('list') + 'Ansichten</button>' +
      '<a class="demo-title" href="#uebersicht">Slouchcat · Aufnahmen · <b>Ergänzung zu V3</b></a><div class="seg" role="group" aria-label="Gerät">' +
      devs.map(([d, i, t]) => '<button type="button" class="device ' + (!overview && S.device === d ? 'active' : '') + '" aria-pressed="' + (!overview && S.device === d) + '" data-act="device" data-arg="' + d + '">' + SC.icon(i) + t + '</button>').join('') +
      '</div><div class="flex"><label class="sr-only" for="profile">Vorschau-Profil</label><select id="profile"' + (overview ? ' disabled' : '') + '>' +
      SC.PROFILES.map((x) => '<option' + (S.profile === x ? ' selected' : '') + '>' + x + '</option>').join('') + '</select></div>';
    $('#profile').onchange = (e) => { S.profile = e.target.value; render(); SC.toast('Vorschau-Profil: ' + S.profile); };
  }
  function renderList() {
    const groups = {};
    for (const v of SC.VIEWS) if (!v.overview) ((groups[v.device] ||= {})[v.group] ||= []).push(v);
    $('#viewlist').innerHTML = '<a href="#uebersicht"' + (S.view?.overview ? ' aria-current="page"' : '') + ' class="ov-link">Übersicht aller Ansichten</a>' +
      Object.entries(groups).map(([d, gs]) => '<h2>' + DEVNAME[d] + ' · ' + Object.values(gs).flat().length + '</h2>' +
      Object.entries(gs).map(([g, vs]) => '<h3>' + esc(g) + '</h3>' + vs.map((v) => '<a href="#' + v.id + '"' + (v === S.view ? ' aria-current="page"' : '') + '><span class="vn">' + v.num + '</span>' + esc(v.label) + '</a>').join('')).join('')).join('');
  }

  function route() {
    const [id, variant] = (decodeURIComponent(location.hash.slice(1)) || 'uebersicht').split('~');
    const v = SC.VIEWS.find((x) => x.id === id) || SC.VIEWS[0];
    resetData();
    document.body.style.paddingBottom = "";
    S.view = v;
    S.v = JSON.parse(JSON.stringify(v.init || {}));
    S.variant = v.variants ? (v.variants.some((x) => x[0] === variant) ? variant : (v.decided ? v.decided[0] : v.variants[0][0])) : null;
    S.noFolder = !!v.noFolder;
    if (v.profile) S.profile = v.profile;
    else if (v.admin || !SC.hasTv()) S.profile = SC.MAIN;
    if (v.device !== 'tv') window.scrollTo(0, 0);
    render();
    $('#viewlist').classList.remove('open');
    $('#viewlist a[aria-current]')?.scrollIntoView({ block: 'nearest' });
  }
  SC.goto = (id) => { if (decodeURIComponent(location.hash.slice(1)) === id) route(); else location.hash = id; };

  // ---------- Überlagerungen: Dialog, Auswahl, Menü, Tafel, Seitenmenü (TV) ----------
  SC.overlays = [];
  function pushOverlay(el, trigger, modal) {
    const key = trigger?.dataset?.key || (trigger?.dataset?.act && trigger.dataset.arg != null ? '[data-act="' + trigger.dataset.act + '"][data-arg="' + trigger.dataset.arg + '"]' : null);
    const o = { el, trigger, modal, key };
    SC.overlays.push(o);
    return o;
  }
  SC.closeTop = () => {
    const o = SC.overlays.pop();
    if (!o) return false;
    o.el.remove();
    if (o.el.dataset.pad) document.body.style.paddingBottom = '';
    let t = typeof o.trigger === 'string' ? $(o.trigger) : o.trigger;
    t?.removeAttribute?.('aria-expanded');
    // Wurde die Seite inzwischen neu gezeichnet, gilt der gleichwertige Auslöser der neuen Seite.
    if ((!t || !document.contains(t)) && o.key) t = o.key.startsWith('[') ? $(o.key) : $('[data-key="' + o.key + '"]');
    if (t && document.contains(t)) t.focus({ preventScroll: false });
    return true;
  };
  SC.closeAll = () => { while (SC.overlays.length) SC.closeTop(); };
  const focusables = (root) => $$('button:not(:disabled), input:not(:disabled), select:not(:disabled), a[href], summary, [tabindex]:not([tabindex="-1"])', root)
    .filter((el) => el.getClientRects().length && !el.closest('[hidden]'));
  const defaultFocus = (wrap, focus, list) => requestAnimationFrame(() => ((focus && $(focus, wrap)) || $(list, wrap))?.focus({ preventScroll: true }));

  // Dialog wie V3 modal(): Kopf mit Schliessen, Inhalt, Knopfreihe mit «Abbrechen» zuerst. Auf dem Handy als Tafel.
  SC.dialog = ({ title, body, actions = '', trigger, cancel = 'Abbrechen', focus, tv, wide, full }) => {
    const isTv = tv ?? S.device === 'tv';
    if (S.device === 'handy') return SC.sheet({ title, body, actions, trigger, cancel, focus, full });
    const id = 'dlg' + Math.random().toString(36).slice(2, 7);
    const wrap = document.createElement('div');
    wrap.className = 'overlay' + (isTv ? ' in-frame' : '');
    wrap.innerHTML = '<section class="dialog' + (isTv ? ' tv' : '') + (wide ? ' wide' : '') + '" role="dialog" aria-modal="true" aria-labelledby="' + id + '"><div class="between"><h2 id="' + id + '">' + esc(title) + '</h2>' +
      (isTv ? '' : SC.ibtn('x', 'close', 'Schliessen', 'ghost')) + '</div>' + body + '<div class="dialog-actions">' + (cancel ? SC.btn(cancel, 'close', 'ghost') : '') + actions + '</div></section>';
    wrap.addEventListener('mousedown', (e) => { if (e.target === wrap) SC.closeTop(); });
    // Auf dem Fernseher liegt der Dialog im Bild (16:9), nicht über dem Fenster der Vorschau.
    (isTv ? $('#frame') : $('#modal')).appendChild(wrap);
    pushOverlay(wrap, trigger || document.activeElement, true);
    defaultFocus(wrap, focus, '.dialog input:checked, .dialog-actions .btn.primary, .dialog input, .dialog-actions .btn');
    return wrap;
  };
  // Tafel von unten (Handy) mit denselben Inhalten und Wörtern wie der Dialog; «full» = volle Höhe (Korrektur).
  SC.sheet = ({ title, body = '', actions = '', trigger, cancel = 'Abbrechen', focus, list, full }) => {
    const id = 'sh' + Math.random().toString(36).slice(2, 7);
    const wrap = document.createElement('div');
    wrap.className = 'sheet-overlay';
    wrap.innerHTML = '<section class="sheet' + (full ? ' full' : '') + '" role="dialog" aria-modal="true" aria-labelledby="' + id + '"><div class="grip" aria-hidden="true"></div><h2 id="' + id + '">' + esc(title) + '</h2>' + body +
      '<div class="sheet-actions">' + (list || '') + actions + (cancel ? SC.btn(cancel, 'close', 'ghost') : '') + '</div></section>';
    wrap.addEventListener('mousedown', (e) => { if (e.target === wrap) SC.closeTop(); });
    $('#frame').appendChild(wrap);
    pushOverlay(wrap, trigger || document.activeElement, true);
    defaultFocus(wrap, focus, '.sheet input:checked, .sheet [role="menuitem"], .sheet-actions .btn');
    return wrap;
  };
  // Seitenmenü (TV, wie TvSideMenu): rechts im Bild, modal, Pfeile hoch und runter, Zurück schliesst.
  SC.sideMenu = ({ title, head = '', items, trigger, focus }) => {
    const id = 'sm' + Math.random().toString(36).slice(2, 7);
    const wrap = document.createElement('div');
    wrap.className = 'side-overlay';
    wrap.innerHTML = '<section class="side-menu" role="dialog" aria-modal="true" aria-labelledby="' + id + '"><h2 id="' + id + '">' + esc(title) + '</h2>' + head +
      '<div class="side-items" role="menu" aria-labelledby="' + id + '">' + items + '</div><p class="side-hint">Zurück schliesst das Menü ohne Wirkung.</p></section>';
    $('#frame').appendChild(wrap);
    pushOverlay(wrap, trigger || document.activeElement, true);
    defaultFocus(wrap, focus, '[role="menuitem"]');
    return wrap;
  };
  // Auswahl an einer Zelle oder Menü an einem Knopf: nicht modal, Pfeiltasten, Esc gibt den Fokus zurück.
  SC.popover = ({ anchor, html, cls = 'pop', label, focus }) => {
    SC.closeAll();
    const el = document.createElement('div');
    el.className = cls;
    el.setAttribute('role', 'menu');
    if (label) el.setAttribute('aria-label', label);
    el.innerHTML = html;
    el.style.top = '0px';
    const sh0 = document.documentElement.scrollHeight;
    document.body.appendChild(el);
    let r = anchor.getBoundingClientRect();
    const w = el.offsetWidth, h = el.offsetHeight;
    // Passt die Auswahl nicht unter die Zelle, rollt die Seite zuerst, statt die Auswahl über die Zeile darüber zu legen.
    const lack = Math.ceil(r.bottom + h + 12 - window.innerHeight) + 1;
    if (lack > 0) {
      // Ist die Seite zu kurz zum Rollen, bekommt sie für die Dauer der Auswahl Platz unten.
      const room = sh0 - window.innerHeight - window.scrollY;
      if (room < lack) { document.body.style.paddingBottom = (lack - room + 8) + 'px'; el.dataset.pad = '1'; }
      window.scrollBy(0, lack); r = anchor.getBoundingClientRect();
    }
    let left = r.left + window.scrollX;
    left = Math.max(8, Math.min(left, document.documentElement.clientWidth - w - 8 + window.scrollX));
    let top = r.bottom + window.scrollY + 6;
    if (r.bottom + h + 12 > window.innerHeight && r.top - h - 6 > 0) top = r.top + window.scrollY - h - 6;
    el.style.left = left + 'px';
    el.style.top = top + 'px';
    pushOverlay(el, anchor, false);
    anchor.setAttribute('aria-expanded', 'true');
    defaultFocus(el, focus, '[role="menuitem"]');
    return el;
  };

  // Meldung wie V3 toast(); auf dem Handy als Leiste über der Unterleiste.
  let toastTimer;
  SC.toast = (msg, { warn, action, persist } = {}) => {
    clearTimeout(toastTimer);
    const act = action ? SC.btn(action.label, 'go', '', '', { 'data-arg': action.go }) : '';
    if (S.device === 'handy' && !S.view?.overview) {
      $$('.snack', $('#frame')).forEach((x) => x.remove());
      const el = document.createElement('div');
      el.className = 'snack' + (warn ? ' warn' : '');
      el.setAttribute('role', warn ? 'alert' : 'status');
      el.innerHTML = '<span>' + esc(msg) + '</span>' + act;
      $('#frame').appendChild(el);
      if (!persist) toastTimer = setTimeout(() => el.remove(), 6000);
      return;
    }
    if (S.device === 'tv' && !S.view?.overview) {
      // Fernseher: Meldung unten im Bild (16:9).
      $$('.toast.tv', $('#frame')).forEach((x) => x.remove());
      const el = document.createElement('div');
      el.className = 'toast tv' + (warn ? ' warn' : '');
      el.setAttribute('role', warn ? 'alert' : 'status');
      el.innerHTML = '<span>' + esc(msg) + '</span>' + act;
      $('#frame').appendChild(el);
      if (!persist) toastTimer = setTimeout(() => el.remove(), 6000);
      return;
    }
    $('#toast').innerHTML = '<div role="' + (warn ? 'alert' : 'status') + '" class="toast' + (warn ? ' warn' : '') + '"><span>' + esc(msg) + '</span>' + act + '</div>';
    if (!persist) toastTimer = setTimeout(() => ($('#toast').innerHTML = ''), 6000);
  };

  // ---------- Wirkungen ----------
  SC.ACT.go = (el) => { SC.closeAll(); SC.goto(el.dataset.arg); };
  SC.ACT.close = () => SC.closeTop();
  SC.ACT.outside = () => SC.toast('Nicht Teil der Ergänzung: Diese Seite zeigt V3 oder das heutige Produkt.');
  SC.ACT.device = (el) => {
    const d = el.dataset.arg;
    if (!S.view.overview && d === S.device) return;
    const same = SC.VIEWS.find((x) => x.device === d && x.topic && x.topic === S.view.topic) || SC.VIEWS.find((x) => x.device === d);
    SC.goto(same.id);
  };
  SC.ACT['toggle-list'] = (el) => { const open = $('#viewlist').classList.toggle('open'); el.setAttribute('aria-expanded', String(open)); };
  SC.ACT.note = (el) => SC.toast(el.dataset.arg);

  document.addEventListener('click', (e) => {
    const el = e.target.closest('[data-act]');
    if (!el) {
      // Klick ausserhalb einer offenen Auswahl schliesst sie.
      const top = SC.overlays[SC.overlays.length - 1];
      if (top && !top.modal && !top.el.contains(e.target)) SC.closeTop();
      return;
    }
    if (el.disabled) return;
    const fn = SC.ACT[el.dataset.act];
    if (fn) { e.preventDefault(); fn(el, e); }
  });

  // ---------- Tastatur ----------
  const TV_LONG_OK_MS = 450;
  let okDown = 0;
  SC.keyHooks = [];
  document.addEventListener('keydown', (e) => {
    if (S.view?.overview) return;
    const top = SC.overlays[SC.overlays.length - 1];
    if (e.key === 'Escape' || (S.device === 'tv' && e.key === 'Backspace' && !/INPUT|TEXTAREA/.test(document.activeElement?.tagName))) {
      if (top) { e.preventDefault(); SC.closeTop(); return; }
      if (S.view.onBack) { e.preventDefault(); S.view.onBack(e); return; }
      if (S.device === 'tv' && S.view.back) { e.preventDefault(); SC.goto(S.view.back); }
      return;
    }
    // Fokusfalle in modalen Überlagerungen.
    if (e.key === 'Tab' && top && top.modal) {
      const f = focusables(top.el);
      if (!f.length) return;
      const i = f.indexOf(document.activeElement);
      if (e.shiftKey && (i <= 0)) { e.preventDefault(); f[f.length - 1].focus(); }
      else if (!e.shiftKey && (i === f.length - 1 || i === -1)) { e.preventDefault(); f[0].focus(); }
      return;
    }
    // Tab verlässt eine nicht modale Auswahl: sie schliesst, der Fokus steht wieder am Auslöser.
    if (e.key === 'Tab' && top && !top.modal) { e.preventDefault(); SC.closeTop(); return; }
    // Menüs: Pfeil hoch und runter.
    const menu = top && (top.el.getAttribute('role') === 'menu' ? top.el : $('[role="menu"]', top.el));
    if (menu && ['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(e.key) && document.activeElement?.closest('[role="menu"]')) {
      const items = $$('[role="menuitem"]:not(:disabled)', menu);
      let i = items.indexOf(document.activeElement);
      i = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : Math.max(0, Math.min(items.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)));
      items[i]?.focus();
      e.preventDefault();
      return;
    }
    for (const h of SC.keyHooks) if (h(e, top)) return;
    // Android TV: Menütaste (M) und langes OK.
    if (S.device === 'tv') {
      if ((e.key === 'm' || e.key === 'M' || e.key === 'ContextMenu') && !top) {
        const el = document.activeElement?.closest('[data-menu]');
        if (el) { e.preventDefault(); SC.ACT[el.dataset.menu]?.(el, e, true); }
        return;
      }
      if (e.key === 'Enter') {
        if (!e.repeat) okDown = Date.now();
        else if (Date.now() - okDown > TV_LONG_OK_MS && !top) {
          const el = document.activeElement?.closest('[data-menu]');
          if (el) { e.preventDefault(); okDown = Infinity; SC.ACT[el.dataset.menu]?.(el, e, true); }
        } else e.preventDefault();
        return;
      }
    }
    if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(e.key)) return;
    const inText = /INPUT|SELECT|TEXTAREA/.test(document.activeElement?.tagName) && document.activeElement.type !== 'radio';
    if (S.device === 'tv' && inText && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) { spatial(e, top); return; }
    if (inText) return;
    if (S.device === 'tv') { spatial(e, top); return; }
    if (top && top.modal) return;
    channelKeys(e) || gridKeys(e);
  });

  // Senderzeile (Web, Handy): Tab erreicht nur die Zeile; → Stern, → Aufnahme (E-M4); ← zurück; ↑↓ zur Nachbarzeile.
  function channelKeys(e) {
    const el = document.activeElement;
    const row = el?.closest('.channel');
    if (!row) return false;
    const parts = $$('.channel-main, [data-part]', row);
    const i = parts.indexOf(el);
    if (e.key === 'ArrowRight' && i < parts.length - 1) { parts[i + 1].focus(); e.preventDefault(); }
    else if (e.key === 'ArrowLeft' && i > 0) { parts[i - 1].focus(); e.preventDefault(); }
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const rows = $$('.channel', row.parentElement);
      const n = rows[rows.indexOf(row) + (e.key === 'ArrowDown' ? 1 : -1)];
      if (n) { const np = $$('.channel-main, [data-part]', n); (np[Math.min(i, np.length - 1)])?.focus(); e.preventDefault(); }
    }
    return true;
  }
  // Programmführer (Web): Pfeile wandern durch das Raster wie heute.
  function gridKeys(e) {
    const el = document.activeElement;
    if (!el?.classList.contains('cell') || el.dataset.r === undefined) return false;
    let r = +el.dataset.r, c = +el.dataset.c;
    const dir = { ArrowLeft: [0, -1], ArrowRight: [0, 1], ArrowUp: [-1, 0], ArrowDown: [1, 0] }[e.key];
    for (let k = 0; k < 12; k++) {
      r += dir[0]; c += dir[1];
      const n = $('.cell[data-r="' + r + '"][data-c="' + c + '"]') || (dir[0] && $('.cell[data-r="' + r + '"][data-c="0"]'));
      if (n) { n.focus(); n.scrollIntoView({ block: 'nearest', inline: 'nearest' }); e.preventDefault(); return true; }
      if (r < 0 || c < 0 || c > 3 || r > 9) break;
    }
    e.preventDefault();
    return true;
  }

  // Räumlicher Fokus wie in V3, dazu ein Gedächtnis: ← aus dem Aufnahmebereich führt zur zuletzt gewählten Senderzeile.
  let channelMemory = null;
  function spatial(e, top) {
    const root = top ? top.el : $('#frame');
    const els = focusables(root).concat($$('.channel [data-part]', root)).filter((x, i, a) => a.indexOf(x) === i && x.getClientRects().length);
    const el = document.activeElement;
    if (!els.includes(el)) { els[0]?.focus(); e.preventDefault(); return; }
    const a = el.getBoundingClientRect(), cx = a.x + a.width / 2, cy = a.y + a.height / 2;
    const horiz = e.key === 'ArrowLeft' || e.key === 'ArrowRight', sgn = (e.key === 'ArrowLeft' || e.key === 'ArrowUp') ? -1 : 1;
    // Abstand quer zur Richtung zwischen den Kästen (0, wenn sie sich überdecken): Eine breite Zeile unter einer
    // schmalen Zelle ist so die nächste, auch wenn ihre Mitte weit weg liegt.
    const gap = (lo1, hi1, lo2, hi2) => Math.max(0, lo2 - hi1, lo1 - hi2);
    const best = els.filter((x) => x !== el).map((x) => {
      const r = x.getBoundingClientRect(), dx = r.x + r.width / 2 - cx, dy = r.y + r.height / 2 - cy;
      const main = horiz ? (sgn > 0 ? r.left - a.right : a.left - r.right) : (sgn > 0 ? r.top - a.bottom : a.top - r.bottom);
      const centre = (horiz ? dx : dy) * sgn;
      const cross = horiz ? gap(a.top, a.bottom, r.top, r.bottom) : gap(a.left, a.right, r.left, r.right);
      const off = Math.abs(horiz ? dy : dx);
      // Ein Kasten in einem anderen (Knöpfe über dem Live-Bild): dann zählt nur die Mitte.
      const within = (p, q) => p.left >= q.left - 1 && p.right <= q.right + 1 && p.top >= q.top - 1 && p.bottom <= q.bottom + 1;
      const nested = within(r, a) || within(a, r);
      return { x, score: centre > 3 && (main > -4 || nested) ? Math.max(0, main) + cross * 3 + off * 0.05 : Infinity };
    }).sort((p, q) => p.score - q.score)[0];
    e.preventDefault();
    if (!best || !isFinite(best.score)) return;
    let target = best.x;
    if (!top && el.closest('.channels') && !target.closest('.channels')) channelMemory = el.closest('.channel')?.querySelector('.channel-main') || el;
    if (!top && e.key === 'ArrowLeft' && el.closest('.rec-area') && target.closest('.channels') && channelMemory && document.contains(channelMemory)) target = channelMemory;
    target.focus();
    target.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }

  // Entscheide zu den 13 Weichen (E-M9 bis E-M21, Marco, 20. Dezember 2026): gewählte Möglichkeit und Nummer.
  SC.DECIDED = {
    'web/programm-ohne-aufnahmen': ['b', 'E-M9'], 'web/weiche-freigabe': ['b', 'E-M10'], 'web/weiche-serie-laufend': ['a', 'E-M11'],
    'handy/breit-fernsehen': ['a', 'E-M12'], 'handy/weiche-bereich': ['c', 'E-M13'], 'handy/weiche-live-bild': ['a', 'E-M14'],
    'tv/aufnahmen': ['a', 'E-M15'], 'tv/weiche-senderzeile': ['b', 'E-M16'], 'tv/weiche-rahmen': ['a', 'E-M17'], 'tv/weiche-zurueck': ['a', 'E-M18'],
    'tv/weiche-programm-aufnahmen': ['b', 'E-M19'], 'tv/weiche-live-aufnehmen': ['a', 'E-M20'], 'tv/weiche-aktionen': ['b', 'E-M21'],
  };
  SC.decisionMark = (v, k) => !v.decided ? '' : v.decided[0] === k ? ' <span class="rec-mark">Entschieden (' + v.decided[1] + ', Marco, 20. Dezember 2026)</span>' : ' <span class="not-chosen">nicht gewählt</span>';
  const applyDecisions = () => SC.VIEWS.forEach((v) => {
    const d = SC.DECIDED[v.id];
    if (!d || !v.variants) return;
    v.decided = d;
    v.refs = v.refs.split(';').map((r) => r.trim()).filter((r) => !r.startsWith('Vorschlag der Ergänzung')).concat(d[1]).join('; ');
    v.note = (v.note || '') + ' Entschieden: (' + d[0] + '), ' + d[1] + ', Marco, 20. Dezember 2026.';
  });

  window.addEventListener('hashchange', route);
  document.addEventListener('DOMContentLoaded', () => {
    applyDecisions();
    // Nummern je Gerät: W1, H1, T1 …
    const n = { web: 0, handy: 0, tv: 0 }, p = { web: 'W', handy: 'H', tv: 'T' };
    SC.VIEWS.forEach((v) => { if (!v.overview) v.num = p[v.device] + (++n[v.device]); });
    route();
  });
})(window.SC);
