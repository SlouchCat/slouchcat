# ADR 0052: Persönliches Timeshift: Sitzungspuffer vor der Umwandlung, Speicherort «Timeshift» mit Marker

- Status: **angenommen (30. November 2026, Stufe 4)**, auf Grund der Baufreigabe der Stufen 0 bis 6 (dritter
  Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`). Der Zuschnitt folgt
  `docs/planning/28-live-tv/18-umsetzungsplan.md` (Stufe 4, Zeile «Doku»).
- Quelle: Konzept `docs/planning/28-live-tv/` (`10-timeshift.md` ganz; `04-architektur.md` T-7, T-8, T-10, T-21,
  T-25, 7.5, 8.3, 9, 10.3, 10.10, 14.5, 14.6; `05-streaming.md` 4.4, 4.5; `07-datenmodell.md` 3.1, 3.11, 4.2;
  `08-api.md` 2.10 bis 2.12, 3.4, 3.9; `12-sicherheit.md` SM-31 bis SM-38; `17-test-und-abnahme.md` 8.1); Marcos
  Antworten vom 28. November 2026 in `20-offene-entscheidungen.md`: E-28-09 (a), E-28-10 (b), E-28-12 (b),
  E-28-35 (a), E-28-36 (a), E-28-37 (a), E-28-38 (B); Marcos Entscheid vom 30. November 2026 «Puffer beenden»
  (sechster Nachtrag zu Frage 37)
- Grundlage: ADR 0046 (Live-TV als eigener Bereich), ADR 0047 (Empfang, Verteilung, Sitzungen, Auslieferung),
  ADR 0048 (Eindämmung), ADR 0057 (Testbetrieb)
- Harte Regeln: 2 (`live_storage` und die Timeshift-Felder nur über `liveq` in `internal/live`), 3 (keine neue
  FFmpeg-Stelle: der Eingang aus dem Puffer geht über die bestehende Pipe der Hülle), 4 (jeder Dateizugriff relativ
  zur geöffneten Wurzel über `paths`), 10 (Logzeilen nur mit Puffer-Kennung, Bytes und Grund), 11 (nur persönliches
  Timeshift), 13 (Marker, Schreibprobe und Stücke bleiben in der Installation; die Meldung «Speicher» nur über
  `notify`)

## Kontext

Bis Stufe 3 hielt der Server je Sender nur einen Ring von rund 15 Sekunden im Speicher. Anhalten, Zurückspulen und
«Zurück zu Live» brauchen mehr: einen Puffer auf einem Datenträger. Marco hat entschieden, dass jeder Zuschauer
seinen eigenen Puffer bekommt (E-28-36 (a)), dass die Rückspulgrenze der Tastendruck des Einschaltens ist und nicht
der Ring davor (E-28-35 (a)), dass der Startpuffer keinen eigenen Speicherort bekommt (E-28-10 (b)) und dass Timeshift
ein eigenes Recht ist, mit derselben Werkseinstellung wie «Live-TV» (E-28-09 (a)). Gemeinsame Puffer, Archive und
Catch-up bleiben verboten (Regel 11). Am 30. November 2026 hat Marco auf die Frage «Was soll passieren, wenn der Platz
nicht für 5 Minuten je laufendem Timeshift-Puffer reicht?» «Puffer beenden» gewählt.

## Entscheid

1. **Ein Puffer je Einstellen** (Sitzung und `tune`, `10` 1.1 und 2): Ordner `<ort>/<sitzung>-<tune>/` (0700), Stücke
   `<nnnnnn>.ts` (0600) von rund 60 Sekunden, jedes beginnt an einem Keyframe mit PAT und PMT. Stück 0 ist der Anlauf
   aus dem Ring; seine Segmente gibt es nur, bis das erste Segment von Stück 1 vollständig ist, dann 404 und Stück 0
   ist weg (E-28-35 (a)). Das Verzeichnis der Segmente liegt nur im Speicher. Gefüllt wird ein Puffer nur von seinem
   eigenen Leser am Ring, nie aus einem anderen Puffer. Schreiben in Blöcken von 1 MiB ohne `fdatasync`, Rückstau
   höchstens 16 MiB gegen das Byte-Budget der Stromverwaltung; reicht er nicht, entsteht eine Diskontinuität mit neuem
   Stück, der Ring wird nie gebremst. Stückdauer, Tick und Mindestfenster sind Konstanten, kürzer nur im Test (Z-1).
2. **Fenster und Höchstdauer:** ab Werk 60 Minuten (15, 30, 60, 120 oder 240), das älteste Stück fällt weg, die
   Sequenz steigt weiter. Die Liste aus dem Puffer hat keinen Listentyp, `EXT-X-START` an der letzten Stelle,
   `EXT-X-PROGRAM-DATE-TIME` je Segment und Delta-Listen nur auf `_HLS_skip` (Muster Radio). Pause ist Sache des
   Players: Der Schreiber läuft weiter, die Sitzung endet erst nach Höchstdauer plus 15 Minuten ohne Segment.
3. **Der Puffer liegt vor der Umwandlung** (`10` 6): Der Direktweg spielt die Segmente des Puffers als Byte-Bereich
   seines Stücks; Spulen ist dort nur eine neue Startstelle. Mit Umwandlung startet `seekLiveSession` FFmpeg in der
   Hülle neu ab dem Keyframe vor dem Ziel, mit neuer Ausgabe-Generation und Diskontinuität (Rückfall `05` 4.5, W-1),
   höchstens zwei Neustarts in 10 Sekunden (danach 429). Sender mit Segmenten über 10 Sekunden laufen mit Puffer im
   Original.
4. **Speicherort «Timeshift»** (`live_storage`, T-25, `10` 10): beim ersten Start `<cache>/live/timeshift` mit einer
   Markerdatei (ULID), Dateisystemtyp, Gerätenummer und Schreibprobe. Geprüft wird beim Einrichten, vor jedem Stück
   und jede Minute; Zustände `ready`, `low`, `full`, `missing`, `unwritable`. Fehlt der Marker oder ist der Typ ein
   anderer, gilt der Ort als «fehlt», und der Server schreibt nirgends sonst hin: **kein stilles Ausweichen**. Ein
   Wechsel geht nur auf Kandidaten (eingehängte, beschreibbare Ordner, nie eine Medienwurzel, nie `/config`); laufende
   Puffer bleiben am alten Ort, bis sie enden, und ein früherer Ort wird nur zum Aufräumen gemerkt
   (`live_storage_cleanup`). Im Testbetrieb ist nur `<cache>/live/timeshift` erlaubt (W-3, 409 `sandbox`).
5. **Deckel und Reserve:** Deckel über alle Puffer eines Orts, ab Werk der kleinere Wert aus 20 % des beim Einrichten
   freien Platzes und 50 GB, gespeichert in `live_storage.cap_bytes` (W-7); Reserve je Datenträger der grössere Wert
   aus 5 GB und 5 %, einstellbar (LA-16), dieselbe Formel wie Stufe 2. Am Deckel verliert der grösste Puffer sein
   ältestes Stück, nie unter 5 Minuten. **Reicht der Platz auch dann nicht für 5 Minuten je Puffer, endet ein Puffer
   (Marco, 30. November 2026: «Puffer beenden»).** Wie das geschieht, ist Auslegung der Bau-Session: einzeln, der
   grösste zuerst, bei Gleichstand der zuletzt begonnene, der nächste erst nach der Löschung oder 60 Sekunden später;
   für eine neue Sitzung endet nie ein laufender Puffer, sie bekommt keinen (`storage_full`, W-10). **Zwischenfall**
   (offene Frage an Marco): Passen 5 Minuten je Puffer, aber nicht das nächste Stück (etwa nach einem gesenkten
   Deckel), entsteht kein neues Stück und nichts endet; die Live-Kante dieser Puffer steht, wer an ihr wartet,
   spielt nach 20 Sekunden aus dem Ring weiter, bis wieder Platz frei ist (Auslegung der Bau-Session). Ein beendeter
   Puffer: Die Sitzung spielt ohne Zeitversatz aus dem Ring weiter, wer zurücklag, springt an die Live-Kante,
   der Herzschlag sagt `timeshift_unavailable`. Ist der Ort 60 Sekunden lang wieder in Ordnung, bekommt jede laufende
   Sitzung mit Recht einen neuen Puffer.
6. **Löschen** beim Umschalten, beim Ende (Stopp, Abmelden, 60 s ohne Herzschlag, Token), beim Entzug nur von
   «Timeshift» (höchstens 10 Sekunden, die Wiedergabe läuft aus dem Ring weiter), beim Serverstart vor der ersten
   Annahme (nur unter dem eigenen Marker, nur das eigene Namensmuster) und für Waisen nach 60 Sekunden (Uhr im
   Live-Dienst, keine Jobart, Z-2). Gelöscht wird Datei für Datei über `paths`, in einer eigenen Goroutine,
   Symlinks bleiben unberührt.
7. **Recht «Timeshift»** auf Konto, Profil und Einladung (`can_live_timeshift`), wirksam nur zusammen mit «Live-TV».
   Ohne Recht gibt es keinen Ordner, die Liste nennt die drei neuesten Segmente, dahinter 404 wie ohne Puffer.
   Auslieferung nur über die Sitzungsroute mit dem Token `lt`; jede fremde, geratene oder beendete Adresse ist
   dasselbe 404 (SM-37, SM-38).
8. **Vertrag 1.51.0 additiv:** `seekLiveSession` und sechs Verwaltungsoperationen des Orts (dazu
   `updateLiveStorageLocation` für die Reserve), `LiveSession.timeshift` freiwillig (W-5), die Zustände `shifted` und
   `paused`, `LiveHeartbeat.windowStart`, die Hinweise `timeshift_shortened` und `timeshift_unavailable`. Die
   Verwaltung sieht nur Summen (Bytes, Zahl der Puffer, Waisen), nie einen Puffer je Profil oder Sender.

## Folgen

- Ein Zuschauer mit Recht schreibt bei 8 Mbit/s rund 3,6 GB je Stunde auf den Ort. Mehrere Zuschauer desselben
  Senders schreiben mehrfach (E-28-36 (a)); die Speicherplanung steht in `docs/INSTALLATION.md`.
- Ein voller oder fehlender Datenträger ist ein Zustand, kein Absturz: Live läuft weiter, nur Zurückspulen fehlt,
  der Administrator bekommt die Meldung «Speicher» (entprellt, ohne Pfad).
- Nach einer Datenbankkopie ohne Cache (test, dev nach dem Auffrischen) startet der Ort als «fehlt» und muss in der
  Verwaltung neu eingerichtet werden.
- `AK-L-128` gilt nur im Rahmen von Marcos Entscheid (Puffer enden, wenn 5 Minuten je Puffer nicht passen);
  `AK-L-025` und `AK-L-152` sind nach einem gesenkten Deckel und gegen fremdes Füllen nur mit Rest erfüllt
  (`docs/dev/CURRENT_STATUS.md`).

## Nachtrag: lange Segmente ohne Sperre (2. Dezember 2026)

Marcos siebter Nachtrag zu Frage 37, Punkt 9: Der Satz, ein Sender mit Segmenten über 10 Sekunden sei ohne Sperre und ohne
Sitzungspuffer nicht abspielbar, gilt nicht mehr. Ohne wirksame Sperre spielt der Server bei Grund `long_segment`
im Direktweg aus dem Ring, solange der Ring das neueste vollständige Segment mit einem Abstand von einer halben
Zieldauer hält (bis 12 Sekunden, `hub.NewestHeld`); darüber lehnt er ohne Sperre weiter ab; mit Sperre bleibt die
Umwandlung. Die Ringlänge bleibt nach `04` T-7 (Auslegung der Bau-Session Z-9a und nach Review M-1/M-2, Widerspruch
X-1 an Marco gemeldet). Belege: `TestSessionLongSegmentsDirectWithoutContainment`, `TestDecisionWithoutContainment`.

## Verworfen

- **Gemeinsamer Puffer je Sender:** spart Schreiblast, widerspricht E-28-36 (a) und Regel 11.
- **Puffer hinter der Umwandlung:** Spulen bliebe nahtlos, aber jede Qualitätsänderung würde den Puffer brechen und
  jede Umwandlung schreiben; der Puffer liegt vor ihr (`10` 6).
- **Unter 5 Minuten kürzen statt beenden:** von Marco am 30. November 2026 nicht gewählt.
- **Ausweichen auf einen anderen Ordner, wenn der Ort fehlt:** würde in einen leeren Einhängepunkt oder die
  Systemplatte schreiben (BD-37).
- **Ein Ort für den Startpuffer:** E-28-10 (b), der Startpuffer liegt nur im Arbeitsspeicher.
