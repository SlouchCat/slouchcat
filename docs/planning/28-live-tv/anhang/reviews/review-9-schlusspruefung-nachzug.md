# Review 9 · Schlussprüfung des Nachzugs der Antworten (Konzept 28)

- **Datum:** 29. November 2026
- **Stand:** Zweig `claude/konzept-live-tv`, `HEAD` `4e274703`
- **Geprüft:** Ob die Befunde RN-01 bis RN-14 (`review-8-nachzug-antworten.md`) und RQ-01 bis RQ-12
  (`review-8-mockups-nachzug.md`) geschlossen sind und ob die Korrekturen nichts Neues kaputt gemacht haben.
  Dazu die Festlegungen NF-1 bis NF-8 in `20`, die Zahlen, die Form und die Mockups im Browser.
- **Prüfer:** unabhängig, an den Papieren nicht beteiligt. Keine bestehende Datei geändert; kein Commit.
- **Browser:** Chrome (Playwright-Core der Werkzeugkiste) gegen `http://127.0.0.1:8728/` (Inhalt gleich dem
  Arbeitsbaum, `live-sim.js` mit gleichem Hash), frischer Kontext ohne Cache. Das Repo und `shared/img` blieben
  unberührt.

## Urteil

Der Nachzug ist sauber. Von 14 Papierbefunden sind 13 geschlossen und 1 teilweise (RN-13); von 12 Mockup-Befunden
sind 8 geschlossen und 4 teilweise (RQ-06, RQ-09, RQ-10, RQ-11); offen ist keiner, und kein Befund ist hoch oder
kritisch. Die Korrekturen haben nichts Wesentliches zerstört: Zahlen, Tabellen, Mermaid-Blöcke, JavaScript und die
117 geladenen Mockup-Adressen sind in Ordnung. Es bleiben sieben kleine Reststellen (RS-01 bis RS-07), alle niedrig.

## Papierbefunde RN-01 bis RN-14

| Kennung | Urteil | Beleg |
|---|---|---|
| RN-01 | geschlossen | Die Reihenfolge steht in `04-architektur.md:1089-1103` (Stufen 0 bis 6) und ist dort als «Festlegung des Koordinators beim Nachzug, von Marco zu bestätigen» gekennzeichnet (`:1101-1103`). `02:167` (AW-2), `03:1411` (DR-28), `11:239`, `15:683`, `18:399` verweisen auf «Rangfolge in `04` 8.2» und nennen dieselben Stufen in derselben Reihenfolge (Karenz, Vorgeladenes, «automatisch», Prüfungen, Offline-Downloads und Hintergrundjobs, zuletzt Dauersender). `04:129` (T-17) nennt «Stufen 0 bis 4», `04:1115` («In einem Satz») und `04:2194` (14.1) passen dazu. |
| RN-02 | geschlossen | Der Vermerk «Festlegung des Koordinators beim Nachzug, von Marco zu bestätigen» steht an jeder Stelle: `02:167`, `03:1411`, `04:129` (T-17), `04:536-537` (5.3), `11:241`, `15:689-693`, `17:802` (AK-L-336, «Folgerung aus E-28-30 (a), Festlegung des Koordinators …»), `18:399`. Der Fragetext «in beiden Varianten wer hat, behält» wird überall offen genannt. |
| RN-03 | geschlossen | Einheitlich: Die Form (Feld, Tabelle, API-Feld) steht in Stufe 2 fest, gebaut und abgenommen wird in Stufe H. `07:871-872` und `:2205`, `09:932` («Form in Stufe 2 festgelegt, Funktion und Tabelle in Stufe H»), `08:244` («2 (feste Ziele H)») und `:2028`, `12:399` («die Form … steht in 2 fest»), `17:846` (AK-L-367: «Stufe 2: Die Form … steht fest» und «Ab Stufe H … die Funktion und ihre Abnahme»), `18:380` und `:420`. |
| RN-04 | geschlossen | Regel in `04:783-788` (6.1): erster Strom, dessen Quelle den Schalter an hat; sonst kein Vorladen; als Festlegung gekennzeichnet. Übernommen in `03:1412` (DR-29), `06:164`, `15:54-57`, `02:166` (AW-1), `18:399` und `17:837` (AK-L-358 prüft einen Sender X mit zwei Strömen, aus A und B, und einen Sender Y nur aus A). Hinweis RS-06 zu `05`. |
| RN-05 | geschlossen | Fünf Abweichungen: `02:158-170` (3.2, AW-1 bis AW-5; Kopfsatz «Fünf Antworten»), ADR `0046:97-106` (Punkt 7, Zeile zu E-28-46 (a)), Spec `docs/spec/01-anforderungen-v1.md:430-434`, `docs/planning/04-entscheidungen.md:144`, `03:1592` («Abweichung vom Auftrag auf Marcos Wort (E-28-46 …; `02` 3.2 AW-5), keine Auslegung»), `17:1389` (AK-L-017), `20`, `21:156-159`, `CURRENT_STATUS.md:19-22`. Nur in der Änderungsgeschichte von `18` steht noch «vier» (RS-03). |
| RN-06 | geschlossen | «Es endet die Profilwahl, nicht die Anmeldung» mit Folge «App-Token und Gerätetoken bleiben gültig» in `12:1159` (SM-57), `17:845` (AK-L-366: 403 `profile_required`, kein 401; `session.go:373-374`), `03:469` (LTV-009.15), `07:1626` und `:2162`, `08:288`, `04:1787-1789`, `11:1248`, `14:235`, `18:708` (RP-22), `20` NF-5. Überall als Festlegung des Koordinators gekennzeichnet. |
| RN-07 | geschlossen | Das erstmalige Setzen einer PIN ist ausgenommen: `12:1159` («das erstmalige Setzen einer PIN ist nicht Teil von E-28-63»), `17:845` (Fall (c) «entfällt»), `03:469`, `08:288`, `20` NF-5. «Ersetzt oder entfernt» gilt in allen Papieren. |
| RN-08 | geschlossen | `04:2194`: «Vorgabe (Festlegung der Architektur; E-28-29 regelt nur den Werkszustand des Vorladens)». |
| RN-09 | geschlossen | Der Geltungsbereich des Schalters (auch «automatisch», nicht «dauerhaft», «zeitgesteuert», Zuschauer, Aufnahmen, Prüfungen) ist als Festlegung gekennzeichnet in `04:775-779`, `02:166`, `15:52-57`, `20` NF-1. |
| RN-10 | geschlossen | «App-Ausgaben dürfen kurz nach dem Server-Release folgen» ist als Festlegung gekennzeichnet in `03:64`, `16:58`, `17:597`, `18:104-105`, `:341`, `:596`, `14:1887`; `20` NF-6. |
| RN-11 | geschlossen | `02:30-33`: «jede Stufe ab 1a ist ein Release, Stufe 0 hat kein eigenes Release; jede Stufe mit sichtbarer Funktion für Zuschauer liefert alle drei Clients». `18:96-100` gleich («etwa H, L, W haben keine App-Ausgabe»). |
| RN-12 | geschlossen | `18:76-79`: «E-28-44 (b), E-28-55 (b) und E-28-56 (b) … ebenso E-28-34: (b), wenn V-6 es bestätigt, sonst (a)». |
| RN-13 | teilweise | `20` ist nachgeführt: kein «Nachzug steht aus» mehr, Absatz «Stand der Papiere» (`20:54-58`), Kopf `:3-5`. Offen ist der zweite Teil: `docs/planning/04-entscheidungen.md:144` sagt weiter «Alle übrigen Antworten entsprechen der Vorgabe», obwohl bei E-28-12 (b) und E-28-56 die Vorgabe offen war und Marco die Empfehlung gewählt hat (`20:79`, `:123`). Siehe RS-04. |
| RN-14 | geschlossen | «ist kein Limit» in `CLAUDE.md:99-102`, `docs/planning/03-plan-v1.md:30`, `docs/spec/01-anforderungen-v1.md:416-418`. |

## Mockup-Befunde RQ-01 bis RQ-12

| Kennung | Urteil | Beleg |
|---|---|---|
| RQ-01 | geschlossen | Im Browser: Profil Anna, Deckel «Live-TV» aus (Schalter `aria-pressed` wahr, dann falsch). `#/live/recordings/profiles` zeigt «Aufnahmen meiner Profile», «Zum Abspielen braucht dein Profil selbst Live-TV. Sehen und Löschen geht trotzdem», Luca (11 Aufnahmen) und Mia (4). Aufgeklappt: Knöpfe «Löschen», kein «Abspielen». Das Detail `#/live/recordings/rec-luca-scb` zeigt «Du siehst sie als Hauptprofil» mit «Löschen». `#/live/recordings` zeigt «Nicht gefunden» (richtig). `#/settings/profiles` (LS-21) enthält «Aufnahmen meiner Profile». Quelle: `viewer-a-2.js` (Filter nach `rights(k.id).recordings` entfernt). |
| RQ-02 | geschlossen | `web/js/core.js:464`: `aria-expanded="${!!open}"`. Über 117 Adressen (Web 56, TV 29, Handy 32): 0 Seiten mit `aria-expanded="null"`. |
| RQ-03 | geschlossen | Zustand «Kontingent voll» in Web, TV und Handy: «Speicher des Kontos: 201 GB von 200 GB belegt», «Der Speicher des Kontos ist voll (201 GB von 200 GB)», «Kontingent überschritten», «Die laufende Aufnahme wurde fertig aufgenommen». Der Überlauf steht, in allen drei Clients, ohne Konsolenfehler. Das Zuschauerkonto hat 200 GB (`live-data.js:20`, im Kommentar als erhöhter Wert begründet); 20-GB-Konten stehen in der Verwaltung (`live-data.js:364-366`). |
| RQ-04 | geschlossen | axe über alle 117 Adressen mit den Regeln `aria-valid-attr-value`, `aria-allowed-attr`, `aria-required-parent`, `aria-required-children`, `aria-allowed-role`: 0 Verstösse (laut Review 8 vorher auf mehreren Seiten). |
| RQ-05 | geschlossen | `admin-b-2.js:556`: «Vorgaben für Aufnahmen und Timeshift, ihre Speicherorte und die Grösse des Startpuffers»; «drei Speicherorte» ist weg. |
| RQ-06 | teilweise | Im Mockup behoben: «kein Ton seit 20:30» gehört jetzt zu phoenix (`live-data.js:336`), 3sat ist nur «zurückgestellt» seit 20:36. In `15` stehen noch die alten Angaben: `15:801` «3sat · kein Ton seit 20:30» und `15:120`, `:266`, `:674` «20:31». Siehe RS-01. |
| RQ-07 | geschlossen | `viewer-b-2.js:49`: «Du und das Hauptprofil bekommen …». |
| RQ-08 | geschlossen | Kein Entscheidvermerk (E-28-nn, «Entschieden am») mehr in sichtbaren Texten der Oberfläche; die übrigen Treffer sind Code-Kommentare (`viewer-b-2.js:179`, `live-data.js:20`) und die Hilfe im Zustandsfeld. |
| RQ-09 | teilweise | Die Glockentexte stimmen jetzt zur neuen Regel (`viewer-a-2.js`: «Wähle dein Profil neu und gib die neue PIN ein …»). Ob die Meldungen auf einer schon offenen Seite live erscheinen, habe ich nicht nachgeprüft; der Quelltext zeigt dazu keine Änderung. Niedrig. |
| RQ-10 | teilweise | Die Wochentag-Knöpfe tragen volle Namen als `aria-label` (`viewer-b-2.js:599`, `:652`). «Wochentage (freiwillig)» steht weiter nur im Web (`viewer-b-2.js:608`), TV und Handy sagen «Wochentage». Siehe RS-05. Fokus nach Escape auf der Direktadresse nicht nachgeprüft. |
| RQ-11 | teilweise | Behoben: LA-03 Schalter heisst sichtbar und im Namen «Kanalnummern der Quelle übernehmen» (`admin-a.js:411`); `<link rel="icon" href="data:,">` in allen vier `index.html`; `landmark-no-duplicate-banner` tritt nicht mehr auf; `list` nur noch auf 2 Seiten (vorher 2 andere; die Genre-Knöpfe in `viewer-a.js` tragen kein `role="list"` mehr). Offen: `label-content-name-mismatch` auf 93 von 117 Adressen (Kopfzeile, Suche, Glocke). Das war vorbestehend und niedrig. |
| RQ-12 | geschlossen | `mockups/28-live-tv/README.md:3` und `BAUKASTEN.md:3`: «Fassung 4». |

**Mockups sonst:** `node --check` auf 43 `.js`-Dateien: 0 Fehler. 117 Adressen (Index; die Seitenliste im Register zählt 121 Einträge: 33 Web, 25 Verwaltung, 30 TV, 33 Handy) geladen bei 1440 (Web, Verwaltung), 1920 (TV) und 1100 (Handy): 0 Seitenfehler, 0 Konsolenfehler, 0 fehlgeschlagene Anfragen ausser `shared/img`, 0 Treffer «undefined», «NaN», «[object Object]», 0 Seiten mit waagrechtem Überlauf.

## Festlegungen NF-1 bis NF-8 in `20`

Jede Zeile von `20:147-154` stimmt mit den Papieren überein:

| Nr. | Prüfung |
|---|---|
| NF-1 | Gleich in `04:775-779`, `02:166`, `03:1412`, `15:52-57`, `17:837`. |
| NF-2 | Gleich in `04:783-788`, `03:1412`, `06:164`, `15:56`, `18:399`. |
| NF-3 | Gleich in `04:1089-1103`; die Kurzformen in `02`, `03`, `11`, `15`, `18` sind gleich geordnet. «Einem Vorladen weicht ein Dauersender nie» steht in `04:1107-1109`. |
| NF-4 | Gleich in `04:535-538`, `03:1411`, `11:241`, `15:689-693`, `17:802`. |
| NF-5 | Gleich in `12:1159`, `17:845`, `03:469`, `07:1626`, `08:288`, `04:1787-1789`, `14:235`, `18:708`. |
| NF-6 | Gleich in `03:64`, `16:58`, `17:597`, `18:104`, `:341`, `:596`, `14:1887`. |
| NF-7 | `14:1663-1667` (F-12) trägt den Vermerk. Reststelle `15:1013-1014`, siehe RS-02. |
| NF-8 | `18:380` und `:420`, `07:871-872` und `:2205`, `12:399`, `17:846` gleich. «Angelegt wird erst mit der Funktion» steht in `18:380` und `07`. |

**Weitere Stellen mit «Festlegung des Koordinators»:** Die Suche (75 Treffer in `02` bis `18`, ADR 0046, `CLAUDE.md`,
Spec, Status) zeigt nur diese Themen: Reihenfolge des Weichens, Ein-Strom-Betrieb, Geltungsbereich des Schalters,
Sender mit mehreren Quellen, Profilwahl beim PIN-Ersatz, App-Ausgaben, Navigation. Das sind NF-1 bis NF-7. NF-8
trägt in den Fachpapieren die Wörter «Form in Stufe 2, Funktion in Stufe H» ohne den Vermerk; das ist harmlos,
weil es nur ein Planungsschnitt ist. **Keine Festlegung fehlt in der Tabelle.**

## Marcos Wort und Freigabe

- Die Suche nach «Marcos Wort», «auf dein Wort», «Marcos Antwort» in `02` bis `18`, ADR 0046 und `CLAUDE.md`
  findet nur Dinge, die in der Antworttabelle von `20` stehen: die fünf Abweichungen (E-28-02 und -29, -30, -10, -60,
  -46), die Abstriche zu E-28-44, die Beschlüsse E-28-16, -25, -39, -42, -43, -49, -53, -63, -68. Die Festlegungen
  stehen nirgends als Marcos Wort; Beispiele dafür sind `15:54` («Marcos Wort ist der Schalter für das Vorladen;
  dieser Geltungsbereich … sind eine Festlegung») und `03:1411` («Marcos Wort ist: Ein Dauersender ohne Abnehmer
  weicht …; die Reihenfolge … ist eine Festlegung»).
- «Konzept freigegeben» oder eine Baufreigabe steht nirgends als erteilt. Alle Köpfe, `20:50-52`, Spec, Entscheidungsprotokoll
  `:144` und `CURRENT_STATUS.md:28-31` sagen «steht aus».

## Zahlen

| Zahl | Soll | Ergebnis |
|---|---|---|
| Anforderungen | 934 | nachgezählt: 459 (`LTV-nnn.nn`, ohne die eine «entfällt»-Zeile LTV-014.82 gerechnet) + 475 (`LTV-Q-nn.nn`) = 934; `22:1579` nennt dasselbe. |
| Ausschlüsse | 75 | 45 (`.X-` ohne die entfallene LTV-014.X-01) + 1 (`LTV-Q-12.X-01`) + 29 (`LTV-X-nn`) = 75; `03:1683`, `22:1593`. |
| Abnahmekriterien | 370 | nachgezählt: 370 Zeilen `**AK-L-nnn**` in `17`. |
| mit T oder M | 595 | nachgezählt: 371 + 11 (Entscheide) + 203 + 10 (Querschnitt) = 595; Verteilung T 583, M 21, S 376 wie `22`. |
| Sicherheitsmassnahmen | 58 | nachgezählt: SM-01 bis SM-58 in `12`. |
| Bedrohungen | 68 | nachgezählt: BD-01 bis BD-68 in `12`. |
| Operationen | 115 | nicht nachgezählt; `08:307`, `:1953`, `:1966`, `:2021`, `22:1587`, `CURRENT_STATUS.md:27` einheitlich. |
| Mockup-Seiten | 121 | nachgezählt im Register (`reg-*.js`): 33 + 25 + 30 + 33 = 121; `19:39`, `:262`, `23:199`, Status. |
| Fragen | 69 | `20`, `21`, `23`, `README.md`, Status einheitlich. |
| abweichende Antworten | 19 | 19 Zeilen mit Fettdruck in der Antworttabelle von `20`; `20:57`, Status `:19`. |
| Abweichungen vom Auftrag | 5 | `02:160`, ADR, Spec, `04-entscheidungen.md:144`, `21:156`, `:159`, `CURRENT_STATUS.md:19-22`; nur `18:876` und `:887` (Verlauf) sagen noch «vier». |
| Festlegungen | 8 | `20:4`, `:140`, `:16`, `README.md:23-24`, `21:168`, `23:212`, Status `:29`. |

Die Zahlen stimmen in `README.md`, `20`, `21`, `22`, `23` und `docs/dev/CURRENT_STATUS.md`, soweit sie dort genannt sind.

## Form

- Kein «ß» in `docs/planning/28-live-tv/*.md`.
- Tabellenzeilen in den seit `af013961` geänderten Papieren (`02` bis `23`, `README.md`, ADR 0046, `03-plan-v1.md`,
  Spec): jede Zeile hat die Spaltenzahl ihrer Kopfzeile (Skript im Scratchpad, Code-Spannen und `\|` ausgenommen).
  In `docs/planning/04-entscheidungen.md` haben die Zeilen 64, 124-127 und 141 weniger Spalten als die Kopfzeile; sie
  stehen ausserhalb des Diffs und sind alt (RS-07).
- Mermaid-Blöcke in `04` (3), `06` (23), `13` (1), `14` (2): Codezäune paarig, `(`, `[`, `{` ausgeglichen,
  `alt/loop/opt/par/box/rect/subgraph` und `end` gleich viele je Block.

## Neue Befunde

| Kennung | Schwere | Datei:Zeile | Befund | Vorschlag |
|---|---|---|---|---|
| RS-01 | niedrig | `15-administration.md:801`, `:120`, `:266`, `:674` gegen `19-mockups.md:295`, `shared/live-data.js:336` | `15` nennt in der Diagnose «3sat · kein Ton seit 20:30» und die Zeit 20:31 für das Zurückstellen von 3sat. Das Mockup zeigt «kein Ton» bei phoenix und das Zurückstellen seit 20:36. Ein zurückgestellter Sender kann keinen Ton verlieren. | `15:801` auf «phoenix» ändern und die Zeit auf 20:36 setzen (oder die Mockups auf 20:31). |
| RS-02 | niedrig | `15-administration.md:1013-1014` gegen `20` NF-7 und `14:1663-1667` | Der Satz zu LA-26 sagt «Ausblenden entfernt nur den Eintrag aus der Navigation». Nach NF-7 bleibt der obere Eintrag «Live-TV» beim Ausblenden im Band stehen. Der Satz ist so nicht mehr eindeutig. | «Ausblenden entfernt den Eintrag aus dem Band «Meine Medien». Der Eintrag oben in der Navigation bleibt, solange das Recht gilt (NF-7).» |
| RS-03 | niedrig | `18-umsetzungsplan.md:876`, `:887` | Die Änderungsgeschichte «Fassung 3 → 4» sagt «die vier Abweichungen» (Zeile 887: «ADR 0046 mit A-1 bis A-12 und den vier Abweichungen»). Als Verlauf stimmt es, liest sich aber wie der heutige Stand; die fünfte steht erst weiter unten (`:902`). | «damals vier; seither fünf, E-28-46 (RN-05)» anfügen. |
| RS-04 | niedrig | `docs/planning/04-entscheidungen.md:144` | Rest von RN-13: «Alle übrigen Antworten entsprechen der Vorgabe». Bei E-28-12 (b) und E-28-56 hat Marco die Empfehlung gewählt, weil die Vorgabe offen war (`20:79`, `:123`). | «entsprechen der Vorgabe oder, wo die Vorgabe offen war, der Empfehlung». |
| RS-05 | niedrig | `mockups/28-live-tv/web/js/viewer-b-2.js:608` gegen TV und Handy LD-02 | Das Web-Mockup sagt «Wochentage (freiwillig)», TV und Handy «Wochentage». Der gleiche Dialog trägt zwei Beschriftungen. | Einheitlich «Wochentage (ohne Auswahl: alle)» wie im `aria-label` (`:599`). |
| RS-06 | niedrig | `05-streaming-und-fast-zapping.md:738` | Die Zeile «Für welche Quellen» nennt die Regel für Sender mit mehreren Quellen nicht. Sie steht in `04` 6.1, `03`, `06`, `15`, `17`; `05` war in RN-04 als Ziel genannt, aber nicht verlangt. | Einen Verweis «bei mehreren Quellen: `04` 6.1» ergänzen. |
| RS-07 | niedrig | `docs/planning/04-entscheidungen.md:64`, `:124-127`, `:141` | Zeilen mit nur zwei Spalten statt vier. Alt, ausserhalb des Nachzugs, aber die Tabelle ist damit an diesen Stellen verschoben dargestellt. | Bei Gelegenheit auf vier Spalten bringen; nicht Teil von Konzept 28. |

Nebenbefund ohne Nummer: Der Diff seit `af013961` enthält `docs/planning/29-drei-umgebungen.md` (anderer Zweig,
eingemergt). Es gehört nicht zu Konzept 28 und wurde nicht geprüft.

## Nicht geprüft

- `docs/dev/VERTRAEGLICHKEIT.md`, Code und Server (nur Papiere und Mockups).
- Operationen (115): nur die Nennung verglichen, nicht die Tabellen in `08` nachgezählt.
- Ob jede der 595 Anforderungen einem `AK-L` zugeordnet ist (Aufgabe von `22`; dort 595 von 595 gemeldet).
- Zahl der Tabellen in `07` (31 in `22`, in `07` selbst «32 + 7» laut Review 8): nicht nachgezählt.
- Mockups: Live-Aktualisierung der Glocke (RQ-09), Fokus nach Escape auf Direktadressen (RQ-10), Tastaturtests auf
  TV und Handy, Echtbild-Zustand, Bildschirmleser, Farbkontrast, Zoom 200 %. Der Browserlauf deckt 117 Adressen
  bei einer Breite je Client ab; die kleinen Breiten (768, 390, 320) habe ich nicht wiederholt.
- Der volle axe-Lauf (alle Regeln): nur die Regeln aus RQ-02, RQ-04 und RQ-11 sind gelaufen.
- Spec-Nachtrag und Plan nur an den Stellen zu E-28-02 und E-28-46 gelesen.
