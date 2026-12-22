/* Ansichten der Android-Handy-App. Berühren = Klick; Aktionen als Tafel von unten (14.8 [A]).
   Bedienziele mindestens 48 dp (Rahmen 420 px für 412 dp, also rund 1 px je dp). */
(function (SC) {
  const S = SC.state;
  const $ = (s, r = document) => r.querySelector(s);
  const VOR = 'Vorschlag der Ergänzung, mit der Freigabe angenommen (20. Dezember 2026)';
  const openCell = (r, c) => () => { const el = $('.cell[data-r="' + r + '"][data-c="' + c + '"]'); el.scrollIntoView({ block: 'center', inline: 'center' }); SC.openSelection(r, c, el); };
  const openRec = (r, c, quota) => () => { const el = $('.channel-main[data-key="ch-' + r + '"]'); SC.openRecord({ r, c, trigger: el, quota }); };
  const em2 = '<div class="anno-legend">' + SC.icon('tv') + '<span><b>E-M2</b> «Fernsehen» öffnet die Senderliste mit dem Aufnahmebereich, ohne Live-Bild. Live startet erst, wenn du einen Sender antippst. Der zuletzt gesehene Sender ist markiert.</span></div>';
  const base = { device: 'handy' };

  SC.view({ ...base, id: 'handy/fernsehen', group: 'Fernsehen', topic: 'tv', nav: 'tv', label: 'Fernsehen ohne Live-Bild, Leiste des Fernsehens', req: [18, 3],
    refs: 'E-M2; E-M4; Konzept 14.8; 21.5', summary: 'Senderliste mit «Zuletzt gesehen», darunter der Aufnahmebereich; Leiste «Fernsehen», «Programm», «Aufnahmen»',
    note: 'Gegen das heutige Verhalten der App (sofort der letzte Sender) öffnet «Fernsehen» die Senderliste mit dem Aufnahmebereich darunter und belegt keinen Platz beim Anbieter. Der zuletzt gesehene Sender trägt «Zuletzt gesehen»; Antippen startet ihn. Unten ersetzt die Leiste «Fernsehen», «Programm», «Aufnahmen» die Unterleiste der App; deren Hauptziele erreicht man über Zurück (Pfeil oben links). Kein Eintrag «Statistik» (E-M7). Senderzeile: Stern, dann Aufnahme (E-M4), je 48 dp gross und mit Abstand, damit kein Tipp den Nachbarn trifft. Wo der Bereich bei langer Liste steht und wo das Live-Bild erscheint, zeigen die Weichen «Aufnahmebereich unter einer langen Liste» und «Live-Bild nach der Senderwahl».',
    render: () => em2 + SC.tvPage() });
  SC.view({ ...base, id: 'handy/programm', group: 'Programmführer', topic: 'guide', nav: 'guide', label: 'Programm mit Kennzeichen', req: [2, 18],
    refs: 'E-M1; Konzept 14.3, 14.8', summary: 'Kennzeichen wie im Web; Antippen öffnet die Tafel',
    note: 'Der vorhandene Programmführer der App mit den Kennzeichen «Geplant», «Läuft», «Serie». Antippen einer Sendung öffnet wie heute die Tafel, neu mit den Aufnahme-Aktionen.', render: () => SC.guidePage() });
  SC.view({ ...base, id: 'handy/programm-tafel-kuenftig', group: 'Programmführer', topic: 'sel-kuenftig', nav: 'guide', label: 'Tafel: künftige Sendung', req: [1, 18],
    refs: 'E-M1; Konzept 14.3, 14.8', summary: '«Schauen» zuoberst, darunter «Aufnehmen»',
    note: 'Dieselben Wörter und dieselbe Reihenfolge wie die Auswahl im Web: «Schauen», dann «Aufnehmen». «Abbrechen» oder Wischen nach unten schliesst ohne Wirkung.', render: () => SC.guidePage(), after: openCell(0, 2) });
  SC.view({ ...base, id: 'handy/programm-tafel-geplant', group: 'Programmführer', topic: 'sel-serie', nav: 'guide', label: 'Tafel: geplante Folge einer Serienregel', req: [1, 18],
    refs: 'E-M1; Konzept 14.3, 14.8', summary: '«Aufnahme öffnen», «Aufnahme absagen», «Serienregel öffnen»',
    note: 'Geplante Folge aus einer Serienregel: «Schauen», «Aufnahme öffnen», mit Recht «Aufnahme absagen», dazu «Serienregel öffnen».', render: () => SC.guidePage(), after: openCell(1, 2) });
  SC.view({ ...base, id: 'handy/sofortaufnahme-ohne-programmdaten', group: 'Fernsehen', topic: 'nodata', nav: 'tv', label: 'Sofortaufnahme ohne Programmdaten (Tafel)', req: [4],
    refs: 'Konzept 7.5, 14.5, 14.8', summary: 'Derselbe Inhalt wie der Dialog, als Tafel von unten',
    note: 'Auf dem Handy erscheint der Dialog «Sendung aufnehmen» als Tafel von unten mit denselben Inhalten: Dauer 30, 60, 90, 120 oder 180 Min.', render: () => SC.tvPage(), after: openRec(2, 1) });
  SC.view({ ...base, id: 'handy/kontingent-sofort', group: 'Fernsehen', topic: 'quota-now', nav: 'tv', label: 'Kontingent erreicht: Sofortaufnahme', req: [5], init: { quota: 'reached', area: 'reached' },
    refs: 'E-M5; Konzept 14.5, 14.8', summary: 'Warnung, Knopf bleibt, Ablehnung als Leiste',
    note: 'Wie im Web: Die Warnung sagt, dass im Moment keine Aufnahme beginnen kann; «Aufnehmen» bleibt. Die Ablehnung des Servers erscheint als Leiste über der Unterleiste mit dem Weg zu den Aufnahmen.',
    render: () => SC.tvPage({ mode: 'reached' }), after: openRec(4, 1, true) });

  SC.view({ ...base, id: 'handy/aufnahmen', group: 'Aufnahmen', topic: 'rec-done', nav: 'rec', label: 'Aufnahmen: Fertig mit Filtern und Suche', req: [9, 10, 11, 18],
    refs: 'E-M3; E-M8; Konzept 14.4, 14.8', summary: 'Wie im Web, zwei Karten je Reihe',
    note: 'Reiter, Filter «Alle», «Filme», «Serien», «Sendungen», Suche, Etiketten und Ersatzkarten wie im Web. Die vier Reiter mit Zahl müssen auf 412 dp auch bei 200 % Schrift passen; sie dürfen dann waagrecht rollen. Filter sind sichtbar 32 dp hoch, ihr Bedienziel 48 dp.', render: () => SC.libraryPage('fertig') });
  SC.view({ ...base, id: 'handy/aufnahmen-laeuft', group: 'Aufnahmen', topic: 'rec-live', nav: 'rec', label: 'Aufnahmen: Läuft gerade', req: [],
    refs: 'Konzept 14.4, 14.8', summary: 'Karten wie im Aufnahmebereich', note: 'Wie im Web.', render: () => SC.libraryPage('laeuft') });
  SC.view({ ...base, id: 'handy/aufnahmen-geplant', group: 'Aufnahmen', topic: 'rec-plan', nav: 'rec', label: 'Aufnahmen: Geplant mit Wartegründen', req: [12],
    refs: 'Konzept 7.1, 14.4, 14.8', summary: 'Wartende zuerst; Menü «…» als Tafel',
    note: 'Wie im Web; das Menü «…» öffnet «Geplante Aufnahme» als Tafel von unten.', render: () => SC.libraryPage('geplant', { allWaits: true }) });
  SC.view({ ...base, id: 'handy/aufnahmen-serienregeln', group: 'Aufnahmen', topic: 'rec-rules', nav: 'rec', label: 'Aufnahmen: Serienregeln', req: [12],
    refs: 'Konzept 7.6, 14.4', summary: 'Zustand der Regel mit Wort', note: 'Wie im Web.', render: () => SC.libraryPage('serienregeln') });
  SC.view({ ...base, id: 'handy/serie', group: 'Aufnahmen', topic: 'series', nav: 'rec', label: 'Serie: Menü je Folge', req: [13],
    refs: 'E-M6; Konzept 14.4, 14.8', summary: 'Kein Löschen der ganzen Serie; «…» je Folge öffnet eine Tafel',
    note: 'Wie im Web; das Menü einer Folge ist eine Tafel von unten.', render: () => SC.seriesPage({ anno: true }) });
  SC.view({ ...base, id: 'handy/serie-menue-folge', group: 'Aufnahmen', topic: 'series-menu', nav: 'rec', label: 'Serie: Tafel einer Folge', req: [13],
    refs: 'E-M6; Konzept 14.8', summary: '«Abspielen», «Zuordnung korrigieren», «Löschen»',
    note: 'Tafel der Folge E02 mit den drei Aktionen, die nur für diese Folge gelten.', render: () => SC.seriesPage(), after: () => SC.openEpMenu(2, $('[data-act="ep-menu"][data-arg="2"]')) });
  SC.view({ ...base, id: 'handy/korrektur', group: 'Aufnahmen', topic: 'match', nav: 'rec', label: 'Metadaten korrigieren: Tafel in voller Höhe', req: [13],
    refs: 'Konzept 14.6, 14.8; 21.5', summary: 'Suchfeld oben, Treffer ohne Bilder',
    note: 'Die Korrektur der Metadaten ist auf dem Handy eine Tafel in voller Höhe mit dem Suchfeld oben, damit die Bildschirmtastatur die Treffer nicht verdeckt. Oben steht, was zugeordnet ist; die Treffer haben keine Bilder (der Vertrag liefert keine).',
    render: () => SC.seriesPage(), after: () => { const b = document.createElement('button'); b.dataset.arg = '2'; SC.ACT['ep-match'](b); } });
  SC.view({ ...base, id: 'handy/ersatzkarte', group: 'Aufnahmen', topic: 'subst', nav: 'rec', label: 'Einzelheiten ohne Treffer (Ersatzkarte)', req: [11],
    refs: 'E-M8; Konzept 14.4, 14.8', summary: 'Ersatzkarte oben statt Einzelbild, darunter Titel und Aktionen',
    note: 'Wie im Web, untereinander: oben die Ersatzkarte mit Senderzeichen (kein Einzelbild aus dem Video), darunter Oberzeile, Titel, Zeile, Beschreibung und die Knöpfe. «Zuordnung korrigieren» öffnet die Tafel in voller Höhe; «Löschen» fragt in einer Tafel nach.',
    render: () => SC.substPage('seewil') });
  SC.view({ ...base, id: 'handy/player-laufend', group: 'Aufnahmen', topic: 'player', nav: 'rec', label: 'Player der laufenden Aufnahme', req: [14],
    refs: 'Konzept 11.3, 14.5, 14.8', summary: 'Wachsende Zeitleiste', note: 'Wie im Web, im Handy-Rahmen.', render: () => SC.playerRunning() });

  // Meldungen zu Aufnahmen (Konzept 15): Mitteilung des Systems ohne Titel, unter «Benachrichtigungen» mit Titel.
  SC.view({ ...base, id: 'handy/meldung', group: 'Meldungen', topic: 'inbox', nav: '', appBar: true, label: 'Meldung: Aufnahme fehlgeschlagen, unvollständig', req: [],
    refs: 'Konzept 14.8, 15; 14.10', summary: 'Mitteilung ohne Titel; unter «Benachrichtigungen» mit Titel; Antippen öffnet die Aufnahme',
    note: 'Oben die Mitteilung des Systems (Push): Sie nennt keinen Titel, weil sie auf einem Gerät erscheinen kann, das ein Kind benutzt (K32-S-08 in Konzept 15). Antippen öffnet die Aufnahmen (14.8). Darunter die vorhandene Seite «Benachrichtigungen» der App mit den zwei neuen Arten recording_failed und recording_incomplete; hier stehen Titel und Grund, weil der Server beim Lesen die Sichtbarkeit neu prüft. Mit dem Vorschau-Profil «Kinderprofil» verschwindet der Eintrag zur Serie (Freigabe ab 12).',
    render: () => '<button type="button" class="sys-note" data-act="go" data-arg="handy/aufnahmen"><span class="sys-app">' + SC.icon('bell') + 'Slouchcat · jetzt</span><b>Eine Aufnahme ist fehlgeschlagen.</b><span>Einzelheiten unter Fernsehen › Aufnahmen.</span></button>' + SC.inboxPage() });

  SC.view({ ...base, id: 'handy/ohne-fernsehrecht', group: 'Profile und Ordner', topic: 'noright', nav: 'Mehr', appBar: true, profile: 'Ohne TV', noTvOk: true, label: 'Profil ohne Fernsehrecht: «Mehr» ohne «Fernsehen»', req: [15, 18],
    refs: 'Konzept 9.1; E-M7', summary: 'Unterleiste der App, kein «Fernsehen», keine Statistik, keine Verwaltung',
    note: 'Ohne Fernsehrecht hat die App weder «Fernsehen» noch «Aufnahmen». Die Unterleiste der App bleibt (Start, Suche, Downloads, Wünsche, Mehr); unter «Mehr» fehlt «Fernsehen». «Statistik» und «Verwaltung» gibt es in der App für kein Profil (E-M7).',
    render: () => SC.heading('Mehr') + '<div class="panel kv more-list"><h2>Medien</h2>' + ['Filme', 'Serien', 'Hörbücher', 'Podcasts', 'Radio'].map((t) => '<button type="button" class="rowstat rowbtn" data-act="outside"><span>' + t + '</span>' + SC.icon('chev') + '</button>').join('') +
      '</div><div class="panel kv more-list"><h2>Konto</h2>' + ['Einstellungen', 'Profil wechseln', 'Server'].map((t) => '<button type="button" class="rowstat rowbtn" data-act="outside"><span>' + t + '</span>' + SC.icon('chev') + '</button>').join('') + '</div>' });
  SC.view({ ...base, id: 'handy/fernsehen-ohne-aufnahmen', group: 'Profile und Ordner', topic: 'nofolder', nav: 'tv', noFolder: true, label: 'Fernsehen ohne Aufnahmen (kein Ordner)', req: [15, 18],
    refs: 'Konzept 14.2, 18', summary: 'Nur die Senderliste; Leiste ohne «Aufnahmen»',
    note: 'Ohne Aufnahmeordner zeigt die App nichts von den Aufnahmen: kein Aufnahmebereich, kein Knopf «Aufnehmen», die Leiste des Fernsehens hat nur «Fernsehen» und «Programm».', render: () => SC.tvPage() });

  // ---------- Weichen ----------
  const W = 'Entschiedene Weichen';
  // Breites Handy und Tablet (ab 700 dp): Die App zeigt dort statt der Unterleiste eine Seitenspalte.
  const appRail = (active, nested) => '<nav class="phone-nav tv-rail app-rail" aria-label="Hauptnavigation der App">' +
    [['Start', 'home'], ['Suche', 'search'], ['Downloads', 'download'], ['Wünsche', 'wish'], ['Fernsehen', 'tv'], ['Mehr', 'dots']].map(([t, i]) => {
      const on = t === 'Fernsehen';
      const sub = nested && on ? '<div class="rail-sub">' + [['Senderliste', 'tv'], ['Programm', 'guide'], ['Aufnahmen', 'rec']].map(([st, k]) =>
        '<button type="button" class="' + (active === k ? 'on' : '') + '"' + (active === k ? ' aria-current="page"' : '') + ' data-act="go" data-arg="handy/breit-fernsehen~c">' + st + '</button>').join('') + '</div>' : '';
      return '<button type="button" class="' + (on ? 'on' : '') + '"' + (on && !nested ? ' aria-current="page"' : '') + ' data-act="' + (on ? 'go' : 'outside') + '" data-arg="handy/breit-fernsehen~' + (nested ? 'c' : 'b') + '">' + SC.icon(i) + t + '</button>' + sub;
    }).join('') + '</nav>';
  const tvTabs = '<nav class="tabs tv-tabs" aria-label="Fernsehen"><button type="button" class="tab active" aria-current="page">Senderliste</button><button type="button" class="tab" data-act="go" data-arg="handy/programm">Programm</button><button type="button" class="tab" data-act="go" data-arg="handy/aufnahmen">Aufnahmen</button></nav>';
  SC.view({ ...base, wide: true, id: 'handy/breit-fernsehen', group: W, topic: 'wide-tv', nav: 'tv', label: 'Weiche: Leiste des Fernsehens ab 700 dp', req: [18],
    refs: 'Konzept 14.8, 21.5; ' + VOR, summary: 'Seitenspalte des Fernsehens, App-Spalte mit Reitern oder verschachtelt',
    variants: [['a', 'Leiste des Fernsehens als Seitenspalte', true], ['b', 'App-Spalte bleibt, Reiter oben'], ['c', 'Unterpunkte unter «Fernsehen» in der App-Spalte']],
    changes: 'Füllt die Stelle in 14.8, die «die Ergänzung zum Mockup legt fest» sagt: (a) überträgt die Regel von schmal (Leiste ersetzt die Navigation der App) auf breit; (b) und (c) behalten die Seitenspalte der App und weichen damit für breite Geräte von dieser Regel ab.',
    wideNav: () => S.variant === 'a' ? SC.phoneNav('tv', false, true) : appRail('tv', S.variant === 'c'),
    note: 'Ab 700 dp zeigt die App eine Seitenspalte statt der Unterleiste. (a) Wie schmal: Die Leiste des Fernsehens ersetzt die Spalte der App, mit «Zurück» zuoberst; dieselbe Bedienung in beiden Breiten, Zurück verlässt das Fernsehen. (b) Die Spalte der App bleibt mit «Fernsehen» markiert; «Senderliste», «Programm», «Aufnahmen» stehen als Reiter oben auf der Seite. Man verlässt das Fernsehen nie ganz, aber schmal und breit bedienen sich verschieden. (c) Die Spalte der App bleibt, unter «Fernsehen» klappen die drei Ziele auf. Kostet Platz in der Spalte und wird bei kurzer Höhe eng. Empfehlung (a). Fernsehen zeigt in allen drei Fällen zwei Spalten wie im Web.',
    render: () => (S.variant === 'b' ? tvTabs : '') + SC.tvPage() });

  // Aufnahmebereich unter einer langen Senderliste.
  const summary = () => {
    const act = SC.ACTIVE.filter(SC.visible).length, plan = SC.PLANNED.filter(SC.visible).length + SC.WAITING.filter(SC.visible).length;
    return '<a class="area-summary" href="#aufnahmen-bereich" data-act="skip"><span class="flex">' + SC.icon('rec') + '<b>Aufnahmen</b></span><span>' + act + ' laufen · ' + plan + ' geplant · 83 % belegt</span>' + SC.icon('chev') + '</a>';
  };
  const longList = () => { const n = 92; return '<p class="description long-note">' + SC.icon('list') + 'Beispiel mit ' + (SC.CH.length + n) + ' Sendern: Die übrigen ' + n + ' stehen hier zwischen der Liste und dem Bereich.</p>'; };
  SC.view({ ...base, id: 'handy/weiche-bereich', group: W, topic: 'w-area', nav: 'tv', label: 'Weiche: Aufnahmebereich unter einer langen Liste', req: [18],
    refs: 'E-M2; Konzept 14.8; ' + VOR, summary: 'Bereich unter der Liste, mit oder ohne Kurzzeile oben',
    variants: [['a', 'Bereich unter der Liste'], ['c', 'Kurzzeile oben, Bereich unter der Liste', true]],
    changes: '(a) entspricht dem Konzepttext 14.8 («darunter»); (c) ergänzt die Fernsehseite um eine Kurzzeile über der Liste, die es im Konzept nicht gibt.',
    note: 'Bei hundert Sendern liegt der Bereich «darunter» (14.8) weit unten. (a) Wie Konzept: der Bereich als weitere Einträge derselben Liste nach den Sendern. (c) Eine Kurzzeile über der Liste nennt laufende und geplante Aufnahmen und den Speicher und springt zum Bereich unten; der Bereich bleibt wie in (a). Ein Weg ganz ohne Bereich gibt es nicht: E-M2 verlangt ihn. Empfehlung (c): Das Wichtigste ist ohne Rollen sichtbar.',
    render: () => {
      const head = SC.heading('Fernsehen', SC.go('Programmführer', SC.vid('programm'), '', 'grid'));
      return head + (S.variant === 'c' ? summary() : '') + '<div class="cols">' + SC.channelList({ lastSeen: true }) + longList() + SC.recArea() + '</div>';
    } });

  // Wo das Live-Bild nach der Wahl eines Senders steht.
  const livePic = (full) => '<div class="live-pic' + (full ? ' full' : '') + '"><span class="surf s1"></span><div class="live-top between">' + (full ? '<button type="button" class="btn icon ghost" data-act="go" data-arg="handy/weiche-live-bild~b" aria-label="Zurück zur Senderliste">' + SC.icon('arrow') + '</button>' : '') +
    '<span class="flex">' + SC.tag('LIVE · ' + SC.CH[4].name, 'red') + '</span>' + SC.ibtn('pause', 'note', 'Wiedergabe anhalten', 'ghost', { 'data-arg': 'Pause (Vorschau)' }) + '</div>' +
    '<div class="live-bottom"><b>Hafenkommissar</b><small>Folge 12 · Ebbe · bis 21:00</small><div class="flex wrap">' + SC.btn('Aufnehmen', 'note', '', 'rec', { 'data-arg': 'Dialog «Sendung aufnehmen» (wie bei der Sofortaufnahme)' }) + SC.btn('Tonspur', 'note', 'ghost', 'audio', { 'data-arg': 'Tonspur (heute)' }) + '</div></div></div>';
  SC.view({ ...base, id: 'handy/weiche-live-bild', group: W, topic: 'w-live', nav: 'tv', label: 'Weiche: Live-Bild nach der Senderwahl', req: [18],
    refs: 'E-M2; Konzept 14.8; ' + VOR, summary: 'Über der Liste wie heute oder eigene Seite ohne Rahmen',
    variants: [['a', 'Bild über der Liste, Leiste bleibt', true], ['b', 'Eigene Seite ohne Rahmen']],
    changes: '(a) behält das heutige Live-Bild der App über der Liste; (b) ändert es in eine eigene Seite wie den Player der Bibliothek.',
    chromeless: () => S.variant === 'b',
    note: 'Nach dem Antippen eines Senders: (a) Das Bild erscheint hochkant über der Liste wie heute, die Leiste des Fernsehens bleibt; Umschalten geht mit einem Tipp in der Liste darunter. (b) Eine eigene Seite ohne Rahmen wie der Player der Bibliothek; Zurück führt zur Liste. Mehr Bild, aber jeder Senderwechsel braucht Zurück. Empfehlung (a): Umschalten bleibt ein Tipp, und das Bild belegt nur, solange es läuft, einen Platz beim Anbieter.',
    render: () => '<h1 class="sr-only">Live-Bild Hafen 1</h1>' + (S.variant === 'b' ? livePic(true) + '<p class="description" style="margin-top:12px">Zurück (oben links oder Geste) führt zur Senderliste.</p>'
      : livePic(false) + SC.channelList({ lastSeen: true })) });
})(window.SC);
