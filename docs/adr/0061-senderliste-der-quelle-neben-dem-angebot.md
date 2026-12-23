# ADR 0061: Senderliste der Quelle neben dem Angebot

- Status: **angenommen** (16. Dezember 2026, Marcos Auftrag zur Senderverwaltung für grosse Quellen und seine
  Antworten zum Mockup, `docs/planning/mockups/31-live-tv-senderverwaltung/NOTIZEN.md`, «Marcos Antworten»).
  Gebaut ab Paket 14.1 auf dem Zweig `claude/fernsehen-paket-1`, noch nicht abgenommen.
- **Teilweise ersetzt durch [ADR 0063](0063-kanalliste-gleich-fernsehen.md)** (22. Dezember 2026): Entscheid 3 (Wahl,
  Ziel, Ausnahmen), aus Entscheid 4 der Schutz von «Übernehmen» und das Wegfallen leerer Gruppen, Entscheid 7. Ein
  Abgleich bringt keine Kanäle mehr von selbst ins Angebot. Das übrige Datenmodell gilt weiter.
- Quelle: Konzept `docs/planning/31-live-tv/README.md`, Abschnitt 20.3 (Paket 14), vor allem 20.3.2
  «Datenmodell» und 20.3.3 «Übergang von heute».
- Ergänzt [ADR 0059](0059-live-tv-ein-empfang-im-server.md): Was dort für Sender gilt, gilt für das Angebot
  (`live_channels`). Die übrigen Entscheide von ADR 0059 und [ADR 0060](0060-pause-im-live-tv-ueber-den-server.md)
  bleiben.
- Harte Regeln, die es berührt: 1 (Codegen), 2 (Gedanke «eine Tür», für die Fernsehtabellen nicht vorgeschrieben),
  5 (Migration nur vorwärts, eingefrorener Stand `testdata/db/fernsehen-13.sql`), 10 (keine Geheimnisse in Logs),
  12 (Entscheid im Server). Keine Regel in CLAUDE.md ändert sich.
- Messwerte: keine. Das Messverbot des Auftrags gilt weiter; alle Grössen sind gerechnet.

## Kontext

Bis Paket 13 wurde jeder Eintrag einer Liste oder eines Xtream-Zugangs beim Abgleich ein Sender mit Nummer und
Gruppe. `disabledGroups` schaltete neue Sender einer Gruppe nur aus. Marcos Test auf dev mit einer Quelle von
rund 25 000 Sendern in 470 Gruppen ergab 25 000 Zeilen in `live_channels`, Logo-Abrufe und Programmdaten für
alle eingeschalteten und hunderte Gruppen, die er von Hand hätte ausschalten müssen. Sein Satz: «Ich benötige
einen Bruchteil aller Kanäle.»

Das freigegebene Mockup trennt darum die **Senderliste** einer Quelle (alles, was die Quelle liefert) vom
**Angebot** (was die Zuschauer sehen). Ins Angebot kommt nur, was Marco in der Senderliste wählt oder markiert
und übernimmt.

## Entscheid

1. **Eigene Tabellen für die Senderliste.** `live_source_entries` hält jeden Eintrag einer Quelle mit den Werten
   der Quelle, `live_source_groups` ihre Gruppen. `live_channels` bleibt genau das Angebot. Ein Sender im Angebot
   zeigt mit `entry_id` auf seinen Eintrag (eindeutig; `NULL` beim Sender einer einzelnen Adresse); ein Eintrag,
   der nach 14 Tagen fehlend gelöscht wird, nimmt seinen Sender mit.
2. **Werte der Quelle zweimal.** Name, Kennungen, Logo- und Strom-Adresse (verschlüsselt wie bisher, K31-S-01)
   stehen auf dem Eintrag und auf dem Sender. Katalog, Strom, HLS, Logo-Job, Programmdaten, Favoriten, Nachbarn
   und Nummern lesen weiter nur `live_channels`. Der Abgleich hält beide in derselben Transaktion gleich.
3. **Gruppen der Quelle tragen Wahl und Ziel.** `chosen` heisst «neue Einträge kommen ins Angebot»; `group_id`
   ist die Gruppe der Zuschauer, in die neue Sender kommen, `group_name` der Name, mit dem der Server sie wieder
   anlegt, wenn sie gelöscht ist. Ausnahmen («gewählt, aber dieser nicht») und «teils markiert» werden gezählt,
   nie gespeichert.
4. **`live_groups.source_title` entfällt**, dafür `origin_source_id` (Herkunft, `NULL` = von Hand angelegt).
   Eine Gruppe, deren `source_title` nach der Migration 00108 zu keiner Gruppe einer Quelle passt (etwa weil
   ihr kein Sender mehr gehört), bekommt `origin_source_id = NULL`: Sie gilt als eigene Gruppe und fällt auch
   leer nie von selbst weg.
   `live_sources.disabled_groups` entfällt, dafür `list_version` (Schutz von «Übernehmen» gegen einen Abgleich
   dazwischen) und `sync_report` (Ergebnis des letzten Abgleichs).
5. **Aus dem Namen abgeleitet** werden Präfix, Qualität und Ersatzsender beim Abgleich gespeichert, mit der
   Fassung der Regeln in `derived`. SQLite kennt keine regulären Ausdrücke: Nach der Migration und nach jeder
   Änderung der Regeln füllt der Server beim Start alle Einträge mit älterer Fassung in Portionen von 500
   (`server/internal/live/derive.go`). Der Vorschlag für einen Gruppennamen wird beim Lesen gerechnet, nie
   gespeichert; der Browser rechnet nichts davon nach.
6. **Übergang ohne Verlust** (Migration 00108): Jeder heutige Sender bleibt im Angebot, mit Nummer, Gruppen,
   Platz, Ein/Aus, Bereithalten, Zuordnung und Favoriten. Jeder Sender einer Liste oder eines Zugangs wird ein
   Eintrag. Gruppen aus `disabledGroups` sind nicht gewählt, ihre Sender bleiben im Angebot (Konzept 20.3.12,
   Punkt 2).
7. **Bis Paket 14.2** schreibt der Abgleich Einträge und, wie bisher, für jeden Eintrag einen Sender; neue Sender
   einer nicht gewählten Gruppe kommen ausgeschaltet. `disabledGroups` beim Anlegen und Ändern heisst «nicht
   gewählt», `LiveSource.disabledGroups` nennt die nicht gewählten Gruppen. Der Vertrag ändert sich in 14.1 nicht.

## Verworfen

| Variante | Grund |
|---|---|
| B: Zustand «im Angebot» auf der Senderzeile (`offered`) | jede Stelle der Zuschauer (rund 25 Abfragen und der Katalog) bräuchte die Bedingung; eine vergessene macht einen Sender ausserhalb des Angebots sichtbar oder abspielbar. Logo-Job und Programmdaten bräuchten sie ebenfalls, und 24 000 Zeilen hätten keine Nummer |
| Ausnahmen als eigenes Feld oder eigene Tabelle | folgen aus Wahl der Gruppe und Angebot; ein gespeichertes Feld könnte davon abweichen (NOTIZEN) |
| Abgeleitete Werte in SQL rechnen | SQLite hat keine regulären Ausdrücke; die Regeln stünden zweimal, in SQL und in Go |
| Ziel neuer Sender weiter über einen Titel, der über alle Quellen eindeutig ist | zwei Quellen mit derselben Gruppe teilten ein Ziel, ohne es zu wollen; der Filter «Herkunft» und das Wegfallen leerer Gruppen brauchen die Quelle |

## Folgen

- **Grösse** [gerechnet]: Eine Quelle mit 25 000 Einträgen hält ebenso viele Zeilen in `live_source_entries`,
  dazu das Angebot ein zweites Mal in `live_channels`; nach dem Aufräumen ist das Angebot ein Bruchteil. Indexe:
  eindeutig `(source_id, source_key)` für den Abgleich und das Lesen einer ganzen Senderliste, `(source_group_id)`
  für die Zahlen je Gruppe, `live_channels (entry_id)` eindeutig, `live_source_groups (group_id)` für Ziel und
  Umbenennen.
- **Abgleich:** schreibt nur geänderte Zeilen, jetzt in zwei Tabellen und in einer Transaktion.
- **Migration 00108 auf Marcos dev-Instanz:** kopiert rund 25 000 Zeilen und baut `live_groups` neu, in einer
  Transaktion; die Dauer ist nicht gemessen. Davor sichert der Server die Datenbank mit `VACUUM INTO`.
- **Favoriten** gehen verloren, wenn ein Sender aus dem Angebot genommen wird (Konzept 20.3.12, Punkt 3); eigener
  Name und Zuordnung von Hand bleiben auf dem Eintrag (`kept_*`).
- Nicht gemessen: Dauer von Migration, Abgleich und Nachfüllen bei 25 000 Einträgen; wie gut die Regeln für
  Präfix, Qualität und Ersatzsender auf echte Listen passen (Versuche gegen echte Quellen sind verboten).
