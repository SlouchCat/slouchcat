# Konzept 30: Live-TV (Neukonzeption)

**Stand:** 5. Dezember 2026, Konzeptphase. Das Interview ist abgeschlossen, alle Papiere liegen als Fassung 1
vor. Nichts ist freigegeben, nichts wird gebaut.

Live-TV wird von null neu konzipiert. Das frühere Konzept 28 und sein Bau sind zurückgerollt und binden nichts.
Bis Marco dieses Konzept ausdrücklich freigibt, bleibt Live-TV ein Nicht-Ziel (CLAUDE.md, Regel 11).

Leitsatz des Auftrags: **Speed first. Stability first. Simplicity first.** VLC ist die Referenz.

## Das Konzept in zehn Sätzen

1. Der Server empfängt jeden Sender höchstens einmal und reicht den MPEG-TS-Strom unverändert über HTTP weiter.
2. Es gibt kein FFmpeg, keine Segmente und keine Datei auf der Platte des Servers.
3. Je Sender liegen wenige Sekunden im Arbeitsspeicher; ein neuer Zuschauer beginnt am letzten Vollbild.
4. Der Server hält die Nachbarsender warm; zum Gerät fliesst immer nur der gewählte Sender.
5. Die Geräte dekodieren selbst: die Apps mit Media3, der Browser mit MSE und einem WASM-Tondecoder.
6. Alle drei Geräte haben dieselben Ziele: warmer Sender in 0,3 Sekunden (vorläufig, bis Stufe 0 misst).
7. Mehrere Zuschauer eines Senders teilen eine Verbindung; das Limit je Zugang wird nie überschritten.
8. Die Pause speichert das Gerät, erst ab dem Druck auf Pause, bis 60 Minuten.
9. Eine Quelle richtet man in vier Schritten ein; der Server erkennt Art, Netz, Formate und Programm selbst.
10. Gebaut wird in vier Stufen nach einer Messstufe; jede Stufe wird gemessen und von Marco abgenommen.

## Papiere

| Datei | Inhalt |
|---|---|
| `01-analyse.md` | Ausgangslage: Slouchcat heute, Lehren aus dem alten Bau, Recherche mit Nachprüfung |
| `02-entscheide.md` | Vorgaben aus dem Auftrag, Entscheide LTV-001 bis LTV-022, Festlegungen F-1 bis F-13 |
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
| `anhang/pruefung-*.md` | unabhängige Prüfungen: Architektur, Sicherheit, Vollständigkeit |

## Regeln für dieses Konzept

- Ein Entscheid gilt erst, wenn Marco ihn getroffen hat. Er steht dann in `02-entscheide.md`.
- Was der Koordinator ohne Marcos Wort festlegt, heisst «Festlegung des Koordinators» und steht in
  `02-entscheide.md` Abschnitt 4 zur Bestätigung.
- Aussagen aus der Recherche tragen «belegt» oder «nicht belegt».
- Rohberichte der Analysen liegen ausserhalb des Repos in `.omc/research/live-tv-neu/` (A1, A2, R1 bis R4).
