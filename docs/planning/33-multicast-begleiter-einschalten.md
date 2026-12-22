# Konzept: Multicast-Begleiter in der Verwaltung ein- und ausschalten

- **Status: Fassung 2 (20. Dezember 2026), freigegeben von Marco am 21. Dezember 2026 («Papier
  freigeben»), Bauauftrag am 22. Dezember 2026.** Fassung 1 hat ein Kritiker gegen den Code
  gelesen: REVISE, 3 Blocker, 6 Major, 11 Minor. Fassung 2 arbeitet alle Befunde ein; die
  Nachprüfung der Einarbeitung (ACCEPT WITH CHANGES, kein Blocker, 3 Major, 4 Minor) ist ebenfalls
  eingearbeitet (Abschnitt 12). Sechs Weichen hat Marco am 20. Dezember über Rückfragen entschieden,
  die drei offenen Punkte O-1, O-3 und O-4 am 21. Dezember 2026 (Abschnitt 10).
  Gebaut wird auf dem Zweig `claude/multicast-einschalten`, der auf `claude/aufnahmen` aufsetzt.
- **Auslöser:** Marco am 20. Dezember 2026: «Auf dem Prod Server funktioniert der LiveStream noch
  nicht weil der Multicast Begleiter fehlt. Kann man ein kleines Konzept machen, dass dieser
  aktivierbar ist resp. beim hinzufügen von Multicast, dass dies nachgefragt wird ob man das
  möchte?»
- **Verankert gegen:** `main` **`be2e0228d`** («Merge pull request #288»), Server **1.59.1**,
  Vertragsfassung **1.59.0**, letzte ADR in `main` **0061**, letzte Frage im Entscheidungsprotokoll
  in `main` **40**.
- **Nummern:** Dieses Papier ist **Konzept 33** und reserviert **Frage 42**. Konzept 32
  (Aufnahmen, Zweig `claude/aufnahmen`, noch nicht in `main`) belegt Frage 41 und ADR 0062. Eine
  neue ADR braucht dieses Papier nicht: Der Bau schreibt je einen Nachtrag zu ADR 0024
  (Updater-Begleiter) und ADR 0059 (Live-TV); was sie ändern, steht in Abschnitt 5. Vertrags- und
  Versionsnummern vergibt der Bau.
- Pfade ohne Präfix liegen unter `server/`. Nach Namen suchen, nicht nach Zeile.
- Bei Widerspruch gilt: Entscheidungsprotokoll > Plan > Spec (`CLAUDE.md`).

## 1. Worum es geht

Multicast-Quellen (IPTV eines Anbieters im Heimnetz, `udp://` und `rtp://`) brauchen den
Multicast-Begleiter: dasselbe Image mit dem Unterbefehl `slouchcat multicast`, im Netz des
Rechners (Konzept 31, Abschnitt 8.2). Heute richtet man ihn von Hand ein: Zusatzdatei
`compose.multicast.yaml` holen, Ordner `multicast/` anlegen und dem Benutzer des Servers geben,
`COMPOSE_FILE` in `.env` ergänzen, `docker compose up -d` (`docs/INSTALLATION.md`, «Fernsehen über
Multicast»). Fehlt er, zeigt die Verwaltung «Multicast-Begleiter fehlt» und verweist auf die
Zusatzdatei. Genau das ist auf produktiv der Fall.

Neu schaltet ein Klick in der Verwaltung den Begleiter ein und wieder aus, und beim Hinzufügen
einer Quelle mit Multicast-Adressen fragt die Verwaltung, ob man ihn einschalten will.

## 2. Was sich nicht ändert

- Der Begleiter selbst: sein Code, seine Prüfungen, seine Rechte, `compose.multicast.yaml`
  (Konzept 31, 8.2 und 8.3; K31-S-08).
- `compose.yaml`: Eine Installation ohne Multicast bleibt, wie sie ist. Ab Werk ist der Begleiter
  nicht dabei.
- Die Freigaben je Quelle (8.4). Der Begleiter einzuschalten gibt keine Gruppe frei.
- Der Weg von Hand. Die Anleitung bleibt gültig, und wer von Hand eingerichtet hat, behält seine
  Einrichtung.
- Der Server sieht den Docker-Socket nie (ADR 0024, Punkt 1).
- SlouchCat ändert am Netz nichts (Router, IGMP, Bridge, `rp_filter`; 8.5).
- Das Update: `state.json`, seine Phasen, sein Rückweg und das Ereignis «Update fehlgeschlagen»
  bleiben, wie sie sind (Abschnitt 4).

## 3. Wer einschaltet: der Updater-Begleiter

Der Server läuft im Container ohne Zugriff auf Docker. Der Updater-Begleiter (`cmd/updater`,
ADR 0024) hat diesen Zugriff schon. Er bekommt zwei neue, feste Aufträge: «Multicast-Begleiter
ein» und «Multicast-Begleiter aus». Beide tragen **keinen Parameter**: Der Server nennt weder
Datei noch Image, noch Schnittstelle, noch Version.

Ohne erreichbaren Updater gibt es keinen Knopf. Die Verwaltung zeigt dann die Schritte von Hand
(Abschnitt 7.5), wie die Update-Karte es ohne Updater tut.

### 3.1 Zwei Listen, die übereinstimmen müssen

Der Updater kennt die Compose-Zusammenstellung heute nur aus den **Labels** des laufenden
Containers `slouchcat` (`com.docker.compose.project.config_files`, absolute Pfade) und übergibt
jede Datei als `-f` (`Project.args`). `COMPOSE_FILE` in `.env` liest er nicht. Diese Zeile wirkt
erst, wenn jemand von Hand `docker compose up -d` ausführt. Ein Auftrag muss darum **beide**
Stellen ändern, und beide müssen vorher dasselbe sagen:

- **Env-Datei:** die letzte Env-Datei aus den Labels, die eine Zeile `COMPOSE_FILE` enthält. Hat
  keine eine: Ablehnung `compose_file_not_in_env` (gestartet mit `-f …`; ein späteres
  `docker compose up -d` von Hand würde den Begleiter wieder verlieren).
- **Lesbar nur in der einfachen Form:** `COMPOSE_FILE=a.yaml:b.yaml`, Trenner `:`, relative Namen
  ohne Pfad; der Wert darf in doppelten Anführungszeichen stehen (`setValue` erhält sie).
  `export`, Variablen (`$`), einfache Anführungszeichen, absolute Pfade oder ein gesetzter
  `COMPOSE_PATH_SEPARATOR` führen zur Ablehnung `compose_file_unsupported`.
- **Abgleich:** Die Namen, gegen den Arbeitsordner des Projekts aufgelöst, müssen genau die Liste
  aus den Labels ergeben, in derselben Reihenfolge. Sonst Ablehnung `compose_file_mismatch`
  (jemand hat `.env` geändert und nie angewendet; der Updater würde etwas anderes starten als
  der nächste Handstart).
- **Neue Liste:** die Label-Liste mit `compose.multicast.yaml` direkt vor `compose.updater.yaml`
  (Einschalten) oder ohne sie (Ausschalten). Dieselbe Liste geht als `-f` an Compose und, als
  relative Namen mit `:`, in die Zeile `COMPOSE_FILE`. Ersetzt wird nur der Wert dieser Zeile
  (`setValue`); alle anderen Zeilen bleiben Byte für Byte.
- **«Eingeschaltet»** heisst: `compose.multicast.yaml` steht in der Label-Liste, an welcher Stelle
  auch immer (die Anleitung von Hand sagt «hinten an»).

Die Liste liest der Updater immer am Container `slouchcat`, nie an seinem eigenen: Nach einem
Selbst-Update tragen die Labels des Updater-Containers die Liste von damals. Einzige Ausnahme beim
Übrigen: Fehlt der Container `slouchcat` nach einem Unterbruch ganz (4.2), nimmt der Updater
Projektname, Ordner und Env-Dateien von seinem eigenen Container, nie die Liste.

### 3.2 Prüfen, bevor sich etwas ändert

Ein Auftrag wird mit einem Grund abgelehnt, ohne dass sich etwas ändert:

| Grund | Bedeutung |
|---|---|
| `busy` | Ein Update, ein Selbst-Update oder ein anderer Schaltauftrag läuft; oder der letzte Schaltauftrag endete vor weniger als 60 Sekunden (die Pause sperrt nur Schaltaufträge, keine Installation). |
| `already_on`, `already_off` | Der gewünschte Zustand steht schon in der Label-Liste. |
| `no_compose_labels`, `outside_deploy_dir` | wie beim Update (ADR 0024, Punkte 5 und 6). |
| `compose_file_not_in_env`, `compose_file_unsupported`, `compose_file_mismatch` | Abschnitt 3.1. |
| `env_drift` | Das Image, das Compose mit der heutigen Liste und den Env-Dateien für `slouchcat` auflöst, ist nicht das des laufenden Containers. Ein Neuerstellen würde still die Fassung wechseln, ohne die Sicherungen des Updates. Verglichen werden Image-IDs, nicht Namen (ein lokal neu gebautes Image behält seinen Tag): Die Docker-Schnittstelle des Updaters bekommt dafür `ImageID(ref)` (`docker image inspect`, Feld `Id`), und geprüft wird `ImageID(ComposeImage(…, "slouchcat"))` gegen `Container.ImageID`. |
| `container_name_taken` | Nur beim Einschalten: Ein Container mit dem Namen `slouchcat-multicast` besteht schon (laufend oder gestoppt, etwa aus einem eigenen Projekt). `up` würde am Namen scheitern. |
| `deploy_files` | Die Zusatzdatei fehlt und lässt sich nicht holen oder prüfen (Abschnitt 3.3, Schritt 1). |

`env_drift` fängt nur den Wechsel der Fassung. Jede andere offene Änderung an `.env` oder an den
Compose-Dateien wendet das Neuerstellen des Servers an, wie es jedes Update heute tut («with what
is on disk now»).

### 3.3 Einschalten

Der Server-Container wird erst neu erstellt, wenn der Begleiter steht. Scheitert der Begleiter,
gab es keinen Unterbruch.

1. **Zusatzdatei.**
   - Fehlt `compose.multicast.yaml` im Projektordner, holt der Updater die Datei des laufenden
     Releases und schreibt sie nur, wenn ihre SHA-256 eine ist, die das Release-Manifest für diese
     Datei nennt (`deploy` oder `deployKnown`).
   - Liegt sie dort mit einer solchen SHA-256, ersetzt er sie durch die geholte Fassung, mit
     Sicherung wie beim Update (`compose.multicast.yaml.bak-vor-<laufende Version>`, nie über
     eine bestehende). Grund: Solange die Datei nicht in der Label-Liste steht, pflegt
     das Update sie nicht, und sie kann veraltet sein.
   - Hat sie eigene Änderungen, bleibt sie, und die Meldung nennt es.
   - Läuft kein Release (ein Zweig-Image auf dev, ein selbst gebauter Stand), gibt es nichts zum
     Vergleichen: Der Updater ruft kein Manifest ab und nimmt eine vorhandene Datei, wie sie ist;
     fehlt sie, lehnt er mit `deploy_files` ab.
   - Erreicht der Updater das Manifest nicht, benutzt er eine vorhandene Datei, wie sie ist; fehlt
     sie, lehnt er ab (`deploy_files`).
   - Wie bei `deployFiles` gilt: nur eine gewöhnliche Datei im Projektordner selbst, kein Link
     hinaus.
2. **Ordner.** `multicast/` im Projektordner anlegen, Eigentümer `PUID:PGID`, Modus `0700`.
   Besteht er, setzt der Updater nur Eigentümer und Modus, über einen offenen Deskriptor
   (`O_DIRECTORY|O_NOFOLLOW`). In den Ordner hinein fasst er nichts an.
3. **`.env`.** Sicherung `.env.bak-vor-multicast-an` (Abschnitt 3.6), dann die neue Liste in
   `COMPOSE_FILE`.
4. **Probe.** `docker compose … config --quiet` mit der neuen `-f`-Liste. Schlägt sie fehl, kommt
   `.env` zurück, und nichts ist gestartet.
5. **Begleiter starten.** `up -d --no-deps --no-build --pull never multicast` mit der neuen
   Liste. Das Image liegt schon auf dem Rechner (dasselbe wie der Server, Prüfung `env_drift`).
6. **Begleiter prüfen.** Er gilt als gestartet, wenn zweierlei zugleich gilt: Der Container
   `slouchcat-multicast` läuft eine feste Haltezeit lang ununterbrochen mit `RestartCount` 0, und
   `multicast/multicast.sock` ist ein Socket (geprüft über den Deskriptor des Ordners, ohne einem
   Link zu folgen). Die Haltezeit legt der Bau fest (einige Sekunden). Der Begleiter hat keinen
   Healthcheck und startet nach einem Absturz von selbst neu; «Container läuft» allein sagt
   darum nichts. Die Haltezeit trägt die Prüfung; der Socket ist nur ein zweiter Beleg, denn der
   Ordner ist für den Server beschreibbar, und ein alter Socket kann dort liegen. Scheitert die
   Prüfung: Begleiter entfernen (3.4, Schritt 4), `.env` zurück, Ende mit
   `companion_not_running` und der letzten Protokollzeile des Begleiters (`Logs`, geschwärzt wie
   heute). Der Server lief die ganze Zeit weiter.
7. **Server neu erstellen.** `up -d --no-deps --no-build --pull never slouchcat` mit der neuen
   Liste. Der Container braucht den Socket-Ordner als Mount. **Kurzer Unterbruch, laufende
   Wiedergaben brechen ab** (Entscheid, Abschnitt 10). `--no-deps` lässt Caddy und den Updater
   selbst stehen, wie beim Update.
8. **Warten.** Wie beim Update, bis der Server gesund ist. Wird er es nicht: `.env` zurück, Server
   mit der alten Liste neu erstellen und auf ihn warten, Begleiter entfernen; Ende mit
   `unhealthy` oder, wenn auch das scheitert, `rollback_failed`.

Die geholte Zusatzdatei und der Ordner bleiben nach einem Rückweg liegen; ohne Eintrag in der
Liste wirken sie nicht.

### 3.4 Ausschalten

1. `.env`: Sicherung `.env.bak-vor-multicast-aus`, dann die neue Liste in `COMPOSE_FILE`.
2. Probe mit der neuen `-f`-Liste.
3. Server mit der neuen Liste neu erstellen (`--no-deps`, derselbe kurze Unterbruch), warten, bis
   er gesund ist. Wird er es nicht: Rückweg wie in 3.3, Schritt 8; der Begleiter läuft dann noch.
4. Begleiter gezielt entfernen: `RemoveContainer("slouchcat-multicast", force)`, die Funktion,
   die der Updater schon hat (`docker rm -f` nach Namen, ohne Compose). **Nie über
   `docker compose stop` oder `rm -s`**: In der Liste mit der Zusatzdatei hängt `slouchcat` von
   `multicast` ab, und Compose könnte beim Stoppen eines Dienstes auch die stoppen, die von ihm
   abhängen (nicht im Repo belegt). **Nie `--remove-orphans`**: Das träfe auch fremde Container
   des Projekts. So entfernt der Updater den Begleiter überall, auch auf den Rückwegen in 3.3.
5. Zusatzdatei und Ordner bleiben liegen. Ein späteres Einschalten nimmt sie wieder.

### 3.5 Update

Heute startet das Update nur den Dienst `slouchcat` neu; der Begleiter läuft im alten Image
weiter, bis jemand `docker compose up -d` ausführt (Konzept 31, Abschnitt 20.2, Zeile «Update»).
Neu: Steht `compose.multicast.yaml` in der Label-Liste, erstellt das Update nach dem gesunden
Start des Servers auch den Dienst `multicast` neu (`up -d --no-deps --no-build --pull never
multicast`). Scheitert das, bleibt das Update gültig, und die Meldung nennt es. Marco hat das am
21. Dezember 2026 so entschieden (O-1, Abschnitt 10).

### 3.6 Sicherungen von `.env`

Jede Sicherung trägt alle Geheimnisse aus `.env`. Darum zwei feste Muster, `.bak-vor-multicast-an`
und `.bak-vor-multicast-aus` (mit `-2`, `-3` … wie heute, nie über eine bestehende), und nach jedem
Ende eines Auftrags bleiben je Muster höchstens die drei jüngsten; ältere **dieser zwei Muster**
räumt der Updater weg. Ein gescheiterter oder zurückgenommener Auftrag löscht auch seine eigene
Sicherung, sobald `.env` wieder auf der alten Liste steht. Sicherungen des Updates (`.bak-vor-<Version>`) und solche von Hand fasst er nie an.

## 4. Zustand und Wiederaufnahme

### 4.1 Eigene Datei, nicht `state.json`

`state.json` und alles, was sie liest, kennen nur Installationen: `recover()` setzt eine
unterbrochene Phase mit der Version aus `To` zurück, der Server meldet jeden Endzustand `failed`
oder `rolled_back` als Ereignis «Update fehlgeschlagen» (`reportInstall`), und die Update-Karte
zeigt den Endzustand an. Ein Schaltauftrag in derselben Datei bräche alle drei.

Der Schaltauftrag bekommt darum eine **eigene Datei `multicast.json`** im geteilten Ordner
`deploy/updater/`, geschrieben nur vom Updater, atomar, wie `state.json`. `state.json` und das
letzte Ergebnis einer Installation bleiben unberührt. Inhalt: Richtung (`on`, `off`), Phase,
Beginn, Ende, Grund (`code`), Meldung, dazu nur für den Updater: der Name der Sicherung von `.env`
und ein Merker «Rückweg läuft».

Phasen: `checking`, `preparing` (Datei, Ordner, `.env`, Probe), `starting` (Begleiter starten und
prüfen), `restarting` (Server neu erstellen), `waiting`, `removing` (Begleiter entfernen, nur
beim Ausschalten); Endzustände `done`, `rolled_back`, `failed`.

Der Ordner ist für den Server beschreibbar. Was der Updater beim Start aus `multicast.json` liest,
gilt darum als ungeprüft: Der Name der Sicherung muss einem der zwei Muster aus 3.6 entsprechen
und eine gewöhnliche Datei im Ordner der Env-Datei nennen, sonst wird er verworfen (wie
`findBackup` es für das Update tut).

### 4.2 Was der Updater nach einem Unterbruch tut

Endet der Updater mitten im Auftrag (Neustart des Rechners, Selbst-Update, Absturz), entscheidet
er beim nächsten Start nach der Phase und nach dem, was er vorfindet:

| Unterbrochen in | Was er tut | Ende |
|---|---|---|
| `checking` | nichts; es wurde nichts geändert | `failed` |
| `preparing` | `.env` aus der Sicherung zurück, falls sie die neue Liste nennt | `failed` |
| `starting` (nur ein) | Begleiter entfernen, `.env` zurück | `failed` |
| `restarting`, `waiting` | Label-Liste des laufenden Servers lesen. Nennt sie die neue Liste: auf den gesunden Server warten und den Auftrag zu Ende führen (ein: Begleiter prüfen wie in 3.3, Schritt 6; aus: weiter mit `removing`). Nennt sie die alte: Rückweg | `done` oder `rolled_back` |
| `removing` (nur aus) | Entfernen wiederholen (3.4, Schritt 4); ein schon fehlender Container gilt als entfernt | `done` |
| irgendwo mit «Rückweg läuft» | den Rückweg zu Ende führen | `rolled_back` oder `failed` |
| `restarting`, `waiting`, und der Container `slouchcat` fehlt auch nach wiederholtem Nachsehen | den Server mit der alten Liste starten (Projekt vom Container des Updaters, Liste aus der Sicherung), `.env` zurück, beim Einschalten den Begleiter entfernen (Nachtrag aus der Prüfung des Baus) | `rolled_back` oder `failed` |

Zurück kommt aus der Sicherung nur der Wert von `COMPOSE_FILE`, nie die ganze Datei: Eine
untergeschobene oder alte Sicherung bringt so keine alte Fassung zurück, und andere Änderungen an
`.env` bleiben. Vor einem Neustart des Servers vergleicht der Updater auch hier das Image (3.2,
`env_drift`); weicht es ab, startet er nichts neu und endet mit `failed`. Fehlt der Container
`slouchcat`, vergleicht er mit dem Image, das der Server vor dem Auftrag hatte (aus dem laufenden
Auftrag oder der Marke, siehe unten); ist es nicht bekannt, geht das Zurückholen des Servers vor.
Das Image des Begleiters zählt nicht, es kann älter sein.

Einen Server, der fehlt oder steht, startet die Wiederaufnahme nur mit der Marke
`.multicast-restarting`. Der Updater legt sie vor dem Neuerstellen des Servers in den
Projektordner, den der Server nicht einhängt, und entfernt sie bei jedem Ende. Sie nennt Richtung,
Beginn und das Image des Servers; Richtung und Beginn müssen zu `multicast.json` passen, sonst
startet er nichts, endet mit `failed` und nennt den Weg von Hand. Läuft der Server, geht die
Wiederaufnahme auch ohne Marke weiter, aber ohne ihn neu zu erstellen.

Widerspricht die gespeicherte Phase den Labels, ändert der Updater nichts und endet mit `failed`.

### 4.3 Gegenseitiger Ausschluss

- **Im Updater:** ein Auftrag aufs Mal, in beide Richtungen. Heute sperrt `busy()` über die
  laufende Phase aus `state.json`, `selfBusy` und `selfHold`. Neu zählt `busy()` auch eine
  laufende Phase aus `multicast.json`; `Start` (Installation), `beginSelf` und `Watch`
  (Selbst-Update) sehen den Schaltauftrag dadurch von selbst. `Resume` stellt einen
  unterbrochenen Schaltauftrag her (4.2), bevor `Watch` ein Selbst-Update beginnen kann. Dazu 60
  Sekunden Pause nach dem Ende eines Schaltauftrags; sie sperrt nur den nächsten Schaltauftrag,
  keine Installation.
- **Im Server:** Ein Schaltauftrag zählt wie eine Installation (ADR 0024, Punkt 16). Er wird mit
  409 abgelehnt, solange eine Installation (`update_running`), eine Sicherung oder
  Wiederherstellung (`backup_busy`) läuft oder ein Neustart oder eine Wiederherstellung geplant
  ist (`restart_pending`). Solange er läuft, antworten `installUpdate`, `restartServer`, die
  Wiederherstellungen und `createBackup` mit 409 `companion_switching`. Auch der
  Einrichtungs-Assistent behandelt die drei bestehenden Gründe eigens (`setup_wizard.go`) und
  bekommt den neuen dazu.
- **Höchstdauer:** Prüfungen, zwei Compose-Aufrufe und das Warten auf den Server, dazu der Rückweg
  mit einem Compose-Aufruf und demselben Warten; gebildet aus den bestehenden Fristen
  (`CheckTimeout`, `CommandTimeout`, `WaitTimeout`), ohne `PullTimeout`. Steht in `multicast.json`
  länger als diese Dauer plus Reserve eine laufende Phase und antwortet der Updater nicht, meldet
  der Server den Auftrag als gescheitert, wie er es für Installationen tut (`installStaleAfter`).

### 4.4 Kein Ereignis

Ein gescheiterter Schaltauftrag löst **kein** Ereignis und keine Benachrichtigung aus (Entscheid,
Abschnitt 10). Der Grund steht auf der Karte und auf der Wartefläche.

## 5. Was an ADR 0024 und Konzept 31 ausdrücklich geändert wird

Der Nachtrag zu ADR 0024 hebt diese Sätze auf oder erweitert sie; ein Bauagent soll sie nicht als
Grenze lesen:

| Stelle | Heute | Neu |
|---|---|---|
| ADR 0024, Folgen; Kopf von `compose.updater.yaml` | «nur einen Auftrag annimmt», «accepts one request» | drei feste Aufträge ohne Parameter: installieren, Begleiter ein, Begleiter aus |
| ADR 0024, Punkt 11; Nachtrag 28.11., Punkt 3; Kommentar in `envfile.go` («The updater writes no other») | `.env` nur an den Versionszeilen | dazu der Wert von `COMPOSE_FILE`, nur durch die zwei Schaltaufträge, nur um genau einen Namen |
| ADR 0024, Punkte 6 und 13; Kommentar in `install.go` («an install never touches another one») | nur der Dienst `slouchcat` | dazu der Dienst `multicast`: starten, entfernen, beim Update neu erstellen (3.5) |
| ADR 0024, Punkt 4 | ein geteilter Ordner `deploy/updater/` | `deploy/multicast/` ist ein zweiter Ordner, in den der Server schreibt; er zählt für den Updater als «ausserhalb» (keine Compose- oder Env-Datei darin), und der Updater fasst nur den Ordner selbst an |
| ADR 0024, Punkt 8 | «Nur `POST /admin/update/install` ruft den Updater auf» | dazu die zwei Schaltaufträge und `GET /multicast`; der Server liest neben `state.json` auch `multicast.json` |
| ADR 0024, Punkt 14 | gemeinsames Protokoll in `internal/updater`: Pfade, Phasen, Codes der Installation | dazu Datei, Pfade, Phasen und Codes des Schaltauftrags |
| ADR 0024, Punkt 16 | Ausschluss zwischen Installation, Sicherung, Wiederherstellung, Neustart | der Schaltauftrag gehört dazu (4.3) |
| `docs/dev/UMGEBUNGEN.md`, Bedingungen des Auffrischens | «`updater/state.json` nennt keine laufende Installation» | dazu: `updater/multicast.json` nennt keinen laufenden Schaltauftrag (11.1) |
| Konzept 31, 20.2, Zeile «Update» | «der Updater bleibt unverändert» | das Update zieht den Begleiter nach (3.5) |
| Konzept 31, 8.5 und 20.2, Zeile «Fehlerbilder» | «Zusatzdatei einrichten» | «Begleiter einschalten» in der Verwaltung, sonst von Hand |
| `CLAUDE.md`, Regel 3 | der Updater ruft `docker compose` für das Update auf | dazu für den Begleiter, unter denselben Bedingungen |
| `sites.txt`, Zeile `callUpdater` | «(status, install)» | dazu die zwei Schaltaufträge und die Abfrage aus 6.1 |

## 6. Was der Server über den Zustand weiss

### 6.1 Neue Abfrage am Updater

Der Updater bekommt neben `/status` und `/install` drei Pfade: `GET /multicast`,
`POST /multicast/on`, `POST /multicast/off`, alle mit dem Token. `GET /multicast` antwortet mit:

- `configured`: steht `compose.multicast.yaml` in der Label-Liste des laufenden Servers
  (`docker inspect`, kurz zwischengespeichert);
- `refusal`: der Grund aus 3.2, mit dem ein Auftrag **jetzt** abgelehnt würde, leer, wenn keiner.
  Er gilt für die Richtung, die der Knopf auslösen würde (`configured` ja: aus, sonst ein);
  `already_on` und `already_off` zählen dabei nie als Ablehnung. So weiss die Karte vor dem
  Klick, ob der Knopf etwas kann;
- dem letzten Auftrag aus `multicast.json`.

Ein Updater vor diesem Release kennt die Pfade nicht und antwortet 404. Das Selbst-Update hebt
ihn erst nach der Installation des Servers; in dieser Zeit und bei einem Updater vor 1.18.0 gilt
er als **veraltet**. Der Server bildet 404 auf diesen Zustand ab und zeigt, wie die Update-Karte
(ADR 0024, Nachtrag 8.11., Punkt 7), «Updater veraltet» mit dem Befehl.

### 6.2 Drei Eingaben

1. **Antwortet der Begleiter?** Weiss der Server selbst (heute `getLiveMulticast`: `running` oder
   `missing`).
2. **Steht er in der Zusammenstellung?** `configured` vom Updater; ohne Updater unbekannt.
3. **Kann der Updater schalten?** `ready` (erreichbar, kennt die Aufträge, kein `refusal`),
   `refuses` (mit Grund), `outdated`, `missing`.

Den letzten Auftrag liest der Server aus `multicast.json` im geteilten Ordner, nicht vom Updater:
So antwortet er auch, während der Updater steht, und gleich nach dem Neustart (wie beim Zustand
der Installation).

## 7. Verwaltung

### 7.1 Zustände

| Begleiter antwortet | in der Zusammenstellung | Updater | Anzeige | Schalter |
|---|---|---|---|---|
| nein | nein | `ready` | «Aus» | aus |
| nein | nein | `refuses` | «Aus», Grund in einem Satz | aus, gesperrt; Schritte von Hand (7.5) |
| nein | unbekannt | `outdated` | «Aus», «Updater veraltet» mit dem Befehl | aus, gesperrt |
| nein | unbekannt | `missing` | «Antwortet nicht» | aus, gesperrt; Schritte von Hand |
| ja | ja | `ready` | «Läuft», Schnittstellen des Begleiters | ein |
| ja | ja | `refuses` | «Läuft», Grund in einem Satz | ein, gesperrt; Anleitung |
| ja | unbekannt | `outdated`, `missing` | «Läuft (von Hand verwaltet)», Grund in einem Satz | ein, gesperrt; Anleitung |
| ja | nein | jeder | «Läuft, nicht von Slouchcat eingerichtet» (eigenes Projekt, `docker run`) | ein, gesperrt; Anleitung |
| nein | ja | `ready` | Warnung «Eingeschaltet, antwortet nicht», Hinweis auf `docker compose logs multicast` und die Schnittstelle | ein |
| nein | ja | `refuses` | dieselbe Warnung, Grund in einem Satz | ein, gesperrt |
| ja | unbekannt | `refuses` | «Läuft (von Hand verwaltet)», Grund in einem Satz | ein, gesperrt; Anleitung |
| nein | unbekannt | `refuses` | «Antwortet nicht», Grund in einem Satz | aus, gesperrt; Schritte von Hand |

Statt der Knöpfe «Einschalten» und «Ausschalten» hat die Karte einen Schalter (Marco,
22. Dezember 2026). Er steht immer da und zeigt den wirklichen Zustand, nie den Wunsch; gesperrt
nennt er den Grund direkt darunter. Kann der Updater nicht sagen, was in der Zusammenstellung steht,
gilt das nur eingeschränkt: Ist er bloss beschäftigt oder hat er nach einem Auftrag noch nicht
geantwortet, behalten Schalter und Kopf der Karte höchstens 75 Sekunden den letzten bekannten Stand,
nach einem Auftrag dessen Ergebnis. Bleibt es unbekannt und antwortet der Begleiter nicht, steht der
Schalter auf aus, gesperrt, mit dem Hinweis darunter; ob der Begleiter eingerichtet ist, weiss
Slouchcat dann nicht.

Die letzten zwei Zeilen kamen beim Bau dazu: Ohne Compose-Labels weiss der Updater nicht, was in
der Zusammenstellung steht. Der Grund `busy` ist in keiner Zeile ein Fehler (Auftrag eben beendet,
Update läuft, Updater langsam): ein ruhiger Hinweis, keine Schritte von Hand, und die Seite fragt
von selbst nach.

Zwei Zustände liegen über der Tabelle:

- **Ein Auftrag läuft:** die Wartefläche (7.4); der Schalter ist gesperrt.
- **Der letzte Auftrag ist gescheitert:** Die Karte zeigt Richtung, Grund und Meldung als Hinweis
  unter dem Schalter, bis ein neuer Auftrag beginnt.

Wer von Hand eingerichtet hat, mit Updater und einer `COMPOSE_FILE`-Zeile, die zu den Labels
passt, steht in der Zeile «Läuft» mit bedienbarem Schalter: Für den Updater ist das dieselbe
Einrichtung.

### 7.2 Karte «Multicast-Begleiter»

Auf der Seite mit den Fernseh-Einstellungen, bei «Empfangsplätze» und «Empfang ohne Zuschauer»:
eine Karte, zugeklappt wie die anderen, mit Zustand, einem Satz Erklärung («Nur für Sender, die
dein Anbieter per Multicast ins Heimnetz liefert. Ihre Adressen beginnen mit udp:// oder rtp://.
Für alle anderen Sender brauchst du den Begleiter nicht.») und dem Schalter «Multicast-Begleiter».
Darunter steht immer: «Beim Ein- und Ausschalten startet Slouchcat kurz neu. Laufende Wiedergaben
brechen ab.» Umlegen öffnet die Nachfrage; der Schalter springt erst um, wenn der Begleiter
wirklich läuft oder weg ist (Einschränkung in 7.1), und ist gesperrt, solange der Updater prüft.
(Beim Bau berichtigt:
Der frühere Satz nahm Listen aus, doch eine Senderliste kann Multicast-Adressen enthalten, 7.3.)

- **Einschalten** fragt nach: «Slouchcat startet dafür kurz neu. Laufende Wiedergaben brechen
  ab.» Ohne Zeitangabe; gemessen wird nicht (Konzept 31, Messverbot).
- **Ausschalten** fragt nach, mit derselben Warnung. Haben Quellen freigegebene
  Multicast-Gruppen, nennt der Dialog ihre Zahl («3 Quellen empfangen danach nichts mehr»); die
  Zahl kommt aus der Übersicht der Freigaben (`/admin/live/grants`). Es bleibt eine Warnung,
  keine Sperre (Entscheid, Abschnitt 10).

### 7.3 Nachfrage beim Hinzufügen

Kein zweiter Dialog (Entscheid, Abschnitt 10). Der Quell-Dialog zeigt nach dem Speichern schon
einen Schritt mit den Vorschlägen der Freigaben und dem Hinweis «Begleiter fehlt»
(`SourceDialog`, `GrantDecisions`). Dieser Hinweis wird zur Frage, oberhalb der Freigaben:

> **Diese Quelle braucht den Multicast-Begleiter**
> Ihre Sender kommen per Multicast. Der Begleiter empfängt sie im Netz deines Rechners. Slouchcat
> startet dafür kurz neu. Laufende Wiedergaben brechen ab. Die Freigabe kannst du danach erteilen.
> [Begleiter einschalten]

- Der Knopf steht nur in der Zeile «Aus» mit `ready` der Tabelle 7.1. In jedem anderen Zustand
  ohne antwortenden Begleiter steht an derselben Stelle der Hinweis der Tabelle (Grund, «Updater
  veraltet», Schritte von Hand, «Eingeschaltet, antwortet nicht»).
- Dieselbe Regel gilt an den zwei anderen Stellen, die heute auf die Zusatzdatei verweisen: bei
  den Freigaben einer bestehenden Quelle (`GrantsPanel`) und in der Problemzeile
  `companion_missing` einer Quelle. Damit ist auch der Abgleich gedeckt: Bringt ein Abgleich, von
  Hand oder nach Zeitplan, Multicast-Adressen, wartet die Frage in der Zeile der Quelle. Gemerkt
  wird nichts; die Frage steht, solange der Zustand so ist.
- Wer nicht einschaltet, schliesst den Dialog wie heute. Die Quelle bleibt, ihre Sender sind aus.

### 7.4 Wartefläche und Rückkehr

Der Auftrag startet den Server neu; der Dialog ist danach weg. Die Verwaltung zeigt während des
Auftrags eine Wartefläche nach dem Muster der Update-Karte (`web/src/features/admin/server`) und
fragt den Zustand ab, bis er ein Ende meldet. Danach führt sie auf «Quellen» zur Zeile der Quelle
(kam der Auftrag aus dem Quell-Dialog oder aus einer Quellenzeile) oder auf die Karte (kam er von
dort). In der Zeile der Quelle wartet wie heute der Vorschlag der Freigaben (8.4); «Freigeben»
prüft danach einen Sender (8.5). Wie die Update-Karte den Neustart überdauert (Sitzung, Service
Worker), liest der Bau dort nach und übernimmt es; dieses Papier hat es nicht geprüft.

### 7.5 Ohne schaltbaren Updater

Karte und Hinweise zeigen statt des Knopfs die Schritte von Hand, zum Kopieren, mit Verweis auf
`docs/INSTALLATION.md`. Die Anleitung dort entfernt den Begleiter heute mit
`docker compose up -d --remove-orphans`; sie wird umgestellt, passend zu 3.4: Zusatzdatei aus
`COMPOSE_FILE` streichen, `docker compose up -d`, dann `docker rm -f slouchcat-multicast`.

Beim Bau dazugekommen: Die Schritte stehen nur, wo sie zum Grund passen. Bei `env_drift` und
`compose_file_mismatch` würde `docker compose up -d` genau die andere Version oder die anderen
Dateien starten, vor denen der Grund warnt; dort und bei `container_name_taken` steht nur, was zu
berichtigen ist. Bei `no_compose_labels` steht nur der Verweis auf die Anleitung. Vor der Zeile
`COMPOSE_FILE` steht, dass sie alle Compose-Dateien nennen muss, auch die bisher mit `-f` genannten.

### 7.6 Texte und Bedienung

- Texte nur in `web/src/locales` (Regel 9): neu in `de` und `en`, `de-DE` bei ss-Wörtern.
- Die zwei bestehenden Texte, die «Richte die Zusatzdatei compose.multicast.yaml ein» sagen
  (`admin.tv.grants.companionMissing` und die Problemzeile `companion_missing`), stehen in allen
  23 Sprachdateien. Sie werden nicht geändert, sondern durch **neue Schlüssel** ersetzt und in
  allen Dateien entfernt: So fällt eine Sprache ohne Übersetzung auf `en` zurück, statt weiter zur
  Zusatzdatei zu raten. Die Übersetzung folgt dem üblichen Weg des Releases.
- Die Karte liegt auf einer bestehenden Seite: Deren Tastaturtest wird um Karte und Dialoge
  erweitert, ebenso der des Quell-Dialogs (Regel 8), in Chromium und Firefox.
- Handy- und TV-App sind nicht betroffen (die Verwaltung gibt es nur im Web); keine Operation mit
  `x-clients` ändert sich.

## 8. Vertrag

Additiv, nächste freie Minor-Fassung:

- `getLiveMulticast` bekommt drei Felder: `configured` (ja, nein, unbekannt), `switch` (`ready`,
  `refuses` mit Grund, `outdated`, `missing`) und `order` (der letzte Auftrag: Richtung, Phase,
  Beginn, Ende, Grund, Meldung).
- Zwei neue Operationen, `x-visibility: admin`, ohne `x-clients`:
  `enableLiveMulticastCompanion` und `disableLiveMulticastCompanion`. Antworten nach dem Muster
  von `installUpdate`:
  - 202 mit dem Zustand des Auftrags;
  - 409, wenn etwas anderes läuft (`update_running`, `backup_busy`, `restart_pending`,
    `companion_switching`);
  - 422, wenn der Updater ablehnt, mit seinem Grund aus 3.2;
  - 503 ohne Updater (`updater_unavailable`) oder mit veraltetem (`updater_outdated`).
- `installUpdate`, `restartServer`, die Wiederherstellungen und `createBackup` nennen in ihrer
  Beschreibung den neuen 409-Grund `companion_switching`.
- Je Operation ein Eintrag im Vertragstest (Regel 7).

Keine Migration: Ob der Begleiter eingeschaltet ist, steht in `.env` und in den Labels, nicht in
der Datenbank.

## 9. Sicherheit und Regeln

- **Was ein übernommener Server neu könnte:**
  - den offiziellen Begleiter starten oder stoppen und dabei sich selbst neu starten lassen,
    höchstens einmal je Minute;
  - über den Begleiter Multicast-Gruppen im Heimnetz empfangen, im Rahmen von dessen eigenen
    Prüfungen (Gruppe, Port, Schnittstelle, 60 Beitritte je Minute). Die Freigaben je Quelle
    prüft der Server; ein übernommener Server umgeht sie. Das gilt heute schon für jede
    Installation mit Begleiter; neu ist, dass er ihn selbst einschalten kann.
  - Nicht: ein anderes Image, eine andere Datei oder eine andere Fassung starten. Die Zusatzdatei
    kommt aus dem Release mit geprüfter Prüfsumme oder liegt im Projektordner, den der Server
    nicht einhängt; `env_drift` verhindert den stillen Wechsel der Fassung.
- **Kein Parameter vom Server.** Die Schnittstellen bleiben in `.env`
  (`SLOUCHCAT_MULTICAST_INTERFACES`, leer heisst Standardroute). Die Verwaltung zeigt sie nur an.
- **Zwei beschreibbare Ordner.** In `deploy/updater/` und `deploy/multicast/` schreibt der Server.
  Der Updater (root) liest von dort nur geprüfte Werte (4.1), setzt Eigentümer nur über offene
  Deskriptoren und folgt keinem Link. Den Ordner `multicast/` selbst kann der Server nicht
  ersetzen: Sein Elternordner `deploy/` ist bei ihm nicht eingehängt.
- **Wer darf:** nur Administratoren (`x-visibility: admin`, wie `installUpdate`), mit dem Token
  des Updaters wie heute.
- **Regel 3** (`os/exec`): bleibt bei der benannten Ausnahme `cmd/updater`, dieselben Bedingungen.
- **Regel 13** (Testbetrieb): Der Aufruf Server → Updater bleibt in der Installation (`inside`,
  Zeile `callUpdater` in `sites.txt`, deren Text ergänzt wird). Der Updater liest
  `SLOUCHCAT_SANDBOX` nicht; seine neuen Stellen deckt die Zeile `cmd/updater *` (`inside`). Die
  Zusatzdatei holt er mit GET. Der Schaltauftrag geht darum auch im Testbetrieb.
- **Regel 10:** keine neuen Geheimnisse. Protokollzeilen des Begleiters gehen durch die
  bestehende Schwärzung (`redactLines`).
- **Selbst-Update:** läuft es, ist der Updater `busy`. Die Liste liest ein Auftrag nie am
  Updater-Container (3.1).

## 10. Entscheide von Marco (20. und 21. Dezember 2026, Rückfragen in der Hauptsession)

| Frage | Antwort |
|---|---|
| Wie soll der Begleiter eingeschaltet werden? | «Knopf über den Updater». Nicht gewählt: nur eine geführte Anleitung zum Kopieren. |
| Darf das Einschalten den Server kurz neu starten? | «Ja, mit Hinweis». Nicht gewählt: `compose.yaml` hängt den Ordner bei jeder Installation ein, Einschalten ohne Neustart. |
| Auch ausschalten in der Verwaltung? | «Ja, ein und aus»: Karte mit Zustand und beiden Knöpfen, beim Ausschalten eine Warnung, keine Sperre. |
| Soll dev den Begleiter nach dem Auffrischen bekommen? (nach der Kritik) | «Ja, test und dev». Nicht gewählt: nur test. |
| Eigenes Ereignis für ein gescheitertes Schalten? (nach der Kritik) | «Nein, nur auf der Karte». |
| Wo steht die Nachfrage beim Hinzufügen? (nach der Kritik) | «Im bestehenden Schritt» des Quell-Dialogs. Nicht gewählt: ein eigener Dialog davor. |
| O-1: Soll das Update den Begleiter mit nachziehen? (21. Dezember) | «Ja, nachziehen» (3.5). Nicht gewählt: streichen, der Begleiter bliebe bis zum nächsten Aus- und Einschalten auf der alten Fassung. |
| O-3: Schnittstellen in der Verwaltung wählen statt in `.env`? (21. Dezember) | «Nein, bleibt in .env». Der Server schickt dem Updater weiterhin keinen Parameter (Abschnitt 9). |
| O-4: Mockup für Karte und Nachfrage vor dem Bau? (21. Dezember) | «Nein, kein Mockup». Karte und Frage folgen den bestehenden Bauteilen; die Zustände stehen in 7.1. |

Eigene Festlegungen dieses Papiers, nicht von Marco entschieden: Abgleich von `COMPOSE_FILE` mit
den Labels und die Ablehnungen aus 3.2; Einfügen direkt vor `compose.updater.yaml`; Begleiter
zuerst, Server danach; eigene Datei `multicast.json`; 60 Sekunden Pause zwischen zwei Aufträgen;
drei Sicherungen je Muster.

## 11. Umgebungen, Tests, Umfang

### 11.1 test und dev

`scripts/env/refresh.sh` übernimmt die `COMPOSE_FILE`-Liste von produktiv und kopiert genau diese
Compose-Dateien; den Ordner `multicast/` kopiert es nicht. Sobald produktiv eingeschaltet ist,
steht die Zusatzdatei also nach dem nächsten Auffrischen auch auf test und dev, aber ohne Ordner.
Docker legt die Quelle eines fehlenden Mounts dann selbst an, erfahrungsgemäss als root; der
Begleiter könnte seinen Socket nicht anlegen (nicht im Repo belegt).

Darum gehört zum Paket (Entscheid: test **und** dev bekommen den Begleiter):

- `refresh.sh` legt `multicast/` am Ziel mit `PUID:PGID` und `0700` an, wenn die Liste die
  Zusatzdatei nennt.
- `refresh.sh` prüft vor dem Kopieren heute nur `updater/state.json` auf eine laufende Phase
  (`check_updater_files`). Neu prüft es auch `updater/multicast.json`: Läuft auf produktiv ein
  Schaltauftrag oder sein Rückweg, bricht es ab, statt eine `.env` mit halb geänderter Liste zu
  kopieren.
- `dev-deploy.sh` prüft die Zusammenstellung von dev streng, sieht dabei aber nur `slouchcat`,
  den Updater und den Kanal an; ein Dienst `multicast` geht heute schon durch. Der Bau belegt das
  mit einem Test und ergänzt `docs/dev/UMGEBUNGEN.md` (heute: dev ohne Begleiter).
- **dev bekommt einen eigenen Updater** (Marco am 22. Dezember 2026 auf Rückfrage: «Ja, Updater auf
  dev»). `dev-deploy.sh` baut ihn aus demselben Commit, ergänzt `compose.updater.yaml` in der Liste und
  lässt `compose.multicast.yaml` darin, wie sie steht: Was auf dev geschaltet ist, bleibt mit
  `--keep-data`. Der Updater dient dort nur dem Schalter; ein Release installiert er nie, weil sich die
  Version eines Zweig-Images nicht als Version lesen lässt. `refresh.sh` lässt ihn weiter weg.
- Folge, die Marco kennt: Bis zu drei Empfänger im selben Heimnetz treten denselben Gruppen bei.

### 11.2 Abnahme

Seit dem 22. Dezember 2026 ist dev der Abnahmeort des Schalters, noch vor dem Merge (11.1); vorher
hatte dev keinen Updater, und erst test hätte ihn zeigen können.

- **dev:** einschalten, ausschalten, wieder einschalten, die Frage im Quell-Dialog mit Schalter. Die
  Zustände ohne Updater (7.1, Zeilen `missing`) und die Schritte von Hand zeigen die Tests und
  Storybook; auf dev sind sie nur nach einem von Hand gestarteten `refresh.sh dev` zu sehen.
- **test:** der Kandidat mit Updater: einschalten, ausschalten, wieder einschalten, ein Update
  mit eingeschaltetem Begleiter (3.5).
- **produktiv:** danach, von Marco.

### 11.3 Tests

- **Updater (Go, mit der Docker-Attrappe wie heute):**
  - jeder Ablehnungsgrund aus 3.2, auch jede Form von `COMPOSE_FILE`, die 3.1 ablehnt;
  - `.env` vor und nach dem Einfügen und Streichen Byte für Byte;
  - die `-f`-Liste jedes Compose-Aufrufs; immer `--no-deps`; nie `--remove-orphans`, nie
    `compose stop` oder `rm`; der Begleiter geht nur über `RemoveContainer`;
  - `refusal` je Richtung; `container_name_taken`; `env_drift` bei gleichem Tag und anderer
    Image-ID;
  - Zusatzdatei: fehlt, offiziell und veraltet, eigene Änderungen, falsche Prüfsumme, Link;
  - Ordner hinter einem Link wird abgelehnt;
  - Begleiter in der Neustart-Schleife: Rückweg, und der Server wurde nie neu erstellt;
  - Rückweg nach gescheiterter Probe und nach ungesundem Server;
  - jede Zeile der Tabelle 4.2 als Unterbruch mit Wiederaufnahme;
  - ein untergeschobener Name der Sicherung in `multicast.json` wird verworfen;
  - Ausschluss gegen Update und Selbst-Update in beide Richtungen, die Pause von 60 Sekunden;
  - Aufräumen der Sicherungen nur der zwei Muster;
  - das Update zieht den Begleiter nach (3.5), und `state.json` bleibt bei einem Schaltauftrag
    unberührt.
- **Server:** jede Zeile der Tabelle 7.1 aus den drei Eingaben; 404 des Updaters wird
  `outdated`; Operationen nur für Administratoren; die 409-Gründe in beide Richtungen, auch im
  Einrichtungs-Assistenten; ein
  gescheiterter Auftrag löst kein Ereignis aus; veralteter laufender Auftrag gilt als
  gescheitert.
- **Web:** Karte in allen Zuständen der Tabelle 7.1 samt den zwei darüberliegenden (Storybook),
  Dialoge, Frage im Quell-Dialog mit und ohne Knopf, Rückkehr nach dem Auftrag; e2e mit dem
  nachgestellten Updater der bestehenden Update-Tests (`admin-server.spec.ts`).
- **Skripte:** `refresh.sh` legt den Ordner an und bricht bei laufendem Schaltauftrag ab;
  `dev-deploy.sh` lässt den Dienst `multicast` durch (bestehende Tests der Umgebungs-Skripte).
- Kein Test startet einen echten Begleiter oder tritt einer Gruppe bei (Konzept 31, 20.2). Das
  Messverbot aus Konzept 31 gilt weiter.

### 11.4 Umfang

Ein Paket, ein Release:

1. Updater: zwei Aufträge, Abfrage, `multicast.json`, Wiederaufnahme, Rückweg, Tests; Nachzug
   beim Update (O-1).
2. Server: Vertrag, zwei Operationen, Zustände, Ausschluss, `sites.txt`.
3. Web: Karte, Dialoge, Frage im Quell-Dialog, Hinweise, Wartefläche, Texte, Tests.
4. Skripte: `refresh.sh`, `dev-deploy.sh` (11.1).
5. Doku: `docs/INSTALLATION.md` («Fernsehen über Multicast»: Knopf zuerst, Weg von Hand danach,
   Entfernen ohne `--remove-orphans`), `deploy/README.md`, `docs/dev/UMGEBUNGEN.md`, die
   Nachträge und Änderungen aus Abschnitt 5.

**Bis dahin auf produktiv:** der Weg von Hand aus `docs/INSTALLATION.md`.

### 11.5 Offene Punkte

Keine mehr. Marco hat alle drei am 21. Dezember 2026 entschieden, jeweils wie empfohlen
(Abschnitt 10):

| Nr. | Frage | Entscheid |
|---|---|---|
| O-1 | Soll das Update den Begleiter mit nachziehen (3.5)? | Ja. Der Updater wird ohnehin angefasst, und die Lücke ist bekannt. |
| O-3 | Schnittstellen in der Verwaltung wählen statt in `.env`? | Nein. Das wäre ein Parameter vom Server an den Updater (Abschnitt 9). Die Vorgabe (Standardroute) passt für den Normalfall. |
| O-4 | Braucht es ein Mockup für Karte und Dialog? | Nein. Karte und Frage folgen den bestehenden Bauteilen der Fernseh-Einstellungen, des Quell-Dialogs und der Update-Karte; die Zustände stehen in 7.1. |

O-2 aus Fassung 1 (Auffrischen von test und dev) ist entschieden und steht in 11.1.

## 12. Kritik an Fassung 1 und was daraus wurde

Ein unabhängiger Kritiker hat Fassung 1 am 20. Dezember 2026 gegen den Code gelesen (nur
gelesen, nichts gestartet). Urteil: REVISE.

| Befund | Kern | Eingearbeitet in |
|---|---|---|
| B-1 | Der Updater liest `COMPOSE_FILE` nicht, er nimmt die Liste aus den Labels; Fassung 1 behandelte beides als eins | 3.1, 3.2 |
| B-2 | `up` ohne `--no-deps` kann den Updater selbst neu erstellen und wechselt bei abweichender `.env` still die Fassung | 3.2 (`env_drift`), 3.3, 3.4 |
| B-3 | `state.json`, Wiederaufnahme, Ereignis und Ausschluss kennen nur Installationen | 4 |
| M-1 | ADR 0024 an drei Stellen still geändert | 5 |
| M-2 | Herkunft von «eingeschaltet» und «schaltbar» offen; veralteter Updater fehlte | 6 |
| M-3 | Zustandstabelle unvollständig | 7.1, 7.3 |
| M-4 | Abnahme mit Knopf auf dev unmöglich | 11.2 |
| M-5 | Annahme zu O-2 falsch: `refresh.sh` übernimmt die Liste, aber nicht den Ordner | 11.1 |
| M-6 | «Begleiter läuft» war kein prüfbares Kriterium | 3.3, Schritt 6 |
| Minor 1 | Ablehnungen sind 422, Belegtsein 409 | 8 |
| Minor 2 | Sicherungen von `.env` ohne Grenze und ohne Namen beim Ausschalten | 3.6 |
| Minor 3 | vorhandene offizielle Zusatzdatei kann veraltet sein | 3.3, Schritt 1 |
| Minor 4 | «Datei des laufenden Releases» stimmt bei einer Spiegeladresse nicht wörtlich | 3.3, Schritt 1: massgeblich ist die Prüfsumme aus `deploy` oder `deployKnown` |
| Minor 5 | neue Fähigkeit eines übernommenen Servers nicht genannt | 9 |
| Minor 6 | Begründung zu Regel 13 traf den Updater nicht | 9 |
| Minor 7 | die zwei Texte stehen in 23 Sprachen | 7.6 |
| Minor 8 | zweiter Dialog über dem Schritt der Freigaben unklar | 7.3 (Marcos Entscheid) |
| Minor 9 | «rund 20 Sekunden» nicht gemessen | 7.2, 7.3: ohne Zeitangabe |
| Minor 10 | `outside_deploy_dir` fehlte beim Ausschalten; Anleitung nutzt `--remove-orphans` | 3.2, 7.5 |
| Minor 11 | Labels des Updater-Containers behalten die alte Liste | 3.1, 9 |
| Mehrdeutig | «einmal je Hinzufügen», Zahl der Wiedergaben | 7.3 (nichts wird gemerkt), 7.2 (keine Zahl der Wiedergaben; Zahl der Quellen aus den Freigaben) |

**Nachprüfung der Einarbeitung** (derselbe Kritiker, Stand `ca51272ef`): ACCEPT WITH CHANGES,
kein Blocker. Seine neun Änderungen sind eingearbeitet:

| Befund | Kern | Eingearbeitet in |
|---|---|---|
| N-1 | `refusal` ohne Richtung: `already_on` hätte jeden laufenden Begleiter als «lehnt ab» gezeigt | 6.1 |
| N-2 | für `env_drift` fehlt dem Updater eine Funktion, die zu einer Image-Angabe die ID liefert | 3.2 |
| N-3 | `docker compose rm -sf multicast` könnte den abhängigen Server mitstoppen | 3.3, 3.4 Schritt 4, 4.2, 7.5: nur `RemoveContainer` |
| N-4 | doppelte Anführungszeichen um den Wert von `COMPOSE_FILE` zulassen | 3.1 |
| N-5 | `refresh.sh` prüft `multicast.json` nicht | 11.1, 5 |
| N-6 | der Socket ist nur ein zweiter Beleg | 3.3, Schritt 6 |
| N-7 | fremder Container mit dem Namen des Begleiters | 3.2 (`container_name_taken`) |
| Rest B-3 | `busy()`, `Resume` vor `Watch`, Einrichtungs-Assistent | 4.3 |
| Rest M-1 | ADR 0024 Punkte 8 und 14, `UMGEBUNGEN.md` | 5 |
| Reste | Endung der Sicherung der Zusatzdatei; die Pause sperrt nur Schaltaufträge | 3.3 Schritt 1, 3.2, 4.3 |

Diese letzte Einarbeitung hat kein Dritter mehr gelesen.

Nicht geprüft, weder vom Kritiker noch von diesem Papier: die Form der Zeile `COMPOSE_FILE` auf
produktiv (3.1); ob Compose beim Stoppen eines Dienstes die abhängigen mitstoppt (3.4, darum
`RemoveContainer`); ob Compose `COMPOSE_FILE` auch aus
einer mit `--env-file` genannten Datei liest (für den Updater unerheblich, er übergibt `-f`); wie
Docker einen fehlenden Ordner `./multicast` anlegt (11.1); wie die Wartefläche der Update-Karte
den Neustart überdauert (7.4).
