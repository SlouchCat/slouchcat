# 15 Stufen, Migration und Rückfall

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: LTV-019, LTV-021, F-2, F-13, V-20,
`14-messung-test-abnahme.md`, Konzept 29 (`docs/dev/UMGEBUNGEN.md`). Fassung 2 arbeitet die drei
unabhängigen Prüfungen ein (`anhang/pruefung-4-umsetzung.md`, Beschlüsse R-01 bis R-15; `11` Fassung 2).

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024), hier in Abschnitt 5: K-15 (Anleitung für den eigenen Namen), K-16 bis K-19
(Host-Netz-Zusatz, `Caddyfile`), K-24 (ADR zum eigenen Bau `avdec.wasm`), K-25 (was der Updater ersetzt).

Gebaut wird erst, wenn Marco das ganze Konzept ausdrücklich freigegeben hat (V-20). Bis dahin bleibt
Live-TV ein Nicht-Ziel (Regel 11). Freigegeben am 5. Dezember 2026. Stufe 0 ist seit dem 8. Dezember 2026
geschlossen, ohne erfüllte Abnahme und ohne Freigabe der endgültigen Ziele (LTV-024); Stufe 1 beginnt.

## 1. Regeln für jede Stufe

1. Eine Stufe beginnt erst, wenn Marco die vorige abgenommen hat. Für Stufe 0 gilt an deren Stelle LTV-024:
   Marco hat sie am 8. Dezember 2026 ohne erfüllte Abnahme geschlossen.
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
Abnahme; hier gibt es höchstens vier Kandidaten (Stufen 1 bis 4; Stufe 0 hat keinen), und jeder ist
abgenommen, bevor der nächste entsteht.

**Umgebungen und Plätze beim Anbieter** (`11` S-50; B-5, bestätigt mit LTV-023): test und
dev tragen nach dem Auffrischen dieselben Zugänge wie produktiv, zählen ihre Plätze aber selbst. Im
Testbetrieb sind deshalb Empfänger, Warmhalten, Stichprobe und Testbild für Quellen mit Zugangsdaten oder
Limit gesperrt; test und dev belegen keinen Platz eines Zugangs. Erlaubt bleiben Multicast und Quellen ohne
Zugangsdaten. Für die Vorführung einer Stufe auf dev (Schritt c) und für Marcos
Abnahme eines Kandidaten auf test öffnet nur der Schalter der Umgebung `SLOUCHCAT_SANDBOX_LIVE=receive` den
Empfang (`11` S-50, `02` B-5). Er wird dafür gesetzt und danach wieder entfernt; solange er
gesetzt ist, kann diese Instanz zusammen mit produktiv das Limit überschreiten, und Marco weiss das. Ohne
den Schalter prüft die Abnahme auf test Update, Verwaltung, Multicast und Quellen ohne Zugangsdaten.

## 2. Die Stufen

Welche Tabelle in welcher Stufe entsteht, steht in `10-datenmodell-und-api.md` (Spalte «Stufe»). Hier steht
je Stufe nur die Art der Migrationen. Keine Stufe legt eine Tabelle oder Spalte an, die erst eine spätere
Stufe braucht (Regel 3 oben).

### Stufe 0: Messung

| | |
|---|---|
| Inhalt | Erhebung der Quellen, VLC als Referenz, Wegwerf-Aufbau der Kette Ring, Media3, MSE (`14` Abschnitt 3) |
| Ergebnis | `docs/perf/live-tv-stufe-0.md` (Zwischenbericht vom 5. Dezember, Nachträge vom 6. und 7. Dezember 2026) |
| Stand | **Abgeschlossen am 8. Dezember 2026 nach LTV-024**, mit dem Stand vom 7. Dezember. AK-0-1 bis AK-0-5 sind nicht erfüllt und damit erlassen. Die endgültigen Ziele sind nicht freigegeben: Die vorläufigen gelten weiter, als Bauziele, und Marco bestätigt sie bei der Abnahme von Stufe 1 (Lesart des Koordinators aus LTV-024, nicht Marcos Wortlaut). Die offenen Messungen stehen dort (`14` Abschnitt 6, «Aus Stufe 0 verschoben»), die 26 Befunde des Berichts in Fassung 3 des Konzepts. |
| Nicht dabei | Produktcode, Migration, Vertrag, Oberfläche. Der Wegwerf-Zweig wird nie gemergt. |
| Braucht von Marco | die Quellen; Zugang zu TV-Box, Handy und einem Rechner je Browser |
| Kann Entscheide berühren | LTV-006 (Zeilensprung, Decoder behalten), LTV-007 (MSE-Start, WASM-Ton), LTV-017 (Zahl der nicht spielbaren Sender), LTV-010 (Host-Netz-Zusatz), F-2, F-9, Zielvorrat, Karenz und Startbild aus `04` |

Die Annahmen, die Stufe 0 prüft, stehen in genau einer Liste: `14` Abschnitt 3.2. AK-0-4 bindet die ganze
Liste; `06` und `13` verweisen darauf (R-06). Seit den Prüfungen gehören dazu:

| Annahme | Was Stufe 0 tut | Beschluss |
|---|---|---|
| Vorrat und Abspieltempo | Dauerlauf von vier Stunden je Gerät am Wegwerf-Aufbau, mit Regelschleife und gemessener Abweichung der Uhren | R-01 |
| Bruch im Strom | Antwort beenden, neuer Abruf: Zeit bis zum Bild an allen drei Geräten | R-02 |
| Wechsel im Spieler | Apps: `setMediaSource` gegen Übergang in der Wiedergabeliste. Browser: dieselbe `SourceBuffer` gegen neue `MediaSource`, stehendes Bild über `canvas` | R-10 |
| Verbindung beim Durchschalten | HTTP/2 auf einer Verbindung gegen eine eigene Verbindung je Abruf | R-13 (L-1) |
| Host-Netz | der Zusatz mit Caddy und Updater auf dev: HTTPS-Profil, OPFS und Update laufen weiter; Port 8096 antwortet auf der Heimnetz-Adresse nicht | R-07, `11` S-51 |
| Verhalten des Anbieters | schneller Auf- und Abbau von Verbindungen, Karenz je Anbieter, ob `player_api.php` und `xmltv.php` als Verbindung zählen | R-03, R-08 |
| Inhaltsverteiler | Pufferung und Bedingungen für Videoverkehr, falls der Zugriff von aussen über einen solchen Proxy läuft | R-13 (L-13) |
| Formate im Browser und Übriges | MP2 und AC-3 über MSE, `ManagedMediaSource` und installierte PWA, OPFS ohne HTTPS, Last des Servers, Lizenzpflichten | R-06 |

Hält eine Annahme nicht, geht der betroffene Entscheid als Frage zurück an Marco. Seit LTV-024 gilt diese
Regel in Stufe 1: Die offenen Annahmen werden bei ihrer Abnahme an den echten Quellen und Geräten gemessen;
hält eine dort nicht, geht die Frage an Marco, bevor Stufe 1 abgenommen wird, und das Konzept wird
nachgeführt. Was Stufe 0 am Aufbau gefunden hat, ist in Fassung 3 nachgeführt.

### Stufe 1: Kern

| Bereich | Inhalt |
|---|---|
| Quellen | M3U-Datei und -Adresse, einzelne Adresse, Xtream, Multicast UDP und RTP, einfache HLS-Quellen als Kette |
| Server | Katalog, Empfänger, Ring, Abgabe, vier Zustände, Bruchregel und Wiederverbinden (R-02, `12` Abschnitt 2), Ersatzquelle, Platzzähler je Zugang mit Übergabe (R-03, `04` Abschnitt 3.5), Warmhalter mit Verbindungsbremse (R-08, `05` Abschnitt 2.2), Netzschutz mit freigegebenen Zielen, Hauptschalter, Direktweg für die Apps mit seinen Grenzen (LTV-003, `04` Abschnitt 7, `11` S-06) |
| Wiedergabe | Vollbild mit Senderleiste und Schnellliste, Kanal hoch und runter, Ziffern, «letzter Sender», Tonspurwahl (F-1), DVB-Untertitel in den Apps (F-2), Zielvorrat mit Regelschleife (R-01, `05` Abschnitt 5), Zeitmarken t0 bis t4 |
| Liste | einfache Senderliste: Gruppen, Nummer, Logo, Name; ohne Programm, ohne Favoriten |
| Verwaltung | Assistent in vier Schritten, Quellen, Sender (zusammenlegen, trennen, ordnen, ausblenden), Schalter «Live-TV» je Profil, Diagnose-Grundseite (Zustand, Quelle, Zuschauer, Plätze, Zeit bis Bild) |
| Apps | eigener Leser für Media3, FFmpeg-Tondecoder, Meldung der Decoder des Geräts |
| Browser | TS-Leser im Worker, Umpacken, MSE, WASM-Ton |
| Betrieb | Compose-Zusatz «Host-Netz» nach `11` S-51 (Server, Caddy und Updater), den der Updater behält; Riegel des Testbetriebs nach `11` S-50 |
| Migrationen | Tabellen für Einstellungen, Quellen, gewählte Gruppen je Quelle, Einträge, freigegebene Ziele, Gruppen, Sender, Quellen je Sender, Recht je Profil, zuletzt gesehener Sender (`10` Abschnitt 2, Stufe 1) |
| Tor | Ziele für Wechsel und Stabilität erreicht (AK-1-1, AK-1-2); dazu die aus Stufe 0 verschobenen Kriterien AK-1-23 bis AK-1-34 (`14` Abschnitt 6, LTV-024). Danach bestätigt Marco die endgültigen Ziele samt Zielvorrat (Lesart des Koordinators aus LTV-024). |
| Braucht von Marco | für die Abnahme: die echten Quellen (Senderlisten, Xtream-Zugang, Multicast-Gruppen des Anschlusses, Adressen der Programmdaten; Zugangsdaten an einem Ort ausserhalb von Git); die Geräte (TV-Box oder Fernseher mit Android TV, Handy, beide mit Debugging; Rechner oder iPhone mit Safari; Verstärker an der TV-Box); die Kameramessung gegen VLC; das Wort für A-19 (Verhalten des Anbieters bei schnellen Verbindungen) oder den Verzicht darauf |
| Nicht dabei | Programmdaten, Raster, Favoriten, Gruppen je Profil, Pause, durchgereichtes HLS, «Schaust du noch?». Nicht kettbare HLS-Quellen meldet der Assistent als «noch nicht unterstützt» (R-11 B3). |

Stufe 1 ist die grösste Stufe. Sie wird in Planschritte geteilt (je Planschritt ein Commit), aber nicht in
mehrere Kandidaten: Abgenommen wird der Kern als Ganzes, weil erst das Ganze messbar ist.

Reihenfolge innerhalb der Stufe (Festlegung des Koordinators): zuerst Server-Kern mit künstlicher Quelle und
CI-Messung, dann die Wiedergabe in den drei Geräten parallel, dann Assistent und Verwaltung, zuletzt
Multicast mit Host-Netz auf dev. Am Anfang der Stufe laufen `govulncheck` und `pnpm audit` mit den neuen
Abhängigkeiten (`11` Abschnitt 4).

### Stufe 2: Programm

| Bereich | Inhalt |
|---|---|
| Server | Programmquellen (Kopf der M3U, XMLTV-Adresse und -Datei, Xtream), Rangfolge, Zuordnung, Aktualisierung zweimal täglich, sieben Tage |
| Oberfläche | «Jetzt» und «Danach» in Senderliste und Senderleiste, Programmraster, Favoriten je Profil |
| Verwaltung | Zuordnungs-Assistent, Programmquellen, Gruppen je Profil |
| Migrationen | Tabellen für Programmquellen, abgelehnte Zuordnungen, Favoriten, Gruppen je Profil; zwei Spalten für die Programmzuordnung am Sender; dazu die Datei `live-epg.db` mit festem Schema ohne Migrationen (`10` Abschnitt 2 und 3) |
| Tor | AK-2-1 bis AK-2-8; die Ziele aus Stufe 1 gelten weiter (AK-2-5, AK-2-6) |
| Hängt ab von | Stufe 1 (Katalog, Senderliste) |
| Nicht dabei | Suche, Erinnerungen, EIT |

### Stufe 3: Pause

| Bereich | Inhalt |
|---|---|
| Apps | Ringdatei im Zwischenspeicher der App, zeitversetzte Wiedergabe, Spulen, «Live», Grenze, Aufräumen (auch bei Abmelden und Profilwechsel, `11` S-53) |
| Browser | Ringdatei in OPFS, dieselben Funktionen; kurze Pause im Arbeitsspeicher ohne Dateispeicher |
| Server | nichts Neues; der Server speichert nichts für die Pause |
| Migrationen | keine |
| Tor | AK-3-1 bis AK-3-7 |
| Hängt ab von | Stufe 1 (Leser in App und Browser) |
| Nicht dabei | Pause für durchgereichtes HLS (Stufe 4 bringt dafür nur die kurze Pause im Puffer), Zurückspulen ohne Pause |

### Stufe 4: Abrundung

| Bereich | Inhalt |
|---|---|
| Server | HLS durchreichen (Liste aus der Positivliste neu schreiben, Segmente einmal holen, Grenzen nach `11` S-16 und S-46), Platzzähler und Warmhalten dafür |
| Geräte | durchgereichtes HLS mit dem vorhandenen HLS-Spieler, dafür nur die kurze Pause im Puffer des Spielers (30 bis 60 s); «Schaust du noch?», gestellt und vollzogen vom Gerät |
| Untertitel | Browser und Teletext, falls Stufe 0 zeigt, dass die Quellen sie führen (F-2) |
| Verwaltung | Diagnose-Ausbau: Bitrate, Paketfehler, letzte Fehler, Verlauf der Zeit bis Bild |
| Migrationen | keine (`10` Abschnitt 2) |
| Tor | AK-4-1 bis AK-4-6; volle Testmatrix gemessen |
| Hängt ab von | Stufen 1 und 3 |

LTV-021 nennt für Stufe 4 «Untertitel». Gemeint sind nach F-2 die Untertitel im Browser und Teletext; die
DVB-Untertitel der Apps liegen in Stufe 1.

### Nach Stufe 4

Eigene Entscheide, kein Teil dieses Bauauftrags: Umwandlung für MPEG-2-Bild und Zeilensprung (LTV-017),
Fire TV und eine iOS-App (LTV-020, Abschnitt 6).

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
| Host-Netz | Der Compose-Zusatz ist abschaltbar. Ohne ihn läuft alles ausser Multicast; der Assistent meldet es. Mit ihm bleiben HTTPS-Profil und Updater erhalten (`11` S-51, R-07). |
| Apps | Ein Server ohne Live-TV oder mit ausgeschaltetem Hauptschalter: Die Apps zeigen den Bereich nicht. Eine App, die älter ist als Stufe 1, kennt ihn nicht. |

Kein Rückfall ändert Filme, Serien, Radio oder Podcasts: Live-TV teilt mit ihnen keine Tabelle und keinen
Prozess.

## 5. Änderungen am Repo bei der Freigabe

Mit Marcos Freigabe des Konzepts, vor Stufe 0, in einem eigenen Pull Request (nur Dokumente):

| Wo | Änderung | Grundlage |
|---|---|---|
| `docs/planning/04-entscheidungen.md` | neue Frage «Live-TV, zweiter Anlauf» mit Marcos Wortlaut und den Entscheiden LTV-001 bis LTV-023, samt den bestätigten Festlegungen aus `02` Abschnitt 4 | F-13 |
| `docs/adr/` | neuer ADR «Live-TV durch Durchreichen von MPEG-TS» (Stand «vorgeschlagen», angenommen mit Stufe 1). Er nennt die Ausnahme von Regel 5: `live-epg.db` hat ein festes Schema ohne Migrationen und wird bei einer Änderung neu angelegt (R-13 L-9) | F-13, LTV-001 |
| `CLAUDE.md` Regel 11 | Live-TV ist kein Nicht-Ziel mehr, im Umfang dieses Konzepts und nur für Stufen mit Baufreigabe. Weiter Nicht-Ziel: Aufnahme, VPN, Fire TV, iOS-App, Tuner, DRM, Catch-up, Xtream-VOD | F-13, `03` Abschnitt 3 |
| Spec «Non-Goals», Plan | derselbe Wortlaut | F-13 |

F-13 nannte «ein ADR». Der Bau braucht zwei weitere für neue Abhängigkeiten und einen Nachtrag (R-11 A15,
Festlegung des Koordinators); sie entstehen mit Stufe 1 und stehen in der Tabelle unten.

Mit dem Bau, in der Stufe, die es braucht:

| Wo | Änderung | Stufe |
|---|---|---|
| `docs/adr/` | ADR «FFmpeg-Tondecoder in den Android-Apps»: Decoderliste, Bauweise, Fassung und SHA-256, Pflege (`11` S-60) | 1 |
| `docs/adr/` | ADR «WASM-Tondecoder im Browser»: eigener Bau `avdec.wasm` aus FFmpeg (MP2, AC-3, E-AC-3; LGPL 2.1 oder später) als eigene, austauschbare Datei, Herkunft, Fassung und SHA-256, Bau in der CI, CSP nur für den Worker; fertige Pakete nur für die Messung (`11` S-61, Befund K-24 aus Stufe 0) | 1 |
| ADR 0004 (Web-Player), Nachtrag | zweiter Spieler im Web für MPEG-TS neben hls.js: eigener Umpacker, weil mpegts.js in Stufe 0 nicht hielt (A-08) | 1 |
| ADR 0057 (Testbetrieb), Nachtrag | Empfang belegt Plätze beim Anbieter und gilt deshalb nicht als «liest nur»; Schalter der Umgebung `SLOUCHCAT_SANDBOX_LIVE=receive` für die Vorführung auf dev und die Abnahme eines Kandidaten auf test, nie aus Datenbank oder Verwaltung (`11` S-50) | 1 |
| `CLAUDE.md` Regel 2, `depguard` | Tabellen `live_*` und ihr sqlc-Paket nur unter `internal/live`; `live` fragt `items`, `media_files`, `tracks` nie ab | 1 |
| `CLAUDE.md` Regel 10, `internal/logging` | Schwärzung nach `11` S-03: neue Schlüsselnamen in Liste und Test; dazu Maskierung in Werten, gleich unter welchem Schlüssel (Abfrageteile mit Benutzer und Passwort, Benutzerteil einer Adresse, Xtream-Pfade); Test mit einer Xtream-Adresse unter neutralem Namen und als Fehlertext. Antworten von Quellen und M3U-Zeilen nie ins Log | 1 |
| `CLAUDE.md` Regel 13, `server/internal/sandboxguard/sites.txt` | Empfänger für Quellen mit Zugangsdaten oder Limit, Warmhalten, Stichprobe und Testbild: «gesperrt» mit `TestSandboxLiveLimitedSourceBlocked`. Abruf von Listen und Programmdaten: «liest nur». Multicast und Quellen ohne Zugangsdaten: «liest nur», begründet | 1 |
| `CLAUDE.md` Regel 8 | der Steuerkreuz-Test der TV-App steht als Pflicht je Seite in der Regel (heute nur in Konzept 26) | 1 |
| `deploy/compose.hostnet.yaml` | neuer Zusatz nach `11` S-51 und R-07: Server im Host-Netz mit `SLOUCHCAT_HOST_NETWORK=on` und `SLOUCHCAT_LISTEN` auf einer Adresse (mit HTTPS-Profil `127.0.0.1:8096`); Caddy im Host-Netz mit `reverse_proxy 127.0.0.1:8096`, `admin off` und `default_bind` auf der Heimnetz-Adresse (Befund K-18 aus Stufe 0); Updater-Begleiter mit Port auf `127.0.0.1` und `SLOUCHCAT_UPDATER_URL` darauf. Der Updater behält den Zusatz; er ersetzt `compose.yaml` und `compose.updater.yaml` mit Sicherung (Befund K-25 aus Stufe 0). Der Zusatz steht in `COMPOSE_FILE` nach dem Updater-Zusatz (Befund K-16 aus Stufe 0). Der Server verweigert den Start in der unsicheren Kombination | 1 |
| `deploy/Caddyfile`, Manifest des Updaters | Platzhalter für das Ziel von Caddy in der offiziellen `Caddyfile`, den der Host-Netz-Zusatz setzt; die `Caddyfile` ins Manifest des Updaters (Befund K-17 aus Stufe 0, `07` Abschnitt 6.1) | 1 |
| `docs/INSTALLATION.md` | Host-Netz-Zusatz mit der Reihenfolge in `COMPOSE_FILE` (Befund K-16 aus Stufe 0); Live-TV von unterwegs über einen eigenen Namen ohne den Proxy eines Inhaltsverteilers, mit den Folgen: sichtbare Adresse des Anschlusses, eigenes Zertifikat, Eintrag im eigenen DNS ohne NAT-Loopback (LTV-024, Befund K-15 aus Stufe 0, `11` S-54) | 1 |
| `docs/dev/UMGEBUNGEN.md` | Abschnitt «Live-TV auf test und dev»: Empfang für Zugänge gesperrt, Schalter für die Vorführung auf dev und die Abnahme auf test | 1 |
| `docs/dev/VERTRAEGLICHKEIT.md`, `task server:freeze:x-clients` | neue Operationen der Apps aufnehmen; Stand nach dem Tag einfrieren | 1 bis 4 |
| `docs/dev/SETUP.md`, `android/` | Bauschritt für den FFmpeg-Tondecoder (NDK) | 1 |
| `docs/dev/CURRENT_STATUS.md` | Stand je Stufe | 0 bis 4 |
| `docs/perf/` | Messwerte je Stufe | 0 bis 4 |

Keine Ausnahme braucht Regel 3: Live-TV startet keinen Prozess.

## 6. Was Fire TV und eine iOS-App später bräuchten

LTV-020 lässt beide als Nicht-Ziele und verlangt, festzuhalten, was sie später bräuchten. Das Folgende ist
eine Einschätzung des Koordinators aus `06` und `13`, nicht belegt und kein Bauauftrag. Jede der beiden
bräuchte eine eigene Frage an Marco und eine geänderte Regel 11.

| | Fire TV | iOS-App |
|---|---|---|
| Server | nichts Neues: derselbe Strom, dieselben Operationen; eine neue Art in `x-clients`, falls sie eigene Rechte braucht | nichts Neues am Strom; dieselbe Frage zu `x-clients` |
| Spieler | Die Kette der TV-App (Media3, eigener Leser, FFmpeg-Tondecoder) läuft voraussichtlich unverändert, weil Fire OS auf Android beruht | Media3 gibt es dort nicht. Der Spieler des Systems spielt MPEG-TS über HTTP nicht als endlosen Strom, sondern erwartet HLS. Nötig wäre eine eigene Kette (eigener Leser, Dekodieren über die Schnittstellen des Systems, eigener Tondecoder) oder eine fertige Engine wie die von VLC; beides ist ein eigener Entscheid zur Technologie |
| Formate | je Gerät neu zu erheben: Bild- und Tondecoder, Zeilensprung, MPEG-2 | H.264 und HEVC mit Hardware; AC-3 und E-AC-3 kennt das System; MPEG-2-Bild und MP2 wären zu prüfen |
| Pause | wie in der TV-App | eigener Dateispeicher der App; einfacher als im Browser auf dem iPhone |
| Bedienung | Fernbedienung ohne Zifferntasten auf manchen Geräten: Zifferneingabe am Bildschirm | Wischen wie in der Handy-App |
| Auslieferung | eigener Store, eigene Abnahme, keine Google-Dienste: Push und Kopplung der TV-App wären zu prüfen | eigener Store mit Prüfung, Entwicklerkonto, Signatur; Kopplung und Push neu |
| Messung | Stufe 0 für dieses Gerät wiederholen | Stufe 0 für dieses Gerät wiederholen |

Bis dahin erreichen iPhone und iPad Live-TV über den Browser, soweit Safari es kann (LTV-020); Fire TV
erreicht es nicht.
