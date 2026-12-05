# 14 Messung, Test und Abnahme

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: LTV-019, LTV-021, Auftrag B 15, `05-senderwechsel.md`
Abschnitt 7, `03-anforderungen.md`.

Alle Zahlen in Abschnitt 1 sind **vorläufig**. Stufe 0 misst; danach gibt Marco die endgültigen Ziele frei.
Vorher gilt keine Zahl als zugesagt.

## 1. Ziele in Zahlen

### 1.1 Was Slouchcat beeinflusst

Gemessen im Heimnetz (Kabel oder WLAN mit gutem Empfang), an TV-App, Handy-App und Browser gleich (LTV-002).

| Ziel | Wert (vorläufig) | Anforderung |
|---|---|---|
| Warmer Sender, Zeit bis Bild (t3 − t0) | Median 0,3 s, 95 % unter 0,5 s | NA-001 |
| Zeit vom Bild bis zum Ton (t4 − t3) | höchstens 0,2 s | NA-002 |
| Senderleiste nach Tastendruck | im nächsten gezeichneten Bild, unter 50 ms | FA-035 |
| Server: Abruf bis erstes gesendetes Byte, warmer Sender | unter 10 ms | NA-004 |
| Wiederverbindung, sobald die Quelle wieder liefert | 3 s | NA-007 |
| Wiedergabe ohne Unterbruch an stabiler Quelle | 4 Stunden | NA-006 |
| Zusätzliche Verbindungen zur Quelle bei mehreren Zuschauern | 0 | FA-011 |
| RAM je empfangenem Sender | höchstens 16 MB | NA-012 |
| CPU je empfangenem Sender | unter 2 % eines Kerns (Schätzung) | NA-013 |

### 1.2 Was die Quelle vorgibt

Diese Anteile kann Slouchcat nicht kürzen, nur durch Warmhalten vermeiden. Das Ziel ist relativ.

| Anteil | Vorgabe der Quelle | Ziel |
|---|---|---|
| Kalter Sender, Multicast | Beitritt plus Warten auf das nächste Vollbild | höchstens 0,3 s langsamer als VLC am selben Sender und Gerät |
| Kalter Sender, Xtream und HTTP | Antwortzeit des Anbieters | wie oben |
| Kalter Sender, HLS-Kette | Liste und ein Segment holen | wie oben |
| Durchgereichtes HLS | Segmentdauer und Abstand zu Live des Anbieters | nicht langsamer als der HLS-Spieler des Geräts direkt an der Quelle |
| Abstand zu Live | bis ein Vollbildabstand plus 0,5 s (`05` Abschnitt 5) | kein Ziel; wird gemessen und gezeigt |
| Bildfehler der Quelle, Paketverlust im Zubringernetz | nicht behebbar | Diagnose zählt sie; kein hängender Spieler |

Keine Zusage gibt es für Mobilnetz und für Verbindungen von unterwegs: Dort bestimmt die Leitung. Gemessen
wird trotzdem (Abschnitt 4).

## 2. Kennzahlen und Messverfahren

Zeitmarken nach `05` Abschnitt 7: t0 Tastendruck, t1 Abruf abgeschickt, t2 erstes Byte, t3 erstes Bild
gezeigt, t4 erster Ton hörbar; dazu `warm` aus dem Kopf der Antwort.

| Kennzahl (Auftrag B 15) | Messung | Wo |
|---|---|---|
| Zeit bis zum ersten sichtbaren Bild | t3 − t0 beim ersten Start nach Öffnen von Live-TV | Gerät meldet, Diagnose zeigt |
| Zeit bis zum ersten hörbaren Ton | t4 − t0 | Gerät |
| Zeit für einen Senderwechsel | t3 − t0, Median und 95 % über mindestens 30 Wechsel je Fall | Gerät |
| Zapping-Zeit bei aktiven Streams | wie oben, nur Abrufe mit `warm=ja` | Gerät und Server |
| Zapping-Zeit bei nicht aktiven Streams | wie oben, nur `warm=nein`; daneben VLC am selben Sender | Gerät, VLC |
| Zeit bis zur Wiederverbindung | Quelle 5 s unterbrechen; Zeit vom Wiedereinsetzen bis zum laufenden Bild | künstliche Quelle, Gerät |
| Anzahl Wiedergabeunterbrechungen | Zähler «Puffer leer» und «Wächter» je Stunde | Gerät meldet |
| Dauer der Unterbrechungen | Summe und längste je Stunde | Gerät |
| CPU je Stream | Prozesszeit des Servers mit N und mit N+1 empfangenen Sendern, Differenz | Server, 10 Minuten |
| RAM je Stream | Ringgrösse je Sender aus der Diagnose; RSS-Differenz als Gegenprobe | Server |
| Netzwerkverkehr je Stream | Bytes der Quelle und Bytes je Zuschauer; Abgabe darf den Empfang nur um den Schub übersteigen | Server |
| Tatsächliche Upstream-Verbindungen | Platzzähler je Zugang; Gegenprobe am falschen Xtream-Server und in `active_cons` | Server, Anbieter |
| Fehlerquote | fehlgeschlagene Abrufe je 100 Wechsel; Paketfehler je Stunde je Sender | Server |

Was das Gerät nicht selbst messen kann, misst die Kamera: t0 bis sichtbares Bild als Gegenprobe der
gemeldeten Marken (Abschnitt 3.3).

## 3. Stufe 0: Messung vor dem Bau

Stufe 0 beginnt nach der Freigabe des Konzepts und liefert keinen Produktcode (LTV-019).

### 3.1 Erhebung der Quellen

Nur lesen, mit `ffprobe` und einem kleinen Skript, je Sender der Quellen, die Marco nennt.

| Erhoben | Wozu |
|---|---|
| Bildformat, Auflösung, Bildrate, Zeilensprung | Spielbarkeit je Gerät (LTV-017), Kammstreifen |
| Tonformate und Zahl der Tonspuren | FFmpeg-Zusatz und WASM-Decoder: welche Formate nötig sind |
| Vollbildabstand, Kennzeichen `random_access_indicator` gesetzt oder nicht | Ringgrösse, Erkennung, Erwartung für kalte Sender |
| Bitrate | Ringgrösse, Schub, Speicher für die Pause |
| Untertitel (DVB, Teletext) | F-2 |
| HLS: Segmentart, getrennter Ton, Zieldauer | Kette oder Durchreichen (LTV-018) |
| Xtream: `max_connections`, Verhalten bei zweiter Verbindung, Karenz nach dem Schliessen | Platzzähler (`04` Abschnitt 3.5) |
| Multicast: Beitrittszeit im Container, Abriss nach 5 Minuten ja oder nein, Empfangspuffer | LTV-010 |

### 3.2 Wegwerf-Aufbau der Kette

Ein eigener Zweig, der nie gemergt wird (Festlegung des Koordinators). Er enthält nur, was die Messung braucht.

| Teil | Inhalt | Beantwortet |
|---|---|---|
| Ring im Server | Empfang einer Quelle, Ring, Vollbild-Erkennung, Abgabe mit Schub | Zeit bis zum ersten Byte; Startbild 500 ms richtig? |
| Media3 | eigener Leser, kleiner Startpuffer, Decoder behalten, FFmpeg-Tondecoder | t3 und t4 an TV-Box und Handy; Zeilensprung; Wechsel zwischen Bildraten |
| Browser | `fetch`, Umpacken, MSE; WASM-Ton für AC-3 und MP2 | Startzeit von MSE; Gleichlauf über 30 Minuten; nimmt mpegts.js unsere Bytes an |
| Verbindung | HTTP/2 gegen Reserveverbindung | Anteil des Verbindungsaufbaus |

### 3.3 VLC als Referenz

- VLC in der aktuellen Fassung, Vorgaben unverändert, am selben Gerät und im selben Netz wie Slouchcat.
- Multicast und Xtream spielt VLC direkt von der Quelle (so wie Marco es kennt). Zusätzlich spielt VLC den
  Strom des Wegwerf-Servers: Das trennt den Gewinn des Rings vom Gewinn des Spielers.
- Messung mit Kamera, 240 Bilder je Sekunde, die Fernbedienung oder den Finger und den Bildschirm im Bild.
  Gezählt werden die Bilder vom Tastendruck bis zum ersten neuen Bild; Auflösung rund 4 ms.
- Je Sender und Gerät 10 Wechsel; angegeben werden Median, kleinster und grösster Wert.
- Im Browser gibt es kein VLC. Referenz ist VLC auf demselben Rechner.

### 3.4 Geräte

Festlegung des Koordinators, in Stufe 0 mit Marco zu bestätigen: eine TV-Box oder ein Fernseher mit Android
TV aus der Abnahme von Konzept 26, ein Android-Handy (Pixel), ein Rechner mit Chrome und Firefox, ein
Rechner oder iPhone mit Safari. Jedes Gerät steht mit Modell und Fassung im Bericht.

### 3.5 Ergebnis

`docs/perf/live-tv-stufe-0.md` mit: Tabelle der Quellen, Referenzwerte von VLC, Werte des Wegwerf-Aufbaus je
Gerät, jede geprüfte Annahme mit «hält» oder «hält nicht», Vorschlag der endgültigen Ziele. Hält eine
Grundannahme nicht (Beispiel: Gleichlauf mit WASM-Ton), nennt der Bericht den betroffenen Entscheid und geht
als Frage an Marco. Gebaut wird erst nach seiner Freigabe der Ziele.

## 4. Testmatrix

Jede Stufe misst die Fälle ihrer Zeile an echten Geräten. Die volle Matrix läuft zur Abnahme von Stufe 1 und
wieder zur Abnahme von Stufe 4.

| Achse | Werte |
|---|---|
| Quelle | Multicast UDP, Multicast RTP, Xtream MPEG-TS, HTTP-TS einzeln, HLS-Kette, HLS durchgereicht (ab Stufe 4) |
| Format | H.264 ohne Zeilensprung, H.264 mit Zeilensprung, HEVC, MPEG-2; Ton AAC, AC-3, E-AC-3, MP2 |
| Gerät | TV-App, Handy-App, Chrome, Firefox, Safari |
| Netz | Kabel, WLAN, Mobilnetz über die öffentliche Adresse, Leitung mit 1 % Paketverlust (künstlich) |
| Zustand | warm, kalt, Durchschalten mit 5 Wechseln je Sekunde, Sprung per Nummer |
| Last | 1 Zuschauer; 3 Zuschauer desselben Senders; 6 Zuschauer auf 6 Sendern mit je 4 Warmwünschen; Zugang mit Limit 2 und 3 Wünschen |
| Störung | Quelle 5 s weg, Quelle dauerhaft weg mit Ersatzquelle, Server neu gestartet, WLAN am Gerät 10 s weg |

Nicht jede Kombination wird gemessen. Pflicht sind: jede Quelle an jedem Gerät im Kabelnetz warm und kalt;
jedes Format an jedem Gerät einmal; jeder Lastfall an einem Gerät; jede Störung an jedem Gerät.

## 5. Testkonzept

Geprüft wird nach den Teststufen der `CLAUDE.md`. Kein Test braucht eine echte Quelle oder das Internet.

| Ebene | Mittel | Prüft |
|---|---|---|
| Go, Pakete `live/ts`, `live/hub` | künstlicher TS-Erzeuger: PAT, PMT, Bildstrom mit Vollbildern in wählbarem Abstand, mit und ohne Kennzeichen, wählbare Fehler | Ausrichtung auf 188 Byte, Vollbild-Erkennung, Startbild, Schub, Lesezeiger, vier Zustände, Wiederverbinden |
| Go, `live/hub` Platzzähler | Tabellentests und Tests unter `-race` | nie mehr Verbindungen als das Limit; Reihenfolge aus LTV-008; Karenz |
| Go, `live/xtream` | falscher Xtream-Server (`httptest`), zählt Verbindungen, wählbares Limit | Lesen des Zugangs, Limit, Verhalten bei Ablehnung |
| Go, `live/ingest` Multicast | Beitritt über Loopback, UDP und RTP, Lücken in der Folgenummer | Empfang, RTP-Kopf, Zählung der Verluste |
| Go, `live/ingest` HLS | falscher HLS-Server mit Liste, Segmenten, AES-128, Unterbruch | Kette, Wahl der Qualität, Entscheid Kette oder Durchreichen |
| Go, `live/m3u`, `live/epg` | Dateien in `testdata`, auch kaputte, übergrosse und gepackte | Lesen, Grössenschranken, Zuordnung nach `tvg-id` und Name |
| Go, Vertrag und Rechte | Vertragstest, `TestContractCoversEveryOperation`, Fälle für 404 | Regel 7; nicht erlaubt heisst 404 |
| Go, Sicherheit | Netzschutz mit privater Adresse, Weiterleitung, Multicast ohne Freigabe; Schwärzungstest; `TestSandboxCoversEveryOutwardSite` | NA-016, NA-019, NA-022 |
| Web | Playwright-Tastaturtest je Seite; Wiedergabe gegen eine kleine, fest kodierte TS-Schleife (H.264, AAC) aus dem Testserver | Regel 8; Bild erscheint, Wechsel, Pause |
| Web, Bauteile | Storybook-Tests für neue Bauteile in `web/src/ui` | Aussehen, Zustände |
| Handy-App | `XScreenTest` je Seite (Robolectric, Compose, zwei Breiten) | Regel 8 |
| TV-App | `XScreenTest` je Seite mit Steuerkreuz, OK, Zurück, Kanaltasten und Ziffern über `testing/Dpad.kt` | Regel 8, Konzept 26 Abschnitt 9 |
| Apps, Leser | JVM-Tests des eigenen Lesers gegen einen lokalen HTTP-Server mit dem TS-Erzeuger | Ringdatei, Grenze, Löschen, Wächter |
| CI, Messung | Go-Benchmark: Abruf eines warmen Senders bis zum ersten Byte und Dauer des Schubs; Vergleich mit dem festgehaltenen Wert | meldet jede Verschlechterung über 20 % (Festlegung des Koordinators) |
| Echte Geräte | Messung nach Abschnitt 2 und 4, von Hand ausgelöst, Werte nach `docs/perf` | Tor je Stufe |

Die Wiedergabe mit echtem Decoder (Media3, MSE) prüft die CI nur im Browser. Für die Apps ist die Messung an
echten Geräten das Tor; ein Emulator-Lauf zeigt nur, dass ein Bild kommt.

## 6. Technische Akzeptanzkriterien

Eine Stufe ist abgenommen, wenn alle ihre Kriterien erfüllt sind und Marco sie auf dev gesehen hat.

### Stufe 0

| Nr. | Kriterium |
|---|---|
| AK-0-1 | Für jede von Marco genannte Quelle liegt die Tabelle nach Abschnitt 3.1 vor. |
| AK-0-2 | VLC ist an mindestens fünf Sendern je Quellenart und an jedem Gerät nach Abschnitt 3.3 gemessen. |
| AK-0-3 | Der Wegwerf-Aufbau ist an TV-App, Handy-App, Chrome, Firefox und Safari gemessen, warm und kalt. |
| AK-0-4 | Jede Annahme aus Abschnitt 3.2 trägt «hält» oder «hält nicht», mit Messwert. |
| AK-0-5 | `docs/perf/live-tv-stufe-0.md` liegt vor; Marco hat die endgültigen Ziele freigegeben. |
| AK-0-6 | Der Wegwerf-Zweig ist nicht gemergt. |

### Stufe 1 Kern

| Nr. | Kriterium |
|---|---|
| AK-1-1 | Die freigegebenen Ziele für warmen und kalten Sender sind an allen drei Geräten erreicht, gemessen an Marcos Quellen. |
| AK-1-2 | Vier Stunden Wiedergabe ohne Unterbruch an je einem Multicast- und einem Xtream-Sender, an allen drei Geräten. |
| AK-1-3 | Drei Zuschauer desselben Senders: der Anbieter sieht genau eine Verbindung. |
| AK-1-4 | Zugang mit Limit 2: Der dritte Wunsch nach einem weiteren Sender wird mit der Liste der laufenden Sender abgewiesen; die zwei Zuschauer sehen keinen Bildfehler. |
| AK-1-5 | Warmhalten überschreitet das Limit nie: Der falsche Xtream-Server zählt über 1000 Wechsel nie mehr Verbindungen als das Limit. |
| AK-1-6 | Durchschalten mit 5 Wechseln je Sekunde über 30 Sender endet auf dem richtigen Sender; danach läuft kein verwaister Empfänger länger als 60 s. |
| AK-1-7 | Quelle 5 s weg: Das Bild steht, kommt innert 3 s nach dem Wiedereinsetzen zurück, ohne Bedienung. |
| AK-1-8 | Sender mit zwei Quellen: Fällt die erste aus, läuft nach höchstens 5 s die zweite. |
| AK-1-9 | Der Assistent führt mit einer Multicast-Liste und mit einem Xtream-Zugang in vier Schritten zum Testbild; ein Abbruch hinterlässt nichts. |
| AK-1-10 | Ein Profil ohne «Live-TV» bekommt für Liste und Strom 404. |
| AK-1-11 | Der Server startet in Live-TV keinen Prozess und schreibt im Betrieb keine Datei (geprüft mit `strace` oder gleichwertig über 10 Minuten). |
| AK-1-12 | Kein Log der Abnahme enthält eine Adresse oder Zugangsdaten einer Quelle. |
| AK-1-13 | `task ci` ist grün; jede neue Seite hat ihre drei Tests. |
| AK-1-14 | Hauptschalter aus: keine Empfänger, keine Seiten für Zuschauer, alle Operationen für Zuschauer antworten 404. |

### Stufe 2 Programm

| Nr. | Kriterium |
|---|---|
| AK-2-1 | Eine M3U mit Verweis auf Programmdaten zeigt nach dem Import ohne weitere Eingabe «Jetzt» und «Danach». |
| AK-2-2 | Sender mit gleicher `tvg-id` sind automatisch zugeordnet; Zuordnungen nach Name sind als solche markiert. |
| AK-2-3 | Eine Zuordnung von Hand übersteht zwei Aktualisierungen von Quelle und Programmdaten. |
| AK-2-4 | Das Raster zeigt sieben Tage; Sendezeiten stimmen vor und nach einer Zeitumstellung (Test mit festen Daten). |
| AK-2-5 | Ein Sender ohne Programmdaten erreicht dieselben Ziele wie in Stufe 1. |
| AK-2-6 | Die Aktualisierung der Programmdaten läuft, während ein Sender spielt, ohne Bildfehler und ohne längere Umschaltzeit. |
| AK-2-7 | Ein auf eine Gruppe beschränktes Profil sieht in Liste, Raster und Strom nur diese Gruppe; alles andere antwortet 404. |
| AK-2-8 | Favoriten sind je Profil getrennt und auf allen drei Geräten gleich. |

### Stufe 3 Pause

| Nr. | Kriterium |
|---|---|
| AK-3-1 | Pause von 30 Minuten, dann Weiter: Die Wiedergabe setzt an der Pausenstelle ein, an allen drei Geräten. |
| AK-3-2 | Spulen im Gespeicherten und «Live» funktionieren; «Live» erreicht das Ziel für warme Sender. |
| AK-3-3 | An der Grenze (60 Minuten oder Speicher) läuft die Wiedergabe von selbst weiter; die Reserve des Geräts bleibt frei. |
| AK-3-4 | Nach Senderwechsel, Schliessen und Absturz der App liegt beim nächsten Start keine Ringdatei mehr vor. |
| AK-3-5 | Während der Pause speichert der Server nichts; sein Speicher und seine Platte bleiben unverändert. |
| AK-3-6 | Browser ohne Dateispeicher zeigt die kurze Pause an und verliert kein Bild beim Weiter. |
| AK-3-7 | Die Ziele aus Stufe 1 gelten unverändert, wenn nicht pausiert wird. |

### Stufe 4 Abrundung

| Nr. | Kriterium |
|---|---|
| AK-4-1 | Eine HLS-Quelle mit fMP4 oder getrenntem Ton spielt auf allen drei Geräten; drei Zuschauer lösen je Segment einen Abruf bei der Quelle aus. |
| AK-4-2 | Keine Antwort des durchgereichten HLS enthält eine Adresse der Quelle. |
| AK-4-3 | «Schaust du noch?» erscheint nur bei Quellen mit Limit, nach 4 Stunden ohne Bedienung, und gibt den Platz nach 60 s frei. |
| AK-4-4 | Die Diagnose zeigt alle Werte aus F-6; ein gestörter Sender ist dort innert 5 s als gestört sichtbar. |
| AK-4-5 | Untertitel im Browser und Teletext: erfüllt oder mit Marcos Entscheid nach Stufe 0 gestrichen (F-2). |
| AK-4-6 | Die volle Testmatrix aus Abschnitt 4 ist gemessen; die Werte stehen in `docs/perf`. |
