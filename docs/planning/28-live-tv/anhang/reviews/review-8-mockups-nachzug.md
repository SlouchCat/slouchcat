# Review 8 · Mockups Konzept 28 nach dem Nachzug der Antworten

Stand: 29. November 2026 · Geprüft am Stand `8ae10411` (Arbeitsbaum `konzept-live-tv`, Mockup-Nachzug Commit `733a33b1`)
Browser: Chrome for Testing 158.0.8127.88, headless, über playwright-core der Werkzeugkiste; axe-core aus der Werkzeugkiste
Quelle der Vorgaben: `20-offene-entscheidungen.md` («Deine Antworten vom 28. November 2026»), `14-oberflaeche.md`, `15-administration.md`, `19-mockups.md`
Geprüft über `http://127.0.0.1:8728/` und einmal über `file://`. Es wurde keine Datei im Repo geändert.

## Gesamtbild

Die neun Nachzüge (Schalter je Quelle, Dauersender, Startpuffer, Navigation, Kontingent, Serienregel, Hauptprofil, EPG-Ziele, leerer Verwaltungsbereich, fehlende Spuren) sind in Web, Verwaltung, TV und Handy sichtbar und funktionieren.
Alle 121 Seiten und Dialoge laden über Server und `file://` ohne Konsolen- und Seitenfehler, ohne «undefined», «NaN» oder «[object Object]» und ohne waagrechtes Überlaufen bei 1280, 768, 390 und 320 Pixel.
Ein Fehler wiegt schwer: Im Web ist LS-14 im Zustand «Konto ohne Live-TV» nicht erreichbar, TV und Handy zeigen es richtig. Dazu kommen einige Abweichungen vom Dokument (Überlauf des Kontingents) und Altlasten bei der Zugänglichkeit.

## Befunde

Zahl: kritisch 0 · hoch 1 · mittel 3 · niedrig 8.

| Kennung | Schwere | Seite / Datei:Zeile | Beobachtung | Erwartet laut |
|---|---|---|---|---|
| RQ-01 | hoch | Web LS-14 und LS-21; `web/js/viewer-b-2.js:165-166`, `web/js/viewer-a-2.js:162` (Zulassung in `web/js/core.js:371` greift, die Seite verwirft sie danach) | Zustand «Konto ohne Live-TV» (Deckel «Live-TV» aus), Profil Anna: `#/live/recordings/profiles` zeigt «Nicht gefunden», ebenso `#/live/recordings/rec-luca-scb`. Auf LS-21 fehlt der Link «Aufnahmen meiner Profile». Ursache: beide Stellen filtern die Profile nach `SIM.rights(profil).recordings`; das ist mit dem Deckel aus für alle Profile `false`, also bleibt die Liste leer. TV und Handy zeigen im selben Zustand die Liste, «Löschen» und den Hinweis «Zum Abspielen braucht dein Profil selbst Live-TV». | `19-mockups.md:175` und `:284`, `14-oberflaeche.md:712`, `:1654` (E-28-42 (a)), README: Liste, Belegung und Löschen erreichbar, Abspielen nicht |
| RQ-02 | mittel | Web, `web/js/core.js:461-465` (`popMenu`) | `open = ui.menu && ui.menu.id === id` ergibt bei geschlossenem Menü `null`, im HTML steht `aria-expanded="null"`. axe: `aria-valid-attr-value` (critical) auf 11 Web-Seiten, u. a. LA-02 (4 Knöpfe «Weitere Aktionen für …»), LA-25, LS-02, LS-20, LS-01 (28), LS-03, LS-07, LS-10. Vorbestehend, nicht durch den Nachzug entstanden, trifft aber LA-02. | `CLAUDE.md` Regel 8 (Bedienbarkeit), `design-accessibility` |
| RQ-03 | mittel | Web LS-08 `web/js/viewer-b-2.js:48`, TV `tv/js/pages-3.js:27`, Handy `handy/js/pages-2.js:~256` | Der Zustand «Kontingent voll» zeigt «200 von 200 GB (100 %)» und «Kontingent überschritten …». Der Überlauf fehlt: kein «21 von 20 GB», kein «Die laufende Aufnahme wurde fertig aufgenommen». Der Satz zur laufenden Aufnahme steht nur als allgemeiner Hinweis. Ein Konto mit 20 GB (Werksvorgabe) kommt in der Zuschauer-Belegung nirgends vor, nur 200 GB. | `14-oberflaeche.md:525-530` (E-28-46 (a)) |
| RQ-04 | mittel | Web LD-05, LD-08; TV LD-08; Handy LS-01, LS-22, LD-02 (Dateien nicht einzeln verfolgt) | axe: `aria-allowed-attr` (critical): Web LD-05 `role="radio"` mit `aria-pressed` (4), LD-08 (7); Handy LS-22 (7) und LD-02 (1: `<span class="sw" aria-checked>` ohne Rolle); `aria-required-parent` TV LD-08 (7); `aria-required-children` Handy LS-01 (4). Handy LD-02 ist eine geänderte Seite. | `design-accessibility`, `CLAUDE.md` Regel 8 |
| RQ-05 | niedrig | Web LA-16 `web/js/admin-b-2.js:556` | Einleitung: «… und die drei Speicherorte». Der Startpuffer hat keinen Speicherort mehr, es sind zwei (Timeshift, Aufnahmen). Dieselbe Zeile steht auf LA-15. | `15-administration.md` und E-28-10 (b) («keine Ortswahl») |
| RQ-06 | niedrig | Web LA-13 `shared/live-data.js:336`; `15-administration.md:263`, `:1292` | 3sat steht in der Tabelle als «Fehlerhafter Stream» mit «kein Ton seit 20:30» und zugleich «zurückgestellt» (seit 20:36, empfängt nicht). Ein nicht empfangener Sender kann keinen Ton verlieren. Zudem nennt `15` die Zeit 20:31, die Mockups 20:36 (`19-mockups.md:295` sagt 20:36). | `15-administration.md:263`, `:674` |
| RQ-07 | niedrig | Web `web/js/viewer-b-2.js:48` | Satzfehler: «Du und das Hauptprofil bekommt dann eine Meldung.» Richtig: «bekommen». | Schweizer Schreibweise, Grammatik |
| RQ-08 | niedrig | `web/js/admin-b.js:408`, `web/js/admin-b-2.js:434`, `:466`, `web/js/viewer-b-2.js:605` | Entscheidvermerke stehen als Text in der Oberfläche: «Entschieden am 28. November 2026 (E-28-10)», «(E-28-39)», «(E-28-25); gebaut in Stufe H», «(entschieden am …, E-28-53)». Sichtbar auf LA-16 (2), LA-10-Dialog, Web LD-02. Das ist Mockup-Anmerkung, kein Produkttext. | `19-mockups.md` (Mockup-Anmerkungen gehören in die Leiste oder den Fuss) |
| RQ-09 | niedrig | Web `web/js/viewer-b-2.js:774` (Löschen durch das Hauptprofil), `:100` | Die Bestätigung nennt «Anna hat ‹…› gelöscht», die Glocke «Das Hauptprofil hat die Aufnahme … gelöscht». Beide Meldungen (und «Deine PIN wurde vom Hauptprofil geändert») erscheinen auf `#/notifications` erst nach einem Seitenwechsel, nicht live, wenn die Seite schon offen ist. | `14-oberflaeche.md` LS-23 (ein Wortlaut) |
| RQ-10 | niedrig | Web LD-02 `web/js/viewer-b-2.js:605-607` | Wochentage: Schaltflächen heissen «Mo» … «So» (kein voller Name); Web sagt «Wochentage (freiwillig)», TV und Handy «Wochentage» ohne «freiwillig». Nach Escape auf der Direktadresse `#/live/dialog/LD-02` landet der Fokus auf dem Dokument (BODY), mit dem Knopf «Dialog öffnen» als Auslöser geht er richtig zurück. | `14-oberflaeche.md` 5.2, Bedienbarkeit |
| RQ-11 | niedrig | Mockup-Leiste, alle Clients; `web/js/admin-a.js:411` u. a. | axe: `label-content-name-mismatch` (serious) auf 57 Web-Seiten, 30 TV- und 10 Handy-Seiten (u. a. Kopfzeile: «Suche öffnen», «Benachrichtigungen, 2 ungelesen», Profilfeld). Neu im Nachzug: LA-03 Schalter «Kanalnummern übernehmen» heisst sichtbar «Kanalnummern der Quelle übernehmen». `landmark-no-duplicate-banner` (moderate) in der Mockup-Leiste `#tools` auf allen Web-Seiten. Kein `<link rel="icon">`: die Konsole meldet in einigen Läufen einmal «404 (File not found)» für das Favicon. | WCAG 2.5.3; `design-accessibility` |
| RQ-12 | niedrig | `README.md:3`, `BAUKASTEN.md:3` | Beide nennen «Fassung 2», `19-mockups.md` ist Fassung 4. Die Leiste und «Einmalige Vorführungen» sind im README schon nachgezogen. | Stand der Dokumente |

Nicht als Befund gewertet:
- Wortlaut des Grunds «zurückgestellt»: auf LA-01, LA-09, LA-12, LA-13 gleichlautend «Platz für einen Zuschauer» (bzw. «Platz für eine Aufnahme»). `15` nennt «ein Abnehmer braucht den Platz» (`:794`) und «hat einem Zuschauer Platz gemacht» (`:1201`). Gleichbedeutend, aber nicht wörtlich.
- «Ein-Strom-Betrieb» steht in LA-02 und LA-13 als gelernter Zustand einer Quelle, nicht als einstellbares Limit.
- Sendungstitel mit «ß»: nur einer, «Alexander der Große» (`shared/live-data.js:144`, zweimal in dieser Zeile). Der Auftrag nannte zwei.

## Ergebnis je Prüfpunkt

| Nr. | Prüfung | Ergebnis |
|---|---|---|
| 1 | Schalter je Quelle | LA-02: Spalte «Vorladen» (an/aus/aus/aus). LA-03 Schritt 5: «Vorladen für Sender dieser Quelle», ab Werk aus, Schalter mit Name, Tab erreichbar; Bearbeiten: eigener Abschnitt «Vorladen». LA-09: global «an», Verweis «Je Quelle gibt es einen Schalter …», kein «global ausschalten», keine Zahl und kein Limit je Quelle. In Ordnung. |
| 2 | Dauersender | Wortlaut LA-01 «3sat (dauerhaft) ist seit 20:36 zurückgestellt: Platz für einen Zuschauer», LA-09 (Reiter «Ausnahmen je Sender») «zurückgestellt: Platz für einen Zuschauer», LA-12 «Zurückgestellt seit 20:36: Platz für einen Zuschauer», LA-13 «zurückgestellt: Platz für einen Zuschauer · seit 20:36». Gleich auf allen Seiten, siehe RQ-06. Zuschauer: Zustand «Server ausgelastet (auch kein ungeschauter Dauersender kann weichen)»; Meldung in Web, TV, Handy «Der Server ist gerade ausgelastet. Versuche es gleich nochmals.» |
| 3 | Startpuffer | LA-16: keine Ortswahl; «Ort: Arbeitsspeicher des Servers», Satz «Der Startpuffer liegt immer im Arbeitsspeicher». Dialog «Grösse des Startpuffers» (256/512/1024 MB): öffnet, Fokus bleibt im Dialog (kreist), Escape schliesst, Fokus kehrt auf «Grösse ändern …» zurück. Siehe RQ-05. |
| 4 | Navigation | Web: «Live-TV» oben neben Start und Suche und im Band «Meine Medien» («16 Sender»). Mit Profilrecht aus, Deckel aus (Luca und Anna): beide Einträge weg, Adressen zeigen «Nicht gefunden». In Ordnung. |
| 5 | Aufnahmen | 20 GB ab Werk auf LA-16, LA-22 («x von 20 GB»), LA-14 («Standard 20 GB»). LA-14: «Höchstens gleichzeitige Aufnahmen auf dem Server», ab Werk keine Grenze. LD-02 in Web, TV, Handy: Zeitfenster, Wochentage, «Nur Erstausstrahlungen»; ohne «Folgen nicht doppelt aufnehmen» und ohne «Ende der Wiederholung» (LD-03 nur «Die Aufnahme wiederholt sich, bis du sie beendest»). Überlauf: RQ-03. |
| 6 | Hauptprofil | LS-14 in Web, TV, Handy: Luca und Mia mit Aufnahmen, «Geplant» und «Regeln» nur lesend («Nur lesend: Termine und Regeln ändert nur das Profil selbst.»), keine Ändern- oder Abbrechen-Knöpfe. Löschen durch Anna: Glocke von Luca zeigt «Das Hauptprofil hat die Aufnahme … gelöscht» in allen drei Clients. PIN-Meldung «Deine PIN wurde vom Hauptprofil geändert» auslösbar, in der Glocke sichtbar (alle drei). «Konto ohne Live-TV»: TV und Handy in Ordnung, Web nicht (RQ-01). |
| 7 | EPG-Quelle | LA-10 Dialog: «Feste Ziele im Heimnetz», je Ziel Adresse und Port. `127.0.0.1` und `localhost` werden beim Anlegen mit «Nie erlaubt: Loopback und der Server selbst.» abgelehnt; `192.168.1.50` verlangt eine Bestätigung der Freigabe. In Ordnung (`::1` nicht geprüft). |
| 8 | Leerer Bereich | Zustand «Leer»: Seitenleiste ohne «Live-TV», LA-20 mit «Live-TV einrichten» und «Noch keine Quelle …». In Ordnung. Direktadressen unter `/admin/live` zeigen den leeren Zustand. |
| 9 | Fehlende Spuren | «Diese Quelle liefert Untertitel getrennt vom Hauptstrom: Sie fehlen in Bild und Aufnahme.» im Web-Player (LS-07), im TV-Player (Menü «Ton, Untertitel und Qualität»), im Handy-Player (Untertitel-Menü) und in den Details von `rec-terra` und `rec-kommissar` in allen drei Clients. Bei der abgelehnten Aufnahme `rec-bergdoktor` fehlt der Hinweis (dort ohne Aufnahme sinnvoll). |
| 10 | Reste | Siehe unten. Kein Rest des alten Stands gefunden. |
| 11 | Technik | Siehe unten. |

### Reste (Volltext in 121 gerenderten Seiten und allen Quelldateien ausser `shared/img`)

| Suchwort | Fundstellen |
|---|---|
| «Fire» (Gross-/Kleinschreibung beachtet) | keine; ohne Beachtung nur JS-Variable `fired` in `handy/js/channels.js:63-66`, `handy/js/pages.js:87-90` (kein Rest) |
| «RAM-Disk», «100 GB», «global ausschalten» | keine, weder gerendert noch in den Quellen |
| «Variante» | keine in den Mockups (nur in `19-mockups.md:175`, `:369`, `:411`, `:435` als Hinweis, dass der Schalter entfällt) |
| «offen» | nur Registerstand `'offen'` in `shared/live-register.js:8`, `:24`, den `reg-*.js` (Kopf, je Zeile 2), `index.html:66`, `:93`, `:97` und `BAUKASTEN.md:52`: Technik des Registers, kein Rest; dazu deutsche Wörter «offen» in `admin-a-2.js:318`, `:481`, `admin-a.js:79`, `:573`, `viewer-b-2.js:469`, `:792`, `admin-b-2.js:318`, `:411`, `shared/live-data.js:142`: normale Sprache |
| «Vorgabe» | «Werksvorgabe» und «Vorgaben für Aufnahmen» (`page-la02.js:30`, `:32`, `admin-a.js:407`, `admin-b.js:93`, `:155`, `:174`, `admin-b-2.js:384`, `:409`, `:556`, `viewer-b-2.js:655`, `admin-a-2.js:512`): Produktsprache, kein Rest |
| «ß» | `shared/live-data.js:144` («Alexander der Große», zweimal) |

### Technik (Punkt 11)

| Prüfung | Ergebnis |
|---|---|
| 121 Seiten laden (Server), 1440 Pixel (Handy 1100) | 0 Konsolenfehler, 0 Seitenfehler, 0 fehlgeschlagene Anfragen, 0 «undefined»/«NaN»/«[object Object]» |
| Gleiche Läufe über `file://` | gleiche Ergebnisse, Seitentexte byte-gleich zum Server |
| Ohne Bildsatz (Anfragen an `shared/img` im Browser mit 404 beantwortet, Repo unberührt) | 121 Seiten: keine Seitenfehler, keine sichtbar kaputten Bilder (Ersatz greift) |
| Überlaufen Web und Verwaltung (Seiten und Dialoge) bei 1280, 768, 390, 320 Pixel | keine Seite mit `scrollWidth > clientWidth` |
| Tastatur LA-03 (Schritt 5), LA-03 Bearbeiten | Schalter «Vorladen für Sender dieser Quelle» mit Tab erreichbar, Name, sichtbarer Fokus (3 px), `aria-checked` stimmt |
| Tastatur LA-16-Dialog | Fokus im Dialog gefangen (richtig, kreist), Escape schliesst, Rückkehr zum Auslöser |
| Tastatur LD-02 (Web) | 19 Bedienelemente im Dialog, alle benannt, alle mit sichtbarem Fokus, kein Fokus ausserhalb, Escape schliesst; Zeitfenster-Radio: zweite Wahl nur per Pfeiltaste (Radiogruppe) |
| Tastatur LS-14 (Web) | Listenzeilen mit gleitendem Tabindex: Tab ein Halt je Liste, Pfeiltasten wechseln Zeilen, Pfeil rechts erreicht «Abspielen» und «Löschen»; sichtbarer Fokus überall |
| axe (WCAG 2.x A/AA) | LA-03, LA-16 (Seite und Dialog), LD-02, LS-14, LA-09: nur `label-content-name-mismatch` (serious, Kopfzeile) und `landmark-no-duplicate-banner` (moderate, Leiste); LA-02 zusätzlich `aria-valid-attr-value` (critical, RQ-02). Gesamtlauf über alle 121 Seiten: siehe RQ-02, RQ-04, RQ-11; dazu `list` (serious) auf Web LS-05 und Handy LS-21 je 1 Knoten |

## Geprüft und in Ordnung

Seiten (jeweils geladen, Texte gelesen, Technik wie oben): alle 121 Seiten und Dialoge aus dem Register.

Inhaltlich im Browser bedient:
- Verwaltung: LA-01, LA-02, LA-03 (alle sechs Schritte neu, Bearbeiten), LA-09 (beide Reiter), LA-10 (Dialog), LA-12, LA-13, LA-14, LA-16 (mit Dialog), LA-20 (normal und leer), LA-22.
- Web Zuschauer: LS-07, LS-08, LS-09, LS-14, LS-20, LS-21, LS-23, LD-02.
- TV: LS-07 (Menü), LS-08, LS-09, LS-14, LS-23, LD-02.
- Handy: LS-07, LS-08, LS-09, LS-14, LS-21, LS-23, LD-02.

## Nicht geprüft

- Bildschirmleser (NVDA, Orca, TalkBack): nur der Zugänglichkeitsbaum und axe.
- Fernbedienung am TV-Mockup in voller Tiefe: nur Maus und Tastatur an LS-07; Fokusreihenfolge mit dem Steuerkreuz auf LS-14 und LD-02 des TV nicht durchgespielt.
- Echtes Touch am Handy-Mockup; Hochformat gegen Querformat und Tablet im Handy-Mockup nur bei 1100 Pixel.
- Tastaturtest TV und Handy auf LA-03, LA-16, LD-02, LS-14 (der Auftrag nannte die Web-Seiten).
- Zustand «Echte Logos und Bilder: an» ohne Bildsatz (Bilder erzwungen, aber nicht vorhanden): nicht ausgelöst; `shared/img` wurde nicht ausgeblendet, sondern nur im Browser blockiert.
- Echte Wiedergabe: Mockup ohne Stream.
- Ziel `::1` im EPG-Dialog; Schalter «Vorladen» bei Quelle mit Muster A/B im Zusammenspiel mit der Zustandsleiste.
- Die Anbindung der Mockups an die App: es sind Beispieldaten.
- Der automatische Lauf findet nur einen Teil der Probleme; Tab-Reihenfolge gegen die Sehreihenfolge, Zoom 200 % und Farbkontrast wurden nicht gesondert gemessen.
