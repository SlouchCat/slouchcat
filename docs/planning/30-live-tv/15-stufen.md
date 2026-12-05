# 15 Stufen, Migration und Rückfall

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: LTV-019, LTV-021, F-2, F-13, V-20,
`14-messung-test-abnahme.md`, Konzept 29 (`docs/dev/UMGEBUNGEN.md`).

Gebaut wird erst, wenn Marco das ganze Konzept ausdrücklich freigegeben hat (V-20). Bis dahin bleibt
Live-TV ein Nicht-Ziel (Regel 11).

## 1. Regeln für jede Stufe

1. Eine Stufe beginnt erst, wenn Marco die vorige abgenommen hat.
2. Jede Stufe liefert Web, TV-App und Handy-App zusammen (LTV-002, LTV-021). Stufe 0 liefert keinen
   Produktcode.
3. Nichts aus einer späteren Stufe wird vorgezogen: kein Code, keine Migration, kein Vertrag.
4. Jede Stufe ist ein eigener Zweig mit eigenem Pull Request. Gemergt wird mit grünem Gate `ci` und auf
   Marcos Wort.
5. Abschluss einer Stufe, in dieser Reihenfolge:

| Schritt | Inhalt |
|---|---|
| a | `task ci` grün auf dem fertigen Zweig; Belege im Pull Request |
| b | Messung an den echten Geräten nach `14`, Werte nach `docs/perf` |
| c | Vorführung auf dev mit `scripts/env/dev-deploy.sh` (gleicher Zweig immer mit `--keep-data`); ein Zweigwechsel auf dev wird Marco vorher angekündigt |
| d | Akzeptanzkriterien der Stufe erfüllt (`14` Abschnitt 6) |
| e | Marcos Abnahme auf dev, dann Merge |
| f | Kandidat nach Konzept 29: Tag nur auf Marcos Wort; Marco hebt test über die Update-Funktion und prüft; «latest» setzt nur `promote.yml` auf sein Wort |

Ein Kandidat je Stufe, nicht je Korrektur. Der alte Bau lieferte elf Kandidaten in fünf Tagen und keine
Abnahme; hier gibt es höchstens fünf Kandidaten und jeder ist abgenommen, bevor der nächste entsteht.

## 2. Die Stufen

### Stufe 0: Messung

| | |
|---|---|
| Inhalt | Erhebung der Quellen, VLC als Referenz, Wegwerf-Aufbau der Kette Ring, Media3, MSE (`14` Abschnitt 3) |
| Ergebnis | `docs/perf/live-tv-stufe-0.md`; Marcos Freigabe der endgültigen Ziele |
| Nicht dabei | Produktcode, Migration, Vertrag, Oberfläche. Der Wegwerf-Zweig wird nie gemergt. |
| Braucht von Marco | die Quellen; Zugang zu TV-Box, Handy und einem Rechner je Browser |
| Kann Entscheide berühren | LTV-006 (Zeilensprung, Decoder behalten), LTV-007 (MSE-Start, WASM-Ton), LTV-017 (Zahl der nicht spielbaren Sender), F-2, F-9, Karenz und Startbild aus `04` |

Hält eine Annahme nicht, geht der betroffene Entscheid als Frage zurück an Marco. Das Konzept wird dann
nachgeführt, bevor Stufe 1 beginnt.

### Stufe 1: Kern

| Bereich | Inhalt |
|---|---|
| Quellen | M3U-Datei und -Adresse, einzelne Adresse, Xtream, Multicast UDP und RTP, einfache HLS-Quellen als Kette |
| Server | Katalog, Empfänger, Ring, Abgabe, vier Zustände, Wiederverbinden, Ersatzquelle, Platzzähler, Warmhalter, Netzschutz mit freigegebenen Zielen, Hauptschalter |
| Wiedergabe | Vollbild mit Senderleiste und Schnellliste, Kanal hoch und runter, Ziffern, «letzter Sender», Tonspurwahl (F-1), DVB-Untertitel in den Apps (F-2), Zeitmarken t0 bis t4 |
| Liste | einfache Senderliste: Gruppen, Nummer, Logo, Name; ohne Programm, ohne Favoriten |
| Verwaltung | Assistent in vier Schritten, Quellen, Sender (zusammenlegen, trennen, ordnen, ausblenden), Schalter «Live-TV» je Profil, Diagnose-Grundseite (Zustand, Quelle, Zuschauer, Plätze, Zeit bis Bild) |
| Apps | eigener Leser für Media3, FFmpeg-Tondecoder, Meldung der Decoder des Geräts |
| Browser | TS-Leser im Worker, Umpacken, MSE, WASM-Ton |
| Betrieb | Compose-Zusatz «Host-Netz», den der Updater behält |
| Tor | Ziele für Wechsel und Stabilität erreicht (AK-1-1, AK-1-2) |
| Nicht dabei | Programmdaten, Raster, Favoriten, Gruppen je Profil, Pause, durchgereichtes HLS, «Schaust du noch?» |

Stufe 1 ist die grösste Stufe. Sie wird in Planschritte geteilt (je Planschritt ein Commit), aber nicht in
mehrere Kandidaten: Abgenommen wird der Kern als Ganzes, weil erst das Ganze messbar ist.

Reihenfolge innerhalb der Stufe (Festlegung des Koordinators): zuerst Server-Kern mit künstlicher Quelle und
CI-Messung, dann die Wiedergabe in den drei Geräten parallel, dann Assistent und Verwaltung, zuletzt
Multicast mit Host-Netz auf dev.

### Stufe 2: Programm

| Bereich | Inhalt |
|---|---|
| Server | Programmquellen (Kopf der M3U, XMLTV-Adresse und -Datei, Xtream), Rangfolge, Zuordnung, Aktualisierung zweimal täglich, sieben Tage |
| Oberfläche | «Jetzt» und «Danach» in Senderliste und Senderleiste, Programmraster, Favoriten je Profil |
| Verwaltung | Zuordnungs-Assistent, Programmquellen, Gruppen je Profil |
| Tor | AK-2-1 bis AK-2-8; die Ziele aus Stufe 1 gelten weiter (AK-2-5, AK-2-6) |
| Hängt ab von | Stufe 1 (Katalog, Senderliste) |
| Nicht dabei | Suche, Erinnerungen, EIT |

### Stufe 3: Pause

| Bereich | Inhalt |
|---|---|
| Apps | Ringdatei im Zwischenspeicher der App, zeitversetzte Wiedergabe, Spulen, «Live», Grenze, Aufräumen |
| Browser | Ringdatei in OPFS, dieselben Funktionen; kurze Pause im Arbeitsspeicher ohne Dateispeicher |
| Server | nichts Neues; der Server speichert nichts für die Pause |
| Tor | AK-3-1 bis AK-3-7 |
| Hängt ab von | Stufe 1 (Leser in App und Browser) |
| Nicht dabei | Pause für durchgereichtes HLS (kommt mit Stufe 4), Zurückspulen ohne Pause |

### Stufe 4: Abrundung

| Bereich | Inhalt |
|---|---|
| Server | HLS durchreichen (Liste umschreiben, Segmente einmal holen), Platzzähler und Warmhalten dafür |
| Geräte | durchgereichtes HLS mit dem vorhandenen HLS-Spieler, Pause dafür, «Schaust du noch?» |
| Untertitel | Browser und Teletext, falls Stufe 0 zeigt, dass die Quellen sie führen (F-2) |
| Verwaltung | Diagnose-Ausbau: Bitrate, Paketfehler, letzte Fehler, Verlauf der Zeit bis Bild |
| Tor | AK-4-1 bis AK-4-6; volle Testmatrix gemessen |
| Hängt ab von | Stufen 1 und 3 |

LTV-021 nennt für Stufe 4 «Untertitel». Gemeint sind nach F-2 die Untertitel im Browser und Teletext; die
DVB-Untertitel der Apps liegen in Stufe 1.

### Nach Stufe 4

Eigene Entscheide, kein Teil dieses Bauauftrags: Umwandlung für MPEG-2-Bild und Zeilensprung (LTV-017),
Fire TV (LTV-020).

## 3. Migration vom alten Bau

Es gibt nichts zu migrieren. Der alte Bau ist seit dem Merge von PR #271 aus `main` entfernt.

| Umgebung | Lage | Vorgehen |
|---|---|---|
| produktiv (CT 190) | hatte den alten Bau nie (1.44.1, «latest» 1.45.1) | keine Massnahme |
| test (CT 191) | hatte den alten Bau nie abgenommen | wird vor der ersten Abnahme mit `scripts/env/refresh.sh` aus produktiv aufgefrischt |
| dev (CT 192) | lief mit Kandidaten des alten Baus | wird neu aufgesetzt (`dev-deploy.sh main --replace`); seine Daten samt alter Quellen sind verloren, von Marco am 5.12.2026 in Kauf genommen |
| Apps | `app-v1.1.0` und `tv-v1.1.0` mit altem Live-TV sind gelöscht | die Apps der neuen Stufe 1 kennen nur die neuen Operationen |

- **Datenbanken:** Eine Datenbank, die Migrationen des alten Baus gesehen hat (alte 00087 ff.), wird nicht
  übernommen. Die neuen Migrationen beginnen wieder bei 00087, nach Vorlage und nur vorwärts (Regel 5).
- **Vertrag:** Die alten Operationen unter `/live` gibt es nicht mehr. Der eingefrorene Stand für
  `TestXClientsCompatibility` kennt sie nicht; die neuen Operationen sind reine Zugänge.
- **Daten des alten Baus:** Quellen, Sender, Zuordnungen und Aufnahmen werden nicht eingelesen. Marco legt
  seine Quellen mit dem neuen Assistenten an.
- **Versionsnummern:** 1.46 bis 1.56 bleiben verbraucht; die Stufen zählen von der dann gültigen Version an.

## 4. Rückfall

| Ebene | Mittel |
|---|---|
| Ganzes Live-TV | Hauptschalter «Live-TV» in der Verwaltung, ab Werk aus (Festlegung des Koordinators). Aus heisst: keine Empfänger, kein Warmhalten, keine Aktualisierung von Quellen und Programm, keine Seiten für Zuschauer; die Operationen für Zuschauer antworten 404. Daten bleiben erhalten. |
| Eine Quelle | In der Verwaltung ausschalten; ihre Empfänger enden sofort, Sender mit Ersatzquelle laufen weiter. |
| Eine Stufe | Jede Stufe ist ein Kandidat und wird erst nach Marcos Abnahme auf test «latest». Fällt sie durch, bleibt «latest» auf dem vorigen Stand; produktiv sieht den Kandidaten nie. |
| Ein Release nach der Freigabe | Zurück auf das vorige Image. Die Tabellen `live_*` und die Programmdatei sind zusätzlich; ein älterer Stand liest sie nicht und stört sich nicht an ihnen. Vor jeder Migration sichert der Server die Datenbank (Regel 5). |
| Host-Netz | Der Compose-Zusatz ist abschaltbar. Ohne ihn läuft alles ausser Multicast; der Assistent meldet es. |
| Apps | Ein Server ohne Live-TV oder mit ausgeschaltetem Hauptschalter: Die Apps zeigen den Bereich nicht. Eine App, die älter ist als Stufe 1, kennt ihn nicht. |

Kein Rückfall ändert Filme, Serien, Radio oder Podcasts: Live-TV teilt mit ihnen keine Tabelle und keinen
Prozess.

## 5. Änderungen am Repo bei der Freigabe

Mit Marcos Freigabe des Konzepts, vor Stufe 0, in einem eigenen Pull Request (nur Dokumente):

| Wo | Änderung | Grundlage |
|---|---|---|
| `docs/planning/04-entscheidungen.md` | neue Frage «Live-TV, zweiter Anlauf» mit Marcos Wortlaut und den Entscheiden LTV-001 bis LTV-022 | F-13 |
| `docs/adr/` | neuer ADR «Live-TV durch Durchreichen von MPEG-TS» (Stand «vorgeschlagen», angenommen mit Stufe 1) | F-13, LTV-001 |
| `CLAUDE.md` Regel 11 | Live-TV ist kein Nicht-Ziel mehr, im Umfang dieses Konzepts und nur für Stufen mit Baufreigabe. Weiter Nicht-Ziel: Aufnahme, VPN, Fire TV, iOS-App, Tuner, DRM, Catch-up, Xtream-VOD | F-13, `03` Abschnitt 3 |
| Spec «Non-Goals», Plan | derselbe Wortlaut | F-13 |

Mit dem Bau, in der Stufe, die es braucht:

| Wo | Änderung | Stufe |
|---|---|---|
| `CLAUDE.md` Regel 2, `depguard` | Tabellen `live_*` und ihr sqlc-Paket nur unter `internal/live`; `live` fragt `items`, `media_files`, `tracks` nie ab | 1 |
| `CLAUDE.md` Regel 10, `internal/logging` | Schlüsselnamen für Adressen, Kopfzeilen und Zugangsdaten der Quellen in die Schwärzungsliste und in den Test; Antworten von Quellen und M3U-Zeilen nie ins Log | 1 |
| `CLAUDE.md` Regel 8 | der Steuerkreuz-Test der TV-App steht als Pflicht je Seite in der Regel (heute nur in Konzept 26) | 1 |
| `server/internal/sandboxguard/sites.txt` | jede Stelle, die zu einer Quelle verbindet, mit Einstufung | 1 |
| ADR 0004 (Web-Player), Nachtrag | zweiter Spieler im Web für MPEG-TS neben hls.js | 1 |
| `docs/dev/VERTRAEGLICHKEIT.md`, `task server:freeze:x-clients` | neue Operationen der Apps aufnehmen; Stand nach dem Tag einfrieren | 1 bis 4 |
| `deploy/` | Compose-Zusatz «Host-Netz»; der Updater behält ihn | 1 |
| `docs/dev/SETUP.md`, `android/` | Bauschritt für den FFmpeg-Tondecoder (NDK) | 1 |
| `docs/dev/CURRENT_STATUS.md` | Stand je Stufe | 0 bis 4 |
| `docs/perf/` | Messwerte je Stufe | 0 bis 4 |

Keine Ausnahme braucht Regel 3: Live-TV startet keinen Prozess.
