# 04 Architektur

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: `02-entscheide.md`. Dieses Papier beschreibt System,
Datenweg, geteilten Empfang und Zustände. Der Senderwechsel steht in `05-senderwechsel.md`.

## 1. Der Grundsatz in einem Satz

Der Server empfängt jeden Sender höchstens einmal, hält wenige Sekunden davon im Arbeitsspeicher und reicht
die Bytes unverändert als MPEG-TS über HTTP an jeden Zuschauer weiter; dekodiert wird nur im Gerät.

Daraus folgt, was es **nicht** gibt: kein FFmpeg, keinen Prozess je Zuschauer, keine Segmente, keine Datei
auf der Platte des Servers, keine Sitzung, die vor dem Bild angelegt werden muss.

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
| `live/ingest` | Empfänger: Multicast, HTTP-TS, HLS-Kette. Liefert 188-Byte-Pakete. |
| `live/ts` | MPEG-TS lesen: Synchronisation, PAT, PMT, Vollbild-Erkennung, PCR, Zähler für Paketfehler. |
| `live/hub` | Ring je Sender, Zuschauer-Zeiger, Zustände, Warmhalter, Platzzähler. |
| `live/serve` | `http.Handler` für den Strom und für durchgereichtes HLS. |
| `live/hlspass` | HLS durchreichen: Liste umschreiben, Segmente einmal holen und kurz halten. |
| `live/epg` | Programmdaten: XMLTV und Xtream lesen, zuordnen, speichern. |
| `live/probe` | Formate eines Senders aus den ersten Paketen lesen (PMT, Kopf der Bild- und Tonströme). |
| `live/diag` | Zähler und Zustände für die Diagnose. |

### 3.1 Empfänger

Ein Empfänger gehört zu genau einer Quelle eines Senders und liefert ganze TS-Pakete in den Ring.

| Art | Verhalten |
|---|---|
| Multicast UDP | Beitritt auf der gespeicherten Schnittstelle. Ein Socket je Gruppe und Port, `IP_MULTICAST_ALL=0`. Lesen in Bündeln (`recvmmsg`), Empfangspuffer 4 MiB, soweit der Host es zulässt. |
| Multicast RTP | Wie UDP. Erkennt den RTP-Kopf an den Versionsbits und am Sync-Byte hinter dem Kopf und entfernt ihn. Lücken in der RTP-Folgenummer zählen als Paketverlust. Feste Absenderadresse (`rtp://quelle@gruppe:port`) nutzt den Beitritt mit Absender (braucht IGMPv3). |
| HTTP-TS | Ein `GET`, endlos. Kopfzeilen der Quelle (User-Agent, Referer) aus der Liste oder von der Verwaltung. Weiterleitungen folgen, jede Adresse wird vom Netzschutz geprüft. |
| HLS-Kette | Holt die Liste im Takt der Zieldauer, wählt bei mehreren Qualitäten die höchste, holt neue Segmente der Reihe nach und hängt sie an. AES-128 entschlüsselt der Empfänger. Start mit dem neuesten Segment. |

Jeder Empfänger richtet auf 188 Byte aus, bevor er schreibt. Der Ring nimmt nur ganze Pakete an. Damit ist
der Fehler des alten Baus (Blöcke quer durch Pakete) ausgeschlossen: Es gibt keine Stelle, an der ein Block
kein Vielfaches von 188 Byte ist.

### 3.2 Ring

Je Sender ein Ring im Arbeitsspeicher.

- **Inhalt:** TS-Pakete in Ankunftsfolge, unverändert.
- **Grösse:** zwei Vollbildabstände, mindestens 3 Sekunden, höchstens 16 MB (F-9). Der Vollbildabstand wird
  laufend gemessen; der Ring wächst bis zur Obergrenze.
- **Verzeichnis:** Zu jedem Vollbild im Ring die Stelle seines ersten Pakets und die Ankunftszeit. Dazu die
  jeweils letzte PAT und PMT als fertige Pakete.
- **Zeiger:** Jeder Zuschauer hat einen Lesezeiger. Es gibt keine Kopie je Zuschauer.

**Vollbild erkennen**, in dieser Reihenfolge:

1. Kennzeichen `random_access_indicator` im Anpassungsfeld des Pakets.
2. Sonst der Anfang der Bilddaten: H.264 NAL-Typ 5 oder SEI «recovery point», HEVC NAL-Typen 16 bis 21,
   MPEG-2 Sequenzkopf mit I-Bild.

Nicht jede Quelle setzt das Kennzeichen. Die zweite Stufe liest nur den Anfang eines Bildes, kein ganzes Bild.

### 3.3 Abgabe

`GET /api/v1/live/channels/{id}/stream.ts`, `Content-Type: video/mp2t`, endlos. Ein `http.Handler` (Regel 6).

Ablauf für einen neuen Zuschauer:

1. Anmeldung und Recht prüfen (Abschnitt 6). Kein Schreibzugriff auf die Datenbank.
2. Sender im `hub` holen. Läuft kein Empfänger, wird er gestartet (kalter Start, `05` Abschnitt 4).
3. PAT und PMT senden.
4. Den Ring ab dem **Startbild** bis zum Kopf als Schub senden, so schnell die Verbindung es nimmt.
5. Danach jedes neue Paket, sobald es ankommt.

**Startbild:** das neueste Vollbild, das mindestens 500 ms hinter dem Kopf liegt; sonst das vorletzte. Grund:
Der Ton zu einem Bild steht im Strom später als das Bild. Mit 500 ms Vorlauf enthält der Schub Bild und Ton,
und der Spieler kann sofort beides starten. Den Wert 500 ms bestätigt oder ändert Stufe 0.

**Langsamer Zuschauer:** Fällt ein Lesezeiger hinter das Ende des Rings, springt er auf das neueste Startbild
und der Zähler «übersprungen» steigt. Geschieht das dreimal in einer Minute, schliesst der Server die
Verbindung; das Gerät verbindet neu. Ein langsamer Zuschauer bremst nie den Empfang und nie andere Zuschauer.

**Verbindung:** Wo TLS anliegt, läuft die Abgabe über HTTP/2; ein Senderwechsel ist dann ein neuer Strom auf
der bestehenden Verbindung. Ohne TLS hält das Gerät eine zweite Verbindung in Reserve (`05` Abschnitt 3).
Die Antwort trägt `X-Accel-Buffering: no` und `Cache-Control: no-store`, damit ein vorgeschalteter Proxy
nicht puffert.

### 3.4 Durchgereichtes HLS

Für HLS-Quellen, die sich nicht ketten lassen (LTV-018).

- `GET /api/v1/live/channels/{id}/hls/index.m3u8` liefert die umgeschriebene Liste. Segmente und Schlüssel
  tragen undurchsichtige Kennungen; die Adresse der Quelle erscheint nie.
- Jedes Segment holt der Server genau einmal, gleich wie viele Zuschauer es wollen, und hält es für drei
  Zieldauern im Arbeitsspeicher.
- Für den Platzzähler zählt ein so empfangener Sender als eine Verbindung.
- Warm heisst hier: Der Server liest die Liste weiter und holt die neuesten Segmente im Voraus.

### 3.5 Platzzähler

Je Zugang (eine Quelle mit Zugangsdaten) ein Zähler mit `limit` Plätzen. Ohne Limit ist er unbegrenzt.

- Ein Platz gehört einem **Empfänger**, nicht einem Zuschauer. Zehn Zuschauer eines Senders: ein Platz.
- Bevor ein Empfänger verbindet, nimmt er einen Platz. Auch die Prüfung im Assistenten nimmt einen.
- Ein Platz ist erst frei, wenn die Verbindung geschlossen ist und eine Karenz von 2 Sekunden vorbei ist
  (Anbieter zählen verzögert; der Wert wird in Stufe 0 je Anbieter geprüft).
- Reihenfolge bei vollem Zähler (LTV-008): warmen Empfänger dieses Zugangs beenden, sonst nächste Quelle des
  Senders, sonst abweisen mit `409 live_source_full` und der Liste der laufenden Sender.

Das Limit liest der Server bei Xtream aus `user_info.max_connections`. Die Verwaltung kann es senken oder
erhöhen. Der Zähler ist die einzige Stelle, die Verbindungen zu einem Zugang öffnen darf.

### 3.6 Warmhalter

Führt je Zuschauer die Liste der Sender, die warm sein sollen (LTV-005), und bittet den `hub` um Empfänger
ohne Zuschauer. Einzelheiten in `05` Abschnitt 2.

## 4. Zustände eines Senders

Vier Zustände, eine Stelle, die sie setzt (`hub`).

```mermaid
stateDiagram-v2
  [*] --> aus
  aus --> startet: Zuschauer oder Warmhalter
  startet --> empfängt: erstes Vollbild im Ring
  startet --> gestört: Frist 5 s oder Fehler
  empfängt --> gestört: 2 s ohne Daten oder Verbindung weg
  gestört --> empfängt: Daten wieder da
  gestört --> aus: kein Zuschauer mehr
  empfängt --> aus: kein Zuschauer, kein Warmwunsch, Nachlauf 60 s vorbei
```

«Warm» und «läuft» sind kein eigener Zustand: `empfängt` mit null oder mit mindestens einem Zuschauer.

**Wiederverbinden** im Zustand `gestört`: sofort, dann nach 1, 2 und 5 Sekunden, danach alle 5 Sekunden.
Nach 3 Sekunden wechselt der `hub` auf die nächste Quelle des Senders, falls es eine gibt (F-3). Die
Zuschauer behalten ihre Verbindung; der Strom setzt mit PAT, PMT und einem Vollbild neu ein. Das erste Paket
nach der Lücke trägt das Kennzeichen `discontinuity_indicator`, damit die Spieler ihre Uhr neu setzen.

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
| Pause | Ringdatei im Zwischenspeicher der App | Ringdatei in OPFS |

Einzelheiten in `06-clients.md`.

## 6. Anmeldung am Strom

Der Strom ist eine gewöhnliche `scoped`-Operation mit `x-clients: [app, tv]`.

- Die Apps senden ihr Bearer-Token im Kopf. Der Browser sendet sein Sitzungs-Cookie, weil er den Strom mit
  `fetch` holt und nicht über ein `video`-Element mit Adresse.
- Es gibt deshalb **kein Token in der Adresse**. Nichts Geheimes steht in einer URL, also auch nicht in
  Logs eines Proxys.
  **Festlegung des Koordinators:** F-7 nannte in der Frage an Marco ein «kurzlebiges Token». Die Sitzung
  erfüllt denselben Zweck ohne Geheimnis in der Adresse und ohne Aufruf vor dem ersten Strom.
- Der Handler prüft über `authorize`: gültige Sitzung, gewähltes Profil, Live-TV für das Profil eingeschaltet,
  Sender in den erlaubten Gruppen, erlaubte Tageszeit. Nicht erlaubt heisst 404.
- Die Rechte eines Profils liegen im Arbeitsspeicher und werden bei jeder Änderung neu geladen. Der Abruf
  eines Stroms liest höchstens einmal aus der Datenbank (Sitzung) und schreibt nie.
- Läuft die erlaubte Tageszeit ab, während ein Strom läuft, schliesst der Server ihn zur vollen Minute.

Das Gerät nennt nie eine Adresse einer Quelle, nur die Kennung eines Senders. Der Server ist damit kein
offener Proxy (F-7).

## 7. Direktweg

Schaltet die Verwaltung für eine Quelle oder einen Sender «Direkt» ein (LTV-003), gilt:

- Nur die Apps nutzen ihn (F-8). `GET /api/v1/live/channels/{id}/direct` liefert die Adresse der Quelle und
  ihre Kopfzeilen. Der Browser bekommt 404 und nimmt den Server.
- Gesperrt für Multicast und für Quellen mit Limit.
- Die App spielt die Adresse mit derselben Kette. Es gibt keinen Start am Vollbild, kein Warmhalten und keine
  Ersatzquelle; die App wartet auf das nächste Vollbild der Quelle.
- Die Verwaltung sieht beim Einschalten den Hinweis, dass Adresse und Zugangsdaten an die Geräte gehen.

## 8. Was im Arbeitsspeicher liegt und was in der Datenbank

| Im Arbeitsspeicher, flüchtig | In der Datenbank |
|---|---|
| Ringe, Zeiger, Zustände, Platzzähler | Quellen, Einträge, Sender, Gruppen |
| Warmwünsche je Zuschauer | Rechte, Favoriten, zuletzt gesehener Sender |
| HLS-Segmente (drei Zieldauern) | Programmdaten (eigene Datei) |
| Zähler der Diagnose | Freigegebene Ziele im Heimnetz |

Ein Neustart des Servers verliert nur Flüchtiges. Die Geräte verbinden neu und sehen einen kalten Start.

## 9. Grössenordnung

Nicht gemessen; Stufe 0 und Stufe 1 liefern die Werte nach `docs/perf`.

| Grösse | Erwartung |
|---|---|
| RAM je empfangenem Sender | 4 bis 16 MB (Ring) |
| RAM bei 12 warmen und 6 laufenden Sendern | unter 300 MB |
| CPU je Sender | Kopieren von 1 bis 2 MB je Sekunde: ein Bruchteil eines Kerns |
| CPU je Zuschauer | ein Schreibvorgang je Paketbündel |
| Platte | keine Zugriffe im Betrieb |
| Prozesse | keine zusätzlichen |

Obergrenzen ab Werk: 12 warme Sender, 32 empfangene Sender insgesamt, beides in der Verwaltung einstellbar.
Ist die Obergrenze der empfangenen Sender erreicht, weicht zuerst ein warmer Sender, dann wird abgewiesen.
