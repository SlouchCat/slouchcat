# Umgebungen: produktiv, test und dev

Slouchcat läuft auf `pve2` (Proxmox, 192.168.1.102) in drei Containern mit festen Rollen
(Konzept 29 `docs/planning/29-drei-umgebungen.md`, Frage 38 in `docs/planning/04-entscheidungen.md`,
ADR 0056 und ADR 0057). Sie ersetzt die frühere Anleitung des Testservers: CT 190 war bis
Konzept 29 Testserver, Abnahmeserver und Server der Familie zugleich.

Die Skripte dazu liegen in `scripts/env/` (Auffrischen, Datei des Ziels, Einspielen auf dev) und
`scripts/proxmox/` (Container anlegen und einrichten). Sie laufen als `root` auf dem Proxmox-Host
oder, `dev-deploy.sh`, auf dem Entwicklungsrechner. Keines fragt etwas Geheimes ab, und keines gibt
den Inhalt einer `.env` aus.

## Die drei Container

| | produktiv | test | dev |
|---|---|---|---|
| Container | CT 190 `slouchcat-prod` (heute noch `slouchcat-nas`) | CT 191 `slouchcat-test` | CT 192 `slouchcat-dev` |
| Zweck | Betrieb, der Server der Familie | Kandidat und Update-Schritt prüfen; Messungen für `docs/perf` (Entscheid F-8) | Unfertiges ansehen und abnehmen, bevor es gemergt ist |
| Image | nur Releases von ghcr.io | nur Releases von ghcr.io | Zweig-Image, auf dem Container gebaut |
| Wechsel der Version | Update-Funktion | Update-Funktion, sonst nur das Auffrischen | `scripts/env/dev-deploy.sh` |
| Update-Kanal, Begleiter | `stable`, ja | `candidate`, ja | keiner, nein |
| Testbetrieb, Name im Kopf | aus, keiner | an, «Test» | an, «Dev» |
| Daten | echt | Kopie von produktiv, vor jedem Kandidaten frisch | Kopie von produktiv, vor jedem neuen Zweig frisch |
| Kerne, `cpuunits`, RAM | 10, 512, 4 GB | 10, 256, 4 GB | 6, 128, 8 GB (baut Images) |
| Wurzelplatte | 64 GB | 64 GB | 96 GB (Images und Bau-Cache) |
| `/srv/media` | eigene Platte `mp0` | die Platte von CT 190, nur lesbar | die Platte von CT 190, nur lesbar |
| `/srv/media/nas` | NAS `mp1`, nur lesbar | NAS `mp1`, nur lesbar | NAS `mp1`, nur lesbar |
| Podcast-Ordner | `mp2`, schreibbar | kein `mp2`: nur lesbar über `mp1` | kein `mp2`: nur lesbar über `mp1` |
| Grafikeinheit | `dev0`, `dev1` | wie CT 190 | wie CT 190 |
| Tägliche Sicherung | ja | nein (Entscheid F-7) | nein |

Test ist so gross wie produktiv, damit Zeiten vergleichbar sind; das kleinere Gewicht (`cpuunits`)
gibt produktiv bei Engpass den Vortritt. Die drei Container haben dieselbe Zuordnung der
Benutzernummern (unprivilegiert, ohne `lxc.idmap`): Benutzer 1000 im Container ist 101000 auf dem
Host, darum gehören kopierte Dateien im Ziel dem richtigen Benutzer. `refresh.sh` prüft das vor
jedem Lauf.

Alle drei sind nur im Heimnetz erreichbar, unter `http://<name>:8096` (Handy- und TV-App erlauben das
über `network_security_config.xml`). Es gibt keinen Eintrag bei Cloudflare und keinen im Nginx Proxy
Manager; `server.slouchcat.com` bleibt bei CT 190. Die Adressen stehen im Abschnitt «Stand». Auf dem
Host zeigt sie `pct exec <id> -- ip -4 -o addr show dev eth0` (`hostname -I` nennt, sobald Docker
läuft, auch dessen Brücke `172.17.0.1`, manchmal zuerst), auf dem Entwicklungsrechner
`getent hosts slouchcat-test slouchcat-dev slouchcat-prod`.

## Wer was darf

| Handlung | dev | test | produktiv |
|---|---|---|---|
| Zweig-Image einspielen | Claude, ohne Marcos Wort | nie | nie |
| Daten auffrischen | Claude, ohne Marcos Wort | Claude, als Teil von Freigabe 1 | ist die Quelle, wird nur gelesen |
| Update einspielen | – | Marco, über die Update-Funktion | Marco, über die Update-Funktion |
| `.env` oder Compose-Dateien ändern | Claude | Claude, mit Ansage | nur auf Marcos Wort |
| Daten ändern, löschen | frei | frei (geht beim Auffrischen verloren) | nur Marco |

«Ohne Marcos Wort» heisst: Es braucht keine Freigabe im Gespräch (Entscheid F-9). Schreibende
Befehle auf dem Proxmox-Host und in den Containern laufen wie bisher über das Terminal-Panel
(`docs/dev/HANDOVER.md`).

Zwei Regeln gelten ohne Ausnahme:

- **Auf produktiv läuft nie mehr ein Zweig-Image.** Die Abnahme vor dem Merge geschieht auf dev.
- **Auf test läuft nie ein Zweig-Image.** Sonst prüft test nicht mehr den Update-Schritt.

## Die drei Riegel

Eine Kopie von produktiv hat dieselben Konten, Schlüssel und Warteschlangen. Ohne Testbetrieb
schickte sie Mail und Push an die Familie, schriebe in Seerr und lüde Podcasts. Eine Firewall als
zweiter Gurt ist abgelehnt (Entscheid F-3); vor dem ersten Job einer Kopie stehen darum drei Riegel,
und jeder erscheint mit dem Gesehenen in der Ausgabe von `refresh.sh`:

1. **Riegel (a), die Datei des Ziels.** `compose.env.yaml` liegt nur im Ziel und nennt
   `SLOUCHCAT_SANDBOX: "on"`, mit festen Werten statt Verweisen auf `.env`. Sie steht als letzte in
   `COMPOSE_FILE` und wird nie kopiert. Fehlt sie oder nennt sie den Schalter nicht, bricht das
   Auffrischen ab, bevor etwas kopiert ist.
2. **Riegel (b), die Marke.** Noch bevor etwas kopiert wird, liegt `config/sandbox-required` im
   Ziel (Eigentümer wie `config/`). Mit der Marke verweigert der Server (ab 1.45.0) den Start ohne Testbetrieb, und
   im Testbetrieb legt er sie selbst nach.
3. **Riegel (c), die Prüfung vor dem Start.** `docker compose config` im Ziel muss für den Dienst
   `slouchcat` `SLOUCHCAT_SANDBOX=on` ausweisen, dazu den Namen des Ziels, das erwartete Image und
   `/media` nur lesbar ohne weitere Einhängung darunter; auf test für Server und Begleiter denselben
   Kanal `candidate` (Befund aus dem Review von Stufe 1), auf dev keinen Begleiter. Sonst startet
   nichts.

Nach dem Start muss `GET /api/v1/healthz` die erwartete Version, `sandbox: true` und den Namen des
Ziels melden; sonst hält das Skript den Stack wieder an und meldet den Fehler. Hinter diesen Riegeln
steht nichts mehr: Versagen alle drei, gehen Mail und Push hinaus (Risiko R-1).

## Ein Ziel anlegen (einmalig je Container)

Was dafür auf dem Host und am Router geschieht, führt Marco selbst aus oder gibt es im
Terminal-Panel frei (Konzept 29, Stufe 2).

**Werkzeuge.** Jedes Skript prüft zu Beginn, ob seine Werkzeuge da sind, und nennt ein fehlendes
mit der Abhilfe, bevor es etwas prüft oder ändert:

| Skript | läuft auf | braucht |
|---|---|---|
| `refresh.sh` | pve2 | `pct`, `zfs`, `rsync`, `jq`, `flock` (util-linux), `realpath` (coreutils), `find`, `awk` |
| `setup-target.sh` | pve2 | `python3`, `realpath`, `stat` |
| `create-container.sh` | pve2 | `pct`, `pveam`, `dpkg`, `awk`, mit `--media-from` auch `pvesm` |
| `dev-deploy.sh` | Entwicklungsrechner | `git`, `jq`, `ssh`, `tar`, Go (`$HOME/.local/bin`) |

Auf pve2 sind sie alle vorhanden (gelesen am 29. November 2026: `rsync`, `jq`, `python3`, `curl`,
`flock`, `pvesm`). In dev braucht `dev-deploy.sh` zusätzlich `flock` und `mktemp` (Debian 13
standard hat beide).

1. **Skripte auf den Host.** `create-container.sh` schiebt `setup-env.sh` (und für das schwache NAS
   `setup-nas.sh` und `testdata/generate-library-tree.py`) in den Container; es braucht darum eine
   Kopie des Repositorys mit diesen Ordnern:

   ```bash
   git archive HEAD scripts/proxmox testdata/generate-library-tree.py | ssh root@192.168.1.102 'rm -rf /root/slouchcat && mkdir -p /root/slouchcat && tar -x -C /root/slouchcat'
   ```

2. **Container anlegen.** Zuerst als Probelauf, der jeden Befehl nur ausgibt, dann scharf.
   `--ssh-key` nennt die Datei mit den öffentlichen Schlüsseln, die sich im neuen Container als
   `root` anmelden dürfen; `/root/.ssh/authorized_keys` des Hosts gibt ihm dieselben Schlüssel wie
   dem Host selbst:

   ```bash
   # auf pve2, als root
   bash /root/slouchcat/scripts/proxmox/create-container.sh --preset test --ssh-key /root/.ssh/authorized_keys --dry-run
   bash /root/slouchcat/scripts/proxmox/create-container.sh --preset test --ssh-key /root/.ssh/authorized_keys
   bash /root/slouchcat/scripts/proxmox/create-container.sh --preset dev --ssh-key /root/.ssh/authorized_keys
   ```

   Die Vorgaben `test` und `dev` setzen die Werte der Tabelle oben: Debian 13, unprivilegiert,
   `nesting=1,keyctl=1`, DHCP auf `vmbr0`, Start mit dem Host, Speicher `local-zfs`, die
   Datenplatte von CT 190 nur lesbar unter `/srv/media`, kein Podcast-Ordner. Grafikeinheit und NAS
   übernehmen sie **wie CT 190**: die Zeilen `dev0` und `dev1` aus `pct config 190`, wie sie dort
   stehen, und die Quelle von dessen `mp1` (heute `/mnt/pve/Medien`) nur lesbar unter
   `/srv/media/nas`. Hat CT 190 keine solche Zeile, bekommt der neue Container keine und das Skript
   sagt es; `--gpu` oder `--nas <pfad>` gehen dann vor. Danach richtet `setup-env.sh` im Container
   Docker mit den Plugins für Compose und Buildx, `curl`, `ca-certificates` und den Ordner
   `/opt/slouchcat/deploy` ein, sonst nichts. Ein Schalter nach der Vorgabe geht ihr vor
   (`--preset dev --memory 12288`). Die Adresse, die das Skript am Ende nennt, ist die
   IPv4-Adresse von `eth0`: Es wartet bis zu 60 s auf sie, auch wenn der Container seine
   IPv6-Adresse schon früher hat (am echten Host nannte es einmal nur diese).

   Drei Dinge daran sind gewählt:
   - Die Platte von CT 190 hängt als **Bind-Mount ihres Host-Pfads** (`pvesm path
     local-zfs:subvol-190-disk-1`, also `/rpool/data/subvol-190-disk-1`) im Ziel, nicht als Volume
     `local-zfs:subvol-190-disk-1`. Ein Bind-Mount gehört nicht zum Container: `pct destroy 191`
     löscht ihn nicht, und die Sicherung nimmt ihn nicht mit. `--media-from` verlangt `--setup env`:
     die Medien eines anderen Containers sind nur lesbar, `setup-nas.sh` scheiterte darauf.
   - `mp0` und `mp1` kommen beide mit `pct create`: Der Ordner `nas` liegt auf der Platte von CT 190
     schon, und Proxmox hängt die Einhängepunkte in der Reihenfolge ihrer Nummern ein. Nach dem
     Start prüft das Skript mit `findmnt`, dass beide nur lesbar sind. (Nur auf einer neuen
     Datenplatte, beim schwachen NAS, muss der Ordner erst angelegt werden; dort folgt `mp1` mit
     `pct set` und einem Neustart.)
   - Nummern: ohne `--force-vmid` nimmt es nur 191 und 192; 190 verweigert es immer, auch als
     `0190`. Einen Vorgabenamen gibt es nicht mehr (Entscheid F-5): ohne `--hostname` und ohne
     Vorgabe bricht es ab.

3. **Namen im Router.** Feste Adresse (DHCP-Zuordnung) und fester Name `slouchcat-test` bzw.
   `slouchcat-dev` im DNS der OPNsense (Unbound). Erst anlegen, dann abfragen: Unbound merkt sich
   «gibt es nicht» bis zu 30 Minuten; `unbound-control -c /var/unbound/unbound.conf flush_zone
   <zone>` leert das. Erscheinen die Namen nicht von selbst, trägt Marco sie ein.

4. **Datei des Ziels schreiben** (Riegel a), einmal und wieder, wenn sich die Adresse ändert:

   ```bash
   ssh root@192.168.1.102 'bash -s -- test --public-url http://slouchcat-test:8096' < scripts/env/setup-target.sh
   ssh root@192.168.1.102 'bash -s -- dev --public-url http://slouchcat-dev:8096' < scripts/env/setup-target.sh
   ```

   Das Skript schreibt `/opt/slouchcat/deploy/compose.env.yaml` über den Host-Pfad der Wurzelplatte
   (Eigentümer root des Containers, Modus 0644) und gibt die Datei aus. Inhalt für test:
   `SLOUCHCAT_SANDBOX: "on"`, `SLOUCHCAT_INSTANCE_NAME: "Test"`, `SLOUCHCAT_PUBLIC_URL`,
   `SLOUCHCAT_WORKERS: "1"` (Last auf dem NAS, Risiko R-5) und `SLOUCHCAT_UPDATE_CHANNEL:
   "candidate"` beim Server und beim Dienst `updater`. Dev bekommt keinen Kanal und keinen Eintrag
   für den Begleiter. Die Adresse muss `http` oder `https`, ein Name oder eine IPv4-Adresse und
   höchstens ein Port sein, nichts sonst. `SLOUCHCAT_PUBLIC_URL` aus der Umgebung geht der
   gespeicherten Einstellung vor; so nennt keine Seite von test die Adresse von produktiv.

   Der Container darf dabei laufen. Damit root im Container `/opt` oder den Ordner `deploy` nicht
   zwischen Prüfung und Schreiben gegen einen Link nach produktiv tauschen kann, folgt das Schreiben
   keinem Link: `python3` öffnet jeden Ordner des Pfads mit `O_NOFOLLOW` und legt die Datei im
   zuletzt geöffneten an (`openat`, `renameat`). Ein Link irgendwo auf dem Weg wird abgelehnt, und
   nichts wird geschrieben.

5. **Erstes Auffrischen mit `--target-version`.** Erst 1.45.0 kennt den Testbetrieb. Solange
   produktiv unter 1.45.0 steht, bricht `refresh.sh` ohne Schalter ab, bevor es etwas kopiert, und
   der Aufruf lautet (zum Weg, der eine abgerissene Verbindung übersteht, siehe «Auffrischen»):

   ```bash
   ssh root@192.168.1.102 'bash -s -- test --target-version 1.45.0' < scripts/env/refresh.sh
   ssh root@192.168.1.102 'bash -s -- dev --target-version 1.45.0' < scripts/env/refresh.sh
   ```

   Dann setzt das Skript `SLOUCHCAT_VERSION` und `SLOUCHCAT_UPDATER_VERSION` in der `.env`
   **des Ziels** auf 1.45.0, nie in der Quelle. Eine Zielversion unter der von produktiv lehnt es
   ab: ein älterer Server auf einer neueren Datenbank. Steht produktiv auf 1.45.0 oder später,
   entfällt der Schalter; die Kopie läuft dann mit der Version von produktiv. Die Ausgabe sagt in
   Schritt 2, welcher Fall gilt.

6. **Sicherung.** Siehe «Sicherung: CT 191 und CT 192 ausnehmen» unten.

## Auffrischen

```bash
ssh root@192.168.1.102 'bash -s -- test --dry-run' < scripts/env/refresh.sh  # nur prüfen
ssh root@192.168.1.102 'bash -s -- test' < scripts/env/refresh.sh            # oder dev
```

Das Skript ist eine Datei, die nichts nachliest; so lässt es sich über `ssh … bash -s` vom
Entwicklungsrechner aus starten. `--help` zeigt die Schalter. Es läuft nie zweimal gleichzeitig:
test und dev teilen die eine Sperre `/run/slouchcat-refresh.lock`, ein Auffrischen von dev wartet
also nicht, sondern bricht ab, solange test aufgefrischt wird, und umgekehrt.

**Gegen eine abgerissene Verbindung** läuft das Auffrischen am besten als eigene Einheit auf dem
Host; dann endet es auch, wenn die ssh-Verbindung oder der Entwicklungsrechner wegfällt. Die
Ausgabe steht im Journal (sie enthält nichts Geheimes):

```bash
ssh root@192.168.1.102 'cat >/root/slouchcat-refresh.sh' < scripts/env/refresh.sh
ssh root@192.168.1.102 'systemd-run --unit=slouchcat-refresh --collect bash /root/slouchcat-refresh.sh test --target-version 1.45.0'
ssh root@192.168.1.102 'journalctl -u slouchcat-refresh -f -o cat'   # mitlesen; Ctrl-C beendet nur das Lesen
```

`--target-version 1.45.0` braucht es, solange produktiv unter 1.45.0 steht; der Schalter entfällt,
sobald produktiv 1.45.0 oder später fährt.

Reisst die Verbindung beim Weg über `bash -s` ab, ist das kein Schaden mehr: Das Skript ignoriert
`SIGPIPE`, keine Ausgabe ist für den Fortgang nötig, und es läuft zu Ende oder räumt beim Abbruch
auf (Stack des Ziels aus, Schnappschuss gelöscht, Ziel-Container wieder gestartet, die Riegel
bleiben). Wie weit es kam, zeigt dann nur `pct exec <id> -- curl -fsS
http://127.0.0.1:8096/api/v1/healthz`; im Zweifel einfach noch einmal laufen lassen.

Die Schritte tragen die Nummern aus Abschnitt 10.2 des Papiers:

1. **Quelle:** CT 190 nutzt `subvol-190-disk-0` als Wurzelplatte und die übliche Zuordnung der
   Benutzernummern; produktiv antwortet auf `healthz` (`pct exec 190 -- curl …`) mit einer Version
   `X.Y.Z` (ohne führende Nullen), und die `.env` nennt dieselbe; `updater/state.json` nennt keine
   laufende Installation (`checking`, `backing_up`, `pulling`, `verifying`, `restarting`,
   `waiting`, auch kein Zurücknehmen) und `updater/server.json` derselben Version hat
   `migratedAt`, es läuft also keine Migration. Die `.env` von produktiv muss aus Zeilen
   `NAME=wert` bestehen: Windows-Zeilenenden und Zeilen mit `export` lehnt das Skript mit genau
   dieser Begründung ab; ein Kommentar nach einem Wert in Anführungszeichen (`NAME="wert" # …`) ist
   in Ordnung. Nennt die `.env` einen Kanal ausser leer oder `stable`, warnt es (Risiko R-7) und
   macht weiter. Liegt noch ein Schnappschuss `…@slouchcat-refresh-*` von produktiv (ein Lauf,
   der hart beendet wurde: `SIGKILL`, Absturz des Hosts; die Sperre ist gehalten, also läuft kein
   anderer), warnt es mit dem Befehl `zfs destroy <name>` je Schnappschuss und macht weiter; es
   löscht ihn nicht selbst, weil es nur löscht, was es im selben Lauf angelegt hat. Auch
   `--dry-run` zeigt die Warnung.
2. **Ziel:** Container läuft, Docker antwortet, Riegel (a), die Compose-Dateien aus `COMPOSE_FILE`
   von produktiv sind Namen `compose*.yaml` ohne Pfad und keine Sicherung des Updaters (`*bak*`),
   der Podcast-Ordner (`PODCAST_DIR`) liegt unter `MEDIA_DIR` und `PODCAST_TARGET` ist derselbe
   Pfad unter `/media`, das Ziel sieht ihn dort; genug Platz (Grösse von `config/` und dem
   kopierten Teil von `cache/` plus 5 GiB Rand, gegen freien Platz plus die alte Kopie); die
   Versionsregel von oben. Für test muss produktiv den Begleiter nutzen. Dazu die erste
   **Wegprüfung** (siehe unten).
3. Stack im Ziel anhalten (`docker compose down`; ein Ziel ohne Stack ist in Ordnung), prüfen, dass
   **gar kein** Container mehr läuft (sonst nennt das Skript ihn und bricht ab), dann den
   **Ziel-Container selbst anhalten** (`pct shutdown`, sonst `pct stop`). Bis Schritt 7 läuft darin
   nichts, das an den Dateien drehen könnte.
4. ZFS-Schnappschuss `rpool/data/subvol-190-disk-0@slouchcat-refresh-<ziel>-<UTC-Zeit>`. Das Skript
   vergleicht danach `.env` und Updater-Dateien im Schnappschuss mit dem Geprüften: Hat produktiv
   dazwischen etwas geändert, bricht es ab. Der Schnappschuss wird auf jedem Weg hinaus wieder
   gelöscht (auch bei Abbruch und Fehler); lässt er sich nicht löschen, nennt das Skript den Befehl
   dafür.
5. **Zuerst die Marke** `config/sandbox-required` (Riegel b; `config/` wird dafür nötigenfalls mit
   dem Eigentümer von `config/` in produktiv angelegt, also Benutzer 1000 des Containers), dann
   `rsync -a --delete --delete-excluded --numeric-ids` aus dem Schnappschuss in den Host-Pfad des
   Ziels (`/rpool/data/subvol-<id>-disk-0/opt/slouchcat/deploy`): `config/` ohne `restore/` (die
   Marke schützt ein Filter), `cache/` ohne `transcode`, `trickplay-session` und `radio`
   (`cache/downloads` kommt mit). `--delete` gilt nur in `config/` und `cache/`, und
   `--delete-excluded` räumt dort auch die ausgenommenen Ordner einer früheren Kopie weg. Die
   `.env` von produktiv kommt nur unter dem Namen `.env.refresh-incoming` an. `rsync` läuft mit
   tiefster CPU-Priorität (`nice -n 19`), weil produktiv aus demselben Pool liest. Dazu bittet es
   mit `ionice -t -c3` um die Leerlauf-Klasse für Ein- und Ausgabe, wenn der Host `ionice` hat;
   ZFS teilt seine Ein- und Ausgabe aber selbst ein und übergeht diese Klasse höchstwahrscheinlich.
   Gedrosselt wird das Lesen und Schreiben auf dem Pool also nicht, nur die Rechenzeit.
6. In `.env.refresh-incoming`: `COMPOSE_FILE` ist die Liste von produktiv ohne
   `compose.podcasts.yaml`, für dev auch ohne `compose.updater.yaml`, mit `compose.env.yaml`
   zuletzt; die Zielversion, wenn `--target-version` gegeben ist; `COMPOSE_PROFILES` (das Profil
   `https` startete Caddy und fragte Zertifikate für die Domäne von produktiv an) und
   `COMPOSE_PROJECT_NAME` fallen weg, die Ausgabe sagt es; das Projekt heisst immer wie in
   `compose.yaml`. Geändert wird zeilenweise, Eigentümer und Modus bleiben, ausgegeben wird nur
   `COMPOSE_FILE` und die Version. Dann `updater/` des Ziels leeren (für test bleibt der Ordner,
   Modus 0700, ohne `state.json`, `server.json`, `self-update.json` und Token: der Begleiter dort
   legt seinen Zustand neu an, statt beim Start eine alte Phase wiederherzustellen; auf dev wird ein
   vorhandenes `updater/` ebenso geleert), die eigenen `.env.bak-*` und `compose*.yaml.bak-*` des
   Ziels löschen, dann ersetzt `.env.refresh-incoming` in einem Schritt (`mv`) die `.env`, und erst
   danach kommen die Compose-Dateien, und zwar nur die, die `COMPOSE_FILE` **des Ziels** nennt
   (ohne `compose.env.yaml`, die dem Ziel gehört). Eine Datei aus der Liste von produktiv, die das
   Ziel auslässt (`compose.podcasts.yaml`, auf dev auch `compose.updater.yaml`), löscht das Skript
   im Ziel, wenn eine frühere Kopie sie dort liess, mit derselben Wegprüfung wie die übrigen
   Löschungen. Dass jede Datei aus der Liste von produktiv in der Quelle besteht, prüft es weiter
   für alle.
7. Schnappschuss löschen, Ziel-Container starten, auf Docker warten, prüfen, dass kein Container von
   selbst angelaufen ist.
8. Riegel (c), dazu der Projektname `slouchcat`.
9. `docker compose up -d` (zieht die Images), dann bis zu 10 Minuten auf `healthz` warten: Ein
   erster Start mit 3 GB Datenbank und Migrationen kann Minuten brauchen. Scheitert `up`, zeigt
   das Skript die Meldungen von Compose nicht (sie können Werte aus der `.env` enthalten), sondern
   nennt den Befehl, der sie im Ziel zeigt, ohne etwas zu starten (`docker compose up --no-start`).
10. Nachprüfung: Version, `sandbox: true`, Name. Wo das Papier «Version von produktiv» sagt,
    gilt: Solange `--target-version` im Spiel ist, meldet die Kopie die Zielversion, beim ersten
    Auffrischen also 1.45.0, während produktiv 1.44.1 meldet. Ohne den Schalter ist es die
    Version von produktiv. Nach `dev-deploy.sh` meldet dev den Tag des Zweigs
    (`<zweig-kurzform>-<kurzer sha>`).

Am Ende steht eine Zusammenfassung: Version der Quelle und des Ziels, die drei Riegel mit dem
Gesehenen, die Antwort von `healthz`, die kopierten Grössen und die Dauer.

**Wegprüfung.** Root im Ziel (auf test über den Docker-Socket des Begleiters erreichbar) könnte
`/opt/slouchcat/deploy/config` oder `/opt` durch einen Link nach `/rpool/data/subvol-190-disk-0/…`
ersetzen; root auf dem Host folgte ihm, und `rsync --delete` schriebe in produktiv. Darum prüft
das Skript in Schritt 2 und dann **unmittelbar vor jedem Schreiben**, dass jeder Pfad, in den es
schreibt (der Ordner `deploy`, `config`, `cache`, `updater`, der Ordner der Marke), mit
`realpath -e` auf sich selbst unter der Wurzelplatte des Ziels zeigt, also kein Teil davon ein
Link ist. Weil der Container dabei angehalten ist, kann drinnen nichts zwischen Prüfung und
Schreiben tauschen. `rsync -a` folgt Links im Ziel ohnehin nicht (kein `-K`, kein
`--keep-dirlinks`), es ersetzt sie; massgeblich ist der Zielpfad selbst, und den prüft das
Skript. Findet es einen Link, schreibt es nichts, nennt ihn und den Befehl `namei -l <pfad>` zum
Nachsehen.

- `--dry-run` macht die Prüfungen der Schritte 1 und 2 und zeigt, was 3 bis 10 täten; es ändert
  nichts, auch keinen Schnappschuss.
- `--no-start` macht die Schritte 1 bis 8 und hält dann an; der Stack des Ziels bleibt aus, der
  Container läuft. `dev-deploy.sh` braucht das.
- **Nicht kopiert** werden `updater/` (Token, Zustand), die drei Cache-Ordner, `config/restore/`
  (eine dort bereitgelegte Wiederherstellung liefe sonst im Ziel an), `compose.env.yaml`,
  `compose.podcasts.yaml` (auf dev auch `compose.updater.yaml`), obwohl sie in `COMPOSE_FILE` von
  produktiv stehen, die
  `.env.bak-*` und `compose*.yaml.bak-*` und alles übrige im Ordner `deploy/` (etwa
  `design-alt.sh`). `compose.ct.yaml` von CT 190 (setzt `build` zurück und das Textformat des
  Logs) kommt als Teil von `COMPOSE_FILE` unverändert mit.
- Produktiv läuft während des Auffrischens weiter und wird nur gelesen: kein Schreiben in CT 190,
  kein `docker` dort, keine Änderung der `.env`, kein Neustart; auf dem Host nur der eine
  Schnappschuss mit dem eigenen Namen, nie ein Rollback.

## Einspielen auf dev

```bash
scripts/env/dev-deploy.sh <zweig oder commit> [--replace] [--keep-data] [--target-version X.Y.Z] [--dry-run]
```

Läuft auf dem Entwicklungsrechner in einem Checkout (braucht git, jq, Go und `task
testdata:media`) und spricht per ssh **nur mit dem Host** (`SLOUCHCAT_PVE_HOST`, Vorgabe
`root@192.168.1.102`). Jeder Befehl für dev läuft dort als `pct exec 192 -- …`, an die Nummer
gebunden, auch das Archiv für den Bau geht diesen Weg. Eine eigene Adresse von dev gibt es nicht
mehr (früher `SLOUCHCAT_DEV_CT`): Ein Tippfehler oder ein veralteter Name, der auf produktiv
zeigt, hätte dort `docker compose down` ausgeführt und die `.env` umgeschrieben. Ablauf:

1. **Auflösen:** Zweig oder Commit zu einem Commit. Das Image heisst
   `ghcr.io/slouchcat/slouchcat:<zweig-kurzform>-<kurzer sha>` (für einen blossen Commit
   `commit-<kurzer sha>`) und trägt denselben Text als `VERSION`. Das ist keine semantische
   Version, darum führt die Verwaltung es als Entwicklungsstand und bietet kein «Installieren» an
   (`isRelease` in `server/internal/admin/update.go`). `git describe` wird nicht benutzt; ein Zweig,
   dessen Name wie eine Version beginnt, bekommt die Vorsilbe `b-`.
2. **Dev und Belegung**, vor allem Teuren und vor der ersten Änderung: Über den Host liest das
   Skript `compose.env.yaml` von CT 192; nennt sie nicht `SLOUCHCAT_INSTANCE_NAME: "Dev"` und
   `SLOUCHCAT_SANDBOX: "on"` oder nennt sie einen Kanal, bricht es ab, ohne etwas zu ändern. Dann
   die Belegung `/opt/slouchcat/deploy/dev-occupancy.json` (Zustand, Zweig, Commit, Image, seit,
   wer; wer aus `SLOUCHCAT_DEV_WHO` oder `git config user.name`):
   - `running` mit einem anderen Zweig verlangt `--replace`;
   - `pending` (ein anderer Lauf ist dran oder ist gestorben) verlangt `--replace`;
   - `stopped` (ein früherer Lauf ist gescheitert, dev steht still) nimmt jeden Zweig;
   - `--keep-data` nur, wenn derselbe Zweig `running` ist.

   Danach **belegt** das Skript dev mit `pending`. Gelesen und geschrieben wird unter einer Sperre
   in dev (`flock` auf `dev-occupancy.json.lock`, nur für die Dauer des einen Befehls, kein Prozess
   bleibt stehen) und nur, wenn die Datei noch das Gelesene enthält. Zwei Sitzungen können dev so
   nicht beide nehmen; die zweite erfährt, dass sich die Belegung geändert hat.
3. **Wächter 1 und 2 für genau diesen Commit:** `git archive` in einen leeren Ordner, dort im
   `server/` `go test ./... -run '^TestSandbox' -count=1`. Beim Bau geprüft: Ausser dem Commit
   braucht der Lauf nur die erzeugten Testmedien (`testdata/media`, nicht in git); das Skript legt
   einen Link auf `testdata/media` des Checkouts (oder des Haupt-Checkouts) in den Export. Das
   eingebettete Web-Build braucht nichts, `server/internal/webassets/dist/.gitkeep` ist im Commit.
   Ohne die Medien scheitern vier Tests in `internal/library`. Rot, oder fehlen
   `TestSandboxHasATestPerRow` und `TestSandboxCoversEveryOutwardSite` (ein Zweig vor Stufe 1):
   nichts wird gebaut oder eingespielt. Das Protokoll liegt in einer Datei von `mktemp`
   (`$TMPDIR/slouchcat-dev-deploy-<tag>.XXXXXX.log`); sie bleibt nur, wenn die Wächter rot waren.
4. **Bauen auf dev** aus `git archive` (`/root/build-<tag>`, danach gelöscht).
5. **Daten:** `refresh.sh dev --no-start` über den Host, jedes Mal, ausser derselbe Zweig bleibt und
   der Aufruf nennt `--keep-data` (dann hält das Skript nur den Stack an). Solange produktiv vor
   1.45.0 steht, braucht es `--target-version 1.45.0`, das an `refresh.sh` weitergeht.
   Gesendet wird das `refresh.sh` **des Checkouts**, nicht das des eingespielten Commits, und das
   mit Absicht: Das Auffrischen ist Infrastruktur, der Commit ist die Fracht. Die Wächter dagegen
   kommen aus dem eingespielten Commit selbst; die eigene Prüfung des Skripts, dass beide
   Wächtertests liefen und grün waren, ist das Tor.
6. `SLOUCHCAT_VERSION=<tag>` in der `.env` von dev, dann Riegel (b) und (c) mit dem Image des
   Zweigs. Weil mit `--keep-data` kein Auffrischen läuft, ist das die einzige Prüfung; sie verlangt
   darum dasselbe wie Riegel (c) von `refresh.sh`: Testbetrieb an, Name «Dev», das Image, kein
   Begleiter, **kein Update-Kanal**, `/media` nur lesbar und **nichts weiter darunter**, Projekt
   `slouchcat`.
7. Start und `healthz`: Version gleich dem Tag, `sandbox: true`, Name «Dev»; sonst wieder anhalten.
8. Belegung `running` schreiben.
9. Ältere Zweig-Images von uns entfernen (Images mit Version `X.Y.Z` und das laufende bleiben).

**Reihenfolge, entschieden beim Bau:** Gebaut wird vor dem Auffrischen, damit ein Fehler im Bau
dev unberührt lässt. Das Auffrischen startet nichts (`--no-start`); dev startet erst mit dem
Zweig-Image, dessen Wächter grün waren. Dazwischen steht in der `.env` von dev die Version aus dem
Auffrischen, die die Versionsregel von `refresh.sh` erfüllt (mindestens 1.45.0, mit Testbetrieb):
Auch ein Start von Hand in dieser Lücke liefe im Testbetrieb.

Der Stack auf dem Entwicklungsrechner (Port 8096) bleibt die schnellste Schleife. Dev ist für das,
was er nicht kann: echte Daten, NAS, Grafikeinheit und Marco am Handy.

## Wenn etwas schiefgeht: Abbruch und Wiederaufnahme

Jedes Skript sagt bei einem Abbruch in einer Zeile `FAIL`, was es gesehen hat und was zu tun ist;
bricht ein Befehl unerwartet ab, nennt es die Zeile und den Befehl (ohne dessen Argumente).

- **`refresh.sh`** hinterlässt nach einem Fehler, einem Ctrl-C oder einer abgerissenen Verbindung:
  den Stack des Ziels aus, den Ziel-Container wieder gestartet, keinen Schnappschuss von uns (sonst
  steht der Befehl `zfs destroy …` in der Ausgabe), keine `.env.refresh-incoming` und keine
  temporären Dateien. Die Marke liegt in `config/`, sobald Schritt 5 begonnen hat, und die `.env`
  des Ziels ist entweder die alte (aus dem letzten Auffrischen, mit Testbetrieb) oder die neue,
  fertig umgeschriebene, nie die rohe von produktiv. `config/` und `cache/` können halb kopiert
  sein. Ein zweites Ctrl-C während des Aufräumens bricht das Aufräumen nicht ab. **Abhilfe:
  einfach noch einmal laufen lassen**; es beginnt jedes Mal bei Schritt 1. Ist der Host
  abgestürzt, startet `onboot` den Container wieder; läuft er nicht, sagt Schritt 2 das mit dem
  Befehl `pct start <id>`. Wird `refresh.sh` hart beendet (`SIGKILL`, Absturz des Hosts), räumt
  niemand auf, und der Schnappschuss von produktiv bleibt stehen; der nächste Lauf nennt ihn in
  Schritt 1 mit dem Befehl `zfs destroy …`, löscht ihn aber nicht selbst.
- **`dev-deploy.sh`** gibt die Belegung zurück, wie sie war, wenn es vor Schritt 5 scheitert
  (Wächter rot, Bau gescheitert): dev wurde nicht berührt. Scheitert es ab Schritt 5, steht der
  Stack von dev still, und die Belegung sagt `stopped` mit dem Grund (`reason`); der nächste Lauf
  braucht dafür kein `--replace`. Reisst die eigene ssh-Verbindung ab, während das Auffrischen
  läuft, läuft `refresh.sh` auf dem Host zu Ende oder räumt auf wie oben; dev steht dann still,
  mit den Riegeln an ihrem Platz, und die Belegung sagt `pending`. Der zweite Lauf mit `--replace`
  repariert das; meldet er «another refresh runs», läuft das erste Auffrischen noch: warten, dann
  wieder.
- **`create-container.sh`**: Scheitert es nach `pct create` (keine IPv4-Adresse an `eth0`, eine
  Einhängung nicht nur lesbar), besteht der Container und läuft, aber ohne Einrichtung. Die
  Meldung nennt den Weg: ansehen (`pct exec <id> -- ip addr`) oder entfernen (`pct stop <id>; pct destroy <id>`) und neu
  anlegen. Ist eine Einhängung schreibbar, den Container zuerst anhalten.
- **`setup-target.sh`** schreibt die Datei ganz oder gar nicht; noch einmal laufen lassen genügt.
- **test und dev teilen eine Sperre** für das Auffrischen. Ein zweites Auffrischen, auch für das
  andere Ziel, bricht sofort ab und sagt es.

## Gegenproben

Abschnitt 14 des Papiers (Stufe 2) verlangt drei Gegenproben: Jeder Riegel muss einmal sichtbar
greifen. Die Beispiele nehmen test (CT 191); für dev gilt dasselbe mit 192, `dev` und
`http://slouchcat-dev:8096`. Die Befehle auf `pve2` laufen als root, die mit `ssh … <
scripts/env/…` auf dem Entwicklungsrechner im Checkout. `--target-version 1.45.0` braucht es,
solange produktiv unter 1.45.0 steht. Keine der drei Proben schickt etwas hinaus oder schreibt in
produktiv: (a) bricht vor jeder Änderung ab, (b) startet nichts, (c) läuft ohne Netz und liest
`config/` nur.

### a. `compose.env.yaml` fehlt: das Skript bricht ab

```bash
# auf pve2: zuerst den Stack anhalten (ohne die Datei ginge docker compose down nicht mehr),
# dann die Datei beiseitelegen
pct exec 191 -- bash -c 'cd /opt/slouchcat/deploy && docker compose down'
pct exec 191 -- mv /opt/slouchcat/deploy/compose.env.yaml /root/compose.env.yaml.gegenprobe
# auf dem Entwicklungsrechner: Probelauf, dann ein echter Lauf
ssh root@192.168.1.102 'bash -s -- test --target-version 1.45.0 --dry-run' < scripts/env/refresh.sh
ssh root@192.168.1.102 'bash -s -- test --target-version 1.45.0' < scripts/env/refresh.sh
```

Zu sehen ist beide Male in Schritt 2 die Zeile `FAIL  bolt (a): CT 191 has no compose.env.yaml
(scripts/env/setup-target.sh test --public-url ...); nothing copied`, Exit-Code 1. Weil das vor
Schritt 3 geschieht, ist nichts angehalten, kein Schnappschuss angelegt, nichts kopiert und nichts
gestartet. Zurück:

```bash
ssh root@192.168.1.102 'bash -s -- test --public-url http://slouchcat-test:8096' < scripts/env/setup-target.sh
ssh root@192.168.1.102 'pct exec 191 -- rm /root/compose.env.yaml.gegenprobe'
```

Danach startet ein gewöhnliches Auffrischen test wieder.

### b. `docker compose config` weist den Schalter nicht aus: nichts startet

Riegel (a) sucht in `compose.env.yaml` eine eingerückte Zeile, die genau
`SLOUCHCAT_SANDBOX: "on"` lautet, gleich wo in der Datei. Riegel (c) liest dagegen, was Compose für
den Dienst `slouchcat` ausrechnet. Die kleinste Datei, die (a) besteht und an (c) scheitert, steckt
die Zeile in ein Erweiterungsfeld:

```yaml
x-gegenprobe: |
  SLOUCHCAT_SANDBOX: "on"
```

Sie besteht (a), weil die zweite Zeile eingerückt ist und genau so lautet. Sie scheitert an (c),
weil Compose oberste Felder mit `x-` nicht auswertet und `|` die Zeile zu blossem Text macht; der
Wert für den Server kommt dann aus `compose.yaml` (`${SLOUCHCAT_SANDBOX:-}`), und die `.env` der
Kopie nennt keinen, also ist er leer. Belegt mit `docker compose config` (Compose 5.8.0) gegen
`deploy/compose.yaml` und mit Fall 25 von `scripts/env/refresh.test.sh`. Einlegen, im Container
als root:

```bash
# auf pve2
pct enter 191
cd /opt/slouchcat/deploy && docker compose down
cat > compose.env.yaml <<'EOF'
x-gegenprobe: |
  SLOUCHCAT_SANDBOX: "on"
EOF
exit
```

Dann ein echter Lauf (`ssh root@192.168.1.102 'bash -s -- test --target-version 1.45.0' <
scripts/env/refresh.sh`). Er **kopiert zuerst** (Schritte 3 bis 7: Marke, Daten, `.env`,
Compose-Dateien, Container wieder gestartet) und hält in Schritt 8 an: `FAIL  bolt (c): docker compose config shows
SLOUCHCAT_SANDBOX=- for the server, not on; nothing started` (das `-` steht für den leeren Wert),
Exit-Code 1. Der Stack bleibt aus; startete ihn jemand von Hand, verweigerte der Server den Start,
weil die Marke liegt (Probe c). Zurück stellt `setup-target.sh` die echte Datei her (Befehl wie bei
a); danach ein gewöhnliches Auffrischen.

### c. Die Marke liegt, der Schalter fehlt: der Server verweigert den Start

Der Stack des Ziels muss aus sein (etwa gleich nach Probe b, sonst `docker compose down` wie
oben), und `config/sandbox-required` muss liegen (nach jedem Auffrischen der Fall). Dann einmal
das Image der Kopie, ohne Netz, mit `config/` der Kopie **nur lesbar** und ohne
`SLOUCHCAT_SANDBOX` (kein `-e`, keine `--env-file`). Das Image ist das aus `SLOUCHCAT_VERSION` der
`.env` des Ziels, beim ersten Auffrischen `1.45.0`:

```bash
# auf pve2
pct exec 191 -- docker run --rm --network none \
  -v /opt/slouchcat/deploy/config:/config:ro \
  ghcr.io/slouchcat/slouchcat:1.45.0 serve
echo "exit $?"
```

Zu sehen: nach der Zeile `starting slouchcat` eine Zeile mit `"level":"ERROR"`,
`"msg":"refusing to start"` und `"err":"the config directory carries the marker of a copy
(/config/sandbox-required): the server starts only with SLOUCHCAT_SANDBOX=on"`, dann `exit 2`.
Aus dem Code (`server/cmd/slouchcat/main.go`, `serve` und `checkSandbox`;
`server/internal/config/config.go`, `CheckSandboxMarker`): Die Prüfung ist das Erste nach der
Zeile `starting slouchcat`, vor dem Öffnen der Datenbank, vor dem Eintrag für den Begleiter und
vor der Warteschlange; `config.Load` davor liest nur die Umgebung und schreibt nichts. `--network none`
und `:ro` machen die Probe auch dann harmlos, wenn der Riegel versagte: Der Server könnte weder
senden noch etwas in `config/` ändern. `--rm` entfernt den Container und sein anonymes
`/cache`-Volume. Zurückzustellen ist nichts; ein gewöhnliches Auffrischen startet test wieder.

## Sicherung: CT 191 und CT 192 ausnehmen

Der tägliche Auftrag `backup-3fdb4170-c29c` (21:00, Speicher `Backup`) sichert mit `all 1` alle
Container auf `pve2`. Er bekommt die zwei Nummern als Ausnahme (Entscheid F-7); später angelegte
Container sichert er weiter mit, weil `all 1` bleibt. Erst die Einstellung sichern, dann ändern,
dann prüfen:

```bash
# auf pve2, als root
cp /etc/pve/jobs.cfg /root/jobs.cfg.vor-ausnahme-191-192
pvesh get /cluster/backup/backup-3fdb4170-c29c --output-format json-pretty
pvesh set /cluster/backup/backup-3fdb4170-c29c --exclude 191,192
pvesh get /cluster/backup/backup-3fdb4170-c29c --output-format json-pretty   # all 1, exclude 191,192
```

Die Bind-Mounts der Medien gehören ohnehin nicht zur Sicherung eines Containers.

## CT 190 umbenennen

CT 190 heisst `slouchcat-prod` (Entscheid F-5); seine Adresse bleibt. Vorher klären, was am alten
Namen `slouchcat-nas` hängt (Abschnitt 18, Punkt 14): DNS-Eintrag und feste Zuordnung im Router,
SSH-Einstellungen auf dem Entwicklungsrechner, Skripte unter `.omc/`. Im Repository nennen ihn nur
noch frühere Messberichte in `docs/perf/` und der Verlauf in `docs/dev/CURRENT_STATUS.md`; sie
bleiben, wie sie sind.

```bash
# auf pve2, als root; Marco wählt den Zeitpunkt
pct set 190 --hostname slouchcat-prod   # wirkt im Container ab dem nächsten Start
```

Proxmox schreibt den Namen beim Start in den Container; bis zum nächsten Neustart von CT 190 heisst
er drinnen noch wie vorher. Danach den Namen im DNS des Routers nachziehen und prüfen, dass
`http://slouchcat-prod:8096` und `server.slouchcat.com` wie vorher antworten. Kein Skript macht das.

## Was bei Marco bleibt

- **Produktiv heben:** CT 190 mit der Update-Funktion auf 1.45.0 oder später. Erst dann entfällt
  `--target-version` beim Auffrischen.
- **Aufräumen von CT 190** (einmalig, mit dem Wechsel der Rolle; kein Skript tut es):
  - Zweig-Images (`docker images ghcr.io/slouchcat/slouchcat`, alles ausser Versionen `X.Y.Z`),
  - die Bauordner `/root/build-*`,
  - `design-alt.sh` und `design-neu.sh`,
  - alte `.env.bak-*` in `/opt/slouchcat/deploy`,
  - das Image `slouchcat:m10` der Messungen für 1.0 (rund 0,5 GB, `docker rmi slouchcat:m10`).
  - `SLOUCHCAT_BROWSE_ROOTS=/` bleibt (Marcos Wunsch vom 25. Oktober 2026).
- **Umbenennen** von CT 190 (Abschnitt oben).
- **Namen im Router** für `slouchcat-test`, `slouchcat-dev` und `slouchcat-prod`, falls sie nicht
  von selbst erscheinen.
- Die Befehle auf dem Host freigeben oder selbst ausführen: Container anlegen, Einhängepunkte,
  Sicherungsauftrag.

## Vor dem ersten echten Lauf zu prüfen

Die Skripte sind nur gegen Attrappen geprüft (`scripts/env/*.test.sh`,
`scripts/proxmox/create-container.test.sh`, in `task ci:workflows`, dazu `shellcheck -x`). Am
echten Host erst zu belegen (Abschnitt 18 des Papiers): ob `pct create` den Bind-Mount von
`subvol-190-disk-1` nur lesbar annimmt und der NAS-Ordner darunter sichtbar bleibt (Punkt 2), ob
beide neuen Container dieselbe Zuordnung der Benutzernummern haben (Punkt 3), dass
`compose.ct.yaml` für test und dev unverändert gilt (Punkt 4), wann Jobs der Kopie wieder anlaufen
(Punkt 7), wie lange das erste und die folgenden Auffrischen dauern (Punkt 8) und die Last auf dem
NAS mit drei Instanzen (Punkt 10). Jedes Skript hat dafür einen Probelauf (`--dry-run`).

Wo die Attrappen von den echten Programmen abweichen können, ist am echten Host nachzusehen:

1. **`docker compose config --format json`**: Die Attrappe ist aus den Erwartungen der Skripte
   gebaut (Befund M-3). Zu prüfen: oberstes Feld `name`, `services.<dienst>.environment` als
   Objekt (nicht als Liste), `volumes[].target` und `volumes[].read_only` für die Medien.
2. **`pct shutdown <id> --timeout 120`, `pct stop`, `pct start`** und die Ausgabe von `pct status`
   (`status: stopped`, `status: running`); dass Docker im Ziel nach `pct start` innerhalb von
   120 s antwortet und kein Container von selbst anläuft (nach `down` sind sie entfernt).
3. **Die Wurzelplatte bleibt auf dem Host eingehängt**, während der Container steht
   (`/rpool/data/subvol-191-disk-0`); und `realpath -e` dieses Pfads ist der Pfad selbst (kein Link
   in `/rpool/data`).
4. **`pct exec 192 -- …` über ssh**: dass die Quotierung mit `printf %q` die Login-Shell von root
   auf dem Host (bash) und die Argumente von `pct exec` unverändert übersteht, dass `pct exec` die
   Standardeingabe durchreicht (das Archiv für `tar -x` beim Bau) und dass ein `pct exec` auf einen
   angehaltenen Container mit einem Fehler endet.
5. **`flock` und `mktemp` in dev** (util-linux und coreutils von Debian 13 standard).
6. **`pct create` mit `mp0` und `mp1` zugleich:** beide nur lesbar, `mp1` unter `mp0` eingehängt.
   Und dass die Zeilen `dev0`, `dev1` und `mp1` von `pct config 190` so aussehen, wie das Skript
   sie liest (`dev0: /dev/dri/renderD128,gid=993,mode=0660`, `mp1: /mnt/pve/Medien,mp=/srv/media/nas,…`).
7. **`systemd-run --unit=slouchcat-refresh --collect`** und `journalctl -u slouchcat-refresh`.
8. **Der Eigentümer von `config/` in produktiv** (erwartet 101000:101000, Benutzer 1000 des
   Containers): Mit ihm legt `refresh.sh` die Marke, ein fehlendes `config/` und `updater/` an.
9. **Das Lesen der `.env`:** dass Compose einen Kommentar nach einem Wert so liest wie `env_get`
   (`NAME="wert" # …` und `NAME=wert # …`).
10. **`healthz` der Kopie** mit den Feldern `version`, `sandbox` und `instanceName` (aus Stufe 1).

## Schwaches NAS zum Messen

Entscheidungsprotokoll Frage 2: Statt eines Intel-N100-Mini-PCs diente ein absichtlich knapper
Container als Muster-NAS, bis Konzept 29 CT 190 der Betrieb wurde. Messungen für `docs/perf` laufen
seither auf test (Entscheid F-8). Wer das schwache NAS wieder braucht, etwa für die SMB-Lastmessung,
legt es mit einer freien Nummer neu an (nicht 190 bis 193: 193 ist für den Design-Container
`slouchcat-design` vorgesehen, `docs/dev/DESIGN-WERKZEUGE.md`), hier als Beispiel 195:

```bash
# auf pve2, als root; die alten Werte: 2 Kerne, cpuunits 512, 4 GB, Swap 1 GB, Wurzel 16 GB, Daten 64 GB
pct status 195 || echo "195 ist frei"
bash /root/slouchcat/scripts/proxmox/create-container.sh --vmid 195 --force-vmid --hostname slouchcat-nas-test \
  --storage local-zfs --ssh-key /root/.ssh/authorized_keys [--nas /mnt/pve/Medien] [--gpu]
```

Ohne Vorgabe richtet `setup-nas.sh` ein: Samba-Freigabe `media` auf `/srv/media` (Gäste lesen,
Benutzer `media` schreibt; das Passwort setzt Marco einmalig im Container mit `smbpasswd -a media`),
Docker mit Compose und der Platzhalterbaum (60'800 Dateien, 8'213 Ordner) unter
`/srv/media/placeholder-tree`. Die Vorlage wird nach Host-Architektur gewählt (`dpkg
--print-architecture`); eine reine Sortierung hätte `arm64` vor `amd64` genommen, und der Container
wäre nicht gestartet.

SMB-Lastmessung der Dateiüberwachung (Plan 3.4, Entscheid 3), auf dem Entwicklungsrechner:

```bash
sudo mkdir -p /mnt/testnas
sudo mount -t cifs //<CT-IP>/media /mnt/testnas -o guest,ro,vers=3.1.1,iocharset=utf8,dir_cache_timeout=0
server/bin/slouchcat watchbench --root /mnt/testnas/placeholder-tree --passes 5
```

Ergebnis nach `docs/perf/M1a.md`, Abschnitt 1b. Grenzwert: Stat-Durchlauf < 15 s je 10'000 Dateien,
neuer Titel < 60 s. NFS ist auf dem echten NAS gemessen (48 s bis zur Sichtbarkeit,
`docs/perf/M1a.md` 1a). Die Messungen für 1.0 (`docs/perf/M10.md`) liefen in einem eigenen
Mess-Container auf CT 190, damals noch Testserver.

Noch offen (aus der früheren Anleitung `TESTSERVER.md` übernommen):

- `smbpasswd -a media` im Container (Marco, Passwort nur dort).
- SMB-Lastmessung mit `watchbench` über CIFS (oben), Ergebnis nach `docs/perf/M1a.md` 1b.

## Grafikeinheit im Container

Proxmox VE 9 reicht Geräteknoten mit `dev<n>` in unprivilegierte Container durch und setzt Gruppe
und Rechte im Container selbst (kein `lxc.idmap`, kein `chmod` auf dem Host). `create-container.sh
--gpu` (und die Vorgaben) setzt genau das; von Hand:

```bash
# auf pve2
pct set <id> -dev0 /dev/dri/renderD128,gid=993,mode=0660   # 993 = Gruppe render auf dem Host
pct set <id> -dev1 /dev/dri/card1,gid=44,mode=0660         # 44 = Gruppe video
pct reboot <id>
pct exec <id> -- ls -ln /dev/dri                            # renderD128 mit gid 993
```

Im Container nutzt der Stack `deploy/compose.intel.yaml` mit `RENDER_GID=993`. Die UHD 630 (Comet
Lake, Gen 9.5) läuft mit QSV und CPU-Tonemapping (`docs/perf/M1b.md`, `docs/perf/M10.md`).

## NAS-Medien im Container

Der Host hat die NAS-Freigabe als Proxmox-Speicher «Medien» unter `/mnt/pve/Medien` (NFS 4.2, NAS
`192.168.1.50:/mnt/nerdnas/medien`). NFS geht in einem unprivilegierten Container nur als
Bind-Mount; nur lesbar, damit eine Instanz die Sammlung nie verändert. Unterhalb von `/srv/media`
braucht es die Reihenfolge `mp0`, dann `mp1`, und einen Neustart nach `pct set`:

```bash
# auf pve2, als root (create-container.sh --nas macht dasselbe)
pct set <id> -mp1 /mnt/pve/Medien,mp=/srv/media/nas,ro=1
pct reboot <id>   # ein Bind-Mount unterhalb von mp0 wird nicht live eingehängt
```

Im Stack erscheinen die Bibliotheken unter `/media/nas/Filme`, `/media/nas/Serien` usw. (Compose
hängt `MEDIA_DIR=/srv/media` nach `/media`). Die Dateien der Video-Ordner sind `o+r`; die
Verschiebung der Benutzernummern (Host-UID 1000 erscheint als `nobody`) stört das Lesen nicht. Auf
test und dev liegt auch der Podcast-Ordner (`/srv/media/nas/Audiobookshelf/Podcast`) nur lesbar
darunter, weil `compose.podcasts.yaml` dort fehlt.

## Befund SMB-Verzeichniscache (19. Oktober 2026)

Samba 4.22 im Container vergibt Directory Leases; der CIFS-Client auf dem Entwicklungsrechner
(Kernel 7.0) hält das Listing von `Movies/` danach bis zu `dir_cache_timeout` (30 s, bei laufender
Nutzung länger). Eine im Container angelegte Datei war über das Mount erst nach 218–445 s sichtbar,
obwohl Poller (3 s) und Pfad-Scan (2 s) längst schnell genug sind. Für Messungen und für den Betrieb
gilt die Abhilfe aus `deploy/README.md` («Medien auf SMB-Freigaben»): `dir_cache_timeout=0` auf dem
Client.
