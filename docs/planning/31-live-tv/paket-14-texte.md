# Paket 14.T: Schlüsselkarte der Texte

Alle neuen Texte der Senderverwaltung für grosse Quellen (Plan 20.3.8, Mockup
`docs/planning/mockups/31-live-tv-senderverwaltung/`) stehen in `web/src/locales/de.json`, `en.json` und
`de-DE.json` unter `admin.tv.*`. Bestehende Schlüssel sind unverändert.

## Regeln für die Bauenden

- Zahlen formatiert i18next über `{{count, number}}` und `{{…, number}}` mit `intlLocale` (de-CH). Kein
  Trennzeichen von Hand.
- Sendernummern stehen ohne Formatierung als `{{number}}`, `{{from}}`, `{{to}}`. Den Wert als Zeichenkette
  oder Zahl übergeben; er erscheint ohne Tausendertrennzeichen.
- Prozente: `{{percent}}` als ganze Zahl übergeben; Leerzeichen und Zeichen % stehen im Text.
- Plural über `count` (`_one`, `_other`). Wo ein Satz eine zweite Zahl mit eigener Mehrzahl braucht, steht
  diese als eigener Schlüssel und kommt als fertiger Text in den Platzhalter (etwa `{{channels}}`,
  `{{groups}}`, `{{kept}}`, `{{slots}}`).
- Teile in Reihe: `format.separator` (« · ») für Zeilen mit Punkt, sonst der genannte `…Separator`-Schlüssel.
- Namen in Guillemets: `admin.tv.quoted` (`«{{name}}»`, de-DE „…“, en "…").
- Schliessen, Abbrechen, Speichern: `common.close`, `common.cancel`, `common.save`.

## Seiten und Schlüsselgruppen

| Seite (Plan 20.3.8) | Gruppe | Inhalt |
|---|---|---|
| Quellen (`SourcesTab`) | `admin.tv.sources.*` | Leitsatz, Spalten, «n von m im Angebot», gewählt / teils markiert, neue Gruppen und Sender, Art, Abgleich läuft, letzter Abgleich (`when.*`), Knöpfe «Senderliste», «Abgleichen» |
| Ergebnis des Abgleichs (an der Quelle und im Kopf der Senderliste) | `admin.tv.syncReport.*` | Kopf (geplant oder von Hand), Teile mit Plural, «nichts Neues», «Neue zeigen», Schliessen-Name, Ansage |
| Quelle hinzufügen und bearbeiten (`SourceDialog`, `FirstChannel`) | `admin.tv.sourceForm.*` | Prüfung, «n Sender in m Gruppen», Wahl `take.*` mit Vorwahl ab `{{threshold}}`, «Hinzufügen und auswählen», Zeile «Senderliste» beim Bearbeiten, Dialog nach «Alles übernehmen» (`done.*`) |
| Senderliste: Kopf | `admin.tv.sourceList.title`, `.crumb`, `.head.*` | Titel, Zeile mit Art, Grösse, gewählten Gruppen, einzeln markierten, Hinweis beim ersten Öffnen |
| Senderliste: Gruppen links | `admin.tv.sourceList.groups.*` | Suche, «Alle / Im Angebot / Mit Neuem», Präfix, «Alle n wählen / abwählen», «Alle n Sender der Quelle durchsuchen», Zeile mit «neu», Entwurf, Ansagen |
| Senderliste: Worte einer Gruppe | `admin.tv.sourceList.words.*` | «alle, neue kommen dazu», «alle ausser n …», «n von m markiert, neue nicht» |
| Senderliste: Sender rechts | `admin.tv.sourceList.channels.*` | «Alle Gruppen», Titel, Suche, Treffer, «Alle n markieren / demarkieren», «Bei n nicht mehr «neu» zeigen», Tabelle, Zustand der Zeile, leere Liste, Ansagen |
| Senderliste: drei Wege einer Gruppe | `admin.tv.sourceList.mode.*` | Legende, «Alle Sender, ausser demarkierten», «Nur markierte», «Nichts», gemerkte Ausnahmen, Ansagen |
| Senderliste: Ausnahmen | `admin.tv.sourceList.exceptions.*` | «Ausgenommen (n)», «Wieder markieren», Rest über Filter, Ansage |
| Leiste des Entwurfs (`DraftBar`) | `admin.tv.sourceList.bar.*` | Worte (dazu, weg, Gruppen), «noch nicht übernommen», «Mehr», «Nur Änderungen zeigen», «Übernehmen …», ohne Entwurf, verworfen |
| Dialog «Übernehmen» | `admin.tv.sourceList.apply.*` | Titel, was kommt, Gruppe je gewählter Gruppe, übrige Gruppen, einzeln markierte, «Nummern ab», Hinweis Logos, nicht mehr gewählt, was wegfällt, Knopf, Toast danach |
| Fakten des Herausnehmens (Dialog «Übernehmen» und «Aus dem Angebot nehmen …») | `admin.tv.removal.*` | wer gerade schaut, was verloren geht, was gespeichert bleibt, Ausnahmen, was im Angebot bleibt |
| Filterspalte und Chips (`FacetPanel`, `ActiveFilters`) für Sender und Senderliste | `admin.tv.filter.*` | Suche, «Filter · n aktiv», Zusammenfassung, Suche im Filter, «Alle n zeigen», Chips, «Alle Filter zurücksetzen», je Filter `facets.<name>.title` und Werte |
| Lange Listen | `admin.tv.window.*` | «… dazwischen sind nicht geladen», Zeilen, «Weitere 100 laden», «Geladen: …» |
| Gruppenwahl (`ComboField`) | `admin.tv.groupPicker.*` | Platzhalter, «Neue Gruppe «…»», «Neue Gruppe …», «Keine Gruppe (nur in «Alle»)», weitere, Ansage |
| Sender (`ChannelsTab`) | `admin.tv.channelList.*` | Trefferzahl, Sortierung, «Sender hinzufügen …», Spalten, Zeile («Fehlt in der Quelle seit n Tagen», «wird geschaut»), leere Liste, «Nicht im Angebot, aber in der Senderliste …», Aufräumhinweis |
| Sender: Auswahl und Leiste (`BulkBar`) | `admin.tv.channelList.selection.*`, `.bulk.*` | «Alle n Treffer auswählen», Hinweis nach Filterwechsel, Aktionen, «Ausführen», Toasts `bulk.done.*` |
| Sender: Ablehnung an der Zeile | `admin.tv.channelList.keepWarmRefused.*` | «Bereithalten abgelehnt.» mit Quelle und Plätzen |
| Sender: Dialoge | `admin.tv.channelList.offDialog.*`, `.groupDialog.*`, `.numberDialog.*`, `.guideDialog.*`, `.takeOutDialog.*`, `.addDialog.*`, `.channelDialog.*` | Ausschalten, Zu / Aus Gruppe, Nummerieren, Programmdaten, Herausnehmen (Körper aus `removal.*`), Sender hinzufügen, Dialog des Senders |
| Gruppen (`GroupsTab`) | `admin.tv.groupList.*` | Leitsatz, Herkunft, «Eingeblendete / Ausgeblendete / Leere», Auswahl, Sammelaktionen, Namen der Knöpfe, «Verschieben …» (`move.*`), Löschen (`deleteDialog.*`) |
| Programmdaten (`GuideTab`) | `admin.tv.guidePage.*` | Kacheln, Hinweise, «Alle laden», Zustand und Fortschritt je Programmquelle, Knöpfe, Ansagen, Vorschläge |
| Unterwegs (`Underway.tsx`) | `admin.tv.underway.*` | Titel, Logos, Programmdaten je Quelle, Zeile kompakt (`sum.*`), «Einzelheiten», «Diese Sender zeigen», «Ausblenden» |
| Ablehnungen und Fehler (20.3.7) | `admin.tv.listErrors.*` | je Code oder Feld ein Satz: `not_found`, `no_source_list`, `live_list_changed`, `steps`, `filter`, `q`, `selection`, `numberFrom`, `numbers_exceed_max`, `targets`, `change`, `groupGone`, `position`. Alle Seiten nehmen dafür `listErrorText` aus `web/src/features/admin/livetv/listErrors.ts`: Ein Code mit eigenem Schlüssel bekommt seinen Satz über den Schlüssel allein, ein Feld ohne eigenen Schlüssel den allgemeinen Satz des Problems |

## Bestehende Schlüssel, die gelten (nicht neu angelegt)

| Wofür | Schlüssel |
|---|---|
| Quellen, Spaltennamen, Zustand, Aktionen | `admin.tv.list`, `admin.tv.columns.name`, `.state`, `.actions`, `.channels` |
| Bearbeiten, Entfernen einer Quelle | `admin.tv.edit`, `admin.tv.editLabel`, `admin.tv.remove.*` |
| Felder des Formulars, Xtream | `admin.tv.dialog.*`, `admin.tv.xtream.*` (auch `user`, `until`), `admin.tv.kinds.*` |
| «Ersten Sender abspielen» | `admin.tv.first.play` |
| Quelle gespeichert | `admin.tv.saved` |
| Verwerfen, Übernehmen, Vorschau rechnen, Höchstzahl der Schritte | `admin.radio.offer.bar.discard`, `.apply`, `.applying`, `.computing`, `.previewFailed`, `admin.radio.offer.limit` |
| Ein, Bereithalten, Auswahl | `admin.tv.channels.columns.enabled`, `.keepWarm`, `admin.tv.channels.enabledLabel`, `.keepWarmLabel`, `.selectLabel`, `.selectNone` |
| Einschalten, Ausschalten, (nicht) bereithalten | Leiste `admin.tv.channelList.bulk.on`, `.off`, `.warmOn`, `.warmOff`; Ansagen `admin.tv.channels.switchedOn`, `.switchedOff`, `.warmOn`, `.warmOff` |
| Zu einer Gruppe hinzufügen (Titel, Feld, Knopf) | `admin.tv.channels.groupDialog.addTitle_*`, `.group`, `.add` |
| Dialog des Senders | `admin.tv.channels.dialog.*` (Eigener Name, Nummer, `numberRange`), `admin.tv.channels.source`, `admin.tv.channels.errors.number_taken` |
| Gruppen: hinzufügen, umbenennen, Name, ausgeblendet, Pfeile, «Sender ordnen» | `admin.tv.groups.add`, `.rename`, `.remove`, `.dialog.*`, `.errors.*`, `.hiddenColumn`, `.hiddenLabel`, `.hiddenMark`, `.hiddenOn`, `.hiddenOff`, `.moveUp`, `.moveDown`, `.moved`, `.arrange`, `.tool.*` (auch `hiddenOption` für «(ausgeblendet)») |
| Gruppe löschen (eine) | `admin.tv.groups.confirm.title`, `.bodyEmpty`, `.confirm` |
| Programmdaten: Spalten, Zustände, Vorschläge | `admin.tv.guide.sources`, `.add`, `.columns.*`, `.fetch.ok`, `.fetch.failed`, `.load.running`, `.problems.*`, `.confirm`, `.other`, `.none`, `.noneLabel`, `.noSuggestions` |
| «Gruppen suchen», «Gruppen zeigen», «Alle n», «Keine Gruppe passt.» unter Gruppen | `admin.tv.sourceList.groups.search`, `.show.label`, `.show.all`, `.empty` |
| «Alle n Treffer auswählen», «Alle Treffer dieses Filters.» unter Gruppen | `admin.tv.channelList.selection.allHits`, `.allNote` |
| «Senderliste öffnen» in «Sender hinzufügen …» | `admin.tv.sourceForm.listRow.open` |
| Schliessen, Abbrechen, Speichern, Trennpunkt | `common.close`, `common.cancel`, `common.save`, `format.separator` |

## Nachtrag: Zusammenführung der drei Seiten (17. Dezember 2026)

Beim Zusammenführen von 14.5, 14.6 und 14.7 kamen Schlüssel dazu, die Platzhalter ersetzen, und
Schlüssel ohne Verwender gingen weg (in jeder Sprachdatei, die sie hatte).

### Neu

| Schlüssel | Wofür |
|---|---|
| `admin.tv.removal.watchingNoNumber` | «… schaut gerade «…». Das Bild stoppt innert Sekunden.», wenn die Nummer des Senders unbekannt ist (`LiveRemovalViewer` nennt keine; Dialog «Übernehmen», «Aus dem Angebot nehmen …») |
| `admin.tv.syncReport.newInPartlyGroups_one`, `_other` | Teil des Abgleichs für neue Sender in mehreren teils markierten Gruppen (Zahl der Gruppen); eine Gruppe mit Titel bleibt `newInPartly` |
| `admin.tv.listErrors.q`, `.selection` | abgelehnte Suche (200 Zeichen, 10 Wörter) und abgelehnte Auswahl |
| `admin.tv.filter.tooManyWords` | «Höchstens 10 Wörter.» am Suchfeld von «Sender» |
| `admin.tv.sourceList.crumbLabel` | Name der Pfadliste der Senderliste («Pfad in Fernsehen»), neben dem Pfad der Kopfzeile |
| `admin.tv.sourceForm.take.unknownCount` | Hinweis der Wahl «Was kommt ins Angebot?», wenn die Zahl der Sender vorher unbekannt ist (Datei, Xtream) |
| `admin.tv.window.loadedPart` | «n von m geladen.» unter «Alle Sender» in «Sender ordnen» |
| `admin.tv.channelList.selection.count_one`, `_other` | «n ausgewählt» in der Leiste von «Sender» |
| `admin.tv.channelList.selectLoaded` | «Geladene auswählen» (Kopf der Tabelle von «Sender») |
| `admin.tv.channelList.guideDialog.searchHintNone` | Hinweis zu «In einer bestimmten Programmquelle suchen»: nur Sender ohne Programmdaten |
| `admin.tv.channelList.bulk.on`, `.off`, `.warmOn`, `.warmOff` | Aktionen der Leiste von «Sender» (vorher `admin.tv.channels.bulk.*`) |
| `admin.tv.sourceList.bar.shortAdded_one`, `_other`, `.shortRemoved_one`, `_other` | die eine Zeile der schmalen Leiste des Entwurfs (unter 700 px): «20 dazu, 3 weg»; «Mehr» zeigt die ganze Zeile |

### Entfernt

`admin.tv.channels.`: `columns.source`, `editLabel`, `search`, `searchHelp`, `allSources`, `show`,
`filters.*`, `noMatch`, `selected_*`, `selectAll`, `bulk.*`, `groupDialog.removeTitle_*`,
`groupDialog.remove`, `bulkPartlyStored`.

`admin.tv.groups.`: `help`, `channels_*`, `renameLabel`, `removeLabel`, `confirm.body_*`, `removed`,
`arrangeLabel`, `tool.noGroup`.

`admin.tv.guide.`: `automatic`, `manual`, `suggested`, `without`, `stale`, `refresh`, `refreshOne`,
`refreshOneLabel`, `refreshing`, `refreshingOne`, `load.queued`, `columns.origin`, `columns.fetch`,
`suggestionsHelp`, `confirmLabel`, `otherLabel`.

`admin.tv.sources.`: `lead`, `inList_*`, `newLabel`, `fresh`, `kindList`, `kindStream`, `syncing`,
`syncingSaid`, `when.never`.

`admin.tv.channelList.guideDialog.searchHint` ist ersetzt durch `searchHintNone`.

### Geteilte Schlüssel unter «Gruppen»

Geprüft je Schlüssel: Alle meinen auf der Seite «Gruppen» dasselbe wie dort, wo sie herkommen, und
bleiben geteilt.

| Schlüssel | Text | Entscheid |
|---|---|---|
| `admin.tv.channels.selectLabel` | «{{name}} auswählen» | geteilt: dieselbe Auswahl einer Zeile |
| `admin.tv.channels.selectNone` | «Auswahl aufheben» | geteilt: dieselbe Handlung |
| `admin.tv.channels.columns.select`, `.name`, `.actions` | «Auswahl», «Name», «Aktionen» | geteilt: dieselben Spalten |
| `admin.tv.channels.caption` | «Sender» | geteilt: die Spalte zählt wirklich Sender |
| `admin.tv.channelList.selection.allHits`, `.allNote` | «Alle n Treffer auswählen», «Alle Treffer dieses Filters.» | geteilt: «Treffer» nennt keine Art |
| `admin.tv.channelList.bulk.pick`, `.run`, `.refused` | «Aktion», «Ausführen», «Die Aktion ist abgelehnt.» | geteilt: die Leiste ist dieselbe |
| `admin.tv.sourceList.groups.search`, `.show.label`, `.show.all`, `.empty` | «Gruppen suchen», «Gruppen zeigen», «Alle n», «Keine Gruppe passt.» | geteilt: sie sprechen von Gruppen, nicht von Sendern |

