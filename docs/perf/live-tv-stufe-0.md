# Live-TV, Stufe 0: Zwischenbericht der Messung (Konzept 30)

Konzept `docs/planning/30-live-tv/`, Messplan `14-messung-test-abnahme.md` Abschnitt 3. Stand
5. Dezember 2026; Nachtrag vom 6. Dezember 2026 zu A-09 (AC-3 und E-AC-3 über WASM im Browser, kalter
Tonstart), nach Marcos Freigabe für emsdk.

> **Das ist ein Zwischenbericht, nicht der Abschluss der Stufe 0.** Gemessen wurde nur, was ohne Marcos
> Quellen und Geräte geht: künstliche Quellen auf einem Rechner, Browser auf diesem Rechner, zwei
> Android-Emulatoren. Keine echte Senderliste, kein Xtream-Zugang, kein Multicast aus dem Netz, keine
> TV-Box, kein Handy, kein Safari, kein iPhone, keine Kamera, kein Verstärker. Jede Zahl hier belegt die
> Logik der Kette, nicht ihr Verhalten an echten Sendern und Geräten. Die Abnahmekriterien AK-0-1 bis
> AK-0-5 sind **nicht** erfüllt (Abschnitt 9). Das Tor nach Stufe 0 (LTV-019) bleibt zu.

## 1. Aufbau

| | |
|---|---|
| Rechner | Intel Core i7-14700K, 28 Threads, 31 GiB RAM, Linux 7.0.0-44, Go 1.27.4, ffmpeg 6.1.1, VLC 3.0.20 |
| Quellen | Sechs künstliche Ströme von je 60 s, endlos geschleift (ffmpeg, Testbild und Testton): H.264 1080p50 mit AAC; H.264 1080i25 mit MP2; MPEG-2 576i25 mit MP2; H.264 720p50 mit offenen Bildgruppen, AC-3 5.1 und AAC; H.264 1080p50 mit 20 Mbit/s und 8 s Vollbildabstand; HEVC 2160p50 mit E-AC-3 5.1. Dazu Abarten: ohne `random_access_indicator`, mit DVB-Untertitel in der PMT, zwei Programme, 192-Byte-Pakete, verschlüsselte Pakete, UDP- und RTP-Multicast über `lo`, zwei HLS-Ketten. Für den Nachtrag zu A-09 drei weitere Ströme: H.264 1080p50 (Bildgruppen geschlossen, Vollbildabstand 1 s) mit AC-3 2.0, mit AC-3 5.1 und mit E-AC-3 5.1 |
| Wegwerf-Server | Go, `spike/k30/relay`: Ring je Sender, Vollbild-Liste, Schub ab dem Startbild, Bruchregel, 18 Sender |
| Apps | Wegwerf-App mit Media3 1.11.1 und FFmpeg-Tondecoder (FFmpeg 6.0.1, nur `mp3`, `ac3`, `eac3`); Emulatoren `sc_phone` (Android 16, x86_64) und `sc_tv` (Google TV, Android 14, x86), ohne Tonausgabe, Netz über `adb reverse` |
| Browser | Wegwerf-Seite `spike/k30/web`: `fetch` im Worker, eigener TS-Leser, eigener Umpacker nach fMP4, MSE im Hauptfaden, MP2 über WASM (`mpg123-decoder` 1.0.3), AC-3 und E-AC-3 über einen eigenen WASM-Bau aus FFmpeg 6.0.1 (emsdk 7.0.3, Nachtrag), WebAudio. Chromium 156 und Firefox 157 aus Playwright 1.64.1, ohne Fenster (headless), über HTTP/1.1 auf Loopback. Ton nur als Pegel hinter dem Element gemessen, nicht am Lautsprecher |
| Programmdaten | Wegwerf-Leser nach `08`, künstliche XMLTV-Dateien (300 bis 5000 Sender, 7 und 14 Tage), Abruf über `127.0.0.1` |
| Host-Netz | Wegwerf-Zusatz nach `11` S-51 auf dem Arbeitsrechner (Docker Engine 29.10.1, Compose v5.8.1), eigenes Projekt neben dem vorhandenen, eigene Ports; öffentliche Images 1.44.1 und 1.45.1 |

Der Wegwerf-Code liegt in drei lokalen Zweigen (`claude/k30-stufe-0-messung`, `-web`, `-android`; nicht
gepusht, nie gemergt, AK-0-6). Jeder Zweig trägt eine Datei `RESULTS-*.md` mit Befehl, Datum und allen
Tabellen; dieser Bericht fasst sie zusammen.

## 2. Annahmen A-01 bis A-28

«hält» heisst hier immer: hält am genannten Aufbau. Die Spalte «fehlt» nennt, was für das endgültige
Urteil nach AK-0-4 noch gemessen werden muss.

| Nr. | Urteil heute | Messwert oder Befund | fehlt |
|---|---|---|---|
| A-01 | hält am Emulator für den warmen Wechsel; kalt nicht gemessen | warmer Wechsel t3 Median 169 bis 194 ms, p90 197 bis 242 ms, Maximum 225 bis 303 ms (Ziel: Median 300 ms, 95 % unter 500 ms); das erste Bild kommt vor dem Ton. Am Handy-Emulator mit `setMediaSource` sind nur 66 von 150 Wechseln als warm belegt, vier waren kalt (t3 bis 3,5 s) | TV-Box und Handy, kalter Start, VLC am selben Sender, Kamera |
| A-02 | hält am Server; am Emulator nur bei 500 ms gemessen; im Browser warm ja, kalt mit WASM-Ton in Chromium knapp nicht, in Firefox nicht (Befund K-22, Nachtrag) | bei 500 ms reicht der Ton in 220 von 220 Abrufen mindestens 211 ms über das Startbild; bei 250 ms fehlt er in einzelnen Abrufen (Minimum −51 ms). Emulator: t4 − t3 Median 43 bis 92 ms, p90 höchstens 138 ms. Browser: t3 ist bei 250, 500 und 1000 ms gleich (24 bis 55 ms), nur der Vorrat beim ersten Bild wächst (0,54 bis 1,38 s); warm kommt der Ton im Median 45 bis 120 ms nach dem Bild | t3 und t4 an Geräten |
| A-03 | nicht gemessen (nur Vorlauf) | Vorlauf 30 min am Handy-Emulator: Vorrat Median 1065 ms (818 bis 1199 ms), 0 Unterbrechungen, im Ziel nach 26 s; Uhrabweichung +482 ppm, vom Emulator verursacht. Browser, je 30 min an H.264 1080i25 mit MP2: Chromium Vorrat 0,90 bis 1,05 s, Tempo 0,985 bis 1,011, 0 Unterbrechungen; Firefox mit WASM-Ton erreicht das Ziel nicht (Vorrat bleibt bei 0,68 s, Tempo im Mittel 0,971). Firefox mit Ton über MSE, 10 min: 0,87 bis 1,10 s | vier Stunden je Gerät, an einem Multicast- und einem Xtream-Sender; Zielvorrat 0,5 und 1,5 s |
| A-04 | hält teilweise | Bruch ohne neuen Inhalt (Steuerbefehl, langsamer Zuschauer): neuer Abruf warm, Bild am Emulator nach 168 bis 175 ms. Neue PMT, Quellenwechsel, Ersatzquelle: neuer Abruf kalt, wartet auf das nächste Vollbild (Server: 0,4 s nach neuer PMT, 0,67 s nach Quellenwechsel, 2,6 s bei der Ersatzquelle; Emulator nach neuer PMT 430 ms Median, 1090 ms Maximum). Wächter greift nach 15,0 bis 15,5 s. Browser: nach einem Bruch mit warmem Ring steht das Bild im Median nach 23 ms (Chromium) und 60 ms (Firefox) wieder, höchstens 57 und 76 ms; nach einem Quellenwechsel kalt nach 548 und 1119 ms | Geräte; Entscheid zu Befund K-1 |
| A-05 | hält am Emulator | gleicher Codec: 0 neue Decoder in 30 von 30 Wechseln, mit `setMediaSource` und mit Wiedergabeliste; Unterschied der Zeiten unter 15 ms | Hardware-Decoder von TV-Box und Handy; Störungen zwischen 50p und 25i (Befund K-6) |
| A-06 | hält teilweise | beide Wege liegen im Ziel. Dieselbe `SourceBuffer`: Chromium p90 43 ms gegen 165 ms mit neuer `MediaSource`; in Firefox ist die neue `MediaSource` schneller (Median 38 gegen 83 ms). Dieselbe `SourceBuffer` geht in Chromium nur, solange die Spurmenge gleich bleibt (Befund K-20). Das `canvas` hält das alte Bild | Safari |
| A-07 | hält für den warmen Wechsel, mit einer Ausnahme | warm t3 Median 18 bis 92 ms je Sender und Variante (Ziel: Median 300 ms, 95 % unter 500 ms); p90 höchstens 110 ms, ausser Chromium mit neuer `MediaSource` an 1080p50 (165 ms, dort 29 von 30 Wechseln mit Bild) und der Wartezeit des Servers bei 8 s Vollbildabstand. Kalt 184 bis 660 ms bei 0,5 und 1 s Vollbildabstand, 4,6 s bei 8 s. Ausnahme: H.264 mit offenen Bildgruppen zeigt in Chromium nur in 18 bis 20 von 30 Wechseln ein Bild (Befund K-21) | Safari, Handy-Browser |
| A-08 | hält nicht | mpegts.js 1.8.2 nimmt die Bytes aus dem eigenen Leser an (10 von 10), gibt den Ton aber nicht ab (`hasAudio: false` wirkt bei TS nicht), bricht bei AC-3 in Chromium ab und hat bei offenen Bildgruppen denselben Fehler. Der Rückfall greift: eigener Umpacker, rund 330 Zeilen | – |
| A-09 | Gleichlauf und warmer Tonstart halten in Chromium, mit MP2, AC-3 und E-AC-3; Firefox offen (Gleichlauf hält in vier von fünf Läufen nicht, Ursache ungeklärt); kalter Tonstart hält nicht: in Chromium mit korrigierter Wegwerf-Seite knapp verfehlt (einzelne Werte 160 bis 307 ms gegen das Ziel 0,2 s), in Firefox in einzelnen Starts deutlich (bis 1,8 s, MP2 ohne Korrektur bis 3,3 s); Handy und Hörprobe nicht gemessen | MP2: 99,5 kB WASM (57 kB gepackt). AC-3 und E-AC-3 (eigener Bau, eine Datei für beide): 387 KiB WASM (176 KiB gepackt), LGPL 2.1 oder später, Ausgabe gegen natives FFmpeg geprüft (SNR 141 bis 143 dB). Rechenzeit am Rechner: AC-3 und E-AC-3 allein 0,7 bis 1,4 ms je Sekunde Ton, im Lauf im Worker gemessen rund 10 ms (5.1); der Abstand ist nicht erklärt. Die 6 ms von MP2 sind im Lauf gemessen, aber je PES und damit nicht gleichartig. Gleichlauf (Ziel unter 40 ms): Chromium höchstens 27 ms (MP2, 30 min), 23 ms (AC-3 5.1, 30 min), 22 ms (E-AC-3 5.1, 10 min); Firefox Median 134 ms mit 81 Neuausrichtungen (MP2, 30 min), 119 ms mit 15 (AC-3 5.1, 30 min), aber höchstens 27 ms mit E-AC-3 5.1 über 10 min. Ton nach Bild warm (Median, Chromium und Firefox): MP2 120 und 68 ms, AC-3 und E-AC-3 95 bis 101 und 63 bis 69 ms (Ziel 0,2 s). Kalt: Abschnitt 4.2 und Befund K-22 | Handy (Grösse, CPU-Last), Hörprobe bei 2 % Tempo, Klärung in Firefox (Gleichlauf, kalter Start), kalter Start am Wegwerf-Server mit der korrigierten Seite, Verhalten von Ton und Bild während der Unterbrechung beim kalten Start |
| A-10 | hält nicht für `mp4a.6B`; Safari und Edge nicht messbar | Chromium und Firefox: AC-3, E-AC-3 und `mp4a.6B` über MSE nein. MP2 spielt in Chromium als `audio/mpeg`-Bytestrom (Pegel gemessen), in Firefox nicht geprüft. Folge: In Chromium könnte MP2 ohne WASM-Decoder laufen, in Firefox bleibt er nötig | Safari, Edge |
| A-11 | nicht messbar | kein iPhone | iPhone, auch als installierte PWA |
| A-12 | hält teilweise | ohne HTTPS fehlt `navigator.storage` ausserhalb von `127.0.0.1`; mit HTTPS Kontingent 10 240 MB (Profil von Playwright), 64 MB in 120 und 67 ms geschrieben. Privat: Firefox `SecurityError`, im Chromium-Kontext von Playwright vorhanden; ein echtes Inkognito-Fenster ist nicht geprüft | Safari |
| A-13 | Browser: H.264 mit Zeilensprung spielt; Handy: nicht messbar am Emulator | Emulator spielt H.264 1080i25 über den Decoder des Rechners; MPEG-2-Bild nur im TV-Abbild und dort in Software, im Handy-Abbild gar nicht. Browser: H.264 1080i25 spielt in Chromium und Firefox (t3 34 und 49 ms), MPEG-2-Bild in keinem, HEVC 2160p50 nur in Firefox | Handy und TV-Box (Kammstreifen, Bildverluste) |
| A-14 | hält am Emulator (x86) | MP2, AC-3 5.1 und E-AC-3 5.1 spielen über den FFmpeg-Decoder auf beiden Emulatoren; Media3 leitet `audio/mpeg-L2` an `mp3`, ein eigener `mp2` ist nicht nötig. Zusatz 1,19 bis 1,42 MB je Prozessorart (arm64-v8a 1,25 MiB) | Bau und Wiedergabe am Gerät (ARM) |
| A-15 | hält an künstlichen Strömen | 100 % Treffer gegen `ffprobe` an 10 Quellen (H.264, HEVC, MPEG-2, mit und ohne RAI, offene Gruppen), 0 falsche; Empfangsweg 4,8 bis 9,4 GB/s auf einem Kern | Marcos echte Ströme (Mitschnitte) |
| A-16 | hält an künstlicher HLS-Quelle | 30 min an zwei Ketten (Segmente 2 bis 3 s und 4 s): kein Bruch, 0 Zählerfehler; Start zwei Segmente vor dem Ende | echte HLS-Quellen; AES-128 und Wahl der Variante |
| A-17 | hält auf Loopback | 5 Wechsel je Sekunde, 60 s, je 300 Abrufe, 0 Fehler; erstes Byte Median: HTTP/2 0,44 ms, HTTP/1.1 0,59 ms, HTTP/1.1 mit TLS je Abruf 2,07 ms. Bei HTTP/2 kommen vom abgebrochenen Abruf mehr Bytes nach (85 KB gegen 16 KB) | WLAN und Geräte |
| A-18 | hält am Arbeitsrechner | Abschnitt 4.3: HTTPS über Caddy im Host-Netz, Server und Updater nur auf `127.0.0.1`, Update 1.44.1 auf 1.45.1 behält den Zusatz | Lauf auf dev, Prüfung von einem zweiten Gerät, echte Ports, Multicast |
| A-19 | nicht gemessen | braucht den echten Zugang und Marcos Wort | Marcos Wort, Zugang |
| A-20 | nicht messbar | kein Zugang | Zugang |
| A-21 | hält für CPU und Ringe, RSS liegt darüber | 18 warme Sender: 14,1 % eines Kerns (0,8 % je Sender, Schätzung war unter 2 %); 6 Zuschauer dazu 3,4 Prozentpunkte. Ringe zusammen 166 MB. RSS bis 386 MB (Erwartung `04` Abschnitt 9: unter 300 MB), weil jeder Ring mit 16 MB beginnt (Befund K-5) | – |
| A-22 | hält mit Auflagen | Abschnitt 6 | Jurist für drei Fragen |
| A-23 | hält auf dem Papier nicht (Videoverkehr), Pufferung offen | Abschnitt 7 | Messung über die öffentliche Adresse; Entscheid |
| A-24 | nicht messbar | kein Multicast aus dem Netz. Am Wegwerf-Server spielen UDP- und RTP-Multicast über `lo` | Multicast auf dev, 12 Gruppen über 10 Minuten |
| A-25 | nicht messbar | kein Verstärker | TV-Box mit Verstärker |
| A-26 | nicht messbar | keine echten Listen. Die Erkennung steht: zwei Programme, 192-Byte-Pakete und verschlüsselte Pakete stellt der Wegwerf-Server auf «gestört» mit fester Ursache | Erhebung über Marcos Listen |
| A-27 | nicht messbar | wie A-24 | Multicast auf dev |
| A-28 | hält am Leser, mit einer Ausnahme; Trefferquote nicht messbar | Abschnitt 5 | echte XMLTV-Dateien und Listen |

## 3. Server

Alle Werte auf Loopback, 5. Dezember 2026, Einzelheiten in `spike/k30/RESULTS-relay.md` (Zweig
`claude/k30-stufe-0-messung`).

| Messung | Ziel | Wert |
|---|---|---|
| Abruf bis erstes Byte, warmer Sender (NA-030) | unter 10 ms | Median 0,026 bis 0,050 ms, Maximum 0,20 ms (15 Sender, je 100 Abrufe) |
| Vollbild-Erkennung (A-15) | 100 % | 100 % an 10 Quellen |
| Schub bei 500 ms | Bild und Ton enthalten | Median 0,4 bis 2,3 MB, Maximum 2,6 MB; HEVC 2160p bis 3,0 MB; 20 Mbit/s mit 8 s Vollbildabstand bis 20 MB (bei 100 Mbit/s rund 1 s Übertragung) |
| Ringgrösse (R-12) | höchstens 16 MB, bei langem Vollbildabstand bis 48 MB | 1,5 bis 6,0 MB; 20 Mbit/s mit 8 s: 38,9 MB |
| CPU je empfangenem Sender (NA-013) | unter 2 % eines Kerns | 0,8 % |
| CPU je Zuschauer | – | 0,6 % eines Kerns bei rund 10 Mbit/s |
| Wiederverbindung (NA-007) | 3 s | 0,45 s vom Wiedereinsetzen der Quelle bis zum ersten Byte am Server; das Ziel meint das laufende Bild am Gerät, das ist offen |
| Ersatzquelle (AK-1-8) | höchstens 5 s | 4,65 s vom Ausbleiben bis zum ersten Byte der Ersatzquelle am Server; das Ziel meint das Bild am Gerät. Mit 0,35 s Reserve ist es nicht belegt |
| Antwort endet nach Ausbleiben der Quelle | 2 s | 2,03 s |
| Langsamer Zuschauer (halbe Bitrate) | Bruch, dann warm | Bruch nach rund 16 s, neuer Abruf warm, erstes Byte nach 0,2 ms |
| VLC spielt den Strom | erstes Bild | an allen 15 geprüften Sendern |

Ein Fehler des ersten Laufs ist behoben und gehört in den Bau: Die Ringgrösse darf nicht aus den
Vollbildern im Ring berechnet werden. Bei 20 Mbit/s und 8 s Vollbildabstand lagen nie drei Vollbilder im
Ring, er blieb zu klein, und ein Abruf wurde kalt (1158 ms). Der Wegwerf-Server führt dafür eine eigene
Liste der letzten Vollbilder.

VLC meldet an jedem Sender einen Zählersprung auf PID 0 und der PMT-PID, weil der Server PAT und PMT vor
den Schub setzt. Es spielt weiter (Befund K-7).

## 4. Geräteketten

### 4.1 Apps (Media3, nur Emulator)

Einzelheiten in `spike/k30/android/RESULTS-android.md` (Zweig `claude/k30-stufe-0-android`).

| Messung | Handy-Emulator | TV-Emulator |
|---|---|---|
| Warmer Wechsel t3, Median / p90 / Maximum, `setMediaSource` | 194 / 235 / 286 ms (n = 66) | 169 / 198 / 223 ms |
| Warmer Wechsel t3, Wiedergabeliste | 191 / 242 / 303 ms | 170 / 197 / 225 ms |
| Ton nach Bild (t4 − t3), Median | 43 bis 92 ms, über beide Emulatoren zusammen | siehe links |
| Bruch mit warmem Ring bis Bild | 175 / 211 / 214 ms | 168 / 187 / 202 ms |
| Bruch durch neue PMT bis Bild | 430 / 516 / 1090 ms | nicht gemessen |
| Wächter | 15,0 bis 15,5 s nach dem letzten Byte; Bild 174 ms nach dem ersten Byte | nicht gemessen |
| 30 Minuten, Zielvorrat 1,0 s | Vorrat Median 1065 ms, 0 Unterbrechungen | nicht gemessen |

- Ohne den FFmpeg-Zusatz sind MP2 und E-AC-3 stumm; AC-3 fällt auf die AAC-Spur zurück, wo es eine gibt.
- Das Netz des Emulators über `10.0.2.2` verzögert jedes erste Byte um rund 500 ms. Alle Werte laufen
  deshalb über `adb reverse`. An Geräten gibt es das nicht.
- Nach einem Bruch kann Media3 mit `ERROR_CODE_PARSING_CONTAINER_MALFORMED` enden, wenn die Antwort nach
  PAT und PMT schon wieder endet. Für den Bau: Ein Fehler des Spielers nach einem Bruch gehört in dieselbe
  Wiederholung mit Abständen wie ein Netzfehler. Am Wegwerf-Aufbau liefen ohne das über 10 000 Abrufe in
  drei Minuten.
- Nicht erklärt: In einem Lauf zeigte der TV-Emulator nach MPEG-2 (Software-Decoder) auf den folgenden
  Sendern kein Bild mehr (`setOutputSurface … BAD_INDEX`), der Ton lief. In den Wiederholungen (zwei
  Senderpaare, dazu 360 Wechsel durch alle sechs Sender) trat es nicht mehr auf. Am Gerät beobachten.

### 4.2 Browser

Nur Chromium 156 und Firefox 157 auf dem Rechner, ohne Fenster, über HTTP/1.1 auf Loopback. Kein Safari,
kein Edge, kein Handy-Browser. «Ton» heisst hier: Pegel an einem `AnalyserNode` plus `outputLatency`; ob
etwas aus einem Lautsprecher kam, ist nicht geprüft. Einzelheiten in `spike/k30/web/RESULTS-web.md` (Zweig
`claude/k30-stufe-0-web`).

Warmer Wechsel, 30 Wechsel je Sender, Zeiten in ms ab dem Aufruf (Median / p90 / Maximum):

| Sender | Chromium, dieselbe `SourceBuffer` | Chromium, neue `MediaSource` | Firefox, dieselbe `SourceBuffer` | Firefox, neue `MediaSource` |
|---|---|---|---|---|
| H.264 1080p50, AAC über MSE: t3 | 28 / 43 / 52 | 28 / 165 / 1894 | 83 / 110 / 117 | 38 / 50 / 57 |
| H.264 1080i25, MP2 über WASM: t3 | 34 / 51 / 57 | 39 / 57 / 182 | 49 / 62 / 69 | 53 / 59 / 71 |
| H.264 1080i25, MP2 über WASM: t4 − t3 | 120 / 134 / 138 | 117 / 131 / 137 | 68 / 78 / 80 | 68 / 75 / 79 |
| H.264 1080p50, AC-3 2.0 / AC-3 5.1 / E-AC-3 5.1 über WASM: t4 − t3, nur Median (Nachtrag) | 101 / 95 / 98 | nicht gemessen | 69 / 66 / 63 | nicht gemessen |
| H.264 720p50, offene Bildgruppen: gezeigt | 20 von 30 | 18 von 30 | 30 von 30 | 30 von 30 |
| HEVC 2160p50: t3 | kein Bild | kein Bild | 92 / 110 / 122 | 88 / 104 / 121 |
| MPEG-2 576i25 | kein Bild | kein Bild | kein Bild | kein Bild |

| Messung | Chromium | Firefox |
|---|---|---|
| Senderbalken nach dem Aufruf (Ziel NA-029: unter 50 ms); Median über beide Browser 8 bis 14 ms | höchstens 25 ms | höchstens 72 ms, über dem Ziel |
| Kalter Start t3, Vollbildabstand 1 s / 0,48 s / 8 s | 653 / 197 / 4597 ms | 660 / 184 / 4555 ms |
| Bruch mit warmem Ring bis Bild, Median / p90 / Maximum | 23 / 36 / 57 ms | 60 / 75 / 76 ms |
| Quellenwechsel bis Bild (kalt) | 548 ms | 1119 ms |
| 30 Minuten, Zielvorrat 1,0 s, MP2 über WASM | Vorrat 0,90 bis 1,05 s, 0 Unterbrechungen, 0 von 45 038 Bildern verloren | Vorrat bleibt bei 0,68 s, Tempo im Mittel 0,971, 0 Unterbrechungen |
| Gleichlauf Ton zu Bild über 30 Minuten (Ziel unter 40 ms) | Median 8 ms, höchstens 27 ms, 0 Neuausrichtungen | Median 134 ms, höchstens 275 ms, 81 Neuausrichtungen |
| Gleichlauf mit AC-3 5.1 über 30 Minuten (Nachtrag) | Median 8 ms, höchstens 23 ms, 0 Neuausrichtungen | Median 119 ms, höchstens 257 ms, 15 Neuausrichtungen |
| Gleichlauf mit E-AC-3 5.1 über 10 Minuten (Nachtrag) | Median 8 ms, höchstens 22 ms, 0 Neuausrichtungen | Median 14 ms, höchstens 27 ms, 0 Neuausrichtungen |
| Kalter Tonstart ohne Schub, t4 − t3, kleinster bis grösster Wert aus je 10 Starts an AC-3 2.0, AC-3 5.1 und E-AC-3 5.1 (Nachtrag) | 1,0 bis 5,1 s; mit Korrektur der Seite 171 bis 264 ms | 104 bis 1839 ms; mit Korrektur 109 bis 1762 ms |
| Kalter Tonstart ohne Schub, MP2, 10 Starts (Nachtrag) | Ton nur in 2 von 10 Starts binnen 10 s; mit Korrektur 10 von 10, 160 bis 307 ms | 1269 bis 3328 ms bei 4 bis 13 Unterbrechungen je Start; mit Korrektur 188 bis 1383 ms bei 0 bis 14 Unterbrechungen |
| 10 Minuten, Ton über MSE (AAC) | nicht gemessen | Vorrat 0,87 bis 1,10 s, 0 Unterbrechungen, 3,2 % der Bilder verworfen |

- **Umpacker:** mpegts.js fällt weg (A-08). Der eigene Umpacker trägt H.264 und HEVC, AAC nach fMP4 und
  MP2 als Rohframes an den WASM-Decoder.
- **Offene Bildgruppen in Chromium:** In rund einem Drittel der Starts endet der Decoder mit
  `PIPELINE_ERROR_DECODE` am ersten P-Bild nach dem Startbild und zeigt bis zum nächsten Vollbild nichts.
  Führende Bilder behalten oder Lücken in `frame_num` erlauben half in Stichproben nicht verlässlich.
  Firefox ist nicht betroffen, `ffmpeg` dekodiert dieselben Fragmente ohne Fehler (Befund K-21).
- **Gleichlauf in Firefox mit WASM-Ton:** hält in vier von fünf Läufen nicht (MP2 über 30 min, AC-3 5.1
  über 30 min und über 3 min, AC-3 2.0 über 3 min); mit E-AC-3 5.1 hielt er über 10 min. Je Format gibt es nur einen
  oder zwei Läufe; ob das Format eine Rolle spielt, ist offen. In den verfehlten Läufen läuft der Ton gleichmässig
  weg und wird regelmässig neu ausgerichtet (bei AC-3 2.0 rund alle 20 s), und das Bildtempo liegt meist
  über 1,02 (Befund K-23). Die Ursache ist nicht nachgewiesen. Vermutet wird ein anderer Zeitbezug von
  `requestVideoFrameCallback` und `getOutputTimestamp` als in Chromium, also ein Fehler der Wegwerf-Seite
  und keiner der Kette. Das ist zu klären, bevor daraus eine Frage zu LTV-007 wird (Abschnitt 10).
- **Kalter Tonstart (berichtigt am 6. Dezember):** Die 3,3 s vom 5. Dezember (MP2, Chromium, am
  Wegwerf-Server) gehen vermutlich auf einen Fehler der Wegwerf-Seite zurück: Sie zählte die Bildstelle
  weiter, während das Bild wegen eines leeren Vorrats stand, und verwarf allen Ton dahinter. Belegt ist
  das an einer Ersatzquelle ohne Schub (Start am nächsten Vollbild, zufälliger Zeitpunkt, 10 Starts je
  Sender, 10 s Verweilzeit, t4 ist der Zeitpunkt, zu dem das erste Tonstück fällig ist), nicht am
  Wegwerf-Server selbst. Ohne Korrektur bekommt MP2 dort in Chromium in 8 von 10 Starts keinen Ton, und
  AC-3 und E-AC-3 kommen 1,0 bis 5,1 s nach dem Bild. Mit Korrektur kommt der Ton in Chromium an allen
  vier Sendern, 160 bis 307 ms nach dem Bild; das Ziel 0,2 s ist im Median an zwei von vier Sendern
  erreicht, an den zwei anderen knapp verfehlt. Das Weiterzählen ist damit die Hauptursache an dieser
  Seite, nicht die einzige: Ein Start ohne Unterbrechung brauchte trotzdem 1,4 s bis zum Ton. Vorbehalt:
  Mit der Korrektur setzt der Ton vermutlich ein, während das Bild noch steht (in 79 von 80 kalten Starts
  in Chromium gibt es genau eine Unterbrechung); ob danach neu ausgerichtet wird, ist nicht gemessen. In
  Firefox ändert die Korrektur mit AC-3 und E-AC-3 wenig (einzelne Starts bis 1,8 s); mit MP2 sinkt der
  Median von über 1,5 auf 0,2 s, einzelne Starts brauchen weiter bis 1,4 s, und es bleiben bis zu
  14 Unterbrechungen je Start. Die Ursache in Firefox ist nicht geklärt (Befund K-22).
- **AC-3 und E-AC-3 über WASM (Nachtrag vom 6. Dezember):** Keine der neun fertigen Varianten von
  libav.js 6.11.9 enthält die Decoder `ac3`, `eac3` oder `mp2`. Deshalb ein eigener Bau aus FFmpeg 6.0.1
  mit emsdk 7.0.3: nur die Decoder `ac3` und `eac3` (dazu der mitgezogene AC-3-Parser), LGPL 2.1 oder
  später, als eigene Datei `ac3dec.wasm` von 387 KiB (gepackt 176 KiB) mit einer Hülle von 12 kB; nichts
  ist eingebettet. Der Decoder mischt 5.1 selbst auf Stereo ab. Gegen natives FFmpeg 6.1.1 (derselbe
  Decoder in anderer Fassung): gleiche Zahl der Proben, SNR 141 bis 143 dB. Das Modul belegt 24 MB
  Arbeitsspeicher, davon rund 17 MB nullgefüllte statische Daten; ein Kürzen wäre Arbeit für das
  Produkt. Laden am selben Rechner im Median 6 bis 14 ms, in 58 von 60 Starts vor dem ersten Bild; über
  ein echtes Netz nicht gemessen. Rechenzeit: allein 0,7 bis 1,4 ms je Sekunde Ton, im Lauf je Aufruf
  gemessen rund 10 ms (5.1). Der Abstand ist nicht erklärt: Die Körnung der Uhr im Worker (0,1 ms in
  Chromium, 1 ms in Firefox) deckt in Chromium höchstens rund 3 ms je Sekunde. Die 6 ms von MP2 sind im
  Lauf gemessen, aber je PES und damit nicht gleichartig. Am Handy nicht gemessen.
- **Tonformate über MSE:** `mp4a.40.2` in beiden ja; `ac-3`, `ec-3`, `mp4a.6B`, `mp4a.69` in beiden nein;
  `audio/mpeg` nur Chromium, `audio/mp4; codecs="mp3"` nur Firefox.
- **Nicht gemessen:** vier Stunden, Zielvorrat 0,5 und 1,5 s, HTTPS und HTTP/2 im Browser, sichtbarer
  Browser mit Tonausgabe, Hörprobe bei 2 % Tempo, Kammstreifen bei Zeilensprung.

### 4.3 Host-Netz (A-18)

Nur am Arbeitsrechner, nicht auf dev: dev hat keinen Update-Kanal, ein Update lässt sich dort nicht
durchspielen. Kein zweites Gerät, kein Multicast. Einzelheiten in `spike/k30/RESULTS-hostnet.md`.

| Prüfung | Ergebnis |
|---|---|
| Compose nimmt `network_mode: host` mit `ports: !reset []`, `depends_on` und tmpfs an | ja, geprüft nur mit Compose v5.8.1. `!reset` braucht nach der Dokumentation Compose 2.24 (nicht geprüft). Ohne `!reset` verwirft die Engine die Ports mit einer Warnung |
| Lauschadressen | Server und Updater nur `127.0.0.1`; Caddy auf allen Karten |
| HTTPS über Caddy (interne CA) | App und `healthz` antworten über HTTP/2 |
| Server-Port und Updater-Port auf der Heimnetz-Adresse | keine Verbindung (geprüft vom Rechner selbst) |
| Gefälschtes `X-Forwarded-For` mit Proxy `127.0.0.1/32` | wirkt nicht: 10-mal 401, dann 429 je echter Adresse |
| Server erreicht den Updater über `127.0.0.1` | ja |
| Update 1.44.1 auf 1.45.1 mit aktivem Zusatz | läuft in 11 s durch; danach Server weiter im Host-Netz auf `127.0.0.1`, alle Compose-Dateien weiter in der Liste, Updater weiter nur auf `127.0.0.1` |
| Was der Updater mit den Dateien tut | ersetzt `compose.yaml` und `compose.updater.yaml` mit Sicherung; den Zusatz und die Caddy-Datei lässt er unverändert |

OPFS folgt aus HTTPS und wird je Browser gemessen (A-12).

## 5. Programmdaten (A-28)

Nur künstliche XMLTV-Dateien, Abruf lokal. Einzelheiten in `spike/k30/RESULTS-epg.md`.

| Fall | geliefert | entpackt | Durchgänge | Zeit | Spitze RSS |
|---|---|---|---|---|---|
| 300 Sender × 7 Tage, gzip | 10,6 MB | 66 MB | 1 | 1,8 s | 27 MB |
| 2000 × 7, gzip | 72 MB | 448 MB | 1 | 10,4 s | 37 MB |
| 2700 × 7, gzip (grösste unter 100 MB), Senderliste mit 1000 Einträgen | 98 MB | 605 MB | 1 | 13,3 s | 36 MB |
| dieselbe Datei, Senderliste mit 8000 Einträgen (alle 2700 Programmsender zugeordnet) | 98 MB | 605 MB | 1 | 15,5 s | 49 MB |
| 4000 × 7, unverpackt, Sender und Sendungen abwechselnd | 895 MB | 895 MB | 2 | 29,8 s | 37 MB |
| kaputte Einträge, darunter eine Beschreibung von 18,3 MB | 11 MB | 133 MB | 1 | 2,1 s | **152,5 MB** |

- **Unter 60 s: hält am Leser** (höchstens 29,8 s). Der Abruf über das Netz fehlt; 100 MB bei 20 Mbit/s
  kosten rund 40 s dazu.
- **Unter 150 MB: hält für gewöhnliche Dateien** (27 bis 49 MB), **hält nicht** bei einem übergrossen
  Element: `encoding/xml` liest jedes Element ganz ein, bevor der Leser kürzen kann.
- **Dateien ohne vorangestellte Senderliste: hält**, mit einem zweiten Durchgang und doppelter Zeit.
- **Trefferquote der Stufen 1 und 2: nicht messbar** ohne echte Listen. An den künstlichen Listen gab es
  keine falsche Zuordnung.
- Abgeschnittene Datei: Abbruch, die alten Daten bleiben. BOM und ISO-8859-1 werden richtig gelesen.

## 6. Lizenz des Ton-Zusatzes (A-22)

Prüfung am Lizenztext und an der Checkliste von FFmpeg, kein Messwert, keine Rechtsberatung.

**Hält mit Auflagen:**

- FFmpeg ohne `--enable-gpl`, `--enable-nonfree` und `--enable-version3` bauen; dynamisch binden (in den
  Apps als eigene `.so`, im Web als eigene, austauschbare WASM-Datei).
- Fassung, SHA-256, Bauskript und `configure`-Zeile ins Repo; das Quellarchiv zu jedem Release legen.
- Lizenzhinweis mit dem Text der LGPL 2.1 in der App und in der Web-App; Hinweis mit Link zur Quelle auf
  der Download- und der Store-Seite. Die APK auch ausserhalb des Play Store anbieten.
- LGPL 2.1 «oder später» verträgt sich mit AGPL-3.0 über den Umweg GPLv3 (LGPL 2.1 Abschnitt 3,
  AGPL-3.0 Abschnitt 13).
- Im Web: das WASM-Modul nicht in ein Bündel verschmelzen, Lizenzkopfzeilen behalten, `sources/` von
  libav.js mitliefern. In den Apps: R8 und ProGuard dürfen die Namen der `.so` und der JNI-Schnittstelle
  nicht verschleiern; Hinweis auch im Dialog «Über».
- Prüfung in der CI vor jedem Release: `avcodec_license()` meldet LGPL 2.1 oder später, und der Bau
  schlägt fehl, wenn ein GPL-Schalter gesetzt ist.
- libav.js (Fassung 6.11.9.0.2 vom 16. November 2026) hat Bausteine für `ac3`, `mp2`, `mp3` und den
  TS-Leser, aber **keinen für `eac3`**: Den braucht es als eigenen Baustein. Nachtrag vom 6. Dezember:
  Der Wegwerf-Bau für AC-3 und E-AC-3 nutzt FFmpeg 6.0.1 direkt, ohne libav.js; mitzuliefern wären
  dann der Quellstand von FFmpeg und das Bauskript statt `sources/` von libav.js.

**Kann nur ein Jurist klären (drei Fragen):** ob eine von Google signierte APK die Austauschbarkeit nach
LGPL 2.1 Abschnitt 6b erfüllt; der Patentstand von E-AC-3 und von MP2 (für E-AC-3 soll das letzte
US-Patent am 30. Januar 2026 ausgelaufen sein, belegt nur aus zweiter Hand; ein Forenbeitrag nennt fünf
US-Patente als noch in Kraft; die Lage ausserhalb der USA ist nicht geprüft); und ob die APK als ein
Gesamtwerk unter AGPL-3.0 zählt.

## 7. Vorgeschalteter Inhaltsverteiler (A-23)

Gelesen, nicht gemessen: Bedingungen und Dokumentation von Cloudflare, Stand 5. Dezember 2026.

- **«Erlaubt Videoverkehr»: hält auf dem Papier nicht.** Die Bedingungen für den Verteiler (Free, Pro,
  Business; Stand 28. September 2026) erlauben Video nur über die eigenen Dienste des Anbieters oder mit
  einem Enterprise-Vertrag. `Cache-Control: no-store` ändert daran nichts. Als Folge nennt der Anbieter
  eine E-Mail und danach Einschränkung oder Umleitung. Wie streng er das durchsetzt, ist nicht belegt.
- **«Puffert nicht»: hält auf dem Papier für den Proxy.** Durchreichen ist die Vorgabe. Offen: Seit
  Januar 2026 darf der Proxy den Anfang einer Antwort prüfen; das träfe den Schub. Zu messen.
- **Tunnel des Anbieters:** puffert nach der Dokumentation, ausser bei `text/event-stream`. Dieselbe
  Klausel gilt. Kein Ausweg.
- **Dauer:** keine dokumentierte Höchstdauer einer Antwort; Abbrüche bei Wartung des Anbieters sind
  möglich. Die Bruchregel fängt das ab.

Damit greift der Rückfall aus `14` (A-23): ein eigener Name ohne Proxy für Live-TV. Er macht die Adresse
des Anschlusses sichtbar, braucht ein eigenes Zertifikat und im Heimnetz ohne NAT-Loopback einen Eintrag
im eigenen DNS. Das ist ein Entscheid für Marco (Abschnitt 10).

## 8. Befunde gegen das Konzept

Gemeldet, nicht eingearbeitet. Das Konzept ist bestätigt; jede Änderung braucht Marcos Wort oder ist eine
technische Vorgabe nach `02` Abschnitt 4.2, die mit dem Abschluss der Stufe 0 festgelegt wird.

| Nr. | Befund | Betrifft | Vorschlag |
|---|---|---|---|
| K-1 | «Neuer Abruf nach einem Bruch wie ein warmer Sender» gilt nur, wenn der Inhalt gleich bleibt (langsamer Zuschauer). Nach neuer PMT, Quellenwechsel und Ersatzquelle liegt kein gültiges Vollbild im Ring; der Abruf wartet wie ein kalter Start (am Server 0,4 s nach neuer PMT, 0,67 s nach Quellenwechsel, 2,6 s bei der Ersatzquelle; bei 8 s Vollbildabstand bis 8 s) | `14` 1.1 (R-02), A-04 | Ziel teilen: «warm» für Brüche ohne neuen Inhalt, «ein Vollbildabstand» für die anderen |
| K-2 | `503 live_source_down` nach 5 Minuten geht nicht mehr, wenn der Kopf der Antwort mit 200 schon gesendet ist (kalter Start, gestörter Sender) | `12` 2, `05` 4 | Antwort beenden; das Gerät erfährt den Zustand aus dem nächsten Abruf, der sofort 503 bekommt |
| K-3 | 2 s ohne Nutzpaket stört jede HLS-Kette mit Segmenten ab 2 s, weil Daten nur einmal je Zieldauer kommen | `12` 2, `04` 4 | für HLS-Ketten eine eigene Grenze; der Wegwerf-Server nimmt 1,5 Zieldauern plus 2 s |
| K-4 | Startfrist 5 s ist kürzer als lange Vollbildabstände, mit denen R-12 rechnet (im Test 8 s); ein kalter Start scheiterte einmal daran | `04` 4, `05` 4 | Frist mindestens ein Vollbildabstand plus Verbindungszeit |
| K-5 | Die Grösse des ersten Ringblocks ist nicht festgelegt. Mit 16 MB je Sender liegt der RSS über der Summe der Ringe (386 MB bei 18 Sendern) | R-12, `04` 9 | kleinerer Startblock oder Speicher nach dem Umstellen freigeben; Obergrenze in `04` 9 anpassen |
| K-6 | Media3 liefert aus dem TS-Leser keine Bildrate (`Format.frameRate = -1`). Die Regel «Decoder behalten bei gleicher Bildrate» lässt sich im Gerät nicht prüfen; Media3 behält den Decoder auch zwischen 50p und 25i | `06` 2 | Bildrate aus der Prüfung des Servers in die Senderliste geben |
| K-7 | PAT und PMT vor dem Schub ergeben einen Zählersprung auf PID 0 und der PMT-PID; VLC meldet ihn und spielt weiter | `04` 3 | Zähler der vorangestellten Pakete an den Ring anpassen oder so belassen und in `04` nennen |
| K-8 | Nach dem Wechsel auf einen Sender mit langem Vollbildabstand ist der Vorrat bis 8 s gross. Mit höchstens 2 % Tempo dauert der Abbau auf 1 s rund 6 Minuten | `05` 5, `06` 1.3 | Grenze nennen, ab der das Gerät springt statt regelt |
| K-9 | Eine XMLTV-Datei ganz ohne `<channel>` ergibt kein Programm und leert beim Ersetzen das vorhandene, ohne Fehler | `08` | als Fehler behandeln oder die Kennungen aus `programme channel` nehmen |
| K-10 | `epg_programmes` hat eine Zeile je Sprache, aber keine Kennung der Sendung; `GET /live/programmes/{id}` braucht eine | `10` | Spalte ergänzen |
| K-11 | `08` rechnet `tvg-shift` beim Speichern je Sender der Liste ein, `10` speichert je Sender der Programmquelle. Zwei Sender mit verschiedener Verschiebung am selben Programmsender gehen nicht | `08`, `10` | beim Ausliefern verschieben |
| K-12 | Die Kürzung der Texte begrenzt den Speicher nicht (Abschnitt 5) | `08` | Grenze je Element im Bytestrom vor dem Leser |
| K-13 | 100 MB gepackt und 1 GB entpackt passen nur bei einem Packverhältnis von rund 10:1 zusammen; die künstlichen Dateien packen 6,2:1, die 100 MB greifen dort bei rund 2700 Sendern × 7 Tagen. Für unverpackte Dateien ist offen, welche Grenze gilt | `08` | an echten Dateien messen, dann festlegen |
| K-14 | Offen ist, ob «mehrere Treffer» vor oder nach dem Filter nach Land sperrt; und wie der Leser erkennt, dass die Senderliste nicht voransteht. Kaputte einzelne Einträge sind nicht geregelt | `08` | festlegen |
| K-15 | Videoverkehr über den Proxy des Inhaltsverteilers ist nach dessen Bedingungen nicht erlaubt (Abschnitt 7) | `07`, `11`, A-23 | eigener Name ohne Proxy als Regel, nicht als Rückfall |
| K-16 | Reihenfolge der Compose-Dateien: Anleitung und `compose.updater.yaml` verlangen den Updater-Zusatz als letzte Datei. Der Host-Netz-Zusatz muss danach kommen, sonst gilt `SLOUCHCAT_UPDATER_URL` mit dem Containernamen, den ein Server im Host-Netz nicht auflöst | `11` S-51, `07` 6.1 | Reihenfolge in Anleitung und Assistent nennen |
| K-17 | Das Ziel von Caddy steht in der `Caddyfile`, nicht in der Compose-Datei. Der Zusatz braucht eine zweite Caddy-Datei oder einen Platzhalter in der offiziellen. Die `Caddyfile` steht nicht im Manifest des Updaters: Er lässt sie in Ruhe, liefert aber auch keine Korrektur aus | `11` S-51, `15` 5 | Platzhalter für das Ziel in der offiziellen `Caddyfile`; Datei ins Manifest |
| K-18 | Caddy im Host-Netz: Die Admin-Schnittstelle liegt ohne Anmeldung auf dem Loopback des Hosts (`localhost:2019`), und Caddy lauscht auf allen Karten, auch in einem IPTV-VLAN. «Der Server hört nie im IPTV-VLAN» gilt nur für den Server | `07` 6.1, `11` S-51 | `admin off` und `default_bind` auf die Heimnetz-Adresse im Zusatz |
| K-19 | Der Updater ist im Zusatz für jeden Prozess des Hosts über `127.0.0.1` erreichbar; geschützt ist er nur durch das Token (Datei 0600). Passt zu S-51, steht dort aber nicht | `11` S-51 | in die Begründung aufnehmen |
| K-20 | «Eine `MediaSource` je Besuch» und «die `SourceBuffer` bleibt» gehen in Chromium nur, solange jeder Sender dieselben Spuren an MSE gibt. Wechselt der Ton zwischen MSE (AAC) und WASM (MP2, AC-3), verweigert Chromium `addSourceBuffer` nach dem ersten Anhängen. Dazu: `currentTime` erst setzen, wenn jede `SourceBuffer` Daten des neuen Senders hat, sonst hängt Chromium | `06` 3 (R-10), A-06 | neue `MediaSource` beim Wechsel der Spurmenge, oder immer eine Tonspur in MSE führen |
| K-21 | «Führende Bilder verwerfen» genügt in Chromium für H.264 mit offenen Bildgruppen nicht: rund ein Drittel der Starts endet mit einem Dekodierfehler bis zum nächsten Vollbild | `06` 3 (Umpacker), R-04 | an echten Sendern nachmessen; für den Browser am nächsten IDR-Bild starten oder den Fehler als «warten auf das nächste Vollbild» behandeln |
| K-22 | «Der Ton führt, das Bild folgt» und «erstes Bild sofort» vertragen sich beim kalten Start mit WASM-Ton nicht ohne Weiteres. Berichtigt am 6. Dezember: Die 3,3 s in Chromium gehen vermutlich auf einen Fehler der Wegwerf-Seite zurück (die Bildstelle zählte weiter, während das Bild stand); belegt an einer Ersatzquelle, am Wegwerf-Server nicht nachgemessen. Mit der Korrektur kommt der Ton dort ohne Schub in Chromium 0,16 bis 0,31 s nach dem Bild (Ziel NA-002: 0,2 s), in Firefox in einzelnen Starts erst nach bis zu 1,8 s (Ursache ungeklärt) | `06` 3.1, `05` 3, NA-002 | Regel prüfen und aufnehmen: Die Bildstelle zählt nicht weiter, während das Bild steht; dazu festlegen, ob der Ton dann mit dem Bild wartet oder vorausläuft und das Bild aufholt (am Aufbau nicht gemessen). Ziel für den kalten Start mit WASM-Ton eigens nennen, sobald Firefox geklärt ist |
| K-23 | Zieltempo 0,98 bis 1,02 und «um höchstens weitere 2 % verstellt» ergeben für das Bild zusammen 0,96 bis 1,04, mehr als die Grenze aus R-01. Firefox sank im Dauerlauf bis 0,964 (Mittel 0,971) | `06` 3.1, R-01 | Gesamtgrenze für das Bildtempo nennen |
| K-24 | `mpg123-decoder` bettet sein WASM in den JavaScript-Code ein; der enthaltene mpg123 steht unter LGPL 2.1. Die Auflage «eigene, austauschbare WASM-Datei» (Abschnitt 6) erfüllt das Paket so nicht | A-22, `06` 3 | eigener Bau des Decoders als eigene Datei; fertige Pakete nur für die Messung. Für AC-3 und E-AC-3 zeigt der eigene Bau vom 6. Dezember, dass das geht; für MP2 steht er aus |
| K-25 | «Der Updater ersetzt nur `compose.yaml`» stimmt nicht: Er ersetzt auch `compose.updater.yaml` (beide mit Sicherung). Der Host-Netz-Zusatz bleibt, wie verlangt | `07` 6.1 | Satz berichtigen |

## 9. Stand gegen die Abnahme der Stufe 0

| Kriterium | Stand |
|---|---|
| AK-0-1 Tabelle je Quelle | offen: keine Quelle genannt. Das Werkzeug für die Erhebung steht (`survey.sh`) |
| AK-0-2 VLC an fünf Sendern je Quellenart und an jedem Gerät | offen. VLC spielt den Strom des Wegwerf-Servers; Zeiten gegen VLC sind nicht gemessen |
| AK-0-3 Wegwerf-Aufbau an allen Geräten, vier Stunden | offen. Gemessen an Emulatoren und Browsern des Rechners, längster Lauf 30 Minuten |
| AK-0-4 jede Annahme mit Urteil | offen: Abschnitt 2. Die Zwischenurteile («teilweise», «nicht messbar», «am Emulator») werden im Abschlussbericht zu «hält» oder «hält nicht» |
| AK-0-5 Bericht und Freigabe der Ziele | dieser Zwischenbericht; der Vorschlag der endgültigen Ziele fehlt (unten), die Freigabe steht aus |
| AK-0-6 Wegwerf-Zweig nicht gemergt | erfüllt |

**Vorschlag der endgültigen Ziele (`14` Abschnitt 3.5): offen.** Ohne Werte an echten Sendern und Geräten
und ohne den Vergleich mit VLC lässt sich kein Ziel vorschlagen. Vorläufig: Am Aufbau spricht nichts gegen
den Zielvorrat 1,0 s und den Start 500 ms hinter dem Kopf; 250 ms reichen für den Ton nicht immer. Die
Zielvorräte 0,5 und 1,5 s sind nicht gemessen. Zur Karenz des Anbieters gibt es keine Messung (A-19).

Nicht gemessen und in keiner Annahme geführt: Import von 10 000 Einträgen (NA-005), Zeitstempel-Überlauf
nach 33 Bit. HLS mit AES-128 steht bei A-16 als offen. Der Host-Netz-Zusatz lief nicht auf dev, wie `07`
Abschnitt 6.1 es vorsieht, sondern am Arbeitsrechner (Abschnitt 4.3).

## 10. Was Marco liefern oder entscheiden muss

**Liefern, damit Stufe 0 abschliessen kann:**

1. Die Quellen: Senderlisten (M3U), den Xtream-Zugang, die Multicast-Gruppen des Anschlusses, die Adressen
   der Programmdaten. Zugangsdaten gehören nicht ins Repo und nicht in den Chat; ein Ort ausserhalb von
   Git genügt.
2. Die Geräte: TV-Box oder Fernseher mit Android TV und das Handy, beide mit eingeschaltetem Debugging;
   einen Rechner oder ein iPhone mit Safari.
3. Die Kameramessung gegen VLC an TV-Box und Handy (`14` Abschnitt 3.3) und den Lauf mit dem Verstärker
   (A-25).
4. Das Wort für A-19 (Verhalten des Anbieters bei schnellen Verbindungen), oder den Verzicht darauf.
5. Erledigt am 6. Dezember 2026: Marco hat emsdk (Emscripten) freigegeben; AC-3 und E-AC-3 über WASM
   sind gebaut und gemessen (A-09, Abschnitt 4.2).

**Entscheiden:**

1. A-23 und K-15: eigener Name ohne Proxy für Live-TV von unterwegs, oder Live-TV nur im Heimnetz und
   über VPN, bis das geklärt ist.
2. K-1: ob das Ziel «wie ein warmer Sender» für Brüche mit neuem Inhalt auf «ein Vollbildabstand»
   gelockert wird.
3. A-22: ob ein Jurist die drei offenen Fragen prüfen soll, bevor die Apps mit dem Zusatz in den Store
   gehen.
4. K-8, K-22 und K-23 berühren bestätigte Festlegungen (B-1: Tempo 0,98 bis 1,02; NA-002: Ton 0,2 s nach
   dem Bild): ob das Gerät bei grossem Vorrat springen darf statt zu regeln, welches Ziel für den kalten
   Tonstart mit WASM-Ton gilt, und welche Gesamtgrenze das Bildtempo im Browser hat. Zu K-22 seit dem
   Nachtrag: An der Ersatzquelle mit korrigierter Seite geht es in Chromium um 0,16 bis 0,31 s gegen
   das Ziel 0,2 s, nicht mehr um Sekunden; die Frage wartet auf die Klärung in Firefox.
5. Zurückgestellt, noch keine Frage: A-09 und LTV-007. Der Gleichlauf mit WASM-Ton hält in Firefox am
   Wegwerf-Aufbau nicht. Zuerst wird geklärt, ob die Wegwerf-Seite falsch misst; hält er danach immer
   noch nicht, geht die Frage zu LTV-007 an Marco (`14` Abschnitt 3.5). Dasselbe gilt für den kalten
   Tonstart in Firefox.
6. Die übrigen Befunde (K-2 bis K-7, K-9 bis K-14, K-16 bis K-21, K-24, K-25) sind technische Vorgaben;
   K-16 bis K-19 betreffen die Festlegung B-7 zum Host-Netz. Sie gehen mit dem Abschluss der Stufe 0 in
   eine Fassung 3 des Konzepts, wenn Marco nicht widerspricht.

Gebaut wird erst nach Marcos Freigabe der Ziele (LTV-019).
