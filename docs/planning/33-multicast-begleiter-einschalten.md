# Konzept: Multicast-Begleiter in der Verwaltung ein- und ausschalten

- **Status: Fassung 1 (20. Dezember 2026), Papier.** Drei Weichen hat Marco am selben Tag über
  Rückfragen entschieden (Abschnitt 9). Noch nicht von einem Kritiker gelesen, noch nicht
  freigegeben. Gebaut wird erst auf Marcos Wort.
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
  (Updater-Begleiter) und ADR 0059 (Live-TV). Vertrags- und Versionsnummern vergibt der Bau.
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

## 3. Wer einschaltet: der Updater-Begleiter

Der Server läuft im Container ohne Zugriff auf Docker. Der Updater-Begleiter (`cmd/updater`,
ADR 0024) hat diesen Zugriff schon, kennt die Compose-Zusammenstellung des laufenden Containers
aus dessen Labels, ändert heute schon `.env` mit Sicherung und holt die Compose-Dateien des
Releases mit geprüfter Prüfsumme. Er bekommt zwei neue, feste Aufträge: «Multicast-Begleiter
ein» und «Multicast-Begleiter aus». Beide tragen **keinen Parameter**: Der Server nennt weder
Datei noch Image, noch Schnittstelle, noch Version.

Ohne erreichbaren Updater gibt es keinen Knopf. Die Verwaltung zeigt dann die Schritte von Hand
(Abschnitt 5.4), wie die Update-Karte es ohne Updater tut.

### 3.1 Einschalten, Schritt für Schritt

1. **Prüfen, bevor sich etwas ändert.** Abgelehnt wird mit einem Grund:
   - `busy`: ein Update oder ein anderer Auftrag läuft (ein Auftrag aufs Mal, in beide Richtungen).
   - `already_on`: `compose.multicast.yaml` steht schon in der Zusammenstellung des laufenden
     Containers.
   - `compose_file_not_in_env`: Die Env-Datei des Projekts hat keine Zeile `COMPOSE_FILE`
     (gestartet mit `-f …`). Ein späteres `docker compose up -d` von Hand würde den Begleiter
     wieder verlieren; hier gilt der Weg von Hand.
   - `outside_deploy_dir`: wie beim Update (ADR 0024, Punkt 5).
2. **Zusatzdatei.** Liegt `compose.multicast.yaml` im Projektordner, wird sie benutzt, wie sie
   ist (eigene Änderungen bleiben; die Meldung nennt es). Fehlt sie, holt der Updater die Datei
   des **laufenden** Releases (`SLOUCHCAT_VERSION`) und schreibt sie nur, wenn ihre SHA-256 eine
   ist, die das Release-Manifest für diese Datei nennt (aktuell oder früher, `deploy` und
   `deployKnown`). Ab dann pflegt das Update sie wie jede andere offizielle Compose-Datei.
3. **Ordner.** `multicast/` im Projektordner anlegen, Eigentümer `PUID:PGID`, Modus `0700`.
   Besteht der Ordner, setzt der Updater nur den Eigentümer, über einen offenen Deskriptor und nie
   durch einen Link hindurch (ADR 0024, Punkt 4).
4. **`.env`.** Sicherung `.env.bak-vor-multicast` (nie über eine bestehende; `-2`, `-3` …), dann
   `compose.multicast.yaml` in `COMPOSE_FILE` einfügen, direkt vor `compose.updater.yaml`. Alle
   anderen Zeilen bleiben Byte für Byte.
5. **Probe.** `docker compose … config --quiet` mit der neuen Liste. Schlägt sie fehl, kommt
   `.env` zurück, und nichts ist gestartet.
6. **Starten.** `docker compose … up -d --no-build --pull never multicast slouchcat`. Das Image
   liegt schon auf dem Rechner (dieselbe Fassung wie der Server). Der Container `slouchcat` wird
   dabei einmal neu erstellt, weil er den Socket-Ordner als Mount braucht: **rund 20 Sekunden
   Unterbruch, laufende Wiedergaben brechen ab** (Entscheid, Abschnitt 9).
7. **Warten und prüfen.** Wie beim Update warten, bis der Server gesund ist. Dazu muss der
   Container `slouchcat-multicast` laufen und darf nicht in einer Neustart-Schleife stecken (er
   startet nicht ohne Standardroute oder mit einer Schnittstelle in
   `SLOUCHCAT_MULTICAST_INTERFACES`, die es nicht gibt).
8. **Rückweg bei Fehler.** `.env` aus der Sicherung, Server mit der alten Liste neu erstellen,
   Container `slouchcat-multicast` entfernen. Die Meldung nennt den Grund (`companion_not_running`
   mit der letzten Protokollzeile des Begleiters, geschwärzt wie heute; `server_unhealthy`). Die
   geholte Zusatzdatei und der Ordner bleiben liegen; sie wirken ohne Eintrag in `COMPOSE_FILE`
   nicht.

Der Fortschritt steht in `state.json` wie beim Update, mit der Art des Auftrags. Die Verwaltung
zeigt dieselbe Wartefläche wie beim Update («Slouchcat startet neu …») und kehrt danach auf die
Seite zurück, von der der Auftrag kam.

### 3.2 Ausschalten

1. Prüfen: `busy`, `already_off`, `compose_file_not_in_env`.
2. Sicherung von `.env`, `compose.multicast.yaml` aus `COMPOSE_FILE` streichen.
3. Server mit der neuen Liste neu erstellen (derselbe kurze Unterbruch), warten, bis er gesund ist.
4. Den Container `slouchcat-multicast` gezielt stoppen und entfernen (`docker compose rm -sf
   multicast` mit der alten Liste). **Nie `--remove-orphans`**: Das träfe auch fremde Container des
   Projekts.
5. Zusatzdatei und Ordner bleiben liegen. Ein späteres Einschalten nimmt sie wieder.

Rückweg bei Fehler wie in 3.1.

### 3.3 Update

Heute startet das Update nur den Dienst `slouchcat` neu; der Begleiter läuft im alten Image
weiter, bis jemand `docker compose up -d` ausführt (Konzept 31, Abschnitt 20.2, Zeile «Update»). Neu: Steht
`compose.multicast.yaml` in der Zusammenstellung, erstellt das Update nach dem gesunden Start des
Servers auch den Dienst `multicast` neu (`up -d --no-deps --no-build --pull never multicast`).
Scheitert das, bleibt das Update gültig, und die Meldung nennt es. Dieser Punkt ist einzeln
streichbar (O-1).

## 4. Sicherheit

Der Updater nahm bisher genau einen Auftrag an («das neueste Release installieren»). Neu sind es
drei. Was das ändert:

- **Was ein übernommener Server neu könnte:** den offiziellen Begleiter starten oder stoppen und
  dabei den Server neu starten. Nicht mehr. Die Datei kommt aus dem Release mit geprüfter
  Prüfsumme oder liegt schon im Projektordner, wo der Server nicht schreiben kann (`deploy/` ist
  beim Server nicht eingehängt, nur `deploy/updater/` und neu `deploy/multicast/`). Der Begleiter
  prüft jede Anfrage selbst (Gruppe, Port, Schnittstelle, 60 Beitritte je Minute, Benutzerkennung
  des Gegenübers), öffnet keinen Port und sendet nie.
- **Kein Parameter vom Server.** Die Schnittstellen bleiben in `.env`
  (`SLOUCHCAT_MULTICAST_INTERFACES`, leer heisst Standardroute) und damit beim Betreiber auf dem
  Rechner. Die Verwaltung zeigt sie nur an.
- **Der Ordner `multicast/`** ist der zweite Ordner, in den Server und ein Begleiter beide
  schreiben. Er zählt für den Updater wie `deploy/updater/` als «ausserhalb»: Keine Compose- oder
  Env-Datei darf darin liegen, und der Updater fasst darin nur den Ordner selbst an.
- **Wer darf:** nur Administratoren (`x-visibility: admin`, wie `installUpdate`), mit Token des
  Updaters wie heute.
- **Regel 3** (`os/exec`): bleibt bei der benannten Ausnahme `cmd/updater`, dieselben Bedingungen.
- **Regel 13** (Testbetrieb): Der Aufruf Server → Updater läuft über `callUpdater` und bleibt in
  der Installation (`inside`, steht schon in `sites.txt`). Der Updater liest die Zusatzdatei mit
  GET und schreibt nur im Projektordner. Fernsehen läuft im Testbetrieb wie produktiv (Nachtrag zu
  ADR 0057), also gibt es hier keinen Riegel. Neue Stellen kommen in `sites.txt`.
- **Regel 10:** keine neuen Geheimnisse. Protokollzeilen des Begleiters gehen durch dieselbe
  Schwärzung wie die Ausgabe von `docker compose` heute (`redactLine`).

## 5. Verwaltung

### 5.1 Zustände

Der Server kennt heute «läuft» oder «fehlt» (`getLiveMulticast`). Mit dem, was der Updater aus den
Labels liest, werden es vier:

| Zustand | Woran erkannt | Anzeige | Knopf |
|---|---|---|---|
| Aus | nicht in der Zusammenstellung, antwortet nicht | «Aus» | «Einschalten» |
| Läuft | antwortet | «Läuft», Schnittstellen des Begleiters | «Ausschalten» |
| Eingeschaltet, antwortet nicht | in der Zusammenstellung, antwortet nicht | Warnung mit Hinweis auf `docker compose logs multicast` und die Schnittstelle | «Ausschalten» |
| Von Hand eingerichtet | antwortet, aber kein Updater erreichbar oder `COMPOSE_FILE` nicht in `.env` | «Läuft (von Hand eingerichtet)» | keiner, Verweis auf die Anleitung |

### 5.2 Karte «Multicast-Begleiter»

Auf der Seite mit den Fernseh-Einstellungen, bei «Empfangsplätze» und «Empfang ohne Zuschauer»:
eine Karte, zugeklappt wie die anderen, mit Zustand, einem Satz Erklärung («Nur für Sender, die
dein Anbieter per Multicast ins Heimnetz liefert. Für Listen, HLS und Xtream brauchst du ihn
nicht.») und dem Knopf.

- **Einschalten** fragt nach: «Slouchcat startet dafür kurz neu (rund 20 Sekunden). Laufende
  Wiedergaben brechen ab.» Laufen gerade Wiedergaben, nennt der Dialog ihre Zahl.
- **Ausschalten** fragt nach, mit derselben Warnung. Sind Multicast-Quellen eingeschaltet, nennt
  der Dialog sie: «3 Quellen mit 242 Sendern empfangen danach nichts mehr.» Es bleibt eine
  Warnung, keine Sperre (Entscheid, Abschnitt 9).

### 5.3 Nachfrage beim Hinzufügen

Erkennt die Prüfung einer neuen oder abgeglichenen Quelle Multicast-Adressen und antwortet kein
Begleiter, fragt die Verwaltung einmal, direkt nach dem Hinzufügen:

> **Diese Quelle braucht den Multicast-Begleiter**
> 242 Sender kommen per Multicast. Der Begleiter empfängt sie im Netz deines Rechners. Slouchcat
> startet dafür kurz neu (rund 20 Sekunden).
> [Einschalten] [Später]

- «Einschalten» läuft wie in 5.2 und kehrt auf die Seite der Quelle zurück. Dort wartet wie heute
  der Vorschlag der Freigaben (8.4); «Freigeben» prüft danach einen Sender (8.5).
- «Später» schliesst den Dialog. Die Quelle bleibt, ihre Sender sind aus.
- Die Frage kommt je Hinzufügen einmal. Danach erinnern die zwei bestehenden Hinweise «Begleiter
  fehlt» bei den Freigaben (`GrantsPanel`, `GrantDecisions`) und die Problemzeile
  `companion_missing` der Quelle; alle drei bekommen denselben Knopf «Begleiter einschalten» statt
  des Verweises auf die Zusatzdatei.

### 5.4 Ohne Updater

Dialog und Hinweise zeigen statt des Knopfs die Schritte von Hand, zum Kopieren, mit Verweis auf
`docs/INSTALLATION.md`. Derselbe Text bei `compose_file_not_in_env`.

### 5.5 Texte und Bedienung

Alle Texte in `web/src/locales` (`de` und `en`, `de-DE` bei ss-Wörtern, Regel 9); die zwei
bestehenden Texte, die «Richte die Zusatzdatei compose.multicast.yaml ein» sagen, werden
angepasst. Die Karte liegt auf einer bestehenden Seite: Deren Tastaturtest wird um Karte und
Dialog erweitert (Regel 8), in Chromium und Firefox. Handy- und TV-App sind nicht betroffen (die
Verwaltung gibt es nur im Web).

## 6. Vertrag

Additiv, nächste freie Minor-Fassung:

- `getLiveMulticast` bekommt zwei Felder: `configured` (steht in der Zusammenstellung; nur bekannt
  mit Updater) und `switchable` (Updater erreichbar und bereit).
- Zwei neue Operationen, `x-visibility: admin`, ohne `x-clients`:
  `enableLiveMulticastCompanion` und `disableLiveMulticastCompanion`. Antworten wie
  `installUpdate`: 202 mit dem Zustand des Auftrags, 409 mit dem Grund aus 3.1 oder 3.2, 503 ohne
  Updater.
- Der Zustand des Auftrags kommt über die bestehende Abfrage des Updaters (`state.json`), ergänzt
  um die Art des Auftrags.
- Je Operation ein Eintrag im Vertragstest (Regel 7).

Keine Migration: Ob der Begleiter eingeschaltet ist, steht in `.env`, nicht in der Datenbank.

## 7. Tests

- **Updater (Go, mit der Docker-Attrappe wie heute):** jeder Ablehnungsgrund; `.env` vor und nach
  dem Einfügen und Streichen Byte für Byte; Datei mit falscher Prüfsumme wird nicht geschrieben;
  vorhandene Datei mit eigenen Änderungen bleibt; Ordner hinter einem Link wird abgelehnt; Rückweg
  nach gescheiterter Probe, nach ungesundem Server und nach einem Begleiter in der
  Neustart-Schleife; Unterbruch mitten im Auftrag und Wiederaufnahme beim Start; nie
  `--remove-orphans`; Update zieht den Begleiter nach (3.3).
- **Server:** Zustände aus 5.1; Operationen nur für Administratoren; 503 ohne Updater.
- **Web:** Karte in vier Zuständen (Storybook), Dialoge, Nachfrage nach dem Hinzufügen genau
  einmal, Weg ohne Updater; e2e mit dem nachgestellten Updater der bestehenden Update-Tests.
- Kein Test startet einen echten Begleiter oder tritt einer Gruppe bei (Konzept 31, 20.2). Das
  Messverbot aus Konzept 31 gilt weiter.

Abnahme: auf dev einschalten (dort läuft der Begleiter heute von Hand, also zuerst ausschalten
über die neue Karte, dann wieder ein), danach als Kandidat auf test, dann produktiv.

## 8. Offene Punkte

| Nr. | Frage | Empfehlung |
|---|---|---|
| O-1 | Soll das Update den Begleiter mit nachziehen (3.3)? | Ja. Der Updater wird ohnehin angefasst, und die Lücke ist bekannt. |
| O-2 | Auffrischen von test und dev (`scripts/env/refresh.sh`) schreibt `COMPOSE_FILE` neu und entfernt den Begleiter, die kopierten Daten haben aber Multicast-Quellen. Soll das Skript den Stand von produktiv übernehmen? | Ja, als kleine Ergänzung der Skripte: Steht die Zusatzdatei auf produktiv in `COMPOSE_FILE`, richtet das Skript sie am Ziel auch ein. Sonst ein Klick nach jedem Auffrischen. |
| O-3 | Schnittstellen in der Verwaltung wählen statt in `.env`? | Nein. Das wäre ein Parameter vom Server an den Updater (Abschnitt 4). Die Vorgabe (Standardroute) passt für den Normalfall. |
| O-4 | Braucht es ein Mockup für Karte und Dialog? | Nein. Karte und Dialog folgen den bestehenden Bauteilen der Fernseh-Einstellungen und der Update-Karte. |

## 9. Entscheide von Marco (20. Dezember 2026, Rückfragen in der Hauptsession)

| Frage | Antwort |
|---|---|
| Wie soll der Begleiter eingeschaltet werden? | «Knopf über den Updater». Nicht gewählt: nur eine geführte Anleitung zum Kopieren. |
| Darf das Einschalten den Server kurz neu starten? | «Ja, mit Hinweis». Nicht gewählt: `compose.yaml` hängt den Ordner bei jeder Installation ein, Einschalten ohne Neustart. |
| Auch ausschalten in der Verwaltung? | «Ja, ein und aus»: Karte mit Zustand und beiden Knöpfen, beim Ausschalten eine Warnung, wenn Multicast-Quellen eingeschaltet sind. |

Eigene Festlegungen dieses Papiers, nicht von Marco entschieden: kein Parameter vom Server (O-3),
Einfügen direkt vor `compose.updater.yaml`, Ablehnung ohne `COMPOSE_FILE` in `.env`, Nachfrage je
Hinzufügen einmal, die offenen Punkte O-1 bis O-4.

## 10. Umfang

Ein Paket, ein Release:

1. Updater: zwei Aufträge, Zustand, Rückweg, Tests; Nachzug beim Update (O-1).
2. Server: Vertrag, zwei Operationen, Zustände, `sites.txt`.
3. Web: Karte, Dialoge, Nachfrage, Hinweise, Texte, Tests.
4. Doku: `docs/INSTALLATION.md` («Fernsehen über Multicast»: Knopf zuerst, Weg von Hand danach),
   `deploy/README.md`, Nachträge zu ADR 0024 und ADR 0059, Konzept 31 Abschnitt 20.2 («Update»,
   «Fehlerbilder»), `CLAUDE.md` Regel 3 (der Updater ruft `docker compose` neu auch für den
   Begleiter auf).

**Bis dahin auf produktiv:** der Weg von Hand aus `docs/INSTALLATION.md`. Wer so einrichtet,
erscheint nach dem Release als «Läuft» mit dem Knopf «Ausschalten», weil `COMPOSE_FILE` dann in
`.env` steht.
