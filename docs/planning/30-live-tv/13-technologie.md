# 13 Technologiebewertung

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: Auftrag Abschnitt B 17; LTV-001, LTV-006, LTV-007, LTV-017,
LTV-018; `01-analyse.md` Abschnitte 4, 9 und 10; `04-architektur.md`, `06-clients.md`.

**Lesart:** «belegt» heisst: am 5. Dezember 2026 an einer abgerufenen Quelle nachgeprüft (Quelltext,
offizielle Dokumentation, Paketseite). «Nicht belegt» heisst: Fachwissen oder Rohbericht ohne Nachprüfung,
oder eine Schätzung. Gemessen ist nichts; alle Urteile zu Zeit und Last sind Schätzungen, bis Stufe 0 sie
misst. «Festlegung des Koordinators» heisst: von Marco nicht entschieden, hier vorgeschlagen.

## 1. Warum VLC schnell ist und was wir übernehmen

### 1.1 Nachgeprüfte Vorgabewerte (VLC, Hauptzweig)

| Einstellung | Vorgabe | Bedeutung für uns |
|---|---|---|
| `network-caching` | 1000 ms | Gilt für HTTP, UDP und RTP. VLC ist ab Werk **nicht** auf kleinsten Puffer gestellt. |
| `live-caching` | 300 ms | Gilt für Aufnahmegeräte, nicht für Netzströme. |
| `file-caching` | 1000 ms | Zum Vergleich. |
| `disc-caching` | 300 ms | Zum Vergleich. |
| `clock-jitter` | 5000 ms | Toleranz der Eingangsuhr gegen Sprünge. |
| `clock-synchro` | −1 (automatisch) | Uhr nach dem Strom, wenn der Strom live ist. |

Alle sechs Werte: belegt (Quelltext). Der Schluss daraus: Die Schnelle von VLC kommt nicht aus einem kleinen
Puffer, sondern aus dem Weg bis zum ersten Bild. Wie VLC den Wert `network-caching` beim Start behandelt
(volle Sekunde warten oder früher zeigen), ist nicht belegt.

### 1.2 Verhalten des TS-Lesers von VLC

| Aussage | Stand |
|---|---|
| Prüft die Synchronisation an drei folgenden Paketen. | belegt (`ts.c`) |
| Liest zum Erkennen in Stücken von 500 Paketen, ohne festes Zeitfenster. | belegt (`ts.c`) |
| Erzeugt eine PAT, wenn der Strom keine liefert. | belegt (`ts.c`) |
| Legt die Ströme an, sobald PAT und PMT da sind, ohne weitere Analyse. | nicht belegt |
| Zeigt das erste dekodierbare Bild ab dem ersten Vollbild. | nicht belegt |
| Taktet nach der PCR des Senders; der Puffer ist eine Zielverzögerung. | nicht belegt |
| FFmpeg sammelt ab Werk bis 5 MB oder 5 s, bevor es beginnt. | nicht belegt (Fachwissen) |

### 1.3 Was wir übernehmen

| Von VLC | Bei uns | Wo |
|---|---|---|
| Keine Analyse über PAT und PMT hinaus | Der Server kennt die Formate aus der Prüfung und schickt PAT und PMT als Erstes. Die Geräte lesen nur MPEG-TS, ohne Formate durchzuprobieren. | `04` 3.3, `06` 2 und 3 |
| Erstes Bild am ersten Vollbild | Der Server beginnt am Startbild. Das Gerät muss nie auf ein Vollbild warten. Das geht über VLC hinaus: VLC wartet am rohen Strom bis zu einem Vollbildabstand. | LTV-001, `05` 1 |
| Kein Umpacken, keine Segmente | Der Strom geht durch, wie er kommt. | LTV-001 |
| Puffer als Zielverzögerung | Kleiner Startpuffer, der Schub aus dem Ring füllt ihn sofort. | `06` 2 |
| Robust gegen kaputte Ströme | Lücken markiert der Server mit `discontinuity_indicator`; nach einer Lücke kommen PAT, PMT und Vollbild. | `04` 4 |
| Takt nach dem Sender | Der Server taktet nicht neu. Die Geräte takten nach PCR und PTS des Stroms. | `04` 3.2 |

Nicht übernommen: VLC als Programm oder Bibliothek (Abschnitt 4), der Puffer von 1000 ms, das Entflechten
im Programm (LTV-017: Zeilensprung wird durchgereicht).

## 2. Bewertung

Noten: ++ sehr gut, + gut, o mittel, − schwach, −− ungeeignet. Die Noten sind Urteile des Koordinators auf
Grund der Belege in Abschnitt 3, keine Messwerte.

### 2.1 Spieler in den Android-Apps

| Kriterium | libVLC 3.7.8 | Media3 1.11.1 | libmpv | GStreamer |
|---|---|---|---|---|
| Wiedergabestart | ++ | + mit kleinem Startpuffer | + | + |
| Zapping | ++ | + (ein Spieler, Decoder behalten) | + | o |
| Stabilität | ++ an kaputten Strömen | + ; Lücken zu messen | + | + |
| Protokolle | ++ (HTTP, HLS, UDP, RTP, RTSP) | + (HTTP-TS, HLS, UDP) | ++ | ++ |
| Formate ohne Zusatz | ++ (alles in Software) | o (Decoder des Geräts) | ++ | ++ |
| Plattformen | Android, kein Browser | Android, kein Browser | Android, kein Browser | Android, kein Browser |
| Ressourcen | − (grosse Bibliothek) | ++ (schon in der App) | − | −− |
| Lizenz | LGPL 2.1 | Apache-2.0 | GPL, LGPL nur mit eigenem Bau | LGPL |
| Wartbarkeit | − (zweite Engine, fremdes C) | ++ (eine Engine) | −− (kein offizielles Paket) | −− |
| Sicherheit | − (C, liest fremde Ströme) | + (Kotlin/Java; Decoder des Systems) | − | − |
| Eigener Netzleser, Band | −− (keine eigene Datenquelle in der Java-Bindung gefunden) | ++ (`DataSource`) | o | o |
| Aufwand | o | + | −− | −− |
| Zukunft | o (4.0 seit Langem Vorschau) | ++ (Google, regelmässige Fassungen) | o | o |

### 2.2 Spieler im Browser

| Kriterium | hls.js | mpegts.js 1.8.2 | MSE mit eigenem Leser | WebCodecs | libmedia 1.4.0 |
|---|---|---|---|---|---|
| Wiedergabestart | − (Segmente) | + | + | ++ | + |
| Zapping | − | + | + | ++ | + |
| Stabilität | ++ | o (Fehler statt Ausweichen bei fremdem Ton) | + | o (offene Fehler in Chrome) | o |
| Protokolle | nur HLS | TS über HTTP und WebSocket | TS über `fetch` | wie eigener Leser | TS, vieles mehr |
| Formate | H.264, AAC; AC-3 und HEVC nur im vollen Bau | H.264, HEVC, AAC, AC-3, E-AC-3 nach Browser | wie der Browser, Ton dazu über WASM | wie der Browser, kein AC-3, MP2, MPEG-2 | dazu AC-3, E-AC-3, MPEG-2 in WASM |
| Plattformen | alle, Safari nativ | alle mit MSE | alle; iPhone ab 17.1 | kein Firefox auf Android | Threads nur mit HTTPS |
| Ohne HTTPS | ja | ja | ja | **nein** | eingeschränkt |
| Ressourcen | + | + | + | o (Zeichnen und Takt selbst) | − |
| Lizenz | Apache-2.0 | Apache-2.0 | eigener Code | Web-Standard | LGPL-3.0 |
| Wartbarkeit | ++ (schon im Haus) | + | o (eigener Code) | − (Spieler selbst bauen) | − |
| Sicherheit | + | + | + (Sandkasten des Browsers) | + | + |
| Aufwand | ++ | + | o | −− | o |
| Zukunft | ++ | + (gepflegt, kleine Gruppe) | ++ | + | o |

Ebenfalls angesehen und ausgeschieden: Shaka Player (lehnt `video/mp2t` ab, belegt), Jessibuca (GPL-3.0,
belegt), zlplayer (MIT, nur H.264 und AAC über WebCodecs, belegt).

### 2.3 Server

| Kriterium | FFmpeg im Server | Eigenes Go-Relay | go-astits, mediacommon |
|---|---|---|---|
| Wiedergabestart | − (Prozess starten, Strom analysieren) | ++ (Schub ab Startbild) | Baustein, kein Weg |
| Zapping | − | ++ (Warmhalten kostet nur Empfang) | – |
| Stabilität | o (ein Prozess je Sender; reisst mit der Quelle) | + (eigene Zustände, zu beweisen) | + |
| Protokolle | ++ | o (HTTP, HLS, UDP, RTP; mehr nicht, F-12) | TS lesen und schreiben |
| Plattformen | Server | Server | Server |
| Ressourcen | − (CPU je Sender, auch ohne Umwandlung) | ++ (Kopieren im Arbeitsspeicher) | ++ |
| Lizenz | LGPL/GPL, schon im Abbild | eigener Code | MIT |
| Wartbarkeit | o | + (wenig Code, ganz im Haus) | + |
| Sicherheit | − (C liest fremde Ströme; verlangt eine Sperre) | + (Go, speichersicher, kein `os/exec`) | + |
| Aufwand | o | o | + |
| Zukunft | + | + | + |
| Kann umwandeln | ja | **nein** (LTV-017: gewollt) | nein |

## 3. Belege zu den tragenden Aussagen

| Nr. | Aussage | Stand |
|---|---|---|
| B-1 | libVLC für Android: `libvlc-all` 3.7.8 vom 23. November 2026, LGPL 2.1; 4.0.0 nur als Vorschau. | belegt |
| B-2 | Die Java-Bindung nimmt Adresse oder Dateideskriptor; eine eigene Datenquelle in Java wurde nicht gefunden. | belegt (negativ) |
| B-3 | Grösse von libVLC je Prozessorart. Bekannt nur: `libvlc-all` 3.4.9 hat 79,5 MB für alle zusammen. | nicht belegt |
| B-4 | libVLC entflechtet auch bei Hardware-Dekodierung. | nicht belegt |
| B-5 | libVLC darf in geschlossene Apps (Aussage des Projekts von 2017); Pflichten der LGPL im Einzelnen. | belegt als Aussage; Pflichten nicht geprüft |
| B-6 | Verbreitete IPTV-Apps nutzen ExoPlayer oder VLC. Einzig belegt: eine App liefert eine VLC-Engine mit. | sonst nicht belegt |
| B-7 | Media3 `decoder-ffmpeg`: nur Ton, kein fertiges Paket, Bau mit dem NDK; `ac3`, `eac3`, `mp3` (deckt MP2). | belegt |
| B-8 | Media3 hat kein Software-Modul für MPEG-2-Bild und kein Entflechten. | belegt |
| B-9 | Android 17: MPEG-2 samt Entflechten Pflicht für Fernseher; H.264 und HEVC Pflicht für alle; MPEG-2 nicht für Handys; AC-3 und E-AC-3 für kein Gerät. | belegt (CDD) |
| B-10 | `TsExtractor`: Flags für Nicht-IDR-Vollbilder; live nicht spulbar; DVB-Untertitel ja, Teletext nicht gefunden. | belegt |
| B-11 | `DefaultLoadControl`: Start nach 1000 ms, nach Stocken 2000 ms, Puffer 50 s; alles einstellbar. | belegt |
| B-12 | Media3 zeigt das erste Bild vor Wiedergabestart: internes Verhalten, keine dokumentierte Einstellung. | belegt |
| B-13 | Decoder behalten: vier Stufen; gemeldete Störungen über Sender mit verschiedener Bildrate (androidx/media#2941). | belegt |
| B-14 | 1080i-H.264 mit Bildverlusten auf manchen Geräten (google/ExoPlayer#7294). | belegt als Fehlerbericht |
| B-15 | libmpv: kein offizielles Android-Paket, GPL ab Werk, LGPL mit eigenem Bau. | nicht belegt |
| B-16 | GStreamer auf Android: gross, LGPL, eigener Bau der Bindung. | nicht belegt |
| B-17 | hls.js: kein E-AC-3 in TS; AC-3 und HEVC nur im vollen Bau. Im Haus läuft 1.7.3 im leichten Bau (ADR 0004). | belegt |
| B-18 | mpegts.js: Apache-2.0, 1.8.2 vom 14. August 2026; TS über HTTP; kein MPEG-2-Bild; MP2 nicht zugesagt; keine Prüfung mit `isTypeSupported`. | belegt |
| B-19 | WebCodecs: nur mit HTTPS; `VideoDecoder` fehlt in Firefox auf Android; kein MPEG-2, MP2, AC-3, E-AC-3 im Verzeichnis; Fehler mit Nicht-IDR-Vollbildern in Chrome offen. | belegt |
| B-20 | Chrome auf dem Rechner dekodiert AC-3 und E-AC-3 ab Werk nicht. | belegt |
| B-21 | MSE: Grenzen 100 bis 290 MB je Puffer nach Browser (Quelle undatiert). iPhone nur `ManagedMediaSource` ab iOS 17.1. MSE im Worker nicht in Firefox. | belegt |
| B-22 | libmedia: LGPL-3.0, 1.4.0 vom 29. November 2026; WASM-Decoder für AC-3, E-AC-3, MPEG-2; MP2 nicht genannt; Threads verlangen COOP/COEP. | belegt |
| B-23 | rtp2httpd: Bild über MSE, MP2 über WASM und WebAudio ohne AudioWorklet, läuft ohne HTTPS; Driftschleife 250 ms. GPL-2.0. | belegt |
| B-24 | Ein Vorbild für AC-3 über WASM neben MSE-Bild. | nicht gefunden |
| B-25 | libav.js: FFmpeg in WASM, eigene Auswahl der Decoder möglich; Hülle 0BSD, FFmpeg LGPL. | belegt |
| B-26 | go-astits und mediacommon: MIT; lesen und schreiben MPEG-TS. Eignung für Vollbild-Erkennung im Durchsatz eines Relays. | Lizenz belegt; Eignung nicht belegt |
| B-27 | FFmpeg braucht je Sender einen Prozess und analysiert den Strom vor dem Start. | nicht belegt (Fachwissen) |
| B-28 | Alle Zeiten: Start, Wechsel, CPU-Last, Grösse der WASM-Decoder. | nicht belegt, Stufe 0 |

## 4. Gewählt und warum

### 4.1 Server: eigenes Go-Relay (LTV-001)

- Der schnellste Weg ist der kürzeste: Pakete empfangen, im Ring halten, ab Startbild abgeben. Kein Prozess,
  keine Analyse, keine Segmente.
- Warmhalten kostet nur den Empfang. Mit FFmpeg kostete jeder warme Sender einen Prozess.
- Go liest die fremden Ströme speichersicher. Regel 3 (`os/exec` nur in `transcode`) bleibt unberührt.
- Preis: kein Umwandeln, keine Anpassung der Bitrate, Bild bis zu einem Vollbildabstand hinter dem Sender.
  Marco hat das mit LTV-001 und LTV-017 angenommen.
- **TS-Leser:** eigener, kleiner Leser im Paket `live/ts` (`04` Abschnitt 3). Er braucht nur Synchronisation,
  PAT, PMT, PCR, Zähler und das Erkennen von Vollbildern, und er darf im Durchsatz nichts kopieren.
  *Festlegung des Koordinators:* go-astits und mediacommon dienen als Vergleich in den Tests und als
  Rückfall, falls der eigene Leser in Stufe 0 an echten Strömen scheitert. Eine neue Abhängigkeit bekäme ein
  ADR.
- FFmpeg bleibt, wo es ist: für Filme. Live-TV ruft es nicht auf, auch nicht zum Prüfen der Formate
  (`live/probe` liest PMT und die Köpfe der Ströme selbst).

### 4.2 Android: Media3 mit Ton-Zusatz (LTV-006)

- Eine Engine für Filme und Fernsehen: gleiche Fähigkeitsmeldung, gleiche Tondurchleitung (ADR 0041), gleiche
  Tests, kein zweiter Fehlerraum.
- Media3 lässt den eigenen Netzleser und das Band zu (`DataSource`). Daran hängen Pause, Zeitmarken und der
  Wächter (`06` Abschnitt 4). Bei libVLC wurde dieser Zugang nicht gefunden (B-2).
- Was VLC schnell macht, liefert hier der Server: Start am Vollbild, PAT und PMT zuerst, Schub.
  Der Spieler muss nur noch wenig puffern (B-11) und das erste Bild sofort zeigen (B-12).
- Die Lücke von Media3 ist der Ton. Der FFmpeg-Tondecoder schliesst sie (B-7). Die Lücke beim Bild
  (MPEG-2 auf Handys, Zeilensprung) bleibt und ist mit LTV-017 angenommen.
- **Rückfall:** Verfehlt Media3 in Stufe 0 die Ziele aus LTV-019 deutlich, wird libVLC am selben Aufbau
  gemessen und Marco neu gefragt. Kein stiller Wechsel der Engine.

### 4.3 Browser: MSE mit eigenem Leser und WASM-Ton (LTV-007)

- MSE läuft in allen Zielbrowsern, auch ohne HTTPS, und auf dem iPhone ab iOS 17.1 (B-21). WebCodecs
  scheidet als Grundlage aus: nur mit HTTPS, nicht in Firefox auf Android, offene Fehler (B-19). Viele
  Installationen laufen im Heimnetz ohne HTTPS.
- Der Browser dekodiert das Bild selbst, mit Hardware. Der Server wandelt nichts um (LTV-002, LTV-007).
- Der eigene Leser im Worker gibt uns dasselbe Band wie in den Apps. Daran hängt die Pause.
- **Umpacker:** mpegts.js ist der Kandidat (B-18), weil es das Umpacken nach fMP4 gepflegt mitbringt.
  *Festlegung des Koordinators:* Es wird nur genommen, wenn es Bytes aus unserem Leser annimmt und den Ton
  abgeben kann; sonst ein eigener Umpacker für H.264, HEVC und AAC. Entscheid nach Stufe 0, festgehalten als
  Nachtrag zu ADR 0004 (zweiter Spieler neben hls.js).
- **WASM-Ton:** MP2 über einen kleinen MPEG-Audio-Decoder, AC-3 und E-AC-3 über einen eigenen Bau der
  FFmpeg-Decoder (B-25). libmedia als Ganzes wird nicht genommen: LGPL-3.0, eigener Spieler statt Baustein,
  Threads nur mit HTTPS (B-22).
- **Lizenz:** rtp2httpd ist Vorbild für den Aufbau, nicht Quelle für Code (GPL-2.0, B-23). Die WASM-Decoder
  sind LGPL und werden als eigene, austauschbare Datei ausgeliefert und auf der Lizenzseite genannt.
  Die Pflichten im Einzelnen sind nicht geprüft und gehören in das ADR.
- hls.js bleibt für durchgereichtes HLS (LTV-018), unverändert im leichten Bau. AC-3-Ton in solchen Sendern
  ist damit im Browser nicht spielbar (B-17); die Fähigkeitsmeldung zeigt es.

### 4.4 Neue Abhängigkeiten im Überblick

| Abhängigkeit | Wo | Lizenz | Braucht |
|---|---|---|---|
| FFmpeg-Tondecoder (`decoder-ffmpeg`, eigener Bau) | beide Android-Apps | Apache-2.0 und LGPL | ADR, Bau in der CI, Lizenzseite |
| WASM-Tondecoder (MP2; AC-3, E-AC-3) | Web | LGPL (FFmpeg), frei (MP2, zu wählen) | ADR, Bau in der CI, Lizenzseite |
| mpegts.js oder eigener Umpacker | Web | Apache-2.0 | Nachtrag zu ADR 0004 |
| Keine | Server | – | – |

## 5. Offen bis Stufe 0

Stufe 0 misst, bevor gebaut wird (LTV-019, LTV-021). Jede Zeile kann eine Wahl aus Abschnitt 4 kippen.

| Nr. | Frage | Betrifft | Kippt bei |
|---|---|---|---|
| O-1 | Zeit bis zum ersten Bild in Media3 am Schub, warm und kalt, gegen VLC am selben Sender | LTV-006 | Ziel aus LTV-019 klar verfehlt: libVLC messen |
| O-2 | Kleinster Startpuffer in Media3 ohne Stocken über 4 Stunden | LTV-006 | – (Wert festlegen) |
| O-3 | Decoder behalten oder neu anlegen beim Wechsel; verschiedene Bildraten | LTV-006 | – (Regel festlegen) |
| O-4 | Media3 an `discontinuity_indicator` und an Uhrsprüngen | LTV-006, F-3 | Hänger: Spieler bei Lücke neu vorbereiten |
| O-5 | H.264 mit Zeilensprung und MPEG-2-Bild auf Handys | LTV-017 | Viele Geräte betroffen: Marco neu fragen |
| O-6 | MP2 im FFmpeg-Tondecoder; Grösse des Zusatzes je Prozessorart | LTV-006 | MP2 fehlt: `mp2` eigens einbauen |
| O-7 | mpegts.js mit eigenem Leser und ohne Ton | LTV-007 | Geht nicht: eigener Umpacker |
| O-8 | Startzeit von MSE am Schub, je Browser | LTV-007, LTV-002 | Ziel verfehlt: Marco neu fragen (Ziel je Gerät) |
| O-9 | WASM-Ton: Grösse, CPU-Last auf dem Handy, Gleichlauf über 30 Minuten, Zeit bis Ton | LTV-007 | Gleichlauf nicht haltbar: Marco neu fragen |
| O-10 | AC-3 und E-AC-3 über MSE in Safari und Edge | LTV-007 | – (Weg je Browser festlegen) |
| O-11 | `ManagedMediaSource` auf dem iPhone, auch als installierte PWA | LTV-020 | iPhone nur eingeschränkt zusagen |
| O-12 | Eigener TS-Leser an echten Strömen: Vollbild-Erkennung für H.264, HEVC, MPEG-2; Durchsatz | LTV-001 | Scheitert: go-astits oder mediacommon |
| O-13 | Last des Servers je warmem Sender und je Zuschauer | LTV-005 | Obergrenzen aus `04` Abschnitt 9 anpassen |
| O-14 | Pflichten aus LGPL für den Zusatz in den Apps und im Web | 4.4 | Nicht erfüllbar: Marco neu fragen |
