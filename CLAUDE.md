# Slouchcat – Regeln für Agenten

Slouchcat ist ein selbst gehosteter Media-Server (Go-Server + React-PWA, ein Docker-Container). Massgeblich
sind `docs/spec/01-anforderungen-v1.md` (Spec), `docs/planning/03-plan-v1.md` (Plan),
`docs/planning/04-entscheidungen.md` (verbindliche Entscheide) und `docs/adr/`. Aktueller Stand:
`docs/dev/CURRENT_STATUS.md`. Bei Widerspruch gilt: Entscheidungsprotokoll > Plan > Spec.

## Sprache

- Dokumentation, Kommentare für den Auftraggeber und Commit-Erläuterungen für Marco: Deutsch in
  Schweizer Schreibweise (ss statt ß).
- Code, Bezeichner, Code-Kommentare, Commit-Titel und -Body: Englisch. Commit-Titel mit Bereich,
  z. B. `chore(server): add health endpoint and config loading`.

## Werkzeuge und Versionen

- Go: eine der zwei neuesten unterstützten Versionen, gepinnt in `server/go.mod` und `.tool-versions`.
  Go-Werkzeuge (sqlc, goose, oapi-codegen, golangci-lint) laufen über `go tool` aus `server/go.mod`.
  Ausnahme actionlint (Fassung in `.tool-versions`): lokal `go install`, in CI das Release-Archiv mit
  geprüfter SHA-256, weil es im Modulgraph des Servers nicht baut (ADR 0013, Nachtrag 28.11.2026).
- Node 24 LTS (lokal unter `~/.local/share/node`), pnpm Workspaces, `task` (Taskfile.yml) als einziger
  Einstieg: `task ci` baut und prüft alles, lokal wie in CI.
- Zweites Go-Modul `relay/` (die zwei Dienste aus Konzept 27), dieselbe Go-Version, `task relay:*`.
- Android: JDK 21 und Android-SDK ohne sudo unter `~/.local/share` (`scripts/install-android-tools.sh`),
  Gradle über den Wrapper in `android/`, Versionen im Versionskatalog `android/gradle/libs.versions.toml`;
  Einstieg `task android:*` (ADR 0039).
- Installationen mit sudo macht Marco selbst (`scripts/install-system-tools.sh`).

## Harte Regeln (Lint setzt sie durch, wo möglich)

1. **Generierter Code ist tabu.** `server/internal/api/gen/`, `server/internal/store/*q/`,
   `packages/api-client/src/generated/`, `packages/design-tokens/dist/` werden nur durch Codegen geändert.
   Quelle ändern (`api/openapi.yaml`, `server/queries/`, `server/migrations/`,
   `packages/design-tokens/tokens/`), dann `task gen`.
2. **Titelabfragen nur über `visibility`.** SQL mit `items`, `media_files` oder `tracks` sowie der Import
   von `store/systemq` sind nur in den Paketen `visibility`, `admin`, `library`, `metadata`, `jobs`,
   `notify`, `offline` erlaubt (Analyzer `itemsaccess`, `depguard`). Abfragen in `queries/scoped/` müssen
   `visible_items` enthalten. Nicht sichtbar heisst 404, nie 403. Fernsehaufnahmen (Konzept 32) stehen
   in eigenen Tabellen, nie in `items`: `store/recordingq` importiert nur das Paket `recording`
   (`depguard`), die anderen fragen seinen Dienst; Sichtbarkeit und Altersregel einer Aufnahme
   entscheidet `recording` (Konzept 32, Abschnitt 9), auch dort heisst nicht sichtbar 404.
3. **`os/exec` nur im Paket `transcode`**, immer `exec.CommandContext` mit Argumentliste, nie Shell
   (`forbidigo`). Einzige benannte Ausnahme: der Updater-Begleiter `server/cmd/updater` ruft
   `docker compose` auf (ADR 0024), für das Update und zum Ein- und Ausschalten des
   Multicast-Begleiters (Konzept 33), mit denselben Bedingungen. Für Fernsehen (Konzept 31) hat
   `transcode` zwei ffmpeg-Aufrufe: die Wandlung «Kompatibel» (`StartLiveCompat` mit `LiveCompatArgs`,
   Bild kopiert, Ton AAC, über `tee` als MPEG-TS auf `pipe:1` und fMP4 auf `pipe:3`) und das Umpacken
   «HLS-fMP4 → TS» (`StartLiveRepack` mit `LiveRepackArgs`). Beide lesen und schreiben nur über Pipes
   (`-protocol_whitelist pipe`, festes Eingabeformat), mit leerer Umgebung, leerem Arbeitsordner unter dem
   Cache und Grenzen für Adressraum und offene Dateien direkt nach dem Start; ffmpeg bekommt nie eine
   Adresse. Für Fernsehaufnahmen (Konzept 32) kommen zwei Aufrufe dazu, mit denselben Bedingungen: die
   Probe einer Aufnahme (`Runner.ProbeRecording`: ffprobe liest höchstens 2 MiB MPEG-TS von `pipe:0`,
   Ausgabe höchstens 1 MiB, höchstens 30 s) und die Wandlung für die Wiedergabe (`startRecordingFFmpeg`
   mit `recordingArgs`, nie die Startfunktion der Bibliothek, K32-S-16: MPEG-TS von `pipe:0`, den der
   Server aus der Aufnahme speist, fMP4-Segmente unter festen Namen in den leeren Laufordner, Bild
   kopiert oder kodiert, höchstens 150 Segmente je Lauf). Zwei benannte Abweichungen: Kodiert ein Lauf
   auf Hardware, enthält die Umgebung die feste Liste der Treibervariablen (`LIBVA_DRIVER_NAME`,
   `LIBVA_DRIVERS_PATH` oder `CUDA_VISIBLE_DEVICES`, `NVIDIA_VISIBLE_DEVICES`,
   `NVIDIA_DRIVER_CAPABILITIES`) und die Argumente nennen den Gerätepfad der Beschleunigung, sonst nie
   einen Pfad; die Grenze für den Adressraum gilt nur, wenn das Bild kopiert wird (Entscheid vom
   15. Dezember 2026). Ein gescheiterter Start geht nur als Fehlerklasse ins Log, nie mit seinem Text (er
   kann den Pfad der Aufnahme tragen). Der Mitschnitt selbst startet kein ffmpeg
   (`TestRecordingStartsNoTranscoder`, `TestRecordingWritePathImportsNoTranscoder`); nur der Empfang einer
   HLS-Quelle in fMP4 packt wie für Zuschauer vor dem Ring um (`StartLiveRepack`, Konzept 32, Abschnitt 6.3).
4. **Dateizugriff mit Benutzerdaten nur über `paths`.** Relativ zu registrierten Wurzeln, `..` wird
   verworfen, Symlinks nur innerhalb der Wurzeln.
5. **Migrationen nur vorwärts, nach Vorlage** (`server/migrations/TEMPLATE.sql.txt`):
   `-- +goose NO TRANSACTION`, `PRAGMA foreign_keys=OFF`, Änderungen, `PRAGMA foreign_key_check`,
   `PRAGMA foreign_keys=ON`. Keine Down-Migrationen. Vor jedem Lauf sichert der Server die Datenbank mit
   `VACUUM INTO` (letzte 5 behalten). Ab M1a: eingefrorene DB-Stände in `testdata/db/`.
6. **Streaming-Endpunkte als `http.Handler`** (Range, HLS, Bilder) mit Beschreibung in `api/openapi.yaml`;
   alle JSON-Endpunkte über den generierten strict server.
7. **Jede OpenAPI-Operation trägt `x-visibility`** (`public`, `account`, `scoped`, `system`, `admin`, `owner`;
   `account` = gültige Sitzung ohne gewähltes Profil, ADR 0005; `owner` = nur der Eigentümer mit Hauptprofil,
   ADR 0014). Antworten mit `ItemRef` sind `scoped`. Dazu nennt jede `account`- und `scoped`-Operation in
   `x-clients`, welche Bearer-Arten sie aufrufen dürfen (`app`, `tv`; ADR 0040); die anderen tragen keine
   Liste. Der Schema-Test
   schlägt sonst fehl; jede Operation braucht einen Eintrag im Vertragstest (`TestContractCoversEveryOperation`).
8. **Jede neue Seite hat einen Playwright-Tastaturtest** (Pfeiltasten, Tab, Enter, Zurück, sichtbarer
   Fokus, keine Fokusfalle). Gilt ab M1a. Dazu je Seite der Handy-App ein Oberflächentest
   (`XScreenTest`, Robolectric und Compose: jedes Bedienelement erreichbar und beschriftet, Zurück
   führt hinaus, zwei Breiten; Konzept 27 Abschnitt 12).
9. **Keine Farbe und kein Text hart im Code.** Farben nur aus Tokens (`stylelint`: `color-no-hex`,
   `declaration-strict-value`), Texte nur aus `web/src/locales/*.json` (`eslint-plugin-i18next`;
   neue Texte in `de` und `en`, `de-DE` bei ss-Wörtern und «Guillemets», ADR 0033). Benannte Ausnahme:
   die Sprachnamen in `web/src/i18n/languages.ts` und die Freigabebezeichnungen in
   `server/internal/model/ratings.go` sind Daten (ADR 0033, ADR 0034). Gilt auch für `android/`: Texte
   als erzeugte Ressourcen aus `web/src/locales` (Namensräume in `android/strings-namespaces.txt`),
   Farben aus den erzeugten `SlouchcatTokens` oder dem Thema (Lint `SlouchcatHardcodedText`,
   `SlouchcatHardcodedColor`). Nur für die Web-App: Admin und Zuschauer nutzen dieselben Komponenten
   aus `web/src/ui`.
10. **Keine Secrets in Logs.** Nur `slog` über den Redaction-Handler aus `internal/logging`; neue
    Schlüsselnamen mit Secrets in die Redaction-Liste und in den Test (seit Konzept 25 auch `seerrapikey`,
    `newpassword`, `radarrapikey`, `sonarrapikey`, seit Konzept 27 `apptoken`, `devicetoken` und
    `slouchcatdevice` für App- und Gerätetoken und die Gerätekennung, `voucher` für den Kopplungsgutschein,
    `pickup`, `pickuphash` für das Abholgeheimnis, `pairid`, `meetingpointid` für die Treffpunkt-Kennung,
    `packet`, `sealedtoken` und `fcmtoken` für das Google-Token, seit Konzept 31 `streamurl`, `sourceurl` und
    `sourceaddress` für die Adressen von Fernsehquellen, `guideurl` für Programmdaten, `playlisturl` und
    `segmenturl` für HLS-Quellen und `logourl` für Senderlogos; `password` steht schon drin). Seit Konzept 31 maskiert die
    Redaction auch die Parameter `username`, `password`, `user`, `pass`, Benutzerangaben vor dem Host
    (`://benutzer:passwort@`) und das Xtream-Pfadmuster `/live/<benutzer>/<passwort>/<id>.ts`; Fehlertexte
    einer Fernsehquelle gehen zusätzlich durch deren Wäscher (`internal/live/scrub.go`). In `android/`
    nur über `com.slouchcat.core.api.log.Log` (gleiche Schlüsselendungen wie der Server, Werte als Felder);
    `android.util.Log`, `println` und `printStackTrace` meldet die Lint-Regel `SlouchcatDirectLog`.
11. **Keine Nicht-Ziele bauen** (Spec "Non-Goals": Musik (ausser Live-Webradio, Frage 23), Fotos, Live-TV
    (benannte Ausnahme nach Frage 40 und Konzept 31: Live-TV im Umfang des Konzepts,
    `docs/planning/31-live-tv/README.md`; gebaut wird erst auf Marcos Bauauftrag, ohne
    vorgeschaltete Mess-, Versuchs- oder Prototypenphase; Messungen, Benchmarks und Langläufe nur auf Marcos
    Auftrag (Konzept 31, Abschnitte 17.3 und 18). Zweite benannte Ausnahme nach Frage 41 und Konzept 32:
    Fernsehaufnahmen im Umfang des Konzepts, `docs/planning/32-aufnahmen/README.md` (Einzel-, Sofort- und
    Serienaufnahmen je Konto, Abspielen auch laufender Aufnahmen); auch dort ohne Mess-, Versuchs- oder
    Prototypenphase. Gebaut wird auf einem eigenen Zweig auf Marcos Wort vom 19. Dezember 2026; die
    Freigabe des Konzepts und seiner Entscheide (Abschnitt 21.2) durch Marco steht aus, und Merge, Tag,
    Release sowie jede Änderung an produktiv, test oder dev gibt es nur auf sein ausdrückliches Wort. Die
    Pakete 6 und 7 (Oberflächen) beginnen erst, wenn das Mockup vorliegt. Timeshift im
    Server ausserhalb tatsächlicher Aufnahmen, rückwirkende Aufnahme, Catch-up, automatische Löschung und
    Aufbewahrungsregeln, Qualitätsprofile und Komprimierung von Aufnahmen, senderübergreifende
    Serienaufnahmen, Export von Aufnahmen in Bibliotheken, Xtream-VOD, eigenes VPN, DRM und weitere Clients
    bleiben Nicht-Ziele), TV-Apps und native Apps
    (zwei benannte Ausnahmen: die Android-Handy-App nach Frage 35
    und Konzept 27 und die Android-TV-App nach Frage 34 und Konzept 26; Apple TV, webOS, Tizen, Fire TV und
    native iOS-Apps bleiben Nicht-Ziele), Plugins,
    algorithmische Empfehlungen, Trakt-Login, eigene Wunschverwaltung (Seerr bleibt die Wunschverwaltung;
    erlaubt sind nur Wünsche über Seerr nach Frage 33 und ADR 0037: anlegen, Zustand zeigen, zurückziehen,
    Verfügbarkeit melden, Freigeben/Ablehnen nur als Durchreichen für Administratoren), Steuerung von Arr/Seerr
    (zwei Ausnahmen nach ADR 0037: in Seerr die Benutzer der Konten und den Sammelbenutzer anlegen und pflegen,
    also E-Mail, Passwort, Rechte und Limit; in Radarr und Sonarr den Profil-Tag anlegen und anhängen und
    Warteschlange und Dateistand der gewünschten Titel nur lesen (`queue`, `movie?tmdbId`, `series?tvdbId`).
    Qualitätsprofile, Warteschlangen ändern, Webhooks eintragen, Suchen, Hinzufügen, Löschen, Tags entfernen
    und SABnzbd bleiben verboten), Mandanten, Cloud (zwei benannte Ausnahmen nach Frage 35: die Vermittlung für
    das Einrichten eines Fernsehers per Scan und die Push-Weiterleitung an die Handy-App, zwei getrennt
    betriebene Dienste aus dem Modul `relay/`. Sie halten keine Konten und keine Inhalte und sehen Pakete
    und Meldungen nur verschlüsselt), YouTube-Downloads). Nichts aus einem späteren Meilenstein vorziehen.
12. **Entscheid im Server, offline nur Nachschlagen.** Der Client implementiert keine Sichtbarkeits- oder
    Altersregel (Plan 2.1, Prinzip 1).
13. **Wirkung nach aussen nur mit Riegel des Testbetriebs** (ADR 0057). Jede Stelle im Server, die nach
    aussen sendet (HTTP mit anderer Methode als GET und HEAD, SMTP, Web-Push) oder in einem Medienordner
    schreibt oder löscht, ist im Testbetrieb (`SLOUCHCAT_SANDBOX=on`) gesperrt: Ein Job endet mit
    `model.ErrSandbox` «übersprungen», ein Aufruf aus der Oberfläche bekommt 409 `sandbox`, ein
    Schritt im Hintergrund entfällt, ohne einen Fehlerzustand zu hinterlassen. Jede solche Stelle steht
    in `server/internal/sandboxguard/sites.txt`: gesperrt mit ihrem Test `TestSandbox…` (falsches
    Gegenüber, kein Aufruf kommt an), begründet als «liest nur» oder «bleibt in der Installation», oder
    als Helfer, dessen Aufrufer einzeln beurteilt werden; sonst schlägt
    `TestSandboxCoversEveryOutwardSite` fehl. Der Schalter kommt nur aus der Umgebung, nie aus der
    Datenbank oder der Verwaltung. Fernsehen läuft im Testbetrieb genau wie produktiv (Entscheid vom
    14. Dezember 2026, Nachtrag in ADR 0057): Empfänge, Listen, Programmdaten und Xtream-Aufrufe sind
    GET und «lesen nur», es gibt keine Sperre und kein `SLOUCHCAT_SANDBOX_LIVE_SLOTS`, nur die Plätze je
    Quelle. Jeder Abruf unter `internal/live` bleibt eine Stelle der eigenen Art `live` in `sites.txt`
    (GET als «liest nur», der Weg zum Multicast-Begleiter als «bleibt in der Installation»), damit ein
    neuer beurteilt wird. Der Aufnahmeordner (Konzept 32, K32-S-01, K32-S-02, K32-S-18 bis S-20) hat die
    eigene Klasse `marked`: Jede Stelle, die dort schreibt oder löscht, steht so in `sites.txt` mit ihren
    Tests `TestSandboxRecording…` (falsches Gegenüber: ein Ordner mit der Marke von produktiv; nichts
    wird geschrieben, die Marke bleibt Byte für Byte gleich). Geschrieben und gelöscht wird nur über den
    Typ `store.Account` und nur, wenn die Marke `.slouchcat-recordings` die Kennung aus
    `recording.store` und den laufenden Betrieb trägt. Eine Marke entsteht nur in einem leeren Ordner,
    den der Betreiber festlegt, nie in einem Ordner, über dem schon eine Marke liegt; eine vorhandene
    wird nie geändert, ersetzt oder gelöscht. `refresh.sh` und `dev-deploy.sh` übernehmen
    `compose.recordings.yaml` nicht, und ihr Riegel (c) hält bei einem beschreibbaren `/recordings` an.

## Arbeitsweise

- Jeder Planschritt ist ein eigener Commit; nicht pushen, bevor Marco das Remote eingerichtet hat.
- **Drei Umgebungen** (Konzept 29, `docs/dev/UMGEBUNGEN.md`): produktiv (CT 190) ist der Betrieb
  und wird von den Skripten nur gelesen. Test (CT 191) prüft Releases und den Update-Schritt an
  einer frischen Kopie von produktiv. Dev (CT 192) zeigt einen Zweig vor dem Merge, eingespielt mit
  `scripts/env/dev-deploy.sh`. **Auf produktiv und test nie ein Zweig-Image.**
- Geprüft wird in vier Stufen (Entscheid vom 4. November 2026, Stufe 4 seit Konzept 29;
  Einzelheiten in `docs/dev/SETUP.md` «Teststufen»):
  1. **Beim Arbeiten und je Planschritt:** nur das Betroffene: `task check:fast` und die Tests, die
     der Schritt anfasst (`go test ./internal/<paket> -run <Test>`, `task e2e:quick -- <spec>`,
     `task storybook:test` bei geänderten Bauteilen in `web/src/ui`). Kein `task ci`, keine ganze
     e2e-Suite und kein voller Build nach jeder Änderung. DoD-Belege (Befehl und Ausgabe) je Schritt.
  2. **Vor dem Pull Request, einmal auf dem fertigen Zweig:** `task ci` grün, Belege in den PR,
     `docs/dev/CURRENT_STATUS.md` aktualisieren. Spätere Korrekturen: `task check:fast` plus
     gezielte Tests; die CI prüft den neuen Stand vollständig.
  3. **GitHub CI:** prüft jeden PR vollständig; gemergt wird nur mit grünem Gate `ci`. Ein Commit auf
     main, dessen Inhalt ein grüner PR-Lauf schon vollständig geprüft hat, übernimmt dieses Ergebnis
     (ADR 0013, Nachtrag 15. November 2026); sonst und einmal pro Woche prüft die CI main vollständig.
  4. **Abnahme am Kandidaten** (Konzept 29): Marco installiert den Kandidaten auf test über die
     Update-Funktion und prüft ihn dort, bevor er «latest» wird.
- **Kandidat und Freigabe** (Konzept 29, ADR 0056): Ein Tag ist ein Kandidat und ersetzt den
  liegenden; «latest» setzt nur der Freigabe-Lauf `promote.yml` auf Marcos Wort. Tag und
  Freigabe-Lauf nur auf Marcos ausdrückliches Wort für dieses Release, oder durch Marco selbst.
  Getaggt wird nie, solange ein Release-Lauf läuft. Getaggt wird nur ein Commit, der Stufe 3 von
  Konzept 29 enthält (eine Eilkorrektur auf einem gepushten Zweig `release/X.Y` mit
  `release.yml` und `release-*.sh` von `main`), und alte Release-Läufe werden nie neu gestartet:
  Sonst wird der Tag sofort «latest». Ablauf: `docs/dev/HANDOVER.md`, Abschnitt 5.
- Messwerte nach `docs/perf/<Mx>.md`; neue Architekturentscheide als ADR in `docs/adr/`.
- **Verträglichkeit für die Apps:** Neben der Regel «Vertrag = Tag» (jede veröffentlichte
  Vertragsfassung hat ihren Tag) gilt für Operationen mit `x-clients` und die öffentlichen
  Operationen der Apps `docs/dev/VERTRAEGLICHKEIT.md`: kein Bruch von einem Release aufs nächste,
  sondern alt und neu nebeneinander, mindestens 90 Tage und mindestens 30 Tage nach einer
  App-Version im Store, die das Neue kann. `TestXClientsCompatibility` prüft es gegen den Stand aus
  `task server:freeze:x-clients`. Verbindlich ab der ersten öffentlichen App-Version (K27 Stufe 10);
  bis dahin Übung.
- Platzhalter wie TODO ohne Umsetzung, übersprungene Tests oder Stub-Tests gelten als Blocker, nicht als
  Fortschritt.

## Agenten und Prüfungen

Diese Regeln gehen den allgemeinen OMC-Vorgaben in `~/.claude/CLAUDE.md` vor («keep iterating»,
Verifier für jede Abnahme).

- **CI-Arbeit nach dem Skill `slouchcat-ci`** (`.claude/skills/slouchcat-ci/SKILL.md`): rote Läufe
  zuerst mit `task ci:failures RUN=<id>` lesen, nie ganze Job-Logs in den Kontext; Workflow-Änderungen
  nur mit grünem `task ci:workflows` und mit Messung vor und nach der Änderung.

- **Höchstens drei Executor-Agenten gleichzeitig.** Ganze Go-Suite unter `-race`, e2e-Läufe und
  Storybook nur über die Task-Ziele starten (`task server:test`, `task e2e`, `task ci:e2e:parallel`,
  `task storybook:test`), nicht direkt mit `go test -race ./...` oder `pnpm exec playwright test`:
  Die Ziele warten auf einen von zwei Plätzen der Maschine (`scripts/heavy-slot.sh`). Parallele
  e2e-Läufe brauchen eigene Ports (`E2E_PORT=8197`, `8297` …).
- **Executor:** prüft nach Stufe 1 und meldet Befehl, Ausgabe und Commit-SHA.
- **Verifier und Reviewer:** lesen diese Belege und wiederholen keinen Lauf auf derselben SHA. Eigene
  Läufe nur gezielt, für eine Lücke oder einen Zweifel. `task ci` startet nur der Koordinator vor
  dem PR.
- **git-master:** nach Cherry-pick oder Merge ohne Konflikt keine Tests; nach einem gelösten Konflikt
  `task check:fast`.
- **Höchstens drei Korrekturversuche** je roter Prüfung, dann anhalten und mit Befund melden. Nie
  grün machen durch Überspringen (`.skip`, `.only`, `t.Skip`), mehr Wiederholungen, längere Timeouts
  ohne Begründung oder gelockerte Grenzen.
- Flake-Suche mit `-count=N` oder `--repeat-each` nur für ein Paket oder einen Test, nicht für die
  ganze Suite.
- **Design und Oberflächen:** Dafür gibt es die Agents in `.claude/agents/` (`design-director`,
  `ux-architect`, `brand-designer`, `motion-designer`, `ui-engineer`, `design-reviewer`,
  `design-qa`, dazu `library-docs` für Bibliotheksdoku); Werkzeuge, Skills und Zuordnung stehen in
  `docs/dev/DESIGN-WERKZEUGE.md`. Skills von
  aussen sind Ratschläge, dieses Dokument geht vor. Wer gestaltet oder baut, prüft nicht selbst.
- Echte Medienbilder für Mockups nur aus `~/.local/share/slouchcat-design/media`
  (`scripts/design-media.sh`), nie in Git, nie in öffentliche Artefakte oder PR-Texte.
