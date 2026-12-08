# 13 Technologiebewertung

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: Auftrag Abschnitt B 17; LTV-001, LTV-006, LTV-007, LTV-017,
LTV-018; `01-analyse.md` Abschnitte 4, 9 und 10; `04-architektur.md`, `06-clients.md`. Fassung 2 arbeitet die
drei Prüfungen ein, nach den Beschlüssen in `anhang/pruefung-4-umsetzung.md` (R-01, R-02, R-04, R-06, R-10).

**Lesart:** «belegt» heisst: am 5. Dezember 2026 an einer abgerufenen Quelle nachgeprüft (Quelltext,
offizielle Dokumentation, Paketseite). «Nicht belegt» heisst: Fachwissen oder Rohbericht ohne Nachprüfung,
oder eine Schätzung. Gemessen ist nichts; alle Urteile zu Zeit und Last sind Schätzungen, bis Stufe 0 sie
misst. «Festlegung des Koordinators» heisst: von Marco nicht entschieden, hier vorgeschlagen.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): A-08 (mpegts.js verworfen, eigener Umpacker), K-20 (`MediaSource` bei geänderter
Spurmenge), K-21 (Start am IDR-Bild im Browser), K-24 (eigener Bau `avdec.wasm`). Stufe 0 ist geschlossen;
gemessen ist, was der Bericht nennt, das Übrige misst die Abnahme von Stufe 1 (`14` Abschnitt 6). Der Satz
«Gemessen ist nichts» oben gilt für Fassung 2. «Festlegung des Koordinators (Fassung 3)» steht in `02`
Abschnitt 4.4.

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
| Puffer als Zielverzögerung | Kleiner Startpuffer, der Schub aus dem Ring füllt ihn sofort. Danach hält jedes Gerät einen Zielvorrat (Kandidat 1,0 s) über eine Regelschleife des Abspieltempos (R-01). | `06` 1.3 und 2 |
| Robust gegen kaputte Ströme | Anders gelöst als in VLC: Der Server beendet bei jedem Bruch die Antwort, das Gerät stellt sofort einen neuen Abruf und beginnt wieder mit PAT, PMT und Vollbild (R-02). Kein Spieler muss einen Bruch im laufenden Strom verdauen. | `06` 1.2, `12` |
| Takt nach dem Sender | Der Server taktet nicht neu. **Berichtigt:** Die Geräte takten nicht nach der PCR. Media3 spielt nach der Uhr seines Tonausgangs, das `video`-Element nach der Systemuhr. Den Ausgleich zwischen der Uhr des Senders und der Uhr des Geräts leistet die Regelschleife über den Vorrat (R-01); VLC leistet ihn über die PCR. | `06` 1.3 |

Nicht übernommen: VLC als Programm oder Bibliothek (Abschnitt 4), der Puffer von 1000 ms als Startwartezeit,
das Entflechten im Programm (LTV-017: Zeilensprung wird durchgereicht). Der Zielvorrat von rund 1,0 s liegt
nahe am Wert von VLC, wird aber nach dem ersten Bild aufgebaut, nicht davor.

## 2. Bewertung

Noten: ++ sehr gut, + gut, o mittel, − schwach, −− ungeeignet. Die Noten sind Urteile des Koordinators auf
Grund der Belege in Abschnitt 3, keine Messwerte.

### 2.1 Spieler in den Android-Apps

| Kriterium | libVLC 3.7.8 | Media3 1.11.1 | libmpv | GStreamer |
|---|---|---|---|---|
| Wiedergabestart | ++ | + mit kleinem Startpuffer | + | + |
| Zapping | ++ | + (ein Spieler, Decoder behalten) | + | o |
| Stabilität | ++ an kaputten Strömen | + ; Brüche über einen neuen Abruf (R-02), kein Takt nach PCR (R-01) | + | + |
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

### 2.4 Wiedergabe-Engines der Plattform

Auch angesehen, weil der Auftrag sie nennt: die Spieler, die die Plattform ohne Bibliothek mitbringt.

| Engine | Urteil |
|---|---|
| Android `MediaPlayer` | Nimmt nur Adresse oder Datei, kein eigener Netzleser, kein Band, keine Kontrolle über Startpuffer und Decoder. Media3 ist der gepflegte Nachfolger. Ausgeschieden. (nicht belegt, Fachwissen) |
| `video`-Element mit Adresse | Spielt MPEG-TS über HTTP in keinem Zielbrowser ausser über HLS in Safari. Braucht ausserdem ein Geheimnis in der Adresse oder ein Cookie ohne `fetch`. Bleibt nur für durchgereichtes HLS in Safari. (nicht belegt, Fachwissen) |
| HLS-Spieler der Plattform (Safari, `HlsMediaSource`) | Für durchgereichtes HLS genutzt (LTV-018). Für den Hauptweg zu langsam: Segmente und Abstand zu Live. |
| `AVPlayer` | iOS-App ist Nicht-Ziel (LTV-020). |

### 2.5 Protokolle ausserhalb von F-12

F-12 schliesst RTSP, SRT und RTMP aus. Die Gründe, alle nicht belegt (Fachwissen):

| Protokoll | Warum nicht |
|---|---|
| RTSP | Eigener Zustandsautomat mit Aushandlung, RTP über UDP oder verschachtelt in TCP, Probleme hinter Adressumsetzung. Üblich bei Kameras, bei Senderlisten selten. Keine der Quellenarten des Auftrags braucht es. |
| SRT | Protokoll für die Zuführung zwischen Studios, nicht für die Abgabe an Kunden. Bräuchte eine neue Abhängigkeit im Server. |
| RTMP | Trägt FLV, kein MPEG-TS. Der Server müsste umpacken; das widerspricht LTV-001. |

Kommt eine echte Quelle mit einem dieser Protokolle, ist das eine neue Frage an Marco, kein stiller Ausbau.

## 3. Belege zu den tragenden Aussagen


| Nr. | Aussage | Stand |
|---|---|---|
| Q-1 | libVLC für Android: `libvlc-all` 3.7.8 vom 23. November 2026, LGPL 2.1; 4.0.0 nur als Vorschau. | belegt |
| Q-2 | Die Java-Bindung nimmt Adresse oder Dateideskriptor; eine eigene Datenquelle in Java wurde nicht gefunden. | belegt (negativ) |
| Q-3 | Grösse von libVLC je Prozessorart. Bekannt nur: `libvlc-all` 3.4.9 hat 79,5 MB für alle zusammen. | nicht belegt |
| Q-4 | libVLC entflechtet auch bei Hardware-Dekodierung. | nicht belegt |
| Q-5 | libVLC darf in geschlossene Apps (Aussage des Projekts von 2017); Pflichten der LGPL im Einzelnen. | belegt als Aussage; Pflichten nicht geprüft |
| Q-6 | Verbreitete IPTV-Apps nutzen ExoPlayer oder VLC. Einzig belegt: eine App liefert eine VLC-Engine mit. | sonst nicht belegt |
| Q-7 | Media3 `decoder-ffmpeg`: nur Ton, kein fertiges Paket, Bau mit dem NDK; `ac3`, `eac3`, `mp3` (deckt MP2). | belegt |
| Q-8 | Media3 hat kein Software-Modul für MPEG-2-Bild und kein Entflechten. | belegt |
| Q-9 | Android 17: MPEG-2 samt Entflechten Pflicht für Fernseher; H.264 und HEVC Pflicht für alle; MPEG-2 nicht für Handys; AC-3 und E-AC-3 für kein Gerät. | belegt (CDD) |
| Q-10 | `TsExtractor`: Flags für Nicht-IDR-Vollbilder; live nicht spulbar; DVB-Untertitel ja, Teletext nicht gefunden. | belegt |
| Q-11 | `DefaultLoadControl`: Start nach 1000 ms, nach Stocken 2000 ms, Puffer 50 s; alles einstellbar. | belegt |
| Q-12 | Media3 zeigt das erste Bild vor Wiedergabestart: internes Verhalten, keine dokumentierte Einstellung. | belegt |
| Q-13 | Decoder behalten: vier Stufen; gemeldete Störungen über Sender mit verschiedener Bildrate (androidx/media#2941). | belegt |
| Q-14 | 1080i-H.264 mit Bildverlusten auf manchen Geräten (google/ExoPlayer#7294). | belegt als Fehlerbericht |
| Q-15 | libmpv: kein offizielles Android-Paket, GPL ab Werk, LGPL mit eigenem Bau. | nicht belegt |
| Q-16 | GStreamer auf Android: gross, LGPL, eigener Bau der Bindung. | nicht belegt |
| Q-17 | hls.js: kein E-AC-3 in TS; AC-3 und HEVC nur im vollen Bau. Im Haus läuft 1.7.3 im leichten Bau (ADR 0004). | belegt |
| Q-18 | mpegts.js: Apache-2.0, 1.8.2 vom 14. August 2026; TS über HTTP; kein MPEG-2-Bild; MP2 nicht zugesagt; keine Prüfung mit `isTypeSupported`. | belegt |
| Q-19 | WebCodecs: nur mit HTTPS; `VideoDecoder` fehlt in Firefox auf Android; kein MPEG-2, MP2, AC-3, E-AC-3 im Verzeichnis; Fehler mit Nicht-IDR-Vollbildern in Chrome offen. | belegt |
| Q-20 | Chrome auf dem Rechner dekodiert AC-3 und E-AC-3 ab Werk nicht. | belegt |
| Q-21 | MSE: Grenzen 100 bis 290 MB je Puffer nach Browser (Quelle undatiert). iPhone nur `ManagedMediaSource` ab iOS 17.1. MSE im Worker nicht in Firefox. | belegt |
| Q-22 | libmedia: LGPL-3.0, 1.4.0 vom 29. November 2026; WASM-Decoder für AC-3, E-AC-3, MPEG-2; MP2 nicht genannt; Threads verlangen COOP/COEP. | belegt |
| Q-23 | rtp2httpd: Bild über MSE, MP2 über WASM und WebAudio ohne AudioWorklet, läuft ohne HTTPS; Driftschleife 250 ms. GPL-2.0. | belegt |
| Q-24 | Ein Vorbild für AC-3 über WASM neben MSE-Bild. | nicht gefunden |
| Q-25 | libav.js: FFmpeg in WASM, eigene Auswahl der Decoder möglich; Hülle 0BSD, FFmpeg LGPL. | belegt |
| Q-26 | go-astits und mediacommon: MIT; lesen und schreiben MPEG-TS. Eignung für Vollbild-Erkennung im Durchsatz eines Relays. | Lizenz belegt; Eignung nicht belegt |
| Q-27 | FFmpeg braucht je Sender einen Prozess und analysiert den Strom vor dem Start. | nicht belegt (Fachwissen) |
| Q-28 | Alle Zeiten: Start, Wechsel, CPU-Last, Grösse der WASM-Decoder. | nicht belegt, Stufe 0 |
| Q-29 | `TsExtractor` in `MODE_SINGLE_PMT`: liest nach der ersten PMT keine weitere; wertet `discontinuity_indicator` nicht aus; verwirft ein Paket mit gleichem Zählerstand wie das vorige als Doppel. | belegt (Bytecode Media3 1.11.1, `anhang/pruefung-1-architektur.md` K-2) |
| Q-30 | `MediaCodecRenderer` gibt den Decoder beim Zurücksetzen frei. Ob `setMediaSource` die Renderer zurücksetzt oder nur abschaltet. | erstes belegt (Bytecode), zweites nicht belegt |
| Q-31 | Media3 mit fortlaufendem Strom und das `video`-Element takten nicht nach der PCR; Quarze von Geräten weichen 20 bis 100 ppm ab. | nicht belegt (Fachwissen der Prüfung 1) |

## 4. Gewählt und warum

### 4.1 Server: eigenes Go-Relay (LTV-001)

- Der schnellste Weg ist der kürzeste: Pakete empfangen, im Ring halten, ab Startbild abgeben. Kein Prozess,
  keine Analyse, keine Segmente.
- Warmhalten kostet nur den Empfang. Mit FFmpeg kostete jeder warme Sender einen Prozess.
- Go liest die fremden Ströme speichersicher. Regel 3 (`os/exec` nur in `transcode`) bleibt unberührt.
- Preis: kein Umwandeln, keine Anpassung der Bitrate, Bild bis zu einem Vollbildabstand hinter dem Sender.
  Marco hat das mit LTV-001 und LTV-017 angenommen.
- **TS-Leser:** eigener, kleiner Leser im Paket `live/ts` (`04` Abschnitt 3). Er braucht nur Synchronisation,
  PAT, PMT, PCR (sie ist die Zeitbasis im Ring, R-05), Zähler und das Erkennen von Vollbildern nach den vier
  Regeln aus R-04, und er darf im Durchsatz nichts kopieren.
  *Festlegung des Koordinators:* go-astits und mediacommon dienen als Vergleich in den Tests und als
  Rückfall, falls der eigene Leser in Stufe 0 an echten Strömen scheitert. Eine neue Abhängigkeit bekäme ein
  ADR.
- FFmpeg bleibt, wo es ist: für Filme. Live-TV ruft es nicht auf, auch nicht zum Prüfen der Formate
  (`live/probe` liest PMT und die Köpfe der Ströme selbst).

### 4.2 Android: Media3 mit Ton-Zusatz (LTV-006)

- Eine Engine für Filme und Fernsehen: gleiche Fähigkeitsmeldung, gleiche Tondurchleitung (ADR 0041), gleiche
  Tests, kein zweiter Fehlerraum.
- Media3 lässt den eigenen Netzleser und das Band zu (`DataSource`). Daran hängen Pause, Zeitmarken und der
  Wächter (`06` Abschnitt 4). Bei libVLC wurde dieser Zugang nicht gefunden (Q-2).
- Was VLC schnell macht, liefert hier der Server: Start am Vollbild, PAT und PMT zuerst, Schub.
  Der Spieler muss nur noch wenig puffern (Q-11) und das erste Bild sofort zeigen (Q-12).
- Die Lücke von Media3 ist der Ton. Der FFmpeg-Tondecoder schliesst sie (Q-7). Die Lücke beim Bild
  (MPEG-2 auf Handys, Zeilensprung) bleibt und ist mit LTV-017 angenommen.
- Was Media3 im fortlaufenden Strom nicht kann (neue PMT, `discontinuity_indicator`, Takt nach PCR; Q-29,
  Q-31), verlangt die Architektur nicht mehr von ihm: Brüche beenden die Antwort (R-02), den Takt hält die
  Regelschleife (R-01). Offen ist die Wechselmechanik, mit der der Decoder bleibt (Q-30, R-10).
- **Rückfall:** Verfehlt Media3 in Stufe 0 die Ziele aus LTV-019 deutlich, wird libVLC am selben Aufbau
  gemessen und Marco neu gefragt. Kein stiller Wechsel der Engine.

### 4.3 Browser: MSE mit eigenem Leser und WASM-Ton (LTV-007)

- MSE läuft in allen Zielbrowsern, auch ohne HTTPS, und auf dem iPhone ab iOS 17.1 (Q-21). WebCodecs
  scheidet als Grundlage aus: nur mit HTTPS, nicht in Firefox auf Android, offene Fehler (Q-19). Viele
  Installationen laufen im Heimnetz ohne HTTPS.
- Der Browser dekodiert das Bild selbst, mit Hardware. Der Server wandelt nichts um (LTV-002, LTV-007).
- Der eigene Leser im Worker gibt uns dasselbe Band wie in den Apps. Daran hängt die Pause.
- Eine `MediaSource` je Besuch; Wechsel und Bruch leeren die `SourceBuffer` und setzen neu auf. Das alte Bild
  hält ein `canvas` (R-10, `06` Abschnitt 3). Ändert sich beim Wechsel die Menge der Spuren in MSE, kommt eine
  neue `MediaSource`; `currentTime` wird erst gesetzt, wenn jede `SourceBuffer` Daten des neuen Senders hat
  (Befund K-20 aus Stufe 0).
- **Umpacker:** mpegts.js war der Kandidat (Q-18), weil es das Umpacken nach fMP4 gepflegt mitbringt.
  *Festlegung des Koordinators:* Es wird nur genommen, wenn es Bytes aus unserem Leser annimmt und den Ton
  abgeben kann; sonst ein eigener Umpacker für H.264, HEVC und AAC. Stufe 0 hat entschieden: Es gibt den Ton
  nicht ab und bricht bei AC-3 in Chromium ab (A-08 hält nicht). Gewählt ist der eigene Umpacker (am Aufbau
  rund 330 Zeilen), festgehalten als Nachtrag zu ADR 0004 (zweiter Spieler neben hls.js). Er beginnt im
  Browser am IDR-Bild (Befund K-21 aus Stufe 0, `06` Abschnitt 3).
- **WASM-Ton:** ~~MP2 über einen kleinen MPEG-Audio-Decoder, AC-3 und E-AC-3 über einen eigenen Bau der
  FFmpeg-Decoder (Q-25).~~ Seit Fassung 3 ein einziger eigener Bau `avdec.wasm` aus FFmpeg für MP2, AC-3 und
  E-AC-3, als eigene, austauschbare Datei; fertige Pakete nur für die Messung (Festlegung des Koordinators,
  Fassung 3, Befund K-24 aus Stufe 0; `06` Abschnitt 3.1). libmedia als Ganzes wird nicht genommen:
  LGPL-3.0, eigener Spieler statt Baustein, Threads nur mit HTTPS (Q-22).
- **Lizenz:** rtp2httpd ist Vorbild für den Aufbau, nicht Quelle für Code (GPL-2.0, Q-23). Die WASM-Decoder
  sind LGPL und werden als eigene, austauschbare Datei ausgeliefert und auf der Lizenzseite genannt.
  Die Pflichten im Einzelnen sind nicht geprüft und gehören in das ADR.
- hls.js bleibt für durchgereichtes HLS (LTV-018), unverändert im leichten Bau. AC-3-Ton in solchen Sendern
  ist damit im Browser nicht spielbar (Q-17); die Fähigkeitsmeldung zeigt es.

### 4.4 Neue Abhängigkeiten im Überblick

| Abhängigkeit | Wo | Lizenz | Braucht |
|---|---|---|---|
| FFmpeg-Tondecoder (`decoder-ffmpeg`, eigener Bau) | beide Android-Apps | Apache-2.0 und LGPL | ADR, Bau in der CI, Lizenzseite, Pflege nach `11` S-60 |
| WASM-Tondecoder `avdec.wasm` (MP2, AC-3, E-AC-3; eigener Bau aus FFmpeg) | Web | LGPL 2.1 oder später (FFmpeg) | ADR, Bau in der CI, Lizenzseite, Pflege nach `11` S-61 |
| eigener Umpacker (mpegts.js verworfen, A-08) | Web | eigener Code | Nachtrag zu ADR 0004 |
| Keine | Server | – | – |

## 5. Offen bis Stufe 0

*Seit LTV-024 geschlossen:* Stufe 0 ist am 8. Dezember 2026 geschlossen, mit dem Stand des Berichts vom 7. Dezember 2026
(`docs/perf/live-tv-stufe-0.md`);
was offen blieb, misst die Abnahme von Stufe 1 (`14` Abschnitt 6, AK-1-23 bis AK-1-34). Der folgende Text
bleibt als Stand der Fassung 2.

Stufe 0 misst, bevor gebaut wird (LTV-019, LTV-021). Die Annahmen stehen in einer einzigen Liste:
`14-messung-test-abnahme.md` Abschnitt 3.2 (A-01 bis A-28). Jede Zeile dort nennt, welche Wahl aus
Abschnitt 4 sie kippen kann. Die Fragen O-1 bis O-14 aus Fassung 1 sind dort aufgegangen:

| Früher | Jetzt | Früher | Jetzt |
|---|---|---|---|
| O-1 | A-01 | O-8 | A-07 |
| O-2 | A-03 | O-9 | A-09 |
| O-3 | A-05 | O-10 | A-10 |
| O-4 | A-04 | O-11 | A-11 |
| O-5 | A-13 | O-12 | A-15 |
| O-6 | A-14 | O-13 | A-21 |
| O-7 | A-08 | O-14 | A-22 |
