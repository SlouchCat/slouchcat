/* Beispieldaten der Ergänzung. Alle Sender, Sendungen, Profile und Konten sind erfunden. Keine Bilder. */
window.SC = window.SC || {};
(function (SC) {
  // Vorschau-Profile: Hauptprofil, weiteres Profil desselben Kontos, Kinderprofil, Profil ohne Fernsehrecht.
  SC.MAIN = 'Andrea';
  SC.PROFILES = ['Andrea', 'Luca', 'Kinderprofil', 'Ohne TV'];

  // Sender: Kürzel statt Logo. Alle Namen sind erfunden.
  SC.CH = [
    { name: 'Kanal Vellen', short: 'KV', now: 'Nachtwache', next: 'Stadtgeschichten', p: 38 },
    { name: 'Föhnwelle', short: 'FW', now: 'Die Fluglinie', next: 'Die Fluglinie', p: 31 },
    { name: 'Info Rund', short: 'IR', now: null, next: null, p: 0, nologo: true }, // ohne Programmdaten und ohne Logo
    { name: 'Bergsicht', short: 'BS', now: 'Der Passwart', next: 'Eisfenster', p: 52 },
    { name: 'Hafen 1', short: 'H1', now: 'Hafenkommissar', next: 'Ländermagazin', p: 44 },
    { name: 'Neugier TV', short: 'NT', now: 'Meereswelten', next: 'Wissen am Abend', p: 61 },
    { name: 'Seewil TV', short: 'ST', now: 'Quiz am Abend', next: 'Lokalsport', p: 27 },
    { name: 'Kufe TV', short: 'KT', now: 'Eishockey: Studio', next: 'EHC Seewil – HC Talberg', p: 70 },
    { name: 'Rückblende', short: 'RB', gone: true },
  ];
  SC.LAST_SEEN = 4; // zuletzt gesehener Sender (Handy, TV: 14.8, 14.9)
  SC.NOW = '20:32';
  SC.SLOTS = ['19:30', '20:15', '21:00', '21:45'];
  SC.SLOT_TIMES = ['19:30–20:15', '20:15–21:00', '21:00–21:45', '21:45–22:30'];

  // Programmführer. Spalte 0 vorbei, 1 läuft, 2 und 3 künftig. mark: rec | plan | wait (wartend zeigt «Geplant»).
  // series: Sendung einer Serie. rule: eine Serienregel des Kontos trifft. by: anlegendes Profil. rating: Freigabe der Aufnahme.
  const P = (title, o = {}) => ({ title, ...o });
  SC.GUIDE = [
    [P('Tagesbericht'), P('Nachtwache', { kind: 'Film' }), P('Stadtgeschichten', { series: true, ep: 'Folge 3 · Der Umzug' }), P('Spätausgabe')],
    [P('Die Fluglinie', { series: true, rule: true, ep: 'Folge 3 · Gegenwind', rating: 'ab 12' }),
      P('Die Fluglinie', { series: true, rule: true, mark: 'rec', ep: 'Folge 4 · Nachtflug', by: 'Andrea', rating: 'ab 12', rec: 'a1' }),
      P('Die Fluglinie', { series: true, rule: true, mark: 'plan', ep: 'Folge 5 · Warteschleife', by: 'Andrea', rating: 'ab 12', plan: 'p1' }), P('Kurzfilmnacht')],
    null, // Info Rund: keine Programmdaten
    [P('Wolkenzug'), P('Der Passwart', { kind: 'Film' }), P('Eisfenster', { kind: 'Film', mark: 'plan', by: 'Luca', rating: 'ab 12', plan: 'p2' }), P('Gipfelsturm', { kind: 'Film' })],
    [P('Uferweg'), P('Hafenkommissar', { series: true, ep: 'Folge 12 · Ebbe' }), P('Ländermagazin'), P('Spätlicht')],
    [P('Tierwelt kompakt'), P('Meereswelten', { mark: 'wait', by: 'Luca', rating: 'ab 0', plan: 'w2' }), P('Wissen am Abend'),
      P('Wilde Täler', { series: true, rule: true, mark: 'plan', ep: 'Folge 3 · Schneegrenze', by: 'Andrea', rating: 'ab 0', plan: 'p4' })],
    [P('Seewil heute'), P('Quiz am Abend', { mark: 'wait', by: 'Andrea', rating: 'ab 0', plan: 'w1' }), P('Lokalsport'), P('Wetter')],
    [P('Eishockey: Vorschau'), P('Eishockey: Studio', { mark: 'rec', by: 'Luca', rating: 'ab 0', rec: 'a2' }), P('EHC Seewil – HC Talberg'), P('Eishockey: Analyse')],
  ];

  // Aufnahmen mit Endzustand («Fertig»). state: done | incomplete | cancelled | failed. kind: Film | Serie | Sendung (Sendung = ohne Treffer).
  SC.ITEMS = [
    { id: 'fluglinie', title: 'Die Fluglinie', kind: 'Serie', year: 2025, surf: 's0', ch: 1, creator: 'Andrea', date: 'Heute', size: 6.1, rating: 'ab 12',
      desc: 'Eine Crew, ein alter Jet und eine Fluglinie am Rand der Pleite.',
      eps: [
        { n: 1, t: 'Abflug', date: '17. Dez.', state: 'done', min: 55, prog: 100, size: 2.0 },
        { n: 2, t: 'Zwischenlandung', date: '18. Dez.', state: 'incomplete', min: 55, missing: 6, reason: 'gap', size: 1.9 },
        { n: 3, t: 'Gegenwind', date: 'Heute', state: 'done', min: 55, size: 2.2 },
        { n: 4, t: 'Nachtflug', date: 'Heute', state: 'recording', min: 55, size: 1.3 },
      ] },
    { id: 'nachtwache', title: 'Nachtwache', kind: 'Film', year: 2021, surf: 's3', ch: 0, creator: 'Luca', date: '18. Dez.', size: 4.2, state: 'done', prog: 40, min: 104, rating: 'ab 16',
      desc: 'Eine Nachtschicht im Spital, in der nichts nach Plan läuft.' },
    { id: 'seewil', title: 'EHC Seewil – HC Talberg', kind: 'Sendung', ch: 7, creator: 'Andrea', date: '19. Dez.', size: 8.4, state: 'done', min: 155,
      over: 'Eishockey · Meisterschaft', pair: ['EHC Seewil', 'HC Talberg'], desc: 'Meisterschaft, 18. Runde. Live aus der Eishalle Seewil.',
      window: '19:25–22:05', epg: '19:30–22:00' },
    { id: 'grenzgaenger', title: 'Der Passwart', kind: 'Film', year: 2019, surf: 's1', ch: 3, creator: 'Luca', date: '16. Dez.', size: 2.3, state: 'cancelled', reason: 'stopped_by_user', min: 98, rating: 'ab 12',
      desc: 'Ein Zöllner, ein Schmuggler und ein Winter im Grenzdorf.' },
    { id: 'wildetaeler', title: 'Wilde Täler', kind: 'Serie', year: 2024, surf: 's5', ch: 5, creator: 'Andrea', date: '14. Dez.', size: 5.0, rating: 'ab 0',
      desc: 'Tiere und Menschen in den Seitentälern der Alpen.',
      eps: [{ n: 1, t: 'Frühling', date: '7. Dez.', state: 'done', min: 60, size: 2.5 }, { n: 2, t: 'Sommerweide', date: '14. Dez.', state: 'done', min: 60, size: 2.5 }] },
    { id: 'tagesbericht', title: 'Tagesbericht', kind: 'Sendung', ch: 0, creator: 'Andrea', date: '15. Dez.', size: 0.9, state: 'incomplete', reason: 'late_start', min: 45, missing: 6,
      over: 'Nachrichten', desc: 'Nachrichten des Tages.', window: '19:25–20:20', epg: '19:30–20:15',
      gaps: [['19:30–19:33', 'Beginn fehlt: Die Aufnahme begann 3 Min. zu spät.'], ['19:52–19:55', 'Unterbrechung: Der Sender lieferte 3 Min. kein Bild.']] },
    { id: 'hafen', title: 'Hafenkommissar', kind: 'Serie', year: 2018, surf: 's2', ch: 4, creator: 'Luca', date: '12. Dez.', size: 3.3, rating: 'ab 12',
      desc: 'Ein Kommissar zwischen Containern und Kränen.',
      eps: [{ n: 11, t: 'Flut', date: '12. Dez.', state: 'done', min: 60, size: 3.3 }] },
    { id: 'sofort-ir', title: 'Sofortaufnahme · Info Rund', kind: 'Sendung', ch: 2, creator: 'Andrea', date: '11. Dez.', size: 1.6, state: 'done', min: 60,
      over: 'Info Rund', desc: 'Für diesen Sender gab es keine Programmdaten.', window: '20:05–21:05', epg: '–' },
    { id: 'lokalsport', title: 'Lokalsport', kind: 'Sendung', ch: 6, creator: 'Andrea', date: 'Gestern', state: 'failed', reason: 'no_slot', min: 45, size: 0, over: 'Sport' },
  ];
  // Weitere Beispiele nur für die Übersicht der Zustände (Ansicht «Zustandsetiketten»).
  SC.MORE_STATES = [
    { id: 'gipfel', title: 'Gipfelsturm', kind: 'Film', year: 2017, surf: 's1', ch: 3, creator: 'Luca', date: '9. Dez.', state: 'done', min: 92, size: 0, hint: 'fileMissing', rating: 'ab 12' },
    { id: 'spaet', title: 'Spätausgabe', kind: 'Sendung', ch: 0, creator: 'Andrea', date: '8. Dez.', state: 'incomplete', reason: 'gap', min: 30, missing: 4, size: 0.5, over: 'Nachrichten', hint: 'programmeLost' },
    { id: 'bergsommer', title: 'Bergsommer', kind: 'Sendung', ch: 3, creator: 'Luca', date: '17. Dez.', state: 'failed', reason: 'missed', min: 50, size: 0, over: 'Bergsicht' },
    { id: 'wetter', title: 'Wetter', kind: 'Sendung', ch: 6, creator: 'Andrea', date: '6. Dez.', state: 'failed', reason: 'quota', min: 10, size: 0, over: 'Seewil TV' },
    { id: 'laendermagazin', title: 'Ländermagazin', kind: 'Sendung', ch: 4, creator: 'Andrea', date: '5. Dez.', state: 'failed', reason: 'storage_unavailable', min: 45, size: 0, over: 'Hafen 1' },
    { id: 'spaetlicht', title: 'Spätlicht', kind: 'Sendung', ch: 4, creator: 'Luca', date: '4. Dez.', state: 'cancelled', reason: 'stopped_by_user', min: 60, size: 0.4, over: 'Hafen 1' },
    { id: 'probe', title: 'Kurzfilmnacht', kind: 'Sendung', ch: 1, creator: 'Andrea', date: '3. Dez.', state: 'failed', reason: 'sandbox', min: 90, size: 0, over: 'Föhnwelle', hint: 'notRunHere' },
  ];

  SC.ACTIVE = [
    { id: 'a1', title: 'Die Fluglinie', ep: 'Folge 4 · Nachtflug', ch: 1, creator: 'Andrea', elapsed: 17, total: 55, size: 1.3, surf: 's0', end: '21:10', rating: 'ab 12', item: 'fluglinie' },
    { id: 'a2', title: 'Eishockey: Studio', ch: 7, creator: 'Luca', elapsed: 13, total: 45, size: 0.9, late: 4, end: '21:05', rating: 'ab 0', surf: 's4' },
  ];
  SC.WAITING = [
    { id: 'w1', title: 'Quiz am Abend', ch: 6, creator: 'Andrea', time: '20:15–21:00', since: '20:10', wait: 'no_slot', rating: 'ab 0' },
    { id: 'w2', title: 'Meereswelten', ch: 5, creator: 'Luca', time: '20:15–21:00', since: '20:10', wait: 'disk_full', rating: 'ab 0' },
  ];
  // Zusätzliche Wartende, nur in der Ansicht «Geplant mit allen Wartegründen».
  SC.WAITING_MORE = [
    { id: 'w3', title: 'Seewil heute', ch: 6, creator: 'Luca', time: '20:30–21:00', since: '20:25', wait: 'quota', rating: 'ab 0' },
    { id: 'w4', title: 'Uferweg', ch: 4, creator: 'Andrea', time: '20:30–21:15', since: '20:25', wait: 'storage_unavailable', rating: 'ab 0' },
  ];
  SC.PLANNED = [
    { id: 'p1', title: 'Die Fluglinie', ep: 'Folge 5 · Warteschleife', ch: 1, day: 'Heute', time: '21:00–21:45', series: true, creator: 'Andrea', rating: 'ab 12' },
    { id: 'p2', title: 'Eisfenster', ch: 3, day: 'Heute', time: '21:00–21:45', series: false, creator: 'Luca', overlap: 'Die Fluglinie', rating: 'ab 12' },
    { id: 'p4', title: 'Wilde Täler', ep: 'Folge 3 · Schneegrenze', ch: 5, day: 'Heute', time: '21:45–22:30', series: true, creator: 'Andrea', rating: 'ab 0' },
    { id: 'p3', title: 'Hafenkommissar', ep: 'Folge 13 · Sturmflut', ch: 4, day: 'Morgen', time: '20:25–21:30', series: false, creator: 'Luca', moved: { from: '20:15', to: '20:25' }, rating: 'ab 12' },
  ];
  // Zustand der Regel: active | resting | channelMissing | limitReached (Konzept 7.6, 14.4).
  SC.RULES = [
    { id: 'r1', title: 'Die Fluglinie', ch: 1, creator: 'Andrea', next: 'Heute 21:00', have: 3, state: 'active', rating: 'ab 12' },
    { id: 'r2', title: 'Wilde Täler', ch: 5, creator: 'Andrea', next: 'Heute 21:45', have: 2, state: 'active', rating: 'ab 0' },
    { id: 'r3', title: 'Kult-Sitcom', ch: 8, creator: 'Luca', next: null, have: 2, state: 'channelMissing', rating: 'ab 12' },
    { id: 'r4', title: 'Hafenkommissar', ch: 4, creator: 'Luca', next: null, have: 1, state: 'limitReached', rating: 'ab 12' },
    { id: 'r5', title: 'Stadtgeschichten', ch: 0, creator: 'Andrea', next: null, have: 0, state: 'resting', rating: 'ab 0' },
  ];
  SC.RULE_STATE = {
    active: { word: 'Aktiv', cls: 'green', ic: 'check' },
    resting: { word: 'Ruht', cls: '', ic: 'pause', hint: 'Ruht im Testbetrieb.' },
    channelMissing: { word: 'Sender fehlt', cls: 'red', ic: 'alert', hint: 'Sender fehlt. Die Regel plant nichts, bis du sie löschst.' },
    limitReached: { word: 'Grenze erreicht', cls: 'gold', ic: 'alert', hint: 'Grenze der geplanten Aufnahmen erreicht.' },
  };

  // Zustandswörter nach der Tabelle in Konzept 7.1 («Wartend»). Zeichen plus Wort, nie nur Farbe.
  SC.STATE = {
    planned: { word: 'Geplant', cls: 'accent', ic: 'calendar' },
    waiting: { word: 'Wartend', cls: 'gold', ic: 'hourglass' },
    recording: { word: 'Läuft', cls: 'red', ic: 'dotfill' },
    done: { word: 'Abgeschlossen', cls: 'green', ic: 'check' },
    incomplete: { word: 'Unvollständig', cls: 'gold', ic: 'half' },
    cancelled: { word: 'Abgebrochen', cls: 'neutral', ic: 'stop' },
    failed: { word: 'Fehlgeschlagen', cls: 'red', ic: 'alert' },
  };
  // Gründe und Hinweise in einem Satz (Konzept 7.1, 14.4); Vorschläge für web/src/locales, Wortlaut offen.
  SC.REASON = {
    stopped_by_user: 'Vorzeitig beendet.',
    sandbox: 'Im Testbetrieb nicht ausgeführt.',
    no_right: 'Das Konto darf nicht mehr fernsehen.',
    channel_gone: 'Den Sender gibt es nicht mehr.',
    source_refused: 'Der Anbieter hat den Sender abgewiesen.',
    disk_full: 'Die Platte des Aufnahmeordners war voll.',
    write_error: 'Die Aufnahme liess sich nicht speichern.',
    storage_unavailable: 'Der Aufnahmeordner war nicht erreichbar.',
    quota: 'Das Kontingent war erreicht.',
    no_slot: 'Beim Anbieter war kein Platz frei.',
    missed: 'Der Server lief zur Sendezeit nicht.',
    source_failed: 'Der Sender lieferte kein Bild.',
    gap: 'Die Aufnahme wurde unterbrochen.',
    late_start: 'Die Aufnahme begann zu spät.',
  };
  SC.WAIT = {
    no_slot: 'Wartet auf einen freien Platz beim Anbieter.',
    quota: 'Wartet, bis im Kontingent wieder Platz ist.',
    storage_unavailable: 'Wartet auf den Aufnahmeordner.',
    disk_full: 'Wartet auf freien Platz auf der Platte.',
  };
  SC.HINT = {
    programmeLost: 'Sendung in den Programmdaten nicht mehr gefunden.',
    fileMissing: 'Datei fehlt.',
    notRunHere: 'Im Testbetrieb nicht ausgeführt.',
  };
  // Meldungen bei Ablehnung durch den Server (409, Konzept 14.5).
  SC.ERR = {
    quota: 'Dein Kontingent ist erreicht. Lösche Aufnahmen, um neue zu beginnen.',
    storage: 'Der Aufnahmeordner ist gerade nicht verfügbar.',
  };

  // Verwaltung: Konten mit E-Mail-Adresse (Vertrag), Kontingent leer = Vorgabe.
  SC.QUOTA_DEFAULT = 50;
  SC.ACCOUNTS = [
    { email: 'familie@example.org', used: 41.3, quota: null },
    { email: 'gast@example.org', used: 12.6, quota: null },
    { email: 'wg-sued@example.org', used: 38.2, quota: 120 },
    { email: 'grosseltern@example.org', used: 0, quota: 20 },
  ];
  // Ordnerwahl: registrierte Wurzeln und Unterordner (Regel 4: nur relativ zu einer Wurzel).
  SC.ROOTS = [
    { name: 'Medien', path: '/srv/medien', dirs: ['Filme', 'Serien', 'Aufnahmen', 'Hörbücher'] },
    { name: 'Archiv', path: '/srv/archiv', dirs: ['Fernsehen', 'Alt'] },
  ];
})(window.SC);
