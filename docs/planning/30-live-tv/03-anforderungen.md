# 03 Anforderungen

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: `02-entscheide.md` (V-01 bis V-20, LTV-001 bis LTV-022,
F-1 bis F-13), `04-architektur.md`, `05-senderwechsel.md`.

Jede Anforderung ist ein prüfbarer Satz. Die Spalte «Grundlage» nennt den Entscheid, aus dem sie folgt.
«04 3.3» heisst: `04-architektur.md`, Abschnitt 3.3. Zahlen ohne Messung sind Schätzungen und stehen unter
dem Vorbehalt von Stufe 0 (LTV-019). Was Marco nicht entschieden hat, trägt «Festlegung des Koordinators».

## 1. Funktionale Anforderungen

### 1.1 Quellen

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-001 | Die Verwaltung kann eine M3U-Datei hochladen und eine M3U- oder M3U8-Adresse angeben. | V-02 |
| FA-002 | Die Verwaltung kann eine einzelne Adresse als Sender anlegen: HTTP, HTTPS, HLS, `udp://`, `rtp://`. | V-02, F-12 |
| FA-003 | Die Verwaltung kann einen Xtream-Zugang angeben; der Server liest Gruppen, Sender und das Limit. | V-02, LTV-008 |
| FA-004 | Bei Xtream ruft der Server Sender immer als MPEG-TS ab. | LTV-018 |
| FA-005 | Aus einer M3U liest der Server Name, `tvg-id`, `tvg-name`, `tvg-logo`, `tvg-chno`, `group-title`, Kopfzeilen der Quelle und den Verweis auf Programmdaten im Kopf. | V-13, LTV-014 |
| FA-006 | `rtp://quelle@gruppe:port` wird als Multicast mit fester Absenderadresse empfangen. | F-12 |
| FA-007 | Jede Quelle wird täglich und auf Knopfdruck aktualisiert. | F-11 |
| FA-008 | Eine Aktualisierung erhält alles, was von Hand gesetzt ist: Zusammenlegung, Programmzuordnung, Nummer, Gruppe. | V-16, LTV-012 |
| FA-009 | Neue Sender einer gewählten Gruppe kommen bei der Aktualisierung dazu; verschwundene werden ausgeblendet, nicht gelöscht. | F-11 |
| FA-010 | Eine Adresse mit RTSP, SRT oder RTMP meldet der Assistent als «nicht unterstützt». | F-12 |

### 1.2 Empfang und Abgabe

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-011 | Der Server empfängt eine Quelle eines Senders höchstens einmal, gleich wie viele Zuschauer ihn sehen. | V-04, LTV-001 |
| FA-012 | Der Server gibt den Strom unverändert als MPEG-TS über HTTP ab (`video/mp2t`, endlos). | LTV-001 |
| FA-013 | In Live-TV läuft kein FFmpeg und kein zusätzlicher Prozess. | LTV-001, LTV-017 |
| FA-014 | Je empfangenem Sender hält der Server einen Ring nur im Arbeitsspeicher: ganze 188-Byte-Pakete, zwei Vollbildabstände, mindestens 3 s, höchstens 16 MB. | F-9, V-07 |
| FA-015 | Ein neuer Zuschauer erhält zuerst PAT und PMT, dann den Ring ab dem Startbild als Schub, dann die laufenden Pakete. | LTV-001, LTV-004 |
| FA-016 | Der Server erkennt Vollbilder am Kennzeichen `random_access_indicator` und ersatzweise am Bildanfang (H.264, HEVC, MPEG-2). | 04 3.2 |
| FA-017 | Der Server empfängt Multicast über UDP und RTP und entfernt den RTP-Kopf. | V-11, F-12 |
| FA-018 | HLS mit MPEG-TS-Segmenten und Ton im selben Strom hängt der Server in den Ring; er wählt die höchste Qualität und entschlüsselt AES-128. | LTV-018 |
| FA-019 | Andere HLS-Quellen reicht der Server als HLS durch: umgeschriebene Liste, jedes Segment einmal geholt, keine Adresse der Quelle sichtbar. | LTV-018, F-7 |
| FA-020 | Je Zugang öffnet der Server nie mehr Verbindungen als das Limit; die Prüfung im Assistenten zählt mit. Das Limit liest er bei Xtream aus dem Zugang; die Verwaltung kann es übersteuern und bei anderen Quellen eintragen. | V-05, LTV-008 |
| FA-021 | Bei vollem Zugang gilt die Reihenfolge: warmen Sender verdrängen, nächste Quelle des Senders, sonst `409 live_source_full` mit der Liste der laufenden Sender. | LTV-008 |
| FA-022 | Kein Zuschauer verliert seinen Sender, weil ein anderer Zuschauer einen Platz braucht. | LTV-008 |
| FA-023 | Ein Sender mit mehreren Quellen spielt die erste; fällt sie aus oder ist ihr Limit voll, die nächste. | LTV-012, F-3 |
| FA-024 | Ein langsamer Zuschauer bremst weder den Empfang noch andere Zuschauer; sein Lesezeiger springt auf das neueste Startbild, beim dritten Mal in einer Minute schliesst der Server die Verbindung. | 04 3.3 |
| FA-025 | Die Verwaltung kann je Quelle «Direkt» einschalten und je Sender übersteuern; nur die Apps nutzen den Direktweg; für Multicast und für Quellen mit Limit ist er gesperrt. | LTV-003, F-8 |
| FA-026 | Der Server reicht alle Tonspuren eines Senders durch. | F-1 |
| FA-027 | Ein Empfänger ohne Zuschauer und ohne Warmwunsch endet nach 60 s Nachlauf. | LTV-005 |

### 1.3 Senderwechsel

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-028 | Je Zuschauer hält der Server warm: den Sender davor und danach in dessen Liste, einen weiter in Schaltrichtung und den zuletzt gesehenen. | LTV-005 |
| FA-029 | Das Gerät meldet als Warmwunsch: den Sender, auf dem der Fokus 200 ms in Liste, Schnellliste oder Raster steht, und beim Öffnen von Live-TV den zuletzt geschauten Sender. | LTV-005, 05 2.1 |
| FA-030 | Zum Gerät fliesst immer nur der gewählte Sender; im Gerät läuft kein zweiter Strom und kein zweiter Decoder. | LTV-004, V-09, F-5 |
| FA-031 | Ein Zuschauer verdrängt einen warmen Sender sofort, wenn er dessen Platz oder eine Obergrenze braucht. | LTV-005 |
| FA-032 | Quellen mit Limit hält der Server nur auf freien Plätzen warm; bei Limit 1 nichts. | LTV-005, 05 2.2 |
| FA-033 | Je Quelle gibt es den Schalter «Warmhalten», ab Werk ein. | LTV-005 |
| FA-034 | Die Obergrenzen für warme Sender (ab Werk 12) und für empfangene Sender insgesamt (ab Werk 32) sind in der Verwaltung einstellbar. | F-9, 04 9 |
| FA-035 | Die Senderleiste erscheint mit dem Tastendruck, vor dem Bild; das alte Bild bleibt abgedunkelt stehen, der alte Ton endet sofort. | F-10, LTV-015 |
| FA-036 | Spieler, Verbindung und, bei gleichem Format, der Decoder bleiben über den Wechsel bestehen. | LTV-004, LTV-006 |
| FA-037 | Beim Durchschalten startet jeder Tastendruck sofort einen Abruf und bricht den vorigen ab. | LTV-004 |
| FA-038 | Für kalte Sender einer Quelle mit Limit wartet das Gerät 300 ms auf einen weiteren Tastendruck. | 05 3 |
| FA-039 | Kanal hoch und runter, Zifferneingabe (Schalten nach 1,2 s oder mit OK) und «letzter Sender» sind in allen drei Geräten bedienbar. | LTV-015, 05 3 |
| FA-040 | Sender, die das Gerät nicht spielen kann, werden beim Durchschalten übersprungen und zählen nicht als Nachbarn. | LTV-017 |
| FA-041 | Das Gerät meldet nach jedem ersten Bild die Zeitmarken t0 bis t4 an den Server. | LTV-019, 05 7 |

### 1.4 Pause

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-042 | Beim normalen Schauen speichert weder das Gerät noch der Server den Sender. | LTV-009, V-06 |
| FA-043 | Ab Pause schreibt das Gerät den laufenden Strom in eine Ringdatei: Apps im Zwischenspeicher der App, Browser in OPFS. | LTV-009 |
| FA-044 | Nach der Pause schaut man zeitversetzt weiter, spult im Gespeicherten und springt mit «Live» nach vorn. | LTV-009 |
| FA-045 | Die Ringdatei endet bei 60 Minuten oder beim freien Speicher des Geräts abzüglich Reserve; an der Grenze läuft die Wiedergabe von selbst weiter. | LTV-009 |
| FA-046 | Senderwechsel und Schliessen der App löschen die Ringdatei; Reste löscht die App beim nächsten Start. | LTV-009 |
| FA-047 | Hat der Browser keinen Dateispeicher, bietet er nur eine kurze Pause im Arbeitsspeicher und zeigt das an. | LTV-009 |
| FA-048 | Im Mobilnetz lädt die Pause weiter; das Gerät zeigt einmal einen Hinweis. | F-5 |

### 1.5 Programm

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-049 | Programmdaten kommen aus dem Verweis im Kopf der M3U, aus XMLTV-Adressen, aus einer XMLTV-Datei und von Xtream; bei mehreren Quellen gewinnt nach Rangfolge die erste, die einen Sender kennt. | V-13, LTV-014 |
| FA-050 | Gleiche `tvg-id` wird automatisch zugeordnet; ein eindeutig gleicher Name automatisch und als «nach Name» markiert; alles andere erscheint als Vorschlag. | LTV-014 |
| FA-051 | Ein Zuordnungs-Assistent zeigt nicht zugeordnete Sender mit Vorschlägen; eine Zuordnung von Hand bleibt bei jeder Aktualisierung. | V-13, V-16 |
| FA-052 | Programmdaten werden zweimal täglich und beim Import aktualisiert. | LTV-014 |
| FA-053 | Gespeichert wird von jetzt bis sieben Tage voraus, nur für Sender der Senderliste. | LTV-014 |
| FA-054 | Sendezeiten sind als feste Zeitpunkte gespeichert; Zeitzone und Sommerzeit rechnet das Gerät. | LTV-014 |
| FA-055 | Das Logo kommt aus der M3U, sonst aus den Programmdaten. | LTV-014 |
| FA-056 | Ein Sender ohne Programmdaten startet gleich schnell wie einer mit. | V-14 |

### 1.6 Oberfläche für Zuschauer

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-057 | Die Senderliste zeigt Gruppen als Reiter, «Favoriten» je Profil und je Sender Nummer, Logo, Name, «Jetzt» mit Fortschritt und «Danach»; Reihenfolge und Nummern legt die Verwaltung fest. | LTV-015 |
| FA-058 | Das Vollbild bietet Senderleiste, Schnellliste über dem Bild, Pause, Spulen, «Live», Tonspur und Untertitel. | LTV-015 |
| FA-059 | Das Programmraster zeigt Sender mal Zeit für sieben Tage; eine Sendung zeigt Titel, Zeit und Beschreibung; eine laufende Sendung startet den Sender. | LTV-015 |
| FA-060 | Das Gerät wählt die Tonspur nach der Sprache des Profils und merkt die Wahl je Sender. | F-1 |
| FA-061 | Die Apps zeigen DVB-Untertitel ab Stufe 1. | F-2 |
| FA-062 | Ein nicht spielbarer Sender ist als «auf diesem Gerät nicht verfügbar» markiert. | LTV-017 |
| FA-063 | Bei einer Störung bleibt das letzte Bild stehen; nach 10 s erscheint «Sender im Moment nicht erreichbar»; technische Meldungen sieht der Zuschauer nicht. | F-3 |
| FA-064 | Bei vollem Zugang zeigt das Gerät «Alle Plätze belegt» mit den laufenden Sendern zum Mitschauen. | LTV-008 |
| FA-065 | Bei Quellen mit Limit fragt das Gerät nach 4 Stunden ohne Bedienung «Schaust du noch?» und beendet den Strom nach 60 s ohne Antwort. | F-4 |
| FA-066 | Senderliste, Vollbild und Programmraster gibt es in Web, TV-App und Handy-App. | LTV-002, LTV-015 |

### 1.7 Verwaltung und Assistent

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-067 | Der Assistent hat vier Schritte: Quelle, Prüfung, Sender, Testbild. Schritt 1 hat ein Feld für Adresse oder Datei; der Server erkennt M3U, Xtream, einzelnen Strom und Multicast selbst. | LTV-016 |
| FA-068 | Schritt 2 prüft von selbst Erreichbarkeit, Protokoll, Zahl der Sender und Gruppen, Formate einer Stichprobe mit Spielbarkeit je Gerät, Programmdaten und Limit und zeigt das Ergebnis in Grün, Gelb mit Lösung und Rot. | LTV-016 |
| FA-069 | Schritt 3 lässt Gruppen wählen, Vorschläge zum Zusammenlegen gesammelt bestätigen und bei Multicast die Ziele bestätigen. | LTV-016, LTV-012, LTV-010 |
| FA-070 | Schritt 4 spielt einen Sender der Quelle im Assistenten. | LTV-016 |
| FA-071 | Gespeichert wird erst am Schluss; ein Abbruch hinterlässt keine Quelle und keinen Sender. | LTV-016 |
| FA-072 | «Erweitert» ist zugeklappt und enthält Limit, Weg, Warmhalten, Kopfzeilen und Programmquellen. | LTV-016, V-15 |
| FA-073 | Fehlt für Multicast das Host-Netz, zeigt der Assistent den einen Befehl dazu; die Netzwerkkarte findet der Server selbst und verlangt eine Auswahl nur bei Mehrdeutigkeit. | LTV-010 |
| FA-074 | Eine Multicast-Quelle wird im Hintergrund länger als 5 Minuten geprüft; ein Abriss wird mit Hinweis auf IGMP-Snooping gemeldet. | LTV-010 |
| FA-075 | Die Verwaltung kann Sender zusammenlegen und trennen, Quellen eines Senders ordnen, Nummer und Gruppe setzen und Sender ausblenden. | LTV-012 |
| FA-076 | Die Verwaltung sieht je Sender, auf welchen Geräten er spielt. | LTV-017 |
| FA-077 | Die Diagnose zeigt je Sender Zustand, Quelle, Bitrate, Paketfehler, Zuschauer, belegte Plätze, letzte Fehler und gemessene Zeit bis Bild; Zugangsdaten zeigt sie nie. | F-6, F-7 |
| FA-078 | Live-TV hat in der Verwaltung einen Hauptschalter, ab Werk aus; ohne ihn gibt es keine Empfänger und keine Seiten für Zuschauer. | Festlegung des Koordinators (`15` Abschnitt 4) |

### 1.8 Rechte

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-079 | Je Profil gibt es den Schalter «Live-TV»; Profile mit Altersgrenze starten mit «aus». | LTV-013 |
| FA-080 | Die Verwaltung kann ein Profil auf Sendergruppen beschränken; ohne Angabe sieht es alle Sender. | LTV-013 |
| FA-081 | Die erlaubte Tageszeit des Profils gilt für Live-TV; läuft sie ab, schliesst der Server den Strom zur vollen Minute. Die Grenze für gleichzeitige Streams gilt nicht. | LTV-013, 04 6 |
| FA-082 | Ein nicht erlaubter Sender existiert für das Profil nicht: Liste, Programm und Strom antworten mit 404. | LTV-013 |
| FA-083 | Quellen, Sender, Programmquellen und Diagnose sind nur für Administratoren erreichbar. | LTV-013 |

## 2. Nichtfunktionale Anforderungen

### 2.1 Geschwindigkeit

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-001 | Warmer Sender im Heimnetz: Bild nach 0,3 s im Median, 95 % unter 0,5 s, an allen drei Geräten (vorläufig). | LTV-019, LTV-002 |
| NA-002 | Der Ton folgt dem ersten Bild nach höchstens 0,2 s (vorläufig). | LTV-019 |
| NA-003 | Kalter Sender: höchstens 0,3 s langsamer als VLC am selben Sender und Gerät (vorläufig). | LTV-019, V-18 |
| NA-004 | Der Abruf eines Stroms ist ein einziges `GET`; er schreibt nie in die Datenbank und liest höchstens einmal. | 04 1, 04 6 |
| NA-005 | Der Import von 10 000 Einträgen dauert unter 5 s (Schätzung; der alte Bau mass 0,6 s). | V-15 |

### 2.2 Stabilität

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-006 | Vier Stunden Wiedergabe an einer stabilen Quelle ohne Unterbruch, an allen drei Geräten (vorläufig). | LTV-019 |
| NA-007 | Nach einem Abriss der Quelle steht das Bild innert 3 s wieder, sobald die Quelle liefert (vorläufig). | LTV-019, F-3 |
| NA-008 | Beim Wiederverbinden behalten die Zuschauer ihre Verbindung; der Strom setzt mit PAT, PMT, Vollbild und `discontinuity_indicator` neu ein. Nach einem Neustart des Servers verbinden die Geräte von selbst neu. | 04 4, 04 8 |
| NA-009 | Kein Spieler hängt: Nach 15 s ohne Daten beendet ein Wächter den Abruf. | F-3 |
| NA-010 | Warmhalten und Senderwechsel stören keinen laufenden Strom: kein Bildfehler und kein Tonaussetzer beim Zuschauer eines anderen Senders. | Auftrag B 5, 05 6 |

### 2.3 Ressourcen

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-011 | Im Betrieb greift Live-TV nicht auf die Platte des Servers zu, ausser für Katalog und Programmdaten. | 04 9, V-06 |
| NA-012 | Je empfangenem Sender höchstens 16 MB Arbeitsspeicher für den Ring; mit 12 warmen und 6 laufenden Sendern unter 300 MB (Schätzung). | F-9, 04 9 |
| NA-013 | Die CPU-Last je empfangenem Sender liegt unter 2 % eines Kerns (Schätzung, Festlegung des Koordinators). | Auftrag B 14 |
| NA-014 | Ohne Zuschauer und ohne Warmwunsch empfängt der Server nach 60 s nichts mehr. | LTV-005 |

### 2.4 Sicherheit

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-015 | Zugangsdaten und Adressen mit Zugangsdaten liegen verschlüsselt (`secrets`). | V-19, F-7 |
| NA-016 | Kein Log enthält Zugangsdaten, Adressen von Quellen oder Antworten von Quellen; die Schlüsselnamen stehen in der Schwärzungsliste und im Test. | V-19, F-13, Regel 10 |
| NA-017 | Ein Gerät nennt dem Server nie eine Adresse, nur die Kennung eines Senders. | F-7, V-19 |
| NA-018 | Keine Adresse des Stroms trägt ein Geheimnis: Angemeldet wird über Bearer-Token im Kopf oder Sitzungs-Cookie. | 04 6 |
| NA-019 | Der Server verbindet zu privaten Adressen und Multicast-Gruppen nur, wenn die Verwaltung genau diese Ziele im Assistenten bestätigt hat; jede Weiterleitung wird neu geprüft. | V-19, LTV-010, F-7 |
| NA-020 | M3U und Programmdaten haben Grössenschranken, auch nach dem Entpacken. | F-7 |
| NA-021 | Beim Einschalten von «Direkt» sieht die Verwaltung den Hinweis, dass Adresse und Zugangsdaten an die Geräte gehen. | 04 7 |
| NA-022 | Jede Stelle, die nach aussen verbindet, steht in `sandboxguard/sites.txt`. | Regel 13 |

### 2.5 Bau und Betrieb

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-023 | Die Tabellen `live_*` lesen und schreiben nur Pakete unter `internal/live` (`depguard`). | F-13 |
| NA-024 | Jede Operation trägt `x-visibility`, die der Zuschauer dazu `x-clients`, und hat einen Eintrag im Vertragstest. | Regel 7 |
| NA-025 | Jede neue Seite hat ihren Playwright-Tastaturtest, ihren Oberflächentest in der Handy-App und ihren Steuerkreuz-Test in der TV-App. | Regel 8, Konzept 26 |
| NA-026 | Texte stehen in `de` und `en`, Farben kommen aus Tokens. | Regel 9 |
| NA-027 | Neue Operationen der Apps kommen dazu; keine bestehende ändert sich. | `VERTRAEGLICHKEIT.md` |
| NA-028 | Die Umschaltzeit wird in der CI mit künstlicher Quelle gemessen; die Werte der echten Geräte stehen in `docs/perf`. | LTV-019 |

## 3. Bewusst nicht dabei

| Nicht dabei | Grundlage |
|---|---|
| Aufnahme, Videorecorder, serverseitiger Zeitversatz | V-08, V-06 |
| VPN, Netzpfad je Quelle, Proxy | LTV-011 |
| Umwandlung von Bild oder Ton im Server (erste Fassung) | LTV-017, LTV-007 |
| Vorladen von Nachbarsendern im Gerät | LTV-004 |
| Dauersender («Immer bereit») | LTV-005 |
| Zurückspulen ohne vorherige Pause | LTV-009 |
| Suche im Programm, Erinnerungen, Bild-in-Bild | LTV-015 |
| Rangfolge der Profile, Verdrängen von Zuschauern | LTV-008 |
| Altersfreigabe je Sender | LTV-013 |
| Automatik für den Weg; Einstellung je Gerät oder Netz | LTV-003 |
| Fire TV, iOS-App | LTV-020 |
| RTSP, SRT, RTMP | F-12 |
| Programmdaten aus dem Sendesignal (EIT) | LTV-014 |
| Catch-up, Archive, Xtream-VOD und -Serien | Auftrag B 21 («wenige Funktionen»), Festlegung des Koordinators |
| libVLC, WebCodecs-Kette, eigener Empfänger-Container, macvlan | LTV-006, LTV-007, LTV-010 |
