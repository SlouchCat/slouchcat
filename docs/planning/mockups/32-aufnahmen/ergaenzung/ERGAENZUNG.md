# Ergänzung zum Mockup V3: Aufnahmen (Konzept 32)

Stand 20. Dezember 2026: von Marco am 20. Dezember 2026 freigegeben, als Vorlage für die Pakete 6 und 7. Die 13 Weichen
sind entschieden (E-M9 bis E-M21, Konzept 32 Abschnitt 14.10); jede öffnet mit der gewählten
Möglichkeit, die nicht gewählten bleiben unter `~a`, `~b`, `~c` ansehbar und sind als «nicht gewählt» gekennzeichnet. Klickbare Ergänzung zum Mockup V3 für Web, Handy und Android
TV, im Stil von V3. Öffnen: `index.html` direkt im Browser (läuft per `file://`, ohne Server, ohne Netz). Einstieg
ist die Übersicht (`#uebersicht`); jede Ansicht hat ihre eigene Adresse `#gerät/name`, jede Möglichkeit einer
Weiche `#gerät/name~a`. Die Tabellen unten nennen alle Adressen, auch jede Möglichkeit.

Oben an jeder Ansicht stehen Nummer, Adresse, **Herkunft**, die Punkte der Mindestliste und die Tasten. Als
Herkunft gelten nur Quellen im Repository: Abschnitte von Konzept 32 (etwa «14.3», «13.4 (V-1)»), die Entscheide
E-M1 bis E-M8, die harten Regeln aus `CLAUDE.md` («Regel 12») und der Auftrag. Was kein Konzeptabschnitt deckt,
heisst «Vorschlag der Ergänzung, mit der Freigabe angenommen (20. Dezember 2026)»; Weichen nennen ihren Entscheid
(E-M9 bis E-M21). Jede Weiche sagt unter ihren Möglichkeiten in einem Satz, was
sie im Konzept oder im Produkt ändert. Unten klappt «Was ist hier neu gegenüber V3?» auf. Das Vorschau-Profil oben
rechts (Andrea = Hauptprofil, Luca, Kinderprofil, Ohne TV) zeigt Rechte und Altersregel, wie der Server sie liefern
würde; der Client entscheidet nichts (Regel 12).

## Regeln, die hier gelten

- Keine echten Bilder: keine Cover, Standbilder, Senderlogos, keine Bilddaten, keine Bildadressen. Flächen mit
  Verlauf stehen für Poster, Kästchen mit Kürzel für Senderlogos; ein Sender ohne Logo bekommt ein neutrales
  Zeichen und seinen Namen. Kein Ordner `img`.
- Sender, Sendungen, Profile und Konten sind erfunden und gegen bekannte Marken geprüft; Adressen nur unter
  `example.org`.
- Alles lokal: keine Schriften, Skripte oder Stile von fremden Servern; eine Content-Security-Policy im Kopf
  sperrt Bilder, Schriften und Netz.
- Gestaltungsregeln des Projekts: Aufklappbares ist zu (der Kopf nennt den Inhalt in einer Zeile), Rahmen von
  Bedienelementen mindestens 3:1, gedämpfter Text mindestens 8:1, Anlegen und Bearbeiten im selben Formular.
  Die helleren Werte unten sind die Vorlage; dafür überschreibt `css/ergaenzung.css` drei Werte von V3.
- Masse je Gerät: Handy-Ziele mindestens 48 dp (Rahmen 420 px für 412 dp), Fernseher kleinste Schrift 13 sp
  (Rahmen 16:9 höchstens 1190 px für 960 dp, also 16,5 px), Dichte der TV-Shell mit Kacheln und Reihen; Dialoge,
  Seitenmenüs und Meldungen des Fernsehers liegen im Bild 16:9.
- Im Produkt gelten die Tokens aus `packages/design-tokens` und die Texte aus `web/src/locales`, nicht die Werte
  dieses Mockups. Die Einzelheiten einer Aufnahme zeigen keine Altersfreigabe (E-M10); die Möglichkeit a der
  Weiche dazu ist nicht gewählt.

## Bewusste Entscheide dieser Fassung

- Der Knopf «Aufnehmen» in der Senderzeile zeigt nur das Zeichen, wie in V3; sein Name steht für Bildschirmleser
  und im Hinweis beim Zeigen. Das ist Absicht (E-M4 legt Stern vor Aufnahme fest, nicht ein Wort).
- Die kleinste Schrift der Web-Ansichten (etwa die Oberzeile der Ersatzkarte im Raster) bleibt klein wie in V3;
  sie steht immer neben grösserem Text, der dasselbe sagt.
- Wahlkarten (Radio): Die Eingabe deckt die ganze Karte, der Kreis ist ihr Hintergrund; das ganze Etikett ist das
  Ziel. Sprunglink und Schieber haben ihr Mass auch ohne Fokus (Web 24 px und mehr, Handy 48 dp).
- Die Auswahl im Programmführer legt sich unter die Zelle; fehlt unten Platz, rollt die Seite, statt die Zeile
  darüber halb zu verdecken.
- Der Name einer Karte für Bildschirmleser ist ihr sichtbarer Text (kein abweichender `aria-label`); dasselbe gilt
  für die Zellen des Programmführers, deren Sender und Zeit als ausgeblendeter Text folgen.

## Ansichten

### Web (48 Ansichten)

| Nr. | Ansicht | Adresse | Herkunft | Neu gegenüber V3 |
|---|---|---|---|---|
| W1 | Fernsehen mit Aufnahmebereich | `#web/fernsehen` | E-M4, Konzept 14.2, 21.5 | Stern vor Aufnahme, Block «Serienaufnahmen», Wartende zuerst, Sprunglink |
| W2 | Sofortaufnahme mit Programmdaten | `#web/sofortaufnahme` | Konzept 14.5, 10.4 | Dialog «Sendung aufnehmen» aus der Senderzeile, ohne Poster |
| W3 | Sofortaufnahme ohne Programmdaten (Dauer) | `#web/sofortaufnahme-ohne-programmdaten` | Konzept 7.5, 14.5 | Dauer 30, 60, 90, 120 oder 180 Min. statt «Nur diese Sendung» |
| W4 | Kontingent erreicht: Planen mit Warnung | `#web/kontingent-planen` | E-M5, Konzept 8.2, 14.5 | Warnung oben, Knopf «Programmieren» bleibt |
| W5 | Kontingent erreicht: Sofortaufnahme, Ablehnung als Meldung | `#web/kontingent-sofort` | E-M5, Konzept 14.5, 21.5, Regel 12 | Warnung «im Moment nicht», Knopf bleibt, 409 als Meldung |
| W6 | Tastatur: «Aufnehmen» ohne eigenen Tab-Halt | `#web/tabfolge` | E-M4, Konzept 14.2 | Tab hält nur an der Zeile; → erreicht Stern und «Aufnehmen» |
| W7 | Speicher fast voll | `#web/speicher-fast-voll` | Konzept 8.4, 14.4 | Balken in Warnfarbe ab 90 % mit «Speicher fast voll» |
| W8 | Kontingent erreicht | `#web/kontingent-erreicht` | Konzept 8.2, 8.4 | Balken rot mit «Kontingent erreicht: …» |
| W9 | Aufnahmeordner nicht verfügbar | `#web/ordner-nicht-verfuegbar` | Konzept 8.4, 14.4 | Satz statt Balken, Wartende mit Grund |
| W10 | Aufnahmebereich leer | `#web/bereich-leer` | Konzept 14.2 | Jeder Block mit seinem Satz |
| W11 | Aufnahmebereich lädt | `#web/bereich-laden` | Konzept 14.10 | Ruhige Flächen in der Form der Blöcke |
| W12 | Aufnahmebereich mit Fehler je Block | `#web/bereich-fehler` | Konzept 14.10 | Fehler je Block mit «Erneut versuchen» |
| W13 | Programmführer mit drei Kennzeichen | `#web/programm` | E-M1, Konzept 14.3, 14.10 | «Geplant», «Läuft», «Serie» mit Wort; Klick öffnet die Auswahl |
| W14 | Auswahl: künftige Sendung | `#web/programm-auswahl-kuenftig` | E-M1, Konzept 14.3 | «Schauen» vorgewählt, darunter «Aufnehmen» |
| W15 | Auswahl: laufende Sendung | `#web/programm-auswahl-laufend` | E-M1, Konzept 14.3 | «Aufnehmen» startet eine Sofortaufnahme |
| W16 | Auswahl: schon geplante Sendung | `#web/programm-auswahl-geplant` | E-M1, Konzept 14.3 | «Aufnahme öffnen», «Aufnahme absagen» |
| W17 | Auswahl: Sendung wird gerade aufgenommen | `#web/programm-auswahl-aufnahme-laeuft` | E-M1, Konzept 14.3 | «Aufnahme öffnen», «Aufnahme beenden», «Serienregel öffnen» |
| W18 | Auswahl: Sendung einer Serienregel | `#web/programm-auswahl-serie` | E-M1, Konzept 14.3 | Geplante Folge mit «Serienregel öffnen» |
| W19 | Auswahl: wartende Aufnahme | `#web/programm-auswahl-wartend` | E-M1, Konzept 14.3 | Kennzeichen «Geplant», in der Auswahl «Wartend» mit Grund |
| W20 | Fertig: Filter, Suche, Etiketten, Ersatzkarten | `#web/aufnahmen-fertig` | E-M3, E-M8, Konzept 14.4 | Filter «Alle», «Filme», «Serien», «Sendungen», Suchfeld; Zustand als Etikett |
| W21 | Alle Zustandsetiketten und Hinweise | `#web/aufnahmen-zustaende` | Konzept 7.1, 14.4, 14.10 | Sieben Zustände, Gründe und Hinweise in einem Satz |
| W22 | Läuft gerade | `#web/aufnahmen-laeuft` | Konzept 14.4, 13.4 (V-1) | Reiter in der Adresse; «Erstellt von» an jeder Karte |
| W23 | Geplant mit Wartegründen | `#web/aufnahmen-geplant` | Konzept 7.1, 14.2, 14.4 | Wartende zuerst, vier Wartegründe, verschobene und gleichzeitige Planungen |
| W24 | Serienregeln mit Zustand | `#web/aufnahmen-serienregeln` | Konzept 7.6, 14.4, 13.4 (V-2) | «Aktiv», «Ruht», «Sender fehlt», «Grenze erreicht» |
| W25 | Reiter auf /tv/recordings | `#web/reiter` | Konzept 14.4 | Vier Bereiche als Reiter mit Zahl, darunter die Filter als Chips |
| W26 | Ersatzkarte und Einzelheiten ohne Treffer | `#web/ersatzkarte` | E-M8, Konzept 14.4 | Senderzeichen, Oberzeile, Titel, Datum; keine Zeile «Vorschaubild» |
| W27 | Ersatzkarte: Sender ohne Logo | `#web/ersatzkarte-ohne-logo` | E-M8, Konzept 14.4 | Neutrales Zeichen und der Sendername statt Logo |
| W28 | Löschen im Testbetrieb | `#web/loeschen-testbetrieb` | Konzept 17.2, Regel 13 | Nach «Löschen» meldet die Oberfläche die Antwort 409 sandbox als Satz |
| W29 | Serie: Aktionen im Menü der Folge | `#web/serie` | E-M6, Konzept 14.4, 13.4 (V-1) | Kein Löschen der ganzen Serie; Menü je Folge; «Erstellt von» |
| W30 | Serie: Menü einer Folge offen | `#web/serie-menue-folge` | E-M6, Konzept 14.4, 14.6 | «Zuordnung korrigieren» und «Löschen» gelten nur für diese Folge |
| W31 | Aktionen je Folge im Menü «…» | `#web/folgenmenue` | E-M6, Konzept 14.4 | Ein Menü «…» je Folge statt Knöpfe an jeder Zeile |
| W32 | Player der laufenden Aufnahme | `#web/player-laufend` | Konzept 11.3, 14.5 | Wachsende Zeitleiste, Ende des Aufgezeichneten sichtbar |
| W33 | Live-Player: Sender wird aufgenommen | `#web/player-live-aufnahme` | Konzept 14.2, 14.5 | Etikett «Aufnahme», Knopf «Aufnahme beenden» |
| W34 | Benachrichtigungen: Aufnahme fehlgeschlagen oder unvollständig | `#web/eingang` | Konzept 15, 14.10 | Zwei neue Arten auf der vorhandenen Seite «Benachrichtigungen»; Meldung nach aussen ohne Titel |
| W35 | Profil ohne Fernsehrecht | `#web/ohne-fernsehrecht` | Konzept 9.1, 14.2, Regel 2 | Weder «Fernsehen» noch «Aufnahmen» in der Navigation |
| W36 | Fernsehen ohne Aufnahmen (kein Ordner) | `#web/fernsehen-ohne-aufnahmen` | Konzept 14.2, 18 | Kein Bereich, kein Eintrag, keine Aufnahme-Knöpfe |
| W37 | Programmführer ohne Aufnahmen (kein Ordner) | `#web/programm-ohne-aufnahmen~a`<br>`#web/programm-ohne-aufnahmen~b` | Konzept 14.2, 18, E-M9 | Keine Kennzeichen; Weiche: Auswahl nur mit «Schauen» oder direkt schauen |
| W38 | Verwaltung: Ordner in Ordnung, Kontingente | `#web/verwaltung` | Konzept 6.1, 8.1, 14.7, Regel 4 | Ordnerwahl statt Textfeld, sechs Prüfungen, Vorgabe 50 GB, Aktuelle Lage ohne Titel |
| W39 | Verwaltung: Ordner nicht festgelegt | `#web/verwaltung-nicht-festgelegt` | Konzept 6.1, 8.1, 14.7, Regel 4 | Einziger Ort, an dem «nicht festgelegt» erscheint |
| W40 | Verwaltung: Ordner nicht verfügbar | `#web/verwaltung-nicht-verfuegbar` | Konzept 6.1, 8.1, 14.7, Regel 4 | Fehlgeschlagene Prüfung im Klartext, «Erneut prüfen» |
| W41 | Verwaltung: Ordnerwahl offen | `#web/verwaltung-ordnerwahl` | Konzept 6.1, 8.1, 14.7, Regel 4 | Wurzeln, Unterordner, Bibliotheken abgelehnt |
| W42 | Verwaltung: Ordner von produktiv (Testbetrieb) | `#web/verwaltung-testbetrieb` | K32-T-12, K32-S-18, Konzept 17.2, 14.7, Regel 13 | Zustand «Nur lesbar»: gleiche Installation, anderer Betrieb |
| W43 | Verwaltung: Ordner einer anderen Installation | `#web/verwaltung-fremde-marke` | K32-T-12, Konzept 6.1, 8.1, 14.7, Regel 4 | Zustand «Andere Installation»: Marke passt nicht |
| W44 | Verwaltung: Übersicht mit Grund «Aufnahme» | `#web/verwaltung-uebersicht` | Konzept 13.2, 14.7 | «Ohne Zuschauer empfangen» nennt den Grund «Aufnahme», ohne Titel |
| W45 | Verwaltung: Konto entfernen nennt die Aufnahmen | `#web/verwaltung-konto-loeschen` | Konzept 14.7, 16.4 | Der vorhandene Dialog mit einem Satz mehr: Zahl und Grösse der Aufnahmen |
| W46 | Statistik: Reiter «Aufnahmen» | `#web/statistik` | E-M7, Konzept 16.3, 13.4 (V-5) | Balken je Tag nach Ausgang gestapelt, Tabelle als Textalternative, Kachel «Laufende Aufnahmen» |
| W47 | Weiche: Altersfreigabe in den Einzelheiten | `#web/weiche-freigabe~a`<br>`#web/weiche-freigabe~b` | Konzept 14.4, E-M10 | Zeigen mit der Bezeichnung des Freigabelands oder weglassen wie die Bibliothek |
| W48 | Weiche: «Serie aufnehmen» an einer laufenden Sendung | `#web/weiche-serie-laufend~a`<br>`#web/weiche-serie-laufend~b` | Konzept 7.1, 7.6, 14.5, E-M11 | Nimmt die Serie die laufende Folge mit oder erst die nächste? |

### Handy (21 Ansichten)

| Nr. | Ansicht | Adresse | Herkunft | Neu gegenüber V3 |
|---|---|---|---|---|
| H1 | Fernsehen ohne Live-Bild, Leiste des Fernsehens | `#handy/fernsehen` | E-M2, E-M4, Konzept 14.8, 21.5 | Senderliste mit «Zuletzt gesehen», darunter der Aufnahmebereich; Leiste «Fernsehen», «Programm», «Aufnahmen» |
| H2 | Programm mit Kennzeichen | `#handy/programm` | E-M1, Konzept 14.3, 14.8 | Kennzeichen wie im Web; Antippen öffnet die Tafel |
| H3 | Tafel: künftige Sendung | `#handy/programm-tafel-kuenftig` | E-M1, Konzept 14.3, 14.8 | «Schauen» zuoberst, darunter «Aufnehmen» |
| H4 | Tafel: geplante Folge einer Serienregel | `#handy/programm-tafel-geplant` | E-M1, Konzept 14.3, 14.8 | «Aufnahme öffnen», «Aufnahme absagen», «Serienregel öffnen» |
| H5 | Sofortaufnahme ohne Programmdaten (Tafel) | `#handy/sofortaufnahme-ohne-programmdaten` | Konzept 7.5, 14.5, 14.8 | Derselbe Inhalt wie der Dialog, als Tafel von unten |
| H6 | Kontingent erreicht: Sofortaufnahme | `#handy/kontingent-sofort` | E-M5, Konzept 14.5, 14.8 | Warnung, Knopf bleibt, Ablehnung als Leiste |
| H7 | Aufnahmen: Fertig mit Filtern und Suche | `#handy/aufnahmen` | E-M3, E-M8, Konzept 14.4, 14.8 | Wie im Web, zwei Karten je Reihe |
| H8 | Aufnahmen: Läuft gerade | `#handy/aufnahmen-laeuft` | Konzept 14.4, 14.8 | Karten wie im Aufnahmebereich |
| H9 | Aufnahmen: Geplant mit Wartegründen | `#handy/aufnahmen-geplant` | Konzept 7.1, 14.4, 14.8 | Wartende zuerst; Menü «…» als Tafel |
| H10 | Aufnahmen: Serienregeln | `#handy/aufnahmen-serienregeln` | Konzept 7.6, 14.4 | Zustand der Regel mit Wort |
| H11 | Serie: Menü je Folge | `#handy/serie` | E-M6, Konzept 14.4, 14.8 | Kein Löschen der ganzen Serie; «…» je Folge öffnet eine Tafel |
| H12 | Serie: Tafel einer Folge | `#handy/serie-menue-folge` | E-M6, Konzept 14.8 | «Abspielen», «Zuordnung korrigieren», «Löschen» |
| H13 | Metadaten korrigieren: Tafel in voller Höhe | `#handy/korrektur` | Konzept 14.6, 14.8, 21.5 | Suchfeld oben, Treffer ohne Bilder |
| H14 | Einzelheiten ohne Treffer (Ersatzkarte) | `#handy/ersatzkarte` | E-M8, Konzept 14.4, 14.8 | Ersatzkarte oben statt Einzelbild, darunter Titel und Aktionen |
| H15 | Player der laufenden Aufnahme | `#handy/player-laufend` | Konzept 11.3, 14.5, 14.8 | Wachsende Zeitleiste |
| H16 | Meldung: Aufnahme fehlgeschlagen, unvollständig | `#handy/meldung` | Konzept 14.8, 15, 14.10 | Mitteilung ohne Titel; unter «Benachrichtigungen» mit Titel; Antippen öffnet die Aufnahme |
| H17 | Profil ohne Fernsehrecht: «Mehr» ohne «Fernsehen» | `#handy/ohne-fernsehrecht` | Konzept 9.1, E-M7 | Unterleiste der App, kein «Fernsehen», keine Statistik, keine Verwaltung |
| H18 | Fernsehen ohne Aufnahmen (kein Ordner) | `#handy/fernsehen-ohne-aufnahmen` | Konzept 14.2, 18 | Nur die Senderliste; Leiste ohne «Aufnahmen» |
| H19 | Weiche: Leiste des Fernsehens ab 700 dp | `#handy/breit-fernsehen~a`<br>`#handy/breit-fernsehen~b`<br>`#handy/breit-fernsehen~c` | Konzept 14.8, 21.5, E-M12 | Seitenspalte des Fernsehens, App-Spalte mit Reitern oder verschachtelt |
| H20 | Weiche: Aufnahmebereich unter einer langen Liste | `#handy/weiche-bereich~a`<br>`#handy/weiche-bereich~c` | E-M2, Konzept 14.8, E-M13 | Bereich unter der Liste, mit oder ohne Kurzzeile oben |
| H21 | Weiche: Live-Bild nach der Senderwahl | `#handy/weiche-live-bild~a`<br>`#handy/weiche-live-bild~b` | E-M2, Konzept 14.8, E-M14 | Über der Liste wie heute oder eigene Seite ohne Rahmen |

### Android TV (29 Ansichten)

| Nr. | Ansicht | Adresse | Herkunft | Neu gegenüber V3 |
|---|---|---|---|---|
| T1 | Fernsehen: Senderliste und Aufnahmebereich | `#tv/fernsehen` | E-M2, E-M4, Konzept 14.9, 21.5 | Ohne Live-Bild; Fokus auf dem zuletzt gesehenen Sender; Stern, dann Aufnahme |
| T2 | Sofortaufnahme ohne Programmdaten | `#tv/sofortaufnahme-ohne-programmdaten` | Konzept 7.5, 14.5, 14.9 | Dauer wählen im TV-Dialog |
| T3 | Kontingent erreicht: Sofortaufnahme | `#tv/kontingent-sofort` | E-M5, Konzept 14.5, 14.9 | Warnung, Knopf bleibt, Ablehnung als Meldung |
| T4 | Kontingent erreicht: Planen mit Warnung | `#tv/kontingent-planen` | E-M5, Konzept 8.2, 14.5, 14.9 | Warnung oben im TV-Dialog, «Programmieren» bleibt |
| T5 | Programmführer mit Kennzeichen | `#tv/programm` | E-M1, Konzept 14.3, 14.9 | OK öffnet die Auswahl als Seitenmenü; Aufnahmetaste öffnet «Aufnahme programmieren» |
| T6 | Auswahl: künftige Sendung (Seitenmenü) | `#tv/programm-auswahl-kuenftig` | E-M1, Konzept 14.3, 14.9 | «Schauen» vorgewählt, darunter «Aufnehmen» |
| T7 | Auswahl: Sendung wird aufgenommen | `#tv/programm-auswahl-aufnahme-laeuft` | E-M1, Konzept 14.3, 14.9 | «Aufnahme öffnen», «Aufnahme beenden», «Serienregel öffnen» |
| T8 | Aufnahmen: Reihen oder Reiter (Weiche) | `#tv/aufnahmen~a`<br>`#tv/aufnahmen~b`<br>`#tv/aufnahmen~c` | E-M3, E-M8, Konzept 14.1, 14.9, E-M15 | Reihen je Bereich (TvCardRow); Filter an der Reihe «Fertig» |
| T9 | Aufnahmen: noch keine Aufnahme | `#tv/aufnahmen-leer` | Konzept 14.2, 14.9 | Jede Reihe mit ihrem Satz; Fokus auf «Programmführer» |
| T10 | Aufnahmen: lädt | `#tv/aufnahmen-laden` | Konzept 14.9, 14.10 | Ruhige Flächen in der Form der Kacheln; Fokus bleibt in der Leiste |
| T11 | Aufnahmen: Fehler je Reihe | `#tv/aufnahmen-fehler` | Konzept 14.9, 14.10 | Fehler je Reihe mit «Erneut versuchen», Fokus darauf |
| T12 | Speicher fast voll | `#tv/speicher-fast-voll` | Konzept 8.4, 14.9 | Balken in Warnfarbe ab 90 % mit «Speicher fast voll» |
| T13 | Kontingent erreicht | `#tv/kontingent-erreicht` | Konzept 8.2, 8.4, 14.9 | Balken rot mit «Kontingent erreicht: …» |
| T14 | Aufnahmeordner nicht verfügbar | `#tv/ordner-nicht-verfuegbar` | Konzept 8.4, 14.4, 14.9 | Satz statt Balken, Wartende mit Grund |
| T15 | Serie: Optionen je Folge | `#tv/serie` | E-M6, Konzept 14.4, 14.9 | Knopf «Optionen» je Folge, dazu Menütaste und langes OK |
| T16 | Serie: Seitenmenü einer Folge | `#tv/serie-menue-folge` | E-M6, Konzept 14.9 | «Abspielen», «Zuordnung korrigieren», «Löschen» |
| T17 | Seite einer Folge mit allen Aktionen | `#tv/folge` | E-M6, Konzept 14.9 | Jede Aktion auch ohne Geste erreichbar |
| T18 | Metadaten korrigieren: eigene Seite | `#tv/korrektur` | Konzept 14.6, 14.9 | Texteingabe der Suche (Tastatur der TV-App, Tastatur des Geräts, Spracheingabe); Treffer ohne Bilder |
| T19 | Einzelheiten ohne Treffer (Ersatzkarte) | `#tv/ersatzkarte` | E-M8, Konzept 14.4, 14.9 | Senderzeichen statt Einzelbild; Aktionen als Knöpfe |
| T20 | Player der laufenden Aufnahme | `#tv/player-laufend` | Konzept 11.3, 14.5, 14.9 | Wachsende Zeitleiste im TV-Rahmen |
| T21 | Eintrag «Aufnahmen» in der Leiste | `#tv/eintrag` | Konzept 14.9, 14.10 | «Aufnahmen» direkt nach «Fernsehen», nur mit Fernsehrecht und Ordner |
| T22 | Profil ohne Fernsehrecht | `#tv/ohne-fernsehrecht` | Konzept 9.1, E-M7 | Leiste ohne «Fernsehen» und «Aufnahmen»; keine Statistik |
| T23 | Fernsehen ohne Aufnahmen (kein Ordner) | `#tv/fernsehen-ohne-aufnahmen` | Konzept 14.2, 18 | Nur die Senderliste, kein Eintrag «Aufnahmen» |
| T24 | Weiche: Senderzeile, Programmführer und Aufnahmebereich | `#tv/weiche-senderzeile~a`<br>`#tv/weiche-senderzeile~b`<br>`#tv/weiche-senderzeile~c` | E-M4, Konzept 14.9, E-M16 | Wie Stern, Aufnahme, Programmführer und Bereich auf der Fernbedienung zusammengehen |
| T25 | Weiche: Rahmen der Fernsehseite | `#tv/weiche-rahmen~a`<br>`#tv/weiche-rahmen~b` | E-M2, Konzept 14.9, E-M17 | Liste mit Leiste und Bild als eigene Seite, oder eine Seite ohne Leiste |
| T26 | Weiche: Zurück aus dem Fernsehen | `#tv/weiche-zurueck~a`<br>`#tv/weiche-zurueck~b` | Konzept 14.9, 21.5, E-M18 | Zur Leiste oder zu Start |
| T27 | Weiche: Weg zu den Aufnahmen im Programmführer | `#tv/weiche-programm-aufnahmen~a`<br>`#tv/weiche-programm-aufnahmen~b`<br>`#tv/weiche-programm-aufnahmen~c` | Konzept 14.3, 14.9, E-M19 | Eintrag im Menü der Zelle, Knopf im Kopf oder weglassen |
| T28 | Weiche: Aufnehmen im Live-Bild ohne Aufnahmetaste | `#tv/weiche-live-aufnehmen~a`<br>`#tv/weiche-live-aufnehmen~b`<br>`#tv/weiche-live-aufnehmen~c` | Konzept 11.5, 14.5, 14.9, E-M20 | Knopf in der Senderliste über dem Bild, Menütaste oder Knöpfe in der Einblendung |
| T29 | Weiche: Aktionen an Folge, Karte und Zeile | `#tv/weiche-aktionen~a`<br>`#tv/weiche-aktionen~b`<br>`#tv/weiche-aktionen~c` | E-M6, Konzept 14.9, E-M21 | Knopf neben der Zeile, Menütaste mit Seite, oder nur die Seite |

## Mindestliste (aus 14.10) → Ansichten

| Nr. | Punkt | Ansichten |
|---|---|---|
| 1 | Auswahl im Programmführer mit «Schauen» und Aufnahme-Aktionen | W13, W14, W15, W16, W17, W18, W19, H3, H4, T5, T6, T7, T27 |
| 2 | Drei Kennzeichen «Geplant», «Läuft», «Serie» | W13, H2, T5 |
| 3 | Senderzeile: Stern, dann Aufnahme (E-M4) | W1, W6, H1, T1, T24 |
| 4 | Sofortaufnahme mit und ohne Programmdaten | W2, W3, W48, H5, T2 |
| 5 | Kontingent erreicht: Planen und Sofortaufnahme | W4, W5, H6, T3, T4 |
| 6 | Speicher «fast voll» und «Kontingent erreicht» | W7, W8, T12, T13 |
| 7 | Aufnahmeordner nicht verfügbar | W9, T14 |
| 8 | Aufnahmebereich leer, lädt, Fehler | W10, W11, W12, T9, T10, T11 |
| 9 | «Fertig»: Filter und Suche (E-M3) | W20, W25, H7, T8 |
| 10 | Zustandsetiketten («Abgebrochen» nach «Beenden») | W20, W21, H7, T8 |
| 11 | Ersatzkarte ohne Foto (E-M8) | W20, W26, W27, H7, H14, T8, T19 |
| 12 | «Geplant» mit Wartegründen | W23, W24, H9, H10, T8 |
| 13 | Serie: Menü je Folge, «Erstellt von» (E-M6) | W29, W30, W31, W47, H11, H12, H13, T15, T16, T17, T18, T29 |
| 14 | Player der laufenden Aufnahme | W32, W33, H15, T20, T28 |
| 15 | Ohne Fernsehrecht; Fernsehen ohne Aufnahmen | W35, W36, W37, H17, H18, T22, T23 |
| 16 | Verwaltung (nur Web) | W38, W39, W40, W41, W42, W43, W44, W45 |
| 17 | Statistik, Reiter «Aufnahmen» (nur Web, E-M7) | W46 |
| 18 | Handy und TV nach E-M2 | H1, H2, H3, H4, H7, H17, H18, H19, H20, H21, T1, T8, T21, T22, T23, T24, T25, T26 |

## Vorschläge [A] aus 21.5 → Ansicht

| Nr. | Vorschlag | Abschnitt | Ansicht | Stand (Freigabe vom 20. Dezember 2026) |
|---|---|---|---|---|
| 1 | Handy: Leiste «Fernsehen», «Programm», «Aufnahmen» ersetzt die Unterleiste; Hauptziele nur über Zurück. Ab 700 dp legt die Ergänzung die Anordnung fest | 14.8, 19.1 | H1 `#handy/fernsehen`<br>H19 `#handy/breit-fernsehen` | angenommen |
| 2 | Handy: Liste öffnet mit dem zuletzt gesehenen Sender und «Zuletzt gesehen»; Antippen startet ihn. TV: Fokus auf seiner Zeile | 14.8, 14.9 | H1 `#handy/fernsehen`<br>T1 `#tv/fernsehen` | angenommen |
| 3 | Web: Taste r öffnet direkt «Aufnahme programmieren» | 14.3 | W13 `#web/programm` | angenommen |
| 4 | Web: Leertaste öffnet die Auswahl wie Enter | 14.3 | W14 `#web/programm-auswahl-kuenftig` | angenommen |
| 5 | TV: Aufnahmetaste öffnet im Programmführer den Aufnahmedialog | 14.9 | T5 `#tv/programm` | angenommen |
| 6 | Web, schmal: Sprunglink «Zu den Aufnahmen» vor der Liste | 14.2 | W1 `#web/fernsehen` | angenommen |
| 7 | Web: Aufnahmebereich nach der Liste im Dokument (aside); Tab-Folge der Liste führt nicht hindurch | 14.2 | W1 `#web/fernsehen`<br>W6 `#web/tabfolge` | angenommen |
| 8 | Web: Auf /tv/recordings ist nur «Aufnahmen» markiert | 14.2 | W20 `#web/aufnahmen-fertig` | angenommen |
| 9 | Senderzeile: laufende Aufnahme mit Wort und Zeichen, «Aufnahme beenden» oder «Aufnahme öffnen» | 14.2 | W1 `#web/fernsehen`<br>W33 `#web/player-live-aufnahme` | angenommen |
| 10 | Aufnahmebereich: Wartende zuerst mit «Wartend» und Grund; «Serienaufnahmen» höchstens zwei | 14.2 | W1 `#web/fernsehen`<br>W23 `#web/aufnahmen-geplant` | angenommen |
| 11 | Gewählter Reiter der Seite «Aufnahmen» in der Adresse | 14.4 | W22 `#web/aufnahmen-laeuft` | angenommen |
| 12 | Sofortaufnahme bei Kontingent: Warnung, Knopf bleibt, Ablehnung als Meldung | 14.5 | W5 `#web/kontingent-sofort`<br>H6 `#handy/kontingent-sofort` | angenommen |
| 13 | Verwaltung: ein Knopf speichert alle geänderten Kontingente; Fehler an der Zeile | 14.7 | W38 `#web/verwaltung` | angenommen |
| 14 | Handy: Aktionen als Blatt von unten; Korrektur als Blatt in voller Höhe | 14.8 | H3 `#handy/programm-tafel-kuenftig`<br>H13 `#handy/korrektur` | angenommen |

## Entschiedene Weichen → Ansicht

| Nr. | Ansicht | Adressen | Möglichkeiten | Entscheid | Was sich im Konzept oder Produkt ändert |
|---|---|---|---|---|---|
| 1 | W37 Programmführer ohne Aufnahmen (kein Ordner) | `#web/programm-ohne-aufnahmen~a`<br>`#web/programm-ohne-aufnahmen~b` | a: Auswahl mit nur «Schauen» (nicht gewählt)<br>b: Enter schaut direkt wie heute | **b**, E-M9 | 14.2 nimmt dem Programmführer ohne Aufnahmeordner die Aufnahme-Knöpfe und lässt die Seite, wie sie ist. Offen ist nur, ob Enter dann direkt schaut (b) oder die Auswahl mit «Schauen» allein öffnet (a). |
| 2 | W47 Altersfreigabe in den Einzelheiten | `#web/weiche-freigabe~a`<br>`#web/weiche-freigabe~b` | a: Freigabe im Kopf zeigen (nicht gewählt)<br>b: Weglassen wie in der Bibliothek | **b**, E-M10 | (b) überstimmt 14.4 [Mockup], das die Freigabe in den Einzelheiten zeigt; (a) folgt 14.4. |
| 3 | W48 «Serie aufnehmen» an einer laufenden Sendung | `#web/weiche-serie-laufend~a`<br>`#web/weiche-serie-laufend~b` | a: Serie und diese Folge ab sofort<br>b: Serie ab der nächsten Folge, mit Satz (nicht gewählt) | **a**, E-M11 | Vertrag und Server bleiben in beiden Fällen gleich. (a) Der Client ruft zweimal auf: Serienregel anlegen und zusätzlich die laufende Folge sofort aufnehmen; das bringt einen halben Erfolg mit eigener Meldung, wenn das Kontingent erreicht ist, und eine zweite Aufnahme derselben Folge bei einer späteren Ausstrahlung. (b) ändert nur den Text der Wahlkarte. |
| 4 | H19 Leiste des Fernsehens ab 700 dp | `#handy/breit-fernsehen~a`<br>`#handy/breit-fernsehen~b`<br>`#handy/breit-fernsehen~c` | a: Leiste des Fernsehens als Seitenspalte<br>b: App-Spalte bleibt, Reiter oben (nicht gewählt)<br>c: Unterpunkte unter «Fernsehen» in der App-Spalte (nicht gewählt) | **a**, E-M12 | Füllt die Stelle in 14.8, die «die Ergänzung zum Mockup legt fest» sagt: (a) überträgt die Regel von schmal (Leiste ersetzt die Navigation der App) auf breit; (b) und (c) behalten die Seitenspalte der App und weichen damit für breite Geräte von dieser Regel ab. |
| 5 | H20 Aufnahmebereich unter einer langen Liste | `#handy/weiche-bereich~a`<br>`#handy/weiche-bereich~c` | a: Bereich unter der Liste (nicht gewählt)<br>c: Kurzzeile oben, Bereich unter der Liste | **c**, E-M13 | (a) entspricht dem Konzepttext 14.8 («darunter»); (c) ergänzt die Fernsehseite um eine Kurzzeile über der Liste, die es im Konzept nicht gibt. |
| 6 | H21 Live-Bild nach der Senderwahl | `#handy/weiche-live-bild~a`<br>`#handy/weiche-live-bild~b` | a: Bild über der Liste, Leiste bleibt<br>b: Eigene Seite ohne Rahmen (nicht gewählt) | **a**, E-M14 | (a) behält das heutige Live-Bild der App über der Liste; (b) ändert es in eine eigene Seite wie den Player der Bibliothek. |
| 7 | T8 Aufnahmen: Reihen oder Reiter (Weiche) | `#tv/aufnahmen~a`<br>`#tv/aufnahmen~b`<br>`#tv/aufnahmen~c` | a: Reihen in der Reihenfolge des Aufnahmebereichs<br>b: Reiter wie im Web (nicht gewählt)<br>c: Reihen wie 14.9 («Fertig» vor «Serienregeln») (nicht gewählt) | **a**, E-M15 | (a) ändert die Reihenfolge der Reihen, die 14.9 nennt, im Konzepttext; (b) ersetzt die Reihen aus 14.9 durch Reiter; (c) entspricht dem Konzepttext. |
| 8 | T24 Senderzeile, Programmführer und Aufnahmebereich | `#tv/weiche-senderzeile~a`<br>`#tv/weiche-senderzeile~b`<br>`#tv/weiche-senderzeile~c` | a: Aufnahmetaste, Rechts bleibt Programmführer (nicht gewählt)<br>b: Rechts in die Zeile (E-M4 wörtlich)<br>c: Menütaste an der Zeile, Rechts bleibt Programmführer (nicht gewählt) | **b**, E-M16 | (a) und (c) schränken E-M4 für den Fernseher ein: Die Zeile hat keinen sichtbaren Aufnahmeknopf. (b) ändert die heutige Bedeutung von «Rechts» (heute: Programmführer) und den Test der TV-Senderliste dazu. |
| 9 | T25 Rahmen der Fernsehseite | `#tv/weiche-rahmen~a`<br>`#tv/weiche-rahmen~b` | a: Zwei Seiten: Liste mit Leiste, Bild ohne<br>b: Eine Seite ohne Leiste wie heute (nicht gewählt) | **a**, E-M17 | (a) ändert die heutige Fernsehseite der TV-App (eine Seite ohne Leiste) in zwei Seiten; (b) behält sie und weicht von «Rahmen aus der TV-Shell» in 14.9 ab. |
| 10 | T26 Zurück aus dem Fernsehen | `#tv/weiche-zurueck~a`<br>`#tv/weiche-zurueck~b` | a: Zurück führt zu Start wie in der Shell<br>b: Zurück führt zuerst in die Leiste (nicht gewählt) | **a**, E-M18 | (a) behält das heutige Verhalten der TV-Shell; (b) ändert es für die Fernsehseite (ein Druck mehr bis Start). |
| 11 | T27 Weg zu den Aufnahmen im Programmführer | `#tv/weiche-programm-aufnahmen~a`<br>`#tv/weiche-programm-aufnahmen~b`<br>`#tv/weiche-programm-aufnahmen~c` | a: Eintrag «Alle Aufnahmen» in der Auswahl (nicht gewählt)<br>b: Knopf im Kopf, Hoch aus der ersten Zeile<br>c: Weglassen, Weg über die Leiste (nicht gewählt) | **b**, E-M19 | (a) verlängert die Auswahl aus 14.3 auf dem Fernseher um einen Eintrag; (b) macht im Programmführer der TV-App neben dem Raster einen Knopf fokussierbar; (c) lässt den Knopf «Aufnahmen» aus 14.10 auf dem Fernseher weg. |
| 12 | T28 Aufnehmen im Live-Bild ohne Aufnahmetaste | `#tv/weiche-live-aufnehmen~a`<br>`#tv/weiche-live-aufnehmen~b`<br>`#tv/weiche-live-aufnehmen~c` | a: Knopf «Aufnehmen» im Kopf der Senderliste<br>b: Menütaste öffnet ein Menü (nicht gewählt)<br>c: Einblendung mit fokussierbaren Knöpfen (nicht gewählt) | **a**, E-M20 | (a) ergänzt die heutige Senderliste über dem Bild um einen Knopf; (b) gibt der Menütaste im Live-Bild eine neue Wirkung; (c) ändert das Tastenmodell aus 11.5 und dessen Test. |
| 13 | T29 Aktionen an Folge, Karte und Zeile | `#tv/weiche-aktionen~a`<br>`#tv/weiche-aktionen~b`<br>`#tv/weiche-aktionen~c` | a: Knopf «Optionen» neben der Zeile (nicht gewählt)<br>b: Menütaste oder langes OK, dazu die Seite der Folge<br>c: Nur auf der Seite der Folge (nicht gewählt) | **b**, E-M21 | (a) und (b) bringen in die TV-App Neues, das es heute nicht gibt (Knopf neben einer Zeile bzw. Menü und langes OK an Karten); (c) braucht eine neue Seite je Folge. |

## Bewusst nicht gezeigt

- Löschen und Korrigieren einer ganzen Serie (E-M6: nur je Folge).
- Standbild aus dem Video als Kartenbild (E-M8: Ersatzkarte ohne Foto, kein neuer ffmpeg-Aufruf).
- Timeshift, Catch-up, Wahl der Qualität (Nicht-Ziele, Konzept 32).
- Statistik und Verwaltung in den Apps (E-M7: nur Web).
- «Nicht festgelegt» ausserhalb der Verwaltung: Ohne Aufnahmeordner zeigen Web-App und Apps nichts von den
  Aufnahmen (Konzept 14.2, 18).
- Filter «Dokumentation» und «Sport» (E-M3).
- Die Freigabe im Kopf von Serie und Folge: Sie fehlt in `#web/serie` und `#web/serie-menue-folge`; ob sie in den
  Einzelheiten steht, zeigt die Weiche «Altersfreigabe in den Einzelheiten».
- Der vorhandene Programmführer, der vorhandene Eingang und die vorhandene Statistik werden nicht neu gezeichnet;
  gezeigt ist nur, was dazukommt (Kennzeichen, Auswahl, neue Arten im Eingang, Reiter «Aufnahmen»).
- Einzelheiten von Filmen, Startseite und Bibliothek: unverändert aus V3 bzw. dem Produkt; Knöpfe dorthin melden
  «Nicht Teil der Ergänzung».

## Werte, die das Mockup gegenüber V3 ändert (Vorschlag für Tokens)

| Rolle | V3 | Ergänzung | Kontrast auf den Flächen #0e1014 bis #232733 |
|---|---|---|---|
| gedämpfter Text (`--muted`) | #a6aab6 (6,4 bis 8,2:1) | #c4c7d0 | 8,8 bis 11,3:1 |
| schwacher Text (`--dim`) | #7c8292 (3,9 bis 5,0:1) | #bfc3cc | 8,4 bis 10,8:1 |
| Rahmen von Bedienelementen | #2b303b, #3b404d (1,3 bis 1,6:1) | #6b7180 | 3,05 bis 3,9:1 |
| Rahmen von Knöpfen in Fehlermeldungen | wie oben | #c46f77 auf #3a2226 | mindestens 3:1 |
| Trennlinien (Tabellen, Listen) | #2b303b | #3b404d | keine Rahmen, bleiben leise |

Für das Produkt bräuchte es dazu Tokens für: Kennzeichen «Geplant», «Läuft», «Serie» (Fläche, Text, Kante),
Zustandsetiketten der sieben Zustände (je Fläche, Text, Zeichen), Muster der Ausgänge in der Statistik
(abgeschlossen, unvollständig, fehlgeschlagen), die Ersatzkarte (Fläche, Verlauf, Logo-Kasten, Zeichen ohne Logo),
den Speicherbalken in drei Stufen (normal, fast voll, erreicht), die wachsende Zeitleiste (aufgezeichnet,
kommend, Kante), den Rand des Menüknopfs «…», das Seitenmenü und die Kacheln des Fernsehers (Breite,
Eintragshöhe, kleinste Schrift 13 sp) und das Bedienziel der Filter auf dem Handy (sichtbar 32 dp, Ziel 48 dp).
Die Namen legt der Bau fest; Werte nur aus den vorhandenen Farbrollen.

## Dateien

- `index.html`: Einstieg, lädt nur lokale Dateien.
- `css/v3.css`: Stilwerte aus V3 ohne Bilder (unverändert übernommen).
- `css/ergaenzung.css`: neue Bausteine mit Herkunft je Block, Kontrastwerte, Geräterahmen (Handy, breites Handy,
  TV 16:9), Masse der Korrekturrunde (Handy 48 dp, TV 13 sp), Übersicht.
- `js/data.js` (erfundene Daten), `js/kit.js` (Bausteine im Stil von V3), `js/app.js` (Adressen, Rahmen,
  Dialoge, Fokus, räumlicher Fokus TV), `js/flows.js` (gemeinsame Abläufe aller Geräte), `js/views-web.js`,
  `js/views-handy.js`, `js/views-tv.js`, `js/overview.js`.
