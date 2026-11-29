# Konzept 28 · Klickbare Mockups

Stand: 28. November 2026 · Fassung 4 · Status: Konzept freigegeben (29. November 2026, nach Review 4 und 6, mit den Antworten vom 28. November 2026 nachgezogen); Baufreigabe steht aus

Die Mockups zeigen alle Seiten und Dialoge aus `14-oberflaeche.md` (Zuschauer) und `15-administration.md`
(Verwaltung) in drei Clients zum Anklicken: **Web-App** (Computer, Tablet, Handy-Browser, dazu die
Verwaltung), **Android-TV-App** im gezeichneten Fernseher mit Fernbedienung und **Handy-App** im
Geräterahmen (Handy und Tablet, hoch und quer). Ordner: `docs/planning/mockups/28-live-tv/`.

## 1. Zweck und Grenzen

- **Zweck:** Abläufe und Seiten so zeigen, dass man sie bedienen kann, bevor etwas gebaut wird. Jeder Knopf
  tut etwas Sichtbares: Navigation, ein Dialog, eine Meldung oder eine Änderung des gespielten Zustands.
- **Simuliert:** Es gibt keinen Server und keinen Stream. Das «Fernsehbild» ist eine ruhige Fläche mit
  leichter Bewegung und dem Vermerk «Beispieldaten, simulierte Wiedergabe». Die Uhr des Mockups beginnt
  bei jedem Laden am **Samstag, 28. November 2026, 20:41** und läuft weiter.
- **Beispieldaten:** Konto «Familie Keller» mit Anna (Hauptprofil), Luca (ab 16) und Mia (ab 6), 16 Sender,
  Programm von Sa 28.11. bis Fr 4.12., Aufnahmen, Planungen, Quellen, EPG-Quellen und Speicher wie in
  14 Abschnitt 0.1 und 15 Abschnitt 0.1. Adressen nur auf `example.*`-Domänen und maskiert, keine
  Zugangsdaten.
- **Getrennt von der Anwendung:** Die Mockups teilen keinen Code mit `web/`, `android/` oder `server/`. Sie
  übernehmen nur das Aussehen der bestehenden Mockups 25 (Web), 26 (TV) und 27 (Handy).
- **Bilder nur lokal:** Senderlogos und Sendungsbilder (Markenrechte) liegen nicht im Repo. `shared/img` ist ein Link auf `~/.local/share/slouchcat-design/media/live-tv-2026-11-28` ausserhalb jedes Arbeitsbaums (darin `logos/` mit den 16 Senderlogos und `lib` als Verweis auf den Satz `ct190-2026-11-19`). Die Bilder gehören nie in Git und nie in öffentliche Artefakte oder PR-Texte; `shared/.gitignore` nennt `img` und `img/`.
  Link neu anlegen (aus der Wurzel des Arbeitsbaums): `ln -s ~/.local/share/slouchcat-design/media/live-tv-2026-11-28 docs/planning/mockups/28-live-tv/shared/img`; nach dem Zusammenführen mit `main` macht
  das `scripts/design-media.sh link`. Der Schalter «Echte Logos und Bilder» steht ab Werk auf «automatisch»:
  Beim ersten Laden prüft das Mockup einmal je Browsersitzung mit einer einzigen Probe
  (`shared/img/logos/srf1.png`), ob der Bildsatz da ist. Ist er da, zeigt es echte Logos und Bilder; sonst
  Initialen auf heller Fläche und ruhige Flächen, und die Probe ist die einzige fehlgeschlagene Anfrage. Auf
  `index.html` oder unter «Zustände» übersteuerst du mit «an» oder «aus»; die Wahl bleibt gemerkt.
  Bedienbar bleibt alles.
- **Gespielte Zahlen:** Was nicht aus dem Mockup-Zustand kommt (zum Beispiel 584 aktive Sender, 10'354
  importierte Einträge, CPU 31 %), sind feste Beispielwerte. Zeiten beim Umschalten im Player sind für die
  Vorführung verkürzt (Abschnitt 4).

## 2. So öffnest du sie

1. Im Dateimanager den Ordner `docs/planning/mockups/28-live-tv/` des Arbeitsbaums öffnen.
2. `index.html` doppelklicken. Der Browser zeigt vier Kacheln: **Web-App**, **Verwaltung**, **Fernseher**,
   **Handy und Tablet**, darunter die Liste aller 121 Seiten und Dialoge mit Kennung (LS-, LD-, LA-).
3. Fehlt der Link `shared/img`: ihn anlegen (Abschnitt 2). Der Schalter «Echte Logos und Bilder» oben steht auf
   «automatisch» und braucht dann nichts.
4. Eine Kachel anklicken. Oben steht immer eine gelbliche Leiste, die nicht zur App gehört:
   - **Zustände** öffnet die Schalter des Mockups (Abschnitt 4).
   - **Seite** springt direkt zu einer Seite oder einem Dialog.
   - **Alle Einstiege** führt zurück zur Übersicht.
5. Web-App: Mit **Desktop · Tablet · Handy** wechselst du die Breite. **Zuschauer · Verwaltung** wechselt
   zwischen App und Verwaltung.
6. Fernseher: Bedienen mit der gezeichneten Fernbedienung oder der Tastatur: Pfeiltasten, Enter = OK,
   Backspace oder Esc = Zurück, Leertaste = Wiedergabe/Pause, Bild↑/Bild↓ = Kanal +/−, G = Guide,
   I = Info, R = Aufnahme, L = zuletzt gesehen, 0–9 = Ziffern.
7. Handy: Mit **Handy · Tablet** und **Hochformat · Querformat** wechselst du den Rahmen. Das Menü links
   (Medienauswahl) öffnet der Knopf oben links oder Wischen vom linken Rand.
8. Wer lieber einen kleinen Dateiserver nimmt: im Repo `python3 -m http.server 8728 --directory
   docs/planning/mockups/28-live-tv` starten und `http://localhost:8728/` öffnen.
9. Zurücksetzen: Neu laden setzt alles auf 20:41 zurück; in der Leiste gibt es auch «Alles zurücksetzen».

## 3. Rundgänge

### 3.1 Web-App (Zuschauer)

1. Einstieg «Web-App»: **Live-TV** steht in der Seitenleiste unter «Meine Medien» (16 Sender) und zusätzlich oben neben Start und Suche; mit ausgeschaltetem Recht fehlt es an beiden Stellen (LS-20, entschieden am 28. November 2026, E-28-16).
2. **Sender** (LS-02): Gruppe «Schweiz» wählen, nach «zdf» suchen, auf **Kacheln** umschalten, beim Herz
   von RTS 1 einen Lieblingssender setzen und mit «Rückgängig» zurücknehmen. Menü ⋯ einer Zeile öffnen.
3. **Start** (LS-01): Reihen «Jetzt im Fernsehen», «Gleich», «Zuletzt gesehen», «Meine Sender», «Nach
   Genre»; Hinweis auf Warnungen der geplanten Aufnahmen.
4. **Zappen:** Eine Zeile einschalten (LS-07). Bild↑/Bild↓ wechselt den Sender, `C` öffnet die
   Senderliste, Ziffern `1` `1` springen zu ZDF.
5. **Timeshift:** Leertaste hält an; nach einigen Sekunden zeigt die Leiste den Zeitversatz und «Zurück zu
   Live». Mit ← spulst du zurück, aber nie vor dein Einschalten. Bei Zeitversatz fragt ein Senderwechsel
   nach (LD-10).
6. **Sofortaufnahme:** Im Player «Aufnehmen» (LD-04): «Bis Sendungsende» oder eine feste Dauer.
7. **Programm** (LS-04): Raster mit Jetzt-Linie, «Hauptabend 20:15», Pfeiltasten von Sendung zu Sendung, `R`
   plant eine Aufnahme (LD-01), `E` eine Erinnerung (LD-05). TeleZüri und phoenix zeigen «Keine
   Programmdaten», KiKA endet um 21:00.
8. **Sendungsdetails** (LS-06): «Ein starkes Team» öffnen, Aufnehmen, Erinnern, Senderprogramm (LS-15).
9. **Serie:** Programmsuche (LS-05) nach «tatort»: SRF 1 So 20:05 ist «Serie geplant», Das Erste 20:15
   «Schon geplant». Serienaufnahme ändern (LD-02).
10. **Konflikt:** Aufnahmen › Geplant (LS-11) zeigt Warnungen; «Konflikte und Warnungen» (LS-12) erklärt
    Kontingent, Überschneidung, «Sender weg» (TV24) und geänderte Zeit (LD-07).
11. **Meine Aufnahmen** (LS-08): laufende Aufnahme (wächst mit der Uhr), Tatort als Stapel, unvollständige
    Aufnahme mit Lücken (LS-09), fehlgeschlagene unter dem Aufklapper; eine Aufnahme abspielen (LS-10).
12. **Kinderprofil:** Unter «Zustände» Luca oder Mia wählen; als Anna «Aufnahmen meiner Profile» (LS-14)
    öffnen: Aufnahmen, dazu geplante Termine und Regeln nur lesend, ohne Knöpfe zum Ändern. Eine Aufnahme dort
    löschen (LD-06); wechsle dann zu Luca oder Mia: In der Glocke steht «Das Hauptprofil hat die Aufnahme … gelöscht»
    (E-28-43). Unter «Aktionen» zeigt «Meldung in der Glocke: PIN vom Hauptprofil geändert» die Meldung nach
    E-28-63. Unter «Profile» den Block «Live-TV» mit den drei Schaltern ansehen (LS-21). Deckel «Live-TV» des
    Kontos ausschalten: Anna erreicht LS-14 weiter, ohne «Abspielen» (E-28-42).
13. **Kontingent voll:** Unter «Zustände» → Aufnahmen «Kontingent voll» einschalten; LD-04 lehnt ab, unter
    «Aktionen» startet «Start einer geplanten Aufnahme» einen Termin, der abgelehnt und gemeldet wird. Die
    Speicherleiste zeigt «201 von 200 GB» und sagt, dass die laufende Aufnahme fertig aufgenommen wurde und neue
    abgelehnt werden (E-28-46). Werkswert ist 20 GB je Konto, rund 5.5 Stunden HD (E-28-39); das Konto Keller hat der
    Administrator auf 200 GB erhöht.
14. **Recht entzogen:** Im Player unter «Zustände» «Recht entzogen während der Wiedergabe» einschalten.

### 3.2 Verwaltung (Web-App)

1. Einstieg «Verwaltung»: Seitenleiste mit dem neuen Bereich **Live-TV**, der erst erscheint, wenn eine Quelle besteht (unter «Zustände» «Leer» zeigt die Übersicht nur «Live-TV einrichten», E-28-15), und Pillen «3 gestört», «Fehler»,
   «Speicher knapp» (LA-25); `Strg K` sucht Seiten, Sender und Quellen.
2. **Übersicht** (LA-01): Zustand «Eingeschränkt», Kennzahlen, «Braucht Aufmerksamkeit».
3. **Quellen** (LA-02): Spalte «Vorladen» (an oder aus je Quelle); «Jetzt aktualisieren» bei «Xtream
   Beispielanbieter» (Fortschritt, danach in Ordnung), «Testen», Zeile aufklappen, Menü ⋯ → «Entfernen» mit Wahl.
4. **Quelle anlegen** (LA-03): «Quelle hinzufügen», Art wählen (M3U-Datei, M3U-URL, Xtream, Einzelstrom),
   Adresse, Test (das Ergebnis des Tests lässt sich im Mockup wählen), Vorschau, Schritt 5 mit der Zeile
   «Vorladen für Sender dieser Quelle» (ab Werk aus; beim Bearbeiten im Aufklapper «Vorladen»), übernehmen.
5. **Import** (LA-04): Ergebnis von «Kabelanbieter Schweiz»: neu, geändert, verschwunden, Duplikate,
   fehlerhaft.
6. **Sender** (LA-05): Filter, Suche, Auswahl mehrerer Sender und Massenbearbeitung.
7. **Sender bearbeiten** (LA-06): SRF 1 öffnen, Aufklapper «Quellen» mit Rangfolge der Ersatzquellen.
8. **Sender zusammenführen** (LA-07): Reiter «Duplikate», «SRF1 HD CH (Xtream)» mit SRF 1 zusammenführen.
9. **Gruppen** (LA-08): eigene Gruppe anlegen und ordnen.
10. **Empfang** (LA-09): Standard «Permanent» wählen und speichern; die Übersicht LA-01 und Aktive Streams
    LA-12 zeigen danach dieselben zusätzlichen Eingänge. Vorladen ist global an und verweist auf den Schalter je
    Quelle; 3sat (Dauersender ohne Zuschauer) steht «zurückgestellt: Platz für einen Zuschauer» (E-28-30).
11. **EPG** (LA-10, LA-11): Quelle laden; im Dialog «EPG-Quelle hinzufügen» feste Ziele im Heimnetz (Adresse mit Port, gebaut in Stufe H); unter «Zuordnungen» RTS 1 («unsicher») bestätigen oder ändern.
12. **Aktive Streams** (LA-12) und **Diagnose** (LA-13): Abnehmer ohne Titel, ZDFinfo «wiederverbindet»,
    Protokoll ohne Zugangsdaten.
13. **Aufnahmen und Speicher** (LA-14 bis LA-16): DVR-Vorgaben mit Höchstzahl gleichzeitiger Aufnahmen (ab Werk
    keine Grenze, E-28-49), Timeshift (Werksvorgabe 1 Stunde, hier 2 Stunden eingestellt), drei Speicherorte (der
    Startpuffer nur mit Grösse, «liegt immer im Arbeitsspeicher», E-28-10), Standard-Kontingent 20 GB, Belegung je Konto; unter «Zustände» → Verwaltung «Speicher
    voll» oder «Netzlaufwerk nicht eingehängt».
14. Geänderte bestehende Seiten: Konten mit Live-TV-Rechten und Kontingent (LA-22), Aktive Wiedergaben
    (LA-21), Hintergrundjobs (LA-23) und LA-20, LA-24, LA-26 bis LA-28.

### 3.3 Fernseher

1. Einstieg «Fernseher»: Leiste links mit **Live-TV** vor Webradio (LS-20).
2. **Sender** (LS-02): ↑/↓ durch die Liste, → zum Herz, OK schaltet ein; Kanal +/− blättert sieben Zeilen;
   Ziffern `1` `1` springen zu ZDF; rechts die Vorschau der Sendung.
3. Filter (Seitenmenü von rechts) und Suche mit der Bildschirmtastatur.
4. **Player** (LS-07): ↑/↓ wechselt den Sender, OK zeigt die Bedienleiste, ← die Senderliste, → das
   Info-Banner; Wiedergabe/Pause hält an (Timeshift), Zurück zu Live.
5. **Guide** (Taste G): Programmraster (LS-04), OK auf einer Sendung öffnet die Details als Seitenmenü
   (LS-06); «2 h»-Knöpfe verschieben die Zeit.
6. **Aufnehmen:** Taste R im Player (LD-04) oder im Raster (LD-01); Serie aufnehmen (LD-02).
7. **Aufnahmen** (LS-08 bis LS-12): Reihen «Läuft», «Neu», «Serien», «Fehlgeschlagen»; Geplant; Warnungen.
8. **Erinnerungen** (LS-13) und **Aufnahmen meiner Profile** (LS-14, nur als Anna).
9. Unter «Zustände» → Player «Sender nicht erreichbar» oder «Strom stockt» und im Player ansehen.
10. «Viele Sender» einschalten und im Guide nach unten blättern (2'000 Testsender).

### 3.4 Handy und Tablet

1. Einstieg «Handy und Tablet»: Menü links (Knopf oder Wischen) mit **Live-TV** nach Webradio; die untere
   Leiste bleibt (LS-20).
2. **Sender** (LS-02): Suche, «Filter» als Blatt (LD-09), Herz, Menü ⋯ oder langes Drücken.
3. **Player** (LS-07): Im Hochformat Bild oben, darunter Info und Senderliste; quer Vollbild mit Bedienung.
   Wischen nach oben/unten wechselt den Sender, die Leiste spult (Timeshift).
4. **Programm** (LS-04): am Handy als Liste «Jetzt und danach», am Tablet als Raster.
5. Sendungsdetails (LS-06), Aufnahme planen (LD-01), Serie (LD-02), Erinnerung (LD-05).
6. **Meine Aufnahmen** (LS-08) mit Speicherleiste, Auswahl mehrerer Aufnahmen und Löschen (LD-06).
7. **Geplant** (LS-11) und **Konflikte und Warnungen** (LS-12).
8. Rahmen auf **Tablet · Querformat**: feste Seitenspalte statt Menü.
9. Einstellungen › Profile (LS-21) und Benachrichtigungen (LS-22, LS-23).
10. Unter «Zustände» → Aufnahmen «Kontingent voll»; die Sofortaufnahme (LD-04) lehnt ab.

## 4. Die Schalter «Zustände»

Je Zustand gibt es genau einen Schalter, in allen drei Clients gleich (Kern `shared/live-mock.js`,
Zustand in `shared/live-sim.js`). Seitenlokale Mockup-Schalter gibt es nicht mehr. Einzige Ausnahme ist die
Auswahl «Ergebnis des Tests» in LA-03, weil sie die Antwort einer gedachten Quelle auf genau diesen Test
darstellt und kein Zustand ist.

| Schalter | Was du siehst |
|---|---|
| Echte Logos und Bilder: automatisch, an, aus | automatisch (ab Werk): eine Probe je Sitzung, Bilder, wenn der Link `shared/img` da ist; an: immer; aus: Initialen und Flächen, keine Anfrage nach Bilddateien |
| Uhr: Anhalten, +5 Min., +30 Min., +2 Std. | Fortschrittsbalken, laufende Aufnahme, Programm rücken vor |
| Wer schaut? Anna, Luca, Mia | andere Favoriten, Aufnahmen, Rechte; LS-14 nur für Anna |
| Rechte des Profils / Deckel des Kontos: Live-TV, Aufnahmen, Timeshift | ohne Live-TV fehlt der Bereich ganz: kein Eintrag, kein Hinweis auf Start, Suche, Benachrichtigungen, Profilseite, Radio, im Menü oder in der Leiste; Adressen «Nicht gefunden»; die neuen Fernbedienungstasten tun nichts. Ohne Aufnahmen fehlen alle Aufnahme-Knöpfe und -Texte; ohne Timeshift fehlen Anhalten, Spulen und ihre Hinweise. Das Hauptprofil sieht in «Profile verwalten» weiter den Block «Live-TV», weil es dort die Rechte setzt, und erreicht auch bei fehlendem Live-TV des Kontos weiter LS-14 (ohne Abspielen) |
| Recht entzogen während der Wiedergabe | der Player zeigt «Live-TV ist für dieses Profil nicht mehr freigegeben.», alle anderen Live-TV-Adressen «Nicht gefunden» |
| Zustand der Seiten: Normal, Leer, Lädt, Fehler | jede Seite zeigt ihren Leer-, Lade- (Skeleton) und Fehlerzustand mit «Erneut versuchen». «Leer» heisst: keine Quelle (der Bereich «Live-TV» fehlt in der Seitenleiste der Verwaltung, die Übersicht zeigt «Live-TV einrichten»), keine Sender, keine Aufnahmen, keine Planungen, keine Erinnerungen, keine Favoriten, nichts zuletzt gesehen; so zeigen auch LS-08 bis LS-15 und die Tabellen der Verwaltung ihren eigenen Leerzustand. Einstellungsseiten der Verwaltung (LA-09, LA-14, LA-15) behalten ihre Felder |
| Ohne EPG | kein Sender hat Programmdaten; Fernsehen geht trotzdem |
| Sender gestört: zusätzlich SRF 1 | SRF 1 «Gerade nicht erreichbar» (ZDFinfo ist immer gestört) |
| Viele Sender | 2'000 Testsender im Programmraster (Web und TV) |
| Kontingent voll | Speicher des Kontos über dem Kontingent (Konto Keller 201 von 200 GB, 1 GB darüber): «Die laufende Aufnahme wurde fertig aufgenommen. Neue Aufnahmen werden abgelehnt, bis wieder Platz frei ist.» (E-28-46, 14 5.1); Abgelehnte werden gemeldet |
| Player: Sender nicht erreichbar, Ersatzquelle aktiv, Grenze erreicht, Strom stockt, Langsamer Start, Nicht abspielbar, Server ausgelastet | die Fehler- und Ladebilder aus 14 Abschnitt 4.11 und 4.12. «Server ausgelastet» sieht der Zuschauer («Der Server ist gerade ausgelastet …», ohne Ursache, 14 4.12) nur, wenn auch kein ungeschauter Dauersender mehr weichen kann; sonst weicht dieser (Abweichung vom Auftrag auf Marcos Wort, E-28-30 (a), 28. November 2026). Der frühere Zustand «Dauerempfang belegt die Kapazität» entfällt |
| Konto ohne Live-TV (Deckel «Live-TV» aus, unter Rechte) | Das Hauptprofil erreicht über «Profile verwalten» weiter Liste, Belegung und Löschen der Aufnahmen seiner Profile (LS-14), ohne «Abspielen»; der frühere Schalter «Variante E-28-42 (a)» entfällt, entschieden am 28. November 2026 |
| Eindämmung nicht verfügbar | Umwandlung für Live-TV aus (`04` T-27, `12` F-1): ZDF (braucht in den Beispieldaten eine Umwandlung) zeigt im Player «Dieser Sender lässt sich auf diesem Gerät nur mit Umwandlung abspielen, und die Umwandlung ist auf diesem Server gerade aus.»; die Verwaltung warnt in LA-01, den Einstellungen und der Seitenleiste |
| Verwaltung (nur Web): Speicher knapp, Speicher voll, Netzlaufwerk nicht eingehängt, EPG-Import fehlgeschlagen | Warnungen und Zustände in LA-01, LA-10, LA-12, LA-14 bis LA-16 |
| Aktionen (je Client) | einmalige Vorführungen, zum Beispiel «Erinnerung jetzt zeigen» in der Web-App, «App 30 s im Hintergrund» in TV- und Handy-App («Neu eingeschaltet», 14 4.5), in allen drei «Meldung in der Glocke: PIN vom Hauptprofil geändert» (E-28-63) |

**Ladezeiten im Player:** Das Konzept schlägt 0,5 s (Ladeanzeige), 3 s («Dauert länger als üblich …») und
15 s (Fehlerbild) vor (14 Fassung 2, 4.11). Damit man alles in wenigen Sekunden sieht, sind die Werte im Mockup
**verkürzt**: Ladeanzeige ab 0,5 s, «Dauert länger» ab 2,5 s, Fehlerbild nach 6 s. Ein schon empfangener
Sender ist nach 0,6 s da, ein neuer nach 1,8 s, «Langsamer Start» nach 4,5 s. Die Werte gelten in allen
drei Clients gleich (`LIVE_UI.LOAD`). Ein Fehlerschalter wirkt sofort auf den laufenden Sender. Ab «Dauert
länger» nennt der Player den Grund des Zustands «startet» («Verbindung zur Quelle wird aufgebaut», «Warte auf den
Bildanfang (lange Bildgruppen)», «Umwandlung startet»; `04` 15.3, 14 4.11). Eine Pause länger als die
Höchstdauer des Zeitversatzes plus 15 Minuten (Uhr vorstellen) endet beim Weiterdrücken mit «Die Wiedergabe war
zu lange angehalten und wurde neu gestartet.» (14 4.7).

## 5. Abdeckung des Auftrags (Abschnitt 13)

Routen gelten in allen Clients gleich als Hash-Adresse (`index.html#/…`), sofern der Client die Seite hat.
«W» = Web-App, «V» = Verwaltung, «T» = TV, «H» = Handy-App.

### 5.1 Benutzeroberfläche (13.1)

| Auftrag | Seite oder Dialog | Clients | Route |
|---|---|---|---|
| Live-TV-Startseite | LS-01 | W, T, H | `#/live` |
| Senderübersicht | LS-02 | W, T, H | `#/live/channels` |
| Sendergruppen | LS-02 (Filter «Gruppe»), Verwaltung LA-08 | W, T, H, V | `#/live/channels?group=ch`, `#/admin/live/channels?tab=groups` |
| Favoriten | LS-03 Meine Sender, Herz in LS-02 | W, T, H | `#/live/channels/favorites` |
| Programmzeitschrift | LS-04 | W, T, H | `#/live/guide` |
| Sendungsdetails | LS-06 | W, T, H | `#/live/programs/p-zdf-1215` |
| Live-TV-Player | LS-07 | W, T, H | `#/live/watch/srfzwei` |
| Senderwechsel im Player | LS-07, LD-10 | W, T, H | `#/live/watch/srfzwei`, `#/live/dialog/LD-10` |
| Timeshift-Bedienung | LS-07 (Timeshift-Leiste) | W, T, H | `#/live/watch/srfzwei` |
| Sofortaufnahme | LD-04 | W, T, H | `#/live/dialog/LD-04` |
| Geplante Aufnahme | LD-01, LD-03 | W, T, H | `#/live/dialog/LD-01`, `#/live/dialog/LD-03` |
| Serienaufnahme | LD-02 | W, T, H | `#/live/dialog/LD-02` |
| Meine Aufnahmen | LS-08, LS-09, LS-10 | W, T, H | `#/live/recordings`, `#/live/recordings/rec-terra`, `#/live/recordings/rec-arena/play` |
| Geplante Aufnahmen | LS-11 | W, T, H | `#/live/scheduled` |
| Aufnahmekonflikte | LS-12, LD-07 | W, T, H | `#/live/scheduled/warnings`, `#/live/dialog/LD-07` |
| Sendungserinnerungen | LS-13, LD-05 | W, T, H | `#/live/reminders`, `#/live/dialog/LD-05` |
| Leere Zustände | jede Seite (Schalter «Leer») | W, V, T, H | – |
| Ladezustände | jede Seite (Schalter «Lädt»), Player-Phasen | W, V, T, H | – |
| Fehlerzustände | jede Seite (Schalter «Fehler»), Player-Fehler (Schalter «Player») | W, V, T, H | – |

Dazu: LS-05 Programmsuche, LS-14 Aufnahmen meiner Profile, LS-15 Senderprogramm, LD-06 Löschen und
Abbrechen, LD-08 Tag und Uhrzeit, LD-09 Filterblatt (W, H), LD-11 Aufbewahrung.

### 5.2 Administration (13.2), nur Web-App

| Auftrag | Seite | Route |
|---|---|---|
| Live-TV-Dashboard | LA-01 | `#/admin/live` |
| Quellenverwaltung | LA-02 | `#/admin/live/sources` |
| M3U-Import | LA-03 (Art M3U-Datei oder M3U-URL), LA-04 | `#/admin/live/sources/new`, `#/admin/live/sources/src-kabel/import/run-k5` |
| Xtream-Quellenkonfiguration | LA-03 (Art Xtream) | `#/admin/live/sources/src-xtream` |
| Manuelle Streamkonfiguration | LA-03 (Art Einzelstrom) | `#/admin/live/sources/src-mc` |
| Senderverwaltung | LA-05 | `#/admin/live/channels?tab=channels` |
| Sendergruppen | LA-08 | `#/admin/live/channels?tab=groups` |
| Senderbearbeitung | LA-06 | `#/admin/live/channels?tab=channels&edit=srf1` |
| Ersatzquellen | LA-06 (Aufklapper «Quellen»), LA-07 | `#/admin/live/channels?tab=duplicates` |
| Empfangsstrategien | LA-09 | `#/admin/live/reception` |
| Empfangszeitpläne | LA-09 (Reiter «Zeitpläne») | `#/admin/live/reception?tab=schedules` |
| EPG-Verwaltung | LA-10 | `#/admin/live/epg?tab=sources` |
| EPG-Zuordnungen | LA-11 | `#/admin/live/epg?tab=mapping` |
| Aktive Streams | LA-12 | `#/admin/live/streams` |
| Streamüberwachung | LA-12, LA-13 | `#/admin/live/diagnostics` |
| DVR-Einstellungen | LA-14 | `#/admin/live/storage?tab=dvr` |
| Timeshift-Einstellungen | LA-15 | `#/admin/live/storage?tab=timeshift` |
| Speicherverwaltung | LA-16 | `#/admin/live/storage?tab=storage` |
| Fehlerdiagnose | LA-13 (mit «Jetzt prüfen» je Sender) | `#/admin/live/diagnostics?channel=zdfinfo` |

### 5.3 Bestehende anzupassende Seiten (13.3)

| Auftrag | Seite | Clients | Route |
|---|---|---|---|
| Hauptnavigation | LS-20 (Zuschauer), LA-25 (Seitenleiste und Suchpalette der Verwaltung) | W, T, H, V | jede Seite |
| Benutzerberechtigungen | LA-22 Konten (Rechte und Kontingent je Konto) | V | `#/admin/accounts` |
| Profilverwaltung | LS-21 Profilformular, Block «Live-TV» | W, T, H | `#/settings/profiles` |
| Kinderprofil-Einstellungen | LS-21 (Profile mit Altersgrenze, Hinweis «zeigt alles»), LS-14 | W, T, H | `#/settings/profiles`, `#/live/recordings/profiles` |
| Serverübersicht | LA-20 Verwaltungsübersicht | V | `#/admin` |
| Aktive Wiedergaben | LA-21 | V | `#/admin/streams` |
| Weitere betroffene Seiten | LS-22 Benachrichtigungen einstellen, LS-23 Glocke, LS-24 Suche, LS-25 Ton-Vorrang, LS-26 Startseite (unverändert), LA-23 Hintergrundjobs, LA-24 Benachrichtigungen der Verwaltung, LA-26 Meine Medien, LA-27 Server › Update, LA-28 Sicherung | W, T, H, V | siehe Sprungmenü |

### 5.4 Qualitätsanforderungen (13.4)

| Anforderung | Umsetzung |
|---|---|
| realistisch, vollständig navigierbar, bedienbar | alle 121 Registereinträge gebaut; jede Seite mit fester Adresse und im Sprungmenü |
| Buttons, Dialoge, Menüs, Submenüs, Kontextmenüs | Kontextmenüs (Web ⋯, Rechtsklick und Shift+F10 im Raster), Seitenmenüs am TV, Blätter am Handy |
| Filter, Tabs, Suchfelder, Eingabe- und Auswahlfelder | Filter und Suche in LS-02, LS-05, LA-05; Reiterleisten; Formulare LA-03, LD-01 bis LD-03 |
| wesentliche Bedienabläufe | Rundgänge in Abschnitt 3 |
| echte Senderlogos und Beispielbilder | Link `shared/img` auf `~/.local/share/slouchcat-design/media/live-tv-2026-11-28` (nie im Repo); ohne ihn Initialen und Flächen |
| keine statischen Screenshots, keine Wireframes, zusammenhängende Navigation | HTML, CSS und JavaScript im Stil der bestehenden Mockups, gemeinsame Daten und Zustände über alle Seiten |
| keine produktiven Zugangsdaten oder Stream-URLs | nur `example.*`-Adressen, maskiert |
| keine produktive Streaming-Engine nötig | Wiedergabe simuliert |

## 6. Abweichungen vom Oberflächenkonzept

Stand nach 14 Fassung 3 (Abschnitte 11 und 13) und 15 Fassung 3 (Abschnitte 8 und 10). «nachgezogen» heisst: 14/15 folgen
jetzt dem Mockup; «Mockup nachgezogen» heisst: das Mockup folgt jetzt 14/15.

| Client | Abweichung | Grund | Stand |
|---|---|---|---|
| Web | LS-21: Hinweis «zeigt alles» nur bei Profilen mit Altersgrenze | wie 14 1.3 | entspricht 14 |
| Web | LS-15: auch künftige Lücken ohne Programmdaten haben «Zeit aufnehmen» | konsequent zu «Ohne EPG» | in 14 nachgezogen |
| Web | LS-25, LD-10 nicht-modal, LD-09 Grundform, Bedienleiste blendet nach 4 s aus | wie 14 | entspricht 14 |
| Web | Programm-Überlagerung zeigt Details künftiger Sendungen als Seitenleiste | Details ohne den Player zu verlassen | in 14 nachgezogen (4.9) |
| Web | «Recht entzogen» mit eigener Adresse `#/player/revoked`; die Meldung bleibt, bis man den Player verlässt | nur Mockup; im Produkt Fehlerbild im Player, danach 404 | nur Mockup |
| alle | LS-14: Das Hauptprofil sieht bei Profilen mit Altersgrenze auch geplante Termine und Regeln, nur lesend; löscht es eine Aufnahme, steht in der Glocke dieses Profils eine Meldung | entschieden am 28. November 2026 (E-28-43 (B)); die Vorgabe (A) «keine Zahl» ist verworfen | Mockup nachgezogen |
| alle | Hauptprofil ohne eigenes oder kontoweites Live-TV-Recht: LS-14 bleibt erreichbar (A-12: über «Profile verwalten» mit Sehen und Löschen, ohne «Abspielen») | entschieden am 28. November 2026 (E-28-42 (a)); der Schalter entfällt | Mockup nachgezogen |
| Web, Handy | LS-22: Schalter «Titel und Sender in Meldungen nach aussen nennen», ab Werk aus, für Profile mit PIN nie | `12` SM-56, 14 13 | Mockup nachgezogen |
| Web | Player und Aufnahme-Player: Knopf «Untertitel» ausgegraut mit «Untertitel folgen in einer späteren Stufe. Untertitel gibt es im Browser noch nicht. Die Apps zeigen sie.»; TV und Handy: Untertitel wählbar, Teletext (Videotext) nicht wählbar mit Hinweis | 14 4.10, RG-05 | Mockup nachgezogen |
| Verwaltung | LA-05: Gruppen unter dem Sendernamen | Platz | in 15 nachgezogen |
| Verwaltung | LA-01: Zustand «Eingeschränkt» | aus den gestörten Sendern berechnet | entspricht 15 |
| Verwaltung | LA-05, LA-11: Tabellen nur mit Beispielsendern, Köpfe zählen auf 584 | nur Beispielsender im Einzelnen erfasst | nur Mockup |
| Verwaltung | LA-22, LA-26: nur das Neue gezeigt | der Rest bleibt | entspricht 15 |
| Verwaltung | LA-02, LA-03 und LA-09: **ein Schalter je Quelle «Vorladen für Sender dieser Quelle»** (ab Werk aus), keine Zahl und kein Limit je Quelle. LA-02 zeigt in einer Spalte, ob er an ist; LA-03 hat die Zeile mit dem Erklärtext «Zugänge mit nur einer Verbindung bleiben aus»; LA-09 hat Vorladen global an und verweist auf den Schalter je Quelle. Der Schalter gilt für Vorladen und «automatisch», nicht für «Permanent» und «Zeitplan». LA-13 zeigt, wann der vorsorgliche Empfang einer Quelle von selbst ruht (Quelle lehnt eine weitere Verbindung ab; Ein-Strom-Betrieb) | Abweichung vom Auftrag auf Marcos Wort (E-28-02 (b), E-28-29 (b), 28. November 2026): berührt LTV-017; der Administrator verantwortet die Verbindungszahl weiter | Mockup nachgezogen |
| Verwaltung | LA-15: «Werksvorgabe 1 Stunde, eingestellt 2 Stunden» | 04 14 | in 15 nachgezogen |
| Verwaltung | LA-03: feste Ziele im Heimnetz statt Schalter, Adressen nur Schema · Host · Port, Kopfzeilen nur Name und «gesetzt», Quellentest ohne Hinweis aus dem Heimnetz; LA-10 ohne Heimnetz-Schalter und ohne Kopfzeilen | 15 Fassung 2 | Mockup nachgezogen |
| Verwaltung | «Deaktivieren» mit Rückfrage «läuft weiter, bis der letzte Zuschauer geht, höchstens 12 Stunden; neue Zuschauer nicht» und eigenem «Sofort beenden» (LA-05, LA-06); «Quelle entfernen» und Ändern einer Quelle nennen die Zahl betroffener Zuschauer und Aufnahmen und beenden sie; laufende Aufnahmen nur als Zahl | `04` T-29, RT-06 | Mockup nachgezogen |
| Verwaltung | 3sat (Dauersender ohne Zuschauer und Aufnahme) «zurückgestellt: Platz für einen Zuschauer» seit 20:36 (LA-01, LA-09, LA-12, LA-13, Meldungen); ein Dauersender mit Abnehmer weicht nie; er kommt von selbst wieder. Der Fall «konnte nicht starten» bleibt als eigener Text | Abweichung vom Auftrag auf Marcos Wort (E-28-30 (a), 28. November 2026): berührt LTV-002, Dauerempfang ist nicht mehr lückenlos | Mockup nachgezogen |
| Verwaltung | LA-03: feste Ziele im Heimnetz als einzelne Adresse mit Port; ein Netz höchstens /28 nur mit zweiter Bestätigung, nie mit Gateway; Meldungen sagen nicht, was dort antwortet | RT-05, `12` 14.9 | Mockup nachgezogen |
| Verwaltung | Zustand «Eindämmung nicht verfügbar» (Schalter, Abschnitt 4) | `04` T-27, `12` F-1 (`20` E-28-04) | Mockup nachgezogen |
| Verwaltung | «Neue Sender sofort anbieten»: Werksvorgabe an; die Beispielquelle «Kabelanbieter Schweiz» hat es auf aus, deshalb bleiben Blue Zoom, Kanal 9 und CNN inaktiv mit Filter «Neu» | so bleibt die Beispielzahl von 16 Sendern für Zuschauer | entspricht 15 (Einstellung bleibt wählbar) |
| TV | OK zeigt die Bedienleiste, ← die Senderliste | Steuerkreuz wie gezeigt | entschieden am 28. November 2026 (E-28-57 (A)) |
| TV | Senderliste im Player folgt der Herkunftsliste; «2 h»-Knöpfe im Raster | | in 14 nachgezogen |
| TV | kein LD-09; LS-21, LS-23, LS-24, LS-26 minimal | | entspricht 14 |
| Handy | «Programm» im Player als Blatt; «Details» beendet die Wiedergabe | | in 14 nachgezogen bzw. Grundsatz 6 |
| alle | LD-02/LD-03 ohne «ähnliche Titel», «Angesehene zuerst» und Schalter gegen doppelte Folgen; LD-02 mit Zeitfenster, Wochentagen und «nur Erstausstrahlungen» (Hinweis «wo die Programmdaten es angeben»), entschieden am 28. November 2026 (E-28-53 (B)); ein Ende der Wiederholung gibt es nicht; LD-04 nur «Bis Sendungsende» und «Bis ich stoppe» (bei Zeitversatz «Ab jetzt aufnehmen (live)»); LD-05 Vorlauf 0, 5, 15, 30 Min.; Kinderaufnahme vom Hauptprofil abgespielt ohne Fortschritt | 14 Fassung 2, `03` DR-08, DR-21 | Mockup nachgezogen |
| alle | «Zuletzt gesehen» bis 20 Sender, mit «Liste leeren» | 14 3.1, DR-15 | Mockup nachgezogen |
| Web | Navigation: «Live-TV» in «Meine Medien» und oben neben Start und Suche, nur bei wirksamem Recht | entschieden am 28. November 2026 (E-28-16 (B)) | Mockup nachgezogen |
| Verwaltung | Der Bereich «Live-TV» erscheint erst, wenn eine Quelle besteht; vorher zeigt die Übersicht nur «Live-TV einrichten» (Zustand «Leer»). Im Bereich bleibt er sichtbar, damit man die erste Quelle anlegen kann | entschieden am 28. November 2026 (E-28-15 (C)) | Mockup nachgezogen |
| Verwaltung | LA-16: Startpuffer ohne Ortswahl (kein RAM-Disk, kein Ordner), nur die Grösse, «liegt immer im Arbeitsspeicher»; Timeshift und Aufnahmen behalten ihre Ortswahl | Abweichung vom Auftrag auf Marcos Wort (E-28-10 (b), 28. November 2026): berührt LTV-019 Punkt 1 | Mockup nachgezogen |
| alle | Kontingent ab Werk 20 GB je Konto (rund 5.5 Stunden HD). Das Konto Keller zeigt 142 von 200 GB: Es ist im Mockup vom Administrator erhöht, damit die 31 Beispielaufnahmen (rund 5 GB je Film) Platz haben; die übrigen Konten haben 20 GB | entschieden am 28. November 2026 (E-28-39) | Mockup nachgezogen, Beispieldaten angepasst |
| alle | Eine laufende Aufnahme läuft zu Ende, auch über das Kontingent; danach «Kontingent überschritten, neue Aufnahmen werden abgelehnt»; kein «gestoppt am Kontingent» | entschieden am 28. November 2026 (E-28-46 (a)) | Mockup nachgezogen |
| Verwaltung | LA-14: Höchstzahl gleichzeitiger Aufnahmen auf dem Server, ab Werk «keine Grenze» | entschieden am 28. November 2026 (E-28-49 (B)) | Mockup nachgezogen |
| Verwaltung | LA-10: Dialog der EPG-Quelle mit festen Zielen im Heimnetz (eine Adresse mit Port, nie Loopback), «gebaut in Stufe H» | entschieden am 28. November 2026 (E-28-25 (a)) | Mockup nachgezogen |
| alle | Spuren ausserhalb des Hauptstroms: Hinweis im Player-Menü (TV, Handy; im Web am Knopf «Untertitel») und in den Aufnahme-Details «fehlt in Bild und Aufnahme» (Beispiel ZDF) | entschieden am 28. November 2026 (E-28-44 (a)) | Mockup nachgezogen |
| alle | Glocke: Meldung an das Profil, wenn das Hauptprofil eine seiner Aufnahmen löscht; «Deine PIN wurde vom Hauptprofil geändert» (als Aktion in der Leiste, weil das Beispielkonto kein Profil ohne Altersgrenze neben dem Hauptprofil hat) | entschieden am 28. November 2026 (E-28-43 (B), E-28-63 (b)) | Mockup nachgezogen |
| alle | Safari, iPhone und iPad: nicht geprüft, nicht zugesagt | entschieden am 28. November 2026 (E-28-12 (b)) | – |
| alle | Ladezeiten verkürzt (Abschnitt 4) | Vorführung | nur Mockup |

## 7. Bekannte Grenzen

- Die Glocke (LS-23) zeigt feste Beispielmeldungen. Neu erscheinen auch die Meldungen «Das Hauptprofil hat die
  Aufnahme … gelöscht» und «Deine PIN wurde vom Hauptprofil geändert» in der Glocke des betroffenen Profils. Die
  übrigen Meldungen, die im Mockup entstehen (abgelehnte Aufnahme bei vollem Kontingent), stehen im Zustand
  (`LIVE_SIM.notices()`), erscheinen aber nur als Meldung auf der Seite, nicht als neuer Eintrag der Glocke.
- «Viele Sender» wirkt im Raster der Web-App und des Fernsehers, nicht im Raster der Handy-App am Tablet.
- Die Verwaltung ändert die Beispieldaten direkt; «Alles zurücksetzen» stellt den Zustand der Zuschauer
  wieder her, Änderungen der Verwaltung erst ein Neuladen.
- Zahlen ohne Bezug zum Mockup-Zustand (Kennzahlen des Servers, Belegung anderer Konten) sind fest.
- Die Meldung «PIN geändert» kommt als Aktion für das gerade gewählte Profil: Das Beispielkonto hat neben dem
  Hauptprofil kein Profil ohne Altersgrenze. Im Produkt trifft sie nur ein solches Profil.
- Im Web zeigt der Aufnahme-Player den Hinweis auf getrennte Spuren nur in den Aufnahme-Details, nicht im Menü.
- Die Zuschauer-Belegung zeigt nur das Konto Keller (200 GB, vom Administrator erhöht); ein Konto mit dem Werkswert 20 GB gibt es nur in der Verwaltung (LA-16, LA-22).
- Kopfzeile der Web-App (Vorlage Mockup 25): axe meldet `label-content-name-mismatch` (sichtbarer Text «Suche», zugänglicher Name «Suche öffnen» u. a.) auf vielen Seiten, ebenso in der TV- und Handy-Kopfzeile. Bewusst gelassen: Das ist die übernommene Vorlage, nicht Live-TV; die Namen bleiben länger als der sichtbare Text.
- Fokus nach Escape auf einer Direktadresse eines Dialogs (`#/live/dialog/LD-02`) landet auf dem Dokument, weil es dort keinen Auslöser gibt. Bewusst gelassen: reine Vorschauadresse des Mockups.
- Wortlaut des Grunds bei «zurückgestellt»: Die Mockups sagen «Platz für einen Zuschauer» und «Platz für eine Aufnahme», `15-administration.md` sagt «ein Abnehmer braucht den Platz». Abweichung im Wortlaut, bewusst gelassen: Der Wortlaut der Mockups ist genauer.
- Beim PIN-Ersatz durch das Hauptprofil endet die Profilwahl, nicht die Anmeldung des Geräts: Die Meldung sagt «Wähle dein Profil neu und gib die neue PIN ein.»
- Spracheingabe am TV, Push-Mitteilungen und echte Tastenkürzel des Betriebssystems sind nicht gespielt.
- Im Mockup-Ordner liegt ein Laufzeit-Ordner `.omc/` (Statusdateien der Agenten, git-ignoriert, nicht im Repo).
  Vor dem Weitergeben des Ordners löschen; ich habe ihn nicht gelöscht, weil das Löschen Marco überlassen ist.
- Ein vom Administrator deaktivierter Sender läuft beim Zuschauer weiter (T-29); dass er beim nächsten
  Einstellen «Dieser Sender ist nicht mehr verfügbar.» zeigt, spielt das Mockup nicht.
- «Quelle lehnt weitere Verbindung ab» (14 4.12) hat keinen eigenen Player-Schalter; die Verwaltung zeigt den
  Fall in LA-13.
- Echte Logos und Bilder sieht nur, wer den Bildsatz unter `~/.local/share/slouchcat-design/media/` und den
  Link `shared/img` hat, nicht aus einem Klon. Sie gehören nie in Git, öffentliche Artefakte oder PR-Texte.

## 8. Was geprüft wurde

Alle Läufe mit Chromium ohne Kopf (Playwright aus dem Haupt-Checkout), **ohne Dateiserver über `file://`**.

- **Syntax:** `node --check` für alle JavaScript-Dateien: ohne Fehler.
- **Daten:** Node lädt `shared/live-data.js` und `live-sim.js` und prüft Programmpunkte aus 0.1, Lücken,
  Aufnahme- und Planungsarten, die Serie «Tatort», Rechte, Zustände und Register. Belegung: Anna 82 GB,
  Luca 56.7 GB, Mia 3.3 GB, zusammen 142 GB in 31 gespeicherten Aufnahmen.
- **Alle Adressen:** jede Register-Adresse aller vier Einstiege, die Web-App in Desktop- und Handy-Breite, die
  Handy-App als Handy hoch und Tablet quer (212 Adressen), Schalter «automatisch»; Fassung 3 mit Link wieder gelaufen, dieselben Werte. Mit Link `shared/img`:
  Probe geladen, 0 Konsolenfehler, 0 fehlgeschlagene Anfragen, 0 Seiten mit waagrechtem Überlauf, 0 Mal
  «undefined», «NaN» oder «[object Object]»; geladene Logos auf den Senderlisten Web 16, TV 17, Handy 16,
  Tablet 16. Ohne Link (umbenannt, danach zurück): je Browsersitzung genau die eine fehlgeschlagene Probe
  (5 Sitzungen, 5 Anfragen und die zugehörigen 5 Meldungen beim ersten Laden), danach auf allen 212 Adressen
  0 Konsolenfehler, 0 fehlgeschlagene Anfragen, 0 geladene Bilder, sonst dieselben Werte.
- **Nichts vom Bereich ohne Recht:** Mit Luca und mit Anna, Recht «Live-TV» aus, prüft ein Skript Start,
  Suche, Benachrichtigungen, Einstellungen, Profile, Radio, eine Bibliothek, das Menü der Handy-App und die
  Leiste der TV-App in allen drei Clients auf die Wörter «Live-TV», «Aufnahme», «Sender», «Programm»,
  «Fernseh…», «Erinnerung», «Timeshift» (Text und Namen für Bildschirmleser, ohne Mockup-Leiste): 0 Treffer.
  Dasselbe ohne «Aufnahmen» (Wörter «Aufnahme», «aufnehmen») und ohne «Timeshift»: je 0 Treffer.
  Ausgenommen ist nur «Profile verwalten» des Hauptprofils (dort setzt es die Rechte). Fassung 3: wieder 0, 0 und 0.
- **Kontrast** (berechnete Farben auf dem tatsächlichen Grund, jede Register-Adresse): gedämpfter Text
  (`--tx2`, `--tx3`) Web mindestens 8:1 ausser einem Messfehler an der Zeitachse von LS-04 (die Beschriftung
  sitzt auf einem 1 px breiten Strich, gemessen wird der Strich), TV mindestens 8.91:1, Handy mindestens
  8.60:1; Rahmen ringsum mindestens 3.28:1 in allen drei Clients. Angehoben: Zeiten im TV-Raster, Genre und
  Restzeit der laufenden Zeile (Web), Tastenhinweis «Strg K», Rahmen von Karten, Menüs, Dialogen und
  Schalterzeilen am TV und am Handy.
- **Zustände** (Fassung 3): 23 Seiten mit Player (auch ZDF), Rastern, Aufnahmen und Verwaltung (Web, TV,
  Handy), je Seite jeder Schalter der Leiste «Zustände» (damals neu «Dauerempfang belegt die Kapazität»,
  «Eindämmung nicht verfügbar», Variante E-28-42 (a); beide Schalter gibt es seit Fassung 4 nicht mehr) und die vier Seitenzustände ein und aus, zusammen 690
  Wechsel: 0 Fehler in der Konsole, 0 Mal «undefined» oder «NaN». Mit «Eindämmung nicht verfügbar» zeigt ZDF in
  allen drei Playern das Fehlerbild «… nur mit Umwandlung …».
- **Verwaltung** (Fassung 3, Skript eines Unter-Agenten): LA-01 bis LA-16 mit und ohne «Eindämmung nicht
  verfügbar», Breite 1280 und 390 px, Neuanlage, Entfernen und Ändern von Quellen, feste Ziele, Deaktivieren:
  703 Prüfungen, 0 Befunde, 0 Konsolenfehler.
- **A-12 und LS-22** (Fassung 3): Variante an und aus in allen drei Clients, Schalter in LS-22: 134 Prüfungen,
  0 Fehler.
- **Von Hand bzw. mit Skript durchgespielt** (die Wege, die Review 3 nicht geprüft hatte): Neuanlage
  M3U-URL, Xtream und Einzelstrom (Multicast mit festen Zielen) in LA-03 bis «übernehmen» und Import; am TV
  jede Seite und jeder Dialog nur mit Pfeilen, OK und Zurück (jedes Element erreichbar, Zurück führt hinaus
  oder schliesst den Dialog; dabei behoben: Player-Leiste brach um, «Ton» und «Info» waren unerreichbar,
  ←/→ in LD-03 warf einen Fehler); am Handy Wischen nach oben und unten im Player und Ziehen der Zeitleiste
  (behoben: ein Wisch auf einem grossen Knopf wechselte den Sender nicht).
- **Tastatur in der Verwaltung:** LA-03, LA-05/LA-06, LA-11, LA-16 (Fokus bleibt im Dialog, Esc schliesst,
  Fokus zurück; Tab-Reihenfolge folgt der Seite).

**Nicht geprüft:** Firefox; echte Geräte (Android-Handy, Android TV); Bildschirmleser. Safari, iPhone und iPad:
nicht geprüft und nicht zugesagt (entschieden am 28. November 2026, E-28-12).

**Fassung 4 (Nachzug der Antworten vom 28. November 2026):** Die Prüfungen oben beschreiben Fassung 3. Nach dem
Nachzug lief nur `node --check` über alle JavaScript-Dateien. Die Änderungen sind **nicht im Browser gesehen**:
keine Sichtprüfung, kein Lauf der Seitenskripte, keine Messung von Kontrast und Überlauf. Das gilt besonders für
den Schalter je Quelle (LA-02, LA-03), die Zustände «zurückgestellt» (LA-01, LA-09, LA-12, LA-13), den Dialog
«Grösse des Startpuffers», den EPG-Dialog mit festen Zielen, die Zeilen «Geplant» und «Regeln» in LS-14 und die
neuen Meldungen der Glocke.

## 9. Änderungen gegenüber der vorigen Fassung

**Nach Review 8** (`anhang/reviews/review-8-mockups-nachzug.md`, Fassung bleibt 4, 29. November 2026):

- **RQ-01:** Web-LS-14 und LS-21 sind im Zustand «Konto ohne Live-TV» für das Hauptprofil erreichbar (Liste, Belegung, Löschen, kein Abspielen), auch die Aufnahme-Details; der Filter auf die Aufnahmerechte der Profile ist entfernt. Durchgeklickt: Liste, Löschdialog, Details ohne Abspielen, `/play` zeigt «Nicht gefunden».
- **RQ-02:** `popMenu` setzt `aria-expanded` auf «true» oder «false». **RQ-03:** Bei «Kontingent voll» liegt die Belegung 1 GB über dem Kontingent («201 von 200 GB»), mit dem Satz aus 14 in Web, TV und Handy. **RQ-04:** `aria-pressed` aus den Radiopillen (LD-05, LD-08, Stil über `aria-checked`), Gruppe für TV-LD-08, `aria-checked` nicht mehr auf dem Schaltersymbol der Handy-App, keine Listenrollen mehr bei den Genre-Chips und Reihen (Web und Handy LS-01).
- **RQ-05:** Einleitung von LA-15 und LA-16 nennt keine «drei Speicherorte» mehr. **RQ-06:** «kein Ton» steht bei phoenix statt 3sat. **RQ-07:** «bekommen». **RQ-08:** Entscheidvermerke aus dem Produkttext der Seiten entfernt (bleiben in Leiste, Register und diesem Papier). **RQ-09:** gleicher Wortlaut «Das Hauptprofil hat die Aufnahme … gelöscht» in Bestätigung und Glocke; neue Meldungen erscheinen sofort. **RQ-10:** Wochentage mit vollem Namen für Bildschirmleser, Beschriftung «Wochentage» in allen drei Clients gleich. **RQ-11:** LA-03 «Kanalnummern der Quelle übernehmen» passend beschriftet, Mockup-Leiste ist eine Region statt eines zweiten Kopfbereichs, Favicon leer eingebunden. **RQ-12:** README und BAUKASTEN auf Fassung 4.
- Bewusst gelassen: siehe Abschnitt 7 (Kopfzeile der Vorlage, Fokus auf Direktadresse, Wortlaut «zurückgestellt»).
- Geprüft: `node --check`, 33 Adressen und der Rundgang in Playwright-Chromium ohne Fehler; axe auf elf Seiten (Verstösse ohne `label-content-name-mismatch`): vorher 52, nachher 0.

Fassung 3 → 4 (Nachzug der Antworten Marcos vom 28. November 2026, `20` E-28-01 bis E-28-69; die Zahl der
Seiten und Dialoge bleibt 121, neu sind nur Zustände, Dialoginhalte und ein Verwaltungsdialog):

- **E-28-02 (b), E-28-29 (b):** Schalter «Vorladen für Sender dieser Quelle» in LA-02 (Spalte), LA-03, LA-09
  (Verweis); `preloadEnabled` je Quelle. **E-28-30 (a):** Dauersender ohne Abnehmer weicht («zurückgestellt: Platz
  für einen Zuschauer»); Zustand «Dauerempfang belegt die Kapazität» entfällt, «Server ausgelastet» nur noch, wenn
  nichts mehr weichen kann. Beides Abweichung vom Auftrag auf Marcos Wort.
- **E-28-10 (b):** LA-16 ohne Ortswahl für den Startpuffer, neuer Dialog «Grösse des Startpuffers» (Abweichung vom
  Auftrag auf Marcos Wort). **E-28-39, E-28-46 (a), E-28-49 (B):** 20 GB je Konto, Überlauf läuft zu Ende,
  Höchstzahl gleichzeitiger Aufnahmen ab Werk ohne Grenze.
- **E-28-16 (B):** «Live-TV» auch oben neben Start und Suche. **E-28-15 (C):** Bereich der Verwaltung erst mit
  Quelle; «Live-TV einrichten» in der Übersicht (Zustand «Leer»).
- **E-28-53 (B), E-28-43 (B), E-28-42 (a), E-28-63 (b), E-28-44 (a), E-28-25 (a):** Serienregel mit Zeitfenster,
  Wochentagen und Erstausstrahlungen; LS-14 mit Terminen und Regeln nur lesend; Schalter «Variante E-28-42 (a)»
  entfällt; Meldungen in der Glocke; Hinweis auf getrennte Spuren; feste Ziele im EPG-Dialog.
- **E-28-12 (b), E-28-60 (b):** Safari, iPhone und iPad «nicht geprüft, nicht zugesagt»; die Mockups nennen nur die drei gebauten Clients.
- **Entschieden statt offen:** Hinweise auf `20` E-28-02, -29, -30, -42, -43, -53, -57 sind in «entschieden am
  28. November 2026» geändert; die Texte «Vorschlag, hängt an Frage F-23» und «offene Frage F-1» sind aus dem
  Mockup entfernt.

Fassung 2 → 3 (Review 4 und 6, Entscheide des Koordinators, Nachzug nach 14 Abschnitt 13 und 15 Abschnitt 10,
28. November 2026):

- **Bilder:** Schalter «Echte Logos und Bilder» ab Werk «automatisch» mit einer Probe je Sitzung; Bildsatz
  ausserhalb des Arbeitsbaums, `shared/img` ist ein Link (Abschnitt 2).
- **RG-03:** Schalter «Vorladen für Sender dieser Quelle» entfallen; Vorladen nur global und je Sender; Hinweis
  in LA-09, Ereignisse «vorsorglicher Empfang ruht» in LA-13 (Muster A/B). Die frühere Zeile «hängt an `04`
  F-3/F-9» entfällt: Der Schalter ist nur noch Variante (b) der Frage `20` E-28-02/E-28-29.
- **RG-02:** Ein laufender Dauersender weicht nicht; 3sat nur als «konnte nicht starten» (2 Versuche); neuer
  Player-Zustand «Server ausgelastet: Dauerempfang belegt die Kapazität»; Warnung «Dauersender belegen mehr
  als die Hälfte».
- **T-29, RT-06:** Deaktivieren mit 12 Stunden und «Sofort beenden»; Entfernen und Ändern einer Quelle mit
  Zahl der Betroffenen, «enden innert 5 Sekunden».
- **RT-05:** feste Ziele als Einzeladresse mit Port, Netz höchstens /28 mit zweiter Bestätigung.
- **RT-01:** Zustand «Eindämmung nicht verfügbar» mit Warnung in der Verwaltung und Fehlerbild im Player.
- **RG-05:** Untertitel im Browser ausgegraut, in den Apps wählbar, Teletext nirgends.
- **14 Abschnitt 13:** Grund des Zustands «startet», Pause zu lang, App nach 30 s im Hintergrund, LS-14 ohne
  Zahl geplanter Termine, A-12 nur als Variante E-28-42 (a), LS-22 mit «Titel und Sender in Meldungen nach
  aussen nennen». LD-02, LD-04, LD-05 (0/5/15/30 Minuten) waren schon nachgezogen.
- **RG-13:** Kennungen auf `20` E-28-nn.

Fassung 1 → 2 (Review 3 und Nachzug nach 14/15 Fassung 2, 28. November 2026):

- **RM-01:** LA-09/LA-03 nur noch «Vorladen für Sender dieser Quelle» (Abschnitt 6; in Fassung 3 entfallen).
- **RM-02:** Ohne Recht nichts vom Bereich: Mockup-Vermerke aus dem App-Bild entfernt (Start, Suche,
  Benachrichtigungen, Profile, Radio, unveränderte Seiten), Block «Live-TV» in LS-21 nur für das Hauptprofil,
  Fernbedienungstasten ohne Recht stumm.
- **RM-03:** «Leer» leert im Kern auch Aufnahmen, Planungen, Erinnerungen, Favoriten und «Zuletzt gesehen».
- **RM-04:** Kontrast gemessen und angehoben (Abschnitt 8).
- **RM-05:** LA-03 sagt nach fehlgeschlagenem Test, warum es nicht weitergeht, und führt zurück zu Schritt 2.
- **RM-06:** «Liste leeren» in allen drei Clients. **RM-07:** LA-01 meldet «Speicher voll», «Netzlaufwerk
  nicht eingehängt», «Speicher knapp» und «EPG-Import fehlgeschlagen»; die Pille der Seitenleiste folgt.
- **RM-08:** Zahlen stimmig: Warnungen überall aus `SIM.warningCount()` mit demselben Wortlaut; laufende
  Aufnahmen in LA-01, LA-12, LA-14 aus einer Funktion; Duplikate 3; Vorschau und Import gleich; LA-21
  «Live-TV-Wiedergaben»; «31 gespeicherte Aufnahmen»; Bibliothekszahlen in allen Clients gleich (Filme 1'846,
  Webradio 3).
- **RM-09** bis **RM-11**, **RM-14** bis **RM-16:** behoben (Handy «Erinnern», Weitere Termine, Marke «NEU»,
  Textfehler, gleiche Meldungen nur einmal, Meldungen am TV oben, Fehlerschalter wirken sofort).
- **RM-12:** Schalter «automatisch» mit einer Probe je Sitzung: mit Bildsatz echte Logos, ohne ihn nur die eine
  fehlgeschlagene Probe; «an» und «aus» übersteuern. Bilder liegen ausserhalb des Arbeitsbaums (Link `shared/img`). **RM-13:** `.omc/`
  nicht gelöscht (Abschnitt 7).
- **Nachzug** nach `MOCKUP-NACHZUG.md` und 14/15 Fassung 2 (Abschnitt 6, Zeilen «Mockup nachgezogen»); neue
  Beispieldaten: Startpuffer im Arbeitsspeicher, Timeshift-Deckel 50 GB, 3sat als Dauersender, der nicht starten konnte (Fassung 3), Obergrenze
  8 Eingänge und 4 vorgeladene, EPG alle 24 Stunden, Konto des Administrators mit Live-TV.
