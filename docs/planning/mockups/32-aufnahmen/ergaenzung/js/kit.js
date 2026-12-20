/* Bausteine im Stil von V3: dieselben Klassen (btn, tag, meter, panel, sched, poster, channel …).
   Neue Bausteine stehen in ergaenzung.css mit ihrer Herkunft. */
(function (SC) {
  // Zeichen: Pfade aus V3, dazu wenige neue (hourglass, half, series, clockx, chev, live, dotfill, audio, mic, keyboard, backspace).
  const I = {
    home: 'M3 10 12 3l9 7v11h-6v-7H9v7H3z', search: 'M21 21l-5-5 M18 10a8 8 0 1 1-16 0 8 8 0 0 1 16 0', bookmark: 'M6 3h12v18l-6-5-6 5z',
    check: 'm5 12 4 4L19 6', film: 'M3 4h18v16H3z M7 4v16M17 4v16M3 9h4m-4 6h4m10-6h4m-4 6h4', tv: 'M3 5h18v14H3z M8 22h8',
    radio: 'M3 8h18v12H3z M3 8 19 2 M7 12v4m4-4h6m-6 4h6', layers: 'm12 3 9 5-9 5-9-5z M3 12l9 5 9-5M3 16l9 5 9-5',
    settings: 'M12 3v3m0 12v3M3 12h3m12 0h3M6 6l2 2m8 8 2 2M18 6l-2 2m-8 8-2 2 M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0',
    users: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2 M13 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0 m8 14v-2a4 4 0 0 0-3-4M17 3a4 4 0 0 1 0 8',
    chart: 'M3 21V3m0 18h18M7 17v-5m5 5V8m5 9V4', grid: 'M3 4h18v16H3z M3 9h18M9 4v16m6-11v11', rec: 'M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16z',
    star: 'm12 3 2.8 5.7 6.2.9-4.5 4.4 1 6.2-5.5-3-5.5 3 1-6.2L3 9.6l6.2-.9z', play: 'm8 5 12 7-12 7z', pause: 'M9 4H5v16h4z M15 4h4v16h-4z',
    stop: 'M6 6h12v12H6z', arrow: 'm14 7-5 5 5 5', next: 'm10 7 5 5-5 5', dots: 'M5 12h.01M12 12h.01M19 12h.01',
    clock: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0M12 7v5l3 2', folder: 'M3 5h7l2 3h9v12H3z', disk: 'M3 4h18v16H3z M3 15h18m-14 2h.01',
    phone: 'M7 2h10v20H7z M11 19h2', monitor: 'M3 4h18v14H3z M12 18v4M7 22h10', bell: 'M5 17h14l-2-3V9a5 5 0 0 0-10 0v5z M10 21h4',
    edit: 'm4 20 4-1L20 7l-3-3L5 16z', trash: 'M4 6h16m-14 0 1 15h10l1-15M9 6V3h6v3m-4 4v7m3-7v7', list: 'M4 6h16M4 12h16M4 18h16',
    alert: 'm12 3 10 18H2z M12 9v5m0 3h.01', calendar: 'M3 5h18v16H3z M7 3v4m10-4v4M3 10h18', user: 'M12 3a4 4 0 1 1 0 8 4 4 0 0 1 0-8M4 21v-2a8 8 0 0 1 16 0v2',
    x: 'M6 6l12 12M18 6 6 18', hourglass: 'M6 3h12M6 21h12M7 3c0 5 10 6 10 9s-10 4-10 9M17 3c0 5-10 6-10 9s10 4 10 9',
    half: 'M12 3a9 9 0 1 0 0 18z M21 12a9 9 0 0 1-9 9', series: 'M4 9a8 8 0 0 1 14-3l2 2M20 15a8 8 0 0 1-14 3l-2-2 M20 4v4h-4M4 20v-4h4',
    clockx: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0M9 9l6 6m0-6-6 6', chev: 'm9 6 6 6-6 6', live: 'm13 5 7 7-7 7M4 5l7 7-7 7',
    dotfill: 'M12 7a5 5 0 1 0 0 10 5 5 0 0 0 0-10z', info: 'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0M12 11v6m0-9h.01', plus: 'M12 5v14M5 12h14',
    up: 'm6 15 6-6 6 6', download: 'M12 3v12m-5-5 5 5 5-5M4 21h16', wish: 'M12 21s-8-5-8-11a4.5 4.5 0 0 1 8-3 4.5 4.5 0 0 1 8 3c0 6-8 11-8 11z',
    refresh: 'M20 11a8 8 0 1 0-2 6M20 4v7h-7', audio: 'M4 9h4l5-4v14l-5-4H4z M17 9a4 4 0 0 1 0 6',
    mic: 'M12 3a3 3 0 0 0-3 3v6a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3z M5 11a7 7 0 0 0 14 0M12 18v3', keyboard: 'M3 6h18v12H3z M7 10h.01M11 10h.01M15 10h.01M7 14h10',
    backspace: 'M9 5h12v14H9l-6-7z M12 9l6 6m0-6-6 6',
  };
  const FILLED = new Set(['play', 'rec', 'dotfill']);
  SC.icon = (n, fill) => (I[n] ? '' : console.error('Zeichen fehlt: ' + n)) || '<svg aria-hidden="true" width="24" height="24" viewBox="0 0 24 24" fill="' + ((fill ?? FILLED.has(n)) ? 'currentColor' : 'none') +
    '" stroke="currentColor" stroke-width="' + (n === 'dots' ? 3 : 1.65) + '" stroke-linecap="round" stroke-linejoin="round"><path d="' + (I[n] || I.dots) + '"/></svg>';
  SC.esc = (x) => String(x ?? '').replace(/[&<>"']/g, (y) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[y]));
  const esc = SC.esc;
  const attrs = (o = {}) => Object.entries(o).filter(([, v]) => v !== undefined && v !== null && v !== false)
    .map(([k, v]) => ' ' + k + (v === true ? '' : '="' + esc(v) + '"')).join('');
  SC.attrs = attrs;
  // Adresse derselben Ansicht auf dem aktuellen Gerät.
  // TV hat eine Seite «Aufnahmen» ohne Unterseiten; das Handy zeigt «Fertig» unter handy/aufnahmen.
  SC.vid = (name) => { const d = SC.state?.device || 'web'; if (d === 'tv' && name.startsWith('aufnahmen')) return 'tv/aufnahmen'; if (d === 'handy' && name === 'aufnahmen-fertig') return 'handy/aufnahmen'; return d + '/' + name; };

  // Knöpfe wie V3 b() und ib(); Wirkung über data-act.
  SC.btn = (label, act, cls = '', ic = '', extra = {}) =>
    '<button type="button" class="btn ' + cls + '"' + attrs({ 'data-act': act, ...extra }) + '>' + (ic ? SC.icon(ic) : '') + esc(label) + '</button>';
  SC.ibtn = (ic, act, label, cls = '', extra = {}) =>
    '<button type="button" class="btn icon ' + cls + '"' + attrs({ 'data-act': act, title: label, 'aria-label': label, ...extra }) + '>' + SC.icon(ic) + '</button>';
  SC.go = (label, view, cls = '', ic = '') => SC.btn(label, 'go', cls, ic, { 'data-arg': view });

  SC.tag = (word, cls = '', ic = '') => '<span class="tag ' + cls + '">' + (ic ? SC.icon(ic) : '') + esc(word) + '</span>';
  SC.stateTag = (state, extraCls = '') => { const s = SC.STATE[state]; return SC.tag(s.word, s.cls + ' ' + extraCls, s.ic); };
  SC.meter = (p, c = '') => '<div class="meter ' + c + '"><i style="width:' + Math.max(0, Math.min(100, p)) + '%"></i></div>';
  SC.section = (t, r = '', id = '') => '<div class="between section-title"><h3' + (id ? ' id="' + id + '"' : '') + '>' + t + '</h3>' + r + '</div>';
  SC.heading = (t, actions = '', sub = '', crumb = '') => '<div class="between heading"><div class="grow">' + (crumb ? '<div class="crumb">' + crumb + '</div>' : '') + '<h1>' + esc(t) + '</h1>' +
    (sub ? '<div class="subhead">' + sub + '</div>' : '') + '</div><div class="flex wrap head-actions">' + actions + '</div></div>';
  // Senderzeichen: Kürzel steht für das Logo; ein Sender ohne Logo bekommt ein neutrales Zeichen (Ersatz, 14.4).
  SC.logo = (i, size = '') => SC.CH[i].nologo ? '<span class="logo-box nologo ' + size + '" aria-hidden="true">' + SC.icon('tv') + '</span>'
    : '<span class="logo-box c' + i + ' ' + size + '" aria-hidden="true">' + esc(SC.CH[i].short) + '</span>';
  SC.fmt = (n) => new Intl.NumberFormat('de-CH', { maximumFractionDigits: 1 }).format(n);
  SC.notice = (text, cls = '', ic = 'info', extra = '') => '<div class="notice ' + cls + '" role="' + (cls === 'error' ? 'alert' : 'note') + '">' + SC.icon(ic) + '<div><p>' + text + '</p>' + extra + '</div></div>';
  SC.empty = (title, text, action = '') => '<div class="empty"><b>' + esc(title) + '</b>' + esc(text) + (action ? '<div>' + action + '</div>' : '') + '</div>';
  SC.reasonLine = (text, cls = '', ic = 'info') => '<div class="reasonline ' + cls + '">' + SC.icon(ic) + '<span>' + esc(text) + '</span></div>';
  // Herkunft einer Stelle im Bild (nur Mockup): kleine Marke an einem Element.
  SC.anno = (txt) => '<span class="anno-tag">' + esc(txt) + '</span>';

  // Speicher des Kontos (V3 quotaBar) mit den Zuständen aus Konzept 8.4.
  SC.quotaBar = (mode = 'normal') => {
    if (mode === 'folder') {
      return '<div class="panel quota" role="group" aria-label="Speicher des Kontos"><div class="between"><small>Speicher des Kontos</small><small>Alle Profile</small></div>' +
        '<div class="state-line red">' + SC.icon('alert') + '<b>Aufnahmeordner nicht verfügbar</b></div>' +
        '<small class="quota-text">Geplante Aufnahmen bleiben bestehen und warten, bis der Ordner wieder erreichbar ist. Vorhandene Aufnahmen lassen sich abspielen, soweit sie lesbar sind.</small></div>';
    }
    if (mode === 'loading') {
      return '<div class="panel quota" aria-busy="true"><span class="sr-only">Speicher wird geladen</span><span class="skel line" style="width:40%"></span><span class="skel line" style="height:5px"></span><span class="skel line" style="width:25%"></span></div>';
    }
    const q = SC.QUOTA_DEFAULT, u = mode === 'near' ? 46.2 : mode === 'reached' ? 51.4 : mode === 'empty' ? 0 : 41.3;
    const cls = mode === 'reached' ? 'red' : mode === 'near' ? 'gold' : '';
    const line = mode === 'reached'
      ? '<div class="state-line red">' + SC.icon('alert') + '<b>Kontingent erreicht: Neue Aufnahmen beginnen erst wieder, wenn Platz frei ist.</b></div>'
      : mode === 'near' ? '<div class="state-line gold">' + SC.icon('alert') + '<b>Speicher fast voll</b></div>' : '';
    const free = u >= q ? '0 GB frei' : SC.fmt(q - u) + ' GB frei';
    return '<div class="panel quota" role="group" aria-label="Speicher des Kontos"><div class="between"><small>Speicher des Kontos</small><b class="num">' + SC.fmt(u) + ' / ' + q + ' GB</b></div>' +
      SC.meter(u / q * 100, cls) + '<div class="between"><small>' + free + '</small><small>Alle Profile</small></div>' + line + '</div>';
  };

  // Folgen mit Endzustand (eine laufende Folge steht in «Läuft gerade», nicht in «Fertig»).
  SC.finalEps = (x) => (x.eps || []).filter((e) => !['recording', 'planned', 'waiting'].includes(e.state));
  SC.itemState = (x) => {
    if (!x.eps) return x.state;
    const f = SC.finalEps(x);
    return (f.find((e) => e.state !== 'done') || { state: 'done' }).state;
  };
  SC.playable = (x) => ['done', 'incomplete', 'cancelled', 'recording'].includes(x.state || SC.itemState(x)) && x.hint !== 'fileMissing' && (x.size ?? 1) > 0;

  // Poster: Fläche mit Titel steht für ein echtes Poster; Sendung ohne Treffer bekommt die Ersatzkarte (E-M8).
  SC.posterImage = (x, opts = {}) => {
    let inner;
    if (x.kind === 'Sendung') {
      const big = x.pair ? esc(x.pair[0]) + '<br><span>–</span> ' + esc(x.pair[1]) : esc(x.title);
      const ch = SC.CH[x.ch];
      inner = '<span class="subst">' + (ch.nologo ? '<span class="subst-name">' + SC.icon('tv') + '<b>' + esc(ch.name) + '</b></span>' : SC.logo(x.ch)) + '<span class="sport-caption"><span class="sport-type">' + esc(x.over || SC.CH[x.ch].name) +
        '</span><strong>' + big + '</strong><span class="sport-meta">' + esc(x.date) + ' · ' + x.min + ' Min.</span></span></span>';
    } else {
      inner = '<span class="surf ' + (x.surf || 's0') + '"><span class="surf-label">Poster</span>' + esc(x.title) + '</span>';
    }
    const st = opts.state;
    const stateTag = st ? SC.stateTag(st, 'state') : '';
    const n = x.eps ? SC.finalEps(x).length : 0;
    const count = x.eps ? SC.tag(n + (n === 1 ? ' Folge' : ' Folgen'), 'count') : '';
    const prog = x.prog ? '<span class="poster-progress" role="img" aria-label="' + x.prog + ' % gesehen"><i style="width:' + x.prog + '%"></i></span>' : '';
    // Die Fläche steht für das Bild und ist für Bildschirmleser stumm; Zustand und Zahl der Folgen bleiben hörbar.
    return '<span class="poster-image"><span class="pi-art" aria-hidden="true">' + inner + '</span>' + stateTag + count + prog + '</span>';
  };
  // Karte nach 14.4: Bild, Titel, darunter Sender und Aufnahmezeit; Grund in einem Satz.
  SC.poster = (x, act = 'go', arg) => {
    const st = SC.itemState(x);
    const n = x.eps ? SC.finalEps(x).length : 0;
    const sub = SC.CH[x.ch].name + ' · ' + (x.eps ? n + (n === 1 ? ' Folge' : ' Folgen') : x.date);
    let reason = '';
    if (x.hint) reason = '<span class="reason">' + SC.HINT[x.hint] + '</span>';
    else if (x.eps && st !== 'done') { const k = SC.finalEps(x).filter((e) => e.state !== 'done').length; reason = '<span class="reason">' + k + (k === 1 ? ' Folge ' : ' Folgen ') + SC.STATE[st].word.toLowerCase() + '</span>'; }
    else if (st === 'incomplete') reason = '<span class="reason">' + SC.REASON[x.reason] + ' Es fehlen ' + x.missing + ' Min.</span>';
    else if (st === 'cancelled' || st === 'failed') reason = '<span class="reason">' + SC.REASON[x.reason] + (st === 'failed' ? ' Nicht abspielbar.' : '') + '</span>';
    // Kein aria-label: Der Name der Karte ist ihr sichtbarer Text (Zustand, Titel, Sender, Datum, Grund).
    return '<button type="button" class="poster" data-act="' + act + '" data-arg="' + esc(arg || '') + '">' + SC.posterImage(x, { state: st }) +
      '<span class="poster-title" title="' + esc(x.title) + '">' + esc(x.title) + '</span><small>' + esc(sub) + '</small>' + reason + '</button>';
  };

  // Läuft gerade (V3 liveCard), Bild durch Fläche ersetzt.
  SC.liveCard = (x, can) => '<div class="record-live">' + '<span class="surf ' + (x.surf || 's4') + '"></span>' +
    '<div class="live-info"><div class="between">' + SC.tag('Aufnahme läuft', 'red', 'dotfill') + '<small>' + SC.CH[x.ch].name + '</small></div><h2>' + esc(x.title) + '</h2>' +
    (x.ep ? '<small>' + esc(x.ep) + '</small>' : '') +
    '<div class="between"><small>' + x.elapsed + ' von ' + x.total + ' Min. · bis ' + x.end + '</small><small>' + SC.fmt(x.size) + ' GB</small></div><div style="margin:7px 0 10px">' + SC.meter(x.elapsed / x.total * 100) + '</div>' +
    (x.late ? '<div style="margin:0 0 10px">' + SC.reasonLine('Begann ' + x.late + ' Min. zu spät. Der Anfang fehlt.', 'gold', 'clock') + '</div>' : '') +
    '<div class="flex wrap">' + SC.btn('Von Beginn ansehen', 'go', 'primary', 'play', { 'data-arg': SC.vid('player-laufend') }) + (can ? SC.btn('Beenden', 'stop-active', '', 'stop', { 'data-arg': x.id }) : '') +
    '</div><small style="display:block;margin-top:9px">Erstellt von ' + esc(x.creator) + '</small></div></div>';

  SC.waitRow = (x, can) => '<div class="sched rich waiting"><div><small>Seit</small><b class="num" style="font-size:12px">' + esc(x.since) + '</b></div>' +
    SC.logo(x.ch) + '<div class="grow"><div class="sched-title">' + esc(x.title) + '</div><small>' + SC.CH[x.ch].name + ' · ' + esc(x.time) + ' · Erstellt von ' + esc(x.creator) + '</small>' +
    '<div class="sched-sub">' + SC.stateTag('waiting') + '<span class="note gold" style="margin:0">' + SC.WAIT[x.wait] + '</span></div></div>' +
    SC.ibtn('dots', 'plan-menu', 'Aufnahmeoptionen: ' + x.title, 'menu-btn', { 'data-arg': x.id }) + '</div>';

  SC.planRow = (x, opts = {}) => '<div class="sched rich"><div><small>' + esc(x.day) + '</small><b class="num" style="font-size:12px">' + esc(x.time.split('–')[0]) + '</b></div>' +
    SC.logo(x.ch) + '<div class="grow"><div class="sched-title">' + esc(x.title) + (x.ep && opts.ep !== false ? ' <span class="muted" style="font-weight:400">· ' + esc(x.ep) + '</span>' : '') + '</div><small>' + SC.CH[x.ch].name + ' · ' + (x.series ? 'Serienaufnahme' : 'Einzelaufnahme') + (opts.creator ? ' · Erstellt von ' + esc(x.creator) : '') + '</small>' +
    (opts.notes !== false && x.moved ? '<span class="note gold">' + SC.icon('clock') + ' Beginnt später: neu ' + x.moved.to + ' statt ' + x.moved.from + '. Die Aufnahme folgt der Sendung.</span>' : '') +
    (opts.notes !== false && x.overlap ? '<span class="note">Gleichzeitig mit «' + esc(x.overlap) + '». Beide werden aufgenommen, wenn genug Plätze beim Anbieter frei sind; sonst wartet eine.</span>' : '') +
    '</div>' + SC.ibtn('dots', 'plan-menu', 'Aufnahmeoptionen: ' + x.title, 'menu-btn', { 'data-arg': x.id }) + '</div>';

  // Serienregel als Zeile (Aufnahmebereich, Reiter «Serienregeln»): Zustand mit Wort, Hinweis in einem Satz.
  SC.ruleRow = (x, opts = {}) => {
    const s = SC.RULE_STATE[x.state];
    const gone = SC.CH[x.ch].gone;
    return '<div class="sched rule">' + SC.logo(x.ch) + '<div class="grow"><div class="sched-title">' + esc(x.title) + '</div><small>' + SC.CH[x.ch].name +
      (opts.full ? ' · Jede Folge einmal · Nur dieser Sender' : '') + '</small><small>' + (x.next ? 'Nächste Folge ' + esc(x.next) : 'Keine Folge geplant') + ' · ' + x.have + (x.have === 1 ? ' Folge vorhanden' : ' Folgen vorhanden') +
      (opts.full ? ' · Erstellt von ' + esc(x.creator) : '') + '</small>' + (s.hint && opts.full ? '<span class="note ' + (s.cls === 'red' ? 'red' : 'gold') + '">' + esc(s.hint) + '</span>' : '') + '</div>' +
      '<div class="flex">' + SC.tag(s.word, s.cls, s.ic) + (opts.full && opts.can ? SC.ibtn('trash', 'rule-delete', 'Serienregel löschen: ' + x.title, 'ghost', { 'data-arg': x.id }) : '') + '</div>' +
      (gone ? '' : '') + '</div>';
  };

  SC.skelRows = (n) => Array.from({ length: n }, () => '<span class="skel block" style="margin:0 0 4px"></span>').join('');
})(window.SC);
