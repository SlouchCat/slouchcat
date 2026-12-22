# ADR 0063: Was in einer Kanalliste liegt, ist im Fernsehen

- Status: **gebaut, noch nicht abgenommen** (22. Dezember 2026, Zweig `claude/kanaele-hinzufuegen`). Freigegeben hat
  Marco das Konzept am 22. Dezember 2026 («Konzept freigeben»), beauftragt am selben Tag («Bauen und auf dev»).
- Quelle: Konzept `docs/planning/34-kanaele-hinzufuegen.md`, Frage 43, Entscheide W-1 bis W-5.
- Ersetzt Teile von [ADR 0061](0061-senderliste-der-quelle-neben-dem-angebot.md): Entscheid 3 (Wahl, Ziel und
  Ausnahmen der Gruppen einer Quelle), den Schutz von «Übernehmen» und das Wegfallen leerer Gruppen aus Entscheid 4
  sowie Entscheid 7. Die Tabellen, die doppelt gehaltenen Werte, die abgeleiteten Werte und die Migration 00108
  gelten weiter.
- Harte Regeln, die es berührt: 1 (Codegen), 5 (Migration 00118 nur vorwärts, eingefrorener Stand davor),
  6 (Logo als `http.Handler`), 7 (alle neuen Operationen `admin`), 8 (Tastaturtests), 10 (Logo-Adressen nie im
  Vertrag oder in Logs), 13 (`sites.txt`). Keine Regel in CLAUDE.md ändert sich.
- Messwerte: keine.

## Kontext

ADR 0061 trennte die Senderliste einer Quelle vom Angebot. Das hielt grosse Quellen klein, verlangte vom Betreiber
aber vier Stationen und fünf Begriffe: Quelle anlegen, Senderliste übernehmen, Gruppen ordnen, Programmdaten zuordnen,
dazu Angebot, «gewählt», «teils markiert» und «Ausnahme». Marco am 22. Dezember 2026: «Ich bin noch nicht zufrieden wie
ich Kanäle hinzufügen soll. Es ist mir zu kompliziert.»

## Entscheid

1. **Eine Regel für alles, was gespeichert wird:** Was in einer Kanalliste liegt, ist im Fernsehen, was in keiner
   liegt, ist es nicht. Das gilt für jeden Weg, der Listen ändert, auch unter «Alle Kanäle». Eine Kanalliste ist eine Zeile in `live_groups`, ein Kanal im Fernsehen eine Zeile in
   `live_channels`. Zuschauer, Favoriten, Aufnahmen und Apps lesen dieselben Tabellen wie vorher.
2. **Eine Operation speichert** (`saveLiveLists`), in einer Transaktion: Listen anlegen, umbenennen, ausblenden, ordnen
   und löschen, Kanäle hinein und heraus, Zuordnungen von Hand, Ende des Entwurfs. Mit `dryRun` nennt sie nur, was
   wegfällt. Der Browser schickt ausdrücklich, was entfernt wurde; was er nicht nennt, bleibt. Aus dem Fernsehen fällt
   nur, wem diese Anfrage die letzte Liste nimmt.
3. **Ein Entwurf je Quelle, die noch nie gespeichert wurde** (`live_sources.setup`). Er enthält keine Adressen und
   keine Zugangsdaten. Verwerfen löscht die Quelle; das geht nie bei einer gespeicherten.
4. **Ein Abgleich bringt nichts von selbst ins Fernsehen** (W-2). Er meldet neue Einträge; die Verwaltung zeigt sie mit
   Link in die Kanallisten. Migration 00118 setzt `live_source_groups.chosen` überall auf 0. Die Spalte und die
   anderen Spalten der alten Wahl bleiben in der Datenbank, der Code liest `chosen` nicht mehr.
5. **Ein Weg statt zwei** (W-1): Die Seite Senderliste einer Quelle, der Reiter «Gruppen» samt «Sender ordnen» und das
   Hinzufügen von Kanälen im Quelldialog sind entfernt, mit ihren Operationen im Vertrag. Alte Adressen führen auf den
   Reiter «Kanallisten».
6. **Ausgeschaltete Kanäle** (Entscheide des Koordinators im Bau): Ein ausgeschalteter Kanal, der in keiner Liste
   liegt, geht an, wenn er in eine Liste gelegt wird. Ein Kanal in einer Liste, den jemand von Hand ausgeschaltet
   hat, bleibt aus, auch wenn er in eine weitere Liste kommt.

## Verworfen

| Variante | Grund |
|---|---|
| Senderliste und Gruppen als «Erweitert» behalten | zwei Wege für dasselbe wären wieder kompliziert (W-1) |
| Gewählte Gruppen folgen weiter der Quelle | brächte Kanäle ins Fernsehen, die in keiner bewusst gefüllten Liste stehen (W-2) |
| Kanäle einer gelöschten Liste bleiben in «Alle» | widerspräche der Regel aus Entscheid 1 (W-5) |
| Einzelne Operationen je Änderung | ein Abbruch dazwischen liesse halbe Listen zurück; die Fakten vor dem Speichern gälten nicht für das Ganze |
| Ganze Listen statt Änderungen schicken | ein alter Stand im Browser löschte, was inzwischen dazukam |

## Folgen

- **Bestehende Installationen:** Jede Gruppe ist mit ihren Kanälen eine Kanalliste. Kanäle ohne Gruppe bleiben sichtbar
  in «Alle»; die Verwaltung zeigt sie unter «Ohne Liste» und räumt nichts von selbst auf.
- **Keine Ausnahme von der Regel:** Auch «Aus Kanalliste …» unter «Alle Kanäle» und die Kanallisten im Dialog eines Kanals
  speichern über `saveLiveLists`, nach demselben Dialog «Was wegfällt». Wer dort die letzte Liste verliert, fällt aus dem
  Fernsehen; der Kanal einer einzelnen Adresse ist danach ausgeschaltet. `updateLiveChannel` (`groupIds`) und
  `updateLiveChannels` (`removeGroupId`) lehnen mit 422 `last_list` ab, was einem Kanal die letzte Liste nähme, und ändern
  dann nichts. Kanäle, die schon vorher in keiner Liste lagen, bleiben unberührt.
- **Nummern:** Neue Kanäle kommen hinter die letzte vergebene Nummer. Die Nummer der Quelle (`tvg-chno`) zählt nicht mehr.
- **Vertrag 1.62.0:** Entfernt sind nur Operationen der Verwaltung (`x-visibility: admin`). Keine Operation mit
  `x-clients` ändert sich; die Apps laufen unverändert weiter.
- **Nicht mehr da:** Sammelaktionen über viele Listen zugleich (ausblenden, löschen, an einen Platz verschieben). Das
  Papier streicht den Reiter; wer Hunderte Listen hat, ändert sie einzeln.
- Nicht gemessen: Dauer des Speicherns und der Suche bei grossen Quellen.
