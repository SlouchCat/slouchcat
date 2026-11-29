# ADR 0047: Live-TV: Empfang, Verteilung, Sitzungen, Auslieferung und Umwandlung

- Status: **angenommen (29. November 2026, Stufe 1a)**, Planschritt 1.6 von Konzept 28, auf Grund der
  Baufreigabe der Stufen 0 bis 6 (dritter Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`).
  Der Zuschnitt folgt `18-umsetzungsplan.md` (Stufe 1a, Zeile «Doku»): dieses ADR nennt Empfang, Verteilung,
  Sitzungen, Auslieferung und Umwandlung (T-1 bis T-3, T-6 bis T-9, T-11 bis T-15, T-17, T-19 bis T-24,
  T-26), ADR 0048 die Geheimnisse, den Netzschutz und die Eindämmung (T-5, T-27, T-28).
- Quelle: Konzept `docs/planning/28-live-tv/` (`04-architektur.md` Abschnitte 2.2, 5, 7, 8.5, 10.3 und 14;
  `05-streaming-und-fast-zapping.md` Abschnitte 3, 4.4 und 5; `08-api.md` Abschnitte 3.4, 4 und 8;
  `12-sicherheit.md` Abschnitte 9 und 10.3; `17-test-und-abnahme.md` 8.1); Marcos Antworten vom
  28. November 2026 in `20-offene-entscheidungen.md`, vor allem E-28-01 (c), E-28-02 (b), E-28-10 (b),
  E-28-12 (b), E-28-14 (a), E-28-30 (a), E-28-35 (a), E-28-59 und E-28-69 (a)
- Grundlage: ADR 0046 (Live-TV als eigener Bereich), ADR 0048, ADR 0003 (HLS-Segmentierer), ADR 0025
  (Radio: Weiterleitung, Token, Schauzeit), ADR 0041 (Ton- und Spurfähigkeiten des Geräts)
- Harte Regeln: 2 (kein Live-Paket fasst `items`, `media_files`, `tracks` an), 3, 6 (Stream-Endpunkte als
  `http.Handler`), 10, 12 (Entscheid im Server)

## Kontext

Live-TV soll einen Sender einmal empfangen, gleich viele Zuschauer bedienen, schnell umschalten, jedem
Zuschauer liefern, was sein Gerät spielt, und dabei dieselben Grenzen beachten wie die Dateiwiedergabe. Der
Bestand hatte dafür drei Bausteine, die nicht passen: das Jobsystem (Minutentakt, Leases, Abbruch bei Pause),
die Wiedergabesitzung der Dateien (`playback_sessions` mit Pflichtfeld `item_id`) und den Umwandlungs-Manager,
dessen Einstieg einen Plan mit Segmenten einer Datei verlangt.

## Entscheid

### 1. Empfang und Verteilung (T-1 bis T-3, T-6 bis T-8, T-17, T-19)

1. **Ein Dienst im Prozess** (`internal/live`, `live.Service`) mit eigener Laufschleife wie das Radio. Das
   Jobsystem macht nur Stapelarbeit (Import, Logos).
2. **Die Identität eines Eingangsstroms ist der Sender.** Je Sender läuft höchstens ein Strom, gleich wie viele
   zuschauen; welche Quelle ihn speist, ist sein Zustand.
3. **Weg G:** Go liest HTTP-TS, HLS mit TS-Segmenten und Xtream-Live selbst, hinter dem Dialer von `netguard`.
   Die Wege L und W gehören zu keiner der Stufen 1 bis 3.
4. **Verteilformat ist unveränderter MPEG-TS** in einem Ring im Arbeitsspeicher (`live/hub`): 15 Sekunden, bei
   langen Segmenten das Vierfache der Segmentdauer, nie über 30 Sekunden und 96 MiB; keine Einstellung, kein Ort
   als Datei (E-28-10 (b)). Der Schreiber wartet nie; Leser kopieren und prüfen danach.
5. **Haltegründe** halten einen Strom; in Stufe 1a nur «Zuschauer». Karenz (30 s) gibt es nur, wenn ein Zuschauer
   von sich aus geht; Umschalten, Entzug und jedes Ende durch den Server beenden ohne Karenz.
6. **Ein Zulassungsort, vier Grössen:** Eingangsströme, Byte-Budget (Ringe beim Start, Puffer einer Umwandlung bei
   deren Zulassung), Live-Sitzungen (Vorgabe 20) und Umwandlungseinheiten. Ein gehaltener Strom wird nie
   freigegeben; reicht das Freigeben von Strömen ohne Haltegrund nicht, heisst es «ausgelastet».

### 2. Live-Sitzung (T-9, T-21 bis T-23)

1. **Eigener Sitzungstyp** `live.Sessions` mit Kennung ULID, gebunden an Anmeldung, Profil und Gerät der
   Anmeldung (nie aus der Anfrage). **Umschalten ist ein Einstellen** mit laufender Nummer in derselben
   Sitzung. Legt dasselbe Profil auf demselben Gerät eine neue Sitzung an, endet die alte unter der Startsperre,
   bevor die Stream-Grenze zählt.
2. **Am Leben hält nur der Herzschlag** (alle 10 s). Die Sitzung endet 60 s ohne Herzschlag, 60 s nach einer
   gemeldeten Pause ohne Sitzungspuffer, 15 Minuten ohne Segmentabruf und wenn das Token ihres Einstellens
   abläuft. Segmentabrufe verlängern nichts.
3. **Token `lt`** je Einstellen: HMAC-SHA256 mit `secrets.Keyring.Derive("live-token")` über Sitzung,
   Einstell-Nummer und Ausgabezeit, 12 Stunden gültig, ab 11 Stunden vom Herzschlag erneuert, solange der Sender
   für das Profil sichtbar ist (T-29). Ein ungültiges, fremdes, altes oder abgelaufenes Token ergibt dieselbe
   404-Antwort wie «kein Recht». Jede Listenanfrage und jeder Herzschlag prüft, höchstens 30 s alt, Anmeldung
   und Recht aus der Datenbank.
4. **Flüchtiges im Speicher, Dauerhaftes in SQLite:** die Sitzungszeile (Anlage, Einstellen, Berührung höchstens
   einmal je Minute, Ende mit Grund), die gezeigten Sender ab dem ersten ausgelieferten Segment, die Schauzeit
   je Viertelstunde. Beim Serverstart enden offene Zeilen mit `restart`; beendete Zeilen bleiben 14 Tage.
5. **Statusänderungen über Abfragen:** Antwort auf «einstellen» und Herzschlag; kein SSE, kein WebSocket.
6. **Drosselung:** Einstellen 1 je Sekunde, Stoss 5, je Sitzung und je Profil; Ausgabe wechseln 2 in
   10 Sekunden; Herzschlag 1 je 2 Sekunden, Stoss 3. Die Reihenfolge der Prüfungen ist fest: Recht, Objekt,
   dann Drosselung, Deckel und Zustände.

### 3. Auslieferung (T-10 bis T-12)

1. **HLS je Sitzung mit TS-Segmenten;** Segmentierer und Wiedergabeliste baut Go (`live/spool`). Es gibt keine
   Stückdateien: Ein Segment ist ein Bereich im Ring mit den Tabellen davor, gelesen in Blöcken von 256 KiB.
2. **Segmente** beginnen an Keyframes der Quelle mit PAT und PMT, dauern mindestens 2 Sekunden, eine Bildgruppe
   wird nie geteilt. Diskontinuität, Lücke und neuer Zeitabschnitt beenden das laufende Segment; das nächste
   trägt `EXT-X-DISCONTINUITY`. Die Zieldauer einer Ausgabe-Generation ändert sich nie; ein längeres Segment
   beginnt eine neue Generation.
3. **Fenster ohne Sitzungspuffer:** die drei neuesten vollständigen Segmente; ältere antworten 404. Die
   Rückspulgrenze ist der Zeitpunkt des Einschaltens (E-28-35 (a)): Segmente des Anlaufs gibt es höchstens eine
   Ringlänge plus 5 Sekunden lang.
4. **Direktweg ohne FFmpeg** (T-12): Die Tonspurwahl lässt die anderen PIDs weg und schreibt die PMT neu; ohne
   Wahl bleiben die Pakete des Rings Byte für Byte.
5. **Antwort auf «einstellen»** wartet bis 3 Sekunden auf das erste Segment, sonst «startet»; ein neueres
   Einstellen derselben Sitzung beendet die wartende Antwort mit `409 live_superseded`. Fristen: erstes Byte
   15 s, «läuft» nach der gespeicherten Bildgruppe, erstes Segment nach der Segmentdauer plus 5 s (mit
   Umwandlung 20 s), zusammen höchstens 90 s; danach `start_failed`, Haltegrund und Reservierung sind
   zurückgegeben, die Sitzung bleibt.

### 4. Umwandlung je Sitzung (T-13 bis T-15)

1. **Entscheid je Sitzung** (`live.Decide`) zwischen Original, Ton- und Bild-Umwandlung aus den Fähigkeiten, die
   der Client **für TS-Segmente** meldet, den Grenzen des Profils und den Parametern des Stroms.
2. **Genau ein FFmpeg je umwandelnder Sitzung,** TS hinein, TS heraus, nur über Pipes und nur in der Eindämmung
   (ADR 0048). Seine Ausgabe geht in einen eigenen kleinen Ring (8 MiB) und durch denselben Segmentierer. Die
   Reservierung der Einheiten gehört der Sitzung und wird beim Umschalten nur umgebucht.
3. **Neustarts** (Überlauf der Quelluhr, Erneuerung vor 24 Stunden, neuer Zeitabschnitt) beginnen am nächsten
   Keyframe mit derselben Eingabe und einer Diskontinuität in der Liste; höchstens zwei in 10 Sekunden.
4. **Zeilensprung-Entfernung** ist ein abschaltbarer Baustein nur für Live-TV; ein Browser kann saubere
   Darstellung nie melden.

### 5. Kopplung an die Dateiwiedergabe (T-26)

1. **Dieselben Grenzen:** Jede Live-Sitzung zählt als ein Strom zur Grenze von Profil und Konto, gemeinsam mit
   den Dateien, unter derselben Startsperre (`playback.AdmitLive`); Bandbreite und Höhe begrenzen den Entscheid.
   Es gibt keine Grenze nur für Live-TV.
2. **Rückrufe in beide Richtungen** (`playback.LiveTV`), weil `playback` `liveq` nicht lesen darf: `playback`
   fragt die offenen Live-Sitzungen und die Schauzeit von Live-TV, `live` reserviert über `playback`.
3. **Die Schauzeit zählt, was der Server ausliefert:** jedes verschiedene ausgelieferte Segment mit seiner Dauer,
   je Profil und Viertelstunde, nie ein Sender. Die Angabe «Pause» des Clients schaltet die Zählung nie ab. Am
   Tageslimit endet die Wiedergabe mit dem bestehenden Hinweis. Bericht und Verwaltungsstatistik zählen Live-TV
   mit, ohne Sender.

## Auslegung der Bau-Session (Stufe 1a)

- **Segment am Stück:** Die Schnittstelle `api.LiveService.Segment` aus Vertrag 1.46.0 gibt ein Segment als
  `[]byte` zurück. Der Server liest den Ring in Blöcken von 256 KiB, hält aber das ganze Segment bis zum Senden
  im Speicher (bei 20 Sitzungen und 2 MB je Segment rund 80 MB im Spitzenfall statt 10 MB). Ein Lesen und Senden
  Block für Block braucht eine andere Signatur und ist ein Nachtrag des Vertragspakets.
- **Pause und Segmentabruf:** `17` verlangt zugleich «60 s nach gemeldeter Pause ohne Sitzungspuffer» (AK-L-351
  (c)) und «ein Client, der dauernd Pause meldet und 30 Minuten Segmente holt, behält seine Sitzung und seine
  Schauzeit steigt» (AK-L-344). Gebaut: Die 60 Sekunden laufen ab der Pause **und** dem letzten Segmentabruf; wer
  Segmente holt, schaut. Die 15 Minuten ohne Segmentabruf (AK-L-351 (a)) gelten für eine Sitzung, die «spielt»
  meldet; mit «Pause» endet sie schon nach 60 Sekunden.
- **Frist 1 an der Sitzung:** Ein Einstellen, dessen Strom binnen 15 Sekunden kein erstes Byte hat, endet mit
  `live_source_unreachable`, auch wenn die Stromverwaltung auf ihrer Leiter weiter versucht (AK-L-317 (c)).
- **Eindämmung fehlt:** Ein Weg, der FFmpeg braucht, endet auf einem Host ohne Eindämmung mit `start_failed` und
  `startError.code = transcode_busy`; `decision.reason` ist `containment_unavailable` («auf diesem Server nicht
  abspielbar»). Der Vertrag kennt keinen eigenen Startfehler dafür.
- **Token bei Neustart:** Ein Neustart von FFmpeg bleibt im selben Einstellen und behält das Token; die Liste
  zeigt eine Diskontinuität. Ein neues Token gibt es nur über den Herzschlag ab 11 Stunden.
- **Streamparameter:** Der Entscheid liest die Parameter aus den Tabellen und dem Index des laufenden Rings; eine
  Probe mit `ffprobe` beim Einstellen läuft in Stufe 1a nicht (Bildrate und Kanalzahl bleiben dann unbekannt).

## Folgen

- Ein Sender, viele Zuschauer: eine Verbindung zum Anbieter; Umschalten und Gehen eines Zuschauers berühren die
  anderen nicht.
- Ohne Recht «Timeshift» (Stufe 4) gibt es kein Zurückspulen; der Server setzt das durch, nicht die Oberfläche.
- Sender mit Bildgruppen über 10 Sekunden spielen ohne Sitzungspuffer nur über eine Umwandlung.
- Ein Tab im Hintergrund, der keinen Herzschlag mehr schickt, verliert die Sitzung nach 60 Sekunden.
- `main` verdrahtet: `live.NewSessions`, `live.New` mit den Sitzungen als `Owners`, `Sessions.Bind`,
  `playback.SetLiveTV`, `admin.WithLiveWatch` und `Sessions.Run`.

## Verworfen

- **Sender als `items`** oder Wiederverwendung von `playback.Session`: verletzt Regel 2 und das Datenmodell der
  Dateien (T-9).
- **Ein gemeinsamer HLS-Segmentierer je Sender** oder fMP4 intern: verliert Spuren und macht jede Sitzung von
  einer Ausgabe abhängig (T-6, T-11).
- **Cookie an den Segmenten, Verlängerung durch Segmentabruf:** ein erbeutetes Token hielte die Sitzung ohne Ende
  (T-21, RS-08).
- **Eigene Zählung der Grenzen für Live-TV:** zwei Limit-Systeme; ein Zuschauer käme so über seine Grenze (T-26).
- **Schauzeit nach Angabe des Clients:** ein Client umginge das Tageslimit mit «Pause» (RT-04).
