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
   `visible_items` enthalten. Nicht sichtbar heisst 404, nie 403. Live-TV (Konzept 28, ADR 0046): Die
   Tabellen von `store/liveq` lesen und schreiben nur die Pakete unter `internal/live` (`depguard` `liveq`);
   `live` steht nicht in der Liste oben, fragt also `items`, `media_files` und `tracks` nie ab
   (`itemsaccess` prüft auch `store/liveq`). Sender, Sendungen und Aufnahmen sind keine Titel.
3. **`os/exec` nur im Paket `transcode`**, immer `exec.CommandContext` mit Argumentliste, nie Shell
   (`forbidigo`). Einzige benannte Ausnahme: der Updater-Begleiter `server/cmd/updater` ruft
   `docker compose` auf (ADR 0024), mit denselben Bedingungen. Zusatz A-11 (ADR 0046): Einen Prozess
   per Systemaufruf ersetzen (`execve`) darf nur die Hülle vor Live-FFmpeg in `internal/transcode`
   (Unterpaket `contain`, Unterbefehl `sandbox-exec`, `unix.Exec`), mit Argumentliste und eigener kleiner
   Umgebung; `syscall.Exec`, `unix.Exec`, `syscall.ForkExec` und `os.StartProcess` meldet `forbidigo`
   ausserhalb von `internal/transcode`. Benannte bestehende Ausnahme: der Neustart nach dem
   Wiederherstellen einer Sicherung (`reexec` in `server/cmd/slouchcat`) ersetzt den Server mit
   `syscall.Exec` durch sein eigenes Programm mit seinen eigenen Argumenten (`nolint` mit Begründung).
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
   führt hinaus, zwei Breiten; Konzept 27 Abschnitt 12) und je Seite der TV-App ein Tastentest mit
   Steuerkreuz (`XScreenTest` in `android/app-tv`, Robolectric und Compose mit Tastenereignissen von
   Steuerkreuz, OK und Zurück über `testing/Dpad.kt`: jeder Knopf erreichbar, Fokus sichtbar, Zurück
   führt hinaus, keine Fokusfalle; Konzept 26 Abschnitt 9). Für Live-TV liefert jede Stufe alle drei
   Tests in derselben Stufe, weil jede Stufe Web, TV-App und Handy-App bekommt (Konzept 28, E-28-01 (c)).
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
    `packet`, `sealedtoken` und `fcmtoken` für das Google-Token, seit Konzept 28 `cookie`, `setcookie`,
    `username`, `sourceurl`, `streamurl`, `epgurl`, `playlisturl`, `manifesturl`, `segmenturl`, `keyurl`,
    `sourceheaders`, `headers` und `xtreamuser` für Adressen, Kopfzeilen und Zugangsdaten der IPTV-Quellen;
    `password` steht schon drin). Konzept 28 (`docs/planning/28-live-tv/12-sicherheit.md` 5.4) bringt dazu
    in Abfragen `lt` und die Zugangsdaten von Xtream und anderen Quellen (`username`, `user`, `password`,
    `pass`, `passwd`, `pwd`, `u`, `p`, `auth_token`, `api_token`, `access_key`, `hash`, `jwt`, `session`,
    `sid`) sowie jeden Namen, der auf `token`, `key`, `pass`, `pwd`, `secret`, `sig`, `signature` oder `auth`
    endet; im Pfad den Benutzerteil vor dem Host und die Benutzer- und Passwortteile der Xtream-Pfade;
    zusammengesetzte Werte (`http.Header`, `url.Values`, `[]string`, Zuordnungen) Element für Element.
    `lt` und `url` sind bewusst keine Schlüsselendung. Antwortkörper von Quellen, M3U-Zeilen und die rohe
    Fehlerausgabe von FFmpeg kommen nie ins Log. In `android/`
    nur über `com.slouchcat.core.api.log.Log` (gleiche Schlüsselendungen wie der Server, Werte als Felder);
    `android.util.Log`, `println` und `printStackTrace` meldet die Lint-Regel `SlouchcatDirectLog`.
11. **Keine Nicht-Ziele bauen** (Spec "Non-Goals": Musik (ausser Live-Webradio, Frage 23), Fotos, TV-Apps und native Apps (zwei benannte Ausnahmen: die Android-Handy-App nach Frage 35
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
    **Live-TV ist kein Nicht-Ziel mehr (Frage 37, Konzept 28). Stand: Konzept freigegeben (29. November 2026);
    Baufreigabe der Stufen 0 bis 6 am 29. November 2026 (dritter Nachtrag zu Frage 37), Bau läuft; Baufreigabe der
    Stufe H (Quellen im Heimnetz, UDP, RTP, Multicast) am selben Tag, gebaut direkt nach 1a und vor 1b (vierter
    Nachtrag zu Frage 37). Die Stufen L, W und E haben keine Baufreigabe; für sie gilt dasselbe wie für ein Nicht-Ziel.** Gemeint ist Internetfernsehen aus IPTV-Quellen mit
    Programmzeitschrift, persönlichem Timeshift und Aufnahmen von Fernsehsendern (`docs/planning/28-live-tv/`,
    ADR 0046, angenommen am 29. November 2026, mit den benannten Ausnahmen A-1 bis A-12). Gebaut wird nur, was zu einer Stufe mit Baufreigabe
    gehört; die Messungen der Stufe V sind gestrichen und kein Tor mehr. Für die Stufen L, W und E: keinen
    Code, keine Migration, keinen Vertrag, nichts vorbereiten, bis Marco die Stufe ausdrücklich freigibt. Jede
    Live-Umwandlung nur mit wirksamer Sperre (Landlock und Seccomp, hart oder Abbruch); ohne Sperre nur der
    Direktweg (E-28-04 (b)). Auch nach einer Baufreigabe verboten bleiben physische Tuner, SAT>IP, HDHomeRun,
    TVHeadend, DVB, DRM und jede Umgehung, Catch-up und serverweite Archive, gemeinsame Timeshift-Puffer und
    Aufnahmebibliotheken, Xtream-VOD und -Serien, Multi-View und Bild-in-Bild, Verbindungslimits je Anbieter
    (der Schalter «Vorladen für Sender dieser Quelle» nach Marcos Antwort E-28-02 ist kein Limit: er schaltet
    nur den vorsorglichen Empfang einer Quelle ein oder aus; eine Zahl je Quelle gibt es nicht), Werbeerkennung, KI, Übernahme von Aufnahmen in die Bibliothek und alles Weitere aus der Ausschlussliste
    (`docs/planning/28-live-tv/anhang/auftrag-2026-11-28.md` Abschnitt 16). Webradio bleibt ohne Aufnahmen.
    Fire TV bleibt Nicht-Ziel dieses Repos (Marcos Antwort E-28-60 vom 28. November 2026: wird für Live-TV
    nicht betrachtet). Marcos Antworten auf die 69 Fragen des Konzepts stehen in
    `docs/planning/28-live-tv/20-offene-entscheidungen.md`. Die übrigen Nicht-Ziele oben gelten unverändert.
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
    Datenbank oder der Verwaltung.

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
