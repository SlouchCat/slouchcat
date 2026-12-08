# 07 Quellen und Netz

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: LTV-003, LTV-008, LTV-010, LTV-011, LTV-012, LTV-018,
F-7, F-11, F-12, V-16; `04-architektur.md`. Fassung 2 arbeitet die drei unabhängigen Prüfungen ein
(`anhang/pruefung-4-umsetzung.md`, R-03, R-04, R-07, R-08, R-13; `11` Fassung 2). «Nicht belegt» heisst:
Fachwissen aus der Recherche ohne Nachprüfung an einer Quelle; Stufe 0 oder der Bau prüft es. «Festlegung des Koordinators» heisst: nicht von
Marco entschieden, steht zur Bestätigung an.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-15 (eigener Name ohne Proxy, LTV-024 Punkt 4), K-16 bis K-19 (Host-Netz-Zusatz),
K-25 (was der Updater ersetzt). Stufe 0 ist geschlossen; wo dieses Papier sagt, Stufe 0 prüfe etwas, prüft
es die Abnahme von Stufe 1 (`14` Abschnitt 6, AK-1-23 bis AK-1-34). «Festlegung des Koordinators
(Fassung 3)» steht in `02` Abschnitt 4.4.

## 1. Quellenarten

Eine Quelle ist ein Eintrag der Verwaltung, aus dem Sender entstehen. Der Assistent erkennt die Art selbst
(LTV-016).

| Art | Eingabe | Was der Server liest |
|---|---|---|
| M3U-Datei | Datei ablegen | Einträge, Gruppen, Logos, Verweise auf Programmdaten. Kein Abruf von selbst; neu ablegen ersetzt den Stand. |
| M3U- oder M3U8-Adresse | Adresse | Wie Datei. Aktualisierung täglich und von Hand (F-11). |
| Xtream | Adresse mit Benutzer und Passwort, oder die drei Angaben einzeln | Zugang (`user_info`), Kategorien, Sender, Programm. Eine M3U-Adresse der Form `get.php?username=…&password=…` erkennt der Assistent als Xtream-Zugang und legt sie so an (R-03). |
| Einzelne Adresse | `http://`, `https://`, `udp://`, `rtp://` | Ein Sender mit einer Quelle. Name und Gruppe gibt die Verwaltung. |

Eine M3U8-Adresse kann eine Senderliste oder ein einzelner HLS-Strom sein. Der Server unterscheidet am
Inhalt: Zeilen `#EXTINF` mit Adressen fremder Ströme sind eine Liste; `#EXT-X-TARGETDURATION` oder
`#EXT-X-STREAM-INF` sind ein Strom.

Zugangsdaten und Adressen mit Zugangsdaten liegen verschlüsselt (`secrets`) und erscheinen in keiner Antwort
an ein Gerät und in keinem Log (F-7, Regel 10; `11` S-01 bis S-04).

**Zugang.** Das Limit und der Platzzähler hängen nicht an der Quelle, sondern am Zugang: Host und Benutzer
(R-03). Zwei Quellen mit demselben Zugang teilen einen Zähler, etwa derselbe Anbieter einmal als Xtream und
einmal als M3U-Adresse. Trägt eine Adresse Zugangsdaten (Benutzerteil, Abfrageteil mit Benutzer, Passwort
oder Token, oder Einträge nach dem Muster von Xtream) und lässt sich kein Limit lesen, nimmt der Server
**Limit 1** an, bis die Verwaltung es einträgt (R-08). Eine Quelle mit gleichem Zugang oder gleicher Adresse
wie eine vorhandene weist das Speichern ab.

**Täglicher Abruf** (F-11): Der Job `live.sources.refresh` holt jede Quelle mit Adresse einmal täglich
zwischen 03:30 und 04:30 Ortszeit des Servers, über den bestehenden Zeitplaner (Festlegung des Koordinators).
M3U-Dateien und einzelne Adressen haben keinen Abruf. Aktualisierung und Bearbeitung derselben Quelle laufen
nie gleichzeitig; eine Sperre je Quelle regelt es.

**Testbetrieb** (Regel 13, `11` S-50): Der Abruf von Listen ist «liest nur». Der Empfang von Zugängen mit
Zugangsdaten oder Limit ist gesperrt, samt Warmhalten, Stichprobe und Testbild: test und dev tragen
dieselben Zugänge wie produktiv, aber einen eigenen Platzzähler. Multicast und Quellen ohne Zugangsdaten
bleiben erlaubt.

## 2. M3U lesen

Der Leser ist nachsichtig: Er überspringt, was er nicht versteht, und zählt es für den Bericht des Assistenten.

| Feld | Verwendung |
|---|---|
| `#EXTM3U url-tvg`, `x-tvg-url`, `tvg-url` | Adressen von Programmdaten, auch mehrere mit Komma (`08-programm.md`) |
| `tvg-id` | Kennung für Programmdaten und für das Zusammenlegen (LTV-012) |
| `tvg-name` | Name für die Zuordnung, falls der Anzeigename abweicht |
| Text nach dem letzten Komma ausserhalb der Anführungszeichen | Anzeigename |
| `tvg-logo` | Logo; der Server holt es selbst (`08` Abschnitt 8) |
| `tvg-chno` | Vorschlag für die Sendernummer |
| `group-title`, sonst `#EXTGRP` | Gruppe |
| `tvg-shift` | Verschiebung der Programmzeiten in Stunden für diesen Eintrag |
| `#EXTVLCOPT:http-user-agent`, `http-referrer`, `http-origin` | Kopfzeilen für den Abruf dieses Eintrags |
| `Adresse\|User-Agent=X&Referer=Y` | Dasselbe in der Schreibweise hinter dem senkrechten Strich. Übernommen werden nur `User-Agent`, `Referer` und `Origin`; alle anderen Namen werden verworfen (`11` S-18) |
| `#EXTVLCOPT:program=` | Strom mit mehreren Programmen: nicht unterstützt (Abschnitt 5) |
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

**Weitere Protokolle, geprüft und nicht aufgenommen** (Auftrag B 3, F-12). Der Kern reicht MPEG-TS-Pakete
unverändert weiter (LTV-001) und kennt kein FFmpeg (V-17). Daran scheitern die drei:

| Protokoll | Warum nicht |
|---|---|
| RTSP | Eigene Steuerverbindung und je Codec eigene RTP-Pakete statt MPEG-TS: ein zweiter Empfangsweg mit Umpacken. In Senderlisten selten, üblich bei Kameras (nicht belegt). |
| SRT | Braucht eine eigene Bibliothek für Verbindung, Wiederholung und Verschlüsselung. Dient der Zuspielung zwischen Studios, in Listen für Zuschauer selten (nicht belegt). |
| RTMP | Trägt FLV, kein MPEG-TS; verlangte Umpacken im Server. Für die Auslieferung an Zuschauer veraltet. |

Zeigt Stufe 0, dass Marcos echte Listen eines davon führen, wird es eine eigene Frage.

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

**Umbenannte Einträge** (R-13, L-18): Nichts geschieht von selbst. Findet ein neuer Eintrag keine Kennung,
hat aber dasselbe Ziel wie genau ein verschwundener Eintrag (Gruppe und Port bei Multicast; bei HTTP Host
und Pfad ohne Abfrageteil), entsteht ein **Vorschlag zum Zusammenlegen** mit dem Sender des verschwundenen
Eintrags. Die Verwaltung bestätigt oder lehnt ab, wie bei gleicher `tvg-id` (`09` Abschnitt 3). Bis dahin
ist er ein neuer Eintrag.

Ein gefundener Eintrag behält seine Kennung und bekommt die neuen Werte (Adresse, Logo, Name der Quelle).
Was die Verwaltung am Sender geändert hat (Name, Nummer, Gruppe, Logo, Programm), bleibt.

| Fall bei der Aktualisierung | Verhalten (F-11) |
|---|---|
| Neuer Eintrag in einer gewählten Gruppe | Wird ein Sender. Bei gleicher `tvg-id` wie ein vorhandener Sender entsteht stattdessen ein Vorschlag zum Zusammenlegen; er steht am Eintrag und wartet in der Verwaltung, auch ausserhalb des Assistenten (R-09). Abgelehnte Vorschläge kommen nicht wieder. |
| Neuer Eintrag in einer nicht gewählten Gruppe | Bleibt ohne Sender; in der Verwaltung sichtbar |
| Eintrag fehlt | Marke «fehlt in der Liste». Fehlt er dreimal in Folge, wird er ausgeblendet, nie gelöscht. Hat ein Sender nur ausgeblendete Einträge, ist er ausgeblendet. (`10` Abschnitt 2.) |
| Eintrag kommt wieder | Wird wieder eingeblendet, mit allen Zuordnungen |
| Liste leer, nicht lesbar oder unter der Hälfte der bisherigen Einträge | Die Aktualisierung gilt als fehlgeschlagen. Nichts ändert sich. Meldung in Quelle und Diagnose. (Festlegung des Koordinators.) |
| Neues Ziel im Heimnetz ausserhalb der Freigabe | Der Eintrag ruht mit der Marke «wartet auf Bestätigung»; der Server ruft das Ziel nicht ab, bis die Verwaltung es bestätigt (Abschnitt 6.3) |

## 4. Xtream

Es gibt keine amtliche Beschreibung der Schnittstelle. Alles in diesem Abschnitt ist **nicht belegt** und wird
in Stufe 0 an echten Zugängen geprüft.

| Aufruf | Zweck |
|---|---|
| `player_api.php?username=&password=` | `user_info`: Zustand, Ablauf, `max_connections`, `active_cons`, `allowed_output_formats`. Werte kommen oft als Text; der Leser nimmt Text und Zahl. |
| `…&action=get_live_categories` | Gruppen |
| `…&action=get_live_streams` | Sender: `stream_id`, `name`, `stream_icon`, `epg_channel_id`, `category_id`, `num`. Gelesen Eintrag für Eintrag, nie als Ganzes im Speicher (`11` S-42). |
| `xmltv.php?username=&password=` | Programmdaten als XMLTV (`08`) |
| `/live/benutzer/passwort/<id>.ts` | Der Strom. Der Server nimmt `.ts` (LTV-018). Nennt `allowed_output_formats` kein `ts`, nimmt er `.m3u8` als HLS-Quelle (Abschnitt 5) und meldet es im Assistenten (R-13, L-14). |

- Filme und Serien des Anbieters liest der Server nicht.
- Alle Aufrufe sind `GET`. Im Testbetrieb (Regel 13) sind `player_api.php` und `xmltv.php` «liest nur»; der
  Strom ist gesperrt, weil er einen Platz beim Anbieter belegt (`11` S-50).
- `player_api.php` und `xmltv.php` laufen nacheinander und nie gleichzeitig mit der Stichprobe des
  Assistenten. Ob sie beim Anbieter als Verbindung zählen, klärt Stufe 0 (`11` S-33).
- **User-Agent:** je Quelle unter «Erweitert» einstellbar. Vorgabe ist ein neutraler Spieler-Name; manche
  Anbieter weisen unbekannte Namen ab.
- **Weiterleitung:** Der Strom kann auf einen anderen Host mit Token weiterleiten. Für jeden Abruf gilt
  dieselbe Regel (`11` S-10): höchstens fünf Sprünge; der Netzschutz prüft jedes Ziel; `Referer` wird
  entfernt, weil bei Xtream das Passwort in Pfad und Abfrageteil steht; eigene Kopfzeilen gehen nur an
  denselben Host; eine Weiterleitung von HTTPS auf HTTP wird abgewiesen.
- **Limit:** `max_connections` füllt das Limit des Zugangs vor; die Verwaltung kann es übersteuern (LTV-008).
  Der Server liest `user_info` beim Import und bei jeder Aktualisierung. Nie vor einem Senderwechsel: Der
  Platzzähler im Server entscheidet (`04` Abschnitt 3.5).
- **Karenz** (R-03): Der Server wartet nie vorsorglich; nach einem geschlossenen Strom verbindet er sofort
  neu. Nur wenn der Anbieter die neue Verbindung abweist, wartet der Server die Karenz des Zugangs
  (`grace_ms`, Vorgabe 2 s; Stufe 0 misst sie je Anbieter) und versucht es genau einmal neu.
- **Wirksames Limit:** Es sinkt nie unter 1 und nicht bei einer einzelnen Abweisung, sondern erst nach drei
  Abweisungen in zehn Minuten, dann um 1. Die nächste erfolgreiche Abfrage von `user_info` setzt es zurück.
- **Zählweise der Anbieter:** nicht belegt. Offen sind die wirkliche Karenz, das Verhalten bei
  Überschreitung (Abweisung oder Trennen der ältesten Verbindung) und das Verhalten bei schnellem Auf- und
  Abbau. Deshalb öffnet der Server je Zugang höchstens zwei neue Verbindungen je Sekunde (R-08). Nutzt jemand
  denselben Zugang ausserhalb von Slouchcat, weiss der Platzzähler nichts davon; die Diagnose zeigt dann
  `active_cons` neben dem eigenen Zähler.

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

**Nur ein Programm, nur 188 Byte, nur unverschlüsselt** (R-04, R-13 L-3; Festlegung des Koordinators). Der
Assistent meldet als «nicht unterstützt»:

| Merkmal | Erkannt an |
|---|---|
| mehrere Programme in einem Strom | PAT nennt mehr als ein Programm |
| Pakete zu 192 oder 204 Byte | Abstand der Sync-Bytes |
| verschlüsselter Strom | `transport_scrambling_control` ungleich 0 oder CA-Deskriptor in der PMT |

Verliert der Leser mitten im Strom die Synchronisation, sucht er sie neu (drei Sync-Bytes im Abstand von
188) und zählt einen Fehler; das ist kein Grund zur Abweisung.

**HLS: ketten oder durchreichen (LTV-018).** Der Server liest die Liste und, bei mehreren Qualitäten, die
Liste der höchsten.

| Prüfung | Ergebnis |
|---|---|
| Segmente sind MPEG-TS (kein `#EXT-X-MAP`, erstes Segment beginnt mit `0x47`), der Ton liegt im selben Strom (keine Tonspur mit eigener Adresse), unverschlüsselt oder AES-128 | **Ketten:** HLS-Kette in den Ring |
| fMP4-Segmente, oder Tonspur mit eigener Adresse | **Durchreichen** (`04` Abschnitt 3.4), ab Stufe 4. Vorher meldet der Assistent die Quelle als «noch nicht unterstützt»; ihre Sender sind auf allen Geräten nicht verfügbar. |
| `SAMPLE-AES` oder ein anderer Kopierschutz | nicht unterstützt |

Für beide Wege gelten die Grenzen aus `11` S-46 (Grösse der Liste, Zahl der Varianten, Zieldauer, Grösse
eines Segments). Durchgereichte Listen schreibt der Server aus einer festen Liste von Tags neu; keine
Adresse der Quelle erreicht ein Gerät (`11` S-16).

- Erkannt wird in der Prüfung des Assistenten an einer Stichprobe und sonst beim ersten Empfang. Das
  Ergebnis steht am Eintrag. Scheitert der Empfang am Format, erkennt der Server neu.
- Jede Erkennung an einem Zugang mit Limit nimmt einen Platz (`04` Abschnitt 3.5).
- Dieselbe Prüfung liest die Formate von Bild und Ton (`live/probe`) für die Spielbarkeit je Gerät (LTV-017).
- **Formate aller Sender** (R-13, L-6): Die Stichprobe deckt nur wenige Sender. Für Multicast und Zugänge
  ohne Limit prüft der Server die übrigen im Hintergrund nach, einen nach dem anderen. Bei Zugängen mit Limit
  liest er die Formate beim ersten Empfang. Bis dahin gilt ein Sender als spielbar.

## 6. Multicast

### 6.1 Host-Netz

Im Standardnetz von Docker kommt kein Multicast aus dem Heimnetz an (nicht belegt an der Doku; im alten Bau
bestätigt). Der Container läuft deshalb im Host-Netz (LTV-010).

- **Zusatz:** eine Datei `deploy/compose.hostnet.yaml` mit `network_mode: host`. Man hängt sie in `.env` an
  `COMPOSE_FILE` an, wie die übrigen Zusätze. Der Updater ersetzt `compose.yaml` und `compose.updater.yaml`,
  beide mit Sicherung; der Zusatz bleibt (Befund K-25 aus Stufe 0).
- **Reihenfolge** (Befund K-16 aus Stufe 0): Der Host-Netz-Zusatz steht in `COMPOSE_FILE` nach dem
  Updater-Zusatz, als letzte Datei. Sonst gilt `SLOUCHCAT_UPDATER_URL` mit dem Containernamen des Updaters,
  den ein Server im Host-Netz nicht auflöst. Anleitung und Assistent nennen diese Reihenfolge; die bisherige
  Regel «Updater-Zusatz als letzte Datei» gilt mit dieser einen Ausnahme.
- **Erkennen, dass er fehlt** (Festlegung des Koordinators): Der Zusatz setzt die Umgebungsvariable
  `SLOUCHCAT_HOST_NETWORK=on`. Fehlt sie und enthält eine Quelle Multicast-Einträge, zeigt der Assistent Rot
  mit den Zeilen für `.env`, dem einen Befehl und dem Neustart. Die Variable ist nur ein Hinweis; ob Daten
  ankommen, zeigt der Beitritt.
- Slouchcat in einem LXC-Container auf Proxmox: Das «Host-Netz» ist das Netz des LXC-Containers.

**Was das Host-Netz aufhebt, und was der Zusatz dagegen tut** (`11` S-51, R-07). Im Host-Netz gilt `ports`
der Compose-Datei nicht, und der Server hängt nicht mehr im Netz von Compose. Ohne Gegenmassnahme hörte er
auf jeder Karte des Hosts, auch im IPTV-VLAN; `compose.https-only.yaml` wirkte nicht mehr; Caddy fände den
Server nicht mehr und der Server den Updater nicht. Der Zusatz regelt deshalb vier Dinge:

| Punkt | Regel |
|---|---|
| Bindeadresse | Der Zusatz setzt `SLOUCHCAT_LISTEN` auf eine Adresse statt `:8096`. Mit HTTPS-Profil ist es `127.0.0.1:8096`. Ohne HTTPS-Profil ist es die Adresse der Heimnetz-Karte aus `.env`; der Assistent schlägt die Karte mit der Standard-Route vor. Der Server hört nie im IPTV-VLAN. |
| Caddy | Läuft im selben Zusatz ebenfalls im Host-Netz, mit `reverse_proxy 127.0.0.1:8096`. HTTPS, und damit OPFS für die Pause im Browser, bleibt neben Multicast erhalten. Das Ziel von Caddy steht in der `Caddyfile`, nicht in der Compose-Datei: Die offizielle `Caddyfile` bekommt einen Platzhalter für das Ziel, den der Zusatz über die Umgebung setzt, und die `Caddyfile` kommt ins Manifest des Updaters, damit Korrekturen ankommen (Befund K-17 aus Stufe 0). Im Zusatz gilt `admin off`, und `default_bind` nennt die Heimnetz-Adresse: Sonst läge die Admin-Schnittstelle von Caddy ohne Anmeldung auf dem Loopback des Hosts, und Caddy lauschte auf allen Karten, auch im IPTV-VLAN (Befund K-18 aus Stufe 0). |
| Updater | Der Updater-Begleiter veröffentlicht seinen Port im Zusatz auf `127.0.0.1`; der Zusatz setzt `SLOUCHCAT_UPDATER_URL` darauf. Dort erreicht ihn jeder Prozess des Hosts; geschützt ist er nur durch sein Token (Datei mit Rechten 0600; Befund K-19 aus Stufe 0, `11` S-51). |
| Startverweigerung | Der Server startet nicht, wenn `SLOUCHCAT_HOST_NETWORK=on` und `SLOUCHCAT_TRUSTED_PROXIES` gesetzt sind und `SLOUCHCAT_LISTEN` keine Loopback-Adresse nennt. Er bricht mit einer klaren Meldung ab. Sonst könnte jedes Gerät im Heimnetz `X-Forwarded-For` fälschen und die Bremse gegen Anmeldeversuche umgehen. |

- **Anzeige vor dem Einschalten:** Der Assistent zeigt die Karten, auf denen Slouchcat danach erreichbar ist,
  und warnt bei einer Karte ohne Standard-Route ins Heimnetz.
- **Bedingung der Stufe 1, mit Test:** Mit Host-Netz und HTTPS-Profil antwortet Port 8096 auf der
  Heimnetz-Adresse nicht; Caddy und Updater arbeiten; die Admin-Schnittstelle von Caddy antwortet nicht.
  Stufe 0 sollte den Zusatz vorher auf dev ausprobieren (Fassung von Compose, Aufheben der Zeile `ports`); seit
  LTV-024 geschieht das bei der Abnahme von Stufe 1 (AK-1-32).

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

**Warnung bei gemeinsamer Karte** (R-08): Ist die gefundene Karte zugleich die Karte des Heimnetzes (die
Karte mit der Standard-Route), zeigt der Assistent Gelb. Ohne IGMP-Snooping am Switch landet der Verkehr
jedes empfangenen und jedes warmen Senders im ganzen Heimnetz und im WLAN; zwölf warme Sender sind 100 bis
180 Mbit/s. Abhilfe steht dabei: Snooping einschalten, eine eigene Karte im IPTV-VLAN, oder «Warmhalten»
für diese Quelle ausschalten.

### 6.3 Freigabe der Ziele und Netzschutz

Der Netzschutz `netguard` weist heute Multicast und private Adressen ab. Live-TV weist dazu die Adressen der
eigenen Karten ab (`11` S-11). Erlaubt wird ein Ziel im Heimnetz nur durch eine Freigabe (F-7, LTV-010).

**Form der Freigabe** (`11` S-12). Eine Freigabe besteht aus Zeilen. Jede Zeile nennt Protokoll, Netz und
Port und gehört zu genau einer Quelle.

| Art | Was eine Zeile freigibt |
|---|---|
| Multicast | ein Präfix von höchstens `/24` aus `224.0.0.0/4`, ohne `224.0.0.0/24` (Steuerverkehr), mit einem Port oder einer Liste von Ports. Liegen die Einträge weiter auseinander, entstehen mehrere Zeilen, nie ein grösseres Netz. |
| HTTP im Heimnetz | eine einzelne Adresse mit einem einzelnen Port. Nie ein Netz, nie ein Bereich von Ports. |

- Der Assistent zeigt genau diese Zeilen, nicht eine Zusammenfassung: «254 Multicast-Sender, freigegeben
  wird Netz N, Port P». **Eine** Bestätigung gibt sie für diese Quelle frei. Mehr nicht.
- **Vor der Bestätigung** (`11` S-15) arbeitet der Entwurf mit dem Wähler ohne Freigaben. Der Server ruft
  kein Ziel im Heimnetz ab und tritt keiner Gruppe bei, die nur im **Inhalt** der Liste steht: weder
  Einträge noch Programmquellen noch Logos. Die Prüfung zeigt sie als «wartet auf Bestätigung». Einzige
  Ausnahme ist die eine Adresse, die der Administrator selbst eingegeben hat (eine einzelne
  Multicast-Adresse, ein Empfänger im LAN): Die Eingabe gilt als Bestätigung dieses einen Ziels, ohne
  Weiterleitung ins Heimnetz.
- **Je Quelle ein eigener Wähler** (`11` S-13): Eine Freigabe gilt nur für Abrufe im Namen ihrer Quelle und
  nur für ihr Protokoll. Keine Verbindung einer Quelle wird für eine andere wiederverwendet.
- Vor jedem Beitritt und jeder Verbindung prüft der Empfänger: Liegt das Ziel in einer Zeile dieser Quelle?
  Sonst geschieht nichts.
- Eine Aktualisierung kann die Freigabe nicht ausweiten. Neue Ziele ausserhalb warten auf Bestätigung. Die
  Quelle zeigt «3 neue Ziele bestätigen» mit den neuen Zeilen.
- Eine Weiterleitung in einen privaten Bereich, der für diese Quelle nicht freigegeben ist, wird abgewiesen.
  Loopback bleibt immer abgewiesen.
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
- **Absender** (`11` S-19): Mit bekannter Absenderadresse tritt der Server mit Absender bei. Sonst nimmt der
  Empfänger einer Gruppe nur Pakete des ersten gesehenen Absenders an und zählt fremde als Fehler. Niemand
  im Segment kann so Pakete in einen Sender einspeisen.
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
  `X-Accel-Buffering: no`) und braucht eine Lesefrist, die eine lange Antwort zulässt. Ob ein Senderwechsel
  über HTTP/2 auf derselben Verbindung oder über eine eigene Verbindung läuft, entscheidet Stufe 0 (R-13).
- **Proxy eines Inhaltsverteilers vor dem Server** (R-13, L-13): Läuft der Zugriff von aussen über einen
  solchen Dienst, gelten dessen Bedingungen für Videoverkehr, dessen Pufferung und dessen Zeitgrenzen für
  lange Antworten. Stufe 0 hat die Bedingungen gelesen: Videoverkehr über den Proxy ist dort nicht erlaubt
  (Bericht Abschnitt 7, A-23, Befund K-15 aus Stufe 0).
- **Eigener Name ohne Proxy, als Regel** (LTV-024 Punkt 4, Befund K-15 aus Stufe 0): Live-TV von unterwegs
  läuft über einen eigenen Namen, der nicht über den Proxy eines Inhaltsverteilers führt. Das ist die Regel,
  kein Rückfall. Folgen, die Anleitung, Assistent (`09` Abschnitt 2.4) und Einstellungen nennen:
  - Der Name zeigt direkt auf den Anschluss zuhause. Dessen öffentliche Adresse wird für jeden sichtbar, der
    den Namen auflöst.
  - Der Name braucht ein eigenes Zertifikat für diesen Namen.
  - Im Heimnetz löst der Name ohne NAT-Loopback des Routers nicht auf den Server auf. Dafür braucht es einen
    Eintrag im eigenen DNS des Heimnetzes, der den Namen auf die Heimnetz-Adresse des Servers zeigt.
  - Pufferung und Lesefrist am eigenen Weg misst die Abnahme von Stufe 1 (AK-1-34).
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

Globale IPv6-Adressen im eigenen Heimnetz erkennt `netguard` allein nicht als lokal (Restrisiko beim
Webradio, ADR 0025). Bei Live-TV bestimmt ein Anbieter die Adressen; deshalb weist der Wähler zusätzlich
alle Adressen und IPv6-Präfixe der eigenen Karten ab, beim Start und alle 5 Minuten neu gelesen (`11` S-11).
Im Host-Netz deckt das das Heimnetz. Restrisiko: Heimnetze mit weiteren IPv6-Präfixen, die der Server nicht
sieht.

## 10. Was Stufe 0 an Quellen und Netz prüft

Die Annahmen dieses Papiers stehen in der einen Liste für Stufe 0: `14-messung-test-abnahme.md` Abschnitt 3.2
(R-06). Hier steht keine eigene Liste mehr.
