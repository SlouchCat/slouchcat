# 11 Sicherheit und Rechte

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: V-19, LTV-003, LTV-010, LTV-011, LTV-013, F-7, F-8;
`04-architektur.md` Abschnitt 6. Fassung 2 arbeitet die unabhängige Sicherheitsprüfung ein
(`anhang/pruefung-2-sicherheit.md`: 2 hoch, 12 mittel, 9 niedrig). Hinter jeder geänderten Massnahme steht
die Nummer des Befunds.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-15 (neue Massnahme S-54, eigener Name ohne Proxy), K-16 bis K-19 (S-51), K-24
(S-61, eigener Bau des WASM-Decoders). «Festlegung des Koordinators (Fassung 3)» steht in `02` Abschnitt 4.4.

## 1. Was zu schützen ist

| Gut | Gefahr |
|---|---|
| Zugangsdaten der Anbieter (Xtream, Adressen mit Benutzer und Passwort oder Token) | Abfluss über Logs, API, Diagnose, Fehlertexte, Weiterleitungen, Direktweg |
| Der Server als Netzteilnehmer im Heimnetz | SSRF: eine importierte Liste lässt den Server Adressen im Heimnetz abrufen |
| Die Geräte als Netzteilnehmer | eine durchgereichte HLS-Liste lässt das Gerät fremde Adressen abrufen |
| Der Ursprung von Slouchcat im Browser | fremde Bytes (HLS-Segmente, Logos), die der Browser als Seite deutet |
| Der Strom | Abruf ohne Anmeldung; Server als offener Proxy für beliebige Adressen |
| Plätze beim Anbieter | Überschreiten des Limits, Sperre des Zugangs; auch durch test und dev mit kopierten Zugängen |
| Der Server selbst | bösartige Listen, Programmdaten und HLS: Grösse, Entpacken, Parser |
| Kinderprofile | Zugriff auf Sender, die die Verwaltung nicht erlaubt hat; Umgehen der Schauzeit |
| Die Installation | das Host-Netz hebt Schutz auf, den die Compose-Dateien heute geben |

## 2. Massnahmen

### 2.1 Zugangsdaten

| Nr. | Massnahme |
|---|---|
| S-01 | Adressen und Kopfzeilen von Quellen stehen nur verschlüsselt in der Datenbank (`secrets`, AES-GCM). Das gilt für die ganze Adresse, nicht nur für erkannte Passwörter: Viele Anbieter tragen das Geheimnis im Pfad. Auch die Adresse eines Logos liegt verschlüsselt (`logo_url_enc`), weil Anbieter dort Token führen (M-6). |
| S-02 | Die API der Verwaltung gibt Adressen nie im Klartext zurück. Sie zeigt Schema, Host und einen gekürzten Pfad; Benutzer, Passwort und Abfrageteil sind ersetzt. Ändern heisst neu eingeben. Das gilt auch für den Entwurf des Assistenten (L-3). |
| S-03 | Logs nur über `slog` mit dem Redaction-Handler. Der Handler maskiert zusätzlich in **Werten**, gleich unter welchem Schlüssel: die Abfrageteile `username`, `password`, `user`, `pass`, `pwd`, `u`, `p`; den Benutzerteil jeder Adresse (`user:pass@`); die Pfadteile nach `/live/`, `/movie/`, `/series/` und `/timeshift/` bis vor das letzte Segment (Xtream). Neue Schlüsselnamen nach Regel 10 in Liste und Test: `locator`, `sourceurl`, `streamurl`, `epgurl`, `playlisturl`, `segmenturl`, `keyurl`, `manifesturl`, `logourl`, `headers`, `sourceheaders`, `setcookie`, `cookie`, `xtreamuser`, `username`. Fehler von `net/http` enthalten die Adresse; sie werden vor dem Loggen auf Host und Fehlerart gekürzt. Test: Eine Xtream-Adresse wird unter dem neutralen Namen `target` und als Fehlertext geloggt; das Passwort steht nicht im Log (M-6). |
| S-04 | Inhalte von Quellen kommen nie ins Log: keine Zeile einer M3U, kein Antwortkörper, keine Kopfzeile. Die Ursache eines Ereignisses ist ein fester Wert (`timeout`, `http_status`, `refused`, `tls`, `no_keyframe`, `not_ts`) mit Zahl, nie ein Text der Quelle (L-6). |
| S-05 | Die Diagnose zeigt Quellen mit ihrem Namen in Slouchcat, nie mit ihrer Adresse. |
| S-06 | Direktweg: `GET …/direct` antwortet nur über TLS, nur den Apps (F-8) und nur Profilen ohne Altersgrenze; sonst 404, und die App nimmt den Server. Gesperrt für Multicast, für Quellen mit Limit und für alle Xtream-Quellen: Deren Zugangsdaten öffnen den ganzen Zugang ausserhalb von Slouchcat und am Platzzähler vorbei. Beim Einschalten bestätigt die Verwaltung: Adresse und Zugangsdaten gehen an die Apps; Ausschalten widerruft nichts, die Zugangsdaten müssen dann beim Anbieter gewechselt werden. Die Antwort trägt `Cache-Control: no-store`. Die Apps loggen die Adresse nicht (M-9). |

### 2.2 Netzschutz

| Nr. | Massnahme |
|---|---|
| S-10 | Jede Verbindung von `internal/live` nach aussen läuft über einen Wähler mit `netguard` (`live/guard`). Geprüft wird die aufgelöste Adresse beim Verbinden, nicht der Name (Schutz vor DNS-Rebinding), und bei jeder Weiterleitung erneut. Alle Abrufe nutzen dasselbe `CheckRedirect`: höchstens fünf Sprünge; `Referer` wird entfernt; eigene Kopfzeilen gehen nur an denselben Host; eine Herabstufung von HTTPS auf HTTP wird abgewiesen; jedes neue Ziel wird auch gegen die Freigabe der Quelle geprüft. Test: Weiterleitung auf einen zweiten Testserver, der weder Zugangsdaten noch `Referer` noch eigene Kopfzeilen sieht (M-5). |
| S-11 | Ab Werk abgewiesen: Loopback, Link-Local, private Netze, CGNAT, Multicast, der Metadatendienst `169.254.169.254`, dazu alle Adressen der eigenen Netzwerkkarten und für IPv6 die Präfixe der eigenen Karten (beim Start und alle 5 Minuten neu gelesen). Im Host-Netz deckt das das Heimnetz auch für IPv6. Eine bestätigte Freigabe nach S-12 kann eine einzelne Adresse im Heimnetz erlauben, auch eine eigene Adresse des Hosts (Empfänger-Software auf demselben Rechner); Loopback bleibt immer abgewiesen. Restrisiko: Heimnetze mit weiteren IPv6-Präfixen, die der Server nicht sieht (M-4). |
| S-12 | Erlaubt wird ein Ziel im Heimnetz nur über `live_allowed_targets`, an eine Quelle gebunden, von einem Administrator im Assistenten bestätigt. Eine Zeile nennt Protokoll, Netz und Port. **Multicast:** Präfixe von höchstens `/24` aus `224.0.0.0/4` ohne `224.0.0.0/24`, je mit einem Port oder einer Liste von Ports. **HTTP im Heimnetz:** nur eine einzelne Adresse mit einem einzelnen Port je Zeile, nie ein Netz, nie ein Bereich. Der Assistent zeigt genau diese Zeilen, nicht eine Zusammenfassung. Eine spätere Aktualisierung der Liste kann nichts ausweiten; neue Ziele ausserhalb brauchen eine neue Bestätigung (M-3). |
| S-13 | Eine Freigabe gilt nur für Abrufe im Namen ihrer Quelle und nur für ihr Protokoll. Jede Quelle hat ihren eigenen Wähler und ihren eigenen Vorrat an Verbindungen; keine Verbindung einer Quelle wird für eine andere wiederverwendet (M-3). |
| S-14 | Programmquellen und Logos gehen denselben Weg. Ein Logo im Heimnetz wird nicht geholt, ausser sein Ziel ist für diese Quelle freigegeben. |
| S-15 | Vor der Bestätigung gilt im Entwurf des Assistenten nur der Wähler ohne Freigaben. Einzige Ausnahme ist die eine Adresse, die der Administrator selbst eingegeben hat, ohne Weiterleitung ins Heimnetz. Einträge, Programmquellen und Logos **aus dem Inhalt** der Liste, die ins Heimnetz zeigen, ruft der Server vor der Bestätigung nicht ab und tritt ihren Gruppen nicht bei; die Prüfung zeigt sie als «wartet auf Bestätigung» (M-2; Ablauf in `09` Abschnitt 2.1). |
| S-16 | Durchgereichte HLS-Listen werden nicht umgeschrieben, sondern aus dem gelesenen Modell **neu geschrieben**. Ausgegeben werden nur die Tags einer festen Liste: `EXTM3U`, `EXT-X-VERSION`, `EXT-X-TARGETDURATION`, `EXT-X-MEDIA-SEQUENCE`, `EXT-X-DISCONTINUITY-SEQUENCE`, `EXTINF`, `EXT-X-DISCONTINUITY`, `EXT-X-PROGRAM-DATE-TIME`, `EXT-X-KEY` mit `METHOD=AES-128` oder `NONE`, `EXT-X-MAP`, `EXT-X-MEDIA`, `EXT-X-STREAM-INF`, `EXT-X-INDEPENDENT-SEGMENTS`. Jede Adresse darin ist eine Kennung des Servers. Unbekannte Tags mit Adresse und `EXT-X-DEFINE` werden verworfen; enthält die Ausgabe trotzdem `://`, antwortet der Server 502. Adressen der Quelle werden gegen die Adresse nach der Weiterleitung aufgelöst und einzeln vom Wähler geprüft. Schlüssel haben genau 16 Byte, sonst gilt die Quelle als gestört. Test: eine Liste mit jedem bekannten Tag mit `URI=` und mit `EXT-X-DEFINE`; die Ausgabe enthält keine fremde Adresse (H-2). |
| S-17 | Alle Antworten von Live-TV tragen feste Medientypen, nie den Typ der Quelle: `video/mp2t`, `application/vnd.apple.mpegurl`, `video/mp4`, `application/octet-stream` für Schlüssel, der geprüfte Bildtyp für Logos. Dazu `X-Content-Type-Options: nosniff`, `Cross-Origin-Resource-Policy: same-origin` und für Strom, HLS und Schlüssel `Content-Security-Policy: sandbox; default-src 'none'` und `Cache-Control: no-store`, wie es `playback/enclosure.go` heute tut. Logos tragen `Cache-Control: private`, nie `public` (H-2, L-1). |
| S-18 | Kopfzeilen aus Listen: Übernommen werden nur `User-Agent`, `Referer` und `Origin`. `Host`, `Cookie`, `Authorization`, `X-Forwarded-*` und alle anderen setzt nur die Verwaltung von Hand unter «Erweitert» (L-5). |
| S-19 | Multicast mit bekanntem Absender nutzt den Beitritt mit Absender. Sonst nimmt der Empfänger einer Gruppe nur Pakete des ersten gesehenen Absenders an und zählt fremde als Fehler (M-12). |

### 2.3 Zugriff auf den Strom

| Nr. | Massnahme |
|---|---|
| S-20 | Der Strom verlangt eine gültige Sitzung mit gewähltem Profil (`scoped`). Kein Geheimnis in der Adresse. |
| S-21 | Der Server entscheidet (Regel 12): Live-TV für das Profil ein, Sender in erlaubter Gruppe. Nicht erlaubt heisst 404, nie 403. 404 wird vor `409 live_source_full` und `409 live_unplayable` geprüft; `list=` gilt nur für erlaubte Gruppen, und ein Warmwunsch für einen nicht erlaubten Sender antwortet 404 (L-2). Das Gerät blendet nur aus, was der Server nicht liefert. |
| S-22 | Das Gerät nennt nur Kennungen von Sendern. Es gibt keine Operation, die eine Adresse vom Gerät annimmt, ausser im Assistenten der Verwaltung. |
| S-23 | Der Browser holt den Strom mit seinem Cookie über `fetch`. Die Antwort trägt keine CORS-Freigabe. Weil der Abruf Empfänger startet und Plätze belegt, verlangen Strom, HLS und `warm` bei Cookie-Sitzungen den Kopf, den die bestehende API für schreibende Aufrufe verlangt (CSRF-Schutz), oder `Sec-Fetch-Site: same-origin`. Eine fremde Seite kann so keinen Strom auslösen (L-1). |
| S-24 | Der Server prüft laufende Ströme jede Minute gegen Sitzung, Recht und Schauzeit und schliesst sie über den Kontext des Abrufs. Jeder Schreibvorgang an einen Zuschauer hat eine Frist von 10 s (`http.ResponseController.SetWriteDeadline`); eine abgelaufene Frist schliesst die Verbindung. Ein Gerät, das nicht mehr liest, hält so weder Goroutine noch Platz (M-10). |
| S-25 | **Schauzeit (K-5):** Das Produkt kennt ein tägliches Schauzeit-Limit je Profil, keine erlaubte Tageszeit. Live-Minuten zählen auf dieses Limit. Der Server schreibt den Verbrauch im Takt der Prüfung aus S-24, nicht im Abruf. Ist das Limit erreicht, schliesst er den Strom; neue Abrufe bekommen die bestehende Antwort `403 watch_limit_reached` (M-8; berichtigt den Wortlaut von LTV-013; B-4, bestätigt mit LTV-023). |
| S-26 | Kein Profil sieht, was andere schauen. Es gibt keine Operation «laufende Sender». Die Liste zum Mitschauen steht nur im Körper von `409 live_source_full` und enthält nur Sender dieses Zugangs aus den erlaubten Gruppen des Profils. Ob ein Sender warm war, steht nicht im Kopf der Antwort; der Server merkt es selbst zur Zeitmarke (M-11). |

### 2.4 Grenzen

| Nr. | Massnahme |
|---|---|
| S-30 | Je Gerätesitzung höchstens zwei Ströme gleichzeitig (der laufende und der neue beim Wechsel) und fünf Warmwünsche. |
| S-31 | `POST /live/warm` und `POST /live/timing` sind je Sitzung begrenzt (`ratelimit`). `timing` nimmt nur Zahlen und Kennungen an, höchstens 1 KiB (L-6). |
| S-32 | Obergrenzen des Servers für warme und empfangene Sender (`04` Abschnitt 9). |
| S-33 | Der Platzzähler ist die einzige Stelle, die Verbindungen zu einem Zugang öffnet; auch Prüfung und Assistent gehen durch ihn. Ob Abrufe von `player_api.php` und `xmltv.php` beim Anbieter als Verbindung zählen, klärt Stufe 0; bis dahin laufen sie nacheinander und nie gleichzeitig mit der Stichprobe. |
| S-34 | Assistent: höchstens drei Entwürfe gleichzeitig, jeder verfällt nach 30 Minuten. Ein Entwurf gehört der Sitzung, die ihn anlegt; seine Kennung ist zufällig (128 Bit). Passwörter aus dem Assistenten liegen nie im Speicher des Browsers (`localStorage`, `sessionStorage`). Nur das Hochladen einer M3U- oder XMLTV-Datei hebt die Körpergrenze der API an (50 und 100 MB), gestreamt in eine Zwischendatei (L-3). |
| S-35 | Restrisiko: Es gibt keine Grenze je Konto. Ein Konto kann über mehrere Geräte alle Plätze eines Zugangs halten, und kein Zuschauer verliert seinen Sender (LTV-008, LTV-013). Die Diagnose zeigt je Zugang, welche Geräte Plätze halten; «Schaust du noch?» (F-4) gibt vergessene Plätze frei (L-8). |

### 2.5 Fremde Daten lesen

| Nr. | Massnahme |
|---|---|
| S-40 | M3U: höchstens 50 MB und 200 000 Einträge, Zeilen höchstens 16 KiB. Lesen als Strom, kein ganzes Laden in den Speicher. |
| S-41 | XMLTV: höchstens 100 MB gepackt und 1 GB entpackt; der Entpacker bricht an der Grenze ab. `encoding/xml` löst keine externen Entitäten auf; Namen und Texte sind in der Länge begrenzt. Die Zwischendatei liegt im Zwischenspeicher des Servers und wird nach dem Abruf gelöscht (L-9). |
| S-42 | Antworten der Xtream-Schnittstelle: höchstens 50 MB, mit `json.Decoder` Eintrag für Eintrag gelesen, nicht als Ganzes; Zahlen kommen dort als Text und werden streng gelesen (L-9). |
| S-43 | Logos: höchstens 2 MB und 4096 mal 4096 Bildpunkte (Mass vor dem Dekodieren geprüft), nur PNG, JPEG, GIF und WebP. Der Server dekodiert und verkleinert sie in Go, ohne FFmpeg, und speichert sie unter eigener Kennung (L-4). |
| S-44 | TS-Leser: feste Paketgrösse, alle Längenfelder gegen das Paket geprüft, kein Speicher nach Angaben aus dem Strom. Fuzz-Tests für `live/ts`, `live/m3u`, den XMLTV-Leser, den RTP-Kopf, den HLS-Leser der Kette und `live/hlspass` (Liste lesen und schreiben) (M-1). |
| S-45 | Texte aus Listen und Programmdaten (Sendernamen, Titel) sind Daten. Web und Apps geben sie als Text aus, nie als HTML. |
| S-46 | HLS: Liste höchstens 1 MiB und 10 000 Zeilen; eine Stufe Hauptliste, dann Medienliste, keine weitere; höchstens 32 Varianten; `EXT-X-TARGETDURATION` 1 bis 30 s, sonst gilt die Quelle als gestört; ein Segment höchstens 32 MiB, Abbruch beim Lesen; gehaltene Segmente je Sender zusammen höchstens 64 MiB, und sie zählen zur Obergrenze der Ringe (M-1). |

### 2.6 Decoder im Gerät

Der Ton kommt unverändert vom Anbieter und läuft in den Apps durch einen Decoder in C, im Browser durch
einen Decoder in WASM. Herkunft und Pflege sind deshalb Sicherheitsanforderungen (M-12).

| Nr. | Massnahme |
|---|---|
| S-60 | FFmpeg-Tondecoder der Apps: gebaut mit `--disable-everything` und nur den Decodern für AC-3, E-AC-3 und MPEG-Audio (genaue Liste aus Stufe 0); keine Demuxer, kein Netz. Übersetzt mit `-fstack-protector-strong`, `-D_FORTIFY_SOURCE=2` und als PIE. Fassung und SHA-256 der Quelle im Repo. Sicherheitsmeldungen zu den eingeschalteten Decodern werden beobachtet; eine Korrektur erscheint innert 14 Tagen in einer App-Fassung. |
| S-61 | WASM-Tondecoder: Fassung und SHA-256 im Repo, Bau in der CI aus der Quelle, kein Laden von fremden Hosts, kein `eval` im Klebecode. Die nötige Ergänzung der CSP (`'wasm-unsafe-eval'`) gilt nur für den Worker. Der Decoder ist ein eigener Bau `avdec.wasm` aus FFmpeg (nur LGPL 2.1 oder später, nur MP2, AC-3 und E-AC-3), als eigene, austauschbare Datei; fertige Pakete, die ihr WASM in den JavaScript-Code einbetten, dienen nur der Messung (Befund K-24 aus Stufe 0, `06` Abschnitt 3.1). |

### 2.7 Testbetrieb und Betrieb

| Nr. | Massnahme |
|---|---|
| S-50 | Testbetrieb (Regel 13): test und dev tragen nach dem Auffrischen dieselben Zugänge wie produktiv, aber einen eigenen Platzzähler. Ein Empfang dort belegt beim Anbieter Plätze, die zuhause fehlen. Im Testbetrieb sind deshalb Empfänger für Quellen mit Zugangsdaten oder Limit gesperrt (`model.ErrSandbox`; Zuschauer bekommen 409 `sandbox`), ebenso Warmhalten, Stichprobe und Testbild für diese Quellen. Erlaubt bleiben Quellen ohne Zugangsdaten und Multicast. Abruf von Listen und Programmdaten ist «liest nur». In `sandboxguard/sites.txt`: Empfänger «gesperrt» mit `TestSandboxLiveLimitedSourceBlocked`, Listen und Programm «liest nur». Für die Vorführung einer Stufe auf dev und für Marcos Abnahme eines Kandidaten auf test öffnet nur ein Schalter der Umgebung (`SLOUCHCAT_SANDBOX_LIVE=receive`) den Empfang; wer ihn setzt, weiss, dass diese Instanz dann Plätze des Zugangs belegt. Er steht nie in der Datenbank (M-7; B-5, bestätigt mit LTV-023). |
| S-51 | Host-Netz (LTV-010): Im Host-Netz gilt `ports` der Compose-Datei nicht; ohne Gegenmassnahme hörte der Server auf jeder Karte, auch im IPTV-VLAN, und `compose.https-only.yaml` wirkte nicht mehr. Deshalb: Der Zusatz `compose.hostnet.yaml` setzt `SLOUCHCAT_LISTEN` auf eine Adresse statt `:8096`: mit HTTPS-Profil `127.0.0.1:8096`, und Caddy läuft im selben Zusatz ebenfalls im Host-Netz mit `reverse_proxy 127.0.0.1:8096`; ohne HTTPS-Profil die Adresse der Heimnetz-Karte. Der Updater bleibt in seinem eigenen Netz: Er veröffentlicht seinen Port nur auf `127.0.0.1`, und der Server erreicht ihn über `SLOUCHCAT_UPDATER_URL` (`07` Abschnitt 6.1). Der Server startet nicht, wenn `SLOUCHCAT_HOST_NETWORK=on` und `SLOUCHCAT_TRUSTED_PROXIES` gesetzt sind und die Adresse in `SLOUCHCAT_LISTEN` keine Loopback-Adresse ist; er bricht mit einer klaren Meldung ab. Der Assistent zeigt vor dem Einschalten die Karten, auf denen Slouchcat danach erreichbar ist, und warnt bei einer Karte ohne Standard-Route ins Heimnetz. Test in Stufe 1: Mit Host-Netz und HTTPS-Profil antwortet Port 8096 auf der Heimnetz-Adresse nicht (H-1). Seit Fassung 3 (Befunde K-16 bis K-19 aus Stufe 0, `07` Abschnitt 6.1): Der Host-Netz-Zusatz steht in `COMPOSE_FILE` nach dem Updater-Zusatz, sonst zeigt `SLOUCHCAT_UPDATER_URL` auf einen Namen, den der Server im Host-Netz nicht auflöst. Das Ziel von Caddy steht als Platzhalter in der offiziellen `Caddyfile`, und die `Caddyfile` steht im Manifest des Updaters. Im Zusatz gilt für Caddy `admin off`, und `default_bind` nennt die Heimnetz-Adresse: Sonst läge die Admin-Schnittstelle ohne Anmeldung auf dem Loopback des Hosts, und Caddy hörte auch im IPTV-VLAN. «Hört nie im IPTV-VLAN» gilt damit für Server und Caddy. Der Updater auf `127.0.0.1` ist für jeden Prozess des Hosts erreichbar; geschützt ist er nur durch sein Token (Datei mit Rechten 0600). Das gehört zur Begründung dieser Massnahme: Die Grenze ist der Host, nicht das Netz. Test in Stufe 1 dazu: Die Admin-Schnittstelle von Caddy antwortet nicht. |
| S-52 | Kein VPN in Slouchcat (LTV-011): Slouchcat kann nicht erkennen, ob ein VPN des Betreibers steht. Die Verwaltung liest das als Hinweis bei jeder Quelle unter «Erweitert». |
| S-53 | Pause im Gerät: Abmelden und Profilwechsel löschen den Pausenspeicher (`live/` in OPFS, `cacheDir/live`), wie Senderwechsel und Schliessen (L-7). |
| S-54 | Zugriff von unterwegs (LTV-024 Punkt 4, Befund K-15 aus Stufe 0, `07` Abschnitt 7): Live-TV läuft von unterwegs über einen eigenen Namen ohne den Proxy eines Inhaltsverteilers, weil dessen Bedingungen Videoverkehr nicht erlauben. Die öffentliche Adresse des Anschlusses wird damit für jeden sichtbar, der den Namen auflöst; Anleitung und Assistent sagen das, bevor der Name eingerichtet wird. Der Name hat ein eigenes Zertifikat. Im Heimnetz braucht er ohne NAT-Loopback einen Eintrag im eigenen DNS. Die übrigen Massnahmen (Anmeldung, Bremse gegen Anmeldeversuche, Grenzen in 2.4) gelten unverändert; der Name öffnet keinen zusätzlichen Weg am Server vorbei. |

## 3. Rechte

| Wer | Darf |
|---|---|
| Administrator | Live-TV ein- und ausschalten, Quellen, Sender, Programm, Rechte, Diagnose |
| Profil mit Live-TV | Senderliste seiner erlaubten Gruppen sehen, schauen, pausieren, Favoriten, Raster |
| Profil ohne Live-TV | nichts; der Bereich erscheint nicht, jede Operation antwortet 404 |
| Konto ohne gewähltes Profil | nichts |

- Neue Profile ohne Altersgrenze: Live-TV ein, alle Gruppen. Profile mit Altersgrenze: aus, bis die
  Verwaltung es einschaltet (LTV-013).
- Das tägliche Schauzeit-Limit des Profils gilt und zählt Live-Minuten (S-25). Die Grenze für gleichzeitige
  Streams gilt nicht.
- Favoriten und zuletzt gesehener Sender sind je Profil und für andere Profile unsichtbar. Die gewählte
  Tonspur merkt das Gerät.
- Wer bei vollem Zugang abgewiesen wird, sieht die laufenden Sender dieses Zugangs aus seinen erlaubten
  Gruppen, keine Namen von Zuschauern (S-26).
- Geteilte Zugänge: Slouchcat teilt einen Zugang nur unter den Profilen dieser Installation und nie über
  das Limit hinaus. Ob der Vertrag mit dem Anbieter mehrere Zuschauer erlaubt, verantwortet der Betreiber;
  der Assistent sagt das einmal beim Anlegen einer Quelle mit Zugangsdaten (Auftrag B 4.3).

## 4. Umgang mit den Befunden der Prüfung

Alle 23 Befunde sind eingearbeitet. Abweichungen vom Vorschlag der Prüfung:

| Befund | Umsetzung |
|---|---|
| M-7 | wie vorgeschlagen, dazu der Schalter der Umgebung für die Vorführung auf dev und die Abnahme auf test; ohne ihn liesse sich keine Stufe zeigen und kein Kandidat mit einem Zugang abnehmen |
| M-11 | `GET /live/running` und `X-Live-Warm` entfallen ganz |
| L-4 | Logos werden in Go verarbeitet; der Satz «FFmpeg kommt in Live-TV nicht vor» (LTV-017) bleibt wörtlich wahr |
| L-8 | F-4 bleibt, wie Marco es bestätigt hat (nur Quellen mit Limit); das Restrisiko steht in S-35 |

Offen für die Sicherheitsprüfung beim Bau: `govulncheck` und `pnpm audit` mit den neuen Abhängigkeiten am
Anfang von Stufe 1. HTTP/2 ohne TLS ist nicht vorgesehen; ohne TLS bleibt es bei HTTP/1.1 und
einer eigenen Verbindung je Abruf (`04` Abschnitt 3.3).
