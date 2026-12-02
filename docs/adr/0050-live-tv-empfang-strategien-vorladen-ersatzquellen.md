# ADR 0050: Empfang von Live-TV: Strategien, Zurückstellen, Vorladen, Ersatzquellen und Überwachung

- Status: **angenommen (30. November 2026, Stufe 3)**, auf Grund der Baufreigabe der Stufen 0 bis 6 (dritter
  Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`). Der Zuschnitt folgt
  `docs/planning/28-live-tv/18-umsetzungsplan.md` (Stufe 3, Zeile «Doku»).
- Quelle: Konzept `docs/planning/28-live-tv/` (`04-architektur.md` 5.1 bis 5.3, 6.1 bis 6.3, 8.1 bis 8.5, 9, 10.2,
  14.1, 14.2; `05-streaming.md` 6, 8.5, 9; `07-datenmodell.md` 3.1, 3.2, 3.4; `08-api.md` 2.7, 2.10, 3.4, 3.7 bis
  3.9; `12-sicherheit.md` SM-39, SM-58, BD-46, BD-68; `17-test-und-abnahme.md` 8.1); Marcos Antworten vom
  28. November 2026 in `20-offene-entscheidungen.md`, vor allem E-28-02 (b), E-28-29 (b), E-28-30 (a), E-28-31 (a),
  E-28-32 (A), E-28-40 (a), E-28-69 (a), und die Festlegungen NF-2 und NF-3, von Marco am 29. November 2026
  bestätigt
- Grundlage: ADR 0046 (Live-TV als eigener Bereich), ADR 0047 (Empfang, Verteilung, Sitzungen), ADR 0048
  (Netzschutz, Eindämmung), ADR 0057 (Testbetrieb)
- Harte Regeln: 2 (Zeitpläne und Strategien in `store/liveq`, nur `internal/live`), 3 (keine neue FFmpeg-Stelle),
  10 (Logzeilen nur mit Sender, Quelle und Host), 11 (keine Zahl je Quelle, kein Archiv, kein Dekodieren), 13
  (Meldungen nur über `notify`)
- Nachtrag: 30. November 2026, nach den Reviews der Stufe 3 (Abschnitt «Nachtrag» am Schluss)

## Kontext

Bis Stufe 2 lief ein Sender nur, solange jemand schaut. Wer zappt, wartet bei jedem Wechsel auf den Anlauf einer
Quelle; ein Sender, den man morgens sofort sehen will, startet kalt; fällt eine Quelle aus, bleibt das Bild stehen,
obwohl der Sender eine zweite Quelle hat. Gleichzeitig sind Eingänge knapp: Viele Anbieter erlauben nur wenige
Verbindungen, manche nur eine, und lehnen eine weitere ab (Muster A) oder trennen die ältere (Muster B). Marco hat
dazu entschieden: Zuschauer gehen vor ungeschauten Dauersendern (E-28-30 (a)), Vorladen gibt es nur für Quellen mit
eingeschaltetem Schalter und ohne Zahl je Quelle (E-28-02 (b), E-28-29 (b)), Meldungen gehen über das bestehende
Benachrichtigungssystem (E-28-32 (A)), Gelerntes wird nicht über einen Neustart gemerkt (E-28-69 (a)).

## Entscheid

1. **Strategien als Uhr im Live-Dienst** (Auslegung Z-3): «bei Bedarf» (Bestand), «dauerhaft», «zeitgesteuert»
   (benannte Zeitpläne mit Fenstern aus Wochentagen und Minuten in der Zone des Zeitplans, über Mitternacht, bis
   24:00) und «automatisch» (Rangliste: Favoriten der schauenden Profile, dann Tage mit mindestens 30 s Schauen in
   14 Tagen, N 0 bis 10, ab Werk 3, endet 10 Minuten nach der letzten Sitzung, höchstens einmal je Minute neu).
   Eine Vorgabe gilt für alle Sender, eine Ausnahme je Sender geht vor. Die Uhr tickt jede Sekunde in
   `live.Service.Run`; der Katalog meldet jede Änderung (`OnReceptionChange`), die Uhr liest den Plan beim nächsten
   Tick, die Wirkung kommt in höchstens 5 s. Keine Jobart, weil Fenster minutengenau sind und der Jobtakt
   5 Minuten beträgt.
2. **Haltegründe statt Sonderwege:** Der Empfang hält seine Ströme wie ein Zuschauer, über Halte der Arten
   `permanent`, `scheduled`, `automatic`, `preload` und `check` neben `viewer`. Die Stromverwaltung kennt keine
   Strategien. Ein Halt endet ohne Karenz am Fensterende, beim Strategiewechsel und wenn ein Sender die Liste
   «automatisch» verlässt. Im Vertrag stehen nur die Gründe mit Erzeuger (ADR 0009, Z-5); `recording` kommt mit
   Stufe 5. «Abnehmer» heisst in dieser Stufe nur Zuschauer (Z-4).
3. **Rangfolge 0 bis 6 an einer Stelle** (`admission.go`, `04` 8.2): Bei Mangel wird vor jedem Ende geplant, wer
   weicht. Vorsorglicher Empfang nimmt nur Ströme ohne Halt; ein Dauerstart darf die Stufen 0 bis 3 freimachen,
   ein Zuschauer die Stufen 0 bis 5. Ein Dauersender ohne Abnehmer weicht nur einem Zuschauer, der zuletzt
   gestartete zuerst; nie einem Vorladen, «automatisch», einer Prüfung oder einem anderen Dauersender. Ein Strom
   mit Zuschauer wird nie freigegeben (100 zufällige Läufe in `TestReceptionViewerNeverFreed`).
4. **Zurückstellen** (E-28-30 (a), SM-58): Ein Dauersender, der weichen musste (`yielded`) oder nicht starten kann
   (`capacity`, `source_rejected`, `memory`), ist «zurückgestellt»: Sein Halt bleibt, ohne Verbindung und Ring. Er
   kommt von selbst wieder, sobald die Zulassung 60 s ohne Unterbrechung gelungen wäre (bei `source_rejected`:
   60 s ohne andere Verbindung zur Quelle), der am längsten zurückgestellte zuerst, höchstens zwei Starts je
   Sekunde; nach einem Fehlschlag wieder nach 60 s, 5 Minuten, dann alle 15 Minuten. Zurückgestellt ist flüchtig
   (Z-9): nur Speicher und Ereignisprotokoll, nach einem Neustart neu berechnet. Mehr Dauersender als Eingänge sind
   erlaubt, mit Warnung ab mehr als der Hälfte (W-3).
5. **Neustart:** Dauerhafte und Zeitplan-Sender im Fenster starten nach dem Start des Servers ohne Zutun, gestaffelt
   (höchstens zwei Starts je Sekunde, nie zwei offene Starts je Quelle) auf der Uhr im Hintergrund, `/healthz`
   antwortet schon vorher. Mehr als
   zehn Minuten zurückgestellte Dauersender meldet der Server einmal mit ihrer Zahl.
6. **Vorladen** (E-28-02 (b), E-28-29 (b), NF-2): Global an oder aus, je Richtung 1 (0 bis 2), höchstens 4 (0 bis
   16) für den ganzen Server; je Quelle nur der Schalter «Vorladen für Sender dieser Quelle», ab Werk **aus**, keine
   Zahl. Vorgeladen werden die Nachbarn der Liste, die der Client nennt (`zapList`: alle, Gruppe, Favoriten), zuerst
   in der Richtung des letzten Wechsels, dann der zuvor gesehene Sender; erst nach 2 s Verweilen auf einem
   laufenden Sender, Ende 3 Minuten nach dem letzten Wechsel oder `zapUiOpen`. Vorsorglicher Empfang (Vorladen und
   «automatisch») nimmt nur den ersten Strom aus einer Quelle mit eingeschaltetem Schalter, sonst keinen; eine
   ruhende Quelle lädt nichts vor (W-4). Ein abgelehntes oder gescheitertes Vorladen endet still und wird nicht
   wiederholt. Vorladen und «automatisch» starten nie eine Umwandlung.
7. **Ruhen nach Muster A und B** (`04` 5.3, Bestand seit 1a): Lehnt eine Quelle eine weitere Verbindung ab oder
   trennt sie die ältere, ruht ihr vorsorglicher Empfang 30 Minuten, dann 6, dann 24 Stunden; das gilt auch für
   «automatisch» und Prüfungen. Die Diagnose zeigt «seit, bis» und den Hinweis `single_connection`. Ändert oder
   testet der Administrator die Quelle, beginnt das Ruhen wieder bei 30 Minuten; ein Neustart vergisst es
   (E-28-69 (a)).
8. **Ersatzquellen:** Jeder Versuch nimmt den ersten Strom des Senders in Rangfolge ausserhalb der Quarantäne. Ein
   gescheiterter Strom (Abbruch, Stillstand, 401/403, kein Bild) ruht 30 s, 5 Minuten, 30 Minuten; ein gesunder
   Lauf setzt zurück; sind alle in Quarantäne, bleibt der Strom, wo er ist. Der Wechsel ist ein Neuverbinden
   desselben Stroms: keine zweite Verbindung, die Halter bleiben, der Zuschauer bleibt in seiner Sitzung und
   bekommt im Herzschlag den Hinweis `source_switched` (LS-07 «Ersatzquelle»). Zurück zum ersten Strom beim
   nächsten Start, ohne Abnehmer frühestens nach 10 Minuten ausserhalb der Quarantäne, mit Zuschauer nur auf
   Befehl (`switchLiveIngestSource`, LA-12; ohne andere Quelle 409 `no_other_source`, W-2).
9. **Überwachung am Strom** (`05` 9): Stillstand nach 10 s ohne Daten, mit stehender Uhr oder stehender HLS-Liste
   (HLS: das Grössere von 10 s und 1,5 Zieldauern); angekündigter Ton oder angekündigtes Bild ohne Daten warnt nach
   15 s und ist nach 60 s ein Stillstand (PMT ohne Ton ist gesund); Bitrate unter 20 % über 30 s und Zählerfehler
   über 1 % über 30 s nur als Vermerk; ein Parameterwechsel gibt eine neue Probe. Das stehende Bild ist nur ein
   Verdacht im Protokoll; Dekodieren kommt erst mit Stufe E (E-28-31 (a)). Der Startpuffer bleibt ein Ring im
   Arbeitsspeicher, keine Datei, kein Archiv.
10. **Prüfungen ruhender Sender:** Favoriten im Takt `idle_check_hours` (ab Werk 24, auch 6 oder aus), Zeitplan-Sender vor ihrem
    Fenster; die übrigen nur mit dem Schalter `idle_check_others` (ab Werk aus, Z-7), einmal je Tag im Nachtfenster.
    Eine Prüfung zugleich, mindestens 5 s Pause, nie an einer Quelle mit laufendem oder ruhendem vorsorglichem
    Empfang. Ein Import prüft nichts.
11. **Meldungen** (E-28-32 (A)): Ausfall eines Dauer- oder Zeitplansenders nach 10 Minuten, höchstens einmal je
    Quelle und Stunde; «Dauersender zurückgestellt» nach mehr als 10 Minuten einmal je Sender und Stunde; beim
    Hochfahren einmal mit der Zahl. Alle über das Ereignis `errors` an die Administratoren, nur mit Sender und Quelle
    (nie Programmtitel, Adresse oder Zugang); die Uhr wartet nie auf `notify` (`NotifyAlerts`). Ruhen wird nicht
    gemeldet. Im Testbetrieb enden E-Mail, Push und Telegram «übersprungen».
12. **Messhaken ohne Zielwert** (Z-10): `createLiveSession` und `tuneLiveSession` tragen `Server-Timing` mit den
    festen Namen `admit`, `receive`, `params`, `segment` und `total` (nur Zahlen); Web (`requestVideoFrameCallback`)
    und Android (erstes dargestelltes Bild) haben Haken. Ein Benchmark-Protokoll mit Zielwerten gibt es nicht, weil
    die Messungen gestrichen sind.

## Folgen

- Der Dauerempfang ist nicht lückenlos: Ein ungeschauter Dauersender weicht einem Zuschauer und kommt erst nach
  60 s Platz zurück. Die Verwaltung zeigt «zurückgestellt» mit Grund (LA-01, LA-09, LA-12, LA-13).
- Eine neue Quelle lädt nichts vor, bis der Administrator den Schalter einschaltet. Für Zugänge mit nur einer
  Verbindung bleibt er aus; schaltet man ihn trotzdem ein, ruht der vorsorgliche Empfang dieser Quelle von selbst.
- Zeitpläne, Strategien und Einstellungen liegen in `slouchcat.db` (Migration 00096); Zurückgestellt, Quarantäne,
  Ruhen und die Liste «automatisch» liegen nur im Speicher.
- Vertrag 1.50.0 additiv: fünf neue Verwaltungsoperationen, die Felder für die Apps (`zapList`, `direction`,
  `zapUiOpen`, Hinweis `source_switched`) sind optional, ein Server vor 1.50.0 ignoriert sie.
- 403 statt 404 für Nicht-Administratoren an den neuen Operationen wie in den Stufen davor (W-7).

## Verworfen

- **Jobarten für Zeitpläne und Prüfungen:** zu grober Takt für Fenster auf die Minute, Schreiblast im Jobprotokoll.
- **Eine Zahl erlaubter Verbindungen je Quelle** (E-28-02 (c)): von Marco nicht gewählt; Regel 11 verbietet
  Verbindungsverwaltung je Anbieter.
- **Zurückgestellt in der Datenbank merken:** nach einem Neustart wäre der Stand ohnehin neu zu berechnen
  (E-28-69 (a)).
- **Rückkehr zur Hauptquelle mit Zuschauer von selbst:** ein zweiter Bildsprung ohne Not; nur auf Befehl.
- **Prüfungen an den Schalter «Vorladen für Sender dieser Quelle» binden** (Review S1): widerspricht NF-1, DR-29 und
  LTV-017.04, von Marco am 29. November 2026 bestätigt. Der Schalter gilt nie für Prüfungen.
- **Ein Wiederanlauf, der Vorsorgliches freimacht** (Review M3, erste Variante): widerspricht `04` 5.3 Regel 2 und
  `AK-L-337`. Ein Wiederanlauf zählt als vorsorglicher Versuch und gibt nichts frei.

## Nachtrag nach den Reviews der Stufe 3 (30. November 2026)

Was Konzept und Abnahmekriterien schon festlegen:

- **Eine Quelle gibt keine weitere Verbindung** (Muster A, Ein-Strom-Betrieb; NF-3, `AK-L-334`, `AK-L-335`): Für einen
  Zuschauer oder einen startenden Dauersender weicht zuerst alles Vorsorgliche dieser Quelle. Nur für einen Zuschauer
  und zuletzt weicht der zuletzt gestartete Dauersender ohne Zuschauer, höchstens einer je Versuchsreihe. Er ist danach
  zurückgestellt mit der Ursache «Quelle» (`04` 5.3). Höchstens drei Versuche. Wann er bei einem spät frei werdenden
  Platz weicht, steht im zweiten Nachtrag. Bei Muster B gilt 5.3 unverändert.
- **Wiederanlauf** (`04` 5.3 Regel 2, `AK-L-337`): Er gibt nichts frei, und eine abgelehnte Verbindung ist genau ein
  Versuch, ohne «Zugang prüfen». Jeder Fehlschlag wartet die Leiter von 60 s, 5 und 15 Minuten ab, und der Server
  merkt sich die echte Grösse des Rings.
- **Vorladen und «automatisch»** (E-28-02 (b)) halten nie allein eine Verbindung zu einer Quelle mit ausgeschaltetem
  Schalter. `preload_max` gilt auch, wenn zwei Sitzungen gleichzeitig planen. 0 je Richtung lädt nichts vor.

Auslegungen der Bau-Session (nicht Marcos Wort):

- **Auslegung der Bau-Session, M3:** Solange ein zurückgestellter Dauersender auf einen Platz wartet, den er neben den
  anderen Dauersendern bekommen kann, beginnt kein Vorladen, kein «automatisch» und keine Prüfung, und «automatisch»
  pausiert. Bei der Ursache «Quelle» gilt das nur für diese Quelle. Ein Dauersender, der nie passt, sperrt nichts.
- **Prüfungen (S1):** Takt, Bremsen und `AK-L-092` stehen im zweiten Nachtrag; er ersetzt die erste Fassung.
- **Auslegung der Bau-Session, `not_permitted`** (`12` 4.5, Fund von Marco auf dev): Sind alle vorhandenen Ströme
  eines Senders `local_not_allowed`, sehen Zuschauer den Zustand `not_permitted` statt «gestört», und der Start endet
  mit `live_channel_not_permitted`. Eine fehlende Bestätigung ist kein Ausfall: keine Ausfallmeldung, kein «gestört»
  in der Übersicht. Fällt die Quelle danach wirklich aus, zählen die 10 Minuten ab diesem Ausfall.
- **Eine Regel für den Zustand eines Senders** (`model.LiveHealthOf`; `15` LA-05, LA-06): Zuschauer, Senderliste,
  Filter, Zahlen und Senderansicht folgen ihr. Es entscheidet der erste Strom, den der Server verbindet, unter denen,
  die zählen (zweiter Nachtrag). `15` LA-05 verlangt «Ziel im Heimnetz nicht freigegeben» als
  eigenen Zustand und Filter (`AdminLiveChannelStatus` `not_permitted`).
  **Auslegung der Bau-Session:** Für einen Sender mit einem blockierten und einem laufenden Strom nennt `15` keinen
  Zustand. Er ist «Verfügbar», denn er ist kein Ausfall. Die Zeile zählt seine blockierten Ströme
  (`notPermittedStreams`) und nennt nie eine blockierte Quelle als aktive, und LA-06 zeigt den Zustand jedes Stroms.
  Der Filter findet nur Sender, bei denen alles blockiert ist. Wartet ein Dauersender auf die Bestätigung, steht in
  LA-12 (`LiveIngestState`) und in LA-13 (`LiveDisturbance.kind`) `not_permitted` statt «gestört» oder «nicht
  erreichbar».
- **Eine Regel für alle Zahlen** (Design-Review; Abfrage `ListLiveNotPermittedChannels`): Ein Sender zählt bei einer
  Quelle, wenn er eingeschaltet, nicht verschwunden und nicht gelöscht ist, einen vorhandenen Strom dieser Quelle hat
  und die Zuschauer ihn als `not_permitted` sehen. `channelsNotPermitted` zählt jeden Sender einmal, auch bei mehreren
  blockierten Quellen. `source_not_permitted` erscheint für eine eingeschaltete Quelle, wenn mindestens ein Sender und
  mindestens die Hälfte betroffen sind.
  **Auslegung der Bau-Session, Nenner:** die eingeschalteten, nicht verschwundenen und nicht gelöschten Sender mit
  einem vorhandenen Strom der Quelle. `counts.active` passt nicht, weil es auch Sender zählt, deren Strom aus dieser
  Quelle verschwunden ist. Folge: Kommen neue Sender ausgeschaltet herein, erscheint der Eintrag erst nach dem
  Einschalten. `localNotAllowed` der Quelle nennt Netze und Ports schon direkt nach dem Import. Alle Zahlen liest der
  Server bei jeder Abfrage aus der Datenbank.
- **Auslegung der Bau-Session, Meldungen (S3, L11):** Eine Meldung gilt erst als gemacht, wenn `NotifyAlerts` sie
  angenommen hat; sonst kommt sie beim nächsten Tick wieder. Die Zurückstellungen eines Ticks gehen zusammen weiter,
  mit weiterhin einer Meldung je Sender. Sender ohne bekannte Quelle teilen sich keine Ausfallmeldung.
- **Auslegung der Bau-Session, `zapUiOpen` (S4):** Es verlängert das Vorladen höchstens bis 10 Minuten nach dem
  letzten Wechsel.
- **Auslegung der Bau-Session, `Server-Timing` (S2):** Die Kopfzeile bekommt nur das Hauptprofil eines Administrators
  (wie die Verwaltung, ADR 0005, ADR 0014), weil die Zeiten
  verraten, ob schon jemand anders den Sender empfängt.
- **Auslegung der Bau-Session, Zeitzone (L6):** Das Nachtfenster und ein Zeitplan mit unbekannter Zone richten sich
  nach der Zone der Jobfenster.

## Zweiter Nachtrag: zweites Review und Werkswert 24 Stunden (30. November 2026)

**Marcos Entscheid:** Ruhende Sender werden ab Werk alle 24 Stunden geprüft («Mach 24h, das reicht.», über die
Koordinator-Session; `04-entscheidungen.md`, fünfter Nachtrag zu Frage 37). Migration 00097, Einzelheiten in `07` 3.1.
NF-1 und DR-29 gelten weiter: Der Schalter «Vorladen für Sender dieser Quelle» gilt nicht für Prüfungen.

Was Konzept und Abnahmekriterien schon festlegen, jetzt auch im Code:

- **Schalter aus** (E-28-02 (b), NF-2, `04` 5.3 und 6.1, `AK-L-358`): Bei Sendern mit mehreren Quellen verlässt
  Vorsorgliches eine Quelle, deren Schalter ausgeht. Es läuft über die nächste mit eingeschaltetem Schalter weiter oder
  endet.
- **Karenz** (`04` 5.3 «Freigabe»): Ein abgelehntes Vorladen oder «automatisch» beendet keine Karenz. Solange
  «automatisch» pausiert oder die Quelle ruht, hängt sich nichts Vorsorgliches an den Strom eines Zuschauers.
- **Sofort neu verbinden** (`04` 5.3): Ein wartender Dauersender verbindet innert 5 s, sobald er einen Strom hat, den
  der Server verbinden kann. Das gilt nach einer Freigabe, einer gewählten Schnittstelle und dem Einschalten einer
  Quelle. Ein Sender mit verbindbarem Strom behält seine Leiter. **Jede** Änderung der festen Ziele, auch ein
  zusätzliches, ist ein neuer Regelstand und beendet die Empfänger der Quelle (`04` 5.1 und T-29, `12` SM-47). Ein
  laufender Dauersender behält seinen Halt, verbindet aber einmal neu (`TestMulticastTargetsOneByOne`).
- **Zurückgestellt** (E-28-32 (A)): Ein Wiederanlauf, der weicht, bevor er läuft, setzt weder Beginn noch Zahl der
  Fehlversuche zurück, und der Sender wird nach 10 Minuten gemeldet.

Auslegungen der Bau-Session (nicht Marcos Wort):

- **Wann ein Dauersender bei Muster A weicht.** Geprüft: E-28-30 (a), NF-3, DR-28, `04` 5.3 «Ablehnungen» und 8.2,
  `AK-L-334` (b) und `AK-L-335`; keine Stelle regelt die verzögerte Freigabe. Festlegung des Koordinators der
  Bau-Session, noch offen in der Liste für Marco: Wird für den Zuschauer ein Platz frei, wartet er darauf. Als Platz
  zählt eine eigene Verbindung, die gerade endet oder in den letzten 10 s endete und die die Quelle angenommen hatte.
  Nur ohne einen solchen Platz weicht der zuletzt gestartete Dauersender sofort. Scheitern alle drei Versuche, bekommt
  der Zuschauer `live_source_rejected`, und erst dann weicht ein Dauersender. Ein Platz zählt nur für einen Zuschauer,
  und einer, den seither eine andere Verbindung belegt hat, für keinen. Wir merken uns dafür nur die Enden unserer
  eigenen Verbindungen, im Speicher; eine Zahl je Quelle gibt es nicht.
- **Kein Sperren durch eine Zurückstellung, die nicht enden kann** (zu M3): Solange ein anderer Dauersender mit der
  Quelle verbunden ist, hält ein dort zurückgestellter nichts Vorsorgliches fern.
- **Grenzen der Prüfungen:** Der Takt ist der kleinste Abstand zwischen zwei Prüfungen eines Senders, bei den übrigen
  mindestens 24 Stunden. Ein Favorit mit einem Fenster in dieser Zeit wartet auf die Prüfung davor. Kommt sie zwei
  Takte lang nicht, wird er als Favorit geprüft. Höchstens 20 Prüfungen von Favoriten und übrigen Sendern in einem
  beliebigen Takt, je zur Hälfte, wenn die übrigen eingeschaltet sind: ab Werk höchstens 20 in beliebigen 24 Stunden,
  bei 6 Stunden 80 (`TestCheckFavoritesFlood`). 10 Minuten Abstand je Quelle, auch nach jedem Start des Servers für
  jede Quelle. Für Prüfungen vor einem Fenster gelten Deckel und Abstand nicht, sie warten nach dem Start eine Minute.
  Das sind Zeiten, keine Zahl von Verbindungen je Quelle (Regel 11).
- **Gespeicherte letzte Prüfung:** Z-9 («flüchtig») gilt nicht mehr für den letzten Prüfzeitpunkt. Er steht in
  `live_channel_checks`, geschrieben vor dem Verbinden; ohne ihn läuft keine Prüfung. Eine Prüfung, die verbunden war
  und dann wich, zählt (früher behielt der Sender seinen Platz), hat aber kein Ergebnis. Eine ohne Verbindung zählt
  nicht.
- **Reihenfolge:** Die Quellen kommen reihum. Eine Quelle in ihren 10 Minuten fällt vor der Auswahl weg. Innerhalb einer
  Quelle kommt der Sender dran, der am längsten nicht geprüft wurde. Die Auswahl unter 10'000 Sendern dauerte auf dem
  Entwicklungsrechner 0,6 ms, davon 0,2 µs unter der Sperre der Stromverwaltung (ein Lauf, kein Zielwert).
- **`AK-L-092` ist nicht ganz erfüllt.** `TestCheckWholeDay` belegt mit echtem Katalog, Werkswert 24 und gestellter Uhr
  mehr als zwei Tage über drei Arten von Neustart (mitten in einer Prüfung, jede Minute, alle 14 Minuten): höchstens eine Prüfung zugleich, mindestens 5 s Pause, keine an
  empfangenen oder ruhenden Quellen, 10'000 Sender nicht reihum, je Sender höchstens eine in beliebigen 24 Stunden
  (auch mit «übrige») und keine durch den Import. Mit 6 Stunden sind die Zahlen verletzt; der Test sieht das. **Offen**
  sind «jede höchstens 10 s» (`17`), das `05` 9.5 und `04` 5.3 widerspricht und deshalb nicht gebaut ist, und Sender mit
  Aufnahme (Stufe 5).
- **`AK-L-361` ist nur zum Teil belegt:** Den Zähler «Vorladen mangels Platz unterlassen» gibt es nicht, und das
  Konzept nennt keinen Ort, der ihn zeigt.
- **Welche Ströme zählen** (`model.LiveHealthOf`): vorhandene Ströme eingeschalteter Quellen, deren Zugang da ist. Es
  entscheidet der erste davon, den der Server verbindet; ein Sender mit einem DRM-Strom und einem laufenden ist nicht
  mehr «gestört». Zählt keiner, ist der Sender für Zuschauer `unknown` und in der Verwaltung «Verfügbar», wie bei jedem
  unbekannten Zustand. `14` und `15` nennen keinen Zustand für einen Sender, dessen einzige Quelle ausgeschaltet ist.
  «Ohne Quelle» passt nicht, weil die Verwaltung dann das Löschen anbietet. Grenze: Ein Eintrag, den nur ein fremder
  Schlüssel lesbar machte, fällt nicht auf, wenn seine Quelle keine eigenen Geheimnisse hat.
- **`source_not_permitted` (S-11):** Der Entscheid steht je Quelle in `LiveSource.notPermittedAttention`, aus derselben
  Funktion wie in der Übersicht. Das Kürzen auf 50 Einträge entfernt ihn nie. Deshalb hat die Liste im Vertrag keine
  feste Höchstzahl mehr.
- **Vorschau (S-12, `15` 3.4, `12` 4.5):** `LiveSourceTest.localNotAllowed` nennt Netze (/24, /64) und Ports, nie eine
  Adresse, und steht nur in dieser Antwort. Ein doppelter Eintrag zählt wie nach dem Import einmal.
- **Erledigt durch Marcos siebten Nachtrag zu Frage 37 (Punkt 8, 2. Dezember 2026): «Schnittstelle fehlt» in der Verwaltung, Schalter «Aktiv» gesperrt, 422 `interface_missing` beim Einschalten (Auslegungen Z-8a bis Z-8c in `15` 3.3; Vertrag 1.54.0). Der folgende Text beschreibt den früheren Stand.**
- **Widerspruch, gemeldet und nicht gebaut (S-13):** Ein bestätigtes Multicast-Ziel ohne Schnittstelle ist
  `invalid_target`. `12` 4.10 und `15` 2a rechnen die Lauschadresse zum Ziel, dieses Projekt hat sie seit ADR 0051 als
  eigenes Feld, und kein Papier nennt einen Zustand dafür. Was heute erscheint, hält `TestMulticastWithoutInterface`
  fest: für Zuschauer `unknown` und beim Start `live_source_unreachable`, in der Verwaltung «Verfügbar», bei einem
  Dauersender `disturbed` mit `live_channel_unavailable` (LA-12 und Übersicht) und `unreachable` (LA-13).
- **Überholtes Umschalten:** Ein Tune, den ein neuerer überholt hat, lenkt das Vorladen nicht mehr um (Fund beim
  Wiederherstellen des Tests mit überlappenden Umschaltungen).

## Dritter Nachtrag: drittes Review (30. November 2026)

Keine neue Regel; drei Stellen folgen jetzt im Code dem, was oben steht (Commits `c3a5d866`, `abd240a5`,
`369b7e4e`). Auslegungen der Bau-Session wie im zweiten Nachtrag, nicht Marcos Wort.

- **Ein belegter Platz zählt für keinen Zuschauer** (N1, zweiter Nachtrag «Wann ein Dauersender bei Muster A
  weicht»): Belegt eine andere Verbindung den Platz, auf den ein Zuschauer wartet, verliert er den Anspruch, und
  beim nächsten Nein weicht der zuletzt gestartete Dauersender. Vorher wartete der Zuschauer weiter und scheiterte
  nach drei Versuchen (`TestPlacesTakenByAnother`). Grenze: Hatte der Anbieter in Wahrheit einen Platz mehr, weicht
  der Dauersender unnötig; die Zahl kennt Slouchcat nicht (Regel 11).
- **Ein Wiederanlauf, der weicht, bevor er läuft,** steht im Protokoll als `deferred`, nicht als `resume_failed`
  (N4, E-28-32 (A)); Beginn und Zahl der Fehlversuche bleiben (`TestDisplacedRestartIsReported`).
- **Keine Prüfung neben einer empfangenen Quelle, auch im Wettlauf** (N8, `AK-L-092`): Der Start einer Prüfung
  fragt unter derselben Sperre wie der Start eines Stroms noch einmal, ob von der Quelle gerade empfangen wird. Ein
  Dauersender startet dagegen auch neben einer Prüfung; die Prüfung weicht zuerst (`04` 8.2,
  `TestCheckNotBesideReceivedSource`).
- **Offene Frage, nicht geändert (F-3):** Startet ein Zuschauer genau den Sender, den eine Prüfung gleich prüfen
  will, hängt sich die Prüfung an seinen Strom. Es entsteht keine Prüfverbindung, aber ein `check_ok` auf dem Strom
  eines Zuschauers.

