# ADR 0049: Programmdaten in eigener Datei `epg.db`, streamender Parser, eine Zuordnung je Sender

- Status: **angenommen (30. November 2026, Stufe 2)**, auf Grund der Baufreigabe der Stufen 0 bis 6 (dritter
  Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`). Der Zuschnitt folgt
  `docs/planning/28-live-tv/18-umsetzungsplan.md` (Stufe 2, Zeile «Doku»).
- Quelle: Konzept `docs/planning/28-live-tv/` (`09-epg.md` ganz; `07-datenmodell.md` 3.1, 3.5 bis 3.7, 3.10,
  3.11; `08-api.md` 2.10, 2.12; `12-sicherheit.md` 7.1 bis 7.4, SM-13, SM-28 bis SM-30, SM-53, SM-56;
  `17-test-und-abnahme.md` AK-L-104 bis AK-L-119, AK-L-257, AK-L-258, AK-L-347); Marcos Antworten vom
  28. November 2026 in `20-offene-entscheidungen.md`, vor allem E-28-24 (a), E-28-26 (a), E-28-27 (A),
  E-28-28 (A)
- Grundlage: ADR 0046 (Live-TV als eigener Bereich), ADR 0048 (Netzschutz), ADR 0051 (feste Ziele, mit dem
  Nachtrag für EPG-Quellen), ADR 0057 (Testbetrieb)
- Harte Regeln: 2 (Abfragen nur über `visibility`; `live` liest `liveq` und jetzt `epgq`), 5 (Migrationen nur
  vorwärts, hier eine benannte Ausnahme für `epg.db`), 10 (keine Geheimnisse und keine Rohtexte in Logs), 13
  (Wirkung nach aussen nur mit Riegel)

## Kontext

Eine Programmzeitschrift bringt viel mehr Zeilen als der Rest der Datenbank: 10'000 Sender über 7 Tage sind
Millionen Sendungen mit Titeln, Beschreibungen und Kategorien, die eine Quelle jeden Tag neu liefert. Diese Daten
sind nicht wertvoll: Sie kommen beim nächsten Abruf wieder. In `slouchcat.db` hätten sie drei Folgen. Der Import
hielte die eine Schreibverbindung des Servers über Sekunden bis Minuten (`12` RP-8), jede Sicherung und jedes
`VACUUM INTO` vor einer Migration schleppte sie mit, und jede Änderung ihres Schemas wäre eine Migration nach
Regel 5. XMLTV-Dateien kommen ausserdem von Dritten, oft gepackt und gross, manchmal kaputt oder feindlich
(XXE, Bomben, riesige Elemente, `12` SM-28 bis SM-30).

## Entscheid

1. **Eigene Datei `epg.db`** (E-28-24 (a), `07` 3.7): `<cache>/live/epg.db`; liegt der Cache auf einem
   Netzlaufwerk (NFS, SMB: WAL ist dort unsicher), `<config>/live-epg.db`. Eigener Lese- und Schreibpool im
   WAL-Betrieb (`store.OpenEPG`), getrennt von `slouchcat.db`. Was zu einem Sender gehört (Quelle, Zuordnung,
   Erinnerung, Einstellungen), bleibt in `slouchcat.db`; Go verbindet beide Seiten in der Programmzeitschrift
   (keine Abfrage über beide Dateien).
2. **Neubau statt Migration (benannte Ausnahme zu Regel 5):** Das Schema steht eingebettet in
   `server/epgschema/epg.sql` mit `user_version`. Weicht die Fassung ab oder ist die Datei keine Datenbank,
   löscht der Server sie beim Start und baut sie leer neu (`ErrEPGVersion`, Paket `live/epg`); die Quellen
   laden ihre Daten danach neu (Zwischenablage `<cache>/live/epg/source-<id>.bin`). Es gibt für `epg.db` keine
   Migrationen, keine eingefrorenen Stände und keine Sicherung vor einem Neubau.
3. **Nicht in der Sicherung:** Kein Archiv enthält `epg.db` oder `live-epg.db`; `VACUUM INTO` vor Migrationen
   betrifft nur `slouchcat.db`. Eine Sicherung ohne Geheimnisse ersetzt die Adresse einer EPG-Quelle durch den
   Platzhalter `v0:` wie die übrigen Werte von Live-TV (RD-08). Nach einer Wiederherstellung laden die Quellen ihre
   Daten neu; eine hochgeladene Datei muss erneut hochgeladen werden, wenn ihre Zwischenablage fehlt.
4. **Import über eine Bühne, Tausch je Sender und Zeitfenster:** Der Import liest die Datei als Strom in
   `epg_stage` und tauscht dann je Sender und Fenster in kleinen Schreibtransaktionen auf der **eigenen**
   Verbindung. Ein Leser sieht je Sender alt oder neu, nie gemischt (`AK-L-023`). Ein Lauf ohne Sendungen oder mit
   weniger als der Hälfte des heutigen Stands wird zurückgehalten (`held`) und lässt sich übernehmen. Ein Lauf je
   Quelle zugleich, ein Arbeiter im eigenen Pool `epg`.
5. **Streamender Parser** (Paket `live/epg/xmltv`): Erkennung über Magic Bytes (roh, gzip, zip mit genau einem
   Eintrag, bzip2; xz und zstd abgelehnt), eine Schicht, Grenzen nach dem Entpacken gezählt (1 GiB gepackt,
   4 GiB entpackt, Verhältnis höchstens 100, 256 KiB je Element, Tiefe 16, 30 Minuten), `encoding/xml` streng
   und ohne Auflösung externer Entitäten, Zeichensätze, Zeitzonen mit Lücke und doppelter Stunde, die Regeln
   der Datenqualität aus `09` 4 mit Zählern, höchstens 500 Sendungen je Sender und Tag. Fuzzing im wöchentlichen
   Lauf (`FuzzXMLTV`).
6. **Eine Zuordnung je Sender** (DR-19, E-28-26 (a)): Automatisch nur über eine Kennung (Xtream-Kennung der
   eigenen Quelle, sonst `tvg-id` in der ersten Quelle mit genau einem Treffer); Namen geben nur Vorschläge, die
   ein Administrator bestätigt. Von Hand, «bewusst ohne» und verwaist bleiben über Importe und
   Senderaktualisierungen. `tvg-shift` der Liste wirkt zusätzlich zur Verschiebung der Quelle.
7. **Paket `epgq` mit Riegel:** Die Abfragen von `epg.db` erzeugt sqlc als `store/epgq`. `depguard` erlaubt
   `epgq` nur unter `internal/live` und in `internal/store`, `itemsaccess` prüft `epgq` wie `liveq`: keine
   Programmabfrage berührt `items`, `media_files` oder `tracks`. Programmdaten sind keine Titel; es gibt keine
   Altersprüfung und keinen Altersfilter (E-28-28 (A), LTV-015).
8. **Abrufe sind GET:** EPG-Dateien und Sendungsbilder holt der Server nur lesend; Sendungsbilder nur von
   öffentlichen Adressen, nie über feste Ziele (SM-13). Die Dateizugriffe des Pakets liegen in der Installation
   (`sandboxguard/sites.txt`: `epg.db`, Zwischenablage, Bilder unter `<cache>/images/live/epg/`); kein
   Medienordner.

## Folgen

- Der Import blockiert die Schreibverbindung von `slouchcat.db` nicht; in `slouchcat.db` schreibt er nur den
  Bericht des Laufs und den Zustand der Quelle.
- `epg.db` kann gross werden (beim Bau: 10'000 Sender über 7 Tage gaben 1168 MiB, `docs/perf/28-live-tv.md`); der
  Import hält die Reserve des Cache-Laufwerks ein (SM-53) und räumt ab der Rückschau auf. Ein `VACUUM` gibt es
  während des Betriebs nicht.
- Nach einem Neubau zeigen die Sender «Keine Programmdaten», bis die Quellen neu geladen sind; die Wiedergabe liest
  keine Programmdaten und läuft weiter (`AK-L-113`). Der Server öffnet (und baut) die Datei vor allen Diensten; die
  Antwort 503 `live_epg_rebuilding` des Vertrags kommt darum in dieser Fassung nicht vor, sie bleibt für einen
  späteren Neubau im Betrieb.
- Regel 2 in `CLAUDE.md` nennt `epgq` noch nicht; der Vorschlag für den Wortlaut steht im Pull Request der Stufe 2
  (harte Regeln ändert Marco).

## Verworfen

- **Programmdaten in `slouchcat.db`:** blockiert die Schreibverbindung, bläht Sicherung und Migrationssicherung auf,
  jede Schemaänderung wäre eine Migration.
- **Migrationen für `epg.db`:** Aufwand ohne Nutzen, weil die Daten jederzeit wieder aus den Quellen kommen.
- **DOM-Parser oder `xml.Decoder` ohne eigene Grenzen:** liest feindliche Dateien ganz in den Speicher.
- **Zuordnung über Namen ohne Bestätigung:** ordnet ähnliche Sender still falsch zu (E-28-26 (a)).
