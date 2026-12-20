/* Gemeinsame Teile aller drei Geräte: Senderliste, Aufnahmebereich, Programmführer mit Auswahl (E-M1), Dialog
   «Aufnehmen», Menü der Planung, Rückfragen, Seite «Aufnahmen», Einzelheiten, Player. Dieselben Wörter auf allen
   Geräten (14.1); das Gerät bestimmt nur Rahmen und Eingabe: Web Auswahl an der Zelle, Handy Tafel, TV Seitenmenü. */
(function (SC) {
  const esc = SC.esc;
  const S = SC.state;
  const dev = () => S.device;
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];

  // ---------------- Senderliste ----------------
  SC.channelRow = (i, opts = {}) => {
    const c = SC.CH[i];
    const recAct = SC.ACTIVE.find((a) => a.ch === i);
    const recVisible = recAct && SC.visible(recAct);
    const fav = (S.v.fav || [1, 4]).includes(i);
    const last = opts.lastSeen && i === SC.LAST_SEEN;
    const tvAlt = dev() === 'tv' && S.v.tvRow && S.v.tvRow !== 'b'; // Weiche TV F-2: a Aufnahmetaste, c Menütaste; b = E-M4 wörtlich
    const ti = S.v.tabStops ? '0' : '-1'; // Weiche Web F-6: b = eigener Tab-Halt
    const show = c.now ? '<span class="channel-show"><span class="dim">Jetzt</span> ' + esc(c.now) + '</span>' + SC.meter(c.p) + '<span class="channel-next">Danach · ' + esc(c.next) + '</span>'
      : '<span class="channel-show muted">Keine Programmdaten</span>';
    const tags = (recVisible ? SC.tag('Aufnahme läuft', 'red', 'dotfill') : '') + (last ? SC.tag('Zuletzt gesehen', 'accent', 'clock') : '');
    const rec = S.noFolder || tvAlt ? '' : '<button type="button" class="btn icon' + (recVisible ? ' rec-on' : '') + '" data-part="rec" tabindex="' + ti + '" data-act="chan-rec" data-arg="' + i + '" aria-label="' +
      (recVisible ? 'Aufnahme läuft auf ' + c.name + ': ' + (SC.can(recAct) ? 'Aufnahme beenden' : 'Aufnahme öffnen') : 'Aufnehmen: ' + c.name) + '" title="' + (recVisible ? (SC.can(recAct) ? 'Aufnahme beenden' : 'Aufnahme öffnen') : 'Aufnehmen') + '">' +
      SC.icon(recVisible ? 'stop' : 'rec') + '</button>';
    return '<div class="channel' + (recVisible ? ' recording' : '') + (last ? ' last-seen' : '') + (S.noFolder || tvAlt ? ' norec' : '') + '"' + (opts.anno && i === 0 ? ' data-anno="1"' : '') + '><small class="num">' + (i + 1) + '</small>' + SC.logo(i) +
      '<button type="button" class="channel-main" data-act="watch" data-arg="' + i + '" data-key="ch-' + i + '"' + (dev() === 'tv' ? ' data-menu="chan-menu"' : '') + '><span class="channel-title">' + esc(c.name) + tags + '</span>' + show + '</button>' +
      (tvAlt ? '<span class="fav-ind' + (fav ? ' on' : '') + '">' + (fav ? SC.icon('star', true) + '<span class="sr-only">Favorit</span>' : '') + '</span>'
        : '<button type="button" class="btn icon' + (fav ? ' fav-on' : '') + '" data-part="star" tabindex="' + ti + '" data-act="fav" data-arg="' + i + '" aria-pressed="' + fav + '" aria-label="Favorit: ' + c.name + '" title="Favorit umschalten">' + SC.icon('star', fav) + '</button>') +
      rec + '</div>';
  };
  SC.channelList = (opts = {}) => {
    const chips = '<div class="chips" role="group" aria-label="Sendergruppe">' + ['Alle', 'Nachrichten', 'Sport', 'Favoriten'].map((x, k) =>
      '<button type="button" class="pill' + (k === 0 ? ' active' : '') + '" aria-pressed="' + (k === 0) + '" data-act="outside">' + x + '</button>').join('') + '</div>';
    const anno = opts.anno && !S.noFolder ? '<div class="anno-legend">' + SC.icon('star') + '<span><b>E-M4</b> Stern zuerst, dann Aufnahme. Tab erreicht nur die Zeile; Pfeil rechts führt zum Stern, ein zweiter Druck zum Knopf «Aufnehmen».</span></div>' : '';
    const ids = SC.CH.map((c, i) => i).filter((i) => !SC.CH[i].gone);
    return '<section class="channels-wrap" aria-labelledby="ch-h"><h2 id="ch-h" class="sr-only">Sender</h2>' + chips + anno + '<div class="channels">' + ids.map((i) => SC.channelRow(i, opts)).join('') + '</div></section>';
  };
  SC.ACT.fav = (el) => {
    const i = +el.dataset.arg;
    const f = S.v.fav || [1, 4];
    S.v.fav = f.includes(i) ? f.filter((x) => x !== i) : f.concat(i);
    el.setAttribute('aria-pressed', String(S.v.fav.includes(i)));
    el.classList.toggle('fav-on', S.v.fav.includes(i));
    el.innerHTML = SC.icon('star', S.v.fav.includes(i));
  };
  // Live startet erst mit der Wahl eines Senders (E-M2); das Öffnen der Liste belegt keinen Platz beim Anbieter.
  SC.ACT.watch = (el) => {
    const i = +el.dataset.arg;
    if (i === 1 && dev() === 'web') return SC.goto('web/player-live-aufnahme');
    SC.toast('Live startet jetzt: ' + SC.CH[i].name + '. Erst diese Wahl belegt einen Platz beim Anbieter.');
  };
  SC.ACT['chan-rec'] = (el) => {
    const i = +el.dataset.arg;
    const a = SC.ACTIVE.find((x) => x.ch === i);
    if (a && SC.visible(a)) return SC.can(a) ? SC.confirmStop(a.id, el) : SC.goto(SC.vid('player-laufend'));
    SC.openRecord({ r: i, c: 1, trigger: el });
  };

  // ---------------- Aufnahmebereich (14.2) ----------------
  // Kacheln der TV-Shell für Aufnahmen (TV-Dichte, 14.9): Zeichen, Titel, Zeile, Grund in einem Satz, Zustand mit Wort.
  SC.tvTile = (x, kind) => {
    if (kind === 'live') {
      return '<button type="button" class="tv-tile live" data-act="go" data-arg="tv/player-laufend">' + SC.logo(x.ch, 'lg') + '<span class="grow"><b>' + esc(x.title) + '</b><small>' + esc(x.ep || SC.CH[x.ch].name) + '</small><small class="why">' +
        x.elapsed + ' von ' + x.total + ' Min. · Erstellt von ' + esc(x.creator) + '</small></span>' + SC.stateTag('recording') + '</button>';
    }
    const st = kind === 'wait' ? 'waiting' : kind === 'rule' ? null : 'planned';
    const sub = kind === 'rule' ? SC.CH[x.ch].name + ' · ' + (x.next ? 'Nächste Folge ' + x.next : 'Keine Folge geplant') : (x.day || 'Seit ' + x.since) + ' · ' + x.time;
    const why = kind === 'wait' ? SC.WAIT[x.wait] : kind === 'rule' ? (SC.RULE_STATE[x.state].hint || '') : 'Erstellt von ' + x.creator;
    const tag = kind === 'rule' ? SC.tag(SC.RULE_STATE[x.state].word, SC.RULE_STATE[x.state].cls, SC.RULE_STATE[x.state].ic) : SC.stateTag(st);
    return '<button type="button" class="tv-tile" data-act="' + (kind === 'rule' ? 'note' : 'plan-menu') + '" data-arg="' + (kind === 'rule' ? 'Serienregel «' + esc(x.title) + '»: Einzelheiten wie im Web' : x.id) + '">' + SC.logo(x.ch, 'lg') +
      '<span class="grow"><b>' + esc(x.title) + '</b><small>' + esc(sub) + '</small>' + (why ? '<small class="why">' + esc(why) + '</small>' : '') + '</span>' + tag + '</button>';
  };
  // Aufnahmebereich auf dem Fernseher: dieselben Blöcke in derselben Reihenfolge wie im Web (14.1), gebaut aus
  // Kacheln und einer Reihe der TV-Shell statt aus den Zeilen der Web-App (14.9). Ein Weg «Alle Aufnahmen» oben.
  const tvRecArea = (mode) => {
    const loading = mode === 'loading';
    const qmode = { near: 'near', reached: 'reached', folder: 'folder', empty: 'empty', loading: 'loading' }[mode] || 'normal';
    const act = mode === 'empty' || mode === 'folder' ? [] : SC.ACTIVE.filter(SC.visible);
    const waits = mode === 'empty' ? [] : mode === 'folder' ? SC.WAITING.map((w) => ({ ...w, wait: 'storage_unavailable' })) : SC.WAITING.filter(SC.visible);
    const plans = mode === 'empty' ? [] : SC.PLANNED.filter(SC.visible);
    const rules = mode === 'empty' ? [] : SC.RULES.filter(SC.visible);
    const items = mode === 'empty' ? [] : SC.visibleItems().filter((x) => x.state !== 'failed');
    const skel = (n) => '<div aria-busy="true" class="tv-stack">' + '<span class="skel tile"></span>'.repeat(n) + '<span class="sr-only">Wird geladen</span></div>';
    const fail = (name) => SC.notice('«' + name + '» liess sich nicht laden.', 'error', 'alert', SC.btn('Erneut versuchen', 'area-retry', '', 'refresh'));
    const block = (title, count, body) => '<section class="tv-block"><h3>' + title + (count ? ' <span class="tab-count">' + count + '</span>' : '') + '</h3>' + body + '</section>';
    const sched = waits.map((x) => SC.tvTile(x, 'wait')).concat(plans.map((x) => SC.tvTile(x, 'plan'))).slice(0, 2);
    return '<aside class="rec-area tv-area" id="aufnahmen-bereich" aria-labelledby="rec-h" tabindex="-1"><div class="between rec-head"><h2 id="rec-h">Aufnahmen</h2>' + SC.go('Alle Aufnahmen', 'tv/aufnahmen', '', 'next') + '</div>' +
      SC.quotaBar(qmode) +
      block('Läuft gerade', act.length, loading ? skel(1) : act.length ? '<div class="tv-stack">' + act.map((x) => SC.tvTile(x, 'live')).join('') + '</div>' : SC.empty('Keine laufenden Aufnahmen', '')) +
      block('Geplant', waits.length + plans.length, loading ? skel(2) : mode === 'error' ? fail('Geplant') : sched.length ? '<div class="tv-stack">' + sched.join('') + '</div>' : SC.empty('Keine geplanten Aufnahmen', '')) +
      block('Serienaufnahmen', rules.length, loading ? skel(1) : rules.length ? '<div class="tv-stack">' + rules.slice(0, 2).map((x) => SC.tvTile(x, 'rule')).join('') + '</div>' : SC.empty('Keine Serienaufnahmen', '')) +
      block('Zuletzt aufgenommen', 0, loading ? '<div class="row-scroll">' + '<span class="skel poster"></span>'.repeat(3) + '</div>' : mode === 'error' ? fail('Zuletzt aufgenommen')
        : items.length ? '<div class="row-scroll">' + items.slice(0, 3).map((x) => SC.poster(x, 'open-item', x.id)).join('') + '</div>' : SC.empty('Noch keine Aufnahmen', 'Aufnahmen programmierst du im Programmführer oder im Menü einer Senderzeile.')) +
      '</aside>';
  };
  SC.recArea = (opts = {}) => {
    const mode = opts.mode || S.v.area || 'normal';
    if (dev() === 'tv') return tvRecArea(mode);
    const all = SC.go('Alle Aufnahmen', SC.vid(dev() === 'web' ? 'aufnahmen-fertig' : 'aufnahmen'), 'ghost', 'next');
    const failBlock = (name) => SC.notice('«' + name + '» liess sich nicht laden.', 'error', 'alert', SC.btn('Erneut versuchen', 'area-retry', 'sm', 'refresh'));
    const loading = mode === 'loading';
    const qmode = { near: 'near', reached: 'reached', folder: 'folder', empty: 'empty', loading: 'loading' }[mode] || 'normal';
    const act = mode === 'empty' || mode === 'folder' ? [] : SC.ACTIVE.filter(SC.visible);
    const waits = mode === 'empty' ? [] : mode === 'folder' ? SC.WAITING.map((w) => ({ ...w, wait: 'storage_unavailable' })) : SC.WAITING.filter(SC.visible);
    const plans = mode === 'empty' ? [] : SC.PLANNED.filter(SC.visible);
    const rules = mode === 'empty' ? [] : SC.RULES.filter(SC.visible);
    const items = mode === 'empty' ? [] : SC.visibleItems().filter((x) => x.state !== 'failed');
    const schedRows = waits.map((x) => SC.waitRow(x, SC.can(x))).concat(plans.map((x) => SC.planRow(x))).slice(0, 2);
    const skel = (n) => '<div aria-busy="true">' + SC.skelRows(n) + '<span class="sr-only">Wird geladen</span></div>';
    return '<aside class="rec-area" id="aufnahmen-bereich" aria-labelledby="rec-h" tabindex="-1"><div class="between rec-head"><h2 id="rec-h">Aufnahmen</h2>' + all + '</div>' +
      SC.quotaBar(qmode) +
      SC.section('Läuft gerade', act.length ? SC.tag(act.length + ' aktiv', 'red', 'dotfill') : '') +
      (loading ? '<span class="skel" style="height:170px"></span>' : act.length ? '<div class="stack">' + act.map((x) => SC.liveCard(x, SC.can(x))).join('') + '</div>' : SC.empty('Keine laufenden Aufnahmen', '')) +
      SC.section('Geplant', SC.go('Alle', SC.vid(dev() === 'web' ? 'aufnahmen-geplant' : 'aufnahmen-geplant'), 'ghost sm', 'next')) +
      (loading ? skel(2) : mode === 'error' ? failBlock('Geplant') : schedRows.length ? '<div class="schedule">' + schedRows.join('') + '</div>' : SC.empty('Keine geplanten Aufnahmen', '')) +
      SC.section('Serienaufnahmen' + (rules.length ? ' <span class="tab-count">' + rules.length + '</span>' : ''), SC.go('Alle', SC.vid('aufnahmen-serienregeln'), 'ghost sm', 'next')) +
      (loading ? skel(2) : rules.length ? '<div class="schedule">' + rules.slice(0, 2).map((x) => SC.ruleRow(x)).join('') + '</div>' : SC.empty('Keine Serienaufnahmen', '')) +
      SC.section('Zuletzt aufgenommen', SC.go('Alle', SC.vid(dev() === 'web' ? 'aufnahmen-fertig' : 'aufnahmen'), 'ghost sm', 'next')) +
      (loading ? '<div class="posters">' + '<span class="skel poster"></span>'.repeat(3) + '</div>' : mode === 'error' ? failBlock('Zuletzt aufgenommen')
        : items.length ? '<div class="posters">' + items.slice(0, 3).map((x) => SC.poster(x, 'open-item', x.id)).join('') + '</div>' : SC.empty('Noch keine Aufnahmen', 'Aufnahmen programmierst du im Programmführer oder mit dem Knopf «Aufnehmen» in der Senderliste.')) +
      '</aside>';
  };
  SC.ACT['area-retry'] = () => { S.v.area = 'normal'; SC.rerender(); SC.toast('Neu geladen'); };

  // Seite «Fernsehen» (Web, TV: zwei Spalten; Handy: untereinander). Sprunglink vor der Liste (14.2 [A]).
  SC.tvPage = (opts = {}) => {
    const guideBtn = SC.go('Programmführer', SC.vid('programm'), '', 'grid');
    const skip = S.noFolder || dev() === 'tv' ? '' : '<a class="skip-link" href="#aufnahmen-bereich" data-act="skip">Zu den Aufnahmen</a>';
    const list = SC.channelList({ lastSeen: dev() !== 'web', anno: opts.anno });
    if (S.noFolder) return SC.heading('Fernsehen', guideBtn) + '<div class="cols single">' + list + '</div>';
    return SC.heading('Fernsehen', guideBtn) + skip + '<div class="cols">' + list + SC.recArea(opts) + '</div>';
  };
  SC.ACT.skip = () => { const a = $('#aufnahmen-bereich'); a?.focus(); a?.scrollIntoView({ block: 'start' }); };

  // ---------------- Programmführer (14.3, E-M1) ----------------
  const markOf = (p) => {
    if (!p) return [];
    const vis = !p.rating || SC.visible(p);
    const m = [];
    if (p.mark && vis) m.push(p.mark === 'rec' ? 'rec' : 'plan'); // eine wartende Aufnahme trägt im Raster «Geplant» (14.3)
    if (p.rule && vis) m.push('series');
    return m;
  };
  const MARK = { plan: ['Geplant', 'plan'], rec: ['Läuft', 'rec'], series: ['Serie', 'series'] };
  SC.markHtml = (k) => '<span class="mark ' + MARK[k][1] + '"><i class="mdot" aria-hidden="true"></i>' + MARK[k][0] + '</span>';
  SC.cellInfo = (r, c) => {
    const p = SC.GUIDE[r] && SC.GUIDE[r][c];
    const when = c === 0 ? 'past' : c === 1 ? 'now' : 'future';
    if (!SC.GUIDE[r]) return { r, c, ch: r, noData: true, when: 'now', title: 'Keine Programmdaten', marks: [] };
    return { ...p, r, c, ch: r, when, time: SC.SLOT_TIMES[c], marks: S.noFolder ? [] : markOf(p) };
  };
  SC.legend = () => '<div class="legend" role="note">' + (S.noFolder ? '' : '<span class="flex">' + SC.markHtml('plan') + SC.markHtml('rec') + SC.markHtml('series') + '</span>') +
    '<span>Sendung wählen, um zu schauen' + (S.noFolder ? '' : ' oder aufzunehmen') + '.</span></div>';
  SC.guideGrid = () => {
    const head = '<div class="guide-clock">Sender</div>' + SC.SLOTS.map((t, j) => '<div class="guide-clock' + (j === 1 ? ' now-col' : '') + '">' + t + (j === 1 ? ' · läuft' : '') + '</div>').join('');
    const rows = SC.CH.map((ch, r) => {
      if (ch.gone) return '';
      const station = '<div class="guide-station">' + SC.logo(r) + '<span>' + esc(ch.name) + '</span></div>';
      if (!SC.GUIDE[r]) {
        return station + '<button type="button" class="cell wide nodata" data-act="cell" data-key="cell-' + r + '-0" data-r="' + r + '" data-c="0" aria-haspopup="menu"' + (dev() === 'tv' ? ' data-menu="cell"' : '') + '><span class="sr-only">' + esc(ch.name) + ': </span><div>Keine Programmdaten</div><small>Schauen oder für eine gewählte Dauer aufnehmen</small></button>';
      }
      return station + SC.GUIDE[r].map((p, c) => {
        const info = SC.cellInfo(r, c);
        const marks = info.marks;
        const cls = 'cell ' + info.when + (marks.includes('rec') ? ' marked rec' : marks.includes('plan') ? ' marked' : '');
        // Der Name kommt aus dem sichtbaren Text; Sender und Zeit stehen zusätzlich für Bildschirmleser darin.
        return '<button type="button" class="' + cls + '" data-act="cell" data-key="cell-' + r + '-' + c + '" data-r="' + r + '" data-c="' + c + '" aria-haspopup="menu"' + (dev() === 'tv' ? ' data-menu="cell"' : '') + '>' +
          '<div><div class="cell-title">' + esc(p.title) + '</div>' + (p.ep ? '<small>' + esc(p.ep) + '</small>' : '') + '</div>' +
          '<div class="between cell-foot"><small class="num">' + SC.SLOTS[c] + '</small><span class="marks">' + marks.map(SC.markHtml).join('') + '</span></div>' +
          '<span class="sr-only">, ' + esc(ch.name) + ', ' + SC.SLOT_TIMES[c] + (info.when === 'now' ? ', läuft gerade' : '') + '</span></button>';
      }).join('');
    }).join('');
    return '<div class="guide-scroll"><div class="guide">' + head + rows + '</div></div>';
  };
  SC.guidePage = () => SC.heading('Programmführer', SC.go('Senderliste', SC.vid('fernsehen'), '', 'list')) +
    '<div class="between wrap guide-bar"><div class="flex">' + SC.ibtn('arrow', 'outside', 'Vorheriger Tag') + '<b>Heute, 20. Dezember</b>' + SC.ibtn('next', 'outside', 'Nächster Tag') + '</div>' +
    (S.noFolder || S.v.guideNoRecBtn ? '' : SC.go('Aufnahmen', SC.vid('aufnahmen-geplant'), 'ghost', 'rec')) + '</div>' + SC.legend() + SC.guideGrid();

  // Aktionen der Auswahl: «Schauen» zuoberst und vorgewählt, darunter, was auf diese Sendung zutrifft (14.3).
  SC.cellActions = (info) => {
    const ch = SC.CH[info.ch].name;
    const items = [{ label: 'Schauen', sub: info.when === 'now' ? ch + ' live' : ch + ' jetzt live', ic: 'play', act: 'sel-watch' }];
    if (S.noFolder) return items;
    const can = SC.can(info);
    if (info.noData) items.push({ label: 'Aufnehmen', sub: 'Ohne Programmdaten: Dauer wählen', ic: 'rec', act: 'sel-record' });
    else if (info.marks.includes('rec')) {
      items.push({ label: 'Aufnahme öffnen', sub: 'Von Beginn ansehen', ic: 'play', act: 'sel-open-rec' });
      if (can) items.push({ label: 'Aufnahme beenden', sub: 'Bisher Aufgezeichnetes bleibt', ic: 'stop', act: 'sel-stop', danger: true });
    } else if (info.marks.includes('plan')) {
      items.push({ label: 'Aufnahme öffnen', sub: info.mark === 'wait' ? 'Wartend' : 'Geplant', ic: 'calendar', act: 'sel-open-plan' });
      if (can) items.push({ label: 'Aufnahme absagen', sub: info.rule ? 'Die Serienregel plant diese Folge nicht neu' : 'Ohne weitere Rückfrage', ic: 'x', act: 'sel-cancel', danger: true });
    } else if (info.when !== 'past') {
      items.push({ label: 'Aufnehmen', sub: info.series ? 'Nur diese Sendung oder die Serie' : 'Nur diese Sendung', ic: 'rec', act: 'sel-record' });
    }
    if (info.marks.includes('series')) items.push({ label: 'Serienregel öffnen', sub: 'Jede Folge einmal · nur ' + ch, ic: 'series', act: 'sel-rule' });
    if (S.v.selAllRec) items.push({ label: 'Alle Aufnahmen', sub: 'Seite «Aufnahmen»', ic: 'rec', act: 'sel-allrec' });
    return items;
  };
  const selHead = (info) => {
    const ch = SC.CH[info.ch].name;
    const waiting = info.mark === 'wait' && info.marks.includes('plan') ? SC.WAITING.find((w) => w.id === info.plan) : null;
    return '<div class="pop-head">' + '<b>' + esc(info.title) + '</b><small>' + esc(ch) + (info.time ? ' · ' + info.time : '') + (info.ep ? ' · ' + esc(info.ep) : '') + '</small>' +
      (info.marks.length ? '<div class="marks">' + info.marks.map(SC.markHtml).join('') + '</div>' : '') +
      (waiting ? '<div class="pop-state">' + SC.stateTag('waiting') + '<span>' + SC.WAIT[waiting.wait] + '</span></div>' : '') +
      (info.by && info.marks.length ? '<small class="pop-by">Erstellt von ' + esc(info.by) + '</small>' : '') + '</div>';
  };
  const selItems = (info) => SC.cellActions(info).map((a, k) => '<button type="button" role="menuitem" class="' + (a.danger ? 'danger' : '') + '" data-act="' + a.act + '" data-r="' + info.r + '" data-c="' + info.c + '"' + (k === 0 ? ' data-first="1"' : '') + '>' +
    SC.icon(a.ic) + '<span><span class="mi-label">' + esc(a.label) + '</span><small>' + esc(a.sub) + '</small></span></button>').join('');
  SC.openSelection = (r, c, anchor) => {
    const info = SC.cellInfo(r, c);
    if (S.noFolder && S.variant === 'b') return SC.toast('Live startet jetzt: ' + SC.CH[info.ch].name + '.');
    if (dev() === 'handy') {
      return SC.sheet({ title: info.title, body: '<p class="description">' + esc(SC.CH[r].name) + (info.time ? ' · ' + info.time : '') + (info.ep ? ' · ' + esc(info.ep) : '') + '</p>' +
        (info.marks.length ? '<div class="marks sheet-marks">' + info.marks.map(SC.markHtml).join('') + '</div>' : ''), list: '<div class="sheet-menu" role="menu" aria-label="Aktionen">' + selItems(info) + '</div>', trigger: anchor });
    }
    if (dev() === 'tv') return SC.sideMenu({ title: info.title, head: selHead(info).replace('<b>' + esc(info.title) + '</b>', ''), items: selItems(info), trigger: anchor });
    SC.popover({ anchor, html: selHead(info) + selItems(info), label: 'Auswahl: ' + info.title });
  };
  SC.ACT.cell = (el) => SC.openSelection(+el.dataset.r, +el.dataset.c, el);
  const cellFrom = (el) => SC.cellInfo(+el.dataset.r, +el.dataset.c);
  const cellEl = (info) => $('.cell[data-r="' + info.r + '"][data-c="' + (SC.GUIDE[info.r] ? info.c : 0) + '"]');
  SC.ACT['sel-watch'] = (el) => { const info = cellFrom(el); SC.closeTop(); SC.toast('Live startet jetzt: ' + SC.CH[info.ch].name + '.'); };
  SC.ACT['sel-record'] = (el) => { const info = cellFrom(el); SC.closeTop(); SC.openRecord({ r: info.r, c: info.c, trigger: cellEl(info) }); };
  SC.ACT['sel-open-rec'] = () => { SC.closeTop(); SC.goto(SC.vid('player-laufend')); };
  SC.ACT['sel-open-plan'] = (el) => { const info = cellFrom(el); SC.closeTop(); SC.planMenu(info.plan, cellEl(info)); };
  SC.ACT['sel-stop'] = (el) => { const info = cellFrom(el); SC.closeTop(); SC.confirmStop(info.rec, cellEl(info)); };
  SC.ACT['sel-cancel'] = (el) => {
    const info = cellFrom(el); SC.closeTop();
    delete SC.GUIDE[info.r][info.c].mark;
    SC.PLANNED = SC.PLANNED.filter((x) => x.id !== info.plan);
    SC.WAITING = SC.WAITING.filter((x) => x.id !== info.plan);
    const k = 'cell-' + info.r + '-' + info.c;
    SC.rerender();
    cellEl(info)?.focus();
    SC.toast(info.rule ? 'Planung entfernt. Die Serienregel plant diese Folge nicht neu.' : 'Planung entfernt');
    void k;
  };
  SC.ACT['sel-allrec'] = () => { SC.closeTop(); SC.goto(SC.vid('aufnahmen')); };
  SC.ACT['sel-rule'] = () => { SC.closeTop(); SC.goto(SC.vid('aufnahmen-serienregeln')); };
  // Taste r: direkt der Dialog «Aufnehmen» an der markierten Sendung (Web, 14.3 [A]); Aufnahmetaste der Fernbedienung (TV, 14.9 [A]).
  SC.keyHooks.push((e, top) => {
    if (top || e.ctrlKey || e.metaKey || e.altKey) return false;
    if (!['r', 'R', 'MediaRecord'].includes(e.key) || dev() === 'handy') return false;
    const el = document.activeElement;
    if (!el?.classList?.contains('cell') || S.noFolder) return false;
    const info = cellFrom(el);
    if (info.when === 'past' || info.marks.includes('plan') || info.marks.includes('rec')) { SC.toast(info.when === 'past' ? 'Diese Sendung ist vorbei.' : 'Diese Sendung wird schon aufgenommen.'); e.preventDefault(); return true; }
    e.preventDefault();
    SC.openRecord({ r: info.r, c: info.c, trigger: el });
    return true;
  });

  // ---------------- Dialog «Aufnehmen» (14.5, E-M5) ----------------
  let pending = null;
  // Weiche «Serie aufnehmen» an einer laufenden Sendung: a = Serie und diese Folge ab sofort, b = ab der nächsten Folge (Vorschlag der Ergänzung).
  const seriesSub = (now, chName) => !now || !S.v.seriesReading ? 'Jede Folge einmal · nur ' + esc(chName)
    : S.v.seriesReading === 'a' ? 'Diese Folge ab sofort und jede künftige einmal · nur ' + esc(chName) : 'Ab der nächsten Folge, jede einmal · nur ' + esc(chName);
  SC.openRecord = ({ r, c, trigger, quota }) => {
    const info = SC.cellInfo(r, c);
    const chName = SC.CH[r].name;
    const now = info.noData || info.when === 'now';
    const reached = quota ?? S.v.quota === 'reached';
    pending = { r, c, now, noData: info.noData, reached };
    const title = now ? 'Sendung aufnehmen' : 'Aufnahme programmieren';
    const what = '<div class="flex rec-what">' + SC.logo(r, 'lg') + '<div class="grow"><b>' + esc(info.noData ? chName : info.title) + '</b>' + (info.ep ? '<small>' + esc(info.ep) + '</small>' : '') +
      '<p class="description">' + esc(chName) + ' · ' + (info.noData ? 'Keine Programmdaten' : now ? 'Ab sofort bis 5 Min. nach Sendungsende' : info.time) + '</p></div></div>';
    const warn = reached ? SC.notice(now ? '<b>Kontingent erreicht:</b> Im Moment kann keine Aufnahme beginnen. Lösche eine Aufnahme, um Platz zu schaffen.'
      : '<b>Kontingent erreicht:</b> Die Aufnahme beginnt erst, wenn Platz frei ist.', 'warn', 'alert') : '';
    let choices;
    if (info.noData) {
      choices = '<fieldset class="plain"><legend>Dauer der Aufnahme</legend><div class="choice-grid">' + [30, 60, 90, 120, 180].map((m) =>
        '<label class="choice"><input type="radio" name="dur" value="' + m + '" aria-label="' + m + ' Min."' + (m === 60 ? ' checked' : '') + '><b>' + m + '</b><small>Min.</small></label>').join('') +
        '</div></fieldset><p class="description">Ohne Programmdaten gibt es keine Sendung, an der die Aufnahme enden könnte. Sie beginnt sofort und endet nach der gewählten Dauer.</p>';
    } else {
      choices = '<fieldset class="plain"><legend class="sr-only">Was aufnehmen</legend><label class="choice"><input name="kind" type="radio" value="single" checked aria-label="Nur diese Sendung, ' + (now ? 'Aufnahme startet sofort' : '5 Min. Vorlauf und Nachlauf') + '"><div><b>Nur diese Sendung</b><small>' + (now ? 'Aufnahme startet sofort' : '5 Min. Vorlauf und Nachlauf') + '</small></div></label>' +
        (info.series ? '<label class="choice"><input name="kind" type="radio" value="series" aria-label="Serie aufnehmen, ' + seriesSub(now, chName) + '"><div><b>Serie aufnehmen</b><small>' + seriesSub(now, chName) + '</small></div></label>' : '') + '</fieldset>' +
        (info.series && now && S.v.seriesReading === 'b' ? '<p class="description series-note">' + SC.icon('info') + 'Die laufende Folge nimmt die Serienregel nicht mit. Wähle dafür «Nur diese Sendung».</p>' : '') +
        (info.series && now && S.v.seriesReading === 'a' ? '<p class="description series-note">' + SC.icon('info') + 'Mit «Serie aufnehmen» beginnt die laufende Folge ab jetzt, nicht von Anfang. Eine spätere Ausstrahlung derselben Folge wird darum noch einmal aufgenommen.</p>' : '');
    }
    const body = what + warn + choices + '<p class="description">Originalqualität · gemeinsames Kontingent des Kontos</p>';
    SC.dialog({ title, body, actions: SC.btn(now ? 'Aufnehmen' : 'Programmieren', 'record-confirm', 'primary', now ? 'rec' : 'calendar'), trigger });
  };
  SC.ACT['record-confirm'] = () => {
    const p = pending;
    const series = $('input[name="kind"]:checked')?.value === 'series';
    SC.closeTop();
    if (series && p.now && S.v.seriesReading && !p.noData) {
      // Weiche «Serie aufnehmen» an einer laufenden Sendung: Die Regel plant nur künftige Folgen; (a) bestellt zusätzlich die Sofortaufnahme.
      const g = SC.GUIDE[p.r] && SC.GUIDE[p.r][p.c];
      if (S.v.seriesReading === 'a' && p.reached) {
        if (g) { g.rule = true; SC.rerender(); }
        return SC.toast('Serienregel angelegt, aber die laufende Folge wird nicht aufgenommen: Das Kontingent ist erreicht. Künftige Folgen beginnen, sobald Platz frei ist.', { warn: true, action: { label: 'Aufnahmen', go: SC.vid(dev() === 'web' ? 'aufnahmen-fertig' : 'aufnahmen') }, persist: true });
      }
    }
    if (p.now && p.reached && !(series && S.v.seriesReading === 'b')) {
      // Der Server lehnt ab (409 recording_quota_reached); die Oberfläche zeigt es als Meldung (E-M5).
      return SC.toast(SC.ERR.quota, { warn: true, action: { label: 'Aufnahmen', go: SC.vid(dev() === 'web' ? 'aufnahmen-fertig' : 'aufnahmen') }, persist: true });
    }
    if (S.profile === 'Kinderprofil') return SC.toast('Die Aufnahme ist bestellt. Für dieses Profil wird sie sichtbar, sobald ihre Altersfreigabe bekannt und erlaubt ist.', { persist: true });
    if (!p.noData && SC.GUIDE[p.r]) {
      const g = SC.GUIDE[p.r][p.c];
      g.mark = p.now && !(series && S.v.seriesReading === 'b') ? 'rec' : p.now ? undefined : 'plan'; g.by = S.profile; g.rating = 'ab 0';
      if (!g.mark) delete g.mark;
      if (series) g.rule = true;
      SC.rerender();
    }
    SC.toast(series && p.now && S.v.seriesReading === 'b' ? 'Serienregel angelegt. Die nächste Folge wird aufgenommen.' : series && p.now ? 'Aufnahme gestartet, Serie wird aufgenommen' : p.now ? 'Aufnahme gestartet' : series ? 'Serie wird aufgenommen' : 'Aufnahme programmiert');
  };

  // ---------------- Menü der Planung, Rückfragen ----------------
  const findPlan = (id) => SC.PLANNED.find((x) => x.id === id) || SC.WAITING.find((x) => x.id === id) || (SC.WAITING_MORE || []).find((x) => x.id === id);
  SC.planMenu = (id, trigger) => {
    const x = findPlan(id);
    if (!x) return;
    const can = SC.can(x);
    const waiting = !!x.wait;
    const body = '<div class="flex rec-what">' + SC.logo(x.ch, 'lg') + '<div class="grow"><b>' + esc(x.title) + '</b>' + (x.ep ? '<small>' + esc(x.ep) + '</small>' : '') + '</div>' + SC.stateTag(waiting ? 'waiting' : 'planned') + '</div>' +
      (waiting ? SC.notice(SC.WAIT[x.wait], 'warn', 'hourglass') : '') +
      '<div class="panel kv">' + [['Sender', SC.CH[x.ch].name], ['Tag', x.day || 'Heute'], ['Zeit', x.time], ['Art', x.series ? 'Serienaufnahme' : 'Einzelaufnahme'], ['Erstellt von', x.creator]]
        .map(([k, v]) => '<div class="rowstat"><span>' + k + '</span><b>' + esc(v) + '</b></div>').join('') + '</div>' +
      (can ? (x.series ? '<p class="description">Sagst du diese Folge ab, plant die Serienregel sie nicht neu. Die Regel selbst bleibt.</p>' : '')
        : '<p class="description">Nur der Ersteller und das Hauptprofil dürfen die Planung ändern.</p>');
    SC.dialog({ title: waiting ? 'Wartende Aufnahme' : 'Geplante Aufnahme', body, cancel: 'Schliessen', actions: can ? SC.btn('Planung entfernen', 'plan-remove', 'danger', 'x', { 'data-arg': id }) : '', trigger });
  };
  SC.ACT['plan-menu'] = (el) => SC.planMenu(el.dataset.arg, el);
  SC.ACT['plan-remove'] = (el) => {
    const id = el.dataset.arg;
    SC.closeTop();
    SC.PLANNED = SC.PLANNED.filter((x) => x.id !== id);
    SC.WAITING = SC.WAITING.filter((x) => x.id !== id);
    SC.GUIDE.forEach((row) => row && row.forEach((p) => { if (p.plan === id) delete p.mark; }));
    SC.rerender();
    SC.toast('Planung entfernt');
  };
  SC.confirmStop = (id, trigger) => {
    const x = SC.ACTIVE.find((a) => a.id === id);
    if (!x) return;
    SC.dialog({ title: 'Aufnahme beenden?', body: '<p class="description">«' + esc(x.title) + '»' + (x.ep ? ', ' + esc(x.ep) : '') + ' auf ' + SC.CH[x.ch].name + ' wird jetzt beendet. Was bisher aufgezeichnet ist, bleibt als «Abgebrochen» abspielbar.</p>',
      actions: SC.btn('Aufnahme beenden', 'stop-confirm', 'danger', 'stop', { 'data-arg': id }), trigger });
  };
  SC.ACT['stop-active'] = (el) => SC.confirmStop(el.dataset.arg, el);
  SC.ACT['stop-confirm'] = (el) => {
    const id = el.dataset.arg;
    SC.closeTop();
    SC.ACTIVE = SC.ACTIVE.filter((a) => a.id !== id);
    SC.GUIDE.forEach((row) => row && row.forEach((p) => { if (p.rec === id) delete p.mark; }));
    SC.rerender();
    SC.toast('Aufnahme beendet. Sie steht als «Abgebrochen» unter «Fertig».');
  };
  SC.ACT['rule-delete'] = (el) => {
    const x = SC.RULES.find((r) => r.id === el.dataset.arg);
    SC.dialog({ title: 'Serienregel löschen?', body: '<p class="description">Künftige geplante Folgen von «' + esc(x.title) + '» werden abgesagt. Eine laufende Folge und vorhandene Aufnahmen bleiben erhalten.</p>',
      actions: SC.btn('Regel löschen', 'rule-delete-confirm', 'danger', 'trash', { 'data-arg': x.id }), trigger: el });
  };
  SC.ACT['rule-delete-confirm'] = (el) => { SC.closeTop(); SC.RULES = SC.RULES.filter((r) => r.id !== el.dataset.arg); SC.rerender(); SC.toast('Serienregel gelöscht'); };

  // ---------------- Seite «Aufnahmen» (14.4) ----------------
  const TABS = [['fertig', 'Fertig'], ['laeuft', 'Läuft gerade'], ['geplant', 'Geplant'], ['serienregeln', 'Serienregeln']];
  SC.tabView = (t) => dev() === 'handy' && t === 'fertig' ? 'handy/aufnahmen' : SC.vid('aufnahmen-' + t);
  const FILTERS = [['alle', 'Alle'], ['Film', 'Filme'], ['Serie', 'Serien'], ['Sendung', 'Sendungen']];
  SC.fertigItems = (pool) => {
    const f = S.v.filter || 'alle', q = (S.v.q || '').trim().toLowerCase();
    return pool.filter((x) => (f === 'alle' || x.kind === f) && (!q || x.title.toLowerCase().includes(q)));
  };
  SC.gridHtml = (pool) => {
    const list = SC.fertigItems(pool);
    if (!list.length) {
      return S.v.q ? SC.empty('Keine Aufnahme passt zu «' + S.v.q + '».', 'Prüfe die Schreibweise oder wähle «Alle».', SC.btn('Suche löschen', 'search-clear', '', 'x'))
        : SC.empty('Keine Aufnahmen in dieser Auswahl.', '');
    }
    return list.map((x) => SC.poster(x, 'open-item', x.id)).join('');
  };
  SC.fertigBlock = (pool, opts = {}) => '<div class="between wrap filterbar"><div class="chips" role="group" aria-label="Art der Aufnahme">' + FILTERS.map(([k, t]) =>
    '<button type="button" class="pill' + ((S.v.filter || 'alle') === k ? ' active' : '') + '" aria-pressed="' + ((S.v.filter || 'alle') === k) + '" data-act="filter" data-arg="' + k + '">' + t + '</button>').join('') + '</div>' +
    '<div class="searchbox"><label class="sr-only" for="q">Aufnahmen suchen</label>' + SC.icon('search') + '<input id="q" class="search" type="search" placeholder="Aufnahmen suchen" value="' + esc(S.v.q || '') + '" autocomplete="off"></div></div>' +
    (opts.anno ? '<div class="anno-legend">' + SC.icon('info') + '<span><b>E-M3</b> Filter «Alle», «Filme», «Serien», «Sendungen» (Sendungen = alle ohne Treffer bei den Metadaten) und das Suchfeld. Keine Filter «Dokumentation» und «Sport».</span></div>' : '') +
    '<div class="posters library-grid" id="grid" aria-live="polite">' + SC.gridHtml(pool) + '</div>';
  let currentPool = () => SC.visibleItems();
  SC.setPool = (fn) => { currentPool = fn; };
  SC.ACT.filter = (el) => {
    S.v.filter = el.dataset.arg;
    $$('[data-act="filter"]').forEach((b) => { const on = b.dataset.arg === S.v.filter; b.classList.toggle('active', on); b.setAttribute('aria-pressed', String(on)); });
    $('#grid').innerHTML = SC.gridHtml(currentPool());
  };
  SC.ACT['search-clear'] = () => { S.v.q = ''; $('#q').value = ''; $('#grid').innerHTML = SC.gridHtml(currentPool()); $('#q').focus(); };
  document.addEventListener('input', (e) => { if (e.target.id === 'q') { S.v.q = e.target.value; $('#grid').innerHTML = SC.gridHtml(currentPool()); } });
  SC.ACT['open-item'] = (el) => {
    const id = el.dataset.arg;
    if (id === 'fluglinie') return SC.goto(SC.vid('serie'));
    if (id === 'seewil') return SC.goto(dev() + '/ersatzkarte');
    if (id === 'sofort-ir' && dev() === 'web') return SC.goto('web/ersatzkarte-ohne-logo');
    SC.toast('Einzelheiten wie in V3 (nicht Teil der Ergänzung).');
  };

  SC.libraryPage = (tab, opts = {}) => {
    const mode = opts.quota || 'normal';
    const empty = opts.empty;
    const counts = empty ? { fertig: 0, laeuft: 0, geplant: 0, serienregeln: 0 } : {
      fertig: (opts.pool ? opts.pool() : SC.visibleItems()).length, laeuft: SC.ACTIVE.filter(SC.visible).length,
      geplant: SC.PLANNED.filter(SC.visible).length + SC.WAITING.filter(SC.visible).length + (opts.allWaits ? SC.WAITING_MORE.length : 0), serienregeln: SC.RULES.filter(SC.visible).length,
    };
    const tabs = '<nav class="tabs' + (S.v.tabChips ? ' as-chips' : '') + '" aria-label="Bereiche der Aufnahmen">' + TABS.map(([k, t]) => '<button type="button" class="tab' + (k === tab ? ' active' : '') + '"' + (k === tab ? ' aria-current="page"' : '') +
      ' data-act="go" data-arg="' + SC.tabView(k) + '">' + t + ' <span class="tab-count">' + counts[k] + '</span></button>').join('') + '</nav>';
    let body = '';
    if (tab === 'fertig') {
      const pool = opts.pool || (() => SC.visibleItems());
      SC.setPool(empty ? () => [] : pool);
      body = empty ? SC.empty('Noch keine Aufnahmen', 'Aufnahmen programmierst du im Programmführer oder mit dem Knopf «Aufnehmen» in der Senderliste.', SC.go('Programmführer', SC.vid('programm'), 'primary', 'grid'))
        : (opts.before || '') + SC.fertigBlock(pool(), opts);
    } else if (tab === 'laeuft') {
      const act = SC.ACTIVE.filter(SC.visible);
      body = act.length ? '<div class="stack live-grid">' + act.map((x) => SC.liveCard(x, SC.can(x))).join('') + '</div>' : SC.empty('Keine laufenden Aufnahmen', '');
    } else if (tab === 'geplant') {
      const waits = SC.WAITING.concat(opts.allWaits ? SC.WAITING_MORE : []).filter(SC.visible);
      const plans = SC.PLANNED.filter(SC.visible);
      body = (opts.allWaits ? '<div class="anno-legend">' + SC.icon('hourglass') + '<span><b>Beispiel</b> Alle vier Wartegründe nebeneinander; im Betrieb steht meist einer. Wartende stehen zuerst (14.2, 14.4).</span></div>' : '') +
        (waits.length || plans.length ? '<div class="schedule">' + waits.map((x) => SC.waitRow(x, SC.can(x))).join('') + plans.map((x) => SC.planRow(x, { creator: true })).join('') + '</div>' : SC.empty('Keine geplanten Aufnahmen', ''));
    } else {
      const rules = SC.RULES.filter(SC.visible);
      body = rules.length ? '<div class="schedule">' + rules.map((x) => SC.ruleRow(x, { full: true, can: SC.can(x) })).join('') + '</div>' : SC.empty('Keine Serienregeln', 'Eine Serienregel entsteht im Programmführer mit «Serie aufnehmen».');
    }
    return SC.heading('Aufnahmen', SC.go('Programmführer', SC.vid('programm'), '', 'grid'), 'Alle Aufnahmen deines Kontos', 'Fernsehen › Aufnahmen') +
      SC.quotaBar(empty ? 'empty' : mode) + tabs + body;
  };

  // ---------------- Einzelheiten einer Serie (E-M6) ----------------
  SC.seriesPage = (opts = {}) => {
    const x = SC.ITEMS.find((i) => i.id === 'fluglinie');
    const eps = x.eps;
    const st = SC.itemState(x);
    const firstUnseen = eps.find((e) => e.state === 'done' && !e.prog) || eps[0];
    const hero = '<div class="hero nophoto"><span class="surf ' + x.surf + '"></span><div class="hero-info"><div class="flex wrap">' + SC.tag('Serie') + SC.stateTag(st) + '</div><h1>' + esc(x.title) + '</h1>' +
      '<p class="muted">' + x.year + ' · ' + (S.v.showRating ? x.rating + ' · ' : '') + SC.CH[x.ch].name + ' · ' + SC.finalEps(x).length + ' Folgen · ' + SC.fmt(x.size) + ' GB · Originalqualität</p><p class="hero-desc">' + esc(x.desc) + '</p>' +
      '<div class="flex wrap">' + SC.btn('Abspielen: E' + String(firstUnseen.n).padStart(2, '0'), 'outside', 'primary', 'play') + '</div>' +
      (opts.anno ? '<p class="hero-note">' + SC.icon('info') + '<span><b>E-M6</b> Kein «Löschen» und kein «Zuordnung korrigieren» für die ganze Serie. Beides steht im Menü der einzelnen Folge.</span></p>' : '') + '</div></div>';
    const rows = eps.map((e) => {
      const can = SC.can(x);
      const playable = SC.playable(e);
      const reason = e.state === 'incomplete' ? SC.reasonLine(SC.REASON[e.reason] + ' Es fehlen ' + e.missing + ' Min.', 'gold', 'half') : '';
      const prog = e.prog ? '<span class="ep-prog" role="img" aria-label="' + e.prog + ' % gesehen"><i style="width:' + e.prog + '%"></i></span>' : '';
      const opt = can && S.v.epButtons ? SC.btn('Zuordnung korrigieren', 'ep-match', 'sm', 'edit', { 'data-arg': e.n }) + SC.btn('Löschen', 'ep-delete', 'sm danger', 'trash', { 'data-arg': e.n })
        : can && S.v.tvEp === 'c' ? SC.go('Folge öffnen', 'tv/folge', 'sm', 'next')
        : can && S.v.tvEp === 'b' ? '' : can ? (dev() === 'tv'
        ? SC.btn('Optionen', 'ep-menu', 'sm', 'dots', { 'data-arg': e.n, 'aria-label': 'Optionen für Folge ' + e.n })
        : SC.ibtn('dots', 'ep-menu', 'Optionen für Folge ' + e.n + ': ' + e.t, 'menu-btn', { 'data-arg': e.n, 'aria-haspopup': 'menu' })) : '';
      return '<div class="episode"><span class="still-surf"><span class="surf ' + x.surf + '"></span>' + prog + '</span><div class="grow"><h3>E' + String(e.n).padStart(2, '0') + ' · ' + esc(e.t) + '</h3>' +
        '<small>' + SC.CH[x.ch].name + ' · ' + e.min + ' Min. inklusive Zeitreserve</small><small>' + e.date + ' · Erstellt von ' + esc(x.creator) + '</small>' +
        '<div class="ep-state">' + SC.stateTag(e.state) + reason + '</div></div><div class="ep-actions">' +
        (playable ? SC.ibtn('play', e.state === 'recording' ? 'go' : 'outside', (e.state === 'recording' ? 'Von Beginn ansehen: ' : 'Abspielen: ') + 'Folge ' + e.n, 'primary', e.state === 'recording' ? { 'data-arg': SC.vid('player-laufend'), 'data-menu': 'ep-menu-key', 'data-n': e.n } : { 'data-menu': 'ep-menu-key', 'data-n': e.n }) : '') + opt + '</div></div>';
    }).join('');
    return SC.btn('Aufnahmen', 'go', 'ghost', 'arrow', { 'data-arg': SC.tabView('fertig') }) + '<div style="margin-top:12px">' + hero + '</div>' +
      '<div class="between wrap" style="margin-bottom:6px"><h2>Staffel 1</h2><small>Serienregel von ' + esc(x.creator) + ' · nur ' + SC.CH[x.ch].name + '</small></div>' +
      (dev() === 'tv' ? '<p class="tv-hint">' + SC.icon('dots') + (S.v.tvEp === 'b' ? 'Optionen einer Folge: Menütaste oder OK lange drücken. Dieselben Aktionen stehen auf der Seite der Folge.' : S.v.tvEp === 'c' ? 'OK öffnet die Seite der Folge mit allen Aktionen.' : 'Optionen einer Folge: Knopf «Optionen», Menütaste oder OK lange drücken.') + '</p>' : '') + rows;
  };
  const epActions = (n) => {
    const x = SC.ITEMS.find((i) => i.id === 'fluglinie');
    const e = x.eps.find((k) => k.n === +n);
    const items = e.state === 'recording'
      ? [['Von Beginn ansehen', 'play', 'go', SC.vid('player-laufend')], ['Aufnahme beenden', 'stop', 'ep-stop', n, true]]
      : [['Abspielen', 'play', 'outside', ''], ['Zuordnung korrigieren', 'edit', 'ep-match', n], ['Löschen', 'trash', 'ep-delete', n, true]];
    return { e, html: items.map(([t, ic, act, arg, danger]) => '<button type="button" role="menuitem" class="' + (danger ? 'danger' : '') + '" data-act="' + act + '" data-arg="' + arg + '">' + SC.icon(ic) + '<span class="mi-label">' + t + '</span></button>').join('') };
  };
  SC.openEpMenu = (n, anchor) => {
    const { e, html } = epActions(n);
    const title = 'E' + String(e.n).padStart(2, '0') + ' · ' + e.t;
    if (dev() === 'handy') return SC.sheet({ title, body: '<p class="description">Die Fluglinie · ' + e.date + ' · ' + SC.STATE[e.state].word + '</p>', list: '<div class="sheet-menu" role="menu" aria-label="Optionen der Folge">' + html + '</div>', trigger: anchor });
    if (dev() === 'tv') return SC.sideMenu({ title, head: '<p class="side-sub">Die Fluglinie · ' + e.date + ' · ' + SC.STATE[e.state].word + '</p>', items: html, trigger: anchor });
    SC.popover({ anchor, html: '<div class="pop-head"><b>' + esc(title) + '</b><small>Gilt nur für diese Folge</small></div>' + html, cls: 'pop menu-pop', label: 'Optionen für Folge ' + e.n });
  };
  SC.ACT['ep-menu'] = (el) => SC.openEpMenu(el.dataset.arg, el);
  SC.ACT['ep-menu-key'] = (el) => SC.openEpMenu(el.dataset.n, el);
  SC.ACT['ep-stop'] = (el) => { SC.closeTop(); SC.confirmStop('a1', el); };
  SC.ACT['ep-delete'] = (el) => {
    const x = SC.ITEMS.find((i) => i.id === 'fluglinie');
    const e = x.eps.find((k) => k.n === +el.dataset.arg);
    const trigger = SC.overlays[SC.overlays.length - 1]?.trigger;
    SC.closeTop();
    SC.dialog({ title: 'Aufnahme löschen?', body: '<p class="description">«' + esc(x.title) + '», Folge ' + e.n + ' «' + esc(e.t) + '» wird für das ganze Konto gelöscht. ' + SC.fmt(e.size) + ' GB werden frei. Die Statistik bleibt erhalten.</p>' +
      '<p class="description">Die übrigen Folgen der Serie bleiben.</p>', actions: SC.btn('Endgültig löschen', 'ep-delete-confirm', 'danger', 'trash', { 'data-arg': e.n }), trigger });
  };
  SC.ACT['ep-delete-confirm'] = (el) => {
    SC.closeTop();
    const x = SC.ITEMS.find((i) => i.id === 'fluglinie');
    x.eps = x.eps.filter((k) => k.n !== +el.dataset.arg);
    SC.rerender();
    SC.toast('Aufnahme gelöscht');
  };
  // Metadaten korrigieren (14.6): je Folge oder je Sendung; Treffer ohne Bilder; «Programmdaten behalten» entfernt die Zuordnung.
  // Web: Dialog; Handy: Tafel in voller Höhe (14.8); TV: eigene Seite mit der Texteingabe der Suche (14.9).
  SC.HITS = [['Die Fluglinie', 2025, 'Serie'], ['Fluglinie 7', 2009, 'Film'], ['Die Fluglotsen', 2014, 'Serie'], ['Flug ins Ungewisse', 1998, 'Film']];
  SC.MATCH_FLUG = { what: 'Folge E02 · Zwischenlandung', current: 'Die Fluglinie (2025 · Serie)', query: 'Die Fluglinie', scope: 'Die Korrektur gilt nur für diese Folge.', back: 'tv/serie' };
  SC.hitList = (q) => SC.HITS.filter(([t]) => q.trim().length >= 2 && t.toLowerCase().includes(q.toLowerCase().trim()));
  const hitsHtml = (q, current) => {
    const list = SC.hitList(q);
    return (list.length ? list.map(([t, y, k], i) => '<label class="choice"><input type="radio" name="hit" value="' + i + '"' + (current.startsWith(t + ' (') ? ' checked' : '') + '><div><b>' + esc(t) + '</b><small>' + y + ' · ' + k + '</small></div></label>').join('')
      : '<p class="description">Kein Treffer für «' + esc(q) + '». Ohne Zuordnung bleibt die Aufnahme mit den Programmdaten.</p>') +
      '<label class="choice"><input type="radio" name="hit" value="keep"><div><b>Programmdaten behalten</b><small>' + (current.startsWith('Keine') ? 'Keine Zuordnung' : 'Entfernt die bestehende Zuordnung') + '</small></div></label>';
  };
  let matchCtx = SC.MATCH_FLUG;
  SC.openMatch = (ctx, trigger) => {
    matchCtx = ctx;
    if (dev() === 'tv') { SC.matchCtx = ctx; return SC.goto('tv/korrektur'); }
    SC.dialog({ title: 'Metadaten korrigieren', full: true, trigger, focus: '#match-q',
      body: '<div class="panel kv"><div class="rowstat"><span>Aufnahme</span><b>' + esc(ctx.what) + '</b></div><div class="rowstat"><span>Zugeordnet</span><b>' + esc(ctx.current) + '</b></div></div>' +
        '<div class="field"><label for="match-q">Suchbegriff</label><input id="match-q" type="search" value="' + esc(ctx.query) + '" autocomplete="off"></div><div id="hits" role="radiogroup" aria-label="Treffer">' + hitsHtml(ctx.query, ctx.current) + '</div>' +
        '<p class="description">' + esc(ctx.scope) + '</p>',
      actions: SC.btn('Speichern', 'match-save', 'primary', 'check') });
  };
  SC.ACT['ep-match'] = (el) => {
    const n = el.dataset.arg;
    const e = SC.ITEMS.find((i) => i.id === 'fluglinie').eps.find((k) => k.n === +n) || { n, t: '' };
    const trigger = SC.overlays[SC.overlays.length - 1]?.trigger || el;
    SC.closeTop();
    SC.openMatch({ ...SC.MATCH_FLUG, what: 'Folge E' + String(e.n).padStart(2, '0') + ' · ' + e.t, back: S.view?.id || 'tv/serie' }, trigger);
  };
  document.addEventListener('input', (e) => { if (e.target.id === 'match-q') $('#hits').innerHTML = hitsHtml(e.target.value, matchCtx.current); });
  SC.ACT['match-save'] = () => { SC.closeTop(); SC.toast('Zuordnung gespeichert'); };

  // ---------------- Einzelheiten ohne Treffer: Ersatzkarte (E-M8, 14.4) ----------------
  SC.substPage = (id = 'seewil', opts = {}) => {
    const x = SC.ITEMS.find((i) => i.id === id);
    const can = SC.can(x);
    const ch = SC.CH[x.ch];
    const mark = ch.nologo ? '<span class="subst-name">' + SC.icon('tv') + '<b>' + esc(ch.name) + '</b></span>' : SC.logo(x.ch, 'xl');
    const ctx = { what: x.title, current: 'Keine Zuordnung (Programmdaten)', query: x.pair ? x.pair[0] : x.title, scope: 'Die Korrektur gilt nur für diese Aufnahme.', back: S.view?.id };
    SC.substCtx = ctx;
    const hero = '<div class="hero nophoto subst-hero"><span class="subst"' + (ch.nologo ? ' data-nologo="1"' : '') + '>' + mark + '</span><div class="hero-info"><div class="flex wrap">' + SC.tag('Sendung') + SC.stateTag(x.state) + '</div>' +
      '<p class="sport-type big">' + esc(x.over) + '</p><h1>' + esc(x.title) + '</h1><p class="muted">' + ch.name + ' · ' + x.min + ' Min. · ' + SC.fmt(x.size) + ' GB · Originalqualität</p><p class="hero-desc">' + esc(x.desc) + '</p>' +
      '<p class="sport-detail-note">' + SC.icon('tv') + '<span>Programmdaten · kein Treffer bei den Metadaten-Diensten</span></p>' +
      '<div class="flex wrap hero-actions">' + SC.btn('Abspielen', 'outside', 'primary', 'play') + (can ? SC.btn('Zuordnung korrigieren', 'subst-match', '', 'edit') + SC.btn('Löschen', 'subst-delete', 'danger', 'trash', { 'data-arg': id }) : '') + '</div></div></div>';
    const rows = [['Aufnahmedatum', x.date], ['Sender', ch.name], ['Speicher', SC.fmt(x.size) + ' GB'], ['Vorlauf / Nachlauf', '5 / 5 Min.'], ['Aufnahmezeit', x.window || '–'], ['Sendezeit', x.epg || '–'], ['Fehlende Zeit', x.missing ? x.missing + ' Min.' : 'keine']];
    const info = '<div class="panel kv">' + rows.map(([k, v]) => '<div class="rowstat"><span>' + k + '</span><b>' + esc(v) + '</b></div>').join('') + '<div class="rowstat"><span>Metadaten</span>' + SC.tag('Programmdaten') + '</div></div>';
    const raster = opts.raster ? '<div><h3 class="raster-h">Ersatzkarten im Raster</h3><div class="posters">' + opts.raster.map((k) => SC.poster(SC.ITEMS.find((i) => i.id === k), 'open-item', k)).join('') + '</div>' +
      '<p class="description" style="margin-top:10px">' + esc(opts.rasterNote || 'Senderzeichen, Oberzeile, Titel, Datum und Dauer. Ohne Foto, ohne Einzelbild aus dem Video.') + '</p></div>' : '';
    return SC.btn('Aufnahmen', 'go', 'ghost', 'arrow', { 'data-arg': SC.tabView('fertig') }) + '<div class="subst-top">' + hero + '</div>' +
      '<div class="between wrap info-head"><h2>Aufnahmeinformationen</h2><small>Erstellt von ' + esc(x.creator) + ' · ' + x.date + '</small></div>' +
      (raster ? '<div class="cols subst-cols">' + info + raster + '</div>' : info);
  };
  SC.ACT['subst-match'] = (el) => SC.openMatch(SC.substCtx, el);
  SC.ACT['subst-delete'] = (el) => {
    const x = SC.ITEMS.find((i) => i.id === el.dataset.arg);
    SC.dialog({ title: 'Aufnahme löschen?', body: '<p class="description">«' + esc(x.title) + '» wird für das ganze Konto gelöscht. ' + SC.fmt(x.size) + ' GB werden frei. Die Statistik bleibt erhalten.</p>',
      actions: SC.btn('Endgültig löschen', 'subst-delete-confirm', 'danger', 'trash'), trigger: el });
  };
  SC.ACT['subst-delete-confirm'] = () => { SC.closeTop(); SC.toast(S.v.sandbox ? 'Im Testbetrieb werden keine Aufnahmen gelöscht.' : 'Aufnahme gelöscht', S.v.sandbox ? { warn: true } : undefined); };

  // ---------------- Player ----------------
  SC.playerRunning = () => {
    const a = SC.ACTIVE[0];
    const rec = a.elapsed, tot = a.total, pos = S.v.pos ?? 4;
    return SC.heading(a.title + ' · ' + a.ep.split(' · ')[0], SC.btn('Zurück', 'go', 'ghost', 'arrow', { 'data-arg': SC.vid('fernsehen') })) +
      '<div class="player-box"><span class="surf ' + a.surf + '"></span><div class="player-top between"><div class="flex">' + SC.tag('Laufende Aufnahme', 'red', 'dotfill') + SC.tag(SC.CH[a.ch].name) + '</div></div>' +
      '<button type="button" class="player-center" data-act="note" data-arg="Wiedergabe angehalten (Vorschau)" aria-label="Wiedergabe anhalten">' + SC.icon('pause') + '</button>' +
      '<div class="player-controls"><div class="track" style="--rec:' + (rec / tot * 100) + '%"><span class="rail"></span><span class="done" style="width:' + (rec / tot * 100) + '%"></span><span class="edge" style="left:calc(' + (rec / tot * 100) + '% - 1px)" aria-hidden="true"></span>' +
      '<input type="range" min="0" max="' + rec + '" value="' + pos + '" style="width:' + (rec / tot * 100) + '%" aria-label="Wiedergabeposition, aufgezeichnet bis Minute ' + rec + ' von ' + tot + '" aria-valuetext="Minute ' + pos + ' von ' + rec + ' aufgezeichneten"></div>' +
      '<div class="between"><div class="flex">' + SC.ibtn('pause', 'note', 'Wiedergabe anhalten', '', { 'data-arg': 'Wiedergabe angehalten (Vorschau)' }) + '<span class="num pos-label">' + String(pos).padStart(2, '0') + ':00 / ' + rec + ':00 aufgezeichnet · ' + tot + ':00 geplant</span></div>' +
      '<div class="flex">' + SC.tag('Wächst während der Aufnahme') + SC.btn('Zum aufgezeichneten Ende', 'note', 'sm', 'next', { 'data-arg': 'Springt an das bisher aufgezeichnete Ende' }) + '</div></div></div></div>' +
      '<div class="time-legend"><span><i class="sw done"></i>Aufgezeichnet bis ' + SC.NOW + '</span><span><i class="sw todo"></i>Noch nicht aufgezeichnet, endet um ' + a.end + '</span></div>' +
      '<div class="notice" style="margin-top:15px">Du siehst die laufende Aufnahme ab Beginn. Spulen geht bis zum bisher aufgezeichneten Ende. Es wird kein zusätzlicher Platz beim Anbieter belegt.</div>';
  };
  SC.playerLive = () => {
    const a = SC.ACTIVE[0];
    const vis = SC.visible(a), can = SC.can(a);
    return SC.heading(SC.CH[1].name, SC.btn('Zurück', 'go', 'ghost', 'arrow', { 'data-arg': 'web/fernsehen' })) +
      '<div class="player-box"><span class="surf s0"></span><div class="player-top between"><div class="flex">' + SC.tag('LIVE · ' + SC.CH[1].name, 'red') +
      (vis ? '<span class="tag red rec-ind">' + SC.icon('dotfill') + 'Aufnahme<span class="sr-only">: Dieser Sender wird gerade für dein Konto aufgenommen.</span></span>' : '') + '</div></div>' +
      '<div class="player-controls"><div class="between"><div class="flex">' + SC.ibtn('pause', 'note', 'Wiedergabe anhalten', '', { 'data-arg': 'Pause (Vorschau)' }) + '<span>LIVE · Die Fluglinie, Folge 4</span></div><div class="flex">' +
      (vis ? (can ? SC.btn('Aufnahme beenden', 'stop-active', '', 'stop', { 'data-arg': 'a1' }) : SC.btn('Aufnahme öffnen', 'go', '', 'play', { 'data-arg': 'web/player-laufend' }))
        : SC.btn('Aufnehmen', 'live-rec', '', 'rec')) + '</div></div></div></div>' +
      '<div class="anno-legend" style="margin-top:14px">' + SC.icon('info') + '<span><b>Konzept 14.2, 14.5</b> Solange der Sender für das Konto aufgenommen wird und das Profil die Aufnahme sehen darf, steht oben das Etikett «Aufnahme» (mit Text für Bildschirmleser), und der Knopf heisst «Aufnahme beenden» (mit Recht, Rückfrage) oder «Aufnahme öffnen». Vorschau-Profil «Kinderprofil» zeigt beides nicht.</span></div>';
  };
  SC.ACT['live-rec'] = (el) => SC.openRecord({ r: 1, c: 1, trigger: el });
})(window.SC);
