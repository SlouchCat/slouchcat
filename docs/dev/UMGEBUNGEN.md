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
| Container | CT 190 `slouchcat-prod` | CT 191 `slouchcat-test` | CT 192 `slouchcat-dev` |
| Zweck | Betrieb, der Server der Familie | Kandidat und Update-Schritt prüfen; Messungen für `docs/perf` (Entscheid F-8) | Unfertiges ansehen und abnehmen, bevor es gemergt ist |
| Image | nur Releases von ghcr.io | nur Releases von ghcr.io | Zweig-Image, auf dem Container gebaut |
| Wechsel der Version | Update-Funktion | Update-Funktion, sonst nur das Auffrischen | `scripts/env/dev-deploy.sh` |
| Update-Kanal, Updater-Begleiter | `stable`, ja | `candidate`, ja | kein Kanal; Begleiter aus dem Zweig, nur zum Schalten des Multicast-Begleiters |
| Multicast-Begleiter (Konzept 33) | wie eingeschaltet | wie produktiv beim Auffrischen, in der Verwaltung schaltbar | wie produktiv beim Auffrischen, in der Verwaltung schaltbar |
| Testbetrieb, Name im Kopf | aus, keiner | an, «Test» | an, «Dev» |
| Daten | echt | Kopie von produktiv, vor jedem Kandidaten frisch | Kopie von produktiv, vor jedem neuen Zweig frisch (ausser mit `--keep-data`) |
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
   `/media` nur lesbar ohne weitere Einhängung darunter; auf test für Server und Updater-Begleiter denselben
   Kanal `candidate` (Befund aus dem Review von Stufe 1). Nach dem Auffrischen von dev darf es dort keinen
   Updater-Begleiter geben; `dev-deploy.sh` ergänzt ihn danach und verlangt dann genau den aus dem Zweig,
   ohne Kanal, ohne Manifest-Adresse und ohne Medien («Einspielen auf dev», Schritt 6). Sonst startet nichts.

Nach dem Start muss `GET /api/v1/healthz` die erwartete Version, `sandbox: true` und den Namen des
Ziels melden; sonst hält das Skript den Stack wieder an und meldet den Fehler. Hinter diesen Riegeln
steht nichts mehr: Versagen alle drei, gehen Mail und Push hinaus (Risiko R-1).

## Ein Ziel anlegen (einmalig je Container)

Was dafür auf dem Host geschieht, führt Marco selbst aus oder gibt es im Terminal-Panel frei
(Konzept 29, Stufe 2). CT 191 und CT 192 sind am 29. November 2026 auf diesem Weg entstanden
(Abschnitt «Stand»); der Abschnitt bleibt für den Fall, dass einer neu angelegt wird.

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

3. **Namen im Heimnetz.** Nichts zu tun: Die OPNsense trägt den Namen, den ein Container bei DHCP
   nennt, von selbst in ihr DNS ein (`slouchcat-test.internal`, auch als Kurzname
   `slouchcat-test`); so sind die drei Namen am 29. November 2026 entstanden, ohne Eingriff am
   Router. Erst nach dem Anlegen abfragen: Unbound merkt sich «gibt es nicht» bis zu 30 Minuten
   (`unbound-control -c /var/unbound/unbound.conf flush_zone <zone>` leert das). Die Adresse
   selbst ist nicht festgelegt; eine feste Zuordnung im Router bleibt bei Marco (Abschnitt «Was
   bei Marco bleibt»). Ändert sie sich, ändert sich am Namen nichts.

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

6. **Sicherung.** Siehe «Sicherung: CT 191 und CT 192 ausgenommen» unten.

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
   `waiting`, auch kein Zurücknehmen), `updater/multicast.json` nennt, wenn es sie gibt, keinen
   laufenden Schaltauftrag für den Multicast-Begleiter (`checking`, `preparing`, `starting`,
   `restarting`, `waiting`, `removing`, auch dessen Rückweg; Konzept 33), sonst käme eine `.env` mit
   halb geänderter Liste mit, und `updater/server.json` derselben Version hat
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
   Versionsregel von oben. Für test muss produktiv den Updater-Begleiter nutzen. Dazu die erste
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
   vorhandenes `updater/` ebenso geleert); nennt die Liste `compose.multicast.yaml`, den Ordner
   `multicast/` für den Socket des Multicast-Begleiters anlegen (Modus 0700, Eigentümer wie
   `config/`, also `PUID:PGID` des Containers; ein vorhandener bekommt beides, sein Inhalt bleibt),
   denn Docker legte ihn sonst selbst an, erfahrungsgemäss als root, und der Begleiter könnte seinen
   Socket nicht anlegen; die eigenen `.env.bak-*` und `compose*.yaml.bak-*` des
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
schreibt (der Ordner `deploy`, `config`, `cache`, `updater`, `multicast`, der Ordner der Marke), mit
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
- **Nicht kopiert** werden `updater/` (Token, Zustand), der Inhalt von `multicast/` (der Socket),
  die drei Cache-Ordner, `config/restore/`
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
   dessen Name wie eine Version beginnt, bekommt die Vorsilbe `b-`. Dasselbe hindert den Updater-Begleiter
   von dev daran, ein Release zu installieren oder sich selbst zu ersetzen: Zu einer laufenden Version,
   die er nicht lesen kann, gibt es keine neuere (`updater.Newer`, `selfUpdate`). Fehlt dem Commit
   `deploy/Dockerfile.updater`, `deploy/compose.updater.yaml` oder `deploy/compose.multicast.yaml`,
   bricht das Skript hier ab.
2. **Dev und Belegung**, vor allem Teuren und vor der ersten Änderung: Über den Host liest das
   Skript `compose.env.yaml` von CT 192; nennt sie nicht `SLOUCHCAT_INSTANCE_NAME: "Dev"` und
   `SLOUCHCAT_SANDBOX: "on"` oder nennt sie einen Kanal, bricht es ab, ohne etwas zu ändern. Dann
   die Belegung `/opt/slouchcat/deploy/dev-occupancy.json` (Zustand, Zweig, Commit, Image, seit,
   wer; wer aus `SLOUCHCAT_DEV_WHO` oder `git config user.name`):
   - `running` mit einem anderen Zweig verlangt `--replace`;
   - `pending` (ein anderer Lauf ist dran oder ist gestorben) verlangt `--replace`;
   - `stopped` (ein früherer Lauf ist gescheitert, dev steht still) nimmt jeden Zweig;
   - `--keep-data` nur, wenn dev `running` ist: für denselben Zweig, oder zusammen mit `--replace`
     für einen anderen, wenn der Commit aus der Belegung ein Vorfahre des einzuspielenden ist
     (Marcos Entscheid vom 22. Dezember 2026). So bleiben die Daten von dev beim Wechsel auf einen
     Zweig, der auf dem laufenden aufsetzt; nur ein Nachfahre kennt alle Migrationen, die auf dev
     schon angewandt sind. Ist der Commit kein Vorfahre, fehlt er im Checkout oder nennt die
     Belegung keinen vollen Hash, lehnt das Skript ab, ohne etwas zu ändern. Nach einem
     gescheiterten Lauf (`stopped`) lehnt es `--keep-data` immer ab, auch für denselben Zweig.

   Arbeitet der Updater-Begleiter von dev gerade (`updater/state.json` nennt eine laufende
   Installation, `updater/multicast.json` einen laufenden Schaltauftrag), bricht das Skript ab, ohne
   etwas zu ändern; fehlende Dateien sind in Ordnung. Dieselbe Prüfung läuft vor Schritt 5 noch
   einmal, weil Wächter und Bau Minuten dauern.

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
4. **Bauen auf dev** aus `git archive` (`/root/build-<tag>`, danach gelöscht): das Image des Servers
   und mit demselben Tag und derselben `VERSION` das des Updater-Begleiters
   (`deploy/Dockerfile.updater`, `ghcr.io/slouchcat/slouchcat-updater:<tag>`). Scheitert einer der
   zwei Bauten, läuft dev unverändert weiter.
5. **Daten:** `refresh.sh dev --no-start` über den Host, jedes Mal, ausser der Aufruf nennt
   `--keep-data` und Schritt 2 lässt es zu (dann hält das Skript nur den Stack an). Solange produktiv vor
   1.45.0 steht, braucht es `--target-version 1.45.0`, das an `refresh.sh` weitergeht.
   Gesendet wird das `refresh.sh` **des Checkouts**, nicht das des eingespielten Commits, und das
   mit Absicht: Das Auffrischen ist Infrastruktur, der Commit ist die Fracht. Die Wächter dagegen
   kommen aus dem eingespielten Commit selbst; die eigene Prüfung des Skripts, dass beide
   Wächtertests liefen und grün waren, ist das Tor.
6. **Einstellen und prüfen.** `compose.updater.yaml` und `compose.multicast.yaml` des Commits kommen nach
   `/opt/slouchcat/deploy` (je in einem Schritt ersetzt, Eigentümer und Modus wie `compose.yaml` dort,
   ein Link wird ersetzt statt verfolgt). In der `.env` von dev setzt das Skript in einem Schreiben
   `SLOUCHCAT_VERSION` und `SLOUCHCAT_UPDATER_VERSION` auf `<tag>`, `SLOUCHCAT_DEPLOY_DIR` auf den
   Ordner und nimmt `compose.updater.yaml` in `COMPOSE_FILE` auf, vor `compose.env.yaml`, das zuletzt
   bleibt. Ob `compose.multicast.yaml` in der Liste steht, ändert es nie.

   Dann Riegel (b) und (c) mit den Images des Zweigs. Weil mit `--keep-data` kein Auffrischen läuft,
   ist das die einzige Prüfung; sie verlangt darum, was Riegel (c) von `refresh.sh` verlangt:
   Testbetrieb an, Name «Dev», das Image, **kein Update-Kanal**, `/media` nur lesbar und **nichts
   weiter darunter**, Projekt `slouchcat` (der Dienst `multicast` geht durch). Anders als dort muss der
   Dienst `updater` da sein, mit genau dem Image `slouchcat-updater:<tag>`. Weder er noch der Server
   haben einen Kanal oder `SLOUCHCAT_UPDATE_MANIFEST_URL`, und er hängt nichts ein ausser dem
   Docker-Socket, dem Ordner `deploy` und den zwei leeren `tmpfs` über `config/` und `cache/`: keine
   Medien, keine Aufnahmen.
7. Start und `healthz`: Version gleich dem Tag, `sandbox: true`, Name «Dev»; dazu muss
   `slouchcat-updater` laufen, ohne einen Neustart seit dem Start. Sonst wieder anhalten.
8. Belegung `running` schreiben.
9. Ältere Zweig-Images von uns entfernen, vom Server und vom Updater-Begleiter (Images mit Version
   `X.Y.Z` und die laufenden bleiben).

**Reihenfolge, entschieden beim Bau:** Gebaut wird vor dem Auffrischen, damit ein Fehler im Bau
dev unberührt lässt. Das Auffrischen startet nichts (`--no-start`); dev startet erst mit dem
Zweig-Image, dessen Wächter grün waren. Dazwischen steht in der `.env` von dev die Version aus dem
Auffrischen, die die Versionsregel von `refresh.sh` erfüllt (mindestens 1.45.0, mit Testbetrieb):
Auch ein Start von Hand in dieser Lücke liefe im Testbetrieb.

Der Stack auf dem Entwicklungsrechner (Port 8096) bleibt die schnellste Schleife. Dev ist für das,
was er nicht kann: echte Daten, NAS, Grafikeinheit und Marco am Handy.

### Fernsehen auf dev und test (Konzept 31, Abschnitt 5.11)

Fernsehen läuft im Testbetrieb genau wie produktiv (Marcos Entscheid vom 14. Dezember 2026): Bereithalten,
Nachlauf, Nachbarn, die Prüfung nach einer Multicast-Freigabe und Xtream nach Zeitplan laufen auch auf dev
und test, und die Zahl der Empfänge begrenzen nur die Plätze je Quelle. `SLOUCHCAT_SANDBOX_LIVE_SLOTS`
gibt es nicht mehr; ein Eintrag in `compose.env.yaml` wirkt nicht mehr, stört aber den Start nicht und
kann weg.

**Die Folge:** dev und test sind Kopien von produktiv und kennen dieselben Fernseh-Quellen mit denselben
Zugangsdaten. Jeder Empfang dort belegt beim Anbieter einen Platz des Haushalts, auch ein bereitgehaltener
Sender ohne Zuschauer. Bei einem Anbieter mit ein bis zwei Plätzen kann eine laufende Kopie den Haushalt
aussperren. Wer das nicht will, schaltet die Quelle oder ihre bereitgehaltenen Sender auf der Kopie aus
oder hält die Kopie an.

**Multicast (Konzept 33, Abschnitt 11).** Ist der Multicast-Begleiter auf produktiv eingeschaltet, bekommen
ihn test **und** dev mit dem nächsten Auffrischen (Marcos Entscheid vom 20. Dezember 2026): `refresh.sh`
übernimmt `compose.multicast.yaml` mit der Liste und legt den Ordner `multicast/` an. Bis zu drei Empfänger
im selben Heimnetz treten dann denselben Gruppen bei.

- **test** hat den Updater-Begleiter und damit den Schalter. Was du dort schaltest, gilt bis zum nächsten
  Auffrischen; danach steht wieder die Liste von produktiv.
- **dev** hat seit dem 22. Dezember 2026 einen eigenen Updater-Begleiter aus demselben Zweig (Marcos
  Entscheid «Ja, Updater auf dev»), nur für diesen Schalter; ein Release installiert er dort nie
  («Einspielen auf dev», Schritt 1). Der Multicast-Begleiter läuft auf dev mit dem Zweig-Image, weil beide
  Dienste `SLOUCHCAT_VERSION` lesen.
- Was du auf dev schaltest, bleibt bei jedem Einspielen mit `--keep-data` stehen. Ohne `--keep-data` steht
  danach wieder die Liste von produktiv.
- Ein von Hand gestartetes `refresh.sh dev` lässt dev ohne Updater-Begleiter und damit ohne Schalter, bis
  zum nächsten `dev-deploy.sh`.

### Aufnahmen auf dev und test: ein eigener Versuchsordner (Konzept 32)

Der Aufnahmeordner von produktiv kommt nie beschreibbar auf eine Kopie: `refresh.sh` lässt
`compose.recordings.yaml` weg, und Riegel (c) in `refresh.sh` und `dev-deploy.sh` hält an, wenn ein Dienst
`/recordings` (oder etwas darunter) beschreibbar einhängt oder den Ordner aus `RECORDINGS_DIR` der von
produktiv kopierten `.env` beschreibbar einhängt, gleich unter welchem Ziel: den Ordner selbst, einen Ordner
darin oder einen darüber. Das bleibt streng (Entscheid des Koordinators). Für Versuche hängst du darum einen
**eigenen, leeren** Ordner an einem **anderen Ziel** ein, über die Datei des Ziels `compose.env.yaml`.

Das übersteht jede Auffrischung: `refresh.sh` kopiert und überschreibt `compose.env.yaml` nie (Fall 1 in
`refresh.test.sh`), `dev-deploy.sh` prüft darin nur Name, Schalter und dass kein Kanal steht, und Riegel (c)
lässt einen beschreibbaren Ordner neben dem Ordner von produktiv an einem anderen Ziel durch (Fälle 26i in
`refresh.test.sh` und 5p in `dev-deploy.test.sh`). Nur `setup-target.sh` schreibt `compose.env.yaml` neu;
danach die Zeilen wieder eintragen.

Bedingungen, sonst hält Riegel (c) an oder der Server lehnt den Ordner ab:

- Das Ziel ist nicht `/recordings` und liegt nicht darunter, und nicht unter `/media`.
- Die Quelle ist weder gleich dem Pfad aus `RECORDINGS_DIR` von produktiv, noch liegt sie darin oder darüber.
  Riegel (c) vergleicht nur den Pfad: Derselbe Pfadname im Container der Kopie zählt wie der von produktiv.
- Der Ordner ist leer und liegt in keinem Ordner mit einer Marke `.slouchcat-recordings`.

Rezept, hier für test (CT 191); für dev überall `192` statt `191`:

```bash
# auf pve2, als root: der Ordner im Container, Eigentümer wie PUID/PGID der .env (ab Werk 1000)
pct exec 191 -- grep -E '^(PUID|PGID|RECORDINGS_DIR|SLOUCHCAT_BROWSE_ROOTS)=' /opt/slouchcat/deploy/.env
pct exec 191 -- install -d -m 0700 -o 1000 -g 1000 /srv/aufnahmen-test
# compose.env.yaml von Hand ergänzen (siehe unten), dann prüfen und neu starten
pct exec 191 -- nano /opt/slouchcat/deploy/compose.env.yaml
pct exec 191 -- bash -c 'cd /opt/slouchcat/deploy && docker compose config | grep -E "aufnahmen-test|BROWSE_ROOTS"'
pct exec 191 -- bash -c 'cd /opt/slouchcat/deploy && docker compose up -d'
```

In `compose.env.yaml` kommen unter `services:` → `slouchcat:` (nicht unter `updater:`) zwei Dinge dazu: die
Wurzel in `environment` und die Einhängung in `volumes`. `SLOUCHCAT_BROWSE_ROOTS` nennst du ganz, mit den
Wurzeln aus der `.env` ohne `/recordings` und mit dem neuen Ziel; der Wert hier geht dem aus der `.env` vor:

```yaml
services:
  slouchcat:
    environment:
      SLOUCHCAT_SANDBOX: "on"
      # … die übrigen Zeilen von setup-target.sh bleiben, wie sie sind …
      SLOUCHCAT_BROWSE_ROOTS: "/media,/aufnahmen-test"
    volumes:
      - /srv/aufnahmen-test:/aufnahmen-test
```

Danach in der Verwaltung den Aufnahmeordner auf die Wurzel `/aufnahmen-test` legen (oder einen leeren Ordner
darunter). Der Server legt die Marke des Testbetriebs hinein. Der aus produktiv kopierte Ordner steht bis dahin
auf «nicht verfügbar», weil `/recordings` dort keine Wurzel mehr ist; die kopierten Zeilen hindern den Wechsel
nicht (Konzept 32, Abschnitt 6.7).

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

## Sicherung: CT 191 und CT 192 ausgenommen

Der tägliche Auftrag `backup-3fdb4170-c29c` (21:00, Speicher `Backup`) sichert mit `all 1` alle
Container auf `pve2`. Seit dem 29. November 2026 nimmt er die zwei Nummern aus (Entscheid F-7);
später angelegte Container sichert er weiter mit, weil `all 1` bleibt (Abschnitt 18 des Papiers,
Punkt 15). Gemacht wurde, in dieser Reihenfolge: sichern, ändern, prüfen.

```bash
# auf pve2, als root
cp -a /etc/pve/jobs.cfg /root/jobs.cfg.bak-vor-slouchcat-k29
pvesh set /cluster/backup/backup-3fdb4170-c29c --exclude 191,192
pvesh get /cluster/backup/backup-3fdb4170-c29c --output-format json                    # all 1, exclude 191,192
pvesh get /cluster/backup/backup-3fdb4170-c29c/included_volumes --output-format json   # wer gesichert wird
```

Belegt: `diff` der gesicherten Datei gegen `/etc/pve/jobs.cfg` zeigt genau eine neue Zeile,
`exclude 191,192`. `included_volumes` nannte vorher 190, 191, 192, 209, 210, 211, 227, 230 und
232, nachher dieselben ohne 191 und 192; CT 190 und alle übrigen bleiben also in der Sicherung.
Einen Lauf des Auftrags mit der Ausnahme hat der Bau nicht abgewartet (der erste ist am Abend des
29. November 2026). Zurück geht es mit `pvesh set /cluster/backup/backup-3fdb4170-c29c --delete
exclude`. Die Bind-Mounts der Medien gehören ohnehin nicht zur Sicherung eines Containers.

## CT 190 heisst `slouchcat-prod`

CT 190 heisst seit dem 29. November 2026 `slouchcat-prod` (Entscheid F-5), umbenannt **ohne
Neustart**; seine Adresse 192.168.1.43 ist geblieben. Am alten Namen `slouchcat-nas` hing nichts,
soweit geprüft (Abschnitt 18, Punkt 14): Der Nginx Proxy Manager leitet `server.slouchcat.com` an
die Adresse weiter, nicht an den Namen, und weder die SSH-Einstellungen des Entwicklungsrechners
noch ein Skript nennen ihn. Feste Zuordnungen im Router und andere Geräte im Heimnetz hat der Bau
nicht durchsucht. Im Repository steht er noch in früheren Messberichten in `docs/perf/` und im
Verlauf von `docs/dev/CURRENT_STATUS.md`; sie bleiben, wie sie sind.

```bash
# auf pve2, als root
cp -a /etc/pve/lxc/190.conf /root/190.conf.bak-vor-slouchcat-prod
pct set 190 --hostname slouchcat-prod      # die Einstellung; im Container wirkt sie erst ab dem nächsten Start
pct exec 190 -- hostname slouchcat-prod    # darum der laufende Name von Hand, ohne Neustart
pct exec 190 -- sh -c 'printf "%s\n" slouchcat-prod > /etc/hostname'
pct exec 190 -- sed -i 's/slouchcat-nas/slouchcat-prod/g' /etc/hosts
```

Kein Befehl an Docker, kein Neustart, nichts an `.env` oder Stack. Danach geprüft (um 04:00
noch einmal, mit Protokoll): `pct status 190 --verbose` nennt eine Laufzeit von 2,7 Tagen, die
Container des Stacks laufen seit 18 Stunden (der Installation von 1.44.1), also kein Neustart;
`diff` der gesicherten Einstellung zeigt nur die Zeile `hostname`. `healthz` antwortet mit 200
unter `http://192.168.1.43:8096`, `http://slouchcat-prod:8096` und `https://server.slouchcat.com`.
Den Namen im Heimnetz gab es, sobald CT 190 seine Adresse erneuerte; `slouchcat-nas` löst nicht
mehr auf.

## Was bei Marco bleibt

- **Produktiv heben:** CT 190 mit der Update-Funktion auf 1.45.1, das seit dem 29. November 2026
  «latest» ist (Verwaltung › Server, «Jetzt prüfen», «Installieren»; die Freigabe ist seit
  05:50 durch, «Jetzt prüfen» zeigt 1.45.1). Erst dann entfällt
  `--target-version` beim Auffrischen, und erst dann läuft eine Kopie mit der Version von
  produktiv.
- **Schutz für Tags und Zweige** (Einstellungen des Repositorys): Tags `v*` und Zweige `release/*`
  sind ungeschützt. Empfohlen: ein Tag-Ruleset auf `refs/tags/v*` und ein Zweig-Ruleset auf
  `release/*`. Ein Tag auf einem Commit vor Stufe 3 würde sofort «latest».
- **Aufräumen von CT 190** (einmalig, mit dem Wechsel der Rolle). Kein Skript tut es, und der Bau
  hat es nicht getan, weil es endgültig löscht:
  - Zweig-Images (`docker images ghcr.io/slouchcat/slouchcat`, alles ausser Versionen `X.Y.Z`),
  - die Bauordner `/root/build-*`,
  - `design-alt.sh` und `design-neu.sh`,
  - alte `.env.bak-*` und `compose*.yaml.bak-*` in `/opt/slouchcat/deploy`,
  - das Image `slouchcat:m10` der Messungen für 1.0 (rund 0,5 GB, `docker rmi slouchcat:m10`).
  - `SLOUCHCAT_BROWSE_ROOTS=/` bleibt (Marcos Wunsch vom 25. Oktober 2026).
- **Am Handy nachsehen,** dass von test und dev nichts ankommt. Der Bau hat es nicht am Gerät
  geprüft. Belegt ist für test der Zustand einer Zustellung per E-Mail und ein Mitschnitt der
  Verbindungen; Push und Telegram sind nur als Testnachricht geprüft, die vor dem Senden mit 409
  endet (Abschnitt «Stand»).
- **Feste Adressen,** wenn gewünscht: test und dev haben ihre Adresse von DHCP, der Router trägt
  die Namen von selbst ein. Am Router hat der Bau nichts geändert.
- **Reste des Baus auf `pve2`,** wenn sie niemand mehr braucht: die zwei Sicherungsdateien
  `/root/190.conf.bak-vor-slouchcat-prod` und `/root/jobs.cfg.bak-vor-slouchcat-k29` und der Ordner
  `/root/slouchcat-k29` mit den Skripten, mit denen die Container angelegt wurden.
- **Den ersten Lauf der Sicherung ansehen** (21:00): CT 190 ist dabei, CT 191 und CT 192 nicht.

## Am echten Host geprüft (29. November 2026)

Die Skripte laufen in `task ci:workflows` gegen Attrappen (`scripts/env/*.test.sh`,
`scripts/proxmox/create-container.test.sh`, dazu `shellcheck -x`). Was Attrappen nicht zeigen
können, hat der Bau von Stufe 2 am echten Host belegt. Die Zahl in Klammern ist der Punkt aus
Abschnitt 18 des Papiers.

| Frage | Befund |
|---|---|
| Datenplatte von CT 190 nur lesbar in zwei weiteren Containern, NAS darunter sichtbar (2) | Ja. `pct create` nimmt `mp0` (Bind-Mount von `/rpool/data/subvol-190-disk-1`) und `mp1` zugleich; `findmnt` zeigt beide `ro`, unter `/srv/media/nas` liegen die Ordner des NAS. Die Zeilen `dev0`, `dev1` und `mp1` von `pct config 190` liest das Skript, wie sie dort stehen. |
| Zuordnung der Benutzernummern (3) | Alle drei Container sind unprivilegiert ohne `lxc.idmap`. In produktiv gehören `config/` und `updater/` 101000:101000, `.env` und der Ordner `deploy/` 100000:100000; die Kopie hat dieselben Eigentümer. |
| `compose.ct.yaml` von CT 190 (4) | Setzt `build` zurück (`!reset null`) und `SLOUCHCAT_LOG_FORMAT: text`. Gilt für test und dev unverändert und kommt mit der Kopie. |
| Wann Jobs der Kopie wieder anlaufen (7) | Sofort. Jeder Start reiht einen Scan aller sechs Bibliotheken ein (fertig nach 30 bis 34 s) und `library.sweep` (1 bis 3,5 min); was wartete, läuft gleich weiter (aus der Tabelle `jobs` beider Kopien gelesen). Für einen Job, der im Schnappschuss «laufend» war, gilt nach dem Code: Er behält seine Frist von fünf Minuten (`jobs.LeaseDuration`) und kommt danach zurück in die Warteschlange, oder er endet «fehlgeschlagen», wenn seine Versuche aufgebraucht sind. |
| Dauer des Auffrischens (8) | Erste Kopie 346 s (dev) und knapp sechs Minuten (test); ein zweites und drittes Auffrischen von test danach 50 s und 48 s. Kopiert werden 11,8 GiB `config/` und 15,5 GiB `cache/` (scheinbare Grösse); auf der Platte des Ziels belegt `config/` 3,4 GB, weil ZFS komprimiert (Verhältnis 1,55), `cache/` 17 GB. Die Platzprüfung in Schritt 2 braucht allein rund eine Minute (beobachtet, nicht gemessen). |
| Last auf dem NAS mit drei Instanzen (10) | **Nicht gemessen.** Gesehen: Die Scans nach jedem Start lesen das NAS kurz (Zeile oben); `podcast.fetch` holt rund 90 Feeds in zehn Minuten aus dem Netz, nicht vom NAS; test und dev laufen mit `SLOUCHCAT_WORKERS: "1"`. Offen bleibt eine Messung, während auf produktiv jemand schaut. |
| `docker compose config --format json` | `name: slouchcat`, die Dienste `slouchcat` und `updater`, `environment` als Objekt, `volumes[].read_only` ist `true` oder fehlt. Die Skripte lesen es so. |
| `pct shutdown`, `pct stop`, `pct start`, `pct status` | Wie erwartet (`status: stopped`, `status: running`). Docker antwortet nach `pct start` in Sekunden, kein Container läuft von selbst an. Die Wurzelplatte bleibt auf dem Host eingehängt, während der Container steht; `realpath -e` von `/rpool/data/subvol-191-disk-0` ist der Pfad selbst. |
| Schnappschuss | `snapdir` ist `hidden`, der Pfad `.zfs/snapshot/<name>` ist trotzdem lesbar. `zfs destroy` gleich nach dem Kopieren geht; danach gibt es keinen Schnappschuss von CT 190. |
| `pct exec 192 -- …` über ssh, Archiv über die Standardeingabe | Geht: `dev-deploy.sh` hat so gebaut und eingespielt. |
| `systemd-run --unit=slouchcat-refresh --collect`, `journalctl -u slouchcat-refresh` | Geht. Das Journal der Einheit nennt zusätzlich die Aufgaben von Proxmox (`vzshutdown`, `vzstart`). |
| Images | `ghcr.io/slouchcat/slouchcat:1.45.0` und `ghcr.io/slouchcat/slouchcat-updater:1.45.0` lassen sich ohne Anmeldung ziehen. |
| `healthz` der Kopie | `version`, `sandbox: true` und `instanceName` wie eingestellt. |
| Namen im Heimnetz (14) | Die drei Namen lösen auf, ohne dass am Router etwas eingetragen wurde; offenbar trägt er den Namen ein, den ein Container bei DHCP nennt (am Router selbst nicht nachgesehen). `slouchcat-prod` erschien, sobald CT 190 seine Adresse erneuerte. |
| Ausnahme im Sicherungsauftrag (15) | `exclude` neben `all 1`: Abschnitt «Sicherung». |

**Nicht am echten Host geprüft:** ein Abbruch mitten im Lauf (Ctrl-C, abgerissene Verbindung,
`systemctl stop` der Einheit), ein hart beendeter Lauf mit zurückgelassenem Schnappschuss, ein
Auffrischen, während produktiv ein Update installiert, und eine `.env` mit Kommentaren nach
Werten. Dafür gibt es nur die Fälle in `scripts/env/refresh.test.sh`. Zwei Dinge daran sind
bekannt und offen (Review des letzten Commits): Beim Aufräumen nach einem Signal haben `pct stop`
und `pct start` keine Zeitgrenze, und ob Proxmox ein laufendes Herunterfahren beendet, wenn der
Befehl dazu abgebrochen wird, zeigt nur die Attrappe. Im schlechtesten Fall steht der
Ziel-Container danach still; `pct start <id>` behebt es, der Stack bleibt aus, produktiv ist nie
betroffen.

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

## Stand (29. November 2026)

| | produktiv | test | dev |
|---|---|---|---|
| Container, Name | CT 190 `slouchcat-prod` | CT 191 `slouchcat-test` | CT 192 `slouchcat-dev` |
| Adresse (DHCP) | 192.168.1.43 | 192.168.1.72 | 192.168.1.156 |
| Im Heimnetz | `http://slouchcat-prod:8096`, dazu `https://server.slouchcat.com` | `http://slouchcat-test:8096` | `http://slouchcat-dev:8096` |
| Version | 1.44.1 | 1.45.1 | `main` als `main-25bd75e` (Stand nach Stufe 3) |
| Daten | echt | Kopie vom 29. November 2026, 05:53 | Kopie vom 29. November 2026, 05:54 |
| Testbetrieb, Name im Kopf | aus, keiner | an, «Test» | an, «Dev» |
| Update-Kanal, Begleiter | `stable`, 1.44.1 | `candidate`, 1.45.1 | keiner |

«latest» ist seit dem 29. November 2026 das Release 1.45.1 (Abnahme von Stufe 3 unten); der Zeiger
des Kanals «Kandidat» nennt dieselbe Version, test meldet darum «aktuell». Solange produktiv auf
1.44.1 steht, braucht jedes Auffrischen `--target-version` mit einer Version ab 1.45.0 (zuletzt
`--target-version 1.45.1`). **Ab jetzt gilt für jedes Release:** Ein Tag ist ein Kandidat (eine
Vorabversion); «latest» ändert nur `promote.yml`, und Tag wie Freigabe geschehen nur auf Marcos
Wort (Entscheid F-1; Ablauf in `docs/dev/HANDOVER.md`, Abschnitt 5). Die Belegung von dev steht in
`/opt/slouchcat/deploy/dev-occupancy.json` in CT 192; als «wer» trägt `dev-deploy.sh` den
Git-Benutzer ein, eine Sitzung setzt besser `SLOUCHCAT_DEV_WHO`.

**Anmelden** auf test und dev geht mit den Konten von produktiv, mit demselben Passwort wie dort
zum Zeitpunkt der Kopie: Die Datenbank ist die Kopie. Was dort geändert wird, bleibt in der Kopie
und geht mit dem nächsten Auffrischen verloren. Die Marke neben dem Logo («Test», «Dev») und das
Hinweisband der Verwaltung zeigen, wo man ist.

**Von der Abnahme ist nichts geblieben:** Die Werkzeuge des Baus und die Passwortdatei sind aus
CT 191 entfernt, das Konto der Abnahme ist gelöscht, und test hat um 05:53 eine frische Kopie
bekommen (ein Konto, keine Einladung der Abnahme). Auf dem Host `pve2`, nicht im Container, liegen
noch die Reste aus «Was bei Marco bleibt» (zwei Sicherungsdateien und `/root/slouchcat-k29/scripts`).

### Abnahme von Stufe 2

Belegt am 29. November 2026 zwischen 02:40 und 04:30 am Host; die erste Kopie von test lief ab
03:32, die von dev ab 03:44. Für die Aufrufe mit
Anmeldung gab es **auf test** ein eigenes Konto mit Administratorrecht
(`k29-abnahme@abnahme.invalid`), angelegt bei angehaltenem Server über die Funktionen des Servers
für Einladung, Annahme und Rolle. Sein Passwort war zufällig und lag nur in einer Datei für root
im Container. Das Konto und ein Gastkonto der Abnahme sind wieder gelöscht (danach in der
Datenbank: ein Konto, keines unter `abnahme.invalid`, keine verwaiste Sitzung; zwei benutzte
Einladungen mit dem Vermerk «k29 acceptance» blieben). Um 04:00 ist test neu aufgefrischt: In der
Kopie steht seither nichts mehr von der Abnahme, auch die zwei Einladungen und die Zustellung
nicht. Auf produktiv gab es kein solches Konto und keinen Aufruf mit Anmeldung.

| Kriterium (Papier, Abschnitt 14) | Beleg |
|---|---|
| `healthz` von test und dev | test: `version 1.45.0`, `sandbox true`, `instanceName Test`. dev: nach `refresh.sh dev` `version 1.45.0`, `sandbox true`, `Dev`; nach `dev-deploy.sh` `version claude-drei-umgebungen-stufe-2-6766cee`. **Abweichung:** nicht die Version von produktiv (1.44.1), denn die kennt den Testbetrieb nicht. |
| Testnachricht abgelehnt | `POST /me/channels/email/test`, `…/push/test`, `…/telegram/test`, `/me/channels/telegram/link` und `/admin/settings/email/test`: alle 409 `sandbox`. |
| Wartende Zustellung endet «übersprungen» | **Abweichung:** Die kopierte Warteschlange enthielt keine wartende Zustellung (16 gesendet, 15 übersprungen wegen «no recipient», 0 wartend). Darum auf der Kopie erzeugt: Das Konto der Abnahme schaltet seinen E-Mail-Kanal ein und legt eine Einladung an, ein Gast nimmt sie an; das Ereignis geht nur an den Ersteller der Einladung. Der Lauf `notify.deliver` endet `done` mit `skipped: true`, und in der Datenbank steht die Zustellung als `skipped` mit dem Grund `sandbox`. |
| Am Handy kommt nichts an | **Nicht am Handy geprüft** (bleibt bei Marco). Belegt ist für test: Ein Mitschnitt auf der Brücke des Hosts (`tcpdump`: DNS-Fragen und neue TCP-Verbindungen von CT 191, sonst nichts, also weder anderes UDP noch schon offene Verbindungen) zeigt von 03:32, dem Start der Kopie, bis 03:38, also über die ganze Abnahme auf test, nur ghcr.io und pkg-containers.githubusercontent.com (die Images), github.com, TMDB, TVDB, fanart.tv, einen Podcast-Feed, Seerr (Port 5055), Sonarr (8989) und Radarr (7878). Kein Mail-Port, nicht `push.slouchcat.com`, nicht Telegram, nicht Google. Zugestellt wurde dabei nur über den Kanal E-Mail; Push und Telegram sind nur als Testnachricht geprüft (409, Zeile oben). Dev ist von 04:00 bis 04:20 mitgeschnitten, ohne dass dort etwas ausgelöst wurde: zwölf neue Verbindungen, alle zu Seerr, Sonarr und Radarr im Heimnetz, keine DNS-Frage. |
| Wunsch abgelehnt, Liste in Seerr gleich | `POST /wishes` für einen Film, der fehlt: 409 `sandbox`. Seerr meldet für den einen verbundenen Benutzer unmittelbar vorher und nachher 174 Wünsche; die Liste der Verwaltung hat vorher und nachher 344 Einträge mit ihren Zuständen aus Seerr und demselben Hash, die Verbindung steht (`connected`, Seerr 3.5.1), und `wishes.sync` läuft auf der Kopie weiter. **Abweichung:** Die Wunschseite eines Profils ist nur für das Konto der Abnahme aufgerufen (200, leer, weil es keine Wünsche hat); die Seite eines echten Profils hat der Bau nicht angesehen. |
| Podcast-Ordner gleich, dieselben Folgen | Die Liste des Ordners auf dem NAS (27 199 Dateien, 103 Ordner; Pfad, Grösse, Zeit) ist um 03:24 und um 03:38 dieselbe (gleicher SHA-256). Die Kopie kann dort nicht schreiben: `/srv/media` und `/srv/media/nas` sind `ro`, der Server-Container hat `/media` nur lesbar und keine Podcast-Einhängung, und ein `touch` im Ordner endet in CT 191 wie im Docker-Container mit «Read-only file system». test zeigt 100 Podcasts mit 28 758 Folgen, 26 988 davon mit Datei; «Aktualisieren» liest den Feed (202), «Herunterladen» antwortet 409 `sandbox`, kein `podcast.download` läuft, der belegte Platz bleibt gleich. **Abweichung:** Mit produktiv verglichen ist der Ordner, nicht die Liste der Folgen in der Oberfläche (kein Aufruf mit Anmeldung auf produktiv); die Datenbank von test ist die Kopie von produktiv. Zwischen 02:48 und 03:24, bevor es eine Kopie gab, hat produktiv selbst vier Folgen ergänzt. |
| Gegenprobe a: `compose.env.yaml` fehlt | Probelauf und echter Lauf enden mit `FAIL bolt (a): CT 191 has no compose.env.yaml …; nothing copied`, Exit-Code 1. Nichts angehalten, kein Schnappschuss, kein Container. |
| Gegenprobe b: `docker compose config` ohne Schalter | Mit der Datei aus «Gegenproben» kopiert der Lauf (es war zugleich das erste Auffrischen) und hält in Schritt 8: `FAIL bolt (c): docker compose config shows SLOUCHCAT_SANDBOX=- for the server, not on; nothing started`, Exit-Code 1. Kein Container, der Schnappschuss ist gelöscht, produktiv lief unberührt weiter. |
| Gegenprobe c: Marke ohne Schalter | `docker run --rm --network none -v …/config:/config:ro ghcr.io/slouchcat/slouchcat:1.45.0 serve`: `"msg":"refusing to start"`, «the config directory carries the marker of a copy (/config/sandbox-required): the server starts only with SLOUCHCAT_SANDBOX=on», Exit-Code 2. |
| Zweig-Image auf dev, `--replace`, roter Wächter | `dev-deploy.sh claude/drei-umgebungen-stufe-2`: 44 Wächtertests grün, Image auf CT 192 gebaut, dev läuft damit (gut drei Minuten samt Auffrischen). Ein zweiter Zweig ohne `--replace`: `FAIL dev shows another branch (claude/drei-umgebungen-stufe-2); give --replace to take it over`, dev unberührt. Ein Wegwerf-Zweig, dem ein Eintrag in `sites.txt` fehlt, mit `--replace`: `TestSandboxCoversEveryOutwardSite` rot, `guards red …: nothing is built or deployed`, die Belegung steht danach wie vorher, ein Image des Zweigs gibt es nicht. Eine Übernahme mit `--replace` gelingt: `dev-deploy.sh claude/drei-umgebungen-stufe-3 --replace` beansprucht dev, baut, frischt auf und startet (72 s mit dem Bau-Cache); dev zeigt danach diesen Zweig, das Image des vorigen ist entfernt. |
| CT 190 heisst `slouchcat-prod` | Abschnitt «CT 190 heisst `slouchcat-prod`». |
| Sicherung | Abschnitt «Sicherung: CT 191 und CT 192 ausgenommen». |

**Welcher Stand der Skripte lief:** Die Container entstanden mit `create-container.sh` des Commits
`df78cd40`, ebenso `setup-target.sh`, die ersten Probeläufe und Gegenprobe a. Gegenprobe b (das
erste Auffrischen von test), das zweite Auffrischen von test und das erste von dev liefen mit
`4b1590e2`. Das Einspielen auf dev und das dritte Auffrischen von test um 04:00, ein voller Lauf
aller zehn Schritte in 48 s, liefen mit `6766cee5`, dem Stand dieses Zweigs. Die Commits
dazwischen ändern das Aufräumen nach einem Signal, die Priorität von `rsync`, welche
Compose-Dateien kopiert werden, und `create-container.sh`; den Lauf ohne Signal lassen sie nach
dem Review des letzten Commits unverändert.

### Abnahme von Stufe 3: der erste Kandidat

Belegt am 29. November 2026 zwischen 05:38 und 05:54 mit dem Kandidaten 1.45.1 (im Server gleich
wie 1.45.0; neu ist nur der Weg). Marcos Auftrag vom selben Tag deckte Tag und Freigabe für diesen
einen Kandidaten; den Blick auf test (Teststufe 4), der sonst Marcos ist, hat darum der Bau
gemacht (Abweichung D-1; die Nummern D-1 bis D-5 stehen im Papier, Abschnitt 20). Für die Aufrufe mit Anmeldung gab es auf test wieder das Konto der Abnahme; es ist
gelöscht, die Werkzeuge und die Passwortdatei sind aus CT 191 entfernt, und test hat danach eine
frische Kopie bekommen (ein Konto, nichts von der Abnahme).

| Kriterium (Papier, Abschnitt 14) | Beleg |
|---|---|
| Nach dem Tag: Vorabversion ohne «latest» | Release-Lauf 46225662115 grün. `v1.45.1` ist Vorabversion mit allen Anhängen; `releases/latest` nennt weiter `v1.45.0`; `:latest` beider Images zeigt weiter auf die Digests von 1.45.0. |
| Zeiger zeigt auf die neue Version | Der Lauf hat das Zeiger-Release `candidate` selbst angelegt («The pointer release does not exist yet», «Creating the pointer release», «The pointer names 1.45.1 now»). Das Manifest unter `…/releases/download/candidate/manifest.json` ist Byte für Byte das `manifest.json` von `v1.45.1`. |
| Produktiv meldet «aktuell», test meldet «verfügbar» | test: vor dem Tag `release manifest: status 404`, danach `latestVersion 1.45.1`, `available true`, Kanal `candidate`. **Abweichung (D-2):** An produktiv ist nichts abgefragt (kein Aufruf mit Anmeldung), und produktiv steht auf 1.44.1, meldet also ohnehin 1.45.0 als verfügbar. Belegt ist, was die Adresse liefert, die produktiv liest (seine Umgebung setzt keine eigene Adresse, gelesen aus `docker compose config`): vor und nach dem Tag das Manifest von 1.45.0. |
| Server und Begleiter auf test lesen den echten Zeiger | Server: die Update-Prüfung (Zeile oben). Begleiter, **nur abgeleitet (D-5):** Er liest das Manifest für die Installation selbst, mit seinem Kanal `candidate` (Riegel c nennt ihn für beide), und hat 1.45.1 installiert; hätte er «latest» gelesen, damals 1.45.0, hätte er nichts Neueres gefunden. Sein eigenes Protokoll dazu ist nicht aufgehoben. |
| Rückfall über die API gegen die echte Adresse | Mit dem Code des Servers (`updater.FetchManifest`), die Download-Adresse zweimal mit 504 beantwortet (erzwungen, auf dem Entwicklungsrechner): `api.github.com/repos/SlouchCat/slouchcat/releases/tags/candidate` 200, der Anhang 302 und 200, dasselbe Manifest Byte für Byte. **Abweichung (D-4):** Auf test selbst ist der Rückfall nicht ausgelöst worden. |
| test installiert über die Update-Funktion | `POST /admin/update/install` 202; `backing_up`, `pulling`, `done` in 16 s; `healthz` meldet `version 1.45.1`, `sandbox true`, «Test»; der Begleiter läuft danach als 1.45.1 (er hat sich selbst nachgezogen); `.env` nennt 1.45.1, und der Begleiter hat `compose.yaml` und `compose.updater.yaml` von 1.45.1 eingespielt (die alten liegen als `*.bak-vor-1.45.1` daneben). Die Marke und `compose.env.yaml` tragen danach noch ihre Zeit von vor der Installation, `docker compose config` weist weiter `SLOUCHCAT_SANDBOX: "on"` aus. Danach meldet test «aktuell» (`available false`). |
| `promote.yml` im Probelauf | Lauf 46226290848 grün in 48 s: `check 1` bis `check 6` bestanden, «dry run: all six checks passed, nothing was changed». **Abweichung (D-3):** Die Digests nennt der Probelauf in seiner Zusammenfassung auf der Seite des Laufs, nicht im Protokoll; der Bau hat sie dort nicht gelesen (über `gh` nicht abrufbar, ein Protokoll des Versuchs gibt es nicht). Prüfung 3 (der Zeiger nennt die Digests von `v1.45.1`) und Prüfung 6 (beide Digests liegen in der Registry, Herkunft aus `release.yml` und diesem Tag) sind bestanden. |
| Scharf: «latest» und `:latest`, Digest aus dem Manifest | Lauf 46226461777 grün in 43 s: «ghcr.io/slouchcat/slouchcat:latest is sha256:f1f7a3f5…», «ghcr.io/slouchcat/slouchcat-updater:latest is sha256:f0b8a02c…», «v1.45.1 is latest». Danach selbst gelesen: `:latest` und `:1.45.1` zeigen bei beiden Images auf denselben Digest, den das Manifest nennt; `releases/latest` nennt `v1.45.1`, keine Vorabversion. |
| Danach meldet produktiv «verfügbar» und installiert | **Bleibt bei Marco (D-2).** Belegt ist, dass die Adresse, die produktiv liest, das Manifest von 1.45.1 liefert, allerdings erst gut eine Minute nach dem Lauf (siehe unten). |
| Gegenprobe: eine Version, die der Zeiger nicht nennt | Lauf 46226377381 mit `version=1.45.0`, vor der Freigabe: `check 3: the pointer names 1.45.1, not 1.45.0: only the candidate in test can be released`, rot; nichts geändert. |
| Gegenprobe: nicht höher als «latest» | Lauf 46226625902 mit `version=1.45.1`, nach der Freigabe: `check 5: 1.45.1 is not higher than latest 1.45.1; a step back is refused`, rot. |

**Was nur am echten Repository zu sehen war** und jetzt belegt ist: Die Rechte von `promote.yml`
reichen für diese Läufe (`contents: write`, `packages: write`, `actions: read`,
`attestations: read`; ob jedes davon nötig ist, ist nicht geprüft);
`gh attestation verify` besteht mit den Filtern auf `release.yml` und den Tag; der Digest von
`:latest` ist nach `imagetools create` der des Manifests; der Release-Lauf darf das Zeiger-Release
samt Tag `candidate` anlegen (ein Tag-Ruleset gibt es nicht); eine Vorabversion wird nie «latest».

**Gesehen und neu:** Die Download-Adresse `releases/latest/download/manifest.json` hinkt nach.
`releases/latest` nannte gleich nach dem Lauf `v1.45.1`; die Download-Adresse lieferte 65 Sekunden
nach dem Ende des Laufs noch das Manifest von 1.45.0 und 86 Sekunden danach das von 1.45.1 (eine
Messung im Abstand von 20 Sekunden; ob es immer so ist, ist nicht geprüft). Wer gleich nach einer
Freigabe auf produktiv «Jetzt prüfen» drückt, sieht darum unter Umständen noch die alte Version.
