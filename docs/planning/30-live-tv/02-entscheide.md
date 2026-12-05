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
| LTV-001 | Rückgrat des Datenwegs | offen, gestellt am 5.12.2026 | |

## 3. Geplante Fragen

Die Reihenfolge baut aufeinander auf. Titel und Zahl können sich im Interview ändern.

**Grundlagen**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-001 | Rückgrat des Datenwegs: Strom unverändert durchreichen oder in HLS umpacken | |
| LTV-002 | Rang der Geräte: an welchem Gerät gelten die Ziele zuerst (TV-App, Handy-App, Browser); Fire TV und iPhone | |
| LTV-003 | Spieler in den Android-Apps: Media3 mit Zusatzdecodern, libVLC oder beide | 001, 002 |
| LTV-004 | Browser: Spieler und Umgang mit Ton und Bild, das der Browser nicht kann | 001, 002 |
| LTV-005 | Direkt oder über den Server: Vorgabe und Ebenen der Einstellung | 001 |

**Senderwechsel**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-006 | Verfahren für den schnellen Wechsel: Start am Vollbild aus dem Ring, Vorladen im Gerät, Warmhalten im Server | 001, 005 |
| LTV-007 | Warmhalten im Server: welche Sender, wie viele, wie lange | 006 |
| LTV-008 | Geteilter Empfang und Limit: was geschieht, wenn der Zugang voll ist | 005 |
| LTV-009 | Ziele in Zahlen und Messung als Tor vor jedem Merge | 002, 006 |

**Zeitversatz und Umwandlung**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-010 | Pause im Gerät: Dauer, Speicherort, Verhalten je Plattform, Grenzen im Browser | 003, 004 |
| LTV-011 | Umwandlung als Ausnahme: wann FFmpeg läuft, geteilt oder je Zuschauer, mit welcher Absicherung | 004 |
| LTV-012 | Tonspuren, Untertitel und Teletext | 003, 004 |

**Netz**

| Nr. | Frage | Hängt ab von |
|---|---|---|
| LTV-013 | Multicast: Netzmodus des Containers und Freigabe von Zielen im Heimnetz | |
| LTV-014 | Netzpfad je Quelle: vorhandene Schnittstelle, Proxy oder WireGuard im Server | 005 |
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
