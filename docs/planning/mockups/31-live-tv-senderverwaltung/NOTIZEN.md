# Senderverwaltung für grosse Quellen (Mockup, Konzept 31)

Öffnen: `index.html` im Browser, ohne Server. Alle Daten sind erfunden und im Browser erzeugt (Anbieter
Nord: 24'812 Sender in 471 Gruppen). Die gelbe Leiste gehört nur zum Mockup.

## Der Vorschlag in wenigen Sätzen: Angebot und Auswahl

Von einer Quelle kommt nichts von selbst herein. Was die Quelle liefert, ist ihr **Angebot**: alle
Gruppen und Sender, durchsuchbar, aber ohne Logos, Programmdaten oder Plätze in der Senderliste. Du
hakst an, was du brauchst; erst das ist ein Sender in «Sender». Eine **ganz angehakte Gruppe** folgt
der Quelle: Neue Sender dieser Gruppe kommen beim Abgleich mit. **Einzeln angehakte Sender** kommen
allein. Neue Gruppen der Quelle erscheinen nur im Angebot, mit «neu» markiert. Änderungen im Angebot
sammeln sich und wirken erst mit «Anwenden …»; der Dialog sagt vorher, was passiert (wie bei Radio).
Logos und Programmdaten holt der Server nur für übernommene Sender, und die Programmdaten warten nicht
auf die Logos. So bleiben von 24'812 Sendern die 200, die Marco braucht.

Erwogen und verworfen:
- **Alles kommt herein, Regeln blenden aus** (z. B. «alles mit DE: ausser +1»): spart das Anhaken,
  aber Logos, Programmdaten und Nummern entstehen weiter für alle 24'812 Sender, und eine falsche
  Regel versteckt still Sender. Gibt Übersicht und Tempo auf.
- **Nur «Gruppen, die hereinkommen» verbessern** (Suche, Mehrfachwahl in der heutigen Liste): wenig
  Umbau, aber einzelne Sender aus einer Gruppe holen geht weiter nicht, und neue Gruppen kommen
  weiter ungefragt herein. Gibt die Kontrolle über neue Gruppen auf.

## Bildschirm für Bildschirm

- **Quellen:** je Quelle ein Balken «übernommen von im Angebot», «n ganz übernommen», Link auf neue
  Gruppen, Knopf «Angebot». «Abgleichen» bringt im Mockup einen neuen Sender in «CH: Sport Alpin»
  (kommt mit, weil die Gruppe ganz übernommen ist) und eine neue Gruppe «CH: Curling» (nur im Angebot).
- **Quelle hinzufügen / bearbeiten:** ein Formular für beides. «Anmeldung prüfen» sagt, wie viel die
  Quelle anbietet. Empfangsplätze und Heimnetz sind zugeklappt, mit Zusammenfassung im Kopf. Beim
  Bearbeiten ersetzt die Zeile «Angebot» die heutige Liste «Gruppen, die hereinkommen».
- **Angebot** (neu, je Quelle): links die Gruppen (Suche, «Alle / Übernommene / Neue», Präfix),
  rechts die Sender der gewählten Gruppe oder des ganzen Angebots (Suche, Qualität, Ersatzsender,
  Logo, Programmkennung). Oben bleibt die Leiste «n übernehmen · n entfernen · noch nicht angewendet»
  mit «Nur Änderungen zeigen», «Verwerfen», «Anwenden …» stehen. Der Dialog fragt je ganz übernommener
  Gruppe nach der Zuschauergruppe (Vorschlag: neue Gruppe mit dem Namen ohne Präfix, «CH: Sport
  Alpin» wird «Sport Alpin»), für Einzelne nach einer Gruppe und nach der ersten Nummer.
- **Aufräumen heute** (Datenstand «Heute: alles hereingekommen»): In «Sender» steht der Hinweis «Von
  Anbieter Nord sind 24'716 Sender und 468 Gruppen hereingekommen» mit «Im Angebot aufräumen». Weg:
  «Alle abwählen», gewünschte Gruppen anhaken, anwenden. Entfernte Sender bleiben im Angebot; leer
  gewordene Gruppen der Quelle fallen weg, eigene Gruppen bleiben. Die 470 Gruppen sind damit weg,
  ohne eine einzeln auszublenden.
- **Sender:** Filterspalte mit Suche und zugeklappten Filtern (Quelle, Gruppe der Quelle,
  Zuschauergruppe, Zustand, Programmdaten, Logo, Bereithalten, Präfix im Namen, Qualität im Namen,
  Ersatzsender). Jeder Filter zeigt Trefferzahlen; innerhalb eines Filters «oder», zwischen Filtern
  «und». Die Suche nimmt mehrere Wörter, «-backup» schliesst aus. Gewählte Filter stehen als
  entfernbare Chips über der Liste, die Trefferzahl immer im Titel. Auswahl: Kopfhäkchen wählt die
  Seite, dann «Alle 4'156 Treffer auswählen» über alle Seiten. Die Leiste darüber bietet Einschalten,
  Ausschalten, Zu Gruppe …, Aus Gruppe …, Bereithalten, Nicht bereithalten, Nummerieren …,
  Programmdaten …, Entfernen …. Unter 640 px wird sie zu Auswahlfeld plus «Ausführen».
- **Gruppen:** Suche, Herkunft (eigene / aus Quelle X), «Alle / Eingeblendete / Ausgeblendete /
  Leere», Auswahl über alle Treffer, Ausblenden, Einblenden, Löschen …. Reihenfolge ändern geht nur in
  der ungefilterten Liste.
- **Programmdaten:** Kacheln (Zugeordnet, Mit Vorschlag, Ohne, Wird geladen) führen in «Sender» mit
  passendem Filter. Jede Programmquelle hat ihren eigenen «Laden», mit Zustand je Zeile (Wartet …,
  Lädt … mit Prozent, Geladen, Fehlgeschlagen mit Grund und «Nochmals laden»). «Alle laden» lädt
  nacheinander.
- **Unterwegs** (über Sender, Angebot und Programmdaten): Nach dem Übernehmen zeigt der Streifen
  «Logos 9 von 12 geholt» und «Programmdaten aus Programm Süd: 8 zugeordnet, 3 mit Vorschlag, 1 ohne»,
  dazu «In anderer Programmquelle suchen …» und «Diese Sender zeigen». Im Datenstand «heute» zeigt er
  zum Vergleich, wie es jetzt läuft: 17'918 Logos zuerst, die Programmdaten warten.

## Bestätigung

Mit Dialog: Ausschalten (nur wenn gerade jemand schaut, mit Namen), Entfernen (immer, mit Folgen),
Nummerieren (mit Vorschau, vergebene Nummern werden übersprungen), Programmdaten (Vorschläge
bestätigen, in bestimmter Programmquelle suchen, keine), Gruppen löschen, Anwenden im Angebot. Ohne
Dialog: Einschalten, Bereithalten (abgelehnt mit Meldung, wenn die Plätze der Quelle nicht reichen),
Ausblenden, Einblenden.

## Was ein Abgleich tut

Er liest das Angebot der Quelle neu. Ganz übernommene Gruppen holen ihre neuen Sender herein (eine
Nummer nach der letzten, Zuschauergruppe wie die Gruppe). Neue Gruppen und neue Sender anderer
Gruppen erscheinen nur im Angebot mit «neu». Verschwindet ein Sender bei der Quelle, bleibt er mit
Zustand «Fehlt in der Quelle» stehen, bis er zurückkommt oder entfernt wird. Logos und Programmdaten
werden danach nur für neu übernommene Sender geholt.

## Weiche: erste Wahl nach dem Hinzufügen

- **Variante A (Empfehlung):** «Hinzufügen und Sender wählen» öffnet das Angebot der neuen Quelle mit
  einem Hinweis «Noch kommt nichts herein». Gleiche Seite wie später, volle Suche, auch einzelne Sender.
- **Variante B:** im Dialog ein zweiter Teil «Was brauchst du davon?» mit Gruppensuche; «Hinzufügen
  und 1 Gruppe übernehmen». Schneller für «eine Gruppe, fertig», aber nur ganze Gruppen und ein
  zweiter Ort für dieselbe Wahl.

## Tastatur

Jede lange Liste (Sender, Angebot, Gruppen) hat eine Zeile im Tab-Ablauf; Pfeil hoch/runter, Bild
hoch/runter, Pos1 und Ende wechseln die Zeile und bleiben in derselben Spalte; Tab geht durch die
Bedienelemente dieser Zeile und dann weiter zum Seitenwechsel. Leertaste wählt, Umschalt+Leertaste
wählt bis zur zuletzt gewählten Zeile. Die Auswahlleiste steht vor der Liste, also mit Umschalt+Tab
erreichbar. Ein Filterwechsel hebt die Auswahl auf und sagt es an. Dialoge schliessen mit Escape, der
Fokus geht an den Auslöser zurück. Fokusring überall sichtbar.

## Offene Fragen an Marco

1. Erste Wahl: **A** Angebot öffnet sich (Empfehlung) oder **B** zweiter Schritt im Dialog?
2. Neue Sender einer ganz übernommenen Gruppe beim Abgleich: **übernehmen und einschalten**
   (Empfehlung), **übernehmen, aber aus**, oder **nur im Angebot als neu zeigen**?
3. Zuschauergruppe beim Übernehmen einer ganzen Gruppe: **neue Gruppe mit Namen ohne Präfix**
   (Empfehlung), **keine**, oder **jedes Mal fragen**?
4. Präfix, Qualität und Ersatzsender: **eigene Filter** (Empfehlung) oder **nur über die Suche**?
5. Logos im Angebot: **nein, Initialen** (Empfehlung, schnell, nichts geladen) oder **ja, beim Ansehen**?

## Was Server und Vertrag dafür bräuchten

- Je Sender der Zustand «übernommen» statt der heutigen ausgeschlossenen Gruppen
  (`disabledGroups`); je Gruppe der Quelle «ganz übernommen» (folgt) und «neu seit Abgleich».
- Eine Operation «Angebot einer Quelle lesen»: Gruppen mit Zahlen, Sender mit Suche, Filtern und
  Seiten. Eine Operation «Angebot anwenden» mit Vorschau (übernehmen, entfernen, Zielgruppe, Nummer ab).
- Die Senderliste mit Seiten, Trefferzahl und Zahlen je Filter vom Server; Präfix, Qualität und
  Ersatzsender beim Abgleich aus dem Namen abgeleitet und gespeichert.
- Sammeländerungen «nach Filter, ausser diesen» statt nach Kennungsliste; neu Nummerieren ab,
  Programmquelle zuordnen, Vorschläge bestätigen, Entfernen (zurück ins Angebot).
- Gruppen: Filter (Herkunft, ausgeblendet, leer) und Sammeländerungen Aus-/Einblenden, Löschen.
- Eine Programmquelle einzeln laden, mit Zustand und Fortschritt je Quelle; Logo- und
  Programmdatenjob nur für übernommene Sender, getrennt, Programmdaten nicht hinter den Logos.
- Eine Abfrage «Unterwegs» für den Streifen (Logos geholt von, Programmdaten je Quelle).

Tokens: Das Mockup braucht keine neuen. Es nutzt die vorhandenen Farben, Abstände und Radien aus
`packages/design-tokens`; die Tönungen sind wie in `web/src/ui/admin-look.css` gemischt
(`--sc-accent`, `--sc-color-state-*` mit `--sc-color-bg-elevated`). Der Balken «übernommen» nutzt
`--sc-accent` auf `--sc-color-state-track`. Nur das Gelb der Mockup-Leiste ist ein eigener Wert.
