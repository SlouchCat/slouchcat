# Umsetzung der drei Prüfungen in Fassung 2

**Datum:** 5. Dezember 2026. **Art:** Beschlüsse des Koordinators zu den Befunden aus
`pruefung-1-architektur.md` (3 kritisch, 9 gewichtig, 18 klein), `pruefung-2-sicherheit.md` (2 hoch,
12 mittel, 9 niedrig) und `pruefung-3-vollstaendigkeit.md` (19 Widersprüche, 10 Lücken, 6 Verweise).
Alle Befunde sind angenommen, ausser wo «abweichend» steht. Die Beschlüsse sind Festlegungen des
Koordinators; was Marcos Entscheide berührt, steht in `02-entscheide.md` Abschnitt 4. Marco hat diese Punkte (B-1 bis
B-23) am 5. Dezember 2026 gesammelt bestätigt (LTV-023).

Kein Entscheid LTV-001 bis LTV-022 wird aufgehoben. Zwei werden im Wortlaut berichtigt (LTV-013 Schauzeit,
F-3 Mechanik), einer bekommt eine Ausnahme (LTV-004, 300 ms).

## R-01 Vorrat und Abspieltempo (Architektur K-1)

- Jedes Gerät hält einen **Zielvorrat** an Bild und Ton vor der Abspielstelle. Kandidat 1,0 s; Stufe 0 misst
  ihn je Gerät und Quellenart.
- Das **Startbild** bleibt das neueste Vollbild, das mindestens 500 ms hinter dem Kopf liegt, gemessen in
  Medienzeit (PCR), nicht in Ankunftszeit. Das erste Bild kommt so früh wie bisher.
- Danach hält eine **Regelschleife im Gerät** den Vorrat beim Zielvorrat: Abspieltempo zwischen 0,98 und
  1,02 nach dem Füllstand. Sie füllt einen zu kleinen Vorrat auf, baut einen zu grossen ab (kleinerer
  Abstand zu Live) und gleicht die Abweichung zwischen der Uhr des Senders und der Uhr des Geräts aus.
- Das ersetzt den Satz «Aufholen durch schnelleres Abspielen ist nicht vorgesehen» (`05` 5). «Live» bleibt
  ein neuer Abruf.
- `13` 1.3 wird berichtigt: Weder Media3 noch das `video`-Element takten nach der PCR; das leistet die
  Regelschleife.
- Stufe 0 bekommt einen Dauerlauf von vier Stunden je Gerät mit gemessener Abweichung der Uhren.

## R-02 Bruchregel und Störung (Architektur K-2, G-9; Vollständigkeit A3, A10)

**Jeder Bruch beendet die HTTP-Antwort. Das Gerät stellt sofort einen neuen Abruf und bekommt einen warmen
Start.** Der Server schreibt kein Paket um, setzt kein `discontinuity_indicator` und sendet keine Leerpakete.
«Unverändert durchreichen» bleibt wörtlich wahr.

Brüche sind: Störung der Quelle, Wechsel auf die Ersatzquelle, neue Fassung der PMT, `EXT-X-DISCONTINUITY`
in einer HLS-Kette, ein Zuschauer, dessen Lesezeiger aus dem Ring fällt.

Als Daten zählen TS-Pakete der PIDs des Programms. Leerpakete der Quelle (PID `0x1FFF`) zählen nicht.

| Zeit seit dem letzten Nutzpaket | Server | Gerät |
|---|---|---|
| 0 bis 2 s | wartet | spielt seinen Vorrat, dann steht das Bild |
| 2 s | Sender `gestört`. Schliesst die Antworten aller Zuschauer des Senders. Verbindet die Quelle neu: sofort, dann nach 1, 2 und 5 s, danach alle 5 s | Antwort zu Ende: sofort neuer Abruf. Das letzte Bild bleibt stehen (F-10); nach 2 s ohne Bild ein kleines Ladezeichen |
| solange `gestört` | hält den neuen Abruf offen, wie bei einem kalten Start, und sendet erst, wenn wieder ein Vollbild im Ring steht | wartet |
| 3 s | wechselt auf die nächste Quelle des Senders, falls vorhanden | |
| Daten wieder da | PAT, PMT, Schub ab Startbild an alle wartenden Abrufe | zeigt das Bild; keine Meldung |
| 10 s ohne Bild | versucht weiter | Meldung «Sender im Moment nicht erreichbar», mit «Anderen Sender wählen» |
| 15 s ohne ein Byte auf einem Abruf | | Wächter bricht den Abruf ab und stellt ihn neu; der Spieler hängt nie |
| 5 min `gestört` | beendet den Empfänger; wartende Abrufe enden mit `503 live_source_down` | bleibt bei der Meldung und stellt nicht mehr von selbst neu; ein Tastendruck versucht es wieder |

- Ein gestörter Sender ohne wartenden Abruf endet nach dem Nachlauf von 60 s.
- Scheitert ein Abruf an Netz oder Server, stellt das Gerät ihn neu: sofort, nach 1, 2, 5 s, dann alle 5 s.
- Langsamer Zuschauer: Der Server schliesst die Antwort, statt den Zeiger zu versetzen. Das Gerät stellt neu.
  Die Diagnose zählt es.
- Ersatzquelle: Der Sender bleibt auf ihr, bis sie ausfällt oder der Empfänger endet. Der nächste Start
  beginnt wieder bei der ersten Quelle. Die erste Quelle wird nicht nebenher weiter versucht (Platz).
- Alle Versprechen aus F-3 bleiben: letztes Bild steht, Server verbindet neu, Ersatzquelle nach 3 s, Meldung
  nach 10 s, Wächter nach 15 s.

## R-03 Zugang, Platz und Wechsel bei Limit (Architektur K-3)

- Der Platzzähler hängt am **Zugang**: Host und Benutzer (`live_sources.account_key`). Zwei Quellen mit
  demselben Zugang teilen einen Zähler. Eine M3U-Adresse der Form `get.php?username=…` erkennt der Assistent
  als Xtream.
- **Übergabe:** Braucht ein Abruf einen Platz, hält dieselbe Gerätesitzung auf diesem Zugang schon einen
  Strom und ist kein Platz frei, beendet der Server zuerst den alten Strom dieser Sitzung (und dessen
  Empfänger, falls niemand sonst zuschaut) und verbindet dann. Kein `409` gegen den eigenen Wechsel.
- **Karenz:** Vorgabe 0 s. Weist der Anbieter die neue Verbindung ab, wartet der Server die Karenz des
  Zugangs (Vorgabe 2 s; Stufe 0 misst sie je Anbieter) und versucht es einmal neu.
- Das wirksame Limit sinkt nie unter 1 und nicht bei einer einzelnen Abweisung, sondern erst nach drei
  Abweisungen in zehn Minuten; die nächste erfolgreiche Abfrage von `user_info` setzt es zurück.
- **Warm bei Limit:** warm nur auf freien Plätzen; ein Zuschauer verdrängt einen warmen Sender sofort
  (LTV-005 im Wortlaut). Die Zusatzregel «ein Platz bleibt immer frei» entfällt. Folge, offen gesagt: Bei
  Limit 1 ist nie ein Sender warm, jeder Wechsel ist kalt. Das Ziel für kalte Wechsel an Zugängen mit Limit
  heisst «VLC plus gemessene Karenz».
- Bleibt (Ausnahme zu LTV-004): Bei **kalten Sendern eines Zugangs mit Limit** wartet das Gerät 300 ms auf
  einen weiteren Tastendruck, damit beim Durchschalten nicht für jeden Sender eine Verbindung zum Anbieter
  auf- und abgebaut wird.

## R-04 Vollbild-Erkennung (Architektur G-1)

1. `random_access_indicator` zählt nur auf der PID des Bildes.
2. Die Suche nach dem Bildanfang geht über Paket- und PES-Grenzen (Startcode auf zwei Pakete verteilt, AUD,
   SPS, PPS und SEI vor dem Bild) und geht dann auf das Paket mit `payload_unit_start_indicator` zurück.
3. Vollbilder ohne geschlossene Gruppe (SEI «recovery point», HEVC CRA, MPEG-2 ohne `closed_gop`): Media3
   läuft mit `FLAG_ALLOW_NON_IDR_KEYFRAMES`; der Umpacker im Browser verwirft die Bilder, die auf Bilder vor
   dem Start verweisen.
4. Verschlüsselte Ströme (`transport_scrambling_control` ungleich 0 oder CA-Deskriptor in der PMT) gelten als
   nicht unterstützt; der Assistent meldet es.

Der TS-Erzeuger der Tests bekommt Fälle für jeden der vier Punkte und für den Überlauf der Zeitstempel.

## R-05 Zeitbasis und HLS-Kette (Architektur G-2)

Zeitbasis im Ring ist die PCR (ersatzweise die PTS des Bildes). Die Ankunftszeit dient nur der Frage «bleiben
Daten aus». Die HLS-Kette beginnt zwei Segmente vor dem Ende der Liste; der Schub ist entsprechend grösser.

## R-06 Eine Liste der Annahmen für Stufe 0 (Architektur G-3)

Es gibt genau eine Liste: `14` Abschnitt 3.2. `06` 6 und `13` 5 verweisen darauf. AK-0-4 bindet die ganze
Liste. Neu darin:

- Dauerlauf vier Stunden je Gerät mit Regelschleife (R-01)
- Neustart nach einem Bruch an allen drei Geräten, Zeit bis zum Bild (R-02)
- Decoder behalten: `setMediaSource` gegen Übergang in der Wiedergabeliste (R-10)
- Wechsel im Browser: dieselbe `SourceBuffer` gegen neue `MediaSource` (R-10)
- HTTP/2 gegen eigene Verbindung je Abruf beim schnellen Durchschalten
- Host-Netz-Zusatz mit Caddy und Updater auf dev (R-07)
- Verhalten des Anbieters bei schnellem Auf- und Abbau, Karenz je Anbieter (R-03, R-08)
- ob `player_api.php` und `xmltv.php` als Verbindung zählen
- MP2 über MSE (`mp4a.6B`), AC-3 über MSE in Safari und Edge, `ManagedMediaSource` und installierte PWA,
  OPFS ohne HTTPS, Last des Servers, Lizenzpflichten
- Pufferung und Bedingungen eines vorgeschalteten Inhaltsverteilers (R-14)

## R-07 Host-Netz (Architektur G-4, Sicherheit H-1)

Wie `11` S-51. Dazu: Der Updater-Begleiter veröffentlicht seinen Port im Zusatz auf `127.0.0.1`, und der
Zusatz setzt `SLOUCHCAT_UPDATER_URL` darauf. Damit bleiben HTTPS-Profil, OPFS und Updater im Host-Netz
erhalten. Stufe 0 probiert den Zusatz auf dev aus.

## R-08 Warmhalten ohne Sturm (Architektur G-5)

- Multicast: Warmwünsche wirken sofort (Fokus nach 200 ms).
- HTTP-Quellen: Warmwünsche wirken erst, wenn der Zuschauer 500 ms auf dem Sender oder dem Fokus bleibt.
- Je Zugang höchstens zwei neue Verbindungen je Sekunde; weitere Wünsche warten, der neueste zuerst,
  überholte entfallen.
- Die Obergrenze warmer Sender wird gerecht geteilt: Muss ein warmer Empfänger weichen, dann der älteste
  Wunsch des Zuschauers mit den meisten warmen Sendern.
- Trägt eine Adresse Zugangsdaten und lässt sich kein Limit lesen, nimmt der Server **Limit 1** an, bis die
  Verwaltung es einträgt. Die Prüfung im Assistenten zeigt das in Gelb.
- Der Assistent warnt, wenn die Karte für Multicast zugleich die Karte des Heimnetzes ist: Ohne
  IGMP-Snooping landet der Verkehr warmer Sender im ganzen Heimnetz.
- «Warmhalten» bleibt je Quelle ab Werk ein (LTV-005).

## R-09 Datenmodell (Architektur G-7; Sicherheit M-3, M-6, M-11)

- Neu: `live_source_groups` (gewählte Gruppen je Quelle, F-11); `live_sources.account_key` und
  `grace_ms`; `live_entries.merge_state` (`none`, `suggested`, `rejected`) für Vorschläge zum Zusammenlegen
  aus der Aktualisierung; `live_entries.logo_url_enc` statt `logo_url`; `live_allowed_targets` mit `proto`,
  einer Zeile je Ziel und `confirmed_at` leer für «wartet auf Bestätigung».
- Entfällt: `live_profile_state.audio_prefs` und `PUT /live/channels/{id}/audio` (Tonspur merkt das Gerät,
  A1); `GET /live/running`; der Kopf `X-Live-Warm`.
- Neue Operationen: Vorschläge zum Zusammenlegen bestätigen oder ablehnen; neue Ziele einer Quelle
  bestätigen.
- `last_channel_id` schreibt der Server im Minutentakt der Prüfung und am Ende eines Stroms, nie im Abruf.
- Wettläufe: eine Sperre je Quelle für Aktualisierung und Bearbeitung; Löschen einer Quelle beendet zuerst
  ihre Empfänger (Zuschauer sehen die Meldung wie bei einem Ausfall); `commit` weist eine Quelle mit
  gleichem Zugang oder gleicher Adresse ab (`409 live_source_exists`).
- Hauptschalter aus: `404`, nicht `503` (A2).

## R-10 Wechsel im Spieler (Architektur G-8)

- Apps: Ob der Decoder mit `setMediaSource` bleibt oder nur über einen Übergang in der Wiedergabeliste,
  misst Stufe 0. Die schnellere Variante wird Regel in `06`.
- Browser: eine `MediaSource` je Besuch von Live-TV. Der Wechsel leert die `SourceBuffer` und setzt neu auf
  (`abort`, `remove`, `changeType` bei anderem Codec); Stufe 0 misst das gegen eine neue `MediaSource`. Das
  alte Bild bleibt stehen, indem das letzte Bild in ein `canvas` über dem Video kopiert wird (F-10).

## R-11 Widersprüche aus Prüfung 3

| Befund | Beschluss |
|---|---|
| A1 | Tonspur-Merker im Gerät; Spalte und Operation entfallen |
| A2 | Hauptschalter aus: 404 |
| A3, A10 | R-02 |
| A4 | 300 ms bleibt als Ausnahme (R-03); B-9, bestätigt mit LTV-023 |
| A5 | Der Hinweis «Pause lädt im Mobilnetz weiter» erscheint nur, wo das Gerät das Netz erkennt (Apps; Browser nur Chromium auf Android). Das Sparen im Raster entfällt. Hotspot und Datensparmodus brauchen keine Behandlung, weil nie vorgeladen wird |
| A6 | «Keine Datei» gilt für den Weg des Stroms. Ausnahmen, die genannt werden: Logos im Zwischenspeicher, `live-epg.db`, abgelegte M3U-Datei, Zwischendatei beim Lesen von XMLTV |
| A7 | FA-007 gilt für Quellen mit Adresse |
| A8 | AK-1-8: 3 s bis zum Wechsel plus Start der Ersatzquelle, zusammen höchstens 5 s |
| A9 | 10 Wechsel in Stufe 0, 30 bei der Abnahme: beide Zahlen bleiben, der Unterschied wird benannt |
| A11 | FA-030: «kein zweiter dauerhafter Strom» |
| A12 | AC-3 über MSE, wo der Browser es kann, ist ein Zusatz zu LTV-007; als Festlegung markiert |
| A13 | höchstens vier Kandidaten |
| A14 | Zahl der Operationen neu zählen und in gleicher Einheit mit dem alten Bau vergleichen |
| A15 | `15` 5 nennt drei ADR: Live-TV, FFmpeg-Tondecoder, WASM-Tondecoder; dazu den Nachtrag zu ADR 0004 |
| A16 | Stufe 4: «kurze Pause im Puffer» für durchgereichtes HLS |
| A17 | fünf Wünsche sind Zeilen der Tabelle; höchstens sechs Sender |
| A18 | «vier Fehlermeldungen»; die übrigen Texte sind Hinweise |
| A19 | Höchstwert des Speichers nennen (R-12) |
| B1, L-2 | R-12 |
| B2 | `10` ordnet jede Tabelle einer Stufe zu |
| B3 | Vor Stufe 4 meldet der Assistent nicht kettbare HLS-Quellen als «noch nicht unterstützt»; ihre Sender sind auf allen Geräten nicht verfügbar |
| B4 | Ziele ohne Anforderung bekommen eine Nummer in `03` oder entfallen; NA-005 bekommt ein Messverfahren |
| B5 | `04` 3 nennt die Pakete `live/guard`, `live/draft`, `live/iface`, `live/logo`; der Warmhalter liegt in `live/hub` |
| B7 | `15` bekommt einen Abschnitt «Was Fire TV und eine iOS-App später bräuchten» |
| B8 | Nutzungsbedingungen in `11` 3; Energie und schwankende Bandbreite in `12`; Hotspot in `06` |
| B9 | Sequenzdiagramme: Beitritt zu geteiltem Empfang (`04`), kalter Start (`05` Abschnitt 4), Störung mit Ersatzquelle (`12`), voller Zugang (`04`), Assistent (`09`) |
| B10 | Senderlisten: Job `live.sources.refresh`, täglich zwischen 03:30 und 04:30 Ortszeit des Servers |
| C1 bis C6 | Verweise berichtigt; `02` bekommt Abschnitt 4 |

## R-12 Ring und Speicher (Vollständigkeit B1; Architektur L-2)

- Der Ring ist ein fester Block je Sender, vorab belegt, keine Stücke je Paket.
- Grösse: zwei Vollbildabstände, mindestens 3 s, ab Werk höchstens 16 MB (F-9). Passt ein Vollbildabstand
  plus 500 ms nicht in 16 MB, wächst der Ring dieses Senders bis höchstens 48 MB.
- Passt er auch dann nicht, hat der Sender **kein Startbild**: Zuschauer steigen am Kopf ein und warten auf
  das nächste Vollbild, wie bei einem kalten Start. Die Diagnose und der Assistent zeigen es.
- Alle Ringe und gehaltenen HLS-Segmente zusammen: höchstens 512 MB ab Werk. Ist die Grenze erreicht, weicht
  zuerst ein warmer Sender, dann wird abgewiesen.

## R-13 Kleine Befunde der Architekturprüfung

| Befund | Beschluss |
|---|---|
| L-1 | Keine Reserveverbindung. Jeder Wechsel ist ein neuer Abruf; ob über HTTP/2 auf derselben Verbindung oder über eine eigene, entscheidet Stufe 0 |
| L-3 | Nur Ströme mit einem Programm und Paketen zu 188 Byte. Mehrere Programme in einem Strom und Pakete zu 192 oder 204 Byte meldet der Assistent als nicht unterstützt. Verliert der Leser die Synchronisation, sucht er sie neu (drei Sync-Bytes im Abstand von 188) und zählt einen Fehler |
| L-4 | Überlauf der Zeitstempel als Fall im TS-Erzeuger und im Browser-Test |
| L-5 | Kalter Start: erstes Vollbild, ohne die 500-ms-Regel |
| L-6 | Formate aller Sender prüft der Server im Hintergrund nach (Multicast und Zugänge ohne Limit), sonst beim ersten Empfang |
| L-7 | Beim dritten gleichzeitigen Abruf einer Sitzung schliesst der Server den ältesten |
| L-8 | abweichend: «Schaust du noch?» stellt und vollzieht nur das Gerät; der Server schliesst nicht selbst nach 4 h 5 min. Keine neue Operation |
| L-9 | `live-epg.db` ohne Migrationen ist eine Ausnahme von Regel 5; sie steht im ADR |
| L-10 | Zahlen berichtigt |
| L-11 | wie A5 |
| L-13 | Läuft der Zugriff von aussen über den Proxy eines Inhaltsverteilers, gelten dessen Bedingungen für Videoverkehr und dessen Pufferung. Stufe 0 prüft es; sonst bekommt Live-TV einen eigenen Namen ohne Proxy |
| L-14 | Xtream: `allowed_output_formats` wird gelesen; ohne `ts` nimmt der Server HLS oder meldet es |
| L-15 | R-02 |
| L-18 | Die Regel für umbenannte Einträge wird ein Vorschlag zum Zusammenlegen, den die Verwaltung bestätigt; nichts geschieht von selbst |

## R-14 Sicherheit

Alle 23 Befunde stehen in `11` Fassung 2 (S-01 bis S-61). Die anderen Papiere werden angeglichen: `04` 3.4,
6, 7; `05` 7; `06` 4.2; `07` 2, 6.1, 6.3, 9; `08` 3, 4, 8; `09` 2.1, 2.2; `10` 2, 4.

## R-15 Schauzeit statt Tageszeit (Sicherheit M-8)

Das Produkt kennt ein tägliches Schauzeit-Limit je Profil (K-5), keine erlaubte Tageszeit. Die Frage LTV-013
nannte fälschlich die Tageszeit. In allen Papieren heisst es neu: Das tägliche Schauzeit-Limit gilt, und
Live-Minuten zählen darauf (`11` S-25). Antwort bei erreichtem Limit: die bestehende
`403 watch_limit_reached`.

## R-16 Gegenprüfung von Fassung 2 (Prüfung 5)

Eine unabhängige Gegenprüfung hat Fassung 2 gegen R-01 bis R-15 gelesen
(`pruefung-5-gegenpruefung.md`): 1 hoher, 15 mittlere und 9 niedrige Befunde. Alle sind behoben. Wo die
Prüfung eine Wahl offen liess, gilt:

| Befund | Beschluss |
|---|---|
| 2-1 | Der Schalter `SLOUCHCAT_SANDBOX_LIVE=receive` öffnet den Empfang für die Vorführung auf dev und für die Abnahme auf test. `15` Abschnitt 1, `03` NA-022 und `14` AK-1-19 folgen `11` S-50 und `02` B-5. Ohne ihn liesse sich ein Kandidat mit einem Zugang nicht abnehmen. Marco hat B-5 mit LTV-023 bestätigt. |
| 1-2 | Der Wächter greift auch bei einem Abruf, den der Server nur offen hält: Das Gerät stellt alle 15 s neu. Ein wartender Abruf belegt keinen eigenen Platz. Die 5 Minuten zählt der Server je Sender ab `gestört`, nicht je Abruf (`12` Abschnitt 2). |
| 2-3 | Der Direktweg gehört zu Stufe 1 (`15`) und hat das Kriterium AK-1-22 (`14`). |
| 2-5 | Die Operation `GET /admin/live/diag/channels/{id}` gibt es ab Stufe 1 mit Quelle, Zuschauern, Zeitmarken und Zeit bis Bild; Bitrate, Paketfehler, letzte Fehler und Verlauf kommen in Stufe 4 dazu. |
| 2-6 | Die Belege in `13` Abschnitt 3 heissen neu Q-1 bis Q-31, damit sie nicht mit B-1 ff. in `02` verwechselt werden. |
| 1-7 | Marcos Wortlaut von LTV-013 bleibt; der Hinweis «Zu LTV-013» darunter und B-4 berichtigen ihn. |
| 3-3, 3-9 | In B-1 und B-10 von `02` ergänzt. |
| 3-4 bis 3-8 | Neue Punkte B-19 bis B-23 in `02` Abschnitt 4.1; bestätigt mit LTV-023. |

Eine enge Nachprüfung der Korrekturen hat alle 25 Befunde als behoben bestätigt und drei Reste genannt, die
ebenfalls behoben sind: der Schalter im Nachtrag zu ADR 0057 und in `UMGEBUNGEN.md` (`15` Abschnitt 5), die
Bezugszeit der Ersatzquelle in `12` Abschnitt 1 und die Quelle im Kriterium AK-1-22 (`14`).
