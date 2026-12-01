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

`compose.yaml` startet den Container gehärtet: ohne Sonderrechte (`cap_drop: ALL`,
`no-new-privileges`), mit einer Obergrenze für Prozesse (`pids_limit`) und genug offenen Dateien
(`ulimits`). Du musst dafür nichts einstellen; auch die Dateien für den Grafikchip laufen so.
Ausnahme: Hast du `PUID=0` gesetzt (Container als root), fehlt root jetzt das Recht, fremde
Dateien trotz fehlender Berechtigung zu lesen. Gehören Medien oder `config` einem anderen Benutzer
und sind sie nicht für alle lesbar, findet Slouchcat sie nach dem Update nicht mehr. Dann `PUID` und
`PGID` auf den Besitzer der Ordner setzen.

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
| `SLOUCHCAT_SANDBOX` | `on`, `off` oder leer | «Testbetrieb». Mit `on` sendet der Server nichts nach aussen (E-Mail, Push, Telegram) und ändert nichts in Seerr, Radarr und Sonarr; Podcast-Downloads und das Löschen von Dateien der Bibliothek sind aus |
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

### Live-TV einrichten (ab 1.46.0)

Live-TV spielt Internetfernsehen aus IPTV-Quellen, die du selbst einträgst. Es braucht keinen weiteren Dienst,
keinen weiteren Container und keine Einstellung in der `.env`.

1. **Recht vergeben:** Unter Verwaltung → Konten den Schalter «Live-TV» am Konto einschalten, danach im Hauptprofil
   des Kontos an den Profilen, die fernsehen dürfen. Ab Werk haben nur Administratorkonten den Schalter, und Profile
   nur dann, wenn Profil und Konto ohne Altersgrenze sind. Ohne Recht sieht ein Profil Live-TV gar nicht.
2. **Quelle eintragen:** Verwaltung → Live-TV → Quellen: eine M3U-Adresse, eine hochgeladene M3U-Datei, ein
   Xtream-Zugang oder ein einzelner Stream. «Quelle testen» ruft die Quelle einmal ab und zeigt, was sie liefert.
   Benutzername, Passwort, eigene Kopfzeilen und User-Agent speichert der Server verschlüsselt mit `secret.key` und
   zeigt sie nie wieder an; er schickt sie nur an die festen Ursprünge der Quelle.
3. **Sender prüfen:** Der Import legt die Sender an; unter «Sender» schaltest du einzelne aus, änderst Namen,
   Nummern und Kategorien. Eine von Hand geänderte Angabe bleibt beim nächsten Import stehen.

**Was der Server nicht tut:** Er ruft keine Adresse im Heimnetz auf (private, lokale und eigene Adressen sind
gesperrt, auch nach einer Weiterleitung); eine solche Quelle zeigt «Ziel im Heimnetz nicht freigegeben». Ab 1.47.0
gilt eine Ausnahme nur für feste Ziele, die ein Administrator je Quelle bestätigt (siehe «Live-TV aus dem
Heimnetz» unten). Er spielt
keine kopiergeschützten Streams und umgeht keinen Schutz. Tuner, SAT>IP, DVB, Catch-up und Aufnahmen gibt es in
dieser Fassung nicht.

**Umwandlung nur mit Sperre (Landlock).** Braucht ein Gerät eine Umwandlung (anderes Bildformat, Ton wie AC-3 im
Browser, Zeilensprung), startet der Server FFmpeg für Live-TV nur in einer Sperre aus Landlock und Seccomp. Beim
Start steht im Protokoll entweder `live ffmpeg containment available` oder `live ffmpeg containment not available`
mit dem Grund; dieselbe Angabe zeigt die Verwaltung unter Live-TV. Ohne Sperre gibt es nur den Direktweg: Sender,
die das Gerät so abspielt, laufen; braucht nur der Ton eine Umwandlung, läuft das Bild ohne Ton (mit Hinweis); braucht
das Bild eine Umwandlung, ist der Sender auf diesem Gerät nicht schaubar. Landlock muss der Kernel des Hosts
aktiviert haben: `cat /sys/kernel/security/lsm` nennt dann `landlock`. Fehlt es, kommt es mit dem Boot-Parameter
`lsm=` (die bisherige Liste und `landlock`) dazu; das verlangt einen Neustart des Hosts. Auf `linux/arm64` gibt es
die Sperre nicht (Grund `platform_unsupported`), dort nur den Direktweg.

**Arbeitsspeicher.** Hat der Container eine Speichergrenze (zum Beispiel `mem_limit` in der Compose-Datei), setzt
der Server die Grenze seiner Go-Laufzeit (`GOMEMLIMIT`) auf die Hälfte davon; die andere Hälfte bleibt für die Puffer
von Live-TV und für FFmpeg. Ohne Containergrenze oder wenn die Hälfte unter 256 MiB liegt, setzt er nichts. Ein
eigener Wert `GOMEMLIMIT` in `environment` der Compose-Datei hat Vorrang.

**Sicherheitshinweise:**

- Du bist dafür verantwortlich, dass du die eingetragenen Quellen nutzen und im Haushalt verteilen darfst. Slouchcat
  prüft keine Nutzungsrechte und gibt keine Rechtsauskunft.
- Kopiergeschützte Streams spielt Slouchcat nicht ab und umgeht keinen Schutz.
- Eine Sicherung ohne Geheimnisse (Verwaltung → Sicherung) behält die Quellen, aber nicht ihre Zugangsdaten: Nach der
  Wiederherstellung zeigt die Quelle «Zugang neu eingeben».
- Die Standard-`compose.yaml` setzt seit 1.46.0 `no-new-privileges`, `cap_drop: ALL`, ein Prozesslimit und ein
  Limit der offenen Dateien. Wer eine eigene Compose-Datei pflegt, übernimmt diese Zeilen. Auch mit `PUID=0` läuft
  der Server dann ohne Capabilities: Ordner, die einem anderen Benutzer gehören, kann er nicht mehr schreiben; die
  Ordner gehören darum dem Benutzer aus `PUID`/`PGID`.

### Live-TV aus dem Heimnetz (ab 1.47.0, freiwillig)

Manche Quellen stehen nicht im Internet, sondern im Heimnetz: ein IPTV-Gateway, eine Kamera, ein Encoder, oder
dein Anbieter schickt das Fernsehen als Multicast über den Anschluss. Solche Quellen ruft der Server nur an
**festen Zielen** auf, die ein Administrator je Quelle bestätigt (Verwaltung → Live-TV → Quellen, Schritt
«Ziele im Heimnetz»): eine Adresse mit einem Port, ein kleines Netz oder mehrere Ports nur mit einer zweiten
Bestätigung, nie das Gateway, nie der Rechner selbst. Jede Bestätigung und jeder Entzug steht im Protokoll.

Für HTTP an ein Gerät im Heimnetz brauchst du sonst nichts. Für UDP und RTP nimmst du eine Zusatzdatei dazu, wie
die Dateien für den Grafikchip:

| Was die Quelle schickt | Zusatzdatei | In `.env` |
|---|---|---|
| UDP oder RTP an den Server (Unicast) | `compose.live-udp.yaml` | `SLOUCHCAT_LIVE_UDP_BIND=` die Adresse des Rechners im Heimnetz (Pflicht), `SLOUCHCAT_LIVE_UDP_PORTS=5000-5015` (Vorgabe; ein Port oder ein Bereich ab 1024) |
| Multicast (das Fernsehen deines Anbieters) | `compose.live-hostnet.yaml` | nichts weiter |
| Multicast über ein eigenes Netz des Containers | `compose.live-macvlan.yaml` | `SLOUCHCAT_LIVE_PARENT`, `SLOUCHCAT_LIVE_SUBNET`, `SLOUCHCAT_LIVE_ADDRESS`, optional `SLOUCHCAT_LIVE_DRIVER=ipvlan` |

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.live-hostnet.yaml
# in .env, mit Grafikchip dazwischen:
COMPOSE_FILE=compose.yaml:compose.intel.yaml:compose.live-hostnet.yaml
docker compose up -d
```

Multicast kommt aus dem gewöhnlichen Netz von Docker nicht im Heimnetz an. Darum läuft der Container dafür im
**Netzmodus «host»**: Er benutzt die Netzwerkkarten des Rechners direkt. Die andere Möglichkeit ist ein eigenes
Netz des Containers (`macvlan` oder `ipvlan`) mit einer festen Adresse im Heimnetz, die dein Router nicht
anderweitig vergibt (zum Beispiel `SLOUCHCAT_LIVE_SUBNET=192.0.2.0/24` und `SLOUCHCAT_LIVE_ADDRESS=192.0.2.10`;
die Werte deines Heimnetzes stehen im Router). Dabei erreicht der Rechner selbst den Container über diese Adresse
nicht, und mit `macvlan` muss der Switch mehrere Hardware-Adressen an einem Anschluss dulden. Diese zweite
Möglichkeit ist gebaut, im Projekt aber nie an einem echten Heimnetz geprüft; den Netzmodus «host» empfängt ein
Testcontainer im Projekt nachweislich.

**Das sind Lockerungen, keine blosse Einstellung.** Der Netzmodus «host» und veröffentlichte UDP-Ports haben
diese Folgen:

1. `127.0.0.1` ist dann das Loopback des Docker-Hosts. Alles, was dort lauscht, liegt hinter jeder Lücke der
   Abwehr.
2. Der Server bekommt die IPv6-Adressen des Hosts; die bekannte Lücke «weltweite IPv6-Adresse im Heimnetz ist
   nicht erkennbar» wird wirksam.
3. Die Annahmen über vertrauenswürdige Proxys und die HTTPS-Variante ändern sich.
4. Ein lauschender UDP-Socket ist für jedes Gerät im Netz erreichbar.

Was das heisst: Die Folgen 1 bis 3 gelten im Netzmodus «host», die Folge 4 für jede der drei Dateien. Zu 1: Dienste
auf deinem Rechner, die nur auf `127.0.0.1` lauschen (eine Datenbank, eine Verwaltungsseite), sind sonst für den
Container unerreichbar; im Netzmodus «host» schützt sie nur noch der Netzschutz des Servers, der solche Ziele nie
freigibt. Zu 2: Der Server sperrt die Adressen und IPv6-Präfixe des Rechners und die IPv6-Netze, die direkt an
seinen Netzwerkkarten hängen, als Ziel (im Netzmodus «host» und mit dem eigenen Netz). Ein Netz hinter einem
weiteren Router, etwa ein anderes VLAN des Haushalts, erkennt er nicht: Die weltweiten IPv6-Adressen der Geräte
dort sehen für ihn wie Adressen im Internet aus. Zu 3: Der Server sieht die
Adressen der Geräte jetzt direkt statt über Docker; prüfe `SLOUCHCAT_TRUSTED_PROXIES` (Abschnitt 6). Zu 4: Der
Server nimmt Pakete nur an bestätigten Ports und Gruppen an, bei Unicast nur vom bestätigten Absender (nie vom
Router und nie aus einem Netz von Docker), aber ein Absender lässt sich fälschen; wer kann, trennt die IPTV-Geräte
in ein eigenes Netz (VLAN). `compose.live-udp.yaml` veröffentlicht die Ports nur an der Adresse aus
`SLOUCHCAT_LIVE_UDP_BIND`, nie an allen Adressen des Rechners; ohne den Wert startet Compose nicht.

**Was im Netzmodus «host» nicht geht:**

- **Port 8096** belegt der Server auf dem Rechner selbst; kein anderes Programm darf ihn benutzen.
  `compose.live-udp.yaml` brauchst du dann nicht (die Ports des Rechners sind schon die des Servers).
- **Der Updater-Begleiter** (`compose.updater.yaml`, Abschnitt 8) findet den Server nicht: Beide sprechen über
  den Namen im Docker-Netz miteinander, und den gibt es im Netzmodus «host» nicht. Lass den Begleiter weg und
  aktualisiere von Hand (`docker compose pull` und `docker compose up -d`).
- **Caddy aus dem Profil `https`** (Abschnitt 6) erreicht den Server aus demselben Grund nicht. Ein Reverse-Proxy
  direkt auf dem Rechner (`127.0.0.1:8096`) geht weiter; dann `SLOUCHCAT_TRUSTED_PROXIES` passend setzen.

Mit dem eigenen Netz (`compose.live-macvlan.yaml`) bleibt das Standardnetz mit Port 8096 bestehen; Begleiter und
Caddy laufen dort wie bisher.

### Programmzeitschrift für Live-TV (ab 1.49.0)

Die Programmdaten kommen aus **EPG-Quellen** im Format XMLTV, die du unter Verwaltung → Live-TV → EPG einträgst:
eine Adresse, eine hochgeladene Datei (höchstens 1 GiB, roh, gzip, zip mit genau einer Datei oder bzip2) oder die
Programmdaten einer eingetragenen Xtream-Quelle. Eine Adresse speichert der Server verschlüsselt und zeigt danach
nur noch ihren Ort (Schema, Host und Port). Er holt sie in einem einstellbaren Abstand (Vorgabe einmal am Tag)
und nur lesend; eine Adresse im Heimnetz geht nur über feste Ziele wie bei den Senderquellen (Abschnitt oben).
Die Sender ordnet er über ihre Kennung (`tvg-id` oder Xtream) selbst zu; ähnliche Namen schlägt er nur vor, unter
«Zuordnung» bestätigst du sie. Nennt eine Liste selbst eine Programmadresse (`url-tvg`), bietet die Verwaltung sie
nur an, sie wird nie von selbst abgerufen.

**Die Datei `epg.db`.** Die Programmdaten liegen nicht in der Datenbank `slouchcat.db`, sondern in einer eigenen
Datei: `cache/live/epg.db`. Liegt `cache` auf einem Netzlaufwerk (NFS, SMB), nimmt der Server stattdessen
`config/live-epg.db`, weil die Datenbank auf einem Netzlaufwerk nicht sicher schreibt. Die Datei kann gross werden
(viele Sender über eine Woche: rund 1 GiB); der Server hält auf dem Laufwerk von `cache` eine Reserve frei und
räumt Sendungen ausserhalb der Rückschau auf. Nach einer neuen Fassung mit anderem Aufbau der Datei löscht der
Server sie und lädt die Quellen neu; bis dahin zeigen die Sender «Keine Programmdaten» und lassen sich weiter
schauen. Sendungsbilder (in den Einstellungen der Programmdaten abschaltbar) holt der Server nur von öffentlichen Adressen
und legt sie als JPEG unter `cache/images/live/epg/` ab, höchstens 2 GiB.

**Erinnerungen.** Jedes Profil kann sich an eine Sendung erinnern lassen (zur Startzeit, 5, 15 oder 30 Minuten
vorher). Die Erinnerung steht immer in der Glocke des Profils; auf E-Mail, Push und Telegram des Kontos kommt sie,
wenn der Kanal das Ereignis «Live-TV: Erinnerungen» hat. Dort nennt sie ab Werk nur die Uhrzeit, Titel und
Sender erst, wenn das Profil in seinen Benachrichtigungen die Titel einschaltet, und bei einem Profil mit PIN nie. Die Uhrzeit steht in der
Zeitzone der Jobfenster des Servers (`TZ`).

### Empfang von Live-TV: dauerhaft, nach Zeitplan, Vorladen (ab 1.50.0)

Unter Verwaltung → Live-TV → Empfang legst du fest, wie Sender empfangen werden: ab Werk «bei Bedarf» (ein Sender
läuft, solange jemand schaut), dazu «dauerhaft», «zeitgesteuert» mit benannten Zeitplänen und «automatisch» (die
Favoriten und die meistgeschauten Sender halten sich bereit, solange jemand schaut). Die Vorgabe gilt für alle
Sender, eine Ausnahme je Sender geht vor. Dauerhafte Sender und Zeitplan-Sender in ihrem Fenster startet der Server
**nach einem Neustart von selbst**, gestaffelt im Hintergrund. Sind alle Eingänge belegt, weicht ein dauerhafter
Sender, den gerade niemand schaut, einem Zuschauer; er heisst dann «zurückgestellt» und kommt von selbst wieder,
sobald eine Minute lang Platz ist. Ein Sender, den jemand schaut, wird nie unterbrochen.

**Zugänge mit nur einer Verbindung.** Viele Anbieter erlauben nur eine oder wenige gleichzeitige Verbindungen.
Vorladen (die Nachbarn beim Umschalten) und «automatisch» brauchen zusätzliche Verbindungen. Darum ist der Schalter
**«Vorladen für Sender dieser Quelle»** bei jeder Quelle ab Werk **aus**; schalte ihn nur bei Quellen ein, die
mehrere Verbindungen erlauben. Für einen Zugang mit nur einer Verbindung lass ihn aus. Schaltest du ihn trotzdem ein
und lehnt die Quelle eine weitere Verbindung ab oder trennt sie die ältere, ruht der vorsorgliche Empfang dieser
Quelle von selbst (30 Minuten, beim nächsten Mal 6, dann 24 Stunden); die Diagnose zeigt «bis wann» und den Hinweis
«Zugang mit nur einer Verbindung». Ein Neustart vergisst das.

**Ersatzquellen.** Hat ein Sender Ströme aus mehreren Quellen (zusammengeführte Sender), wechselt der Server bei
einem Ausfall selbst auf den nächsten; wer schaut, bleibt dabei und sieht kurz «Ersatzquelle». Meldungen über
Ausfälle und zurückgestellte Dauersender gehen an die Administratoren über das Ereignis «Fehler» der
Benachrichtigungen.

### Timeshift für Live-TV: Speicherplanung (ab 1.51.0)

Wer das Recht «Timeshift» hat (Verwaltung → Konten, im Profil der Schalter «Timeshift»; ab Werk wie «Live-TV»),
kann im Player anhalten, zurückspulen bis zum eigenen Einschalten und wieder zu «Live» springen. Dafür schreibt der
Server für **jeden Zuschauer einen eigenen Puffer** auf einen Datenträger; beim Umschalten und am Ende der Sitzung
ist er sofort weg. Ab Werk liegt er im Cache unter `/cache/live/timeshift`; ändern kannst du den Ort unter
Verwaltung → Live-TV → Speicher.

**Wie viel Platz?** Je Zuschauer und Stunde Zeitversatz rund **3,6 GB bei 8 Mbit/s** (HD), 1,8 GB bei 4 Mbit/s,
7,2 GB bei 16 Mbit/s. Belegt ist höchstens die eingestellte Höchstdauer (ab Werk 60 Minuten) je Zuschauer, also
bei drei Zuschauern in HD höchstens rund 10,8 GB. Über alle Puffer gilt ein Deckel, ab Werk der kleinere Wert aus
20 % des freien Platzes beim Einrichten und 50 GB. Daneben bleibt immer eine **Reserve** frei, ab Werk der grössere
Wert aus 5 GB und 5 % des Datenträgers (einstellbar unter Speicher → Grenzen); darunter schreibt Live-TV nichts
Neues mehr. So schützt die Reserve auch Filmwiedergabe und Downloads, die im selben Cache liegen.

**Welcher Datenträger?** Eine **SSD oder NVMe wird empfohlen**: Drei Personen, die täglich vier Stunden schauen,
schreiben rund 43 GB am Tag; eine SSD mit 600 TBW hält das rund 38 Jahre. Eine Festplatte geht, wenn sie nicht
schlafen geht (das Anlaufen dauert länger, als der Server überbrücken kann). Von einem **Netzlaufwerk (SMB, NFS)
wird abgeraten**: Ein Neuaufbau der Verbindung dauert oft länger, als der Puffer überbrücken kann, und ein
hängendes Laufwerk hält die Puffer an. Eine **RAM-Disk (`tmpfs`)** geht nur für kurze Fenster und wenige
Zuschauer: Ihr Inhalt zählt zum Arbeitsspeicher des Containers; die Verwaltung rechnet beim Wählen vor, wie viele
Minuten hineinpassen, und setzt den Deckel darunter.

**Einen eigenen Ordner einbinden.** Soll der Puffer auf einem anderen Datenträger liegen, binde ihn in
`deploy/compose.yaml` als eigenes Volume ein (zum Beispiel `- /mnt/ssd/slouchcat-timeshift:/timeshift`), starte neu
und wähle ihn unter Speicher → «Speicherort ändern». Nur eingehängte, beschreibbare Ordner stehen zur Wahl, nie
der Medienordner und nie `/config`. Der Server legt dort eine Markerdatei `.slouchcat-live-timeshift` an und prüft
sie vor jedem Stück und jede Minute. Fehlt sie oder ist das Dateisystem ein anderes (zum Beispiel weil der
Datenträger nicht eingehängt ist), gilt der Ort als «fehlt»: Slouchcat schreibt dann **nirgends sonst** hin, Live
läuft ohne Zeitversatz weiter, und die Administratoren bekommen die Meldung «Speicher». Hänge den Datenträger
wieder ein; neu einrichten musst du ihn nur, wenn der Ordner wirklich leer ist. Der Ort darf nie in einem Medienordner liegen:
Dazu zählen die Ordner der Bibliotheken und die Ordner, die `SLOUCHCAT_BROWSE_ROOTS` dem Ordnerwähler freigibt
(ab Werk `/media`). Nimmst du dort `/cache` oder einen Ordner darüber auf, gilt der Ort «Timeshift» als «nicht
beschreibbar», Slouchcat schreibt nichts mehr hinein und meldet, dass er in einem Medienordner liegt.

**Wenn der Platz knapp wird:** Der grösste Puffer verliert zuerst seine älteste Minute, aber keiner fällt unter 5
Minuten. Reicht der Platz auch dann nicht für 5 Minuten je Puffer, beendet der Server einzelne Puffer, den grössten
zuerst; wer schaut, sieht live weiter, nur Zurückspulen fehlt mit einem Hinweis. Neue Sitzungen bekommen dann keinen
Puffer, bis wieder Platz ist. Reicht der Platz für 5 Minuten je Puffer, aber nicht für das nächste Stück (etwa nach
dem Senken des Deckels), schreiben die Puffer nichts Neues, bis Platz frei wird; Live läuft dabei aus dem Ring
weiter.

**Testinstanzen:** Im Testbetrieb (`SLOUCHCAT_SANDBOX=on`) bleibt der Ort immer unter `/cache/live/timeshift`.
Nach dem Auffrischen von test oder dev aus einer Datenbankkopie ohne Cache steht der Ort auf «fehlt»; richte ihn
unter Speicher mit «Hier neu einrichten» wieder ein.

### Aufnahmen von Live-TV (ab 1.52.0, freiwillig)

Wer das Recht «Aufnahmen» hat (ab Werk wie «Live-TV»; Verwaltung → Konten und im Profil), kann Sendungen privat
aufnehmen: sofort im Player, aus dem Programm oder mit Sender und Zeit. Die Aufnahmen gehören dem Profil; das
Hauptprofil sieht und löscht nur die Aufnahmen von Profilen mit Altersgrenze. Ab Werk ist **kein Speicherort**
eingerichtet; solange nimmt der Server nichts auf, und die Übersicht von Live-TV sagt es.

**Einen Ordner einbinden.** Aufnahmen brauchen einen eigenen, beschreibbaren Ordner, **nicht** im Medienordner und
nicht im Cache. Lege ihn auf dem Rechner an, mit demselben Benutzer wie der Server (`PUID:PGID`), und trage ihn in
`.env` ein:

```bash
COMPOSE_FILE=compose.yaml:compose.live.yaml
RECORDINGS_DIR=/srv/slouchcat/recordings
```

`compose.live.yaml` liegt bei den übrigen Compose-Dateien des Releases. Nach `docker compose up -d` wählst du
unter Verwaltung → Live-TV → Aufnahmen und Speicher bei «Aufnahmen» den Ordner `/recordings`. Der Server legt dort
die Markerdatei `.slouchcat-live-store` an und prüft sie jede Minute. Fehlt sie (Datenträger nicht eingehängt), gilt
der Ort als «fehlt»: Laufende Aufnahmen bekommen eine Lücke, fällige schlagen fehl, und Slouchcat schreibt **nirgends
sonst** hin. Als Bibliothek lässt sich der Ordner nicht einrichten.

**Wie viel Platz?** Rund **3,6 GB je Stunde bei 8 Mbit/s** (HD), 1,8 GB bei 4 Mbit/s. Jedes Konto hat ab Werk ein
**Kontingent von 20 GB** (Verwaltung → Live-TV → Aufnahmen; je Konto änderbar); ist es voll, läuft eine laufende
Aufnahme zu Ende, die nächste wird abgelehnt und gemeldet, gelöscht wird nichts. Daneben bleibt auf dem Datenträger
eine **Reserve** frei, der grössere Wert aus 20 GB und 5 %; eine Grenze «insgesamt höchstens» ist frei wählbar. Ein
Laufwerk, das schlafen geht oder hängt, kostet Lücken; mit Netzlaufwerken (SMB, NFS) ist Stufe 5 nicht geprüft.

**Stoppen und Aktualisieren.** `compose.yaml` gibt dem Server beim Stoppen **30 Sekunden** (`stop_grace_period`):
Er schliesst die Teile laufender Aufnahmen und setzt sie nach dem Start mit einer Lücke fort. Ein Update aus der
Verwaltung fragt nach, solange Aufnahmen laufen oder in den nächsten 15 Minuten beginnen.

**Sicherung.** Das Archiv der Verwaltung enthält die Angaben der Aufnahmen (Titel, Zeiten, Lücken), **nicht ihre
Dateien**. Sichere den Ordner der Aufnahmen bei Bedarf selbst. Fehlen nach einer Wiederherstellung die Dateien,
merkt der Server das bei offenen Teilen beim Start und bei abgeschlossenen erst beim Abspielen («Dateien fehlen»).

**Testinstanzen:** Im Testbetrieb (`SLOUCHCAT_SANDBOX=on`) ist der einzige Ort `/cache/live/recordings`; einen
anderen Ordner lehnt der Server ab. Nach dem Auffrischen von test oder dev richte ihn dort neu ein.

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

**Aufnahmen von Live-TV sind nie im Archiv**, nur ihre Angaben (ab 1.52.0, siehe «Aufnahmen von Live-TV»).

**Programmdaten von Live-TV sind nie im Archiv** (`epg.db` beziehungsweise `config/live-epg.db`, ab 1.49.0): Sie kommen
nach einer Wiederherstellung von den EPG-Quellen wieder, sobald diese laufen. Eine Sicherung ohne Schlüssel behält
die EPG-Quellen ohne ihre Adresse («Zugang neu eingeben»); eine hochgeladene Programmdatei lädst du nach einer
Wiederherstellung auf einem anderen Rechner neu hoch.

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
- Es nimmt genau einen Auftrag an: «installiere die neueste Fassung». Welche das ist, liest es selbst
  aus dem Release-Manifest; es installiert nur eine neuere Fassung und prüft vor dem Neustart den
  Fingerabdruck (Digest) des heruntergeladenen Images.
- Es ändert in `.env` nur den Wert der Zeile `SLOUCHCAT_VERSION=` (Anführungszeichen und ein
  Kommentar dahinter bleiben) und sichert die Datei vorher als `.env.bak-vor-<Fassung>` (nur für dich
  lesbar). Es löscht nie eine Sicherung und ersetzt keine: Gibt es den Namen schon (etwa von
  Hand angelegt), nimmt es `.env.bak-vor-<Fassung>-2`, `-3`, …; räume ältere von Hand auf.
- Es startet nur den Container `slouchcat` neu, mit genau den Compose-Dateien, mit denen er gestartet
  wurde; Caddy und sich selbst lässt es stehen.

Wer das nicht will, lässt den Begleiter weg; alles andere bleibt gleich. Mit `compose.live-hostnet.yaml`
(Live-TV im Netzmodus «host», Abschnitt 5) geht der Begleiter nicht: Er erreicht den Server dort nicht.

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

Während das Update läuft, lehnt der Server «Neu starten», eine Sicherung und eine Wiederherstellung ab
(und die Karte blendet «Neu starten» aus); das Update selbst startet nicht, solange eine Sicherung,
eine Wiederherstellung oder ein Neustart ansteht. Bleibt eine Installation länger als 70 Minuten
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
- **Timeshift auf echten Datenträgern (ab 1.51.0).** Geprüft gegen einen nachgestellten freien Platz und mit dem
  Testsender des Projekts. Eine wirklich volle Platte, ein Netzlaufwerk, das hängt, eigene Volumes und der Player
  am Rand des Fensters auf Fernseher und Handy sind nicht nachgewiesen.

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
| Passwort vergessen | Es gibt keinen Zurücksetz-Weg von aussen. Die Sicherung zurückspielen oder die Datenbank in `config/` neu anlegen lassen (dann ist die Sammlung neu einzulesen) |

Fehler meldest du als Issue unter <https://github.com/SlouchCat/slouchcat/issues>. Hilfreich sind die
Fassung (Verwaltung → Übersicht), die letzten Zeilen aus `docker compose logs slouchcat` und was du
getan hast.

## Lizenz

Slouchcat steht unter der GNU Affero General Public License, Version 3. Das Image enthält ffmpeg aus
dem jellyfin-ffmpeg-Build unter der GPL; der Lizenzordner `/licenses` im Image und die Datei
`FFMPEG-NOTICE.md` jedes Releases nennen die Quelle und das schriftliche Quellcode-Angebot.
