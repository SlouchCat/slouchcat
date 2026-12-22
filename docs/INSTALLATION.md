# Slouchcat installieren

Diese Anleitung richtet sich an dich, wenn du Slouchcat bei dir zu Hause betreiben willst. Du brauchst
dafür keine Programmierkenntnisse, aber einen Rechner, der durchläuft, und etwas Geduld beim ersten
Einlesen der Sammlung.

Slouchcat ist ein einziger Container. Alles steckt darin: Server, Weboberfläche, Datenbank und ffmpeg.
Es gibt keine zweite Datenbank, keinen Zusatzdienst und keine Plugins.

Technische Einzelheiten, Reverse-Proxys und Messwerte stehen in `deploy/README.md`. Hier steht der
kurze Weg.

## 1. Was du brauchst

| | |
|---|---|
| Rechner | Ein Linux-Rechner oder NAS, das durchläuft. Zwei Kerne und 4 GB Arbeitsspeicher reichen; mit Grafikchip läuft die Umwandlung von Videos deutlich schneller |
| Docker | Docker Engine 25 oder neuer mit dem Compose-Plugin (`docker compose version`) |
| Speicher | Rund 1 GB für das Programm, dazu Platz für Vorschaubilder und zwischengespeicherte Umwandlungen (plane 10 GB) |
| Medien | Deine Filme, Serien, Hörbücher und Podcasts in Ordnern. Slouchcat liest sie **nur**; es verschiebt, benennt und löscht nichts. Einzige Ausnahme, wenn du es willst: neue Podcast-Folgen als Datei speichern (siehe «Podcast-Folgen speichern») |
| Zugangsschlüssel | Ein kostenloser Lesetoken von [themoviedb.org](https://www.themoviedb.org) (TMDB). Er ist nicht zwingend, aber ohne ihn bleiben deine Titel ohne Beschreibung, Poster und Altersfreigabe — und ohne bekannte Freigabe sind sie für alle Profile unter 18 gesperrt |

Slouchcat läuft auf Linux. Für Apple-Geräte als **Zuschauer** gilt: iPhone, iPad und Mac sind in dieser
Fassung nicht geprüft worden, weil im Projekt keine solchen Geräte vorhanden waren (siehe
«Was nicht geprüft ist» weiter unten).

## 2. Ordner anlegen und das Programm holen

```bash
mkdir -p ~/slouchcat && cd ~/slouchcat
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.yaml
curl -fsSL -o .env https://github.com/SlouchCat/slouchcat/releases/latest/download/env.example
mkdir -p config cache
```

Du hast jetzt vier Dinge nebeneinander:

- `compose.yaml` — die Beschreibung des Containers. Diese Datei änderst du nicht.
- `.env` — deine Einstellungen. Diese Datei änderst du gleich.
- `config/` — Datenbank, Einstellungen und Sicherungen. **Dieser Ordner muss auf einer lokalen Platte
  liegen**, nie auf einem Netzlaufwerk; der Server prüft das beim Start und bricht sonst ab.
- `cache/` — Vorschaubilder und umgewandelte Videoabschnitte. Darf jederzeit gelöscht werden.
- Kein Ordner, aber Arbeitsspeicher: Das Webradio puffert in einem RAM-Laufwerk (tmpfs) von 564 MB,
  das `compose.yaml` unter `/run/slouchcat/radio` anlegt. Ohne es spielt Radio nur live.
- Die Pause beim Fernsehen speichert der Server unter `cache/live-pause`, solange eine Pause läuft. Einen
  anderen Ordner oder ein RAM-Laufwerk gibst du nach Abschnitt 4, «Pause beim Fernsehen».

## 3. `.env` ausfüllen

Öffne `.env` in einem Texteditor. Die Zeile `SLOUCHCAT_VERSION=` lässt du, wie sie ist: Die
heruntergeladene Datei trägt schon die Fassung vom zuletzt freigegebenen Release («latest»). Diese Werte musst du anschauen:

```bash
# Der Ordner auf deinem Rechner, in dem die Medien liegen.
MEDIA_DIR=/srv/media

# Benutzer und Gruppe, unter denen der Server läuft. `id -u` und `id -g` zeigen deine Werte.
PUID=1000
PGID=1000

# Zeitzone.
TZ=Europe/Zurich
```

`MEDIA_DIR` ist der Ordner, der im Container als `/media` erscheint. Liegen deine Filme unter
`/mnt/nas/medien/Filme` und deine Serien unter `/mnt/nas/medien/Serien`, trägst du
`MEDIA_DIR=/mnt/nas/medien` ein; die Bibliotheken heissen später `/media/Filme` und `/media/Serien`.

Die Ordner `config` und `cache` müssen dem Benutzer aus `PUID`/`PGID` gehören:

```bash
sudo chown -R "$(id -u):$(id -g)" config cache
```

Im Formular «Bibliothek hinzufügen» steht neben jedem Ordnerfeld der Knopf «Durchsuchen …». Er zeigt die
Unterordner von `/media`, du klickst dich zum richtigen Ordner und musst den Pfad im Container nicht
auswendig wissen. Aus demselben Grund darf eine neue Bibliothek nur unter `/media` liegen. Ein
Podcast-Ordner im Layout von Audiobookshelf (ein Unterordner je Podcast mit `metadata.json`) wird
gelesen wie ein Hörbuch-Ordner; steht in der `metadata.json` eine Feed-Adresse, abonniert Slouchcat
den Feed gleich mit. Brauchst du eine zweite
Einhängung, ergänzt du sie nicht in `compose.yaml`, sondern in einer eigenen Override-Datei, zum
Beispiel `compose.override.yaml` im selben Ordner:

```yaml
services:
  slouchcat:
    volumes:
      - /mnt/usb/medien:/media2:ro
```

Ohne `COMPOSE_FILE` und ohne `-f` liest Docker Compose `compose.override.yaml` von selbst; sonst hängst
du sie hinten an `COMPOSE_FILE` an (zum Beispiel `COMPOSE_FILE=compose.yaml:compose.override.yaml`)
bzw. an deine `-f`-Liste. Der Grund: Ein Update ersetzt die offiziellen Compose-Dateien, die du nicht
geändert hast; eine selbst geänderte bleibt liegen und bekommt dann keine Neuerungen. Die zweite
Einhängung trägst du komma-getrennt in `SLOUCHCAT_BROWSE_ROOTS` ein (zum Beispiel
`SLOUCHCAT_BROWSE_ROOTS=/media,/media2`). Bibliotheken, die es schon gibt, bleiben in jedem Fall
bestehen.

Den TMDB-Lesetoken kannst du hier eintragen (`SLOUCHCAT_TMDB_API_KEY=…`) oder beim ersten Start im
Assistenten angeben. Beides ist gleichwertig; in `.env` bleibt er auch nach einer Wiederherstellung
erhalten. **Schlüssel gehören nur in diese Datei**, nie in eine Nachricht und nie in ein
Repository; das Protokoll des Servers maskiert sie.

## 4. Starten

```bash
docker compose up -d
docker compose ps
```

Nach wenigen Sekunden steht bei `slouchcat` der Zustand `healthy`. Dann ist die Oberfläche unter
<http://localhost:8096> erreichbar — von einem anderen Gerät im Heimnetz unter
`http://<Adresse-des-Rechners>:8096`.

Geht etwas schief, zeigt `docker compose logs slouchcat` den Grund.

### Mit Grafikchip

Ohne Grafikchip wandelt Slouchcat Videos auf dem Hauptprozessor um. Das funktioniert, braucht aber
Zeit: Der Start eines 4K-HDR-Films dauert dann bis zu zehn Sekunden statt unter fünf, und die Ausgabe
ist höchstens 1080p ohne HDR. Mit Grafikchip nimmst du eine zweite Datei dazu:

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.nvidia.yaml
echo 'COMPOSE_FILE=compose.yaml:compose.nvidia.yaml' >> .env
docker compose up -d
```

- **NVIDIA:** `compose.nvidia.yaml`. Auf dem Rechner muss das NVIDIA Container Toolkit installiert sein.
- **Intel:** `compose.intel.yaml`. Dazu die Nummer der Gruppe `render` in `.env` eintragen:
  `getent group render | cut -d: -f3` ergibt zum Beispiel `992` → `RENDER_GID=992`.
- **AMD:** `compose.amd.yaml`. Dieser Weg ist gebaut, aber im Projekt nie auf echter Hardware geprüft
  worden; er gilt als «nach bestem Wissen, ungetestet».

Für Intel und AMD holst du die Datei auf dieselbe Weise und setzt ihren Namen in `COMPOSE_FILE` ein:

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.intel.yaml
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.amd.yaml
```

Ob der Chip erkannt wurde, siehst du in der Verwaltung unter «Übersicht» und im Protokoll
(`transcode backend detected`).

### Podcast-Folgen speichern (freiwillig)

Ab Werk spielt Slouchcat Podcast-Folgen aus dem Feed als Link: es holt sie beim Abspielen vom
Anbieter und speichert nichts. Soll es neue Folgen als Datei in den Ordner ihres Podcasts legen
(Verwaltung → Podcasts → «Neue Folgen» → «Speichern»), muss **genau dieser eine Ordner** schreibbar
sein. Alle anderen Medien bleiben nur lesbar. Dafür gibt es eine Zusatzdatei, die du wie die Dateien
für den Grafikchip dazunimmst:

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.podcasts.yaml
```

In `.env` trägst du drei Zeilen ein (mit Grafikchip kommt `compose.podcasts.yaml` hinten an deine
bisherige `COMPOSE_FILE`-Zeile, zum Beispiel `compose.yaml:compose.nvidia.yaml:compose.podcasts.yaml`):

```bash
COMPOSE_FILE=compose.yaml:compose.podcasts.yaml
# Der Podcast-Ordner auf deinem Rechner …
PODCAST_DIR=/srv/media/Audiobookshelf/Podcast
# … und der Pfad, unter dem er in Slouchcat schon eingetragen ist.
PODCAST_TARGET=/media/Audiobookshelf/Podcast
```

Danach `docker compose up -d`. Zwei Bedingungen musst du einhalten:

- **`PODCAST_TARGET` ist genau der Pfad, unter dem der Ordner in Slouchcat eingetragen ist**
  (Verwaltung → Bibliotheken). Ein anderer Pfad wäre für Slouchcat ein neuer Ordner, und alle Dateien
  müssten neu verknüpft werden.
- **Der Ordner liegt schon unter `MEDIA_DIR`.** Docker kann im nur lesbaren Baum keinen neuen
  Einhängepunkt anlegen; fehlt der Ordner dort, startet der Container nicht.

Die Zusatzdatei und `.env` bleiben bei einem Update erhalten. Ohne sie bleibt alles nur lesbar, und
«Speichern» ist in der Verwaltung gesperrt.

**Rechte.** Slouchcat legt neue Dateien mit `0664` und neue Ordner mit `0775` an, Besitzer ist der
Benutzer aus `PUID`/`PGID`. Damit können Audiobookshelf und die Freigaben deines NAS die Folgen lesen.
Der Benutzer braucht Schreibrecht im Podcast-Ordner; liegt der Ordner auf einem NAS, muss auch die
Freigabe (NFS-Export oder SMB) Schreiben für diesen Pfad erlauben und die Einhängung auf dem Rechner
darf nicht `ro` sein. In einem unprivilegierten LXC-Container gilt die verschobene Benutzernummer.

**Die Ordnerprüfung.** Bevor Slouchcat schreibt, prüft es den Ordner: derselbe Dateisystemtyp wie beim
Eintragen und mindestens ein bekannter Unterordner vorhanden (sonst ist das NAS wohl nicht
eingebunden, und Slouchcat würde auf die lokale Platte schreiben), eine Testdatei mit hartem Link
und die Rechte. Das Band «Neue Folgen» zeigt das Ergebnis: «beschreibbar» mit dem freien Platz oder
den Grund («nur lesbar eingebunden», «Ordner ist nicht eingebunden», «Dateisystem kann keine harten
Links», «neue Dateien bekommen nicht die nötigen Rechte»). Ohne harte Links bleibt «Speichern»
gesperrt.

**Private Feeds.** Für einen Podcast, der noch keinen Ordner hat, legt Slouchcat beim ersten Download
einen an, mit einer `metadata.json` im Format von Audiobookshelf. Darin steht die Feed-Adresse, damit
ein späterer Scan das Abo wiedererkennt. Bei einem privaten Feed steckt in dieser Adresse oft dein
Zugangsschlüssel: Wer den Ordner lesen darf, sieht ihn. Audiobookshelf macht es genauso.

**Wechsel von Audiobookshelf.** Lädt bisher Audiobookshelf die Folgen, wechselst du in dieser
Reihenfolge, damit keine Folge doppelt ankommt:

1. Podcast-Ordner wie oben schreibbar einbinden und das Update einspielen. Die Einstellung steht auf
   «Nur Link»; es ändert sich nichts.
2. In Audiobookshelf je Podcast den automatischen Download abschalten.
3. In Slouchcat die Bibliothek auf «Speichern» stellen, mit dem Umfang deiner Wahl.

Folgen, die zwischen Schritt 2 und 3 erscheinen, holt «Neue + letzte N» oder der Knopf «Fehlende
nachladen» am Podcast. Laufen beide eine Weile parallel, überschreibt Slouchcat keine Datei und trägt
keine zweimal ein, kann aber eine Folge ein zweites Mal unter leicht anderem Namen speichern; darum
die Reihenfolge.

### Dateien aus Slouchcat löschen (freiwillig)

Ab Werk sind alle Medien nur lesbar eingebunden (`:ro` in `compose.yaml`), und das bleibt so. «Löschen» auf
der Detailseite eines Titels bietet dann nur «Nur aus Slouchcat entfernen»: Der Titel verschwindet aus allen
Listen, die Dateien bleiben liegen, und unter «Wartung › Entfernte Titel» holst du ihn mit Fortschritt und
Haken zurück. Die zweite Wahl, «Auch die Dateien löschen», ist grau mit dem Grund «nur lesbar eingebunden».

Willst du Dateien aus Slouchcat heraus löschen, bindest du **genau den Ordner, um den es geht,** selbst und
bewusst schreibbar ein. Nimm dafür zuerst einen **Testordner** und erst später, wenn überhaupt, einen echten.
Der Ordner muss schon unter `MEDIA_DIR` liegen, und der Pfad im Container muss genau der sein, unter dem die
Bibliothek ihn kennt (Verwaltung → Bibliotheken). Du ergänzt ihn in `compose.override.yaml` (siehe oben),
ohne `:ro`:

```yaml
services:
  slouchcat:
    volumes:
      # Nur dieser Ordner ist schreibbar; alles andere unter /media bleibt nur lesbar.
      - /srv/media/Testfilme:/media/Testfilme
```

Danach `docker compose up -d`. Im Dialog «Ordner von …» steht beim Ordner jetzt «schreibbar». Was Slouchcat
dann tut und was nie:

- **Es prüft, ohne zu schreiben.** Je Datei fragt es, ob es im Ordner dieser Datei löschen darf (Rechte des
  Benutzers aus `PUID`/`PGID`, nur lesbare Einhängung). Ist auch nur eine Datei nicht löschbar, bleibt
  «Auch die Dateien löschen» grau, und der Dialog nennt den Grund.
- **Es löscht genau das:** die Mediendateien des Titels (bei Serie, Staffel und Podcast die aller Folgen,
  dazu die Extras), die Bild- und `.nfo`-Dateien, die es selbst gelesen hat, Begleitdateien mit dem ganzen
  Dateinamen davor (`Film (2024).de.srt`), danach leere Ordner. Was es nicht kennt, bleibt liegen; der
  Ordner bleibt dann stehen.
- **Nie** eine Datei, die zu einem anderen Titel gehört, nie rekursiv, nie automatisch, nie ohne deine
  Bestätigung (bei mehr als einer Datei tippst du den Titel ab). Es gibt keinen Papierkorb: gelöscht ist
  gelöscht.
- **Danach ist der Titel endgültig weg**, samt Fortschritt, Haken und Merkliste. Lässt sich eine Datei
  nicht löschen, bleibt der Titel mit ihr, und das Ergebnis nennt sie.
- **Radarr und Sonarr erfahren davon nichts.** Überwachen sie den Titel noch, laden sie ihn womöglich neu;
  er erscheint dann als neuer Titel.

**Rechte.** Der Benutzer aus `PUID`/`PGID` braucht Schreibrecht in den Ordnern der Dateien, nicht nur im
obersten Ordner; Radarr und Sonarr legen ihre Ordner oft mit eigenem Besitzer an. Liegt der Ordner auf einem
NAS, muss auch die Freigabe (NFS-Export oder SMB) Schreiben erlauben, und die Einhängung auf dem Rechner darf
nicht `ro` sein.

**Zurück zu nur lesbar.** Zeile aus `compose.override.yaml` entfernen und `docker compose up -d`. Eine
Bibliothek zu löschen (Verwaltung → Bibliotheken → «Bibliothek löschen …») entfernt übrigens nie eine Datei,
auch nicht in einem schreibbaren Ordner.

### Fernsehen über Multicast (freiwillig)

Fernsehen holt Sender von Adressen mit `http` oder `https`, aus Senderlisten (M3U), von Xtream-Zugängen
und über Multicast (`udp://` und `rtp://`, das IPTV mancher Anbieter im Heimnetz). Nur für Multicast
brauchst du diesen Abschnitt. Hast du schon ein Gerät, das Multicast in HTTP wandelt (udpxy, msd_lite,
ein Router mit dieser Funktion), brauchst du ihn auch nicht: Dessen Adressen sind für Slouchcat
gewöhnliche HTTP-Adressen im Heimnetz und brauchen nur deine Freigabe.

**Warum eine Zusatzdatei.** Ein Container im Bridge-Netz von Docker empfängt kein Multicast von aussen.
Darum gibt es den **Multicast-Begleiter**: dasselbe Image mit dem Unterbefehl `slouchcat multicast`, im
Netz des Rechners. Bittet der Server um eine Gruppe, tritt der Begleiter ihr bei und reicht den offenen
Socket über einen Unix-Socket im Ordner `multicast/` an den Server weiter. Den Strom liest der Server
danach selbst; durch den Begleiter fliesst kein Paket. Ein Neustart des Begleiters unterbricht keinen
laufenden Sender.

**Einschalten in der Verwaltung.** Hast du den Updater-Begleiter eingerichtet (Abschnitt 8, «Update per
Knopf»), genügt der Schalter unter Verwaltung → Fernsehen → Einstellungen, Karte «Multicast-Begleiter».
Slouchcat fragt vor dem Schalten nach. Fügst du eine Quelle mit Multicast-Adressen hinzu, während der
Begleiter aus ist, bietet dir die Verwaltung das Einschalten gleich dort an («Begleiter einschalten»).

- Slouchcat startet dafür kurz neu. **Laufende Wiedergaben brechen ab.**
- Der Updater-Begleiter holt `compose.multicast.yaml` aus dem Release, legt den Ordner `multicast/` an,
  ergänzt `COMPOSE_FILE` in `.env` (Sicherung `.env.bak-vor-multicast-an`), startet den
  Multicast-Begleiter und erst danach Slouchcat neu. Startet der Begleiter nicht, nimmt er die Änderung an
  `.env` zurück, und Slouchcat läuft ohne Unterbruch weiter.
- Er braucht dafür eine Zeile `COMPOSE_FILE=` in `.env`, die genau die Dateien nennt, mit denen Slouchcat
  gerade läuft, als einfache Namen mit `:` dazwischen. Wer die Dateien mit `-f` aufzählt, richtet den
  Begleiter von Hand ein. Kann der Updater-Begleiter nicht schalten, nennt die Karte den Grund.
- Die Schnittstellen stellst du auch mit dem Schalter in `.env` ein (`SLOUCHCAT_MULTICAST_INTERFACES`, siehe
  unten). Leer gilt die Schnittstelle mit der Standardroute.

Derselbe Schalter macht es rückgängig, mit demselben kurzen Neustart. Die Zusatzdatei und der
Ordner `multicast/` bleiben liegen.

**Einrichten von Hand.** Ohne Updater-Begleiter, im Ordner von Slouchcat:

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.multicast.yaml
mkdir multicast
sudo chown 1000:1000 multicast   # deine Werte aus PUID und PGID
```

In `.env` kommt `compose.multicast.yaml` hinten an deine `COMPOSE_FILE`-Zeile (ohne Grafikchip und
andere Zusatzdateien `COMPOSE_FILE=compose.yaml:compose.multicast.yaml`). Dazu, nur wenn nötig, die
Schnittstellen:

```bash
# Schnittstellen, auf denen der Begleiter Gruppen beitreten darf, durch Komma getrennt.
# Leer = die Schnittstelle mit der Standardroute.
SLOUCHCAT_MULTICAST_INTERFACES=eth0,eth0.20
```

Nutzt du auch den Updater-Begleiter, kommt `compose.multicast.yaml` vor `compose.updater.yaml`, die
die letzte bleibt. Danach `docker compose up -d`. `docker compose ps` zeigt `slouchcat-multicast` als
`running`; einen
Zustand `healthy` hat der Begleiter nicht, weil er keinen HTTP-Port hat. Nennt
`SLOUCHCAT_MULTICAST_INTERFACES` eine Schnittstelle, die es nicht gibt, oder hat der Rechner ohne diese
Angabe keine Standardroute, startet der Begleiter nicht; `docker compose logs multicast` nennt den Grund.
Läuft kein Begleiter, zeigen Multicast-Quellen in der Verwaltung «Multicast-Begleiter fehlt».

**Was der Begleiter darf und was nicht.** Das legt `compose.multicast.yaml` fest, und der Begleiter
prüft jede Anfrage selbst, unabhängig vom Server:

- Er läuft im Netz des Rechners (`network_mode: host`), aber **nicht als root**: als der Benutzer aus
  `PUID`/`PGID`, wie der Server. Er ist nicht privilegiert, hat keine Capabilities (`cap_drop: [ALL]`,
  `no-new-privileges`), und sein Dateisystem ist nur lesbar.
- Er öffnet keinen Netzwerk-Port und sendet nie Daten. Er hört nur auf dem Unix-Socket
  `multicast/multicast.sock` (Rechte `0600`) und nimmt nur Anfragen eines Prozesses mit derselben
  Benutzernummer an.
- Er tritt nur Multicast-Gruppen bei, nie den Steuerbereichen des Heimnetzes (`224.0.0.0/24`,
  `239.255.255.250`, `ff02::/16`), nur auf Ports ab 1024, nur auf den Schnittstellen seiner Liste und
  höchstens 60-mal je Minute.
- Er sieht nur den Ordner `multicast/`: nicht `config/`, nicht `cache/`, keine Medien und keinen
  Schlüssel aus der Umgebung des Servers.

Welche Gruppen der Server überhaupt anfragt, entscheidest du: Jede Multicast-Quelle braucht deine
**Freigabe** (Verwaltung → Fernsehen), genau mit Gruppe, Port und Schnittstelle. Die Schnittstelle
wählst du bei der Freigabe; vorgeschlagen ist die mit der Standardroute. Ohne Freigabe bleiben die
Sender aus. Eine Adresse sieht zum Beispiel so aus: `udp://239.1.1.1:5000`, mit fester Quelle
`rtp://198.51.100.7@239.1.1.2:5000`.

**Was du selbst einstellst.** Slouchcat ändert nichts an Router, Firewall, Rechner, Bridge oder
Switch. Kommt nach der Freigabe nichts an, zeigt die Verwaltung das Fehlerbild. Diese Schritte machst
du selbst:

1. **Router.** Multicast muss bis zum Rechner kommen. Wie der Router das tut (IGMP-Proxy, VLAN des
   Anbieters), steht in der Anleitung deines Anbieters.
2. **Firewall des Rechners.** Läuft dort eine Firewall, muss sie die UDP-Pakete der Gruppen auf ihren
   Ports durchlassen.
3. **IGMP-Snooping an der Bridge oder am Switch.** Läuft Docker in einer VM oder einem LXC-Container auf
   einem Virtualisierungs-Host mit Linux-Bridge, ist das der Regelfall: Die Bridge lernt per
   IGMP-Snooping, wer eine Gruppe will. Ohne Querier läuft diese Mitgliedschaft nach einigen Minuten ab,
   und der Empfang endet («Multicast unterbrochen»). Schalte auf dem Host einen Querier ein oder das
   Snooping für diese Bridge aus (hier für die Bridge `vmbr0`, als root):

   ```bash
   cat /sys/class/net/vmbr0/bridge/multicast_snooping            # 1 = Snooping an
   echo 1 > /sys/class/net/vmbr0/bridge/multicast_querier        # Querier ein
   # oder stattdessen:
   echo 0 > /sys/class/net/vmbr0/bridge/multicast_snooping       # Snooping aus
   ```

   Das gilt bis zum Neustart. Dauerhaft trägst du die Zeile mit `post-up` beim Abschnitt der Bridge in
   `/etc/network/interfaces` ein, zum Beispiel
   `post-up echo 1 > /sys/class/net/vmbr0/bridge/multicast_querier`. An einem Switch mit IGMP-Snooping
   schaltest du den Querier in seiner Verwaltung ein.
4. **`rp_filter` bei mehreren Schnittstellen.** Hat der Rechner einen zweiten Anschluss oder ein VLAN
   für das Fernsehen, verwirft ein strenger `rp_filter` die Pakete am Rechner, bevor der Server sie
   sieht. Stelle ihn für diese Schnittstelle auf «locker» (`2`; der Kern nimmt den höheren Wert von
   `all` und der Schnittstelle):

   ```bash
   sysctl net.ipv4.conf.all.rp_filter net.ipv4.conf.eth1.rp_filter
   sudo sysctl -w net.ipv4.conf.eth1.rp_filter=2
   echo 'net.ipv4.conf.eth1.rp_filter = 2' | sudo tee /etc/sysctl.d/90-slouchcat-multicast.conf
   ```

   Bei einem VLAN wie `eth0.20` schreibst du im Namen der Einstellung `eth0/20`.

**Aktualisieren.** Das Update per Knopf erstellt einen eingeschalteten Multicast-Begleiter mit der neuen
Fassung neu, gleich nach dem gesunden Start von Slouchcat; gelingt das nicht, gilt das Update trotzdem, und
die Meldung nennt es. Das kann der Updater-Begleiter mit Konzept 33. Das Update auf diese Fassung selbst
führt noch der alte aus: Hattest du den Multicast-Begleiter schon vorher, ruf danach einmal
`docker compose up -d` auf. Beim Update von Hand zieht `docker compose up -d` ihn ohnehin mit.

**Entfernen.** Mit dem Schalter auf der Karte, oder von Hand: `compose.multicast.yaml` aus `COMPOSE_FILE`
streichen, dann

```bash
docker compose up -d
docker rm -f slouchcat-multicast
```

Der Ordner `multicast/` und die Zusatzdatei können danach weg.

### Pause beim Fernsehen: wo der Server speichert

Pausiert jemand beim Fernsehen, speichert der Server den Sender ab dieser Stelle in einem Ordner, bis die Pause
endet (Konzept 31, Abschnitt 12; ADR 0060). Ohne Pause schreibt er dort nichts. Je Pause entsteht ein
Unterordner `p-…`; am Ende der Pause löscht der Server ihn, beim Start löscht er alle Reste `p-*` und sonst
nichts. Der Ordner kommt nur aus `.env`, nicht aus der Verwaltung:

```bash
# Leer lassen: dann gilt /cache/live-pause, also cache/live-pause auf deinem Rechner.
#SLOUCHCAT_LIVE_PAUSE_DIR=
```

**Platzbedarf.** Er hängt von der Datenrate der Sender ab: Je Minute Pause etwa die Datenrate mal 60 s, bei
einem HD-Sender mit 8 Mbit/s rund 60 MB je Minute und rund 1,8 GB für 30 Minuten (gerechnet, nicht gemessen).
Zwei Pausen brauchen doppelt so viel, auch auf demselben Sender. Wie lange eine Pause höchstens dauert
(Vorgabe 30 Minuten, 0 schaltet die Pause aus) und wie viel alle Pausen zusammen belegen dürfen (Budget,
Vorgabe 10 GiB), stellst du in der Verwaltung unter Fernsehen → Einstellungen ein. Zusätzlich lässt der Server
im Dateisystem des Ordners immer 2 GiB frei.

**Eigener Ordner.** Soll die Pause auf einer anderen Platte liegen, hängst du sie in `compose.override.yaml` ein
(wie im Abschnitt 3) und trägst den Pfad im Container ein:

```yaml
services:
  slouchcat:
    volumes:
      - /srv/slouchcat-pause:/live-pause
```

```bash
SLOUCHCAT_LIVE_PAUSE_DIR=/live-pause
```

Der Ordner auf dem Rechner muss dem Benutzer aus `PUID`/`PGID` gehören, und Gruppe und andere dürfen darin
nicht schreiben (etwa `chmod 0700`); sonst lehnt der Server ihn als «nicht brauchbar» ab. Eine lokale, schnelle Platte ist am
besten: Je Pause schreibt der Server die Datenrate des Senders, beim Fortsetzen liest er ebenso viel. Ist der
Ordner zu langsam, meldet die Pause früh «Pause-Speicher voll».

**Im Arbeitsspeicher (tmpfs).** Einen eigenen Weg für den Arbeitsspeicher gibt es nicht; du legst ein tmpfs auf
den Ordner. `compose.yaml` enthält dafür ein auskommentiertes Beispiel. Übernimm es in `compose.override.yaml`
und trage den Pfad in `.env` ein:

```yaml
services:
  slouchcat:
    tmpfs:
      - /run/slouchcat/live-pause:size=4g,mode=0700,uid=${PUID:-1000},gid=${PGID:-1000}
```

```bash
SLOUCHCAT_LIVE_PAUSE_DIR=/run/slouchcat/live-pause
```

Rechne die Grösse so: gleichzeitige Pausen mal Platz je Pause, **plus 2 GiB**, die der Server frei lässt. Mit
`size=4g` bleiben also rund 2 GiB für Pausen, etwa eine HD-Pause von 30 Minuten. Das tmpfs belegt Arbeitsspeicher
des Rechners, solange Pausen laufen; ein Neustart des Containers leert es.

**Nie unter `/config` und nie in einer Bibliothek.** Der Server prüft den Ordner beim Start und vor jeder
Pause: Er muss ein absoluter Pfad sein, nicht `/`, nicht gleich, in oder über `/config` oder einem
Bibliotheksordner (auch nicht über einen symbolischen Link), und der Server muss darin schreiben dürfen. Besteht
der Ordner die Prüfung nicht, läuft Fernsehen ohne Pause: Jede Pause wird abgelehnt, und die Verwaltung zeigt
beim Pause-Speicher den Zustand «Nicht brauchbar» mit dem Pfad. Den Grund nennt das Protokoll:

```bash
docker compose logs slouchcat | grep "live pause store"
```

Das Feld `problem` heisst `config` (zu nahe an `/config`), `library` (zu nahe an einer Bibliothek), `relative`
(kein absoluter Pfad oder `/`), `create` (Ordner nicht anlegbar) oder `writable` (der Server darf nicht
schreiben, meist falscher Eigentümer). Danach den Ordner oder `SLOUCHCAT_LIVE_PAUSE_DIR` richten und den
Container neu starten (`docker compose up -d`).

### Aufnahmen von Fernsehen: der Aufnahmeordner (freiwillig)

Aufnahmen von Fernsehen (Konzept 32) speichert Slouchcat in **einem eigenen Ordner**, nie in einer
Bibliothek und nie unter `/media`, das nur lesbar eingehängt ist. Ohne Aufnahmeordner ist die
Aufnahmefunktion aus, und in den Apps erscheint nichts davon. Wie man aufnimmt, steht in
`docs/benutzer/aufnahmen.md`.

**Einrichten.** Den Ordner hängst du mit einer Zusatzdatei schreibbar unter `/recordings` ein. Hol sie im
Ordner von Slouchcat und leg den Aufnahmeordner an, **bevor** du startest:

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.recordings.yaml
sudo mkdir -p /srv/aufnahmen
sudo chown 1000:1000 /srv/aufnahmen   # deine Werte aus PUID und PGID
```

Fehlt der Ordner beim Start, legt ihn Docker an, und er gehört `root`: Der Server darf dann nicht darin
schreiben. Beim ersten Mal muss er ganz leer sein. Auf einer eigenen Platte nimmst du darum einen
Unterordner, nicht ihre oberste Ebene, wo oft schon `lost+found` liegt.

In `.env` nennst du die Datei in deiner `COMPOSE_FILE`-Zeile, dazu den Ordner auf deinem Rechner.
`/recordings` gehört zu den freigegebenen Wurzeln:

```bash
COMPOSE_FILE=compose.yaml:compose.recordings.yaml
# Der Aufnahmeordner auf deinem Rechner (leer, nur für Aufnahmen) …
RECORDINGS_DIR=/srv/aufnahmen
# … und /recordings als freigegebene Wurzel neben den Medien.
SLOUCHCAT_BROWSE_ROOTS=/media,/recordings
```

Stehen in der Zeile schon andere Dateien, bleiben sie stehen. Nutzt du den Updater-Begleiter (Abschnitt 8),
steht `compose.updater.yaml` **am Schluss**, zum Beispiel
`COMPOSE_FILE=compose.yaml:compose.intel.yaml:compose.recordings.yaml:compose.updater.yaml`. Hast du in
`SLOUCHCAT_BROWSE_ROOTS` schon eigene Wurzeln, ergänzt du dort nur `,/recordings`.

Danach `docker compose up -d`. Den Ordner legst du als Administrator in der Verwaltung fest: Verwaltung →
Fernsehen → Aufnahmen, «Ordner wählen». Auf derselben Seite stellst du das Kontingent ein: ab Werk 50 GB je
Konto, für einzelne Konten ein eigener Wert zwischen 1 und 100 000 GB.

**Bestehende Installation.** Aufnahmen gibt es ab Fassung 1.61.0. Update zuerst Slouchcat wie gewohnt
(Abschnitt 8). Auch der Updater-Begleiter legt dabei die neue Zusatzdatei **nicht** an: Er ersetzt nur
Dateien, die schon in deiner `COMPOSE_FILE`-Zeile stehen. Geh danach die Schritte oben einmal von Hand durch
und ruf `docker compose up -d` auf. Ab dann gehört `compose.recordings.yaml` zu den Dateien, die der
Updater-Begleiter kennt und bei späteren Updates nachzieht, sofern du sie nicht selbst geändert hast.

**Plätze beim Anbieter.** Jeder Sender, den Slouchcat empfängt, belegt einen Empfangsplatz seiner Quelle,
beim Schauen wie beim Aufnehmen. Wer denselben Sender schaut, der gerade aufgenommen wird, teilt den Empfang
und braucht keinen zweiten Platz. Viele Zugänge erlauben nur **einen** Platz. Dann gilt:

- Solange eine Aufnahme läuft, lässt sich kein anderer Sender dieses Zugangs schauen; Slouchcat meldet, dass
  alle Plätze belegt sind.
- Schaut beim Beginn einer Aufnahme jemand einen anderen Sender, wird er nicht verdrängt: Die Aufnahme wartet
  auf den Platz, und der Anfang kann fehlen.
- Eine laufende Aufnahme behält ihren Platz bis zu ihrem Ende, **auch wenn die Quelle gestört ist** und
  nichts ankommt. Der Server versucht es so lange weiter. Den Platz frei macht nur, wer die Aufnahme beendet:
  das Profil, das sie angelegt hat, oder das Hauptprofil des Kontos.

Erlaubt dein Anbieter mehr Plätze, trägst du die Zahl an der Quelle ein (Verwaltung → Fernsehen → Quellen).

**Was der Server prüft.** Bevor er einen Ordner übernimmt, prüft er sechs Dinge, ohne dabei etwas zu
schreiben: Der Ordner liegt unter einer freigegebenen Wurzel (auch nach Auflösen symbolischer Links), er ist
nicht `/` und weder gleich, in noch über `/config`, dem Cache oder dem Pause-Speicher, er ist weder gleich,
in noch über einem Bibliotheksordner, er besteht und ist ein echter Ordner, er ist leer oder trägt schon die
Marke dieser Installation (und liegt in keinem Ordner, der selbst eine Marke trägt), und der Server darf darin
schreiben. Fällt eine Prüfung durch, nennt die
Verwaltung sie, und nichts wird gespeichert. Umgekehrt lehnt
die Verwaltung eine neue Bibliothek gleich, in oder über dem Aufnahmeordner ab. Zwei Hinweise halten den
Ordner nicht auf: wenn Gruppe oder andere darin schreiben dürfen (auf einer NAS-Freigabe üblich), und wenn er
auf demselben Dateisystem wie `/config` oder der Cache liegt. Dann kann ein voller Aufnahmeordner auch den
Server füllen; der Server lässt immer 2 GiB frei.

**Die Marke.** In einen leeren Ordner legt der Server beim Festlegen die Datei `.slouchcat-recordings`. Sie
nennt die Installation und ob sie im Testbetrieb läuft. Lösche oder ändere sie nicht: Ohne passende Marke
schreibt der Server nichts in den Ordner (Zustand «nicht verfügbar» oder «fremd»). Ziehst du den Ordner samt
Marke um, nimmt der Server den neuen Ort wieder an. Für die Konten legt er darunter `accounts/` mit einem
Ordner je Konto an (Rechte `0700`).

**Testinstanzen.** Eine Kopie von produktiv im Testbetrieb (`SLOUCHCAT_SANDBOX=on`) hängt den
Aufnahmeordner von produktiv nie schreibbar ein; `scripts/env/refresh.sh` übernimmt
`compose.recordings.yaml` nicht, und die Skripte halten an, wenn `/recordings` oder der Ordner von produktiv
doch schreibbar eingehängt ist. Ist der Ordner von produktiv dort nur lesbar zu sehen, zeigt der Server den
Zustand «nur lesen» und schreibt nichts hinein. Für eigene Versuche nimmst du einen eigenen, leeren Ordner an
einem anderen Ort als `/recordings`; er bekommt die Marke des Testbetriebs. Wie du ihn auf test und dev
einhängst, steht in `docs/dev/UMGEBUNGEN.md`, Abschnitt «Aufnahmen auf dev und test: ein eigener
Versuchsordner».

**Den Zustand sehen.** Beim Start schreibt der Server den Zustand ins Protokoll:

```bash
docker compose logs slouchcat | grep "recording folder"
```

`state` ist `unset` (kein Ordner), `ok`, `unavailable` (Ordner oder Marke fehlt, oder er ist nicht
beschreibbar), `foreign` (die Marke gehört zu einer anderen Installation, oder der Ordner liegt in einem Ordner mit
einer Marke) oder `readonly` (Testbetrieb mit dem Ordner der eigenen Installation von produktiv); `failed_checks`
nennt die Prüfungen, die durchfallen.

## 5. Einrichten

Beim ersten Aufruf führt dich ein Assistent durch neun Schritte. Links stehen alle Schritte in einer
Leiste (auf dem Handy hinter dem Knopf «Einrichtung»), ein Haken zeigt, was erledigt ist. Pflicht sind
nur Sprache, Konto und mindestens eine Bibliothek; alles Übrige kannst du **überspringen**, dann gilt
die Empfehlung.

1. **Sprache** — Deutsch (Schweiz), Deutsch (Deutschland) oder Englisch. Die Oberfläche wechselt
   sofort; die Vorschau zeigt ein Datum und eine Zahl in dieser Sprache.
2. **Konto** — deine E-Mail-Adresse, ein Passwort (mindestens 10 Zeichen) sowie Name und Farbe
   deines ersten Profils. Dieses Konto ist der Eigentümer und darf alles. Ab hier bist du angemeldet.
3. **Region** — das Land, nach welchem Land die Altersfreigaben gelten (Deutschland, Österreich,
   Schweiz, Grossbritannien, USA) und in welchen Sprachen Slouchcat Titel und Beschreibungen lädt.
   Keine Sprache ist Pflicht. Der Schalter «… ins Radio-Angebot aufnehmen» nimmt das Land ohne Sender
   ins Webradio auf; die Sender markierst du später unter Verwaltung › Radio. Die **Zeitzone** des
   Servers siehst du hier nur: Sie steht als `TZ` in `.env` und ist der eine Wert, der nur dort
   geht. Weicht sie von der deines Browsers ab, zeigt der Assistent die passende Zeile für `.env`;
   sie gilt nach einem Neustart des Containers.
4. **Dienste** — die Schlüssel für TMDB, TheTVDB, Fanart.tv, YouTube, Trakt und Google Books, die
   E-Mail mit Testmail, Web-Push für dieses Gerät und der Telegram-Bot. Empfohlen sind TMDB und
   E-Mail: Ohne TMDB zeigt Slouchcat nur Dateinamen, und ohne bekannte Altersfreigabe ist jeder Titel
   für Profile unter 18 gesperrt. Bei jedem Dienst steht der Link, wo du den Schlüssel beantragst.
   «Prüfen» fragt den Dienst; einen abgelehnten Schlüssel bietet «Weiter» zum Entfernen an. Werte aus
   `.env` erscheinen mit «aus .env» und lassen sich hier nicht ändern.
5. **Wiedergabe** — was der Server im Container vorfindet, und womit er Videos umwandelt:
   «Automatisch (empfohlen)», jeder Grafikchip, der die Probe beim Start bestanden hat, oder «Nur
   Prozessor». Ein Chip, dessen Probe scheiterte, steht ausgegraut mit dem Grund daneben. Die Wahl
   gilt nach einem Neustart; Slouchcat startet beim Abschliessen einmal selbst neu, wenn sie vom
   laufenden Chip abweicht. **`SLOUCHCAT_HW` in `.env` hat Vorrang** vor dieser Wahl (dann steht «aus
   .env» da). Geht ein gewählter Chip später nicht mehr, etwa nach einem Treiberwechsel, nimmt
   Slouchcat die automatische Wahl und meldet es auf der Übersicht. Dazu der Schalter «Vorschau beim
   Spulen» für die neuen Video-Bibliotheken des nächsten Schritts.
6. **Bibliotheken** — «Bibliothek hinzufügen» öffnet denselben Dialog wie unter Verwaltung ›
   Bibliotheken: Art (Video, Hörbücher, Podcasts) und Ordner. Jeder Ordner trägt seinen **Inhalt**
   (Filme oder Serien; eine Video-Bibliothek darf beide mischen) und seine **Metadatenquellen**. Den
   Ordner wählst du mit «Durchsuchen …» unter den freigegebenen Wurzeln (`SLOUCHCAT_BROWSE_ROOTS`).
   Der Pfad ist der Pfad **im Container**, also `/media/Filme`, nicht `/mnt/nas/medien/Filme`. Der
   erste Scan beginnt sofort.
7. **Haushalt** — weitere Profile mit Name, Altersstufe, Farbe und auf Wunsch einer PIN. Gäste mit
   eigenem Konto lädst du später unter Verwaltung › Konten ein.
8. **Zugriff** — die öffentliche Adresse (für Einladungen, E-Mails und Push; die Adresse, unter der
   du gerade zugreifst, steht als Vorschlag da) und die tägliche Suche nach neuen Versionen.
   Slouchcat sendet keine Nutzungsdaten.
9. **Zusammenfassung** — je Schritt, was gilt, mit «Ändern». «Einrichtung abschliessen» zeigt danach
   den ersten Scan jeder Bibliothek und den Weg zur Startseite.

**Abbrechen und weitermachen.** Was ein Schritt gespeichert hat, bleibt. Bis die Einrichtung
abgeschlossen ist, führt dich jede Anmeldung zum ersten offenen Schritt. «Später fortsetzen» in der
Leiste bringt dich für diese Anmeldung zur Startseite; die Übersicht der Verwaltung zeigt dann ein Band
«Einrichtung fortsetzen». Nur der Eigentümer sieht den Assistenten.

Der erste Durchlauf dauert bei einer grossen Sammlung Stunden; die Übersicht zeigt den Fortschritt,
und du kannst ihn jederzeit unterbrechen. Titel erscheinen, sobald sie eingelesen sind — du musst
nicht auf das Ende warten.

Eine Installation, die schon vor Version 1.35 eingerichtet war, sieht den Assistenten nicht.

### Meldungen an die Android-App: die Push-Weiterleitung

Die Android-App bekommt Push-Meldungen nicht direkt vom Server, sondern über die Push-Weiterleitung des
Projekts unter `https://push.slouchcat.com`. Sie reicht die verschlüsselten Meldungen an Google weiter
und liest sie nicht. Der Server erkennt ihre Push-Adressen am Ursprung und schickt dorthin kürzere
Meldungen (höchstens 350 Zeichen Text); nur wenn die Weiterleitung meldet, dass das Handy die App nicht
mehr hat, löscht er das Abo, jeden anderen Fehler versucht er erneut. Dafür steht in `.env`:

```bash
# Ursprung der Push-Weiterleitung; leer = https://push.slouchcat.com.
SLOUCHCAT_PUSH_RELAY=
```

Ändern musst du den Wert nur, wenn du eine eigene Push-Weiterleitung betreibst oder das Projekt sie
umzieht; dann für die Zeit des Umzugs alte und neue Adresse durch Komma getrennt. Der Server muss die
Weiterleitung über deren **öffentliche Adresse** im Internet erreichen, auch wenn die Handys im Heimnetz
sind: Ein Server ohne Zugang nach draussen kann der App keine Meldungen schicken.

### Einstellungen für Testinstanzen

Drei Einstellungen in `.env` sind für **Testinstanzen** gedacht, also Kopien eines produktiven Servers,
an denen man ein neues Release ausprobiert. Auf einer normalen Installation bleiben sie leer; die
Vorlage `.env` führt sie auskommentiert.

| Einstellung | Werte | Wirkung |
|---|---|---|
| `SLOUCHCAT_UPDATE_CHANNEL` | leer oder `stable`, `candidate` | Leer und `stable`: Update-Prüfung und Updater-Begleiter lesen das Release «latest», wie ohne die Einstellung. `candidate`: beide lesen den Kandidaten, also ein Release vor seiner Freigabe |
| `SLOUCHCAT_SANDBOX` | `on`, `off` oder leer | «Testbetrieb». Mit `on` sendet der Server nichts nach aussen (E-Mail, Push, Telegram) und ändert nichts in Seerr, Radarr und Sonarr; Podcast-Downloads und das Löschen von Dateien der Bibliothek sind aus. Fernsehen läuft wie produktiv (siehe unten) |
| `SLOUCHCAT_INSTANCE_NAME` | freier Text, höchstens 20 Zeichen | Erscheint als Marke in der Kopfzeile und vor dem Seitentitel, damit man die Kopie nicht mit dem Original verwechselt |

- **Ein falscher Wert verhindert den Start.** Bei `SLOUCHCAT_UPDATE_CHANNEL` startet dann weder der
  Server noch der Begleiter. Bei `SLOUCHCAT_SANDBOX` zählen nur `on`, `off` und leer; `true`, `1` oder
  `On` verhindern den Start ebenso.
- Der Begleiter startet auch nicht, wenn neben `SLOUCHCAT_UPDATE_CHANNEL` zugleich
  `SLOUCHCAT_UPDATE_MANIFEST_URL` gesetzt ist.
- **Wer `candidate` auf einem eigenen Server setzt, bekommt Releases, bevor sie freigegeben sind.** Das
  ist dann seine Wahl.
- **Die Marke `config/sandbox-required`:** Liegt diese Datei im Ordner `config/`, startet der Server
  nur mit `SLOUCHCAT_SANDBOX=on`. Der Server legt sie selbst an, sobald er einmal im Testbetrieb
  startet; danach läuft dieser Ordner `config/` nie mehr ohne Testbetrieb. Wer eine Kopie eines
  produktiven Servers anlegt, legt die Datei **vor dem ersten Start** selbst hinein
  (`touch config/sandbox-required`): Ohne Marke und ohne `on` verhielte sich die Kopie wie das
  Original. Auf einer normalen Installation legst du sie nicht an. Hast du den Testbetrieb dort
  versehentlich eingeschaltet, löschst du die Datei wieder, bevor du ohne ihn startest.
- **Fernsehen im Testbetrieb läuft wie produktiv** (Entscheid vom 14. Dezember 2026): Bereithalten,
  Nachlauf, Nachbarsender, die Prüfung nach einer Multicast-Freigabe, Xtream und die Programmdaten nach
  Zeitplan laufen wie auf dem Original; die Zahl der Empfänge begrenzen nur die Plätze je Quelle. **Eine
  Kopie hat dieselben Zugänge wie das Original, und jeder Empfang dort belegt beim Anbieter einen Platz
  des Haushalts**, auch ein bereitgehaltener Sender ohne Zuschauer. Bei einem Anbieter mit ein bis zwei
  Plätzen kann eine laufende Kopie den Haushalt aussperren. Die frühere Einstellung
  `SLOUCHCAT_SANDBOX_LIVE_SLOTS` gibt es nicht mehr; steht sie noch in `.env`, wirkt sie nicht und
  stört den Start nicht.

## 6. Von aussen erreichbar machen (HTTPS)

Im Heimnetz reicht `http://…:8096`. Von unterwegs brauchst du HTTPS: Browser verlangen es für die
Installation als App und für die Offline-Wiedergabe.

Slouchcat bringt dafür Caddy mit. Du brauchst einen Namen (eine Domain oder einen DynDNS-Namen), der
auf deinen Anschluss zeigt, und im Router die Weiterleitung der Ports 80/tcp, 443/tcp und 443/udp auf
den Rechner.

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/Caddyfile
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.https-only.yaml
```

In `.env`:

```bash
SLOUCHCAT_DOMAIN=media.beispiel.ch
ACME_EMAIL=du@beispiel.ch
SLOUCHCAT_TRUSTED_PROXIES=172.18.0.0/16
SLOUCHCAT_PUBLIC_URL=https://media.beispiel.ch
COMPOSE_FILE=compose.yaml:compose.https-only.yaml
```

`SLOUCHCAT_TRUSTED_PROXIES` sagt dem Server, wessen Angabe «von welchem Gerät kommt diese Anfrage»
er glauben darf. Trag das Docker-Netz von Caddy ein — `docker network inspect slouchcat_default`
zeigt es, meistens `172.18.0.0/16`. Der Wert `private` tut es auch, vertraut aber jedem Gerät in
deinem Heimnetz; der Server warnt dann beim Start.

Ohne diese Angabe sieht der Server alle Anfragen von der Adresse des Proxys. Dann teilen sich alle
Geräte die Bremsen gegen zu viele Versuche (Anmelden, das Prüfen des Servers durch die Android-Apps,
das Koppeln eines Fernsehers): wer aus dem Internet viele Anfragen schickt, sperrt dann alle aus.

Dann:

```bash
docker compose --profile https up -d
docker compose --profile https logs -f caddy
```

Das Zertifikat holt Caddy selbst; im Protokoll steht `certificate obtained successfully`. Danach ist
die Seite unter `https://media.beispiel.ch` erreichbar.

`compose.https-only.yaml` nimmt dem Rechner den offenen Port 8096 weg, sodass alles über Caddy läuft.
Das gehört dazu: `SLOUCHCAT_TRUSTED_PROXIES=private` vertraut jedem Absender aus dem Heimnetz, und
solange 8096 offen bliebe, könnte ein Gerät im Heimnetz sich damit eine fremde Adresse zuschreiben.

Das Volume `caddy_data` nicht löschen — darin liegen die Zertifikate. `docker compose down -v` löscht es.

### Fernsehen hinter einem Reverse Proxy

Ein Sender ist eine Antwort ohne Ende: Der Server schickt den Strom, solange jemand schaut, und in
Pausen der Quelle jede Sekunde ein Lebenszeichen. Der mitgelieferte Caddy reicht das ohne Puffer
durch. Für einen eigenen Proxy (Nginx Proxy Manager, nginx, Traefik, ein anderer Caddy) gilt:

- **Keine Pufferung** für `/api/v1/live/`. Der Server setzt dafür `X-Accel-Buffering: no`; nginx und
  Nginx Proxy Manager halten sich daran.
- **Kein Lese-Timeout unter 60 Sekunden.**
- **Anfragekörper bis 51 MiB**, wenn du Senderlisten als Datei hochlädst (die Liste darf 50 MiB gross
  sein, dazu kommt der Rahmen des Formulars). nginx lässt ab Werk nur 1 MB zu; dort heisst das
  `client_max_body_size 51m`.
- **`X-Forwarded-For` setzen** und den Proxy in `SLOUCHCAT_TRUSTED_PROXIES` eintragen, wie oben.

Beispiele für nginx, Nginx Proxy Manager, Traefik und Caddy stehen in `deploy/README.md`, Abschnitt
«Eigener Reverse-Proxy».

**Cloudflare und ähnliche Dienste.** Veröffentlichst du die Installation über den Proxy von
Cloudflare (orange Wolke), geht jeder Fernsehstrom durch Cloudflare. Die Bedingungen der Tarife ohne
Enterprise schliessen Video über das normale CDN aus. Ob du es trotzdem tust, entscheidest du.
Slouchcat baut kein VPN und ändert kein Netz. Wege ausserhalb von Slouchcat: ein Name ohne
zwischengeschalteten Proxy (bei Cloudflare «DNS only») oder ein eigener Tunnel.

### Fernsehen «Nur im Heimnetz»

Manche Anbieter erlauben den Empfang nur im eigenen Anschluss. Ob ihre Bedingungen das Schauen
unterwegs erlauben, prüfst du. Dafür hat jede Quelle den Schalter «Nur im Heimnetz»: Bei
Multicast-Quellen ist er ab Werk an, bei allen anderen aus. Ist er an, sehen Geräte ausser Haus die
Sender dieser Quelle nicht; für sie gibt es die Sender nicht.

**Was «im Heimnetz» heisst.** Massgeblich ist die Adresse des Geräts, wie der Server sie sieht. Ab
Werk zählen die privaten Bereiche (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`,
`169.254.0.0/16`, `fc00::/7`, `fe80::/10`) und, mit dem Multicast-Begleiter, die globalen
IPv6-Präfixe seiner Schnittstellen, nicht aber Loopback und die Netze der eigenen Schnittstellen des
Servers (etwa das Docker-Netz): Dort sieht der Server oft ein Gateway statt des Geräts. Trägst du in
den Einstellungen von Fernsehen eigene Netze des Heimnetzes ein, gelten **statt** der privaten
Bereiche genau diese; die IPv6-Präfixe des Begleiters zählen weiter. Läuft der Server hinter
rootless Docker, Podman oder Docker Desktop oder im Netz des Hosts, trag die Netze deines Heimnetzes
ein.

**Hinter einem Reverse Proxy** sieht der Server die Adresse des Geräts nur, wenn der Proxy in
`SLOUCHCAT_TRUSTED_PROXIES` eingetragen ist und `X-Forwarded-For` setzt. Kommt eine Anfrage mit
`X-Forwarded-For` oder `Forwarded` von einem Proxy, der dort **nicht** eingetragen ist, gilt das
Gerät als ausser Haus. Die Übersicht von Fernsehen meldet das bis eine Stunde nach der letzten
solchen Anfrage, ohne Adresse und ohne Kopfzeile, als «Anfragen über einen nicht eingetragenen
Proxy». Siehst du die Meldung, trag den Proxy ein.

**Der eingetragene Proxy muss das Gerät nennen.** Ein Proxy aus `SLOUCHCAT_TRUSTED_PROXIES` muss
`X-Forwarded-For` setzen. Fehlt die Kopfzeile, kennt der Server das Gerät nicht, und jedes Gerät
hinter diesem Proxy gilt als ausser Haus. Dasselbe trifft Geräte, die direkt auf den Port des Servers
gehen, wenn ihre Adresse in der Liste steht: Mit `SLOUCHCAT_TRUSTED_PROXIES=private` ist jedes Gerät
des Heimnetzes ein eingetragener Proxy. Nutzt du «Nur im Heimnetz» und lässt Geräte des Heimnetzes
direkt auf den Port, trag deshalb die genaue Adresse des Proxys ein (zum Beispiel
`192.168.1.10/32`), nicht `private`. Die Übersicht von Fernsehen meldet diesen Fall ebenso, als
«Anfragen von einem eingetragenen Proxy ohne Angabe des Geräts».

**Zu Hause über den öffentlichen Namen.** Greifen deine Geräte auch zu Hause über einen fremden
Proxy wie Cloudflare zu, kommen sie mit der öffentlichen Adresse deines Anschlusses an und gelten als
ausser Haus; ihr Strom geht ebenfalls durch den fremden Dienst. Ein **lokaler Namenseintrag** behebt
beides: Im DNS deines Heimnetzes (Router, Unbound, Pi-hole) zeigt der öffentliche Name auf die
Adresse deines Reverse Proxys im Heimnetz. Mit Unbound zum Beispiel:

```text
local-data: "media.beispiel.ch. IN A 192.168.1.10"
```

Dann gehen die Geräte zu Hause direkt zum Proxy, und der Server sieht ihre Adresse im Heimnetz.

## 7. Sichern und wiederherstellen

Die Verwaltung hat unter «Sicherung» einen Knopf. Das Archiv enthält die Datenbank und die
Einstellungen, **keine Mediendatei**. Zwei Fassungen:

- **Mit Schlüssel** (eine Passphrase, die du dir merkst): enthält auch die verschlüsselten
  Einstellungen, Push-Abos, Telegram-Verknüpfungen und Sitzungen.
- **Ohne Schlüssel**: lässt diese Dinge weg; nach einer Wiederherstellung trägst du die Zugangsdaten
  neu ein. Private Podcast-Adressen bleiben im Archiv, weil ein Abo ohne seine Adresse wertlos wäre;
  der Dialog sagt es.

Die Archive liegen unter `config/backups`. Kopiere sie regelmässig irgendwo anders hin — ein Archiv
auf derselben Platte hilft nicht, wenn die Platte ausfällt.

Vor jeder Datenbank-Änderung durch eine neue Fassung sichert der Server die Datenbank von selbst und
behält die letzten fünf Stände.

## 8. Aktualisieren

Slouchcat prüft einmal täglich, ob es eine neuere Fassung gibt, und sagt es in der Verwaltung. Es
installiert nichts von selbst. Aktualisieren heisst:

```bash
cd ~/slouchcat
# SLOUCHCAT_VERSION in .env auf die neue Fassung setzen
docker compose pull
docker compose up -d
```

Beim ersten Start der neuen Fassung sichert der Server die Datenbank und wendet die Änderungen an.
Die Prüfung lässt sich in der Verwaltung abschalten; dann fragt der Server nirgends mehr nach. Antwortet die
Download-Adresse der Releases nicht (Netzfehler, Fehler 5xx), liest die Prüfung dieselbe Datei über die
GitHub-API; erst wenn auch das scheitert, meldet die Karte einen Fehler. Das zuletzt bekannte Update
bleibt dabei stehen.

### Update per Knopf: der Updater-Begleiter (freiwillig)

Wer das Update lieber in der Verwaltung anstösst, nimmt den **Updater-Begleiter** dazu. Dann steht auf
der Karte «Server» der Knopf «Update auf … installieren», sobald eine neuere Fassung da ist. Ohne
Begleiter zeigt der Knopf die zwei Befehle von oben. Ist der Begleiter eingerichtet, antwortet aber
nicht, sagt die Karte das und zeigt dieselben Befehle.

**Warum ein eigener Container.** Ein Update holt ein neues Image und startet den Container neu. Das kann
nur, wer Docker auf dem Rechner steuert, und wer Docker steuert (`/var/run/docker.sock`), hat
Root-Rechte auf dem ganzen Rechner. Darum bekommt nicht Slouchcat selbst diesen Zugang, sondern ein
kleines eigenes Programm im Container `slouchcat-updater`:

- Es hat keinen offenen Port, keine Benutzer, keine Medien und sieht weder `config/` (Datenbank,
  Schlüssel, Sicherungen) noch `cache/`: `compose.updater.yaml` legt bei ihm leere, schreibgeschützte
  Ordner darüber. Liegt einer der beiden Ordner ausserhalb des Slouchcat-Ordners, hängt der Begleiter
  ihn gar nicht erst ein (und verdeckt ihn darum auch nicht); Docker legt dann beim Start des
  Begleiters einen leeren Ordner `config/` oder `cache/` (Eigentümer root) im Slouchcat-Ordner an.
  Slouchcat erreicht es nur im internen Docker-Netz, mit einem geheimen Token aus `updater/token`.
- Es nimmt nur drei feste Aufträge an: «installiere die neueste Fassung», «Multicast-Begleiter ein» und
  «Multicast-Begleiter aus» (für Fernsehen, Abschnitt «Fernsehen über Multicast»). Welche Fassung die
  neueste ist, liest es selbst aus dem Release-Manifest; es installiert nur eine neuere Fassung und prüft
  vor dem Neustart den Fingerabdruck (Digest) des heruntergeladenen Images.
- Es ändert in `.env` nur den Wert der Zeile `SLOUCHCAT_VERSION=` (Anführungszeichen und ein
  Kommentar dahinter bleiben) und sichert die Datei vorher als `.env.bak-vor-<Fassung>` (nur für dich
  lesbar). Es löscht nie eine Sicherung und ersetzt keine: Gibt es den Namen schon (etwa von
  Hand angelegt), nimmt es `.env.bak-vor-<Fassung>-2`, `-3`, …; räume ältere von Hand auf.
  Schaltest du den Multicast-Begleiter ein oder aus, ändert es dazu die Zeile `COMPOSE_FILE=` um genau
  diesen einen Namen und sichert `.env` als `.env.bak-vor-multicast-an` oder `-aus`; nur von diesen
  Sicherungen räumt es ältere selbst weg und behält je die drei jüngsten.
- Es startet nur den Container `slouchcat` neu, mit genau den Compose-Dateien, mit denen er gestartet
  wurde, und danach den Multicast-Begleiter, wenn er eingeschaltet ist; Caddy und sich selbst lässt es
  stehen.

Wer das nicht will, lässt den Begleiter weg; alles andere bleibt gleich.

**Einrichten.**

```bash
cd ~/slouchcat
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.updater.yaml
mkdir -p updater
echo "SLOUCHCAT_DEPLOY_DIR=$(pwd)" >> .env
```

`SLOUCHCAT_DEPLOY_DIR` ist der **absolute** Pfad des Ordners mit `compose.yaml` und `.env`. Der
Begleiter hängt ihn unter genau diesem Pfad ein, damit `./config`, `./cache` und alle anderen Pfade
der Compose-Dateien bei ihm dasselbe bedeuten wie auf dem Rechner. Alle Compose-Dateien und `.env`
müssen in diesem Ordner liegen, sonst lehnt der Begleiter ab. Der Begleiter liest Variablen nur aus
den Env-Dateien, nie aus deiner Shell: Jede Variable, die eine Compose-Datei verwendet (zum Beispiel
`RENDER_GID` aus `compose.intel.yaml` oder `SLOUCHCAT_VERSION`), muss in `.env` stehen; nur mit
`export` gesetzt, fehlt sie beim Update.

Dann `compose.updater.yaml` **zu allen Dateien dazunehmen, die du bisher verwendest**, als letzte. Mit
`COMPOSE_FILE` in `.env` hängst du sie hinten an, zum Beispiel:

```bash
COMPOSE_FILE=compose.yaml:compose.nvidia.yaml:compose.updater.yaml
```

Wer die Dateien mit `-f` aufzählt, schreibt sie alle auf, zum Beispiel
`docker compose -f compose.yaml -f compose.https-only.yaml -f compose.intel.yaml -f compose.updater.yaml --profile https up -d`.
Danach `docker compose up -d`; `docker compose ps` zeigt nun auch `slouchcat-updater`. Fehlt eine Datei
in der Liste, fehlt sie auch nach dem Update (zum Beispiel der Grafikchip oder die Sperre von Port
8096 hinter Caddy).

**Was der Knopf tut.** Nach der Bestätigung arbeitet der Begleiter diese Schritte ab; die Karte zeigt,
wo er steht:

1. Manifest lesen und prüfen (nur eine neuere Fassung, mit Digest). Antwortet die Download-Adresse
   nicht, liest er es über die GitHub-API.
   Danach ersetzt er die offiziellen Compose-Dateien, die du nicht geändert hast, durch die des
   Releases; die alte Datei bleibt als `<Datei>.bak-vor-<Fassung>` liegen. Eine selbst geänderte Datei
   bleibt liegen und bekommt dann keine Neuerungen. **Eigene Anpassungen gehören darum in `.env` oder
   in eine eigene Override-Datei** (siehe Abschnitt 3), nicht in `compose.yaml` und die anderen
   offiziellen Dateien.
2. `.env` sichern und `SLOUCHCAT_VERSION` setzen.
3. Das neue Image holen (`docker compose pull slouchcat`, bei einem Fehler bis zu dreimal) und seinen Digest mit dem Manifest
   vergleichen. Weicht er ab, setzt er `.env` zurück und startet nichts neu.
4. Den Container `slouchcat` mit der neuen Fassung starten. Laufende Wiedergaben brechen dabei ab.
5. Bis zu **zehn Minuten** warten, bis der neue Server gesund ist und seine Fassung meldet. So viel
   Zeit hat auch eine lange Datenbank-Änderung. Stürzt der neue Container ab (dreimal neu gestartet
   oder endgültig beendet), wartet er nicht länger.
6. Alte Images aufräumen: Es bleiben die laufende und die vorherige Fassung (Ziel einer Rücknahme).

Während das Update läuft, lehnt der Server «Neu starten», eine Sicherung, eine Wiederherstellung und das
Schalten des Multicast-Begleiters ab (und die Karte blendet «Neu starten» aus); das Update selbst startet
nicht, solange eine Sicherung, eine Wiederherstellung oder ein Neustart ansteht oder der Updater-Begleiter
den Multicast-Begleiter schaltet. Bleibt eine Installation länger als 70 Minuten
stehen und der Begleiter antwortet nicht, zeigt die Karte sie als fehlgeschlagen. So lange dauert
selbst der längste Lauf nicht (Download bis 30 Minuten, zweimal bis 10 Minuten Warten, Rücknahme).

**Wenn die neue Fassung nicht startet.**

- **Ohne Datenbank-Änderung** nimmt der Begleiter das Update selbst zurück: alte Zeile in `.env`, alte
  Fassung starten. Die Karte meldet «zurückgenommen».
- **Mit Datenbank-Änderung** nimmt er nichts zurück, denn die alte Fassung ist für die geänderte
  Datenbank nicht gebaut. Die Karte meldet das und nennt die Sicherung, die der Server vor der Änderung
  angelegt hat (`config/backups/pre-migration-…`). Zurück geht es dann nur von Hand: Server anhalten
  (`docker compose stop slouchcat`), `config/slouchcat.db` durch diese Sicherung ersetzen und
  `config/slouchcat.db-wal` und `config/slouchcat.db-shm` löschen, falls vorhanden, die alte Fassung
  in `.env` eintragen (sie steht in `.env.bak-vor-<Fassung>`, bei belegtem Namen mit `-2`, `-3`, …) und `docker compose up -d`.

**Wenn der Begleiter mitten im Update anhält** (Neustart des Rechners, `docker compose down`), macht er
beim nächsten Start Ordnung: Vor dem Neustart des Servers setzt er `.env` aus `.env.bak-vor-<Fassung>`
zurück und meldet einen Fehler. Danach wartet er erneut bis zu zehn Minuten auf die neue Fassung
(die Karte zeigt so lange die Gesundheitsprüfung) und meldet «fertig», wenn sie gesund läuft, sonst
einen Fehler, ohne etwas zurückzunehmen; dann entscheidest du (Update von Hand wie oben oder die
Sicherung).

**Den Begleiter selbst aktualisieren.** Ab 1.18.0 folgt er dem Server von selbst: Nach einem Update
(und alle sechs Stunden) hebt er seine Fassung `SLOUCHCAT_UPDATER_VERSION` in `.env` auf die des Servers
und erstellt sich neu. Ein Begleiter **vor 1.18.0** kann das noch nicht (die Karte zeigt «Updater
veraltet» mit dem Befehl zum Kopieren); heb ihn einmal von Hand, mit der Fassung des Servers für
`X`. Der Befehl setzt die Zeile in `.env` oder hängt sie an, wenn sie fehlt:

```bash
cd <deploy-ordner> && (grep -q '^SLOUCHCAT_UPDATER_VERSION=' .env && sed -i 's/^SLOUCHCAT_UPDATER_VERSION=.*/SLOUCHCAT_UPDATER_VERSION=X/' .env || echo 'SLOUCHCAT_UPDATER_VERSION=X' >> .env) && docker compose up -d updater
```

Wer die Compose-Dateien mit `-f` aufzählt statt mit `COMPOSE_FILE`, hängt dieselbe `-f`-Liste an
(`docker compose -f compose.yaml -f compose.updater.yaml up -d updater`).

**Ohne Begleiter** bleibt es bei den zwei Befehlen von oben, nachdem du `SLOUCHCAT_VERSION` in `.env`
gesetzt hast: `docker compose pull` und `docker compose up -d`. Den Begleiter wieder entfernen:
`compose.updater.yaml` aus `COMPOSE_FILE` (oder der `-f`-Liste) streichen, dann
`docker compose up -d --remove-orphans`.

## 9. Was nicht geprüft ist

Zu einer ehrlichen Anleitung gehört, was in dieser Fassung **nicht** nachgewiesen wurde:

- **iPhone, iPad und Mac.** Im Projekt stand kein Apple-Gerät zur Verfügung. Die Weboberfläche ist für
  Safari gebaut, aber nie darauf gelaufen. Besonders die Offline-Wiedergabe auf dem iPhone ist offen.
- **AMD-Grafikchips (VAAPI).** Gebaut, nie auf echter Hardware gemessen.
- **Dauerhaftigkeit der Downloads über 30 Tage.** Geprüft sind drei Tage am Rechner; länger wurde nicht
  beobachtet, und auf Android wurde es nicht durchgeführt.
- **Multicast mit einer echten Gruppe.** Die Tests reichen den Socket über ein Paar lokaler Sockets
  weiter; einen echten Beitritt hat erst eine Installation mit Begleiter. Ob der Begleiter ohne
  besondere Rechte beitritt und der übergebene Socket im Server empfängt, auch bei Docker in einem
  LXC-Container, ist nicht geprüft.
- **Aufnahmen von Fernsehen auf Handy und Fernseher.** Die Seiten der Apps sind mit Tests ohne Gerät
  geprüft, die Dateien und ihre Umwandlung mit künstlichen Strömen. Ob Handy und Android TV eine Aufnahme
  abspielen, auch eine laufende, ist an keinem Gerät nachgewiesen. Wie viele Aufnahmen zugleich eine Platte
  trägt, ist nicht gemessen.
- **Pause beim Fernsehen über den Server.** Geprüft mit Tests gegen künstliche Ströme. Wie viele Pausen
  zugleich eine Platte oder ein tmpfs trägt und wie sich Browser, Handy und Fernseher dabei verhalten, ist
  nicht gemessen.

Alles Übrige ist mit Tests oder Messwerten belegt; der vollständige Nachweis steht im Abnahmebericht
(`docs/dev/ABNAHME-1.0.md`).

## 10. Wenn etwas klemmt

| Beobachtung | Woran es meistens liegt |
|---|---|
| Container wird nicht `healthy` | `docker compose logs slouchcat`. Häufig: `config/` gehört `root` statt dir, oder `config/` liegt auf einem Netzlaufwerk |
| «Kein Grafikchip erkannt» | Die GPU-Datei fehlt im `COMPOSE_FILE`, oder bei Intel/AMD fehlt `RENDER_GID` |
| Neue Dateien erscheinen nicht | Liegen die Medien auf einer SMB-Freigabe? Dann hält der Rechner das Verzeichnis zwischengespeichert; `deploy/README.md`, Abschnitt «Medien auf SMB-Freigaben», zeigt die Abhilfe. Mit dem Webhook von Radarr oder Sonarr (Verwaltung → Integrationen) entfällt das Warten ganz |
| Titel ohne Poster und Beschreibung | TMDB-Schlüssel fehlt oder ist ungültig; Verwaltung → Integrationen zeigt es |
| Wiedergabe startet nicht | Verwaltung → Streams zeigt, was läuft; Verwaltung → Übersicht zeigt die letzten Fehler |
| «Multicast-Begleiter fehlt» | Der Begleiter ist nicht eingeschaltet (Verwaltung → Fernsehen → Einstellungen, Karte «Multicast-Begleiter»; von Hand: `compose.multicast.yaml` fehlt im `COMPOSE_FILE`), der Ordner `multicast/` gehört nicht dem Benutzer aus `PUID`/`PGID`, oder der Begleiter startet nicht (`docker compose logs multicast`) |
| «Keine Multicast-Daten» | Schnittstelle, IGMP-Proxy des Routers, Firewall des Rechners, `rp_filter` (Abschnitt «Fernsehen über Multicast») |
| «Multicast unterbrochen» nach einigen Minuten | IGMP-Snooping ohne Querier an der Bridge oder am Switch (Abschnitt «Fernsehen über Multicast») |
| Pause beim Fernsehen wird abgelehnt, der Pause-Speicher steht auf «Nicht brauchbar» | Der Ordner aus `SLOUCHCAT_LIVE_PAUSE_DIR` liegt unter `/config` oder in einer Bibliothek, oder er gehört nicht dem Benutzer aus `PUID`/`PGID`; das Protokoll nennt den Grund (Abschnitt «Pause beim Fernsehen») |
| Pause beim Fernsehen ist schnell «voll» | Budget oder Höchstdauer in der Verwaltung zu klein, zu wenig Platz (der Server lässt 2 GiB frei; ein tmpfs braucht diese 2 GiB zusätzlich), oder der Ordner ist zu langsam |
| Der Aufnahmeordner lässt sich nicht wählen | Er gehört `root` statt dem Benutzer aus `PUID`/`PGID`, er ist nicht leer, oder `/recordings` fehlt in `SLOUCHCAT_BROWSE_ROOTS` (Abschnitt «Aufnahmen von Fernsehen») |
| Eine Aufnahme wartet, oder ein Sender meldet belegte Plätze | Der Zugang hat keinen freien Empfangsplatz; auch eine gestörte Aufnahme behält ihren bis zum Ende (Abschnitt «Aufnahmen von Fernsehen») |
| Sender «Nur im Heimnetz» fehlen zu Hause | Der Reverse Proxy fehlt in `SLOUCHCAT_TRUSTED_PROXIES`, oder die Geräte gehen über einen fremden Proxy (Abschnitt «Fernsehen ‹Nur im Heimnetz›») |
| Passwort vergessen | Es gibt keinen Zurücksetz-Weg von aussen. Die Sicherung zurückspielen oder die Datenbank in `config/` neu anlegen lassen (dann ist die Sammlung neu einzulesen) |

Fehler meldest du als Issue unter <https://github.com/SlouchCat/slouchcat/issues>. Hilfreich sind die
Fassung (Verwaltung → Übersicht), die letzten Zeilen aus `docker compose logs slouchcat` und was du
getan hast.

## Lizenz

Slouchcat steht unter der GNU Affero General Public License, Version 3. Das Image enthält ffmpeg aus
dem jellyfin-ffmpeg-Build unter der GPL; der Lizenzordner `/licenses` im Image und die Datei
`FFMPEG-NOTICE.md` jedes Releases nennen die Quelle und das schriftliche Quellcode-Angebot.
