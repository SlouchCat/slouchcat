# Senderverwaltung für grosse Quellen (Mockup, Konzept 31)

Öffnen: `index.html` im Browser, ohne Server. Alle Daten sind erfunden und im Browser erzeugt (Anbieter
Nord: 24'812 Sender in 471 Gruppen). Die gelbe Leiste gehört nur zum Mockup: Bildschirme, Datenstand
(«Heute: alles hereingekommen» oder «Mit Senderliste: aufgeräumt») und «Mockup zurücksetzen».

## Der Vorschlag: Senderliste der Quelle und Angebot, wie bei Radio

Jede Quelle bringt ihre **Senderliste** mit: alle Gruppen und Sender des Anbieters, durchsuchbar, aber
ohne Logos, Programmdaten oder Nummern. Das **Angebot** ist, was die Zuschauer bekommen: die Sender
unter «Sender». Ins Angebot kommt nur, was du in der Senderliste **markierst** und **übernimmst**.

- **Gruppe wählen:** Alle Sender der Gruppe sind im Angebot, **ausser den demarkierten**, und neue
  Sender der Gruppe kommen beim Abgleich von selbst dazu. Ein demarkierter Sender ist eine
  **Ausnahme**; die Gruppe bleibt gewählt («CH: Sport Alpin alle ausser 1, neue kommen dazu»).
- **Nur markierte:** Nur die einzeln markierten Sender sind im Angebot; neue Sender der Gruppe kommen
  nicht dazu.
- **Nichts:** Die Gruppe steht nur in der Senderliste.

Das Kästchen einer Gruppe zeigt diese drei Zustände ehrlich: Haken = gewählt (ganz oder mit
Ausnahmen), Strich = einzelne Sender, leer = nichts. Von «gewählt» zu «nur markierte» wechselt man nur
ausdrücklich über die drei Knöpfe im Kopf der Gruppe, nie als Nebenwirkung eines Häkchens. Die
Ausnahmen stehen dort als Liste mit «Wieder markieren». Ein Umweg über «Nur markierte» oder «Nichts»
verliert sie nicht: Der Knopf sagt vorher «Die 2 Ausnahmen bleiben gemerkt, falls du zurückwechselst»,
und zurück auf «Alle Sender, ausser demarkierten» sind dieselben Sender wieder ausgenommen («Die 2
Ausnahmen von vorher bleiben ausgenommen»). Gemerkt wird im Entwurf; «Verwerfen» und «Übernehmen»
vergessen es.

Alles ist ein **Entwurf**, bis «Übernehmen …»; «Verwerfen» wirft ihn weg. Die Leiste des Entwurfs sagt
in Worten, was geschieht, der Dialog «Übernehmen» ebenso, und bei Sendern, die wegfallen, wer gerade
schaut, was verloren geht, was gespeichert bleibt und was im Angebot bleibt. Logos und Programmdaten
holt der Server nur für Sender im Angebot, und die Programmdaten warten nicht auf die Logos.

Das ist dasselbe Modell wie Radio (Land wählen, Sender markieren und demarkieren, «Übernehmen»); die
Wörter sind dieselben.

Erwogen und verworfen:
- **Alles kommt herein, Regeln blenden aus** (etwa «alles mit DE: ausser +1»): Logos, Programmdaten und
  Nummern entstehen weiter für alle 24'812 Sender, und eine falsche Regel versteckt still Sender.
- **Nur «Gruppen, die hereinkommen» verbessern:** wenig Umbau, aber einzelne Sender aus einer Gruppe
  gehen nicht, und neue Gruppen kommen weiter ungefragt herein.

## Wörter (eine Sprache mit Radio)

| Wort | Bedeutung hier | Bei Radio (`admin.radio.offer.*`, `OfferTab.tsx`) |
|---|---|---|
| Angebot, im Angebot | Was die Zuschauer bekommen; die Sender unter «Sender» | gleich: «Sender im Angebot», «x von y im Angebot» |
| Senderliste der Quelle | Alles, was der Anbieter liefert | entspricht der Liste der Sender eines Landes |
| Gruppe wählen, gewählt | Ganze Gruppe der Quelle, neue Sender kommen dazu | «Land wählen», «gewählt», `modeAll` |
| markieren, demarkieren | Einzelnen Sender ins Angebot nehmen oder herausnehmen | gleich, `markAll`, `demarkAll`, `modeMarked` |
| Ausnahme, ausgenommen | Demarkierter Sender in einer gewählten Gruppe | «ausser den demarkierten» in `modeAll` |
| Übernehmen …, Verwerfen | Entwurf wirksam machen oder wegwerfen | gleich, `bar.apply`, `bar.discard` |
| Aus dem Angebot nehmen | Sender verlässt das Angebot, bleibt in der Senderliste | gleich, `stations.takeOut` |
| Gruppe | Gruppe der Zuschauer (unter «Gruppen») | – (das Wort «Zuschauergruppe» entfällt) |
| Gruppe der Quelle | Gruppe in der Senderliste des Anbieters | – |
| neu | Sender oder Gruppe seit einem Abgleich, noch nicht angesehen | – |

«Anwenden» kommt nicht mehr vor. «Markieren» heisst nur noch «ins Angebot»; für «neu» heisst die
Handlung deshalb «Nicht mehr als neu zeigen».

## Bildschirm für Bildschirm

- **Quellen:** je Quelle «n von m im Angebot» mit Balken, «n gewählt · n teils markiert», Link auf neue
  Gruppen und Sender, Knöpfe «Senderliste», «Abgleichen», «Bearbeiten», «Entfernen». Unter der Quelle
  steht das Ergebnis des letzten Abgleichs, bis du es schliesst oder der nächste es ersetzt.
- **Quelle hinzufügen / bearbeiten:** ein Formular für beides. Nach der Prüfung sagt es, was die
  Quelle hat («9'806 Sender in 263 Gruppen» oder «38 Sender in 4 Gruppen»), und fragt einmal: «Alles
  übernehmen» oder «Auswählen …». Vorgewählt nach Grösse: unter 500 Sendern «Alles übernehmen», danach
  steht «Ersten Sender abspielen» da (Konzept 11.6: Quelle hinzufügen, Adresse, Hinzufügen, Ersten
  Sender abspielen); ab 500 «Auswählen …», das die Senderliste mit einem Hinweis im Kopf öffnet. Die
  Varianten A und B der ersten Fassung entfallen. Zum Ausprobieren: «Neue Quelle: gross» und «Neue
  Quelle: klein».
- **Senderliste** (je Quelle): Kopf als Karte mit einer Zusammenfassung: Name, darunter eine Zeile
  (Art, Grösse, letzter Abgleich, gewählte Gruppen, einzeln markierte Sender), daneben «n von m im
  Angebot» und «Abgleichen», «Quelle bearbeiten». Beim ersten Öffnen ersetzt ein einzeiliger Hinweis
  diese Zeile («Noch nichts im Angebot. Gruppen wählen oder Sender markieren, dann «Übernehmen».»).
  Darüber steht «Unterwegs» als eine Zeile mit «Einzelheiten». So beginnen bei 1440 × 900 beide
  Spalten im ersten Bildschirm: die erste Gruppe bei y = 780, der erste Sender bei y = 732, gemessen
  mit der Mockup-Leiste (115 px), die es im Produkt nicht gibt. Links die Gruppen der Quelle (Suche, «Alle / Im Angebot / Mit Neuem», Präfix, «Alle n
  wählen / abwählen», Zahl «n neu» je Gruppe), dazu «Alle n Sender der Quelle durchsuchen». Rechts die
  Sender der Gruppe mit den drei Knöpfen der Gruppe, den Ausnahmen und denselben Filtern wie bei
  «Sender» (Markierung, Neu, Entwurf, Qualität, Ersatzsender, Präfix, Logo in der Quelle,
  Programmkennung). Unter 1100 px: zuerst die Gruppen, dann die Sender einer Gruppe als eigener
  Schritt mit «Alle Gruppen» zurück.
- **Leiste des Entwurfs:** am unteren Rand, wie bei Radio (`OfferTab.tsx`, `.offerBar`: `position:
  sticky; bottom`), auf allen Breiten; ohne Entwurf steht sie ruhig am Ende der Seite. Unter 700 px
  ist sie fest am unteren Rand und einzeilig: die Zahl («2 fallen weg») und «Übernehmen …», dahinter
  «Mehr» mit den Worten, «Nur Änderungen zeigen» und «Verwerfen».
- **Sender:** Suche und Filter in einer Spalte, Chips der aktiven Filter mit «Alle Filter
  zurücksetzen», Trefferzahl im Titel. Spalten Nr., Name, Gruppen, Programmdaten, Ein,
  Bereithalten, Bearbeiten («Sender prüfen» steht im Dialog des Senders). «Sender hinzufügen …»
  öffnet die Suche in den Senderlisten; mit einer Suche steht unter den Treffern «Nicht im Angebot,
  aber in der Senderliste: 13 Sender mit «sport hd» bei «Anbieter Nord»». Ein fehlender Sender zeigt
  «Fehlt in der Quelle seit n Tagen».
- **Gruppen:** Suche, Herkunft, «Alle / Eingeblendete / Ausgeblendete / Leere», Auswahl über alle
  Treffer, Ausblenden, Einblenden, Löschen …, Pfeile und «Verschieben …» an eine Stelle (Feld mit
  Nummer, «Ganz nach oben / unten»). Löschen einer Gruppe aus einer gewählten Gruppe der Quelle sagt,
  dass der Server sie beim nächsten neuen Sender am Ende wieder anlegt (Konzept 9.3).
- **Programmdaten:** Kacheln Zugeordnet (aus Kennung · aus Namen · von Hand), Veraltet, Mit
  Vorschlag, Keine, Wird geladen (Konzept 13.3, Punkt 5). Jede Programmquelle lädt einzeln.
- **Unterwegs:** Nach «Übernehmen» geht der Fokus auf den Titel dieses Streifens (ohne neue Sender
  auf den Titel der Senderliste). «Diese Sender zeigen» zeigt genau diese Sender, als eigener Chip.

## Gruppenwahl in Dialogen

Jede Wahl einer Gruppe ist ein durchsuchbares Auswahlfeld (im Produkt `ComboBox` von
react-aria-components): tippen filtert, Pfeile wählen, Enter übernimmt, Escape schliesst nur die
Liste. Der erste Eintrag ist «Neue Gruppe «getippter Name»»; ohne Eingabe stehen «Neue Gruppe …» und
«Keine Gruppe (nur in «Alle»)» oben. So bekommen auch einzeln markierte Sender eine neue Gruppe.

## Was ein Abgleich tut

Er liest die Senderliste der Quelle neu.
- Neue Sender einer **gewählten** Gruppe kommen ins Angebot, eingeschaltet, mit der nächsten freien
  Nummer, in die Gruppe dieser Gruppe der Quelle. Hat Marco diese Gruppe gelöscht, legt der Server sie
  am Ende wieder an (Konzept 9.3).
- Neue Sender anderer Gruppen und neue Gruppen stehen nur in der Senderliste, mit «neu».
- Ein Sender, der bei der Quelle fehlt, bleibt mit «Fehlt in der Quelle seit n Tagen» stehen und wird
  nach 14 Tagen entfernt (Konzept 9.3). Verschwindet eine ganze Gruppe der Quelle, gilt das für ihre
  Sender ebenso.
- Das Ergebnis, auch eines geplanten Abgleichs, steht an der Quelle (unter «Quellen» und im Kopf der
  Senderliste), etwa «Abgleich heute, 14:05: 1 neuer Sender in der gewählten Gruppe «CH: Sport
  Alpin», im Angebot und eingeschaltet; 2 neue Sender in der teils markierten Gruppe «DE: Kino», nur in
  der Senderliste; 1 neue Gruppe mit 4 Sendern, nur in der Senderliste; 26 Sender fehlen in der Quelle
  und werden nach 14 Tagen entfernt». Teile mit null fallen weg; ohne Neues steht «nichts Neues». Es
  bleibt, bis Marco es schliesst oder der nächste Abgleich es ersetzt. «Teils markiert» ist das eine
  Wort für eine Gruppe mit einzelnen Sendern im Angebot, unter «Quellen» wie im Ergebnis.

## Regeln, die das Mockup festlegt

- **«neu» bleibt, bis Marco hingeschaut hat:** Es verschwindet, wenn er den Sender markiert und
  übernimmt, oder mit «Bei n nicht mehr «neu» zeigen» für die gezeigten Treffer. Keine Frist.
- **Fehler und Ablehnungen stehen dort, wo gehandelt wurde, und bleiben,** bis Marco sie schliesst:
  die einer Zeile direkt unter dieser Zeile, die einer Sammelaktion in der Leiste der Auswahl (sie
  klebt oben, ist also im Blick), die eines Dialogs im Dialog. Jede mit `role="alert"` und
  «Schliessen»; der Fokus bleibt auf dem Bedienelement, «Schliessen» gibt ihn dorthin zurück. Der
  Schalter bleibt im alten Zustand. Oben auf der Seite steht nie eine Ablehnung für eine Handlung
  weiter unten. Beispiel: «Bereithalten abgelehnt. «Kabel Haus» hat 4 Empfangsplätze, also höchstens 3
  bereitgehaltene Sender; sie sind vergeben.» Kurze Meldungen («Gespeichert») kommen als Toast.
- **Vorschlag für die Gruppe** einer gewählten Gruppe der Quelle: neue Gruppe mit dem Namen ohne
  Präfix, im Dialog änderbar (Marcos Antwort). Ein Name in Grossbuchstaben bekommt grosse
  Anfangsbuchstaben je Wort: «CH| SPORT ALPIN» wird «Sport Alpin»; Kürzel wie HD, UHD, 4K und Wörter
  mit Ziffern bleiben, gemischte Schreibweise bleibt, wie die Quelle sie liefert.
- **Auswahl beim Filterwechsel:** Was noch passt, bleibt ausgewählt; auf dem Bildschirm steht, wie
  viele herausgefallen sind («1'342 ausgewählte Sender passen nicht zum neuen Filter und sind
  abgewählt; 1'969 bleiben ausgewählt»).
- **Lange Listen** laden beim Scrollen weiter, wie `DataTable … virtual` mit `web/src/lib/pagedList.ts`;
  keine Seitenknöpfe. Tasten zu einer Zeile, die noch nicht geladen ist, laden sie und gehen hin, wie
  `web/src/ui/useVirtualPlaces.ts` es im Produkt tut (Ziel scrollt in den Blick, nimmt den Fokus in
  derselben Spalte; `pagedList.ts` lässt die Plätze dazwischen leer). Im Mockup heisst das: Ende geht
  auf die wirklich letzte Zeile (24'903 von 24'903), nicht auf die letzte geladene; dazwischen steht
  eine Zeile «24'703 Sender dazwischen sind nicht geladen (Zeilen 101 bis 24'803 von 24'903)» mit
  «Weitere 100 laden», unter der Liste «Geladen: Zeilen 1 bis 100 und 24'804 bis 24'903». Pfeil
  hoch über die Lücke lädt den Block davor. Im Produkt gibt es keine solche Zeile, weil die Liste die
  ganze Höhe hat und die Plätze beim Hinscrollen von selbst lädt; das Mockup zeichnet keine 24'903
  Zeilen. Pos1 geht auf die erste Zeile. Die Tabelle trägt `aria-rowcount`, jede Zeile
  `aria-rowindex`, wie die virtuelle `DataTable`. «Alle n Treffer auswählen» wählt alle Treffer des Filters, auch nicht geladene;
  der Server bekommt dann «nach Filter, ausser diesen» (Filter und Liste der abgewählten Kennungen),
  nie eine Liste von 24'000 Kennungen.
- **Aus dem Angebot nehmen** geht verloren: Nummer, Platz in Gruppen, Bereithalten. Gespeichert
  bleiben der eigene Name und eine bestätigte Zuordnung der Programmdaten («von Hand»), falls der
  Sender wiederkommt. Aus einer gewählten Gruppe wird er zur Ausnahme, auch wenn er über «Sender»
  herausgenommen wird; die Gruppe bleibt gewählt.
- **Zahlen** schreibt das Mockup nur über `Intl.NumberFormat('de-CH')` (`nf` in `js/core.js`), wie
  das Produkt (`intlLocale('de')` = `de-CH`, `web/src/lib/format.ts`); keine Zahl ist von Hand
  gesetzt. Das Trennzeichen ist, was diese Ausgabe liefert: im Chrome 158 des Werkzeugkastens der
  gerade Apostroph ' (U+0027), ältere ICU-Stände liefern ’ (U+2019); der Test des Produkts
  (`i18n.test.ts`) lässt beide zu. Diese Notiz schreibt Zahlen deshalb mit '. Sendernummern ohne
  Trennzeichen, weil man sie so auf der Fernbedienung tippt.

## Tastatur und Fokus

Jede lange Liste hat eine Zeile im Tab-Ablauf; Pfeil hoch und runter, Bild hoch und runter, Pos1 und
Ende wechseln die Zeile in derselben Spalte, auch zu Zeilen, die erst geladen werden (siehe «Lange
Listen»); Tab geht durch die Bedienelemente der Zeile und dann aus
der Liste. Leertaste wählt, Umschalt+Leertaste wählt bis zur zuletzt gewählten Zeile. Feste Leisten
oben vergrössern den Abstand beim Scrollen (`scroll-padding-top`), damit sie die Zeile im Fokus nie
verdecken; unten gilt dasselbe für die Leiste am unteren Rand. Dialoge schliessen mit Escape und geben
den Fokus an den Auslöser zurück. Barrierefreie Namen beginnen mit der sichtbaren Beschriftung
(«Sender ordnen: Sport», «Alle Treffer auswählen (1'969)»). Unter 600 px sind Schaltflächen,
Kästchen und Schalter mindestens 44 px hoch. Die Leiste des Entwurfs unten vergrössert den Abstand
nach unten (`scroll-padding-bottom`), damit sie die Zeile im Fokus nicht verdeckt.

## Offene Fragen an Marco

Gruppenwahl mit Ausnahmen, neue Sender einer gewählten Gruppe (ins Angebot, eingeschaltet) und der
Vorschlag für die Gruppe hat Marco am 16. Dezember entschieden; das Mockup zeigt sie ohne Alternative.

1. **Ab welcher Grösse ist «Auswählen …» vorgewählt?** Ab 500 Sendern (Empfehlung: eine Kabelliste
   bleibt «alles», ein Xtream-Zugang wird gewählt), ab 200, oder ab 2'000? Das Mockup nimmt 500.
2. **Wann verschwindet «neu»?** Erst wenn du hingeschaut hast (Empfehlung: markieren und übernehmen,
   oder «nicht mehr als neu zeigen»), oder zusätzlich von selbst nach 7 Tagen? Das Mockup kennt keine
   Frist.

Notiz: Radio und Fernsehen sagen beide «Übernehmen» für den Entwurf; das bleibt so. Radio ändert das
Mockup nicht.

## Was Server und Vertrag dafür bräuchten

- Je Sender «im Angebot» und «neu»; je Gruppe der Quelle «gewählt» und «neu». Eine Ausnahme ist ein
  Sender einer gewählten Gruppe, der nicht im Angebot ist; sie braucht kein eigenes Feld.
- **Übergang von heute:** Gruppen, die nicht in `disabledGroups` stehen, werden «gewählt», ihre Sender
  «im Angebot»; Gruppen in `disabledGroups` werden «nichts». Damit sieht Marco nach dem Update genau
  das Angebot von heute und räumt in der Senderliste auf. Dazu eine eingefrorene Datenbank in
  `testdata/db/`.
- **Aus dem Angebot nehmen:** Nummer und Gruppenmitgliedschaften löschen, Bereithalten aus; eigenen
  Namen und bestätigte Zuordnung behalten und beim Wiederkommen anwenden.
- «Senderliste einer Quelle lesen»: Gruppen mit Zahlen (gesamt, im Angebot, neu), Sender mit Suche,
  Filtern, Zahlen je Filterwert und Fenstern. «Senderliste übernehmen» mit Vorschau: dazu, weg,
  gewählte Gruppen, Zielgruppe je Gruppe (bestehend, neu mit Namen, keine), Nummer ab, und für die
  Vorschau, wer gerade schaut.
- «Nicht mehr als neu zeigen» nach Filter.
- Das Ergebnis des letzten Abgleichs je Quelle (Zeit, geplant oder von Hand, neue Sender in gewählten
  Gruppen, neue Sender anderswo, neue Gruppen, fehlende Sender), bis Marco es schliesst.
- Die Liste «Sender» mit Fenstern, Trefferzahl und Zahlen je Filter vom Server; Präfix, Qualität und
  Ersatzsender beim Abgleich aus dem Namen abgeleitet. Sammeländerungen «nach Filter, ausser diesen».
- Gruppen: Filter (Herkunft, ausgeblendet, leer), Sammeländerungen, «an Stelle n verschieben», und je
  Gruppe die Herkunft aus einer Gruppe der Quelle (für das Wiederanlegen nach Konzept 9.3).
- Programmdaten: die Zustände aus Konzept 13.3 (aus Kennung, aus Namen, von Hand, veraltet, keine)
  bleiben; eine Programmquelle einzeln laden, mit Zustand und Fortschritt; Logos und Programmdaten nur
  für Sender im Angebot, getrennt.
- Eine Abfrage «Unterwegs» für den Streifen.

## Tokens

Keine neuen Farben. Das Mockup nutzt `--sc-color-bg-*`, `--sc-color-surface-1..3`,
`--sc-color-border-frame` (alle Rahmen von Listen und Feldern, auch die innere Gruppenliste),
`--sc-color-border-subtle` (nur Trennlinien zwischen Zeilen), `--sc-color-text-*`, `--sc-accent`,
`--sc-color-state-*`, `--sc-color-accent-sky-base` (Unterwegs, Abgleich, «neu»), `--sc-control-height`,
`--sc-radius-*`, `--sc-space-*`, `--sc-size-sidenav-width`, `--sc-size-dialog-wide`. Die Tönungen sind
wie in `web/src/ui/admin-look.css` gemischt. Neu wäre nur eine Grösse für Berührziele (44 px, etwa
`--sc-size-touch-target`), falls es sie noch nicht gibt; Texte kämen nach `web/src/locales`
(`admin.tv.*`). Das Gelb der Mockup-Leiste ist ein Wert nur des Mockups.

## Marcos Antworten (16. Dezember 2026)

- Herausnehmen aus einer gewählten Gruppe: **Ausnahme**, die Gruppe bleibt gewählt und folgt weiter.
- Neue Sender einer gewählten Gruppe beim Abgleich: **ins Angebot, eingeschaltet**.
- Gruppe für eine gewählte Gruppe der Quelle: **neue Gruppe mit dem Namen ohne Präfix** als Vorschlag,
  im Dialog änderbar.
- Reihenfolge: **nach dem Merge von PR #280** als eigenes Paket auf einem neuen Zweig, zuerst auf dev.
- Nach Empfehlung gesetzt, von Marco noch nicht ausdrücklich bestätigt: «Auswählen …» ist ab 500 Sendern
  vorgewählt; «neu» verschwindet erst, wenn er es gesehen hat; «Übernehmen» bleibt das Wort in Radio und
  Fernsehen.

