# 03 Anforderungen

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: `02-entscheide.md` (V-01 bis V-20, LTV-001 bis LTV-023,
F-1 bis F-13), `04-architektur.md`, `05-senderwechsel.md`, `11-sicherheit-und-rechte.md` Fassung 2.
Fassung 2 arbeitet die drei unabhängigen Prüfungen ein (`anhang/pruefung-4-umsetzung.md`, Beschlüsse R-01
bis R-15).

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-1 (NA-008), K-5 (NA-012), K-8 und K-26 (FA-097), K-15 (NA-043), K-22 (NA-002); dazu
NA-041 nach dem Abschluss von Stufe 0. Nummern sind geblieben; es gibt keine neue Anforderung. Wo eine
Anforderung sagt, Stufe 0 messe etwas, gilt: Gemessen ist, was der Bericht nennt; das Übrige misst die
Abnahme von Stufe 1 (`14` Abschnitt 6).

Jede Anforderung ist ein prüfbarer Satz. Die Spalte «Grundlage» nennt den Entscheid, aus dem sie folgt.
«04 3.3» heisst: `04-architektur.md`, Abschnitt 3.3. «R-02» heisst: Beschluss R-02 in
`anhang/pruefung-4-umsetzung.md`; «S-16» heisst: Massnahme S-16 in `11-sicherheit-und-rechte.md`. Zahlen
ohne Messung sind Schätzungen und stehen unter dem Vorbehalt von Stufe 0 (LTV-019); seit LTV-024 gelten
sie als Bauziele und werden bei der Abnahme von Stufe 1 bestätigt (Lesart des Koordinators aus LTV-024, nicht Marcos Wortlaut). Was Marco nicht
entschieden hat, trägt «Festlegung des Koordinators»; das gilt für jede Anforderung, deren Grundlage ein
Beschluss R oder eine Massnahme S ist, bis Marco sie bestätigt (`02` Abschnitt 4). Nummern aus Fassung 1
sind geblieben; neue Anforderungen stehen am Ende ihres Blocks (FA-084 bis FA-104, NA-029 bis NA-043).

**Rangfolge (V-01).** Wo zwei Anforderungen sich nicht beide erfüllen lassen, gilt diese Reihenfolge:
(1) extrem schnelles Umschalten, (2) schneller erster Start, (3) Stabilität, (4) Abdeckung der Quellen,
(5) sparsamer Umgang mit Ressourcen, (6) einfache Einrichtung, (7) Zusatzfunktionen.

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
| FA-007 | Jede Quelle mit Adresse wird täglich (Job `live.sources.refresh`, zwischen 03:30 und 04:30 Ortszeit des Servers) und auf Knopfdruck aktualisiert. Eine hochgeladene M3U-Datei aktualisiert sich nicht von selbst; neu hochladen ersetzt sie. | F-11, R-11 (A7, B10) |
| FA-008 | Eine Aktualisierung erhält alles, was von Hand gesetzt ist: Zusammenlegung, Programmzuordnung, Nummer, Gruppe. | V-16, LTV-012 |
| FA-009 | Neue Sender einer gewählten Gruppe kommen bei der Aktualisierung dazu; verschwundene werden ausgeblendet, nicht gelöscht. Die gewählten Gruppen merkt der Server je Quelle. | F-11, R-09 |
| FA-010 | Eine Adresse mit RTSP, SRT oder RTMP meldet der Assistent als «nicht unterstützt». | F-12 |
| FA-084 | Unterstützt sind Ströme mit einem Programm und Paketen zu 188 Byte. Ströme mit mehreren Programmen, Pakete zu 192 oder 204 Byte und verschlüsselte Ströme meldet der Assistent als «nicht unterstützt». | R-13 (L-3), R-04 |
| FA-085 | Eine M3U-Adresse der Form `get.php?username=…` erkennt der Assistent als Xtream-Zugang. Bei Xtream liest der Server die erlaubten Ausgabeformate; ohne MPEG-TS nimmt er HLS oder meldet es. | R-03, R-13 (L-14) |
| FA-086 | Ein Eintrag, der nach einer Aktualisierung unter neuem Namen dasselbe Ziel hat, wird ein Vorschlag zum Zusammenlegen; nichts geschieht ohne Bestätigung der Verwaltung. | R-13 (L-18) |
| FA-087 | Eine HLS-Quelle, die sich nicht ketten lässt, meldet der Assistent vor Stufe 4 als «noch nicht unterstützt»; ihre Sender sind auf allen Geräten nicht verfügbar. | R-11 (B3), LTV-021 |

### 1.2 Empfang und Abgabe

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-011 | Der Server empfängt eine Quelle eines Senders höchstens einmal, gleich wie viele Zuschauer ihn sehen. | V-04, LTV-001 |
| FA-012 | Der Server gibt den Strom unverändert als MPEG-TS über HTTP ab (`video/mp2t`, endlos); er schreibt kein Paket um und schiebt keines ein. | LTV-001, R-02 |
| FA-013 | In Live-TV läuft kein FFmpeg und kein zusätzlicher Prozess. | LTV-001, LTV-017 |
| FA-014 | Je empfangenem Sender hält der Server einen Ring nur im Arbeitsspeicher: ein fester Block mit ganzen 188-Byte-Paketen, zwei Vollbildabstände, mindestens 3 s, ab Werk höchstens 16 MB. Passt ein Vollbildabstand plus 500 ms nicht hinein, wächst der Ring dieses Senders bis höchstens 48 MB. | F-9, V-07, R-12 |
| FA-015 | Ein neuer Zuschauer erhält zuerst PAT und PMT, dann den Ring ab dem Startbild als Schub, dann die laufenden Pakete. Startbild ist das neueste Vollbild, das in Medienzeit mindestens 500 ms hinter dem Kopf liegt. | LTV-001, LTV-004, R-01 |
| FA-016 | Der Server erkennt Vollbilder am Kennzeichen `random_access_indicator`, nur auf der PID des Bildes, und ersatzweise am Bildanfang (H.264, HEVC, MPEG-2). Die Suche geht über Paket- und PES-Grenzen und zurück auf das Paket mit `payload_unit_start_indicator`. Vollbilder ohne geschlossene Gruppe gelten als Startbild; die Bilder davor, die auf Früheres verweisen, verwirft das Gerät. | 04 3.2, R-04 |
| FA-017 | Der Server empfängt Multicast über UDP und RTP und entfernt den RTP-Kopf. | V-11, F-12 |
| FA-018 | HLS mit MPEG-TS-Segmenten und Ton im selben Strom hängt der Server in den Ring; er wählt die höchste Qualität und entschlüsselt AES-128. Die Kette beginnt zwei Segmente vor dem Ende der Liste. | LTV-018, R-05 |
| FA-019 | Andere HLS-Quellen reicht der Server ab Stufe 4 als HLS durch: Die Liste wird aus einer festen Liste erlaubter Tags neu geschrieben, jedes Segment einmal geholt, keine Adresse der Quelle ist sichtbar. | LTV-018, F-7, S-16 |
| FA-020 | Je Zugang öffnet der Server nie mehr Verbindungen als das Limit; die Prüfung im Assistenten zählt mit. Ein Zugang ist Host und Benutzer; zwei Quellen mit demselben Zugang teilen einen Zähler. Das Limit liest der Server bei Xtream aus dem Zugang; die Verwaltung kann es übersteuern und bei anderen Quellen eintragen. Trägt eine Adresse Zugangsdaten und lässt sich kein Limit lesen, gilt Limit 1, bis die Verwaltung es einträgt. | V-05, LTV-008, R-03, R-08 |
| FA-021 | Bei vollem Zugang gilt die Reihenfolge: warmen Sender verdrängen, nächste Quelle des Senders, sonst `409 live_source_full`. Der Körper der Antwort nennt die laufenden Sender dieses Zugangs aus den erlaubten Gruppen des Profils. | LTV-008, S-26 |
| FA-022 | Kein Zuschauer verliert seinen Sender, weil ein anderer Zuschauer einen Platz braucht. | LTV-008 |
| FA-023 | Ein Sender mit mehreren Quellen spielt die erste; fällt sie aus oder ist ihr Limit voll, die nächste. Er bleibt auf der Ersatzquelle, bis sie ausfällt oder der Empfänger endet; der nächste Start beginnt wieder bei der ersten Quelle. | LTV-012, F-3, R-02 |
| FA-024 | Ein langsamer Zuschauer bremst weder den Empfang noch andere Zuschauer. Fällt sein Lesezeiger aus dem Ring, schliesst der Server die Antwort; das Gerät stellt sofort einen neuen Abruf. Die Diagnose zählt es. | 04 3.3, R-02 |
| FA-025 | Die Verwaltung kann je Quelle «Direkt» einschalten und je Sender übersteuern. Den Direktweg nutzen nur die Apps, nur über TLS und nur Profile ohne Altersgrenze; sonst nimmt das Gerät den Server. Gesperrt ist er für Multicast, für Zugänge mit Limit und für alle Xtream-Quellen. | LTV-003, F-8, S-06 |
| FA-026 | Der Server reicht alle Tonspuren eines Senders durch. | F-1 |
| FA-027 | Ein Empfänger ohne Zuschauer und ohne Warmwunsch endet nach 60 s Nachlauf. | LTV-005 |
| FA-088 | Braucht ein Abruf einen Platz, hält dieselbe Gerätesitzung auf diesem Zugang schon einen Strom und ist kein Platz frei, beendet der Server zuerst den alten Strom dieser Sitzung und verbindet dann. Ein eigener Senderwechsel bekommt nie `409`. | R-03, 04 3.5 |
| FA-089 | Weist der Anbieter eine neue Verbindung ab, wartet der Server die Karenz des Zugangs (Vorgabe 2 s; ohne Abweisung wartet er nicht) und versucht es einmal neu. Das wirksame Limit sinkt nie unter 1 und erst nach drei Abweisungen in zehn Minuten; die nächste erfolgreiche Abfrage des Zugangs setzt es zurück. | R-03, 04 3.5 |
| FA-090 | Jeder Bruch beendet die HTTP-Antwort, und das Gerät stellt sofort einen neuen Abruf: Störung der Quelle, Wechsel auf die Ersatzquelle, neue Fassung der PMT, `EXT-X-DISCONTINUITY` in einer HLS-Kette, Lesezeiger aus dem Ring gefallen. | R-02, 12 2 |
| FA-091 | Zeitbasis im Ring ist die PCR, ersatzweise die PTS des Bildes. Die Ankunftszeit dient nur der Frage, ob Daten ausbleiben. | R-05 |
| FA-092 | Beim kalten Start beginnt der Zuschauer am ersten Vollbild. Passt ein Vollbildabstand auch in 48 MB nicht, hat der Sender kein Startbild: Zuschauer steigen am Kopf ein und warten auf das nächste Vollbild; Diagnose und Assistent zeigen es. | R-12, R-13 (L-5) |
| FA-093 | Die Formate aller Sender prüft der Server im Hintergrund nach (Multicast und Zugänge ohne Limit), sonst beim ersten Empfang. | LTV-017, R-13 (L-6) |
| FA-094 | Beim dritten gleichzeitigen Abruf einer Gerätesitzung schliesst der Server den ältesten, statt abzuweisen. | R-13 (L-7), S-30 |

### 1.3 Senderwechsel

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-028 | Je Zuschauer hält der Server warm: den Sender davor und danach in dessen Liste, einen weiter in Schaltrichtung und den zuletzt gesehenen. | LTV-005 |
| FA-029 | Das Gerät meldet als Warmwunsch: den Sender, auf dem der Fokus in Liste, Schnellliste oder Raster steht (Multicast nach 200 ms, HTTP-Quellen nach 500 ms), und beim Öffnen von Live-TV den zuletzt geschauten Sender. | LTV-005, 05 2.1, R-08 |
| FA-030 | Zum Gerät fliesst immer nur der gewählte Sender; im Gerät läuft kein zweiter dauerhafter Strom und kein zweiter Decoder. Nur im Augenblick des Wechsels überschneiden sich der alte und der neue Abruf. | LTV-004, V-09, F-5, R-11 (A11) |
| FA-031 | Ein Zuschauer verdrängt einen warmen Sender sofort, wenn er dessen Platz oder eine Obergrenze braucht. | LTV-005 |
| FA-032 | Zugänge mit Limit hält der Server nur auf freien Plätzen warm; ein Zuschauer verdrängt einen warmen Sender sofort. Bei Limit 1 ist nie ein Sender warm, jeder Wechsel ist kalt; bei Limit 2 und einem Zuschauer ist ein Sender warm. | LTV-005, R-03, 05 2.2 |
| FA-033 | Je Quelle gibt es den Schalter «Warmhalten», ab Werk ein. | LTV-005 |
| FA-034 | Die Obergrenzen für warme Sender (ab Werk 12), für empfangene Sender insgesamt (ab Werk 32) und für den Arbeitsspeicher aller Ringe und gehaltenen HLS-Segmente (ab Werk 512 MB) sind in der Verwaltung einstellbar. Ist eine erreicht, weicht zuerst ein warmer Sender, dann wird abgewiesen. | F-9, 04 9, R-12 |
| FA-035 | Die Senderleiste erscheint mit dem Tastendruck, vor dem Bild; das alte Bild bleibt abgedunkelt stehen, der alte Ton endet sofort. | F-10, LTV-015 |
| FA-036 | Der Spieler und, bei gleichem Format, der Decoder bleiben über den Wechsel bestehen. Jeder Wechsel ist ein neuer Abruf; eine Reserveverbindung gibt es nicht. Welche Art des Wechsels im Spieler die schnellere ist, misst Stufe 0. | LTV-004, LTV-006, R-10, R-13 (L-1) |
| FA-037 | Beim Durchschalten startet jeder Tastendruck sofort einen Abruf und bricht den vorigen ab; einzige Ausnahme ist FA-038. | LTV-004 |
| FA-038 | **Ausnahme zu LTV-004:** Für kalte Sender eines Zugangs mit Limit wartet das Gerät 300 ms auf einen weiteren Tastendruck, damit beim Durchschalten nicht für jeden Sender eine Verbindung zum Anbieter auf- und abgebaut wird. | B-9, bestätigt mit LTV-023 (R-03, `05` 3) |
| FA-039 | Kanal hoch und runter, Zifferneingabe (Schalten nach 1,2 s oder mit OK) und «letzter Sender» sind in allen drei Geräten bedienbar. | LTV-015, 05 3 |
| FA-040 | Sender, die das Gerät nicht spielen kann, werden beim Durchschalten übersprungen und zählen nicht als Nachbarn. | LTV-017 |
| FA-041 | Das Gerät meldet nach jedem ersten Bild die Zeitmarken t0 bis t4 an den Server. Ob der Sender warm war, merkt der Server selbst zur Zeitmarke. | LTV-019, 05 7, S-26 |
| FA-095 | Warmwünsche für Multicast wirken sofort. Warmwünsche für HTTP-Quellen wirken erst, wenn der Zuschauer 500 ms auf dem Sender oder dem Fokus bleibt. Je Zugang öffnet der Server höchstens zwei neue Verbindungen je Sekunde; weitere Wünsche warten, der neueste zuerst, überholte entfallen. Der Abruf eines Zuschauers wartet nie. | R-08, 04 3.5 |
| FA-096 | Muss ein warmer Empfänger weichen, dann der älteste Wunsch des Zuschauers mit den meisten warmen Sendern. | R-08 |
| FA-097 | Jedes Gerät hält einen Zielvorrat vor der Abspielstelle (Kandidat 1,0 s; die Abnahme von Stufe 1 misst ihn je Gerät und Quellenart). Eine Regelschleife im Gerät hält ihn mit einem Abspieltempo zwischen 0,98 und 1,02 und gleicht so die Abweichung zwischen der Uhr des Senders und der Uhr des Geräts aus. Unterhalb der Obergrenze springt das Gerät nicht; ein grosser Startvorrat baut sich mit Tempo bis 1,02 ab (Befund K-8 aus Stufe 0). Im Live-Betrieb ist der Vorrat auf Zielvorrat plus 15 s begrenzt; darüber stellt das Gerät einen neuen Abruf am Kopf, zählt es als Unterbrechung und meldet es; nicht bei Pause und Zeitversatz (Befund K-26 aus Stufe 0). | R-01, 05 5, 06 1.3; Kein Sprung und Obergrenze: Festlegung des Koordinators (`02` 4.4, Befunde K-8 und K-26 aus Stufe 0) |
| FA-098 | «Live» löst einen neuen Abruf aus und beginnt am dann neuesten Startbild. | 05 5, R-01 |

### 1.4 Pause

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-042 | Beim normalen Schauen speichert weder das Gerät noch der Server den Sender. | LTV-009, V-06 |
| FA-043 | Ab Pause schreibt das Gerät den laufenden Strom in eine Ringdatei: Apps im Zwischenspeicher der App, Browser in OPFS. | LTV-009 |
| FA-044 | Nach der Pause schaut man zeitversetzt weiter, spult im Gespeicherten und springt mit «Live» nach vorn. | LTV-009 |
| FA-045 | Die Ringdatei endet bei 60 Minuten oder beim freien Speicher des Geräts abzüglich Reserve; an der Grenze läuft die Wiedergabe von selbst weiter. | LTV-009 |
| FA-046 | Senderwechsel, Schliessen der App, Abmelden und Profilwechsel löschen die Ringdatei; Reste löscht die App beim nächsten Start. | LTV-009, S-53 |
| FA-047 | Hat der Browser keinen Dateispeicher, bietet er nur eine kurze Pause im Arbeitsspeicher und zeigt das an. | LTV-009 |
| FA-048 | Im Mobilnetz lädt die Pause weiter. Wo das Gerät das Netz erkennt (Apps; im Browser nur Chromium auf Android), zeigt es einmal einen Hinweis. Hotspot und Datensparmodus brauchen keine Behandlung, weil nie vorgeladen wird. | F-5, R-11 (A5) |

### 1.5 Programm

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-049 | Programmdaten kommen aus dem Verweis im Kopf der M3U, aus XMLTV-Adressen, aus einer XMLTV-Datei und von Xtream; bei mehreren Quellen gewinnt nach Rangfolge die erste, die einen Sender kennt. | V-13, LTV-014 |
| FA-050 | Gleiche `tvg-id` wird automatisch zugeordnet; ein eindeutig gleicher Name automatisch und als «nach Name» markiert; alles andere erscheint als Vorschlag. | LTV-014 |
| FA-051 | Ein Zuordnungs-Assistent zeigt nicht zugeordnete Sender mit Vorschlägen; eine Zuordnung von Hand bleibt bei jeder Aktualisierung. | V-13, V-16 |
| FA-052 | Programmdaten werden zweimal täglich und beim Import aktualisiert. | LTV-014 |
| FA-053 | Gespeichert wird von jetzt bis sieben Tage voraus, nur für Sender der Senderliste. | LTV-014 |
| FA-054 | Sendezeiten sind als feste Zeitpunkte gespeichert; Zeitzone und Sommerzeit rechnet das Gerät. | LTV-014 |
| FA-055 | Das Logo kommt aus der M3U, sonst aus den Programmdaten. Der Server holt und verkleinert es ohne FFmpeg; die Geräte laden Logos nur von Slouchcat. | LTV-014, S-43 |
| FA-056 | Ein Sender ohne Programmdaten startet gleich schnell wie einer mit. | V-14 |

### 1.6 Oberfläche für Zuschauer

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-057 | Die Senderliste zeigt Gruppen als Reiter, «Favoriten» je Profil und je Sender Nummer, Logo, Name, «Jetzt» mit Fortschritt und «Danach»; Reihenfolge und Nummern legt die Verwaltung fest. | LTV-015 |
| FA-058 | Das Vollbild bietet Senderleiste, Schnellliste über dem Bild, Pause, Spulen, «Live», Tonspur und Untertitel. | LTV-015 |
| FA-059 | Das Programmraster zeigt Sender mal Zeit für sieben Tage; eine Sendung zeigt Titel, Zeit und Beschreibung; eine laufende Sendung startet den Sender. | LTV-015 |
| FA-060 | Das Gerät wählt die Tonspur nach der Sprache des Profils und merkt die Wahl je Sender im Gerät, nicht im Server. | F-1, R-11 (A1) |
| FA-061 | Die Apps zeigen DVB-Untertitel ab Stufe 1. | F-2 |
| FA-062 | Ein nicht spielbarer Sender ist als «auf diesem Gerät nicht verfügbar» markiert. | LTV-017 |
| FA-063 | Bei einer Störung bleibt das letzte Bild stehen; nach 2 s ohne Bild erscheint ein kleines Ladezeichen, nach 10 s «Sender im Moment nicht erreichbar» mit «Anderen Sender wählen»; technische Meldungen sieht der Zuschauer nicht. | F-3, R-02 |
| FA-064 | Bei vollem Zugang zeigt das Gerät «Alle Plätze belegt» mit den laufenden Sendern zum Mitschauen, ohne Namen von Zuschauern. | LTV-008, S-26 |
| FA-065 | Bei Zugängen mit Limit fragt das Gerät nach 4 Stunden ohne Bedienung «Schaust du noch?» und beendet den Strom nach 60 s ohne Antwort. Die Frage stellt und vollzieht nur das Gerät; der Server schliesst nicht von sich aus. | F-4, R-13 (L-8) |
| FA-066 | Senderliste, Vollbild und Programmraster gibt es in Web, TV-App und Handy-App. Tablets nutzen den Browser oder die Handy-App; eine eigene Fassung für Tablets gibt es nicht. | LTV-002, LTV-015, LTV-020 |
| FA-099 | Ist ein Sender 5 Minuten gestört, beendet der Server den Empfänger; wartende Abrufe enden mit `503 live_source_down`. Das Gerät bleibt bei der Meldung und stellt nicht mehr von selbst neu; ein Tastendruck versucht es wieder. | R-02, 12 2, 10 4.1 |

### 1.7 Verwaltung und Assistent

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-067 | Der Assistent hat vier Schritte: Quelle, Prüfung, Sender, Testbild. Schritt 1 hat ein Feld für Adresse oder Datei; der Server erkennt M3U, Xtream, einzelnen Strom und Multicast selbst. | LTV-016 |
| FA-068 | Schritt 2 prüft von selbst Erreichbarkeit, Protokoll, Zahl der Sender und Gruppen, Formate einer Stichprobe mit Spielbarkeit je Gerät, Programmdaten und Limit und zeigt das Ergebnis in Grün, Gelb mit Lösung und Rot. Ein angenommenes Limit 1 (FA-020) steht in Gelb. | LTV-016, R-08 |
| FA-069 | Schritt 2 lässt Ziele im Heimnetz bestätigen (Multicast-Gruppen, Adressen im Heimnetz), bevor die Prüfung sie anfasst. Schritt 3 lässt Gruppen wählen und Vorschläge zum Zusammenlegen gesammelt bestätigen. Vor der Bestätigung der Ziele ruft der Server kein Ziel im Heimnetz ab, das nur im Inhalt der Liste steht, und tritt keiner solchen Gruppe bei; die Prüfung zeigt sie als «wartet auf Bestätigung». | LTV-016, LTV-012, LTV-010, S-15 |
| FA-070 | Schritt 4 spielt einen Sender der Quelle im Assistenten. | LTV-016 |
| FA-071 | Gespeichert wird erst am Schluss; ein Abbruch hinterlässt keine Quelle und keinen Sender. Das Speichern weist eine Quelle mit gleichem Zugang oder gleicher Adresse ab (`409 live_source_exists`). | LTV-016, R-09 |
| FA-072 | «Erweitert» ist zugeklappt und enthält Limit, Weg, Warmhalten, Kopfzeilen und Programmquellen. | LTV-016, V-15 |
| FA-073 | Fehlt für Multicast das Host-Netz, zeigt der Assistent den einen Befehl dazu. Vor dem Einschalten zeigt er die Netzwerkkarten, auf denen Slouchcat danach erreichbar ist, und warnt bei einer Karte ohne Standard-Route ins Heimnetz. Die Karte für den Empfang findet der Server selbst und verlangt eine Auswahl nur bei Mehrdeutigkeit. | LTV-010, S-51 |
| FA-074 | Eine Multicast-Quelle wird im Hintergrund länger als 5 Minuten geprüft; ein Abriss wird mit Hinweis auf IGMP-Snooping gemeldet. | LTV-010 |
| FA-075 | Die Verwaltung kann Sender zusammenlegen und trennen, Quellen eines Senders ordnen, Nummer und Gruppe setzen und Sender ausblenden. | LTV-012 |
| FA-076 | Die Verwaltung sieht je Sender, auf welchen Geräten er spielt. | LTV-017 |
| FA-077 | Die Diagnose zeigt je Sender Zustand, Quelle, Bitrate, Paketfehler, Zuschauer, belegte Plätze, letzte Fehler, gemessene Zeit bis Bild und das Kennzeichen «kein Startbild»; je Zugang zeigt sie, welche Geräte Plätze halten. Zugangsdaten und Adressen zeigt sie nie. | F-6, F-7, S-05, S-35 |
| FA-078 | Live-TV hat in der Verwaltung einen Hauptschalter, ab Werk aus; ohne ihn gibt es keine Empfänger und keine Seiten für Zuschauer, und die Operationen für Zuschauer antworten 404. | Festlegung des Koordinators (`15` Abschnitt 4), R-09 |
| FA-100 | Der Assistent warnt, wenn die Karte für Multicast zugleich die Karte des Heimnetzes ist: Ohne IGMP-Snooping landet der Verkehr warmer Sender im ganzen Heimnetz. | R-08 |
| FA-101 | Vorschläge zum Zusammenlegen und neue Ziele im Heimnetz, die eine Aktualisierung bringt, bestätigt oder verwirft die Verwaltung bei der Quelle; bis dahin ruht der betroffene Eintrag. | R-09, S-12 |
| FA-102 | Aktualisierung und Bearbeitung einer Quelle laufen nie gleichzeitig. Das Löschen einer Quelle beendet zuerst ihre Empfänger; Zuschauer sehen die Meldung wie bei einem Ausfall. | R-09 |
| FA-103 | Beim Anlegen einer Quelle mit Zugangsdaten sagt der Assistent einmal: Slouchcat teilt den Zugang nur unter den Profilen dieser Installation und nie über das Limit hinaus; ob der Vertrag mit dem Anbieter mehrere Zuschauer erlaubt, verantwortet der Betreiber. | Auftrag B 4.3, `11` Abschnitt 3 |

### 1.8 Rechte

| Nr. | Anforderung | Grundlage |
|---|---|---|
| FA-079 | Je Profil gibt es den Schalter «Live-TV»; Profile mit Altersgrenze starten mit «aus». | LTV-013 |
| FA-080 | Die Verwaltung kann ein Profil auf Sendergruppen beschränken; ohne Angabe sieht es alle Sender. | LTV-013 |
| FA-081 | Das tägliche Schauzeit-Limit des Profils (K-5) gilt für Live-TV: Live-Minuten zählen darauf. Ist es erreicht, schliesst der Server den Strom bei der nächsten Prüfung im Minutentakt; neue Abrufe bekommen die bestehende Antwort `403 watch_limit_reached`. Die Grenze für gleichzeitige Streams gilt nicht. Eine erlaubte Tageszeit kennt das Produkt nicht. | LTV-013 (Wortlaut berichtigt, B-4, bestätigt mit LTV-023), R-15, S-25 |
| FA-082 | Ein nicht erlaubter Sender existiert für das Profil nicht: Liste, Programm, Strom und Warmwunsch antworten mit 404. 404 wird vor `409` geprüft. | LTV-013, S-21 |
| FA-083 | Quellen, Sender, Programmquellen und Diagnose sind nur für Administratoren erreichbar. | LTV-013 |
| FA-104 | Kein Profil sieht, was andere Profile schauen: Es gibt keine Operation «laufende Sender», und die Antwort auf einen Abruf verrät nicht, ob ein Sender warm war. | S-26 |

## 2. Nichtfunktionale Anforderungen

### 2.1 Geschwindigkeit

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-001 | Warmer Sender im Heimnetz: Bild nach 0,3 s im Median, 95 % unter 0,5 s, an allen drei Geräten (vorläufig). | LTV-019, LTV-002 |
| NA-002 | Der Ton folgt dem ersten Bild nach höchstens 0,2 s (vorläufig). Ausnahme: kalter Start mit WASM-Ton im Browser, dort höchstens 1,1 s (vorläufig; Festlegung des Koordinators, Fassung 3, Befund K-22 aus Stufe 0, bei der Abnahme von Stufe 1 an echten Geräten zu messen; `06` Abschnitt 3.1). | LTV-019; Ausnahme: Festlegung des Koordinators (`02` 4.4) |
| NA-003 | Kalter Sender: höchstens 0,3 s langsamer als VLC am selben Sender und Gerät (vorläufig). An Zugängen mit Limit heisst das Ziel «VLC plus gemessene Karenz des Anbieters». | LTV-019, V-18, R-03 |
| NA-004 | Der Abruf eines Stroms ist ein einziges `GET`; er schreibt nie in die Datenbank und liest höchstens einmal. Den zuletzt gesehenen Sender schreibt der Server im Minutentakt und am Ende eines Stroms. | 04 1, 04 6, R-09 |
| NA-005 | Der Import von 10 000 Einträgen dauert unter 5 s (Schätzung; der alte Bau mass 0,6 s). Gemessen wird mit einem Go-Benchmark an einer erzeugten Liste, in der CI. | V-15, R-11 (B4) |
| NA-029 | Die Senderleiste steht höchstens 50 ms nach dem Tastendruck (Schätzung). | Festlegung des Koordinators (F-10, `14` 1.1) |
| NA-030 | Bei einem warmen Sender vergehen im Server vom Abruf bis zum ersten gesendeten Byte höchstens 10 ms (Schätzung). | Festlegung des Koordinators (`14` 1.1) |

### 2.2 Stabilität

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-006 | Vier Stunden Wiedergabe an einer stabilen Quelle ohne Unterbruch, an allen drei Geräten (vorläufig). | LTV-019 |
| NA-007 | Nach einem Abriss der Quelle steht das Bild innert 3 s wieder, sobald die Quelle liefert (vorläufig). | LTV-019, F-3 |
| NA-008 | Bei einer Störung und bei jedem anderen Bruch schliesst der Server die Antworten der Zuschauer; die Geräte stellen sofort einen neuen Abruf, den der Server offen hält, bis wieder ein Vollbild im Ring steht. Der Strom setzt dann mit PAT, PMT und Schub neu ein. Nach einem Bruch ohne neuen Inhalt (langsamer Zuschauer) ist der neue Abruf ein warmer Start; nach neuem Inhalt (neue PMT, Wechsel der Quelle, Ersatzquelle) wartet er auf das nächste Vollbild (Befund K-1 aus Stufe 0). Nach einem Neustart des Servers verbinden die Geräte von selbst neu. | 04 4, 04 8, R-02, LTV-024 |
| NA-009 | Kein Spieler hängt: Nach 15 s ohne ein Byte auf einem Abruf bricht ein Wächter im Gerät ihn ab und stellt ihn neu, auch wenn der Server den Abruf nur offen hält. Als Daten zählen Pakete der PIDs des Programms; Leerpakete der Quelle zählen nicht, und der Server sendet keine eigenen. | F-3, R-02 |
| NA-010 | Warmhalten und Senderwechsel stören keinen laufenden Strom: kein Bildfehler und kein Tonaussetzer beim Zuschauer eines anderen Senders. | Auftrag B 5, 05 6 |
| NA-031 | Über vier Stunden läuft der Vorrat im Gerät nicht leer und der Abstand zu Live wächst nicht: Die Regelschleife hält den Vorrat beim Zielvorrat (vorläufig; Stufe 0 misst die Abweichung der Uhren je Gerät). | R-01, LTV-019 |

### 2.3 Ressourcen

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-011 | Im Weg des Stroms schreibt Live-TV keine Datei auf die Platte des Servers. Die genannten Ausnahmen liegen ausserhalb dieses Wegs: Katalog in der Datenbank, Programmdaten in `live-epg.db`, Logos im Zwischenspeicher, eine hochgeladene M3U-Datei und die Zwischendatei beim Lesen von XMLTV. | 04 9, V-06, R-11 (A6) |
| NA-012 | Je empfangenem Sender in der Regel höchstens 16 MB Arbeitsspeicher für den Ring, im Ausnahmefall bis 48 MB; alle Ringe und gehaltenen HLS-Segmente zusammen höchstens 512 MB ab Werk. Mit 12 warmen und 6 laufenden Sendern unter 300 MB (Schätzung); dafür beginnt jeder Ring mit einem Block von 4 MB statt mit seiner vollen Grösse (Befund K-5 aus Stufe 0, `04` Abschnitt 3.2). | F-9, 04 9, R-12; erster Block 4 MB: Festlegung des Koordinators (`02` 4.4) |
| NA-013 | Die CPU-Last je empfangenem Sender liegt unter 2 % eines Kerns (Schätzung, Festlegung des Koordinators). | Auftrag B 14 |
| NA-014 | Ohne Zuschauer und ohne Warmwunsch empfängt der Server nach 60 s nichts mehr: kein Verkehr, keine CPU, kein belegter Platz. Das ist auch die Aussage zum Energieverbrauch; eine eigene Messung dazu gibt es nicht. | LTV-005, Auftrag B 14 |

### 2.4 Sicherheit

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-015 | Zugangsdaten und Adressen von Quellen liegen verschlüsselt (`secrets`), die ganze Adresse und auch die Adresse eines Logos. | V-19, F-7, S-01 |
| NA-016 | Kein Log enthält Zugangsdaten, Adressen von Quellen oder Antworten von Quellen. Die Schwärzung greift auch in Werten, gleich unter welchem Schlüssel (Benutzerteil, Abfrageteile, Xtream-Pfade); die Schlüsselnamen stehen in der Schwärzungsliste und im Test. | V-19, F-13, Regel 10, S-03, S-04 |
| NA-017 | Ein Gerät nennt dem Server nie eine Adresse, nur die Kennung eines Senders. | F-7, V-19 |
| NA-018 | Keine Adresse des Stroms trägt ein Geheimnis: Angemeldet wird über Bearer-Token im Kopf oder Sitzungs-Cookie. | 04 6 |
| NA-019 | Der Server verbindet zu privaten Adressen und Multicast-Gruppen nur, wenn die Verwaltung genau diese Ziele im Assistenten bestätigt hat: Multicast als Präfixe von höchstens `/24`, HTTP im Heimnetz als einzelne Adresse mit einzelnem Port. Eine Freigabe gilt nur für ihre Quelle und ihr Protokoll; jede Weiterleitung wird neu geprüft. | V-19, LTV-010, F-7, S-12, S-13 |
| NA-020 | M3U, Programmdaten, Antworten von Xtream, Logos und HLS (Liste, Segment, Zieldauer, Varianten) haben Grössenschranken, auch nach dem Entpacken. | F-7, S-40 bis S-46 |
| NA-021 | Beim Einschalten von «Direkt» bestätigt die Verwaltung: Adresse und Zugangsdaten gehen an die Apps; Ausschalten widerruft nichts, die Zugangsdaten müssen dann beim Anbieter gewechselt werden. Der Hinweis steht beim Schalter «Direkt» unter «Erweitert». | 04 7, S-06 |
| NA-022 | Jede Stelle, die nach aussen verbindet, steht in `sandboxguard/sites.txt`. Im Testbetrieb sind Empfänger, Warmhalten, Stichprobe und Testbild für Quellen mit Zugangsdaten oder Limit gesperrt (409 `sandbox`); nur der Schalter der Umgebung `SLOUCHCAT_SANDBOX_LIVE=receive` öffnet den Empfang für eine Vorführung auf dev oder die Abnahme eines Kandidaten auf test. | Regel 13, S-50 (B-5, bestätigt mit LTV-023) |
| NA-032 | Alle Antworten von Live-TV tragen feste Medientypen, nie den Typ der Quelle, dazu `nosniff`; Strom, HLS und Schlüssel dazu `Content-Security-Policy: sandbox` und `Cache-Control: no-store`. | S-17 |
| NA-033 | Durchgereichte HLS-Listen entstehen neu aus einer festen Liste erlaubter Tags; enthält die Ausgabe eine fremde Adresse, antwortet der Server 502. | S-16 |
| NA-034 | Jeder Abruf nach aussen folgt höchstens fünf Weiterleitungen, sendet keinen `Referer`, gibt eigene Kopfzeilen nur an denselben Host und weist eine Herabstufung von HTTPS auf HTTP ab. Aus Listen übernimmt der Server nur `User-Agent`, `Referer` und `Origin`. | S-10, S-18 |
| NA-035 | Strom, HLS und Warmwunsch verlangen bei Cookie-Sitzungen den Kopf des bestehenden CSRF-Schutzes oder `Sec-Fetch-Site: same-origin`. | S-23 |
| NA-036 | Jeder Schreibvorgang an einen Zuschauer hat eine Frist von 10 s; der Server prüft laufende Ströme jede Minute gegen Sitzung, Recht und Schauzeit und schliesst sie. | S-24, S-25 |
| NA-037 | Im Host-Netz lauscht der Server nicht auf allen Karten: mit HTTPS-Profil nur auf `127.0.0.1`, sonst auf der Adresse der Heimnetz-Karte. In der unsicheren Kombination (Host-Netz, vertraute Proxys gesetzt, keine Loopback-Adresse) startet er nicht. HTTPS-Profil und Updater bleiben im Host-Netz erhalten. | S-51, R-07 |
| NA-038 | Der FFmpeg-Tondecoder der Apps und der WASM-Tondecoder des Browsers sind mit Fassung und SHA-256 im Repo festgehalten, enthalten nur die nötigen Decoder und werden aus der Quelle gebaut; eine Sicherheitskorrektur erscheint innert 14 Tagen. | S-60, S-61 |
| NA-039 | Multicast mit bekanntem Absender nutzt den Beitritt mit Absender; sonst nimmt der Empfänger einer Gruppe nur Pakete des ersten gesehenen Absenders an. | S-19 |

### 2.5 Bau und Betrieb

| Nr. | Anforderung | Grundlage |
|---|---|---|
| NA-023 | Die Tabellen `live_*` lesen und schreiben nur Pakete unter `internal/live` (`depguard`). | F-13 |
| NA-024 | Jede Operation trägt `x-visibility`, die der Zuschauer dazu `x-clients`, und hat einen Eintrag im Vertragstest. | Regel 7 |
| NA-025 | Jede neue Seite hat ihren Playwright-Tastaturtest, ihren Oberflächentest in der Handy-App und ihren Steuerkreuz-Test in der TV-App. | Regel 8, Konzept 26 |
| NA-026 | Texte stehen in `de` und `en`, Farben kommen aus Tokens. | Regel 9 |
| NA-027 | Neue Operationen der Apps kommen dazu; keine bestehende ändert sich. | `VERTRAEGLICHKEIT.md` |
| NA-028 | Die Umschaltzeit wird in der CI mit künstlicher Quelle gemessen; die Werte der echten Geräte stehen in `docs/perf`. | LTV-019 |
| NA-040 | Der TS-Erzeuger der Tests liefert Fälle für: aufgeteilte Startcodes, grosse SEI vor dem Bild, offene Gruppe, verschlüsselte Pakete, Überlauf der Zeitstempel, Verlust der Synchronisation. | R-04, R-13 (L-3, L-4) |
| NA-041 | Stufe 0 prüft jede Annahme der einen Liste in `14` Abschnitt 3.2; `06` und `13` führen keine eigene Liste. Seit LTV-024 ist Stufe 0 geschlossen; was sie nicht gemessen hat, prüft die Abnahme von Stufe 1 (`14` Abschnitt 6, AK-1-23 bis AK-1-34). | R-06, LTV-024 |
| NA-042 | `live-epg.db` hat ein festes Schema ohne Migrationen; das ist eine Ausnahme von Regel 5 und steht im ADR. | R-13 (L-9) |
| NA-043 | Live-TV von unterwegs läuft über einen eigenen Namen ohne den Proxy eines Inhaltsverteilers, als Regel (Befund K-15 aus Stufe 0: dessen Bedingungen erlauben Videoverkehr nicht). Anleitung und Assistent nennen die Folgen: sichtbare Adresse des Anschlusses, eigenes Zertifikat, Eintrag im eigenen DNS ohne NAT-Loopback (`07` Abschnitt 7, `11` S-54). | R-13 (L-13), LTV-024 |

## 3. Bewusst nicht dabei

| Nicht dabei | Grundlage |
|---|---|
| Aufnahme, Videorecorder, serverseitiger Zeitversatz | V-08, V-06 |
| VPN, Netzpfad je Quelle, Proxy | LTV-011 |
| Umwandlung von Bild oder Ton im Server (erste Fassung) | LTV-017, LTV-007 |
| Vorladen von Nachbarsendern im Gerät | LTV-004 |
| Erkennung von Mobilnetz, Hotspot oder Datensparmodus als Bedingung für irgendein Verhalten; nur der Hinweis bei der Pause nutzt sie, wo es sie gibt | F-5, R-11 (A5) |
| Dauersender («Immer bereit») | LTV-005 |
| Zurückspulen ohne vorherige Pause | LTV-009 |
| Suche im Programm, Erinnerungen, Bild-in-Bild | LTV-015 |
| Rangfolge der Profile, Verdrängen von Zuschauern, Grenze je Konto | LTV-008, LTV-013, S-35 |
| Sehen, was andere Profile schauen | S-26 |
| Altersfreigabe je Sender; erlaubte Tageszeit je Profil | LTV-013, R-15 |
| Automatik für den Weg; Einstellung je Gerät oder Netz | LTV-003 |
| Anpassung der Bitrate an schwankende Bandbreite | LTV-001 |
| Fire TV, iOS-App, eigene Fassung für Tablets | LTV-020 |
| RTSP, SRT, RTMP | F-12 |
| Ströme mit mehreren Programmen, Pakete zu 192 oder 204 Byte, verschlüsselte Ströme, HLS mit Kopierschutz | Festlegung des Koordinators (R-13, R-04) |
| Programmdaten aus dem Sendesignal (EIT) | LTV-014 |
| Catch-up, Archive, Xtream-VOD und -Serien | Auftrag B 21 («wenige Funktionen»), Festlegung des Koordinators |
| libVLC, WebCodecs-Kette, eigener Empfänger-Container, macvlan | LTV-006, LTV-007, LTV-010 |
