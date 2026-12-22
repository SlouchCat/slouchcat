# ADR 0024: Updater-Begleiter

- Status: angenommen (7. November 2026); **erweitert Spec A-5** (Hinweis und Installieren),
  **ändert `CLAUDE.md` Regel 3** (benannte Ausnahme für `server/cmd/updater`) und den Kommentar in
  `deploy/compose.yaml` («ein Update ist ein bewusster Schritt»)
- Quelle: Konzept `docs/planning/15-feinschliff.md` Abschnitt 9 (P-8, Variante A mit Rückfall C)
  mit dem Nachtrag zu Stufe 4 in 9.3; **Frage 22** in `docs/planning/04-entscheidungen.md` mit
  Marcos Antworten F-13 bis F-15 vom 5. November 2026; Entscheide des Koordinators zum Bau von
  Stufe 4 vom 7. November 2026 (hier unter «Entscheid» Punkte 3 bis 8)
- Betroffene Spec-IDs: A-5 (Update), A-9 (keine Geheimnisse in Protokollen), A-4 (Sicherung vor der
  Migration)
- Harte Regeln: 3 (`os/exec`, neue Ausnahme), 6 (alle JSON-Endpunkte über den strict server),
  7 (`x-visibility: admin`, Vertragstest), 10 (Token nie im Log), 11 (kein automatisches Update),
  12 (Entscheid im Server)

## Kontext

Die Update-Prüfung (`admin/update.go`, Spec A-5) liest das Manifest der neuesten Version und zeigt
einen Hinweis. Sie installiert nichts. `deploy/compose.yaml` pinnt das Image auf
`SLOUCHCAT_VERSION`; ein Update heisst bisher: `.env` ändern, `docker compose pull`,
`docker compose up -d`. Der Server kann das nicht selbst tun, denn ein neues Image holt nur, wer
Docker auf dem Gastgeber steuert. Wer den Docker-Socket hat, hat Root auf dem Gastgeber.

Marco will einen Knopf «Update installieren» (F-13), eine Rücknahme eines gescheiterten Starts ohne
Migration (F-14) und den Begleiter auf CT 190 (F-15). Der Stack läuft oft mit mehreren
Compose-Dateien: CT 190 mit `compose.yaml`, `compose.ct.yaml` und `compose.intel.yaml`. Ein
schlichtes `docker compose up -d slouchcat` liesse die Zusatzdateien weg; Port 8096 stünde wieder
im Netz, obwohl Caddy davor sein soll, und die GPU fehlte.

## Entscheid

1. **Eigenes Programm mit eigenem Image.** Der Updater ist `server/cmd/updater`, Image
   `ghcr.io/slouchcat/slouchcat-updater`, gebaut und attestiert im selben Release-Lauf wie der
   Server. Nur er bekommt `/var/run/docker.sock`. Er hat keine Webseite, keine Benutzer, keine
   Medien und sieht weder `./config` (Datenbank, `secret.key`, Sicherungen) noch `./cache`:
   Er hängt zwar `deploy/` ein (Punkt 5), aber `compose.updater.yaml` legt über beide Pfade ein
   leeres, schreibgeschütztes tmpfs (berichtigt im Review vom 7. November 2026). Ein
   Konfigurations- oder Cache-Ordner ausserhalb von `deploy/` ist bei ihm weder eingehängt noch
   verdeckt. Der Server sieht den Docker-Socket nie.
2. **Benannte Ausnahme von Regel 3.** Der Updater ruft `docker compose` über
   `exec.CommandContext` mit Argumentliste auf, nie über eine Shell. `server/.golangci.yml` lässt
   `os/exec` (depguard) und `exec.CommandContext` (forbidigo) nur unter `server/cmd/updater` zu;
   `exec.Command` und `exec.LookPath` bleiben auch dort verboten. Die Docker-Engine-API direkt zu
   sprechen ginge ohne Ausnahme, müsste aber Compose nachbauen (mehrere Dateien, Profile, Netze,
   Variablen).
3. **Eingeschaltet über eine Override-Datei, nicht über ein Profil.** Der Begleiter kommt mit
   `deploy/compose.updater.yaml`, nach dem Muster von `compose.https-only.yaml` und
   `compose.intel.yaml`:
   `docker compose -f compose.yaml [-f …] -f compose.updater.yaml up -d`. Ein Profil in
   `compose.yaml` genügt nicht, denn auch der Dienst `slouchcat` braucht dann einen Mount und eine
   Umgebungsvariable, und ein Profil kann einem anderen Dienst nichts bedingt hinzufügen. Ab Werk
   ist der Begleiter nicht dabei.
4. **Ein geteilter Ordner `deploy/updater/`** (erweitert durch den Nachtrag vom 22. Dezember 2026, Punkt 5).
   Darin liegen `token`, `state.json` und
   `server.json`. Der Server hängt ihn **lesend und schreibend** unter `/run/slouchcat-updater`
   ein, weil er `server.json` schreibt (Konzept 9.3 sagte «lesend»; das ist hiermit berichtigt).
   Jede Datei hat genau einen Schreiber und wird atomar ersetzt (Temporärdatei im selben Ordner,
   dann Umbenennen): `token` und `state.json` schreibt nur der Updater, `server.json` nur der
   Server. Weil der Server in den Ordner schreiben kann, setzt der Updater (Root) Modus und
   Eigentümer nur über offene Dateideskriptoren, nie per Pfad; beide Seiten lesen mit
   `O_NOFOLLOW|O_NONBLOCK` und nur reguläre Dateien, sodass ein untergeschobener Symlink oder eine
   FIFO weder umgebogen wird noch den Leser blockiert.
5. **`deploy/` unter demselben absoluten Pfad.** Der Updater hängt den Ordner `deploy/` unter dem
   Pfad ein, den er auf dem Gastgeber hat. Den Pfad gibt `SLOUCHCAT_DEPLOY_DIR` in `.env` vor;
   `compose.updater.yaml` verlangt die Variable (`${SLOUCHCAT_DEPLOY_DIR:?…}`). So stimmen
   `./config`, `./cache` und alle relativen Pfade der Compose-Dateien im Updater wie auf dem
   Gastgeber. Liegt eine Compose- oder Env-Datei aus den Labels des laufenden Containers ausserhalb
   dieses Ordners, lehnt der Updater ab (`outside_deploy_dir`). Der geteilte Ordner
   `deploy/updater/` zählt als ausserhalb, auch über einen symbolischen Link: Dort kann der Server
   schreiben, also darf weder eine Compose- oder Env-Datei noch der Arbeitsordner darin liegen. Die
   Env-Datei und ihre Sicherung `.env.bak-vor-<X>` liest der Updater nur als gewöhnliche Datei
   (ohne einem Link am letzten Element zu folgen, ohne an einer FIFO zu blockieren); ein Link als
   Env-Datei wird vorher aufgelöst und geprüft.
6. **Genau die Compose-Zusammenstellung des laufenden Containers** (erweitert durch den Nachtrag vom 22. Dezember 2026, Punkt 4).
   Der Updater liest am Container
   `slouchcat` die Labels `com.docker.compose.project`, `com.docker.compose.project.config_files`,
   `com.docker.compose.project.working_dir` und `com.docker.compose.project.environment_file` und
   ruft Compose mit genau diesen Werten auf:

   ```
   docker compose --project-name <project> --project-directory <working_dir>
     --env-file <environment_file> -f <config_file 1> -f <config_file 2> …
     pull slouchcat
   docker compose … (dieselben Argumente)
     up -d --no-deps --no-build slouchcat
   ```

   Das Image, dessen Digest er prüft, liest er aus `docker compose … config --format json`
   (`services.slouchcat.image`); `config --images` listet auch die Abhängigkeit `updater`.
   `--no-deps` lässt Caddy und den Updater selbst stehen. **Ohne `--wait`** (berichtigt beim Bau,
   Schritt 1): Der Healthcheck des Images (5 s Abstand, 3 Versuche) meldet den Container nach rund
   16 s `unhealthy`, während eine lange Migration noch läuft, und `--wait` gäbe dann auf. Der Updater
   wartet selbst bis zu zehn Minuten auf `healthy` und auf `server.json` mit der neuen Version;
   läuft der Container nicht mehr und ist dreimal neu gestartet oder endgültig beendet, hört er
   früher auf. Compose interpoliert dabei nur aus den Env-Dateien der Labels, nie aus der Umgebung
   des Updaters: Jede Variable der Compose-Dateien muss in `.env` stehen. Fehlen die Labels (Start
   ohne Compose), lehnt der Updater ab
   (`no_compose_labels`), und der Knopf zeigt die Anleitung.
7. **Verbindung nur im internen Docker-Netz, mit Token.** Der Server ruft den Updater unter
   `http://slouchcat-updater:8099` auf; der Updater veröffentlicht keinen Port. Jede Anfrage trägt
   `Authorization: Bearer <token>`. Der Updater legt `deploy/updater/token` beim ersten Start an
   (256 Bit Zufall, Rechte `0600`, Eigentümer `PUID:PGID`, damit der Server es lesen kann). Das
   Token erscheint nie im Log (Regel 10); der Server führt es nur im Kopf der Anfrage.
8. **Zustand ohne Updater lesbar** (erweitert durch den Nachtrag vom 22. Dezember 2026, Punkt 6).
   `GET /admin/update/status` liest `state.json` direkt aus dem
   eingehängten Ordner; so zeigt die Karte das Ergebnis auch dann, wenn der Updater gerade nicht
   läuft. Nur `POST /admin/update/install` ruft den Updater auf. Das einmalige Ereignis «Fehler»
   nach einem gescheiterten oder zurückgenommenen Update merkt sich der Server in einer eigenen
   Einstellung (welches Update er schon gemeldet hat), nicht in `state.json`, die nur der Updater
   schreibt.
9. **Die Version bestimmt der Updater.** Der Server sagt nur «installiere die neueste». Der
   Updater holt das Manifest selbst und prüft die Version streng: `^\d+\.\d+\.\d+$` und neuer als
   die laufende. Das Manifest holt er nur über `https`, auch bei Weiterleitungen (höchstens zehn).
   Eine übernommene Web-App kann so weder eine ältere Version erzwingen noch über
   einen Zeilenumbruch andere Werte in `.env` schreiben. Läuft eine Version, die sich nicht lesen
   lässt (`dev`), installiert er nichts.
10. **Image-Digest.** Das Manifest bekommt das Feld `image`
    (`ghcr.io/slouchcat/slouchcat@sha256:…`), geschrieben von `.github/workflows/release.yml`.
    Fehlt es, lehnt der Updater ab (`no_digest`); weicht der gezogene Digest ab, bricht er vor
    dem Neustart ab (`digest_mismatch`).
11. **`.env` nur an einer Zeile** (erweitert durch den Nachtrag vom 22. Dezember 2026, Punkt 3).
    Der Updater ändert nur den Wert von `SLOUCHCAT_VERSION=` (fügt
    die Zeile an, wenn sie fehlt) und lässt den Rest Byte für Byte stehen, auch Anführungszeichen
    und einen Kommentar ` # …` hinter dem Wert. Ist die Env-Datei ein Symlink, ersetzt er dessen Ziel
    in dessen Ordner. Vorher sichert er die Datei als
    `.env.bak-vor-<Version>` mit Rechten `0600`, weil sie Geheimnisse enthält. Er löscht nie eine Sicherung, auch nicht
    ältere: Von Hand angelegte tragen dasselbe Namensmuster. Er ersetzt auch nie eine Sicherung
    gleichen Namens (von Hand oder von einer früheren Installation derselben Fassung): Ist der Name
    belegt, nimmt er `.env.bak-vor-<Version>-2`, `-3`, … (den ersten freien) und schreibt den
    Basisnamen der gewählten Datei als `envBackup` in `state.json` (ein Feld nur für ihn, nicht im
    Vertrag), damit die Wiederherstellung nach einer Unterbrechung (Punkt 15) genau diese Sicherung
    nimmt; fehlt das Feld, nimmt sie die höchstnummerierte passende, und ein Name, der nicht zu
    Env-Datei und Version passt (Pfadtrenner, andere Fassung), wird abgelehnt.
12. **Migration und Rücknahme (F-14).** Der Server schreibt bei jedem Start vor und nach den
    Migrationen `server.json` (Version, Schema-Version vor und nach, Name der Sicherung vor der
    Migration). Daran sieht der Updater auch dann, ob eine Migration lief, wenn der neue Server nie
    gesund wird. Ohne Migration setzt er bei einem gescheiterten Start die alte Zeile zurück,
    startet die alte Version und meldet `rolled_back`. Mit Migration nimmt er nichts zurück und
    meldet `migrated_no_rollback` mit dem Namen der Sicherung `pre-migration-…`. Startet dieselbe
    Version ein zweites Mal (Neustart, Absturzschleife), behält `server.json` die erste
    Schema-Version vor der Migration und den Namen der ersten Sicherung; die Felder «danach» sind
    leer, bis die Migrationen dieses Starts durch sind. Der Store löscht diese Sicherung nie
    (`KeepBackup`), solange der Eintrag dieser Version sie nennt.
13. **Der Updater aktualisiert sich nicht selbst.** Sein Tag steht als
    `SLOUCHCAT_UPDATER_VERSION` in `.env`; ihn hebt man von Hand, wenn die Release-Notizen es
    verlangen.
14. **Gemeinsames Protokoll** (erweitert durch den Nachtrag vom 22. Dezember 2026, Punkt 7).
    Adressen, Dateinamen, Phasen, Fehlercodes, die Formen von
    `state.json` und `server.json`, das atomare Lesen und Schreiben und die Versionsregel stehen im
    Paket `server/internal/updater`. Es startet keinen Prozess und kennt Docker nicht; Server und
    Updater importieren es beide.
15. **Unterbrechung** (ergänzt im Review vom 7. November 2026). Wird der Updater angehalten
    (SIGTERM, `stop_grace_period: 30s`), nimmt er nichts zurück und schreibt keinen Endzustand;
    `state.json` behält die Phase. Der nächste Start schliesst ab: vor dem Neustart des Servers
    (`checking` bis `verifying`) die Env-Datei aus `.env.bak-vor-<X>` zurück, wenn sie noch `X`
    nennt, und `failed`; danach (`restarting`, `waiting`) wartet er im Hintergrund erneut wie nach
    `up` (zehn Minuten ab dem Start, mit dem frühen Ende für einen abgestürzten Container; Phase
    `waiting`, `/status` antwortet, `/install` ist `busy`): `done`, wenn `X` gesund läuft und
    `server.json` `X` nennt, sonst `failed` (`migrated_no_rollback` bei einer Migration) ohne
    Rücknahme, denn ein Neustart mitten in einer Migration wiegt schwerer als eine Meldung.
    Hatte die Rücknahme schon begonnen (keine Migration; vor dem Zurücksetzen der Env-Datei
    schreibt der Updater `rollingBack: true` zur laufenden Phase in `state.json`, ein Feld nur für
    ihn, nicht im Vertrag), führt der nächste Start sie zu Ende: Env-Datei aus
    `.env.bak-vor-<X>` zurück, wenn sie noch `X` nennt, `up` der alten Fassung (ohne Wirkung, wenn
    sie schon läuft), dann `rolled_back`, sobald die alte Fassung gesund läuft, sonst `failed`
    (`rollback_failed`).
16. **Gegenseitiger Ausschluss im Server** (Regel 12; erweitert durch den Nachtrag vom 22. Dezember 2026, Punkt 8).
    `POST /admin/update/install` antwortet 409
    `backup_busy` oder `restart_pending`, solange eine Sicherung, eine Wiederherstellung oder ein
    Neustart ansteht. Umgekehrt antworten «Neu starten», die Wiederherstellungen und das Anlegen
    einer Sicherung 409 `update_running`, solange eine Installation läuft (nicht veraltet, Punkt 17).
    Die Karte blendet «Neu starten» während einer Installation aus.
17. **Angezeigter Zustand entscheidet der Server.** Eine laufende Phase, die älter ist als 70
    Minuten (oder ohne Startzeit), während der Begleiter nicht antwortet, zeigt er als `failed`
    (unterbrochen, ohne Code). Die 70 Minuten liegen über dem längsten Lauf des Begleiters
    (`updater.InstallWorstCase`, 66 Minuten: Prüfung 1, Pull 30, Digest 5, `up` 5, Warten 10,
    Rücknahme mit `up` 5 und Warten 10), damit der Server keine Installation abschreibt, die der
    Begleiter noch zu Ende führt. Ein Endzustand, dessen `from` und `to` beide nicht die laufende
    Version sind, gehört zu einer Installation vor einem späteren Update von Hand und wird nicht
    gezeigt.
18. **Ereignis «Fehler» zuverlässig.** Nach einer Antwort 202 verfolgt der Server die Installation,
    solange er läuft, und nicht nur, solange die Anfrage lebt: bis zum Endzustand oder bis sie nach
    Punkt 17 als unterbrochen gilt, ohne eigene Frist. Ein gescheiterter oder
    zurückgenommener Endzustand wird gesendet und bei einem Fehler mit wachsender Pause
    wiederholt, höchstens 70 Minuten, bis er zugestellt ist. Die Quelle des Ereignisses besteht
    aus Zielversion und Endzeit, damit ein späterer gescheiterter Versuch zur selben Version nicht
    als Doppel gilt.

## Folgen

- Vertrag **1.16.0**, additiv: `UpdateState` bekommt `updaterConfigured` (`SLOUCHCAT_UPDATER_URL`
  gesetzt), `updaterAvailable` (der Server erreicht den Updater mit dem Token) und `install` (Schema `UpdateInstallStatus`, aus `state.json`); neu sind
  `POST /admin/update/install` und `GET /admin/update/status`, beide `x-visibility: admin`.
  **Keine Migration**; die Einstellung für das gemeldete Ereignis ist eine Zeile in `settings`.
- Ohne Begleiter bleibt alles wie bisher, und der Knopf zeigt die Befehle für das Update von Hand
  (Rückfall C). Die Karte unterscheidet «kein Updater» (`updaterConfigured` falsch) von «Updater
  antwortet nicht» (gesetzt, `updaterAvailable` falsch). `docs/INSTALLATION.md` und `deploy/README.md` beschreiben den Begleiter als
  freiwillig.
- Wer `compose.updater.yaml` einsetzt, gibt einem Container Root auf dem Gastgeber. Das Risiko
  bleibt auf ein Programm ohne offenen Port und ohne Benutzer begrenzt, das nur einen Auftrag
  annimmt und die Version selbst bestimmt (seit dem Nachtrag vom 22. Dezember 2026 drei feste
  Aufträge, alle ohne Parameter).
- Phasen in `state.json`: `idle`, `checking`, `backing_up`, `pulling`, `verifying`, `restarting`,
  `waiting`, dann `done`, `rolled_back` oder `failed`. Gründe: `busy`, `not_newer`,
  `manifest_unreachable`, `manifest_invalid`, `no_digest`, `no_compose_labels`,
  `outside_deploy_dir`, `pull_failed`, `digest_mismatch`, `unhealthy`, `rollback_failed`,
  `migrated_no_rollback`.
- Abnahme auf CT 190 (F-15) mit seinen drei Compose-Dateien und `compose.updater.yaml`; danach
  stehen Port und GPU wie vorher.

## Nachtrag 8. November 2026: Update, das ohne Zugriff auf den Server immer durchgeht (Vertrag 1.18.0)

Anlass: Am 8. November 2026 antwortete die Download-Adresse der Releases
(`github.com/<owner>/<repo>/releases/latest/download/manifest.json`) stundenlang mit 504, auch für fremde
Projekte; Update-Prüfung und Installation scheiterten, API (`api.github.com`), Ablage der Anhänge und
`ghcr.io` arbeiteten. Marco verteilt Slouchcat weltweit und kann auf keinen Server zugreifen: Ein Update
muss ohne Handarbeit durchgehen. Ein Audit des ganzen Wegs fand dazu weitere Lücken. Marco hat am
8. November 2026 entschieden, alle in einem Zug zu schliessen; die Entscheide unten traf Claude.

1. **Release-Dateien lesen** (`updater.FetchReleaseFile`, Server und Updater): Die Download-Adresse wird
   zweimal gefragt (je 4 s, 1 s Pause); bleibt es bei Netzfehler oder 5xx, liest der Abruf dieselbe Datei
   über die API (Release `latest` bzw. `tags/<tag>`, Anhang nach Name, nur eine Anhangsadresse desselben
   Repositorys, Gross- und Kleinschreibung egal). Andere Antworten (404, 403) sind endgültig. Scheitert auch
   die API, nennt der Fehler beide Gründe. Die API erlaubt ohne Anmeldung 60 Anfragen pro Stunde und
   Adresse; der Ausweichweg braucht zwei. Ein Aufruf bleibt in 20 s.
2. **Der Updater folgt dem Server** (Selbstupdate): Das Manifest nennt zusätzlich `updaterImage`
   (`ghcr.io/slouchcat/slouchcat-updater@sha256:…`). Läuft der Server in der Version des Manifests und ist
   der Updater älter, aktualisiert er sich selbst: nach jeder erfolgreichen Installation, beim Start und
   alle 6 Stunden. Er setzt `SLOUCHCAT_UPDATER_VERSION` in derselben env-Datei (Sicherung wie für
   `SLOUCHCAT_VERSION`), zieht das Image, prüft den Digest und lässt einen kurzlebigen Hilfscontainer
   aus dem neuen Image (`slouchcat-updater self-update`, mit Docker-Socket und deploy-Ordner) seinen
   Dienst `updater` neu erstellen; ein Container kann sich nicht selbst ersetzen, ohne den Befehl dabei
   abzubrechen. Kommt der neue Updater nicht hoch, stellt der Hilfscontainer die env-Datei zurück und
   startet den alten. Den Server fasst das Selbstupdate nie an. Updater vor 1.18.0 kennen das nicht:
   Sie hebt man einmal von Hand (Release-Notizen, Hinweis auf der Karte).
3. **Compose-Dateien reisen mit**: Jedes Release hängt `deploy/compose*.yaml` an und nennt im Manifest
   `deploy` (Name → sha256) sowie `deployKnown` (Name → alle sha256, die die Datei in früheren Releases
   hatte). Vor dem Pull ersetzt der Updater jede Compose-Datei des laufenden Projekts (im Projektordner),
   deren Name im Manifest steht, deren Inhalt abweicht und deren Hash in `deployKnown` steht, also seit
   einem Release unverändert ist. Eine selbst angepasste Datei bleibt liegen; die Installation läuft
   weiter und sagt es in `message`. Ersetzen: Abruf mit Ausweichweg, Prüfsumme, Sicherung
   `<Datei>.bak-vor-<Version>` (dieselbe Endung für alle, `State.DeployBackup`), atomares Ersetzen. Bei
   einer Rücknahme ohne Migration kommen die Sicherungen zurück. Andere Dateien (eigene Overrides, `.env`)
   fasst er nie an. Regel für die Compose-Dateien: Eigene Anpassungen gehören in `.env` oder in eine
   eigene Override-Datei; jede neue Variable braucht einen Standardwert (`${X:-…}`), damit eine ältere
   `.env` weiter passt. Scheitert der Schritt, bricht die Installation vor dem Pull ab (`deploy_files`).
4. **Pull mit Wiederholung**: bis zu drei Versuche (Pausen 15 s und 45 s) innerhalb `PullTimeout`; die
   letzte Zeile von stderr (bereinigt) steht in `message`; «no space left on device» wird `disk_full`.
5. **Aufräumen**: Nach einer erfolgreichen Installation entfernt der Updater Images des Servers ausser der
   laufenden und der vorherigen Version (Ziel einer Rücknahme), nach einem Selbstupdate ältere eigene Images
   ausser dem laufenden; ohne `--force`, ein benutztes Image bleibt.
6. **Nur echte Releases** (ersetzt durch den Nachtrag vom 28. November 2026, Punkt 5): Der Release-Lauf markiert nur einen Tag `vX.Y.Z` als «latest» und nur, wenn er
   die höchste Version ist (ein Nachtrag auf einer älteren Linie bleibt ohne «latest»); ein Tag mit Zusatz
   (`-rc1`) wird Vorabversion ohne `:latest`. Der Server bietet nur `X.Y.Z` als Update an
   (`updater.ValidRelease`), wie der Updater.
7. **Sichtbarkeit** (Vertrag 1.18.0, additiv): `UpdateState.lastSuccessAt` (letzte erfolgreiche Prüfung;
   ein Fehlschlag löscht das bekannte Update nicht) und `UpdateState.updaterVersion` (aus `/status`, leer
   bei einem Updater vor 1.18.0). Die Karte zeigt «Updater veraltet» mit dem Befehl, wenn die Version
   fehlt oder älter als die des Servers ist.

## Nachtrag 28. November 2026: Update-Kanal, Tag als Kandidat (Konzept 29, Vertrag 1.45.0)

Anlass: Konzept 29 «Drei Umgebungen» (`docs/planning/29-drei-umgebungen.md`, Frage 38, ADR 0056).
Eine Testinstanz soll ein Release sehen, bevor es «latest» ist, und denselben Update-Schritt machen
wie später der Server der Familie.

1. **Update-Kanal** (gebaut mit Stufe 1, Vertrag 1.45.0): Server und Updater lesen
   `SLOUCHCAT_UPDATE_CHANNEL`. Leer oder `stable` ist das Manifest von «latest»
   (`config.DefaultUpdateManifestURL`), `candidate` das Manifest des Zeiger-Releases
   (`config.CandidateUpdateManifestURL`,
   `…/releases/download/candidate/manifest.json`). Der Kanal ist eine Auswahl aus zwei festen
   Adressen, keine freie Adresse; ein anderer Wert verhindert den Start von Server und Updater.
   Punkt 9 des Entscheids gilt unverändert: Die Version bestimmt der Updater aus dem Manifest, es
   gibt keine Versionswahl und keinen Rückschritt.
2. **Kanal und Adresse zugleich:** `SLOUCHCAT_UPDATE_MANIFEST_URL` behält seine Bedeutung (Server:
   nur im Entwicklungsmodus; Updater: Spiegel und Tests). Sind im Updater Kanal und Adresse beide
   gesetzt, startet er nicht (`loadConfig`). Sonst läse der Server das eine Manifest und der Updater
   das andere.
3. **Der Kanal überlebt jedes Update:** `deploy/compose.yaml` und `deploy/compose.updater.yaml`
   reichen ihn mit leerer Vorgabe durch, und der Updater ändert in `.env` weiter nur die
   Versionszeilen (Punkt 11 des Entscheids; seit dem Nachtrag vom 22. Dezember 2026, Punkt 3, dazu
   den Wert von `COMPOSE_FILE`).
4. **Sichtbarkeit** (Vertrag 1.45.0, additiv): `UpdateState.channel` (`stable`, `candidate`). Die
   Karte der Verwaltung nennt den Kanal, wenn er nicht «stabil» ist.
5. **Punkt 6 des Nachtrags vom 8. November 2026 («Nur echte Releases») wird mit Stufe 3 von
   Konzept 29 ersetzt, nicht mit Stufe 1.** Entschieden ist: Ein Tag `vX.Y.Z` ist dann ein
   Kandidat, veröffentlicht als Vorabversion ohne «latest» und ohne `:latest`; «latest» setzt allein
   der Freigabe-Lauf `promote.yml` auf Marcos Wort (ADR 0056). **Bis Stufe 3 gebaut ist, gilt
   Punkt 6 des Nachtrags vom 8. November 2026 in der alten Fassung:** Der Release-Lauf macht den höchsten Tag `vX.Y.Z` sofort zu
   «latest». Das Release von Stufe 1 ist das letzte, das so entsteht. Unverändert bleibt in beiden
   Fassungen: Angeboten und installiert wird nur eine Version der Form `X.Y.Z`
   (`updater.ValidRelease`), die neuer ist als die laufende (`updater.Newer`).
   **Stand 29. November 2026:** Stufe 3 ist gebaut (Zweig `claude/drei-umgebungen-stufe-3`); mit
   ihrem Merge gilt Punkt 6 des Nachtrags vom 8. November 2026 in der neuen Fassung. Der Release-Lauf veröffentlicht jeden Tag als
   Vorabversion ohne «latest» und ohne `:latest`, «latest» und `:latest` setzt nur `promote.yml`.
6. **Anhänge:** Jedes Release hängt neben `deploy/compose*.yaml` neu `deploy/Caddyfile` und die
   Vorlage der `.env` an, diese als `env.example`, weil GitHub Anhänge mit führendem Punkt
   umbenennt. Der Updater fasst beide nicht an: Er ersetzt nur Dateien, die im Manifest unter
   `deploy` stehen, und das sind weiter nur die Compose-Dateien.

## Nachtrag 22. Dezember 2026: Multicast-Begleiter ein- und ausschalten (Konzept 33)

Anlass: Konzept 33 (`docs/planning/33-multicast-begleiter-einschalten.md`, Frage 42), von Marco am
21. Dezember 2026 freigegeben, Bauauftrag am 22. Dezember 2026. Der Multicast-Begleiter von Fernsehen
(`compose.multicast.yaml`, ADR 0059) lässt sich in der Verwaltung ein- und ausschalten. Zugriff auf Docker
hat nur der Updater, darum schaltet er. Der Nachtrag gilt mit dem Merge des Zweigs
`claude/multicast-einschalten`. Er ändert die folgenden Stellen; alles Übrige gilt weiter, auch dass der
Server den Docker-Socket nie sieht (Punkt 1).

1. **Drei feste Aufträge statt einem** (Folgen; Kopf von `compose.updater.yaml`): installieren, Begleiter
   ein, Begleiter aus. Keiner trägt einen Parameter: Der Server nennt weder Datei noch Image, noch
   Schnittstelle, noch Version. Die Schnittstellen bleiben in `.env`
   (`SLOUCHCAT_MULTICAST_INTERFACES`).
2. **«Eingeschaltet»** heisst: `compose.multicast.yaml` steht in der Liste der Compose-Dateien, die der
   laufende Container `slouchcat` in seinen Labels trägt. Der Updater liest sie immer dort, nie an seinem
   eigenen Container, der nach einem Selbst-Update die Liste von damals trägt.
3. **`.env` auch am Wert von `COMPOSE_FILE`** (Punkt 11; Nachtrag vom 28. November 2026, Punkt 3). Nur die
   zwei Schaltaufträge ändern ihn, und nur um genau einen Namen: `compose.multicast.yaml` kommt direkt
   vor `compose.updater.yaml` dazu oder fällt weg. Zeile und Labels müssen vorher dieselbe Liste nennen,
   sonst lehnt der Updater ab (`compose_file_not_in_env`, `compose_file_unsupported`,
   `compose_file_mismatch`). Die Sicherungen heissen `.env.bak-vor-multicast-an` und
   `.env.bak-vor-multicast-aus` (bei belegtem Namen `-2`, `-3`, …). Von diesen zwei Mustern bleiben nach
   jedem Ende eines Auftrags höchstens je die drei jüngsten; steht `.env` nach einem gescheiterten oder
   zurückgenommenen Auftrag wieder auf der alten Liste, löscht er auch dessen eigene Sicherung. Das ist die
   einzige Ausnahme von «Er löscht nie eine Sicherung»; die Sicherungen des Updates und solche von Hand
   fasst er weiter nie an.
4. **Auch der Dienst `multicast`** (Punkte 6 und 13), nicht mehr nur `slouchcat`. Der Updater startet ihn mit
   `up -d --no-deps --no-build --pull never multicast` und entfernt ihn über seinen Containernamen
   (`docker rm -f slouchcat-multicast`), nie über `docker compose stop` oder `rm` und nie mit
   `--remove-orphans`. Beim Einschalten steht zuerst der Begleiter, dann erstellt der Updater den Server
   neu; scheitert der Begleiter, lief der Server die ganze Zeit weiter. Wird der Server danach nicht
   gesund, stellt der Updater die alte Liste wieder her. **Beim Update** erstellt er einen eingeschalteten
   Begleiter nach dem gesunden Start des Servers neu; scheitert das, bleibt das Update gültig, und die
   Meldung nennt es.
5. **Ein zweiter Ordner, in den der Server schreibt** (Punkt 4): `deploy/multicast/` mit dem Socket des
   Begleiters. Er zählt für den Updater wie `deploy/updater/` als «ausserhalb»: Weder eine Compose- noch
   eine Env-Datei darf darin liegen. Der Updater legt den Ordner an und setzt Eigentümer (`PUID:PGID`) und
   Modus (`0700`) über einen offenen Deskriptor; in den Ordner hinein fasst er nichts an.
6. **Neue Aufrufe des Updaters** (Punkt 8): neben `POST /admin/update/install` lösen auch die zwei
   Schaltaufträge einen Aufruf aus (`POST /multicast/on`, `POST /multicast/off`), und der Zustand fragt
   `GET /multicast` ab. Alle drei verlangen das Token. Den letzten Auftrag liest der Server neben
   `state.json` direkt aus `multicast.json`, damit er auch ohne Updater antwortet. Ein Updater vor Konzept
   33 antwortet auf die drei Pfade 404; er gilt als veraltet.
7. **Protokoll** (Punkt 14): Datei, Pfade, Phasen und Codes des Schaltauftrags stehen auch in
   `server/internal/updater` (`multicast.go`). Der Zustand liegt in einer eigenen Datei `multicast.json`
   im geteilten Ordner, geschrieben nur vom Updater und atomar wie `state.json`. `state.json` kennt weiter
   nur Installationen: Ein Schaltauftrag lässt sie unberührt und löst kein Ereignis aus. Was der Updater
   beim Start aus `multicast.json` liest, gilt als ungeprüft; der Name der Sicherung muss einem der zwei
   Muster aus Punkt 3 entsprechen. Bevor der Updater den Server für einen Schaltauftrag neu erstellt, legt
   er im Projektordner, den der Server nicht einhängt, die Marke `.multicast-restarting` ab (`0600`,
   Richtung, Beginn und Image des laufenden Servers) und entfernt sie bei jedem Ende. Fehlt der Container,
   vergleicht er das Image aus `.env` mit dem aus der Marke. Nur wenn Richtung und Beginn zu
   `multicast.json` passen, startet eine Wiederaufnahme den Container `slouchcat`, ob er fehlt oder steht;
   sonst könnte ein übernommener Server eine Wiederaufnahme vortäuschen und so rückgängig machen, dass
   jemand ihn absichtlich entfernt oder gestoppt hat.
8. **Ausschluss** (Punkt 16): Der Schaltauftrag zählt wie eine Installation. Er wird mit 409 abgelehnt,
   solange eine Installation (`update_running`), eine Sicherung oder Wiederherstellung (`backup_busy`)
   läuft oder ein Neustart ansteht (`restart_pending`). Solange er läuft, antworten Installation,
   Neustart, Sicherung und Wiederherstellung 409 `companion_switching`. Im Updater läuft ein Auftrag aufs
   Mal, das Selbst-Update eingeschlossen; nach einem Schaltauftrag ist der nächste 60 Sekunden gesperrt,
   eine Installation nicht.

Was ein übernommener Server damit neu könnte: den offiziellen Begleiter starten oder stoppen, dabei sich
selbst neu starten lassen, höchstens einmal je Minute, und über den Begleiter Multicast-Gruppen im Heimnetz
empfangen, in den Grenzen von dessen eigenen Prüfungen (ADR 0059). Ein anderes Image, eine andere Datei oder
eine andere Fassung kann er nicht starten: Die Zusatzdatei kommt aus dem Release mit geprüfter Prüfsumme
oder liegt schon im Projektordner, den der Server nicht einhängt, und passt das Image aus `.env` nicht zum
laufenden, lehnt der Updater ab (`env_drift`).

Auf dev (Konzept 29) läuft seit dem 22. Dezember 2026 ein Updater aus demselben Zweig-Commit, ohne Kanal und
nur für diese zwei Schaltaufträge: Ein Release installiert er dort nie, weil sich die Version eines
Zweig-Images nicht als Version lesen lässt (`updater.Newer`).

`docs/dev/UMGEBUNGEN.md` (Auffrischen), Konzept 31 (Abschnitte 8.5 und 20.2) und `CLAUDE.md` Regel 3 sind
nachgezogen.

## Verworfen

- **Docker-Socket im Slouchcat-Container (Variante B):** Wer die Web-App übernimmt, hätte Root auf
  dem Gastgeber.
- **Watchtower (Variante D):** aktualisiert von selbst, widerspricht dem gepinnten Tag und dem
  bewussten Schritt; kein Knopf, keine Rücknahme.
- **Compose-Profil `updater` in `compose.yaml`:** kann dem Dienst `slouchcat` den geteilten Ordner
  und die Adresse des Updaters nicht bedingt geben.
- **Docker-Engine-API statt `docker compose`:** keine Ausnahme von Regel 3, aber ein Nachbau von
  Compose mit eigenen Fehlern.
- **Der Server schreibt den gemeldeten Fehler in `state.json`:** zwei Schreiber einer Datei; der
  Updater könnte die Markierung beim nächsten Auftrag überschreiben.
