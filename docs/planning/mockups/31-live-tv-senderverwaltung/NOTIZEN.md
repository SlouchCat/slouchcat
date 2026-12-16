# Senderverwaltung für grosse Quellen (Mockup, Konzept 31)

Öffnen: `index.html` im Browser, ohne Server. Alle Daten sind erfunden und im Browser erzeugt (Anbieter
Nord: 24’812 Sender in 471 Gruppen). Die gelbe Leiste gehört nur zum Mockup: Bildschirme, Datenstand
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
Ausnahmen stehen dort als Liste mit «Wieder markieren».

Alles ist ein **Entwurf**, bis «Übernehmen …»; «Verwerfen» wirft ihn weg. Die Leiste des Entwurfs sagt
in Worten, was geschieht, der Dialog «Übernehmen» ebenso, und bei Sendern, die wegfallen, wer gerade
schaut, was verloren geht, was gespeichert bleibt und was im Angebot bleibt. Logos und Programmdaten
holt der Server nur für Sender im Angebot, und die Programmdaten warten nicht auf die Logos.

Das ist dasselbe Modell wie Radio (Land wählen, Sender markieren und demarkieren, «Übernehmen»); die
Wörter sind dieselben.

Erwogen und verworfen:
- **Alles kommt herein, Regeln blenden aus** (etwa «alles mit DE: ausser +1»): Logos, Programmdaten und
  Nummern entstehen weiter für alle 24’812 Sender, und eine falsche Regel versteckt still Sender.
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
  Quelle hat («9’806 Sender in 263 Gruppen» oder «38 Sender in 4 Gruppen»), und fragt einmal: «Alles
  übernehmen» oder «Auswählen …». Vorgewählt nach Grösse: unter 500 Sendern «Alles übernehmen», danach
  steht «Ersten Sender abspielen» da (Konzept 11.6: Quelle hinzufügen, Adresse, Hinzufügen, Ersten
  Sender abspielen); ab 500 «Auswählen …», das die Senderliste mit einem Hinweis im Kopf öffnet. Die
  Varianten A und B der ersten Fassung entfallen. Zum Ausprobieren: «Neue Quelle: gross» und «Neue
  Quelle: klein».
- **Senderliste** (je Quelle): Kopf mit Name, Grösse, «n von m im Angebot» und dem letzten Abgleich in
  einer Karte; beim ersten Öffnen ersetzt der Hinweis die Zeile unter dem Namen. Darunter die Leiste
  des Entwurfs. Links die Gruppen der Quelle (Suche, «Alle / Im Angebot / Mit Neuem», Präfix, «Alle n
  wählen / abwählen», Zahl «n neu» je Gruppe), dazu «Alle n Sender der Quelle durchsuchen». Rechts die
  Sender der Gruppe mit den drei Knöpfen der Gruppe, den Ausnahmen und denselben Filtern wie bei
  «Sender» (Markierung, Neu, Entwurf, Qualität, Ersatzsender, Präfix, Logo in der Quelle,
  Programmkennung). Unter 1100 px: zuerst die Gruppen, dann die Sender einer Gruppe als eigener
  Schritt mit «Alle Gruppen» zurück; die Leiste des Entwurfs steht dann am unteren Rand.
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
  Senderliste), etwa «Abgleich heute, 03:00 (geplant): 1 neuer Sender in «CH: Sport Alpin» ist im
  Angebot; 2 neue Sender in der teils markierten Gruppe «DE: Kino», nur in der Senderliste; 1 neue
  Gruppe mit 4 Sendern; 2 Sender fehlen». Es bleibt, bis Marco es schliesst oder der nächste Abgleich
  es ersetzt.

## Regeln, die das Mockup festlegt

- **«neu» bleibt, bis Marco hingeschaut hat:** Es verschwindet, wenn er den Sender markiert und
  übernimmt, oder mit «Bei n nicht mehr «neu» zeigen» für die gezeigten Treffer. Keine Frist.
- **Fehler und Ablehnungen bleiben stehen,** bis Marco sie schliesst (etwa «Bereithalten abgelehnt»).
  Kurze Meldungen («Gespeichert») kommen als Toast.
- **Auswahl beim Filterwechsel:** Was noch passt, bleibt ausgewählt; auf dem Bildschirm steht, wie
  viele herausgefallen sind («1’342 ausgewählte Sender passen nicht zum neuen Filter und sind
  abgewählt; 1’969 bleiben ausgewählt»).
- **Lange Listen** laden beim Scrollen weiter, wie `DataTable … virtual` mit `web/src/lib/pagedList.ts`;
  keine Seitenknöpfe. «Alle n Treffer auswählen» wählt alle Treffer des Filters, auch nicht geladene;
  der Server bekommt dann «nach Filter, ausser diesen» (Filter und Liste der abgewählten Kennungen),
  nie eine Liste von 24’000 Kennungen.
- **Aus dem Angebot nehmen** geht verloren: Nummer, Platz in Gruppen, Bereithalten. Gespeichert
  bleiben der eigene Name und eine bestätigte Zuordnung der Programmdaten («von Hand»), falls der
  Sender wiederkommt. Aus einer gewählten Gruppe wird er zur Ausnahme, auch wenn er über «Sender»
  herausgenommen wird; die Gruppe bleibt gewählt.
- **Zahlen** mit einem Apostroph (’, `Intl.NumberFormat('de-CH')`). Sendernummern ohne Trennzeichen,
  weil man sie so auf der Fernbedienung tippt.

## Tastatur und Fokus

Jede lange Liste hat eine Zeile im Tab-Ablauf; Pfeil hoch und runter, Bild hoch und runter, Pos1 und
Ende wechseln die Zeile in derselben Spalte; Tab geht durch die Bedienelemente der Zeile und dann aus
der Liste. Leertaste wählt, Umschalt+Leertaste wählt bis zur zuletzt gewählten Zeile. Feste Leisten
oben vergrössern den Abstand beim Scrollen (`scroll-padding-top`), damit sie die Zeile im Fokus nie
verdecken; unten gilt dasselbe für die Leiste am unteren Rand. Dialoge schliessen mit Escape und geben
den Fokus an den Auslöser zurück. Barrierefreie Namen beginnen mit der sichtbaren Beschriftung
(«Sender ordnen: Sport», «Alle Treffer auswählen (1’969)»). Unter 600 px sind Schaltflächen,
Kästchen und Schalter mindestens 44 px hoch.

## Offene Fragen an Marco

1. **Sender in einer gewählten Gruppe demarkieren:** wird eine Ausnahme, neue Sender kommen weiter
   dazu (Empfehlung, wie Radio), oder jedes Mal fragen «Ausnahme oder nur noch markierte»?
2. **Ab welcher Grösse ist «Auswählen …» vorgewählt?** Ab 500 Sendern (Empfehlung: eine Kabelliste
   bleibt «alles», ein Xtream-Zugang wird gewählt), ab 200, oder ab 2’000?
3. **Wann verschwindet «neu»?** Erst wenn du hingeschaut hast (Empfehlung: markieren oder «nicht mehr
   als neu zeigen»), oder zusätzlich von selbst nach 7 Tagen?
4. **Neue Sender einer gewählten Gruppe beim Abgleich:** ins Angebot und eingeschaltet (Empfehlung),
   oder ins Angebot, aber ausgeschaltet?
5. **Gruppe für eine gewählte Gruppe der Quelle:** Vorschlag «neue Gruppe mit dem Namen ohne Präfix»,
   im Dialog änderbar (Empfehlung), Vorschlag «keine Gruppe», oder kein Vorschlag?
6. **Radio und Fernsehen sagen beide «Übernehmen»** für den Entwurf. Beibehalten (Empfehlung: Radio
   bleibt, wie es ist, Fernsehen folgt), oder beide auf ein anderes Wort umstellen? Radio ändert das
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

