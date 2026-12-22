# Auslieferung: Docker-Image und Compose

Slouchcat läuft als ein Container (Plan 3.7, ADR 0001 "Auslieferung"). Dieser Ordner enthält:

| Datei | Zweck |
|---|---|
| `Dockerfile` | Mehrstufiger Build: Web-App (Node 24, pnpm), Go-Binary (cross-kompiliert, `CGO_ENABLED=0`), Laufzeit-Image `debian:trixie-slim` mit jellyfin-ffmpeg |
| `Dockerfile.dockerignore` | Ausschlüsse für den Build-Kontext (Repository-Wurzel); BuildKit liest die Datei neben dem Dockerfile |
| `compose.yaml` | Standardbetrieb ohne GPU |
| `compose.nvidia.yaml`, `compose.intel.yaml`, `compose.amd.yaml` | GPU-Overrides |
| `compose.podcasts.yaml` | Freiwillig: legt nur den Podcast-Ordner schreibbar über `/media` (`PODCAST_DIR`, `PODCAST_TARGET`), damit der Server neue Folgen speichern kann (Konzept 19 Teil A, ADR 0029) |
| `compose.recordings.yaml` | Freiwillig: hängt den Aufnahmeordner schreibbar unter `/recordings` ein, ausserhalb von `/media` (`RECORDINGS_DIR`), für Aufnahmen von Fernsehen (Konzept 32, Abschnitt 6.1) |
| `compose.multicast.yaml` | Freiwillig: der Multicast-Begleiter von Fernsehen im Netz des Rechners, nur für Multicast-Quellen (Konzept 31, Abschnitt 8.2, ADR 0059); siehe «Multicast-Begleiter» |
| `.env.example` | Vorlage für `.env` (Medienordner, Benutzer, Render-Gruppe, Zeitzone); am Release als `env.example` |
| `licenses/FFMPEG-NOTICE.md` | GPL-Hinweis und schriftliches Quellcode-Angebot für ffmpeg, landet in `/licenses` |
| `scripts/measure-healthy.sh` | Misst Zeit bis `healthy` und Leerlauf-RSS (DoD M0) |
| `Taskfile.yml` | `task deploy:build`, `deploy:build:arm64`, `deploy:build:multi`, `deploy:binfmt`, `deploy:up`, `deploy:down`, `deploy:config` (prüft auch `compose.podcasts.yaml`, `compose.multicast.yaml`, `compose.recordings.yaml` und `demo/compose.yaml`), `deploy:healthy-time`, `deploy:healthy-time:arm64` |
| `demo/` | Vorführserver für Googles Prüfung der Android-Apps mit offenen Filmen der Blender Foundation (`demo/README.md`, Konzept 27 F-10) |

## Image bauen

Der Build-Kontext ist die Repository-Wurzel, das Dockerfile liegt hier:

```bash
task deploy:build
# entspricht (aus deploy/):
docker buildx build --platform linux/amd64 --load -t slouchcat:dev \
  --build-arg VERSION=$(git describe --always --dirty) -f Dockerfile ..
```

Ablauf im Dockerfile:

1. **web** (`node:24-trixie-slim`, läuft auf der Build-Plattform): `corepack install` aktiviert genau die
   pnpm-Version aus `package.json#packageManager`, dann `pnpm fetch` und `pnpm install --frozen-lockfile
   --offline`, danach `pnpm --filter "@slouchcat/web..." run build` (baut die Web-App samt abhängiger
   Pakete wie den Design-Tokens) nach `web/dist`.
2. **server** (`golang:1.27-trixie`, Build-Plattform): `web/dist` wird nach
   `server/internal/webassets/dist/` kopiert und eingebettet; `CGO_ENABLED=0 GOOS=linux
   GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION"`.
3. **runtime** (`debian:trixie-slim`, Zielplattform): jellyfin-ffmpeg aus dem Jellyfin-apt-Repository
   (Schlüssel und `.sources`-Datei wie im offiziellen Jellyfin-Image), `ffmpeg` und `ffprobe` als Symlinks
   in `/usr/local/bin`, `tzdata`, `ca-certificates`; `curl` und `gnupg` werden nach der Installation
   wieder entfernt. Benutzer `slouchcat` (UID/GID 1000), `/config` und `/cache` gehören ihm.

Build-Argumente:

| Argument | Standard | Bedeutung |
|---|---|---|
| `VERSION` | `dev` | Version im Binary (`main.version`) und im Label `org.opencontainers.image.version` |
| `FFMPEG_PACKAGE` | `jellyfin-ffmpeg7` | Paketname; `jellyfin-ffmpeg8` ist für trixie ebenfalls verfügbar |
| `FFMPEG_VERSION` | `7.1.4-3` | Gepinnte Version ohne Suite-Suffix; leer = neueste Version |
| `FFMPEG_SUITE` | `trixie` | Debian-Codename im Jellyfin-Repository; muss zu `BASE_IMAGE` passen |
| `BASE_IMAGE` | `debian:trixie-slim` | Laufzeit-Basis; Rückfall `debian:bookworm-slim` zusammen mit `FFMPEG_SUITE=bookworm` |
| `GO_IMAGE`, `NODE_IMAGE` | `golang:1.27-trixie`, `node:24-trixie-slim` | Build-Images |

**arm64** (ab M1b): siehe [arm64 und beide Plattformen](#arm64-und-beide-plattformen).

## arm64 und beide Plattformen

Das Image gibt es für `linux/amd64` und `linux/arm64` (P-1). Web-App und Go-Binary entstehen auf der
Build-Plattform (Go cross-kompiliert mit `GOARCH=$TARGETARCH`); nur die apt-Stufe des Laufzeit-Images
läuft für arm64 unter QEMU. Auf einem amd64-Rechner braucht das einmal pro Systemstart den
binfmt-Handler:

```bash
task deploy:binfmt            # docker run --privileged --rm tonistiigi/binfmt --install arm64
task deploy:build:arm64       # slouchcat:dev-arm64, --load
task deploy:healthy-time:arm64  # startet das arm64-Image emuliert, Zeit bis healthy
task deploy:build:multi       # amd64 und arm64 in einem Lauf, ohne --load
```

- `build:arm64` ist `build` mit `PLATFORM=linux/arm64` und dem Tag `slouchcat:dev-arm64`.
- `build:multi` baut `PLATFORMS` (Standard `linux/amd64,linux/arm64`) mit `OUTPUT=type=cacheonly`: Das
  prüft nur, dass beide Plattformen bauen, wie die CI. `OUTPUT=type=oci,dest=/tmp/slouchcat.oci.tar`
  schreibt ein OCI-Archiv; sobald es eine Registry gibt, pusht `OUTPUT=type=registry` mit passendem
  `IMAGE`.
- `healthy-time:arm64` ist `scripts/measure-healthy.sh` mit `MAX_HEALTHY_SECONDS=30` und `MAX_RSS_MB=120`: Unter QEMU zählt der
  Speicher des Emulators mit (gemessen rund 70 MB statt 24 MB nativ), und der emulierte Start dauert
  hier 1.3 s, auf einem GitHub-Runner rund 7 s; die 5-s-Grenze von P-1 gilt für echte Hardware. Echte
  Werte für arm64 liefert erst ein arm64-Rechner.
- `TARGETOS`/`TARGETARCH` stehen im Dockerfile **ohne** Standardwert: BuildKit setzt sie aus
  `--platform`, ein Standardwert hätte Vorrang (ein früheres `ARG TARGETARCH=amd64` baute für arm64 ein
  amd64-Binary und eine amd64-apt-Quelle). `ARG VERSION` steht im Laufzeit-Image erst nach der
  apt-Stufe, damit eine neue Version deren Cache nicht verwirft (arm64: 113 s emuliert gegenüber 2 s aus
  dem Cache).

Gemessen am 19. Oktober 2026 (Entwicklungsrechner, Docker 29, QEMU über `tonistiigi/binfmt`):

| Schritt | amd64 | arm64 (emuliert) |
|---|---|---|
| Build ohne apt-Cache (Web und Go aus dem Cache) | 31 s, davon apt-Stufe 22.5 s | 117 s, davon apt-Stufe 113 s |
| Build mit neuer `VERSION` | – | 2 s |
| `GET /api/v1/healthz` antwortet | – | 0.62 / 0.74 / 0.82 s |
| Docker-Status `healthy` | 1.19 / 1.20 / 1.25 s | 1.32 / 1.41 / 1.44 s |
| Leerlauf-RSS | 23.5–24.6 MB | 70–71 MB (inkl. QEMU) |

Im arm64-Container: `uname -m` = `aarch64`, ELF-Maschine des Binarys AArch64,
`ffmpeg version 7.1.4-Jellyfin`, Migrationen und Schlüsselerzeugung wie unter amd64.

**CI:** Der Job `image` in `.github/workflows/ci.yml` baut beide Plattformen mit
`docker/setup-qemu-action`, `docker/setup-buildx-action` und `docker/build-push-action` (`push: false`,
Cache `type=gha`), lädt danach jedes Image einzeln und lässt `scripts/measure-healthy.sh` laufen
(arm64 mit `MAX_RSS_MB=120`). Er läuft parallel zum Job `ci`; gepusht wird nichts, solange es keine
Registry gibt (ADR 0001).

**Hardware-Treiber:** jellyfin-ffmpeg bringt libva, die Intel-VA-Treiber (iHD, i965), die oneVPL-Laufzeit
für QSV und Mesa radeonsi für AMD-VAAPI unter `/usr/lib/jellyfin-ffmpeg/lib` selbst mit. Die Debian-Pakete
`intel-media-va-driver-non-free`, `mesa-va-drivers` und `libva2` sind deshalb nicht installiert (das
offizielle Jellyfin-Image macht es gleich). Die Intel-OpenCL-Laufzeit (nur für `tonemap_opencl` nötig)
fehlt bewusst; QSV (`vpp_qsv`) und VAAPI (`tonemap_vaapi`) brauchen sie nicht. Ob AMD `tonemap_opencl`
eine OpenCL-Laufzeit braucht, wird in M1b bei der HDR-Pipeline entschieden (Plan 3.5, best effort).

## Starten

```bash
cd deploy
cp .env.example .env          # MEDIA_DIR, PUID, PGID, RENDER_GID, TZ anpassen
mkdir -p config cache         # vor dem ersten Start, sonst legt Docker sie als root an
docker compose up -d          # oder: task deploy:up
docker compose ps             # Status "healthy" nach wenigen Sekunden
```

Die Web-Oberfläche läuft auf <http://localhost:8096>. `compose.yaml` verweist auf
`ghcr.io/slouchcat/slouchcat:${SLOUCHCAT_VERSION}` (als Standard die Fassung des Releases, zu dem die
Datei gehört); das Image entsteht bei jedem Release (`.github/workflows/release.yml`, ADR 0001).
Ohne Checkout des Repositorys holst du die Dateien vom zuletzt freigegebenen Release («latest»); die Vorlage heisst dort
`env.example`, weil GitHub Anhänge mit führendem Punkt umbenennt:

```bash
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/compose.yaml
curl -fsSL -o .env https://github.com/SlouchCat/slouchcat/releases/latest/download/env.example
curl -fsSLO https://github.com/SlouchCat/slouchcat/releases/latest/download/Caddyfile   # nur für das Profil https
```

Die übrigen Compose-Dateien (`compose.nvidia.yaml`, `compose.intel.yaml`, `compose.amd.yaml`,
`compose.podcasts.yaml`, `compose.recordings.yaml`, `compose.multicast.yaml`, `compose.https-only.yaml`, `compose.updater.yaml`) liegen unter derselben
Adresse. Die heruntergeladene `.env` trägt schon die Fassung des Releases in `SLOUCHCAT_VERSION`. Die Fassung ist bewusst festgenagelt: eine
Aktualisierung ist ein eigener Schritt (`SLOUCHCAT_VERSION` in `.env` ändern, dann
`docker compose pull && docker compose up -d`), die Update-Prüfung sagt nur, dass es eine gibt.
Diesen Schritt kann auf Knopfdruck der freiwillige Updater-Begleiter übernehmen (siehe
«Updater-Begleiter»).
`docker compose up --build` baut stattdessen lokal aus dem Dockerfile. Ein Image ohne
Release-Version (`VERSION` aus `git describe` zwischen zwei Tags, ein Commit-Hash oder `dev`)
meldet sich in der Verwaltung als Entwicklungsstand und bekommt keinen Update-Hinweis; der kommt
nur, wenn ein Release neuer ist als die eingebaute Version.

### Volumes

| Pfad im Container | Host (Standard) | Inhalt |
|---|---|---|
| `/config` | `./config` | SQLite-Datenbank, Einstellungen, Sicherungen, `secret.key`. **Nur lokale Platte**, nie NFS/SMB: der Server prüft das beim Start per `statfs` und bricht sonst ab |
| `/cache` | `./cache` | Regenerierbar (Transcodes, Bilder) |
| `/media` | `${MEDIA_DIR:-/srv/media}` | Medien, nur lesend (`:ro`); darf auf SMB/NFS liegen |
| `${PODCAST_TARGET}` | `${PODCAST_DIR}` | Nur mit `compose.podcasts.yaml`: der Podcast-Ordner schreibbar, genau unter dem Pfad, unter dem er in Slouchcat eingetragen ist; er muss unter `/media` schon bestehen (`docs/INSTALLATION.md`, «Podcast-Folgen speichern») |
| `/recordings` | `${RECORDINGS_DIR}` | Nur mit `compose.recordings.yaml`: der Aufnahmeordner, schreibbar, ausserhalb von `/media`; gehört in `SLOUCHCAT_BROWSE_ROOTS` (`docs/INSTALLATION.md`, «Aufnahmen von Fernsehen: der Aufnahmeordner») |
| `/run/slouchcat/radio` | tmpfs (RAM, 564 MB) | Puffer des Webradios (Konzept 16); ohne tmpfs spielt Radio nur live, und die Verwaltung warnt |
| `/cache/live-pause` | in `./cache` | Pause-Speicher von Fernsehen (Konzept 31, Abschnitt 12, ADR 0060), nur solange eine Pause läuft: je Pause ein Ordner `p-…`, Ende der Pause und Start des Servers löschen ihn. Anderer Ort über `SLOUCHCAT_LIVE_PAUSE_DIR`; als RAM das auskommentierte tmpfs `/run/slouchcat/live-pause` aus `compose.yaml`, übernommen in `compose.override.yaml` (siehe «Pause-Speicher von Fernsehen») |
| `/run/slouchcat-multicast` | `./multicast` | Nur mit `compose.multicast.yaml`: der Unix-Socket des Multicast-Begleiters (`multicast.sock`), bei Server und Begleiter eingehängt; Eigentümer `PUID:PGID` |

Der Container läuft als `${PUID:-1000}:${PGID:-1000}`; `./config` und `./cache` müssen diesem Benutzer
gehören (`sudo chown -R 1000:1000 config cache`, falls Docker sie als root angelegt hat).

### Pause-Speicher von Fernsehen

Pausiert ein Gerät beim Fernsehen, schreibt der Server den Sender ab dieser Stelle in den Ordner aus
`SLOUCHCAT_LIVE_PAUSE_DIR` (Vorgabe `/cache/live-pause`, Konzept 31, Abschnitt 12, ADR 0060). Ohne Pause
liest und schreibt er dort nichts. Der Ordner hat die Rechte `0700`, je Pause einen Unterordner
`p-<16 Zufallshex>` mit Dateien `0600`; die Namen sind Zähler. Beim Start löscht der Server nur Einträge `p-*`,
nichts anderes in einem eigenen Ordner.

- **Platzbedarf:** je Pause die Datenrate des Senders mal die Dauer, bei 8 Mbit/s rund 60 MB je Minute und rund
  1,8 GB für 30 Minuten (gerechnet, nicht gemessen). Höchstdauer je Pause (Vorgabe 30 min, 0 = aus) und Budget
  aller Pausen (Vorgabe 10 GiB) stehen in der Verwaltung unter Fernsehen → Einstellungen. Der Server lässt im
  Dateisystem des Ordners immer 2 GiB frei; darunter lehnt er neue Pausen ab, und laufende halten an («voll»).
- **Eigener Ordner:** in `compose.override.yaml` einhängen (z. B. `/srv/slouchcat-pause:/live-pause`), in `.env`
  `SLOUCHCAT_LIVE_PAUSE_DIR=/live-pause` setzen, Eigentümer `PUID:PGID`. Eine lokale Platte; ein langsamer Ordner
  macht die Pause früh «voll».
- **tmpfs:** das auskommentierte Beispiel aus `compose.yaml`
  (`/run/slouchcat/live-pause:size=4g,mode=0700,uid=${PUID:-1000},gid=${PGID:-1000}`) in `compose.override.yaml`
  unter `tmpfs:` eintragen und `SLOUCHCAT_LIVE_PAUSE_DIR=/run/slouchcat/live-pause` setzen. Grösse =
  gleichzeitige Pausen mal Platz je Pause plus 2 GiB; `size=4g` reicht damit für etwa eine HD-Pause von 30 min.
- **«Nicht brauchbar»:** Besteht der Ordner die Prüfung beim Start oder vor einer Pause nicht, zeigt die
  Verwaltung beim Pause-Speicher diesen Zustand, und jede Pause antwortet 409 `live_pause_unavailable` mit
  `reason: unusable`. Den Grund nennt nur das Protokoll, Zeile `live pause store unusable`, Feld `problem`:
  `relative`, `config`, `library`, `create`, `writable` oder `shared`. `shared` heisst: Gruppe oder andere
  dürfen im Ordner schreiben; der Server ändert die Rechte eines bestehenden Ordners nicht, er lehnt ihn ab
  (`chmod 0700` oder `0750`). Ordner oder Variable richten, Container neu starten.

### Medien auf SMB-Freigaben (CIFS)

Der Watcher erkennt Änderungen auf Netzfreigaben per Stat-Durchlauf (Plan 3.4). Auf SMB kommt ein
Client-Cache dazu: Seit Samba 4.22 vergibt der Server **Directory Leases**, und der Linux-CIFS-Client hält
Verzeichnislistings dann bis zu `dir_cache_timeout` (Standard 30 s, verlängert sich bei Nutzung). Legt ein
Programm **direkt auf dem NAS** eine Datei an (Radarr oder Sonarr auf dem NAS selbst), erfährt der Client das
unter Umständen erst Minuten später; die Messung auf dem Testserver zeigte 218–445 s statt < 60 s
(`docs/perf/M1a.md`, Abschnitt 1b). Abhilfe auf dem Docker-Host, auf dem die Freigabe gemountet ist:

```bash
# sofort (bis zum Neustart)
echo 0 | sudo tee /sys/module/cifs/parameters/dir_cache_timeout
# dauerhaft
echo 'options cifs dir_cache_timeout=0' | sudo tee /etc/modprobe.d/cifs-slouchcat.conf
```

Nicht `drop_dir_cache` schreiben: auf Kernel 7.0 löst das einen Kernel-Fehler aus («scheduling while
atomic»). Schreibt Radarr/Sonarr über SMB von einem anderen Rechner, informiert Samba den Client selbst;
mit dem Radarr/Sonarr-Webhook (M9) entfällt die Abhängigkeit vom Polling ganz (AN-12). NFS ist nicht
betroffen (gemessen: 48 s bis zur Sichtbarkeit, `docs/perf/M1a.md` 1a).

### Umgebungsvariablen

| Variable | Standard im Image | Bedeutung |
|---|---|---|
| `SLOUCHCAT_CONFIG_DIR` | `/config` | Konfigurations- und Datenbankordner |
| `SLOUCHCAT_CACHE_DIR` | `/cache` | Cache-Ordner |
| `SLOUCHCAT_RADIO_DIR` | `/run/slouchcat/radio` | Puffer des Webradios, ein tmpfs |
| `SLOUCHCAT_LIVE_PAUSE_DIR` | `/cache/live-pause` (`<SLOUCHCAT_CACHE_DIR>/live-pause`) | Ordner des Pause-Speichers von Fernsehen (Flag `-live-pause-dir`). Absolut, nicht `/`, nicht gleich, in oder über `/config` oder einer Bibliothek, beschreibbar; sonst lehnt der Server jede Pause ab, und Fernsehen läuft ohne Pause. Die Verwaltung zeigt den Ordner nur an. Siehe «Pause-Speicher von Fernsehen» |
| `SLOUCHCAT_LOG_FORMAT` | `json` | `json` oder `text` |
| `SLOUCHCAT_LOG_LEVEL` | `info` | Log-Stufe |
| `SLOUCHCAT_HW` | leer | Grafikchip fürs Umwandeln: `auto`, `nvenc`, `qsv`, `vaapi` oder `software`. Leer = die Wahl aus dem Einrichtungsassistenten oder der Verwaltung (Integrationen › Server), sonst `auto`. Ein Wert hier hat Vorrang |
| `SLOUCHCAT_TRUSTED_PROXIES` | leer | Welche Proxys `X-Forwarded-For` setzen dürfen: leer = niemand, `private` = RFC-1918-Netze, Loopback und `fc00::/7`, sonst eine kommagetrennte CIDR-Liste. Siehe «HTTPS mit Caddy». Fernsehen «Nur im Heimnetz» entscheidet mit derselben Liste, wo ein Gerät ist (siehe «Eigener Reverse-Proxy»): Ein eingetragener Proxy muss `X-Forwarded-For` setzen, sonst gilt jedes Gerät dahinter als ausser Haus. Wer «Nur im Heimnetz» nutzt und Geräte des Heimnetzes direkt auf den Port des Servers lässt, trägt die genaue Adresse des Proxys ein (z. B. `192.168.1.10/32`), nicht `private` |
| `SLOUCHCAT_MULTICAST_SOCKET` | `/run/slouchcat-multicast/multicast.sock` | Unix-Socket des Multicast-Begleiters, ein absoluter Pfad, sonst kein Start; lesen Server und Begleiter. Die mitgelieferten Compose-Dateien reichen die Variable nicht durch, es gilt dort immer der Standard |
| `SLOUCHCAT_MULTICAST_INTERFACES` | leer | Nur beim Begleiter (`compose.multicast.yaml`): Schnittstellen, auf denen er Gruppen beitreten darf, kommagetrennt (`eth0,eth0.20`). Leer = die Schnittstelle mit der Standardroute. Eine Schnittstelle, die es nicht gibt, oder keine Standardroute verhindert seinen Start |
| `SLOUCHCAT_DEPLOY_DIR`, `SLOUCHCAT_UPDATER_VERSION` | (nur Compose, `.env`) | Absoluter Host-Pfad von `deploy/` und Tag des Updater-Images; nur mit `compose.updater.yaml`, siehe «Updater-Begleiter» |
| `SLOUCHCAT_DOMAIN`, `ACME_EMAIL` | (nur Compose, `.env`) | Host-Name und ACME-Adresse für das Profil `https`; sie lesen Caddy, nicht der Server |
| `SLOUCHCAT_TMDB_API_KEY` | leer | TMDB-Lesetoken; übersteuert den im Assistenten gespeicherten Schlüssel |
| `SLOUCHCAT_TVDB_API_KEY`, `SLOUCHCAT_TVDB_PIN` | leer | TheTVDB (optional), siehe «Metadaten-Anbieter und Trailer» |
| `SLOUCHCAT_YOUTUBE_API_KEY` | leer | YouTube Data API v3 für Trailer (optional) |
| `SLOUCHCAT_FANART_API_KEY`, `SLOUCHCAT_FANART_CLIENT_KEY` | leer | Fanart.tv als letzte Bildquelle (optional, Konzept 10); eingeschaltet wird sie unter «Metadaten» |
| `SLOUCHCAT_GOOGLEBOOKS_API_KEY` | leer | Google Books als Quelle für Hörbücher (optional, Konzept 19 D6); ohne Schlüssel ist die Quelle aus. Auch auf der Seite «Hörbücher: Quellen» eingebbar |
| `SLOUCHCAT_TRAKT_CLIENT_ID` | leer | Trakt Client ID für die Reihe «Spotlight» (optional, M7); welche öffentliche Liste sie zeigt, steht in der Verwaltung unter «Spotlight». Ohne Schlüssel bleibt die Reihe ausgeblendet |
| `SLOUCHCAT_TRAILER_AI` | `off` | KI-Schritt der Trailer-Suche; in dieser Version nur `off` |
| `SLOUCHCAT_ANILIST` | `on` | AniList als Metadatenquelle für Anime-Ordner (ohne Schlüssel); `off` schaltet sie serverweit ab, die Häkchen an den Ordnern bleiben |
| `SLOUCHCAT_SMTP_HOST`, `SLOUCHCAT_SMTP_PORT`, `SLOUCHCAT_SMTP_USER`, `SLOUCHCAT_SMTP_PASSWORD`, `SLOUCHCAT_SMTP_FROM` | leer | E-Mail-Server der Benachrichtigungen (optional, M8); übersteuert den in der Verwaltung hinterlegten Server. Ohne Port gilt 587, 465 oder 25 je nach `SLOUCHCAT_SMTP_TLS` |
| `SLOUCHCAT_SMTP_TLS` | `starttls` | Verschlüsselung zum E-Mail-Server: `starttls`, `tls` (implizit) oder `none` |
| `SLOUCHCAT_TELEGRAM_BOT_TOKEN` | leer | Token des Telegram-Bots von @BotFather (optional, M8); übersteuert das in der Verwaltung hinterlegte Token |
| `SLOUCHCAT_PUBLIC_URL` | leer | Öffentliche Adresse des Servers für Links in E-Mails und Nachrichten (optional, M8); übersteuert die Einstellung in der Verwaltung |
| `SLOUCHCAT_PUSH_RELAY` | `https://push.slouchcat.com` | Ursprung der Push-Weiterleitung der Android-App (Konzept 27, ADR 0044): nur Schema und Name, beim Umzug mehrere durch Komma getrennt. Push-Adressen dieses Ursprungs bekommen Meldungen mit Satzgrösse 2700 Byte und höchstens 350 Zeichen Text; nur 410 löscht sie, jede andere Antwort wird wiederholt |
| `SLOUCHCAT_UPDATE_MANIFEST_URL` | Release-Manifest auf GitHub | Quelle der Update-Prüfung (M8); ein anderer Wert gilt nur mit `--dev` (Tests mit Mock) |
| `SLOUCHCAT_UPDATER_URL` | leer | Adresse des Updater-Begleiters im internen Docker-Netz, z. B. `http://slouchcat-updater:8099` (optional, Konzept 15, ADR 0024); setzt `compose.updater.yaml`. Leer: kein Begleiter, die Karte «Server» zeigt die Schritte für das Update von Hand |
| `SLOUCHCAT_UPDATE_CHANNEL` | leer | Nur für Testinstanzen (Konzept 29, ADR 0056): leer oder `stable` = Release «latest», `candidate` = Kandidat vor der Freigabe. Lesen Server und Updater-Begleiter; ein anderer Wert verhindert den Start, im Begleiter auch zusammen mit `SLOUCHCAT_UPDATE_MANIFEST_URL` |
| `SLOUCHCAT_SANDBOX` | leer | Nur für Testinstanzen (Konzept 29, ADR 0057): `on` = «Testbetrieb», nichts nach aussen (E-Mail, Push, Telegram), keine Änderung in Seerr, Radarr, Sonarr, keine Podcast-Downloads, kein Löschen von Dateien der Bibliothek. Fernsehen läuft wie produktiv (Entscheid vom 14. Dezember 2026): Ein Empfang belegt beim Anbieter einen Platz des Haushalts. Nur `on`, `off` oder leer, sonst kein Start; mit `config/sandbox-required` startet der Server nur mit `on` |
| `SLOUCHCAT_INSTANCE_NAME` | leer | Nur für Testinstanzen (Konzept 29): höchstens 20 Zeichen, als Marke in der Kopfzeile und vor dem Seitentitel |
| `SLOUCHCAT_TEST_UPDATER_DIR` | leer (`/run/slouchcat-updater`) | Anderer geteilter Ordner des Updaters (`token`, `state.json`, `server.json`); gilt nur mit `--dev` (Tests), sonst Warnung im Log |
| `SLOUCHCAT_TELEGRAM_BASE_URL` | leer | Basis-URL eines Telegram-Mocks; gilt nur mit `--dev` (Tests) |
| `SLOUCHCAT_TEST_SPOTLIGHT_REFRESH_GAP` | leer (eine Minute) | Kürzere Sperre zwischen zwei manuellen Spotlight-Abrufen, z. B. `2s`; gilt nur mit `--dev` (e2e-Suite), sonst Warnung im Log und die Minute bleibt |
| `SLOUCHCAT_TEST_WISH_CREATE_PER_HOUR` | leer (20) | Höhere Grenze neuer Wünsche je Profil und Stunde, z. B. `1000`; gilt nur mit `--dev` (e2e-Suite), sonst Warnung im Log und die 20 bleiben |
| `TZ` | (Compose: `Europe/Zurich`) | Zeitzone |
| `NVIDIA_VISIBLE_DEVICES`, `NVIDIA_DRIVER_CAPABILITIES` | `all`, `compute,video,utility` | für das NVIDIA Container Toolkit |

### Metadaten-Anbieter und Trailer

Slouchcat holt Titeldaten, Bilder, Besetzung und Freigaben bei externen Anbietern; jede Installation
bringt ihre eigenen Schlüssel mit (Entscheid 7, ADR 0006). Schlüssel gehören nur in `deploy/.env`,
nie ins Repository; das Log maskiert sie.

| Anbieter | Pflicht? | Wofür | Schlüssel |
|---|---|---|---|
| TMDB | ja | Filme und Serien (Hauptquelle): Texte de/en, Genres, Freigaben, Besetzung, Poster, Hintergründe, Episodenbilder, Trailer-Liste | Lesetoken (v4) im Einrichtungsassistenten oder `SLOUCHCAT_TMDB_API_KEY` |
| TheTVDB | nein | Serien, die TMDB nicht kennt, und von Hand zugeordnete TVDB-IDs | `SLOUCHCAT_TVDB_API_KEY`, bei einem nutzerfinanzierten Schlüssel («user-supported») zusätzlich die Abonnenten-PIN als `SLOUCHCAT_TVDB_PIN`; die Lizenzbedingungen stehen auf thetvdb.com |
| YouTube Data API v3 | nein | Trailer für Deutsch und Englisch, wenn TMDB keinen nennt | `SLOUCHCAT_YOUTUBE_API_KEY` (kostenlos) |
| Fanart.tv | nein | Logos und Poster in hoher Güte als letzte Bildquelle, nach lokalen Dateien und den Quellen des Ordners; nur mit Schalter unter «Metadaten» | Projektschlüssel `SLOUCHCAT_FANART_API_KEY` (kostenlos, fanart.tv → Konto → API; neue Bilder nach 7 Tagen), optional der persönliche Schlüssel `SLOUCHCAT_FANART_CLIENT_KEY` (neue Bilder nach 2 Tagen); beide auch unter «Integrationen». Die Schlüssel gehen als Header, nie in der Adresse |
| Hörbücher: Audible (mit Audnexus), Deutsche Nationalbibliothek, Apple Books, Open Library | nein | Angaben, Länge und Cover für Hörbücher als Füller je Ordner nach den Dateien (Konzept 19 D6, ADR 0031); Audible, DNB und Apple Books ab Werk an. Audibles Nutzungsbedingungen verbieten das automatische Auslesen; jeder Admin kann Audible in der Liste des Ordners ausschalten | keiner |
| Hörbücher: Google Books | nein | weiterer Füller für Hörbücher, ab Werk nicht in der Liste | Schlüssel `SLOUCHCAT_GOOGLEBOOKS_API_KEY` (Google Cloud, Books API) oder auf der Seite «Hörbücher: Quellen» |
| Trakt | nein | Eine öffentliche Liste nach Wahl für die Reihe «Spotlight» («Trending bei Trakt», «Beliebt bei Trakt», «Meistgesehen», «Meistgesammelt», «Am meisten erwartet», «Kinocharts» oder die Adresse einer öffentlichen Liste), im eingestellten Abstand mit der eigenen Bibliothek verschnitten; kein Login je Profil, nichts wird hochgeladen (I-7) | `SLOUCHCAT_TRAKT_CLIENT_ID` (kostenlos: unter https://trakt.tv/oauth/applications eine App anlegen, Redirect URI `urn:ietf:wg:oauth:2.0:oob`; nur die Client ID zählt) |

YouTube-Schlüssel in drei Schritten: In der Google Cloud Console (`console.cloud.google.com`) ein neues
Projekt anlegen und unter «APIs & Dienste → Bibliothek» die «YouTube Data API v3» aktivieren. Danach
unter «Anmeldedaten» mit «Anmeldedaten erstellen → API-Schlüssel» einen Schlüssel erzeugen. Den
Schlüssel in `deploy/.env` als `SLOUCHCAT_YOUTUBE_API_KEY` eintragen und den Container neu starten.

Das kostenlose Kontingent beträgt 10'000 Einheiten pro Tag; eine Suche kostet 100, die Abfrage der
Videodetails 1 Einheit, also höchstens rund 100 Suchen täglich. Das Kontingent beginnt um Mitternacht
pazifischer Zeit (9 Uhr MEZ, 10 Uhr MESZ) neu. Ist es aufgebraucht, bleibt der Trailer eines Titels
«ausstehend» und wird nach dem nächsten Bibliotheks-Scan erneut gesucht. Slouchcat speichert nur die
Video-ID und spielt Trailer über `youtube-nocookie.com` ein; es lädt nie etwas von YouTube herunter.
Von Hand eingetragene Trailer (Verwaltung eines Titels) bleiben bei jeder Aktualisierung erhalten.

`SLOUCHCAT_TRAILER_AI` ist für einen späteren KI-Schritt der Trailer-Suche reserviert; in dieser
Version gibt es nur `off` (ein anderer Wert erzeugt eine Warnung im Log und bleibt wirkungslos).

### Healthcheck

Das Image definiert den Healthcheck selbst (`slouchcat healthcheck` ruft
`http://127.0.0.1:8096/api/v1/healthz` auf; kein curl im Image), Compose übernimmt ihn:
Intervall 5 s, Timeout 2 s, Startphase 10 s mit Prüfung jede Sekunde (`--start-interval`, Docker Engine
ab 25), 3 Versuche. In der Startphase meldet der Container «healthy» spätestens eine Sekunde, nachdem der
Server bereit ist; Fehlversuche darin zählen nicht. Mit nur 1 s Startphase kam die zweite Prüfung erst nach
6 s, so dass ein Start knapp über 1 s als 6 s gemessen wurde (CI-Prüfung `measure-healthy.sh`, Grenze 5 s).

## Updater-Begleiter (`compose.updater.yaml`, freiwillig)

Der Begleiter (`server/cmd/updater`, Image `ghcr.io/slouchcat/slouchcat-updater`, ADR 0024) installiert
die neueste Fassung, wenn ein Administrator in der Verwaltung auf «Update installieren» drückt. Ab
Werk ist er nicht dabei.

**Warum getrennt.** Er braucht `/var/run/docker.sock`, und wer den Socket hat, hat Root auf dem
Gastgeber. Darum läuft er in einem eigenen Container ohne veröffentlichten Port, ohne Benutzer und
ohne Medien, und er sieht weder `./config` (Datenbank, `secret.key`, Sicherungen) noch `./cache`:
`compose.updater.yaml` legt über beide Pfade ein leeres, schreibgeschütztes tmpfs (Compose liest die
Quellen von Bind-Mounts nicht; der Server bekommt die Ordner des Gastgebers). Ein Konfigurations- oder
Cache-Ordner ausserhalb von `deploy/` ist beim Begleiter weder eingehängt noch verdeckt; fehlt
`deploy/config` oder `deploy/cache`, legt Docker den Einhängepunkt leer an (Eigentümer root). Der Server
sieht den Socket nie; er erreicht den Begleiter nur im internen
Netz unter `http://slouchcat-updater:8099` (`SLOUCHCAT_UPDATER_URL`) mit
`Authorization: Bearer <token>`. Der Begleiter nimmt drei feste Aufträge ohne Parameter an: «installiere die
neueste», «Multicast-Begleiter ein» und «Multicast-Begleiter aus» (die zwei letzten mit Konzept 33, siehe
«Multicast-Begleiter»). Beim Installieren bestimmt er die Fassung selbst: Manifest lesen, Version streng
`X.Y.Z` und neuer als die laufende (Label
`org.opencontainers.image.version` des Containers), Feld `image` mit Digest Pflicht.

**Einrichten** (aus `deploy/`):

```bash
mkdir -p updater
echo "SLOUCHCAT_DEPLOY_DIR=$(pwd)" >> .env      # absoluter Host-Pfad dieses Ordners
docker compose -f compose.yaml [-f …] -f compose.updater.yaml up -d
```

`compose.updater.yaml` kommt **zu allen bisher verwendeten `-f`-Dateien dazu**, als letzte, oder
hinten an `COMPOSE_FILE` in `.env` (`compose.yaml:compose.intel.yaml:compose.updater.yaml`). Die Datei
verlangt `SLOUCHCAT_DEPLOY_DIR` (`${SLOUCHCAT_DEPLOY_DIR:?…}`): Der Begleiter hängt `deploy/` unter
genau diesem Pfad ein, damit `./config`, `./cache` und alle relativen Pfade bei ihm wie auf dem
Gastgeber aufgelöst werden. Der Begleiter interpoliert nur aus den Env-Dateien, nie aus der Shell:
Jede Variable, die eine Compose-Datei verwendet (etwa `RENDER_GID` aus `compose.intel.yaml` oder
`SLOUCHCAT_VERSION`), muss in `.env` stehen, nicht nur exportiert sein. Dem Dienst `slouchcat` gibt
die Datei `./updater` unter
`/run/slouchcat-updater` (lesend und schreibend), `SLOUCHCAT_UPDATER_URL` und `depends_on: updater`.

**Der geteilte Ordner `deploy/updater/`** (Rechte `0700`, Eigentümer `PUID:PGID`):

| Datei | Schreiber | Rechte | Inhalt |
|---|---|---|---|
| `token` | Begleiter, beim ersten Start | `0600`, `PUID:PGID` | 32 Zufallsbytes hex; erscheint nie im Log |
| `state.json` | Begleiter, nach jeder Phase atomar | `0644`, `PUID:PGID` | Phase, von, nach, Ergebnis, Migration ja/nein, Sicherung, Code, Meldung |
| `multicast.json` | Begleiter, nach jeder Phase atomar | wie `state.json` | Der letzte Auftrag für den Multicast-Begleiter: Richtung, Phase, Beginn, Ende, Code, Meldung. `state.json` kennt nur Installationen |
| `server.json` | Server, bei jedem Start vor und nach den Migrationen | Server | Version, Schema vor und nach, Name der Sicherung; ein zweiter Start derselben Version behält Schema vor der Migration und erste Sicherung (die der Server nie löscht), «danach» ist leer bis zum Ende der Migrationen |

**Ablauf** (`POST /install`): Phasen `checking`, `backing_up`, `pulling`, `verifying`, `restarting`,
`waiting`, dann `done`, `rolled_back` oder `failed`.

1. Manifest (20 s, höchstens 64 KiB; fällt die Download-Adresse der Releases aus, liest der Begleiter
   dieselbe Datei über die GitHub-API), laufende Version, Labels des Containers `slouchcat`
   (`com.docker.compose.project`, `.project.config_files`, `.project.working_dir`,
   `.project.environment_file`; ohne das letzte gilt `<working_dir>/.env`). Arbeitsordner, jede
   Compose- und Env-Datei muss nach Auflösen der Symlinks in `SLOUCHCAT_DEPLOY_DIR` liegen. Eine
   Ablehnung hier ändert nichts und kommt als HTTP 422 zurück (`not_newer`, `manifest_invalid`,
   `manifest_unreachable`, `no_digest`, `no_compose_labels`, `outside_deploy_dir`); läuft schon ein
   Update, 409 `busy`. Der Server selbst lehnt die Installation mit 409 `backup_busy` oder
   `restart_pending` ab, solange eine Sicherung, eine Wiederherstellung oder ein Neustart ansteht;
   umgekehrt antworten Neustart, Wiederherstellung und Sicherung 409 `update_running`, solange eine
   Installation läuft.
2. Env-Datei nach `.env.bak-vor-<X>` sichern (`0600`, Eigentümer wie das Original; der Updater löscht
   nie eine Sicherung des Updates und ersetzt keine: ist der Name belegt, nimmt er `-2`, `-3`, …) und nur
   den Wert der Zeile `SLOUCHCAT_VERSION=` setzen; Leerzeichen, Anführungszeichen
   (`"…"`, `'…'`) und ein Kommentar ` # …` bleiben (fehlt die Zeile, wird sie angehängt). Bei mehreren
   Env-Dateien gilt die letzte, die die Zeile enthält, sonst die letzte. Ist die Env-Datei ein Symlink,
   ersetzt er das Ziel in dessen Ordner; der Link bleibt.
   Dann ersetzt er jede offizielle Compose-Datei des Projekts, die nicht selbst geändert wurde, durch
   die des Releases (Prüfsumme aus dem Manifest, Abruf ebenfalls mit Ausweichweg): die alte bleibt als
   `<Datei>.bak-vor-<Fassung>` liegen. Eine selbst geänderte Datei bleibt liegen und bekommt dann keine
   Neuerungen. Eigene Anpassungen gehören darum in `.env` oder in eine eigene Override-Datei (etwa
   `compose.override.yaml`, bei `COMPOSE_FILE` oder `-f` dort angehängt); andere Dateien fasst der
   Begleiter nie an. Scheitert dieser Schritt, bricht die
   Installation vor dem Pull ab.
3. `docker compose --project-name … --project-directory … --env-file … -f … pull slouchcat` (bis zu
   dreimal, wenn der Pull scheitert), dann die
   `RepoDigests` des Images, das Compose für `slouchcat` auflöst (`config --format json`), mit dem
   Digest des Manifests vergleichen (sie enthalten den Digest des Image-Index, mit dem
   containerd-Image-Speicher wie mit dem klassischen); bei Abweichung `.env` zurück,
   `digest_mismatch`, kein Neustart.
4. `docker compose … up -d --no-deps --no-build slouchcat`, **ohne `--wait`**: Der Healthcheck des
   Images (5 s Abstand, 3 Versuche) meldet `unhealthy` schon nach rund 16 s, während eine lange
   Migration noch läuft. Der Begleiter wartet selbst bis zu zehn Minuten auf `healthy` und auf
   `server.json` mit der neuen Version; `unhealthy` innerhalb dieser Zeit ist nicht endgültig. Läuft
   der Container nicht mehr und ist er dreimal neu gestartet, `dead` oder beendet ohne Neustart durch
   seine Restart-Policy, hört er sofort auf zu warten.
5. Scheitert der Start: Zeigt `server.json` für die neue Version eine Migration (Schema geändert oder
   Migration begonnen und nicht beendet), nimmt er nichts zurück (`failed`, `migrated_no_rollback`, mit
   dem Namen der Sicherung `pre-migration-…`). Sonst setzt er `.env` zurück, startet die alte Fassung
   und meldet `rolled_back`; kommt auch sie nicht hoch, `rollback_failed`.
6. Nach dem gesunden Start, nur wenn `compose.multicast.yaml` zum Projekt gehört: `docker compose … up -d
   --no-deps --no-build --pull never multicast`. Scheitert das, bleibt das Update gültig, und die Meldung
   nennt es.

**Unterbrechung.** Bei SIGTERM (`docker stop`, `stop_grace_period: 30s`) beendet der Begleiter den
laufenden Compose-Aufruf, nimmt nichts zurück und schreibt keinen Endzustand; er wartet höchstens 25 s.
`state.json` behält die Phase, und der nächste Start schliesst das Update ab: in `checking` bis
`verifying` setzt er die Env-Datei aus der Sicherung dieser Installation (`.env.bak-vor-<X>`, ggf. mit `-2`, `-3`, …; ihr Name steht in `state.json`) zurück, wenn sie noch `X` nennt und die
Sicherung da ist, und meldet `failed`; in `restarting` oder `waiting` wartet er im Hintergrund erneut
bis zu zehn Minuten (Phase `waiting`, `/install` ist so lange `busy`, frühes Ende bei einem
abgestürzten Container) und meldet `done`, wenn `X` gesund läuft und `server.json` `X` nennt, sonst
`failed` (mit `migrated_no_rollback` bei einer Migration), ohne Rücknahme: Der neue Server kann noch
migrieren. Compose läuft beim Start nie.

**Dateien und Log.** Modus und Eigentümer von `token`, `state.json` und `deploy/updater/` setzt der
Begleiter nur über offene Dateideskriptoren, nie per Pfad, denn der Server kann in den Ordner
schreiben. Gelesen wird ohne Symlinks zu folgen und nur aus regulären Dateien; ein `token`, der ein
Symlink, ein harter Link oder eine FIFO ist, wird entfernt (nicht sein Ziel) und neu angelegt. Ein
gescheiterter Docker-Aufruf erscheint im Log mit Exit-Status und nur seiner letzten Zeile, jedes
`KEY=value` geschwärzt.

**Den Begleiter aktualisieren.** Ab 1.18.0 folgt er dem Server von selbst: Läuft der Server in der
Fassung des Manifests und ist der Begleiter älter, setzt er `SLOUCHCAT_UPDATER_VERSION` in `.env`
(mit Sicherung wie bei `SLOUCHCAT_VERSION`) und erstellt sich neu; kommt der neue nicht hoch, stellt
er die alte Fassung wieder her. Ein Begleiter vor 1.18.0 muss einmal von Hand gehoben werden (die
Karte zeigt dann «Updater veraltet» mit diesem Befehl), `X` ist die Fassung des Servers; fehlt die
Zeile in `.env`, wird sie angehängt:

```bash
cd <deploy-ordner> && (grep -q '^SLOUCHCAT_UPDATER_VERSION=' .env && sed -i 's/^SLOUCHCAT_UPDATER_VERSION=.*/SLOUCHCAT_UPDATER_VERSION=X/' .env || echo 'SLOUCHCAT_UPDATER_VERSION=X' >> .env) && docker compose up -d updater
```

Wer die Compose-Dateien mit `-f` aufzählt statt mit `COMPOSE_FILE`, hängt dieselbe `-f`-Liste an.

**Aufräumen.** Nach einer erfolgreichen Installation entfernt der Begleiter alte Images, ausser dem
laufenden und dem der vorherigen Fassung (Ziel einer Rücknahme); benutzte Images bleiben.

**Ohne Begleiter** bleibt das Update von Hand: `SLOUCHCAT_VERSION` in `.env` setzen, dann
`docker compose pull` und `docker compose up -d` (mit denselben `-f`-Dateien).

Umgebung des Begleiters: `SLOUCHCAT_DEPLOY_DIR` (Pflicht), `PUID`/`PGID` (Standard `1000`),
`SLOUCHCAT_CONTAINER` (Standard `slouchcat`), `SLOUCHCAT_UPDATE_MANIFEST_URL` (Standard: das
Manifest der Update-Prüfung; nur `https`, auch bei Weiterleitungen, höchstens zehn; nur für Tests
ändern), `SLOUCHCAT_LOG_FORMAT` (`json` oder `text`).
`task deploy:build:updater` baut das Image lokal, `task deploy:config` prüft die Override-Datei mit.

## Multicast-Begleiter (`compose.multicast.yaml`, freiwillig)

Nur für Multicast-Quellen von Fernsehen (`udp://[quelle@]gruppe:port`, `rtp://…`; Konzept 31,
Abschnitte 8.2 und 8.3, ADR 0059). HTTP-, HLS-, Xtream- und M3U-Quellen brauchen ihn nicht. Der Weg für
Betreiber, mit den Schritten an Router, Bridge und `rp_filter`, steht in `docs/INSTALLATION.md`,
«Fernsehen über Multicast».

**Warum getrennt.** Ein Container im Bridge-Netz von Docker empfängt kein Multicast von aussen. Der
Server bleibt im Bridge-Netz; der Begleiter (`slouchcat multicast`, dasselbe Image) läuft im Netz des
Rechners, tritt auf Anfrage einer Gruppe bei und reicht den offenen UDP-Socket über einen Unix-Socket
weiter (`SCM_RIGHTS`). Der Server liest den Socket selbst; durch den Begleiter fliesst kein Paket, und
er führt keinen Zustand.

**In der Verwaltung ein- und ausschalten** (Konzept 33, ADR 0024, Nachtrag vom 22. Dezember 2026). Mit dem
Updater-Begleiter schaltet ein Administrator ihn auf der Karte «Multicast-Begleiter» (Fernsehen →
Einstellungen) ein und aus. Beides erstellt den Container `slouchcat` neu; laufende Wiedergaben brechen ab.

- **Ein** (`POST /multicast/on`): `compose.multicast.yaml` des laufenden Releases holen (Prüfsumme aus dem
  Manifest; eine Datei mit eigenen Änderungen bleibt), `./multicast` mit `PUID:PGID` und `0700` anlegen,
  `.env` sichern und den Namen direkt vor `compose.updater.yaml` in `COMPOSE_FILE` einfügen, die neue Liste
  mit `docker compose config` prüfen, den Dienst `multicast` starten und beobachten, dann `slouchcat` neu
  erstellen und auf ihn warten. Scheitert ein Schritt, kommt die alte Liste zurück.
- **Aus** (`POST /multicast/off`): den Namen streichen, `slouchcat` neu erstellen und auf ihn warten, dann
  `docker rm -f slouchcat-multicast`. Zusatzdatei und Ordner bleiben liegen.
- **Voraussetzung:** `COMPOSE_FILE` steht in der Env-Datei, als einfache Liste von Namen mit `:`, und nennt
  genau die Dateien, mit denen der Container läuft. Sonst lehnt der Updater-Begleiter ab, bevor er etwas
  ändert (`compose_file_not_in_env`, `compose_file_unsupported`, `compose_file_mismatch`). Weitere Gründe:
  `busy`, `already_on`, `already_off`, `no_compose_labels`, `outside_deploy_dir`, `env_drift` (das Image aus
  `.env` ist nicht das laufende), `container_name_taken`, `deploy_files`.
- **Sicherungen:** `.env.bak-vor-multicast-an` und `.env.bak-vor-multicast-aus` (bei belegtem Namen `-2`,
  `-3`, …); nach jedem Ende eines Auftrags bleiben höchstens je die drei jüngsten. Ein gescheiterter oder
  zurückgenommener Auftrag löscht seine eigene Sicherung, sobald `.env` wieder auf der alten Liste steht.
- **Zustand:** `updater/multicast.json` mit den Phasen `checking`, `preparing`, `starting`, `restarting`,
  `waiting`, `removing`, dann `done`, `rolled_back` oder `failed`. Ein unterbrochener Auftrag wird beim
  nächsten Start des Updater-Begleiters abgeschlossen oder zurückgenommen.

**Einrichten von Hand** (aus `deploy/`):

```bash
mkdir multicast && sudo chown 1000:1000 multicast   # PUID:PGID aus .env
docker compose -f compose.yaml [-f …] -f compose.multicast.yaml up -d
```

oder `compose.multicast.yaml` hinten an `COMPOSE_FILE` in `.env`, mit Updater-Begleiter vor
`compose.updater.yaml`. Die Datei gibt dem Dienst `slouchcat`
den Ordner `./multicast` unter `/run/slouchcat-multicast` und `depends_on: multicast`; am Server ändert
sich sonst nichts.

**Was die Datei dem Begleiter gibt und nimmt:**

| | |
|---|---|
| Netz | `network_mode: host`; kein veröffentlichter Port, er öffnet auch selbst keinen |
| Benutzer | `${PUID:-1000}:${PGID:-1000}`, nicht root |
| Rechte | `cap_drop: [ALL]`, `no-new-privileges:true`, `read_only: true`; nicht privilegiert |
| Dateien | nur `./multicast` unter `/run/slouchcat-multicast`; nicht `./config`, nicht `./cache`, keine Medien |
| Umgebung | nur `TZ` und `SLOUCHCAT_MULTICAST_INTERFACES`; kein Schlüssel des Servers |
| Healthcheck | aus (`healthcheck: disable: true`): Der Healthcheck des Images fragt den HTTP-Port des Servers, den der Begleiter nicht hat |

**Was der Begleiter selbst prüft** (`server/internal/live/companion`), unabhängig vom Server:

- Der Socket `multicast.sock` hat die Rechte `0600`; ein alter Socket wird beim Start ersetzt. Eine
  Verbindung wird nur angenommen, wenn das Gegenüber dieselbe Benutzernummer hat (`SO_PEERCRED`).
- Je Verbindung eine Anfrage als JSON-Zeile (`join` mit Gruppe, Quelle, Port, Schnittstelle;
  `interfaces`), die Antwort eine JSON-Zeile, bei `join` mit dem Socket.
- Nur Multicast-Gruppen, nie `224.0.0.0/24`, `239.255.255.250` und die link- und
  schnittstellenlokalen IPv6-Bereiche (`ff02::/16`, `ff01::/16`); nur Ports ab 1024; eine feste Quelle
  nur als gewöhnliche Adresse derselben Familie; nur Schnittstellen aus `SLOUCHCAT_MULTICAST_INTERFACES`
  (ohne Angabe die mit der Standardroute); höchstens 60 Beitritte je Minute.
- Er sendet nie Daten und kennt keine Zugangsdaten. Auf `interfaces` nennt er seine Schnittstellen mit
  ihren globalen IPv6-Präfixen; der Server zählt Adressen darin zum Heimnetz.

Welche Gruppen der Server anfragt, bestimmen die Freigaben je Quelle in der Verwaltung (Gruppe, Port,
Schnittstelle). Läuft kein Begleiter am Socket, melden Multicast-Quellen das Problem
`companion_missing` («Multicast-Begleiter fehlt»); `GET /api/v1/admin/live/multicast` nennt den Zustand
und die Schnittstellen.

**Entfernen von Hand.** `compose.multicast.yaml` aus `COMPOSE_FILE` streichen, `docker compose up -d`, dann
`docker rm -f slouchcat-multicast`.

**Update.** Der Updater-Begleiter erstellt mit Konzept 33 nach dem gesunden Start von `slouchcat` auch den
Dienst `multicast` neu, wenn dessen Datei zum Projekt gehört. Das Update auf diese Fassung selbst führt noch der
alte Updater-Begleiter aus: Danach läuft der Multicast-Begleiter mit der alten Fassung weiter, bis du
`docker compose up -d` aufrufst.

`task deploy:config` prüft `compose.yaml` zusammen mit `compose.multicast.yaml`.

## HTTPS mit Caddy (Compose-Profil `https`)

Das Profil `https` startet zusätzlich zum Server einen Caddy (`caddy:2.10`), der TLS beendet und an
`slouchcat:8096` weiterreicht. Ohne das Profil läuft Caddy nicht und es ändert sich nichts. Der Server
setzt das `Secure`-Attribut am Sitzungs-Cookie anhand von `X-Forwarded-Proto`; Caddy sendet den Header
selbst. Browser verlangen HTTPS für Dienste wie den Service Worker der PWA (ausser auf `localhost`), für
Zugriffe von aussen ist das Profil also der vorgesehene Weg.

**Voraussetzungen**

1. Ein DNS-Eintrag (A und gegebenenfalls AAAA) für die Domain, z. B. `media.example.org`, der auf die
   öffentliche Adresse des Docker-Hosts zeigt. Bei wechselnder Heimadresse ein DynDNS-Name.
2. Im Router die Ports **80/tcp**, **443/tcp** und **443/udp** (HTTP/3) auf den Docker-Host
   weiterleiten. Port 80 braucht Let's Encrypt für die Prüfung und Caddy für die Weiterleitung auf HTTPS.
3. Die Ports 80 und 443 müssen auf dem Host frei sein (kein anderer Webserver).

**Konfiguration** in `.env` (Vorlage `.env.example`):

```bash
SLOUCHCAT_DOMAIN=media.example.org   # Pflicht; ohne Wert gilt "localhost" (siehe unten)
ACME_EMAIL=admin@example.org         # optional, für Ablaufhinweise von Let's Encrypt
SLOUCHCAT_TRUSTED_PROXIES=private    # Caddy läuft im privaten Docker-Netz; nur mit compose.https-only.yaml (s. u.)
```

`SLOUCHCAT_TRUSTED_PROXIES` ist wichtig: Ohne diese Einstellung ignoriert der Server `X-Forwarded-For` und
sähe jeden Zugriff als Zugriff von der Caddy-Adresse im Docker-Netz. Das verfälscht die Zuordnung der
Anmeldeversuche (Begrenzung der Fehlversuche je Client) und das Log.

**`private` ist nur sicher, wenn Port 8096 für nicht vertrauenswürdige Clients unerreichbar ist.** `private`
vertraut jedem Absender aus einem privaten Netz (RFC 1918, Loopback, `fc00::/7`), nicht nur Caddy. Caddy
überschreibt `X-Forwarded-For` bei allem, was über ihn läuft, aber ein Gerät im Heimnetz, das direkt auf
`http://<host>:8096` zugreift, ist ebenfalls ein «privater» Absender und kann den Header selbst setzen und
sich damit eine beliebige Client-Adresse geben (und so die Begrenzung der Anmeldeversuche je Adresse
umgehen). Deshalb ist der **normale Weg für das Profil `https`**, den Override `compose.https-only.yaml`
dazuzunehmen: Dann veröffentlicht der Host Port 8096 gar nicht, und der Server ist nur über Caddy erreichbar.
Wo 8096 trotzdem im LAN offen bleibt, statt `private` die genaue Adresse oder das Docker-Netz von Caddy als
CIDR eintragen (`docker network inspect` zeigt es). Die Sperre falscher PINs hängt nicht von dieser
Einstellung ab (sie zählt je Sitzung und Profil), nur die Begrenzung der Anmeldeversuche je Adresse.

**Start**

```bash
cd deploy
mkdir -p config cache
docker compose --profile https up -d      # oder: task deploy:up:https
docker compose --profile https logs -f caddy
```

Caddy startet erst, wenn der Server `healthy` ist (`depends_on`, `service_healthy`).

**Erstes Zertifikat.** Beim ersten Aufruf holt Caddy das Zertifikat von Let's Encrypt (HTTP-01 auf Port 80,
TLS-ALPN-01 auf Port 443). Das dauert einige Sekunden; im Log erscheint `certificate obtained
successfully`. Danach ist die Seite unter `https://media.example.org` erreichbar, `http://` leitet
automatisch um. Die Erneuerung läuft selbstständig (etwa 30 Tage vor Ablauf). Zertifikate und ACME-Konto
liegen im Volume `caddy_data`: dieses Volume nicht löschen (`docker compose down -v` löscht es), sonst
fordert Caddy neue Zertifikate an und stösst an die Ratenbegrenzung von Let's Encrypt.

**Konfigurationsprüfung.** `task deploy:caddy:validate` prüft die `Caddyfile` mit dem Caddy-Image (einmal mit
leerer, einmal mit gesetzter `ACME_EMAIL`).

### Test ohne öffentliche Domain

Mit `SLOUCHCAT_DOMAIN=localhost` stellt Caddy das Zertifikat aus seiner **internen CA** aus; kein DNS, kein
Router, kein Internet nötig. Der Browser zeigt eine Warnung, solange er der Caddy-CA nicht vertraut (`curl`
mit `-k`). Das reicht, um Login, `Secure`-Cookie und Streaming über HTTPS zu prüfen. Dasselbe gilt für einen
Namen im Heimnetz (z. B. `slouchcat.home.arpa` in der lokalen DNS-Auflösung): Let's Encrypt kann ihn nicht
prüfen, also nimmt man die interne CA. Wer die Warnung auf einem Gerät nicht sehen will, installiert das
Stammzertifikat der Caddy-CA dort:

```bash
docker compose --profile https cp caddy:/data/caddy/pki/authorities/local/root.crt ./caddy-root.crt
```

### Domain nicht aus dem Internet erreichbar

Let's Encrypt prüft über Port 80/443; ist der Host von aussen nicht erreichbar (kein Portforwarding,
CGNAT), schlägt die Ausstellung fehl. Dann gibt es drei Wege:

- **Interne CA** (siehe oben): `tls internal` im Site-Block der `Caddyfile`, der Name darf beliebig sein.
- **Eigenes Zertifikat** (z. B. von einer eigenen CA oder per DNS-Prüfung andernorts erzeugt): Dateien in
  einen Ordner legen, ihn in `compose.yaml` beim Dienst `caddy` einbinden
  (`- ./certs:/certs:ro`) und in der `Caddyfile` im Site-Block ergänzen:

  ```
  tls /certs/fullchain.pem /certs/privkey.pem
  ```

- **DNS-Challenge:** braucht ein Caddy-Image mit dem Plug-in des DNS-Anbieters; das liefert Slouchcat nicht
  mit. Wer das braucht, nimmt den Weg «Eigener Reverse-Proxy» mit einem selbst gebauten Caddy.

Nach einer Änderung an der `Caddyfile`: `docker compose --profile https up -d --force-recreate caddy`.

### Zugriff im LAN auf Port 8096

`compose.yaml` veröffentlicht den Server weiterhin auf Port **8096** (HTTP, ohne TLS). Das ist für das
Heimnetz bequem, aber ungeschützt: Passwörter und Sitzungs-Cookie laufen dort im Klartext, und das Cookie
ist ohne `X-Forwarded-Proto: https` nicht `Secure`. Der Router darf 8096 nie weiterleiten. Mit dem Profil
`https` ist der Override `compose.https-only.yaml` der empfohlene Normalfall: Er veröffentlicht 8096 nicht
mehr, der Server ist nur über Caddy erreichbar, und `SLOUCHCAT_TRUSTED_PROXIES=private` ist dann sicher
(Docker Compose ab 2.24):

```bash
docker compose -f compose.yaml -f compose.https-only.yaml --profile https up -d
```

Der Healthcheck im Container und die Verbindung von Caddy laufen im Docker-Netz und brauchen die
Veröffentlichung nicht. Im LAN lässt sich `https://media.example.org` auch von innen erreichen, wenn der
Router "NAT loopback" kann oder die lokale DNS-Auflösung den Namen auf die LAN-Adresse des Hosts setzt.

## Eigener Reverse-Proxy

Wer schon einen Reverse-Proxy betreibt (nginx, Traefik, ein externer Caddy, ein Router mit Proxy), lässt
das Profil `https` weg und leitet auf `http://<Docker-Host>:8096` weiter. Der Server stellt an den Proxy
diese Anforderungen:

| Anforderung | Grund |
|---|---|
| `X-Forwarded-Proto: https` weiterreichen | Der Server setzt das Sitzungs-Cookie nur dann mit `Secure`, wenn die Anfrage über HTTPS kam; ohne den Header bekommt der Browser ein unsicheres Cookie |
| `X-Forwarded-For` setzen (am besten überschreiben, nicht anhängen) und `SLOUCHCAT_TRUSTED_PROXIES` auf die Adresse des Proxys setzen | Sonst sieht der Server nur die Proxy-Adresse als Client. Eine Adresse oder ein Netz als CIDR (`172.18.0.0/16`), im privaten Netz `private`. Nie `0.0.0.0/0` eintragen: dann kann jeder Aufrufer seine Adresse fälschen |
| Keine Pufferung von Antworten für `/api/v1/items/*/stream`, `/api/v1/playback/*` und `/api/v1/live/*` | Range-Anfragen (Spulen) und lange HLS-Antworten sollen sofort durchlaufen; Pufferung füllt die Platte des Proxys und verzögert den Start. Ein Sender (`/api/v1/live/channels/<id>/stream`) ist eine Antwort ohne Ende; der Server setzt dort `X-Accel-Buffering: no` und schickt in Pausen der Quelle jede Sekunde ein Füllpaket |
| Anfragekörper mindestens 1 MB erlauben, 51 MiB für Senderlisten als Datei | nginx begrenzt standardmässig auf 1 MB (`client_max_body_size`). Eine M3U-Liste von Fernsehen darf 50 MiB gross sein, dazu 1 MiB Formularrahmen (`/api/v1/admin/live/sources/file`) |
| Lese- und Leerlauf-Timeouts mindestens 60 s | Segmentantworten warten auf den Transcoder; nginx `proxy_read_timeout` steht auf 60 s. Ein Sender liefert spätestens jede Sekunde Daten, solange er läuft |
| HTTP/2 und HTTP/3 zum Browser sind in Ordnung | Zum Server genügt HTTP/1.1 |
| Kein WebSocket nötig | Der Server nutzt keine WebSockets |
| Keine zusätzliche Kompression nötig | Der Server komprimiert selbst, was sich lohnt; Bilder und Video sind bereits komprimiert |

Der Proxy muss die Anfragen unverändert an die Wurzel weiterreichen (kein Unterpfad wie `/slouchcat/`;
die PWA erwartet die Wurzel einer Domain). Der Healthcheck-Pfad `/api/v1/healthz` ist nicht
anmeldepflichtig und eignet sich für die Überwachung durch den Proxy.

### nginx

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name media.example.org;
    # ssl_certificate / ssl_certificate_key ...

    client_max_body_size 51m;   # Senderlisten von Fernsehen als Datei

    location / {
        proxy_pass http://192.168.1.50:8096;
        proxy_http_version 1.1;
        proxy_set_header Host              $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For   $remote_addr;   # überschreibt, hängt nichts an
        proxy_set_header Connection        "";
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }

    location ~ ^/api/v1/(items/[^/]+/stream|playback/|live/) {
        proxy_pass http://192.168.1.50:8096;
        proxy_http_version 1.1;
        proxy_buffering off;
        proxy_request_buffering off;
        proxy_set_header Host              $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For   $remote_addr;
        proxy_set_header Connection        "";
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }
}
```

`$remote_addr` statt `$proxy_add_x_forwarded_for`: ein Aufrufer kann sonst eigene Einträge vorne anhängen.
Steht vor nginx noch ein weiterer Proxy, gehört dessen Adresse in `SLOUCHCAT_TRUSTED_PROXIES`.

### Nginx Proxy Manager

Ein Proxy Host mit Schema `http`, der Adresse des Docker-Hosts und Port `8096`; «Cache Assets» aus.
Nginx Proxy Manager setzt `X-Forwarded-For` und `X-Forwarded-Proto` selbst. Im Reiter «Advanced»
kommen die Zeilen für lange Antworten und grosse Senderlisten dazu; sie gelten für den ganzen Host:

```nginx
proxy_buffering off;
proxy_request_buffering off;
client_max_body_size 51m;
proxy_read_timeout 300s;
proxy_send_timeout 300s;
```

Auf dem Slouchcat-Host `SLOUCHCAT_TRUSTED_PROXIES` auf die Adresse von Nginx Proxy Manager setzen
(z. B. `192.168.1.10/32`). Hängt dieser `X-Forwarded-For` an, statt ihn zu überschreiben, schadet das
nicht: Der Server nimmt den letzten Eintrag, der nicht selbst ein eingetragener Proxy ist.

### Traefik

Traefik setzt `X-Forwarded-Proto` und `X-Forwarded-For` selbst und überschreibt gefälschte Werte von
Clients. Steht Traefik selbst hinter einem weiteren Proxy (z. B. Cloudflare), muss dessen Netz am
Einstiegspunkt unter `forwardedHeaders.trustedIPs` stehen, sonst sieht Slouchcat die Adresse dieses
Proxys. Als Labels am Dienst `slouchcat` (Traefik und Slouchcat im selben Docker-Netz, Port 8096 nicht
veröffentlichen, `compose.https-only.yaml`):

```yaml
services:
  slouchcat:
    labels:
      - traefik.enable=true
      - traefik.http.routers.slouchcat.rule=Host(`media.example.org`)
      - traefik.http.routers.slouchcat.entrypoints=websecure
      - traefik.http.routers.slouchcat.tls.certresolver=letsencrypt
      - traefik.http.services.slouchcat.loadbalancer.server.port=8096
      - traefik.http.services.slouchcat.loadbalancer.responseforwarding.flushinterval=-1ms
```

Als Datei (dynamische Konfiguration) gleichwertig:

```yaml
http:
  routers:
    slouchcat:
      rule: Host(`media.example.org`)
      entryPoints: [websecure]
      tls: { certResolver: letsencrypt }
      service: slouchcat
  services:
    slouchcat:
      loadBalancer:
        servers:
          - url: http://slouchcat:8096
        responseForwarding:
          flushInterval: -1ms
```

Traefik puffert Antworten nicht, solange keine `buffering`-Middleware gesetzt ist. Am Einstiegspunkt
`respondingTimeouts.writeTimeout` auf `0` lassen (Standard), sonst bricht Traefik lange Streams ab. In der
`.env` des Slouchcat-Stacks `SLOUCHCAT_TRUSTED_PROXIES` auf das Docker-Netz von Traefik setzen (`private`
genügt dort).

### Externer Caddy

Läuft Caddy auf einem anderen Rechner oder ausserhalb von Compose:

```
media.example.org {
	reverse_proxy 192.168.1.50:8096 {
		flush_interval -1
	}
}
```

Caddy setzt `X-Forwarded-For` und `X-Forwarded-Proto` selbst und hat standardmässig weder Körpergrenze
noch Lese-Timeout. Auf dem Slouchcat-Host `SLOUCHCAT_TRUSTED_PROXIES` auf die Adresse dieses Caddy setzen
(z. B. `192.168.1.10/32` oder `private`).

### Fernsehen: «Nur im Heimnetz» und fremde Proxys

Der Schalter «Nur im Heimnetz» einer Quelle (Konzept 31, Abschnitt 8.6; ab Werk an bei Multicast,
sonst aus) entscheidet nach der Adresse des Geräts. Der Server bestimmt sie wie bei der Anmeldung: der
Absender, oder hinter einem Proxy aus `SLOUCHCAT_TRUSTED_PROXIES` der letzte Eintrag in
`X-Forwarded-For`, der nicht selbst ein eingetragener Proxy ist. Im Heimnetz ist, wer in den Netzen
des Heimnetzes aus den Einstellungen von Fernsehen liegt (ohne Eintrag: `10.0.0.0/8`, `172.16.0.0/12`,
`192.168.0.0/16`, `169.254.0.0/16`, `fc00::/7`, `fe80::/10`; ein Eintrag ersetzt diese Liste) oder in
einem globalen IPv6-Präfix, das der Multicast-Begleiter meldet. Ausser Haus gibt es die Sender dieser
Quellen nicht (Liste ohne sie, Abruf 404).

- **Ohne eigene Liste: Loopback und die Netze des Servers zählen nicht.** Ohne Eintrag in den
  Einstellungen gilt ein Gerät auf Loopback (`127.0.0.0/8`, `::1`) oder in einem Netz der eigenen
  Schnittstellen des Servers (etwa dem Docker-Netz `172.18.0.0/16`) als ausser Haus. Dort sieht der
  Server oft nicht das Gerät, sondern ein Gateway, das jeden Client weiterreicht: docker-proxy bei
  IPv6-Clients an einem Docker-Netz ohne IPv6, rootless Docker, Podman und Docker Desktop. Wer «Nur im
  Heimnetz» nutzt und den Server so betreibt oder im Netz des Hosts (`network_mode: host`) laufen lässt,
  trägt die Netze seines Heimnetzes in den Einstellungen von Fernsehen ein (z. B. `192.168.1.0/24`);
  dann entscheidet allein diese Liste. Ein eingetragener Proxy im Docker-Netz ist davon nicht betroffen:
  Hinter ihm zählt die Adresse aus `X-Forwarded-For`.

- **Ein Proxy, der nicht eingetragen ist:** Trägt eine Anfrage `X-Forwarded-For` oder `Forwarded`
  und kommt nicht von einer Adresse aus `SLOUCHCAT_TRUSTED_PROXIES`, gilt das Gerät als ausser Haus.
  Die Übersicht von Fernsehen meldet dann das Problem `untrusted_proxy`, bis eine Stunde nach der
  letzten solchen Anfrage, ohne Adresse und ohne Kopfzeile. Die Verwaltung zeigt es als «Anfragen
  über einen nicht eingetragenen Proxy».
- **Ein eingetragener Proxy ohne Angabe des Geräts:** Ein Proxy aus `SLOUCHCAT_TRUSTED_PROXIES` muss
  `X-Forwarded-For` setzen. Fehlt die Kopfzeile, kennt der Server das Gerät nicht (seine eigene
  Adresse sagt nichts darüber, `Forwarded` allein liest der Server nicht), und jedes Gerät dahinter
  gilt als ausser Haus. Die Übersicht meldet dann das Problem `proxy_names_no_device`, ebenso bis eine
  Stunde nach der letzten solchen Anfrage und ohne Adresse und Kopfzeile; die Verwaltung zeigt es als
  «Anfragen von einem eingetragenen Proxy ohne Angabe des Geräts». Die zweite Ursache ist eine zu
  weite Liste: Mit `SLOUCHCAT_TRUSTED_PROXIES=private` ist jedes Gerät des Heimnetzes ein
  eingetragener Proxy, und wer direkt auf den Port des Servers geht, schickt kein `X-Forwarded-For`
  und gilt als ausser Haus. Wer «Nur im Heimnetz» nutzt und Geräte direkt auf den Port lässt, trägt
  deshalb die genaue Adresse des Proxys ein (z. B. `192.168.1.10/32`), nicht `private`.
- **Cloudflare und ähnliche Dienste** (Risiko R-10 des Konzepts): Mit dem Proxy von Cloudflare (orange
  Wolke) geht jeder Fernsehstrom durch Cloudflare, und die Bedingungen der Tarife ohne Enterprise
  schliessen Video über das normale CDN aus. Die Entscheidung liegt beim Betreiber. Slouchcat baut kein
  VPN und ändert kein Netz. Wege ausserhalb von Slouchcat: ein Name ohne zwischengeschalteten Proxy
  («DNS only») oder ein eigener Tunnel.
- **Zu Hause über den öffentlichen Namen:** Kommen die Geräte zu Hause über einen fremden Proxy, sieht
  der Server die öffentliche Adresse des Anschlusses, und sie gelten als ausser Haus. Ein lokaler
  Namenseintrag im DNS des Heimnetzes (der öffentliche Name zeigt auf die LAN-Adresse des eigenen
  Reverse Proxys) behebt das und hält ihren Strom vom fremden Dienst fern; mit Unbound etwa
  `local-data: "media.example.org. IN A 192.168.1.10"`.

### Prüfen

```bash
curl -sS -D - https://media.example.org/api/v1/auth/session          # 401, Set-Cookie mit "Secure"
# Der Datenstrom prüft das Stream-Token (?st=), nicht das Cookie: Token und URL kommen aus startPlayback.
STREAM=$(curl -sS -b cookie.txt -H 'X-Requested-With: Slouchcat' -H 'Content-Type: application/json' \
  -X POST -d '{}' https://media.example.org/api/v1/items/<id>/play | jq -r .streamUrl)
curl -sS -D - -o /dev/null -H 'Range: bytes=0-99' "https://media.example.org$STREAM"   # 206 und Content-Range
```

(`cookie.txt` stammt aus einer Anmeldung mit `curl -c cookie.txt`, danach `selectProfile`, falls das Konto
mehrere Profile hat; bei HLS-Titeln ist `streamUrl` eine Playlist statt des Direktstroms.)

Das Cookie `slouchcat_session` muss das Attribut `Secure` tragen; fehlt es, kommt `X-Forwarded-Proto` nicht
an. Im Server-Log steht bei Anmeldungen die Adresse des Clients; steht dort die Adresse des Proxys, fehlt
`SLOUCHCAT_TRUSTED_PROXIES` oder `X-Forwarded-For`.

## GPU-Overrides

```bash
docker compose -f compose.yaml -f compose.nvidia.yaml up -d   # NVIDIA
docker compose -f compose.yaml -f compose.intel.yaml up -d    # Intel QSV/VAAPI
docker compose -f compose.yaml -f compose.amd.yaml up -d      # AMD VAAPI (best effort)
task deploy:up COMPOSE="docker compose -f compose.yaml -f compose.intel.yaml"
task deploy:config                                            # alle Kombinationen prüfen
```

- **NVIDIA:** braucht das NVIDIA Container Toolkit auf dem Host. Der Override reserviert eine GPU mit
  den Fähigkeiten `gpu, compute, video, utility`. Docker setzt `NVIDIA_DRIVER_CAPABILITIES` aus dieser
  Liste und überschreibt damit den Image-Standard; mit nur `[gpu, video]` (Auszug in Plan 3.7) fehlten
  `compute` für CUDA-Filter (`scale_cuda`, `tonemap_cuda`) und `utility` für `nvidia-smi`.
- **Intel und AMD:** reichen `/dev/dri` durch und fügen die Host-Gruppe `render` hinzu. `group_add`
  braucht die **numerische** GID: Docker löst Gruppennamen im Container auf, und das Image kennt keine
  Gruppe `render`, ein Name führt zum Startfehler. GID ermitteln und in `.env` eintragen:

  ```bash
  getent group render | cut -d: -f3     # z. B. 992 → RENDER_GID=992
  ```

  Ohne `RENDER_GID` bricht Compose mit einer Meldung ab, statt ohne GPU-Zugriff zu starten.

## Messung (DoD M0)

```bash
task deploy:build
task deploy:healthy-time
```

`scripts/measure-healthy.sh` startet einen Wegwerf-Container aus `slouchcat:dev` mit temporärem
`/config` und `/cache`, fragt alle 100 ms `docker inspect --format '{{.State.Health.Status}}'` ab, gibt
die Sekunden bis `healthy` aus und schlägt fehl, wenn das länger als 5 s dauert. Nach 3 s Leerlauf
folgen `VmRSS` von PID 1 und `docker stats --no-stream`; liegt das RSS über der Schranke (seit dem
23. Oktober 2026 80 MB, Begründung im Kopf des Skripts und in `docs/perf/M9.md` Abschnitt 5), schlägt
das Skript ebenfalls fehl. Grenzwerte über `MAX_HEALTHY_SECONDS`, `MAX_RSS_MB`, `IDLE_SECONDS`.

## Lizenzen im Image

`/licenses/LICENSE` (Slouchcat, AGPL-3.0), `/licenses/FFMPEG-NOTICE.md` (GPL-Hinweis, Quelle
<https://github.com/jellyfin/jellyfin-ffmpeg>, schriftliches Quellcode-Angebot), `/licenses/FFMPEG-VERSION`
(genaue Paketversion) und, falls das Paket sie mitliefert, `/licenses/FFMPEG-COPYRIGHT`.

## Verifikation trixie (M0, 18. Oktober 2026)

Offener Folgepunkt aus ADR 0001: Gibt es jellyfin-ffmpeg für `debian:trixie-slim`?

| Prüfung | Ergebnis |
|---|---|
| `debian:trixie-slim`, `node:24-trixie-slim` auf Docker Hub | vorhanden |
| `golang:1.27-trixie` auf Docker Hub | vorhanden (aktualisiert 13.10.2026; amd64 und arm64) |
| Jellyfin-Repository `https://repo.jellyfin.org/debian`, Suite `trixie` | vorhanden, Architekturen `amd64 arm64` |
| `jellyfin-ffmpeg7` für trixie amd64 | neueste Version `7.1.4-3-trixie` (`jellyfin-ffmpeg7_7.1.4-3-trixie_amd64.deb`, 46 MB), auch unter `files/ffmpeg/debian/latest-7.x/amd64/` |
| `jellyfin-ffmpeg7` für trixie arm64 | `7.1.4-3-trixie` vorhanden |
| `jellyfin-ffmpeg8` für trixie | `8.1.3-1-trixie` vorhanden (das offizielle Jellyfin-Image nutzt inzwischen 8) |
| Quellcode-Tag `v7.1.4-3` auf GitHub | vorhanden |

Ergebnis: **trixie ist für amd64 und arm64 gedeckt, kein Rückfall auf `bookworm-slim` nötig.** Das Image
pinnt `jellyfin-ffmpeg7=7.1.4-3-trixie`; der Wechsel auf `jellyfin-ffmpeg8` ist ein Build-Argument und
wird mit der HDR-Pipeline in M1b entschieden.

Image-Build auf dem Entwicklungsrechner (Docker 29.9.1, buildx 0.38): `task deploy:build` erfolgreich,
`slouchcat:dev` 128 MB komprimiert (507 MB entpackt, davon jellyfin-ffmpeg rund 210 MB). Im Image:
`ffmpeg version 7.1.4-Jellyfin`, Encoder `h264_nvenc`, `h264_qsv`, `h264_vaapi` vorhanden, VA-Treiber
`iHD`, `i965`, `radeonsi` unter `/usr/lib/jellyfin-ffmpeg/lib/dri`.

`task deploy:healthy-time`, drei Läufe: `healthy` nach 1.17 bis 1.20 s (Grenze 5 s), Leerlauf-RSS
13.5 bis 14.1 MB (Grenze 60 MB). `docker compose up` mit `compose.yaml`: Container `healthy`,
`GET /api/v1/healthz` und `/` liefern 200, `ffprobe` liest `/media` (read-only).
