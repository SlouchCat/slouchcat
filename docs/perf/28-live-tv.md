# Konzept 28 «Live-TV»: Werte beim Bau

Stand 30. November 2026, Stufe 1a «Sender schauen» (Zweig `claude/live-tv-sender`), Stufe H «Quellen im
Heimnetz», Stufe 1b «Senderverwaltung erweitert», Stufe 2 «Programmzeitschrift», Stufe 3 «Empfang und
Umschalten» und Stufe 4 «Persönliches Timeshift» (Abschnitte unten). Die Messungen der Stufe V
(`docs/planning/28-live-tv/18-umsetzungsplan.md` Abschnitt 2.2, V-1 bis V-13) und die Messungen während des Baus
(`17` Abschnitt 8.2: `05` M-1, M-6, M-7, M-8, M-22, `13` M-2, M-5, M-6) hat Marco am 29. November 2026 gestrichen
(dritter Nachtrag zu Frage 37); sie sind kein Tor und hier **nicht** gemacht. Was unten steht, sind Werte, die beim
Bau ohnehin angefallen sind: auf Marcos Rechner (28 Kerne, Kernel 7.0, NVENC), gegen den Quellen-Simulator
`livesim`, nie gegen eine echte Quelle und nie auf CT 190. Sie belegen keine Grenze aus `13`.

| Wert | Ergebnis | Wie gemessen | Paket |
|---|---|---|---|
| Import einer Liste mit 10'000 Einträgen | 0,56 s für den einen Schreibvorgang der Quelle (RD-03) | Test des Katalogs mit Zeitgrenze (`AK-L-049`, 10'000; die 100'000 von CT 190 entfallen) | P5 |
| Schreiben in den Ring | p50 4 µs, p99 20,6 µs je Block | Messwerte des Hub-Tests | P3 |
| Start eines HDR-Transcodes mit und ohne CUDA-Kernel-Cache in der kleinen Umgebung | 3,6 s mit, 5,4 s ohne Cache | Dateiwiedergabe, NVENC lokal; der Cache bleibt seit Stufe 0 in der kleinen Umgebung | Stufe 0 |
| CI-Gruppe «rest» mit den Live-Paketen unter `-race` und `-tags livetest` | 326 s | Lauf der CI auf dem Zweig von Stufe 0 | Stufe 0 |
| Start des Servers lokal | `startup_ms` 3032, davon Erkennung des Transcode-Backends 2453 ms; die Prüfung der Eindämmung läuft parallel und meldet «live ffmpeg containment available» | `bin/slouchcat-e2e` auf leerem Ordner, Protokollzeilen | P10 |
| Sitzung bis zum ersten Segment | Zustand `live` in der Antwort auf `createLiveSession` (unter 3 s), erstes Segment 2 s, 317'720 Byte TS | Rauchtest mit `curl` gegen den lokal gestarteten Testbau und `livesim` (Kanal `syn-h264`) | P10 |
| Ablauf einer Sitzung gegen den Simulator über die API | 6 s für Start, Liste, Segment mit Range, Umschalten, Ende über die Verwaltung | `TestLiveSessionFlowSim` (`go test -tags livetest ./internal/api -run Sim$`) | P10 |
| Löschen eines Profils mit drei Live-Sitzungen | weit unter der Grenze von 30 s, keine Anfrage daneben gestört | `TestLiveDeleteProfileWithSessions` unter `-race` (Teil von `AK-L-322`) | P10 |
| Wöchentliches Fuzzing der Parser | 9 Ziele × 60 s plus Minimieren, rund 11 min in der Gruppe «rest» des wöchentlichen Laufs (geschätzt, noch kein Lauf) | `task server:fuzz:live` | P10 |

### Stufe H «Quellen im Heimnetz» (Zweig `claude/live-tv-heimnetz`)

Wie oben: Werte, die beim Bau angefallen sind, auf Marcos Rechner gegen den Simulator auf Loopback, kein Tor. V-6
(`05` M-16) und `AK-L-044` (Verlust je Netzmodus auf CT) sind gestrichen.

| Wert | Ergebnis | Wie gemessen | Paket |
|---|---|---|---|
| Empfangspuffer eines UDP-Empfängers | 4'194'304 von 4'194'304 Byte erhalten (der Rechner lässt die 4 MiB zu; im Container begrenzt `net.core.rmem_max` des Hosts, R-H5) | `TestUDPUnicastLoopback`, Feld `receiveBuffer` | P4 |
| Verlustzähler gegen den Simulator | 981 Stetigkeitsfehler für 981 Lücken bei 1'001 ausgelassenen Paketen (Abweichung 0 %, Grenze ± 1 %, `AK-L-043`) | `TestUDPUnicastLoopback`, 50 % Verlust auf Befehl | P4 |
| «läuft» nach dem ersten Datagramm | unter 5 s (Grenze `AK-L-043`); die Testläufe für Unicast UDP 7,6 s, RTP 4,5 s, Multicast 0,5 s je Test unter `-race` | `go test -race -tags livetest ./internal/live/ingest -run 'UDP\|RTP\|Multicast'`, 23 Tests in 27,8 s | P4 |
| Ende nach dem Entzug eines Ziels | unter 5 s, Socket zu (`AK-L-340` (d)) | `TestUDPSourceRevoked` (UDP und RTP, 17 s mit `TestMulticastNoPackets` unter `-race`) | P6 |
| Tests der API gegen den Simulator | `-run 'Sim$' ./internal/api/` mit `-race`: 36,6 s für alle Sim-Tests (1a und H, darunter `TestLiveHomeNetworkUDPSim`, `TestLiveNetTargetEndToEndSim`) | lokaler Lauf | P9 |
| Wöchentliches Fuzzing der Parser | 11 Ziele (neu `FuzzRTP`) × 60 s, jetzt alle mit `-race`, plus Minimieren: rund 14 min (geschätzt, noch kein Lauf) | `task server:fuzz:live` | P9 |

### Stufe 1b «Senderverwaltung erweitert» (Zweig `claude/live-tv-gruppen`)

Wie oben: Werte, die beim Bau angefallen sind, auf Marcos Rechner (28 Kerne), kein Tor. Die CT-Zeiten von
`AK-L-058` und `AK-L-052` sind gestrichen.

| Wert | Ergebnis | Wie gemessen | Paket |
|---|---|---|---|
| Neun Massenaktionen auf 500 Sendern (aktivieren, deaktivieren, Gruppe, Land, Sprache, Kategorie), je eine Schreibtransaktion | 1,2 s (Bericht P3); im Nachlauf von P6 0,59 s für den ganzen Test ohne `-race`, 19,2 s unter `-race` mit dem Aufbau der 500 Sender; Grenze im Test 5 s | `TestBulkFiveHundred` | P3, P6 |
| Duplikat-Vorschläge über 10'000 Sender je Anfrage | unter 2 s (Grenze im Test); im Nachlauf von P6 0,52 s für den ganzen Test ohne `-race` | `TestDuplicatesTenThousand` | P5, P6 |
| Import einer Liste mit 10'000 Einträgen nach Stufe 1b (Gruppenpflege im Import) | 0,60 s für den einen Schreibvorgang der Quelle (RD-03, Grenze im Test 2 s; in 1a 0,56 s) | `TestImportTenThousandOneTransaction` | P3, P6 |
| Zusammenführen Ende zu Ende über die API | Empfänger des aufgegebenen Senders schon bei der ersten Abfrage nach der Antwort zu (Grenze 5 s); der ganze Test 28,7 s unter `-race`, fast alles Warten auf «läuft» und den Herzschlag (höchstens ein Aufruf je 2 s) | `TestLiveMergeEndToEndSim` | P6 |
| Zurückgehaltene Liste Ende zu Ende über die API (1'000 Einträge, dann 100) | 21,3 s unter `-race` für drei Läufe und die Abfragen | `TestLiveHeldListEndToEndSim` | P6 |

### Stufe 2 «Programmzeitschrift» (Zweig `claude/live-tv-epg`)

Wie oben: Werte, die beim Bau angefallen sind, auf Marcos Rechner (28 Kerne) gegen den Simulator, kein Tor. Die
Messungen `09` M-1 bis M-9 und `05` M-1 mit Programm sind gestrichen; die Zahlen von `AK-L-118` und `AK-L-304`
entfallen als Tor.

| Wert | Ergebnis | Wie gemessen | Paket |
|---|---|---|---|
| Import von 10'000 zugeordneten Sendern über 7 Tage | 649 s für den ganzen Lauf (Bühne, Tausch je Sender in kleinen Transaktionen auf der eigenen Verbindung); `epg.db` danach 1168 MiB | `BenchmarkImpLarge10000x7` gegen den Erzeuger «gross» des Simulators (`import_livetest_test.go`) | P5 |
| Raster einer Seite mit 500 Sendern über 24 Stunden | 96 ms | `TestGuideGrid500Channels24Hours` (`guide_perf_test.go`) | P7 |
| Vertragstests mit den echten Diensten der Stufe 2 | `go test ./internal/api` 52,6 s ohne Tag, mit `-tags livetest` 76,6 s für das ganze Paket; die Fixture importiert dafür je Test eine kleine XMLTV-Datei auf dem Arbeiter des Pools `epg` | lokaler Lauf ohne `-race` | P10 |
| Ende zu Ende gegen den Simulator: Liste, EPG-Quelle über die API, Import, Zuordnung, Raster, Erinnerung, Eintrag in der Glocke | 1,1 s | `TestLiveEPGSimEndToEnd` (`go test -tags livetest ./internal/api -run Sim`) | P10 |
| Start des Servers mit `epg.db` | Datei beim ersten Start angelegt (leer 4 KiB plus WAL), sauberes Ende ohne Fehlerzeile | Rauchtest mit `bin/slouchcat serve` auf leeren Ordnern | P10 |

### Stufe 3 «Empfang und Umschalten» (Zweig `claude/live-tv-empfang`)

Wie oben: Werte, die beim Bau angefallen sind, auf Marcos Rechner (28 Kerne) gegen den Simulator, kein Tor. V-8,
`05` M-1, M-12, M-13, M-15, M-17 und `13` M-2, M-6, M-7 sind gestrichen; das Benchmark-Protokoll mit Median und
Streuung (Prüfliste (4)) gibt es nicht (Z-10). Die Umschaltzeiten unten zeigen nur, dass die Messhaken Werte
schreiben; sie belegen keinen Zielwert aus `05` 8.

| Wert | Ergebnis | Wie gemessen | Paket |
|---|---|---|---|
| Umschalten auf einen vorgeladenen Nachbarn (`Server-Timing` `total`) | 115 bis 198 ms | `TestPreloadTiming`, vier Wechsel, Simulator zehnfach schneller als Echtzeit (`sessSpeed`) | P4 |
| Umschalten auf einen kalten Sender (`Server-Timing` `total`) | 124 bis 130 ms; im Simulator auf Loopback fast gleich schnell wie vorgeladen, weil der Anlauf einer Quelle dort kaum Zeit kostet | `TestPreloadTiming` | P4 |
| Dauersender nach dem Start des Servers | läuft 0,9 bis 1,9 s nach dem Aufbau der Dienste (erster Tick der Uhr plus Anlauf) | `TestLiveReceptionPermanentAtBootSim` unter `-race` und ohne | P8 |
| Wirkung einer Strategieänderung über die API | Empfänger mit Grund `permanent` innerhalb von 2 s (Grenze 5 s) | `TestLiveReceptionThroughTheAPI`, Fixture ohne Simulator | P8 |
| Wiederanlauf zurückgestellter Dauersender nach höherer Obergrenze | rund 62 s (60 s ununterbrochene Zulassung, dann der nächste Tick) | `TestLiveReceptionDeferralSim` | P8 |
| Ersatzquelle nach Abbruch der Hauptquelle mit Zuschauer | unter 5 s bis zur Verbindung der Ersatzquelle, Herzschlag mit `source_switched` | `TestLiveReceptionFallbackSim` | P8 |
| Tests der API gegen den Simulator, Stufe 3 | sieben Tests in 79 s unter `-race` (parallel; der Wiederanlauf mit 60 s bestimmt die Dauer) | `go test -race -tags livetest ./internal/api -run 'TestLiveReception.*Sim'` | P8 |
| Laufzeit von `internal/live` im livetest-Lauf unter `-race`, 4 Kerne (`taskset 4-7`) | **403 s** auf `ec67955b`, **256 s** auf `e0b8c41d`; dazwischen nur mit dem Flag 303 s. Davon `TestCheckWholeDay` vorher 94 s, `TestChannelHealthEveryCombination` 34 s; die zwei DB-Tests mit `checkptr` 132 s, ohne 58 s. Rest 208 s serielle Tests, meist Simulator in Echtzeit | livetest-Lauf von `internal/live` je Stand; Ursachen: `-gcflags='modernc.org/...=-d=checkptr=0'` fehlte nur im livetest-Lauf (`02e349c6`), Tests liefen nacheinander (`02e349c6`, `d23ab85c`; Überwachung wieder seriell `e0b8c41d`). Quelle: Bericht des Server-Agenten vom 30. November 2026, je ein Lauf | Abschluss |
| Muster-, Prüf- und Platz-Tests unter `-race`, Gegenlauf des vierten Reviews | 24 Kerne, `-count=5`: 197,5 s für 38 Tests, 0 DATA RACE; Nachbildung der CI mit 4 Kernen, mit `TestMonitor`, `-count=3`: 331,1 s, 0 DATA RACE | `go test -race -tags livetest -run '^(TestLadder\|TestPattern\|TestCheck\|…)'` auf einem Auszug von `e0b8c41d`. Quelle: viertes Code-Review der Stufe 3 | Review |
| Auswahl der nächsten Prüfung unter 10'000 Sendern | 0,6 ms, davon 0,2 µs unter der Sperre der Stromverwaltung | ein Lauf auf dem Entwicklungsrechner, kein Zielwert; Messweg nicht im Repo. Quelle: Bericht des Server-Agenten zum zweiten Review | Review-Fix |
| Liste der Quellen mit 10'000 Sendern und 20 Quellen | 373 ms vor, 159 ms nach `55d46e63` (die zwei Zählabfragen laufen einmal für die Liste statt je Quelle) | gemessen vom zweiten Code-Review, nach dem Fix nicht nachgemessen. Quelle: Commit `55d46e63` | Review-Fix |

### Stufe 4 «Persönliches Timeshift» (Zweig `claude/live-tv-timeshift`)

Wie oben: Werte, die beim Bau angefallen sind, auf Marcos Rechner (28 Kerne) gegen den Simulator und einen
nachgestellten freien Platz, kein Tor. V-7, `05` M-3, M-4, M-9, M-14, M-19, `10` M-1 bis M-3 und `13` M-3 sind
gestrichen und **nicht gemessen**.

| Wert | Ergebnis | Wie gemessen | Paket |
|---|---|---|---|
| Ende zu Ende gegen den Simulator (Prüfliste (1) bis (5), Stücke 2 s) | 31 s ohne `-race`; drei Läufe aller `TestLiveTimeshift…` der API unter `-race` 154 s | `go test -tags livetest ./internal/api -run TestLiveTimeshiftSim`, `-race -count=3 -run TestLiveTimeshift` | P9 |
| e2e gegen den echten Server mit Simulator (Stücke 60 s) | 9 Tests in 1,0 min (Chromium 7, Firefox 2) | `task e2e:quick -- --project=firefox e2e/live-timeshift-server.spec.ts`, Port 9397 | P9 |
| Paket `internal/api` ganz unter `-race` (Käfig, 24 Kerne, P5 lief daneben) | **604 s**, also knapp über der Vorgabefrist von `go test` (10 min); mit `-timeout 25m` grün. Das Task-Ziel hat eigene Fristen; keine Frist geändert | `go test -race -count=1 -timeout 25m ./internal/api/` | P9 |
| Umschalten bis der alte Puffer gelöscht ist | unter 2 s (Grenze von `AK-L-010`) | `TestLiveTimeshiftSim`, e2e (3) | P9 |
| Tests der API ohne Simulator mit dem echten Speicherort in der Fixture | `-run 'TestLive\|TestContract\|TestBinary\|TestXClients\|TestSandbox'` 44,7 s | ein Lauf ohne `-race` | P9 |

### Stufe 5 «Aufnahmen» (Zweig `claude/live-tv-aufnahmen`)

Wie oben: Werte, die beim Bau angefallen sind, auf Marcos Rechner gegen den Simulator und einen nachgestellten freien
Platz, kein Tor. V-7, `11` M-1 bis M-6, `13` M-4, M-6, M-7 und `05` M-14, M-22 sind gestrichen und **nicht gemessen**;
ebenso `AK-L-149` (Pünktlichkeit als Messlauf), `AK-L-303` (Last 2 h auf SSD und NAS) und der Messwert in `AK-L-144`
(Neuaufbau je GB).

| Wert | Ergebnis | Wie gemessen | Paket |
|---|---|---|---|
| Ende zu Ende gegen den Simulator (Termin, Sofortaufnahme, Abspielen, Kontingent, Löschen, PIN-Ersatz) | 37 s ohne `-race` | `go test -tags livetest ./internal/api -run TestLiveRecordingsSim` | P12 |
| e2e gegen den echten Server mit Simulator im Testbetrieb | 6 Tests in 21,5 s (Chromium), mit Firefox 8 Tests in 37,5 s | `task e2e:quick -- --project=firefox e2e/live-recordings-server.spec.ts`, Port 9497 | P12 |
| PIN-Ersatz bis zum Ende der Live-Wiedergabe | unter 10 s (Grenze der Prüfliste) | `TestLiveRecordingsSim` | P12 |

**Nicht gemessen (Not covered):** Umschaltzeiten nach `05` Abschnitt 8 mit Median und Streuung gegen echte Quellen
(Stufe 3 hat nur die Haken), 20 Clients 30 Minuten (`13` M-3), Umschaltlast über die API, RSS je FFmpeg und Backend
(QSV, NVENC), Langläufe (72 Stunden, 7 Tage), 100'000 Einträge, Reverse-Proxy auf CT 190, Geräte (Pixel, TV, Safari);
für Stufe H Paketverlust unter Last je Netzmodus (Bridge mit Port, «host», `macvlan`/`ipvlan`) auf CT, Multicast durch
`vmbr` auf pve2; für Stufe 1b die Zeiten der Massenbearbeitung und der Duplikate mit 10'000 Sendern auf CT 190; für
Stufe 2 die Zahlen von `AK-L-118` (Grösse und Zeit auf CT 190), `AK-L-304`, der CT-Teil von `AK-L-023` und die
Laufzeit einer Erinnerung bis zum Gerät (`09` M-8, Push im Testbetrieb gesperrt); für Stufe 3 die Langläufe
(`AK-L-103` 24 Stunden, `-305`, `-306` 72 Stunden und 7 Tage), 1'000 Wechsel auf CT (`-302`), Überlast (`13` M-7) und
echte Anbieter mit nur einer Verbindung; für Stufe 4 die Schreiblast und der Rückstau auf echten Datenträgern
(SSD, HDD, Netzlaufwerk, `tmpfs`), der Neustart an einer Pufferposition (`10` M-2), Media3 und hls.js am Rand des
Fensters (`05` M-3, M-4), 20 Zuschauer mit Puffer (`-300`), ein wirklich voller Datenträger.

**Bekannte Grösse ohne Messung:** `getLivePlaySegment` liefert ein Segment als Kopie aus dem Ring (`[]byte`). Der
Ring überschreibt sich laufend; eine Antwort, die während des Sendens aus dem Ring liest, müsste mitten im Segment
abbrechen, sobald ein Teil überschrieben ist, und gäbe dem Player ein kaputtes Segment. Die Kopie ist darum gewollt.
Die Spitze ist begrenzt durch die Segmentanfragen je Sitzung (`SegmentRequests`), die Segmentlänge und die Zahl der
Sitzungen (`live_config.max_sessions`); geschätzt sind das in der Spitze um 80 MB (Befund beim Bau der Sitzungen, nicht gemessen).
Geprüft wird das mit den Messungen von CT 190, die gestrichen sind.

### Neustart-Stürme beim Umschalten (Zweig `claude/live-tv-zap-fixes`, 3. Dezember 2026)

Werte beim Bau auf Marcos Rechner, kein Tor. Ströme: die Testströme Q-E (H.264 1080i, 10 Mbit/s, MP2), Q-H (AC-3) und
Q-B mit Ton als AAC in LATM nachgebaut; keine echten Sender. FFmpeg 6.1.1 des Rechners (im Image läuft
jellyfin-ffmpeg 7.1), ohne Einschliessung. Gemessen mit einem Wegwerf-Skript, das den Strom in Echtzeit in den Eingang
von FFmpeg schreibt (wahlweise mit einem Schub von 2 s vorab, wie ihn der Ring beim Start liefert) und die Zeit bis zum
ersten Byte der Ausgabe nimmt; je Wert der Median aus fünf Läufen. Argumente wie `liveArgs` für «Bild kopiert, Ton
umgewandelt».

| Wert | vorher (2 MiB, 1 s) | nachher (32 KiB, 0,5 s) |
|---|---|---|
| Erstes Byte, Eingang in Echtzeit, MP2 (Q-E 1080i) | 1,200 s | 0,180 s |
| Erstes Byte, Eingang in Echtzeit, AC-3 (Q-H) | 1,131 s | 0,157 s |
| Erstes Byte, mit Schub von 2 s, MP2 (Q-E 1080i) | 0,043 s | 0,043 s |
| Erstes Byte, mit Schub von 2 s, AC-3 (Q-H) | 0,044 s | 0,038 s |
| AAC in LATM mit 32 KiB | 1,077 s (Echtzeit) | Lauf scheitert («Cannot map stream», Exit 234): LATM behält 2 MiB |

Lesart: Mit dem Schub aus dem Ring liegen die Daten für die Analyse sofort vor, die kleinere Analyse ändert dort nichts.
Sie wirkt, wo FFmpeg in Echtzeit gefüttert wird: bei jeder Übergabe an einen neuen Lauf und bei einem Start ohne Schub.
Den Codec LATM erkennt der Demuxer von FFmpeg 6.1 erst nach rund 256 KiB.

**Lesen des Rings in ganzen Paketen:** Der Nachbau mit Q-E-Werten (1080i, 10 Mbit/s, Bildgruppe 1 s, als Schub im Ring)
übergab vor der Korrektur nach 792'420 Bytes mit «source clock wrapped», danach nirgends.

**Live-Kante des Sitzungspuffers:** Ein Leser, der dem Schreiber des Sitzungspuffers mit Q-E-Werten folgte, bekam vor
der Korrektur Stücke, die keine ganzen Pakete waren (im Test schon das 19. Stück mit 12 Bytes); danach in 40 Schritten
von 0,1 s keines. Die Blöcke der Schreiber sind jetzt 1'048'476 statt 1'048'576 Bytes; ein Unterschied in der Leistung
ist bei dieser Grösse nicht zu erwarten und nicht gemessen.
