# Eingefrorene Datenbankstände

Ab M1a legt jeder Meilenstein hier einen SQL-Dump des Datenbankschemas mit Beispieldaten ab:
`testdata/db/<Mx>.sql` (z. B. `M1a.sql`, `M1b.sql`). Grundlage: Plan 6.2, Punkt 4, und Regel 5 in
`CLAUDE.md` (Migrationen nur vorwärts).

- Ein Stand wird am Ende des Meilensteins erzeugt und danach nie mehr geändert.
- Der Migrationstest lädt jeden früheren Stand in eine leere SQLite-Datenbank, führt alle aktuellen
  Migrationen aus und prüft `PRAGMA foreign_key_check` sowie die Sicherung per `VACUUM INTO`.
- `M1a.sql`: Stand nach M1a (Konto `frozen@example.test`, eine Filmbibliothek auf `testdata/media/Movies`
  ohne TMDB-Schlüssel, 8 Titel mit Dateien, Spuren und einem Fortschritt). Erzeugt mit
  `server/bin/slouchcat dump --config-dir <config>` nach einem Lauf des Assistenten gegen einen frischen
  Server. Der Test `TestFrozenStatesMigrate` in `server/internal/store` spielt jeden Stand ein.
- `M1b.sql`: Stand nach M1b (gleiches Vorgehen: Konto `frozen@example.test`, Filmbibliothek auf
  `testdata/media/Movies` ohne TMDB-Schlüssel, 10 Titel mit Dateien, Spuren und Keyframe-Index, ein
  Fortschritt und eine beendete Wiedergabesitzung in `playback_sessions` (Migration 00005); `images` ist
  leer, weil ohne TMDB-Schlüssel keine Bilder entstehen (Migration 00006 wird vom Test
  `TestImagesMigrationKeepsM1aRows` mit M1a-Zeilen geprüft).
- `M2.sql`: Stand nach M2 (Konten, Profile, Zugriff; Migration 00007). Erzeugt mit `server/bin/slouchcat dump`
  nach einem Lauf gegen einen frischen Server: Hauptkonto `frozen@example.test` mit Filmbibliothek auf
  `testdata/media/Movies` ohne TMDB-Schlüssel und drei Profilen (Hauptprofil, «Kind» mit PIN und Stufe 6,
  «Teenager» mit Stufe 12), drei per Administrator übersteuerte Freigaben (6, 12, 16; `rating_source`
  `manual`, `locked_fields` mit `own_rating`), eine eingelöste Einladung und eine offene Einladung, dazu das
  Gastkonto `frozen-guest@example.test` (Obergrenze 12, nur Bibliothek 1 in `account_libraries`) mit zwei
  Profilen. Die Tabellen `devices` (Geräte-Cookie) und `invitation_libraries` sind gefüllt, `pin_attempts`
  bleibt leer. Der Test `TestMigration00007KeepsFrozenData` prüft zusätzlich, dass M1a und M1b durch
  Migration 00007 gültig bleiben (Hauptkonto: Stufe 18, alle Bibliotheken, Sitzungen und Hauptprofil erhalten).
- `M3.sql`: Stand nach M3 (Bibliothek komplett; Migration 00008). Erzeugt mit `server/bin/slouchcat dump` nach
  einem Lauf gegen einen frischen Server: Assistent mit Hauptkonto `frozen@example.test` und Filmbibliothek auf
  `testdata/media/Movies` ohne TMDB-Schlüssel (10 Titel, Scan, Probe und Keyframes durch die echten Dienste), eine
  Serienbibliothek auf `testdata/media/TV`, die Profile «Teenager» (12) und «Kind» (6) und fünf Freigaben über die
  Massenzuweisung `POST /admin/items/rating`. Weil der Scanner und die Metadaten-Jobs dieses Branches noch keine
  Serien kennen, sind die M3-Daten danach per SQL ergänzt (Skript in der Übergabe `m3-api-notes.md`): Serie mit
  Staffel 1 (Folgen E01, E02 mit eigener Stufe 16, Mehrfachfolge S01E03-E04) und Specials (S00E01), Extras an der
  Serie (`behind_the_scenes`) und am H264-Film (`trailer`), eine zweite Version (720p) des H264-Films, Trailer
  automatisch (`tmdb`, `youtube`) und manuell, zwei Personen mit Rollen (Besetzung, Regie, Idee), eine manuelle
  Zuordnung (`tmdb_id` 603, gesperrte Anbieter-IDs, `metadata_state` `pending`), eine ignorierte Datei und eine
  nicht abspielbare Datei (`probe_error`). Die abgeleiteten Spalten `effective_rating`, `available` und
  `min_child_rating` stammen aus den Triggern. `TestFrozenM3StateCoversM3Data` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00008KeepsFrozenData` prüft M1b und M2 nach Migration 00008 (Zeilen von `items`, `media_files`,
  `playback_sessions` erhalten, Container nach der neuen Regel berechnet).
- `M4.sql`: Stand nach M4 (Wiedergabe komplett; Migration 00012). Erzeugt mit `server/bin/slouchcat dump` nach
  einem Lauf gegen einen frischen Server (Skript in den Sitzungsnotizen `freeze-m4.sh`): Assistent mit
  Hauptkonto `owner@example.test`, Filmbibliothek auf `testdata/media/Movies` und Serienbibliothek auf
  `testdata/media/TV` ohne TMDB-Schlüssel (Scan, Probe, Keyframes, Sidecar-Spuren und die Intro-Erkennung
  `segments.detect` durch die echten Dienste: zehn `media_segments`-Zeilen der Intro-Testsaison), ein Profil
  «Kind» (Stufe 12) mit allen vier Limits (720p, 4000 kbit/s, 1 Stream, 60 min pro Tag), ein Gerät mit
  Fähigkeitsprofil («Chrome 156 · Linux», `capabilities` als JSON) und eine beendete Wiedergabesitzung des
  Multi-Audio-Films mit Qualität 720p, AC3-Tonspur und deutscher SRT-Spur (`subtitle_delivery` `text`,
  `stopped_by` `client`) samt Fortschrittsereignis mit `playback_session_id`. `TestFrozenStatesMigrate` lädt
  ihn; die Migrationen 00011 und 00012 sind in M1a bis M3 ebenfalls geprüft (Spalten mit Standardwerten).
- `M5.sql`: Stand nach M5 (Offline-Wiedergabe; Migration 00013). Erzeugt mit `server/bin/slouchcat dump` nach
  einem Lauf gegen einen frischen Server (Skript in den Sitzungsnotizen `freeze-m5.sh`): Assistent wie M4,
  Profil «Kind» (Stufe 12, 60 min pro Tag) mit PIN (`pin_salt`) und separater Offline-PIN (`offline_pin`,
  PBKDF2-Verifier), Downloads des Hauptprofils auf einem Gerät: der H264-Film in `medium` (vorbereitet, über den
  Sync als vollständig abgerufen gemeldet, `fetched_at`) und die Staffel der «Slouchcat Test Download Show» in
  `low` (fünf vorbereitete Folgen, die sechste gelöscht und damit ein Grabstein in `download_tombstones`),
  `allowed_profile_ids` vom Server berechnet, eine aktive Auto-Download-Regel und ein hochgeladenes
  Offline-Fortschrittsereignis (`offline`, `uploaded_at`, `download_id`). `TestFrozenM5StateCoversM5Data` prüft,
  dass jede dieser Datenarten nach der Migration vorhanden ist.
- `M6.sql`: Stand nach M6 (Hörbücher und Podcasts; Migration 00014). Erzeugt mit `server/bin/slouchcat dump` nach
  einem Lauf gegen einen frischen Server (Skript in den Sitzungsnotizen `freeze-m6.sh`): Assistent wie M5, dazu die
  Bibliotheken «Hörbücher» (Art `audiobooks`, Standardstufe 6, Wurzel `testdata/media/Audiobooks`: das M4B-Buch mit
  zwölf Kapitelmarken und eingebettetem Cover sowie das MP3-Buch mit zehn Teilen, `part_index`, buchweiten Kapiteln
  und Ordnerbild) und «Podcasts» (Art `podcasts`, Standardstufe 0, ohne Wurzel) mit einem Abo auf den lokalen
  Test-Feed (`testdata/podcasts/feed.xml.tmpl` über einen Python-HTTP-Server): drei Episoden nur mit Enclosure,
  Episode 3 `explicit` und damit Stufe 18 (`rating_source` `feed`), Feed-Zustand (`feed_url`, `feed_checked_at`,
  `cover_url`). Profil «Kind» (Stufe 12) mit PIN; Downloads des Hauptprofils: das M4B-Buch in `medium` und
  Episode 1 in `low` (Quelle `source_url`, kein `media_file_id`), beide vorbereitet; Fortschritt im dritten Kapitel
  des Buchs mit Geschwindigkeit 1.5 (`playback_rate`); eine Auto-Download-Regel mit `new_podcast_episodes`.
  `TestFrozenM6StateCoversM6Data` prüft, dass jede dieser Datenarten nach der Migration vorhanden ist.
- `M7.sql`: Stand nach M7 (Entdecken und Kuratierung; Migration 00015). Erzeugt mit `server/bin/slouchcat dump` nach
  einem Lauf gegen einen frischen Server (Skript in den Sitzungsnotizen `freeze-m7.sh`): Bibliotheken, Profil «Kind»,
  Downloads und Regel wie M6; dazu ein globaler Pick mit Notiz und ein Pick nur für «Kind» mit Zeitraum, eine
  manuelle Sammlung «Slouchcat Testreihe» mit zwei Mitgliedern, ein Merklisten-Eintrag, Favoriten auf der Testserie
  und dem Test-Podcast, eine geänderte Reihenfolge der Startseite (Reihe «Genres» ausgeblendet), die Trakt-Listen
  eines Laufs gegen einen lokalen Mock (Trending und Beliebt, fünf Filme und zwei Serien mit den `{tmdb-NNNN}`-IDs der
  Testmedien) und eine Benachrichtigung für eine vierte, nach dem Favorisieren erschienene Episode. Der Suchindex
  (`search_index`) und die Genres (`item_genres`) stammen aus den Triggern der Migration.
  `TestFrozenM7StateCoversM7Data` prüft, dass jede dieser Datenarten nach der Migration vorhanden ist.
- `M8.sql`: Stand nach M8 (Administration und Benachrichtigungen; Migration 00016). Erzeugt mit `server/bin/slouchcat dump`
  nach einem Lauf gegen einen frischen Server (Skript in den Sitzungsnotizen `freeze-m8.sh`): Assistent mit Hauptkonto
  `owner@example.test`, Filmbibliothek auf `testdata/media/Movies` und Serienbibliothek auf `testdata/media/TV` ohne
  TMDB-Schlüssel, Profil «Kind» (Stufe 12, PIN), ein Pick mit Notiz, ein Favorit auf der Testserie und ein
  Fortschrittsereignis mit Gerät (`progress_events.device_id`). Dazu die M8-Daten: Einstellungen `public_url`,
  `update_check_enabled` und der Mailserver (`smtp_*`, Passwort verschlüsselt mit `v1:`), die Kanalzeilen des Hauptkontos
  (`account_channels`: E-Mail an mit Ereignissen, Push und Telegram aus), ein Push-Abo mit P-256-Schlüssel
  (`push_subscriptions`), ein offener Telegram-Link-Code (`telegram_links`, Bot-Token nur aus der Umgebung, nie
  gespeichert), zwei Ankündigungen (eine veröffentlicht und vom Profil «Kind» quittiert in `announcement_acks`, eine als
  Entwurf) und die Zustellung der Ankündigung an den E-Mail-Kanal (`deliveries`, nach dem fehlgeschlagenen Versuch gegen
  den nicht existierenden Mailserver wieder eingereiht). `TestFrozenM8StateCoversM8Data` prüft, dass jede dieser
  Datenarten nach der Migration vorhanden ist und kein Passwort im Klartext im Stand steht.
- `M9.sql`: Stand nach M9 (Webhooks von Radarr und Sonarr; Migrationen 00017 und 00018). Erzeugt mit
  `server/bin/slouchcat dump` nach einem Lauf gegen einen frischen Server (Skript in den Sitzungsnotizen
  `freeze-m9.sh`): Assistent mit Hauptkonto `owner@example.test` und Filmbibliothek auf
  `testdata/media/Movies`, dazu die Serienbibliothek auf `testdata/media/TV`, beide ohne TMDB-Schlüssel und
  vom echten Scanner gelesen. Die M9-Daten stammen aus echten Aufrufen der API und der Webhook-Adresse:
  die Integration «Radarr» mit Pfad-Umsetzung (`/movies` → Filmordner) und letztem Kontakt, die Integration
  «Sonarr» ohne Umsetzung und ohne Meldung, und ein Ereignisprotokoll mit jedem Ergebnistyp
  (`acknowledged` für `Test`, `scan_queued` für einen Import mit beiden Pfaden, `ignored` für `Health`,
  `outside_roots` für einen Pfad ausserhalb jeder Wurzel, `invalid_payload` für `Rename` ohne Pfad). Die
  Tokens stehen nur als SHA-256 darin, nie im Klartext (3.8 Punkt 2). `TestFrozenM9StateCoversM9Data` prüft,
  dass jede dieser Datenarten nach der Migration vorhanden ist und dass der entfallene Kanal «Beschaffung»
  nirgends mehr auftaucht.
- `M10.sql`: Stand nach M10 (Härtung und Release 1.0; Migration 00019 `progress_days`). Erzeugt mit
  `freeze-m10.sh` aus den Sitzungsnotizen gegen einen frischen Server: derselbe Aufbau wie M9 (Hauptkonto
  `owner@example.test`, Film- und Serienbibliothek auf `testdata/media`, zwei Webhook-Integrationen mit
  vollem Ereignisprotokoll), dazu **die Wiedergabe-Geschichte in beiden Formen**. Zwei gemeldete
  Fortschritts-Ereignisse; das ältere wurde auf 200 Tage zurückdatiert, und der Aufräumlauf des Servers
  (`internal/playback/condense.go`) hat es selbst nach `progress_days` verdichtet und die Rohzeile
  gelöscht. Der Stand trägt also eine verdichtete Tageszeile, eine rohe Ereigniszeile innerhalb des
  90-Tage-Fensters und einen Fortschritt in `progress`. `TestFrozenM10StateCoversM10Data` prüft das;
  `TestFrozenStatesMigrate` spielt ihn zusammen mit allen früheren Ständen ein — das ist der
  Migrationstest M1a → 1.0 aus Schritt 3 von M10 (P-13).
- `M11.sql`: Stand nach M11 (Bühne und Kuratierung; Migration 00021 `spotlight`). Erzeugt mit
  `freeze-m11.sh` aus den Sitzungsnotizen gegen einen frischen Server: Assistent mit Hauptkonto
  `frozen@example.test` und Filmbibliothek auf `testdata/media/Movies` ohne TMDB-Schlüssel, vom echten
  Scanner gelesen (17 Filme und 5 Extras, 23 Dateien mit 56 Spuren, darunter die absichtlich defekte
  Datei mit `probe_error`; die fünf Filme mit `{tmdb-NNNN}` im Ordnernamen tragen ihre TMDB-ID, ohne
  Schlüssel bleibt der Abgleich `skipped`/`no_tmdb_key`). Der Server braucht dafür seit Entscheid E14
  `--browse-roots testdata/media`, sonst weist der Assistent den Bibliothekspfad mit 422 ab. Dazu die
  M11-Daten: die Einzelzeile in `spotlight_config` abseits der Vorgaben der Migration (Liste
  `trending`, Medien `both`, 12 Titel, 2 Treffer Untergrenze, 12 Stunden Takt, `last_manual_refresh`
  vom Abruf), fünf `spotlight_entries` aus einem echten Lauf von `POST /admin/spotlight/refresh` gegen
  einen lokalen Mock der Trakt-API (`SLOUCHCAT_TRAKT_BASE_URL`, Client-ID `freeze`, wie schon bei M7 —
  ein echter Trakt-Schlüssel gehört nicht in den Stand): drei Filme mit Bibliothekstreffer (7001 bis
  7003), ein Film ohne (7999) und die Serie der nicht eingehängten Serienbibliothek (7101), und drei
  `spotlight_overrides` in allen drei Formen (angeheftet auf Rang 1 mit Notiz, ausgeblendet, nur
  Notiz). `home_rows` trägt die acht Schlüssel der Migration in geänderter Reihenfolge, «Genres»
  ausgeblendet (E-9). `TestFrozenM11StateCoversM11Data` prüft, dass jede dieser Datenarten nach der
  Migration vorhanden ist.
- `benutzerverwaltung.sql`: Stand nach der Benutzerverwaltung (ADR 0014, Migration 00022
  `account_roles`). Der Name trägt keine Meilensteinnummer, weil die Benutzerverwaltung keiner ist;
  `TestFrozenStatesMigrate` liest den Ordner über ein Glob und nimmt ihn darum mit auf. Erzeugt
  gegen einen frischen Server (Port 8198, `--browse-roots testdata/media`) mit dem Assistenten und
  derselben Filmbibliothek wie die früheren Stände, danach über die echte API: ein zweites Profil
  «Kind» (FSK 6) im Besitzerkonto, zwei angenommene Einladungen und eine Ernennung. Der Stand trägt
  damit alle drei Ebenen:
  - **Besitzer** `frozen@example.test` (`role = 'admin'`, `is_owner = 1`) mit Hauptprofil und
    Kinderprofil;
  - **Konto** `konto@example.test` (`role = 'user'`, `is_owner = 0`, FSK 12, eigene W-8-Grenzen
    720p und 2 Streams, `invited_by` gesetzt);
  - **zweiter Administrator** `admin2@example.test` (`role = 'admin'`, `is_owner = 0`), der durch
    `setAccountRole` ernannt wurde und darum auf FSK 18 und allen Bibliotheken steht (Entscheid
    12 f).

  `TestFrozenUserManagementStateCoversTheThreeLevels` prüft, dass jede dieser Datenarten nach der
  Migration da ist und dass es genau einen Besitzer gibt. Das ist der Stand, an dem jede spätere
  Migration an `accounts` gemessen wird.
- `bibliotheken.sql`: Stand nach dem Konzept «Bibliotheken» (ADR 0015; Migrationen 00023 und 00024). Erzeugt mit
  `server/bin/slouchcat dump` nach einem Lauf gegen einen frischen Server (Skript in den Sitzungsnotizen
  `freeze-bibliotheken.sh`): Assistent mit Hauptkonto `frozen@example.test` und der Video-Bibliothek «Dokus» mit **zwei
  Ordnern in einem Zug** (`testdata/media/Movies` als Filme `["tmdb","anilist"]`, `testdata/media/TV` als Serien
  `["tmdb","tvdb","anilist"]`, Marcos TMDB-Schlüssel, Scan, Sonde, Keyframes, Match und `metadata.fill` durch die echten
  Dienste; die Testfilme kennt TMDB nicht, sie bleiben `unmatched`, die zwei Testserien sind gematcht und tragen
  `item_field_sources` von TMDB, `anilist_id = 0` nach dem Nachschlagen in der Liste von Fribb), die Video-Bibliothek
  «Anime» mit einem leeren Serienordner mit **TVDB als Erkenner** (`["tvdb","tmdb","anilist"]`), und die Bibliothek
  «Podcasts» mit einem von Hand abonnierten lokalen Test-Feed (`feed_origin 'admin'`) und einem Podcast-Ordner, dessen
  `metadata.json` denselben Feed nennt: der Ordner wurde **übernommen** (F-6), eine Datei des Ordners ist mit der
  Feed-Episode 1 verheiratet (Datei und Enclosure), zwei weitere sind reine Datei-Episoden. Per SQL ergänzt, weil die
  Testmedien keine Anime sind: eine gematchte Serie trägt `anilist_id 290` und Herkunftszeilen `overview/en → anilist`
  und `genres → union`. `TestFrozenBibliothekenStateCoversTheConcept` prüft, dass jede dieser Datenarten vorhanden ist;
  der Name trägt bewusst keine Meilensteinnummer, wie `benutzerverwaltung.sql`.
- `startseite.sql`: Stand nach dem Konzept «Startseite, Seitenleiste und Bibliotheksansichten» (ADR 0016; Migration
  00026). Erzeugt mit `server/bin/slouchcat dump` nach einem Lauf gegen einen frischen Server (Port 8196,
  `--browse-roots testdata/media`, Marcos TMDB-Schlüssel; Skript in den Sitzungsnotizen `freeze/run.sh`): Assistent mit
  Hauptkonto `frozen@example.test` und der Video-Bibliothek «Filme» (`testdata/media/Movies`, `["tmdb"]`), dazu
  «Serien» (`testdata/media/TV`, `["tmdb","tvdb"]`); die Testserien tragen TMDB-Ids in den Ordnernamen und sind
  gematcht, darum haben sie `item_texts.sort_key` aus dem gezeigten Titel und `items.vote_average` samt
  Herkunftszeile `vote_average` (der Match des Erkenners schreibt die Wertung); die Filme bleiben unmatched und
  tragen den Schlüssel aus dem Dateinamen. `spotlight_config.rotation_seconds` steht auf 7 (über
  `setSpotlightConfig`), eine Empfehlung mit Notiz liegt in `top_picks`. `TestFrozenStartseiteStateCoversTheConcept`
  prüft, dass jede dieser Datenarten vorhanden ist (Takt 7, Sortierschlüssel ohne Artikel, Wertung mit Herkunft, die
  Indizes `items_library_kind_added` und `item_texts_sort_key`, die Notiz).
- `hintergrundjobs.sql`: Stand nach Schritt 2 des Konzepts «Hintergrundjobs» (ADR 0017; Migration 00027). Erzeugt am
  30. Oktober 2026 aus `startseite.sql` (Pfade der Wurzeln auf den aktuellen Worktree umgeschrieben, `update_check_enabled`
  auf `0`), gegen das der Server mit Schritt 2 80 Sekunden lief (`--dev`, zwei Arbeiter, Port 18099): die Registry hat 18
  Zeilen in `job_types` und sechs Zeitpläne in `job_schedules` angelegt (`update.check` ausgeschaltet), Scan, Sweep und
  `jobs.prune` sind beim Start gelaufen (196 erledigte Läufe mit `started_at`/`finished_at`, der Scan mit Fortschrittsnotiz
  «Filme · Movies/…», `jobs.prune` ohne Arbeit als `skipped = 1`), dazu per SQL ein laufender `segments.detect` mit
  `progress_done 3 / progress_total 10` und Notiz, wie ihn ein Arbeiter mitten im Lauf hinterlässt. Dann
  `server/bin/slouchcat dump`. `TestFrozenHintergrundjobsStateCoversTheConcept` prüft, dass jede dieser Datenarten vorhanden ist.
- `metadaten.sql`: Stand nach Schritt 3 des Konzepts «Metadaten-Einstellungen» (ADR 0018; Migrationen 00028 bis 00030, ein
  Stand für die drei, weil kein Schritt allein einen Server auf den NAS-Daten brauchte; Papier 10, Abschnitt 14). Erzeugt am
  31. Oktober 2026 aus `hintergrundjobs.sql`, gegen das der Server mit Schritt 3 acht Sekunden lief (ein Arbeiter, Port 18097,
  `--browse-roots testdata/media`; die drei Migrationen laufen beim Start, 00028 schreibt `item_texts.rank` 0/1 aus `de`/`en`,
  00029 trägt die zwei TMDB-Pfadspalten der gematchten Serie nach `item_images`), dann per SQL die Daten des Konzepts, die ohne
  TMDB-Schlüssel kein Lauf erzeugt: `metadata.text_langs` mit `es` als dritter Sprache, `metadata.rating_country` `CH`,
  `metadata.image_min_width.poster` 1000, ein `es`-Text mit Rang 2 an der gematchten Serie und das Hauptprofil mit
  `metadata_language = 'es'`, eine Abweichung der Bibliothek 2 in `library_metadata` (`["ja","en"]`, Posterkette `["","ja"]`,
  nur `logo` als zusätzliche Bildart), eine Bilddatei `Frozen Film (2001)/poster.jpg` (1000 × 1500) in `item_local_images`
  und ihre Wahl als gesperrtes Poster in `item_images` (`provider 'local'`, `chosen 1`, `locked_fields ["poster"]`). Dann
  `server/bin/slouchcat dump` (Skript in den Sitzungsnotizen `freeze-metadaten.sh`). `TestFrozenMetadatenStateCoversTheConcept`
  prüft, dass jede dieser Datenarten vorhanden ist.
- `verwaltung.sql`: Stand nach Schritt 2 des Konzepts «Verwaltung: Übersicht» (ADR 0019; Migration 00031
  `activity_events`). Erzeugt am 2. November 2026 aus `metadaten.sql` (Pfade der Wurzeln auf den aktuellen
  Arbeitsbaum umgeschrieben), gegen das der Server mit Schritt 2 25 Sekunden lief (`--dev`, ein Arbeiter, Port 18095,
  `--browse-roots testdata/media`): die Migration 00031 lief beim Start, und die Haken des Servers schrieben selbst
  `server_started` mit `detail.version` nach «listening» sowie je Bibliothek `scan_started` (`trigger` `schedule`, der
  Scan beim Start) und `scan_done` (`newTitles` 0). Dann per SQL die übrigen bekannten Arten, die ein kurzer Lauf ohne
  Anmeldung nicht erzeugt: `playback_started` und `playback_completed` des Hauptprofils für einen Film (Titel als
  `subject`), ein zweiter Start und sein `playback_stopped` (`by` `admin`), `scan_failed` (`reason` `error`),
  `scan_aborted` (`reason` `cancelled`), ein zusammengefasstes `job_failed` (`metadata.match`, `count` 2),
  `backup_created` (`sizeBytes`), `server_restart` mit Konto und `backup_restored`. Dann `server/bin/slouchcat dump`.
  Nach dem Review von Schritt 2 trägt 00031 zwei `AFTER DELETE`-Trigger auf `accounts` und `profiles`; der Stand wurde
  darum ohne Änderung der Daten neu geschrieben (Stand eingespielt, die zwei Trigger angelegt, erneut `dump`).
  `TestFrozenVerwaltungStateCoversTheConcept` prüft, dass jede bekannte Art und jede dieser Datenarten und die beiden
  Trigger vorhanden sind und keine Zeile einen Pfad trägt.
- `abspielseite.sql`: Stand nach Schritt 7 des Konzepts «Abspielseite» (Konzept 13, Stufe 2; Migration 00032
  `playback_prefs`). Erzeugt am 4. November 2026 aus `verwaltung.sql`: Stand eingespielt, mit `store.Open` migriert
  (die Migration belegt das Hauptprofil mit `["de"]` in `audio_languages` und `subtitle_languages` und der Regel
  `forced`, F-12, und baut `playback_sessions` mit dem erweiterten `CHECK` neu auf), dann per SQL die Daten des
  Schritts, die ein kurzer Lauf ohne Spurwahl, Originalsprache und 2160p-Leiter noch nicht erzeugt: ein zweites Profil
  «Original» (`en`) mit eigenen Listen (`["ja","en"]`, `foreign`, `["de","en"]`), je ein Serienmerker der beiden Profile
  in `profile_series_tracks` für die «Slouchcat Test Download Show» (Hauptprofil: Ton `en`, Untertitel aus; «Original»:
  Ton `ja`, Untertitel `de`), `items.original_language` `en` an dieser Serie und `''` (abgefragt, unbekannt) am Film
  «Slouchcat Test Broken», die englische SRT-Spur des Multi-Audio-Films als SDH (`is_hearing_impaired = 1`) und je
  eine beendete Wiedergabesitzung auf den Stufen `original` (Remux) und `2160p` (QSV, 3840 × 2160, 25 Mbit/s). Dann
  `store.Dump` (dieselbe Funktion wie `server/bin/slouchcat dump`). Die Pfade der Wurzeln bleiben die von
  `verwaltung.sql`. Nach dem Review von Schritt 7 prüft 00032 die zwei Listen zusätzlich auf `json_type(…) = 'array'`
  und `items.original_language` auf `NULL`, `''` oder zwei Zeichen; im Stand wurde darum nur der Schematext von
  `profiles` und `items` nachgezogen (die Daten erfüllen beide Prüfungen), und das Schema gleicht danach Zeile für Zeile
  dem von `verwaltung.sql` nach der Migration. `TestFrozenAbspielseiteStateCoversTheConcept` prüft, dass jede dieser
  Datenarten vorhanden ist.
- `feinschliff.sql`: Stand nach Schritt 1 von Stufe 2 des Konzepts «Feinschliff» (Konzept 15, 4.3; Migration 00034
  `job_windows`). Erzeugt am 6. November 2026 aus `wiedergabestart.sql`: Stand eingespielt, mit `store.Open` migriert
  (00034 legt `job_types.window_start`, `window_end` leer und `jobs.override_window` mit 0 an), dann per SQL die Daten
  des Schritts: ein Zeitfenster 01:00 bis 06:00 an `probe.keyframes`, eines über Mitternacht (23:00 bis 05:00) an
  `segments.detect`, die Zeile `chapters.images` ohne Fenster, ein wartender `probe.keyframes` einer Wiedergabe mit
  `override_pause` und `override_window`, ein verzögerter `chapters.images` nach einer Wiedergabe nur mit
  `override_window` und ein gewöhnlicher wartender `segments.detect`. Dann `store.Dump`. Die Pfade der Wurzeln bleiben
  die von `wiedergabestart.sql`. `TestFrozenFeinschliffStateCoversTheConcept` prüft, dass jede dieser Datenarten
  vorhanden ist und die Prüfungen der Migration greifen; `TestMigration00034JobWindows` prüft den Schritt von
  `wiedergabestart.sql` aus.
- `startseitenreihen.sql`: Stand nach P-7 von Stufe 3 des Konzepts «Feinschliff» (Konzept 15, 8.3; Migration 00035
  `home_rows_libraries`). Erzeugt am 6. November 2026 aus `feinschliff.sql`: Stand eingespielt, mit `store.Open` migriert
  (00035 baut `home_rows` mit Kennung `id` neu auf, übernimmt die acht Reihen mit `id = key` und legt «Meine Medien» und
  `library:1`, `library:2` ausgeblendet dahinter an), dann per SQL die Daten des Schritts: eine dritte Bibliothek
  «Hörbücher» (id 3), deren Reihe `library:3` der Trigger `home_rows_library_added` ausgeblendet ans Ende legt, «Meine
  Medien» eingeblendet auf Platz 2, `library:2` eingeblendet, `library:1` ausgeblendet. Dann `store.Dump`. Die Pfade der
  Wurzeln bleiben die von `feinschliff.sql`. `TestFrozenStartseitenreihenStateCoversTheConcept` prüft, dass jede dieser
  Datenarten vorhanden ist; `TestMigration00035HomeRows` prüft den Schritt von `feinschliff.sql` aus.
- `webradio.sql`: Stand nach Stufe 1 des Konzepts «Webradio» (Konzept 16; Migration 00038 mit den elf `radio_*`-Tabellen).
  Erzeugt am 7. November 2026 aus `startseitenreihen.sql`: Stand eingespielt, mit `store.Open` migriert, dann den echten
  Dienst `radio.Service` gegen einen lokalen Katalogserver mit `testdata/radio/catalog.json` (68 Einträge, Platzhalter
  `{{BASE}}` = `http://radio.test`) getrieben: der Katalogabgleich (`handleCatalogSync`: 58 Sender mit 68 Aliasen und
  Streams, Tags und abgeleiteten Facetten), zwei Favoriten-Listen mit neuer Reihenfolge (`AddFavorite`,
  `SetFavoriteOrder`; Hauptprofil vier Sender, «Original» einer), `SetPreferences` (Hauptprofil Land `CH` mit letztem
  Filter und Sortierung «beliebt», «Original» Land `DE`), `UpdateStation` (ein ausgeblendeter Sender, ein umbenannter und
  empfohlener mit Sperre `name`, eine manuelle Stimmung `focus` mit Sperre `mood`) und `UpdateConfig` (60 Minuten Puffer,
  höchstens 6 Relais, Länder `AT`, `CH`, `DE`). Nicht über den Dienst entstanden, weil ein Relais ffmpeg und einen
  Live-Strom bräuchte, sondern per SQL: eine beendete Hörsitzung des Hauptprofils auf «SRF 3» (`ended_by` `client`),
  `shows_titles` an diesem Sender und drei Viertelstunden Hörzeit (`AddRadioListenTime`, eine volle, eine zwei Stunden
  früher). Dann `server/bin/slouchcat dump --config-dir <config>` (lief als `go run ./cmd/slouchcat dump`),
  keine Pfade im Stand. `TestFrozenWebradioStateCoversTheConcept` prüft, dass jede dieser Datenarten vorhanden ist.
- `webradio2.sql`: Stand nach Stufe 2 des Konzepts «Webradio» (Konzept 16; Migration 00039 mit `radio_tag_rules`,
  `radio_tracks`, den Cover-Schaltern und der Reihe `radio`). Erzeugt am 8. November 2026 aus `webradio.sql`: Stand
  eingespielt, mit `store.Open` migriert, dann den echten Dienst `radio.Service` getrieben: `SetTagRules` (Schlagwort
  `80s` → Genre `pop`, `news` ohne Sendeart, `fm` ignoriert), `CreateStation` (eigener Sender «Quartierradio Test» auf
  `http://203.0.113.10/stream`, Land `CH`, Region `CH-ZH`, Sprache `de`, Genre und Sendeart von Hand mit Sperren; die
  Prüfung des Streams durch eine Attrappe ersetzt), `AddFavorite` dieses Senders für das Hauptprofil und `UpdateConfig`
  (iTunes-Suche aus). Per SQL: zwei Zeilen im Cover-Cache (ein Treffer, ein Fehlschlag) und die Reihe «Meine Sender»
  eingeblendet. Dann `go run ./cmd/slouchcat dump --config-dir <config>`, keine Pfade im Stand.
  `TestFrozenWebradio2StateCoversTheConcept` prüft, dass jede dieser Datenarten vorhanden ist.
- `detailseiten3.sql`: Stand nach Stufe 3 des Konzepts «Detailseiten» (Konzept 17; Migration 00040 mit `person_images`
  und `collection_images`). Erzeugt am 9. November 2026 aus `webradio2.sql`: Stand eingespielt, mit `store.Open` migriert,
  dann per SQL, weil der Job `people.images` erst in Spur A entsteht: zwei TMDB-Sammlungen mit je zwei Filmen als
  Mitgliedern («Slouchcat Test Collection» mit deutschem Namen, «Slouchcat Test HDR Collection»), für Person 1 eine
  Zeile `ok` als JPEG und WebP (`w185`, `source` = `profile_path`), für Person 2 eine Zeile `missing` (nur JPEG, ohne
  Datei), für die erste Sammlung `ok` als JPEG und WebP (`w400`), für die zweite `missing`. Die Bilddateien selbst
  liegen nicht im Stand (nur die Zeilen). Dann `store.Dump`, keine neuen Pfade im Stand.
  `TestFrozenDetailseiten3StateCoversTheConcept` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00040PersonCollectionImages` prüft den Schritt von `webradio2.sql` aus.
- `empfehlungen.sql`: Stand nach Teil B des Konzepts 18 «User-Empfehlungen von Profil zu Profil» (Migration 00041 mit
  `user_picks` und `picks_config`, `top_picks` verworfen; ADR 0028). Erzeugt am 9. November 2026 aus `detailseiten3.sql`:
  Stand eingespielt, mit `store.Open` migriert (00041 verwirft die Empfehlung der Verwaltung mit Notiz), dann per SQL, weil
  der Dienst `discover` aus dem Paket `store` nicht erreichbar ist: der erste Film von beiden Profilen empfohlen (vor 3 und
  vor 1 Tag), die erste Serie vom Hauptprofil (vor 2 Tagen) und ein zweiter Film von «Original» vor 90 Tagen (abgelaufen),
  Stichtag 9. November 2026, 12:00 UTC; `picks_config` auf 45 Tage. Dann `store.Dump`, keine neuen Pfade im Stand.
  `TestFrozenEmpfehlungenStateCoversTheConcept` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00041UserPicks` prüft den Schritt von `detailseiten3.sql` aus.
- `trickplay.sql`: Stand nach Teil A des Konzepts 18 «Vorschau beim Spulen» (Migration 00042 mit den Spalten
  `trickplay_*` in `libraries`; ADR 0027). Erzeugt am 9. November 2026 aus `empfehlungen.sql`: Stand eingespielt, mit
  `store.Open` migriert (00042 setzt jede Bibliothek auf «Im Voraus», «Speichern», «ganze Serie»), dann per SQL
  Abweichungen von den Vorgaben: «Filme» mit Filmen «Beim Start» ohne Speichern und der Serienvorschau «Ab Serienstart»
  über den Rest der Staffel, «Serien» mit Filmen «Aus» und Serien «Beim Start» ohne Speichern mit der Vorschau
  «nächste Folge», «Hörbücher» bei den Vorgaben. Der Zustand der Vorschau-Sätze liegt im Cache und in Jobs, nicht in der
  Datenbank. Dann `store.Dump`, keine neuen Pfade im Stand. `TestFrozenTrickplayStateCoversTheConcept` prüft, dass jede
  dieser Datenarten vorhanden ist; `TestMigration00042Trickplay` prüft den Schritt von `empfehlungen.sql` aus.
- `trickplay-aus.sql`: Stand nach dem Patch 1.23.1 «Trickplay ab Werk Aus» (Migration 00043 stellt jede Bibliothek, die
  noch «Im Voraus» hat, je Art auf «Aus»; Entscheid von Marco vom 9. November 2026). Erzeugt am 9. November 2026 aus
  `trickplay.sql`: Stand eingespielt, mit `store.Open` migriert (00043 stellt «Hörbücher» bei Filmen und Serien auf
  «Aus», «Filme» und «Serien» bleiben), dann per SQL die Filme der Bibliothek «Filme» von Hand zurück auf «Im Voraus»
  (Stichtag 9. November 2026, 12:00 UTC). Dann `store.Dump`, keine neuen Pfade im Stand.
  `TestFrozenTrickplayAusStateCoversThePatch` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00043TrickplayOff` prüft den Schritt von `trickplay.sql` aus.
- `hoerbuch-bleistift.sql`: Stand nach Stufe D1 des Konzepts 19 «Bleistift für Hörbücher» (Migration 00044 mit
  `items.publisher`, `items.isbn`, `items.asin`; Hörbücher mit `unsupported_kind` wieder `matched`, Originalsprache aus
  den Textzeilen). Erzeugt am 10. November 2026 aus `trickplay-aus.sql`: Stand eingespielt, mit `store.Open` migriert,
  dann per SQL zwei Hörbücher der Bibliothek «Hörbücher»: ein deutsches mit dem Bleistift bearbeitet (beide Textzeilen
  mit Schloss je Sprache, Autor und Band gesperrt, Verlag, ISBN, ASIN, gewähltes Ordnerbild als Cover) und ein
  englisches aus den Dateien mit eingebettetem Cover; Herkunft `local` je Feld. Stichtag 10. November 2026, 12:00 UTC.
  Dann `store.Dump`, keine neuen Pfade im Stand. `TestFrozenHoerbuchBleistiftStateCoversTheStage` prüft, dass jede
  dieser Datenarten vorhanden ist; `TestMigration00044AudiobookFields` prüft den Schritt von `trickplay-aus.sql` aus.
- `hoerbuch-reihen.sql`: Stand nach Stufe D2 des Konzepts 19 «Reihen» (Migration 00045 mit `audio_series` und
  `items.audio_series_id`). Erzeugt am 10. November 2026 aus `hoerbuch-bleistift.sql`: Stand eingespielt, mit `store.Open`
  migriert, dann per SQL in der Bibliothek «Hörbücher» die Reihe «Bodyguard» von Chris Bradford mit drei Bänden (0,5, 1
  und 2; Schreibweisen «Bodyguard» und «Bodyguard - Band»; Band 0,5 weich gelöscht) und die beiden Hörbücher aus D1 in
  einer Reihe mit gesperrtem Namen, dazu die Version der Schlüssel `library.audio_series_keys` (eine ältere, so dass
  der Server beim Start alle Bücher neu zuordnet). Stichtag 10. November 2026, 12:00 UTC. Dann `store.Dump`, keine neuen Pfade im Stand.
  `TestFrozenHoerbuchReihenStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00045AudioSeries` prüft den Schritt von `hoerbuch-bleistift.sql` aus.
- `hoerbuch-quellen.sql`: Stand nach Stufe D3 des Konzepts 19 «Quellen» (Migration 00046 mit `items.author_display`,
  den Spalten `items.book_match_*`, `book_match_candidates`, den Füllern der Hörbuch-Ordner und dem neu aufgebauten
  Suchindex). Erzeugt am 10. November 2026 aus `hoerbuch-reihen.sql`: Stand eingespielt, dazu ein Hörbuch-Ordner der
  Bibliothek «Hörbücher» mit der alten Liste `["local"]` und dem erfundenen Pfad `/media/frozen/Hoerbuecher`, mit
  `store.Open` migriert (der Ordner bekommt `local`, `audible`, `dnb`, `applebooks`), dann per SQL: das deutsche Buch
  aus D1 im Editor bei Audible zugeordnet (`matched`, Region `de`, `book_match_manual = 1`), das englische in `review`
  mit zwei Kandidaten (Apple Books, DNB) und dem vereinheitlichten Autor «F. Author», Band 1 der Reihe «Bodyguard»
  ohne Treffer (`none`), Band 2 gestört (`error` mit Grund und einem Kandidaten), Band 0,5 noch nicht versucht.
  Stichtag 10. November 2026, 12:00 UTC. Dann `store.Dump`, kein Pfad aus dem Dateisystem dazu.
  `TestFrozenHoerbuchQuellenStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00046BookSources` prüft den Schritt von `hoerbuch-reihen.sql` aus.
- `podcasts-speichern.sql`: Stand nach Stufe 1 von Teil A des Konzepts 19 «Podcasts speichern» (Migration 00047 mit den
  Spalten `libraries.podcast_*`, `podcast_settings` und `podcast_download_failures`; ADR 0029). Erzeugt am 11. November
  2026 aus `hoerbuch-quellen.sql`: Stand eingespielt, dazu per SQL die Podcast-Bibliothek «Podcasts» mit dem Ordner
  `/media/frozen/Podcasts` (Inhalt `podcast`, erfundener Pfad), das Abo «Frozen Podcast» mit zwei Feed-Folgen, deren erste
  eine Datei im Ordner hat, mit `store.Open` migriert (jede Bibliothek auf «Nur Link», «Nur neue Folgen», N 10, zwei
  gleichzeitig), dann per SQL: «Podcasts» auf «Speichern» mit «Neue + letzte 5», drei gleichzeitig und dem Ordner als
  Ziel neuer Abos, «Frozen Podcast» mit eigenem Umfang «Alle Folgen» und einem Fehlschlag `enclosure_unavailable` (zwei
  Versuche) an der zweiten Folge, ein neues Abo «Frozen Neues Abo» ohne Datei auf «Nur Link» mit eigenem N 2 und einem
  angelegten Ordner (`pending_folder`). Stichtag 11. November 2026, 12:00 UTC. Dann `store.Dump`, kein Pfad aus dem
  Dateisystem dazu. `TestFrozenPodcastsSpeichernStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00047PodcastDownloads` prüft den Schritt von `hoerbuch-quellen.sql` aus.
- `radio-angebot.sql`: Stand nach Stufe B1 des Konzepts 19 «Radio-Angebot» (Teil B; Migration 00048 mit
  `radio_offer_countries`, `radio_offer_exceptions`, `radio_config.offer_version`, `radio_config.offer_seeded` und
  `radio_stations.provider`; die Schlagwort-Regeln, die Filterwerte von Hand und ihre Schlösser gelöscht). Erzeugt am
  11. November 2026 aus `podcasts-speichern.sql`: Stand eingespielt, mit `store.Open` migriert, dann den echten Dienst
  `radio.Service` getrieben: `Start` (die Vorbereitung beim ersten Start demarkiert den ausgeblendeten Sender
  «Kaputtradio», leitet die Filterwerte aller Sender aus der Regeldatei neu ab und trägt den Anbieter nach;
  `countries` übernimmt das Angebot nicht), dann zweimal `ApplyOffer`: die Schweiz mit «Alle» und «Testradio Zwei»
  demarkiert, Österreich mit «Nur markierte» und einem markierten Sender, zwei deutsche Sender markiert, ohne
  Deutschland zu wählen (Version 1), danach ein amerikanischer Sender markiert und «Nicht erreichbare weglassen»
  aus (Version 2). Stichtag 11. November 2026, 12:00 UTC. Dann `store.Dump`, kein neuer Pfad im Stand (die Pfade
  der Wurzeln bleiben die von `podcasts-speichern.sql`). `TestFrozenRadioAngebotStateCoversTheStage` prüft, dass jede
  dieser Datenarten vorhanden ist; `TestMigration00048RadioOffer` prüft den Schritt von `podcasts-speichern.sql` aus,
  `TestFirstStartPreparesTheOffer` (Paket `radio`) die Vorbereitung beim ersten Start.
- `radio-wikidata.sql`: Stand nach Stufe B2 des Konzepts 19 «Mehr Angaben» (Teil B; Migration 00051 mit
  `radio_station_wikidata`, `radio_config.wikidata_enabled` und `radio_config.wikidata_synced_at`). Erzeugt am
  11. November 2026 aus `radio-angebot.sql`: Stand eingespielt, mit `store.Open` migriert (00049 und 00051; 00050 gab
  es noch nicht), dann den echten Dienst `radio.Service` mit Deutsch als Sprache einen Lauf von `radio.wikidata.sync`
  gegen die Antwort `testdata/radio/wikidata.csv` und die Bezeichnungen aus `testdata/radio/wikidata-labels.csv`
  machen lassen (Testserver, nichts aus dem Netz): sieben Treffer, darunter ein Eigentümer mit Bezeichnung («Schweizer
  Radio und Fernsehen» für SRF 3 und Radio SRF 1), ein Eigentümer ohne Bezeichnung, ein Eintrag mit zwei Eigentümern
  (ohne Eigentümer), Gründungen als Jahr, Monat und Tag und der markierte deutsche Sender «Bayern 3» ausserhalb der
  gewählten Länder; mehrdeutige Adressen und Sender ausserhalb des Angebots ohne Zeile. Stichtag 11. November 2026,
  12:00 UTC. Dann `store.Dump`, kein Pfad aus dem Dateisystem dazu. `TestFrozenRadioWikidataStateCoversTheStage`
  prüft, dass jede dieser Datenarten vorhanden ist; `TestMigration00051RadioWikidata` prüft den Schritt von
  `radio-angebot.sql` aus.
- `gesehen.sql`: Stand nach Stufe 2 des Konzepts 20 «Haken und Gesehen» (Migration 00053 mit `progress.watched_at` und
  dem Teilindex `progress_watched`). Erzeugt am 12. November 2026 aus `radio-wikidata.sql`: Stand eingespielt, mit
  `store.Open` migriert, dann den echten Dienst `playback.Service` getrieben (Uhr ab 12. November 2026, 12:00 UTC):
  für das Hauptprofil ein Film per 90-%-Regel fertig (`Report`), ein Film fertig und eine Stunde später wieder
  angefangen (`completed` 0, `watched_at` bleibt), Staffel 1 von «Slouchcat Test Show» per `SetWatched` von Hand
  gesetzt (drei Folgen mit gestaffelten Zeiten im Abstand von einer Millisekunde; die Specials nicht, die Serie ist
  also halb gesehen) und ein Film gesetzt und wieder entfernt (Stelle 0, ohne `watched_at`); für das zweite Profil
  der ganze «Frozen Podcast» und ein Film von Hand gesetzt (die Hörbücher des Stands haben keine Datei und sind
  darum nicht sichtbar). Dann `store.Dump`, kein neuer Pfad im Stand. `TestFrozenGesehenStateCoversTheStage`
  prüft, dass jede dieser Datenarten vorhanden ist; `TestMigration00053ProgressWatchedAt` prüft den Schritt von
  `radio-wikidata.sql` aus.
- `merkliste.sql`: Stand nach Stufe 3 des Konzepts 20 «Startseite und Favorit» (Migration 00054: die Favoriten in
  der Merkliste, `watchlist.follow_since`, Tabelle `favorites` weg). Erzeugt am 12. November 2026 aus `gesehen.sql`:
  Stand eingespielt, per SQL für das Hauptprofil «Slouchcat Test Show» auf der Merkliste (1. November 2026) und als
  Favorit (5. November), «Frozen Podcast» nur als Favorit (6. November), für das zweite Profil «Slouchcat Test H264»
  auf der Merkliste ohne Favorit (7. November); mit `store.Open` migriert (00054; `follow_since` des Films = Zeitpunkt
  der Migration), dann mit dem echten Dienst `discover.Service` (Uhr 12. November 2026, 12:00 UTC) «Slouchcat Test
  AC3 51» für das zweite Profil gemerkt (`follow_since` = `created_at`). Dann `store.Dump`, kein neuer Pfad im
  Stand. `TestFrozenMerklisteStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00054WatchlistTakesOverFavorites` prüft den Schritt von `radio-wikidata.sql` aus.
- `loeschen.sql`: Stand nach Stufe 5 des Konzepts 20 «Löschen» (Migration 00055 mit `profile_libraries` samt
  Fremdschlüssel auf `libraries`, `items.removed_at`, dem Teilindex `items_removed` und den Indizes auf den
  Kindspalten der Fremdschlüssel aus der Messung M-1). Erzeugt am 12. November 2026 aus `merkliste.sql` (Stand
  nach 00053 und 00054): Stand eingespielt, mit `store.Open` migriert (00055), dann per SQL: das zweite Profil auf zwei Bibliotheken beschränkt
  («Filme» und «Podcasts» in `profile_libraries`), der Film «Slouchcat Test HEVC 10bit» und die Serie
  «Slouchcat Test Intro Show» mit Staffel und Folgen aus Slouchcat entfernt (`removed_at` und `deleted_at`,
  Stichtag 12. November 2026, 12:00 UTC; die Dateien bleiben verzeichnet). Dann `store.Dump`, kein neuer Pfad
  im Stand. `TestFrozenLoeschenStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00055LibraryAndTitleDeletion` prüft den Schritt von `merkliste.sql` aus.
- `loeschen-job.sql`: Stand nach Migration 00056 «Bibliothek löschen als Hintergrundjob» (Konzept 20, Abschnitt
  9.3 nach der Abnahme auf CT 190: `libraries.deleting_at`, `visible_items` lässt die Titel einer Bibliothek
  weg, die gerade gelöscht wird). Erzeugt am 12. November 2026 aus `loeschen.sql`: Stand eingespielt, mit
  `store.Open` migriert, dann per SQL die Bibliothek «Hörbücher» als «wird gelöscht» markiert (Stichtag
  12. November 2026, 12:00 UTC) und ihr Auftrag `library.delete` (Schlüssel `library-delete:3`) in die
  Warteschlange gelegt, so wie ein Server beide zurücklässt, der mitten im Löschen anhält. Dann `store.Dump`,
  kein neuer Pfad im Stand. `TestFrozenLoeschenJobStateCoversTheStage` prüft, dass jede dieser Datenarten
  vorhanden ist; `TestMigration00056LibraryDeleting` prüft den Schritt von `loeschen.sql` aus.
- `trailer-aufloesung.sql`: Stand nach Migration 00057 «Auflösung der Trailer» (Konzept 21 P-1, O-2:
  `trailers.size`, die Auflösung, die TMDB nennt; `NULL` heisst unbekannt). Erzeugt am 14. November 2026 aus
  `loeschen-job.sql`: Stand eingespielt, mit `store.Open` migriert, dann per SQL dem Film «Slouchcat Test AC3 51»
  einen TMDB-Trailer (`de`, offiziell, `size` 1080), einen YouTube-Treffer und einen manuellen Trailer (`en`,
  beide ohne `size`) gegeben und dem Film «Slouchcat Test DTS» nur einen manuellen, beide mit
  `trailer_state = found` (Stichtag 14. November 2026, 12:00 UTC). Dann `store.Dump`, kein neuer Pfad im Stand.
  `TestFrozenTrailerAufloesungStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00057TrailerSize` prüft den Schritt von `loeschen-job.sql` aus.
- `personenseite.sql`: Stand nach Migration 00058 «Angaben zu Personen» (Konzept 21 P-8, O-13, O-14:
  `people.biography` mit `biography_lang`, `birthday`, `deathday`, `place_of_birth`,
  `known_for_department`, `total_credits`, dazu `details_lang` und `details_fetched_at` des Abrufs).
  Erzeugt am 14. November 2026 aus `trailer-aufloesung.sql`: Stand eingespielt, mit `store.Open`
  migriert, dann per SQL der Person 1 eine deutsche Kurzbiografie mit Angaben (abgerufen in `de`) und
  der Person 2 eine englische als Ersatz (abgerufen in `de`, Biografie `en`) gegeben; Person 3 bleibt
  ohne Abruf (Stichtag 14. November 2026, 12:00 UTC). Die Porträts stehen noch in `w185`, wie sie der
  Lauf von `people.images` nach dem Update durch `w300` ersetzt (O-12). Dann `store.Dump`, kein neuer
  Pfad im Stand. `TestFrozenPersonenseiteStateCoversTheStage` prüft, dass jede dieser Datenarten
  vorhanden ist; `TestMigration00058PersonDetails` prüft den Schritt von `trailer-aufloesung.sql` aus.
- `meine-medien.sql`: Stand nach Migration 00059 «Meine Medien» (Konzept 21 P-9 und P-11, O-20, O-21:
  `my_media` mit einer Reihenfolge für Seitenleiste und Startseite und je einem Kästchen «Ausblenden» pro
  Ort). Erzeugt am 14. November 2026 aus `personenseite.sql`: Stand eingespielt, mit `store.Open` migriert,
  dann per SQL Radio an den Anfang gestellt, «Serien» nur in der Seitenleiste, «Hörbücher» nur auf der
  Startseite und «Podcasts» an beiden Orten ausgeblendet, «Sammlungen» auch auf der Startseite gezeigt und
  danach die Bibliothek «Anime» angelegt, die der Trigger sichtbar ans Ende stellt (Stichtag 14. November
  2026, 12:00 UTC). Dann `store.Dump`, kein neuer Pfad im Stand. `TestFrozenMeineMedienStateCoversTheStage`
  prüft, dass jede dieser Datenarten vorhanden ist; `TestMigration00059MyMedia` prüft den Schritt von
  `personenseite.sql` aus.
- `sammlungen.sql`: Stand nach Migration 00060 «Beschreibung einer Sammlung» (Konzept 21 P-10, O-18:
  `collections.description` mit `description_lang`, `details_lang` und `details_fetched_at` des Abrufs
  durch `people.details`). Erzeugt am 14. November 2026 aus `meine-medien.sql`: Stand eingespielt, mit
  `store.Open` migriert, dann per SQL der «Slouchcat Test Collection» eine deutsche Beschreibung (auf
  Deutsch gefragt) und der «Slouchcat Test HDR Collection» die englische als Ersatz (auf Deutsch gefragt)
  gegeben, Abruf am 14. November 2026, 12:00 UTC. Dann `store.Dump`, kein neuer Pfad im Stand.
  `TestFrozenSammlungenStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00060CollectionDetails` prüft den Schritt von `meine-medien.sql` aus.
- `sprachgeruest.sql`: Stand **vor** Migration 00061 «Profile ohne festen Sprachcode» (Konzept 22 Stufe 1,
  ADR 0033: der Neubau von `profiles` ohne `CHECK` auf `language` und `max_rating`). Erzeugt am
  15. November 2026 aus `sammlungen.sql` (Stand nach 00060): Stand eingespielt, ohne Migration, dann per SQL
  ein drittes Profil «Kind» angelegt, das jede Spalte von `profiles` nutzt (PIN, Offline-PIN, Stufe 6,
  Limits, Akzent, eigene Metadaten-Sprache `en`, Ton- und Untertitelsprachen, nur Bibliothek 1), dazu ein
  Fortschritt, ein Merklisten-Eintrag, zwei Downloads (einer des Hauptprofils, einer von «Kind»), eine
  Auto-Download-Regel, das zweite Gerät auf «Kind» und ein Ereignis im Aktivitätsprotokoll (Stichtag
  15. November 2026, 12:00 UTC). Dann `store.Dump`, kein neuer Pfad im Stand.
  `TestFrozenSprachgeruestStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00061ProfilesOpenLanguage` prüft den Neubau von diesem Stand aus (Fremdschlüssel, Sicht,
  Indizes, Trigger, ein Profil mit `ja` und Stufe 13, alle übrigen `CHECK`).
- `freigabelaender.sql`: Stand **vor** den Migrationen von Konzept 22 Stufe 3 «Freigabeländer» (ab 00062,
  ADR 0034: Mindestalter statt FSK-Stufe, Spaltenumbau von `items` und `libraries`, Neubau von `accounts`
  und `invitations`). Erzeugt am 15. November 2026 aus `sprachgeruest.sql` nach Migration 00061: Stand
  eingespielt und migriert, dann per SQL Freigaben jeder Herkunft gesetzt (TMDB aus DE 12, aus US 16 und 12,
  aus GB 0, TVDB aus US 16 an der «Slouchcat Test Show» samt abgeleiteten Stufen von Staffel und Folgen, von
  Hand 6 mit Sperre, aus der NFO 16, TMDB 18 unter einer Sperre, «Slouchcat Test Unrated» ohne Freigabe),
  Standardfreigabe 6 der Hörbuch-Bibliothek, ein Gastkonto `frozen-guest@example.test` (Obergrenze 12, nur
  Bibliothek 1, Grenzen für Bitrate, Höhe und Streams) mit Hauptprofil «Gast», eine eingelöste und eine
  offene Einladung (Stufe 6, Bibliotheken 1 und 2), ein Ereignis des Gastkontos im Aktivitätsprotokoll und
  das Freigabeland CH (Stichtag 15. November 2026, 12:00 UTC). Dann `store.Dump`, kein neuer Pfad im Stand.
  `TestFrozenFreigabelaenderStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist; die
  Migrationstests der Stufe 3 prüfen den Umbau von diesem Stand aus.
- `ordner-metadaten.sql`: Stand **vor** Migration 00065 (Konzept 24 Stufe 2, ADR 0036: Metadaten je
  Ordner, Heimatordner `items.root_id`). Erzeugt am 16. November 2026 aus `freigabelaender.sql` nach
  Migration 00064: Stand eingespielt und migriert, dann per SQL ein zweiter Serienordner
  `/media/frozen/TV2` (Kennung 5) in der Bibliothek «Serien», darin eine Staffel 2 der «Slouchcat Test
  Show» mit einer Folge, deren Datei älter ist als jede Datei der Staffel 1 (die Serie liegt damit in
  beiden Ordnern, ihr Heimatordner ist 5), eine vermisste, noch ältere Datei der «Slouchcat Test Intro
  Show» im zweiten Ordner (zählt nicht) und eine zweite Abweichung in `library_metadata` (Bibliothek
  «Filme», nur Sprachen `fr`, `en`; die der «Serien» mit Sprachen und Bildern stammt aus den früheren
  Ständen). Dann `store.Dump`, kein neuer Pfad ausser `/media/frozen/TV2`.
  `TestFrozenOrdnerMetadatenStateCoversTheStage` prüft, dass jede dieser Datenarten vorhanden ist;
  `TestMigration00065RootMetadata` prüft die Migration von diesem Stand aus.
- `wuensche.sql`: Stand **nach** der letzten Migration von Konzept 25 «Wünsche über Seerr» (00066 bis
  00081). Erzeugt am 18. November 2026 aus `ordner-metadaten.sql`: Stand eingespielt, mit `store.Open`
  bis 00081 migriert, dann per SQL nur erfundene Daten (TMDB-Kennungen ab 900001, Adressen unter
  `example.test`, kein Schlüssel und kein Token; der Hash des Webhooks ist ein Platzhalter): Seerr-
  Verbindung und Wünsche eingeschaltet (`seerr.url` = `http://seerr.example.test:5055`, ohne
  API-Schlüssel), vier Seerr-Benutzer (Eigentümer als Admin, genau ein gemeinsamer Benutzer, der eigene
  Benutzer des Gastkontos mit Kontingenten, ein verschwundener), die Zuordnung beider Konten (verknüpft
  und angelegt), ein eigenes Limit des Gastkontos, Wunschrechte für Gastkonto, Profil «Original» und
  «Gast» sowie eine Einladung mit eigenem Limit, drei Zeilen im Seerr-Protokoll, vier Titel ausserhalb
  der Bibliothek in `external_titles` mit Texten und einem skalierten Bild, acht Wünsche in allen acht
  Zuständen (eine Serie teilweise da mit Staffel 1 verfügbar und Staffel 2 in Arbeit, die «Slouchcat
  Test Download Show» verfügbar am Bibliothekstitel, ein Wunsch aus Seerr, ein Fehlschlag wegen
  Kontingent), Anfragende mit Besitzer und Mitwünschenden, Ereignisse, Benachrichtigungen der fünf
  Wunscharten und zwei Zustellungen, vier Spotlight-Einträge (TMDB, nur TVDB, mit IMDb), der
  Serienkatalog der «Slouchcat Test Download Show», Profil-Tags (einer eigen) und Wunsch-Tags in drei
  Zuständen, Fortschritt von Radarr und Sonarr, eine zwischengespeicherte Entdecken-Seite, die
  Startseitenreihe «wishes» (von 00079) und ein Webhook der Art `seerr` mit einem Ereignis (Stichtag
  17. November 2026, 12:00 UTC, in der Zählung der früheren Stände). Dann `store.Dump`, kein neuer Pfad
  im Stand. `TestFrozenWuenscheStateCoversTheConcept` prüft, dass jede dieser Datenarten nach den
  späteren Migrationen vorhanden ist, und zählt die Zeilen der Wunschtabellen.
- `android.sql`: Stand nach Stufe 1 von Konzept 27 (Migrationen 00082 bis 00085): `wuensche.sql` bis 00085
  migriert, dazu erfundene Zeilen der Android-Apps: ein Handy (`Pixel 9`, App-Sitzung) und ein Fernseher
  (`Wohnzimmer`, Gerätesitzung), beide ohne Ablauf und mit benannter Gerätezeile, neben den Browser-Sitzungen
  von vorher; ein offener Kopplungsgutschein der App-Sitzung (nur der Hash); das Push-Abo des Handys über die
  Push-Weiterleitung und die Meldung `device_linked` per E-Mail und per Push mit `pushed_to` (Stichtag
  21. November 2026, 12:00 UTC). Dann `store.Dump`. `TestFrozenStatesMigrate` prüft mit `frozenAndroidCoversTheStage`, dass jede
  dieser Datenarten nach den späteren Migrationen vorhanden ist.
- `livetv.sql`: Stand nach Stufe 1a von Konzept 28 (Migrationen 00087 bis 00090): `android.sql` bis 00090
  migriert, dazu erfundene Zeilen von Live-TV: geänderte Einstellungen, drei Quellen (M3U-Adresse mit
  Zugangsdaten, Kopfzeile und Ursprung der Verwaltung; Einzelstrom in «Zugang prüfen»; ausgeschaltetes
  Xtream-Panel mit fehlgeschlagenem Import und abweichendem Host), drei Importläufe mit Einträgen, Sender
  aktiv, ausgeschaltet, verschwunden und gelöscht (Grabstein), ein Sender mit eigener Logo-Adresse, Sperren
  und Kategorien, Senderquellen in den Zuständen ok, failing, local_not_allowed, unknown und drm mit
  gespeicherten Parametern, Favoriten und «Zuletzt gesehen», zwei beendete Live-Sitzungen mit Einstellungen,
  Schauzeit je Viertelstunde und das Diagnoseprotokoll; das Recht «Live-TV» an Konten, Profilen und einer
  Einladung. Jedes Geheimnis trägt den Platzhalter `v0:` einer Sicherung ohne Geheimnisse (RD-08), jeder
  Host liegt unter `.invalid` (Stichtag 29. November 2026). Entstanden mit `slouchcat dump` nach den
  Zeilen. `TestFrozenStatesMigrate` prüft mit `frozenLiveTVCoversTheStage`, dass jede dieser Datenarten
  nach den späteren Migrationen vorhanden ist.
- `livetv-gruppen.sql`: Stand nach Stufe 1b von Konzept 28 (Migration 00092): `livetv-heimnetz.sql` bis 00092
  migriert (die Übernahme legt die Gruppen «Nachrichten» und «Sport» der M3U-Quelle an), dazu erfundene Zeilen
  der Senderverwaltung: «Nachrichten» von Hand in «Schweiz» umbenannt (Name gesperrt), eine eigene sichtbare
  Gruppe mit drei Sendern von Hand und eine eigene verborgene mit dem ausgeschalteten Sender, ein Sender mit
  gesperrten Gruppen, ein Grabstein einer Zusammenführung (`merged_into`), ein Paar «Kein Duplikat», ein
  eigenes Logo (`logo_mode = upload` mit Sperre `logo`), die Aktualisierung nach Zeitplan zweier Quellen (alle
  6 Stunden um 03:00, das ausgeschaltete Xtream-Panel alle 12 Stunden) und drei Läufe der zurückgehaltenen
  Liste: zurückgehalten wegen Umbenennungen, danach `apply_held`, der jüngste zurückgehalten wegen fehlender
  Senderquellen mit der Quelle im Zustand `held` (Stichtag 30. November 2026, 12:00 UTC). Entstanden mit
  `slouchcat dump` nach den Zeilen. `TestFrozenStatesMigrate` prüft mit `frozenLiveTVGruppenCoversTheStage`,
  dass jede dieser Datenarten nach den späteren Migrationen vorhanden ist.
- `livetv-programm.sql`: Stand nach Stufe 2 von Konzept 28 (Migrationen 00093 bis 00095): `livetv-gruppen.sql`
  bis 00095 migriert, dazu erfundene Zeilen der Programmzeitschrift in `slouchcat.db` (`epg.db` wird nie
  eingefroren, sie wird neu aufgebaut, ADR 0049): drei EPG-Quellen (`url` mit dem Platzhalter `v0:` und einem
  festen Ziel im Heimnetz, `file` zurückgehalten, `xtream` des ausgeschalteten Panels fehlgeschlagen), fünf
  Läufe (`ok`, `unchanged`, `held`, `failed`), die Zuordnungen über `tvg-id`, von Hand mit Verschiebung, über
  die Xtream-Kennung mit Verschiebung aus der Liste und verwaist sowie «bewusst ohne», die Einstellungen des
  Programms (3 Tage, 48 Stunden, ohne Sendungsbilder), das Angebot einer Liste (`epg_offer_site`), vier
  Erinnerungen (offen, gesendet, verworfen, einer verschobenen Sendung gefolgt), die drei Glocken-Arten der
  Stufe 2 mit ihrem Block `live`, zwei Zustellungen des Ereignisses `live_reminder` (eine mit `pushed_to`),
  der Schalter `live_notify_titles` eines Profils und ein Push-Kanal des Gastkontos mit `live_reminder`
  (Stichtag 30. November 2026, 18:00 UTC). Entstanden mit `store.Dump` nach den Zeilen (der Push-Kanal als
  Zeile im Stand nachgetragen). `TestFrozenStatesMigrate` prüft mit `frozenLiveTVProgrammCoversTheStage`,
  dass jede dieser Datenarten nach den späteren Migrationen vorhanden ist.
- `livetv-empfang.sql`: Stand nach Stufe 3 von Konzept 28 (Migrationen 00096 und 00097): `livetv-programm.sql` bis
  00097 migriert (am 30. November 2026 von 00096 nachgezogen, solange keine Version die Stufe 3 enthielt, wie beim
  Stand der Stufe H; neu sind nur der Eintrag 97 und `live_channel_checks`. Den Schritt von 00096 auf 00097, wie ihn
  dev macht, prüft `TestMigration00097LiveCheckInterval`), dazu erfundene Zeilen des Empfangs: zwei Zeitpläne («Fiktiv-Abends» in `Europe/Zurich` mit einem
  Fenster über Mitternacht am Wochenende, «Fiktiv-Nacht» in UTC bis 24:00), je ein Sender jeder Strategie
  (dauerhaft, zeitgesteuert auf «Fiktiv-Abends», automatisch, «bei Bedarf» als Ausnahme), der Schalter
  «Vorladen für Sender dieser Quelle» einer Quelle an, die Einstellungen weg vom Werkszustand (Vorgabe
  zeitgesteuert auf «Fiktiv-Nacht», Vorladen global aus, 2 je Richtung, höchstens 6, «automatisch» 5 ohne
  Favoriten, Prüfungen alle 6 Stunden, seit 00097 nicht mehr der Werkswert 24, und der übrigen Sender), das Protokoll jeder Ereignisart der Stufe 3,
  die ein Lauf schreibt (`deferred`, `resume_failed`, `resumed`, `quarantine`, `source_switched` als Ersatz und
  Rückkehr nur mit dem Host, `frozen`, `no_audio`, `still_picture`, `check_ok`, `check_failed`), die letzte Prüfung
  von drei Sendern mit je einem der drei Gründe (`live_channel_checks`) und die drei
  Meldungen des Empfangs als Zustellungen des Ereignisses `errors` (Ausfall, zurückgestellt, nach dem Start).
  Zurückgestellt, Quarantäne und Ruhen sind flüchtig (Z-9): Nur das Protokoll hält sie fest. Stichtag 1. Dezember 2026,
  06:00 UTC. Entstanden mit `store.Dump` nach den Zeilen. `TestFrozenStatesMigrate` prüft mit
  `frozenLiveTVEmpfangCoversTheStage`, dass jede dieser Datenarten nach den späteren Migrationen vorhanden ist.
- `livetv-timeshift.sql`: Stand nach Stufe 4 von Konzept 28 (Migration 00098): `livetv-empfang.sql` bis 00098
  migriert (der Schalter «Timeshift» so, wie die Migration ihn setzt: Konto des Administrators und seine Profile ohne
  Altersgrenze an, Gastkonto mit Altersgrenze 12 aus), dazu erfundene Zeilen des persönlichen Timeshift: das Profil
  «Original» mit «Live-TV», aber ohne «Timeshift», die eingelöste Einladung mit «Timeshift», die Einstellungen weg vom
  Werkszustand (Höchstdauer 120 Minuten, Deckel 30 GB), der Speicherort «Timeshift» unter dem Cache mit Markerkennung,
  Dateisystem, Gerätenummer, Reserve (5 GB, 5 %), Werksdeckel und dem Zustand «fast voll» sowie ein früherer Ort, der
  noch aufzuräumen ist (`live_storage_cleanup`). Puffer selbst liegen nie in der Datenbank. Stichtag 2. Dezember 2026,
  06:00 UTC. Entstanden mit `slouchcat dump` nach den Zeilen. `TestFrozenStatesMigrate` prüft mit
  `frozenLiveTVTimeshiftCoversTheStage`, dass jede dieser Datenarten nach den späteren Migrationen vorhanden ist.
- `livetv-aufnahmen.sql`: Stand nach Stufe 5 von Konzept 28 (Migration 00099): `livetv-timeshift.sql` bis 00099
  migriert (der Schalter «Aufnahmen» so, wie die Migration ihn setzt), dazu erfundene Zeilen der privaten Aufnahmen:
  das Profil «Original» mit «Live-TV», aber ohne «Aufnahmen», das Kontingent des Kontos (100 GB) und der eingelösten
  Einladung (10 GB, mit «Aufnahmen»), die Einstellungen der Aufnahmen weg vom Werkszustand (Vorlauf 3, Nachlauf 15,
  Vorschlag 30 Tage, Sofortaufnahme 6 h, Aufwärmen 45 s, Höchstzahl 4, Kontingent 50 GB), der Speicherort
  «Aufnahmen» `/recordings` mit Grenze 2 TB und ein früherer Ort `read_only`, eine fertige Einzelaufnahme mit zwei
  Teilen an beiden Orten, einer Lücke, einer Untertitelspur ausserhalb des TS, Fortschritt und «behalten», eine
  Sofortaufnahme, die beim Stoppen des Servers lief (offener Teil, Zustand `recording`), ein Termin des Kinds
  (`owner_age_limited`, Warnung), ein durch Zusammenführen abgesagter Termin, eine fehlgeschlagene Aufnahme
  (`storage_missing`), eine Zeile in Löschung ohne Profil und die Glocke «fertig», «vom Hauptprofil gelöscht» und
  «PIN geändert». Titel und Sender erfunden, keine Datei. Stichtag 3. Dezember 2026, 06:00 UTC. Entstanden mit
  `store.Dump` nach den Zeilen. `TestFrozenStatesMigrate` prüft mit `frozenLiveTVAufnahmenCoversTheStage`, dass jede
  dieser Datenarten nach den späteren Migrationen vorhanden ist.
- `livetv-serien.sql`: Stand nach Stufe 6 von Konzept 28 (Migration der Regeln, beim Erzeugen 00100):
  `livetv-aufnahmen.sql` bis zur Migration der Regeln migriert, dazu erfundene Zeilen der Serien- und wiederkehrenden
  Aufnahmen: eine Serie auf «Fiktiv Eins» mit «Behalte die letzten 5», eine Serie auf allen Sendern mit allen Filtern
  (Zeitfenster über Mitternacht, Montag bis Freitag, nur Erstausstrahlungen, Folgenangaben aus `onscreen` und
  Untertitel) und Frist 30 Tage, eine wiederkehrende Regel auf «Fiktiv Zwei» mit N 2, die ruhende Regel des Kinds, eine
  Serie, deren Sender gelöscht ist (`channel_gone`), das Folgengedächtnis mit allen vier Systemen sowie Termine und
  Aufnahmen der Regeln: geplant mit Schlüssel `ext:`, aufgenommen mit `ns:`, wiederkehrend aufgenommen und geplant,
  ausgelassen, fehlgeschlagen mit zurückgegebenem Schlüssel `r:<id>`, eine Aufnahme einer mit «behalten» beendeten
  Regel (`rule_id` NULL) und der ruhende Termin des Kinds. Titel und Sender erfunden, keine Datei. Stichtag
  4. Dezember 2026, 06:00 UTC. Entstanden mit `go test -tags freeze ./internal/store -run TestFreezeLiveTVSerien`
  (`frozen_livetv_serien_gen_test.go`, `store.Dump` nach den Zeilen). Bekommt die Migration der Regeln eine andere
  Nummer (Stufe 5 bringt beim Einmergen ihre eigene 00100, die Regeln werden dann 00101), wird der Stand mit demselben
  Befehl neu erzeugt; die Zeilen hängen nicht an der Nummer. `TestFrozenStatesMigrate` prüft mit
  `frozenLiveTVSerienCoversTheStage`, dass jede dieser Datenarten nach den späteren Migrationen vorhanden ist.
