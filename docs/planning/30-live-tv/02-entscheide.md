# 02 Vorgaben, Entscheide und offene Fragen

**Stand:** 5. Dezember 2026. Das Interview läuft; es gibt eine Frage auf einmal.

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

## 3. Noch offene Fragen

Reihenfolge und Zahl können sich im Interview ändern. Die Nummer bekommt eine Frage erst, wenn sie gestellt wird.

| Frage | Hängt ab von |
|---|---|
| Programmdaten: Quellen, Aktualisierung, Zuordnung; EIT aus dem Strom | 012 |
| Oberfläche: Senderliste, Jetzt und Danach, Programmraster; Favoriten und Reihenfolge je Profil | 012, 013 |
| Assistent: Schritte und was er selbst erkennt | 010, 012 |
| Formate, die ein Gerät nicht spielen kann (MPEG-2-Bild, Zeilensprung): Umwandlung im Server oder «hier nicht spielbar» | 006, 007; braucht die Formate der echten Quellen |
| Tonspuren, Untertitel und Teletext | 006, 007 |
| Fehlerbehandlung: Wiederverbinden, Ersatzquelle, was der Zuschauer sieht | 012 |
| «Schaust du noch?» nach langer Zeit ohne Bedienung | 008 |
| Getaktetes Netz: Erkennung, Schalter im Gerät, Pause im Mobilnetz | 004, 009 |
| HLS-Quellen: wie der Server sie in den durchgereichten Strom bringt | 001 |
| Ziele in Zahlen und Messung als Tor; Messaufbau vor dem Bau | 002, 006, 007 |
| Geräte ausserhalb der drei: Fire TV, iPhone als App | 002 |
| Diagnose für die Verwaltung | |
| Umfang der ersten Fassung und Stufen | alle |
| Regeln des Repos: neue Frage im Entscheidungsprotokoll, ADR, Regel 11 | alle |
