# Quellen-Simulator für Live-TV (`livetest`, `livesim`)

Testcode für Konzept 28 (Testplan `docs/planning/28-live-tv/17-test-und-abnahme.md`, Abschnitt 2.1;
Planschritt 0.7). Der Simulator ist die einzige Live-Quelle für Tests und Abnahmen: Er liefert, was
IPTV-Quellen liefern, und stört auf Befehl. Alle Dateien tragen das Build-Tag `livetest`; das
Release-Binary enthält nichts davon. Keine echte Quelle, keine echte Adresse, keine Zugangsdaten:
Namen und Werte sind erfunden (`Testsender …`, `*.example.invalid`, Xtream-Konto
`livetest-user`/`livetest-pass`).

- Bibliothek: `server/internal/live/livetest` (nur `_test.go`-Dateien und `cmd/livesim` dürfen sie
  importieren, depguard-Regel `test-helpers`).
- Programm: `server/cmd/livesim`, gleicher Simulator als eigener Prozess.
- Teststrom-Dateien: `task testdata:live` (siehe `testdata/live/README.md`).

## Starten

```bash
task testdata:live                         # einmal: Ströme Q-A bis Q-P und M3U-Korpora erzeugen
task live:sim                              # 127.0.0.1:8190, Ströme aus testdata/media/live
task live:sim LIVE_SIM_PORT=8290 -- -speed 4 -burst -tls-listen 127.0.0.1:8291
```

Ohne erzeugte Dateien spielt `livesim` nur die vier synthetischen Sender `syn-h264`, `syn-hevc`,
`syn-mpeg2` und `syn-noaudio` (gültige Pakete und Zeitstempel, aber kein dekodierbares Bild).

Flags: `-listen` (Standard `127.0.0.1:8190`), `-tls-listen` (HTTPS mit selbst signiertem Zertifikat),
`-media` (Ordner mit `*.ts`, Sendername = Dateiname), `-speed` (Uhr schneller als Echtzeit),
`-segment` (HLS-Segmentlänge, Standard 2 s), `-window` (Segmente je Liste, Standard 6), `-burst`
(HTTP-TS beginnt beim letzten Keyframe), `-synthetic=false`, `-dns-answers 203.0.113.10,10.0.0.1`
(startet den Rebinding-Resolver auf 127.0.0.1 und meldet seine Adresse), `-write-corpora <ordner>`
mit `-base <url>` (schreibt die M3U-Korpora und die XMLTV-Programme ausser `large` und endet). Beim Start meldet `livesim` eine Zeile
`msg=listening addr=http://… channels=…`.

UDP-Sender (Stufe H, Abschnitt «UDP, RTP und Multicast» unten): `-udp 127.0.0.1:5000` (MPEG-TS in
UDP), `-rtp 127.0.0.1:5002` (MPEG-TS in RTP), `-multicast 239.255.0.1:5004` mit `-multicast-if lo`
(Standard) und `-multicast-rtp`, dazu `-udp-channel <sender>` (Standard: der erste) und `-udp-loss <n>`
(jedes n-te Paket fehlt). Je Sender eine Zeile `msg="udp sending" flag=… to=… from=… channel=…`.

### Auf dev (CT 192) für Abnahmen

```bash
task live:sim:build                        # server/bin/livesim: statisch, CGO aus, Tag livetest
scp server/bin/livesim root@<dev>:/opt/livesim/
rsync -a testdata/media/live/ root@<dev>:/opt/livesim/media/
# auf dev, als eigener Container neben Slouchcat:
docker run -d --name livesim --restart unless-stopped -p 8190:8190 \
  -v /opt/livesim/livesim:/livesim:ro -v /opt/livesim/media:/media:ro \
  gcr.io/distroless/static-debian12 /livesim -listen 0.0.0.0:8190 -media /media
```

Achtung: Der Live-Empfang des Servers lehnt nach `12` Abschnitt 4 jede Adresse im Heimnetz und im
Docker-Netz ab. Eine Quelle auf `http://<dev-ip>:8190/…` erreicht ein Release-Server darum erst mit
festen Zielen der Quelle (Stufe H) oder als Test-Build, dessen Dialer die Adresse des Simulators
zulässt. Das ist eine offene Frage für den Abnahmeaufbau der Stufe 1a, nicht für den Simulator.

## Pfade

| Pfad | Antwort |
|---|---|
| `/ts/<sender>` und jeder Pfad darunter | HTTP-TS, Endlosstrom aus der Schleife, Zeitstempel und Zähler laufen über die Schleife weiter |
| `/hls/<sender>/index.m3u8` | Live-Medienliste (TS-Segmente ab Keyframe, mit PAT und PMT vorne), Fenster 6 Segmente, Folge ab 1000 |
| `/hls/<sender>/<folge>.ts` | Segment; 404 wenn noch nicht fertig oder älter als drei Fenster |
| `/hls/<sender>/master.m3u8` | übergeordnete Liste: der Sender und seine `Variants` |
| `/hls/hostile/<fall>.m3u8` | feindliche Listen: `forbidden-segment`, `forbidden-variant`, `forbidden-key`, `redirect-segment`, `bad-scheme`, `target-zero`, `target-huge`, `loop`, `deep` (fünf Ebenen), `many-variants` (40), `oversize` (über 1 MiB), `html`, `drm-sample-aes`, `drm-fairplay`, `drm-widevine`, `drm-session-key`, `seq-jump` (+20 je Abruf), `empty` |
| `/player_api.php?username=…&password=…[&action=…]` | Xtream: Anmeldung (`user_info`, `server_info`), `get_live_categories`, `get_live_streams[&category_id=]`; VOD- und Serienaktionen antworten mit einer VOD-Kategorie |
| `/live/<user>/<pass>/<id>.ts` und `.m3u8` | Xtream-Strom als HTTP-TS oder HLS; falsches Passwort 401 |
| `/get.php?username=…&password=…&type=m3u_plus&output=ts` | Senderliste des Panels |
| `/xmltv.php?username=…&password=…` | XMLTV des Panels: die Sender des Simulators (`<name>.livetest` wie `epg_channel_id`), zwei Tage, eine Sendung je Stunde; falsches Passwort 401; folgt dem Alias `xtream` |
| `/epg/<programm>.<endung>` | XMLTV-Programme (unten); Endung `.xml` roh, `.xml.gz` gzip, `.zip` zip (ein Eintrag `guide.xml`), `.xml.bz2` bzip2; `?pack=raw\|gzip\|zip\|bzip2` packt anders als die Endung, `?ce=gzip` setzt eine falsche `Content-Encoding`; `ETag` und `Last-Modified`, `If-None-Match`/`If-Modified-Since` geben 304; `/epg/<alias>.<endung>` nach `POST /_sim/epg/<alias>` |
| `/m3u/<korpus>.m3u` | M3U-Korpora (unten); `/m3u/<alias>.m3u` nach `POST /_sim/list/<alias>` |
| `/logo/<n>.png` | 64×64-PNG |
| `/redirect/<n>/<pfad>` | n Weiterleitungen (302), dann `<pfad>` |
| `/redirect/to?url=<u>&code=<c>` | eine Weiterleitung an jede Adresse |
| `/redirect/private/<art>` | an ein verbotenes Ziel: `rfc1918`, `router`, `metadata`, `cgnat`, `ula`, `mapped`, `loopback`, `loopback6`, `unspecified` |
| `/redirect/loop`, `/redirect/pingpong/a` | Kreis |
| `/redirect/downgrade/<pfad>` (am TLS-Port) | https → http; `/redirect/upgrade/<pfad>` umgekehrt |
| `/status/<code>` | dieser Status |

Jede Antwort übernimmt ihre Verbindung und schliesst sie danach (`Connection: close`): Eine Anfrage
ist eine Verbindung, ein Abbruch ist ein echter Abbruch.

**M3U-Korpora:** `valid-100`, `valid-1000`, `valid-10000`, `valid-100000`, `entries-300000` (mit
`tvg-id`, `tvg-name`, `tvg-logo`, `tvg-chno`, `group-title`, `url-tvg`; jeder 10. Eintrag ein Film unter
`/movie/`, jeder 15. eine Serienfolge unter `/series/`, `CorpusEntries(n)` nennt die Zahl der Sender),
`shrunk` (90 % weniger als `valid-1000`), `features` (Anführungszeichen, Komma im Namen, doppelte
Attribute, `#EXTVLCOPT`, `|User-Agent=`, `#EXTHTTP`, `#EXTGRP`, Dauer 0, ohne URL, Leerzeilen),
`bom`, `crlf`, `mixed-eol`, `latin1`, `cp1252`, `no-header`, `html-login`, `empty`, `truncated`,
`long-line` (10 MB), `hls-instead`, `private-500` (`10.0.0.1–250:1–2`), `hostile` (verbotene Schemata
und Ziele, Logos aus Dateien und dem Heimnetz, 5-KiB-Attribut, 1000 Attribute, Steuerzeichen,
ungültiges UTF-8, Skript-Text, Kopfzeilen ins Heimnetz).

**XMLTV-Programme** (Stufe 2, Testplan `17` 2.3; alles erfunden, Bilder nur als Verweis auf
`/logo/`): `small` (5 Sender `testsender-001.livetest` bis `-005` wie die `tvg-id` der M3U-Korpora,
zwei Tage ab Basis, rund 240 Sendungen mit allen Angaben: Titel de/en, Untertitel, Beschreibung,
Kategorien, `xmltv_ns`, `onscreen`, `dd_progid`, `new`, `previously-shown`, `date`, ein Bild; der
fünfte Sender schreibt dieselben Zeiten mit `+0100`), `shrunk` (40 % davon, unter der Schwelle von
50 %), `zones` (feste Daten: `+0100`, `-0500`, `Z`, ohne Versatz, Nacht der Umstellung am 29. März und
am 25. Oktober 2026 in Zürich, Mitternacht), `large` (5'000 Sender, 7 Tage, rund 2,4 Mio. Sendungen,
nur als Strom, `?channels=&days=` verkleinern); je Regel aus `09` Abschnitt 4 eine Datei: `no-title`,
`no-start`, `no-stop`, `stop-before-start`, `over-24h`, `overlap`, `duplicate`, `unknown-channel`,
`control-chars`, `nbsp`, `charset-utf-8`, `charset-utf-16` (mit BOM), `charset-iso-8859-1`,
`charset-windows-1252`, `charset-unknown`, `long-fields`, `truncated`, `empty`, `unmapped`,
`day-10000` (10'000 Sendungen an einem Tag); feindlich, immer so gepackt, wie sie sind: `xxe`
(`<!DOCTYPE>` mit Systemkennung, internen Entitäten und `&xxe;` auf `/status/500`), `huge-desc`
(`<desc>` von 2 GB als 2'048 gzip-Glieder, rund 2 MB), `gzip-bomb` (rund 1:1000, 200 MiB entpackt),
`zip-two-entries`, `zip-bzip2` (Methode 12), `double-packed` (gzip in gzip), `deep` (Tiefe 40),
`fts-operators` (Titel mit FTS5-Zeichen), `xz`. Die Basis ist heute 00:00 UTC, ausser ein Alias setzt
sie. bzip2 schreibt ein kleiner Kodierer im Paket (`xmltv_bzip2.go`, nur für die kleinen Programme).

## Steuerung über HTTP (`/_sim/`)

Jeder Befehl ist ein `POST` mit Abfrageparametern; ein Störungsbefehl ersetzt den ganzen
Störungszustand des Senders, ohne Parameter heilt er ihn. Die Pfade unter `/_sim/` zählen nicht mit.

| Befehl | Wirkung |
|---|---|
| `POST /_sim/channel/<s>/fault?…` | Störung: `status=403` (401, 429, 5xx), `abort=1` (Abbruch vor dem ersten Byte), `timeout=1` (keine Antwort), `firstbyte=14s`, `html=1`, `contenttype=text/plain`, `stall=1` (keine Bytes, Verbindung bleibt), `freeze=1` (Füllpakete: Bytes laufen, Uhr steht), `rate=0.5` (gedrosselt), `noaudio=1` (Ton-PIDs fehlen, PMT nennt sie), `loss=50` (jedes 50. Paket fehlt), `corrupt=100` (Sync-Byte zerstört), `cut=5s` (Abbruch nach 5 s), `freezeplaylist=1` (HLS-Liste rückt nicht vor); für die Überwachung der Stufe 3 (nur HTTP-TS und UDP): `novideo=1` (Bild-PID ohne Daten, die PCR bleibt als reines Anpassungsfeld, die Uhr läuft weiter), `videoshare=0.05` (nur dieser Anteil der Folgepakete jedes Bildes, Zähler lückenlos: Bitrate bricht ein, unter 5 % wie ein stehendes Bild), `stripaudio=1` (Tonspuren verschwinden aus der PMT, neue Fassung, keine Tonpakete mehr) |
| `POST /_sim/channel/<s>/burst?on=1` | Schub ab Keyframe beim Verbinden an (`on=0` aus) |
| `POST /_sim/channel/<s>/drop` | alle offenen Verbindungen des Senders kappen |
| `POST /_sim/channel/<s>/switch?to=<anderer>` | Parameterwechsel mitten im Strom (Schleife des anderen Senders, Zeit läuft weiter; HLS mit `EXT-X-DISCONTINUITY`), z. B. `q-l-720` → `q-l-1080` |
| `POST /_sim/channel/<s>/jump?by=1h` | Zeitsprung der Quelle mit Diskontinuitäts-Kennzeichen |
| `POST /_sim/channel/<s>/access?group=<g>` | Sender in einen Zugang legen (leer: heraus) |
| `POST /_sim/access/<g>?mode=reject\|drop\|none&max=1&code=403&release=3s&foreign=1&maxconns=1` | Zugang: Muster A (`reject`, `code=-1` schliesst vor dem ersten Byte), Muster B (`drop`: die ältere Verbindung bricht ab), verzögerte Freigabe, Fremdnutzung; nur HTTP-TS belegt einen Platz |
| `POST /_sim/xtream?access=<g>&stringnumbers=1&authzero=1&wrongpass=401&html=1&foreign=1` | Xtream-Varianten |
| `POST /_sim/list/<alias>?corpus=<korpus>` | `/m3u/<alias>.m3u` liefert diesen Korpus |
| `POST /_sim/epg/<alias>?guide=<programm>&base=2026-12-01T00:00:00Z&pack=gzip&cut=4000&status=503&channels=50&days=1` | `/epg/<alias>.<endung>` liefert dieses Programm als neue Fassung (neues `Last-Modified`, also «Schrumpfen auf Befehl» mit `guide=shrunk`); `cut` bricht nach so vielen Bytes ab, `status` antwortet stattdessen damit; Alias `xtream` gilt für `xmltv.php` |
| `GET /_sim/guides` | Namen der XMLTV-Programme |
| `GET /_sim/stats` | Zähler je Pfad, je Sender, je Zugang, TCP |
| `GET /_sim/requests?path=<pfad>` | letzte 200 Anfragen des Pfads mit Kopfzeilen |
| `GET /_sim/channels` | Sender mit Adressen, Schleifenlänge, Spuren, Störung |
| `POST /_sim/reset` | Zähler und Anfragen löschen |

## In Go-Tests

```go
//go:build livetest

s, _ := livetest.Start(livetest.Options{Speed: 10, TLSAddr: "127.0.0.1:0"})
defer s.Close()
loop, _ := livetest.ParseLoop("a", livetest.Synthetic(livetest.SynthOptions{GOP: 2 * time.Second}))
_ = s.AddChannel(livetest.Channel{Name: "a", Loop: loop, Access: "acc"})
s.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext})
_ = s.SetFault("a", livetest.Fault{Stall: true})
st := s.Stats("/ts/a")           // Requests, Open, MaxOpen, Closed, Rejected, Evicted, Bytes
sensor := livetest.NewSensor(nil) // Ziel-Sensor: Control für net.Dialer, zählt verbotene Ziele
```

`Sensor.Control(next)` sitzt in `net.Dialer.Control` des Test-Builds: Er sieht die aufgelöste
Adresse jeder Verbindung, bevor sie aufgebaut wird, hält jedes verbotene Ziel an (Standard: alles,
was `netguard.Local` ablehnt, ausser Loopback) und zählt es, ohne zu verbinden. `StartDNS` beantwortet
einen Namen abwechselnd mit den gegebenen Adressen (TTL 0, DNS-Rebinding).

## UDP, RTP und Multicast (Stufe H)

`Sim.StartUDP(UDPOptions{Channel, To, From, Interface, RTP})` spielt die Live-Zeitachse eines Senders
als Datagramme zu je sieben TS-Paketen (1316 Byte), auf Wunsch in RTP (Version 2, Nutzlasttyp 33,
fortlaufende Folgenummer). `To` ist der Empfänger (Unicast) oder Gruppe mit Port. Eine Gruppe sendet
der Simulator mit **TTL 0** und eingeschaltetem Loopback über `Interface` (Standard `lo`): Kein
Datagramm verlässt den Rechner. Linux tritt einer Gruppe auf `lo` bei und stellt sie zu, obwohl `lo`
ohne Merkmal MULTICAST läuft, sobald die Schnittstelle ausdrücklich genannt ist (`IP_MULTICAST_IF`
beim Sender, Beitritt mit Schnittstellennummer beim Empfänger). Darum laufen die Tests im CI auf `lo`;
`TestMulticastOnInterface` in `internal/live/ingest` prüft zusätzlich eine echte Schnittstelle mit
MULTICAST und IPv4-Adresse und **schlägt fehl**, wenn der Rechner keine hat (kein Überspringen).

| Befehl | Wirkung |
|---|---|
| `SetLoss(n)` | jedes n-te TS-Paket fehlt (UDP), bei RTP jedes n-te Datagramm (seine Folgenummer ist verbraucht); 0 heilt |
| `SetSpoof(adresse, n)` | nach jedem n-ten Datagramm eines mit Füllpaketen von `adresse` (auf Loopback steht jede Adresse aus `127.0.0.0/8` für einen gefälschten Absender; echtes Fälschen bräuchte einen rohen Socket) |
| `Flood(n)` | n Datagramme mit Füllpaketen sofort, vom eigenen Absender: über der Flutgrenze des Empfängers |
| `Stats()` | `Datagrams`, `Bytes`, `Packets`, `LostPackets`, `LostJumps` (Sprünge des Continuity Counters auf den Spuren: so viele Fehler zählt der Empfänger; PAT und PMT schreibt er für sein Programm neu), `LostDatagrams`, `Spoofed`, `Flooded`, **`Back`** |

`Back` zählt, was an den Sockets des Senders ankommt, bei einer Gruppe auch jedes Datagramm an die
Gruppe von einer fremden Adresse (der Sender tritt der Gruppe selbst bei): «gesendet vom Empfänger».
Der Empfänger schreibt nie auf seinen Socket, `Back` bleibt also 0 (`AK-L-043`, `AK-L-239`).
Steuerbefehle über `/_sim/` gibt es für die UDP-Sender nicht; `livesim` nimmt die Flags oben.

Selbsttests: `task server:test:livetest` (mit `-race`); `task server:check:fast` prüft das Paket,
wenn sich eine seiner Dateien geändert hat.

In Go-Tests: `s.SetGuide("mine", livetest.GuideConfig{Guide: livetest.GuideSmall, Base: …})`,
`livetest.WriteGuide(w, g, livetest.GuideOptions{…})`, `livetest.Pack(w, livetest.PackBzip2, raw)`.
Der Parser `internal/live/epg/xmltv` prüft sich mit Tag `livetest` gegen diese Programme
(`sim_livetest_test.go`).

Nicht gebaut (spätere Stufen, Regel 11): RTSP und RTMP (Stufe L), DASH, HLS mit fMP4 und AES-128
(Stufe W).
