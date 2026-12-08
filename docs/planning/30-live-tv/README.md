# Konzept 30: Live-TV (Neukonzeption)

**Stand:** 8. Dezember 2026, Fassung 3. Fassung 2 ist **freigegeben am 5. Dezember 2026** (Frage 39 im
Entscheidungsprotokoll, ADR 0058). Das Interview ist abgeschlossen (23 Entscheide). Drei
unabhängige Prüfungen haben Fassung 1 gelesen; ihre Befunde sind in Fassung 2 eingearbeitet. Eine
Gegenprüfung hat Fassung 2 gelesen; auch ihre Befunde sind behoben. Stufe 0 (Messung, kein Produktcode)
ist seit dem 8. Dezember 2026 geschlossen, ohne erfüllte Abnahme, auf Marcos Wort (LTV-024; Bericht
`docs/perf/live-tv-stufe-0.md`). Die offenen Messungen gehören zur Abnahme von Stufe 1. Stufe 1 beginnt;
Stufen 2 bis 4 je erst nach dem Tor der Stufe davor (`15-stufen.md`).

**Fassung 3** vom 8. Dezember 2026: Die Befunde K-1 bis K-26 aus dem Bericht der Stufe 0 sind in die Papiere
eingearbeitet (LTV-024 Punkt 4). Jede Festlegung steht mit Art, Grund und Fundstelle in `02-entscheide.md`
Abschnitt 4.4; die Befunde heissen dort und in allen Papieren «Befund K-n aus Stufe 0» und sind nicht
dieselben wie K-001 bis K-117. Offen bleiben Firefox mit WASM-Ton, B-18 bei langem Vollbildabstand und die
Programmdaten-Befunde K-13 und K-14 (`02` Abschnitte 3 und 4.3).

Marco hat die 23 Festlegungen des Koordinators, die einen Entscheid berühren (B-1 bis B-23), am 5. Dezember
2026 gesammelt bestätigt (LTV-023).

**Offen bei Marco:** die echten Quellen und die Geräte für die Abnahme von Stufe 1 (TV-Box, Handy, iPhone
oder Rechner mit Safari, Verstärker, Messung mit der Kamera gegen VLC), das Wort für A-19 und vor der ersten
Store-Fassung der Apps mit dem Ton-Zusatz der Jurist (A-22).

Live-TV wird von null neu konzipiert. Das frühere Konzept 28 und sein Bau sind zurückgerollt und binden nichts.
Live-TV ist seit der Freigabe im Umfang dieses Konzepts und nur für Stufen mit Baufreigabe kein Nicht-Ziel mehr
(CLAUDE.md, Regel 11).

Leitsatz des Auftrags: **Speed first. Stability first. Simplicity first.** VLC ist die Referenz.

## Das Konzept in zehn Sätzen

1. Der Server empfängt jeden Sender höchstens einmal und reicht den MPEG-TS-Strom unverändert über HTTP weiter.
2. Es gibt kein FFmpeg, keine Segmente und keine Datei im Weg des Stroms.
3. Je Sender liegen wenige Sekunden im Arbeitsspeicher; ein neuer Zuschauer beginnt am letzten Vollbild.
   Jeder Bruch im Strom beendet die Antwort, und das Gerät ruft sofort neu ab.
4. Der Server hält die Nachbarsender warm; zum Gerät fliesst immer nur der gewählte Sender.
5. Die Geräte dekodieren selbst: die Apps mit Media3, der Browser mit MSE und einem WASM-Tondecoder.
6. Alle drei Geräte haben dieselben Ziele: warmer Sender in 0,3 Sekunden (vorläufig; endgültig bestätigt bei
   der Abnahme von Stufe 1, Lesart des Koordinators aus LTV-024).
7. Mehrere Zuschauer eines Senders teilen eine Verbindung; das Limit je Zugang wird nie überschritten.
8. Die Pause speichert das Gerät, erst ab dem Druck auf Pause, bis 60 Minuten.
9. Eine Quelle richtet man in vier Schritten ein; der Server erkennt Art, Netz, Formate und Programm selbst.
10. Gebaut wird in vier Stufen nach einer Messstufe; jede Stufe wird gemessen und von Marco abgenommen. Die
    Messstufe ist ohne erfüllte Abnahme geschlossen; was sie offen liess, misst die Abnahme von Stufe 1.

## Papiere

| Datei | Inhalt |
|---|---|
| `01-analyse.md` | Ausgangslage: Slouchcat heute, Lehren aus dem alten Bau, Recherche mit Nachprüfung |
| `02-entscheide.md` | Vorgaben aus dem Auftrag, Entscheide LTV-001 bis LTV-024, Festlegungen F-1 bis F-13 und B-1 bis B-23 (beide bestätigt), Festlegungen der Fassung 3 (Abschnitt 4.4) |
| `03-anforderungen.md` | funktionale und nichtfunktionale Anforderungen; was bewusst nicht dabei ist |
| `04-architektur.md` | System, Datenweg, Ring, geteilter Empfang, Platzzähler, Zustände, Anmeldung |
| `05-senderwechsel.md` | Warmhalten, Ablauf eines Wechsels, kalter Start, Messpunkte |
| `06-clients.md` | Spieler in den Apps und im Browser, Pause und Zeitversatz je Plattform |
| `07-quellen-und-netz.md` | M3U, Xtream, einzelne Adresse, Multicast, HLS, Zugriff von aussen, kein VPN |
| `08-programm.md` | Programmdaten, Zuordnung, Logos |
| `09-oberflaechen.md` | Assistent, Verwaltung, Ansichten für Zuschauer |
| `10-datenmodell-und-api.md` | Tabellen und Operationen |
| `11-sicherheit-und-rechte.md` | Schutzgüter, Massnahmen, Rechte |
| `12-fehler-und-betrieb.md` | Störungen, Diagnose, Ressourcen |
| `13-technologie.md` | Warum VLC schnell ist; Bewertung der Technologien |
| `14-messung-test-abnahme.md` | Ziele, Messverfahren, Stufe 0, Tests, Abnahmekriterien |
| `15-stufen.md` | Stufen 0 bis 4, Migration, Rückfall, Änderungen am Repo |
| `anhang/auftrag-2026-12-05.md` | Marcos Auftrag im Wortlaut |
| `anhang/pruefung-1-architektur.md` | unabhängige Prüfung von Fassung 1: Kernweg, Clients, Netz, Datenmodell |
| `anhang/pruefung-2-sicherheit.md` | unabhängige Sicherheitsprüfung von Fassung 1 |
| `anhang/pruefung-3-vollstaendigkeit.md` | unabhängige Prüfung von Fassung 1 gegen Auftrag und Entscheide; Liste K-001 bis K-117 |
| `anhang/pruefung-4-umsetzung.md` | Beschlüsse R-01 bis R-16: wie Fassung 2 die Befunde umsetzt |
| `anhang/pruefung-5-gegenpruefung.md` | unabhängige Gegenprüfung von Fassung 2; Befunde behoben nach R-16 |

## Regeln für dieses Konzept

- Ein Entscheid gilt erst, wenn Marco ihn getroffen hat. Er steht dann in `02-entscheide.md`.
- Was der Koordinator ohne Marcos Wort festlegt, heisst «Festlegung des Koordinators» und steht in
  `02-entscheide.md` Abschnitt 4. Berührt sie einen Entscheid, bestätigt Marco sie (B-1 bis B-23: LTV-023).
  Die Festlegungen der Fassung 3 (Abschnitt 4.4) misst die Abnahme von Stufe 1; Marco bestätigt die Ziele
  dort (LTV-024).
- Aussagen aus der Recherche tragen «belegt» oder «nicht belegt».
- Rohberichte der Analysen liegen ausserhalb des Repos in `.omc/research/live-tv-neu/` (A1, A2, R1 bis R4).
