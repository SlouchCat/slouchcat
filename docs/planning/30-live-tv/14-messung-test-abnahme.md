# 14 Messung, Test und Abnahme

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: LTV-019, LTV-021, Auftrag B 15, `05-senderwechsel.md`
Abschnitt 7, `03-anforderungen.md`. Fassung 2 arbeitet die drei Prüfungen ein, nach den Beschlüssen R-01 bis
R-15 in `anhang/pruefung-4-umsetzung.md`. Abschnitt 3.2 ist jetzt die einzige Liste der Annahmen für Stufe 0.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-1 (geteiltes Ziel nach einem Bruch), K-2 (`503`), K-8 und K-26 (Abstand zu Live,
Obergrenze des Vorrats), K-22 (Ziel für den kalten Tonstart mit WASM-Ton); dazu B-18 als offener Punkt in
AK-1-27. «Festlegung des Koordinators (Fassung 3)» steht in `02` Abschnitt 4.4.

Alle Zahlen in Abschnitt 1 sind **vorläufig**. Stufe 0 ist am 8. Dezember 2026 ohne erfüllte Abnahme
geschlossen (LTV-024, Bericht `docs/perf/live-tv-stufe-0.md`). Die vorläufigen Ziele gelten weiter (LTV-024
Punkt 3), als Bauziele; endgültig bestätigt Marco sie mit der Messung an den echten Geräten bei der Abnahme
von Stufe 1 (Lesart des Koordinators aus LTV-024, nicht Marcos Wortlaut).
Vorher gilt keine Zahl als zugesagt.

## 1. Ziele in Zahlen

### 1.1 Was Slouchcat beeinflusst

Gemessen im Heimnetz (Kabel oder WLAN mit gutem Empfang), an TV-App, Handy-App und Browser gleich (LTV-002).

| Ziel | Wert (vorläufig) | Anforderung |
|---|---|---|
| Warmer Sender, Zeit bis Bild (t3 − t0) | Median 0,3 s, 95 % unter 0,5 s | NA-001 |
| Zeit vom Bild bis zum Ton (t4 − t3) | höchstens 0,2 s | NA-002 |
| Zeit vom Bild bis zum Ton, kalter Start mit WASM-Ton im Browser | höchstens 1,1 s (Festlegung des Koordinators, Fassung 3, Befund K-22 aus Stufe 0; gemessen in Chromium 0,81 bis 1,05 s) | NA-002 |
| Senderleiste nach Tastendruck | im nächsten gezeichneten Bild, unter 50 ms | NA-029 |
| Server: Abruf bis erstes gesendetes Byte, warmer Sender | unter 10 ms | NA-030 |
| Wiederverbindung, sobald die Quelle wieder liefert | 3 s | NA-007 |
| Neuer Abruf nach einem Bruch ohne neuen Inhalt (langsamer Zuschauer) | wie ein warmer Sender | R-02, LTV-024 (Befund K-1 aus Stufe 0) |
| Neuer Abruf nach einem Bruch mit neuem Inhalt (neue PMT, Wechsel der Quelle, Ersatzquelle) | höchstens ein Vollbildabstand bis zum Bild; für die Ersatzquelle zusätzlich AK-1-8 | R-02, LTV-024 (Befund K-1 aus Stufe 0) |
| Vorrat im Gerät nach dem Einschwingen | Zielvorrat (Kandidat 1,0 s), gehalten über vier Stunden; im Live-Betrieb nie über Zielvorrat plus 15 s (Befund K-26 aus Stufe 0) | R-01 |
| Wiedergabe ohne Unterbruch an stabiler Quelle | 4 Stunden | NA-006 |
| Zusätzliche Verbindungen zur Quelle bei mehreren Zuschauern | 0 | FA-011 |
| RAM je empfangenem Sender | höchstens 16 MB; bei langem Vollbildabstand bis 48 MB | NA-012, R-12 |
| RAM aller Ringe und gehaltenen HLS-Segmente | höchstens 512 MB | R-12 |
| Import von 10 000 Einträgen | unter 5 s (Schätzung) | NA-005 |
| CPU je empfangenem Sender | unter 2 % eines Kerns (Schätzung) | NA-013 |

### 1.2 Was die Quelle vorgibt

Diese Anteile kann Slouchcat nicht kürzen, nur durch Warmhalten vermeiden. Das Ziel ist relativ.

| Anteil | Vorgabe der Quelle | Ziel |
|---|---|---|
| Kalter Sender, Multicast | Beitritt plus Warten auf das nächste Vollbild | höchstens 0,3 s langsamer als VLC am selben Sender und Gerät |
| Kalter Sender, Xtream und HTTP | Antwortzeit des Anbieters | wie oben |
| Kalter Wechsel an einem Zugang mit Limit, wenn kein Platz frei ist | Der alte Strom muss zuerst enden; weist der Anbieter ab, gilt seine Karenz | VLC am selben Sender plus die gemessene Karenz des Anbieters (R-03). Bei Limit 1 ist jeder Wechsel so. |
| Kalter Sender, HLS-Kette | Liste und ein Segment holen | wie oben |
| Durchgereichtes HLS | Segmentdauer und Abstand zu Live des Anbieters | nicht langsamer als der HLS-Spieler des Geräts direkt an der Quelle |
| Abstand zu Live | anfangs bis ein Vollbildabstand plus 0,5 s; die Regelschleife führt ihn ohne Sprung mit Tempo bis 1,02 auf den Zielvorrat, bei 8 s Vollbildabstand in rund 6 Minuten (`05` Abschnitt 5, Befund K-8 aus Stufe 0) | kein Ziel; wird gemessen und gezeigt |
| Bildfehler der Quelle, Paketverlust im Zubringernetz | nicht behebbar | Diagnose zählt sie; kein hängender Spieler |

Keine Zusage gibt es für Mobilnetz und für Verbindungen von unterwegs: Dort bestimmt die Leitung. Gemessen
wird trotzdem (Abschnitt 4).

## 2. Kennzahlen und Messverfahren

Zeitmarken nach `05` Abschnitt 7: t0 Tastendruck, t1 Abruf abgeschickt, t2 erstes Byte, t3 erstes Bild
gezeigt, t4 erster Ton hörbar. Ob der Sender beim Abruf warm war, merkt der Server selbst und legt es zur
Zeitmarke; es steht nicht im Kopf der Antwort (`11` S-26).

| Kennzahl (Auftrag B 15) | Messung | Wo |
|---|---|---|
| Zeit bis zum ersten sichtbaren Bild | t3 − t0 beim ersten Start nach Öffnen von Live-TV | Gerät meldet, Diagnose zeigt |
| Zeit bis zum ersten hörbaren Ton | t4 − t0 | Gerät |
| Zeit für einen Senderwechsel | t3 − t0, Median und 95 % über mindestens 30 Wechsel je Fall (Abnahme einer Stufe; Stufe 0 misst mit der Kamera 10 je Fall, Abschnitt 3.3) | Gerät |
| Zapping-Zeit bei aktiven Streams | wie oben, nur Abrufe, die der Server als warm vermerkt hat | Gerät und Server |
| Zapping-Zeit bei nicht aktiven Streams | wie oben, nur kalte Abrufe; daneben VLC am selben Sender | Gerät, VLC |
| Zeit bis zur Wiederverbindung | Quelle 5 s unterbrechen; Zeit vom Wiedereinsetzen bis zum laufenden Bild | künstliche Quelle, Gerät |
| Anzahl Wiedergabeunterbrechungen | Zähler «Vorrat leer», «Bruch» (Antwort endete) und «Wächter» je Stunde | Gerät meldet |
| Dauer der Unterbrechungen | Summe und längste je Stunde | Gerät |
| Vorrat und Abweichung der Uhren | Verlauf des Vorrats und des gestellten Abspieltempos je Minute; daraus die Abweichung in ppm | Gerät meldet |
| CPU je Stream | Prozesszeit des Servers mit N und mit N+1 empfangenen Sendern, Differenz | Server, 10 Minuten |
| RAM je Stream | Ringgrösse je Sender aus der Diagnose; RSS-Differenz als Gegenprobe | Server |
| Netzwerkverkehr je Stream | Bytes der Quelle und Bytes je Zuschauer; Abgabe darf den Empfang nur um den Schub übersteigen | Server |
| Tatsächliche Upstream-Verbindungen | Platzzähler je Zugang; Gegenprobe am falschen Xtream-Server und in `active_cons` | Server, Anbieter |
| Fehlerquote | fehlgeschlagene Abrufe je 100 Wechsel; Paketfehler je Stunde je Sender | Server |
| Dauer des Imports | Go-Benchmark mit einer erzeugten M3U von 10 000 Einträgen; Gegenprobe auf dev mit der Uhr des Assistenten | Server |

Was das Gerät nicht selbst messen kann, misst die Kamera: t0 bis sichtbares Bild als Gegenprobe der
gemeldeten Marken (Abschnitt 3.3).

## 3. Stufe 0: Messung vor dem Bau

Stufe 0 beginnt nach der Freigabe des Konzepts und liefert keinen Produktcode (LTV-019).

> **Abgeschlossen am 8. Dezember 2026 nach LTV-024.** Stufe 0 endet mit dem Stand des zweiten Nachtrags vom
> 7. Dezember 2026 im Bericht `docs/perf/live-tv-stufe-0.md`: gemessen an künstlichen Quellen, Browsern auf
> einem Rechner und zwei Android-Emulatoren, ohne Marcos Quellen und Geräte. AK-0-1 bis AK-0-5 sind nicht
> erfüllt und gelten damit als erlassen (Lesart des Koordinators aus LTV-024). Die Abschnitte 3.1 bis 3.5 bleiben als Plan der Messung stehen.
> Was offen blieb, misst die Abnahme von Stufe 1: Abschnitt 6, Stufe 1, «Aus Stufe 0 verschoben
> (LTV-024)». Die Befunde K-1 bis K-26 des Berichts sind in Fassung 3 des Konzepts eingearbeitet.

### 3.1 Erhebung der Quellen

Nur lesen, mit `ffprobe` und einem kleinen Skript, je Sender der Quellen, die Marco nennt.

| Erhoben | Wozu |
|---|---|
| Bildformat, Auflösung, Bildrate, Zeilensprung | Spielbarkeit je Gerät (LTV-017), Kammstreifen |
| Tonformate und Zahl der Tonspuren | FFmpeg-Zusatz und WASM-Decoder: welche Formate nötig sind |
| Vollbildabstand; `random_access_indicator` gesetzt oder nicht und auf welcher PID; geschlossene oder offene Gruppen | Ringgrösse (R-12), Erkennung (R-04), Erwartung für kalte Sender |
| Bitrate | Ringgrösse, Schub, Speicher für die Pause |
| Untertitel (DVB, Teletext) | F-2 |
| Programme je Strom, Paketgrösse (188, 192, 204), Verschlüsselung (`transport_scrambling_control`, CA-Deskriptor) | Was der Assistent als nicht unterstützt meldet (R-04, R-13) |
| HLS: Segmentart, getrennter Ton, Zieldauer | Kette oder Durchreichen (LTV-018) |
| Xtream: `max_connections`, `allowed_output_formats`, Verhalten bei zweiter Verbindung, Karenz nach dem Schliessen | Platzzähler und Übergabe (`04` Abschnitt 3.5, R-03) |
| Multicast: Beitrittszeit im Container, Abriss nach 5 Minuten ja oder nein, Empfangspuffer, Zahl gleichzeitiger Gruppen | LTV-010, Warmhalten bei Multicast (R-08) |

### 3.2 Wegwerf-Aufbau und Liste der Annahmen

Ein eigener Zweig, der nie gemergt wird (Festlegung des Koordinators). Er enthält nur, was die Messung braucht:
einen Ring im Server (Empfang einer Quelle, Vollbild-Erkennung, Abgabe mit Schub, Beenden der Antwort bei
einem Bruch), eine Media3-Kette (eigener Leser, kleiner Startpuffer, Regelschleife, FFmpeg-Tondecoder) und
eine Browser-Kette (`fetch`, Umpacken, MSE, WASM-Ton, Regelschleife).

**Dies ist die einzige Liste der Annahmen.** `06` Abschnitt 6 und `13` Abschnitt 5 verweisen hierher. AK-0-4
bindet jede Zeile. «Hält nicht» nennt, was dann geschieht; wo ein Entscheid von Marco berührt ist, geht die
Frage an ihn.

| Nr. | Annahme | Verfahren | Hält nicht |
|---|---|---|---|
| A-01 | Media3 zeigt am Schub das erste Bild im Ziel, warm und kalt; es zeigt das erste Bild vor dem Start der Wiedergabe | t3 an TV-Box und Handy gegen VLC am selben Sender, Kamera | Ziel klar verfehlt: libVLC am selben Aufbau messen, Marco fragen (LTV-006) |
| A-02 | Startbild 500 ms hinter dem Kopf, in Medienzeit: Der Schub enthält Bild und Ton, der Ton folgt in 0,2 s | t3 und t4 mit 250, 500 und 1000 ms | Wert ändern (`04` Abschnitt 3.3) |
| A-03 | Zielvorrat und Regelschleife: vier Stunden ohne leeren Vorrat, je Gerät | **Dauerlauf vier Stunden** an TV-Box, Handy, Chrome, Firefox und Safari, je an einem Multicast- und einem Xtream-Sender; Verlauf von Vorrat und Tempo, Abweichung der Uhren in ppm, Zahl der Unterbrechungen; Zielvorrat 0,5, 1,0 und 1,5 s | Zielvorrat oder Grenzen ändern. Hält es mit keinem Wert: Marco fragen (NA-006, Ziel 0,3 s) |
| A-04 | Ein Bruch ist für das Gerät ein neuer, warmer Abruf: Der Server beendet die Antwort, das Bild steht kurz und kommt in der Zeit eines warmen Wechsels zurück | Am Wegwerf-Server Quelle wechseln, PMT ändern, Zeiger aus dem Ring fallen lassen; Zeit bis zum Bild an allen drei Geräten | Bruchregel überdenken, Marco fragen (F-3) |
| A-05 | Der Decoder bleibt beim Wechsel: `setMediaSource` gegen Übergang in der Wiedergabeliste; gleiche und verschiedene Bildraten | Beide Varianten an TV-Box und Handy, Zeit und Störungen | Die schnellere Variante wird Regel in `06`; bleibt er nie, trägt das Ziel den Neuaufbau des Decoders |
| A-06 | Wechsel im Browser auf derselben `SourceBuffer`; das `canvas` hält das alte Bild | gegen eine neue `MediaSource` je Wechsel, in Chrome, Firefox, Safari | Die schnellere Variante wird Regel in `06` |
| A-07 | MSE startet am Schub im Ziel, je Browser | t3 und t4 in Chrome, Firefox, Safari | Ziel verfehlt: Marco fragen, Ziel je Gerät (LTV-002, LTV-007) |
| A-08 | mpegts.js nimmt Bytes aus unserem Leser an, gibt den Ton ab und kommt mit Vollbildern ohne geschlossene Gruppe zurecht | Versuch am Wegwerf-Aufbau | eigener Umpacker |
| A-09 | WASM-Ton: Grösse und CPU-Last auf dem Handy tragbar; Gleichlauf unter 40 ms über 30 Minuten; Ton 0,2 s nach Bild; 2 % Tempo ohne hörbare Tonhöhe | Messung in Chrome und Firefox, auch auf dem Handy; Hörprobe | Dehnen im Decoder; hält der Gleichlauf nicht: Marco fragen (LTV-007) |
| A-10 | AC-3 und E-AC-3 über MSE in Safari und Edge; MP2 über MSE (`mp4a.6B`) in Chrome und Firefox | `isTypeSupported` und Wiedergabe | Weg je Browser festlegen; ginge MP2 über MSE, entfiele dafür der WASM-Decoder |
| A-11 | `ManagedMediaSource` auf dem iPhone trägt die Kette, auch als installierte PWA | Wegwerf-Aufbau auf dem iPhone | iPhone nur eingeschränkt zusagen (LTV-020) |
| A-12 | OPFS fehlt ohne HTTPS und im privaten Fenster; mit HTTPS reicht das Kontingent | Versuch je Browser | Text in `06` Abschnitt 4.3 anpassen |
| A-13 | H.264 mit Zeilensprung spielt auf Handy und im Browser; MPEG-2-Bild auf dem Handy | Sender aus Abschnitt 3.1 an den Geräten | Viele Geräte betroffen: Marco fragen (LTV-017) |
| A-14 | Der FFmpeg-Tondecoder deckt MP2; Grösse des Zusatzes je Prozessorart tragbar | Bau und Wiedergabe am Gerät | `mp2` eigens einbauen |
| A-15 | Der eigene TS-Leser erkennt Vollbilder an echten Strömen nach den vier Regeln (R-04), für H.264, HEVC und MPEG-2, im nötigen Durchsatz | Wegwerf-Server an Marcos Quellen; Vergleich mit `ffprobe` | go-astits oder mediacommon |
| A-16 | PCR als Zeitbasis; die HLS-Kette stockt nicht, wenn sie zwei Segmente vor dem Ende beginnt (R-05) | HLS-Quelle über 30 Minuten | Startpunkt ändern |
| A-17 | Beim schnellen Durchschalten ist HTTP/2 nicht langsamer als eine eigene Verbindung je Abruf | 5 Wechsel je Sekunde, beide Wege, mit und ohne TLS | Der schnellere Weg wird Regel; keine Reserveverbindung in beiden Fällen |
| A-18 | Der Zusatz für das Host-Netz hält HTTPS, OPFS und Updater: Caddy im Host-Netz, Updater auf `127.0.0.1` (`11` S-51, R-07) | Zusatz auf dev einschalten; Port 8096 von einem anderen Gerät prüfen; ein Update durchspielen | Aufstellung ändern, bevor Stufe 1 beginnt |
| A-19 | Der Anbieter verträgt zwei neue Verbindungen je Sekunde; seine Karenz nach dem Schliessen ist bekannt | Am echten Zugang nur mit Marcos Wort und in kleinen Schritten, weil eine Sperre droht; sonst aus der Beschreibung des Anbieters | Rate senken, Karenz je Zugang eintragen (R-03, R-08) |
| A-20 | `player_api.php` und `xmltv.php` zählen beim Anbieter nicht als Verbindung | `active_cons` während eines Abrufs lesen | Abrufe durch den Platzzähler führen (`11` S-33) |
| A-21 | Last des Servers je warmem Sender und je Zuschauer; Speicher mit festen Blöcken je Ring | Wegwerf-Server mit 12 warmen und 6 laufenden Sendern, 10 Minuten | Obergrenzen aus `04` Abschnitt 9 anpassen |
| A-22 | Die Pflichten der LGPL für den Zusatz in den Apps und im Web sind erfüllbar | Prüfung am Lizenztext, kein Messwert | Marco fragen |
| A-23 | Ein vorgeschalteter Inhaltsverteiler puffert den endlosen Strom nicht und erlaubt Videoverkehr | Wechsel von unterwegs über die öffentliche Adresse messen; Bedingungen lesen | eigener Name ohne Proxy für Live-TV |
| A-24 | Multicast: Beitritt im Container schnell genug; kein Abriss nach 5 Minuten; der Anschluss erlaubt die Zahl gleichzeitiger Gruppen, die das Warmhalten braucht | Beitritt messen, 12 Gruppen gleichzeitig über 10 Minuten | Obergrenze warmer Multicast-Sender senken |
| A-25 | Tondurchleitung an einen Verstärker ohne Regelung des Tempos: selten genug Halt oder Neuabruf | Teil des Dauerlaufs A-03 an der TV-Box mit Verstärker | Durchleitung für Live-TV abschalten oder Vorrat dort grösser wählen |
| A-26 | Die echten Listen führen nur, was unterstützt wird: ein Programm je Strom, 188 Byte, unverschlüsselt, keine RTSP-, SRT- oder RTMP-Adressen; Xtream erlaubt `ts` in `allowed_output_formats`; der Anteil nicht kettbarer HLS-Quellen ist klein | Erhebung aus Abschnitt 3.1 über alle Einträge von Marcos Quellen | Anteil gross: Marco fragen, ob durchgereichtes HLS vor Stufe 4 kommt oder ein Format dazukommt (LTV-018, LTV-021, F-12) |
| A-27 | Multicast im Container: wirksamer Empfangspuffer, Snooping der Bridge und die Ursachen aus `07` Abschnitt 6.4 sind erkennbar | Messung auf dev mit dem Zusatz aus A-18 | Meldungen des Assistenten anpassen |
| A-28 | Programmdaten: Abruf und Zuordnung unter 60 s und unter 150 MB; Trefferquote der Stufen 1 und 2 der Zuordnung; Dateien ohne vorangestellte Senderliste lesbar | echte XMLTV-Dateien am Leser von `08`; betrifft Stufe 2, gemessen in Stufe 0 nur am Leser | Grenzen in `08` anpassen |


### 3.3 VLC als Referenz

- VLC in der aktuellen Fassung, Vorgaben unverändert, am selben Gerät und im selben Netz wie Slouchcat.
- Multicast und Xtream spielt VLC direkt von der Quelle (so wie Marco es kennt). Zusätzlich spielt VLC den
  Strom des Wegwerf-Servers: Das trennt den Gewinn des Rings vom Gewinn des Spielers.
- Messung mit Kamera, 240 Bilder je Sekunde, die Fernbedienung oder den Finger und den Bildschirm im Bild.
  Gezählt werden die Bilder vom Tastendruck bis zum ersten neuen Bild; Auflösung rund 4 ms.
- Je Sender und Gerät 10 Wechsel; angegeben werden Median, kleinster und grösster Wert. Das ist weniger als
  bei der Abnahme einer Stufe (30 je Fall, Abschnitt 2), weil hier jeder Wechsel von Hand am Kamerabild
  ausgezählt wird; bei der Abnahme melden die Geräte die Zeitmarken selbst.
- Im Browser gibt es kein VLC. Referenz ist VLC auf demselben Rechner.

### 3.4 Geräte

Festlegung des Koordinators, mit Marco zu bestätigen (nach LTV-024 bei der Abnahme von Stufe 1): eine TV-Box oder ein Fernseher mit Android
TV aus der Abnahme von Konzept 26, ein Android-Handy (Pixel), ein Rechner mit Chrome und Firefox, ein
Rechner oder iPhone mit Safari. Jedes Gerät steht mit Modell und Fassung im Bericht.

### 3.5 Ergebnis

`docs/perf/live-tv-stufe-0.md` mit: Tabelle der Quellen, Referenzwerte von VLC, Werte des Wegwerf-Aufbaus je
Gerät, die Dauerläufe, jede Annahme A-01 bis A-28 mit «hält» oder «hält nicht», Vorschlag der endgültigen
Ziele und der Werte für Zielvorrat und Karenz. Hält eine
Grundannahme nicht (Beispiel: Gleichlauf mit WASM-Ton), nennt der Bericht den betroffenen Entscheid und geht
als Frage an Marco. ~~Gebaut wird erst nach seiner Freigabe der Ziele.~~ Überholt am 8. Dezember 2026 durch
LTV-024: Stufe 1 wird mit den vorläufigen Zielen als Bauziele gebaut; die Freigabe der Ziele geschieht bei
ihrer Abnahme (Lesart des Koordinators aus LTV-024). Der Bericht trägt den Stand vom 7. Dezember; das Urteil «hält» oder «hält nicht» für die
offenen Annahmen fällt bei der Abnahme von Stufe 1.

## 4. Testmatrix

Jede Stufe misst die Fälle ihrer Zeile an echten Geräten. Die volle Matrix läuft zur Abnahme von Stufe 1 und
wieder zur Abnahme von Stufe 4.

| Achse | Werte |
|---|---|
| Quelle | Multicast UDP, Multicast RTP, Xtream MPEG-TS, HTTP-TS einzeln, HLS-Kette, HLS durchgereicht (ab Stufe 4) |
| Format | H.264 ohne Zeilensprung, H.264 mit Zeilensprung, HEVC, MPEG-2; Ton AAC, AC-3, E-AC-3, MP2 |
| Gerät | TV-App, Handy-App, Chrome, Firefox, Safari |
| Netz | Kabel, WLAN, Mobilnetz über die öffentliche Adresse, Leitung mit 1 % Paketverlust (künstlich) |
| Zustand | warm, kalt, Durchschalten mit 5 Wechseln je Sekunde, Sprung per Nummer |
| Last | 1 Zuschauer; 3 Zuschauer desselben Senders; 6 Zuschauer auf 6 Sendern mit je 4 Warmwünschen; Zugang mit Limit 2 und 3 Wünschen; Zugang mit Limit 1, ein Zuschauer schaltet um |
| Störung | Quelle 5 s weg, Quelle dauerhaft weg mit Ersatzquelle, Quelle 5 Minuten weg ohne Ersatz, neue PMT im laufenden Sender, zu langsamer Zuschauer, Server neu gestartet, WLAN am Gerät 10 s weg |

Nicht jede Kombination wird gemessen. Pflicht sind: jede Quelle an jedem Gerät im Kabelnetz warm und kalt;
jedes Format an jedem Gerät einmal; jeder Lastfall an einem Gerät; jede Störung an jedem Gerät.

## 5. Testkonzept

Geprüft wird nach den Teststufen der `CLAUDE.md`. Kein Test braucht eine echte Quelle oder das Internet.

| Ebene | Mittel | Prüft |
|---|---|---|
| Go, Pakete `live/ts`, `live/hub` | künstlicher TS-Erzeuger: PAT, PMT, Bildstrom mit Vollbildern in wählbarem Abstand, mit und ohne Kennzeichen, wählbare Fehler. Dazu die Fälle aus R-04: Kennzeichen auf einer anderen PID als dem Bild; Startcode auf zwei Pakete verteilt; grosse SEI vor dem Bild; offene Gruppe; verschlüsselte Pakete. Ferner Überlauf der Zeitstempel, neue PMT, Verlust der Synchronisation | Ausrichtung auf 188 Byte, Vollbild-Erkennung, Startbild nach Medienzeit, Schub, Lesezeiger, vier Zustände, Wiederverbinden; **jede Art von Bruch beendet die Antwort** (R-02); Ring ohne Startbild (R-12) |
| Go, `live/hub` Platzzähler | Tabellentests und Tests unter `-race` | nie mehr Verbindungen als das Limit, gezählt je Zugang, auch bei zwei Quellen mit demselben Zugang; Reihenfolge aus LTV-008; Übergabe des Platzes in der Sitzung; ein neuer Versuch nach der Karenz; Limit sinkt nie unter 1 (R-03) |
| Go, `live/xtream` | falscher Xtream-Server (`httptest`), zählt Verbindungen, wählbares Limit | Lesen des Zugangs, Limit, Verhalten bei Ablehnung |
| Go, `live/ingest` Multicast | Beitritt über Loopback, UDP und RTP, Lücken in der Folgenummer | Empfang, RTP-Kopf, Zählung der Verluste |
| Go, `live/ingest` HLS | falscher HLS-Server mit Liste, Segmenten, AES-128, Unterbruch, übergrosser Liste und übergrossem Segment | Kette, Wahl der Qualität, Start zwei Segmente vor dem Ende, Entscheid Kette oder Durchreichen, Grenzen aus `11` S-46 |
| Go, `live/m3u`, `live/epg` | Dateien in `testdata`, auch kaputte, übergrosse und gepackte | Lesen, Grössenschranken, Zuordnung nach `tvg-id` und Name |
| Go, Vertrag und Rechte | Vertragstest, `TestContractCoversEveryOperation`, Fälle für 404 | Regel 7; nicht erlaubt heisst 404 |
| Go, Sicherheit | Netzschutz mit privater Adresse, eigener Adresse, Weiterleitung auf einen zweiten Testserver (sieht weder Zugangsdaten noch `Referer`), Multicast ohne Freigabe; Schwärzungstest mit einer Xtream-Adresse unter neutralem Schlüssel; HLS-Liste mit jedem Tag mit `URI=` und mit `EXT-X-DEFINE` (Ausgabe ohne fremde Adresse, `11` S-16); feste Medientypen; `TestSandboxCoversEveryOutwardSite` und `TestSandboxLiveLimitedSourceBlocked`; Startverweigerung im Host-Netz mit offenem Port (`11` S-51); Fuzz-Tests nach `11` S-44 | NA-016, NA-019, NA-022, `11` S-10 bis S-51 |
| Web | Playwright-Tastaturtest je Seite; Wiedergabe gegen eine kleine, fest kodierte TS-Schleife (H.264, AAC) aus dem Testserver; der TS-Leser im Worker als reiner Test mit Überlauf der Zeitstempel und offener Gruppe | Regel 8; Bild erscheint, Wechsel, Bruch mit neuem Abruf, Pause |
| Web, Bauteile | Storybook-Tests für neue Bauteile in `web/src/ui` | Aussehen, Zustände |
| Handy-App | `XScreenTest` je Seite (Robolectric, Compose, zwei Breiten) | Regel 8 |
| TV-App | `XScreenTest` je Seite mit Steuerkreuz, OK, Zurück, Kanaltasten und Ziffern über `testing/Dpad.kt` | Regel 8, Konzept 26 Abschnitt 9 |
| Apps, Leser | JVM-Tests des eigenen Lesers gegen einen lokalen HTTP-Server mit dem TS-Erzeuger; die Regelschleife als reine Rechnung | Ringdatei, Grenze, Löschen, Wächter, neuer Abruf nach dem Ende einer Antwort, kein Neuversuch nach `503 live_source_down`, Tempo aus dem Vorrat |
| CI, Messung | Go-Benchmark: Abruf eines warmen Senders bis zum ersten Byte und Dauer des Schubs; Vergleich mit dem festgehaltenen Wert | meldet jede Verschlechterung über 20 % (Festlegung des Koordinators) |
| Echte Geräte | Messung nach Abschnitt 2 und 4, von Hand ausgelöst, Werte nach `docs/perf` | Tor je Stufe |

Die Wiedergabe mit echtem Decoder (Media3, MSE) prüft die CI nur im Browser. Für die Apps ist die Messung an
echten Geräten das Tor; ein Emulator-Lauf zeigt nur, dass ein Bild kommt.

## 6. Technische Akzeptanzkriterien

Eine Stufe ist abgenommen, wenn alle ihre Kriterien erfüllt sind und Marco sie auf dev gesehen hat.

### Stufe 0

| Nr. | Kriterium |
|---|---|
| AK-0-1 | Für jede von Marco genannte Quelle liegt die Tabelle nach Abschnitt 3.1 vor. |
| AK-0-2 | VLC ist an mindestens fünf Sendern je Quellenart und an jedem Gerät nach Abschnitt 3.3 gemessen. |
| AK-0-3 | Der Wegwerf-Aufbau ist an TV-App, Handy-App, Chrome, Firefox und Safari gemessen, warm und kalt, und an jedem dieser Geräte vier Stunden am Stück gelaufen (A-03). |
| AK-0-4 | Jede Annahme A-01 bis A-28 aus Abschnitt 3.2 trägt «hält» oder «hält nicht», mit Messwert oder Befund. |
| AK-0-5 | `docs/perf/live-tv-stufe-0.md` liegt vor; Marco hat die endgültigen Ziele samt Zielvorrat freigegeben. |
| AK-0-6 | Der Wegwerf-Zweig ist nicht gemergt. |

**Stand (LTV-024, 8. Dezember 2026):** AK-0-1 bis AK-0-5 sind nicht erfüllt und damit erlassen (Lesart des Koordinators aus LTV-024, nicht Marcos Wortlaut); AK-0-6
ist erfüllt. Stufe 0 ist damit geschlossen. Was die erlassenen Kriterien verlangten, steht jetzt unter
Stufe 1 im Block «Aus Stufe 0 verschoben (LTV-024)».

### Stufe 1 Kern

| Nr. | Kriterium |
|---|---|
| AK-1-1 | Die Ziele für warmen und kalten Sender aus Abschnitt 1 sind an allen drei Geräten erreicht, gemessen an Marcos Quellen; Marco bestätigt sie danach als endgültige Ziele (Lesart des Koordinators aus LTV-024). |
| AK-1-2 | Vier Stunden Wiedergabe ohne Unterbruch an je einem Multicast- und einem Xtream-Sender, an allen drei Geräten; der Vorrat bleibt dabei beim Zielvorrat. |
| AK-1-3 | Drei Zuschauer desselben Senders: der Anbieter sieht genau eine Verbindung. |
| AK-1-4 | Zugang mit Limit 2: Der dritte Wunsch nach einem weiteren Sender wird mit der Liste der laufenden Sender abgewiesen; die zwei Zuschauer sehen keinen Bildfehler. |
| AK-1-5 | Warmhalten überschreitet das Limit nie: Der falsche Xtream-Server zählt über 1000 Wechsel nie mehr Verbindungen als das Limit, auch wenn derselbe Zugang als zwei Quellen angelegt ist, und nie mehr als zwei neue Verbindungen je Sekunde. |
| AK-1-6 | Durchschalten mit 5 Wechseln je Sekunde über 30 Sender endet auf dem richtigen Sender; danach läuft kein verwaister Empfänger länger als 60 s. |
| AK-1-7 | Quelle 5 s weg: Das Bild steht; das Gerät stellt von selbst neu und zeigt innert 3 s nach dem Wiedereinsetzen wieder Bild, ohne Bedienung. |
| AK-1-8 | Sender mit zwei Quellen: Fällt die erste aus, wechselt der Server nach 3 s; spätestens 5 s nach dem Ausfall läuft das Bild der zweiten (3 s Wartezeit plus Start der Ersatzquelle). |
| AK-1-9 | Der Assistent führt mit einer Multicast-Liste und mit einem Xtream-Zugang in vier Schritten zum Testbild; ein Abbruch hinterlässt nichts. |
| AK-1-10 | Ein Profil ohne «Live-TV» bekommt für Liste und Strom 404. |
| AK-1-11 | Der Server startet in Live-TV keinen Prozess und schreibt im Weg des Stroms keine Datei (geprüft mit `strace` oder gleichwertig über 10 Minuten Wiedergabe). Geschrieben wird nur ausserhalb davon: Logos im Zwischenspeicher, `live-epg.db`, eine abgelegte M3U-Datei, die Zwischendatei beim Lesen von XMLTV. |
| AK-1-12 | Kein Log der Abnahme enthält eine Adresse oder Zugangsdaten einer Quelle. |
| AK-1-13 | `task ci` ist grün; jede neue Seite hat ihre drei Tests. |
| AK-1-14 | Hauptschalter aus: keine Empfänger, keine Seiten für Zuschauer, alle Operationen für Zuschauer antworten 404. |
| AK-1-15 | Bruch: Wechsel auf die Ersatzquelle, neue PMT und ein zu langsamer Zuschauer beenden die Antwort; das Gerät stellt von selbst neu. Nach dem zu langsamen Zuschauer zeigt es das Bild in der freigegebenen Zeit eines warmen Senders, nach neuer PMT und Wechsel der Quelle nach höchstens einem Vollbildabstand (LTV-024, Befund K-1 aus Stufe 0; Abschnitt 1.1). Kein Gerät bleibt an einem Bruch hängen. |
| AK-1-16 | Zugang mit Limit 1: Ein Zuschauer schaltet 20-mal um und bekommt nie `409 live_source_full`; der falsche Xtream-Server sieht nie zwei Verbindungen. |
| AK-1-17 | Quelle 5 Minuten weg, keine Ersatzquelle: Der Server beendet den Empfänger und den wartenden Abruf ohne Daten; der nächste Abruf des Geräts bekommt sofort `503 live_source_down` (Befund K-2 aus Stufe 0, `12` Abschnitt 2). Das Gerät bleibt bei der Meldung und stellt nicht mehr von selbst neu; ein Tastendruck startet den Sender neu. |
| AK-1-18 | Host-Netz mit HTTPS-Profil: Port 8096 antwortet auf der Heimnetz-Adresse nicht; in der unsicheren Kombination startet der Server nicht (`11` S-51). |
| AK-1-19 | Testbetrieb: Empfänger für Quellen mit Zugangsdaten oder Limit sind gesperrt (409 `sandbox`); mit dem Schalter der Umgebung sind sie offen, auf dev für die Vorführung und auf test für die Abnahme (`11` S-50). |
| AK-1-20 | Ein Profil mit täglichem Schauzeit-Limit: Live-Minuten zählen; ist das Limit erreicht, schliesst der Strom innert einer Minute und ein neuer Abruf bekommt `403 watch_limit_reached` (`11` S-25). |
| AK-1-21 | Der Import von 10 000 Einträgen dauert auf dev unter 5 s (NA-005). |
| AK-1-22 | Direktweg: Mit «Direkt» an einer M3U- oder Einzeladresse ohne Limit (kein Xtream, kein Multicast) bekommt die App über TLS Adresse und Kopfzeilen und spielt den Sender. 404 bekommen der Browser, ein Abruf ohne TLS, ein Profil mit Altersgrenze und jeder Abruf für Multicast, für einen Zugang mit Limit oder für eine Xtream-Quelle; die App nimmt dann den Server (`04` Abschnitt 7, `11` S-06). |

#### Aus Stufe 0 verschoben (LTV-024)

Diese Kriterien ersetzen, was AK-0-1 bis AK-0-5 verlangten. Grundlage ist der Bericht
`docs/perf/live-tv-stufe-0.md`: Abschnitt 2 (Spalte «fehlt»), Abschnitte 9 und 10. Für jedes Kriterium
gilt dieselbe Regel: **gemessen an den echten Quellen und Geräten, die Werte stehen in `docs/perf`, und die
Ziele aus Abschnitt 1 sind erreicht, oder die Frage dazu liegt bei Marco.** Hält eine Annahme aus
Abschnitt 3.2 dabei nicht, geht der betroffene Entscheid als Frage an Marco, bevor Stufe 1 abgenommen
wird (`15` Stufe 1). Neue Zielzahlen entstehen hier nicht.

| Nr. | Kriterium | Annahmen und Befunde |
|---|---|---|
| AK-1-23 | **Erhebung der echten Quellen** nach Abschnitt 3.1 für jede Quelle, die Marco nennt: Bild- und Tonformate, Zeilensprung, Vollbildabstand, Kennzeichen, Bitrate, Untertitel, Programme je Strom, Paketgrösse, Verschlüsselung, HLS-Art, Angaben von Xtream, Multicast. Daraus folgen die Fragen zu LTV-017 (Umwandlung) und F-2 (Untertitel im Browser und Teletext) an Marco, wo sie nötig sind. | AK-0-1; A-26 |
| AK-1-24 | **VLC als Referenz** nach Abschnitt 3.3 an jedem Gerät, mindestens fünf Sender je Quellenart, mit der Kamera; daneben dieselben Sender in Slouchcat, warm und kalt. Erst damit hat das Ziel «höchstens 0,3 s langsamer als VLC» (NA-003) einen Vergleichswert. | AK-0-2; A-01 (kalt, VLC, Kamera) |
| AK-1-25 | **Apps an TV-Box und Handy:** erstes Bild warm und kalt (A-01), Ton nach Bild (A-02), Neuabruf nach einem Bruch (A-04), Decoder behalten mit den Hardware-Decodern der Geräte und zwischen 50p und 25i (A-05), Zeilensprung und MPEG-2-Bild am Handy und an der TV-Box (A-13), FFmpeg-Zusatz auf ARM gebaut und gespielt (A-14). | A-01, A-02, A-04, A-05, A-13, A-14 |
| AK-1-26 | **Vierstundenlauf an TV-Box und Handy,** je an einem Multicast- und einem Xtream-Sender; Zielvorrat 0,5, 1,0 und 1,5 s an den Geräten; Verlauf von Vorrat und Tempo, Abweichung der Uhren in ppm, Unterbrechungen. Daraus folgt der Zielvorrat, den Marco bestätigt. | AK-0-3; A-03 |
| AK-1-27 | **Tondurchleitung an einen Verstärker** an der TV-Box, als Teil des Vierstundenlaufs: wie oft das Gerät anhält oder neu abruft (B-18). Dabei ein Sender mit langem Vollbildabstand: Offen ist, ob der neue Abruf bei Zielvorrat plus 2 s wieder über der Grenze beginnt und das Gerät immer neu abruft (`06` Abschnitt 6, `02` Abschnitt 4.3). | A-25 |
| AK-1-28 | **Browser Chrome, Firefox und Safari:** Wechsel warm und kalt (A-07), auch an echten Sendern mit offenen Bildgruppen (Befund K-21 aus Stufe 0); dieselbe `SourceBuffer` gegen neue `MediaSource` (A-06); Tonformate über MSE in Safari und Edge (A-10); `ManagedMediaSource` auf dem iPhone, auch als installierte PWA (A-11); OPFS in Safari (A-12); schnelles Durchschalten über WLAN und an Geräten (A-17), dazu Chrome auf dem Handy (A-07); vier Stunden je Browser (A-03), dabei die Stufe im Vorrat in Chromium mit Ton über MSE und der Speicherzuwachs in Firefox geklärt. | A-03, A-06, A-07, A-10, A-11, A-12, A-17 |
| AK-1-29 | **Firefox mit WASM-Ton:** Zuerst wird geklärt, ob die Wegwerf-Seite falsch gemessen hat. Dann Gleichlauf über 30 Minuten und kalter Tonstart im Produkt. Hält der Gleichlauf im Produkt nicht, geht die Frage zu LTV-007 an Marco. | A-09 (Firefox); Bericht Abschnitt 10, Punkt 5 |
| AK-1-30 | **WASM-Ton im Übrigen:** Grösse und CPU-Last am Handy, Hörprobe bei 2 % Tempo, kalter Tonstart mit dem Ziel höchstens 1,1 s (Abschnitt 1.1; offen, ob ein Start ohne Unterbrechung am Anfang den warmen Wert erreicht; Befund K-22 aus Stufe 0), Gleichlauf mit `video.playbackRate` insgesamt zwischen 0,98 und 1,02 (Befund K-23 aus Stufe 0), AC-3 und E-AC-3 aus `avdec` gegen natives FFmpeg geprüft. | A-09 |
| AK-1-31 | **Server an echten Quellen:** Vollbild-Erkennung an Marcos Strömen gegen `ffprobe` (A-15); HLS-Kette an echten HLS-Quellen samt AES-128 und Wahl der Variante (A-16); Speicher des Servers mit 12 warmen und 6 laufenden Sendern, RSS gegen die Summe der Ringe (A-21, Befund K-5 aus Stufe 0); Überlauf der Zeitstempel nach 33 Bit im Dauerlauf oder mit dem TS-Erzeuger aus NA-040 (Bericht Abschnitt 9). | A-15, A-16, A-21 |
| AK-1-32 | **Host-Netz und Multicast auf dev:** Zusatz nach `11` S-51 auf dev, Prüfung von einem zweiten Gerät, echte Ports, ein Update durchgespielt (A-18); Beitritt, 12 Gruppen über 10 Minuten, kein Abriss nach 5 Minuten (A-24); Empfangspuffer, Snooping und Ursachen aus `07` Abschnitt 6.4 erkennbar (A-27). | A-18, A-24, A-27 |
| AK-1-33 | **Anbieter:** ob `player_api.php` und `xmltv.php` beim Anbieter als Verbindung zählen (A-20). Rate und Karenz am echten Zugang (A-19) nur mit Marcos Wort und in kleinen Schritten; ohne sein Wort gelten die Vorgaben aus `04` Abschnitt 3.5, und das Kriterium nennt das. | A-19, A-20 |
| AK-1-34 | **Weg von unterwegs** über den eigenen Namen ohne Proxy (Befund K-15 aus Stufe 0): Wechsel, Start und Dauerlauf über die öffentliche Adresse gemessen. | A-23 |

Nicht in Stufe 1: A-22 (Jurist) ist kein Messkriterium; er bleibt nach LTV-024 offen bis vor der ersten
Store-Fassung der Apps mit dem Ton-Zusatz. A-28 (Programmdaten an echten XMLTV-Dateien, Trefferquote der
Zuordnung) braucht den Leser aus Stufe 2 und steht dort als AK-2-9.

### Stufe 2 Programm

| Nr. | Kriterium |
|---|---|
| AK-2-1 | Eine M3U mit Verweis auf Programmdaten zeigt nach dem Import ohne weitere Eingabe «Jetzt» und «Danach». |
| AK-2-2 | Sender mit gleicher `tvg-id` sind automatisch zugeordnet; Zuordnungen nach Name sind als solche markiert. |
| AK-2-3 | Eine Zuordnung von Hand übersteht zwei Aktualisierungen von Quelle und Programmdaten. |
| AK-2-4 | Das Raster zeigt sieben Tage; Sendezeiten stimmen vor und nach einer Zeitumstellung (Test mit festen Daten). |
| AK-2-5 | Ein Sender ohne Programmdaten erreicht dieselben Ziele wie in Stufe 1. |
| AK-2-6 | Die Aktualisierung der Programmdaten läuft, während ein Sender spielt, ohne Bildfehler und ohne längere Umschaltzeit. |
| AK-2-7 | Ein auf eine Gruppe beschränktes Profil sieht in Liste, Raster und Strom nur diese Gruppe; alles andere antwortet 404. |
| AK-2-8 | Favoriten sind je Profil getrennt und auf allen drei Geräten gleich. |
| AK-2-9 | Aus Stufe 0 verschoben (LTV-024): Abruf und Zuordnung an Marcos echten XMLTV-Dateien und Listen, unter 60 s und unter 150 MB, mit der Trefferquote der Zuordnungsstufen 1 und 2 (A-28); gemessen, Werte in `docs/perf`, Ziele erreicht oder Frage an Marco. |

### Stufe 3 Pause

| Nr. | Kriterium |
|---|---|
| AK-3-1 | Pause von 30 Minuten, dann Weiter: Die Wiedergabe setzt an der Pausenstelle ein, an allen drei Geräten. |
| AK-3-2 | Spulen im Gespeicherten und «Live» funktionieren; «Live» erreicht das Ziel für warme Sender. |
| AK-3-3 | An der Grenze (60 Minuten oder Speicher) läuft die Wiedergabe von selbst weiter; die Reserve des Geräts bleibt frei. |
| AK-3-4 | Nach Senderwechsel, Schliessen und Absturz der App liegt beim nächsten Start keine Ringdatei mehr vor. |
| AK-3-5 | Während der Pause speichert der Server nichts; sein Speicher und seine Platte bleiben unverändert. |
| AK-3-6 | Browser ohne Dateispeicher zeigt die kurze Pause an und verliert kein Bild beim Weiter. |
| AK-3-7 | Die Ziele aus Stufe 1 gelten unverändert, wenn nicht pausiert wird. |

### Stufe 4 Abrundung

| Nr. | Kriterium |
|---|---|
| AK-4-1 | Eine HLS-Quelle mit fMP4 oder getrenntem Ton spielt auf allen drei Geräten; drei Zuschauer lösen je Segment einen Abruf bei der Quelle aus. |
| AK-4-2 | Keine Antwort des durchgereichten HLS enthält eine Adresse der Quelle, geprüft mit einer Liste, die jeden Tag mit `URI=` und `EXT-X-DEFINE` trägt; alle Antworten tragen feste Medientypen (`11` S-16, S-17). |
| AK-4-3 | «Schaust du noch?» erscheint nur bei Zugängen mit Limit, nach 4 Stunden ohne Bedienung; ohne Antwort beendet das Gerät den Abruf nach 60 s, und der Platz wird frei. |
| AK-4-4 | Die Diagnose zeigt alle Werte aus F-6; ein gestörter Sender ist dort innert 5 s als gestört sichtbar. |
| AK-4-5 | Untertitel im Browser und Teletext: erfüllt oder mit Marcos Entscheid nach der Erhebung der Quellen (AK-1-23) gestrichen (F-2, LTV-024). |
| AK-4-6 | Die volle Testmatrix aus Abschnitt 4 ist gemessen; die Werte stehen in `docs/perf`. |
