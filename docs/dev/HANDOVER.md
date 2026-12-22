# Übergabe an eine neue Hauptsession

Stand: 21. Oktober 2026, 14 Uhr (letzte Aktualisierung vor dem Accountwechsel). Diese Datei ersetzt das Gedächtnis der bisherigen Hauptsession (Claude Code,
Account 1). Wer sie liest, übernimmt die Rolle der Hauptsession. Alles andere steht im Repository:
`docs/dev/CURRENT_STATUS.md` (Stand mit Belegen), `docs/planning/03-plan-v1.md` (freigegebener Plan),
`docs/planning/04-entscheidungen.md` (verbindliche Antworten von Marco), `CLAUDE.md` (Regeln für Agenten).

## 1. Wer Marco ist und wie er arbeitet

- Marco ist kein Entwickler. Er entscheidet, bestätigt und testet am Handy; er schreibt keinen Code.
- Deutsch, Schweizer Schreibweise (ss statt ß), du. Antworten in Klartext, Fachbegriffe erklären.
- Code, Bezeichner, Commits und PR-Beschreibungen auf Englisch, Commit-Titel mit Bereich:
  `feat(web): …`, `docs(status): …`. Dokumentation auf Deutsch.
- Befehle mit sudo führt nur Marco aus, im Terminal-Panel der App (`run_in_terminal`, dann `read_terminal`).
  Schlüssel und Passwörter nie im Chat; Marco trägt sie selbst in `deploy/.env` ein (gitignored).
- Marco hat nur Android-Testgeräte. iOS, iPadOS und Safari gelten als ungeprüft (Entscheid 2).

## 2. Rolle der Hauptsession

Die Hauptsession baut nichts selbst. Sie

1. startet pro Meilenstein eine **frische Session** mit vollständigem Briefing (Vorlage in Abschnitt 7),
2. meldet Marco Zwischenstände in ein, zwei Sätzen, wenn eine Session einen Turn beendet,
3. prüft am Ende den Pull Request (Checks, „Not covered"), holt Marcos Wort zum Merge ein,
4. merged, zieht `main` nach, **baut das Docker-Image neu** und startet den Container (Abschnitt 5),
5. trägt Marcos Antworten und Testergebnisse ins Entscheidungsprotokoll bzw. in `docs/perf/` ein,
6. schlägt den nächsten Meilenstein als Karte vor (`start_session`, own_initiative).

Regeln, die sich bewährt haben:

- **Nie direkt nach `main` pushen.** Der Sicherheitsfilter lehnt das ab (CI-Bypass). Immer Branch plus
  Pull Request, auch für Einzeiler. Merge nur mit Marcos Wort, ausser er hat es für einen konkreten PR
  vorab erlaubt.
- **Der Arbeitsbaum ist geteilt.** Andere Sessions (Meilenstein-Sessions, Marcos Ideensammlung) wechseln
  den Branch im selben Ordner. Vor jeder Git-Aktion `git branch --show-current` und `git status` prüfen,
  nichts verwerfen. `main` ohne Branchwechsel aktualisieren: `git fetch origin main:main`.
- **Image nie aus dem Arbeitsbaum bauen**, sondern aus einem sauberen Worktree von `origin/main`
  (Abschnitt 5), sonst landet halbfertiger Code im laufenden Container.
- CI-Läufe nicht pollen. PR an die Session binden (`bind_pr`) und Auto-fix einschalten (`set_monitor`),
  dann weckt die App bei Fehlern.
- Jede Meilenstein-Session beginnt mit den Fragen aus `04-entscheidungen.md`, die „vor Mx" fällig sind,
  und trägt die Antworten mit Datum ein.

## 3. Stand der Meilensteine (Plan: 12 Meilensteine, M0 bis M10)

| Meilenstein | Stand | Pull Request |
|---|---|---|
| M0 Fundament | gemerged | #0 (direkt), Merge 98c17b8 |
| M1a Scan, Direct Play, Startseite | gemerged | #1, Nachtrag #2 (Proxmox-Testcontainer 190, SMB-Messung) |
| M1b HLS, Seeking, Stream-Tokens, Bildpipeline, Design, arm64 | gemerged | #3 |
| M2 Konten, Profile, Zugriff, HTTPS | gemerged | #4 |
| M3 Bibliothek komplett (Serien, Versionen, Extras, Trailer, Pflege, 60k-Lasttest) | gemerged | #5 |
| M4 Wiedergabe komplett (Geräteprofile, HDR je Backend, Spuren, Limits, Intro-Skip) | gemerged | #6 |
| M5 Offline (fMP4-Downloads, Staffel/Auto, Offline-PIN und -Schauzeit, Merge, Entzug) | gemerged | #10 |
| M6 Hörbücher und Podcasts | gemerged 21.10. | #11 |
| CI: Go-Testlimit 30 min | gemerged 21.10. | #12 |
| M7 Entdecken und Kuratierung (Cat's Empfehlungen, Reihen, FTS-Suche, Trakt-Reihen, Favoriten) | gemerged 21.10. (Merge dd0aa9f); CI-Job-Limit dabei auf 75 min angehoben | #14 |
| M8 Administration und Benachrichtigungen | gemerged 22.10. (Merge `f7c57e6`) | #15 |
| M9 Integrationen (Radarr/Sonarr lesend, Seerr-Bereich, Bazarr, SABnzbd) | offen; Frage 10 vorab | |
| M10 Härtung und Release | offen | |

Weitere offene Pull Requests: #9 `claude/ideas-collection` ist Marcos Ideensammlung für nach 1.0 (nicht
Teil der Meilensteine; mergen nur auf sein Wort).

**Stand bei der Übergabe (21. Oktober):** M0 bis M7 waren in `main`; die neue Hauptsession hat die Übergabe
gelesen, M8 als Karte vorgeschlagen und nach dem Merge das Image neu gebaut.

**Stand am 22. Oktober:** M0 bis M8 sind in `main` (M8 als Pull Request #15, Merge `f7c57e6`), das Docker-Image
auf Marcos Rechner ist auf dem M8-Stand neu gebaut, der Container ist `healthy`. Keine Meilenstein-Session läuft.

**Nächste Schritte der Hauptsession:** (1) M9 „Integrationen" als frische Session vorschlagen (Briefing nach
Abschnitt 7; Spec-IDs I-1 bis I-4, I-6 und E-4 Filter „in Beschaffung"; Entscheide 5.1 und 5.6; **Entscheidungsfrage
10 ist vorab fällig**: wer wünschen darf und wie Konten den Seerr-Benutzern zugeordnet werden; vorab klären, welche
Instanzen von Radarr, Sonarr, Overseerr oder Jellyseerr Marco im Netz hat und wo deren Schlüssel herkommen).
(2) Danach M10 Härtung und Release. (3) Nach jedem Merge Image neu bauen (Abschnitt 5). Offen aus M5 bis M8 bei
Marco: Android-Checklisten (jetzt auch M8: E-Mail und Web-Push mit echten Zugangsdaten), QSV-Erkennung des
Assistenten auf CT 190, O-6-Langzeittest bis 19. November. Telegram ist gebaut, aber nur gegen die Attrappe
geprüft (Entscheid vom 21. Oktober).

## 4. Offene Punkte bei Marco (nicht blockierend)

- Android-Checklisten: M5 (`docs/perf/M5.md` Abschnitt 7: Download, Staffel, Flugmodus, „nur WLAN") und
  M6 (`docs/perf/M6.md` Abschnitt 5: Hörbuch, Podcast, Flugmodus mit Kapitelsprung). Ergebnisse trägt die
  Hauptsession ein.
- Offline-Spike: **erledigt in M10.** Der Spike-Endpunkt `/spike/{variant}` und
  `SLOUCHCAT_SPIKE_DIR` sind entfernt (Sicherheitsreview vom 23. Oktober 2026, H-7); die Tage 3
  und 8 am Handy entfallen mit dem Entscheid, keine weiteren Gerätetests zu machen.
- O-6-Langzeittest (30 Tage ab 20. Oktober, Protokoll `docs/perf/M5-o6-langzeittest.md`): wird in M7
  weitergeführt und erst nach dem 19. November abgehakt.
- HTTPS-Zugang (K-8) mit Marcos echter Domain testen.
- Entscheidungsprotokoll: Frage 9 Trakt-Teil (vor/in M7), Frage 10 Wünschen (vor M9).

## 5. Betrieb auf Marcos Rechner

- Linux Mint 22.3, Host „Gaming", Benutzer `marco`. NVIDIA-GPU mit NVIDIA-Container-Laufzeit.
- Werkzeuge: Go, pnpm, task unter `~/.local/bin` (ggf. `export PATH="$HOME/.local/bin:$PATH"`); Node 24
  unter `~/.local/share/node`, verlinkt nach `/usr/local/bin`; Docker 29 mit Compose; ffmpeg; gh CLI
  angemeldet als MarcoBrechbuhl. Marco ist in der Gruppe `docker`; bis zur Neuanmeldung braucht er
  `sg docker -c "…"`. Für die Hauptsession funktioniert `sg docker -c` ebenfalls.
- Laufender Server: Container `slouchcat` aus `deploy/compose.yaml`, Image-Tag
  `ghcr.io/slouchcat/slouchcat:${SLOUCHCAT_VERSION}` (Standard: der Wert hinter `:-` in
  `deploy/compose.yaml`, die Fassung des Releases, zu dem die Datei gehört), Port 8096, Daten in Volumes,
  Medien read-only von SMB/NFS. Seit dem Tag `v1.0.0` veröffentlicht die CI das Image selbst; für
  einen Stand zwischen zwei Releases wird es weiterhin lokal gebaut (Befehl unten).
  `deploy/.env` enthält TMDB- und YouTube-Schlüssel (nie committen, nie anzeigen).
- Umgebungen auf Proxmox `pve2` (Konzept 29): produktiv CT 190, test CT 191, dev CT 192, alle mit
  Intel QuickSync; Anleitung und Wer-darf-was in `docs/dev/UMGEBUNGEN.md`.
- **Image nach jedem Merge neu bauen** (aus sauberem Worktree, nie aus dem Arbeitsbaum):

```bash
cd /mnt/Nerdcloud/NerdcloudDaten/06_KI/01_Slouchcat && git fetch origin && W=/tmp/slouchcat-build && rm -rf "$W" && git worktree prune && git worktree add --detach "$W" origin/main && (cd "$W" && sg docker -c "docker build -f deploy/Dockerfile --build-arg VERSION=\$(git describe --tags --match 'v[0-9]*' --always) -t ghcr.io/slouchcat/slouchcat:\$(grep -oP 'SLOUCHCAT_VERSION:-\K[0-9.]+' deploy/compose.yaml) .") && (cd deploy && sg docker -c "docker compose up -d slouchcat") && git worktree remove --force "$W"
```

- Kontrolle: `cd deploy && sg docker -c "docker compose ps"` muss `healthy` zeigen.
- **Abnahme vor dem Merge auf dev, nicht mehr auf CT 190** (Konzept 29): Ein Zweig, den Marco vor
  dem Merge sehen soll, läuft auf dev (CT 192) mit `scripts/env/dev-deploy.sh <zweig>`. Das Skript
  prüft die Wächter des Testbetriebs für genau diesen Commit, baut das Image auf dev aus
  `git archive`, frischt die Daten von dev aus produktiv auf und startet im Testbetrieb
  (`docs/dev/UMGEBUNGEN.md`, «Einspielen auf dev»). **Auf produktiv (CT 190) und test (CT 191) läuft
  nie ein Zweig-Image.** Der frühere Weg, ein Archiv auf CT 190 zu bauen und dort zu starten, entfällt
  samt den Einmalskripten `.omc/ct190-*.sh`. Schreibend per SSH geht weiter nur über das
  Terminal-Panel.
- **dev behält seine Daten: immer `--keep-data`.** Ohne die Option ersetzt produktiv alle Daten von dev, also
  auch dort angelegte Fernsehquellen und Aufnahmen. `--keep-data` gilt für denselben Zweig; zusammen mit
  `--replace` auch für einen anderen, wenn der Commit auf dev ein Vorfahre des neuen ist
  (`docs/dev/UMGEBUNGEN.md`, «Einspielen auf dev»).
- **dev hat einen eigenen Updater-Begleiter** (Entscheid vom 22. Dezember 2026). `dev-deploy.sh` baut ihn aus
  demselben Commit wie den Server. Er ist nur dazu da, den Multicast-Begleiter zu schalten; Releases
  installiert er auf dev nicht.
- **Fernsehaufnahmen** (Konzept 32): Paket `server/internal/recording`, eigener Ordner unter `/recordings`
  über `deploy/compose.recordings.yaml`. Einrichten: `docs/INSTALLATION.md`, «Aufnahmen von Fernsehen»;
  Benutzung: `docs/benutzer/aufnahmen.md`; Konzept und Abschlussbericht: `docs/planning/32-aufnahmen/`;
  Architektur: ADR 0062. Auf test und dev kommt nie der Ordner von produktiv schreibbar dazu, sondern ein
  eigener Versuchsordner (`docs/dev/UMGEBUNGEN.md`, «Aufnahmen auf dev und test»). Was von produktiv kopiert
  ist, nimmt dort nie auf.
- **Multicast-Begleiter** (Konzept 31 und 33): ein Schalter in der Verwaltung, ausgeführt vom
  Updater-Begleiter; Slouchcat startet dabei kurz neu. Konzept:
  `docs/planning/33-multicast-begleiter-einschalten.md`, ADR 0024; Betrieb: `docs/INSTALLATION.md`,
  «Fernsehen über Multicast».
- **Release:** der Tag `vX.Y.Z` löst `.github/workflows/release.yml` aus (Image auf ghcr.io,
  `manifest.json` für die Update-Prüfung). Seit Konzept 29 Stufe 3 ist ein Tag ein **Kandidat**:
  Vorabversion ohne «latest» und ohne `:latest`; «latest» setzt nur der Freigabe-Lauf
  `promote.yml` (Ablauf unten). Die Beschriftung des annotierten Tags ist der Text der
  Release-Notes, die erste Zeile («Slouchcat X.Y.Z») fällt als Betreff weg. Regel: **jede Anhebung
  von `info.version` in `api/openapi.yaml` wird beim Merge auf Marcos Wort getaggt**, sonst zeigen die
  Versionsstellen in `deploy/` und der Update-Hinweis auf einen Stand, den es nicht gibt. Vorher die
  Versionsstellen prüfen (`deploy/.env.example`, `deploy/compose.yaml`, `deploy/compose.updater.yaml`
  mit dem Standard-Tag des Updaters, dieser Abschnitt). `deploy/README.md` und `docs/INSTALLATION.md`
  tragen seit Konzept 29 Stufe 1 keine Fassung mehr: Sie holen `compose*.yaml`, `Caddyfile` und
  `env.example` (die Vorlage der `.env`) von «latest», und der Release-Lauf hängt diese Dateien an.
  Tag und Freigabe-Lauf nur auf Marcos ausdrückliches Wort für dieses Release, oder durch Marco
  selbst (Entscheid F-1 von Konzept 29; der Auto-Modus einer Session legt keine öffentliche
  Oberfläche ohne dieses Wort an).
- **Übersetzungen nachziehen, vor jedem Release, auch vor einem Patch** (Konzept 22, Abschnitt 4.8;
  `docs/i18n/README.md`): Zwischen zwei Releases dürfen den zwanzig Sprachen ausser `de`, `de-DE` und
  `en` Texte fehlen. Vor dem Tag listet `task i18n:status` sie, Claude übersetzt sie nach dem Ablauf in
  `docs/i18n/README.md` (Glossar, Stilregeln, Kontext, Prüfung durch einen zweiten Agenten), auch die
  Server-Texte in `server/internal/notify/locales/`. Erst wenn `task i18n:check` grün ist, wird
  getaggt. Bei einem Patch-Release (Versionscommit auf dem Fix-Zweig) läuft der Schritt auf dem
  Fix-Zweig. Der Tag selbst:

```bash
git tag -a vX.Y.Z -F /pfad/zu/release-notes-X.Y.Z.txt <merge-commit> && git push origin vX.Y.Z
```
- **Weg eines Releases** (Konzept 29, Abschnitt 5; ADR 0056):
  1. Claude: Arbeit auf einem Zweig, zum Ansehen als Zweig-Image auf dev (Teststufe 1).
  2. Marco sieht es auf dev an: **Freigabe 1** («für test freigeben»).
  3. Claude: Pull Request, CI grün, Merge, Versionsstellen, Tag `vX.Y.Z` (Teststufen 2 und 3). Der
     Release-Lauf veröffentlicht den Kandidaten als Vorabversion ohne «latest» und stellt den
     Zeiger `candidate` (`…/releases/download/candidate/manifest.json`) auf ihn, wenn die Version
     höher ist als die von «latest». Seine Zusammenfassung sagt in einem Satz, was jetzt gilt.
     Fehlt das Zeiger-Release, legt der Lauf es an (Vorabversion, nie «latest»).
  4. Claude frischt test auf: Daten und Version von produktiv, vor **jedem** Kandidaten
     (`docs/dev/UMGEBUNGEN.md`).
  5. Marco auf test: Verwaltung › Server zeigt «Version X.Y.Z verfügbar», «Installieren», prüfen
     (**Teststufe 4, Abnahme am Kandidaten**).
  6. Marco: **Freigabe 2** («für produktiv freigeben»).
  7. Claude startet `promote.yml` mit `version=X.Y.Z`, zuerst als Probelauf (`dry_run`, die
     Vorgabe), dann scharf: `gh workflow run promote.yml -f version=X.Y.Z -f dry_run=false`. Der Lauf
     prüft Eingabe, laufende Release-Läufe, Zeiger, Manifest (Byte für Byte das von `vX.Y.Z`),
     Digests und Compose-Dateien, den Vermerk «nicht freigegeben»,
     «kein Rückschritt» und den Herkunftsnachweis, hängt dann `:latest` an beide Images, prüft den
     Digest von `:latest` und macht das Release zu «latest». Der Zeiger bleibt stehen; test meldet
     danach «aktuell». Er läuft nur vom Standardzweig aus.

     **Bricht der scharfe Lauf mittendrin ab**, nennt er in Log und Zusammenfassung die Stufe und
     was schon umgestellt ist («Schon umgestellt: …»). **Die normale Reparatur ist ein zweiter
     scharfer Lauf:** Keine Prüfung hängt an `:latest`, und Prüfung 5 besteht, solange das Release
     nicht «latest» ist. Meldet der zweite Lauf an Prüfung 5 «not higher than latest» und nennt
     `releases/latest` die Version, ist die Freigabe fertig (GitHub hat «latest» nur spät gemeldet).
     Soll die Freigabe nicht zu Ende gehen, `:latest` beider Images auf die Digests des Releases
     zurückstellen, das «latest» ist (angemeldet an ghcr.io mit Schreibrecht auf die Pakete). Das
     gilt nur, solange das Release noch nicht «latest» ist; danach nennt `releases/latest` schon
     die neue Version, und es gibt nichts zurückzustellen:

     ```bash
     L=$(gh api repos/SlouchCat/slouchcat/releases/latest --jq .tag_name)
     gh release download "$L" --repo SlouchCat/slouchcat --pattern manifest.json --dir "/tmp/latest-$L"
     docker buildx imagetools create -t ghcr.io/slouchcat/slouchcat:latest "$(jq -r .image "/tmp/latest-$L/manifest.json")"
     docker buildx imagetools create -t ghcr.io/slouchcat/slouchcat-updater:latest "$(jq -r .updaterImage "/tmp/latest-$L/manifest.json")"
     ```
  8. Marco auf produktiv: «Jetzt prüfen», «Installieren». Gleich nach der Freigabe kann «Jetzt
     prüfen» noch die alte Version nennen: Die Download-Adresse von «latest» lieferte bei der
     ersten Freigabe (1.45.1, 29. November 2026) das neue Manifest erst zwischen gut einer und
     anderthalb Minuten nach dem Ende des Laufs (eine Messung).
- **Fehler auf test:** Korrektur auf einem Zweig, Freigabe 1, neuer Tag `X.Y.(Z+1)`; ein Tag wird nie
  verschoben und nie neu gebaut. Test wird wieder aufgefrischt und geht von dort direkt auf den
  Nachfolger. Der Release-Lauf des Nachfolgers schreibt in den Titel des verdrängten Releases
  «nicht freigegeben, ersetzt durch X.Y.(Z+1)»; es bleibt Vorabversion und wird nicht gelöscht.
  Die Release-Notizen eines Nachfolgers nennen **alles seit dem letzten freigegebenen Release**,
  nicht nur die Korrektur, denn produktiv zeigt nur die Notizen der Version, die es einspielt.
- **Ein Kandidat auf einmal:** Ein neuer Tag ersetzt den liegenden; `promote.yml` gibt nur frei,
  was der Zeiger nennt. Getaggt wird nie, solange ein Release-Lauf wartet oder läuft (GitHub hält
  je Gruppe nur einen wartenden Lauf und bricht einen älteren wartenden ab). Ein Release-Lauf, der
  sein Release schon vorfindet (neu gestartet), baut nichts; er prüft den Zeiger mit dem
  `manifest.json` dieses Releases nach denselben Regeln wie beim ersten Lauf. Ist ein Lauf nach dem
  Anlegen des Releases gescheitert, ist **der neu gestartete Lauf die Reparatur**: Er stellt den
  Zeiger auf das Release, wenn es noch der Kandidat ist; nennt der Zeiger schon eine höhere Version
  oder trägt das Release den Vermerk «nicht freigegeben», bleibt der Zeiger. (Das gilt nur für Läufe
  von Commits, die Stufe 3 tragen; siehe «Eilkorrektur».) **Der Lauf eines verdrängten Kandidaten
  wird nie neu gestartet:** Der Vermerk ist nur ein bestmöglicher Schritt (scheitert er, warnt der
  Lauf und bleibt grün), und ohne Vermerk stellte ein Neustart den Zeiger auf den verdrängten
  Kandidaten zurück. Dasselbe gilt für einen Lauf, der vor dem Anlegen seines Releases gescheitert
  ist, wenn inzwischen ein anderer Kandidat liegt: neu taggen (nächste Nummer), nicht neu starten.
  Bricht `gh release create` mitten im Hochladen ab, fehlen dem Release Anhänge; der neu
  gestartete Lauf stellt den Zeiger trotzdem, und `promote.yml` lehnt das Release an Prüfung 3 ab.
  Dann die nächste Nummer taggen. Der Zeiger bewegt sich nur zu einer
  Version über «latest», und nur wenn sie höher ist als die, die er nennt, wenn er dieselbe nennt,
  wenn er keine gültige nennt, oder wenn sie auf der Linie von «latest» liegt und der Zeiger auf
  einer höheren (die Eilkorrektur). Sonst sagt die Zusammenfassung «Zeiger bleibt bei X.Y.Z».
  **Letzter Ausweg von Hand**, nur wenn `vX.Y.Z` höher ist als «latest» und das Release `candidate`
  besteht:
  `gh release download vX.Y.Z --repo SlouchCat/slouchcat --pattern manifest.json --dir /tmp/zeiger-vX.Y.Z && gh release upload candidate /tmp/zeiger-vX.Y.Z/manifest.json --repo SlouchCat/slouchcat --clobber`.
  Der Handgriff prüft nicht, ob der Zeiger schon eine höhere Version nennt, und markiert den
  verdrängten Kandidaten nicht; `promote.yml` lehnt diesen trotzdem ab, weil der Zeiger ihn nicht
  mehr nennt.
- **Eilkorrektur:** Produktiv hat einen Fehler, und in test liegt ein Kandidat, der noch nicht
  freigegeben werden kann. Die Korrektur entsteht auf einem Zweig **ab dem Tag von «latest»** und
  bekommt die nächste Patch-Nummer dieser Linie (produktiv X.Y.Z, Kandidat X.(Y+1).0, Eilkorrektur
  X.Y.(Z+1)); ihr Tag verdrängt den Kandidaten, und sie geht denselben Weg. Die Korrektur muss auch
  nach `main`; der nächste Kandidat von dort enthält sie.
  **Getaggt wird nur ein Commit, der Stufe 3 enthält.** Ein Tag-Push startet `release.yml` in der
  Fassung des getaggten Commits; ein Tag auf einem Commit ohne Stufe 3 läuft mit dem alten
  Release-Lauf und wird **sofort «latest»**, ohne test. Der Zweig einer Eilkorrektur heisst
  `release/X.Y`, ist vor dem Tag gepusht (der Release-Lauf nimmt nur Commits aus `main` oder einem
  Zweig `release/*`) und trägt `.github/workflows/release.yml` und `.github/scripts/release-*.sh`
  von `main`. Bei einer Linie von vor Stufe 3, etwa ab `v1.45.0`:

  ```bash
  git fetch origin
  git switch -c release/1.45 v1.45.0
  git checkout origin/main -- .github/workflows/release.yml .github/scripts/release-lib.sh .github/scripts/release-pointer.sh
  git commit -m "ci(release): take the release workflow of main onto this line"
  # die Korrektur und die Versionsstellen committen, dann:
  git push origin release/1.45
  git tag -a v1.45.1 -F /pfad/zu/release-notes-1.45.1.txt && git push origin v1.45.1
  ```

  Vor dem Tag prüfen: `git diff origin/main -- .github/workflows/release.yml .github/scripts/release-lib.sh .github/scripts/release-pointer.sh`
  ist leer. Ein Tag auf einem älteren Commit von `main` (vor dem Merge von Stufe 3) ist derselbe
  Fehler. **Alte Release-Läufe werden nie neu gestartet** (auch kein «Re-run» eines Laufs von vor
  Stufe 3): Sie laufen mit der alten Fassung.
- **Das zuletzt freigegebene bleibt «latest»:** Update-Prüfung und Updater lesen `releases/latest`.
  Kandidaten sind Vorabversionen, die Releases der Apps (`app-v…`, `tv-v…`) werden nie «latest».
  Wird das «latest»-Release des Servers gelöscht oder zur Vorabversion, kann GitHub auf ein
  App-Release zurückfallen; dann das zuletzt freigegebene Server-Release wieder setzen, nie einen
  Kandidaten: `gh release edit vX.Y.Z --latest` (`docs/dev/ANDROID-INBETRIEBNAHME.md`, Abschnitt 7).
- **Bleibt für Marco** (Repository-Einstellungen): Heute gibt es nur das Ruleset auf dem
  Standardzweig; Tags `v*` und Zweige `release/*` sind ungeschützt, die Prüfung «Commit in `main`
  oder `release/*`» in `release.yml` fängt nur ein Versehen. Fehlen: ein Tag-Ruleset auf
  `refs/tags/v*` (Anlegen, Ändern, Löschen) und ein Zweig-Ruleset auf `release/*`.
- **Rückweg von Hand, falls `promote.yml` klemmt:** `gh release edit vX.Y.Z --prerelease=false
  --latest` stellt das alte Verhalten für dieses eine Release her. **Der Handgriff umgeht jede
  Prüfung des Laufs** und setzt `:latest` der Images nicht. Vorher von Hand prüfen, dass der
  Zeiger genau diese Version und dieselben Digests nennt wie das `manifest.json` von `vX.Y.Z`, dass
  der Titel keinen Vermerk «nicht freigegeben» trägt und dass die Version höher ist als «latest».
- oh-my-claudecode (OMC) 5.7.5 ist als Plugin für den Linux-Benutzer installiert (`~/.claude`), gilt also
  auch für einen anderen Claude-Account auf diesem Rechner. Skills: `execute`, `ralph`, `team`, `verify`,
  `review`, `plan`, `deep-interview`.

## 6. Projekt in einem Absatz

Slouchcat ist Marcos eigenständiger, selbst gehosteter Media-Server (Emby/Jellyfin-Alternative) mit
dunklem, kinoartigem, ordentlichem Design. Go-Server mit SQLite (goose, sqlc, eigene Job-Queue), React-19-PWA
(Vite, TanStack, hls.js, MSE-Offline-Player, Service Worker, i18next de/en, Design-Tokens, Storybook,
Playwright mit stummem Firefox), OpenAPI-Vertrag mit Codegen für Go und TypeScript, ein Docker-Container
mit jellyfin-ffmpeg. Version 1 umfasst Filme, Serien, Hörbücher, Podcasts; Netflix-artige Profile mit
Altersstufen und PIN; Cat's Empfehlungen (Admin-Kuratierung); Transcoding mit GPU; Offline-Wiedergabe;
Integrationen lesend (Radarr/Sonarr, Seerr, Bazarr, Trakt-Listen). Nicht-Ziele: Musik, Fotos, Live-TV,
native Apps, Plugins, algorithmische Empfehlungen. Repository öffentlich unter AGPL-3.0:
https://github.com/SlouchCat/slouchcat. Spezifikation mit 68 Abnahmekriterien (IDs K/B/H/W/E/O/C/A/I) in
`docs/spec/01-anforderungen-v1.md`; Sammlung rund 2'500 Filme und 40'000 Folgen auf SMB/NFS.

## 7. Vorlage für das Briefing einer Meilenstein-Session

`start_session` mit `context: "fresh"`, `use_worktree: false` (die Session arbeitet im geteilten Ordner auf
einem eigenen Branch). `background` fasst Abschnitt 6, den Stand der Meilensteine und die Werkzeuge zusammen.
`prompt` enthält:

1. „Setze Meilenstein Mx ‚…' aus docs/planning/03-plan-v1.md um (Abschnitt ### Mx) und nichts aus Mx+1."
2. Pflichtlektüre: CLAUDE.md, docs/dev/CURRENT_STATUS.md, Plan-Abschnitte (Architektur, Roadmap Mx, 6.2 DoD,
   7 Abnahmematrix für die betroffenen IDs, 10.2 Vertragstest), 04-entscheidungen.md, betroffene Spec-IDs.
3. Vorab zu klären: die Fragen aus 04-entscheidungen.md, die „vor Mx" fällig sind (AskUserQuestion, Klartext,
   Plan-Vorschlag als empfohlene erste Option; Antwort mit Datum eintragen und committen); benötigte
   Schlüssel erklärt Marco in drei Sätzen, er trägt sie selbst in deploy/.env ein.
4. Umfang: die Schritte aus dem Plan-Abschnitt, ausformuliert, mit den Spec-IDs.
5. Definition of Done: Plan-DoD plus 6.2, Abnahmematrix-Zeilen grün mit Belegen, Kinderprofil-Vertragstest
   10.2 für alle neuen Operationen, Playwright-Tastaturtests, `task ci` grün einmal vor dem Pull Request
   (Teststufen in `docs/dev/SETUP.md`), Code-Review-Passage und Verifier auf den Belegen,
   `docs/dev/CURRENT_STATUS.md` und `docs/perf/Mx.md` mit Belegen (Befehl und Ausgabe).
6. Arbeitsweise: OMC-Ausführungs-Skill (execute oder ralph) mit dem Plan als Kontext; ein englischer Commit
   je Schritt mit Bereich im Titel; Branch pushen und am Ende Pull Request gegen main öffnen (Summary,
   Evidence, Not covered), nicht mergen ohne Marcos Wort; keine Nicht-Ziele; Regeln der CLAUDE.md strikt,
   auch «Agenten und Prüfungen»;
   fehlende Werkzeuge mit genauem Befehl nennen, sudo macht Marco; nach dem Merge baut die Hauptsession das
   Image neu.

Die bisherigen Briefings für M0 bis M7 stehen in den jeweiligen Sessions; der nächste ist M8
(Plan-Abschnitt „### M8 – Administration und Benachrichtigungen": Einrichtungsassistent vollständig,
zentrale Verwaltung, Dashboard, Sicherung und Wiederherstellung, Update-Hinweis, Benachrichtigungskanäle
E-Mail/Web-Push/Telegram, Ankündigungen, Statistiken; Spec-IDs A-1 bis A-9 und E-8 Kanäle, Entscheide 5.2 und 5.5).
