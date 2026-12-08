# 10 Datenmodell und API

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: `02-entscheide.md`, `04-architektur.md`. Namen sind
Vorschläge für den Bau (Festlegung des Koordinators); verbindlich sind Inhalt und Zahl. Fassung 2 arbeitet
die Prüfungen ein (`anhang/pruefung-4-umsetzung.md`, R-03, R-09).

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-2 (`503` nach 5 Minuten), K-6 (Bildrate in der Senderliste), K-10 (Kennung der
Sendung), K-11 (Verschiebung `tvg-shift` je Sender). «Festlegung des Koordinators (Fassung 3)» steht in `02`
Abschnitt 4.4.

## 1. Grundsätze

- Sender sind keine Titel. Die Tabellen `live_*` haben ein eigenes sqlc-Paket `store/liveq`; nur Pakete unter
  `internal/live` importieren es (`depguard`). `internal/live` fragt `items`, `media_files` und `tracks` nie ab.
- Migrationen nach Vorlage, nur vorwärts, ab `00087`. Jede Stufe bringt nur die Tabellen mit, die sie braucht.
- Adressen von Quellen, Einträgen und Logos und alle Kopfzeilen stehen nur verschlüsselt in der Datenbank
  (`secrets`).
- Was sich neu holen lässt (Programmdaten), liegt in einer eigenen Datei und nicht in der Sicherung.

Der alte Bau hatte 34 Tabellen und 121 Operationen. Dieses Modell hat 14 Tabellen in der Hauptdatenbank und
54 Operationen (Verb und Pfad): 14 für Zuschauer, 40 für die Verwaltung.

## 2. Tabellen in der Hauptdatenbank

| Tabelle | Stufe | Inhalt | Wichtige Spalten |
|---|---|---|---|
| `live_settings` | 1 | eine Zeile: Schalter und Obergrenzen | `enabled`, `max_warm` (12), `max_receiving` (32), `max_ring_mb` (512) |
| `live_sources` | 1 | eine Quelle | `kind` (`m3u_url`, `m3u_file`, `xtream`, `single`), `name`, `locator_enc`, `headers_enc`, `account_key`, `conn_limit`, `conn_limit_auto`, `grace_ms`, `direct`, `warm`, `iface`, `refreshed_at`, `last_error` |
| `live_source_groups` | 1 | im Assistenten gewählte Gruppen einer Quelle (F-11) | `source_id`, `group_name` |
| `live_entries` | 1 | ein Eintrag einer Quelle | `source_id`, `stable_key`, `name`, `group_name`, `tvg_id`, `logo_url_enc`, `locator_enc`, `transport` (`udp`, `rtp`, `http_ts`, `hls_chain`, `hls_pass`), `formats` (JSON aus der Prüfung), `present`, `missing_runs`, `merge_state` (`none`, `suggested`, `rejected`), `merge_channel_id` |
| `live_allowed_targets` | 1 | freigegebene Ziele im Heimnetz, eine Zeile je Ziel | `source_id`, `proto` (`udp_mcast`, `http`), `cidr`, `port`, `confirmed_at` (leer: wartet auf Bestätigung) |
| `live_groups` | 1 | Sendergruppe | `name`, `position` |
| `live_channels` | 1 | ein Sender der Senderliste | `number`, `name`, `logo_ref`, `group_id`, `enabled`, `direct_override`; ab Stufe 2 `epg_ref`, `epg_match` (`id`, `name`, `manual`, `none`), `epg_shift` (Verschiebung in Minuten aus `tvg-shift`) |
| `live_channel_sources` | 1 | Quellen eines Senders in Reihenfolge | `channel_id`, `entry_id`, `rank` |
| `live_profile_access` | 1 | Recht je Profil | `profile_id`, `enabled` |
| `live_profile_state` | 1 | zuletzt gesehener Sender | `profile_id`, `last_channel_id` |
| `live_profile_groups` | 2 | erlaubte Gruppen je Profil; leer heisst alle | `profile_id`, `group_id` |
| `live_favorites` | 2 | Favoriten je Profil | `profile_id`, `channel_id`, `position` |
| `live_epg_sources` | 2 | Quelle für Programmdaten | `kind` (`m3u_header`, `xmltv_url`, `xmltv_file`, `xtream`), `source_id`, `locator_enc`, `rank`, `refreshed_at`, `last_error` |
| `live_epg_map_rejects` | 2 | abgelehnte Vorschläge der Zuordnung | `channel_id`, `epg_source_id`, `epg_channel_key` |

Stufe 3 (Pause) und Stufe 4 brauchen keine neue Tabelle.

**Zugang** (`account_key`): ein Hash aus Host und Benutzer der Quelle; leer bei Quellen ohne Zugangsdaten.
Quellen mit gleichem `account_key` teilen einen Platzzähler, ein Limit und eine Karenz (`04` Abschnitt 3.5).
Der Schlüssel selbst verrät weder Host noch Benutzer.

**Freigegebene Ziele** (`11` S-12): Multicast als Präfix von höchstens `/24` mit einem Port je Zeile; HTTP im
Heimnetz nur als einzelne Adresse mit einem Port. Bringt eine Aktualisierung Ziele ausserhalb, legt der
Server Zeilen ohne `confirmed_at` an; die Einträge ruhen, bis ein Administrator bestätigt.

**Stabile Kennung** (`stable_key`): bei Xtream die `stream_id`; bei M3U die `tvg-id`, wenn sie in der Liste
eindeutig ist, sonst ein Hash aus bereinigtem Namen und Gruppe; bei einer einzelnen Adresse fest `single`.
Die Adresse selbst gehört nicht zur Kennung: Anbieter ändern Adressen, der Sender bleibt.

**Aktualisieren einer Quelle** (F-11): Einträge werden über `stable_key` abgeglichen. Vorhandene behalten ihre
Zuordnung zu Sendern. Neue Einträge werden zu Sendern, wenn ihre Gruppe in `live_source_groups` steht. Passt
ein neuer Eintrag über seine `tvg-id` zu einem vorhandenen Sender oder sieht er wie ein umbenannter Eintrag
aus (gleiches Ziel), wird er nicht von selbst angehängt: Er bekommt `merge_state = suggested`, und die
Verwaltung bestätigt oder lehnt ab (LTV-012). Fehlt ein Eintrag, steigt `missing_runs`; ab 3 gilt
`present = 0`. Ein Sender ohne anwesende Quelle wird ausgeblendet, nicht gelöscht.

**Sperre je Quelle:** Aktualisierung und Bearbeitung einer Quelle schliessen sich aus. Läuft eine
Aktualisierung, antwortet eine Änderung von Hand mit `409 live_source_busy`; die Aktualisierung von Hand
wartet auf eine laufende.

**Löschen einer Quelle** beendet zuerst ihre Empfänger und entfernt dann ihre Einträge. Sender, die danach
keine Quelle mehr haben, werden gelöscht, samt Favoriten. Die Verwaltung sieht vorher die Zahl.

**Verschiebung des Programms** (`epg_shift`, Festlegung des Koordinators, Fassung 3, Befund K-11 aus
Stufe 0): Der Wert kommt aus dem Eintrag der Senderliste, über den die Zuordnung läuft (`tvg-shift`; ohne
Angabe 0). Die Programmdaten in `live-epg.db` bleiben unverschoben; der Server verschiebt Beginn und Ende
erst beim Ausliefern je Sender. So gehen zwei Sender mit verschiedener Verschiebung am selben Sender der
Programmquelle (`08` Abschnitt 5).

**Zuletzt gesehener Sender** und verbrauchte Schauzeit schreibt der Server im Minutentakt seiner Prüfung
und am Ende eines Stroms, nie im Abruf (`04` Abschnitt 6).

## 3. Programmdaten in eigener Datei

Datei `live-epg.db` neben der Hauptdatenbank, ab Stufe 2. Festlegung des Koordinators.

| Tabelle | Inhalt |
|---|---|
| `epg_channels` | Sender einer Programmquelle: `epg_source_id`, `key` (XMLTV-`id`), Namen, Logo |
| `epg_programmes` | Sendung: `id` (Kennung der Sendung, für `GET /live/programmes/{id}`; Befund K-10 aus Stufe 0), `epg_source_id`, `channel_key`, `start`, `stop` (UTC, unverschoben), `title`, `subtitle`, `description`, `lang`, `category`. Eine Sendung mit Texten in mehreren Sprachen hat eine Zeile je Sprache unter derselben `id` |

Gründe: Die Daten werden zweimal täglich fast ganz ersetzt; in der Hauptdatei würden sie jede Sicherung
vergrössern und beim Schreiben den übrigen Server bremsen. Geht die Datei verloren, baut der nächste Abruf
sie neu auf. Sie hat ein eigenes, festes Schema ohne Migrationen: Ändert es sich, wird die Datei neu
angelegt. Das ist eine Ausnahme von Regel 5 (Migrationen nach Vorlage) und steht im ADR zu Live-TV.

## 4. API

Alle Pfade unter dem Präfix der bestehenden API. JSON über den erzeugten strict server, Ströme als
`http.Handler` (Regel 6). Jede Operation trägt `x-visibility`; `scoped`-Operationen tragen
`x-clients: [app, tv]` (Regel 7).

### 4.1 Zuschauer (`scoped`)

| Operation | Stufe | Zweck |
|---|---|---|
| `GET /live/channels` | 1 | Senderliste des Profils: Sender, Gruppen, Kennzeichen «auf diesem Gerät spielbar», Weg (`ts`, `hls`, `direct`), Bildrate aus der Prüfung, wenn bekannt (für die Apps, die damit über das Behalten des Decoders entscheiden; Befund K-6 aus Stufe 0, `06` Abschnitt 2); ab Stufe 2 Favoriten und je Sender «Jetzt» und «Danach». Mit `ETag`. |
| `PUT /live/capabilities` | 1 | das Gerät meldet seine Decoder; der Server merkt sie je Gerätesitzung |
| `POST /live/warm` | 1 | Warmwunsch für einen Sender (Fokus, Öffnen); Antwort 204 |
| `POST /live/timing` | 1 | Zeitmarken eines Wechsels für die Diagnose; nur Zahlen und Kennungen, höchstens 1 KiB; Antwort 204 |
| `GET /live/channels/{id}/stream.ts` | 1 | **Strom**, `http.Handler`. Parameter `list`, `dir` |
| `GET /live/channels/{id}/direct` | 1 | Adresse und Kopfzeilen für den Direktweg; nur Bearer-Arten `app` und `tv`, nur über TLS, nur Profile ohne Altersgrenze, sonst 404 |
| `GET /live/logos/{ref}` | 1 | Logo aus dem Zwischenspeicher des Servers, `http.Handler` |
| `GET /live/now` | 2 | nur «Jetzt» und «Danach» aller Sender; zum Auffrischen ohne die ganze Liste |
| `GET /live/guide` | 2 | Programm für ein Zeitfenster und eine Gruppe, seitenweise |
| `GET /live/programmes/{id}` | 2 | eine Sendung mit Beschreibung |
| `PUT`, `DELETE /live/favorites/{channelId}`; `PUT /live/favorites` | 2 | Favorit setzen, entfernen, ordnen |
| `GET /live/channels/{id}/hls/{name}` | 4 | **durchgereichtes HLS**, `http.Handler`: Liste, Segmente, Schlüssel |

Es gibt keine Operation «laufende Sender» und keine, die die Tonspur merkt: Die Liste zum Mitschauen steht
nur im Körper von `409 live_source_full`, und die Tonspur merkt das Gerät (`11` S-26, F-1).

**Antworten des Stroms, bevor Daten fliessen:**

| Antwort | Bedeutung | Gerät wiederholt |
|---|---|---|
| `404` | Sender existiert für das Profil nicht; auch bei Hauptschalter aus und Live-TV aus | nein |
| `403 watch_limit_reached` | tägliches Schauzeit-Limit erreicht (bestehende Antwort) | nein |
| `409 live_source_full` | alle Plätze belegt; der Körper nennt die laufenden Sender dieses Zugangs aus den erlaubten Gruppen | nein |
| `409 live_unplayable` | das Gerät kann das Format nicht | nein |
| `409 sandbox` | Testbetrieb: Empfang für diesen Zugang gesperrt (`11` S-50) | nein |
| `503 live_source_down` | Quelle seit 5 Minuten gestört. Ein wartender Abruf hat seinen Kopf mit `200` schon; ihn beendet der Server ohne Daten, und erst der nächste Abruf des Geräts bekommt `503` (Befund K-2 aus Stufe 0, `12` Abschnitt 2) | nein; erst auf Tastendruck |

`404` wird vor allen anderen geprüft. Nach Beginn des Stroms gibt es keinen Statuscode mehr: Endet die
Antwort, stellt das Gerät sofort einen neuen Abruf (`12` Abschnitt 2).

### 4.2 Verwaltung (`admin`)

| Bereich | Stufe | Operationen |
|---|---|---|
| Einstellungen | 1 | `GET`, `PUT /admin/live/settings` |
| Assistent | 1 | `POST /admin/live/drafts` (Eingabe: Adresse, Datei oder Xtream-Zugang) · `GET /admin/live/drafts/{id}` (Art, Fortschritt und Ergebnis der Prüfung, Gruppen, Vorschläge; Adressen gekürzt) · `PUT /admin/live/drafts/{id}` (Auswahl, Erweitert, Bestätigung der Ziele) · `POST /admin/live/drafts/{id}/commit` · `DELETE …` · `GET /admin/live/drafts/{id}/preview.ts` (Testbild, `http.Handler`) |
| Quellen | 1 | `GET /admin/live/sources` · `GET`, `PUT`, `DELETE /admin/live/sources/{id}` · `POST …/refresh` · `POST …/check` · `POST …/targets/confirm` (neue Ziele bestätigen) |
| Sender | 1 | `GET /admin/live/channels` · `PUT /admin/live/channels/{id}` · `POST /admin/live/channels/bulk` (ein- und ausblenden, Gruppe, löschen) · `PUT /admin/live/channels/order` · `POST /admin/live/channels/merge` · `POST /admin/live/channels/{id}/split` · `PUT /admin/live/channels/{id}/sources` (Reihenfolge) · `GET /admin/live/merge-suggestions` · `POST /admin/live/merge-suggestions` (bestätigen, ablehnen) |
| Gruppen | 1 | `GET`, `POST /admin/live/groups` · `PUT`, `DELETE /admin/live/groups/{id}` |
| Rechte | 1 | `GET`, `PUT /admin/live/access/{profileId}` (Schalter; ab Stufe 2 Gruppen) |
| Diagnose | 1 | `GET /admin/live/diag` (Zustand je Sender, Plätze, Zähler) · `GET /admin/live/diag/channels/{id}` (Quelle, Zuschauer, Zeitmarken und Zeit bis Bild; ab Stufe 4 dazu Bitrate, Paketfehler, letzte Fehler und Verlauf) |
| Programm | 2 | `GET`, `POST /admin/live/epg/sources` · `PUT`, `DELETE …/{id}` · `POST …/{id}/refresh` · `GET /admin/live/epg/mapping` (offene Vorschläge) · `POST /admin/live/epg/mapping` (bestätigen, ablehnen, von Hand setzen) · `GET /admin/live/epg/channels` (Suche in den Sendern der Programmquellen) |

Ein **Entwurf** des Assistenten liegt nur im Arbeitsspeicher des Servers, gehört der Sitzung, die ihn
angelegt hat, und verfällt nach 30 Minuten (`11` S-34). Erst `commit` schreibt in die Datenbank. `commit`
weist eine Quelle mit gleicher Adresse oder gleichem Zugang und gleicher Art ab
(`409 live_source_exists`). Damit kann ein abgebrochener, wiederholter oder doppelt geöffneter Assistent
keine doppelten Quellen und Sender anlegen (Fehler des alten Baus).

Schreibende Operationen der Verwaltung, die im Testbetrieb nach aussen wirken würden, gibt es nicht: Live-TV
sendet nie mit einer anderen Methode als `GET`. Gesperrt ist im Testbetrieb der Empfang für Zugänge
(`11` S-50).

### 4.3 Verträglichkeit

Alle Operationen sind neu. Für `x-clients`-Operationen gilt `docs/dev/VERTRAEGLICHKEIT.md` ab der ersten
veröffentlichten App-Fassung mit Live-TV: Danach kommen Felder dazu, keines fällt weg. Deshalb enthält die
Antwort von `GET /live/channels` von Anfang an das Feld `path` je Sender, auch wenn Stufe 1 nur `ts` kennt.

## 5. Was das Gerät nie bekommt

Adressen und Zugangsdaten von Quellen (ausser im Direktweg), Namen von Quellen, das Limit eines Zugangs,
die Namen anderer Profile, und was andere Profile schauen. Bei vollem Zugang nennt der Server die laufenden
**Sender** dieses Zugangs, nicht die Zuschauer.
