# ADR 0051: Quellen im Heimnetz mit festen Zielen, Netzmodus «host»

- Status: **angenommen (29. November 2026, Stufe H)**, auf Grund der Baufreigabe der Stufe H vor 1b
  (vierter Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`). Der Zuschnitt folgt
  `docs/planning/28-live-tv/18-umsetzungsplan.md` (Stufe H, Zeile «Doku»): ADR 0048 hat den Teil
  «öffentlich» von T-5 entschieden, dieses ADR entscheidet den Teil «Heimnetz» und den Betrieb dazu.
- Quelle: Konzept `docs/planning/28-live-tv/` (`02-grundsatzentscheide.md` A-3, A-9; `04-architektur.md` T-3,
  T-5, Abschnitte 10.6 und 10.9; `07-datenmodell.md` 3.2; `12-sicherheit.md` 4.5, 4.10, SM-10, SM-11, SM-41,
  R-2, R-5; `17-test-und-abnahme.md` AK-L-043, AK-L-045, AK-L-230, AK-L-235, AK-L-239, AK-L-281,
  AK-L-352); Marcos Antworten vom 28. November 2026 in `20-offene-entscheidungen.md`, vor allem E-28-25 (a)
  und E-28-34 (b), sonst (a)
- Grundlage: ADR 0046 (Live-TV als eigener Bereich, Ausnahmen A-3, A-9, A-10), ADR 0048 (Netzschutz nur
  öffentlich), ADR 0024 (Updater-Begleiter), ADR 0056 (drei Umgebungen), ADR 0057 (Testbetrieb)
- Harte Regeln: 2 (`live` liest nur `liveq`), 10 (keine Geheimnisse in Logs), 11 (nichts vorziehen),
  12 (Entscheid im Server), 13 (Wirkung nach aussen nur mit Riegel)

## Kontext

Bis Stufe 1a ruft der Server für Live-TV nur öffentliche Adressen auf (ADR 0048). Heimnetz, Loopback,
Link-Local, Multicast und die eigenen Adressen sind gesperrt, auch nach einer Weiterleitung; eine solche Quelle
zeigt «Ziel im Heimnetz nicht freigegeben». Manche Haushalte haben ihr Fernsehen aber gerade dort: ein
IPTV-Gateway oder einen Encoder im Heimnetz, eine Kamera, oder der Anbieter schickt die Sender als Multicast über
den Anschluss. Dafür braucht es zwei Dinge, die der Bestand bewusst nicht hat:

1. **Eine Freigabe im Netzschutz.** Eine pauschale Öffnung des Heimnetzes machte jede Quelle aus dem Internet
   (und jede Weiterleitung, Unterliste oder Schlüsseladresse darin) zu einem Werkzeug gegen Router, NAS und
   Docker-Host (`12` BD-02, RP-11).
2. **Ein anderes Netz des Containers.** Die Standard-Compose-Datei hält den Server im Bridge-Netz von Docker mit
   nur Port 8096. Ein Beitritt zu einer Multicast-Gruppe kommt von dort nicht im Heimnetz an (`04` 10.6,
   Annahme aus R3; die Dokumentation von Docker sagt dazu nichts), und für UDP an den Server braucht es
   veröffentlichte UDP-Ports.

## Entscheid

### 1. Feste Ziele je Quelle, nur vom Administrator (A-3)

1. **Ein Ziel ist eine Adresse mit einem Port und einem Protokoll**, bestätigt von einem Administrator für genau
   eine Quelle (`live_net_targets`, `source_id NOT NULL`, mit der Quelle gelöscht). Das Protokoll (`proto`,
   Vertrag `protocol`) ist `tcp` (Verbindungen über HTTP und HTTPS: Liste, Sender, Weiterleitungen, HLS) oder `udp`
   (Empfang über UDP und RTP); ein Ziel erlaubt nur sein Protokoll, nie das andere (Sicherheits-Review der Stufe H,
   S4). Ein `udp`-Ziel lauscht auf einem Port ab 1024 (`privileged_port`), eine Multicast-Gruppe ist immer ein
   `udp`-Ziel (über `tcp` `multicast`). Soll ein Gerät beides, sind es zwei Ziele. Ein kleines Netz (bis /28 bzw. /124) oder
   bis zu 16 Ports gibt es nur mit einer zweiten Bestätigung, höchstens 16 Ziele je Quelle.
2. **Nie freigebbar:** Loopback, `0.0.0.0/8`, unspezifizierte Adressen, Link-Local, die eigenen Adressen des
   Servers, die Netze der eigenen Schnittstellen als Ganzes und jedes Netz mit einem Gateway der
   Routing-Tabellen (IPv4 und IPv6). Im Bridge-Netz ist das Heim-Gateway unsichtbar; darum gilt dort zusätzlich
   jedes Netz mit `x.x.x.1` oder `x.x.x.254` als Netz mit Gateway (Auslegung der Bau-Session). Im Bridge-Netz
   sind die Netze der Schnittstellen des Containers Netze von Docker (andere Container, der Docker-Host als
   ihr Gateway): Kein Ziel darf eines davon berühren, auch das Gateway nicht als einzelne Adresse
   (`own_network`; Review der Stufe H, S5). Geprüft wird jede Adresse eines Netzes, nicht nur die erste und die
   letzte.
3. **Geprüft wird jede Verbindung**, nicht nur das Eintragen: Der Netzschutz bekommt die Ziele der Quelle und den
   Regelstand; jede Quelle hat ihren eigenen Transport je Regelstand, nichts wird über Quellen hinweg
   wiederverwendet. Ein Entzug erhöht den Regelstand und beendet laufende Verbindungen über den bestehenden Weg
   von T-29.
4. **Protokoll:** Bestätigung und Entzug stehen als Warnzeile im Log und als Ereignis in `live_stream_events`
   (Administrator, Zeit, Protokoll, Netz und Port; nie ein Passwort, nie eine volle Adresse einer Quelle).
   Das Token von `resolveLiveNetTarget` bindet Adressen, Ports und Protokoll an den Administrator und an die Quelle
   (`sourceId`, ohne Angabe eine neue Quelle) und gilt je Ziel einmal; das Token einer anderen Quelle ist
   `confirmToken: invalid` (S6).
5. **EPG-Quellen im Heimnetz** (E-28-25 (a)) kommen mit Stufe 2, weil es die EPG-Quellen vorher nicht gibt
   (Regel 11). Bis dahin lehnt der Dialer Heimnetz und Loopback für EPG ab (Auslegung der Bau-Session).

### 2. Form der UDP-Ziele

Eine Zeile mit dem Protokoll `udp` (Auslegung der Bau-Session, seit S4 mit der Spalte `proto`): Eine
**Multicast-Zeile** ist die Gruppe (/32 oder bis /28) mit dem
Port; die Gruppe muss in `224.0.0.0/4` ohne `224.0.0.0/24` bzw. in `ff00::/8` ohne `ff02::/16` liegen. Eine
**Unicast-Zeile** ist der erlaubte **Absender** mit dem Lauschport (ab 1024); die Lauschadresse kommt beim Binden
aus der gewählten Schnittstelle der Quelle (`live_sources.listen_interface`), nie `0.0.0.0` oder `::`. Den
Absender einer quellspezifischen Gruppe (SSM) nennt der Eintrag selbst (`udp://absender@gruppe:port`). Eine
Unicast-Zeile erlaubt **kein** HTTP an dieses Gerät und diesen Port; dafür braucht es ein eigenes `tcp`-Ziel (S4;
die erste Fassung dieses ADR erlaubte es, weil der Port dort für beide Wege stand, im UDP-Fall aber der Lauschport
ist). Ebenso öffnet ein `tcp`-Ziel keinen Empfang: Absenderprüfung und Gruppenbeitritt zählen nur `udp`-Ziele, die
Verbindungen der Quelle nur `tcp`-Ziele; der Import und die Sammelzeilen ordnen `udp://` und `rtp://` den
`udp`-Zielen zu, `http://` und `https://` den `tcp`-Zielen. Der Empfänger schreibt nie auf
den Socket. Seit dem Review der Stufe H (C1, C11, S3, Auslegung der Bau-Session): Katalog und Empfänger lesen
die Einträge mit einem Parser (`ingest.ParseUDPURL`) in den Formen von VLC und FFmpeg; eine Abfrage wie
`?pkt_size=1316` wird übergangen, eine Bind-Adresse in `udp://absender@adresse:port` auch. Unicast ohne Absender
(`udp://@:port`) ist ein fehlerhafter Eintrag, weil kein Ziel ihn erlauben kann. Ein Unicast-Absender muss im
Heimnetz liegen und darf weder ein Gateway noch eine Adresse in einem Netz von Docker sein (im Bridge-Netz jedes
Netz der Schnittstellen, sonst jedes Netz einer anderen Schnittstelle als der gewählten); der Empfänger prüft das
vor dem Öffnen des Sockets und jede Sekunde. Empfänger derselben Lauschadresse und desselben Ports teilen einen
Socket, jeder bekommt die Pakete seines Absenders (zwei Sender auf einem Port, ein Test neben dem laufenden
Sender); ein anderes Programm auf dem Port ist `port_in_use`. Eine Gruppe mit dem Gültigkeitsbereich 0, 1
oder 2 (auch `ff12::/16`) ist keine Gruppe einer Quelle.

### 3. Netzmodus «host» und veröffentlichte UDP-Ports (A-9)

Drei freiwillige Zusatzdateien, **nie** in `deploy/compose.yaml`:

| Datei | Inhalt | Wofür |
|---|---|---|
| `deploy/compose.live-udp.yaml` | veröffentlichte UDP-Ports aus `SLOUCHCAT_LIVE_UDP_PORTS` (Vorgabe `5000-5015`), nur an der Adresse des Hosts im Heimnetz aus `SLOUCHCAT_LIVE_UDP_BIND` (Pflicht, ohne sie startet Compose nicht) | UDP oder RTP an eine feste Adresse des Servers |
| `deploy/compose.live-hostnet.yaml` | `network_mode: host`, `ports: !reset []`, `SLOUCHCAT_LIVE_NETWORK: host` | Multicast |
| `deploy/compose.live-macvlan.yaml` | zweites Netz `live` mit `macvlan` oder `ipvlan` aus `.env`, Elternschnittstelle, feste Adresse (`ip_range` /32), Standardnetz für 8096 bleibt; `SLOUCHCAT_LIVE_NETWORK: own` | Multicast über ein eigenes Netz |

Der Netzmodus kommt aus `SLOUCHCAT_LIVE_NETWORK`, den die Zusatzdatei setzt (`host`, `own`, leer = Bridge); der
Server rät ihn nicht aus seinen Schnittstellen (Auslegung der Bau-Session). In den Modi «host» und «own» (beide
mit einer Schnittstelle im Heimnetz; Review der Stufe H, S2) sperrt der Netzschutz zusätzlich die Adressen **und
IPv6-Präfixe** des Heimnetzes: die Präfixe der Schnittstellen (eine /128 als ihr /64) und die Routen ohne Gateway
aus `/proc/net/ipv6_route`. Jeder Netzschutz liest Schnittstellen, Präfixe und Gateways bei seinem Regelstand und
danach alle 30 Sekunden neu (Auslegung der Bau-Session: regelmässig lesen statt Netlink-Meldungen beobachten).
**Lücke:** Ein Netz des Haushalts hinter einem eigenen Router (ein anderes VLAN) ist keine Route ohne Gateway;
seine weltweiten IPv6-Adressen sehen für den Server öffentlich aus und bleiben erreichbar wie eine Adresse im
Internet (Folge 2).

**Die vier Folgen, im Wortlaut von `04` 10.6** (die Installationsanleitung nennt sie ebenso):

1. `127.0.0.1` ist dann das Loopback des Docker-Hosts. Alles, was dort lauscht, liegt hinter jeder Lücke der
   Abwehr.
2. Der Server bekommt die IPv6-Adressen des Hosts; die bekannte Lücke «weltweite IPv6-Adresse im Heimnetz ist
   nicht erkennbar» (`netguard.go:44-47`) wird wirksam.
3. Die Annahmen über vertrauenswürdige Proxys und die HTTPS-Variante ändern sich (`compose.yaml:3-7`, O-10).
4. Ein lauschender UDP-Socket ist für jedes Gerät im Netz erreichbar.

Die Folgen 1 bis 3 gelten im Netzmodus «host», die Folge 4 für alle drei Dateien. Im Netzmodus «host» gilt
zusätzlich: Weg W ist gesperrt (A-10; Weg W hat ohnehin keine Baufreigabe); die Zeile `ports:` ist dort
wirkungslos, darum setzt die Datei sie zurück; der Server belegt Port 8096 des Hosts selbst.

**«host» oder eigenes Netz (E-28-34).** Marco hat (b) gewählt: ein eigenes Netz, wenn die Messung V-6 es
bestätigt, sonst (a) «host». Die Messungen sind gestrichen (dritter Nachtrag zu Frage 37); eine Bestätigung von
(b) gibt es darum nicht. Beide Dateien sind gebaut. Belegt ist nur «host»: Auf dev (CT 192, LXC auf pve2,
`eth0` im Heimnetz) empfängt ein Container mit `--network host` Multicast aus dem Heimnetz (geprüft mit
`ffprobe`). `macvlan`/`ipvlan` ist mit `task deploy:validate` geprüft, an einem echten Heimnetz des Projekts aber
**nicht belegt**; es bräuchte eine feste Adresse von Marco. Die Installationsanleitung führt darum «host» als
ersten Weg und das eigene Netz als ungeprüfte Möglichkeit (Auslegung der Bau-Session).

### 4. dev im Netzmodus «host»

`scripts/env/dev-deploy.sh --live-network host|bridge` (ohne Angabe `host`, wenn der Commit
`deploy/compose.live-hostnet.yaml` enthält) kopiert die Datei aus dem eingespielten Commit nach
`/opt/slouchcat/deploy/` und setzt sie in `COMPOSE_FILE` vor `compose.env.yaml`, das letzte bleibt. Riegel (c)
prüft zusätzlich den gewählten Netzmodus, keine veröffentlichten Ports und keinen Dienst neben `slouchcat`.
`refresh.sh` bleibt unverändert; es schreibt `COMPOSE_FILE` aus produktiv neu, und `dev-deploy.sh` setzt die
Datei danach wieder ein (`docs/dev/UMGEBUNGEN.md`). Produktiv und test bleiben ohne Zusatzdatei.

### 5. Testbetrieb (Regel 13)

| Stelle | Einstufung |
|---|---|
| UDP-, RTP-, Multicast-Empfang; Beitritt zur Gruppe (das Mitgliedschaftspaket schickt der Kern) | liest nur; der Empfänger schreibt nie auf den Socket |
| Auflösen eines Ziels (`resolveLiveNetTarget`) | DNS-Abfrage, liest nur |
| Ziel bestätigen oder entziehen | schreibt nur die Datenbank, bleibt in der Installation |
| HTTP an ein bestätigtes Gerät | nur GET, wie in 1a |

`server/internal/sandboxguard/sites.txt` bekommt **keine** Zeile; `TestSandboxCoversEveryOutwardSite` bleibt
grün. Legt ein späterer Schritt doch eine Stelle an, die nach Regel 13 nach aussen wirkt, braucht sie ihre
eigene Zeile.

## Folgen

- Eine Quelle im Heimnetz funktioniert nur mit bestätigten Zielen; ohne Bestätigung bleibt sie «Ziel im Heimnetz
  nicht freigegeben», und der Server versucht keine Verbindung (AK-L-045, AK-L-235).
- Wer Multicast will, nimmt eine Lockerung bewusst in Kauf: Die Verwaltung zeigt den Netzmodus dauerhaft, die
  Installationsanleitung nennt die vier Folgen (R-5, SM-11).
- **Updater-Begleiter und Caddy im Modus «host» gehen nicht** (Risiko R-H4 des Arbeitsplans): Beide erreichen den
  Server über den Dienstnamen im Docker-Netz (`SLOUCHCAT_UPDATER_URL: http://slouchcat-updater:8099`,
  `reverse_proxy slouchcat:8096`), den es für einen Container im Netz des Hosts nicht gibt. Die Anleitung sagt
  es; Updates dann von Hand. Eine Lösung (etwa der Begleiter über `127.0.0.1:8099`) ist eine **offene Frage an
  Marco** und nicht Teil von Stufe H. Mit dem eigenen Netz bleiben beide unverändert.
- Die drei Dateien reisen wie alle `deploy/compose*.yaml` mit jedem Release (`.github/workflows/release.yml`
  hängt `deploy/compose*.yaml` an und nennt sie im Manifest); der Release-Lauf brauchte dafür keine Änderung.
- `task deploy:validate` (gleich `deploy:config`) prüft die drei Dateien mit Dokumentationsbereichen
  (`192.0.2.0/24`) und dass `compose.yaml` im Bridge-Netz mit nur `8096/tcp` bleibt (CI-Teil von AK-L-281).
- Der gefälschte UDP-Absender bleibt eine Grenze (R-2): Der Absenderfilter hält nur Irrläufer ab; ein eigenes Netz
  (VLAN) für die IPTV-Geräte wird empfohlen.
- Der Empfangspuffer ist ohne `CAP_NET_ADMIN` durch `net.core.rmem_max` des Hosts begrenzt; die Diagnose zeigt den
  erreichten Wert, der Server greift nicht in den Host ein.

## Verworfen

- **Heimnetz pauschal öffnen** oder eine Liste privater Netze je Installation: öffnet Router, NAS und Docker-Host
  für jede Quelle aus dem Internet (BD-02).
- **Netzmodus «host» in der Standard-Compose-Datei:** träfe jede Installation, auch ohne Live-TV (A-9).
- **Netzmodus aus den Schnittstellen erraten:** unzuverlässig (im Netz des Hosts und im eigenen Netz sehen die
  Schnittstellen ähnlich aus); die Zusatzdatei setzt den Wert.
- **`refresh.sh` um das Netz von dev erweitern:** Das Auffrischen ist Infrastruktur und schreibt `COMPOSE_FILE`
  bewusst aus produktiv; die Wahl gehört zum Einspielen eines Zweigs.
- **DASH-Hinweis «im Netzmodus host nicht verfügbar»** (AK-L-240, SM-11): DASH ist Stufe W ohne Baufreigabe.

## Nachtrag: feste Ziele der EPG-Quellen, gebaut in Stufe 2 (30. November 2026)

Weil Stufe H vor Stufe 2 kam, gab es `live_epg_sources` in H noch nicht; die EPG-Teile wanderten nach Stufe 2
(Auslegung der Bau-Session A-1, A-2, `18` 4.6 Nachtrag). So gebaut:

- **Schema (Migration 00094):** `live_net_targets` neu gebaut mit `source_id` nullbar und `epg_source_id`
  (`REFERENCES live_epg_sources ON DELETE CASCADE`), CHECK «genau ein Besitzer»; ein Ziel einer EPG-Quelle ist nur
  `tcp` (Stufe-2-Auslegung Z-5: XMLTV kommt über HTTP). Alle Zeilen der Stufe H sind mit ihrer Senderquelle
  kopiert.
- **Regeln wie bei Senderquellen:** Einzeladresse mit Port, ein Netz bis /28 und ein Portbereich bis 16 nur mit
  zweiter Bestätigung, nie Gateway, Loopback oder der Server selbst; höchstens 16 Ziele je Quelle; das Bestätigungs-
  zeichen ist an die EPG-Quelle gebunden, das Protokoll der Verwaltung nennt `epg_source_id`. Das Bestätigen erhöht
  keinen `rules_rev` einer Senderquelle, beendet aber einen laufenden Import der EPG-Quelle (`interrupted`).
- **Wer welche Ziele nutzt:** Eine EPG-Quelle der Art `url` ruft nur über ihre eigenen Ziele auf (eigener Transport
  je Quelle und Regelstand); die Ziele einer Senderquelle gelten für sie nie. Eine Quelle der Art `xtream` holt
  `xmltv.php` über den Transport und die Ziele ihrer Eingangsquelle. `url-tvg` aus einer Liste wird nur angeboten,
  nie still abgerufen (Z-6), und Sendungsbilder kommen nur von öffentlichen Adressen (SM-13).
- **API:** `localTargets` an den Operationen der EPG-Quellen, der Besitzer `epg_source` in `resolveLiveNetTarget`;
  die Übersicht LA-01 zählt die Ziele der EPG-Quellen in «Ziele im Heimnetz» mit.
- **Abnahme:** `AK-L-367` gegen den Simulator mit dem Ziel-Sensor (`TestEPGSourceInHomeNetwork`, `TestEPGTargets`);
  Punkt (4) der Prüfliste der Stufe H prüft Marco auf dev.
