# 06 Clients und Spieler

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: LTV-002, LTV-006, LTV-007, LTV-009, LTV-017, LTV-018, F-1,
F-2, F-3, F-5, F-8, F-10; `04-architektur.md`, `05-senderwechsel.md`; Nachprüfungen in `01-analyse.md`
Abschnitte 9 und 10. Fassung 2 arbeitet die drei Prüfungen ein, nach den Beschlüssen R-01 bis R-15 in
`anhang/pruefung-4-umsetzung.md`. Zeiten und Grössen sind Schätzungen, bis Stufe 0 sie misst. «Festlegung des
Koordinators» heisst: von Marco nicht entschieden, hier vorgeschlagen.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-1 und K-2 (Bruch, Ende einer Störung), K-6 (Bildrate), K-8 und K-26 (grosser
Vorrat, Obergrenze), K-20 (Spurmenge in MSE), K-21 (offene Bildgruppen im Browser), K-22 (kalter Tonstart
mit WASM-Ton), K-23 (Gesamtgrenze des Bildtempos), K-24 (eigener WASM-Decoder); dazu das Ergebnis von A-08
(eigener Umpacker). Stufe 0 ist geschlossen. Wo dieses Papier sagt, Stufe 0 messe oder prüfe etwas, gilt:
Gemessen ist, was der Bericht nennt; das Übrige misst die Abnahme von Stufe 1 (`14` Abschnitt 6).
«Festlegung des Koordinators (Fassung 3)» steht in `02` Abschnitt 4.4.

## 1. Was für alle drei Geräte gilt

| Thema | Regel |
|---|---|
| Spieler | Ein Spieler je Besuch von Live-TV. Er entsteht beim Öffnen und bleibt über jeden Senderwechsel bestehen. |
| Abruf | `GET …/stream.ts` nach `04` Abschnitt 3.3; `list=` und `dir=` nach `05` Abschnitt 2. Das Gerät liest die Antwort selbst und reicht die Bytes an den Spieler. Jeder Senderwechsel ist ein neuer Abruf; eine Reserveverbindung gibt es nicht. Endet eine Antwort, stellt das Gerät sofort einen neuen Abruf (Abschnitt 1.2). |
| Leser und Spieler getrennt | Ein Leser nimmt die Bytes im Takt des Senders ab, gleich was der Spieler tut. Dazwischen liegt das **Band** (Abschnitt 4). So bremst eine Pause nie den Server. |
| Bild beim Wechsel | Senderleiste sofort, altes Bild abgedunkelt, bis das neue da ist (F-10). Der alte Ton endet mit dem Tastendruck. |
| Vorrat und Tempo | Jedes Gerät hält einen Zielvorrat vor der Abspielstelle und regelt dafür das Abspieltempo zwischen 0,98 und 1,02 (Abschnitt 1.3, R-01). Im Live-Betrieb ist der Vorrat nach oben begrenzt: Zielvorrat plus 15 s (Abschnitt 1.3). |
| Zeitmarken | t0 bis t4 nach `05` Abschnitt 7, nach dem ersten Bild an den Server, ohne auf die Antwort zu warten. Ob der Sender warm war, merkt der Server selbst. |
| Tonspuren | Alle Tonspuren kommen im Strom an (F-1). Das Gerät wählt die Spur in der Sprache des Profils, sonst die erste. Die Wahl im Vollbild merkt sich das Gerät je Sender und Profil. *Festlegung des Koordinators:* Der Merker liegt im Gerät, nicht im Server; es gibt dafür keine Spalte und keine Operation. |
| Untertitel | DVB-Untertitel in den Apps ab Stufe 1, ab Werk aus. Browser und Teletext nach F-2. |
| Zeilensprung | Wird gezeigt, wie das Gerät ihn dekodiert (LTV-017). Kein Filter im Gerät. |
| «Schaust du noch?» (F-4) | Die Frage stellt und vollzieht nur das Gerät: an einem Zugang mit Limit nach 4 Stunden ohne Bedienung, 60 Sekunden lang, dann beendet das Gerät den Abruf. Der Server schliesst nicht von selbst (*Festlegung des Koordinators*, R-13). |

### 1.1 Fähigkeitsmeldung

Das Gerät meldet beim Öffnen von Live-TV, was es dekodieren kann. Der Server entscheidet daraus je Sender
«spielbar» oder «auf diesem Gerät nicht verfügbar» (LTV-017, Regel 12). Die Meldung erweitert die bestehende
`PlaybackCapabilities` (ADR 0041); die Operation steht in `10`.

| Feld | TV-App und Handy-App | Browser |
|---|---|---|
| Bild: H.264, HEVC, MPEG-2 | `MediaCodecList` | `MediaSource.isTypeSupported` |
| Ton: AAC | `MediaCodecList` | `isTypeSupported` |
| Ton: AC-3, E-AC-3, MP2 | immer ja (Decoder des Geräts oder FFmpeg-Zusatz) | ja (MSE oder WASM); bei durchgereichtem HLS nur, was der HLS-Spieler kann |
| Durchgereichtes HLS (ab Stufe 4) | ja | ja |

Der Server prüft die Formate aller Sender im Hintergrund nach (Multicast und Zugänge ohne Limit), sonst beim
ersten Empfang. Ein Sender, dessen Formate er noch nicht kennt, gilt als spielbar. Scheitert er im Gerät,
meldet das Gerät den Fehler mit den Zeitmarken; die Diagnose zeigt ihn.

### 1.2 Brüche und Störung aus Sicht des Geräts (F-3, R-02)

Für das Gerät gibt es nur eine Regel: **Endet die Antwort, stellt es sofort einen neuen Abruf.** Der Server
beendet die Antwort bei jedem Bruch (Störung der Quelle, Ersatzquelle, neue PMT, Bruch in einer HLS-Kette,
zu langsamer Zuschauer). Der neue Abruf beginnt wie jeder andere mit PAT, PMT und Startbild. Das Gerät muss
deshalb weder ein `discontinuity_indicator` noch eine neue PMT im laufenden Strom verstehen, und der Server
sendet keine Leerpakete als Lebenszeichen. Die ganze Zeitfolge steht in `12` Abschnitt 2.

| Lage | Verhalten |
|---|---|
| Antwort endet (Bruch) | Sofort neuer Abruf auf demselben Spieler, wie bei einem Senderwechsel auf denselben Sender. Das letzte Bild bleibt stehen (F-10). Die Senderleiste erscheint nicht. Ohne neuen Inhalt (zu langsamer Zuschauer) ist der neue Abruf ein warmer Start; mit neuem Inhalt (neue PMT, Wechsel der Quelle, Ersatzquelle) wartet er auf das nächste Vollbild (LTV-024, Befund K-1 aus Stufe 0; Ziele in `14` Abschnitt 1.1). |
| Der neue Abruf liefert noch nichts | Der Server hält ihn offen, bis wieder ein Vollbild im Ring steht. Nach 2 s ohne Bild zeigt das Gerät ein kleines Ladezeichen, keinen Text. |
| 10 s ohne Bild | Meldung «Sender im Moment nicht erreichbar» über dem stehenden Bild, mit «Anderen Sender wählen». Senderwechsel bleibt möglich. |
| 15 s ohne ein Byte auf einem Abruf | Der Wächter bricht den Abruf ab und stellt ihn sofort neu, auch wenn der Server den Abruf nur offen hält (gestörter Sender, langsamer kalter Start). Der Spieler hängt nie. Die 5 Minuten zählt der Server je Sender, nicht je Abruf (`12` Abschnitt 2). |
| Abruf scheitert an Netz oder Server | Neuer Abruf sofort, dann nach 1, 2 und 5 s, danach alle 5 s (gleicher Takt wie im Server). |
| Antwort `503 live_source_down` | Der Server hat den Empfänger nach 5 Minuten Störung beendet. Ein Abruf, der schon wartete, endet dabei ohne Daten wie ein Bruch; erst der neue Abruf bekommt sofort `503` (Befund K-2 aus Stufe 0, `12` Abschnitt 2). Das Gerät bleibt bei der Meldung und stellt nicht mehr von selbst neu; ein Tastendruck versucht es wieder. |
| Spieler meldet einen Fehler | Spieler mit denselben Daten neu vorbereiten; beim zweiten Fehler in 10 s neuer Abruf (*Festlegung des Koordinators*). |
| Antwort 404, `403 watch_limit_reached`, `409 live_source_full`, `409 live_unplayable`, `409 sandbox` | Kein Wiederholen. Anzeige nach `09` Abschnitt 4.4. |

Der Wächter misst ankommende Bytes auf dem Abruf, nicht den Zustand des Spielers. Ein Spieler, der Daten
bekommt und trotzdem 5 s kein Bild zeigt, wird neu vorbereitet.

### 1.3 Vorrat und Abspieltempo (R-01)

Der Server liefert nach dem Schub im Takt des Senders. Das Gerät spielt mit seiner eigenen Uhr. Ohne
Regelung wäre der Vorrat so gross wie das Alter des Startbilds, bei jedem Wechsel zufällig, und liefe mit der
Abweichung der beiden Uhren leer oder voll. Weder Media3 (fortlaufender Strom ohne Live-Fenster) noch das
`video`-Element takten nach der PCR.

- **Vorrat** heisst: Medienzeit zwischen der Abspielstelle und dem Ende des Empfangenen (Band plus Puffer
  des Spielers).
- **Zielvorrat:** Kandidat 1,0 s. Stufe 0 hat 0,5, 1,0 und 1,5 s am Aufbau gemessen (Bericht, A-03); je Gerät
  und Quellenart (Multicast, Xtream, HLS-Kette) misst ihn die Abnahme von Stufe 1, und Marco bestätigt ihn
  dort (Lesart des Koordinators aus LTV-024).
- **Start:** Das erste Bild erscheint, sobald es dekodiert ist; der Startpuffer bleibt klein (Abschnitt 2).
  Die Regelschleife bringt den Vorrat danach auf den Zielvorrat.
- **Regelschleife:** Sie vergleicht den Vorrat mit dem Zielvorrat und stellt das Abspieltempo zwischen 0,98
  und 1,02. Zu kleiner Vorrat: langsamer. Zu grosser Vorrat: schneller, der Abstand zu Live sinkt. Im
  Gleichgewicht gleicht sie die Abweichung zwischen der Uhr des Senders und der Uhr des Geräts aus.
  *Festlegung des Koordinators:* Tempo 1,00, solange der Vorrat höchstens 100 ms vom Ziel abweicht; die
  Grenzen 0,98 und 1,02 ab 500 ms Abweichung.
- **Grosser Vorrat** (Festlegung des Koordinators, Fassung 3, Befund K-8 aus Stufe 0; bei der Abnahme von
  Stufe 1 an echten Geräten zu messen): Unterhalb der Obergrenze springt das Gerät nicht; es regelt mit Tempo
  bis 1,02. Nach dem Wechsel auf einen Sender mit langem Vollbildabstand liegt der Zuschauer deshalb einige
  Minuten weiter hinter Live, bei 8 s Vollbildabstand rund 6 Minuten bis zum Zielvorrat (in Kauf genommen).
  Ein Sprung kann nur auf einem Vollbild landen und brächte den Vorrat bei langem Vollbildabstand nicht
  näher ans Ziel.
- **Obergrenze** (Festlegung des Koordinators, Fassung 3, Befund K-26 aus Stufe 0; bei der Abnahme von
  Stufe 1 an echten Geräten zu messen): Im Live-Betrieb gilt für den Vorrat (Band plus Puffer des Spielers)
  die Obergrenze Zielvorrat plus 15 s. Darüber stellt das Gerät einen neuen Abruf am Kopf, zählt das als
  Unterbrechung und meldet es. Die Grenze gilt nicht bei Pause und Zeitversatz (Stufe 3). 15 s liegt über
  dem grössten erwarteten Startvorrat (Vollbildabstand bis 10 s nach `05` Abschnitt 1, plus 0,5 s; am Aufbau
  gemessen bis 8 s), damit ein neuer Abruf nicht sofort wieder über
  der Grenze liegt. Sie fängt ein Gerät, das selbst mit 1,02 zu langsam spielt (`05` Abschnitt 5).
- **Leerer Vorrat:** Der Spieler hält an und läuft weiter, sobald der halbe Zielvorrat da ist. Das Gerät
  zählt es als Unterbrechung (`14` Abschnitt 2).
- **Zeitversatz:** Nach einer Pause ruht die Schleife; der Vorrat ist dann der Zeitversatz (Abschnitt 4).
- «Live» bleibt ein neuer Abruf.

| Plattform | Stellgrösse |
|---|---|
| Apps | `ExoPlayer.setPlaybackParameters`; Media3 dehnt den Ton dabei ohne Änderung der Tonhöhe. Eigene Schleife, einmal je Sekunde: Die Live-Regelung von Media3 setzt ein Live-Fenster voraus, das ein fortlaufender TS-Strom nicht hat (nicht belegt; Stufe 0 prüft). |
| Apps mit Tondurchleitung an einen Verstärker | Das Tempo lässt sich nicht verändern. *Festlegung des Koordinators:* Dort hält das Gerät bei leerem Vorrat kurz an und stellt bei zu grossem Vorrat (Zielvorrat plus 2 s) einen neuen Abruf. Stufe 0 misst, wie oft das in vier Stunden geschieht (seit LTV-024 die Abnahme von Stufe 1, AK-1-27). Offen bei langem Vollbildabstand: Abschnitt 6. |
| Browser, Ton über MSE | `video.playbackRate`; der Browser hält die Tonhöhe. |
| Browser, Ton über WASM | Eine gemeinsame Schleife mit der Driftregelung (Abschnitt 3.1). |

## 2. TV-App und Handy-App (LTV-006)

Ein gemeinsames Modul `android/core/live` für beide Apps. Engine ist Media3 1.11.1, wie für Filme.

```mermaid
flowchart LR
  S[Server] -->|HTTP, MPEG-TS| L[Leser, eigener Thread, OkHttp]
  L --> B[Band: Arbeitsspeicher, nach Pause Ringdatei]
  B --> D[eigene DataSource]
  D --> X[ProgressiveMediaSource mit TsExtractor]
  X --> V[Bild: MediaCodec]
  X --> A[Ton: MediaCodec, sonst FFmpeg-Tondecoder]
```

| Baustein | Auslegung |
|---|---|
| Spieler | Ein `ExoPlayer` je Besuch; die Oberfläche bleibt, das letzte Bild bleibt stehen. Für den Senderwechsel gibt es zwei Kandidaten (R-10): (a) `setMediaSource` und `prepare` auf demselben Spieler; (b) die neue Quelle als nächsten Eintrag der Wiedergabeliste anhängen und dorthin springen. Stufe 0 misst an TV-Box und Handy, bei welchem der Decoder bleibt und welcher schneller ist; die schnellere Variante wird hier Regel. |
| Leser | Eigener Thread auf dem gemeinsamen OkHttp-Client. Er liest die Antwort ohne Pause und schreibt ins Band. Er kennt den Spieler nicht. |
| `DataSource` | Liest aus dem Band. Länge unbekannt, nicht spulbar; Spulen geschieht über das Band (Abschnitt 4). |
| Auspacken | `ProgressiveMediaSource` mit einer Fabrik, die nur den `TsExtractor` liefert: kein Durchprobieren anderer Formate. Modus `MODE_SINGLE_PMT` (Vorgabe). In diesem Modus liest der `TsExtractor` nach der ersten PMT keine weitere und wertet `discontinuity_indicator` nicht aus (am Bytecode von Media3 1.11.1 geprüft, `anhang/pruefung-1-architektur.md` K-2). Beides braucht er nicht: Bei jedem Bruch endet die Antwort (Abschnitt 1.2). |
| Flags | `FLAG_ALLOW_NON_IDR_KEYFRAMES` (der Server startet auch an Vollbildern, die kein IDR sind; R-04), `FLAG_IGNORE_SPLICE_INFO_STREAM`. `FLAG_DETECT_ACCESS_UNITS` je nach Quelle; das klärt Stufe 0. |
| Startpuffer | `DefaultLoadControl` mit `bufferForPlaybackMs` klein statt 1000 ms (Vorgabe, belegt). Kandidat 100 bis 250 ms; nach leerem Vorrat der halbe Zielvorrat. Der Schub füllt den Puffer sofort; den Zielvorrat stellt danach die Regelschleife her (Abschnitt 1.3). Die Werte misst Stufe 0. |
| Obergrenze Puffer | Höchstens 15 s und fest in Bytes, damit hohe Bitraten den Speicher nicht füllen. |
| Erstes Bild | Media3 zeigt das erste dekodierte Bild vor dem Start der Wiedergabe. Das ist internes Verhalten, keine dokumentierte Einstellung (belegt); Stufe 0 misst es. |
| Decoder behalten | Eigene Prüfung über `canReuseCodec`: behalten bei gleichem Codec, Profil, Bildgrösse und gleicher Bildrate, sonst neu anlegen. Die Bildrate nimmt das Gerät aus der Senderliste (Prüfung des Servers, `10` Abschnitt 4.1), weil Media3 aus dem TS-Leser keine liefert (`Format.frameRate = -1`; Befund K-6 aus Stufe 0, Festlegung des Koordinators, Fassung 3); kennt der Server sie noch nicht, entscheidet die Prüfung ohne Bildrate. Am Emulator behielt Media3 den Decoder auch zwischen 50p und 25i; ob das an den Geräten stört, misst die Abnahme von Stufe 1 (A-05). Grund: gemeldete Störungen beim Behalten über verschiedene Bildraten (belegt). `MediaCodecRenderer` gibt den Decoder beim Zurücksetzen frei; ob ein Ersetzen der Quelle die Renderer nur abschaltet oder zurücksetzt, ist nicht belegt und entscheidet über 0 oder 50 bis 300 ms je Wechsel. Deshalb die zwei Kandidaten in der Zeile «Spieler». |
| Ton | `MediaCodec` zuerst, auch für die Durchleitung an einen Verstärker (ADR 0041). Fehlt dem Gerät der Decoder, übernimmt der FFmpeg-Tondecoder (Erweiterungs-Renderer hinter den Geräte-Renderern). |
| Untertitel | DVB-Untertitel über den `TsExtractor` (belegt). Teletext kennt Media3 nicht (Schluss aus dem Quelltext). |
| Verbindung | Jeder Wechsel ist ein neuer Abruf. Mit TLS spricht OkHttp HTTP/2 und kann den Abruf als neuen Strom auf der bestehenden Verbindung führen; ohne TLS nimmt er eine Verbindung aus dem Pool oder baut eine neue. Ob beim schnellen Durchschalten HTTP/2 oder eine eigene Verbindung je Abruf schneller ist (Reste eines abgebrochenen Schubs auf derselben Verbindung), misst Stufe 0. Eine Reserveverbindung gibt es nicht. |
| Durchgereichtes HLS | Ab Stufe 4. Derselbe Spieler, `HlsMediaSource` aus dem vorhandenen Modul. Der Server nennt den Weg je Sender in der Senderliste. |
| Direktweg (F-8) | Adresse und Kopfzeilen aus `GET …/direct`; der Server antwortet nur über TLS, nur Profilen ohne Altersgrenze und nie für Xtream-Quellen (`11` S-06), sonst nimmt die App den Server. Eigener OkHttp-Client **ohne** Slouchcat-Anmeldung, damit das Bearer-Token nie zur Quelle geht. Danach dieselbe Kette; HLS-Adressen über `HlsMediaSource`. Kein Start am Vollbild; den Vorrat füllt die Regelschleife. |

### 2.1 FFmpeg-Tondecoder

- Media3 `decoder-ffmpeg` dekodiert nur Ton und kommt nicht als fertiges Paket (belegt). Die App baut es mit
  dem NDK, mit `ac3`, `eac3` und `mp3`; `mp3` deckt laut Formatseite auch MP2. Stufe 0 prüft MP2 am Gerät.
- Der Bau läuft in der CI aus einer festgehaltenen FFmpeg-Fassung mit geprüfter Prüfsumme; die Apps binden das
  Ergebnis als Bibliothek ein. Kein Bau auf dem Entwicklerrechner nötig.
- Der Decoder liest fremde Bytes im Prozess der App. Gebaut wird deshalb nur mit den nötigen Decodern, ohne
  Demuxer und ohne Netz, mit den Schutzschaltern des Übersetzers; Sicherheitsmeldungen werden innert
  14 Tagen nachgezogen (`11` S-60).
- FFmpeg wird ohne GPL-Teile gebaut (LGPL) und als eigene, austauschbare `.so` ausgeliefert; die Lizenzseite
  der App nennt es. Die genauen Pflichten sind nicht belegt und gehören in das ADR zu dieser Abhängigkeit.
- AC-3 und E-AC-3 sind auf Android für kein Gerät Pflicht (belegt). Ohne den Zusatz blieben Sender auf vielen
  Handys stumm.


### 2.2 Bedienung im Vollbild

*Festlegung des Koordinators* auf Grundlage von LTV-015. `TvRemoteKeys` kennt Kanal- und Zifferntasten heute
nicht und wird erweitert.

| Aktion | TV-App | Handy-App |
|---|---|---|
| Sender hoch, runter | Kanal +/−, Steuerkreuz hoch/runter | Wischen hoch, runter |
| Schnellliste | OK | Tippen, dann Listenknopf |
| Nummer | Zifferntasten | über die Schnellliste |
| Letzter Sender | Taste «Last», sonst Knopf in der Leiste | Knopf in der Leiste |
| Pause, Weiter | Play/Pause | Tippen, dann Knopf |
| Spulen im Gespeicherten | Links, Rechts, FF, Rewind (nur zeitversetzt) | Ziehen an der Zeitleiste |
| Live | Knopf in der Leiste | Knopf in der Leiste |
| Hinaus | Zurück: erst Leiste zu, dann hinaus | Zurück |

Die Handy-App zeigt Live-TV nur im Vordergrund: kein Bild-in-Bild, kein Ton im Hintergrund. *Festlegung des
Koordinators:* Verlässt man die App, endet der Abruf sofort und das Gespeicherte wird gelöscht. Das gibt den
Platz beim Anbieter frei.

## 3. Browser (LTV-007)

```mermaid
flowchart LR
  S[Server] -->|fetch, MPEG-TS| W
  subgraph W[Worker]
    L[Leser] --> B[Band: Arbeitsspeicher, nach Pause OPFS]
    B --> T[TS-Leser: PAT, PMT, PES]
    T --> U[Umpacker nach fMP4]
    T --> C[WASM-Tondecoder]
  end
  U -->|Bild, AAC-Ton| M[MSE, video-Element]
  C -->|PCM| WA[WebAudio]
  M -. Driftregelung .- WA
```

| Baustein | Auslegung |
|---|---|
| Worker | `fetch` mit Sitzungs-Cookie, `AbortController` für den Abbruch. Leser, Band, TS-Leser, Umpacker und Tondecoder laufen im Worker; der Hauptfaden zeichnet nur. |
| TS-Leser | Eigener, kleiner Leser: Synchronisation, PAT, PMT, Zusammensetzen der PES-Pakete. Er nennt Bild- und Tonformat, bevor etwas an MSE geht, und rechnet den Überlauf der Zeitstempel (33 Bit, nach rund 26,5 Stunden) selbst. |
| Umpacker | ~~Kandidat mpegts.js 1.8.2~~: Stufe 0 hat ihn verworfen (A-08 hält nicht: gibt den Ton nicht ab, bricht bei AC-3 in Chromium ab). Es gilt der Rückfall: ein eigener Umpacker für H.264, HEVC und AAC nach fMP4 (am Aufbau rund 330 Zeilen). Beginnt der Strom an einem Vollbild ohne geschlossene Gruppe, verwirft der Umpacker die Bilder, die auf Bilder vor dem Start verweisen (R-04). *Festlegung des Koordinators (Fassung 3, Befund K-21 aus Stufe 0):* Das genügt in Chromium für H.264 mit offenen Bildgruppen nicht (rund ein Drittel der Starts endete mit einem Dekodierfehler bis zum nächsten Vollbild). Der Browser beginnt deshalb am IDR-Bild, wo sein Leser es im Schub erkennt. Ein Dekodierfehler vor dem ersten Bild gilt als «warten auf das nächste Vollbild», nicht als Fehlschlag: kein neuer Abruf, keine Meldung. An echten Sendern misst das die Abnahme von Stufe 1 (AK-1-28). |
| Prüfung vor dem Anhängen | `MediaSource.isTypeSupported` für jedes Bild- und Tonformat. mpegts.js prüft das selbst nicht und meldet sonst nur einen Fehler (belegt). |
| MSE | `MediaSource` im Hauptfaden (im Worker fehlt es in Firefox; belegt). Auf dem iPhone `ManagedMediaSource` ab iOS 17.1 mit ausgeschalteter Fernwiedergabe (belegt). **Eine `MediaSource` je Besuch von Live-TV** (R-10), solange die Spurmenge gleich bleibt. *Festlegung des Koordinators (Fassung 3, Befund K-20 aus Stufe 0):* Ändert sich beim Wechsel die Menge der Spuren in MSE (etwa Ton über MSE bei AAC, über WASM bei MP2 oder AC-3), legt die Seite eine neue `MediaSource` an; Chromium verweigert sonst `addSourceBuffer` nach dem ersten Anhängen. |
| Senderwechsel und Bruch | Die `SourceBuffer` bleibt: `abort`, `remove` des Gepufferten, neues Init-Segment, `timestampOffset` neu, bei anderem Codec `changeType`. `currentTime` setzt die Seite erst, wenn jede `SourceBuffer` Daten des neuen Senders hat; sonst hängt Chromium (Befund K-20 aus Stufe 0). Stufe 0 hat das gegen eine neue `MediaSource` je Wechsel gemessen: beide Wege liegen im Ziel; in Chromium ist dieselbe `SourceBuffer` schneller (p90 43 gegen 165 ms), in Firefox die neue `MediaSource` (Median 38 gegen 83 ms). Ohne Safari ist keine Regel gewählt; die Abnahme von Stufe 1 misst Safari, dann wird die schnellere Variante je Browser Regel (A-06). |
| Stehendes Bild (F-10) | Vor dem Leeren kopiert die Seite das letzte Bild in ein `canvas` über dem Video und dunkelt es ab. Es verschwindet mit dem ersten neuen Bild. So bleibt das alte Bild auch dann stehen, wenn das `video`-Element beim Leeren schwarz wird. |
| Ton, den der Browser kann | AAC als fMP4 über MSE. Das `video`-Element hält Bild und Ton selbst gleich. *Festlegung des Koordinators* (Zusatz zu LTV-007): Auch AC-3 und E-AC-3 gehen über MSE, wo `isTypeSupported` es bejaht; der WASM-Decoder bleibt für alle anderen Fälle. |
| Ton sonst | AC-3, E-AC-3, MP2: WASM-Decoder im Worker, Ausgabe als PCM über WebAudio. |
| Pufferpflege | Hinter der Abspielstelle bleiben 10 s, älteres wird entfernt. Vor der Abspielstelle höchstens 10 s; mehr bleibt im Band. Bei `QuotaExceededError` entfernen und erneut anhängen. Auf dem iPhone auf `bufferedchange` reagieren. |
| Durchgereichtes HLS | hls.js wie für Filme; Safari nativ. |
| Bild, das nicht geht | MPEG-2-Bild: nicht verfügbar (LTV-017). HEVC: nach `isTypeSupported`. |

### 3.1 WASM-Ton und Gleichlauf

Vorbild ist der Web-Spieler von rtp2httpd: Bild über MSE, MP2-Ton über WASM und WebAudio, ohne AudioWorklet,
lauffähig ohne HTTPS (belegt). Für AC-3 über WASM neben MSE-Bild gibt es kein gefundenes Vorbild.

- **Decoder** (Festlegung des Koordinators, Fassung 3, Befund K-24 aus Stufe 0): ein eigener Bau
  `avdec.wasm` aus FFmpeg für MP2, AC-3 und E-AC-3, als eigene, austauschbare Datei, nur LGPL 2.1 oder
  später, nur die nötigen Decoder, nichts eingebettet. Fertige Pakete (etwa `mpg123-decoder`, das sein WASM
  in den JavaScript-Code einbettet) dienen nur der Messung. Am Aufbau: 426 KiB (gepackt 195 KiB), MP2 gegen
  natives FFmpeg geprüft, Gleichlauf in Chromium über 30 Minuten höchstens 23 ms. Die fertigen Fassungen von
  libav.js enthalten die nötigen Decoder nicht. Grösse und CPU-Last am Handy misst die Abnahme von Stufe 1
  (AK-1-30).
- **Ausgabe:** PCM-Stücke als `AudioBufferSourceNode`, lückenlos hintereinander auf der Uhr des
  `AudioContext`. Kein AudioWorklet und kein `SharedArrayBuffer`, weil beides HTTPS verlangt.
  *Festlegung des Koordinators:* Ausgabe in Stereo; Mehrkanalton mischt der Decoder herunter.
- **Gleichlauf und Tempo, eine Schleife:** Alle 250 ms rechnet eine Regelschleife zwei Dinge. (1) Aus dem
  Vorrat das Zieltempo zwischen 0,98 und 1,02 (Abschnitt 1.3); es gilt für den Ton über
  `AudioBufferSourceNode.playbackRate`. (2) Aus dem Abstand zwischen Tonstelle und Bildstelle das Tempo des
  Bildes: `video.playbackRate` ist das Zieltempo, um höchstens weitere 2 % verstellt, insgesamt aber nur
  zwischen 0,98 und 1,02 (siehe unten), bis das Bild beim Ton ist. Der Ton führt, das Bild folgt. Über 250 ms Abstand: hartes Neuausrichten mit kurzem Ausblenden. Ziel:
  Abstand unter 40 ms. *Festlegung des Koordinators (Fassung 3, Befund K-23 aus Stufe 0; bei der Abnahme von
  Stufe 1 zu messen):* `video.playbackRate` bleibt insgesamt zwischen 0,98 und 1,02, Zieltempo und
  Verstellung für den Gleichlauf zusammen. Reicht das nicht, greift das harte Neuausrichten ab 250 ms
  Abstand. B-1 bleibt damit unverändert. Grund: Zieltempo und Verstellung ergaben zusammen 0,96 bis 1,04;
  Firefox sank im Dauerlauf bis 0,964. *Festlegung des Koordinators:* Die Tonhöhe ändert sich dabei um
  höchstens 2 %; ob das hörbar ist, prüft die Abnahme von Stufe 1 (AK-1-30). Sonst dehnt der Decoder den Ton
  ohne Änderung der Tonhöhe, wie es das Vorbild tut. `video.currentTime` ist nur eine Näherung (belegt); wo
  vorhanden, liefert `requestVideoFrameCallback` die genauere Bildzeit.
- **Kalter Start mit WASM-Ton** (Festlegung des Koordinators, Fassung 3, Befund K-22 aus Stufe 0; bei der
  Abnahme von Stufe 1 zu messen). Zwei Regeln: (1) Die Bildstelle zählt nicht weiter, während das Bild steht.
  (2) Der Ton wartet mit dem Bild: Steht das Bild, steht auch der Ton, und er wird erst nach dem ersten neuen
  Bild wieder geplant. Eigenes vorläufiges Ziel für diesen Fall: Ton höchstens 1,1 s nach dem ersten Bild
  (gemessen in Chromium mit beiden Regeln: 0,81 bis 1,05 s, in 60 von 60 Starts, ohne Neuausrichtung). NA-002
  (0,2 s) gilt weiter für die übrigen Fälle; der Bericht belegt es am Aufbau für den warmen Wechsel (Apps am
  Emulator, Browser mit Ton über MSE und über WASM). Offen und in Stufe 1 zu messen: ob ein kalter Start
  ohne Unterbrechung am Anfang den warmen Wert erreicht (AK-1-30).

- **Start:** Der `AudioContext` entsteht mit der Bedienung, die Live-TV öffnet. Browser verlangen dafür eine
  Handlung des Nutzers.
- Der Decoder kommt aus einer festgehaltenen Quelle, wird in der CI gebaut und nie von fremden Hosts geladen
  (`11` S-61).
- Das ist das grösste Risiko im Browser (LTV-007). Stufe 0 hat Gleichlauf über 30 Minuten, Zeit bis Ton und
  den Dauerlauf über vier Stunden am Aufbau gemessen: In Chromium hält der Gleichlauf (über vier Stunden
  höchstens 29 ms), in Firefox in vier von fünf Läufen nicht (Abschnitt 6).

### 3.2 Bedienung, Hintergrund, HTTPS

| Thema | Regel |
|---|---|
| Tastatur (*Festlegung des Koordinators*) | Pfeil hoch/runter: Sender. Ziffern: Nummer. Leertaste: Pause. Pfeil links/rechts: Spulen, wenn zeitversetzt. `L`: Live. `F`: Vollbild. `M`: stumm. Esc: Leiste zu, dann hinaus. Tab erreicht jeden Knopf. |
| Tab im Hintergrund | Die Wiedergabe läuft weiter. Die Kette hängt am Netz, nicht an Zeitgebern; Chrome drosselt Zeitgeber versteckter Tabs, nimmt aber Seiten mit Ton von der starken Drosselung aus (belegt). Die Regelschleife darf langsamer laufen. |
| Verbindung | Jeder Wechsel ist ein neuer Abruf mit `fetch`. Mit HTTPS HTTP/2, ohne HTTPS HTTP/1.1; der Browser verwaltet seine Verbindungen selbst. Eine Reserveverbindung gibt es nicht. |
| Ohne HTTPS | MSE, `fetch` und WebAudio gehen. Es fehlt der Dateispeicher OPFS (Regel der Storage-API, in den Rohberichten nicht eigens belegt): Pause nur kurz im Arbeitsspeicher. |
| Netzart | Kein Browser ausser Chromium auf Android meldet sie (belegt). Für den Senderwechsel wird sie nicht gebraucht (F-5): Zum Gerät fliesst immer nur der gewählte Sender, deshalb brauchen auch ein Hotspot und der Datensparmodus des Geräts keine Behandlung. Den einen Hinweis «Die Pause lädt im Mobilnetz weiter» zeigt das Gerät nur, wo es das Netz erkennt: in den Apps (`ConnectivityManager`, getaktetes Netz) und im Browser nur in Chromium auf Android. |
| Abmelden, Profilwechsel | Die Seite beendet den Abruf und löscht den Pausenspeicher (`11` S-53). |

## 4. Pause und Zeitversatz (LTV-009)

### 4.1 Das Band

Zwischen Leser und Spieler liegt in jedem Gerät ein Band: eine Warteschlange aus TS-Bytes mit einer
Schreibstelle (Leser) und einer Lesestelle (Spieler).

- **Live:** Das Band liegt im Arbeitsspeicher und ist fast leer. Nichts wird gespeichert. Der Vorrat (Band
  plus Puffer des Spielers) hat die Obergrenze Zielvorrat plus 15 s; darüber stellt das Gerät einen neuen
  Abruf am Kopf (Abschnitt 1.3, Befund K-26 aus Stufe 0).
- **Pause:** Der Spieler hält an und liest nicht mehr. Der Leser schreibt weiter. Was sich staut, geht in
  die Ringdatei. Die Daten ab der Pausenstelle bleiben erhalten.
- **Weiter:** Der Spieler liest dort weiter, wo er stand. Er liegt jetzt um die Pausendauer hinter dem
  Sender; der Leser füllt vorne nach. Das ist der Zeitversatz, ohne eigenen Betriebsmodus.
- **Live:** Band leeren, Ringdatei löschen, neuer Abruf. Gleich wie ein Wechsel auf denselben Sender.

Staut sich das Band, ohne dass Pause gedrückt wurde (Spieler hängt), wird nichts gespeichert: Der Wächter
bereitet den Spieler neu vor. Solange zeitversetzt geschaut wird, ruht die Regelschleife aus Abschnitt 1.3.

```mermaid
sequenceDiagram
  participant Z as Zuschauer
  participant P as Spieler
  participant B as Band
  participant L as Leser
  participant S as Server
  S->>L: Pakete im Takt des Senders
  L->>B: schreiben (Arbeitsspeicher)
  B->>P: lesen
  Z->>P: Pause
  P->>P: anhalten, Bild bleibt stehen
  S->>L: Pakete laufen weiter
  L->>B: schreiben, Stau geht in die Ringdatei
  B->>B: Zeitverzeichnis: Ankunftszeit zu Dateistelle
  Z->>P: Weiter
  B->>P: lesen ab Pausenstelle (zeitversetzt)
  L->>B: schreiben am Kopf
  Z->>P: Live
  P->>B: Band leeren, Ringdatei löschen
  P->>S: neuer Abruf, Start am Startbild
```

### 4.2 Ringdatei und Zeitverzeichnis

| Punkt | Auslegung |
|---|---|
| Form | Ein Ordner mit Stücken zu 64 MB, nur ganze TS-Pakete. Das älteste Stück fällt weg, wenn es nicht mehr gebraucht wird oder die Grenze erreicht ist. |
| Ort | Apps: Zwischenspeicher der App (`cacheDir/live`). Browser: OPFS, geschrieben im Worker mit `FileSystemSyncAccessHandle`. |
| Zeitverzeichnis | Je Sekunde ein Eintrag: Ankunftszeit, Dateistelle. Dazu Marken für Lücken. Es liegt im Arbeitsspeicher. |
| Spulen | Sprung auf den Eintrag der gewünschten Sekunde. Der Spieler wird an dieser Stelle neu vorbereitet und zeigt das nächste Vollbild; das kann bis zu einem Vollbildabstand dauern. |
| Zeitleiste | Von der Pausenstelle bis «jetzt», mit Uhrzeit. Kein Spulen vor die erste Pausenstelle. |
| Grenze | 60 Minuten oder der freie Speicher abzüglich Reserve, was zuerst erreicht ist. *Festlegung des Koordinators:* Reserve in den Apps 1 GB oder 10 % des freien Speichers (das Grössere); im Browser 500 MB unter dem, was `navigator.storage.estimate()` als frei nennt, damit Offline-Titel Platz behalten. |
| An der Grenze | Die Wiedergabe läuft von selbst an der ältesten Stelle weiter, mit Hinweis. Der Versatz bleibt dann an der Grenze; eine weitere Pause ist erst nach «Live» oder Vorspulen möglich. |
| Senderwechsel | Löscht das Gespeicherte, ohne Rückfrage. |
| Schliessen, Hintergrund, Abmelden, Profilwechsel | Löscht das Gespeicherte (`11` S-53). Beim nächsten Start räumt das Gerät liegengebliebene Stücke weg. |
| Bruch oder Netzunterbruch in der Pause | Der Leser stellt einen neuen Abruf (Abschnitt 1.2). Er beginnt mit PAT, PMT und Vollbild. Das Verzeichnis bekommt eine Lückenmarke; die Wiedergabe springt über die Lücke und bereitet den Spieler dort neu vor. |
| Langsamer Speicher | Kommt das Schreiben nicht nach, fällt der Leser im Server aus dem Ring; der Server beendet die Antwort, der Leser stellt neu. Für das Band ist das eine Lücke wie oben. |
| Mobilnetz | Die Pause lädt weiter. Einmaliger Hinweis je Besuch, wo das Gerät das Netz erkennt (F-5, Abschnitt 3.2). |

Bedarf: 8 Mbit/s füllen 3,6 GB je Stunde, 15 Mbit/s 6,75 GB (Rechnung). Die Zeitleiste zeigt, wie lange der
Speicher noch reicht.

### 4.3 Besonderheiten je Plattform

- **Apps:** Für das Spulen bekommt derselbe `ExoPlayer` eine neue Quelle ab der Dateistelle. Die TV-App hat
  heute keinen Offline-Speicher; der Zwischenspeicher der App genügt und braucht kein Recht.
- **Browser:** Gespeichert wird der unveränderte TS-Strom. Beim Lesen läuft er durch dieselbe Kette (TS-Leser,
  Umpacker, WASM-Ton). MSE hält nur ein Fenster von rund 20 s; die Grenzen von MSE (100 bis 290 MB, belegt,
  Quelle undatiert) reichen für mehr nicht. Bei Pause hält auch der `AudioContext` an.
- **Browser ohne OPFS** (kein HTTPS, privates Fenster, Kontingent zu klein): Pause nur im Arbeitsspeicher,
  höchstens 64 MB, das sind 30 bis 60 Sekunden (*Festlegung des Koordinators*). Die Zeitleiste sagt es:
  «Pause höchstens rund 1 Minute: Dieser Browser stellt keinen Dateispeicher bereit.» An der Grenze läuft die
  Wiedergabe weiter.
- **iPhone:** `ManagedMediaSource` darf Gepuffertes verwerfen; die Kette hängt dann neu an. OPFS gibt es
  (belegt), das Kontingent ist je Gerät verschieden. Für die installierte PWA sind Tonfehler gemeldet (belegt
  als Fehlerberichte). Pause auf dem iPhone wird in Stufe 3 gemessen und bis dahin nicht zugesagt.
- **Durchgereichtes HLS** (ab Stufe 4): kein Band. Es gibt nur eine **kurze Pause im Puffer**: Der Puffer
  des HLS-Spielers und die Segmente, die der Server hält, reichen zusammen rund 30 bis 60 Sekunden. Danach
  springt die Wiedergabe zu Live, mit Hinweis. *Festlegung des Koordinators:* Eine längere Pause für diese
  Sender (Segmente ins Gerät speichern) gehört nicht zur ersten Fassung; LTV-018 nennt sie als eigene Lösung.

## 5. Was geht wo

| Fähigkeit | TV-App | Handy-App | Browser mit HTTPS | Browser ohne HTTPS | iPhone (Safari) |
|---|---|---|---|---|---|
| H.264 | ja | ja | ja | ja | ja, ab iOS 17.1 |
| HEVC | ja (Pflicht) | ja (Pflicht) | je Browser | je Browser | ja |
| MPEG-2-Bild | ja (Pflicht) | je Gerät | nein | nein | nein |
| Zeilensprung sauber | meist ja | offen | offen | offen | offen |
| AAC | ja | ja | ja | ja | ja |
| AC-3, E-AC-3, MP2 | Gerät oder FFmpeg | Gerät oder FFmpeg | MSE oder WASM | MSE oder WASM | MSE oder WASM, offen |
| Bild mit Hardware dekodiert | ja (`MediaCodec`) | ja (`MediaCodec`) | ja, wo der Browser es für das Format tut | ebenso | ja |
| Ton über FFmpeg oder WASM | in Software | in Software | in Software | in Software | in Software |
| Regelung des Abspieltempos | ja; nicht bei Tondurchleitung | ja | ja | ja | ja, offen |
| DVB-Untertitel | ja | ja | Stufe 4 (F-2) | Stufe 4 | Stufe 4 |
| Start am Vollbild, Warmhalten | ja | ja | ja | ja | ja |
| HTTP/2 möglich | mit TLS | mit TLS | ja | nein | ja |
| Pause bis 60 Minuten | ja, nach Speicher | ja, nach Speicher | ja, nach Kontingent | nein, rund 1 Minute | nicht zugesagt |
| Direktweg | ja, über TLS und mit den Grenzen aus `11` S-06 | ebenso | nein (F-8) | nein | nein |
| Durchgereichtes HLS (ab Stufe 4) | ja | ja | ja (hls.js) | ja | ja (nativ) |
| Multicast im Gerät | nein, immer über den Server | nein | nein | nein | nein |
| Tablets | – | Android-Tablets nutzen die Handy-App (zweite Breite) | wie Rechner | wie Rechner | iPad wie iPhone |

«Offen» heisst: hängt vom Decoder des Geräts ab und wird in Stufe 0 an echten Geräten erhoben.

## 6. Offen bis Stufe 0, seit LTV-024 bis zur Abnahme von Stufe 1

Die Annahmen dieses Papiers, die Stufe 0 prüft, stehen in einer einzigen Liste: `14-messung-test-abnahme.md`
Abschnitt 3.2. Dort stehen auch die acht Punkte, die Fassung 1 hier nannte (Startpuffer, Decoder behalten,
Verhalten an Brüchen, Zeilensprung und MPEG-2-Bild, MP2 und AC-3, mpegts.js, WASM-Ton, MSE auf dem iPhone und
OPFS), dazu der Dauerlauf mit der Regelschleife und die Wechselmechanik je Spieler. Stufe 0 ist geschlossen
(LTV-024); was offen blieb, steht in `14` Abschnitt 6 unter Stufe 1, «Aus Stufe 0 verschoben».

Dazu zwei offene Punkte aus Fassung 3, ohne Lösung:

- **Firefox mit WASM-Ton** (A-09, LTV-007; Bericht Abschnitt 10, Punkt 5): Der Gleichlauf hielt am Aufbau in
  vier von fünf Läufen nicht, nach einem kalten Start in 1 von 180 Starts. Die Ursache ist nicht
  nachgewiesen; vermutet wird ein Fehler der Wegwerf-Seite. In Stufe 1 wird zuerst geklärt, ob sie falsch
  gemessen hat. Hält der Gleichlauf im Produkt nicht, geht die Frage zu LTV-007 an Marco (AK-1-29). Das
  bleibt ein offenes Risiko.
- **Tondurchleitung bei langem Vollbildabstand** (B-18, Abschnitt 1.3): Der neue Abruf bei Zielvorrat plus
  2 s beginnt mit einem Vorrat bis Vollbildabstand plus 0,5 s. Ist der Vollbildabstand länger als rund
  2,5 s (bei Zielvorrat 1,0 s), liegt auch der neue Abruf wieder über der Grenze, und das Gerät ruft immer
  wieder neu ab. Das Konzept fängt das nicht ab. B-18 bleibt, wie Marco es bestätigt hat; die Frage wird bei
  der Abnahme von Stufe 1 an der TV-Box mit Verstärker gemessen (AK-1-27) und geht, wenn nötig, an Marco.
