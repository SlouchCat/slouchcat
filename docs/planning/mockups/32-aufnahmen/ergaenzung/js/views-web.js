/* Ansichten der Web-App. Jede Ansicht nennt ihre Herkunft (refs: Konzeptabschnitt, Entscheid E-M…, Regel aus
   CLAUDE.md oder Auftrag) und die Punkte der Mindestliste (req). */
(function (SC) {
  const esc = SC.esc;
  const S = SC.state;
  const $ = (s, r = document) => r.querySelector(s);
  const VOR = 'Vorschlag der Ergänzung, mit der Freigabe angenommen (20. Dezember 2026)';
  const openCell = (r, c) => () => { const el = $('.cell[data-r="' + r + '"][data-c="' + c + '"]'); el.focus(); el.scrollIntoView({ block: 'center' }); SC.openSelection(r, c, el); };
  const openRec = (r, c, quota) => () => { const el = $('.cell[data-r="' + r + '"][data-c="' + c + '"]') || $('.channel-main[data-key="ch-' + r + '"]'); el?.focus(); SC.openRecord({ r, c, trigger: el, quota }); };
  const KEYS_LIST = [['Tab', 'Senderzeile'], ['→', 'Stern, dann Aufnehmen'], ['↑ ↓', 'Nachbarzeile'], ['Enter', 'auslösen'], ['Esc', 'Dialog schliessen']];
  const KEYS_GUIDE = [['Pfeile', 'im Raster wandern'], ['Enter / Leertaste', 'Auswahl öffnen'], ['R', 'direkt aufnehmen'], ['↑ ↓', 'in der Auswahl'], ['Tab', 'Auswahl schliessen, weiter'], ['Esc', 'schliessen ohne Wirkung']];

  // ======================= Fernsehen =======================
  SC.view({ id: 'web/fernsehen', device: 'web', group: 'Fernsehen', topic: 'tv', nav: 'tv', label: 'Fernsehen mit Aufnahmebereich', req: [3],
    refs: 'E-M4; Konzept 14.2; 21.5', keys: KEYS_LIST, summary: 'Stern vor Aufnahme, Block «Serienaufnahmen», Wartende zuerst, Sprunglink',
    note: 'Senderzeile: Stern zuerst, dann der Knopf «Aufnehmen» (E-M4, gegen V3 getauscht). Tab erreicht nur die Zeile; Pfeil rechts führt zuerst zum Stern, ein zweiter Druck zum Knopf. Der Knopf zeigt nur das Zeichen; sein Name «Aufnehmen: Sender» steht für Bildschirmleser und im Hinweis beim Zeigen (bewusst wie V3, siehe ERGAENZUNG.md). Nimmt das Konto den Sender auf, sagt die Zeile «Aufnahme läuft» mit Wort und Zeichen, und der Knopf bietet «Aufnahme beenden» (mit Recht) oder «Aufnahme öffnen» an. Im Aufnahmebereich: «Geplant» zeigt Wartende zuerst mit Wartegrund; Block «Serienaufnahmen» mit höchstens zwei Regeln. Der Bereich steht im Dokument nach der Liste (aside); der Sprunglink «Zu den Aufnahmen» erscheint mit dem ersten Tab. Info Rund hat keine Programmdaten und kein Logo: «Aufnehmen» fragt nach der Dauer.',
    render: () => SC.tvPage({ anno: true }) });
  SC.view({ id: 'web/sofortaufnahme', device: 'web', group: 'Fernsehen', topic: 'instant', nav: 'tv', label: 'Sofortaufnahme mit Programmdaten', req: [4],
    refs: 'Konzept 14.5, 10.4', summary: 'Dialog «Sendung aufnehmen» aus der Senderzeile, ohne Poster', keys: [['Tab', 'im Dialog'], ['Esc', 'schliessen'], ['Enter', 'Aufnehmen']],
    note: 'Aus der Senderzeile von Hafen 1 (Knopf «Aufnehmen»). Titel «Sendung aufnehmen», Senderzeichen statt Poster (keine Bilder vor dem Abgleich, 10.4), «Ab sofort bis 5 Min. nach Sendungsende», Wahl «Nur diese Sendung» oder «Serie aufnehmen». Der Fokus kehrt nach dem Schliessen zum Knopf zurück.',
    render: () => SC.tvPage(), after: openRec(4, 1) });
  SC.view({ id: 'web/sofortaufnahme-ohne-programmdaten', device: 'web', group: 'Fernsehen', topic: 'nodata', nav: 'tv', label: 'Sofortaufnahme ohne Programmdaten (Dauer)', req: [4],
    refs: 'Konzept 7.5, 14.5', summary: 'Dauer 30, 60, 90, 120 oder 180 Min. statt «Nur diese Sendung»',
    note: 'Für Info Rund gibt es keine Programmdaten. Derselbe Dialog wählt statt der Sendung die Dauer aus der festen Liste des Servers (30, 60, 90, 120, 180 Min.); eine Aufnahme ohne Ende gibt es nicht. Die Aufnahme heisst danach «Sofortaufnahme · Info Rund» und bekommt die Ersatzkarte.',
    render: () => SC.tvPage(), after: openRec(2, 1) });
  SC.view({ id: 'web/kontingent-planen', device: 'web', group: 'Fernsehen', topic: 'quota-plan', nav: 'tv', label: 'Kontingent erreicht: Planen mit Warnung', req: [5],
    refs: 'E-M5; Konzept 8.2, 14.5', summary: 'Warnung oben, Knopf «Programmieren» bleibt', init: { quota: 'reached', area: 'reached' },
    note: 'V3 sperrt das Planen bei erreichtem Kontingent und zeigt keinen Knopf. Nach E-M5 bleibt der Knopf; der Dialog warnt oben: «Kontingent erreicht: Die Aufnahme beginnt erst, wenn Platz frei ist.» Die Aufnahme wartet bei Beginn mit dem Grund «Kontingent» (siehe «Geplant mit Wartegründen»).',
    render: () => SC.guidePage(), after: openRec(0, 3, true) });
  SC.view({ id: 'web/kontingent-sofort', device: 'web', group: 'Fernsehen', topic: 'quota-now', nav: 'tv', label: 'Kontingent erreicht: Sofortaufnahme, Ablehnung als Meldung', req: [5],
    refs: 'E-M5; Konzept 14.5; 21.5; Regel 12', summary: 'Warnung «im Moment nicht», Knopf bleibt, 409 als Meldung', init: { quota: 'reached', area: 'reached' },
    keys: [['Enter', '«Aufnehmen» zeigt die Ablehnung'], ['Esc', 'schliessen']],
    note: 'Bei der Sofortaufnahme sagt die Warnung, dass im Moment keine Aufnahme beginnen kann. Der Knopf «Aufnehmen» bleibt; der Server lehnt ab (409 recording_quota_reached), und die Oberfläche zeigt das als Meldung mit dem Weg zu den Aufnahmen. Der Client entscheidet nicht selbst (Regel 12).',
    render: () => SC.tvPage({ mode: 'reached' }), after: openRec(4, 1, true) });
  SC.view({ id: 'web/tabfolge', device: 'web', group: 'Fernsehen', topic: 'tabs', nav: 'tv', label: 'Tastatur: «Aufnehmen» ohne eigenen Tab-Halt', req: [3],
    refs: 'E-M4; Konzept 14.2', keys: KEYS_LIST, summary: 'Tab hält nur an der Zeile; → erreicht Stern und «Aufnehmen»',
    note: 'Wie 14.2 verlangt: Tab hält nur an der Senderzeile; Pfeil rechts führt zum Stern und weiter zu «Aufnehmen» (E-M4), Pfeil links zurück. Die Maus erreicht beide direkt. Die Tab-Folge bleibt so lang wie heute, auch bei hundert Sendern. Probe: mit Tab durch die Liste gehen, dann Pfeil rechts.',
    render: () => SC.tvPage(), after: () => $('.channel-main')?.focus() });

  // Aufnahmebereich: Zustände des Speichers und der Blöcke
  const areaView = (id, label, mode, req, refs, summary, note) => SC.view({ id: 'web/' + id, device: 'web', group: 'Aufnahmebereich: Zustände', topic: id, nav: 'tv', label, req, refs, summary, note,
    init: { area: mode }, render: () => SC.tvPage({ mode }) });
  areaView('speicher-fast-voll', 'Speicher fast voll', 'near', [6], 'Konzept 8.4, 14.4', 'Balken in Warnfarbe ab 90 % mit «Speicher fast voll»',
    'Ab 90 % des Kontingents zeigt der Balken die Warnfarbe und den Satz «Speicher fast voll». Der Balken ist die Summe des Kontos über alle Profile und nennt keine einzelne Aufnahme (8.4, 9.3).');
  areaView('kontingent-erreicht', 'Kontingent erreicht', 'reached', [6], 'Konzept 8.2, 8.4', 'Balken rot mit «Kontingent erreicht: …»',
    'Bei erreichtem oder überschrittenem Kontingent: Balken rot, «0 GB frei» und der Satz «Kontingent erreicht: Neue Aufnahmen beginnen erst wieder, wenn Platz frei ist.» Laufende Aufnahmen laufen zu Ende (8.2).');
  areaView('ordner-nicht-verfuegbar', 'Aufnahmeordner nicht verfügbar', 'folder', [7], 'Konzept 8.4, 14.4', 'Satz statt Balken, Wartende mit Grund',
    'Ist der Aufnahmeordner nicht verfügbar, steht das statt des Balkens. Fällige Aufnahmen warten mit «Wartet auf den Aufnahmeordner.»; es beginnt keine neue.');
  areaView('bereich-leer', 'Aufnahmebereich leer', 'empty', [8], 'Konzept 14.2', 'Jeder Block mit seinem Satz',
    'Noch keine Aufnahme im Konto: jeder Block zeigt seinen Satz («Keine laufenden Aufnahmen», «Keine geplanten Aufnahmen» aus V3, dazu «Keine Serienaufnahmen» und «Noch keine Aufnahmen» mit dem Hinweis, wo man aufnimmt).');
  areaView('bereich-laden', 'Aufnahmebereich lädt', 'loading', [8], 'Konzept 14.10', 'Ruhige Flächen in der Form der Blöcke',
    'Während die Daten laden, zeigt jeder Block Flächen in seiner Form (im Produkt der vorhandene Baustein Skeleton). Bei reduzierter Bewegung pulsieren sie nicht.');
  areaView('bereich-fehler', 'Aufnahmebereich mit Fehler je Block', 'error', [8], 'Konzept 14.10', 'Fehler je Block mit «Erneut versuchen»',
    'Fehler stehen je Block, nicht für die ganze Seite: Hier liessen sich «Geplant» und «Zuletzt aufgenommen» nicht laden, Speicher und «Läuft gerade» schon. «Erneut versuchen» lädt den Block neu (im Produkt der vorhandene Baustein Notice).');

  // ======================= Programmführer =======================
  SC.view({ id: 'web/programm', device: 'web', group: 'Programmführer', topic: 'guide', nav: 'tv', label: 'Programmführer mit drei Kennzeichen', req: [1, 2],
    refs: 'E-M1; Konzept 14.3, 14.10', keys: KEYS_GUIDE, summary: '«Geplant», «Läuft», «Serie» mit Wort; Klick öffnet die Auswahl',
    note: 'Der vorhandene Programmführer bleibt (Raster, Zeitachse, Tasten); das vereinfachte Raster hier ist Beispiel. Neu aus V3: Kennzeichen mit Akzentkante, Punkt und Wort. Statt eines Kennzeichens gibt es drei: «Geplant» (auch für wartende), «Läuft» und «Serie». Kein Kennzeichen wirkt nur über Farbe. Klick, Enter und Leertaste öffnen die Auswahl mit «Schauen» zuoberst (E-M1); R öffnet direkt den Dialog «Aufnehmen». In der Auswahl wandern die Pfeile, Tab schliesst sie und geht im Raster weiter. Die Kennzeichen zeigt der Server nur für Aufnahmen, die das Profil sehen darf (Vorschau-Profil «Kinderprofil»).',
    render: () => SC.guidePage() });
  const selView = (id, label, r, c, summary, note) => SC.view({ id: 'web/programm-auswahl-' + id, device: 'web', group: 'Programmführer', topic: 'sel-' + id, nav: 'tv', label, req: [1], keys: KEYS_GUIDE,
    refs: 'E-M1; Konzept 14.3', summary, note, render: () => SC.guidePage(), after: openCell(r, c) });
  selView('kuenftig', 'Auswahl: künftige Sendung', 0, 2, '«Schauen» vorgewählt, darunter «Aufnehmen»',
    'Künftige Sendung ohne Aufnahme: «Schauen» steht zuoberst und hat den Fokus (Enter schaut den Sender jetzt live). Darunter «Aufnehmen»; es öffnet den Dialog «Aufnahme programmieren» mit «Nur diese Sendung» oder «Serie aufnehmen». Esc schliesst ohne Wirkung, der Fokus kehrt zur Zelle zurück. Tab schliesst die Auswahl ebenfalls und geht weiter.');
  selView('laufend', 'Auswahl: laufende Sendung', 4, 1, '«Aufnehmen» startet eine Sofortaufnahme',
    'Laufende Sendung ohne Aufnahme: «Schauen» und «Aufnehmen»; «Aufnehmen» öffnet den Dialog «Sendung aufnehmen» (Sofortaufnahme ab dem nächsten Einstiegspunkt).');
  selView('geplant', 'Auswahl: schon geplante Sendung', 3, 2, '«Aufnahme öffnen», «Aufnahme absagen»',
    'Geplante Sendung (angelegt von Luca): «Aufnahme öffnen» zeigt die geplante Aufnahme; «Aufnahme absagen» nur mit Recht (Ersteller oder Hauptprofil, im Produkt canEdit). Mit dem Vorschau-Profil «Luca» erscheint «Aufnahme absagen» hier, bei einer Planung von Andrea nicht.');
  selView('aufnahme-laeuft', 'Auswahl: Sendung wird gerade aufgenommen', 1, 1, '«Aufnahme öffnen», «Aufnahme beenden», «Serienregel öffnen»',
    'Laufende Aufnahme einer Folge aus einer Serienregel: Kennzeichen «Läuft» und «Serie». «Aufnahme öffnen» spielt die laufende Aufnahme ab Beginn; «Aufnahme beenden» fragt nach und lässt das Bisherige als «Abgebrochen» stehen.');
  selView('serie', 'Auswahl: Sendung einer Serienregel', 1, 2, 'Geplante Folge mit «Serienregel öffnen»',
    'Geplante Folge aus einer Serienregel: Kennzeichen «Geplant» und «Serie». «Aufnahme absagen» sagt nur diese Folge ab; die Regel plant sie nicht neu (7.1). «Serienregel öffnen» führt zum Reiter «Serienregeln».');
  selView('wartend', 'Auswahl: wartende Aufnahme', 6, 1, 'Kennzeichen «Geplant», in der Auswahl «Wartend» mit Grund',
    'Eine wartende Aufnahme trägt im Raster das Kennzeichen «Geplant» (14.3). Die Auswahl nennt den Zustand «Wartend» (7.1) und den Wartegrund in einem Satz.');

  // ======================= Aufnahmen =======================
  SC.view({ id: 'web/aufnahmen-fertig', device: 'web', group: 'Aufnahmen', topic: 'rec-done', nav: 'rec', label: 'Fertig: Filter, Suche, Etiketten, Ersatzkarten', req: [9, 10, 11],
    refs: 'E-M3; E-M8; Konzept 14.4', summary: 'Filter «Alle», «Filme», «Serien», «Sendungen», Suchfeld; Zustand als Etikett',
    keys: [['Tab', 'Reiter, Filter, Suche, Karten'], ['Enter', 'Filter oder Karte']],
    note: 'Filter nach E-M3: «Alle», «Filme», «Serien», «Sendungen» (alles ohne Treffer bei den Metadaten), dazu «Aufnahmen suchen»; kein «Dokumentation», kein «Sport». Die Karte nennt unter dem Titel Sender und Aufnahmetag (14.4); das Etikett nennt den Zustand mit dem Wort aus 7.1 (der Reiter heisst «Fertig», die Karte nicht). Bei «Unvollständig», «Abgebrochen» und «Fehlgeschlagen» steht der Grund in einem Satz. Sendungen ohne Treffer zeigen die Ersatzkarte im Stil der Sportkarte, ohne Foto (E-M8). In der Seitenleiste ist nur «Aufnahmen» markiert. Der Name einer Karte für Bildschirmleser ist ihr sichtbarer Text.',
    render: () => SC.libraryPage('fertig', { anno: true }) });
  SC.view({ id: 'web/aufnahmen-zustaende', device: 'web', group: 'Aufnahmen', topic: 'states', nav: 'rec', label: 'Alle Zustandsetiketten und Hinweise', req: [10],
    refs: 'Konzept 7.1, 14.4, 14.10', summary: 'Sieben Zustände, Gründe und Hinweise in einem Satz',
    note: 'Übersicht aller Etiketten mit Wort und Zeichen, nie nur Farbe, und der Sätze für Gründe (Vorzeitig beendet, kein Platz beim Anbieter, Server lief nicht, Kontingent, Aufnahmeordner, Testbetrieb) und Hinweise («Datei fehlt.», «Sendung in den Programmdaten nicht mehr gefunden.»). «Fehlgeschlagen» hat keine Daten und ist nicht abspielbar. Nach «Beenden» heisst es «Abgebrochen», nicht «Unvollständig» (7.1). Die Zahl am Reiter zählt hier alle gezeigten Karten.',
    render: () => SC.libraryPage('fertig', {
      pool: () => SC.visibleItems().concat(SC.MORE_STATES.filter(SC.visible)),
      before: '<div class="panel states-legend"><h2>Etiketten</h2><div class="flex wrap">' + Object.keys(SC.STATE).map((k) => SC.stateTag(k)).join('') + '</div><small>Geplant, Wartend und Läuft stehen in den Reitern «Geplant» und «Läuft gerade»; hier stehen die Endzustände.</small></div>',
    }) });
  SC.view({ id: 'web/aufnahmen-laeuft', device: 'web', group: 'Aufnahmen', topic: 'rec-live', nav: 'rec', label: 'Läuft gerade', req: [],
    refs: 'Konzept 14.4; 13.4 (V-1)', summary: 'Reiter in der Adresse; «Erstellt von» an jeder Karte',
    note: 'Wie V3. Neu: Der gewählte Reiter steht in der Adresse (14.4); jede Karte nennt «Erstellt von <Profil>» (13.4, V-1). «Beenden» erscheint nur mit Recht.',
    render: () => SC.libraryPage('laeuft') });
  SC.view({ id: 'web/aufnahmen-geplant', device: 'web', group: 'Aufnahmen', topic: 'rec-plan', nav: 'rec', label: 'Geplant mit Wartegründen', req: [12],
    refs: 'Konzept 7.1, 14.2, 14.4', summary: 'Wartende zuerst, vier Wartegründe, verschobene und gleichzeitige Planungen', init: {},
    note: 'Wartende stehen zuerst, mit dem Etikett «Wartend» und dem Wartegrund in einem Satz (kein Platz beim Anbieter, Kontingent, Aufnahmeordner, Platte). Darunter die geplanten mit «Erstellt von»; eine verschobene Sendung sagt «Beginnt später», gleichzeitige sagen, dass beide aufgenommen werden, wenn genug Plätze frei sind. Das Menü «…» öffnet «Geplante Aufnahme» bzw. «Wartende Aufnahme»; «Planung entfernen» nur mit Recht. Die Zustände von Serienregeln («Sender fehlt», «Ruht», «Grenze erreicht») stehen im Reiter «Serienregeln».',
    render: () => SC.libraryPage('geplant', { allWaits: true }) });
  SC.view({ id: 'web/aufnahmen-serienregeln', device: 'web', group: 'Aufnahmen', topic: 'rec-rules', nav: 'rec', label: 'Serienregeln mit Zustand', req: [12],
    refs: 'Konzept 7.6, 14.4; 13.4 (V-2)', summary: '«Aktiv», «Ruht», «Sender fehlt», «Grenze erreicht»',
    note: 'Je Regel: Senderzeichen (das Bild der Serie kommt mit 13.4, V-2), Titel, «Sender · Jede Folge einmal · Nur dieser Sender», nächste Folge, vorhandene Folgen, «Erstellt von» und der Zustand der Regel mit Wort statt des festen «Aktiv» aus V3, dazu der Hinweis in einem Satz. Löschen mit Rückfrage nur mit Recht; die Rückfrage nennt auch die laufende Folge.',
    render: () => SC.libraryPage('serienregeln') });
  SC.view({ id: 'web/reiter', device: 'web', group: 'Aufnahmen', topic: 'tabs-look', nav: 'rec', label: 'Reiter auf /tv/recordings', req: [9],
    refs: 'Konzept 14.4', summary: 'Vier Bereiche als Reiter mit Zahl, darunter die Filter als Chips',
    note: 'Die vier Bereiche «Fertig», «Läuft gerade», «Geplant», «Serienregeln» sehen aus wie Reiter mit Unterstrich und Zahl, damit sie als Seiten wirken und sich von den Filtern darunter abheben. Technisch bleiben es die vorhandenen ChoiceChips (Pfeiltasten wie überall im Zuschauerteil, Bildschirmleser hört eine Wahl); der gewählte Reiter steht in der Adresse.',
    render: () => SC.libraryPage('fertig') });
  SC.view({ id: 'web/ersatzkarte', device: 'web', group: 'Aufnahmen', topic: 'subst', nav: 'rec', label: 'Ersatzkarte und Einzelheiten ohne Treffer', req: [11],
    refs: 'E-M8; Konzept 14.4', summary: 'Senderzeichen, Oberzeile, Titel, Datum; keine Zeile «Vorschaubild»',
    note: 'Ohne Treffer bei den Metadaten gibt es kein Bild. Statt des Einzelbilds aus dem Video in V3 zeigt die Karte Senderzeichen, Oberzeile (Untertitel der Programmdaten, sonst Sendername), Titel, Datum und Dauer im Stil der Sportkarte, ohne Foto (E-M8; kein neuer ffmpeg-Aufruf). Die Einzelheiten haben keine Zeile «Vorschaubild»; Metadaten heissen «Programmdaten». «Zuordnung korrigieren» öffnet den Dialog «Metadaten korrigieren», «Löschen» fragt nach.',
    render: () => SC.substPage('seewil', { raster: ['seewil', 'tagesbericht', 'sofort-ir'] }) });
  SC.view({ id: 'web/ersatzkarte-ohne-logo', device: 'web', group: 'Aufnahmen', topic: 'subst-nologo', nav: 'rec', label: 'Ersatzkarte: Sender ohne Logo', req: [11],
    refs: 'E-M8; Konzept 14.4', summary: 'Neutrales Zeichen und der Sendername statt Logo',
    note: 'Hat der Sender kein Logo (hier Info Rund, auch ohne Programmdaten), zeigt die Ersatzkarte ein neutrales Fernsehzeichen und den Sendernamen in Schrift; Oberzeile ist dann der Sendername, Titel «Sofortaufnahme · Info Rund». Es entsteht kein Bild und keine Abkürzung, die wie ein Logo aussieht.',
    render: () => SC.substPage('sofort-ir', { raster: ['sofort-ir', 'seewil', 'tagesbericht'], rasterNote: 'Ohne Logo: neutrales Zeichen und Sendername; mit Logo: Senderzeichen.' }) });
  SC.view({ id: 'web/loeschen-testbetrieb', device: 'web', group: 'Aufnahmen', topic: 'sandbox-delete', nav: 'rec', label: 'Löschen im Testbetrieb', req: [],
    refs: 'Konzept 17.2; Regel 13', summary: 'Nach «Löschen» meldet die Oberfläche die Antwort 409 sandbox als Satz',
    init: { sandbox: true },
    note: 'Im Testbetrieb (SLOUCHCAT_SANDBOX=on) löscht der Server keine Aufnahme und antwortet 409 sandbox. Die Einzelheiten fragen wie sonst nach; nach «Endgültig löschen» erscheint die Meldung «Im Testbetrieb werden keine Aufnahmen gelöscht.», die Aufnahme bleibt. Probe: «Löschen», dann «Endgültig löschen».',
    render: () => SC.substPage('seewil'), after: () => $('[data-act="subst-delete"]')?.focus() });
  SC.view({ id: 'web/serie', device: 'web', group: 'Aufnahmen', topic: 'series', nav: 'rec', label: 'Serie: Aktionen im Menü der Folge', req: [13],
    refs: 'E-M6; Konzept 14.4; 13.4 (V-1)', summary: 'Kein Löschen der ganzen Serie; Menü je Folge; «Erstellt von»',
    keys: [['Tab', 'Folgen und ihre Menüs'], ['Enter', 'Menü öffnen'], ['↑ ↓', 'im Menü'], ['Esc', 'schliessen']],
    note: 'Der Kopf der Serie hat kein «Löschen» und kein «Zuordnung korrigieren» mehr (E-M6). Jede Folge hat ihr Menü «…» mit «Abspielen», «Zuordnung korrigieren» und «Löschen»; die laufende Folge mit «Von Beginn ansehen» und «Aufnahme beenden». Die Menüs erscheinen nur mit Recht. Jede Folge nennt «Erstellt von <Profil>». Der Kopf zeigt keine Altersfreigabe; ob sie dort stehen soll, zeigt die Weiche «Altersfreigabe in den Einzelheiten».',
    render: () => SC.seriesPage({ anno: true }) });
  SC.view({ id: 'web/serie-menue-folge', device: 'web', group: 'Aufnahmen', topic: 'series-menu', nav: 'rec', label: 'Serie: Menü einer Folge offen', req: [13],
    refs: 'E-M6; Konzept 14.4, 14.6', summary: '«Zuordnung korrigieren» und «Löschen» gelten nur für diese Folge',
    note: 'Das Menü der Folge E02. «Löschen» fragt nach («… wird für das ganze Konto gelöscht. 1,9 GB werden frei.»); «Zuordnung korrigieren» öffnet den Dialog «Metadaten korrigieren» mit dem aktuell Zugeordneten oben und dem Satz «Die Korrektur gilt nur für diese Folge.»',
    render: () => SC.seriesPage(), after: () => { const el = $('[data-act="ep-menu"][data-arg="2"]'); el.focus(); SC.openEpMenu(2, el); } });
  SC.view({ id: 'web/folgenmenue', device: 'web', group: 'Aufnahmen', topic: 'epmenu', nav: 'rec', label: 'Aktionen je Folge im Menü «…»', req: [13],
    refs: 'E-M6; Konzept 14.4', summary: 'Ein Menü «…» je Folge statt Knöpfe an jeder Zeile',
    note: 'E-M6 legt fest, dass Löschen und Korrigieren nur je Folge gehen. Die Form: ein Menü «…» je Folge (im Produkt ActionMenu, nachgeladen wie die Dialoge); das Menü ist als Knopf mit Rand sichtbar und hat den Namen «Optionen: Folge». So bleibt jede Zeile ruhig.',
    render: () => SC.seriesPage() });

  // ======================= Player =======================
  SC.view({ id: 'web/player-laufend', device: 'web', group: 'Player', topic: 'player', nav: 'rec', label: 'Player der laufenden Aufnahme', req: [14],
    refs: 'Konzept 11.3, 14.5', summary: 'Wachsende Zeitleiste, Ende des Aufgezeichneten sichtbar',
    note: 'Die Zeitleiste zeigt den aufgezeichneten Bereich (Fläche) und den noch kommenden (Schraffur); die rote Kante ist das bisher aufgezeichnete Ende. Der Regler reicht nur bis dorthin. Oben «Laufende Aufnahme», darunter der Satz aus V3, angepasst: kein zusätzlicher Platz beim Anbieter.',
    render: () => SC.playerRunning() });
  SC.view({ id: 'web/player-live-aufnahme', device: 'web', group: 'Player', topic: 'live', nav: 'tv', label: 'Live-Player: Sender wird aufgenommen', req: [14],
    refs: 'Konzept 14.2, 14.5', summary: 'Etikett «Aufnahme», Knopf «Aufnahme beenden»',
    note: 'Im Live-Player steht neben «LIVE · Sender» das Etikett «Aufnahme» mit Text für Bildschirmleser, solange der Sender für das Konto aufgenommen wird. Der Knopf heisst dann «Aufnahme beenden» (mit Recht) oder «Aufnahme öffnen», statt dass ein zweiter Druck «Wird bereits aufgenommen» meldet.',
    render: () => SC.playerLive() });

  // ======================= Meldungen =======================
  // Benachrichtigungen (Konzept 15): neue Arten recording_failed und recording_incomplete. Der Server prüft beim Lesen die
  // Sichtbarkeit neu; ein Eintrag, den das Profil nicht sehen darf, fehlt (K32-S-08).
  SC.INBOX = [
    { kind: 'recording_failed', title: 'Aufnahme fehlgeschlagen', what: 'Lokalsport', ch: 6, when: 'Gestern, 18:45', why: 'Beim Anbieter war kein Platz frei.', go: 'aufnahmen-fertig', rating: 'ab 0' },
    { kind: 'recording_incomplete', title: 'Aufnahme unvollständig', what: 'Die Fluglinie · E02 Zwischenlandung', ch: 1, when: '18. Dez., 21:58', why: 'Unterbrochen; es fehlen 6 Min.', go: 'serie', rating: 'ab 12' },
  ];
  SC.inboxPage = () => {
    const list = SC.INBOX.filter(SC.visible);
    const dev = S.device;
    return SC.heading('Benachrichtigungen') + (list.length ? '<ul class="inbox">' + list.map((m) =>
      '<li class="inbox-item' + (m.kind === 'recording_failed' ? ' bad' : ' part') + '">' + SC.icon(m.kind === 'recording_failed' ? 'alert' : 'half') + '<div class="grow"><b>' + m.title + '</b><span>' + esc(m.what) + ' · ' + SC.CH[m.ch].name + '</span><small>' + esc(m.why) + '</small><small class="muted">' + m.when + '</small></div>' +
      SC.go('Aufnahme öffnen', dev === 'handy' && m.go === 'aufnahmen-fertig' ? 'handy/aufnahmen' : dev + '/' + m.go, 'sm', 'next') + '</li>').join('') + '</ul>'
      : SC.empty('Keine Meldungen', 'Meldungen zu Aufnahmen, die dieses Profil nicht sehen darf, erscheinen hier nicht.'));
  };
  SC.view({ id: 'web/eingang', device: 'web', group: 'Meldungen', topic: 'inbox', nav: '', label: 'Benachrichtigungen: Aufnahme fehlgeschlagen oder unvollständig', req: [],
    refs: 'Konzept 15; 14.10', summary: 'Zwei neue Arten auf der vorhandenen Seite «Benachrichtigungen»; Meldung nach aussen ohne Titel',
    note: 'Die vorhandene Seite «Benachrichtigungen» bekommt zwei Arten: «Aufnahme fehlgeschlagen» und «Aufnahme unvollständig», je mit Titel, Sender, Grund in einem Satz und dem Weg zur Aufnahme. Dort stehen Titel, weil der Server beim Lesen die Sichtbarkeit neu prüft; mit dem Vorschau-Profil «Kinderprofil» fehlt der Eintrag zur Serie. Meldungen nach aussen (E-Mail, Web-Push) nennen keinen Titel (siehe Kasten unten).',
    render: () => SC.inboxPage() + '<div class="panel ext-note"><h2>Meldung nach aussen (E-Mail, Web-Push)</h2><p>Eine Aufnahme ist fehlgeschlagen. Einzelheiten unter Fernsehen › Aufnahmen.</p><small>Ohne Titel, ohne Sender: Sie kann auf einem Gerät erscheinen, das ein anderes Profil benutzt.</small></div>' });

  // ======================= Profile und Ordner =======================
  SC.view({ id: 'web/ohne-fernsehrecht', device: 'web', group: 'Profile und Ordner', topic: 'noright', nav: '', label: 'Profil ohne Fernsehrecht', req: [15], profile: 'Ohne TV', noTvOk: true,
    refs: 'Konzept 9.1, 14.2; Regel 2', summary: 'Weder «Fernsehen» noch «Aufnahmen» in der Navigation',
    note: 'V3 zeigt für dieses Profil beide Einträge und einen Hinweis. Es gilt der Bestand: Die Seitenleiste hat weder «Fernsehen» noch «Aufnahmen»; ein direkter Aufruf von /tv/recordings zeigt die vorhandene Seite «nicht gefunden» (404, nie 403).',
    render: () => SC.heading('Seite nicht gefunden') + SC.empty('Diese Seite gibt es nicht.', 'Vielleicht wurde sie entfernt, oder dieses Profil darf sie nicht sehen.', SC.btn('Zur Startseite', 'outside', 'primary')) +
      '<div class="anno-legend" style="margin-top:16px">' + SC.icon('info') + '<span><b>Direkter Aufruf von /tv/recordings</b> In der Seitenleiste fehlen «Fernsehen» und «Aufnahmen».</span></div>' });
  SC.view({ id: 'web/fernsehen-ohne-aufnahmen', device: 'web', group: 'Profile und Ordner', topic: 'nofolder', nav: 'tv', label: 'Fernsehen ohne Aufnahmen (kein Ordner)', req: [15], noFolder: true,
    refs: 'Konzept 14.2, 18', summary: 'Kein Bereich, kein Eintrag, keine Aufnahme-Knöpfe',
    note: 'Ist kein Aufnahmeordner festgelegt, zeigen die Clients nichts von den Aufnahmen: kein Aufnahmebereich, kein Eintrag «Aufnahmen», kein Knopf «Aufnehmen» in Senderzeile, Programmführer und Live-Player. Die Seite bleibt, wie sie heute ist. «Nicht festgelegt» erscheint nur in der Verwaltung (siehe «Verwaltung: Ordner nicht festgelegt»).',
    render: () => SC.tvPage() });
  SC.view({ id: 'web/programm-ohne-aufnahmen', device: 'web', group: 'Profile und Ordner', topic: 'guide-nofolder', nav: 'tv', label: 'Programmführer ohne Aufnahmen (kein Ordner)', req: [15], noFolder: true,
    refs: 'Konzept 14.2, 18; ' + VOR, summary: 'Keine Kennzeichen; Weiche: Auswahl nur mit «Schauen» oder direkt schauen',
    variants: [['a', 'Auswahl mit nur «Schauen»'], ['b', 'Enter schaut direkt wie heute', true]],
    changes: '14.2 nimmt dem Programmführer ohne Aufnahmeordner die Aufnahme-Knöpfe und lässt die Seite, wie sie ist. Offen ist nur, ob Enter dann direkt schaut (b) oder die Auswahl mit «Schauen» allein öffnet (a).',
    note: 'Ohne Aufnahmeordner gibt es keine Kennzeichen und keine Aufnahme-Aktionen. (a) Die Auswahl öffnet trotzdem und hat nur «Schauen»; ein Druck mehr, aber dieselbe Bedienung wie mit Ordner. (b) Enter schaut direkt wie heute; die Auswahl gibt es nur, wenn sie mehr als einen Eintrag hätte. Empfehlung (b).',
    render: () => SC.guidePage(), after: () => { if (S.variant === 'a') openCell(0, 2)(); else { const el = $('.cell[data-r="0"][data-c="2"]'); el.focus(); } } });

  // ======================= Verwaltung =======================
  const folderState = { ok: ['In Ordnung', 'green', 'check'], unset: ['Nicht festgelegt', 'neutral', 'info'], unavailable: ['Nicht verfügbar', 'red', 'alert'], readonly: ['Nur lesbar', 'gold', 'alert'], foreign: ['Andere Installation', 'red', 'alert'] };
  const CHECKS = [
    'Liegt unter einer freigegebenen Wurzel (Symlinks aufgelöst)',
    'Nicht Konfigurations-, Cache- oder Pause-Ordner und nicht darüber',
    'Nicht in, gleich oder über einer Bibliothek',
    'Existiert und ist ein echter Ordner',
    'Leer oder mit passender Marke; kein Speicher darüber',
    'Nach Rechten und Einhängung beschreibbar',
  ];
  const sec2 = (t, r = '') => '<div class="between section-title"><h2>' + t + '</h2>' + r + '</div>';
  function adminPage(state) {
    const st = folderState[state];
    const path = state === 'unset' ? '<code class="unset">Nicht festgelegt</code>' : '<code>/srv/medien/Aufnahmen</code>';
    const checks = state === 'unset' ? '' : '<ul class="checks" aria-label="Prüfungen">' + CHECKS.map((t, i) => {
      if (state === 'readonly' && i === 4) return '<li class="ok">' + SC.icon('check') + '<span>' + t + ': Marke dieser Installation</span></li>';
      if (state === 'readonly' && i === 5) return '<li class="skip">' + SC.icon('clockx') + '<span>' + t + ': im Testbetrieb nicht geprüft, hier wird nicht geschrieben</span></li>';
      if (state === 'foreign' && i === 4) return '<li class="bad">' + SC.icon('x') + '<span>' + t + ': Die Marke gehört zu einer anderen Installation.</span></li>';
      if (state === 'foreign' && i === 5) return '<li class="skip">' + SC.icon('clockx') + '<span>' + t + ': nicht geprüft</span></li>';
      const bad = state === 'unavailable' && i >= 3;
      const ic = bad ? (i === 3 ? 'x' : 'clockx') : 'check';
      return '<li class="' + (bad ? (i === 3 ? 'bad' : 'skip') : 'ok') + '">' + SC.icon(ic) + '<span>' + t + (bad ? (i === 3 ? ': Der Ordner ist nicht erreichbar.' : ': nicht geprüft') : '') + '</span></li>';
    }).join('') + '</ul>';
    const warn = state === 'ok' ? SC.notice('<b>Warnung:</b> Der Ordner ist für die Gruppe beschreibbar. Auf Freigaben eines NAS ist das üblich; andere Programme könnten Dateien darin ändern.', 'warn', 'alert') : '';
    const unsetNote = state === 'unset' ? SC.notice('Ohne Aufnahmeordner ist die Aufnahmefunktion aus: Web-App und Apps zeigen nichts von den Aufnahmen, bis ein Ordner festgelegt ist.', '', 'info') : '';
    const sandbox = state === 'readonly' ? SC.notice('<b>Ordner von produktiv (Testbetrieb):</b> Gleiche Installation, anderer Betrieb: Hier wird nur gelesen, nicht geschrieben und nicht gelöscht. Vorhandene Aufnahmen lassen sich abspielen; neue Aufnahmen beginnen nicht.', 'warn', 'alert')
      : state === 'foreign' ? SC.notice('<b>Ordner einer anderen Installation:</b> Die Marke in diesem Ordner gehört nicht zu diesem Server. Neue Aufnahmen beginnen nicht; vorhandene bleiben abspielbar, soweit ihre Dateien lesbar sind. Einen eigenen, leeren Ordner wählen.', 'error', 'alert') : '';
    const unavail = state === 'unavailable' ? SC.notice('Der Aufnahmeordner ist nicht erreichbar. Geplante Aufnahmen warten; laufende enden mit dem Grund «Aufnahmeordner». Vorhandene bleiben, soweit lesbar, abspielbar.', 'error', 'alert', SC.btn('Erneut prüfen', 'note', 'sm', 'refresh', { 'data-arg': 'Prüfung gestartet' })) : '';
    const storage = '<div class="panel"><div class="between"><h2>Aufnahmespeicher</h2>' + SC.tag(st[0], st[1], st[2]) + '</div>' +
      '<div class="field"><span class="flabel" id="folder-l">Aufnahmeordner</span><div class="pathline" aria-labelledby="folder-l">' + path + SC.btn(state === 'unset' ? 'Ordner wählen' : 'Anderen Ordner wählen', 'folder-pick', state === 'unset' ? 'primary' : '', 'folder') + '</div>' +
      '<small>Für jedes Konto entsteht darin ein eigener Unterordner. Der Pfad wird nur angezeigt; gewählt wird über die freigegebenen Wurzeln.</small></div>' +
      unsetNote + unavail + sandbox + checks + warn +
      '<div class="field"><label for="quota-default">Vorgabe-Kontingent je Konto (GB)</label><input id="quota-default" type="number" inputmode="numeric" min="1" max="100000" value="' + SC.QUOTA_DEFAULT + '">' +
      '<small>Ab Werk 50 GB. Laufende Aufnahmen dürfen das Kontingent überschreiten; neue beginnen erst, wenn Platz frei ist.</small></div>' + SC.btn('Speichern', 'note', 'primary', 'check', { 'data-arg': 'Gespeichert' }) + '</div>';
    const phys = state === 'unset' ? '<div class="panel"><div class="between"><h2>Physischer Speicher</h2>' + SC.icon('disk') + '</div><p class="muted" style="margin-top:14px">Erscheint, sobald ein Aufnahmeordner festgelegt ist.</p></div>'
      : '<div class="panel"><div class="between"><h2>Physischer Speicher</h2>' + SC.icon('disk') + '</div><p class="num-big" style="margin-top:14px">' + (state === 'unavailable' ? '–' : '92,1 GB') + '</p><small>Belegt durch Aufnahmen</small>' +
        '<div style="margin:14px 0">' + SC.meter(state === 'unavailable' ? 0 : 46) + '</div>' +
        [['Dateisystem', state === 'unavailable' ? 'nicht erreichbar' : '2 TB, davon 1,08 TB frei'], ['Laufende Aufnahmen', state === 'ok' ? '2' : '0'], ['Unbekannte Dateien', state === 'unavailable' ? '–' : '3 Dateien, 1,2 GB']]
          .map(([k, v]) => '<div class="rowstat"><span>' + k + '</span><b>' + v + '</b></div>').join('') + '<div class="rowstat"><span>Zustand des Ordners</span>' + SC.tag(st[0], st[1], st[2]) + '</div></div>';
    const quotas = sec2('Kontingente je Konto', '<small>Leer heisst Vorgabe (' + SC.QUOTA_DEFAULT + ' GB)</small>') + '<div class="panel table-wrap"><table class="table quotas"><thead><tr><th scope="col">Konto</th><th scope="col">Belegt</th><th scope="col">Kontingent (GB)</th><th scope="col">Auslastung</th></tr></thead><tbody>' +
      SC.ACCOUNTS.map((a, i) => {
        const q = a.quota ?? SC.QUOTA_DEFAULT, pct = Math.round(a.used / q * 100);
        return '<tr><td>' + esc(a.email) + '</td><td class="num">' + SC.fmt(a.used) + ' GB</td><td><input id="acc' + i + '" data-orig="' + (a.quota ?? '') + '" type="number" inputmode="numeric" min="1" max="100000" placeholder="Vorgabe" value="' + (a.quota ?? '') + '" aria-label="Kontingent für ' + esc(a.email) + ' in GB" aria-describedby="acc' + i + '-err"><div class="row-error" id="acc' + i + '-err" role="alert"></div></td>' +
          '<td><div class="flex">' + SC.meter(pct, pct >= 100 ? 'red' : pct >= 90 ? 'gold' : '') + '<span class="num">' + pct + ' %</span></div></td></tr>';
      }).join('') + '</tbody></table><div class="table-foot">' + SC.btn('Kontingente speichern', 'quota-save', 'primary', 'check') + '<small>Speichert nur geänderte Zeilen. Fehler stehen an der Zeile.</small></div></div>';
    const lage = state === 'unset' ? '' : sec2('Aktuelle Lage', '<small>Ohne Titel; Aktionen nur an eigenen Aufnahmen</small>') +
      fold('Laufend und wartend', state !== 'ok' ? 2 : 4, true, state !== 'ok' ? '2 wartend' : '2 laufen, 2 wartend', state !== 'ok'
        ? lageTable([['Seewil TV', '20:15–21:00', 'waiting', 'Wartet auf den Aufnahmeordner.', 'familie@example.org'], ['Neugier TV', '20:15–21:00', 'waiting', 'Wartet auf den Aufnahmeordner.', 'familie@example.org']])
        : lageTable([['Föhnwelle', '20:15–21:10', 'recording', 'seit 20:10', 'familie@example.org'], ['Kufe TV', '20:19–21:05', 'recording', 'Begann 4 Min. zu spät', 'familie@example.org'],
          ['Seewil TV', '20:15–21:00', 'waiting', 'Wartet auf einen freien Platz beim Anbieter.', 'familie@example.org'], ['Neugier TV', '20:15–21:00', 'waiting', 'Wartet auf freien Platz auf der Platte.', 'wg-sued@example.org']])) +
      fold('Als Nächstes geplant', 5, false, 'Nächste: heute 21:00 auf Föhnwelle und Bergsicht', lageTable([['Föhnwelle', 'Heute 21:00–21:45', 'planned', '', 'familie@example.org'], ['Bergsicht', 'Heute 21:00–21:45', 'planned', '', 'familie@example.org'],
        ['Neugier TV', 'Heute 21:45–22:30', 'planned', '', 'familie@example.org'], ['Hafen 1', 'Morgen 20:25–21:30', 'planned', '', 'familie@example.org'], ['Kanal Vellen', 'Morgen 19:30–20:15', 'planned', '', 'gast@example.org']])) +
      fold('Probleme', 1, false, 'Seewil TV, gestern: Fehlgeschlagen', lageTable([['Seewil TV', 'Gestern 21:00–21:45', 'failed', 'Beim Anbieter war kein Platz frei.', 'familie@example.org']]));
    return SC.heading('Fernsehen', SC.go('Statistiken', 'web/statistik', '', 'chart'), '', 'Verwaltung › Fernsehen') +
      adminTabs('Aufnahmen') +
      '<div class="form-grid">' + storage + phys + '</div>' + quotas + lage;
  }
  // Zugeklappte Köpfe nennen das Wichtigste in einer Zeile (statt «Zugeklappt»).
  const fold = (title, n, open, sum, body) => '<details class="fold"' + (open ? ' open' : '') + '><summary><div><h3>' + title + ' <span class="tab-count">' + n + '</span></h3><small>' + esc(sum) + '</small></div>' + SC.icon('chev') + '</summary><div class="fold-body">' + body + '</div></details>';
  // Reiter der Fernsehverwaltung: die vorhandenen (Übersicht, Quellen, Sender) und neu «Aufnahmen».
  const adminTabs = (cur) => '<nav class="tabs admin" aria-label="Bereiche von Fernsehen">' + [['Übersicht', 'web/verwaltung-uebersicht'], ['Quellen', ''], ['Sender', ''], ['Aufnahmen', 'web/verwaltung']].map(([t, v]) =>
    t === cur ? '<button type="button" class="tab active" aria-current="page">' + t + '</button>' : '<button type="button" class="tab" data-act="' + (v ? 'go' : 'outside') + '" data-arg="' + v + '">' + t + '</button>').join('') + '</nav>';
  const lageTable = (rows) => '<div class="table-wrap"><table class="table"><thead><tr><th scope="col">Sender</th><th scope="col">Zeit</th><th scope="col">Zustand</th><th scope="col">Konto</th></tr></thead><tbody>' +
    rows.map(([ch, t, st, why, acc]) => '<tr><td>' + ch + '</td><td class="num">' + t + '</td><td class="wrap-ok"><div class="flex wrap">' + SC.stateTag(st) + (why ? '<small>' + why + '</small>' : '') + '</div></td><td>' + acc + '</td></tr>').join('') + '</tbody></table></div>';
  SC.ACT['quota-save'] = () => {
    let saved = 0, bad = 0;
    SC.ACCOUNTS.forEach((a, i) => {
      const inp = $('#acc' + i), err = $('#acc' + i + '-err');
      err.textContent = ''; inp.removeAttribute('aria-invalid');
      if (inp.value === inp.dataset.orig) return;
      const v = inp.value.trim();
      if (v !== '' && (!/^\d+$/.test(v) || +v < 1 || +v > 100000)) { err.textContent = 'Ganze Zahl von 1 bis 100 000, oder leer für die Vorgabe.'; inp.setAttribute('aria-invalid', 'true'); bad++; return; }
      inp.dataset.orig = v; saved++;
    });
    if (bad) { $('[aria-invalid="true"]').focus(); SC.toast(saved ? saved + ' gespeichert, ' + bad + ' mit Fehler' : 'Nicht gespeichert: ' + bad + (bad === 1 ? ' Zeile' : ' Zeilen') + ' mit Fehler', { warn: true }); }
    else SC.toast(saved ? (saved === 1 ? '1 Kontingent gespeichert' : saved + ' Kontingente gespeichert') : 'Nichts geändert');
  };
  // Ordnerwahl (vorhandener Ordner-Browser, Regel 4): Wurzel plus relativer Pfad, kein Textfeld.
  SC.ACT['folder-pick'] = (el) => {
    S.v.root = S.v.root ?? null; S.v.sel = null;
    SC.dialog({ title: 'Aufnahmeordner wählen', body: '<div id="browser">' + browserHtml() + '</div>', actions: SC.btn('Diesen Ordner verwenden', 'folder-use', 'primary', 'check', { disabled: true, id: 'folder-use' }), trigger: el, focus: '.browser li button' });
  };
  function browserHtml() {
    const root = S.v.root != null ? SC.ROOTS[S.v.root] : null;
    const crumbs = '<div class="crumbs" role="navigation" aria-label="Pfad"><button type="button" data-act="br-root" data-arg=""' + (root ? '' : ' aria-current="location"') + '>Freigegebene Wurzeln</button>' +
      (root ? SC.icon('chev') + '<button type="button" aria-current="location">' + esc(root.name) + '</button>' : '') + '</div>';
    const list = root ? root.dirs.map((d) => '<li><button type="button" data-act="br-sel" data-arg="' + esc(d) + '" class="' + (S.v.sel === d ? 'sel' : '') + '" aria-pressed="' + (S.v.sel === d) + '">' + SC.icon('folder') + '<span>' + esc(d) + '</span><small>' + (d === 'Filme' || d === 'Serien' ? 'Bibliothek' : '') + '</small></button></li>').join('')
      : SC.ROOTS.map((r, i) => '<li><button type="button" data-act="br-root" data-arg="' + i + '">' + SC.icon('disk') + '<span>' + esc(r.name) + '</span><small>' + esc(r.path) + '</small></button></li>').join('');
    const chosen = root && S.v.sel ? '<p class="description" aria-live="polite">Gewählt: <b>' + esc(root.path + '/' + S.v.sel) + '</b>' + (S.v.sel === 'Filme' || S.v.sel === 'Serien' ? '. Abgelehnt: Der Ordner ist eine Bibliothek.' : '') + '</p>' : '<p class="description" aria-live="polite">Wähle eine Wurzel und darin einen Ordner.</p>';
    return '<div class="browser">' + crumbs + '<ul>' + list + '</ul></div>' + chosen;
  }
  SC.ACT['br-root'] = (el) => { S.v.root = el.dataset.arg === '' ? null : +el.dataset.arg; S.v.sel = null; $('#browser').innerHTML = browserHtml(); $('#folder-use').disabled = true; $('#browser .browser li button')?.focus(); };
  SC.ACT['br-sel'] = (el) => { S.v.sel = el.dataset.arg; $('#browser').innerHTML = browserHtml(); $('#folder-use').disabled = S.v.sel === 'Filme' || S.v.sel === 'Serien'; $('[data-act="br-sel"][data-arg="' + S.v.sel + '"]')?.focus(); };
  SC.ACT['folder-use'] = () => { SC.closeTop(); SC.goto('web/verwaltung'); setTimeout(() => SC.toast('Aufnahmeordner festgelegt: alle sechs Prüfungen bestanden'), 30); };

  const adminView = (id, label, state, summary, note, after, refs) => SC.view({ id: 'web/' + id, device: 'web', group: 'Verwaltung (nur Web)', topic: 'admin-' + state, nav: 'admin', admin: true, label, req: [16],
    refs: refs || 'Konzept 6.1, 8.1, 14.7; Regel 4', summary, note, render: () => adminPage(state), after });
  adminView('verwaltung', 'Verwaltung: Ordner in Ordnung, Kontingente', 'ok', 'Ordnerwahl statt Textfeld, sechs Prüfungen, Vorgabe 50 GB, Aktuelle Lage ohne Titel',
    'Der Aufnahmeordner wird über die Ordnerwahl festgelegt (Wurzel plus relativer Pfad, Regel 4); der Pfad wird nur angezeigt, das Textfeld aus V3 gilt nicht. Darunter Zustand, die sechs Prüfungen und Warnungen im Klartext, die Vorgabe ab Werk 50 GB (nicht 100). «Physischer Speicher» mit unbekannten Dateien. «Kontingente je Konto» mit E-Mail-Adresse; ein Knopf speichert alle geänderten Zeilen, Fehler stehen an der Zeile (Probe: 0 eingeben). «Aktuelle Lage» ohne Titel: «Laufend und wartend» offen, «Als Nächstes geplant» und «Probleme» zugeklappt mit Zahl und einer Zeile Inhalt. Der Pfad ist Anzeige, kein Eingabefeld.');
  adminView('verwaltung-nicht-festgelegt', 'Verwaltung: Ordner nicht festgelegt', 'unset', 'Einziger Ort, an dem «nicht festgelegt» erscheint',
    'Ohne Ordner ist die Aufnahmefunktion aus. Nur die Verwaltung sagt «Nicht festgelegt»; Web-App und Apps zeigen dann nichts von den Aufnahmen (siehe die Ansichten «Fernsehen ohne Aufnahmen» je Gerät).');
  adminView('verwaltung-nicht-verfuegbar', 'Verwaltung: Ordner nicht verfügbar', 'unavailable', 'Fehlgeschlagene Prüfung im Klartext, «Erneut prüfen»',
    'Die Prüfung «existiert» schlägt fehl (etwa nicht eingehängt); die folgenden Prüfungen laufen nicht. Die Aktuelle Lage zeigt die wartenden Aufnahmen mit ihrem Grund, ohne Titel.');
  adminView('verwaltung-ordnerwahl', 'Verwaltung: Ordnerwahl offen', 'unset', 'Wurzeln, Unterordner, Bibliotheken abgelehnt',
    'Der vorhandene Ordner-Browser im Dialog: erst die freigegebene Wurzel, dann der Ordner. Ein Bibliotheksordner wird abgelehnt (Prüfung 3), der Knopf bleibt dann aus.',
    () => { const el = $('[data-act="folder-pick"]'); el.focus(); SC.ACT['folder-pick'](el); });
  adminView('verwaltung-testbetrieb', 'Verwaltung: Ordner von produktiv (Testbetrieb)', 'readonly', 'Zustand «Nur lesbar»: gleiche Installation, anderer Betrieb',
    'Auf test oder dev ist der Aufnahmeordner von produktiv derselben Installation eingehängt (Zustand readonly). Die Marke passt; der Server liest (abspielen), schreibt und löscht aber nicht (K32-T-12, K32-S-18, Konzept 17.2). Die Verwaltung sagt es im Klartext und zeigt die wartenden Aufnahmen. Gelöscht wird in der Verwaltung ohnehin nichts (9.2); die Meldung beim Löschen im Testbetrieb zeigt die Zuschauerseite (Ansicht «Löschen im Testbetrieb»).',
    null, 'K32-T-12, K32-S-18; Konzept 17.2, 14.7; Regel 13');
  adminView('verwaltung-fremde-marke', 'Verwaltung: Ordner einer anderen Installation', 'foreign', 'Zustand «Andere Installation»: Marke passt nicht',
    'Der Ordner trägt die Marke einer anderen Slouchcat-Installation oder liegt im Speicher eines anderen (Zustand foreign). Die Prüfung der Marke schlägt fehl, die folgende läuft nicht. Neue Aufnahmen beginnen nicht, fällige warten; vorhandene bleiben abspielbar, soweit lesbar. Kein Bezug zum Testbetrieb.',
    null, 'K32-T-12; Konzept 6.1, 8.1, 14.7; Regel 4');
  // Übersicht der Fernsehverwaltung: neuer Grund «Aufnahme» in «Ohne Zuschauer empfangen» (13.2).
  SC.view({ id: 'web/verwaltung-uebersicht', device: 'web', group: 'Verwaltung (nur Web)', topic: 'admin-overview', nav: 'admin', admin: true, label: 'Verwaltung: Übersicht mit Grund «Aufnahme»', req: [16],
    refs: 'Konzept 13.2, 14.7', summary: '«Ohne Zuschauer empfangen» nennt den Grund «Aufnahme», ohne Titel',
    note: 'Die vorhandene Übersicht der Fernsehverwaltung. Neu ist nur der Grund «Aufnahme» in der Tabelle «Ohne Zuschauer empfangen»: Ein Sender, der für eine Aufnahme empfangen wird, steht dort mit Sender, Grund und Seit, ohne Titel und ohne Konto. Schaut jemand denselben Sender, steht er zusätzlich unter «Zuschauer».',
    render: () => SC.heading('Fernsehen', '', 'Fernsehen auf einen Blick', 'Verwaltung › Fernsehen') + adminTabs('Übersicht') +
      sec2('Zuschauer') + '<div class="panel table-wrap"><table class="table"><thead><tr><th scope="col">Profil</th><th scope="col">Sender</th><th scope="col">Gerät</th><th scope="col">Form</th><th scope="col">Seit</th></tr></thead><tbody>' +
      '<tr><td>Luca</td><td>Hafen 1</td><td>Wohnzimmer</td><td>Original</td><td class="num">20:02</td></tr></tbody></table></div>' +
      sec2('Ohne Zuschauer empfangen') + '<div class="panel table-wrap"><table class="table"><thead><tr><th scope="col">Sender</th><th scope="col">Grund</th><th scope="col">Seit</th></tr></thead><tbody>' +
      [['Föhnwelle', 'Aufnahme', '20:10'], ['Kufe TV', 'Aufnahme', '20:19'], ['Seewil TV', 'Nachbar des geschauten Senders', '20:02']].map(([c, g, t]) => '<tr><td>' + c + '</td><td>' + (g === 'Aufnahme' ? SC.tag(g, 'red', 'rec') : g) + '</td><td class="num">' + t + '</td></tr>').join('') +
      '</tbody></table></div>' + sec2('Probleme') + '<div class="panel"><p class="muted">Keine Probleme.</p></div>' });
  // Konto entfernen (14.7): Der Dialog nennt Zahl und Grösse der Aufnahmen des Kontos.
  SC.ACT['acc-remove'] = (el) => {
    const a = SC.ACCOUNTS[+el.dataset.arg];
    const n = { 'familie@example.org': 23, 'gast@example.org': 7, 'wg-sued@example.org': 14, 'grosseltern@example.org': 0 }[a.email];
    SC.dialog({ title: 'Konto ' + a.email + ' entfernen?', trigger: el,
      body: '<p class="description">Konto, Profile und Fortschritt werden gelöscht. Laufende Sitzungen und Wiedergaben enden sofort. Downloads auf den Geräten des Kontos verschwinden beim nächsten Kontakt mit dem Server. Ein Gerät, das nie mehr online kommt, behält sie.</p>' +
        '<p class="description new-sentence">' + (n ? 'Dazu werden ' + n + ' Aufnahmen des Kontos mit ' + SC.fmt(a.used) + ' GB im Aufnahmeordner gelöscht. Laufende Aufnahmen enden sofort.' : 'Das Konto hat keine Aufnahmen.') + '</p>',
      actions: SC.btn('Konto entfernen', 'acc-remove-ok', 'danger', 'trash') });
  };
  SC.ACT['acc-remove-ok'] = () => { SC.closeTop(); SC.toast('Konto entfernt'); };
  SC.view({ id: 'web/verwaltung-konto-loeschen', device: 'web', group: 'Verwaltung (nur Web)', topic: 'admin-account', nav: 'admin', admin: true, label: 'Verwaltung: Konto entfernen nennt die Aufnahmen', req: [16],
    refs: 'Konzept 14.7, 16.4', summary: 'Der vorhandene Dialog mit einem Satz mehr: Zahl und Grösse der Aufnahmen',
    note: 'Der vorhandene Dialog «Konto entfernen» bleibt; neu ist der zweite Absatz mit Zahl und Grösse der Aufnahmen des Kontos (14.7). Hat das Konto keine Aufnahmen, sagt er das. Die Statistik behält den Verlauf ohne Kontobezug (16.4).',
    render: () => SC.heading('Konten', '', '', 'Verwaltung › Konten') + '<div class="panel table-wrap"><table class="table"><thead><tr><th scope="col">Konto</th><th scope="col">Aufnahmen</th><th scope="col"><span class="sr-only">Aktionen</span></th></tr></thead><tbody>' +
      SC.ACCOUNTS.map((a, i) => '<tr><td>' + esc(a.email) + '</td><td class="num">' + SC.fmt(a.used) + ' GB</td><td>' + SC.btn('Konto entfernen', 'acc-remove', 'sm danger', 'trash', { 'data-arg': i, 'aria-label': 'Konto entfernen: ' + a.email }) + '</td></tr>').join('') + '</tbody></table></div>',
    after: () => { const el = $('[data-act="acc-remove"][data-arg="2"]'); el.focus(); SC.ACT['acc-remove'](el); } });

  // ======================= Statistik =======================
  function seeded(n) { let s = n; return () => (s = (s * 9301 + 49297) % 233280) / 233280; }
  function days(period) {
    const rnd = seeded(period * 7 + 3);
    return Array.from({ length: period }, (_, i) => { const base = rnd() < 0.15 ? 0 : 1 + Math.floor(rnd() * 4); const part = rnd() < 0.25 ? 1 : 0; const fail = rnd() < 0.12 ? 1 : 0; return { i, ok: base, part, fail }; });
  }
  function buckets(period) {
    const d = days(period);
    const size = period === 90 ? 7 : period === 365 ? 30 : 1;
    const out = [];
    for (let i = 0; i < d.length; i += size) { const g = d.slice(i, i + size); out.push({ ok: g.reduce((a, x) => a + x.ok, 0), part: g.reduce((a, x) => a + x.part, 0), fail: g.reduce((a, x) => a + x.fail, 0), from: i, to: Math.min(i + size, d.length) - 1 }); }
    return { out, unit: size === 1 ? 'Tag' : size === 7 ? 'Woche' : 'Monat' };
  }
  const statTile = (label, value, sub, ic) => '<div class="panel stat"><div class="between"><span>' + label + '</span>' + SC.icon(ic) + '</div><strong>' + value + '</strong><small>' + sub + '</small></div>';
  function statsPage() {
    const p = S.v.period || 30;
    const { out, unit } = buckets(p);
    const ok = out.reduce((a, x) => a + x.ok, 0), part = out.reduce((a, x) => a + x.part, 0), fail = out.reduce((a, x) => a + x.fail, 0), cancelled = Math.round(p / 12) + 1;
    const total = ok + part + fail;
    const max = Math.max(...out.map((x) => x.ok + x.part + x.fail), 1);
    const lab = (x) => unit === 'Tag' ? 'vor ' + (p - 1 - x.from) + ' Tagen' : unit + ' ' + (out.indexOf(x) + 1);
    const bars = '<div class="chart stacked" role="img" aria-label="Aufnahmen je ' + unit + ', gestapelt nach Ausgang. Die Zahlen stehen in der Tabelle darunter.">' + out.map((x) => {
      const h = (n) => (n / max * 92) + '%';
      return '<div class="col" title="' + lab(x) + ': ' + x.ok + ' abgeschlossen, ' + x.part + ' unvollständig, ' + x.fail + ' fehlgeschlagen"><i class="seg pat-fail" style="height:' + h(x.fail) + '"></i><i class="seg pat-part" style="height:' + h(x.part) + '"></i><i class="seg pat-ok" style="height:' + h(x.ok) + '"></i></div>';
    }).join('') + '</div><div class="chart-axis"><span>Vor ' + p + ' Tagen</span><span>Heute</span></div>' +
      '<div class="stat-legend"><span><i class="swatch pat-ok"></i>Abgeschlossen</span><span><i class="swatch pat-part"></i>Unvollständig</span><span><i class="swatch pat-fail"></i>Fehlgeschlagen</span>' + (unit !== 'Tag' ? '<span>Je Balken eine ' + unit + '</span>' : '') + '</div>' +
      '<details class="fold table-alt"><summary><div><h3>Dieselben Zahlen als Tabelle</h3><small>' + out.length + ' Zeilen</small></div>' + SC.icon('chev') + '</summary><div class="fold-body table-wrap"><table class="table"><thead><tr><th scope="col">' + unit + '</th><th scope="col">Abgeschlossen</th><th scope="col">Unvollständig</th><th scope="col">Fehlgeschlagen</th></tr></thead><tbody>' +
      out.map((x) => '<tr><td>' + lab(x) + '</td><td class="num">' + x.ok + '</td><td class="num">' + x.part + '</td><td class="num">' + x.fail + '</td></tr>').join('') + '</tbody></table></div></details>';
    const pct = (n) => Math.round(n / total * 100);
    const channels = [[1, 38], [7, 29], [5, 21], [0, 17], [3, 12], [4, 9], [6, 4]].map(([i, n]) => [i, Math.round(n * p / 30)]);
    return SC.heading('Statistiken', SC.go('Aufnahmespeicher', 'web/verwaltung', '', 'settings'), '', 'Verwaltung › Statistiken') +
      '<nav class="tabs" aria-label="Statistik"><button type="button" class="tab" data-act="outside">Übersicht</button><button type="button" class="tab active" aria-current="page">Aufnahmen</button></nav>' +
      '<div class="between wrap" style="margin-bottom:15px"><h2>Nutzung im Zeitraum</h2><div class="flex wrap" role="group" aria-label="Zeitraum">' + [7, 30, 90, 365].map((n) =>
        '<button type="button" class="pill' + (n === p ? ' active' : '') + '" aria-pressed="' + (n === p) + '" data-act="period" data-arg="' + n + '">' + n + ' Tage</button>').join('') + '</div></div>' +
      '<div class="stat-grid">' + statTile('Aufnahmen', total, 'Abgeschlossen, unvollständig und fehlgeschlagen', 'rec') + statTile('Aktive Konten', 3, 'Aufnahme oder Wiedergabe', 'users') +
      statTile('Aufnahmezeit', SC.fmt(total * 0.9) + ' h', 'Tatsächlich aufgezeichnet', 'clock') + statTile('Wiedergabezeit', SC.fmt(total * 0.5) + ' h', 'Gespielt, alle Profile', 'play') +
      statTile('Wiedergabequote', '62 %', 'Angesehene unter den Aufnahmen mit Daten', 'tv') + statTile('Erfolgsquote', pct(ok) + ' %', ok + ' von ' + total + ' abgeschlossen', 'check') + '</div>' +
      '<div class="stat-row"><div class="panel"><div class="between"><h3>Aufnahmen im Zeitverlauf</h3><small>' + p + ' Tage, je ' + unit + '</small></div>' + bars + '</div>' +
      '<div class="panel"><h3>Aufnahmeergebnisse</h3><div class="outcome" role="img" aria-label="' + pct(ok) + ' % abgeschlossen, ' + pct(part) + ' % unvollständig, ' + pct(fail) + ' % fehlgeschlagen"><i class="pat-ok" style="width:' + pct(ok) + '%"></i><i class="pat-part" style="width:' + pct(part) + '%"></i><i class="pat-fail" style="width:' + pct(fail) + '%"></i></div>' +
      [['Abgeschlossen', ok, 'pat-ok'], ['Unvollständig', part, 'pat-part'], ['Fehlgeschlagen', fail, 'pat-fail']].map(([t, n, c]) => '<div class="rowstat"><div class="flex"><i class="swatch ' + c + '"></i>' + t + '</div><b class="num">' + n + ' · ' + pct(n) + ' %</b></div>').join('') +
      '<div class="rowstat"><div class="flex">' + SC.icon('stop') + 'Abgebrochen (nicht in der Quote)</div><b class="num">' + cancelled + '</b></div></div></div>' +
      '<div class="between section-title"><h2>Aktueller Bestand</h2><small>Unabhängig vom Zeitraum</small></div>' +
      '<div class="stat-grid four">' + statTile('Gespeicherte Aufnahmen', 61, 'Mit Daten, alle Konten', 'film') + statTile('Speicherverbrauch', '92,1 GB', '1,08 TB frei von 2 TB', 'disk') +
      statTile('Serienregeln', 7, 'Alle Konten', 'series') + statTile('Laufende Aufnahmen', 2, 'Jetzt, alle Konten', 'rec') + '</div>' +
      '<div class="stat-row"><div class="panel table-wrap"><h3>Speicherauslastung pro Konto</h3><table class="table"><thead><tr><th scope="col">Konto</th><th scope="col">Belegt / Kontingent</th><th scope="col">Auslastung</th></tr></thead><tbody>' +
      SC.ACCOUNTS.map((a) => { const q = a.quota ?? SC.QUOTA_DEFAULT, pc = Math.round(a.used / q * 100); return '<tr><td>' + esc(a.email) + '</td><td class="num">' + SC.fmt(a.used) + ' / ' + q + ' GB</td><td><div class="flex">' + SC.meter(pc, pc >= 100 ? 'red' : pc >= 90 ? 'gold' : '') + '<span class="num">' + pc + ' %</span></div></td></tr>'; }).join('') +
      '</tbody></table></div><div class="panel"><div class="between"><h3>Beliebteste Sender</h3><small>bis zehn, ' + p + ' Tage</small></div>' +
      channels.map(([i, n]) => '<div class="rowstat">' + SC.logo(i) + '<div class="grow">' + SC.CH[i].name + '</div><div style="width:32%">' + SC.meter(n / channels[0][1] * 100) + '</div><b class="num">' + n + '</b></div>').join('') + '</div></div>' +
      '<div class="notice">Der Verlauf bleibt auch nach dem Löschen einer Aufnahme erhalten. Aufnahmezeit ist keine Zuschauerzeit.</div>';
  }
  SC.ACT.period = (el) => { S.v.period = +el.dataset.arg; SC.rerender(); document.querySelector('[data-act="period"][data-arg="' + S.v.period + '"]')?.focus(); };
  SC.view({ id: 'web/statistik', device: 'web', group: 'Statistik (nur Web)', topic: 'stats', nav: 'stats', admin: true, label: 'Statistik: Reiter «Aufnahmen»', req: [17],
    refs: 'E-M7; Konzept 16.3; 13.4 (V-5)', summary: 'Balken je Tag nach Ausgang gestapelt, Tabelle als Textalternative, Kachel «Laufende Aufnahmen»',
    keys: [['Tab', 'Zeitraum, Tabelle'], ['Enter', 'Zeitraum wählen']],
    note: 'Reiter «Aufnahmen» in der vorhandenen Statistik-Seite (E-M7: nur im Web). Balken je Tag aus period.days, nach Ausgang gestapelt (Abgeschlossen, Unvollständig, Fehlgeschlagen) mit Muster, damit sie nicht nur über Farbe unterscheidbar sind; bei 90 und 365 Tagen je Woche bzw. Monat. Die Balken sind keine Knöpfe; dieselben Zahlen stehen in der zugeklappten Tabelle. «Abgebrochen» steht neben der Erfolgsquote, nicht im Nenner. Bestand mit der Kachel «Laufende Aufnahmen» (13.4, V-5), Konten mit E-Mail-Adresse, Sender bis zehn.',
    render: () => statsPage() });

  // ======================= Weichen =======================
  const W = 'Entschiedene Weichen';
  // Bezeichnung der Freigabe kommt je Freigabeland aus minAge über ratingLabel (Konzept 14.4); hier nur zur Probe.
  SC.ratingLabel = (x) => { const n = (x.rating || '').replace(/\D/g, ''); return S.v.country === 'DE' ? 'FSK ' + n : 'ab ' + n; };
  SC.ACT.country = (el) => { S.v.country = el.dataset.arg; SC.rerender(); $('[data-act="country"][data-arg="' + S.v.country + '"]')?.focus(); };
  SC.view({ id: 'web/weiche-freigabe', device: 'web', group: W, topic: 'w-rating', nav: 'rec', label: 'Weiche: Altersfreigabe in den Einzelheiten', req: [13],
    refs: 'Konzept 14.4; ' + VOR, summary: 'Zeigen mit der Bezeichnung des Freigabelands oder weglassen wie die Bibliothek',
    variants: [['a', 'Freigabe im Kopf zeigen'], ['b', 'Weglassen wie in der Bibliothek', true]],
    changes: '(b) überstimmt 14.4 [Mockup], das die Freigabe in den Einzelheiten zeigt; (a) folgt 14.4.',
    init: {}, keys: [['Tab', 'Möglichkeit oben wählen']],
    note: 'Konzept 14.4 und V3 zeigen die Freigabe in den Einzelheiten; die Bibliothek zeigt sie Zuschauern nicht. (a) Zeigen: Die Bezeichnung kommt je Freigabeland aus minAge über ratingLabel, etwa «FSK 12» für Deutschland, sonst «ab 12»; verboten ist nur fester Text im Code. Probe: Freigabeland oben umschalten. (b) Weglassen, damit Bibliothek und Aufnahmen dasselbe sagen. Die Sichtbarkeit nach Alter entscheidet in beiden Fällen der Server. Empfehlung (b).',
    render: () => {
      S.v.showRating = S.variant === 'a';
      const pick = S.variant === 'a' ? '<div class="flex wrap probe-row" role="group" aria-label="Freigabeland der Installation (Probe)"><small>Freigabeland (Probe):</small>' + [['CH', 'Schweiz'], ['DE', 'Deutschland']].map(([k, t]) =>
        '<button type="button" class="pill' + ((S.v.country || 'CH') === k ? ' active' : '') + '" aria-pressed="' + ((S.v.country || 'CH') === k) + '" data-act="country" data-arg="' + k + '">' + t + '</button>').join('') + '</div>' : '';
      return pick + SC.seriesPage();
    } });
  SC.ACT['series-quota'] = (el) => { S.v.quota = el.dataset.arg === 'reached' ? 'reached' : undefined; SC.rerender(); if (!SC.overlays.length) openRec(4, 1)(); };
  SC.view({ id: 'web/weiche-serie-laufend', device: 'web', group: W, topic: 'w-series-now', nav: 'tv', label: 'Weiche: «Serie aufnehmen» an einer laufenden Sendung', req: [4],
    refs: 'Konzept 7.1, 7.6, 14.5; ' + VOR, summary: 'Nimmt die Serie die laufende Folge mit oder erst die nächste?',
    variants: [['a', 'Serie und diese Folge ab sofort'], ['b', 'Serie ab der nächsten Folge, mit Satz', true]],
    changes: 'Vertrag und Server bleiben in beiden Fällen gleich. (a) Der Client ruft zweimal auf: Serienregel anlegen und zusätzlich die laufende Folge sofort aufnehmen; das bringt einen halben Erfolg mit eigener Meldung, wenn das Kontingent erreicht ist, und eine zweite Aufnahme derselben Folge bei einer späteren Ausstrahlung. (b) ändert nur den Text der Wahlkarte.',
    note: 'Die Serienregel plant nur künftige Sendungen; eine Sofortaufnahme ist ein eigener Aufruf. (a) Die Wahlkarte verspricht «diese Folge ab sofort und jede künftige»: Der Client legt die Regel an und bestellt dazu die Sofortaufnahme der laufenden Folge. Ist das Kontingent erreicht, lehnt der Server die Sofortaufnahme ab, die Regel steht trotzdem: halber Erfolg, eigene Meldung (Probe: «Kontingent erreicht» oben wählen, dann «Serie aufnehmen»). Die mittendrin begonnene Folge enthält nicht die ganze Sendung (7.1) und gilt nicht als vorhanden; die Regel nimmt eine spätere Ausstrahlung derselben Folge darum noch einmal auf. (b) Die Wahlkarte sagt «ab der nächsten Folge», darunter der Satz, dass die laufende Folge mit «Nur diese Sendung» aufgenommen wird. Empfehlung (b): kein halber Erfolg, keine Doppelaufnahme.',
    render: () => {
      S.v.seriesReading = S.variant;
      const pick = S.variant === 'a' ? '<div class="flex wrap probe-row" role="group" aria-label="Kontingent des Kontos (Probe)"><small>Kontingent (Probe):</small>' + [['free', 'Platz frei'], ['reached', 'Kontingent erreicht']].map(([k, t]) => {
        const on = (S.v.quota === 'reached') === (k === 'reached');
        return '<button type="button" class="pill' + (on ? ' active' : '') + '" aria-pressed="' + on + '" data-act="series-quota" data-arg="' + k + '">' + t + '</button>';
      }).join('') + '</div>' : '';
      return pick + SC.guidePage();
    }, after: () => openRec(4, 1)() });

  // Übersicht zuerst, damit eine unbekannte Adresse dort landet.
  SC.VIEWS.unshift({ id: 'uebersicht', overview: true, device: 'web' });
})(window.SC);
