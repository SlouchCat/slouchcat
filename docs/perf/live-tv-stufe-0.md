# Live-TV, Stufe 0: Zwischenbericht der Messung (Konzept 30)

Konzept `docs/planning/30-live-tv/`, Messplan `14-messung-test-abnahme.md` Abschnitt 3. Stand
5. Dezember 2026; Nachtrag vom 6. Dezember 2026 zu A-09 (AC-3 und E-AC-3 über WASM im Browser, kalter
Tonstart), nach Marcos Freigabe für emsdk. Zweiter Nachtrag vom 7. Dezember 2026 («Nachtrag 2») zu A-03
und A-09: Zielvorrat 0,5 und 1,5 s, Vierstundenläufe, kalter Tonstart am Wegwerf-Server und eigener
MP2-Decoder (Befund K-24), gemessen am 6. und 7. Dezember, weiter ohne echte Quellen und Geräte.
Stufe 0 ist mit diesem Stand am 8. Dezember 2026 auf Marcos Wort geschlossen (LTV-024).

> **Das ist ein Zwischenbericht, nicht der Abschluss der Stufe 0.** Gemessen wurde nur, was ohne Marcos
> Quellen und Geräte geht: künstliche Quellen auf einem Rechner, Browser auf diesem Rechner, zwei
> Android-Emulatoren. Keine echte Senderliste, kein Xtream-Zugang, kein Multicast aus dem Netz, keine
> TV-Box, kein Handy, kein Safari, kein iPhone, keine Kamera, kein Verstärker. Jede Zahl hier belegt die
> Logik der Kette, nicht ihr Verhalten an echten Sendern und Geräten. Die Abnahmekriterien AK-0-1 bis
> AK-0-5 sind **nicht** erfüllt (Abschnitt 9). Das Tor nach Stufe 0 (LTV-019) bleibt zu.

> **Abschluss vom 8. Dezember 2026 (LTV-024):** Marco hat Stufe 0 mit dem Stand dieses Berichts (zweiter
> Nachtrag vom 7. Dezember) geschlossen: «Ja, überspringen». AK-0-1 bis AK-0-5 bleiben unerfüllt und gelten
> damit als erlassen (Lesart des Koordinators). Die offenen Messungen wandern in die Abnahme von Stufe 1 (`14` Abschnitt 6, Stufe 1,
> «Aus Stufe 0 verschoben (LTV-024)»), die vorläufigen Ziele gelten weiter (als Bauziele, die dort endgültig
> bestätigt werden: Lesart des Koordinators), und die Befunde K-1 bis K-26 (Abschnitt 8) gehen in Fassung 3 des Konzepts. Der Satz oben
> «Das Tor nach Stufe 0 (LTV-019) bleibt zu» gilt damit nur bis zum 7. Dezember. Alle Messwerte dieses
> Berichts bleiben unverändert stehen; sie belegen weiter nur die Logik der Kette, nicht ihr Verhalten an
> echten Sendern und Geräten.

## 1. Aufbau

| | |
|---|---|
| Rechner | Intel Core i7-14700K, 28 Threads, 31 GiB RAM, Linux 7.0.0-44, Go 1.27.4, ffmpeg 6.1.1, VLC 3.0.20 |
| Quellen | Sechs künstliche Ströme von je 60 s, endlos geschleift (ffmpeg, Testbild und Testton): H.264 1080p50 mit AAC; H.264 1080i25 mit MP2; MPEG-2 576i25 mit MP2; H.264 720p50 mit offenen Bildgruppen, AC-3 5.1 und AAC; H.264 1080p50 mit 20 Mbit/s und 8 s Vollbildabstand; HEVC 2160p50 mit E-AC-3 5.1. Dazu Abarten: ohne `random_access_indicator`, mit DVB-Untertitel in der PMT, zwei Programme, 192-Byte-Pakete, verschlüsselte Pakete, UDP- und RTP-Multicast über `lo`, zwei HLS-Ketten. Für den Nachtrag zu A-09 drei weitere Ströme: H.264 1080p50 (Bildgruppen geschlossen, Vollbildabstand 1 s) mit AC-3 2.0, mit AC-3 5.1 und mit E-AC-3 5.1 |
| Wegwerf-Server | Go, `spike/k30/relay`: Ring je Sender, Vollbild-Liste, Schub ab dem Startbild, Bruchregel, 18 Sender |
| Apps | Wegwerf-App mit Media3 1.11.1 und FFmpeg-Tondecoder (FFmpeg 6.0.1, nur `mp3`, `ac3`, `eac3`); Emulatoren `sc_phone` (Android 16, x86_64) und `sc_tv` (Google TV, Android 14, x86), ohne Tonausgabe, Netz über `adb reverse` |
| Browser | Wegwerf-Seite `spike/k30/web`: `fetch` im Worker, eigener TS-Leser, eigener Umpacker nach fMP4, MSE im Hauptfaden, MP2 über WASM (`mpg123-decoder` 1.0.3), AC-3 und E-AC-3 über einen eigenen WASM-Bau aus FFmpeg 6.0.1 (emsdk 7.0.3, Nachtrag), seit Nachtrag 2 wahlweise ein eigener Bau `avdec` für MP2, AC-3 und E-AC-3 in einer Datei, WebAudio. Chromium 156 und Firefox 157 aus Playwright 1.64.1, ohne Fenster (headless), über HTTP/1.1 auf Loopback. Ton nur als Pegel hinter dem Element gemessen, nicht am Lautsprecher |
| Programmdaten | Wegwerf-Leser nach `08`, künstliche XMLTV-Dateien (300 bis 5000 Sender, 7 und 14 Tage), Abruf über `127.0.0.1` |
| Host-Netz | Wegwerf-Zusatz nach `11` S-51 auf dem Arbeitsrechner (Docker Engine 29.10.1, Compose v5.8.1), eigenes Projekt neben dem vorhandenen, eigene Ports; öffentliche Images 1.44.1 und 1.45.1 |

Der Wegwerf-Code liegt in drei lokalen Zweigen (`claude/k30-stufe-0-messung`, `-web`, `-android`; nicht
gepusht, nie gemergt, AK-0-6). Jeder Zweig trägt eine Datei `RESULTS-*.md` mit Befehl, Datum und allen
Tabellen; dieser Bericht fasst sie zusammen.

Zu Nachtrag 2: Die Läufe vom 6. und 7. Dezember liefen auf demselben Rechner unter fremder Last. Neben
ihnen lief ein Spiel ohne Kernbindung, und Emulator- und Browser-Läufe liefen gleichzeitig, auf getrennten
Kernen (Browser 4 bis 11, Emulator 12 bis 27; die zwei Vierstundenläufe im Browser liefen gleichzeitig,
Chromium auf 4 bis 7 und Firefox auf 8 bis 11) und je in einem eigenen Speicherkäfig (`MemoryMax` = verfügbarer
Speicher minus 4 GB). Der Wegwerf-Server und sein Zuspieler teilten sich die Kerne mit beiden. Der Speicher
war knapp: Der Kernel beendete an der Grenze eines Käfigs zweimal einen Emulator und viermal Firefox. Ruhig
war der Rechner nicht; wo ein Ergebnis davon abhängen kann, steht es dabei. Chromium legt beim Start einen
eigenen Bereich ausserhalb des Käfigs an; die Speicherwerte zu Chromium zeigen deshalb nur den Teil im
Käfig.

## 2. Annahmen A-01 bis A-28

«hält» heisst hier immer: hält am genannten Aufbau. Die Spalte «fehlt» nennt, was für das endgültige
Urteil nach AK-0-4 noch gemessen werden muss.

| Nr. | Urteil heute | Messwert oder Befund | fehlt |
|---|---|---|---|
| A-01 | hält am Emulator für den warmen Wechsel; kalt nicht gemessen | warmer Wechsel t3 Median 169 bis 194 ms, p90 197 bis 242 ms, Maximum 225 bis 303 ms (Ziel: Median 300 ms, 95 % unter 500 ms); das erste Bild kommt vor dem Ton. Am Handy-Emulator mit `setMediaSource` sind nur 66 von 150 Wechseln als warm belegt, vier waren kalt (t3 bis 3,5 s) | TV-Box und Handy, kalter Start, VLC am selben Sender, Kamera |
| A-02 | hält am Server; am Emulator nur bei 500 ms gemessen; im Browser warm ja, kalt mit WASM-Ton weder in Chromium noch in Firefox (Befund K-22, Nachtrag 2) | bei 500 ms reicht der Ton in 220 von 220 Abrufen mindestens 211 ms über das Startbild; bei 250 ms fehlt er in einzelnen Abrufen (Minimum −51 ms). Emulator: t4 − t3 Median 43 bis 92 ms, p90 höchstens 138 ms. Browser: t3 ist bei 250, 500 und 1000 ms gleich (24 bis 55 ms), nur der Vorrat beim ersten Bild wächst (0,54 bis 1,38 s); warm kommt der Ton im Median 45 bis 120 ms nach dem Bild | t3 und t4 an Geräten |
| A-03 | über 30 Minuten: hält an beiden Emulatoren und in Chromium mit WASM-Ton bei 0,5, 1,0 und 1,5 s; in Chromium mit Ton über MSE nur 20 bis 24 Minuten lang, dann eine Stufe im Vorrat (Ursache offen); Firefox bei 0,5 und 1,5 s nicht messbar. Über vier Stunden: hält in Chromium mit WASM-Ton bei 1,0 s (ein Lauf; Vorrat ab der 50. Minute am oberen Rand des Bandes); an den Emulatoren und in Firefox auf diesem Rechner nicht messbar (Nachtrag 2) | Emulatoren, je 30 min an H.264 1080p50 mit AAC, Vorrat ab 60 s als Median (kleinster bis grösster Wert) bei Ziel 0,5 / 1,0 / 1,5 s: Handy 592 (437 bis 774) / 1065 (818 bis 1199, Lauf vom 5. Dezember) / 1582 (1407 bis 1719) ms, TV 578 (446 bis 705) / 1075 (956 bis 1195) / 1565 (1362 bis 1697) ms; in allen sechs Läufen 0 Unterbrechungen, 0 verworfene Bilder, 0 Brüche. Die aus dem Tempo gerechnete Uhrabweichung (+482 bis +964 ppm) gilt nur für diese Emulatoren. Vier Stunden am Emulator: drei Läufe nach 87, 96 und 49 Minuten beendet, weil der Emulator-Prozess beim Abspielen um rund 50 MB je Minute wuchs (der Speicher der App blieb flach); bis dahin 0 Unterbrechungen. Browser, je 30 min: Chromium an H.264 1080i25 mit MP2 über WASM Vorrat ab 5 min 0,47 bis 0,63 / 0,90 bis 1,05 / 1,40 bis 1,56 s, 0 Unterbrechungen, 0 verlorene Bilder; Chromium an H.264 1080p50 mit AAC über MSE im Band von ±0,1 s bis 1200 / 1440 / 1200 s, dann springt der Vorrat um rund 0,16 bis 0,17 s nach oben und kommt nicht zurück, dazu verlorene Bilder (0,7 bis 1,1 % über den Lauf); Firefox mit WASM-Ton erreicht das Ziel 1,0 s nicht (Vorrat bleibt bei 0,68 s, Tempo im Mittel 0,971); Firefox mit Ton über MSE hält 1,0 s über 10 min (0,87 bis 1,10 s). Vier Stunden im Browser, Ziel 1,0 s: Chromium mit MP2 über WASM 14 418 s, 0 Unterbrechungen, 0 von 360 442 Bildern verloren, Vorrat ab der 50. Minute bei 1,05 bis 1,06 s (Median je 10 min), 8,6 % der Sekunden ausserhalb ±0,1 s; Firefox mit AAC über MSE nach 2 h 9 min an der Speichergrenze beendet (Zuwachs rund 60 MB je Minute), bis dahin ohne Unterbrechung. Abschnitte 4.1 und 4.2 | vier Stunden an TV-Box und Handy, an einem Multicast- und einem Xtream-Sender; Zielvorrat 0,5 und 1,5 s an Geräten; Ursache der Stufe in Chromium mit Ton über MSE; Speicherzuwachs in Firefox |
| A-04 | hält teilweise | Bruch ohne neuen Inhalt (Steuerbefehl, langsamer Zuschauer): neuer Abruf warm, Bild am Emulator nach 168 bis 175 ms. Neue PMT, Quellenwechsel, Ersatzquelle: neuer Abruf kalt, wartet auf das nächste Vollbild (Server: 0,4 s nach neuer PMT, 0,67 s nach Quellenwechsel, 2,6 s bei der Ersatzquelle; Emulator nach neuer PMT 430 ms Median, 1090 ms Maximum). Wächter greift nach 15,0 bis 15,5 s. Browser: nach einem Bruch mit warmem Ring steht das Bild im Median nach 23 ms (Chromium) und 60 ms (Firefox) wieder, höchstens 57 und 76 ms; nach einem Quellenwechsel kalt nach 548 und 1119 ms | Geräte; Entscheid zu Befund K-1 |
| A-05 | hält am Emulator | gleicher Codec: 0 neue Decoder in 30 von 30 Wechseln, mit `setMediaSource` und mit Wiedergabeliste; Unterschied der Zeiten unter 15 ms | Hardware-Decoder von TV-Box und Handy; Störungen zwischen 50p und 25i (Befund K-6) |
| A-06 | hält teilweise | beide Wege liegen im Ziel. Dieselbe `SourceBuffer`: Chromium p90 43 ms gegen 165 ms mit neuer `MediaSource`; in Firefox ist die neue `MediaSource` schneller (Median 38 gegen 83 ms). Dieselbe `SourceBuffer` geht in Chromium nur, solange die Spurmenge gleich bleibt (Befund K-20). Das `canvas` hält das alte Bild | Safari |
| A-07 | hält für den warmen Wechsel, mit einer Ausnahme | warm t3 Median 18 bis 92 ms je Sender und Variante (Ziel: Median 300 ms, 95 % unter 500 ms); p90 höchstens 110 ms, ausser Chromium mit neuer `MediaSource` an 1080p50 (165 ms, dort 29 von 30 Wechseln mit Bild) und der Wartezeit des Servers bei 8 s Vollbildabstand. Kalt 184 bis 660 ms bei 0,5 und 1 s Vollbildabstand, 4,6 s bei 8 s. Ausnahme: H.264 mit offenen Bildgruppen zeigt in Chromium nur in 18 bis 20 von 30 Wechseln ein Bild (Befund K-21) | Safari, Handy-Browser |
| A-08 | hält nicht | mpegts.js 1.8.2 nimmt die Bytes aus dem eigenen Leser an (10 von 10), gibt den Ton aber nicht ab (`hasAudio: false` wirkt bei TS nicht), bricht bei AC-3 in Chromium ab und hat bei offenen Bildgruppen denselben Fehler. Der Rückfall greift: eigener Umpacker, rund 330 Zeilen | – |
| A-09 | Gleichlauf und warmer Tonstart halten in Chromium, mit MP2, AC-3 und E-AC-3; Firefox offen (Gleichlauf hält in vier von fünf Läufen nicht, Ursache ungeklärt); kalter Tonstart hält nicht, in keiner gemessenen Variante (Nachtrag 2, Ziel 0,2 s): In Chromium beginnt der Ton mit korrigierter Wegwerf-Seite in 60 von 60 Starts, während das Bild noch steht, und wird danach neu ausgerichtet; im Gleichlauf mit dem Bild ist er erst 1,3 bis 3,0 s nach dem ersten Bild, mit der Variante «der Ton wartet mit dem Bild» nach 0,81 bis 1,05 s. Firefox erreicht den Gleichlauf nach einem kalten Start in 1 von 180 Starts (nur gemessen, nicht untersucht); Handy und Hörprobe nicht gemessen | MP2: 99,5 kB WASM (57 kB gepackt) mit `mpg123-decoder`. Eigener Bau `avdec` für MP2, AC-3 und E-AC-3 in einer Datei (Nachtrag 2): 426 KiB WASM (195 KiB gepackt), LGPL 2.1 oder später, MP2 gegen natives FFmpeg geprüft (SNR 121,7 dB). AC-3 und E-AC-3 (eigener Bau, eine Datei für beide): 387 KiB WASM (176 KiB gepackt), LGPL 2.1 oder später, Ausgabe gegen natives FFmpeg geprüft (SNR 141 bis 143 dB). Rechenzeit am Rechner: AC-3 und E-AC-3 allein 0,7 bis 1,4 ms je Sekunde Ton, im Lauf im Worker gemessen rund 10 ms (5.1); der Abstand ist nicht erklärt. Die 6 ms von MP2 sind im Lauf gemessen, aber je PES und damit nicht gleichartig; am 6. Dezember mass derselbe Weg in Chromium 2,5 bis 2,8 ms mit `mpg123-decoder` und 1,7 ms mit `avdec`, der Wert vom 5. Dezember ist nicht erklärt (Nachtrag 2). Gleichlauf (Ziel unter 40 ms): Chromium höchstens 27 ms (MP2, 30 min), 29 ms (MP2, vier Stunden, Nachtrag 2), 23 ms (AC-3 5.1, 30 min), 22 ms (E-AC-3 5.1, 10 min); Firefox Median 134 ms mit 81 Neuausrichtungen (MP2, 30 min), 119 ms mit 15 (AC-3 5.1, 30 min), aber höchstens 27 ms mit E-AC-3 5.1 über 10 min. Ton nach Bild warm (Median, Chromium und Firefox): MP2 120 und 68 ms, AC-3 und E-AC-3 95 bis 101 und 63 bis 69 ms (Ziel 0,2 s). Kalt: Abschnitt 4.2 und Befund K-22 | Handy (Grösse, CPU-Last), Hörprobe bei 2 % Tempo, Klärung in Firefox (Gleichlauf, kalter Start), kalter Start ohne Unterbrechung am Anfang, AC-3 und E-AC-3 aus `avdec` gegen natives FFmpeg |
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
| 30 Minuten, Zielvorrat 0,5 s (Nachtrag 2): Vorrat ab 60 s, Median (kleinster bis grösster Wert) | 592 ms (437 bis 774), 0 Unterbrechungen | 578 ms (446 bis 705), 0 Unterbrechungen |
| 30 Minuten, Zielvorrat 1,0 s | 1065 ms (818 bis 1199), 0 Unterbrechungen (Lauf vom 5. Dezember) | 1075 ms (956 bis 1195), 0 Unterbrechungen (Nachtrag 2) |
| 30 Minuten, Zielvorrat 1,5 s (Nachtrag 2) | 1582 ms (1407 bis 1719), 0 Unterbrechungen | 1565 ms (1362 bis 1697), 0 Unterbrechungen |
| Vier Stunden, Zielvorrat 1,0 s (Nachtrag 2) | auf diesem Rechner nicht messbar: Lauf nach 49 Minuten angehalten, bis dahin 0 Unterbrechungen | auf diesem Rechner nicht messbar: zwei Läufe nach 87 und 96 Minuten beendet, bis dahin 0 Unterbrechungen |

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
- **Zielvorrat 0,5, 1,0 und 1,5 s (Nachtrag 2):** Je 30 Minuten an H.264 1080p50 mit AAC, ein Emulator nach
  dem anderen. In allen sechs Läufen 0 Unterbrechungen, 0 verworfene Bilder, 0 Brüche, kein Wächter, ein
  einziger Abruf. Der Vorrat liegt im Median 65 bis 92 ms über dem Ziel und ist nach 1 bis 71 s zum ersten
  Mal im Band von ±100 ms. Der Speicher der App (PSS) lag in den fünf Läufen vom 6. Dezember bei 66 bis
  76 MB am Handy und 48 bis 62 MB am TV, ohne Zuwachs. Die aus dem Tempo gerechnete Uhrabweichung (+482 bis
  +964 ppm) gilt nur für diese Emulatoren; das Konzept rechnet an Geräten mit 20 bis 100 ppm. Übertragbar
  ist nur: 0 Unterbrechungen über 30 Minuten bei jedem der drei Ziele, bei dieser Abweichung der Uhren und
  an künstlichen Quellen über `adb reverse`.
- **Band ohne Obergrenze (Nachtrag 2, Befund K-26):** Ein verworfener Versuch mit zwei Emulatoren
  nebeneinander überlastete beide. Am Handy stand das Tempo dauernd an der Grenze 1,020, 62 905 Bilder
  wurden verworfen, und der Vorrat wuchs in 30 Minuten auf 160 s: Der Spieler hielt seine Obergrenze von
  15 s, das Band der App wuchs auf 145 s, ihr Speicher (PSS) von 68 auf 207 MB. Eine Messung von A-03 ist
  das nicht. Für den Bau folgt: Das Band braucht eine Obergrenze und eine Regel für den Überlauf, sonst
  wachsen bei einem zu langsamen Gerät der Abstand zu Live und der Speicher ohne Ende.
- **Vier Stunden (Nachtrag 2): auf diesem Rechner mit dieser Nebenlast am Emulator nicht messbar.** Der
  Emulator-Prozess wuchs beim Abspielen um rund 50 MB je Minute; der Speicher der App blieb flach (53 bis
  74 MB). Am TV-Emulator (H.264 1080i25 mit MP2 über den FFmpeg-Decoder) beendete der Kernel den Emulator
  nach 87 und nach 96 Minuten an der Speichergrenze seines Käfigs. Der Lauf am Handy-Emulator (H.264
  1080p50 mit AAC, vom Wegwerf-Server aus Multicast empfangen) wurde nach 49 Minuten angehalten, weil der
  freie Speicher des Rechners unter die Vorgabe fiel. Bis dahin in allen drei Läufen 0 Unterbrechungen,
  0 Brüche, kein Wächter, 0 Fehler; Vorrat im Median 1033 und 1041 ms am TV und 1129 ms am Handy, dort in
  66 % der Sekunden über dem Band von ±100 ms. Die Ursache des Zuwachses ist nicht untersucht; vier
  Stunden bräuchten nach grober Schätzung rund 15,5 GB freien Speicher je Emulator. Verworfene Bilder,
  Decodernamen und der Versatz von Bild und Ton sind in diesen Läufen nicht aufgezeichnet.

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
| Kalter Tonstart ohne Schub, t4 − t3, kleinster bis grösster Wert aus je 10 Starts an AC-3 2.0, AC-3 5.1 und E-AC-3 5.1 (Nachtrag) | 1,0 bis 5,1 s; mit Korrektur der Seite 171 bis 264 ms (der Ton beginnt über dem stehenden Bild und bricht wieder ab, siehe Nachtrag 2) | 104 bis 1839 ms; mit Korrektur 109 bis 1762 ms |
| Kalter Tonstart ohne Schub, MP2, 10 Starts (Nachtrag) | Ton nur in 2 von 10 Starts binnen 10 s; mit Korrektur 10 von 10, 160 bis 307 ms (der Ton beginnt über dem stehenden Bild und bricht wieder ab, siehe Nachtrag 2) | 1269 bis 3328 ms bei 4 bis 13 Unterbrechungen je Start; mit Korrektur 188 bis 1383 ms bei 0 bis 14 Unterbrechungen |
| 10 Minuten, Ton über MSE (AAC) | nicht gemessen | Vorrat 0,87 bis 1,10 s, 0 Unterbrechungen, 3,2 % der Bilder verworfen |
| 30 Minuten, Zielvorrat 0,5 / 1,5 s, MP2 über WASM (Nachtrag 2) | Vorrat ab 5 min 0,47 bis 0,63 s / 1,40 bis 1,56 s, je 0 Unterbrechungen, 0 von 45 057 und 0 von 45 059 Bildern verloren, Abstand Ton zu Bild höchstens 28 ms | nicht gemessen |
| 30 Minuten, Zielvorrat 0,5 / 1,0 / 1,5 s, AAC über MSE (Nachtrag 2) | im Band von ±0,1 s bis 1200 / 1440 / 1200 s, dann springt der Vorrat um rund 0,16 bis 0,17 s nach oben und bleibt dort; 0 Unterbrechungen; 1008 / 624 / 986 von rund 90 100 Bildern verloren | 0,5 s: ab 421 s an der Speichergrenze, nach 601 s beendet; 1,5 s: nach Sekunden beendet; beide nicht messbar |
| Vier Stunden, Zielvorrat 1,0 s (Nachtrag 2) | MP2 über WASM: 14 418 s, 0 Unterbrechungen, 0 Neuausrichtungen, 0 von 360 442 Bildern verloren, Abstand Ton zu Bild höchstens 29 ms; Vorrat ab der 50. Minute 1,05 bis 1,06 s (Median je 10 min) | AAC über MSE: nach 2 h 9 min an der Speichergrenze beendet; bis dahin Vorrat 1,01 bis 1,03 s (Median je 10 min), 0 Unterbrechungen, 2,6 % der Bilder verloren |
| Kalter Start mit WASM-Ton: Ton im Gleichlauf mit dem Bild, Zeit ab dem ersten Bild (Nachtrag 2) | ohne Korrektur 1,9 bis 8,0 s, erreicht in 26 von 50 Starts; mit Korrektur 1,3 bis 3,0 s, in 55 von 60; «der Ton wartet mit dem Bild» 0,81 bis 1,05 s, in 60 von 60 | erreicht in 1 von 180 Starts |
| Eigener MP2-Decoder `avdec` gegen `mpg123-decoder`: Ton nach Bild warm, Median (Nachtrag 2) | 101 gegen 103 ms | 63 gegen 57 ms |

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
- **Kalter Tonstart (berichtigt am 6. Dezember, in Teilen überholt durch Nachtrag 2, siehe den Punkt
  danach):** Die 3,3 s vom 5. Dezember (MP2, Chromium, am
  Wegwerf-Server) gehen vermutlich auf einen Fehler der Wegwerf-Seite zurück: Sie zählte die Bildstelle
  weiter, während das Bild wegen eines leeren Vorrats stand, und verwarf allen Ton dahinter. Belegt ist
  das an einer Ersatzquelle ohne Schub (Start am nächsten Vollbild, zufälliger Zeitpunkt, 10 Starts je
  Sender, 10 s Verweilzeit, t4 ist der Zeitpunkt, zu dem das erste Tonstück fällig ist), nicht am
  Wegwerf-Server selbst (in Nachtrag 2 dort nachgemessen). Ohne Korrektur bekommt MP2 dort in Chromium in 8 von 10 Starts keinen Ton, und
  AC-3 und E-AC-3 kommen 1,0 bis 5,1 s nach dem Bild. Mit Korrektur kommt der Ton in Chromium an allen
  vier Sendern, 160 bis 307 ms nach dem Bild (im Median an zwei von vier Sendern unter 0,2 s); diese
  Werte messen aber einen Ton, der während des stehenden Bildes beginnt und danach neu ausgerichtet wird,
  das Ziel ist damit nicht erreicht (Nachtrag 2). Das Weiterzählen ist damit die Hauptursache an dieser
  Seite, nicht die einzige: Ein Start ohne Unterbrechung brauchte trotzdem 1,4 s bis zum Ton. Vorbehalt:
  Mit der Korrektur setzt der Ton ein, während das Bild noch steht (hier vermutet, in Nachtrag 2 in 60 von
  60 Starts belegt; in 79 von 80 kalten Starts in Chromium gibt es genau eine Unterbrechung); ob danach
  neu ausgerichtet wird, war hier nicht gemessen (in Nachtrag 2 gemessen: ja, in 60 von 60 Starts). In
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
- **Kalter Tonstart im Einzelnen (Nachtrag 2, 6. Dezember nachmittags):** Je 10 kalte Starts je Sender
  und Variante, an der Ersatzquelle und am Wegwerf-Server; «Gleichlauf» heisst hier: Ton und Bild laufen,
  und ihr Abstand bleibt bis zum Ende der Verweilzeit bei höchstens 100 ms. In den 180 kalten
  Chromium-Starts mit WASM-Ton dieses Nachmittags gibt es je genau eine Unterbrechung gleich nach dem ersten
  Bild; der Start ohne Unterbrechung vom Vormittag trat nicht wieder auf.
  - *Am Wegwerf-Server nachgemessen:* Der Wert vom 5. Dezember ist dort nachgebildet (geplanter Beginn des
    ersten Tonstücks im Median 3,8 s nach dem Bild, in 5 von 10 Starts vorhanden; mit 10 s Verweilzeit Ton
    im Median 4,3 s nach dem Bild) und verschwindet mit der Korrektur. Dass der Fehler der Seite der
    einzige Grund war, ist damit gestützt, nicht bewiesen.
  - *Mit Korrektur* (die Bildstelle steht, solange das Bild steht): Der Ton beginnt in 60 von 60 Starts,
    während das Bild noch steht (0,30 bis 0,63 s vor dem Ende der Unterbrechung). In 60 von 60 Starts
    folgt genau eine Neuausrichtung, bei einem Abstand von 0,41 bis 0,74 s; danach eine Lücke im Ton. Im
    Gleichlauf ist der Ton erst 1,3 bis 3,0 s nach dem ersten Bild (55 von 60 Starts; in fünf Starts am
    Wegwerf-Server mit 2,5 s Verweilzeit nicht innerhalb der Verweilzeit). Die 160 bis 307 ms aus dem ersten Nachtrag messen also einen Ton, der
    wieder abbricht, und kein fast erreichtes Ziel.
  - *Variante «der Ton wartet mit dem Bild»:* Hält die Seite das Bild an, stoppt sie auch den Ton und
    plant erst nach dem ersten neuen Bild wieder. Kein Ton im Stillstand, keine Neuausrichtung, Gleichlauf
    0,81 bis 1,05 s nach dem ersten Bild in 60 von 60 Starts.
  - *Ohne Korrektur:* Ton in 29 von 50 Starts mit 10 s Verweilzeit, Gleichlauf in 26 von 50, nach 1,9 bis
    8,0 s.
  - *Urteil:* Das Ziel 0,2 s hält beim kalten Start mit WASM-Ton in keiner Variante. Vermutung, nicht
    gemessen: Die Unterbrechung am Anfang bestimmt den Tonstart; ohne sie läge er nahe am warmen Wert
    (rund 0,1 s).
  - *Nicht nachgebildet:* Derselbe Befehl ohne Korrektur gab am Vormittag Ton in 10 von 10 Starts je
    Sender, am Nachmittag in 3, 7 und 5 von 10. Der Code am Weg der Unterbrechung war gleich, die Last des
    Rechners nicht. Ursache offen.
  - *AAC über MSE zum Vergleich:* keine Unterbrechung; ohne Korrektur liegen 6 von 20 kalten Starts über
    0,9 s (bis 1,6 s), die übrigen bei 179 bis 221 ms; in den 40 Starts der beiden anderen Varianten 178
    bis 227 ms. Ursache offen.
  - *Firefox:* nur gemessen. Gleichlauf nach einem kalten Start mit WASM-Ton in 1 von 180 Starts.
- **Eigener MP2-Decoder (Nachtrag 2, Befund K-24):** Aus demselben FFmpeg 6.0.1 und mit denselben Regeln
  wie der Bau für AC-3 (nur LGPL 2.1 oder später, nur die nötigen Decoder, eigene `.wasm`, nichts
  eingebettet). Gewählt ist eine Datei `avdec.wasm` für MP2, AC-3 und E-AC-3: 426 KiB (gepackt 195 KiB).
  Nur MP2 wäre 266 KiB (gepackt 124 KiB); zwei getrennte Dateien für MP2 und AC-3 wären zusammen gepackt
  300 KiB. `mpg123-decoder` ist als ganzes JavaScript gepackt 61 KiB; der eigene Bau ist also grösser.
  Richtigkeit von MP2 gegen natives FFmpeg 6.1.1: gleiche Zahl der Proben, SNR 121,7 dB (`mpg123-decoder`
  113,9 dB); die Teile für AC-3 und E-AC-3 in `avdec` sind nicht eigens geprüft (gleicher Quellcode wie
  `ac3dec`). Rechenzeit allein 11 bis 28 % unter `mpg123-decoder`; im Lauf in Chromium 1,7 gegen 2,5 bis
  2,8 ms je Sekunde Ton, in Firefox kein Unterschied (2,0 bis 2,1 gegen 2,1). Die rund 6 ms vom
  5. Dezember sind nicht erklärt. Ton nach Bild warm wie mit `mpg123-decoder` (Tabelle). Gleichlauf in
  Chromium über 30 Minuten: höchstens 23 ms, 0 Neuausrichtungen. In Firefox verfehlt wie mit
  `mpg123-decoder` (Median 140 ms); der Lauf endete nach 16 Minuten an der Speichergrenze. Laden am
  selben Rechner 6 bis 14 ms in Chromium (n = 4), 16 bis 95 ms in Firefox (n = 5). Offen: Am kalten Start
  ohne Korrektur gab `avdec` in 3 von 10 Starts Ton, `mpg123-decoder` im Lauf daneben in 10 von 10 (je ein
  Lauf); mit Korrektur gleich.
- **Zielvorrat und Dauerläufe (Nachtrag 2):** Je ein Lauf je Fall, am Wegwerf-Server. «Hält» heisst
  hier: keine Unterbrechung, Tempo in 0,98 bis 1,02, und der Median des Vorrats je Block (2 Minuten in
  den Läufen über 30 Minuten, 10 Minuten in denen über vier Stunden) liegt im Band von ±0,1 s um das
  Ziel. Einzelne Sekunden ausserhalb sind gezählt, nicht ausgeschlossen: Die Regelschleife greift erst
  ausserhalb des Bandes, ein Vorrat knapp unter dem Rand wird nicht zum Ziel zurückgeführt.
  - *Chromium mit MP2 über WASM* hält 0,5, 1,0 und 1,5 s über 30 Minuten: 0 Unterbrechungen, 0 verlorene
    Bilder, 0 Neuausrichtungen. Bei 0,5 s liegen 239 von 1502 Sekunden über dem Band von ±0,1 s (bis
    0,634 s), ohne Trend.
  - *Chromium mit AAC über MSE:* In allen drei Läufen eine Stufe. Bis 1200, 1440 und 1200 s steht das
    Tempo bei 1,000 und der Vorrat im Band. Dann springt der Vorrat in einem Block von zwei Minuten um
    rund 0,16 bis 0,17 s nach oben, das Tempo steht bis zum Ende bei 1,003 bis 1,010, und der Vorrat kommt
    in den restlichen 6 bis 10 Minuten nicht zurück. Verlorene Bilder gibt es ausser im Anlauf nur nach
    der Stufe (981, 567 und 941). Ursache offen: Die Daten zeigen nicht, ob sie aus Chromium, dem
    Wegwerf-Server oder der Wegwerf-Seite kommt. Die erste Stufe fällt zeitlich mit dem Ende eines
    Emulators an seiner Speichergrenze zusammen, die beiden anderen haben kein Ereignis im Journal; ein
    Zusammenhang ist nicht gezeigt.
  - *Vier Stunden, Chromium mit MP2 über WASM, Ziel 1,0 s:* 14 418 s durchgelaufen. 0 Unterbrechungen,
    0 Neuausrichtungen, 0 von 360 442 Bildern verloren, Tempo ab 5 min 0,987 bis 1,012, Abstand Ton zu
    Bild Median 7 ms, höchstens 29 ms. Keine Stufe. Der Vorrat steigt in den ersten 50 Minuten von 0,95 auf
    1,05 s und bleibt dann bei 1,05 bis 1,06 s (Median je 10 min), knapp unter dem oberen Rand des Bandes:
    1219 von 14 118 Sekunden ab 5 min (8,6 %) liegen ausserhalb ±0,1 s, fast alle darüber. Speicher im
    Käfig 273 auf 464 MB (ohne den Teil von Chromium ausserhalb des Käfigs), JS-Heap 9,5 auf 18,4 MB.
  - *Firefox mit AAC über MSE:* über 30 Minuten bei 0,5 und 1,5 s und über vier Stunden bei 1,0 s auf
    diesem Rechner nicht messbar, weil der Speicher des Käfigs gleichmässig wuchs (rund 60 bis 70 MB je
    Minute, mit WASM-Ton rund 190 bis 260 MB je Minute) und der Kernel den Lauf an der Grenze beendete. Der
    Vierstundenlauf endete nach 2 h 9 min bei 8,4 GB; bis dahin Vorrat 1,01 bis 1,03 s (Median je 10 min),
    452 von 7374 Sekunden ab 5 min (6,1 %) ausserhalb ±0,1 s, 0 Unterbrechungen, keine Stufe, 2,6 % der
    Bilder verloren. Gemessen ist der Speicher des ganzen Käfigs
    (Node, Playwright und Browser samt Seitencache). Die Ursache ist nicht untersucht.
- **Tonformate über MSE:** `mp4a.40.2` in beiden ja; `ac-3`, `ec-3`, `mp4a.6B`, `mp4a.69` in beiden nein;
  `audio/mpeg` nur Chromium, `audio/mp4; codecs="mp3"` nur Firefox.
- **Nicht gemessen:** vier Stunden ausser in Chromium mit WASM-Ton bei 1,0 s, HTTPS und HTTP/2 im Browser, sichtbarer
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

*Nachtrag vom 8. Dezember 2026:* Mit LTV-024 sind die Befunde in Fassung 3 des Konzepts eingearbeitet. Die
letzte Spalte nennt die Fundstellen (Papiere von `docs/planning/30-live-tv/`); jede Festlegung steht mit Art
und Grund in `02` Abschnitt 4.4. Die Spalten links bleiben der Stand vom 7. Dezember.

| Nr. | Befund | Betrifft | Vorschlag | Eingearbeitet in Fassung 3 |
|---|---|---|---|---|
| K-1 | «Neuer Abruf nach einem Bruch wie ein warmer Sender» gilt nur, wenn der Inhalt gleich bleibt (langsamer Zuschauer). Nach neuer PMT, Quellenwechsel und Ersatzquelle liegt kein gültiges Vollbild im Ring; der Abruf wartet wie ein kalter Start (am Server 0,4 s nach neuer PMT, 0,67 s nach Quellenwechsel, 2,6 s bei der Ersatzquelle; bei 8 s Vollbildabstand bis 8 s) | `14` 1.1 (R-02), A-04 | Ziel teilen: «warm» für Brüche ohne neuen Inhalt, «ein Vollbildabstand» für die anderen | `14` 1.1, AK-1-15, `04` 3.3, `12` 2, `06` 1.2, `03` NA-008 (LTV-024) |
| K-2 | `503 live_source_down` nach 5 Minuten geht nicht mehr, wenn der Kopf der Antwort mit 200 schon gesendet ist (kalter Start, gestörter Sender) | `12` 2, `05` 4 | Antwort beenden; das Gerät erfährt den Zustand aus dem nächsten Abruf, der sofort 503 bekommt | `12` 2, `04` 4, `10` 4.1, `06` 1.2, AK-1-17 |
| K-3 | 2 s ohne Nutzpaket stört jede HLS-Kette mit Segmenten ab 2 s, weil Daten nur einmal je Zieldauer kommen | `12` 2, `04` 4 | für HLS-Ketten eine eigene Grenze; der Wegwerf-Server nimmt 1,5 Zieldauern plus 2 s | `04` 4, `12` 1 und 2 |
| K-4 | Startfrist 5 s ist kürzer als lange Vollbildabstände, mit denen R-12 rechnet (im Test 8 s); ein kalter Start scheiterte einmal daran | `04` 4, `05` 4 | Frist mindestens ein Vollbildabstand plus Verbindungszeit | `04` 4, `05` 4, `12` 3 |
| K-5 | Die Grösse des ersten Ringblocks ist nicht festgelegt. Mit 16 MB je Sender liegt der RSS über der Summe der Ringe (386 MB bei 18 Sendern) | R-12, `04` 9 | kleinerer Startblock oder Speicher nach dem Umstellen freigeben; Obergrenze in `04` 9 anpassen | `04` 3.2 und 9, `03` NA-012 |
| K-6 | Media3 liefert aus dem TS-Leser keine Bildrate (`Format.frameRate = -1`). Die Regel «Decoder behalten bei gleicher Bildrate» lässt sich im Gerät nicht prüfen; Media3 behält den Decoder auch zwischen 50p und 25i | `06` 2 | Bildrate aus der Prüfung des Servers in die Senderliste geben | `06` 2, `10` 4.1 |
| K-7 | PAT und PMT vor dem Schub ergeben einen Zählersprung auf PID 0 und der PMT-PID; VLC meldet ihn und spielt weiter | `04` 3 | Zähler der vorangestellten Pakete an den Ring anpassen oder so belassen und in `04` nennen | `04` 3.3 (belassen und genannt) |
| K-8 | Nach dem Wechsel auf einen Sender mit langem Vollbildabstand ist der Vorrat bis 8 s gross. Mit höchstens 2 % Tempo dauert der Abbau auf 1 s rund 6 Minuten | `05` 5, `06` 1.3 | Grenze nennen, ab der das Gerät springt statt regelt | `05` 5, `06` 1.3, `14` 1.2, `03` FA-097 |
| K-9 | Eine XMLTV-Datei ganz ohne `<channel>` ergibt kein Programm und leert beim Ersetzen das vorhandene, ohne Fehler | `08` | als Fehler behandeln oder die Kennungen aus `programme channel` nehmen | `08` 4 (als Fehler) |
| K-10 | `epg_programmes` hat eine Zeile je Sprache, aber keine Kennung der Sendung; `GET /live/programmes/{id}` braucht eine | `10` | Spalte ergänzen | `10` 3 |
| K-11 | `08` rechnet `tvg-shift` beim Speichern je Sender der Liste ein, `10` speichert je Sender der Programmquelle. Zwei Sender mit verschiedener Verschiebung am selben Programmsender gehen nicht | `08`, `10` | beim Ausliefern verschieben | `08` 5, `10` 2 und 3 |
| K-12 | Die Kürzung der Texte begrenzt den Speicher nicht (Abschnitt 5) | `08` | Grenze je Element im Bytestrom vor dem Leser | `08` 4 und 14 |
| K-13 | 100 MB gepackt und 1 GB entpackt passen nur bei einem Packverhältnis von rund 10:1 zusammen; die künstlichen Dateien packen 6,2:1, die 100 MB greifen dort bei rund 2700 Sendern × 7 Tagen. Für unverpackte Dateien ist offen, welche Grenze gilt | `08` | an echten Dateien messen, dann festlegen | offen für Stufe 2: `08` 4 und 14, `02` 3 und 4.3 |
| K-14 | Offen ist, ob «mehrere Treffer» vor oder nach dem Filter nach Land sperrt; und wie der Leser erkennt, dass die Senderliste nicht voransteht. Kaputte einzelne Einträge sind nicht geregelt | `08` | festlegen | offen für Stufe 2: `08` 4, 6 und 14, `02` 3 und 4.3 |
| K-15 | Videoverkehr über den Proxy des Inhaltsverteilers ist nach dessen Bedingungen nicht erlaubt (Abschnitt 7) | `07`, `11`, A-23 | eigener Name ohne Proxy als Regel, nicht als Rückfall | `07` 7, `11` S-54, `09` 2.4 und 3, `15` 5, `03` NA-043 (LTV-024) |
| K-16 | Reihenfolge der Compose-Dateien: Anleitung und `compose.updater.yaml` verlangen den Updater-Zusatz als letzte Datei. Der Host-Netz-Zusatz muss danach kommen, sonst gilt `SLOUCHCAT_UPDATER_URL` mit dem Containernamen, den ein Server im Host-Netz nicht auflöst | `11` S-51, `07` 6.1 | Reihenfolge in Anleitung und Assistent nennen | `07` 6.1, `11` S-51, `09` 2.3, `15` 5 |
| K-17 | Das Ziel von Caddy steht in der `Caddyfile`, nicht in der Compose-Datei. Der Zusatz braucht eine zweite Caddy-Datei oder einen Platzhalter in der offiziellen. Die `Caddyfile` steht nicht im Manifest des Updaters: Er lässt sie in Ruhe, liefert aber auch keine Korrektur aus | `11` S-51, `15` 5 | Platzhalter für das Ziel in der offiziellen `Caddyfile`; Datei ins Manifest | `07` 6.1, `11` S-51, `15` 5 |
| K-18 | Caddy im Host-Netz: Die Admin-Schnittstelle liegt ohne Anmeldung auf dem Loopback des Hosts (`localhost:2019`), und Caddy lauscht auf allen Karten, auch in einem IPTV-VLAN. «Der Server hört nie im IPTV-VLAN» gilt nur für den Server | `07` 6.1, `11` S-51 | `admin off` und `default_bind` auf die Heimnetz-Adresse im Zusatz | `07` 6.1, `11` S-51, `15` 5 |
| K-19 | Der Updater ist im Zusatz für jeden Prozess des Hosts über `127.0.0.1` erreichbar; geschützt ist er nur durch das Token (Datei 0600). Passt zu S-51, steht dort aber nicht | `11` S-51 | in die Begründung aufnehmen | `11` S-51, `07` 6.1 |
| K-20 | «Eine `MediaSource` je Besuch» und «die `SourceBuffer` bleibt» gehen in Chromium nur, solange jeder Sender dieselben Spuren an MSE gibt. Wechselt der Ton zwischen MSE (AAC) und WASM (MP2, AC-3), verweigert Chromium `addSourceBuffer` nach dem ersten Anhängen. Dazu: `currentTime` erst setzen, wenn jede `SourceBuffer` Daten des neuen Senders hat, sonst hängt Chromium | `06` 3 (R-10), A-06 | neue `MediaSource` beim Wechsel der Spurmenge, oder immer eine Tonspur in MSE führen | `06` 3, `13` 4.3 |
| K-21 | «Führende Bilder verwerfen» genügt in Chromium für H.264 mit offenen Bildgruppen nicht: rund ein Drittel der Starts endet mit einem Dekodierfehler bis zum nächsten Vollbild | `06` 3 (Umpacker), R-04 | an echten Sendern nachmessen; für den Browser am nächsten IDR-Bild starten oder den Fehler als «warten auf das nächste Vollbild» behandeln | `06` 3, `04` 3.2, `13` 4.3, AK-1-28 |
| K-22 | «Der Ton führt, das Bild folgt» und «erstes Bild sofort» vertragen sich beim kalten Start mit WASM-Ton nicht ohne Weiteres. Stand nach Nachtrag 2: Die 3,3 s vom 5. Dezember sind am Wegwerf-Server nachgebildet und verschwinden, wenn die Bildstelle nicht weiterzählt, während das Bild steht. Dann beginnt der Ton in Chromium aber über dem stehenden Bild (60 von 60 Starts) und wird einmal neu ausgerichtet; im Gleichlauf ist er erst 1,3 bis 3,0 s nach dem ersten Bild. Wartet der Ton mit dem Bild, sind es 0,81 bis 1,05 s, ohne Neuausrichtung. Das Ziel NA-002 (0,2 s) hält beim kalten Start mit WASM-Ton in keiner gemessenen Variante. Firefox erreicht den Gleichlauf nach einem kalten Start in 1 von 180 Starts (Ursache ungeklärt) | `06` 3.1, `05` 3, NA-002 | zwei Regeln aufnehmen: Die Bildstelle zählt nicht weiter, während das Bild steht, und der Ton wartet mit dem Bild. Prüfen, ob der kalte Start ohne Unterbrechung am Anfang auskommt (nicht gemessen; Vermutung: dann nahe am warmen Wert). Ziel für den kalten Start mit WASM-Ton eigens nennen | `06` 3.1, `05` 3, `14` 1.1, AK-1-30, `03` NA-002 |
| K-23 | Zieltempo 0,98 bis 1,02 und «um höchstens weitere 2 % verstellt» ergeben für das Bild zusammen 0,96 bis 1,04, mehr als die Grenze aus R-01. Firefox sank im Dauerlauf bis 0,964 (Mittel 0,971) | `06` 3.1, R-01 | Gesamtgrenze für das Bildtempo nennen | `06` 3.1, AK-1-30 |
| K-24 | `mpg123-decoder` bettet sein WASM in den JavaScript-Code ein; der enthaltene mpg123 steht unter LGPL 2.1. Die Auflage «eigene, austauschbare WASM-Datei» (Abschnitt 6) erfüllt das Paket so nicht | A-22, `06` 3 | eigener Bau des Decoders als eigene Datei; fertige Pakete nur für die Messung. Für AC-3 und E-AC-3 zeigt der eigene Bau vom 6. Dezember, dass das geht. Nachtrag 2: Für MP2 ebenso; eine Datei `avdec.wasm` für MP2, AC-3 und E-AC-3 (426 KiB, gepackt 195 KiB) rechnet bei MP2 richtig (der Teil für AC-3 und E-AC-3 ist nicht eigens geprüft) und hält in Chromium den Gleichlauf, ist aber grösser als `mpg123-decoder` (gepackt 61 KiB) | `06` 3.1, `11` S-61, `13` 4.3 und 4.4, `15` 5 |
| K-25 | «Der Updater ersetzt nur `compose.yaml`» stimmt nicht: Er ersetzt auch `compose.updater.yaml` (beide mit Sicherung). Der Host-Netz-Zusatz bleibt, wie verlangt | `07` 6.1 | Satz berichtigen | `07` 6.1, `15` 5 |
| K-26 | Nachtrag 2: Das Konzept begrenzt das Band nicht für ein Gerät, das zu langsam spielt. `06` 4.1 regelt nur den hängenden Spieler (Wächter), `06` 1.3 den neuen Abruf bei Zielvorrat plus 2 s nur für die Tondurchleitung. Am überlasteten Handy-Emulator reichte das Tempo 1,02 nicht: Das Band der Wegwerf-App wuchs in 30 Minuten auf 145 s, ihr Speicher von 68 auf 207 MB (verworfener Versuch, Abschnitt 4.1) | `06` 1.3, `06` 4.1, `05` 5 | Obergrenze für das Band und eine Regel für den Überlauf nennen, zum Beispiel ein neuer Abruf am Kopf; gehört zu K-8 | `06` 1.3 und 4.1, `05` 5, `14` 1.1, `03` FA-097 |

## 9. Stand gegen die Abnahme der Stufe 0

| Kriterium | Stand |
|---|---|
| AK-0-1 Tabelle je Quelle | offen: keine Quelle genannt. Das Werkzeug für die Erhebung steht (`survey.sh`) |
| AK-0-2 VLC an fünf Sendern je Quellenart und an jedem Gerät | offen. VLC spielt den Strom des Wegwerf-Servers; Zeiten gegen VLC sind nicht gemessen |
| AK-0-3 Wegwerf-Aufbau an allen Geräten, vier Stunden | offen. Gemessen an Emulatoren und Browsern des Rechners. Vier Stunden lief nur Chromium mit WASM-Ton (Nachtrag 2); an den Emulatoren endeten die Läufe nach höchstens 96 Minuten, in Firefox nach 2 h 9 min, jeweils am Speicher des Rechners |
| AK-0-4 jede Annahme mit Urteil | offen: Abschnitt 2. Die Zwischenurteile («teilweise», «nicht messbar», «am Emulator») werden im Abschlussbericht zu «hält» oder «hält nicht» |
| AK-0-5 Bericht und Freigabe der Ziele | dieser Zwischenbericht; der Vorschlag der endgültigen Ziele fehlt (unten), die Freigabe steht aus |
| AK-0-6 Wegwerf-Zweig nicht gemergt | erfüllt |

**Stand nach LTV-024 (8. Dezember 2026):** AK-0-1 bis AK-0-5 bleiben unerfüllt und gelten
damit als erlassen (Lesart des Koordinators); Marco hat Stufe 0 geschlossen. Was sie verlangten, steht jetzt als AK-1-23 bis AK-1-34 (und AK-2-9 für
die Programmdaten) in `14` Abschnitt 6 und wird bei der Abnahme von Stufe 1 gemessen.

**Vorschlag der endgültigen Ziele (`14` Abschnitt 3.5): offen.** Nach LTV-024 entsteht er bei der Abnahme
von Stufe 1, an den echten Quellen und Geräten; bis dahin gelten die vorläufigen Ziele als Bauziele (Lesart des Koordinators aus LTV-024). Ohne Werte an echten Sendern und Geräten
und ohne den Vergleich mit VLC lässt sich kein Ziel vorschlagen. Vorläufig: Am Aufbau spricht nichts gegen
den Zielvorrat 1,0 s und den Start 500 ms hinter dem Kopf; 250 ms reichen für den Ton nicht immer. Seit
Nachtrag 2 sind auch 0,5 und 1,5 s gemessen: An den Emulatoren und in Chromium mit WASM-Ton hielten alle
drei Ziele über 30 Minuten ohne Unterbrechung; bei 0,5 s lag der kleinste Vorrat am Emulator bei 437 ms.
Ein Vorschlag folgt daraus nicht: Der Aufbau läuft mit künstlichen Quellen über Loopback und `adb reverse`;
Paketverlust, Schwankungen im Netz, echte Quellen und die Uhren echter Geräte fehlen. Vermutlich
entscheidet sich die Wahl erst daran. Zur Karenz des Anbieters gibt es keine Messung (A-19).

Nicht gemessen und in keiner Annahme geführt: Import von 10 000 Einträgen (NA-005), Zeitstempel-Überlauf
nach 33 Bit. HLS mit AES-128 steht bei A-16 als offen. Der Host-Netz-Zusatz lief nicht auf dev, wie `07`
Abschnitt 6.1 es vorsieht, sondern am Arbeitsrechner (Abschnitt 4.3).

## 10. Was Marco liefern oder entscheiden muss

Stand vom 7. Dezember 2026. Seit dem 8. Dezember (LTV-024) ist Stufe 0 ohne diese Lieferungen geschlossen;
die Punkte unter «Liefern» braucht jetzt die Abnahme von Stufe 1, und die Punkte unter «Entscheiden» sind
nachgeführt.

**Liefern, damit Stufe 0 abschliessen kann (seit LTV-024: für die Abnahme von Stufe 1):**

1. Die Quellen: Senderlisten (M3U), den Xtream-Zugang, die Multicast-Gruppen des Anschlusses, die Adressen
   der Programmdaten. Zugangsdaten gehören nicht ins Repo und nicht in den Chat; ein Ort ausserhalb von
   Git genügt.
2. Die Geräte: TV-Box oder Fernseher mit Android TV und das Handy, beide mit eingeschaltetem Debugging;
   einen Rechner oder ein iPhone mit Safari. Der Vierstundenlauf der Apps braucht die Geräte: An den
   Emulatoren dieses Rechners ist er nicht messbar (Nachtrag 2).
3. Die Kameramessung gegen VLC an TV-Box und Handy (`14` Abschnitt 3.3) und den Lauf mit dem Verstärker
   (A-25).
4. Das Wort für A-19 (Verhalten des Anbieters bei schnellen Verbindungen), oder den Verzicht darauf.
5. Erledigt am 6. Dezember 2026: Marco hat emsdk (Emscripten) freigegeben; AC-3 und E-AC-3 über WASM
   sind gebaut und gemessen (A-09, Abschnitt 4.2).

**Entscheiden:**

1. A-23 und K-15: eigener Name ohne Proxy für Live-TV von unterwegs, oder Live-TV nur im Heimnetz und
   über VPN, bis das geklärt ist. *Entschieden am 8. Dezember 2026 (LTV-024, Punkt 4):* eigener Name ohne
   Proxy.
2. K-1: ob das Ziel «wie ein warmer Sender» für Brüche mit neuem Inhalt auf «ein Vollbildabstand»
   gelockert wird. *Entschieden am 8. Dezember 2026 (LTV-024, Punkt 4):* geteiltes Ziel, wie vorgeschlagen.
3. A-22: ob ein Jurist die drei offenen Fragen prüfen soll, bevor die Apps mit dem Zusatz in den Store
   gehen. *Am 8. Dezember 2026 (LTV-024, Punkt 5):* bleibt offen bis vor der ersten Store-Fassung der Apps
   mit dem Ton-Zusatz.
4. K-8, K-22 und K-23 berühren bestätigte Festlegungen (B-1: Tempo 0,98 bis 1,02; NA-002: Ton 0,2 s nach
   dem Bild): ob das Gerät bei grossem Vorrat springen darf statt zu regeln, welches Ziel für den kalten
   Tonstart mit WASM-Ton gilt, und welche Gesamtgrenze das Bildtempo im Browser hat. Zu K-22 seit
   Nachtrag 2: Das Ziel 0,2 s hält beim kalten Start mit WASM-Ton am Aufbau in keiner Variante. Am
   nächsten kommt «der Ton wartet mit dem Bild» mit 0,81 bis 1,05 s in Chromium. Ob ein kalter Start ohne
   Unterbrechung am Anfang den warmen Wert erreicht, ist nicht gemessen; davon hängt ab, ob es die Frage
   an Marco braucht. K-26 (Obergrenze des Bandes) gehört zu K-8 und wird mit ihm entschieden.
   *Am 8. Dezember 2026 (LTV-024, Punkt 4):* Die Befunde gehen wie vorgeschlagen in Fassung 3; die Werte
   legt der Koordinator dort fest, gemessen werden sie bei der Abnahme von Stufe 1 (Abschnitt 8).
5. Zurückgestellt, noch keine Frage: A-09 und LTV-007. Der Gleichlauf mit WASM-Ton hält in Firefox am
   Wegwerf-Aufbau nicht. Zuerst wird geklärt, ob die Wegwerf-Seite falsch misst; hält er danach immer
   noch nicht, geht die Frage zu LTV-007 an Marco (`14` Abschnitt 3.5). Dasselbe gilt für den kalten
   Tonstart in Firefox. *Seit dem 8. Dezember 2026:* weiter offen, jetzt als Kriterium AK-1-29 der Abnahme
   von Stufe 1.
6. Die übrigen Befunde (K-2 bis K-7, K-9 bis K-14, K-16 bis K-21, K-24, K-25) sind technische Vorgaben;
   K-16 bis K-19 betreffen die Festlegung B-7 zum Host-Netz. Sie gehen mit dem Abschluss der Stufe 0 in
   eine Fassung 3 des Konzepts, wenn Marco nicht widerspricht. *Am 8. Dezember 2026 (LTV-024, Punkt 4):*
   so geschehen, Abschnitt 8.

~~Gebaut wird erst nach Marcos Freigabe der Ziele (LTV-019).~~ Überholt am 8. Dezember 2026 durch
LTV-024: Stufe 1 wird mit den vorläufigen Zielen als Bauziele gebaut; Marco bestätigt die endgültigen Ziele
bei ihrer Abnahme (Lesart des Koordinators aus LTV-024). Merge und Tag bleiben auf seinem Wort.
