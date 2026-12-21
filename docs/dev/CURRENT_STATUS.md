# Aktueller Stand

## Konzept 32 (Fernsehaufnahmen): Spezifikation und Bauplan zur Freigabe vorgelegt (19. Dezember 2026)

Marcos Auftrag vom 19. Dezember 2026 («SlouchCat – LiveTV-Aufnahmefunktion (DVR)», 19 verbindliche Entscheide
DVR-001 bis DVR-019) hebt den Ausschluss von Aufnahmen für genau diese Funktion auf. Paket 1 des Auftrags
(Analyse, Spezifikation, Bauplan) liegt auf dem Zweig `claude/konzept-aufnahmen` (ab `dd617cb1d`), **nicht in
`main`, nicht gepusht**:

- Auftrag im Wortlaut: `docs/planning/32-aufnahmen/auftrag-2026-12-19.md`.
- Konzept: `docs/planning/32-aufnahmen/README.md`, **Fassung 2 nach unabhängiger Prüfung** (Architektur,
  Empfang, Datei, Planung, Kontingente, Rechte und Altersregel, Metadaten, Wiedergabe, Daten, Schnittstellen,
  Oberflächen, Statistik, Sicherheit und Testbetrieb, Abnahmekriterien je Vorgabe, Risiken und Annahmen, Bauplan
  der Pakete 2 bis 9).
- Unabhängige Prüfung von Fassung 1 (Kritiker 27 Befunde, zweiter Architekt 29, Sicherheitsprüfer 25, davon
  1 kritisch) und was Fassung 2 daraus gemacht hat: `docs/planning/32-aufnahmen/pruefung.md`. Die wichtigsten
  Änderungen: Herkunft im Testbetrieb an jeder Stelle (auch Serienregeln und Wiederherstellen), keine
  Schreibprobe vor der Marke, der vorhandene ruhige Dauerversuch statt neuer Anläufe, Schonfrist für
  umschaltende Zuschauer, zwei Goroutinen je Aufnahme, ffmpeg und ffprobe nur über die Pipe, ein Lauf des
  Transcoders nie über eine Naht. Danach eine Lesung von Fassung 2 nur auf innere Stimmigkeit (elf
  Unstimmigkeiten, eingearbeitet; `pruefung.md`, 3.5). Die drei Prüfer haben Fassung 2 nicht gesehen.
- ADR 0062 «Fernsehaufnahmen als Verbraucher des einen Empfangs», Status «vorgeschlagen»; Nachträge in ADR 0057
  (Testbetrieb), 0059 (ein Empfang) und 0060 (Pause).
- Nachgezogen: CLAUDE.md Regel 11, Nicht-Ziele in Spec und Plan, Konzept 31 (1.2, 5.9, 12, 13, 21.6),
  Entscheidungsprotokoll Frage 41.

**Mit der Spezifikation war nichts gebaut.** Migrationen beginnen mit 00109, der Vertrag wird 1.60.0
(additiv). Den Bau ab Paket 2 beschreiben die Unterabschnitte «Bau: …» unten.

**Marcos Wort während der Analyse:** «Ich gehe schlafen. Mache einfach weiter und folge den Empfehlungen. Du
bist autonom.» Die dreizehn Produktfragen aus Analyse und Prüfung (O-2 bis O-14, Konzept 32 Abschnitt 21.2)
sind darum nach der jeweiligen Empfehlung entschieden und einzeln mit ihrer Alternative aufgeführt. Bestätigt
hat Marco sie nicht; er kann jede umstossen. Die mit den spürbarsten Folgen:

- **O-8:** Eine laufende Aufnahme behält ihren Platz beim Anbieter bis zum Ende ihres Fensters, auch wenn ihre
  Quelle gestört ist (DVR-001). Bei einem Zugang mit einem Platz ist dann so lange kein anderer Sender schaubar.
- **O-4:** Ein Profil mit Altersgrenze sieht seine eigene Bestellung erst, wenn ihre Freigabe bekannt und
  erlaubt ist, und kann sie bis dahin nicht absagen.
- **O-9:** Keine Obergrenze gleichzeitiger Aufnahmen je Konto.
- **O-10:** «Abgeschlossen» heisst: Es fehlen höchstens 10 Sekunden Sendezeit.

**Offen bei Marco:**

1. **Das Mockup fehlt (O-1).** `SlouchCat_DVR_Mockup.html` lag dem Auftrag nicht bei und ist auf dem Rechner
   nicht zu finden. Ohne die Datei beginnen die Oberflächen-Pakete 6 (Web) und 7 (Android) nicht. Zielort:
   `docs/planning/mockups/32-aufnahmen/SlouchCat_DVR_Mockup.html`.
2. **Freigabe des Konzepts** und der Entscheide O-2 bis O-14.
3. Wie immer nur auf sein ausdrückliches Wort: Einspielen auf dev (dev hält seinen Stand des Fernsehens), Push,
   Pull Request und CI, Merge nach `main`, Tag, Release. Nichts davon ist geschehen.

**Geprüft:** Nur Dokumente; kein Lauf von `task check:fast` oder `task ci`, weil der Zweig keinen Code ändert.
Messungen, Prototypen und Läufe gegen echte Anbieter gab es auftragsgemäss nicht.

### Bau: Paket 2 (Speicher)

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt.

- **Vertrag 1.60.0** (additiv): vier Operationen der Verwaltung (`x-visibility: admin`):
  `getLiveRecordingSettings`, `updateLiveRecordingSettings` (Ordner und Standard-Kontingent),
  `listLiveRecordingAccounts`, `setLiveRecordingQuota` (eigener Wert 1 bis 100 000 GB, `null` zurück zum
  Standard). Ein Ordner, der eine Prüfung nicht besteht, antwortet 409 `recording_folder_invalid` mit
  `recordingChecks`; ein Ordner von produktiv im Testbetrieb 409 `sandbox`.
- **Migration 00109:** `accounts.recording_key` (26 Zeichen, eindeutig) und `accounts.recording_quota_gb`;
  die Einstellungen `recording.root`, `recording.store` und `recording.quota_default_gb` (ab Werk 50, im Code)
  in `settings`. Eingefrorener Stand `testdata/db/aufnahmen-2.sql`. Abfragen in `server/queries/recordings/`,
  erzeugt nach `store/recordingq`, nur aus `internal/recording` erlaubt (`depguard`).
- **`internal/paths`:** `OpenDirIn` öffnet einen echten Unterordner als eigene Wurzel, `SpaceAt` liest den
  freien Platz.
- **`internal/recording/store`:** die Ordnerprüfung K32-S-01 (sechs Prüfungen, keine schreibt, zwei Hinweise),
  die Marke `.slouchcat-recordings` (K32-S-02, angelegt nur mit `O_EXCL` in einem leeren Ordner, nie
  geändert), die Zustände K32-T-12, der Kontoschlüssel K32-S-03 und der Kontoordner als eigene Wurzel
  (K32-S-04), die Reserve von 2 GiB als Konstante.
- **`internal/recording`:** der Dienst für die vier Operationen mit dem Ordnerwechsel nach 6.7 (leerer Ordner
  bekommt eine neue Ablage-Kennung, ein Ordner mit der Marke der eingestellten Ablage wird wieder angenommen),
  verdrahtet in `main` mit `cfg.Sandbox`, den Wurzeln und den Serverordnern; beim Start steht der Zustand im
  Protokoll (`recording folder`).
- **Gegenprüfung:** `library.ValidateNewRoot` lehnt eine Bibliothek gleich, in oder über dem Aufnahmeordner ab
  (`ErrRecordingFolder`), die Ordnerprüfung das Umgekehrte.
- **Testbetrieb:** neue Klasse `marked` im Wächter (`doc.go`, `sites_test.go`, eigener Test
  `TestSandboxMarkedClassNeedsAGuardTest`); in `sites.txt` stehen `CreateMarker` und `OpenAccount` als
  `marked` mit `TestSandboxRecordingNoMarkerInAFolderOfProduction`,
  `TestSandboxRecordingNoAccountFolderInAFolderOfProduction` und `TestSandboxRecordingProductionFolderIsReadonly`
  (falsches Gegenüber: ein Ordner mit der Marke von produktiv; kein Schreiben, kein neuer Eintrag, die Marke
  bleibt Byte für Byte gleich). `TestSandboxLiveAsInProduction` unverändert grün.
- **Skripte:** `refresh.sh` übernimmt `compose.recordings.yaml` nicht; Riegel (c) in `refresh.sh` und
  `dev-deploy.sh` hält an, wenn `/recordings` oder der Ordner aus `RECORDINGS_DIR` von produktiv (gleich, darin
  oder darüber) beschreibbar eingehängt ist. Neue Fälle in `refresh.test.sh` (26 bis 26i) und
  `dev-deploy.test.sh` (5k bis 5p).
- **Auslieferung:** `deploy/compose.recordings.yaml` (`${RECORDINGS_DIR:?}:/recordings`, beschreibbar,
  ausserhalb von `/media`), Prüfung in `task deploy:config`, Abschnitt «Aufnahmen von Fernsehen: der
  Aufnahmeordner» in `docs/INSTALLATION.md`, Zeilen in `deploy/README.md`.

**Nicht gebaut** (spätere Pakete oder bewusst offen): die tägliche Prüfung des Ordners (es gibt noch keinen
Job), Belegung, Zahl der Aufnahmen und Regeln in der Kontoliste (3b), unbekannte Dateien (4c), eine Seite in
der Verwaltung (6). Die Funktion für den Kontoschlüssel hat noch keinen Aufrufer im Server. Regel 13 in
`CLAUDE.md` hat der Koordinator danach nachgezogen (`29143103c`).

**Prüfung und Korrekturen.** Zwei unabhängige Prüfungen (Code, Sicherheit) haben Paket 2 gelesen: freigeben
nach Korrekturen, ein hoher Befund. Behoben auf demselben Zweig:

- **Speicher im Speicher (S-H1, hoch):** Ein leerer Ordner *in* einem Ordner mit Marke (etwa
  `…/recordings/accounts/<Schlüssel>` von produktiv) bestand alle Prüfungen; die Kopie hätte dort eine eigene
  Marke angelegt. Jetzt scheitert Prüfung 5, sobald ein Ordner darüber (aufgelöster Pfad bis `/`, auch über
  die freigegebene Wurzel hinaus) einen Eintrag `.slouchcat-recordings` trägt (nur `lstat`); Zustand
  `foreign`. Gilt im Testbetrieb und produktiv. Test `TestSandboxRecordingNoStoreInsideAFolderOfProduction`,
  in `sites.txt` bei `CreateMarkerAfter` (früher `CreateMarker`) und `OpenAccount`.
- **Wettläufe (S-N1, S-N2):** Der geöffnete Ordner muss der geprüfte sein (`os.SameFile`, sonst
  `paths.ErrChanged`); die Marke wird nicht blockierend geöffnet und muss die gesehene gewöhnliche Datei
  sein, ein FIFO hängt nichts mehr auf.
- **Pfadvergleich (S-N5):** `Related` vergleicht zusätzlich Gerät und Inode des Ordners und seiner Vorfahren.
- **Eigener Typ (S-N7):** `OpenAccount` gibt `store.Account` zurück, das sein Root nicht herausgibt;
  Schreiben und Löschen kommen in 4b und 4c als Methoden dieses Typs, vor jedem Löschen mit erneut gelesener
  Marke.
- **Marke erst vor dem Commit (C-M1, C-N3):** Der Dienst zieht die Kennung, schreibt die Einstellungen in einer
  Transaktion, legt dann die Marke an und bestätigt erst danach; scheitert die Marke, wird zurückgerollt. Eine
  gescheiterte Prüfung nennt die Prüfung, die wirklich scheitert.
- **`readonly` nur für die eigene Installation (C-N4, C-N5):** `readonly` und 409 `sandbox` gelten nur für
  den Ordner mit der Kennung der Einstellung und dem Betrieb produktiv; eine andere Kennung ist `foreign` und
  409 `recording_folder_invalid`. Den Betrieb liest `StateOf` nur noch aus der Prüfung.
- **Kontingent (C-N1):** Fehlt `quotaGb`, antwortet die Schnittstelle 422; `null` führt weiter zum Standard.
- **Skripte (S-N3, S-N4):** `dev-deploy.sh` liest `RECORDINGS_DIR` wie `refresh.sh` (`env_get`); ein Wert,
  der ohne abschliessende Schrägstriche leer ist (`RECORDINGS_DIR=/`), hält in beiden an.
- **Tests und Klarheit (C-N6 bis C-N9):** ehrlicher Kommentar am Test ohne Testbetriebs-Abhängigkeit, ein
  Schlüssel mit 26 Zeichen im Formtest, ein Test mit gleichzeitigem `AccountKey`, `paths.CheckRel` statt einer
  Schein-Wurzel.
- **Versuchsordner auf test und dev (C-M2):** Riegel (c) bleibt streng; das Rezept für einen eigenen Ordner an
  einem anderen Ziel über `compose.env.yaml` steht in `docs/dev/UMGEBUNGEN.md`.

- **Nachprüfung (Verfügbarkeit, mittel):** Nach C-M1 lief die ganze Ordnerprüfung innerhalb der offenen
  Schreibtransaktion; auf einer hängenden NFS- oder CIFS-Freigabe hätte sie die eine Schreibsperre des
  Servers unbegrenzt gehalten. Jetzt prüft der Dienst vor `BeginTx`, und in der Transaktion legt nur noch
  `CreateMarkerAfter` mit dem Bericht des Vorlaufs die Marke an (Ordner öffnen mit `SameFile`-Vergleich, einmal
  auflisten, `O_EXCL`, schreiben, `Sync`). Es bleibt das Fenster, in dem die Freigabe genau zwischen Prüfung
  und Anlegen hängt. Tests `TestUpdateSettingsChecksBeforeTheWriteTransaction` und
  `TestCreateMarkerAfterRunsNoSecondCheck`.

**Bekannte Grenzen:** Scheitert das `Commit` der Einstellungen, nachdem die Marke geschrieben ist, bleibt sie
liegen, und der Ordner gilt danach als fremd (ein Fenster von einem Aufruf; nie wird eine Marke gelöscht oder
die Kennung einer fremden Marke übernommen). Riegel (c) erkennt den Ordner von produktiv nur am Host-Pfad aus
`RECORDINGS_DIR` und am Ziel `/recordings`; ein benanntes Volume mit Treiber-Optionen sieht er nicht, dann bleibt
die Marke die letzte Absicherung. Eine Sperre «leerer Ordner bei gesetzter Kennung» kommt mit Paket 3b an die
Regel «solange Aufnahmen bestehen». Hängt jemand auf einer Kopie nur einen **Unterordner** des Speichers von
produktiv ein, liegt die Marke über dem Einhängepunkt und ist im Container unsichtbar; ein leerer Ordner darin
lässt sich dann als eigener Speicher festlegen. Das verlangt eine bewusst gebaute Einhängung am Riegel der
Skripte vorbei; weder Marke noch Skripte fangen es. `dev-deploy.sh` kennt den Ordner von produktiv nur aus der
`.env` von dev (bei der letzten Auffrischung von produktiv kopiert); ändert jemand dort `RECORDINGS_DIR` von
Hand, bleibt nur der Vergleich mit dem Ziel `/recordings`.

### Bau: Paket 3a (Programmdaten)

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt. Der
Vertrag ändert sich nicht.

- **Leser (K32-T-33, `internal/live/epg/episode.go`):** Der XMLTV-Leser behält für jede Sendung, die er
  behält (nicht im Zuordnungslauf und nicht für verworfene Sendungen), Staffel und Folge aus `episode-num`
  `xmltv_ns` (in der Datei nullbasiert, gespeichert einsbasiert, auch «n/gesamt»), aus `onscreen` nur die
  Formen «S02E05» und «2x05» (in dieser Form höchstens drei Ziffern Staffel und vier Ziffern Folge, damit
  «1920x1080» keine Folge ist), dazu aus `dd_progid` die Serienkennung (Teil vor dem Punkt) und die
  Folgenkennung (nur mit einem Folgenteil, der nicht aus lauter Nullen besteht), die Kategorien (höchstens 16
  zu je 128 Zeichen, Reihenfolge der Datei) und das Jahr aus `date`. `xmltv_ns` hat Vorrang; nur wenn es keine
  Staffel liefert und `onscreen` Staffel und Folge mit derselben (oder keiner anderen) Folgennummer, gilt
  `onscreen`. Jede Angabe hat eine harte Grenze; was nicht sicher lesbar ist, bleibt leer, ohne den Lauf
  scheitern zu lassen. Altersangaben und Bilder werden weiterhin nicht übernommen.
- **Migration 00110:** `live_programmes` bekommt `season`, `episode`, `episode_id`, `series_id`,
  `categories` (JSON-Array) und `year`, alle leer erlaubt, je mit CHECK, ohne Index. Eingefrorener Stand
  `testdata/db/aufnahmen-3a.sql` (eine Sendung von vor 00110 behält alle Werte).
- **Speichern und Lesen:** `InsertLiveProgramme` füllt die neuen Spalten; die Abfragen und die Antwort des
  Programmführers bleiben unverändert (13.1). `live.Service.ChannelProgrammes` liefert die Sendungen eines
  Senders in einem Zeitraum mit den Folgenangaben, über die **jetzige** Zuordnung zum Programmkanal; sie prüft
  keine Rechte und ist für Paket 3b gedacht.
- **Rückruf (K32-T-28, A-17, `internal/live/guidehook.go`):** `live.Service.OnGuidesLoaded` trägt eine
  Funktion ein, die jeder Lauf der Programmdaten an seinem Ende aufruft, auch ein teilweise gescheiterter oder
  abgebrochener, mit den Quellen, deren Sendungen er ersetzt hat. Der Rückruf läuft in einer eigenen
  Goroutine ausserhalb jeder Sperre von `live`; nie zwei gleichzeitig, Läufe dazwischen werden zu einem Aufruf
  mit der Vereinigung ihrer Quellen zusammengefasst; ein Panic wird ohne seinen Wert protokolliert. `Stop`
  bricht seinen Kontext spät ab (nach den Empfängen und der Hintergrundarbeit) und wartet höchstens 10 s. Der
  Rückruf darf selbst kein Laden anstossen. Nutzer ist bisher nur der Test.

**Geprüft (Stufe 1):** `go test ./internal/live/...` ganz grün; die neuen Tests des Lesers, des Speicherns und
Lesens und des Rückrufs (auch unter `-race`); `TestFrozenStatesMigrate` und `TestMigration00110…`;
`task server:check:fast` gegen den Stand vor dem Paket; `golangci-lint` ohne Befund.

**Prüfung und Korrekturen.** Eine Prüfung hat Paket 3a gelesen: kein kritischer oder hoher Befund. Behoben:
Die Folgenangaben werden nur noch für behaltene Sendungen berechnet (das Laden wird nicht langsamer); der Test
des Zusammenfassens prüft die Vereinigung zweier Läufe mit je einer Quelle; `onscreen` ergänzt eine fehlende
Staffel von `xmltv_ns` und erkennt keine Auflösungen mehr; die Beschreibung des Rückrufs nennt, wann sein
Kontext endet, dass er unter keiner Sperre läuft und kein Laden anstossen darf; ein Test belegt, dass der Wert
einer Panic nicht ins Protokoll gelangt.

### Bau: Paket 3b, Teil 1 (Planung)

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt.
Vertrag 1.60.0, nur additiv.

- **Migration 00111 (Abschnitt 12):** Tabelle `recordings` mit allen Spalten des Konzepts, auch denen, die
  erst der Schreiber füllt (Bytes, Dauer, Nähte, fehlende Sendezeit, Kennung des Speichers, relativer Pfad,
  «ganze Sendung»), Altersfreigabe als eigene Spalte (leer = unbekannt = 18). Die zwei partiellen eindeutigen
  Indizes aus K32-T-30, Indizes für Planer, Listen und Verweise. `rule_id` ist eine einfache Zahl ohne
  Fremdschlüssel: Teil 2 legt `recording_rules` an, leert die Spalte beim Löschen einer Regel und ergänzt den
  eindeutigen Index je Regel und Sendungsbeginn, ohne `recordings` neu zu bauen. Die Sicht
  `visible_recordings` ist die eine Stelle der Altersregel (`COALESCE(age_rating, 18) <= min(Profil, Konto)`),
  des Fernsehrechts von Konto und Profil und der Kontotrennung. Eingefrorener Stand
  `testdata/db/aufnahmen-3b1.sql`.
- **Aufnahmedienst (`internal/recording/recordings.go`, `quota.go`):** Einzelaufnahme (der Server sucht die
  Sendung über die **jetzige** Zuordnung des Senders und kopiert sie; 409 `programme_changed`; 200 mit der
  vorhandenen; Fenster ±5 min; 422 `programme_too_long` über 12 Stunden), Sofortaufnahme (laufende Sendung ohne
  Dauer, sonst Dauer aus 30/60/90/120/180; Ordner, Platte und Kontingent sofort mit 409; ohne Platz angelegt
  und wartend, 201), Listen nach Ansicht mit Cursor und Zahl, Einzelheiten, Absagen und Beenden, Speicheranzeige,
  Kennzeichen für den Programmführer. Prüfreihe nach 9.6 an jeder Operation im Dienst: Fernsehrecht (404),
  Konto (404), «Nur im Heimnetz» als Strengeres aus gemerktem und heutigem Wert (404), Altersregel (404, beim
  Anlegen 202 nach O-4), Recht zum Ändern (403 `recording_not_yours`), dann Zustand und Grenzen. Schutzgrenze
  500 geplante je Konto (422).
- **Planer (`internal/recording/planner.go`):** austauschbare Uhr, ein Wecker auf das nächste Ereignis,
  Sicherheitsprüfung alle 30 s, Versuch einer Wartenden alle 10 s und beim Signal «Platz verfügbar»
  (`SlotAvailable`, exportiert, blockiert nie). Jeder Übergang ist eine bedingte Änderung einer Zeile;
  höchstens ein Lauf je Aufnahme. Wiederherstellen nach K32-T-25, die Herkunft zuerst. Prüfreihe K32-T-26:
  Herkunft, Recht und Sender, Ordner/Platte/Kontingent ohne Wirkung nach aussen, dann die Engine, dann die
  Zulassung als Transaktion (scheitert sie, wird der Lauf sofort beendet und die Aufnahme wartet).
  Endzustände nach K32-T-21 mit der Rangfolge der Gründe aus 7.1; «Abgebrochen» ohne Daten entfernt die Zeile.
  Herkunft im Testbetrieb nach 17.2: Eine fremde Zeile beginnt nie, wird nie fortgesetzt und bleibt im
  offenen Fenster unberührt; danach schliesst die Kopie sie nur in der Datenbank ab.
- **Engine:** eine schmale Schnittstelle (`Begin`, `Settle`, ein `Run` mit `Write`, `Stop`, `Done`,
  `Result`), die nicht vom Mitschnitt in `live` abhängt. Die Attrappe gibt es nur in den Tests; die Engine
  des Servers ist der Schreiber aus Paket 4b.
- **Verwaltung:** `getLiveRecordingActivity` mit Sender, Zeit, Zustand und Konto, ohne Titel (O-13); Belegung
  und Zahl der Aufnahmen in `getLiveRecordingSettings`, `listLiveRecordingAccounts` und
  `setLiveRecordingQuota`. Sperre aus 6.7: Solange Aufnahmen des laufenden Betriebs in einen Speicher
  geschrieben wurden, nimmt der Server beim Festlegen nur einen Ordner mit der Marke desselben Speichers an;
  ein leerer Ordner (auch derselbe Pfad) wird mit 409 `recording_folder_invalid` (`empty_or_marked`)
  abgelehnt und bekommt keine Marke. Solange eine Aufnahme des laufenden Betriebs läuft, ändert sich der
  Ordner gar nicht, auch nicht auf einen Ordner mit der Marke desselben Speichers: 409 `recording_active`
  (Vertrag 1.60.0, nur ein neuer Code an der bestehenden 409). Beides prüft der Server in der
  Transaktion, die die Einstellung schreibt, noch einmal; die Zulassung liest die Einstellung in ihrer
  Transaktion und lässt eine Aufnahme nicht zu, wenn der Speicher seit der Runde gewechselt hat.
- **Programmführer:** `LiveProgramme` und `LiveProgrammeBrief` tragen das freiwillige Kennzeichen
  `recording` (Kennung und Zustand), im Handler aus dem Aufnahmedienst ergänzt und nach 9.3 gefiltert.
  `live` importiert `recording` nicht; `recording` liest den Fernsehdienst über eine eigene Schnittstelle
  (`live/recordchannel.go`: Sender ohne Adresse, Sender «Nur im Heimnetz», Ort der Anfrage).

**Nach dem Review (19. Dezember 2026):** Ein Auftrag, dessen vorhandene Aufnahme das Profil nicht sehen
darf, bekommt genau die Antwort eines neuen Auftrags (dieselben Grenzen in derselben Reihenfolge, dann 202);
eine sichtbare vorhandene bleibt 200. Merkt sich die vorhandene «Nur im Heimnetz», ist der Auftrag ausser
Haus 404. Zählen der 500 und Anlegen sind eine Schreibtransaktion. Der Cursor trägt die öffentliche Kennung
statt der Zeilennummer, und sie entscheidet auch Gleichstände. Die zwei Eindeutigkeiten gelten je Herkunft
(Migration 00111 an Ort und Stelle geändert, `aufnahmen-3b1.sql` neu eingefroren). Ein Beenden, das in das
Herunterfahren fällt, meldet einen Fehler statt Erfolg; `Stop` wartet einen laufenden Beginn ab. Eine
Fortsetzung prüft Fernsehrecht und Sender. Ein Fehler beim Lesen der Kennzeichen kostet nur die
Kennzeichen (geloggt ohne Titel), nicht die Senderliste oder den Programmführer. Die Aufnahme merkt sich
den Programmkanal (`epg_source_id`, `epg_channel_id`). Eine verletzte Eindeutigkeit erkennt der Server am
Fehlercode des Treibers.

**Bekannte Grenzen:**

- `CountStoredRecordings` zählt auch Zeilen ohne Datei: Ein leerer Ordner bleibt gesperrt, bis die Zeilen
  gelöscht sind (Löschen kommt mit 4c).
- Jede Runde liest jede aktive Zeile einzeln neu, und `ListRecordingProblemActivity` sortiert ohne Index.
  Beides zählt erst bei einem grossen Bestand und ist unverändert.
- Ein Beenden, das in das Herunterfahren fällt, antwortet 500; an `stopLiveRecording` ist 500 im Vertrag
  nicht beschrieben (wie an den anderen Operationen).

**Offen für Marco (nicht gebaut):**

- Ein Kinderprofil kann bis zu 500 Aufträge anlegen, die es selbst nicht sieht (O-4). Vorschlag: eine
  Grenze je Profil für offene Aufträge, die das Profil nicht sieht.

**Nicht in diesem Teil:** Serienregeln, Nachziehen nach den Programmdaten, Folgenschlüssel, Löschen von
Profil und Konto (Teil 2); Schreiber und Datei (4b); Löschen, Meldungen, Verlauf und der Versuch nach dem
Löschen einer Aufnahme (4c); Metadaten und damit eine bekannte Freigabe (5a; die Altersregel ist gebaut und mit
gesetzter Spalte getestet); Wiedergabe (5b, 5c); Oberflächen.

**Geprüft (Stufe 1):** `go build ./...`; `go test -count=1` für `./internal/recording/...`,
`./internal/api/...` (Vertrags- und Schema-Tests, `TestRecordingViewers`, `TestRecordingViewerRights`),
`./internal/live/...`, `./internal/sandboxguard/...` und `./internal/store/...`; `task gen` ohne Änderung am
erzeugten Code; `task server:check:fast`; `golangci-lint` ohne Befund für `recording`, `api`, `live`, `model`
und `cmd`.

**Offen:** Staffel 0 (Specials, etwa `S00E05`) bleibt leer, die Folge gilt dann als nicht eindeutig erkannt
und wird aufgenommen. Die Serienkennung ist der Teil von `dd_progid` vor dem Punkt und trägt das Präfix
(`EP`, `SH`, …); die Vereinheitlichung für den Vergleich macht Paket 3b. Der Rückruf kommt auch mit leerer
Liste (Lauf ohne gespeicherte Sendungen); eine gut gelesene Quelle ohne zugeordneten Sender zählt als ersetzt.

### Bau: Paket 3b, Teil 2 (Serienregeln, Nachziehen, Löschen von Profil und Konto)

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt.
Vertrag 1.60.0, nur additiv (die Fassung ist noch nicht veröffentlicht).

- **Rest aus der Nachprüfung (R-3):** Ein Auftrag ausser Haus, dessen vorhandene Aufnahme das Profil wegen
  seiner Altersgrenze nicht sieht, entscheidet die Altersregel vor «Nur im Heimnetz»: Er bekommt die Antwort
  eines neuen Auftrags (202), kein 404, und es entsteht keine zweite Zeile. Das Kennzeichen im Programmführer
  nimmt bei zwei Zeilen derselben Sendung (Kopie im Testbetrieb) die des laufenden Betriebs.
- **Migration 00112 (Abschnitt 12):** Tabelle `recording_rules` (Konto, erstellendes Profil, Herkunft, ein
  Sender mit Kopie des Namens, Programmkanal, Titel, Serienkennung, Gruppenschlüssel, Hinweis «Grenze
  erreicht»), eine Regel je Konto, Herkunft, Sender und Serie. `recordings` wird nicht neu gebaut: höchstens
  eine Zeile je Regel und Sendungsbeginn (Markierung eingeschlossen), ein Trigger leert `rule_id`, wenn die
  Regel geht, ein Index auf den Gruppenschlüssel. Die Sicht `visible_recording_rules` ist die eine Stelle der
  Sichtbarkeit einer Regel (9.3): Ein Profil unter 18 sieht sie nur über eine Aufnahme, die es sehen darf.
  Eingefrorener Stand `testdata/db/aufnahmen-3b2.sql`.
- **Serie und Folge (`internal/recording/series.go`):** Serienkennungen der Form `EP`/`SH` mit nur Ziffern
  zählen nach den Ziffern, alle anderen wie sie sind. Zugehörigkeit nach K32-T-34 (beide Kennungen, sonst der
  Titel in NFKC, klein, Leerraum vereinheitlicht). Folgen vergleichen auf dem stärksten gemeinsamen Schlüssel
  (Folgenkennung, Staffel × Folge, Untertitel, aber nicht gleich dem Titel); ohne gemeinsamen Schlüssel wird
  aufgenommen. Der Gruppenschlüssel (K32-T-55) kommt aus den Programmdaten und wird als Prüfsumme mit 32
  Zeichen gespeichert. Nach aussen (Feld `seriesKey`, Parameter `series`) geht er nur als HMAC-SHA256 über
  Konto und gespeicherten Schlüssel, mit einem Geheimnis aus der Schlüsseldatei des Servers
  (`secrets.Keyring.Derive("recording-series")`): Er verrät keinen Titel, ist in jedem Konto ein anderer und
  übersteht einen Neustart. Ein Schlüssel eines anderen Kontos antwortet wie ein unbekannter (leere Liste).
- **Serienregeln (`internal/recording/rules.go`):** aus einer Sendung des Programmführers, an ihren Sender
  gebunden; angewendet beim Anlegen, nach jedem Laden der Programmdaten (nach dem Nachziehen) und wenn eine
  Aufnahme der Regel anders als «Abgeschlossen» endet. Jede Folge höchstens einmal; als vorhanden zählt nur
  «Abgeschlossen» mit ganzer Sendung und vorhandener Datei, auf jedem Sender. Die Markierung «abgesagt»
  (Absagen einer geplanten Aufnahme einer Regel) sperrt die Ausstrahlung bis zum Ende ihres Fensters und
  erscheint in keiner Liste. Bei 500 geplanten hält die Regel an und zeigt den Hinweis. «Sender fehlt»: Die
  Regel plant nichts. Höchstens 100 Regeln je Konto (422 `rule_limit_reached`). Löschen sagt Geplantes und
  Wartendes ab, Laufendes und Vorhandenes bleibt ohne Regel. Regeln der anderen Herkunft werden nie
  angewendet (`TestSandboxRecordingForeignRuleNeverPlans`), eine Regel des Testbetriebs plant nur in ihren
  ersten 48 Stunden und ruht danach (`TestSandboxRecordingRuleRestsAfter48Hours`).
- **Nachziehen (`internal/recording/follow.go`):** Rückruf `live.OnGuidesLoaded`, auch mit leerer Liste;
  er prüft jedes Mal alle offenen Zeilen und alle Regeln und startet kein Laden. Erst ziehen alle Zeilen
  (geplant, wartend, laufend, Markierungen) nach: gleicher Titel am gleichen Beginn; sonst innerhalb von
  3 Stunden sicher eindeutig (Folgenkennung, Titel mit Folge, Titel allein nur ohne Folgenangabe); sonst
  Hinweis `programmeLost` und die Zeiten bleiben. Eine andere Folge am selben Beginn ist nicht dieselbe
  Sendung (Entscheid M-4), Stufe 2 vergleicht nach dem stärksten gemeinsamen Folgenschlüssel. Geplante
  Zeilen und Markierungen wandern in beide Richtungen, wartende und laufende werden nur länger, höchstens auf
  12 Stunden. Nie eine andere Sendung. Das Nachziehen geht in zwei Schritten: erst das Ziel jeder Zeile, dann
  eine Schreibtransaktion (verschobene Zeilen parken auf einem Beginn, den keine Sendung hat, und nehmen dann
  den neuen), so trifft kein Block, kein Tausch und keine Markierung auf eine noch nicht nachgezogene Zeile.
  Ein Zusammenstoss ist nur dieselbe Sendung nach dem Nachziehen: Die vorhandene bleibt; eine sicher
  wiedergefundene Zeile verdrängt eine unsichere, die nicht begonnen hat (Entscheid M-3, zur Bestätigung
  durch Marco); eine Markierung verdrängt nie eine Aufnahme. Gesucht wird über die heutige
  Zuordnung des Senders (`live.RecordingProgrammes`), die Kopie des Programmkanals nur ohne Zuordnung.
  Danach die Regeln.
- **Löschen von Profil und Konto (9.4):** `auth.WithProfileDeleting` und `WithAccountDeleting` sind Ketten
  (`TestDeletingHooksChain` mit Attrappen); die echten Rückrufe der Wünsche und der Aufnahmen an einem
  `auth.Service` prüft `TestDeletingChainWithWishesAndRecordings`. Ein gelöschtes Profil gibt Wünsche,
  Aufnahmen und Regeln an das Hauptprofil. Beim Löschen eines Kontos enden laufende Aufnahmen vor der
  Transaktion (`EndAccount` im Handler `deleteAccount`), die Zeilen gehen in ihr mit dem Konto; nach dem Commit
  enden der Rückruf und die Endfunktion des Handlers einen Lauf, der dazwischen begann
  (`TestDeleteAccountEndsTheRecordingsFirst`).
- **Vertrag:** `listLiveRecordingRules`, `createLiveRecordingRule` (201, 200, 202, 404, 409, 422) und
  `deleteLiveRecordingRule` (204, 403 `recording_not_yours`, 404, 409 `sandbox`), je `scoped` mit
  `x-clients: [app, tv]`; kein Ändern (O-12). Kennzeichen `seriesRule` an `LiveProgramme` und
  `LiveProgrammeBrief`. `LiveRecording` mit `seriesKey`, `episodes` und `programmeLost`; die Ansicht
  `library` fasst eine Serie zusammen, `series=<Schlüssel>` listet ihre Folgen nach Staffel und Folge. Die
  Verwaltung zählt die Regeln je Konto (`rules`), ohne Titel.

**Für Paket 4c zu ergänzen:** Die Dateien der Aufnahmen eines gelöschten Kontos bleiben heute auf dem
Speicher. 4c muss in `recording.AccountDeleting` (in der Transaktion, vor dem Löschen der Zeilen) die
relativen Pfade der Aufnahmen des Kontos (`store_id`, `rel_path`) auf seine Löschliste setzen und den Ordner
`accounts/<Kontoschlüssel>/` nach dem Commit entfernen. `Job.AirEnd` ist nach einer Verlängerung durch das
Nachziehen veraltet; der Schreiber aus 4b liest das Ende der Sendung darum aus der Zeile.

**Bekannte Grenzen:** Eine erneute Ausstrahlung einer abgesagten Folge wird geplant (die Markierung sperrt
nur ihre Ausstrahlung; `TestFollowRepeatOfACancelledEpisode`). Die Kennzeichen der Regeln lesen die Sendungen
jedes Senders mit Regel einzeln. Haben Aufnahmen derselben Serie teils eine Serienkennung und teils keine,
entstehen in der Bibliothek zwei Gruppen (K32-T-55: der Schlüssel kommt aus der Kennung oder, ohne sie, aus
dem Titel). Eine reine Ziffernkennung eines anderen Schemas gilt als dieselbe Serie wie `EP`/`SH` mit
denselben Ziffern (`normSeriesID`).

**Korrekturrunde nach dem Review:** Nachziehen in zwei Schritten (K-1, M-3), andere Folge am selben Beginn
(W-1, M-4), Regel und Recht in der Schreibtransaktion neu gelesen und Regelkennungen mit `AUTOINCREMENT`
(W-2, 00112 an Ort, `aufnahmen-3b2.sql` neu eingefroren), Gruppenschlüssel nach aussen signiert (W-3), echte
Löschkette (W-4), 404 vor 422 bei `series` (H-1), «Sender fehlt» auch bei abgeschaltetem Sender (H-2), Hinweis
«Grenze erreicht» geht, wenn die Regel nichts plant (H-3), abgelaufene Markierungen nur nach dem Rückruf der
Programmdaten und höchstens einmal je Minute (H-4), stärkster Folgenschlüssel in Stufe 2 (H-5), Regeln merken
sich «Nur im Heimnetz» (H-8), Testlücken (H-9) und der Wächter der Abfragen auf `recording_rules` (H-10).

**Offen für Marco (nicht gebaut):** die Grenze je Profil für offene Aufträge, die das Profil nicht sieht
(N-4, R-1, R-2).

**Nicht in diesem Teil:** Schreiber und Datei (4b); Löschen von Aufnahmen und deren Dateien (4c);
Metadaten (5a); Wiedergabe; Oberflächen.

**Geprüft (Stufe 1):** `go build ./...`; `task gen` ohne Änderung; `go test -count=1` für
`./internal/recording/...`, `./internal/api/...`, `./internal/store/...`, `./internal/live/...`,
`./internal/sandboxguard/...`, `./internal/auth/` und `./internal/wishes/`; `task server:check:fast`;
`golangci-lint` ohne Befund für `recording`, `api`, `auth`, `live`, `store` und `cmd`.

### Bau: Paket 4a (Mitschnitt)

Auf dem Zweig `claude/aufnahmen-4a` (ab `79369be0e`), lokal, **nicht gepusht, nicht in `main`**, nicht auf dev
eingespielt. Paket 4a baut nur den Mitschnitt im Paket `live` (Konzept 32, Abschnitt 5). Es gibt noch keinen
Verbraucher: kein Paket `recording` für Aufnahmen, keine Datei, keinen Planer, keine Oberfläche.

- **Schnittstelle** (`server/internal/live/tap.go`): `OpenTap(ctx, channelID)` öffnet den Mitschnitt eines
  Senders, `Tap.Read` liefert Läufe, `Tap.Close` gibt ihn zurück, `NotifySlots` meldet «Platz verfügbar». Der
  Mitschnitt ist kein Zuschauer: kein Eintrag bei den laufenden Streams, keine Sehzeit, kein Stream eines
  Profils.
- **Öffnen:** Läuft der Empfang des Senders, tritt der Mitschnitt bei, ohne zweite Verbindung und ohne zweiten
  Platz. Sonst startet der Empfang wie für einen Zuschauer, der Platz vor der Verbindung. Empfänge ohne
  Zuschauer weichen in der bestehenden Reihenfolge; Zuschauer und andere Aufnahmen weichen nie, dann gibt es
  `ErrTapNoSlot`. Vorher geprüft wie bei Zuschauern: Sender an, spielbar, Quelle nicht endgültig abgewiesen.
- **Halten:** Ein Empfang mit Mitschnitt weicht niemandem, läuft nicht nach und zählt nicht zu den warmen
  Sendern. Nach dem Mitschnitt gilt die bestehende Regel ab dem Weggang des letzten Zuschauers; ein Empfang,
  den nie ein Zuschauer sah, endet sofort.
- **Lesen:** Läufe ganzer Pakete einer Generation innerhalb eines Ringblocks, mit eigenem Lesezeiger. Beginn
  am ersten abgeschlossenen Startpunkt nach dem Öffnen. Je Lauf: die abgeschlossenen Startpunkte mit Art, die
  Ringzeit, die Tabellen bei Änderung (an ihrer Stelle im Strom) und eine Naht, wenn davor Daten fehlen (neue
  Generation, Überholung, Störung, Limit).
- **Ende mit Grund:** `shutdown`, `source_changed`, `channel_gone`, `final`; `disturbed` und `limit` nur im
  Wettlauf beim Beitritt.
- **Dauerversuch:** Bleibt die Quelle nach der Leiter gestört, endet der Empfang nicht. Er behält seinen Platz
  und versucht alle 30 s einmal, nach zwei Limit-Absagen des Anbieters einmal je `max(30 s, lockMax)`. Warn
  einmal, danach Debug, Info bei der Rückkehr. Ein Zuschauer, der dazukommt, bekommt sofort einen Versuch und
  die ganze Leiter.
- **Schutz der Zuschauer:** Schonfrist 2 s (kein neuer Platz für eine Aufnahme, solange ein Zuschauer des
  Logins startet oder ein Platz vor weniger als 2 s zurückkam), Wartezeit 60 s nach dem Start des Servers für
  begrenzte Logins, Signal 2 s nach seiner Ursache.
- **Übersicht der Verwaltung:** neuer Wert `recording` in `LiveWarmChannel.reason` (Vertrag 1.60.0, additiv,
  `getLiveStatus` ist `admin` ohne `x-clients`), Texte «Aufnahme» und "Recording".
- **Eingriffe in den Bestand** (ohne Mitschnitt ändert sich für Zuschauer nichts): `reception.go` (`attach`,
  `attachFeed`, `idleLocked`, `yieldRank`, `loop`, `gated`), `slots.go` (`configure`, `release`, `setup`),
  `service.go` (`New`, `Start`), `stream.go` (`ServeStream`, `startLocked`), `hls.go` (`browserFor`),
  `status.go` (`Status`), `ring.go` (`setTablesLocked`). Die vorhandenen Tests von `live` sind unverändert,
  bis auf den Wackler `TestUnderway` (siehe Korrekturen).

**Belege** (im Käfig, nacheinander, auf dem Stand `6540fba0c`): `go test -count=1 ./internal/live/...` grün
(`live` 25,2 s, alle Unterpakete `ok`); `go test -count=1 -race ./internal/live/` grün (122,9 s);
`go tool golangci-lint run ./internal/live/...` «0 issues.»; `go build ./...` ohne Ausgabe;
`go test ./internal/sandboxguard/` grün; `task web:check:fast` grün auf `9d17e0b34` (der Web-Teil ist seither
unverändert). Je Korrektur eine Gegenprobe: Ohne die Korrektur wird ihr Test rot.

**Architekturprüfung und Korrekturen.** Urteil: «auf den Bauzweig nach Korrekturen». Behoben in einer Runde:

- **Wackler `TestUnderway`** (Bestand, auch auf `79369be0e` rot bei `-count=300`): Der Test stellte die Zeit
  des Dienstes auf den 15. Januar 2027; lief das erste `prune` der Dienstschleife erst danach, galt ein Eintrag
  als länger als 14 Tage fehlend und `list_version` stieg zwischen Vorschau und Anwenden. Der Test nimmt jetzt
  die echte Zeit. `-count=300` auf zwei Kernen grün (`6c5d9bcde`).
- **K-1, Sperrzeit:** Die Versuche des Dauerversuchs lernen nicht mehr. Eine Limit-Absage verlängert die
  Sperrzeit des Logins nicht, startet sie nicht neu und speichert nichts; die Leiter davor lernt wie ein
  Empfang ohne Mitschnitt (`b6d8630bf`).
- **M-3, Warteschlange:** Ein Versuch des Dauerversuchs beginnt nur, wenn kein Zuschauer des Logins startet
  und an der Warteschlange des Logins niemand steht; sonst entfällt die Runde. Stellt sich während des
  Versuchs jemand an, wird der Versuch abgebrochen, solange seine Verbindung nicht steht (eigener Kontext nur
  für den Aufbau); ein stehender Strom wird nie abgebrochen. Für den Weg ohne Mitschnitt: eine Abfrage beim
  Anstellen, eine am Kontext des Verbindungsversuchs (`b6d8630bf`).
- **M-1, Endgrund:** Trifft ein Stopp den Empfang genau am Dauerversuch, endet er als gestoppt; der Mitschnitt
  bekommt `source_changed` oder `shutdown` statt `disturbed`. Ohne Mitschnitt liefert die Schleife dasselbe wie
  zuvor (`894728a72`).
- **H-1, Signal:** Es kommt jetzt auch, wenn ein Zuschauerstart endet, der einer Aufnahme «kein Platz»
  eingebracht hatte, und einmal nach dem Ende der 60 s Wartezeit; beides nur, solange jemand zuhört
  (`f1016d002`).
- **Niedrig:** Ein Empfang ohne je einen Zuschauer endet nach dem Mitschnitt sofort, auch wenn ihn inzwischen
  ein Nachbar hielt oder er warm gehalten war (`62b94b7f1`). Die Tabellen eines Laufs kommen an ihrer Stelle
  im Strom; der Ring merkt sich dafür, ab welchem Paket seine Tabellen gelten (ein Vergleich je
  Tabellenabschnitt, nichts je Paket; `6540fba0c`).
- **Bleibt so (entschieden):** Nach `source_changed` gilt die Schonfrist auch für den eigenen frei gewordenen
  Platz (bis zu 2 s, das Signal fängt es auf), damit Zuschauer, deren Empfänge dieselbe Änderung beendete,
  zuerst wieder an ihre Plätze kommen.

**Restbefund R-1 der Architekturprüfung (mittel), behoben** (`cc190871f`): Ein Empfang mit Mitschnitt lernte
nach einer gelungenen Halteverbindung wieder Sperrzeit. Brach die Verbindung danach ab, lief die Leiter mit
normalen Versuchen, und zwei Limit-Absagen verlängerten und speicherten die Sperrzeit, bevor der Empfang
wieder in den Dauerversuch ging; ein Anbieter, der abwechselnd annimmt und ablehnt, trieb sie so in drei
Runden auf 30 s. Jetzt ist jeder Versuch eines Empfangs, der einmal im Dauerversuch war und nur noch von
Mitschnitten gehalten wird, ein Versuch des Dauerversuchs, auch auf der Leiter nach einer Rückkehr: Er lernt
nichts, beginnt nur bei leerer Warteschlange, wartet die Sperrzeit seit der letzten geschlossenen Verbindung
ab und bricht seinen Aufbau ab, sobald sich jemand anstellt. Nach einer Limit-Absage eines solchen Versuchs
wartet der nächste die Sperrzeit des Logins ab, mindestens 1 s; kein anderer Aufbau wartet dafür. Kommt ein
Zuschauer dazu, gelten wieder die normalen Versuche. Die erste Leiter eines Empfangs und alles ohne Mitschnitt
bleiben, wie sie waren. Test `TestTapHoldTeachesNothingAfterItRecovered` (drei Runden «annehmen, abbrechen,
zweimal 509»: Sperrzeit und gespeicherter Wert bleiben bei 2 s, ein Zuschauer eines anderen Senders desselben
Logins öffnet direkt nach einer Absage ohne Wartezeit) und `TestAttemptOfAHeldReception`. Gegenprobe: Ohne
die Markierung auf der Leiter lernt der Empfang (zweiter Versuch nach 4 s statt 2 s), ohne die Wartezeit nach
der Absage folgt der zweite Versuch sofort; beide Male wird der Test rot. Belege (im Käfig, nacheinander, auf
`cc190871f`): beide Tests einzeln grün; `go test -count=1 ./internal/live/...` grün (`live` 23,7 s, alle
Unterpakete `ok`); `go test -count=1 -race ./internal/live/` grün (130,4 s);
`go tool golangci-lint run ./internal/live/...` «0 issues.»; `go build ./...` ohne Ausgabe.

**Nachprüfung von R-1, Befunde W-1 und H-1, behoben:** W-1 (wichtig): Hängte sich ein Zuschauer an den
Empfang, während ein Halteversuch auf den Anbieter wartete, und sagte der Anbieter diesen Versuch wegen des
Limits ab, lernte das Login nichts, und der nächste Versuch (jetzt ein normaler, für den Zuschauer) wartete
nicht. Eine zweite Absage gleich danach liess den Empfang wieder in den Dauerversuch gehen, und der Strom des
Zuschauers endete. Jetzt fragt der Halteversuch bei einer Limit-Absage, ob gerade ein Zuschauer zuschaut
(Wandlungen zählen nicht); wenn ja, lernt und speichert das Login die Sperrzeit wie auf dem Weg der Zuschauer,
und der nächste Versuch wartet sie ab. Gewählt ist die nachgeholte Lektion statt einer eigenen Wartezeit nach
`heldRefused`, weil sie den normalen Weg genau nachbildet (gleiche Sperrzeit, gleicher gespeicherter Wert,
gleiche Wartezeit) und nur `openHeld` ändert; eine Wartezeit hätte `setup` je Empfang unterscheiden müssen.
Ein Empfang, den nur Mitschnitte halten, lernt weiterhin nie (K32-T-56); ohne Mitschnitt ändert sich nichts.
H-1 (Hinweis): Die Markierung eines Halteversuchs gilt nur noch, solange der Empfang einen Mitschnitt und keinen
Zuschauer hat, auch wenn `holdOn` sie vor dem Anhängen eines Zuschauers gesetzt hat. Tests
`TestViewerOfAHoldAttemptLearnsAsEver`, `TestAttemptAfterAViewerCameBehindTheHold`,
`TestHeldRefusalDelaysTheHoldOfAnotherReception` (zwei gehaltene Empfänge desselben Logins teilen die Wartezeit
nach einer Absage) und `TestNewReceptionAfterASourceChangeLearns` (ein neuer Empfang nach einer Quellenänderung
lernt auf seiner ersten Leiter wieder). Gegenprobe: Ohne die nachgeholte Lektion folgt nach der Absage sofort ein
zweiter Versuch, ohne die Änderung an der Markierung bleibt der Versuch markiert; beide Tests werden rot. Belege
(im Käfig, nacheinander): `go build ./...` ohne Ausgabe; `go test -count=1 ./internal/live/...` grün (`live`
22,6 s, alle Unterpakete `ok`); `go test -count=1 -race ./internal/live/` grün (132,7 s);
`go tool golangci-lint run ./internal/live/...` «0 issues.».

**Abgebrochener Aufbau eines Halteversuchs** (gelesen, ohne Änderung): Ein Zuschauer, der sich anstellt,
wartet auf die Rückkehr des abgebrochenen Halteversuchs. Alle Öffner achten den Abbruch sofort, eine längere
Wartezeit ergibt sich nicht. HTTP-TS und Xtream (`/live/…/<id>.ts` über `source.Detecting.Open` und
`source.HTTP.Open`): Die Anfrage trägt den Kontext, `net/http` kehrt beim Abbruch sofort aus Verbindungsaufbau,
TLS und dem Warten auf die Antwort zurück und bricht das Lesen der ersten Bytes ab (`sniffTimeout` 10 s greift
dann nicht). HLS (`source.HLS.Open`): die Abrufe der Wiedergabelisten mit demselben Kontext, die Segmente erst
nach `Open`. Multicast über den Begleiter: Das Login hat kein Limit, ein Halteversuch steht also in keiner
Warteschlange; der Aufruf des Begleiters bricht über `DialContext` und eine Frist in der Vergangenheit ab.

**Nicht gebaut:** alles ausserhalb des Mitschnitts (Paket `recording`, Datei, Planer, Oberflächen); die
Übersetzung von `recording` in die 20 weiteren Sprachen (`de` und `en` stehen, `task web:check:fast` meldet je
Sprache «1 missing» als Warnung).

**Bekannte Grenzen:**

- **Rest einer alten Generation:** Bei einer neuen Generation leert der Ring sich. Was der Mitschnitt von der
  alten noch nicht gelesen hatte, geht verloren; er setzt am ersten Startpunkt der neuen fort, mit Naht.
- **`tapLag` = 64 Pakete:** Der Mitschnitt lässt die neuesten 64 Pakete ungelesen, weil ein Startpunkt erst
  einige Pakete nach seinem ersten Paket markiert wird. Ein später entschiedener Startpunkt wird nicht
  genannt. Der Wert ist eine Annahme, nicht gemessen.
- **Schonfrist grob je Login:** Sie gilt für das ganze Login samt geteilten Plätzen. Auch ein frisch gehaltener
  Nachbar weicht erst nach 2 s; ist das erste Opfer zu jung, gibt es «kein Platz», das nächste wird nicht
  versucht.
- **Das Signal ist ein Hinweis, keine Zusage:** `OpenTap` kann danach wieder `ErrTapNoSlot` liefern, und es
  gibt unnötige Hinweise (etwa nach einer Verdrängung). Der Verbraucher meldet sich vor dem ersten `OpenTap`
  an und braucht trotzdem einen eigenen Wiederholtakt.
- **Dauerversuch hinter Zuschauern:** Solange Zuschauer des Logins starten oder Verbindungen aufbauen,
  entfallen Runden; die Aufnahme bleibt dann länger gestört.
- **Leiter nach einer Rückkehr:** Ihre Versuche prüfen nur die Warteschlange, nicht ob gerade ein Zuschauer
  des Logins startet (das prüft nur der Versuch nach einer Runde). Ein Versuch kann darum beginnen, kurz bevor
  sich ein startender Zuschauer anstellt, und bricht dann seinen Aufbau ab. Ein abgebrochener oder wegen der
  Warteschlange ausgelassener Versuch zählt als gescheiterter Versuch der Leiter.
- **Tabellen:** Der Ring hält nur seine neuesten. Von mehreren Änderungen innerhalb dessen, was der Mitschnitt
  noch nicht gelesen hat, kommt nur die letzte; ein erster Lauf, der vor einer Änderung liegt, trägt schon die
  Tabellen danach.
- **Zuschauer an einem haltenden Empfang:** Er bekommt nach 10 s «kein Signal», wie heute an einer Quelle ohne
  Signal.

### Bau: Paket 4b (Schreiber und Start des Planers)

Auf dem Zweig `claude/aufnahmen` (ab `cbf908462`), lokal, **nicht gepusht, nicht in `main`**, nicht auf dev
eingespielt. Paket 4b baut den Schreiber, die Engine des Planers (Konzept 32, Abschnitte 5.4, 5.5, 6.3 bis
6.5, 8.3), und startet den Planer im Server. Commit `8e0c0ec99`.

- **Zwei Goroutinen je Aufnahme** (`server/internal/recording/writer.go`): Der Leser am Mitschnitt kopiert
  jeden Lauf in einen Puffer fester Grösse (16 MiB, wächst nie) und wartet nie auf die Platte. Passt ein Lauf
  nicht, geht er verloren; weiter geht es am nächsten Startpunkt mit Naht (K32-T-09). Der Schreiber schreibt
  auf die Platte. Eine Panik endet nur ihre Aufnahme (`write_error`). Hängt die Platte, endet der Lauf trotzdem
  zur Zeit: `Stop` gibt den Mitschnitt sofort zurück, `Done` folgt spätestens 5 s danach (K32-T-10).
- **Datei** (`server/internal/recording/store/file.go`): `aufnahme.ts`, der unveränderte MPEG-TS-Strom, vor
  jedem Startpunkt die Tabellen (K32-T-14), am endgültigen Ort angelegt (kein Umbenennen), Datei 0600, Ordner
  0700, nur echte Ordner und Dateien (`O_NOFOLLOW`, kein FIFO). `Sync` alle 5 s und am Ende, nur aus der
  Schreib-Goroutine. Die Datei entsteht erst mit den ersten Daten: Ein Lauf ohne Daten, ein Stopp davor und
  eine gescheiterte Zulassung hinterlassen keinen Ordner.
- **Index** `index`: Kopf mit Kennung und Fassung 1, Einträge zu 32 Byte (Versatz, Ankunft, Aufnahmezeit,
  Lücke, Art, Naht, neue Tabellen, Prüfsumme). Prüfungen beim Lesen: Länge, Prüfsumme je Eintrag, wachsende
  Versätze, nie fallende Zeiten.
- **Fortsetzung nach einem Neustart** (6.5, K32-T-25): Der Index wird von hinten gegen die Datei geprüft
  (Versatz in der Datei, Byte `0x47`), ungültige Einträge und alle danach werden abgeschnitten. Von der Datei
  wird nur ein unvollständiges Paket abgeschnitten. Danach ein neuer Abschnitt mit Naht; nie überschreiben,
  nie eine zweite Datei.
- **Nähte und fehlende Zeit** (K32-T-16, K32-T-20): Vor- und Nachlauf zählen nicht. Eine Sofortaufnahme
  zählt ab ihrem ersten Startpunkt. Das Kennzeichen «ganze Sendung» wird gesetzt. Die Zusammenfassung in der
  Zeile (`UpdateRecordingProgress`) höchstens alle 10 s. Das Ende der Sendung liest der Schreiber aus der Zeile,
  eine Verlängerung durch das Nachziehen gilt also sofort.
- **Ende des Empfangs** (5.4): `shutdown` lässt den Zustand «Läuft»; `source_changed` öffnet nach der
  Schonfrist neu (beim Hinweis «Platz verfügbar»); `disturbed` und `limit` nach 30 s; `final` wird
  `source_refused`, `channel_gone` bleibt `channel_gone`. Kein Versuch nach dem Fenster, der Platz wird immer
  frei. Ohne Platz versucht der Lauf es beim Hinweis oder alle 10 s; der Schreiber lehrt den Mitschnitt keine
  Sperrzeit (K32-T-56).
- **Platte und Ordner** (8.3): `disk_full` (auch bei weniger als 2 GiB frei, geprüft alle 10 s),
  `write_error`, `storage_unavailable` (Ordner nicht mehr «ok»).
- **Mehrere Konten auf einem Sender:** ein Empfang, je Aufnahme ein eigener Mitschnitt und Puffer.
- **Schreiben nur über `recstore.Account`:** neue Stelle `(*Account).OpenRecording` in
  `server/internal/sandboxguard/sites.txt` als `marked` mit `TestSandboxRecordingWriterKeepsOutOfProduction`.
- **Planer:** `Stop` eines Profils wartet höchstens 15 s auf den Lauf und gibt dann einen Fehler zurück, damit
  `s.begin` frei wird (die Absage wird gespeichert, sobald der Lauf endet); `Stop` des Dienstes wartet höchstens
  15 s. `main.go`: Start nach dem Fernsehdienst, Stopp davor; beim Herunterfahren ein Haken, der erst die
  Aufnahmen, dann den Fernsehdienst stoppt.

**Tests** (`writer_test.go`, `writer_ends_test.go`, `store/file_test.go`): Ende zu Ende mit Vergleich Paket für
Paket gegen den gesendeten Strom; drei Konten auf einem Sender; Störung über 10 s, bis 10 s, nur im Vor- und im
Nachlauf; Quelle liefert nie; `final`, `channel_gone`, `source_changed`, `limit`; hängende Platte; überlaufender
Puffer; volle Platte, Schreibfehler, Reserve erreicht; Ordner verschwindet; Panik; Neustart sauber, Index vor
der Datei, kaputter Index; doppelter Start; Stopp durch ein Profil (jede Zelle der rechten Spalte von
K32-T-21); Zulassung scheitert nach dem Öffnen; Sofortaufnahme ab dem ersten Startpunkt; verlängertes Ende;
Ordnersperre während der Aufnahme; Frist für `Stop`; Testbetrieb. Erweitert: `TestRecordingQueriesCarryTheRules`
(die neue Abfrage `UpdateRecordingProgress` als Abfrage ohne Profil).

**Belege** (im Käfig, nacheinander, auf `8e0c0ec99`): `go build ./...` ohne Ausgabe; `task gen` ohne Änderung;
`go test -count=1` für `./internal/recording/...`, `./internal/live/...`, `./internal/api/...`,
`./internal/sandboxguard/...`, `./internal/store/...`, `./cmd/...` grün; `go test -count=1 -race
./internal/recording/...` grün (165,1 s); `task server:check:fast` grün; `go tool golangci-lint run` für
`recording`, `cmd/slouchcat` und `sandboxguard` «0 issues.».

**Tests gegen den echten Fernsehdienst:** Die meisten Tests des Schreibers laufen gegen nachgebaute Mitschnitte
(`writer_env_test.go`, Bilder aus `livetest.Stream`). Der Nachbau ist seit der Korrekturrunde dem Mitschnitt
angeglichen (Blockzeit, ungelesenes neuestes Bild, Tabellen nur bei Änderung, Nähte `disturbed`, `limit` und
`overrun`). Dazu kommen seit dem Nachtrag zu W-5 Tests Ende zu Ende gegen den echten `live.Service`
(`server/internal/live/recording_e2e_test.go`, siehe unten). Von aussen und ohne Änderung an `live` ist der Weg
über `livetest.Upstream` (TCP) verschlossen: Eine Quelle auf Loopback ist nie freigebbar (K31-S-08), und eine
TCP-Verbindung blockiert unter `testing/synctest` nicht dauerhaft, die gesteuerte Zeit stünde still. Die neuen
Tests nehmen darum den Weg der Mitschnitt-Tests aus 4a, Quellen als Pipes.

**Korrekturrunde nach dem Architektur-Review** (ein kritischer, fünf wichtige Befunde, acht Hinweise):

- **K-1:** Eine fortgesetzte Aufnahme ohne nutzbaren Ordner (Freigabe nach einem Neustart noch nicht
  eingehängt) bleibt «Läuft»: `resume` prüft den Speicher vor dem Mitschnitt, `Writer.Begin` prüft Ordner
  und Reserve vor `OpenTap`. Es wird keine Verbindung geöffnet; sobald der Ordner da ist, geht es mit Naht
  weiter (`153457559`).
- **W-1:** Bei einer Sofortaufnahme ist nur der Weg vom ersten Öffnen des Mitschnitts bis zum ersten
  Startpunkt entschuldigt (im Index als Lücke des ersten Eintrags). Die Wartezeit davor zählt als fehlend,
  Grund `late_start`.
- **W-2, W-3, W-4, H-2, H-3, H-6, H-7** (`8c5d8326b`):
  - `Done` kommt auf jedem Weg. Die Platte wird nach der Frist nicht mehr gelesen, Ersatz ist die
    Zusammenfassung der Zeile, und jeder Datenbankaufruf am Ende hat 2 s.
  - Ein aufgegebener Lauf schreibt nichts mehr, er schliesst nur noch.
  - Ein gescheiterter Schreiber öffnet keinen Mitschnitt mehr.
  - Die Aufnahmezeit nach einem Neustart liegt hinter den Daten nach dem letzten Startpunkt (geschätzt,
    mindestens 1 ms).
  - Das Log nennt nur die Fehlerklasse und den Typ eines Panikwerts, nie einen Pfad oder Schlüssel.
  - Die Zusammenfassung läuft in einer eigenen Goroutine, der Schreiber wartet nie auf die Datenbank.
  - Paniken am Ende, beim Lesen der Platte und beim Hinweis «Platz verfügbar» werden aufgefangen.
- **H-4:** `Stop` des Planers dauert insgesamt höchstens 6 s, weniger als die 10 s des Servers, auch hinter
  dem Stopp eines Profils, der auf seinen Lauf wartet. Die Mitschnitte gehen zuerst zurück, der Fernsehdienst
  stoppt danach (`e69dfdae3`).
- **H-8:** Neue Dateien einer Aufnahme entstehen mit `O_EXCL`. Was zwischen Prüfung und Öffnen an ihrem Namen
  auftaucht, wird abgewiesen (`fdf981901`).
- **H-5:** Kommentare berichtigt. `Settle` legt im Testbetrieb im Ordner von produktiv nichts an; der Test ist
  erweitert.
- **W-5:** Der Nachbau ist angeglichen, und es gibt neue Fälle: Ringüberlauf mit Lücke aus der Stromzeit,
  Tabellenwechsel mitten im Lauf, gehaltene Störung mit ihrer Naht, Fortsetzen nach 60 s ohne Platz, Fortsetzen
  ohne Ordner, Sofortaufnahme mit Wartezeit, Stopp durch ein Profil und Herunterfahren bei hängendem echtem
  Schreiber (`ee5f89b5b`). Die Grenzen in `TestWriterDisturbance` lassen ein Bild mehr zu: Wie in `live` geht
  der ungelesene Rest der alten Generation verloren.
- **W-5, Nachtrag: ganz behoben** (`ae2d7f3ad`). Tests Ende zu Ende im externen Testpaket `live_test`
  (`server/internal/live/recording_e2e_test.go`): echter `live.Service`, echter Schreiber über
  `recording.LiveTaps`, echter Planer, Aufnahmeordner in `t.TempDir()`, gesteuerte Zeit. Die Testumgebung von
  `live` (Quellen als Pipes mit `livetest.Stream`) leiht `server/internal/live/export_test.go` aus; die Datei
  wird nur mit den Tests übersetzt, der Produktionscode von `live` bleibt unverändert, und das Server-Binary
  bekommt keine neue Funktion. Fälle:
  - Einzelaufnahme: «Abgeschlossen», die Datei ist Paket für Paket der gesendete Strom ab dem ersten
    Startpunkt, der Index ist gültig.
  - Drei Konten auf demselben Sender: eine Verbindung zum Anbieter, drei Dateien.
  - Quellenwechsel mitten in der Aufnahme: neue Verbindung nach der Schonfrist, eine Naht, Ende am Fensterende,
    «Abgeschlossen» (2,6 s fehlen, unter der Toleranz).
  - Zugang mit einem Platz: Die laufende Aufnahme behält ihren Platz, ein Zuschauer eines anderen Senders bekommt
    «Empfangsplätze belegt», ein Zuschauer desselben Senders schaut ohne zweite Verbindung mit (K32-T-53). Hält
    ein Zuschauer den Platz, wartet die Aufnahme («kein Platz») und beginnt, sobald er weg und die Schonfrist um
    ist; die Wartezeit fehlt (`late_start`).
  - Abweichung vom Auftrag: Dort sollte der Zuschauer einer Aufnahme, die den einzigen Platz hält, den Platz
    bekommen (mit Verweis auf K32-T-56). Das widerspricht K32-T-53 («Eine laufende Aufnahme behält ihren
    Platz») und `TestTapKeepsItsSlotAgainstAViewer`. K32-T-56 betrifft nur die Runden des Dauerversuchs. Gebaut
    ist darum das Verhalten nach K32-T-53.
- **Reste der Nachprüfung** (`1af1b7284`):
  - `s.begin` ist ein Semaphor (Kanal mit Kapazität 1). `Stop` wartet darauf mit `select` und Frist, ohne
    Abfragen und ohne Goroutine über die Frist hinaus.
  - `finish` schliesst `reportQuit` auf jedem Weg, auch nach einer Panik.
  - Im Formatkommentar des Index steht jetzt: Die Lücke bedeutet fehlende Zeit nur zusammen mit «Naht». Leser
    dulden am Dateiende ein angefangenes Paket und Daten ohne Eintrag.
  - Der Rückfall auf die Zeile zählt einen gültigen Ordner der Zeile als Daten und endet dann «Unvollständig»,
    nicht «Fehlgeschlagen». Die fehlende Zeit kommt aus den Zahlen der Zeile, nie aus `updated_at`.
- **Belege des Nachtrags** (im Käfig, nacheinander, auf `1af1b7284`):
  - `go build ./...` ohne Ausgabe.
  - `go vet ./internal/live/ ./internal/recording/...` ohne Befund.
  - `go test -count=1 ./internal/live/...` grün.
  - `go test -count=1 -race ./internal/live/` grün (181,1 s).
  - `go test -count=1 ./internal/recording/...` grün.
  - `go test -count=1 -race ./internal/recording/...` grün (215,3 s).
  - `go tool golangci-lint run ./internal/live/... ./internal/recording/...`: «0 issues.».
  - `task server:check:fast` grün.
  - Die neuen Tests Ende zu Ende mit `-count=10` grün (187,6 s).
- **Belege der Korrekturrunde** (im Käfig, nacheinander, auf `28959e1ae`):
  - `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
  - `go test -count=1` für `./internal/recording/...`, `./internal/live/...`, `./internal/api/...`,
    `./internal/sandboxguard/...` und `./cmd/...` grün.
  - `go test -count=1 -race ./internal/recording/...` grün (208,6 s).
  - `task server:check:fast` grün.
  - `go tool golangci-lint run` für `recording`, `cmd/slouchcat` und `sandboxguard`: «0 issues.».
  - Gegenprobe je Befund: Ohne die Korrektur wird ihr Test rot.

**Bekannte Grenzen:**

- Nach einem Absturz zählt, was nach dem letzten Startpunkt auf der Platte stand, als fehlend: Die Lücke läuft
  ab der Ankunft des letzten Eintrags. Nach einem beschädigten Index bleiben die Daten hinter dem letzten guten
  Eintrag ohne Eintrag in der Datei.
- Eine hängende Platte hält die Schreib-Goroutine und die offenen Dateien, bis der Schreibaufruf zurückkehrt;
  der Platz beim Anbieter ist trotzdem frei.
- Die Reserve wird alle 10 s geprüft; bis dahin kann die Aufnahme darüber hinaus schreiben.
- Die Lücke an einer Naht ist um einige 100 ms zu gross: Die Stromzeit eines Laufs ist die seines Ringblocks,
  nicht die seines Datenendes, und die Ankunft hinkt um den Leseabstand nach.
- Ein kaputter Eintrag mitten im Index schneidet bei der Fortsetzung auch alle gültigen Einträge danach ab.
- Die Aufnahmezeit hinter dem letzten Startpunkt vor einem Neustart ist geschätzt, aus Bytes je Zeit der
  Einträge davor.
- Nach einem aufgegebenen Lauf (hängende Platte) landet höchstens der Schreibaufruf noch, der gerade lief.
- An einer Naht trägt der erste Eintrag danach dieselbe Aufnahmezeit wie der letzte davor. Die Daten hinter dem
  letzten Startpunkt vor der Naht, bis zu einer Bildgruppe, haben im Index keine Dauer. Das zeigt der Test mit
  Quellenwechsel.
- **L-1 behoben** (`250732eb6`): Der Ring in `live` verlor bei niedriger Rate seinen Lesestand.
  - Ursache: Unter 72 Paketen je Sekunde (rund 108 kbit/s) überspannt ein Ringblock mehr als `ringSpan` (8 s).
    Die Kürzung nach der Spanne liess dann nur einen Block übrig, sobald der nächste begann.
  - Wirkung vorher: Der Mitschnitt (`tapLag`) fiel bei jedem Block aus dem Ring, mit einer Naht `overrun`. Ein
    Zuschauer, der einige Pakete zurücklag, endete mit `errOverrun`; das bestand schon in 1.59.x.
  - Jetzt kürzt der Ring nach der Spanne nur, solange er mehr als zwei Blöcke hält; die Grenze in Bytes geht
    weiter vor.
  - Der Eingang einer Wandlung beginnt höchstens `ringSpan` hinter dem neuesten Paket. Sonst begänne er bei
    niedriger Rate im längeren Ring weiter zurück.
  - Das ist eine Änderung am Ring aus Konzept 31. Sie wirkt nur unter 128 Paketen je Sekunde und kostet je
    Empfang höchstens einen Block (96 KiB) mehr.
  - Tests: `TestRingKeepsTwoBlocksAtALowRate`, `TestRingFeedStartAtALowRate`,
    `TestViewerLowRateBehindKeepsItsPlace`, `TestTapLowRateWithoutOverrun`. Mit der alten Kürzung sind
    `TestRingKeepsTwoBlocksAtALowRate`, `TestTapLowRateWithoutOverrun` (sechs Nähte `overrun`) und
    `TestViewerLowRateBehindKeepsItsPlace` rot, ohne die Begrenzung `TestRingFeedStartAtALowRate`.
  - Die Tests Ende zu Ende senden weiter rund 95 Pakete je Sekunde. Probeweise mit rund 18 Paketen je Sekunde
    waren sie nach der Korrektur ebenfalls grün; sie sind dafür nicht umgebaut.
  - Belege (im Käfig, nacheinander, auf `250732eb6`): `go build ./...` ohne Ausgabe; `go test -count=1` für
    `./internal/live/...` und `./internal/recording/...` grün; `go test -count=1 -race ./internal/live/` grün
    (182,3 s); `go tool golangci-lint run ./internal/live/...` «0 issues.»; `task server:check:fast` grün.
- Sender ohne Bild (reiner Ton) sind weder schaubar noch aufnehmbar: Startpunkte gelten nur Bildern. Das ist der
  Umfang von Konzept 31.
- Nicht gebaut (spätere Pakete): Löschen, Abgleich, Verlauf und Meldungen (4c), Metadaten (5a), Wiedergabe
  (5b, 5c), Oberflächen.

**Offen für Marco (nicht gebaut):** eine Obergrenze für den entschuldigten Weg bis zum ersten Startpunkt einer
Sofortaufnahme. Nach dem Wortlaut von K32-T-20 ist er heute unbegrenzt, auch wenn die Quelle tot ist.
Ebenso offen: ob Sender ohne Bild (reiner Ton) schaubar und aufnehmbar werden sollen. Das ginge über den
Umfang von Konzept 31 hinaus.

### Bau: Paket 4c (Löschen, Abgleich, Verlauf, Meldungen)

Auf dem Zweig `claude/aufnahmen` (ab `433f20ae8`), lokal, **nicht gepusht, nicht in `main`**, nicht auf dev
eingespielt. Paket 4c baut das Löschen von Aufnahmen, den Abgleich mit dem Ordner, den Verlauf und die
Meldungen (Konzept 32, Abschnitte 6.6, 6.7, 9.2, 9.4, 15, 16). Commits `081e42c2e`, `fb69dfe00`, `c1b443d52`,
`92cb6eb3e`, `b6f64c2cf` `1a392f1be` (Frist von `Stop`).

- **Migration 00113** (`server/migrations/00113_recording_deletions_history.sql`):
  - Löschliste `recording_deletions`: Kennung des Speichers, ganzer Pfad relativ zum Aufnahmeordner, Herkunft.
  - Verlauf `recording_history`: ohne Titel und ohne Profil. Eine Zeile mit Ausgang bleibt, wenn die Aufnahme
    geht, und verliert nur den Verweis. Eine Zeile ohne Ausgang geht mit (Trigger).
  - Posteingang und Zustellungen sind neu gebaut für `recording_failed` und `recording_incomplete`, mit
    Verweis auf die Aufnahme. Jede bestehende Zeile ist kopiert (`TestMigration00113…`).
- **Löschen in zwei Schritten** (K32-T-18, `server/internal/recording/delete.go`, `store/remove.go`):
  - Schritt 1, eine Transaktion: Die Aufnahme ist «wird gelöscht» und sofort unsichtbar, ihr Platz steht auf
    der Löschliste, der Verlauf bekommt «gelöscht am».
  - Schritt 2: `recstore.Sweeper` löscht genau `aufnahme.ts`, `index` und den leeren Ordner. Vor jedem
    Löschen liest er die Marke neu: Kennung aus `recording.store` und laufender Betrieb. Er löscht nie
    rekursiv und folgt nie einem Symlink (`paths.RemoveFileIn`, `paths.RemoveEmptyDirIn`). Eine Marke wird nie
    geändert oder gelöscht. Erst danach gehen die Zeile und der Eintrag.
  - Fremde Dateien im Ordner der Aufnahme bleiben liegen, der Ordner auch.
  - Einträge der anderen Herkunft und eines anderen Speichers bleiben unberührt.
  - Die Liste wird abgearbeitet: nach jedem Löschen, wenn der Ordner wieder «ok» wird, täglich. `Stop` wartet
    auf einen laufenden Durchgang, danach beginnt keiner mehr.
  - Neue Stellen in `sandboxguard/sites.txt`: `(Sweeper).RemoveRecording` und `removeDir` als `marked` mit
    `TestSandboxRecordingSweeperKeepsOutOfProduction`, die zwei Helfer in `paths`.
- **Rechte** (9.2): Löschen dürfen das anlegende Profil und das Hauptprofil. Ein anderes Profil des Kontos
  bekommt 403 `recording_not_yours`, nach allen Prüfungen der Sichtbarkeit. Was das Profil nicht sieht,
  bekommt 404. Eine geplante, wartende oder laufende Aufnahme bekommt 409 `recording_active`; sie wird zuerst
  abgesagt oder beendet. Eine Aufnahme des anderen Betriebs bekommt 409 `sandbox`.
- **Konto gelöscht** (9.4): In der Transaktion von `auth` kommen die Plätze seiner Aufnahmen und sein Ordner
  auf die Löschliste. Der Ordner des Kontos geht erst, wenn keine seiner Aufnahmen mehr auf der Liste steht.
- **Abgleich** (K32-T-19, `maintain.go`):
  - setzt und löscht «Datei fehlt» und führt die Grösse nach;
  - zählt unbekannte Einträge (ein fremder Ordner zählt einmal) und löscht nie etwas;
  - tut nichts bei «nur lesen» und nichts an Zeilen der anderen Herkunft.
- **Täglicher Job** `recording.maintain`, 2 Minuten nach dem Start, dann alle 24 h:
  - Löschliste, Prüfung des Ordners, Abgleich;
  - Verlauf älter als 400 Tage;
  - abgelaufene Merker «abgesagt» (Rest 4 der Nachprüfung von Paket 3b Teil 2).
  - Texte in der Jobliste der Verwaltung (de, en).
- **Verlauf** (K32-T-51): eine Zeile beim Beginn oder beim Scheitern, der Ausgang am Ende. Keine Zeile ohne
  Aufnahmetätigkeit. Die gespielte Zeit legt das Feld an; gefüllt wird es mit 5b.
- **Meldungen** (Abschnitt 15, K32-S-08, `server/internal/notify/recordings.go`):
  - «Fehlgeschlagen» und «Unvollständig» gehen in den Posteingang des anlegenden Profils, wenn es die
    Aufnahme sehen darf, sonst des Hauptprofils. Dazu kommen die Kanäle des Kontos, die das Ereignis gewählt
    haben.
  - Kein Titel im Text, je Aufnahme und Art einmal.
  - Der Posteingang zeigt den Eintrag nur, solange `visible_recordings` die Aufnahme zeigt.
  - Probleme des Ordners (`storage_unavailable`, `disk_full`, `write_error`) gehen als `errors` an die
    Administratoren, je Ursache höchstens einmal in der Stunde.
  - Keine Meldung für Aufnahmen der anderen Herkunft.
- **Wartende Aufnahme:** Ein Löschen weckt den Planer. Eine Aufnahme, die auf Platz im Kontingent wartet,
  beginnt.
- **Vertrag 1.60.0** (`92cb6eb3e`):
  - `deleteLiveRecording` (`scoped`, `x-clients: [app, tv]`), `LiveRecording.fileMissing`;
  - `unknownFiles` und `unknownBytes` in den Einstellungen;
  - die Arten `recording_failed` und `recording_incomplete` mit `recordingId` und die gleichnamigen Werte von
    `EventType`.
  - Die Beschreibung von `recording_active` passt jetzt auf beide Fälle.
- **Eingefrorener Stand** `testdata/db/aufnahmen-4c.sql` mit `frozenAufnahmen4cCoversTheStage`.

**Tests:**
- `recording`: `delete_test.go`, `history_test.go`, `store/remove_test.go`, `paths/removein_linux_test.go`.
  Abgedeckt sind:
  - genaues Löschen, fremde Datei bleibt, Symlink, Ordner fehlt oder ist nicht «ok»;
  - falsches Gegenüber: Ordner mit der Marke von produktiv, nichts gelöscht, Marke Byte für Byte gleich;
  - Rechte, Konto gelöscht, keine automatische Löschung;
  - Abgleich und «nur lesen», `CountStoredRecordings` mit einer Zeile ohne Datei (6.7);
  - Verlauf und Aufbewahrung, Meldungsweg.
- `notify`: `recordings_test.go`.
- `api`: `TestRecordingDeleteViewers` und der Eintrag in `TestContractCoversEveryOperation`.
- Ergänzt, nichts geändert:
  - `TestRecordingQueriesCarryTheRules` mit neun Abfragen ohne Profil;
  - `newRecordingEnv` stoppt den Aufnahmedienst beim Aufräumen.

**Belege** (im Käfig, nacheinander, auf `b6f64c2cf`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `./internal/recording/...`, `./internal/api/...`, `./internal/store/...`,
  `./internal/sandboxguard/...`, `./internal/auth/`, `./internal/wishes/`, `./internal/notify/...`,
  `./internal/paths/`, `./internal/model/` und `./cmd/...` grün.
- `go test -count=1 -race ./internal/recording/...` grün (223,2 s).
- `task server:check:fast` grün.
- `NODE_OPTIONS=--max-old-space-size=4096 task web:check:fast` grün, dazu Vitest für `src/locales`,
  `jobsFormat` und `notifications` (143 Tests).
- `go tool golangci-lint run` für `recording`, `api`, `model`, `notify`, `store`, `paths` und `cmd/slouchcat`:
  «0 issues.».
- Nachtrag: `Stop` wartet auf die Löschliste in derselben Frist wie auf den Planer (höchstens 6 s insgesamt,
  H-4). Danach `go test -count=1` und `-race` für `./internal/recording/...` und golangci-lint erneut grün.

**Bekannte Grenzen:**

- **Ereignisse wählen:** Die Ereignisse `recording_failed` und `recording_incomplete` sind ab Werk bei keinem
  Kanal gewählt. Bestehende Konten bekommen sie nicht nachträglich. In der Web-App sind sie noch nicht
  wählbar, nur über den Vertrag; das Kästchen kommt mit der Oberfläche. Die Texte der zwei Ereignisse sind
  schon da (de, en), weil die Typen der Web-App sie verlangen.
- **Anzeige der Meldungen:**
  - Der Posteingang der Web-App zeigt einen Eintrag einer Aufnahme ohne Text.
  - Die Apps zeigen ihn über ihren Rückfall als «Wunsch fehlgeschlagen».
  - Der Link der Meldung führt auf `/tv`, weil es die Seite der Aufnahmen noch nicht gibt.
- **Datei ohne Kennung:** `paths.RemoveFileIn` prüft keine Dateikennung, weil der Server für Aufnahmedateien
  keine speichert. Geschützt wird über die Marke, den genauen Pfad und das Verbot von Symlinks.
- **Wann die Liste wieder läuft:** Dass der Ordner wieder «ok» ist, merkt der Dienst nur bei einer Prüfung
  des Speichers: Planer, Einstellungen, Abgleich. Dazwischen wartet die Löschliste bis zum täglichen Job.
- **Stop:** `Stop` wartet auf einen Durchgang der Löschliste nur innerhalb seiner Frist von 6 s. Was liegen
  bleibt, folgt beim nächsten Start.
- **Nicht gebaut** (spätere Pakete): Metadaten (5a), Wiedergabe und gespielte Zeit (5b, 5c), Statistik (8),
  Oberflächen.

**Korrekturrunde nach Review und Sicherheitsprüfung** (Auftrag
`.omc/handoffs/k32/brief-paket4c-korrektur.md`, Teil A S-1 bis S-6, Teil B W-1 bis W-5 und H-1 bis H-10).
Commits auf `claude/aufnahmen` nach `d7da394e9`:

- `a641a22fb` **S-1:** `paths.RemoveFileIn` und `RemoveEmptyDirIn` löschen mit `unlinkat` und fester Art
  (`AT_REMOVEDIR` nur für den Ordner). Ein Eintrag, der zwischen Prüfung und Löschen gegen die andere Art
  getauscht wird, bleibt (`TestRemoveInKeepsAnEntrySwappedForTheOtherKind`). Der Wächter in
  `sandboxguard` erkennt jetzt auch Dateiaufrufe aus `syscall` und `golang.org/x/sys/unix`; neue Zeile
  `unlinkIn` als Helfer in `sites.txt`.
- `d9a0461c2` **S-3:** Fehler des Sweepers nennen nur noch die Klasse (Sentinel oder errno), nie einen
  Schlüssel oder Pfad (`TestSweeperErrorsNameNoKey`).
- `0204281af` **W-1, W-2:** eine Frist für `Stop`; ein zweiter Aufruf wartet nur deren Rest. `Stop` bricht
  den Durchgang der Löschliste ab, danach beginnt keiner mehr (`TestStopEndsThePassOfTheDeleteList`,
  `TestStopHasOneDeadlineForTheDeleteList`). Geändert, nicht nur ergänzt:
  `TestDeleteRecordingAfterStopLeavesTheListForTheNextStart` arbeitet die Liste nach `Stop` mit einem neuen
  Dienst ab (dem nächsten Start), weil der gestoppte Dienst nichts mehr löscht.
- `62a462046` **S-4, W-3, H-5, H-6, H-8:** Der Abgleich schreibt eine Zeile nur, wenn sie sich seit dem
  Lesen nicht geändert hat und der Wert sich ändert. Ordner, die während der Bestandsaufnahme bekannt
  werden, zählen nicht als unbekannt. Ein unlesbarer Ordner zählt als unbekannt, der Abgleich läuft weiter;
  die Grösse rechnet er nur für unbekannte Ordner. Fehlt der Ordner, endet der tägliche Job nicht mit Fehler
  (`compare_race_test.go`, `TestMaintainWithoutTheFolderIsNoFailure`).
- `240c5d0be` **W-4:** Endzustand und Verlaufszeile in einer Transaktion; der tägliche Job repariert
  Zeilen ohne Ausgang (`TestHistoryAndEndStateInOneTransaction`, `TestMaintainRepairsTheHistory`).
- `16a333822` **W-5** (Entscheid des Koordinators): Aufnahmen «wird gelöscht» zählen nicht mehr für die
  Sperre von 6.7. Beim Wechsel auf einen neuen Speicher gehen ihre Zeilen im selben Schreiben; ihre Einträge
  bleiben beim alten Speicher und werden erst abgearbeitet, wenn er wieder eingestellt ist
  (`TestFolderChangeAfterTheOldFolderWentAway`). Geändert, nicht nur ergänzt:
  `TestDeleteRecordingWaitsForTheFolder` erwartete nach dem Löschen `CountStoredRecordings == 1` (alte
  Sperre); die eine Prüfung erwartet jetzt 0.
- `aebe76d25` **S-2:** Das Löschen eines Kontos mit Ordnerschlüssel setzt seinen Ordner auch ohne
  Aufnahmen auf die Löschliste (`TestAccountDeletionRemovesAnEmptyAccountFolder`,
  `TestAccountDeletionWithoutAFolderKey`).
- `abf565526` **H-1:** Beim Löschen kommt 409 `recording_active` vor 409 `sandbox` (Fall «fremd und laufend»
  in `TestDeleteRecordingRefusesActiveAndForeign` ergänzt).
- `1b63e65a0` **H-2, H-7:** Einträge zu Aufnahmen im Posteingang folgen dem Ort wie `getLiveRecording`
  (auch «Nur im Heimnetz», gemerkt oder heute): von ausserhalb weder gelistet noch gezählt noch als gelesen
  markierbar. Ohne bekannten Ort gilt das Strengere (`TestRecordingEntryFollowsThePlace`,
  `TestPlaceAsTheRecordingsDecideIt`). Ohne Profil geht die Meldung je Aufnahme und Art nur einmal hinaus
  (`TestRecordingProblemWithoutAProfileOnce`).
- `83098ba6b` **H-4:** Wartende Aufnahmen melden ein Speicherproblem nur beim Wechsel der Ursache oder
  höchstens einmal je Stunde je Ursache (`TestWaitForStorageTellsOncePerCause`).
- `1cd59b395` **S-5, H-10:** Tests über die Betriebe hinweg (`TestSandboxSweepLeavesAnEntryOfProduction`,
  `TestProductionSweepLeavesAFolderOfTheSandbox`, Marke Byte für Byte gleich) und nach einem Absturz
  zwischen Dateien und Zeile (`TestSweepAfterACrashBetweenFilesAndRow`).
- `cc8f9cbf6` **H-3:** Index auf `recording_history.channel_id` in 00113 selbst; `aufnahmen-4c.sql` neu
  eingefroren.

**Belege der Korrekturrunde** (im Käfig, nacheinander, auf `cc8f9cbf6`, Lint-Korrektur `5bfc0b4a2`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `./internal/recording/...`, `./internal/api/...`, `./internal/store/...`,
  `./internal/sandboxguard/...`, `./internal/paths/...`, `./internal/notify/...`, `./internal/auth/` und
  `./cmd/...`: 15 Pakete «ok» (`recording` 80,6 s, `store` 179,0 s, `api` 55,6 s).
- `go test -count=1 -race ./internal/recording/...` grün (228,4 s).
- `task server:check:fast` grün.
- `go tool golangci-lint run` für `recording`, `api`, `model`, `notify`, `store`, `paths`, `sandboxguard`
  und `cmd/slouchcat`: ein Befund (`usestdlibvars` im neuen Test), behoben in `5bfc0b4a2`, danach
  «0 issues.».
- Gegenproben: ohne `unlinkIn` in `sites.txt` schlägt der Wächter an; mit der alten Frist dauern zwei
  `Stop` 12 s; `aufnahmen-4c.sql` ist gleich dem `Dump` des daraus geladenen Stands.

**Bekannte Grenzen (Nachtrag):**

- **Einhängepunkt unter dem Ordner einer Aufnahme:** `os.Root` hält an einem Einhängepunkt nicht an.
  Liegt unter `accounts/<Schlüssel>/<Aufnahme>` ein eingehängtes Dateisystem, löscht der Sweeper dort
  höchstens die zwei bekannten Dateinamen; der Ordner selbst bleibt mit `EBUSY` stehen, der Eintrag auch.
- **Bestandsaufnahme ohne Obergrenze:** Der Abgleich liest jeden Eintrag unter `accounts/`; eine
  Obergrenze der Einträge gibt es nicht.
- **Ort im Posteingang:** `GetRecordingNoticeProfile` wählt das Profil beim Ende der Aufnahme, ohne
  Anfrage und damit ohne Ort. Der Ort wird bei jedem Lesen des Posteingangs geprüft, nicht beim Ablegen.

**Offen für Marco (nicht gebaut):**

- **Neue Arten in den Apps:** Die Apps zeigen die Einträge `recording_failed` und `recording_incomplete`
  über ihren Rückfall als «Wunsch fehlgeschlagen», bis eine App-Version die neuen Arten kennt.

**Reste aus der Nachprüfung** (Auftrag `.omc/handoffs/k32/brief-paket4c-reste.md`, auf `89f8202a6`):

- `5c6c600e9` **Rest 4:** Der Wächter zählt auch `Open`, `Openat`, `Openat2`, `Creat`, `Fallocate`, die
  `Utime`- und `Utimes`-Aufrufe und die `xattr`-Aufrufe von `syscall` und `unix` als Dateistellen; nur
  strenger (`TestSandboxFinderReportsSysFileCalls`).
- `785da94b5` **Rest 2, 3, 6, 8:**
  - Der Eintrag des Kontoordners trägt je Speicher eine Herkunft, unabhängig von der Reihenfolge einer
    Map: die laufende, wenn die Plätze sie tragen, sonst deren; der eingestellte Speicher nur, wenn kein
    Platz ihn nennt (`TestAccountFolderEntryHasADeterministicOrigin`).
  - Ein zwischen Prüfung und `unlinkat` vertauschter Eintrag (`EISDIR`, `ENOTDIR`) bleibt als
    unbekannt liegen, der Eintrag der Löschliste ist erledigt (`TestSweeperKeepsAnEntrySwappedForTheOtherKind`).
  - Die Reparatur des Verlaufs nimmt nur Aufnahmen der laufenden Herkunft
    (`TestMaintainRepairsOnlyTheHistoryOfTheRunningMode`).
  - Die Durchsicht hält vor jedem Kontoordner am Kontext an (`TestSurveyFolderStopsWithItsContext`).
- `554997ea2` **Rest 1, 5, 7:**
  - Ein Ort, der sich nicht bestimmen lässt (`RecordingPlace.Unknown`), zeigt im Posteingang keinen
    Eintrag zu Aufnahmen, weder gelistet noch gezählt noch als gelesen markierbar
    (`TestRecordingEntryWithAnUnknownPlace`).
  - Scheitert die Bestimmung des Orts, antwortet der Posteingang trotzdem, ohne diese Einträge, und
    warnt ohne Kennungen (`TestInboxWithAPlaceThatFails`).
  - Die Meldung ohne Profil hält die öffentliche Kennung der Aufnahme zurück, nicht die Zeilennummer
    (`TestRecordingProblemWithoutAProfileAfterARowIDCameBack`).
- **Rest 1, jetzt ganz** (`7d10c4248`, Entscheid des Koordinators): Ein Kontext ganz ohne Ort gilt als
  «unbekannt»; ein Aufrufer, der den Ort vergisst, verrät nichts. Einträge anderer Arten bleiben
  (`TestRecordingEntryWithAnUnknownPlace`, Fall «Kontext ganz ohne Ort»). Über die API kommt kein Aufruf
  ohne Ort an. Freigegeben angepasst, Erwartungen unverändert: In `notify/recordings_test.go` geben die
  Hilfe `recordingInbox` (genutzt von `TestRecordingProblemInboxAndChannels` und
  `TestRecordingEntryFollowsTheVisibility`) und der Aufruf von `MarkRead` in
  `TestRecordingEntryFollowsTheVisibility` ausdrücklich den Ort «zu Hause» mit. Die übrigen Aufrufer in
  Tests (`notify_test.go`, `wishes_test.go`) lesen nur Einträge ohne Aufnahme und bleiben unverändert.
  Belege auf `7d10c4248`: `go build ./...` grün; `go test -count=1` für `notify`, `api`, `model` und
  `recording` (je mit Unterpaketen) grün; golangci-lint für `notify`, `model` und `api` «0 issues.»;
  `task server:check:fast` im zweiten Lauf grün. Der erste Lauf scheiterte an
  `live/TestConversionStartsBeforeTheRingTrims` («the fetch of the conversion ended»), während andere
  Testläufe auf der Maschine liefen; das Paket `live` ist hier nicht berührt, der Test allein mit
  `-count=5` grün.

Belege (im Käfig, nacheinander, auf `554997ea2`): `go build ./...` grün; `task gen` ohne Änderung;
`go test -count=1` für `recording`, `notify`, `api`, `sandboxguard`, `model` und `store` (je mit
Unterpaketen) grün; `go test -count=1 -race ./internal/recording/...` grün (231,4 s);
`go tool golangci-lint run` für die berührten Pakete «0 issues.»; `task server:check:fast` grün.

### Bau: Paket 5a (Metadaten, Bilder, Altersfreigabe, Korrektur)

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt.
Paket 5a gleicht Aufnahmen mit den Metadatendiensten ab, holt ihre Bilder, setzt ihre Altersfreigabe und
erlaubt die Korrektur von Hand (Konzept 32, Abschnitte 9.3 und 10, K32-T-41 bis K32-T-44). Commits
`629026684` (Rest L-1: zwei Kommentare in `live/ring.go`), `93e62556f` (Dienst), `36c2f4c68` (Vertrag).

- **Migration 00114** (`server/migrations/00114_recording_meta.sql`):
  - `recording_meta` je Aufnahme: Art der Zuordnung (`none`, `auto`, `manual`, `manual_none`), Film oder
    Serie, Kennungen (TMDB, TVDB, IMDb), Originaltitel, Jahr, Texte je Sprache, Genres, Besetzung, Freigaben
    je Land, Staffel, Folge, Folgentexte, letzter Versuch.
  - `recording_images`: Poster, Hintergrund und Folgenbild als TMDB-Pfad.
  - Die Altersfreigabe bleibt in `recordings.age_rating`. Damit trägt die Sicht `visible_recordings` sie an
    jede Stelle: Listen, Einzelheiten, Gruppen, Zählungen, Kennzeichen im Programmführer, Meldungen, Bild.
- **`metadata` liefert, schreibt nichts** (`server/internal/metadata/recording_titles.go`):
  - `SearchRecordingTitles` sucht in der ersten Textsprache des Servers, `RecordingTitle` liest Film oder
    Serie in allen Textsprachen, `RecordingSeason` die Folgen einer Staffel, `RecordingAge` rechnet Freigaben
    nach ADR 0034 um. Antworten bleiben 10 Minuten im Speicher.
  - Keine Zeile in `items`, `external_titles` oder einer anderen Tabelle der Bibliothek. Nur TMDB, über den
    vorhandenen Schlüssel, Begrenzer und Schutz; IMDb-Kennungen nur aus TMDB.
  - `OpenRecordingImage` holt ein Bild beim ersten Abruf über den geschützten Bildabruf und skaliert es wie
    bei den Wunschtiteln nach `<cache>/recordings/<Hash des Pfads>/`. Gleiche Bilder liegen einmal.
    `PruneRecordingImages` entfernt Ordner, die keine Aufnahme mehr nennt (täglicher Job
    `recording.maintain`).
  - `OnRatingCountryChanged`: Nach einem neuen Freigabeland rechnet `recording` die Freigaben aus den
    gespeicherten Freigaben neu, ohne Anfrage.
  - Neue Stellen in `sandboxguard/sites.txt`: `OpenRecordingImage` und `PruneRecordingImages` als `inside`,
    `fetchRecordingImage` als Helfer. Abrufe sind GET.
- **Job `recording.match`** (`server/internal/recording/match.go`), allgemeiner Pool, Priorität 3:
  - eingereiht beim Bestellen einer Sendung und nach jeder Serienregel, die plant, am Ende einer Aufnahme und
    täglich (5 Minuten nach dem Start, dann alle 24 h);
  - fällig ist eine Aufnahme ohne Treffer: nie versucht, seit ihrem Ende nicht versucht, oder vor einem Tag
    versucht und höchstens sieben Tage nach ihrem Ende;
  - nie: Aufnahmen ohne Sendung (Sofortaufnahme mit Dauer), «wird gelöscht», Merker «abgesagt», Aufnahmen der
    anderen Herkunft;
  - eine Anfrage je Suchschlüssel (Art, gefalteter Titel) und je Titel und Staffel pro Lauf, mit Pause
    zwischen zwei Anfragen; ohne Schlüssel oder mit abgewiesenem Schlüssel fragt der Rest des Laufs nichts;
  - ein Fehlschlag oder kein Treffer ändert keinen Zustand und schreibt nichts in den Verlauf;
  - Planer, Schreiber und Nachziehen rufen ihn nie (`TestMatchNeverInThePlanner`).
- **Eindeutigkeit** (K32-T-42):
  - Serie, wenn die Sendung Staffel und Folge, einen Folgentitel, eine Kategorie mit «Serie» oder eine
    Serienregel hat; sonst Film.
  - Eindeutig ist genau ein Kandidat mit gleichem Titel oder Originaltitel (gefaltet wie 7.7), bei Filmen
    mit bekanntem Jahr dazu Jahr ±1.
  - Folge über Staffel und Nummer, sonst über genau einen gleichen Folgentitel in allen Staffeln. Ohne
    eindeutige Folge bleibt die Serie zugeordnet.
  - `manual` und `manual_none` überschreibt kein Lauf; `auto` ersetzt nur ein anderer eindeutiger Treffer.
- **Speichern** (10.3): eine Transaktion je Aufnahme, Bilder ersetzt, Altersfreigabe gesetzt (ohne
  Freigabe: unbekannt). Ein Treffer als Serie gibt einer Aufnahme ohne Gruppe die Gruppe aus ihren
  Programmdaten (K32-T-55). Staffel und Folge eines Treffers gehen als Folgenschlüssel in den Vergleich der
  Serienregeln ein (7.7).
- **Signal für 5b:** `OnAgeRatingChanged(fn)` hört jede Aufnahme, deren Freigabe sich durch Abgleich,
  Korrektur oder neues Freigabeland geändert hat, nach dem Speichern. In `main.go` noch nicht verdrahtet;
  das macht 5b mit der Wiedergabe.
- **Korrektur** (`server/internal/recording/correct.go`, K32-T-44):
  - Prüfreihe 9.6: Recht und Ort, Sichtbarkeit (404), Recht zu ändern (403 `recording_not_yours`).
  - Suche 2 bis 100 Zeichen, Jahr und Art freiwillig; 30 Suchen je Minute je Konto.
  - Ein Profil mit Altersgrenze sieht nur Treffer mit bekannter Freigabe innerhalb der Grenze und kann keinen
    anderen setzen; die Antwort ist dieselbe wie für einen unbekannten Titel (422 `tmdbId`).
  - Setzen gilt nur für diese eine Aufnahme; Entfernen setzt `manual_none`, die Freigabe ist wieder
    unbekannt. Aufnahmen der anderen Herkunft: 409 `sandbox`.
- **Bildroute** `getLiveRecordingImage`: Sichtbarkeit wie `getLiveRecording`, eine Cookie-Anfrage einer
  fremden Seite bekommt 404 (K32-S-21), nur die Arten, die die Aufnahme hat; Grössen wie bei den
  Wunschtiteln, WebP nach `Accept`.
- **Vertrag 1.60.0** (`36c2f4c68`): `searchLiveRecordingMatch`, `setLiveRecordingMatch`,
  `clearLiveRecordingMatch`, `getLiveRecordingImage` (alle `scoped`, `x-clients: [app, tv]`) und das
  freiwillige Feld `LiveRecording.metadata`.
- **Texte:** Jobname, Beschreibung und Auslöser von `recording.match` in `de` und `en` (keine ss-Wörter).
- **Eingefrorener Stand** `testdata/db/aufnahmen-5a.sql` mit `frozenAufnahmen5aCoversTheStage`.

**Tests:**
- `metadata`: `recording_titles_test.go` gegen den falschen TMDB-Server: Suche einmal je Schlüssel, Film,
  Serie, Staffel, unbekannte Titel, ohne Schlüssel keine Anfrage, Bilder (Skalierung, ein Abruf je Pfad,
  keine fremde Adresse, Aufräumen), Haken des Freigabelandes, keine Zeile in den Tabellen der Bibliothek.
- `recording`: `match_test.go` mit einem falschen `metadata`: Eindeutigkeit (Film mit und ohne Jahr, Jahr
  ±1 und weit weg, zwei Kandidaten, keiner, Originaltitel, Folge über Nummer und über Titel, Titel doppelt,
  Kategorie, ohne Sendung, «wird gelöscht», andere Herkunft), Zustand und Verlauf unverändert, Bibliothek
  unverändert, eine Anfrage je Suchschlüssel, Zeitplan bis sieben Tage, Ausfall des Dienstes, Hand bleibt,
  Einreihen, Altersregel überall samt Bild, Meldung und neuem Freigabeland, Korrektur nach Rechten, Grenze
  und Begrenzer, Bildroute, Folgenschlüssel in der Serienregel (mit Gegenprobe).
- `api`: `TestRecordingMatchViewers` und die Einträge in `TestContractCoversEveryOperation`.
- Ergänzt, nichts geändert:
  - `TestRecordingQueriesCarryTheRules`: vier Abfragen ohne Profil (`ListDueRecordingMatches`,
    `SetRecordingAgeRating`, `SetRecordingSeriesKey`, `GetRecordingMatchKey`);
  - `checkContract` (`TestContractOpenAPI`): Bildpfade unter `/live/recordings/{recordingId}/` sind erlaubt,
    wie die der Wunschtitel;
  - `newRecordingEnv` gibt dem Dienst einen falschen `metadata`.

**Belege** (im Käfig, nacheinander, auf `36c2f4c68`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `./internal/recording/...`, `./internal/metadata/...`, `./internal/api/...`,
  `./internal/store/...`, `./internal/sandboxguard/...`, `./internal/notify/...`, `./internal/jobs/...` und
  `./cmd/...`: 15 Pakete «ok» (`recording` 83,2 s, `metadata` 21,9 s, `api` 56,0 s, `store` 175,7 s).
- `go test -count=1 -race ./internal/recording/...` grün (231,4 s).
- `task server:check:fast` grün.
- `go tool golangci-lint run` für `recording`, `metadata`, `api`, `model`, `jobs`, `store`, `sandboxguard`
  und `cmd/slouchcat`: «0 issues.».
- `NODE_OPTIONS=--max-old-space-size=4096 task web:check:fast` grün; die drei neuen Texte fehlen in den 20
  übrigen Sprachen (nur `de` und `en` verlangt).

**Bekannte Grenzen:**

- **Nur TMDB:** TVDB und fanart.tv werden für Aufnahmen nicht gefragt; die TVDB-Kennung einer Serie stammt
  aus TMDB. Bilder kommen nur von TMDB.
- **Sprache der Suche:** Die automatische Suche fragt in der ersten Textsprache des Servers. Eine Sendung in
  einer anderen Sprache findet nur über ihren Originaltitel einen Treffer.
- **Ein automatischer Treffer wird nicht neu versucht:** Fällig sind nur Aufnahmen ohne Treffer. Die Regel
  «auto nur durch einen anderen eindeutigen» greift, wenn ein Lauf einen Treffer speichert; einen
  falschen automatischen Treffer korrigiert die Hand.
- **Gruppe in der Bibliothek:** Titel, Bild und Freigabe eines Gruppeneintrags stammen von der jüngsten
  sichtbaren Folge, auch wenn erst eine ältere einen Treffer hat (K32-T-55). Eine eigene Abfrage dafür hätte
  die Zahl der Zuschauerabfragen im Wächter erhöht.
- **Folgenschlüssel nur in Serienregeln:** Staffel und Folge eines Treffers zählen beim Planen der Regeln,
  nicht beim Nachziehen einer verschobenen Sendung (7.4), das weiter nur die Programmdaten vergleicht.
- **Serie erkannt aus Programmdaten:** Ohne Staffel, Folge, Folgentitel, Serienkategorie oder Regel gilt eine
  Sendung als Film; eine Serie ohne diese Angaben findet keinen Treffer.
- **Speicher im Arbeitsspeicher:** Suche, Titel und Staffeln bleiben 10 Minuten im Speicher, ein Neustart
  leert ihn. Die Bilder der Aufnahmen zählen nicht zur Obergrenze des Bildspeichers der Wunschtitel.
- **Bildroute ohne Begrenzer:** Wie das Senderlogo hat sie keinen eigenen Begrenzer; geholt wird nur ein
  Pfad, den die Aufnahme nennt.
- **Neues Freigabeland:** Das Neurechnen läuft im Speichern der Einstellungen, in Seiten zu 500 Aufnahmen.
- **Nicht gebaut** (spätere Pakete): Wiedergabe und gespielte Zeit (5b, 5c), Statistik (8), Oberflächen (6,
  7).

**Offen für Marco:**

- **Signal für 5b:** `OnAgeRatingChanged` ist da, hört aber noch nichts; laufende Wiedergaben gibt es erst
  mit 5b.
- **TVDB und fanart.tv:** ob Aufnahmen später auch dort nach Bildern fragen sollen (Konzept 10.4 nennt «den
  vorhandenen Bildabruf»; gebaut ist der von TMDB).

**Korrekturrunde nach dem Review** (Auftrag `.omc/handoffs/k32/brief-paket5a-korrektur.md`, W-1 bis W-4,
H-1 bis H-13). Commits auf `claude/aufnahmen` nach `903d0371c`: `3d1b8874f` (metadata), `2207de2ae` (live),
`3c75fd0a0` (recording), `cf87a6db2` (api).

- **W-1 Altersfreigabe nach neuem Freigabeland:** `storeMeta` rechnet die Freigabe beim Speichern aus den
  Freigaben je Land mit `RecordingAge`, unter der Sperre `ageMu`. `RatingCountryChanged` hält dieselbe Sperre
  für den ganzen Lauf. Nichts kommt mehr aus dem `MinAge` eines gemerkten Titels. Suche und Setzen der
  Korrektur filtern ebenso über `RecordingAge`. `metadata.RecordingTitle` merkt sich einen Titel je
  Freigabeland. Tests: `TestMatchAgeFollowsTheCountry`, `TestMatchCountryChangesDuringARun`,
  `TestRecordingTitleAgePerCountry`.
- **W-2 Neurechnen wiederholt:** Der tägliche Job `recording.maintain` rechnet alle Freigaben neu (ohne
  Anfrage), also auch der erste nach einem Start (2 Minuten danach). Ein halb gescheiterter Lauf wird so
  vervollständigt. Test: `TestMatchAgesCompletedByTheUpkeep`.
- **W-3 Gelöschte Zeile:** `storeMeta` prüft in der Transaktion, dass die Zeile da ist und nicht «wird
  gelöscht» trägt; sonst schreibt es nichts. `Match` zählt Fehler je Aufnahme und läuft weiter, `SetMatch`
  und `ClearMatch` antworten 404. Test: `TestMatchGoesOnAfterAGoneRecording` (gelöscht und «wird gelöscht»).
- **W-4 DVR-009:** `TestRecordingMatchStaysOutOfTheLibrary`. Eine Aufnahme mit der TMDB-Kennung eines Films
  der Bibliothek ändert keine Antwort von Startseite, Zeile, Bibliotheken, Titelliste, Titel und Suche. Die
  Zeilen von `items` und `media_files` bleiben gleich. Der alte Test in `recording` bleibt stehen.
- **H-1, Entscheid des Koordinators:** Ein unvollständiger automatischer Treffer ist wieder fällig. Das ist
  eine Serie ohne Staffel und Folge oder ein Treffer ohne Altersfreigabe. Fällig wird er am Ende und täglich
  bis sieben Tage danach. Ersetzt wird er nur durch einen eindeutigen. Vollständige automatische Treffer,
  `manual` und `manual_none` nie. Test: `TestMatchRetriesAnIncompleteAutoMatch`.
- **H-2:** bleibt (nur TMDB), siehe «Offen für Marco».
- **H-3, Entscheid des Koordinators:** Staffel und Folge, die eine Aufnahme nur aus dem Treffer hat, machen
  eine Sendung nur dann zur selben Folge, wenn die Untertitel der Programmdaten nicht abweichen
  (`sameRuleEpisode`). Kommentar an `findAgain`: Beim Nachziehen zählt der Schlüssel aus dem Treffer nicht.
  Test: `TestMatchEpisodeKeyYieldsToSubtitles` (Untertitel «B» wird geplant, «A» und ohne nicht).
- **H-4:** Der Begrenzer der Wunschsuche zählt je Profil, nicht je Konto. Ihn zu teilen hiesse, `wishes` in
  `recording` zu reichen. Darum bleibt der eigene Begrenzer (30 je Minute je Konto). Suche und Setzen
  zählen jetzt beide dagegen.
- **H-5:** Ein Treffer als Film oder das Entfernen nimmt die Gruppe wieder weg, wenn die Aufnahme sonst
  nicht serienartig ist: kein Folgenschlüssel, keine Serienregel. Neue Abfrage `ClearRecordingSeriesKey`.
  Test: `TestMatchGroupFollowsTheMatch`.
- **H-6:** Der Gruppeneintrag der Bibliothek zeigt Titel, Texte und Bilder der jüngsten für das Profil
  sichtbaren Folge mit Treffer, ohne deren Folgenangaben. Ohne Treffer zeigt er die Programmdaten. Die
  Abfrage `CountVisibleGroupEpisodes` liefert diese Folge mit, eine neue Zuschauerabfrage gibt es nicht.
  Die Bildroute des Eintrags greift auf ihre Bilder zurück. Test: `TestMatchGroupEntryAndAgeRule`.
- **H-7:** `live.CrossSite` gibt es einmal; `recording` nutzt es, `live` unverändert.
- **H-8:** Die automatische Suche liest bis zu drei Ergebnisseiten (`SearchRecordingMatches`). Hat TMDB
  mehr, ist kein Kandidat eindeutig. Tests: `TestRecordingSearchPages`, `TestMatchNeedsAllPages`.
- **H-9:** nur Doku, siehe «Bekannte Grenzen».
- **H-10:** Die Altersregel für Gruppeneintrag, Zählung und `SeriesRecordings` (Grenze 12 und 6) prüft
  `TestMatchGroupEntryAndAgeRule`.
- **H-12:** Die Bildroute antwortet mit `Cache-Control: private, no-cache` und `ETag`. Der Browser fragt so
  bei jeder Verwendung, die Sichtbarkeit wird jedes Mal geprüft. Test: `TestRecordingImageAsksEveryTime`
  (304 mit Validator, nach dem Entfernen 404 trotz `If-None-Match`).
- **H-13:**
  - Befund: `mapError` schreibt für `ErrTMDBUnreachable` einen festen Text. Der `*url.Error` (Adresse mit
    `query=`) konnte aber in Fehlertexten von Jobs und in Logs landen.
  - Die Redaction maskiert `query` nicht. Der TMDB-Schlüssel geht im Kopf, nicht in der Adresse.
  - Jetzt behält `send` nur den inneren Fehler.
  - Test: `TestRecordingSearchErrorNamesNoTerm` (weder Suchbegriff noch Schlüssel im Fehler oder im Log).
- Gegenproben: Je W-1, W-2, W-3, H-3, H-5, H-6, H-8, H-13 und der Merkmalsspeicher je Land wurde die
  Korrektur kurz zurückgenommen; der zugehörige Test war dann rot.
- Ergänzt, nichts geändert:
  - `TestRecordingQueriesCarryTheRules`: `ClearRecordingSeriesKey` als Abfrage ohne Profil;
  - der falsche TMDB-Server in `metadata_test.go`: Suchen mit mehreren Seiten;
  - die Fakes von `metadata` in `match_test.go` (Haken `partial`, `onTitle`, `ageHook`, Methode
    `SearchRecordingMatches`) und `recording_match_test.go`. Dort rechnet `RecordingAge` jetzt aus dem
    Zertifikat, wie der Dienst; das feste `nil` ist weg.
- Migration 00114 unverändert, `aufnahmen-5a.sql` nicht neu eingefroren.

**Belege der Korrekturrunde** (im Käfig, nacheinander, auf `cf87a6db2`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `./internal/recording/...`, `./internal/metadata/...`, `./internal/api/...`,
  `./internal/store/...`, `./internal/sandboxguard/...`, `./internal/live/...` und `./cmd/...`: 22 Pakete
  «ok» (`recording` 87,8 s, `metadata` 20,8 s, `api` 57,7 s, `store` 176,5 s, `live` 42,7 s).
- `go test -count=1 -race ./internal/recording/...` grün (232,3 s).
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- `go tool golangci-lint run` für `recording`, `metadata`, `api` und `live`: «0 issues.».
- Jeder der vier Commits baut für sich (`go build ./...` und `go vet` der berührten Pakete auf dem Stand
  jedes Commits).

**Bekannte Grenzen (Nachtrag):**

- Ersetzt «Ein automatischer Treffer wird nicht neu versucht» und «Gruppe in der Bibliothek» oben: beide
  sind behoben (H-1, H-6).
- **H-9 Folge über den Untertitel:** liest bis zu 40 Staffeln je Textsprache, je Lauf einmal je Staffel.
- **Gruppeneintrag:** Die Bildroute greift nur auf die Folge mit Treffer zurück, wenn der Eintrag selbst kein
  Bild dieser Art hat. Die Freigabe im Eintrag ist die jener Folge.
- **Neurechnen:** läuft jetzt auch täglich über alle Treffer, ohne Anfrage, in Seiten zu 500.
- **Begrenzer:** eigener, je Konto, nicht der der Wunschsuche (H-4).

**Offen für Marco (Nachtrag):** die zwei Entscheide des Koordinators, H-1 (unvollständige automatische
Treffer bis sieben Tage neu versuchen) und H-3 (Folgenschlüssel aus dem Treffer weicht abweichenden
Untertiteln). Weiter offen: «Nur TMDB» (H-2).

**Reste aus der Nachprüfung** (Brief `brief-paket5a-reste.md`, Urteil «bereit»; ein Commit
`fix(recording): close the remainders of the review of package 5a`):

1. **Bildroute wie die Liste:** `RecordingImage` greift nur auf das Bild der Gruppe zurück, wenn die Aufnahme
   noch gar keinen Treffer hat (`none` oder keine Zeile), und nur für Poster und Hintergrund. Nie für das
   Folgenbild, nie bei eigenem Treffer `auto` oder `manual` und nie bei `manual_none` (von Hand entfernt). Die
   Liste (`countEpisodes`) nimmt dieselbe Regel: Ein Eintrag mit `manual_none` zeigt seine Programmdaten.
   Test `TestMatchImageFallsBackLikeTheList`.
2. **Eine Abfrage für alle Gruppeneinträge:** `countEpisodes` liest die Metadaten der Folgen mit Treffer
   gemeinsam (`ListRecordingMetaOf`, `ListRecordingImageKindsOf`) statt je Eintrag `GetRecording`. Die
   Kennungen kommen nur aus der Spalte `matched` von `CountVisibleGroupEpisodes`; der Wächter
   `TestRecordingQueriesCarryTheRules` nennt das Muster (Kommentar ergänzt). Test
   `TestMatchGroupEntriesOfAPage` (drei Gruppen auf einer Seite).
3. **Keine fremde Freigabe im Gruppeneintrag:** `groupMeta` gibt die Freigabe der anderen Folge nicht mehr
   aus; der Eintrag hat ohne eigenen Treffer keine. Test `TestMatchGroupEntriesOfAPage`. Damit gilt der
   Punkt «Gruppeneintrag» im Nachtrag oben nicht mehr.
4. **Lauf blättert weiter:** `Match` schliesst die in diesem Lauf schon versuchten Zeilen in
   `ListDueRecordingMatches` aus (`skip`, JSON-Liste) und endet erst bei einer leeren Seite, nach 20 Seiten
   oder bei `ctx.Err()`. Eine ganze Seite nicht speicherbarer Zeilen beendet den Lauf nicht mehr. Test
   `TestMatchPagesPastUnstorableRows`.
5. **DVR-009 geschärft:** `TestRecordingMatchStaysOutOfTheLibrary` prüft zusätzlich eine abgeschlossene
   Aufnahme mit Treffer (Startseite, Bibliotheken, Titel, Suche und Zeilen von `items` und `media_files`
   unverändert).

**Bekannte Grenzen (Reste):**

- **Häufige kurze Titel:** Die Suche liest höchstens drei Ergebnisseiten. Hat ein Titel mehr, ist die Suche
  unvollständig und es gibt nie einen automatischen Treffer. Die Aufnahme bleibt für Profile mit
  Altersgrenze unsichtbar, bis jemand von Hand zuordnet.
- **Staffel und Folge ohne Untertitel:** Eine Sendung ohne Untertitel, deren Staffel und Folge nur mit denen
  aus dem Treffer einer vorhandenen Folge übereinstimmen, überspringt die Serienregel als schon aufgenommen.
  Zählen Sender und Dienst die Folgen verschieden, fehlt so eine Folge (H-3 schützt nur bei zwei
  verschiedenen Untertiteln).
- **`recomputeAges`** hält `ageMu` über alle Aufnahmen; ein Treffer, der in dieser Zeit gespeichert wird,
  wartet so lange.
- **Liste und Bildroute:** Die Bildroute fragt die Gruppe je Bild einzeln (`CountVisibleGroupEpisodes` mit
  einem Schlüssel), die Liste für die ganze Seite gemeinsam.

### Bau: Paket 5b (Wiedergabe in der Form Original, Fortschritt, gespielte Zeit)

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt.
Paket 5b spielt Aufnahmen in der Form Original ab, merkt sich den Fortschritt je Profil und zählt die
gespielte Zeit (Konzept 32, Abschnitt 11, K32-T-46 bis K32-T-50, K32-S-07, K32-S-21, K32-S-22). Commits
`80ffe5486` (Verteiler), `272f7bab5` (Ströme in drei Richtungen), `44001d983` (Migration), `694a1105e`
(Probe über die Pipe), `a64e49926` (Sitzungsdienst, Playlist, Segmente, gespielte Zeit, Tageslimit,
Meldepflicht), `252e8b620` (Fortschritt an den Antworten), `128f033ed` (Vertrag, Handler, Verdrahtung).

- **Verteiler «Sitzungen beenden»** (`server/internal/api/session_ends.go`, `api.SessionEnds`): eine Stelle
  statt der einzelnen Aufrufe von Bibliothek, Radio und Fernsehen. Umgehängt:
  - `auth_handlers.go` Abmelden (`Login`);
  - `profile_handlers.go` Profilwechsel (`Login`), Fernsehrecht des Profils aus (`TVProfile`), Profil löschen
    (`Profile` in der Löschung, danach `DeletedProfile`);
  - `my_devices_handlers.go` Gerät abmelden (`Login`);
  - `account_access_handlers.go` Fernsehrecht des Kontos aus (`TVAccount`), Konto löschen (`Account`);
  - `cmd/slouchcat/main.go`: `Revoked` für die Sitzungen, die `auth` und `admin` ausserhalb der Handler
    widerrufen.
  - Der erste Commit ist ein reiner Umbau; die bestehenden Tests blieben unverändert grün. Erst `128f033ed`
    hängt die Wiedergaben der Aufnahmen an `Login`, `Revoked`, `DeletedProfile`, `TVAccount` und `TVProfile`.
    Das Löschen des Kontos beendet sie über `recording.EndAccount`.
- **Ströme in drei Richtungen** (K32-S-07): `playback.AdmitStream` zählt unter der Startsperre der Bibliothek
  Bibliothek, Fernsehen und Aufnahmen zusammen und nimmt die Wiedergabe in derselben Sperre auf.
  `live.OnExtraStreams` lässt das Fernsehen die Wiedergaben der Aufnahmen mitzählen. Tests:
  `TestAdmitStreamCountsEverySource`, `TestAdmitStreamRace` (unter `-race`), `TestExtraStreamsCountForTV`,
  `TestPlaybackStreamLimits`.
- **Migration 00115** (`server/migrations/00115_recording_playback.sql`): `recording_progress` (Stelle, Dauer
  und die zwei Angaben der Bibliothek je Profil und Aufnahme, seit der Korrekturrunde: `completed` und
  `watched_at`) und `recording_watch_time` (gespielte Zeit je Profil und Viertelstunde).
  `SumPlayedMs` und `SumPlayedMsByQuarterHour` haben die Viertelstunden der Aufnahmen als vierte Quelle.
  Eingefrorener Stand `testdata/db/aufnahmen-5b.sql`.
- **Probe über die Pipe** (`server/internal/transcode/probe_recording.go`, `Runner.ProbeRecording` mit
  `ProbeRecordingArgs()`): ffprobe liest höchstens 2 MiB aus dem Anfang der Aufnahme über `pipe:0`, mit
  `-protocol_whitelist pipe` und festem Eingabeformat `mpegts`, leerer Umgebung, leerem Arbeitsordner im Cache
  und den Grenzen für Adressraum und offene Dateien vor dem ersten Byte. ffprobe bekommt nie einen Pfad und nie
  eine Adresse. Titel und Tags werden nicht gespeichert. Die Probe entsteht einmal je Aufnahme
  (`recordings.probe`), sobald ein Segment da ist. Tests: `TestProbeRecordingConfinement`,
  `TestProbeRecordingArgsNoPathNoAddress`, `TestProbeRecordingCutsAndFails`, `TestPlaybackProbeAndForm`.
- **Sitzungsdienst** (`server/internal/recording/playback.go`), im Speicher:
  - Start: Prüfreihe 9.6 (404), Tageslimit (403), Aufnahme mit mindestens einem Segment (409
    `recording_not_playable`), Probe, Form über `playback.DecideRecording`, Strom über `AdmitStream` (409
    `stream_limit_reached`), gemerkte Stelle.
  - Die Sitzung ist eine zufällige Kennung (128 Bit). Sie gilt nur mit der Anmeldung und dem Profil, die sie
    begonnen haben; sonst 404. Nach 2 Minuten ohne Anfrage endet sie.
  - Ende ausserdem beim Löschen der Aufnahme (vor ihren Dateien), bei einer Altersfreigabe, die das Profil
    nicht mehr sieht (`RecheckPlayback` an `OnAgeRatingChanged` aus 5a), und bei `Stop`.
  - Wiedergabe schreibt nichts in Datei, Index oder Zeile und öffnet keinen Empfang
    (`TestPlaybackChangesNothing`).
- **Playlist und Segmente** (K32-T-46, K32-T-48): Typ `EVENT`, `EXT-X-START:TIME-OFFSET=0`,
  `EXT-X-TARGETDURATION:10`, Segmente von rund vier Sekunden zwischen Einstiegspunkten, eine Grenze und
  `EXT-X-DISCONTINUITY` an jeder Naht, feste Nummern, `EXT-X-ENDLIST` mit dem Endzustand. Ein Segment sind genau
  die Bytes, die der Index nennt, gelesen über `recording/store.Reader` (nur lesen, Zustände `ok` und
  `readonly`). Jenseits des Index 404. Jede Anfrage prüft Sitzung, Recht, Ort, Sichtbarkeit und fremde Website
  neu. Tests: `TestPlaybackPlaylistAndSegments`, `TestPlaybackGrowingRecording`, `TestPieces`,
  `TestPlaybackSessionOwnership`, `TestPlaybackChecksEveryRequest`, `TestPlaybackEnds`.
- **Fortschritt und gespielte Zeit** (K32-T-49, K32-T-50): Die gespielte Zeit ist höchstens die Zeit seit der
  letzten angenommenen Meldung (oder dem Start) plus 10 %. Eine Meldung mit nicht höherer Nummer zählt nichts.
  Viertelstunden, Summe in der Verlaufszeile aus 4c und Stelle in einer Transaktion. «Gesehen» nach der Regel
  der Bibliothek (Ende erreicht, 90 %). Test: `TestPlaybackPlayedTime`.
- **Tageslimit und Meldepflicht** (K32-S-07, K32-S-22): Erreicht eine Meldung das Limit, enden die Wiedergaben
  des Profils (403 `watch_limit_reached`). Ohne Meldung seit mehr als 60 s gibt es kein Segment (409
  `progress_required`), bis eine kommt. Test: `TestPlaybackWatchLimitAndDuty`.
- **Fortschritt an den Antworten:** `LiveRecording.progress` an `getLiveRecording` und den Listen, eine Abfrage
  je Seite. Test: `TestPlaybackProgressInAnswers`.
- **Vertrag** (1.60.0): `startLiveRecordingPlayback`, `reportLiveRecordingProgress`, `endLiveRecordingPlayback`,
  `getLiveRecordingPlaylist` und `getLiveRecordingSegment` (binär), alle `scoped` mit `x-clients: [app, tv]`;
  Einträge im Vertragstest; `TestRecordingPlaybackViewers`.
- Keine Sitzungskennung, kein Titel und kein Pfad in Logs oder Fehlertexten; daher kein neuer Schlüssel in der
  Redaction-Liste.

**Belege** (im Käfig, nacheinander, auf `128f033ed`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `recording/...`, `playback/...`, `live/...`, `transcode/...`, `auth/...`, `api/...`,
  `store/...`, `sandboxguard/...`, `logging/...` und `./cmd/...`: alle «ok» (`recording` 87,9 s, `api` 58,8 s,
  `store` 177,7 s, `live` 43,6 s, `transcode` 64,0 s).
- `go test -count=1 -race` für `recording/...` und `playback/...` grün (236,0 s und 62,4 s).
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- `go tool golangci-lint run` für `recording`, `playback`, `live`, `transcode`, `api`, `model` und
  `cmd/slouchcat`: «0 issues.».
- `task web:check:fast` grün (der erzeugte Client in `packages/api-client` hat sich geändert).

**Bekannte Grenzen:**

- Seit der Korrekturrunde (W-1) gilt nicht mehr, dass einer beendeten Aufnahme das Ende fehlt: Ihr letztes Segment
  reicht bis zum Ende der Daten (ganze Pakete). Einer laufenden Aufnahme fehlen weiterhin die Bytes nach dem
  letzten Einstiegspunkt, bis der nächste kommt.
- Ein einzelner Abstand von mehr als 10 s zwischen zwei Einstiegspunkten ergibt ein Segment über der Zieldauer
  (Annahme 19.3 des Konzepts); sonst schliesst jedes Segment spätestens am letzten Eintrag davor.
- Die Summe der gespielten Zeit in der Verlaufszeile ist nicht gekappt, die Viertelstunde schon (15 min). Zwei
  Geräte zugleich laufen darum auseinander, bewusst wie in `live`: Der Verlauf zählt die gespielte Zeit je
  Wiedergabe, das Tageslimit die Zeit des Profils.
- Zwei gleichzeitige Wiedergaben eines Profils zählen je Viertelstunde zusammen höchstens 15 min (wie
  `live_watch_time`); mit einem Stromlimit von 1 entfällt das.
- Die Sitzungskennung steht im Zugriffslog (im Pfad), wie bei der Bibliothek (`/playback/sessions/{id}`). Sie gilt
  nur zusammen mit der Anmeldung und dem Profil, die sie begonnen haben; bewusst so belassen.
- Wird das Tageslimit über Fernsehen oder Radio erreicht, endet die Wiedergabe einer Aufnahme erst bei ihrer
  nächsten Meldung (rund 10 s; ohne Meldung greift nach 60 s die Meldepflicht). `live/watchtime.go` und
  `radio/listentime.go` beenden nur ihre eigenen Ströme; bewusst so belassen, kein Eingriff in `live` und `radio`.
- Zwei gleichzeitige Starts desselben Profils bei einem Limit von einem Strom können sich gegenseitig ablehnen,
  wenn einer davon Fernsehen oder ein Film ist (beide zählen den angemeldeten anderen). Das schadet nicht: Kein
  Limit wird überschritten, ein neuer Versuch geht durch. Starts von Aufnahmen untereinander laufen nacheinander
  und lassen genau einen zu.
- Die Sitzungen leben im Speicher: Ein Neustart beendet sie, der Player startet neu.
- Die Probe liest den Anfang der Aufnahme. Ändern sich die Spuren später (Naht), entscheidet die Form nach dem
  Anfang.

**Offen bis 5c** (mit Paket 5c erledigt, siehe «Bau: Paket 5c»):

- Die Form Wandlung. Entscheidet `playback.DecideRecording` auf etwas anderes als Direktwiedergabe, antwortet
  der Start mit `recording.ErrConversionPending` (`model.ErrNotImplemented`, 501 `not_implemented`, kein neuer
  Code im Vertrag). Test: `TestPlaybackProbeAndForm`. Der Browser ohne MPEG-TS bekommt deshalb noch keine
  Wiedergabe. `getLiveRecordingInit` folgt mit 5c.
- H-10 der Korrekturrunde: Die Fähigkeitsangaben der Geräte nennen nicht, ob ein Gerät HLS mit MPEG-TS-Stücken
  abspielt. `model.PlaybackCapabilities` (`server/internal/model/model.go`, Typ `PlaybackCapabilities`) kennt
  nur `containers` (Dateien, die Android-Apps melden `ts`) und `hls` (`native`, `mse`, `none`), Fernsehen und
  Bibliothek fragen nichts anderes. `playback.DecideRecording` (`server/internal/playback/recording.go`)
  wählt Original, wenn `ts` und die Codecs passen, auch bei `hls: none` (dort gilt in `playback.Decide`
  «ohne HLS direkt»). Mit 5c zu entscheiden: eine Angabe für TS in HLS oder die Regel, dass Original HLS
  verlangt.

**Offen für Marco:**

- Die zwei neuen Fehlercodes an den neuen Operationen, die das Konzept nicht nennt: 409
  `recording_not_playable` und 409 `progress_required`.
- Meldepflicht (Entscheid des Koordinators, S-5): Sie begrenzt die Zeit, nicht die Menge, genau wie K32-S-22
  («ohne Meldung in den letzten 60 s keine weiteren Segmente»). Ein eigens gebauter Client kann in diesen 60 s
  beliebig viele Segmente laden. Das wird nicht zusätzlich begrenzt: Derselbe Client kann nach 19.2 auch zu
  kleine Zeiten melden, eine Mengengrenze schlösse die Lücke nicht und könnte ehrliche Player stören
  (Vorauspuffer, Spulen). Restrisiko zu 19.2.
- Vorschlag (R-5): Der Satz in 11.1 des Konzepts («so lässt sich das Tageslimit nicht umgehen, indem ein Client
  die Meldungen unterdrückt») gilt erst ab der 61. Sekunde. In den ersten 60 s nach dem Start oder nach einer
  Meldung lädt ein eigens gebauter Client beliebig viele Segmente. Vorschlag: 19.2 des Konzepts um diesen Satz
  ergänzen (das Konzept ist nicht geändert).

#### Korrekturrunde (Sicherheitsprüfung und Code-Review)

Commits `b7192032b` (Meldepflicht und Limit), `f21911180` (Sitzungen), `3076ef114` (Probe), `27eb96bb1`
(Stücke und Ende), `7562468a1` («gesehen», Migration, Vertrag), `b9ebf2f9a` (Bitrate), `2cad4f342` (Tests des
Verteilers), `f7acdadb4` (Rest). Zu jedem Punkt ein Test; jede Gegenprobe (Korrektur kurz zurückgenommen) war rot.

- **S-1** Nur eine angenommene Meldung erneuert die Meldepflicht. Eine wiederholte Nummer zählt nichts, prüft
  aber das Tageslimit (403 beendet die Wiedergaben). Test `TestPlaybackRepeatedSeqKeepsNoDuty`.
- **S-2, W-2** Ruhende Sitzungen räumt jeder Start und `ActiveStreams` weg. Je Anmeldung höchstens 8, die
  älteste geht. Ein Neustart derselben Aufnahme durch dieselbe Anmeldung ersetzt die alte Sitzung unter der
  Startsperre und zählt nicht gegen sich selbst. Tests `TestPlaybackIdleSessionsSwept`,
  `TestPlaybackRestartReplaces`.
- **S-3** Je Aufnahme läuft eine Probe, ein zweiter Start wartet auf ihr Ergebnis. Höchstens 2 Proben zugleich.
  Eine gescheiterte Probe wird 5 Minuten nicht wiederholt. Eine hängende Probe von A hält B nicht auf. Test
  `TestPlaybackProbeOncePerRecording`.
- **S-4** `RecheckPlayback` loggt die Fehlerklasse statt des Texts. Test `TestRecheckPlaybackLogsTheErrorClass`.
- **S-5** nur Doku, siehe «Bekannte Grenzen» und «Offen für Marco».
- **W-1, W-6, H-4, H-8** (`recording/playback.go`, `cutter`; `recording/store`, `Reader.IndexAfter`):
  - Das letzte Segment einer beendeten Aufnahme reicht bis zum Ende der Daten (ganze Pakete). Seine Dauer kommt
    aus der Zeile (`duration_ms`); fehlt sie, wird sie aus der Datenrate geschätzt.
  - Ein Segment schliesst spätestens am letzten Eintrag vor 10 s. Die Nummern bleiben fest: Wachsen ergibt
    dieselben Segmente wie alles auf einmal.
  - Ein Stück der Länge null an einer Naht geht im Stück davor auf, sonst mindestens 1 ms.
  - Der Index wird nur ab dem bekannten Ende weitergelesen, bei einer beendeten Aufnahme nach dem ersten
    vollständigen Lesen nie wieder.
  - Die Probe einer laufenden Aufnahme liest weiterhin nur geschlossene Segmente.
  - Tests `TestPlaybackEndsWithTheData`, `TestPiecesTargetAndSeams`, `TestPlaybackReadsTheIndexOnce`.
- **W-3** «Gesehen» nach dem Muster der Bibliothek: `completed` folgt der neuesten Meldung (unter 90 % öffnet sie
  für «Weiterschauen» wieder), `watched_at` bleibt. Migration 00115 an Ort geändert, `aufnahmen-5b.sql` neu
  eingefroren (mit einem wieder geöffneten Fortschritt). `LiveRecording.progress` ist jetzt das `Progress` der
  Bibliothek, das eigene Schema `LiveRecordingProgress` entfällt. Test `TestPlaybackWatchedStays`.
- **W-4** ffprobe nennt für MPEG-TS über die Pipe keine Bitrate (echte Ausgabe im Test
  `TestProbeRecordingOfTSHasNoBitRate`). Die Bitrate kommt aus dem Index, sonst aus Bytes und Dauer der Zeile.
  Ohne jede Angabe gilt ein Bitratenlimit des Profils als nicht erfüllt. Test `TestPlaybackBitrateFromTheIndex`.
- **W-5** Test `TestRecordingPlaybackEndsAtEveryPlace` mit einem zählenden Aufnahmedienst über alle Handler.
  Er fand eine Lücke: Das Tageslimit der Bibliothek beendete die Wiedergaben der Aufnahmen nicht. `main` gibt
  den Haken `OnProfileEnd` jetzt an `SessionEnds.ProfileEnded` (Radio wie bisher, Aufnahmen beim Tageslimit).
  Gerät abmelden und Konto löschen beenden absichtlich zweimal: `auth` beendet vor und nach seiner Transaktion
  (`auth/devices.go`, Review m-2; `auth/accounts.go`). Der Test erwartet genau diese zwei gleichen Aufrufe.
- **H-1** Der tägliche Unterhalt löscht gespielte Zeit älter als 400 Tage (zuerst 90 Tage gebaut, in den
  Resten als R-7 nach Konzept 12 und 16.4 auf 400 berichtigt, `d2462a3cb`). Test
  `TestMaintainDeletesOldRecordingWatchTime`.
- **H-3** Ein sichtbares Segment, dessen Datei hier nicht lesbar ist, gibt 409 `recording_not_playable`;
  jenseits des Index bleibt 404. Test `TestPlaybackSegmentOfAnUnreadableFile`.
- **H-6** Der Wettlauf zwischen Fernsehstart und Wiedergabestart war echt: Die Wiedergabe zählte vor dem
  Eintragen, das Fernsehen trägt vor dem Zählen ein, so bekamen beide den letzten Strom. Die Wiedergabe trägt
  sich jetzt vor dem Zählen ein (`recording/playback.go`), `live` ist unverändert. Test
  `live/TestTVAndRecordingStartShareTheLastStream` unter `-race` mit den drei Haken wie in `main`; dazu zwei
  Testhelfer in `live/export_test.go`.
- **H-7** `Stop` bricht eine laufende Probe ab und wartet innerhalb seiner Frist auf Proben und Gutschriften.
  Danach schreibt die Wiedergabe nichts mehr. Test `TestPlaybackStopCancelsAndWaits`.
- **H-9** Eine Meldung im Wettlauf mit dem Löschen ihres Profils gibt 404 und beendet die Wiedergabe. Geloggt
  wird nur die Fehlerklasse. Test `TestPlaybackReportRacesTheProfileDeletion`.
- **H-10** nur Doku, siehe «Offen bis 5c».

Mit Freigabe des Koordinators geänderte bestehende Tests (alle aus Paket 5b, sie schrieben das fehlende Ende fest):
- `TestPlaybackPlaylistAndSegments`: `AvailableMs` 10 000 → 12 000; ein Segment `seg/3` (2 s) vor `ENDLIST`;
  «jenseits des Index» `seg/3` → `seg/4`.
- `TestPlaybackProbeAndForm`: Die Probe liest bei einer beendeten Aufnahme bis zum Ende der Daten. Dazu ein Fall
  der laufenden Aufnahme mit der alten Erwartung (nur geschlossene Segmente).
- `TestPlaybackPlayedTime`: Stelle 11 000 → 12 000 (Dauer jetzt 13 s, 90 % = 11,7 s). Die Prüfung «gesehen»
  bleibt und liest `watched_at` und `completed` statt `watched`.
- `TestPlaybackProgressInAnswers` (`progress_answer_test.go`): 11 500 → 12 000, Dauer 12 000 → 13 000; die
  Prüfung «gesehen» bleibt.
- 13 000: Die Zeile der Testaufnahme hat keine Dauer. 13 Einträge im Abstand von 1 s plus die Daten eines
  weiteren Eintrags ergeben geschätzt 1 s nach dem letzten Eintrag, also 13 s. `TestPlaybackEndsWithTheData`
  belegt die Schätzung und die Summe gleich `duration_ms`, wenn die Zeile eine Dauer hat.
- `frozenAufnahmen5bCoversTheStage` (`store/frozen_aufnahmen_test.go`): Spalte `watched` → `completed` und
  `watched_at` nach dem neuen Einfrieren (W-3); ein Fortschritt ist jetzt wieder geöffnet.

**Belege der Korrekturrunde** (im Käfig, nacheinander, auf `f7acdadb4`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `recording/...`, `playback/...`, `live/...`, `transcode/...`, `api/...`, `store/...`,
  `sandboxguard/...` und `./cmd/...`: alle «ok» (`recording` 90,0 s, `api` 59,4 s, `store` 178,2 s, `live`
  44,0 s, `transcode` 63,2 s).
- `go test -count=1 -race` für `recording/...` und `playback/...` grün (238,6 s und 61,4 s), dazu
  `live/TestTVAndRecordingStartShareTheLastStream` (18,5 s).
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- `go tool golangci-lint run` für `recording`, `live`, `api`, `playback`, `transcode`, `model`, `store` und
  `cmd/slouchcat`: «0 issues.».
- `task web:check:fast` grün (der erzeugte Client hat sich mit W-3 geändert).

#### Reste aus der Nachprüfung

Commits `ed10a6b0a` (Bitrate), `4679bb414` (Zuschnitt), `b9cdeab32` (Probe), `d2462a3cb` (Frist),
`07a2fde9a` (Zählen beim Start). Zu jedem Punkt mit Änderung ein Test; jede Gegenprobe war rot.

- **R-1** Die Bitrate rechnet mit Gleitkomma und ist nie negativ (`bitsPerSecond`), für den Index und für die
  Zeile. Vorher lief Bytes · 8 · 10⁹ ab rund 1,15 GB über. Test `TestPlaybackBitrateLargeRecording` (4 GiB in
  3600 s = 9,54 Mbit/s; ein Profil mit 5000 kbit/s bekommt nicht Original).
- **R-2** Der Zuschnitt schiebt einen Zeiger statt den Rest zu kopieren. Test `TestCutterLinear`: 50 000
  Einträge belegen weniger als dreimal ihre Grösse (vorher rund 20 GB).
- **R-3** Der Befund trifft nicht zu: Die Aufnahmezeit läuft über eine Naht ohne die Lücke weiter (Konzept,
  Abschnitt 6.4, «Aufnahmezeit»; `writer.go`, `fileWriter.base`), die Lücke steht nur in `Gap`. Die gemessene
  Bitrate enthält darum keine Lückenzeit. Test `TestPlaybackBitrateWithAGap` hält das fest; die Gegenprobe
  (ein Index, dessen Zeit über die Lücke springt) ist rot.
- **R-4** Eine gescheiterte Probe wird beim Löschen der Aufnahme vergessen, abgelaufene beim Merken einer neuen
  weggeräumt. Test `TestPlaybackProbeFailuresDoNotGrow`.
- **R-6** Die Starts von Aufnahmen mit Stromlimit laufen je Schlüssel der Startsperre der Bibliothek
  nacheinander, von der Anmeldung bis zur Zulassung. Gezählt und ersetzt werden nur zugelassene Wiedergaben,
  die Obergrenze je Anmeldung verdrängt keinen laufenden Start. Fernsehen und Bibliothek zählen weiter jeden
  angemeldeten Start. Tests (unter `-race -count=20`): `TestPlaybackConcurrentStartsAdmitOne`,
  `TestPlaybackDoubleStartBesideTV`, `TestPlaybackLibraryStartAgainstRecordingStart` (der Start der
  Bibliothek als ihre Zulassung mit Reservierung unter derselben Sperre, die Umgebung hat keinen Titel der
  Bibliothek), dazu unverändert `live/TestTVAndRecordingStartShareTheLastStream`. Der Vorschlag des Prüfers,
  die Aufnahmen aus dem Rückruf der Bibliothek zu nehmen, hätte `TestPlaybackStreamLimits` geändert (er stellt
  Fernsehen über diesen Rückruf dar); darum die gleichwertige Lösung mit der Sperre je Schlüssel.
- **R-7** Die gespielte Zeit bleibt 400 Tage (Konzept, Abschnitte 12 und 16.4), nicht 90. Die Zahlen in
  `TestMaintainDeletesOldRecordingWatchTime` sind berichtigt, die Prüfung bleibt.
- **R-8** Die Probe läuft mit einem Kontext des Dienstes (endet mit `Stop` und der Zeit des Probers). Bricht ein
  Client ab, endet nur sein Warten. Test `TestPlaybackProbeOutlivesItsClient`.
- **R-9** Nicht geändert: Die Datei schreibt eine Beschreibung neben `$ref` an 125 Stellen. `allOf` mit
  Beschreibung steht nur dort, wo zusätzlich `nullable` gilt. `progress` folgt dieser Regel.
- **R-5 und Doku-Punkt:** siehe «Bekannte Grenzen» und «Offen für Marco».

**Belege der Reste** (im Käfig, nacheinander; Code-Stand `045f51ee4`, davor nur die Reihenfolge der Importe):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `recording/...`, `playback/...`, `live/...` und `api/...`: alle «ok» (`recording`
  90,0 s, `live` 46,1 s, `api` 55,6 s).
- `go test -count=1 -race` für `recording/...` und `playback/...` grün (240,5 s und 60,7 s); die drei Tests
  aus R-6 mit `-race -count=20` grün (38,0 s), `live/TestTVAndRecordingStartShareTheLastStream` mit
  `-race -count=20` grün (33,6 s).
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- `go tool golangci-lint run` für `recording`, `playback` und `live`: «0 issues.».
- Der erzeugte Client hat sich nicht geändert; `task web:check:fast` war nicht nötig.

#### Reste aus der Nachprüfung, zweite Runde (in der Korrekturrunde von Paket 5c)

Commit `3eb8fba85`. Zu jedem Punkt ein Test; jede Gegenprobe war rot.

- **P-1** Eine angemeldete, noch nicht zugelassene Wiedergabe verschwindet auf jedem Weg aus dem Start wieder
  (`defer`, solange `admitted` falsch ist), auch bei einer Panik. Vorher blieb sie bis zu 2 min als Strom
  stehen. Test `TestPlaybackRegistrationGoesOnEveryWayOut` (Panik in der Zählung der Ströme).
- **P-2** Neuer Test `TestPlaybackLibraryAndRecordingStartInterleaved`: Start der Bibliothek gegen Start einer
  Aufnahme bei Limit 1, beide Reihenfolgen mit einem Haltepunkt in der Zählung unter der Startsperre erzwungen
  (`synctest`); genau der erste bekommt den Strom. `TestPlaybackLibraryStartAgainstRecordingStart` bleibt
  unverändert.
- **P-3** Läuft eine Probe noch, während die Aufnahme gelöscht wird, merkt sie ihren Fehlschlag nicht mehr
  (`probeCall.deleted`). Test `TestPlaybackProbeFailureAfterDeletion`.

### Bau: Paket 5c (Wiedergabe in der Form Wandlung)

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt.
Paket 5c spielt Aufnahmen in der Form Wandlung über den vorhandenen Transcoder ab (Konzept 32, Abschnitte 11.2,
11.3 und 11.6, K32-T-47, K32-S-16). Commits `30411707a` (Sitzung mit Plan je Abschnitt, der wachsen kann),
`a3154c81f` (Plan und Playlist aus dem Index), `6c68b8a68` (Läufe über die Pipe mit Anker), `c337371d1`
(Sitzungsdienst der Aufnahmen), `a94f1addc` (Test des gemeinsamen Budgets), `114e69e10` (Vertrag, erzeugter Code, Handler).

- **Quelle «Aufnahme» im Transcoder** (`server/internal/transcode/recording.go`, `recording_run.go`,
  `recording_anchor.go`): Der Plan kommt aus den Segmenten des Index (`NewRecordingPlan`), jede Naht beginnt
  einen Abschnitt mit eigenem Kopf. Die Sitzung wächst mit dem Index (`Session.Extend`), bekannte Segmente
  ändern sich nie. Die Playlist (`RecordingPlaylist`) ist vom Typ `EVENT`, mit `EXT-X-MAP` je Abschnitt,
  `EXT-X-DISCONTINUITY` an jeder Naht und `EXT-X-ENDLIST` erst nach dem Ende.
- **Eigene Startfunktion** `startRecordingFFmpeg`: ffmpeg liest nur `pipe:0` (`-protocol_whitelist pipe`,
  `-f mpegts`), bekommt keinen Pfad und keine Adresse, arbeitet im leeren Laufordner unter dem Cache
  (Ausgaben `seg%05d.m4s` und `list.txt` relativ), hat eine leere Umgebung (beim Kodieren auf Hardware nur
  `LIBVA_DRIVER_NAME`, `LIBVA_DRIVERS_PATH` bzw. `CUDA_VISIBLE_DEVICES`, `NVIDIA_VISIBLE_DEVICES`,
  `NVIDIA_DRIVER_CAPABILITIES`), höchstens 64 offene Dateien und 1 GiB Adressraum, wenn das Bild kopiert
  wird. stderr wird verworfen. `Manager.Start` lehnt den Plan einer Aufnahme ab; `StartRecording` ist ihr
  einziger Start.
- **Zubringer**: `recording` reicht dem Transcoder eine Funktion (`transcode.Feeder`), die über
  `recstore.OpenReader` und `Section` liest. Ein Lauf liest vom Einstiegspunkt seines ersten Segments bis zum
  Ende des letzten Segments seines Abschnitts, das bei seinem Start bekannt ist: Er endet an der nächsten
  Naht oder an der bekannten Stelle, nie am wachsenden Dateiende. Endet oder stirbt der Lauf, schliessen
  sich Pipe und Leser (`TestRecordingFeederEndsWithTheRun`).
- **Anker** (Entscheid des Koordinators zu 19.3 Zeilen 1 und 2): ffmpeg behält die Zeitstempel (`-copyts`),
  `-output_ts_offset` setzt das Bild am Einstiegspunkt auf die Zeit des Index plus 10 s. PTS und Bild-PID kommen
  aus den ersten Bytes ab dem Einstiegspunkt (bis 1 MiB, Tabellen davor), die vor dem Start gelesen und dann
  unverändert zuerst eingespeist werden. Der Leser prüft jede Länge, überspringt verschlüsselte und kaputte
  Pakete und baut die Regel des Demuxers zum Überlauf nach (60 s vor dem Überlauf zählt ffmpeg negativ). Ohne
  Bild mit PTS scheitert der Lauf mit einer Fehlerklasse. Alle Läufe eines Abschnitts nutzen den Anker seines
  ersten Einstiegspunkts, solange der eigene Einstiegspunkt höchstens 2 s davon abweicht (`sectionDrift`);
  sonst den eigenen. Kodierende Läufe behalten jede Bildzeit (`-fps_mode passthrough`,
  `-enc_time_base:v -1`) und setzen die Schlüsselbilder 1 ms vor die Grenzen.
- **Entscheid** (`playback.DecideRecording`, `RecordingTarget`): mit den echten Fähigkeiten des Hosts. Ein
  Gerät ohne HLS (`hls: none`) gilt als Gerät ohne MPEG-TS und bekommt die Wandlung (H-10). Eine unbekannte
  Bitrate bei einem Bitratenlimit gilt als nicht erfüllt: Transcode im Limit statt `ErrConversionPending`. Ein
  Bild mit Zeilensprung wird in der Wandlung für ein Gerät ohne MPEG-TS (den Browser) entflochten (`bwdif`) und
  kodiert; ein Gerät mit MPEG-TS behält die Kopie des Bilds (zuerst «für jedes Gerät» gebaut, in der
  Korrekturrunde nach E-1 und Konzept 11.2 berichtigt, `fa43621fb`); in der Form Original bleibt es. Die Probe einer Aufnahme kennt neu `pid` und `fieldOrder`.
- **Sitzungsdienst** (`server/internal/recording/playback.go`): Die Wandlung startet nach der Zulassung am
  Stromlimit, unter derselben Startsperre, an der Stelle des Fortschritts, mit eigener zufälliger Kennung
  (nicht der Sitzungskennung). Am Budget abgelehnt: 503 `transcode_busy`, die Wiedergabe ist wieder weg. Die
  Sitzung der Wandlung endet an jeder Stelle, an der eine Wiedergabe endet (`removeLocked`), auch bei `Stop`
  innerhalb seiner einen Frist. `recording.ErrConversionPending` ist entfernt.
- **Vertrag 1.60.0**: neu `getLiveRecordingInit` (`GET /live/recordings/sessions/{sessionId}/init/{section}`,
  binär, `x-visibility: scoped`, `x-clients: [app, tv]`), Segmente zusätzlich als `video/mp4` mit 206, 503
  `transcode_busy` am Start, 503 `segment_restarted` an Segment und Kopf. Jede Anfrage prüft Sitzung, Recht,
  Ort und Sichtbarkeit neu, mit Meldepflicht und `Cache-Control: no-store`.
- **Testbetrieb**: Der neue Aufruf schreibt nur in seinen Laufordner unter dem Cache und fällt unter die
  bestehende Zeile `file internal/transcode * inside`; `sites.txt` bleibt unverändert.

**Befund zu 19.3 Zeilen 1 und 2 und Ausweg (Entscheid des Koordinators, Abweichung von 11.6 Punkt 2).** Ohne
`-copyts` zieht ffmpeg den frühesten Zeitstempel der Eingabe ab, und der hängt vom Tonvorlauf am Einstiegspunkt
ab. Im Versuch bekam dasselbe Bild im Lauf ab dem Anfang 14,021 s, im Lauf ab 4 s 14,245 s (Tonvorlauf 21 ms
bzw. 266 ms). Mit `-copyts` und dem Anker bekommen beide Läufe dasselbe Bild-tfdt (14,000 s). Abweichung von 11.6
Punkt 2: Die Ausgabezeit setzt der Server nicht allein aus dem Index, sondern aus dem Index und der PTS des
Bilds am Einstiegspunkt.

**Klärung der Annahmen 19.3 (Zeilen mit «F»):**

| # | Test | Ergebnis |
|---|---|---|
| 1 | `TestRecordingRunsMeetAtTheIndex`, `TestRecordingCutsFollowThePictures`, `TestRecordingCutsOverAFixedMultiplex` | Jedes Segment beginnt mit dem Schlüsselbild seines Einstiegspunkts; dessen Zeit ist die Zeit des Ankers im Index plus der PTS-Abstand zum Anker, plus 10 s (±1 ms). Der Ton beginnt höchstens 300 ms davor. Seit der Korrekturrunde (W-2) auch, wenn die Zeiten des Index neben den Bildern liegen. |
| 2 | wie Zeile 1 | Zwei Läufe ab verschiedenen Einstiegspunkten geben jedem Segment dieselben Bilder (gleiche erste Bildzeit, gleiche Zahl), ohne fehlendes oder doppeltes GOP an der Laufgrenze; der Kopf des ersten Laufs dekodiert mit den Segmenten des zweiten alle Bilder. Der Ton des späteren Laufs beginnt 256 ms früher (Überlappung, im Test erlaubt bis 300 ms, wie beim Remux der Bibliothek). |
| 3 | `TestRecordingSeam` | Ein Lauf endet an der Naht (ein Lauf je Abschnitt), der Abschnitt danach hat einen eigenen Kopf mit neuer Bildgrösse, beide dekodieren je 150 Bilder; die Playlist setzt Diskontinuität und neuen Kopf. Im Browser (hls.js) folgt mit Paket 6. |
| 4 | `TestRecordingPTSWrap` | Überlauf 4,9 s in die Aufnahme: ein Lauf über den Überlauf, einer mit Einstieg 0,9 s davor (ffmpeg zählt dort negativ) und einer danach setzen ihre Segmente auf die Zeit des Index, als Remux und als Transcode; die Läufe dekodieren zusammen alle 350 Bilder. Die Form Original liefert die Bytes unverändert. |
| 5 | `TestRecordingLateSound` | AC-3, das 3 s nach dem Bild beginnt, stört den Start über die Pipe nicht; der Ton wird ab seinem Beginn zu AAC. |
| 6 | `TestRecordingPIDAfterTableChange` | Nach einer Naht mit vertauschter Reihenfolge der Tonspuren in der PMT wählt der Lauf weiter die Monospur mit PID 258; fehlt die PID, nimmt er die erste Tonspur. Die Bild-PID kommt aus den Tabellen am Einstiegspunkt. |
| 7 | `TestRecordingProbeOverThePipe` | ffprobe über die Pipe liefert Codecs, Grösse, Kanäle, PIDs und `fieldOrder`. |
| 10 | `TestRecordingDeinterlace` | Software-Weg: 576i wird mit `bwdif` zu 50 Vollbildern je Sekunde (250 Bilder in 5 s), progressiv, Segmente auf der Zeit des Index. |
| 11 | `TestRecordingRunsMeetAtTheIndex`, `TestRecordingRunChild` | Kopierende Läufe laufen unter 1 GiB Adressraum (geprüft mit kleinen erzeugten Strömen, nicht mit HD und nicht gemessen); kodierende haben keine Grenze. |
| 12 | `TestRecordingGrowing` | Der Lauf einer laufenden Aufnahme endet an der bekannten Stelle; sein letztes Segment ist ohne Folgepunkt vollständig; später angehängte Segmente schreibt ein neuer Lauf, die Playlist endet nach dem Ende. |

Weitere Tests: `TestReadAnchor*`, `TestPESTimes`, `FuzzReadAnchor` (Saatkorpus läuft als normaler Test, dazu
einmal 20 s Fuzzing ohne Fund), `TestRunOffset`, `TestRecordingRunChild` (Argumente ohne Pfad und Adresse,
Umgebung nach Liste, leerer Ordner unter dem Cache, Grenzen), `TestStartRefusesARecordingPlan`,
`TestRecordingEnv`, `TestRecordingSharesTheBudget`, `TestRecordingJumpWithoutSeam`; in `playback`
`TestDecideRecordingConversion`; in `recording` `TestConversionForADeviceWithoutTS`,
`TestConversionProfileLimits`, `TestConversionBudget`, `TestConversionEndsWithItsPlayback`,
`TestConversionGrows`. Geändert: `TestPlaybackProbeAndForm` und `TestPlaybackBitrateFromTheIndex` prüfen die
Wandlung statt `ErrConversionPending`.

**Geänderte bestehende Funktionen des Transcoders (die Bibliothek ändert sich nicht):** `Session.OpenInit`,
`OpenSegment`, `startLocked`, `collect`, `collectSplit`, `finish`, `idleCheck` und `Manager.Start` haben für
eine Datei denselben Ablauf wie vorher; die neuen Zweige gelten nur mit `s.rec != nil` bzw. einem Plan mit
`Pieces`. `run.stop` ist für eine Datei die Zahl aller Segmente, `inits[0]` ersetzt `initReady`, `cpuPlan`
nimmt das Ziel statt des Plans. Die Tests von `transcode`, `playback` und `api` liefen unverändert grün.

**Bekannte Grenzen:**

- **Zeitsprung ohne Naht** (Bedingung 5): Der Empfang erkennt einen Sprung der PCR um mehr als 2 s vor oder
  1 s zurück als neue Generation; der Schreiber vermerkt daraus eine Naht (`TestTapReadGoesOnAfterANewGeneration`,
  Paket 4b). Kleinere Sprünge der PCR und Sprünge nur der Bildzeit vermerkt niemand. `TestRecordingJumpWithoutSeam`
  zeigt die Folge mit einem erzeugten Strom (13 s vor, 19 s zurück): ffmpeg bricht nicht ab, jedes Segment kommt,
  nichts hängt. Seit der Korrekturrunde (W-2) endet ein Lauf vor der ersten Grenze nach dem Sprung (ihr Bild
  liegt mehr als 2 s neben dem Index), und der nächste Lauf nimmt dort seinen eigenen Anker: Nur das Segment,
  das den Sprung enthält, spielt zur falschen Zeit; die Segmente danach liegen wieder auf der Zeit des Index
  (Remux und Transcode, Segment 2 auf 18,000 s). Sprünge bis 2 s im selben Abschnitt behält der Anker des
  Abschnitts (die Läufe danach stimmen untereinander, liegen aber um den Sprung neben dem Index).
- Gespeicherte Proben aus 5b haben weder `pid` noch `fieldOrder`. Sie gelten weiter: Das Bild kommt aus den
  Tabellen, der Ton ist die erste Tonspur der Tabellen, und ein Zeilensprung gilt als unbekannt (keine
  Entflechtung). Keine Migration, keine neue Probe.
- Die Hardware-Wege (VAAPI, QSV, NVENC) mit `-copyts`, `-enc_time_base:v -1` und Entflechtung sind nicht
  praktisch geprüft (19.3 Zeile 10), ebenso der Adressraum bei HD-Aufnahmen.
- Den Anker liest der Start eines Laufs seit der Korrekturrunde (S-4) ohne die Sperre der Sitzung; siehe dort.
- Eine Wandlung, die eine laufende Wiedergabe derselben Anmeldung und Aufnahme ersetzt, beendet die alte schon
  bei der Zulassung; lehnt danach das Budget ab, ist keine von beiden mehr da.
- Ein Gerät, das HLS nicht kann, bekommt trotzdem HLS (die Wandlung); spielt es HLS wirklich nicht, spielt es
  keine Aufnahme.

**Offen für Marco:**

- Entscheid des Koordinators zu 19.3 Zeilen 1 und 2: `-copyts` mit `-output_ts_offset = At + 10 s − PTS(Bild
  am Einstiegspunkt)`, Abweichung von 11.6 Punkt 2 (Befund und Zahlen oben). Zur Bestätigung.
- Zeitsprung ohne Naht (Bekannte Grenzen): als örtliche Störung hingenommen. Ob der Schreiber künftig auch
  Sprünge der Bildzeit als Naht vermerken soll, ist offen (am Schreiber und am Indexformat ist in 5c nichts
  geändert).
- H-10: Regel «Original verlangt HLS; ohne HLS die Wandlung», statt einer neuen Angabe in den Fähigkeiten.
- Zeilensprung in der Wandlung: seit der Korrekturrunde nach dem Entscheid des Koordinators E-1 nur für Geräte
  ohne MPEG-TS entflochten (siehe dort).

#### Korrekturrunde (Sicherheitsprüfung und Architekturprüfung)

Commits `279657cdb` (Lauflänge und Argumente, S-1, S-3), `abc1c76a9` (Vorlesen ausserhalb der Sperre und
Startfehler, S-4), `eb384eed8` (Schnittzeiten aus der PTS, W-2), `7ac193c5a` (`collect` und Grenzen, S-2),
`8d96dbd84` (Tonspur, W-1), `4719424dc` (`Extend`, W-3), `fa43621fb` (Zeilensprung, E-1, H-4), `3eb8fba85`
(Reste 5b, unter «Bau: Paket 5b»), `7b92b79c8` (Rest, H-3, H-5). Zu jedem Punkt ein Test; jede Gegenprobe
(Korrektur kurz zurückgenommen) war rot.

- **S-1** Ein Lauf deckt höchstens `maxRunSegments` = 150 Segmente (bei 4 s rund 10 min). Ein Abschnitt von 12 h
  ohne Naht hat rund 10 800 Grenzen; `-force_key_frames` und `-segment_times` lagen damit über der Grenze eines
  Arguments (128 KiB), `cmd.Start` scheiterte mit E2BIG. Der Folgelauf nimmt den Anker des Abschnitts und
  schreibt keinen neuen Kopf. Tests `TestRecordingArgsStayBelowArgMax` (12 h, Anker einen Takt vor dem
  Überlauf, ab Anfang, Mitte und Ende, Remux und Transcode) und `TestRecordingRunsInPieces` (Läufe zu zwei
  Segmenten geben dieselben Bildzeiten wie ein Lauf, alle 500 Bilder, Remux und Transcode). 150 begrenzt auch
  das Lesen der Grenzen (W-2): je Lauf höchstens 149 Lesevorgänge zu 64 KiB an verschiedenen Stellen der Datei.
  Berichtigt in den Resten der Nachprüfung (N-1): Bis dahin öffnete jede Grenze die Aufnahme neu (je Öffnung
  zwei Lesungen der Datenbank, die Prüfung des Ordners, Öffnen der Datei), bis 149 Öffnungen vor dem ersten
  Segment; seither eine Öffnung je Vorbereitung.
- **S-2** `collect` veröffentlicht für eine Aufnahme nichts ab `r.stop`: Die Datei wird gelöscht, der Lauf
  beendet; `collectSplit` schreibt dort nichts. Für die Bibliothek ist `stop` die Zahl aller Segmente, der
  Ablauf bleibt gleich. Test `TestRecordingRunNeverPublishesBeyondItsStop`. Der Prüfstand von
  `TestRecordingSharesTheBudget` schrieb 30 Segmente für einen Plan mit einem und lief darum weiter; er schreibt
  jetzt eines und wartet (nur der Prüfstand geändert, die Prüfungen nicht).
- **S-3** `recordingArgs` meldet, ob der Lauf das Bild kodiert; Adressraumgrenze und Umgebung richten sich nur
  danach. Test `TestRecordingRunLimitsFollowTheArgs` (Probe ohne Bild, Tabellen mit Bild, Transcode: nur der
  Ton, leere Umgebung, 1 GiB).
- **S-4** Anker, Abschnittsanker und Grenzen liest der Start ohne die Sperre der Sitzung (`preparing`); solange
  er liest, startet keine andere Anfrage einen Lauf, `Stop` bricht das Lesen ab und schliesst den Leser.
  Danach startet ffmpeg nur, wenn die Sitzung noch läuft. Startfehler (kein Anker, Start scheitert) zählen in
  `failures` und bremsen nach `maxFailures`. Tests `TestRecordingStartFailureCountsAndBacksOff`,
  `TestRecordingFeedHangDoesNotBlockStop` (Kanäle, keine Schlafzeiten).
- **S-5** siehe «Bekannte Grenzen» unten.
- **W-1** Die Tonspur folgt den Sprachen des Profils wie in der Bibliothek (`trackpick.Audio`, ohne Serienwahl
  und Originalsprache; `playback.DecideRecordingFor`), ohne Treffer die erste wie bisher. Tests
  `TestDecideRecordingAudioLanguage` (`fra` zuerst, `deu`, Profil `de` → `deu`) und
  `TestConversionSoundOfTheProfile` (das Ziel des Plans trägt die Spur; ihre PID wählt der Lauf, belegt mit
  `TestRecordingPIDAfterTableChange`). `DecideRecording` bleibt für die bestehenden Tests, ohne Sprache.
- **W-2** (Entscheid des Koordinators) Die Grenzen bleiben die Einstiegspunkte des Index; die Schnittzeit jeder
  Grenze eines Laufs ist die PTS des Bilds an diesem Einstiegspunkt nach der des Ankers, gelesen mit dem Leser
  des Ankers (bis zum Bild, in Stücken zu 64 KiB, höchstens 1 MiB) und je Sitzung gemerkt. Der Segment-Muxer
  misst `-segment_times` ab dem ersten Bild des Laufs (im Versuch mit 620 ms Tonvorlauf geprüft); ein
  kopierender Lauf schneidet darum mit der Toleranz der Bibliothek (2 ms). Ohne lesbare PTS (seit den Resten
  der Nachprüfung, N-2: Indexzeit für diese Grenze, der Lauf geht weiter), bei einer Zeit, die nicht nach der
  vorigen liegt, oder mehr als 2 s neben dem Index endet der Lauf vor dieser Grenze. Die
  Ausgabezeit bleibt am Anker des Abschnitts, die Playlist aus dem Index. Tests
  `TestRecordingCutsFollowThePictures` (Index −800, −300, −50, +50, +300, +800 ms neben den Bildern; Läufe ab
  0 und ab 3 geben jedem Segment dieselben Bilder, zusammen alle 750) und `TestRecordingCutsOverAFixedMultiplex`
  (fester Multiplex `-muxrate 1100k`, Indexzeiten aus der PCR am Einstiegspunkt: PTS − PCR schwankt um rund
  470 ms, EXTINF weicht höchstens rund 430 ms von der Dauer eines Segments ab und läuft nicht auf).
  `TestRecordingRunsMeetAtTheIndex` bleibt grün. Gegenprobe mit den Indexzeiten als Schnittzeiten: rot
  (Segmente ein GOP länger oder kürzer). Geklärt ist damit, dass jeder Schnitt das Bild seines Einstiegspunkts
  trifft; Annahme bleibt, dass PTS − PCR in echten Sendungen unter `sectionDrift` (2 s) bleibt.
- **W-3** Der Plan nimmt jedes Stück: Beginnt ein Stück vor dem Ende des vorigen (ein Stück ohne Länge wird auf
  1 ms gehoben), beginnt sein Segment am Ende des vorigen und behält mindestens 1 ms; eine Lücke bleibt ein
  Fehler. `handed` rückt erst nach gelungenem `Extend` vor; scheitert es, endet die Wiedergabe (404). Tests
  `TestRecordingPlanFollowsTheTime`, `TestConversionPlanTakesEveryPiece` (zwei Nähte gleicher Zeit, erster
  Eintrag mit gleich alter Naht), `TestConversionEndsWhenItCannotGrow`.
- **E-1** (Entscheid des Koordinators) Zeilensprung wird nur für ein Gerät ohne MPEG-TS (den Browser)
  entflochten und kodiert. Ein Gerät, das `ts` meldet und wegen des Tons oder fehlendem HLS in die Wandlung
  fällt, behält die Kopie des Bilds. Neue Zeilen in `TestDecideRecordingConversion`.
- **H-3** `watch` bricht den Kontext eines Laufs einer Aufnahme nach dem Ende des Zubringers ab (vorher blieb
  er bis zum Schliessen des Managers ein Kind). Test `TestRecordingRunReleasesItsContext`.
- **H-4** Die Probe einer Aufnahme liest zusätzlich das SPS des H.264-Bilds wie der Empfang
  (`ts.Checker.Interlaced`) und hält es fest (`interlaced`); es gilt das Strengere. Tests `TestSPSInterlaced`,
  `TestRecordingProbeSPS`, Zeilen in `TestDecideRecordingConversion`.
- **H-5** `TestRecordingRunReleasesItsContext` deckt auch ffmpeg, das vor dem Ende einer grossen Eingabe endet:
  Leser zu, `watch` endet, Kontext frei.

**Geänderte bestehende Funktionen des Transcoders in der Korrekturrunde (die Bibliothek ändert sich nicht):**
`restartLocked` (wartet, solange ein Lauf einer Aufnahme vorbereitet wird), `OpenSegment` (übernimmt danach die
neue Generation), `close` und `idleCheck` (brechen die Vorbereitung ab bzw. räumen währenddessen nicht),
`collect` und `collectSplit` (nichts ab `r.stop`), `watch` (Kontext frei nach dem Zubringer). Die neuen Zweige
gelten nur mit `s.rec != nil`, `preparing` ist für die Bibliothek immer leer, und `r.stop` ist dort die Zahl
aller Segmente. Die bestehenden Tests von `transcode`, `playback` und `api` liefen unverändert grün; geändert
sind nur Tests aus 5c: der Prüfstand von `TestRecordingSharesTheBudget` (oben) und eine zusätzliche Prüfung in
`TestRecordingJumpWithoutSeam` (die Segmente nach dem Sprung liegen auf der Zeit des Index).

**Endgültige Argumentlisten** (`recordingArgs`; Grenzen `t_k` = PTS des Bilds an Grenze k minus PTS des
Ankers, höchstens 149 je Lauf):

```
kopierend:  -nostdin -hide_banner -loglevel error -protocol_whitelist pipe -probesize 5000000
            -analyzeduration 5000000 -f mpegts -i pipe:0 -map 0:i:<Bild-PID> -map 0:i:<Ton-PID>
            -map_metadata -1 -map_chapters -1 -dn -sn -copyts -c:v copy [-tag:v hvc1]
            (-c:a copy | -c:a aac -b:a <k>k -ac <n>) -output_ts_offset <s> -max_muxing_queue_size 4096
            -avoid_negative_ts disabled -f segment -segment_format mp4 -segment_format_options <movflags>
            -segment_times t_1,…,t_n,<Ende+1h> -segment_time_delta 0.002000 -segment_start_number <i>
            -individual_header_trailer 0 -reset_timestamps 0 -segment_list list.txt
            -segment_list_type flat seg%05d.m4s
kodierend:  -nostdin -hide_banner -loglevel error [Hardware-Eingang] -protocol_whitelist pipe … -i pipe:0
            -map … -copyts -vf [bwdif=mode=send_field:parity=auto:deint=interlaced,]<Kette>
            <Encoder> -fps_mode passthrough -enc_time_base:v -1
            -force_key_frames PTS(Anker)+t_1−1ms,…  (Ton wie oben) -output_ts_offset <s> …
            -segment_times t_1,…,t_n,<Ende+1h> -segment_time_delta 0.250000 …
```

Umgebung leer, beim Kodieren auf Hardware nur die feste Liste; Arbeitsordner leer unter dem Cache; stdin eine
Pipe, stdout und stderr verworfen; 64 offene Dateien immer, 1 GiB Adressraum, wenn der Lauf das Bild nicht
kodiert; SIGTERM, nach 2 s SIGKILL; niedrige Priorität.

**Bekannte Grenzen (Korrekturrunde):**

- `-protocol_whitelist pipe` gilt für den Eingang; der Segment-Muxer schreibt mit der Standardliste in den
  Laufordner (feste, relative Namen, kein Angriffsweg).
- Der Start einer Wandlung wartet unter der Startsperre bis 10 s auf das Budget; wird er abgelehnt, ist eine
  dabei ersetzte alte Wiedergabe derselben Anmeldung schon beendet. Während des Wartens zählt die Wiedergabe
  schon als Strom.
- Jeder Abruf ausserhalb des Fensters (Spulen, Wechsel des Kopfs) beendet ffmpeg und startet es neu, wie bei der
  Bibliothek; begrenzt durch einen Lauf je Sitzung, das Stromlimit, 8 Sitzungen je Anmeldung und das Budget.
  Alle 150 Segmente beginnt ein neuer Lauf.
- Einstiegspunkte ohne IDR (offenes GOP): Ein kopierender Lauf beginnt dort mit führenden B-Bildern ohne
  Referenz, wie bei der Bibliothek.
- Unter einer Sperre liegen nach S-4 nur noch das Öffnen des Lesers der Aufnahme beim Zubringer der Form
  Original und das Lesen der Einstellungen; der Lauf der Wandlung liest ohne Sperre der Sitzung.
- Segmente über 10 s gibt es nur bei einer einzelnen Lücke (Annahme 13).
- 19.3 Zeile 11 (Adressraum) ist nur mit kleinen erzeugten Strömen belegt.
- Die einzige Pfadnennung in den Argumenten ist der Gerätepfad der Hardware-Beschleunigung (`/dev/dri/…`); für
  QSV und NVENC sind die Argumente nicht durch einen Test belegt.
- Ein Wechsel des Zeilensprungs mitten in der Aufnahme wird nicht erkannt: Es gilt, was die Probe am Anfang sah.
- Die Schnittzeiten kommen aus dem ersten Bild des Laufs. Beginnt ein kodierender Lauf an einem offenen GOP mit
  dekodierbaren führenden Bildern, misst der Muxer ab deren Zeit; nicht durch einen Test belegt.

#### Reste aus der Nachprüfung

Auftrag `.omc/handoffs/k32/brief-paket5c-reste.md`: Sicherheit und Architektur sagten «bereit», es blieben ein
niedriger Befund der Sicherheit (N-1), ein wichtiger der Architektur (N-1), ein Hinweis (N-2) und Kleines.
Commits `333b2aa7f` (eine Öffnung je Vorbereitung), `c401fb47c` (Log ohne Fehlertext), `f56375382` (Grenze ohne
PTS), `0532f4fb6` (Kleines). Zu jedem Punkt ein Test; jede Gegenprobe (Korrektur kurz zurückgenommen) war rot.

- **N-1 Architektur: eine Öffnung je Vorbereitung.** Der Zubringer gibt einen Abschnitt der Datei, der der Reihe
  nach und an einer Stelle gelesen wird (`transcode.FeedReader`: `Read`, `ReadAt`, `Close`; im Speicher der
  bestehende Weg `recstore.Reader.Section`, jetzt mit `ReadAt`, nie über sein Ende hinaus). Die Vorbereitung
  eines Laufs öffnet ihn einmal: ab dem ersten Einstiegspunkt des Abschnitts, wenn dessen Anker noch zu lesen
  ist, sonst ab dem Einstiegspunkt des Laufs, bis zum Ende seines letzten Segments im Index. Abschnittsanker,
  Anker und alle Grenzen liest sie an ihrer Stelle in diesem Leser, der Lauf liest daraus seine Bytes. Je
  Laufstart eine Öffnung, gleich wie viele Grenzen (vorher 1 + Zahl der ungelesenen Grenzen + 1 für den
  Abschnittsanker). Der Leser schliesst nach dem Lauf, nach einem Fehler der Vorbereitung und wenn die Sitzung
  während des Lesens endet. Kein Pfad nach `transcode` (Regel 4), die Rechte prüft weiter die Anfrage.
  `maxRunSegments` bleibt 150. Tests `TestRecordingPreparationOpensOnce` (60 Segmente, ab 0 und ab 20 mit
  Abschnittsanker: 1 Öffnung, bis genau zum Ende im Index; Gegenprobe mit dem alten Lesen: 60 bzw. 41
  Öffnungen), `TestRecordingPreparationClosesItsReader` (Erfolg, Fehler, Stopp während des Lesens einer
  Grenze; Gegenprobe ohne Schliessen beim Fehler: rot), `TestConversionFeedReadsOnlyIndexedBytes` in
  `recording` (laufende Aufnahme mit ungeschriebenem Ende im Index: weder der Reihe nach noch an einer Stelle
  ein Byte danach; nach dem Entfernen des Ordners `ErrRecordingNotPlayable` ohne Pfad; Gegenprobe mit einem
  Abschnitt bis zum Dateiende: rot). `TestRecordingFeedHangDoesNotBlockStop` und
  `TestRecordingFeederEndsWithTheRun` bleiben grün.
- **N-1 Sicherheit: Log ohne Fehlertext (Regel 10).** Ein Lesefehler aus `os.Root` trägt als `*PathError` den
  Pfad der Aufnahme. Ein gescheiterter Start eines Laufs hält nur noch seine Klasse (`open`, `read`, `anchor`,
  `args`, `start`) im Fehler, in `failures` und in der Warnung «ffmpeg start failed» (`class=`). Geprüft alle
  Log-Stellen, die in 5c und der Korrekturrunde für Aufnahmen dazukamen: «ffmpeg failed» trägt für Aufnahmen
  nur den Exit-Status, «publish segment» Fehler des Caches, `recording/playback.go` nur `errClass`. Test
  `TestRecordingRunLogsNoPath` (Leser mit `/geheim/x.ts` und EIO: beim Öffnen, beim Vorlesen, mitten im Lauf;
  weder Pfad noch Fehlertext in Log und Fehlern, die Klasse schon; Gegenprobe mit dem alten Log: rot).
- **N-2 Grenze ohne lesbare PTS.** Nur wenn an einer Grenze keine PTS lesbar ist, nimmt der Lauf für diese eine
  Grenze den Abstand der Indexzeiten zur letzten Grenze mit gelesener PTS (bzw. zum Anker), sofern die Zeit
  streng nach der vorigen liegt; sie wird nicht gemerkt, ein späterer Lauf liest wieder. Der Lauf geht weiter;
  das Segment an dieser Grenze kann ein GOP länger oder kürzer werden, die Schnitte danach treffen ihre Bilder
  wieder. Andere Bild-PID, nicht steigende Zeit, mehr als 2 s Abstand und ein Lesefehler beenden den Lauf
  weiter vor der Grenze. Test `TestRecordingBoundaryWithoutPTS` (Grenze 2 ohne PTS, Grenze 3 300 ms neben dem
  Index: Lauf bis zum Ende, Schnitte 4, 8, 12,3, 16, 20 s, Grenze 2 nicht gemerkt; Sprung um 5 s ab Grenze 3:
  Lauf endet davor; Gegenprobe mit dem alten Verhalten: rot, Lauf endet vor Grenze 2).
- **Kleines:** `scanAnchor` meldet ein Bild-PES ohne PTS als endgültig (`errPictureWithoutTime`, ein
  `errNoAnchor`); `cutTime` hört dann nach dem ersten Stück auf statt bis 1 MiB zu lesen. Jedes Stück wird
  weiter ab dem Einstiegspunkt geprüft: die Regel ist ein Stück (Tabellen und PES-Kopf liegen am
  Einstiegspunkt), höchstens 16, und ein vom Stückende geteiltes Paket wird so ganz gelesen; ein fortlaufender
  Leser hätte den Weg jedes Ankers geändert. Test `TestCutTimeStopsAtAPictureWithoutTime` (1 statt 16
  Lesungen; Gegenprobe: 16). `FuzzReadAnchor` prüft auch `scanAnchor(in, 0)`, den Weg von `cutTime` (nur die
  Saaten, kein Fuzzing-Lauf).

Geänderte bestehende Tests: keine der Bibliothek. Aus 5c angepasst (nur Typen, keine Prüfung): Die Attrappen
des Zubringers (`countingFeed`, `testRecording.feed`, `hangingReader`, drei Funktionsliterale in
`recording_run_test.go`) geben `FeedReader` statt `io.ReadCloser`, `hangingReader` hat dazu `ReadAt`.

**Bekannte Grenzen (Reste):**

- Die Startzeit eines Laufs auf einem langsamen Speicher ist nicht gemessen: bis zu 149 Lesungen zu 64 KiB an
  verschiedenen Stellen der Datei vor dem ersten Segment (kein Messauftrag; Abnahme auf dev).
- Ein direkter Sprung auf ein Segment, dessen Einstiegspunkt keine lesbare Bildzeit hat, scheitert weiter (kein
  Anker; nach `maxFailures` 409). Nur ein Lauf, der davor beginnt, kommt darüber hinweg.
- Zwei Läufe können dieselbe Grenze ohne lesbare Bildzeit um bis zu ein GOP verschieden schneiden: Die
  Ersatzzeit hängt an der letzten gelesenen Grenze des jeweiligen Laufs und wird nicht gemerkt (Nachprüfung
  der Reste, Hinweis H-a).
- Die Anfrage, die einen Lauf selbst vorbereitet, folgt beim Lesen nicht ihrem eigenen Kontext, nur dem Ende
  der Sitzung und dem des Dienstes: Hängt der Speicher, hängt diese eine Anfrage bis dahin.
- Eine Tonspur mit Audiodeskription trägt in DVB dieselbe Sprache wie der Hauptton; die Probe hält weder Titel
  noch Art der Spur, darum entscheidet bei gleicher Sprache die Reihenfolge der Tabelle.

**Belege der Reste** (im Käfig, nacheinander, Code-Stand `0532f4fb6`):
- `go build ./...` ohne Ausgabe.
- `go test -count=1 -p 2` für `transcode/...`, `recording/...`, `playback/...`, `api/...`: alle «ok»
  (`transcode` 77,6 s, `recording` 72,3 s, `playback` 4,7 s, `api` 54,3 s).
- `go test -count=1 -race` für `transcode/...` (81,6 s) und `recording/...` (241,8 s) grün.
- `go tool golangci-lint run` für `transcode`, `recording`, `playback`, `api`: «0 issues.».
- `task server:check:fast` Exit 0, 39 Pakete «ok».
- Kein Fuzzing über die Saaten hinaus, keine Messung, Vertrag unverändert.

**Offen für Marco (Korrekturrunde):**

- E-1 als Entscheid des Koordinators: Zeilensprung nur im Browser entflochten; die Apps zeigen ihn wie beim
  Fernsehen, auch in der Wandlung.
- W-2 als Entscheid des Koordinators: Schnittzeiten aus der PTS des Bilds am Einstiegspunkt, Grenzen aus dem
  Index.

**Belege der Korrekturrunde** (im Käfig, nacheinander, Code-Stand `7b92b79c8`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1 -p 2` für `transcode/...`, `recording/...`, `playback/...`, `live/...`, `api/...` und
  `./cmd/...`: alle «ok» (`transcode` 76,5 s, `recording` 71,8 s, `live` 39,0 s, `api` 55,6 s).
- `go test -count=1 -race` für `transcode/...`, `playback/...` und `recording/...` grün (81,0 s, 61,0 s,
  239,9 s).
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- `go tool golangci-lint run` für `transcode`, `playback`, `recording`, `live`, `api` und `cmd/slouchcat`:
  «0 issues.».
- Vertrag und erzeugter Client unverändert; `task web:check:fast` war nicht nötig. Kein Fuzzing über die Saaten
  hinaus, keine Messung.

### Bau: Paket 8 (Server): Statistik der Aufnahmen

Auf dem Zweig `claude/aufnahmen`, lokal, **nicht gepusht, nicht in `main`**, nicht auf dev eingespielt.
Paket 8 (Server-Teil) liefert den Abschnitt «Aufnahmen» der vorhandenen Statistik `getStats` (Konzept 32,
Abschnitt 16, DVR-019). Commits `57a860640` (Index), `91777a4cd` (Dienst), `2f96c55a2` (Vertrag, Handler).
Der Abschnitt in der Oberfläche (`StatsPage.tsx`) gehört zu Paket 6 und ist nicht gebaut.

- **Eine Funktion in `recording`** (`server/internal/recording/stats.go`, `Service.Stats(ctx, fromMs, toMs,
  loc)`), Abfragen in `server/queries/recordings/stats.sql`. `admin` fragt sie über die Schnittstelle
  `admin.RecordingStats` (`WithRecordings`, verdrahtet in `cmd/slouchcat/main.go`) und importiert
  `recordingq` nicht. Keine Abfrage berührt `items`, `media_files` oder `tracks`. Zeitraum und Zeitzone sind
  dieselben wie in den übrigen Abschnitten (`from`, `toMs`, `s.zone` aus `admin/stats.go`).
- **Bestand** (unabhängig vom Zeitraum):
  - Aufnahmen insgesamt und Speicherverbrauch: `recordings` im eingestellten Speicher, Zustände «Läuft»,
    «Abgeschlossen», «Unvollständig», «Abgebrochen» mit Daten; ohne «Fehlgeschlagen», «Datei fehlt», «wird
    gelöscht» und Merker «abgesagt» (`RecordingStatsStock`).
  - Frei und gesamt: `storage()` des Planers mit `s.space` (Weg von `recording/store`), nur bei Ordnerzustand
    «ok», sonst fehlen die Werte in der Antwort. `storageState` merkt sich dazu die Grösse.
  - Je Konto belegt zu Kontingent: `ListRecordingAccounts` und `ListRecordingUsage`, wie
    `listLiveRecordingAccounts` (Kennung und E-Mail).
  - Serienaufnahmen: Summe von `CountRecordingRulesByAccount`.
- **Verlauf** (Zeitraum `[jetzt − Tage, jetzt]`):
  - aus `recording_history` (Ende im Zeitraum, mit Ausgang): Tagesreihe nach Ausgang, Aufnahmezeit,
    Ausgänge mit Anteilen (Nenner ohne «Abgebrochen»), Wiedergabequote, beliebteste zehn Sender
    (`RecordingStatsEnded`, `RecordingStatsChannels`);
  - aus `recording_watch_time` (Viertelstunden, die im Zeitraum beginnen): Wiedergabezeit
    (`RecordingStatsPlayed`); aktive Konten aus beiden Quellen (`RecordingStatsActiveAccounts`).
  - Tagesreihe: je Kalendertag in der Zeitzone des Servers vom Tag des Beginns bis heute (Tage + 1
    Einträge). Gruppiert wird in SQL nach dem genauen Ende, der Tag in Go mit `.In(loc)` (seit den Resten
    aus der Prüfung; vorher nach der UTC-Viertelstunde wie `weekGrid`).
  - «Angesehen»: `played_ms > 0` und (`played_ms ≥ 120 000` oder `2 · played_ms ≥ duration_ms`), aus der
    Summe in der Verlaufszeile (alle Profile, bis heute, nach dem Löschen eingefroren).
- **Migration 00116** (`server/migrations/00116_recording_watch_time_quarter.sql`): Index auf
  `recording_watch_time (quarter, played_ms)` (deckend, seit den Resten aus der Prüfung), sonst liefen Wiedergabezeit und aktive Konten über die ganze Tabelle.
  Eingefrorener Stand `testdata/db/aufnahmen-8.sql` mit `frozenAufnahmen8CoversTheStage`, Test
  `TestMigration00116WatchTimeQuarter`.
- **Vertrag** 1.60.0, additiv: `Stats.recordings` (freiwillig) mit `StatsRecordings`,
  `StatsRecordingsStock`, `StatsRecordingsAccount`, `StatsRecordingsPeriod`, `StatsRecordingsDay`,
  `StatsRecordingsChannel`; kein Titel, kein Profil. `getStats` bleibt `admin` ohne `x-clients`.

**Tests:**
- `recording/stats_test.go`: fester Datensatz (jeder Endzustand, «Datei fehlt», «wird gelöscht», Merker,
  geplante, laufende, früherer Speicher, drei Konten, Sender gelöscht, Wiedergabe mehrerer Profile, Ränder
  der Zeiträume, Mitternacht in Zürich) mit jeder Kennzahl für 7, 30, 90 und 365 Tage
  (`TestStatsEveryValue`); `TestStatsDeletedRecording`, `TestStatsDeletedAccount`, `TestStatsEmpty` (mit und
  ohne Ordner), `TestStatsChannels` (zehn, Gleichstand, umbenannt, nur mit Daten),
  `TestStatsWatchedThreshold`, `TestStatsDaysInTheZone` (Sommerzeit), `TestStatsQueriesUseIndexes`
  (`EXPLAIN QUERY PLAN`).
- `admin/stats_recordings_test.go`: gleicher Zeitraum und gleiche Zone; mit Zeilen der Aufnahmen bleiben
  Titel, Profile, Geräte und Raster der Bibliothek gleich (16.5).
- `api/stats_recordings_test.go`: Schema ohne Titel und Profil, Antwort mit Nullen und mit Aufnahme ohne
  Titel und Profil.
- Nur ergänzt: `TestRecordingQueriesCarryTheRules` (`RecordingStatsStock` in der Liste ohne Profil),
  `frozenCoverage` um `aufnahmen-8.sql`. Kein bestehender Test geändert.

**Belege** (im Käfig, nacheinander, auf `2f96c55a2`):
- `go build ./...` ohne Ausgabe; `task gen` ohne Änderung.
- `go test -count=1` für `./internal/recording/...` (85,5 s), `./internal/admin/...` (33,6 s),
  `./internal/api/...` (55,9 s), `./internal/store/...` (175,1 s) und `./cmd/...`: alle «ok».
- `go test -count=1 -race ./internal/recording/... ./internal/admin/...` grün (229,9 s und 139,4 s).
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- `go tool golangci-lint run` für `recording`, `admin`, `api`, `model`, `store` und `cmd/slouchcat`:
  «0 issues.».
- `NODE_OPTIONS=--max-old-space-size=4096 task web:check:fast` grün (der erzeugte Client hat sich geändert).

**Bekannte Grenzen:**

- Der Bestand liest `recordings` ganz (`SCAN recordings`): Er zählt die Aufnahmen mit Daten, also fast die
  ganze Tabelle; ein Index hilft dort nicht. `ListRecordingUsage` (Verwaltung) liest sie ebenso.
- Wiedergabezeit und aktive Konten über die Wiedergabe kommen aus den Viertelstunden: je Profil und
  Viertelstunde auf 15 min gekappt, mit dem Profil gelöscht; eine Viertelstunde zählt nach ihrem Beginn.
- Frei und gesamt fehlen, wenn der Ordner nicht «ok» ist (auch bei «nur lesen»).
- Die Tagesreihe hat Tage + 1 Einträge, der erste und der letzte Tag sind angebrochen.
- Ein gelöschter und mit gleichem Namen neu angelegter Sender erscheint unter «beliebteste Sender» zweimal:
  einmal unter der neuen Kennung, einmal unter dem kopierten Namen.
- `getStats` ruft über `storage()` die Prüfung des Aufnahmeordners auf (wie andere Abfragen der
  Verwaltung). Auf einem langsamen Speicher wartet die Statistik darauf; kommt der Ordner dabei wieder auf
  «ok», stösst das den Durchgang der Löschliste an.
- «Abgebrochen ohne Daten» und «fremde Herkunft» ohne Verlaufszeile belegt Paket 4c (`history_test.go`),
  die Summe über mehrere Profile Paket 5b (`credit`); die Statistik prüft beides nicht noch einmal.

**Offen für Marco:**

- Wiedergabezeit: gelesen als «im Zeitraum gespielt» (Viertelstunden, 11.5), nicht als «gespielte Zeit der
  Aufnahmen, die im Zeitraum endeten» (Verlaufszeile). Grund: Nur die Quote ist in 16.3 ausdrücklich «bis
  heute», und «aktive Konten» braucht die Wiedergabe im Zeitraum.
- Erfolgsquote: geliefert als drei Anteile (abgeschlossen, unvollständig, fehlgeschlagen) am Nenner ohne
  «Abgebrochen», dazu die Zahl der abgebrochenen; keine zusammengefasste Zahl.
- Bestand nur im eingestellten Speicher (wie die Belegung der Konten); Aufnahmen eines früheren Speichers
  oder der Produktion auf einer Kopie zählen nicht.
- «Angesehen» verlangt gespielte Zeit über null (eine Aufnahme mit Dauer 0 ist sonst sofort angesehen).
- Speicherauslastung zeigt jedes Konto, auch ohne Aufnahmen und ohne Fernsehrecht (wie
  `listLiveRecordingAccounts`).
- Serienaufnahmen zählen im Testbetrieb auch die Regeln fremder Herkunft (wie die Kontenliste der
  Verwaltung; 6.7 schliesst nur Aufnahmen aus).
- Wiedergabezeit aus den Viertelstunden: gekappt auf 15 min je Profil und Viertelstunde, sinkt beim
  Löschen eines Profils.

#### Reste aus der Prüfung

Auftrag `.omc/handoffs/k32/brief-paket8-reste.md` (Urteil «bereit», sechs Punkte). Commit `31962b482`.

- **1, Plan-Test:** `TestStatsQueriesUseIndexes` verlangt je Abfrage des Verlaufs und der Wiedergabe die
  `SEARCH`-Zeile mit Indexname und Bereich (`ended_at>? AND ended_at<?`, `quarter>? AND quarter<?`) und
  verwirft jedes `SCAN` ausser dem Zwischenergebnis `SCAN (subquery…)`, auch unter Alias und mit `USING`.
  Kein voller Durchlauf gefunden.
- **2, Tag:** Der Test mit `Asia/Kathmandu`, `Asia/Kolkata` und einer festen Zone +5:37 (je 1 ms vor und
  genau auf Ortsmitternacht, dazu 5 min danach) zeigte: Der Rückfall für einen fehlenden Schlüssel allein
  genügt nicht. Bei +5:37 beginnt die UTC-Viertelstunde eines Endes kurz nach Mitternacht am Vortag, der
  Schlüssel fehlt also nicht, der Tag ist aber falsch (Gegenprobe rot). Darum gruppiert
  `RecordingStatsEnded` jetzt nach dem genauen Ende statt nach der Viertelstunde, und der Tag kommt aus
  dem Ende. Ein Tag ausserhalb der Reihe zählt nur in den Summen, nie still auf Tag 0
  (`TestStatsDaysAtMidnightOfOddZones`). Abweichung vom Vorschlag des Auftrags (Rückfall nur ohne
  Schlüssel); die Zahl der Gruppen ist höchstens die Zahl der Verlaufszeilen im Zeitraum.
- **3, Index:** Migration 00116 an Ort auf `(quarter, played_ms)`, `aufnahmen-8.sql` neu eingefroren
  (geändert: der Index, der Zeitstempel der Migration, die Reihenfolge der drei Zeilen der gespielten
  Zeit). `TestMigration00116WatchTimeQuarter` und `frozenAufnahmen8CoversTheStage` prüfen die Spalten; der
  Plan-Test verlangt `USING COVERING INDEX` für die Summe und für die aktiven Konten.
- **4, Vertrag:** Satz in `StatsRecordingsAccount.usedBytes`: zählt wie das Kontingent und kann in der
  Summe über `bytes` des Bestands liegen.
- **5, letzter Tag:** `api/stats_recordings_test.go` setzt die Zone `Asia/Kathmandu` und verlangt deren
  Ortsdatum (vor oder nach der Anfrage gelesen, falls sie über Mitternacht geht).
- **6, Doku:** siehe «Bekannte Grenzen» und «Offen für Marco» oben.

**Belege der Reste** (im Käfig, nacheinander, auf `31962b482`):
- `go build ./...` ohne Ausgabe; `task gen` danach ohne Änderung.
- `go test -count=1 ./internal/recording/... ./internal/admin/... ./internal/api/... ./internal/store/...`:
  alle «ok» (`recording` 84,3 s, `admin` 33,1 s, `api` 58,4 s, `store` 182,4 s).
- `go tool golangci-lint run` für `recording`, `api` und `store`: «0 issues.».
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- `NODE_OPTIONS=--max-old-space-size=4096 task web:check:fast` grün (Beschreibung im erzeugten Client).
- Gegenprobe zu Punkt 2: mit der Gruppierung nach Viertelstunde und dem Rückfall nur ohne Schlüssel war
  `TestStatsDaysAtMidnightOfOddZones/+05:37` rot (alle drei Enden auf dem 14. Dezember).
- Geändert sind nur Tests aus Paket 8: `TestStatsQueriesUseIndexes` (geschärft), `TestStatsRecordingsSection`
  (Ortsdatum), `TestMigration00116WatchTimeQuarter` und `frozenAufnahmen8CoversTheStage` (Spalten des
  Index); neu `TestStatsDaysAtMidnightOfOddZones`.

### Nachweise zu Abschnitt 18 (Nachtrag)

Eine Suche in den Testkörpern fand für sieben Kriterien aus Abschnitt 18 von Konzept 32 keinen oder nur
einen halben Nachweis. Sie haben jetzt je einen benannten Test; jeder nennt sein Kriterium im Kommentar
und war in einer Gegenprobe rot.

| Vorgabe | Kriterium | Test | Datei |
|---|---|---|---|
| DVR-003 | Regel steht nach Neustart | `TestRuleSurvivesRestart` | `server/internal/recording/rules_test.go` |
| DVR-007 | Während der Aufnahme läuft kein ffmpeg (Laufzeit: die Aufnahme startet keine Wandlung; das Umpacken einer HLS-Quelle in fMP4 gehört zum Empfang, läuft wie für Zuschauer nach 6.3 und ist nicht Teil dieses Nachweises, weil der Prüfstand nur MPEG-TS liefert) | `TestRecordingStartsNoTranscoder` | `server/internal/live/recording_e2e_test.go` |
| DVR-007 | Während der Aufnahme läuft kein ffmpeg (nur direkte Importe des Schreibpfads; `live/convert.go` importiert `transcode` für die Zuschauer) | `TestRecordingWritePathImportsNoTranscoder` | `server/internal/recording/writepath_test.go` |
| DVR-007 | Keine Operation und keine Einstellung für Qualität oder Komprimierung (Namen und `enum`-Werte; ohne «level», das den Füllstand des Kontingents nennt) | `TestRecordingContractHasNoQualityKnob` | `server/internal/api/contract_recording_quality_test.go` |
| DVR-010 | Keine Hardlinks: Die Dateien sind eigene Dateien | `TestWriterThreeAccountsOneChannel` (ergänzt) | `server/internal/recording/writer_test.go` |
| DVR-010 | Keine Hardlinks: Die Dateien sind eigene Dateien | `TestRecordingThreeAccountsOneConnection` (ergänzt) | `server/internal/live/recording_e2e_test.go` |
| DVR-011 | Zwei überlappende Fenster auf einem Sender | `TestWriterOverlappingWindowsOneChannel` | `server/internal/recording/writer_test.go` |
| DVR-011 | Zwei überlappende Fenster auf zwei Sendern | `TestWriterOverlappingWindowsTwoChannels` | `server/internal/recording/writer_test.go` |
| DVR-012 | Beim Start des Servers endet keine Aufnahme mit `channel_gone`, bevor die Sender geladen sind | `TestPlannerWaitsUntilTheChannelsAreLoaded` | `server/internal/recording/planner_test.go` |
| DVR-012 | (dasselbe, die Auskunft des Fernsehens) | `TestChannelsLoaded` | `server/internal/live/recordchannel_test.go` |
| DVR-019 | Aufnehmen ohne Zuschauer schreibt keine Schauzeit | `TestRecordingWritesNoWatchTime` | `server/internal/live/recording_e2e_test.go` |

DVR-004 «Dieselbe Serie auf einem anderen Sender wird nicht geplant» ist schon durch
`TestRulePlansEachEpisodeOnce` belegt (Folge auf dem zweiten Sender, `server/internal/recording/rules_test.go`).

**Absicherung im Code (DVR-012, Abschnitt 5.4).** Bisher sicherte nur die Reihenfolge in
`cmd/slouchcat/main.go` (`liveSvc.Start` vor `recordingSvc.StartRecording`), dass keine Aufnahme mit
`channel_gone` endet, bevor das Fernsehen seine Sender geladen hat. Jetzt sagt die schmale Schnittstelle der
Aufnahmen zum Fernsehen (`recording.Live`) mit `ChannelsLoaded()`, ob die Sender geladen sind
(`live.Service` liest `loaded`, gesetzt in `Start`). Solange nicht, gilt im Planer «Sender nicht gefunden»
als noch nicht entscheidbar: Beim Beginn (`attempt`) und beim Fortsetzen (`resume`) behält die Aufnahme
ihren Zustand und wird nach 10 s wieder versucht, ohne Endzustand und ohne Meldung. Die übrigen Stellen,
die nach dem Sender fragen, machen daraus nichts Endgültiges und bleiben unverändert: die Serienregel
plant vor dem Laden nichts und wird beim nächsten Lauf der Programmdaten wieder angewendet (`applyRule`),
die Liste der Regeln zeigt «Sender fehlt» nur als Anzeige (`Rules`), Bestellungen antworten 404
(`Create`, `CreateRule`), und der Schreiber bekommt vor dem Laden von `OpenTap` «noch nicht bereit», was
er wie «kein Platz» behandelt (der Planer fragt ihn vor dem Laden aber gar nicht mehr).

**Belege** (im Käfig, nacheinander, auf `b00919f74`):
- `go build ./...` ohne Fehler.
- `go test -count=1 ./internal/recording/... ./internal/live/... ./internal/api/...`: alle «ok»
  (`recording` 104,3 s, `live` 56,9 s, `api` 55,7 s).
- `go test -count=1 -race ./internal/recording/...` «ok» (261,4 s); `go test -count=1 -race -run
  'TestRecording|TestChannelsLoaded' ./internal/live/...` «ok» (81,6 s).
- `go tool golangci-lint run ./internal/recording/... ./internal/live/... ./internal/api/...`: «0 issues.».
- `task server:check:fast` grün (`live/TestConversionStartsBeforeTheRingTrims` nicht gewackelt).
- Vorhandene Tests sind unverändert, ausser den zwei ergänzten Zusicherungen zu DVR-010. Am Prüfstand
  geändert: `NewPipedEnv` nimmt Optionen des Dienstes, `PipedEnv` hat `WatchCodecs` und `SetFormats`
  (`live/export_test.go`), `newRecEnvWith` neben `newRecEnv`, die Attrappe `fakeLive` kennt «nicht
  geladen».

### Lokaler Lauf `task ci` (20. Dezember 2026, auf Marcos Wort)

Der erste volle Lauf des Zweigs, in seinen Teilen nacheinander im Käfig (24 Kerne, Deckel rund 14,5 GB),
Stand `713d3e3b9`, der Server-Teil nach der Korrektur auf `0ffaeade4`, e2e nach der Korrektur auf
`da48781d1`. Jeder Teil ist grün gelaufen. Nichts gepusht, kein Pull Request.

| Teil | Ergebnis |
|---|---|
| `ci:workflows` | grün (133 s) |
| `ci:server` | erster Lauf rot in `server:lint`, nach `0ffaeade4` grün: Lint, `govulncheck` (0 betroffen), 63 Pakete unter `-race`, 0 FAIL (1540 s) |
| `ci:relay` | grün (4 s) |
| `ci:android` | grün (375 s, `--no-daemon`) |
| `ci:web` | erster Lauf vom Käfig beendet (24 Vitest-Worker bei 11,1 GB Deckel, `oom-kill`); auf 12 Kernen grün: 251 Dateien, 2853 Tests (200 s) |
| `ci:storybook` | grün, 609 Tests (137 s, 4 Worker) |
| `build` | grün |
| `ci:e2e:parallel` | erster Lauf 928 von 929 (rot einmal `e2e/admin-tv-channels.spec.ts:166` in Firefox); nach `da48781d1` grün: 2 Shards, 476 und 453 Tests, 929 von 929 (1626 s) |

- **Befund, behoben (`0ffaeade4`):** Der Analyzer `itemsaccess` (Regel 2) meldete in
  `server/internal/api/recording_match_review_test.go` (Paket 5a) SQL auf `items` und `media_files`. Der Test
  ändert und zählt die Zeilen jetzt über zwei Helfer des Prüfgerüsts (`vistest.Fixture.SetTMDBID`,
  `LibraryRows`); seine Aussage ist dieselbe. Der Befund blieb im Bau unbemerkt, weil
  `task server:check:fast` nur `go vet` und `go test` fährt und die Pakete `golangci-lint` einzeln riefen,
  nie `itemsaccess`.
- **Wackler, behoben (`da48781d1`):** `e2e/admin-tv-channels.spec.ts:166` («the channel list: search, one
  Tab stop, …», Firefox) war im vollen Lauf einmal rot: Der Fokus stand auf dem Schalter der Zeile 005 statt
  auf ihrem Kästchen. Ursache aus dem Trace: Nach einer Sammelaktion lädt die Seite die Listen neu und setzt
  erst dann einen verlorenen Fokus auf eine Zeile zurück (`useChannelBulk.ts`, `refresh`;
  `rowFocus.ts`, `refocusAfterListAction`). Der Test wartete nur auf die Meldung und rief dann `resetFocus`;
  unter Last kam die Rückgabe der Seite danach, das erste Tab von `toBox` ging vom Kästchen zum Schalter, und
  `Home` und die Pfeile behielten die Spalte. Kein Fehler des Produkts und nichts von diesem Zweig: Test und
  Code stehen so in `main`. Der Test wartet jetzt nach jeder der drei Sammelaktionen, bis der Fokus in der
  Liste liegt (`focusBackInList`); kein längeres Timeout, keine Wiederholung, nichts abgeschwächt.
  Nachgestellt auf zwei Kernen (`taskset -c 4-5`, `--repeat-each=20`): vorher 3 von 20 rot, nachher 20 von 20
  grün; ganzer Spec in Chromium und Firefox 36 grün; ganze Suite danach 929 von 929. Unabhängig geprüft:
  «bereit».
- **Aus der Prüfung, nicht behoben (steht so in `main`, eigener Schritt):** `expectNoFocusTrap`
  (`web/e2e/keyboard.ts`) wertet «Fokus auf `body`» als Ende der Seite. Direkt nach `resetFocus` liegt der
  Fokus auf `body`, der Helfer kehrt also ohne ein Tab zurück: An 29 Stellen der Specs (`resetFocus(page)`
  unmittelbar vor `expectNoFocusTrap(page)`) findet die Prüfung «keine Fokusfalle» aus Regel 8 nicht statt.
  Wird das behoben, braucht `e2e/admin-tv-groups.spec.ts:274-282` dasselbe Warten wie oben (das Löschen einer
  Zeile gibt den Fokus ebenfalls spät zurück).

### Mockup V3 und Entscheide zu den Oberflächen (20. Dezember 2026)

Marco hat am 20. Dezember 2026 das freigegebene Mockup aus dem Auftrag geliefert
(`SlouchCat_DVR_Mockups_V3.html`, SHA-256 `2f8b31875d436419872ceb539dfdc80e49e83123f232ecdb3dc5387733487cf1`).
Damit ist der offene Punkt O-1 erledigt. Die Datei enthält echte Cover und liegt darum nur lokal unter
`~/.local/share/slouchcat-design/mockups/32-aufnahmen/`; im Arbeitsbaum zeigt ein Link darauf, den Git auslässt
(`docs/planning/mockups/32-aufnahmen/NOTIZEN.md`). 122 Bildschirmfotos aller Ansichten (Web, Handy, Android
TV, vier Vorschau-Profile) liegen lokal unter `~/.local/share/slouchcat-design/out/k32-mockup-v3/`.

Das Mockup wurde gegen Konzept, Auftrag und den gebauten Vertrag abgeglichen (27 Abweichungen, Lücken je
Plattform). Acht echte Weichen hat Marco per Rückfrage entschieden; sie stehen im Konzept in Abschnitt 14.10
und im Entscheidungsprotokoll (Nachtrag zu Frage 41):

| Nr. | Entscheid |
|---|---|
| E-M1 | Programmführer: Klick und Enter öffnen eine Auswahl, «Schauen» ist vorgewählt (gegen die Empfehlung gewählt) |
| E-M2 | Handy und TV: «Fernsehen» wie im Mockup ohne Live-Bild; Live startet erst mit der Wahl eines Senders (gegen die Empfehlung gewählt) |
| E-M3 | Aufnahmen: Filter «Alle», «Filme», «Serien», «Sendungen» und Suche |
| E-M4 | Senderzeile: Stern zuerst, dann Aufnahmeknopf |
| E-M5 | Planen bei erreichtem Kontingent bleibt erlaubt, mit Warnung (wie gebaut) |
| E-M6 | Löschen und Korrigieren nur je Folge |
| E-M7 | Statistik der Aufnahmen nur im Web |
| E-M8 | Ohne Metadaten-Treffer eine Ersatzkarte ohne Foto, kein Bild aus dem Video |

Folgen: Die Oberflächen brauchen sechs additive Ergänzungen am Vertrag (V-1 bis V-6, Konzept 13.4, **gebaut mit
Paket 6, Schritt A**, Unterabschnitt unten); E-M1 und E-M2 ändern bestehendes Verhalten und damit vorhandene Tests des Programmführers und der
zwei Fernsehseiten der Apps (Liste in Konzept 20.2).

Stand der Arbeit:

- Die Prüfung der Nachführung des Konzepts (`4a6447339`) ist abgeschlossen; ihre Befunde sind behoben
  (`21e9ffd1e`, `ea3a29dbd`).
- Die Ergänzung zum Mockup ist fertig: die Zustände, die V3 nicht zeigt, und die geänderten Punkte für Web, Handy
  und TV, 98 Ansichten unter 130 Adressen, ohne echte Bilder (nur gezeichnete Ersatzkarten und erfundene Namen).
  Sie wurde in drei Runden unabhängig geprüft (Gestaltung und gemessene Prüfung im Browser) und liegt im
  Repository unter `docs/planning/mockups/32-aufnahmen/ergaenzung/` (`61cf8f994`).
- Marco hat die Ergänzung am 20. Dezember 2026 freigegeben, samt den Vorschlägen zur Bedienung aus Konzept 21.5,
  und ihre 13 Weichen entschieden (Konzept 14.10, Entscheidungsprotokoll, Nachtrag zu Frage 41; Tabelle unten).
  Dazu hat er die Vertragsergänzung V-6 bestätigt (`canEdit` an den Kennzeichen des Programmführers).
- Am Abend hat Marco E-M22 entschieden (Tabelle unten) und für die Oberflächen das Herauslösen gemeinsamer
  Bausteine statt Kopien gewählt.
- Bauauftrag für die Pakete 6 und 7 am 20. Dezember 2026 erteilt, Bau lokal auf dem Zweig `claude/aufnahmen`
  (ohne Push, Pull Request, `task ci` und dev); Stand je Schritt in den Unterabschnitten «Bau: Paket 6 …».
  Paket 9, Merge und Tag bleiben ohne sein Wort verboten.

| Nr. | Entscheid |
|---|---|
| E-M9 | Programmführer ohne Aufnahmeordner: Enter schaut direkt, keine Auswahl; der Führer bleibt in allen Clients, wie er ist |
| E-M10 | Einzelheiten einer Aufnahme ohne Altersfreigabe im Kopf, wie die Bibliothek |
| E-M11 | «Serie aufnehmen» an einer laufenden Sendung nimmt auch die laufende Folge auf (gegen die Empfehlung gewählt); zwei Aufrufe des Clients, halber Erfolg mit Meldung; Web, Handy und TV |
| E-M12 | Handy ab 700 dp: Leiste des Fernsehens als Seitenspalte |
| E-M13 | Handy: Kurzzeile über der Senderliste führt zum Aufnahmebereich darunter |
| E-M14 | Handy: Live-Bild nach der Senderwahl über der Liste, die Leiste bleibt |
| E-M15 | TV, «Aufnahmen»: Reihen in der Reihenfolge des Aufnahmebereichs, keine Reiter |
| E-M16 | TV, Senderzeile: «Rechts» geht zum Stern und zu «Aufnehmen», nicht mehr zum Programmführer |
| E-M17 | TV, Fernsehen in zwei Seiten: Liste mit Leiste, Live-Bild ohne |
| E-M18 | TV: Zurück aus dem Fernsehen führt zu Start wie in der Shell |
| E-M19 | TV, Programmführer: Knopf «Aufnahmen» im Kopf, Hoch aus der ersten Zeile |
| E-M20 | TV, Live-Bild: Knopf «Aufnehmen» im Kopf der Senderliste über dem Bild; Aufnahmetaste wirkt weiter |
| E-M21 | TV: Aktionen über Menütaste oder langes OK, dazu die Seite der Folge; sichtbarer Hinweis auf das Menü |
| E-M22 | TV, «Aufnahmen»: nur die vier Filter, keine Suche (Suche in Web und Handy) |

#### Bau: Paket 6, Schritt A (Vertrag)

Gebaut am 20. Dezember 2026 auf `claude/aufnahmen`, nur lokal (kein Push, kein Pull Request, kein `task ci`,
nichts auf dev). Die Ergänzungen V-1 bis V-6 und das Meldungsziel L-1 stehen mit den endgültigen Namen im Konzept,
Abschnitt 13.4; der Vertrag bleibt 1.60.0 und ist nur additiv gewachsen.

| Commit | Inhalt |
|---|---|
| `75db5c65f` | Dienst und Abfragen: Suche und Filter in `view=library` (`FindRecordings`, `LibraryMatches`, Abfrage `ListVisibleLibraryRecordings` mit den Regeln 9.2, 9.3, 9.5), `createdByProfile`, `seriesKey` an der Regel, `canEdit` an den Kennzeichen, `running` im Bestand; Tests |
| `d54af10da` | Vertrag (`api/openapi.yaml`), erzeugter Code aus `task gen`, Handler, Vertragstests (`recording_supplement_test.go`) |
| `17f3e42d9` | L-1: Meldungen führen nach `/tv/recordings` |

Belege (Stufe 1, je Befehl im Käfig):

- `go test ./internal/recording/... ./internal/model/... -count=1`: `ok recording 90.891s`, `ok recording/store`, `ok model`;
  darunter `TestLibrarySearchKeepsTheRules`, `TestLibrarySearchGroups`, `TestLibrarySearchLiteralAndPages`,
  `TestLibrarySearchRefusals`, `TestRecordingSupplementFields`, `TestRuleRecordsAgainAfterAnInstantEpisode` (E-M11)
  und der Wächter `TestRecordingQueriesCarryTheRules`.
- `go test ./internal/api/ -count=1`: `ok api 53.489s` (mit `TestContractCoversEveryOperation`,
  `TestXClientsCompatibility`, `TestRecordingContractHasNoQualityKnob` und den neuen
  `TestRecordingSupplementFields`, `TestRecordingSearchThroughTheContract`, `TestStatsRecordingsRunning`).
- `go test ./internal/notify/ -count=1`: `ok notify 6.667s` (mit `TestRecordingProblemLinksToTheRecordings`).
- `go tool golangci-lint run` für `recording`, `model`, `store/recordingq`, `api`, `notify`: je `0 issues.`
- `go run ./tools/itemsaccess/cmd/itemsaccess ./...`: Ausgang 0.
- `task server:check:fast`: `go vet` grün, 38 Pakete `ok`; einmal rot `TestChannelProgrammesWithEpisodes` in
  `internal/live` (von diesem Schritt nicht berührt), danach allein mit `-count=5` und als ganzes Paket grün
  (`ok live 54.981s`).
- `task web:check:fast`: Ausgang 0 (eslint, stylelint, `tsc` für beide Projekte, `i18n: 22 language files, no errors`).

Zwei bestehende Tests wurden angepasst, weil sie die neuen Werte vollständig vergleichen: die Zahl der Abfragen mit
Regeln im Wächter (10 auf 11) und der erwartete Bestand in `TestStatsEveryValue` (`Running: 1`). Abweichend vom
Auftrag antworten `q` und `media` an falscher Stelle mit 422 `validation_failed` (wie `series`), nicht mit 400.

**Korrekturrunde** (20. Dezember 2026, nach der Prüfung von `61911b012` durch zwei Prüfer, Code und Sicherheit,
ohne kritischen Befund):

| Commit | Inhalt |
|---|---|
| `91146d1ab` | W-1: `media` ordnet eine Gruppe nach den Metadaten, die ihr Eintrag zeigt (eigener Treffer der Kopf-Folge, sonst jüngste sichtbare Folge mit Treffer; Regel `borrowsGroupMeta` an einer Stelle). N-1/H-1: `searched` einmal je Zeile, die Suchabfrage liest nur Kennung, Titel und Art, die Zeilen der Seite kommen über die neue `ListVisibleLibraryRecordingsByID` (Wächter jetzt 12 Abfragen mit Regeln). H-3: Helfer `canEditRule`. H-4: `ListRecordings` entfernt, zwei Tests auf `FindRecordings`. Tests für die Lücken (Folgenzahl unter Suche, Heimnetz einzeln, Altersgrenze des Kontos, Seitenlauf über Verborgenes, Blättern mit `media` über Gruppen, Cursor der ungefilterten Liste mit Filter) |
| `465382f01` | N-2/H-6: Zugriffslog ersetzt `q` nur für `GET /live/recordings` durch `[redacted]`. Texte von `media` (W-1) und `cursor` (H-2) im Vertrag; erzeugter Code nur in Beschreibungen |

Belege: `go test ./internal/recording/... ./internal/model/... -count=1` `ok recording 91.192s`;
`go test ./internal/api/ -count=1` `ok api 53.420s` (mit `TestRequestLogHidesTheSearchOfTheRecordings`);
`go tool golangci-lint run` für `recording`, `api`, `store/recordingq` `0 issues.`; `itemsaccess` Ausgang 0;
`task web:check:fast` Ausgang 0. H-7 (Akzente: «Munchen» findet «München» nicht) bleibt wie der übrige
Textvergleich; für Marco notiert.

Nachbesserung nach der Nachprüfung (Urteil freigegeben): Bei gleicher Sendezeit zweier Folgen mit Treffer wählte
`CountVisibleGroupEpisodes` die Folge nach einem Textvergleich mit nicht aufgefüllter Zeilen-ID (`":9" > ":10"`),
die Suche nach der Zahl; jetzt sind beide Teile auf 20 Stellen aufgefüllt (`TestLibraryKindOfAGroupOnATie`, vor
der Korrektur rot: `kind movie: entry … shows metadata of kind "show"`). Verschwinden die Zeilen einer Seite
zwischen den zwei Abfragen der Suche, trägt die Seite trotzdem den Cursor (Stelle aus der ersten Abfrage;
`TestLibrarySearchPageLeadsOnWhenItsRowsWent`). Belege: `go test ./internal/recording/... -count=1`
`ok recording 91.266s`; `go tool golangci-lint run ./internal/recording/... ./internal/store/recordingq/...`
`0 issues.`; `itemsaccess` Ausgang 0.

#### Bau: Paket 6, Schritt B1 (Web: Grundlagen)

Gebaut am 20. Dezember 2026 auf `claude/aufnahmen`, nur lokal (kein Push, kein Pull Request, kein `task ci`,
nichts auf dev). Auftrag: `.omc/handoffs/k32/brief-paket6b-web.md`, Zeile «B1 Grundlagen».

| Commit | Inhalt |
|---|---|
| `d92417332` | N-2: Hook `useSearchText` in `web/src/lib` (Suchtext folgt der Adresse, verzögert; ein selbst geschriebener Wert wird nicht zurückgenommen). Darauf umgestellt: `CollectionsPage`, `SearchPage`, `RadioPage` und zusätzlich `WishSearchPage` (eine vierte Kopie derselben Art, im Auftrag nicht genannt) |
| `64ad39247` | N-8: Zeichen `record` (gefüllter Punkt im Ring) und `clock` (für «Geplant») in `ui/Icon.tsx`. N-7: Baustein `SkipLink` in `web/src/ui` mit der Klasse des Sprunglinks, `AppLayout` nutzt ihn. N-6: `StorageMeter` auch aus `@/ui`, die Download-Seite nimmt ihn von dort. `ChoiceChips` mit `variant="tabs"` (Aussehen der `Tabs`) und Zahl je Wahl. Stories, Tests, Bildschirmfoto-Referenzen |
| `3765e2002` | Route `/tv/recordings` (unter dem App-Kopf; `view`, für «Fertig» `media` und `q` in der Adresse), Routertest gegen `/tv/$channelId`; Abfragen `['live','recordings',view,filter]` (Cursor, `useInfiniteQuery`), `['live','recordingRules']`, `['live','recordingStorage']`; Seite `RecordingsPage` mit Rückweg «Fernsehen» über dem h1, «Programmführer», vier Reitern mit Zahlen und den Zuständen Laden, Fehler mit «Erneut versuchen», leer je Reiter, leer nach Filter, 404 (ohne Fernsehrecht); Navigationseintrag «Aufnahmen» nach «Fernsehen» nur mit Fernsehrecht und Aufnahmeordner ≠ `unset`, «Fernsehen» dort nicht markiert; neue Fehlercodes und Feldcodes; Texte `de`, `en`, `de-DE`; Vitest und Playwright-Tastaturtest `e2e/tv-recordings.spec.ts` |

Belege (Stufe 1, je Befehl im Käfig, einer nach dem anderen):

- `vitest run` der vier umgestellten Seiten und des Hooks: `Test Files 5 passed`, `Tests 41 passed`.
- `task web:check:fast` je Commit: Ausgang 0 (eslint, stylelint, Prettier, `tsc` für beide Projekte,
  `vitest related`: zuletzt `Test Files 123 passed`, `Tests 1652 passed`; `i18n: 22 language files, no errors`).
- `task web:storybook:update -- -g "ui-icon--all|ui-choicechips--tabs|ui-skiplink--focused"` für die neuen und
  geänderten Stories (die alte Referenz von `ui-icon--all` gelöscht und neu geschrieben, weil die zwei neuen
  Zeichen unter der Schwelle von 0,1 % lagen), danach `task storybook:test`: `612 passed`.
- `task e2e:quick -- e2e/tv-recordings.spec.ts` mit `E2E_PORT=8497`: `1 passed`.
- `task e2e:quick -- e2e/tv.spec.ts` mit `E2E_PORT=8497` (Navigation berührt): `5 passed`.
- Ansicht bei 390, 768 und 1440 Pixeln Breite: ein Wegwerf-Spec über den e2e-Server (angemeldet; `sc-shot` kennt
  keine Sitzung), Bilder nur lokal im Scratchpad, kein waagrechter Überlauf (`overflow 0` in allen drei Breiten).

Nicht in B1 (folgt im genannten Schritt): die Routen `/tv/recordings/$recordingId`, die Serie und
`/tv/recordings/$recordingId/play` (B5 und B7, sie haben in B1 noch keine echte Seite), der Speicherbalken im Kopf und
das Kartenraster der Reiter mit Filter und Suche (B4), die Texte unter `admin.tv.recordings.*` und
`admin.stats.recordings.*` (B8, B9). Eigene Entscheide: Reiter als `ChoiceChips` im Aussehen der vorhandenen
`Tabs` (Fläche und Akzentring, Zahl im Abzeichen) statt des Unterstrichs der Ergänzung; Reiterwechsel ersetzt den
Eintrag im Verlauf wie «Meine Wünsche»; ein Suchtext unter zwei Zeichen geht nicht an den Server.

#### Bau: Paket 6, Schritt B2 (Web: Fernsehen)

Gebaut am 20. Dezember 2026 auf `claude/aufnahmen`, nur lokal (kein Push, kein Pull Request, kein `task ci`,
nichts auf dev). Auftrag: `.omc/handoffs/k32/brief-paket6b-web.md`, Zeile «B2», mit dem Umfang aus der Nachricht des
Koordinators (Sofortaufnahme samt Wahl der Dauer, Zustand ohne Aufnahmeordner, N-3).

| Commit | Inhalt |
|---|---|
| `3aa81ef78` | N-11: `Choices` (Auswahl mit einem Satz je Wahl) aus der Senderliste der Verwaltung nach `web/src/ui`, über `@/ui/aria`; die Verwaltung nimmt es von dort, `GroupCheck` bleibt bei ihr. Zeichen `stop`. `StorageMeter` mit den Tönen `warning` und `danger`. Stories, Test, Bildschirmfoto-Referenzen |
| `fe4670ba2` | `/tv` mit Aufnahmeordner: Bereich «Aufnahmen» neben der Senderliste (unter 1100 px darunter, im Dokument nach der Liste) mit Speicher des Kontos (fast voll, erreicht, «Aufnahmeordner nicht verfügbar»), «Läuft gerade» (Beenden nur mit `canEdit`, «Erstellt von», später Beginn), «Geplant» (Wartende zuerst, mit Grund), höchstens zwei «Serienaufnahmen», drei Karten «Zuletzt aufgenommen» (N-3, Ersatzkarte ohne Poster nach E-M8); je Block leer, laden, Fehler mit «Erneut versuchen»; Sprunglink «Zu den Aufnahmen». In jeder Zeile nach dem Stern «Aufnehmen», «Aufnahme beenden» oder «Aufnahme öffnen» ohne eigenen Tab-Halt (E-M4, W6), dazu «Aufnahme läuft» oder «Wartend» in Worten. Dialog «Sendung aufnehmen» (Sofortaufnahme; ohne Programmdaten Dauer 30 bis 180 Min.; «Serie aufnehmen» nach E-M11 mit Meldung des halben Erfolgs; Warnung bei erreichtem Kontingent nach E-M5), Rückfrage «Aufnahme beenden?». Ohne Aufnahmeordner oder wenn der Speicher nicht lesbar ist, bleibt die Seite wie bisher. Texte `de`, `en`, `de-DE`; Vitest, Playwright-Tastaturtest `e2e/tv-recordings-area.spec.ts` |

Belege (Stufe 1, je Befehl im Käfig, einer nach dem anderen):

- `tsc -p . --noEmit`: ohne Ausgabe.
- `vitest run` von `RecordingsArea.test.tsx` (10), `RecordDialog.test.tsx` (9), `recordingText.test.ts` (4),
  `ui/Choices.test.tsx` (3), dazu alle Tests unter `features/livetv` und `features/admin/livetv` unverändert:
  zuletzt alle grün (`Test Files 35 passed`, `Tests 401 passed` vor den neuen Tests).
- `task web:check:fast` vor dem ersten Commit: Ausgang 0, `Test Files 261 passed`, `Tests 2909 passed`,
  `i18n: 22 language files, no errors`; vor dem zweiten Commit: Ausgang 0, `Test Files 112 passed`,
  `Tests 1578 passed`.
- `task web:storybook:update -- -g "ui-icon--all|ui-choices--|ui-storagemeter--warning|ui-storagemeter--reached"`
  (alte Referenz von `ui-icon--all` vorher gelöscht): `6 passed`; danach `task storybook:test`: `617 passed`.
- `task e2e:quick -- e2e/tv-recordings-area.spec.ts e2e/tv.spec.ts e2e/tv-channel.spec.ts` mit `E2E_PORT=8497`:
  `14 passed`; `e2e/tv-recordings.spec.ts` (B1) ebenfalls grün. `tv.spec.ts` und `tv-channel.spec.ts` sind
  unverändert (der e2e-Server hat keinen Aufnahmeordner, die Seite bleibt dort wie bisher).
- Ansicht bei 390, 768 und 1440 Pixeln Breite (Wegwerf-Spec über den e2e-Server mit nachgestellten Antworten der
  Aufnahmen; Bilder nur im Scratchpad): kein waagrechter Überlauf. Danach korrigiert: Ersatzkarte (Abzeichen
  überdeckten den Sender), Hinweis «Aufnahme läuft» in einer schmalen Liste unter den Namen, Kartenraster ab
  `--sc-size-poster-sm`, Kopf des Dialogs ohne leeren Platz für ein fehlendes Logo.

Nicht in B2 (folgt im genannten Schritt): Verweise der Karten auf die Detailseite und «Aufnahme öffnen» dorthin (B5;
bis dahin führt «Aufnahme öffnen» auf den Reiter «Läuft gerade» oder «Geplant»), «Von Beginn ansehen» (B7), das Menü
«…» der geplanten Zeilen mit dem Dialog «Geplante Aufnahme» (B4), «Aufnahme programmieren» aus dem Programmführer und
«Metadaten korrigieren» (B6). Eigene Entscheide: `Choices` schon in B2 nach `web/src/ui` (der Dialog braucht es);
Wahl im Dialog im Aussehen von `Choices` (Liste mit Satz) statt der Karten des Mockups; ein nicht lesbarer Speicher
blendet den Bereich aus wie `unset`; Bruchstelle der zwei Spalten bei 1100 px; nach «Beenden» aus dem Bereich geht
der Fokus auf «Alle» von «Läuft gerade».

**Korrekturrunde** (20. Dezember 2026, nach Code-Review, Design-Prüfung und QA zu B1/B2):

| Commit | Inhalt |
|---|---|
| `85916e6f9` | Code-Review W-1, W-2, H-1 bis H-9, H-12, H-13: feste Baumform auf `/tv` (die Senderliste bleibt dasselbe Element, wenn der Speicher nach den Kanälen antwortet oder der Ordner kommt oder geht; Vitest vor der Korrektur rot: `expect(element).toBeInTheDocument()`), `invalidateAfterChange` ohne `await` nach Bestellen und Beenden, Meldung in einer immer vorhandenen Live-Region, «Aufnahme absagen» bei wartenden, `aria-label` «Beenden: Titel», gescheitertes Neulesen behält den Inhalt, 422 `minutes` `not_allowed` bestellt einmal ohne Dauer, ein Doppelklick ein POST, Fehler nach «Abbrechen» als Meldung, 409 Kontingent liest den Speicher neu, Neulesen zur nächsten Fenstergrenze (mindestens 15 s) und bei Rückkehr ins Fenster, Speicherabfrage nur mit Fernsehrecht, Schritt «Zurück» im Tastaturtest |
| `2c772e1d5` | Design A3 und H-5: `ChoiceChips variant="tabs"` scrollt in einer Zeile wie `Tabs`, Fokus ins Bild; `StorageMeter` mit `legend={false}`; Stories und Referenzen |
| `210d45c19` | Design B-1, W-1 bis W-6, H-1 bis H-5, H-7, H-8, A4.3, A5.3, QA A6: Spalten über eine Containerabfrage des Inhalts (57rem), schmale Zeilen, Etikett beim Namen, Fehler der Speicherabfrage sichtbar (404 und `unset` wie bisher), Zeichen `chevronRight` für «Aufnahme öffnen», Ersatzmarke ohne Logo, Dauer senkrecht mit Erklärsatz, drei feste Spalten in «Zuletzt aufgenommen», Wortlaut des Kontingents, Kopf der Blöcke, Ordner nicht verfügbar als Zeile, Hilfesatz bei leer, Dialogkopf ruhiger |

Belege: `task web:check:fast` Ausgang 0 (`Test Files 261 passed`, `Tests 2926 passed`), `vitest run src/features/livetv`
grün (zuletzt `Tests 197 passed` plus die neuen Tests der Runde), `task storybook:test` `618 passed` nach
`task web:storybook:update -- -g "ui-choicechips--tabs|ui-storagemeter--without-legend"`, `task e2e:quick` mit
`E2E_PORT=8497` für `tv-recordings-area`, `tv`, `tv-channel`, `tv-recordings`: `15 passed`, die Tastaturprobe des
Bereichs zusätzlich `--repeat-each 4`: `4 passed`. Ansicht bei 320, 390, 768, 1100, 1232, 1280 und 1440 px ohne
waagrechten Überlauf; die Liste ist bei 1100 px 780 px breit (untereinander), bei 1232 und 1280 px 544 px, bei 1440 px
584 px, der Sendungstitel ab 768 px ungekürzt (222 von 222 px). Überlauf bei 768 px mit 200 % Schrift: `/tv` 194 px
(QA vorher) auf 114 px, `/tv/recordings` 117 px unverändert; der Rest kommt vom Knopf «Programmführer» und von
einzelnen Wörtern, die breiter sind als die rund 115 px, die die Seitenleiste (Bestand) übrig lässt.
Bewusst geblieben: Code-Review H-10, H-11; Design H-6 und die mit «bleibt» beurteilten Abweichungen.

**Nachbesserung der Nachprüfung** (20. Dezember 2026): `4706125cb` behebt N-1 (der Knopf «Beenden» bleibt
fokussierbar, während sein Aufruf läuft: `aria-disabled` statt `disabled`, das Drücken wird ignoriert; der Fokus
steht nach der Rückfrage wieder auf dem Knopf der Zeile), H-neu-1 (`OutcomeRegions`: Fehler in einer zweiten, immer
vorhandenen Region `aria-live="assertive"`, Erfolge höflich) und H-neu-2 (`useRecordingsRefresh` plant mit dem
Zeitpunkt des Abrufs neu; ein vorbeigegangenes Fensterende fragt nach 15 s, 30 s, 60 s, 120 s nach und hört dann
auf). Vor der Korrektur rot: `vitest run useRecordingsRefresh.test.tsx RecordingsArea.test.tsx` `Tests 5 failed |
19 passed (24)`, danach `Tests 24 passed (24)`. Geänderte Prüfung: H-7 erwartet `aria-disabled="true"` statt
`toBeDisabled()` (es kommt weiterhin genau ein POST an). `3d680fa5f` nimmt den wartenden react-aria-Knopf
(`data-pending`, setzt selbst `aria-disabled`) wieder aus dem gestrichelten Aussehen aus; gefunden von
`task storybook:test` an `ui-draftbar--applying`.

#### Bau: Paket 6, Schritt B3 (Web: Programmführer)

Commit `3b9b3792a`. Mit Aufnahmeordner (Speicher nicht `unset`) trägt der Programmführer auf `/tv?view=guide` die
Kennzeichen «Geplant» (geplant und wartend), «Läuft» und «Serie» als Wort mit Punkt und Akzentkante (Raute für
«Serie»), im Namen der Zelle mitgelesen; darüber die Legende und der Satz «Sendung wählen, um zu schauen oder
aufzunehmen.», im Kopf «Aufnahmen». Enter, Leertaste oder Klick öffnen an der Zelle die Auswahl (E-M1, neuer
Baustein `CellMenu` in `web/src/ui` mit Story und Test, N-4): «Schauen» zuerst und fokussiert, dann je nach Kennzeichen
und `canEdit` des Servers «Aufnehmen», «Aufnahme öffnen», «Aufnahme beenden» (fragt nach), «Aufnahme absagen» (ohne
Rückfrage, Meldung «Planung entfernt.», bei einer Folge einer Serienregel mit dem Satz dazu) und «Serienregel
öffnen». Der Kopf der Auswahl nennt «Wartend» mit Grund und «Erstellt von» aus den Listen des Kontos. Escape, Tab und
Backspace schliessen nur die Auswahl, nie den Programmführer; der Fokus kehrt zur Zelle zurück. `r` öffnet
«Aufnahme programmieren» (künftige Sendung: Einzelaufnahme mit `programmeStart` oder Serienregel; Warnung bei
erreichtem Kontingent, der Knopf bleibt, E-M5) bzw. «Sendung aufnehmen» (laufende, E-M11 wie in B2); an einer
markierten oder vergangenen Sendung sagt eine Meldung, warum nicht. 409 `programme_changed` liest den Programmführer
neu. Ohne Aufnahmeordner ist der Programmführer unverändert (E-M9): `e2e/tv.spec.ts` blieb ohne Änderung grün.

Belege: `vitest run src/ui/CellMenu.test.tsx` `4 passed`; `vitest run src/features/livetv` `Tests 217 passed`;
`task e2e:quick E2E_PORT=8497 -- e2e/tv-guide-recordings.spec.ts` `1 passed` (neu, `@keyboard`), `-- e2e/tv.spec.ts
e2e/tv-recordings-area.spec.ts` `6 passed`; `task web:storybook:update -- -g "CellMenu" --project chromium` `2 passed`,
`task storybook:test` `620 passed`; `task web:check:fast` Ausgang 0 (`Tests 1714 passed`). Ansicht bei 320, 390, 768,
1100, 1280, 1440 px (Raster, Auswahl offen, Dialog; Bilder nur im Scratchpad).

Eigene Entscheide: die Auswahl nur im Programmführer der Seite; die Ebene über dem Bild (`LiveTvChannelPage`) wechselt
mit Enter weiter den Sender. «Aufnahme öffnen» führt bis B5 auf den Reiter «Läuft gerade» bzw. «Geplant». Bei zu
wenig Platz unter der Zelle steht die Auswahl darüber (react-aria). `E2EProgramme` kennt die Kennzeichen jetzt; dafür
trägt `tv-recordings-area.spec.ts` an einer Stelle die Typangabe.

**Korrekturrunde** (21. Dezember 2026, Code-Review `pruefung-6b-b3b4-code.md` und Design-Prüfung
`pruefung-6b-b3b4-design.md`; Commits `d1b867e6b`, `0a725e650`, `32ce9b7eb`, `ca032a645`). Code-Review: `r` mit
Strg, Cmd oder Alt bleibt beim Browser (W-1); der Look «gesperrt, weil der Aufruf läuft» hängt an der neuen Eigenschaft
`isWaiting` von `Button` (`data-waiting`), nicht mehr an jedem `aria-disabled`, die vier fremden Stellen sehen wieder
aus wie vor `4706125cb`, neue Story `ui-button--waiting` (W-3); verschwindet die gewählte Zelle nach
`programme_changed`, bekommt die markierte Zelle des Rasters den Fokus (H-1); `r` auf einer geplanten Sendung sagt
«Diese Sendung ist schon geplant.» (H-8); ohne Aufnahmeordner gezählt keine Abfrage der Aufnahmen und gleich viele
des Programmführers (H-10). H-2 und H-7 sind Grenzen des Vertrags und stehen als Kommentar an ihrer Stelle (für
Marco). Design: Ein Klick fokussiert eine Zelle erst beim Loslassen und ohne Scrollen, so öffnet der erste Klick die
Auswahl auch bei 390 px (W-5; neuer e2e-Test, auf dem alten Stand rot); die offene Zelle trägt `aria-haspopup`
(`dialog`, weil die Auswahl ein Dialog mit Menü ist) und `aria-expanded` und das Aussehen des gewählten Reiters;
«Aufnahme öffnen» beschreibt die Aktion («Zu den Aufnahmen» bis B7); die Knöpfe der Dialoge stehen unter 480 px
gleich breit untereinander, der Hauptknopf oben.

#### Bau: Paket 6, Schritt B4 (Web: Aufnahmen)

Commit `4887d0b07`. `/tv/recordings` hat im Kopf den Pfad «Fernsehen › Aufnahmen» und den Speicher (H7). «Fertig»
zeigt die Filter «Alle», «Filme», «Serien», «Sendungen» und das Suchfeld «Aufnahmen suchen» (Adresse `media` und `q`,
verzögert über `useSearchText`, ab zwei Zeichen an den Server) und das Kartenraster (`RecordingCard`, Etikett mit dem
Zustandswort, Grund in einem Satz, Ersatzkarte). «Läuft gerade» zeigt die Karten des Bereichs mit «Beenden» (Rückfrage),
«Geplant» die Zeilen mit den wartenden zuerst und dem Menü «…», das «Geplante Aufnahme» bzw. «Wartende Aufnahme»
öffnet (Sender, Tag, Zeit, Art, «Erstellt von», Wartegrund; mit `canEdit` «Planung entfernen» ohne Rückfrage, sonst
der Satz zum Recht); derselbe Dialog hängt jetzt am Menü «…» der Zeilen im Bereich auf `/tv`. «Serienregeln» zeigt
«Sender · Jede Folge einmal · Nur dieser Sender», nächste Folge, Zahl, «Erstellt von», den Zustand und mit `canEdit`
«Serienregel löschen» mit Rückfrage. Alle Listen laden über den Cursor nach (`useNearEnd`, `PageRetry`). Nach einer
Änderung: Meldung, Fokus auf die Nachbarzeile (sonst den Reiter), `invalidateAfterChange`. 409 `sandbox` sagt ein
eigener Satz in der Region für Fehler.

Belege: `vitest run src/features/livetv` `Tests 223 passed` (neu `RecordingsPageContent.test.tsx`, 10 Tests);
`task e2e:quick E2E_PORT=8497 -- e2e/tv-recordings-content.spec.ts e2e/tv-recordings.spec.ts
e2e/tv-recordings-area.spec.ts e2e/tv-guide-recordings.spec.ts e2e/tv.spec.ts` `9 passed` (neu
`tv-recordings-content.spec.ts`, `@keyboard`); `task web:check:fast` Ausgang 0 (`Tests 1622 passed`). Ansicht bei 320,
390, 768, 1100, 1280, 1440 px; danach korrigiert: Zustand und «Serienregel löschen» stehen auf der Seite unter dem Text
der Regel (bei 320 px war der Text auf ein Wort je Zeile gedrückt).

Nicht in B4: Löschen einer fertigen Aufnahme. Das Mockup hat es nur in den Einzelheiten und im Menü der Folge (B5);
eine Karte in «Fertig» hat dort keinen Auslöser. Darum gibt es den Dialog «Aufnahme löschen?» noch nicht; der Satz für
`#web/loeschen-testbetrieb` («Im Testbetrieb werden keine Aufnahmen gelöscht.») steht schon in den Texten und in
`recordingProblem`. Eine Karte führt bis B5 nirgends hin (kein Link, keine Attrappe); «Aufnahme öffnen» fehlt im Dialog
«Geplante Aufnahme» aus demselben Grund. Geänderte Prüfung aus B3: die Meldung nach dem Absagen einer Folge heisst
«Planung entfernt. Die Serienregel plant diese Folge nicht neu.» (Wortlaut des Mockups).

**Korrekturrunde** (21. Dezember 2026, dieselben Commits). Code-Review: Eine Suche, die nach dem Wechsel des Reiters
fällig wird, lässt den Reiter stehen (W-2, Test mit gestellter Uhr); ein Zeichen zeigt «Mindestens zwei Zeichen» als
Beschreibung des Suchfelds (H-5, neue Eigenschaft `description` von `SearchField`); nach «Beenden» in «Läuft gerade»
geht der Fokus auf die Nachbarkarte (H-6); `useMemo` hängt an den Daten (H-4); neue Tests für die Sperre beim
Absagen, die Suche mit einem Zeichen und die Art in der Anfrage (H-10). Design: Speicher als eigener Block auf voller
Breite (W-1); die Live-Regionen stehen mit den Reitern in einem Block und geben leer keinen Abstand (W-2); der Pfad
ist eine Zeile mit Textlink (`SpatialTextLink`, W-3); eine Regelzeile endet mit dem Papierkorb als Zeichenknopf, das
Etikett steht rechts wie auf `/tv` (schmal unter dem Text), dazu ein Satz je Zustand `liveTv.recordings.rule.hint.*`
(W-4); Karten in «Zuletzt aufgenommen» nie schmaler als `--sc-size-poster-sm`, schmal die dritte darunter statt einer
Reihe mit Scrollen, weil die Karten bis B5 kein Ziel haben und eine scrollende Reihe ohne fokussierbaren Inhalt per
Tastatur nicht erreichbar wäre (W-6); der gewählte Reiter steht ganz im Bild; Filter und Suche fehlen bei ganz leerer
Bibliothek; die Ersatzkarte nennt den Sender ohne Logo nur einmal; der Grund einer fehlgeschlagenen Karte ist rot.
Bleibt: das Suchfeld bleibt gross, `SearchField` kennt keine kompakte Grösse (für Marco als Befund am Baustein);
die Zustandssätze weichen im Wortlaut vom Vorschlag ab, weil der Vertrag nicht sagt, dass eine Regel erst durch
Löschen wieder plant. Die Bereiche sind weiter `button[aria-pressed]` statt `tablist` (QA H1, Muster `ChoiceChips`).

Belege: `vitest run src/features/livetv src/ui` `Tests 709 passed` (Teil 1); `task web:check:fast` Ausgang 0
(`Tests 2967 passed`); `task e2e:quick E2E_PORT=8497 -- e2e/tv-guide-recordings.spec.ts e2e/tv-recordings-content.spec.ts
e2e/tv-recordings-area.spec.ts e2e/tv-recordings.spec.ts e2e/tv.spec.ts` `10 passed`, A-9 0 Funde;
`task web:storybook:update -- -g "ui-button--waiting" --project chromium` `1 passed`, `task storybook:test`
`621 passed`. Ansicht bei 320, 390, 768, 1100, 1280, 1440 px (Bilder nur im Scratchpad).

**Nachbesserungen aus der Nachprüfung** (21. Dezember 2026, Commits `7c93c20d0` und `4e3ea5ae4`): Ausserhalb von
«Fertig» verwirft das Suchfeld einen Text, der noch nicht in der Adresse steht (N-1); der Programmführer holt den
Fokus nur zurück, wenn die zuletzt fokussierte Zelle aus dem Dokument verschwunden ist (N-2); `ChoiceChips` rollt
den gewählten Reiter nur bei einer neuen Wahl ins Bild, nicht bei einer neuen Zahl (N-3); ein Test hält fest, dass
Filter und Suche stehen bleiben, wenn ein Filter nichts findet (N-4). Belege: `vitest run
src/features/livetv/RecordingsPageContent.test.tsx` `19 passed`, `GuideRecordings.test.tsx` `17 passed`,
`src/ui/ChoiceChips.test.tsx` `3 passed` (je mit der Korrektur zurückgenommen rot: `1 failed`); `task
web:check:fast` Ausgang 0 (`Tests 2971 passed`); `task storybook:test` `621 passed`.

#### Bau: Paket 6, Schritt B5 (Web: Einzelheiten und Serie)

Commit `1e9634b69`. Neu `/tv/recordings/$recordingId` (`RecordingPage.tsx`) und
`/tv/recordings/series/$seriesKey` (`RecordingSeriesPage.tsx`, auch von einer Serienregel aus, V-2). Die Einzelheiten
nutzen den Kopf der Detailseiten (`DetailHeader`, neu `coverFallback` für die Ersatzkarte nach E-M8; die Bilder der
Aufnahme in der Form `ItemRef['images']`, N-10): Wort der Art («Film», «Serie», «Sendung») und Zustand, «Jahr ·
Sender · Dauer · Grösse · Originalqualität», die Hinweise (Grund, fehlende Minuten, Unterbrechungen, Datei fehlt,
Programmdaten verloren, anderer Betrieb), die Beschreibung und darunter «Aufnahmeinformationen» mit «Erstellt von»
(V-1). Keine Altersfreigabe (E-M10). Mit `canEdit` des Servers: «Löschen» mit Rückfrage (`DeleteRecordingDialog`,
Titel, frei werdende Grösse, «Die Statistik bleibt erhalten»; 409 `sandbox` mit dem Satz aus
`#web/loeschen-testbetrieb`, 409 `recording_active` mit dem Satz des Fehlercodes; danach eine Meldung mit «Zu den
Aufnahmen» als festem Fokusziel), «Aufnahme beenden» mit Rückfrage, «Planung entfernen» ohne. Die Serie zeigt die
Folgen je Staffel; je Folge Link «E01 · Titel», Sender und Dauer, Datum und «Erstellt von», Zustand mit Grund und mit
`canEdit` das Menü «…» (`EpisodeMenu` auf `CellMenu`), das nur auf diese Folge wirkt (E-M6); nach dem Löschen geht
der Fokus zum Menü der Nachbarfolge. Eine Karte ist jetzt ein Link (Name aus Titel, Zustand, Sender und Datum,
Gründe als Beschreibung), zur Serie, wenn der Eintrag für eine steht. «Aufnahme öffnen» (Senderzeile, Auswahl im
Programmführer, Dialog «Geplante Aufnahme»), der Titel einer laufenden Karte und der einer Regel mit Serie führen auf
die neuen Seiten.

Belege: `vitest run src/features/livetv src/app src/features/catalog` `Tests 530 passed` vor den neuen Dateien, neu
`RecordingPage.test.tsx` (8), `RecordingSeriesPage.test.tsx` (4); `task e2e:quick E2E_PORT=8497 --
tv-recordings-area.spec.ts tv-recordings.spec.ts tv-guide-recordings.spec.ts tv-recordings-content.spec.ts
tv-recording-detail.spec.ts` `4 passed` und nach der Korrektur von `tv-recordings-content.spec.ts` `2 passed` (neu
`tv-recording-detail.spec.ts`, `@keyboard`); `task web:check:fast` Ausgang 0 (`Tests 1686 passed`). Ansicht bei 320,
390, 768, 1100, 1280, 1440 px (Bilder nur im Scratchpad). Kein «Abspielen» bis B7: Die Seiten zeigen alles über die
Aufnahme und ihre Aktionen; ein Knopf ohne Ziel wäre eine Attrappe.

Korrekturrunde (21. Dezember 2026, Prüfungen `pruefung-6b-b5b6-code.md`, `pruefung-6b-b57-qa.md`,
`pruefung-6b-b57-design.md`): Commits `f061d82d0` und `11ea1ecb0`. Geht die letzte Folge durch Löschen oder eine
Korrektur in eine andere Serie, sagt die Seite es («Aufnahme gelöscht.» bzw. «Zuordnung gespeichert. Die Folge
gehört jetzt nicht mehr zu dieser Serie.») mit dem festen Fokusziel «Zu den Aufnahmen» (W-2); 404 der Liste heisst
«nicht vorhanden» (W-3); eine leere Liste wartet auf die Regeln; Staffeln nach Wert, «E05» ohne hängenden
Trenner; Rückkehrfokus auf Link und «Abspielen» einer Folge und auf die Karten von «Zuletzt aufgenommen»
(`useBackFocus`); Zustandsfarben und Folgennummern gemeinsam (`recordingState.ts`), Lade- und Fehlteile gemeinsam
(`RecordingMessages.tsx`). Aussehen: ohne Bild im Kopf die 16:9-Ersatzkarte nur mit Logo bzw. Fernsehzeichen und
Sender, auch unter 900 px über dem Titel (`DetailHeader` neu `fallbackOnNarrow`, `StandIn` `variant="head"`, W-1);
sehr lange Wörter im Titel brechen um (W-5, auch in der Bibliothek); im Serienkopf «Abspielen: E03» bzw.
«Fortsetzen: E03» (W-2); laufende Folgen aus `view=running` in ihrer Staffel mit «Aufnahme beenden» im Menü (W-3);
die Folgenzeile ist ein Link mit ihren Zeilen, die Knöpfe unter `30rem` in eigener Zeile, 44 px bei Touch, ohne
Bild kein leerer Rahmen, mit fehlenden Minuten (H-1, H-2); «Löschen» `dangerQuiet` (H-3); Sofortaufnahme
«Ab sofort / 5 Min.» (H-7). Belege: Tests rot vor, grün nach der Korrektur; `vitest run src/features/player
src/ui src/features/catalog src/features/livetv` `Tests 1331 passed`; `task e2e:quick E2E_PORT=8497 --
tv-recording-detail.spec.ts tv-recording-play.spec.ts` `5 passed` (neu: Umbruch eines langen Worts bei 390 px,
Rückkehrfokus nach Backspace); `task web:check:fast` Ausgang 0. Ansicht bei 390, 768, 1440 px (Bilder nur im
Scratchpad).

#### Bau: Paket 6, Schritt B6 (Web: Dialoge)

Commits `a7ceb553e` (N-12) und `762a735cb`. Der Suchteil von `MatchSearch` steht als `MatchSearchForm` in
`features/shared` (Text mit dem Titel vorbelegt, Jahr nach Wahl, Felder des Halters, «Abbrechen», «Suchen»); die
Verwaltung nutzt ihn mit Anbieter und Art. Neu «Metadaten korrigieren» (`MatchRecordingDialog.tsx`) aus den
Einzelheiten («Zuordnung korrigieren») und aus dem Menü einer Folge, nur mit `canEdit`: oben Aufnahme und Zuordnung,
die Suche mit dem Titel der Sendung (die erste Suche läuft beim Öffnen), die Treffer als Wahlkarten mit Titel, Jahr
und Art ohne Bilder, «Programmdaten behalten» entfernt eine Zuordnung, ohne Treffer der Satz aus 14.6, darunter
«Die Korrektur gilt nur für diese Aufnahme» bzw. «… diese Folge» (E-M6). Ein Serientreffer nimmt Staffel und Folge
der Aufnahme mit, bei 422 für die Folge einmal die Serie allein. Die Einzelheiten nennen ohne Treffer die Quelle
«Programmdaten · kein Treffer bei den Metadaten-Diensten». «Sendung aufnehmen»: Die Ablehnung wegen des Kontingents
schliesst den Dialog und steht als Meldung der Seite mit dem Weg zu «Aufnahmen» (`#web/kontingent-sofort`), ebenso
der halbe Erfolg von E-M11; der Kopf zeigt die Folgenzeile einer Sendung aus dem Programmführer.

Belege: `vitest run src/features/livetv src/features/admin src/features/shared` `Tests 1212 passed` (neu
`MatchRecordingDialog.test.tsx`, 7 Tests); `task e2e:quick E2E_PORT=8497 -- tv-recording-detail.spec.ts
admin-item.spec.ts maintenance.spec.ts` `21 passed` vor und `1 passed` nach der Anpassung der neuen Spec,
`tv-guide-recordings.spec.ts tv-recordings-area.spec.ts` `3 passed`; `task web:check:fast` Ausgang 0 (`Tests 1662
passed`). Ansicht bei 320, 390, 768, 1100, 1280, 1440 px (Bilder nur im Scratchpad).

Testzeilen aus Abschnitt 18: E-M5 `RecordDialog.test.tsx` («warns at a reached quota …»), E-M6
`RecordingSeriesPage.test.tsx` («lists the episodes …», «deletes one episode …») und `MatchRecordingDialog.test.tsx`
(«corrects one episode …»), E-M8 und DVR-009 `RecordingPage.test.tsx` («shows the stand-in …»), E-M10
`RecordingPage.test.tsx` und `RecordingSeriesPage.test.tsx`, E-M11 `RecordDialog.test.tsx` («keeps the rule …»),
DVR-008 `MatchRecordingDialog.test.tsx` («searches with the title …», «removes a match …»).

Korrekturrunde (21. Dezember 2026): Commits `4c35454ff` und `4308cb0d9`. «Metadaten korrigieren» setzt die Wahl
bei einer neuen Suche zurück und schliesst nie still: Steht die Zuordnung nicht unter den Treffern, fragt der
Dialog nach einer Wahl (W-1); `ChoiceChips` misst die gewählte Karte, sobald sie da ist. Der Knopf «Speichern»
bzw. «Aufnehmen» wartet mit `Button isWaiting` statt `isPending` von react-aria, dessen Ansage nach dem Schliessen
ein namenloses `role="img"` hinterliess (axe `role-img-alt`, W-7, im Browser bestimmt). Die Ablehnung wegen des
Kontingents spricht die dringende Region. Bleibt: 429 mit der allgemeinen Meldung (H-8, wie die Verwaltung).

#### Bau: Paket 6, Schritt B7 (Web: Player)

Commits `aab342a91` (Quelle im Player), `d58a8d4f9` (Einstiege), `992de0d11` (Live-Player und Programmführer
über dem Bild), `33d90fa40` (Hinweis unter dem Kopf auf dem Handy). Der Player der Bibliothek nimmt eine
Quelle an (`playerSource.ts`, N-9): Eine Aufnahme meldet ihren Fortschritt an `reportLiveRecordingProgress`,
endet mit `endLiveRecordingPlayback` (keepalive, auch beim Schliessen des Fensters), nimmt 404 ihres Streams als
Ende der Sitzung und zeigt ihren eigenen Kopf. Ohne Quelle läuft der Player der Bibliothek wie bisher (die
Stellen in `VideoPlayer.tsx`, `useProgressReporter.ts`, `usePlaybackSession.ts`, `PlayerPage.tsx` sind
Vorgaben, die nur eine Quelle ändert). Neue Seite `/tv/recordings/$recordingId/play` (`RecordingPlayerPage.tsx`):
Start einmal je geöffnetem Player, Fortsetzen an `positionMs`, `?at=0` für «Von Beginn ansehen», Zurück zur
Seite der Aufnahme, Fehler 404, 409 `recording_not_playable` und die Grenzen wie in der Bibliothek. Eine laufende
Aufnahme zeigt «Laufende Aufnahme» mit Satz, die Zeitleiste wächst mit der Uhr bis zum aufgezeichneten Ende
(begrenzt durch das Ende des Fensters), Spulen bleibt davor, «Zum aufgezeichneten Ende». Einstiege: «Abspielen»
oder «Fortsetzen» (dazu «Von Beginn ansehen») zuerst auf der Seite der Aufnahme, Knopf und Menüpunkt in der
Folgenzeile, «Von Beginn ansehen» vor «Beenden» in «Läuft gerade», im Programmführer spielt «Aufnahme öffnen»
eine laufende Aufnahme von Beginn. Live-Player: mit Aufnahmeordner «Aufnehmen» nach «Programmführer», `r` und
`MediaRecord`, «● Aufnahme» neben «LIVE», «Aufnahme beenden»/«Aufnahme absagen»/«Aufnahme öffnen» je nach Recht;
der Programmführer über dem Bild hat die Auswahl an der Zelle wie auf `/tv` (gemeinsame Logik in
`guideChoice.ts`).

Belege: `vitest run src/features/player` `Tests 329 passed` (unverändert grün); `vitest run src/features/livetv`
`Tests 283 passed` (neu `RecordingPlayerPage.test.tsx` 12, `recordingPlayback.test.ts` 6,
`LiveTvChannelRecording.test.tsx` 8 Tests); `task e2e:quick E2E_PORT=8497 -- tv-recording-play.spec.ts` `3
passed`, `tv-recording-detail.spec.ts` `1 passed`, `tv-channel.spec.ts tv-guide-recordings.spec.ts` `11 passed`,
`tv-guide-recordings.spec.ts tv-recordings-content.spec.ts tv-recordings.spec.ts` `4 passed`,
`tv-recordings-area.spec.ts` `1 passed`, `tv.spec.ts` `8 passed`; `task web:check:fast` Ausgang 0 (`Tests 1685
passed`). Ansicht bei 390, 768, 1280, 1440 px (Bilder nur im Scratchpad).

Testzeilen aus Abschnitt 18: DVR-013 (Web) `RecordingPlayerPage.test.tsx` («reports its progress …», «grows the
timeline …», «stops growing …») und `tv-recording-play.spec.ts` («a recording plays in the player by keyboard
…»); DVR-014 (Web) `LiveTvChannelRecording.test.tsx` («shows «● Aufnahme» while the programme records …»,
«opens a recording the profile may not change …») und `tv-channel.spec.ts` («recording from the live player by
keyboard …»).

Korrekturrunde (21. Dezember 2026): Commits `e4e19db9d` und `caf9e2342`. Meldepflicht der Aufnahme: Der Player
meldet auch in der Pause spätestens alle 30 s und nach langer Pause sofort beim Spulen oder Abspielen; ein 409
`progress_required` führt zu einer Meldung und weiterem Laden statt zu einem Abbruch, eine zweite Ablehnung binnen
10 s zum Fehler (W-1). Der Titel des Starts bleibt fest, ein neuer Titel baut den Stream nicht neu (W-2). Die
Zeitleiste einer laufenden Aufnahme reicht bis zum geplanten Ende, der Rest gestrichelt mit Marke am
aufgezeichneten Ende, Zeit «… / … aufgezeichnet · … geplant», Spulen per Zeiger und Taste bleibt im
aufgezeichneten Teil, der Hinweis nennt «Aufnahme endet um …» (W-4; `SeekBar`/`PlayerChrome` neu `recordedMs`,
Stories mit Bildreferenz); «Zum aufgezeichneten Ende» blendet mit den Bedienelementen aus (H-4). Live-Player: die
Meldung unter 768 px unter dem Kopf, mit Weg zu «Aufnahmen» ohne Zeitgrenze, Kontingent dringend (W-6);
«● Aufnahme» neben der Überschrift (H-6); unter offener Liste oder offenem Programmführer sind Meldung und Etikett
unsichtbar, der Kopf bleibt Bestand von Konzept 31 (H-5 eingeschränkt). «Aufnahme beenden» liegt in
`guideChoice.ts`. Belege: `vitest run src/features/player` ohne geänderte Zeile in bestehenden Tests grün;
`task e2e:quick E2E_PORT=8497 -- tv-channel.spec.ts` `9 passed`, `tv-recording-play.spec.ts` `3 passed`;
`task storybook:test` `623 passed`; `task web:check:fast` Ausgang 0.

Nachzug und Nachprüfung (21. Dezember 2026): Der Kopf einer Serie zeigt «S02E03», sobald sie mehr als eine Staffel
hat (`22a72344d`). Aus der Nachprüfung der Korrekturrunde B5 bis B7, je zuerst mit einem roten Test:
`afd4a6dc6` (N-1, H-c, H-d: `useProgressReporter` meldet nach dem Ende einer Aufnahme nichts mehr, die Option
`finished` setzt nur eine Quelle; nach dem Abbau ruft hls.js kein `startLoad` mehr; der native Weg fragt bei
einem Fehler das erste Stück ab und lädt nur bei `progress_required` neu, sonst Fehler), `c962a512a` (H-a:
Titel ohne automatische Trennung, `hyphens: manual`), `fac176e8f` (N-2, N-3: unter offener Liste oder
Programmführer und bei ausgeblendeten Bedienelementen ist die Meldung des Live-Players nicht im Fokus; sie
gilt nur für ihren Sender), `8cf77fa3a` (H-g: die Serie liest alle laufenden Folgen, hält eine eben beendete
bis zum neuen Lesen der Liste und zählt sie richtig), `28a79aa1a` (H-h: der wartende Knopf der Dialoge
«Aufnehmen» und «Aufnahme zuordnen» meldet sich über eine Statusregion und `aria-busy`), dazu `9184994d2`
(Format) und `3dce0a7e6` (Test wartet auf den Fokus des Dialogs). H-b, H-e und H-f bleiben wie besprochen.
Belege: `vitest run src/features/player` `Test Files 24 passed`, `Tests 329 passed`; `vitest run
src/features/player src/features/livetv src/features/catalog` dreimal `68 passed`/`865 passed`;
`task e2e:quick E2E_PORT=8497 -- tv-channel.spec.ts` `10 passed`, `tv-recording-detail.spec.ts` `2 passed`;
`task web:check:fast` Ausgang 0. Geändert in einem bestehenden Test: im nativen Fall von
`RecordingPlayerPage.test.tsx` liefert die Playlist ein Stück und das Stück antwortet 409 `progress_required`,
weil der native Weg diese Antwort jetzt am Stück prüft.

#### Bau: Paket 6, Schritt B8 (Web: Verwaltung)

Commits `eb5259c34` (Ordnerwahl nur aus eingetragenen Wurzeln, N-13), `3eb4ab9dc` (Reiter «Aufnahmen»),
`149512818` (E-Mail-Adressen der Tabellen auf dem Handy). Reiter «Aufnahmen» (`?tab=aufnahmen`) nach
«Einstellungen» in `/admin/tv` (`RecordingsTab.tsx`): «Aufnahmespeicher» mit dem Ordner, gewählt über
`PathBrowserButton` mit `source="configured"` und sofort gespeichert, dem Satz zum Unterordner je Konto, dem
Zustand (nicht festgelegt, in Ordnung, nicht erreichbar mit «Erneut prüfen», fremder Ordner, nur lesen), den sechs
Prüfungen und den Warnungen im Klartext, dem Vorgabe-Kontingent (Vorgabe 50, mit dem Satz zum Überschreiten);
abgelehnte Ordner nennen die Prüfungen aus der Antwort, Testbetrieb und laufende Aufnahmen je mit eigenem Satz.
«Physischer Speicher» mit Belegung, Dateisystem, laufenden Aufnahmen und unbekannten Einträgen. «Kontingente je
Konto»: leer heisst Vorgabe, ein «Speichern» für Vorgabe und geänderte Zeilen (`setLiveRecordingQuota`), Fehler an
der Zeile, Doppelklick schickt eine Anfrage. «Aktuelle Lage» ohne Titel und ohne Handlungen: «Laufend und wartend»
offen, «Als Nächstes geplant» und «Probleme» zugeklappt mit Zahl und Zusammenfassung im Kopf. «Statistiken» führt
zum Reiter der Statistik. Nach dem Festlegen des Ordners liest die App den Speicher des Zuschauers neu, die
Bereiche erscheinen ohne Neuladen. Die Übersicht zeigt den Grund «Aufnahme» als Etikett mit Aufnahmezeichen;
«Konto entfernen» nennt Zahl und Grösse der Aufnahmen des Kontos (`AccountRecordings.tsx`).

Belege: `vitest run src/features/admin src/features/shared src/app` `Test Files 78 passed`, `Tests 1060 passed`
(neu `RecordingsTab.test.tsx` 13, `AccountsPage.test.tsx` 2); `task e2e:quick E2E_PORT=8497 --
e2e/admin-tv-recordings.spec.ts` `1 passed`, `admin-tv-overview.spec.ts` `2 passed`,
`admin-folder-browser.spec.ts` `8 passed`; `task web:check:fast` Ausgang 0 (`Tests 1779 passed`). Ansicht bei 390,
768, 1280 und 1440 px für «in Ordnung», «nicht festgelegt» und «nicht erreichbar», ohne waagrechtes Überlaufen
(Bilder nur im Scratchpad).

Testzeilen aus Abschnitt 18: DVR-015 (Web) `RecordingsTab.test.tsx` («says «Nicht festgelegt» without a folder …»); DVR-017
(Verwaltung) `admin-tv-recordings.spec.ts` («… @keyboard»).

#### Bau: Paket 6, Schritt B9 (Web: Statistik und Eingang)

Commits `d949d1318` (`StackedBarChart` in `web/src/ui`, N-14), `77e11b1b9` (Reiter der Statistik), `458cd7196`
(Eingang). `StackedBarChart` stapelt die Teile eines Balkens nach ihrem Anteil, mit Legende und derselben Tabelle
für Bildschirmleser wie `BarChart`; «Unvollständig» und «Fehlgeschlagen» tragen Streifen, damit sie nicht nur an
der Farbe zu unterscheiden sind (Story «Stacked» mit Bildreferenz). `/admin/stats` hat die Reiter «Übersicht»
und «Aufnahmen» (`?tab=aufnahmen` neben `?days=`, ein Wechsel des Zeitraums behält den Reiter;
`RecordingsStats.tsx`): «Nutzung im Zeitraum» mit sechs Kacheln, «Aufnahmen im Zeitverlauf» nach Ausgang
gestapelt, je Tag, bei 90 Tagen je Woche und bei 365 Tagen je Monat (`recordingBuckets.ts`, der Client zählt nur
zusammen), dieselben Zahlen in einer zugeklappten Tabelle, «Aufnahmeergebnisse» mit den abgebrochenen neben der
Quote, «Aktueller Bestand» unter eigener Überschrift mit «Laufende Aufnahmen», Speicher je Konto mit E-Mail,
beliebteste Sender (bis zehn) und der Hinweis zum Verlauf. Ohne Aufnahmeordner sagt der Reiter das und führt zum
Aufnahmespeicher. Eingang: `recording_failed` und `recording_incomplete` nennen die Art, lesen Titel und Sender der
Aufnahme und führen zu ihrer Seite; eine gelöschte Aufnahme (404) heisst «gibt es nicht oder nicht mehr», ihre
Seite ebenso.

Belege: `vitest run src/features/admin/stats/RecordingsStats.test.tsx` `5 passed`, `recordingBuckets.test.ts`
`4 passed`, `src/ui/BarChart.test.tsx` `4 passed`, `src/features/discover/NotificationsPage.test.tsx` `10
passed`, `src/features/admin/StatsPage.test.tsx` unverändert grün; `task storybook:test -- -g ui-barchart` `5
passed`; `task e2e:quick E2E_PORT=8497 -- e2e/admin-stats-recordings.spec.ts` `1 passed`, `admin-stats.spec.ts
notifications.spec.ts` `4 passed`; `task web:check:fast` Ausgang 0 (`Tests 1855 passed`). Ansicht bei 390, 768,
1280 und 1440 px, mit Daten und ohne Aufnahmeordner bei 90 Tagen, ohne waagrechtes Überlaufen.

Testzeilen aus Abschnitt 18: DVR-019 (Oberfläche) `RecordingsStats.test.tsx` («shows use in the period …
(DVR-019)»); DVR-017 (Statistik) `admin-stats-recordings.spec.ts` («… @keyboard»).

#### Bau: Paket 7, Schritt A (Android: gemeinsamer Kern)

Was beide Apps vor den Seiten brauchen, ohne sichtbare Änderung. Commits `d8213286e` (Naht im Player),
`64207452a` (Repository), `54c2d9172` (ViewModels), `062d3a038` (Bilder und Symbol), `33a41692b` (Meldungen).

- **Wiedergabe (L-1):** `LiveRecordingPlaybackServer` in `core:player` beantwortet Start, Fortschritt und Ende einer
  Aufnahme als `PlaybackServer`, wie der Offline-Player; der `PlaybackController` bleibt unverändert. Pflicht zu
  melden (Nachtrag W-1): Spätestens alle 30 s geht eine Meldung, beim Pausieren `paused` mit `playedMs` 0; ein 409
  `progress_required` eines Segments ist kein Fehler: `ProgressRequiredPolicy` (Media3) meldet sofort und lädt nach
  1,5 s, 3 s … wieder. 404 auf eine Meldung beendet die Wiedergabe, 403 `watch_limit_reached` ebenso. Eine wachsende
  Aufnahme nimmt ihre Dauer vom Player. `LiveRecordingStarter` startet je Aufnahme einmal; ein neuer Titel startet
  nichts neu (W-2). `Media3Engine` bekommt die Laderegel nur für Aufnahmen (neuer letzter Parameter, Vorgabe `null`).
- **Daten:** `RecordingsRepository` (`MediaData.recordings`) mit Speicher, drei Ansichten mit Cursor, Suche, Art und
  Serie, Einzelaufnahme, Regeln, Aufträgen (202 = `RecordingOrder.Hidden`), Beenden, Löschen und Korrektur;
  `available()` ist ohne Fernsehrecht (404) und ohne Aufnahmeordner (`unset`) falsch (L-2). `CursorPageLoader` blättert
  mit Cursor.
- **ViewModels in `core:browse`:** `RecordingsViewModel`, `RecordingViewModel`, `RecordingSeriesViewModel`,
  `RecordingActionsViewModel` (mit E-M11), `RecordingMatchViewModel`; Texte über `RecordingWords.kt`, auch die
  Fehlercodes der Aufnahmen. Sichtbarkeit und Rechte entscheidet der Server (`canEdit`, 404).
- **Meldungen (L-3):** `NotificationTarget.Recording`; beide Eingänge öffnen damit vorerst «Fernsehen». Die
  Handy-App kennt `/tv/recordings` über `LiveTvFeature.link`; eine Push-Meldung dazu geht in den Kanal «Allgemein».
- **Bilder und Symbol:** `ServerImages.recordingPosters`, `recordingBackdrops`, `recordingStills` und `liveLogo(channelId)`;
  Symbol `SlouchcatIcon.Record`. Die Texte `liveTv.recordings.*` kommen an (262 Schlüssel in den erzeugten Ressourcen).

Belege: `./gradlew :core:player:testDebugUnitTest` `BUILD SUCCESSFUL` (201 Tests, davon 15 neu:
`LiveRecordingPlaybackTest` 13, `ProgressRequiredPolicyTest` 2); `:core:media:testDebugUnitTest` (44, davon 10 neu),
`:core:browse:testDebugUnitTest` (149, davon 10 neu in `RecordingsViewModelTest`), `:core:design:testDebugUnitTest` (15)
`BUILD SUCCESSFUL`; `:app-mobile:testPlayDebugUnitTest --tests '*RecordingsAddressTest' --tests '*PushAppTest' --tests
'*NotificationsScreenTest'` und `:app-tv:testDebugUnitTest --tests '*NotificationsScreenTest'` grün; `task
android:check:fast BASE=1de329e8f` Ausgang 0 (1602 JVM-Tests, 0 Fehler, 0 übersprungen). Kein bestehender Test ist
geändert.

## Release 1.59.1 ist freigegeben und «latest» (19. Dezember 2026)

Marco hat den Kandidaten 1.59.1 auf test (CT 191, vorher aufgefrischt auf 1.45.1) über Verwaltung › Server
installiert (test meldete danach Version 1.59.1, Vertrag 1.59.0, Testbetrieb an) und **Freigabe 2** erteilt.
PR #285 (Merge-Commit b54bab095, Kopf 7147c92d7, Gate `ci` grün) trug die Versionsstellen; Tag `v1.59.1`
auf dem Merge-Commit, Release-Lauf 50406294911 grün. `promote.yml`: Probelauf 50408382501 (alle sechs
Prüfungen bestanden), scharfer Lauf 50408976394 grün, von Marco selbst gestartet. `:latest` beider Images
zeigt auf die Digests aus dem Manifest von `v1.59.1`, das Release ist keine Vorabversion mehr und «latest»
(vorher 1.59.0).

Ein zweiter scharfer Lauf (50409632304), vier Minuten später gestartet, endete rot an Prüfung 5 («1.59.1 is
not higher than latest 1.59.1; a step back is refused»). Das ist der in `docs/dev/HANDOVER.md` beschriebene
Fall einer schon fertigen Freigabe; er hat nichts geändert.

Der Stand der Operationen mit `x-clients` bleibt der von `v1.59.0` (PR #284): 1.59.1 ändert den Vertrag
nicht.

**Offen:** produktiv (CT 190) läuft auf 1.45.1, bis Marco dort über die Update-Funktion direkt auf 1.59.1
hebt. dev (CT 192) bleibt auf Marcos Wort auf dem Zweig-Image des Fernsehens.

## Patch-Release 1.59.1: die Korrektur der Radio-Senderliste (18. Dezember 2026)

Auf Marcos Wort «Mach einen Patch-Release 1.59.1 mit der Radio-Korrektur». 1.59.1 bringt gegenüber 1.59.0
genau eine Änderung am Produkt: die Korrektur aus PR #283 (`web/src/lib/queryRefresh.ts`, genutzt in
`StationsTab`; Abschnitt «Release 1.59.0 ist Kandidat; Radio-Verwaltung …» weiter unten). Dazu kommen der
eingefrorene Stand der Operationen mit `x-clients` (PR #284, nur Testdaten) und die Versionsstellen in
`deploy/` (`.env.example`, `compose.yaml`, `compose.updater.yaml`, `compose.multicast.yaml`). Keine
Migration, Vertrag unverändert 1.59.0, keine neuen Texte (`task i18n:status`: 0 fehlende Texte in 22 Dateien,
`task i18n:check` grün).

Der Tag `v1.59.1` kommt auf den Merge-Commit dieses PR und ist ein **Kandidat**: Vorabversion, «latest»
bleibt 1.59.0, bis Marco nach der Abnahme auf test Freigabe 2 gibt und `promote.yml` läuft. Vor der Abnahme
wird test aufgefrischt. Seither erledigt, siehe den Abschnitt oben.

**Geprüft auf dem Zweig:** `task check:fast` und die Übersetzungsprüfung. `task ci` lief lokal nicht noch
einmal: Der Zweig ändert gegenüber `main` nur die fünf Versionszeilen und diesen Eintrag, und den Inhalt
von `main` hat der volle PR-Lauf von PR #284 geprüft; die CI prüft diesen PR vollständig.

## Release 1.59.0 ist freigegeben und «latest» (18. Dezember 2026)

Marco hat den Kandidaten 1.59.0 auf test (CT 191) über Verwaltung › Server installiert (test meldete danach
Version und Vertrag 1.59.0, Testbetrieb an) und **Freigabe 2** erteilt. `promote.yml` lief zuerst als Probelauf
(Lauf 50394730273, alle sechs Prüfungen bestanden, nichts geändert), dann scharf (Lauf 50395594163, grün):
`:latest` beider Images zeigt auf die Digests des Releases, `v1.59.0` ist keine Vorabversion mehr und
«latest» (vorher 1.45.1). Der Zeiger `candidate` bleibt auf 1.59.0 stehen.

Danach eingefroren: `task server:freeze:x-clients REF=v1.59.0` schrieb 134 Operationen mit `x-clients` des
Vertrags 1.59.0 nach `server/internal/api/testdata/x-clients-frozen.json`; `TestXClientsCompatibility` ist
gegen diesen Stand grün.

**Nicht in 1.59.0:** die Korrektur der Radio-Senderliste (PR #283, Merge-Commit f562aeb87, nach dem Tag
gemergt; nächster Abschnitt) und neue Versionen der Handy- und der Fernseher-App für das Fernsehen.
**Offen:** produktiv (CT 190) läuft weiter auf 1.45.1, bis Marco dort über die Update-Funktion hebt.

## Release 1.59.0 ist Kandidat; Radio-Verwaltung: Senderliste nach einem Schritt neu gelesen (18. Dezember 2026)

**Release 1.59.0 (Fernsehen, Konzept 31) ist seit dem 18. Dezember 2026 Kandidat**, auf Marcos Wort «Mach einen
Release». PR #282 (Merge-Commit 98e70b23f, Kopf 9fc2a429e, Gate `ci` grün) brachte die 1182 Texte des Fernsehens
in die zwanzig übrigen Sprachen (je Sprache übersetzt und von einem zweiten Agenten gegengelesen), vier
Korrekturen an den Quelltexten in `de`, `de-DE` und `en`, den Abschnitt 12 «Fernsehen» im Glossar
(`docs/i18n/glossar.md`) und die Versionsstellen in `deploy/`. Tag `v1.59.0` auf dem Merge-Commit, Release-Lauf
50323433707 grün: Vorabversion, der Zeiger `candidate` nennt 1.59.0, «latest» bleibt 1.45.1. test (CT 191) ist
aufgefrischt (Kopie von produktiv, 1.45.1, Testbetrieb an, Kanal `candidate`).

**Damals offen, seither erledigt (Abschnitt oben):** Marcos Abnahme auf test (Teststufe 4) und Freigabe 2.
`promote.yml` läuft nur auf dieses Wort; danach `task server:freeze:x-clients` mit dem freigegebenen Tag. Neue
Versionen der Handy- und der Fernseher-App für das Fernsehen gehören nicht zu 1.59.0.

**Prüfungen des Release-Zweigs (Commit 9fc2a429e):** `task i18n:check` grün, `task i18n:status` 0 fehlende
Texte in 22 Dateien. `task ci` lokal in Teilen: `ci:workflows`, `ci:server`, `ci:relay`, `ci:android`, `ci:web`
(2842 Tests), `ci:storybook` (609), `build` grün; e2e 928 bestanden, 1 rot
(`web/e2e/admin-radio.spec.ts:345`). Ein erster Lauf von `task ci` als ein Befehl endete mit `oom-kill` (Vitest
neben dem Gradle-Daemon im Speicherkäfig), ohne Testfehler; darum die Teile nacheinander.

**Der rote Radio-Test war ein Fehler im Produkt, nicht nur im Test.** Auf «Sender» der Radio-Verwaltung liess
eine Suche, die direkt vor «Aus dem Angebot nehmen» getippt wurde, den Sender in der Liste stehen oder den
Fokus auf dem `body`:

- `invalidateQueries` startet einen laufenden Abruf nur neu, wenn die Abfrage schon Daten hat (query-core
  5.104.2, `Query.fetch`, `cancelRefetch`). Der erste Abruf der gesuchten Ansicht, vor dem Schritt gefragt,
  lief weiter; seine Antwort löschte die Markierung «veraltet». Die Liste zeigte den Sender weiter als «im
  Angebot» (Trace des roten Laufs: nach dem `POST …/offer/apply` kein Abruf der Senderliste mehr).
- Wechselte die Ansicht, während die Liste nach dem Schritt neu gelesen wurde (das Tippen ruhte erst dann,
  oder ein Filter kam dazu), ersetzte sie den Abruf der Invalidierung; die endete früh, und der Fokus wurde
  beurteilt, bevor die Zeile ging.

Korrektur: `web/src/lib/queryRefresh.ts` mit `invalidateAfterChange` (bricht erste Abrufe der Abfragen ab,
die die Invalidierung neu liest, bevor es invalidiert) und `queriesAtRest` (wartet, bis kein Abruf mehr
läuft); `StationsTab` nutzt beide nach jedem Schritt. Der e2e-Test bleibt unverändert. Belege: zwei neue
Komponententests in `web/src/features/admin/RadioAdminPage.test.tsx` und neun Tests der Helfer, darunter einer,
der das Verhalten der Bibliothek festhält und rot wird, sollte `invalidateQueries` erste Abrufe einmal selbst
neu starten. Gegenprobe: Beide Komponententests sind am alten `StationsTab` rot, der Test zum Ansichtswechsel
ist ohne die verzögerte Prüfung in `queriesAtRest` rot. `task web:check:fast` grün (105 betroffene Testdateien,
1531 Tests); `task e2e:quick -- e2e/admin-radio.spec.ts -g "unreachable ones removed" --repeat-each 20` 20 von
20 grün (vorher im selben Lauf der dritte von drei rot); `task e2e -- e2e/admin-radio.spec.ts` in Chromium und
Firefox 11 von 11 grün. Eine unabhängige Durchsicht (code-reviewer) fand keinen Blocker; ihre zwei Punkte
(`queriesAtRest` sah die Lücke zwischen altem und neuem Abruf eines Ansichtswechsels als Ruhe; der Abbruch traf
mehr Abfragen, als die Invalidierung neu liest) sind eingearbeitet und je mit einem Test belegt.

Dieselbe Lücke haben grundsätzlich alle Stellen, die nach einem Speichern nur `invalidateQueries` rufen,
während eine neue Ansicht ihren ersten Abruf macht. Geändert ist nur «Sender» (Suche mit Entprellung und
Aktion je Zeile); die anderen Stellen sind nicht durchgesehen.

## Live-TV: Konzept 31, Pakete 1 bis 14, in `main` (PR #280 gemergt am 18. Dezember 2026)

**PR #280 ist am 18. Dezember 2026 gemergt** (Merge-Commit e185944e4, Kopf 38b9937be, PR-Lauf 50253014837
grün), auf Marcos Wort vom 17. Dezember 2026 («merge»). Der PR bringt die Pakete 1 bis 14 nach `main`. Kein
Tag, kein Release. Auf dev (CT 192) läuft noch das Zweig-Image `claude-fernsehen-paket-1-3dba1ef`; sein
Produktcode ist der des Merge (danach kam nur eine Teständerung).
Verlauf der PR-Läufe auf Paket 14: e5e66836b rot (50064318079: das Anlegen einer Quelle mit 2000 Sendern hing
im Server, zwei Unit-Tests am Zeitlimit), aecd744cc grün (50071738777), f1d52b157 rot (50088336534: zwei
Unit-Tests am Zeitlimit), fe2e0164a rot (50094526052: Testrennen im Server), 3dba1ef86 rot (50098994520:
zweites Testrennen im Server), 38b9937be grün. Jeder rote Lauf ist an der Ursache behoben (siehe
«Prüfungen»); kein Lauf wurde neu gestartet, kein Zeitlimit gehoben, kein Test übersprungen.
Marcos Auftrag vom 16. Dezember 2026 nach dem Anlegen einer Quelle mit rund 25 000 Sendern in mehreren hundert
Gruppen: «Bevor wir mergen und CI Test möchte ich, dass du das umsetzt» und «auf dev einspielst». Bauplan im
Konzept, Abschnitt 20.3; Entscheide im Entscheidungsprotokoll (16. und 17. Dezember 2026); ADR 0061; Mockup
`docs/planning/mockups/31-live-tv-senderverwaltung/`. Vertrag bleibt 1.59.0 (unveröffentlicht; keine
Operation mit `x-clients` ändert sich), Migration 00108, eingefrorener Stand `testdata/db/fernsehen-13.sql`.

**Was gebaut ist**

- **Senderliste neben dem Angebot:** `live_source_entries` und `live_source_groups` halten, was eine Quelle
  bringt; `live_channels` ist das Angebot. Eine gewählte Gruppe folgt der Quelle (neue Sender kommen
  eingeschaltet dazu), ein herausgenommener Sender ist eine Ausnahme. Nichts kommt von selbst herein: Eine
  Quelle wird mit «Alles übernehmen» oder «Auswählen …» angelegt («Auswählen …» ist vorgewählt ab 200 Sendern
  und wenn die Zahl unbekannt ist). Migration 00108 lässt alles Bestehende im Angebot.
- **Seiten der Verwaltung:** «Quellen» (Formular ohne Gruppenhaken, Abgleich einzeln, Abgleich-Ergebnis),
  «Senderliste» einer Quelle (`/admin/tv/sources/$sourceId`: Gruppen und Sender wählen, Entwurf mit
  «Übernehmen …», Vorschau der Wirkung), «Sender» (Filter in der Adresse, Facetten, Suche mit `-wort`,
  Auswahl geladener Zeilen oder aller Treffer, Sammelaktionen), «Gruppen» (Suche, Filter, Sammel-Löschen mit
  Probelauf, Verschieben), «Programmdaten» (Kacheln, Quellen einzeln laden, Vorschläge).
- **Schnittstelle:** elf Operationen `admin` (Liste, Vorschau, Übernehmen, «gesehen», Suche im Angebot,
  Sammeländerung, Gruppen, «Unterwegs»). Eine Auswahl «alle Treffer» nennt die erwartete Zahl; weicht sie beim
  Schreiben ab, antwortet der Server 409 `live_selection_changed`. «Übernehmen» prüft die Fassung der Liste
  (409 `live_list_changed`).
- **Sammelleiste unten** (Marcos Entscheid vom 17. Dezember 2026, weicht vom Mockup ab): Auf «Sender» und
  «Gruppen» klebt die Leiste unten wie die Entwurfsleiste; nichts darüber bewegt sich, kein Skript gleicht die
  Scrolllage aus (zwei Anläufe dafür fielen in unabhängigen Prüfungen durch und sind entfernt). Eine Zeile, die
  die Leiste verdecken würde, kommt hoch; nach einer Sammelaktion bleiben Seite und Fokus auf der Zeile.
- **Gemeinsame Tabelle (`DataTable`), alle Tabellen der Verwaltung:** Eine per Tastatur fokussierte Zeile steht
  ganz unter dem festen Kopf und über einer Leiste unten; ein Zeigerklick scrollt dadurch nie; ↑ an der ersten
  und ↓ an der letzten Zeile scrollen die Seite nicht mehr (bewusster Preis).

**Prüfungen**

- Unabhängige Reviews, alle eingearbeitet: Server 14.1 bis 14.3 (2 gross), Schnittstelle (Code und Sicherheit),
  Web-Code (5 gross), Nachprüfung der Server-Korrekturen, QA im Browser (Chromium bei 1440, 768, 390 px;
  Firefox bei 1440 px) und Gestaltungsprüfung («erst korrigieren»: sechs Punkte vor dem Zeigen, alle behoben).
- Ein Fehler, den erst die e2e fand: Die Nachprüfung der Auswahl las Ladezustände in der Schreibtransaktion
  über die Job-Queue und wartete auf sich selbst (PATCH hing 26 s). Die Zustände werden jetzt vorher gelesen.
- Nach dem ersten Zeigen vier weitere Runden an den Gestaltungskorrekturen, jede mit unabhängigem Code-Review
  und Prüfung im Browser (Chromium und Firefox, bis sechs Breiten). Letztes Review (Runde 4): «freigegeben mit
  Kleinigkeiten», kein hoher Befund; die Kleinigkeiten sind eingearbeitet (Web-Zweig 40bbabc38), diese letzte
  Einarbeitung hat kein Unabhängiger mehr gelesen.
- **Hänger beim Anlegen einer Quelle (erster PR-Lauf):** `lookupMemo` (`server/internal/live/grants.go`) merkte
  sich nur gelungene DNS-Antworten; ein nicht auflösbarer Stream-Host wurde für jeden Sender neu gefragt, im
  Request selbst (2000 Sender auf einem Host: 30 s auf dem Runner). Fehlschläge werden jetzt je Aufruf gemerkt;
  `TestLookupFailureResolvedOnce`. Betrifft auch echte Instanzen (toter Anbieter, Host nur per VPN auflösbar).
- **Unit-Tests am Zeitlimit (erster PR-Lauf):** drei Tests von `ChannelsTab.test.tsx` zeichneten in jsdom 42
  geladene Zeilen bei jedem Tastendruck; jetzt 22 (190 Sender, Seite 0 unverändert 100). Kein Zeitlimit
  angehoben. Das reichte auf dem Runner nicht (Lauf 50088336534: zwei Tests bei 5139 und 5067 ms). Ursache: Ohne
  Geometrie zeichnet die virtuelle Liste in jsdom alle Zeilen. Jetzt gibt `web/src/test/virtual.ts`
  (`virtualRows()`) den Tests Zeilenhöhe und Fenster (gezeichnete Zeilen 112 → 26), die Wartezeit der Suche ist
  im Test 0, und `rovingTabs` in `DataTable` liest die Bedienelemente jeder Zeile nur noch einmal. Im Lauf
  danach brauchten die drei schwersten Tests 2938, 2424 und 2002 ms.
- **Zwei Testrennen im Server (`internal/live`), kein Produktfehler:** (1) `TestReceiveReleasesEverything`: Die
  Anbieter-Attrappe zählte eine Verbindung erst nach dem Ende des Handlers herunter, der Test las vorher
  (`Upstream.WaitClosed()`); im Fall «source rejects the login» hängt der Zuschauer jetzt vor dem Start an.
  (2) `TestHLSSource`: Die Test-Playlist endete mit `#EXT-X-ENDLIST`; der Empfang gab alle Segmente auf einmal
  weiter, verband neu und begann eine neue Generation, ein eben angehängter Zuschauer bekam das saubere Ende
  nach 5.7 ohne Bytes. Die Attrappe liefert jetzt eine Live-Playlist. Reproduziert mit einem Test auf zwei
  Kernen unter `-race` (vorher 2 Fehler in 300 Läufen, nachher 0 in 1100).
- Lokal grün: Web-Zweig 40bbabc38 `task web:check:fast BASE=3b6eca372`, e2e `admin-tv-channels admin-tv-groups
  admin-jobs` in Chromium und Firefox (76 bestanden); auf 34a9083f8 `task storybook:test` (608) und 16 e2e-Specs
  in beiden Browsern; Gesamtstand e5e66836b `task web:check:fast` (2830 Tests) und `task build`. Server-Zweig
  a0a651c9b: `task server:lint` (0), `go test ./internal/live/...` ok.
- **Nicht gelaufen:** `task ci` lokal auf dem letzten Stand; die PR-CI hat das Ganze geprüft.
- Die Runden nach dem letzten Review (Statuszeile beim Reiterwechsel, leichtere Unit-Tests, `rovingTabs`, die
  zwei Testrennen) hat kein unabhängiger Reviewer gelesen.
- `android-emulator (flow, informational)` war im ersten Lauf rot (nicht im Gate, fehlender Test nicht
  gelesen), in den späteren grün. Der frühere lokale `FAIL` eines `-race`-Laufs von `internal/live` (Ausgabe
  verloren) passt zu den zwei behobenen Testrennen; belegt ist das nicht.

**Bekannte Grenzen und Offenes**

- Alle Aussagen über 25 000 Sender sind begründet, nicht gemessen (Messverbot des Auftrags). dev ist der
  erste Lauf mit echten Mengen, auch für Migration 00108.
- **Meldungen unten** (Marcos Entscheid vom 17. Dezember 2026, «Unten, am Platz der Leiste»): Die
  Erfolgsmeldungen der Reiter «Sender» und «Gruppen» stehen nicht mehr über den Reitern (dort schoben sie die
  Liste um 82 bis 98 px), sondern unten in der ruhigen Zeile der Leiste, mit «Schliessen»; bei stehender
  Auswahl als eigene Zeile über der Leiste. Marco entschied es für Sammelaktionen; die Meldungen einzelner
  Zeilen, der Dialoge und von «Sender ordnen» folgen nach Lesart des Koordinators (Marco gemeldet).
  «Schliessen» gibt den Fokus ohne Scrollen zurück; beim Wechsel auf diese Reiter leert sich die Statuszeile
  der Seite. Unabhängig gelesen: «freigegeben mit Kleinigkeiten», kein hoher oder mittlerer Befund.
- Offen aus dieser Runde: Die Meldung von «Prüfen» im Senderdialog erreicht Screenreader nicht,
  solange der Dialog offen ist (wie vorher). Am Seitenende rückt ein fokussierter Knopf von «Sender ordnen»
  21 px hoch, wenn die Meldung ihn verdecken würde.
- Wackliger e2e-Schritt, zweimal gesehen: Firefox bei 390 px, «moves nothing above it», Schritt «end, the bar
  comes», `scrollY` +142 und +114 nach dem Klick, in Wiederholungen grün. Lesart des Reviews (nicht belegt):
  Die virtuelle Liste misst nach dem Sprung ans Ende noch Zeilen nach und gleicht `scrollY` aus, die Zeilen im
  Fenster bleiben stehen; eine gesetzte Liste kann sich so nicht bewegen. Der Test wartet jetzt, bis die Liste
  steht (`settleList` in `web/e2e/livetv.ts`: Schriften geladen, fünf Bilder ohne Änderung), und urteilt über
  die Lage der Zeilen im Fenster; seither in allen PR-Läufen grün.
- Ein Zuschauer, der sich kurz vor einem Neuverbinden anhängt, kann eine Antwort 200 ohne Bytes bekommen
  (sauberes Ende nach 5.7, bei jeder Quellenart). Ob die Apps danach sofort neu abrufen, ist nicht geprüft.
- Jeder Klick auf eine Auswahl zeichnet alle sichtbaren Zeilen neu; eine Zeilen-Memoisierung in der geteilten
  `DataTable` ist eine offene Frage an Marco, nicht gebaut.
- **Marcos Entscheid vom 17. Dezember 2026:** Eine Ablehnung, die am Seitenende mit dem Fokus in der Leiste
  erscheint, darf die letzte Zeile verdecken, bis man scrollt.
- Viele verschiedene nicht auflösbare Hosts in einer Liste kosten weiter je Host eine DNS-Anfrage im Request.
- Benennt der Anbieter eine Gruppe um, ist sie eine neue, nicht gewählte Gruppe; Wahl und Ausnahmen der alten
  gehen verloren (der Titel ist der Schlüssel).
- «Alle Treffer» bleibt nur, wenn der neue Filter den alten einengt; sonst wird die Auswahl mit einem Satz
  aufgehoben.
- Die Liste «Vorschläge» zeigt keine Sender, die an der Quelle fehlen; die Kachel zählt sie mit.
- Nicht gebaut: Zahlen auf den Reitern (keine Abfrage, die zählt, ohne Listen zu lesen), ein Zeilenmenü auf
  «Gruppen» (`ActionMenu` lässt sich nicht aus der Tab-Reihenfolge nehmen), Reiter bei 390 px bleiben 37 px.
- Nicht geprüft: Abgleich-Ergebnis, Filter «Neu» und Streifen «Unterwegs» mit echten Daten (die Testdaten
  haben keinen Abgleich), Firefox bei 768 und 390 px, Screenreader, echte Berührung. Die 20 weiteren
  Sprachen haben die neuen Texte noch nicht.
- Auffällig unter Last: `useRadio.test.tsx` («stops on a profile change and on logout») fiel einmal bei hoher
  Last aus, einzeln und in den späteren Läufen grün; Ursache nicht untersucht.

## Live-TV: Pakete 2 bis 8 von Konzept 31 lokal gebaut, warten auf Abnahme (11. Dezember 2026)

Zweig `claude/fernsehen-paket-1`, lokal, **nicht gepusht**; PR #280 zeigt noch Paket 1 auf ea35df682.
Marcos Auftrag vom 11. Dezember 2026: alles fertig bauen, auf dev zeigen, CI erst nach seiner Freigabe.
Vertrag 1.59.0 (additiv, 1.58.0 nie veröffentlicht), Migrationen 00102 bis 00105. Kein Tag, kein Release,
nichts auf produktiv oder test. Die Entscheide beim Bau und alle Abweichungen stehen im Konzept, Abschnitt
20.2. Auf dev (CT 192) läuft seit dem 11. Dezember 2026 der Stand 93c8390f7 mit den Daten aus Paket 1
(`--keep-data`, Image `claude-fernsehen-paket-1-93c8390`, Vertrag 1.59.0, Testbetrieb mit einem Empfangsplatz).
Erste Abnahme am 14. Dezember 2026, mit vier Korrekturen und einem Entscheid; seither läuft auf dev der Stand
947939912 (`claude-fernsehen-paket-1-9479399`, `--keep-data`):
- Eine HTTP-Adresse, deren Antwort mit `#EXTM3U` beginnt, wird als HLS gelesen; relative Adressen einer
  Wiedergabeliste gelten ab der Adresse, die nach Umleitungen geantwortet hat. Beides ist nur gegen Attrappen
  geprüft: Marco hat die Liste auf dev während der Abnahme durch eine reine Multicast-Liste ersetzt.
- Das Nachladen der Liste eines laufenden Senders im Browser zählt nicht ans Limit «20 Abrufe in 10 s».
- Ein Browser, dessen erster Abruf der Liste vor dem ersten Segment endete, hinterliess eine Wandlung ohne
  Ablaufzeit (auf dev lief ein ffmpeg ohne Zuschauer weiter). Jeder Abruf der Liste startet jetzt die Ablaufzeit.
- Das Protokoll nennt bei «kein MPEG-TS» die Art der Antwort.
- **Entscheid:** Fernsehen läuft im Testbetrieb genau wie produktiv (Entscheidungsprotokoll, 14. Dezember 2026;
  Konzept 5.11 und 21.5 aufgehoben, Nachtrag in ADR 0057). `SLOUCHCAT_SANDBOX_LIVE_SLOTS` gibt es nicht mehr.
Je Korrektur lokal grün: `go test ./internal/live/... -count=1` und `golangci-lint`; für den Entscheid dazu
`task gen:check`, `task server:lint`, die Tests von `config`, `sandboxguard`, `api` und `cmd`, der Wächterlauf
`go test ./... -run '^TestSandbox'` (46 Tests) und `task web:check:fast`. Auf dev läuft seit dem 14. Dezember auf
Marcos Wort der Multicast-Begleiter (`compose.multicast.yaml`).
Offen aus der Abnahme: Die Wandlung für den Browser schneidet ein Segment je Bildgruppe (kurze Segmente, kurze
Liste). Web und Android behandeln noch ein
409 `sandbox` von Fernsehen, das der Server nicht mehr sendet.
Zweite Abnahme am 15. Dezember 2026 (Stand 1d7804349, `claude-fernsehen-paket-1-1d78043`): Zappen und Senderstart
sind laut Marco deutlich schneller. Befund: Nach vier Sendern in 14 s meldete der Browser 409
`live_conversions_busy`, obwohl niemand sonst schaute; Nachlauf und Nachbarn belegten alle vier Wandlungen.
Korrigiert: Eine Wandlung ohne Zuschauer weicht einem Zuschauer in der Reihenfolge aus 7.2 (Nachbarn, dann
Nachlauf, älteste zuerst); abgelehnt wird nur, wenn jede Wandlung einen Zuschauer hat. Ein Empfang, den nur
noch eine Wandlung liest, gilt als ohne Zuschauer, weicht samt Wandlung und zählt zur Grenze warmer Sender.
Die Protokollzeilen eines Empfangs nennen den Sender (`channel_id`, bei der Wandlung `form=compatible`).
Lokal grün: `go build ./...`, `go vet` und `go test ./internal/live/... -count=1`, die neuen Tests unter `-race`.
Auf dev meldet ein bereitgehaltener Sender seit dem 14. Dezember abends jede Minute `no_multicast_data`.
Die Grenze der Wandlungen (K31-N-10) hatte in der Verwaltung kein Feld; es steht jetzt unter «Einstellungen»
(Karte «Umwandlung für den Browser», 0 bis 16). Lokal grün: `task web:check:fast`, `task e2e:quick --
admin-tv-channels.spec.ts`. Auf dev seither der Stand 072359f57 (`claude-fernsehen-paket-1-072359f`).
Dritter Befund am 15. Dezember: Sender mit MPEG-2-Bild (RTL, SAT.1, ProSieben Schweiz) meldet der Browser als
«Hier nicht abspielbar»; das ist der Stand bis Paket 9. Dazu bekam auf dev jeweils der zuletzt beigetretene
Multicast-Empfang keine Daten (über Nacht einer von acht). Die Ursachensuche fand im Server keinen Auslöser; am
besten passt eine Grenze von etwa sieben gleichzeitig gelieferten Gruppen im Netz, belegt ist sie nicht.
Korrigiert (Stand 45f985c76, `claude-fernsehen-paket-1-45f985c`): Die Zeilen eines gestörten Multicast-Empfangs
nennen `datagrams`, `foreign`, `queue_dropped`, `groups_open` und `groups_delivering`, und jedes Ende eines
Empfangs steht mit `reason` und `delivered` im Protokoll. Ein bereitgehaltener Sender ohne Signal wird je Lauf
einmal und still neu versucht (Konzept 5.7), statt mit sieben Beitritten je Minute. Der Browser wartet auf die
erste Liste 25 s statt 10 s, damit die Antwort des Servers (bis 20 s) ankommt. Ein Abruf, den das Gerät
abbrach, steht im Protokoll als `status=499` statt 200. Lokal grün: `go test ./internal/live/...
./internal/api/...`, `task server:lint`, `task web:check:fast`.
Das Protokoll von dev belegte danach zweimal, dass das Netz von acht beigetretenen Gruppen sieben liefert
(`datagrams=0 foreign=0 groups_open=8 groups_delivering=7`); wo die Grenze sitzt (Router, Anbieter, Switch), ist
offen. Marco setzte die «Plätze» der Quelle auf 7.
Vierter Befund am 15. Dezember: Zappen wieder langsam, die Nachbarsender liefen nie vor. Ursache: Die Regel
prüfte die Art der Quelle (`multicast`) statt die Adresse des Senders; eine echte Multicast-Installation ist
aber eine Liste mit `udp://`-Einträgen. Korrigiert (0a02aa9bd, Stand 294a45bca): Nachbarn und ihre Wandlungen
richten sich nach der Adresse, und Debug-Zeilen nennen, warum ein Nachbar nicht gehalten wird. Dazu
(0eee0a9ae, Stand 7be17e1da, `claude-fernsehen-paket-1-7be17e1`): Die Multicast-Sender einer Liste sind ein
eigener Zugang ohne Anbieterlimit: Vorgabe 8 Plätze, keine Sperre nach dem Start, Aufbau nebeneinander; eine
eingetragene Zahl begrenzt weiter (bei einer gemischten Liste beide Arten zusammen). Geprüft mit Tests in der
Form von Marcos Quelle, nicht an der Quelle selbst.
**Paket 9 (Bild-Umwandlung) ist auf Marcos Wort vom 15. Dezember vorgezogen und gebaut** (Entscheidungsprotokoll,
zwei Zeilen vom 15. Dezember; Konzept 20.2 «Paket 9»; ADR 0059, Nachtrag; Stand e2a08ae07,
`claude-fernsehen-paket-1-e2a08ae`): für Browser MPEG-2, HEVC ohne Decoder und H.264 mit Zeilensprung; Nachbarn
mit neu kodierter Fassung werden vorgeladen; das Handy bekommt sie, wenn es das Bildformat nicht meldet; der
Fernseher bleibt unberührt. Die Wandlung gibt es je Sender in zwei Varianten (Bild kopiert, Bild neu kodiert),
beide zählen zu `maxConversions`. Der Browser meldet `codecs` an der Playlist, den Zeilensprung liest der
Empfang aus dem SPS. Lokal grün je Schritt: `go test ./internal/live/... ./internal/transcode/`
(`TestLiveCompatPicture` mit echtem ffmpeg unter den Live-Grenzen), Vertragstests, `task gen:check`,
`task server:lint`, `task web:check:fast`. Erste Abnahme am 15. Dezember (Marco: «grundsätzlich läuft alles»): MPEG-2-Sender laufen mit QSV; 3+ und zwei
weitere HD-Sender mit Zeilensprung stürzten ab (`Error initializing an MFX session: -4`). Ursache nach dem
Befund: 1 GiB Adressraum. Auf Marcos Entscheid läuft die neu kodierte Fassung ohne Adressraum-Grenze, die festen
Thread-Zahlen entfallen. **Nicht belegt:** die Last. Für die Reviews: Scheitert der Encoder, startet jeder neue
Versuch des Browsers (alle rund 3 s) wieder bis zu vier ffmpeg-Prozesse, weil die Regel «dreimal je Minute» je
Wandlung zählt und nicht je Sender; Reihenfolge der Nachbarn an der Grenze ist
nicht fest; ein 409 kann nach dem Öffnen des Empfangs kommen; eine laufende Variante wechselt nicht.
Auf Marcos Wunsch vom 15. Dezember stehen die Empfangsplätze je Quelle auch unter «Einstellungen» (Karte
«Empfangsplätze», 0074ef50b): je Quelle «x von y belegt» und das Feld «Plätze», gespeichert mit demselben
«Speichern»; Sperrzeit und «Teilt Plätze mit» bleiben im Dialog der Quelle. Lokal grün: `task web:check:fast`,
`task e2e:quick -- e2e/admin-tv-channels.spec.ts`. Offen: Sichtprüfung (design-qa), die vier neuen Texte in den
20 weiteren Sprachen. Ein Werkzeug, das optimale Einstellungen ermittelt, hat Marco am selben Tag erwogen und
wieder gestrichen; nichts gebaut.
Funktionstest am 15. Dezember auf dev (Stand a55f797c3) im Browser, auf Marcos Wort («Teste bitte du alles mal
durch. Deaktiviere bei den Tests jedoch den Sound.»), stumm, ohne Zeit- oder Lastmessung: Senderstart per
Adresse, Zappen vor und zurück über die Sender 1 bis 10, ein nie empfangener Sender aus der Senderliste, Pause
und Fortsetzen, Programmführer, Übersicht, Karte «Empfangsplätze» samt Bereichsprüfung (nichts gespeichert). Alle
elf Sender spielten: H.264 kopiert (1280×720), MPEG-2 neu kodiert (1024×576), 3+, Das Erste und ZDF neu kodiert
mit QSV (1280×720). Im Protokoll von dev dazu: je Sender ein Start der Wandlung, kein Absturz, keine Warnung,
alle Live-Abrufe 200. Nicht geprüft: Handy- und TV-App, Ton, Bildqualität, Last, mehrere Zuschauer. Aufgefallen
für die Reviews: Nach einem Browser-Zuschauer läuft der Nachlauf zweimal (erst die Wandlung, dann der Empfang),
also bis rund doppelt so lang wie eingestellt; Das Erste und ZDF gelten als Zeilensprung, weil ihr SPS ihn
zulässt.
Zwei weitere Aufträge vom 15. Dezember (Entscheidungsprotokoll, Konzept 20.2 «Nachträge»): Lautstärke und Stumm
im Live-Player der Web-App (92a646b9f, auf dev seit `claude-fernsehen-paket-1-36e7b30`) und die Einstellung
«Schnelles Zappen» mit vier Stufen (Vertrag und Server 00088b658, ebfcd51ff; Feld in der Verwaltung
ece4cb5f6, in der Karte «Empfang ohne Zuschauer»).
Lokal grün je Schritt: `go test ./internal/live/... ./internal/api/`, `task gen:check`, `task server:lint`,
`task web:check:fast`, `task e2e:quick -- e2e/tv-channel.spec.ts`. Für die Reviews: Stumm im Live-Player merkt
sich die Sitzung, der Player der Bibliothek nicht; das Popover des Reglers überdeckt «Senderliste»; der e2e-Helfer
`web/e2e/livetv.ts` traf die Playlist seit dem Query `codecs` nicht mehr und ist korrigiert.
Zweiter Funktionstest am 15. Dezember auf dev (`claude-fernsehen-paket-1-110a220`) im Browser, auf Marcos Wort
(«Teste bitte du wieder alles durch, ohne Ton»), ohne Zeit- oder Lastmessung. Geprüft: Zappen über die Sender 1
bis 10 und zurück, Senderliste, Programmführer, alle fünf Reiter der Verwaltung; Lautstärke und Stumm (Regler mit
Pos1, Ende, Pfeilen und Mausrad, Taste `m`, Stumm-Knopf, Tab verlässt den Regler, Pfeile am Regler zappen nicht,
Stumm und Lautstärke bleiben über Senderwechsel und Neuladen); «Schnelles Zappen» in allen vier Stufen, je
gespeichert und an `GET /admin/live/status` abgelesen: `both` hält beide Nachbarn, `next` nur den nächsten,
`direction` den Sender in Zapprichtung (3→2 hält 1, 2→3 hält 4, 3→4 hält 5, 4→3 hält 2), `off` keinen; danach
wieder `both`. Protokoll von dev: kein Absturz einer Wandlung, keine Warnung zum Fernsehen, alle Abrufe 200.
Befunde für die Reviews: (1) Ein Kaltstart von fünf blieb stehen (SRF zwei nach «Vorheriger Sender» unter `next`):
Der Browser holte die Stücke 0 bis 3 innert einer halben Sekunde dreimal neu und rief dann nichts mehr ab; der
Server meldete nichts; in drei weiteren Versuchen nicht wiederholt, Ursache offen. (2) Hat der Regler den Fokus
und blendet die Leiste aus, bleibt der Regler allein sichtbar (gesehen nach Fokus per Skript, mit der Tastatur
nicht nachgeprüft). Nicht geprüft: Handy- und TV-App, Ton, Bildqualität, Last, mehrere Zuschauer.
Vor dem Einspielen lokal grün auf diesem Stand: `task gen:check`, `task server:check:fast`, `task server:lint`,
`task web:check:fast`, `task android:check:fast` (alle mit `BASE=ea35df682`); kein `task ci`.
Der stehengebliebene Start, am 15. Dezember auf Marcos Wort untersucht und behoben («Können wir evaluieren
weshalb? Und das Problem lösen?»). Ursache, im Browser an einem zweiten Fall belegt: Im ersten Bild (IDR) von
Stück 0 fehlten Pakete. Der Server hatte den Zugriffspunkt trotzdem als Startpunkt behalten, Chrome meldete
`PIPELINE_ERROR_DECODE`, die Bibliothek lud dasselbe Stück neu und meldete nach dem letzten Fehler nichts mehr:
Die Seite blieb bei «Sender wird geladen …». Zwei Korrekturen: (1) Server (`784b3d285`): Ein Zugriffspunkt ist
erst Startpunkt, wenn seine Zugriffseinheit vollständig ist; fehlt darin ein Paket, fällt er weg, und der
Zuschauer wartet auf den nächsten. Die Schlusszeile «live reception ended» nennt neu `video_gaps` und
`damaged_raps`, bei Multicast dazu `source_gaps` und `queue_dropped`. (2) Web (`dec9b739e`): Ein Bildfehler
(Element oder hls.js) überspringt das beschädigte Stück, höchstens dreimal in 30 Sekunden; danach übernimmt die
Versuchsfolge der Seite. Andere fatale Medienfehler von hls.js zählen neu als Beschädigung statt als «nicht
abspielbar»; Codec-Fehler bleiben endgültig. Nach dem Merge grün: `go build ./...`, `go vet ./internal/live/...`,
`go test ./internal/live/...`; die Web-Lane meldete `engine.test.ts`, `failure.test.ts`, `playback.test.ts` grün.
Auf dev (`claude-fernsehen-paket-1-41ab307`) ohne Ton nachgeprüft, ohne Zeit- oder Lastmessung: 35 Starts der
Sender 2, 10, 26, 40, 60 und 80, alle spielten. Drei Empfänge hatten je eine Lücke (`source_gaps=7`,
`video_gaps=1`), bei allen `queue_dropped=0`. Bei ZDFneo traf sie das Startbild (`damaged_raps=1`): Der Start
spielte ohne Bildfehler. Bei SRF zwei lag sie ausserhalb des Startbilds: Der Browser meldete einen Bildfehler,
der Player übersprang das Stück und spielte. Der dritte war ein Nachbar ohne Zuschauer. Quelle der Lücken: nicht
der eigene Empfang (`queue_dropped=0`; Kernel auf dev: `rmem_max` 4 MiB, also gilt der gewünschte Puffer,
`RcvbufErrors` 0). Der Kernel zählt seit dem Start des Containers 743 Datagramme mit falscher Prüfsumme
(`InCsumErrors`), die er verwirft. Ob das die Lücken sind, ist nicht belegt: Ein Kontrolllauf mit 27 Empfängen
hatte keine Lücke und keinen neuen Zählerstand. Offen für die Reviews: Eine Lücke nach dem Startbild erreicht
einen neuen Zuschauer weiterhin (der Browser überspringt, die Apps sind nicht geprüft); in einer Pause verliert
der Player beim Überspringen den gespeicherten Puffer.

Pakete 10 und 11, Marcos Auftrag vom 15. Dezember («Kanal Gruppen erstellen und ändern», «Pause über den
Server»; Entscheid mit sieben Antworten in `docs/planning/04-entscheidungen.md`): gebaut, lokal im Zweig, auf
dev als `claude-fernsehen-paket-1-c1b9346`. Nicht gepusht, kein `task ci`, keine Reviews.

- **Sendergruppen (Paket 10):** Migration 00106 (`live_groups`, `live_channel_groups`), Dienst und fünf
  Verwaltungs-Operationen, Reiter «Gruppen», Spalte und Sammelaktionen bei den Sendern, Gruppenwahl der
  Zuschauer nach id in Web und beiden Apps. Belege der Agenten: Go-Tests des Pakets `live`, Vertragstests,
  Vitest, sechs e2e-Specs (`admin-tv-groups`, `admin-tv-channels`, `tv`, `tv-channel`, `admin-tv`,
  `admin-tv-guide`), Live-TV-Tests beider Apps. Auf dev: 17 Gruppen aus den bisherigen Gruppennamen, kein Sender
  ohne Gruppe; Zuschauer sehen 14 (drei ohne gezeigten Sender). Auf dev nichts angelegt, umbenannt oder gelöscht.
- **Streams-Kachel:** Senderlogo und laufende Sendung am Fernseh-Zuschauer (`getAdminLiveChannelLogo`).
- **Pause über den Server (Paket 11, ADR 0060):** Paket `live/pause` (Ordner aus
  `SLOUCHCAT_LIVE_PAUSE_DIR`, Vorgabe `/cache/live-pause`), Operation `setLivePause`, Kopf
  `X-Slouchcat-Live-Behind`, Einstellungen `pauseMinutes` (30) und `pauseBudgetGb` (10, der Server rechnet GiB),
  Web-Player und beide Apps umgestellt, der Pause-Speicher der Apps aus Paket 7 entfernt. Belege der Agenten:
  Go-Tests (auch `-race` für die Pause), Vertragstests, Vitest 326, `tv-channel` und `admin-tv-channels` e2e,
  Live-TV-Tests beider Apps, `fastCheck`, `lintDebug`. Im Integrationsstand: `go build ./...`, `task gen:check`,
  `tsc` grün.
- **Funktionslauf auf dev, Browser, ohne Ton (15. Dezember):** Pause auf SRF 1 (Ordner belegt, Status «pausiert»),
  Fortsetzen an der Pausenstelle ohne Sprung, «Zu Live», Senderwechsel und Verlassen in der Pause: jedes Mal
  endet die Pause, der Ordner ist danach leer. Band «Pause» in den Einstellungen zeigt Ordner, Zustand, Belegung
  und laufende Pausen. Nicht gelaufen: Höchstdauer, voller Ordner, Quellverlust, 409-Gründe, 90 s ohne
  Lebenszeichen, Safari, die Apps am Gerät, die Kachel «Pausiert» in «Streams» (nur der Status dahinter).
- **Offen für die Reviews:** Im Browser steht hinter Live kein sichtbarer Rückstand unter einer Minute, nur
  «Zu Live»; `behindSeconds` zählt im Browser das Ausgelieferte (in der Pause um den Puffer zu klein); ein
  Abbruch ohne Meldung hält Pause und Empfangsplatz bis zu 90 s; der Grund für «nicht brauchbar» steht nur im
  Log; Budget «GB» in den Texten, GiB im Server; Safaris eigener Player lädt in der Pause weiter; die Grenze
  von 2000 Gruppen ist nur mit Attrappe getestet; Media3 in einer langen Pause am Gerät ist nicht belegt
  (Messverbot); die neuen Texte fehlen in den 19 weiteren Sprachen.

Reviews und Senderlogo, 16. Dezember 2026 (Marcos Freigabe vom 15. Dezember für Reviews, `task ci` und Push;
sein Wort zum Player: «Das Logo darf deutlich grösser sein»). Stand auf PR #280 mit diesem Eintrag; auf dev
als `claude-fernsehen-paket-1-d17de9c`.

- **Senderlogo:** Ursache der kleinen Logos war der Server: Er speicherte jedes Logo als Quadrat von 256×256 mit
  durchsichtigem Rand. Neu speichert er es in seiner eigenen Form (`transcode.FitImage`, Datei
  `logo-fit256.webp`, `logo_hash` mit Vorsatz `fit-`, damit kein Gerät die alte Datei aus dem Cache nimmt). Schon
  gespeicherte Logos ersetzt die Aufgabe `live.logos.fetch` beim nächsten Lauf (täglich oder nach einem Abgleich),
  ohne Migration; schlägt der Abruf fehl, bleibt das alte Logo. Im Rahmen des Players steht das Logo vorne über
  beide Zeilen, die Breite folgt dem Bild: Web 55 px hoch, höchstens 137 px breit (Handy-Breite 96 px), Handy-App
  48 dp und höchstens 96 dp, TV-App 72 dp und höchstens 180 dp. Senderliste und Programmführer behalten ihr festes
  Feld. Die Reihenfolge im Rahmen ist Zurück, Logo, Nummer und Name (im Mockup stand die Nummer vor dem Logo).
  Auf dev nicht gesehen: Das Browserfenster des Agenten war abgemeldet; der Lauf der Logo-Aufgabe steht aus.
- **Sechs Reviews, je unabhängig vom Bau** (Befunde und Entscheide in `.omc/plans/k31-reviews-befunde.md`, nicht
  im Repo): Sicherheit (Risiko mittel, 0 kritisch, 0 hoch, 2 mittel, 9 tief), Server Empfang/Wandlung/Pause
  («REQUEST CHANGES», 1 gross), Server Katalog/Verwaltung/Vertrag («APPROVE WITH CHANGES», 3 gross), Web
  («REQUEST CHANGES», 3 gross), Android («REQUEST CHANGES», 2 gross), Gestaltung von Paket 13 (siehe unten). Alle
  bestätigten Befunde sind behoben, jeder mit einem Test, der ohne die Korrektur fehlschlägt. Die Korrekturen
  selbst sind nicht noch einmal unabhängig gelesen.
- **Was sich im Verhalten ändert:** Ohne eingetragene Heimnetze zählen Loopback und die eigenen Netze des Servers
  als unterwegs (Docker-Gateway, rootless Docker, Podman, Docker Desktop, Host-Netz: Heimnetze eintragen;
  `deploy/README.md`, `docs/INSTALLATION.md`). Stellt die Verwaltung eine Quelle auf «Nur im Heimnetz» oder
  engt sie die Heimnetze ein, endet ein Gerät von aussen bei der nächsten Nachprüfung. Das gespeicherte
  Xtream-Passwort gilt nur für denselben Server (Schema, Host, Port); sonst 422 am Feld `xtream.password`, das
  Formular verlangt es dann. Passt die gelernte Sperrzeit eines Anbieters nicht in die Wartefrist des Geräts,
  antwortet der Server sofort 409 `live_slots_busy`; die Sperrzeit läuft nur nach einer echten Verbindung neu an.
  `SessionInfo.liveTv` ist unterwegs falsch, wenn alle Sender «Nur im Heimnetz» sind. `updateLiveChannels` nimmt
  höchstens 5000 Sender je Aufruf (Vertrag 1.59.0, unveröffentlicht), die Web-Verwaltung sendet in Teilen. Ein
  Pause-Ordner, in den Gruppe oder andere schreiben dürfen, gilt als nicht brauchbar. Der Quellen-Dialog prüft
  eine Adresse mit Zugangsdaten erst beim Verlassen des Felds. Pause am iPhone und iPad (Safaris eigener Player)
  geht über den Server; ein fehlendes Stück im Browser ist eine Störung mit «Nochmals», kein «nicht erlaubt».
  TV-App: OK öffnet die Liste, ohne dass das Loslassen sie schliesst (auch Programmführer und Meldung); aus einer
  Meldung sind Senderliste und Programmführer erreichbar. Nimmt eine andere App den Ton, bietet der Player
  «Fortsetzen» und fragt keine Pause beim Server an. Nach 429 beginnt die Versuchsfolge der Apps bei 2 s.
- **Belege:** je Korrektur die Tests der berührten Pakete und `task server:check:fast`, `task web:check:fast`,
  die e2e-Specs `tv`, `tv-channel`, `admin-tv`, `admin-tv-channels`, `admin-tv-groups`, die gefilterten Tests und
  Lint beider Apps und von `core/player` (Meldungen der Agenten). Im zusammengeführten Stand: `go build ./...`,
  `go vet`, `go test ./internal/live/...` und `go test ./internal/api -run 'Live|Contract'` grün. Der Test
  `tv.spec.ts` «programme guide by keyboard» schlug einmal um 23:49 fehl; Ursache war der Fokus (Escape wirkte
  nur im Raster), behoben mit dem Web-Befund zum Programmführer.
- **`task ci` am 16. Dezember, in sieben Teilen nacheinander, gedrosselt:** grün. `ci:workflows` 102 s (auf
  36faab919), `ci:server` 93 s, `ci:relay` 5 s, `ci:android` 326 s (auf 0d0933233; der Lauf davor brauchte für
  `ci:server` 1258 s und war an einem Test rot, siehe unten), `ci:web` 181 s, `ci:storybook` 132 s, `build` 4 s,
  `ci:e2e:parallel` 1405 s mit 2 Shards, 459 und 403 bestanden (auf 8837386a4; seit 0d0933233 nur `web/src` und
  `web/e2e` geändert). Drei rote Anläufe davor: (1) `server:lint`, zwei ungelesene Rückgaben und eine Formatierung
  in Testdateien (75b4b6821). (2) `TestMulticastSilenceSaysWhatArrived`: Der Test las, bevor der Empfänger alle
  Datagramme eingereiht hatte; vor der Sammel-Lesung 1 von 100 Läufen rot, danach häufiger; jetzt wartet er
  (0d0933233, 300 Läufe und 100 mit `-race` grün). (3) Sieben e2e-Tests der Fernseh-Seiten nur in Firefox rot.
  Zwei waren Fehler der Seite: Das Videobild war in Firefox ein Tab-Halt ohne Namen (jetzt `tabIndex={-1}`), und
  die Sendertabelle wich beim Eintreffen einer Suchantwort dem Gerüst, der Fokus ging verloren (jetzt
  `keepPreviousData`). Fünf Tests nahmen Chromium-Verhalten an (Fokusring nach Mausklick, Tab springt am
  Seitenende an den Anfang, Auswahl bleibt nach dem Ziehen) und gehen jetzt mit der Tastatur hinein; nichts
  übersprungen, keine Frist verlängert. Die Bau-Agenten hatten `e2e:quick` nur in Chromium laufen lassen.
- **PR-CI nach dem Push, Lauf 49786871786:** rot an `server tests (rest)`, sonst 27 Checks grün. (4)
  `TestScrubLogAndState` stürzte mit einem Nil-Zugriff ab: Der Test startete den Empfang und hängte danach an;
  seine Quelle scheitert sofort, ein beendeter Empfang nimmt keinen Zuschauer. Lokal in 3000 Wiederholungen nie,
  mit erzwungener Reihenfolge belegt. Dieser Test und `TestRecoveryPanicEndsReception` hängen jetzt vor dem Start
  an, wie `Service.attach` (642b606d4). (5) Beim Nachprüfen meldete die Race-Prüfung einen Wettlauf in
  `TestXtreamLoginFailed`: Der Ende-Rückruf des Empfangs startete die Abfrage nach einer abgewiesenen
  Xtream-Anmeldung erst nach dem Austragen aus `s.recs`. Der Test wartete zu früh, und `Stop` wartete auf einen
  solchen Empfang gar nicht: Die Aufgabe konnte nach dem Stop starten. Jetzt fällt der Entscheid im selben
  gesperrten Abschnitt wie das Austragen und entfällt nach dem Stop (25d68d9d7), mit `TestXtreamNoJobAfterStop`,
  der ohne die Korrektur rot ist (0f6d9aea2). Belege: `go test -race ./internal/live -count=3` grün, 0 Wettläufe;
  `-run TestXtream -count=50` grün. Nicht geändert: `queueLogos` und `RefreshEpg` starten ihre Aufgabe aus einem
  API-Aufruf und prüfen `stopped` nicht (Reihenfolge beim Herunterfahren des HTTP-Servers, kein Empfangsende).
- **PR-CI, zweiter Lauf 49800034213:** rot an drei anderen Stellen. (6) `errcheck` im neuen Test
  `TestXtreamNoJobAfterStop` (`task server:check:fast` prüft keinen Lint; nach Go-Änderungen gehört
  `task server:lint` dazu). (7) `LiveTvLogoTest > theFrameLogoKeepsItsProportion` (Handy-App) las die Breite des
  zweiten Logos, bevor dessen Bild geladen war; lokal nicht nachstellbar, Korrektur nach Codelesung: beide
  Logo-Tests warten auf jedes Logo, das sie prüfen, und `LiveLogoRatios.clear()` trennt die Tests. (8)
  `admin-tv-groups.spec.ts` in Chromium: Nach dem Ziehen per Tastatur liegt der Tab-Halt der linken Liste auf
  der eingefügten Zeile, der Test suchte die erste; lokal vorher 6 von 30 Läufen rot, danach 30 von 30 grün.
  Offen: derselbe Test scheitert in Firefox unter Last etwa einmal in 15 Läufen mit
  `page.goto: NS_BINDING_ABORTED` (zwei direkte Aufrufe hintereinander, Muster an 28 Stellen der e2e-Tests,
  Ursache nicht gefunden).
- **Marcos Test auf dev mit einer grossen Quelle, 16. Dezember abends** (rund 25 000 Sender, 470 Gruppen, er
  braucht etwa zehn): «keine Bilder und EPG Daten», «Ich möchte die EPG Quellen einzeln abrufen können», die
  Gruppen- und Senderverwaltung «bedarf einer Überarbeitung». Befund aus Log und Zwischenspeicher von dev: Der
  Logo-Job holte 24 Minuten lang die Logos aller Sender, auch der inzwischen ausgeschalteten, und der Programm-Job
  wartete dahinter, weil dev mit einem Worker läuft (`SLOUCHCAT_WORKERS: "1"` in `compose.env.yaml`). Gebaut:
  eine Programmquelle einzeln laden (Operation `refreshLiveEpgSource`, `LiveEpgSource.load`, Knopf und Zustand
  je Zeile unter «Programmdaten»); der Logo-Job in Portionen von 100, nur für Sender, die noch an sind, und
  sofort beim Einschalten. Dazu die Wandlung für Browser: Bei fünf von sieben Starts endete ffmpeg nach rund
  einer Sekunde («Neither number of channels nor channel layout specified», die Eingabe endete vor dem ersten
  Tonbild), jeweils bei frisch eingeschalteten Sendern. Die Ursache auf dev ist **nicht bestätigt** (der Log ging
  mit dem Neueinspielen verloren, ein Auszug von 22 Zeilen unterscheidet die Wege nicht). Geschlossen sind drei
  Wege, die so enden: (a) Ein Anbieter schickt beim Start schneller als in Echtzeit, und der Ring räumte weg,
  was ffmpeg noch nicht gelesen hatte; jetzt hält der Ring für den Eingang einer Wandlung, solange sie startet
  (bis ffmpeg aufgeholt hat, höchstens 10 s = `coldStartWait`, nie über die 32 MB hinaus). (b) Eine neue
  Generation des Senders zählte als Absturz der Wandlung; jetzt ein Neustart ohne Zählung (Konzept 5.5). (c) An
  der Obergrenze von 32 MB begann der Eingang am Einstiegspunkt, der als nächster wegfällt (`feedMargin`, 2 s,
  eine Einstellung, kein Messwert). Dazu zwei Log-Zeilen für die Diagnose: «live conversion restarted» mit Grund
  (`reconnect`, `format_change`, `clock_jump`) und auf Stufe Debug «live fetch ended by the server». Unabhängig
  geprüft in zwei Lesungen: Die erste Fassung von (a) hielt den Ring über die ganze Laufzeit einer Wandlung
  (bis 32 MB Rückstand statt 8 s, gegen Konzept 5.4) und ist auf den Start begrenzt worden; Urteil danach
  «merge». Offen als Grenze: Die Erkennung «ffmpeg hat aufgeholt» nimmt die Linux-Vorgabe von 64 KiB für eine
  Leitung an; auf einem Kernel mit 64-KiB-Seiten endet der Halt zu früh (Verhalten wie vor der Korrektur).
  Konzept 5.4 und 5.5 tragen den Nachtrag. Auf dev als `claude-fernsehen-paket-1-d17de9c`.
- **Senderverwaltung für grosse Quellen:** Mockup und Notizen auf dem Zweig `claude/fernsehen-senderverwaltung`
  (`docs/planning/mockups/31-live-tv-senderverwaltung/`), nach einer unabhängigen Prüfung überarbeitet. Kern: Von
  einer Quelle kommt nichts von selbst herein; aus ihrer Senderliste markiert der Betreiber Gruppen oder Sender.
  Marcos Entscheide vom 16. Dezember: Herausnehmen aus einer gewählten Gruppe ist eine Ausnahme, die Gruppe folgt
  weiter; neue Sender einer gewählten Gruppe kommen eingeschaltet ins Angebot; eine gewählte Gruppe bekommt den
  Vorschlag einer neuen Gruppe mit dem Namen ohne Präfix; gebaut wird nach dem Merge dieses Pull Requests als
  eigenes Paket.
- **Bewusst offen:** Die Zeit eines Pause-Abschnitts ist auf einen Ringblock genau (höchstens 512 Pakete; genauer
  ginge nur mit neuer Logik, die ohne Messung nicht prüfbar ist). Sind alle Nummern 1 bis 99999 vergeben, lehnt
  ein Abgleich einen neuen Sender ohne Nummer weiter ab (ein Sender ohne Nummer hiesse Vertrag, Web und Apps
  ändern). «Zu Live» in den Apps bricht eine hängende Pause-Meldung ab; hat der Server sie schon gelesen, kann er
  sie nach «live» verarbeiten. Das Logo im Rahmen ändert beim ersten Laden seine Breite (danach merkt sich die
  App die Form). Die Senderliste hält im Web einen Platz fürs Logo frei, in den Apps nicht. `LiveTvViewModel.kt`
  und `LiveTvProgramme.kt` sind zwischen den Apps kopiert (Zusammenlegen nach dem PR). Der Film-Player der
  Handy-App liest TalkBack nur beim Öffnen. Der Begleiter reicht dem Server einen UDP-Socket aus dem Netz des
  Hosts (Restrisiko im Nachtrag zu ADR 0059). Zwei Befunde des Empfangs-Reviews trafen nicht zu (Wandlung nach
  Stop, Beitrittsgrenze des Begleiters), mit Begründung im Bericht. In Firefox sieht, wer erst klickt und dann
  mit den Pfeiltasten weitergeht, keinen Fokusring (Fokus per Skript; betrifft das geteilte `web/src/ui/spatial.tsx`,
  eigener Entscheid). Firefox hebt im Gruppen-Werkzeug die Auswahl nach dem Ziehen auf, Chromium behält sie.
- **Für Marco zu entscheiden, eilt nicht:** Ein Konto kann mit vier Pausen das ganze Pause-Budget belegen. Test
  und dev tragen nach dem Auffrischen die IPTV-Zugangsdaten von produktiv.
- **Nicht geprüft:** nichts davon auf einem Gerät (Handy, Fernseher, iPhone); laut Android-Review ohne Gerät nicht
  verlässlich: Loslassen von OK auf echten Fernbedienungen, Ton-Verlust an eine andere App, Media3 in einer langen
  Pause, Netzwechsel, Schriftgrösse 200 % am Bildschirm. Keine Messung (Messverbot).

Paket 13, Marcos Auftrag vom 15. Dezember nach der Abnahme der Pakete 10 bis 12 am Handy («Ich möchte, dass der
LiveTV Player sich an dem orientiert wie bei normalen Medien. Es soll überall gleich oder zumindest ähnlich
aussehen.»; Entscheidungsprotokoll, letzte Zeile; Konzept 11.5 «Form» und Nachtragstabelle), gebaut am
16. Dezember 2026, lokaler Stand 536bb914e und dieser Eintrag:

- **Weg:** Vergleich der beiden Player im Code, Mockup-Vergleich `docs/planning/mockups/31-live-tv-player/`
  (Film-Player heute, Live-TV heute, A «Gleicher Rahmen», B «Nur Feinschliff»), Marcos Wahl «Variante A: Das
  Senderlogo soll angezeigt werden.», dazu Vollbild-Knopf im Browser «Ja» und die übrigen Punkte «wie im
  Mockup». Am Tag davor hatte Marco auf Rückfrage Reviews, `task ci` und Push freigegeben («Ja, freigeben»);
  der Start der Reviews wurde für diesen Wunsch angehalten und folgt danach.
- **Web:** `LiveFrame` ersetzt die alte Einblendung: oben Zurück, Nummer, Senderlogo, Name, «LIVE» oder
  Rückstand, «Jetzt · Sendung», rechts Vollbild (neu, Knopf und `f`); unten Pausenzustand mit «Zu Live»,
  «Danach», Fortschritt der Sendung mit Marke für Live (`progressbar`, nicht ziehbar), Knopfleiste; schmale
  Fenster im Handy-Layout des Players. Werte aus `PlayerChrome` übernommen, `web/src/ui` unverändert.
- **Android:** Die Teile des Film-Players liegen je App in `player/PlayerChrome.kt` und tragen beide
  Bildschirme; der Film-Player sieht aus wie zuvor. Handy: Rahmen des Players, hochkant bleibt Bild oben und
  Liste unten. TV: nur das Aussehen (Verlauf, Titel, Uhr mit «Endet um», Balken), nichts fokussierbar, Tasten
  unverändert. `core/player` unberührt, keine neuen Texte.
- **Belege der Agenten:** Web `task web:check:fast` grün, `vitest run src/features/livetv` 133 Tests,
  `E2E_PORT=8497 task e2e:quick -- e2e/tv-channel.spec.ts e2e/tv.spec.ts` 10 von 10 (neuer Tastaturtest des
  Rahmens). Handy `:app-mobile:testPlayDebugUnitTest --tests '*LiveTv*' --tests '*Player*'` grün
  (`LiveTvScreenTest` 51), `lintPlayDebug` 0 Fehler; TV `:app-tv:testDebugUnitTest` mit demselben Filter grün
  (`LiveTvScreenTest` 23), `lintDebug` 0 Fehler. Die Tests des Film-Players blieben grün.
- **Durchsicht, getrennt vom Bau:** design-reviewer «ACCEPT WITH CHANGES», kein Blocker; behoben: Handy
  hochkant sprang beim Ein- und Ausblenden (Rahmen bleibt jetzt im Layout), Sendername schrumpfte hinter Live
  (Abzeichen in der zweiten Zeile), Ladetext verdrängte «Nächster Sender» bei 200 %; TV: Einblendung blieb
  neben der offenen Senderliste, Ziffernfeld verdeckte die Uhr, «Pausiert» wurde nicht angesagt; Web:
  Ziffernfeld verdeckte Vollbild, Einblendung bei Fokus per Code, Pausenzustand und Rückstand für
  Screenreader. Die Korrekturen hat noch niemand unabhängig nachgeprüft.
- **Auf dev gesehen (Browser, stumm, ein Sender):** der Rahmen mit Senderlogo, «LIVE», «Jetzt», «Danach»,
  Balken und Knopfleiste, Stand vor den Korrekturen der Durchsicht.
- **Nicht geprüft:** Kein Android-Bildschirm wurde auf einem Gerät oder Emulator angesehen; Abstände,
  Einblenden und die Marke am Balken stehen dort nur im Code und in Robolectric-Tests. Im Browser ungeprüft
  mit echtem Bild: Pause und Rückstand, schmale Ansicht, Vollbild; Firefox und Safari. Die e2e-Umgebung hat
  kein Bild und ein Logo von 1 Pixel.
- **Offen für die Reviews:** Der Rückstand am Balken im Browser liess sich ohne Bild nicht durchgängig testen;
  die mittleren Knöpfe in der schmalen Browser-Ansicht haben über hellem Bild keinen Grund (wie beim
  Film-Player); dunkle Senderlogos haben keine Unterlage; Vollbild sitzt schmal oben rechts (Mockup), beim
  Film neben der Zeit; «LIVE» gefüllt im Browser, umrandet in den Apps; Rückstand «−4:12» im Browser,
  «4:12 hinter Live» in den Apps; hochkant ist der Bildbereich am Handy etwas höher als 16:9; im Browser
  kann bei Handybreite ein sehr langer Sendername unter dem Ziffernfeld laufen (nur Text, kein Knopf).

Paket 12, Marcos Auftrag vom 15. Dezember nach dem Ansehen des Reiters «Gruppen» («besseres Tool um die Sender
in den Gruppen zu verschieben», «Gruppen komplett ausblenden»; Entscheid mit drei Antworten in
`docs/planning/04-entscheidungen.md`): gebaut, lokal im Zweig, auf dev als `claude-fernsehen-paket-1-d4fd698`.

- **Gebaut:** Migration 00107 (`live_channel_groups.position`, `live_groups.hidden`), `effectiveOn` als eine
  Stelle für «wirksam an», sofortiges Ende von Abrufen und Pausen bei jedem Neuladen des Katalogs (behebt auch:
  ein ausgeschalteter Sender endete bisher erst über die Nachprüfung), `LiveGroup.channelIds`,
  `listLiveGroupChannels`, `placeLiveGroupChannels`; im Web der Baustein `DragList`, das Werkzeug mit zwei
  Spalten und der Schalter «ausgeblendet» im Reiter «Gruppen», Marke «Gruppe ausgeblendet» am Sender; Web-Player
  und beide Apps ordnen eine Gruppe nach `channelIds`.
- **Belege der Agenten:** Go-Tests `live`, `store` (00106, 00107), Vertragstests, `task gen:check`; Vitest 310,
  `task storybook:test` 582, e2e `admin-tv-groups`, `tv`, `tv-channel`, `admin-tv-channels`; Live-TV-Tests
  beider Apps, `task android:check:fast`. Im Integrationsstand `0d8ac44b7`: `task server:check:fast` grün
  (61 Pakete; ein erster Lauf des Agenten war rot, das Paket ist nicht festgehalten, nicht wiederholt).
- **Funktionslauf auf dev (Browser, an einer eigenen Testgruppe, danach gelöscht):** zwei Sender per Knopf
  aufgenommen, einen dritten mit der Maus aus «Alle Sender» gezogen, in der Gruppe mit der Maus geordnet (die
  Zuschauerliste lieferte die neue Folge), Gruppe ausgeblendet (fehlt bei den Zuschauern, die Sender bleiben
  über ihre andere Gruppe an). Marcos Gruppen und ihre Reihenfolge blieben unverändert.
- **Nicht gelaufen:** ein Sender, dessen einzige Gruppe ausgeblendet wird (nur in Go-Tests); Ziehen mit der
  Tastatur ausserhalb der e2e-Specs; Firefox und Safari; Zappen in einer umgeordneten Gruppe mit Bild; die Apps
  am Gerät.
- **Offen für die Reviews:** Ablegen zwischen zwei Zeilen landete beim Ziehen aus der anderen Spalte am Ende
  (einmal versucht, Ablagestelle nicht sicher getroffen); nach dem Löschen der links gewählten Gruppe bleibt
  ihre id in der Adresse; `placeLiveGroupChannels` nummeriert je Sender in einer eigenen Anweisung (nicht
  gemessen); das Vorladen im Browser folgt der Quelle, nicht der Gruppe; Kopieren nur per Knopf; die neuen
  Texte nur in de und en; 11.6 des Konzepts beschreibt das Werkzeug noch als Soll.

- **Server:** Multicast über den Begleiter `slouchcat multicast` (`deploy/compose.multicast.yaml`) mit
  Freigaben je Quelle; M3U per Adresse und Datei, Xtream, HLS-Quellen, Abgleich von Hand und nach Zeitplan;
  Empfangsplätze je Zugang, Bereithalten, Nachlauf, Nachbarn; Form «Kompatibel» und HLS für den Browser;
  Programmdaten, Logos; Übersicht mit Problemen, Favoriten, «Nur im Heimnetz», Kennung je Quelle.
- **Web:** Verwaltung `/admin/tv` mit Übersicht (Zustand, Plätze, Zuschauer mit «Beenden», Probleme), Quellen,
  Freigaben, Sendern (Suche, Filter, «Prüfen»), Programmdaten und Einstellungen; `/tv` und `/tv/$channelId`
  mit hls.js, Zappen, Jetzt/Danach, Programmführer, kurzer Pause und Favoriten; Fernsehzuschauer auf «Streams».
- **TV-App:** Liste über dem Bild, Zappen mit Tasten und Ziffern, Jetzt/Danach, Logos, Programmführer,
  Pause bis 30 min, Favoriten (langes OK), Tonspur.
- **Handy-App:** Liste und Vollbild, Wischen, Jetzt/Danach, Programmführer, Pause solange die App sichtbar
  ist, Favoriten, Tonspur.
- **Offen:** Abnahme auf dev durch Marco. Nach seiner Freigabe: unabhängige Durchsichten, `task ci`,
  Push, PR-CI. Paket 9 erst nach der Abnahme der Pakete 1 bis 8. Offene Frage an Marco: Mit
  `SLOUCHCAT_TRUSTED_PROXIES=private` gelten Geräte, die direkt auf den Server zugreifen, als ausser Haus.
- **Grenzen:** Nichts lief auf einem Gerät, einem Emulator oder mit einem echten Strom im Browser; kein
  echter Anbieter, keine echte Multicast-Gruppe, kein echter Begleiter-Container, kein Image-Bau mit ihm.
  In den Tests des Dienstes lief statt ffmpeg eine Attrappe (Form «Kompatibel», Logos); Firefox und
  Safari ungeprüft.
  Für keine Zahl gibt es einen Messwert (Konzept 20.2, «Nicht geprüft»).

## Live-TV: Paket 1 von Konzept 31 gebaut, wartet auf Abnahme und Merge (10. Dezember 2026)

Zweig `claude/fernsehen-paket-1`. Marcos Bauauftrag vom 10. Dezember 2026 gilt für **Paket 1 (Kern:
ein Sender auf dem Fernseher)**; die Pakete 2 bis 9 brauchen je ein eigenes Wort. Vertrag 1.58.0
(additiv), Migration 00101. Kein Tag, kein Release, nichts auf produktiv oder test; auf dev läuft
der Zweig seit dem 11. Dezember 2026 zur Abnahme. **Nichts
gemessen, nichts ausprobiert, kein echter Anbieter**: geprüft ist mit Tests an nachgestellten
Gegenübern und einer Uhr-Attrappe; wie schnell ein Sender startet, zeigt erst Marcos Abnahme.

- **Server** (`server/internal/live`): Empfänger für MPEG-TS über HTTP, Paketprüfer, Ring im
  Arbeitsspeicher (rund 8 s, höchstens 32 MB), Verteilung an Zuschauer, Generationen,
  Lebenszeichen, Erholung mit begrenzten Versuchen, Empfangsplätze. Strom-Endpunkt
  `GET /live/channels/{channelId}/stream` (`video/mp2t`, `scoped`, `app` und `tv`) mit der
  Reihenfolge der Prüfungen aus 5.8 (404 zuerst), Senderliste `GET /live/channels`, Verwaltung
  `/admin/live/sources`. Schauzeit in `live_watch_time`, Fernsehen zählt als Strom für das Limit.
- **Recht «Fernsehen»** auf Konto, Profil und Einladung (`live_tv`; Administratoren an, Gäste aus,
  Profile mit Altersgrenze aus). Entzug, Abmelden, Profilwechsel, Löschen und widerrufene
  Sitzungen beenden den Strom sofort, sonst die Nachprüfung alle 60 s.
- **Verwaltung:** Seite `/admin/tv` mit einem Feld (Name, Adresse); die Adresse wird versiegelt
  gespeichert und nie zurückgegeben. Schalter in Konto, Einladung und Profil.
- **TV-App:** Eintrag «Fernsehen» in der Leiste (nur mit Recht) spielt den ersten Sender über einen
  langen Abruf; eigene Versuchsfolge, Meldungen, Abstand zu Live über das Tempo. Die Handy-App und
  der Browser spielen noch nicht (Pakete 3 und 4).
- **Sicherheit:** Zugangsdaten in keiner Antwort und keinem Log (Schwärzung in `logging`, Scrubber
  in `live`), Verbindungen nur über `netguard` mit Prüfung jeder Verbindung, im Testbetrieb
  Empfänge nur nach `SLOUCHCAT_SANDBOX_LIVE_SLOTS` (Vorgabe 0; Art `live` im Wächter, Zeile 11 in
  Konzept 29 Tabelle 8.1, Nachtrag zu ADR 0057, Regeln 10 und 13).
- **Grenzen von Paket 1** (Konzept, Abschnitt 20.1): Adressen im Heimnetz werden abgewiesen
  (Freigaben und Multicast kommen mit Paket 2), ein Empfangsplatz je Quelle, kein Zappen, keine
  Liste, kein «Nur im Heimnetz». Globale IPv6-Adressen des Heimnetzes gelten erst mit Paket 2 als
  lokal. Profile mit Schauzeit- oder Stromgrenze lesen beim Zulassen bis zu zweimal aus der
  Datenbank.
- **Geprüft:** vier unabhängige Prüfungen (Code und Sicherheit am Kern, API/Rechte/Web, TV-App);
  alle Befunde behoben oder in 20.1 begründet zurückgestellt. `task ci` auf dem fertigen Zweig.
- **Abnahme auf dev:** Auf Marcos Wort am 11. Dezember 2026 mit
  `scripts/env/dev-deploy.sh claude/fernsehen-paket-1 --replace` eingespielt (frische Kopie von
  produktiv, Migration 00101 angewendet, healthz mit Vertrag 1.58.0). Weil dev im Testbetrieb
  läuft, steht `SLOUCHCAT_SANDBOX_LIVE_SLOTS: "1"` in der `compose.env.yaml` von dev. Die Abnahme
  braucht eine frei erreichbare Adresse eines MPEG-TS-Stroms. Nur am echten Gerät zu sehen: ob
  die Tempo-Regelung bei diesem Strom greift. Der erste Versuch am 10. Dezember brach vor der
  ersten Änderung ab, weil produktiv (CT 190) seit dem Neustart von pve2 am 5. Dezember gestoppt
  war; Marco liess CT 190 am 11. Dezember starten.
- **Nebenbei behoben:** Die Liste der Einladungen trug Wunschrecht und Wunschlimit nicht mit.
  Go 1.27.5 und `golang.org/x/net` 0.64.0 wegen GO-2026-7037, -7038, -7039, -7049, -7051 und
  -7052 (seit dem 11. Dezember 2026 von `govulncheck` gemeldet, auch auf `main`).

## Live-TV: Konzept 31 freigegeben (10. Dezember 2026)

Zweig `claude/fernsehen-neustart`, PR #279 (Aufräumen, Konzept, Freigabe). Marco hat Konzept 31 am
10. Dezember 2026 mit den fünf Empfehlungen freigegeben (Frage 40 im Entscheidungsprotokoll).
**Live-TV ist im Umfang von Konzept 31 eine benannte Ausnahme von den Nicht-Zielen** (Spec, Plan,
`CLAUDE.md` Regel 11). Es gibt noch keinen Code, keine Migration, keine Vertragsänderung.

- **Papiere:** `docs/planning/31-live-tv/README.md` (Konzept, Fassung 2, 22 Abschnitte,
  Anforderungen `K31-F`, `K31-N`, `K31-S` mit Abnahme), `pruefung.md` (unabhängige Prüfung durch
  Kritiker, zweiten Architekten und Sicherheitsprüfer und was daraus folgte),
  `auftrag-2026-12-10.md` (Marcos Auftrag im Wortlaut), ADR 0059 (Status «angenommen»).
- **Weg dahin:** Recherche an Standards, Dokumentation und Quelltext freier Software, Vergleich von
  sechs Architekturen, Konzept, drei unabhängige Prüfungen, eine Überarbeitung. Nach Marcos Verbot
  **nichts gemessen, nichts ausprobiert, kein Prototyp, kein Zugriff auf produktiv, test oder dev**;
  alle Zeiten sind Schätzungen oder Ziele und so gekennzeichnet.
- **Kern:** ein Empfang je Sender im Server, MPEG-TS wie empfangen in einem Ring im Arbeitsspeicher,
  Android über einen langen HTTP-Abruf, Browser über Segmente mit dem vorhandenen hls.js,
  Multicast über einen Begleiter im Host-Netz, Pause nur im Gerät.
- **Entschieden mit der Freigabe** (Konzept, Abschnitt 21): Begleiter im Host-Netz für Multicast
  (21.1), hls.js und kurze Pause im Browser (21.2), Bild-Umwandlung für Browser als Paket 9 nach
  den Paketen 1 bis 8 (21.3), Schalter «Nur im Heimnetz» je Quelle (21.4), im Testbetrieb Empfänge
  nach `SLOUCHCAT_SANDBOX_LIVE_SLOTS` (21.5).
- **Danach:** Bauauftrag für Paket 1 am selben Tag (Abschnitt oben). Die Arbeitszweige und
  Unterlagen des verworfenen Konzepts 30 sind auf Marcos Wort gelöscht.

## Live-TV: Konzept 30 verworfen, Altlasten entfernt (10. Dezember 2026)

Zweig `claude/fernsehen-neustart`. Marcos Auftrag vom 10. Dezember 2026: Live-TV beginnt noch einmal
vollständig von vorne; alle bisherigen Konzepte, Architekturentscheide, Annahmen und Freigaben sind
aufgehoben (Entscheidungsprotokoll, Eintrag vom selben Tag). **Live-TV ist wieder ein Nicht-Ziel**
(Spec «Non-Goals», Plan, `CLAUDE.md` Regel 11); Frage 39, die Entscheide LTV-001 bis LTV-024 und
ADR 0058 gibt es nicht mehr.

- **Entfernt:** `docs/planning/30-live-tv/` (Konzept 30 samt Anhang), ADR 0058,
  `docs/perf/live-tv-stufe-0.md`, die Ausnahme für Live-TV in Regel 11, Spec und Plan, Frage 39 samt
  Nachtrag (ersetzt durch den Eintrag vom 10. Dezember 2026) und die Statusabschnitte vom 5. und
  8. Dezember 2026.
- **Kein Code betroffen:** In `main` lag von Konzept 30 nur Dokumentation. Vertrag (1.45.0),
  Migrationen, Server, Web-App, Android-Apps, CI und Deploy sind unverändert; Webradio ist nicht
  berührt. Der begonnene Bau von Stufe 1 und die Messzweige von Stufe 0 waren nie in `main`.
- **Stehen gelassen:** der Abschnitt zum Rückroll von Konzept 28 gleich unten (er erklärt Version
  1.57.0 und den Nachzug), die Listen der Nicht-Ziele in älteren Papieren und
  `docs/perf/idle-rss.md` (nennt die damaligen Aufträge `livetv.*` als Umstand der Messung).
- **Die Nummern bleiben verbraucht:** Konzept 30, Frage 39, ADR 0058.

## Live-TV zurückgerollt: Konzept 28 und sein Bau verlassen `main` (5. Dezember 2026)

Zweig `claude/live-tv-rueckroll`. Marcos Entscheid vom 5. Dezember 2026 (Entscheidungsprotokoll,
Eintrag vom selben Tag): Live-TV wird von vorne begonnen, der bisherige Bau ist nicht brauchbar, das
Konzept geht mit. **Live-TV ist wieder ein Nicht-Ziel** (Spec «Non-Goals», `CLAUDE.md` Regel 11),
Frage 37 und ADR 0046 gibt es nicht mehr.

- **Baum:** auf dem Stand des Merges von PR #250 (`07656a58`, Version 1.45.1, letzter Stand ohne
  Live-TV), als ein Commit, kein Revert-Stapel. Weg sind `server/internal/live`, `store/liveq`, die
  Migrationen ab 00087, die Live-Teile von Vertrag, Web, Handy- und TV-App, `docs/planning/28-live-tv/`,
  die Mockups und ADR 0046. Die 18 Merges #242 und #251 bis #269 sind damit ohne Wirkung; ihr Verlauf
  bleibt in `main` lesbar.
- **Nachgezogen:** PR #266 (Speicher nach dem Start einmal zurückgeben, `docs/perf/idle-rss.md`), die
  eine Änderung ohne Live-TV aus der Zwischenzeit.
- **Versionsstellen** auf 1.57.0 (`deploy/`); der Vertrag ist wieder 1.45.0, der eingefrorene
  Vertragsstand der Apps bleibt `v1.45.0`. Die Nummern 1.46 bis 1.56 bleiben verbraucht.
- **Gemergt und aufgeräumt am 5. Dezember 2026** (Marcos Wort «Ja, mergen»): PR #271, Merge
  `914105993`, CI-Lauf 47527104063 grün. Danach in dieser Reihenfolge: Tags und GitHub-Releases
  v1.46.0 bis v1.56.0 (mit v1.54.1), `candidate`, `app-v1.1.0` und `tv-v1.1.0` gelöscht
  (`gh release delete --cleanup-tag`); PR #270 geschlossen; die Zweige `claude/live-tv-*`,
  `claude/release-1.46.0`, `claude/release-1.54.1`, `claude/apps-1.1.0` lokal und auf GitHub samt
  Worktrees gelöscht. **«latest» ist weiter 1.45.1**, produktiv (CT 190) nicht betroffen. **Offen bei
  Marco:** die Images dieser Kandidaten in GHCR löschen (die Sitzung hat kein `packages`-Recht).
- **Nachzug (Zweig `claude/rueckroll-nachzug`):** Drei Änderungen ohne Live-TV steckten in Live-TV-PRs
  und fehlten nach dem Rückroll: `scripts/env/dev-deploy.sh` liest einen leeren Update-Kanal als
  keinen Kanal (sonst bricht jedes Einspielen auf dev bei Riegel (c) ab, so geschehen beim ersten
  Versuch, dev auf `main` zu setzen); Go 1.27.4 wegen GO-2026-6859; `govulncheck` aus `go.mod` in
  der CI und kin-openapi 0.148.0. Alles andere aus den 18 Merges gehört zu Live-TV und bleibt weg.
- **dev (CT 192):** nach dem Merge des Nachzugs mit `scripts/env/dev-deploy.sh main --replace` auf
  `main` gesetzt (die Daten von dev, darunter die Quelle von Init7, sind weg; von Marco in Kauf
  genommen).
- **Belege:** `task ci` auf dem Zweig (im Pull Request).

## Konzept 29 Stufe 3: ein Tag ist ein Kandidat, «latest» setzt die Freigabe (29. November 2026)

Zweig `claude/drei-umgebungen-stufe-3`. Stufe 3 von Konzept 29 «Drei Umgebungen»
(`docs/planning/29-drei-umgebungen.md`, Abschnitte 5, 6, 13, 14 und 20; Frage 38; ADR 0056). Kein
Code des Servers, kein Vertrag, keine Migration: die zwei Läufe, ihre Skripte, Regeln und
Dokumente. **Gemergt, abgenommen und freigegeben:** PR #249, Merge `25bd75e1`, Tag `v1.45.1`,
Release-Lauf 46225662115, Freigabe-Lauf 46226461777; **1.45.1 ist «latest».** Der erste Kandidat
war die Abnahme und ging den ganzen Weg (Belege in `docs/dev/UMGEBUNGEN.md`, «Abnahme von
Stufe 3»). Marcos Auftrag vom 29. November 2026 deckte Tag und Freigabe-Lauf für diesen einen
Kandidaten; **ab jetzt gilt F-1: jedes Release auf sein Wort.**

- **`release.yml`:** Ein Tag `vX.Y.Z` wird eine Vorabversion ohne «latest» und ohne `:latest`. Der
  Lauf stellt den Zeiger `candidate` (`…/releases/download/candidate/manifest.json`) auf den
  Kandidaten, wenn dessen Version höher ist als «latest», und legt das Zeiger-Release an, wenn es
  fehlt. Der Zeiger geht nie rückwärts; ein neu gestarteter Lauf baut nichts und repariert nur
  den Zeiger. Ein verdrängter Kandidat bekommt den Vermerk «nicht freigegeben, ersetzt durch …».
  Läufe stehen in der Gruppe `release` an, keiner wird abgebrochen.
- **`promote.yml`:** von Hand gestartet, `version` und `dry_run` (Vorgabe `true`), nur vom
  Standardzweig. Sechs Prüfungen (Eingabe, laufende Release-Läufe, Zeiger und ganzes Manifest samt
  Compose-Dateien, Vermerk, kein Rückschritt, Herkunftsnachweis), dann `:latest` an beide Images
  nach Digest, Kontrolle, «latest» am Release.
- **Skripte mit Selbsttests** in `task ci:workflows`: `.github/scripts/release-lib.sh`,
  `release-pointer.sh`, `promote.sh`.
- **Regeln:** `CLAUDE.md` (vierte Teststufe: Abnahme am Kandidaten auf test; Tag und Freigabe nur
  auf Marcos Wort), `docs/dev/SETUP.md`, `docs/dev/HANDOVER.md` (Weg eines Releases, Reparaturen,
  Eilkorrektur auf `release/X.Y`), `docs/dev/VERTRAEGLICHKEIT.md`; `task server:freeze:x-clients`
  verlangt `REF`. Der Vertragsstand der Apps ist bei `v1.45.0` eingefroren (124 Operationen).
- **Versionsstellen** auf 1.45.1 (`deploy/`); der Vertrag bleibt 1.45.0.
- **Abweichungen vom Papier:** Abschnitt 20, C-1 bis C-16. Die wichtigste Regel daraus: Getaggt
  wird nur ein Commit, der Stufe 3 trägt; ein Tag auf einem älteren Commit liefe mit dem alten
  `release.yml` und würde sofort «latest» (Eilkorrektur darum auf `release/X.Y` mit den Läufen von
  `main`).
- **Reviews, getrennt vom Bau:** Code (APPROVE WITH CHANGES), Durchlässigkeit (ein kritischer
  Befund, der nur als Regel lösbar ist, drei weitere; behoben), Nachprüfung (PASS WITH REMARKS,
  eingearbeitet).
- **Abnahme (29. November 2026, 05:38 bis 05:54):** Nach dem Tag war `v1.45.1` Vorabversion,
  «latest» blieb 1.45.0, der Lauf legte das Zeiger-Release an. test meldete über den echten Zeiger
  «1.45.1 verfügbar» und installierte über die Update-Funktion (16 s, der Begleiter zog sich
  nach). `promote.yml`: Probelauf 46226290848 grün, Gegenprobe 46226377381 («the pointer names
  1.45.1, not 1.45.0»), scharf 46226461777 (`:latest` beider Images auf den Digests des
  Manifests, «v1.45.1 is latest»), Gegenprobe 46226625902 («not higher than latest»). Was nur am
  echten Repository zu sehen war, hat in diesen Läufen gehalten.
- **Abweichungen bei der Abnahme** (Abschnitt 20, D-1 bis D-5): Der Bau hat den Kandidaten selbst
  auf test geprüft und freigegeben (Marcos Auftrag); an produktiv ist nichts abgefragt; die Digests
  des Probelaufs stehen nur in der Zusammenfassung des Laufs; der Rückfall über die API ist mit
  dem Code des Servers auf dem Entwicklungsrechner belegt; dass der Begleiter den Zeiger las, ist
  nur aus seinem Kanal und dem Ergebnis abgeleitet. Neu gesehen: Die Download-Adresse von «latest»
  hinkte der Freigabe gut eine Minute nach (eine Messung).
- **Bei Marco:** produktiv über die Update-Funktion auf 1.45.1 heben; ein Tag-Ruleset auf
  `refs/tags/v*` und ein Zweig-Ruleset auf `release/*` (heute ungeschützt). **Folgearbeit:** Der
  Probelauf von `promote.yml` schreibt die Digests auch ins Protokoll.

## Konzept 29 Stufe 2: Container test und dev, Auffrischen, Einspielen auf dev (29. November 2026)

Zweig `claude/drei-umgebungen-stufe-2`. Stufe 2 von Konzept 29 «Drei Umgebungen»
(`docs/planning/29-drei-umgebungen.md`, Abschnitte 10 bis 12, 14 und 20; Frage 38). Kein Code des
Servers, kein Vertrag, keine Migration: Skripte, die Anleitung `docs/dev/UMGEBUNGEN.md` und die
Container selbst. **Gemergt:** PR #248, Merge `cefc2661` (CI-Lauf 46221678397; der erste Lauf
war rot, weil ein Testfall eine Maschine ohne `/usr/bin/go` voraussetzte, korrigiert in
`bfd7f18d`). Kein Tag: Am Server ändert Stufe 2 nichts.

- **Skripte:** `scripts/env/refresh.sh` (Kopie von produktiv nach test oder dev in zehn
  Schritten, Schnappschuss der Wurzelplatte von CT 190, die drei Riegel, `--target-version`,
  `--no-start`, `--dry-run`), `scripts/env/setup-target.sh` (die Datei `compose.env.yaml` des
  Ziels), `scripts/env/dev-deploy.sh` (Zweig-Image auf dev: Wächter, Bau auf dev, Auffrischen,
  Belegung), `scripts/proxmox/create-container.sh` mit `setup-env.sh` (ersetzt
  `create-testserver.sh`). Vier Selbsttests gegen Attrappen und `shellcheck -x` laufen in
  `task ci:workflows`; Änderungen unter `scripts/env/` und `scripts/proxmox/` lösen den Job `server`
  aus.
- **Auf `pve2`:** CT 191 `slouchcat-test` (192.168.1.72) und CT 192 `slouchcat-dev`
  (192.168.1.156) angelegt, die Datenplatte von CT 190 und das NAS nur lesbar darin. CT 190 heisst
  `slouchcat-prod`, umbenannt ohne Neustart. Der Sicherungsauftrag nimmt 191 und 192 aus. Am Router
  nichts geändert, die Namen entstanden von selbst.
- **Laufend (Stand nach Stufe 3):** test mit 1.45.1 (Kopie vom 29. November 2026, Testbetrieb,
  Name «Test», Kanal `candidate`), dev mit `main` als `main-25bd75e` (Testbetrieb, Name «Dev»).
  Produktiv unverändert auf 1.44.1: kein Neustart, kein Docker-Befehl, keine Änderung an `.env`.
- **Abnahme:** jedes Kriterium aus Abschnitt 14 mit Beleg in `UMGEBUNGEN.md`, «Abnahme von
  Stufe 2»: `healthz` beider Kopien, Testnachrichten 409 `sandbox`, eine Zustellung endet
  übersprungen mit dem Grund `sandbox`, ein Wunsch 409 und Seerr vorher wie nachher 174 Wünsche,
  der Podcast-Ordner auf dem NAS unverändert und für die Kopie nicht schreibbar, die drei
  Gegenproben, das Zweig-Image auf dev, `--replace`, der rote Wächter.
- **Abweichungen vom Papier** (Abschnitt 20, B-1 bis B-13), die wichtigsten: Die Kopie läuft mit
  1.45.0 statt der Version von produktiv; der Ziel-Container steht während des Kopierens; die
  kopierte Warteschlange enthielt keine wartende Zustellung, darum eine auf der Kopie erzeugte;
  «am Handy kommt nichts an» ist über einen Mitschnitt belegt, nicht am Gerät.
- **Reviews, getrennt vom Bau:** zwei Reviews der ersten Fassung (drei schwere Befunde: rohe
  `.env` im Ziel nach einem Abbruch, ein Link im Ziel führt root des Hosts nach produktiv,
  `dev-deploy.sh` vertraute einer Adresse; alle behoben), Nachprüfung «PASS WITH REMARKS» (zehn
  Anmerkungen, eingearbeitet), Review der Korrektur «APPROVE WITH CHANGES» (sieben Punkte,
  eingearbeitet), Review des letzten Commits `6766cee5` «APPROVE» (zwei Punkte offen, siehe
  unten), Prüfung der Dokumente gegen die Protokolle «PASS WITH REMARKS» (eingearbeitet).
- **Bei Marco:** CT 190 über die Update-Funktion auf 1.45.0 heben (erst dann entfällt
  `--target-version`); das Aufräumen von CT 190; am Handy nachsehen, dass von test und dev nichts
  ankommt; den ersten Lauf der Sicherung ansehen. Die ganze Liste, auch die Reste des Baus auf
  `pve2` und feste Adressen, steht in `UMGEBUNGEN.md`, «Was bei Marco bleibt».
- **Offen:** die Last auf dem NAS mit drei Instanzen ist nicht gemessen; ein Abbruch mitten im
  Auffrischen ist nur gegen Attrappen geprüft, und das Aufräumen danach hat für `pct stop` und
  `pct start` keine Zeitgrenze. Die Werkzeuge der Abnahme sind aus CT 191 entfernt. Folgearbeit
  am Server (Abschnitt 20): Reihenfolge
  der Prüfungen der Testmail, der Grund `sandbox` in den Operationen für Jobs. Stufe 3 steht oben.

## Konzept 29 Stufe 1: Testbetrieb, Name der Instanz, Update-Kanal (29. November 2026)

Zweig `claude/drei-umgebungen-stufe-1`. Stufe 1 von Konzept 29 «Drei Umgebungen»
(`docs/planning/29-drei-umgebungen.md`, Abschnitt 14 und 20; Frage 38; ADR 0056, ADR 0057, Nachtrag
vom 28. November 2026 zu ADR 0024). Vertrag **1.45.0** (additiv), keine Migration, Versionsstellen
auf 1.45.0. **Gemergt und veröffentlicht:** PR #247, Merge `07cb1f2e`, Tag `v1.45.0`, Release-Lauf
46206302693. Marcos Auftrag vom 29. November 2026 («Bitte mach
alles 100% autonom fertig. CI-Test regelmässig überprüfen etc. Am Ende sagst: FERTIG»; Nachtrag zu
Frage 38 im Entscheidungsprotokoll) deckt Merge bei grünem Gate `ci`, Tag `v1.45.0` und Release. Es
ist das letzte Release auf dem alten Weg (der Tag wird sofort «latest»). Stufe 2 und 3 folgen in
eigenen Pull Requests.

- **Update-Kanal:** `SLOUCHCAT_UPDATE_CHANNEL` (leer oder `stable`, `candidate`) in Server und
  Updater-Begleiter, zwei feste Adressen. Ein anderer Wert verhindert den Start; der Begleiter
  startet nicht mit Kanal und `SLOUCHCAT_UPDATE_MANIFEST_URL` zugleich. `UpdateState.channel`, Fakt
  «Update-Kanal: Kandidat». Den Zeiger `candidate` gibt es erst mit Stufe 3.
- **Testbetrieb:** `SLOUCHCAT_SANDBOX` (genau `on`, `off`, leer), nur aus der Umgebung. Die Marke
  `config/sandbox-required` verweigert den Start ohne `on`, bevor die Datenbank geöffnet wird; der
  Server legt sie selbst, sobald er im Testbetrieb startet. `model.ErrSandbox`: Ein Job endet
  «übersprungen», ein Aufruf aus der Oberfläche bekommt 409 `sandbox`. Gesperrt ist jede Zeile der
  Tabelle 8.1 (benannte Stellen in ADR 0057): Zustellung und Testnachrichten, Telegram, Schreiben in
  Seerr, Radarr und Sonarr, Wunsch anlegen, Podcast-Downloads und Schreibprobe, Dateien löschen,
  YouTube-Suche. `Health.sandbox`, Hinweisband in der Verwaltung, Fakt «Testbetrieb: an».
- **Name der Instanz:** `SLOUCHCAT_INSTANCE_NAME` (höchstens 20 Zeichen), Marke neben dem Logo,
  Präfix im Seitentitel, `Health.instanceName`. Keine Änderung in `android/`; die Apps lesen beide
  Felder mit ihrer nächsten Version (F-10).
- **Wächter:** Tests `TestSandbox…` je Zeile (`server/internal/sandboxguard/rows.txt`), der
  Listentest `TestSandboxCoversEveryOutwardSite` (122 Einträge in `sites.txt`: 11 gesperrt, 3 lesen
  nur, 50 bleiben in der Installation, 58 Helfer), `TestSandboxSwitchIsWired`, der e2e-Test
  `web/e2e/sandbox.spec.ts`. `task server:test:sandbox` lässt die Go-Wächter laufen. Neue Regel 13
  in `CLAUDE.md`.
- **Durchreichen und Anleitung:** `compose.yaml` reicht die drei Variablen an den Server,
  `compose.updater.yaml` den Kanal an den Begleiter (`TestComposePassesEnvironmentSettings`). Am
  Release hängen neu `Caddyfile` und `env.example` (GitHub benennt `.env.example` um);
  `docs/INSTALLATION.md` und `deploy/README.md` nennen keine Versionsnummer mehr.
- **Texte:** 16 neue Texte in `de` und `en`, in den zwanzig weiteren Sprachen übersetzt und
  zweitgelesen (vier Korrekturen); `task i18n:check` grün.
- **Reviews, getrennt vom Bau:** Gestaltung (REVISE, sieben Befunde behoben, Nachprüfung «ACCEPT
  WITH MINOR CHANGES», der eine Befund behoben), Code (APPROVE WITH CHANGES: zwei Major am
  Listentest, behoben), Durchlässigkeit (kein Leck im Code; die Marke war nur gelesen und ist jetzt
  eine Sperrklinke; Verdrahtung hat jetzt Tests), Nachprüfung der Korrekturen (PASS WITH REMARKS).
- **Geprüft:** `task ci` in Teilen auf `b4a852b9` (4 Kerne und rund 4 GB frei gelassen): workflows
  8 s, server 1067 s, relay 4 s, android 320 s, web 154 s (2384 Tests), storybook 129 s (577
  Bilder), build 5 s, alle grün; e2e 810 von 811 in 1508 s (2 Shards). Der eine rote Test,
  `season-download.spec.ts` in Firefox, blieb im Parallel-Lauf bei «Wird geladen (0 %)» stehen,
  obwohl die sechs Aufträge des Servers fertig waren; auf demselben Stand allein wiederholt lief er
  in 43 s durch. Gemeldet als Flake unter Last, nicht behoben. Dazu `task server:test:sandbox` (44
  Tests) und `task i18n:check` grün, und die Startverweigerungen am gebauten Programm belegt.
- **Geklärt aus Abschnitt 18:** nur die YouTube-Suche hat ein Tageskontingent; `getUpdates`
  gesperrt, `getMe` bleibt (aus der Doku, nicht am echten Dienst geprüft); `Health` ist der Ort der
  Felder; `SLOUCHCAT_ANILIST` wird in `compose.yaml` nicht durchgereicht (nicht behoben).
- **Offen:** nach dem Release `task server:freeze:x-clients REF=v1.45.0`. CT 190 hebt Marco selbst
  über die Update-Funktion auf 1.45.0. Stufe 2 steht oben, Stufe 3 folgt. Vorgemerkt bleibt: Server und Begleiter können bei einer alten
  `compose.updater.yaml` verschiedene Kanäle lesen (das Auffrischen prüft seit Stufe 2, dass beide denselben ausweisen). Folgearbeit: Durchreichen von
  `SLOUCHCAT_ANILIST`, `SLOUCHCAT_WORKERS`.

## CI-Optimierung M9: Pull Requests prüfen nur, was ihre Änderung erreichen kann (28. November 2026, PR #245)

PR #245, Zweig `claude/ci-change-detection`. Marcos Auftrag vom 28. November 2026, den Rest des Plans selbständig
umzusetzen (`docs/perf/ci-optimierungsplan.md`, M9; ADR 0013, Nachtrag M9; Messung `docs/perf/ci.md`,
Abschnitt 12).

- **Change Detection:** Der Job `changes` ordnet die Pfade eines PR mit `.github/scripts/affected-jobs.sh`
  sieben Jobgruppen zu (`server`, `relay`, `android`, `android_server`, `web`, `e2e`, `image`). Das
  Gate zählt «skipped» nur dann als grün, wenn `changes` erfolgreich war und die Gruppe nicht betroffen
  ist. Unbekannte Pfade, Workflows, Taskfiles, Vertrag, Werkzeugversionen und Lock-Dateien lösen alles
  aus; main, der Wochenlauf und Läufe von Hand prüfen immer alles, und der Merge eines gefilterten PR
  läuft auf main voll.
- **Kartentest:** `affected-jobs.test.sh` läuft auf jedem PR im Job `changes`: 42 Tabellenfälle und
  164 Lesezugriffe über Modulgrenzen (Go, Kotlin, Gradle, TypeScript, JavaScript, Shell, Taskfiles,
  `COPY` der Dockerfiles), je mit den Jobgruppen der lesenden Datei, über eine Stufe vererbt, bei
  gelesenen Ordnern auch gegen jede engere Zeile der Karte; zehn Anker halten die Suche selbst.
  Mutationen belegen, dass er fehlende Kanten, zu enge Zeilen und eine ausgefallene Suchform meldet.
  `ciworkflows` prüft zusätzlich, dass Bedingung, Ausgabe von `changes` und Gate-Flag jedes Jobs
  dieselbe Gruppe nennen.
- **docs-only enger:** Markdown in `server/`, `relay/`, `android/`, `testdata/`, `scripts/` und `api/`
  sowie `docs/store/grafiken/` gelten nicht mehr als Doku.
- **An 30 echten PRs (#206 bis #244):** 13 hätten alles geprüft, 11 nur Android (rund 5 min früher
  fertig, **geschätzt**), 6 einen Teil. Nachmessen an den nächsten zehn reinen Android-PRs.
- **M10** bleibt zurückgestellt: `server tests (1)` endete im ersten Lauf nach Welle 2 nach 11,6 min,
  der e2e-Pfad nach 13,1 min; server-test ist nicht der Pol.
- **Geprüft:** `task ci` grün auf dem Stand vor den Reviewkorrekturen (server 1133 s, relay 4 s,
  android 72 s, web 167 s, storybook 128 s, e2e 806 von 806 in 1419 s); danach `task ci:workflows`,
  `go test ./tools/ciworkflows`, golangci-lint (0 Befunde) und zizmor (dieselben 76 Befunde wie main).
  Review: drei Blocker (fehlende Kanten Launcher-Icons → web, Mock-Server → android_server,
  Store-Grafiken → web), drei Warnungen und acht kleine Punkte behoben; die zweite Prüfung gab frei
  und fand sechs Lücken in der Wache des Kartentests und in `ciworkflows`, alle behoben.
- **Vorläufig nachgemessen** (n = 4 volle PR-Läufe mit sieben Shards, `docs/perf/ci.md`, Abschnitt 13):
  Gate im Median 13,8 statt 15,2 min, 169,5 statt 188 Runner-Minuten. Der main-Lauf nach dem Merge von
  #245 lief voll und grün (12,7 min); der Kartentest wird auf main wie vorgesehen übersprungen.
- **Beobachtung:** Im main-Lauf 46170173276 nach dem Merge von #244 war der informative Job
  `android-emulator` rot (ein Instrumentierungstest in `connectedPlayDebugAndroidTest`, Name nur im
  Artefakt `android-emulator-reports`); im PR-Lauf war er grün, das Gate blieb grün.

## CI-Optimierung Welle 3: Cache-Haushalt, Release-Härtung, zwei Flakes (28. November 2026, PR #244)

PR #244, Zweig `claude/ci-welle3`. Marcos Auftrag vom 28. November 2026, den Rest des Plans selbständig
umzusetzen (`docs/perf/ci-optimierungsplan.md`, M6, H2, M8; ADR 0013, Nachtrag Welle 3; Messwerte
`docs/perf/ci.md`, Abschnitt 11).

- **M6 Caches:** Die Verdrängung kam von den vielen Einträgen je Push auf main (acht `go-race`, zwei
  `gradle-build`, rund 3,3 GiB). `go-race` speichert jetzt einmal am Tag. Den Gradle-Abhängigkeits-Cache
  speichert nur noch main, ohne den veralteten Build-Cache darin; bisher legte jeder PR mit einer
  geänderten Build-Datei eine eigene Kopie von 2,5 GiB an. `android-contract` liest die Caches von
  `android`, statt eine eigene Kopie zu halten.
- **H2 Releases:** Rechte auf Job-Ebene, kein Token im Checkout, Werte über `env:`, Prüfung «Tag liegt
  auf main oder `release/*`» in `release.yml` und `release-relay.yml`, Release-Images ohne CI-Cache
  (gemessen 3,5 bis 4,0 statt 2,3 bis 2,5 min).
- **M8 Flakes:** `admin-library-delete.spec.ts` (Firefox) und `RadioScreenTest` behoben, belegt mit
  10 von 10 bzw. 11 von 11 grün nach vorher nachgestelltem Fehler; `hdr.spec.ts`, `AudioServiceTest`,
  `admin-wishes`/`admin-metadata` waren schon behoben.
- **Geprüft:** `task ci` grün (server 1055 s, android 105 s, web 164 s, storybook 127 s, e2e 806 von
  806 in 1481 s), danach `task ci:workflows`; Review: H2 und M8 korrekt, zwei Fehler im Cache-Teil
  (Ausschlussmuster wirkungslos, Speichern in PRs) und vier kleine behoben.
- **Für Marco (H1, Einstellungen):** Ruleset `main` steht (mit «up to date»). Offen: Tag-Ruleset für
  `v*`, `relay-v*`, `app-v*`, `tv-v*`; Freigaberegel und Tag-Bindung für die Umgebung `android-release`
  (heute ohne Schutz, Admin-Umgehung an); Secret Scanning und Push Protection (aus).
- **Frage an Marco:** Lädt die Startseite der TV-App spät, nimmt sie auch auf dem Fernseher den Fokus
  aus der Seitenleiste (Befund aus dem Flake von `RadioScreenTest`).

## CI-Optimierung Welle 2: sieben e2e-Shards, neue Dauertabelle, Web-Job geteilt (28. November 2026, PR #241)

PR #241, Zweig `claude/ci-welle2`. Marcos Freigabe «Welle 2 freigeben» und seine Wahl «7 Shards» vom
28. November 2026 (`docs/perf/ci-optimierungsplan.md`, M4 und M5; ADR 0013, Nachtrag Welle 2;
Messung `docs/perf/ci.md`, Abschnitt 10).

- **Dauertabelle:** `web/e2e/durations.json` aus drei grünen PR-Läufen seit dem 26. November statt aus
  zwei Läufen vom 3. November (34 der 106 Spec-Dateien fehlten darin). `task web:e2e:durations`
  formatiert sie jetzt selbst mit prettier.
- **Sieben Shards:** Auf dem Runner gemessen (Wegwerf-Workflow, je viermal) lag der längste Shard im
  Median bei 6 → 12,5 min, 7 → 10,1, 8 → 10,0, 9 → 8,8; die Runner-Minuten der e2e-Jobs bei 69, 69,
  74 und 77. Bisher in der CI: 12,7 min.
- **Web-Job in zwei Hälften:** `web (generators, linters)` 3,3 min, `web (unit tests)` 4,9 bis 7,8 min
  statt 7,8 min am Stück. `server-lint` in drei Schritten.
- **Geprüft:** `task ci` grün in Teilen (server 1087 s, android 70 s, web 169 s, storybook 127 s,
  e2e 806 von 806 Tests in 1388 s); `task ci:workflows` grün; `shards:check` mit 7 Shards: 806 Tests,
  jeder in genau einem; Review ohne blockierenden Befund, Befunde umgesetzt.
- **Nebenfund für M8:** `admin-library-delete.spec.ts:73` (Firefox) einmal rot, auch beim Retry, in der
  Wiederholung desselben Shards grün.
- **Offen:** Nachmessen über 10 volle PR-Läufe (erwartet rund 12,5 statt 15,2 min Wartezeit).

## CI-Optimierung Welle 1: Übernahme, apt-Grenzen, Fehlerauszug, Selbstprüfung (28. November 2026, PR #240)

PR #240, Zweig `claude/ci-optimierung`. Marcos Auftrag vom 28. November 2026: die CI messen, Werkzeuge
installieren, einen Plan zur Freigabe vorlegen (`docs/perf/ci-optimierungsplan.md`, M1 bis M10, H1
bis H3). Freigegeben und umgesetzt ist **Welle 1** (M1, M2, M3, M7); Entscheide im Nachtrag vom
28. November 2026 zu ADR 0013, Ausgangswerte in `docs/perf/ci.md`, Abschnitt 9.

- **Messung:** 505 Läufe vom 29. Oktober bis 28. November. Voller PR-Lauf seit dem 26. November
  Median 15,2 min (P95 16,5, n = 6); der e2e-Pfad ist in 11 von 11 Läufen der längste Pol. 10 von 39
  vollen main-Läufen liefen nur wegen des roten informativen Emulator-Jobs; 17 Jobs hingen bis zur
  Jobgrenze in apt; ein rotes Job-Log kostet einen Agenten im Median 88 800 Tokens.
- **M1:** Die Übernahme auf main zählt die Jobs aus `.github/ci-informational-jobs.txt` nicht mehr mit
  und ist an den geprüften Baum gebunden (Annotation `tested-tree`); ein Merge mit Änderungen unter
  `.github/` läuft auf main voll (auch der Merge dieses Zweigs). 15 Testfälle.
- **M2:** apt-Aufrufe enden nach 300 s mit «apt hang (infrastructure)» statt nach 30 bis 45 Minuten.
- **M3:** `task ci:failures RUN=<id>` gibt je rotem Job die Fehlerzeilen aus; an zehn Referenzläufen
  Ursache 10 von 10 mit 332 bis 2340 Tokens. Das Gate schreibt seine Tabelle auf die Übersichtsseite.
- **M7:** `task ci:workflows` (in `task ci` und im Job `server (generators, linters)`): actionlint mit
  shellcheck, die Gate-Regel als Programm (`server/tools/ciworkflows`), die Selbsttests der
  CI-Skripte. `.github/actions/android-sdk` statt vier Kopien; Eingaben über `env:`.
- **Skill:** `.claude/skills/slouchcat-ci/SKILL.md`, verbindlich über `CLAUDE.md`.
- **Geprüft:** `task ci` grün auf `15c221a9` in Teilen (server 1088 s, android 268 s, web 167 s,
  storybook 127 s, e2e 806 von 806 Tests in 1607 s); die Korrekturen aus Code- und Sicherheitsreview
  danach mit `task ci:workflows` und `task server:check:fast`. Sicherheitsreview: Risiko niedrig, kein
  Weg zu einer Übernahme ungeprüften Inhalts.
- **Offen:** Nachmessen nach dem Merge (`docs/perf/ci.md`, Abschnitt 9). Welle 2 (M4 e2e-Shards, M5
  Web-Job teilen), M6, M8 bis M10 und die Härtung H1 bis H3 warten auf Marcos Wort; H1 sind
  Einstellungen, die er selbst setzt.

## Design-Werkzeuge für den Relaunch eingerichtet (28. November 2026)

Marcos Auftrag vom 28. November 2026: die Arbeitsumgebung für den UI-/UX-Relaunch und das
Rebranding vorbereiten, ohne mit dem Relaunch zu beginnen. Alles steht in
`docs/dev/DESIGN-WERKZEUGE.md`.

- **Neu im Repo:** sieben Design-Agents und `library-docs` (`.claude/agents/`), Projekt-Einstellung,
  die 25 Skills von aussen nur in diesem Repo einschaltet und drei riskante Browser-Werkzeuge sperrt
  (`.claude/settings.json`), Installer und Prüfung
  (`scripts/install-design-tools.sh`, `scripts/install-design-skills.sh`,
  `scripts/design-tools-check.sh`, `scripts/design-media.sh`, `scripts/design-tools/`), Plan der
  eigenen Skills (`.claude/skills/README.md`), `.gitignore`-Regel gegen Medienbilder in Mockups.
- **Auf dem Rechner:** Werkzeugkiste unter `~/.local/share/slouchcat-design` (Chrome for Testing,
  Inkscape, ImageMagick, svgo, sharp, resvg, fonttools, Lighthouse, axe-core, Playwright MCP,
  Chrome DevTools MCP), 25 Skills an gepinnten Commits in `~/.claude/skills`.
- **Geprüft:** `scripts/design-tools-check.sh` 45 von 45 grün; beide Browser-MCP-Server über das
  MCP-Protokoll bedient; Context7 und GitHub abgefragt; TV-Emulator mit Fokus per D-Pad. Nach dem
  Merge (PR #238, `aecb04f6`) in einer neuen Sitzung: `design-qa` bedient eine Probeseite mit
  Playwright und Chrome DevTools, die drei gesperrten Browser-Werkzeuge fehlen ihm.
- **Stand:** oh-my-claudecode bleibt bei 5.8.4. Kein Code von Server, Web-App oder Apps geändert.
  Offen: nichts.

## Patch 1.44.1 und Handy-App 1.0.5: Texte zum Wunschrecht in allen Sprachen (28. November 2026, PR #235)

PR #235, gemergt am 28. November 2026 (`a1556fce`). Veröffentlicht am selben Tag: Server **1.44.1** (Tag
`v1.44.1`, Release-Lauf 46129561878 grün, steht als «latest») und Handy-App **1.0.5** (Tag `app-v1.0.5`,
Lauf 46129561664 grün). Die App ist seit dem 28. November 2026 signiert auf Marcos Pixel 10a
(`versionCode` 6).

Marcos Auftrag vom 28. November 2026: die Übersetzungen aus PR #234 veröffentlichen. Reiner Versions-PR
nach dem Weg für Patches (Versionscommit ohne eigenen Fix, weil der Inhalt mit PR #234 schon in main
liegt, Merge `be977fb5`).

- **Inhalt:** Die neun Texte zum Recht «Darf Titel anfordern» (sieben neue, zwei geänderte Hilfetexte)
  in den 20 übrigen Sprachen. Seit `v1.44.0` kam sonst nur Doku (PR #233) und eine Aktualisierung von
  `actions/setup-node` in der CI dazu. Kein Code in Server, Web-App oder App geändert, keine Migration,
  Vertrag unverändert 1.44.0.
- **Versionen:** Server und Updater 1.44.1 (`deploy/`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`),
  Handy-App 1.0.5 (`versionCode` 6). Die TV-App bleibt bei 1.0.1; sie trägt die Texte nicht.
- **Geprüft:** `node scripts/i18n/check.ts --all --strict` ohne Fehler; die GitHub-CI von PR #234 hat
  den Inhalt vollständig geprüft (Lauf 45977212910, Gate `ci` grün, Emulator-Lauf grün).
- **CT 190:** Marco hat die Testinstanz am 28. November 2026 per Updater auf 1.44.1 gehoben
  (`/api/v1/healthz`: `version` 1.44.1, `contractVersion` 1.44.0, `status` ok). Offen: nichts.

## Wunschrecht ab Werk für alle ohne Altersgrenze, Release 1.44.0 und Handy-App 1.0.4 (26. November 2026, PR #232)

PR #232, gemergt am 26. November 2026 (`a2162e73`). Veröffentlicht am selben Tag: Server **1.44.0** (Tag
`v1.44.0`, Release-Lauf 45877564452 grün, steht als «latest») und Handy-App **1.0.4** (Tag `app-v1.0.4`,
Lauf 45877564727 grün). Die App ist seit dem 27. November 2026 signiert auf Marcos Pixel 10a
(`versionCode` 5).

Frage 36 im Entscheidungsprotokoll, ADR 0045 «Das Wunschrecht folgt der Altersgrenze», Vertrag 1.44.0,
Migration 00086. Löst F-5 von Konzept 25 ab (bisher starteten nur das Eigentümer-Konto und die
Hauptprofile mit dem Recht). Betrifft Server, Web-App und Handy-App.

- **Marcos Entscheid (26. November 2026):** «Mach doch als Standard, dass alle dürfen nur die mit einer
  Altersbeschränkung nicht.» Auf Rückfrage: gilt für Profile und Konten, der Bestand wird nachgezogen,
  das Recht folgt der Freigabe. Als altersbeschränkt gilt jede Stufe unter 18 («Unter 18 passt so»).
- **Die Regel:** Neue Profile, neue Konten und neue Einladungen haben das Recht, wenn sie keine
  Altersgrenze haben; «Neue Konten dürfen anfordern» steht ab Werk auf an. Bekommt ein Profil oder Konto
  eine Altersgrenze, geht das Recht von selbst weg; fällt sie weg, kommt es zurück. Mit Altersgrenze
  lässt sich «Darf Titel anfordern» nicht einschalten. Ohne Altersgrenze wirkt der Schalter wie bisher in
  beide Richtungen. Der Deckel «Recht des Kontos und Recht des Profils» und der Seerr-Benutzer bleiben.
- **Server:** Der gespeicherte Schalter bleibt die Wahrheit; Trigger in der Datenbank halten ihn zur
  Freigabe passend. Zwei Trigger setzen `can_request`, wenn `max_rating` die 18 kreuzt; sechs weisen
  `can_request = 1` mit `max_rating < 18` ab (Konten, Profile, Einladungen, je Anlegen und Ändern). Die
  Migration schaltet das Recht einmal für alle ohne Altersgrenze ein und für alle mit Altersgrenze aus.
  Neuer Grund `age_restricted` in `SessionInfo.wishes.reason`; `POST /api/v1/wishes` antwortet damit 403,
  ein Speichern mit `canRequest: true` unter 18 antwortet 422 (Feld `canRequest`, Code
  `age_restricted`). Kreuzt dieselbe Anfrage die 18, gewinnt die Freigabe; ein mitgeschicktes
  `canRequest` wird dann nicht beachtet.
- **Web-App:** Im Profilformular, im Zugriff eines Kontos und bei Einladungen steht der Schalter bei
  einer Altersgrenze aus und gesperrt, mit dem Grund daneben; neue Profile ohne Altersgrenze starten mit
  dem Recht. Sieben neue Texte in `de`, `en`, `de-DE`. Die 20 anderen Sprachen kamen am 27. November 2026
  nach (Zweig `claude/wunschrecht-uebersetzungen`): die sieben neuen Texte und die zwei geänderten
  Hilfetexte «Neue Konten dürfen anfordern» und «Wer anfordern darf», 180 Texte. `node
  scripts/i18n/check.ts --all --strict`: 22 Dateien, 0 Fehler, nichts fehlt. Zweitlesung durch zwei
  Reviewer (je zehn Sprachen): acht Befunde in `uk`, `zh-CN`, `zh-TW`, `fi`, `fr` eingearbeitet, die
  anderen 15 Sprachen ohne Befund. Bis zu einem Release mit diesen Dateien zeigt 1.44.0 die sieben Texte
  dort auf Englisch.
- **Handy-App 1.0.4** (`versionCode` 5): legt neue Profile mit dem Recht an, sperrt den Schalter bei
  einer Altersgrenze und nennt den Grund. 1.0.3 legt neue Profile weiter ohne Recht an und zeigt für
  `age_restricted` eine allgemeine Meldung; der Server entscheidet in beiden Fällen (Regel 12). Die
  TV-App 1.0.1 zeigt für `age_restricted` den allgemeinen Grund; sie bekommt keine neue Ausgabe.
- **Folgen für den Bestand, bewusst so:** Wer unter F-5 das Recht von Hand ausgeschaltet bekam und keine
  Altersgrenze hat, bekommt es mit der Migration einmal zurück. Wer eine Altersgrenze und von Hand das
  Recht hatte, verliert es. Profile mit Altersgrenze sehen «Entdecken» nicht mehr und in der Suche keine
  fehlenden Titel. Erwachsene Gäste ohne eigenen Seerr-Benutzer senden weiter über den Sammelbenutzer.
  Fällt die Altersgrenze eines Kontos weg, bekommt das Konto das Recht zurück, nicht seine Profile.
- **Hingenommen (ADR 0045):** Ein Wunsch in der Warteschlange, dessen Profil das Recht über die Freigabe
  verliert, scheitert mit `seerr_user_gone`. Ein eigener Grund bräuchte den Neuaufbau der Tabelle
  `wishes` (CHECK aus Migration 00069).
- **Tests:** neu `TestMigration00086RequestRightFollowsRating`, `TestContractRequestRightFollowsRating`,
  `TestDiscoverAgeLimitHasNoPages`, ein e2e-Fall «a profile with an age limit has no right to request and
  none can be given (ADR 0045)»; angepasst die Tests des alten Ausgangsstands (`TestCanRequest`,
  Migration 00067, eingefrorener Stand der Wünsche, `admin/seerr`, `wishes`, Vertragstest der Wünsche,
  e2e `admin-accounts`, `wishes`, `wishes-discover`), dazu die Tests der Handy-App.
- **Review:** Code-Review ohne Blocker, zwei mittlere und fünf kleine Punkte eingearbeitet
  (`UpdateAccountAccess` liest das Konto in der Schreibtransaktion; der eingefrorene Stand läuft wieder
  durch alle Migrationen).
- **Geprüft (`task ci` in Teilen nacheinander, gedrosselt, auf `358dcea9`):** `ci:server`, `ci:relay`,
  `ci:android`, `ci:web`, `ci:storybook` (567 bestanden) und `build` grün. `ci:e2e:parallel`: 793 von 805
  bestanden. Vier Fehler waren die Wünsche-Tests des alten Ausgangsstands (angepasst, danach in Chromium
  und Firefox grün). Acht Fehler in `admin-library-folders.spec.ts` und `tracks.spec.ts` kamen von der
  Last der Maschine; einzeln wiederholt in beiden Browsern grün. Nach dem Merge von `main` gezielt:
  Store-Tests der Migrationen und eingefrorenen Stände, `scripts/testgroups.sh --check`, die vier Teile
  von `task check:fast`, `task build`. Die ganze e2e-Suite lief danach nicht noch einmal; das prüfte die
  CI des Pull Requests.
- **GitHub-CI (PR #232, Lauf 45874489510):** Gate `ci` grün, alle Pflichtjobs grün. Rot war nur
  `android-emulator (flow, informational)`: `OfflineFlowTest.downloadPlayOfflineSyncAndRevoke` lief auf
  der Seite «Downloads» in einen Timeout von 20 s. Der PR berührt keine Datei der Downloads; die
  Wiederholung des Jobs war grün. Der Lauf auf `main` (45877547755) scheiterte zuerst in
  `server tests (5)` an der Paketinstallation (`packages.microsoft.com`, 403), bevor ein Test lief; die
  Wiederholung war grün.
- **Offen:** nichts; CT 190 geht direkt auf 1.44.1 (Eintrag oben).

## CI: `internal/store` in drei Gruppen, Android in zwei Jobs mit aktuellem Build-Cache (26. November 2026, PR #231)

Betrifft nur die CI und Testhelfer; Server, Web-App und Apps sind unverändert. Auftrag von Marco: die
zwei längsten Jobs kürzen, ohne dass eine Prüfung wegfällt. Entscheide: ADR 0013, Nachtrag vom
26. November 2026; Messwerte: `docs/perf/ci.md`, Abschnitt 8.

- **`internal/store`, Engpass belegt:** Laut Mutex-Profil entfallen 99 % der Wartezeit auf eine
  einzige Sperre in `modernc.org/libc` (`allocatorMu`, über die jede SQLite-Verbindung ihren Speicher
  holt). Ein Prozess nutzt darum höchstens rund 2,7 Kerne. Das Paket läuft jetzt in drei Gruppen
  (`2`, `2b`, `2c`), jede als eigener Prozess auf eigenem Runner. `server/testgroups.txt` kann dafür ein
  Paket nach Testnamen teilen; `scripts/testgroups.sh --check` zählt die Teile gegen die Tests des
  Pakets (68 + 7 + 64 = 139).
- **Lokal zusätzlich:** Der Testhelfer `replay` machte beim Einspielen der eingefrorenen Stände vier
  fsync je Zeile. Mit `synchronous(OFF)` auf der Wegwerf-Datei laufen 10 Migrationstests in 43 s statt
  260 s. Auf dem Runner bringt das nichts Messbares.
- **Android:** Der Gradle-Build-Cache wurde seit dem 23. November nie erneuert. Er hat jetzt einen
  eigenen Cache, den jeder Lauf auf `main` speichert, und der Job läuft auf `main` auch nach einem
  schon geprüften Merge. Der Job ist in zwei Hälften geteilt: Lint, Tests und Debug-Builds; Release-
  Builds mit R8. `ciCheck` besteht genau aus beiden Hälften.
- **Gemessen auf dem Runner (Wegwerf-Läufe 45791696144 und 45798911327):** `store` vorher 995 bis
  1520 s, eine Hälfte 470 bis 585 s; Android nach einer Änderung an `core:api` 571 s statt 957 s
  (frischer Cache) bzw. 1033 s (alter Cache), ohne Android-Änderung 135 s.
- **PR #231, Lauf 45808439520 grün:** Gate nach 885 s statt 1313 bis 1596 s. `server tests (2)`,
  `(2b)`, `(2c)` 576, 487, 569 s; Android (noch alter Cache) 647 und 587 s; längster Job ein
  e2e-Shard (778 s).
- **Entschieden (Marco, 26. November 2026): Race-Prüfung bleibt auch in `modernc.org/...`.** Sie
  abzuschalten wäre 3,9-mal schneller, spart dem Gate aber nichts: Es wartet auf den längsten
  e2e-Shard.
- **Wirkung erst nach dem Merge voll:** Den Android-Build-Cache speichert nur `main`. Der erste
  PR-Lauf nach dem Merge hat ihn noch nicht; die Zahlen mit frischem Cache stammen aus den
  Wegwerf-Läufen.

## Handy-App: Das Hauptprofil setzt das Wunschrecht eines Profils (26. November 2026, PR #229)

PR #229, gemergt am 26. November 2026 (`816e2c01`). Betrifft nur die Handy-App (Blatt «Profil bearbeiten»
und «Neues Profil»). Kein Wechsel am Server und am Vertrag: `canRequest` steht seit Vertrag 1.41.0 in
`Profile`, `ProfileRequest` und `ProfileUpdate`, und `createProfile` und `updateProfile` sind für `app`
freigegeben. Kommt mit der Ausgabe 1.0.3 der Handy-App; `app-v1.0.2` hat den Schalter nicht.

- **Der Befund (Marco, am Handy):** Mit den Profilen «Katrin» und «Marco» liess sich nichts wünschen, nur
  mit dem Hauptprofil. Auf CT 190 (Server 1.43.1, Datenbank nur gelesen) hatten beide Profile
  `can_request = 0`. Das ist der Ausgangsstand aus Migration 00067 (Konzept 25, F-5): Nur Hauptprofile
  starten mit dem Recht. Der Schalter «Darf Titel anfordern» stand bisher nur in der Web-App.
- **Die Änderung:** Das Blatt hat den Abschnitt «Wünsche» mit dem Schalter «Darf Titel anfordern», zwischen
  «Zeit pro Tag» und «Schutz», wie im Web-Formular (`ProfileForm.tsx`). Er erscheint nur, solange die
  Wünsche an sind (`SessionInfo.wishes.enabled`). Darf das Konto nicht anfordern (`account_not_allowed`, aus
  der Sitzung oder als 422 beim Speichern), steht er aus und gesperrt, mit dem Grund in derselben Zeile.
  Die App schickt `canRequest` nur, wenn der Schalter sichtbar und frei ist. Der Server entscheidet
  (Regel 12).
- **TV-App:** bekommt den Schalter nicht. Das gemeinsame `ProfileSettingsViewModel` zeigt und schickt das
  Recht nur mit `requestRight = true`; das setzt nur die Handy-App.
- **Nebenbei behoben (Befund des Reviews):** Scheiterte die Sitzungsabfrage beim ersten Laden oder brach
  ein Speichern sie ab, las die Seite sie nicht mehr neu; die Freigabestufen blieben dann auf den
  Ersatzwerten. Jetzt liest das stille Nachladen sie, bis sie einmal gelungen ist.
- **Tests:** `ProfileSettingsViewModelTest` 21 Fälle (8 neu), `ProfileSettingsScreenTest` der Handy-App 23
  (7 neu, zwei Breiten und 200 % Schrift), `ProfileSettingsScreenTest` der TV-App 6 (prüft neu, dass das
  Menü keinen Schalter hat und kein `canRequest` schickt).
- **Review:** Code-Review ohne Blocker; vier Punkte eingearbeitet (zweiter Commit). Nicht geändert, weil
  schon vorher so: Ein gesperrter Schalter aus `core/design` sieht aus wie ein freier, der aus ist.
- **Geprüft:** `task check:fast BASE=origin/main` grün, `task ci:android` grün. Die anderen Teile von
  `task ci` liefen lokal nicht: Die Änderung liegt nur in `android/`; die GitHub-CI prüft alles.
- **Nicht geprüft:** auf einem echten Gerät und gegen einen echten Server (die Antwort 422 nur im Test mit
  nachgebauter Antwort).

## Korrektur: Die Bühne der Handy-App bleibt beim Wechsel nicht mehr zwischen zwei Titeln stehen (25. November 2026, PR #227)

PR #227, gemergt am 26. November 2026 (`d9279517`). Betrifft nur die Handy-App (Startseite, Reihe
«Spotlight»). Kommt mit der Ausgabe 1.0.2 der Handy-App; `app-v1.0.1` hat den Fehler.

- **Der Befund (Marco, am Handy):** Nach dem Wechsel, den die Bühne von selbst macht, standen zwei halbe
  Bilder nebeneinander statt eines ganzen.
- **Die Ursache:** Der Zeitgeber des Wechsels hing an `pager.currentPage`. Dieser Wert springt schon in der
  Mitte der Bewegung auf die nächste Seite. Das startete den Zeitgeber neu und brach die Bewegung ab, die er
  selbst angestossen hatte. Der bisherige Test `theStageMovesOnByItself` blieb grün: Er prüft nur, ob der
  neue Titel ganz im Bild steht, nicht ob die Bühne auf ihm ruht.
- **Die Korrektur (`HomeScreen.kt`, `Spotlight`):** Der Zeitgeber hängt an `pager.settledPage`; der Wert
  ändert erst, wenn die Bewegung steht (in Foundation 1.13.0 nachgesehen). Die Bewegung läuft im Scope der
  Bühne, wie beim Tippen auf die Punkte: Ein Halt, der während des Wechsels beginnt (Screenreader, Fokus),
  bricht sie nicht mehr ab.
- **Ein zweiter Weg zum selben Bild (Befund des Reviews, belegt):** Verlässt die Bühne mitten im Wechsel den
  Bildschirm (die Startseite wird weggeschoben), endet die Bewegung dort, und die Liste merkt sich den Stand.
  Zurück im Bild stand die Bühne wieder zwischen zwei Titeln, gemessen bei Seite 1 mit Versatz −0,45. Jetzt
  stellt sie sich beim Zurückkommen auf den näheren Titel.
- **Tests:** `StageRotationTest` hat drei neue Fälle: `aChangeEndsOnTheNextTitle`,
  `aHoldDuringAChangeLetsItEnd` (mit dem Screenreader als Halt) und `aChangeCutShortComesBackOnOneTitle`.
  Jeder war ohne seine Korrektur rot; mit beiden sind die 19 Fälle von `com.slouchcat.app.mobile.home.*`
  grün.
- **Review:** Code-Review ohne Blocker. Nicht geändert, weil schon vorher so und nicht Teil des Befunds:
  Läuft das Intervall ab, während die Bühne ohne Finger bewegt wird (Mausrad, Schalterzugriff), fällt der
  Wechsel aus; endet die Bewegung auf demselben Titel, steht die Bühne bis zur nächsten Berührung.
- **Geprüft:** `task check:fast` grün. `task ci` in sieben Teilen auf `ce2ac658` grün (52 Minuten).
- **GitHub-CI, erster Lauf (45714878704) rot, nicht an dieser Korrektur:** nur `e2e (shard 3)`, dort
  `e2e/hdr.spec.ts` in Firefox mit 5040 und 5036 ms statt unter 5000 ms. Der Test misst den Start der
  Web-Wiedergabe mit Tonemapping in Software; die Runner haben keine GPU. Derselbe Test war schon am
  3. und am 11. November so rot.
- **Marcos Entscheid dazu (26. November 2026, im selben Pull Request):** Ohne GPU gilt im Test 5500 ms statt
  5000 ms. Mit GPU bleibt es bei 5000 ms (W-3). Eintrag im Entscheidungsprotokoll. Die höchste bisher
  notierte Messung auf einem Runner war 5321 ms; der Abstand zur neuen Grenze ist also klein.
- **Nicht geprüft:** auf einem echten Gerät. Die TV-App ist nicht geändert; ihre Bühne nutzt keinen Pager.

## Netzwechsel unterwegs: lesende Anfragen fragen einmal neu (24. November 2026, PR #223)

PR #223, gemergt am 24. November 2026 (`71d3fbab`), nach PR #224. Betrifft beide Apps. Kein Release nötig:
der Server ist unverändert.

- **Der Befund:** CI-Lauf 45253038403 (PR #221), `PlayerFlowTest.filmAndEpisodes` rot in `signIn`. Direkt
  nach der Anmeldung meldete der Emulator drei Netzwechsel in 136 ms; `listMyProfiles` ging im zweiten Netz
  los, das Gate hielt den Sprung im dritten an («the network changed before the request left»). Die
  Profilwahl hing nicht, sie zeigte «nicht erreichbar» mit «Erneut versuchen». Der Test tippte nicht darauf.
  Ein Fehler der App, nicht nur des Tests: Der Server war erreichbar, und jede Seite verhielt sich so; keine
  fragt von selbst neu. Auf einem Handy genügt ein Wechsel, den der Nutzer nicht sieht (IPv6-Adresse).
- **Die Korrektur (ADR 0040, «Nachtrag 24. November 2026»):** `SlouchcatHttp.NetworkChangeRetry` vor dem
  Gate sendet eine Anfrage mit GET, HEAD oder OPTIONS einmal neu, wenn sie scheitert, nachdem sich das Netz
  seit ihrem Start geändert hat. Der zweite Versuch wartet auf den Beweis des neuen Netzes. Schreibende
  Anfragen, Abbrüche durch die App, ein anderer Schlüssel und Fehler im selben Netz bleiben, wie sie waren.
  Das Gate ist unverändert.
- **Tests:** `NetworkChangeRetryTest` 7 Fälle. Ohne die Verdrahtung 3 rot (der Fall aus der CI, eine
  Verbindung, die mit dem alten Netz bricht, «nur einmal»); ohne den Netzvergleich, ohne den Ausschluss
  abgebrochener Aufrufe und ohne den Ausschluss eines anderen Schlüssels je einer rot. Der Fall «Schreibendes
  nicht neu» hält fest, was die Methodenprüfung verhindert. `:core:api:test` 99 Fälle grün.
- **Geprüft:** `task check:fast BASE=origin/main` grün. `task android:e2e` auf `11368c8a`: 16 von 16 grün,
  4 min 47 s. In den 16 Logcats «the network changed before the request left» 0-mal, «asking again» 2-mal,
  beide in Schaukästen gegen `192.0.2.10` (absichtlich unerreichbar, Netzwechsel beim Start des Emulators);
  der zweite Versuch scheiterte dort nach 32 ms an der Pause des Gates.
- **Review:** Code-Review ohne Blocker; die Lücken in den Tests (Ausschlüsse ungeprüft, ein Fall ohne
  Aussage) sind geschlossen, die Hinweise zu Startnetz, Bruchzahl und der eigenen Wiederholung von OkHttp
  stehen im ADR.
- **CI:** Der erste Lauf (45365030231) war rot, nur an `SetupBackTest` (Abschnitt unten), nicht an dieser
  Änderung. Nach PR #224 und dem Nachziehen von `main` waren alle 24 Prüfungen grün, auch
  `android-emulator`.
- **Nicht gebaut:** neues Laden einer Seite, wenn das Netz nach einer Zeit ohne Netz zurückkommt.

## `SetupBackTest` abgeschottet (24. November 2026, PR #224)

PR #224, gemergt am 24. November 2026 (`67887d77`). Nur ein Test der Handy-App.

- **Der Anlass:** Im CI-Lauf 45365030231 (PR #223) waren `SetupBackTest.backLeavesPhone` und
  `backLeavesTablet` rot, beide nach genau 5 s Warten auf die erste Seite. Lokal war das am 23. November
  schon einmal vorgekommen. Die Seite erscheint erst, wenn die Sitzung geladen ist; geladen sind es
  ungestört 0 bis 50 ms. Die Sitzung blieb also für die ganze Klasse beim Laden stehen, über zwei neu
  gestartete Apps hinweg.
- **Was ich nicht gefunden habe: die Ursache.** 14 Läufe der ganzen Suite von `:app-mobile` (auf 1, 2, 4
  und 8 Kernen, auch unter Last, in der Reihenfolge der CI) waren grün. In 100 CI-Läufen war der Test nur
  dieses eine Mal rot.
- **Was der Test teilte:** Er war der einzige im Modul, der auf die echten Speicher der App wartet. Die sind
  prozessweit: Die DataStores aus `preferencesDataStore` bleiben am Datenordner des ersten Tests der JVM
  hängen (mit einem Wegwerf-Test belegt: jeder Robolectric-Test bekommt einen neuen Ordner), und jeder
  Robolectric-Test startet die ganze App darauf.
- **Die Änderung:** `SetupBackTest` baut die Navigation über Speicher im Arbeitsspeicher, wie die übrigen
  Tests für «Zurück». Wartet er trotzdem wieder zu lange, schreibt er den Zustand der Sitzung und die
  Threads der App in sein Protokoll; einmal absichtlich ausgelöst (ein Server-Speicher, der nie antwortet):
  «session Loading».

## Serverbeweis: Verfall nach Ruhe (23. November 2026, PR #221)

Marco am 23. November 2026: bauen. Der Vorschlag kam aus dem Sicherheits-Review von PR #220 und stand dort
als offener Entscheid. PR #221 baut auf #220 und #219 auf (Zweig `claude/android-beweis-verfall-nach-ruhe`).
Auf Marcos Wort gemergt am 24. November 2026 (Merge-Commit `87fa0efe`), nach #219 (`8fcec552`) und #220
(`86583a66`); alle drei mit grünem Gate `ci`, kein Tag, kein Release der Apps. Betroffen sind nur Server über
HTTP.

- **Die Regel:** Ein Beweis des Servers zählt nicht mehr, wenn 60 s lang keine Anfrage zum Server hinausging
  (`SlouchcatHttp.PROOF_IDLE`). Die erste Anfrage nach einer solchen Pause beweist zuerst neu; scheitert der
  Beweis, geht nichts hinaus. Bisher ging nach einer Pause die erste Anfrage mit Token hinaus, auf einem
  Beweis, der bis zu 10 min alt sein durfte. Ein verdeckter Netzwechsel fällt meist genau in eine Pause.
- **Dazu die Haltedauer der Verbindungen:** 90 s statt der 5 min von OkHttp (`SlouchcatHttp.KEEP_ALIVE`).
  Kürzer als die 2 min des Servers, also endet eine Pause nicht mehr an einer Verbindung, die der Server
  geschlossen hat; länger als die 60 s, also hält die App ihre alten Verbindungen noch, solange ein Beweis
  ohne neuen gilt. Ein Test hält beide Abstände fest.
- **Was als Benutzung zählt:** eine Anfrage, die mit gültigem Beweis hinausgeht. Nicht das Lesen einer langen
  Antwort (ein Radiostrom) und nicht die Frage, ob der Beweis gilt.
- **Kosten:** ein Beweis nach jeder Pause über 60 s, also eine Antwortzeit des Servers mehr vor der ersten
  Anfrage, höchstens einer je Minute. Die Kosten aus PR #220 nach einer Pause von 2 bis 5 min (ein Beweis je
  gebrochene Verbindung) fallen weg.
- **Was bleibt (ADR 0040, «Nachtrag 23. November 2026, dritter Teil»):** der Netzwechsel mitten in der
  Benutzung, weniger als 60 s nach der letzten Anfrage. Die nächste Anfrage geht mit Token hinaus. Bricht das
  fremde Gerät oder schweigt es, greifen Bruch und Zweifel aus PR #220. Antwortet es statt dessen, hält jede
  weitere Anfrage den Beweis in Benutzung, bis er 10 min alt ist. Eine kürzere Höchstdauer in der Benutzung
  ist nicht gebaut; das wäre ein eigener Entscheid.
- **Tests:** `ServerIdentityGateTest` 57 Fälle (drei neue), `SlouchcatHttpTest` 8 (einer neu); alle vier vor
  der Änderung rot. Sechs Fälle zum Zweifel nach einem Abbruch lassen ihre Minute jetzt mit einer Anfrage in
  der Mitte vergehen (`aMinutePassesInUse`), sonst prüften sie die Pause statt den Zweifel; sie werden weiter
  rot, wenn man den Zweifel entfernt. Jede neue Bedingung einzeln entfernt: je ein Test rot.
- **Geprüft:** `task check:fast BASE=origin/main` grün. `task ci:android -- --no-daemon` grün auf `419917de`
  (5 min; 13 Testaufgaben, 1844 Fälle, 0 rot, 0 übersprungen), danach nur noch eine Testzeile und Dokumente.
  `task android:e2e` auf `6b18ce99`: 16 von 16 grün, 315 s. In den 16 Logcats: «the network changed before the
  request left» 0-mal; «the server did not prove itself» 11-mal, alle in `OfflineFlowTest` (3, Netz aus) und
  zwei Schaukästen gegen `192.0.2.10` (je 4); «the proof kept starting over» 0-mal; «server proven» 8-mal im
  ganzen Lauf, gleich viele wie vor der Regel.
- **Reviews:** Sicherheits-Review und Code-Review je zweimal gelesen, kein offener Befund. Das
  Sicherheits-Review fand eine zu günstige Aussage im ADR (das Fenster mitten in der Benutzung ist nicht auf
  60 s begrenzt); sie ist berichtigt.
- **Emulator-Job in der CI von #221 rot** (informativ, nicht im Gate; Lauf 45253038403):
  `PlayerFlowTest.filmAndEpisodes` wartete bei der Anmeldung 20 s vergeblich auf die Profilwahl. Direkt nach der
  Anmeldung meldete der Emulator drei Netzwechsel in 0,14 s; die Profilanfrage, die unterwegs war, scheiterte
  mit «the network changed before the request left», und die Profilwahl fragte nicht neu. Die Regel dahinter
  gibt es seit #219 unverändert. **Offen:** Die Profilwahl erholt sich nicht von selbst, wenn ihre erste
  Anfrage an einem Netzwechsel scheitert; eigene Untersuchung läuft.

## Serverbeweis: jeder Sprung merkt seinen Bruch, Zweifel nach einem Abbruch (23. November 2026, PR #220)

Die drei Lücken im `ServerIdentityGate` (`android/core/api`), die PR #219 und ADR 0040 offen liessen, sind
geschlossen, dazu eine vierte, die beim Bau auffiel. PR #220 baut auf #219 auf (Zweig
`claude/android-beweis-drei-luecken`), gemergt am 23. November 2026 (Merge-Commit `86583a66`). Betroffen sind
nur Server über HTTP.

- **1. Wiederholung von OkHttp (Sicherheit, M-1).** Bricht eine Verbindung aus dem Vorrat, wiederholt OkHttp
  die Anfrage selbst auf einer neuen; diese Wiederholung trug Token und Gerätekennung mit dem alten Beweis.
  Jetzt merkt sich der Netzwerk-Interceptor (`hop`) selbst, wie sein Sprung endet: Ein Bruch verwirft den
  Beweis und schliesst die unbenutzten Verbindungen, bevor OkHttp wiederholt. Der nächste Sprung holt im
  selben Netz zuerst einen neuen Beweis und geht dann weiter. Eine tote Verbindung des echten Servers bleibt
  so unsichtbar; an ein fremdes Gerät geht nach dem Bruch nichts mehr. Die Wiederholung bleibt bei OkHttp,
  das Gate sendet nichts selbst ein zweites Mal. Grenze: der zweite eigene Bruch einer Anfrage.
- **2. Abgebrochener Beweis.** Bricht die App die Anfrage ab, die gerade den Beweis holt, ist das kein
  Fehlschlag mehr: keine Sperre von 5 s, Wartende beginnen eine neue Runde.
- **3. Zweifel nach einem Abbruch.** Ein Abbruch durch die App lässt den Beweis stehen (PR #219) und setzt
  ihn jetzt in Zweifel: Ist er 1 min alt, beweist die nächste neue Anfrage zuerst neu; Anfragen, die
  unterwegs sind, laufen weiter; scheitert die Erneuerung, ist der Beweis weg. Damit sind die Kosten von
  PR #219 von 10 min auf 1 min begrenzt.
- **4. Bruch beim Lesen der Antwort (beim Bau gefunden, eigener Commit `a844e861`).** Brach die Verbindung in
  einem Segment des Players oder in einem Download, sah das Gate nichts, und die nächste Anfrage fand den alten
  Beweis. Der Antwortkörper wird jetzt beobachtet. Lässt sich einzeln zurücknehmen, falls Marco das nicht in
  dieser Änderung will.
- **Aus den Reviews dazugekommen:** Ein Bruch aus einem Netz, das gerade gegangen ist, zählt 30 s lang nicht
  (nach einem Netzwechsel brechen die alten Verbindungen im Bündel und verwarfen sonst den frischen Beweis).
  `reset` («Server wechseln») zählt wie ein Bruch. Ein Beweis, den ein Bruch überholt hat, verbraucht keine
  der drei Runden mehr. Scheitert ein neuer Schlüssel, den der Nutzer bestätigt, bleibt der Beweis des
  gemerkten. Zwei neue Logzeilen: «server proven», «connection broke, proof forgotten».
- **Ein Fehler im eigenen Entwurf, vom Wiederholungslauf gefunden:** Die erste Grenze («ein Nachbeweis je
  Anfrage») liess eine Anfrage scheitern, die den Beweis erst an den Bruch einer anderen und dann an ihren
  eigenen verlor (`manyConnectionsThatBreakAtOnceFailNoRequest`, einmal in zehn Läufen rot). Jetzt gilt der
  zweite eigene Bruch als Grenze; der Fall hat einen eigenen Test, danach 20 und 12 Läufe ohne Fehler.
- **Tests:** `ServerIdentityGateTest` hat 54 Fälle (vorher 25). Vor der Änderung 14 von 39 rot, darunter die
  Wiederholung ohne Beweis (`… /dropped on 0 with token, /dropped on 1 with token` ohne `proof` dazwischen);
  jeder später ergänzte Fall war vor seiner Korrektur rot. Ein alter Fall ist geändert:
  `aServerThatHangsUpForgetsTheProof` erwartet jetzt den einen neuen Beweis unterwegs und den Fehler, den die
  App sieht; die anderen 24 sind unverändert. Jede neue Bedingung einzeln entfernt: je ein Test rot (32
  Entfernungen).
- **Geprüft:** `task check:fast BASE=origin/main` grün. `task ci:android -- --no-daemon` grün auf `3fe70263`
  (5 min 5 s; 13 Testaufgaben, 1840 Fälle, 0 rot, 0 übersprungen; `SetupBackTest` grün), danach nur noch eine
  Fehlermeldung, ein Kommentar, drei Testzeilen und Dokumente. `task android:e2e` auf `515079f8`: 16 von 16
  grün, 322 s. In den 16 Logcats: «the network changed before the request left» 0-mal; «the server did not
  prove itself» 11-mal, alle in `OfflineFlowTest` (3, Netz aus) und `TvLinkShowcaseTest` (8, Adresse
  `192.0.2.10`); die neue Meldung «the proof kept starting over» 1-mal, ebenfalls gegen `192.0.2.10` (drei
  Runden: zweimal brach die Seite den Beweis ab, einmal änderte sich das Netz). «server proven» 8-mal im
  ganzen Lauf, «connection broke, proof forgotten» 0-mal.
- **Reviews:** Sicherheits-Review und Code-Review je dreimal gelesen, kein offener Befund. Der mittlere Befund
  des Sicherheits-Reviews ist die bekannte Grenze selbst und steht jetzt deutlich in ADR 0040: Die erste
  Anfrage nach einem verdeckten Netzwechsel geht mit Token hinaus, und wer die Adresse des Servers hält, kann
  sie lesen. Das Gate nimmt das nicht zurück.
- **Entschieden und gebaut mit PR #221 (siehe oben):** «Verfall nach Ruhe» (Vorschlag des Sicherheits-Reviews): Ein
  Beweis zählt nicht mehr, wenn 60 s kein Sprung zum Server lief, dazu eine kürzere Haltedauer der
  Verbindungen (90 s). Es schlösse das Fenster «erste Anfrage nach einer Pause» und kostet einen Beweis nach
  jeder Pause über 60 s. Begründung und Kosten in ADR 0040, «Nachtrag 23. November 2026, zweiter Teil»,
  «Nicht gebaut».
- **Kosten, die bleiben:** Nach einer Pause von 2 bis 5 min trifft die erste Anfrage eine Verbindung, die der
  Server geschlossen hat; das kostet einen Beweis je gebrochene Verbindung, höchstens fünf, und der Nutzer
  merkt nichts.

## Korrektur: Ein Abbruch in der App kostet den Serverbeweis nicht mehr (23. November 2026, PR #219)

Gemergt am 23. November 2026 (Merge-Commit `8fcec552`). Der App-Fehler aus PR #218 ist behoben. `ServerIdentityGate` (`android/core/api`) verwarf den Beweis des
Servers nach jeder gescheiterten Anfrage, auch wenn die App sie selbst beendet hatte: ein Bild beim Verlassen
einer Seite, ein Segment beim Spulen, ein Aufruf, dessen Coroutine abgebrochen wurde. Anfragen, die in dem
Moment unterwegs waren, scheiterten mit «the network changed before the request left». Betroffen waren nur
Server über HTTP.

- **Geändert:** Das Gate behält den Beweis, wenn der Aufruf abgebrochen ist (`Call.isCanceled`, sofern er kein
  eigenes Zeitlimit hat) oder wenn Okio auf einem unterbrochenen Thread eine `InterruptedIOException` meldet,
  die keine `SocketTimeoutException` ist. Zeitlimit, abgelehnte und zurückgesetzte Verbindung verwerfen ihn
  wie bisher; jeder Sprung prüft weiter Netz und Alter des Beweises. Nur `ServerIdentityGate.kt` und sein Test.
- **Gewählt ist die schmale von zwei Varianten.** Die zweite (eine Anfrage, die in `hop` scheitert, beweist neu
  und geht noch einmal) war nicht nötig: Alle vier sichtbaren Fälle der Messung folgten auf einen Abbruch in
  der App (zwei abgebrochene Aufrufe, zwei unterbrochene), keiner auf einen echten Netzfehler. Beleg je Fall in
  `docs/perf/K27-android-ci.md`, «Behoben: die App verwarf den Serverbeweis nach einem abgebrochenen Aufruf».
- **Was es kostet (ADR 0040, «Nachtrag 23. November 2026»):** Die Änderung wirkt nur in der bekannten Grenze
  (ein Always-on-VPN verdeckt den WLAN-Wechsel). Hängt dort eine Anfrage und verlässt der Nutzer die Seite vor
  dem Zeitlimit, löst das keinen neuen Beweis mehr aus; der alte gilt bis zum nächsten Verbindungsabbruch, den
  das Gate sieht, höchstens 10 min. Dasselbe gilt für ein Zeitlimit der Coroutine um einen Aufruf (heute nur
  `OfflineEngine.beforeSignOut`). Das Sicherheits-Review trägt das als dokumentierte Kosten mit.
- **Tests:** acht neue Fälle in `ServerIdentityGateTest`, zusammen 25. Vor der Korrektur 2 von 21 rot mit
  genau der Meldung aus dem Emulator, danach 25 von 25 grün; die 17 alten Fälle unverändert. Jede Bedingung der
  Erkennung hat einen Fall, der ohne sie rot wird (drei Läufe mit je einer entfernten Bedingung).
- **Geprüft:** `task check:fast BASE=origin/main` grün (2 min 18 s, Stand `eaf9ed5c`; danach nur Testquellen
  von `:core:api` und Dokumente geändert). `task ci:android -- --no-daemon` auf `d0eca342`: `android:check`
  grün (3 min 17 s), `android:test` im ersten Lauf rot, im zweiten grün (13 Testaufgaben, 1811 Fälle, 0 rot, 0
  übersprungen). `task android:e2e` (`sc_phone`, 12 GB und 8 Kerne): 16 von 16 grün, 323 s; in den 16 Logcats
  steht «the network changed before the request left» 0-mal (vorher 4-mal in fünf Läufen), bei fünf
  unterbrochenen API-Aufrufen im selben Lauf. Sicherheits-Review und Code-Review je zweimal gelesen, kein
  offener Befund an der Änderung.
- **Der rote erste Lauf:** `SetupBackTest.backLeavesPhone` und `backLeavesTablet` (`:app-mobile`), beide mit
  abgelaufener Wartezeit von 5 s auf den Titel der ersten Seite. Nicht wiederholbar: dasselbe Modul gleich
  danach 554 von 554 grün (`SetupBackTest` in 0,06 s), die Klasse allein grün, die Variante `foss` im zweiten
  Lauf grün; kein Speicherdruck im Käfig. Der Test startet die App ohne gespeicherten Server, also ohne Anfrage
  durch das Gate. Die Ursache ist nicht gefunden.
- **Offen, alle schon vor dieser Änderung:**
  - **OkHttps eigene Wiederholung nimmt den alten Beweis mit (Sicherheit). Behoben mit PR #220.** Bricht eine Verbindung aus dem
    Vorrat, wiederholt OkHttp die Anfrage auf einer neuen, unterhalb der Stelle, an der das Gate den Bruch sähe.
    Belegt mit einem Wegwerf-Test: Antwort 200, ein einziger Beweis, die Wiederholung auf der zweiten Verbindung
    trägt das Token. Das ist der Fall, den M-1 mildern soll (das fremde Gerät beantwortet die alte Verbindung
    mit einem Reset). Die Behebung braucht eine eigene Änderung mit Sicherheitsdurchsicht: den Bruch je Sprung
    erkennen, neu beweisen, einmal wiederholen.
  - **Ein unterbrochener Beweis sperrt 5 s. Behoben mit PR #220.** Wird der Thread der Anfrage unterbrochen, die gerade den Beweis
    holt, gilt er als gescheitert, und jede Anfrage scheitert 5 s lang sofort mit «the server did not prove
    itself». Belegt mit einem Wegwerf-Test; in den Messläufen und im Emulator-Lauf kam es nicht vor.
  - **`SetupBackTest` wackelt** (oben), einmal in drei Ausführungen gesehen. Abgeschottet am 24. November 2026 (siehe oben).
  - Ob der Job `android-emulator` ins Gate kommt, ist ein eigener Entscheid.

## Emulator-Job: sechs Testfehler behoben, ein App-Fehler gefunden (23. November 2026, PR #218)

Marco am 23. November 2026: die roten Tests des Jobs `android-emulator` untersuchen. Der Job war in jedem der
17 ausgewerteten Läufe rot. Sechs Ursachen lagen in den Tests, eine liegt in der App.

- **Behoben (nur Testquellen unter `android/app-mobile/src/androidTest`):**
  - `AudioFlowTest.kt:341`, in jedem Lauf rot: Die Radioseite öffnet mit dem Land des Profils, und das leitet
    der Server aus seiner Zeitzone ab. Die Testsender sind Schweizer Sender, der Runner läuft in UTC und bekam
    DE. Der Ablauf speichert jetzt CH, wie der Web-Ablauf.
  - `OfflineFlowTest.kt:247`/`:253`, 7 von 17: Die Warteschleife tippte bei jedem Blick aufs Bild; zwei schnelle
    Tipps sind ein Doppeltipp und spulen 10 s vor, bis der Film am Ende steht.
  - `SignInFlowTest.kt:368`, 3 von 17: Folgefehler. Das Aufräumen von `OfflineFlowTest` meldete ohne Netz ab, der
    Download blieb am Server, und «Meine Geräte» listete das Handy weiter.
  - `MessagesShowcaseTest`, 4 von 17: Die Zurück-Taste des Tests davor schloss die Seite des nächsten.
  - `PlayerFlowTest.kt:242`: Das Ausblenden der Bedienleiste läuft auf der Uhr des Tests, nicht auf der echten.
  - `MessagesFlowTest.kt:349`: Die Mitteilung wurde geprüft, bevor das System sie listete.
- **Offen, Fehler der App:** `ServerIdentityGate` verwirft den Beweis des Servers nach jeder gescheiterten
  Anfrage, auch wenn die App sie selbst abgebrochen hat (ein Bild beim Verlassen einer Seite, ein Segment beim
  Spulen). Eine gleichzeitig laufende Anfrage scheitert dann mit «the network changed before the request left».
  Gemessen in fünf Jobs: 80-mal verworfen, davon 75-mal nach einem Abbruch in der App; viermal traf es eine
  laufende Anfrage sichtbar, einmal scheiterte daran `MessagesFlowTest`. Betroffen sind nur Server über HTTP.
  Die Behebung braucht eine eigene Änderung mit JVM-Test und Sicherheitsdurchsicht.
- **Gemessen:** Lauf 45221096541, fünf gleiche Jobs mit den korrigierten Tests: vier grün, einer rot (der
  App-Fehler). Es sind die ersten grünen Läufe des Ablaufs auf dem Runner. Der Job bleibt ausserhalb des Gates,
  bis der App-Fehler behoben ist. Einzelheiten: `docs/perf/K27-android-ci.md`, «Rote Fälle im Emulator-Job».
- **Geprüft:** `task ci:android` und `task check:fast BASE=origin/main` auf `8951fb1e` grün (Lint samt
  Testquellen, JVM-Tests; nach dem Nachziehen von main). Lokal im Emulator
  (`sc_phone`, Server mit `TZ=UTC`, 12 GB und 8 Kerne): `AudioFlowTest` vor der Korrektur rot an `:341`, danach
  grün; der ganze Ablauf 16 von 16 grün (318 s, Stand mit den ersten vier Korrekturen); `PlayerFlowTest` und
  `MessagesFlowTest` mit den letzten beiden grün. Unabhängige Durchsicht des Diffs ohne Befund. Kein ganzes
  `task ci`: Der Pull Request ändert nur Testquellen der Handy-App und Dokumente.

## Korrektur: Die Handy-App meldet Push nicht mehr auf dem Haupt-Thread an (23. November 2026, Zweig `claude/android-push-main-thread`)

Erste Probe von Push auf einem echten Gerät: Pixel 10a mit Android 17, signierter Release-Bau `play`
1.0.0, Firebase-Projekt der App, Push-Weiterleitung unter `push.slouchcat.com`. Die App zeigte unter
«Push-Meldungen»: «Der Server hat das Abo dieses Geräts abgelehnt». Der Server war nie gefragt worden.

- **Ursache:** `PushRegistrar.subscribe` rief `RelayClient.register` direkt auf. Der Aufruf blockiert
  (OkHttp `execute` in `PushRelay.register`), und der Registrar läuft im Scope der App auf
  `Dispatchers.Main.immediate`. Android bricht einen Netzzugriff auf dem Haupt-Thread ab; im Log des
  Geräts stand bei jedem Versuch `push failed kind=NetworkOnMainThreadException`. Die Push-Weiterleitung
  bekam keine Anfrage.
- **Korrektur:** Der Aufruf läuft in `withContext(io)`. Der Dispatcher ist ein Parameter des Registrars
  (Vorgabe `Dispatchers.IO`), damit jeder `RelayClient` geschützt ist und der Test ihn setzen kann.
- **Warum die Tests es nicht fanden:** `PushRegistrarTest` nutzt eine Attrappe der Weiterleitung, und der
  Ablauf im Emulator (`MessagesFlowTest`) baut einen eigenen Registrar mit einer Attrappe für Googles
  Token; keiner ging mit echtem Firebase durch den Scope der App.
- **Geprüft:** Der neue Test `theRelayIsNeverAskedOnTheCallersThread` ist ohne die Korrektur rot («relay
  asked on Test worker») und mit ihr grün. Die übrigen blockierenden `execute()`-Aufrufe in `android/`
  laufen alle schon auf `Dispatchers.IO` (`ServerProbe`, `core/pairing/RelayClient`, `FileFetcher`).
  **Auf dem Gerät:** nach dem Einspielen kein `push failed` mehr; eine Testmeldung aus der App kam bei der
  Push-Weiterleitung an (`POST /v1/push/{address}`, 201, also an Google übergeben), und der
  Mitteilungsdienst des Handys führte danach eine Mitteilung der App im Kanal `general`. Marco hat die
  Testmeldung am Handy erhalten.
- **Nicht geprüft:** Meldung bei geschlossener App und im Stromsparmodus (Doze), Wechsel des
  Google-Tokens.
- **Offen, nicht angefasst:**
  - Der Sammel-`catch` in `PushRegistrar.locked` meldet jeden unerwarteten Fehler als
    `PushFailure.Server`. Die App sagt dann «Der Server hat das Abo … abgelehnt», auch wenn der Server
    nie gefragt wurde.
  - Die Unit-Tests von `app-mobile` hängen an den Firebase-Werten des Rechners. Stehen
    `slouchcat.firebase.*` in `~/.gradle/gradle.properties`, startet die Robolectric-App die
    Push-Planung, und 459 Tests fallen mit «WorkManager is not initialized properly» (`task check:fast`,
    `task android:test`). `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 5 empfiehlt genau diese Datei
    und nennt die Folge nicht. Bis das behoben ist: die vier Werte nur für den Release-Bau als
    Umgebungsvariablen `SLOUCHCAT_FIREBASE_*` setzen.

## CI: Job `android-emulator` rund 3,5 Minuten schneller (23. November 2026, PR #216)

Marco am 23. November 2026: Der Job `android-emulator (flow, informational)` dauert viel zu lange. Gemessen an
drei Pull-Request-Läufen: 15,2 bis 15,6 min. Davon waren 8 min der Ablauf am Gerät, 4 min der Gradle-Bau und
knapp 2 min das Einrichten.

- **Ursachen:** Der Gradle-Cache des Jobs war fast leer (er teilte den Schlüssel mit `android-contract`, der nur
  `core:api` baut, und speicherte selbst nie, weil er immer rot war). Der Gast lief mit zwei von vier Kernen und
  zeichnete 1080 × 2424 Pixel in Software.
- **Geändert:** Der Job liest den Gradle-Cache des Jobs `android` (nur lesend). Der AVD `ci_phone` hat vier
  Kerne und 720 × 1616 Pixel bei 280 dpi, also dieselben dp wie bisher. `scripts/android-e2e.sh` baut die beiden
  APKs im Hintergrund, während der Server eingerichtet wird und der Emulator startet; das gilt auch lokal.
- **Gemessen:** zehn Jobs in zwei Läufen eines Wegwerf-Workflows (45182593516, 45185868418; der Zweig ist
  gelöscht). Mit allen drei Änderungen 11,7 bis 11,9 min (drei Jobs). Der Gradle-Bau dauert 81 bis 119 s statt 4 bis 6 min,
  die Fälle laufen ein Viertel bis ein Drittel schneller. Tabellen: `docs/perf/K27-android-ci.md`, «Laufzeit des
  Emulator-Jobs».
- **Im Lauf des Pull Requests** (45190586671, Job 137748063267): 12,4 min. Der Gradle-Bau dauerte 85 s, die
  APKs waren 124 s nach dem Start des Skripts bereit, der Ablauf am Gerät dauerte 391 s. Das Einrichten war
  langsamer als in der Messung (SDK-Pakete 70 s, apt 39 s).
- **Bleibt:** Der Job ist weiter rot und steht nicht im Gate. `AudioFlowTest` war in zehn von zehn Jobs rot
  (das Radio spielt nicht innert 30 s), vier weitere Fälle gelegentlich; die Ursachen sind nicht untersucht.
  Die Wartezeit eines Pull Requests bestimmt der Job nicht: Am längsten laufen `server tests (2)` (22 min) und
  `android` (16 bis 18 min).
- **Geprüft:** Die zehn Jobs der Messung führen das geänderte Skript aus. Lokal `task android:e2e` (`sc_phone`,
  im Käfig mit 12 GB und 8 Kernen): APKs nach 40 s und Emulator nach 34 s bereit, 15 von 16 Fällen grün,
  `OfflineFlowTest.kt:253` lief in sein Zeitlimit von 30 s; die Wiederholung mit `CLASS=…OfflineFlowTest` war
  grün (111 s). Dieselbe Stelle war in 4 der 10 Runner-Jobs rot, der Fall wackelt also auch lokal. Die Mechanik
  des Hintergrund-Baus (Platz von `heavy-slot.sh`, eigene Prozessgruppe, Abbruch) ist mit einem
  Stellvertreter-Befehl geprüft. Kein `task ci` und kein `task check:fast`: Der Pull Request ändert nur
  `ci.yml`, das Skript des Emulator-Ablaufs und Dokumente, und keines der beiden Ziele liest eine dieser Dateien.

## Korrektur: das Zeichen der App sitzt in der Mitte (23. November 2026, Zweig `claude/logo-zentrierung`)

Marco meldete nach dem ersten Release-Bau der Handy-App: «Das Logo ist nicht sauber zentriert, vermutlich
überall.» Es stimmte überall, und es waren zwei Fehler.

- **Ursache 1, alle Stellen:** Das Zeichen (Katzenkopf mit Abspiel-Dreieck) sass in seiner Quelle
  `web/public/icon.svg` 24 von 512 Einheiten unter der Mitte seiner Fläche (Rand oben 136, unten 88,
  seitlich je 136). Jede Stelle trug dieselbe Form als Kopie und damit denselben Fehler: Starter-Symbol
  der Handy-App (3,4 dp zu tief), Symbol der TV-App, PWA-Symbole, Logo neben dem Namen in der Web-App
  (1,5 px zu tief), Platzhalter für fehlende Cover, Symbol für den Store.
- **Ursache 2, nur TV-Banner und Feature-Grafik:** Zeichen und Name sassen als Gruppe zu weit rechts
  (Banner 7,1 von 320 dp, Feature-Grafik 38 von 1024 px), weil der Generator die leere Fläche um das
  Zeichen mitgezählt hatte.
- **Korrektur:** Das Zeichen ist um 24 Einheiten nach oben gerückt (Rand oben und unten je 112), in der
  Quelle und in jeder Kopie. Gewählt ist die geometrische Mitte (die Mitte des umschliessenden
  Rechtecks): Sie ist messbar, gilt für runde wie eckige Masken und liegt zwischen den zwei optischen
  Massen (kleinster umschliessender Kreis: 18 Einheiten, Flächenschwerpunkt: 46 Einheiten). Das
  Abspiel-Dreieck bleibt wie üblich auf seinen Schwerpunkt zentriert. Der Generator des TV-Banners
  (`android/app-tv/banner/build_banner.py`) liest das Zeichen jetzt aus `web/public/icon.svg`, setzt
  Zeichen und Name nach dem Gezeichneten in die Mitte und schreibt auch die zwei Store-Grafiken
  `tv-banner.svg` und `feature-graphic.svg`.
- **Kopien:** Die Web-App hat das Zeichen nur noch einmal (`web/src/ui/logoMark.ts`, von `Logo` und
  `PosterFallback` benutzt). Neun Dateien können es nicht einbinden und tragen es weiter als Kopie
  (`icon.svg`, `spike/icon.svg`, drei Store-Grafiken, vier Android-Zeichnungen);
  `web/src/ui/logoMark.test.ts` prüft, dass das Zeichen in der Mitte sitzt und jede Kopie dieselbe Form
  hat, `LauncherIconTest` prüft die Mitte der zwei Ebenen des Starter-Symbols.
- **Geprüft:** gemessene Ränder vorher und nachher je Stelle im Pull Request; Bilder aus dem Emulator
  (Handy, TV), aus der Web-App und von den Store-Grafiken. Nicht geprüft: das einfarbige Symbol
  («Design-Symbole» von Android 13) im Bild, es trägt dieselbe Form und denselben Test.
- **Was Marco tun muss:** die Apps neu bauen und einspielen (das Symbol steckt in der App);
  `scripts/store-graphics.sh <Ordner>` neu laufen lassen und Symbol, Feature-Grafik und TV-Banner in
  der Play Console ersetzen, falls schon hochgeladen. Die Web-App zeigt es mit dem nächsten
  Server-Release; eine installierte PWA holt das neue Symbol erst nach erneutem Installieren.
- **Nachtrag, der unsichtbare Rand im Web-Logo (Marco am 23. November 2026: «Mach, was du für richtig
  hältst»):** Um das Zeichen lagen links und rechts je 8,5 px leere Fläche. Auf Anmelde- und
  Einrichtungsseite stand es darum 8,5 px rechts von der Kante der Überschrift, der Abstand zum Namen
  war 16,5 statt der vorgesehenen 8 px. `Logo` schneidet die Fläche jetzt auf die Breite des Zeichens
  (`LOGO_SIGN_VIEW_BOX`), die Höhe von 32 px bleibt. Der Link in der Kopfzeile (`.brand`) behält auf
  schmalen Schirmen, wo der Name ausgeblendet ist, ein Quadrat von 32 px zum Antippen. Nebenbei sitzt
  das Logo in der Kopfzeile jetzt auf der Mittellinie (Mitte bei 32,2 statt 29,2 von 64 px): Der Link
  war vorher eine Textzeile mit Platz für Unterlängen. Gemessen in Chromium und Firefox. WebKit läuft
  lokal nicht (`libavif16` fehlt); die Breite des Zeichens ist darum ausdrücklich gesetzt (Höhe mal
  Seitenverhältnis), kein Browser muss sie errechnen. Neun Storybook-Bilder nachgezogen
  (`ui-logo--*`, `ui-appheader--*`).
- **Offen:** Der Startbildschirm des Systems in der Handy-App ist grau (`Theme.Material.NoActionBar`),
  die App danach dunkel.

## Patch 1.43.1: Serienwunsch gilt sofort als erfüllt, auch wenn eine Staffel später eingelesen wird (23. November 2026, PR #212, veröffentlicht)

Marco meldete am 23. November 2026: «Strike Back» über die Android-App gewünscht, erscheint nicht in der Startreihe
«Erfüllte Wünsche». Befund auf CT 190 (Release 1.43.0, nur gelesen): Der Wunsch über die Staffeln 1 und 2 stand auf
«teilweise», obwohl beide Staffeln in der Bibliothek lagen. Sonarr importierte Staffel 1, der Scan fand sie, der
Serienjob ordnete die Serie zu und löste über `WithMatched` den Abgleich des Titels aus (Staffel 1 verfügbar).
Staffel 2 kam 80 Sekunden später. Ihre zehn Folgen liefen je einen eigenen `metadata.match`-Job, und der löste den
Abgleich nicht aus. Der Wunsch wartete auf den stündlichen `wishes.reconcile`, also bis zu 60 Minuten. Die Reihe
zeigt nur Wünsche im Zustand «verfügbar» (Marco, E-10); das bleibt so.

- **Korrektur:** Der Job einer Folge unter einer zugeordneten Serie meldet die Serie nach seinem Ende erneut
  (`matchEpisode`, `episodeHook` in `server/internal/metadata/match.go`), ob der Anbieter die Folge kennt oder nicht:
  Gezählt werden abspielbare Folgen. `TitleMatched` reiht den Abgleich des Titels unter seinem Idempotenz-Schlüssel
  ein. Keine Meldung gibt es für eine Folge, die der Serienjob schrieb, und für eine Folge einer Serie ohne
  Zuordnung.
- **Zwilling (Befund der unabhängigen Prüfung, behoben):** Eine Serie mit einem weich gelöschten Zwilling melden
  ihre Folgen nicht (`FindDeletedTwin`, nur lesend, jedes Alter). Die Kopie geht mit `library.relink` im Zwilling
  auf; ein für sie gemeldeter Wunsch verlöre mit dem Verschmelzen seinen Titel. Danach meldet wie bisher der
  Serienjob des Zwillings.
- **Restgrenzen, der Stundenlauf fängt sie:** Die Meldung der letzten Folge kann in einem gerade laufenden Abgleich
  untergehen (Fenster von Millisekunden). Scheitert nach dem Schreiben der Folge das Einreihen des Bild-Jobs,
  entfällt die Meldung. Eine Serie mit einem alten Zwilling, der nie verschmilzt, melden ihre Folgen nie.
- **Schon vorher so, nicht angefasst:** Verschmilzt eine Kopie, an der ein erfüllter Wunsch hängt (Reihenfolge
  «neuen Ordner hinzufügen, scannen, alten entfernen»), fällt `wishes.item_id` auf NULL und der Wunsch verliert
  seinen Titel.
- **Geprüft:** Beide neuen Tests in `server/internal/metadata/matched_test.go` sind ohne den jeweiligen Aufruf rot;
  `task check:fast`, `task server:lint` und `task ci` auf `4058b5ff` grün; unabhängige Prüfung in zwei Durchgängen.
  Keine Migration, Vertrag bleibt 1.43.0. Marco hat am 23. November 2026 «Ja, Patch 1.43.1» gewählt; der
  Versionscommit liegt auf demselben Zweig.
- **Veröffentlicht am 23. November 2026:** PR #212 gemergt (Merge `744ec9c6`), Tag `v1.43.1` auf dem
  Merge-Commit, Release-Lauf 45178154670 grün, `manifest.json` nennt 1.43.1. Der erste PR-Lauf (45163735384)
  endete rot, ohne dass ein Test fehlschlug: Vier Jobs hingen in `sudo apt-get update` an den Ubuntu-Spiegeln bis
  zu ihrem Zeitlimit; nach `gh run rerun --failed` war der Sammel-Check `ci` grün. `android-emulator (flow,
  informational)` war rot wie in den Läufen davor und zählt nicht für `ci`. Der Zweig ist gelöscht.
- **Beobachtet auf CT 190:** Der Stundenlauf stellte den Wunsch um 11:49 Ortszeit auf «verfügbar»; «Strike Back»
  steht seither in der Reihe «Erfüllte Wünsche». Die Korrektur selbst ist dort nicht abgenommen: CT 190 lief dabei
  auf 1.43.0, Marco hebt per Updater.

## Bau der Android-Apps (Konzept 27 und 26): Stand je Stufe (seit 21. November 2026)

Marco hat am 21. November 2026 den Bau beider Konzepte bestellt (Frage 34 und 35). Gebaut wurde vom 21. bis
23. November 2026. Was nur im Emulator oder gegen Nachbauten geprüft ist und was Marco selbst einrichten muss,
steht je Stufe dabei und gesammelt unten; die gesammelte Anleitung ist `docs/dev/ANDROID-INBETRIEBNAHME.md`.

### Stand je Stufe (23. November 2026)

| Stufe | Stand | PR (Merge) | Tag |
|---|---|---|---|
| Regeln vor Stufe 0 | in main | #192 (`4b1cf97d`) | – |
| K27 0 Messung | in main | #194 (`92a29b83`) | – |
| K27 1 Server | in main, Release 1.42.0 | #198 (`20cb5371`) | `v1.42.0` |
| K27 2 Dienste | in main; Abnahme auf Marcos Infrastruktur offen | #195 (`13ef4798`) | `relay-v1.0.0` |
| K27 3 Gerüst | in main | Teil 1 #197 (`69bf5a62`), Teil 2 #201 (`8d08f4ea`) | – |
| K27 4 Stöbern | in main | #201 (`8d08f4ea`) | – |
| K27 5 Videoplayer | in main | #201 (`8d08f4ea`) | – |
| K27 6 Downloads | in main | #202 (`a22a45dc`) | – |
| K27 7 Ton | in main | #206 (`30b61111`) | – |
| K27 8 Wünsche und Meldungen | in main | #204 (`c261f325`) | – |
| K27 9 Fernseher verbinden | in main | #203 (`1b267daf`) | – |
| K27 10 Öffentlich | Vorbereitung, Ausgabe und Foto-Lauf in main; Rest offen (Play Console, Fotos gegen den Vorführserver hinter HTTPS) | #200 (`64ae5bcd`), #209 (`9dce65e8`), #211 (`00b8bbb6`) | `app-v1.0.0` |
| K26 0 Messung | in main | #196 (`1cc6d95e`) | – |
| K26 1 Server: Ton und Fähigkeiten | in main, Release 1.43.0 | #199 (`f1f0f493`) | `v1.43.0` |
| K26 2a Gerüst | in main | #201 (`8d08f4ea`) | – |
| K26 2b Seiten | in main | #202 (`a22a45dc`) | – |
| K26 3 Videoplayer | in main | #202 (`a22a45dc`) | – |
| K26 4 Ton | in main | #208 (`ea676878`) | – |
| K26 5 Wünsche | in main | #205 (`80bec7a3`) | – |
| K26 6 Öffentlich | TV-Teil der Store-Unterlagen, Ausgabe und Foto-Lauf in main; Rest offen (TV-Spur in der Play Console) | #200 (`64ae5bcd`), #209 (`9dce65e8`), #211 (`00b8bbb6`) | `tv-v1.0.0` |
| Ausgabe (Symbol, Signatur, Bundles, Release-Weg, Anleitung) | in main | #209 (`9dce65e8`) | – |
| Übersetzungen der App-Texte (20 Sprachen) | in main | #210 (`f7f237d3`) | – |
| Bildschirmfotos für den Store (Skript; Bilder nicht im Repo) | in main | #211 (`00b8bbb6`) | – |
| Messkorrektur der RSS-Latte | in main | #207 (`ba7ea8c9`) | – |

**Tags der Apps:** `app-v1.0.0` und `tv-v1.0.0` stehen seit dem 23. November 2026 auf `00b8bbb6` (main nach
PR #211). Der Workflow `release-android.yml` lief für beide durch (Läufe 45168391941 und 45168390943: bauen,
signieren, veröffentlichen). Die GitHub-Releases «Slouchcat phone app 1.0.0» und «Slouchcat TV app 1.0.0»
tragen die unsignierten Release-Dateien (APK, AAB, `SHA256SUMS`; im Repo liegen keine Signatur-Secrets) und
sind nicht «latest»: «Latest» blieb das Server-Release. Das sind keine Store-Ausgaben; die Regel aus
`docs/dev/VERTRAEGLICHKEIT.md` wird erst mit der ersten Ausgabe im Play Store verbindlich. Einen Tag
`relay-v1.0.1` gibt es nicht (A-18).

**Ausgabe 1.0.1 (24. November 2026):** `app-v1.0.1` und `tv-v1.0.1` (`versionCode` 2 und 1 000 002) nehmen auf,
was seit 1.0.0 an den Apps korrigiert wurde: der Serverbeweis nach abgebrochenen Aufrufen, je Sprung und nach
einem Netzwechsel (PR #219 bis #223), die Anmeldung an der Push-Weiterleitung abseits des Haupt-Threads und
das zentrierte Zeichen in Starter-Symbol und TV-Banner. Die Dateien von 1.0.0 enthalten diese Korrekturen
nicht. Wie 1.0.0 sind es unsignierte Dateien an GitHub-Releases, die nicht «latest» werden, keine
Store-Ausgaben.

**Ausgabe 1.0.2 der Handy-App (26. November 2026):** `app-v1.0.2` (`versionCode` 3) nimmt die Korrektur der
Bühne auf der Startseite auf (PR #227): Sie bleibt beim Wechsel nicht mehr zwischen zwei Titeln stehen. Die
Dateien von 1.0.1 enthalten sie nicht. Die TV-App bleibt bei 1.0.1. Seit `tv-v1.0.1` hat sich an ihr und an
den gemeinsamen Modulen nichts geändert: Unter `android/` sind es seit `app-v1.0.1` nur die zwei Dateien der
Korrektur und die Versionsdatei, alle in `android/app-mobile`. Wie bisher unsignierte Dateien an einem
GitHub-Release, das nicht «latest» wird, keine Store-Ausgabe.

**Ausgabe 1.0.3 der Handy-App (26. November 2026):** `app-v1.0.3` (`versionCode` 4) nimmt den Schalter
«Darf Titel anfordern» im Blatt «Profil bearbeiten» auf (PR #229). Die Dateien von 1.0.2 enthalten ihn
nicht. Die TV-App bleibt bei 1.0.1. Anders als bei 1.0.2 hat sich ein gemeinsames Modul geändert
(`android/core/browse`, `ProfileSettingsViewModel`): Die TV-App zeigt und schickt das Wunschrecht weiter
nicht; mit ihrer nächsten Ausgabe liest auch sie eine gescheiterte Sitzungsabfrage beim stillen Nachladen
neu. Wie bisher unsignierte Dateien an einem GitHub-Release, das nicht «latest» wird, keine Store-Ausgabe.

### Eigene Entscheide des Baus

Die Entscheide A-1 bis A-18 hat der Bau selbst getroffen, wo das Papier eine Lücke liess oder ein Review
eine Abweichung verlangte. Sie sind keine Entscheide von Marco. (Nicht zu verwechseln mit den Spec-IDs A-1
bis A-9.)

| Nr. | Entscheid | Grund | Steht in |
|---|---|---|---|
| A-1 | Die Hilfeseite des QR-Codes liefert die Vermittlung selbst (`GET /tv`), nicht eine Website des Projekts (K27 15.2) | Im Repo gibt es keine Website; der Name der Vermittlung steckt so ohnehin in der Adresse des QR-Codes | ADR 0042 Punkt 3; `docs/relay/BETRIEB.md` Abschnitt 4 |
| A-2 | Das Logbuch des Baus liegt ausserhalb des Repos statt unter `.omc/state/` | Die Bau-Session durfte nicht in den Haupt-Checkout schreiben | nur hier |
| A-3 | JDK 21 statt JDK 17 (K27 5.7) | Robolectric braucht für SDK 36 Java 21 | ADR 0039 Punkt 7; `CLAUDE.md` «Werkzeuge»; `docs/perf/K27-android-handy.md` Punkt 10 |
| A-4 | Die Lizenzen des Android-SDK sind beim Installieren auf der Entwicklungsmaschine angenommen worden | Ohne sie lässt sich das SDK nicht installieren; der Auftrag verlangt SDK und Emulatoren | `scripts/install-android-tools.sh` (Kopfkommentar) |
| A-5 | `compileSdk` 37.2 statt 36; `targetSdk` bleibt 36 (Handy) und 34 (TV) | Compose 1.13, Material 3 1.5 und OkHttp 5.5 verlangen es | `docs/perf/K27-android-handy.md` Punkt 11; ADR 0039 Punkt 7 |
| A-6 | «Server hat einen neuen Schlüssel»: kein Blatt, das sich von selbst öffnet und zur Anmeldung führt; bestätigen nur ausdrücklich über «Mehr › Server» mit Fingerabdruck und der Angabe «im eigenen Netz»; ein anderer `serverKey` beim Neu-Einrichten zählt als anderer Server (Zugang weg) | Sicherheits-Review K27 Stufe 3 Teil 2 (H-1, H-2): Der Ablauf des Papiers hätte einem fremden Gerät im Netz Passwort oder Zugang geliefert | ADR 0040, «Nachtrag K27 Stufe 3: die Handy-App» |
| A-7 | TV-App: Texteingabe über die Eingabe des Systems statt der eigenen Bildschirmtastatur des HTML-Mockups (für die Suche gilt A-11) | Konvention auf Android TV (Tastatur des Geräts, Spracheingabe); das Mockup brauchte eine eigene, weil ein Browser keine hat | nur hier |
| A-8 | «Profile verwalten» fragt im Hauptprofil die PIN nicht erneut (Sicherheits-Review K27 Stufe 5, M-1, nicht gebaut) | K27 4.6 nennt nur den Fall ohne PIN, die Web-App verhält sich gleich; eine zweite PIN-Abfrage nur in der App wäre eine Regel neben dem Server (Regel 12) | nur hier |
| A-9 | Leiste der TV-App wie im Mockup: Merkliste, Gesehen und Sammlungen als «Meine Listen» im Menü «Bibliotheken» und hinter «Alle» der Reihen auf «Start»; höchstens fünf Bibliotheken, dann «Alle Bibliotheken …» | Code-Review K26 Stufe 2b (M-3): Die Leiste blätterte nicht und lief aus dem Bild | Punkt «Konzept 26, Stufe 2, Teil b» unten |
| A-10 | Die Bühne der Startseite holt Inhaltsangabe und Genres des gezeigten Titels über `getItem` (gemerkt je Titel), in beiden Apps | Ohne Vertragsänderung; `getHome` liefert beides nicht | ADR 0039, Nachtrag 22. November 2026; Punkt «Gemeinsame Module» unten |
| A-11 | Suche am Fernseher: Die eigene Tastatur des Mockups bleibt, dazu eine Taste «Tastatur des Geräts» für alle Schriften; Backspace einer echten Tastatur löscht | Die eigene Tastatur kennt nur lateinische Zeichen | Punkt «Konzept 26, Stufe 2, Teil b» unten |
| A-12 | Gemeinsames Modul `:core:browse` für die ViewModels beider Apps, gebaut nach K27 Stufe 6 | Code-Review K26 Stufe 2b (M-1): neun ViewModels waren kopiert; der Zeitpunkt vermied Konflikte mit dem laufenden Bau | ADR 0039, Nachtrag 22. November 2026 |
| A-13 | Der Ablauf im Emulator steht nicht im Gate: `android-contract` im Gate, `android-emulator` nur zur Information | Der Emulator stürzte auf den Runnern ab; K27 5.7 lässt die Frage offen («misst Stufe 3») | `docs/perf/K27-android-ci.md` |
| A-14 | Aus dem Sicherheits-Review K27 Stufe 9 nicht gebaut: L-3 (Prüfwert auf beiden Bildschirmen) und L-5 (PIN vor dem Koppeln im Hauptprofil) | K26 4.6 sieht keinen Prüfwert vor; L-5 wäre eine Vertragsänderung (wie A-8) | Punkt «Konzept 27, Stufe 9», «Bewusst nicht gebaut» |
| A-15 | (a) «Filme» und «Serien» der Wünsche am Fernseher sind Reihen in «Entdecken», die nachladen; (b) die Hauptsuche der TV-App zeigt «Noch nicht in der Bibliothek?» wie Handy und Web | (a) Das TV-Mockup 32 hat keine eigenen Reiter, das Papier nennt sie nur in einer Aufzählung; (b) gleiche Logik in allen Clients | Punkt «Konzept 26, Stufe 5», «Abweichungen» |
| A-16 | Keine Prüfsummen-Datei für Gradle (`verification-metadata.xml`) im Paket «Ausgabe» | Sie bricht mit jedem Dependabot-Update und braucht einen eigenen Ablauf | `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 7.2, «Restrisiko» |
| A-17 | `deploy/scripts/measure-healthy.sh` misst den Leerlauf mit `--network none`; die Grenze bleibt 80 MB | Der Server holt beim ersten Start den Radiokatalog aus dem Internet; die Messung hing an einem fremden Dienst | `docs/perf/M9.md` Abschnitt 5 |
| A-18 | Kein Tag `relay-v1.0.1` | Seit `relay-v1.0.0` änderten sich nur `relay/internal/pairing` und das Prüfprogramm `paircheck`; die zwei Images bauen `cmd/pair` und `cmd/push`, die das Paket nicht einbinden. Ein neuer Tag ergäbe dieselben Dienste | `git diff relay-v1.0.0..main -- relay` |

**Weiterer Entscheid des Baus ohne Nummer:** die Tippsperre im Videoplayer
(Code-Review K27 Stufe 5, L-6) ist nicht gebaut, weil weder Papier noch Mockup sie nennen.

**Abweichungen der Agenten** (in den Reviews geprüft und belassen; Einzelheiten in den Stufen-Punkten unten):

- **K27 Stufe 2:** Der Port der Dienste ist am Mietserver an `127.0.0.1` gebunden; falsches Abholgeheimnis
  gibt 403; `data.wp` ist Standard-Base64 mit Füllung.
- **K26 Stufe 1:** MP3 in HLS neu kodiert; TrueHD, PCM und unbekannte Formate im Remux neu kodiert;
  Dolby-Kopie nur mit `maxAudioChannels`; E-AC-3 bis 1024 kbit/s.
- **K27 Stufe 3:** «angemeldet heute / vor 3 Tagen» statt «seit …» in «Meine Geräte».
- **K26 Stufe 2a:** Taste «Öffnen» im PIN-Feld; «Vermittlung ändern» auf der Kopplungsseite; Zurück führt
  zuerst in die Leiste; Zurück auf «Verbunden» bestätigt nichts; neuer Schlüssel des Servers am Fernseher =
  Hinweis und neu einrichten.
- **K27 Stufe 4:** Genre- und Bibliothekskacheln ohne Bild (der Vertrag liefert keins); acht Profilfarben;
  PIN-Längen 4–8 und 6–12 wie im Vertrag; «Empfehlen» ohne Profilnamen (der Server empfiehlt allen).
- **K27 Stufe 6:** «Niedrig» statt «Sparsam» (vorhandener Text der Web-App).
- **K27 Stufe 7:** Mini-Player auch für Hörbuch und Podcast; Webradio ohne Zeitversatz; Podcast-Abo =
  Merkliste («Merken»).
- **K27 Stufe 8:** Adresse der Push-Weiterleitung nur beim Bau änderbar (F-21); Ereignisse je Kanal;
  Ankündigungen als Karte; Ziel «Wünsche» immer in der Leiste.
- **K27 Stufe 9:** keine Eingabe des Codes von Hand (Papier und Mockup sehen keine vor); Scanner der Bauart
  `foss` innerhalb der Seite; kein `FLAG_SECURE`; der Gutschein lässt sich nicht zurückziehen (verfällt nach
  2 Minuten).
- **K26 Stufe 3:** Folgenmenü in normaler Breite; Qualität ohne «Original», ab Werk «Automatisch»; Zeile
  «Untertitelsprache»; Countdown-Karte 450 dp. Der zuerst gebaute Knopf «Tempo» ist wieder entfernt (Papier
  und Mockup nennen keinen).
- **K26 Stufe 4:** Sprünge −15/+30 s wie in Web- und Handy-App (TV-Mockup 30/30, das Papier nennt keinen
  Wert); kein Schlaftimer; Länder als Seitenmenü; keine Reihe «Meine Sender» auf «Start».
- **K26 Stufe 5:** «Filme» und «Serien» als Reihen (A-15); dritter Reiter «Suchen» statt eines Blatts;
  Kapitelname beim Spulen (Mockup zeigt keinen); Bewertung an zweiter Stelle; Zählung mit Ankündigungen.
- **Ausgabe:** `versionCode` der Handy-App unter 1 000 000, der TV-App ab 1 000 001 (ein Store-Eintrag);
  Abbruch, wenn die Signaturwerte nur teilweise gesetzt sind; Store-Symbol als volles Quadrat;
  Feature-Grafik ohne Handy.
- **Alle Stufen:** `compileSdk` 37.2 (A-5).

### Nur im Emulator oder gegen Nachbauten geprüft

| Was | Geprüft mit | Steht in |
|---|---|---|
| Handy-App, alle Bereiche | Emulatoren `sc_phone` und `sc_tablet` (API 36), `task android:e2e` 16 Fälle; Krypto auch auf API 28 | `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 8; `docs/perf/K27-android-handy.md` «Nur im Emulator geprüft» |
| TV-App, alle Bereiche | Emulator `sc_tv` (Google TV, API 34), `task android:e2e:tv` 12 Fälle (Stand K26 Stufe 4) | `docs/perf/K26-android-tv.md` «Nur im Emulator geprüft» |
| Ton am Fernseher | nur Software-Decoder, PCM Stereo; Dolby und Durchreichen nicht | `docs/perf/K26-android-tv.md` Stufe 3 und 4 |
| Messwerte (erstes Bild, Tippen bis Ton, offline) | nur im Emulator | `docs/perf/K27-android-handy.md` Stufe 5 bis 7; `docs/perf/K26-android-tv.md` Stufe 3 |
| Server 1.42.0 und 1.43.0 | Prüfprogramme `task apicheck`, `task devicecheck`; keine echte App und kein echter Fernseher gegen einen laufenden Server zu Hause | Punkte K27 Stufe 1 und K26 Stufe 1 unten |
| Vermittlung und Push-Weiterleitung | lokal in Containern, Umzugsprobe nachgestellt | `docs/relay/BETRIEB.md` Abschnitt 8 |
| Push | Attrappe `fcmfake` statt Googles Dienst | `docs/perf/K27-android-handy.md` Stufe 8 |
| Kopplung Handy und Fernseher | `task android:pair:host`, `task android:e2e:pair` (echte TV-App im Emulator, Handy-Logik als Programm auf dem Rechner) | `docs/perf/K27-android-handy.md` Stufe 9 |
| Wünsche | Attrappen von Seerr und TMDB | `scripts/android-helpers.sh` |
| Webradio | Teststationen | `scripts/android-helpers.sh` |
| Signieren | Wegwerf-Schlüssel über Gradle und `task android:sign` | `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 6 |

### Offen

| Was | Steht in |
|---|---|
| Vermittlung und Push-Weiterleitung: Der Bau hat sie nur lokal und gegen Nachbauten geprüft. Betrieb, Überwachung und die Umzugsprobe liegen ausserhalb dieses Baus; die Abnahme nach der Betriebsanleitung ist offen | `docs/relay/BETRIEB.md` Abschnitt 9 |
| Firebase-Projekt und echte Zustellung von Push (geschlossene App, Stromsparmodus) | `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 5; `docs/perf/K27-android-handy.md` Stufe 8 |
| Echte Geräte: Gerätechecklisten der Handy-App, Abnahmeliste der TV-App je Gerät und Tonanlage | `docs/perf/K27-android-handy.md` Stufe 5 bis 9 und «Auf einem echten Gerät …»; `docs/perf/K26-android-tv.md` «Auf den drei Geräten nachzumessen», Stufe 3 und 4 |
| Abnahme mit echtem Seerr an Handy und Fernseher | `docs/planning/27-android-handy-app.md` Abschnitt 13 (Stufe 8); `docs/planning/26-android-tv.md` Abschnitt 10 (Stufe 5) |
| CT 190 hat der Bau nicht berührt: Abnahme von 1.42.0 und 1.43.0 auf CT 190, Kopplung gegen CT 190 mit dem Prüfprogramm als Fernseher | `docs/planning/27-android-handy-app.md` Abschnitt 13 (Stufen 1 und 9); `docs/planning/26-android-tv.md` Abschnitt 10 (Stufe 1) |
| Play Console: App anlegen, Upload-Schlüssel, interne Testspur, geschlossener Test, Produktion, TV-Spur; Platzhalter in den Unterlagen | `docs/store/VEROEFFENTLICHEN.md`, Abschnitt «Noch einzutragen» |
| GitHub: Environment `android-release` mit Pflicht-Reviewer und Tag-Regel, Tag-Ruleset, Signatur-Secrets (der erste Lauf von `release-android.yml` lief ohne sie und lieferte unsignierte Dateien) | `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 7.1 |
| Bildschirmfotos für den Store gegen den Vorführserver hinter HTTPS neu aufnehmen (der Lauf vom 23. November 2026 zeigt HTTP-Hinweise und `10.0.2.2`); Bilder liegen nicht im Repo | `docs/store/grafiken.md`, `scripts/store-screenshots.sh`, `scripts/store-graphics.sh` |
| Prüfsummen der Gradle-Abhängigkeiten (`android/gradle/verification-metadata.xml`, A-16) | `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 7.2, «Restrisiko» |
| Emulator auf dem Runner: seit `-gpu swangle_indirect` kein Absturz, aber 13 von 16 Fällen grün; der Job bleibt ausserhalb des Gates | `docs/perf/K27-android-ci.md`, «Absturz des Emulators (23.11.2026)» |
| Dolby-Tonspur, die erst nach dem ersten Segment beginnt: Start eines Remux mit Tonkopie scheitert | ADR 0041 |
| Erster Abgleich des Radiokatalogs braucht kurz über 100 MB | `docs/perf/M9.md` Abschnitt 5 |
| Web-Tests, die unter Last der Maschine flatterten und im Nachlauf grün waren (Altbestand, die Zweige änderten am Web nur Sprachdateien): `web/e2e/offline-pin.spec.ts:20` und `web/e2e/sidecar.spec.ts:25` (Firefox), `web/e2e/admin-radio.spec.ts:345` und `web/e2e/admin-stats.spec.ts:33` (Chromium), `web/e2e/downloads.spec.ts:44` (Firefox); Vitest mit Zeitüberschreitungen unter Last, darunter `web/src/app/radio/useRadio.test.tsx` | die genannten Dateien |
| CI: Der Job `android` scheiterte an drei Pull Requests am Download-Limit von Maven Central (429), solange main keinen Gradle-Zwischenspeicher hatte (main überspringt geprüften Inhalt und speicherte darum keinen); seit dem vollen main-Lauf vom 23. November 2026 treffen Pull Requests den Zwischenspeicher. Kommt ein Zweig mit geänderten Gradle-Dateien, lädt er wieder frisch | `docs/perf/K27-android-ci.md` |
| CI: Mit dem Zwischenspeicher laufen die JVM-Tests auf den Runnern anders getaktet; zwei Rennen in Tests (nicht in der App) traten auf und sind behoben (`DownloadsViewModelTest`, `AudioServiceTest`). Drei Verdachtsfälle ohne Beleg sind nicht geändert: `OfflineEngineTest` (Liste `syncs`), `OfflineWorkerTest.tearDown`, `FileFetcherTest` (Abbruch) | `docs/perf/K27-android-ci.md` |
| Glossar: «In Beschaffung» in Italienisch und Französisch und der Webtext `wishes.state.processing` widersprechen der Regel «wird geholt»; Ungarisch hat für «Läuft gerade» zwei Fassungen (`app.player.nowPlaying`, `tv.audio.nowPlaying`); «Vermittlung» und «Push-Weiterleitung» tragen in pl, tr und nb verschiedene Wörter | `docs/i18n/glossar.md` Abschnitt 8 und 9 |
| Beispieladresse aus einem Heimnetz in `admin.integrations.seerr.urlHelp` und `urlPlaceholder` (`web/src/locales/de.json`, `en.json`; Altbestand) | die genannten Dateien |
| Nicht gebaut, weil der Vertrag es nicht liefert: «Mehr davon» (beide Apps), Budget des Servers in der Speicheranzeige, Regeln je Serie oder Podcast, «Qualität für neue Downloads», Lizenzfristen, Webradio «Zuletzt gespielt», sichere Zuordnung «dieser Fernseher» beim Koppeln (bräuchte eine Gerätekennung beim Einlösen) | Punkte K27 Stufe 4, 6, 7, 9 und K26 Stufe 2b unten |
| Sicherheitsvorschläge ohne Bau: A-8, A-14 | oben |
| K26 Stufe 4 (#208) und «Ausgabe» (#209) warten auf das Gate; die Übersetzungen auf ihren PR | Tabelle oben |

**Was Marco tun muss**, steht als eine Liste in `docs/dev/ANDROID-INBETRIEBNAHME.md` Abschnitt 9 «Das muss
Marco tun».

### Die Stufen im Einzelnen

- **Regeln (PR #192):** `CLAUDE.md` Regel 11, Spec «Non-Goals» und Plan Abschnitt 1 nennen die
  Android-Handy-App, die Android-TV-App und die zwei Dienste aus `relay/` als Ausnahmen.
- **Konzept 27, Stufe 0 «Messung» (PR #194):** Bericht `docs/perf/K27-android-handy.md` mit einem Entscheid
  je Punkt: Tink für HPKE und Ed25519, Push-Satzgrösse 2700, openapi-generator mit Vorlauf für den
  Kotlin-Client, Download-Wiedergabe über eine lokale HLS-Liste, Übertragungsauftrag des Systems ab API 34,
  WorkManager für Auto-Downloads, eigene Lint-Regel für Regel 9, Robolectric für Oberflächentests.
  **Nur im Emulator gemessen** (API 36 und API 28). Offen für ein echtes Gerät: HEVC 10 Bit, HDR, 20 GB über
  Nacht, WorkManager über einen Tag. Offen bis zum Firebase-Projekt: echte Zustellung von Push.
  Abweichungen vom Papier: `compileSdk` 37.2 statt 36 (die heutigen Bibliotheken verlangen es, `targetSdk`
  bleibt 36 und 34) und JDK 21 statt 17 (Robolectric auf SDK 36).
- **Konzept 27, Stufe 2 «Dienste»:** neues Go-Modul `relay/` mit zwei Programmen und zwei Images:
  - **Vermittlung** (`relay/cmd/pair`): Treffpunkt für das Einrichten eines Fernsehers per Scan, nur im
    Arbeitsspeicher, Abholen nur mit Abholgeheimnis, Hilfeseite `/tv` für den QR-Code.
  - **Push-Weiterleitung** (`relay/cmd/push`): nimmt Web-Push von Slouchcat-Servern an, prüft die
    VAPID-Unterschrift und reicht den Geheimtext an Googles Push-Dienst weiter. 410 nur, wenn Google das
    Token nicht mehr kennt; jeder eigene Fehler ist 503.
  - Dazu die Prüfprogramme `paircheck` und `pushcheck`, der Nachbau `fcmfake` (nur für Tests), die
    Überwachung `watch`, Compose-Dateien unter `deploy/relay/`, `docs/relay/BETRIEB.md`, ADR 0042 und 0044,
    `task relay:check` und `relay:test`, CI-Job `relay`, Release-Workflow für Tags `relay-v*` (legt kein
    GitHub-Release an, damit die Update-Prüfung des Servers unberührt bleibt).
  - Gemeinsame Testvektoren für Go und Kotlin in `testdata/crypto/`.
  - **Geprüft:** Tests des Moduls, getrenntes Code- und Sicherheits-Review mit Korrekturrunde, Verifier;
    beide Dienste lokal in Containern gegen den Nachbau von Googles Push-Dienst, Umzugsprobe im Kleinen
    (zweite Instanz mit TLS-Profil unter einem Probenamen, lokale Prüf-CA).
  - **Offen, braucht Marcos Infrastruktur** (`docs/relay/BETRIEB.md` Abschnitt 9): zwei Container hinter
    dem vorhandenen Reverse-Proxy, DNS-Einträge, Firebase-Projekt und echte Push-Probe, Meldung der
    Überwachung, Umzugsprobe auf einer zweiten Maschine. Die Stufe gilt erst mit diesen Belegen als
    abgeschlossen.
- **Konzept 27, Stufe 1 «Server» (Release 1.42.0, Vertrag 1.42.0, Migrationen 00082 bis 00085, ADR 0040):**
  der Serverteil für beide Apps. Alles zusätzlich, nichts Brechendes; die Web-App verhält sich wie bisher.
  - **Drei Sitzungsarten** (`sessions.kind`): Browser (Cookie, 30 Tage gleitend), App (Bearer, Handy und
    Tablet) und Gerät (Bearer, Fernseher). App- und Gerätesitzungen laufen nicht ab (E-15, F-4). Die Art
    steht in der Sitzung, der Träger muss passen; `admin` und `owner` sind für Bearer immer gesperrt.
  - **Erlaubnisliste `x-clients`** je Operation im Vertrag: `app` an allen Operationen des Nutzerbereichs,
    `tv` an den 93 aus Konzept 26 Anhang B; sonst 403 `client_not_allowed`. Ein Test ruft jede Operation
    mit einem App- und einem TV-Token des Besitzers auf.
  - **«App anmelden»** (`appLogin`): Token, Gerätezeile mit Name und Art sofort, Gerätekennung vom Server.
    Gerätekennung im Kopf `X-Slouchcat-Device` für Anfragen ohne Sitzung. Die Aufräumung nach 400 Tagen
    verschont Geräte mit einer Sitzung ohne Ablauf.
  - **«Meine Geräte»** für jedes Konto: Liste und Abmelden (`listMyDevices`, `signOutMyDevice`), neue Seite
    «Meine Geräte» in den Einstellungen der Web-App. Abmelden räumt Sitzungen, Downloads, Push-Abos und
    Regeln für Auto-Downloads dieses Kontos auf dem Gerät weg; Push-Abos fallen jetzt auch bei `logout`
    einer App, bei «Gerät vergessen» und bei einer Passwortänderung.
  - **Kopplung eines Fernsehers:** Gutschein ausstellen (nur App-Sitzung mit Hauptprofil, 2 Minuten, an den
    Schlüssel des Fernsehers und an die ausstellende Sitzung gebunden) und einlösen (Gerätetoken
    HPKE-versiegelt für den Fernseher, vom Server unterschrieben). Meldung **«Neues Gerät verbunden»**
    als Sicherheitsmeldung über E-Mail, Telegram und Push, unabhängig von den Schaltern der Kanäle.
  - **«Server weist sich aus»** (F-38): Ed25519-Schlüssel aus dem Geheimnis des Servers,
    `getHealth.serverKey`, Operation `proveServer`. Schützt vor einem fremden Gerät unter derselben
    Heimnetz-Adresse, nicht vor Mitlesen; dagegen hilft nur HTTPS.
  - **Push an die Handy-App** über die Push-Weiterleitung (`SLOUCHCAT_PUSH_RELAY`): kleinere Satzgrösse,
    nur 410 löscht ein Abo, Wiederholung je Abo, eine App-Sitzung verwaltet ihr eigenes Abo.
  - **Verträglichkeit:** `getHealth.contractVersion`; die Apps nennen sich im Kopf `X-Slouchcat-Client`,
    eine zu alte App bekommt 426 `app_too_old` (heute wird keine abgewiesen).
  - PIN-Empfehlung auf «Profile verwalten» (E-9, F-19); Sitzungsart in der Geräteliste der Verwaltung;
    `task devicecheck` spielt ein Handy und einen Fernseher gegen einen Server, wahlweise über eine
    laufende Vermittlung.
  - **Geprüft:** Go-Suite unter `-race`, Vertragstests, vier getrennte Reviews (Code und Sicherheit je für
    Teil 1 und Teil 2/3) mit zwei Korrekturrunden, Verifier, e2e der neuen Seite in beiden Browsern.
    **Nur gegen Prüfprogramme und Nachbauten geprüft:** Noch keine echte App und kein echter Fernseher
    hat sich angemeldet oder gekoppelt, und Push lief nie über Googles Dienst.
  - **Bekannte Grenzen** (ADR 0040): Ein Token ohne Ablauf über unverschlüsseltes HTTP gilt, bis das Gerät
    abgemeldet oder das Passwort geändert wird; hinter einem Reverse-Proxy ohne eingetragene vertraute
    Proxys teilen sich alle Clients die Grenzen je Adresse; Push-Abos ohne Gerätekennung räumt niemand auf.
- **Konzept 26, Stufe 0 «Messung» (PR #196):** Bericht `docs/perf/K26-android-tv.md`. **Gemessen im
  Emulator (Google TV, API 34), nicht auf den drei Fernsehern;** die Liste zum Nachmessen steht am Ende des
  Berichts. Entscheide: HLS trägt AAC, AC-3 und E-AC-3 (kopiert und neu kodiert), DTS, FLAC und Opus nur
  kopiert, TrueHD nie; Ziel beim Neu-Kodieren AC-3, sonst AAC 5.1; PGS und ASS zeichnet der Player selbst;
  Compose for TV trägt; Tests mit dem Steuerkreuz laufen als JVM-Tests; `minSdk` 28.
- **Konzept 26, Stufe 1 «Server: Ton und Fähigkeiten» (Release 1.43.0, Vertrag 1.43.0, ADR 0041):**
  - Drei neue Felder im Fähigkeitsprofil (`PlaybackCapabilities`): `maxAudioChannels` (2, 6, 8),
    `selectsTracks` (der Player wählt Spuren in der Originaldatei selbst) und `subtitles` (Formate, die der
    Player selbst zeichnet). Fehlt ein Feld, entscheidet der Server wie bisher.
  - Mit den Feldern: Eine andere Tonspur erzwingt bei Direktwiedergabe keinen Remux mehr; gemeldete
    Untertitelformate werden bei Direktwiedergabe nicht eingebrannt; beim Transcode wird gemeldetes AC-3
    und E-AC-3 kopiert; neu kodierter Ton ist bei 6 oder 8 gemeldeten Kanälen Mehrkanal (AC-3 640 kbit/s,
    sonst AAC 5.1 mit 384 und 7.1 mit 512 kbit/s), nie mehr Kanäle als die Quelle.
  - **Behobener Fehler für alle Clients:** Ein Remux mit kopiertem AC-3 oder E-AC-3 brach in fMP4 ab (traf
    Safari und Edge bei Dateien mit Dolby-Ton). Die Codec-Angabe in der HLS-Liste stimmt jetzt je Format.
  - **Für Browser sonst unverändert:** 75 feste Vergleichszeilen gegen den Stand vor der Stufe
    (`TestBrowsersAsBefore`). Bewusste Änderungen: MP3, TrueHD, PCM und unbekannte Tonformate werden in HLS
    neu kodiert statt mit falscher Angabe kopiert; unter einer Bandbreitengrenze gilt eine Untergrenze von
    40 kbit/s für das Video.
  - **Geprüft:** Entscheid-Tests, Pipeline-Tests mit echtem ffmpeg, getrenntes Code-Review mit
    Korrekturrunde (3 Major), e2e der Wiedergabe, `apicheck` mit einem Fernseher-Profil. **Nicht geprüft:**
    Wiedergabe und Durchreichen auf echten Geräten und Tonanlagen (kein Decoder für Dolby im Emulator).
  - **Offen (ADR 0041):** Beginnt eine Dolby-Tonspur erst nach dem ersten Segment, scheitert der Start
    eines Remux mit Tonkopie.
- **Konzept 27, Stufe 10 «Öffentlich», Vorbereitung** (was sich ohne Google und ohne Marco bauen liess):
  - `docs/store/`: Store-Eintrag in Deutsch und Englisch (Handy-App und Zusatz für die TV-Geräteart), Liste
    der Grafiken mit Massen, Datenschutzerklärung als **Entwurf** (Deutsch, Englisch, statische HTML-Seite;
    ersetzt keine Rechtsberatung), Angaben zur Datensicherheit Frage für Frage, Erklärung der
    Vordergrunddienste samt Drehbuch für die Videos, Alterseinstufung, Text für den Prüferzugang und
    `VEROEFFENTLICHEN.md` (neun Schritte von der Play Console bis zur TV-Spur, mit den Befehlen zum Signieren).
  - `deploy/demo/`: Vorführserver für Googles Prüfer. Lädt vier frei lizenzierte Filme der Blender
    Foundation mit Prüfsumme (keine Mediendatei im Repo), legt Konto, Bibliothek und Prüfkonto über die API
    an, HTTPS als Profil. Lokal erprobt.
  - **Verträglichkeitsregel** (`docs/dev/VERTRAEGLICHKEIT.md`, Absatz in `CLAUDE.md`): Operationen mit
    `x-clients` brechen nicht mehr von einem Release aufs nächste (Übergangszeit mindestens 90 Tage und
    30 Tage nach einer App-Version im Store, die das Neue kann). Der Test `TestXClientsCompatibility`
    vergleicht den Vertrag mit dem eingefrorenen Stand von 1.42.0 (`task server:freeze:x-clients`).
    Verbindlich mit der öffentlichen Stufe; bis dahin Übung.
  - **Offen, nur Marco:** Platzhalter in den Unterlagen füllen (Entwickler, Adressen, Kontakt), Upload-Schlüssel
    erzeugen, App in der Play Console anlegen und hochladen, geschlossener Test mit 12 Testern über 14 Tage,
    Antrag auf Produktion, Vorführserver aufsetzen, Datenschutzerklärung prüfen und veröffentlichen.
    Bildschirmfotos, Symbol und Banner entstehen mit den fertigen Apps. (Stand 23. November 2026: Das
    Banner der TV-App steht im Manifest; Starter-Symbol und die SVG-Quellen der Store-Grafiken kommen mit
    dem Punkt «Ausgabe», PR #209; die Bildschirmfotos entstehen mit `scripts/store-screenshots.sh`, PR #211.)
- **Konzept 27, Stufe 3 «Gerüst», Teil 1:** das Android-Projekt `android/` (Gradle mit Wrapper,
  Versionskatalog, `build-logic`, `tools`), JDK 21, `compileSdk` 37.2.
  - Module `:app-mobile`, `:core:api`, `:core:session`, `:core:design`, `:core:strings`, `:lint`.
  - **Erzeugt beim Bau, nie eingecheckt:** der Kotlin-Client (Vorlauf `TrimOpenApi` schneidet den Vertrag
    nach `x-clients` zu, dann openapi-generator), die Texte (`strings.xml` je Sprache aus
    `web/src/locales` nach `android/strings-namespaces.txt`; App-Texte im Namensraum `app`), Farben und
    Masse (drittes Ausgabeformat von `packages/design-tokens`).
  - **Wächter:** drei eigene Lint-Regeln (fester Text, feste Farbe, direkter Log-Aufruf), in allen Modulen.
  - Gemeinsamer Netz-Client (Köpfe, HTTP nach E-18, Bearer und Gerätekennung nur an den eigenen Server),
    Logger mit Redaktion, Ergebnis-Muster `ApiResult` für alle Seiten.
  - Thema und Bausteine nach dem Mockup; erste Seite **«Serveradresse»** mit Warnung bei unverschlüsselter
    Verbindung ausserhalb des Heimnetzes, in zwei Breiten.
  - `task android:check`, `android:test` (162 JVM-Tests mit Robolectric), `android:contract` (Client gegen
    einen echten Server), `android:apk`; CI-Job `android` im Gate; `scripts/install-android-tools.sh`;
    ADR 0039; `CLAUDE.md` Regeln 8, 9 und Werkzeuge.
  - **Geprüft:** Tests, getrenntes Code-Review mit Korrekturrunde (5 Major, 34 Minor), Seite im Emulator
    an Handy und Tablet gegen das Mockup angesehen. Anmeldung, Profilwahl und «Meine Geräte» kamen mit
    Teil 2. Die Texte des Namensraums `app` gab es zuerst nur in Deutsch und Englisch; die Übersetzungen
    stehen im Punkt «Übersetzungen der Apps».
- **Konzept 27, Stufe 3 «Gerüst», Teil 2:** Anmelden (`appLogin`), Zugang im Android-Keystore,
  Profilwahl mit PIN, Hülle der App als Register von Seiten (untere Leiste am Handy, Seitenspalte am
  Tablet), «Mehr», «Meine Geräte», Konto (Passwort, E-Mail), Abmelden.
  - **Serverschlüssel im Heimnetz:** Die App merkt sich beim Einrichten den Schlüssel des Servers und
    verlangt vor jeder Anfrage mit Zugang den Nachweis (`proveServer`); ein fremder Schlüssel unter
    derselben Adresse bekommt weder Passwort noch Zugang. Gilt auch für Bilder und Medien.
  - CI-Job `android-contract` im Gate: Vertragstest des Kotlin-Clients gegen einen echten Server. Der
    Ablauf im Emulator (`task android:e2e`) läuft lokal vor jedem PR an den Apps; der CI-Job
    `android-emulator` steht **nicht** im Gate, weil der Emulator auf den Runnern von GitHub in drei
    Läufen mit einem Speicherzugriffsfehler abstürzte (dieselbe Fassung läuft lokal). Messung und
    Entscheid in `docs/perf/K27-android-ci.md`. Seit K27 Stufe 7 (`-gpu swangle_indirect`) stürzt er dort
    nicht mehr ab; 13 von 16 Fällen sind grün, der Job bleibt ausserhalb des Gates.
  - **Geprüft:** Code-Review und Sicherheits-Review mit Korrekturrunde (2 High behoben: Nachanmeldung
    und erneutes Einrichten übernahmen einen fremden Schlüssel), Ablauf im Emulator an Handy und Tablet.
- **Konzept 27, Stufe 4 «Stöbern»:** Start (Bühne, Reihen), Medienauswahl, Bibliothek (Raster und Liste,
  Filter Genre, Jahr, Altersfreigabe, Sortierung), Listen, Detailseiten für Film, Serie, Staffel und
  Folge, Person, Suche, Merkliste, Gesehen, Sammlungen, Profile verwalten (PIN, Offline-PIN).
  - Neues Modul **`:core:media`**: Modelle, Bild-Adressen und alle Repositories der Seiten, ohne
    Oberfläche; die TV-App benutzt dasselbe Modul.
  - **Geprüft:** Oberflächentest je Seite (zwei Breiten, 200 % Schrift), Test über das echte Register,
    Ablauf im Emulator an Handy und Tablet, Schaubilder aller Seiten mit eingespielten Daten gegen das
    Mockup angesehen, getrenntes Code-Review mit Korrekturrunde (2 Major, 10 Minor).
  - **Abweichungen vom Mockup:** keine Genres auf der Bühne (die Web-App zeigt dort auch keine; überholt:
    seit `:core:browse` holt die Bühne Genres und Inhaltsangabe über `getItem`, A-10);
    «Mehr davon» fehlt (der Vertrag liefert keine Liste); Genre- und Bibliothekskacheln ohne Bild.
- **Konzept 27, Stufe 5 «Videoplayer»:** gemeinsames Modul `:core:player` (Media3, Fähigkeitsprofil des
  Geräts nach ADR 0041, Sitzung, Fortschritt, Spur- und Qualitätswechsel, nächste Folge, MediaSession),
  Player der Handy-App (Bedienebene, Kapitel, Vorschaubilder, Folgenliste, Countdown) und die
  Einstellungen der Wiedergabe.
  - **Gemessen im Emulator** (`docs/perf/K27-android-handy.md`, Abschnitt «Stufe 5»): erstes Bild
    direkt rund 0,3 bis 0,9 s, über HLS rund 0,6 bis 0,7 s. Auf echten Geräten nicht gemessen.
  - **Geprüft:** Tests des Controllers gegen eine Attrappe, die sich wie Media3 verhält, Ablauf im
    Emulator mit echter Wiedergabe, Code-Review und Sicherheits-Review mit Korrekturrunde (2 Blocker
    behoben: Im Hintergrund lief der Countdown weiter und ein laufender Start überlebte den Wechsel).
  - **Offen:** Wiedergabe, HDR und Ton auf echten Geräten.
- **Konzept 26, Stufe 2, Teil a (TV-App, Gerüst):** Modul `:app-tv` (Compose for TV, eigene Masse
  `tokens-tv`), Einrichten per Scan über die Vermittlung (`:core:pairing`: HPKE, Abholgeheimnis,
  Signaturprüfung) und von Hand, Profilwahl mit PIN-Feld für die Fernbedienung, Hülle mit Leiste,
  Einstellungen.
  - `task android:e2e:tv`: Ablauf im TV-Emulator samt Scan gegen die lokale Vermittlung, das
    Prüfprogramm `apicheck -pair-phone` spielt das Handy. Läuft lokal, nicht in der CI (Laufzeit).
  - **Geprüft:** Tests mit dem Steuerkreuz als JVM-Tests, Test über das echte Register, getrenntes
    Code-Review mit Korrekturrunde (3 Major, darunter: Die Kopplung lief nach Verlassen der Seite weiter).
  - **Offen:** alles auf einem echten Fernseher. Die Seiten der TV-App (Stufe 2 Teil b) und die
    Handy-Seite des Scans (K27 Stufe 9) sind inzwischen gebaut; der Scan lief nur mit der TV-App im
    Emulator und der Handy-Logik als Programm auf dem Rechner (`task android:e2e:pair`).
- **Ausgabe der Apps (Konzept 27 Stufe 10 und Konzept 26 Stufe 6, was ohne Google und ohne Marco geht):**
  - **Starter-Symbol** der Handy-App (adaptiv, mit einfarbiger Ebene), Versionsdateien beider Apps
    (`app-mobile/version.properties`, `app-tv/version.properties`, beide `1.0.0`; `versionCode` der Handy-App
    unter 1 000 000, der TV-App ab 1 000 001, weil beide ein Store-Eintrag sind).
  - **Die TV-App verlangt `android.software.leanback`** (`required="true"`): Ihr Bundle erreicht nur
    Fernseher. Vorher hätte es auch auf Handys gepasst und mit dem höheren Code die Handy-App verdrängt.
  - **Signieren:** Release-Bauten signiert Gradle nur, wenn vier Werte gesetzt sind (`slouchcat.signing.*`
    oder `SLOUCHCAT_SIGNING_*`); kein Schlüssel im Repo. `task android:bundle`, `task android:dist`
    (APK für `adb install`, Release-APK, AAB und `SHA256SUMS` nach `android/dist/`), `task android:sign`
    (fertige Dateien von Hand signieren).
  - **Release-Weg:** `.github/workflows/release-android.yml` für die Tags `app-v*` und `tv-v*`, in drei
    Jobs (bauen ohne Secrets, signieren im Environment `android-release` ohne Gradle und ohne npm,
    veröffentlichen). Das GitHub-Release wird nie «latest», damit der Updater des Servers es nicht sieht
    (Nachtrag zu ADR 0039).
  - **Store-Grafiken** als SVG-Quellen in `docs/store/grafiken/` und `scripts/store-graphics.sh`; die
    Bilder selbst liegen nicht im Repo.
  - **Anleitung für den Auftraggeber:** `docs/dev/ANDROID-INBETRIEBNAHME.md` (Apps auf Handy und Fernseher
    bringen, die zwei Dienste, Push mit Firebase, signieren, taggen, was nur im Emulator geprüft ist, Liste
    «Das muss Marco tun»).
  - **Geprüft:** Code-Review und Sicherheits-Review mit Korrekturrunde, Verifier; Signieren mit einem
    Wegwerf-Schlüssel über Gradle und von Hand; `aapt2`-Prüfung der fertigen Dateien; actionlint.
  - **Nicht geprüft:** alles bei GitHub (Environment, Ruleset, erster Lauf des Workflows), Play Console,
    Firebase, echte Geräte. **Offen:** Prüfsummen für Gradle-Abhängigkeiten (`verification-metadata.xml`),
    Bildschirmfotos für den Store.
- **Konzept 27, Stufe 6 «Downloads» (ADR 0043):** neues Modul `:core:offline` (Room; Datenbank und Dateien
  ausserhalb jeder Sicherung), Download-Dialog auf den Detailseiten, Seite «Downloads» (Ziel der unteren
  Leiste), Abruf im Hintergrund (ab Android 14 als Übertragungsauftrag des Systems, davor als
  Vordergrunddienst; Auto-Downloads und Abgleich über WorkManager), Offline-Zustand mit der
  Offline-Bibliothek des Profils, Offline-Player über eine lokale HLS-Liste, Offline-PIN auf dem Gerät,
  Abgleich von Fortschritt und Schauzeit, Widerruf, Auto-Downloads, Schritt «Downloads löschen» beim
  Abmelden.
  - **Regel 12 offline:** Die App schlägt nur nach, was der Server freigegeben hat (`allowedProfileIds`).
  - **Geprüft:** Tests für Abruf (Fortsetzen, Abbruch, voller Speicher, kalter Start), Abgleich, Widerruf
    und PIN-Bremse; Vertragstest; Ablauf im Emulator an Handy und Tablet; Code-Review und
    Sicherheits-Review mit Korrekturrunde (2 Blocker behoben: Ein gestoppter Abruf lief verwaist weiter
    und konnte die Datei zerstören; nach einem Neustart setzte kein Download fort. 1 Medium behoben: Die
    PIN-Bremse liess sich mit Neustart und Datum umgehen).
  - **Gemessen im Emulator** (`docs/perf/K27-android-handy.md`, «Stufe 6»): erstes Bild offline rund
    0,6 s. Auf echten Geräten nicht gemessen; die Gerätecheckliste (Flugmodus, 20 GB über Nacht) steht dort.
  - **Nicht gebaut, weil der Vertrag es nicht liefert:** Budget des Servers in der Speicheranzeige,
    Regeln je Serie oder Podcast, Vorgabe «Qualität für neue Downloads», Lizenzfristen.
  - **Bekannte Grenzen (Papier 9.4, 9.5):** Die Dateien liegen unverschlüsselt im Speicher der App; ein
    Gerät ohne Kontakt zum Server behält seine Downloads ohne Frist.
- **Konzept 27, Stufe 7 «Ton»:** Bibliotheken Hörbücher und Podcasts, Detailseiten Hörbuch, Reihe,
  Podcast (Folgen in Seiten, Haken «gehört») und Folge, Webradio (Sender, Länder, Suche, «Meine Sender»,
  «Jetzt läuft»), Tonplayer (Kapitel auf einer Zeitachse, −15/+30 s, Tempo 0,5 bis 3 je Titel,
  Schlaftimer, Folgen und Kapitel als Blätter), kleiner Player über der Navigation auf allen Seiten,
  Wiedergabe im Hintergrund als Mediendienst (`AudioService`, Sperrbildschirm, Kopfhörertasten,
  Bluetooth), Ton-Downloads über `:core:offline`. Ein Video beendet den Ton; Abmelden, Profilwechsel und
  ein anderes Profil im Offline-Betrieb ebenso.
  - **Gemeinsam für die TV-App:** `AudioPlayback`, `RadioController`, `AudioRules`, `SleepTimer` in
    `:core:player`; `AudioRepository`, `RadioRepository` in `:core:media`; ViewModels in `:core:browse`.
  - **Unschärfe ohne `RenderEffect`:** Der weiche Hintergrund der Detailseiten wird auf der CPU gerechnet
    (`CpuBlur`); der Emulator ohne Grafikkarte stürzte mit `RenderEffect` ab.
  - **Geprüft:** Tests je Seite, Tests des Dienstes und der Wege (Video beendet Ton, Betrachterwechsel
    beendet Ton), Vertragstest (16), ganzer Ablauf im Emulator auf Handy und Tablet (`task android:e2e`
    ohne `CLASS` fährt jetzt alle Klassen samt Webradio gegen Teststationen), Schaubilder gegen das Mockup
    angesehen, Code-Review und Sicherheits-Review mit Korrekturrunde, Verifier.
  - **Nicht gebaut, weil der Vertrag es nicht hergibt:** Webradio «Zuletzt gespielt».
  - **Offen (nur auf dem Gerät prüfbar):** eine Stunde Hörbuch im Hintergrund, Akku, Bluetooth, Anruf,
    Prozess-Tod, Titelwechsel im Webradio ohne Aussetzer; die Gerätecheckliste (15 Punkte) steht in
    `docs/perf/K27-android-handy.md`, «Stufe 7». Offline startet der Ton mit dem Tempo aus dem Stand des
    Downloads (`LocalPosition` führt kein Tempo).
- **Konzept 27, Stufe 8 «Wünsche und Meldungen»:** Bereich «Wünsche» über Seerr (Ziel der unteren Leiste;
  «Entdecken», «Meine Wünsche», Seite eines Titels ausserhalb der Bibliothek, Anfordern mit Staffelwahl,
  Zurückziehen; in der Suche «Noch nicht in der Bibliothek?»), Benachrichtigungen mit Glocke und Abzeichen
  auf «Start», Ankündigungen, Einstellungen › Benachrichtigungen (Kanäle E-Mail, Telegram, Push; ändern
  darf nur das Hauptprofil), Push.
  - **Push in der Bauart `play`:** Firebase wird ohne `google-services.json` aus vier Werten beim Bau
    eingerichtet (`slouchcat.firebase.*`; fehlen sie, baut die App ohne Push und sagt es). Das Gerät
    registriert sich bei der Push-Weiterleitung, trägt sein Abo mit eigenem Schlüsselpaar beim Server ein
    und **entschlüsselt die Meldung selbst** (Web-Push nach RFC 8291); Google und die Weiterleitung sehen
    nur Verschlüsseltes. Ein Tipp auf die Mitteilung öffnet nur Seiten der App. Bauart `foss`: ohne
    Google, Meldungen stehen in der Liste der App.
  - Regel 11: nur anlegen, Zustand zeigen, zurückziehen; nichts der Verwaltung.
  - Neu `scripts/android-helpers.sh`: startet für die Abläufe und den Vertragstest alle Helfer
    (Vermittlung, Push-Weiterleitung, Attrappe für Googles Dienst, Seerr- und TMDB-Attrappen) und hält
    eine maschinenweite Sperre für den Emulator.
  - **Geprüft:** Entschlüsselung gegen die gemeinsamen Vektoren; Push Ende zu Ende lokal (Server →
    Weiterleitung → Attrappe für Googles Dienst → Entschlüsselung); Vertragstest; Ablauf im Emulator an
    Handy und Tablet; Code-Review und Sicherheits-Review mit Korrekturrunde (1 Blocker am Ablauf-Skript,
    4 Major; 1 Medium: Das Ziel einer Mitteilung liess sich von aussen setzen).
  - **Nicht geprüft, weil es ein Firebase-Projekt und ein Gerät braucht:** echte Zustellung über Google,
    Meldung bei geschlossener App und im Stromsparmodus. Die Schritte stehen in
    `docs/perf/K27-android-handy.md`, «Stufe 8».
  - **Grenzen:** Eine alte Meldung lässt sich nach 64 neueren oder nach einer Neuinstallation erneut
    einspielen (die Nutzlast des Servers trägt weder Zeit noch Kennung). Die Adresse der Weiterleitung
    ist nur beim Bau änderbar (F-21). Das Ziel «Wünsche» steht immer in der Leiste, auch wenn der Server
    keine Wünsche anbietet (die Web-App blendet es dann aus).
- **Konzept 27, Stufe 9 «Fernseher verbinden»:** Eintrag unter «Mehr › Geräte». Das Handy liest den
  QR-Code des Fernsehers (Bauart `play`: Code-Scanner von Google ohne Kamera-Berechtigung der App; Bauart
  `foss`: eigener Scanner mit CameraX und ZXing), zeigt Konto, Server und Profil zur Bestätigung, holt
  einen Kopplungsgutschein, versiegelt das Paket für den Schlüssel des Fernsehers (`:core:pairing`) und
  legt es bei der Vermittlung ab. Danach wartet die Seite, bis der Fernseher unter «Meine Geräte»
  erscheint, und bietet «Nicht mein Fernseher – abmelden».
  - Die App ruft immer die eingestellte Vermittlung auf, nie eine Adresse aus dem Code; ändern darf sie
    nur das Hauptprofil. Die Kopplung läuft nur, solange die Seite sichtbar ist.
  - **Geprüft:** Versiegeln gegen die gemeinsamen Vektoren und gegen die TV-Seite; `task android:pair:host`
    (Kotlin versiegelt, Go öffnet und löst ein); `task android:e2e:pair` (echte TV-App im Emulator, die
    Handy-Logik als Programm auf dem Host); Ablauf im Emulator an Handy und Tablet; Code-Review und
    Sicherheits-Review mit Korrekturrunde (2 Major: Kamera lief nach schnellem Schliessen weiter; Scanner
    von Google beim ersten Mal noch nicht geladen).
  - **Nicht geprüft, weil es echte Geräte braucht:** Scan mit echter Kamera in beiden Bauarten, beide
    echten Apps gegeneinander über die echte Vermittlung, die Meldung «Neues Gerät verbunden». Die
    Checkliste steht in `docs/perf/K27-android-handy.md`, «Stufe 9».
  - **Bewusst nicht gebaut:** ein Prüfwert zum Abgleich auf beiden Bildschirmen (K26 4.6 sieht keinen vor)
    und eine PIN-Abfrage vor dem Koppeln im Hauptprofil (wäre eine Vertragsänderung). Koppeln zwei
    Fernseher zugleich im selben Konto, nennt die Seite keinen Namen, sondern verweist auf «Meine Geräte»
    (der Vertrag erlaubt keine sichere Zuordnung).
- **Gemeinsame Module der zwei Apps (Nachtrag ADR 0039):** `:core:browse` hält die ViewModels der
  Stöber-Seiten ohne Oberfläche (Start, Bibliothek, Listen, Detail, Person, Suche, Merkliste, Gesehen,
  Sammlungen, Profile verwalten) samt ihren Tests; Handy- und TV-App benutzen dieselben. Dazu
  `:core:browse-testing` und `:core:player-testing` (Attrappen für Tests). Die Bühne der Startseite holt
  Genres und Inhaltsangabe des gezeigten Titels über `getItem` (der Vertrag liefert sie in `getHome`
  nicht).
- **Konzept 26, Stufe 2, Teil b (TV-App, Seiten):** Start (Bühne, Reihen), Bibliothek Filme und Serien
  (Raster, Filter und Sortierung als Seitenmenüs), Detailseiten, Person, Suche (eigene Tastatur wie im
  Mockup, dazu Spracheingabe und die Tastatur des Geräts), Merkliste, Gesehen, Sammlungen, Profile
  verwalten.
  - **Leiste:** Start, Suche, höchstens fünf Bibliotheken, «Alle Bibliotheken …», Einstellungen. Merkliste,
    Gesehen und Sammlungen stehen als «Meine Listen» im Menü «Bibliotheken» von rechts und, soweit es
    Reihen dafür gibt, hinter «Alle» auf «Start».
  - **Geprüft:** je Seite ein Test mit dem Steuerkreuz (Fokus nie verloren, Zurück), Test über das echte
    Register, Ablauf im TV-Emulator, Schaubilder gegen das Mockup angesehen, Code-Review mit
    Korrekturrunde (4 Major). Anhang B eingehalten: Die TV-App ruft nur Operationen auf, die `tv` tragen.
  - **Abweichungen vom Mockup:** «Empfehlen» geht an alle Profile (der Server kann nur das); «Mehr davon»
    und «Zuletzt gesucht» fehlen.
- **Konzept 26, Stufe 3 «Videoplayer»:** Player der TV-App auf `:core:player` (Bedienebene für die
  Fernbedienung, Spulen in wachsenden Schritten, Medientasten, Menüs Ton, Untertitel, Qualität, Folgen,
  Info, Vorspann überspringen, nächste Folge), Fähigkeitsprofil des Fernsehers nach ADR 0041 (Tonformate
  und Kanalzahl aus dem aktuellen Tonausgang; wechselt er, entscheidet der Server neu), Untertitel als
  Text, ASS und PGS im Player, Einstellungen › Wiedergabe mit dem Schalter «Ton» (Automatisch, Immer
  Stereo, Formate von Hand). Die App schaltet keinen Anzeigemodus um (F-8).
  - **Geprüft:** Tests des Fähigkeitsprofils mit nachgestellten Geräten, Tests des Controllers gegen eine
    Attrappe, die sich wie Media3 verhält, Ablauf im TV-Emulator mit echter Wiedergabe, Code-Review mit
    Korrekturrunde (4 Major, zwei davon im gemeinsamen Player: Positionsverlust bei zwei Neustarts
    hintereinander, ungewolltes Losspielen nach einer Pause).
  - **Kapitelmarken** auf der Zeitleiste des TV-Players (Papier 5.1) sind mit Stufe 5 nachgezogen:
    ausgedünnte Marken, der Kapitelname steht beim Spulen und in der Ansage der Leiste.
  - **Nicht geprüft, weil der Emulator es nicht kann:** Dolby Digital und Dolby Digital Plus (dekodieren
    und durchreichen), Mehrkanal-PCM, HDR10, HLG, Dolby Vision, der Wechsel des Tonausgangs an echter
    Hardware. Die Abnahmeliste je Gerät und Tonanlage (28 Schritte) steht in `docs/perf/K26-android-tv.md`,
    «Stufe 3».
- **Konzept 26, Stufe 4 «Ton» (TV-App):** Bibliotheken Hörbücher und Podcasts, Seiten Hörbuch, Reihe, Podcast
  und Folge, Webradio (Kacheln mit Stern für «Meine Sender», Ländermenü, Suche mit der Tastatur der TV-App),
  Tonplayer als Vollbild (Kapitel auf einer Zeitachse, −15/+30 s, Kapitel und Folge vor und zurück, Menüs
  Tempo (0,75× bis 2×), Kapitel, Folgen; nach 12 s eine ruhige Seite, der Bildschirm wird nicht wachgehalten), «Läuft
  gerade» als Eintrag der Leiste und als Plakette oben rechts auf allen Seiten. Die Logik kommt aus
  `:core:player`, `:core:media` und `:core:browse` (dieselbe wie in der Handy-App).
  - **Ton nur, solange die App vorn ist (Papier 5.6):** Er endet bei Home, Standby, HDMI weg, Verlassen
    der App, Profilwechsel und Abmelden; ein Video beendet die Sitzung des Hörtitels. Beim Bildschirmschoner
    läuft er weiter. Kein Hintergrunddienst auf dem Fernseher.
  - **Geprüft:** je Seite ein Test mit dem Steuerkreuz, Tests für Home, Schoner, HDMI, Verlassen und Video
    (`AudioForegroundTest`, `AudioFlowTest`), Test über das echte Register, Ablauf im TV-Emulator mit
    Teststationen (`task android:e2e:tv`, 12 Tests), Schaubilder gegen das Mockup angesehen, Code-Review mit
    Korrekturrunde (1 Blocker, 2 Major), Verifier.
  - **Abweichungen:** Sprünge −15/+30 s wie in der Web-App und der Handy-App (das TV-Mockup zeigt 30/30,
    das Papier nennt keinen Wert).
  - **Bekannte Grenzen:** Stirbt der Prozess gleich nach dem Verlassen, fehlt die letzte Meldung des Standes
    an den Server. Wirkung von Bildschirmschoner, CEC und HDMI-Signalen an echten Geräten ist nicht geprüft
    (Abnahmeliste in `docs/perf/K26-android-tv.md`, «Stufe 4»).
- **Konzept 26, Stufe 5 «Wünsche» (TV-App):** Bereich «Wünsche» in der Leiste mit «Entdecken», «Suchen»
  (eigene Tastatur und Spracheingabe) und «Meine Wünsche» (Filter, Zahl der offenen Wünsche), Titelseite
  ausserhalb der Bibliothek mit Anfordern (Serien mit Staffeln), Zurückziehen und «Nicht mehr
  mitwünschen», Limit; die Hauptsuche zeigt «Noch nicht in der Bibliothek?». Dazu Benachrichtigungen
  (Eingang und Ankündigungen, Abzeichen an der Leiste) und Einstellungen › Benachrichtigungen. Die Logik
  kommt aus `:core:browse` und `:core:media` (dieselbe wie in der Handy-App); die Wörter der Wünsche
  liegen gemeinsam in `WishWords`.
  - **Nicht auf dem Fernseher:** Kanäle und Push (`x-clients: [app]`, F-18), nichts aus der Verwaltung von
    Seerr (Regel 11).
  - **Geprüft:** je Seite ein Test mit dem Steuerkreuz (Fokus nie verloren, auch wenn die fokussierte Zeile
    verschwindet), Test über das echte Register, Ablauf im TV-Emulator gegen die Seerr-Attrappe
    (`task android:e2e:tv`, 8 Tests), Schaubilder gegen das Mockup angesehen, Code-Review mit
    Korrekturrunde (2 Major), Verifier.
  - **Abweichungen:** «Filme» und «Serien» sind Reihen in «Entdecken», die am Ende nachladen, keine
    eigenen Seiten, und Genres fehlen (Papier Abschnitt 6 nennt sie; das TV-Mockup zeigt Reihen). «Suchen»
    ist ein dritter Reiter statt eines Blatts. Seite, Zeile der Einstellungen und Leiste zählen Einträge
    plus Ankündigungen (das Mockup zählt auf der Seite nur die Einträge).
- **Konzept 26 und 27, Übersetzungen der Apps:** Die 782 Texte der Apps (`app.*`, `tv.*` in
  `web/src/locales/*.json`) sind am 23. November 2026 in allen 20 Sprachen übersetzt und zweitgelesen
  (266 Korrekturen); `task i18n:check` ist strikt grün. Die neuen Begriffe stehen im Glossar,
  Abschnitt 9 «Android-Apps».
  - **Offen (Altbestand):** Die Glossarzeile «In Beschaffung» in Italienisch («In elaborazione», Abschnitt 8;
    ebenso Französisch «En cours de traitement»)
    und der Webtext `wishes.state.processing` widersprechen der Regel des Glossars («wird geholt», nie «wird
    verarbeitet»); die App-Texte (`app.wishes.steps.loading` «In download») halten die Regel.
  - **Offen:** Abnahme mit echtem Seerr auf einem Fernseher.

## Patch 1.41.3: Verwaltung, Seitenleiste als aufklappbarer Baum «Explorer» (19. November 2026, veröffentlicht: PR #189 `879d1a7f`, Tag `v1.41.3`, Lauf 44548350057)

Marcos Auftrag vom 19. November 2026 mit dem klickbaren Mockup `Slouchcat_Variante_1_Explorer.html` (Variante 01):
die linke Seitenleiste der Verwaltung durch die Explorer-Navigation ersetzen, **ausschliesslich** die Seitenleiste.
Entscheid: Nachtrag zu Frage 31 im Entscheidungsprotokoll, Nachtrag in ADR 0035.

- **Neu (ab 768 px):** «Zurück zur App», «Übersicht» und die fünf Bereiche als Knöpfe, die ihre Seiten eingerückt
  darunter auf- und zuklappen (`web/src/ui/AdminSideNav.tsx`, `AdminSideNav.module.css`). Ein Klick, Enter oder
  die Leertaste auf einem Bereich klappt nur auf oder zu. Die Seiten kommen aus derselben Quelle wie die
  Bereichsreiter und das Blatt (`sectionsOf` in `web/src/features/admin/sections.ts`, unverändert).
- **Zustand** (`AdminShellNav` in `web/src/features/admin/AdminShellNav.tsx`, im Speicher): Beim Aufruf einer Seite
  ist ihr Bereich offen, die anderen sind zu; auf «Übersicht» sind alle zu. Wechselt die Seite (Verweis,
  Bereichsreiter, Brotkrumen, Palette, Zurück und Vorwärts des Browsers), öffnet sich ihr Bereich; alles andere
  bleibt. Ein Bereich lässt sich schliessen, während seine Seite offen ist. Ein Neuladen beginnt wieder mit dem
  Bereich der Seite.
- **Markierung:** offene Seite `aria-current="page"` mit Tönung und Strich wie bisher; ihr Bereich
  `aria-current="true"` in der Profilfarbe, offen wie zu. Der Pfeil eines Bereichs dreht beim Öffnen um 90°.
- **Zahlen:** Zahlen, Hinweise und «Update» der Seiten stehen an ihren Einträgen im Baum und weiter an den
  Bereichsreitern; der Bereich zeigt wie bisher nur, was einen Blick braucht.
- **Tastatur:** ein Tab-Halt über die sichtbaren Einträge, ↑ ↓ laufen um, Pos1 und Ende, Enter folgt, Enter und
  Leertaste klappen. Die rollende Spalte selbst ist kein Tab-Halt (`tabIndex -1`; Firefox machte sie sonst zu einem
  zweiten, gefunden von `admin-folder-browser.spec.ts` und `admin-library-draft.spec.ts`).
- **Unverändert:** Seiteninhalte, Seitenköpfe, Bereichsreiter, Brotkrumen, Suchpalette, alle Adressen, das Blatt
  auf dem Handy, Kopfzeile, Tokens, Texte, Server. Keine Migration, Vertrag bleibt 1.41.0. Marco hat am
  19. November 2026 «Mergen + Patch 1.41.3» gewählt; der Versionscommit liegt auf demselben Zweig.
- **Veröffentlicht:** PR #189 gemergt (`879d1a7f`, 9 Commits, Versionscommit `ad882e86` im selben PR), Tag `v1.41.3`
  auf dem Merge-Commit, Release-Lauf 44548350057 grün, `manifest.json` 1.41.3, main-CI grün. CT 190 hebt Marco
  selbst per Updater; dort ist der Baum noch nicht abgenommen.
- **Abweichungen vom Mockup (Bestand gilt, Auftrag Abschnitt 2):** Spalte 240 px statt 277 px; Zeilen 44 px statt
  32 und 39 px; auf «Übersicht» kein Bereich offen (im Mockup «Medien»); der Pfeil dreht; Handy behält das Blatt.
  Tabelle im Nachtrag von ADR 0035.
- **Tests:** `AdminSideNav.test.tsx` (Baum, Tastatur, Tab-Halt, `focusCarry`, Kontraste der Profilfarben auch über
  der Schwebefläche), `AdminHomePage.test.tsx` (Zustand, Seitenwechsel, Zurück und Vorwärts, Zahlen, kein
  schreibender Aufruf beim Klappen), angepasste Seitentests. e2e: `admin-shell.spec.ts` mit zehn neuen Tests (alle
  22 Seiten per Adresse und per Tastatur durch den Baum, Adressen mit Suchparametern und Anker, Klappen und
  Zustand, Zurück und Vorwärts, Zahlen wie an den Reitern, Tablet 768 px, Handy), 13 weitere Specs an den Baum
  angepasst, keine entfernt oder gelockert. Vier Storybook-Baselines `ui-adminsidenav--*` neu; die des Blatts
  unverändert.
- **Offen:** Ob die Bereichsreiter mit dem Baum entfallen, entscheidet Marco getrennt. Sind alle Bereiche offen,
  rollt die Spalte (29 Zeilen zu 44 px). Zahlen für laufende Streams, stille Webhooks und fehlgeschlagene Jobs
  an den Baumeinträgen sind in Vitest geprüft, im e2e nur, soweit der Testserver sie zeigt. Die Klick-Tests des
  Baums laufen im e2e nur in Chromium (Firefox fährt die `@keyboard`-Tests). Bekannte Flake, nicht vom Baum:
  `admin-folder-browser.spec.ts:156` fällt unter `--repeat-each=8` auch auf dem Stand von `main` (5 von 8).
- **CI-Befund am Pull Request (Lauf 44534675595, e2e Shard 5):** `wishes-discover.spec.ts:44` in Firefox fand
  das Plus an «Glasvogel» nicht. Ursache ist kein Fehler des Baums: Der Server hält die Listen von «Entdecken»
  eine Stunde je Sprache und Altersstufe (N-54), samt Seerrs Zustand je Titel. `wishes.spec.ts` öffnet
  «Entdecken», während «Glasvogel» angefordert ist; läuft danach `wishes-discover.spec.ts` auf demselben Server,
  liest es «Bereits angefordert». Die neuen Tests des Baums haben die Shard-Aufteilung verschoben und die beiden
  Dateien erstmals in dieser Reihenfolge zusammengebracht (lokal mit vier Dateien nachgestellt). Korrektur nur im
  Test: Das Wegwerf-Profil von `wishes.spec.ts` hat die Altersstufe 16 und damit eigene Cache-Zeilen.
  **Offen fürs Produkt (nicht geändert):** Nach einem zurückgezogenen Wunsch zeigt «Entdecken» bis zu einer Stunde
  «Bereits angefordert» mit der Glocke statt des Plus. Dieselbe Kopplung ist zwischen anderen Wunsch-Specs denkbar
  (Suche hält ihre Treffer 10 Minuten im Speicher).

## Patch 1.41.2: stehendes Videobild nach einem Hintergrund-Tab in Firefox (18. November 2026, Zweig `claude/video-wake`)

Die Korrektur entstand am 14. November 2026 in einem eigenen Arbeitsbaum und blieb dort ohne Commit liegen. Marco
hat am 18. November 2026 entschieden, sie als Patch fertigzustellen.

- **Fehler:** Firefox decodiert das Bild eines Videos in einem Tab im Hintergrund nach 10 s nicht mehr
  (`media.suspend-bkgnd-video.enabled`), der Ton läuft weiter. Kommt der Tab zurück, decodiert Firefox manchmal
  nicht wieder: Uhr und Ton laufen, das Bild steht bis zum nächsten Spulen.
- **Neu:** `useVideoWake` (`web/src/features/player/useVideoWake.ts`) im Video- und im Offline-Videoplayer. Wird
  die Seite sichtbar, während das Video läuft, wartet der Hook 1,5 s. Ist die Uhr in dieser Zeit weitergelaufen,
  ohne dass ein neues Bild kam (`requestVideoFrameCallback`, sonst die Zahl der gezeigten Bilder), springt er an
  die aktuelle Stelle; das startet den Decoder neu. Ein pausiertes, wartendes, gerade gespultes oder Bilder
  zeigendes Video bleibt unberührt.
- **Test:** `useVideoWake.test.ts` (10 Fälle: stehendes Bild, wieder laufende Bilder, wartendes Video, Pause oder
  erneut versteckte Seite während der Prüfung, Bildzählung ohne `requestVideoFrameCallback`, ausgetauschtes
  Videoelement, Aufräumen samt Bildrückruf). Geprüft ist die Entscheidung des Hooks, nicht Firefox: Der Fehler
  lässt sich in Playwright nicht nachstellen, und in echtem Firefox ist die Korrektur nicht ausprobiert.
- **Grenzen (Prüfbericht):** Braucht Firefox nach der Rückkehr selbst länger als 1,5 s für das erste Bild, springt
  der Hook unnötig an dieselbe Stelle (kurzes Stocken des Tons). Meldet Firefox für das stehende Bild noch einen
  Rahmen, greift der Hook nicht.
- Keine Migration, Vertrag bleibt 1.41.0.

## Patch 1.41.1: übernommene Anfragen aus Seerr sperren das Anfordern nicht mehr (18. November 2026, veröffentlicht: PR #184 `6bbc481f`, Tag `v1.41.1`, Lauf 44327761066; CT 190 auf 1.41.1)

Marcos Befund auf CT 190 nach dem Update auf 1.41.0: Nach «Anfragen aus Seerr übernehmen» meldete der Dialog
«Anfordern» beim Hauptprofil «Zu viele Versuche. Warte einen Moment und versuche es dann erneut.», obwohl in
Slouchcat noch kein Wunsch gestellt war.

- **Ursache:** Das Stundenlimit von `createWish` (20 neue Wünsche je Profil und Stunde) zählte die Zeilen in
  `wish_requesters` der letzten Stunde. Die Übernahme schreibt für jede übernommene Anfrage eine solche Zeile mit
  der Zeit der Übernahme: 61 Anfragen gaben dem Hauptprofil 61 Zeilen (13:47 bis 13:50 Uhr), und jedes Anfordern
  war eine Stunde lang gesperrt. Dasselbe galt für einen erneuten Versuch und für die Wünsche eines gelöschten
  Profils, die zum Hauptprofil umziehen. Die e2e-Tests übernahmen nur zwei Anfragen und fanden es nicht.
- **Neu:** Das Limit zählt die Verlaufseinträge «created» und «joined», die `createWish` mit der Id des Profils
  schreibt (`CountProfileWishesSince` in `server/queries/wishes/wishes.sql`). Was das Profil selbst angefordert
  oder mitgewünscht hat, zählt wie bisher; was der Server für es geschrieben hat, nicht. Keine Migration, Vertrag
  bleibt 1.41.0.
- **Test:** `TestCreatePerHourCountsOwnWishesOnly` (`server/internal/wishes/request_test.go`): 25 übernommene
  Anfragen, danach ein Mitwunsch und ein Wunsch, der dritte eigene in der Stunde wird abgelehnt, eine Stunde
  später geht er. Gegenprobe: Mit der alten Abfrage ist der Test rot.
- **Nicht geändert:** Die Meldung beim Stundenlimit sagt «Warte einen Moment», gemeint ist bis zu einer Stunde.
  Mit der Korrektur trifft das Limit nur noch, wer selbst mehr als 20 Wünsche in einer Stunde stellt.
- **Auf CT 190:** läuft auf 1.41.1; das Limit zählt für das Hauptprofil nur noch die eigenen Wünsche, die
  übernommenen Anfragen nicht mehr. Offen bleibt die Abnahme von Konzept 25 mit echtem Seerr (Release 1.41.0).

## Release 1.41.0: Konzept 25 «Wünsche über Seerr» (18. November 2026, veröffentlicht: PR #182 `0f8c4a26`, Tag `v1.41.0`, Lauf 44302531941; Abnahme auf CT 190 offen)

Marco am 17. November 2026: «Starte mit dem Bau mit Konzept 25. Mach alles in einem Zug und voll automatisch.»
Alle Stufen erscheinen als ein Release (F-22, B-1). Grundlage: `docs/planning/25-medienwuensche/` (Papiere 02 bis
11, Anhänge H und I), Frage 33 mit Nachträgen im Entscheidungsprotokoll, ADR 0037 und ADR 0038. Vertrag **1.41.0**
(brechend: `Notification.kind`, `Notification.item` wird optional, `EventType`, `HomeRowKey` mit `wishes`,
Webhook-Art `seerr`, Prüfpunkte von Radarr und Sonarr; 43 neue Operationen, keine entfernt), Migrationen **00066**
bis **00081**.

**Stufe 0: Papiere.** Frage 33, ADR 0037 («Wünsche über Seerr»), ADR 0038 («Titel ausserhalb der Bibliothek»),
Nachtrag zu ADR 0010 (zwei eng gefasste Ausnahmen für Radarr und Sonarr), Regeln 10 und 11 in `CLAUDE.md`.

**Stufe 1: Fundament.**

- **Verbindung zu Seerr** unter Integrationen › Seerr: Adresse und Schlüssel (oder `SLOUCHCAT_SEERR_URL` und
  `SLOUCHCAT_SEERR_API_KEY`), Verbindungstest mit Prüfpunkten (erreichbar, Schlüssel, Handeln im Namen, Instanz,
  CSRF-Schutz, Benutzerpflege, lokale Anmeldung, Staffeln aus TVDB, Passwort unverschlüsselt), Erkennung einer
  anderen Instanz. Ein gespeicherter Schlüssel geht nur an dasselbe Schema, denselben Host und Port.
- **Seerr-Benutzer je Konto:** Slouchcat eröffnet ihn mit demselben Login oder verknüpft bei gleicher E-Mail
  (E-1, E-4, E-8); Sammelbenutzer «slouchcat-gaeste» für Konten ohne eigenen Benutzer (F-4); Passwort und E-Mail
  gehen an Seerr, ausser bei Benutzern, die Seerr verwalten oder sich nicht lokal anmelden. Ein Seerr-Benutzer,
  der Seerr verwaltet (Benutzer 1, `ADMIN`, `MANAGE_USERS`, `MANAGE_SETTINGS`, `MANAGE_REQUESTS`), wird nie
  automatisch verknüpft; von Hand nur nach einer Rückfrage.
- **Limit je Konto** (E-3, ab Werk 10 Filme und 5 Staffeln in 7 Tagen), **Wunschrecht** je Konto und je Profil.

**Stufe 2: Anfordern.**

- Anfordern aus der Suche («Noch nicht in der Bibliothek»), auf der neuen Vorschauseite fehlender Titel und
  (Stufe 4) auf der Serienseite; Dialog «Anfordern» mit Staffelwahl aus Seerr und Limit; «Benachrichtige mich»
  als Mitwunsch ohne Limit (F-7).
- Zustände eines Wunsches (Wird übermittelt, Freigabe ausstehend, In Beschaffung, Teilweise verfügbar,
  Verfügbar, Abgelehnt, Fehlgeschlagen, Zurückgezogen), Ausgangsfach mit Wiederholung, Abgleich alle 5 Minuten,
  Zurückziehen bis zur Freigabe, «Meine Wünsche».
- Meldungen «verfügbar» im Eingang und über die Kanäle (F-14), ab Stufe 4 auch Staffeln, Freigabe, Ablehnung,
  Fehlschlag und «Freigabe nötig» für Administratoren.

**Stufe 3: Spotlight und Startseite.** Das Spotlight erkennt Titel der Bibliothek über TMDB, TVDB und IMDb; die
Verwaltung zeigt das Band «Fehlende Einträge» mit «Anfordern». Neue Startreihe «Erfüllte Wünsche» (E-10), ab Werk
direkt nach «Weiterschauen». Zuschauer sehen im Spotlight weiter nur Titel der Bibliothek (E-5).

**Stufe 4: Serien und Komfort.**

- Verwaltung › Medien › Wünsche mit «Anfragen» (Freigeben und Ablehnen als Durchreichen an Seerr, F-16;
  «Erneut versuchen»), «Seerr-Benutzer» (eröffnen, verknüpfen, Passwortstand, Übernahme bestehender Anfragen,
  F-21) und «Einstellungen».
- Fehlende Staffeln auf der Serienseite (Staffelkatalog aus TMDB).
- Profil-Tag in Radarr und Sonarr (E-2, `sc-<profil>`), Download-Fortschritt aus deren Warteschlange (E-7), Band
  «Radarr und Sonarr» mit Adresse aus Seerr und «Testen».
- Sofortmeldung: Webhook von Seerr als Anstoss des Abgleichs (F-18, Webhook-Art `seerr`).

**Stufe 5: Bereich «Wünsche».** «Entdecken» mit sieben Reihen (F-28), «Filme» und «Serien» als Raster mit
Sortierung und Genre, «Suche» über alles, was TMDB kennt, auch nach ID; dazu «Meine Wünsche».

**Abweichungen** vom Konzept und vom Mockup stehen mit Grund in `docs/planning/25-medienwuensche/mockup-abdeckung.md`,
Abschnitt 11.1. Die wichtigste ist die Sicherheitskorrektur zu E-8 (Redaktion, kein Entscheid von Marco; sie steht im
Schlussbericht an ihn): Ein
Seerr-Benutzer, der Seerr verwaltet, wird nie automatisch verknüpft (Nachtrag vom 18. November 2026 zu Frage 33).

**Nicht gebaut:** Schritt 6a (Sofort-Import über die Webhook-Meldung) und seine Messung 6a.1, die einen echten
Import auf CT 190 braucht (E-11: erst messen); die Filter «Tag nicht gesetzt» und «Download verzögert» im Server
(die Verwaltung filtert die geladenen Zeilen); das Schliessen eines Wunsches nach 7 Tagen für ein Profil, das den
Titel nicht sehen darf.

**Bekannte Grenzen:** Eine Staffel, von der ein Profil nur einen Teil der Folgen sieht, bleibt anforderbar, und
die Antwort kann verraten, dass es mehr Folgen gibt. Stürzt der Server zwischen dem Speichern eines Zustands und
der Meldung ab, geht eine Zustandsmeldung verloren («verfügbar» wird nachgeholt). Nach dem Aufräumen des Eingangs
(90 Tage) kann eine Staffelmeldung ein zweites Mal kommen. Die aus Seerr gelesene Adresse von Radarr und Sonarr
bleibt bis zu 10 Minuten im Speicher, auch wenn die Seerr-Verbindung geändert oder gelöscht wird; «Testen» liest
sie sofort neu. In «Anfragen» bleibt nach «Weitere laden» eine Verschiebung
in der Liste, die die Anzahl nicht ändert, bis zum nächsten Lesen unbemerkt.

**Messwerte** (`docs/perf/wuensche.md`): Alle gemessenen Zielwerte halten ausser `createWish` in schneller Folge,
594 ms p95 gegen 500 ms (AK-98). Grund ist das eigene Limit des Seerr-Clients (5 Aufrufe je Sekunde); mit 2 s
Abstand zwischen zwei Wünschen sind es 43 ms p95.

**Übersetzungen:** Die 1033 neuen Texte der Web-App und die 29 des Servers sind in die 20 übrigen Sprachen
übersetzt, je Sprache von einem Übersetzer; `node scripts/i18n/check.ts --all --strict` meldet keinen Fehler und
keinen fehlenden Text. Die Zweitlesung ist je Sprachgruppe gemacht.

**Geprüft:** drei Prüfrunden des Servers, zwei Sicherheitsprüfungen, zwei Prüfungen der Web-App und zwei
UI-Prüfungen gegen die Checklisten, jede mit einer Korrekturrunde danach. Eine Schlussprüfung der späten
Änderungen (18. November 2026) fand zwei grössere und sechs kleinere Befunde, vor allem im gemeinsamen Formular
(`web/src/ui/Form.tsx`) und beim Sofort-Speichern der Einstellungen; alle bis auf einen kosmetischen sind behoben,
jeder mit einem Test, der vorher rot war. Eingefrorener Datenbankstand
`testdata/db/wuensche.sql` mit `TestFrozenWuenscheStateCoversTheConcept`. An Marcos echtem Seerr, Radarr und
Sonarr geprüft, so weit Anhang I es festhält (Verbindung, Benutzerpflege mit Testbenutzern, Limit, Titel, Suche,
Entdecken, Lesen der Anfragen, Tags und Warteschlange von Radarr). **Nicht an echten Diensten geprüft**
(`10-abnahmekriterien.md`, Abschnitt 9):

- die Antworten von `POST /request` (201, 202, 409, 403-Texte) und 409 bei einer früheren FAILED-Anfrage;
- `POST /request/{id}/retry`, Freigeben und Ablehnen;
- der Body des Seerr-Webhooks;
- die Abweisung der Passwort-Route für Benutzer 1 und andere Administratoren;
- die Sonarr-Warteschlange, `PUT …/editor` mit `applyTags: "add"` und der Fortschritt gegen echtes Radarr und
  Sonarr;
- der Weg vom Job `series.catalog` zur Serienseite im Browser und die Reihe «Erfüllte Wünsche» mit einem echt
  erfüllten Wunsch.

**Prüfungen vor dem Pull Request (18. November 2026).** `task ci` auf dem Endstand `576c0a7e`: Server (46
Go-Pakete, Lint ohne Befund), Web (2308 Vitest-Tests, Lint, `i18n` ohne Fehler), Storybook (567) und Build grün.
Die e2e-Suite (791 Tests in drei Teilen nebeneinander, Chromium und Firefox, lokal ohne Wiederholung) lief
dreimal ganz:

- **Erster Lauf (`bb96a3fc`): 785 bestanden, 6 rot,** alle sechs neue Specs im Firefox-Durchgang. Der läuft im
  selben Teil nach Chromium auf demselben Server, und die neuen Specs vertrugen keinen zweiten Durchgang (Zeilen
  und Zustände früherer Läufe, das Stundenlimit neuer Wünsche, ein Band, das sich nur beim ersten Mal öffnet). Das
  betraf auch jede Wiederholung in der GitHub-CI. Behoben: Die Specs schliessen ihre offenen Wünsche selbst
  (`declineOpenWishes`), finden ihre Zeilen über die Kennung des eigenen Wunsches, und der e2e-Server hebt das
  Stundenlimit mit `SLOUCHCAT_TEST_WISH_CREATE_PER_HOUR` (wirkt nur mit `--dev`, wie
  `SLOUCHCAT_TEST_SPOTLIGHT_REFRESH_GAP`; im Betrieb bleiben 20 je Profil und Stunde). Die Tastaturtests der
  neuen Seiten laufen damit in Chromium und Firefox.
- **Zweiter Lauf (`576c0a7e`): 789 bestanden, 2 rot** (`audio-offline.spec.ts:53`, `tracks.spec.ts:326`, beide
  Firefox). **Dritter Lauf (`576c0a7e`): 790 bestanden, 1 rot** (`admin-radio.spec.ts:343`, Chromium). Jedes Mal
  andere Tests, keiner aus Konzept 25, alle im Lauf davor grün; der Zweig ändert weder Player, Offline, Radio noch
  diese Specs. Gezielt wiederholt bestehen alle drei 5 von 5 (`--repeat-each 5`). Befund: einzelne Wackler unter
  der Last von drei Teilen nebeneinander, nicht behoben und nicht aus diesem Zweig. Die GitHub-CI wiederholt
  einen roten Test einmal und prüft den Stand vollständig.
- **GitHub-CI auf dem Pull Request #182:** grün im dritten Anlauf (Lauf 44297688487 auf `8e301ced`, 20
  Prüfungen). Der erste Anlauf scheiterte am Server-Lint: Beim Ersetzen einer Beispieladresse im Vertrag (die
  Adresse eines echten Heimnetzes stand als Beispiel für Radarr da) war eine Zeile eines Go-Tests nicht mehr
  nach `gofmt` ausgerichtet (`task check:fast` prüft das nicht). Der zweite zeigte drei e2e-Fehler, die lokal
  nicht auftraten: Die Tabellen «Anfragen» und «Seerr-Benutzer» liefen bei 1280 px um 16 und 34 Pixel über, weil
  die CI-Rechner eine breitere Schrift haben (DejaVu Sans). Das war ein Mangel der Seiten, nicht des Tests:
  Chips und E-Mail-Adressen dürfen jetzt umbrechen, und die Specs messen jede der vier Stellen zusätzlich mit
  breiteren Glyphen (`letter-spacing: 0.2em`), damit der Fehler künftig auf jedem Rechner auffällt. Der dritte
  Fehler war der lange Tastaturtest der Metadaten-Sprachen (`admin-metadata.spec.ts:258`, 355 Tastendrücke), der
  in Firefox auf dem CI-Rechner die 30 Sekunden überschritt; er hat jetzt 60 Sekunden, mit Begründung im Test.
  Der Zweig hat ihn nicht verlangsamt (kein zusätzlicher Tab-Halt).
- **Nach dem Merge:** Die CI auf `main` (Lauf 44302489499) übernahm das Ergebnis des Pull Requests. Marco gab
  Merge und Tag am 18. November 2026 frei («Mergen + taggen»).

**Für Marco nach dem Update:**

1. Unter Integrationen › Seerr Adresse und Schlüssel eintragen, oder in `deploy/.env` `SLOUCHCAT_SEERR_URL` und
   `SLOUCHCAT_SEERR_API_KEY` setzen (nicht `SEERR_URL` und `SEERR_API_KEY`, die nur die Prüfskripte lesen), dann
   «Verbindung testen».
2. In Seerr die Staffeln für Serien auf TVDB stellen (F-29; heute `tv = tmdb`).
3. Unter Medien › Wünsche › Einstellungen «Wünsche aktiv» einschalten.
4. Konten und Profilen das Recht zum Anfordern geben (Konten: Formular «Zugriff»; Profile: Hauptprofil des Kontos).

## Patch 1.40.1: Verwaltung › Startseite ohne die Reihe einer Bibliothek im Löschjob (16. November 2026, Zweig `claude/patch-1.40.1`)

Der Befund stand seit Patch 1.39.1 offen («Nicht in diesem Patch»). Marco hat die Behebung am
16. November 2026 freigegeben, mit dem Entscheid: Die Reihe wird ausgeblendet und zählt nicht zur
Grenze der sichtbaren Reihen. Vertrag bleibt 1.40.0 (nur Beschreibungen von `getHomeRows` und
`setHomeRows` nachgeführt), keine Migration.

- **Fehler:** Verwaltung › Startseite führte die Reihe «Neu in …» einer Bibliothek, bis der Job
  `library.delete` fertig war, obwohl die Bibliotheksliste sie schon nicht mehr zeigte. Die Reihe
  zählte dabei zu den höchstens 15 sichtbaren Reihen (`model.MaxVisibleHomeRows`).
- **Neu:** `admin.HomeRows` lässt die Reihe weg, sobald `deleting_at` gesetzt ist (`ListHomeRows`
  liefert die Marke mit). `SetHomeRows` gleicht weiter gegen alle gespeicherten Reihen ab: Eine
  Liste ohne die Reihe lässt ihr Platz und Schalter, eine veraltete Liste, die sie noch nennt,
  bleibt gültig, die Antwort lässt sie weg. Von einer solchen Reihe übernimmt der Server nur den
  Platz; ihr Schalter «ausgeblendet» bleibt, wie er gespeichert ist. Die Reihe zählt nicht zur
  Grenze.
- **Folge, bewusst so:** Schlägt der Löschjob fehl, hebt er `deleting_at` auf, und die Reihe steht
  wieder an ihrem Platz. War sie sichtbar und hat die Verwaltung inzwischen andere Reihen
  eingeblendet, können mehr sichtbare Reihen gespeichert sein, als die Grenze erlaubt (eine je
  Bibliothek, deren Löschen aufgehoben wurde). Die Startseite der Zuschauer zeigt nie mehr als
  15 Reihen (`discover.MaxRows`); das nächste Speichern mit zu vielen sichtbaren Reihen lehnt der
  Server wie bisher ab (`too_many_visible`), bis eine Reihe ausgeblendet ist. Die Seite zeigt dann
  die Fehlermeldung des Servers, keinen eigenen Hinweis.
- **Zuschauerseite unverändert:** Sie war schon richtig, die Reihe lädt über `visible_items` leer
  und entfällt.
- **Web unverändert:** `rows.ts` sortiert nach `position` (eine Lücke stört nicht) und zählt nur
  die gelisteten Reihen, passend zur Regel des Servers.
- **Test:** `TestHomeRowsDeletingLibrary` (`server/internal/admin/homerows_test.go`): Lesen ohne
  die Reihe, Speichern mit und ohne sie, gespeicherter Schalter bleibt, Grenze (15 sichtbare und
  die Reihe im Löschjob gehen, 16 sichtbare nicht), zwei Bibliotheken zugleich im Löschjob,
  Rückkehr an den Platz nach aufgehobenem Löschen. Gegenprobe: Ohne den Filter oder mit der alten
  Zählung ist der Test rot.
- **Nicht geändert, schon vorher so:** Löscht der Job die Reihe zwischen Lesen und Schreiben eines
  Speicherns, antwortet der Server mit einem Fehler (Wettlauf in einem sehr kurzen Fenster, vom
  Prüfer am Code gefunden, nicht nachgestellt).
- **Geprüft:** gezielte Tests (`go test ./internal/admin -run 'TestHomeRows|TestMyMedia'`, die
  Vertragstests), unabhängige Code-Prüfung in zwei Lesungen (beide bestanden; die Befunde der
  ersten sind eingearbeitet: gespeicherter Schalter, Wortlaut, drei Testfälle), `task ci` grün auf
  `89b13d29` (43 Go-Pakete, 2200 Vitest-Tests, Storybook 562, e2e 727). Danach nur noch Wortlaut
  (Beschreibung von `getHomeRows`, ein Testkommentar, eine Testmeldung) mit `task check:fast`.

## Release 1.40.0: Konzept 24 «Metadaten pro Ordner», ein Formular je Bibliothek, Klappbares zu, mehr Kontrast (16. November 2026, veröffentlicht: PR #176 `d8125392`, Tag `v1.40.0`, Lauf 43950610784, abgenommen)

Marco am 16. November 2026: «Baue alle Stufen selbständig und mache ein einziger Release daraus.»
Grundlage: `docs/planning/24-metadaten-pro-ordner.md` (Frage 32), ADR 0036, Entscheide beim Bau im
Entscheidungsprotokoll (Nachtrag zu Frage 32). Vertrag **1.40.0** (brechend), Migration **00065**.

**Stufe 1: Kontrast (P-4) und Klappbares (P-3).**

- **Tokens:** `text.secondary` `#d9dce4`, `text.muted` `#bcc1cd`, Flächen `bg.elevated`,
  `surface.1` bis `surface.3` angehoben; aus einem Rahmen-Token sind drei geworden:
  `border.subtle` (Trennlinie, rund 2 : 1), `border.frame` (Fläche, 3,1 bis 3,4 : 1),
  `border.control` (Bedienelement, 4,0 bis 4,6 : 1). Gedämpfter Text hält 7,3 bis 10,8 : 1.
- **Bauteile:** Zweitknopf, Felder, Auswahl, Ankreuzfelder, Schalter, Chips mit Kontur; gewählter
  Reiter mit Ring in der Profilfarbe; Tabellenkopf mit eigenem Grund; Rahmen um Flächen in der
  Verwaltung. Gesperrtes zeigt eine gestrichelte Kontur statt Blässe (Z-5). Bilder haben keinen
  Rahmen (F-6).
- **Text über Bildern (Z-6):** Spotlight, Kopf der Detailseite, Player und Pausenansicht halten
  mindestens 4,5 : 1 über einem weissen Bild auf zehn Bildschirmgrössen. Unterhalb von 80rem liegt
  ein Grund unter dem Textblock, der weich ausläuft; das Bild daneben bleibt sichtbar.
- **Wächter:** `packages/design-tokens/test/contrast.test.ts` prüft Z-1 bis Z-4 über alle Flächen
  und Texte der Token-Quelle, Zustands- und Akzentfarben auf jeder Fläche (schwächstes Paar
  `accent.ember` auf `surface.3` 4,54 : 1) und Z-6 aus den Verläufen der Stylesheets
  (`test/css.ts`). `web/src/ui/colorTokens.test.ts` prüft jeden verwendeten Farb-Token gegen die
  Quelle und fand `--sc-color-border`, den es nie gab. Abstands-Tokens prüft er nicht: der
  ebenfalls nie vorhandene `--sc-space-7` der Ordnerkarte fiel erst am Bild auf.
- **Storybook:** Seite «Kontrast» (zehn Geschichten: je Fläche, Zuschauer und Verwaltung); alle
  Bilder neu, 562 Aufnahmen.
- **Klappbares:** `DisclosureGroup` und das klappbare `BandPanel` starten zu; Geräte, Sicherung,
  Pflege (Bibliotheken, Duplikate), Spotlight und Benachrichtigungskanäle starten zu. Offen bleiben
  «Läuft gerade» auf «Hintergrundjobs» und die nächste Folge der Serienseite (F-5). Ein
  Aufklapper mit einem Feldfehler öffnet sich; Zusammenfassung und «geändert» stehen in der
  Kopfzeile und gehören zur Beschreibung des Knopfs für Vorleseprogramme.

**Stufe 2: Metadaten je Ordner (P-1).**

- **Migration `00065_root_metadata.sql`:** `library_roots.text_langs` und `.images` (`NULL` = wie
  Standard), `items.root_id` mit Index und `ON DELETE SET NULL`; jede Abweichung aus
  `library_metadata` geht auf jeden Video-Ordner der Bibliothek, dann entfällt die Tabelle. Gemessen
  auf dem Entwicklungsrechner: 72'656 Titelzeilen und 69'041 Dateien in 0,85 s
  (`docs/perf/24-ordner-metadaten.md`). Eingefrorener Stand `testdata/db/ordner-metadaten.sql`.
- **Heimatordner (ADR 0036):** der Ordner der ältesten vorhandenen Datei, bei Gleichstand der Pfad;
  Staffeln, Folgen und Extras erben. Gesetzt an jedem Weg, an dem ein Titel entsteht oder
  zurückkommt; neu bestimmt, sobald im Heimatordner keine vorhandene Datei mehr liegt (Ordner
  entfernt, anderer Inhalt, Dateien umgezogen, «Aufräumen», Löschen mit Dateien, Zusammenführen,
  erster Podcast-Download), samt Quellenliste des neuen Ordners und neuem Zuordnen.
- **Auflösung:** `metadata.Effective` fragt nach dem Titel; die Sprachauswahl der Profile und die
  TMDB-Bildsprachen bilden sich aus dem Standard und allen Ordnern; «Anwenden» wirkt je Ordner
  (`rootIds`).
- **Oberfläche:** Seite «Metadaten» zeigt nur den Standard, als sieben Klappabschnitte mit
  Zusammenfassung; der Abschnitt «Ordner» nennt je Video-Ordner Sprachen und Bilder. Die
  Titelseite der Verwaltung nennt den Heimatordner. Die Spalte «Metadaten» der Seite
  «Bibliotheken» entfällt.

**Stufe 3: ein Formular je Bibliothek (P-2).**

- **«Bearbeiten»** ist der Dialog «Bibliothek hinzufügen», gefüllt: Name, gesperrte Art, je Ordner
  eine zugeklappte Karte (Pfad mit «Durchsuchen …», Inhalt, Quellen, Sprachen, Bilder,
  «Ordner entfernen …»), Standardstufe, «Vorschau beim Spulen». Bauteil `LibraryForm` für
  Hinzufügen, Bearbeiten und die Ersteinrichtung.
- **Speichern in einem Zug:** neue Operation `saveLibrary` (`PUT /admin/libraries/{id}`) in einer
  Transaktion, Reihenfolge entfernen, anderer Inhalt, Pfadwechsel, neue Ordner; höchstens ein Scan.
  «Ordner entfernen» und «anderer Inhalt» bestätigt man beim Speichern mit dem getippten Pfad.
  409 `stale` (inzwischen anderswo geändert), 409 `root_unlisted`, 409 `scan_running`; bei jedem
  Fehler ist nichts geschrieben. Nach dem Speichern nennt ein Band, was sich geändert hat, und
  bietet «Jetzt anwenden» an.
- **Entfallen:** die Dialoge «Ordner», «Umbenennen», «Standardstufe ändern», «Vorschau beim Spulen»
  und der Link «Metadaten der Bibliothek»; im Vertrag `getLibraryMetadata`,
  `updateLibraryMetadata`, `addLibraryRoot`, `updateLibraryRoot`, `removeLibraryRoot`;
  `ApplyMetadataRequest.libraryIds` (jetzt `rootIds`). Tabelle 4.5 des Konzepts («Nichts geht
  verloren») ist Zeile für Zeile gegen die Oberfläche geprüft, vom Bau und vom Review.

**Texte:** neue Schlüssel in `de`, `en`, `de-DE`; die zwanzig weiteren Sprachen nach
`docs/i18n/README.md` übersetzt (70 Texte je Sprache) und von einem zweiten Agenten je Sprachgruppe
gelesen: 158 Einträge korrigiert. `task i18n:check` grün.

**Reviews:** drei unabhängige Code-Reviews (Server; Web Stufen 1 und 2; Web Stufe 3) und zwei
Nachprüfungen der Korrekturen. Befunde und Stand:

| Review | Befunde | Stand |
|---|---|---|
| Server | 2 Major (Heimatordner nach «Aufräumen» und Löschen mit Dateien; Zusammenführen bricht die Vererbung), 6 Minor, 3 Testlücken | behoben; Nachprüfung bestanden, 2 Folgepunkte behoben |
| Web Stufen 1 und 2 | 1 Major (Text über Bildern nur auf breiten Bildschirmen lesbar), 11 Minor | behoben |
| Web Stufe 3 | 1 Blocker (offenes Formular übernahm stillschweigend fremde Änderungen, 409 `stale` griff nie), 1 Major (getippter Pfad bestätigte eine spätere Änderung vor), 7 Minor | behoben; Nachprüfung bestanden, 3 Folgepunkte behoben |

Sichtprüfung des Koordinators an den Storybook-Bildern und an Bildschirmfotos der laufenden App
(Bibliotheken, «Bearbeiten», «Metadaten», Start; 1366 und 390 Pixel breit): drei Mängel behoben
(dunkles Band mit harter Kante über dem Spotlight, Nummern-Abzeichen der Ordnerkarte als 8 Pixel
schmaler Streifen, leerer Streifen unter einer zugeklappten Karte), dazu zusammenlaufende Hinweise
unter der Sprachliste.

**Prüfungen:** je Schritt `task check:fast` und die gezielten Tests des Schritts (Belege in den
Berichten der Executor: Go-Pakete `library`, `metadata`, `admin`, `api`, `store`; Vitest der
berührten Dateien; `task e2e:quick` der berührten Specs in Chromium, die `@keyboard`-Tests in
Firefox; `task server:lint` ohne Befund).
`task ci` beim ersten Lauf rot an `prettier --check` (`packages/design-tokens/tokens/color.json`, drei
zu lange Zeilen; `check:fast` sieht nur `web/`), nach dem Formatieren grün auf `063d2d6c`: 43
Go-Pakete mit `-race`, 2200 Vitest-Tests in 198 Dateien (dazu 12 der Tokens und 4 des API-Clients),
Storybook 562, e2e 727 («3 shards in 891 s; all green»), 18 min 57 s. Danach folgten nur Doku und
Versionsstellen. Die GitHub-CI des PR war grün (20 Prüfungen).

**Veröffentlicht und abgenommen:** PR #176 gemergt (Merge-Commit `d8125392`), Tag `v1.40.0` auf dem
Merge-Commit, Release-Lauf 43950610784 grün, `manifest.json` nennt 1.40.0. Marco hat das Release am
16. November 2026 auf CT 190 abgenommen.

**Offen:**

1. **Band nach dem Speichern, genau ein Titel:** In einigen der zwanzig weiteren Sprachen steht die
   Mehrzahl («1 titres»), weil die Titelzahl im Satz keine eigene Pluralform hat. Deutsch und
   Englisch sind richtig.
2. **Z-6 nicht gemessen:** die Personenseite (unscharfes Porträt als Hintergrund) und die Kachel
   «Meine Medien» (behält ihre alte Prüfung mit zwei Tokens). Die Pausenansicht des Players ist an
   einer Testseite geprüft, nicht im laufenden Player.
3. **Heimatordner:** Liegt in einem zweiten Ordner eine ältere Datei, bleibt der Heimatordner beim
   ersten, solange dort noch eine Datei liegt (ADR 0036, bewusst). Die Regel der Migration und die
   des Servers stimmen am eingefrorenen Stand überein.
4. **Anwenden nach dem Speichern** geschieht nie von selbst (jede Sprache kostet Anfragen); das
   Band bietet es an.
6. **Wackeltest unter Last:** `TestPoolIndexRunsOneJobAtATime` (`internal/jobs`) fiel in einem von
   fünf ganzen Läufen der Go-Suite unter `-race` beim Aufräumen des Testordners (`TempDir RemoveAll
   cleanup … directory not empty`). Das Paket ist von diesem Zweig nicht berührt, zehn
   Wiederholungen allein waren grün. Nicht behoben.

## Patch 1.39.2: Pflege: Podcast-Duplikate «Datei und Feed» und «Zuordnen» bei Folgen (16. November 2026, Zweig `claude/pflege-podcast-paare-zuordnen`)

Zwei Befunde von Marco auf CT 190 (Verwaltung › Medien › Pflege), beide gemessen. Vertrag bleibt 1.38.0,
keine Migration. Entscheid und Begründung: `docs/planning/04-entscheidungen.md` (16. November 2026),
ADR 0029 (Nachtrag), Messung `docs/perf/19-podcasts.md` Abschnitt 9.

**A. 5'023 falsche Duplikate «Datei und Feed».**

- **Ursache:** Die Paarungsregel verwarf jedes Paar aus Datei-Folge und Feed-Folge, dessen Dauern um
  mehr als 2 % auseinanderlagen. Die Dauer im Feed stimmt bei vielen Anbietern nicht mit der
  ausgelieferten Datei überein (2 bis 14 %).
- **Neue Regel** (`server/internal/model/podcast_pair.go`, vorher zwei Kopien in `library` und
  `metadata`): gleiche Erscheinungsminute **und** gleicher Sortiertitel sind dieselbe Folge, ohne Blick
  auf die Dauer. Stimmt nur eines, bleibt die Dauer das Kriterium. Ein Kandidat mit Minute und Titel
  schlägt einen mit nur einem Merkmal (Wiederholungen); unter mehreren mit Minute und Titel entscheidet
  die Dauer; der Rest bleibt unklar und in der Pflege.
- **Nachzug:** `library.PairPodcastEpisodes` läuft nach jedem Feed-Abruf eines Podcasts (neuer Haken
  `metadata.WithPodcastChecked`; auch bei 304 und bei einem Fehlschlag), liest nur die Datenbank und
  paart, wo sich Datei und Feed-Folge gegenseitig wählen. Kein neuer Jobtyp. Der Bestand ist rund eine
  Stunde nach dem Update gepaart (Abruf alle 55 Minuten).
- **Paaren** (`pairPodcastEpisodes`, für Sonde, Riegel 1 und Nachzug): die Feed-Folge übernimmt die
  Datei und behält `guid`, Enclosure und Texte; Fortschritt, «Gehört», Merkliste und Geräte-Downloads
  der Datei-Folge wandern nach den Regeln von `mergeItems`; die Datei-Folge wird endgültig gelöscht
  (vorher weich gelöscht, ohne Benutzerdaten mitzunehmen).
- **Planer:** Riegel 2 liest dieselbe Regel. Es wird keine Folge doppelt geladen
  (`TestPairPodcastEpisodesAndThePlannerLoadNothingTwice`).
- **Beleg an einer Kopie der Datenbank von CT 190:** 5'019 Gruppen vorher, 113 nachher; 4'707 Paare in
  14,0 s; Fortschritt unverändert (46 Zeilen, 11 «Gehört»); zweiter Lauf paart nichts (143 ms).

**B. «Nicht zugeordnet»: «Zuordnen» war stumm gesperrt.**

- **Warum die 264 Folgen dort stehen:** Ihre Serie ist zugeordnet, aber der Anbieter der Serie kennt
  die Folge unter dieser Staffel- und Folgennummer nicht (`matchEpisode`, Antwort «nicht gefunden»).
  Auf CT 190 (nachgelesen, nur lesend) sind es zwei Fälle. Erstens Serien, die dem falschen Eintrag
  zugeordnet sind: «Dragon Ball Super» hängt an «Dragon Ball Super: Beerus» (2026) und hat darum 117
  von 131 Folgen ohne Treffer, «Monster» (2022) hängt an «Monster High» (16 von 35). Zweitens
  einzelne Nummern, die der Anbieter anders zählt: Doppelfolgen, die im Ordner als zwei Nummern liegen
  («Beverly Hills, 90210» S04E32, 9 von 293). «Aktualisieren» fragt dieselbe Nummer beim selben
  Eintrag noch einmal und heilt eine Folge nur, wenn der Anbieter sie inzwischen führt. Abhilfe ist
  die Zuordnung der Serie: der richtige Eintrag, oder TVDB statt TMDB bei anderer Zählung.
- **Knopf:** Für eine gewählte Folge öffnet «Zuordnen» den bestehenden Dialog für ihre **Serie**. `Issue`
  trägt die Serie nicht; der Client liest sie über `getAdminItem` (`parentId`, höchstens zwei Schritte).
  Damit bleibt der Vertrag unverändert und der Release ein Patch. Neben dem Knopf steht als Text, warum
  er gesperrt ist (kein Eintrag, mehrere Einträge) oder was er bei einer Folge tut.
- **«Befund»** ist übersetzt (15 Codes, eigener Text für eine Folge, auch die Codes des Reiters
  «Verwaist»); unbekannte Befunde erscheinen wie bisher. **«Pfad»** nennt die Datei des Titels
  (`AdminListUnmatched`).
- Texte in allen 23 Sprachen: die zwanzig weiteren nach `docs/i18n/README.md` übersetzt und von einem
  zweiten Agenten geprüft (Befunde in cs, da, fr, hu, nl, ja, pt-BR, sv, zh-CN, ko, uk eingearbeitet);
  `task i18n:check` grün.

**Prüfungen:** je Schritt `task check:fast` und die gezielten Tests (`go test ./internal/model -run
'TestFitPodcastEpisodes|TestPickPodcastPair'`, `go test ./internal/library -run
'TestPairPodcastEpisodes|TestPodcastPairs|TestPodcastRiegel'`, `go test ./internal/metadata -run
'TestPodcastCheckedHook|TestFetchAdopts'`, `go test ./internal/admin -run Maintenance`, Vitest
`MaintenancePage.test.tsx`, `task e2e:quick -- e2e/maintenance.spec.ts` in Chromium, der
`@keyboard`-Test der Seite in Firefox), `task server:lint` ohne Befund, `task i18n:check` grün.
`task ci` grün auf `33b21936`: 43 Go-Pakete mit `-race`, 2170 Vitest-Tests, Storybook 551,
e2e 724 («3 shards in 784 s; all green»), 28 min 51 s.

**Offen:** (1) 113 Paare auf CT 190 bleiben in der Pflege (Titel im Feed nachträglich geändert, zwei
Kopien einer Datei); sie lassen sich dort von Hand zusammenführen. (2) Die 32'265 weich gelöschten
Datei-Folgen früherer Paarungen räumt weiterhin kein Job weg. (3) Der neue e2e-Test der Seite läuft nur
in Chromium; in Firefox läuft wie bei jeder Seite der eine `@keyboard`-Test.

## Patch 1.39.1: vier Nebenbefunde aus der Prüfung des Verwaltungs-Redesigns (16. November 2026, Zweig `claude/patch-1.39.1`)

Vier Fehler, die schon vor dem Redesign bestanden und bei der Aufnahme des Bestands auffielen
(`docs/design/admin-redesign/funktionsabdeckung.md`, «Schon vor dem Umbau offen»). Marco hat die
Behebung am 16. November 2026 freigegeben. Vertrag bleibt 1.38.0 (nur Beschreibungen von
`getMyMedia` und `setMyMedia` nachgeführt), keine Migration.

- **«Meine Medien» beim Löschen einer Bibliothek:** Die Verwaltung führte den Eintrag einer
  Bibliothek, bis der Job `library.delete` fertig war, obwohl die Bibliotheksliste sie schon nicht
  mehr zeigte. Neu lässt `admin.MyMedia` den Eintrag weg, sobald `deleting_at` gesetzt ist;
  `SetMyMedia` gleicht weiter gegen alle gespeicherten Einträge ab (eine veraltete Liste bleibt
  gültig, der Platz bleibt gespeichert, wird das Löschen aufgehoben, steht der Eintrag wieder dort).
  Die Zuschauerseite war schon richtig (`visible_items`).
- **Hinweis im Formular «Bibliothek hinzufügen»:** Bei der Art «Hörbücher» stand der Hinweis für
  Video. Neu ein eigener Text (`library.audiobooksHint`): ein Ordner je Hörbuch, jede M4B-Datei ein
  eigenes Buch.
- **Toleranz der Hörbuch-Zuordnung:** «Länge darf abweichen um» bot 1, 3 und 5 %; neu jedes ganze
  Prozent von 1 bis 10, wie der Hilfetext sagt und der Server annimmt.
- **Update-Hinweis:** «Slouchcat installiert nichts selbst» steht nur noch ohne Updater-Begleiter.
  Antwortet der Begleiter, sagt der Hinweis, dass er das Update auf Knopfdruck installiert
  (`admin.home.update.bodyUpdater`). Die Einleitung der Update-Prüfung sagt «Die Prüfung selbst
  installiert nichts.»
- Texte in allen 23 Sprachen, von einem zweiten Leser geprüft (kein Fehler).
- **Geprüft:** gezielte Tests je Korrektur, unabhängige Code-Prüfung (alle vier Korrekturen
  bestätigt), `task ci` grün auf `d412a361` (43 Go-Pakete, 2165 Vitest-Tests, Storybook 551, e2e
  723). Ein Lauf davor war rot wegen eines Tests unter Last
  (`e2e/admin-folder-browser.spec.ts:156`, Fokus nach Escape); allein achtmal wiederholt grün, der
  Patch berührt den Weg nicht.
- **Nicht in diesem Patch:** Verwaltung › Startseite führt die Reihe «Neu in …» einer Bibliothek
  während ihres Löschjobs ebenfalls noch (`ListHomeRows`). Die Behebung braucht einen Entscheid, ob
  eine solche Reihe zur Grenze der sichtbaren Reihen zählt. Behoben mit Patch 1.40.1.

## Release 1.39.0: Verwaltungs-Redesign: sechs Bereiche, Suchpalette, Seite «Server» (16. November 2026, PR #172, Tag `v1.39.0` auf dem Merge-Commit, abgenommen)

Umbau der ganzen Verwaltung nach dem Mockup, das Marco am 15. November 2026 freigegeben hat
(Frage 31, ADR 0035, `docs/design/admin-redesign/`). Bedingung: keine bestehende Funktion geht
verloren. Nur Web-Oberfläche: Vertrag unverändert, keine Migration, kein neuer Endpunkt, keine
Änderung an `server/` oder `api/`. **Abgenommen** von Marco am 16. November 2026 auf CT 190
(«Sieht gut aus. Machen wir so»), Merge und Release 1.39.0 auf sein Wort. Der Vertrag bleibt 1.38.0.

- **Navigation:** Seitenleiste mit «Zurück zur App», «Übersicht» und fünf Bereichen (Medien, Nutzer &
  Geräte, Startseite, Automatisierung, System); die Seiten eines Bereichs als Bereichsreiter über
  jeder Seite, mit den Zahlen der Seiten; Brotkrumen in der Kopfzeile; Suchpalette «Bereich suchen»
  (`Strg K`). Auf dem Handy das Blatt mit allen Seiten nach Bereichen. Quelle
  `web/src/features/admin/sections.ts` (`adminAreas`). Alle Adressen `/admin/...` samt `?tab=`,
  `?item=`, `?days=` bleiben.
- **Übersicht** «Alles im Blick»: Hinweisband, vier Kennzahlen als Verweise (Speicher mit beiden
  Pfaden, F-4), «Was benötigt Aufmerksamkeit?», «Gerade aktiv», Schnellzugriffe, Kurzstatus.
- **Neue Seite System › Server** (`/admin/server`): alle Serverfunktionen der bisherigen Übersicht
  ungekürzt (Version, Updates und Installation, Neustart, Speicher, Aktivität, Fehlerprotokoll mit
  5-s-Abfrage, A-3).
- **Integrationen** als Kacheln je Dienst mit eigener Ansicht (`?item=`); der Zustand der
  Integrationen und Webhooks steht jetzt hier. **Hintergrundjobs** mit vier Kennzahlen und
  Zustandsfilter. **Startseite** mit Editor und Vorschau nebeneinander. Übrige Seiten: Hauptaktion
  im Kopf, Karten, Zustand als Abzeichen, gerahmte Filterleisten.
- **Seitenkopf:** Zeile «BEREICH / SEITE», Titel grösser, Einleitung offen (höchstens zwei Zeilen,
  «Mehr») statt hinter dem Hilfe-Knopf. `/settings/*` unverändert.
- **Aussehen** nur unter `data-shell="admin"` (`web/src/ui/admin-look.css`, Komponenten-Tokens mit
  Rückfall); Zuschauerseiten unverändert, bestehende Storybook-Bilder ausserhalb der Verwaltung
  byte-gleich.
- **Funktionserhalt:** Bestand vor dem Umbau aufgenommen (876 Funktionen,
  `functional-inventory.csv`), nach dem Umbau von vier unabhängigen Prüfern Zeile für Zeile geprüft,
  Befunde behoben und nachgeprüft: 759 mit Test, 117 ohne Test wie vorher, keine Lücke
  (`funktionsabdeckung.md`, `funktionsabdeckung.csv`). Abweichungen vom Mockup mit Grund in
  `abweichungen.md` (13 Widersprüche Mockup gegen Bestand: es gilt der Bestand).
- **Übersetzt:** 75 neue oder geänderte Texte in allen 23 Sprachen, zweitgelesen
  (`check.ts --all --strict` 0 Fehler, 0 fehlend).
- **Geprüft:** je Schritt `task check:fast` und die e2e-Specs der Seiten; `task ci` grün auf
  `39d1039e` (43 Go-Pakete, 2160 Vitest-Tests, Storybook 551, e2e 723; drei rote Läufe davor mit
  Ursachen in `docs/design/admin-redesign/abnahme.md`); neue Specs `e2e/admin-shell.spec.ts`
  (Rahmen, Tastatur) und `e2e/admin-server.spec.ts` (Regel 8).
- **Tastaturweg:** Vom Seitenanfang zur Hauptaktion einer Seite sind es 11 Tab-Stopps statt 9 (zwei
  Brotkrumen und die Bereichsreiter dazu, der Hilfe-Knopf weg); der Sprunglink «Zum Inhalt
  springen» bleibt.
- **Nebenbefund, nicht Teil des Umbaus:** Während des Löschjobs einer Bibliothek führt «Meine
  Medien» ihren Eintrag noch, obwohl die Bibliotheksliste sie schon nicht mehr zeigt.
- **Bilder:** 55 Bildschirmfotos der gebauten Seiten in `docs/design/admin-redesign/screenshots/`.
- **Rückweg:** keine Migration; ein Image vor dem Umbau läuft mit derselben Datenbank. Auf CT 190
  als eigenes Image mit den Skripten `design-alt.sh` und `design-neu.sh`.
- **Offen:** Abnahme durch Marco auf CT 190; Merge und Release auf sein Wort.

## Release 1.38.0: Konzept 23 «Player-Bedienung» (15. November 2026, veröffentlicht: PR #170 `7234ea0d`, Tag `v1.38.0`, abgenommen)

Konzept 23 (`docs/planning/23-player-bedienung.md`, Frage 30) ganz gebaut, alle drei Stufen in einem
Release, autonom auf Marcos Auftrag vom 15. November 2026 («Baue alles selbständig in einem Schritt …
Es gibt lediglich ein Release»). Zweig `claude/k23-bau`. Vertrag **1.38.0** (additiv), keine Migration.

- **P-1 Folgenknöpfe:** Reihe «vorherige Folge | Kapitel zurück · −10 · Play · +30 · Kapitel vor |
  nächste Folge» in Video-, Offline- und Audioplayer; Kapitelknöpfe nur noch Kapitel (neue
  Bogen-Symbole), ohne Kapitel ausgegraut (`aria-disabled` mit Hinweis, neues Bauteil `ui/PlayerStep`).
  Folgenknöpfe mit Vorschaukarte, über die Staffelgrenze; Taste P neu, N bleibt; am Handy beide in der
  Mitte. Server: `PlaybackInfo.previousEpisode` (`GetPreviousVisibleEpisode`).
- **P-2 Menüs ohne X:** Einstellungen, Ton, Untertitel, Hilfe als Menü über ihrem Knopf
  (`size.panel.menu` 20 rem); Klick daneben schliesst, ein Klick aufs Bild pausiert dabei nicht;
  verborgener Knopf «Schliessen» für Bildschirmleser, am Handy Griff.
- **P-3 Besetzung:** Hochformat 2:3 mit Bild im Player-Reiter.
- **P-4 Countdown:** Karte «Nächste Folge» und «Intro überspringen» 12 px über der gemessenen
  Zeitzeile (`--player-chrome-top`); ein offener Reiter schliesst beim Countdown.
- **Stufe 2 Offline:** `DownloadState.nextEpisodeId`/`previousEpisodeId`, je Profil gespeichert
  (`StoredDownload.episodeNeighbours`), nur für abspielbare Downloads berechnet (`docs/perf/23-player.md`).
- **Stufe 3 Podcasts:** vorwärts die neuere, zurück die ältere Folge desselben Podcasts (F-5), auch im
  Enclosure-Weg; im Audioplayer mit P/N.
- **Übersetzt:** 12 neue Texte in allen 23 Sprachen (`check.ts --all --strict` 0 Fehler, 0 fehlend).
- **Geprüft:** je Schritt `task check:fast`, gezielte Go-Tests, e2e `player`, `chapters`, `podcast`,
  `offline-chapters`, `offline-playback`, `tracks` (43 passed auf dem zusammengeführten Stand),
  Storybook 535 passed; Code-Review (1 Major: Offline-Nachbarn je Profil, 7 Minor) behoben.
- **Bewusst nicht in 1.38.0:** Folgenknöpfe im Offline-Audioplayer (Podcast, Hörbuch); die
  Detailseite einer Podcast-Folge zeigt die nächste Folge weiterhin nicht. Downloads von vor 1.38.0
  bekommen ihre Nachbarn mit dem nächsten Abgleich; bis dahin «Nicht auf diesem Gerät».
- **Abgenommen** von Marco am 15. November 2026 («Sieht gut aus. Abgenommen.»). Release-Lauf
  `43714123419` erfolgreich, `manifest.json` meldet 1.38.0. Zweige und Worktrees bereinigt. Konzept 23
  ist abgeschlossen; nichts offen.

## Patch 1.37.1: alle Sprachen offline (15. November 2026)

Auf Marcos Wunsch legt der Service Worker wieder **alle 23 Sprachbündel** vorab ab (rund 7,5 MB statt
2,9 MB), damit jede Sprache von Anfang an auch offline geht. 1.37.0 hatte nur `de`, `de-DE` und `en`
vorab. Vertrag bleibt 1.37.0, keine Migration. ADR 0033 und `docs/perf/22-uebersetzungen.md` halten den
Entscheid fest.

## Konzept 22 abgeschlossen: Stufe 5 «Weblate» (15. November 2026, ohne Release)

Konzept 22 (`docs/planning/22-ersteinrichtung-und-sprachen.md`) ist gebaut: Stufe 1 = 1.34.0, Stufe 2 =
1.35.0, Stufe 3 = 1.36.0, Stufe 4 = 1.37.0, alle am 15. November 2026 autonom auf Marcos Auftrag
gebaut, geprüft (Review je Stufe, `task ci`, GitHub-CI) und veröffentlicht. Stufe 5 bringt nur die
Anleitung `docs/i18n/weblate.md`.

- **Offen bei Marco:** Weblate-Konto und Antrag für den Plan «Libre» (Stufe 5), danach die Plakette;
  Stichproben in Deutsch (Deutschland) und Englisch (F-15); CT 190 per Updater auf 1.37.0 heben (die
  Migrationen 00061 bis 00064 laufen dabei, der Job «Freigaben neu lesen» einmal).
- **Hinweis zu den Freigaben:** Nach 1.36.0 sehen Profile «ab 12» keine PG-13-Titel mehr und Profile
  «ab 16» keine R-Titel (F-17). Die Übersicht der Verwaltung sagt das einmal.

## Release 1.37.0: Konzept 22 Stufe 4 «Übersetzungen» (15. November 2026, veröffentlicht: PR #165 `c8d7dca7`, Tag `v1.37.0`)

Stufe 4 von `docs/planning/22-ersteinrichtung-und-sprachen.md` (Abschnitte 4.1, 4.6, 4.8, 4.9) auf dem
Zweig `claude/k22-stufe4`, gebaut autonom auf Marcos Auftrag vom 15. November 2026. Vertrag **1.37.0**
(Liste `Language` mit 23 Sprachen), keine Migration.

- **20 neue Oberflächensprachen:** fr, es, it, nl, pt-BR, pt-PT, pl, cs, hu, tr, sv, da, nb, fi, ru, uk,
  ja, ko, zh-CN, zh-TW, dazu `de`, `de-DE` und `en`. Web-Texte und Server-Texte (E-Mail, Push) in jeder
  Sprache.
- **Weg der Übersetzung (4.6):** Glossar `docs/i18n/glossar.md`, Stilregeln `docs/i18n/stil/<code>.md`,
  Kontext je Schlüssel (`scripts/i18n/context.ts`), Erstfassung je Sprache, Zweitprüfung durch einen
  anderen Agenten (Glossar, Rückübersetzung von 60 Texten je Sprache, Anrede, Satzzeichen), danach die
  Texte der Stufen 1 bis 3 nachgezogen. Bildprüfung in sieben Sprachen: `docs/perf/22-uebersetzungen.md`.
- **Prüfung:** `task i18n:check` vor jedem Release (alle Sprachen streng), `task i18n:status` listet
  fehlende Texte; in `main` brechen fehlende Texte der 20 Sprachen den Test nicht (4.8).
- **Offen für Marco:** Stichproben in Deutsch (Deutschland) und Englisch (F-15); Weblate (Stufe 5) braucht
  sein Konto.

## Release 1.36.0: Konzept 22 Stufe 3 «Freigabeländer» (15. November 2026, veröffentlicht: PR #164 `c04704e8`, Tag `v1.36.0`, Lauf 43673988407)

Stufe 3 von `docs/planning/22-ersteinrichtung-und-sprachen.md` (Teil C, Abschnitt 4.11) auf dem Zweig
`claude/k22-stufe3`, gebaut autonom auf Marcos Auftrag vom 15. November 2026. Vertrag **1.36.0**,
Migrationen **00062** bis **00064**, eingefrorener Stand `testdata/db/freigabelaender.sql`, ADR **0034**,
Entscheid 6 geändert.

- **Echtes Mindestalter (F-17):** Gespeichert wird das Alter der Freigabe, nicht mehr die gerundete
  FSK-Stufe: PG-13 = 13, R = 17, TV-MA = 17. Das ist strenger als bisher; Profile «ab 12» und «ab 16»
  sehen weniger US-Titel. Die Übersicht sagt das einmal.
- **25 Freigabeländer** mit ihren eigenen Stufen für Profile, Einladungen und Bezeichnungen (F-12). Fehlt
  einem Titel die Freigabe des Landes, gilt die deutsche.
- **Freigaben neu lesen (F-16):** Job `metadata.ratings_reread` einmal nach dem Update und bei jedem
  Wechsel des Freigabelands; von Hand gesetzte, NFO- und gesperrte Freigaben bleiben. Gemessen: lokal
  rund 4 s für 10 000 Titel, beim ersten Lauf mit TMDB rund 9 Minuten für 10 000 Filme und 1000 Serien
  (`docs/perf/22-freigabelaender.md`).
- **Assistent:** Schritt 3 bietet alle Länder mit ihren Stufen an, Schritt 7 die Stufen des gewählten
  Landes.

## Release 1.35.0: Konzept 22 Stufe 2 «Assistent» (15. November 2026, veröffentlicht: PR #163 `6ec1e755`, Tag `v1.35.0`, Lauf 43669536022)

Stufe 2 von `docs/planning/22-ersteinrichtung-und-sprachen.md` (Teil A, Abschnitt 3) auf dem Zweig
`claude/k22-stufe2`, gebaut autonom auf Marcos Auftrag vom 15. November 2026. Vertrag **1.35.0**
(brechend, F-14), keine Migration.

- **Geführter Assistent** in neun Schritten unter `/setup/<schritt>`: Sprache, Konto (mit Name und Farbe
  des ersten Profils), Region, Dienste (TMDB und E-Mail empfohlen, TheTVDB, Fanart.tv, YouTube, Google
  Books, Trakt, Web-Push, Telegram optional, je mit Link zum Beantragen), Wiedergabe (Grafikchip-Wahl,
  Trickplay-Vorgabe), Bibliotheken, Haushalt (weitere Profile mit optionaler PIN), Zugriff, Zusammenfassung
  mit Abschlussseite.
- **Zwei Phasen:** Nur Sprache und Konto sind öffentlich; ab Schritt 3 arbeitet der Eigentümer mit den
  Endpunkten der Verwaltung. Die öffentlichen Prüf-Endpunkte `checkSetupPath`, `checkSetupTmdbKey` und
  `listSetupRoots` sind entfernt (F-14).
- **Abbruch:** Der Fortschritt liegt im Setting `setup_wizard`. Bis zum Abschluss führt jede Anmeldung des
  Eigentümers (Hauptprofil) zurück in den Assistenten (F-11). Fehlt `setup_wizard`, gilt die Einrichtung
  als abgeschlossen; bestehende Installationen sehen den Assistenten nie.
- **Grafikchip:** Der Server probiert beim Start alle drei Hardware-Backends (rund 58 ms,
  `docs/perf/22-assistent.md`). Die Wahl gilt nach einem Neustart und steht auch unter Verwaltung ›
  Integrationen › Server. Vorrang: `--hw`, dann `SLOUCHCAT_HW`, dann die gespeicherte Wahl, dann `auto`.
- **Deutsch (Deutschland)** ist wählbar; Deutsch heisst in der Auswahl jetzt «Deutsch (Schweiz)».

## Release 1.34.0: Konzept 22 Stufe 1 «Sprachgerüst» (15. November 2026, veröffentlicht: PR #162 `a3be15b6`, Tag `v1.34.0`, Lauf 43664635767)

Stufe 1 von `docs/planning/22-ersteinrichtung-und-sprachen.md` (Abschnitte 4.2 bis 4.5, 4.9) auf dem Zweig
`claude/k22-stufe1`, gebaut autonom auf Marcos Auftrag vom 15. November 2026. Vertrag **1.34.0** (F-9 aus
ADR 0018 fällt: die Metadaten-Sprachliste muss kein Deutsch mehr enthalten), Migration **00061** (Neubau
`profiles` ohne `CHECK` auf `language` und `max_rating`), eingefrorener Stand vor der Migration, ADR **0033**.

- **Sprachgerüst:** `web/src/i18n/languages.ts` als einzige Liste der ausgelieferten Sprachen, Laden der
  ganzen Kette (Sprache, bei `de-DE` zusätzlich `de`, immer `en`), Erkennung nach 4.2, Absicherung gegen
  unbekannte Sprachcodes und Altersstufen, Sprachknopf auf `/login`, Pseudo-Sprache `en-XA` für Entwicklung
  und Storybook, `<html dir="ltr">`, Schriftstapel je CJK-Sprache.
- **Zahlen und Daten in Schweizer Format:** Jeder `Intl`-Aufruf nimmt `intlLocale()` (`de` → `de-CH`).
- **Server:** `model.UILanguages` als einzige Prüfstelle, `model.MetadataBase` und Rückfallsprache in
  `visibility.Profile`, Server-Texte als eingebettetes i18next-JSON (`internal/i18n`), Rückfall Englisch.
- **Noch nicht wählbar:** Deutsch (Deutschland). `web/src/locales/de-DE.json` liegt bereit und kommt mit
  Stufe 2 in die Liste.
- **Befunde aus Schritt 0** (ADR 0033): TMDB führt Norwegisch unter `no`; die PWA lädt bei einer neuen
  Serverversion nicht von selbst neu.

## Release 1.33.0: Konzept 21 Stufen 4 bis 6 (15. November 2026, veröffentlicht)

Die Stufen 4 bis 6 von `docs/planning/21-sammlung.md` auf **einem** Zweig `claude/k21-stufen4-6`, **ein** PR
und **ein** Release **1.33.0** (Entscheid vom 14. November 2026, Frage 28), Versionsstellen im selben PR.
Vertrag **1.33.0** (additiv), Migrationen **00058** bis **00060**, eingefrorene Stände
`personenseite.sql`, `meine-medien.sql`, `sammlungen.sql`. PR #160 gemergt (`fb325aa1`), Tag `v1.33.0`
(Release-Lauf 43654228987 grün). CT 190 läuft auf 1.33.0. **Konzept 21 ist damit gebaut**; offen bleiben
KinoCheck (O-6) und die Abnahme auf CT 190.

| Stufe | Inhalt | Migration |
|---|---|---|
| 4 (P-8) | Personenseite: Farbband aus dem Porträt, Porträt 2:3 (15rem), Angaben aus TMDB (Bekannt für, Geboren mit Alter, Geburtsort, Gestorben, «n von m Titeln»), Biografie mit «Mehr lesen» und englischem Ersatz (O-13, O-14); neuer Job `people.details` («Angaben zu Personen und Sammlungen holen»); Porträts in `w300` statt `w185` mit einmaligem Neuladen (O-12) | 00058 |
| 5 (P-9, P-11) | Verwaltungsseite «Meine Medien» (Kuratierung, nach «Startseite»): Platz, Ausblenden getrennt für Seitenleiste und Startseite (O-21), Vorschau; Radio und Sammlungen in der Gruppe «Meine Medien»; Kacheln füllen die Breite, Radio-Kachel mit Favoriten-Logos oder «Sender entdecken» (O-15); neue Bibliothek hinter der letzten Bibliothek (O-20, geändert) | 00059 |
| 6 (P-10) | Sammlungen: Übersicht mit Suche, Grösse (Alle vorgewählt), Sortierung, Stapel-Zeichen und Fortschritt; Reihe auf der Startseite ab 2 Titeln, angefangene zuerst (O-16); Seite als nummerierte Liste mit Jahren, Gesamtdauer, Fortschritt, «Weiterschauen · Teil N», «Alle merken», «Gesehen» für alle Teile (O-19), Beschreibung von TMDB (O-18) | 00060 |

- **Beim ersten Start auf CT 190:** `people.details` fragt TMDB für rund 20 800 Personen ab (etwa 30 Minuten
  oder länger), alle Porträts werden in `w300` neu geladen, danach die Beschreibungen der Sammlungen.
- **Messung:** `docs/perf/21-sammlungen.md` (alle 333 Sammlungen in einer Antwort, 7,4 ms lokal).
- **Offen:** Abnahme auf CT 190 durch Marco (Dragon Ball Z S02 «Intro und Abspann erkennen», erster Lauf
  `people.details`); Messungen dort.

## Release 1.32.0: Konzept 21 Stufen 1 bis 3 (14. November 2026, veröffentlicht: PR #158 `46d41072`, Tag `v1.32.0`, Lauf 43638374958)

Die Stufen 1 bis 3 von `docs/planning/21-sammlung.md` gehen zusammen als **ein** Release **1.32.0**
(Entscheid vom 14. November 2026, Entscheidungsprotokoll Frage 28): Stufe 1 PR #155, Stufe 3 PR #156,
Stufe 2 PR #157 (Merge `51ce8471`), Versionsstellen im Release-PR. Vertrag **1.32.0** (additiv),
Migration **00057**. Die Stufen 4 bis 6 folgen gemeinsam als 1.33.0.

### Stufe 2: Trailerwahl nach Auflösung, weitere Sprachen (PR #157, Merge `51ce8471`)

Stufe 2 von `docs/planning/21-sammlung.md` (Abschnitt 14) auf dem Zweig `claude/k21-stufe2`. Vertrag
**1.32.0** (additiv: `Trailer.size`; die Stufen 1 bis 3 gehen zusammen als Release 1.32.0), Migration
**00057** (`trailers.size`), eingefrorener Stand `testdata/db/trailer-aufloesung.sql`.

| Punkt | Inhalt |
|---|---|
| P-1 | TMDB-Trailer je Sprache nach der Rangfolge aus 2.2 (2160/1080/720 offiziell, dieselben inoffiziell, dann 480 und 360/unbekannt; Gleichstand: der neuere), YouTube `hd` vor `sd`. `trailers.size` speichert die TMDB-Auflösung (`NULL` = unbekannt, O-2), der Reiter «Trailer» der Verwaltung zeigt die Spalte «Auflösung». Einmal beim ersten Start nach dem Update reiht `QueueTrailerRecheckOnce` alle Titel mit `trailer_state = found` und automatischen Trailern ein (Merker `metadata.trailers_rechecked`, O-3): nur TMDB, keine YouTube-Suche, eine Sprache ohne TMDB-Treffer behält ihre automatische Zeile, manuelle bleiben. |
| P-4 | `include_video_language` = Trailersprachen der Bibliothek plus `null` statt fest `de,en,null`; ein Trailer aus dem Land einer Regionsvariante (`pt-BR` → `BR`) geht vor (O-8); ein TMDB-Trailer ohne Sprache füllt als letzter Rang nach YouTube eine Sprache ohne Treffer, ausser das YouTube-Kontingent hat sie blockiert (O-7). YouTube sucht weiter je fehlende Sprache (O-5). |

- **Abnahme auf CT 190 (erst auf Marcos Wort):** nach dem Update laufen rund 4 600 `trailer.find` mit
  `recheck` (je Titel und Sprache eine TMDB-Abfrage, keine YouTube-Suche); danach zeigt der Reiter
  «Trailer» bei TMDB-Trailern die Auflösung. YouTube-Treffer bleiben «unbekannt» (die Data API nennt nur
  `hd`/`sd`).

### Stufe 3: Serienansicht und Besetzung (PR #156, Merge `78f410c0`)

Stufe 3 von `docs/planning/21-sammlung.md` (P-6, P-7, O-11) auf dem Zweig `claude/k21-stufe3-f3e50f`, nur Web,
ohne Vertrag und Migration. Stufe 1 (Server) läuft gleichzeitig auf einem eigenen Zweig.

- **P-6 Staffeln:** Kachelwand über die ganze Breite statt Staffelreihe (`SeasonShelf`, Raster
  `auto-fill` ab `size.poster.md`, Handy ab `size.poster.xs` = 6.5rem). Zuerst zwei Reihen, darunter «Alle N Staffeln
  anzeigen» / «Weniger anzeigen» (`aria-expanded`); die gewählte Staffel steht immer in der Wand (an
  Stelle der letzten Kachel, `foldedSeasons`). Der Bleistift erscheint nur mit Zeiger oder Fokus
  (`PosterCard toolOnHover`); Bildschirme ohne Hover zeigen ihn immer, wie den Merken-Knopf.
- **P-6 Folgen:** kompakte Liste über die ganze Breite (`EpisodeListItem` neu, `.season` ohne
  `max-width: 64rem`): Nummer, Titel mit «Als Nächstes»/«Weiterschauen», einzeiliger Text ab 700 px,
  Dauer, Haken. Die Zeile ist ein Knopf, der die Folge aufklappt (Standbild mit Fortschritt, Code,
  längerer Text, «Abspielen»/«Weiterschauen», «Details», «Herunterladen»); eine Zeile offen, die
  `nextUp`-Folge beim Öffnen. Gilt auch auf der Staffelseite.
- **O-11:** ↓ aus der Wand landet in der Folgenliste (bei vielen Staffeln über «Alle N Staffeln
  anzeigen»), Enter klappt auf und setzt den Fokus auf «Abspielen», das zweite Enter spielt; ein
  Klick mit der Maus klappt auf und zu. Escape oder Backspace (Zurück-Taste der Fernbedienung)
  klappen eine offene Zeile zu, bevor sie die Seite verlassen.
- **Abweichungen zur Prüfung durch Marco:** Bei mehr als zwei Reihen Staffeln liegt «Alle N Staffeln
  anzeigen» zwischen Wand und Liste; ↓ hält dort einmal an. Auf Bildschirmen ohne Hover (Handy, TV)
  ist der Bleistift immer sichtbar, sonst wäre er dort nicht erreichbar.
- **P-7 Besetzung:** `CastCard` im Hochformat 2:3 (9.5rem, Handy 7rem, neue Tokens
  `size.portrait.md/sm`, `RowList variant="people"`), Ecken `radius.lg`, Ausschnitt `center 20%`, Name
  und höchstens zwei Zeilen Rolle linksbündig; ohne Bild die Initiale auf 2:3. Film, Serie, Folge und
  Suche; `Avatar` bleibt für Profile (die Personenseite folgt mit P-8 in Stufe 4).
- **Offen:** PR, `task ci`, Abnahme durch Marco nach dem Release.

### Stufe 1: Segmente, abgewiesene Schlüssel, YouTube-Tageslimit (PR #155, Merge `8b0e69b4`)

Stufe 1 von `docs/planning/21-sammlung.md` (Abschnitt 14) auf dem Zweig `claude/k21-stufe1`. Vertrag
**1.32.0** (additiv), keine Migration. Gemergt.

| Punkt | Inhalt |
|---|---|
| P-5 | `segments.detect`: ein Fingerprint mit mehr Werten als `length/Step` + Toleranz gilt als fehlend (Anfang und Ende einzeln, WARN mit `media_file_id`, `item_id`, erwarteter und tatsächlicher Wertezahl); jeder Abschnitt wird vor `InsertSegment` geprüft, ein Ende nach der Dateidauer gekürzt, ein leerer Abschnitt verworfen. Eine kaputte Folge lässt die Staffel nicht mehr scheitern. |
| P-2 | Abgewiesener TMDB- oder TVDB-Schlüssel: kein Wiederholen, kein Neu-Einreihen (im Speicher je Anbieter und Schlüssel), Fehlertext nennt den Anbieter; ein neuer Schlüssel wird beim Speichern gespeichert und dann geprüft (`keys.<p>.rejected`), die Verwaltung zeigt «abgewiesen» und in der Übersicht «TVDB-Schlüssel abgewiesen» (`DashboardAttention.rejectedKeys`); einmalig beim Start werden die alten Fehlschläge mit `key invalid` gelöscht (O-4). |
| P-3 | YouTube-429 mit Tageslimit = Kontingent leer (Titel bleibt wartend), kein Wiederholen bei 429, höchstens 100 Suchen pro Tag, Zähler setzt um 08:00 UTC zurück. |

- **Abnahme auf CT 190 (erst auf Marcos Wort):** Job «Intro und Abspann erkennen» für Dragon Ball Z · S02
  (Staffel `01M73QMZJGZ298BJMRNJ0KPBN9`) erneut starten; erwartet Staffel `done`, 34 Folgen mit
  Segmenten, WARN für S02E11 (`01M73QMZK49DXATATX0ESS7325`).
- **Parallel:** Stufe 3 (Serienansicht, Besetzung) auf eigenem Zweig.

## Release 1.31.0: Konzept 20, Bedienung, Löschen und «Gesehen» (12. November 2026)

Alle fünf Stufen von `docs/planning/20-bedienung-und-gesehen.md` sind auf dem Zweig `claude/k20-bau` gebaut,
auf Marcos Wunsch als **ein** Pull Request (#153) und **ein** Release **1.31.0**, Versionsstellen im selben PR. Vertrag **1.31.0** (brechend: die
Favoriten-Operationen fallen weg), Migrationen **00053** bis **00056**, ADR **0032**. Marcos Antworten zu O-1
bis O-14 und zwei Nachfragen aus dem Review stehen im Entscheidungsprotokoll (Frage 27, Zeilen vom
12. November 2026).

| Stufe | Inhalt | Vertrag / Migration |
|---|---|---|
| 1 | Staffelreihe mit festen Pfeilen und Ziehen, Bleistift auf Staffelcovern, Klick auf die Folge spielt (Nachfrage «weiter oder von vorn»), Band für den Bibliotheks-Entwurf (Ursache P-11 nachgestellt), «Einstellungen» statt «Meine Wiedergabe» | – |
| 2 | Haken «gesehen» als Knopf in drei Zuständen, `progress.watched_at`, `setItemWatched`, Seite «Gesehen» (`listWatched`), «Gehört» bei Hörbüchern und Podcasts | additiv / 00053 |
| 3 | Favorit weg, die Merkliste meldet neue Folgen und lädt Podcasts (`watchlist.follow_since`); Reihentitel führen zur Liste (`listHomeRow`), Seite «Sammlungen» (`listVisibleCollections`), Bleistift auf allen Listen | brechend / 00054 |
| 4 | Jobs: alle erneut versuchen, alle löschen, alle Fehlschläge seitenweise; Duplikate mit ganzem Pfad; Schlüssel der Anbieter als sechs Karten mit «Prüfen» (`checkProviderKey`, Google Books dabei); Kontinent-Kacheln (`DisclosureTile`) | additiv / – |
| 5 | Bibliothek löschen (nie eine Datei, Sicherung vorher), Titel löschen «nur aus Slouchcat» (`items.removed_at`, «Wartung › Entfernte Titel») oder «auch die Dateien» (nur in schreibbar eingebundenen Ordnern, ADR 0032) | additiv / 00055, 00056 |

- **Reviews:** je Stufe ein Code-Review, für Stufe 5 zusätzlich zwei Sicherheits-Reviews; alle Befunde
  behoben, letzte Prüfung APPROVE.
- **Messungen** (`docs/perf/20-bedienung.md`, lokal): M-1 Bibliothek mit 10 000 Titeln löschen 2,8 s (Filme)
  und 3,3 s (Serien) dank neuer Indizes in 00055; auf CT 190 bei der Abnahme 9,5 s (304 Titel) und 27 s (31 641 Titel), davon rund 9 s Sicherung, darum seither als Hintergrundjob `library.delete` (00056 `libraries.deleting_at`, die Bibliothek verschwindet sofort); M-2 `listWatched` mit 5000
  gesehenen Folgen p95 51 ms; M-3 `listHomeRow` p95 höchstens 44 ms. **Auf CT 190 nicht gemessen.**
- **CT 190:** läuft auf `k20s5-5d5b2ea` (Migrationen 00053 bis 00055 gelaufen). Der Testordner
  `/srv/media/k20-loeschtest` ist über `compose.k20test.yaml` als `/media/k20-loeschtest` schreibbar
  eingebunden; alle anderen Medien bleiben nur lesbar. 
- **Bleistift-Editor:** «Löschen …» steht im Kopf des Editors (neben «In der Verwaltung öffnen»), nicht unten links wie in 10.2, weil der Dialog keinen Fussbereich hat.
- **Offen:** Abnahme auf CT 190 durch Marco (Bibliothek auf dem Testordner anlegen, Dateien löschen);
  danach `compose.k20test.yaml` wieder aus `COMPOSE_FILE` nehmen. Messungen M-1 bis M-3 auf CT 190.
  Versionsstellen und Tag für das Release.

## Release 1.30.1: Podcasts-Liste der Verwaltung schneller (12. November 2026)

Nach dem Update auf 1.30.0 blieb die Feedliste der Seite «Podcasts» (`/admin` › Bibliothek › Podcasts) minutenlang
leer: `GET /api/v1/admin/podcasts` brauchte auf CT 190 201 bis 223 s. Drei Abfragen (`PodcastList`,
`PodcastDownloadStats`, `PodcastNewestRoots`) liefen mit `missing_since IS NULL` über den Index
`media_files_missing` und lasen je Podcast jede vorhandene Datei des Servers. Migration **00052** macht den Index
partiell (`WHERE missing_since IS NOT NULL`); alle Abfragen der Liste zusammen 188 s → 2,6 s auf CT 190 (gleicher
Plan, nur lesend gemessen). Ohne Vertragsänderung. Messung in `docs/perf/podcasts-liste.md`, Plantest
`TestPodcastListQueriesReachFilesThroughEpisodes`. PR #150 (Merge `f78e9f78`), Versionsstellen im eigenen PR,
veröffentlicht als Patch **1.30.1** (Vertrag bleibt 1.30.0). Die Zeit des Endpunkts mit dem neuen Image misst Marco
nach dem Update per Updater (Log `duration_ms`).

## Konzept 19 abgeschlossen (12. November 2026)

Alle Teile von `docs/planning/19-podcasts-und-radio.md` sind gebaut und veröffentlicht:

| Release | Inhalt | Migration |
|---|---|---|
| 1.23.2 | Teil E: Lautstärke | – |
| 1.23.3 | Teil C: quadratische Cover | – |
| 1.24.0 | D1: Bleistift für Hörbücher | 00044 |
| 1.25.0 | D2: Reihen | 00045 |
| 1.26.0 | D3: Quellen für Hörbücher | 00046 |
| 1.28.0 | A1 (nie einzeln veröffentlichte Fassung 1.27.0), B1, Episoden ohne eigenes Cover (PR #143), Ordner-Browser (PR #142), Trickplay-Start (PR #144), Podcast-Paarung (PR #145) | 00047, 00048, 00049 |
| 1.28.1 | Bildspeicher verkleinert (PR #146) | – |
| 1.29.0 | A2: neue Podcasts-Seite (PR #147) | – |
| 1.30.0 | B2: Mehr Angaben aus Wikidata (PR #148) | 00051 (00050 bleibt frei) |

- **CT 190:** läuft auf 1.28.1 (Platte nach dem Aufräumen 22 von 64 GB). 1.29.0 und 1.30.0 hebt Marco
  per Updater.
- **Offen, ausserhalb des Konzepts:**
  - Der e2e-Test `web/e2e/hdr.spec.ts` liegt auf den CI-Runnern weiter knapp an der 5-s-Grenze (zuletzt
    5321 und 5111 ms auf `d461b4c4`, Wiederholung grün). PR #144 spart rund 5 %; mehr bräuchte einen
    Entscheid zum ersten Segment.
  - Bilder weich gelöschter Titel bleiben liegen (CT 190: rund 5 GB, vor allem die frühere Bibliothek
    «Serien»), bis die Titel endgültig gelöscht werden.
  - Verheiratete Datei-Episoden bleiben als weich gelöschte Zeilen stehen (CT 190: 32'265); drei
    doppelte Dateien an einer Feed-Episode bleiben, bis jemand sie trennt (PR #145).

## Stufe B2 (11. November 2026): Mehr Angaben aus Wikidata (Konzept 19 Teil B)

Vertrag **1.30.0** (additiv), Migration **00051**, Zweig `claude/k19-b2-wikidata-3e9d2e` ab `main` `8c4fe29a`
(B1 PR #140 und Podcast-Episoden ohne Cover PR #143 gemergt), danach `main` `542cd863` mit dem Bildspeicher 1.28.1
(PR #146, ohne Migration: 00050 bleibt frei) hineingemergt. Nach `docs/planning/19-podcasts-und-radio.md` B7.1,
B7.3, B7.4 Punkt 2, B9.3 und PB-14. Messung auf dem echten Katalog von CT 190 in `docs/perf/19-radio.md` Abschnitt 5,
Entscheide beim Bau im Protokoll (11. November 2026).

- **Auftrag `radio.wikidata.sync`:** wöchentlich (Fenster 06:30 bis 08:30), nach «Übernehmen» mit neuen Sendern,
  wenn der letzte Lauf über 24 Stunden her ist, und beim Einschalten der Einstellung; Priorität 4, Pool `general`.
  Eine SPARQL-Abfrage (CSV, rund 2 MB, 19'229 Sender) plus eine kleine für die Bezeichnungen der Eigentümer, über
  den Netzwächter des Radios, Drossel ein Abruf je Sekunde, 2 Minuten je Abruf, Antwort höchstens 20 MB, User-Agent
  ohne Kontaktdaten, bis 75 s Wartezeit auf den Kopf der Antwort. Gespeichert wird nur, was zu einem Sender im
  Angebot passt. Eine Antwort mit weniger als 5'000 Sendern gilt als Störung und lässt die Treffer stehen.
- **Abgleich** über die Webseite: zuerst die ganze Adresse, sonst der Host, ausser Plattformen mit über 100
  Senderadressen (`zeno.fm`, `laut.fm`, …); mehrdeutig zählt nicht. Schweiz auf CT 190: 106 von 502 Sendern, 47 mit
  einem Eigentümer, 78 mit Gründung.
- **Eigentümer als Anbieter** (B7.4 Punkt 2): bei einem eindeutigen Treffer mit einem Eigentümer zeigt `provider`
  in Verwaltung und App den Eigentümer in der ersten Metadatensprache des Servers, sonst Englisch («Schweiz ·
  Schweizer Radio und Fernsehen»); ohne Treffer bleibt die Domain des Streams. Der Filter «Anbieter» nimmt den Namen.
- **Verwaltung:** Im Reiter «Sender» heisst der Knopf «Angaben»: jede Angabe mit Herkunft (Katalog, eigener Sender,
  von Hand, Stream, Webseite, Wikidata), Eigentümer, Gründung und Wikidata-Kennung, darunter die Streams. In den
  Einstellungen «Wikidata verwenden» (ab Werk an); aus vergisst alle Treffer sofort.
- **Aufräumen:** Verlässt ein Sender das Angebot, geht sein Treffer mit (wie das Logo).
- **Tests:** PB-14 in Go (`TestWikidataMatchesTheOffer`, `TestWikidataSettingOff`, `TestWikidataQueue`,
  `TestWikidataLeavesWithTheOffer`, `TestWikidataNetworkRules`, `TestWikidataMatchRules`) gegen die Fixture
  `testdata/radio/wikidata.csv`, Migration und eingefrorener Stand `radio-wikidata.sql`, Vitest für «Angaben» und den
  Schalter, e2e-Tastaturtest «Angaben» (der e2e-Radioserver beantwortet `/sparql`).
- Versionsstellen auf 1.30.0.
- **Offen:** Abnahme auf CT 190, Merge und Tag `v1.30.0` auf Marcos Wort. `main` `75820890` mit Stufe A2 (1.29.0,
  PR #147) ist hineingemergt, der generierte Code neu erzeugt.

## Stufe A2 (11. November 2026): Neue Podcasts-Seite (Konzept 19 Teil A): Pull Request

Vertrag **1.29.0** (additiv), keine Migration, Zweig `claude/k19-a2-podcasts-seite-f22ede` ab `main` `8c4fe29a`. Nach
`docs/planning/19-podcasts-und-radio.md` Abschnitte 11, 12 und 16; Entscheide beim Bau im Protokoll (11. November 2026).

- **Liste mit Covern** (Variante A): je Podcast Cover, Titel, Autor, «Speichert» oder «Nur Link» (mit «eigene
  Einstellung»), Folgen mit Balken des gespeicherten Anteils, Speicher, neueste Folge, Zustand (Wird abgerufen, Lädt n,
  Feed-Fehler, Nicht speicherbar, Aktuell) und der Link zur Seite des Podcasts; darüber Filter (Alle, Speichert, Nur
  Link, Lädt, Fehler) mit Zahlen, Suche über Titel und Autor, Sortierung; Zahlenleiste unter dem Titel. Ausklapp und
  Bänder aus Stufe 1 bleiben.
- **Abschnitt «Downloads»:** Warteschlange aller Podcast-Bibliotheken (`listPodcastDownloads`), alle 3 Sekunden
  nachgefragt, solange sie etwas hält; «Anhalten»/«Fortsetzen» pausiert die Jobart `podcast.download`, «Abbrechen» je
  Folge (`cancelPodcastDownload`).
- **Seite «Podcast»** (`/admin/podcasts/<id>`, `getPodcast`): Cover, Zahlen, eigene Einstellung mit «Fehlende
  nachladen», Feed und letzter Abruf, «Jetzt abrufen»; Folgenliste (`listAdminPodcastEpisodes`) in den Ansichten Alle,
  Gespeichert, Ohne Datei (`?tab=`), je Folge der Zustand des Servers (Gespeichert, Nur Link, Wartet, Lädt,
  Fehlgeschlagen mit nächstem Versuch, Entfernt, Unklar) und «Laden», «Erneut» oder «Abbrechen».
- **Cover:** `SquareCover` in `web/src/ui` mit Storybook-Aufnahmen; `AdminPodcast.coverUrl` über `getAdminItemImage`.
- **Tests:** Go `TestPodcastEpisodeList`, `TestPodcastDownloadQueueAndCancel`, Vertrag in `TestContractPodcastDownloads`
  und im Register; Vitest Liste (`listView.test.ts`, `PodcastsPage.test.tsx`) und Initialen; e2e-Tastaturtest
  `admin-podcast-page.spec.ts` (P-12), angepasst `admin-podcasts.spec.ts` und `podcast.spec.ts`.
- **Schritt 0** (eigener PR #145, in `main`): Die Episoden-Flut auf CT 190 war der erste Scan nach dem
  Wiedereintragen der Podcast-Wurzel samt Verheiraten, kein Fehler aus A1; behoben ist ein Wettlauf paralleler Sonden
  (zwei Dateien an einer Feed-Episode). Messwerte in `docs/perf/19-podcasts.md` Abschnitt 8.
- **Offen:** Weich gelöschte Datei-Episoden nach dem Verheiraten bleiben als Zeilen stehen (CT 190: 32'265); der
  Ordnerpfad eines Podcasts steht nicht auf seiner Seite (Vertrag kennt nur `rootId`).
- Versionsstellen auf 1.29.0.

## Bildspeicher verkleinert (11. November 2026): Pull Request, Patch 1.28.1

Vertrag bleibt **1.28.0**, keine Migration, Zweig `claude/bildspeicher-be1b39` ab `main` `8c4fe29a`. Anlass: Auf CT 190
war die Platte voll, `cache/images` belegte 55 GB, davon 25,6 GB die Folgenbilder von «Serien2» (18 552 Episoden, je
7 Dateien). Entscheid im Protokoll (11. November 2026).

- **Folgenbild:** nur noch w780 und w1280 (JPEG und WebP), kein w1920, kein w3840. Die App fragt nichts Breiteres an
  (Folgenkarten, Player, Standbild der Folgenseite: w780; Hintergrund der Folgenseite: `srcset` mit 780w und 1280w).
- **Nie hochskaliert:** Für jede Bildart entstehen nur Grössen bis zur Breite des Originals; die nächstgrössere behält
  die Breite des Originals. Die Bildroute beantwortet eine fehlende bekannte Grösse mit der breitesten gespeicherten.
- **Original:** wird nach dem Ableiten gelöscht, ausser beim hochgeladenen Bild und bei gesperrten Bildarten.
- **Bestand:** Ein einmaliger Lauf beim ersten Start (`metadata.image_sizes_trimmed`) löscht die überzähligen Grössen und
  Originale samt Zeilen, ohne Download und ohne ffmpeg.
- **Hart gelöschte Titel:** Zusammenführen und Relink löschen den Bildordner sofort, der stündliche `library.sweep`
  räumt jeden Ordner ohne Titel ab. Ordner, auf die verschobene Bildzeilen zeigen, und `images/radio/` bleiben.
- **Erwartete Ersparnis auf CT 190:** rund 18 GB bei den Folgenbildern (Schätzung über die Pixelfläche), dazu die
  Originale der übrigen Titel (nicht gemessen). `image.fetch` kann nach dem Update wieder laufen.

## Ordner-Browser unter NAS-Last (11. November 2026, Zweig `claude/browse-unter-last`)

Kein Vertragswechsel, keine Migration. Auf CT 190 brauchte `POST /admin/fs/browse` je Ebene 1,4 bis 2,4 s und gab
beim Podcast-Ordner (102 Unterordner) nach 4,45 s mit 503 `path_unreachable` auf; `GET /admin/libraries` brauchte
1,8 s. Gemessen nur lesend auf CT 190 (Python nach dem Muster von `os.Root`, DB mit `?mode=ro`):

- **`paths.LstatAll`** öffnete über `os.Root` für jeden Namen alle Ordner von `rel` neu; auf NFS ist jedes Öffnen ein
  GETATTR. Podcast-Ordner: 424 GETATTR, 0,65 bis 0,82 s bei 16 % IO-Druck, über dem Watchdog von 3 s bei 70 %. Jetzt
  ein Deskriptor für `rel` und ein `fstatat` je Name: 4 GETATTR, 6 bis 16 ms. Watchdog bleibt 3 s.
- **`admin.BrowseRoots`** lief vor jeder Ordnerliste über `library.Service.List` mit allen Zählungen (die 1,4 bis
  2,4 s je Klick). Jetzt `library.Service.ListRoots`: Bibliotheken und Wurzeln ohne Zählungen, zwei Abfragen.
- **`CountLibraryMediaFiles`** nahm für `missing_since IS NULL` den Index `media_files_missing` und las die Zeile
  jeder vorhandenen Datei des Servers: 170 bis 225 ms je Bibliothek, 1,35 s für sieben. Jetzt alle Dateien über den
  Index auf `root_id` minus die fehlenden: 23 ms für sieben, gleiche Zahlen.
- Die Abfrage alle 7 s ist `SCAN_POLL_MS` (5 s) plus Antwortzeit, solange eine Bibliothek scannt (Podcast stand seit
  12:12 auf `running`); sie bleibt.
- **CT 190:** als `browse-e026722` (PR #142 auf PR #141) gemessen: Podcast-Ordner 186 ms beim ersten Aufruf,
  34 ms danach (vorher 503 nach 4,45 s); `/media/nas` 23 ms; `GET /admin/libraries` 0,7 bis 0,8 s (vorher 1,8 bis 2,2 s).

## Podcast-Episoden ohne eigenes Cover (11. November 2026): Pull Request

Migration **00049**, Vertrag bleibt (nur eine Beschreibung in `api/openapi.yaml`), Zweig
`claude/podcast-ohne-episodencover` ab `main` `f2314dda`, nachgezogen auf `main` `b8e485a0`. Marcos Entscheid vom 11. November 2026 (Protokoll): Podcast-
Episoden haben kein eigenes Cover, nur der Podcast hat eins. Anlass: Auf CT 190 war die Platte voll, und 12 842
Episoden hatten je 7 Bilddateien, allein die Originale belegten 7,7 GB.

- **Keine Episodenbilder mehr:** Der Feed-Abruf ignoriert `itunes:image` eines Eintrags. `image.fetch` kennt für
  `podcast_episode` keine Bildart. Der Ordner-Scanner gab Episoden nie ein Cover, das prüft jetzt ein Test.
- **Anzeige:** Jede Episode zeigt in Listen, Detail, Bildroute, Streamübersicht und Statistik das Cover ihres Podcasts.
  Eine Bildzeile der Episode selbst wird nie ausgeliefert. Schon offline geladene Episoden behalten ihr gespeichertes Bild.
- **Aufräumen:** Die Migration leert `cover_url` und `cover_path`, löscht `images`, `item_images` und
  `item_local_images` der Episoden, das Schloss `poster` und die wartenden `image.fetch`-Aufträge. Die Dateien unter
  `cache/images/<Episoden-ID>/` löscht der Server einmal beim ersten Start danach (`metadata.episode_images_purged`).
- **Reihenfolge:** 00049 folgt auf 00047 (PR #141) und 00048 (PR #140), beide seit dem 11. November 2026 in `main`;
  Teil B Stufe 2 rückt auf 00050.
- **Erledigt mit 1.28.1:** Bildordner hart gelöschter Titel räumt der Server ab (Abschnitt «Bildspeicher verkleinert»).

## Stufe B1 (11. November 2026): Radio-Angebot statt ganzer Katalog (Konzept 19 Teil B)

Vertrag **1.28.0** (brechend für die Verwaltung, additiv für die App), Migration **00048**, Zweig
`claude/k19-b-radio-691fb4` ab `main` `f2314dda` (Release 1.26.0), danach `main` mit Teil A Stufe 1 (PR #141, 1.27.0,
00047) hineingemergt. Nach `docs/planning/19-podcasts-und-radio.md` B4 bis B13, ADR 0030 und der Messung B0
(`docs/perf/19-radio.md`). Entscheide beim Bau im Protokoll (11. November 2026).

- **Angebot:** Die App zeigt nur gewählte Länder («Alle» oder «Nur markierte»), Ausnahmen je Sender und eigene Sender.
  Ausserhalb des Angebots antworten Station, Hören, Titelangaben, Bild und «Favorit setzen» mit 404; Favoriten bleiben
  gespeichert. Das Angebot liegt als Momentaufnahme im Speicher (`radio/offer.go`), ohne Lesen von `radio_config` je
  Anfrage. Neu `getRadioOffer`, `previewRadioOffer`, `applyRadioOffer` (Schritte mit Version, 409 `offer_conflict`);
  Vorschau über 55'000 Sender rund 4 ms (`BenchmarkOfferPreview`).
- **Nach dem Update leer** (OB-2): Der erste Start demarkiert ausgeblendete Sender, leitet die Filterwerte aller Sender
  aus der Regeldatei neu ab und setzt den Anbieter; die frühere Ländereinstellung wird nicht übernommen.
- **Keine Zuordnung von Hand:** Reiter «Einordnung», `getRadioTagRules`/`setRadioTagRules`, Filterfelder im Editor
  und beim Anlegen, `hidden`, `countries` und `hideBroken` in den Einstellungen sind weg; Migration 00048 löscht
  Regeln, Handwerte und Filterschlösser.
- **Logos** nur für Sender im Angebot: nach «Übernehmen» (im Hintergrund), nach dem Abgleich für neu ins Angebot
  gekommene Sender, Favoriten und Empfohlene; Drossel 4 je Sekunde, ein Auftrag je Host, Zeitgrenze 20 s je Abruf
  (Befund B0: eine Webseite als endloser Ereignis-Stream hielt den Auftrag fest), gestreute Wartezeit bei belegtem
  Host. Gespeichert werden WebP in 96, 256 und 512 Pixeln und PNG nur in 96 Pixeln (grössere PNG bei Bedarf aus dem
  WebP; Schweiz 25 statt 158 KB je Logo). Ein Sender hat ein Logo nur, solange er im Angebot ist: verlässt er es,
  gehen Dateien und Zustand (eigene Uploads bleiben); der erste Start nach dem Update räumt alle früher geholten Logos
  weg. Der Abgleich räumt Bilder gelöschter Sender weg.
- **Anbieter** (`provider`) aus der Domain des besten Streams, in der Verwaltung und in der App («Schweiz ·
  srg-ssr.ch»).
- **Verwaltung:** Reiter Übersicht, **Angebot** (Länder über Suche und sechs Kontinente, Senderliste je Land mit
  Haken, «Alle markieren», «Gezeigte …», Zusammenfassung, Übernehmen und Verwerfen unten), **Sender** (Angebot oder
  ganzer Katalog, Filter Land, Anbieter, Zustand, «Nicht erreichbare entfernen» mit «Rückgängig», «Aus dem Angebot
  nehmen»), Eigene Sender, Einstellungen; Kachel «Im Angebot».
- **Radioseite:** `effectiveCountry` (Standardland ausserhalb des Angebots: ohne Landfilter, Reihe «Beliebt»),
  `offerEmpty` («Noch keine Sender ausgewählt»).
- **Tests:** PB-1 bis PB-13 in Go (`TestRadioOfferKeepsOnlyTheChosenCountry`, `TestOfferSyncFollowsTheModes`,
  `TestOfferMatchingSteps`, `TestOfferApplyQueuesLogosOfNewStations`, `TestLogoJobsOneAtATimePerHost`,
  `TestFirstStartPreparesTheOffer`, `TestOfferDemarkUnreachable`, `TestPreferencesOutsideTheOffer`,
  `TestOfferConflictKeepsBothDrafts`, `TestStationLeavingTheOfferEndsListening`, `TestRadioContractDropsTheTagRules`,
  `TestLogoChainEndlessHomepage`), Migration und eingefrorener Stand `radio-angebot.sql`, Vitest für «Angebot»,
  «Sender» und die Radioseite, e2e-Tastaturtests für «Angebot» (PB-10) und «Sender».
- Versionsstellen auf 1.28.0.
- **Offen:** Abnahme auf CT 190, Merge und Tag `v1.28.0` auf Marcos Wort. Nach dem
  Update wählt Marco auf CT 190 die Länder im Reiter «Angebot»; bis dahin zeigt die Radioseite keinen Sender.

## Release 1.27.0 (11. November 2026, nie einzeln veröffentlicht, Teil von 1.28.0): Podcast-Folgen als Datei speichern (Konzept 19 Teil A Stufen A0 und A1)

Vertrag **1.27.0** (additiv), Migration **00047**, Zweig `claude/k19-a-podcasts-2dabf0` ab `main` `f2314dda`
(Release 1.26.0, PR #139). Nach `docs/planning/19-podcasts-und-radio.md` Teil A (Abschnitte 5 bis 16), ADR 0029 und
der Messung M-1 (`docs/perf/19-podcasts.md`). Teil B Stufe 1 (Radio-Angebot) baut parallel mit 1.28.0 und 00048.
Entscheide beim Bau im Protokoll (Nachtrag zu Frage 26, 11. November 2026).

- **Stufe A0:** Audiobookshelfs `sanitizeFilename` nachgelesen, M-1 auf CT 190 nur lesend: 89,9 % der Feed-Episoden
  haben genau eine Datei nach Schlüssel, 1,9 % mehrere, 7,3 % keine (1'731 Folgen, rund 69 GB); 21 Enclosure-Hosts,
  die Hälfte der Folgen hinter einem. **CT 190 hat zur Zeit keinen Podcast-Ordner eingetragen.** ADR 0029:
  Dateinamen nach Audiobookshelfs Regel, Schlüssel der Riegel auch aus dem gekürzten Namen.
- **Speichern:** Einstellung «Neue Folgen» je Podcast-Bibliothek (`save`/`link`, ab Werk `link`; Umfang `new`,
  `last_n` mit N 1 bis 100, `all`; Ordner für neue Abos; Gleichzeitig laden 1 bis 5), je Podcast abweichend
  (`podcast_settings`); die wirksame Einstellung rechnet eine gemeinsame SQL-Abfrage. Haken
  `metadata.WithPodcastFetched` meldet die neuen Folgen eines Abrufs; Planer `podcast.sync` und Zeitplan
  `podcast.sync_all` (6 h) reihen `podcast.download` ein (Pool `podcast` mit fünf Arbeitern, Zähler je Bibliothek und
  je Host vor Weiterleitungen). Laden mit Wiederaufnahme über das neue Paket `internal/fetch` (aus `offline`
  herausgelöst), Sonde vor dem Eintragen, Tags mit ffmpeg ohne Umkodieren (Titel, Album, Interpret, Datum; über
  einen eigenen Ordner im Cache und `os.Root`), Eintragen per hartem Link unter der Scan-Sperre an der
  Feed-Episode. Ordnerprüfung (Dateisystemtyp, bekannter Ordner, Schreibtest mit hartem Link, Rechte), drei Riegel
  gegen doppelte Dateien, Fehlschläge in `podcast_download_failures` (Code ohne Adresse), Aufräumen alter
  `.slouchcat-*` im Sweep. Slouchcat löscht und überschreibt im Podcast-Ordner nichts.
- **Vertrag:** `Library.podcastDownloads`, `Library.podcastFolder`, `AdminPodcast` erweitert (Einstellung,
  `effective*`, `storedBytes`, `downloads`, `unclearEpisodeCount`, `savable`, `latestEpisodeAt`), `updatePodcast`,
  `downloadPodcastEpisodes`, `estimatePodcastDownloads`, `createPodcast.loadEpisodes`, Pool `podcast`; Fehlercodes
  `root_not_writable`, `root_required`.
- **Oberfläche:** Band «Neue Folgen» zuoberst auf «Podcasts» mit Ordnerprüfung, Schätzung und Bestätigung vor allem,
  was nachlädt; im Ausklapp die Wahl je Podcast und «Fehlende nachladen»; Spalte «Gespeichert»; «Feed abonnieren»
  fragt in einer nachladenden Bibliothek «Abonnieren und laden» oder «Nur abonnieren».
- **Betrieb:** freiwillige Zusatzdatei `deploy/compose.podcasts.yaml` (`PODCAST_DIR`, `PODCAST_TARGET`), Abschnitt
  «Podcast-Folgen speichern» in `docs/INSTALLATION.md`. Versionsstellen auf 1.27.0.
- **Tests:** P-1 bis P-11 und P-14 bis P-19 in Go (`library`, `metadata`, `transcode`, `fetch`, `admin`, `api`),
  P-6 und P-13 in Vitest, P-12 und P-13 in `web/e2e/admin-podcasts.spec.ts`; Migration und eingefrorener Stand
  `testdata/db/podcasts-speichern.sql`; Vertragstests und Register. Nach dem Code-Review (REVISE, 6 Major, alle
  behoben mit Tests, die vorher rot waren) und der Verifikation (APPROVE, Lücken behoben). `task ci` grün auf
  `85fdb517`; auf `84887b02` ein Ausreisser in `library.spec.ts` PC-1 (Teil C, einzeln 16 von 16 grün).
- **Nicht in A1** (Stufe A2): Liste mit Covern, Seite «Podcast» mit Folgenliste, Abschnitt «Downloads».
- **Offen:** P-1 im echten Betrieb bei der Abnahme auf CT 190 (schreibbarer Mount, Podcast-Ordner wieder
  eintragen); Merge und Tag `v1.27.0` auf Marcos Wort.

## Release 1.26.0 (10. November 2026): Quellen für Hörbücher (Konzept 19 Stufe D3)

Vertrag **1.26.0** (additiv), Migration **00046**, Zweig `claude/k19-d3-quellen-1477b8` ab `main` `ee06058b`
(Release 1.25.0, PR #138). Nach `docs/planning/19-podcasts-und-radio.md` D5.2, D5.3 und D6, ADR 0031 und der Messung
D0 (`docs/perf/19-hoerbuecher.md`); die Nummern der übrigen Teile rücken nach (Teil A 1.27.0/1.28.0/00047, Teil B
1.29.0/1.30.0/00048/00049). Entscheide beim Bau und nach dem Review im Protokoll (10. November 2026).

- **Quellen:** `metadata.BookProvider` mit `audible` (Katalog `api.audible.<region>` und Audnexus), `dnb` (SRU,
  MARC21), `applebooks` (iTunes, `ch`), `openlibrary`, `googlebooks` (nur mit Schlüssel aus
  `SLOUCHCAT_GOOGLEBOOKS_API_KEY` oder von der Seite «Quellen», verschlüsselt gespeichert; Marcos Entscheid). Füller
  je Ordner nach `local`; Vorgabe `local, audible, dnb, applebooks` für neue und bestehende Hörbuch-Ordner. Drossel
  je Host (Audible und DNB 1/s, Audnexus 60/min, Apple 20/min, Open Library und Google 1/s), Antwort höchstens 5 MB,
  Suchergebnisse 7 Tage im Speicher, Audnexus-Adresse über den Netzwächter (Heimnetz nur für ihren eigenen Host).
  Schutz: drei Antworten 403, 429 oder HTML je Host pausieren die Quelle 6 Stunden.
- **Automatisch zuordnen** (ab Werk «Alle ohne Zuordnung»): nach der Prüfung aller Teile, Quellen nacheinander bis
  `matched`; Kennung zuerst (ASIN mit Regionswechsel `.com`, `.co.uk`, Audnexus ohne Region; ISBN); sonst Titel und
  erster Autor mit bereinigtem Zweitversuch. «Eindeutig» erst nach der Länge (Toleranz ab Werk 3 %, gleiche Aufnahme
  ±1 Minute zählt als eine); Quellen ohne Länge ordnen nie automatisch zu. Zustände `matched`, `review` (drei beste
  Kandidaten), `none`, `error` (nichts geschrieben, neuer Versuch frühestens nach 6 Stunden). Füllt nur leere Felder
  ohne Schloss, Herkunft = Quelle, Anbieter-Cover als Kandidat (Titelbild nur ohne Cover der Dateien), Reihe neu
  zugeordnet. Erster Start nach dem Update reiht alle Bücher ohne Zustand ein.
- **Editor:** Reiter «Zuordnen» (Quelle aus der Liste des Ordners, Audible mit Region; Titel und Autor oder ASIN oder
  ISBN; Treffer mit Länge, passende Länge vom Server markiert; Vergleich «heute/neu» Feld für Feld, «n Felder
  übernehmen» sperrt die übernommenen Felder, «Nur zuordnen»), «Aktualisieren» mit «Vom Anbieter neu holen».
  Neu `searchMetadata` für `audiobook`, `getMatchPreview`, `setItemMatch.fields`, `refreshItem.fromProvider`,
  `AdminItem.bookMatch` und `AdminItem.durationMs`.
- **Seite «Hörbücher: Quellen»** (`/admin/metadata/audiobooks`, `getAudiobookSources`, `updateAudiobookSources`,
  `matchAllAudiobooks`, `listAudiobookReview`): Listen der Hörbuch-Ordner mit Dialog, Region, Audnexus-Adresse,
  Google-Books-Schlüssel, «Automatisch zuordnen», Toleranz, «Vereinheitlichen», pausierte Quellen, Stand, «Jetzt alle
  ohne Zuordnung zuordnen», Liste «Prüfen» mit Kandidaten und Bleistift.
- **Vereinheitlichen:** `items.author_display` («J R R Tolkien», «J.R.R. Tolkien» → «J. R. R. Tolkien»; Schreibweise
  einer Quelle oder einer Sperre vor der häufigsten) speist Anzeige, Sortierung und Suche, `items.author` bleibt der
  Wert der Dateien; Auftrag `library.author_display`. Schalter «Reihennamen» zeigt aus die Schreibweise mit Anhängsel.
- **Tests:** Quellen mit `httptest` und erfundenen Fixtures (`metadata/testdata/books/`), nie echte Quellen: PD-9
  (`TestApplyBookMatch`, `TestBookSourcesOverHTTP`), PD-10 (`TestBookMatchFillsEmptyFields`,
  `TestBookMatchReviewAndSameRecording`, `TestBookMatchWithoutLengthIsReview`, `TestBookMatchWaitsForTheProbe`), PD-11
  (`TestBookMatchBlockedSource`, `TestBookBreakerCountsPerHost`), PD-12 (`TestBookMatchFolderSources`,
  `TestAudibleAudnexusNetguard`, Redaktionstest), PD-13 (`TestRecomputeAuthorDisplay…`,
  `TestAuthorDisplayShownSortedSearched`), PD-15 (Vertragstests, Register); Migration und eingefrorener Stand
  `hoerbuch-quellen.sql`; Vitest für Editor und Seite; e2e `audiobook-sources.spec.ts` (Tastatur, PD-14) mit einem
  Mock der Quellen (`web/e2e/books-server.mjs`, `SLOUCHCAT_TEST_BOOKS_BASE_URL` nur mit `--dev`); Storybook
  `CandidateCard` Buch. Parallele e2e-Shards liegen jetzt 20 Ports auseinander.
- Versionsstellen auf 1.26.0.
- **Abgenommen** von Marco am 10. November 2026 auf CT 190 (Image `quellen-1cd8f01`, Migrationen 00045 und 00046 liefen; erster Lauf über 89 Hörbücher: 70 zugeordnet, 14 zu prüfen, 5 ohne Treffer, 0 gestört). Nach der Umstellung behoben: `library.author_display` läuft mit der Priorität des Abgleichs, der Einstieg «Hörbücher: Quellen» steht oben auf «Metadaten».
- **Offen:** Marco liest Audibles Nutzungsbedingungen vor dem Release (ADR 0031); Merge und Tag `v1.26.0` auf Marcos Wort.

## Release 1.25.0 (10. November 2026): Reihen und Sammlungen bei den Hörbüchern (Konzept 19 Stufe D2)

Vertrag **1.25.0** (additiv), Migration **00045**, Zweig `claude/k19-d2-reihen-bcbe1d` ab `main` `01ec6924`
(Release 1.24.0, PR #136). Nach `docs/planning/19-podcasts-und-radio.md` D4.1 bis D4.4 und D5.4; die Nummern der
übrigen Teile rücken nach (Teil A 1.26.0/1.27.0/00046, Teil B 1.28.0/1.29.0/00047/00048, D3 bleibt 1.30.0/00049;
Entscheid vom 10. November 2026 im Protokoll).

- **Reihen:** Tabelle `audio_series` und `items.audio_series_id`; `library.RelinkAudioSeries` ordnet ein Buch über
  den Schlüssel «vereinheitlichter Reihenname + erster Autor» je Bibliothek zu (Paket `library/audioseries` mit
  eingebetteter Liste der Anhängsel), in derselben Transaktion wie Scan (`finishAudiobook`), Editor und «Reihe
  bearbeiten». Die Kennung hängt nicht am Schlüssel. Der erste Start nach dem Update ordnet alle Bücher einmal zu,
  ebenso jeder Start mit einer neuen Liste der Anhängsel (Fassung in `library.audio_series_keys`); `library.sweep`
  löscht Reihen ohne Buch und ohne gesperrten Namen.
- **Sichtbarkeit:** Eine Reihe gibt es je Profil nur ab zwei sichtbaren Bänden; Name, Autor, Sprecher, Dauer,
  Cover und Zahlen kommen nur aus sichtbaren Bänden. Darunter fehlt sie in der Zeile, `ItemDetail.seriesId` ist
  leer und die Seite antwortet mit 404.
- **Zeile «Reihen und Sammlungen»** (`listAudioGroups`) über allen Hörbüchern der Übersicht: quadratische Kacheln
  mit Stapel-Rand, «6 Bände» oder mit Filter «2 von 6 Bänden», Balken der gehörten Bände; dazu Sammlungen von Hand,
  deren sichtbare Mitglieder alle Hörbücher sind. Diese fehlen in der Startseiten-Reihe «Sammlungen», bleiben aber
  auf der Detailseite und in der Suche.
- **Seite der Reihe** `/libraries/$libraryId/series/$seriesId` (`getAudioSeries`): Kopf mit «Weiterhören: Band n»,
  Bände nach Nummer (0,5 vor 1, ohne Nummer am Ende), je Band Abspielen und Bleistift; für Admins «Reihe
  bearbeiten» (`updateAudioSeries`, mit «In alle Bände schreiben», führt Reihen zusammen) und der Hinweis auf
  mehrere Schreibweisen oder doppelte Bände. Die Detailseite eines Bandes verlinkt «Reihe · Band n» und zeigt die
  Bände als Reihe. Neu `ItemDetail.libraryId`.
- **Gemessen:** Zeile bei 5000 Büchern p95 71 ms (mit Filter 60 ms), Seite der Reihe 3 ms (`BenchmarkAudioGroups`).
- **Nicht in D2** (gehört zu D3): Quellen, Zuordnung und automatisches Zuordnen.
- **Tests:** PD-3 Go (`TestKey`, `TestDisplay`, `TestRelinkAudioSeriesMarcosSpellings` mit «Bodyguard» und
  «Bodyguard - Band» von Chris Bradford, neue Liste der Anhängsel behält die Kennung), PD-4 `vistest`
  (`TestAudioSeriesVisibility`), PD-6 (`TestAudioCollectionsAndFilters`), PD-8 (`TestUpdateAudioSeries`),
  Reihenfolge (`TestAudioSeriesPageOrder`), Scan, erster Start, Aufräumen, Migration und eingefrorener Stand
  `hoerbuch-reihen.sql`, Vertrag (`TestAudioSeriesOverHTTP`, Register); Vitest PD-5 und PD-7
  (`AudioSeries.test.tsx`); e2e `audio-series.spec.ts` (Tastatur, PD-14); Storybook `CollectionCard` quadratisch
  und `VolumeRow`.
- Versionsstellen auf 1.25.0.
- **Offen:** Abnahme, Merge und Tag `v1.25.0` auf Marcos Wort.

## Release 1.24.0 (10. November 2026): Bleistift für Hörbücher (Konzept 19 Stufe D1)

Vertrag **1.24.0** (additiv), Migration **00044**, Zweig `claude/k19-d1-bleistift-910b0f` ab `main` `8afbcb85`
(Release 1.23.3 plus Trickplay-Fix #135). Nach `docs/planning/19-podcasts-und-radio.md` D5.1 bis D5.3; die Nummern
der übrigen Teile von Konzept 19 rücken nach (Teil A 1.25.0/1.26.0, Teil B 1.27.0/1.28.0, Entscheid vom 10. November
2026 im Protokoll).

- **Bleistift:** Hörbücher haben ihn auf der Karte der Übersicht, auf der Detailseite und auf der Startseite, nur
  für Admins (`EDITABLE_KINDS`); «Verwalten» entfällt für sie wie für Filme.
- **Editor:** Reiter «Metadaten», «Cover», «Aktualisieren», quadratisches Kopfbild. Felder Titel, Untertitel,
  Sortiertitel, Autor, Sprecher, Reihe, Band, Jahr, Verlag, Originalsprache, Genres, Beschreibung, ISBN, ASIN,
  Altersfreigabe, je mit Herkunft und Schloss. Ein Text geht in jede Textzeile des Buches (Buchsprache und `en`)
  und wird in jeder gesperrt; der Editor zeigt das Buch in der Sprache seiner Texte. Eine leere Reihe leert den
  Band; ISBN ohne Trennzeichen, ASIN in Grossbuchstaben.
- **Scan:** `writeBook`/`writeBookText` prüfen die Schlösser des Editors (`title:de` …) und die alten (`title` …);
  neue Felder und Schlösser `author`, `narrator`, `series_name`, `series_index`, `publisher`, `isbn`, `asin`;
  `absMeta`/`tagMeta` lesen Verlag, ISBN, ASIN; der Scan schreibt die Originalsprache und je Feld die Herkunft
  `local`.
- **Cover:** Kandidaten aus dem Ordner (wie der Scan ihn dem Buch zuordnet) und das eingebettete Bild (Anbieter
  `embedded`, über `transcode` gezogen), dazu Hochladen; `image.fetch` holt eine gewählte Zeile auch für Hörbücher,
  ein Scan behält sie.
- **Behoben:** «Aktualisieren» eines Hörbuchs reihte `metadata.match` ein und liess es mit `unsupported_kind`
  übersprungen, danach holte `image.fetch` kein Cover mehr. Jetzt nur die Prüfung der Teile; Migration 00044 setzt
  betroffene Bücher auf `matched` und füllt die Originalsprache aus den Textzeilen.
- **Nicht in D1** (gehört zu D3): Reiter «Zuordnen», «Vom Anbieter neu holen», Cover der Anbieter.
- **Tests:** PD-1 Go (`TestAudiobookScanKeepsEditorLocks` mit deutschem und englischem Buch,
  `TestBookEditWritesEveryTextRow`, `TestAudiobookMetadataOverHTTP`), PD-2 Go (`TestBookCoverChoice`: Kandidaten,
  Wahl bleibt nach geändertem Ordnercover, Vorschau nur für gelistete Quellen), Migration und eingefrorener Stand
  `hoerbuch-bleistift.sql`; Vitest Editor, Modell, Stift; e2e `audiobook-editor.spec.ts` (PD-1, PD-2, Tastatur
  PD-14); Storybook `ImageCandidateGrid` quadratisch.
- Versionsstellen auf 1.24.0.
- **Offen:** Abnahme auf CT 190, Merge und Tag `v1.24.0` auf Marcos Wort.

## Release 1.23.3 (10. November 2026): Quadratische Cover in der Bibliotheksübersicht (Konzept 19 Teil C)

Patch ohne Vertragsänderung und ohne Migration, Zweig `claude/k19-cover` ab `main` `afcdb2b8` (Release
1.23.2). Nach `docs/planning/19-podcasts-und-radio.md` C1 bis C6 (OC-1 2:3 in gemischten Rastern, OC-2
Offline-Bibliothek auch quadratisch).

- **Bibliotheksübersicht:** `PosterCard` mit `frame="own"` zeigt das Cover quadratisch ohne Rahmen und
  ohne unscharfen Grund; `LibraryGrid` mit `cover="square"` rechnet die Zeilenhöhe mit Breite × 1.
  `LibraryPage` wählt quadratisch, wenn jeder Titel des Rasters ein Hörbuch oder Podcast ist
  (`gridCover`: reine Audio-Bibliothek oder Filter «Inhalt» auf Audio); gemischt mit «Alle» bleibt 2:3.
- **Unverändert:** Startseite, Suche, Merkliste, Sammlung, User-Empfehlungen, Personenseite und alle
  Listen über `PagedItemGrid`.
- **Offline-Bibliothek:** fertige Downloads in zwei Abschnitten «Filme und Serien» und «Hörbücher und
  Podcasts», sobald beide Arten da sind; Audio quadratisch. Nur eine Art: ein Abschnitt ohne Überschrift.
- **Tests:** PC-1 bis PC-6 (Vitest `measure`, `gridCover`, Bibliotheksseite, Merkliste, `PosterCard`,
  Offline-Bibliothek; e2e `library.spec` mit 250 Hörbüchern, Tastatur und gemischter Bibliothek,
  `audio-offline.spec`); Storybook `PosterCard` quadratisch ohne Rahmen mit Stift, Fokus und Merk-Knopf.
- Versionsstellen auf 1.23.3.
- **Offen:** Abnahme auf CT 190, Merge und Tag `v1.23.3` auf Marcos Wort.

## Release 1.23.2 (10. November 2026): Lautstärke für das Radio, Regler ohne Flackern (Konzept 19 Teil E)

Patch ohne Vertragsänderung und ohne Migration, Zweig `claude/k19-lautstaerke-2be690` ab `main` `44dd34b4`
(Konzept 19 gemergt). Behebt Marcos zwei Meldungen vom 10. November 2026 nach `docs/planning/19-podcasts-und-radio.md`
E1 bis E6 (OE-1 gemeinsam, OE-2 über den Nachbarn, nur mit Zeiger).

- **Regler ohne Flackern:** `VolumeControl` öffnet den Schieber mit Zeiger (`hover: hover`) als Popover im
  Top Layer (Popover-API, bleibt im DOM: Tab-Reihenfolge und Bildschirmleser unverändert), seitlich nach
  freiem Platz, im Mini-Player nach oben. Fokus bleibt auf dem Schieber, Escape schliesst nur das Popover
  (und gibt den Fokus an den Knopf), nach dem Verlassen bleibt es 300 ms offen (`motion.duration.chrome`).
  Ohne Zeiger (Touch) steht der Schieber wie bisher immer offen in der Zeile. Gilt auch im Video-Player und
  im Offline-Player.
- **Gemeinsame Lautstärke (OE-1):** ein Wert je Gerät für Radio, Audio-Player und Offline-Player für Audio,
  `localStorage` `slouchcat.audio.volume` (`web/src/lib/audioVolume.ts`, `useSyncExternalStore` mit dem
  Ereignis `storage`); Stumm wird nicht gespeichert, erster Wert 100 %, der Video-Player behält
  `slouchcat.player`. Ohne Speicher gilt der Wert für den Besuch.
- **Radio:** Regler im Mini-Player neben Abspielen/Anhalten und in «Jetzt läuft» unter den Knöpfen, ohne
  Verstärkung; das neue `<audio>`-Element übernimmt den Wert beim Einhängen (Ref-Callback in
  `RadioProvider`), Änderungen gelten sofort. M schaltet stumm, solange der Fokus im Mini-Player oder in
  «Jetzt läuft» liegt. Der Regler lädt im Mini-Player mit react-aria nach (P-10). Auf schmalen
  Touch-Geräten steht der Schieber auf einer eigenen Zeile im Dock.
- **Audio-Player:** iPhone nur Stummschalter (`volumeIsReadOnly`, auch offline), M schaltet stumm.
- **Tests:** `web/e2e/volume.spec.ts` (PE-1 Nachstellen bei 900 bis 1100 px, PE-2 Touch bei 375 px, PE-3
  gemeinsame Lautstärke mit Neuladen und Video-Player, PE-5 Tastatur in Audio-Player, Mini-Player und
  «Jetzt läuft»); PE-1 lief vor der Behebung rot. Vitest für Speicher, Radio-Element, Audio-Player, M und
  iPhone (PE-3, PE-4); Storybook `VolumeControl` (Popover, oben, in der Zeile), `MiniPlayer` mit Regler,
  «Jetzt läuft» mit Regler, Baselines neu. Radio-Helfer der e2e-Specs in `web/e2e/radio.ts`.
- Versionsstellen auf 1.23.2.
- **Offen:** echtes iPhone (Stummschalter) und Touch-Gerät nur emuliert geprüft; Merge und Tag `v1.23.2`
  auf Marcos Wort.

## Release 1.23.1 (9. November 2026): Vorschau beim Spulen ab Werk «Aus»

Patch nach der Abnahme von 1.23.0, Zweig `claude/k18-aus` ab `main` `f1fd8aad` (Release 1.23.0). Marcos
Entscheid vom 9. November 2026: Im Dialog «Vorschau beim Spulen» steht **«Aus» zuoberst** und gilt **ab Werk**
für neue Bibliotheken (Filme und Serien); bestehende Bibliotheken mit «Im Voraus» stellt Migration **00043** je
Art auf «Aus» («Speichern» und Umfang bleiben). Wartende Vorschau-Aufträge dieser Bibliotheken enden ohne
Arbeit, die nächste Pflege entfernt ihre gespeicherten Vorschauen. Vertrag bleibt **1.23.0** (nur
Beschreibungstexte); der Spaltenvorgabewert `'ahead'` aus 00042 ist ungenutzt, `library.Service.Create`
schreibt die Einstellung immer. Eingefrorener Stand `testdata/db/trickplay-aus.sql`, Test
`TestMigration00043TrickplayOff` ab `trickplay.sql`. Die e2e-Bibliotheken «Filme» und «Serien» stehen
ausdrücklich auf «Im Voraus», weil die Vorschau-Tests Sätze vom Einlesen brauchen. Nachtrag im Konzept 18, ADR
0027 und im Entscheidungsprotokoll («Trickplay ab Werk Aus»).

## Konzept 18 «Vorschau beim Spulen, Empfehlungen, lange Listen, Streamübersicht» (9. November 2026): gebaut, Abnahme auf CT 190 offen

**Vertrag 1.23.0, brechend**, Migrationen **00041** (Teil B) und **00042** (Teil A), ADR 0027 (Trickplay) und
ADR 0028 (User-Empfehlungen). Zweig `claude/k18-bau`, Stand: gebaut, Abnahme auf CT 190 offen, Merge und Tag
erst auf Marcos Wort. Bau nach Marcos Auftrag vom 9. November 2026 zu 100 % automatisch, die Entscheide beim
Bau stehen im Entscheidungsprotokoll (Zeile «Konzept 18 gebaut: Entscheide beim Bau»). Konzept:
`docs/planning/18-trickplay.md`, Frage 25.

- **Teil A, Vorschau beim Spulen (Trickplay):** Einstellung «Vorschau beim Spulen» je Bibliothek, getrennt für
  Filme und Serien (Migration 00042, Spalten `trickplay_*` in `libraries`, Vorgabe «Im Voraus»); Bilder an den
  Keyframes (`transcode` liest je Bild über den Sprung auf das Keyframe, Sätze aus Kacheln); neue Operationen
  `getTrickplay`, `getTrickplaySheet` und `getDownloadTrickplaySheet`; Aufträge «Vorschau» in den
  Hintergrundjobs, Anstoss beim Abspielstart, Mitnahme in Downloads; Vorschaubilder auf der Suchleiste des
  Players; Dialog «Vorschau beim Spulen» in der Bibliotheksverwaltung. Tastaturtest in `e2e`.
- **Teil B, User-Empfehlungen von Profil zu Profil:** Migration 00041 (`user_picks`, `picks_config`, die
  Empfehlung der Verwaltung `top_picks` entfällt); Operationen `recommendItem`, `unrecommendItem`,
  `listAdminUserPicks`, `getPicksSettings`; Stern «Empfehlen» auf der Detailseite, Reihe der Startseite und
  Verwaltungsliste über die Seiten der Verwaltung.
- **Teil C, lange Listen:** allgemeiner Baustein für seitenweise Listen, jede Liste lädt beim Scrollen nach
  statt «Mehr laden»; Radio- und Sendertabellen sind immer virtuell.
- **Teil D, Streamübersicht:** eine Liste «Läuft gerade» mit jeder Art (Film, Folge, Radio, Hörbuch, Podcast)
  und einem Artfilter; der Server nennt Art, Eltern, Kapitel und Ton jedes Streams.
- **Dazu:** grössere Bibliotheksnamen auf den Kacheln «Meine Medien», quadratische Cover im 2:3-Rahmen auf
  unscharfem Grund.
- **Prüfung:** je Spur Stufe 1 (`task check:fast` und gezielte Tests) mit Belegen in den Spurberichten;
  eingefrorener Stand `testdata/db/trickplay.sql` (Migration 00042, aus `empfehlungen.sql`), der Test von 00042
  startet bei `empfehlungen.sql`; `go test ./internal/store -run 'Frozen|Migration0004' -count=1` grün.
  `task ci` startet der Koordinator vor dem Pull Request.
- Versionsstellen auf 1.23.0 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).
- **Offen:** Abnahme auf CT 190 (Vorschau mit echten Filmen, Zeit und Platz je Stunde Video prüfen),
  `task ci`, Pull Request, Merge und Tag `v1.23.0` auf Marcos Wort.

## Gesehen-Haken für Serien und Podcasts in Listen (9. November 2026): Pull Request, Release 1.22.0

**Vertrag 1.22.0, additiv**, keine Migration, keine neue Operation. Zweig `claude/serien-haken` ab `main`
`43eb1f8a` (Release 1.21.0). Hebt die Restgrenze aus Konzept 17 Stufe 2 auf (Marco: «Mach doch noch den
Gesehen Haken»); Podcasts bekommen den Haken auch (Marco: «Doch, Podcast sollen den Haken auch erhalten»).
Nachtrag zu Frage 24 vom 9. November 2026.

- **Vertrag:** `ItemRef.watched` (Boolean), nur bei Serien und Podcasts: alle sichtbaren Folgen hat das aktive
  Profil fertig, dieselbe Regel wie der Status «gesehen» der Bibliothek (Specials zählen mit, gesperrte Folgen
  nicht); `false`, solange eine sichtbare Folge offen ist; fehlt ohne sichtbare Folge und bei jeder anderen Art.
- **Server:** `ListVisibleChildCounts`, die jede Zusammenfassung einer Liste schon gebündelt liest, antwortet
  neu auch für Podcasts und liefert je Serie oder Podcast eine Spalte `watched` (0 offen, 1 alles fertig, NULL
  ohne sichtbare Folge) aus zwei `EXISTS` (eine sichtbare, nicht fertige Folge; sonst eine sichtbare Folge),
  über dieselben Folgen wie der Status der Bibliothek (gleiche Bibliothek). Die erste liest den Fortschritt vor
  `visible_items`, eine fertige Folge kostet so keine Sichtbarkeitsprüfung, eine ungesehene Serie endet bei
  ihrer ersten offenen Folge; die Zahl der Kinder rechnet sie nur noch für Serien und Staffeln. Damit tragen
  Bibliothek, Startseite, Suche, Sammlungen, Merkliste, User-Empfehlungen, Personenseite und Detailseite das
  Feld, ohne Abfrage pro Titel; die Bibliotheksseite nimmt es aus derselben Folgenstatistik wie ihr
  Statusfilter.
- **App:** `isFinished` (Katalog-Beschriftungen) nimmt eine Serie oder einen Podcast allein nach `watched`
  als fertig, jeden anderen Titel nach seinem Fortschritt. Der Haken steht dort, wo ihn ein Film heute zeigt:
  Bibliotheksraster, Sammlungsseite und Sammlungsreihe der Detailseite; auf dem quadratischen Podcast-Cover
  heisst er «Gehört». Startseite, Suche, Merkliste, User-Empfehlungen und Personenseite zeigen auch bei Filmen
  keinen Haken.
- **Messung** (p50, Release 1.21.0 → 1.22.0): `BenchmarkSeriesNextUp` (100 Serien × 13 Staffeln × 20 Folgen):
  `ListVisibleChildCounts` für 100 Serien 1,32 → 2,2 ms (P18, eine Serie halb gesehen) und 1,33 → 18,5 ms
  (P16 hat alle 26'000 Folgen fertig, der ungünstigste Fall); Bibliotheksseite mit 100 Serien 49,2 → 50,3 ms
  und 53,4 → 70,3 ms. `BenchmarkPodcastLibrary` (neu, 100 Podcasts × 1000 Folgen): Abfrage für 100 Podcasts
  0,9 ms (nichts gehört) und 72,8 ms (alle 100'000 Folgen gehört); Bibliotheksseite 188,9 → 190,1 ms und
  211,1 → 284,0 ms. Die Filmbibliothek (`BenchmarkLibraryRows`, 10'000 Filme) bleibt gleich (Titel 42,6 →
  42,9 ms). Verworfen: eine erste Fassung mit `count(*)` über alle Folgen (212 ms für 100 Serien) und die Zahl
  der Kinder für Podcasts (18,3 ms für 100 ungehörte Podcasts). Auf der Bibliotheksseite rechnet die Abfrage
  `watched` noch einmal, obwohl die Folgenstatistik es schon hat; das Weglassen bräuchte einen Schalter durch
  `ordered`, `summaries` und `extras`.
- **Prüfung (Stufe 1):** `task check:fast` grün (Server: geänderte Pakete `go vet` und `go test`, Web: eslint,
  prettier, tsc); `go tool golangci-lint run ./internal/visibility/... ./internal/api/... ./internal/model/...`
  0 issues; `go test ./internal/visibility -run 'TestSeriesWatched|TestPodcastWatched'` und
  `go test ./internal/api -run TestContractSeriesAndPodcastWatched` grün;
  `go test ./internal/store -run TestScopedQueriesJoinVisibleItems` grün; `vitest related` für die geänderten
  Dateien 1053 Tests grün; `E2E_PORT=8197 task e2e:quick -- e2e/collection.spec.ts` 4 von 4 grün. `task ci`
  auf `af630d88` grün (Koordinator). Nach dem Code-Review: `task check:fast` grün, golangci-lint und
  `itemsaccess` für `visibility` und `store` ohne Befund, `go test ./internal/visibility ./internal/store`
  grün, `vitest related` 1055 Tests grün.
- Versionsstellen auf 1.22.0 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).

## Konzept 17 Stufe 3 «Personen- und Sammlungsbilder, Bibliotheksraster» (9. November 2026): Pull Request, Release 1.21.0

**Vertrag 1.21.0, additiv**, **Migration 00040** (`person_images`, `collection_images`), ADR 0026. Zweig
`claude/detailseiten-stufe3` ab `main` `e0299fdd` (Release 1.20.0). Bau auf Marcos Wort vom 8. November 2026
(«Stufe 3 starten») nach Plan mit Vertrag und Migration vorab und drei Spuren (Server-Bilder, App-Bilder,
Bibliotheksraster); Kritiker-Review des Plans (REVISE, 0 Blocker, 10 Major, 17 Minor, eingearbeitet),
Code-Review (REQUEST CHANGES, 0 Blocker, 4 Major, 9 Minor, behoben) und Security-Review (LOW, 5 Low, behoben).
Randentscheide und Marcos drei Antworten (Hörbücher wie Filme; Personen in der Suche als Bildkarten; Messung
mit Handy-Emulation, Telefon bei der Abnahme) im Nachtrag zu Frage 24 vom 9. November 2026.

- **Vertrag:** `image` (`ImageRef`) in `CastMember`, `Person`, `PersonRef`, `Collection`, `CollectionRef`;
  Operationen `getPersonImage` und `getCollectionImage` (`http.Handler`, `scoped`, 404 statt 403);
  `LibraryFacets.letterStarts` (`LetterStart { letter, offset }`, nur bei `sort=title` und `offset=0`); der
  Parameter `letter` ist veraltet.
- **Server (D-5):** Job `people.images` (Ereignistyp mit Zeitfenster, Drossel 10/s für das CDN, nur 404 und
  kaputte Bilder werden `missing`, nach drei Transportfehlern in Folge Abbruch, verlorene Dateien lösen einen
  Lauf aus) und Zeitplan `people.images_backfill` (aus); Personenbild nur mit Rolle in einem sichtbaren Titel,
  TMDB-Sammlungsposter nur, wenn alle Mitglieder sichtbar und keines gelöscht ist, sonst das Poster des ersten
  sichtbaren Mitglieds. ffmpeg mit festem Demuxer und `-protocol_whitelist file`, `nosniff`, Weiterleitungen
  nur auf denselben Host.
- **App (D-5):** Porträts auf den Besetzungskarten (`ui/Avatar`), auf der Personenseite und als runde Karten in
  der Suche; Sammlungsposter auf Karte und Kopf der Sammlungsseite; Rückfall auf Buchstabe bzw. Mitgliedsposter;
  der Service Worker hält gesehene Porträts offline.
- **Bibliothek (D-6):** Seitenmodell mit Lücken (Seiten zu 100, nur sichtbare Seiten, Wechsel der Gesamtzahl
  ohne Schlaufe), virtualisiertes Raster mit `@tanstack/react-virtual` 3.14.22 (feste Zeilenhöhe, Karten einzeln
  positioniert wegen der Grenze von 9'999 Rasterzeilen in Firefox), Fokusregeln für nicht gezeichnete Zeilen,
  Zurück stellt Karte und Scrollstand her, Buchstaben springen (`#` zweimal), Hinweis mit «Erneut versuchen»
  bei einer fehlgeschlagenen Seite. Gilt für Film-, Serien- und Hörbuchbibliotheken; «User-Empfehlungen»
  bleiben beim alten Weg.
- **Messung** (`docs/perf/detailseiten.md`): erster Lauf `people.images` auf CT 190 31 min für 18'199 Subjekte,
  0 Fehler, 17'794 Personen und 405 Sammlungen, zusammen rund 0,5 GB (Schätzung 0,9 GB); Seite 0 mit
  `letterStarts` im Benchmark so schnell wie eine Seite ohne Facetten (p50 42,4 ms); Handy-Emulation ohne
  CPU-Drosselung: erste Bilder nach 237 ms, Durchscrollen von 1'800 Filmen ohne lange Aufgaben.
- **Restgrenzen:** TMDB-Sammlungsteile, die nie in der Bibliothek waren, prüft der Server nicht (offene Frage in
  ADR 0026); das Löschen einer Sammlung lässt bis zu zwei Dateien im Cache; der Fehlerhinweis über dem Raster
  verschiebt es um seine Höhe; die Messung auf dem Telefon steht aus (Abnahme).
- **Prüfung:** `task ci` auf `6b087ece`: Server 39 Pakete grün, Web 1678 Vitest-Tests, Storybook 435
  Geschichten, e2e in drei Shards 569 von 569 grün (588 s). Danach nur Doku (`task check:fast`).
- Versionsstellen auf 1.21.0 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).
- **Offen für die Abnahme auf CT 190** (läuft auf `detailseiten3-c18cb81`): Porträts auf Detail-, Personen- und
  Suchseite, Sammlungsposter, Bibliothek mit springenden Buchstaben, Scrollen und Zurück mit Maus, Tastatur und
  Handy. Merge und Tag `v1.21.0` erst auf Marcos Wort.

## Konzept 17 Stufe 2 «Detailseite und Merken auf dem Cover» (8. November 2026): Pull Request, Release 1.20.0

**Vertrag 1.20.0, additiv**, keine Migration, keine neue Operation. Zweig `claude/detailseiten-stufe2` ab `main`
`6c05eda7` (Release 1.19.2). Bau auf Marcos Wort vom 8. November 2026 («Weiter mit Stufe 2») nach Plan in drei Spuren
(Server, Detailseite, Merken auf dem Cover) mit Kritiker-Review des Plans (REVISE, 0 Blocker, 5 Major, 8 Minor,
eingearbeitet), Security-Review der neuen Abfragen (LOW, L-1 behoben) und Code-Review (kein Blocker, Befunde behoben).
Randentscheide und Marcos drei Antworten (Sammlung bei Serien direkt nach dem Kopf; nach einem Special nennt der Knopf
S01E01; Haken für Serien in Sammlungen später) im Nachtrag zu Frage 24.

- **Vertrag:** Schema `NextUp { reason: start|resume|next|rewatch, episode }` und `ItemDetail.nextUp` (Serie; Staffel
  auf die Staffel eingeschränkt); `ItemRef.inWatchlist` (immer gesetzt) und `ItemRef.overview` (in Listen nur bei den
  Folgen einer Staffel) stehen neu in `ItemRef`; `ItemRef.watchedCount` (Staffeln), `ItemRef.year` für Staffeln aus
  `release_date`; `CollectionRef.members` (höchstens 20, nur auf der Detailseite).
- **Server:** `ListWatchlistMarks` (eine Abfrage je Liste), `ListSeriesNextUpEpisodes` (sichtbare Folgen und Staffeln
  einer Serie, Regel in Go `visibility.nextUp`, Tabellentest mit 25 Fällen), `watched_count` in
  `ListVisibleChildCounts`. Messung: Abfrage für eine Serie mit 260 Folgen p50 0,65 ms (unter Last 1,1 ms),
  `Reader.Item` einer Serie p50 6,8 ms; die Bibliotheksreihen bleiben mit der Merk-Abfrage im Rauschen.
- **Detailseite (D-1 bis D-4):** ein Kopf für Film, Serie, Staffel und Sammlung (runder Zurück-Pfeil, Cover, Logo,
  Kennzahlen, Tagline, Knöpfe, Inhalt); grosser Knopf mit zweiter Zeile (Abspielen, Weiterschauen, Nächste Folge,
  Nochmals ansehen, Fortsetzen) und Startfokus; beschriftete Rundknöpfe (Trailer, Von vorne, Merken, Favorit,
  User-Empfehlungen, Download, Verwalten; `ui/RoundAction`); Staffelregal mit Staffelcovern, Jahr, Folgen und
  Fortschritt, Folgenliste mit zwei Zeilen Inhalt (`ui/EpisodeListItem`), Staffeltext, Staffelseite mit eigenem
  Kopf; Sammlung als Reihe direkt nach dem Kopf für jede Art, «Alle zeigen»; Sammlungsseite mit demselben Kopf und
  Gesehen-Haken. Merken und Favorit sind offline gesperrt.
- **Merken auf dem Cover (D-9):** Knopf unten rechts (`PosterCard` `mark`, `CoverWatchlist`), beim Zeigen und mit dem
  Fokus sichtbar, gemerkt immer, auf Touch immer; Gesehen-Haken oben links; per Tab nach dem Stift, in der
  Spotlight-Reihe nur beim aktiven Poster; offline gesperrt. Orte: Bibliothek, Startseitenreihen und Spotlight-Reihe,
  Sammlungsseite, Suche, Merkliste, User-Empfehlungen, Personenseite, Detailseite und ihre Sammlungsreihe. Der Zustand
  ändert sich sofort in allen Caches und geht bei einem Fehler zurück; abgebrochene Seiten laden nach.
- **Restgrenzen:** Serien in Sammlungen zeigen keinen Gesehen-Haken (eine Serie hat in Listen keinen Fortschritt). Der
  Tab-Weg über die Startseite ist pro Poster einen Halt länger (Budgets in `admin-collections` und `home-radio`
  begründet erhöht). Die Personenseite ist in e2e nicht abgedeckt (ohne TMDB-Schlüssel keine Personen), nur in Vitest.
- **Prüfung:** `task ci` auf `56cb0239`: Server 39 Pakete grün, Web 1643 Vitest-Tests, Storybook 429 Geschichten, e2e
  in drei Shards 551 von 552 grün; der rote Test (`home-radio.spec.ts:41`, Firefox) war ein echter Befund (Tab-Budget
  80 zu knapp für die zusätzlichen Halte), behoben in `5a7124a7` und danach in Firefox und Chromium grün. Danach
  `task check:fast` grün.
- Versionsstellen auf 1.20.0 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).
- **Offen für die Abnahme auf CT 190:** Serienseite (Knopf je Fortschritt, Staffelregal), Staffelseite, Film mit
  Sammlung, Sammlungsseite, Merken auf dem Cover mit Maus, Tastatur und Handy. Merge und Tag `v1.20.0` erst auf Marcos
  Wort.

## Konzept 17 Stufe 1 «Stift, Seitenleiste, FSK, Name» (8. November 2026): Pull Request, Release 1.19.2

Patch ohne Vertragsänderung (Vertrag bleibt 1.19.0), keine Migration. Zweig `claude/detailseiten-stufe1` ab `main`
`75e49d71` (Release 1.19.1); Nummern und zwei Antworten von Marco im Entscheidungsprotokoll (Nachtrag zu Frage 24).
Stufe 2 wird Vertrag 1.20.0, Stufe 3 Vertrag 1.21.0 mit Migration 00040.

- **D-10 Umbenennung:** «Cat's Empfehlungen» heisst überall «User-Empfehlungen» (en «User picks»); nur Texte, Route
  `/picks` und Reihenschlüssel `picks` bleiben.
- **D-8 Seitenleiste B:** Profilkarte oben (Buchstabe in der Akzentfarbe, Name, Rolle, «Wechseln» zur Profilwahl),
  Symbole vor jedem Eintrag, Band «Meine Medien» immer offen (Schalter und Gerätespeicher
  `slouchcat.sidenav.libraries` entfallen), Bibliotheken mit Symbol nach Art und Zahl als Kapsel, Band «Konto» mit
  Wiedergabe, Profile, Verwaltung; wer was sieht, ist unverändert. Das Profil im Kopf bleibt, die Merkliste hat
  keine Zahl (Marcos Antworten). Nachtrag in Konzept 08 (N-2, 7.1).
- **D-7 Stift:** Die Vergrösserung hängt an der ganzen Zelle (Karte samt Stift, `PosterCard` `tool`), die Karte
  bleibt gross, wenn die Maus auf dem Stift ist; der Stift selbst wächst um das neue Token
  `--sc-tool-hover-scale` (1.18) und wird heller. Raster, Startseitenreihen, Spotlight-Reihe und Detailseite.
- **D-6 Punkt 4 / F-10 FSK weg:** keine FSK mehr auf Postern der Bibliothek und im Kopf von Detailseite und
  Spotlight (`ItemMeta`). Verwaltung, Altersregel, Filter «bis FSK», FSK-Filter der Suche und Sortierung `age`
  bleiben.
- Prüfung Stufe 1: `task check:fast` grün (158 Dateien, 1607 Tests), e2e `sidenav`, `home`, `admin-home`,
  `profiles`, `announcements`, `invite`, `admin-density`, `metadata-editor`, `library`, `detail` grün,
  `task web:storybook:update` 412 grün (Baselines neu). Code-Review: kein Blocker, Befunde behoben.
- Versionsstellen auf 1.19.2 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).

## Release 1.19.1 (8. November 2026): Radiotitel mit weiteren Trennstrichen

Patch ohne Vertragsänderung (Vertrag bleibt 1.19.0), keine Migration. Zweig `claude/radio-title-dash` ab `main`
`85223f7a`. Fix und Versionsstellen in einem Pull Request.

- Befund aus der Abnahme von Konzept 16 Stufe 2 auf CT 190 (`docs/perf/radio.md` 4.1): Energy Zürich meldet Titel
  als «Rihanna ˗ Diamonds» mit U+02D7. `cleanTitle` trennte nur an « - » und « – », darum fehlten Interpret und
  Titel und damit jedes Cover.
- `cleanTitle` trennt jetzt auch an Geviertstrich (U+2014), Minuszeichen (U+2212) und U+02D7, jeweils zwischen
  Leerzeichen, am ersten im Text (`titleSeparators`). Test in `TestMetaCleanup`.
- Prüfung: `go test -race ./internal/radio/...` ok, `task server:lint` 0 issues, `task check:fast` grün.
- Versionsstellen auf 1.19.1 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).

## Konzept 16 Stufe 2 «Webradio: Zurück und Cover» (8. November 2026): Pull Request

Zweig `claude/webradio-stufe2-09f306` ab `main` `344ebe33` (Release 1.18.2). **Vertrag 1.19.0, brechend für `getHome`
und `setHomeRows`** (Reihen-Schlüssel `radio`), **Migration 00039**. Bau auf Marcos Wort vom 8. November 2026 nach Plan
in drei Spuren (Relay und Cover, Regeln und eigene Sender, Web) mit Kritiker-Review des Plans (REVISE, alle Befunde
eingearbeitet), Code-Review und Security-Review (Befunde behoben). Entscheide im Nachtrag zu Frage 23 und in ADR 0025.

- **Zeitversatz:** Regler bis zur Pufferlänge (30 Minuten ab Werk) in «Jetzt läuft», Zustand «LIVE» oder «−12:30» im
  Mini-Player, Hinweis nach einer Pause über die Pufferlänge; ohne `tmpfs` kein Regler (`RadioListen.timeShiftSeconds`).
  Die Hörzeit (K-5) zählt jedes ausgelieferte Stück einmal, auch hinter Live.
- **Zeitleiste nach Ton-Position:** MP3 und AAC werden nach gezählten Rahmen gestempelt (Abweichung im Test unter 3 µs,
  Ziel 4 s); «Zuvor gespielt» aus derselben Zeitleiste.
- **Cover:** `StreamUrl`-Bild, MusicBrainz mit Cover Art Archive, iTunes-Suche (zwei Schalter), Cache `radio_tracks`
  (30 Tage Treffer, 24 Stunden Fehlschlag), Senderlogo als Rückfall; eigene Bildroute `getRadioCover`.
- **Startseite:** Reihe «Meine Sender» (ab Werk ausgeblendet am Ende), Kachel mit aktuellem Titel nur, solange der
  Sender läuft; Vorabmalerei, wenn sie zuoberst steht.
- **Verwaltung:** Reiter «Einordnung» (Regeln, Arbeitsliste ab 20 Sendern, «Ignorieren», Abdeckung), «Eigene Sender»
  (ohne Adressen im lokalen Netz, auch nicht über `.pls`/`.m3u`), Cover-Schalter; Radio-Hörer auf «Streams» aus
  `listRadioRelays` (`listStreams` unverändert).
- **Tests:** Migrations- und Stands-Test (`testdata/db/webradio2.sql`), Abnahmetest der Zeitleiste, Cover-Kette gegen
  Attrappen, Regeln über 40 000 Sender, Playwright-Tastaturtests (`radio-player`, `home-radio`, `admin-radio`,
  `admin-streams`), 18 neue Storybook-Baselines. Messwerte in `docs/perf/radio.md` Abschnitt 4.
- **Prüfung:** `task ci` auf `f675dab7`: Server (39 Pakete) grün, Web 1603 Vitest-Tests, Storybook 410 Geschichten,
  e2e in drei Shards 546 von 547 grün; der eine rote Test (`admin-folder-browser.spec.ts:151`, Fokus nach Esc, ohne
  Bezug zum Radio) lief danach mit `--repeat-each 3` 24 von 24 grün: ein Flake unter Last. Danach Versionsstellen auf
  1.19.0 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`, `deploy/README.md`,
  `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`) und `task check:fast` grün.
- **Offen für die Abnahme auf CT 190:** siehe `docs/perf/radio.md` Abschnitt 4; iPhone weiterhin ungetestet.

## Release 1.18.2 (8. November 2026): Radio-Verwaltung ohne Wartezeit

Patch ohne Vertragsänderung (Vertrag bleibt 1.18.0), keine Migration. Zweig `claude/radio-station-reload`
ab `main` `e2e36082` (Release 1.18.1). Fix und Versionsstellen in einem Pull Request.

- Befund aus der Abnahme von Konzept 16 Stufe 1 auf CT 190 (1.18.1, 55 646 Sender): die Seite «Sender» der
  Radio-Verwaltung brauchte 15 s, das Ändern eines Senders 0,6 s, eine Senderliste mit neuen Logos bis 20 s.
- Ursache: das Nachladen eines einzelnen Senders in den Index nutzte die Abfragen des ganzen Katalogs
  (`station_id = ? OR ? IS NULL`, Rangfolge über alle Streams), also rund 300 ms je Sender. Die
  Verwaltungsliste lädt 50 Sender einzeln, die Logo-Warteschlange jeden gelisteten Sender.
- Fix: eigene Abfragen für einen Sender über seine Schlüssel (`GetRadioStationForIndex`,
  `ListRadioStationFacetsByStation`, `ListRadioStationTags`, `ListRadioStationLocks`). Ein Test vergleicht
  jeden einzelnen Eintrag mit dem vollen Laden und prüft die Abfragepläne auf Tabellenscans.
- Messung (Entwicklungsrechner, 40 000 Sender, eine Verwaltungsseite mit 50 Sendern): vorher 4,8 s,
  nachher 13 ms (`BenchmarkAdminStationsLarge`).
- Versionsstellen auf 1.18.2 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).

## Release 1.18.1 (8. November 2026): ganzer Radiokatalog

Patch ohne Vertragsänderung (Vertrag bleibt 1.18.0), keine Migration. Release ab `main` nach PR #116
(Merge `ddfc61ec`), Zweig `claude/release-1.18.1`. Release auf Marcos Wort vom 8. November 2026.

- Radio Browser antwortet auf `/json/stations` ohne `limit` nur mit den ersten 1000 Einträgen. CT 190 hatte
  mit 1.17.0 deshalb nur 986 Sender (`entries=998`), kaum Schweizer. `catalogStationsPath` fragt jetzt mit
  `limit=1000000`: rund 63 500 Sender, davon 661 mit `countrycode=CH`, etwa 75 MB. Der Testkatalog in
  `sync_test.go` lehnt eine Anfrage ohne `limit` ab.
- Bestehende Installationen bekommen die fehlenden Sender beim nächsten Abgleich (täglich ab 04:30 oder
  «Jetzt abgleichen» auf der Seite Radio).
- Versionsstellen auf 1.18.1 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).

## Update, das immer durchgeht (Vertrag 1.18.0, 8. November 2026)

Zweig `claude/manifest-fallback` ab `main` `216ea50a` (Release 1.17.0). Vertrag **1.18.0, additiv**, keine
Migration. Entscheide im Nachtrag vom 8. November 2026 in ADR 0024.

Anlass: Am 8. November 2026 meldete die Update-Prüfung auf CT 190 «Letzte Prüfung fehlgeschlagen», weil
GitHub die Download-Adresse der Releases stundenlang mit 504 beantwortete (auch für fremde Projekte), während
API, Ablage der Anhänge und `ghcr.io` liefen. Marco verteilt Slouchcat weltweit und kann auf keinen Server
zugreifen; er hat entschieden, alle Lücken des Update-Wegs in einem Zug zu schliessen. Ein Architektur-Audit
fand dazu: Der Updater aktualisierte sich nie, Compose-Dateien reisten nie mit, nirgends gab es eine
Wiederholung, alte Images blieben liegen, Vorabversionen konnten «latest» werden.

- **Release-Dateien lesen** (`updater.FetchReleaseFile`): zwei Versuche, danach GitHub-API (latest und Tag),
  nur Anhänge desselben Repositorys; Fehler nennt beide Wege.
- **Selbstupdate des Updaters** über einen Hilfscontainer aus dem neuen Image; Rückkehr zur alten Version,
  wenn der neue nicht stabil läuft; höchstens ein Versuch je Version und 6 h.
- **Compose-Dateien reisen mit** (`deploy`, `deployKnown` im Manifest): ersetzt wird nur eine Datei, die seit
  einem Release unverändert ist, mit Sicherung und Rücknahme; eine selbst geänderte bleibt liegen.
- **Pull** bis dreimal, Grund in der Meldung, `disk_full`; **Aufräumen** alter Images ausser der Vorversion.
- **Release-Lauf**: nur die höchste `vX.Y.Z` wird «latest» und `:latest`; Vorabversionen bleiben Vorabversion.
- **Karte**: letzte erfolgreiche Prüfung, Version des Updaters, Warnung mit Befehl für Updater vor 1.18.0.
- **Neustartschleife**: Docker meldet einen Container zwischen zwei Neustarts als `running` und
  `restarting`; der Updater wartete deshalb die vollen 10 min. Jetzt gibt er nach drei Neustarts auf.

**Prüfung:** Zwei Reviews (Architektur-Audit, Code-Review mit Nachprüfung, APPROVE). `task ci` auf
`9c303e64`: Server grün; Web, Storybook (392), Build und e2e (537 in 3 Shards) grün; ein Radio-Test
(`useRadio.test.tsx` «shows the code of a start the server refused») fiel einmal unter Last und lief danach
fünfmal grün; er stammt aus dem Webradio und ist ein Flake. Danach `task check:fast` und gezielte Tests.

**Abnahme auf CT 190** (8. November 2026, mit Test-Images 1.17.90–1.17.93 aus einer lokalen Registry und
einem Test-Manifest über https mit eigener CA):
- Lauf 1: Update 1.17.90 → 1.17.91 in 3 s `done`; `compose.yaml` und `compose.updater.yaml` ersetzt (Sicherung
  `.bak-vor-1.17.91`), `compose.intel.yaml` gleich und unberührt; der Updater hob sich selbst auf 1.17.91, der
  Hilfscontainer entfernte sich; Aufräumen behielt Server 1.17.91 und 1.17.90.
- Lauf 2: eigene Änderung in `compose.yaml` blieb liegen, Meldung «has own changes»; Selbstupdate auf einen
  absichtlich kaputten Updater 1.17.92: nach 60 s zurück auf 1.17.91, keine Schleife.
- Lauf 3: Server 1.17.93 in der Neustartschleife → Rücknahme auf 1.17.92, `compose.yaml` wiederhergestellt;
  zuerst nach 10 min, mit dem Fix `93d00976` nach 11 s.
- Danach CT 190 zurück auf Release 1.17.0 mit Updater 1.16.0, Testteile entfernt; Sicherungen in
  `/root/abnahme118` auf dem CT.

**Für bestehende Installationen:** Ein Updater vor 1.18.0 hebt sich nicht selbst; einmal von Hand heben
(Befehl auf der Karte und in `docs/INSTALLATION.md`). Danach folgt er dem Server.

## Release 1.17.0 (8. November 2026): Webradio, Stufe 1

Release ab `main` nach PR #113 (Merge `a2598bea`, Konzept 16 Stufe 1). Vertrag **1.17.0, additiv**,
**Migration 00038**. Merge und Tag auf Marcos Wort vom 8. November 2026.

- Versionsstellen auf 1.17.0 im Zweig `claude/release-1.17.0` (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/compose.updater.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`,
  `docs/dev/HANDOVER.md`).
- Die Compose-Datei hat neu eine `tmpfs` `/run/slouchcat/radio` (564 MB). Wer nur das Image hebt
  (Updater), behält die alte Compose-Datei: Radio spielt dann nur live, die Verwaltung warnt. CT 190
  bekommt die `tmpfs` von Hand.

## Konzept 16 Stufe 1 «Webradio: Hören» (7. November 2026): gemergt (PR #113)

Zweig `claude/webradio-stufe1` ab `main` `2bfa9979` (Release 1.16.1). **Vertrag 1.17.0 additiv,
Migration 00038**, Frage 23, ADR 0025. Bau auf Marcos Wort vom 7. November 2026, nach Plan in drei Spuren
(Relay, Katalog, Web) mit Kritiker-Review des Plans, Code-Review und Security-Review; alle Befunde behoben.

- **Katalog:** ganzer Radio-Browser-Katalog (Daten gemeinfrei), täglicher Abgleich `radio.catalog.sync`
  im Fenster ab 04:30, erster Lauf 10 Minuten nach dem Start bei leerem Katalog; stabile Kennung über
  `radio_station_aliases`; Einordnung in Land, Region, Sprache, Genre, Sendeart, Stimmung und Qualität
  über eingebettete Regeln (`server/internal/radio/rules/default.json`); Schutz gegen eine zu kurze Liste
  eines Spiegels.
- **Weiterleitung:** eigener Go-Leser (ICY, Shoutcast v1, HLS, Ogg-Titel) über `netguard`, ffmpeg nur
  zwischen `pipe:0` und `pipe:1` (AAC kopiert mit `+delay_moov`, sonst AAC 96–192 kbit/s), Stücke und
  Delta-Listen aus Go in die `tmpfs` `/run/slouchcat/radio`; ohne `tmpfs` nur live. Budget 512 MB,
  höchstens 10 Sender, 2 Minuten Nachlauf. Hör-Sitzungen mit Token je Sender (`rt`, geschwärzt), Hörzeit
  je Viertelstunde im Tageslimit (K-5), nicht in den Stream-Grenzen (W-8).
- **App:** Seite `/radio` (Variante A) mit Suche, Schnellfiltern, Filtern mit Zählern, Sortierung und
  Favoriten; Standardland je Profil aus der Zeitzone des Servers; Radio-Player auf App-Ebene mit
  Mini-Player und «Jetzt läuft». **Verwaltung** `/admin/radio` mit Reitern Übersicht, Sender,
  Einstellungen.
- **Container:** `deploy/compose.yaml` bekommt die `tmpfs` für die Puffer; ältere Compose-Dateien spielen
  nur live.
- **Tests:** Test-Sender und Testkatalog nur im Build `bin/slouchcat-e2e` (Tag `radiotest`); drei
  Playwright-Specs mit Tastaturprüfung; eingefrorener Stand `testdata/db/webradio.sql`.
- **Offen für die Abnahme auf CT 190:** Messungen nach `docs/perf/radio.md` (erster Ton, Liste und
  Suche, Abgleich, CPU und RAM je Relay), `+delay_moov` mit dem ffmpeg im Container, iPhone mit
  gesperrtem Bildschirm, Schweizer Sender trotz «gestört» bei Radio Browser (Prüfung aus Deutschland,
  ADR 0025 «Folgen»). Stufe 2 (Zeitversatz-Regler, Cover, Startseiten-Reihe, Regeln, eigene Sender) folgt
  danach.

## Release 1.16.1 (7. November 2026): Ruckler beim Remux

Patch ohne Vertragsänderung (Vertrag bleibt 1.16.0), keine Migration. Zweig `claude/remux-seams`.

Marco sah beim Schauen von Silo S03E09 (HEVC aus MKV, EAC3 zu AAC, Remux) gelegentliche Mikroruckler.
Diagnose an CT 190, unabhängige Zweitmeinung und eine Messung im Browser (Firefox,
`requestVideoFrameCallback`): Alle drei markierten Ruckler lagen 0,6–0,9 s nach einem ffmpeg-Neustart.

- **Ton-Lücke an jedem Neustart** (etwa 134 ms, beim normalen Schauen rund jede Minute wegen
  `MaxAhead`): Der Eingangs-Seek landete auf dem Keyframe der Grenze, der neue Lauf las keinen Ton davor.
  Jetzt sucht der Eingang den letzten Keyframe vor dem Ausgabe-Seek; der Ton überlappt die Naht.
- **Keyframe drei Frames zu früh** an fast jeder zweiten Grenze (mp4-Muxer, Paketdauer vor dem Keyframe
  zwei Frames): `setts` setzt die Paketdauern des kopierten Videos auf den Abstand zur nächsten
  Dekodierzeit; `-copytb 1` verhindert, dass ffmpeg 6.1 die Zeitstempel dabei rundet.
- Tests `TestHLSRemuxSeams`, `TestRemuxInputSeek`; Review APPROVE (Auflagen umgesetzt); Einzelheiten im Nachtrag von ADR 0003. Nachmessung mit den neuen Argumenten
  an der Originaldatei im Container (ffmpeg 7.1.4-Jellyfin): keine Muxer-Warnung, 40 von 40 Grenzen exakt,
  Naht 116 ms Überlappung statt 134 ms Lücke.
- Nebenbefund, nicht behoben: Das Herauslösen eingebetteter Text-Untertitel (`ffmpeg webvtt`) bricht bei
  grossen Dateien auf dem langsamen NAS nach 60 s ab (`signal: killed`, 500); bei Silo S03E09 fehlten so
  die deutschen Forced-Untertitel.
- Versionsstellen auf 1.16.1 (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`,
  `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`).

## Release 1.16.0 (7. November 2026): veröffentlicht

Release ab `main` nach PR #108 (Konzept 15, Stufe 4). Vertrag **1.16.0, additiv**, keine Migration.
Neu ist das zweite Image `ghcr.io/slouchcat/slouchcat-updater` (Updater-Begleiter, ADR 0024).

- Versionsstellen auf 1.16.0 im Zweig `claude/release-1.16.0` (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`),
  gemergt als **PR #109** (Merge `266415ba`).
- Tag `v1.16.0` von Marco auf `266415ba` gesetzt (7. November 2026, Release-Notes
  `release-notes-1.16.0.txt`). Release-Lauf `42385465442` grün, GitHub-Release um 16:18
  veröffentlicht. Das Manifest trägt erstmals das Feld `image`
  (`ghcr.io/slouchcat/slouchcat@sha256:84361004…`). Beide Images lassen sich ohne Anmeldung ziehen;
  das neue Paket `slouchcat-updater` war ohne Handgriff öffentlich.
- **CT 190 hat sich selbst auf 1.16.0 gehoben:** Updater auf sein Release-Image 1.16.0, Testdatei
  `compose.abnahme.yaml` entfernt, dann der Auftrag an den Updater (1.15.0 hat noch keinen Knopf).
  Echtes Manifest von GitHub, Digest geprüft, `done` nach 13 s; 1.16.0 schrieb `server.json` selbst
  (Schema 37, keine Migration). Sicherung `.env.bak-vor-1.16.0` (→ 1.15.0). `COMPOSE_FILE` ist jetzt
  `compose.yaml:compose.ct.yaml:compose.intel.yaml:compose.updater.yaml`; Port 8096 und GPU wie
  vorher, 0 ERROR. Testimages, Bau- und Storybook-Ordner der Abnahme, Build-Cache (2,1 GB), Zweige
  und Schritt-Klone der Stufe 4 sind aufgeräumt.

## Konzept 15 «Feinschliff», Stufe 4: gemergt und auf CT 190 abgenommen (7. November 2026)

Zweig `claude/feinschliff-stufe4` ab `main` `88d03c11` (Release 1.15.0 veröffentlicht). Geplant als
Release **1.16.0**: Vertrag **1.16.0, additiv**, **keine Migration**. Neue **ADR 0024
«Updater-Begleiter»**; Spec A-5 erweitert; `CLAUDE.md` Regel 3 mit der benannten Ausnahme
`server/cmd/updater` (Lint erlaubt dort nur `exec.CommandContext`).

- **P-8 Updater-Begleiter** `server/cmd/updater`, eigenes Image `ghcr.io/slouchcat/slouchcat-updater`
  (`deploy/Dockerfile.updater` auf `docker:29.9.3-cli`, per Digest gepinnt), freiwillig über die
  Override-Datei `deploy/compose.updater.yaml` (statt nur eines Profils: der Server braucht eine
  Einhängung und eine Variable). Nur der Updater hat `/var/run/docker.sock`; `deploy/` ist unter
  demselben Pfad eingehängt (`SLOUCHCAT_DEPLOY_DIR`), `./config` und `./cache` sind darin mit
  schreibgeschütztem tmpfs überdeckt. Kein offener Port, Bearer-Token in `deploy/updater/token`.
  Ablauf: Manifest (nur https) prüfen, neuere Version und Digest Pflicht, `.env` sichern
  (`.env.bak-vor-<X>`, `0600`, der Updater löscht nie eine Sicherung), nur den Wert `SLOUCHCAT_VERSION` ändern, Compose mit
  genau den Dateien aus den Labels des laufenden Containers (`config --format json`, `pull`,
  `up -d --no-deps --no-build`), Digest prüfen, bis 10 min selbst auf «healthy» warten (kein
  `--wait`: der Healthcheck meldet eine lange Migration nach 16 s als krank). Ohne Migration nimmt er
  ein gescheitertes Update zurück, mit Migration meldet er nur die Sicherung (F-14). Nach einem
  Stopp oder Neustart des Updaters macht er beim nächsten Start weiter, ohne zurückzunehmen.
- **Server und Vertrag:** `SLOUCHCAT_UPDATER_URL`; `server.json` vor und nach den Migrationen
  (Hooks in `store.Options.Schema`; ein zweiter Start derselben Version behält den ersten Stand und
  die erste Sicherung, die nie weggeräumt wird); `UpdateState.updaterConfigured` und
  `updaterAvailable`, `UpdateState.install` (`UpdateInstallStatus`); `POST /admin/update/install`
  (202, 409 `update_running`/`backup_busy`/`restart_pending`, 422 mit dem Grund des Updaters, 503
  `updater_unavailable`) und `GET /admin/update/status` (liest `state.json` direkt). Neustart,
  Sicherung und Wiederherstellung antworten während eines Updates 409 `update_running`. Ein
  gescheitertes oder zurückgenommenes Update meldet der Server einmal als Ereignis «Fehler»
  (Einstellung `update_install_reported`).
- **Karte «Server»:** «Update auf X installieren» mit Release-Notizen im Bestätigungsdialog, danach
  die Phasen (Herunterladen, Neustart, Gesundheitsprüfung), Neuladen, sobald die neue Version
  antwortet; Ergebnis bleibt sichtbar. Ohne Updater (oder bei `no_compose_labels`,
  `outside_deploy_dir`) die Schritte von Hand zum Kopieren (Rückfall C).
- **Release-Lauf:** baut, veröffentlicht und attestiert auch das Updater-Image; das Manifest bekommt
  das Feld `image` (`ghcr.io/slouchcat/slouchcat@sha256:…`). `ci.yml` baut das Updater-Image mit.
  Das neue Paket `slouchcat-updater` muss nach dem ersten Release einmal von Hand öffentlich
  gemacht werden (Kopf von `release.yml`).
- **Reviews** (OMC-Code-Reviewer und Verifier): Updater REQUEST CHANGES (2 High: `config --images`
  listete wegen `depends_on` zwei Images, jedes Update wäre gescheitert; `chown` über einen Pfad im
  vom Server beschreibbaren Ordner hätte einem übernommenen Server Root auf dem Gastgeber geben
  können. 4 Medium, 9 Low); Server und Karte REQUEST CHANGES (1 High: `server.json` verlor beim
  zweiten Start den Beweis der Migration. 5 Medium, 9 Low); Verifier: alle behoben, 6 weitere Low
  ebenfalls behoben. Ein versehentlich mitgeschriebenes Programm `server/updater` (11 MB) wurde vor
  dem Push aus allen Commits entfernt, `.gitignore` ergänzt.
- **Bildspeicher geprüft:** Nach `docker compose pull` zeigt `RepoDigests` den Index-Digest des
  Release-Laufs, mit dem containerd-Speicher und mit dem klassischen. Ein echtes Update 1.1.0 →
  1.15.0 lief lokal mit einem eigenen https-Manifest durch (`done` nach 12 s).

**Belege auf `b10945c1`** (Inhalt gleich `d1bb86ed`, vor den letzten sieben Low-Fixes): `task ci`
grün bis auf Storybook: 371 gleich, **1 neue Story ohne Vergleichsbild**
(`ui-confirmdialog--with-details`); Go alle Pakete ok, Vitest 1504, api-client 4, design-tokens 2.
e2e `task build` + `task ci:e2e:parallel`: **522/523**, `admin-picks.spec.ts:98` (Firefox) einzeln
grün. Nach den Low-Fixes (`aa3abad3`): gezielte Go-Tests, `-race -count=3 ./cmd/updater/`, Lint,
`task check:fast`, AdminHomePage-Vitest 56/56 und `task e2e:quick -- e2e/admin-home.spec.ts` 9/9 grün.

**Abnahme auf CT 190 (7. November 2026):** Vergleichsbild `ui-confirmdialog--with-details` auf CT 190
geschossen (`66c3703f`, 367 passed). Testimage aus `66c3703f` mit der Version **1.14.99** (damit 1.15.0
als neuer gilt) und Updater-Image `abnahme-66c3703`, eingerichtet mit `compose.updater.yaml` und einer
Testdatei `compose.abnahme.yaml` (Test-Manifest über https mit eigener CA, Version 1.15.0 und dem echten
Index-Digest von 1.15.0). Port 8096, `/dev/dri` und Gruppe 993 standen danach wie vorher; im Updater ist
`config` leer und schreibgeschützt. Marco hat zweimal auf «Update auf 1.15.0 installieren» geklickt:

- **Lauf 1, Rücknahme:** Herunterladen, Digest, Neustart in 2 s; 1.15.0 lief gesund, schrieb aber
  (als Release vor 1.16) kein `server.json`. Nach 10 min nahm der Updater das Update zurück
  (`rolled_back`), 1.14.99 lief wieder, der Server meldete einmal das Ereignis «Fehler».
- **Lauf 2, Erfolg:** dasselbe, `server.json` für 1.15.0 von Hand geschrieben, eine Sekunde später
  `done`; CT 190 läuft seither auf Release 1.15.0.
- **Befunde und Fixes:** Der Updater löschte alle `.env.bak-vor-*` ausser den fünf neuesten (auf CT 190
  rund 20 von Hand) und überschrieb eine gleichnamige Sicherung: er löscht und ersetzt jetzt keine
  Sicherung mehr, sondern wählt `-2`, `-3`, … (`242ca4de`, `2a3a68de`). Die Meldung nach der Wartezeit
  unterscheidet jetzt «läuft gesund, meldet sich aber nicht» von «wird nicht gesund» (`af3a6607`).

Marco hat Stufe 4 am 7. November 2026 freigegeben.

Die GitHub-CI fand auf dem Zweig einen Testfehler, der nur dort auftrat: In Firefox übernahm der
Service Worker die Seite mitten in `metadata-editor.spec.ts:539`, und die Test-Attrappe für
`/api/v1/home` griff nicht mehr. Die Testdatei blockiert jetzt den Service Worker wie zehn andere
(`1f9fe1fb`; CI-Teillauf 1/6 lokal 99/99). Gemergt als **PR #108** (Merge `a96e196f`, GitHub-CI 19/19
grün auf `1f9fe1fb`).

Veröffentlicht als Release 1.16.0 (siehe oben).

## Release 1.15.0 (7. November 2026): veröffentlicht

Release ab `main` nach PR #104 (Konzept 15, Stufe 3). Vertrag **1.15.0, brechend für `getHome` und
`setHomeRows`** (Web-App und Server kommen im selben Image), Migrationen
**`00035_home_rows_libraries.sql`**, **`00036_item_text_sort_title.sql`** und
**`00037_items_top_added.sql`**: der Weg zurück auf 1.14.0 geht nur über die Datenbanksicherung, die
der Server vor der Migration schreibt (`/config/backups/pre-migration-…`).

- Versionsstellen auf 1.15.0 im Zweig `claude/release-1.15.0` (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`),
  gemergt als **PR #105** (Merge `d70be9b1`).
- Tag `v1.15.0` von Marco auf `d70be9b1` gesetzt (7. November 2026, Release-Notes
  `release-notes-1.15.0.txt`). Release-Lauf `42358123485` grün, GitHub-Release um 10:06
  veröffentlicht.
- CT 190 läuft auf Image `1.15.0` (Sicherung `.env.bak-vor-1.15.0`; die Migrationen 00035 bis 00037
  liefen dort schon bei den Testimages, DB-Sicherungen
  `pre-migration-v1.14.0-42-g3429ef3b-20261106T225800.002Z.db` und
  `pre-migration-v1.14.0-47-g8251b6cf-20261106T233749.740Z.db`). Zweige, Schritt-Klone und
  Zwischen-Images der Stufe 3 sind aufgeräumt.

## Konzept 15 «Feinschliff», Stufe 3: veröffentlicht als 1.15.0 (7. November 2026)

Zweig `claude/feinschliff-stufe3` ab `main` `d2361e54` (Release 1.14.0 veröffentlicht). Geplant als
Release **1.15.0**: Vertrag **1.15.0, brechend für `getHome` und `setHomeRows`** (Web-App und Server
kommen im selben Image), Migrationen **`00035_home_rows_libraries.sql`** und
**`00036_item_text_sort_title.sql`** (Nachtrag in Konzept 15, 7.5) und **`00037_items_top_added.sql`**
(Teilindex für die Startseite). Der Weg zurück auf 1.14.0 geht nur über die Datenbanksicherung vor der
Migration.

- **P-6 Metadaten bearbeiten:** Stift «Metadaten bearbeiten» auf der Detailseite von Film, Serie,
  Staffel und Folge (ersetzt «Verwalten»; Podcasts, Hörbücher und Extras behalten «Verwalten») und
  auf den Covern im Bibliotheksraster (zweiter Tab-Halt neben dem Link, nur mit Zeiger, nicht auf
  Geräten ohne Hover), nur für den Server-Administrator. Dialog mit vier Reitern: **Bilder**
  (Vorschläge mit Filter nach Anbieter und Sprache, eigenes Bild hochladen, «Zurück auf
  automatisch» entfernt auch ein hochgeladenes Bild; Folgenbild nur mit der Einstellung
  «Folgenbilder»), **Metadaten** (Titel, Originaltitel, Sortiertitel, Jahr, Datum, Slogan,
  Beschreibung, Genres, Freigabe, Originalsprache, je Feld Herkunft und Schloss), **Zuordnen**
  (bei Staffeln und Folgen ein Hinweis) und **Aktualisieren** (mit «Vorher alle Sperren aufheben»).
  Ungespeicherte Änderungen fragen vor dem Schliessen nach.
- **Server und Vertrag P-6:** Sperren je Sprache (`title:de`, `overview:de`, `tagline:de`,
  `sort_title:de`; alte Sperren ohne Sprache gelten weiter für alle Sprachen, beim Aufheben bleiben
  die anderen Sprachen gesperrt), `PATCH /admin/items/{id}/metadata`, `GET /admin/genres`,
  `POST /admin/items/{id}/refresh` mit `{unlockAll}`, `PUT /admin/items/{id}/images/{kind}/upload`
  (`http.Handler`, höchstens 20 MB, JPEG/PNG/WebP nach Inhalt, höchstens 50 Megapixel, ffmpeg mit
  `-max_pixels`; erst skalieren, dann sperren), `AdminItem.metadata` und `AdminItem.imageKinds`,
  Folgenstills von TMDB. Ein Upload wartet auf ein laufendes `image.fetch` desselben Titels.
- **P-7 Bibliotheken auf der Startseite:** Kachelreihe «Meine Medien» und je Bibliothek «Neu in …»,
  Kennung `id` je Reihe (`library:<id>`), höchstens **15 sichtbare** Reihen (422
  `too_many_visible`), fehlende Zeilen behalten ihren Platz. Ab Werk ausgeblendet; neue
  Bibliotheken bekommen ihre Reihe per Trigger. Eingefrorener Stand `testdata/db/startseitenreihen.sql`.
- **Reviews** (OMC-Code-Reviewer, zwei Durchgänge): Server und P-7 REQUEST CHANGES (1 High: kaputtes
  Bild nach gültigem Kopf, 1 Medium: WebP-VP8X umging die Pixelgrenze, 5 Low, Rennen mit
  `image.fetch`), Dialog REQUEST CHANGES (1 High: Vorschau des hochgeladenen Bilds fehlte, 4 Medium,
  11 Low). Alle behoben.
- **Wackeltests aus `main` behoben:** `TestQueueKeyframesForDownloadWindow` (unsortierte
  Erwartung), `TestScanbenchSmallTree` (Abbruch nach 1 ms kam unter Last zu spät),
  `AdminItemPage.test.tsx` Originalsprache (zweiter Klick während des ersten Speicherns).
- **Messung** `docs/perf/feinschliff.md` Abschnitt 3: Auf CT 190 brauchte `GET /home` mit 13
  sichtbaren Reihen zuerst **p95 617 ms** (P-11: 300 ms). Ursache: «Neu hinzugefügt», «Meine Medien»
  und die Genres durchsuchten alle rund 70 000 Einträge von `items` samt Folgen und Podcastfolgen.
  Umbau: Teilindex `items_top_added` (Migration 00037), Genres ab den sichtbaren Titeln, «Neu in …»
  sortiert nur die neuesten Titel, Kacheln gebündelt, Reihen nebeneinander (höchstens vier). Nachher
  auf CT 190 (`feinschliff3-8251b6c`): **p50 63,5 ms, p95 66,4 ms**. Die Startseite liefert für alle
  vier Profile dieselben Daten wie vorher.

**Belege auf `04a6e8a8`:** `task ci` grün bis auf Storybook: 360 gleich, **9 neue Stories ohne
Vergleichsbild** (`ui-editordialog--with-tabs`, `--landscape`, `ui-librarytile--default`,
`--focused`, `--few-titles`, `--long-name`, `ui-locktoggle--states`, `--toggling`,
`ui-textfield--with-suggestions`); Go alle Pakete ok, Vitest 1470, api-client 4, design-tokens 2.
e2e `task build` + `task ci:e2e:parallel`: **505/507**; `admin-libraries.spec.ts:417` (Chromium)
einzeln grün, `metadata-editor.spec.ts:86` (Firefox) war ein Testfehler (headless Firefox springt
am Seitenende nicht zum Anfang) und ist mit `e9fd70f8` behoben (`task e2e:quick --
e2e/metadata-editor.spec.ts --project=firefox` dreimal 12 passed, Chromium 8 passed).

**Abnahme auf CT 190 (7. November 2026):** Marco hat drei Runden auf CT 190 geprüft und am Ende
freigegeben. Aus der Abnahme kamen drei Änderungen (Entscheidungsprotokoll vom 7. November 2026,
Konzept 15, 7.5):

- **Stift direkt auf dem Cover:** auf der Detailseite oben rechts auf dem Poster statt in der
  Knopfzeile, am Handy über dem Hintergrundbild. Im Bibliotheksraster ist er immer sichtbar, auch
  auf Touch-Geräten.
- **Stift auf den Covern der Startseite:** auf allen Titelkarten, nicht auf Kacheln «Meine Medien»,
  Sammlungen und Genres. Auf «Weiterschauen» bearbeitet er die Serie. Alle Stifte erscheinen nur für
  den Server-Administrator.
- **Dialog fest 90 % der Fensterhöhe:** Die Reiter «Zuordnen» und «Aktualisieren» verschieben das
  Fenster nicht mehr.

CT 190 lief zur Abnahme auf `feinschliff3-23b2f0a`. Die GitHub-CI auf `23b2f0a4` fand einen Testfehler
in `episode.spec.ts:72`: Der Stift ist auf der Folgenseite ein neuer Tab-Halt vor «Abspielen». Der Test
ist angepasst wie `detail.spec.ts` (`task e2e:quick -- e2e/episode.spec.ts` 5 passed, Firefox 1
passed).

Gemergt als **PR #104** (Merge `69308bd7`, GitHub-CI 19/19 grün auf `c681ac6c`).

## Release 1.14.0 (6. November 2026): veröffentlicht

Release ab `main` nach PR #100 (Konzept 15, Stufe 2). Vertrag **1.14.0** (additiv), Migration
**`00034_job_windows.sql`**: der Weg zurück auf 1.13.2 geht nur über die Datenbanksicherung, die der
Server vor der Migration schreibt (`/config/backups/pre-migration-…`).

- Versionsstellen auf 1.14.0 im Zweig `claude/release-1.14.0` (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`),
  gemergt als **PR #101** (Merge `6a3d9eb5`).
- Tag `v1.14.0` von Marco auf `6a3d9eb5` gesetzt (6. November 2026, Release-Notes
  `release-notes-1.14.0.txt`). Release-Lauf `42287836155` grün, GitHub-Release um 21:24
  veröffentlicht.
- CT 190 läuft seit 21:27 auf Image `1.14.0` (Sicherung `.env.bak-vor-1.14.0`; Migration 00034 lief
  dort schon beim Testimage, DB-Sicherung
  `pre-migration-v1.13.2-21-g353f552a-20261106T185611.630Z.db`). Worktrees, Zweige und
  Zwischen-Images der Stufe 2 sind aufgeräumt.

## Konzept 15 «Feinschliff», Stufe 2: veröffentlicht als 1.14.0 (6. November 2026)

Zweig `claude/feinschliff-stufe2-26fc61` ab `main` `8ca83892` (Release 1.13.2). Geplant als Release
**1.14.0**: Vertrag **1.14.0 (additiv)**, Migration **`00034_job_windows.sql`**.

- **P-1 «Weiterschauen» je Serie:** eine Karte je Serie mit Serienposter, Serientitel und «S4 · F7 ·
  Noch 20 min» oder «S4 · F8 · Neu»; ein Klick führt zur Folge (F-1). Je Serie zählt der jüngste
  Fortschritt; ist die Folge fertig, zeigt die Karte die nächste nicht fertige sichtbare Folge,
  solange die letzte Aktivität höchstens 60 Tage zurückliegt (F-2, `visibility.NextEpisodeWindow`,
  geteilt mit den automatischen Downloads). Eine ganz fertige Serie fällt weg; Folgen ohne
  Staffel- oder Folgennummer haben keine nächste Folge (wie `episodeChain`). Vertrag: neues Feld
  **`ItemRef.seriesRef`** (Schema `SeriesRef`), abweichend vom Konzept nicht `series`, weil
  `ItemDetail.series` schon existiert. Die Vorabmalerei malt das Serienposter nur für die Reihe
  «Weiterschauen».
- **P-3 Zeitfenster (4.3):** `probe.keyframes`, `segments.detect` und `chapters.images` laufen nur
  im eingestellten Fenster (Verwaltung › Hintergrundjobs, aufgeklapptes Feld «Nur in einem
  Zeitfenster», ab Werk aus). Neu: `job_types.window_start/window_end`, `jobs.override_window`,
  `JobTypeInfo.windowable/window/windowTimeZone/windowOpensAt`, `JobRun.overridesWindow`,
  `PUT /admin/job-types/{type}/window` (409 `job_type_not_windowable`). Pause geht vor Fenster;
  Wiedergaben **und Offline-Downloads** (Marcos Entscheid «Download geht vor», Nachtrag zu
  Frage 22) starten trotzdem sofort; `override_pause` und die Grenze von drei bleiben. Die Spalte
  zeigt «wartet bis 01:00» nur, solange ein Auftrag ohne Ausnahme auf das Fenster wartet.
- **Review** (OMC-Code-Reviewer): APPROVE mit 1 Medium (M-1 Downloads, entschieden und umgesetzt)
  und 8 Low; L-1 bis L-5, L-7, L-8 behoben, L-6 (`seriesRef` an allen Folgen) bewusst belassen.
- **Messung** `docs/perf/feinschliff.md`: `ListContinueWatching` mit 10 000 Fortschrittszeilen
  p95 50,1 → 20,1 ms (Index-Weg über die Staffeln, `GROUP BY` statt Fensterfunktion).
- **Zeitzone:** Der Planer meldete die Zeitzone als «Local», auch mit gesetztem `TZ` (vorbestehend
  beim Zeitplan, bei der Abnahme auf CT 190 bemerkt). Er nimmt jetzt die Zone der Statistik
  (`admin.ResolveZone`), also z. B. «Europe/Zurich»; die Web-App fällt bei «Local» weiter auf die
  Zeitzone des Browsers zurück.
- **Storybook-Baseline** `ui-postercard--continue-episode` auf CT 190 erzeugt (355 gleich, 1 neu).

**Belege auf `269f2d23`:** `task ci` grün bis auf Storybook: 359 gleich, **1 neue Story ohne
Vergleichsbild** (`ui-postercard--continue-episode`); Go 36 Pakete ok, Vitest 1441, api-client 4,
design-tokens 2. e2e separat `task ci:e2e:parallel` (nach `task build`): **490/492**, die zwei
Firefox-Fehler (`admin-picks.spec.ts:98` Tab-Lauf, `downloads.spec.ts:44` Vorbereitung unter Last)
einzeln wiederholt grün (`task e2e:quick -- e2e/downloads.spec.ts e2e/admin-picks.spec.ts
--project=firefox`: 11 passed).

Abgenommen von Marco auf CT 190 (`feinschliff2-a6ea4c2`; Migration 00034 lief dort in 1,6 s),
gemergt als **PR #100** (Merge `cb759b49`, GitHub-CI 19/19 grün auf `a6ea4c2e`).

## Release 1.13.2 (6. November 2026): veröffentlicht

Release ab `main` nach PR #98 (Konzept 15, Stufe 1). Der Vertrag bleibt **1.13.0** (keine Änderung an
`api/openapi.yaml` seit `v1.13.0`), keine Migration.

- Versionsstellen auf 1.13.2 im Zweig `claude/release-1.13.2` (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`),
  gemergt als **PR #99** (Merge `8ca83892`).
- Tag `v1.13.2` von Marco auf `8ca83892` gesetzt (6. November 2026, Release-Notes
  `release-notes-1.13.2.txt`). Release-Lauf `42213787617` grün, GitHub-Release um 11:57
  veröffentlicht.
- CT 190 läuft seit 13:01 auf Image `1.13.2` (Sicherung `.env.bak-vor-1.13.2`). Worktrees, Zweige
  und Zwischen-Images der Stufe 1 sind aufgeräumt.

## Konzept 15 «Feinschliff», Stufe 1: veröffentlicht als 1.13.2 (6. November 2026)

Zweig `claude/feinschliff-stufe1` ab `main` `311a5117` (Merge von PR #97, Konzept 15). Geplant als
Release **1.13.2**: Vertrag bleibt **1.13.0**, keine Migration. Frage 22 im Entscheidungsprotokoll
(F-1 bis F-16); Hinweise in Konzept 08, ADR 0016, ADR 0017 und Spec E-9/A-5.

- **P-2 Beschreibung je Job:** nach Marcos Abnahme auf CT 190 (6. November 2026) **eigene Spalte
  «Beschreibung»** statt zweiter Zeile unter dem Namen: höchstens zwei Zeilen, danach «…», voller
  Satz als `title` und oben in der aufgeklappten Zeile; Texte `admin.jobs.types.<key>.description`
  für alle 24 Jobs. Bei 1280 px passen 23 von 24 ganz, ab 1440 px alle. S-5 bleibt streng 40 px,
  gemessen bei 1920 px, wo die Zeile einzeilig ist. Nebenbei behoben: «in 5 h 60 min» → «in 6 h».
- **P-3:** Ereignis-Jobs zeigen «automatisch» statt «bei Bedarf» und im aufgeklappten Feld einen
  Satz, warum sie keinen Zeitplan haben. «Kapitelbilder nachholen» und «Originalsprachen
  nachholen» sind Zeitplan-Jobs (ab Werk aus, 7 Tage, `jobs.SeedOff`). Zeitfenster (4.3) folgen in
  Stufe 2.
- **P-4:** neue Route `/admin/notifications` mit derselben `ChannelSettingsPage` und einem Verweis
  auf Integrationen; Gäste und Zweitprofile werden nach `/settings/notifications` umgeleitet, das
  für alle Konten bleibt. Der Link im E-Mail-Formular zeigt auf die neue Seite.
- **P-5 Endlosband:** Spotlight-Reihe dreht über CSS `order`, DOM-Reihenfolge fest,
  `aria-posinset`/`aria-setsize`, `holdEnds` nach sichtbarer Reihenfolge, Takt hält bei Fokus in der
  Reihe, kein Leerraum und kein Einrasten mehr in dieser Reihe.
- **Update-Prüfung:** Zeitlimit 20 s; nach einem Fehlschlag eines geplanten Laufs erneut nach
  15 min, 1 h und 6 h über den einmaligen Termin (`retryAt` im Zustand `update_state`, keine
  Migration). Ein früherer Termin des Administrators bleibt; ein Erfolg löscht nur den eigenen
  Termin. «Jetzt prüfen» auf der Karte zählt nicht mit; «Jetzt ausführen» auf der Jobs-Seite zählt
  mit (der Job kennt seine Herkunft nicht).
- **Review** (OMC-Code-Reviewer): REVISE mit 1 Medium (Richtungsmerker des Bands nach Umkehr
  mitten im Gleiten) und 9 Low; 7 behoben, nicht umgesetzt: Sommerzeit-Verschiebung des
  Termins, Animation beim Umkehren mitten im Gleiten, toter Zweig `triggerManual`.

**Belege auf `5ab72ed8`:** `task ci` grün bis auf Storybook: 357 gleich, **2 erwartete Abweichungen**
(`ui-herocarousel--active-poster`, `ui-herocarousel--paused`: gedrehte Reihe); Vitest 1430,
api-client 4, design-tokens 2, 36 Go-Pakete ok. e2e separat `task ci:e2e:parallel`: **488/488**
in 3 Shards (501 s).

Storybook-Baselines der zwei Bilder auf CT 190 neu geschossen (Marcos Wort, `/root/storybook-ct-k15`,
`--update-snapshots=changed`): 359 passed, nur diese zwei PNG geändert.

Abgenommen von Marco auf CT 190 (`feinschliff1-3410053`), gemergt als **PR #98** (Merge `84b30a98`). Entwurf `release-notes-1.13.2.txt` im
Wurzelordner (unversioniert).

## Release 1.13.1 (5. November 2026)

Patch-Release ab `main` nach PR #93. Der Vertrag bleibt **1.13.0** (keine Änderung an
`api/openapi.yaml` seit `v1.13.0`), keine Migration.

- **PR #79** (Merge `f2f12b3`): Der Scanner hält eine neue Datei mit der Inode einer eben gelöschten
  Datei gleicher Grösse nicht mehr für die verschobene alte (Abschnitt unten).
- **PR #92** (Merge `ad76bbc`): e2e-Test des Offline-Players wartet vor den Pfeiltasten der
  Werkzeugleiste (Firefox-Wackler).
- **PR #93** (Merge `66940d2`): CI-Actions auf `setup-go` 7.0.0, `cache` 6.1.0, `upload-artifact`
  7.0.2, `download-artifact` 8.0.2, `attest-build-provenance` 4.2.2 (mit
  `create-storage-record: false`); Dependabot prüft auch `.github/actions/*`.
- Versionsstellen auf 1.13.1 im Zweig `claude/release-1.13.1` (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`), Tag
  `v1.13.1` setzt Marco auf den Merge-Commit. Release-Notes: `release-notes-1.13.1.txt` im
  Wurzelordner (unversioniert).
- Beim Tag `v1.13.1` läuft der Attest-Schritt erstmals mit `attest-build-provenance` 4.2.2; den
  Release-Lauf darauf prüfen.

## Scanner: wiederverwendete Inode ist keine Verschiebung (gemergt 5. November 2026, in 1.13.1)

Zweig `claude/scanner-inode-reuse` ab `main` `cbf17fb`, `main` `ae0502b` (mit Idee 04) und
`58245ed` (Release 1.13.0) eingemergt; als **PR #79** gemergt (Merge `f2f12b3`, 5. November 2026),
veröffentlicht in 1.13.1. Der Scanner ordnete eine neue Datei einer bekannten zu, sobald (`dev`, `inode`, `size`)
übereinstimmten. ext4 vergibt die Inode einer eben gelöschten Datei neu; bei gleicher Grösse hielt
der Scanner die neue Datei für die verschobene alte und holte deren Titel zurück, statt einen neuen
anzulegen. Aufgefallen als wackliger
`TestRelinkFoldsOlderTwins` in PR #76 (Idee 04), dort nur in der Testhilfe `addFilm` entschärft
(jede Datei eigene Grösse); die Entschärfung bleibt.

- Fix in `planRoot`: Ein Treffer über die Inode gilt direkt nur bei gleicher `mtime` (eine
  Umbenennung behält sie, ein Umbenennen kostet also weiterhin kein Lesen). Bei anderer `mtime`
  entscheidet der `partial_hash`: gleich, dann dieselbe Datei; sonst geht es weiter wie bei einer
  neuen Datei (Abgleich über `partial_hash`, sonst neu). Die alte Datei fehlt dann, im Pfad-Scan
  erst, wenn ihr Ordner zum Scan gehört (sonst beim nächsten vollen Scan).
- Mehrere bekannte Dateien mit derselben Inode (die fehlende alte und die neue) sind alle
  Kandidaten; die mit gleicher `mtime` gewinnt.
- Ausnahmen, in denen die Inode wie bisher allein entscheidet: Die bekannte Datei hat keinen
  `partial_hash` (Hashen schlug damals fehl), oder die neue Datei lässt sich gerade nicht lesen
  (abgerissene Freigabe). So geht keine Datei verloren, und der Schwellwert für verlorene Dateien
  springt nicht an.
- Kosten: gehasht (128 KiB) wird zusätzlich nur eine Datei mit fremdem Pfad, bekannter Inode und
  neuer `mtime`; solche Dateien wurden vorher ohnehin neu geprüft (`ffprobe`).
- Grenzfall: Eine verschobene Datei, die am Ort im Kopf oder Ende umgeschrieben wurde (gleiche
  Grösse), gilt jetzt als neue Datei. Vorher galt sie als dieselbe.
- Test `TestScanReusedInodeIsNoMove`: gleiche Inode und Grösse, neuer Inhalt und neue `mtime`
  ergibt eine neue Datei mit neuem Titel (ohne Fix rot); verschoben und nur berührt bleibt
  dieselbe Datei; ohne alten `partial_hash` entscheidet die Inode. Paketbeschreibung in
  `server/internal/library/doc.go` angepasst.

## Konzept 14 «Schneller Wiedergabestart»: gemergt und auf CT 190 abgenommen (5. November 2026)

**Zweig `claude/wiedergabestart-89645e` ab `main` `c514ab1` (Release 1.12.0).** Marcos Freigabe des
Baus vom 5. November 2026. Vertrag **1.13.0** (additiv), Migration **00033**, Frage 20, ADR 0022.
Alle Entscheide des Baus in `docs/planning/14-wiedergabestart.md` 11.3.

- **Schritt 0:** Frage 20, ADR 0022 (Teilnachfolger von ADR 0003, Nachtrag zu ADR 0017); O-9 auf
  CT 190 nur lesend ausgelesen: alle 263 fehlgeschlagenen `probe.keyframes` sind `No such file or
  directory` aus einem NFS-Aussetzer am 31. Oktober 2026.
- **Schritt 1:** QSV und VAAPI im HLS-Zweig mit VBR `-b:v 0,75×R -maxrate R -bufsize 2×R`, QSV
  `-preset faster`, kein `-global_quality` mehr; Regel für kleine Raten; CBR der Downloads unverändert.
- **Schritt 2:** Paket `internal/mediaindex` (Matroska-Cues, MP4-Tabellen, Plausibilität), gehärtet
  gegen fremde Bytes, Fuzz-Ziele, Kreuztest gegen ffprobe in `transcode`.
- **Schritt 3:** Migration 00033 (`keyframes_source`, `override_pause`, `once_at`, Teilindizes),
  eingefrorener Stand `testdata/db/wiedergabestart.sql`; `probe.file` liest den Index vor der
  Schreibtransaktion aus dem Container und prüft ihn mit `Runner.VerifyKeyframes`; jedes Schreiben
  an die Dateiversion gebunden, Index je Version endgültig.
- **Schritt 4:** Pool `index` mit einem Arbeiter; Pause-Ausnahme für Wiedergabe-Aufträge (höchstens
  3, 24 h Ruhe nach Fehlschlag); einmaliger Termin für alle Zeitplan-Jobs; Volllese-Job mit
  Fehlerklassen; Jobart `keyframes.backfill` («Keyframe-Index nachholen»).
- **Schritt 5:** `Start` wartet nie auf einen Index (`KeyframeTimeout`, `WithKeyframeIndex`
  entfernt), Grund `keyframes_unavailable`; Rebuild nach Dateiwechsel antwortet 409
  `playback_source_changed`; Offline-Downloads lesen nie selbst und warten höchstens 24 h.
- **Schritt 6:** Vertrag 1.13.0 (`Library.keyframeIndex`, `JobSchedule.once`, `onceLocal`/`clearOnce`,
  Pool `index`, `JobRun.overridesPause`, `JobTypeInfo.overridesPauseForPlayback`, 409 an HLS und
  Untertiteln).
- **Schritt 7:** Grund auf der Stream-Kachel, Index-Abdeckung je Bibliothek, Karte «Keyframe-Index
  nachholen», «Einmalig am», Pausentexte; Player (hls.js und Safari) startet bei 409 einmal neu.
- **Reviews:** Welle A (1 M), B (1 M), C (0 M), D (1 M), Schluss-Review (APPROVE, 0 M); alle M- und
  m-Befunde behoben bis auf m-10 aus C (nur Kommentar) und den optionalen Aktivitätseintrag aus D.

**Belege (`task ci` auf `ea74b979`, 14 min):**

| Prüfung | Ergebnis |
|---|---|
| `ci:server` | Codegen, Lint, `go test` unter `-race`: 36 Pakete `ok` |
| `ci:web` | Lint, Vitest `1427 passed` |
| `ci:storybook` | `359 passed`, keine fehlende Baseline (kein Bauteil in `web/src/ui` geändert) |
| `build`, `ci:e2e:parallel` (3 Shards) | 484 von 484 (179, 154, 151) |
| Schluss-Fixes `1c03f7d5`, `18ade097` | `task check:fast` grün, gezielte Tests unter `-race` `ok`, Lint 0, `gen:check` sauber, e2e `hls` 2 passed |

Weitere Messwerte aus dem Bau: `probe.file` auf den lokalen Testmedien im Mittel 72 ms je Datei
(29–117 ms) inklusive Stichprobe; e2e-Remux von «H264 MKV Long» beim ersten Abspielen in 224 ms;
Prüfung der Obergrenze beim Einreihen 9,1 ms → 38 µs (50 000 wartende Jobs); Claim 5–10 % langsamer.

**Offen:**
- **Abnahme auf CT 190 am 5. November 2026 bestanden** (Image `wiedergabestart-68cefaf`, Migration
  00033 in 1,8 s; Sicherung `.env.bak-vor-wiedergabestart`): Silo S01E03 ohne Index startet mit
  `POST /play` in 16,6 ms statt 20 016 ms, der Index kommt trotz Pause in 193 ms aus den Cues, der
  zweite Start remuxt; Nachhol-Lauf 257 Dateien in 88 s, «ausstehend = 0» in allen Bibliotheken;
  Termin feuert pünktlich; QSV-Bild auf dem Handy scharf; QSV und VAAPI mit VBR statt CQP. Werte in
  `docs/perf/wiedergabestart.md`.
- **PR #90** auf Marcos Wort gemergt (`619d53cb`), GitHub-CI 19 von 19 grün.
- **Release 1.13.0:** Versionsstellen auf 1.13.0 im Zweig `claude/release-1.13.0`
  (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`,
  `docs/dev/HANDOVER.md`), Tag `v1.13.0` setzt Marco auf den Merge-Commit. Release-Notes:
  `release-notes-1.13.0.txt` im Wurzelordner (unversioniert wie 1.5.0 bis 1.12.0). Danach CT 190
  vom Zweig-Image `wiedergabestart-68cefaf` auf das Release-Image 1.13.0 (keine Migration mehr).
- Bekannte Grenzen: 4K-HDR auf QSV startet weiter in 2–3 s (CPU-Tonemapping); NVENC hält die Leiter
  nur im Mittel (O-19); Safari mangels Apple-Gerät nur mit Vitest geprüft.

## Konzept 13 «Abspielseite», Stufe 3 «Bilder»: gemergt und auf CT 190 abgenommen (5. November 2026)

**Zweig `claude/abspielseite-stufe3-992847` ab `main` `4022ba8` (Release 1.11.0).** Marcos Wort
«Wenn Stufe 2 abgeschlossen ist …, starte direkt Stufe 3». Vertrag **1.12.0** (additiv). Keine
Migration. Alle Entscheide des Baus in `docs/planning/13-abspielseite.md` 11.15 «Stufe 3».

- **Schritt 13:** `transcode.Chapters` für Film und Folge (Hörbücher, Podcasts, Extras
  unverändert): Titel, die nur eine Zeit oder «Chapter 12» sind, fallen weg (der Client zeigt
  «Kapitel 3»); unter vier Kapiteln und ab 30 Minuten Ersatzkapitel auf jeder vollen 10. Minute
  (`Chapter.auto`); ein echter Abspann (höchstens 15 Minuten, zweite Hälfte) bleibt. Wiedergabe und
  Download-Manifest nutzen dieselbe Funktion, ein gemeinsamer Mapper `toChapters`.
- **Schritt 14:** `Runner.GrabFrame` (Eingabe-Sprung, ein Bild, WebP 480 px, HDR/DV auf der CPU
  tonemappt, anamorph entzerrt, Schwarztest im selben Lauf, zweiter Versuch 10 s später); Jobarten
  `chapters.images` (Ereignis, Priorität 5) und `chapters.images_backfill` (nur von Hand, reiht mit
  Priorität 1 ein); Ablage `cache/chapters/<mediaFileId>-<probedAt>-<hash8>/`, Aufräumen im
  stündlichen `library.sweep`; Auslöser neue Datei nach fehlerfreiem Scan, Ende einer Wiedergabe
  (minütliche Aufräumrunde, 10 Minuten verzögert, wartet solange die Datei läuft) und neuer Probe;
  `getChapterImage` als `http.Handler` (`scoped`, 404 für alles Unsichtbare, versionierte URL mit
  `immutable`, sonst `no-cache` mit ETag), `Chapter.imageUrl` in `PlaybackInfo`.
- **Schritt 15:** Bildreihe im Reiter «Kapitel» (`ChapterCard` mit Bild, Nummer als Rückfall,
  «automatisch»), Kapitelbild im Feld über der Zeitleiste (`SeekBar`, feste 16:9-Box);
  Tastaturtest in `chapters.spec.ts`; Stories `UI/ChapterCard` «Images» und `UI/SeekBar`
  «PreviewImage», Baselines auf CT 190 geschossen (Marcos Wort).
- **Reviews:** Schritt 13 (0 M), Schritt 15 (2 M), Schritt 14 (4 M), Schluss-Review der Fixes
  (1 M), Kurz-Review (APPROVE); alle M- und die meisten m-Befunde behoben.
- **Marcos Entscheid beim Bau:** Backfill-Jobs mit Priorität 1, Ereignis-Jobs 5.

**Belege (`task ci` auf `01a5f04`, Storybook auf `8371246`):**

| Prüfung | Ergebnis |
|---|---|
| `ci:server` | Codegen, Lint, `go test` unter `-race`: 35 Pakete `ok` |
| `ci:web` | Lint, Vitest `1414 passed` |
| `ci:storybook` | erst `357 passed`, 2 fehlende Baselines; nach den Baselines (`8371246`) `359 passed` |
| `build`, `ci:e2e:parallel` (3 Shards) | 481 von 481 (157, 162, 162) |
| Nachzug `ed50794` (nur `library`, `jobs`) | `task check:fast` und gezielte Tests `ok`, golangci-lint 0, `gen:check` sauber |

**Abnahme und Merge:**
- **CT 190** auf `stufe3-b846c5a` (`v1.11.0-22-gb846c5a2`, auf dem CT gebaut nach
  `/root/build-b846c5a`), Sicherung `.env.bak-vor-stufe3`, davor Release 1.11.0. Keine Migration,
  Start `healthy`. Kapitelbilder für den Bestand entstehen erst nach dem Abspielen oder mit
  «Kapitelbilder nachholen» von Hand. Abgenommen von Marco am 5. November 2026.
- **PR #88** auf Marcos Wort gemergt (`d70ac4b`), GitHub-CI 19 von 19 grün.
- **Release 1.12.0:** Versionsstellen auf 1.12.0 im Zweig `claude/release-1.12.0`
  (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`,
  `docs/dev/HANDOVER.md`), Tag `v1.12.0` setzt Marco auf den Merge-Commit. Release-Notes:
  `release-notes-1.12.0.txt` im Wurzelordner (unversioniert wie 1.5.0 bis 1.11.0).

**Offen:**
- Bekannte Grenzen: keine Kapitelbilder offline und im Kapitelblatt des Handy-Layouts; Farben bei
  Dolby Vision Profil 5 können abweichen.

## Konzept 13 «Abspielseite», Stufe 2 «Sprache und Qualität»: gemergt und auf CT 190 abgenommen (4. November 2026)

**Zweig `claude/abspielseite-stufe2` ab `main` `d74b665` (Release 1.10.0).** Marcos Wort «Stelle
die CT190 bitte um und beginne danach Stufe2». Vertrag **1.11.0** (additiv, eine
Bedeutungsänderung: fehlendes oder leeres `subtitleTrack` heisst «Server wählt»). Migration
**00032**. Alle Entscheide des Baus in `docs/planning/13-abspielseite.md` 11.15.

- **Schritt 7:** Migration 00032 (Profilfelder Ton/Untertitel, `profile_series_tracks`,
  `items.original_language`, `tracks.is_hearing_impaired`, `playback_sessions` neu aufgebaut mit
  `original` und `2160p`), eingefrorener Stand `testdata/db/abspielseite.sql`, Vertrag 1.11.0,
  Operationen `getMyPlaybackPrefs`, `putMyPlaybackPrefs`, `resetMySeriesTracks`.
- **Schritt 8:** Originalsprache aus TMDB, TVDB und AniList in `metadata.fill`, sperrbar,
  `setItemOriginalLanguage` in der Verwaltung, Jobart `metadata.original_language_backfill`.
- **Schritt 9:** Paket `internal/trackpick` (Ton- und Untertitelregel nach 11.3, F-11, Gründe),
  Sprachtabelle (470 Einträge, Paritätstest mit dem Web-Client), Serienmerker (nur der geänderte
  Teil), `visibility.TrackContext`, Downloads nach derselben Regel, SDH aus Titel und
  Disposition; im Player «Aus» = `subtitleOff`, jeder Wechsel nennt beide Spuren, Schalter «Für
  diese Serie merken».
- **Schritt 10:** Vorbelegung neuer Profile an allen drei Stellen, Seite «Meine Wiedergabe»
  (`/settings/playback`), Felder im Profilformular, «Als Standard für dieses Profil» im
  Ton-Panel, leere Sprachlisten möglich («Originalton immer»).
- **Schritt 11:** eine Leiter (`transcode.Rungs`), `original` nach 11.5 (a)–(d), 2160p
  freigeschaltet (Backend und Tonemapping aus dem Manager), `QualityCap` (1080p–360p),
  Qualitätsliste im Zahnrad mit Merker je Gerät.
- **Schritt 12:** 2160p in `transcode` (Grenze je Backend, Kosten 5, 4K ab 2160 Zeilen oder 3840
  Breite, H.264-Level 4.1/4.2/5.1/5.2 aus Bildgrösse und Bildrate, Ausgabe in einer 16:9-Box).
  **Messung auf CT 190** in `docs/perf/13-abspielseite.md` 1: QSV, ein 2160p24-Strom 3,8-fache,
  zwei je 1,9-fache, 2160p60 1,4-fache Echtzeit, Kosten 5 bleiben.
- **Reviews:** je Welle ein `code-reviewer` (7; 8, 9, 12; Schluss-Review 9-Fixes, 10, 11); alle
  M-Befunde behoben.
- **Marcos Entscheide beim Bau:** 4K im Breitbild ab 3840 Breite; volle Bildspur vor SDH-Text bei
  «Immer» und «Fremdsprache».

**Belege (`task ci` auf `a29d5c7`, 12 min 44 s):**

| Prüfung | Ergebnis |
|---|---|
| `ci:server` | Codegen, Lint, `go test` unter `-race`: 35 Pakete `ok` |
| `ci:web` | Lint, Vitest `1406 passed` |
| `ci:storybook` | `357 passed` |
| `ci:e2e:parallel` (3 Shards) | 477 von 479; rot `profiles.spec.ts:380` in Chromium und Firefox (der neue «×» als Tab-Halt), behoben in `2fad41c`, danach `profiles` und `playback-settings` 18/18 in beiden Browsern |

**Abnahme und Merge:**
- **CT 190** auf `stufe2-8bcc359` (`v1.10.0-51-g8bcc359a`, auf dem CT gebaut nach
  `/root/build-8bcc359`), Sicherung `.env.bak-vor-stufe2`, davor Release 1.10.0. Migration 00032
  lief in 2,2 s, DB-Sicherung vorher
  `/config/backups/pre-migration-v1.10.0-51-g8bcc359a-20261104T213007.599Z.db`; Start `healthy`,
  Backend `qsv`, Jobart «Originalsprache nachholen» lief an (200 Titel je rund 100 s). Abgenommen
  von Marco am 4. November 2026.
- **PR #86** auf Marcos Wort gemergt (`632938b`), GitHub-CI 19 von 19 grün.
- **Release 1.11.0:** Versionsstellen auf 1.11.0 im Zweig `claude/release-1.11.0`
  (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`,
  `docs/dev/HANDOVER.md`), Tag `v1.11.0` auf `4022ba8` (PR #87), gesetzt am 4. November 2026. Release-Notes:
  `release-notes-1.11.0.txt` im Wurzelordner (unversioniert wie 1.5.0 bis 1.10.0). Danach Stufe 3
  (Schritte 13 bis 15, Kapitelbilder, Vertrag 1.12.0) in einer neuen Session (Marcos Wort).

**Offen:**
- Bekannte Grenzen und Hinweise für die Release-Notiz: ein gemerktes 1080p wandelt 4K-Titel um;
  Breitbild-Ausgaben werden schmaler (16:9-Box), auch bei Downloads; Level 4.2/5.2 nicht auf
  echten Geräten geprüft; Spulen in 2160p nicht gemessen (keine echte 4K-Datei auf CT 190).
- `SetItemRating`/`SetItemsRating`: ein leerer Body hebt die Freigabe auf (bestehend, nicht aus
  diesem Zweig).
- Auf CT 190 liegen noch `/root/uhd-test` (Testclips, rund 3 GB), das Image `stufe2-8428d7f` und
  `/root/build-8428d7f`.

## Konzept 13 «Abspielseite», Stufe 1 «Bedienung»: gemergt und auf CT 190 abgenommen (4. November 2026)

**Zweig `claude/abspielseite-ae8b82` ab `main` `c023448`, `main` (`f7e2308`, PR #83) nachgezogen.**
Neustart ab `main` auf Marcos Wort (11.15). Vertrag **1.10.0** (additiv). Release 1.10.0 nach der
Abnahme auf CT 190, nur auf Marcos Wort. Bauplan `docs/planning/13-abspielseite.md` 11.12, Nachtrag
mit allen Entscheiden des Baus in 11.15.

- **Schritt 0** (`a7fb55b`): Frage 19, ADR 0021 (2160p), Idee 05 (Trickplay).
- **Schritt 1:** Player-Tests über Aktionen statt Menürollen (`b1920d5`, `5bf481d`).
- **Schritt 2:** Bauteile `VolumeControl`, `PlayerPanel`, `OptionRow`, `ChapterCard`, `SeekBar` in
  `web/src/ui` (`a62a33f` bis `6b844ee`).
- **Schritt 5b:** Stopp durch die Verwaltung. `GET /playback/sessions/{id}/state` antwortet aus dem
  Speicher (`playback/state.go`), der Player fragt alle 4 s (`usePlaybackStopWatch`), Video und
  Audio (`e74335d` bis `96694b4`).
- **Schritt 3:** `PlayerChrome`, Fokusmodell, Tastenkarte, Hilfe mit `?`, `focusOnMount`
  (`0c0287e` bis `7f7cf3e`).
- **Schritt 4:** Panels Ton, Untertitel und Zahnrad; eigene Untertitel-Ebene mit Stil und Versatz;
  Nachtmodus und 150 % über Web Audio, in Safari ausgeblendet (`b69f74d` bis `157cba2`).
- **Schritt 5:** Reiter Kapitel, Als Nächstes, Besetzung, Info; Pause-Ansicht; Nächste-Folge-Karte;
  Handy-Layout mit Doppeltipp; V-17 (nur auf dem Gerät), V-18 (`0a6fdd8`).
- **Schritt 6:** Offline-Player auf `PlayerChrome`, `focusOnMount` in den Offline-Dialogen
  (`486592e`).
- **Nachträge:**
  - Kapitel für Video-Downloads, Marcos Entscheid zu M-1 aus dem Review von Schritt 6
    (`6b8bcee`, `4d49e54`).
  - Jeder geöffnete Player startet eine eigene Sitzung (`d7ace21`).
  - Zurück während einer Navigation aus dem Player geht nicht verloren (`e2a33e0`).
  - Handy-Layout mit eigener Titelzeile, Bild-in-Bild und Vollbild neben der Zeit (`d90a1b6`).
  - Antworten der Statusabfrage in den Stopp-Tests im Testprozess gelesen (`b42de23`).
- **Reviews:** je Schritt ein `code-reviewer` (3, 4, 5, 6) und ein Schluss-Review der Nachträge;
  alle M-Befunde behoben. Bewusst offen: m-6 des Schluss-Reviews (eine doppelte Probe-Abfrage je
  Manifest, Umbau von `visibility` nötig).
- **Marcos Entscheide beim Bau** (11.15): Englisch als zweite Wahl in Ton und Untertitel; Kapitel
  für Video-Downloads vom Server; Handy-Layout richten.
- **Storybook:** 34 neue Baselines auf CT 190 im Playwright-Image `v1.64.1-noble` geschossen
  (Bündel `/root/storybook-ct-k13`, `--update-snapshots=missing`), alle bestehenden unverändert
  (`efbb086`, `6853c56`).

**Belege (`task ci` auf `6853c56`, 12 min 38 s):**

| Prüfung | Ergebnis |
|---|---|
| `ci:server` | Codegen, Lint, `go test` unter `-race`: 34 Pakete `ok` |
| `ci:web` | Codegen, Lint, Vitest `1303 passed`, Shard-Plan und Platz-Selbsttest grün |
| `ci:storybook` | `357 passed` |
| `ci:e2e:parallel` (3 Shards) | 461 von 463; Firefox `audio-download.spec.ts:111` (O-1, Zeitgrenze 120 s beim Vorbereiten) und Chromium `admin-folder-browser.spec.ts:151` (Fokus nach Escape); beide Dateien und der Code dahinter sind auf diesem Zweig unverändert; danach je 4 Wiederholungen in Chromium und Firefox `20 passed` |

Lauf davor auf `972381f`: e2e ebenfalls 461 von 463, andere zwei Tests (`admin-picks.spec.ts:98`
in 8 Wiederholungen grün; Stopp-Test des Hörbuchs, behoben in `b42de23`, danach 24 von 24 grün).

**Abnahme und Merge:**
- **CT 190** auf `abspielseite-9f6d42b` (`v1.9.0-116-g9f6d42b9`, auf dem CT gebaut nach
  `/root/build-9f6d42b`), Sicherung `.env.bak-vor-abspielseite`, davor `wurzelwechsel-34822aa`.
  Keine Migration, Start `healthy`. Abgenommen von Marco am 4. November 2026.
- **PR #84** auf Marcos Wort gemergt (`14964c3`), GitHub-CI 19 von 19 grün.
- Fertige Downloads zeigen Kapitel erst nach einem neuen Download (Release-Notiz).
- Bekannte Grenzen: Bild-in-Bild endet bei jedem Wechsel von Ton, Untertitel, Qualität oder
  Version; das eigene Bild-in-Bild von Firefox zeigt keine Untertitel.
- **Release 1.10.0** (Marcos Wort «Ja, Release 1.10.0»): Versionsstellen auf 1.10.0 im Zweig
  `claude/release-1.10.0` (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`,
  `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`), Tag `v1.10.0` setzt Marco auf den Merge-Commit.
  Release-Notes: `release-notes-1.10.0.txt` im Wurzelordner (unversioniert wie 1.5.0 bis 1.9.0).
  Danach Stufe 2 (Schritte 7 bis 12, Vertrag 1.11.0) auf Marcos Wort.

## Teststufen, Agentenregeln und Plätze für schwere Läufe (4. November 2026)

**Performance-Audit von Claude Code, OMC und CI; Marcos Antwort «A bis D umsetzen».** In der Woche
vom 28. Oktober bis 3. November lief `task ci` lokal 48-mal (je rund 50 min), derselbe Stand wurde
bis zu sechsmal voll geprüft (Executor, Verifier, git-master, Koordinator, CI auf PR und main), bis
zu fünf Agenten liefen gleichzeitig mit eigenen e2e-Servern. Die OMC-Hooks starten keine Prüfungen
(je Aufruf ≤ 0,3 s) und sind kein Engpass.

- **A:** PR #81 (Konzept 13 Schritt C, schnellere CI und Tests) gemergt, `d86720d`. CI auf
  `3c56e5f` 9,0 min statt Median 16,0 min.
- **B–D:** PR #82 auf `claude/teststufen`: drei Teststufen (`CLAUDE.md`, `docs/dev/SETUP.md`
  «Teststufen»), Regeln für Agenten (`CLAUDE.md` «Agenten und Prüfungen»), zwei Plätze der Maschine
  für die ganze Go-Suite unter `-race`, e2e und Storybook (`scripts/heavy-slot.sh`, Selbsttest
  `task heavy-slot:check`). Entscheid in `docs/planning/04-entscheidungen.md`.
- **Beleg:** `task ci E2E_PORT=8497` auf dem fertigen Zweig grün in 9 min 32 s (Vitest 1082,
  Storybook 323, e2e 431 in drei Shards); Go-Tests dabei aus dem Testcache des Laufs davor, dort
  34/34 Pakete ohne Cache unter `-race`, längstes 220 s.
- **Konzept 13** wird auf Marcos Wort ganz neu ab `main` gestartet. `claude/abspielseite-stufe1`
  (`7accff6`, Schritte 0 bis 4) und der Worktree `agent-af47cb4bbb853b37a` (Schritt 5) bleiben
  unangetastet liegen. Offen für die neue Session: die nicht committete checkptr-Änderung aus
  `claude/ci-schneller` (`-gcflags='modernc.org/...=-d=checkptr=0'` in `server:test`).

## Idee 04 «Benutzerdaten beim Wechsel eines Bibliotheksordners»: gemergt und auf CT 190 abgenommen (3. November 2026)

**PR #76 am 3. November 2026 in `main` gemergt (`34822aa`).** Marcos Wort «Jetzt mergen» kam,
während der neu gestartete e2e-Shard 2 noch lief. Zuvor war er nur wegen des Zeitbudgets von
`hdr.spec.ts` rot (5122 ms statt < 5000 ms, CPU-Tonemapping auf dem Runner).

**Abnahme auf CT 190 (Marcos Wort «Schreibe auf CT 190»):**
- **Image:** `wurzelwechsel-34822aa` (`v1.8.0-28-g34822aa`), auf dem CT gebaut nach
  `/root/build-34822aa`. Container sauber gestoppt, Datenbank gesichert nach
  `config/backups/pre-wurzelwechsel-20261103/`, alte `.env` als `.env.bak-vor-wurzelwechsel`.
  Keine Migration.
- **Automatisch** wurde nichts zusammengeführt. Das ist erwartet: Beide Kopien waren schon vor dem
  Update zugeordnet, und ausgelöst wird nur nach einem Match oder einem Löschen.
- **Pflegeaktion:** Sie zeigte die zwei Paare erst nach einem Neuladen des Browsers; vorher sah
  Marco noch den alten Stand der App. Marco hat beide umgehängt.
  - «Silo»: `01M5TG0K…` bleibt, `merged=34`.
  - «Two and a Half Men»: `01M5TG28…` bleibt, `merged=274`.
- **Prüfung, lesend in der Datenbank:**
  - Beide alten Serien leben (`available=1`), die Kopien sind weg.
  - 15 Staffeln und 291 Folgen hängen unter den alten Serien.
  - 6 Fortschritte (3 alte, 3 aus der Kopie), 168 Wiedergabe-Ereignisse und 11 Wiedergaben hängen
    an den alten Folgen.
  - Kein Fortschritt hängt mehr an einem gelöschten Titel.
  - Je ein `metadata.match` für die beiden Serien ist gelaufen.
  - Die übrigen 496 gelöschten Serien bleiben gelöscht.
- **Scanzeit «Serien» vor dem Update:** 213 bis 608 ms (8 Läufe nach Zeitplan, Median etwa 345 ms).
  Der Wert danach folgt mit dem nächsten Scan nach Zeitplan.
- **Nachgezogen:** Der Hinweis im Dialog «Ordner entfernen» sprach noch von «binnen 30 Tagen». Er
  sagt jetzt, dass Titel über ihre Anbieter-ID zurückfinden, und verweist für einen Umzug auf
  «Pfad ändern».
- **Release 1.9.0 wird veröffentlicht** (Marcos Wort «Erst 1.9.0 taggen», 3. November 2026):
  Versionsstellen auf 1.9.0 im Zweig `claude/release-1.9.0` (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`), Tag
  `v1.9.0` setzt Marco auf den Merge-Commit. PR #79 (Scanner, wiederverwendete Inode) kommt nicht
  mit (Marco), sondern in ein späteres Release. Release-Notes: `release-notes-1.9.0.txt` im
  Wurzelordner (unversioniert wie 1.5.0 bis 1.8.0). Danach beginnt Konzept 13 als Vertrag 1.10.0.


Marcos Auftrag vom 3. November 2026: «Mergen und bauen» (Idee 04, PR #74 gemergt `cbf17fb`). Zweig
`claude/wurzelwechsel` ab `main` `cbf17fb`, Frage 21, ADR 0023, Vertrag **1.9.0** additiv als eigenes
Release vor Konzept 13 und 14, keine Migration. Schritte:

- **W-0** (`258abce`) Papiere: Frage 21, ADR 0023, Plan 3.2, Ideenstatus «Übernommen».
- **W-1** (`167abe0`) Zusammenführung über den Baum im Paket `library` (die alte ID bleibt).
- **W-2** (`4d96de0`) Scanner: Wiederverknüpfung über Anbieter-ID ohne Frist, über (`sort_title`, Jahr)
  30 Tage.
- **W-3** (`c4eb17d`) Haken nach `metadata.match` (`metadata.WithRelink`).
- **Review W-1 bis W-3** (4 Major, 7 Minor) behoben in `1673ec8`, `85f2734` (`jobs.RetryLater`,
  `Queue.Defer`) und `256b954`. Wichtigste Änderungen: dauerhafter Job `library.relink`,
  Mitfalten älterer Zwillinge, gepflegte Werte der Kopie bleiben, nur frische Kopien.
- **W-4** (`3ca1243`, `469f7ba`) Pflegeaktion «Verwaiste Benutzerdaten» (Vertrag 1.9.0, Server,
  Reiter unter «Pflege», Tastaturtest).
- **Review W-4** (4 Major, 10 Minor) behoben in `5c74811`, `db606bc` und `e480d78`. Marcos Antworten:
  **7 Tage Spielraum** für die automatische Wiederverknüpfung, keine Frische-Regel in der
  Pflegeaktion; **alle Paare vorausgewählt**, abgewählte bleiben abgewählt. Ein wackliger Test
  (`TestRelinkFoldsOlderTwins`) hatte seine Ursache in der Testhilfe: gleich grosse Dateien und ein
  wiederverwendeter inode. Belegt mit `-count=200` und `-race -count=50`.
- **W-5** (`4e6e9b1`, `f9696b3`) «Pfad ändern» für einen Ordner (Vertrag, Server, Oberfläche,
  Tastaturtest). Der e2e-Test zieht einen echten Ordner um, und der Titel behält seine ID.
- **Schluss-Review** (1 Blocker, 1 Major, 11 Minor) behoben in `b891821`, `fa59c21` und `1dafa0e`.
  Blocker: Eine gesperrte mildere Freigabe des Zwillings konnte die strengere der Kopie verdrängen.
  Major: Auch das Löschen reiht jetzt die Wiederverknüpfung ein («hinzufügen, scannen, entfernen»).
- **Kontroll-Review** der Schluss-Fixes: alle 11 Befunde behoben. Drei kleine Punkte nachgezogen in
  `55b1bf5`: Die Zwillingsabfragen nutzen fest die Indizes der Anbieter-IDs. Nach `ANALYZE` brauchte
  `ListRelinkPairs` vorher 56 s, jetzt 33 ms. Ein neuer Plan-Test sichert das ab.
- **W-6** Messung `docs/perf/wurzelwechsel.md` (`ec2546f`). **Voller `task ci` auf `55b1bf5` grün**
  (Exit 0, 616 e2e-Tests, Log-Scan ohne Befund). Ein Lauf davor scheiterte am bekannten Ausreisser
  `LoginPage.test.tsx` («document is not defined», siehe unten), den dieser Zweig nicht berührt.
- **Offen:** Pull Request, Merge auf Marcos Wort, Release 1.9.0. Abnahme auf CT 190: Image bauen,
  Pflegeaktion für die zwei Serien vom 28. Oktober ausführen, Scanzeit der Bibliothek «Serien»
  messen. Schreibzugriffe auf CT 190 nur auf Marcos Wort.
- **W-6** Messung (`docs/perf/wurzelwechsel.md`), `task ci`, Pull Request. Abnahme und Reparatur auf
  CT 190 erst auf Marcos Wort.

## Konzept 12 «Seitenmuster der Verwaltungsseiten»: umgesetzt und abgenommen, Schritte K12-0 bis K12-9 (3. November 2026)

**Abgeschlossen (3. November 2026).**
- Von Marco auf CT 190 abgenommen (K12-9, unten).
- PR #72 in `main` gemergt (`af87164`).
- **Release 1.8.0 veröffentlicht:** Versionsstellen in PR #75 (`a9b6fe6`), Tag `v1.8.0`,
  Release-Lauf grün.
- Telegram-Hinweistexte bleiben, wie sie sind (Marco, 3. November 2026).
- Die Worktrees und Zweige des Baus sind aufgeräumt.

Was aus der Abnahme übrig blieb, läuft anderswo weiter:
- Verlauf bei ersetztem Ordner: Idee 04, gemergt mit PR #76, Abschnitt oben.
- Admin-Stopp bei voll gepuffertem Titel und `autoFocus`-Dialoge: Konzept 13.
- Weiterer Anbieter für Altersfreigaben: Idee 03, Issue #71.

Zweig `claude/verwaltungsseiten` ab `main` `4c860bc` (nach Konzept 11 und Release 1.7.0), Bau nach
`docs/planning/12-verwaltungsseiten.md` Abschnitt 11.8 (Schritte K12-0 bis K12-9). Marcos Auftrag
vom 2. November 2026: «Bitte beginne mit der Umsetzung und Entwicklung von Konzept 12.» Seine
Antworten: **Durchbauen** (kein Zwischenhalt, abgenommen wird nur in K12-9 auf CT 190); der Vertrag
**1.8.0** erscheint als **eigenes Release**; «Wann geschaut wird» rechnet über **ganze Wochen**
(Entscheid unten). Gebaut mit OMC (`executor` je Schritt, `code-reviewer` je Schritt, `git-master`
für die Merges); Befunde sind vor dem nächsten Schritt behoben.

- **K12-0** (`040f157`): Frage 18 im Entscheidungsprotokoll, ADR 0020, Papier auf `main` `4c860bc`
  verankert.
- **K12-2a** (`6cbbf0f`, `773d0a0`, `4878564`): Komponententokens mit den heutigen Werten,
  `density.compact` definiert, aber ausgeschaltet. Alle 212 Storybook-Referenzbilder pixelgleich,
  auch in einem strengen Lauf ohne Toleranz (0 Differenz). Ausgangshöhe bis zur ersten Arbeitszeile
  bei 1440 px: **Hintergrundjobs 476 px, Integrationen 432 px, Konten 353 px** (Skript
  `web/e2e-perf/admin-height.spec.ts` mit `web/perf.config.ts`, nicht Teil von `task ci`;
  `docs/perf/verwaltungsseiten.md`). Review: freigegeben, kein Major, Befunde behoben.
- **K12-2b** (`edb40c4`, `6a605e2`, `e0c065c`, `fb0fc14`, `f60452c`): alle Bausteine aus 11.2:
  `AdminPage`, `SectionHeader`, `StatusStrip`, `BandPanel`, `Tabs` mit Zahlen, `DataTable` mit
  Klappzeilen, `DisclosureGroup`, `MasterDetail`, `SettingRow`, `SaveBar`, `RankSelect` mit
  `ProviderList` und `FolderList` im Platzwahl-Modus, `ActionMenu`, steuerbarer `ConfirmDialog`,
  `AdminDensityScope` und `density.css` (gilt nur unter
  `:root[data-shell='admin'] :is(#content, [data-density='compact'])` und ab 768 px mit Maus),
  `useDrafts`, `useUnsavedChanges`, `useSearchSelection`, `adminSearch`, `BarChart` horizontal,
  `HeatGrid` mit Legende, `ImageTile`. Stories in beiden Dichten; kein Referenzbild von `main`
  geändert. Review: Änderungen verlangt, drei Major (Pfeiltasten in aufgeklappten Zeilen,
  Fokusverlust in `RankSelect`, Dialoge unter `/settings` kompakt), alle in `f60452c` behoben.
- **K12-1** (`643bdf4`, `7eecf83`, `5c3df2d`, `b5aa092`): Vertrag **1.8.0** additiv mit den Feldern
  aus 11.4, `AdminListImages` statt `AdminListPosters`, Serienbilder für Folgen,
  `StatsWatchTimeByQuarter`, `admin.ResolveZone` beim Start, ganze Wochen
  (`timeWindowDays` 7, 28 oder 84). Review: Änderungen verlangt (falsche Mengenangabe im
  Messpapier, Zonenabweichung), behoben.
- **K12-3** (Hintergrundjobs, Metadaten, Integrationen; letzter Commit `6e46c6d`):
  - *Integrationen* (`5b9212c`, `e96ac0c`, `78b2fc8`): sechs auf- und zuklappbare Felder, alle
    offen; Schlüssel als Zeilen, Webhooks als Tabelle mit Klappzeile (Pfad-Umsetzung und
    Ereignisprotokoll), Entwürfe gehören der Seite; Seite in `features/admin/integrations/` geteilt.
  - *Hintergrundjobs* (`3129a82`, `ab2cbc8`): Zustandsleiste mit fünf Zahlen, Klappbereich «Läuft
    gerade», Reiter je Jobgruppe und «Fehlschläge»; je Jobart eine Klappzeile mit Aktionen,
    Zeitplan und Läufen (statt zweier Dialoge).
  - *Metadaten* (`cbc3251`, `be800a1`, `6e46c6d`): Geltung als Auswahl im Kopf, Bereiche links
    (`MasterDetail`), eine `SaveBar` für alle Geltungen; Sprachen als feste Plätze mit dem neuen
    Baustein `RankedChoiceList`.
  - *Gemeinsame Korrekturen* (`988d1a6`, `470a49b`, `c61fe4b`): Anfangsfokus der Dialoge, siehe
    unten.
  - *Review:* je Seite ein `code-reviewer`-Lauf, Befunde behoben (Metadaten zwei Läufe, einer mit
    einem High-Befund zu den Pfeiltasten in `RankedChoiceList`).
- **K12-4** (Bibliotheken, Pflege, Titel, Podcasts; Stand `ce34f53`):
  - *Pflege* (`0473896`, `55da553`): Reiter je Problemart mit Zahl, je Reiter ein Klappbereich je
    Bibliothek mit Tabelle; Duplikate als Gruppen; Auswahl und Ergebnis gehören der Seite.
  - *Titel* (`fb74426`, `34cef47`): Reiter Metadaten, Bilder, Dateien und Trailer; Bilder und
    Dateien als Tabellen, «Herkunft je Feld» und «Freigabe» als Klappbereiche; die Freigabe ist ein
    Entwurf der Seite.
  - *Podcasts* (`7960b73`, `6a0fe90`): Filterreiter «Alle» und je Podcast-Bibliothek in
    `?tab=library-<id>`; je Podcast eine Klappzeile mit Autor, Feed-Adresse, Bibliothek und Fehler.
  - *Bibliotheken* (`e069714`, `ce34f53`): Filterreiter nach Art mit Zahl, je Bibliothek eine
    Klappzeile (Scan, Ordner, «Weitere Aktionen» mit «Gefahr», Fehlerband); «Bibliothek
    hinzufügen» als Dialog mit Entwurf.
  - *Gemeinsame Korrektur* (`b593486`): Fokus in verschachtelten Formulardialogen.
  - *Review:* je Seite ein `code-reviewer`-Lauf, Befunde behoben.
- **Aufräumrunde 1** (`653cf80`, `a0b7ba9`, `f6c6f6c`, `b1a158a`, `2b128e7`): wackliger Unit-Test von
  `IntegrationsPage` (Text per Einfügen statt Taste für Taste, Warten auf das Entfernen aus dem
  Cache); wackliger Firefox-e2e der Podcasts (`expectNoFocusTrap` wartet, bis kein Dialog mehr
  `[data-exiting]` trägt); Live-Regionen von Hintergrundjobs und Metadaten bleiben im
  Zugänglichkeitsbaum; Testlücken von K12-3 (Zurück-Taste, Fokus der Rückfrage, JOB-4a, JOB-6,
  JOB-7, MET-1 bis MET-3) geschlossen.
- **K12-5** (Geräte, Streams, Konten mit Profilen; Stand `b802319`): je Seite ein
  `code-reviewer`-Lauf, Befunde behoben.
  - *Geräte* (`5d452c5`, `a9b993e`): Reiter «Geräte» und «Fähigkeiten» im `BandPanel`, je Gerätetyp
    ein Klappbereich (ohne Typ unter «Unbekannt»); eine Rückfrage der Seite für «Vergessen».
  - *Streams* (`8bfaa04`, `fdc1be7`): laufende Streams als Kacheln mit Hintergrundbild, darüber
    die Leiste «Serverlast»; Pfeiltasten zwischen den Kacheln, Abfrage pausiert bei offener
    Rückfrage. Neue Bausteine `StreamTile` und `StreamProgress` (von `StreamRow` mitgenutzt,
    dessen Bilder unverändert bleiben).
  - *Konten* (`cac31f2`, `b802319`): Zustandsleiste mit vier Zahlen, Reiter «Konten» und
    «Einladungen»; je Konto eine Klappzeile (eigenes Konto: E-Mail, Passwort, «Meine Profile»;
    fremdes: Zugriff). `ProfileList` aus `ProfileSettingsPage` herausgelöst und von
    `/settings/profiles` und «Konten» geteilt; Einladungen als Tabelle.
- **K12-6** (Startseite, Sammlungen, Spotlight, Cat's Empfehlungen, Ankündigungen; Stand `0490a03`):
  je Seite ein `code-reviewer`-Lauf, Befunde behoben.
  - *Startseite* (`afb2fb3`, `d4aac2c`): Reiter «Reihenfolge» und «Vorschau», Platzwahl statt
    «Nach oben»/«Nach unten», Klappzeile mit Beschreibung, eine `SaveBar` mit «Verwerfen».
  - *Sammlungen* (`0786112`, `7952385`): Filterreiter, Mitglieder inline in der Klappzeile statt im
    Dialog; Entwurf je Sammlung, TMDB-Sammlungen nur lesbar.
  - *Spotlight* (`f71ab06`, `e288d51`, `7e76c51`): drei auf- und zuklappbare `BandPanel`
    («Quelle», «Einträge der Liste», «Verwaiste Anpassungen»); Quelle als `SettingRow`-Zeilen
    mit einem Entwurf der Seite.
  - *Cat's Empfehlungen* (`6186790`, `a5c803b`): Filterreiter nach Zeitfenster, Notiz und Zeitfenster
    in der Klappzeile, Platzwahl, Entwurf je Eintrag.
  - *Ankündigungen* (`8b8b363`, `f1d0c19`, `0490a03`): Liste und Detail (`MasterDetail`) statt
    Dialoge. Gemeinsame Korrektur `f1d0c19`: `MasterDetail` setzt den Fokus beim Tabben in die Liste
    auf den gewählten Eintrag. `0490a03` behebt die Befunde des Reviews.
- **K12-7** (Statistik, Sicherung, Benachrichtigungen; Stand `c2a969d`): je Seite ein
  `code-reviewer`-Lauf, Befunde behoben.
  - *Statistik* (`c37e3d4`, `c5c190b`, `52fdada`): Mockup «Raster»; neu «Wann geschaut wird»
    (Stunde, Wochentag, Raster «Woche und Stunde»), Plätze 1 bis 3 als Kacheln, Rest als Tabelle.
  - *Sicherung* (`6503cfc`, `e1cab40`): Reiter «Sicherungen», «Neue Sicherung» und «Aus Datei
    wiederherstellen», je Art ein Klappbereich; Wiederherstellen und Löschen im Menü unter
    «Gefahr»; Passwörter nur in Reiter oder Dialog.
  - *Benachrichtigungen* (`80a9432`, `c2a969d`): E-Mail, Telegram und Web Push als drei
    auf- und zuklappbare Felder in heutiger Dichte (S-1); Entwurf je Kanal; neue Rückfrage vor
    «Verknüpfung lösen».
- **Aufräumrunde 2** (`46e5fc1` bis `fa81401`, 19 Commits, nach dem Merge `26e5d48`): gemeinsame
  Bausteine, die Speicherregel von Frage 18 auf jeder Seite, Befunde des Reviews.
  - *Fokus-Helfer* (`46e5fc1`, `fa81401`): `afterRender`, `afterDialogsClosed` und `focusTitleIfLost`
    stehen einmal in `ui/focusAfter.ts` (über `@/ui/aria`) und ersetzen 17 Kopien und drei Arten, auf
    ein schliessendes Dialogfenster zu warten. Verlorener Fokus heisst: `body`, ein abgehängtes
    Element oder ein fokussiertes Steuerelement, das gesperrt wurde. `afterDialogsClosed` wartet,
    bis kein Overlay mehr `data-exiting` trägt. `afterRender` läuft in einem verborgenen Reiter
    weiter: es wartet auf den Frame höchstens 100 ms (kein Frame, `requestAnimationFrame` feuerte nie).
  - *Auswahl in der Adresse* (`98ee610`, `0b0893c`): `useSearchSelection` ersetzt zwölf eigene
    Effekte für unbekannte `?tab=` und `?item=` durch die Option `normalise` (ersetzt, kein Eintrag im
    Verlauf). Seiten mit Ids aus einer Liste übergeben `normalise` erst nach dem Laden (Podcasts,
    Titel, Ankündigungen). Konten nutzt es für den Reiter, `?item=` (me, Hash) bleibt bei der Seite.
  - *StatusRegion* (`755034d`, `bb111df`): `ui/StatusRegion` und `useStatusMessage` ersetzen die
    Kopien der Seiten, Integrationsblöcke, Pflegereiter und Benachrichtigungskanäle samt `.live`-CSS
    und Zählern. Die Region bleibt im Zugänglichkeitsbaum, auch leer, verlässt aber den Fluss; es gibt
    eine `alert`-Variante, und jede Meldung hat einen eigenen Schlüssel (derselbe Text zweimal wird
    zweimal vorgelesen). Der Schlüssel zählt über einen Ref, damit er nach `say(null)` nicht von vorn
    beginnt. Story in beiden Dichten mit Referenzbildern.
  - *Speichern-Leiste* (`6ab38a3`, `6e7196a`): die `SaveBar` klebt auf Metadaten und Startseite am
    unteren Rand (sie ist jetzt direkt Kind der Spalte, danach Fehlerhinweis und `StatusRegion`).
    Sie trägt `data-save-bar`; solange eine auf der Seite steht, hat das Dokument ein
    `scroll-padding-block-end`, damit die Leiste das fokussierte Feld nie verdeckt (WCAG 2.4.11).
    Ein e2e auf Metadaten tabbt zum letzten Link über der Leiste; ohne Padding scheiterte er in
    beiden Browsern.
  - *Speicherregel auf jeder Seite* (`4586daa`): «Speichern» ist immer bedienbar und schickt ohne
    Änderung nichts (Fokus bleibt), «Verwerfen» steht nur bei einer Änderung da, und ein Entwurf fällt
    nur weg, wenn er noch dem Gesendeten gleicht. Angewendet auf `SaveBar` (Referenzbild
    `ui-savebar--clean` neu), Hintergrundjobs, Integrationen (Schlüssel, Bot-Token, E-Mail-Server,
    öffentliche Adresse), Konten (Zugriff, eigenes Konto), Spotlight (Quelle), Benachrichtigungen
    (Kanäle), Sammlungen (Mitglieder) und Titel (Freigabe); je Fix ein Test.
  - *Geheimnisfelder* (`0f56bea`): Schlüssel der Anbieter und der Telegram-Bot-Token folgen der
    Regel. Leeres Feld heisst «gespeicherten Wert behalten»: keine Anfrage, kein «Pflichtfeld», der
    Fokus bleibt auf «Speichern». Nur Leerzeichen allein weist das Feld ab.
  - *Ordnerdialog* (`c7831bb`): «Speichern» in «Ordner ändern» ist ohne Änderung bedienbar; gedrückt
    schickt es nichts, Dialog und Fokus bleiben. Eine ungültige Quellenreihenfolge sperrt es weiter.
  - *Passwörter* (`fed0971`): Ein Entwurf des eigenen Kontos, der während des Speicherns weiter
    getippt wurde, bleibt (Frage 18); aktuelles und neues Passwort werden trotzdem geleert.
  - *Öffentliche Adresse* (`b872bcf`): die Zeile hat eine eigene Mutation mit dem gesendeten Entwurf
    in den Variablen (`null` bei «Löschen»); vorher lief die Freigabe in einem `onSuccess` von
    `mutate()`, das nicht läuft, wenn die Zeile vor der Antwort aushängt.
  - *Seitenstile (S-12)* (`d309560`, `e54a12f`): die seiteneigenen CSS-Module entfallen (`AdminData`,
    `AdminTablePage`, `Curation`; reine Seitenteile ziehen in den Ordner der Seite um); `moveBy`,
    `useMoveButtons` und der Schlüssel `admin.backup.restore.confirmBody` hatten keinen Aufrufer mehr.
    `e54a12f` entfernt Verweise auf nicht vorhandene Klassen (`styles.label` in `MasterDetail`,
    `styles.addTitle` im Ordnerdialog); ein Scan aller CSS-Modul-Importe findet keine weiteren.
  - *Tests* (`b870fb1`, `7e179ec`, `c66944f`, `3a6ab4f`): `fill()` (leeren, klicken, einfügen) liegt
    in `web/src/test/fill.ts`; die Integrations- und Kontentests füllen damit (der langsamste Fall
    fällt von etwa 760 ms auf 300 ms, unter 2.6 s mit zwei weiteren vollen Läufen parallel); beide
    Kontenblöcke haben 15 s Zeitgrenze, weil die Passwortfälle unter Last 5 s erreichten und Tasten
    in den nächsten Test liefen. Neue Stories `Tabs` `Disabled` und `DisabledCompact` mit Referenzbildern
    (`isDisabled` kam in K12-7 ohne Story). Der e2e-Helfer `switchOn` kehrt früh zurück, wenn der Kanal
    schon an ist (Telegram verknüpfen schaltet ihn ein; «Speichern» schickt dann nichts).
  - *Sichtbare Verhaltensänderungen:* nach «Verwerfen» verschwindet der Knopf, statt gesperrt zu
    bleiben; nach dem Speichern auf der Startseite bleibt der Fokus auf «Speichern».
- **Testhärtung** (2. November 2026): Zurück-Schritte und Unit-Lücken geschlossen (bis `2b9bf4d`;
  Unit-Lücken PRO-3, BIB-3, TIT-7, PIC-1, BEN-2, PFL-2, PFL-4). Stopp-Lücke des Players: der Fix
  «let the video player notice a stop by the server within 5 s» ist zurückgenommen (`d754f10`). Der
  e2e zum Stopp durch die Verwaltung ist deterministisch, weil die Segmente des Zuschauers im Test
  1 s gehalten werden (`5df15d2`). Die Lücke liegt in Konzept 13, Abschnitt 11.13 (`0e27e0e`).
- **K12-8 Dichte** (2. November 2026, `2078fa9`): `density.css` in `main.tsx` eingeschaltet;
  Tokens `page.title-line-height` (kompakt 0) und `density.compact.page.gutter` (32 px); `/admin` in
  `AdminDensityScope` (`035e068`); e2e `admin-density.spec.ts`; Review-Befunde behoben (`8f4c512`,
  `5936483`).
  - Messung in `docs/perf/verwaltungsseiten.md` (1440 px, Maus, Chromium, Ausgang K12-2a):

    | Seite           | Ausgang | K12-8  | nach Designer-Abgleich | Anteil |
    | --------------- | ------- | ------ | ---------------------- | ------ |
    | Hintergrundjobs | 476 px  | 272 px | 272 px                 | 57 %   |
    | Integrationen   | 432 px  | 259 px | 250 px                 | 58 %   |
    | Konten          | 353 px  | 315 px | 315 px                 | 89 %   |

    **Ziel «höchstens die Hälfte» verfehlt.** Marcos Entscheid vom 3. November: Entscheid bei der
    Abnahme in K12-9. Optionen: Zähler unter der Liste (Hintergrundjobs), Erklärsatz in den
    Hilfe-Knopf (Integrationen), Zähler oder Reiter über der Liste (Konten).
- **Designer-Abgleich** (3. November 2026, alle 21 Seiten gegen die Mockups, `a04c56b` bis `cd1dc75`):
  - Fliesstext 14 px kompakt (`text.body-size`); Tabellenzeilen 40 px, Zellen mittig (`05043f9`,
    `938720a`).
  - Handy: Überlauf durch versteckte Texte in Scroll-Boxen behoben (`27b111c`); Seitentitel bricht nur
    am Handy um (`236e097`, `4ab8331`). Neuer e2e `admin-phone.spec.ts`: 21 Seiten bei 390 px.
  - Einstellungen als Zeilen (`SettingRow` mit `labelAddon`, Höhe nach Mockup: `6906932`, `4ba905d`).
    Mail-Server und Telegram als Zeilen mit «Verwerfen» (`22ef698`; 607 → 461 px, 205 → 159 px).
  - Integrationen: Schlüssel auf einer Zeile (`ab5d9dd`, 122 → 58 bis 78 px); Quelle neben der
    Bezeichnung (`5fd4174`); Felder nach der sichtbaren Bezeichnung benannt (WCAG 2.5.3, `9182d9c`,
    `cd1dc75`).
  - Weiteres: Spotlight-Auswahl untereinander als `RadioGroup` (`952732f`, `8de93cd`); `RankSelect`
    fluchtet mit der Zeile (`e783aed`); Abstand der Worker-Zeile bei Hintergrundjobs (`f78c5a7`);
    Bandtitel entfällt, wenn er den ersten Reiter wiederholt (`BandPanel hideTitle`, S-9, `8f63a49`);
    Sprung zu «Meine Profile» unter dem App-Kopf behoben (`f9eff4e`).
- **Entscheide Marco vom 3. November** (Frage 18, Nachtrag 5): Seitentitel `/admin` 24 px wie auf allen
  Verwaltungsseiten (`035e068`). Auslöser in der Seite als rote Schrift ohne Füllung (`Button`
  Variante `dangerQuiet`, `7d2393b`, `b8d9373`, `e1eeb3f`); Bestätigungsknöpfe in Dialogen bleiben
  gefüllt rot. Höhe: Entscheid bei K12-9.
- **Fokus-Wettlauf** (3. November 2026, `263347e`): `afterDialogsClosed()` auf zwölf Verwaltungsseiten
  und in `ProfileList`; behebt den Firefox-Wackler in `admin-jobs.spec.ts:239`.
- **K12-9 Abnahme** (3. November 2026): CT 190 auf Image `verwaltungsseiten-bf456e1`
  (`v1.7.0-158-gbf456e1`). **Von Marco abgenommen.**
  - *Desktop mit Maus:* alle 18 Seiten mit Marco im Browser durchgegangen. *Handy (44 px):* Marco.
  - *Korrekturen aus der Abnahme* (`583fd8b` bis `bf456e1`):
    - Idee 03 «Weiterer Metadatenanbieter» für Titel ohne Altersfreigabe, Issue #71 (`583fd8b`;
      17 Filme auf CT 190 ohne Freigabe in DE, AT, CH, GB und US).
    - Pflege-Reiter «Altersfreigabe fehlt» statt «Ohne Freigabe» (`3a9b876`).
    - Metadaten: Bereich «Bildqualität» statt «Güte» (`5b2dfc1`).
    - Integrationen: Link je Anbieter-Schlüssel zur Seite, die ihn ausgibt (`4d77104`); leere Felder
      gespeicherter Schlüssel zeigen «API Key gesetzt», der Telegram-Bot-Token «Token gesetzt»
      (`81bca41`).
    - Feste Spalten über die Tabellen einer Gruppe (Geräte, Sicherung, Pflege) und in Tabellen mit
      wechselndem Inhalt, ab 768 px (`DataTable` `layout="fixed"`; `7265dc4`, `0d09bca`, `e8921cb`).
    - Leisten-Eintrag «Profile» entfernt (`8fd9e00`); «Meine Profile» über die eigene Kontozeile.
    - Statistik: Bilder für gelöschte und neu eingelesene Titel über die lebende Kopie mit gleicher
      TMDB-, TVDB- oder IMDb-Id (`e4e323a`, `7d12315`).
    - Spotlight: «Spotlight Wechsel Takt» statt «Takt der Bühne … Sekunden» (`8b712a0`).
    - Statistik: «Woche und Stunde» immer sichtbar, nicht mehr zugeklappt (`1204562`).
    - Review-Nachträge und Doku (`037f760`, `b51a658`, `f4d97eb`, `3f21258`, `bf456e1`).
  - *Messung:* `GET /api/v1/admin/stats?days=90`, 40 Aufrufe auf CT 190 aus dem Browser:
    p50 6.2 ms, p95 10.1 ms, max 15 ms. Schwelle 200 ms, **kein Zwischenspeicher**
    (`docs/perf/verwaltungsseiten.md`, «Messung K12-9 (CT 190)»).
  - *Entscheide Marco* (Frage 18, Nachtrag 6): Höhen-Ziel verfehlt, die Seiten bleiben, wie sie sind
    (Konten, Hintergrundjobs, Integrationen unverändert, keine Verschiebung von Zählern oder
    Erklärsatz); Telegram-Satz in der Token-Hilfe bleibt; Rückfallkette DE/AT/CH/GB/US und
    «Freigabe zuweisen» reichen («Reicht so»); Beschriftungen nach Marco.
  - Release-Notes: `release-notes-1.8.0.txt` im Wurzelordner (unversioniert wie 1.5.0 bis 1.7.0).
- **Offen (Konzept 12):**
  - Push und Pull Request auf Marcos Wort; Merge danach; Release 1.8.0 mit Tag `v1.8.0` (setzt Marco).
  - Versionsstellen auf 1.8.0 gesetzt (`deploy/.env.example`, `deploy/compose.yaml`,
    `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`), Zweig `claude/release-1.8.0`.
  - Designer, nicht umgesetzt: Metadaten-Bereichsliste ohne Symbole; Titel mit Art und Jahr auf eigener
    Zeile (Tit-C); «Letzter Scan» bei Bibliotheken umbricht; Pflege zeigt roh `no_tmdb_key`
    (vorbestehend). Primäre Knöpfe bleiben weisse Pillen statt Orange wie im Mockup (beibehalten).
    Mögliche spätere Bausteine: `OneLine` und `Muted`.
- **Offen / ausserhalb Konzept 12:**
  1. **Bibliothekswurzel ersetzt:** der Scanner liest den Baum mit neuen Ids neu ein; Verlauf und
     Fortschritt bleiben an den gelöschten Ids hängen (CT 190: 29'106 Folgen). Entscheid durch Marco
     offen.
  2. **`autoFocus` in Dialogen von Offline und Player** (`OfflinePinDialog`, `DownloadDialog`,
     `PlayerPage`, `OfflinePlayer`): für Konzept 13.
- **Nächster Schritt:** Pull Request, Merge auf Marcos Wort, Release 1.8.0.

**Belege K12-9:**

- **`task ci` auf `bf456e1` am 3. November 2026: EXIT 0** — Server-Lint `0 issues.`, Go-Tests
  33 Pakete ok, Web 120 Dateien / 1064 Tests, api-client 4, design-tokens 2, Storybook 323 passed
  (38.1 s), e2e 610 passed (33.6 min, Chromium und Firefox), 0 failed, 0 flaky; A-9-Logscan:
  101'895 Zeilen, 17 Secrets des Laufs, 0 Funde. `7c3e29e` und der Status-Commit danach ändern
  nur Doku.
- `GET /api/v1/admin/stats?days=90` auf CT 190, 40 Aufrufe: p50 6.2 ms, p95 10.1 ms, max 15 ms.

**Belege K12-8 und Designer-Abgleich:**

- `task ci` auf `cd1dc75`: **rot (EXIT 201)**.
  - Web-Unit `OfflinePlayer.test.tsx` unter Last: Testrace, behoben `7469eb3`.
  - e2e `admin-home.spec.ts:79` Firefox: echter Fokusfehler. norigin holt 300 ms nach dem Wechsel in die Verwaltung den Fokus in den App-Kopf zurück. Behoben `f3c2f7f`: `autoRestoreFocus=false` auf der Gruppe `shell`, neuer Test.
- `task ci` auf `f3c2f7f`: 605/606. e2e `admin-announcements.spec.ts:222` Firefox: Testrace, der Tab begann vor der Fokussetzung der Seite auf die h1. Behoben `ec5c123`: `tabTo` meldet besuchte Elemente.
- Review-Fixes Integrationen:
  - `a862b43` Server: Botname nur bei gespeichertem Token.
  - `50d4c74` `afterDialogsClosed()` nach dem Entfernen.
  - `6f7efed` Verwerfen räumt Fehler, Fokus nach Löschen, Zugangsart in Beschreibungen, Portprüfung, Speichern-Namen.
- **Voller `task ci` auf `ec5c123`: EXIT 0** (3. November 2026, Last 8–27): Server-Lint `0 issues.`, Server-Tests 33 Pakete ok (aus Go-Cache), Web 120 Dateien / 1063 Tests, api-client 4, design-tokens 2, Storybook 323, e2e 606 bestanden (33.4 min, 0 flaky), A-9 0 Funde.
- Commits seit `cd1dc75`: `a862b43`, `50d4c74`, `6f7efed`, `7469eb3`, `e4ff097` (Doku), `f3c2f7f`, `ec5c123`.

Belege der Teilläufe vor `ec5c123` (Designer-Runde):

```
web:test                    1058 Tests, 119 Dateien
storybook                   323
```

**Belege K12-3** (Prüfer auf `6e46c6d`):

```
task ci                     EXIT=0
Go                          33 Pakete ok
web:test                    112 Dateien, 844 Tests bestanden
storybook                   290 bestanden
e2e                         510 bestanden (29.0 min), Chromium und Firefox
```

Erhaltungsliste (Abschnitt 7) JOB-1 bis JOB-8, MET-1 bis MET-6 und INT-1 bis INT-8 nachgeprüft.
Dichte aus. Kein Referenzbild von `main` geändert, 63 neue Bilder.

**Belege K12-4** (nach dem Merge auf `ce34f53`):

```
task web:test               874 bestanden
storybook                   295 bestanden
e2e (libraries, folders, folder-browser, podcasts, podcast, metadata, setup)   92 bestanden
e2e Pflege, Titel, Podcasts                                                    52 bestanden
```

**Belege K12-5 bis K12-7** (Agentenläufe `git-master`, Merges auf dem Zweig):

```
K12-5 Stand b802319                    task web:test 906 bestanden, e2e 74 bestanden
Streams (fdc1be7)                      task web:test 895 bestanden, storybook 300, e2e 26
Startseite und Sammlungen (7952385)    task web:test 931 bestanden, e2e 68 bestanden
Spotlight, Empfehlungen, Statistik,
  Sicherung (e1cab40)                  task web:test 976 bestanden, storybook 307,
                                       e2e 44 bestanden (Chromium und Firefox)
Benachrichtigungen (c2a969d)           task web:test 982 bestanden, e2e 28 bestanden
```

Die Zahlen stammen aus den Läufen je Merge, nicht aus einem vollen `task ci`-Lauf. Der
Zugänglichkeitsbaum ist weiter nur über CDP geprüft, nicht mit einem Bildschirmleser.

**Belege Ankündigungen und Aufräumrunde 2:**

```
nach dem Merge 26e5d48 (mit Ankündigungen)   task web:test 996 bestanden, storybook 308, e2e 24
Aufräumrunde 2, task web:test                3 Läufe mit je 117 Dateien, 1034 Tests bestanden
Aufräumrunde 2, storybook                    315 bestanden
e2e vor den Review-Korrekturen (voll)        532 bestanden, 2 gescheitert (Telegram-Fall,
                                             behoben in 3a6ab4f)
e2e nach den Korrekturen                     sechs Specs 72/72, Chromium und Firefox
```

Das volle `task ci` auf `fa81401` steht aus (Prüfer läuft). Der volle e2e-Lauf stammt von vor den
Review-Korrekturen; nach ihnen liefen nur die sechs betroffenen Specs.

**Gemeinsame Korrekturen unterwegs:**

- Fokus in Dialogen bei «Bewegung reduzieren»: react-aria `runAfterTransition` zählt nur das erste
  `transitioncancel`, der Fokus blieb aus (`988d1a6`, `470a49b`). `focusOnMount` fokussiert nun in
  einem Microtask nach dem Commit (`c61fe4b`); der Fokus im Commit selbst warf in den Unit-Tests
  «Should not already be working.».
- Fokus in verschachtelten `FormDialog` (`b593486`): ebenfalls im Microtask, sonst zog der
  äussere Fokusbereich den Fokus zurück.
- e2e-Helfer `markLastTabbable` überspringt `[hidden]` und `[inert]` und fragt `checkVisibility`.
- Firefox malte die Beschriftung der versteckten Diagrammtabellen über den Diagrammtitel; die
  Versteckklasse steht nun auf einem umhüllenden `div` (`c5c190b`, `BarChart`, `HeatGrid`,
  `WatchReport`).
- Neue und erweiterte Bausteine unterwegs: `ui/Tabs` mit `isDisabled`, `RadioGroup` mit `hideLabel`
  und `inline`, `TextField` mit `hideLabel`, `BarChart` mit `tickEvery`, `VisuallyHidden` mit
  `as` und `role`, `SelectCheck`, `StreamTile`, `StreamProgress`, `ProfileList` (geteilt).

**Offen (nach K12-7):**

- Ankündigungen (K12-6): Fokus in `MasterDetail` noch zu beheben.
- Aufräumrunde 2: gemeinsame Helfer `afterRender`, `focusTitleIfLost` und `afterDialogClosed`;
  `useSearchSelection` mit unbekannten Reitern; `SaveBar` klebend; Speicher-Wettlauf in
  Hintergrundjobs («Speichern» immer aktiv, keine Anfrage ohne Änderung, «Verwerfen» nur bei
  Änderung, Eingabe während des Speicherns bleibt, wie auf den anderen Seiten); Test von
  `IntegrationsPage` unter hoher Last; Block der `StatusRegion`; Story für `Tabs isDisabled`.
- K12-8 und K12-9.
- Dialoge mit `autoFocus` in Offline und Player (ausserhalb von Konzept 12).

**Entscheid «Wann geschaut wird»** (Marco, 2. November 2026, Frage 18 Nachtrag): das Fenster
umfasst ganze Wochen, `timeWindowDays` = `min(days, 90)` abgerundet auf ein Vielfaches von 7, also
7, 28 oder 84 (365 Tage rechnen über 84). Sonst wirkte ein Wochentag, der 5-mal statt 4-mal im
Fenster liegt, 25 % stärker. Die Schwelle von 200 ms (11.10) gilt für die Rasterabfrage allein;
über einen Zwischenspeicher entscheidet die Messung in K12-9.

**Abweichungen vom Bauplan** (im Review von K12-2b angenommen, in Frage 18 nachgetragen):
`?tab=` und `?item=` über den Hook `useSearchSelection` (`Tabs` und `MasterDetail` bleiben
darstellend); `useUnsavedChanges` gibt die Props für `ConfirmDialog` zurück und kennt die Option
`keep` für Parameter derselben Seite (`library`, `add`, `days`); zusätzliche Tokens
`section.title-size`, `page.title-weight`, `page.title-tracking`, `dialog.gap`; `SaveBar` mit Rand
und Fläche (die alten Tokens gab es nicht); Hilfe-Knopf in Steuerelement-Grösse (44 px, kompakt
32 px statt 24 px im Mockup).

**Belege K12-2b** (Agentenläufe auf dem Zweig):

```
task web:test              111 Dateien, 805 Tests bestanden
task web:storybook:test    269 bestanden
task gen:check             Exit 0
task web:lint              Exit 0
```

Bekannt: `LoginPage.test.tsx` schlägt vereinzelt mit «document is not defined» fehl (schon vor
Konzept 12 vorhanden, ein Wackler, keine Folge dieser Änderungen). Die Bausteine mit Klappzeilen
sind über den Zugänglichkeitsbaum von Chromium (CDP) geprüft, **nicht mit einem echten
Bildschirmleser**; das ist ein Stellvertreter.

**Belege K12-1** (Agentenläufe auf dem Zweig):

```
task server:lint            0 issues.
task gen:check              ohne Abweichung
go test -race               admin, api, cmd/slouchcat ok
task web:test               grün
```

Messung (`docs/perf/verwaltungsseiten.md`, Entwicklungsrechner i7, 1 Mio. Ereignisse):
`GET /admin/stats` bei 90 Tagen p95 **303.8 → 402.2 ms**; die Rasterabfrage allein bei 84 Tagen
p95 **96.4 ms**. Schätzung für CT 190 (Faktor 2.5): rund 105 ms beim realen Bestand, rund 240 ms
beim Bestand der Messung. Ob ein Zwischenspeicher nötig ist, fällt mit der Messung auf CT 190 in
K12-9.

**Offen (Stand K12-1, überholt, aktueller Stand oben):** Ankündigungen, Aufräumrunde 2, K12-8 und K12-9; Abnahme durch Marco nur in K12-9 auf CT 190 (Desktop mit Maus und Handy
mit 44 px); Release 1.8.0 danach als eigenes Release.

## Konzept 11 «Übersicht der Verwaltung»: umgesetzt und abgenommen, Schritte 0 bis 6 (2. November 2026)

Zweig `claude/verwaltung-uebersicht` ab `main` `43311b0`, Umsetzung nach
`docs/planning/11-verwaltung-uebersicht.md` Abschnitt 11.8 mit OMC (`executor` je Schritt,
`code-reviewer` je Schritt, Befunde vor dem nächsten Schritt behoben). Marcos Auftrag vom
1. November 2026: «Bitte starte mit der Entwicklung von Konzept 11.»

- **Schritt 0** (`cb7cf17`): Frage 17 im Entscheidungsprotokoll, ADR 0019, Papier verankert.
- **Schritt 1** (`4c25656`, `4ea3f0c`, `a0b360a`): Fix `JobCounts.paused` im Handler mit Test;
  Vertrag **1.7.0** additiv mit `JobCounts.active`, `nextRun`, `failedByType`,
  `AdminStream.posterUrl` (Serienposter bei Folgen), `Dashboard.attention.abortedScans` und
  `Dashboard.counts` (60-s-Speicher mit Generationszähler und einer Berechnung je Ablauf, geleert
  bei Änderungen über Pflege, Bibliotheken, Konten, Einrichtung und angenommene Einladungen).
  Review: freigegeben, sechs kleinere Befunde behoben.
- **Schritt 4** (`68d8abd`, `00e6e78`): `ui/AdminSideNav` mit Band, Zahlen und Pillen (ein
  Tab-Halt, Pfeil hoch/runter, Pos1/Ende), `AdminSideNavMenu` (Blatt am Handy), `DashCard`,
  `TaskRow`, `StreamRow`, `ActivityFeed`, sechs Symbole, Stories und 15 neue Referenzbilder;
  Kontrasttest für alle acht Profilfarben (Band und Pillen ≥ 4,5:1, keine Ausnahme nötig). Noch
  nicht im Gerüst; die alte `AdminNav` läuft bis Schritt 5. Review: freigegeben, zwölf kleinere
  Befunde behoben. Entscheid für Schritt 5: die Leiste wird im Gerüst lazy geladen (Startbündel,
  P-10).

- **Schritt 2** (`a54405a`, `75ffc3d`): Aktivitätsprotokoll, Migration **00031** (`activity_events`,
  `STRICT`, `kind` ohne CHECK; `AFTER DELETE`-Trigger auf `accounts` und `profiles` löschen die
  Einträge im selben Statement, ADR 0019 Datenschutz), Regeln gegen Flut je Art (Start 30 min je
  Profil und Titel, `job_failed` je Jobart und Stunde, Scan-Fehler je Bibliothek, Grund und Stunde),
  Haken in `playback`, `library`, `jobs`, `admin` und `main.go`, `backup_restored` beim Start nach
  der Wiederherstellung (`DB.Restored`), Aufräumen über einen Haken in `jobs.prune` (30 Tage, höchstens
  2'000), `Dashboard.activity` im Vertrag, eingefrorener Stand `testdata/db/verwaltung.sql`.
  Abweichungen vom Papier 11.4 (begründet, Review bestätigt): `library_id` INTEGER; Löschen per
  Trigger statt im Go-Code. Review: freigegeben, Befunde behoben.
- **Schritt 3** (`4380fa1`, `c55d6a8`, `e45c002`): `POST /admin/server/restart` (`restartServer`,
  `x-visibility: admin`, 202 `RestartAccepted`, 409 `restart_pending` und `backup_busy`, die
  Wiederherstellung ebenso), `server_restart` mit Konto; `RestartPanel` aus `BackupPage` gelöst und
  allgemein (`useId`, Tests für Aufgeben nach 90 s und «Erneut prüfen»). Noch kein Knopf in der
  Oberfläche (Schritt 5). Review: freigegeben, Befunde behoben.

- **Schritt 5** (`a67fdf9`, `2d52b1f`, `c265df3`, `65cf024`, `00b6880`): Verwaltungsleiste im
  Gerüst statt der App-Leiste auf `/admin*` (lazy geladen mit Rückfall, `data-shell="admin"` aus
  `index.html` vor dem ersten Bild, Breite ab 768 px reserviert, Fokus wandert beim Wechsel der
  Leisten mit), Blatt-Knopf unter 768 px; Übersicht neu mit acht Karten in zwei Spalten, Hinweisen
  in der Reihenfolge von 11.1, «Letzte Aktivität», zugeklapptem Server-Protokoll, «Nach Updates
  suchen» und «Neu starten» mit Rückfrage und `RestartPanel` (409 `restart_pending` zeigt direkt
  die Warteanzeige); Verlust-Bedingung auf «Bibliotheken» wie im Server (`!lossAcceptedAt`);
  `ui/AdminNav`, Bereichskarten und Fehlschlag-Tabelle entfernt, Sprachschlüssel bereinigt.
  Abweichungen (Review bestätigt): Abzeichen A-5 ausserhalb von `/admin` zusätzlich an
  «Verwaltung» der App-Leiste; Karte Webhooks behält ihren Satz statt drei Kennzahlen; Karte
  Server nur mit Fakten, Warnungen zu Grafikchip und inotify in den Hinweisen; Symbol `download`
  für Webhooks; Laufzeit aus `Health.uptimeSeconds`. Review: Änderungen verlangt (Fokusverlust
  beim Leistenwechsel, Major), alle Befunde ausser Dateiaufteilung von `AdminHomePage.tsx` behoben.

**Belege Schritt 5** (`verifier`, HEAD `00b6880`, frischer Lauf):

```
$ task ci                                   EXIT=0
web test:  Test Files  93 passed (93)
web test:       Tests  741 passed (741)
web:storybook:test  212 passed (16.7s)
ci:e2e  498 passed (25.4m)                  Chromium und Firefox, 0 rot
A-9 log scan: 83154 lines of …/server.log, 17 secrets of the run, 0 findings
```

Server: `go test -race` 33 Pakete ok, kein `FAIL`. Fokus-Nachweis in
`web/e2e/admin-home.spec.ts` (Enter auf «Verwaltung» fokussiert «Übersicht», «Zurück zur App»
fokussiert «Start»); Fokusfalle im Blatt mit Tab und Umschalt+Tab geprüft.

**Belege Schritt 2 und 3** (Agentenläufe, frischer lokaler Server):

```
$ curl -X POST …/admin/server/restart
{"restartAt":"2026-11-02T00:08:01.445668948Z"}   HTTP 202
$ curl -X POST …/admin/server/restart
{"code":"restart_pending",…,"status":409}        HTTP 409
Log: restart requested by the administration account_id=1 … restarting … listening startup_ms=1554
GET /admin/dashboard (gleiches Cookie, nach dem Neustart):
  {"kind":"server_started","detail":{"version":"dev"}},
  {"kind":"server_restart","accountEmail":"dod@example.test"}
Nach Scan und Wiedergabe: playback_started, scan_done {"newTitles":22}, scan_started {"trigger":"manual"}
```

`go test -count=1` grün für `admin`, `api`, `auth`, `jobs`, `library`, `playback`, `store`
(eingefrorene Stände, Migration 00031, Wiederherstellung) und `cmd/slouchcat`; `task server:lint`
`0 issues.`; `task server:gen:check` und `task web:gen:check` ohne Abweichung; `task web:test`
93 Dateien, 730 Tests grün.

**Belege Schritt 1 und 4.** Auf dem Zweig mit Schritt 1 und 4 zusammen:

```
$ task web:lint
All matched files use Prettier code style!
$ task web:test
web test:  Test Files  92 passed (92)
web test:       Tests  729 passed (729)
```

Schritt 1 (Agentenlauf): `task ci:web` grün; `task ci:server` grün bis auf
`internal/library` `TestPodcastFolderPairsFileWithFeedEpisodeAfterProbe`. Ursache: veraltete lokale
Test-Medien (`testdata/media/Podcasts/episode-*.mp3` vom 20. Oktober ohne `date`-Tag; der Generator
überspringt vorhandene Dateien); neu erzeugt, seither grün. Kein Codefehler, die CI erzeugt die
Medien bei jeder Änderung des Generators neu;
nach den Review-Befunden `go test` für `admin`, `api`, `auth`, `store` ok,
`golangci-lint` `0 issues.`, `task server:gen:check` ohne Abweichung. Schritt 4 (Agentenlauf):
`task web:storybook:test` in Docker `215 passed`. Beispielantwort von `GET /admin/dashboard` aus
dem Handlertest: `jobs.active`, `jobs.failedByType` mit geschwärztem Fehler, `jobs.nextRun`,
`attention.abortedScans`, `counts {accounts, maintenanceOpen, titles}`, `streams[].posterUrl` mit
dem Hash des Serienposters. e2e lief noch nicht (keine Änderung der Oberfläche bis Schritt 5).

- **Schritt 6** (Abnahme und Doku): CT 190 läuft seit 2. November 2026, 08:01 Uhr, auf
  `ghcr.io/slouchcat/slouchcat:verwaltung-955709b` (`v1.6.0-58-g955709b`), gebaut auf dem CT aus
  `git archive 955709b`, davor `1.6.0`, Sicherung `.env.bak-vor-verwaltung`. Migration 00031 in
  235 ms nach der Datenbanksicherung `pre-migration-v1.6.0-58-g955709b-…`, Start 2'372 ms, `healthy`
  nach rund 4 s, QSV erkannt (`docs/perf/verwaltung.md` 1). **Von Marco abgenommen am
  2. November 2026** («Abgenommen»). Versionsstellen auf 1.7.0 (`deploy/.env.example`,
  `deploy/compose.yaml`, `deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`);
  Release-Notes als `release-notes-1.7.0.txt` im Wurzelordner (unversioniert wie 1.5.0 und 1.6.0,
  Beschriftung des Tags). `docs/perf/measure-home.sh` kennt neu `SLOUCHCAT_PAUSE` für den kalten
  Fall. Papier als umgesetzt markiert.

**Messung** (`docs/perf/verwaltung.md` 2, CT 190, 2. November 2026): `GET /api/v1/admin/dashboard`
warm p95 6.0 ms (n=60), kalt p95 6.1 ms (n=20, 61 s Pause, `counts` jedes Mal neu gerechnet);
Latte 200 ms, der Rückfall aus 11.9 entfällt.

**Prototyp gegen gebaute Seite** (`docs/planning/mockups/11-verwaltung-prototyp.html`, Variante B,
Desktop, gegen die Aufnahme des e2e-Servers bei 1440 px): gleich sind Leiste mit Band-Gruppentiteln,
Zahlen und Pillen, Reihenfolge und Raster der acht Karten, Kopf mit «Live, alle 5 Sekunden»,
Aufgaben mit drei Kennzahlen, zugeklapptes Server-Protokoll. Abweichungen in der Gestaltung der
Karteninhalte (abgenommen, keine Funktionslücke):

- Server: Fakten ohne getönte Kästchen; Update-Stand als Zeile «Updates: Aktuell» statt Pille
  «aktuell» mit «Geprüft heute, …».
- Jetzt läuft, Webhooks: Leerzustand als Satz ohne getönten Kasten mit Symbol; Webhooks ohne
  Erklärsatz zu Radarr und Sonarr.
- Integrationen: Liste «Name: Zustand» in einer Spalte statt Chips in zwei Spalten.
- Speicher: Legende «Belegt» und Zeile «Frei: … von …» statt Kopfzeile «x GB von y GB» und
  «Frei · % belegt».
- Kartenlinks unterstrichen (`TextLink` wie in der übrigen App) statt Akzentfarbe mit Pfeil.

**Offen:**

- `activity_events` nach einem Tag (3. November 2026) auslesen; Ausgangsstand 7 Zeilen
  (`docs/perf/verwaltung.md` 3).
- Push und Pull Request auf Marcos Wort; beim Merge Tag `v1.7.0` (setzt Marco).

## Nachtrag Konzept 10: «Nur Bilder» bei Ordnern mit einer Quelle (1. November 2026)

Zweig `claude/fix-apply-images-single-source` ab `main` `da5d854` (Merge von PR #58). Befund vom
`apply`-Lauf auf CT 190 nach dem Merge: die Hintergrund-Kette auf `["", "de", "en"]` gestellt und
«Nur Bilder» gestartet (Lauf 124231, 2'095 Titel) – alle `metadata.fill`-Kinder endeten in einer
Sekunde mit `item provenance recorded … fields=0`, keine TMDB-Anfrage, kein Bild neu entschieden.
Ursache: `fill` kehrt bei einem Ordner mit einer Quelle vor jedem Abruf zurück (`recordIdentifier`,
Papier 1.1); Bilder entschied bis dahin nur der Match (`matchImages`). Die Bibliothek «Filme» auf
CT 190 hat nur TMDB. «Texte und Bilder» (Lauf 128425, Match je Titel, rund 6 min) setzte die Kette
dann um; das ist die Umgehung auf dem Stand 1.6.0.

**Gebaut.** `itemPayload.Images` (Paket `metadata`), `handleFill` ruft damit `fillImages`, das die
Ein-Quellen-Abkürzung überspringt und die Datensätze holt; `metadata.apply` reiht das Kind mit dem
Flag und dem Schlüssel `fill:images:<id>` ein (neben einem wartenden `fill:<id>` des Matches, dessen
Payload das Flag sonst nicht bekäme). Der gewöhnliche `fill` und alle anderen Aufrufer sind
unverändert; Vertrag unverändert (1.6.0). Papier Abschnitt 14 nachgeführt.

**Belege.** Ohne Fix schlägt `TestApplyImagesRedecidesWithOneProvider` fehl (Hintergrund bleibt
der ohne Text, obwohl die Kette `en` zuerst nennt); mit Fix:

```
$ go test ./internal/metadata/
ok  	github.com/slouchcat/slouchcat/server/internal/metadata
$ go tool golangci-lint run ./internal/metadata/... ./internal/admin/... ./internal/api/...
0 issues.
```

`task ci` lief in dieser Sitzung nicht lokal (der Entwicklungsrechner hatte am 1. November 2026 keinen
Zugriff auf das Arbeitsverzeichnis unter `/mnt/Nerdcloud`, Klon unter `~/src/slouchcat`); der
CI-Lauf des Pull Requests war der Beleg (PR #59, 17 Checks grün, gemergt als `6d562b8`).

**Beleg auf CT 190 (1. November 2026, 16:25 bis 16:32).** CT 190 auf `metadaten-6d562b8`
(`v1.5.0-21-g6d562b8`, auf dem CT gebaut aus `git archive 6d562b8`, Sicherung `.env.bak-vor-fix-6d562b8`,
keine Migration). «Nur Bilder» auf der Bibliothek «test» (304 Titel, nur TMDB) mit der Logo-Kette
testweise auf `en, de` (Lauf 137118), dann zurück auf `de, en` (Lauf 137853):

```
item filled … providers=["tmdb"] fetched=1      329 bzw. 279 Zeilen, 0 «provenance only»
Toy Story 4, Over the Hedge: Logo de → en → de
job failed 0, level=ERROR 0
```

Vor dem Fix endeten dieselben Kinder mit `item provenance recorded … fields=0` und ohne Anfrage.
Die Einstellungen stehen danach wieder wie vor dem Beleg.

## Konzept 10 «Metadaten-Einstellungen»: umgesetzt, Pull Request offen (31. Oktober 2026)

Zweig `claude/festive-swanson-7af516` ab `main` `d3d73bc` (Merge von PR #57, Konzept 10). Umsetzung
nach `docs/planning/10-metadaten-einstellungen.md` Abschnitt 10, ein Commit je Schritt, `task ci`
grün vor jedem Abschluss (Storybook-Vergleich ab Schritt 5 lokal mit Docker, siehe je Schritt). Marco hat
am 31. Oktober 2026 alle Fragen wie vorgeschlagen beantwortet (Frage 16) und die Umsetzung
beauftragt. Alle acht Schritte (0 bis 7) sind committet (PR #58); CT 190 läuft auf dem Kopf des Zweigs,
der `apply`-Lauf dort ist gemessen. Offen für Marco: Merge und Tag `v1.6.0` (Vertrag 1.6.0,
Release-Notes-Entwurf unten). Nicht mergen; Marco entscheidet.

### Schritt 0 — Entscheide und Papiere (`b0649e4`, 31. Oktober 2026)

Reiner Doku-Commit: Frage 16 in `docs/planning/04-entscheidungen.md` (Tabellen 11.1 und 11.2 des
Papiers, Vermerk zu Entscheid 6 mit der Wirkung auf neue Titel), ADR 0018
`docs/adr/0018-metadaten-sprachen-bilder-freigabeland.md` als Teilnachfolger von ADR 0015 (Abschnitt
«Bilder») und Ergänzung von ADR 0006 (Trailer-Sprachen) mit Hinweisen in beiden Status-Zeilen, Idee 01
auf «Übernommen (Teil B)» mit der Restliste aus Abschnitt 1.3 des Papiers, `docs/ideas/README.md`,
Kommentar an Issue #8 (`issuecomment-6541846035`), Papier auf `d3d73bc` verankert mit neuem Abschnitt
14 «Abweichungen während der Umsetzung». Dieser Statuseintrag kam erst mit Schritt 1 in die Datei
(der Schreibvorgang in Schritt 0 landete nicht im Commit).

DoD-Beleg `task ci` auf dem unveränderten Code von `main`:

```
$ task ci
… ci:server grün, ci:web: web test FAIL src/features/offline/OfflinePlayer.test.tsx
  > stops while playing once the rest of the day is played (1159 ms, Timer-Flake)
$ cd web && npx vitest run src/features/offline/OfflinePlayer.test.tsx
 Test Files  1 passed (1)   Tests  15 passed (15)
```

Der eine rote Test war ein Zeitflattern des Offline-Players unter Last (`ci:server` lief parallel);
allein läuft er grün. Im CI-Lauf von Schritt 1 war er grün (679 passed).

### Schritt 1 — Sprachen (31. Oktober 2026)

**Was gebaut ist.** Migration `00028_metadata_languages.sql` nach Vorlage: `item_texts` und
`item_genres` neu ohne `CHECK (lang IN ('de','en'))`, `item_texts.rank` (Bestand `de` 0, `en` 1),
Indizes `item_texts_sort_key` und neu `item_texts_rank`, die Trigger `search_texts_*` und
`items_genres_*` neu (die Genre-Trigger lesen die Schlüssel des `genres`-Objekts statt fest
`'de'`/`'en'`), `profiles.metadata_language`. Paket `metadata`: `settings.go` (die zwölf Schlüssel
`metadata.*` als `Settings` mit Vorgaben, `Validate`, `ValidateTextLangs`, `Effective` noch ohne
Bibliothek, `AvailableMetadataLanguages`, `ProviderLanguages`), `languages.go` (statische BCP-47-Liste:
ISO 639-1 plus TMDB-Regionsvarianten, `KnownLanguage`), `textLangs` an allen sechs Stellen des Match
und im `fill` durch die wirksame Liste ersetzt, `rank` je Zeile, `pruneTexts` (Löschregel 6.1),
`genresJSON` statt `genres{DE, EN}`, TVDB-Sprachtabelle aus `/languages` mit statischem Rückfall,
Trailer-Kette in den primären Untersprachen der Liste, Feed-Texte in jeder Sprache der Liste.
Paket `visibility`: `Scope` trägt Metadaten- und Oberflächensprache, `pickTexts`/`pickGenres` mit
der Kette «Metadatensprache → Oberflächensprache → Zeilen nach Rang», Sortierschlüssel der
Bibliotheksseite und Genrefilter in SQL mit beiden Sprachen, Verwaltungssuche und System-Abfragen
(`admin.sql`, `admin_stats.sql`, `spotlight.sql`, `collections.sql`) mit der Rang-Zeile als dritter
Stufe. Profil: `metadata_language` im Modell, `updateProfile` prüft gegen die verfügbaren Sprachen
(422 `metadataLanguage: invalid_value`, `""` setzt zurück), `getSession` liefert
`availableMetadataLanguages`. Vertrag **1.6.0** (additiv): `Profile.metadataLanguage`,
`ProfileUpdate.metadataLanguage`, `SessionInfo.availableMetadataLanguages`, Schema
`MetadataLanguage`; `MetadataProviderInfo.languages` nennt je Quelle die Sprachen der Serverliste,
die sie liefert. Abweichungen vom Papier mit Begründung in dessen Abschnitt 14.

**Tests** (neu): `TestMigration00028KeepsTriggersAndOpensTheLanguages` (Trigger, Indizes, Ränge,
Suche nach einem `es`-Text, Genre-Trigger mit drittem Schlüssel, Profilspalte),
`TestKnownLanguages`, `TestSettingsDefaultsParseAndValidate`,
`TestMatchFetchesEveryLanguageOfTheListAndPrunesTheRest` (der Blocker-Fall: drei Sprachen über
einen `[tmdb]`-Ordner, drei TMDB-Anfragen, Ränge 0/1/2, Genres mit drittem Schlüssel; Liste
schrumpft → `es`-Zeile weg; gesperrtes Feld hält jede Zeile), `TestAvailableAndProviderLanguages`,
`TestPickTextsChainWithThirdLanguage`, `TestThirdLanguageThroughTheReader` (Detail, Rückfall
feldweise, Genrefilter und Facette in der dritten Sprache, Buchstabe, Entdecken-Genres),
`TestContractMetadataLanguage` (Session, 422, Wechsel, Rücksetzen). Angepasst:
`TestLibraryItemsLetters` (P6 ohne englischen Schlüssel nimmt jetzt den deutschen am Rang 0 statt
des Dateinamens, das ist die Kette), `TestSetupFlowEndToEnd` (Session trägt die Sprachen).

DoD-Belege:

```
$ task ci                                   (Zweig b0649e4 + Schritt 1, alles gestaged)
server lint:   0 issues.   itemsaccess, go vet, testgroups --check grün
server test:   ok  … 33 Pakete (admin 483.8 s, api 440.7 s, store 306 s auf dem NAS-Mount), kein FAIL
web gen:check, lint grün; web test:  Test Files  85 passed (85)   Tests  679 passed (679)
storybook:test: permission denied … docker.sock  (kein Docker in dieser Umgebung, wie bei Konzept 07 bis 09;
                Schritt 1 ändert keine Komponente aus web/src/ui, Baselines unberührt; CI auf GitHub prüft sie)
$ task build   go build … -X main.version=v1.5.0-8-gb0649e4-dirty -o bin/slouchcat   exit=0
$ task ci:e2e  479 passed (25.4m), 1 failed: [firefox] admin-streams.spec.ts:39 «its player stops within 5 s»
$ task e2e -- e2e/admin-streams.spec.ts   1 passed (chromium), 1 failed (firefox, derselbe 5-s-Fall)
$ go test ./internal/metadata/ -run 'TestKnownLanguages|TestSettingsDefaults|TestMatchFetchesEvery|TestAvailableAndProvider'  ok
$ go test ./internal/visibility/ -run 'TestPickTexts|TestThirdLanguage|TestLibraryItems'   ok
$ go test ./internal/api/ -run 'TestContractMetadataLanguage|TestContractProfileLanguage|TestSetupFlowEndToEnd|TestAuthorize'  ok
$ go test ./internal/store/ -run 'TestMigration00028'   ok
```

Der eine rote e2e-Fall ist das bekannte 5-Sekunden-Zeitbudget von `admin-streams.spec.ts` in Firefox
(schon bei Konzept 08 und 09 als zeitabhängig und ohne Bezug notiert; `data-ended-reason` kommt in
Firefox nach dem Beenden durch den Administrator zu spät). Er berührt keine Zeile dieses Schritts
(Wiedergabe, nicht Metadaten) und war im Chromium-Lauf grün.

**Messung `listLibraryItems`** (Papier 8, Latte ±10 %): `docs/perf/metadaten.md` Abschnitt 1.
Fünf Läufe (main zweimal, Zweig mit de+en zweimal, einmal mit `es` als dritter Sprache, je 50'570 Titel
und 90'802 bzw. 136'203 Textzeilen): die schweren Serienfälle (rund 190 ms p95) liegen in allen Läufen
innerhalb von 2 %, die leichten Filmfälle schwanken zwischen Läufen desselben Binaries stärker (p50 20 bis
48 ms) als zwischen den Binaries. Lauf 1 des Zweigs zeigte den doppelten `item_texts`-Join bei gleicher
Metadaten- und Oberflächensprache; der zweite Join entfällt seither in diesem Fall.

### Schritt 2 — Bilder im Scanner, im `fill` und in der Pipeline (31. Oktober 2026)

**Was gebaut ist.** Migration `00029_item_images.sql` nach Vorlage: `images` neu mit `kind` um
`logo`, `format` um `png`, `provider` (Rückfüllung nach dem Host der `source_url`); `item_images`
(entschiedene Quelle je Titel und Art, aus `tmdb_poster_path`/`tmdb_backdrop_path` gefüllt,
`lang = ''`, Quelle nach Host); `item_local_images` (leer, der nächste Scan füllt sie; mit
`root_id`, Abschnitt 14 des Papiers). Kandidaten je Quelle: TMDB über `append_to_response=images`
mit `include_image_language=<Vereinigung der Ketten>,null` am Detail-Abruf der `recordLang`-Sprache
und an der Staffel (`tmdb.go` `Images`, `imageQuery`; `tmdbProvider.imageLangs` liest die
Einstellungen je Aufruf), TVDB-Artworks mit `language`, `width`, `height` (Typen 2, 3, 23;
Sprache über die Tabelle aus `/languages`), AniList Cover und Banner als Vorgabe ohne Sprache,
lokale Dateien aus `item_local_images` als `file:<rel>?<size>-<mtime>`. Die Wahl in sechs Stufen
(`images_choice.go`: `chooseImage`, `decideImages`, `imageSources` mit der festen Reihenfolge
`["local", …Ordnerliste, "fanart"]`, `writeImageDecisions`), eingehängt in den **Match**
(`matchImages`: der Erkenner als einzige Quelle, auch für Staffelposter und Folgen-Standbild) und
in den **Fill** (`writeFill`); Match und Fill schreiben die zwei Pfadspalten nicht mehr. Pipeline:
`image.fetch` liest `item_images` (`imageSource`: TMDB-Pfad, `.svg` → `.png`, TVDB/AniList/Fanart-
Hosts, `file:` über die Wurzel der Scanner-Zeile), `logo` in `itemImageKinds` für Film und Serie
(Breiten 400/800), Formate **je Art** (`formatsOf`: Logo PNG und WebP, kein JPEG;
`transcode.ImagePNG` mit `-c:v png -f image2 -update 1`, Alphakanal bleibt), `scaleLocked` behält den
Medientyp des Originals, Sperre **mit** Wahl (`chosen = 1`) holt genau diese Quelle, Sperre **ohne**
Wahl skaliert nur, eine ausgeschaltete Art (`metadata.image_kinds`) verliert Zeilen und Dateien
beim nächsten Lauf (`dropKind`), eine unbrauchbare Quelle (`errImageSkipped`) überspringt die Art
mit Warnung statt den Job zu brechen. Scanner: `walkRoot` und die Pfad-Scans sammeln Bilddateien je
Ordner, `syncLocalImages` (`library/local_images.go`) ordnet sie nach 4.6 zu (Film im eigenen
Ordner: `poster` > `folder`, `fanart` > `backdrop`, `logo` > `clearlogo`; Film direkt in der Wurzel
nur `<stem>-…`; Serie über den Serienordner; Staffel `seasonNN-poster`; Folge `<stem>-thumb`;
`landscape` nie), liest nur den Header über die Wurzel (JPEG, PNG, eigener WebP-Header-Leser) und
pflegt die Tabelle (Ersetzung über Grösse/Änderungszeit, Entfernung). Vertrag (weiter 1.6.0,
additiv): `ImageKind` um `logo`, `ItemImages.logo` (vom Server nur in `getItem` gesetzt),
`getAdminItemImage` nimmt `ImageKind`; `getItemImage` liefert Logos in `w400`/`w800` als WebP oder
PNG (Rückfall je Art in `GetItemImage`/`AdminGetItemImage`). `ListItemsMissingImages` liest
`item_images`. Abweichungen vom Papier mit Begründung in dessen Abschnitt 14.

**Tests** (neu): `TestMigration00029CarriesTheImagePathsIntoItemImages`, `TestChooseImageSteps`
(die sechs Stufen, Stimmenregel, Mindestbreite, «TVDB-de schlägt TMDB-en», zu kleine lokale Datei
verliert), `TestDecideImagesHonoursLocksChoicesAndSwitches` (Sperre, Wahl, Schalter, «local bleibt
nach dem zweiten fill», lokale Dateien aus), `TestMatchAndFetchWithLogoAndLanguageChain` (deutsches
Poster vor englischem, Hintergrund ohne Text, SVG-Logo als PNG geholt, PNG mit Alphakanal und WebP
abgeleitet, kein JPEG, Logo-Schalter aus löscht Zeilen und Dateien),
`TestLocalImageBeatsTheProviders` (lokale `poster.jpg` über die Wurzel, zweiter Fill behält sie,
Schalter aus gibt TMDB), `TestScanListsLocalImagesOfMovies`, `TestScanListsLocalImagesOfSeries`,
`TestLocalImageOutsideTheRootIsNeverRead` (Symlink aus der Wurzel). Angepasst: `fill_test`
(Poster-Herkunft `tvdb`, der Fixture-Fall des Papiers), `series_test` und `fill_test` lesen
`item_images` statt der Spalten.

DoD-Belege:

```
$ git add -A && task ci                     (Zweig e8290b4 + Schritt 2, alles gestaged)
server lint:   0 issues.   itemsaccess, go vet, testgroups --check grün
server test:   ok  … 33 Pakete (store 720 s, admin 603 s, api 573 s auf dem NAS-Mount), kein FAIL
web gen:check, lint grün; web test:  Test Files  85 passed (85)   Tests  679 passed (679)
storybook:test: permission denied … docker.sock  (kein Docker, wie bei Schritt 1; Schritt 2 ändert keine
                Komponente aus web/src/ui, Baselines unberührt; CI auf GitHub prüft sie)
$ task build   go build … -X main.version=v1.5.0-9-ge8290b4-dirty -o bin/slouchcat   exit=0
$ task ci:e2e  480 passed (25.3m)   A-9 log scan: 77338 lines, 17 secrets of the run, 0 findings
$ go test ./internal/metadata/ -run 'TestChooseImageSteps|TestDecideImages|TestMatchAndFetchWithLogo|TestLocalImageBeats'  ok
$ go test ./internal/library/ -run 'TestScanListsLocalImages|TestLocalImageOutsideTheRoot'   ok
$ go test ./internal/store/ -run 'TestMigration00029'   ok
$ bash nas-scan.sh bin/slouchcat step2     == step2 scan: 1:done:1789 in 220.4 s (kalt) / 6.2 s (warm)
                                            local_images ('backdrop', 207) ('logo', 119) ('poster', 210); total 536, titles 211
$ bash nas-scan.sh bin-main main           == main scan: 1:done:1789 in 8.2 s / 4.2 s (warm)
```

Das Logo im Cache (DoD «ein Titel mit Logo im Cache», Papier 10 Schritt 2) belegt
`TestMatchAndFetchWithLogoAndLanguageChain` im Paket `metadata`: der Erkenner liefert ein SVG-Logo,
`image.fetch` holt es als PNG (`.svg` → `.png`), legt `logo/w400.png`, `logo/w400.webp`,
`logo/w800.png`, `logo/w800.webp` ab (kein JPEG), und der Alphakanal überlebt die Ableitung
(`transcode.ImagePNG`). Ein Logo aus der echten TMDB (ohne Schlüssel lokal nicht möglich) folgt in
Schritt 7 auf CT 190.

**Messung NAS-Scan** (Papier 8, Latte «vernachlässigbar»): `docs/perf/metadaten.md` Abschnitt 2.
Vier Läufe über `/mnt/nerdnas/medien/Filme` (1'789 Filmordner): der erste, kalte Lauf (220 s) wärmt den
Verzeichnis-Cache des NAS, unabhängig vom Binary; mit warmem Cache braucht der Zweig 3.6 s statt 3.2 s
(`main`), also 0.4 s für die Header von 536 Bilddateien in 211 Ordnern (`folder.jpg`, `backdrop.jpg`,
`logo.png`).

### Schritt 3 — Einstellungen, Vertrag, `metadata.apply`, Freigabeland (31. Oktober 2026)

**Was gebaut ist.** Migration `00030_library_metadata.sql` (Abweichung je Bibliothek: `text_langs`,
`images` als JSON, `NULL` = wie Server). Paket `metadata`: `LibraryDeviation` (Lesen, Prüfen,
Speichern, Entfernen bei «alles wie Server»), `Effective(libraryID)` legt die Abweichung über den
Server-Standard, `AvailableMetadataLanguages` ist die Vereinigung aller Listen (Server zuerst),
`UpdateSettings` schreibt die zwölf Schlüssel auf einmal nach `Validate`; die Sicht für die
Verwaltung in `settings_api.go` (`MetadataSettings`, `UpdateMetadataSettings`, `LibraryMetadata`,
`UpdateLibraryMetadata`, `Apply`; mit `affectedTitles`, `localImageTitles`, `knownLanguages`). Job
`metadata.apply` (`apply.go`): Ereignis-Jobart im Register (Gruppe `metadata`, Pool `general`,
Priorität 1, kein `Run`), Payload `{libraryIds, what}`, Idempotenzschlüssel je Umfang; der Handler
reiht je gematchtem Film und je Serie `metadata.match` ein (`what` mit `texts`) oder `metadata.fill`
und `image.fetch` (`what = ["images"]`), hebt wartende Kinder an (`RaiseQueuedPriority`) und meldet
«n Titel eingereiht» als Fortschritt. Freigabeland: `ratingOrder(country)` stellt das gewählte Land
vor die Kette DE → AT → CH → GB → US, `fskFromCertificationsFirst` liest es zuerst; Match und Fill
lesen das Land aus den wirksamen Einstellungen; ein Länderwechsel senkt eine gespeicherte Stufe
derselben Quelle nicht (K-3, Papier 14). `metadata.tmdb_include_adult`: `Client.Search` sendet
`include_adult=true`, wenn gesetzt (Titelsuche des Matches und Verwaltungssuche). Vertrag 1.6.0
(additiv) um fünf Operationen mit `x-visibility: admin`: `getMetadataSettings`,
`updateMetadataSettings` (`PUT /admin/settings/metadata`), `getLibraryMetadata`,
`updateLibraryMetadata` (`/admin/libraries/{id}/metadata`), `applyMetadata`
(`POST /admin/metadata/apply`, 202 `{jobId, titles}`); Schemata `MetadataSettings`,
`MetadataSettingsUpdate`, `ImageLangs`, `LibraryImages`, `LibraryMetadata`,
`LibraryMetadataUpdate`, `ApplyMetadataRequest`, `ApplyMetadataResponse`. Verwaltung (`admin`)
reicht die fünf Operationen an `metadata` durch; Handler in
`api/metadata_settings_handlers.go`; Einträge im Vertragstest (`adminRegistry`).

**Tests** (neu): `TestMigration00030CreatesLibraryMetadata`, `TestEffectiveSettingsWithLibraryDeviation`
(Abweichung wirkt nur auf die Bibliothek, Vereinigung der Sprachen, 422 `ui_lang_required` und
`invalid_value`, Rücksetzen, 404, Speichern der Serverliste mit Pflicht `de`),
`TestApplyQueuesChildrenWithoutDoubles` (Zahl der Titel je Umfang, ein Lauf je Umfang, ein Kind je
Titel, `images` ohne Match, kein Doppel, Register-Eintrag als Ereignis-Jobart),
`TestRatingCountryReadFirst` (Reihenfolge, Neuzugang bekommt die Stufe des zuerst gelesenen
Landes, Länderwechsel senkt nicht; die zwei Fälle aus Papier 9.1 als Metadaten-Tests, Papier 14).
`TestContractCoversEveryOperation` und `TestContractAdminOperations` decken die fünf Operationen.
Eingefrorener Stand `testdata/db/metadaten.sql` (Migrationen 00028 bis 00030 in einem Stand, Papier 14)
mit `TestFrozenMetadatenStateCoversTheConcept`; der Eintrag in `testdata/db/README.md` nennt Herkunft und
Daten. Zwei Nachbesserungen aus dem CI-Lauf: `TestRegisterTypesSchedules` zählt jetzt neun Handler
(`metadata.apply` kam dazu), und die Regel «ein Länderwechsel senkt nicht» greift nur noch bei einer
**echt tieferen** Stufe; bei gleicher Stufe nimmt die Quelle das neu gelesene Land an
(`TestAssignMatchAndRefresh`: ein neu zugeordneter Titel trug sonst die Quelle `tmdb:DE` seines
Vorgängers; Papier 14 nachgeführt).

DoD-Belege:

```
$ git add <Schritt 3> && task ci                (Zweig 50a74f0 + Schritt 3 gestaged, Schritt 4 im Arbeitsbaum;
                                                Schritt 4 ändert keine Server-Datei)
server lint:   0 issues.   itemsaccess, go vet, testgroups --check grün; server:gen:check grün
server test:   ok  … 33 Pakete (api 419.7 s, playback 317.8 s, metadata 311.3 s, library 297.3 s;
               admin, store aus dem Cache des abgebrochenen Laufs mit demselben Code), kein FAIL
$ go build ./... && go vet ./internal/{metadata,admin,api,store}/   auf dem gestagten Baum allein (git archive)
                                                → STEP3-INDEX-BUILDS
$ bash freeze-metadaten.sh   migration applied 28/29/30; rows: 3 item_images, 1 library_metadata, 1 es texts
                             → testdata/db/metadaten.sql (1607 Zeilen)
$ go test ./internal/store/ -run 'TestFrozenMetadaten|TestFrozenStatesMigrate' -count=1   ok (127.0 s)
$ go test ./internal/metadata/ -run 'TestAssignMatchAndRefresh|TestRegisterTypesSchedules|TestRatingCountryReadFirst' -count=1   ok
```

Der Web-Teil von `task ci` (Lint, Komponenten- und Storybook-Tests) folgt mit Schritt 4: das Web
dieses Commits ist nur der generierte Client (`api-client`-Lint lief grün im selben Lauf).

### Schritt 4 — Oberfläche: Seite «Metadaten», Bibliothek, Profil, Logo beim Zuschauer (31. Oktober 2026)

**Was gebaut ist.** Neue Verwaltungsseite `/admin/metadata` (`web/src/features/admin/MetadataPage.tsx`,
Sektion «Metadaten» in der Gruppe Bibliothek mit dem neuen Icon `image`): **Geltung** als Segmente
«Standard | <Videobibliothek> …» (über fünf Bibliotheken das `SelectField`), bei einer Bibliothek die
Schalter «Sprachen abweichend» und «Bilder abweichend», nicht abweichende Abschnitte gedimmt mit «wie
Server», die globalen Abschnitte ausgeblendet; **Sprachen** als geordnete Chips (Position, nach vorne,
nach hinten, entfernen; die letzte Oberflächensprache ist nicht entfernbar, E-9), «Sprache wählen»
über `Intl.DisplayNames`, darunter welche Quelle welche Sprache nicht kennt und die YouTube-Rechnung
(100 Suchen am Tag geteilt durch die Zahl der Grundsprachen); **Bilder**: Poster und Hintergrund
«immer», Logo, Staffelposter, Folgenbild als Kontrollkästchen, je Art die Bildsprache-Kette mit «Ohne
Text»; **Güte** (Mindestbreiten, «Nach Bewertung wählen»), **Quellen** (TMDB-Erwachseneninhalte,
lokale Dateien mit Zahl der Titel, Fanart.tv mit Link auf Integrationen), **Altersfreigabe** (Land),
**Anwenden** (Was, Wo mit Titelzahl, «Jetzt anwenden», «Noch wartend» und letzter Lauf aus
`listJobTypes`); klebende **Speicherleiste** mit «Ungespeicherte Änderungen» / «Gespeichert»,
«Verwerfen», nach dem Speichern «n Titel betroffen – jetzt anwenden?». Feldfehler des Servers
(`langs_empty`, `lang_unknown`, `ui_lang_required`, `chain_duplicate`, `country_unknown`) über
`formErrors` am Abschnitt. Route mit `?library=<id>` (`validateSearch`). Bibliothekskarte: Zeile
«Metadaten: wie Server» / «Sprachen abweichend» / «Bilder abweichend» mit Link auf die Seite.
Profil: Feld «Sprache der Beschreibungen» (nur mit dritter Serversprache oder gesetztem Wert, erster
Eintrag «Wie Oberfläche», die Oberflächensprache selbst fehlt in der Liste), Chip auf der Profilkarte.
Zuschauer: `TitleOrLogo` (`web/src/ui`) setzt das Logo ins `<h1>` der Detailseite und in die
Spotlight-Folie, `alt` = Titel, Rückfall auf den Text bei Ladefehler (offline). Texte de/en, keine
harte Farbe. Stories `UI/TitleOrLogo` (Text, Logo, kaputtes Logo) und eine Spotlight-Folie mit Logo.
Abweichungen vom Papier mit Begründung in dessen Abschnitt 14 (sechs Zeilen «4»).

**Tests** (neu): `MetadataPage.test.tsx` (sieben Fälle: Standard, Sprache hinzufügen/verschieben/
speichern, Feldfehler, Bibliotheksabweichung mit `null` für «wie Server», Wechsel der Geltung,
«Jetzt anwenden», kein Administrator), zwei Fälle in `ProfileSettingsPage.test.tsx` (Feld nur mit
dritter Sprache), `web/e2e/admin-metadata.spec.ts` (Regel 8: Standard, dritte Sprache per Tastatur
hinzufügen, verschieben, speichern, entfernen; Land mit Pfeiltasten und «Verwerfen»; Bibliothek
weicht ab, Karte zeigt es, Link führt zurück; «Jetzt anwenden»; keine Fokusfalle), ein Fall in
`profiles.spec.ts` (dritte Serversprache, Pfeiltasten, Speichern, Karte, Rücksetzen), `NAV_PAGES` in
`admin-home.spec.ts` um «Metadaten».

DoD-Belege:

```
$ task ci:web                (Zweig 546af07 + Schritt 4)
web:gen:check, tokens grün; web lint: eslint, stylelint (nach Korrektur der Medienabfrage in
               HeroCarousel.module.css), tsc grün; prettier --check: All matched files use Prettier code style!
web test:      Test Files  1 failed | 85 passed (86)  (AdminHomePage: die neue Karte «Metadaten» fehlte
               in den zwei erwarteten Listen des Tests; nachgeführt)
$ cd web && pnpm exec vitest run          Test Files  86 passed (86)   Tests  688 passed (688)
$ pnpm -w run lint                        web lint: Done; All matched files use Prettier code style!
$ pnpm run storybook:build                Storybook build completed successfully
storybook:test: braucht Docker (nicht auf dem Entwicklungsrechner); die neuen Stories UI/TitleOrLogo und
               die Spotlight-Folie mit Logo bekommen ihre Baselines auf CT 190 oder in CI (Papier 14)
$ task build && task e2e -- e2e/admin-metadata.spec.ts e2e/profiles.spec.ts
               32 passed, 2 failed (Fall «dritte Serversprache»: Pfeil traf zuerst «Englisch»; Test nachgeführt)
$ task e2e -- e2e/profiles.spec.ts -g "third server language"   2 passed (chromium, firefox)
```

Der erste e2e-Lauf meldete «kein sichtbarer Fokus» an der Sprachauswahl, weil `task e2e` das zuvor
gebaute Bündel ausliefert (das alte native `<select>` mit einer nicht definierten Farbvariable im
Fokusring); nach `task build` mit dem `SelectField` ist der Ring da. `web:gen:check` lief im zweiten
Durchgang nicht mehr, weil der Arbeitsbaum schon die Vertragsänderung von Schritt 5 trug; deshalb die
Komponententests und der Lint einzeln (gleicher Stand des Web-Codes).

### Schritt 5 — Bildwahl je Titel (31. Oktober 2026)

**Was gebaut ist.** Paket `metadata`, `image_candidates.go`: `ImageCandidates` fragt live die
Bilddateien neben dem Medium (`item_local_images`, zuerst), TMDB ohne Sprachfilter
(`Client.AllImages`: `/movie|tv/{id}/images`, `/tv/{id}/season/{n}/images`) und die TVDB-Artworks
einer Serie (`tvdbProvider.Artworks`), sortiert je Quelle nach der Sprachkette der Art, dann
Bewertung, Stimmen und Breite; Vorschau beim Anbieter in `w300` (ein SVG-Logo als PNG-Zwilling),
lokal über den neuen Vorschau-Handler. Cache im Prozess 10 Minuten je Titel und Art (höchstens 256
Einträge), `refresh` fragt neu; eine Quelle, die nicht antwortet, steht in `unavailable`.
`SetItemImage` nimmt nur einen Kandidaten des Titels (abgelaufener Cache wird neu gefüllt, sonst
422 `source_unknown`), schreibt `item_images` mit `chosen = 1`, sperrt die Art in `locked_fields`,
setzt die Herkunft und reiht `image.fetch` mit der manuellen Priorität ein. `ClearItemImage` löscht
Wahl und Sperre und reiht einen manuellen Match ein (Papier 14). `ItemImages` liefert
`AdminItem.images` (Quelle, Sprache, Vorschau, gewählt, gesperrt; «Sperre ohne Wahl»).
`LocalImagePreview` liefert nur Dateien, die der Scanner für den Titel gelistet hat, über die
Wurzel (Regel 4), höchstens 20 MB. Neue Abfrage `SetItemLockedFields`. Vertrag 1.6.0 (additiv) um
vier Operationen mit `x-visibility: admin`: `listItemImageCandidates`,
`getItemImageCandidatePreview` (`http.Handler`, Regel 6, vom strict server ausgenommen),
`setItemImage`, `clearItemImage`; Schemata `ImageCandidate`, `ImageCandidateList`,
`ItemImageChoice`, `AdminItemImage`, `AdminItem.images`. Oberfläche: Abschnitt «Bilder» in der
Titelpflege (`ImagesPanel.tsx`: je Art Vorschau, Quelle, Sprache, «von Hand gewählt», «Sperre ohne
Wahl», «Andere wählen», «Sperre aufheben») mit dem Dialog «<Art> wählen» (Raster
`ImageCandidateGrid` aus `web/src/ui`, 40 Kacheln, «weitere zeigen», «Neu abfragen», Vorschauen ohne
Referrer). Texte de/en, Feldfehler `source_unknown`.

**Tests** (neu): `TestImageChoiceSurvivesApply` (Kandidaten in Kettenreihenfolge, Cache und
`refresh`, SVG-Vorschau als PNG, 422 `source_unknown` und `kind`, Wahl mit Sperre und Job p7,
`ItemImages`, **DoD: ein `apply` mit Texten und Bildern behält das gewählte, gesperrte Poster**,
Sperre aufheben gibt die automatische Wahl zurück), `TestLocalImagePreviewServesOnlyListedFiles`
(gelistete Datei ja; ungelistete, `..`, falsche Version, Anbieterpfad: 404); Vertragstest um die
vier Operationen; drei Komponententests in `AdminItemPage.test.tsx`; e2e-Fall in
`admin-item.spec.ts` (Regel 8: Raster mit Pfeiltasten, Enter wählt, Escape schliesst, Fokus zurück
auf «Andere wählen», keine Fokusfalle); Story `UI/ImageCandidateGrid`.

Storybook-Baselines: Docker ist auf dem Entwicklungsrechner jetzt verfügbar, `storybook:test` lief im
CI-Lauf. Neu bzw. geändert und von Hand geprüft: `ui-titleorlogo--{text,logo,broken-logo}`,
`ui-imagecandidategrid--{posters,landscape,empty}`, `ui-herocarousel--{poster-only,active-poster}`
(die Folie «Glut» trägt seit Schritt 4 ein Logo). Die Logo-Fixture der Stories war zuerst ein in
breiter Box zentriertes SVG und stand dadurch eingerückt; sie ist jetzt eng beschnitten wie ein
echtes Logo. Damit sind auch die Baselines der Stories aus Schritt 4 nachgeholt.

DoD-Belege:

```
$ git add -A && task ci                    (Zweig a161762 + Schritt 5, alles gestaged)
server lint:   0 issues.   itemsaccess, go vet, testgroups --check grün; gen:check grün
server test:   ok  … 33 Pakete, kein FAIL
web lint grün; web test:  Test Files  86 passed (86)   Tests  691 passed (691)
storybook:test: 192 passed, 8 failed (2 geänderte HeroCarousel-Bilder, 6 neue Stories ohne Baseline)
$ task web:storybook:update -- -g "herocarousel--poster-only|herocarousel--active-poster|imagecandidategrid|titleorlogo"
                                           8 passed (Bilder geprüft, Logo-Fixture gestrafft, erneut geschrieben)
$ task storybook:test                      200 passed (15.2s)
$ go test ./internal/metadata/ -run 'TestImageChoiceSurvivesApply|TestLocalImagePreviewServesOnlyListedFiles' -count=1   ok
$ go test ./internal/api/ -run 'TestContract' -count=1                                                                 ok
$ task build && task e2e -- e2e/admin-item.spec.ts --repeat-each=2        28 passed (chromium, firefox)
```

**DoD «ein Titel mit gewähltem und gesperrtem Poster überlebt einen `apply`»:**
`TestImageChoiceSurvivesApply` wählt das englische Poster (`setItemImage`), startet `applyMetadata`
mit `texts` und `images`, lässt den Elternlauf, den Match und den Fill laufen und findet danach
weiter `item_images` = `/en-poster.jpg`, `chosen = 1`, `poster` in `locked_fields`; erst
`clearItemImage` gibt die automatische Wahl (deutsches Poster) zurück.

### Schritt 6 — Fanart.tv (31. Oktober 2026)

**O-4 geprüft** (Papier 14): gegen den offiziellen Client `@fanart-tv/api` 1.2.0 (README in der
npm-Registry; `api.fanart.tv` steht hinter einer Browser-Prüfung). API `webservice.fanart.tv/v3.2`
mit Breite und Höhe je Bild; Projektschlüssel `api_key` und persönlicher Schlüssel `client_key` als
Query oder Header; kein Kontingent, 429 mit `Retry-After` bei Übernutzung; neue Bilder nach 7
(Projekt) bzw. 2 Tagen (persönlich); Vorschau über `/preview/` statt `/fanart/`.

**Was gebaut ist.** `metadata/fanart.go`: Anbieter mit eigenem Begrenzer (2 Anfragen/s), Schlüssel
**als Header** `api-key`/`client-key` (nie in der Adresse), Filme über die TMDB-, Serien über die
TVDB-Id; Felder `hdmovielogo`/`movielogo`, `movieposter`, `moviebackground`/`movie4kbackground`
bzw. `hdtvlogo`/`clearlogo`, `tvposter`, `showbackground`/`show4kbackground`; Sprache `00` = ohne
Text, `likes` als Bewertung; nur Adressen des Asset-Hosts werden Kandidat. Gefragt wird nur mit
Schalter (`metadata.fanart_enabled`) **und** Projektschlüssel; ein Fehler von Fanart.tv lässt Match
und Fill weiterlaufen (Warnung im Log). Eingebunden im Match (Erkenner, `TitleRecord.Fanart`), im
Fill (letzter Datensatz) und in der Bildwahl je Titel (letzte Quelle, CDN-Vorschau); die Wahl in
sechs Stufen nimmt Fanart.tv wie geplant zuletzt. Schlüssel: `AdminSettingsKeys.fanart` und
`fanartClient` (Vertrag 1.6.0, additiv), `fanart_api_key`/`fanart_client_key` verschlüsselt in
`settings`, `SLOUCHCAT_FANART_API_KEY`/`SLOUCHCAT_FANART_CLIENT_KEY` (Umgebung gewinnt, beide aus
derselben Quelle), zwei Felder auf «Integrationen», `deploy/.env.example`, `compose.yaml`,
`deploy/README.md`. Redaction: `clientkey` in den Attributnamen, `client_key` in der Query-Regel.

**Tests** (neu): `TestFanartNeverAskedWithoutKeyOrSwitch` (Schalter ohne Schlüssel, Schlüssel ohne
Schalter: Match, Fill und Bildwahl fragen nie), `TestFanartLogoInCache` (DoD: TMDB ohne Logo, das
deutsche Fanart-Logo gewinnt, `image.fetch` legt `logo/w400|w800` als PNG und WebP ab; das deutsche
TMDB-Poster schlägt das textlose Fanart-Poster; Schlüssel nur als Header, nie in Adresse oder Log;
Kandidat mit `/preview/`; fremder Host nie Kandidat); `TestIsSensitiveKey` um die Fanart-Namen;
Integrationen-Komponententests mit den zwei Schlüsseln.

Nachzug aus Schritt 4, den erst der volle e2e-Lauf zeigte: `admin-home.spec.ts` zählt 18 Karten (die
Karte «Metadaten» kam dazu), `admin-libraries.spec.ts` gibt dem Tab bis zum Namensfeld 80 statt 40
Schritte (jede Videobibliothek trägt jetzt den Link «Metadaten der Bibliothek», Firefox hält dort).

DoD-Belege:

```
$ git add -A && task ci                    (Zweig 49c74a4 + Schritt 6, alles gestaged)
server lint:   0 issues.   itemsaccess, go vet, testgroups --check grün; gen:check grün
server test:   ok  … 33 Pakete, kein FAIL
web lint:      prettier --check: web/src/features/admin/IntegrationsPage.tsx (Zeilenumbruch der KEYS-Liste;
               korrigiert)
$ pnpm -w run lint                         web lint: Done; All matched files use Prettier code style!
$ cd web && pnpm exec vitest run           Test Files  86 passed (86)   Tests  691 passed (691)
$ task storybook:test                      200 passed (15.1s)
$ task build && task ci:e2e                489 passed, 5 failed (26.2m): admin-home Tab-Fall (chromium, firefox:
               17 statt 18 Karten), admin-libraries zwei Fälle (firefox: Tab-Budget 40), admin-streams 5-s-Fall (firefox)
$ task e2e -- e2e/admin-home.spec.ts e2e/admin-libraries.spec.ts e2e/admin-streams.spec.ts
                                           29 passed, 1 failed: [firefox] admin-streams.spec.ts:39 «its player stops within 5 s»
$ go test ./internal/metadata/ -run 'TestFanart' -count=1                  ok
$ go test ./internal/logging/ -count=1                                    ok
```

Der eine rote Fall ist das bekannte 5-Sekunden-Zeitbudget von `admin-streams.spec.ts` in Firefox (Schritt 1,
Konzepte 08 und 09); er berührt keine Zeile dieses Konzepts.

### Schritt 7 — Abnahme, Messung, Doku (31. Oktober 2026)

**CT 190** läuft seit 16:01 Uhr auf `ghcr.io/slouchcat/slouchcat:metadaten-19251ac` (`v1.5.0-14-g19251ac`,
Kopf nach Schritt 6), gebaut auf dem CT aus `git archive 19251ac` (Skripte im ignorierten Ordner `.omc/ct190/`,
Umstellung über das Terminal-Panel), Sicherung `.env.bak-vor-metadaten`, davor `1.5.0`. Die Migrationen
00028 bis 00030 liefen in 0.9 / 0.7 / 0.2 s nach der Datenbanksicherung `pre-migration-v1.5.0-14-g19251ac-…`;
Start 3.9 s, gesund nach 7 s. Messwerte und Startzustand in `docs/perf/metadaten.md` Abschnitt 3
(2'093 Filme, 2 Serien; 4'480 Bildquellen aus den TMDB-Spalten; 208 Bilddateien in 91 Titelordnern
kurz nach dem Start; Cache 9.7 GB).

**`apply` auf CT 190** (Marco startete ihn um 16:25 Uhr, `docs/perf/metadaten.md` 3.1): 2'095 Titel,
Zuordnungen in 16.3 min, letztes Bild nach 20.1 min, 0 fehlgeschlagene Jobs; Cache 9.7 → 12 GB; 2'046
Titel haben jetzt ein Logo, 1'337 ein deutsches Poster (vorher 60). Live belegt: TMDB liefert zu jedem
der 23 gewählten SVG-Logos die PNG-Fassung (O-3). Offen bleibt nur der Live-Beleg der Sprachcodes ohne
Region (Schritt 1): Marcos Liste hat keine dritte Sprache.

**Nachtrag Bildschärfe im Spotlight** (Marcos Rückmeldung nach dem `apply`, 31. Oktober 2026): das
Spotlight lud höchstens `w1280`, obwohl `w1920` im Cache lag; auf CT 190 sind 1'107 Hintergrund-Originale
3840 px breit oder mehr, weitere 156 mindestens 2560 px. Jetzt bieten Spotlight, Detailseite, Vorab-Bild
und `Link`-Header `w1920` und die neue Stufe `w3840` an (nur aus Originalen ab 2560 px, nie hochskaliert,
mit echter Breite im `srcset`; `ItemImages.backdropUhd`, `getItemImage` `w3840`). Bestehende Titel
bekommen sie mit dem nächsten Scan. Auf CT 190 (`metadaten-e86f520`, 17:10 Uhr) hatten nach dem Startscan 956 Titel `w3840`,
nach rund 6 min, Cache 12 → 14 GB (`docs/perf/metadaten.md` 3.2). Tests: `TestSizesFor`, `TestBackdropUhdFromWideOriginal` (4000 px →
3840, 2600 px bleibt, 2000 px ohne; der Scan-Check reiht fehlende Titel ein), `TestHeroPrepaint`,
`TestStartPagePreloadHeaders`, ein Fall in `HomePage.test.tsx`; Papier 14 «Nachtrag».

```
$ git add -A && task ci                    (Zweig a5abade + Nachtrag)
server: 0 issues, gen:check grün, 33 Pakete ok; web lint grün; web test: 86 Dateien, 692 Tests passed
storybook:test: 200 passed (16.7s); task ci:e2e: 493 passed, 1 failed (25.5m):
               [firefox] admin-streams.spec.ts:39 «its player stops within 5 s» (bekannt, ohne Bezug)
```

**Versionsstellen** auf 1.6.0: `deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`,
`docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`. Den Tag `v1.6.0` setzt Marco nach dem Merge
(HANDOVER, Beschriftung = Release-Notes).

**Release-Notes-Entwurf 1.6.0** (C-5, nicht brechend; erste Zeile nach 5.4):

- Metadaten-Einstellungen: Sprachen als Liste, Bildsprache und Logo, lokale Bilddateien,
  Freigabeland, Bildwahl je Titel; Vertrag 1.6.0 fügt hinzu, nichts entfällt.
- Verwaltung, neue Seite «Metadaten» (Bibliothek → Metadaten): die Sprachen, in denen die
  Metadatenquellen Titel, Beschreibungen und Genres liefern, als geordnete Liste (Deutsch Pflicht,
  jede weitere Sprache wird für jeden Titel geholt; die Reihenfolge ist der Rückfall); je Bildart
  (Poster, Hintergrund, Logo) eine Sprachkette mit «Ohne Text»; Schalter für Logo, Staffelposter
  und Folgenbild; Mindestbreiten und «Nach Bewertung wählen»; TMDB-Erwachseneninhalte bei der
  Suche; lokale Bilddateien als Quelle; Fanart.tv; das Land, dessen Altersfreigabe zuerst gelesen
  wird (DE, AT, CH, GB, US). Jede Videobibliothek kann bei Sprachen und Bildern abweichen. Neue
  Einstellungen gelten für neue Titel sofort; «Jetzt anwenden» bringt bestehende Titel nach (Lauf
  unter Hintergrundjobs).
- Profile: «Sprache der Beschreibungen», sobald der Server eine dritte Sprache führt; die
  Oberfläche bleibt Deutsch oder Englisch.
- Bilder: Spotlight und Detailseite laden Hintergründe bis 1920 px und, wo das Original mindestens
  2560 px breit ist, in einer neuen Stufe bis 3840 px für 4K- und Retina-Bildschirme (nie hochskaliert);
  Logos (PNG und WebP, nie JPEG) auf der Detailseite und im Spotlight statt des Text-Titels; Bilddateien neben dem Film (`poster.jpg`/`folder.jpg`, `fanart.jpg`/`backdrop.jpg`,
  `logo.png`/`clearlogo.png`, `seasonNN-poster.jpg`, `<Datei>-thumb.jpg`) gewinnen, wenn sie breit
  genug sind; Fanart.tv als letzte Quelle mit Schlüssel unter «Integrationen» oder
  `SLOUCHCAT_FANART_API_KEY`/`SLOUCHCAT_FANART_CLIENT_KEY`.
- Titelpflege: Abschnitt «Bilder» mit den Kandidaten aller Quellen je Art; eine eigene Wahl sperrt
  die Art und überlebt «Anwenden» und «Aktualisieren», «Sperre aufheben» gibt die automatische Wahl
  zurück.
- Altersfreigabe: eine gespeicherte Stufe wird durch einen Länderwechsel nie gesenkt; ein neuer
  Titel bekommt die Stufe des zuerst gelesenen Landes.
- Vertrag 1.6.0, additiv: `getMetadataSettings`, `updateMetadataSettings`, `getLibraryMetadata`,
  `updateLibraryMetadata`, `applyMetadata`, `listItemImageCandidates`,
  `getItemImageCandidatePreview`, `setItemImage`, `clearItemImage` (alle `admin`);
  `Profile.metadataLanguage`, `SessionInfo.availableMetadataLanguages`, `ImageKind` `logo`,
  `ItemImages.logo`, `ItemImages.backdropUhd` mit der Grösse `w3840` in `getItemImage`, `AdminItem.images`,
  `AdminSettingsKeys.fanart`/`fanartClient`.
- Datenbank: Migrationen 00028 (Rang der Textsprachen, Metadatensprache des Profils), 00029
  (`item_images`, `item_local_images`, Bildart `logo`, Format `png`), 00030
  (`library_metadata`); vor dem Lauf sichert der Server die Datenbank wie immer.
- Hinweis: Bestehende Titel behalten ihre Bilder und Texte, bis «Jetzt anwenden» läuft. Der erste
  Scan nach dem Update liest die Bilddateien neben den Medien (nur den Kopf jeder Datei).

## Konzept 09 abgeschlossen, Release 1.5.0, CT 190 (31. Oktober 2026)

**Veröffentlicht am 31. Oktober 2026:** PR #55 (`claude/vigorous-raman-651439`, 11 Commits bis
`19ee05c`) von Marco gemergt (Merge `9e1e44a`), Tag `v1.5.0` auf `9e1e44a` (Beschriftung =
Release-Notes, nachzulesen mit `git cat-file tag v1.5.0`), Release-Lauf 41184322886 grün: Image
`ghcr.io/slouchcat/slouchcat:1.5.0` (amd64, arm64, anonym ziehbar), `manifest.json` mit
`version 1.5.0` und `FFMPEG-NOTICE.md` am Release. Vertrag 1.5.0 ist damit getaggt (Regel
Vertrag = Tag).

**CT 190** lief zuerst, von 09:18 bis 09:27, als Zwischenschritt auf dem selbst auf dem CT gebauten
Image `hintergrundjobs-19ee05c` (`v1.4.0-31-g19ee05c`, der Zweigstand vor dem Merge). Dabei lief
Migration 00027 in 2.1 s; Sicherung vorher als
`pre-migration-v1.4.0-31-g19ee05c-20261031T081751.721Z.db`; `job_schedules` hat sechs Zeilen.
Bauweg auf dem CT (ohne lokales Docker) in HANDOVER 5. Dafür musste auf dem CT
`docker-buildx-plugin` nachinstalliert werden: der alte Builder kennt `$BUILDPLATFORM` nicht und
brach mit `failed to parse platform : ""` ab.

Seit 09:27 läuft CT 190 auf dem Release-Image `ghcr.io/slouchcat/slouchcat:1.5.0`
(`docker compose pull && docker compose up -d --wait`; Sicherung der Einstellungen
`/opt/slouchcat/deploy/.env.bak-vor-1.5.0`; `healthz` meldet `version 1.5.0`). Keine Migration
mehr, 00027 lief schon mit dem Zwischenstand. Beim Start reihte der Scheduler Scan, Sweep und
Podcast-Abruf sofort und die Update-Prüfung nach 60 s ein: das ist die Startregel (`StartDelay`),
kein Befund.

**Noch offen** (Einzelheiten im Abschnitt «Schritt 5» unten): Abnahme am Handy, ein Tag
Beobachtung der Zeitpläne auf CT 190, Messung `listJobTypes` auf CT 190 gegen die Latte 50 ms p95.

## Hintergrundjobs (Konzept 09): Schritt 5, Teil der Session (30. Oktober 2026)

Gleicher Zweig und PR (`claude/vigorous-raman-651439`, PR #55). Konzept Abschnitt 10, Schritt 5:
Messung, Release-Notes, Versionsstellen; Befunde in **13.8**. Image auf CT 190, Merge und Tag sind
erledigt (siehe oben); Abnahme am Handy, Beobachtung und Messung auf CT 190 stehen aus.

**Messung** `docs/perf/hintergrundjobs.md` (Entwicklungsrechner, eigener Server auf 8099, NAS per
NFS, schwere Folgejobs pausiert; `docs/perf/seed-jobs.py` für 50'000 erledigte Läufe):

```
$ bash docs/perf/measure-home.sh /api/v1/admin/job-types     (55'423 Zeilen, vor dem ersten prune)
/api/v1/admin/job-types: n=60 p50=14.9 ms p95=23.6 ms max=33.8 ms not-200=0
$ POST /admin/job-types/jobs.prune/run                        32'760 Zeilen in 525 ms, 22'663 bleiben
$ bash docs/perf/measure-home.sh /api/v1/admin/job-types     (nach dem prune)
/api/v1/admin/job-types: n=60 p50=9.0 ms p95=23.6 ms max=26.2 ms not-200=0
```

Latte < 50 ms p95 gilt für CT 190; mit Faktor 2 bis 3 (M3 1c) sind dort 47 bis 71 ms zu
erwarten, Messung auf CT 190 offen. NAS-Scan «Filme» (1'791 Dateien): 186 s; Schätzung
«gemessen» 2'036 s bei wirklich 34 s, Median nach sechs leeren Rescans 0 s. **Vier Befunde mit
Hebeln** (B-1 Reporter lässt Meldungen bis zum Heartbeat liegen, B-2 Hash-Phase ohne Fortschritt,
B-3 Rate ab `started_at` statt ab der ersten Meldung, B-4 leere Rescans zählen für den Median) in
`docs/perf/hintergrundjobs.md` 2. **Auf Marcos Wort am 31. Oktober behoben** (`jobs/progress.go`
Timer und Fortschrittsreihe, `Registry.ProgressSince`, `admin/jobtypes.go` Rate ab der Reihe mit
`measuredMinSeries` 10 s, `library/scanner.go` Fortschritt in `planRoot` und `Skip` bei leerem
Schreibplan; Testhilfe `jobs.Recorder`). Nachmessung in 2a: Scan «KinderSerien» (3'749 Folgen,
126 s) mit Schätzfehler unter Faktor 2 statt 60; leere Rescans `skipped`.

```
$ go test ./internal/jobs ./internal/admin ./internal/library     ok (TestProgressTimerAndSeries,
                                                                  TestJobRunMeasuredEstimate, TestScanReportsHashPhaseAndSkipsUnchangedRescan)
$ task ci:server                                                  grün (lint, gen-check, go test -race, 31.10. 00:30)
```

**Versionsstellen auf 1.5.0:** `deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`,
`docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`. Tag `v1.5.0` setzt Marco auf den Merge-Commit
(HANDOVER, Beschriftung = Release-Notes).

**Release-Notes-Entwurf 1.5.0** (C-5, nicht brechend; erste Zeile nach 5.4):

- Neue Verwaltungsseite Hintergrundjobs; Vertrag 1.5.0 fügt `/admin/job-types` hinzu, nichts
  entfällt.
- Verwaltung: Seite «Hintergrundjobs» (System → Hintergrundjobs, Kachel auf dem Dashboard) mit
  den Zahlen Laufend, Wartend, Geplant, Pausiert, Fehlgeschlagen, den Arbeitern und dem Stau je
  Pool, «Läuft gerade» mit Fortschritt und Restzeit («noch ca.», «wird berechnet», «länger als
  üblich») und einer Karte je Jobart: Jetzt ausführen, Pausieren und Fortsetzen (hält laufende
  Läufe sofort an, überlebt einen Neustart), Wartende abbrechen, Alle Läufe abbrechen, Zeitplan
  (Takt 5 Minuten bis 7 Tage, Zeitfenster in der Serverzeit), Läufe (Verlauf nach Zustand, Erneut,
  Abbrechen).
- Zeitpläne: Bibliotheksscan, Aufräumen fehlender Titel, Podcast-Abruf (`podcast.poll`),
  Spotlight-Liste (`trakt.refresh`), Update-Prüfung (`update.check`) und Verlauf aufräumen
  (`jobs.prune`) laufen über einen Scheduler statt über fünf eigene Schleifen; Takt und Fenster
  sind in der Verwaltung einstellbar. Der Spotlight-Takt (ganze Stunden, 6 bis 48) und der
  Schalter der Update-Prüfung bleiben mit ihren Einstellungen verbunden; die Update-Prüfung läuft
  60 Sekunden nach jedem Start.
- Verlauf: erledigte und abgebrochene Läufe älter als 30 Tage werden täglich gelöscht, die
  neuesten 50 je Jobart bleiben; fehlgeschlagene Läufe bleiben, bis die Verwaltung sie erneut
  startet oder abbricht.
- Vertrag 1.5.0, additiv: `listJobTypes`, `runJobType`, `pauseJobType`, `resumeJobType`,
  `updateJobSchedule`, `cancelJobRuns`, `listJobRuns` (alle `admin`), `JobCounts.paused`,
  Schemata `JobRun`, `JobProgress`, `JobWindow`, `JobSchedule`, `JobScheduleUpdate` (mit
  `clearWindow`), `JobTypeInfo`, `JobPool`, `JobOverview`, `JobRunPage`, `JobCancelResult`,
  `JobTypeName`; Fehlercodes `job_type_not_runnable`, `job_type_paused`,
  `job_type_not_scheduled`; `DownloadState.error` kennt `cancelled_by_admin`.
- Migration 00027: `jobs` mit Start, Ende, Fortschritt und `skipped`, Index `jobs_history`,
  Tabelle `job_types`, `job_schedules` neu gebaut und aus den bisherigen Einstellungen gefüllt;
  der Server sichert die Datenbank vorher nach `/config/backups/`.

**Erledigt:** Image des Zweigs auf CT 190 gebaut und umgestellt (`hintergrundjobs-19ee05c`,
31. Oktober 09:18, ab 09:27 das Release-Image 1.5.0), Merge von PR #55 (`9e1e44a`), Tag `v1.5.0`, Release-Lauf grün.

**Offen (Marco):**

- Abnahme am Handy nach Schritt 5.
- Ein Tag Beobachtung der sechs Zeitpläne auf CT 190 (laufen sie im Takt und im Fenster, bleibt
  der Verlauf nach `jobs.prune` bei 30 Tagen und 50 je Jobart).
- Messung `listJobTypes` (`/api/v1/admin/job-types`) auf CT 190 gegen die Latte 50 ms p95
  (Abschnitt 3 der Messung, `docs/perf/hintergrundjobs.md`).

## Hintergrundjobs (Konzept 09): Schritt 4 (30. Oktober 2026)

Gleicher Zweig und PR (`claude/vigorous-raman-651439`, PR #55). Konzept Abschnitt 10, Schritt 4:
die Seite. Kein Vertragsbruch (nur die Beschreibung von `DownloadState.error` nennt
`cancelled_by_admin`).

**Gebaut.** `web/src/features/admin/JobsPage.tsx`: Kopf mit Titel und fünf Zahlen (Laufend,
Wartend, Geplant, Pausiert, Fehlgeschlagen), die Pools mit Arbeitern und Stau, ein Hinweis in
Warnfarbe mit «Fortsetzen» je pausierter Jobart, «Läuft gerade» (Name, Gegenstand, Notiz, Dauer
sekündlich hochgezählt, Balken bei bekanntem Umfang, Restzeit «noch ca.» / «wird berechnet» /
«länger als üblich», Knöpfe «Lauf pausieren» und «Abbrechen» mit Bestätigung), je Jobart eine Karte
in vier Gruppen (Name und Code, Zustandschip, Wartend mit Schätzung und «üblich», Letzter Lauf,
Nächster Lauf mit Takt und Fenster, Ausgelöst durch; Knöpfe Jetzt ausführen, Pausieren/Fortsetzen,
Wartende abbrechen (n), Alle Läufe abbrechen, Zeitplan …, Läufe …), Dialog «Läufe von X» mit sechs
Reitern und Tabelle (Erneut, Abbrechen), `JobScheduleDialog.tsx` (Ein/Aus, Takt aus den Grenzen
des Servers, Zeitfenster mit zwei Zeitfeldern, Hinweise für Spotlight und Update, 422 am Feld).
Abfrage alle 5 s, pausiert bei offenem Dialog. Route `/admin/jobs`, Navigation in «System» vor
«Integrationen» (Icon `refresh`), Dashboard-Kachel mit «Alle Jobs» und «Pausiert». Texte in
`de.json`/`en.json` (`admin.jobs.*`, achtzehn Jobarten mit Name und Auslöser, drei Problemcodes).
Abweichungen in **13.7**.

**Tests.** `JobsPage.test.tsx` (Zahlen, Pools, laufende Läufe mit Balken und Restzeit, Karten;
Pausieren in der Zeile ruft die Mutation einmal mit der Jobart und beide Zeilen zeigen «wird
angehalten»; Jetzt ausführen mit Meldung und 409; Wartende abbrechen mit Bestätigung, Escape und
Fokus zurück; Nur-Administratoren-Hinweis), `AdminHomePage.test.tsx` (Karte und Navigation),
`locales.test.ts`; `web/e2e/admin-jobs.spec.ts` (Navigation, Jetzt ausführen bis «Erledigt»,
Pausieren/Fortsetzen mit 409, Dialog Läufe mit Pfeiltasten und Escape, Zeitplan auf 2 h, Zurück,
sichtbarer Fokus, keine Fokusfalle; `afterEach` setzt pausierte Jobarten fort und stellt den
Sweep-Takt wieder her), `NAV_PAGES` mit «Hintergrundjobs».

**DoD-Belege.**

```
$ pnpm exec vitest run src/features/admin/JobsPage.test.tsx src/features/admin/AdminHomePage.test.tsx src/locales
Tests  22 passed (22)
$ task web:lint                                 grün (eslint, stylelint, tsc, prettier)
$ task ci:server · web:gen:check · web:test · build   grün für ced5636
$ task ci:e2e (ced5636)                        477 passed, 3 failed: Kartenzahl 16 → 17 in admin-home.spec.ts
                                                und zwei Firefox-Fallen in admin-jobs.spec.ts (Fokus-Startpunkt
                                                nach ersetztem Knopf, Fokusrückgabe nach dem Speichern); behoben
                                                im Folge-Commit, beide Specs danach in Chromium und Firefox grün
$ task ci:e2e (nach dem Fix, 9ee3b72)           480 passed (25.2m); GitHub-CI für 9ee3b72 grün (Lauf 41088318618,
                                                inkl. Job «web» mit storybook:test, der hier nicht laufen kann)
```

Dev-Stack: `localhost:8096` läuft seit 16:58 auf dem Image `hintergrundjobs` mit dieser Seite
(`v1.4.0-26-gced5636`), sechs Zeitpläne (`jobs.prune` übersprungen beim ersten Lauf), 18 Jobarten.

```
```

**Offen (Schritt 5):** Image bauen, CT 190 umstellen, Abnahme am Handy, Messung
`docs/perf/hintergrundjobs.md` (`listJobTypes` vor und nach dem ersten `prune`, Schätzung gegen
Wirklichkeit), ein Tag Beobachtung der Zeitpläne, Release-Notes-Zeile (5.4), Storybook unverändert.

## Hintergrundjobs (Konzept 09): Schritt 3 (30. Oktober 2026)

Gleicher Zweig und PR (`claude/vigorous-raman-651439`, PR #55). Konzept Abschnitt 10, Schritt 3:
**Vertrag 1.5.0, additiv**, Server-Handler, keine Seite (Schritt 4).

**Vertrag.** `api/openapi.yaml` 1.5.0: `listJobTypes` (`GET /admin/job-types`), `listJobRuns`
(`GET /admin/jobs?type=&state=&limit=`, `state` mit `planned`), `runJobType`, `pauseJobType`,
`resumeJobType`, `updateJobSchedule` (PATCH, `JobScheduleUpdate` mit `everySeconds`, `window`,
`clearWindow`, `enabled`), `cancelJobRuns` (`?scope=queued|all`), alle `x-visibility: admin`, kein
`ItemRef`; Schemata `JobRun`, `JobProgress`, `JobWindow`, `JobSchedule`, `JobTypeInfo`, `JobPool`,
`JobOverview`, `JobRunPage`, `JobCancelResult`, `JobTypeName`; `JobCounts.paused` optional;
Problemcodes `job_type_not_runnable`, `job_type_paused`, `job_type_not_scheduled`. `task gen` für
Go (`internal/api/gen`) und TypeScript (`packages/api-client`); die Web-App kompiliert unverändert
(`tsc --noEmit`).

**Server.** `admin/jobtypes.go`: `WithJobControl(registry, scheduler, Arbeiter je Pool)`;
`ListJobTypes` baut je Jobart Gruppe, Auslöser, Pool, Pause (`stopping` = pausiert und noch
laufend), `runnable`, Zeitplan mit `limits` und `timeZone`, Zähler (wartend, geplant, laufend,
fehlgeschlagen), bis zehn laufende Läufe mit Fortschritt und Restzeit (gemessen ab 5 % und 30 s,
sonst Median, «länger als üblich» ab 2 × Median), letzter Lauf, Median (ab 5 Läufen), Wartezeit
kumuliert nach Priorität über den Pool, Stau je Pool, unbekannte `job_types`-Zeilen mit
`known = false`; Gegenstand je Lauf aus dem Payload (Bibliothek, Titel mit Staffel-/Folgenmarke,
Kanal, Download), redigiert. `RunJobType` mit Priorität 7 (Trakt über `RefreshSpotlight`, Update
mit Schalterprüfung, `podcast.poll` über neues `metadata.QueueAllPodcasts` = alle Abos), der
Zeitplan rückt nicht (F-5). `UpdateJobSchedule` prüft Grenzen (Trakt 6 bis 48 ganze Stunden) und
schreibt «ein Wert, zwei Türen»: `spotlight_config.interval_hours` (`SetSpotlightInterval`) und
`update_check_enabled`. `CancelJob` des Dashboards läuft neu über den Abbruch-Haken.
Abweichungen in **13.6** (u. a. `clearWindow` statt `null`, `JobRun` als eigenes Schema).

**Tests.** `admin/jobtypes_test.go` (Übersicht mit Median, Wartezeit, Stau, laufender Lauf,
unbekannte Zeile, Dashboard `paused`; gemessene Schätzung; `runJobType` mit 409/404/422 und
unverändertem `next_run_at`; Pause/Fortsetzen; Zeitplan mit Grenzen, Fenster, Trakt- und
Update-Durchschreiben; Läufe listen und abbrechen). Vertragstest mit Registry und Scheduler in der
Fixture (`TestContractCoversEveryOperation`, Schema-Test `x-visibility`).

**DoD-Belege.**

```
$ go test ./internal/admin/ ./internal/api/ ./internal/metadata/ ./internal/jobs/
ok  …/admin 0.852s (Jobtypen) · ok …/api 17.933s (Vertrag, Schema) · ok …/metadata 26.090s · ok …/jobs 5.690s
$ go tool golangci-lint run ./...               0 issues.
$ pnpm -C web exec tsc --noEmit                 keine Fehler (Web-App kompiliert gegen den Client 1.5.0)
$ task ci:server                               grün (gen, gen:check, lint, test)
$ task web:gen web:gen:check web:lint web:test   grün (api-client 1.5.0 ohne Drift)
$ task build && task ci:e2e                     478 passed (24.8m)
```

**Offen (Schritt 4 und 5):** Seite `/admin/jobs` mit Dialogen, Navigation, Dashboard-Link und
-Kachel, Sprachdateien, `admin-jobs.spec.ts`, Fixtures; `DownloadState.error` um
`cancelled_by_admin` in der Beschreibung ergänzen; CT 190, Messung, Release-Notes.

## Hintergrundjobs (Konzept 09): Schritt 2 (30. Oktober 2026)

Gleicher Zweig und PR wie Schritt 0 und 1 (`claude/vigorous-raman-651439`, PR #55), auf Marcos
Wort («mach weiter») nach dem Umstellen von `localhost:8096` auf das Branch-Image. Konzept
Abschnitt 10, Schritt 2; Vertrag bleibt **1.4.0**, keine Oberfläche.

**Gebaut.** `jobs.Progress(ctx, done, total, note)` und `jobs.Skip(ctx)` über einen Reporter, den
der Arbeiter in den Kontext legt (schreibt höchstens alle 2 s, mit jedem Heartbeat und einmal nach
der Rückkehr des Handlers, unter eigener Lease, Notiz durch `logging.RedactString` und auf
200 Zeichen gekürzt). Vier Handler melden: `scan.library` in der Durchsuchphase (gezählte Ordner,
`total = 0`, Notiz «Bibliothek · Wurzel/Ordner») und in der Schreibphase (`seen`/`total`),
`segments.detect` je Folge, `download.prepare` je Segment, `probe.keyframes` die Datei relativ zur
Wurzel; `Skip` rufen `download.prepare` beim Warten, `scan.library` ohne Ordner, `update.check` bei
ausgeschalteter Prüfung und `jobs.prune` ohne Arbeit. `ClaimJob` setzt `started_at` und löscht den
Fortschritt des vorigen Versuchs; `CompleteJob`, `FailJob` (nur im Endzustand), `CancelJob` und
`FailExhaustedLeases` setzen `finished_at`; `RetryFailedJob` setzt alles zurück. **Pause** (F-1,
F-6): `ClaimJob` nimmt keine Läufe pausierter Jobarten; `Registry.Pause` setzt `job_types.paused_at`
und bricht laufende Läufe über die Laufliste mit `jobs.ErrPaused` ab, der Arbeiter prüft die Ursache
**vor** dem `switch` und gibt den Lauf ohne verbrauchten Versuch zurück, auch wenn der Handler `nil`
zurückgibt; der Heartbeat ist der Rückfall. **Abbruch** mit Haken: `Registry.CancelJob` und
`CancelRuns(type, running)` rufen `Type.Cancel` (`library.cancelScanJob` → `CancelScan`, Bibliothek
endet `aborted/cancelled`; `offline.cancelPrepareJob` → `CancelPreparation`, Download `failed` mit
`cancelled_by_admin`, `Reconcile` lässt ihn liegen, der unterbrochene Handler setzt nur noch
`queued`, wenn der Download noch `preparing`/`paused` ist), dann `Cancel` in der Queue und sofortiger
Abbruch des Kontexts mit `jobs.ErrCancelled`. **Verlauf**: `jobs.prune` (von `NewRegistry` selbst
registriert, täglich, Priorität 2) löscht `done`/`cancelled` älter als 30 Tage, behält je Jobart die
neuesten 50, lässt `failed` liegen, Batches à 500; `Queue.MedianDuration` über die neuesten 50
nicht übersprungenen Läufe (bekannt ab 5). Eingefrorener Stand `testdata/db/hintergrundjobs.sql` mit
Test. Abweichungen vom Papier in **13.5** (u. a. Pause/Abbruch auf der Registry statt der Queue,
sofortiger Abbruch statt Heartbeat, Download-Handler schützt den Fachzustand des Hakens).

**Tests.** `control_test.go`: pausiert wird nicht beansprucht; laufender Lauf hält fünfmal an und ist
wieder `queued` mit `attempts = 0`, kein `JobFailed`, Handler gibt `nil` zurück; Pause per Heartbeat;
Abbruch durch Haken (wartend, laufend, Reihenfolge der Haken, fremde Jobart unberührt); Fortschritt
gedrosselt, redigiert, gekürzt, Flush am Ende, Retry setzt zurück; Median (Ausreisser, übersprungene);
Prune behält 50 und `failed`. `library/cancel_hook_test.go`: Bibliothek endet `aborted/cancelled`.
`offline/cancel_hook_test.go`: abgebrochener Download wird von `Reconcile` nicht wieder eingereiht,
fertiger bleibt unberührt. `store/frozen_hintergrundjobs_test.go`.

**DoD-Belege.**

```
$ go test ./internal/jobs/                      ok  4.950s
$ go test ./internal/library/ ./internal/offline/ ./internal/admin/ ./internal/metadata/ ./internal/api/ ./internal/notify/ ./cmd/...
ok  …/library 40.259s  ok  …/offline 15.522s  ok  …/admin 21.792s  ok  …/metadata 28.322s
ok  …/api 38.419s      ok  …/notify 7.351s    ok  …/cmd/slouchcat 4.071s
$ go test ./internal/store/ -run 'TestFrozenHintergrundjobs|TestFrozenStatesMigrate/hintergrundjobs'   ok  22.154s
$ go tool golangci-lint run ./...               0 issues.
$ task ci:server (nach dem Commit)           grün (gen, gen:check, lint, test)
$ task build && task ci:e2e                     478 passed (25.1m); A-9 log scan: 76016 lines, 17 secrets of the run, 0 findings
```

Eingefrorener Stand erzeugt aus `startseite.sql` plus 80 s Serverlauf (Port 18099, zwei Arbeiter):
18 `job_types`, 6 `job_schedules` (`update.check` aus), 196 erledigte Läufe mit Start und Ende,
`jobs.prune` als `skipped = 1`, Scan-Notizen «Filme · Movies/…», ein laufender `segments.detect`
mit `3/10` per SQL; dann `slouchcat dump` (`testdata/db/README.md`).

**Offen (Schritt 3 bis 5):** Vertrag 1.5.0 mit den sieben Operationen, `JobCounts.paused`,
`stopping`, die Schätzungen (Restzeit, Wartezeit, Stau), `admin.Schedules`-Rückschreiben,
`podcast.poll` von Hand = alle Abos; Seite (Schritt 4); CT 190 und Messung (Schritt 5).

## Hintergrundjobs (Konzept 09): Schritt 0 und 1 (30. Oktober 2026)

Auf dem Zweig `claude/vigorous-raman-651439` (Worktree, ab `main 05df9c5`, der Freigabe des Papiers).
Konzept `docs/planning/09-hintergrundjobs.md`, Abschnitt 10; Vertrag bleibt **1.4.0** (1.5.0 kommt
mit Schritt 3), keine Oberfläche.

**Schritt 0 (`065889e`, nur Doku).** Entscheid 15 (F-1 bis F-10, O-1, O-2) in
`04-entscheidungen.md` in beiden Tabellen; ADR 0017 «Scheduler, Fortschritt, Pause und
Abbruch-Haken in der Job-Queue» als Teilnachfolger von ADR 0002, dort der Hinweis; das Papier auf
`05df9c5` neu verankert (Kopf: Vertrag 1.4.0, Migration 00026, ADR 0016; alle Zeilenangaben
geprüft). Wo Papier und Code sich widersprachen, gilt der Code, festgehalten in **13.3**:
`update.check` läuft mit Priorität 8 (PR #52), `metadata.vote_backfill` ist eine Ereignis-Jobart
(08 stösst ihn nach jedem Scan und beim Start selbst an), der Trakt-Zeitplan hängt nicht an
`spotlight_config.enabled` (der Poller hat es nie gelesen; `enabled = 0` blendet nur das Band aus).
`git diff --stat docs/spec/` leer.

**Schritt 1 (`8e95e3e`).** Migration `00027_jobs_scheduler.sql` nach Vorlage: sechs Spalten und
Index `jobs_history` an `jobs`, Tabelle `job_types`, `job_schedules` mit Wächter wie 00023
gelöscht und neu gebaut (`every_ms` 5 min bis 7 d, `start_delay_ms`, `enabled`, `window_start`,
`window_end`, `next_run_at`, `last_fired_at`). Paket `jobs`: `Type` (Gruppe, Pool, Auslöser,
Priorität, Handler, `Run`, `Cancel`, `Every`, `StartDelay`, `Seed`), `Registry`
(`Register`, `Lookup`, `Types`, `Attach` je Pool), `Scheduler` (`Start` legt `job_types` und
fehlende Zeitplanzeilen an, aus Einstellung und Historie der alten Poller, und wendet die
Startregel an; `Run` tickt sofort und dann alle 60 s; pausierte Jobart feuert nicht, rückt aber
vor; unbekannte Zeile wird übersprungen; verpasste Läufe holen nicht nach; `UpdateSchedule`
richtet `next_run_at` an `last_fired_at + every`, Untergrenze jetzt, und am Fenster aus, über
Mitternacht erlaubt). `RegisterJobs(w)` → `RegisterTypes(r)` in `library`, `metadata`, `admin`,
`offline`, `notify`; Handler unverändert. Die fünf Ticker-Schleifen sind weg (`library.Start`
nur noch Wächter; `RunPodcasts`, `RunTrakt`, `RunUpdateCheck` gelöscht); neue Zeitplan-Jobart
`podcast.poll` mit `QueueDuePodcasts` als `Run`; der Trakt-Sonderfall «kein Client-Schlüssel
leert die Einträge» liegt im `Run`. `enqueueScan`, `enqueuePodcast`, `runUpdateCheck` nehmen die
Priorität als Parameter und heben über `RaiseQueuedPriority`. Spotlight-Seite schreibt den Takt,
Update-Seite den Schalter über `admin.Schedules` in die Zeile. Abweichungen vom Papier in
**13.4** (u. a. `update.check` prüft 60 s nach jedem Start; `Type` hat zusätzlich `Priority` und
`Seed`; Run-Fehler lässt `next_run_at` stehen; `podcast.poll` von Hand bleibt für Schritt 3 offen).

**Tests.** `scheduler_test.go` mit injizierter Uhr und fester Zone UTC+2: Startverzögerung
(0, 90 s, keine; Neustart), Takt, `enabled = 0`, Fenster über Mitternacht (22:00–02:00, vier
Läufe), Fensteränderung verschiebt `next_run_at`, Takt kürzer als Fenster (1 h in 02:00–05:00:
dreimal je Nacht, 6 h einmal), pausiert feuert nicht, unbekannte Zeile, fehlgeschlagener `Run`,
Seed und bestehende Zeile, Prüfung der Grenzen, Registry. Je Jobart mit `Run` ein Test, dass ein
wartender Lauf angehoben wird: `TestRunScansRaisesWaitingScan`, `TestRunSweepRaisesWaitingSweep`
(`library`), `TestQueueDuePodcasts`, `TestTraktSchedule` mit Sonderfall in
`TestTraktRowsGoWithoutClientID` (`metadata`), `TestQueueDueUpdateCheck` (`admin`, mit
`fakeSchedules`), `TestSpotlightConfigSyncsSchedule`.

**DoD-Belege.**

```
$ go test ./internal/jobs/ -run Scheduler
ok  	github.com/slouchcat/slouchcat/server/internal/jobs	1.641s

$ go test ./internal/jobs/ ./internal/library/ ./internal/metadata/ ./internal/admin/ ./internal/offline/ ./internal/notify/ ./internal/api/ ./cmd/...
ok  	…/internal/jobs	5.072s   ok  …/internal/library	35.126s   ok  …/internal/metadata	26.635s
ok  	…/internal/admin	24.101s  ok  …/internal/offline	15.205s  ok  …/internal/notify	7.609s
ok  	…/internal/api	32.729s  ok  …/cmd/slouchcat	4.197s

$ go test ./internal/store/ -run 'TestFrozenStatesMigrate|Migration'   (alle 15 Stände durch 00027)
ok  	github.com/slouchcat/slouchcat/server/internal/store	195.335s

$ go tool golangci-lint run ./...
0 issues.

$ task ci
ci:server grün (gen, gen:check, lint, test); ci:web grün bis storybook:test, das in der Sandbox
nicht läuft (`sg docker`: setgroups: Vorgang nicht zulässig; kein web/src-Anteil in diesem PR,
die GitHub-CI schiesst die Baselines); danach von Hand:
$ task build        → server/bin/slouchcat v1.4.0-22-g8e95e3e-dirty
$ task ci:e2e       → 478 passed (25.1m); A-9 log scan: 75548 lines, 17 secrets of the run, 0 findings
```

Dev-Server (`sqlite3` ist auf dem Rechner nicht installiert, darum `python3 -I` mit dem
eingebauten `sqlite3`-Modul; Port 8096 ist vom laufenden Stack belegt, darum `--listen
127.0.0.1:18097` gegen `.dev/config/slouchcat.db`, frische Datenbank):

```
level=INFO msg="migration applied" version=27 file=00027_jobs_scheduler.sql duration_ms=17
level=INFO msg="schedule created" component=scheduler job_type=scan.library every=6h0m0s enabled=true next_run_at=2026-10-30T13:06:19.160Z
level=INFO msg="schedule created" component=scheduler job_type=library.sweep every=1h0m0s enabled=true …
level=INFO msg="schedule created" component=scheduler job_type=podcast.poll every=5m0s enabled=true …
level=INFO msg="schedule created" component=scheduler job_type=trakt.refresh every=24h0m0s enabled=true …
level=INFO msg="schedule created" component=scheduler job_type=update.check every=24h0m0s enabled=true …
level=INFO msg="scheduled run queued" component=scheduler job_type=library.sweep jobs=1
level=INFO msg="scheduled run queued" component=scheduler job_type=podcast.poll jobs=0
level=INFO msg="scheduled run queued" component=scheduler job_type=scan.library jobs=0
level=INFO msg="scheduled run queued" component=scheduler job_type=trakt.refresh jobs=0
level=INFO msg="job done" worker=worker-1 job_id=1 job_type=library.sweep attempt=1 duration=1.546532ms

SELECT type, next_run_at FROM job_schedules            (fünf Zeilen; jobs.prune kommt mit Schritt 2)
('library.sweep', 1793369179163)    = 15:06:19 lokal, in 1 h
('podcast.poll',  1793365879163)    = 14:11:19, in 5 min
('scan.library',  1793387179163)    = 20:06:19, in 6 h
('trakt.refresh', 1793451979163)    = 31.10. 14:06:19, in 24 h
('update.check',  1793365639160)    = 14:07:19, 60 s nach dem Start (start_delay_ms)
SELECT count(*) FROM job_types                          17 (die 16 Jobarten von heute plus podcast.poll), paused_at überall NULL
```

**Offen (Schritt 2 bis 5):** `Type.Cancel` setzen (`CancelScan`, `offline.CancelPreparation`),
Pause in `ClaimJob` und im Arbeiter, `started_at`/`finished_at`/Fortschritt schreiben (`jobs.Job`
trägt die Felder noch nicht), `jobs.prune`, eingefrorener Stand `testdata/db/` nach 00027 (8.3);
Vertrag 1.5.0 und `admin.Schedules`-Rückschreiben (Schritt 3); Seite (Schritt 4); CT 190 und
Messung (Schritt 5). Ein Tag Beobachtung der fünf Zeitpläne auf CT 190 vor dem Merge (12.1).

## Update-Prüfung: Warteschlangenplatz des täglichen Jobs (30. Oktober 2026)

Auf dem Zweig `claude/interesting-kalam-9fb6ca` (ab `main c6741b4`, Release 1.4.0). Befund: der
Job `update.check` stand mit Priorität 1 in der Warteschlange, auf derselben Stufe wie
`probe.keyframes` eines Scans, die Episodenbilder von `image.fetch` und `trailer.find`; eine Stufe
darunter liegen `segments.detect`, `metadata.fill` und die Poster (2). Der Worker nimmt Jobs nach
`priority DESC, created_at, id` (`server/queries/system/jobs.sql`), also läuft bei gleicher
Priorität der älteste zuerst. Nach einem Bibliotheksimport wie auf CT 190 (Zehntausende Jobs auf
den Stufen 1 und 2, tagelang) wartete die zehnsekündige Manifest-Abfrage hinter dem ganzen Rückstau,
und die Verwaltung zeigte tagelang ein veraltetes Release; derselbe Befund wie bei «Jetzt abrufen»
der Trakt-Liste in M11.

**Fix, ein Commit `fix(admin): …`:** `updatePriority` in `server/internal/admin/update.go` ist neu
**8**, über jedem Massen-Job (Scans 5/6, Matches 3/4, Proben 3, Bilder/Segmente/Fill 2, Keyframes 1)
und über den manuellen Aktionen (7); nur der Keyframe-Index einer Wiedergabe (9) geht vor. Die
Leiter aller Job-Typen steht neu an einer Stelle, in der Paketdokumentation von
`server/internal/jobs/queue.go`; die Konstanten bleiben beim jeweiligen Paket. Test:
`TestQueueDueUpdateCheck` reiht zuerst einen älteren `probe.keyframes` (1) ein und prüft, dass
`Claim` den `update.check` mit Priorität `updatePriority` zuerst nimmt (bei Priorität 1 rot,
geprüft). `task ci:server` grün.

**Nicht gebaut:** der nächtliche `trakt.refresh` (Priorität 2, `metadata/trakt.go`) hat denselben
Platz hinter dem Rückstau; nur der manuelle Abruf läuft auf 7. Offen als Folgepunkt, nicht Teil
dieses Fixes.

## CI-Fehler e2e (shard 4) in Firefox nach Konzept 08 (30. Oktober 2026)

Auf dem Zweig `claude/heuristic-moore-3a82ad` (ab `main 1bb1c7e`). Seit PR #47/#48 war der Job
«e2e (shard 4)» auf `main` rot: `audiobook.spec.ts:110` («the book's detail page by keyboard»)
fiel in Firefox zweimal je Lauf (Versuch und Wiederholung), Chromium grün. Zwei Ursachen, zwei
Commits, Test und Seite unverändert in ihrer Erwartung.

**Ursache 1 – Umbruch der Aktionszeile (`3911556`).** Der CI-Runner hat keine Noto/Inter, Firefox
fällt auf DejaVu Sans zurück (breiter). Mit der Seitenleiste ist die Inhaltsspalte schmaler, die
Aktionszeile der Detailseite bricht um, und «Verwalten» (Konto `admin`) steht unter «Abspielen».
norigin sucht das Ziel von ↓ zuerst geometrisch unter den Geschwistern derselben Gruppe und fand
den umgebrochenen Knopf statt «Merken» in der Zeile darunter. Der Screenshot im Blob-Report des
Laufs 41026001430 zeigt den Fokusring auf «Verwalten». Lokal (Noto Sans) passte alles in eine Zeile;
reproduziert mit `letter-spacing: 0.12em` per `addStyleTag`. **Fix:** `SpatialGroup` kennt
`ordered`: ←/→ laufen die Kinder in DOM-Reihenfolge ab (`nextInOrder`), ↑/↓ und die Zeilenenden
gehen an die Elterngruppe (Geometrie). Beide Aktionszeilen der Detailseite (`.actions`,
`.listActions`) nutzen das; es ist die Reihenfolge, die der Kommentar dort schon versprach.
Unit-Test `spatial.test.ts`.

**Ursache 2 – `admin-library-folders.spec.ts:71` («Tab did not reach the element within 80
presses», `5d41049`).** Nicht dieselbe Ursache. `resetFocus` blurte nur; der Startpunkt der
sequenziellen Fokusnavigation blieb beim zuletzt fokussierten Element. Nach dem Klick auf
«Bibliothek mit 1 Ordner hinzufügen» (die Spec legt ihre Bibliothek im `beforeEach` über das
Formular an) lief Tab also vom Formular am Seitenende weiter: Chromium springt am Ende an den
Anfang und erreichte die Karte oberhalb noch, Headless-Firefox bleibt auf dem letzten Element
stehen. In CI blieb das verborgen, solange der Chromium-Lauf derselben Datei im selben Shard die
Bibliothek vorher anlegte; im roten Lauf 41026001430 liegt Chromium in Shard 1 und Firefox in
Shard 4 (die drei neuen Specs von PR #47 verschoben die Shard-Grenze), und die Wiederholung fand
die Karte vor, darum «flaky». Die Logs der letzten grünen Läufe liefert `gh run view --log` nicht
mehr, der Split ist nur im roten Lauf belegt. Lokal mit
`--project=firefox` allein deterministisch rot. **Fix im Helfer:** `resetFocus` fokussiert und
entfernt eine Sonde am Anfang von `<body>`; damit beginnt Tab in beiden Browsern oben, wie der
Helfer es verspricht.

**Belege (DoD).**

- `pnpm exec playwright test e2e/audiobook.spec.ts e2e/admin-library-folders.spec.ts
  --project=firefox --project=chromium --retries=0`: `28 passed (1.1m)`.
- `pnpm exec vitest run src/ui/spatial.test.ts`: `3 passed`; `tsc --noEmit`: 0 Fehler.
- `task build`, `SLOUCHCAT_E2E_PORT=8197 task web:e2e` (ganze Suite, Chromium und Firefox):
  `478 passed (25.5m)`, kein Fehler, nichts flaky.
- `task ci:web` ohne `storybook:test` (gen, gen:check, lint, Vitest): `84 passed (84)` Dateien,
  `673 passed (673)` Tests; Storybook-Baselines wie bei Konzept 08 auf CT 190 (kein Docker hier).
- `task ci:server`: alle Pakete `ok` bis auf `internal/library`
  (`TestPodcastFolderPairsFileWithFeedEpisodeAfterProbe`): die lokalen Podcast-Dateien stammten vom
  22. Oktober, `generate-media.sh` schreibt den `date`-Tag erst seit `193fb22` (29. Oktober) und
  überspringt vorhandene Dateien. Nach `rm testdata/media/Podcasts/episode-*.mp3` und
  `task testdata:media` läuft der Test grün (`ok 4.559s`); in CI (frische Medien) war der Job
  «server tests» auch vorher grün. Wer alte Testmedien hat: `FORCE=1 task testdata:media`.

**Nachtrag CI des PR (`web`-Job rot, Lauf 41034366273).** Alle sechs e2e-Shards grün, aber Vitest
meldete einen unbehandelten Fehler: `ReferenceError: document is not defined` aus react-arias
`LiveAnnouncer`, 100 ms nach der ersten Ansage, als jsdom nach `LoginPage.test.tsx` schon abgebaut
war. Ursache: `@testing-library/react` setzt `IS_REACT_ACT_ENVIRONMENT` nur, wo Jest-Globals
(`beforeAll`/`afterAll`) existieren; unser Vitest läuft ohne `globals`, und ohne das Flag
verzögert react-aria die erste Ansage um 100 ms (Safari-Umweg). Zeitabhängig, lokal nicht
aufgetreten; deterministisch nachgestellt mit `announce()` und anschliessend gelöschtem
`globalThis.document`. **Fix:** `web/src/test/setup.ts` setzt das Flag wie unter Jest; die Ansage
geschieht sofort. Danach volle Vitest-Suite `674 passed (674)`, keine act-Warnungen, `tsc` 0 Fehler.

**Offen.** Die CI entscheidet über die Firefox-Schrift (DejaVu Sans); lokal (Noto Sans) bricht die
Aktionszeile nicht um, der e2e-Test deckt den Umbruch also nur in CI ab, der Unit-Test die
Reihenfolge in jedem Fall.

## Update-Prüfung: Entwicklungsstand statt Update-Hinweis, Release 1.4.0 (30. Oktober 2026)

Auf dem Zweig `claude/update-check` (ab `main 1bb1c7e`, Startseite und Posterreihe gemergt). Auslöser:
CT 190 lief auf dem Image `spotlight-marker-f92c09f` und zeigte unter «Zustand des Servers» «Version
1.1.0 ist verfügbar», obwohl der Stand drei Vertragsfassungen neuer war. Zwei Ursachen: der
Image-Tag ist keine Semver-Version, und `newerVersion` in `admin/update.go` wertete jede
unparsbare Version als älter als jedes Release; dazu war nur 1.1.0 veröffentlicht, während
`api/openapi.yaml` längst auf 1.4.0 stand (`docs/INSTALLATION.md` zeigte auf Adressen unter
`v1.4.0`, die es nicht gab). Drei Schritte, je ein Commit:

1. **`build(ci,deploy): stamp git describe into every image`.** Der Image-Job der CI holt die ganze
   Historie (`fetch-depth: 0`) und stempelt `git describe --tags --always --dirty` statt
   `github.sha`; `deploy/Taskfile.yml` beschreibt auch leichte Tags (`--tags`); der Baubefehl in
   `docs/dev/HANDOVER.md` gibt `VERSION` mit. Ein Commit nach einem Release heisst damit
   `v1.4.0-12-gabc1234`, was `version.Parse` als dieses Release liest (der `describe`-Suffix war
   im Parser schon vorgesehen, nur kam nie einer an).
2. **`feat(admin,web): report a development build instead of an update`.** `UpdateState` bekommt
   das Pflichtfeld `development` (Vertrag 1.4.0, additiv, noch nicht veröffentlicht): wahr, wenn
   `currentVersion` keine Semver-Version ist (Commit-Hash, Image-Tag, `dev`). Dann bleibt
   `available` falsch, der Header trägt kein Abzeichen (`UpdateAvailable` folgt `Available`), und
   die Verwaltung zeigt «Du verwendest einen Entwicklungsstand» mit dem laufenden Stand und dem
   neuesten Release daneben (`admin.home.update.development.*` in beiden Sprachen). `newerVersion`
   meldet bei unparsbarem `current` nicht mehr «neuer»; `isRelease` entscheidet. Tests:
   `TestUpdateCheckDevBuild` (kein Hinweis, kein Abzeichen), `TestIsRelease`, die Tabelle von
   `TestNewerVersion` mit `spotlight-marker-f92c09f`, im Web «names a development build instead of
   offering an update for it». Die Vertragsfixture lief bisher als Version `test` und wäre jetzt
   ein Entwicklungsstand; `SystemSource.Version` ist neu `0.0.0-test` (Semver-Vorabfassung, also
   älter als `0.0.1`), die Backup-Fixture behält `test` (Dateiname `slouchcat-backup-test-…`).
3. **Release 1.4.0 vorbereitet.** Notes-Entwurf als Tag-Beschriftung (Konten 1.2.0, Bibliotheken
   1.3.0, Startseite 1.4.0, die drei Vertragsstufen mit beiden Brüchen wörtlich, Migrationen
   00022 bis 00026, `metadata.vote_backfill`), Tag-Befehl und die Regel **Vertragsanhebung =
   Tag beim Merge** in `docs/dev/HANDOVER.md`; `deploy/README.md` erklärt den Entwicklungsstand.
   Den Tag `v1.4.0` setzt Marco nach dem Merge dieses Zweigs selbst auf den Merge-Commit; vorher
   bleibt der Hinweis auf CT 190 stehen, bis dort ein Release-Image läuft.

**Befund der CI (PR #49, erster Lauf):** der e2e-Test «a newer release in the manifest shows the
update badge» (A-5) fiel in beiden Browsern, weil `task build` den Server mit `git describe` ohne
`--tags` auf einem flachen Checkout stempelte, also mit dem blossen Commit-Hash; seit Schritt 2 ist
das ein Entwicklungsstand ohne Hinweis. Vierter Commit `build(ci,server)`: `server/Taskfile.yml`
beschreibt gegen Tags, der Job `build` holt die ganze Historie. Die roten Storybook-Screenshots
(AppHeader, HeroCarousel, LetterBar, PosterCard, SelectField, SideNav, SideNavDrawer) sind der
offene Punkt aus Konzept 08: `main` war auf `fa642f1` und `1bb1c7e` im Job «web» schon rot,
Baselines holt Marco auf CT 190 nach.

**Veröffentlicht am 30. Oktober 2026:** PR #49 von Marco gemergt (Merge `c6741b4`), Tag `v1.4.0`
auf `c6741b4` (Beschriftung = Release-Notes), Release-Lauf 41034208236 grün: Image
`ghcr.io/slouchcat/slouchcat:1.4.0` (amd64, arm64, anonym ziehbar), `manifest.json` unter
`releases/latest/download` mit `version 1.4.0`. Erste Fassung, die 1.2.0 und 1.3.0 nachträgt. Offen:
Storybook-Baselines von Konzept 08 (eigener Zweig ab `main`), der Firefox-Test
`audiobook.spec.ts:110` (eigene Session), CT 190 auf `1.4.0` umstellen.

**Nicht gebaut:** keine Änderung an der Prüfung selbst (Manifest, Takt, Job), kein Abgleich mit
Vorabfassungen (`1.5.0-rc.1` zählt wie bisher als älter als `1.5.0`).

## Startseite, Seitenleiste und Bibliotheksansichten (Konzept 08, 30. Oktober 2026, in Umsetzung)

Auf dem Zweig `claude/startseite` (ab `main 4049724`, Konzept 07 gemergt) nach dem Konzept
`docs/planning/08-startseite.md` (Fassung 3), den Entscheiden in **Frage 14** des
Entscheidungsprotokolls und **ADR 0016** (Teilnachfolger von ADR 0011). Ein Commit je Planschritt;
vor jedem Abschluss war `task ci` grün (ohne `storybook:test`: auf dem Entwicklungsrechner ist
kein Docker erreichbar, Baselines holt Marco auf CT 190 nach, wie bei Konzept 07).

**Was sich ändert.** Die Zuschauerseite bekommt eine Seitenleiste («Meine Medien» mit einem
Eintrag je sichtbarer Bibliothek und «Cat's Empfehlungen»), eine Bibliotheksseite je Bibliothek
(ein Raster mit Chips, acht Sortierungen, Filtern, Buchstabenleiste) und eine Seite «Cat's
Empfehlungen»; das Spotlight-Band beginnt je Seitenaufruf mit einem zufälligen Titel, läuft im
einstellbaren Takt und zeigt darunter eine Posterreihe in Normalgrösse.

### Schritt 0 — Entscheide und Papiere (`dca8efc`)

Frage 14 mit F-1 bis F-12, N-1 bis N-4 und O-1 bis O-5 im Entscheidungsprotokoll, ADR 0016,
Ablösungshinweis in ADR 0011, Papier auf «freigegeben, in Umsetzung», Nummern nach dem Merge von
07: **Migration 00026** (00025 hat `items.filled_providers` aus dem Review von 07 belegt), ADR 0016,
Vertrag 1.4.0. Reiner Doku-Commit; Code identisch mit `main`.

### Schritt 1 — Vertrag 1.4.0, Migration 00026 und Server

**Vertrag 1.4.0, additiv:** `listVisibleLibraries` (`GET /libraries/visible`), `listLibraryItems`
(`GET /libraries/{id}/items` mit `content`, `sort`, `order`, `genre`, `yearFrom`, `yearTo`,
`maxRating`, `status`, `letter`, `offset`, `limit`), `listPicks` (`GET /picks`), alle `scoped`;
`getHome` mit `start`; `HomePage.heroStart` und `heroIntervalSeconds`;
`SpotlightConfig.rotationSeconds` (Pflicht) und `SpotlightConfigUpdate.rotationSeconds`
(optional, fehlt = unverändert); Schemata `LibraryNav`, `LibrarySort`, `LibraryItemStatus`,
`LibraryFacets`, `LibraryItemsPage`, `PicksPage`. Alle drei Operationen stehen im
`profileRegistry` (`TestContractCoversEveryOperation`).

**Migration 00026** (`server/migrations/00026_library_views.sql`): `spotlight_config.rotation_seconds`
(3–15, Vorgabe 5), `items.vote_average REAL` (0–10), `item_texts.sort_key` mit Backfill in zwei
`UPDATE`s (sqlc kennt kein `UPDATE … FROM`; `lower()` faltet nur ASCII, darum die üblichen
Latin-1-Buchstaben per `replace`), Indizes `items_library_kind_added`, `_released`, `_vote` und
`item_texts_sort_key`. Der genaue Schlüssel ist `model.SortKey` (NFD, Markierungen weg, ß→ss,
Artikel je Sprache); jeder Schreiber einer `item_texts`-Zeile setzt ihn (`UpsertItemText` mit
`@sort_key`: Scanner, Hörbuch- und Podcast-Ordner, Feeds, Match, Fill).

**Server.** `visibility.VisibleLibraries` / `LibraryItems` / `PicksPage` (`server/internal/visibility/library.go`,
feste Abfragen in `server/queries/scoped/library.sql`, die dynamische Seite als Statement-Builder
wie die Suche; Seite, `total`, Buchstaben, Genres, Freigaben in **einer** Lesetransaktion;
Serienstatus über die sichtbaren Folgen, exklusiv). `discover.Home(ctx, profile, start)` würfelt
`heroStart` über die Bühnenreihe (`WithRand`, `WithHeroStart`; `SLOUCHCAT_HERO_START` /
`--hero-start`, -1 = Zufall; die e2e-Umgebung setzt 0) und trägt `rotation_seconds` als
`HeroIntervalSeconds`. Das Vormalen (`preload.go`) bleibt bis Schritt 4 bei Platz 1.
`metadata`: `vote_average` als Feld in der Auffüllreihenfolge (TMDB `vote_average`, AniList
`averageScore` ÷ 10; **TVDB v4 liefert keine 0–10-Wertung**, nur einen Beliebtheits-`score` –
Abweichung vom Papier 4.2, dort und in ADR 0016 nachgetragen), auch beim Match des Erkenners; Job
`metadata.vote_backfill` in Batches zu 200 mit Cursor, Markierung «gefragt, keine Wertung» als
`item_field_sources`-Zeile ohne Wert, einmal beim Serverstart und nach jedem vollständigen Scan
(`QueueVoteBackfill`, idempotent). `admin`: `rotationSeconds` 3–15, nil = unverändert.

**Belege (DoD).**

- `task ci:server` (gen, gen:check, lint, Tests mit `-race`): `0 issues.`, alle Pakete `ok`,
  darunter `internal/visibility 174.7s`, `internal/api 402.0s`, `internal/store 525.2s`
  (`TestFrozenStatesMigrate` über alle eingefrorenen Stände bis `bibliotheken.sql`,
  `TestScopedQueriesJoinVisibleItems` mit `library.sql`), `exit=0`.
- `task web:gen:check && task web:lint && task web:test`: grün (`exit=0`; die Vertragsänderung
  brauchte nur `rotationSeconds` in `SpotlightPage.test.tsx`).
- Negativtest K-3 (`server/internal/api/contract_library_test.go`): P0/P6/P12 sehen in Bibliothek 1
  keinen Titel über ihrer Stufe, `maxRating=18` ergibt dieselbe Seite wie ohne, `facets.ratings`
  bleibt unter der Grenze; `px` bekommt für Bibliothek X 404, eine leere und eine unbekannte
  Bibliothek 404; `letter` ohne `sort=title` 422 `letter_requires_title_sort`, `sort=author`
  ausserhalb von Hörbüchern 422; `getHome?start=K` wiederholt K, ausserhalb wird gewürfelt;
  `listPicks` entspricht der Reihe ohne Klemme. Das `curl`-Gegenstück mit einem Kinderprofil am
  laufenden Server folgt in Schritt 5 auf dem M3-Baum (dort steht ohnehin ein gefüllter Server).
- `EXPLAIN QUERY PLAN` der Sortierungen (Fixture `vistest`, temporärer Test): `title`, `added`,
  `released`, `vote` nehmen `SEARCH i USING INDEX items_library_kind_vote (library_id=? AND kind=?)`
  (der Planer wählt den ersten passenden `(library_id, kind, …)`-Index; die DESC-Spalte nutzt er
  wegen des `visible_items`-Joins nicht, die Sortierung läuft über `USE TEMP B-TREE FOR ORDER BY`),
  `played` mit Status materialisiert `ep` einmal (`MATERIALIZE ep`, `GROUP BY` über die sichtbaren
  Folgen). Ob das auf dem M3-Baum unter 300 ms p95 bleibt, misst Schritt 5 (Ausstiegsklausel 8).
- `TestSortKey`/`TestSortLetter` (`server/internal/model/sortkey_test.go`): «Der Herr der Ringe» →
  `herr der ringe`, «Die Ärzte» → `arzte`, «Straße der Besten» → `strasse der besten`, «The Matrix»
  → `matrix`, «2001» → `#`.
- Entscheide beim Bauen: eine Podcast-Bibliothek führt `podcast` immer in `contents` (Feed-Abos haben
  keinen Ordner, H-2); eine angefangene Serie trägt `progress.completed = false` bei Position 0
  (die Karte zeigt dann keinen Balken); Gleichstand bricht der Sortierschlüssel, dann die Id;
  Unbekanntes (`NULL`, leerer Autor) steht in beiden Richtungen am Ende; `WithHeroStart(k)` jenseits
  der Reihe nimmt den letzten Titel, ein gültiges `start` aus der Anfrage gewinnt immer.

### Schritt 2 — Bibliotheksseite und Seite «Cat's Empfehlungen»

Routen `/libraries/$libraryId` (`web/src/features/catalog/LibraryPage.tsx`, Adresszustand in
`libraryParams.ts`: `content`, `sort`, `order`, `letter`, `genre`, `status`, `from`, `to`,
`rating`; ungültige Werte fallen weg, `letter` nur mit Sortierung nach Titel) und `/picks`
(`PicksPage.tsx`), beide lazy unter `_chrome`. Aufbau nach Papier 7.3: Kopf mit Zähler
(«312 Titel», «41 Titel mit B», «… · gefiltert»; Hörbücher und Podcasts mit eigenem Nomen),
Werkzeugzeile mit Chips «Alle · Filme · Serien» nur bei mehr als einer Inhaltsart, Sortierung als
`<select>` (neues `web/src/ui/SelectField.tsx`; «Autor» nur bei Hörbüchern, «Altersfreigabe» nur
bei Video), Richtungsknopf mit Text, «Filter» mit Zähler und ausklappbarem Feld (Genre und Freigabe
nur, wenn `facets` Werte nennen – Regel 12; Status mit «Ungehört / Gehört» bei Audio; Escape
schliesst und gibt den Fokus an «Filter» zurück, gefangen vor der Zurück-Taste der Seite),
Buchstabenleiste (neues `web/src/ui/LetterBar.tsx`, nur bei Sortierung nach Titel und nicht bei
Podcasts; ab 768 px als klebende Spalte rechts, darunter als Lauf über dem Raster; Buchstaben ohne
Treffer `disabled` und für die Pfeiltasten nicht registriert), Raster mit drei Spalten unter 768 px,
«Mehr laden (N weitere)». `PosterCard` bekommt den Haken (`watchedLabel`, «Gesehen» / «Gehört»)
und nutzt das vorhandene `badge` für die Freigabe («FSK 12», nur bei Video); `ItemGrid` bekommt
`showWatched`, `showRating`, `className`. `Row` bekommt `moreHref`/`moreLabel` («Alle anzeigen ›»
nur an Cat's Empfehlungen und Merkliste, O-3). Neu ausserdem `useBackFocus`: die Zurück-Taste des
Browsers landet wieder auf der verlassenen Karte (Regel 8), je Verlaufseintrag gemerkt.
`YearField` aus der Suche nach `web/src/features/discover/YearField.tsx` ausgelagert.

**Belege (DoD).**

- `task web:lint && task web:test`: grün (82 Dateien, 661 Tests im Web-Paket, dazu api-client und
  design-tokens).
- `task build`, dann `SLOUCHCAT_E2E_PORT=8197 task web:e2e` (ganze Suite, Chromium und Firefox):
  `456 passed, 2 failed (24.1m)` – die zwei Fehler waren Firefox-Eigenheiten in den neuen Specs
  (kein `:focus-visible`-Ring nach einem Skript-Fokus, wenn die letzte Eingabe ein Mausklick war);
  nach der Korrektur der zwei Specs: `library.spec.ts` und `picks-page.spec.ts` in beiden Browsern
  `9 passed` / `2 passed`. Tastatur-Belege: Tab-Reihenfolge Kopf → Chips → Sortieren → Richtung →
  Filter → Leiste → Raster, Pfeiltasten ins Raster und hinüber zur Buchstabenleiste, Enter öffnet
  die Detailseite, Zurück landet auf derselben Karte mit derselben Adresse, Escape im Filterfeld,
  kein Fokusfalle (`expectNoFocusTrap`); auf 390 px drei Spalten und die Leiste als Lauf.
- «Mehr laden» mit Fokus auf der ersten neuen Karte: die Suite hat unter 50 Titel je Bibliothek,
  darum belegt es der Vitest-Test der Seite «Cat's Empfehlungen» (zweite Seite) und die
  bestehende `MoreButton`-Logik; am laufenden Server prüft es Schritt 5 auf dem M3-Baum.
- Drei bestehende Specs brauchten nur neue Locatoren, weil «Alle anzeigen ›» der erste Link der
  Reihe ist (`admin-picks.spec.ts`, `home.spec.ts`).
- Storybook-Vergleichsbilder (`PosterCard` Watched/StartedWithRating/SquareHeard, `Row`
  WithMoreLink, `SelectField`, `LetterBar`) fehlen: kein Docker auf dem Entwicklungsrechner;
  Marco holt sie wie bei Konzept 07 auf CT 190 nach (`task storybook:update`).

### Schritt 3 — Seitenleiste, Schublade, Vormalen, Offline

`web/src/ui/SideNav.tsx` (ein Bauteil, zwei Darstellungen) mit dem `<nav>`-Namen «Hauptnavigation»:
ab 768 px eine feste Spalte links (Token `size.sidenav.width` = 15 rem, als `--sidenav-width` in
`global.css`: 0 unter 768 px und bei `html[data-sidenav="hidden"]`), darunter oder bei
ausgeblendeter Leiste eine Schublade (`SideNavDrawer.tsx`, react-aria `Modal`/`Dialog`, lazy
geladen wie der Trailer-Dialog, damit die Startseite ohne react-aria bleibt, P-10). Inhalt ohne
Symbole (N-2): Start, Suche, Merkliste, Downloads; Gruppe «Meine Medien» (ein- und ausklappbar,
Zustand je Gerät in `localStorage`, Lesen und Schreiben in `try/catch`) mit einem Eintrag je
sichtbarer Bibliothek samt Titelzahl (`listVisibleLibraries`, mit der Sitzung vorgeladen) und
«Cat's Empfehlungen» mit Zahl (`listPicks?limit=1`); unten Verwaltung (Update-Hinweis am Eintrag,
O-5), Profile, Abmelden, «Seitenleiste ausblenden». Offline oder bei Fehler sagt die Gruppe «Offline:
Bibliotheken nicht verfügbar» mit Verweis auf Downloads; die Abfrage blockiert die Hülle nicht.
Die Kopfzeile behält Menü-Symbol (nur ohne Spalte), Logo, Suche, Glocke, Profil; Pillen,
Update-Hinweis und Abmelden ziehen in die Leiste. Ein Inline-Skript in `web/index.html` setzt
`data-sidenav` vor dem ersten Malen; `#hero-prepaint`, `#poster-prepaint` und der Inhalt rücken um
`--sidenav-width`; `sizes` der Bühnenbilder ist `(width >= 768px) calc(100vw - 15rem), 100vw`
(`heroSizes` in `preload.go`, `HERO_SIZES` in `HeroCarousel.tsx`). Räumliche Navigation:
`AppLayout` führt Kopfzeile, Spalte und Inhalt in einer Gruppe mit Richtungstabelle (Inhalt links →
Spalte auf dem Eintrag der aktuellen Seite, Spalte rechts → zuletzt fokussiertes Element im
Inhalt, hoch → Kopfzeile); `SpatialGroup` bekommt `nextFocusKey`, `focusBoundary` und `tabIndex`.
Tab-Reihenfolge: Sprunglink → Kopfzeile → Spalte → Inhalt. Im Admin-Bereich bleibt `AdminNav`.

**Belege (DoD).**

- `task web:gen:check && task web:lint && task web:test`: grün (83 Dateien, 666 Tests, darunter
  `SideNav.test.tsx`); `task ci:server`: `0 issues.`, alle Pakete `ok` (`preload_test.go` mit
  `data-start`-losem Stand dieses Schritts, drei Vorladungen).
- `task build`, `SLOUCHCAT_E2E_PORT=8197 task web:e2e` (ganze Suite, Chromium und Firefox):
  `467 passed, 3 failed (24.9m)`. Zwei Fehler waren Firefox: der scrollende `<nav>` der Spalte
  war dort eine eigene Tab-Station (Tab-Reihenfolge in `home.spec.ts` und `sidenav.spec.ts`);
  behoben mit `tabIndex={-1}` auf Spalte und Schubladenkörper. Der dritte
  (`admin-streams.spec.ts`, Firefox, «stops within 5 s») ist zeitabhängig und ohne Bezug zu diesem
  Schritt (die Suite lief, während der nächste Agent baute); der Nachweis für beide folgt im
  Gesamtlauf von Schritt 4.
- `sidenav.spec.ts` (Chromium, 6 Tests): Spalte bei 1280 px mit allen Einträgen, Pfeile hoch/runter,
  Enter öffnet die Bibliotheksseite, Pfeil rechts in den Inhalt und links zurück; Ausblenden mit
  Zustand über `reload`, Schublade zeigt «Seitenleiste einblenden»; Schublade bei 390 px mit Fokus im
  Dialog, kein Scrollen dahinter, Escape mit Fokusrückgabe; Offline-Zustand der Gruppe
  (`/libraries/visible` abgebrochen, Service Worker blockiert); Geometrie-Test: `#hero-prepaint`
  deckt sich mit der Bühne und `#poster-prepaint` mit der ersten Karte, Spalte ein- und
  ausgeblendet, innerhalb 1 px.
- Lighthouse mobile und desktop (DoD dieses Schritts) laufen in Schritt 5 zusammen mit der
  Messung nach Papier-Abschnitt 8, weil der Messaufbau (Lighthouse-CLI, Testfilme vom NAS mit
  Bildern) dort ohnehin steht.
- Bekannte Lücke: in einer Bibliothek mit nur einer Inhaltsart beginnt die Werkzeugzeile mit dem
  `<select>`; Pfeil links von dort erreicht die Spalte nicht, weil `SpatialPage` Pfeiltasten in
  Auswahlfeldern dem Feld lässt. Raster und Chips erreichen sie.
- Storybook-Vergleichsbilder fehlen (kein Docker): `AppHeader` SearchFocused/WithMenu, `SideNav`,
  `SideNavDrawer`, die Admin-Seiten (15 rem schmaler); die alten `ui-appheader--nav-focused.png`
  und `ui-appheader--with-update.png` sind entfernt.

### Schritt 4 — Spotlight nach F-2, F-3, F-5, F-9, F-10 und die Reihen nach N-3, N-4

**Reihen.** `Row` bekommt `RowList` (Scroller und Liste mit der Reihengeometrie, wahlweise mit
Leerraum am Ende); alle Reihen rasten mit `scroll-snap-type: x mandatory` an der linken Kante
ein, der Scroller ist ein Grössen-Container: unter 768 px ist eine Karte
`(100cqi − 2·Gutter − 2·Abstand) / 3` breit (genau drei ganze Cover, N-3), ab 768 px gelten die
Poster-Tokens. `CARD_SIZES` (`PosterCard`, `CollectionCard`), `posterSizes` (`preload.go`) und
`#poster-prepaint > img` tragen den Eintrag `calc(33vw - 1.5rem)` unter 768 px im selben Commit.
Der Scroller hat `tabIndex={-1}` (Firefox macht Scrollboxen sonst zu Tab-Stationen).

**Band.** `HeroCarousel` neu: unter der Bühne eine `PosterCard`-Reihe in Normalgrösse in der neuen
Variante ohne `href` (`onPress`, `active` mit Ring in `--sc-item-accent`, `dimmed` 70 %,
`aria-current`, Zeitbalken als Kind im Rahmen); Enter oder Klick stellt den Titel ins Band und
navigiert nicht (F-5). Die Reihe steht, solange das aktive Poster ganz sichtbar ist (die Markierung
wandert, nicht die Poster; Marcos Nachtrag vom 30. Oktober 2026, zuvor rückte sie bei jedem Wechsel
nach); liegt es ausserhalb, rückt es nur horizontal an die linke Kante, der Leerraum am Ende trägt
auch das letzte Poster dorthin (N-4). Start bei `heroStart`, einmal je
Einhängen eingerastet (ein Refetch mit anderem Wert bewegt das Band nicht); Takt aus
`heroIntervalSeconds`. Pausenregel: Trailer, Pause-Knopf (`aria-pressed`, Symbol wechselt, Label
bleibt «Pause» nach der WAI-ARIA-Regel für Umschalter, «Weiter» als `title`), **Tastaturfokus im
Band** (`focusin` prüft `:focus-visible`, eine Taste setzt es, `focusout` löscht es), verborgener
Tab (`visibilitychange`), eine einzige Folie; **kein** Halt beim Mauszeiger und nicht nach einem
Mausklick (F-3); bei reduzierter Bewegung keine Automatik und kein Zeitbalken. Die drei Bandknöpfe
merken sich den Titel beim `pointerdown` und navigieren beim `click` dorthin (12.1). Nach dem
ersten Bild werden die nächsten zwei vorgeladen. Ein Mausdruck auf ein Spotlight-Poster vergibt
keinen Fokus (sonst scrollte die Pfeilnavigation die Reihe auf die Mitte und der Klick ging
verloren – Befund der e2e-Tests). Positionsanzeige «3 von 7» sichtbar neben dem Pause-Knopf.

**Ein Wurf je Seitenaufruf** (Papier 6, der Blocker des Reviews). `discover.FirstHero` liefert
Titel und Index und würfelt mit demselben `drawHeroStart` wie `Home`; `preload.go` schreibt
`data-start="K"` an `#hero-prepaint` und die Vorladung `</api/v1/home?start=K>`; steht die Bühne
weiter unten oder fehlt das Backdrop, trägt die Hülle `<meta name="slouchcat-hero-start"
content="K">`. Der Client (`shellHeroStart()` in `queries.ts`) schickt `start` nur beim ersten
Abruf der Sitzung (`dataUpdatedAt === 0`), danach würfelt der Server und das Band bleibt
eingerastet. Admin-Seite «Spotlight» bekommt das Feld «Takt der Bühne … Sekunden» (3–15).

**Belege (DoD).**

- `task build`, `SLOUCHCAT_E2E_PORT=8197 task web:e2e` (ganze Suite, Chromium und Firefox):
  `477 passed, 1 failed (25.2m)`; `task ci:server`: `0 issues.`, alle Pakete `ok`;
  `task web:gen:check && task web:lint && task web:test`: grün (83 Dateien, 670 Tests).
  Der eine Fehler ist `admin-streams.spec.ts` in Firefox («its player stops within 5 s»): ein
  Zeitbudget unter der Last der ganzen Suite; allein läuft der Test in Firefox zweimal grün
  (`--repeat-each=2`, 5.5 s und 6.1 s). Der Test hat mit diesem Konzept nichts zu tun; in der
  CI läuft die Suite in sechs Shards.
- `home.spec.ts` (neu oder umgeschrieben): Band beginnt bei `SLOUCHCAT_HERO_START` (`data-start`
  bzw. Meta = 0, `Link </api/v1/home?start=0>`), `GET /home?start=3` liefert `heroStart 3`, ein
  Refetch nach `visibilitychange` ändert den Bandtitel nicht; Enter auf einem Poster wechselt das
  Band ohne Navigation; Tab ins Band hält den Takt (`data-paused`), ein Mausklick nicht, der
  Pause-Knopf hält und löst; aktives Poster nach jedem Wechsel an der linken Kante, `scrollY`
  bleibt; bei 390 px drei ganze Cover je Reihe, nach `scrollBy` rastet ein Cover am Gutter ein;
  Tab-Reihenfolge Abspielen → Details → Pause → aktives Poster. `admin-spotlight.spec.ts`: Takt 7
  speichern, nach Reload 7, `GET /home` liefert `heroIntervalSeconds 7`.
- `preload_test.go`: mit `WithHeroStart(2)` trägt die Hülle `data-start="2"` und den `Link`
  `/home?start=2`; Bühne weiter unten nur das Meta-Element; ohne Bühne keines von beiden; ein
  Zufallswurf nennt in Hülle, Vorladung und `GET /home?start=K` denselben Titel.
  `discover_test.go`: `FirstHero` mit `WithHeroStart(3)` und `(9)` (auf den letzten Titel geklemmt),
  `Home(start=k)` wiederholt den Wurf.
- `HomePage.test.tsx`: Takt 7 s aus der Antwort, eingerasteter `heroStart`, `?start=2` nur beim
  ersten Abruf, Klick hält nicht, Taste hält, Pause-Knopf, `pointerdown`-Merker, Vorladen der
  nächsten zwei Bilder.
- Storybook-Vergleichsbilder (`ui-herocarousel--*`, `ui-row--*`, `ui-postercard--button-*`) fehlen,
  kein Docker; `task storybook:update` auf CT 190.

### Schritt 5 — Abnahme, Messung, Doku

**Messung** nach Papier-Abschnitt 8 in `docs/perf/startseite.md` (Entwicklungsrechner, 30. Oktober
2026): auf dem M3-Baum (2'500 Filme, 400 Serien mit 40'334 Folgen) `GET /home` **58.5 ms p95**
(während des Scans 34.9 ms; P-11 < 300 ms), die Bibliotheksseite in jeder Sortierung unter 300 ms
p95 (schwerster Fall «Serien, Status angefangen, Titel, Buchstabe S» **198.4 ms**, `sort=played`
196.4 ms), `GET /libraries/visible` 50.0 ms p95, `GET /picks` 2.9 ms. Neues Schwesterskript
`docs/perf/measure-library.sh`. Lighthouse (12.8.2, Testfilme vom NAS mit TMDB-Bildern, angemeldet):
mit Bühne **1.502 s** mobil (M11: 1.652) und 0.441 s Desktop, ohne Bühne **1.577 s** mobil (M11:
2.328) und 0.362 s Desktop, Note 100; LCP-Element `#hero-prepaint > img` bzw.
`#poster-prepaint > img`. K-3 am laufenden Server mit `curl` (Kinderprofil Stufe 6 nach Massen-
Freigabe): nur «Filme» mit `itemCount 3` in der Seitenleiste, `maxRating=18` ändert nichts,
`facets.ratings [0]`, unbewertete Serienbibliothek und unbekannte Id 404, `letter` ohne
Titel-Sortierung 422 `letter_requires_title_sort`, `sort=author` bei Video 422.

**Zwei Befunde der Messung.**

1. **LCP ohne Bühne auf dem Handy (behoben).** Der erste Mobile-Lauf ohne Bühne lag bei 3.5 s: das
   Vormal-Poster und das Kartenbild waren gleich gross, Chrome nahm durch Subpixel-Rundung die um
   7 px² grössere Karte als LCP-Kandidaten, der LCP sprang auf das React-Malen. Das Vormal-Poster
   ist jetzt 0.5 px breiter als die Karte (`global.css`, Kommentar dort; der Geometrie-Test erlaubt
   unter 1 px). Danach 1.577 s.
2. **`itemCount` über der Ausstiegsklausel (offen, Entscheid für Marco).** `GET /libraries/visible`
   braucht 50 ms p95 statt der 20 ms aus Papier-Abschnitt 8. Die vorgeschlagene «Zähltabelle je
   Bibliothek, die der Scanner pflegt» kann die Zahl nicht liefern: `itemCount` ist je Profil
   verschieden (Freigabestufe, Bibliotheksrechte), der Scanner kennt kein Profil; eine Zähltabelle je
   Profil wäre ein zweiter Zustand neben `visible_items` (Regel 2). Der Aufruf wird mit der Sitzung
   vorgeladen, läuft parallel zu `/home`, hält die Seitenleiste nicht auf und wird 60 s gehalten.
   Vorschlag: so lassen; Alternative: die Zahl aus der Seitenleiste nehmen (O-1 zurücknehmen).
   Details in `docs/perf/startseite.md` 1b.

**Belege (DoD) des Abschlusses:** `task web:gen:check && task web:lint && task web:test` grün;
`task ci:server` `0 issues.`, alle Pakete `ok` (mit `startseite.sql`); ganze Playwright-Suite
(Chromium und Firefox) `475 passed, 3 failed (25.6m)`: zwei davon waren die Toleranz von
`home.spec.ts` «no stage» (< 0.5 px) gegen den gewollten halben Pixel des Vormal-Posters – jetzt
< 1 px wie im Geometrie-Test, danach `home.spec.ts` und `sidenav.spec.ts` in beiden Browsern
`42 passed`; der dritte ist das bekannte 5-s-Zeitbudget von `admin-streams.spec.ts` in Firefox
unter Suite-Last.

**Eingefrorener Stand** `testdata/db/startseite.sql` (Erzeugung in `testdata/db/README.md`) mit
`TestFrozenStartseiteStateCoversTheConcept` (Takt 7, Sortierschlüssel ohne Artikel, Wertung mit
Herkunft, Indizes, Notiz); `TestFrozenStatesMigrate` nimmt ihn über das Glob mit.

**Versionsstellen auf 1.4.0:** `deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`,
`docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`.

**Release-Notes-Entwurf 1.4.0** (C-5, nicht brechend):

- Zuschauer: Seitenleiste links ab 768 px («Meine Medien» mit jeder sichtbaren Bibliothek und
  «Cat's Empfehlungen», ausblendbar), Schublade auf dem Handy; Bibliotheksseite je Bibliothek mit
  Chips «Alle · Filme · Serien», acht Sortierungen, Filtern (Genre, Status, Jahr, Freigabe) und
  Buchstabenleiste; Seite «Cat's Empfehlungen»; Spotlight-Band mit zufälligem Einstieg je Aufruf,
  Takt aus der Verwaltung, Pause-Knopf und Posterreihe in Normalgrösse; alle Reihen rasten links
  ein, auf dem Handy drei Cover je Reihe.
- Vertrag 1.4.0, additiv: `listVisibleLibraries`, `listLibraryItems`, `listPicks` (alle `scoped`),
  `getHome?start`, `HomePage.heroStart` und `heroIntervalSeconds`, `SpotlightConfig.rotationSeconds`
  (im Update optional, fehlt = unverändert), Schemata `LibraryNav`, `LibrarySort`,
  `LibraryItemStatus`, `LibraryFacets`, `LibraryItemsPage`, `PicksPage`; Fehlercode
  `letter_requires_title_sort`.
- Migration 00026 (`rotation_seconds`, `item_texts.sort_key` mit Backfill, `items.vote_average`,
  Indizes); der Server sichert die Datenbank vorher nach `/config/backups/`. **Nach dem Update läuft
  einmal der Job `metadata.vote_backfill`** (Wertungen der vorhandenen Titel von TMDB und AniList, in
  Batches zu 200, gedrosselt; bei 2'500 Filmen und 1'000 Serien rund zwei Stunden, zwei TMDB-Anfragen je
  Titel für beide Sprachen); bis dahin sortiert «Bewertung» unvollständig. TVDB liefert keine
  Wertung.
- `SLOUCHCAT_HERO_START` (nur für Tests) fixiert den Einstieg des Bands.

**Testanleitung für Marco am Handy und am Tablet** (CT 190 oder der Stack auf 8096 nach dem Merge):

1. Startseite öffnen: Menü-Symbol oben links öffnet die Schublade mit Start, Suche, Merkliste,
   Downloads, «Meine Medien» (jede Bibliothek mit Zahl, Cat's Empfehlungen), Verwaltung, Profile,
   Abmelden; Tippen neben die Schublade schliesst sie. Am Tablet (quer und hochkant) steht die
   Leiste fest links; «Seitenleiste ausblenden» unten, danach Menü-Symbol und in der Schublade
   «Seitenleiste einblenden»; der Zustand bleibt nach dem Neuladen.
2. Band: bei jedem Öffnen ein anderer Titel zuerst, alle 5 s der nächste (Takt in Verwaltung →
   Spotlight → «Takt der Bühne» auf 3 bis 15 s stellen); Tippen auf ein Poster unter dem Band
   stellt den Titel ins Band, öffnet nichts; Pause-Knopf oben rechts hält an; die Poster bleiben
   stehen, die Markierung wandert, die Reihe rückt erst nach, wenn das aktive Poster aus dem Bild
   wäre; Band bleibt stehen, wenn du mit Pfeiltasten (Tastatur am Tablet) hineingehst.
3. Reihen: auf dem Handy drei ganze Cover je Reihe, nach dem Wischen steht links immer ein ganzes
   Cover; «Alle anzeigen ›» an Cat's Empfehlungen und Merkliste.
4. Bibliothek («Filme», «Dokus», …): Zähler oben, bei gemischten Bibliotheken Chips «Alle · Filme ·
   Serien», Sortieren (Titel, Zuletzt hinzugefügt, Erscheinungsjahr, Bewertung, Laufzeit,
   Altersfreigabe, Zuletzt gesehen; bei Hörbüchern Autor), Richtung, Filter (Genre, Status, Jahr,
   Freigabe – nur was es in der Bibliothek gibt), Buchstabenleiste als Lauf über dem Raster
   (nur bei Sortierung nach Titel); Haken auf gesehenen Titeln, FSK-Chip bei Video; «Mehr laden»
   ab 50; Zurück landet auf der Karte, von der du kamst. Ein Kinderprofil sieht in jeder
   Bibliothek nur seine Stufe, eine leere Bibliothek fehlt in der Leiste.
5. Cat's Empfehlungen: Seite mit allen Empfehlungen und Notizen in Cats Reihenfolge.
6. Verwaltung → Spotlight: «Takt der Bühne» speichern; Startseite neu laden.

**Umstellung auf CT 190:** am 30. Oktober 2026, 07:18 Uhr, Image
`ghcr.io/slouchcat/slouchcat:startseite` (212 MB, Version `startseite-3d37305`), auf dem CT aus der
Laufzeitstufe des Dockerfiles gebaut (Binary hier mit `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`, Web
eingebettet; auf dem CT fehlt BuildKit, darum klassischer Builder mit `--build-arg TARGETARCH=amd64`,
sonst findet apt `jellyfin-ffmpeg7` nicht). `.env` gesichert nach `.env.bak-vor-startseite` (vorher
`bibliotheken`); Sicherung der Datenbank `pre-migration-startseite-3d37305-20261030T061811.543Z.db`;
Migration 00026 in 1 927 ms; `/healthz` 200; `metadata.vote_backfill` lief beim Start einmal durch
(47 s). Die Abnahme nach der Testanleitung oben macht Marco.

**Offen nach diesem Zweig:** Storybook-Vergleichsbilder auf CT 190 nachholen (`task
storybook:update`: `AppHeader`, `SideNav`, `SideNavDrawer`, `PosterCard`, `Row`, `HeroCarousel`,
`SelectField`, `LetterBar`, Admin-Seiten); Messung der Bibliotheksseite auf CT 190 (2 vCPU: die
Folgen-Aggregation könnte dort über 300 ms liegen, `docs/perf/startseite.md` 1b); Entscheid zu
`itemCount` (oben); Pfeil links aus einem `<select>` in der Werkzeugzeile erreicht die Leiste
nicht.

## Bibliotheken: Familie, Inhaltsart und Metadatenquellen je Ordner (29. Oktober 2026, abgenommen)

Auf dem Zweig `claude/bibliotheken` (Pull Request #45, bereit) nach dem Konzept
`docs/planning/07-bibliotheken.md` (Fassung 4), den Entscheiden in **Frage 13** des
Entscheidungsprotokolls und **ADR 0015** (Teilnachfolger von ADR 0006). Ein Commit je Planschritt;
vor jedem Abschluss war `task ci` grün.

**Was sich ändert.** Eine Bibliothek ist nur noch eine **Familie** (`video`, `audiobooks`,
`podcasts`); die alten Arten `movies` und `series` sind verbrannt. Jeder Ordner (`library_roots`)
trägt eine **Inhaltsart** (`movie`, `series`, `audiobook`, `podcast`) und eine **geordnete Liste
von Metadatenquellen** (`tmdb`, `tvdb`, `anilist`, `local`): der erste Eintrag erkennt den Titel
und bestimmt bei Serien die Staffelzählung, jeder weitere füllt auf. Eine Video-Bibliothek darf
Film- und Serienordner zugleich tragen («Dokus», «Kids», «Anime»); eine Bibliothek nimmt mehrere
Ordner in einem Zug an, der Server legt alle oder keinen an (F-13).

### Schritt 0 — Entscheide und Papiere (`01b9b70`)

Frage 13 mit F-1 bis F-13 im Entscheidungsprotokoll (F-10 durch den Merge von PR #44 geschlossen),
ADR 0015, Ablösungshinweise in ADR 0006 und 0007, Idee 01 in Teil A (hierher) und Teil B (bleibt)
geteilt, `docs/ideas/README.md` und der Kopf von Idee 02 nachgeführt, das Papier auf `main 9923807`
verankert. `git diff --stat docs/spec/` ist leer. Der Kommentar zu Issue #8 liegt in den
Sitzungsnotizen zum Posten durch Marco bereit.

### Schritte 1 und 2 — Schema, Scanner je Wurzel, Vertrag 1.3.0 (ein Commit)

Die zwei Schritte sind **ein Commit**, wie Abschnitt 10 des Papiers es für den Fall vorsieht, dass
`task ci` dazwischen nicht grün sein kann: der Vertrag ohne das Schema liesse die Web-App nicht
kompilieren, das Schema ohne den Vertrag bräuchte eine Übersetzungsschicht für genau einen Commit.

**Migration 00023** (`server/migrations/00023_library_roots_providers.sql`): `library_roots` bekommt
`content` und `providers` (JSON-Liste), `items` bekommt `providers` (kopiert aus der Wurzel),
`anilist_id` und `feed_origin`, die Tabelle `item_field_sources` entsteht leer, `libraries` wird mit
`kind IN ('video', 'audiobooks', 'podcasts')` neu gebaut (`id` bleibt). Bestehende Wurzeln und Titel
bekommen die heutige Reihenfolge: Filme `["tmdb"]`, Serien `["tmdb","tvdb"]`, Hörbücher und
Podcasts `["local"]`; ein Feed-Abo trägt `feed_origin = 'admin'`. Zwei Wächter mit `CHECK`-Tabelle
brechen den Lauf vor `COMMIT` ab, wenn ein Paar nicht passt; der `CASE` ohne `ELSE` ist der erste
Wächter davor.

**Scanner je Wurzel.** `walkRoot`, `parsePath`, `scannedExt`, `wanted`, `videoFile`, `listDirFiles`,
`describe` und der Batch-Writer lesen den Inhalt der Wurzel statt der Bibliotheksart; der Titelindex
ist **einer je Titelart** (`libraryIndex`), damit ein Film und eine Serie mit derselben `tmdb_id` in
einer Bibliothek zwei Titel bleiben (Konzept 12.1). Die Batchgrösse schrumpft, sobald eine Wurzel
Serien hält; `QueuePendingSegments` läuft, sobald eine Wurzel Serien hält. Podcast-Ordner werden
angenommen, aber erst in Schritt 3 gelesen.

**`library.Service`:** `Create` legt Bibliothek und alle Ordner in einer Transaktion an;
`AddRoots` nimmt eine Liste (Überlappung auch innerhalb der Liste, ein Scan am Ende);
`UpdateRoot` mit den drei Wirkungen aus 6.3 (Liste ändern: `UpdateItemsProvidersByRoot` und ein
`metadata.match` je Titel; Erkenner wechseln: dasselbe; Inhalt wechseln: Löschweg aus Idea 02 ohne
Wurzelzeile, `confirmPath`, Scan-Sperre, Wurzelzustand des Scanners leeren, Watcher bleibt, Scan
neu). Die Regeln aus Abschnitt 2 stehen in `model.ValidRootProviders`, `ContentAllowed`; jede
Verletzung ist ein Feldfehler mit Index (`roots[1].path root_overlap`, `roots[0].content
content_not_allowed`, `roots[0].providers providers_not_allowed`, `roots roots_required`).

**Metadaten:** `match` wählt den Erkenner nach dem ersten Listeneintrag; bei `tvdb` zuerst erkennt
TVDB, die Staffeln folgen der TVDB-Zählung und die `tmdb_id` wird über TMDBs `/find` zusätzlich
geholt; `seriesProvider` folgt der Liste. `searchMetadata` und `assignMatch` nehmen weiter nur
`tmdb` und `tvdb` (`provider_not_searchable`). Das Auffüllen (`metadata.fill`) kommt in Schritt 4.

**Vertrag 1.3.0, brechend** (gehört wörtlich in die Release-Notes, C-5):

- `LibraryKind` verliert `movies` und `series` und bekommt `video`; entfernte Enum-Werte werden nie
  wiederverwendet.
- `LibraryRequest.path` entfällt; neu `LibraryRequest.roots[]` (`LibraryRootRequest` mit den
  Pflichtfeldern `path`, `content`, `providers`), Pflicht bei `video` und `audiobooks`.
- `addLibraryRoot` nimmt `LibraryRootsRequest` (`roots[]`) statt eines Ordners.
- `LibraryRoot` trägt `content` und `providers`; `MetadataProvider` wächst um `anilist` und `local`;
  `DuplicateGroup.reason` bekommt `file_and_feed`; `AdminItem` bekommt `providers`, `fieldSources`,
  `anilistId?`; `AdminPodcast` bekommt `feedOrigin?`, `rootId?`, `localEpisodeCount`, `feedUrl` wird
  optional.
- Neu: `updateLibraryRoot` (`PATCH /admin/libraries/{id}/roots/{rootId}`), `listMetadataProviders`
  (`GET /admin/metadata/providers`), die Schemata `RootContent`, `LibraryRootsRequest`,
  `LibraryRootUpdate`, `MetadataProviderInfo`, `FieldSource`.
- Ein ungültiger Ordner ist bei `createLibrary`, `runSetup` und `addLibraryRoot` kein Problemcode
  `library_path_invalid` mehr, sondern ein Feldfehler `roots[i].path` (`library_path_invalid`,
  `root_overlap`) in `validation_failed`.

**Web-Minimum** (die Oberfläche kommt in Schritt 5): drei Arten «Video», «Hörbücher», «Podcasts»;
die Formulare senden feste Vorgabelisten (`movie/["tmdb"]`, `audiobook/["local"]`,
`podcast/["local"]`); Fehler an `roots[0].path` landen am Ordnerfeld; Fixtures und e2e-Specs
folgen.

**Belege (DoD Schritt 1 und 2):**

| Kriterium | Beleg |
|---|---|
| `task ci` grün | `task ci` (29. Oktober 2026): `ci:server` alle Pakete `ok` (Go mit `-race`, `golangci-lint` 0 Befunde, `gen:check` ohne Drift), `ci:web` Vitest 632 Tests in 77 Dateien, api-client 4, design-tokens 2, Storybook-Vergleichsbilder über `sg docker`, `task build`, `task ci:e2e` **442 passed (23.7m)**, A-9-Logscan 0 Befunde |
| Eingefrorene Stände migrieren, `foreign_key_check` leer | `go test ./internal/store/ -run 'TestFrozenStatesMigrate\|TestMigration00023' -count=1`: `ok` (13 Stände, M1a bis `benutzerverwaltung`) |
| M6-Stand nach 00023: `video, video, audiobooks, podcasts`; Wurzeln `movie/["tmdb"]`, `series/["tmdb","tvdb"]`, `audiobook/["local"]`; Hörbuchtitel `["local"]`; Feed-Podcast `["local"]` und `feed_origin = 'admin'`; `item_field_sources` leer | `TestMigration00023OverM6` (`server/internal/store/frozen_libraries_test.go`) |
| Kein View, kein Trigger liest `libraries` (4.6 Punkt 4) | dieselbe Prüfung auf dem M6-Stand vor der Migration: `SELECT count(*) FROM sqlite_master WHERE type IN ('view','trigger') AND (sql LIKE '%FROM libraries%' …)` = 0 |
| Wächter bricht einen präparierten Stand ab | `TestMigration00023GuardAbortsAWrongPair`: Wurzel in die Podcast-Bibliothek verschoben → `partial migration error (type:sql,version:23): … NOT NULL constraint failed: library_roots.content`, die alten Arten stehen danach noch |
| Gemischte Bibliothek: Film und Serie mit derselben `tmdb_id` ergeben zwei Titel | `TestMixedLibraryKeepsFilmAndSeriesWithTheSameTMDBIDApart` (`server/internal/library/mixed_test.go`) |
| Serienordner verwirft Dateien ohne Folgenmarke, Filmordner derselben Bibliothek nicht | `TestSeriesRootRejectsFilesWithoutMarkerTheMovieRootDoesNot` |
| Inhaltswechsel `movie → series`: kein Titel ohne Datei, Tombstone des Downloads, `ignored_files` leer, `pathPending` und `orphans` leer, Watcher läuft, Scan legt Folgen neu an; `confirm_mismatch`, `scan_running` | `TestUpdateRootContentChangeRereadsTheFolder` |
| Listenänderung: ein Job je Titel, nichts gelöscht, kein Scan | `TestUpdateRootProvidersQueuesOneJobPerTitleAndDeletesNothing` |
| Regeln: `content_not_allowed`, `providers_not_allowed` (AniList allein, TVDB am Filmordner, Doppelte, leere Liste), `roots_required`, `root_overlap` innerhalb der Anfrage; `["tvdb","tmdb","anilist"]` am Serienordner 200; Podcasts ohne Ordner 201; alles oder nichts | `TestCreateAppliesTheFolderRules`, `TestAddRootsIsAllOrNothing`, `TestPodcastLibraryTakesPodcastFolders` |
| Serie mit `["tvdb","tmdb"]` über TVDB erkannt, `tvdb_id` und `tmdb_id` (aus `/find`), Staffeln nach TVDB; `["tmdb","tvdb"]` wie heute; TVDB zuerst ohne Schlüssel `skipped` | `TestMatchSeriesTVDBFirst`, `TestMatchSeriesDefaultListIsTMDBFirst`, `TestMatchSeriesTVDBFirstWithoutKeyIsSkipped` (`server/internal/metadata/providers_test.go`) |
| Vertrag über HTTP: zwei Ordner in einem `createLibrary`, `roots: []` bei `video` 422 `roots_required`, bei `podcasts` 201; `updateLibraryRoot` 200 beim Listenwechsel, `confirm_mismatch` und 409 `scan_running` beim Inhaltswechsel; `listMetadataProviders` mit TVDB `configured: false` | `TestCreateLibraryWithSeveralFolders`, `TestUpdateLibraryRootEndpoint`, `TestListMetadataProvidersEndpoint` (`server/internal/api/library_roots_handlers_test.go`) |
| Schema-Test findet `x-visibility`, Vertragstest deckt jede Operation | `TestContractCoversEveryOperation` mit den Einträgen `updateLibraryRoot`, `listMetadataProviders` |
| `searchMetadata` mit `anilist` → 422 `provider_not_searchable` | `TestSearch`, `TestAssignMatchAndRefresh` (`manage_test.go`) |
| `scanbench` ohne Regression gegen `docs/perf/M3.md` | `docs/perf/bibliotheken.md` Abschnitt 1: `main` und neue Fassung abwechselnd auf demselben Baum, Serien 40.7/41.7 s gegen 42.7/42.2 s, Erst-Lauf 64.1/65.1 s gegen 66.3/65.2 s, 713 Transaktionen in allen Läufen, 0 Wiederholungen; innerhalb der Streuung |

### Schritt 3 — Podcast-Ordner (`feat(library,metadata,playback): scan podcast folders and adopt their feeds`)

**Was der Scanner tut** (`server/internal/library/podcast_folder.go`, Konzept 4.5): in einem Ordner
mit `content: podcast` ist jeder Unterordner der ersten Ebene ein Podcast, jede Audiodatei darin
eine Episode mit `media_files`-Zeile (Identität `root_id + rel_path`, keine GUID); Audiodateien
direkt in der Wurzel werden übergangen. `metadata.json` (Audiobookshelf-Schema) füllt Titel,
Autor, Beschreibung, Genres, `explicit` (→ 18, `rating_source 'tags'`) und `feed_url`; der Ordner
heisst sonst wie der Titel; `cover.jpg` wird `cover_path` mit `image.fetch`. **Feed übernehmen
(F-6):** steht in der Bibliothek schon ein Podcast mit derselben Adresse (Abo von Hand oder zweiter
Ordner), hängen sich die Episoden an ihn, der Ordner bekommt keinen eigenen Podcast; ein zweiter
Ordner mit demselben Feed schreibt `feed_error = two_folders_one_feed` (sichtbar auf der Seite
Podcasts, bis der nächste Abruf es löscht) und eine Warn-Zeile. Gibt es ihn nicht, entsteht der
Podcast mit `feed_origin = 'file'`. Eine `feedURL` mit lokalem Host oder ohne `http`/`https` wird
**nicht** gespeichert; der Podcast trägt `feed_error = feed_url_not_allowed: <Schema://Host>`
(Regel 10: kein Pfad). Der Erst-Scan eines Ordners feuert keinen Neue-Folgen-Hook; ein späterer
Scan mit neuer Datei an einem bestehenden Podcast schon.

**Nach der Sonde** (`finishPodcastEpisode` in `probe.go`): Titel aus dem Tag, ausser er ist gleich
dem Podcast-Titel (dann bleibt der Dateiname); Datum aus `date`/`releasedate` (RFC 2822); Beschreibung
aus `comment`, sonst `subtitle`; Dauer aus der Sonde. Dann das **Zusammenführen** mit einer
Feed-Episode desselben Podcasts ohne Datei: gleiche Minute, sonst gleicher normalisierter Titel,
Dauer ±2 %, **nur bei genau einem Treffer** — die Feed-Episode bekommt die Datei und behält GUID,
Enclosure und Feed-Text, die Datei-Episode wird weich gelöscht. Umgekehrt nimmt der Feed-Abruf
(`metadata/podcast.go`, `episodeWrite.adopt`) eine neue Feed-Episode auf einer passenden
Datei-Episode auf statt sie doppelt anzulegen. Audio-Dateien reihen **kein** `probe.keyframes`
mehr ein (auch Hörbuchteile nicht).

**Netzwächter (9.1):** `netguard.Clients.For(ctx, feedURL, origin)` gibt für `feed_origin = 'file'`
immer den geschützten Client, in allen vier Abrufen (Feed, Enclosure-Proxy, Download, Cover);
`GetVisibleEnclosure` und `GetDownloadItem` tragen `feed_origin`. **Wiedergabe:** eine Episode mit
Datei spielt als Datei (`direct` oder Audio-HLS), der Enclosure-Proxy ist nur noch der Rückfall;
Offline bevorzugte die Datei schon. **Aufräumen:** `SoftDeleteItemsMissingSince` und
`SoftDeleteItemsOfRootWithoutOtherFiles` nehmen `podcast_episode` ohne Enclosure mit; der Sweep und
`removeLibraryRoot` löschen Ordner-Podcasts ohne Feed und ohne lebende Episode weich; ein Podcast
**mit** Feed bleibt beim Entfernen des Ordners als Abo (seit dem Review mit `feed_origin = 'file'`,
siehe unten). `PodcastListDue`
und `PodcastListIDsByLibrary` fragen nur Podcasts mit `feed_url`. `scanLibrary` einer
Podcast-Bibliothek ruft die Feeds ab **und** scannt die Ordner. `listDuplicates` zeigt nicht
zusammengeführte Paare als `file_and_feed`.

**Migration 00024** (`00024_podcast_episode_availability.sql`): der Trigger
`items_enclosure_update` aus 00003 setzte die Verfügbarkeit einer Episode allein aus der Enclosure;
eine Datei-Episode ohne Enclosure wäre damit unsichtbar geworden. Der Trigger wird ersetzt
(Enclosure **oder** vorhandene Datei), Trigger werden nie bearbeitet (Regel 5).

**Testdaten:** `testdata/generate-media.sh` legt `testdata/media/PodcastFolder/` an (ein Podcast
mit `metadata.json`, `cover.jpg`, zwei getaggten Episoden — eine davon mit dem Podcast-Titel als
Tag-Titel — und einer losen Datei in der Wurzel) und taggt die drei Episoden des Mock-Feeds mit
`date` (RFC 2822, gleich dem `pubDate` der Vorlage), `album` und `comment`, wie Audiobookshelf es
beim Herunterladen tut.

**Belege (DoD Schritt 3):**

| Kriterium | Beleg |
|---|---|
| Ordner → Podcast mit `feed_url` und `feed_origin = 'file'`; zweiter Ordner mit demselben Feed legt keinen zweiten Podcast an und scheitert nicht; `feedURL` auf lokalem Host wird nicht gespeichert und ergibt die Pflegezeile; `explicit: true` ergibt 18 mit Quelle `tags`; Ordner-Podcast ohne Feed nicht in der Abruf-Liste | `TestPodcastFolderAdoptsAndRefusesFeeds` (`server/internal/library/podcast_folder_test.go`) |
| Ordner-Scan: Podcast und Episoden aus `metadata.json` und Dateien, lose Datei übergangen, Titel/Datum/Beschreibung aus den Tags nach der Sonde, Tag-Titel gleich Podcast-Titel wird nicht Episodentitel, kein `probe.keyframes` für Audio, zweiter Scan schreibt nichts | `TestPodcastFolderScanReadsPodcastsAndEpisodes`; `TestScanAudiobookFixtures` (keine Keyframe-Jobs für Hörbuchteile) |
| Sonde hängt die bekannte Feed-Episode an die Datei (Minute gleich, eindeutig); zwei Dateien mit derselben Minute werden nicht zusammengeführt | `TestPodcastFolderPairsFileWithFeedEpisodeAfterProbe` |
| Feed-Abruf nimmt eine neue Feed-Episode auf der passenden Datei-Episode auf; die unbekannte Feed-Episode entsteht als Enclosure-Episode; zwei Kandidaten bleiben getrennt | `TestFetchAdoptsAFileEpisode` (`server/internal/metadata/podcast_folder_test.go`) |
| Feed aus Datei nur über den geschützten Client (Loopback-Feed von Hand abrufbar, aus Datei verweigert) | `TestFetchOfAFeedFromAFileIsGuarded`; `TestClientsFor` in `netguard_test.go` (`For` mit `FeedOriginFile`) |
| Datei-Episode spielt `direct` aus der Datei; explizite Datei-Episode für P12 nicht gefunden | `TestPodcastEpisodeWithFilePlaysFromTheFile` (`server/internal/playback/file_episode_test.go`) |
| Gelöschte Datei-Episode ohne Enclosure wird vom Sweep weich gelöscht, eine mit Enclosure bleibt; Ordner-Podcast ohne Feed geht mit der letzten Episode | `TestSweepTakesFileEpisodesWithoutEnclosure` |
| `removeLibraryRoot` lässt den Feed-Podcast als Abo stehen (seit dem Review mit `feed_origin = 'file'`), der ohne Feed geht mit seinen Episoden | `TestPodcastFolderRemovalKeepsFeedPodcastsAsSubscriptions` |
| Kinderprofil-Vertragstest: explizite Datei-Episode (`QF`, Datei ohne Enclosure, `rating_source tags`) fehlt in `listPodcastEpisodes` unter 18 und spielt für P18 aus der Datei | `vistest.Audio.FileOnlyExplicit` in `TestContractAudio`, `TestContractChildProfiles` |
| `listDuplicates` zeigt nicht zusammengeführte Paare als `file_and_feed` | `TestAdminMaintenanceFileAndFeedDuplicates` |
| Migration 00024 über alle eingefrorenen Stände | `TestFrozenStatesMigrate` |
| `task ci` grün | `task ci` (29. Oktober 2026): `ci:server` alle Pakete `ok` (Go mit `-race`, `golangci-lint` 0 Befunde, `itemsaccess`, `gen:check` ohne Drift), `ci:web` Vitest 632 Tests in 77 Dateien, api-client 4, design-tokens 2, Storybook-Build ok, `task build`, `task ci:e2e` **442 passed (23.4m)** auf `SLOUCHCAT_E2E_PORT=8197` (8097 hielt ein verwaister e2e-Server der abgebrochenen Session), A-9-Logscan 66 902 Zeilen, 0 Befunde. **Nicht gelaufen:** der Storybook-Screenshot-Vergleich (`storybook:test`), weil Docker in dieser Session nicht erreichbar war (`sg docker` scheitert an `NoNewPrivs`); Schritt 3 ändert keine Datei unter `web/src`, die Vergleichsbilder sind davon nicht berührt |

**Korrektur nach dem Review** (`af313cc fix(metadata,library)`, gefunden beim Einfrieren des Standes): der Scanner
prüfte die `feedURL` aus der Datei **vor** dem Nachschlagen und verweigerte darum auch die
Übernahme eines **von Hand** abonnierten Feeds auf einem lokalen Host (der Mock-Feed der Tests, ein
Feed im LAN). Konzept 4.5 sagt: zuerst `PodcastFindByFeed`, erst für einen **neuen** Podcast die
Prüfung nach 9.1. Jetzt wird ein bestehendes Abo auch mit lokaler Adresse übernommen (es bleibt
`feed_origin 'admin'`, der Netzwächter gilt wie für jedes Abo von Hand); nur ein neuer Podcast aus
einer lokalen Adresse wird weiter verweigert. `TestPodcastFolderAdoptsAndRefusesFeeds` prüft beide
Fälle («Lokal Abo» übernommen, «Lokal» verweigert).

**Nicht in Schritt 3:** die Messung des Erst-Scans von `/media/nas/Audiobookshelf/Podcast` auf CT 190
(26 031 Dateien) und die Quote der nicht zusammengeführten Episoden am echten Ordner kommen mit der
Abnahme in Schritt 6 nach `docs/perf/bibliotheken.md`; die Seite Podcasts zeigt den Chip «aus Ordner»
erst in Schritt 5.

### Schritt 4 — Auffüllen in Reihenfolge und AniList (`feat(metadata): fill fields provider by provider, with provenance and AniList`)

**Vorher die Prüfpunkte aus 4.4** (Beleg im Papier, Abschnitt 4.4 «Geprüft am 29. Oktober 2026»,
und in Frage 13): Rohadresse stimmt (7.5 MB, `ETag`), Feldnamen erhoben (`themoviedb_id` als
Objekt, `imdb_id` als Liste, `season` je Anbieter), **keine Lizenzdatei** im Repository, nur 15 %
der Filme mit TMDB-Film-Id. Marcos Antworten **F-14** (nur zur Laufzeit abrufen, nie ins
Repository) und **F-15** (Filme auch über die IMDb-Id) stehen in Abschnitt 11, in Frage 13 und in
ADR 0015 (`d9fff9d`).

**Der Job `metadata.fill`** (`server/internal/metadata/fill.go`, Schlüssel `fill:<item>`, Priorität
wie `image.fetch`) läuft die Liste eines gematchten Films oder einer Serie von vorne nach hinten,
Erkenner eingeschlossen, holt je Anbieter einmal den Datensatz (TMDB, TVDB; AniList über die
Zuordnungsliste) und entscheidet je Feld und Sprache nach 4.4: gesperrte Felder nie; sonst
gewinnt der erste Anbieter mit Wert, `item_field_sources` hält fest, wer; steht dort ein Anbieter
weiter vorne, bleibt der Wert, einer weiter hinten (oder nicht mehr in der Liste) wird ersetzt.
Felder: `title`, `overview`, `tagline` je Sprache, `original_title`, `release_date` (mit Jahr),
`runtime_minutes`, `poster`, `backdrop`; `genres` ist die Vereinigung aller Anbieter mit Herkunft
`union`; `own_rating` wird **nur erhöht** (K-3), `rating_source` nennt den strengsten; bei gleicher
Stufe nennt sie den vordersten Anbieter, damit ein Lauf nach einem erneuten Match dieselbe Zeile
ergibt. Eine Liste mit **einem** Eintrag macht keine Anfrage und schreibt nur die Herkunft des
Erkenners für alle Felder, die der Titel trägt. Für Staffeln und Folgen läuft derselbe Entscheid
je Staffel, nur wenn zwei Anbieter sie beschreiben (TMDB und TVDB), eine Transaktion je Staffel;
Mehrfolgen-Dateien behalten den zusammengesetzten Titel des Matches; AniList füllt nur die
Titelebene. Ein Anbieter ohne Schlüssel wird übersprungen und als `WARN` «metadata provider in the
list of a title but not configured, skipped» gemeldet. Geändertes Poster oder Backdrop reiht
`image.fetch` ein; eine erhöhte Freigabe löst den Sichtbarkeits-Recheck der offenen Streams aus.

**Einreihen und Konvergenz:** `applyTitle` reiht den Job **in der Transaktion des Matches** ein
(`enqueueFillTx`). Findet der Job das Match seiner Serie noch aktiv (`match:<id>` in der Queue),
endet er mit `errFillWaitsForMatch`, die Queue wiederholt ihn mit Backoff — sonst überschrieben
die Staffel-Transaktionen des Matches, was der Job entschied. `QueuePendingMetadata` reiht
zusätzlich jeden gematchten Titel mit mehr als einem Eintrag ein, dessen Herkunft fehlt oder
einen Anbieter nennt, der nicht mehr in der Liste steht (`ListFillItems`; «mehr als ein Eintrag»
ist `instr(providers, ',') > 0`, weil sqlc `json_array_length` nicht kennt). `updateLibraryRoot`
reiht bei einer Listenänderung mit gleichem Erkenner je Titel `metadata.fill` ein, bei einem
Erkennerwechsel wie bisher `metadata.match` (dessen Fill folgt).

**AniList** (`anilist.go`): GraphQL `Media(id, type: ANIME)` mit `title {romaji english native}`,
`description`, `genres`, `coverImage.extraLarge`, `bannerImage`, `isAdult`, ohne Schlüssel,
`ratelimit.Limiter` 1/s Burst 5 (429 und `Retry-After` wie bei TMDB), 1 MB Lesegrenze, HTML der
Beschreibung entfernt. Liefert englischen Titel (sonst Romaji), `original_title` = `title.native`,
englische Beschreibung und Genres, Cover und Banner (nur vom Host `s4.anilist.co`; `image.fetch`
lädt sie über den Anbieter-Client wie TVDB-Artworks), `isAdult` → 18 mit `rating_source
'anilist'`. `SLOUCHCAT_ANILIST=off` (`config.AniList`, `metadata.WithAniList`,
`admin.WithAniList`) schaltet den Anbieter ab; `listMetadataProviders` meldet dann `configured:
false`, die Häkchen bleiben. **Zuordnungsliste** (`anime_lists.go`): fester Pfad bei
`raw.githubusercontent.com`, Cache unter `<cache>/anime-lists/` mit ETag, wöchentlich erneuert
(304 setzt die Dateizeit), 64-MB-Bremse beim Laden und beim Lesen, gestreamt in drei Karten:
TMDB-Film-Id → AniList, IMDb-Id → AniList (nur `MOVIE`, F-15), TVDB-Id → Einträge je Staffel
(Titelebene nimmt `season.tvdb = 1`, sonst die kleinste Staffel). `anilist_id = 0` heisst
«nachgeschlagen, kein Eintrag» und wird beim nächsten Lauf wieder gefragt. Bricht der Abruf bei
vorhandenem Cache ab, bleibt die alte Liste mit einer Warnung; Einträge anderer Form werden mit
einer Warnung übersprungen (die Datei führt `themoviedb_id.movie` als Liste); Worker, die nach
einem Scan zugleich fragen, teilen sich einen Ladevorgang (`loadMu`).

**Messbarkeit:** jede Anbieter-Anfrage steht bei `--log-level debug` als `metadata request` mit
`provider`, `host` und `path` im Log (ohne Query und Header, Regel 10); die Messung in
`docs/perf/bibliotheken.md` Abschnitt 2 zählt damit. `deploy/.env.example` und `deploy/README.md`
nennen `SLOUCHCAT_ANILIST`.

**Belege (DoD Schritt 4):**

| Kriterium | Beleg |
|---|---|
| Prüfpunkte aus 4.4 mit Beleg in der Rückmeldung | Papier 4.4 «Geprüft am 29. Oktober 2026», F-14 und F-15 (`d9fff9d`) |
| `["tmdb","tvdb"]` füllt eine leere TMDB-Beschreibung aus TVDB und lässt eine vorhandene stehen, Herkunft je Feld stimmt; Idempotenz (zweimal laufen, gleiches Ergebnis); Staffeln und Folgen folgen, Mehrfolgen-Titel bleibt; der Match reiht den Fill in seiner Transaktion ein | `TestFillSeriesTMDBThenTVDB` (`server/internal/metadata/fill_test.go`) |
| `["tvdb","tmdb"]` ersetzt eine TVDB-Beschreibung nicht durch TMDB; Wechsel auf `["tmdb","tvdb"]` ersetzt sie beim nächsten Lauf (zweimal gleich); nach einem erneuten Match steht das Auffüllen wieder (Match, Fill, Match, Fill → gleiche Felder) | `TestFillTVDBFirstKeepsTVDBTextsUntilTheListChanges` |
| Gesperrtes Feld bleibt; `isAdult` hebt auf 18 mit Quelle `anilist`; `own_rating` wird nie gesenkt (AniList später nicht mehr adult, TMDB 12 → 18 bleibt; `manual` unberührt); Genres als Vereinigung | `TestFillKeepsLockedFieldsAndNeverLowersTheRating` |
| Kinderprofil-Vertragstest: ein Film, dessen 18 vom Auffüller AniList hinter TMDB stammt, fehlt für P16 in jeder Antwort und steht für P18 in «Zuletzt» («Anbieterreihenfolge senkt die Freigabe nicht») | `vistest.Movie.FillerRated` in `AddEdgeCases`, Prüfung in `TestContractChildProfiles` (`home`) plus der Negativtest der Registry |
| TVDB-Id → AniList-Id über die Liste (Staffel 1 vor Staffel 2), TMDB-Film-Id ebenso, Film und Serie mit derselben Zahl 550 bei verschiedenen Einträgen, Film über IMDb-Id (F-15); kein Treffer schreibt `anilist_id = 0`; AniList-Cover wird Poster, `image.fetch` folgt und lädt vom AniList-Host; Liste einmal geladen, nach der Woche mit ETag erneuert (304) | `TestFillAniListThroughTheMappingList`, `TestParseAnimeListAndStripHTML` |
| Liste mit einem Eintrag: keine Anfrage, Herkunft des Erkenners für jedes Feld; `QueuePendingMetadata` lässt sie in Ruhe | `TestFillSingleProviderRecordsTheIdentifier` |
| Konvergenz: fehlende oder veraltete Herkunft wird nach dem Scan eingereiht, passende nicht, aktive Jobs behalten den Schlüssel | `TestQueuePendingMetadataQueuesStaleFills` |
| Anbieter ohne Schlüssel übersprungen und gemeldet, keine TVDB-Anfrage; Fill wartet auf das aktive Match | `TestFillSkipsAProviderWithoutKeyAndWaitsForTheMatch` |
| 429 mit `Retry-After` pausiert den Limiter (zweite Anfrage nach der Sekunde); Liste grösser als 64 MB bricht ab, keine AniList-Anfrage | `TestFillAniListRateLimitAndListSize` |
| Listenänderung am Ordner reiht `metadata.fill` je Titel ein, kein Match, kein Scan | `TestUpdateRootProvidersQueuesOneJobPerTitleAndDeletesNothing` (`library/mixed_test.go`) |
| `SLOUCHCAT_ANILIST` gelesen (`on` Vorgabe, `off`), Vorgabe im Config-Test | `TestDefaults`, `TestPrecedenceFlagsOverEnv` (`config_test.go`) |
| Review-Befunde (a) bis (h): Fill wartet in der Transaktion auf das Match; Konvergenz über `filled_providers` (nie gelaufen, andere Liste, AniList aus → an genau einmal, AniList aus → nichts); Auffüller nur bei gleichem Ausstrahlungstag | `TestFillSkipsAProviderWithoutKeyAndWaitsForTheMatch`, `TestQueuePendingMetadataQueuesStaleFills`, `TestSameAirDate`, `TestFillTVDBFirstKeepsTVDBTextsUntilTheListChanges` (Folge 2 bleibt leer, anderer Tag), `TestFrozenStatesMigrate` mit 00025 |
| Messung: 111 Anime-Titel vom NAS mit `[tmdb, anilist]` (82 Filme) und `[tmdb, tvdb, anilist]` (29 Serien, ohne TVDB-Schlüssel), Dauer und Anfragen je Host | `docs/perf/bibliotheken.md` Abschnitt 2: 330.6 s vom ersten Abruf bis zum letzten Fill (Matches nach 33 s, die Fills warteten hinter 1 961 Folgen-Matches), TMDB 2 477 Anfragen, AniList 91 (Spitze 34/min, kein 429), Liste 1× (7.5 MB, ETag), AniList-Treffer 62/82 Filme und 29/29 Serien, 0 fehlgeschlagene Jobs; der erste Lauf deckte `themoviedb_id.movie` als Liste auf (Parser korrigiert) |
| `task ci` grün | `task ci` (29. Oktober 2026, Stand vor Schritt 5): `task ci:server` **EXIT 0** (Go `-race` alle 32 Pakete `ok`, `golangci-lint` 0 Befunde, `itemsaccess`, `vet`, `gen:check` ohne Drift), der Web-Teil ist seit Schritt 3 unverändert (Vitest 632, api-client 4, design-tokens 2, Storybook-Build), `task build` und `task ci:e2e` auf dem Binary dieses Standes **442 passed (23.5m)** auf `SLOUCHCAT_E2E_PORT=8197`, A-9-Logscan 64 715 Zeilen, 0 Befunde; der Storybook-Screenshot-Vergleich lief auch hier nicht (kein Docker in dieser Session, keine Web-Änderung) |

**Bewusste Abweichungen vom Papier:** (1) Ein Auffüller beschreibt eine Staffel oder Folge nur,
wenn sie beim Erkenner unter derselben Nummer am selben Tag ausgestrahlt wurde (`sameAirDate`);
wo TMDB und TVDB verschieden zählen, bleibt die Lücke lieber leer, als dass die Folge eines
anderen Tages sie füllt (Review-Befund 5; 4.4: «Folgennummern kommen allein vom Erkenner»).
(2) Es gibt keinen eigenen Dashboard-Zähler für Fill-Läufe: das Dashboard zählt Jobs nur nach
Zustand (`JobCounts`), auch Trailer haben keinen; Fill-Jobs erscheinen dort wie jeder andere Job
und im Log als `item filled`. (3) Bei gleicher Freigabe aus zwei Anbietern nennt `rating_source`
den vordersten (nicht «den strengsten», die sind gleich), damit Match und Fill idempotent sind.
(4) Der Fill einer **Serie** wird nach den Staffel-Transaktionen des Matches eingereiht, nicht in
der Titel-Transaktion (Filme schon): sonst liefe er neben den Staffeln und verbrauchte wartend
seine Versuche; ein Absturz dazwischen wird von der Konvergenz aufgefangen.

**Nach dem Review (29. Oktober 2026, `fix(metadata,library)`):** (a) ein laufendes Match sperrt
den Fill auch **in** jeder Schreibtransaktion (`waitForMatch`), nicht nur beim Start; so kann der
Fill, dessen Schlüssel das Match-eigene Einreihen verschluckt hat, nach dem Match wiederholt
laufen. (b) Ein erneuter Match desselben Titels senkt eine Freigabe nicht mehr, die ein anderer
Anbieter gab (nur der gebende Anbieter revidiert sie; eine andere Zuordnung beginnt neu). (c) Eine
andere Zuordnung (neue `tmdb_id`/`tvdb_id` im Match, manuelle Zuordnung) löscht `item_field_sources`
und `anilist_id`, sonst holte der Fill den alten Anime. (d) `sameIdentity` vergleicht auch
`providers`: ein Erkennerwechsel während eines laufenden Matches lässt ihn mit `errItemChanged`
neu anlaufen. (e) **Migration 00025:** `items.filled_providers` trägt die Liste, mit der der
letzte Fill lief (nur die konfigurierten Anbieter); die Konvergenz (`ListFillItems` +
`QueuePendingFills`) reiht nur noch Titel ein, deren Liste sich gegenüber dem letzten Lauf
geändert hat — statt jeden Titel bei jedem Scan, dessen Herkunft einen abgewählten Anbieter nennt
(das Feld behält seine alte Herkunft absichtlich). `SLOUCHCAT_ANILIST=off → on` reiht so jeden
Titel genau einmal ein. (f) Gibt der Erkenner keinen Datensatz (kein Schlüssel, Id unbekannt),
schreibt der Fill nichts, statt die Auffüller über die Werte des Matches zu lassen. (g) Die
Zuordnungsliste: eine unlesbare Cache-Datei wird gelöscht und neu geholt; nach einem gescheiterten
Abruf ohne Cache gilt fünf Minuten Pause; ein neuer Körper ohne ETag entfernt den alten. (h) Die
AniList-Antwort über 1 MB ist ein klarer Fehler, kein «unreachable». (i) Beim Entfernen eines
Podcast-Ordners behält das zurückbleibende Abo `feed_origin = 'file'` (9.1: die Adresse kam aus
einer Datei; die LAN-Ausnahme gilt ihr nie), die Podcast-Seite erlaubt das Löschen, sobald kein
Ordner mehr dazu gehört (`rootId` fehlt). **Nicht umgesetzt** (als
Restpunkte für später notiert): der Server verweigert das Löschen eines Podcasts, den ein Ordner
noch besitzt, nicht selbst (die Oberfläche blendet den Knopf aus; ein gelöschter Ordner-Podcast
käme beim nächsten Scan wieder, Befund 13); eine Listenänderung am Ordner läuft nicht unter der
Scan-Sperre (ein gleichzeitig laufender Scan könnte Titel mit der alten Liste anlegen, Befund 15,
geringe Wahrscheinlichkeit); der Rückfall einer Datei-Episode auf ihre Enclosure greift nur bei
«Datei nicht gefunden», nicht bei anderen Dateifehlern (Befund 16).

### Schritt 5 — Oberfläche (`feat(web): library families, content and ordered metadata sources per folder`)

**Zwei Bauteile in `web/src/ui`** (je mit Story, Unit-Test, Tastaturtest; Texte nur aus den
Locales, Farben nur aus Tokens):

- **`ProviderList`** («Metadatenquellen», Konzept 7): je Anbieter, den `listMetadataProviders`
  für die Inhaltsart erlaubt, eine Zeile mit Häkchen, Name, Chip («erkennt Titel» am ersten
  angekreuzten, «füllt auf» an den weiteren, «kann nicht erkennen» wenn ein reiner Auffüller
  vorne steht), Hinweisen («kein Schlüssel hinterlegt», «liefert kein Deutsch», «nur Auffüller»)
  und «Nach oben» / «Nach unten»; Pfeiltasten auf einem fokussierten Knopf sortieren ebenfalls,
  der Fokus bleibt nach dem Tausch auf dem gedrückten Knopf (wie `HomeRowsPage`). Ankreuzen behält
  die gezeigte Reihenfolge, Abwählen nimmt den Eintrag aus der Liste. Der Client prüft keine
  Regel (Regel 12): `providerListError` sagt nur vorher, was der Server mit 422 beantworten würde
  (nichts angekreuzt, Auffüller vorne). Eine Inhaltsart mit einer Quelle (Hörbücher, Podcasts) und
  eine Liste ohne Serverantwort (Einrichtungsassistent, keine Sitzung) stehen als Text.
- **`FolderList`** («Ordnerliste», F-13): nummerierte Karten mit Akzentbalken, Kopfzeile
  (Nummer, Inhalt-Chip, Kurzform «TMDB › TVDB», «Entfernen»), Pfadfeld mit `pathAddon`
  (Durchsuchen-Knopf oder die Prüfung des Assistenten), «Inhalt» (nur bei Video) und
  `ProviderList`. «+ Weiteren Ordner hinzufügen» setzt den Fokus ins Pfadfeld der neuen Karte, die
  in einer Video-Bibliothek die andere Inhaltsart vorschlägt; «Entfernen» gibt den Fokus an den
  Hinzufügen-Knopf; die Liste hält ein Minimum (`min`). `folderListError` nennt Überschneidungen
  innerhalb der Liste und Listenfehler vor dem Absenden und sperrt den Knopf solange (ein leerer
  Pfad ist Sache des Pflichtfelds, nicht der Liste); der Server prüft dasselbe noch einmal
  (`root_overlap` mit Index). Eingaben heissen `roots[i].path` wie die
  Vertragsfelder, so landen die Feldfehler des Servers direkt am Feld; Fehler an `.providers` oder
  `.content` zeigt die Karte unter der Liste.

**Seiten:** `LibraryFields` (geteilt mit dem Assistenten) trägt die drei Familien «Video /
Hörbücher / Podcasts» und die Ordnerliste; `libraryRequest` baut `roots[]` aus den Karten; der
Absendeknopf zählt («Bibliothek mit 2 Ordnern hinzufügen», «Bibliothek ohne Ordner hinzufügen»).
`LibrariesPage` lädt `listMetadataProviders` (`metadataProvidersQuery`). `LibraryCard` zeigt bei
einem Ordner die Kurzform und bei Video den Inhalt-Chip (bei Hörbüchern und Podcasts nennt ihn
schon der Art-Chip), bei mehreren «2 Ordner · 1 Filme, 1 Serien» (`rootSummary`).
`LibraryFoldersDialog`: jede Zeile mit Inhalt-Chip und Kurzform, «Ändern» öffnet
`ChangeRootDialog` (Inhalt, `ProviderList`; Hinweis je Wirkung aus 6.3: nur Auffüller,
Erkennerwechsel, Inhaltswechsel mit abgetippter Bestätigung über `ConfirmInputDialog`,
`confirmPath` reist wie beim Entfernen); «Neue Ordner» ist die Ordnerliste mit Minimum 0 und dem
Knopf «3 Ordner hinzufügen» (`LibraryRootsRequest`). `SetupPage`: dieselbe Ordnerliste mit
Präfix `library.roots`, die Pfadprüfung je Karte (`pathCheck` mit Kartenschlüssel), feste
Vorgabeliste ohne Hinweise. `PodcastsPage`: Chip «aus Ordner» und «N lokal» bei `feedOrigin:
file`, «Abo löschen» dort ausgeblendet, `feedUrl` optional. `AdminItemPage`: Zeile
«Metadatenquellen» (Kurzform), Zeile «AniList» mit der Id als Link auf `anilist.co/anime/<id>`
(`FactList` nimmt dafür `ReactNode`-Werte), Panel «Herkunft je Feld» aus `fieldSources`
(«Beschreibung (de) → TMDB», Genres → «Vereinigung aller Quellen»). `packages/api-client/src/index.ts`
exportiert `LibraryKind`, `RootContent`, `MetadataProviderInfo`, `FieldSource`, `LibraryRootUpdate`.

**Locales:** `library.content.*`, `library.provider.*`, `library.providers.*`, `library.roots.*`
(mit Pluralformen `submit`, `addSubmit`), `library.videoHint`, `admin.libraries.rootSummary`,
`admin.libraries.folders.new`, `admin.libraries.folders.change.*`, `admin.podcasts.fromFolder`,
`admin.podcasts.localEpisodes`, `admin.item.facts.providers`, `admin.item.sources.*`,
`format.or`, `format.listSeparator`; `pnpm -C web test locales` grün.

**Tastaturtests (Regel 8):** `admin-libraries.spec.ts` (Tab-Reihenfolge mit Ordnerliste und
zählendem Knopf; neuer Test: Inhalt per Pfeiltaste, Häkchen per Leertaste, Sortieren per
Pfeiltaste auf dem Knopf mit bleibendem Fokus, Auffüller vorne wird gemeldet und sperrt den
Knopf, «+ Weiteren Ordner hinzufügen» per Enter mit Fokus im neuen Pfadfeld, «Entfernen» mit
Fokus zurück auf dem Knopf); `admin-library-folders.spec.ts` (Karte statt Feld im Dialog; neu:
zwei Ordner in einem Absenden, «Ändern» mit Auffüller-Wechsel ohne Bestätigung, Inhaltswechsel mit
Escape und abgetipptem Pfad, zurück); `setup.spec.ts` (Tab-Reihenfolge mit Karte, Inhalt und
Hinzufügen-Knopf; Podcasts ohne Karte); `global-setup.ts` legt die gemischte Bibliothek «Dokus»
mit zwei versteckten Ordnern in **einem** `createLibrary` an (F-13), ohne Medien, damit die
Zählungen der anderen Specs stehen bleiben. Zwei Fallen aus dem ersten Lauf: Playwrights
`getByRole(…, { name })` passt als Teilzeichenkette, «Ordner von Dokus bearbeiten» traf darum
`name: 'OK'` des Ordner-Browsers, und «Weiteren Ordner hinzufügen» / «1 Ordner hinzufügen» treffen
«Ordner hinzufügen»; die Specs nennen diese Knöpfe mit `exact: true`, der zählende Knopf des
Dialogs heisst «1 Ordner hinzufügen».

**Nachbesserung des Layouts (29. Oktober 2026, abends):** Marco fand das Formular «Bibliothek
hinzufügen» mit der ersten Fassung nicht übersichtlich (Zeilen der Quellenliste brachen um, die
Textknöpfe «Nach oben» / «Nach unten» frassen die Breite, drei Hilfstexte je Karte). Geändert:
die Quellenliste zeigt je Zeile Häkchen, Name mit Chip, eine Zeile Hinweis mit Auslassung und
zwei Pfeilknöpfe (nur Symbol, `aria-label` «TMDB nach oben»); «Durchsuchen …» steht neben dem
Pfadfeld (`FolderList` trennt `pathButton` rechts vom Feld und `pathAddon` darunter, das der
Einrichtungsassistent für seine Prüfung braucht); der Pfad bekommt den Platzhalter `/media/Filme`
statt eines Hilfstexts; die Hinweise zu Inhalt und Quellen sind je ein Satz; der Satz unter
«Weiteren Ordner hinzufügen» entfällt (der zählende Knopf sagt es); die Spalte des Formulars ab
1024 px breiter (`minmax(24rem, 2fr)`); der Dialog «Ordner von …» ist `size="wide"`, damit Pfad
und Knöpfe «Ändern» / «Entfernen» in einer Zeile stehen. Belege: `pnpm -C web run lint` ohne
Befund, Vitest **642 Tests in 79 Dateien**, `task ci:e2e -- admin-libraries admin-library-folders
setup admin-folder-browser podcasts` auf `SLOUCHCAT_E2E_PORT=8297` **66 passed (1.7m)**, A-9-Logscan
0 Befunde; die Storybook-Baselines der beiden Bauteile fehlen weiterhin (kein Docker, siehe unten).
Zweiter Befund von Marco im Ordner-Browser: über der obersten Zeile stand eine weisse Linie. Das war
der Fokusring der Zeile darüber: er liegt mit `outline-offset: 2px` ausserhalb der Zeile, die Liste
scrollt (`overflow-y: auto`) und schneidet ihn ab, sichtbar blieb nur das Stück in der Lücke
zwischen zwei Zeilen. `PathList` zeichnet den Ring jetzt nach innen (`outline-offset: -3px`); der
e2e-Helfer für P-15 liest weiterhin die berechnete `outline`. Die Storybook-Baseline von `PathList`
(fokussierte Zeile) ändert sich damit und braucht denselben `task storybook:update`.

**Belege (DoD Schritt 5):**

| Kriterium | Beleg |
|---|---|
| `task web:lint`, `task web:test` grün | `task ci` (29. Oktober 2026, Stand nach dem Review): `ci:web` ESLint, stylelint, `tsc` (beide Projekte), Prettier ohne Befund; Vitest **642 Tests in 79 Dateien** (api-client 4, design-tokens 2), `pnpm -C web test locales` grün |
| `task web:storybook:test` | Baselines der Stories `ProviderList.stories.tsx` (6) und `FolderList.stories.tsx` (4) nachgeholt, im Playwright-Image auf CT 190 (siehe «Nachbesserung des Layouts» oben): 171 passed, 159 bestehende Baselines byteidentisch |
| `task web:e2e` grün, Tastaturtests für beide Bauteile und «Ändern», «Dokus» mit zwei Ordnern in einem Absenden | `task build` und `task ci:e2e` auf `SLOUCHCAT_E2E_PORT=8197`: **448 passed (23.8m)**, A-9-Logscan 65 336 Zeilen, 0 Befunde; die Teilläufe der fünf betroffenen Specs auf 8297 (Chromium und Firefox) gingen voraus |
| Unit-Tests der Bauteile | `src/ui/ProviderList.test.tsx` (4), `src/ui/FolderList.test.tsx` (4), `LibrariesPage.test.tsx`, `LibraryFoldersDialog.test.tsx`, `SetupPage.test.tsx`, `AdminItemPage.test.tsx`, `PodcastsPage.test.tsx` angepasst oder neu |
| `pnpm -C web test locales` grün | 2 Tests grün |
| `grep -rn "'movies'" web/src --include=*.tsx` leer; `'series'` nur als Titelart und Suchfilter | leer; Treffer in `FolderList.tsx` (Inhaltsart), `MaintenancePage.tsx`, `MatchDialog.tsx`, `ItemPage.tsx` (Titelart), `FilterChips.stories.tsx` |

### Schritt 6 — Abnahme, Messung, Doku (`docs(dev,perf): library folders with content and provider lists, acceptance on CT 190`)

**Eingefrorener Stand** `testdata/db/bibliotheken.sql` (Beschreibung in `testdata/db/README.md`):
«Dokus» mit Film- und Serienordner in einem Zug, «Anime» mit TVDB als Erkenner, «Podcasts» mit
einem Abo von Hand, das ein Ordner übernommen hat (eine Episode mit Datei **und** Enclosure), zwei
gematchte Serien mit Herkunftszeilen, ein Titel mit `anilist_id` (per SQL ergänzt, die Testmedien
sind keine Anime). `TestFrozenStatesMigrate` nimmt ihn über das Glob mit,
`TestFrozenBibliothekenStateCoversTheConcept` prüft seinen Inhalt. Der Freeze-Lauf deckte die
Adoptionsreihenfolge in Schritt 3 auf (Korrektur oben).

**Versionsstellen auf 1.3.0:** `deploy/.env.example`, `deploy/compose.yaml`, `deploy/README.md`,
`docs/INSTALLATION.md` (Assistent und Ordner-Abschnitt beschreiben Art, Inhalt, Metadatenquellen
und Podcast-Ordner), `docs/dev/HANDOVER.md`; `docs/ideas/README.md` nennt Idee 01 Teil A als
gebaut.

**Release-Notes-Entwurf 1.3.0** (C-5, der Bruch wörtlich):

- Bibliotheken sind Familien: `LibraryKind` verliert `movies` und `series` und bekommt `video`;
  entfernte Enum-Werte werden nie wiederverwendet. Eine Video-Bibliothek darf Film- und
  Serienordner zugleich tragen.
- Jeder Ordner trägt `content` (`movie`, `series`, `audiobook`, `podcast`) und `providers`, eine
  geordnete Liste aus `tmdb`, `tvdb`, `anilist`, `local`: der erste erkennt, die weiteren füllen
  auf. `LibraryRequest.path` entfällt zugunsten von `roots[]` (Pflicht bei `video` und
  `audiobooks`), `addLibraryRoot` nimmt `LibraryRootsRequest` (eine Liste, alle oder keiner),
  `LibraryRootRequest` hat die Pflichtfelder `content` und `providers`.
- Neu: `updateLibraryRoot` (`PATCH /admin/libraries/{id}/roots/{rootId}`; ein Inhaltswechsel
  verlangt `confirmPath`, 409 `scan_running`), `listMetadataProviders`
  (`GET /admin/metadata/providers`), die Schemata `RootContent`, `LibraryRootsRequest`,
  `LibraryRootUpdate`, `MetadataProviderInfo`, `FieldSource`; `AdminItem` bekommt `providers`,
  `fieldSources`, `anilistId`; `AdminPodcast` bekommt `feedOrigin`, `rootId`,
  `localEpisodeCount`, `feedUrl` wird optional.
- `MetadataProvider` wächst um `anilist` und `local` (`searchMetadata` und `assignMatch` nehmen
  weiter nur `tmdb` und `tvdb`, 422 `provider_not_searchable`); `DuplicateGroup.reason` bekommt
  `file_and_feed`; neue Fehlercodes `content_not_allowed`, `providers_not_allowed`,
  `roots_required`, `root_overlap` (Feldfehler mit Index, auch bei `createLibrary`, `runSetup`
  und `addLibraryRoot` statt `library_path_invalid` als Problemcode).
- Podcast-Bibliotheken nehmen Ordner im Layout von Audiobookshelf an; eine `feedURL` in der
  `metadata.json` wird mitabonniert. AniList ist der dritte Anbieter (ohne Schlüssel,
  `SLOUCHCAT_ANILIST=off` schaltet ihn ab); die Zuordnungsliste von Fribb wird nur zur Laufzeit
  geholt. Migrationen 00023 und 00024; der Server sichert die Datenbank vorher nach
  `/config/backups/`.
- Kein `scoped`-Schema ändert sich: `ItemRef` und `ItemDetail` bleiben, Zuschauer sehen weder
  `anilistId` noch die Herkunft.

**Umstellung auf CT 190 (10.8):** am 29. Oktober 2026, 18:56 Uhr, Image
`ghcr.io/slouchcat/slouchcat:bibliotheken` (212 MB, Version `bibliotheken-af313cc`), auf dem CT aus
der Laufzeitstufe des Dockerfiles gebaut, weil Docker hier nicht erreichbar war; `.env` gesichert
nach `.env.bak-vor-bibliotheken` (vorher `main-9923807`); Sicherung der Datenbank
`pre-migration-bibliotheken-af313cc-20261029T175647.352Z.db`; Migrationen 00023 (1 773 ms), 00024,
00025; `/healthz` 200; Bestand wie in 8.1 vorausgesagt (`docs/perf/bibliotheken.md` 3). **Die
Abnahme selbst** (Zielstruktur anlegen, Mischbibliothek, Scraper-Liste sortieren, Anime-Serien
mit TVDB zuerst, Podcast-Ordner, Inhaltswechsel mit Bestätigung, Bibliotheksrechte eines
Kinderprofils) **macht Marco**; der Erst-Scan der Audio-Ordner ist der Messlauf aus 12.5 und
dauert Stunden.

**Abgenommen von Marco am 29. Oktober 2026** am laufenden CT 190 (Image `bibliotheken-4c6e89e`),
nach zwei Nachbesserungen am Layout (`8c913bf`: Formular und Dialog aufgeräumt; `4c6e89e`:
Fokusring im Ordner-Browser nach innen). **Storybook-Baselines nachgeholt** (Commit
`test(web): add the storybook baselines of the folder and provider lists`): weil Docker auf dem
Entwicklungsrechner in keiner Sitzung dieses Tages erreichbar war (die Gruppe `docker` ist seit dem
18. Oktober eingetragen, die Desktop-Sitzung aber älter), lief der Vergleich auf CT 190 im selben
Image `mcr.microsoft.com/playwright:v1.64.1-noble`: statischer Storybook-Build, Spec, Baselines und
`src/ui/*.tsx` hinüberkopiert, `webServer` auf `http-server` statt `vite preview` (die statischen
Dateien sind dieselben), `playwright test --update-snapshots`: **171 passed (45.8 s)**. Ergebnis:
10 neue PNG (`ui-providerlist--*` 6, `ui-folderlist--*` 4), `ui-pathlist--focused.png` geändert
(Ring innen), die übrigen 159 Baselines **byteidentisch**; das Image auf dem CT rendert also wie
die CI. Offen bleiben die Werte des Erst-Scans der Audio-Ordner für `docs/perf/bibliotheken.md` 3.
Merge auf Marcos Wort durch die Hauptsession.

**Belege (DoD Schritt 6):**

| Kriterium | Beleg |
|---|---|
| `task ci` grün | derselbe Lauf wie in Schritt 5 (Server 32 Pakete `ok` mit `-race`, `golangci-lint` 0, `gen:check` ohne Drift, Web 642 Tests, e2e 448 passed); der Storybook-Screenshot-Vergleich fehlt wie dort |
| Eingefrorener Stand migriert, `foreign_key_check` leer, Inhalt geprüft | `go test ./internal/store/ -run Frozen`: `ok` (14 Stände) |
| Messwerte in `docs/perf/` | `docs/perf/bibliotheken.md` Abschnitt 1 (Scanner), 2 (Anime-Lauf), 3 (CT 190: Umstellung, Migrationen, Konvergenz; der Erst-Scan der Audio-Ordner folgt mit Marcos Abnahme) |

## Benutzerverwaltung: Administrator, Konto, Profil (28. Oktober 2026)

Auf dem Zweig `claude/benutzerverwaltung` umgesetzt, nach dem Konzept
`docs/planning/06-benutzerverwaltung.md`, den Entscheiden in Frage 12 des Entscheidungsprotokolls
und **ADR 0014**. Sieben Commits, einer je Planschritt; vor jedem Abschluss war `task ci` grün.

**Was sich ändert.** Es gibt drei Ebenen statt zweier Kontoarten: **Administrator** (verwaltet
Server, Bibliotheken, Einstellungen, Jobs, Integrationen), **Konto** (verwaltet nur die eigenen
Profile) und **Profil** (schaut). Der Besitzer ist kein eigener Rang, sondern ein Abzeichen am einen
Konto: unlöschbar, nicht degradierbar, und als einziger darf er ernennen und entziehen. Das Wort
«Gast» ist weg — es versprach etwas Kleineres, als es bedeutete.

**Migration 00022** baut `accounts` um: `role` kennt nur noch `'admin'` und `'user'` (Standard
`'user'`, damit ein vergessenes `role` ein harmloses Konto erzeugt), der Besitzer steht in der neuen
Spalte `is_owner` mit Teilindex. Zwei CHECKs halten das Modell: ein Administrator trägt immer
`max_rating = 18` und `all_libraries = 1`, und ein Besitzer ist immer ein Administrator. Die View
`visible_items` wird **wortgleich aus 00010** wiederhergestellt, nicht aus 00007 wie das Konzept
schrieb — 00010 hat sie zuletzt neu geschrieben und die Regel für Extras ergänzt.
`TestFrozenStatesMigrate` fährt die Migration über alle eingefrorenen Stände, `PRAGMA
foreign_key_check` bleibt leer.

**Die Vertragsfassung steigt auf 1.2.0, und die Anhebung ist brechend.** Das gehört wörtlich in die
Release-Notes:

- `Account.role` und `AdminAccount.role` verlieren die Werte `owner` und `guest` und tragen
  `admin` und `user`; entfernte Enum-Werte werden nie wiederverwendet.
- Beide Schemata bekommen das Pflichtfeld `isOwner`.
- `GET /admin/guests` **entfällt**; `listAccounts` ist die einzige Kontoliste und trägt jetzt auch
  die W-8-Grenzen.
- `updateGuest` heisst **`updateAccountAccess`** (`PATCH /admin/accounts/{id}`, Antwort 204 statt
  200), `revokeGuest` heisst **`deleteAccount`** (`DELETE /admin/accounts/{id}`).
- Neu: `setAccountRole` (`PUT /admin/accounts/{id}/role`) mit der **sechsten Sichtbarkeitsstufe
  `owner`**, und die Fehlercodes `owner_required` (403), `owner_protected` (409), `last_admin`
  (409) und `admin_limits_fixed` (409).

**Versionsstellen stehen auf 1.2.0** (`deploy/.env.example`, `deploy/compose.yaml`,
`deploy/README.md`, `docs/INSTALLATION.md`, `docs/dev/HANDOVER.md`). **Marco hat am 28. Oktober 2026
entschieden: 1.2.0 ist richtig.** 1.1.0 war vorbereitet, ist aber nie getaggt worden und wird
übersprungen. Daraus folgt: **die Release-Notes von 1.2.0 tragen beide Brüche**, den von 1.1.0
(`HomeRowKey` verliert `trakt_trending` und `trakt_popular`, bekommt `spotlight` und `released`) und
den dieser Änderung (Rollen-Enum, `GET /admin/guests`, die zwei Umbenennungen). Wird der Bruch von
1.1.0 vergessen, steht er in keinen Notes, weil es die Fassung 1.1.0 nie gegeben hat.

**Was Marco am Bildschirm sieht.** Die Seite «Verwaltung → Konten» ist die eine Kontoliste: Rolle
mit Besitzer-Abzeichen, Altersstufe, Bibliotheken, Profile, letzter Kontakt, Kanäle. Je Zeile
«Zugriff» (nur bei Konten ohne Verwaltung), «Zum Administrator ernennen» bzw. «Rolle entziehen»
(nur beim Besitzer sichtbar) und «Entfernen». Oben der Knopf **«Konto einladen»**: der Dialog
fragt Notiz, Altersfreigabe und Bibliotheken, zeigt danach den Einmal-Link ein einziges Mal und
schliesst mit «Fertig». Unter der Tabelle stehen die Einladungen mit ihrem Zustand und dem
Widerruf. **Die Seite «Zugriff» gibt es nicht mehr** (Nachtrag in ADR 0014, 28. Oktober 2026);
`/admin/access` leitet auf `/admin/accounts` um. Der Client setzt nichts durch: er blendet Knöpfe
aus, der Server entscheidet.

**Eingefrorener Datenbankstand.** `testdata/db/benutzerverwaltung.sql` trägt alle drei Ebenen:
den Besitzer mit zwei Profilen, ein Konto ohne Verwaltung mit eigener Altersstufe und eigenen
W-8-Grenzen, und einen zweiten Administrator, der durch Ernennung auf 18 und alle Bibliotheken
gestiegen ist. `TestFrozenStatesMigrate` nimmt ihn über das Glob mit,
`TestFrozenUserManagementStateCoversTheThreeLevels` prüft seinen Inhalt. Der Name trägt bewusst
keine Meilensteinnummer — die Benutzerverwaltung ist keiner.

**Zwei Befunde, die das Konzept korrigieren.**

1. Die View kommt aus 00010, nicht aus 00007 (oben).
2. Der Riegel `last_admin` ist bei vorhandenem Besitzer **strukturell unerreichbar**: der Besitzer
   ist Administrator und weder löschbar noch degradierbar, also bleibt immer einer übrig. Der
   Riegel bleibt trotzdem, als Wächter für eine Datenbank ohne Besitzerabzeichen, und
   `TestLastAdminGuardWithoutAnOwner` stellt genau diesen Zustand her, damit der Wächter geprüft
   ist statt bloss behauptet.

Stand: 27. Oktober 2026. **M0 bis M11 sind in `main`** (`b91a1d9`), dazu nach 1.0 der Ordner-Browser
(#34, #35), der Explorer-Entscheid (#37, #38) und die parallele CI (#36). **M11 «Spotlight und
Kuratierung» ist als #39 gemergt** (Merge-Commit `7c7f472`, 18 Commits), danach zwei Nachbesserungen am
Protokoll (#40, #41) und fünf Dependabot-Anhebungen der GitHub-Actions (#25, #26, #27, #29, #30). Der
Abschnitt zu M11 steht gleich unten.

**Version 1.1.0 wurde vorbereitet, nie getaggt und am 28. Oktober 2026 übersprungen** (Abschnitt
«Benutzerverwaltung» oben): die Versionsstellen zeigen seither auf 1.2.0. Die vier Betreibertexte zum
Trakt-Schlüssel nennen nicht mehr die zwei entfallenen Reihen, sondern Spotlight. Die Release-Notes
sind der Text der Tag-Beschriftung; den Tag setzt die Hauptsession auf Marcos Wort auf den Stand von
`main`, erst danach baut und veröffentlicht `release.yml` das Image. **Die Anhebung ist brechend**,
und genau das gehört in die Notes von 1.2.0: `HomeRowKey` verliert `trakt_trending` und
`trakt_popular` und bekommt `spotlight` und `released`; entfernte Enum-Werte werden nie
wiederverwendet.

**Falle beim Mergen.** `gh pr merge --auto --merge` merged sofort, wenn auf `main` kein Branch-Schutz
mit Pflicht-Checks liegt — PR #39 ging so vor dem Ende des CI-Laufs hinein (der Lauf war danach grün).
«Allow auto-merge» ist eingeschaltet, ein Ruleset mit Required Checks fehlt. Bis es steht, ist
`--auto` kein Tor, sondern nur ein Knopf.

Älterer Kopf (23. Oktober 2026): **M0 bis M9 sind in `main`** (`https://github.com/SlouchCat/slouchcat`,
Pull Requests #1 bis #6, #9, #10, #11, #14 bis #23; zuletzt der Merge-Commit `f17351b`). Der CI-Lauf auf
`f17351b` ist **grün** (Job `ci` 59.8 min, Job `image` 2.8 min) — der erste Lauf, der alle Korrekturen
aus #18, #20 und #21 zusammen geprüft hat. Marco hat M8 und M9 am 23. Oktober am laufenden Container
abgenommen.

**Version 1.0.0 ist veröffentlicht** (23. Oktober 2026, auf Marcos Wort). M10 ist als #24 gemerged,
dazu die zwei Nachbesserungen am Release-Weg (#31, #32). `main` steht auf `6f78a5c`, der Tag
`v1.0.0` darauf. Das eigentliche Ergebnis des Meilensteins ist der **Abnahmebericht
`docs/dev/ABNAHME-1.0.md`**: je Zeile der Abnahmematrix und je Plan-Kriterium steht dort, womit sie
belegt ist oder welche Abweichung gilt.

Nachgeprüft am veröffentlichten Stand, nicht an der Meldung des Workflows: `ghcr.io/slouchcat/slouchcat`
ist öffentlich und liefert `:1.0.0` und `:latest` für **linux/amd64 und linux/arm64**; ein anonymes
`docker pull` und ein Start daraus ergeben `healthy` nach 1.142 s bei 48.8 MB Leerlaufspeicher; der
Lizenzordner im Image trägt `LICENSE`, `FFMPEG-NOTICE.md`, `FFMPEG-COPYRIGHT` und `FFMPEG-VERSION`.
Das Manifest der Update-Prüfung antwortet unter
`https://github.com/SlouchCat/slouchcat/releases/latest/download/manifest.json` mit Fassung, Adresse
und dem Text aus der Tag-Beschriftung.

**Zwei Fehler im Release-Weg, beide erst beim Veröffentlichen aufgefallen** — er lässt sich nicht
anders prüfen als durch ein Release:

1. `ghcr.io/${{ github.repository }}` behielt das grosse S von `SlouchCat`; Docker-Paketnamen müssen
   klein sein, der Build brach vor dem Hochladen ab. Der erste Tag `v1.0.0` wurde darum gelöscht und
   nach der Korrektur neu gesetzt — veröffentlicht war zu dem Zeitpunkt nichts (#31).
2. Die Release-Notes kamen aus dem Commit statt aus der Tag-Beschriftung: `actions/checkout` schreibt
   `refs/tags/<tag>` direkt auf den Commit, das Beschriftungs-Objekt fehlt im Klon. Die schon
   veröffentlichten Texte sind an Ort und Stelle korrigiert, die Ursache in #32 (dort steht auch,
   dass eine **Organisationsregel** öffentliche Pakete verbieten kann — bis die umgestellt ist, bleibt
   «Public» am Paket ausgegraut).

Die CI läuft seit dem 25. Oktober 2026 in parallelen Jobs statt in einem seriellen (Abschnitt gleich
unten). Die Übergabe an eine neue Hauptsession steht in `docs/dev/HANDOVER.md`.

**Nach 1.0 in Arbeit:** der Ordner-Browser im Bibliotheksformular (Idee 02, beauftragt am
25. Oktober 2026). Die Schritte 1 bis 11 sind als PR #34 (Merge-Commit `b551a63`) in `main`; die
Schritte 12 bis 14 stehen auf dem Zweig `claude/bibliothek-wurzeln`. Der Abschnitt dazu steht gleich
unten.

## Meilenstein M11 – Spotlight und Kuratierung (26. Oktober 2026, Zweig `claude/m11-spotlight-7f52c5`)

Plan: `docs/planning/05-plan-spotlight.md` (Schritte 0 bis 9), Entscheide als Frage 11 in
`docs/planning/04-entscheidungen.md`, ADR `docs/adr/0011-spotlight.md`, Messwerte `docs/perf/M11.md`.
Marco hat die Schritte 0 bis 4 am 26. Oktober 2026 abgenommen und die Schritte 5 bis 9 freigegeben. Nicht
gepusht, kein PR. Die Umsetzung lief mit oh-my-claudecode: Fundament, Vertrag, Reviews und Commits in
der Hauptsitzung, die Hälften je Schritt über `executor`-Agenten auf getrennten Dateien.

### Die Commits

| Schritt | Commit | Inhalt | `task ci` |
|---|---|---|---|
| 0 | `d27bad6` | Frage 11 mit elf Antworten und fünf Folgeentscheiden, ADR 0011, Hinweis in ADR 0008; Anker des Plans von `2ca2282` auf `b87ac59` nachgezogen (69 Zeilenangaben geprüft), Migrationsnummer 00021 | grün (428) |
| 1 | `327b7cd` | Migration 00021 (`home_rows` neu, `spotlight_config/entries/overrides`, Übergang der Trending-Zeilen, `trakt_lists` weg, Index `items_released`), Vertrag 1.1.0 (`HomeRowKey`, `heroRow`, `hasTrailer`, `note` 280, `TraktStatus`), 47 Dateien | grün (428) |
| 2 | `1ee7493` | sieben Listenarten mit Pfadtabelle, Benutzerliste per Adresse mit Nachfilter, Watchlist abgelehnt; Overrides mit der Ordnungsregel (dedup, einfügen, schneiden), `min_hits` vor dem Schnitt, kein Abfragefenster | grün (428) |
| 3 | `f42670a` | Reihe «Kürzlich veröffentlicht» (12 Monate, Serien über die neueste sichtbare Folge) | grün (428) |
| 4 | `1143e0c` | fünf Admin-Operationen, `HomePage.heroRow`, `FirstHero`, Prepaint nur zuoberst, `hasTrailer` in zwei Reihen | 427 + Flake-Rerun |
| 5 | `1f684f3` | Admin-Seite `/admin/spotlight` nach Mockup H, Symbol, Tastatur-Spec | grün (430) |
| 5b | `fb6b5a1` | Admin-Bildroute `getAdminItemImage`, `posterUrl`, Picks-Seite nach Mockup I | grün (430) |
| 6 | `c84d242` | Seite «Startseite» ohne Trakt-Block, Mock mit den S-2-Listen | grün (430) |
| Fix | `4638000` | manueller Spotlight-Abruf mit Priorität 7, wartender Auftrag wird angehoben (eigener Commit, Entscheid vom 26.10.) | grün (430) |
| 7a | `04e6ed6` | Startseite liest `heroRow`, Band an seiner Stelle | grün (434) |
| 7b | `c03d050` | gerahmtes Band mit Posterleiste, fünf Storybook-Baselines; Revert-Probe grün | grün (438) |
| 8 | `176cd1b` | Trailer-Knopf an der Bühne | grün (440) |
| 9 | `926101f`, `ba236d4` | Doku, Belege, Messwerte | grün (440) |
| Folge | `3a4b4c9` | ohne Bühne: `Link`-Preload des ersten Posters, `fetchpriority="high"` (Entscheid vom 26.10.) | grün (440) |
| Folge | `db9d364` | ohne Bühne: Prepaint der ersten sechs Poster im Shell (`#poster-prepaint`), Ablösung nach dem ersten gezeichneten Poster, Deckungstest in e2e (Entscheid vom 26.10.) | grün (440) |

### Abnahmezeilen (Spec-IDs und Plan-Kriterien)

| Zeile | Stand | Beleg |
|---|---|---|
| E-1 Karussell zuoberst | **Abweichung, entschieden (Frage 11, S-1):** die Bühne ist `spotlight` und steht an ihrer gespeicherten Stelle; Cat's Empfehlungen ist Posterzeile | `go test ./internal/discover -run 'HeroRow|FirstHero'`, `web/e2e/home.spec.ts` («spotlight on a later position», «no stage») |
| E-2 Cat's Empfehlungen handgepflegt | PASS, inhaltlich unverändert; Admin-Seite nach Mockup I mit Nr., Poster, Hinweiszeile | `web/e2e/admin-picks.spec.ts`, `PicksPage.test.tsx` |
| E-7 Trakt-Reihen | **Abweichung, entschieden (S-2, S-3):** eine wählbare Liste statt zwei feste; Anzahl 5–20, Mindesttreffer 0–10, Intervall 6–48 h | `go test ./internal/trakt` (Pfad je Listenart), `go test ./internal/admin -run Spotlight`, `web/e2e/admin-spotlight.spec.ts` |
| E-9 höchstens acht Reihen, Reihenfolge vom Hauptbenutzer | PASS wörtlich; Startwert `spotlight, picks, continue, recent, released, watchlist, collections, genres` | `TestHomeRowKeysAgree`, `TestFrozenStatesMigrate` (M1a–M10), `TestContractHomeRows` |
| I-7 nur Server-Schlüssel, nichts gesendet | PASS; Watchlist-Adressen 422; `list_url` nie im Log (`listurl` in der Redaction-Liste) | `TestContractNoTraktPerProfile`, `TestSpotlightUserListSecrets`, `TestFetchUserListErrorsHideAddress` |
| W-10 Trailer von der Detailseite | **Erweiterung (Frage 11):** zusätzlich an der Bühne, nur bei `hasTrailer`; offline nicht ausgeblendet (offener Punkt) | `web/e2e/home.spec.ts` («the trailer button on the stage») |
| A-2 Verwaltung an einem Ort | PASS: Karte und Navigationseintrag «Spotlight» in der Gruppe Kuratierung | `web/e2e/admin-home.spec.ts` (17 Karten) |
| C-5 Vertrag ehrlich | PASS: Fassung 1.1.0, Enum getauscht, sechs neue Operationen, jede mit `x-visibility` und Registry-Eintrag | `TestContractCoversEveryOperation`, `TestEveryRouteHasVisibility`, `TestBinaryRoutesMatchContract` |
| K-3 Sichtbarkeit je Profil | PASS: Spotlight und «Kürzlich veröffentlicht» über `visible_items`, Admin-Zahlen systemweit | `go test ./internal/store -run Scoped`, `TestSpotlightRowIntersection`, `TestReleasedSeriesWithInvisibleNewestEpisode` |
| P-10 LCP < 2.5 s | **Mit Bühne PASS: 1.652 s** (M10: 1.802 s). **Ohne Bühne PASS: 2.328 s** nach den zwei Folge-Commits (`3a4b4c9` Preload: 4.031 s, `db9d364` Prepaint: 2.328 s; vorher 4.101 s). Abstand zur Grenze 172 ms, CLS 0 | `docs/perf/M11.md` 3a–3d |
| P-11 Startseiten-API < 300 ms p95 | PASS unter Last: 232.7 ms auf `m11-s6` mit gefüllter Liste (CT 190 während des `segments.detect`-Nachlaufs, Last 17 auf 2 vCPU; M10 auf ruhigem Server 105.4 ms); Lauf auf ruhigem Server offen | `docs/perf/M11.md` 1 und 2 |

### Planabweichungen und Befunde

- `POST /admin/trakt/refresh` blieb bis Schritt 4 im Vertrag (sonst zwischen 1 und 4 kein Endpunkt für
  Knopf und drei Specs); die fünf Operationen kamen in Schritt 4 (strict server braucht Handler).
- sqlc parst keine Window-Funktion: die Migration zählt den Rang korreliert.
- Die Minutensperre von `refreshSpotlight` trifft die e2e-Suite (ein Server für alle Worker): der Helfer
  wartet bei 429, der Knopftest akzeptiert 202 oder 429.
- `itemsaccess` verbietet Titel-SQL auch in `discover_test.go`: Fixture-Helfer liegen in
  `visibility/vistest`. `task server:gen:check` diffs gegen den Index: vor `task ci` alles stagen.
- **Produktfehler, behoben (`4638000`):** der manuelle Spotlight-Abruf reihte mit Priorität 2 ein und wartete
  auf CT 190 hinter 1683 `segments.detect`-Aufträgen (Tage). Jetzt Priorität 7 und Anheben des wartenden
  Auftrags; nächtlicher Lauf unverändert; ADR 0002 ergänzt.
- Der Storybook-Gate hat den dritten Knopf am Band nicht erkannt (dunkler Knopf auf dunklem Backdrop
  unter der Pixelschwelle); die Baselines mussten mit `--update-snapshots=all` neu geschrieben werden.
- Lighthouse-Methode: seit dem Gerätecookie braucht die `Cookie`-Kopfzeile beide Cookies, und
  `--browse-roots` muss die Bibliothek umfassen (`docs/perf/M11.md` 3). Beides steht seit dem
  27. Oktober 2026 auch als datierter Nachtrag in `docs/perf/M10.md` Abschnitt 8, wo die Messanleitung
  steht, die man beim nächsten Mal zuerst aufschlägt.
- Kein Select-Bauteil in `web/src/ui`: die Auswahlfelder der Spotlight-Seite sind `RadioGroup`s.

### Offen

- P-10 ohne Bühne: erfüllt (2.328 s), aber nur 172 ms unter der Grenze; `uses-responsive-images`
  (w400-Poster für 136 px breite Karten, 280 KiB) ist der nächste Hebel, falls der Abstand nicht reicht.
- P-11 auf ruhigem Server (CT 190 arbeitet den `segments.detect`-Nachlauf ab) und der Vergleichslauf auf
  `m11-s2`; `GET /` (LCP-Pfad) ist über die Lighthouse-Läufe mit abgedeckt.
- Mockup-I-Abnahme am laufenden Container (Image `m11-s8` liegt auf CT 190).
- Trailer-Knopf an der Bühne offline ausblenden wie auf der Detailseite (Folge-Commit).
- Ausstiegsklausel D3 → D1 nach der Messung des `EXISTS` auf ruhigem Server.
- Release-Notes für die brechende Vertragsänderung 1.1.0 beim nächsten Tag.

CT 190 stand vor M11 auf `ci-parallel` (`v1.0.0-46-gb87ac59`); Sicherungen `.env.bak-vor-m11-s2` und
`/config/backups/pre-migration-v1.0.0-49-g1ee7493-20261025T232327.523Z.db`. Migration 00021 ist dort
gelaufen; ein Rückweg führt über die Datenbanksicherung (nur vorwärts, Regel 5).

### Formell abgeschlossen (27. Oktober 2026)

Die zwei Punkte, die nach dem Merge von #39 und der Freigabe von 1.1.0 offen geblieben sind, sind
erledigt:

- **`testdata/db/M11.sql` liegt vor** (Regel 5 und `testdata/db/README.md`). Erzeugt wie die früheren
  Stände mit `slouchcat dump` gegen einen frischen Server: Assistent mit `frozen@example.test` und der
  Filmbibliothek auf `testdata/media/Movies` ohne TMDB-Schlüssel, dazu die Tabellen der Migration
  00021 — `spotlight_config` abseits der Vorgaben, fünf `spotlight_entries` aus einem echten Abruf
  gegen einen lokalen Trakt-Mock (drei davon mit Bibliothekstreffer über die `{tmdb-NNNN}`-Ordner der
  Testmedien), drei `spotlight_overrides` in allen drei Formen und die acht `home_rows` in geänderter
  Reihenfolge.
  `TestFrozenStatesMigrate` nimmt den Stand über seinen Glob auf; `TestFrozenM11StateCoversM11Data`
  hält die neuen Tabellen abgedeckt.
- **Die zwei Methodenbefunde zur LCP-Messung stehen jetzt dort, wo man sie sucht**: als datierter
  Nachtrag in `docs/perf/M10.md` Abschnitt 8 (beide Cookies, `--browse-roots` über der Bibliothek).
  Die Messwerte von M10 sind unverändert; nachgetragen ist nur die Anleitung.

## Nach 1.0: die CI läuft in parallelen Jobs (25. Oktober 2026)

Der Workflow hatte einen einzigen Job, der `task ci` am Stück ausführte, und brauchte dafür **56
Minuten 52 Sekunden** (Run 40207488836 auf `b551a63`). Jeder Pull Request wartete also knapp eine
Stunde auf sein erstes Urteil, und ein Tippfehler im ESLint-Lauf zeigte sich erst, wenn die
Go-Tests durch waren.

Geprüft wird unverändert dasselbe. Es läuft nur nebeneinander: ein Job für die Server-Codegeneratoren
und -Linter, eine Matrix für die Go-Testgruppen, ein Job für die Web-Seite samt Storybook, ein Job,
der das Binary einmal baut, sechs Shards der Playwright-Suite, der unveränderte `image`-Job, und
zuletzt ein Gate-Job, der auf alle wartet. **Der Lauf dauert damit 11 Minuten 27 Sekunden** (Run
40223187251), also ein Fünftel von vorher.

**Für den Alltag ändert sich nichts.** `task ci` bleibt der eine Befehl, der lokal alles baut und
prüft (Plan-Abschnitt 4). Er ruft dieselben Aufgaben auf, die die Jobs aufrufen — `ci:server`,
`ci:web`, `ci:e2e` und `build` —, nur nacheinander. Eine neue Prüfung kommt in eine dieser drei
Aufgaben, nicht in den Workflow; CI ruft nie etwas auf, das es als Aufgabe nicht gibt.

**Der Statusprüfname bleibt `ci / ci`**, weil der Gate-Job weiterhin `ci` heisst. Auf `main` ist
derzeit weder ein Branch-Schutz noch ein Ruleset gesetzt, der Name ist also Konvention; wird der
Gate-Job je umbenannt, muss die Merge-Bedingung mit umbenannt werden.

Begründung und Gegenleistung stehen im ADR `docs/adr/0013-ci-parallele-jobs.md`, die Zahlen je Job
in `docs/perf/ci.md`.

**Nebenbefund, der die App betrifft.** Das Sharden liess `web/e2e/maintenance.spec.ts` zum ersten
Mal in Firefox durch seinen Entfernen-Zweig laufen — bis dahin hatte Chromium die kaputte Datei
immer schon entfernt, und Firefox nahm den kurzen Pfad. In Firefox fiel der Test am sichtbaren
Fokus: «Entfernen» in einem Bestätigungsdialog hatte dort **keinen Fokusring**, auch in der
ausgelieferten Fassung (harte Regel 8). Ursache ist `:focus-visible`, das Firefox einem aus dem Code
heraus fokussierten Knopf nicht gibt; react-aria setzt für denselben Fall `data-focus-visible`, und
acht andere Komponenten hörten längst darauf. Der Knopf tut es jetzt auch.

## Nach 1.0: Ordner-Browser im Bibliotheksformular (Idee 02, 25. Oktober 2026)

Marco hat die Umsetzung am 25. Oktober 2026 beauftragt (Eintrag im Entscheidungsprotokoll,
Issue #33). Die **Schritte 1 bis 11** aus Abschnitt 10 des Konzepts `docs/ideas/02-ordner-browser.md`
sind als PR #34 in `main`. Die **Schritte 12 bis 14** (mehrere Ordner je Bibliothek, Löschweg,
Bibliothek ohne Ordner) stehen auf `claude/bibliothek-wurzeln`; ihr eigener Abschnitt folgt weiter
unten.

**Was es jetzt gibt.** Neben dem Ordnerfeld der Seite «Bibliotheken» steht «Durchsuchen …». Der
Dialog zeigt die freigegebenen Wurzeln, steigt mit Enter ab, geht mit der Rücktaste hinauf und
schreibt den Pfad mit «Übernehmen» ins Feld. Jede Zeile trägt bei Bedarf «Gehört zu Bibliothek X»
oder «Verknüpfung, wird nicht durchsucht»; die Kopfzeile nennt Dateisystem, Überwachungsart und die
Warnung für Netzfreigaben des aktuellen Verzeichnisses. Der Einrichtungsassistent bekommt kein
Blättern, sondern die konfigurierten Wurzeln als anklickbare Vorschläge.

**Was sich für den Betrieb ändert.** `SLOUCHCAT_BROWSE_ROOTS` nennt die Ordner, die der Browser
auflisten darf **und** unter denen eine neue Bibliothek liegen muss. Die Vorgabe ist `/media`, die
Regel greift also vom ersten Start an; wer seine Medien anderswo hat, muss die Variable setzen,
bevor er eine Bibliothek dort anlegen kann — auch im Einrichtungsassistenten, der dann
`not_browsable` mit dem Namen der Variablen antwortet. Nur eine **ausdrücklich leere** Variable
schaltet die Regel ab, und dann warnt der Start. Bestehende Bibliothekswurzeln behalten
Bestandsschutz (Pfadgleichheit, nie ein Präfix). Begründung und verworfene Alternativen stehen in
ADR `docs/adr/0012-browsbare-wurzeln.md`.

**Belege je Schritt** (alle lokal gelaufen):

| Schritt | Beleg |
|---|---|
| 1 `paths.ReadDirNames`, `paths.LstatAll`, `paths.FSTypeAt` | `go test ./internal/paths/`, `GOOS=darwin go build ./...` |
| 2 `SLOUCHCAT_BROWSE_ROOTS` | `go test ./internal/config/` |
| 3 `Service.ValidateNewRoot` (E14) | `go test ./internal/library/ ./internal/admin/`; Pfad ausserhalb und `<wurzel>/ablage -> /config` ergeben 422, `checkSetupPath` antwortet `not_browsable` ohne `os.Stat` |
| 4 geteilte Pfadregeln | `go tool golangci-lint run ./...`; die `depguard`-Regel `browse` weist einen Import von `store/systemq` und `transcode` zurück |
| 5 Paket `browse` | `go test -race ./internal/browse/`: Blättern über 300 Ordner, `@eaDir` gefiltert, Symlink sichtbar und nicht betretbar (auch einer, der innerhalb der Wurzel bleibt), eine Wurzel, die über einen Symlink hinausführt, wird abgelehnt, blockierende Dateisystem-Schnittstelle ergibt 503 und danach `browse_busy`, ein zurückgekehrter Aufruf zählt nicht als verlorener Platz, eine Seite kostet eine Namensliste (`paths.ReadDirNames`) plus ein `lstat` je angezeigter Zeile |
| 6 Vertrag | `task gen:check`, `task server:ci` |
| 7 Handler und Drosseln | `go test ./internal/api/ ./internal/admin/`: gleicher Körper für unbekannte Wurzel und fehlenden Pfad, 403 nur für Sitzung und CSRF, `Cache-Control: no-store`, zehn Wurzellisten lassen `POST /setup` durch |
| 8 `PathList`, `FormDialog` | `task web:lint`, `task web:test`, `task web:storybook:test` |
| 9 Dialog und Vorschläge | `task web:lint`, `task web:test` |
| 10 Tastaturtest | `task web:e2e` (`web/e2e/admin-folder-browser.spec.ts`) |
| 11 Doku und ADR | `task ci` |

**Review vor dem Pull Request** (zwei getrennte Durchgänge, Sicherheit und Code): 0 kritische, 0
hohe Sicherheitsfunde; behoben wurden ein Zähler, der jede abgebrochene Anfrage als verlorenen
Semaphorplatz zählte (das Dashboard hätte den Browser nach 16 Klicks dauerhaft als tot gemeldet),
ein `stat` je Verzeichniseintrag statt je angezeigter Zeile, Enter, das nach der ersten markierten
Zeile nicht mehr abstieg (`selectionBehavior`), veraltete Hinweise und Pfade beim Wechsel des
Ordners, der Wurzelpfad im Fehlerring, die fehlende Startwarnung bei leerer Wurzelliste und der
Bestandsschutz einer über einen Symlink erreichten Bibliothekswurzel.

**Nicht abgedeckt:** die Schritte 12 bis 14; ein echtes Netzlaufwerk, das mitten in einer
Auflistung hängen bleibt (im Test steht dafür eine blockierende Dateisystem-Schnittstelle); ein
Ordner mit 50 000 Einträgen am echten NAS; und die Sicht am Handy, die Marco selbst prüft. Die
Zusage «vor der Ablehnung eines Pfads ausserhalb der Wurzeln kein `os.Stat`» ist in
`internal/library` nur indirekt belegt (eine Datei ausserhalb ergibt `not_browsable` statt
`not_directory`), nicht mit einem Zähler in einer eingeschleusten Schnittstelle.
`BrowseRoots` liest je Seite die Bibliotheken aus der Datenbank — bewusst in Kauf genommen, weil
die Abfrage auf dem Leser-Pool läuft und das Dashboard häufiger abfragt.

## Nach 1.0: mehrere Ordner je Bibliothek (Idee 02, Schritte 12 bis 14, 25. Oktober 2026)

Auf `claude/bibliothek-wurzeln`, aufbauend auf PR #34. Marco hat am 25. Oktober 2026 die Bilder
seiner Emby-Installation gezeigt und drei Entscheide gefällt, die im Konzept als **E16 bis E18**
stehen: die Ordnerliste zieht von der Bibliothekskarte in einen eigenen Dialog «Ordner von X»
(E16), die abgetippte Bestätigung beim Entfernen **bleibt** (E17, E12 unverändert), und der
Ordner-Dialog bekommt die Emby-Form mit dem Pfadfeld oben und «OK» unten (E18).

**Was es jetzt gibt.** Die Bibliothekskarte nennt den Pfad, solange es einen Ordner gibt, und sonst
nur die Zahl («2 Ordner»). Der Knopf «Ordner» öffnet die Liste; je Zeile steht «Entfernen», darunter
«Ordner hinzufügen» mit demselben Browser-Dialog. Das Entfernen verlangt den abgetippten Pfad und
sagt im Text, was wirklich geschieht: Die Titel werden **weich** gelöscht und behalten Fortschritt,
Merkliste und Picks; ein Titel mit einer Datei in einem anderen Ordner derselben Bibliothek bleibt
sichtbar; wirklich weg sind die Offline-Downloads; eine laufende Wiedergabe bricht ab; die
Umsetzungstabelle von Radarr und Sonarr zeigt danach ins Leere; derselbe Ordner binnen 30 Tagen
wieder angelegt holt Titel mit Provider-Id samt Benutzerdaten zurück; und ein Ordner ausserhalb von
`SLOUCHCAT_BROWSE_ROOTS` lässt sich ohne Konfigurationsänderung nicht wieder hinzufügen.

**Der Löschweg** läuft unter der Scan-Sperre der Bibliothek und in **einer** Transaktion, in dieser
Reihenfolge: Titel der Wurzel ohne Datei unter einer anderen weich löschen (mit `audiobook`, das
`SoftDeleteItemWithoutFiles` nicht führt), dann leere Staffeln und Serien, dann die Downloads der
**überlebenden** Titel auf eine verbleibende Datei umhängen, dann die Wurzelzeile löschen; danach
Watcher beenden, `pathPending`, `orphans` und den Anteil an einem eingereihten `scan.path`-Auftrag
verwerfen. Die Reihenfolge ist Pflicht: `media_files.root_id` und `downloads.media_file_id` tragen
`ON DELETE CASCADE`, und `SoftDeleteItemsMissingSince` sieht nur Titel, die noch eine Datei haben.
Ein laufender Scan ergibt 409 `scan_running`, ein falscher `confirmPath` 422 `confirm_mismatch`.

**Bibliothek ohne Ordner** (E13): Sie bleibt mit ihren Einstellungen bestehen, queued aber keinen
Scan mehr und meldet deshalb auch kein `done` mit null Dateien; der Knopf «Erneut scannen» ist dort
abgeschaltet, und die Karte bekommt einen eigenen Satz statt `admin.libraries.noRoots`, der Titel aus
abonnierten Feeds verspricht.

Eine Audit-Tabelle gibt es nicht, darum schreibt das Entfernen eine Zeile auf `Warn` (Bibliothek,
Ordner, Zahl der gelöschten Titel und Dateien) und meldet über `notify`, wie es der Verlustschutz für
`root_missing` tut.

**Belege je Schritt** (alle lokal gelaufen):

| Schritt | Beleg |
|---|---|
| 12 `addLibraryRoot`, `removeLibraryRoot` | `task server:ci`; `go test ./internal/library/`: nach `removeLibraryRoot` kein Titel mit `deleted_at IS NULL` und null Dateien, ein Titel mit Datei unter einer zweiten Wurzel bleibt verfügbar **und behält seinen Download** (ohne Tombstone), ein Titel, der geht, nimmt seinen Download samt Tombstone mit, Hörbücher gehen mit, falscher `confirmPath` ergibt `ErrConfirmMismatch`, laufender Scan `ErrScanRunning`; `go test ./internal/api/`: 201, 200, 404, 409 `scan_running`, 422 `confirm_mismatch` |
| 13 Oberfläche | `task web:lint`, `task web:test` (`LibraryFoldersDialog.test.tsx`), `task storybook:test` (neue Story `TypedConfirmation`) |
| 13a Emby-Form des Dialogs (E18) | `task web:lint`, `task web:test` (`PathBrowserDialog.test.tsx`), `task web:e2e` (`admin-folder-browser.spec.ts`: Rücktaste im Pfadfeld blättert nicht hinauf) |
| 14 Bibliothek ohne Ordner | `go test ./internal/library/` (kein Scan-Auftrag, Zustand unverändert), `task web:e2e` |
| Tastaturtest (harte Regel 8) | `task web:e2e` (`web/e2e/admin-library-folders.spec.ts`) |

**Nicht abgedeckt:** `task server:vuln` meldet auf dieser Maschine GO-2026-6809 (`crypto/x509`,
behoben in go1.27.3) — lokal ist go1.27.2 installiert, `.tool-versions` pinnt 1.27.3; in CI ist der
Befund damit weg, auf dieser Maschine braucht es den Werkzeugwechsel, den Marco selbst macht. Der
Löschweg ist im e2e-Lauf nur an leeren Ordnern geprüft (Titel, Downloads und Tombstones decken die
Go-Tests ab, nicht der Browser). Die Zahl im Bestätigungstext ist die **Obergrenze** (Titel mit einer
Datei in diesem Ordner); wie viele davon eine Datei anderswo haben, zählt der Server erst beim
Entfernen. Und die Sicht am Handy prüft Marco selbst.

## Meilenstein M10 – Härtung und Release 1.0

Vorab geklärt mit Marco (23. Oktober 2026, Entscheidungsprotokoll): Er führt die offenen Prüfungen an
echten Geräten **nicht** durch («Wird schon funktionieren. Werde bei der nächsten Version noch
Änderungen vornehmen.»); die HDR-Referenzbilder aller vier Ketten hat er angesehen und freigegeben
(P-6 a); arm64 bleibt mangels Gerät nur unter Emulation geprüft; Messungen auf dem Referenz-NAS
CT 190 sind freigegeben.

**Das Ergebnis dieses Meilensteins ist der Abnahmebericht `docs/dev/ABNAHME-1.0.md`.** Er führt jede
der 64 Abnahmezeilen und jedes der 16 Plan-Kriterien einzeln auf — mit dem Beleg oder der geltenden
Abweichung. Die acht Abweichungen stehen dort gesammelt in einer eigenen Tabelle, damit keine in
einer Zeile untergeht; zwei davon (keine weiteren Gerätetests, arm64 nur emuliert) sind am
23. Oktober neu dazugekommen und seither ausdrücklich in der DoD von M10 genannt.

### Die acht offenen Punkte, mit denen M10 angetreten ist

1. **Formularfehler blieben nach der Korrektur stehen** — der sichtbarste Mangel, gefunden bei Marcos
   Abnahme. Zwei Ursachen: react-aria zeigt einen Server-Fehler wieder, sobald sich die Identität von
   `validationErrors` ändert, und jede Seite baut dieses Objekt bei jedem Rendern neu aus dem Fehler
   der Mutation — die Meldung kam also einen Rendervorgang nach dem Verschwinden zurück. Und
   react-aria lässt sie nur beim nativen `change` los, das ein Textfeld erst beim Verlassen auslöst.
   Neu ist `web/src/ui/Form` das Formular der App: Es reicht react-aria dasselbe Objekt, solange der
   Inhalt gleich ist, und nimmt ein Feld heraus, sobald dieses Feld eine Änderung meldet. Die Marken
   gehören zu der Antwort, unter der sie entstanden sind (Runden), damit die nächste Antwort immer
   wieder für jedes Feld spricht — auch wenn der Server sich wörtlich wiederholt. Alle 24 Formulare
   holen `Form` jetzt aus `@/ui/aria`; `no-restricted-imports` hält das schlichte react-aria-`Form`
   aus den Features heraus.
2. **Go-Testsuite parallelisiert.** `internal/api` war der lange Pol: 579 s von 9 min 41 s der ganzen
   Suite auf dem Entwicklungsrechner. Die Fixtures waren schon unabhängig (eigene SQLite-Datei je
   Test), nur lief nichts nebeneinander. Details und Messwerte unten.
3. **Leerlaufspeicher auf CT 190 nachgemessen** — die 80-MB-Schranke war nie auf der Hardware
   geprüft, für die sie gedacht ist (`docs/perf/M10.md` 1).
4. **arm64-Schwelle nachgeführt** von 120 auf 180 MB, mit fünf eigenen Messungen dahinter
   (`docs/perf/M10.md` 6).
5. **Das Pfad-Umsetzungsformular zieht nach**, wenn ein zweiter Admin dieselbe Integration ändert:
   ohne eigene Eingaben folgt es stillschweigend, mit eigenen Zeilen behält es sie, sagt Bescheid und
   bietet an, die fremde Fassung zu übernehmen.
6. **Verdichtung alter `progress_events`** (Plan 3.2, 90 Tage) gebaut — siehe unten.
7. **Release-Manifest wird veröffentlicht.** `.github/workflows/release.yml` läuft nur auf einen Tag
   `vX.Y.Z`: Image für amd64 und arm64 nach ghcr.io, das Manifest, das die Update-Prüfung liest, und
   das Release mit dem ffmpeg-Quellcode-Angebot. Bis jemand taggt, wird nichts veröffentlicht.
   `compose.yaml` nagelt die Fassung über `SLOUCHCAT_VERSION` fest.
8. **O-6 als deklarierte Abweichung geführt** — namentlich in der Abweichungstabelle des
   Abnahmeberichts (B-1) und in den Zeilen O-6 und P-9.

### Die fünf Plan-Schritte

1. **Fremd-Client-Test (P-16, zweite Hälfte von C-5).** `server/cmd/apicheck` ist ein Client, der den
   Server **nur** über `api/openapi.yaml` kennt: Eine depguard-Regel verbietet ihm jeden Import aus
   `internal/`, vor jedem Aufruf schlägt er Pfad und Methode im Vertrag nach, und ein Aufruf, den der
   Vertrag nicht beschreibt, lässt den Lauf scheitern (gegengeprobt mit `/wishes`). Er richtet seine
   Installation über `/setup` selbst ein und spielt die achtzehn Zuschauerfunktionen durch.
   `task apicheck`: **18 von 18 ok**, 85 Aufrufe in 3 s. Nicht Teil von `task ci` — die CI läuft
   ohnehin eine Stunde, und das hier ist ein Abnahmelauf, keine Regressionsschranke.
2. **Leistung auf dem Referenz-NAS und arm64** — `docs/perf/M10.md` Abschnitte 1 bis 6.
3. **Migrationstest aller DB-Stände M1a → 1.0.** `testdata/db/M10.sql` ist der eingefrorene Stand von
   1.0; er trägt die Wiedergabe-Geschichte in beiden Formen (eine rohe Zeile, ein verdichteter Tag,
   vom Server selbst verdichtet). `TestFrozenStatesMigrate` spielt elf Stände ein und migriert sie
   auf das 1.0-Schema.
4. **Sicherheitsreview und Installationsanleitung** — unten.
5. **Tag `v1.0.0`** — nicht in diesem Meilenstein. Den setzt die Hauptsession auf Marcos
   ausdrückliches Wort.

### Sicherheitsreview (Schritt 4)

Vollständig in `docs/dev/SICHERHEITSREVIEW-1.0.md`, geprüft wurde der ganze Baum gegen das
Bedrohungsmodell aus Plan 3.8. **Kritisch 0, hoch 0, mittel 2, niedrig 8, Hinweis 11**; kein
Geheimnis im Repository oder in der Historie. Alle neun geprüften Bereiche halten — darunter
maschinell: alle 152 Operationen tragen `x-visibility`, alle 13 mit `ItemRef` in der Antwort sind
`scoped`, und die Importeure von `store/systemq` sind genau die depguard-Liste.

Vor dem Tag behoben: **M-1** (`SLOUCHCAT_TRUSTED_PROXIES=private` vertraut jedem Gerät im Heimnetz
und macht mit offenem Port 8096 die Bremse der Anmeldeversuche wirkungslos — der Server warnt jetzt
beim Start, und `.env.example`, die Installationsanleitung und der Kopfkommentar der `compose.yaml`
empfehlen das Docker-Netz von Caddy als CIDR), **M-2** und **N-8** (alle fremden Actions auf
Commit-SHA gepinnt, `.github/dependabot.yml`, Provenance und SBOM am Release-Image), **N-3**
(`golang 1.27.3`) und **H-7**: Der temporäre Spike-Endpunkt `/spike/{variant}` aus M1a — mit
`Access-Control-Allow-Origin: *` — war immer noch da und wäre mit dem öffentlichen 1.0 ausgeliefert
worden. Er ist samt `SLOUCHCAT_SPIKE_DIR` und dem Generatorskript entfernt; das war ohnehin die seit
M1b offene Nacharbeit.

### Installationsanleitung

`docs/INSTALLATION.md`: für jemanden, der Slouchcat zu Hause betreiben will und kein Entwickler ist.
Von den Ordnern über `.env`, den ersten Start und den Assistenten bis HTTPS, Sicherung und
Aktualisieren — mit einem eigenen Abschnitt «Was nicht geprüft ist», damit niemand die Lücken erst im
Betrieb findet.

### Ein Befund, den niemand gesucht hat

Die Startseite war langsamer geworden, ohne dass es auffiel: gemessener LCP **2.702 s** statt unter
2.5 s (P-10). Die Ursache war nicht die gewachsene Seite. Die Hülle verzögert das Startprogramm
absichtlich, bis das Hero-Bild gezeichnet ist; der Bündler erzeugt seit einer Weile aber **zwei**
Modul-Skripte, und die Regex in `deferStartScript()` traf nur das erste. Verzögert wurde das
1-KiB-Laufzeit-Stück, der Einstiegspunkt mit 152 KiB stand wieder eifrig im Kopf. Gemeldet hat es
nichts — der Plugin warf nur, wenn er gar kein Tag fand. Nach der Korrektur (alle Modul-Skripte in
ihrer Reihenfolge, plus eine Schranke, die genau diesen Fall zum Build-Fehler macht): **1.802 s**,
derselbe Wert wie in M1a, obwohl die Seite inzwischen ein Karussell und sieben Reihen trägt.
Messung in `docs/perf/M10.md` Abschnitt 8.

### Belege (DoD)

| Prüfung | Befund |
|---|---|
| Abnahmebericht | `docs/dev/ABNAHME-1.0.md`: 64 Matrixzeilen und 16 Plan-Kriterien einzeln mit Beleg oder benannter Abweichung |
| Fremd-Client (P-16, C-5) | `task apicheck` — 18 von 18 Zuschauerfunktionen ok, Exit-Code 0 |
| Migrationstest (P-13) | `go test ./internal/store -run TestFrozenStatesMigrate` über elf Stände M1a → M10, dazu `TestFrozenM10StateCoversM10Data` |
| Leerlaufspeicher (P-2) | 83.0 MB bei 50'570 Titeln auf CT 190 (Grenze 150 MB bei 5'000), `docs/perf/M10.md` 1b |
| Antwortzeiten (P-11) | CT 190: Startseite p95 105.4 ms, während des Erst-Scans 109.8 ms, Suche p95 8.1–54.2 ms |
| Startseite (P-10) | LCP 1.802 s (Grenze 2.5 s), acht Reihen, keine leere; `web/e2e/home.spec.ts` grün |
| Grafikchip auf dem NAS (A-1) | `backend=qsv tonemapper=cpu budget=8`, `docs/perf/M10.md` 4 |
| HDR-Referenzbilder (P-6 a) | am 23. Oktober von Marco angesehen und freigegeben, alle vier Ketten |
| Sicherheitsreview | `docs/dev/SICHERHEITSREVIEW-1.0.md`, 0 kritisch / 0 hoch / 2 mittel, alle fünf dringenden Funde behoben |
| Testdauer | `internal/api` 579 s → 288 s; sieben weitere Pakete je um 35 bis 45 % kürzer, `docs/perf/M10.md` 7 |
| Verdichtung | `TestStatsSurviveCondensing`: dieselben Statistikzahlen vor und nach dem Verdichten |
| `task ci` | **exit 0** (23. Oktober 2026, 21 min 41 s): Codegen ohne Drift, Lint beidseitig, `go test -race ./...`, Vitest 585 + 4 + 2, Bau, Playwright **404 von 404** in Chromium und Firefox (19.9 min), Storybook **156 von 156** |
| Verifikation (DoD 6.2 Punkt 6) | `docs/dev/VERIFIKATION-1.0.md` — eigener Durchgang, sieben Befunde, alle behoben |

### Zwei Fehler, die erst der vollständige Lauf gefunden hat

Beide sassen in der Formular-Korrektur aus Punkt 1 — also in dem, was als Erstes fertig gemeldet war:

1. **Das erste Zeichen jedes Feldes ging verloren.** Der Horcher, der ein bearbeitetes Feld
   markiert, lief während des Tastendrucks; react-aria hatte den neuen Wert da noch nicht in den
   Zustand der Seite geschrieben, und die Neuzeichnung setzte den alten zurück. Die Anmeldeseite
   schickte `2e-owner@…` statt `e2e-owner@…`. **30 Playwright-Tests** haben es gemeldet, die
   Unit-Tests nicht und können es auch nicht: jsdom ordnet die Ereignisse anders als ein Browser.
   Genau davor warnte der Kopfkommentar von `web/src/lib/useEdited.ts`, der im Commit davor gelöscht
   wurde. Die Markierung wartet jetzt einen Takt.
2. **Vier Formulare hingen gar nicht an der neuen Komponente** (`AccountsPage`, `AnnouncementsPage`
   und beide Formulare der `BackupPage`): Sie sperrten die Server-Meldungen mit einem
   **formularweiten** Schalter, sodass ein Tastendruck in irgendeinem Feld alle Meldungen und den
   Hinweis über dem Formular verschwinden liess — auch zu Feldern, die niemand angefasst hatte.
   Gefunden hat das der unabhängige Verifikationsdurchgang.

Die Lehre für den Bericht: Die Zusage «sitzt unter allen 24 Formularen» war zweimal falsch, und
beide Male hat sie erst etwas gefunden, das **nicht** der schreibende Durchgang war.

### Offen

1. **Sieben Prüfungen an echten Geräten** führt Marco nicht durch (Entscheid 23. Oktober). Sie stehen
   im Abnahmebericht namentlich als Abweichung C-1, nicht als grün.
2. **arm64** ist nur unter Emulation geprüft (Abweichung C-2).
3. Die niedrigen Funde und Hinweise des Sicherheitsreviews bleiben für 1.x; die Reihenfolge steht am
   Ende des Berichts.
4. Der Tag `v1.0.0` und das Veröffentlichen gehören der Hauptsession und Marcos Wort. Nach dem ersten
   Release muss das Paket auf ghcr.io **einmal von Hand auf öffentlich gestellt** werden — GitHub legt
   ein neues Paket privat an.

## Befund: die CI braucht eine Audioausgabe für Firefox (22. Oktober 2026)

Nach dem M8-Merge war `main` rot: `web/e2e/audio-offline.spec.ts:121` (Leertaste pausiert nicht) und
`web/e2e/audiobook.spec.ts:192` (Kapitel 9 kommt nicht von selbst) scheiterten auf dem GitHub-Runner,
beide nur in Firefox. **Es war keine M8-Regression:** der Merge-Commit `f7c57e6` trägt denselben Baum
wie die Branchspitze `f9cdb46` (`git diff` leer), und schon deren als grün geltender Lauf
(`gh run view 39733786941`) hatte `audiobook.spec.ts:169` im ersten Versuch rot und nur im Retry grün.
Die beiden Tests waren seit M6 grenzwertig.

**Ursache.** Firefox treibt einen reinen Audiotitel über seine Audioausgabe. Ein Runner hat keine, die
Ausgabe scheitert, das Medienelement meldet `MediaError 3` mit der Meldung «OnMediaSinkAudioError»,
hls.js hängt das Element daraufhin ab und wieder an — und der Player startet die Wiedergabe neu. Das
wiederholt sich etwa achtmal je Sekunde; die Wiedergabe kommt nie vom Fleck. Chromium bringt seine
eigene Ausgabe mit und ist nicht betroffen. Belegt mit einer Messsonde im Playwright-Container
(Ubuntu 24.04, ohne `/dev/snd`), die den Zyklus `suspend → error → emptied → loadedmetadata → play`
samt Fehlercode aufzeichnet; die Serverlogs der CI zeigen dasselbe Bild als Endlosschleife über
dieselben HLS-Segmente, während Chromium jedes Segment genau einmal holt.

**Behebung.** Die CI richtet vor dem Lauf eine Dummy-Ausgabe ein (`pulseaudio` mit
`module-null-sink`, neuer Schritt in `.github/workflows/ci.yml`, der laut scheitert, wenn die Ausgabe
fehlt). In derselben Container-Umgebung laufen damit beide Specs und die ganzen Audio-Specs
dreimal hintereinander grün (30 von 30, Laufzeiten wie in Chromium statt am Zeitlimit).
Für Rechner ohne Soundkarte steht derselbe Befehl in `docs/dev/SETUP.md`.

**Dabei gefundener Produktfehler.** Das Wiederanhängen des Medienelements läuft über den
HTML-Load-Algorithmus, der `paused` **ohne** `pause`-Ereignis setzt. Die Player leiteten ihren Zustand
nur aus Ereignissen ab und entschieden in `togglePlay` nach `element.paused`: In diesem Fenster zeigte
der Knopf «Pause», startete aber die Wiedergabe, und `loadedmetadata` spielte anschliessend auch gegen
einen Pausenwunsch weiter. `AudioPlayerPage`, `OfflinePlayer` und `VideoPlayer` merken sich jetzt den
Wunsch des Hörers (`wantPlaying`) statt des Elementzustands; ein Test in
`AudioPlayerPage.test.tsx` deckt beide Fälle ab (er scheitert ohne die Korrektur).

**Zweiter Fund.** Die CI lud die Playwright-Artefakte bei einem Fehlschlag nicht hoch, obwohl der
Workflow einen `if: failure()`-Schritt hat: beide Ordner beginnen mit einem Punkt, und
`actions/upload-artifact` überspringt versteckte Dateien ohne `include-hidden-files: true`. Bei den
roten Läufen lagen deshalb nur die `dockerbuild`-Artefakte vor und die Traces fehlten. Das Flag ist
jetzt gesetzt.

## Befund: zwei zeitabhängige Tests und eine doppelt laufende CI (22. Oktober 2026)

Die CI war seit Tagen unzuverlässig und zu langsam; sie blockierte M9. Drei Ursachen, keine davon im
M9-Code. Pull Request #20.

### Flackernder Backup-Test – **kein Produktfehler**

`TestRestoreRejectsInvalidArchives` meldete auf dem M9-Branch
(Lauf 39790013960, Job 119863260398) `corrupt payload: err = <nil>, want ErrBackupInvalid` und
anschliessend `slouchcat.db.restore exists after a refused restore`. Das liest sich wie der
schlimmste Fall: eine beschädigte Sicherung wird nicht abgewiesen. **Das ist es nicht.**

**Ursache.** Der Testhelfer `corrupt()` kippte das Byte in der *Mitte* der Archivdatei und erwartete,
dass die Wiederherstellung das Archiv abweist. Nicht jedes gekippte Byte ist aber ein Schaden: rund
2,6 Prozent der Positionen eines gzip-Stroms sind Füllbits der Deflate-Kodierung (Einträge in den
Huffman-Tabellen für Zeichen, die gar nicht vorkommen). Ein Kipp dort entpackt sich zu **exakt
denselben Bytes**. Die gzip-Prüfsumme läuft über die *entpackten* Daten, stimmt also zu Recht
weiterhin, die Datenbank ist bytegleich — das Archiv ist unbeschädigt, und es abzuweisen wäre
falsch. Welche Position die Mitte ist, hängt von der genauen Länge des Archivs ab, und die wandert:
der Schlüsselbund eines frischen Stapels ist zufällig, sein verschlüsseltes Setting ändert die
komprimierte Grösse (23 540 bis 23 555 Bytes über 2000 Läufe). Die zweite Meldung ist nur die Folge
der angenommenen Wiederherstellung, kein zweiter Fehler.

**Beleg, dass die Sicherung dicht ist.** Jedes einzelne Byte von fünf Archiven auf `main` und von
drei auf einem M9-Schema gekippt — 190 000 Kipps — ergab **keinen einzigen** Fall, in dem ein Archiv
angenommen wurde, dessen Nutzdaten sich unterschieden. Jeder Kipp wurde entweder erkannt
(gzip-Prüfsumme oder Flate-Fehler, rund 22 940 je Archiv) oder war ein Null-Effekt mit bytegleicher
Datenbank (rund 603 je Archiv). Die Integritätskette aus ADR 0009 — gzip-Prüfsumme,
`PRAGMA integrity_check`, Schemaprüfung — hat kein Loch. Marco kann einer eingespielten Sicherung
vertrauen.

**Behebung.** `corrupt()` geht von der Mitte aus weiter, bis der Kipp die Nutzdaten wirklich
beschädigt. Keine Zusicherung wurde aufgeweicht: der Test prüft weiterhin, dass beschädigte
Nutzdaten abgewiesen werden, nur jetzt zuverlässig.
`go test -run TestRestoreRejectsInvalidArchives -count=20 -race ./internal/admin/` ist grün.

**Offen.** Der genaue CI-Fall liess sich lokal nicht nachstellen (0 Treffer in 2900 Archiven auf
`main`); der Mechanismus ist bewiesen, und die Behebung nimmt dem Test die Abhängigkeit davon ganz.

### Flackernde Web-Tests: die erste Darstellung bezahlt die Übersetzung

`AdminHomePage.test.tsx` scheiterte auf `main` am reinen Dokumentations-Commit `09733c7`
(Lauf 39767863551) mit `Unable to find role="heading" and name "Verwaltung"`, und zwar mit leerem
`<body><div /></body>`: die App hatte noch gar nichts gezeichnet. Derselbe Fehler traf danach
`ProfileLimits.test.tsx` (Lauf 39837140392, `role="article"` mit Namen «Lena» nicht gefunden, Körper
mit Skelett und leerer Profilliste) — ein Test von 571, der den ganzen Lauf rot machte.

**Ursache.** Jede Seite der App wird über `lazyRouteComponent(() => import(...))` geladen. Die
*erste* Darstellung in einem Worker wartet deshalb darauf, dass Vite diesen Modulbaum übersetzt, und
diese Wartezeit fällt *innerhalb* des Ein-Sekunden-Fensters von `findBy` an — sie hat mit dem, was
der Test prüft, nichts zu tun. Lokal brauchte der erste Test von `AdminHomePage` 417 ms, auf einem
ausgelasteten Runner 1046 ms; jeder andere Test derselben Datei 8 bis 633 ms.

**Das ist eine ganze Klasse, kein Einzelfall:** 23 der 43 Testdateien, die `renderApp` benutzen,
stellen als Erstes eine lazy geladene Route dar. Jede von ihnen kann so rot werden.

**Behebung.** Nicht Datei für Datei, sondern einmal zentral in `web/src/test/setup.ts`: die
Seitenmodule werden in `beforeAll` aufgelöst, bevor ein Test etwas behauptet. Die Modulregistrierung
gilt je Worker, die erste Testdatei bezahlt sie, jede weitere bekommt sie geschenkt. Kein Zeitlimit
wurde erhöht und keine Zusicherung aufgeweicht. Kosten: die ganze Web-Suite braucht 9,17 s statt
8,31 s (+0,86 s bei 571 Tests). Beide vormals flackernden Dateien laufen zehnmal hintereinander grün
(97 bis 203 ms statt 417 ms).

### Jeder Commit startete zwei vollständige Läufe

`.github/workflows/ci.yml` lauschte auf `push` für *jeden* Branch **und** auf `pull_request`. Jeder
Commit auf einem Branch mit offenem Pull Request startete damit zwei vollständige Läufe, die sich
auf demselben Kontingent und demselben 75-Minuten-Limit gegenseitig die Rechenzeit wegnahmen: Lauf
39789916437 wurde bei 1 h 15 abgebrochen, während sein Zwilling 39790013960 weiterlief. `push` gilt
jetzt nur noch für `main`, alles andere wird über seinen Pull Request geprüft, `workflow_dispatch`
deckt einen Branch ohne Pull Request ab, und eine `concurrency`-Gruppe je Branch löst den Lauf des
überholten Commits ab. Läufe auf `main` werden nie abgebrochen.

### Ein Viertel der Zeit ging für Installationen drauf

Im Lauf 39789916437 vergingen **25 der 75 Minuten**, bevor `task ci` überhaupt begann: ffmpeg
11,5 min, Playwright-Browser 8,3 min, Testmedien 2,9 min, pulseaudio 1,7 min. Drei `apt-get update`
sind jetzt eines; die Playwright-Browser (~400 MB, ändern sich nur mit der Version aus der
Lock-Datei) und die erzeugten Testmedien werden zwischengespeichert, mit Schlüsseln, die sich
ändern, wenn ihre Eingaben sich ändern. `task ci` selbst ist unberührt und führt weiterhin genau
das aus, was es lokal ausführt (Plan Abschnitt 4).

**Ergebnis.** Zwei aufeinanderfolgende grüne Läufe auf dem Branch (39845660078, Versuch 1 und 2):
**30,3 min** und **37,2 min** gegen 47,5 / 53,6 / 55,9 min bei den grünen Läufen vorher und den
Abbruch bei 75 min. Das Setup braucht noch 1,5 bis 1,7 min statt 3 bis 25. Der Abstand zum
75-Minuten-Limit liegt damit bei 38 bis 45 Minuten statt bei 0 bis 20. Der grösste Einzelgewinn kam
nicht vom Caching, sondern vom Ende der Doppelläufe: `task ci` selbst braucht 28,4 bis 35,6 min
statt 43,5 bis 49,0 — vorher nahmen sich zwei gleichzeitige Läufe die Rechenzeit weg.

**Noch offen: die Go-Testsuite.** Sie bleibt der lange Pol. `internal/api` braucht allein rund
24 Minuten in der CI (382 s lokal), angeführt von `TestContractChildProfiles` mit 112 s in elf
nacheinander laufenden Unterfällen, die sich eine Fixture teilen und sie verändern. Kein Test in
`internal/api` ruft `t.Parallel()`. Das ist der nächste wirkliche Hebel und gehört in eine eigene
Runde. Nicht die Ursache waren argon2id (`internal/api` legt genau zweimal ein Konto über
`auth.New` an; das Paket `auth` nutzt längst billige Parameter und deckt die Produktionsparameter
mit `TestPHCDefaultParams` ab) und echte Wartezeiten (10 bis 50 ms in Warteschleifen).

## Meilenstein M9 – Schnelles Einlesen über Webhooks

Vorab geklärt mit Marco (22. Oktober 2026, Entscheidungsprotokoll Frage 10): von den Integrationen bleibt nur der
eingehende Webhook. I-1 bis I-4 und I-6 (Arr-Clients mit Polling, Beschaffungsstatus am Titel und als Suchfilter,
Benachrichtigung bei Verfügbarkeit, Bereich «Wünschen» über Seerr samt AN-5 und AN-16, SABnzbd) sind ersatzlos
gestrichen und stehen in den Non-Goals der Spec; Entscheid 5.1 ist damit gegenstandslos. Neu ist I-8, und
Entscheid 5.6 ist auf Adresse, Token, Ereignisse, Pfad-Umsetzung, Protokoll und Dashboard-Kachel ausgebaut.
Der Zuschnitt lief als eigener Pull Request voraus (#17); diese Umsetzung baut darauf auf.

**Das Prinzip.** Slouchcat ruft Radarr und Sonarr nie ab — Steuerung bleibt ein Non-Goal, und mit I-1 ist auch
das Polling entfallen. Die Verbindung ist rein eingehend: Der Admin legt eine Integration an, Slouchcat zeigt die
vollständige Adresse `POST {BasePath}/webhooks/{token}` **einmal**, der Admin trägt sie in Radarr oder Sonarr
unter «Connect → Webhook» ein. Jede Meldung endet in genau einem `scan.path`-Auftrag — demselben, den der
inotify-Watcher erzeugt (Plan 3.4), mit derselben Zusammenfassung über die Debounce-Regel der Queue (3.6). Es gibt
keinen zweiten Scan-Weg, nur einen zweiten Auslöser. Ohne eingerichteten Webhook bleibt der reguläre Abgleich die
einzige Quelle; es geht nichts verloren, es dauert nur länger (AN-12).

### Was gebaut wurde

1. **Datenhaltung und Dienst** (Migration 00017, Paket `integrations`). `webhook_integrations` hält Name, Typ,
   das Token als SHA-256 (3.8 Punkt 2), dessen letzte vier Zeichen für die Liste, die Pfad-Umsetzung als
   JSON-Präfixpaare und den letzten Kontakt; `webhook_events` das Protokoll aus Zeit, Ereignis, gemeldetem Pfad,
   umgesetztem Pfad und Ergebnis. Ein Trigger hält die letzten 20 Einträge je Integration — das Protokoll ist ein
   Fenster, keine Geschichte. Das Paket erzeugt und prüft Tokens, setzt Pfade mit dem längsten passenden Präfix um
   und löst das Ergebnis über `paths` gegen die registrierten Bibliothekswurzeln auf. Es greift **nie** auf
   `items`, `media_files` oder `tracks` zu (CLAUDE.md Regel 2, `depguard` setzt es durch); die Wirkung läuft über
   die neue Methode `library.RequestPathScan`.
2. **Endpunkt** `POST /webhooks/{token}`, `x-visibility: public`, über den generierten strict server, mit Eintrag
   im Vertragstest. `Download`, `Rename`, `MovieFileDelete`, `EpisodeFileDelete`, `MovieDelete` und `SeriesDelete`
   nehmen den Pfad aus `movie.folderPath` (Radarr) bzw. `series.path` (Sonarr) und lösen den Scan aus; `Test` wird
   mit 200 quittiert und protokolliert; jedes andere Ereignis wird mit 200 angenommen und ignoriert, damit eine
   grosszügige Auswahl in Radarr nichts kaputt macht. Falsches Token → 401 ohne Protokolleintrag (es gibt keine
   Integration, der man ihn zuschreiben könnte), Pfad ausserhalb jeder Wurzel → 422 mit beiden Pfaden im Protokoll,
   mehr als 10 Anfragen je Sekunde und Integration → 429 (`ratelimit.Allow`, das nicht blockierende Gegenstück zu
   `Wait`).
3. **Admin-Oberfläche** auf der bestehenden Integrationsseite aus M8: anlegen, Adresse einmal mit Kopier-Knopf und
   dem Hinweis «jetzt kopieren, danach nicht mehr sichtbar», danach nur die letzten vier Zeichen, Pfad-Umsetzung
   pflegen, Protokoll der letzten 20 Meldungen, «Token erneuern», löschen, letzter Kontakt. Dazu die Kachel
   «Webhooks» im Dashboard mit der Zahl der letzten 24 Stunden und einer Warnung, wenn eine Integration seit sieben
   Tagen nichts gemeldet hat — damit bleibt A-3 «Integrationsstatus» nach dem Wegfall von I-1 gefüllt. Eine heute
   angelegte Integration wird nicht gewarnt: sie ist schlicht noch nicht in Radarr eingetragen.
4. **Kanal «Beschaffung» entfernt** (Migration 00018). Sein Erzeuger war I-1; ohne ihn wäre er eine Schaltfläche
   ohne Wirkung. Weg sind `EventAcquisition`, `AcquisitionChanged`, die Texte, der Eintrag in `eventNames`, der
   Wert im Vertrag und das Kästchen in der Oberfläche. Die Migration baut `deliveries` ohne den Namen in der
   CHECK-Regel neu auf (SQLite kann keine CHECK-Regel löschen) und putzt ihn aus den gespeicherten Ereignislisten.
   Die Einstellungsseite zeigt seither vier Ereignistypen statt fünf.

Die Architekturentscheide stehen in ADR 0010 (`docs/adr/0010-webhook-empfang.md`), ADR 0009 hat einen Nachtrag
zum entfernten Kanal.

### Entscheide beim Bauen

- **Kein CSRF-Header auf der Webhook-Route.** Radarr und Sonarr sind keine Browser und senden ihn nicht. Der
  Header schützt davor, dass ein Browser eine Anfrage mit dem mitlaufenden Sitzungs-Cookie stellt; die
  Webhook-Route liest kein Cookie, ihre Autorisierung ist das Geheimnis im Pfad. Die Ausnahme steht explizit in
  `api/webhook_handlers.go` (`csrfExemptRoutes`) und im Vertrag.
- **Strikt nach Typ.** Eine Sonarr-Nutzlast an einer Radarr-Adresse hat kein `movie.folderPath` und wird mit 422
  und Protokolleintrag `invalid_payload` beantwortet, statt still auf `series.path` auszuweichen — eine falsch
  eingetragene Adresse soll auffallen.
- **Die CHECK-Regel sass woanders als erwartet.** Der Auftrag nannte `account_channels`; `acquisition` stand
  tatsächlich in der CHECK-Regel von `deliveries` (Migration 00016), während `account_channels.events` ein
  JSON-Array ohne CHECK ist. Die Migration behandelt beides.

### Belege (DoD)

| Prüfung | Befund |
|---|---|
| `task ci` | **exit 0** (22. Oktober 2026, Stand `6c6c9b4`, Protokoll `ci4.log` im Scratchpad): gen, `gen:check` ohne Drift, Lint auf beiden Seiten (golangci-lint 0 issues, itemsaccess, vet, eslint, stylelint, tsc, prettier), `go test -race ./...` über 31 Pakete, Vitest 577 in 74 Dateien (+ 4 + 2), Build, Playwright **404 von 404** in Chromium und Firefox (18.7 min), Storybook 155 Screenshots |
| Aufgezeichnete Nutzlasten (I-8) | `testdata/webhooks/`: **Radarr 6.4.4.10685** und **Sonarr 4.0.20.3014**, je sechs echte Meldungen aus Marcos Installation. `TestWebhookHandlesTheRecordedRadarrAndSonarrPayloads` schickt jede über die echte Route und prüft Ergebnis, gescannten Ordner, Protokolleintrag und dass der Dateiname zum `eventType` passt |
| Vertragstest 10.2 | `go test ./internal/api/ -run TestContract` grün; `receiveWebhook` im `publicRegistry`, die sechs Admin-Operationen im `adminRegistry` |
| Paket `integrations` | `go test ./internal/integrations/` grün (Token, Pfad-Umsetzung, Auflösung, Empfänger, Ratenbegrenzung, letzter Kontakt) |
| Kein Token im Log (A-9) | `go test ./internal/logging/` grün; die Redaction maskiert `/webhooks/<token>` in jedem String, der gemeldete Dateipfad bleibt lesbar |
| Migration 00018 | `go test ./internal/store/ -run TestMigration00018` grün: Ereignis aus CHECK-Regel und JSON-Listen weg, andere Zustellungen und die Indexe erhalten |
| Eingefrorener Stand | `testdata/db/M9.sql`, `TestFrozenM9StateCoversM9Data` und `TestFrozenStatesMigrate` grün |
| Vier statt fünf Ereignistypen | `ChannelSettingsPage.test.tsx` und `notification-channels.spec.ts` zählen vier Kästchen und finden «Beschaffungsstatus» nicht mehr |
| Tastaturtest | `web/e2e/admin-webhooks.spec.ts`: anlegen, Adresse einmal, Pfad-Umsetzung, Erneuern und Löschen mit Rückfrage, Dashboard-Kachel — alles über die Tastatur, mit sichtbarem Fokus und ohne Fokusfalle |
| Import → sichtbar ohne Voll-Scan | `docs/perf/M9.md` 1: Platzhalterbaum (60'800 Dateien), neuer Ordner gemeldet → Titel nach **3.1 s** auffindbar, **0** `scan.library`-Jobs; der Voll-Scan derselben Bibliothek dauert 28.4 s |
| 11 Anfragen in einer Sekunde → 429 | `docs/perf/M9.md` 3: 10× 200, die elfte 429 mit `Retry-After: 1` |
| Antwortzeit des Endpunkts | `docs/perf/M9.md` 2: p50 2.3 ms, p95 25.2 ms über 200 Anfragen |

### Review und Verifikation (eigene Durchgänge, nicht im Schreibkontext)

Beide Durchgänge liefen als eigene Agenten gegen den fertigen Branch. Die Review meldete keinen kritischen und
keinen hohen Befund; behoben wurden daraus:

1. **`under()` mit der Quelle `/`** gab für einen *relativen* gemeldeten Pfad «liegt darunter» zurück, ohne ihn
   anzusehen. Mit einer `/`-Umsetzung konnte ein gebastelter relativer `folderPath` den Scan auf eine andere
   Bibliothek lenken — aus den Wurzeln ausbrechen ging nie, `Resolve` verbietet das. Beide Seiten des Vergleichs
   müssen jetzt absolut sein; `TestMapNeverMatchesARelativeReport` hält es fest.
2. **`scan_queued` ohne eingereihten Auftrag.** `RequestPathScan` gab nichts zurück und `flushPathScan` schluckt
   jeden Fehler, also behauptete das Protokoll bei abgebrochener Verbindung einen Scan, der nie lief.
   `RequestPathScan` meldet jetzt, ob die Ordner einen eingereihten Auftrag oder einen geplanten Wiederholversuch
   erreicht haben; nur dann entsteht der Eintrag, sonst antwortet der Server 500 und der Arr-Dienst wiederholt.
   Der Eintrag selbst überlebt den Abbruch des Anrufers (`context.WithoutCancel`).
3. Kleineres: die Redaction-Schranken waren gross-/kleinschreibungsabhängig, während jedes Muster dahinter es
   nicht ist (ein `/WEBHOOKS/<token>` auf einer 404 wäre unredigiert ins Log gewandert); ein `eventType` über
   80 Zeichen verlor seinen Protokolleintrag an die CHECK-Regel, statt gekürzt zu werden; die Dashboard-Zahl
   zählt Protokollzeilen, von denen je Integration 20 bleiben, versprach im Text aber eine vollständige Zahl.

Aus der Verifikation kamen dazu: der Tastaturtest **behauptete** Pfeiltasten über dem Ereignisprotokoll, drückte
aber keine (das Protokoll ist eine reine Lesetabelle ohne Bedienelemente — jetzt prüft der Test die Pfeiltasten
an der Auswahl Radarr/Sonarr, belegt die fehlenden Bedienelemente und geht mit dem Browser zurück); «422 mit
beiden Pfaden» war nur mit identischen Pfaden getestet; `EpisodeFileDelete` und `SeriesDelete` waren nie
ausgeführt; `ratelimit.Allow` hatte keinen Test im eigenen Paket.

### Offen

1. **Bewusst nicht gebaut: Windows-Pfade in der Umsetzungstabelle.** Umsetzung und Auflösung rechnen mit
   Schrägstrichen; Slouchcat läuft laut Spec nur auf Linux, und Marcos Dienste melden `/mnt/medien/…`. Die
   Annahme steht in ADR 0010, und die 422-Meldung nennt sie, statt auf etwas Unmögliches zu verweisen.
2. **Das Formular der Pfad-Umsetzung zieht nicht nach**, wenn ein zweiter Admin dieselbe Integration gleichzeitig
   ändert; der eigene Speicherweg ist abgedeckt. Kleinigkeit für M10.
3. **Einmaliger Vitest-Aussetzer unter Last:** `react-aria` meldete in `LoginPage.test.tsx` einen Timer nach dem
   Abbau der JSDOM-Umgebung («document is not defined»). Die Datei gehört nicht zu M9; sechs weitere Vollläufe
   blieben sauber. Dieselbe Ursachenfamilie wie die flackernden Web-Tests aus #20 (eine lazy geladene Seite
   bezahlt die Übersetzung im `findBy`-Fenster, zentral in `web/src/test/setup.ts` behoben) — ob die Korrektur
   auch diesen Fall erwischt, zeigt der nächste Lauf.
4. **Android und O-6** aus M5 bis M8 bleiben offen; der Langzeittest läuft (Tag 30 am 19. November).
5. **M10** bringt Härtung und Release 1.0.

## Abnahme durch Marco am 23. Oktober 2026 (M8 und M9 am laufenden Container)

Geprüft am Stand `a314b4d` mit dem neu gebauten Image.

| Prüfung | Ergebnis |
|---|---|
| **E-Mail (A-6)** | läuft; Testnachricht über sein SMTP-Konto zugestellt |
| **Grafikchip im Assistenten (A-1)** | meldete zunächst «Kein Grafikchip erkannt» — **richtig**, denn `deploy/compose.yaml` reicht ohne Override keine GPU durch. Seit dem 23. Oktober lädt `COMPOSE_FILE=compose.yaml:compose.nvidia.yaml` in `deploy/.env` die NVIDIA-Datei immer mit; der Container sieht nun die RTX 4070 (Treiber 595.99.02), `transcode backend detected backend=nvenc tonemapper=cuda`, Budget 12 statt 4 |
| **Webhook-Integration (I-8)** | Verbindung von Radarr zu Slouchcat steht; ob eine Meldung bis zum Pfad-Scan durchläuft, zeigt das Ereignisprotokoll und ist noch nicht bestätigt |

**Noch offen bei Marco:** Web-Push am Android-Handy, QSV-Erkennung auf CT 190, der zweite Teil des
Webhook-Tests (Ereignisprotokoll nach einem echten Import, inklusive der Pfad-Umsetzung von `/mnt/medien/…`
auf die Bibliothekswurzel), HTTPS mit der echten Domain (K-8) und die Android-Checklisten aus M5 bis M8.

**Mangel, gefunden bei dieser Abnahme (für M10):** Die Feldfehler des Servers bleiben im Formular stehen, bis
erneut abgesendet wird — sie verschwinden nicht, wenn der Wert korrigiert wird. Beim Einrichten des
E-Mail-Servers sah es dadurch so aus, als seien gültige Eingaben ungültig. Betrifft alle Formulare, die
`validationErrors` von react-aria aus einer Server-Antwort füttern (`IntegrationsPage`, und dieselbe Stelle in
`ChannelSettingsPage` und `WebhooksSection`).

## Meilenstein M8 – Administration und Benachrichtigungen

Vorab geklärt mit Marco (21. Oktober 2026, Entscheidungsprotokoll): Web-Push und E-Mail werden mit echten
Zugangsdaten geprüft, Telegram ist vollständig gebaut und nur gegen den Mock getestet; die Sicherung bleibt in
`/config/backups`, es gibt kein NAS-Ziel und keinen zweiten Mount. Die Architekturentscheide stehen in ADR 0009
(`docs/adr/0009-administration-benachrichtigungen.md`): Kanäle gehören dem Konto und werden nur im Hauptprofil
geändert, Zustellung über die Job-Queue mit Zeilen in `deliveries`, Fehlerring hinter der Redaction, Sicherung als
tar.gz (mit Schlüssel age-verschlüsselt), Wiederherstellung per bereitgelegten Dateien und Neustart durch `exec`
im selben Prozess, Update-Hinweis aus dem Release-Manifest, Statistiken aus `progress_events` (mit Gerät) und 400
Tage lang aufbewahrten Wiedergabesitzungen. Der Entwurf liegt in den Sitzungsnotizen (`m8-design.md`). Die Umsetzung
lief wie in M7 auf einer gemeinsamen Basis (Migration 00016, Vertrag 0.9.0 mit 145 Operationen, Modelltypen,
501-Stubs) mit sechs Executor-Agenten (Opus) in Git-Worktrees (S1 Assistent/Dashboard/Einstellungen/Update/Konten,
S2 Sicherung/Statistiken, S3 Kanäle/Zustellung/Ankündigungen, W1 Assistent/Übersicht/Navigation/Integrationen,
W2 Konten/Sicherung/Statistiken/Ankündigungen, W3 Kanal-Einstellungen/Push/Ankündigungsdialog/E2E-Mocks/Log-Scan),
danach ein Integrations-Fix, zwei Review-Agenten und zwei Korrektur-Agenten. Commits mit Bereich im Titel:

| Schritt | Commit | Inhalt |
|---|---|---|
| Vorab | `docs(decisions)` `ca4f29d` | Antworten zu Kanälen und Sicherungsziel |
| Basis | `feat(api,store,model,config,logging)` `cc1b4dc`, `fix(deploy)` `81fcf30` | Vertrag 0.9.0 (36 neue Operationen), Migration 00016 (`account_channels`, `telegram_links`, `push_subscriptions`, `deliveries`, `announcements`, `announcement_acks`, Standardkanäle), Konfiguration und Redaction für SMTP, Telegram, VAPID und Manifest; die Trakt Client ID wird jetzt im Compose durchgereicht (Lücke aus M7) |
| 1 Assistent | `feat(admin,api)` `24c06fa`, `feat(web)` `e8d4b34` | Pfadprüfung mit Dateisystem und Warnung, TMDB-Prüfung mit klarer Meldung, GPU-Erkennung mit Compose-Override zum Kopieren, inotify-Hinweis (A-1) |
| 2 Verwaltung, Dashboard | `feat(logging,jobs,library)` `5ae1c06`, `feat(auth)` `d90e366`, `24c06fa`, `feat(web)` `2316a7e`, `e8d4b34`, `feat(web)` `32a8334` | Fehlerring, Job-Zähler mit Erneut/Abbrechen, Speicher, Integrationsstatus, Konten mit eigener E-Mail/Passwort-Änderung, Übersicht mit Kartenraster und `AdminNav`, Integrationen (Schlüssel, SMTP, Telegram, Push, Update, öffentliche URL) (A-2, A-3) |
| 3 Sicherung, Update | `feat(admin,store,api)` `4bbf6fb`, `24c06fa`, `32a8334` | Sicherung mit/ohne Schlüssel, Liste, Download, Wiederherstellung mit Neustart, Update-Prüfung mit Mock-Manifest und Badge (A-4, A-5) |
| 4 Kanäle, Ankündigungen, Statistiken | `feat(notify)` `73d5616`, `feat(auth,jobs,library)` `fec54d8`, `feat(notify,admin)` `df35e4b`, `feat(web)` `93778e6`, `test(e2e)` `8cfae1a`, `9014e1d`, `32a8334` | Sender E-Mail/Web-Push/Telegram, Kanäle je Konto, Push-Abos, Telegram-Link, Zustellung über die Queue, Hooks (Einladung, Job-Fehler, Scan-Abbruch), Ankündigungen mit Dialog beim Start, Statistiken, Mocks und Log-Scan (A-6, A-7, A-8, A-9, E-8) |
| Integration | `fix(metadata,api)` `c81d763`, `fix(web)` `438841b` | Trakt-Fehler im Fehlerring, Geräte-ID in Fortschrittsereignissen, Fokus der AdminNav über Seitenwechsel, Spec-Anpassungen |
| Review-Korrekturen | `fix(web)` `74e1001`, `fix(server)` `9e7b973` | siehe unten |
| DB-Stand, Doku | `test(store,testdata)`, `docs(adr,perf,status,decisions)`, `test(web)` | `testdata/db/M8.sql`, `TestFrozenM8StateCoversM8Data`, Storybook-Baselines, ADR 0009, `docs/perf/M8.md` |

### Definition of Done (Plan M8 plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| A-1 frischer Stack: Konto, Bibliothek, GPU erkannt, TMDB-Schlüssel geprüft | PASS: NVENC mit `compose.nvidia.yaml` auf dem Entwicklungsrechner, inotify-Limit 256'774 ohne Warnung; ungültiger Schlüssel → «Ungültig», nicht erreichbar → eigene Meldung; QSV auf CT 190 nach dem Merge durch die Hauptsession | `docs/perf/M8.md` 3, `go test ./internal/admin -run 'TestSetupSystemInfo|TestCheckSetupPath|TestCheckSetupTMDBKey'`, `go test ./internal/api -run TestSetupChecksOverHTTP`, `web/e2e/setup.spec.ts` |
| A-2 jede Admin-Seite über eine Navigation erreichbar, gleiche Lint- und Tastaturchecks, Storybook-Screenshots ≤ 0.1 % | PASS: `/admin` mit Kartenraster (16 Karten) und `AdminNav` (15 Einträge), Kopfzeile mit einem Eintrag «Verwaltung»; 22 neue Baselines (AdminNav, CodeBlock, StatTile, LinkCard, Switch, MessageDialog, Page/WithSectionNav, AppHeader/WithUpdate), TextField-Baseline erneuert | `web/e2e/admin-home.spec.ts` («every admin page is reached through the admin navigation»), `task web:storybook:test` (155 Screenshots) |
| A-3 Dashboard mit Streams, Jobs, Speicher, Integrationen, 50 Fehlern; provozierter Fehler < 10 s | PASS: Trakt-Mock auf 503 → «Trakt: Fehler» in der Kachel und Eintrag im Fehlerring in < 10 s; p95 225 ms während des Erst-Scans (die Job-Tabelle wächst dabei auf 50'907 Zeilen), 1.3 ms im Leerlauf mit allen Jobs | `web/e2e/admin-home.spec.ts` (A-3), `go test ./internal/admin -run 'TestDashboard'`, `docs/perf/M8.md` 1 |
| A-4 Restore auf frischem Stack identisch; Archiv ohne Mediendatei; ohne Schlüssel Secrets neu | PASS: Tabellen-Hashes gleich (Go-Test und echter Lauf mit Neustart in derselben PID, 1.5–1.9 s), Archiv genau Manifest + DB (+ Schlüssel), ohne Schlüssel keine `v1:`-Werte und eigener `secret.key` | `go test ./internal/admin -run 'TestRestoreOnFreshStack|TestBackupArchive|TestBackupWithout'`, `go test ./internal/store -run 'TestApplyRestore'`, `m8-backup-evidence.sh` («A-4 Beleg: alle Vergleiche gleich»), `docs/perf/M8.md` 2, `web/e2e/admin-backup.spec.ts` |
| A-5 Mock-Manifest: neuer → Hinweis, gleich → keiner, abschaltbar | PASS, Badge nur für das Hauptkonto; Mock-Manifest 99.0.0 → Badge «Update auf Version» in der Kopfzeile, Prüfung aus → weg | `go test ./internal/admin -run 'TestUpdateCheck'`, `go test ./internal/api -run TestAdminSystemShapesAndUpdateNotice`, `web/e2e/admin-integrations.spec.ts` (Update-Prüfung und Badge) |
| A-6 Kanal-Mocks je Ereignistyp; je 1 echtes Gerät je Kanal | PASS gegen Mocks (SMTP mit AUTH, Push mit VAPID-JWT und aes128gcm entschlüsselt, Telegram-Bot-API mit Long-Polling) für neue Inhalte, Beschaffung (nur Hook), Fehler, Einladung, Ankündigung; echte Geräte: E-Mail und Web-Push prüft Marco nach dem Merge, Telegram ohne Bot (Entscheid) | `go test ./internal/notify/...`, `web/e2e/notification-channels.spec.ts`, Checkliste `m8-marco-tests.md` |
| A-7 Ankündigung beim nächsten Start, nach Quittierung weg; Gast mit E-Mail-Opt-in erhält Mail | PASS (zweites Profil sieht den Dialog, nach «Verstanden» nicht mehr, Hauptprofil weiterhin; Gastkonto bekommt die Mail im SMTP-Mock, Hauptkonto ohne E-Mail nicht) | `web/e2e/announcements.spec.ts`, `go test ./internal/notify -run 'TestAnnounce'`, `go test ./internal/api -run TestContractAnnouncements` |
| A-8 meistgesehene Titel, Schauzeit je Profil, Transcoding-Anteil, Geräteverteilung gegen Rohdaten | PASS: Fixture mit eigener Aggregation im Test verglichen; p95 1'333 ms bei 1 Mio. Ereignissen über 365 Tage; beendete Sitzungen bleiben 400 Tage | `go test ./internal/admin -run 'TestStats'`, `web/e2e/admin-stats.spec.ts`, `docs/perf/M8.md` 1 |
| A-9 Log-Scan über einen kompletten E2E-Lauf: 0 Treffer | PASS: Scan im Playwright-Teardown über das Server-Log (Stufe debug) auf 13 Fake-Secrets und Muster, 0 Treffer; Gegenprobe mit eingeschleustem Passwort schlägt an | `web/e2e/global-teardown.ts`, `go test ./internal/logging` |
| E-8 Kanal-Mocks erhalten die Nachricht mit Profilname (5.5) | PASS: Betreff `[e2e-owner] Neue Folge …` im SMTP-Mock; P6 erhält für eine unsichtbare Folge weder Eintrag noch Zustellung | `web/e2e/notification-channels.spec.ts` (E-8), `go test ./internal/notify -run 'TestNewEpisodes'` |
| Kinderprofil-Vertragstest 10.2 über alle neuen Operationen | PASS: 145 Operationen; Admin-Operationen 403 für Gäste und Profile, Kanaländerungen 403 für Nicht-Hauptprofile, Ankündigungen je Profil, keine Push-Secrets in Antworten | `go test ./internal/api -run 'TestContract'` |
| Tastaturtest je neue oder geänderte Seite (6.2 Pkt. 3) | PASS: `/setup`, `/admin`, `/admin/integrations`, `/admin/accounts`, `/admin/backup`, `/admin/stats`, `/admin/announcements`, `/settings/notifications`, Ankündigungsdialog, Benachrichtigungen (Link) | die genannten Specs |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M8.sql`; alle Stände M1a bis M8 migrieren bis 00016; kein Passwort im Klartext | `go test ./internal/store -run 'TestFrozen|TestMigration00016|TestDumpRoundTrip'` |
| Messwerte (6.2 Pkt. 5) | `docs/perf/M8.md`; Gerätecheckliste Desktop Chromium und Firefox bestanden, Android ausstehend (Marco, nach dem Merge), Apple ungeprüft (Entscheid 2) | `docs/perf/M8.md` 6 |
| `task ci` grün (6.2 Pkt. 2) | exit 0 (21. Oktober 2026, Stand `f945baa`): gen, gen:check, lint 0 issues (golangci-lint, itemsaccess, vet, eslint, stylelint, tsc, prettier), Go `-race` alle 30 Pakete inkl. `notify/{email,push,telegram}` und `version`, Vitest 570 (+ 4 + 2), Build, Playwright 392 von 392 in Chromium und Firefox (19.1 min) mit A-9-Scan über 56'706 Logzeilen (17 Secrets des Laufs, 0 Treffer), Storybook 155 Screenshots; danach nur Doku | `sg docker -c 'task ci'`, Protokoll `task-ci-1.log` im Scratchpad der Session |
| Code-Review | Server 0 kritisch, 5 wichtig, 14 klein, 10 Nits; Web 0 kritisch, 3 wichtig, 8 klein, 12 Nits; alle wichtigen und die meisten kleinen behoben (siehe unten) | Sitzungsnotizen `m8-review-server.md`, `m8-review-web.md`, `m8-fix-server-notes.md`, `m8-fix-web-notes.md` |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (keine Blocker): A-1 und A-6 PARTIAL, weil QSV auf CT 190, echte SMTP- und Web-Push-Geräte und die Android-Checkliste erst nach dem Merge möglich sind; eigene Läufe: Vertragstest `-race` ok (145 Operationen), notify/admin/store/logging/version ok, alle Stände M1a bis M8 migrieren, Lint und Codegen sauber, 35 M8-Specs in Chromium und 28 in beiden Browsern grün, Storybook 155, Sicherungsbeleg und GPU-Erkennung reproduziert, Statistik-Benchmark bestätigt (p95 36/140/426/1351 ms), Log-Scanner mit eingeschleusten Secrets geprüft (8 Treffer); Doku-Mängel behoben, offene Review-Punkte M-8, M-12, M-14 nachgetragen | Sitzungsnotizen `m8-verifier.md` |

### Befunde der Review-Passage und ihre Behebung

- **Server (wichtig):** (I-1) ein Neustart nach der Wiederherstellung ging verloren, wenn der geordnete Stopp in
  die 10-s-Grenze lief (laufender Stream) – jetzt werden hängende Verbindungen geschlossen und der Prozess startet
  trotzdem neu; (I-2) jedes Profil konnte die Kanäle des Kontos ändern und so die Benachrichtigungen mit Titeln anderer
  Profile auf sein Gerät umleiten – Kanaländerungen verlangen jetzt das Hauptprofil (403 `primary_profile_required`,
  Vertragstest); (I-3) der Transcoding-Anteil sah nur einen Tag, weil Wiedergabesitzungen nach 24 h gelöscht wurden –
  beendete Sitzungen bleiben 400 Tage; (I-4) ein Fehler beim Sichern der alten Datenbank vor der Wiederherstellung
  blockierte jeden Start – jetzt werden die Dateien ersatzweise verschoben; (I-5) «Abbrechen» für fehlgeschlagene
  Jobs antwortete 404 – erlaubt. Klein: Wiederholung einer fehlgeschlagenen Zustellung, scrypt-Arbeitsfaktor
  begrenzt, `git describe`-Versionen, E-Mail-Adresse folgt dem Konto, Versuchslimit und generische Meldung bei
  Testnachrichten, `QUIT`-Fehler nach angenommener Mail, begrenzte Namenssuche der Sicherung, Feed-URLs im Manifest,
  gemeinsame Helfer (`netguard`, Bot-Token-Form, TLS-Modi), drei ungenutzte Abfragen und der Push-Fehlerzähler
  entfernt.
- **Web (wichtig):** Schlüssel, SMTP-Passwort, Bot-Token und TMDB-Prüfung laufen über `useTransientMutation` (kein
  Secret im Query-Cache); die Fehlerliste des Dashboards hat stabile Schlüssel und meldet nur «n neue Fehler»; der
  Log-Scan kennt alle Fake-Secrets des Laufs (YouTube-Schlüssel, Gastpasswörter, Sitzungs-Cookie) und der E2E-Server
  loggt auf `debug`. Klein: alte Fehlermeldungen verschwinden beim nächsten Versuch, Neustart-Seite gibt nach 90 s
  auf, Abmelden beendet das Push-Abo des Geräts, `pushsubscriptionchange` im Service Worker, fehlgeschlagener Chunk
  des Ankündigungsdialogs reisst die Seite nicht mit, Hinweis ohne Bot-Namen, `StatTile` statt lokaler Kacheln,
  doppelte E2E-Helfer zusammengelegt.
- **Offen gelassen (M10 Härtung):** Zustellungen, deren Einreihung nach dem Einfügen scheitert, bleiben `queued`;
  der Assistent trägt Passwort und TMDB-Schlüssel noch als Mutationsvariablen (Vor-M8-Code); Update-Badge-Daten gehen
  auch an Kinderprofile des Hauptkontos (die Oberfläche zeigt es nur dem Hauptprofil); Feldnamen bei `env_wins`
  weichen von den Formularfeldern ab (Werte aus `.env` sind in der Oberfläche ohnehin gesperrt); ein neues Profil sieht
  die ganze Ankündigungs-Historie (M-8); Push-Abos mit 401/403 werden nicht gelöscht und `CreatePushSubscription` hält
  `vapidMu` nicht (M-12); ein endgültig fehlgeschlagener Job steht in «fehlgeschlagen», aber nicht im Fehlerring (M-14);
  Nits N-5 bis N-10 (Sitzungsnotizen).

### Abweichungen und Entscheide während M8

- **Hauptprofil-Regel für Kanäle** (Review I-2), **400 Tage Wiedergabesitzungen** (I-3), **Neustart per `exec`**,
  **Feed-URLs bleiben in Sicherungen ohne Schlüssel**: im Entscheidungsprotokoll vom 21. Oktober 2026.
- **Multipart-Upload im strict server:** oapi-codegen reicht `multipart/form-data` als `*multipart.Reader`; die
  Passphrase muss vor der Datei kommen; der Download ist ein Binär-Handler (Regel 6).
- **`AdminSettingsUpdate.clear`** statt JSON-null (weder Go- noch TypeScript-Codegen unterscheiden null von fehlend).
- **Statistik-Abfragen** aggregieren vorab und laufen parallel (Faktor 3–4 gegenüber dem Entwurf).
- **Fortschrittsereignisse tragen das Gerät** (`progress_events.device_id` aus dem Geräte-Cookie); vorher blieb die
  Spalte für Browser leer, die Geräteverteilung (A-8) wäre leer geblieben.
- **Fehlgeschlagener Trakt-Abruf** wird als Error protokolliert (Fehlerring, A-3).
- **Update-Prüfung ohne Manifest-URL** liest das echte GitHub-Manifest 60 s nach dem Start; im E2E-Lauf zeigt der
  Mock standardmässig 404, damit kein Badge auf jeder Seite erscheint.
- **E-Mail-Versand mit `tls: none`** sendet Zugangsdaten nur an localhost (Go-SMTP-Client); echte Server brauchen
  STARTTLS oder TLS.
- **Commit-Trailer:** die Lanes nennen das Modell, das die Arbeit gemacht hat (Opus 5.5 bzw. Fable 5.1).

### Nicht in M8 (Plan) und offene Punkte für M9

1. **Echte Zugangsdaten: am 23. Oktober 2026 von Marco geprüft.** E-Mail läuft mit seinem SMTP-Konto
   (`mail.nerdboxmail.com:587`, STARTTLS, Zugangsdaten in `deploy/.env`). Web-Push am Android-Handy und die
   QSV-Erkennung auf CT 190 stehen noch aus.
2. **Beschaffungsstatus** (`acquisition`) hatte Modell, Kanalwahl und Hook, aber nie einen Erzeuger; mit dem
   Zuschnitt von M9 ist der Kanal am 22. Oktober 2026 ersatzlos entfernt worden (siehe M9, Schritt 4).
3. **Release-Manifest:** die Update-Prüfung liest `https://github.com/SlouchCat/slouchcat/releases/latest/download/manifest.json`;
   das Veröffentlichen gehört zu M10.
4. **Verdichtung alter `progress_events`** (Plan 3.2, 90 Tage) ist nicht gebaut; die Statistik liest Rohdaten.
5. **Android:** Gerätecheckliste `docs/perf/M8.md` 6 und die offenen Punkte aus M5 bis M7. Der O-6-Langzeittest
   ist am 23. Oktober 2026 bei Tag 3 abgeschlossen worden (`docs/perf/M5-o6-langzeittest.md`).
6. Offen gelassene Review-Punkte (oben) für M10.


## Meilenstein M7 – Entdecken und Kuratierung

Vorab geklärt mit Marco (21. Oktober 2026, Entscheidungsprotokoll Frage 9, Teil AN-3): die Reihen «Trending bei
Trakt» und «Beliebt bei Trakt» zeigen die ersten 20 Treffer aus der eigenen Bibliothek und werden unter 5 Treffern
ausgeblendet; Trakt wird nur über einen Server-Schlüssel angebunden (`SLOUCHCAT_TRAKT_CLIENT_ID` in `deploy/.env`,
Anleitung in `deploy/README.md` und `.env.example`), kein Login je Profil, kein Scrobbling. Die Architekturentscheide
stehen in ADR 0008 (`docs/adr/0008-entdecken-suche-trakt.md`): Suchindex mit FTS5 über eine Inhaltstabelle, kleiner
Query-Builder in `visibility`, acht Startseiten-Reihen mit gespeicherter Reihenfolge, Karussell nur aus echten Picks
(der Platzhalter aus M1a entfällt), Trakt-Listen als eigene Tabelle mit Verschneidung je Profil über `visible_items`,
Benachrichtigungen über Hooks von Scanner und Feed-Abruf in einem neuen Paket `notify` (vorab in der Allowlist von
Regel 2). Der Entwurf liegt in den Sitzungsnotizen (`m7-design.md`). Die Umsetzung lief wie in M5/M6 auf einer
gemeinsamen Basis (Migration 00015, Vertrag 0.8.0 mit 109 Operationen, Modelltypen, 501-Stubs) mit fünf
Executor-Agenten (Opus) in Scratchpad-Kopien (A Suche und Listen, B1 Admin und Sammlungen, B2 Trakt,
Benachrichtigungen, Offline, C1 Web Zuschauer, C2 Web Admin), danach zwei Review-Agenten und zwei Korrektur-Agenten.
Commits mit Bereich im Titel:

| Schritt | Commit | Inhalt |
|---|---|---|
| Vorab | `docs(decisions)` `671b5b8` | Antwort auf Frage 9, Teil AN-3 |
| Basis | `feat(api,store,model)` `1a48db5`, `docs(adr)` `fbef9ab`, `fix(store)` `b39c09b`, `feat(api)` `0850a75`, `test(testdata)` `a7e9dc0`, `test(library,transcode,web)` `43a016a` | Vertrag 0.8.0 (28 neue Operationen), Migration 00015 (`watchlist`, `favorites`, `collections`, `collection_items`, `home_rows`, `item_genres`, Suchindex, `trakt_lists`, `notifications`), Konfiguration und Redaction für die Trakt Client ID, Schema-Test I-7, Suche ohne Text (Genre-Link), `{tmdb-NNNN}`-IDs an sieben Testmedien für den Trakt-Mock |
| 1 Cat's Empfehlungen | `feat(admin,metadata,api)` `15f1753`, `feat(web)` `d63f580`, `c0e4337` | Picks für alle oder einzelne Profile, Reihenfolge, Notiz, Zeitraum; Karussell mit Notiz; Altersstufe über `visible_items` |
| 2 Reihen | `feat(visibility,discover,api)` `e8d06c0`, `15f1753`, `c0e4337`, `d63f580` | Weiterschauen, Neu hinzugefügt, Merkliste je Profil (E-5), Sammlungen aus TMDB-Reihen (`belongs_to_collection`) und manuell (E-6), Genres, Trakt; Reihenfolge und Ausblenden durch den Hauptbenutzer, höchstens acht, keine leeren (E-9) |
| 3 Suche | `e8d06c0`, `c0e4337`, `perf(store)` `360036f` | FTS5 über Titel (de/en, Original), Autor, Sprecher, Reihe, Personen, Sammlungen ab dem zweiten Zeichen; Filter Genre, Jahr, Altersfreigabe, Medientyp, Verfügbarkeit lokal/Download (E-4) |
| 4 Trakt | `feat(trakt,metadata,notify,library,offline,admin,api)` `060ee3f` | Reines Paket `trakt`, täglicher Job über `ratelimit`, Ausfall leert die Listen (I-7), Admin-Status und «Jetzt aktualisieren» |
| 5 Favoriten, Benachrichtigungen | `060ee3f`, `c0e4337` | Favoriten für Serien und Podcasts, In-App-Eingang mit Zähler, Hooks nach Scan-Batch und Feed-Abruf, Prüfung je Profil über `visibility` (5.5), `Dispatcher` für M8; die Auto-Download-Regel folgt den Favoriten statt dem Hörverlauf (O-3) |
| Storybook | `test(web)` `31bbfdf` | Baselines der neuen Komponenten |
| DB-Stand | `test(store,testdata)` `d7237c5`, `0acab29` | `testdata/db/M7.sql`, `TestFrozenM7StateCoversM7Data` |
| Review-Korrekturen | `perf(store)` `360036f`, `fix(web)` `fb67b70`, `fix(visibility,discover,notify,metadata,trakt,admin,offline,api)` `421bf84` | siehe unten |
| Messwerte | `docs(perf)` `0acab29`, `17d28d9`, `9d92b5e` | `docs/perf/M7.md` (inkl. erster Lauf gegen das echte Trakt); O-6-Langzeittest Tag 1 |
| Verifier-Korrekturen | `test(visibility)` `bd5de19`, `docs(status,perf)` | Regressionstest «höchstens 20» für die Trakt-Reihen; Messung mit allen acht Reihen; Doku |

### Definition of Done (Plan M7 plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| E-1 Reihenfolge Karussell, Weiterschauen, Neu hinzugefügt, Merkliste, Sammlungen, Genres | PASS: Standardreihenfolge in `home_rows` (Migration), `/home` liefert sie, leere entfallen | `go test ./internal/discover -run TestHome`, `go test ./internal/api -run TestContractChildProfiles` (Subtest home), `web/e2e/home.spec.ts` |
| E-2 Pick für alle und für ein Profil; Reihenfolge per Maus und Tastatur; Notiz sichtbar; vor Start und nach Ende unsichtbar | PASS: Admin-Seite `/admin/picks` per Tastatur und Maus, Notiz im Karussell, Zeitraum mit Fake-Uhr im Server und mit echten Zeitfenstern im E2E | `go test ./internal/visibility -run TestPicks`, `go test ./internal/api -run TestContractAdminPicks`, `web/e2e/admin-picks.spec.ts`, `home.spec.ts` |
| E-3 FSK-18-Pick «für alle» fehlt bei P0–P16, erscheint bei P18 | PASS, Negativtest: P12 sieht den FSK-18-Pick nicht (Vertragstest und E2E mit Kinderprofil) | `go test ./internal/api -run TestContractChildProfiles`, `web/e2e/admin-picks.spec.ts` (E-2/E-3) |
| E-4 2 Zeichen finden Titel, Person, Sammlung; jeder Filter einzeln und kombiniert (ausser «in Beschaffung», M9); < 200 ms p95 bei 10 000 Titeln | PASS: Titel, Person (nur über sichtbare Rolle), Sammlung (nur mit sichtbarem Mitglied); Filter einzeln und kombiniert; 50'570 Titel: p95 102.0 ms nach dem Scan mit allen acht Reihen (Median aus 3, Verifier), 55.6 ms im `scanbench` | `go test ./internal/visibility -run TestSearch`, `go test ./internal/api -run TestContractChildProfiles` (search), `web/e2e/search.spec.ts`, `docs/perf/M7.md` 1 |
| E-5 Merkliste je Profil getrennt; hinzufügen/entfernen; Reihe erscheint und verschwindet | PASS | `go test ./internal/discover -run TestWatchlist`, `web/e2e/watchlist.spec.ts` |
| E-6 TMDB-Reihe (3 Filme) → Sammlung; manuelle Sammlung; Mitglieder und Zähler nur sichtbar | PASS | `go test ./internal/metadata -run TestMatchCollection`, `go test ./internal/api -run 'TestContractAdminCollections|TestContractChildProfiles'`, `web/e2e/admin-collections.spec.ts`, `collection.spec.ts` |
| E-7 Trakt-Mock: nur Bibliothekstitel, max. 20, täglicher Lauf (Zeitplan-Test), AN-3 | PASS gegen den Mock (nur Bibliothekstitel, höchstens 20 in Listenreihenfolge, Zeitplan mit Fake-Uhr); echter Lauf mit Marcos Client ID: 200 Einträge je Liste, kein Fehler, ID nicht im Log; Verschneidung mit der echten Bibliothek folgt auf CT 190 | `go test ./internal/metadata -run 'TestTraktSchedule|TestTraktRefresh'`, `go test ./internal/visibility -run 'TestTraktRowIntersection|TestTraktRowAtMostTwenty'`, `web/e2e/home.spec.ts`, `docs/perf/M7.md` 4 |
| E-8 Favorit, neue Folge → In-App-Meldung < 2 min (Kanäle M8) | PASS: 30.6 s (Chromium) / 31.1 s (Firefox) von der Dateikopie bis zum Zähler; P6 erhält für eine Folge über seiner Stufe weder Eintrag noch Dispatcher-Aufruf | `web/e2e/notifications.spec.ts`, `go test ./internal/notify`, `go test ./internal/api -run TestContractNotifications` |
| E-9 ≤ 8 Reihen, keine leere; Umordnung durch den Hauptbenutzer wirkt | PASS | `go test ./internal/api -run TestContractHomeRows`, `web/e2e/admin-home-rows.spec.ts`, `home.spec.ts` |
| I-7 Trakt 503 → nur die zwei Reihen fehlen; kein Trakt-Konto je Profil | PASS: Schema-Test, 503 leert die Liste, ohne Schlüssel oder nach 48 h ohne Erfolg ebenfalls keine Reihen | `go test ./internal/api -run TestContractNoTraktPerProfile`, `go test ./internal/metadata -run 'TestTraktRefresh|TestTraktRowsGoWithoutClientID'`, `web/e2e/home.spec.ts` |
| Startseiten-API < 300 ms p95 mit allen Reihen und Referenzgrösse | PASS auf dem Entwicklungsrechner: p95 160.7 ms nach dem Scan mit allen acht belegten Reihen (Median aus 3, Messung des Verifiers; ohne Genres 85.5 ms), 229.9 ms während des Erst-Scans; Median aus 3 statt 5 Läufen; CT 190 nicht gemessen (mit dem Faktor 2.5 aus M3 läge die Startseite bei rund 400 ms) | `docs/perf/M7.md` 1a und 1b |
| Kinderprofil-Vertragstest 10.2 über alle neuen Operationen | PASS: 109 Operationen (Picks nur Admin, Merkliste und Favoriten je Profil, Suche per POST, Trakt-Reihen, Benachrichtigungen mit Dispatcher-Mock) | `go test ./internal/api -run 'TestContract'` |
| Tastaturtest je neue Seite (6.2 Pkt. 3) | PASS: Startseite, Suche, Merkliste, Sammlung, Benachrichtigungen, Detail-Knöpfe, `/admin/picks`, `/admin/collections`, `/admin/home-rows` | die genannten Specs |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M7.sql`; alle Stände M1a bis M7 migrieren bis 00015; 00015 gegen M6.sql geprüft (Rückfüllen, Trigger, Integritätsprüfung des Index) | `go test ./internal/store -run 'TestFrozen|TestMigration00015|TestDumpRoundTrip'` |
| Messwerte (6.2 Pkt. 5) | `docs/perf/M7.md`; Gerätecheckliste Desktop Chromium und Firefox bestanden, Android ausstehend (Marco, nach dem Merge), Apple ungeprüft (Entscheid 2); LCP (P-10) in M7 nicht neu gemessen | `docs/perf/M7.md` 5 |
| O-6-Langzeittest aus M5 | **läuft, Abschluss ausstehend**: Desktop Chromium und Firefox Tag 0 und Tag 1 bestanden; Tag 30 ist der 19. November 2026, Android startet mit dem Image nach dem Merge | `docs/perf/M5-o6-langzeittest.md` |
| `task ci` grün (6.2 Pkt. 2) | exit 0 (21. Oktober 2026, Stand `0acab29`): gen, gen:check, lint 0 issues (golangci-lint, itemsaccess, vet, eslint, stylelint, tsc, prettier), Go `-race` alle 26 Pakete inkl. `trakt` und `notify`, Vitest 464 (+ 4 + 2), Build, Playwright 330 von 330 in Chromium und Firefox, Storybook 133 Screenshots; danach nur Doku, der Test «höchstens 20» und der Merge von `main` (Go-Testlimit 30 min) | `sg docker -c 'task ci'`, Protokoll `task-ci-1.log` im Scratchpad der Session |
| Code-Review | Server 22 Befunde (1 kritisch, 1 wichtig, 9 klein, 11 Nits; 4 Go-spezifisch, 2 teilweise), Web 31 Befunde (0 kritisch, 2 wichtig, 11 klein, 18 Nits); kritisch, wichtig und klein behoben ausser Web K4, Nits teils (siehe unten) | Sitzungsnotizen `m7-review-server.md`, `m7-review-web.md`, `m7-fix-server-notes.md`, `m7-fix-web-notes.md` |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen»: O-6 Tag 30 erst am 19. November; Gerätecheckliste Android ausstehend, Apple ungeprüft; E-7 «höchstens 20» ohne eigenen Test (danach ergänzt, `bd5de19`); Abschnitt 1a der Messwerte zählte nur sieben Reihen (danach mit allen acht nachgemessen). Eigene Läufe: Vertragstest `-race` ok (109 Operationen), Pakete visibility, discover, notify, trakt, metadata ok, Store-Tests mit M1a bis M7.sql ok, Lint grün, neun M7-Specs in Chromium und Firefox 46 von 46, Messung mit acht Reihen; Korrekturen am Bericht übernommen | Sitzungsnotizen `m7-verifier.md` |

### Befunde der Review-Passage und ihre Behebung

- **Server (kritisch):** die Trigger des Suchindex suchten FTS5-Zeilen über nicht indizierte Spalten, ein Vollscan
  je Ereignis (34 ms bei 300'000 Zeilen; ein Podcast-Abruf mit 2'000 bekannten Episoden hätte den einzigen Schreiber
  minutenlang belegt). Die Texte liegen jetzt in `search_docs` mit Indizes, `search_index` ist eine FTS5-Tabelle mit
  externem Inhalt (per Rowid), UPDATE-Trigger feuern nur bei geändertem Text: 0.19 ms je geändertem Titel bei
  350'000 Indexzeilen (`docs/perf/M7.md` 2). Migration 00015 ist auf keiner laufenden Instanz angewendet und wurde
  darum direkt angepasst.
- **Server (wichtig):** ohne Client ID blieben die Trakt-Reihen mit alten Listen stehen; jetzt werden die Listen
  geleert und Reihen älter als 48 h nie gezeigt.
- **Server (klein):** Picks werden vor dem Limit entdoppelt (Hero-Vorladen stimmt mit dem Karussell überein); keine
  Zählung für die Merkliste-Reihe; eine Abfrage je Scan-Batch für den Folgen-Hook; Podcasts melden nur Episoden, die
  neuer sind als die neueste bekannte, höchstens 50 je Abruf, gelesene Einträge verfallen nach 90 Tagen;
  `null` im PATCH der Picks unabhängig von der Schreibweise; Suchwörter mit einem Zeichen neben längeren werden
  ignoriert, höchstens acht; `maxRating`, Jahre und Genre werden geprüft (422); der Trakt-Client folgt keiner
  Weiterleitung auf einen anderen Host; der Vertragstest duldet kein 501 mehr. Nits: der Filter «lokal» prüft die
  Kinder über `visible_items` (bei einem Podcast war das beobachtbar), «alle gelesen» nur sichtbare Einträge,
  Prüfungen in der Transaktion, eine Abfrage für Sammlungsmitglieder, Zählung und Seite in einer Lesetransaktion,
  30-s-Grenze um die Hooks.
- **Web (wichtig):** das Suchfeld folgt der URL (der Link «Suche» leert eine Suche); der Mitglieder-Dialog lässt erst
  nach dem Laden der gespeicherten Mitglieder wählen (kein Verlust von Mitgliedern).
- **Web (klein):** 404 gewinnt über gecachte Sammlungen; Umordnen der Picks serialisiert mit Rücksetzen bei Fehler;
  Sammlungsänderungen invalidieren Detail, Sammlung und Suche; `?add=` liest den Titel über die Admin-Abfrage;
  E2E-Resets schlagen laut fehl, der Trakt-Mock wird je Test zurückgesetzt, Reste des E-8-Tests werden vor dem Scan
  entfernt, Umordnen per Maus und kombinierte Suchfilter getestet. Nits: Escape im leeren Suchfeld geht zurück,
  gesprochene Beschriftungen aus den Locales, Randfälle der Such-URL, `aria-busy`, dauerhafte Statusbereiche, das
  Kürzel `/` beachtet `defaultPrevented`, der Eingang folgt dem Zähler.
- **Nicht umgesetzt (Server):** n9 (`setHomeRows` nimmt die Reihenfolge aus dem Array, das Feld `position` im Body
  wird nicht gelesen), n10 (Durchsuchen ohne Medientyp liefert auch Folgen und Episoden), n11 (Sprache der Kommentare
  in `deploy/.env.example`); Begründungen in `m7-fix-server-notes.md`.
- **Nicht umgesetzt (Web):** K4 (links/rechts in den Jahresfeldern, «Jahr bis» per Pfeil schwer erreichbar), N2
  (Zähler-Abfrage beim Start), N4, N11 (Sekunden und Sommerzeit bei `datetime-local`), N12 (404-Zustand ausserhalb
  der räumlichen Navigation, wie auf der Detailseite), N14, N18; Begründungen in `m7-fix-web-notes.md`.

### Abweichungen und Entscheide während M7

- **Kein Platzhalter-Karussell mehr:** ohne Picks gibt es kein Karussell (E-9 «keine leeren Reihen»); das E2E-Setup
  legt einen Basis-Pick an. Nach dem Update sieht Marco das Karussell erst, wenn er unter «Cat's Empfehlungen» Titel
  wählt.
- **Suche ohne Text:** der Vertrag erlaubt eine Suche nur mit Filtern (Genre-Link der Startseite); ohne Text und
  ohne Filter antwortet der Server 422.
- **Suche:** Titeltreffer kommen nur aus Titelzeilen; Personen und Sammlungen füllen eigene Abschnitte. Eine Suche
  «Toy Story 3» sucht nach «Toy Story» (einstellige Wörter neben längeren entfallen). `maxRating` lässt unbekannte
  Freigaben nie durch.
- **Podcast-Regel:** «neue Episoden» gelten ab der neuesten Episode, die beim Favorisieren schon bekannt war (oder
  der neuesten gestarteten); mit dem Zeitpunkt des Favorisierens allein hätte ein Feed mit alten Datumsangaben nie
  etwas geladen.
- **Detailseite:** «Merken», «Favorit» und «Zu Cat's Empfehlungen» stehen in einer zweiten Knopfreihe; die
  Kopfnavigation scrollt bei vielen Einträgen seitwärts; der Eingang ist ein Text mit Zähler (kein Glockensymbol).
- **E-8 im E2E:** die Spec kopiert eine Folge der «Intro Show» unter neuer Nummer in `testdata/media/TV` und
  entfernt sie danach; Reste räumt das globale Setup vor dem Scan weg.
- **Testmedien:** sieben Titel tragen `{tmdb-NNNN}` im Ordnernamen (Trakt-Mock); bestehende `testdata/media` müssen
  mit `task testdata:media` neu erzeugt werden (die alten Ordner bleiben sonst liegen).
- **`pickUpdateNulls`:** der generierte Code unterscheidet bei `updateTopPick` «null» nicht von «fehlt»; eine kleine
  Middleware liest den Body vorher (Go-spezifisch nach 2.5: Grenze von oapi-codegen).

### Nicht in M7 (Plan) und offene Punkte für M8

1. Trakt: die Client ID steht in `deploy/.env` (Marco, 21. Oktober 2026), der echte Abruf ist geprüft
   (`docs/perf/M7.md` 4); die Verschneidung mit der echten Bibliothek auf CT 190 nach dem neuen Image ansehen.
   Einstellungsseite für Schlüssel: M8.
2. Benachrichtigungskanäle (E-Mail, Web-Push, Telegram) hängen am `notify.Dispatcher` (M8); dort den Versand über
   die Job-Queue entkoppeln.
3. O-6-Langzeittest: Tag 3 (23.10.), Tag 8 (28.10.), Tag 30 (19.11.) auf dem Desktop; Android nach dem Merge.
4. Android: Gerätecheckliste `docs/perf/M7.md` 5 und die offenen Punkte aus M5 und M6.
5. **Startseite und Suche auf CT 190 messen** (`measure-m7-home-genres.sh`): mit dem Faktor 2.5 aus M3 lägen sie
   über den Grenzen (rund 400 ms bzw. 260 ms p95); falls ja, Zwischenspeicher für «Genres» und «Sammlungen» und eine
   begrenzte Trefferzählung. Filter «in Beschaffung» folgt in M9.
6. Web-Nits aus dem Review (siehe oben); Weiter offen aus M6 und M5 unverändert.

## Meilenstein M6 – Hörbücher und Podcasts

Vorab geklärt mit Marco (20. Oktober 2026, Entscheidungsprotokoll Frage 9, Teil AN-2): jede Hörbuch- und
Podcast-Bibliothek trägt eine **Standard-Altersstufe**, einzelne Titel dürfen nur strenger gestellt werden, und
Podcasts oder Episoden mit `itunes:explicit=true` gelten als **FSK 18**. Der Trakt-Teil (AN-3) wurde vor M7 beantwortet.
Echte Testdaten liegen schreibgeschützt auf dem NAS (`/mnt/nerdnas/medien/Audiobookshelf/Hörbücher`, 88 M4B in
Audiobookshelf-Struktur, und `…/Podcast` mit den Feed-URLs von Marcos Abos); die CI nutzt nur einen lokalen Mock-Feed.
Die Architekturentscheide stehen in ADR 0007 (`docs/adr/0007-audio-modell.md`): ein Hörbuch ist **ein** Titel mit
geordneten Teilen auf einer buchweiten Zeitachse, Kapitel liegen in einer eigenen Tabelle, mehrteilige Bücher streamen
immer als HLS über eine Concat-Quelle, Podcasts sind Feed-Container, deren Episoden über den Server gestreamt und
geladen werden, und es gibt kein Paket `audio` mit Datenbankzugriff (Regel 2 unverändert; reines Paket `feed`).
Der Entwurf liegt in den Sitzungsnotizen (`m6-design.md`, Abschnitt 6 mit den Abweichungen). Die Umsetzung lief wie
in M5 mit drei Executor-Agenten (Opus) in Scratchpad-Kopien (A Hörbücher, B Podcasts und Offline-Audio, C Web) auf
einer gemeinsamen Basis (Migration 00014, Vertrag 0.7.0 mit 81 Operationen, Modelltypen, Stubs); danach zwei
Review-Agenten und zwei Korrektur-Agenten. Commits mit Bereich im Titel:

| Schritt | Commit | Inhalt |
|---|---|---|
| Vorab | `docs(decisions)` `81b6f5e`, `test(testdata)` `644e563` | Antwort auf Frage 9 (AN-2); Testmedien: M4B mit 12 Kapitelmarken und eingebettetem Cover, MP3-Ordner mit 10 Teilen und `cover.jpg`, drei Podcast-Episoden und `testdata/podcasts/feed.xml.tmpl` (Episode 3 explicit) |
| Basis | `feat(api,store,model)` `6c485e3`, `docs(adr)` `181abe9` | Vertrag 0.7.0 (Bibliotheksarten `audiobooks`/`podcasts` mit `defaultRating`, `updateLibrary`, `listPodcasts`, `createPodcast`, `deletePodcast`, `refreshPodcast`, `listPodcastEpisodes`, Audio-Felder an `ItemRef`/`ItemDetail`, `PlaybackInfo.mediaKind`/`parts`, `playbackRate`, Kapitel im Manifest); Migration 00014 (`libraries` und `downloads` neu aufgebaut, Audio-Spalten an `items`, `media_files.part_index`, `chapters`, `progress.playback_rate`, Trigger für Episoden); ADR 0007 |
| 1 Hörbücher | `feat(library,transcode,playback,metadata)` `2f277e6` | Scanner für Audio (M4B je Buch, Ordner als Buch mit Teilen), Metadaten aus `metadata.json` > Tags > Ordnernamen, buchweite Kapitel nach der Probe aller Teile, Cover aus Ordnerbild oder eingebettetem Bild, Tags und Cover-Extraktion in `transcode`, Concat-Quellen, Audio-Pipeline mit echtem ffmpeg geprüft, Decide für Audio (Direct Play für AAC/MP3-Einzeldateien, sonst Audio-HLS; mehrteilig immer HLS), Audio-MIME-Typen, Geschwindigkeit je Profil und Titel |
| 2 Podcasts, Offline-Audio | `feat(metadata,offline,admin,playback,api)` `c585e0b` | Paket `feed` (RSS 2.0 mit iTunes-Namensraum), Abonnieren mit synchronem Erstabruf, Job `podcast.fetch` mit bedingtem GET, Poller, Episoden nach GUID, explicit → 18, Enclosure-Proxy mit `Range`, `updateLibrary` (Standardstufe zieht Titel mit Quelle `library` nach), Stufe unter dem Standard → 422, Admin-Abos, `listPodcastEpisodes`, Audio-Downloads (Buch über alle Teile, Episode aus der Enclosure in den Cache), Manifest mit Kapiteln und `audio/mp4`, Auto-Download neuer Episoden gehörter Podcasts, Vertragsfixture mit Hörbüchern, Mehrteiler, Podcast mit explicit- und Enclosure-only-Episode |
| 3 Web | `feat(web)` `866a452`, `test(web)` `7f80e72` | Audio-Player im Design-System (`ui/AudioPlayer`, Kapitel, Geschwindigkeit 0.5–3.0, Sleep-Timer, Tastatur), Detailseiten Hörbuch/Podcast/Episode, quadratische Cover, Bibliotheksformulare mit vier Arten und Standardstufe, `/admin/podcasts`, Offline-Audio (Manifest mit Kapiteln, Rate lokal), Mock-Feed-Server und sechs neue Playwright-Specs; Screenshot-Baselines |
| DB-Stand | `test(store,testdata)` `a4f423b` | `testdata/db/M6.sql`, `TestFrozenM6StateCoversM6Data` |
| Review-Korrekturen | `fix(web)` `ad3f892`, `fix(web)` `c2d890a`, `fix(metadata,offline,playback,transcode,library,admin)` `1362e1a` | siehe unten |

### Definition of Done (Plan M6 plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| H-1 M4B mit 12 Kapiteln und Ordner mit 10 MP3: Kapitelzahl exakt, Start ±1 s; Autor, Sprecher, Cover | PASS: Fixture-Scan liefert 12 bzw. 10 Kapitel mit Start ±1 s, Autor/Sprecher/Reihe/Band, Cover eingebettet bzw. aus dem Ordner; Detailseite zeigt Autor, Sprecher und Cover; echte Sammlung: 88 Bücher, 10 025 Kapitel, Kapitelzahl bei allen 88 identisch mit Audiobookshelf (zweimal gemessen, zuletzt auf `0c1a0f1`; das längste Buch mit 544 Kapiteln bleibt vollständig) | `go test ./internal/library -run TestScanAudiobookFixtures`, `web/e2e/audiobook.spec.ts`, `docs/perf/M6.md` 1 |
| H-2 lokaler Feed-Server: neue Episode erscheint < 65 min | PASS: Abruf alle 55 min (Poller mit Fake-Uhr), bedingtes GET, Mock-Feed in Playwright (Episoden 1–2, Kontrollendpunkt auf 3, «Jetzt abrufen» → Episode 3 erscheint); echte Feeds SRF «Echo der Zeit» und «Bad Friends» in 0.21 bzw. 0.25 s abonniert | `go test ./internal/metadata -run 'TestQueueDuePodcasts|TestFetchPodcast'`, `web/e2e/podcast.spec.ts`, `docs/perf/M6.md` 2 |
| H-3 Fortschritt mitten im Kapitel geräteübergreifend ±2 s; Geschwindigkeit 0.5–3.0 je Titel gespeichert | PASS: Position aus dem zweiten Browserkontext ±2 s, Geschwindigkeit 2.0 nach Neuladen und im zweiten Kontext; offline je Profil gespeichert und beim Abgleich mit dem Serverwert zusammengeführt | `web/e2e/audiobook.spec.ts`, `go test ./internal/playback -run TestReportPlaybackRate`, `OfflinePlayer.test.tsx` |
| H-4 Vertragstest 10.2 mit Hörbuch- und Podcast-Operationen; Audio-Download trägt `allowed_profile_ids` | PASS: 81 Operationen (admin 33, scoped 25, account 15, public 8); explicit-Episode und explicit-Podcast (Kanal `itunes:explicit`, Episode erbt 18) für P12/P16 unsichtbar und per ID 404 (Detail, Play, Stream, Episodenliste, Download-Optionen, Downloads, Bilder), Abos nur für das Hauptprofil des Hauptkontos; `allowed_profile_ids` auf Audio-Downloads | `go test ./internal/api -run 'TestContractCoversEveryOperation|TestContractChildProfiles|TestContractAudio'` |
| O-1 (Audio) Hörbuch und Episode in 3 Stufen, Grösse ±10 % der Schätzung | PASS: Hörbuch (AAC-Kopie in allen Stufen) −4.0 %, Episode high/medium/low −0.6/+1.1/+2.6 % in Chromium und Firefox | `web/e2e/audio-download.spec.ts`, `docs/perf/M6.md` 3 |
| O-3 (Podcast) neue Episode lädt automatisch; Max.-Anzahl | PASS Desktop: Regel «Neue Episoden gehörter Podcasts», Fortschritt auf Episode 2, Feed auf 3 → Sync legt Episode 3 an, Episode 1 nicht; «nur WLAN» und Android wie in M5 ausstehend | `web/e2e/podcast-auto-download.spec.ts`, `go test ./internal/offline -run TestPodcastAutoDownloads` |
| Flugmodus-Test (DoD): geladenes Hörbuch mit Kapitelsprung, Chromium und Firefox | PASS: Download, Flugmodus, Wiedergabe, Shift+→ und Kapitelmenü (Ziel −0.5/+2 s, die Spec prüft die Position nach dem Sprung im laufenden Element), Fortschritt nach Wiederverbindung im zweiten Kontext ±10 s | `web/e2e/audio-offline.spec.ts` (beide Projekte) |
| Feed-Abruf gegen lokalen Test-Feed, kein Netz in CI | PASS: Go über `httptest`, Playwright über `web/e2e/feed-server.mjs` (Port App-Port − 2); private und Loopback-Ziele nur für Feeds, deren Host selbst lokal ist (`netguard`) | `go test ./internal/feed ./internal/netguard ./internal/metadata` |
| Tastaturtest je neue Seite (6.2 Pkt. 3) | PASS: Hörbuch-Detail, Podcast-Detail, Episoden-Detail, Audio-Player (online und offline), `/admin/podcasts` (Abo-Dialog, Pfeiltasten zwischen den Zeilen, Zurück), Bibliotheksformular mit Audio-Arten und Standardstufe (`/admin/libraries` und Assistent `/setup`) | `audiobook.spec.ts`, `podcast.spec.ts`, `admin-podcasts.spec.ts`, `admin-libraries.spec.ts`, `setup.spec.ts`, `audio-offline.spec.ts` |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M6.sql`; alle Stände M1a bis M6 migrieren bis 00014; 00014 gegen M5.sql geprüft (Bibliotheken, Downloads, Grabsteine, Trigger) | `go test ./internal/store -run 'TestFrozen|TestMigration00014'` |
| Messwerte (6.2 Pkt. 5) | `docs/perf/M6.md` (Scan der echten Sammlung, echte Feeds und Proxy, O-1-Grössen, Gerätecheckliste) | |
| `task ci` grün (6.2 Pkt. 2) | exit 0 (21. Oktober 2026, Stand `9abd7f3`): gen, gen:check, lint 0 issues (golangci-lint, itemsaccess, vet, eslint, stylelint, tsc, prettier), Go `-race` alle 24 Pakete inkl. `feed` und `netguard`, Vitest 414 (+ 4 + 2), Build, Playwright 292 von 292 in Chromium und Firefox, Storybook 115 Screenshots plus ein Abdeckungstest unverändert. Vorher zwei Läufe mit exit 1: `watch-limit` Firefox einmal rot (M4-Test, sofortige Wiederholung grün) und Startseiten-Specs, die einen Titel aus der vollen 20er-Reihe «Neu hinzugefügt» erwarteten (behoben in `9abd7f3`: das E2E-Setup scannt die Audio-Bibliotheken vor den Video-Bibliotheken) | `task ci`-Protokolle `task-ci-3.log` bis `task-ci-6.log` im Scratchpad der Session |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (Android/Apple ausstehend, `task ci` damals ohne exit 0, Tastaturtests Bibliotheksformular und Podcast-Tabelle, Kapitelgrenze 500 kappte ein echtes Buch, kein HLS-Test des MP3-Buchs); alle Code-Ausnahmen danach behoben (`0c1a0f1`, `9abd7f3`: Grenze 5000 mit Test für 544 Kapitel, explicit-Podcast in der Vertragsfixture, Tastaturtests `/admin/libraries`, `/setup`, `/admin/podcasts`, MP3-Buch über HLS über eine Dateigrenze), Messung der echten Sammlung und der Feeds auf `0c1a0f1` wiederholt, Doku korrigiert | Sitzungsnotizen `m6-verifier.md` |
| Code-Review | Server 27 Befunde (0 kritisch, 4 wichtig, 12 klein, 11 Nits, 1 offene Frage), Web 25 Befunde (0 kritisch, 2 wichtig, 11 klein, 12 Nits); alle wichtigen und kleinen behoben, Nits teils (siehe unten) | Sitzungsnotizen `m6-review-server.md`, `m6-review-web.md`, `m6-fix-server-notes.md`, `m6-fix-web-notes.md` |

### Befunde der Review-Passage und ihre Behebung

- **Server (wichtig):** der Enclosure-Proxy reichte den Content-Type des Podcast-Hosts ungeprüft durch (jetzt nur
  `audio/*` und `video/mp4`, sonst Feed-Typ oder `application/octet-stream`, mit `nosniff` und CSP-Sandbox);
  Tokens privater Feeds konnten über `*url.Error` ins Log (Redaction um `auth`, `token`, `access_token`, `secret`,
  `sig`, `signature` erweitert, Abruffehler nennen nur Schema und Host); ein Teil mit Probe-Fehler machte ein
  mehrteiliges Buch unspielbar und liess den Download ewig warten (Teile mit `probe_error` fehlen jetzt in Kapiteln,
  Wiedergabe und Download gleichermassen, ein Download mit kaputter Datei scheitert sofort); der Concat-Weg setzte
  gleiche Stream-Struktur aller Teile voraus (heterogene Teile laufen über den `concat`-Filter mit fester Abtastrate,
  nie als Kopie; Test mit zwei Teilen verschiedener Stream-Reihenfolge und Abtastrate). Offene Frage SSRF entschieden:
  Feed-, Enclosure- und Cover-Abrufe verweigern private, Loopback- und Link-Local-Ziele nach der Namensauflösung,
  ausser der Host der Feed-URL ist selbst eine solche Adresse (neues reines Paket `netguard`, ADR 0007); diese Clients
  ignorieren `HTTP(S)_PROXY`.
- **Server (klein):** gesperrte Felder überleben Feed-Updates; partieller Unique-Index gegen doppelte Abos; der
  Download liest die aktuelle Enclosure-URL; Fortsetzen prüft `Content-Range` und `If-Range` (`Accept-Encoding:
  identity`); Audio-Schätzung aus Buchdauer und Enclosure-Codec; eine Episode, die explicit wird, beendet offene
  Streams; der `media_files_update`-Trigger behält die Enclosure-Verfügbarkeit; eine höhere Standardstufe hebt
  manuelle Stufen darunter auf den Standard; Feed-Batches 150 Episoden, höchstens 500 Kapitel je Buch; Feed-Felder
  begrenzt (500 bzw. 2048 Zeichen); Episoden-Cover nur, wenn es vom Kanalbild abweicht (neue Episoden, höchstens 50 je
  Abruf); Tests für Redirects, Body-Limit, fremde Header, explicit-Episode auf laufendem Token, Enclosure-Download.
  Nits: US-Zeitzonen im `pubDate`, Feed-Intervall 55 min, Audio-Encode unter dem Bandbreitenlimit, Kapitel auf die
  Teildauer geklemmt (gemeinsame Funktion für Concat und Scanner), englische Textzeile für Hörbücher, Ordnerbild
  mit `?` im Namen; fünf statt vier Redirects. Nicht umgesetzt: lokalisierte Kapiteltitel («Kapitel n» steht in der
  Datenbank), gemeinsame `abortOnRevoke`-Hilfe.
- **Web (wichtig):** `[` und `]` funktionieren mit AltGr (Windows/Linux) und Option (macOS); die
  Offline-Geschwindigkeit liegt je Profil und wird beim Abgleich mit dem Serverwert zusammengeführt (der neuere
  gewinnt).
- **Web (klein):** Sleep-Timer «Ende des Kapitels» stoppt genau am Kapitelende (eigener Timer, folgt Sprüngen);
  eine spät eintreffende Server-Rate wird still übernommen; `?at=` verschwindet nach dem Start aus der URL und umgeht
  die 5-s-Schlussregel; Audio-Fähigkeiten nach dem MIME-Typ des Containers; «Mehr laden» bleibt fokussierbar und
  bietet «Erneut versuchen»; Feed-Fehlercodes in der Admin-Tabelle übersetzt; Seekbar mit Slider-Tasten; neue
  Tastaturtests für Hörbuch-Detail und Episoden-Detail; Escape wartet auf das Menü; Hörbuch-IDs aus dem Setup
  statt aus der Startseitenreihe; Feed-Port aus dem App-Port. Nits: unbenutzte Schlüssel entfernt, Band als Zahl der
  Sprache, «AAC kopiert» im Download-Dialog, «Ende des Titels» ohne Kapitel.
- **Beim Zusammenführen gefunden:** ein Menü, das innerhalb seiner 240-ms-Einblendung geschlossen wird (schnelle
  Tastaturwahl), blieb in Chromium montiert und fokussierbar, weil react-aria auf die abgebrochene Animation des
  Popover-Elements wartet; die Einblendung liegt jetzt auf dem inneren Menü (`ad3f892`). Firefox setzt die
  Tab-Reihenfolge nach `blur()` beim zuletzt fokussierten Element fort (Tab-Läufe starten von einer frischen Seite);
  liegengebliebene Test-Podcasts verdrängten ältere Titel aus der 20er-Reihe «Neu hinzugefügt» (das `owner`-Fixture
  räumt sie vor und nach jeder Spec weg); der Abo-Dialog blockierte in Firefox nach einem Serverfehler (Fehler wird
  bei Änderung der Adresse zurückgesetzt).

### Abweichungen und Entscheide während M6

- **Qualitätsstufe `auto` statt `audio`:** `Quality` und der CHECK von `playback_sessions.quality` kennen kein
  `audio`; der Audio-Player zeigt kein Qualitätsmenü.
- **AAC-Kopie in jeder Stufe:** eine AAC-Quelle innerhalb 1.1× der Stufe wird kopiert (`copy`, Dialog «AAC kopiert»);
  das 64-kbit/s-Fixture-M4B ergibt deshalb drei gleiche Dateien, die MP3-Episode wird in jeder Stufe encodiert; die
  Vertragsfixture trägt 256 kbit/s, damit alle Stufen encodieren.
- **Gruppierung:** jedes `.m4b` ist ein Buch, auch im gemischten Ordner; lose Dateien in der Wurzel je ein Buch;
  `metadata.json` und Ordnerbild zählen nur, wenn der Ordner dem Buch gehört; mehrteiliges Buch ohne Transcoder → 404.
- **«Gehörter Podcast» für O-3:** Fortschritt des Profils in den letzten 60 Tagen (Favoriten kommen in M7).
- **Episodentexte in `de` und `en`;** Aufheben einer manuellen Stufe stellt den Bibliotheksstandard her.
- **Web:** Standardstufe und Podcast-Bibliothek als RadioGroup (kein Select im Design-System); `/play/$itemId?at=`
  für Kapitel-Links; Feed-URL in der Admin-Tabelle; Mock-Feed-Server mit Präfix `/f/<key>/` je Spec; die
  Downloads-Tabelle zeigt keine Cover.
- **`testdata/db/M6.sql`** wurde nach der Review-Korrektur der Migration 00014 (Unique-Index, Trigger) von Hand
  nachgeführt; `TestFrozenStatesMigrate` und `TestFrozenM6StateCoversM6Data` sind grün.

### Nicht in M6 (Plan) und offene Punkte für M7

1. Android (Marco, nach dem Merge und dem neuen Image): Gerätecheckliste in `docs/perf/M6.md` 5 (Hörbuch direkt
   und über HLS, Episode über den Proxy, Flugmodus mit Kapitelsprung, Auto-Download mit «nur WLAN»); dazu die
   offenen Android-Punkte aus M5.
2. Trakt-Teil von Frage 9 (AN-3) vor M7; Favoriten (E-5) lösen dann den Fortschritts-Ersatz für «abonnierte
   Podcasts» (O-3) ab; Suche über Autor und Sprecher (FTS, E-4).
3. Kapiteltitel «Kapitel n»/«Teil n» liegen deutsch in der Datenbank (Lokalisierung bräuchte ein Vertragsfeld);
   OPF-Dateien und Atom-Feeds werden nicht gelesen; Podcast-Suche (Apple, Podcast Index) und lokale Podcast-Ordner
   (Audiobookshelf-Downloads) sind Ideen für später.
4. Dialog-Overlay: dieselbe react-aria-Konstellation wie beim Menü (Einblendung auf dem Overlay-Element) ist latent
   vorhanden; bisher ohne Befund in den Tests.
5. Guarded HTTP-Clients ignorieren `HTTP(S)_PROXY`; ein Proxy für Feeds wäre eine spätere Einstellung (M8).
6. Weiter offen aus M5: Grabsteine ohne Konto-ID, `checkOfflineRevocations` ohne Ratenbegrenzung, CBR auf
   Hardware-Encodern nur über Argumente geprüft, Tab-Neuladen nach Datenbank-Upgrade, 5-min-Wartezeit nach
   «Speicher voll»; aus M4: `AdminDevice.current`, Abspann-Erkennung, Einbrennen eingebetteter Textspuren, libass-
   Schriften, Audio-Bitrate in der Probe, CSP.


## Meilenstein M5 – Offline-Wiedergabe

Vorab geklärt mit Marco (20. Oktober 2026, Entscheidungsprotokoll Frage 8): AN-4, AN-10, AN-13, AN-18 und AN-19 wie
vorgeschlagen; AN-20 geändert: Budget für vorbereitete Downloads **100 GB** (Standard, `SLOUCHCAT_DOWNLOAD_BUDGET_GB`;
die Einstellungsseite folgt in M8), Löschung 24 h nach dem Abruf. Marcos Android-Lauf des Spikes (19./20. Oktober) ist
in `docs/perf/M1-ios-offline.md` eingetragen; damit ist der Spike-Entscheid endgültig: **fMP4 bleibt, die Wiedergabe
läuft über Media Source Extensions mit einem Fragmentindex** (hls.js mit eigenem OPFS-Loader), weil Chrome auf Android
per Blob-URL und Service-Worker-Range rund 1.7 s, einmal 12.6 s je Sprung brauchte; Schreibweg
`createSyncAccessHandle` im Worker, `createWritable` als Fallback. Gesamturteil «Go unter Vorbehalt Tag 8» (27. Oktober);
Spike-Seite und `SLOUCHCAT_SPIKE_DIR` bleiben bis dahin. Der Entwurf liegt in den Sitzungsnotizen (`m5-design.md`).
Die Umsetzung lief mit vier Executor-Agenten (Opus) in Scratchpad-Kopien (Transcode, Offline-Server, PIN/Ereignisse,
Web) auf einer gemeinsamen Basis (Migration 00013, Vertrag 0.6.0, Modelltypen); der Koordinator spielte die Patches ein.
Commits mit Bereich im Titel:

| Schritt | Commit | Inhalt |
|---|---|---|
| Vorab | `docs(decisions)` `de5fdc7`, `docs(perf)` `eec942c` | Antwort auf Frage 8; Android-Werte des Spikes, endgültiger Formatentscheid, Protokoll des O-6-Langzeittests |
| Basis | `feat(api,store,model)` `aace6b4` | Migration 00013 (`downloads` ohne Ablaufspalte, `download_tombstones` per Trigger aus jeder Löschung inklusive Kaskaden, `download_rules`, `profiles.pin_salt` und `offline_pin`, Offline-Spalten an `progress_events`), Vertrag 0.6.0 mit 13 neuen Operationen (75 gesamt), Modelltypen, Konfiguration `DownloadBudgetGB`/`DownloadsDir()`, deklarierte Download-API im Transcode-Paket |
| 0 Langzeittest | `docs(perf)` `eec942c`, `test(web,perf)` `d76824d` | Protokoll `docs/perf/M5-o6-langzeittest.md`, Skript `web/scripts/o6-longterm.mjs`; Desktop Chromium und Firefox am 20. Oktober gestartet, Tag 0 bestanden |
| 1 Download-Profile, Job, OPFS | `feat(transcode)` `cfd830a`, `feat(offline,visibility,api,server)` `57a104e`, `feat(web,testdata)` `29be940` | Drei Stufen (H.264/AAC, CBR), gewählte Tonspur, WebVTT-Sidecars aller Textspuren; Job `download.prepare` auf eigenem Worker, segmentweise nach `/cache/downloads`, Budget, Pause bei Live-Wiedergabe, 24-h-Aufräumen; Manifest mit Fragmentindex, Datei und Untertitel hinter dem Download-Token `dt`; im Browser Ablage in OPFS in 8-MiB-Bereichen mit Wiederaufnahme, Metadaten in IndexedDB (`idb`), Offline-Player mit hls.js und Byte-Range-Playlist |
| 2 Staffel, Auto-Downloads | in `57a104e`, `29be940` | Staffel mit einer Aktion, Regel je Profil und Gerät (nächste Folge, max. Anzahl, nur WLAN im Client, Podcasts für M6 gespeichert), Testserie mit sechs Folgen |
| 3 Sichtbarkeit, PIN, Schauzeit, Speicher | `feat(auth,playback,api)` `3cc42ef`, `57a104e`, `29be940` | `allowed_profile_ids` über `visibility.AllowedProfiles` bei jedem Sync; Offline-PIN (PBKDF2, separate Offline-PIN 6–12 Stellen, Verifier der normalen PIN entsteht im Client bei der nächsten Online-Eingabe); Tagesrest und Rücksetzzeitpunkt im Sync; Seite `/downloads` mit Speicheranzeige und Apple-Hinweis |
| 4 Ereignisse, Entzug | `3cc42ef`, `57a104e`, `29be940` | `uploadOfflineEvents` mit Uhrkorrektur, Zusammenführung nach AN-10, Nachbuchung der Schauzeit; Grabsteine als Entzugsliste im Sync und über `checkOfflineRevocations` mit dem Geräte-Cookie |
| Entscheid geteiltes Gerät | `docs(decisions,testdata)` `b088da4` | siehe «Abweichungen» |
| DB-Stand | `test(store,testdata)` `0ad5950` | `testdata/db/M5.sql`, `TestFrozenM5StateCoversM5Data` |
| Review- und E2E-Korrekturen | `fix(offline,api,admin,playback,transcode)` `a623e64`, `fix(web)` `8d2d51f`, `fix(offline)` `295645d` | siehe unten |
| Verifier-Korrekturen | `test(offline,web)` `20f909c`, `docs(status,perf)` `d2ac1fb`, `test(web)` `5a4e2cb`, `fix(web)` `6c96cef` | Folge in drei Stufen, O-5 mit Startposition und 10-s-Grenze, 10 min offline mit simulierter Zeit, Fortsetzung ab Server-Position, kein stiller Skip |
| Firefox stumm | `test(web)` `4c00a13` | `media.volume_scale` 0.0 in den Specs und im Langzeittest (Auftrag von Marco) |

### Definition of Done (Plan M5 plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| O-1 (Video) Film und Folge in 3 Stufen, Grösse ±10 % der Schätzung | PASS: Film und Folge je in allen drei Stufen per E2E (Film «MKV Long» −1.7/−1.7/−4.2 %, Folge der Download-Testserie −2.0/−2.0/−0.9 %, Datei in OPFS = Manifest), Integrationstest −1.0 %, echte Quellen −1.8 % (S01E01 «Mittel») und −1.5 % (4K-HDR-Ausschnitt «Hoch»), siehe `docs/perf/M5.md` 2 | `web/e2e/downloads.spec.ts`, `offline-measure.spec.ts`, `go test ./internal/offline -run 'TestPrepareWithRealEncoder|TestDecidePerProfileAndSource|TestEstimateMatchesPlan'` |
| O-2 Staffel mit 6 Folgen per 1 Aktion → 6 Downloads | PASS | `web/e2e/season-download.spec.ts`, `go test ./internal/offline -run TestCreateSeasonDownloadsVisibleEpisodes` |
| O-3 Folge n beendet → n+1 lädt; Max.-Anzahl; «nur WLAN» | PASS Desktop, Android ausstehend: Regel per Tastatur, n+1 automatisch, Max.-Anzahl, fehlgeschlagene Auto-Downloads nach 6 h erneut; «nur WLAN» per Vitest (`navigator.connection`), auf Android-Chrome ausstehend (Marco); iOS nach AN-13 ausgeblendet, ungeprüft (Entscheid 2); Podcasts M6 | `web/e2e/auto-download.spec.ts`, `go test ./internal/offline -run 'TestAutoDownloads|TestAutoDownloadRetriesAfterAFailure'`, Vitest `sync.test.ts` (`waitsForWifi`) |
| O-4 Wiedergabe im Flugmodus mit Untertitel und gewählter Tonspur | PASS Desktop, Android ausstehend: Chromium und Firefox mit Playwright `setOffline` (MSE, englische Tonspur im Manifest, zwei WebVTT-Spuren, deutsche Spur angezeigt, Spulen per Pfeiltaste). In Firefox erfasst `setOffline` die Anfragen des Service Workers nicht; das Server-Log zeigt im Offline-Fenster aber keine Anfrage an Datei, Manifest oder Untertitel. Ganz ohne Server läuft Firefox nur im Langzeittest (Wiedergabe und Sprung, ohne Untertitel und Tonspur). Apple ungeprüft | `web/e2e/offline-playback.spec.ts` |
| O-5 10 min offline gesehen → zweites Gerät zeigt Position ±10 s; Konfliktfälle AN-10 | PASS: E2E ab 30 s Server-Position, 15 s Wiedergabe im Flugmodus, das zweite Gerät zeigt die neue Position ±10 s innert 10 s nach der Wiederverbindung (gemessen 258–263 ms in Chromium und Firefox, trennscharf gegen die Startposition); 10 min Offline-Wiedergabe mit simulierter Zeit durch Player, Warteschlange und Schauzeit (61 Ereignisse, ein Upload nach der Wiederverbindung); Uhrversatz, ältere und neuere Ereignisse, «fertig» bis zum neueren Ereignis unter 90 % in Go-Tests | `web/e2e/offline-playback.spec.ts`, Vitest `offlineFlow.test.tsx`, `go test ./internal/playback -run 'TestReportOffline'` |
| O-6 kein Ablauffeld; Download nach 30 Tagen abspielbar | Schema-Test PASS; Langzeittest läuft (Desktop seit 20.10., Tag 0 und Tag 1 bestanden; Android nach dem Merge); Abschluss am 19. November 2026 ausstehend (Stand M7: «läuft, Abschluss ausstehend») | `go test ./internal/offline -run TestDownloadsHaveNoExpiryColumn`, `docs/perf/M5-o6-langzeittest.md` |
| O-7 P6 sieht den FSK-18-Download von P18 nicht; Speicheranzeige = `estimate()` ±5 %; iOS-Hinweis | PASS: online und offline auf demselben Gerät mit einem Titel ohne Freigabe (für P6 gesperrt, AN-1), FSK 18 im Go-Test; Speicheranzeige ±5 %; Hinweis mit iPhone-User-Agent, WLAN-Option dort ausgeblendet | `web/e2e/offline-profiles.spec.ts`, `go test ./internal/offline -run 'TestSyncHidesTitlesOfOtherProfiles|TestAllowedProfilesAfterRatingChange'` |
| C-1 PWA startet offline mit den geladenen Inhalten (< 3 s) | PASS: echter Kaltstart ohne Server im Langzeittest (dauerhaftes Profil, Tag 0) Chromium 1334 ms und 1357 ms, Firefox 1446 ms und 1427 ms; Neuladen im Playwright-Flugmodus bei laufendem Service Worker 76 ms (neue Tabs 88–141 ms, nur Chromium); Start mit stummem Server 2375 ms (Chromium) und 2404 ms (Firefox), diese Spec sperrt den Service Worker, die App-Hülle kommt vom Server; Playwright-Firefox kann den Flugmodus mit Service Worker nicht nachbilden (Kaltstart-Specs nur Chromium, Grund in `playwright.config.ts`) | `web/e2e/offline-cold-start.spec.ts`, `offline-start.spec.ts`, `docs/perf/M5.md` 5 |
| K-4 offline: Verifier lehnt falsche PIN ab | PASS: Verifier der normalen PIN nach Online-Eingabe, separate Offline-PIN, Bremse nach drei Fehlversuchen, Profil ohne Verifier gesperrt | `web/e2e/offline-pin.spec.ts`, `go test ./internal/auth -run 'TestOfflinePIN|TestPinSaltFollowsPIN'` |
| K-5 offline: Tagesrest → Stopp ±30 s im Flugmodus, Nachbuchung | PASS mit 1-min-Limit im E2E (Stopp nach 30–90 s mit Hinweis, Bericht zeigt die nachgebuchte Zeit); Abzug und Tageswechsel als Rechnung in `watchTime.test.ts`, Stopp im Player mit simulierter Zeit (`OfflinePlayer.test.tsx`), 10-min-Ablauf siehe Zeile O-5; Nachbuchung langer Läufe in Go | `web/e2e/offline-watch-limit.spec.ts`, Vitest `watchTime.test.ts`, `go test ./internal/playback -run 'TestReportOfflineBooksWatchTime|TestOfflineWatchTime'` |
| K-7 Entzug eines Gastes → Downloads beim nächsten Kontakt weg | PASS: Grabstein aus der Kaskade, Sync 401 → Entzugsliste über das Geräte-Cookie, Download und OPFS-Ordner weg; auch wenn inzwischen ein anderes Konto angemeldet ist | `web/e2e/offline-revocation.spec.ts`, `go test ./internal/api -run TestOfflineGuestRevocation`, `go test ./internal/offline -run TestTombstonesThroughCascades`; «anderes Konto angemeldet»: Vitest `engine.test.ts` und `OfflineLibraryPage.test.tsx` |
| Kinderprofil-Vertragstest 10.2 über alle neuen Operationen | PASS: 75 Operationen; unsichtbarer Titel → 404 bei Optionen, Anlegen, Manifest, Datei und Untertitel (Token eines Profils, das ihn nicht sieht); Sync-Antwort ohne fremde Item-IDs; Serie 12 → 16: P12 fällt beim nächsten Sync aus `allowedProfileIds`; `deleteDownload` beim unsichtbaren Titel: Hauptprofil 204 (Review K1), sonst 404 | `go test ./internal/api -run 'TestContract'`, `go test ./internal/offline -run TestAllowedProfilesAfterRatingChange` |
| Flugmodus-Test (DoD): Film mit Untertitel und Tonspur ohne Server, Fortschritt beim nächsten Kontakt zusammengeführt | PASS Desktop (Chromium und Firefox, Firefox-Vorbehalt wie bei O-4), Android-Gerät ausstehend (Marco) | `web/e2e/offline-playback.spec.ts` |
| iOS-8-Tage-Test (AN-7) | ungeprüft, keine Hardware (Entscheid 2) | `docs/perf/M5-o6-langzeittest.md` |
| `task ci` grün (6.2 Pkt. 2) | exit 0 (20. Oktober 2026, Stand `4c00a13` mit den danach committeten Doku-Dateien, Binary `4c00a13-dirty`): gen, gen:check, lint 0 issues, Go `-race` alle 22 Pakete, Vitest 370 (web, 50 Dateien) + 4 + 2, Build, Playwright 250 (Chromium und Firefox, 0 fehlgeschlagen, 0 übersprungen, 12.8 min), Storybook 104; erster Lauf auf `295645d` ebenfalls exit 0 (Playwright 246, Vitest 359) | `sg docker -c 'task ci'` |
| Tastaturtest je neue Seite (6.2 Pkt. 3) | PASS: `/downloads`, Download-Dialog, `/offline` (Pfeiltasten zwischen Profilen und Karten in beiden Browsern), `/offline/play` | `downloads.spec.ts`, `offline-pin.spec.ts`, `offline-playback.spec.ts`, `offline-cold-start.spec.ts` |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M5.sql`; alle Stände M1a bis M5 migrieren bis 00013 | `go test ./internal/store -run 'TestFrozen|TestMigration00013'` |
| Messwerte (6.2 Pkt. 5) | `docs/perf/M5.md` (Spulen über MSE, Grösse gegen Schätzung, Vorbereitungszeit, Kaltstart, Abrufrate, Gerätecheckliste) | |
| Code-Review | Server 20 Befunde (0 kritisch, 6 wichtig, 14 klein), Web 26 Befunde (0 kritisch, 11 wichtig, 15 klein); alle behoben oder begründet (siehe unten) | Sitzungsnotizen `m5-review-server.md`, `m5-review-web.md`, `m5-server-fixes-notes.md`, `m5-web-e2e-notes.md` |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (O-3, O-4 und O-6 auf Android ausstehend, iOS ungeprüft, Entscheid «geteiltes Gerät» offen); eigene Läufe: Go-Tests der M5-Pakete mit `-race`, Vitest 359, 26 Playwright-Tests in beiden Browsern, `task gen`/`gen:check`, `task lint`; 15 Berichtskorrekturen übernommen (Werte nach `295645d`, O-1 Folge, O-5, K-5, O-4/Firefox, C-1, Langzeittest-Bewertung, O-7, K-7, Vertrag `deleteDownload`, Gerätecheckliste, Beobachtungspunkte, toter Skip-Zweig) | Sitzungsnotizen `m5-verifier.md` |

### Befunde der Review-Passage und ihre Behebung

- **Server (wichtig):** Fortsetzen prüft einen Fingerabdruck des Plans, die Segmentzeiten und das Init (sonst
  gemischte Encodes nach einem Planwechsel); die Admission wird vor den Untertiteln freigegeben (sonst blockierte die
  Untertitel-Extraktion einen Live-Start); `Reconcile` reiht hängende Downloads ohne Job neu ein; fehlende Probe
  wartet statt endgültig zu scheitern, ein neuer Auftrag setzt `failed` zurück; Zusammenführen im Admin behält die
  Downloads; das Geräte-Cookie folgt dem Gerät der Sitzung und wird erneuert (sonst erreicht die Entzugsliste nach
  400 Tagen das Gerät nicht mehr).
- **Server (klein):** Löschen nur durch Anfrager, erlaubtes oder Hauptprofil; `paused` beim Warten auf Admission;
  Offline-Ereignisse gegen ihren Download geprüft und auf 30 Tage begrenzt; alle Textuntertitel in einem ffmpeg-Lauf;
  PIN-Material nur für gehaltene Downloads; Regeln im Sync «best effort»; Staffel ohne anlegbare Folge 422; Token für
  unbekannte Downloads 401; ETag an der Datei; Räumen nur bei fehlender Kopie; Test für das `pin_salt` der Migration.
- **Web (wichtig):** Offline-Profilwahl schlug die Sitzung (jetzt spielt der Player aus `/downloads` für das
  Sitzungsprofil, die Wahl verfällt ausserhalb von `/offline`); Offline-Bibliothek nur für das zuletzt angemeldete
  Konto, Entzugsprüfung für Downloads anderer Konten; PIN-Material nur bei Downloads; Schauzeit-Stopp gegen
  Medientasten und Bild-in-Bild abgesichert; letztes Ereignis beim Verlassen des Players; Quota- und Worker-Fehler
  stoppen die Abrufschleife mit Hinweis; Löschen wartet auf den Schreiber; Web Locks für mehrere Tabs; Kaltstart mit
  stummem Server nach 2 s offline; kein Laufzeit-Skip mehr.
- **E2E-Befunde:** Die Länge eines Blocks wurde nach der Übergabe des Puffers an den Worker gelesen (jeder Block
  zählte 0 Byte, der Abruf begann endlos neu); der Service Worker übernahm seine Seite nicht (`clientsClaim`); «Niedrig»
  wurde bei Quellen mit kleiner Bitrate grösser als die Kopie in «Hoch» (Encode jetzt höchstens mit der Quellbitrate).
- **Befunde des Verifiers:** fehlende Belege für die Folge in drei Stufen, für O-5 mit Startposition und
  10-s-Grenze und für einen 10-min-Ablauf ergänzt; dabei fiel auf, dass die Offline-Wiedergabe nur die eigene
  Position des Geräts kannte (ein online bis 30 s gesehener Film begann offline bei 0). Jeder Sync speichert jetzt den
  Serverfortschritt des aktiven Profils am Download, der Player nimmt die neuere Position (`6c96cef`). Ein toter
  Skip-Zweig im Integrationstest ist entfernt, die Bewertung des Langzeittests prüft alle drei Kriterien.
- **Firefox stumm in Playwright** (Auftrag von Marco): die Sinustöne der Testmedien piepten in jedem Lauf aus den
  Lautsprechern; Firefox startet in den Specs und im Langzeittest mit `media.volume_scale` 0.0 (`4c00a13`).

### Abweichungen und Entscheide während M5

- **Geteiltes Gerät mit mehreren Konten** (Entscheidungsprotokoll, Vorschlag des Koordinators nach dem Web-Review,
  von Marco zu bestätigen): die Offline-Bibliothek zeigt nur das zuletzt angemeldete Konto; nach dem Abmelden bleiben
  die Downloads gesperrt auf dem Gerät; Downloads anderer Konten werden nach jedem Sync gegen die Entzugsliste geprüft;
  Offline-PIN und lokale Schauzeit gelten im Offline-Player auch online.
- **Wiedergabe über MSE statt Blob-URL:** siehe Spike-Entscheid; Blob-URL nur noch als Rückfall ohne Media Source
  (verschiebt die +10-s-Zeitachse der HLS-Segmente).
- **Eine Zeile je Gerät und Titel:** hält ein anderes Konto denselben Titel auf dem Gerät, antwortet ein Einzeltitel
  422 `not_downloadable`, eine Staffel überspringt die Folge.
- **Budget:** angefangene Vorbereitungen zählen mit ihrer Schätzung, wartende nicht; ein Download grösser als das ganze
  Budget läuft, wenn sonst nichts liegt.
- **Bild-Untertitel** (PGS, DVD) gibt es offline nicht, nur Textspuren als WebVTT.
- **Langzeittest O-6:** Start erst mit dem fertigen M5-Server (Desktop am Ende des M5-Tages, Android mit dem Image nach
  dem Merge), nicht am ersten Tag; `persist()` in den Playwright-Profilen nicht gewährt.
- **Playwright-Firefox und Flugmodus:** `setOffline` erfasst die Anfragen des Service Workers nicht; die
  Kaltstart-Specs laufen nur in Chromium, Firefox ist im Langzeittest ohne Server echt offline geprüft.
- **Messskript gegen das NAS:** ein erster Messlauf legte eine Serienbibliothek irrtümlich auf den ganzen NAS-Ordner
  `Serien`; der Server wurde nach rund vier Minuten gestoppt, er hatte nur lesend Verzeichnisse durchlaufen (Medien sind
  read-only eingebunden, geschrieben wurde nur in den eigenen Cache). Gemessen wurde danach an einer lokalen Kopie von
  S01E01 und am 120-s-HDR-Ausschnitt aus M4.

### Nicht in M5 (Plan) und offene Punkte für M6

1. Android (Marco, nach dem Merge und dem neuen Image): Gerätecheckliste 10.1 für Download und Flugmodus, «nur WLAN»
   für Auto-Downloads (O-3), Start des O-6-Langzeittests; Spike-Tag 3 und 8 (bis 27. Oktober) und eine gültige
   30-min-Dauerwiedergabe, danach Spike-Seite und `SLOUCHCAT_SPIKE_DIR` entfernen.
2. Bestätigung des Entscheids «geteiltes Gerät» durch Marco (Pull Request).
3. O-6-Langzeittest Tag 1, 3, 8 und 30 (`node web/scripts/o6-longterm.mjs check`, ohne laufenden Server auf 8098);
   Abschluss in M7.
4. Hörbücher und Podcast-Episoden als Downloads, Auto-Download neuer Podcast-Episoden (M6; das Regelfeld ist
   gespeichert).
5. Admin: Einstellung des Download-Budgets und Belegung im Dashboard (M8); Hinweis zu AN-4 ergänzen, dass auch
   «Datei ignorieren» (B-9) und das Aufräumen von Geräten nach 400 Tagen Downloads entziehen.
6. Server: Grabsteine tragen keine Konto-ID (Gerät vergessen, neue Geräte-ID: Downloads bleiben auf dem alten Gerät,
   O2 des Web-Reviews); `checkOfflineRevocations` ohne Ratenbegrenzung; CBR bei QSV, NVENC und VAAPI nur über die
   Argumente geprüft, Grösse gegen Schätzung auf CT 190 (QSV) messen; Byte-Gleichheit des Init beim Fortsetzen für
   Hardware-Encoder (der Fingerabdruck fängt Abweichungen ab).
7. Web: nach einem Datenbank-Upgrade in einem anderen Tab braucht ein alter Tab ein Neuladen; ob das asynchrone
   Schreiben beim Schliessen eines Tabs (`pagehide`) in jedem Browser festgeschrieben wird; nach «Speicher voll» wartet
   der nächste Abrufversuch 5 min, auch wenn inzwischen Platz frei wurde.
8. Weiter offen aus M4: `AdminDevice.current` und `stoppedBy` im 401, Abspann-Erkennung bei Vorschau nach dem Abspann,
   Einbrennen eingebetteter Textspuren über Sidecar-Cache, Schriften für libass, Audio-Bitrate in der Probe, CSP.

Testserver: seit dem 20. Oktober 2026 sind die echten NAS-Bibliotheken schreibgeschützt in den CT 190 eingebunden
(`/media/nas/Filme`, `/media/nas/Serien`, …), damit Marco den Stack dort mit seiner Sammlung nutzen kann; die
Bibliotheken sind in `/admin/libraries` noch anzulegen (`docs/dev/TESTSERVER.md`).

## Meilenstein M4 – Wiedergabe komplett

Vorab geklärt mit Marco (20. Oktober 2026): die NVIDIA-Container-Laufzeit installiert er mit
`scripts/install-nvidia-container-toolkit.sh` (nachträglich am 20. Oktober 2026 installiert, `tonemap_cuda`
im Container gemessen, siehe W-2 und W-3); echte
Dolby-Vision- und HDR-Dateien vom NAS dürfen lesend für Messungen genutzt werden (nichts davon im
Repository). Alle fünf Schritte aus `docs/planning/03-plan-v1.md` (M4) sind umgesetzt; der Entwurf liegt in
den Sitzungsnotizen (`m4-design.md`). Die Umsetzung lief mit vier Executor-Agenten (Opus) parallel
(Transcode, Playback/API, Intro-Erkennung, Web) auf einer gemeinsamen Basis (Migration 00011, Vertrag 0.5.0,
Modelltypen); die Patches der Ströme A, C und D wurden vom Koordinator eingespielt und committet. Commits
mit Bereich im Titel:

| Schritt | Commit | Inhalt |
|---|---|---|
| Vorab | `chore(scripts)` `52d9515` | Installationsskript für das NVIDIA Container Toolkit |
| Basis | `feat(api,store,model)` `14b04fa` | Migration 00011 (Geräteprofile, Entscheidungsspalten der Wiedergabesitzung, Limits an Profil und Konto, `media_segments`, Index für den Schauzeit-Bericht), Vertrag 0.5.0 mit 7 neuen Operationen (62 gesamt), Modelltypen, `transcode.Target`-Felder, DV-Erkennung in der Probe |
| 1 Geräteprofile, Entscheidungstabelle | `feat(auth)` `778c568`, `feat(playback,visibility)` `dfa264f` | Fähigkeitsprofil je Gerät (Container, Codecs, Auflösung, HDR, Name, Typ) wird beim Start gespeichert; Entscheidungstabelle Direct/Remux/Transcode aus Probe, Profil, Wunsch und Limits; Dolby Vision 8 über die Basisschicht, 5/7 Transcode; Entscheidung in `playback_sessions` gespeichert, Wiederaufbau nach Neustart aus den gespeicherten Spalten (M1b-Punkt «nur AAC» erledigt) |
| 2 HDR-Pipelines | `feat(transcode)` `413cbff`, `feat(transcode,config)` `10a2a81`, `feat(testdata)` `16d77b1`, `test(testdata)` `af180fd`, `cf5f05a` | NVENC: `tonemap_cuda`, sonst `libplacebo` über Vulkan (bt.2390), sonst CPU; QSV: Hybrid (GPU-Skalierung, CPU-Tonemapping) als Standard, `vpp_qsv` über `SLOUCHCAT_HDR_TONEMAP=gpu`; VAAPI best effort; Skalierung vor dem Tonemapping; `Detect` mit HDR-Testencode je Tonemapper; HDR10+-Erkennung aus dem ersten Frame; P-6-Skript `testdata/hdr-quality.sh` mit Testbild und Referenzbildern je Backend |
| 3 Spuren, Untertitel, Sidecars | in `dfa264f`, `413cbff`, `feat(library)` `6a6f75d`, `chore(server)` `48fdbf1`, `97d2b7a` | Tonspur-Mapping, Einbrennen (Text über libass, PGS/DVD über `overlay`, auf allen Backends, Zeitstempel über `-copyts` auch nach Neustart), WebVTT-Endpunkt `getPlaybackSubtitle` (Cache je Wiedergabesitzung), `getItemTracks`, Sidecar-Abgleich bei Pfad- und Voll-Scan ohne erneute Probe (I-5), Testmedien Multi Audio, PGS (`make-pgs.py`) |
| 4 W-8, K-5, Admission | in `778c568`, `dfa264f`, `1e70c9e` | Qualitätsleiter 1080p/720p/480p/360p, manuelle Wahl, Limits je Profil und Gast (`limits`-Objekt), `maxStreams` → 409, Schauzeit-Limit → 403 und Widerruf laufender Sitzungen, Bericht `getWatchReport`; `budget_lowered` bei SDR-Quellen, Kosten 6 für HDR mit CPU-Tonemapping |
| 5 Intro, Abspann, Kapitel, Stream-Übersicht | `feat(segments)` `4423738`, `feat(library)` `7d0c477`, `test(testdata)` `7ee9914`, `feat(admin,api)` `1e70c9e`, `test(api)` `4c175da` | Chromaprint über ffmpeg, Paarvergleich je Staffel, Kapitelnamen mit Vorrang, Job `segments.detect` nach Probe und Serien-Scan, Testsaison «Slouchcat Test Intro Show»; `listStreams`/`stopStream`, `listDevices`/`deleteDevice`; Vertragstest über alle 62 Operationen |
| Web | `feat(web)` `9e0d8a2`, `c9cedf6`, `d61a76c`, `test(web)` `52cb289` | Player mit Menüs Spuren (T), Qualität (Q), Kapitel (C), `<track>`-Untertitel, «Intro überspringen» (S), Auto-Next-Countdown (N), Hinweise für Schauzeit, Stream-Limit und beendete Streams, Geräteprofil aus `canPlayType`/MSE/`dynamic-range`; `/settings/profiles` mit Limits und Schauzeit-Bericht (`ui/BarChart`), Gast-Limits; `/admin/devices`, `/admin/streams` (`ui/DataTable`); neun neue Playwright-Specs (`admin-devices`, `admin-streams`, `audio-transcode`, `chapters`, `hdr`, `quality`, `sidecar`, `tracks`, `watch-limit`) |
| Messungen | `test(segments)` `3f76fd1` | `TestRealSeason` (hinter `SLOUCHCAT_REAL_SEASON`) für die W-9-Messung an einer echten Staffel |
| E2E-Korrekturen | `fix(web)` `e89721c`, `fix(web,api)` `b55e326`, `11c94fb` | siehe «Abweichungen» |
| Review-Korrekturen | `fix(playback)` `21771b6`, `384bce2`, `fix(playback,api)` `c662fa8`, `fix(transcode,playback)` `a2f96d1`, `fix(segments,library)` `e5607e5`, `fix(admin,api)` `9f6d592`, `fix(web)` `4144744`, `0ad7987`, `cf36bed`, `test(web)` `f893d7a` | siehe unten; Migration 00012 (`progress_events.playback_session_id`) |

### Definition of Done (Plan M4 plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| W-1 H.264/AAC-MP4 → Direct Play, 0 ffmpeg | PASS (seit M1a); neu: Direct Play folgt dem gemeldeten Geräteprofil (Container, Codecs, HDR, Auflösung); Chromium und Firefox melden MKV und spielen H.264-MKV direkt | `go test ./internal/playback -run TestDecide`, `web/e2e/player.spec.ts` |
| W-2 Testmatrix 10.3, HDR → SDR nach P-6 auf NVENC und QSV | PASS mit einer Ausnahme: Software-Referenz, NVENC (`libplacebo`, SSIM 0.9915, ΔE Keil 2.91 / Hautton 3.71) und QSV-Hybrid (ΔE 0.00) bestanden; `vpp_qsv` (ΔE Hautton 10.25) nicht bestanden und deshalb nicht mehr Standard; `tonemap_cuda` im Container (Standard im Image): SSIM 1.000, ΔE Keil 3.22 / Hautton 5.87, knapp über der Grenze gegen die `hable`-Referenz, gegen die Ausgangsfarben aber am genauesten (3.78); Abweichung von Marco akzeptiert, Referenz `nvenc-cuda`; Sichtfreigabe der Referenzbilder (P-6 a) durch Marco ausstehend | `docs/perf/M4.md` 1, `testdata/hdr-quality.sh`, Referenzbilder `testdata/reference/hdr/` |
| W-3 4K-HEVC-HDR startet im Handy-Profil < 5 s (NVENC, QSV); Spulen < 3 s | PASS: echte 4K-HDR10+-Quelle → 720p: NVENC `tonemap_cuda` im Container 0.50 s (zwei Streams 0.75 s, 1080p 0.50 s), NVENC `libplacebo` auf dem Host 1.55 s (CPU-Tonemapping 0.80 s), QSV-Hybrid 1.85 s (`vpp_qsv` 0.80 s), zwei gleichzeitige Streams im CT 3.0 s (gemessen mit `--budget 1000`; im Betrieb lässt das QSV-Budget 8 bei Kosten 6 nur einen zu); Spulen unverändert aus M1b; im Browser `hdr.spec.ts` (generierter 4K-Clip); Start auf dem Android-Handy (Stoppuhr) ausstehend, iPhone ungeprüft (Entscheid 2) | `docs/perf/M4.md` 2, `web/e2e/hdr.spec.ts`, `hls.spec.ts` |
| W-4 Tonspurwechsel ≤ 3 s; SRT/ASS als WebVTT; PGS eingebrannt | PASS: AC3-Spur gewählt → neue Sitzung an derselben Position, `data-switch-ms` ≤ 3000 in Chromium und Firefox; SRT als `<track>` (`text/vtt`); PGS → `reason subtitle_burn`, spielt | `web/e2e/tracks.spec.ts`, `go test ./internal/transcode -run 'BurnIn|Subtitles'`, `go test ./internal/playback -run 'Subtitle|Track'` |
| W-5 Fortschritt | PASS (seit M1a) | `web/e2e/resume.spec.ts` |
| W-6 Stream-Übersicht mit Beenden, Client stoppt < 5 s, ffmpeg endet | PASS: zwei Streams (Hauptprofil Direct Play, zweites Profil Transcode) mit Profil, Gerät, Titel, Qualität, Modus HW/SW; Beenden per Tastatur → Player zeigt «Die Wiedergabe wurde beendet.» innert 5 s, Zeile verschwindet, Transcoder gestoppt (Go-Test mit Fake-Transcoder) | `web/e2e/admin-streams.spec.ts`, `go test ./internal/playback -run 'StreamOverview|Streams'`, `go test ./internal/api -run 'Streams'` |
| W-7 Gerät mit Eigentümer, letztem Kontakt ±1 min, Fähigkeitsprofil | PASS: nach einer Wiedergabe zeigt `/admin/devices` Name, Typ, «E-Mail · Profil», letzten Kontakt, Container, Codecs, Auflösung, HDR; Vergessen beendet die Sitzungen des Geräts | `web/e2e/admin-devices.spec.ts`, `go test ./internal/playback -run Device`, `go test ./internal/api -run Devices` |
| W-8 max. 720p → ≤ 720p; max. 1 Stream → 409 mit Hinweis; 4 Mbit/s → ≤ 4 Mbit/s; manuelle Wahl | PASS: Limit 720p → `reason max_height`, 1080p nicht verfügbar; Bandbreite 4000 kbit/s → 480p (Ton zählt mit); 1 Stream → zweiter Start 409 `stream_limit_reached` mit Hinweis (je Profil und je Gastkonto); 480p gewählt → Transcode 480p; `budget_lowered` nur, wenn die Kosten sinken | `web/e2e/quality.spec.ts`, `go test ./internal/playback -run 'Limit|Quality|Budget|GuestStreamCap'`, `go test ./internal/api -run 'TestHTTPPlaybackLimits|TestHTTPGuestStreamCapAndSwitch'` |
| W-9 Intro ±2 s bei ≥ 80 % einer Test-Staffel; Auto-Next nach 10 s; Kapitelsprung ±1 s | PASS: generierte Staffel 5/5 Intros und 5/5 Abspänne ±2 s; echte Staffel (9 Folgen) 8/9 Intros, Stichprobe per Standbild ±1 s Start; Countdown und Navigation, Kapitelsprung | `docs/perf/M4.md` 3, `go test ./internal/segments`, `go test ./internal/library -run TestSegmentsDetectGeneratedSeason`, `web/e2e/chapters.spec.ts` |
| K-5 Limit 30 min → Stopp innert 30 s mit Hinweis; Bericht ≤ 1 min Abweichung | PASS: Uhr-Mock (Ereignisse à 10 s, Widerruf beim Erreichen, Start danach 403, nächster Tag frei, Bericht), E2E mit 1-min-Limit (403 mit Hinweis, laufender Player stoppt, Bericht zeigt die Minute); `playedMs` serverseitig gekappt, Duplikate ignoriert, Sweep als Rückhalt | `go test ./internal/playback -run 'Watch|TestReportDedupesAndBoundsPlayedTime'`, `go test ./internal/api -run 'WatchLimit|WatchReport'`, `web/e2e/watch-limit.spec.ts` |
| I-5 Sidecar `.de.srt` → im Player < 60 s | PASS: Datei während der Wiedergabe abgelegt → Spurmenü zeigt sie (im CI-Lauf 4 nach 30.5 s in Chromium und 30.8 s in Firefox) | `web/e2e/sidecar.spec.ts`, `go test ./internal/library -run Sidecar` |
| Testmatrix 10.3 auf Chromium und Firefox, Safari ungeprüft | PASS: Direct Play (`player.spec.ts`), HEVC SDR Transcode/Remux (`hls.spec.ts`, mit eingeschränktem Profil), HDR10 4K Tonemap (`hdr.spec.ts`), DTS/AC3 Audio-Transcode (`audio-transcode.spec.ts`), PGS Einbrennen und SRT/ASS WebVTT (`tracks.spec.ts`); Android Chrome (manuell) ausstehend (Marco), Safari/WebKit ungeprüft (Entscheid 2) | `task e2e` |
| Kinderprofil-Vertragstest 10.2 über alle neuen Operationen | PASS: 62 Operationen; `getItemTracks` und `getPlaybackSubtitle` bei unsichtbarem Titel 404, fremdes Token 401; `getWatchReport` nur Hauptprofil; Geräte- und Stream-Übersicht nur Admin (Gast 403) | `go test ./internal/api -run 'TestContract'` |
| `task ci` grün (6.2 Pkt. 2) | exit 0 (Lauf 4, 20. Oktober 2026, Stand `c124ab8` mit den noch nicht committeten Dateien von `80b23e5`, Binary `c124ab8-dirty`): gen, gen:check, lint (0 issues), Go-Tests mit `-race` (alle Pakete ok, aus dem Testcache; frischer Lauf mit `-count=1` durch den Verifier grün), Vitest (web 216 in 31 Dateien, api-client 4, design-tokens 2), Build, Playwright 220 (Chromium 110, Firefox 110, 29 Specs), Storybook-Screenshots 101; Protokoll `.dev/ci-m4-run4.log` | `task ci` (Storybook-Schritt über `sg docker -c`) |
| Tastaturtest je neue Seite (6.2 Pkt. 3) | PASS: Player-Menüs Spuren/Qualität/Kapitel, Intro-/Countdown-Knöpfe, `/admin/devices`, `/admin/streams`, Profil-Limits und Schauzeit-Bericht, Gast-Limits | `tracks.spec.ts`, `quality.spec.ts`, `chapters.spec.ts`, `admin-devices.spec.ts`, `admin-streams.spec.ts`, `profiles.spec.ts`, `access.spec.ts` |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M4.sql` (Profil mit Limits, Gerät mit Fähigkeitsprofil, Wiedergabesitzung mit Qualität und Spuren, Segmente der Intro-Staffel); M1a bis M3 migrieren bis 00012 | `go test ./internal/store -run TestFrozen` |
| Messwerte (6.2 Pkt. 5) | `docs/perf/M4.md` (P-6, W-3 je Backend, W-9 generiert und echt, Gerätecheckliste) | |
| Code-Review (separate Passage, Opus) | Server 20 Befunde (0 kritisch, 4 wichtig, 16 klein), Web 23 Befunde (0 kritisch, 2 wichtig, 21 klein); alle behoben bis auf zwei Vertragsergänzungen (`AdminDevice.current`, Grund im 401) und zwei akzeptierte Grenzen (kopierter Mehrkanalton unter einem Bandbreitenlimit; ein Client ohne Fortschrittsereignisse wird nur über den Sweep gestoppt), siehe unten | Review-Berichte `m4-review-server.md`, `m4-review-web.md`, Fix-Notizen in den Sitzungsnotizen |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (P-6/W-2: `tonemap_cuda` im Container ungemessen, QSV nur im CT 190, Sichtfreigabe der Referenzbilder ausstehend; W-3 auf Endgeräten nicht gemessen; Android-Spalte der Testmatrix und Gerätecheckliste ausstehend, Apple ungeprüft; zwei Vertragsergänzungen und zwei akzeptierte Review-Grenzen offen); eigene Läufe: `go test -race -count=1 ./...` grün, alle zitierten Go-Tests grün, Vertragstests 23 PASS (62 Operationen), lint 0 issues, `pnpm -w run lint` grün, Vitest 216/216, Playwright-Auswahl (tracks, quality, watch-limit, admin-streams; Chromium) 11/11, P-6 software und nvenc pass (SSIM 0.9917, ΔE 2.91/3.71), W-3 NVENC 1403 ms, W-9 echte Staffel 8/9 identisch, kein «ß»; dreizehn Berichtskorrekturen übernommen (Spec-Zahl, I-5-Zeit, drei Testbefehle, CI-Stand, W-2, W-3, Testmatrix, Review, `M4.md` Kette und Keil) | Verifier-Bericht `m4-verifier.md` |

### Befunde der Review-Passage und ihre Behebung

- **Wichtig (Server):** `maxStreams` war über «gleiche Sitzung, gleicher Titel» umgehbar (ein Start ersetzt
  jetzt die alte Wiedergabe desselben Titels serverseitig, `stopped_by client`); der Gast-Deckel zählte je
  Profil statt je Konto (jetzt beides); die WebVTT-Konvertierung lief je Anfrage (jetzt gemeinsam je Sitzung
  und Spur, höchstens 4 parallel, fehlende Quelle 404); K-5 hing allein an `playedMs` des Clients (Duplikate
  werden ignoriert, `playedMs` auf die Serverzeit seit dem letzten Ereignis plus 10 % gekappt, der Sweep
  beendet überzogene Profile auch ohne Ereignisse; Migration 00012 speichert die Wiedergabesitzung am
  Ereignis).
- **Klein (Server):** `budget_lowered` nur bei sinkenden Kosten; Dolby Vision 8.2/9.2 (SDR-Basisschicht)
  gilt als SDR; reserviertes PIN-Gerät nicht in der Geräteliste; `deleteDevice`-Text korrigiert;
  `deviceId` aus dem Request nur im Cookie-Muster und nur für eigene oder neue Geräte; Bandbreitenlimit
  zählt den Ton mit; `.sub`-Sidecars und DVB → 422 `not_burnable`; Kapitel-Segmente längenbegrenzt;
  Segment-Job rollt bei veralteter Staffel zurück; `Problem.extensions` im Schema; Startsperre mit
  Kontext; K-5-Nachprüfung nach dem Einfügen; Wiederaufbau mit aufgezeichneter Stufe; Bericht in einer
  Abfrage. Akzeptiert: kopierte AAC-5.1-Spuren über 160 kbit/s unter einem Bandbreitenlimit (Audio-Bitrate
  nicht in der Probe); ein Client ohne Fortschrittsereignisse wird nur über den Sweep gestoppt.
- **Wichtig (Web):** ein eigener Spur-, Qualitäts- oder Versionswechsel meldete «Verwaltung hat beendet»
  (die alte Sitzung gilt jetzt als verlassen, hls.js stoppt das Laden); Vollbild endete bei jedem Wechsel
  und beim Auto-Next (jetzt auf `document.documentElement`).
- **Klein (Web):** Menüs und N nach einem Ende gesperrt; Qualitätsknopf zeigt die vom Server gelieferte Stufe
  (Regel 12); neutraler Text «Die Wiedergabe wurde beendet.» bei 401 (der Vertrag kennt noch keinen Grund);
  Fokus nach Überspringen und Countdown; Enter/Space bricht den Countdown ab; Live-Region nur beim Start und
  bei 3 s; Backspace schliesst Menüs; `data-start-ms` nur für die erste Sitzung; Admin-Seiten: Fokus nach
  Beenden/Vergessen, kein Polling bei offenem Dialog, Warnung beim eigenen Gerät; Gerätegrösse unabhängig
  von der Ausrichtung; 2160p nicht mehr als Limit; Texte und Trenner aus den Locales; DataTable mit
  180-ms-Fokusübergang; Specs ohne Zusicherungen, die nicht fehlschlagen können. Offen: `AdminDevice.current`
  und ein Grund im 401 (`stoppedBy`) als Vertragsergänzung.

### Abweichungen und Entscheide während M4

- **Agenten im selben Worktree:** die Sitzungsisolierung verweigerte den vier Executor-Agenten Git-Befehle und
  teils Schreibzugriffe in eigenen Worktrees; drei Ströme arbeiteten in Kopien und lieferten Patches, die der
  Koordinator einspielte und committete; der Playback-Strom und die Fix-Agenten committeten direkt im
  M4-Worktree. Zwischenstände einzelner Commits bauen nicht für sich (api erst mit `1e70c9e`).
- **QSV tonemappt auf der CPU** (`SLOUCHCAT_HDR_TONEMAP=auto`): `vpp_qsv` reisst die ΔE-Grenze von P-6
  (Hautton 10.25); die Hybrid-Kette trifft die Referenz exakt, kostet aber 12 CPU-s je 20 s auf dem CT
  (2.4× Echtzeit bei 720p, 1.2× bei 1080p). Kosten eines HDR-Transcodes mit CPU-Tonemapping: 6 statt 4. Die
  GPU-Variante bleibt per `SLOUCHCAT_HDR_TONEMAP=gpu` wählbar. OpenCL-Tonemapping (Weg von Jellyfin) scheitert
  am fehlenden Intel-OpenCL-Treiber im Image (nicht in Debian `main`).
- **NVENC auf dem Host über `libplacebo`** (ffmpeg 6.1.1 ohne `tonemap_cuda`): Start 1.55 s statt 0.80 s mit
  CPU-Tonemapping, dafür ein Drittel der CPU-Zeit; das Image nutzt `tonemap_cuda`.
- **`tonemap_cuda` mit Abweichung akzeptiert** (Nachtrag 20. Oktober 2026, Entscheid Marco): im Container
  ΔE Hautton 5.87 gegen die `hable`-Referenz (Grenze 5), weil BT.2390 die Mitten heller lässt; gegen die
  Ausgangsfarben des Testbilds ist es die genaueste Kette (3.78 gegen 7.02 für `hable`). Start 0.50 s, 1.2 CPU-s
  je 20 s. Referenzbilder als eigenes Verzeichnis `testdata/reference/hdr/nvenc-cuda/`, `hdr-quality.sh` misst
  mit `CONTAINER=` im laufenden Container.
- **Direct Play von MKV:** Chromium und Firefox melden den Matroska-Container; H.264/AAC-MKV spielt dort
  direkt (W-1), die Remux-Messung schränkt das gemeldete Profil deshalb ein (`limitCapabilities`).
- **HDR-Durchleitung nur mit `hdr: true`** des Geräts (M1b remuxte HDR für Safari immer).
- **Handy-Deckel 720p nur für Transcodes**, nicht für Direct Play und Remux (10.3 Zeile 1).
- **Limits als ein Objekt** (`limits`) in Profil- und Gast-Anfragen: ein weggelassenes Feld löscht das
  Limit; `oneOf`-Nullwerte liessen sich im Codegen nicht von «fehlt» unterscheiden.
- **Testsaison länger als geplant** (98–106 s statt 60 s, Abspann 25 s): die Erkennungsregeln (Kopf 40 %,
  Abspann ≥ 20 s) hätten bei 60 s nichts finden dürfen.
- **Abspann-Erkennung an echten Folgen** scheitert an der Vorschau nach dem Abspann (endet > 5 s vor dem
  Dateiende); offener Punkt.
- **GitHub-Runner und Transcode-Budget:** auf dem Runner (4 vCPU, Software-Backend, Budget 2) hielt ein von einer
  vorigen Spec hinterlassener Transcode (Seite geschlossen, bevor der Stop ankam; eine ruhende Sitzung behält ihr
  Budget bis zum Idle-Stopp nach 60 s) das Budget, und `hls.spec.ts`/`quality.spec.ts` liefen in `transcode_busy`
  (Push-Lauf zu PR #6 rot, Pull-Request-Lauf desselben Commits grün). Die `owner`-Fixture beendet jetzt vor und
  nach jedem Test alle laufenden Streams über `DELETE /admin/streams/{id}`.
- **`TestScanbench`** (cmd) ist bei Einzelläufen zeitabhängig (Beobachtung des Playback-Stroms, im vollen
  Lauf grün).
- **Spike-Seite und `SLOUCHCAT_SPIKE_DIR` bleiben** bis zum Ende von Marcos Android-Lauf (27. Oktober 2026).

### Nicht in M4 (Plan) und offene Punkte für M5

1. Erledigt (20. Oktober 2026): NVIDIA-Container-Laufzeit installiert, P-6 und W-3 mit `tonemap_cuda` im
   Container gemessen (`docs/perf/M4.md` 1 und 2), Referenzbilder `testdata/reference/hdr/nvenc-cuda/`. Offen
   bleibt nur die Frage, ob die P-6-Referenz für ΔE langfristig `hable` bleibt (sie dunkelt Hauttöne ab, siehe
   `docs/perf/M4.md` 1).
2. Sichtprüfung der P-6-Referenzbilder durch Marco (`testdata/reference/hdr/`), Android-Startzeit (Stoppuhr),
   Gerätecheckliste Android; Safari/iOS ungeprüft (Entscheid 2).
3. Vertrag: `AdminDevice.current` (eigenes Gerät markieren) und ein Grund (`stoppedBy`) im 401 der
   Stream-Endpunkte, damit der Player «Verwaltung» von «Schauzeit» und «Abmeldung» unterscheidet.
4. Abspann-Erkennung bei Vorschau nach dem Abspann (Stille-/Schwarzbild-Erkennung); Paarvergleich O(n²)
   bei grossen Staffeln (24 Folgen ≈ 10 s CPU).
5. Einbrennen eingebetteter Textspuren liest die Quelle bei jedem ffmpeg-Start (kalt rund 12 s bei 3 GB über
   NFS); Vorschlag: Spur einmal extrahieren und als Sidecar einbrennen. Schriften für libass im Image prüfen.
6. Audio-Bitrate in der Probe (Bandbreitenlimit mit kopiertem Mehrkanalton), Admin-Dashboard und
   Budget-Einstellungen (M8), CSP-Header (M8/M10), YouTube-Stufe und TVDB gegen echte Dienste (seit M3),
   Spike-Entscheid nach dem 27. Oktober.

## Meilenstein M3 – Bibliothek komplett

Vorab beantwortet (Entscheidungsprotokoll, 19. Oktober 2026): Frage 7 (AN-9 Vererbung, AN-15 eigene
Schlüssel) wie vom Plan vorgeschlagen; dazu Marcos Wunsch nach weiteren Metadaten-Anbietern als
Anbieter-Schnittstelle mit TMDB als Hauptquelle und TVDB als optionalem zweiten Anbieter (ADR 0006), Podcast-
Quellen in M6, Radio nicht in Spec v1. Alle fünf Schritte aus `docs/planning/03-plan-v1.md` (M3) sind
umgesetzt; der Entwurf liegt in `.omc/plans/m3-design.md` (Kopie in den Sitzungsnotizen). Die Umsetzung
lief mit vier Executor-Agenten (Opus) parallel in eigenen Worktrees (Scanner, Metadaten, API/Admin, Web)
auf einer gemeinsamen Basis (Migration, Vertrag, Modelltypen); Commits mit Bereich im Titel:

| Schritt | Commit | Inhalt |
|---|---|---|
| Vorab | `docs(decisions)` `8a43da2` | Antwort auf Frage 7 |
| Basis | `feat(api,store)` `4404f80`, `feat(model)` `c46e5dd` | Migration 00008 (Serienbaum-Spalten, `tvdb_id`, `extra_kind`, TMDB-Bildpfade, Trailer-Zustand, `probe_error`, `ignored_files`, `trailers`, `people`, `credits`; Container-Trigger zählen keine Extras), Vertrag 0.4.0 mit 14 neuen Operationen, gemeinsame Modelltypen |
| 1 Serien, Staffeln, Folgen | `feat(library)` `adfaf1d`, `ceb58ba` | Serien-Parser (93 Pfade, 100 %, 12 NFO-Fälle: Sonarr, Plex, Scene, Tages-Shows, Specials, Mehrfachfolgen), Serien-Scan in Batches (Voll- und Pfad-Scan), Extras als Items, Scan-Abbruch, ignorierte Dateien, `probe_error`, Sweep leerer Staffeln und Serien |
| 1b Metadaten | `feat(metadata)` `6a1893c` | `Provider`-Schnittstelle, TMDB für Serien (Staffel-Abfragen, Credits, Bildpfade, `content_ratings` nach AN-8), TVDB v4 optional mit eigenem Schlüssel, `image.fetch` ohne zweiten Titelabruf |
| 2 Versionen, Extras | `feat(visibility,api)` `153dbc7`, `test(testdata)` `c5c88da` | Versionen mit Label aus Name oder Auflösung (Hauptversion zuerst), Extras am Film, an der Serie oder Staffel, Serienbaum und Personen in der scoped API, Testmedien (720p-Version, Extras-Ordner, Specials, Doppelfolge, kaputte Datei, Duplikat, Titel ohne Jahr) |
| 3 Zuordnung, Trailer | `feat(metadata)` `900aeaf`, `0c30d57`, `feat(admin,api)` `fd3b8d5` | Trailer-Kette TMDB → YouTube (Tageskontingent `ratelimit.Quota`) → KI (Schnittstelle, aus), manuelle Zuordnung mit gesperrten Provider-IDs, Aktualisieren, manuelle Trailer, Redaction für `key`/`apikey`/TVDB/YouTube, Konfiguration `SLOUCHCAT_TVDB_API_KEY`, `SLOUCHCAT_TVDB_PIN`, `SLOUCHCAT_YOUTUBE_API_KEY`, `SLOUCHCAT_TRAILER_AI` |
| 4 Pflegewerkzeuge | in `fd3b8d5`, `test(api,store)` `bee4e14` | Listen `unmatched`, `no_images`, `unrated`, `orphaned`, `unplayable`, `rating_mismatch`, Duplikate (Provider-ID, Titel+Jahr, Dateihash), Zusammenführen, Bereinigen, Massenfreigabe, Scan-Abbruch; Vertragstest über alle 55 Operationen, eingefrorener Stand `testdata/db/M3.sql` |
| Web | `feat(web)` `62cf6cf`, `43a253a` | Detailseite je Art (Serie mit Staffelwahl und Folgenliste, Staffel, Folge mit «Nächste Folge», Extra), Versionen, Extras, Besetzung, Trailer-Dialog (`youtube-nocookie.com`, offline ausgeblendet), Personen-Seite, Player mit Versionsmenü und Stream-Info, `/admin/maintenance`, `/admin/items/$id`, Scan abbrechen; neue UI-Primitive mit Stories |
| Verdrahtung | `feat(server)` `db380ea` | `main.go`: Schlüsselquelle, Pflege- und Metadaten-Setter, Prüfung ausstehender Metadaten nach dem Scan |
| 5 Lasttest | `perf(library)` `e1ba3f2`, `perf(jobs)` `563e8e7`, `docs(perf)` `7d8ce53` | `slouchcat scanbench`, Claim-Index (Migration 00009) und Zurückstellen abgelaufener Leases (Claim 14.9 ms → 0.65 ms bei 50'000 wartenden Jobs), `docs/perf/M3.md` |
| Review-Korrekturen | `fix(web)` `928a78a`, `fix(store,visibility,admin)` `618b315`, `fix(server)` `5100421` | siehe unten; Migration 00010 (Container-Mindeststufe über Staffeln, Extras nur mit sichtbarem Elternteil) |

### Definition of Done (Plan M3 plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| B-1 Bibliothek Film und Serie, `/media` read-only | PASS (seit M1a); Serienbibliotheken werden jetzt gescannt, `/admin/libraries` mit Fortschritt und Abbruch | `web/e2e/admin-libraries.spec.ts`, `go test ./internal/library -run 'TestSeriesScanBuildsTree|TestCancelScan'` |
| B-2 Namenskorpus ≥ 150 Pfade + 20 NFO-Fälle, ≥ 98 % | PASS: 184 Filmpfade (100 %) + 93 Serienpfade (100 %), 30 Film-NFO + 12 Serien-NFO-Fälle | `go test ./internal/library -run 'TestParseMoviePathCorpus|TestParseSeriesPathCorpus' -v` druckt die Quote |
| B-3 Texte in Profilsprache, Fallback en; Poster für 25 Referenzfilme | PASS: 25 von 25 Referenzfilmen gegen das echte TMDB erkannt, mit Poster, Hintergrund, Freigabe und Besetzung; Serien, Staffeln und Folgen erhalten de/en-Texte aus den Staffelabfragen | `docs/perf/M3.md` Abschnitt 2, `go test ./internal/metadata -run TestMatchSeriesTMDB`, `go test ./internal/api -run TestContractProfileLanguage` (Filme) |
| B-4 Änderungen sichtbar < 60 s | PASS (seit M1a); Pfad-Scan deckt Serienbibliotheken ab | `go test ./internal/library -run TestSeriesPathScanNewSeason` |
| B-5 4K und 1080p als ein Titel; Versionswahl im Player, Stream-Info zeigt `media_file_id` | PASS: zwei Dateien desselben Films → ein Titel mit zwei Versionen, Wahl «720p» → Player streamt die gewählte Datei, Stream-Info zeigt die Datei-ID | `web/e2e/versions.spec.ts` (Chromium, Firefox), `go test ./internal/visibility -run TestReaderVersionsPrimaryFirst`, `go test ./internal/library -run TestSecondVersionAttachesToSameItem` |
| B-6 manuelle Zuordnung übersteht 3 Voll-Scans und einen Refresh | PASS: Provider-IDs gesperrt, Dateien über Pfad/Inode/Hash gebunden; laufender Match-Job mit altem Kandidaten schreibt nichts (Review 5) | `go test ./internal/admin -run TestSetItemMatchLocksFields`, `go test ./internal/metadata -run 'TestAssignMatchAndRefresh|TestMatchWritesNothingAfterAManualMatchMeanwhile|TestSeasonWriteChecksTheSeriesSnapshot'`, `go test ./internal/library -run TestManualMatchSurvivesScansAndRefresh` |
| B-7 Extras aus `Trailers/`, `Featurettes/`, `Deleted Scenes/`, `Behind The Scenes/`, Suffix `-trailer` | PASS: fünf Extras am Titel, kein eigener Titel auf der Startseite | `web/e2e/extras.spec.ts`, `go test ./internal/library -run TestExtrasBecomeExtraItemsAndSamplesAreSkipped` |
| B-8 ≥ 90 % von 25 Referenzfilmen mit automatischem Trailer; de und en verschieden; manueller Ersatz übersteht Refresh | PASS: 25 von 25 mit je einem deutschen und einem englischen Trailer (alle Video-IDs je Sprache verschieden), Profilsprache zuerst; manuelle Zeilen bleiben beim Refresh | `docs/perf/M3.md` Abschnitt 2, `go test ./internal/metadata -run TestTrailersRefreshKeepsManualRows`, `web/e2e/trailer.spec.ts` |
| B-9 je präpariertem Fehlerfall ein Eintrag und Bereinigung nach Bestätigung | PASS: Duplikat (Dateihash), ohne Metadaten, ohne Bild, ohne Freigabe, verwaist, nicht abspielbar (ffprobe-Fehler) je in der Liste; Bereinigung mit Bestätigung, Massenfreigabe, Zusammenführen | `web/e2e/maintenance.spec.ts` (über die Oberfläche: nicht abspielbar, Duplikat, ohne Freigabe mit Massenzuweisung; Entfernen mit Bestätigung), `go test ./internal/admin -run 'TestAdminMaintenance'` (alle sechs Arten, Zusammenführen, Bereinigen) |
| W-10 Trailer-Knopf startet YouTube-IFrame (`youtube-nocookie.com`), offline ausgeblendet | PASS | `web/e2e/trailer.spec.ts` (iframe-URL, Escape, `context.setOffline`) |
| Lasttest ≥ 45'000 Dateien: keine doppelt ausgeführten Jobs, Startseite < 300 ms p95 | PASS: 60'800 Dateien / 8'212 Ordner; lokal Erst-Scan 33 s, Queue leer nach 47 s, 0 doppelte Jobs, Home p95 99.5 ms (Median aus 3); über SMB (CT 190) 10.4 min, p95 63 ms; im CT 190 (2 vCPU) 73 s, p95 249 ms; Abbruch nach 10 s mit Fortschritt, Wiederaufnahme konvergiert | `docs/perf/M3.md` Abschnitt 1, `server/bin/slouchcat scanbench` |
| Kinderprofil-Vertragstest 10.2 über alle neuen Operationen | PASS: 55 Operationen (`scoped` 13, `admin` 24, `account` 11, `public` 7), Fixture mit Serie, Specials, Doppelfolge, Extras, Versionen, Trailern de/en, Person mit Rollen in FSK-6- und FSK-18-Film, ignorierter Datei; Personen-Seite 404 ohne sichtbare Rolle | `go test ./internal/api -run 'TestContract'` |
| Negativtest: Serie 12 → 16 macht Folgen sofort unsichtbar | PASS: Staffeln, Folgen, Special, Doppelfolge und Extras der Serie für P12 aus Listen und per ID 404, Trailer 404; zurück auf 12 wieder sichtbar; Serie, deren Folgen alle über der Stufe liegen, unsichtbar (Review-Befund 1, Migration 00010) | `go test ./internal/api -run 'TestContractRatingChange|TestContractSeriesHiddenWhenEpisodesAbove|TestContractExtrasNeverContainers'` |
| `task ci` grün (6.2 Pkt. 2) | exit 0 (eigener Lauf, 20. Oktober 2026): gen, gen:check, lint (0 issues), Go-Tests mit `-race`, Vitest (web 168 in 27 Dateien, api-client 4, design-tokens 2), Build, Playwright 178 (Chromium 89, Firefox 89, 20 Specs), Storybook-Screenshots 95 | `task ci` (Storybook-Schritt in Claude-Shells über `sg docker -c`) |
| Tastaturtest je neue Seite (6.2 Pkt. 3) | PASS: Serie, Staffel, Folge, Extra, Trailer-Dialog, Versionen im Player, `/admin/maintenance`, `/admin/items/$id`; Personen-Seite nur im Not-Found-Zustand (ohne TMDB-Schlüssel gibt es im E2E keine Besetzung; die Seite mit Rollen ist in Vitest geprüft) | `web/e2e/series.spec.ts`, `episode.spec.ts`, `extras.spec.ts`, `person.spec.ts`, `trailer.spec.ts`, `versions.spec.ts`, `maintenance.spec.ts`, `admin-item.spec.ts` |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M3.sql` (Serienbaum mit Specials und Doppelfolge, Extras, zwei Versionen, Trailer, Personen, manuelle Zuordnung, ignorierte Datei); M1a, M1b, M2 und M3 migrieren bis 00010; `M3.sql` hält den Stand bei 00008 fest, 00010 rechnet die Container beim Laden neu (`TestMigration00010RecomputesContainers`) | `go test ./internal/store -run 'TestFrozen|TestMigration0000[8]|TestMigration00010'` |
| Messwerte (6.2 Pkt. 5) | `docs/perf/M3.md` (Scan lokal Median aus 3, SMB und Container je ein Lauf, Referenzfilme); Gerätecheckliste Abschnitt 3: Desktop Chromium und Firefox bestanden, Android ausstehend (Marco), Apple ungeprüft | `docs/perf/M3.md` |
| Code-Review (separate Passage, Opus) | Server 22 Befunde (1 kritisch, 5 wichtig, 16 klein), Web 23 Befunde (0 kritisch, 4 wichtig, 19 klein); alle behoben oder begründet akzeptiert (siehe unten) | Commits `928a78a`, `618b315`, `5100421` |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (Gerätecheckliste Android/Apple; Läufe gegen TMDB, CT 190, YouTube und TVDB nicht automatisch reproduzierbar, TMDB-Lauf an der Rohdatenbank bestätigt; Personen-Seite mit Rollen nur in Vitest; B-9 im E2E teilweise, Rest in Go-Tests); eigene Läufe: `task ci` exit 0 (ci5), alle zitierten Go-Tests grün, Vertragstests 23 PASS, Namenskorpus 184/184 und 93/93, `scanbench` 60'800 Dateien (Queue leer nach 48.1 s, 0 doppelte Jobs, Home p95 115.6 ms), kein Schlüsselwert im Baum oder in der Historie, kein «ß»; acht Berichtskorrekturen übernommen (Testpakete, B-3-Beleg, Anfragenzahl in M3.md, Gerätecheckliste, DB-Stand, offene Punkte) | Verifier-Bericht (Sitzungsnotizen `m3-verifier.md`) |

### Befunde der Review-Passage und ihre Behebung

- **Kritisch (Server) – Serie blieb sichtbar, wenn alle Folgen über der Profilstufe lagen:** die
  Mindeststufe der Serie las nur die Stufe der Staffeln (immer die eigene), nie deren Mindeststufe.
  Migration 00010 rechnet Container-Kinder mit `max(effective, min_child)`; `VerifyRatings` und das
  Orakel der Fixture folgen derselben Formel; Vertragstest ergänzt.
- **Wichtig (Server):** Extras eines unsichtbaren, nicht verfügbaren oder gelöschten Elterntitels blieben
  per ID erreichbar (View `visible_items` verlangt jetzt einen sichtbaren Elternteil; der Scanner hängt
  Extras nicht mehr an soft-gelöschte Filme); `QueuePendingTrailers` wurde nie aufgerufen (jetzt nach jedem
  Voll-Scan, dazu ein einmaliger Match für Titel aus M1/M2 ohne Bildpfade); Umgebungsfehler (ffprobe
  fehlt, I/O-Fehler) wurden als dauerhaftes `probe_error` gespeichert (jetzt nur Datei-Fehler, sonst
  Retry; Datei nach `missing_since` wird neu geprobt); eine manuelle Zuordnung ging verloren, wenn ein
  Match-Job gerade lief (Job vergleicht Provider-IDs und Sperren mit seinem Schnappschuss und schreibt sonst
  nichts); Serien zerfielen in Duplikate, wenn das TMDB-Jahr vom Ordnerjahr abwich (Index bevorzugt den
  Besitzer des Ordners).
- **Klein (Server):** Bereinigen und Zusammenführen in Batches ≤ 500, Stream-Recheck nach Massenfreigabe,
  Merge und Cleanup (auch nach Teilfehler), Offset-Überlauf, gemeinsames `internal/youtubeid`, höhere
  Priorität für wartende Match-Jobs bei Zuordnung/Refresh, Folgen in «unmatched»/«unrated» nur bei
  gematchter Serie, Hash-Duplikate ohne Kleindateien und mit 200-Gruppen-Deckel, elternlose Extras nur
  einmal gehasht, Warnung je Ordner statt je Datei, `RestoreItem` nur mit vorhandener Datei, Stream-Recheck
  nach Freigabe-Änderungen durch Metadaten-Jobs (`WithVisibilityRecheck`), TVDB-Schlüssel und PIN aus
  einer Quelle. Akzeptiert: Versionslabel leer, solange die Datei nicht geprobt ist; Jobs im Backoff
  werden je Claim mitgelesen (Beobachtung).
- **Wichtig (Web):** Massenfreigabe hatte FSK 0 vorgewählt (jetzt keine Vorauswahl, Knopf gesperrt, Text
  nennt Anzahl und Stufe); Versionsmenü im Vollbild unsichtbar (Popover im Player-Container); Trailer-Dialog
  öffnete sich nach Rückkehr der Verbindung erneut (offline schliesst ihn und setzt den Fokus zurück);
  Backspace im Dialog verliess die Seite (Zurück-Tasten ignorieren Dialoge, Dialog schliesst auf Backspace).
- **Klein (Web):** Versionswechsel wartet auf das Ende der alten Sitzung, sperrt den alten Player und
  schreibt `?file=` in die URL; Speichermeldungen bleiben stehen; wiederholte Suche lädt neu; externe
  Kandidatenposter ohne Referrer; Sammel-Refresh mit Teilfehler-Hinweis; Bestätigungen nennen die Anzahl;
  Pluralformen; tote Schlüssel entfernt; Trenner und Transcode-Gründe aus den Locales; `ui/FactList` und
  `ui/CandidateCard` statt dreifacher Implementierung; E2E ohne `waitForTimeout`; Steuerleiste bleibt bei
  offenem Menü sichtbar. Akzeptiert: keine CSP (Server, später), «Alle auswählen» wählt nur die geladene Seite.

### Abweichungen und Entscheide während M3

- **Parallele Umsetzung in Worktrees:** die vier Agenten-Branches wurden per Cherry-Pick in den M3-Branch
  übernommen; Zwischenstände einzelner Commits bauen nicht für sich allein (z. B. Vertragstest ohne
  Registry-Einträge zwischen `4404f80` und `bee4e14`); Historie nicht umgeschrieben.
- **Admin-Setter statt erweitertem `Libraries`-Interface:** `admin.WithLibraryMaintenance`, `admin.WithMetadata`
  wie `WithQueue`, damit jeder Branch für sich baute.
- **Serien-Match über Staffelabfragen:** ein Job je Serie füllt vorhandene Staffeln und Folgen (2 Aufrufe je
  Staffel statt 2 je Folge); Folgen-Jobs nur für bereits gematchte Serien; Staffeln und Extras bekommen
  keinen Job (`skipped`).
- **Suche ohne TMDB-Schlüssel** antwortet `422 tmdb_key_invalid`, TVDB ohne Schlüssel `provider_not_configured`.
- **Schlüssel nur aus der Umgebung** (keine Flags, damit sie nicht in Prozesslisten stehen); die verschlüsselten
  Einstellungen `tvdb_api_key`, `tvdb_pin`, `youtube_api_key` werden gelesen, die Einstellungsseite folgt in M8.
- **YouTube-Suche mit `videoDuration=short`** (eine Suche je Sprache), Filter 60–300 s danach.
- **Job-Claim:** Index `jobs (state, priority DESC, created_at, id)` und `RequeueExpiredLeases` vor dem Claim
  (Migration 00009); die Lease-Semantik aus ADR 0002 bleibt.
- **Vertragsbeobachtungen:** `ItemDetail.trailerCount` und `DuplicateGroup.items[].libraryId` sind im Schema
  optional, der Server setzt sie immer; der strict server validiert `minLength`/`pattern`/`maxItems` nicht,
  der Admin-Dienst prüft selbst.
- **Firefox in Playwright:** ein Tab nach dem letzten Element wickelt nicht zum Seitenanfang; Tastaturtests
  starten daher wie `detail.spec.ts` vom Seitenanfang; der Fokusring eines react-aria-Checkbox/Radio liegt am
  beschrifteten Wrapper (`data-focus-visible`), der Helfer `expectVisibleFocus` erkennt ihn.
- **Entscheid 3 («Erst-Scan darf Stunden dauern»):** die Referenzgrösse braucht lokal unter einer Minute,
  über SMB rund zehn Minuten, auf zwei Kernen gut anderthalb Minuten.
- **Spike-Seite und `SLOUCHCAT_SPIKE_DIR` bleiben** bis zum Ende von Marcos Android-Lauf (27. Oktober 2026).

### Nicht in M3 (Plan) und offene Punkte für M4

1. Lauf der YouTube-Stufe gegen die echte Data API, sobald `SLOUCHCAT_YOUTUBE_API_KEY` in `deploy/.env`
   steht (Marco; der im Chat genannte Schlüssel sollte neu erzeugt werden). Einstellungsseite für Schlüssel: M8.
2. TVDB nur gegen Mocks geprüft (kein Schlüssel); TVDB-Personen ohne TMDB-ID werden nicht gespeichert,
   Tages-Shows werden nicht nach Sendedatum gematcht.
3. Filme können bei abweichendem TMDB-Jahr beim Nachliefern einer zweiten Version noch zerfallen (Ordnerregel
   gilt für Serien); Merge-Werkzeug fängt es auf.
4. Content-Security-Policy für die Web-App (Server-Header), Autoplay der nächsten Folge, Qualitätsleiter,
   Spurwechsel: M4.
5. Nächtlicher `rating.verify`-Job und Dashboard: M8 (`admin.VerifyRatings` und die Pflegeliste
   `rating_mismatch` existieren).
6. Spike-Entscheid, K-8 mit echter Domain, Gerätecheckliste Android, NVIDIA-Laufzeit: unverändert aus M2.
7. Ungemessen bzw. ohne UI-Test: Dauer einer Massenfreigabe auf eine Serie mit tausenden Folgen (Trigger-Kaskade in
   einer Transaktion), Bestätigungsdialog «Zusammenführen» (nur Vitest), Pflegefälle «ohne Bild» und «verwaist» nur
   als Go-Tests; WebKit nicht gelaufen.

## Meilenstein M2 – Konten, Profile, Zugriff

Vorab beantwortet (Entscheidungsprotokoll, 19. Oktober 2026): Frage 5 (Grundsatzentscheide 5.1–5.3) und
Frage 6 (AN-1, AN-8, AN-11, AN-14), beide wie vom Plan vorgeschlagen. Alle fünf Schritte aus
`docs/planning/03-plan-v1.md` (M2) sind umgesetzt; der Entwurf steht in ADR 0005
(`docs/adr/0005-profilwahl-sitzung.md`). Commits mit Bereich im Titel:

| Schritt | Commit | Inhalt |
|---|---|---|
| Vorab | `docs(decisions)` `87a2758` | Antworten auf Frage 5 und 6 |
| 1 Datenmodell, Profilwahl, PIN | `feat(auth,api)` `68ce178` | Migration 00007 (Konto-Obergrenze und -Bibliotheken, `profiles.pin_hash`, `devices`, `pin_attempts`, `invitations`, `sessions` neu aufgebaut mit nullable `profile_id` und `device_id`, View `visible_items` mit `min(profile, account)`), Anmeldung ohne Profil, `selectProfile` mit PIN (argon2id) und Sperrkurve AN-11 je Profil und Gerät, Sichtbarkeitsstufe `account`, Profilverwaltung `/profiles` nur mit Hauptprofil, `admin` nur Hauptkonto plus Hauptprofil, Geräte-Cookie, `SLOUCHCAT_TRUSTED_PROXIES`, `Clear-Site-Data` und Bild-URLs mit `p=` (offener M1a-Punkt Bildcache) |
| 2 Sichtbarkeit, Vertragstest | `feat(visibility,admin)` `966291f` | System-Scope im `visibility`-Reader für die Freigabe-Übersteuerung `PUT /admin/items/{id}/rating` (Trigger vererben Serie → Staffel → Folge), Fixture mit Serienbaum und Gastkonto, Vertragstest über **alle 41 Operationen** (Registries für `scoped`, `account`, `admin`, `public`), Negativtests Freigabe-Anhebung, Gast-Entzug, Bibliotheksrecht, Profilsprache |
| 3 Einladungen, Gäste, Entzug | `feat(auth,api)` `65d9ba2` | Einladungslinks einmalig, 7 Tage, widerrufbar (nur SHA-256 gespeichert), Gastkonten mit Obergrenze und Bibliotheksliste, `GET/PATCH/DELETE /admin/guests`, Entzug beendet Streams, widerruft Sitzungen und Stream-Tokens und löscht das Konto |
| 4 Profilsprache, Akzent, Web | `feat(web)` `afd0dff` | Seiten `/profiles` («Wer schaut?» mit PIN-Dialog und Sperr-Countdown), `/settings/profiles` (Name, Stufe, Sprache, Akzent-Farbfelder, Bibliotheken, PIN), `/admin/access` (Einladungen, Gäste), `/invite/$token`; Profilwechsel wendet Sprache und Akzent ohne Neuladen an, leert Query- und Service-Worker-Bildcache; nur die erkannte Sprache im Start-Bundle (430 kB, unter M1b) |
| 5 HTTPS | `feat(deploy)` `8ad3d63` | Compose-Profil `https` mit Caddy 2.10 (`deploy/Caddyfile`, Let's Encrypt bzw. interne CA für `localhost`), `compose.https-only.yaml` (8096 nicht veröffentlicht), README-Abschnitte «HTTPS mit Caddy» und «Eigener Reverse-Proxy» (nginx, Traefik, Caddy) |
| Review-Korrekturen | `fix(server,deploy)` `a7261d1`, in `afd0dff` enthalten (Web) | Server 18 Befunde (1 kritisch, 4 wichtig, 13 klein), Web 20 Befunde (5 wichtig, 15 klein), siehe unten |

### Definition of Done (Plan M2 plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| K-1 Login E-Mail/Passwort, 401 bei falschem Passwort; Profil nur `name`, `image` optional | PASS; Schema-Test: `Profile`, `ProfileSummary`, `ProfileRequest`, `ProfileUpdate` ohne E-Mail-/Passwortfeld, `ProfileRequest` verlangt nur `name` | `go test ./internal/api -run 'TestLogin|TestContractProfileHasNoCredentials'` (401 in `auth_handlers_test.go`), `web/e2e/login.spec.ts` (Fehlermeldung) |
| K-2 Profile anlegen, ändern, löschen; Stufen 0/6/12/16/18; PIN setzen/entfernen; Bibliotheksrecht entziehen → unsichtbar | PASS | `web/e2e/profiles.spec.ts` (jede Stufe wählbar, PIN setzen und entfernen, Löschen mit Bestätigung, 11. Profil abgewiesen), `go test ./internal/api -run TestContractLibraryRightRevoked` |
| K-3 Vertragstest 10.2: 0 Lecks über alle Operationen, P0–P18 positiv und negativ | PASS: 41 Operationen (`account` 11, `admin` 12, `public` 7, `scoped` 11), Profile P0, P6, P12, P16, P18, PX (ohne Bibliothek X), Gastprofile PG und PG18 (Konto auf 12 gedeckelt), Sitzung ohne Profil; unsichtbar → 404; Operation ohne Registry-Eintrag lässt den Test fehlschlagen. Fixture: Filme und eine Serie; die weiteren Fixture-Teile aus 10.2 (Hörbuch, Podcast, Sammlung, Person, Extras, Untertitel, Seerr, SSE, Offline) folgen mit ihren Meilensteinen, die Operationen existieren noch nicht | `go test ./internal/api -run 'TestContractCoversEveryOperation|TestContractChildProfiles|TestContractAccountOperations|TestContractAdminOperations|TestContractPublicOperations'` |
| Negativtest: Serie von 12 auf 16 → Folgen für P12 sofort unsichtbar | PASS: Serie, Staffel, Folgen aus `/home` und per ID 404, laufender HLS-Stream einer Folge → 404 beim nächsten Segment, offene Range-Antwort wird beendet; zurück auf 12 → wieder sichtbar; Folge mit eigener Stufe 16 bleibt für P12 unsichtbar | `go test ./internal/api -run 'TestContractRatingChange'` |
| K-4 PIN beim Wechsel verlangt; Sperrkurve AN-11 mit Uhr-Mock | PASS: 3. Fehlversuch 30 s, dann 60 s, 120 s … bis 15 min, je Profil und Gerät der Sitzung, überlebt Neustarts; Obergrenze 20 Fehlversuche/h je Profil; Zähler verfällt nach 24 h | `go test ./internal/auth -run 'TestPIN|TestSelectProfile'`, `web/e2e/profiles.spec.ts` (Dialog, falsche PIN 403, Sperre 429 mit Countdown) |
| K-6 Einladung → Gastkonto → eigenes Profil; Gast 403 auf `admin`; nur freigegebene Bibliotheken; benutzter/abgelaufener Link → 410 | PASS | `web/e2e/invite.spec.ts`, `web/e2e/access.spec.ts`, `go test ./internal/auth -run TestInvitation`, `go test ./internal/api -run 'TestContractAdminOperations|TestInvitationFlow'` |
| K-7 Entzug → 401 auf allen Sitzungen und Stream-Tokens innert 1 s | PASS: Median 1.2 ms bis Cookie und Token 401 antworten, 1.2 ms bis die offene Range-Antwort geschlossen ist (Test bricht ab > 1 s) | `go test ./internal/api -run 'TestContractGuestRevocation' -count=5 -v`, `docs/perf/M2.md` 2 |
| K-8 HTTPS-Domain mit gültigem Zertifikat (Caddy-Profil); 10.2 ohne UI direkt gegen die API | TEILWEISE: lokal mit interner CA geprüft (HTTP/2 200 über Caddy, Login setzt Cookie mit `Secure`, Range 206, HTTP → 308); echte Domain mit Let's Encrypt nur durch Marco prüfbar; 10.2 läuft als Go-Test rein gegen die API | `task deploy:caddy:validate`, Übergabenotiz des Deploy-Agenten, `deploy/README.md` |
| C-3 Schlüsselvergleich de/en = 0 fehlende Schlüssel; Profilwechsel wechselt Sprache ohne Neuladen | PASS | Vitest `locales.test.ts`, `web/e2e/profiles.spec.ts` (de → en: Überschriften, `html lang` und Akzent ohne `reload`) |
| B-3 Titel/Beschreibung in Profilsprache, Fallback en | PASS: P6 (en) «Movie 06», P12 (de) «Film 12», Sprachwechsel wirkt ab der nächsten Anfrage; Fallback auf en im Unit-Test (der Vertragstest hat keinen Fallback-Fall) | `go test ./internal/api -run TestContractProfileLanguage`, `go test ./internal/visibility -run TestPickTextsFallback` |
| AN-8 Freigaben-Abbildung DE → AT → CH → GB → US inkl. US-TV | PASS (Tabelle aus Plan 5.7 vollständig getestet) | `go test ./internal/metadata -run TestFSK` |
| `task ci` grün (6.2 Pkt. 2) | exit 0 (eigener Lauf, 19. Oktober 2026) | gen, gen:check, lint (0 issues), Go-Tests mit `-race` (alle Pakete ok), Vitest (web 124 in 22 Dateien, api-client 4, design-tokens 2), Build, Playwright 102 (Chromium 51, Firefox 51, 12 Specs), Storybook-Screenshots 70 |
| Tastaturtest je neue Seite (6.2 Pkt. 3) | PASS: `/profiles`, `/settings/profiles`, `/admin/access`, `/invite/$token` (Pfeile, Tab, Enter, Escape, Zurück, sichtbarer Fokus, keine Fokusfalle) | `web/e2e/profiles.spec.ts`, `access.spec.ts`, `invite.spec.ts` |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M2.sql` (Hauptkonto mit drei Profilen, Gastkonto, Einladungen, Übersteuerungen; 92 Zeilen); M1a und M1b migrieren weiterhin, 00007 behält Sitzungen und Wiedergabesitzungen. Für M2.sql prüft `TestFrozenStatesMigrate` vorerst nur das Laden (00007 ist die jüngste Migration; aussagekräftig ab M3) | `go test ./internal/store -run 'TestFrozen|TestMigration00007'` |
| Messwerte und Gerätecheckliste (6.2 Pkt. 5) | `docs/perf/M2.md`: PIN-Prüfung 26.0 ms, Profilwahl mit PIN 26.8 ms, ohne 0.04 ms, Login 27.3 ms, Entzug → 401 1.2 ms; Gerätecheckliste Abschnitt 4: «Profilwechsel mit PIN» Desktop Chromium und Firefox bestanden, Android ausstehend (Marco), Apple ungeprüft | `go test ./internal/auth -bench .`, `docs/perf/M2.md` 4 |
| Code-Review (separate Passage, Opus) | Server 18 Befunde, Web 20 Befunde, alle behoben oder begründet akzeptiert (siehe unten) | Commits `a7261d1`, `afd0dff` |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (K-8 mit echter Domain und Let's Encrypt nur durch Marco prüfbar; Gerätecheckliste Android/iPhone/iPad/Safari ausstehend bzw. ungeprüft; WebKit ungeprüft); eigene Läufe: Vertragstests mit `-race` 17 PASS, Playwright `profiles/access/invite` (Chromium) 20 von 20, Vitest 124, `task gen` ohne Diff, Entzug → 401 in 0.7–1.8 ms, Benchmarks reproduziert; sechs Berichtskorrekturen übernommen (K-1-Schema-Test ergänzt, B-3-Fallback-Beleg, Gerätecheckliste in `docs/perf/M2.md`, DB-Hinweis, Fixture-Umfang, `account` in CLAUDE.md Regel 7) | Verifier-Bericht |

### Befunde der Review-Passage und ihre Behebung

- **Kritisch (Server) – PIN-Sperre per Cookie umgehbar:** der Zähler hing am Geräte-Cookie, das jede Anfrage
  neu setzen konnte. Jetzt zählt das Gerät der Sitzung (`sessions.device_id`, beim Anmelden festgelegt, nie
  geändert) plus eine Obergrenze je Profil über alle Geräte (20 Fehlversuche/h → 15 min).
- **Wichtig (Server):** Einladungs-Tokens standen im Request-Log und im Problem-`instance` (Pfadsegment wird
  jetzt redigiert, Test); Entzug lief in der Reihenfolge Streams → Löschen (jetzt Sitzungen widerrufen →
  Streams beenden → löschen → nochmals beenden; Registry kennt Konto und Profil); gesenkte Freigaben
  (Obergrenze, Bibliotheksrecht, Übersteuerung) beendeten offene Direktstreams nicht (`RecheckVisibility`);
  `private` als vertrauenswürdige Proxys ist mit veröffentlichtem 8096 unsicher (README, Limiter gedeckelt).
- **Klein (Server):** Profilzahl in der Transaktion, verschwundenes Profil → 404, Zählerverfall 24 h,
  Migration 00007 in einer Transaktion (Vorlage ergänzt), Übersteuerung löschen reiht Metadaten-Job ein,
  leere Bibliotheksauswahl → 422, Gastgrenze kappt Profile, Geräte/Zähler nach 400 Tagen aufgeräumt,
  Einladungsantwort `no-store`, HSTS im Caddyfile, Testlücken (Fremdprofile, Orakel der Fixture).
  Akzeptiert: `email already_exists` lässt Inhaber eines gültigen Links Adressen testen.
- **Wichtig (Web):** leere oder noch ladende Bibliotheksliste weitete Rechte beim Speichern auf «alle» aus
  (jetzt kein Formular ohne bekannte Liste, gespeicherte Rechte werden nie verbreitert); Service-Worker-Bildcache
  überlebte Logout und Wechsel (wird geleert); Bearbeiten des aktiven Profils leerte den Katalog-Cache nicht;
  PIN blieb im MutationCache (gcTime 0, reset); der Client rechnete `min(profile, account)` selbst (Regel 12;
  jetzt beide Werte angezeigt, nichts umgeschrieben).
- **Klein (Web):** Countdown ab dem ersten Render gesperrt, jedes 429 mit Pause, `auth`-Query überlebt den
  Wechsel, `autoComplete="one-time-code"`, Rückkehrziel `next` nochmals geprüft (eine echte offene
  Weiterleitung), MutationCache behandelt 401/`profile_required`, Sperrdauer für Screenreader, gemeinsame
  Helfer, tote Schlüssel, Kachel-Skeletons, Locale-Split (nur erkannte Sprache im Start-Bundle), Tests
  für Cache-Leerung und Bibliothekseinschränkung.

### Abweichungen und Entscheide während M2

- **Sichtbarkeitsstufe `account`** (ADR 0005): Sitzung ohne gewähltes Profil für Wähler und Profilverwaltung;
  `scoped` ohne Profil → `403 profile_required`; `admin` nur Hauptkonto **und** Hauptprofil.
- **Profilverwaltung nur mit aktivem Hauptprofil:** Alle Profile eines Haushalts teilen das Konto-Cookie; der
  Elternteil schützt sein Hauptprofil mit einer PIN (wie die Profilsperre bei Netflix). Gäste verwalten so ihre
  eigenen Profile.
- **Profilwechsel in place** (kein neues Cookie); die Wiedergabesitzungen der Sitzung werden widerrufen.
- **`GET /libraries`** (account) kam während der Umsetzung dazu: Gäste brauchen Bibliotheksnamen.
- **Freigabe-Übersteuerung** (`PUT /admin/items/{id}/rating`) ist in M2, weil der Negativtest 10.2 sie
  verlangt; sie sperrt `own_rating` in `locked_fields`. Löschen reiht `metadata.match` ein (füllt nur Filme;
  Serien bleiben bis M3 unbewertet).
- **`X-Forwarded-For` wird ohne `SLOUCHCAT_TRUSTED_PROXIES` ignoriert** (vorher geglaubt): Verhaltensänderung,
  im README beschrieben; `X-Forwarded-Proto` entscheidet weiter über `Secure`.
- **Profilbild:** `image` bleibt im Schema optional, ein Upload ist nicht gebaut (Avatar = Initiale auf Akzent).
- **Migrations-Vorlage:** DDL zwischen `BEGIN;` und `COMMIT;`, PRAGMAs ausserhalb (00007 ist die erste).
- **Zwischenstände der Server-Commits:** Vertrag und generierter Code liegen vollständig im Commit zu Schritt 1;
  das Go-Paket `api` baut erst mit dem Commit zu Schritt 3 wieder (strict-server-Interface). Historie nicht
  umgeschrieben.
- **E2E-Infrastruktur:** der Testserver läuft mit `SLOUCHCAT_TRUSTED_PROXIES=private`, jeder Test erhält per
  `X-Forwarded-For` eine eigene Adresse (10 Versuche/min je Adresse); die 30-s-Wiederfreigabe des
  PIN-Knopfs ist nur in Vitest mit Fake-Timern geprüft.
- **Spike-Seite und `SLOUCHCAT_SPIKE_DIR` bleiben** bis zum Ende von Marcos Android-Lauf (27. Oktober 2026).

### Nicht in M2 (Plan) und offene Punkte für M3

1. K-8 mit echter Domain und Let's Encrypt durch Marco prüfen (`task deploy:up:https`, README); HTTP/3 ungeprüft.
2. Spike-Entscheid endgültig machen, Spike-Seite und `SLOUCHCAT_SPIKE_DIR` entfernen (nach dem 27. Oktober).
3. Serien im Scanner und Metadaten (M3); bis dahin bleibt eine Serie mit gelöschter Übersteuerung unbewertet.
4. Profilbild-Upload (K-1 «optional ein Bild»): Schema vorhanden, Upload offen.
5. WebKit/Safari weiterhin ungeprüft (Entscheid 2); Gerätecheckliste «Profilwechsel mit PIN» am Android-Handy
   durch Marco.
6. NVIDIA-Container-Laufzeit, Qualitätsleiter, Admin-Dashboard: unverändert aus M1b.


## Meilenstein M1b – Durchstich Teil 2: HLS, Seeking, Design

Alle sechs Schritte aus `docs/planning/03-plan-v1.md` (M1b) sind umgesetzt; Entscheid 4 (AN-17) und die
GPU-Durchreichung in den Testcontainer stehen in `docs/planning/04-entscheidungen.md`. Commits mit Bereich im
Titel (ein Commit je Schritt, die Review-Korrekturen in einem eigenen):

| Schritt | Commit | Inhalt |
|---|---|---|
| 1 HLS, Seeking | `feat(transcode)` `72e5eef` | Paket `transcode`: `Detect` (NVENC, QSV, VAAPI, Software mit Test-Encode), `NewPlan` (Transcode 4-s-Raster, Remux auf Keyframe-Grenzen ≥ 4 s aus dem Index), `Manager`/`Session` mit Spulmodell (von der Platte, warten, oder ffmpeg am Zielsegment neu starten), fMP4 über den Segment-Muxer mit durchgehender Zeitachse (ADR 0003), `hvc1` für HEVC-Remux, Pipelines je Backend als Golden-Tests, `hlsbench` |
| 2 Sitzungen, Token | `feat(playback)` `9f45bea` | Migration 00005 `playback_sessions`, Stream-Token nach 5.4 (HMAC-SHA256, HKDF-Schlüssel aus `secret.key`, Ablauf und Widerruf in der Zeile), Entscheidung Direct/Remux/Transcode nach 10.3 aus Probe und Client-Fähigkeiten, HLS-Endpunkte als `http.Handler`, `DELETE /playback/sessions/{id}`, Logout widerruft, `Referrer-Policy: no-referrer`, Player mit hls.js (ADR 0004), Playwright `hls.spec.ts` und `stream-token.spec.ts`, zwei 90-s-Testclips |
| 3 Admission Control | `72e5eef`, `9f45bea`, Messung `docs/perf/M1b.md` 3 | Kosten nach Quelle und Pipeline (4/3/2/1.5/0.5/0.25), Budget je Backend, Warten bis 10 s dann 503 `transcode_busy`, FIFO, `nice 10`, `oom_score_adj 500`; Kalibrierung auf Entwicklungsrechner (NVENC, Software) und Testcontainer (QSV, Software) |
| 4 HDR | Messung `docs/perf/M1b.md` 4 | HDR10-4K → 1080p-SDR auf NVENC (CPU-Tonemapping, Ubuntu-ffmpeg ohne `tonemap_cuda`), QSV im Testcontainer (`vpp_qsv`) und Software auf 2 und 28 Kernen; Handy-Startzeit ausstehend (Marco) |
| 5 Bilder, Design | `feat(metadata)` `c685fdc`, `feat(web)` `b328782` | Bildpipeline über ffmpeg (Original behalten, Poster w200/400/800, Backdrop w780/1280/1920, WebP + JPEG, `Vary: Accept`, Akzentfarbe per `palettegen`), Migration 00006; Profil- und Titel-Akzent als CSS-Variablen, Poster-Glow, Backdrop-Tint, Fokusbewegung überall 180 ms (auch der Fokus-Scroll), Storybook 10 mit 54 Screenshot-Baselines in `task ci`, arm64-Image (Dockerfile-Fehler `TARGETARCH` behoben), CI-Job für beide Plattformen |
| 6 Spike, Rückfall | Doku | `docs/perf/M1-ios-offline.md` (Entscheid, Android-Zeilen ausstehend), Rückfallkriterium 2.5 unten |
| Review-Korrekturen | `fix(server,web)` | 23 Befunde der Review-Passage (1 kritisch, 6 wichtig, 16 klein), siehe unten |

### Definition of Done (Plan M1b plus 6.2) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| HEVC-Transcode startet in Firefox in < 5 s (1080p) | PASS: Firefox 284–338 ms, Chromium 373–376 ms (720p-Clip, NVENC); echter 1080p-HEVC-Film serverseitig 362 ms (NVENC) / 514 ms (Software), im eingebetteten Chromium 445 ms; ein Firefox-Wert mit 1080p-Film fehlt (Abstand zum Budget > 10×) | `web/e2e/hls.spec.ts`, `docs/perf/M1b.md` 1 |
| Spulen auf 20/50/80 % spielt in < 3 s weiter (Transcode und Remux) | PASS: langsamster Sprung 438 ms (Firefox, Software); Remux 30–254 ms; echter Film 557–960 ms | `docs/perf/M1b.md` 1 |
| Remux-HEVC spielt in Safari | **ungeprüft** (keine Hardware, Entscheid 2); `hvc1`-Tag und CODECS-String gesetzt, HEVC-Remux in Firefox 157 geprüft (Start 87 ms) | `docs/perf/M1b.md` 1 |
| HDR-Messwerte für NAS und Entwicklungsrechner | PASS: QSV 0.8 s erstes Segment (5.5× Echtzeit), NVENC 1.1 s, Software 28 Kerne 1.6 s, Software 2 Kerne 5.1 s und nicht echtzeitfähig (AN-17) | `docs/perf/M1b.md` 4 |
| Kalibrierte Kosten und Budgets | PASS: NVENC 12 (Treiberlimit 8 Sitzungen), QSV 8, Software Kerne/2, Remux 0.5 bestätigt | `docs/perf/M1b.md` 3 |
| Stream-Token nach Widerruf → 401 innert 1 s | PASS: 0–2 ms (Chromium, Firefox); laufende Range-Antworten werden beim Widerruf abgebrochen (Review I2) | `web/e2e/stream-token.spec.ts`, `go test ./internal/playback/ -run TestRevokeEndsOpenStream`, `go test ./internal/api/ -run TestStopEndsRunningRangeResponse` |
| Spike-Bericht mit Entscheid | TEILWEISE: Desktop-Ergebnisse und AN-20-Befund ausgewertet, Entscheid vorläufig; Android-Lauf durch Marco läuft (Tag 0 bis Tag 8) | `docs/perf/M1-ios-offline.md` |
| Images amd64 und arm64 starten | PASS: amd64 `healthy` 1.19–1.25 s; arm64 unter QEMU `healthz` nach 0.6–0.8 s, `healthy` 1.3–1.4 s; echte arm64-Hardware fehlt | `docs/perf/M1b.md` 6, `task deploy:healthy-time:arm64` |
| `task ci` grün (6.2 Pkt. 2) | exit 0 | gen, gen:check, lint (0 issues), Go-Tests mit `-race`, Vitest (web 68, api-client 4, design-tokens 2), Build, Playwright 62 (Chromium und Firefox), Storybook-Screenshots 55 |
| Kinderprofil-Vertragstest 10.2 | PASS für alle scoped-Operationen inkl. der vier HLS-Binärendpunkte und `stopPlayback` mit Token-Fixtures je Profil; unsichtbar → 404, fremdes/widerrufenes Token → 401 | `go test ./internal/api/ -run TestContractChildProfiles` |
| Tastaturtest je neue/geänderte Seite (6.2 Pkt. 3) | PASS: Player (`player.spec.ts`, `hls.spec.ts`), Startseite und Detail (unverändert grün) | `task e2e` |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M1b.sql` (10 Titel, Keyframe-Index, Fortschritt, beendete Wiedergabesitzung); M1a.sql migriert weiterhin | `go test ./internal/store/ -run TestFrozen` |
| Messwerte und Gerätecheckliste (6.2 Pkt. 5) | `docs/perf/M1b.md` Abschnitte 1–8 | |
| Code-Review (separate Passage, Opus) | 23 Befunde, alle behoben (siehe unten) | Commit `fix(server,web)` |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (Safari/iOS ungeprüft, Android-Spike und Handy-Startzeit ausstehend, arm64 nur unter QEMU, `tonemap_cuda` und VAAPI ungeprüft); eigene Läufe: `task ci` exit 0, Play bis erstes Segment 255 ms, Widerruf → 401 in 0 ms; zwei Berichtskorrekturen übernommen (Testbefehl, Firefox-1080p-Hinweis) | Verifier-Bericht, CI-Log |

### Befunde der Review-Passage und ihre Behebung

- **Kritisch – Segment-Vollständigkeit:** der Segment-Muxer von ffmpeg schreibt den Listeneintrag vor den
  Segmentdaten; die Sitzung hielt ein gelistetes Segment für fertig (beobachtet als `read … EOF` in der
  Kalibrierung, im schlimmsten Fall ein verkürztes Segment mit passender Content-Length). Jetzt gilt ein
  Segment erst als fertig, wenn seine Boxen genau am Dateiende schliessen (`moof` vorhanden, letzte Box
  `mdat`); unvollständige Dateien werden bis 2 s erneut geprüft.
- **Wichtig:** Remux ohne Keyframe-Index driftete bei langen GOPs (Index wird jetzt vor dem Start berechnet,
  20 s Limit, sonst Transcode mit `keyframes_pending` und Job mit höchster Priorität); Widerruf beendet
  auch laufende Range-Antworten (Kontext-Registry je Wiedergabe, Prüfung alle 5 s, Schreibdeadline);
  Wettlauf Stop/Start liess ffmpeg verwaist weiterlaufen (`ErrClosed` in `startLocked`, Manager-Kontext);
  ffmpeg lief bis zum Filmende voraus und ruhende Sitzungen behielten ihre Dateien (Pause nach 8 Segmenten
  Vorlauf, kalte Sitzungen nach 10 min, Sweep alle 60 s im Hintergrund); die Web-App stellte die
  Play-Anfrage bei Netzwechsel erneut (einmal je Mount, Stop je Sitzungs-ID); Start begann immer bei Segment
  0 statt an der Fortsetzungsposition.
- **Klein:** gemeinsame HDR-Regel (nur Transferkurve), I/O ausserhalb des Mutex, neueste Anfrage gewinnt
  (`ErrRestarted` → 503 `segment_restarted`), Fehlerbegrenzung je Startsegment, ENOENT → 404, Re-Check der
  Zeile nach der Zulassung, Wiederaufbau der Transcode-Sitzung nach Server-Neustart, Akzentfarbe bleibt bei
  Palettenfehler erhalten, Poster-Fallback auf M1a-w500 bis die Pipeline lief, gesperrte Poster werden aus
  dem Original skaliert, High-10/4:2:2 gehen in den Transcode, `Detect` mit 10-s-Deadline, FIFO-Zulassung,
  hls.js versucht eine Wiederherstellung, `--sc-item-accent` vererbt nicht mehr.
- **Offen gelassen (dokumentiert):** die Qualitätsleiter (nächstniedrigere Qualität bei SDR, M4); Remux
  nach einem Server-Neustart kopiert nur AAC-Audio, weil die Client-Fähigkeiten nicht gespeichert sind
  (M4 speichert Geräteprofile); `hvc1` bei HEVC mit nur In-Band-Parametersätzen ungeprüft (Safari fehlt);
  ein verspäteter Keyframe-Job rechnet den Index ein zweites Mal (harmlos); der Akzent-Retry-Zähler lebt im
  Speicher.

### Rückfallkriterium 2.5 (Ende M1b)

- **Signal 1 (Aufwand):** Ein getrenntes Aufgabenprotokoll mit Stunden gibt es nicht; die Commit-Zeiten und
  die Session-Notizen dienen als Protokoll. Mit `server` getaggter Aufwand (Wanduhr der Agenten-Sessions):
  M0 rund 1 h (18.10. 19:33–20:18), M1a rund 5 h (18.10. 21:33 – 19.10. 00:46 plus Nachträge 11:05–12:52),
  M1b rund 4 h (19.10. 13:55–17:30, vier parallele Ströme plus Review und Korrekturen). Zusammen unter einem
  Arbeitstag; die Schwelle von 26 Arbeitstagen ist um mehr als eine Grössenordnung unterschritten.
  **Signal 1: nein.**
- **Signal 2 (Ursache):** Der Review-Agent hat die 23 M1b-Befunde nach der Checkliste eingestuft: 5
  Go-spezifisch (alle Nebenläufigkeit: Stop/Start-Wettlauf, Mutex während I/O, konkurrierende Leser, ENOENT
  nach Schliessen, Zulassungsfenster), 18 nicht Go-spezifisch (ffmpeg-Verhalten, Fachlogik, Browser, CSS,
  Entwurf). Kein Befund aus Typsystem, Generics, fehlender Bibliothek, sqlc oder oapi-codegen. Alle Befunde
  wurden in **einer** Korrekturrunde behoben; keine Aufgabe brauchte mehr als zwei Runden. M1a: 12 Befunde,
  keiner Go-spezifisch, eine Runde. **Signal 2: nein.**
- **Folge:** kein Prototyp in Option A; Go bleibt (Eintrag im Entscheidungsprotokoll).

### Abweichungen und Entscheide während M1b

- **Segment-Muxer statt hls-Muxer** (ADR 0003): der hls-Muxer schneidet auf einem am ersten Paket nach dem
  Seek verankerten Raster; Remux-Grenzen wären nach einem Neustart anders als in der Playlist. Der
  Segment-Muxer mit `-copyts`, `frag_discont`, `use_editlist=0` und einer Zeitachse «Quelle + 10 s» liefert
  identische `tfdt` über Neustarts (Test ±2 ms).
- **hls.js auch für Desktop-Safari** (ADR 0004): Playwright-Chromium meldet `canPlayType(mpegurl)` «maybe»;
  der Player nutzt hls.js, wo das klassische `MediaSource` existiert, natives HLS nur auf dem iPhone
  (`ManagedMediaSource`). Folge: Desktop-Safari bekommt Tonemapping statt HDR-Durchleitung.
- **Firefox 157 dekodiert hier HEVC Main 10** (System-ffmpeg) und bekäme Remux; der Transcode-Test meldet
  deshalb nur H.264. Plan 10.3 nennt für Firefox «Transcode»; die Entscheidung folgt den gemeldeten
  Fähigkeiten, nicht dem Browsernamen.
- **NVENC auf der RTX 4070 ohne `tonemap_cuda`** (Ubuntu-ffmpeg 6.1.1): Tonemapping auf der CPU, NVDEC und
  NVENC auf der GPU. Das Image hat jellyfin-ffmpeg mit `tonemap_cuda`, aber die NVIDIA-Container-Laufzeit
  fehlt auf dem Entwicklungsrechner (sudo, `scripts/install-system-tools.sh` ergänzen).
- **GeForce-Sitzungslimit:** mehr als 8 gleichzeitige NVENC-Encoder scheitern; das Budget 12 hält das ein.
- **QSV im Testcontainer:** jellyfin-ffmpeg erkennt die UHD 630 über MediaSDK, `vpp_qsv` übernimmt
  Skalierung und Tonemapping; `Detect` protokolliert den gescheiterten NVENC-Versuch auf INFO.
- **Remux mit AAC-Encode** für DTS/AC3-Ton (Plan 10.3 Zeile 4, eigentlich M4) ist drin, weil die
  Alternative ein voller Video-Transcode wäre.
- **Storybook-Screenshots laufen im Playwright-Container** (`mcr.microsoft.com/playwright`), damit die
  Schriften auf Mint und dem CI-Runner gleich sind; einmaliger Pull 986 MB.
- **Dockerfile:** `ARG TARGETARCH=amd64` gewann über `--platform`; ein arm64-Build nahm amd64-Pakete. Behoben.
- **Zwei Agenten-Streams in gemeinsamen Dateien:** die Commits wurden mit `git hash-object`/`update-index`
  so geschnitten, dass jeder Commit baut (Prüfung in temporären Worktrees).
- **Spike-Seite und `SLOUCHCAT_SPIKE_DIR` bleiben**, bis Marcos Android-Lauf (Bestand nach 8 Tagen)
  abgeschlossen ist; Entfernen ist dann ein eigener kleiner Commit.
- **`SLOUCHCAT_HW`** (`auto|nvenc|qsv|vaapi|software`), **`SLOUCHCAT_TRANSCODE_BUDGET`** (0 = kalibrierter
  Standard), Transcode-Arbeitsbereich `<cache>/transcode` (beim Start geleert).

**Noch ausstehend (nicht gated):** Android-Lauf des Spikes (Tag 0, 1, 3, 8) und HLS-Startzeit am Handy
durch Marco; Nachtrag in `docs/perf/M1-ios-offline.md` und `docs/perf/M1b.md` 4 und 8.

## Offene Punkte für M2

1. Spike-Entscheid endgültig machen, Spike-Seite und `SLOUCHCAT_SPIKE_DIR` entfernen.
2. NVIDIA-Container-Laufzeit auf dem Entwicklungsrechner (sudo, Marco), damit `tonemap_cuda` im Image
   gemessen werden kann; VAAPI/AMD bleibt «best effort».
3. Qualitätsleiter und Geräteprofile (W-7) in M4; Safari/iOS bleiben ungeprüft bis Hardware da ist.
4. Admin-Oberfläche für Budgets und laufende Streams (W-6, M8); bis dahin Log und `SLOUCHCAT_TRANSCODE_BUDGET`.
5. Bildcache im Browser nach Logout/Profilwechsel (seit M1a offen, relevant ab M2).


## Meilenstein M1a – Durchstich Teil 1: Scan, Direct Play, Startseite

Alle fünf Schritte aus `docs/planning/03-plan-v1.md` (M1a) sind umgesetzt, Commits mit Bereich im Titel:

| Schritt | Commits | Inhalt |
|---|---|---|
| 1 Offline-Spike | `feat(spike)` | `testdata/generate-spike-media.sh` (zwei 1.54-GB-Dateien: fMP4 mit globalem `sidx`, `faststart`), Endpunkt `/api/v1/spike/{variant}` mit Range (nur mit `SLOUCHCAT_SPIKE_DIR`), Test-PWA unter `/spike/` mit beiden Schreibwegen (`createSyncAccessHandle` im Worker, `createWritable`), Wiederaufnahme, Wiedergabe per Blob-URL und per Service-Worker-Range, Spulmessung, Dauerlauf, Bestandsprüfung, Protokoll als JSON; Bericht `docs/perf/M1-ios-offline.md` |
| 2 Fundament | `feat(server)` ×2 | Vertrag mit allen Operationen und `x-visibility`; Migrationen 00002–00004 (Konten, Profile, Sitzungen, Bibliotheken, `items`/`media_files`/`tracks`/`images`, `progress`, `progress_events`), View `visible_items`, Trigger für `effective_rating`, `available`, `min_child_rating`; `secrets` (AES-256-GCM, `/config/secret.key`), `auth` (argon2id, Sitzungs-Cookie, SHA-256-Token), Assistent, Login, Session-Middleware (erzwingt `x-visibility` je Route aus dem eingebetteten Vertrag), CSRF-Header |
| 3 Scanner, Metadaten | `feat(server)` | Namensparser (184 Pfadmuster, 100 %), NFO, Datei-Identität (dev/inode/size, Teil-Hash), Scan in Batches ≤ 500 mit Löschschutz, Soft-Delete nach 24 h, Watcher (inotify lokal, adaptives Stat-Polling für NFS/SMB), Probe mit Keyframe-Index, TMDB de/en über `ratelimit` (20/s, 429-Backoff), AN-8-Freigaben, Bilder unverändert unter `/cache/images`, Auslieferung nur über `/items/{id}/images/...` mit Scope |
| 4 Startseite, Detail | `feat(server)`, `feat(web)` | `visibility` als einziger Lesepfad, Startseite (Karussell «Cat's Empfehlungen» als Platzhalter, «Weiterschauen», «Neu hinzugefügt», leere Reihen entfallen), Detailseite, Design-System-Komponenten in `web/src/ui`, Pfeiltasten-Navigation mit echtem DOM-Fokus, PNG-Icons, Service Worker |
| 5 Direct Play | `feat(server)`, `feat(web)` | Range-Stream über `paths` mit Sitzungs-Cookie, `POST /items/{id}/play`, Fortschritt alle 10 s/Pause/Ende/Verlassen, Fortsetzen, Player mit Tastatur; Assistent, Login, Admin-Bibliotheken als Seiten |

### Definition of Done (Plan M1a plus 6.2 und Abnahmematrix) mit Belegen

| Kriterium | Ergebnis | Beleg |
|---|---|---|
| Frischer Stack per Compose: Assistent → 20 generierte + 5 eigene Filme in < 5 min mit Postern | **9.5 s** (zweiter Lauf mit dem finalen Image: 10.5 s) für 20 generierte + 12 eigene (NFS) Titel, alle mit Poster und Backdrop; `healthy` nach 1.6–1.7 s | `docs/perf/M1a.md` Abschnitt 2a, Container-Log ohne Warnungen |
| Umbenennung einer Datei behält den Fortschritt | PASS | `go test ./internal/library/ -run TestScanRenameKeepsItemAndProgress`: Datei und Ordner umbenannt → gleiche `media_files.id`, gleiches Item, `progress`-Zeile bleibt |
| Abgehängte Bibliothekswurzel löscht nichts | PASS | `go test ./internal/library/ -run TestLossProtection`: fehlende Wurzel → `aborted/root_missing`, leere Wurzel → `root_empty`, 3 von 10 Dateien weg → `loss_over_threshold` ohne Änderung; nach `accept-loss` übernommen; 1 von 10 direkt |
| Direct Play startet in Chrome und Firefox in < 2 s | Chromium 43 ms, Firefox 73 ms (localhost, 10-s-Testclip); Safari **ungeprüft** (keine Hardware, Entscheid 2) | Playwright `web/e2e/player.spec.ts` liest `data-start-ms` |
| W-1: H.264/AAC-MP4 → 0 ffmpeg-Prozesse, HTTP 206 | PASS | Vertragstest prüft 206 mit `Content-Range`; im Compose-Container vor und nach `curl -r 0-1048575 …/stream` (206 in 1.7 ms) zeigt `/proc` nur den Prozess `slouchcat`, kein ffmpeg; `api` und `playback` importieren `transcode` nicht |
| Startseite LCP < 2.5 s (Lighthouse Mobile) | PASS: Median 1.80 s (1.802 / 1.802 / 1.802 s); Start 13.0 s → 3.38 s → 2.57 s → 2.55 s → 1.80 s; FCP 0.75 s, CLS 0 | `docs/perf/M1a.md` Abschnitt 4 (vier Runden: gzip, parallele Aufrufe, w780-Backdrop, Link-Preload, Hero-Bild in der Shell, JS 139 kB, Start-JS erst nach dem gezeichneten Hero-Bild) |
| Spike läuft | Testseite auf Desktop-Chrome und -Firefox durchgeprüft (Download beider Varianten und Schreibwege, Wiederaufnahme, Abbruch, Spulen < 100 ms per Blob-URL); Android-Lauf durch Marco steht aus; iOS ungeprüft | `docs/perf/M1-ios-offline.md` |
| Kinderprofil-Vertragstest 10.2 | PASS für alle 8 scoped-Operationen mit P0, P6, P12, P16, P18 und PX (ohne Bibliotheksrecht), positiv und negativ, ID-Endpunkte 404, fehlender und gelöschter Titel unsichtbar | `go test ./internal/api/ -run TestContractChildProfiles`; neue scoped-Operation ohne Registry-Eintrag lässt den Test fehlschlagen |
| K-1 Login E-Mail/Passwort, falsches Passwort → 401; Profil ohne E-Mail/Passwort | PASS | `go test ./internal/api/ -run 'TestSetupFlowEndToEnd|TestLoginFailures|TestSetupConflictsAndValidation'`; Schema `Profile` hat nur `name`, optional `image` |
| B-1 Bibliothek Typ Film und Serie anlegen; `/media` read-only | PASS | Assistent und `POST /admin/libraries` (beide Typen, `admin-libraries.spec.ts`); Schreibversuch im Container: `docker exec slouchcat touch /media/Generated/x` → `Read-only file system` (ebenso `/testfilme`) |
| B-2 Namenskorpus ≥ 150 Muster, ≥ 98 % | 184 Pfade, 100 %; 30 NFO-Fälle | `go test ./internal/library/ -run TestParseMoviePathCorpus -v` druckt die Quote |
| B-3 Titel/Beschreibung in Profilsprache, Fallback en; Poster für die Referenzfilme | PASS: 32 von 32 Titeln mit de/en-Texten und Postern | Compose-Lauf; `go test ./internal/visibility/` (Sprach-Fallback) |
| B-4 ext4: neu/umbenannt/gelöscht sichtbar < 60 s; Netzfreigaben nach AN-12 mit Messwert | inotify meldet in 2 s (inkl. Entprellung); **NFS in Referenzgrösse** (60'800 Dateien auf dem NAS): neuer Titel nach 48.4 s; **SMB in Referenzgrösse** (Proxmox-Testcontainer, Samba): nach parallelem Poller (16 Worker, 3 s je Durchlauf) und Pfad-Scan `scan.path` neuer Titel nach 33–37 s, sofern der CIFS-Client `dir_cache_timeout=0` setzt (Directory Leases, siehe `deploy/README.md`) | `slouchcat watchbench`, `docs/perf/M1a.md` Abschnitte 1, 1a, 1b |
| W-5 Fortsetzung ±10 s über zwei Kontexte | Server: `progress` je Profil und Item, `resumePositionMs` im `PlaybackInfo`; Playwright-Test mit zwei Browser-Kontexten (`web/e2e/resume.spec.ts`) | `task e2e`, `go test ./internal/playback/`, Vitest `PlayerPage.test.tsx` |
| E-1 Reihenfolge Karussell, Weiterschauen, Neu hinzugefügt | PASS | Vertragstest prüft Reihenfolge und entfallende leere Reihen |
| C-1 installierbar | TEILWEISE: Manifest mit PNG-Icons (192, 512, maskable) und Service Worker werden ausgeliefert; Lighthouse 12 hat keine Installierbarkeits-Prüfung mehr, die Installation wird mit dem Android-Lauf des Spikes manuell geprüft | `web/vite.config.ts`, `curl /manifest.webmanifest`, `/sw.js` |
| C-2 Lint 0 Verstösse; Admin und Zuschauer aus `web/src/ui` | PASS | `task lint` |
| C-4 Playwright-Tastatursuite je Seite | 54 Tests (6 Seiten plus W-5-Fortsetzung, Chromium und Firefox) grün; WebKit auf dem Rechner nicht lauffähig (fehlende Systembibliothek `libavif16`) | `task e2e` |
| A-1 frischer Stack: Konto, Bibliothek, TMDB-Schlüssel geprüft (ungültig → Meldung) | PASS; GPU-Erkennung folgt in M8 | Handler-Tests (`tmdb_key_invalid`, `tmdb_unreachable`, 409, 422 mit Feldcodes) |
| `task ci` grün (6.2 Pkt. 2) | exit 0 | gen, gen:check, lint (0 issues), Go-Tests mit `-race`, Vitest (48: web 42, api-client 4, design-tokens 2), Build, Playwright (54) |
| Eingefrorener DB-Stand (6.2 Pkt. 4) | `testdata/db/M1a.sql`, Migrationstest grün | `go test ./internal/store/ -run TestFrozen` |
| Messwerte (6.2 Pkt. 5) | `docs/perf/M1a.md`, `docs/perf/M1-ios-offline.md` | |
| Lastmessung Dateiüberwachung ≥ 45'000 Dateien, 8'000 Ordner (lokale Platte) | 60'800 Dateien in 8'213 Ordnern: Stat-Durchlauf 128–193 ms, inotify 8'213 Watches in 0.4 s, Voll-Scan 2'500 Filme in 1.09 s; zusätzlich über NFS: 3.0–10.9 s je Durchlauf, Änderung nach 48 s sichtbar | `docs/perf/M1a.md` Abschnitte 1 und 1a |
| Code-Review (separate Passage, Opus) | 0 Sichtbarkeitslecks, 2 wichtige und 10 kleinere Befunde, alle behoben (siehe unten) | Commit `fix(server): harden login, scanner and progress after review` |
| Verifier-Agent (6.2 Pkt. 6) | «DoD bestätigt mit Ausnahmen» (damals LCP, Safari/iOS, Android-Spike, NFS-Lastmessung, Abspieltest); danach LCP mit Runde 4 erfüllt und NFS gemessen, Korrekturen am Bericht übernommen, W-5-Test ergänzt | `task ci` durch den Verifier erneut: exit 0 |

Nicht in M1a (Plan): Stream-Token (M1b), Bildpipeline mit Skalierung (M1b), HLS (M1b), Serien (M3),
Profile/PIN (M2), GPU-Erkennung im Assistenten (M8).

## Was läuft

```bash
task ci                      # alles bauen und prüfen (inkl. Playwright; Storybook braucht Docker)
server/bin/slouchcat scanbench --root DIR --workers 4 --json   # Lasttest des Scanners (M3)
testdata/hdr-quality.sh software|nvenc|qsv                     # P-6: HDR-Testbild durch die Server-Kette, SSIM und ΔE (M4)
CONTAINER=slouchcat-nvbench CONTAINER_MEDIA_DIR=/media/testdata VARIANT=cuda testdata/hdr-quality.sh nvenc   # P-6 im Container (tonemap_cuda)
server/bin/slouchcat hlsbench --file F --mode transcode --max-height 720 --hdr-tonemap auto|gpu|cpu --json   # W-3-Startzeit (M4)
SLOUCHCAT_REAL_SEASON=DIR go test ./internal/segments -run TestRealSeason -v   # Intro-Erkennung an einer echten Staffel (M4)
./testdata/generate-reference-movies.sh                        # 25 Referenzfilme als Platzhalter (B-3, B-8)
task server:dev              # Server auf :8096 mit .dev/config und .dev/cache
task web:dev                 # Vite auf :5173, Proxy /api → :8096
task e2e                     # Playwright gegen server/bin/slouchcat (nach task build und testdata:media)
task deploy:build            # Image slouchcat:dev
server/bin/slouchcat watchbench --root DIR --inotify   # Lastmessung der Dateiüberwachung
server/bin/slouchcat dump --config-dir DIR             # SQL-Stand für testdata/db
./testdata/generate-spike-media.sh                     # 2 × 1.5 GB für den Spike
```

Compose-Stack für den DoD-Lauf: `deploy/` mit `.env` (TMDB-Schlüssel optional, nie committen) und der
lokalen Override-Datei `.dev/compose.m1a.yaml` (Testfilme unter `/testfilme`, Spike unter `/spike`).

### Befunde der Review-Passage und ihre Behebung

- **Login konnte den Speicher erschöpfen** (argon2id 64 MiB je Versuch ohne Limit): jetzt höchstens 4
  gleichzeitige Hash-Läufe, 10 Versuche pro Minute je Client (429 `too_many_attempts`, `Retry-After`),
  überlange Eingaben werden vor dem Hashen abgewiesen, Request-Bodys sind auf 64 KiB begrenzt.
- **Ein Symlink aus der Wurzel heraus liess jeden Scan scheitern**: wird jetzt mit Warnung übersprungen.
- Sweep löscht erst, wenn alle Dateien eines Titels 24 h fehlen; Soft-Delete-Titel werden innert 30 Tagen
  per TMDB/IMDb-ID wieder verknüpft (Plan 3.2); Titel ohne Jahr und ID werden nur im selben Ordner
  zusammengeführt; verspätete Fortschrittsereignisse überschreiben die Position nicht mehr; das
  Sitzungs-Cookie gleitet mit dem Server-Ablauf; die 10.2-Fixture hat P12, P16, ein Profil ohne
  Bibliotheksrecht sowie einen fehlenden und einen gelöschten Titel.
- Offen gelassen (dokumentiert): ffprobe folgt Symlinks, die nach dem Scan ersetzt werden (nur Metadaten);
  Bild-Cache im Browser hält Bilder nach Logout/Profilwechsel (relevant ab M2); `X-Forwarded-For` wird
  ohne Proxy dem Client geglaubt (Semaphore begrenzt den Speicher trotzdem).

## Abweichungen und Entscheide während M1a

- **iOS/Safari ungeprüft** (Entscheid 2): Spike und Safari-Zeilen sind als «ungeprüft, keine Hardware»
  dokumentiert; WebKit in Playwright braucht `sudo pnpm exec playwright install-deps` (nicht ausgeführt).
- **Spike-Befund (Firefox):** fragmentiertes MP4 über Service-Worker-Range meldet eine instabile Dauer;
  per Blob-URL spielt es sauber, `faststart` über beide Wege. Geht in den M1b-Entscheid zu AN-20 ein.
- **Android braucht einen sicheren Kontext** für OPFS, Service Worker und `persist()`: über `http://IP:8096`
  nur mit Chrome-Flag `unsafely-treat-insecure-origin-as-secure` oder `adb reverse`; beschrieben im
  Spike-Protokoll. HTTPS kommt mit Caddy in M2.
- **Trigger ohne CTE:** SQLite erlaubt kein `WITH` in Triggern und ruft Trigger nicht rekursiv; die
  Vererbung ist auf drei Ebenen ausgeschrieben (Serie → Staffel → Folge → Extra), getestet.
- **Binär-Endpunkte** (`getItemImage`, `getItemStream`, `getSpikeFile`) sind in `oapi-codegen.yaml`
  ausgeschlossen und als `http.Handler` montiert; ihre `x-visibility` steht in `api.go` und wird gegen den
  Vertrag getestet.
- **`x-visibility` zur Laufzeit:** die Middleware liest den Marker je Route aus dem eingebetteten Vertrag
  (`gen.GetSpec`); Routen ohne Marker schliessen (401).
- **Karussell-Platzhalter:** ohne `top_picks` zeigt «Cat's Empfehlungen» die neuesten Titel mit Backdrop
  (max. 6); Kuratierung in M7.
- **`genres`** ist ein JSON-Objekt `{"de": [...], "en": [...]}`.
- **Ratenbegrenzer** ist ein eigener Token-Bucket (gleiches API wie `x/time/rate`).
- **Keyframe-Index** liest die ganze Datei (nur Demux) und läuft mit niedrigster Priorität nach den
  Metadaten; bei leeren Platzhalterdateien schlägt die Probe erwartungsgemäss fehl.
- **Commit `604f6f7`** enthält versehentlich das Entfernen der alten Startseite (Web baut in diesem
  Zwischenstand nicht); der Web-Commit stellt den Zustand her. Historie nicht umgeschrieben.
- **`SLOUCHCAT_WORKERS`** (Standard 2–4 nach CPU), `SLOUCHCAT_FFMPEG`/`FFPROBE`, `SLOUCHCAT_SPIKE_DIR`
  (temporär bis M1b).

**Abspieltest durch Marco** im Browser gegen den Compose-Stack (`http://192.168.1.143:8096`): bestanden,
19. Oktober 2026 («Scheint alles zu funktionieren»).

**Noch ausstehend:** Android-Lauf des Spikes (Protokoll in `docs/perf/M1-ios-offline.md`).

## Offene Punkte für M1b (Stand M1a, erledigt bzw. verschoben)

1. Lastmessung in Referenzgrösse **über NFS/SMB** (Platzhalterbaum auf der Freigabe oder Proxmox-CT,
   Entscheid 2/3); lokal erfüllt.
2. Android-Lauf des Spikes durch Marco (Download mit Sperre, Spulen, Bestand nach 1/3/8 Tagen); Auswertung
   und Go/No-Go in M1b.
3. Stream-Token (5.4), Bildpipeline (WebP, Grössen, Akzentfarbe), HLS/Remux, Design-Feinschliff, arm64.
4. `inotify_poll`-Abweichungen und Scan-Fehler erscheinen erst mit dem Dashboard (M8) in der Oberfläche;
   bis dahin Log und `/admin/libraries`.
5. Proxmox-Testcontainer als schwaches NAS (Entscheid 2, vor M1b): CT 190 `slouchcat-nas` läuft seit
   2026-10-19 auf `pve2` (Debian 13 amd64, 2 Kerne, 4 GB, Docker 29 mit Compose, Samba-Freigabe `media`,
   Platzhalterbaum mit 60'800 Dateien unter `/srv/media/placeholder-tree`), siehe `docs/dev/TESTSERVER.md`.
   Offen: `smbpasswd -a media` im Container (Marco), SMB-Lastmessung mit `watchbench` über CIFS
   (`docs/perf/M1a.md` 1b).
6. GitHub Actions: Workflow `.github/workflows/ci.yml` läuft seit dem Push dieses Branches; Ergebnis auf
   GitHub prüfen (der Lauf braucht ffmpeg, Playwright-Browser und `task testdata:media`, alles im Workflow).
