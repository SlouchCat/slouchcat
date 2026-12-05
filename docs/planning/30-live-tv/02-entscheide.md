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
| V-12 | Netzpfad je Quelle, auch über VPN; nicht der ganze Verkehr des Servers durch das VPN | A, B 9 |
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
| LTV-003 | Direkt oder über den Server | **A: Server ist Vorgabe.** Jede Quelle läuft über den Server. Den Direktweg schaltet die Verwaltung je Quelle ein, übersteuerbar je Sender. Multicast, Quellen mit VPN und Quellen mit Limit laufen immer über den Server. Zwei Ebenen der Einstellung: Quelle und Sender; keine Einstellung je Gerät oder Netz, keine Automatik. Verworfen: Automatik (B), Direkt als Vorgabe (C). | 5.12.2026 |
| LTV-004 | Verfahren für den schnellen Senderwechsel | **A: Der Server hält warm.** Der Server empfängt Nachbarsender und den zuletzt gesehenen Sender im Voraus in den Ring. Zum Gerät fliesst nur der gewählte Sender. Beim Wechsel schickt der Server PAT, PMT und alles ab dem letzten Vollbild als Schub. Das Gerät behält Spieler, Decoder und Verbindung. Beim Durchschalten startet jeder Tastendruck sofort und bricht den vorigen Abruf ab. Das Vorladen im Gerät (Marcos Idee aus dem Auftrag, V-10) wird nicht gebaut. Verworfen: Warmhalten plus Vorladen (B), Vorladen nach Messung (C). | 5.12.2026 |
| LTV-005 | Umfang des Warmhaltens | **A: Feste Regel, ein Schalter je Quelle.** Warm sind je Zuschauer: der Sender davor und danach in seiner Liste, in Schaltrichtung ein Sender weiter, der zuletzt gesehene Sender, der Sender unter dem Fokus in Liste oder Programm und beim Öffnen von Live-TV der zuletzt geschaute Sender. Nachlauf rund 60 Sekunden. Eine Obergrenze für warme Sender am ganzen Server. Quellen mit Limit: warm nur auf freien Plätzen; ein Zuschauer verdrängt einen warmen Sender sofort. Je Quelle der Schalter «Warmhalten», ab Werk ein. Keine Dauersender. Verworfen: «Immer bereit» (B), ab Werk nur Multicast (C). | 5.12.2026 |

## 3. Geplante Fragen

Die Reihenfolge baut aufeinander auf. Titel und Zahl können sich im Interview ändern.

**Grundlagen**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-001 | Rückgrat des Datenwegs: Strom unverändert durchreichen oder in HLS umpacken | |
| LTV-002 | Rang der Geräte: an welchem Gerät gelten die Ziele zuerst (TV-App, Handy-App, Browser); Fire TV und iPhone | |
| LTV-003 | Direkt oder über den Server: Vorgabe und Ebenen der Einstellung | 001 |
| LTV-004 | Spieler in den Android-Apps: Media3 mit Zusatzdecodern, libVLC oder beide | 001, 002 |
| LTV-005 | Browser: Wiedergabekette mit eigenen Decodern | 001, 002 |

**Senderwechsel**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-006 | Verfahren für den schnellen Wechsel: Start am Vollbild aus dem Ring, Vorladen im Gerät, Warmhalten im Server | 001, 003 |
| LTV-007 | Warmhalten im Server: welche Sender, wie viele, wie lange | 006 |
| LTV-008 | Geteilter Empfang und Limit: was geschieht, wenn der Zugang voll ist | 003 |
| LTV-009 | Ziele in Zahlen und Messung als Tor vor jedem Merge | 002, 006 |

**Zeitversatz und Umwandlung**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-010 | Pause im Gerät: Dauer, Speicherort, Verhalten je Plattform, Grenzen im Browser | 004, 005 |
| LTV-011 | Umwandlung als Ausnahme: wann FFmpeg läuft, geteilt oder je Zuschauer, mit welcher Absicherung | 004, 005 |
| LTV-012 | Tonspuren, Untertitel und Teletext | 004, 005 |

**Netz**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-013 | Multicast: Netzmodus des Containers und Freigabe von Zielen im Heimnetz | |
| LTV-014 | Netzpfad je Quelle: vorhandene Schnittstelle, Proxy oder WireGuard im Server | 003 |
| LTV-015 | Ausfall des VPN: sperren oder ausweichen | 014 |

**Sender, Rechte, Programm**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-016 | Sendermodell: Nummern, Gruppen, Favoriten, mehrere Quellen je Sender | |
| LTV-017 | Rechte: wer sieht Live-TV, Sender je Profil, Altersgrenze, Tageszeit, Streamgrenze | 016 |
| LTV-018 | Programmdaten: Quellen, Aktualisierung, Zuordnung, EIT aus dem Strom | 016 |
| LTV-019 | Oberfläche: Senderliste, Jetzt und Danach, Programmraster | 018 |
| LTV-020 | Assistent: Schritte und was er selbst erkennt | 013, 014, 018 |

**Betrieb und Abschluss**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-021 | Fehlerbehandlung: Wiederverbinden, Ersatzquelle, was der Zuschauer sieht | 016 |
| LTV-022 | Getaktetes Netz: Erkennung und Schalter im Gerät | 006 |
| LTV-023 | Diagnose für die Verwaltung | |
| LTV-024 | Umfang der ersten Fassung und Stufen | alle |
| LTV-025 | Regeln des Repos: neue Frage im Entscheidungsprotokoll, ADR, Regel 11 | alle |
