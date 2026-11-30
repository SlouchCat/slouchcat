# Konzept 28 «Live-TV»: Werte beim Bau

Stand 30. November 2026, Stufe 1a «Sender schauen» (Zweig `claude/live-tv-sender`), Stufe H «Quellen im
Heimnetz» und Stufe 1b «Senderverwaltung erweitert» (Abschnitte unten). Die Messungen der Stufe V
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

**Nicht gemessen (Not covered):** Umschaltzeiten nach `05` Abschnitt 8 (Benchmark ab Stufe 3), 20 Clients
30 Minuten (`13` M-3), Umschaltlast über die API, RSS je FFmpeg und Backend (QSV, NVENC), Langläufe (72 Stunden,
7 Tage), 100'000 Einträge, Reverse-Proxy auf CT 190, Geräte (Pixel, TV, Safari); für Stufe H Paketverlust unter Last
je Netzmodus (Bridge mit Port, «host», `macvlan`/`ipvlan`) auf CT, Multicast durch `vmbr` auf pve2; für Stufe 1b
die Zeiten der Massenbearbeitung und der Duplikate mit 10'000 Sendern auf CT 190.

**Bekannte Grösse ohne Messung:** `getLivePlaySegment` liefert ein Segment als Kopie aus dem Ring (`[]byte`). Der
Ring überschreibt sich laufend; eine Antwort, die während des Sendens aus dem Ring liest, müsste mitten im Segment
abbrechen, sobald ein Teil überschrieben ist, und gäbe dem Player ein kaputtes Segment. Die Kopie ist darum gewollt.
Die Spitze ist begrenzt durch die Segmentanfragen je Sitzung (`SegmentRequests`), die Segmentlänge und die Zahl der
Sitzungen (`live_config.max_sessions`); geschätzt sind das in der Spitze um 80 MB (Befund beim Bau der Sitzungen, nicht gemessen).
Geprüft wird das mit den Messungen von CT 190, die gestrichen sind.
