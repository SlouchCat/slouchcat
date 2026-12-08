# 02 Vorgaben, Entscheide und offene Fragen

**Stand:** 8. Dezember 2026. Das Interview zu den Grundlagen ist abgeschlossen: 23 Entscheide, alle
von Marco. Fassung 2 ergänzt Abschnitt 4: was nach den drei unabhängigen Prüfungen noch Marcos Wort braucht.
Am 8. Dezember 2026 schliesst Marco Stufe 0 ohne erfüllte Abnahme (LTV-024); die offenen Messungen wandern in
die Abnahme von Stufe 1.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde K-1 bis K-26 aus Stufe 0 ein (Bericht
`docs/perf/live-tv-stufe-0.md` Abschnitt 8, LTV-024 Punkt 4). Abschnitt 4.4 listet jede Festlegung mit Art,
Berührtem, Grund und Fundstelle; Abschnitte 3 und 4.3 nennen, was offen bleibt.

## 1. Vorgaben aus dem Auftrag

Diese Punkte hat Marco im Auftrag festgelegt. Sie werden nicht mehr gefragt.

| Nr. | Vorgabe | Auftrag |
|---|---|---|
| V-01 | Rangfolge: Senderwechsel, Start, Stabilität, Quellen, Ressourcen, Einrichtung, Zusätze | B 2 |
| V-02 | Quellen: M3U-Datei, M3U- und M3U8-Adresse, einzelne Adresse, Xtream, UDP- und RTP-Multicast, HTTP, HTTPS, HLS, MPEG-TS | B 3 |
| V-03 | Zwei Wege: direkt vom Gerät zur Quelle und Weiterleitung über den Server; einstellbar | A, B 4.1, 4.2 |
| V-04 | Geteilter Empfang: mehrere Zuschauer eines Senders, eine Verbindung zur Quelle | A, B 4.3 |
| V-05 | Verbindungslimit je Anbieter oder Zugang einstellbar | B 4.3 |
| V-06 | Pause mit Zeitversatz; den Speicher stellt das Gerät, nicht dauerhaft der Server | A, B 7 |
| V-07 | Ein kurzer technischer Puffer im Server ist erlaubt | B 7 |
| V-08 | Keine Aufnahme, kein Videorecorder | A, B 8 |
| V-09 | Getaktetes Netz: nur der gewählte Sender, kein Vorladen; unbekanntes Netz gilt als getaktet | A, B 6 |
| V-10 | Vorladen der Nachbarsender ist höchstens eine Option; ein besseres Verfahren geht vor | A, B 5 |
| V-11 | Multicast muss gehen und sich schnell und einfach einrichten lassen | A, B 3 |
| V-12 | ~~Netzpfad je Quelle, auch über VPN~~ entfällt durch LTV-011 | A, B 9 |
| V-13 | EPG aus XMLTV, aus der M3U und aus Xtream; Zuordnung zuerst über `tvg-id`, dann Name, dann von Hand | A, B 10 |
| V-14 | Fehlende Programmdaten bremsen und verhindern keine Wiedergabe | B 10 |
| V-15 | Einrichtung über einen geführten Assistenten; Erweitertes im Hintergrund | A, B 12 |
| V-16 | Aktualisieren einer Quelle erhält Zuordnungen von Hand | B 12 |
| V-17 | Umwandlung nur, wenn nötig | B 3, 14 |
| V-18 | Ziele in Zahlen, gemessen gegen VLC an denselben Quellen; keine Zusage, die sich nicht halten lässt | B 15 |
| V-19 | Zugangsdaten verschlüsselt und nie im Log; kein offener Proxy; Schutz vor SSRF; lokale Quellen nur nach ausdrücklicher Freigabe | B 16 |
| V-20 | Gebaut wird erst nach ausdrücklicher Freigabe des ganzen Konzepts | B 1, 20 |

## 2. Entscheide

| Nr. | Titel | Entscheid | Datum |
|---|---|---|---|
| LTV-001 | Rückgrat des Datenwegs | **A: Strom durchreichen.** Der Server empfängt jeden Sender einmal und reicht den MPEG-TS-Strom unverändert über HTTP weiter, ohne FFmpeg. Ein RAM-Ring von wenigen Sekunden je Sender; ein neuer Zuschauer beginnt am letzten Vollbild. Das Gerät dekodiert selbst. Umwandlung ist die Ausnahme für Geräte ohne passenden Decoder. Verworfen: HLS für alle (B), Low-Latency-HLS (C). In Kauf genommen: keine automatische Anpassung der Bitrate; Bild bis zu einer GOP hinter dem Sender. | 5.12.2026 |
| LTV-002 | Rang der Geräte | **B: Alle drei gleich.** Dieselben Ziele für Senderwechsel und Start gelten an TV-App, Handy-App und Browser. Der Browser dekodiert selbst und bekommt dafür eigene Decoder; eine Umwandlung im Server ist nicht der Regelweg. Gegen die Empfehlung (A: Apps zuerst). In Kauf genommen: grosser Aufwand und höheres Risiko im Browser. Das Verfahren im Browser legt eine eigene Frage fest, nach Nachprüfung der Browser-Fähigkeiten. | 5.12.2026 |
| LTV-003 | Direkt oder über den Server | **A: Server ist Vorgabe.** Jede Quelle läuft über den Server. Den Direktweg schaltet die Verwaltung je Quelle ein, übersteuerbar je Sender. Multicast und Quellen mit Limit laufen immer über den Server. Zwei Ebenen der Einstellung: Quelle und Sender; keine Einstellung je Gerät oder Netz, keine Automatik. Verworfen: Automatik (B), Direkt als Vorgabe (C). | 5.12.2026 |
| LTV-004 | Verfahren für den schnellen Senderwechsel | **A: Der Server hält warm.** Der Server empfängt Nachbarsender und den zuletzt gesehenen Sender im Voraus in den Ring. Zum Gerät fliesst nur der gewählte Sender. Beim Wechsel schickt der Server PAT, PMT und alles ab dem letzten Vollbild als Schub. Das Gerät behält Spieler, Decoder und Verbindung. Beim Durchschalten startet jeder Tastendruck sofort und bricht den vorigen Abruf ab. Das Vorladen im Gerät (Marcos Idee aus dem Auftrag, V-10) wird nicht gebaut. Verworfen: Warmhalten plus Vorladen (B), Vorladen nach Messung (C). | 5.12.2026 |
| LTV-005 | Umfang des Warmhaltens | **A: Feste Regel, ein Schalter je Quelle.** Warm sind je Zuschauer: der Sender davor und danach in seiner Liste, in Schaltrichtung ein Sender weiter, der zuletzt gesehene Sender, der Sender unter dem Fokus in Liste oder Programm und beim Öffnen von Live-TV der zuletzt geschaute Sender. Nachlauf rund 60 Sekunden. Eine Obergrenze für warme Sender am ganzen Server. Quellen mit Limit: warm nur auf freien Plätzen; ein Zuschauer verdrängt einen warmen Sender sofort. Je Quelle der Schalter «Warmhalten», ab Werk ein. Keine Dauersender. Verworfen: «Immer bereit» (B), ab Werk nur Multicast (C). | 5.12.2026 |
| LTV-006 | Spieler in TV-App und Handy-App | **A: Media3 mit Ton-Zusatz.** Media3 bleibt die einzige Engine der Apps. Die App liest den HTTP-Strom selbst über eine eigene Datenquelle, hält den Startpuffer klein und behält den Decoder über den Senderwechsel. Der FFmpeg-Tondecoder für AC-3, E-AC-3 und MP2 wird selbst gebaut. Offen und zu messen: H.264 mit Zeilensprung am Handy, MPEG-2-Bild am Handy, Decoder-Behalten bei verschiedenen Bildraten. Verworfen: libVLC (B), beide Engines (C), erst messen (D). | 5.12.2026 |
| LTV-007 | Wiedergabekette im Browser | **A: MSE plus WASM-Ton.** Der Browser liest den MPEG-TS-Strom per `fetch`, packt im Browser nach fMP4 um und spielt das Bild über MSE im `video`-Element. AAC-Ton geht denselben Weg. AC-3, E-AC-3 und MP2 dekodiert ein WASM-Decoder im Browser und gibt sie über WebAudio aus, mit eigener Driftregelung für den Gleichlauf. Keine Umwandlung im Server. Offen und zu messen: Startzeit von MSE, Zeilensprung, Gleichlauf mit WASM-Ton. MPEG-2-Bild ist im Browser so nicht spielbar; das regelt die Frage zur Umwandlung. Verworfen: eigene WebCodecs-Kette (B), libmedia (C), Ton-Umwandlung im Server (D). | 5.12.2026 |
| LTV-008 | Volles Verbindungslimit | **A: Abweisen und anbieten.** Der Server zählt jede Verbindung je Zugang. Das Limit liest er bei Xtream aus dem Zugang; die Verwaltung kann es übersteuern und trägt es bei anderen Quellen ein. Zuschauer desselben Senders teilen einen Platz. Reihenfolge bei vollem Zugang: erst einen warmen Sender verdrängen, dann denselben Sender aus einer anderen Quelle nehmen, sonst abweisen mit der Liste der laufenden Sender zum Mitschauen. Kein Zuschauer verliert seinen Sender. Verworfen: Rangfolge der Profile (B), der Neueste gewinnt (C). Offen als eigene Frage: «Schaust du noch?» nach langer Zeit ohne Bedienung. | 5.12.2026 |
| LTV-009 | Pause im Gerät | **A: Speichern erst ab Pause.** Beim normalen Schauen speichert das Gerät nichts. Ab Pause läuft der Strom in eine Ringdatei auf dem Gerät weiter (Apps: Zwischenspeicher der App; Browser: OPFS). Danach zeitversetzt weiterschauen, im Gespeicherten spulen, Sprung zu Live. Grenze: 60 Minuten oder der freie Speicher des Geräts mit Reserve; an der Grenze läuft die Wiedergabe von selbst weiter. Senderwechsel und Schliessen der App löschen den Speicher. Browser ohne Dateispeicher: nur kurze Pause im Arbeitsspeicher, klar angezeigt. Kein Zurückspulen ohne vorherige Pause. Verworfen: dauerndes Mitschreiben (B), 60 Sekunden Rückblick im Arbeitsspeicher (C). | 5.12.2026 |
| LTV-010 | Multicast empfangen | **A: Host-Netz, Schnittstelle selbst erkannt.** Der Container läuft im Host-Netz, als Zusatz zur Compose-Datei, den der Updater behält. Der Assistent merkt, wenn der Zusatz fehlt, und zeigt den einen Befehl dazu. Der Server tritt der ersten Gruppe auf allen Karten gleichzeitig bei und nimmt die Karte, auf der Daten ankommen; Auswahl von Hand nur bei Mehrdeutigkeit. Der Import zeigt Zahl und Bereich der Multicast-Sender; eine Bestätigung gibt genau diese Ziele frei. Die Prüfung läuft im Hintergrund länger als 5 Minuten und meldet einen Abriss mit Hinweis auf IGMP-Snooping. Verworfen: eigener Empfänger-Container (B), macvlan (C). | 5.12.2026 |
| LTV-011 | Netzpfad je Quelle (VPN) | **Kein VPN, kein Netzpfad, kein Proxy in Slouchcat.** Marco: «VPN muss der Server nicht können. Die Leute sollen sich einen VPN Provider für die Schweiz oder das Land ihres Wunsches holen.» Auf Rückfrage: «Gar nichts». Der Server holt jede Quelle über sein normales Netz. Wer ein VPN braucht, richtet es ausserhalb ein (Router, Host). Steht der Server im richtigen Land, sind dort gesperrte Sender über die Weiterleitung auch im Ausland sichtbar. **Ändert den Auftrag:** Abschnitt B 9 und die Vorgabe V-12 entfallen. In Kauf genommen: Slouchcat verhindert nicht, dass eine Quelle bei VPN-Ausfall über die normale Leitung geholt wird. Verworfen: eingebautes WireGuard, Proxy-Feld je Quelle, Binden an eine Schnittstelle. | 5.12.2026 |
| LTV-012 | Sendermodell | **A: Eine Senderliste, mehrere Quellen je Sender.** Ein Sender hat Name, Nummer, Logo, Gruppe und Programm und darunter eine oder mehrere Quellen in fester Reihenfolge. Beim Import schlägt der Server bei gleicher `tvg-id` vor, den Eintrag an einen vorhandenen Sender zu hängen; die Verwaltung bestätigt gesammelt. Zusammenlegen und Trennen auch von Hand. Wiedergabe: erste Quelle; bei Ausfall oder vollem Limit die nächste. Favoriten, Nummer und Programm hängen am Sender. Verworfen: ein Eintrag je Quelle (B), Zusammenlegen ohne Bestätigung (C). | 5.12.2026 |
| LTV-013 | Rechte | **A: Schalter je Profil, optional Gruppen.** Je Profil der Schalter «Live-TV». Ohne weitere Angabe sieht das Profil alle Sender; die Verwaltung kann ein Profil auf Sendergruppen beschränken. Profile mit Altersgrenze starten mit Live-TV aus. Die erlaubte Tageszeit des Profils gilt auch für Live-TV; die Grenze für gleichzeitige Streams gilt nicht. Ein nicht erlaubter Sender existiert für das Profil nicht (404). Verwaltung und Einrichtung nur für Administratoren. Verworfen: nur ein Schalter (B), Altersfreigabe je Sender (C). | 5.12.2026 |
| LTV-014 | Programmdaten | **A: XMLTV und Xtream, sieben Tage voraus.** Quellen: Verweis im Kopf der M3U (`url-tvg`, `x-tvg-url`), eigene XMLTV-Adressen, XMLTV-Datei, Programm von Xtream. Mehrere Quellen mit Rangfolge; die erste, die einen Sender kennt, gewinnt. Zuordnung: gleiche `tvg-id` automatisch; eindeutig gleicher Name automatisch und als «nach Name» markiert; alles andere als Vorschlag im Zuordnungs-Assistenten. Zuordnungen von Hand bleiben bei jeder Aktualisierung. Aktualisierung zweimal täglich und beim Import. Gespeichert wird von jetzt bis sieben Tage voraus, nur für Sender der Senderliste. Zeiten als feste Zeitpunkte; Zeitzone und Sommerzeit rechnet das Gerät. Logos aus der M3U, sonst aus den Programmdaten. Kein EIT aus dem Sendesignal. Verworfen: EIT dazu (B), nur Jetzt und Danach (C). | 5.12.2026 |
| LTV-015 | Oberfläche für Zuschauer | **A: Senderliste, Vollbild, Programmraster.** Senderliste: Gruppen als Reiter, «Favoriten» je Profil, je Sender Nummer, Logo, Name, «Jetzt» mit Fortschritt und «Danach»; Reihenfolge und Nummern legt die Verwaltung fest. Vollbild: Senderleiste erscheint beim Wechsel sofort, noch vor dem Bild; Schnellliste über dem Bild; Kanal hoch und runter, Ziffern, «letzter Sender»; Pause, Spulen im Gespeicherten, «Live»; Tonspur und Untertitel. Programmraster: Sender mal Zeit, sieben Tage voraus; Sendung zeigt Titel, Zeit, Beschreibung; laufende Sendung startet den Sender. Nicht dabei: Suche im Programm, Erinnerungen, Bild-in-Bild. Verworfen: erste Fassung ohne Raster (B), Suche und Erinnerungen (C). | 5.12.2026 |
| LTV-016 | Einrichtungsassistent | **A: Ein Feld, dann Automatik; vier Schritte.** (1) Quelle: ein Feld für Adresse oder Datei; der Server erkennt M3U, Xtream, einzelnen Strom und Multicast selbst. (2) Prüfung von selbst: Erreichbarkeit, Protokoll, Zahl der Sender und Gruppen, Stichprobe der Bild- und Tonformate mit Spielbarkeit je Gerät, Programmdaten gefunden und zugeordnet, Limit gelesen, bei Multicast Host-Netz und Netzwerkkarte; Ergebnis als kurze Liste in Grün, Gelb mit Lösung, Rot. (3) Sender: Gruppen wählen, Vorschläge zum Zusammenlegen gesammelt bestätigen, bei Multicast die Ziele bestätigen. (4) Testbild und Speichern. «Erweitert» ist zugeklappt: Limit, Weg, Warmhalten, Kopfzeilen, Programmquellen. Gespeichert wird erst am Schluss; Abbrechen hinterlässt nichts. Verworfen: acht bis zehn Einzelschritte (B), ein Formular ohne Assistent (C). | 5.12.2026 |
| LTV-017 | Formate, die ein Gerät nicht spielen kann | **A: Keine Umwandlung in der ersten Fassung.** FFmpeg kommt in Live-TV nicht vor. Der Server kennt aus der Prüfung die Formate jedes Senders; jedes Gerät meldet, was es dekodieren kann. Nicht spielbare Sender sind auf dem Gerät als «auf diesem Gerät nicht verfügbar» markiert und werden beim Durchschalten übersprungen. Zeilensprung wird durchgereicht, wie er ist. Die Verwaltung sieht je Sender, auf welchen Geräten er spielt. Die Umwandlung beschreibt das Konzept als spätere Stufe; über ihren Bau entscheiden die Formate der echten Quellen. In Kauf genommen: einzelne Sender fehlen im Browser und allenfalls am Handy; Kammstreifen auf manchen Geräten. Verworfen: Umwandlung als Ausnahme von Anfang an (B), erst Quellen prüfen (C). | 5.12.2026 |
| LTV-018 | HLS-Quellen | **A: Ketten, wo es geht; sonst HLS durchreichen.** HLS mit MPEG-TS-Segmenten und Ton im selben Strom: der Server holt Liste und Segmente einmal, wählt die beste Qualität und hängt die Segmente in den Ring; für das Gerät ein Sender wie jeder andere. Alles andere (fMP4, getrennte Tonspuren): der Server holt Liste und Segmente einmal für alle, schreibt die Liste um und reicht HLS durch; das Gerät spielt mit seinem vorhandenen HLS-Spieler. AES-128 löst der Server. Geteilter Empfang und Limit gelten für beide Wege. Der Assistent zeigt den Weg je Quelle. Bei Xtream nimmt der Server immer MPEG-TS. In Kauf genommen: zwei Wege im Gerät; durchgereichte HLS-Sender wechseln langsamer und brauchen für die Pause eine eigene Lösung. Verworfen: nur ketten (B), HLS immer durchreichen (C). | 5.12.2026 |
| LTV-019 | Ziele in Zahlen und Messung | **A: Messstufe vor dem Bau, danach Tor je Stufe.** Vorläufige Ziele im Heimnetz, an allen drei Geräten: warmer Sender Bild in 0,3 s (95 % unter 0,5 s), Ton höchstens 0,2 s danach; kalter Sender höchstens 0,3 s langsamer als VLC am selben Sender; Wiederverbindung nach Abriss in 3 s; vier Stunden ohne Unterbruch an stabiler Quelle. Die Zahlen sind Schätzungen. Stufe 0 (nach Freigabe des Konzepts, vor dem Produktbau) erhebt Formate, Vollbildabstand und Tonformate der echten Quellen, misst VLC als Referenz je Gerät und misst mit einem Wegwerf-Aufbau die Kette Ring, Media3, MSE. Danach gibt Marco die endgültigen Ziele frei. Jede Stufe wird nur abgenommen, wenn die Messung an den echten Geräten im Ziel liegt; eine selbsttätige Messung mit künstlicher Quelle läuft in der CI; Messwerte stehen in `docs/perf`. Verworfen: bauen, dann messen (B), nur Vergleich mit VLC (C). **Am 8.12.2026 in einem Punkt geändert durch LTV-024** (Lesart des Koordinators aus den Punkten 1 und 3 von LTV-024): Die Messstufe endet ohne erfüllte Abnahme, und die Freigabe der endgültigen Ziele wandert von «nach Stufe 0» zur Abnahme von Stufe 1. | 5.12.2026 |
| LTV-020 | Geräte ausserhalb der drei | **A: Nur die drei.** Das Konzept gilt für Browser und PWA, Android-Handy-App und Android-TV-App (auch Google TV). iPhone und iPad erreichen Live-TV über den Browser, soweit Safari es kann (ab iOS 17.1). Fire TV und eine iOS-App bleiben Nicht-Ziele; das Konzept hält fest, was für sie später nötig wäre. Verworfen: Fire TV als viertes Gerät (B), später entscheiden (C). | 5.12.2026 |
| LTV-021 | Stufen | **A: Vier Stufen nach Funktion, je Stufe alle drei Geräte.** Stufe 0: Messung, kein Produktcode. Stufe 1 Kern: Quellen (M3U, einzelne Adresse, Xtream, Multicast, einfache HLS-Quellen), Ring, Durchreichen, Warmhalten, Limit, Ersatzquelle, Assistent, einfache Senderliste, Vollbild mit Senderleiste und Schnellliste, Schalter je Profil, Diagnose-Grundseite; Tor: Ziele für Wechsel und Stabilität erreicht. Stufe 2 Programm: Programmdaten, Zuordnungs-Assistent, «Jetzt» und «Danach», Programmraster, Favoriten, Gruppen je Profil. Stufe 3 Pause: Pause und Zeitversatz im Gerät. Stufe 4 Abrundung: HLS durchreichen, Diagnose-Ausbau, Untertitel im Browser und Teletext (F-2), «Schaust du noch?». Jede Stufe endet mit Messung an echten Geräten, Vorführung auf dev und Marcos Abnahme, bevor die nächste beginnt. Verworfen: Gerät für Gerät (B), ein Wurf (C). | 5.12.2026 |
| LTV-022 | Sammelbestätigung F-1 bis F-13 | **Alle wie vorgeschlagen.** Die dreizehn Festlegungen des Koordinators in Abschnitt 2.1 gelten als Marcos Entscheide. | 5.12.2026 |
| LTV-023 | Sammelbestätigung B-1 bis B-23 | **Alle wie vorgeschlagen.** Die 23 Festlegungen des Koordinators in Abschnitt 4.1 gelten als Marcos Entscheide, so wie sie dort stehen. Die Frage nannte die neun spürbaren Punkte einzeln (B-1, B-3, B-4, B-5, B-6, B-9, B-10, B-21, B-22) und bot an, sie einzeln durchzugehen. | 5.12.2026 |
| LTV-024 | Abschluss der Stufe 0 ohne erfüllte Abnahme | Marco fragte: «Können wir das mit den Tests nicht einfach überspringen?» Der Koordinator legte dar, was ungemessen bleibt, und schlug sechs Punkte vor. Marcos Antwort: «Ja, überspringen». **Die sechs Punkte, wörtlich wie vorgeschlagen und von Marco bestätigt:** (1) «Stufe 0 mit dem Stand vom 7. Dezember schliessen, als neuer Entscheid LTV-024 in deinem Namen.» (2) «Die offenen Messungen in die Abnahme von Stufe 1 verschieben. Dort brauchst du Quellen und Geräte ohnehin.» (3) «Die vorläufigen Ziele gelten weiter.» (4) «Die Befunde K-1 bis K-26 gehen wie vorgeschlagen ins Konzept (Fassung 3). Darin: eigener Name ohne Proxy für unterwegs, geteiltes Bruch-Ziel.» (5) «Der Jurist (A-22) bleibt offen bis vor der ersten Store-Fassung mit dem Ton-Zusatz.» (6) «Danach Bau von Stufe 1. Merge und Tag bleiben auf dein Wort.» **Lesart des Koordinators, nicht Marcos Wort:** Zu (1): Stand vom 7. Dezember heisst der zweite Nachtrag des Berichts `docs/perf/live-tv-stufe-0.md`; die Akzeptanzkriterien AK-0-1 bis AK-0-5 sind nicht erfüllt und gelten damit als erlassen. Zu (2): Die offenen Messungen stehen in `14` Abschnitt 6, «Aus Stufe 0 verschoben». Zu (3): Die vorläufigen Ziele aus `14` Abschnitt 1 gelten als Bauziele und werden mit der Messung an den echten Geräten bei der Abnahme von Stufe 1 endgültig bestätigt. Zu (4): Befund K-15 (eigener Name) und Befund K-1 (geteiltes Ziel) im Bericht, Abschnitt 8. **Folge für LTV-019 (Lesart des Koordinators aus (1) und (3)):** Die Messstufe endet ohne erfüllte Abnahme, und die Freigabe der endgültigen Ziele wandert von «nach Stufe 0» zur Abnahme von Stufe 1. Alles andere aus LTV-019 bleibt: Tor je Stufe, Messung an echten Geräten, Messung in der CI, Messwerte in `docs/perf`. **In Kauf genommen** (so hat es der Koordinator vor der Antwort gesagt): Bis zur Abnahme von Stufe 1 ungemessen bleiben die Formate der echten Sender (MPEG-2-Bild, Zeilensprung, Tonformate, Vollbildabstand), mit dem Risiko, dass einzelne echte Sender am Ende nicht spielen; VLC als Referenz je Gerät (das Ziel «höchstens 0,3 s langsamer als VLC» hat bis zur Abnahme keinen Vergleichswert); die echten Geräte (vier Stunden in den Apps, Verstärker, Safari); das Verhalten des Anbieters bei schnellen Verbindungen (A-19); Firefox (der Gleichlauf mit WASM-Ton hält dort bisher nicht). Verworfen (Lesart des Koordinators: die Alternative zum Überspringen): Stufe 0 an echten Quellen und Geräten abschliessen. | 8.12.2026 |

### 2.1 Festlegungen F-1 bis F-13 (von Marco am 5.12.2026 gesammelt bestätigt, LTV-022)

| Nr. | Festlegung |
|---|---|
| F-1 | **Tonspuren:** Alle Tonspuren werden durchgereicht. Das Gerät wählt nach der Sprache des Profils. Die Wahl im Vollbild wird je Sender gemerkt. |
| F-2 | **Untertitel:** DVB-Untertitel in den Apps ab Stufe 1. Browser und Teletext in Stufe 4, falls die Quellen sie führen (zeigt Stufe 0). |
| F-3 | **Störung:** Das letzte Bild bleibt stehen. Der Server verbindet selbst neu. Nach 3 s nimmt er die Ersatzquelle, falls es eine gibt. Nach 10 s zeigt das Gerät «Sender im Moment nicht erreichbar»; der Versuch läuft weiter. Nach 15 s ohne Daten beendet ein Wächter den Abruf; kein hängender Spieler. |
| F-4 | **«Schaust du noch?»:** nur bei Quellen mit Limit, nach 4 Stunden ohne Bedienung, 60 Sekunden Frist. |
| F-5 | **Getaktetes Netz:** Zum Gerät fliesst immer nur der gewählte Sender; es gibt nichts zu erkennen. Pause im Mobilnetz lädt weiter und zeigt einmal einen Hinweis. |
| F-6 | **Diagnose:** Seite mit Zustand je Sender (kalt, warm, läuft), Quelle, Bitrate, Paketfehler, Zuschauer, belegte Plätze, letzte Fehler, gemessene Zeit bis Bild. |
| F-7 | **Sicherheit:** Zugangsdaten verschlüsselt, nie im Log. Geräte bekommen nur die Senderkennung, nie die Adresse der Quelle (Ausnahme Direktweg). Quellen im Heimnetz nur nach Bestätigung im Assistenten. Grössenschranken für Listen und Programmdaten. |
| F-8 | **Direktweg:** nur in den Apps. Der Browser nimmt immer den Server. |
| F-9 | **Ring:** zwei Vollbildabstände, mindestens 3 s, höchstens 16 MB je Sender, nur Arbeitsspeicher. Höchstens 12 warme Sender am Server ab Werk. |
| F-10 | **Bild beim Wechsel:** Die Senderleiste erscheint sofort. Das alte Bild bleibt abgedunkelt stehen, bis das neue da ist. |
| F-11 | **Quellen aktualisieren:** täglich und von Hand. Neue Sender gewählter Gruppen kommen dazu. Verschwundene werden ausgeblendet, nicht gelöscht. |
| F-12 | **Protokolle:** HTTP, HTTPS, HLS, UDP und RTP (auch mit fester Absenderadresse). Nicht dabei: RTSP, SRT, RTMP. |
| F-13 | **Repo:** neue Frage im Entscheidungsprotokoll, ein ADR, Regel 11 geändert bei Freigabe; eigene Tabellen nur unter `internal/live`; Log-Schwärzung erweitert. |

Zu F-7: In der Frage an Marco stand «Senderkennung und kurzlebiges Token». `04-architektur.md` Abschnitt 6 nimmt statt eines Tokens in der Adresse die bestehende Sitzung (Cookie oder Bearer). Das ist B-13 in Abschnitt 4; Marco hat es mit LTV-023 bestätigt.

Zu LTV-013: Die Frage nannte eine «erlaubte Tageszeit des Profils». Die gibt es im Produkt nicht; es gibt das
tägliche Schauzeit-Limit (K-5). Die Berichtigung ist B-4 in Abschnitt 4; Marco hat sie mit LTV-023 bestätigt.

Zu F-2 und LTV-021: «Untertitel» in Stufe 4 meint Untertitel im Browser und Teletext. DVB-Untertitel in den Apps kommen mit Stufe 1.

Zu F-2 und B-18 seit LTV-024: Was dort «Stufe 0» zeigen oder messen soll (Untertitel in den Quellen, Halt
und Neuabruf bei Tondurchleitung), leistet jetzt die Abnahme von Stufe 1 (`14` Abschnitt 6, «Aus Stufe 0
verschoben»). Der Wortlaut der beiden Entscheide bleibt.

## 3. Offene Punkte

Das Interview zu den Grundlagen ist abgeschlossen (LTV-001 bis LTV-023). Stufe 0 ist seit dem 8. Dezember
2026 geschlossen (LTV-024). Offen bleibt, was sie nicht messen konnte; das misst jetzt die Abnahme von Stufe 1:

| Punkt | Wo es entschieden wird |
|---|---|
| Endgültige Ziele in Zahlen, samt Zielvorrat | Marcos Bestätigung bei der Abnahme von Stufe 1, nach der Messung an den echten Geräten (Lesart des Koordinators aus LTV-024 Punkt 3, ändert LTV-019); bis dahin gelten die vorläufigen Ziele als Bauziele |
| Umwandlung für MPEG-2-Bild und Zeilensprung | sobald die echten Quellen erhoben sind, spätestens bei der Abnahme von Stufe 1, anhand ihrer Formate (LTV-017, LTV-024) |
| Untertitel im Browser und Teletext | sobald die echten Quellen erhoben sind, spätestens bei der Abnahme von Stufe 1 (F-2, LTV-024) |
| Jurist für die drei Lizenzfragen zum Ton-Zusatz (A-22) | vor der ersten Store-Fassung der Apps mit dem Ton-Zusatz (LTV-024) |
| Verhalten des Anbieters bei schnellen Verbindungen und seine Karenz (A-19) | Messung am echten Zugang nur mit Marcos Wort; ohne es gelten die Vorgaben aus `04` Abschnitt 3.5 |
| Firefox mit WASM-Ton (A-09, LTV-007) | Abnahme von Stufe 1 (AK-1-29): zuerst klären, ob die Wegwerf-Seite falsch gemessen hat; hält der Gleichlauf im Produkt nicht, geht die Frage zu LTV-007 an Marco |
| Tondurchleitung bei langem Vollbildabstand (B-18) | Abnahme von Stufe 1 (AK-1-27); B-18 bleibt unverändert, siehe 4.3 |
| Grenzen und Lesart der Programmdaten (Befunde K-13 und K-14 aus Stufe 0) | vor dem Bau von Stufe 2, an echten Dateien (`08` Abschnitt 14) |
| Fire TV | Nicht-Ziel; bei Bedarf eine eigene Frage (LTV-020) |

## 4. Festlegungen des Koordinators (4.1 von Marco am 5.12.2026 gesammelt bestätigt, LTV-023)

Drei unabhängige Prüfungen haben das Konzept gelesen (`anhang/pruefung-1` bis `-3`). Ihre Befunde sind in
Fassung 2 aller Papiere eingearbeitet; die Beschlüsse dazu stehen in `anhang/pruefung-4-umsetzung.md`
(R-01 bis R-16). Eine vierte, unabhängige Gegenprüfung hat Fassung 2 gelesen
(`anhang/pruefung-5-gegenpruefung.md`); ihre 25 Befunde sind behoben, und die Punkte B-19 bis B-23 stammen
aus ihr. Kein Entscheid von Marco wurde aufgehoben. Was hier steht, hat der Koordinator festgelegt.
Die Punkte B-1 bis B-23 in Abschnitt 4.1 hat Marco am 5. Dezember 2026 gesammelt bestätigt («Alle wie
vorgeschlagen», LTV-023); sie gelten als seine Entscheide. Die technischen Vorgaben in Abschnitt 4.2 bleiben
Festlegungen des Koordinators: Es sind Zahlen und Grenzen, die nach LTV-024 die Abnahme von Stufe 1 an den
echten Quellen und Geräten misst, und über die Ziele hat Marco nach LTV-019 und LTV-024 das letzte Wort.

### 4.1 Punkte, die einen Entscheid berühren oder das Verhalten spürbar ändern

| Nr. | Festlegung | Berührt | Warum | Fundstelle |
|---|---|---|---|---|
| B-1 | **Vorrat und Abspieltempo.** Jedes Gerät hält einen Zielvorrat (Kandidat 1,0 s) und regelt ihn über das Abspieltempo zwischen 0,98 und 1,02. Das erste Bild kommt so früh wie bisher. Der Strom beginnt am neuesten Vollbild, das mindestens 500 ms hinter dem Kopf des Rings liegt, nicht am allerletzten: So ist beim Start schon Vorrat da. | LTV-001, LTV-004, LTV-019 | Ohne Regelung wäre der Vorrat je Wechsel zufällig, und die Uhren von Sender und Gerät liefen auseinander: Stocken nach ein bis drei Stunden. | `05` 5, `04` 3.3, `06` |
| B-2 | **Bruchregel.** Jeder Bruch im Strom (Störung, Ersatzquelle, neues Format, zu langsame Leitung) beendet die Antwort; das Gerät stellt sofort einen neuen Abruf. Der Server ändert kein Paket. Nach 5 Minuten Störung endet der Versuch, bis jemand eine Taste drückt. | F-3 (Mechanik; alle Zusagen bleiben) | Media3 liest nach der ersten PMT keine weitere und beachtet das Bruch-Kennzeichen nicht (am Bytecode geprüft). Ein neuer Abruf geht auf allen Geräten und ist so schnell wie ein Senderwechsel. | `12` 2, `04` 4 |
| B-3 | **Zugang und Platz.** Der Platzzähler hängt am Zugang (Host und Benutzer), nicht an der Quelle. Wer umschaltet, übergibt seinen Platz und wird nie gegen sich selbst abgewiesen. Der Server wartet nicht vorsorglich, sondern nur nach einer Abweisung des Anbieters. Bei Limit 1 ist nie ein Sender warm; jeder Wechsel ist dort kalt. | LTV-005, LTV-008, LTV-019 | Sonst bekäme ein einzelner Zuschauer mit Limit 1 «Alle Plätze belegt» beim eigenen Umschalten. | `04` 3.5, `05` 2.2 |
| B-4 | **Schauzeit statt Tageszeit.** Das tägliche Schauzeit-Limit des Profils gilt für Live-TV, und Live-Minuten zählen darauf. | LTV-013 (Wortlaut berichtigt) | Die «erlaubte Tageszeit» aus der Frage gibt es im Produkt nicht. Ohne Zählung umginge ein Kinderprofil sein Limit über Live-TV. | `11` S-25, `04` 6 |
| B-5 | **Testbetrieb.** Auf test und dev ist der Empfang für Zugänge mit Zugangsdaten oder Limit gesperrt. Für die Vorführung auf dev und die Abnahme auf test öffnet ihn nur ein Schalter der Umgebung (`SLOUCHCAT_SANDBOX_LIVE=receive`); diese Instanz belegt dann Plätze des Zugangs. | Regel 13, ADR 0057, Konzept 29 | test und dev tragen die Zugänge von produktiv, zählen aber für sich. Zusammen überschritten sie das Limit: Abweisung zuhause oder Sperre beim Anbieter. | `11` S-50 |
| B-6 | **Direktweg enger.** Nur über TLS, nicht für Xtream-Quellen, nicht für Profile mit Altersgrenze. Ausschalten widerruft nichts. | LTV-003, F-8 | Die Zugangsdaten eines Xtream-Zugangs öffnen den ganzen Zugang ausserhalb von Slouchcat und am Platzzähler vorbei. | `11` S-06, `04` 7 |
| B-7 | **Host-Netz.** Der Zusatz bindet den Server an eine Adresse und nimmt Caddy mit ins Host-Netz. Der Updater bleibt in seinem Netz und veröffentlicht seinen Port nur auf 127.0.0.1. In der unsicheren Kombination startet der Server nicht. | LTV-010 | Im Host-Netz hörte der Server sonst auf jeder Karte, auch im Netz des Fernsehanbieters, und HTTPS-Profil und Updater brächen. | `11` S-51, `07` 6.1 |
| B-8 | **Warmhalten ohne Sturm.** Bei HTTP-Quellen wirkt ein Warmwunsch erst nach 500 ms Verweilen; je Zugang höchstens zwei neue Verbindungen je Sekunde; trägt eine Adresse Zugangsdaten ohne lesbares Limit, gilt Limit 1, bis die Verwaltung es einträgt. Multicast bleibt sofort. | LTV-005 | Viele Anbieter sperren bei schnellem Auf- und Abbau von Verbindungen. | `05` 2.2, `04` 3.5 |
| B-9 | **300 ms bei kalten Sendern mit Limit.** Das Gerät wartet 300 ms auf einen weiteren Tastendruck, bevor es einen kalten Sender eines Zugangs mit Limit abruft. | LTV-004 (Ausnahme zu «jeder Tastendruck sofort») | Sonst entsteht beim Durchschalten je Sender eine Verbindung zum Anbieter. | `05` 3 |
| B-10 | **Nicht unterstützt:** Ströme mit mehreren Programmen, Pakete zu 192 oder 204 Byte, verschlüsselte Ströme, `udp://` ohne `@` (Empfang an einem Port ohne Multicast-Gruppe) und IPv6-Multicast. Der Assistent meldet sie. | V-02, F-12, LTV-016 | Selten; die ersten drei bräuchten Umschreiben des Stroms, die letzten zwei eigene Netzregeln. | `04` 3.1, `07` 2 und 6.5 |
| B-11 | **Ring bis 48 MB in Ausnahmen;** alle Ringe zusammen höchstens 512 MB. Passt ein Vollbildabstand auch in 48 MB nicht, startet der Sender ohne Startbild (wie kalt). | F-9 (verfeinert) | 16 MB halten bei hoher Bitrate und langem Vollbildabstand kein Startbild. | `04` 3.2 |
| B-12 | **Tonspur merkt das Gerät,** nicht der Server. | F-1 (Ort offen gelassen) | Keine Tabelle und keine Operation dafür; die Wahl hängt ohnehin an den Decodern des Geräts. | `06` 1 |
| B-13 | **Sitzung statt Token in der Adresse.** Der Strom nutzt die bestehende Anmeldung (Cookie oder Bearer). | F-7 (Wortlaut der Frage) | Kein Geheimnis in einer Adresse, kein Aufruf vor dem ersten Bild. | `04` 6 |
| B-14 | **«Schaust du noch?» stellt nur das Gerät.** Der Server schliesst nicht selbst. | F-4 | Keine zusätzliche Operation; ein aktiver Zuschauer wird nie vom Server getrennt. | `12` 3 |
| B-15 | **Hauptschalter «Live-TV» ab Werk aus;** bei «aus» antwortet jede Operation für Zuschauer 404. | F-13, Regel 11 | Rückfall ohne Rückbau: Ausschalten genügt. | `15` 4, `10` 4.1 |
| B-16 | **Hinweis «Kein VPN in Slouchcat»** unter «Erweitert» und bei nicht erreichbarer Quelle. | LTV-011 («Gar nichts») | Nur ein Satz in der Oberfläche; keine Funktion. | `07` 8, `09` |
| B-17 | **Ziele im Heimnetz werden in Schritt 2 des Assistenten bestätigt,** nicht in Schritt 3. Vor der Bestätigung ruft der Server kein Ziel im Heimnetz ab, das nur aus dem Inhalt einer Liste stammt. | LTV-016 (Reihenfolge), LTV-010 | Sonst liesse eine fremde Liste den Server Adressen im Heimnetz abrufen, bevor jemand zugestimmt hat. | `09` 2.1, `11` S-15 |
| B-18 | **Tondurchleitung an einen Verstärker:** Dort lässt sich das Abspieltempo nicht regeln. Das Gerät hält an, wenn der Vorrat leer ist, und ruft mit grösserem Vorrat neu ab. Stufe 0 misst, wie oft das geschieht. | B-1, LTV-006 | Durchgeleiteter Ton (AC-3 an den Verstärker) kann nicht gedehnt werden. | `06` 1.3, `14` A-25 |
| B-19 | **AC-3 und E-AC-3 im Browser über MSE, wo der Browser es kann.** Der WASM-Decoder bleibt für alle anderen Fälle. | LTV-007 (Zusatz) | Wo der Browser den Ton selbst dekodiert, hält er Bild und Ton von sich aus gleich und braucht weniger Rechenzeit. | `06` 3 |
| B-20 | **WASM-Ton in Stereo.** Mehrkanalton mischt der Decoder im Browser herunter. Die Apps sind nicht betroffen. | F-1, LTV-007 | Mehrkanal über WebAudio ist je Browser verschieden und für den Start nicht nötig. | `06` 3.1 |
| B-21 | **Handy-App nur im Vordergrund.** Kein Bild-in-Bild, kein Ton im Hintergrund. Wer die App verlässt, beendet den Abruf sofort, und die gespeicherte Pause wird gelöscht. | LTV-015, LTV-009 | Gibt den Platz beim Anbieter sofort frei und lädt nichts, was niemand sieht. | `06` 2.2 |
| B-22 | **Durchgereichtes HLS: Pause nur 30 bis 60 Sekunden** (Puffer des Spielers und Segmente im Server). Die lange Pause aus LTV-009 gibt es dort nicht. | LTV-018, LTV-009 | Der HLS-Spieler des Geräts lässt sich nicht an das Pausenband hängen; eine eigene Lösung wäre ein zweiter Spielerweg. | `06` 4.3, `15` Stufe 4 |
| B-23 | **Hinweis «Die Pause lädt im Mobilnetz weiter» nur, wo das Gerät das Netz erkennt:** in den Apps und im Browser nur in Chromium auf Android. Sonst erscheint kein Hinweis. | F-5 (verengt) | Kein anderer Browser meldet die Netzart. | `06` 3.2, `09` 4.4 |

### 4.2 Technische Vorgaben und Zahlen

Die vollständige Liste steht in `anhang/pruefung-3-vollstaendigkeit.md` Abschnitt 4 (K-001 bis K-117). Sie
enthält Grenzen (Grössen, Fristen, Obergrenzen), Lesarten von Listen und Programmdaten, Pfade der Seiten,
Namen von Tabellen und Operationen, Messverfahren und Abnahmekriterien. Fassung 2 ändert daran:

| Nr. | Stand in Fassung 2 |
|---|---|
| K-015, K-016, K-017 | entfallen oder ersetzt durch B-2 und B-14 |
| K-006, K-018 | ersetzt durch B-3 (Karenz nur nach Abweisung; Limit nie unter 1) |
| K-021 | ersetzt durch B-1 |
| K-025 | entfällt (B-3) |
| K-027 | B-9 |
| K-034 | umbenannte Einträge sind nur noch ein Vorschlag zum Zusammenlegen |
| K-044 | Freigaben je Ziel mit Protokoll; Multicast höchstens `/24`, HTTP nur einzelne Adresse und Port (`11` S-12) |
| K-059 | Logos in Go verarbeitet, ohne FFmpeg, mit Pixelgrenze (`11` S-43) |
| K-078 | 404 (B-15) |
| K-082 | B-12 |
| neu | alle Massnahmen S-01 bis S-61 in `11` Fassung 2; Zeitbasis PCR und HLS-Kette zwei Segmente vor dem Ende (`04` 3.1, 3.2); keine Reserveverbindung (`04` 3.3); Job `live.sources.refresh` 03:30 bis 04:30 |

Alle Zahlen darin sind Vorgaben, bis die Abnahme von Stufe 1 sie an den echten Quellen und Geräten misst
(LTV-024); LTV-019 und LTV-024 geben Marco das letzte Wort über die Ziele.

### 4.3 Was noch offen bleibt

- ~~Die echten Quellen für Stufe 0 (Marco: «welche ich dir danach gebe»).~~ Stufe 0 ist ohne sie geschlossen
  (LTV-024, 8. Dezember 2026). Die echten Quellen und Geräte braucht jetzt die Abnahme von Stufe 1
  (`15-stufen.md`, Stufe 1, «Braucht von Marco»).
- Der Jurist für die drei Lizenzfragen (A-22): vor der ersten Store-Fassung der Apps mit dem Ton-Zusatz
  (LTV-024).
- A-19 (Verhalten des Anbieters bei schnellen Verbindungen, Karenz): nur mit Marcos Wort und in kleinen
  Schritten am echten Zugang.
- **Firefox mit WASM-Ton** (offenes Risiko): Der Gleichlauf hielt am Aufbau in vier von fünf Läufen nicht,
  nach einem kalten Start in 1 von 180 Starts; die Ursache ist ungeklärt. Bei der Abnahme von Stufe 1 wird
  zuerst geklärt, ob die Wegwerf-Seite falsch gemessen hat. Hält der Gleichlauf im Produkt nicht, geht die
  Frage zu LTV-007 an Marco (AK-1-29, `06` Abschnitt 6).
- **B-18 bei langem Vollbildabstand** (Widerspruch, nicht gelöst): Mit Tondurchleitung ruft das Gerät bei
  Zielvorrat plus 2 s neu ab. Ein neuer Abruf beginnt aber mit einem Vorrat bis Vollbildabstand plus 0,5 s.
  Ab rund 2,5 s Vollbildabstand (bei Zielvorrat 1,0 s) liegt er damit gleich wieder über der Grenze, und das
  Gerät ruft immer wieder neu ab. B-18 ist Marcos Entscheid und bleibt unverändert. Gemessen wird es bei der
  Abnahme von Stufe 1 an der TV-Box mit Verstärker (AK-1-27); hält es nicht, braucht es Marcos Wort
  (`06` Abschnitte 1.3 und 6).
- Befunde K-13 und K-14 aus Stufe 0 (Grenzen und Lesart der Programmdaten): vor dem Bau von Stufe 2 an echten
  Dateien festlegen (`08` Abschnitt 14).
- ~~Die Freigabe des ganzen Konzepts (V-20). Vorher wird nichts gebaut, auch kein Messaufbau.~~ Erteilt am
  5. Dezember 2026, Marcos Worte: «Konzept freigegeben. Bitte entwickle autonom ohne mich.» und «mache alles
  100% autonom» (Frage 39 im Entscheidungsprotokoll).

### 4.4 Festlegungen der Fassung 3 (Befunde aus Stufe 0)

Fassung 3 vom 8. Dezember 2026 arbeitet die Befunde K-1 bis K-26 aus dem Bericht der Stufe 0 ein
(`docs/perf/live-tv-stufe-0.md` Abschnitt 8), wie LTV-024 Punkt 4 es verlangt. Die Befunde heissen hier immer
«Befund K-n aus Stufe 0»; sie sind nicht dieselben wie die technischen Vorgaben K-001 bis K-117 in Abschnitt
4.2. Kein Entscheid von Marco ist aufgehoben; LTV-019 ist nur in dem Punkt geändert, den LTV-024 nennt. Die
Spalte «Art» sagt, woher die Festlegung kommt: «LTV-024» heisst Marcos Wort; «Festlegung des Koordinators (Fassung 3), bei der Abnahme von Stufe 1 an echten Geräten zu messen» heisst: vom Koordinator
vorgegeben; «Festlegung des Koordinators (Fassung 3)» ohne Zusatz heisst: technische Vorgabe nach dem
Vorschlag des Berichts, mit den genannten Zahlen; «offen» heisst: nicht festgelegt, mit Ort der Klärung.

Die Werte zu K-8, K-22, K-23 und K-26 hat der Koordinator Marco nach seinem Ja genannt («Passt dir eine
nicht, sag es; sonst gelten sie»); Marco hat darauf nicht geantwortet. Sie sind nicht von Marco bestätigt.

| Befund | Festlegung | Art | Berührt | Warum | Fundstelle |
|---|---|---|---|---|---|
| K-1 | Ziel nach einem Bruch geteilt: ohne neuen Inhalt (langsamer Zuschauer) wie ein warmer Sender; mit neuem Inhalt (neue PMT, Wechsel der Quelle, Ersatzquelle) höchstens ein Vollbildabstand | LTV-024 | R-02, B-2 (Ziel, nicht Mechanik) | Nach neuem Inhalt liegt kein gültiges Vollbild im Ring | `14` 1.1, AK-1-15, `04` 3.3, `12` 2, `06` 1.2, `03` NA-008 |
| K-2 | Nach 5 Minuten Störung endet ein wartender Abruf ohne Daten; der Server merkt sich je Gerät, dessen Abruf er so beendet hat, ein einmaliges `503 live_source_down`, höchstens 60 s (so lang wie der Nachlauf); der nächste Abruf danach startet den Sender neu | Festlegung des Koordinators (Fassung 3); 60 s und «je Gerät, einmal» eigene Wahl | B-2 (bleibt: «bis jemand eine Taste drückt») | Ein Kopf mit 200 lässt kein 503 mehr zu; je Gerät und einmal, damit der Tastendruck danach wirkt und Geräte, die nicht zuschauten, normal starten | `12` 2, `04` 4, `10` 4.1, `06` 1.2, AK-1-17 |
| K-3 | HLS-Ketten: statt 2 s ohne Nutzpaket gilt 1,5 Zieldauern plus 2 s | Festlegung des Koordinators (Fassung 3) | – | Daten kommen nur einmal je Zieldauer; am Aufbau 30 Minuten ohne falschen Bruch | `04` 4, `12` 1 und 2 |
| K-4 | Startfrist = Vollbildabstand plus 5 s; Vollbildabstand unbekannt: 10 s, also 15 s | Festlegung des Koordinators (Fassung 3); 5 s und 10 s eigene Wahl | – | 5 s sind die bisherige Frist für Verbindung und Beitritt; 10 s ist der längste Abstand in `05` 1 | `04` 4, `05` 4, `12` 3 |
| K-5 | Erster Ringblock 4 MB, einmal ersetzt, wenn er nicht reicht; RAM-Ziel in `04` 9 bleibt unter 300 MB | Festlegung des Koordinators (Fassung 3); 4 MB eigene Wahl | NA-012 | Gemessene Ringe 1,5 bis 6,0 MB; mit 16 MB lag der RSS bei 386 MB | `04` 3.2 und 9, `03` NA-012, AK-1-31 |
| K-6 | Die Senderliste trägt die Bildrate aus der Prüfung; unbekannt heisst: die Prüfung entscheidet ohne Bildrate | Festlegung des Koordinators (Fassung 3); «unbekannt» eigene Wahl | LTV-006 (Mechanik, nicht Zusage) | Media3 liefert aus dem TS-Leser keine Bildrate | `06` 2, `10` 4.1 |
| K-7 | Zähler der vorangestellten PAT und PMT bleiben, wie sie sind; der Sprung ist in `04` genannt | Festlegung des Koordinators (Fassung 3) | – | VLC meldet ihn und spielt weiter | `04` 3.3 |
| K-8 | Unterhalb der Obergrenze kein Sprung, Tempo bis 1,02; bei 8 s Vollbildabstand rund 6 Minuten bis zum Zielvorrat (in Kauf genommen) | Festlegung des Koordinators (Fassung 3), bei der Abnahme von Stufe 1 an echten Geräten zu messen | B-1 (bleibt) | Ein Sprung kann nur auf einem Vollbild landen und bringt bei langem Vollbildabstand den Vorrat nicht näher ans Ziel (Überlegung, nicht gemessen) | `05` 5, `06` 1.3, `14` 1.2, `03` FA-097 |
| K-9 | XMLTV ohne `<channel>` ist ein Fehler; das vorhandene Programm bleibt | Festlegung des Koordinators (Fassung 3) | V-14 | Sonst leert die Datei das Programm ohne Meldung | `08` 4 |
| K-10 | `epg_programmes` bekommt die Spalte `id`, gleich für alle Sprachzeilen einer Sendung | Festlegung des Koordinators (Fassung 3) | – | `GET /live/programmes/{id}` braucht eine Kennung | `10` 3 |
| K-11 | `tvg-shift` wird beim Ausliefern je Sender verschoben (`live_channels.epg_shift`, ab Stufe 2, aus dem Eintrag, über den die Zuordnung läuft); gespeichert wird unverschoben | Festlegung des Koordinators (Fassung 3); Spalte und Herkunft eigene Wahl | – | Zwei Sender mit verschiedener Verschiebung am selben Programmsender | `08` 5, `10` 2 und 3 |
| K-12 | Grenze je Element im Bytestrom vor dem Leser: 1 MiB; darüber gilt die Datei als kaputt | Festlegung des Koordinators (Fassung 3); 1 MiB eigene Wahl, in Stufe 2 an echten Dateien zu prüfen | – | Die Kürzung der Texte begrenzt den Speicher nicht; 1 MiB liegt weit über 4000 Zeichen Beschreibung | `08` 4 und 14 |
| K-13 | Grössengrenzen verpackt, entpackt, unverpackt | offen, Stufe 2 an echten Dateien | – | Packverhältnis der künstlichen Dateien passt nicht zu den Grenzen | `08` 4 und 14 |
| K-14 | «Mehrere Treffer» vor oder nach dem Filter nach Land; Erkennen, dass die Sender nicht voranstehen; kaputte einzelne Einträge | offen, Stufe 2 | – | nicht geregelt | `08` 4, 6 und 14 |
| K-15 | Live-TV von unterwegs über einen eigenen Namen ohne den Proxy eines Inhaltsverteilers, als Regel; Folgen: sichtbare Adresse des Anschlusses, eigenes Zertifikat, Eintrag im eigenen DNS ohne NAT-Loopback | LTV-024 | NA-043 | Die Bedingungen des Inhaltsverteilers erlauben Videoverkehr nicht | `07` 7, `11` S-54, `09` 2.4 und 3, `15` 5 (`docs/INSTALLATION.md`), `03` NA-043, AK-1-34 |
| K-16 | Host-Netz-Zusatz in `COMPOSE_FILE` nach dem Updater-Zusatz; Anleitung und Assistent nennen es | Festlegung des Koordinators (Fassung 3) | B-7 | Sonst löst der Server die Adresse des Updaters nicht auf | `07` 6.1, `11` S-51, `09` 2.3, `15` 5 |
| K-17 | Platzhalter für das Ziel in der offiziellen `Caddyfile`; die Datei ins Manifest des Updaters | Festlegung des Koordinators (Fassung 3) | B-7 | Das Ziel steht in der `Caddyfile`; ohne Manifest keine Korrektur | `07` 6.1, `11` S-51, `15` 5 |
| K-18 | Caddy im Zusatz mit `admin off` und `default_bind` auf der Heimnetz-Adresse | Festlegung des Koordinators (Fassung 3) | B-7 | Admin-Schnittstelle ohne Anmeldung; Caddy hörte im IPTV-VLAN | `07` 6.1, `11` S-51, `15` 5 |
| K-19 | Updater auf `127.0.0.1` nur durch das Token geschützt; in die Begründung von S-51 aufgenommen | Festlegung des Koordinators (Fassung 3) | B-7 | stand nicht in S-51 | `11` S-51, `07` 6.1 |
| K-20 | Neue `MediaSource`, wenn sich die Spurmenge ändert; `currentTime` erst setzen, wenn jede `SourceBuffer` Daten des neuen Senders hat | Festlegung des Koordinators (Fassung 3) | R-10 | Chromium verweigert `addSourceBuffer` nach dem ersten Anhängen und hängt sonst | `06` 3, `13` 4.3 |
| K-21 | Browser beginnt am IDR-Bild; ein Dekodierfehler vor dem ersten Bild heisst «warten auf das nächste Vollbild»; an echten Sendern nachmessen | Festlegung des Koordinators (Fassung 3) | R-04 | Ein Drittel der Starts mit offenen Bildgruppen endete in Chromium mit einem Dekodierfehler | `06` 3, `04` 3.2, `13` 4.3, AK-1-28 |
| K-22 | Bildstelle zählt nicht weiter, solange das Bild steht; der Ton wartet mit dem Bild. Ziel kalter Start mit WASM-Ton: Ton höchstens 1,1 s nach dem ersten Bild. NA-002 (0,2 s) bleibt für die belegten Fälle | Festlegung des Koordinators (Fassung 3), bei der Abnahme von Stufe 1 an echten Geräten zu messen | NA-002, LTV-019 | Gemessen 0,81 bis 1,05 s in Chromium; 0,2 s hält kalt in keiner Variante. Offen: ob ein kalter Start ohne Unterbrechung den warmen Wert erreicht | `06` 3.1, `05` 3, `14` 1.1, AK-1-30, `03` NA-002 |
| K-23 | `video.playbackRate` insgesamt 0,98 bis 1,02; sonst hartes Neuausrichten ab 250 ms | Festlegung des Koordinators (Fassung 3), bei der Abnahme von Stufe 1 an echten Geräten zu messen | B-1 (bleibt unverändert) | Zieltempo und Verstellung ergaben zusammen 0,96 bis 1,04 | `06` 3.1, AK-1-30 |
| K-24 | Eigener Bau `avdec.wasm` aus FFmpeg (MP2, AC-3, E-AC-3) als eigene Datei; fertige Pakete nur für die Messung | Festlegung des Koordinators (Fassung 3) | LTV-007, A-22 | `mpg123-decoder` bettet sein WASM ein; Auflage «eigene, austauschbare Datei» | `06` 3.1, `11` S-61, `13` 4.3 und 4.4, `15` 5 |
| K-25 | Der Updater ersetzt `compose.yaml` und `compose.updater.yaml`, beide mit Sicherung | Berichtigung | – | Satz stimmte nicht | `07` 6.1, `15` 5 |
| K-26 | Obergrenze Zielvorrat plus 15 s; darüber neuer Abruf am Kopf, zählt als Unterbrechung, wird gemeldet; nicht bei Pause und Zeitversatz (Stufe 3) | Festlegung des Koordinators (Fassung 3), bei der Abnahme von Stufe 1 an echten Geräten zu messen | B-1, B-18 | Ein zu langsames Gerät liess das Band am Aufbau auf 145 s wachsen; 15 s liegt über dem grössten erwarteten Startvorrat (Vollbildabstand bis 10 s nach `05` Abschnitt 1, plus 0,5 s; am Aufbau gemessen bis 8 s) | `06` 1.3 und 4.1, `05` 5, `14` 1.1, `03` FA-097 |

Dazu Ergebnisse der Annahmen, die eine Wahl entschieden haben: mpegts.js ist verworfen (A-08), es gilt der
eigene Umpacker (`06` 3, `13` 4.3). Die Zählung der Abfragen bei Xtream (A-19) bleibt offen (Abschnitt 4.3).
