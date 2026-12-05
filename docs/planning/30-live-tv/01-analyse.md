# 01 Analyse der Ausgangslage

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: vier Analysen vom selben Tag (Architektur, alter Bau,
Player und VLC, Netz). Fassung 2 berichtigt nur zwei Dinge aus den unabhängigen Prüfungen: Abschnitt 1 nannte
das tägliche Schauzeit-Limit fälschlich «Tageszeit», und Abschnitt 4 sowie Abschnitt 9 tragen nach, was
Prüfung 1 am Bytecode von Media3 gefunden hat. Alles andere ist unverändert. «Belegt» heisst: am Code, an einer Messung oder an einer abgerufenen Quelle geprüft.
«Nicht belegt» heisst: Fachwissen ohne Nachprüfung; vor einem Entscheid, der darauf steht, wird nachgeprüft.

## 1. Slouchcat heute (belegt am Code, Stand ohne Live-TV)

- **Server:** ein Go-Programm in einem Docker-Container, eine SQLite-Datei, 86 Migrationen. JSON über den
  erzeugten strict server, Ströme als handgeschriebene `http.Handler` (`server/internal/api/api.go`), mit
  eigenen kurzlebigen Token statt Cookie (`st` für Titel, `rt` für Radio).
- **FFmpeg:** nur im Paket `transcode` (Regel 3), mit Budget je Backend. Für Live-Video gibt es keinen Weg:
  der Segmentierer kann nur Dateien, der Radio-Packager nur Ton.
- **Webradio als nächster Verwandter** (ADR 0025, 0030): ein Relay je Sender mit Zuhörerzähler, Nachlauf,
  Wiederverbinden. Der Ton geht immer über den Server.
- **Netzschutz:** `netguard` weist private Adressen, CGNAT und Multicast ab. Eine Ausnahme für das Heimnetz
  gibt es nur für Podcast-Feeds der Verwaltung.
- **Geheimnisse:** `secrets` verschlüsselt mit AES-GCM. Der Redaction-Handler kennt die Schlüssel der
  IPTV-Zugänge nicht mehr.
- **Web-App:** hls.js 1.7.3 im kleinen Build (ADR 0004), Safari nativ. Kein Spieler für MPEG-TS. OPFS und
  IndexedDB sind für Offline in Gebrauch.
- **Android (Handy und TV):** Media3 1.11.1 mit `exoplayer`, `hls`, `okhttp`, `session`, `ui`. Kein
  FFmpeg-Decoder, keine UDP-Quelle. Die TV-App kennt keine Kanal- und Zifferntasten.
- **Betrieb:** Compose im Standard-Bridge-Netz, ein Port. Der Updater ersetzt `compose.yaml`; Zusätze gehen
  nur als Overlay. Die Container laufen unprivilegiert in LXC auf Proxmox.
- **Rechte:** Konto, Profile mit Altersgrenze, tägliches Schauzeit-Limit (K-5) und Streamgrenze (W-8). Eine
  erlaubte Tageszeit kennt das Produkt nicht. Für Live-TV ist dort nichts geregelt.

## 2. Regeln, die das Konzept einhalten oder ausdrücklich ändern muss

| Regel | Folge für Live-TV |
|---|---|
| 11 Nicht-Ziele | neue Frage im Entscheidungsprotokoll, ADR, geänderte Regel 11; Fire TV ist heute Nicht-Ziel |
| 3 `os/exec` nur in `transcode` | ein Relay ohne FFmpeg braucht keine Ausnahme; jede Umwandlung liegt in `transcode` |
| 2 Titelabfragen | Sender sind keine Titel; eigene Tabellen, eigenes sqlc-Paket |
| 6, 7 Ströme und Vertrag | jeder Strom als `http.Handler` mit `x-visibility` und `x-clients` |
| 8 Tests je Seite | Playwright, Handy-Test und Steuerkreuz-Test für jede neue Seite |
| 10 Logs | Schlüsselnamen der IPTV-Zugänge wieder in die Redaction-Liste |
| 12 Entscheid im Server | Sichtbarkeit von Sendern entscheidet der Server |
| 13 Testbetrieb | jede Stelle, die nach aussen sendet, in `sandboxguard/sites.txt` |
| `VERTRAEGLICHKEIT.md` | neue Operationen der Apps kommen dazu, alte bleiben |
| ADR 0004 Web-Player | ein zweiter Spieler im Web braucht einen Nachtrag |

## 3. Lehren aus dem alten Bau

Der alte Bau ist keine Vorgabe. Er zeigt aber, was langsam war.

**Der alte Weg (belegt):** Quelle, Go-Empfang, RAM-Ring, bei Timeshift eine Plattenkopie je Sitzung, Hülle
mit Landlock und Seccomp, **ein FFmpeg je Zuschauer**, Segmentierer mit 2 Sekunden, HLS, Spieler.

**Gemessen:**

| Messpunkt | Wert |
|---|---|
| Antwort auf das Öffnen einer Sitzung | fast immer 3006 ms (Wartegrenze 3 s) |
| Kaltstart einer Umwandlung bis zum ersten Segment | rund 3,4 s |
| Kaltstart gesamt, Multicast | rund 5 bis 7 s |
| Kaltstart gesamt, HLS-Quelle | rund 2,5 bis 4 s |
| Formaterkennung an Echtzeit-Eingang, 2 MiB | 1,2 s |
| Formaterkennung aus dem Ring, als Schub | 0,043 s |
| hls.js: erstes Bild, sobald ein Segment da ist | 39 bis 87 ms |

Eine Zeit von Tastendruck bis Bild wurde an einer echten Quelle nie gemessen.

**Ursachen der Langsamkeit:** HLS als einziger Ausgang (ein ganzes Segment muss fertig sein), ein FFmpeg-Start
je Senderwechsel, Deinterlacing im Server für jeden Browser, feste Wartezeit von 3 Sekunden.

**Ursachen der Instabilität:** Puffergrössen, die kein Vielfaches von 188 Byte waren; dadurch falsch erkannte
Uhrensprünge und Neustarts von FFmpeg; ein Neustartbudget, das den nächsten Start bis 10 Sekunden aufhielt.

**Umfang:** 66 000 Zeilen Go, 34 Tabellen, 121 Operationen, 934 Anforderungen. Elf Kandidaten in fünf Tagen,
keiner abgenommen.

**Was sich bewährt hat:** ein RAM-Ring je Sender, paketgenau; Start aus dem Ring als Schub; Host-Netz für
Multicast; schneller Import (10 000 Einträge in 0,6 s); der Server schlägt Ziele im Heimnetz vor und Marco
bestätigt einmal.

**Marcos Worte dazu:** «Zappen langsam», «HLS ohne Vorladen langsam», «Assistent unübersichtlich»,
«Netzwerkkarte Pflicht», «Ziel VLC», «so wie es jetzt ist, ist nicht brauchbar».

**Nie gemessen:** GOP-Länge, Tonformate und Beitrittszeit der Multicast-Quelle; IGMP-Snooping auf der
Proxmox-Bridge; Empfangspuffer im Container.

## 4. Warum VLC schnell ist

Nicht belegt, soweit nicht anders vermerkt. Die offiziellen Vorgabewerte von VLC werden vor dem Entscheid
zum Spieler nachgeprüft.

1. VLC liest PAT und PMT und beginnt sofort. FFmpeg sammelt in der Vorgabe bis 5 MB oder 5 Sekunden.
2. VLC zeigt das erste dekodierbare Bild. Es wartet nicht auf einen vollen Puffer; der Puffer ist eine
   Zielverzögerung.
3. VLC nimmt den Strom, wie er ist: MPEG-TS ohne Umpacken, alle üblichen Codecs in Software oder Hardware.
4. VLC taktet nach der Uhr des Senders (PCR).

Übertragbar ist alles davon. Punkt 3 ist der wichtigste: kein Umpacken, keine Segmente.

Nachtrag zu Punkt 4 (Prüfung 1, K-1): Weder Media3 noch das `video`-Element takten von sich aus nach der PCR.
Media3 spielt nach der Uhr seines Tonausgangs, der Browser nach der Systemuhr. Wer Punkt 4 übernehmen will,
muss das Abspieltempo selbst nach dem Füllstand regeln (`anhang/pruefung-4-umsetzung.md`, R-01).

## 5. Woraus die Umschaltzeit besteht

Nicht belegt, Grössenordnungen.

| Anteil | Dauer | Wer kann ihn kürzen |
|---|---|---|
| Verbindung zur Quelle, Multicast-Beitritt | 50 bis 500 ms | Server: Empfang läuft schon oder bleibt warm |
| Warten auf PAT und PMT | bis 500 ms | Server: aus dem Ring sofort mitgeben |
| Warten auf das nächste Vollbild | 0,5 bis 2 s bei Multicast, 2 bis 10 s im Internet | Server: Start am letzten Vollbild im Ring |
| HLS-Segment muss fertig sein | 2 bis 6 s | entfällt ohne HLS |
| Decoder starten | 50 bis 300 ms | Client: Spieler und Decoder behalten |
| Startpuffer des Spielers | 0 bis 2,5 s | Client: klein einstellen |

Der grösste Anteil ist das Warten auf das Vollbild. Ihn kürzt nur ein Server, der den Sender schon empfängt
und beim Beitritt am letzten Vollbild beginnt. Preis: das Bild liegt bis zu einer GOP hinter dem Sender.

## 6. Clients (Recherche)

| Punkt | Befund | Status |
|---|---|---|
| Media3 stabil | 1.11.1 (10.9.2026) | belegt |
| Media3 spielt MPEG-TS über HTTP | ja | nicht belegt, allgemein bekannt |
| Media3 ohne AC-3- und MP2-Decoder in Software | Geräte ohne eigenen Decoder bleiben stumm; Abhilfe ist die FFmpeg-Erweiterung, selbst gebaut | nicht belegt |
| libVLC für Android | LGPL 2.1, Fassung 3.7.6 auf Maven Central | belegt |
| mpegts.js | Apache-2.0, 1.8.0; TS über HTTP in MSE; H.264, H.265, AAC, AC-3, E-AC-3; kein MPEG-2-Video; iOS ab 17.1 | belegt |
| Chrome und Firefox dekodieren kein AC-3 | mpegts.js packt es um, der Browser spielt es trotzdem nicht | nicht belegt |
| hls.js | Apache-2.0; E-AC-3 in TS nicht unterstützt | belegt |
| Browser empfangen kein Multicast | ja | nicht belegt, Plattformgrenze |
| Parallele Hardware-Decoder auf TV-Boxen | je Chip verschieden, abfragbar | nicht belegt |

Folge: Die Apps können den Strom unverändert spielen. Der Browser kann es bei vielen Sendern nicht, weil ihm
Decoder fehlen. Das ist die grösste offene Weiche nach dem Datenweg.

## 7. Netz (Recherche)

| Punkt | Befund | Status |
|---|---|---|
| Multicast-Beitritt in Go | immer mit benannter Schnittstelle; SSM braucht IGMPv3 | belegt |
| Docker-Bridge trägt kein Multicast aus dem LAN | Host-Netz oder macvlan nötig | nicht belegt; Host-Netz im alten Bau belegt |
| IGMP-Snooping ohne Querier auf der Proxmox-Bridge | Strom reisst nach 4 bis 5 Minuten ab | nicht belegt |
| Userspace-WireGuard im Prozess | `netstack` bietet Wählen und DNS durch den Tunnel, ohne Rechte | belegt (Schnittstelle), Durchsatz nicht |
| gluetun | HTTP-Proxy eingebaut | belegt |
| Xtream | `max_connections` und `active_cons` in `user_info`; Zählweise je Anbieter verschieden | nicht belegt |
| Network Information API | kein Baseline; ausserhalb von Chromium fehlt sie | teils belegt |
| Android | getaktet ist am System erkennbar | nicht belegt |

## 8. Offene Messungen vor dem Bau

Diese Werte fehlen und entscheiden über Ziele in Zahlen:

1. GOP-Länge, Zeilensprung und Tonformate der echten Quellen.
2. Umschaltzeit von VLC an denselben Quellen, als Referenz.
3. Beitrittszeit einer Multicast-Gruppe im Container.
4. Verhalten der Xtream-Anbieter bei einer zweiten Verbindung.

## 9. Nachprüfung Android-Spieler (5.12.2026, belegt an abgerufenen Quellen)

| Punkt | Befund |
|---|---|
| Media3 `decoder-ffmpeg` | nur Ton (`FfmpegAudioRenderer`): AC-3, E-AC-3, MP2/MP3. Kein fertiges Paket; die App baut es selbst mit dem NDK |
| MPEG-2-Bild in Software | kein Modul in Media3 |
| Android CDD 17, Fernseher | MPEG-2 Pflicht, samt Deinterlacing für MPEG-2; H.264 und HEVC Pflicht |
| Android CDD 17, Handy | H.264 und HEVC Pflicht; MPEG-2 nicht |
| AC-3, E-AC-3 in der CDD | weder für Fernseher noch für Handys Pflicht |
| Deinterlacing in Media3 | keines gefunden; H.264 mit Zeilensprung hängt vom Decoder des Geräts ab (Bericht über Bildverluste bei 1080i) |
| Startpuffer Media3 | Vorgabe 1000 ms, nach Stocken 2000 ms; einstellbar. Kein dokumentierter Schalter «erstes Bild vor dem Schwellwert» |
| Decoder behalten | `DecoderReuseEvaluation` gibt es; über Senderwechsel mit anderer Bildrate sind Störungen gemeldet |
| Vorladen in Media3 | `DefaultPreloadManager` ist als instabil markiert |
| libVLC für Android | 3.7.8 vom 23.11.2026, LGPL 2.1. Die Java-Schnittstelle kennt Adresse und Dateideskriptor, keinen eigenen Eingang per Rückruf |
| VLC-Vorgaben (Fassung 4) | `network-caching` 1000 ms, `live-caching` 300 ms |
| Spieler bekannter IPTV-Apps | nicht belegbar |
| Neue PMT im laufenden Strom (Prüfung 1, K-2; am Bytecode von Media3 1.11.1 geprüft) | `TsExtractor$PmtReader` entfernt sich ausserhalb von `MODE_HLS` nach der ersten PMT; eine spätere PMT wird nicht gelesen. Andere PIDs, ein anderer Codec oder eine neue Tonspur bleiben ohne Bild oder Ton, bis der Spieler neu vorbereitet wird |
| `discontinuity_indicator` (Prüfung 1, K-2; Bytecode) | `TsExtractor` liest im Anpassungsfeld nur `random_access_indicator`; ein Sprung der Zeitstempel wird nicht als Bruch erkannt |
| Gleicher Paketzähler (Prüfung 1, K-2; Bytecode) | ein Paket mit dem Zählerstand des vorigen Pakets derselben PID gilt als Doppel und wird verworfen |
| Decoder beim Ersetzen der Quelle (Prüfung 1, G-8; Bytecode) | `MediaCodecRenderer.onReset` gibt den Decoder frei, `onDisabled` leert oder gibt frei. Ob `setMediaSource` die Renderer nur deaktiviert oder zurücksetzt, ist nicht geprüft; Stufe 0 misst es |

Folge aus den drei Zeilen zu K-2: Ein Bruch mitten in einer laufenden Antwort ist mit Media3 nicht
zuverlässig spielbar. Das Konzept beendet deshalb bei jedem Bruch die Antwort und lässt das Gerät neu
abrufen (R-02).

## 10. Nachprüfung Browser (5.12.2026, belegt an abgerufenen Quellen)

| Punkt | Befund |
|---|---|
| WebCodecs Bild | Chrome und Edge 94, Firefox 130 (nicht Android), Safari 16.4 |
| WebCodecs Ton | Safari erst ab 26 |
| WebCodecs braucht HTTPS | ja; ein Server mit blankem HTTP im Heimnetz bekommt es nicht |
| WebCodecs-Formate | kein MPEG-2-Bild, kein MP2, kein AC-3, kein E-AC-3 im Register |
| Zeilensprung in WebCodecs | Chrome hat erst in 144 einen Fehler mit Hardware-Decodern behoben; Firefox und Safari offen |
| AC-3 in Chrome | nein (Schalter ab Werk aus) |
| mpegts.js | 1.8.2 vom 14.8.2026, gepflegt. Packt AC-3 um, prüft aber nicht, ob der Browser es kann: Fehler statt Bild ohne Ton |
| Fertige Bibliothek mit allen Formaten | keine. libmedia (LGPL-3.0) kommt am nächsten: AC-3, E-AC-3 und MPEG-2 in WASM, MP2 nicht genannt |
| Vorbild für «Bild über MSE, Ton über WASM» | Web-Spieler von rtp2httpd (GPL-2.0): MP2 in WASM, Takt aus dem `AudioContext` mit Driftregelung |
| Speicher für die Pause | MSE fasst 100 bis 290 MB Bild; 30 bis 60 Minuten brauchen 1,8 bis 6,75 GB, also OPFS |
| OPFS | Chrome 102, Firefox 111, Safari 15.2, nur im Worker; Kontingent bis rund 60 % der Platte |
| Netzart im Browser | nur Chrome auf Android meldet sie; Firefox und Safari nichts |
| iPhone | MSE nur als `ManagedMediaSource` ab iOS 17.1 |

Für keinen der Wege gibt es eine veröffentlichte Messung der Umschaltzeit.
