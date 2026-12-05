# 10 Datenmodell und API

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: `02-entscheide.md`, `04-architektur.md`. Namen sind
Vorschläge für den Bau; verbindlich sind Inhalt und Zahl.

## 1. Grundsätze

- Sender sind keine Titel. Die Tabellen `live_*` haben ein eigenes sqlc-Paket `store/liveq`; nur Pakete unter
  `internal/live` importieren es (`depguard`). `internal/live` fragt `items`, `media_files` und `tracks` nie ab.
- Migrationen nach Vorlage, nur vorwärts, ab `00087`.
- Zugangsdaten und Adressen mit Zugangsdaten stehen nur verschlüsselt in der Datenbank (`secrets`).
- Was sich neu holen lässt (Programmdaten), liegt in einer eigenen Datei und nicht in der Sicherung.

Der alte Bau hatte 34 Tabellen und 121 Operationen. Dieses Modell hat 13 Tabellen und rund 40 Operationen.

## 2. Tabellen in der Hauptdatenbank

| Tabelle | Inhalt | Wichtige Spalten |
|---|---|---|
| `live_settings` | eine Zeile: Schalter und Obergrenzen | `enabled`, `max_warm` (12), `max_receiving` (32) |
| `live_sources` | eine Quelle | `kind` (`m3u_url`, `m3u_file`, `xtream`, `single`), `name`, `locator_enc`, `headers_enc`, `conn_limit`, `conn_limit_auto`, `direct`, `warm`, `iface`, `refreshed_at`, `last_error` |
| `live_entries` | ein Eintrag einer Quelle | `source_id`, `stable_key`, `name`, `group_name`, `tvg_id`, `logo_url`, `locator_enc`, `transport` (`udp`, `rtp`, `http_ts`, `hls_chain`, `hls_pass`), `formats` (JSON aus der Prüfung), `present`, `missing_runs` |
| `live_allowed_targets` | freigegebene Ziele im Heimnetz | `source_id`, `cidr`, `port_from`, `port_to`, `confirmed_at` |
| `live_groups` | Sendergruppe | `name`, `position` |
| `live_channels` | ein Sender der Senderliste | `number`, `name`, `logo_ref`, `group_id`, `enabled`, `direct_override`, `epg_ref`, `epg_match` (`id`, `name`, `manual`, `none`) |
| `live_channel_sources` | Quellen eines Senders in Reihenfolge | `channel_id`, `entry_id`, `rank` |
| `live_profile_access` | Recht je Profil | `profile_id`, `enabled` |
| `live_profile_groups` | erlaubte Gruppen je Profil; leer heisst alle | `profile_id`, `group_id` |
| `live_favorites` | Favoriten je Profil | `profile_id`, `channel_id`, `position` |
| `live_profile_state` | zuletzt gesehener Sender, Tonspur je Sender | `profile_id`, `last_channel_id`, `audio_prefs` (JSON) |
| `live_epg_sources` | Quelle für Programmdaten | `kind` (`m3u_header`, `xmltv_url`, `xmltv_file`, `xtream`), `source_id`, `locator_enc`, `rank`, `refreshed_at`, `last_error` |
| `live_epg_map_rejects` | abgelehnte Vorschläge der Zuordnung | `channel_id`, `epg_source_id`, `epg_channel_key` |

**Stabile Kennung** (`stable_key`): bei Xtream die `stream_id`; bei M3U die `tvg-id`, wenn sie in der Liste
eindeutig ist, sonst ein Hash aus bereinigtem Namen und Gruppe; bei einer einzelnen Adresse fest `single`.
Die Adresse selbst gehört nicht zur Kennung: Anbieter ändern Adressen, der Sender bleibt.

**Aktualisieren einer Quelle** (F-11): Einträge werden über `stable_key` abgeglichen. Vorhandene behalten ihre
Zuordnung zu Sendern. Neue Einträge werden zu Sendern, wenn ihre Gruppe im Assistenten gewählt wurde. Fehlt
ein Eintrag, steigt `missing_runs`; ab 3 gilt `present = 0`. Ein Sender ohne anwesende Quelle wird
ausgeblendet, nicht gelöscht.

**Löschen einer Quelle** entfernt ihre Einträge. Sender, die danach keine Quelle mehr haben, werden gelöscht,
samt Favoriten. Die Verwaltung sieht vorher die Zahl.

## 3. Programmdaten in eigener Datei

Datei `live-epg.db` neben der Hauptdatenbank, Festlegung des Koordinators.

| Tabelle | Inhalt |
|---|---|
| `epg_channels` | Sender einer Programmquelle: `epg_source_id`, `key` (XMLTV-`id`), Namen, Logo |
| `epg_programmes` | Sendung: `epg_source_id`, `channel_key`, `start`, `stop` (UTC), `title`, `subtitle`, `description`, `lang`, `category` |

Gründe: Die Daten werden zweimal täglich fast ganz ersetzt; in der Hauptdatei würden sie jede Sicherung
vergrössern und beim Schreiben den übrigen Server bremsen. Geht die Datei verloren, baut der nächste Abruf
sie neu auf. Sie hat ein eigenes, festes Schema ohne Migrationen: Ändert es sich, wird die Datei neu
angelegt.

## 4. API

Alle Pfade unter dem Präfix der bestehenden API. JSON über den erzeugten strict server, Ströme als
`http.Handler` (Regel 6). Jede Operation trägt `x-visibility`; `scoped`-Operationen tragen
`x-clients: [app, tv]` (Regel 7).

### 4.1 Zuschauer (`scoped`)

| Operation | Zweck |
|---|---|
| `GET /live/channels` | Senderliste des Profils: Sender, Gruppen, Favoriten, je Sender «Jetzt» und «Danach», Kennzeichen «auf diesem Gerät spielbar», Weg (`ts`, `hls`, `direct`). Mit `ETag`. |
| `GET /live/now` | nur «Jetzt» und «Danach» aller Sender; zum Auffrischen ohne die ganze Liste |
| `GET /live/guide` | Programm für ein Zeitfenster und eine Gruppe, seitenweise |
| `GET /live/programmes/{id}` | eine Sendung mit Beschreibung |
| `PUT /live/favorites/{channelId}`, `DELETE …` | Favorit setzen, entfernen; `PUT /live/favorites` ordnet |
| `PUT /live/capabilities` | das Gerät meldet seine Decoder; der Server merkt sie je Gerätesitzung |
| `POST /live/warm` | Warmwunsch für einen Sender (Fokus, Öffnen); Antwort 204 |
| `GET /live/running` | laufende Sender, zum Mitschauen bei vollem Zugang |
| `PUT /live/channels/{id}/audio` | gewählte Tonspur merken |
| `POST /live/timing` | Zeitmarken eines Wechsels für die Diagnose; Antwort 204 |
| `GET /live/channels/{id}/stream.ts` | **Strom**, `http.Handler`. Parameter `list`, `dir`. Kopf der Antwort: `X-Live-Warm: 1` oder `0` |
| `GET /live/channels/{id}/hls/{name}` | **durchgereichtes HLS**, `http.Handler`: Liste, Segmente, Schlüssel |
| `GET /live/channels/{id}/direct` | Adresse und Kopfzeilen für den Direktweg; nur Bearer-Arten `app` und `tv`, sonst 404 |
| `GET /live/logos/{ref}` | Logo aus dem Zwischenspeicher des Servers, `http.Handler` |

Fehler des Stroms, bevor Daten fliessen: `404` (Sender existiert für das Profil nicht), `409 live_source_full`
(alle Plätze belegt; Körper nennt die laufenden Sender), `409 live_unplayable` (Gerät kann das Format nicht),
`503 live_disabled`. Nach Beginn des Stroms gibt es keinen Statuscode mehr; das Gerät erkennt Störungen am
Ausbleiben von Daten (`12` Abschnitt 2).

### 4.2 Verwaltung (`admin`)

| Bereich | Operationen |
|---|---|
| Einstellungen | `GET`, `PUT /admin/live/settings` |
| Assistent | `POST /admin/live/drafts` (Eingabe: Adresse, Datei oder Xtream-Zugang) · `GET /admin/live/drafts/{id}` (Art, Fortschritt und Ergebnis der Prüfung, Gruppen, Vorschläge) · `PUT /admin/live/drafts/{id}` (Auswahl, Erweitert, Bestätigung der Ziele) · `POST /admin/live/drafts/{id}/commit` · `DELETE …` · `GET /admin/live/drafts/{id}/preview.ts` (Testbild, `http.Handler`) |
| Quellen | `GET /admin/live/sources` · `GET`, `PUT`, `DELETE /admin/live/sources/{id}` · `POST …/refresh` · `POST …/check` |
| Sender | `GET /admin/live/channels` · `PUT /admin/live/channels/{id}` · `POST /admin/live/channels/bulk` (ein- und ausblenden, Gruppe, löschen) · `PUT /admin/live/channels/order` · `POST /admin/live/channels/merge` · `POST /admin/live/channels/{id}/split` · `PUT /admin/live/channels/{id}/sources` (Reihenfolge) |
| Gruppen | `GET`, `POST /admin/live/groups` · `PUT`, `DELETE /admin/live/groups/{id}` |
| Programm | `GET`, `POST /admin/live/epg/sources` · `PUT`, `DELETE …/{id}` · `POST …/{id}/refresh` · `GET /admin/live/epg/mapping` (offene Vorschläge) · `POST /admin/live/epg/mapping` (bestätigen, ablehnen, von Hand setzen) · `GET /admin/live/epg/channels` (Suche in den Sendern der Programmquellen) |
| Rechte | `GET`, `PUT /admin/live/access/{profileId}` |
| Diagnose | `GET /admin/live/diag` (Zustand je Sender, Plätze, Zähler) · `GET /admin/live/diag/channels/{id}` (letzte Fehler, Zeitmarken) |

Ein **Entwurf** des Assistenten liegt nur im Arbeitsspeicher des Servers und verfällt nach 30 Minuten. Erst
`commit` schreibt in die Datenbank. Damit kann ein abgebrochener oder wiederholter Assistent keine doppelten
Sender anlegen (Fehler des alten Baus).

### 4.3 Verträglichkeit

Alle Operationen sind neu. Für `x-clients`-Operationen gilt `docs/dev/VERTRAEGLICHKEIT.md` ab der ersten
veröffentlichten App-Fassung mit Live-TV: Danach kommen Felder dazu, keines fällt weg. Deshalb enthält die
Antwort von `GET /live/channels` von Anfang an das Feld `path` je Sender, auch wenn Stufe 1 nur `ts` kennt.

## 5. Was das Gerät nie bekommt

Adressen und Zugangsdaten von Quellen (ausser im Direktweg), Namen von Quellen, das Limit eines Zugangs,
die Namen anderer Profile. Bei vollem Zugang nennt der Server die laufenden **Sender**, nicht die Zuschauer.
