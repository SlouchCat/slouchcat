/* Übersicht aller Ansichten: je Gerät Nummer, Titel, Herkunft; dazu Mindestliste, Vorschläge [A] aus 21.5 und Weichen. */
(function (SC) {
  const esc = SC.esc;
  SC.MINDEST = [
    'Auswahl im Programmführer mit «Schauen» und Aufnahme-Aktionen', 'Drei Kennzeichen «Geplant», «Läuft», «Serie»', 'Senderzeile: Stern, dann Aufnahme (E-M4)',
    'Sofortaufnahme mit und ohne Programmdaten', 'Kontingent erreicht: Planen und Sofortaufnahme', 'Speicher «fast voll» und «Kontingent erreicht»', 'Aufnahmeordner nicht verfügbar',
    'Aufnahmebereich leer, lädt, Fehler', '«Fertig»: Filter und Suche (E-M3)', 'Zustandsetiketten («Abgebrochen» nach «Beenden»)', 'Ersatzkarte ohne Foto (E-M8)',
    '«Geplant» mit Wartegründen', 'Serie: Menü je Folge, «Erstellt von» (E-M6)', 'Player der laufenden Aufnahme', 'Ohne Fernsehrecht; Fernsehen ohne Aufnahmen',
    'Verwaltung (nur Web)', 'Statistik, Reiter «Aufnahmen» (nur Web, E-M7)', 'Handy und TV nach E-M2',
  ];
  SC.PROPOSALS = [
    ['Handy: Leiste «Fernsehen», «Programm», «Aufnahmen» ersetzt die Unterleiste; Hauptziele nur über Zurück. Ab 700 dp legt die Ergänzung die Anordnung fest', '14.8, 19.1', ['handy/fernsehen', 'handy/breit-fernsehen']],
    ['Handy: Liste öffnet mit dem zuletzt gesehenen Sender und «Zuletzt gesehen»; Antippen startet ihn. TV: Fokus auf seiner Zeile', '14.8, 14.9', ['handy/fernsehen', 'tv/fernsehen']],
    ['Web: Taste r öffnet direkt «Aufnahme programmieren»', '14.3', ['web/programm']],
    ['Web: Leertaste öffnet die Auswahl wie Enter', '14.3', ['web/programm-auswahl-kuenftig']],
    ['TV: Aufnahmetaste öffnet im Programmführer den Aufnahmedialog', '14.9', ['tv/programm']],
    ['Web, schmal: Sprunglink «Zu den Aufnahmen» vor der Liste', '14.2', ['web/fernsehen']],
    ['Web: Aufnahmebereich nach der Liste im Dokument (aside); Tab-Folge der Liste führt nicht hindurch', '14.2', ['web/fernsehen', 'web/tabfolge']],
    ['Web: Auf /tv/recordings ist nur «Aufnahmen» markiert', '14.2', ['web/aufnahmen-fertig']],
    ['Senderzeile: laufende Aufnahme mit Wort und Zeichen, «Aufnahme beenden» oder «Aufnahme öffnen»', '14.2', ['web/fernsehen', 'web/player-live-aufnahme']],
    ['Aufnahmebereich: Wartende zuerst mit «Wartend» und Grund; «Serienaufnahmen» höchstens zwei', '14.2', ['web/fernsehen', 'web/aufnahmen-geplant']],
    ['Gewählter Reiter der Seite «Aufnahmen» in der Adresse', '14.4', ['web/aufnahmen-laeuft']],
    ['Sofortaufnahme bei Kontingent: Warnung, Knopf bleibt, Ablehnung als Meldung', '14.5', ['web/kontingent-sofort', 'handy/kontingent-sofort']],
    ['Verwaltung: ein Knopf speichert alle geänderten Kontingente; Fehler an der Zeile', '14.7', ['web/verwaltung']],
    ['Handy: Aktionen als Blatt von unten; Korrektur als Blatt in voller Höhe', '14.8', ['handy/programm-tafel-kuenftig', 'handy/korrektur']],
  ];
  const DEV = [['web', 'Web'], ['handy', 'Handy'], ['tv', 'Android TV']];
  const byId = (id) => SC.VIEWS.find((v) => v.id === id);
  const link = (id) => { const v = byId(id); return v ? '<a href="#' + id + '">' + v.num + ' ' + esc(v.label) + '</a>' : esc(id); };

  SC.overviewHtml = () => {
    const views = SC.VIEWS.filter((v) => !v.overview);
    const cols = DEV.map(([d, name]) => {
      const vs = views.filter((v) => v.device === d);
      const groups = [...new Set(vs.map((v) => v.group))];
      return '<section class="ov-dev" aria-labelledby="ov-' + d + '"><h2 id="ov-' + d + '">' + name + ' <small>' + vs.length + ' Ansichten</small></h2>' + groups.map((g) => '<h3>' + esc(g) + '</h3>' +
        vs.filter((v) => v.group === g).map((v) => '<a class="ov-item" href="#' + v.id + '"><span class="n">' + v.num + '</span><span>' + esc(v.label) + '<small>' + esc(v.refs.split(';').slice(0, 2).join(' ·')) + '</small></span></a>').join('')).join('') + '</section>';
    }).join('');
    const mindest = '<table class="ov-table"><thead><tr><th scope="col">Nr.</th><th scope="col">Punkt der Mindestliste</th><th scope="col">Ansichten</th></tr></thead><tbody>' +
      SC.MINDEST.map((t, i) => '<tr><td class="n">' + (i + 1) + '</td><td>' + esc(t) + '</td><td>' + views.filter((v) => (v.req || []).includes(i + 1)).map((v) => '<a href="#' + v.id + '">' + v.num + '</a>').join(', ') + '</td></tr>').join('') + '</tbody></table>';
    const props = '<table class="ov-table"><thead><tr><th scope="col">Nr.</th><th scope="col">Vorschlag [A] aus 21.5</th><th scope="col">Abschnitt</th><th scope="col">Ansicht</th></tr></thead><tbody>' +
      SC.PROPOSALS.map(([t, s, ids], i) => '<tr><td class="n">' + (i + 1) + '</td><td>' + esc(t) + '</td><td>' + s + '</td><td>' + ids.map(link).join('<br>') + '</td></tr>').join('') + '</tbody></table>';
    const forks = views.filter((v) => v.variants);
    const weichen = '<table class="ov-table"><thead><tr><th scope="col">Ansicht</th><th scope="col">Herkunft</th><th scope="col">Möglichkeiten</th><th scope="col">Entscheid</th><th scope="col">Was sich ändert</th></tr></thead><tbody>' +
      forks.map((v) => '<tr><td>' + link(v.id) + '</td><td>' + esc(v.refs.split(';').filter((r) => !r.includes('Vorschlag')).join(';')) + '</td><td>' + v.variants.map(([k, t]) => '<a href="#' + v.id + '~' + k + '">' + k + '</a> ' + esc(t) + (v.decided && v.decided[0] !== k ? ' <span class="not-chosen">nicht gewählt</span>' : '')).join('<br>') + '</td><td>' + (v.decided ? '<b>' + v.decided[0] + '</b> · ' + v.decided[1] : '') + '</td><td>' + esc(v.changes || '') + '</td></tr>').join('') + '</tbody></table>';
    return '<div class="ov"><h1>Ergänzung zum Mockup V3: Aufnahmen</h1><p class="lead">Klickbare Ergänzung zu Konzept 32 für Web, Handy und Android TV im Stil von V3. ' +
      'Ohne echte Bilder: Sender, Sendungen, Profile und Konten sind erfunden, Flächen stehen für Poster. Jede Ansicht hat ihre eigene Adresse und nennt oben ihre Herkunft. ' +
      'Von Marco am 20. Dezember 2026 freigegeben. Die 13 Weichen sind entschieden (E-M9 bis E-M21): Jede öffnet mit der gewählten Möglichkeit; die nicht gewählten bleiben ansehbar und sind so gekennzeichnet.</p>' +
      '<div class="ov-devs">' + cols + '</div>' +
      '<section class="ov-section"><h2>Mindestliste der Ergänzung (aus 14.10)</h2>' + mindest + '</section>' +
      '<section class="ov-section"><h2>Vorschläge [A] aus Konzept 21.5</h2>' + props + '</section>' +
      '<section class="ov-section"><h2>Entschiedene Weichen (' + forks.length + ')</h2>' + weichen + '</section></div>';
  };
})(window.SC);
