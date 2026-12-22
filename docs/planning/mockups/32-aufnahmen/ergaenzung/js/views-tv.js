/* Ansichten der Android-TV-App: räumlicher Fokus, OK = Enter, Zurück = Esc oder Rücktaste, Menütaste = M,
   Aufnahmetaste = R. Bild 16:9 im Rahmen; Masse der TV-Shell (kleinste Schrift 13 sp), Kacheln und Reihen statt
   der Zeilen der Web-App (14.9). */
(function (SC) {
  const esc = SC.esc;
  const S = SC.state;
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const base = { device: 'tv' };
  const KEYS = [['Pfeile', 'Fokus bewegen'], ['OK (Enter)', 'auslösen'], ['Zurück (Esc)', 'eine Ebene zurück'], ['Menütaste (M)', 'Menü am Fokus'], ['Aufnahmetaste (R)', 'aufnehmen']];
  const VOR = 'Vorschlag der Ergänzung, mit der Freigabe angenommen (20. Dezember 2026)';
  const openCell = (r, c) => () => { const el = $('.cell[data-r="' + r + '"][data-c="' + c + '"]'); el.focus(); el.scrollIntoView({ block: 'nearest', inline: 'nearest' }); SC.openSelection(r, c, el); };
  const openRec = (r, c, quota) => () => { const el = $('.channel-main[data-key="ch-' + r + '"]'); el?.focus(); SC.openRecord({ r, c, trigger: el, quota }); };
  const openRecCell = (r, c, quota) => () => { const el = $('.cell[data-r="' + r + '"][data-c="' + c + '"]'); el?.focus(); el?.scrollIntoView({ block: 'nearest', inline: 'nearest' }); SC.openRecord({ r, c, trigger: el, quota }); };

  // Menü an der Senderzeile (Menütaste oder langes OK): dieselben Ziele wie die Knöpfe der Zeile.
  SC.ACT['chan-menu'] = (el) => {
    const i = +el.dataset.arg;
    const c = SC.CH[i];
    const fav = (S.v.fav || [1, 4]).includes(i);
    const a = SC.ACTIVE.find((x) => x.ch === i && SC.visible(x));
    const items = [['Schauen', 'play', 'menu-watch'], [fav ? 'Aus Favoriten entfernen' : 'Zu Favoriten', 'star', 'menu-fav']]
      .concat(S.noFolder ? [] : [a ? (SC.can(a) ? ['Aufnahme beenden', 'stop', 'menu-rec', true] : ['Aufnahme öffnen', 'play', 'menu-rec']) : ['Aufnehmen', 'rec', 'menu-rec']])
      .concat([['Programmführer', 'grid', 'menu-guide']]);
    SC.sideMenu({ title: c.name, head: '<p class="side-sub">' + (c.now ? 'Jetzt · ' + esc(c.now) : 'Keine Programmdaten') + '</p>', trigger: el,
      items: items.map(([t, ic, act, danger]) => '<button type="button" role="menuitem" class="' + (danger ? 'danger' : '') + '" data-act="' + act + '" data-arg="' + i + '">' + SC.icon(ic) + '<span class="mi-label">' + t + '</span></button>').join('') });
  };
  const rowMain = (i) => $('.channel-main[data-arg="' + i + '"]');
  SC.ACT['menu-watch'] = (el) => { const i = +el.dataset.arg; SC.closeTop(); SC.toast('Live startet jetzt: ' + SC.CH[i].name + '.'); };
  SC.ACT['menu-fav'] = (el) => { const i = +el.dataset.arg; SC.closeTop(); const f = S.v.fav || [1, 4]; S.v.fav = f.includes(i) ? f.filter((x) => x !== i) : f.concat(i); SC.rerender(); rowMain(i)?.focus(); SC.toast(S.v.fav.includes(i) ? 'Zu Favoriten hinzugefügt' : 'Aus Favoriten entfernt'); };
  SC.ACT['menu-rec'] = (el) => { const i = +el.dataset.arg; SC.closeTop(); SC.ACT['chan-rec'](rowMain(i)); };
  SC.ACT['menu-guide'] = () => { SC.closeTop(); SC.goto('tv/programm'); };

  // ---------- Fernsehen ----------
  SC.view({ ...base, id: 'tv/fernsehen', group: 'Fernsehen', topic: 'tv', nav: 'tv', label: 'Fernsehen: Senderliste und Aufnahmebereich', req: [18, 3],
    refs: 'E-M2; E-M4; Konzept 14.9; 21.5', keys: KEYS, focus: '.channel.last-seen .channel-main', summary: 'Ohne Live-Bild; Fokus auf dem zuletzt gesehenen Sender; Stern, dann Aufnahme',
    note: '«Fernsehen» öffnet die Senderliste mit dem Aufnahmebereich rechts, ohne Live-Bild (E-M2); der Fokus steht auf der Zeile des zuletzt gesehenen Senders. Die Zeile ist eine Zeile der TV-Shell: Nummer, Zeichen, Name, die laufende Sendung und ihr Fortschritt; «Danach» steht erst im Menü. Hier ist E-M4 wörtlich umgesetzt: Pfeil rechts führt von der Zeile zum Stern, dann zu «Aufnehmen», ein weiterer Druck in den Aufnahmebereich; Pfeil links führt zur zuletzt gewählten Zeile zurück. Heute öffnet Pfeil rechts den Programmführer und der Stern ist langes OK: wie beides zusammengeht, zeigt die Weiche «Senderzeile, Programmführer und Aufnahmebereich». Der Aufnahmebereich hat dieselben Blöcke wie im Web, als Kacheln und eine Reihe; ein Weg «Alle Aufnahmen» oben. Menütaste und langes OK öffnen an jeder Zeile das Menü mit Schauen, Favorit, Aufnehmen und Programmführer.',
    render: () => SC.tvPage() });
  SC.view({ ...base, id: 'tv/sofortaufnahme-ohne-programmdaten', group: 'Fernsehen', topic: 'nodata', nav: 'tv', back: 'tv/fernsehen', label: 'Sofortaufnahme ohne Programmdaten', req: [4],
    refs: 'Konzept 7.5, 14.5, 14.9', keys: KEYS, summary: 'Dauer wählen im TV-Dialog',
    note: 'Der Dialog in der TV-Form (wie TvDialog) im Bild: kein Schliessen-Kreuz, «Abbrechen» und Zurück schliessen. Die Dauer wählt man mit den Pfeilen.', render: () => SC.tvPage(), after: openRec(2, 1) });
  SC.view({ ...base, id: 'tv/kontingent-sofort', group: 'Fernsehen', topic: 'quota-now', nav: 'tv', back: 'tv/fernsehen', label: 'Kontingent erreicht: Sofortaufnahme', req: [5], init: { quota: 'reached', area: 'reached' },
    refs: 'E-M5; Konzept 14.5, 14.9', keys: KEYS, summary: 'Warnung, Knopf bleibt, Ablehnung als Meldung',
    note: 'Wie im Web: Die Warnung sagt, dass im Moment keine Aufnahme beginnen kann; «Aufnehmen» bleibt. Die Ablehnung des Servers erscheint als Meldung unten im Bild mit dem Weg zu den Aufnahmen.', render: () => SC.tvPage({ mode: 'reached' }), after: openRec(4, 1, true) });
  SC.view({ ...base, id: 'tv/kontingent-planen', group: 'Fernsehen', topic: 'quota-plan', nav: 'tv', back: 'tv/programm', label: 'Kontingent erreicht: Planen mit Warnung', req: [5], init: { quota: 'reached', area: 'reached' },
    refs: 'E-M5; Konzept 8.2, 14.5, 14.9', keys: KEYS, summary: 'Warnung oben im TV-Dialog, «Programmieren» bleibt',
    note: 'Aus dem Programmführer mit der Aufnahmetaste an einer künftigen Sendung. Nach E-M5 bleibt das Planen erlaubt; der TV-Dialog warnt oben: «Kontingent erreicht: Die Aufnahme beginnt erst, wenn Platz frei ist.» «Programmieren» bleibt, Zurück schliesst ohne Wirkung.',
    render: () => SC.guidePage(), after: openRecCell(0, 3, true) });

  // ---------- Programmführer ----------
  SC.view({ ...base, id: 'tv/programm', group: 'Programmführer', topic: 'guide', nav: 'tv', back: 'tv/fernsehen', label: 'Programmführer mit Kennzeichen', req: [1, 2],
    refs: 'E-M1; Konzept 14.3, 14.9', keys: KEYS, focus: '.cell[data-r="0"][data-c="2"]', summary: 'OK öffnet die Auswahl als Seitenmenü; Aufnahmetaste öffnet «Aufnahme programmieren»',
    note: 'Kennzeichen wie im Web, in der Grösse der TV-Shell. OK öffnet die Auswahl als Seitenmenü rechts (wie TvSideMenu) mit «Schauen» zuoberst. Die Aufnahmetaste der Fernbedienung (hier R) öffnet direkt den Dialog «Aufnahme programmieren» (21.5). Die Zeile von Info Rund ohne Programmdaten ist mit den Pfeilen erreichbar. Zurück führt zur Senderliste. Wohin der Knopf «Aufnahmen» gehört, zeigt die Weiche «Weg zu den Aufnahmen im Programmführer».',
    render: () => SC.guidePage() });
  SC.view({ ...base, id: 'tv/programm-auswahl-kuenftig', group: 'Programmführer', topic: 'sel-kuenftig', nav: 'tv', back: 'tv/programm', label: 'Auswahl: künftige Sendung (Seitenmenü)', req: [1],
    refs: 'E-M1; Konzept 14.3, 14.9', keys: KEYS, summary: '«Schauen» vorgewählt, darunter «Aufnehmen»',
    note: 'Seitenmenü rechts im Bild, «Schauen» hat den Fokus. Zurück schliesst ohne Wirkung; der Fokus steht wieder auf der Zelle.', render: () => SC.guidePage(), after: openCell(0, 2) });
  SC.view({ ...base, id: 'tv/programm-auswahl-aufnahme-laeuft', group: 'Programmführer', topic: 'sel-aufnahme-laeuft', nav: 'tv', back: 'tv/programm', label: 'Auswahl: Sendung wird aufgenommen', req: [1],
    refs: 'E-M1; Konzept 14.3, 14.9', keys: KEYS, summary: '«Aufnahme öffnen», «Aufnahme beenden», «Serienregel öffnen»',
    note: 'Wie im Web, als Seitenmenü.', render: () => SC.guidePage(), after: openCell(1, 1) });

  // ---------- Aufnahmen: Reihen (TvCardRow) oder Reiter ----------
  const row = (title, cards, extra = '', count, empty) => '<section class="tv-row" aria-label="' + title + '"><div class="between"><h2>' + title + (count != null ? ' <span class="tab-count">' + count + '</span>' : '') + '</h2>' + extra + '</div>' +
    (cards ? '<div class="row-scroll">' + cards + '</div>' : empty || SC.empty('Keine Einträge', '')) + '</section>';
  const blocks = (mode) => {
    const none = mode === 'empty';
    const act = none || mode === 'folder' ? [] : SC.ACTIVE.filter(SC.visible);
    const waits = none ? [] : mode === 'folder' ? SC.WAITING.map((w) => ({ ...w, wait: 'storage_unavailable' })) : SC.WAITING.filter(SC.visible);
    const plans = none ? [] : SC.PLANNED.filter(SC.visible), rules = none ? [] : SC.RULES.filter(SC.visible);
    const items = none ? [] : SC.fertigItems(SC.visibleItems());
    const chips = none ? '' : '<div class="chips" role="group" aria-label="Art der Aufnahme">' + [['alle', 'Alle'], ['Film', 'Filme'], ['Serie', 'Serien'], ['Sendung', 'Sendungen']].map(([k, t]) =>
      '<button type="button" class="pill' + ((S.v.filter || 'alle') === k ? ' active' : '') + '" aria-pressed="' + ((S.v.filter || 'alle') === k) + '" data-act="tv-filter" data-arg="' + k + '">' + t + '</button>').join('') + '</div>';
    const skel = (cls, n) => '<span class="skel ' + cls + '"></span>'.repeat(n);
    const fail = (name) => SC.notice('«' + name + '» liess sich nicht laden.', 'error', 'alert', SC.btn('Erneut versuchen', 'tv-retry', '', 'refresh'));
    const L = mode === 'loading';
    return {
      laeuft: ['Läuft gerade', L ? skel('tile', 1) : act.map((x) => SC.tvTile(x, 'live')).join(''), '', L ? null : act.length, SC.empty('Keine laufenden Aufnahmen', '')],
      geplant: ['Geplant', L ? skel('tile', 2) : mode === 'error' ? '' : waits.map((x) => SC.tvTile(x, 'wait')).join('') + plans.map((x) => SC.tvTile(x, 'plan')).join(''), '', L || mode === 'error' ? null : waits.length + plans.length,
        mode === 'error' ? fail('Geplant') : SC.empty('Keine geplanten Aufnahmen', '')],
      serienregeln: ['Serienregeln', L ? skel('tile', 1) : rules.map((x) => SC.tvTile(x, 'rule')).join(''), '', L ? null : rules.length, SC.empty('Keine Serienregeln', 'Eine Serienregel entsteht im Programmführer mit «Serie aufnehmen».')],
      fertig: ['Fertig', L ? skel('poster', 4) : mode === 'error' ? '' : items.map((x) => SC.poster(x, 'open-item', x.id)).join(''), L || mode === 'error' ? '' : chips, L || mode === 'error' ? null : (none ? 0 : SC.visibleItems().length),
        mode === 'error' ? fail('Fertig') : SC.empty(none ? 'Noch keine Aufnahmen' : 'Keine Aufnahmen in dieser Auswahl.', none ? 'Aufnahmen programmierst du im Programmführer oder im Menü einer Senderzeile.' : '')],
    };
  };
  SC.ACT['tv-filter'] = (el) => { S.v.filter = el.dataset.arg; SC.rerender(); $('[data-act="tv-filter"][data-arg="' + S.v.filter + '"]')?.focus(); };
  SC.ACT['tv-tab'] = (el) => { S.v.tvTab = el.dataset.arg; SC.rerender(); $('[data-act="tv-tab"][data-arg="' + S.v.tvTab + '"]')?.focus(); };
  SC.ACT['tv-retry'] = () => { SC.goto('tv/aufnahmen'); setTimeout(() => SC.toast('Neu geladen'), 30); };
  const ORDER = { a: ['laeuft', 'geplant', 'serienregeln', 'fertig'], c: ['laeuft', 'geplant', 'fertig', 'serienregeln'] };
  function recPage(mode = 'normal', variant = S.variant || 'a') {
    const b = blocks(mode);
    const qmode = { near: 'near', reached: 'reached', folder: 'folder', empty: 'empty', loading: 'loading' }[mode] || (S.v.area === 'reached' ? 'reached' : 'normal');
    const head = SC.heading('Aufnahmen', SC.go('Programmführer', 'tv/programm', '', 'grid'), 'Alle Aufnahmen deines Kontos') + SC.quotaBar(qmode);
    if (variant === 'b') {
      const t = S.v.tvTab || 'fertig';
      const tabs = '<nav class="tabs tv-tabs" aria-label="Bereiche der Aufnahmen">' + ['fertig', 'laeuft', 'geplant', 'serienregeln'].map((k) => '<button type="button" class="tab' + (k === t ? ' active' : '') + '"' + (k === t ? ' aria-current="page"' : '') + ' data-act="tv-tab" data-arg="' + k + '">' + b[k][0] + ' <span class="tab-count">' + b[k][3] + '</span></button>').join('') + '</nav>';
      return head + tabs + row(b[t][0], b[t][1], b[t][2], null, b[t][4]);
    }
    return head + ORDER[variant].map((k) => row(b[k][0], b[k][1], b[k][2], b[k][3], b[k][4])).join('');
  }
  SC.view({ ...base, id: 'tv/aufnahmen', group: 'Aufnahmen', topic: 'rec-done', nav: 'rec', label: 'Aufnahmen: Reihen oder Reiter (Weiche)', req: [9, 10, 11, 12, 18],
    refs: 'E-M3; E-M8; Konzept 14.1, 14.9', keys: KEYS, summary: 'Reihen je Bereich (TvCardRow); Filter an der Reihe «Fertig»',
    variants: [['a', 'Reihen in der Reihenfolge des Aufnahmebereichs', true], ['b', 'Reiter wie im Web'], ['c', 'Reihen wie 14.9 («Fertig» vor «Serienregeln»)']],
    changes: '(a) ändert die Reihenfolge der Reihen, die 14.9 nennt, im Konzepttext; (b) ersetzt die Reihen aus 14.9 durch Reiter; (c) entspricht dem Konzepttext.',
    note: 'Konzept 14.9 sagt «Reihen» und zugleich «Reiter und Filter wie im Web». (a) Reihen mit dem vorhandenen Baustein TvCardRow in der Reihenfolge des Aufnahmebereichs (14.1 verlangt dieselbe Reihenfolge auf allen Geräten): Läuft gerade, Geplant, Serienregeln, Fertig. Hoch und runter wechselt die Reihe, links und rechts wandert in ihr; alles ist ohne Wahl eines Reiters sichtbar. (b) Reiter wie im Web: eine Ebene mehr, dafür nur ein Bereich auf einmal und dieselbe Form wie im Web. (c) Reihen in der Reihenfolge, die 14.9 nennt. Die Filter «Alle», «Filme», «Serien», «Sendungen» stehen in allen Fällen an «Fertig». Empfehlung (a).',
    render: () => recPage() });
  const stateView = (id, label, mode, req, refs, summary, note, focus) => SC.view({ ...base, id: 'tv/' + id, group: 'Aufnahmen: Zustände', topic: 'tv-' + id, nav: 'rec', label, req, refs, keys: KEYS, summary, note, focus,
    render: () => recPage(mode, 'a') });
  stateView('aufnahmen-leer', 'Aufnahmen: noch keine Aufnahme', 'empty', [8], 'Konzept 14.2, 14.9', 'Jede Reihe mit ihrem Satz; Fokus auf «Programmführer»',
    'Noch keine Aufnahme im Konto: Jede Reihe zeigt ihren Satz statt Karten, die Filter fehlen. Weil keine Reihe etwas Fokussierbares hat, steht der Fokus auf «Programmführer» im Kopf; Hoch und links führen in die Leiste.', '.heading .btn');
  stateView('aufnahmen-laden', 'Aufnahmen: lädt', 'loading', [8], 'Konzept 14.9, 14.10', 'Ruhige Flächen in der Form der Kacheln; Fokus bleibt in der Leiste',
    'Während die Daten laden, zeigt jede Reihe Flächen in der Form ihrer Kacheln (im Produkt Skeleton der TV-Shell). Der Fokus bleibt auf «Aufnahmen» in der Leiste, bis Inhalt da ist, und springt nicht.', '.side .nav.active');
  stateView('aufnahmen-fehler', 'Aufnahmen: Fehler je Reihe', 'error', [8], 'Konzept 14.9, 14.10', 'Fehler je Reihe mit «Erneut versuchen», Fokus darauf',
    'Fehler stehen je Reihe: Hier liessen sich «Geplant» und «Fertig» nicht laden, «Läuft gerade» und «Serienregeln» schon. Der Fokus steht auf dem ersten «Erneut versuchen»; Hoch und runter erreichen die anderen Reihen. OK lädt neu.', '[data-act="tv-retry"]');
  stateView('speicher-fast-voll', 'Speicher fast voll', 'near', [6], 'Konzept 8.4, 14.9', 'Balken in Warnfarbe ab 90 % mit «Speicher fast voll»',
    'Wie im Web: Ab 90 % des Kontingents zeigt der Balken die Warnfarbe und den Satz «Speicher fast voll». Der Balken ist nicht fokussierbar; er steht unter dem Kopf.');
  stateView('kontingent-erreicht', 'Kontingent erreicht', 'reached', [6], 'Konzept 8.2, 8.4, 14.9', 'Balken rot mit «Kontingent erreicht: …»',
    'Bei erreichtem oder überschrittenem Kontingent: Balken rot, «0 GB frei» und der Satz «Kontingent erreicht: Neue Aufnahmen beginnen erst wieder, wenn Platz frei ist.» Laufende Aufnahmen laufen zu Ende.');
  stateView('ordner-nicht-verfuegbar', 'Aufnahmeordner nicht verfügbar', 'folder', [7], 'Konzept 8.4, 14.4, 14.9', 'Satz statt Balken, Wartende mit Grund',
    'Ist der Aufnahmeordner nicht verfügbar, steht das statt des Balkens. «Läuft gerade» ist leer; fällige Aufnahmen warten mit «Wartet auf den Aufnahmeordner.».');

  SC.view({ ...base, id: 'tv/serie', group: 'Aufnahmen', topic: 'series', nav: 'rec', back: 'tv/aufnahmen', label: 'Serie: Optionen je Folge', req: [13],
    refs: 'E-M6; Konzept 14.4, 14.9', keys: KEYS, summary: 'Knopf «Optionen» je Folge, dazu Menütaste und langes OK',
    note: 'Wie im Web: kein Löschen der ganzen Serie. Je Folge ein sichtbarer Knopf «Optionen»; Menütaste und langes OK auf «Abspielen» öffnen dasselbe Seitenmenü. Andere Formen zeigt die Weiche «Aktionen an Folge, Karte und Zeile».', render: () => SC.seriesPage({ anno: true }) });
  SC.view({ ...base, id: 'tv/serie-menue-folge', group: 'Aufnahmen', topic: 'series-menu', nav: 'rec', back: 'tv/serie', label: 'Serie: Seitenmenü einer Folge', req: [13],
    refs: 'E-M6; Konzept 14.9', keys: KEYS, summary: '«Abspielen», «Zuordnung korrigieren», «Löschen»',
    note: 'Seitenmenü der Folge E02 im Bild. Zurück schliesst es; der Fokus steht wieder auf «Optionen». «Zuordnung korrigieren» öffnet die eigene Seite der Korrektur.', render: () => SC.seriesPage(),
    after: () => { const el = $('[data-act="ep-menu"][data-arg="2"]'); el.focus(); SC.openEpMenu(2, el); } });
  SC.view({ ...base, id: 'tv/folge', group: 'Aufnahmen', topic: 'episode', nav: 'rec', back: 'tv/serie', label: 'Seite einer Folge mit allen Aktionen', req: [13],
    refs: 'E-M6; Konzept 14.9', keys: KEYS, summary: 'Jede Aktion auch ohne Geste erreichbar',
    note: 'Seite der Folge E02 mit «Abspielen», «Zuordnung korrigieren» und «Löschen» als Knöpfe. Sie gehört zu den Möglichkeiten (b) und (c) der Weiche «Aktionen an Folge, Karte und Zeile».',
    render: () => {
      const x = SC.ITEMS.find((i) => i.id === 'fluglinie'), e = x.eps.find((k) => k.n === 2);
      return '<div class="hero nophoto"><span class="surf ' + x.surf + '"></span><div class="hero-info"><div class="flex wrap">' + SC.tag('Folge') + SC.stateTag(e.state) + '</div><p class="sport-type big">Die Fluglinie · Staffel 1</p><h1>E02 · ' + esc(e.t) + '</h1>' +
        '<p class="muted">' + SC.CH[x.ch].name + ' · ' + e.date + ' · ' + e.min + ' Min. · Erstellt von ' + esc(x.creator) + '</p>' + (e.reason ? SC.reasonLine(SC.REASON[e.reason] + ' Es fehlen ' + e.missing + ' Min.', 'gold', 'half') : '') +
        '<div class="flex wrap hero-actions">' + SC.btn('Abspielen', 'outside', 'primary', 'play') + SC.btn('Zuordnung korrigieren', 'ep-match', '', 'edit', { 'data-arg': 2 }) + SC.btn('Löschen', 'ep-delete', 'danger', 'trash', { 'data-arg': 2 }) + '</div></div></div>';
    } });

  // Korrektur der Metadaten: eigene Seite mit der Texteingabe der Suche (14.9): Feld, «Tastatur des Geräts»,
  // «Spracheingabe», elf Spalten Tasten; Treffer ohne Bilder rechts.
  const KB = ['1234567890', 'qwertzuiop-', 'asdfghjkl._', 'yxcvbnm@:/&'];
  const ctx = () => SC.matchCtx || SC.MATCH_FLUG;
  const tvHits = (q) => {
    const c = ctx(), list = SC.hitList(q);
    const sel = S.v.hit ?? (list.findIndex(([t]) => c.current.startsWith(t + ' (')));
    return (list.length ? list.map(([t, y, k], i) => '<button type="button" class="tv-hit' + (sel === i ? ' on' : '') + '" aria-pressed="' + (sel === i) + '" data-act="tv-hit" data-arg="' + i + '"><b>' + esc(t) + '</b><small>' + y + ' · ' + k + '</small></button>').join('')
      : '<p class="description">' + (q.trim().length < 2 ? 'Gib mindestens zwei Zeichen ein.' : 'Kein Treffer für «' + esc(q) + '». Ohne Zuordnung bleibt die Aufnahme mit den Programmdaten.') + '</p>') +
      '<button type="button" class="tv-hit' + (sel === 'keep' ? ' on' : '') + '" aria-pressed="' + (sel === 'keep') + '" data-act="tv-hit" data-arg="keep"><b>Programmdaten behalten</b><small>' + (c.current.startsWith('Keine') ? 'Keine Zuordnung' : 'Entfernt die bestehende Zuordnung') + '</small></button>';
  };
  const typed = (fn) => { const f = $('#tvq'); f.value = fn(f.value); S.v.hit = undefined; $('#tv-hits').innerHTML = tvHits(f.value); };
  SC.ACT.kb = (el) => typed((v) => v + el.dataset.arg);
  SC.ACT['kb-del'] = () => typed((v) => v.slice(0, -1));
  SC.ACT['kb-space'] = () => typed((v) => v + ' ');
  SC.ACT['kb-clear'] = () => typed(() => '');
  SC.ACT['tv-hit'] = (el) => { S.v.hit = el.dataset.arg === 'keep' ? 'keep' : +el.dataset.arg; $$('.tv-hit').forEach((b) => { const on = b === el; b.classList.toggle('on', on); b.setAttribute('aria-pressed', String(on)); }); };
  SC.ACT['tv-match-save'] = () => { const back = ctx().back || 'tv/serie'; SC.goto(back); setTimeout(() => SC.toast('Zuordnung gespeichert'), 30); };
  document.addEventListener('input', (e) => { if (e.target.id === 'tvq') { S.v.hit = undefined; $('#tv-hits').innerHTML = tvHits(e.target.value); } });
  // Tastatur am Fernseher: ein druckbares Zeichen schreibt ins Feld, auch wenn der Fokus auf einer Taste steht.
  SC.keyHooks.push((e, top) => {
    if (top || S.view?.id !== 'tv/korrektur' || e.ctrlKey || e.metaKey || e.altKey || e.key.length !== 1 || /INPUT/.test(document.activeElement?.tagName)) return false;
    // Auf dieser Seite sind auch M und R Buchstaben, nicht Menü- und Aufnahmetaste der Vorschau.
    e.preventDefault(); typed((v) => v + e.key); return true;
  });
  SC.view({ ...base, id: 'tv/korrektur', group: 'Aufnahmen', topic: 'match', nav: 'rec', label: 'Metadaten korrigieren: eigene Seite', req: [13],
    refs: 'Konzept 14.6, 14.9', keys: [['Pfeile', 'Tasten, Feld, Treffer'], ['OK (Enter)', 'Taste oder Treffer wählen'], ['Tastatur', 'tippt direkt'], ['Zurück (Esc)', 'ohne Speichern zurück']],
    focus: '[data-act="kb"][data-arg="q"]', onBack: () => SC.goto(ctx().back || 'tv/serie'),
    summary: 'Texteingabe der Suche (Tastatur der TV-App, Tastatur des Geräts, Spracheingabe); Treffer ohne Bilder',
    note: 'Die Korrektur ist auf dem Fernseher eine eigene Seite, kein Dialog. Links die vorhandene Texteingabe der Suche: das Feld, «Tastatur des Geräts» (öffnet die Bildschirmtastatur des Systems) und «Spracheingabe», darunter die elf Spalten Tasten; eine Tastatur am Fernseher tippt direkt. Rechts, was zugeordnet ist, und die Treffer ohne Bilder (der Vertrag liefert keine), dazu «Programmdaten behalten». «Speichern» gilt nur für diese Folge bzw. Aufnahme; Zurück verlässt die Seite ohne Speichern. Probe: Tasten mit OK drücken oder auf der Tastatur tippen.',
    render: () => {
      const c = ctx();
      const keys = KB.map((r, ri) => '<div class="kb-row">' + [...r].map((k) => '<button type="button" class="kb-k" data-act="kb" data-arg="' + esc(k) + '">' + esc(k) + '</button>').join('') +
        (ri === 0 ? '<button type="button" class="kb-k" data-act="kb-del" aria-label="Zeichen löschen">' + SC.icon('backspace') + '</button>' : '') + '</div>').join('') +
        '<div class="kb-row last"><button type="button" class="kb-k wide2" data-act="note" data-arg="Zeichen #+= (wie in der Suche)">#+=</button><button type="button" class="kb-k wide6" data-act="kb-space">Leerzeichen</button><button type="button" class="kb-k wide3" data-act="kb-clear">' + SC.icon('x') + 'Leeren</button></div>';
      return SC.heading('Metadaten korrigieren', '', esc(c.what)) +
        '<div class="tv-match"><div class="tv-typing"><div class="tv-field"><label for="tvq">Suchbegriff</label><input id="tvq" type="search" value="' + esc(c.query) + '" autocomplete="off"></div>' +
        '<div class="flex">' + SC.btn('Tastatur des Geräts', 'note', '', 'keyboard', { 'data-arg': 'Öffnet die Bildschirmtastatur des Fernsehers' }) + SC.btn('Spracheingabe', 'note', '', 'mic', { 'data-arg': 'Spracheingabe des Fernsehers (wo vorhanden)' }) + '</div>' +
        '<div class="kb" role="group" aria-label="Tastatur">' + keys + '</div><p class="tv-hint">Tippen geht auch mit einer Tastatur am Fernseher.</p></div>' +
        '<div class="tv-hits-col"><div class="panel kv"><div class="rowstat"><span>Zugeordnet</span><b>' + esc(c.current) + '</b></div></div><h2>Treffer</h2><div id="tv-hits" class="tv-hits">' + tvHits(c.query) + '</div>' +
        '<p class="description">' + esc(c.scope) + '</p>' + SC.btn('Speichern', 'tv-match-save', 'primary', 'check') + '</div></div>';
    } });
  SC.view({ ...base, id: 'tv/ersatzkarte', group: 'Aufnahmen', topic: 'subst', nav: 'rec', back: 'tv/aufnahmen', label: 'Einzelheiten ohne Treffer (Ersatzkarte)', req: [11],
    refs: 'E-M8; Konzept 14.4, 14.9', keys: KEYS, focus: '.hero-actions .btn', summary: 'Senderzeichen statt Einzelbild; Aktionen als Knöpfe',
    note: 'Wie im Web: ohne Treffer bei den Metadaten kein Bild und kein Einzelbild aus dem Video, sondern die Ersatzkarte mit Senderzeichen, Oberzeile, Titel und Datum. «Zuordnung korrigieren» öffnet die eigene Seite der Korrektur; «Löschen» fragt im TV-Dialog nach.',
    render: () => SC.substPage('seewil') });
  SC.view({ ...base, id: 'tv/player-laufend', group: 'Aufnahmen', topic: 'player', nav: 'rec', back: 'tv/aufnahmen', label: 'Player der laufenden Aufnahme', req: [14],
    refs: 'Konzept 11.3, 14.5, 14.9', keys: KEYS, summary: 'Wachsende Zeitleiste im TV-Rahmen', note: 'Wie im Web; die Zeitleiste der TV-App mit dem aufgezeichneten Ende.', render: () => SC.playerRunning() });
  SC.view({ ...base, id: 'tv/eintrag', group: 'Aufnahmen', topic: 'rail', nav: 'tv', label: 'Eintrag «Aufnahmen» in der Leiste', req: [18],
    refs: 'Konzept 14.9, 14.10', keys: KEYS, focus: '.side .nav[data-arg="tv/aufnahmen"]', summary: '«Aufnahmen» direkt nach «Fernsehen», nur mit Fernsehrecht und Ordner',
    note: 'Nach der Rangregel entschieden (14.10, 14.9 [Mockup]): «Aufnahmen» ist ein eigener Eintrag der Leiste direkt nach «Fernsehen» und vor «Radio», wie im Web. Den Eintrag gibt es nur mit Fernsehrecht und festgelegtem Aufnahmeordner. Der Fokus steht hier auf dem Eintrag; OK öffnet die Seite «Aufnahmen».',
    render: () => SC.tvPage() });

  // ---------- Profile und Ordner ----------
  SC.view({ ...base, id: 'tv/ohne-fernsehrecht', group: 'Profile und Ordner', topic: 'noright', nav: 'home', profile: 'Ohne TV', noTvOk: true, label: 'Profil ohne Fernsehrecht', req: [15, 18],
    refs: 'Konzept 9.1; E-M7', keys: KEYS, summary: 'Leiste ohne «Fernsehen» und «Aufnahmen»; keine Statistik',
    note: 'Ohne Fernsehrecht fehlen «Fernsehen» und «Aufnahmen» in der Leiste. Statistik und Verwaltung gibt es auf dem Fernseher für kein Profil (E-M7).',
    render: () => SC.heading('Start') + '<section class="tv-row"><h2>Weiterschauen</h2><div class="row-scroll">' + ['s1', 's3', 's5', 's2'].map((k, i) => '<button type="button" class="poster" data-act="outside"><span class="poster-image"><span class="pi-art" aria-hidden="true"><span class="surf ' + k + '"></span></span></span><span class="poster-title">Titel ' + (i + 1) + ' der Bibliothek</span></button>').join('') + '</div></section>' });
  SC.view({ ...base, id: 'tv/fernsehen-ohne-aufnahmen', group: 'Profile und Ordner', topic: 'nofolder', nav: 'tv', noFolder: true, label: 'Fernsehen ohne Aufnahmen (kein Ordner)', req: [15, 18],
    refs: 'Konzept 14.2, 18', keys: KEYS, summary: 'Nur die Senderliste, kein Eintrag «Aufnahmen»', focus: '.channel.last-seen .channel-main',
    note: 'Ohne Aufnahmeordner: kein Bereich, kein Knopf «Aufnehmen», kein Eintrag «Aufnahmen» in der Leiste; die Aufnahmetaste tut nichts.', render: () => SC.tvPage() });

  // ---------- Weichen ----------
  const W = 'Entschiedene Weichen';
  // Senderzeile, Weg zum Programmführer, Weg in den Aufnahmebereich.
  const rowKeys = { a: 'Rechts: Programmführer an dieser Zeile · Aufnahmetaste (R): Aufnehmen · Hoch zum Kopf: «Aufnahmen»', b: 'Rechts: Stern, dann Aufnehmen, dann Aufnahmebereich · Programmführer: Taste Guide oder Knopf im Kopf', c: 'Rechts: Programmführer · Menütaste (M): Favorit, Aufnehmen, Programmführer · Hoch zum Kopf: «Aufnahmen»' };
  SC.keyHooks.push((e, top) => {
    if (top || S.view?.id !== 'tv/weiche-senderzeile' || S.variant === 'b') return false;
    const el = document.activeElement;
    if (!el?.classList.contains('channel-main')) return false;
    if (e.key === 'ArrowRight') { e.preventDefault(); SC.goto('tv/programm'); setTimeout(() => SC.toast('Rechts öffnet den Programmführer an der Zeile (wie heute).'), 30); return true; }
    if (S.variant === 'a' && ['r', 'R', 'MediaRecord'].includes(e.key)) { e.preventDefault(); SC.openRecord({ r: +el.dataset.arg, c: 1, trigger: el }); return true; }
    return false;
  });
  SC.view({ ...base, id: 'tv/weiche-senderzeile', group: W, topic: 'w-row', nav: 'tv', label: 'Weiche: Senderzeile, Programmführer und Aufnahmebereich', req: [3, 18],
    refs: 'E-M4; Konzept 14.9; ' + VOR, keys: KEYS, focus: '.channel.last-seen .channel-main', summary: 'Wie Stern, Aufnahme, Programmführer und Bereich auf der Fernbedienung zusammengehen',
    variants: [['a', 'Aufnahmetaste, Rechts bleibt Programmführer'], ['b', 'Rechts in die Zeile (E-M4 wörtlich)', true], ['c', 'Menütaste an der Zeile, Rechts bleibt Programmführer']],
    changes: '(a) und (c) schränken E-M4 für den Fernseher ein: Die Zeile hat keinen sichtbaren Aufnahmeknopf. (b) ändert die heutige Bedeutung von «Rechts» (heute: Programmführer) und den Test der TV-Senderliste dazu.',
    note: 'Heute ist der Stern langes OK und Pfeil rechts öffnet den Programmführer an der Zeile. (a) Rechts bleibt der Programmführer; aufgenommen wird mit der Aufnahmetaste (und einer Aktion für den Bildschirmleser), der Stern bleibt langes OK. Der Bereich ist über den Knopf «Aufnahmen» im Kopf erreichbar (Hoch aus der ersten Zeile). Fernbedienungen ohne Aufnahmetaste nehmen nur im Programmführer auf. (b) E-M4 wörtlich: Rechts führt zum Stern, dann zu «Aufnehmen», dann in den Bereich; der Programmführer über die Taste Guide oder den Knopf «Programmführer» im Kopf. (c) Rechts bleibt der Programmführer; die Menütaste öffnet an der Zeile ein Menü mit Favorit, Aufnehmen und Programmführer; der Bereich über den Kopf. Empfehlung (b): Sie setzt E-M4 ohne Einschränkung um, und jede Aktion bleibt ohne versteckte Taste erreichbar; das Menü aus (c) gibt es zusätzlich.',
    render: () => {
      S.v.tvRow = S.variant;
      const head = SC.heading('Fernsehen', (S.variant !== 'b' ? SC.go('Aufnahmen', 'tv/aufnahmen', '', 'rec') : '') + SC.go('Programmführer', 'tv/programm', '', 'grid'));
      return head + '<p class="tv-keyline">' + SC.icon('info') + esc(rowKeys[S.variant]) + '</p><div class="cols">' + SC.channelList({ lastSeen: true }) + SC.recArea() + '</div>';
    } });
  // Rahmen der Fernsehseite.
  SC.view({ ...base, id: 'tv/weiche-rahmen', group: W, topic: 'w-frame', nav: 'tv', label: 'Weiche: Rahmen der Fernsehseite', req: [18],
    refs: 'E-M2; Konzept 14.9; ' + VOR, keys: KEYS, focus: '.channel.last-seen .channel-main', summary: 'Liste mit Leiste und Bild als eigene Seite, oder eine Seite ohne Leiste',
    variants: [['a', 'Zwei Seiten: Liste mit Leiste, Bild ohne', true], ['b', 'Eine Seite ohne Leiste wie heute']],
    chromeless: () => S.variant === 'b',
    changes: '(a) ändert die heutige Fernsehseite der TV-App (eine Seite ohne Leiste) in zwei Seiten; (b) behält sie und weicht von «Rahmen aus der TV-Shell» in 14.9 ab.',
    note: 'In der TV-Shell hat eine Seite die Leiste ganz oder gar nicht. (a) Zwei Seiten: Die Liste hat die Leiste (14.9 «Rahmen aus der TV-Shell»), das Live-Bild ist eine eigene Seite ohne Leiste; Zurück vom Bild führt auf die Liste. (b) Eine Seite ohne Leiste wie heute; die Liste füllt den ganzen Schirm, die Leiste erreicht man nur über Zurück. Ein Bild über der Liste gibt es nicht: Es belegte schon beim Öffnen einen Platz beim Anbieter (gegen E-M2). Empfehlung (a).',
    render: () => {
      const list = SC.channelList({ lastSeen: true });
      if (S.variant === 'b') return SC.heading('Fernsehen', SC.go('Programmführer', 'tv/programm', '', 'grid')) + '<div class="cols">' + list + SC.recArea() + '</div>';
      return SC.heading('Fernsehen', SC.go('Programmführer', 'tv/programm', '', 'grid')) + '<p class="tv-keyline">' + SC.icon('info') + 'OK auf einem Sender öffnet das Bild als eigene Seite ohne Leiste; Zurück führt hierher.</p><div class="cols">' + list + SC.recArea() + '</div>';
    } });
  // Zurück aus dem Fernsehen.
  SC.view({ ...base, id: 'tv/weiche-zurueck', group: W, topic: 'w-back', nav: 'tv', label: 'Weiche: Zurück aus dem Fernsehen', req: [18],
    refs: 'Konzept 14.9; 21.5; ' + VOR, keys: [['Zurück (Esc)', 'ausprobieren']], focus: '.channel.last-seen .channel-main', summary: 'Zur Leiste oder zu Start',
    variants: [['a', 'Zurück führt zu Start wie in der Shell', true], ['b', 'Zurück führt zuerst in die Leiste']],
    changes: '(a) behält das heutige Verhalten der TV-Shell; (b) ändert es für die Fernsehseite (ein Druck mehr bis Start).',
    onBack: () => {
      const railBtn = $('.side .nav.active');
      if (S.variant === 'b' && document.activeElement !== railBtn) { railBtn?.focus(); SC.toast('Fokus in der Leiste auf «Fernsehen». Ein weiteres Zurück führt zu Start.'); return; }
      SC.toast('Start (Seite der TV-Shell)');
    },
    note: 'In der Shell führt Zurück heute von jeder Seite der Leiste zu Start. (a) Wie die Shell: Zurück führt zu Start, gleich wie auf Filme oder Radio. (b) Zurück führt zuerst in die Leiste auf «Fernsehen», ein zweites Zurück zu Start; ein Druck mehr, nur auf dieser Seite. Probe: Esc drücken. Empfehlung (a): dieselbe Regel auf allen Seiten der Leiste.',
    render: () => SC.tvPage() });
  // Knopf «Aufnahmen» im Programmführer.
  SC.view({ ...base, id: 'tv/weiche-programm-aufnahmen', group: W, topic: 'w-guide-btn', nav: 'tv', back: 'tv/fernsehen', label: 'Weiche: Weg zu den Aufnahmen im Programmführer', req: [1],
    refs: 'Konzept 14.3, 14.9; ' + VOR, keys: KEYS, focus: '.cell[data-r="0"][data-c="2"]', summary: 'Eintrag im Menü der Zelle, Knopf im Kopf oder weglassen',
    variants: [['a', 'Eintrag «Alle Aufnahmen» in der Auswahl'], ['b', 'Knopf im Kopf, Hoch aus der ersten Zeile', true], ['c', 'Weglassen, Weg über die Leiste']],
    changes: '(a) verlängert die Auswahl aus 14.3 auf dem Fernseher um einen Eintrag; (b) macht im Programmführer der TV-App neben dem Raster einen Knopf fokussierbar; (c) lässt den Knopf «Aufnahmen» aus 14.10 auf dem Fernseher weg.',
    note: 'Im Programmführer ist heute nur das Raster fokussierbar. (a) Die Auswahl jeder Sendung hat unten den Eintrag «Alle Aufnahmen». (b) Ein Knopf «Aufnahmen» im Kopf; Hoch aus der ersten Zeile erreicht ihn (wie im Web). (c) Kein Knopf; die Aufnahmen erreicht man über den Eintrag in der Leiste. Empfehlung (b).',
    render: () => { S.v.selAllRec = S.variant === 'a'; S.v.guideNoRecBtn = S.variant !== 'b'; return SC.guidePage(); } });
  // Aufnehmen im Live-Bild ohne Aufnahmetaste.
  SC.ACT['live-menu'] = (el) => SC.sideMenu({ title: 'Hafen 1', head: '<p class="side-sub">Hafenkommissar · bis 21:00</p>', trigger: el,
    items: [['Aufnehmen', 'rec', 'live-rec-tv'], ['Tonspur', 'audio', 'note'], ['Untertitel', 'list', 'note'], ['Senderliste', 'list', 'note']].map(([t, ic, act]) => '<button type="button" role="menuitem" data-act="' + act + '" data-arg="' + t + ' (heute)">' + SC.icon(ic) + '<span class="mi-label">' + t + '</span></button>').join('') });
  SC.ACT['live-rec-tv'] = (el) => { SC.closeTop(); const t = $('.tv-live-surface') || el; SC.openRecord({ r: 4, c: 1, trigger: t }); };
  SC.view({ ...base, id: 'tv/weiche-live-aufnehmen', group: W, topic: 'w-live-rec', nav: 'tv', back: 'tv/fernsehen', label: 'Weiche: Aufnehmen im Live-Bild ohne Aufnahmetaste', req: [14],
    refs: 'Konzept 11.5, 14.5, 14.9; ' + VOR, keys: KEYS, chromeless: true, summary: 'Knopf in der Senderliste über dem Bild, Menütaste oder Knöpfe in der Einblendung',
    variants: [['a', 'Knopf «Aufnehmen» im Kopf der Senderliste', true], ['b', 'Menütaste öffnet ein Menü'], ['c', 'Einblendung mit fokussierbaren Knöpfen']],
    changes: '(a) ergänzt die heutige Senderliste über dem Bild um einen Knopf; (b) gibt der Menütaste im Live-Bild eine neue Wirkung; (c) ändert das Tastenmodell aus 11.5 und dessen Test.',
    focus: '.tv-live-surface, .tv-overlay-list button',
    note: 'Im Live-Bild nimmt die Einblendung heute keinen Fokus, und OK öffnet die Senderliste über dem Bild. (a) Im Kopf dieser Liste steht neben «Tonspur» der Knopf «Aufnehmen»; OK, dann Hoch, dann OK. (b) Die Menütaste öffnet ein Menü mit «Aufnehmen», «Tonspur», «Untertitel»; versteckt, wenn man die Taste nicht kennt. (c) Die Einblendung bekommt fokussierbare Knöpfe. Mit Aufnahmetaste geht es in allen drei Fällen direkt. Empfehlung (a).',
    render: () => {
      const surface = '<button type="button" class="tv-live-surface" data-act="' + (S.variant === 'b' ? 'live-menu' : 'note') + '" data-menu="live-menu" data-arg="OK öffnet die Senderliste über dem Bild (heute)" aria-label="Live-Bild Hafen 1"></button>';
      const overlayList = '<div class="tv-overlay-list"><div class="flex">' + SC.btn('Tonspur', 'note', '', 'audio', { 'data-arg': 'Tonspur (heute)' }) + SC.btn('Aufnehmen', 'live-rec-tv', '', 'rec') + '</div>' +
        [4, 5, 6, 7].map((i) => '<button type="button" class="ol-row' + (i === 4 ? ' on' : '') + '" data-act="note" data-arg="Umschalten (heute)">' + SC.logo(i) + '<span>' + SC.CH[i].name + '</span></button>').join('') + '</div>';
      const osd = '<div class="tv-osd"><b>Hafenkommissar</b><small>Hafen 1 · Folge 12 · bis 21:00</small>' + (S.variant === 'c' ? '<div class="flex">' + SC.btn('Aufnehmen', 'live-rec-tv', '', 'rec') + SC.btn('Tonspur', 'note', '', 'audio', { 'data-arg': 'Tonspur (heute)' }) + SC.btn('Senderliste', 'note', '', 'list', { 'data-arg': 'Senderliste (heute)' }) + '</div>' : '') + '</div>';
      const hint = S.variant === 'b' ? '<p class="tv-osd-hint">' + SC.icon('dots') + 'Menütaste (M): Aufnehmen, Tonspur, Untertitel</p>' : '';
      return '<h1 class="sr-only">Live-Bild Hafen 1</h1><div class="tv-live full"><span class="surf s1"></span>' + (S.variant === 'c' ? '' : surface) + '<span class="tv-live-tag">' + SC.tag('LIVE · ' + SC.CH[4].name, 'red') + '</span>' + (S.variant === 'a' ? overlayList : '') + osd + hint + '</div>';
    } });
  // Aktionen an Karte, Zeile und Folge.
  SC.view({ ...base, id: 'tv/weiche-aktionen', group: W, topic: 'w-actions', nav: 'rec', back: 'tv/aufnahmen', label: 'Weiche: Aktionen an Folge, Karte und Zeile', req: [13],
    refs: 'E-M6; Konzept 14.9; ' + VOR, keys: KEYS, summary: 'Knopf neben der Zeile, Menütaste mit Seite, oder nur die Seite',
    variants: [['a', 'Knopf «Optionen» neben der Zeile'], ['b', 'Menütaste oder langes OK, dazu die Seite der Folge', true], ['c', 'Nur auf der Seite der Folge']],
    changes: '(a) und (b) bringen in die TV-App Neues, das es heute nicht gibt (Knopf neben einer Zeile bzw. Menü und langes OK an Karten); (c) braucht eine neue Seite je Folge.',
    note: 'Die TV-App hat heute kein Menü an einer Karte und kein langes OK an Karten. (a) Ein Knopf «Optionen» neben jeder Zeile wie «Zurückziehen» bei den Wünschen; geht für Zeilen, nicht für Karten in einer Reihe. (b) Menütaste oder langes OK öffnen ein Seitenmenü (TvSideMenu); dieselben Aktionen stehen auch auf der Seite der Folge, damit keine nur über eine Geste erreichbar ist. (c) Keine Menüs; OK öffnet die Seite der Folge mit allen Aktionen. Empfehlung (b).',
    render: () => { S.v.tvEp = S.variant; return SC.seriesPage(); } });
})(window.SC);
