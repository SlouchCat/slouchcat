# 06 Clients und Spieler

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: LTV-002, LTV-006, LTV-007, LTV-009, LTV-017, LTV-018, F-1,
F-2, F-3, F-5, F-8, F-10; `04-architektur.md`, `05-senderwechsel.md`; Nachprüfungen in `01-analyse.md`
Abschnitte 9 und 10. Zeiten und Grössen sind Schätzungen, bis Stufe 0 sie misst. «Festlegung des
Koordinators» heisst: von Marco nicht entschieden, hier vorgeschlagen.

## 1. Was für alle drei Geräte gilt

| Thema | Regel |
|---|---|
| Spieler | Ein Spieler je Besuch von Live-TV. Er entsteht beim Öffnen und bleibt über jeden Senderwechsel bestehen. |
| Abruf | `GET …/stream.ts` nach `04` Abschnitt 3.3; `list=` und `dir=` nach `05` Abschnitt 2. Das Gerät liest die Antwort selbst und reicht die Bytes an den Spieler. |
| Leser und Spieler getrennt | Ein Leser nimmt die Bytes im Takt des Senders ab, gleich was der Spieler tut. Dazwischen liegt das **Band** (Abschnitt 4). So bremst eine Pause nie den Server. |
| Bild beim Wechsel | Senderleiste sofort, altes Bild abgedunkelt, bis das neue da ist (F-10). Der alte Ton endet mit dem Tastendruck. |
| Zeitmarken | t0 bis t4 nach `05` Abschnitt 7, nach dem ersten Bild an den Server, ohne auf die Antwort zu warten. |
| Tonspuren | Alle Tonspuren kommen im Strom an (F-1). Das Gerät wählt die Spur in der Sprache des Profils, sonst die erste. Die Wahl im Vollbild merkt sich das Gerät je Sender und Profil. *Festlegung des Koordinators:* Der Merker liegt im Gerät, nicht im Server. |
| Untertitel | DVB-Untertitel in den Apps ab Stufe 1, ab Werk aus. Browser und Teletext nach F-2. |
| Zeilensprung | Wird gezeigt, wie das Gerät ihn dekodiert (LTV-017). Kein Filter im Gerät. |

### 1.1 Fähigkeitsmeldung

Das Gerät meldet beim Öffnen von Live-TV, was es dekodieren kann. Der Server entscheidet daraus je Sender
«spielbar» oder «auf diesem Gerät nicht verfügbar» (LTV-017, Regel 12). Die Meldung erweitert die bestehende
`PlaybackCapabilities` (ADR 0041); die Operation steht in `10`.

| Feld | TV-App und Handy-App | Browser |
|---|---|---|
| Bild: H.264, HEVC, MPEG-2 | `MediaCodecList` | `MediaSource.isTypeSupported` |
| Ton: AAC | `MediaCodecList` | `isTypeSupported` |
| Ton: AC-3, E-AC-3, MP2 | immer ja (Decoder des Geräts oder FFmpeg-Zusatz) | ja (MSE oder WASM); bei durchgereichtem HLS nur, was der HLS-Spieler kann |
| Durchgereichtes HLS | ja | ja |

Ein Sender, dessen Formate der Server noch nicht kennt, gilt als spielbar. Scheitert er im Gerät, meldet das
Gerät den Fehler mit den Zeitmarken; die Diagnose zeigt ihn.

### 1.2 Störung aus Sicht des Geräts (F-3)

| Lage | Verhalten |
|---|---|
| Quelle gestört, Verbindung zum Server steht | Letztes Bild bleibt stehen. Der Server verbindet neu und setzt mit PAT, PMT und Vollbild ein (`04` Abschnitt 4). Das Gerät tut nichts. |
| 10 s ohne Daten | Meldung «Sender im Moment nicht erreichbar» über dem stehenden Bild. Senderwechsel bleibt möglich. |
| 15 s ohne Daten | Der Wächter beendet den Abruf und startet einen neuen. *Festlegung des Koordinators:* weitere Versuche alle 5 s, bis Daten kommen oder der Zuschauer wechselt. |
| Verbindung zum Server reisst | Neuer Abruf sofort, dann nach 1, 2 und 5 s, danach alle 5 s (*Festlegung des Koordinators*, gleicher Takt wie im Server). |
| Spieler meldet einen Fehler | Spieler mit derselben Verbindung neu vorbereiten; beim zweiten Fehler in 10 s neuer Abruf. |
| Antwort 404, 409 `live_source_full` | Kein Wiederholen. Anzeige nach `04` Abschnitt 3.5 und 6. |

Der Wächter misst ankommende Bytes, nicht den Zustand des Spielers. Ein Spieler, der Daten bekommt und
trotzdem 5 s kein Bild zeigt, wird neu vorbereitet.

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
| Spieler | Ein `ExoPlayer` je Besuch. Senderwechsel: `setMediaSource` und `prepare` auf demselben Spieler; die Oberfläche bleibt, das letzte Bild bleibt stehen. |
| Leser | Eigener Thread auf dem gemeinsamen OkHttp-Client. Er liest die Antwort ohne Pause und schreibt ins Band. Er kennt den Spieler nicht. |
| `DataSource` | Liest aus dem Band. Länge unbekannt, nicht spulbar; Spulen geschieht über das Band (Abschnitt 4). |
| Auspacken | `ProgressiveMediaSource` mit einer Fabrik, die nur den `TsExtractor` liefert: kein Durchprobieren anderer Formate. Modus `MODE_SINGLE_PMT` (Vorgabe). |
| Flags | `FLAG_ALLOW_NON_IDR_KEYFRAMES` (der Server startet auch an Vollbildern, die kein IDR sind), `FLAG_IGNORE_SPLICE_INFO_STREAM`. `FLAG_DETECT_ACCESS_UNITS` je nach Quelle; das klärt Stufe 0. |
| Startpuffer | `DefaultLoadControl` mit `bufferForPlaybackMs` klein statt 1000 ms (Vorgabe, belegt). Kandidat 100 bis 250 ms, nach Stocken 500 bis 1000 ms. Der Schub füllt den Puffer sofort. Den Wert misst Stufe 0. |
| Obergrenze Puffer | Höchstens 15 s und fest in Bytes, damit hohe Bitraten den Speicher nicht füllen. |
| Erstes Bild | Media3 zeigt das erste dekodierte Bild vor dem Start der Wiedergabe. Das ist internes Verhalten, keine dokumentierte Einstellung (belegt); Stufe 0 misst es. |
| Decoder behalten | Eigene Prüfung über `canReuseCodec`: behalten bei gleichem Codec, Profil, Bildgrösse und gleicher Bildrate, sonst neu anlegen. Grund: gemeldete Störungen beim Behalten über verschiedene Bildraten (belegt). Ob `setMediaSource` den Decoder ohne das behält, ist nicht belegt. |
| Ton | `MediaCodec` zuerst, auch für die Durchleitung an einen Verstärker (ADR 0041). Fehlt dem Gerät der Decoder, übernimmt der FFmpeg-Tondecoder (Erweiterungs-Renderer hinter den Geräte-Renderern). |
| Untertitel | DVB-Untertitel über den `TsExtractor` (belegt). Teletext kennt Media3 nicht (Schluss aus dem Quelltext). |
| Verbindung | Mit TLS spricht OkHttp HTTP/2: ein Wechsel ist ein neuer Strom auf der bestehenden Verbindung. Ohne TLS bleibt aus den kleinen Aufrufen (`warm`, `timing`) eine freie Verbindung im Pool; der neue Abruf nimmt sie. |
| Durchgereichtes HLS | Derselbe Spieler, `HlsMediaSource` aus dem vorhandenen Modul. Der Server nennt den Weg je Sender in der Senderliste. |
| Direktweg (F-8) | Adresse und Kopfzeilen aus `GET …/direct`. Eigener OkHttp-Client **ohne** Slouchcat-Anmeldung, damit das Bearer-Token nie zur Quelle geht. Danach dieselbe Kette; HLS-Adressen über `HlsMediaSource`. Kein Start am Vollbild. |

### 2.1 FFmpeg-Tondecoder

- Media3 `decoder-ffmpeg` dekodiert nur Ton und kommt nicht als fertiges Paket (belegt). Die App baut es mit
  dem NDK, mit `ac3`, `eac3` und `mp3`; `mp3` deckt laut Formatseite auch MP2. Stufe 0 prüft MP2 am Gerät.
- Der Bau läuft in der CI aus einer festgehaltenen FFmpeg-Fassung mit geprüfter Prüfsumme; die Apps binden das
  Ergebnis als Bibliothek ein. Kein Bau auf dem Entwicklerrechner nötig.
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
| TS-Leser | Eigener, kleiner Leser: Synchronisation, PAT, PMT, Zusammensetzen der PES-Pakete. Er nennt Bild- und Tonformat, bevor etwas an MSE geht. |
| Umpacker | Kandidat mpegts.js 1.8.2 (Apache-2.0, gepflegt; belegt). Bedingung: Es nimmt Bytes aus unserem Leser an und lässt den Ton abschalten. Das prüft Stufe 0. Sonst ein eigener Umpacker für H.264, HEVC und AAC nach fMP4. |
| Prüfung vor dem Anhängen | `MediaSource.isTypeSupported` für jedes Bild- und Tonformat. mpegts.js prüft das selbst nicht und meldet sonst nur einen Fehler (belegt). |
| MSE | `MediaSource` im Hauptfaden (im Worker fehlt es in Firefox; belegt). Auf dem iPhone `ManagedMediaSource` ab iOS 17.1 mit ausgeschalteter Fernwiedergabe (belegt). |
| Ton, den der Browser kann | AAC, und AC-3 oder E-AC-3, wo `isTypeSupported` es bejaht: als fMP4 über MSE. Das `video`-Element hält Bild und Ton selbst gleich. |
| Ton sonst | AC-3, E-AC-3, MP2: WASM-Decoder im Worker, Ausgabe als PCM über WebAudio. |
| Pufferpflege | Hinter der Abspielstelle bleiben 10 s, älteres wird entfernt. Vor der Abspielstelle höchstens 10 s; mehr bleibt im Band. Bei `QuotaExceededError` entfernen und erneut anhängen. Auf dem iPhone auf `bufferedchange` reagieren. |
| Durchgereichtes HLS | hls.js wie für Filme; Safari nativ. |
| Bild, das nicht geht | MPEG-2-Bild: nicht verfügbar (LTV-017). HEVC: nach `isTypeSupported`. |

### 3.1 WASM-Ton und Gleichlauf

Vorbild ist der Web-Spieler von rtp2httpd: Bild über MSE, MP2-Ton über WASM und WebAudio, ohne AudioWorklet,
lauffähig ohne HTTPS (belegt). Für AC-3 über WASM neben MSE-Bild gibt es kein gefundenes Vorbild.

- **Decoder:** MP2 über einen kleinen MPEG-Audio-Decoder. AC-3 und E-AC-3 über einen eigenen WASM-Bau der
  FFmpeg-Decoder (Kandidat libav.js mit eigener Auswahl; die fertigen Fassungen enthalten sie nicht belegt).
  Eine fertige WASM-Fassung von liba52 wurde nicht gefunden. Grösse und CPU-Last sind nicht gemessen.
- **Ausgabe:** PCM-Stücke als `AudioBufferSourceNode`, lückenlos hintereinander auf der Uhr des
  `AudioContext`. Kein AudioWorklet und kein `SharedArrayBuffer`, weil beides HTTPS verlangt.
  *Festlegung des Koordinators:* Ausgabe in Stereo; Mehrkanalton mischt der Decoder herunter.
- **Gleichlauf:** Der Ton läuft auf der Uhr des `AudioContext` und wird nicht verändert. Alle 250 ms
  vergleicht eine Regelschleife die Tonstelle mit der Bildstelle. Kleine Abweichung: `video.playbackRate`
  um höchstens 2 % anpassen (*Festlegung des Koordinators*; das Vorbild dehnt stattdessen den Ton). Über
  250 ms: hartes Neuausrichten mit kurzem Ausblenden. Ziel: Abweichung unter 40 ms. `video.currentTime` ist nur
  eine Näherung (belegt); wo vorhanden, liefert `requestVideoFrameCallback` die genauere Bildzeit.
- **Start:** Der `AudioContext` entsteht mit der Bedienung, die Live-TV öffnet. Browser verlangen dafür eine
  Handlung des Nutzers.
- Das ist das grösste Risiko im Browser (LTV-007). Stufe 0 misst Gleichlauf über 30 Minuten und Zeit bis Ton.

### 3.2 Bedienung, Hintergrund, HTTPS

| Thema | Regel |
|---|---|
| Tastatur (*Festlegung des Koordinators*) | Pfeil hoch/runter: Sender. Ziffern: Nummer. Leertaste: Pause. Pfeil links/rechts: Spulen, wenn zeitversetzt. `L`: Live. `F`: Vollbild. `M`: stumm. Esc: Leiste zu, dann hinaus. Tab erreicht jeden Knopf. |
| Tab im Hintergrund | Die Wiedergabe läuft weiter. Die Kette hängt am Netz, nicht an Zeitgebern; Chrome drosselt Zeitgeber versteckter Tabs, nimmt aber Seiten mit Ton von der starken Drosselung aus (belegt). Die Regelschleife darf langsamer laufen. |
| Verbindung | Mit HTTPS HTTP/2. Ohne HTTPS HTTP/1.1; der Browser verwaltet seine Verbindungen selbst, eine Reserve lässt sich nicht erzwingen. |
| Ohne HTTPS | MSE, `fetch` und WebAudio gehen. Es fehlt der Dateispeicher OPFS (Regel der Storage-API, in den Rohberichten nicht eigens belegt): Pause nur kurz im Arbeitsspeicher. |
| Netzart | Kein Browser ausser Chrome auf Android meldet sie (belegt). Nach F-5 wird sie nicht gebraucht. |

## 4. Pause und Zeitversatz (LTV-009)

### 4.1 Das Band

Zwischen Leser und Spieler liegt in jedem Gerät ein Band: eine Warteschlange aus TS-Bytes mit einer
Schreibstelle (Leser) und einer Lesestelle (Spieler).

- **Live:** Das Band liegt im Arbeitsspeicher und ist fast leer. Nichts wird gespeichert.
- **Pause:** Der Spieler hält an und liest nicht mehr. Der Leser schreibt weiter. Was sich staut, geht in
  die Ringdatei. Die Daten ab der Pausenstelle bleiben erhalten.
- **Weiter:** Der Spieler liest dort weiter, wo er stand. Er liegt jetzt um die Pausendauer hinter dem
  Sender; der Leser füllt vorne nach. Das ist der Zeitversatz, ohne eigenen Betriebsmodus.
- **Live:** Band leeren, Ringdatei löschen, neuer Abruf. Gleich wie ein Wechsel auf denselben Sender.

Staut sich das Band, ohne dass Pause gedrückt wurde (Spieler hängt), wird nichts gespeichert: Der Wächter
bereitet den Spieler neu vor.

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
| Schliessen, Hintergrund | Löscht das Gespeicherte. Beim nächsten Start räumt das Gerät liegengebliebene Stücke weg. |
| Netzunterbruch in der Pause | Der Leser verbindet neu. Der neue Abruf beginnt mit PAT, PMT und Vollbild. Das Verzeichnis bekommt eine Lückenmarke; die Wiedergabe springt über die Lücke und bereitet den Spieler dort neu vor. |
| Langsamer Speicher | Kommt das Schreiben nicht nach, überspringt der Server den Zuschauer (`04` Abschnitt 3.3). Für das Band ist das eine Lücke wie oben. |
| Mobilnetz | Die Pause lädt weiter. Einmaliger Hinweis je Besuch (F-5). |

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
- **Durchgereichtes HLS:** kein Band. Die Pause hält der Puffer des HLS-Spielers, dazu die drei Zieldauern,
  die der Server hält: zusammen rund 30 bis 60 Sekunden. Danach springt die Wiedergabe zu Live, mit Hinweis.
  *Festlegung des Koordinators:* Eine längere Pause für diese Sender (Segmente ins Gerät speichern) gehört
  nicht zur ersten Fassung; LTV-018 nennt sie als eigene Lösung.

## 5. Was geht wo

| Fähigkeit | TV-App | Handy-App | Browser mit HTTPS | Browser ohne HTTPS | iPhone (Safari) |
|---|---|---|---|---|---|
| H.264 | ja | ja | ja | ja | ja, ab iOS 17.1 |
| HEVC | ja (Pflicht) | ja (Pflicht) | je Browser | je Browser | ja |
| MPEG-2-Bild | ja (Pflicht) | je Gerät | nein | nein | nein |
| Zeilensprung sauber | meist ja | offen | offen | offen | offen |
| AAC | ja | ja | ja | ja | ja |
| AC-3, E-AC-3, MP2 | Gerät oder FFmpeg | Gerät oder FFmpeg | MSE oder WASM | MSE oder WASM | MSE oder WASM, offen |
| DVB-Untertitel | ja | ja | Stufe 4 (F-2) | Stufe 4 | Stufe 4 |
| Start am Vollbild, Warmhalten | ja | ja | ja | ja | ja |
| HTTP/2 beim Wechsel | mit TLS | mit TLS | ja | nein | ja |
| Pause bis 60 Minuten | ja, nach Speicher | ja, nach Speicher | ja, nach Kontingent | nein, rund 1 Minute | nicht zugesagt |
| Direktweg | ja | ja | nein (F-8) | nein | nein |
| Durchgereichtes HLS | ja | ja | ja (hls.js) | ja | ja (nativ) |
| Multicast im Gerät | nein, immer über den Server | nein | nein | nein | nein |

«Offen» heisst: hängt vom Decoder des Geräts ab und wird in Stufe 0 an echten Geräten erhoben.

## 6. Offen bis Stufe 0

1. Startpuffer in Media3 und Zeit bis zum ersten Bild, warm und kalt.
2. Decoder behalten oder neu anlegen: was ist beim Wechsel schneller und störungsfrei.
3. Media3 an einer Lücke mit `discontinuity_indicator` (Ersatzquelle, Neuverbinden).
4. H.264 mit Zeilensprung auf Handy und im Browser; MPEG-2-Bild auf dem Handy.
5. MP2 im FFmpeg-Zusatz; AC-3 über MSE in Safari und Edge.
6. mpegts.js mit eigenem Leser und ohne Ton, sonst eigener Umpacker.
7. WASM-Ton: Grösse, CPU-Last, Gleichlauf über 30 Minuten, Zeit bis Ton.
8. Startzeit von MSE am Schub; `ManagedMediaSource` auf dem iPhone; OPFS ohne HTTPS und im privaten Fenster.
