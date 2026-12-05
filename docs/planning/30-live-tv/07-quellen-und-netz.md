# 07 Quellen und Netz

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: LTV-003, LTV-008, LTV-010, LTV-011, LTV-012, LTV-018,
F-7, F-11, F-12, V-16; `04-architektur.md`. «Nicht belegt» heisst: Fachwissen aus der Recherche ohne
Nachprüfung an einer Quelle; Stufe 0 oder der Bau prüft es. «Festlegung des Koordinators» heisst: nicht von
Marco entschieden, steht zur Bestätigung an.

## 1. Quellenarten

Eine Quelle ist ein Eintrag der Verwaltung, aus dem Sender entstehen. Der Assistent erkennt die Art selbst
(LTV-016).

| Art | Eingabe | Was der Server liest |
|---|---|---|
| M3U-Datei | Datei ablegen | Einträge, Gruppen, Logos, Verweise auf Programmdaten. Keine Aktualisierung von selbst; neu ablegen ersetzt den Stand. |
| M3U- oder M3U8-Adresse | Adresse | Wie Datei. Aktualisierung täglich und von Hand (F-11). |
| Xtream | Adresse mit Benutzer und Passwort, oder die drei Angaben einzeln | Zugang (`user_info`), Kategorien, Sender, Programm. |
| Einzelne Adresse | `http://`, `https://`, `udp://`, `rtp://` | Ein Sender mit einer Quelle. Name und Gruppe gibt die Verwaltung. |

Eine M3U8-Adresse kann eine Senderliste oder ein einzelner HLS-Strom sein. Der Server unterscheidet am
Inhalt: Zeilen `#EXTINF` mit Adressen fremder Ströme sind eine Liste; `#EXT-X-TARGETDURATION` oder
`#EXT-X-STREAM-INF` sind ein Strom.

Zugangsdaten und Adressen mit Zugangsdaten liegen verschlüsselt (`secrets`) und erscheinen in keiner Antwort
an ein Gerät und in keinem Log (F-7, Regel 10).

## 2. M3U lesen

Der Leser ist nachsichtig: Er überspringt, was er nicht versteht, und zählt es für den Bericht des Assistenten.

| Feld | Verwendung |
|---|---|
| `#EXTM3U url-tvg`, `x-tvg-url`, `tvg-url` | Adressen von Programmdaten, auch mehrere mit Komma (`08-programm.md`) |
| `tvg-id` | Kennung für Programmdaten und für das Zusammenlegen (LTV-012) |
| `tvg-name` | Name für die Zuordnung, falls der Anzeigename abweicht |
| Text nach dem letzten Komma ausserhalb der Anführungszeichen | Anzeigename |
| `tvg-logo` | Logo; der Server holt es selbst (`08` Abschnitt 6) |
| `tvg-chno` | Vorschlag für die Sendernummer |
| `group-title`, sonst `#EXTGRP` | Gruppe |
| `tvg-shift` | Verschiebung der Programmzeiten in Stunden für diesen Eintrag |
| `#EXTVLCOPT:http-user-agent`, `http-referrer` | Kopfzeilen für den Abruf dieses Eintrags |
| `Adresse\|User-Agent=X&Referer=Y` | Dasselbe in der Schreibweise hinter dem senkrechten Strich |
| `udp://@gruppe:port` | Multicast, UDP |
| `rtp://@gruppe:port` | Multicast, RTP |
| `rtp://quelle@gruppe:port` | Multicast mit fester Absenderadresse (braucht IGMPv3) |
| `catchup*`, `#KODIPROP` | Gelesen und verworfen. Catch-up und DRM gehören nicht zum Konzept. |

**Zeichensatz:** UTF-8. Ein BOM am Anfang wird entfernt. Ist die Datei kein gültiges UTF-8, liest der Server
sie als Windows-1252. Zeilenenden `\n` und `\r\n`. Die Zeile `#EXTM3U` darf fehlen.

**Schranken** (`11` S-40): Datei höchstens 50 MB, höchstens 200 000 Einträge, Zeile höchstens 16 KiB.
Gelesen wird als Strom. Darüber bricht der Import mit einer klaren Meldung ab.

**Adressen:** nur die Schemata aus F-12. `udp://` ohne `@` und ohne Multicast-Adresse (Empfang an einem
Port des Servers) wird in der ersten Fassung nicht unterstützt (Festlegung des Koordinators). Alles andere
(`rtsp://`, `rtmp://`, `srt://`, Dateipfade) meldet der Assistent als «nicht unterstützt».

## 3. Stabile Kennung eines Eintrags

Zuordnungen von Hand müssen eine Aktualisierung überleben (V-16). Sender, Favoriten, Programm und Rechte
hängen deshalb am **Sender**; der Sender zeigt auf **Einträge** einer Quelle (LTV-012). Jeder Eintrag trägt
eine stabile Kennung (`10` Abschnitt 2). Beim Aktualisieren gleicht der Server über sie ab.

| Eintrag | Kennung |
|---|---|
| Xtream | `stream_id` |
| M3U, `tvg-id` kommt in der Liste nur einmal vor | `tvg-id` |
| M3U sonst | Hash aus bereinigtem Namen und Gruppe |
| einzelne Adresse | fest; die Quelle hat nur diesen Eintrag |

Die Adresse gehört nicht zur Kennung: Anbieter ändern Adressen und Tokens, der Sender bleibt.

**Zusatz für umbenannte Einträge** (Festlegung des Koordinators): Findet ein neuer Eintrag keine Kennung,
hat aber dasselbe Ziel wie genau ein verschwundener Eintrag (Gruppe und Port bei Multicast; bei HTTP Host
und Pfad ohne Abfrageteil), gilt er als umbenannt. Er übernimmt Sender und Zuordnungen und bekommt die neue
Kennung. Ist es nicht eindeutig, entsteht ein neuer Eintrag.

Ein gefundener Eintrag behält seine Kennung und bekommt die neuen Werte (Adresse, Logo, Name der Quelle).
Was die Verwaltung am Sender geändert hat (Name, Nummer, Gruppe, Logo, Programm), bleibt.

| Fall bei der Aktualisierung | Verhalten (F-11) |
|---|---|
| Neuer Eintrag in einer gewählten Gruppe | Wird ein Sender, oder ein Vorschlag zum Zusammenlegen bei gleicher `tvg-id` |
| Neuer Eintrag in einer nicht gewählten Gruppe | Bleibt ohne Sender; in der Verwaltung sichtbar |
| Eintrag fehlt | Marke «fehlt in der Liste». Fehlt er dreimal in Folge, wird er ausgeblendet, nie gelöscht. Hat ein Sender nur ausgeblendete Einträge, ist er ausgeblendet. (`10` Abschnitt 2.) |
| Eintrag kommt wieder | Wird wieder eingeblendet, mit allen Zuordnungen |
| Liste leer, nicht lesbar oder unter der Hälfte der bisherigen Einträge | Die Aktualisierung gilt als fehlgeschlagen. Nichts ändert sich. Meldung in Quelle und Diagnose. (Festlegung des Koordinators.) |
| Neues Ziel im Heimnetz ausserhalb der Freigabe | Der Eintrag ruht, bis die Verwaltung das Ziel bestätigt (Abschnitt 6.3) |

## 4. Xtream

Es gibt keine amtliche Beschreibung der Schnittstelle. Alles in diesem Abschnitt ist **nicht belegt** und wird
in Stufe 0 an echten Zugängen geprüft.

| Aufruf | Zweck |
|---|---|
| `player_api.php?username=&password=` | `user_info`: Zustand, Ablauf, `max_connections`, `active_cons`. Werte kommen oft als Text; der Leser nimmt Text und Zahl. |
| `…&action=get_live_categories` | Gruppen |
| `…&action=get_live_streams` | Sender: `stream_id`, `name`, `stream_icon`, `epg_channel_id`, `category_id`, `num` |
| `xmltv.php?username=&password=` | Programmdaten als XMLTV (`08`) |
| `/live/benutzer/passwort/<id>.ts` | Der Strom. Der Server nimmt immer `.ts`, nie `.m3u8` (LTV-018). |

- Filme und Serien des Anbieters liest der Server nicht.
- Alle Aufrufe sind `GET`. Im Testbetrieb (Regel 13) gelten sie als «liest nur».
- **User-Agent:** je Quelle unter «Erweitert» einstellbar. Vorgabe ist ein neutraler Spieler-Name; manche
  Anbieter weisen unbekannte Namen ab.
- **Weiterleitung:** Der Strom kann auf einen anderen Host mit Token weiterleiten. Der Empfänger folgt
  höchstens fünf Sprüngen; der Netzschutz prüft jede Adresse.
- **Limit:** `max_connections` füllt das Limit der Quelle vor; die Verwaltung kann es übersteuern (LTV-008).
  Der Server liest `user_info` beim Import, bei jeder Aktualisierung und nachdem der Anbieter eine Verbindung
  abgewiesen hat. Nie vor einem Senderwechsel: Der Platzzähler im Server entscheidet (`04` Abschnitt 3.5).
- **Zählweise der Anbieter:** nicht belegt. Offen sind die Zeit, bis ein geschlossener Strom nicht mehr
  zählt (Karenz, Vorgabe 2 s), und das Verhalten bei Überschreitung (Abweisung oder Trennen der ältesten
  Verbindung). Nutzt jemand denselben Zugang ausserhalb von Slouchcat, weiss der Platzzähler nichts davon;
  die Diagnose zeigt dann `active_cons` neben dem eigenen Zähler.

## 5. Art eines Stroms erkennen

Jeder Eintrag bekommt eine Art. Sie bestimmt den Empfänger (`04` Abschnitt 3.1).

| Merkmal | Art | Weg |
|---|---|---|
| `udp://`, Ziel ist eine Multicast-Adresse | Multicast UDP | Ring |
| `rtp://`, oder UDP mit RTP-Kopf (Versionsbits, Sync-Byte hinter dem Kopf) | Multicast RTP | Ring |
| Xtream-Eintrag | HTTP-TS | Ring |
| HTTP, Inhalt beginnt mit Sync-Byte `0x47` im Abstand 188 | HTTP-TS | Ring |
| HTTP, Inhalt beginnt mit `#EXTM3U` und ist ein Strom | HLS | siehe unten |
| sonst | nicht unterstützt | Meldung |

**HLS: ketten oder durchreichen (LTV-018).** Der Server liest die Liste und, bei mehreren Qualitäten, die
Liste der höchsten.

| Prüfung | Ergebnis |
|---|---|
| Segmente sind MPEG-TS (kein `#EXT-X-MAP`, erstes Segment beginnt mit `0x47`), der Ton liegt im selben Strom (keine Tonspur mit eigener Adresse), unverschlüsselt oder AES-128 | **Ketten:** HLS-Kette in den Ring |
| fMP4-Segmente, oder Tonspur mit eigener Adresse | **Durchreichen** (`04` Abschnitt 3.4) |
| `SAMPLE-AES` oder ein anderer Kopierschutz | nicht unterstützt |

- Erkannt wird in der Prüfung des Assistenten an einer Stichprobe und sonst beim ersten Empfang. Das
  Ergebnis steht am Eintrag. Scheitert der Empfang am Format, erkennt der Server neu.
- Jede Erkennung an einer Quelle mit Limit nimmt einen Platz (`04` Abschnitt 3.5).
- Dieselbe Prüfung liest die Formate von Bild und Ton (`live/probe`) für die Spielbarkeit je Gerät (LTV-017).

## 6. Multicast

### 6.1 Host-Netz

Im Standardnetz von Docker kommt kein Multicast aus dem Heimnetz an (nicht belegt an der Doku; im alten Bau
bestätigt). Der Container läuft deshalb im Host-Netz (LTV-010).

- **Zusatz:** eine Datei `deploy/compose.hostnet.yaml` mit `network_mode: host`. Man hängt sie in `.env` an
  `COMPOSE_FILE` an, wie die übrigen Zusätze. Der Updater ersetzt nur `compose.yaml`; der Zusatz bleibt.
- **Erkennen, dass er fehlt** (Festlegung des Koordinators): Der Zusatz setzt die Umgebungsvariable
  `SLOUCHCAT_HOST_NETWORK=on`. Fehlt sie und enthält eine Quelle Multicast-Einträge, zeigt der Assistent Rot
  mit dem einen Befehl und dem Neustart. Die Variable ist nur ein Hinweis; ob Daten ankommen, zeigt der Beitritt.
- Im Host-Netz entfällt die Portzuordnung; der Server hört direkt am Port des Hosts.
- **Vor dem Bau zu prüfen:** wie der Zusatz die Zeile `ports` der Grunddatei aufhebt (Compose-Fassung), und
  das Zusammenspiel mit `compose.https-only.yaml`.
- Slouchcat in einem LXC-Container auf Proxmox: Das «Host-Netz» ist das Netz des LXC-Containers.

### 6.2 Schnittstelle finden

Niemand wählt eine Netzwerkkarte, solange das Ergebnis eindeutig ist.

1. Der Server listet die Schnittstellen: aktiv, multicastfähig, mit IPv4-Adresse; ohne Loopback und ohne
   die Brücken und Paare von Docker. VLAN-Unterschnittstellen (`eth0.10`) sind gewöhnliche Schnittstellen.
2. Er tritt der ersten Gruppe der Liste auf **allen** Schnittstellen gleichzeitig bei, je mit eigenem Socket,
   und hört 3 Sekunden.
3. Kommen auf genau einer Schnittstelle TS-Pakete an, speichert er sie **an der Quelle**. Zwei Quellen
   können so verschiedene Karten haben (Heimnetz und IPTV-VLAN).
4. Kommt nirgends etwas an, wiederholt er mit der zweiten und dritten Gruppe; ein einzelner Sender kann
   abgeschaltet sein.
5. Kommt auf mehreren Schnittstellen etwas an, wählt die Verwaltung einmal. Kommt nirgends etwas an: Rot,
   mit den Ursachen aus Abschnitt 6.4.

Der Beitritt nennt immer die Schnittstelle (belegt: ohne Angabe wählt das System, das gilt als «nicht
empfohlen»). Verschwindet die gespeicherte Schnittstelle, sucht der Server einmal neu und meldet es.

### 6.3 Freigabe der Ziele und Netzschutz

Der Netzschutz `netguard` weist heute Multicast und private Adressen ab. Für Live-TV gilt (F-7, LTV-010):

- Der Import zeigt «N Multicast-Sender im Bereich X bis Y, Port Z». **Eine** Bestätigung gibt für diese
  Quelle das kleinste Netz und den Portbereich frei, die alle Einträge der Liste decken (`11` S-12). Mehr nicht.
- Vor jedem Beitritt prüft der Empfänger: Liegt das Ziel in der Freigabe dieser Quelle? Sonst kein Beitritt.
- Eine Aktualisierung kann die Freigabe nicht ausweiten. Neue Ziele ausserhalb ruhen, bis die Verwaltung sie
  bestätigt. Die Quelle zeigt «3 neue Ziele bestätigen».
- Dasselbe gilt für HTTP-Quellen im Heimnetz (etwa ein Empfänger im LAN): Der Assistent zeigt «Diese
  Quelle liegt im Heimnetz, Host H»; die Bestätigung gibt Host und Port frei. Eine Weiterleitung in einen
  privaten Bereich, der nicht freigegeben ist, wird abgewiesen.
- Öffentliche Adressen laufen ohne Freigabe durch den geschützten Wähler: Prüfung nach der Namensauflösung
  und bei jeder Weiterleitung.
- Geräte nennen nie eine Adresse. Ein Zuschauer kann den Server zu keinem Ziel schicken.

### 6.4 Was der Server am Host nur melden kann

Diese Einstellungen liegen am Host oder am Router. Der Server erkennt das Symptom und zeigt Ursache und
Lösung im Klartext. Die Ursachen sind **nicht belegt**; Stufe 0 prüft sie auf den eigenen Umgebungen.

| Symptom | Wahrscheinliche Ursache | Was der Server zeigt |
|---|---|---|
| Beitritt gelingt, 0 Bit/s auf allen Karten | kein IGMP-Proxy am Router, Firewall, falsches VLAN | Gruppe, Karten, Hinweis auf Router und VLAN |
| Beitritt gelingt, 0 Bit/s, Server hat mehrere Karten | `rp_filter` streng: Antworten von fremder Absenderadresse werden verworfen | `net.ipv4.conf.<karte>.rp_filter=2` am Host |
| Strom läuft und reisst nach 2 bis 5 Minuten ab | IGMP-Snooping der Bridge ohne Abfrager (Proxmox `vmbr`) | Abfrager auf der Bridge einschalten oder Snooping aus; Befehl für den Host |
| Paketfehler unter Last | Empfangspuffer zu klein: `net.core.rmem_max` begrenzt die verlangten 4 MiB | wirksame Grösse und der `sysctl`-Befehl für den Host |
| Beitritt mit fester Absenderadresse scheitert | Schnittstelle oder Router spricht nur IGMPv2 | Hinweis auf IGMPv3 |

**Prüfung über 5 Minuten (LTV-010):** Nach der Prüfung im Assistenten hält der Server eine Gruppe der Quelle
6 Minuten im Hintergrund. Reisst der Strom in dieser Zeit ab, meldet er es im Assistenten, falls er noch
offen ist, und sonst an der Quelle und in der Diagnose. Diese Prüfung blockiert das Speichern nicht.

### 6.5 Empfang, IGMP, Grenzen

- Ein Socket je Gruppe und Port, gebunden an Gruppe und Port, `IP_MULTICAST_ALL=0`; jeder Socket sieht nur
  seine Gruppe. Die Kerngrenze von 20 Gruppen je Socket (`igmp_max_memberships`, nicht belegt) greift so nicht.
- IGMPv2 genügt für `udp://@` und `rtp://@`. Die Fassung wählt der Kern; der Server erzwingt nichts.
- Der Kern hält den Beitritt. Kommt 2 Sekunden nichts, ist der Sender `gestört`; der Empfänger tritt aus und
  wieder bei (`04` Abschnitt 4).
- Paketverlust zählt der Server an den Zählern der TS-Pakete und, bei RTP, an der Folgenummer.
- **Kein FEC** (SMPTE 2022-1) in der ersten Fassung. Ströme mit RTP-Kopf werden angenommen, FEC-Ports nicht.
- **Kein IPv6-Multicast** in der ersten Fassung (Festlegung des Koordinators).
- **Über Netzsegmente:** Multicast überquert einen Router nur mit IGMP-Proxy oder PIM. Das richtet der
  Betreiber am Router ein. Slouchcat braucht nur eine Schnittstelle, an der die Gruppen ankommen: eine
  Karte im IPTV-VLAN oder das Heimnetz hinter einem IGMP-Proxy.
- **Geräte empfangen nie Multicast.** Jedes Gerät bekommt Unicast-HTTP vom Server (LTV-003).

## 7. Zugriff von ausserhalb des Heimnetzes

Für ein Gerät unterwegs ist Live-TV dieselbe HTTP-Antwort wie zuhause. Der Server braucht nichts Zusätzliches.

- **Upload:** Jeder Zuschauer unterwegs belegt die Bitrate des Senders im Upload zuhause, rund 8 bis
  15 Mbit/s bei HD. Die Bitrate passt sich nicht an (LTV-001): Auf einer schwachen Leitung stockt das Bild.
- **Gesperrte Sender:** Steht der Server im richtigen Land, sind dort gesperrte Sender über die
  Weiterleitung auch im Ausland sichtbar (LTV-011).
- **Vorgeschalteter Proxy:** Die Antwort ist endlos. Der Proxy darf nicht puffern (der Server sendet
  `X-Accel-Buffering: no`) und braucht eine Lesefrist, die eine lange Antwort zulässt. HTTP/2 zum Gerät
  spart die Verbindung beim Senderwechsel (`05` Abschnitt 3).
- **Dienste zur Inhaltsverteilung vor dem Server:** Zeitgrenzen und Bedingungen für lange Videoantworten
  sind je Dienst verschieden; nicht belegt. Stufe 0 misst den Weg über Marcos öffentliche Adresse.
- Die Ziele in Zahlen gelten im Heimnetz (LTV-019). Von unterwegs kommt die Laufzeit der Leitung dazu.

## 8. Kein VPN in Slouchcat

Slouchcat kennt keinen Netzpfad, kein VPN und keinen Proxy (LTV-011). Der Server holt jede Quelle über das
Netz, das er hat.

Wer ein VPN braucht, löst es ausserhalb:

| Weg | Hinweis |
|---|---|
| Am Router: Verkehr des Servers oder zu den Adressen des Anbieters durch das VPN leiten | Heimnetz und Multicast bleiben unberührt |
| Am Host: VPN-Schnittstelle und Regeln für die Zieladressen | verlangt Netzwissen |
| Der ganze Container hinter einem VPN-Container | schliesst das Host-Netz und damit Multicast aus |

Was Slouchcat dann **nicht** verhindert und nicht anzeigt:

- Fällt das VPN aus, holt der Server die Quelle über die normale Leitung, sofern der Router oder Host das
  zulässt. Die Sperre bei Ausfall muss das VPN selbst leisten.
- Die Namensauflösung läuft über den Namensdienst des Servers, nicht zwingend durch das VPN.
- Slouchcat kennt den Zustand des VPN nicht. Eine Quelle hinter einem toten VPN erscheint als gewöhnliche
  Störung.

## 9. IPv4 und IPv6

| Strecke | IPv4 | IPv6 |
|---|---|---|
| Gerät zum Server | ja | ja |
| Server zu HTTP-, HLS- und Xtream-Quellen | ja | ja; der Netzschutz kennt die lokalen IPv6-Bereiche |
| Multicast | ja | nein, erste Fassung |

Restrisiko wie beim Webradio (ADR 0025): Eine globale IPv6-Adresse im eigenen Heimnetz erkennt der
Netzschutz nicht als lokal.

## 10. Was Stufe 0 an Quellen und Netz prüft

1. Zählweise und Karenz der Xtream-Anbieter an echten Zugängen; Verhalten bei Überschreitung.
2. Host-Netz als Zusatz: Compose-Fassung, Updater, HTTPS-Zusatz.
3. Beitritt im LXC-Container: Zeit bis zum ersten Paket, wirksamer Empfangspuffer, Snooping der Bridge.
4. Anteil der HLS-Quellen, die sich ketten lassen, an Marcos echten Listen.
5. Der Weg von unterwegs über die öffentliche Adresse: Verbindungsdauer, Pufferung, HTTP/2.
