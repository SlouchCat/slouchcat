# 04 Architektur

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: `02-entscheide.md`. Dieses Papier beschreibt System,
Datenweg, geteilten Empfang und Zustände. Der Senderwechsel steht in `05-senderwechsel.md`. Fassung 2
arbeitet die drei Prüfungen ein (`anhang/pruefung-4-umsetzung.md`, R-01 bis R-15).

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde K-1 bis K-26 aus Stufe 0 ein
(`docs/perf/live-tv-stufe-0.md` Abschnitt 8; LTV-024). Hier: K-1 (Ziel nach einem Bruch), K-2 (Ende nach
5 Minuten Störung), K-3 (Grenze für HLS-Ketten), K-4 (Startfrist), K-5 (erster Ringblock), K-7 (Zähler vor
dem Schub). Wo dieses Papier sagt, Stufe 0 messe oder bestätige einen Wert, gilt seit LTV-024: Gemessen ist,
was der Bericht nennt; das Übrige misst die Abnahme von Stufe 1 (`14` Abschnitt 6). «Festlegung des
Koordinators (Fassung 3)» steht in `02` Abschnitt 4.4.

## 1. Der Grundsatz in einem Satz

Der Server empfängt jeden Sender höchstens einmal, hält wenige Sekunden davon im Arbeitsspeicher und reicht
die Bytes unverändert als MPEG-TS über HTTP an jeden Zuschauer weiter; dekodiert wird nur im Gerät.

Daraus folgt, was es **nicht** gibt: kein FFmpeg, keinen Prozess je Zuschauer, keine Segmente, keine Datei
im Weg des Stroms, keine Sitzung, die vor dem Bild angelegt werden muss. Der Server schreibt kein Paket um
und schiebt kein eigenes ein.

Auf der Platte liegt nur, was nicht zum Strom gehört: die Tabellen, die Programmdaten (`live-epg.db`), die
Logos im Zwischenspeicher, eine abgelegte M3U-Datei und die Zwischendatei beim Lesen von XMLTV.

## 2. Überblick

```mermaid
flowchart LR
  subgraph Quellen
    MC[Multicast UDP/RTP]
    XT[Xtream, HTTP-TS]
    H1[HLS einfach]
    H2[HLS mit fMP4 oder getrenntem Ton]
  end
  subgraph Server["Slouchcat-Server, Paket internal/live"]
    EM[Empfänger je Sender-Quelle]
    RG[Ring je Sender, nur RAM]
    AB[Abgabe MPEG-TS über HTTP]
    HC[HLS-Zwischenspeicher]
    PL[Platzzähler je Zugang]
    WM[Warmhalter]
    KT[Katalog: Quellen, Sender, Programm]
  end
  subgraph Geräte
    TV[TV-App: Media3]
    HY[Handy-App: Media3]
    BR[Browser: MSE und WASM-Ton]
  end
  MC --> EM
  XT --> EM
  H1 --> EM
  EM --> RG --> AB
  H2 --> HC
  AB --> TV
  AB --> HY
  AB --> BR
  HC --> TV
  HC --> HY
  HC --> BR
  PL -.-> EM
  WM -.-> EM
  KT -.-> AB
```

## 3. Bausteine im Server

Alles liegt unter `server/internal/live`. Nur diese Pakete lesen und schreiben die Tabellen `live_*`
(Regel 2 sinngemäss; `depguard`). Kein Paket darunter importiert `os/exec`.

| Paket | Aufgabe |
|---|---|
| `live/catalog` | Quellen, Einträge, Sender, Gruppen, Favoriten, Rechte. Import und Aktualisierung. |
| `live/m3u`, `live/xtream` | Lesen von M3U-Listen und der Xtream-Schnittstelle. Reine Parser und Clients. |
| `live/guard` | Wähler mit Netzschutz und Freigaben je Quelle, Regel für Weiterleitungen (`11` S-10 bis S-15). |
| `live/iface` | Netzwerkkarten lesen, Karte für Multicast finden (`07` Abschnitt 6.2). |
| `live/draft` | Entwürfe des Assistenten im Arbeitsspeicher. |
| `live/ingest` | Empfänger: Multicast, HTTP-TS, HLS-Kette. Liefert 188-Byte-Pakete. |
| `live/ts` | MPEG-TS lesen: Synchronisation, PAT, PMT, Vollbild-Erkennung, PCR, Zähler für Paketfehler. |
| `live/hub` | Ring je Sender, Zuschauer-Zeiger, Zustände, Warmhalter, Platzzähler. |
| `live/serve` | `http.Handler` für den Strom und für durchgereichtes HLS. |
| `live/hlspass` | HLS durchreichen: Liste lesen und neu schreiben, Segmente einmal holen und kurz halten. |
| `live/epg` | Programmdaten: XMLTV und Xtream lesen, zuordnen, speichern. |
| `live/logo` | Logos holen, prüfen, verkleinern, ausliefern (`11` S-43). |
| `live/probe` | Formate eines Senders aus den ersten Paketen lesen (PMT, Kopf der Bild- und Tonströme). |
| `live/diag` | Zähler und Zustände für die Diagnose. |

### 3.1 Empfänger

Ein Empfänger gehört zu genau einer Quelle eines Senders und liefert ganze TS-Pakete in den Ring.

| Art | Verhalten |
|---|---|
| Multicast UDP | Beitritt auf der gespeicherten Schnittstelle. Ein Socket je Gruppe und Port, `IP_MULTICAST_ALL=0`. Lesen in Bündeln (`recvmmsg`), Empfangspuffer 4 MiB, soweit der Host es zulässt. Pakete eines zweiten Absenders derselben Gruppe werden verworfen und gezählt (`11` S-19). |
| Multicast RTP | Wie UDP. Erkennt den RTP-Kopf an den Versionsbits und am Sync-Byte hinter dem Kopf und entfernt ihn. Lücken in der RTP-Folgenummer zählen als Paketverlust. Feste Absenderadresse (`rtp://quelle@gruppe:port`) nutzt den Beitritt mit Absender (braucht IGMPv3). |
| HTTP-TS | Ein `GET`, endlos, mit einer Lesefrist von 2 s je Paketbündel. Kopfzeilen der Quelle aus der Liste (nur `User-Agent`, `Referer`, `Origin`) oder von der Verwaltung. Weiterleitungen nach `11` S-10. |
| HLS-Kette | Holt die Liste im Takt der Zieldauer, wählt bei mehreren Qualitäten die höchste, holt neue Segmente der Reihe nach und hängt sie an. AES-128 entschlüsselt der Empfänger. Start **zwei Segmente vor dem Ende** der Liste, damit das Gerät Vorrat hat, wenn das nächste Segment später erscheint. Grenzen nach `11` S-46. |

Jeder Empfänger richtet auf 188 Byte aus, bevor er schreibt. Der Ring nimmt nur ganze Pakete an. Damit ist
der Fehler des alten Baus (Blöcke quer durch Pakete) ausgeschlossen: Es gibt keine Stelle, an der ein Block
kein Vielfaches von 188 Byte ist. Verliert der Leser die Synchronisation, sucht er sie neu (drei Sync-Bytes
im Abstand von 188) und zählt einen Fehler.

**Nicht unterstützt** (Festlegung des Koordinators): Ströme mit mehreren Programmen, Pakete zu 192 oder
204 Byte und verschlüsselte Ströme (`transport_scrambling_control` ungleich 0 oder CA-Deskriptor in der
PMT). Der Assistent meldet sie; im Betrieb gilt ein solcher Sender als `gestört` mit fester Ursache.

### 3.2 Ring

Je Sender ein Ring im Arbeitsspeicher.

- **Inhalt:** TS-Pakete in Ankunftsfolge, unverändert.
- **Speicher:** ein fester Block je Sender, vorab belegt; keine Stücke je Paket. Das hält die
  Speicherbereinigung von Go aus dem Weg des Stroms. *Festlegung des Koordinators (Fassung 3, Befund K-5
  aus Stufe 0):* Der erste Block ist 4 MB gross. Braucht der Sender mehr (zwei Vollbildabstände, Regel
  unten), ersetzt der Ring den Block einmal durch einen Block der nötigen Grösse und gibt den alten frei.
  Grund: Am Wegwerf-Server waren die Ringe 1,5 bis 6,0 MB gross (bei 20 Mbit/s und 8 s Vollbildabstand
  38,9 MB); mit einem ersten Block von 16 MB je Sender lag der RSS bei 18 Sendern bei bis 386 MB, die Ringe
  zusammen bei 166 MB.
- **Grösse:** zwei Vollbildabstände, mindestens 3 Sekunden, ab Werk höchstens 16 MB (F-9). Passt ein
  Vollbildabstand plus 500 ms nicht in 16 MB (lange Abstände bei hoher Bitrate), wächst der Ring dieses
  Senders bis höchstens 48 MB. Passt er auch dann nicht, hat der Sender **kein Startbild**: Zuschauer steigen
  am Kopf ein und warten auf das nächste Vollbild, wie bei einem kalten Start; Diagnose und Assistent zeigen
  es. (Verfeinerung von F-9, Festlegung des Koordinators.)
- **Zeitbasis:** die PCR des Stroms, ersatzweise die PTS des Bildes. Vollbildabstand, Ringgrösse und
  Startbild rechnen in Medienzeit. Die Ankunftszeit dient nur der Frage, ob Daten ausbleiben. Grund: Ein
  HLS-Segment und ein TCP-Schub kommen in Zehntelsekunden an, enthalten aber Sekunden.
- **Verzeichnis:** Zu jedem Vollbild im Ring die Stelle seines ersten Pakets und seine Medienzeit. Dazu die
  jeweils letzte PAT und PMT als fertige Pakete, so wie die Quelle sie gesendet hat.
- **Zeiger:** Jeder Zuschauer hat einen Lesezeiger. Es gibt keine Kopie je Zuschauer.

**Vollbild erkennen:**

1. Kennzeichen `random_access_indicator` im Anpassungsfeld, **nur auf der PID des Bildes**. Muxer setzen es
   auch auf Ton- und PCR-Paketen.
2. Sonst der Anfang der Bilddaten: H.264 NAL-Typ 5 oder SEI «recovery point», HEVC NAL-Typen 16 bis 21,
   MPEG-2 Sequenzkopf mit I-Bild. Die Suche geht über Paket- und PES-Grenzen: Vor dem Bild stehen oft AUD,
   SPS, PPS und SEI, und ein Startcode kann auf zwei Pakete verteilt sein. Gefunden, geht der Leser auf das
   Paket mit `payload_unit_start_indicator` zurück; dort beginnt das Startbild.
3. Vollbilder ohne geschlossene Gruppe (SEI «recovery point», HEVC CRA, MPEG-2 ohne `closed_gop`) gelten als
   Startbild. Die Bilder davor, die auf Früheres verweisen, verwirft das Gerät (`06`): Media3 mit
   `FLAG_ALLOW_NON_IDR_KEYFRAMES`, der Umpacker im Browser von sich aus. Im Browser genügt das für H.264
   mit offenen Bildgruppen in Chromium nicht (Befund K-21 aus Stufe 0); der Browser beginnt deshalb am
   IDR-Bild, wo sein Leser es erkennt (`06` Abschnitt 3).

Nicht jede Quelle setzt das Kennzeichen. Die zweite Stufe liest nur Köpfe, nie ein ganzes Bild.

### 3.3 Abgabe

`GET /api/v1/live/channels/{id}/stream.ts`, `Content-Type: video/mp2t`, endlos. Ein `http.Handler` (Regel 6).

Ablauf für einen neuen Zuschauer:

1. Anmeldung und Recht prüfen (Abschnitt 6). Kein Schreibzugriff auf die Datenbank.
2. Sender im `hub` holen. Läuft kein Empfänger, wird er gestartet (kalter Start, `05` Abschnitt 4).
3. PAT und PMT senden.
4. Den Ring ab dem **Startbild** bis zum Kopf als Schub senden, so schnell die Verbindung es nimmt.
5. Danach jedes neue Paket, sobald es ankommt.

**Startbild:** das neueste Vollbild, das in Medienzeit mindestens 500 ms hinter dem Kopf liegt; sonst das
älteste im Ring. Grund: Der Ton zu einem Bild steht im Strom später als das Bild. Mit 500 ms Vorlauf enthält
der Schub Bild und Ton, und der Spieler kann sofort beides starten. Beim kalten Start gibt es nur ein
Vollbild: Der Server sendet ab diesem, der Ton folgt. Den Wert 500 ms bestätigt oder ändert Stufe 0.

**Zähler der vorangestellten Pakete** (Festlegung des Koordinators, Fassung 3, Befund K-7 aus Stufe 0): PAT
und PMT vor dem Schub gehen so hinaus, wie die Quelle sie gesendet hat, samt ihrem Paketzähler. Auf PID 0
und der PMT-PID springt der Zähler deshalb zwischen den vorangestellten Paketen und dem Schub. VLC meldet
diesen Sprung und spielt weiter. Der Server passt die Zähler nicht an; er schreibt kein Paket um
(Abschnitt 1).

**Vorrat:** Der Schub ist der Vorrat des Geräts. Er ist so alt wie das Startbild und damit je Wechsel
verschieden. Das Gerät regelt ihn danach über das Abspieltempo auf seinen Zielvorrat (`05` Abschnitt 5,
`06`). Der Server tut dafür nichts.

**Bruch:** Jeder Bruch im Strom beendet die Antwort; das Gerät stellt sofort einen neuen Abruf (Abschnitt 4).
Nach einem Bruch ohne neuen Inhalt (zu langsamer Zuschauer) liegt ein gültiges Startbild im Ring, und der
neue Abruf ist ein warmer Start. Nach einem Bruch mit neuem Inhalt (neue PMT, Wechsel der Quelle,
Ersatzquelle) liegt keines darin; der Abruf wartet wie ein kalter Start auf das nächste Vollbild (LTV-024,
Befund K-1 aus Stufe 0; Ziele in `14` Abschnitt 1.1). Brüche sind: Störung der Quelle, Wechsel der Quelle, neue Fassung der PMT,
`EXT-X-DISCONTINUITY` in einer HLS-Kette, und ein Lesezeiger, der hinter das Ende des Rings fällt (langsamer
Zuschauer). Der Server versetzt keinen Zeiger und setzt kein Kennzeichen im Strom. Ein langsamer Zuschauer
bremst nie den Empfang und nie andere Zuschauer; die Diagnose zählt seine Brüche.

**Fristen:** Jeder Schreibvorgang an einen Zuschauer hat eine Frist von 10 s. Läuft sie ab, schliesst der
Server die Verbindung; ein Gerät, das nicht mehr liest, hält weder Goroutine noch Platz (`11` S-24).

**Verbindung:** Jeder Wechsel ist ein neuer Abruf. Ob er über HTTP/2 auf der bestehenden Verbindung läuft
oder über eine eigene Verbindung, entscheidet die Messung in Stufe 0: Bei HTTP/2 können Bytes eines
abgebrochenen Schubs vor dem neuen ankommen. Eine Reserveverbindung gibt es nicht. Die Antwort trägt
`X-Accel-Buffering: no` und die Köpfe aus `11` S-17.

### 3.4 Durchgereichtes HLS

Für HLS-Quellen, die sich nicht ketten lassen (LTV-018). Gebaut in Stufe 4; vorher meldet der Assistent
solche Quellen als «noch nicht unterstützt».

- `GET /api/v1/live/channels/{id}/hls/index.m3u8` liefert eine Liste, die der Server aus dem gelesenen
  Modell **neu schreibt**, mit einer festen Liste erlaubter Tags (`11` S-16). Segmente und Schlüssel tragen
  Kennungen des Servers; die Adresse der Quelle erscheint nie, und kein Gerät ruft je eine fremde Adresse ab.
- Antworten tragen feste Medientypen und die Köpfe aus `11` S-17, nie den Typ der Quelle.
- Jedes Segment holt der Server genau einmal, gleich wie viele Zuschauer es wollen, und hält es für drei
  Zieldauern im Arbeitsspeicher, in den Grenzen von `11` S-46.
- Für den Platzzähler zählt ein so empfangener Sender als eine Verbindung.
- Warm heisst hier: Der Server liest die Liste weiter und holt die neuesten Segmente im Voraus.

### 3.5 Platzzähler

Je **Zugang** ein Zähler mit `limit` Plätzen. Ein Zugang ist Host und Benutzer (`account_key`); zwei Quellen
mit demselben Zugang, etwa Xtream und die M3U-Adresse desselben Anbieters, teilen einen Zähler. Ohne
Zugangsdaten gibt es keinen Zähler.

- Ein Platz gehört einem **Empfänger**, nicht einem Zuschauer. Zehn Zuschauer eines Senders: ein Platz.
- Bevor ein Empfänger verbindet, nimmt er einen Platz. Auch Prüfung und Testbild im Assistenten nehmen einen.
- **Limit:** bei Xtream aus `user_info.max_connections`; die Verwaltung kann es übersteuern. Trägt eine
  Adresse Zugangsdaten und lässt sich kein Limit lesen, gilt **Limit 1**, bis die Verwaltung es einträgt.
- **Reihenfolge bei vollem Zähler** (LTV-008):
  1. Hält dieselbe Gerätesitzung auf diesem Zugang schon einen Strom, übernimmt der neue Abruf dessen Platz:
     Der Server beendet zuerst den alten Strom der Sitzung und, falls niemand sonst zuschaut, dessen
     Empfänger. Ein Zuschauer bekommt nie `409` gegen seinen eigenen Wechsel.
  2. Sonst einen warmen Empfänger dieses Zugangs beenden.
  3. Sonst die nächste Quelle des Senders nehmen.
  4. Sonst abweisen mit `409 live_source_full` und der Liste der laufenden Sender dieses Zugangs.
- **Karenz:** Der Server wartet nach dem Schliessen nicht vorsorglich. Weist der Anbieter die neue
  Verbindung ab, wartet er die Karenz des Zugangs (`grace_ms`, Vorgabe 2 s; Stufe 0 misst sie je Anbieter)
  und versucht es einmal neu.
- **Abweisung durch den Anbieter trotz freiem Platz:** Nach drei Abweisungen in zehn Minuten senkt der
  Server das wirksame Limit um 1, nie unter 1, bis zur nächsten erfolgreichen Abfrage von `user_info`. Die
  Diagnose meldet es.
- **Neue Verbindungen:** je Zugang höchstens zwei je Sekunde. Warmwünsche warten, Zuschauer nicht.

Der Zähler ist die einzige Stelle, die Verbindungen zu einem Zugang öffnen darf.

```mermaid
sequenceDiagram
  participant A as Gerät A
  participant B as Gerät B
  participant S as Server
  participant Q as Anbieter (Limit 2)
  participant C as Gerät C
  A->>S: GET Sender 1
  S->>Q: Verbindung 1 (Platz 1)
  S->>A: PAT, PMT, Schub, Strom
  B->>S: GET Sender 1
  Note over S: Empfänger läuft: kein neuer Platz
  S->>B: PAT, PMT, Schub ab Startbild, Strom
  B->>S: GET Sender 2
  S->>Q: Verbindung 2 (Platz 2)
  S->>B: Strom Sender 2
  A->>S: GET Sender 3 (Zähler voll)
  Note over S: A hält Platz 1 allein: Übergabe
  S--xQ: Verbindung 1 schliessen
  S->>Q: Verbindung für Sender 3
  S->>A: Strom Sender 3
  C->>S: GET Sender 4 (Zähler voll, kein warmer, keine zweite Quelle)
  S->>C: 409 live_source_full: es laufen Sender 2 und 3
```

### 3.6 Warmhalter

Teil von `live/hub`. Führt je Zuschauer die Liste der Sender, die warm sein sollen (LTV-005), und bittet um
Empfänger ohne Zuschauer. Einzelheiten in `05` Abschnitt 2.

## 4. Zustände eines Senders

Vier Zustände, eine Stelle, die sie setzt (`hub`).

```mermaid
stateDiagram-v2
  [*] --> aus
  aus --> startet: Zuschauer oder Warmhalter
  startet --> empfängt: erstes Vollbild im Ring
  startet --> gestört: Startfrist oder Fehler
  empfängt --> gestört: 2 s ohne Nutzpaket (HLS-Kette länger) oder Verbindung weg
  gestört --> empfängt: Vollbild wieder im Ring
  gestört --> aus: kein wartender Abruf und Nachlauf 60 s vorbei, oder 5 min gestört
  empfängt --> aus: kein Zuschauer, kein Warmwunsch, Nachlauf 60 s vorbei
```

«Warm» und «läuft» sind kein eigener Zustand: `empfängt` mit null oder mit mindestens einem Zuschauer.

**Startfrist** (Festlegung des Koordinators, Fassung 3, Befund K-4 aus Stufe 0): der Vollbildabstand des
Senders plus 5 s. Den Vollbildabstand kennt der Server aus der letzten Prüfung oder dem letzten Empfang des
Senders; ist er unbekannt, rechnet er mit 10 s, dem längsten Abstand aus `05` Abschnitt 1. Die 5 s sind die
bisherige Frist; sie bleiben für Verbindung und Beitritt. Grund: Eine feste Frist von 5 s ist kürzer als die
langen Vollbildabstände, mit denen der Ring rechnet (am Aufbau 8 s); ein kalter Start scheiterte einmal daran.

**Ohne Nutzpaket bei HLS-Ketten** (Festlegung des Koordinators, Fassung 3, Befund K-3 aus Stufe 0): Eine
HLS-Kette liefert Daten nur einmal je Zieldauer. Für sie gilt statt 2 s die Grenze 1,5 Zieldauern plus 2 s;
so mass es der Wegwerf-Server über 30 Minuten ohne falschen Bruch.

**Störung.** Wird ein Sender `gestört`, schliesst der `hub` die Antworten aller seiner Zuschauer (Bruch) und
verbindet die Quelle neu: sofort, dann nach 1, 2 und 5 Sekunden, danach alle 5 Sekunden. 3 Sekunden nach
dem letzten Nutzpaket wechselt er auf die nächste Quelle des Senders, falls es eine gibt (F-3; Zeitleiste
in `12` Abschnitt 2). Die Geräte stellen sofort einen
neuen Abruf; der Server hält ihn offen wie bei einem kalten Start und sendet PAT, PMT und Schub, sobald
wieder ein Vollbild im Ring steht. Nach 5 Minuten endet der Empfänger. Ein wartender Abruf hat seinen Kopf
mit 200 schon bekommen; er kann kein `503` mehr erhalten, und der Server beendet ihn ohne Daten. Das Gerät
erfährt den Zustand aus seinem nächsten Abruf, den der Server sofort mit `503 live_source_down` beantwortet
(Befund K-2 aus Stufe 0; Einzelheiten in `12` Abschnitt 2). Die ganze Zeitleiste für Server und Gerät steht in `12` Abschnitt 2; sie ist die
einzige Stelle dafür.

**Ersatzquelle.** Der Sender bleibt auf der Ersatzquelle, bis sie ausfällt oder der Empfänger endet. Der
nächste Start beginnt wieder bei der ersten Quelle. Die erste Quelle wird nicht nebenher weiter versucht;
das würde einen Platz kosten.

Der alte Bau hatte acht Zustände, sieben Arten von Sperren und ein Neustartbudget. Hier gibt es nichts neu
zu starten ausser einer Netzverbindung.

## 5. Datenweg je Gerät

| Schritt | TV-App und Handy-App | Browser |
|---|---|---|
| Abruf | OkHttp, eigener Leser | `fetch` in einem Worker |
| Auspacken | Media3 `TsExtractor` | eigener TS-Leser im Worker |
| Bild | `MediaCodec` des Geräts | Umpacken nach fMP4, MSE, `video`-Element |
| Ton, wenn das Gerät ihn kann | `MediaCodec` | fMP4 über MSE |
| Ton, wenn dem Gerät der Decoder fehlt (AC-3, E-AC-3, MP2) | FFmpeg-Tondecoder in der App | WASM-Decoder, WebAudio |
| Vorrat halten | Abspieltempo 0,98 bis 1,02 nach Füllstand | ebenso |
| Bruch | neuer Abruf, Spieler neu vorbereiten | neuer Abruf, `SourceBuffer` neu aufsetzen |
| Pause | Ringdatei im Zwischenspeicher der App | Ringdatei in OPFS |

Einzelheiten in `06-clients.md`.

## 6. Anmeldung am Strom

Der Strom ist eine gewöhnliche `scoped`-Operation mit `x-clients: [app, tv]`.

- Die Apps senden ihr Bearer-Token im Kopf. Der Browser sendet sein Sitzungs-Cookie, weil er den Strom mit
  `fetch` holt und nicht über ein `video`-Element mit Adresse. Bei Cookie-Sitzungen verlangt der Abruf
  zusätzlich den Kopf des CSRF-Schutzes oder `Sec-Fetch-Site: same-origin`, weil er Empfänger startet und
  Plätze belegt (`11` S-23).
- Es gibt **kein Token in der Adresse**. Nichts Geheimes steht in einer URL, also auch nicht in Logs eines
  Proxys.
  **Festlegung des Koordinators:** F-7 nannte in der Frage an Marco ein «kurzlebiges Token». Die Sitzung
  erfüllt denselben Zweck ohne Geheimnis in der Adresse und ohne Aufruf vor dem ersten Strom.
- Der Handler prüft über `authorize`: gültige Sitzung, gewähltes Profil, Hauptschalter und Live-TV für das
  Profil eingeschaltet, Sender in den erlaubten Gruppen. Nicht erlaubt heisst 404; das gilt auch, wenn der
  Hauptschalter aus ist.
- **Schauzeit:** Das tägliche Schauzeit-Limit des Profils (K-5) gilt, und Live-Minuten zählen darauf. Ist es
  erreicht, antwortet der Abruf mit der bestehenden `403 watch_limit_reached` (`11` S-25).
- Die Rechte eines Profils liegen im Arbeitsspeicher und werden bei jeder Änderung neu geladen. Der Abruf
  eines Stroms liest höchstens einmal aus der Datenbank (Sitzung) und schreibt nie.
- Jede Minute prüft der Server laufende Ströme gegen Sitzung, Recht und Schauzeit und schliesst, was nicht
  mehr gilt. Im selben Takt schreibt er die verbrauchten Minuten und den zuletzt gesehenen Sender.

Das Gerät nennt nie eine Adresse einer Quelle, nur die Kennung eines Senders. Der Server ist damit kein
offener Proxy (F-7).

## 7. Direktweg

Schaltet die Verwaltung für eine Quelle oder einen Sender «Direkt» ein (LTV-003), gilt:

- Nur die Apps nutzen ihn (F-8). `GET /api/v1/live/channels/{id}/direct` liefert die Adresse der Quelle und
  ihre Kopfzeilen. Der Browser bekommt 404 und nimmt den Server.
- Gesperrt für Multicast, für Zugänge mit Limit und für alle Xtream-Quellen. Die Antwort kommt nur über TLS
  und nur an Profile ohne Altersgrenze; sonst 404, und die App nimmt den Server (`11` S-06, Festlegung des
  Koordinators).
- Die App spielt die Adresse mit derselben Kette. Es gibt keinen Start am Vollbild, kein Warmhalten und keine
  Ersatzquelle; die App wartet auf das nächste Vollbild der Quelle.
- Die Verwaltung bestätigt beim Einschalten, dass Adresse und Zugangsdaten an die Geräte gehen und dass
  Ausschalten nichts widerruft.

## 8. Was im Arbeitsspeicher liegt und was in der Datenbank

| Im Arbeitsspeicher, flüchtig | In der Datenbank |
|---|---|
| Ringe, Zeiger, Zustände, Platzzähler | Quellen, Einträge, Sender, Gruppen |
| Warmwünsche je Zuschauer | Rechte, Favoriten, zuletzt gesehener Sender |
| HLS-Segmente (drei Zieldauern) | Programmdaten (eigene Datei) |
| Zähler der Diagnose, Entwürfe des Assistenten | Freigegebene Ziele im Heimnetz |

Ein Neustart des Servers verliert nur Flüchtiges. Die Geräte stellen ihren Abruf neu und sehen einen kalten
Start.

## 9. Grössenordnung

Am Wegwerf-Server gemessen, was der Bericht der Stufe 0 nennt (A-21: 0,8 % eines Kerns je warmem Sender);
die Werte an echten Quellen liefert die Abnahme von Stufe 1 nach `docs/perf`.

| Grösse | Erwartung |
|---|---|
| RAM je empfangenem Sender | 4 bis 16 MB (Ring), in Ausnahmen bis 48 MB |
| RAM bei 12 warmen und 6 laufenden Sendern | unter 300 MB, mit dem ersten Ringblock von 4 MB (Abschnitt 3.2). Am Wegwerf-Server mit ersten Blöcken von 16 MB gemessen: Ringe 166 MB, RSS bis 386 MB bei 18 Sendern (Bericht Stufe 0, A-21); die Abnahme von Stufe 1 misst neu (AK-1-31) |
| RAM höchstens | 512 MB für alle Ringe und HLS-Segmente zusammen |
| CPU je Sender | Kopieren von 1 bis 2 MB je Sekunde: ein Bruchteil eines Kerns |
| CPU je Zuschauer | ein Schreibvorgang je Paketbündel |
| Platte | keine Zugriffe im Weg des Stroms |
| Prozesse | keine zusätzlichen |

Obergrenzen ab Werk: 12 warme Sender, 32 empfangene Sender, 512 MB für Ringe und Segmente; alle drei in der
Verwaltung einstellbar. Ist eine Obergrenze erreicht, weicht zuerst ein warmer Sender, dann wird abgewiesen.
Die 12 warmen Plätze werden unter den Zuschauern gerecht geteilt (`05` Abschnitt 2.2).
