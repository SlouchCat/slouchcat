# Review 8 · Nachzug der Antworten vom 28. November 2026

- **Datum:** 29. November 2026
- **Geprüft:** Nachzug der 69 Antworten `E-28-01` bis `E-28-69` in `02` bis `19`, ADR 0046, `CLAUDE.md` Regel 11,
  Spec-Nachtrag vom 28. November 2026, `03-plan-v1.md` (Zeile zu Live-TV), `04-entscheidungen.md` (Frage 37 und
  Nachtrag). Dazu der Koordinator-Auftrag `.omc/research/live-tv/NACHZUG-ANTWORTEN.md`.
- **Stand:** Zweig `claude/konzept-live-tv`, `HEAD` `8ae10411`; Änderungen `git diff af013961..HEAD -- docs CLAUDE.md`.
- **Nicht im Auftrag:** `20` (nur als Quelle gelesen), `21`, `22`, `23`, `README.md`, `docs/dev/CURRENT_STATUS.md`,
  Mockups.
- **Prüfer:** unabhängig, an den Papieren nicht beteiligt. Keine Datei geändert ausser diesem Bericht.

## Gesamturteil

Der Nachzug ist gründlich: Alle 19 abweichenden Antworten stehen in den Papieren, die sie betreffen, und keine
Stelle führt eine der 69 Fragen noch als offen; Reste des alten Stands gibt es nur noch in den Abschnitten zur
Änderungsgeschichte. Die Summen stimmen überall, wo sie genannt sind (nachgezählt: 934 Anforderungen, 75
Ausschlüsse, 370 `AK-L`, 595 mit T oder M, 58 SM, 68 BD, 115 Operationen), und kein Papier gibt das Konzept oder
eine Stufe als freigegeben aus. Offen sind keine kritischen Fehler. Es gibt aber eine Handvoll Stellen, an denen
Festlegungen des Koordinators als Marcos Wort erscheinen oder die Papiere sich in Reihenfolge und Stufe
widersprechen. Dazu kommen zwei neue Lücken, die die Antworten erzeugt haben.

## Befunde

| Kennung | Schwere | Datei:Zeile | Befund | Vorschlag |
|---|---|---|---|---|
| RN-01 | mittel | `04-architektur.md:1072-1085` gegen `02-grundsatzentscheide.md:165`, `03-fachkonzept.md:1411`, `15-administration.md:679-680`, `18-umsetzungsplan.md:397`, `04-architektur.md:2142` | **Die Reihenfolge des Weichens ist uneinheitlich.** `04` 8.2 (massgeblich) nennt: 0 Karenz, 1 Vorgeladenes, 2 «automatisch», 3 Prüfungen und Stichprobe, 4 Offline-Downloads und Hintergrundjobs, 5 Dauersender ohne Abnehmer. `02` AW-2, `03` DR-28, `15` und `18` 4.5 schreiben dagegen «Vorgeladenes, ‹automatisch› gehaltene Ströme, Ströme in Karenz, dann Dauersender». Dort fehlen die Stufen 3 und 4, und die Karenz steht an dritter statt an erster Stelle. `11:239` hat noch eine dritte Fassung (mit Prüfungen, Karenz an dritter Stelle). Die verkürzte Reihenfolge stammt aus dem Koordinator-Auftrag (Zeile 71-72), nicht von Marco. In `02` AW-2 steht sie trotzdem in der Spalte «Was jetzt gilt» zu Marcos Antwort. | Die Reihenfolge nur in `04` 8.2 aufzählen. Überall sonst schreiben: «nach der Rangfolge in `04` 8.2 (Stufen 0 bis 4), dann Dauersender ohne Abnehmer». In `04` 14.1 (Zeile 2142) die Stufe 4 ergänzen. |
| RN-02 | mittel | `03-fachkonzept.md:1411`, `15-administration.md:684-685`, `04-architektur.md:525-528`, `04-architektur.md:126` (T-17), `17-test-und-abnahme.md:802` (AK-L-336) gegen `20-offene-entscheidungen.md:781` | **Ein-Strom-Betrieb: Eine Festlegung des Koordinators erscheint als Marcos Wort.** Die Frage E-28-30 sagt zu beiden Varianten: «In beiden gleich: … An einer Quelle mit einer Verbindung gilt ‹wer hat, behält›.» Die Papiere schreiben neu: «ein Dauersender ohne Abnehmer weicht auch dort einem Abnehmer». Das steht im Koordinator-Auftrag (Zeile 75-76), nicht in Marcos Antwort. `03` DR-28 und `15` stellen den Satz in den Text der «Abweichung vom Auftrag auf Marcos Wort». Inhaltlich folgt der Satz zwar aus dem Sinn von (a). Er widerspricht aber dem Wortlaut der Frage, die Marco beantwortet hat. | Den Satz als Festlegung des Konzepts kennzeichnen: «Folgerung aus E-28-30 (a), Festlegung des Konzepts». Den Widerspruch zum Fragetext im Schlussbericht an Marco nennen und ihn das bestätigen lassen. |
| RN-03 | mittel | `07-datenmodell.md:2203`, `07-datenmodell.md:871`, `09-epg.md:931` gegen `18-umsetzungsplan.md:378`, `12-sicherheit.md:399`, `17-test-und-abnahme.md:846` (AK-L-367, Stufe «2 (H)») | **Die Papiere nennen verschiedene Stufen für die festen Ziele der EPG-Quellen.** In `07` entsteht `live_net_targets` (auch mit `epg_source_id`) erst in **Stufe H** («kommen in Stufe H; die Tabelle hier braucht dafür keine Spalte»). `18` 4.4 führt «das Schema der festen Ziele einer EPG-Quelle (`live_net_targets.epg_source_id` …)» bei den Tabellen von **Stufe 2**. `12` sagt «das Schema der festen Ziele kommt schon in 2», und AK-L-367 verlangt für Stufe 2 «Das Schema kennt die festen Ziele einer EPG-Quelle schon». | Eine Stufe festlegen. Mit `07` passt diese Lesart: Stufe 2 legt die Tabelle der EPG-Quellen so an, dass Stufe H die Ziele anhängen kann, und `live_net_targets` kommt in H. Dann `18:378`, `12:399` und AK-L-367 entsprechend umschreiben. Sonst `07` 11.2 ändern. |
| RN-04 | mittel | `04-architektur.md:449`, `:494-500`, `:760-765`, `:798-799`; `06-ablaeufe.md:163-164` | **Neue Lücke: Der Schalter je Quelle bei Sendern mit mehreren Quellen ist nicht geregelt.** Ein Sender kann Ströme aus mehreren Quellen haben (Ersatzquellen, Start mit der «ranghöchsten Quelle, die nicht in Quarantäne ist»). Der Schalter wirkt aber nur für «Sender dieser Quelle». Kein Papier sagt, welcher Schalter für Vorladen und «automatisch» zählt, wenn die Hauptquelle aus ist und eine Ersatzquelle an (oder umgekehrt). Es steht auch nirgends, ob der Server für Vorsorgliches auf eine Ersatzquelle mit eingeschaltetem Schalter ausweicht. | In `04` 6.1 eine Regel ergänzen, zum Beispiel: «Massgeblich ist die Quelle, über die der Strom jetzt verbinden würde. Ist ihr Schalter aus, gibt es für diesen Sender keinen vorsorglichen Empfang, auch nicht über eine Ersatzquelle.» Die Regel in `05` 6, `06` 2.2, `15` LA-02 und in AK-L-358 übernehmen. |
| RN-05 | mittel | `03-fachkonzept.md:1592`; `02-grundsatzentscheide.md:153-170` (3.2 ohne E-28-46); ADR 0046 Punkt 7 | **E-28-46 (a) ist nicht als Abweichung benannt.** Die Frage trägt den Vermerk «Wortlaut». Die Vorgabe (b) war «wortlauttreu zu ‹Account-Speicherlimits werden eingehalten›» (Auftrag 15.1, Prüfzeile 1714). Marco hat (a) gewählt: Das Kontingent darf um eine Aufnahme überschritten werden. `03` schreibt dazu «so ist ‹Account-Speicherlimits werden eingehalten› … nach Marcos Wort zu lesen». Das ist eine Auslegung, keine benannte Abweichung. `02` 3.2 und ADR 0046 führen den Fall nicht. | In `02` 3.2 einen Absatz «Abstrich an Auftrag 15.1 auf Marcos Wort (E-28-46 (a))» ergänzen, wie beim zeitlichen Abstrich an LTV-020. In `03:1592` den Satz entsprechend umformulieren und in AK-L-017 darauf verweisen. |
| RN-06 | mittel | `12-sicherheit.md:1157` (SM-57), `07-datenmodell.md:2160`, `17-test-und-abnahme.md:845` (AK-L-366) | **Neue Lücke durch E-28-63 (b): Unklar ist, was «Sitzungen des Profils enden» bei den Apps heisst.** AK-L-366 verlangt für eine Sitzung der Handy-App «nächste Anfrage 401». Die Apps bleiben aber unbegrenzt angemeldet (Konzept 27 E-15), und Gerätetoken der TV-App laufen nicht ab (Konzept 26 F-4). Kein Papier legt fest, ob das Ende der Sitzung nur die Profilwahl zurücksetzt oder das App- oder Gerätetoken ungültig macht. Im zweiten Fall müssten Handy und Fernseher neu angemeldet oder gekoppelt werden. Das ist eine Änderung am Bestand ausserhalb von Live-TV; ihre Wirkung auf die Apps steht in `18` RP-22 nicht. | In `07` 10.6 und `12` SM-57 festlegen, was genau endet. Vorschlag: Die Profilwahl jeder Sitzung und jedes Tokens mit diesem Profil fällt zurück auf «Profil wählen», das Token selbst bleibt gültig. AK-L-366 und RP-22 entsprechend anpassen. Will das Konzept die Apps abmelden, gehört diese Folge als Frage an Marco. |
| RN-07 | niedrig | `12-sicherheit.md:1157` (SM-57 «Setzt, ersetzt oder entfernt»), `17-test-und-abnahme.md:845` (AK-L-366 Fall (c)) gegen `03-fachkonzept.md:469`, `07-datenmodell.md:1623`, `08-api.md:288` | **SM-57 und AK-L-366 gehen über Marcos Antwort hinaus.** Marcos Antwort (b) lautet «ersetzt oder entfernt». SM-57 und AK-L-366 nehmen zusätzlich das **Setzen** einer PIN bei einem Profil ohne PIN auf. `03`, `07` und `08` haben es nicht. | Angleichen. Entweder «setzt» streichen, oder den Fall in allen fünf Papieren als Festlegung des Konzepts aufnehmen (gleicher Schutzzweck). |
| RN-08 | niedrig | `04-architektur.md:2162` | **Ein Wert ist als Marcos Entscheid ausgegeben, obwohl E-28-29 ihn nicht behandelt.** «Vorgabe der Strategie ab Werk ‹bei Bedarf›» trägt den Status «entschieden (E-28-29 (b); F-9)». E-28-29 regelt nur den Werkszustand des Vorladens. Die Strategie ab Werk hat Marco nicht entschieden. | Den Status auf «Vorgabe» setzen, ohne Bezug auf E-28-29. |
| RN-09 | niedrig | `02-grundsatzentscheide.md:164` (AW-1), `04-architektur.md:493-495`, T-18 (`04:127`), `03-fachkonzept.md:1412` gegen `04-architektur.md:517` und `20-offene-entscheidungen.md:288` | **Der Geltungsbereich des Schalters ist eine Festlegung des Koordinators.** Dass der Schalter nicht für die «Prüfungen der Senderüberwachung» gilt, steht im Koordinator-Auftrag (Zeile 50-51), nicht in E-28-02 (b). Die Antwort spricht vom «vorsorglichen Empfang», und die Papiere zählen Prüfungen selbst zum vorsorglichen Empfang (`04:517`: «kein Vorladen, kein ‹automatisch› und keine Prüfung»). `02` AW-1 zeigt die Eingrenzung als «Was jetzt gilt» zu Marcos Antwort. Das Risiko ist klein, weil `05` 9.5 Regel 3 keine Prüfung bei einer Quelle zulässt, von der gerade empfangen wird. | Die Eingrenzung als «Festlegung des Konzepts» kennzeichnen und mit `05` 9.5 Regel 3 begründen. |
| RN-10 | niedrig | `03-fachkonzept.md:64`, `18-umsetzungsplan.md:102`, `:339`, `:593-596` | **«Die App-Ausgaben dürfen kurz nach dem Server-Release folgen» ist nicht Marcos Wort.** Der Satz stammt aus der Empfehlung zu Variante (b) und aus dem Koordinator-Auftrag. Variante (c) sagt nur «Alle drei in jeder Stufe». In `18` 5 steht der Satz unter «Du hast Variante (c) gewählt … Was das heisst». | Als Festlegung des Plans kennzeichnen. Die Bedingung, dass die Stufe erst mit beiden Ausgaben abgenommen ist, stimmt und bleibt. |
| RN-11 | niedrig | `02-grundsatzentscheide.md:31-32`; `18-umsetzungsplan.md:96-97` | **Die Lesart sagt mehr, als die Antworten tragen.** `02` Lesart 4: «jede Stufe ein Release und mit Web-App, Android-TV-App und Handy-App». Das widerspricht E-28-08 (a), denn Stufe 0 bekommt kein eigenes Release (`18:258-259`). Es widerspricht auch den Stufen H, L und W, die nur die Verwaltung im Web betreffen (`18:550-553`). `18` 1.3 schreibt «Jede Abnahme umfasst Web-App, TV-App und Handy-App». | «Jede Stufe ab 1 ist ein Release; jede Stufe mit sichtbarer Funktion für Zuschauer liefert alle drei Clients.» |
| RN-12 | niedrig | `18-umsetzungsplan.md:77` | **Die Liste der bedingten Entscheide ist unvollständig.** Genannt sind E-28-44 (b), E-28-55 (b) und E-28-56 (b). E-28-34 ist ebenfalls bedingt: (b), wenn V-6 es bestätigt, sonst (a) (`18:171`, `04:1781`). | E-28-34 in den Satz aufnehmen. |
| RN-13 | niedrig | `04-entscheidungen.md:144` gegen `20-offene-entscheidungen.md:3-4`, `:49-52`, `:126` | **Zwei Papiere melden einen verschiedenen Stand des Nachzugs.** Der Nachtrag zu Frage 37 sagt: «Die Papiere `02` bis `19`, die Mockups, ADR 0046 und Regel 11 sind auf diese Antworten nachgezogen». `20` sagt im Kopf weiter «Nachzug in den übrigen Papieren steht aus» und «Bis dahin gilt bei Widerspruch diese Tabelle». Dazu schreibt `04-entscheidungen.md:144`: «Alle übrigen Antworten entsprechen der Vorgabe». Für E-28-12 (b) und E-28-56 stimmt das nicht ganz: Dort liess die Vorgabe die Frage offen, und Marco hat die Empfehlung gewählt (`20:67`, `:111`). | Den Kopf und den Absatz «Stand der Papiere» in `20` nachführen (Aufgabe des Koordinators). Im Nachtrag «entsprechen der Vorgabe oder der Empfehlung, wo die Vorgabe offen war» schreiben. |
| RN-14 | niedrig | `CLAUDE.md:99-101`, `docs/planning/03-plan-v1.md:30`, Spec-Nachtrag (`docs/spec/01-anforderungen-v1.md`, Ausschlussliste) | **Der Wortlaut stellt den Schalter als Ausnahme vom Verbot der Anbieterlimits dar.** Dort steht «Verbindungslimits je Anbieter (erlaubt ist allein der Schalter …)». So liest sich der Schalter wie eine Art Anbieterlimit. Die Papiere sagen das Gegenteil: «Das ist eine Einstellung des Vorladens, kein Anbieterlimit» (`15:434`, `04:493-495`). Auftrag 16 nennt «Separate IPTV-Anbieterlimits». Der Ausschluss bleibt in der Sache gewahrt. | Zum Beispiel: «Verbindungslimits je Anbieter (auch der Schalter ‹Vorladen für Sender dieser Quelle›, E-28-02, ist keines: an/aus, keine Zahl)». |

**Zahl der Befunde:** kritisch 0, hoch 0, mittel 6, niedrig 8.

## Was stimmt

- **Vollständigkeit:** Alle 19 abweichenden Antworten stehen in den Papieren, die sie berühren: Schalter je
  Quelle (`04`, `06`, `07`, `08`, `13`, `15`, `17`, `18`), Zurückstellen ungeschauter Dauersender (überall mit
  `yielded` und SM-58), Startpuffer nur im Arbeitsspeicher, 20 GB, Höchstzahl gleichzeitiger Aufnahmen, Felder
  der Serienregel, A-12, Planungen lesend, PIN-Ersatz, kleine Umgebung für jeden FFmpeg-Aufruf, Navigation,
  Kamera, Blender-Filme, EPG im Heimnetz mit BD-67, Fire TV und alle drei Clients je Stufe.
- **Keine Reste:** Treffer zu «Dauersender weicht nicht», «kein Schalter je Quelle», RAM-Disk oder Ordner des
  Startpuffers, 100 GB, «stoppt am Kontingent», Kamera, Fire TV «berücksichtigt», Stufe «Apps», A-13 und «Vorgabe
  bis zur Antwort» gibt es nur noch in den Abschnitten zur Änderungsgeschichte oder bei verworfenen Varianten.
- **Namen und Felder sind einheitlich:** `live_sources.preload_enabled` (INTEGER 0/1, Standard 0),
  `preloadEnabled`, `dvr_max_concurrent` und `maxConcurrent` (1 bis 100, leer bedeutet keine Grenze), die Felder
  der Serienregel (`window_from_minute`, `window_to_minute`, `first_run_only`, `weekdays`; API `windowFrom`,
  `windowTo`, `firstRunOnly`, `firstRunDetectable`), `live_recording_deleted`, `profile_pin_changed`, Ursache
  `yielded`.
- **Summen nachgezählt:** In `03` stehen 935 Zeilen, davon eine «entfällt»: das ergibt 934 Anforderungen.
  Ausschlüsse: 75. Mit Abnahme T oder M: 574 + 21 = 595. `AK-L`: 370; die Aufteilung je Stufe in `17` 8.1
  stimmt (177 / 4 / 34 / 37 / 8 / 30 / 58 / 4 / 2 / 4 / 2 / 3 / 6 / 1). Massnahmen: SM-01 bis SM-58. Neue
  Operationen nach `18`: 58 + 24 + 5 + 1 + 7 + 13 + 7 = 115.
- **Freigabe:** Kein Papier sagt, das Konzept sei freigegeben oder eine Stufe sei zum Bau freigegeben. Der Satz
  «weder Konzept freigegeben noch Baufreigabe» steht in jedem Kopf.
- **Abweichungen vom Auftrag:** Die vier Abweichungen heissen überall «Abweichung vom Auftrag auf Marcos Wort»
  (`02` 3.2, ADR 0046 Punkt 7, Spec, `04` 2.1, T-17, T-18, `03` DR-28 und DR-29). Die bedingten Entscheide
  E-28-44, -55 und -56 stehen als bedingt da, E-28-34 in den Fachpapieren ebenfalls.
- **Ausschlüsse des Auftrags:** keine Zahl und keine Reservierung je Quelle (AK-L-180, AK-L-358), eigene
  Timeshift-Kopie je Sitzung (E-28-36 (a)).
- **Neue Folgen behandelt:** Verträglichkeitsregel für die Apps ab Stufe 1a (`08` 1.3, 7; `18` 5; AK-L-286);
  Speicherrechnung in `13` mit dem Ring nur im Arbeitsspeicher; EPG im Heimnetz mit neuer Bedrohung BD-67 und
  erweitertem SM-01; E-28-68 (b) als Änderung am Bestand mit Schritt 0.8, AK-L-349 und RP-22.
- **Form:** kein «ß» in den geprüften Papieren und im Diff; keine kaputten Tabellen in den geänderten Abschnitten.

## Nicht geprüft

- Mockups (prüft ein anderer Agent), dazu `21`, `22`, `23`, `README.md`, `docs/dev/CURRENT_STATUS.md`.
- Ob die Stufenspalte jeder einzelnen Anforderung in `03` zu `18` passt. Geprüft sind nur die Anforderungen, die
  die Antworten betreffen, und die Summen.
- Ob `docs/dev/VERTRAEGLICHKEIT.md` und die bestehende Anmeldung (Profilwahl in App- und Gerätetoken) so gebaut
  sind, wie RN-06 annimmt. Ich habe den Code nicht gelesen; RN-06 beschreibt eine Lücke in den Papieren, keinen
  belegten Fehler im Code.
- Ob die 595 Anforderungen mit T oder M wirklich jede einem `AK-L` zugeordnet sind. Das prüft die Matrix `22`.
- Die Zahl der 121 Mockup-Seiten (`19:39`) und der 32 + 7 Tabellen (`07`) habe ich nicht nachgezählt, nur ihre
  Nennung verglichen; beide werden je nur in einem Papier genannt.
- Ältere Tabellenzeilen in `04-entscheidungen.md` (Zeilen 64, 124-127, 141) mit abweichender Spaltenzahl: Sie
  liegen ausserhalb des Diffs und wurden nicht bewertet.
