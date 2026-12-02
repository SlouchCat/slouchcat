# Konzept 28 · Oberfläche für Zuschauer

Stand: 28. November 2026 · Fassung 4 · Status: Konzept freigegeben (29. November 2026, nach Gesamtreview); Baufreigabe steht aus

Dieses Dokument beschreibt jede Seite, jeden Dialog und jeden Zustand des Live-TV-Bereichs für
Zuschauer in den drei Clients **Web-App** (Computer, Tablet, Handy-Browser), **Handy-App** (Android,
Konzept 27) und **TV-App** (Android TV / Google TV, Konzept 26). Es ist die Bauvorlage für die
klickbaren Mockups (`docs/planning/mockups/28-live-tv/`) und später für den Bau. Die Verwaltung steht
in `15-administration.md`.

Alles hier ist **spezifiziert**, nichts ist gebaut. Wo ein bestehendes Bauteil wiederverwendet wird,
steht sein Ort im Repo dabei (**gebaut**, Datei). Werte wie Schwellen in Sekunden sind **Vorschläge**,
die das Fachkonzept (`03-fachkonzept.md`) oder Streaming (`05-streaming-und-fast-zapping.md`)
festlegen; Zielzeiten sind zu prüfende Grössen, keine Zusage. Die Gestaltungsfragen stehen als **F-n** in
Abschnitt 9. Die Nummern F-1 bis F-12 und F-23 gehören zu diesem Dokument; `15-administration.md`
führt F-13 bis F-22. `20-offene-entscheidungen.md` übernimmt sie als «`14` F-n».

**Stand der Fragen:** Marco hat am 28. November 2026 alle Fragen beantwortet (`20`, Abschnitt «Deine Antworten
vom 28. November 2026»). Jede Frage hier nennt ihre Nummer in `20` (E-28-nn) und die Antwort; nicht gewählte
Varianten heissen «verworfen». Das war noch nicht «Konzept freigegeben» und keine Baufreigabe; das Konzept hat Marco am 29. November 2026 gesondert freigegeben, die
Baufreigabe steht für jede Stufe aus, nichts ist gebaut. «Konzept freigegeben» und «Baufreigabe einer Stufe» sind zwei verschiedene Schritte.

**Massgeblich** sind für Zahlen `04-architektur.md` (Fassung 5) Abschnitt 14, für Sicherheit `12-sicherheit.md`
(Fassung 4; wo es strenger ist als `04`, gilt `12`), für fachliche Regeln `03-fachkonzept.md`
(DR-nn), für Aufnahmen `11-dvr.md`, für Timeshift `10-timeshift.md`, für die Stufen `18-umsetzungsplan.md`.
Die klickbaren Mockups sind gebaut (`19-mockups.md`); wo sie von diesem Dokument abweichen, steht es an der
Stelle als «Im Mockup anders, weil …» oder ist hier nachgezogen (Abschnitt 11).

**Stufen** (nach `18` 4.3 bis 4.13): Jede Seite nennt ihre Stufe. Entschieden am 28. November 2026
(E-28-01 (c), `03` F-6): Jede Stufe mit sichtbarer Funktion liefert **Web-App, TV-App und Handy-App**. Die
App-Ausgaben dürfen kurz nach dem Server-Release folgen (Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt), gehören aber zur Abnahme der Stufe. Die Stufe einer
Seite gilt darum für alle drei Clients, in denen es die Seite gibt (Spalten «Client», «Handy-App», «TV» in 1.2
und 2); je Seite der Handy-App gehört ein Oberflächentest (`XScreenTest`, Regel 8) in dieselbe Stufe, je Seite
der TV-App der Tastentest. Verworfen ist die frühere Vorgabe (b) (TV-App je Stufe, Handy-App gesammelt nach
Stufe 5 oder 6); eine eigene Sammelstufe für die Handy-App gibt es nicht mehr.

Kurz erklärt: **EPG** ist die elektronische Programmzeitschrift, also die Programmdaten der Sender.
**Timeshift** heisst zeitversetztes Fernsehen: anhalten, zurückspulen, wieder zu «live». **Zappen**
heisst schnell von Sender zu Sender schalten.

---

## 0. Grundsätze für alle Seiten

1. **Ohne Recht fehlt der Bereich.** Hat das Profil das Recht «Live-TV» nicht (wirksam nur, wenn Konto
   und Profil es haben), gibt es keinen Eintrag, keine Route, keinen Hinweis. Eine direkt aufgerufene
   Adresse zeigt die bestehende Seite «Nicht gefunden» (Server antwortet 404, nie 403). Dasselbe gilt
   für das Recht «Aufnahmen» (alle Aufnahme-Knöpfe, Seiten LS-08 bis LS-12 und LS-14 fehlen; vorhandene
   Aufnahmen sind dann 404 und bleiben gespeichert, Planungen ruhen; entschieden am 28. November 2026,
   E-28-41 (a)) und das Recht «Timeshift» (Anhalten und Zurückspulen fehlen, Abschnitt 4.7). Timeshift und
   Aufnahmen setzen Live-TV voraus (`03` DR-22). Benannte Ausnahme A-12 (entschieden am 28. November 2026,
   E-28-42 (a)): Das Hauptprofil erreicht die Aufnahmen seiner Profile mit Altersgrenze auch ohne eigenes
   Live-TV-Recht, aber nur Liste, Belegung und Löschen, nicht das Abspielen (LS-14). Der Server prüft in
   fester Reihenfolge (`12` 9.3): Anmeldung, Recht, Objekt, erst dann Grenzen und Zustände; ein Profil ohne
   Recht sieht darum nie «ausgelastet», «zu schnell» oder «Sehzeit aufgebraucht», sondern nur «Nicht gefunden».
2. **Kein Altersfilter.** Live-TV zeigt allen freigegebenen Profilen alle Sender des Angebots. Es gibt
   keine Sperre nach Sender, Sendung oder Programmdaten (LTV-015, benannte Ausnahme vom Altersmodell).
3. **Aufnahmen sind privat.** Sie erscheinen nur in «Meine Aufnahmen» des eigenen Profils, nie auf der
   Startseite, in der Suche, in Sammlungen oder in der Bibliothek. Einzige Ausnahme: das Hauptprofil
   sieht die Aufnahmen der Profile mit Altersgrenze (LS-14).
4. **Ehrliche Programmdaten.** Fehlt etwas im EPG, steht «Keine Programmdaten», nie ein erfundener Titel,
   nie ein geschätztes Ende. Der Sender lässt sich trotzdem einschalten.
5. **Kein verpasstes Fernsehen.** Vergangene Sendungen sind nur Information. Es gibt keinen Knopf
   «Von vorne», kein Archiv, keine Wiedergabe vor dem eigenen Einschalten (LTV-007, LTV-013).
6. **Ein Sender je Player.** Keine Vorschau mit laufendem Bild im Raster, kein Bild-im-Bild, kein
   Mehrfachbild (LTV-016). Wer den Player verlässt, beendet die Wiedergabe.
7. **Marcos Gestaltungsregeln.** Klappbares ist zu und zeigt seine Zusammenfassung in der Kopfzeile
   (Ausnahmen: Sprunglink öffnet sein Ziel, eben Angelegtes ist offen, Aufklapper mit Fehler öffnet
   sich). Rahmen mindestens 3:1, gedämpfter Text mindestens 8:1 gegen seinen Grund. Senderlogos und
   Sendungsbilder bekommen keinen Rahmen. Anlegen und Ändern im selben Dialog. Medienauswahl links.
8. **Kein neues Designsystem.** Bestehende Bauteile aus `web/src/ui`, `android/core/design`,
   `android/app-tv/.../ui` und Tokens aus `packages/design-tokens`. Neue Bauteile nur, wo nichts passt
   (Abschnitt 6).
9. **Texte und Farben** nur aus `web/src/locales/*.json` (Namensraum `live`) und aus Tokens (Regel 9).

### 0.1 Beispieldaten für die Mockups

Alle Inhalte sind **Beispieldaten** und im Mockup als solche zu kennzeichnen (Fussnote «Beispieldaten,
simulierte Wiedergabe»). Keine Logos und keine Sendungsbilder ins Repo; Logos zeigt das Mockup als
Initialen auf Fläche (`StationLogo`-Rückfall), Bilder aus dem lokalen, nicht eingecheckten `img/`
(Baukästen 26/27) oder gar nicht. Episodentitel sind erfunden.

**Uhrzeit im Mockup:** Samstag, 28. November 2026, 20:41.

**Konto** «Familie Keller» (`familie.keller@example.ch`), Kontingent für Aufnahmen 200 GB (vom
Administrator so gesetzt; die Werksvorgabe ist 20 GB je Konto, entschieden am 28. November 2026, E-28-39), Rechte
Live-TV, Aufnahmen und Timeshift an. Profile: **Anna** (Hauptprofil, ohne Altersgrenze), **Luca**
(Altersgrenze 16), **Mia** (Altersgrenze 6). Timeshift-Höchstdauer: Werksvorgabe 60 Minuten (`04` 14.6,
`03` DR-07); **die Beispielinstanz hat 2 Stunden eingestellt** (so auch im Mockup), damit die Beispiele
mit langem Zeitversatz funktionieren.

**Sender** (Nummer · Name · Land · Sprache · Gruppen · Programmdaten):

| Nr. | Sender | Land | Sprache | Gruppen | EPG |
|---|---|---|---|---|---|
| 1 | SRF 1 | CH | Deutsch | Schweiz, Vollprogramme | ja |
| 2 | SRF zwei | CH | Deutsch | Schweiz, Sport | ja |
| 3 | SRF info | CH | Deutsch | Schweiz, Nachrichten | ja |
| 4 | RTS 1 | CH | Französisch | Schweiz | ja |
| 5 | RSI LA 1 | CH | Italienisch | Schweiz | ja |
| 7 | TeleZüri | CH | Deutsch | Schweiz, Regional | **keine Zuordnung** |
| 10 | Das Erste | DE | Deutsch | Deutschland, Vollprogramme | ja |
| 11 | ZDF | DE | Deutsch | Deutschland, Vollprogramme | ja |
| 12 | 3sat | DE | Deutsch | Deutschland, Kultur | ja |
| 13 | arte | DE | Deutsch/Französisch | Deutschland, Kultur | ja |
| 14 | ZDFneo | DE | Deutsch | Deutschland | ja |
| 15 | ZDFinfo | DE | Deutsch | Deutschland, Nachrichten | ja (Sender gerade gestört) |
| 16 | tagesschau24 | DE | Deutsch | Deutschland, Nachrichten | ja |
| 17 | phoenix | DE | Deutsch | Deutschland, Nachrichten | **lückenhaft** (Daten nur bis 20:00) |
| 18 | KiKA | DE | Deutsch | Deutschland, Kinder | ja, endet 21:00 |
| 30 | ORF 2 | AT | Deutsch | Österreich | ja |

**Favoriten von Anna** (in dieser Reihenfolge): SRF 1, SRF zwei, Das Erste, ZDF, arte.
**Zuletzt gesehen:** SRF zwei (vor 5 Min.), SRF info, ZDF, KiKA.

**Programm Samstag 28.11.** (Ausschnitt 19:00–23:30):

| Sender | Sendungen |
|---|---|
| SRF 1 | 19:30 Tagesschau · 19:55 Meteo · 20:05 Wort zum Sonntag · 20:10 Happy Day (Show, bis 22:00) · 22:00 Tagesschau Nacht · 22:15 Sportaktuell · 22:40 Der Bestatter (Krimiserie, S06E03 «Das letzte Hemd») |
| SRF zwei | 19:00 Eishockey National League: ZSC Lions – HC Davos (live, bis 21:45) · 21:45 Sport aktuell · 22:15 Der Marsianer (Spielfilm, bis 00:35) |
| SRF info | stündlich Tagesschau (10 Min.), dazwischen Kassensturz (Wiederholung), 10 vor 10 (Wiederholung) |
| Das Erste | 19:50 Wetter vor acht · 20:00 Tagesschau · 20:15 Klein gegen Gross (Show, bis 23:15) · 23:15 Tagesthemen |
| ZDF | 19:00 heute · 19:25 Der Bergdoktor (Wiederholung) · 20:15 Ein starkes Team: «Tödliche Ernte» (Krimi, bis 21:45) · 21:45 heute-journal · 22:00 Der Kommissar und das Meer · 23:30 das aktuelle sportstudio |
| 3sat | 19:20 Wilde Schweiz (Doku) · 20:15 Kabarett aus der Schweiz · 21:45 Kulturzeit extra |
| arte | 19:20 ARTE Journal · 19:40 Die Alpen von oben (Doku, bis 21:15) · 21:15 Tracks |
| KiKA | 19:30 logo! · 19:50 Unser Sandmännchen · 20:00 Checker Tobi · 20:30 Die Sendung mit der Maus · **ab 21:00 keine Programmdaten** |
| phoenix | 19:30 phoenix der tag · **ab 20:00 keine Programmdaten** |
| TeleZüri | **keine Programmdaten** (ganze Zeile) |

Sonntag 29.11.: SRF 1 20:05 und Das Erste 20:15 «Tatort: Die Stille nach dem Sturm» (Serie Tatort,
Erstausstrahlung). Für die Serienaufnahme gibt es so denselben Titel auf zwei Sendern.

**Aufnahmen von Anna:**

| Titel | Sender | Zeit | Grösse | Zustand |
|---|---|---|---|---|
| Eishockey: ZSC Lions – HC Davos | SRF zwei | heute ab 20:12 (Sofortaufnahme bis Sendungsende 21:45 + 10 Min.) | 2,9 GB bisher | **läuft** |
| Tatort: Spur im Nebel | Das Erste | So 22.11., 20:13–21:55 | 5,8 GB | fertig, angesehen; Serie «Tatort», behalte die letzten 10 |
| Arena | SRF 1 | Fr 27.11., 22:23–23:50 | 4,1 GB | fertig, 35 % gesehen; wird am 27.12. gelöscht (Frist 30 Tage) |
| Terra X: Die Alpen | ZDF | Mi 25.11., 19:13–20:10 | 3,2 GB | **unvollständig**: 2 Lücken, 6 Min. fehlen (Sender war nicht erreichbar) |
| Kassensturz | SRF 1 | Di 24.11., 21:03–21:55 | – | **fehlgeschlagen**: Sender war nicht erreichbar |
| Der Bergdoktor | ZDF | Do 26.11., 20:13–21:55 | – | **nicht aufgenommen**: Kontingent des Kontos war voll |

**Geplant von Anna:** Einzel «das aktuelle sportstudio» (ZDF, heute 23:30); Einzel «Der Marsianer»
(SRF zwei, heute 22:15–00:35, überschneidet sich mit «sportstudio», Hinweis, kein Konflikt); Serie
«Tatort» (alle Sender, Folgen mit Kennung, behalte 10; nächster Termin So 20:05 SRF 1, die Ausstrahlung
20:15 Das Erste ist als «schon geplant» übersprungen); wiederkehrend «Tagesschau» (SRF 1, Mo–Fr ab
19:30, Dauer 25 Min., behalte 5); manuell «TV24, Mo 30.11., 21:00–22:00» (Sender ist aus dem Angebot
verschwunden: Warnung «Sender nicht verfügbar»).

**Erinnerungen von Anna:** «Tatort: Die Stille nach dem Sturm», So 20:05, SRF 1, 5 Min. vorher;
«Sport aktuell», heute 21:45, SRF zwei, zum Beginn.

**Kontingent:** 200 GB; belegt 142 GB in 31 Aufnahmen (Anna 82 GB, Luca 56,7 GB, Mia 3,3 GB; so im
Mockup), frei 58 GB.

**Aufnahmen von Mia** (für LS-14): «Checker Tobi» (KiKA, Sa 21.11., 0,9 GB, fertig), Serie «Die
Sendung mit der Maus» (behalte 5, 3 Folgen, 2,4 GB). **Luca:** unter anderem «Eishockey: SCB – EV Zug»
(SRF zwei, Di 24.11., 6,1 GB, fertig); zusammen 56,7 GB.

---

## 1. Einordnung in die Clients

### 1.1 Wo Live-TV erscheint

```mermaid
flowchart LR
  subgraph Web["Web-App"]
    W0["Hauptnavigation oben<br/>Eintrag «Live-TV» neben Start und Suche"]
    W1["Seitenleiste · Band «Meine Medien»<br/>Eintrag «Live-TV» neben «Radio»"]
    W2["Handy-Breite: Menü (Schublade)<br/>beide Einträge"]
  end
  subgraph App["Handy-App"]
    A1["Menü zum Hereinwischen · Gruppe Medien<br/>MediaEntry «livetv» neben Webradio"]
    A2["Untere Leiste unverändert"]
  end
  subgraph TV["TV-App"]
    T1["Leiste links · Abschnitt Medien<br/>RailEntry «livetv» vor Webradio"]
    T2["«Läuft gerade» auch für Live-TV"]
  end
  W0 --> L
  W1 --> L["Live-TV-Bereich<br/>Reiter: Start · Sender · Programm · Aufnahmen · Erinnerungen"]
  W2 --> L
  A1 --> L
  T1 --> L
```

| Client | Ort | gebaut als Vorbild | Neu |
|---|---|---|---|
| Web Computer und Tablet (ab 768 px) | Seitenleiste, Band «Meine Medien», Eintrag **«Live-TV»** mit Symbol `tv` und Zählertext «16 Sender» bzw. «Live»; **dazu** oben in der Hauptnavigation ein Eintrag **«Live-TV»** neben Start und Suche (E-28-16 (B)) | Radio-Eintrag in «Meine Medien» (`web/src/app/AppLayout.tsx`, `MyMediaKey` in `api/openapi.yaml`); Einträge Start und Suche der oberen Gruppe (`AppLayout.tsx`) | neuer Schlüssel `livetv` in `MyMediaKey`; Reihenfolge und Ausblenden über Verwaltung «Meine Medien» (LA-26); neuer Eintrag in der oberen Gruppe |
| Web Handy (unter 768 px) | dieselbe Liste in der Menü-Schublade hinter dem Menüknopf, mit beiden Einträgen | `SideNavMenu`, `SideNavDrawer.tsx` | – |
| Handy-App | Menü zum Hereinwischen, Gruppe «Medien», Eintrag **«Live-TV»** direkt nach Webradio (`order = 95`); untere Leiste (Start, Suche, Downloads, Wünsche, Mehr) bleibt; ab 700 dp feste Seitenspalte | `MediaEntry` in `android/app-mobile/.../shell/Registry.kt`, Webradio `audio/AudioFeature.kt` (`order = 90`) | `MediaEntry("livetv", MediaSection.Media, 95, …)` und `LiveTvFeature` in `Features.kt` |
| TV-App | Leiste links, Abschnitt «Medien», Eintrag **«Live-TV»** vor Webradio (`order = 990`); «Läuft gerade» zeigt auch den laufenden Sender | `RailEntry` in `android/app-tv/.../shell/Registry.kt`, `RADIO_ORDER = 1_000`, `NOW_ORDER = 1_001` | `RailEntry("livetv", RailSection.Media, 990, …)` |

**Ohne Recht** fehlen alle Einträge, die Zahl in «Meine Medien» ebenso. Die Zähler-Abfrage
liefert den Eintrag gar nicht erst (der Server entscheidet, Regel 12). Eine App ohne Live-TV-Fassung bekommt
den Eintrag ebenfalls nicht (`08` 7.2).

`03` DR-23, entschieden am 28. November 2026 (E-28-16 (B), `14` F-12): Live-TV steht in der Web-App im Band
«Meine Medien» der Seitenleiste, wie Webradio heute, **und** zusätzlich oben in der Hauptnavigation neben Start
und Suche; beides nur bei wirksamem Recht. Verworfen ist (A), der Eintrag nur in «Meine Medien»; das Mockup
zeigt noch (A) und zieht nach (Abschnitt 13). Die Startseite bekommt keine Live-TV-Reihe (DR-23).

**Weitere Clients** (entschieden am 28. November 2026):

- **Fire TV** ist Nicht-Ziel und wird in diesem Konzept nicht betrachtet (E-28-60 (b)). Das ist eine
  **Abweichung vom Auftrag auf Marcos Wort (E-28-60, 28. November 2026)**: LTV-014 nennt Fire TV unter
  «Berücksichtige»; `03` LTV-014.82 entfällt.
- **Safari, iPhone und iPad** sind Web-Clients (Smartphone, Tablet): **gebaut wie die übrigen Browser, nicht
  geprüft, nicht zugesagt** (E-28-12 (b)); der Release-Text sagt es. Die Prüfung V-3 wird nachgeholt, wenn ein
  Gerät da ist. Die Seiten dieses Dokuments sind dieselben; Unterschiede zeigt nur der Player (4.10).

**Innerhalb des Bereichs** führt eine Reiterleiste oben durch die Hauptseiten. Sie erscheint auf allen
Live-TV-Seiten ausser dem Player:

| Reiter | Seite | nur mit Recht |
|---|---|---|
| Start | LS-01 | Live-TV |
| Sender | LS-02 (mit «Meine Sender» LS-03) | Live-TV |
| Programm | LS-04 (mit Programmsuche LS-05) | Live-TV |
| Aufnahmen | LS-08 (mit Geplant LS-11) | Aufnahmen |
| Erinnerungen | LS-13 | Live-TV |

Web: Bauteil `Tabs` als Linkreiter (wie `AreaTabs` der Verwaltung, `web/src/ui/AreaTabs.tsx`), Ziel im
URL. Handy-App: Reiter als `SlouchcatChip`-Reihe unter der `TopBar`, waagrecht scrollbar. TV: Reiterreihe
oben als fokussierbare Chips; ↑ aus der ersten Inhaltsreihe führt hinein, ↓ zurück.

### 1.2 Bestehende Seiten, die sich ändern

| Kennung | Seite | Änderung | Client | Stufe |
|---|---|---|---|---|
| LS-20 | Hauptnavigation | Eintrag «Live-TV» (oben 1.1); in der Web-App in «Meine Medien» **und** oben neben Start und Suche (E-28-16 (B)) | alle | 1 |
| LS-21 | Profile verwalten: Profilformular (`/settings/profiles`, `web/src/features/profiles/ProfileForm.tsx`; Handy-App Einstellungen › Profile; TV «Profile verwalten») | neuer Block «Live-TV» mit drei Schaltern (Abschnitt 1.3); Link «Aufnahmen meiner Profile» (LS-14, `03` DR-02); im Löschdialog eines Profils Zahl und Grösse seiner Aufnahmen (`03` DR-04); ersetzt oder entfernt das Hauptprofil die PIN eines Profils ohne Altersgrenze, enden dessen Sitzungen, und das Profil bekommt in seiner Glocke «Deine PIN wurde vom Hauptprofil geändert» (entschieden am 28. November 2026, E-28-63 (b); es endet die Profilwahl, nicht die Anmeldung: Web-App, Handy-App und TV-App zeigen wieder die Profilauswahl und bleiben angemeldet, Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt; `03` LTV-009.15, `12` SM-57; LS-23) | alle | 1 (Schalter «Live-TV»), 4 («Timeshift»), 5 («Aufnahmen», Link, Löschdialog, Meldung beim PIN-Ersatz) |
| LS-22 | Benachrichtigungen einstellen (`/settings/notifications`, `features/notifications/ChannelSettingsPage.tsx`) | drei neue Ereignisarten mit je einem Schalter: «Sendungserinnerung», «Aufnahme fertig», «Aufnahme fehlgeschlagen» (darunter auch «nicht aufgenommen, Kontingent voll»; `07` W-21); Kanäle: Glocke und Kanäle des Kontos (entschieden am 28. November 2026, E-28-22 (a), `03` F-3); dazu ein Schalter des Profils «Titel und Sender in Meldungen nach aussen nennen» (ab Werk aus, für Profile mit PIN nie; `12` SM-56, `07` `profiles.live_notify_titles`, `08` `liveTitles`) | Web, Handy-App | 2 (Erinnerung), 5 (Aufnahmen) |
| LS-23 | Benachrichtigungen (Glocke, `features/discover/NotificationsPage.tsx`, `ui/InboxEntry.tsx`) | neue Einträge mit Symbol `reminder`/`record`, Ziel Sendungsdetails, Player oder Aufnahme; bei Profilen mit PIN über externe Kanäle ohne Titel (`03` DR-05). Dazu nur in der Glocke: «Das Hauptprofil hat ‹Checker Tobi› gelöscht.» für ein Profil mit Altersgrenze, dessen Aufnahme das Hauptprofil gelöscht hat (E-28-43 (B), `03` LTV-009.14, `11` 11 `live_recording_deleted`; der Text nennt «das Hauptprofil», keinen Namen: achter Nachtrag zu Frage 37, Wortlaut der Option: «Das Hauptprofil»), «Deine PIN wurde vom Hauptprofil geändert» (E-28-63 (b), `11` 11 `profile_pin_changed`) und «Der Sender ‹…› wurde entfernt, 2 geplante Aufnahmen sind abgesagt.» je Profil und gelöschtem Sender (achter Nachtrag zu Frage 37, `07` 3.11 `live_channel_gone`) | alle | 2, 5 |
| LS-24 | Suche (`/search`, `features/discover/SearchPage.tsx`) | **keine Änderung**: Die Programmsuche gibt es nur im Live-TV-Bereich (LS-05; entschieden am 28. November 2026, E-28-23 (a), `03` F-5); **nie Aufnahmen** | Web, Handy-App, TV | – |
| LS-25 | Ton-Vorrang (`web/src/app/radio/priority.ts`) und Mini-Player-Dock | Live-TV ist eine dritte Tonquelle: Einschalten von Live-TV beendet Radio und Hörbuch vor dem Umschalten (entschieden am 28. November 2026, E-28-65 (a)); es spielt immer nur ein Ton; Verlassen des Live-Players hinterlässt **keinen** Mini-Player (kein Bild-im-Bild) | Web; Handy-App analog | 1 |
| LS-26 | Startseite | **keine Änderung** (`03` DR-23); Aufnahmen nie | alle | – |

### 1.3 Die drei Schalter im Profilformular (LS-21)

Nur das **Hauptprofil** ändert Profile (bestehende Regel `requirePrimary`). Neuer Block im
Profilformular, als Aufklapper (zu), Kopfzeile mit Zusammenfassung, z. B. «Live-TV: an · Aufnahmen: an ·
Timeshift: aus».

```
┌ Live-TV ─────────────────────────── an · Aufnahmen an · Timeshift aus  ▾ ┐
│ [■] Live-TV                                                              │
│     Fernsehen schauen und das Programm sehen.                            │
│ [■] Aufnahmen                                                            │
│     Sendungen aufnehmen. Aufnahmen belegen Speicher des Kontos.          │
│ [ ] Timeshift                                                            │
│     Live-TV anhalten und zurückspulen, bis zum eigenen Einschalten.      │
│ ⓘ Live-TV zeigt alles, was der Sender zeigt. Slouchcat prüft keine       │
│   Altersfreigaben von Sendern oder Sendungen.                            │
└──────────────────────────────────────────────────────────────────────────┘
```

- **Bauteile (gebaut):** `Switch` mit Hilfetext, Muster «Darf anfordern» (`ProfileForm.tsx`, Texte
  `profiles.settings.form.canRequestCapped/…Help`), `DisclosureGroup`/`BandPanel` für den Aufklapper,
  `Notice` (info) für den Hinweis.
- **Hinweis «zeigt alles»** erscheint bei **jedem** Profil mit Altersgrenze, auch wenn der Schalter aus
  ist, und zusätzlich als Bestätigung beim Einschalten: Ein kleiner `ConfirmDialog` «Live-TV für Mia
  einschalten? Mia sieht dann alle Sender und Sendungen ohne Altersprüfung.» [Einschalten] [Abbrechen].
  Bei Profilen ohne Altersgrenze kein Dialog.
- **Deckel des Kontos:** Hat das Konto ein Recht nicht, ist der Schalter gesperrt (`aria-disabled`,
  fokussierbar) mit Text «Für dein Konto nicht freigeschaltet. Das kann der Server-Admin ändern.»
  (Muster `canRequestCapped`).
- **Abhängigkeit:** «Aufnahmen» und «Timeshift» sind nur wählbar, wenn «Live-TV» an ist; sonst gesperrt
  mit «Zuerst Live-TV einschalten.»
- **Vorgabe beim Anlegen** eines Profils: Profile mit Altersgrenze haben alle drei Schalter aus
  (`03` DR-01). Die übrigen Werkseinstellungen und der Bestand bei Einführung sind entschieden am
  28. November 2026 (E-28-09 (a) mit (i), `03` F-1): Profile ohne Altersgrenze an, Konten aus; bei der
  Einführung alle Konten mit der Rolle Administrator an; gleich für «Timeshift» und «Aufnahmen».
- **Keine Kopplung an die Altersgrenze:** Ändert das Hauptprofil später die Altersgrenze, bleiben die
  Schalter, wie sie sind (LTV-015).
- **TV-App:** gleiche drei Schalter als `SwitchRow`-Zeilen; Bestätigung als `TvDialog`.

---

## 2. Seiteninventar

Routen der Web-App unter `/live`, Pfade als Vorschlag für `web/src/app/paths.ts`. Handy-App: Routen
`live/...` im Compose-Navigationsgraph. TV: Seiten der TV-App. «Recht» nennt das zusätzlich nötige Recht
neben «Live-TV». «Stufe» nach `18`; sie gilt für Web-App, Handy-App und TV-App gleich (E-28-01 (c)). Die
App-Ausgaben dürfen kurz nach dem Server-Release folgen (Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt) und gehören zur Abnahme der Stufe.

| Kennung | Seite | Zweck | Route Web | Handy-App | TV | Recht | LTV | Stufe |
|---|---|---|---|---|---|---|---|---|
| LS-01 | Live-TV-Start | Einstieg: jetzt, gleich, zuletzt, Favoriten, Genre, Einstiege | `/live` | `live` | Live-TV › Start | – | 014 | 1 (Zuletzt, Meine Sender, Einstiege); 2 (Jetzt, Gleich, Genre); 5 (Einstiege Aufnahmen) |
| LS-02 | Senderübersicht | alle Sender mit Jetzt/Danach, Gruppen, Filter, Suche | `/live/channels?group=&q=&country=&lang=&category=&fav=` | `live/channels` | Live-TV › Sender | – | 006, 014 | 1 (Jetzt/Danach ab 2; eigene Gruppen ab 1b) |
| LS-03 | Meine Sender | Favoriten ansehen und ordnen | `/live/channels/favorites` | `live/favorites` | Live-TV › Sender, Reihe «Meine Sender» + Ordnen | – | 001, 010, 014 | 1 |
| LS-04 | Programmzeitschrift | Raster Sender × Zeit; Handy als Liste | `/live/guide?day=&time=&group=` | `live/guide` | Live-TV › Programm; Taste GUIDE | – | 005, 014 | 2 (Aufnahme-Aktionen 5) |
| LS-05 | Programmsuche | Sendungen senderübergreifend finden, auch «nach Genre» | `/live/guide/search?q=&when=&genre=&group=` | `live/guide/search` | Live-TV › Programm › Suche | – | 005 | 2 |
| LS-06 | Sendungsdetails | eine Sendung mit allen Aktionen | `/live/programs/$programId` | `live/program/{id}` | Seitenmenü rechts oder eigene Seite | – | 005, 008, 014 | 2 (Aufnehmen 5, Serie 6) |
| LS-07 | Live-Player | Fernsehen schauen, zappen, Timeshift, sofort aufnehmen | `/live/watch/$channelId?list=` | `live/watch/{id}` | Vollbild | Timeshift für Spulen, Aufnahmen für ● | 007, 010, 014, 016 | 1 (Schauen, Zappen); 2 (Banner, Programm-Überlagerung); 3 (Hinweis «Ersatzquelle»); 4 (Timeshift, LD-10); 5 (Aufnehmen) |
| LS-08 | Meine Aufnahmen | private Aufnahmen des Profils | `/live/recordings?state=&sort=` | `live/recordings` | Live-TV › Aufnahmen | Aufnahmen | 008, 009, 014 | 5 (Serienstapel 6) |
| LS-09 | Aufnahme-Detail | eine Aufnahme: Zustand, Lücken, Aufbewahrung | `/live/recordings/$recordingId` | `live/recording/{id}` | Seite | Aufnahmen | 008, 009 | 5 |
| LS-10 | Aufnahme-Player | Aufnahme abspielen (auch laufende) | `/live/recordings/$recordingId/play` | Player | Player | Aufnahmen | 008, 016, 020 | 5 |
| LS-11 | Geplante Aufnahmen | Termine, Serien, Wiederkehrend | `/live/scheduled?tab=upcoming|series|recurring` | `live/scheduled` | Live-TV › Aufnahmen › Geplant | Aufnahmen | 008, 014 | 5 (Termine, Manuell); 6 (Serien, Wiederkehrend) |
| LS-12 | Konflikte und Warnungen | was einer geplanten Aufnahme im Weg steht | `/live/scheduled/warnings` | `live/scheduled/warnings` | Seite | Aufnahmen | 008, 019 | 5 |
| LS-13 | Erinnerungen | Sendungserinnerungen | `/live/reminders` | `live/reminders` | Live-TV › Erinnerungen | – | 005 | 2 |
| LS-14 | Aufnahmen meiner Profile | Hauptprofil: Aufnahmen der Profile mit Altersgrenze | `/live/recordings/profiles` | `live/recordings/profiles` | Live-TV › Aufnahmen › Profile | Hauptprofil, Aufnahmen | 009, 015 | 5 |
| LS-15 | Senderprogramm | Tagesprogramm eines Senders als Liste | `/live/guide/channel/$channelId?day=` | `live/guide/channel/{id}` | Seite | – | 005 | 2 («Zeit aufnehmen» 5) |

**Zustände je Seite** (Einzelheiten im jeweiligen Abschnitt):

| Seite | leer | lädt | Fehler | ohne EPG | ohne Recht Aufnahme | ohne Recht Timeshift |
|---|---|---|---|---|---|---|
| LS-01 | «Noch keine Sender» (Angebot leer) | Skeleton-Reihen | Fehlerseite mit «Erneut versuchen» | Reihen «Jetzt»/«Gleich» entfallen, Sender bleiben | Einstiege Aufnahmen/Geplant fehlen | – |
| LS-02 | «Keine Sender» / «Kein Sender passt» | Skeleton-Zeilen | `Notice` danger | «Keine Programmdaten» in der Zeile | – | – |
| LS-03 | «Noch keine Lieblingssender» | Skeleton | `Notice` | wie LS-02 | – | – |
| LS-04 | «Keine Sender in dieser Gruppe» | Skeleton-Zellen je Zeitfenster | `Notice` über dem Raster, Raster bleibt | Zelle «Keine Programmdaten» | Aufnahme-Kennzeichen und -Aktionen fehlen | – |
| LS-05 | «Nichts gefunden» | Skeleton | `Notice` | «Programmdaten fehlen für N Sender» | Aufnahme-Aktionen fehlen | – |
| LS-06 | – | Skeleton-Kopf | Seite «Nicht gefunden» (Sendung weg) | Seite nur über Sender erreichbar | Knöpfe fehlen | – |
| LS-07 | – | Umschaltbild (4.5) | Fehlerbilder (4.8) | Info zeigt «Keine Programmdaten» | Knopf ● fehlt | Pause/Spulen fehlen (4.7) |
| LS-08–12, 14 | eigene Leerzustände | Skeleton | `Notice` | Titel = «Manuelle Aufnahme …» | ganze Seiten fehlen | – |
| LS-13 | «Keine Erinnerungen» | Skeleton | `Notice` | – | – | – |
| LS-15 | «Keine Programmdaten für diesen Tag» | Skeleton | `Notice` | ganzer Tag «Keine Programmdaten» + «Zeit aufnehmen» | «Zeit aufnehmen» fehlt | – |

**Dialoge** (Kennung `LD-nn`, Abschnitt 5, Stufe in Klammern): LD-01 Aufnahme planen (5) · LD-02
Serienaufnahme (6) · LD-03 Manuelle (5) oder wiederkehrende Aufnahme (6) · LD-04 Sofortaufnahme (5) ·
LD-05 Erinnerung (2) · LD-06 Löschen und Abbrechen (5) · LD-07 Konflikt oder Warnung (5) · LD-08 Tag und
Uhrzeit wählen (2) · LD-09 Filterblatt, Handy (1) · LD-10 Senderwechsel bei Zeitversatz (4) · LD-11
Aufbewahrung ändern (5).

---

## 3. Die Seiten

Für jede Seite: Aufbau (oben nach unten, links nach rechts), Verhalten je Gerät, Tastatur und
Fernbedienung (Regel 8: Pfeiltasten, Tab, Enter, Zurück, sichtbarer Fokus, keine Fokusfalle).
«Zurück» heisst im Web Browser-Zurück bzw. Esc/Backspace, wo der Player es schon so hält; am Handy die
Systemgeste; am TV die Zurück-Taste. Der Fokusring ist überall `state.focus-ring`, 3 px
(`focus.ring.width`).

### 3.1 LS-01 Live-TV-Start

**Zweck:** schneller Einstieg. «Was läuft jetzt, was kommt gleich, wo war ich.»

**Aufbau (Web Computer):**

1. Seitenkopf: Titel «Live-TV», darunter Reiterleiste (1.1).
2. Hinweisband nur bei Bedarf: `Notice` warning «2 geplante Aufnahmen brauchen deine Aufmerksamkeit»
   → LS-12 (nur mit Recht Aufnahmen).
3. Reihe **«Jetzt im Fernsehen»** (`Row` Variante `cards`): `ProgramCard` (neu, 6.3) je Sender mit
   laufender Sendung: Bild der Sendung falls vorhanden, sonst Senderlogo gross auf Fläche
   `surface.2`; Senderlogo klein, Nummer, Titel, «20:10–22:00», Fortschrittsbalken, Abzeichen
   (● nimmt auf, Serie). Reihenfolge: erst Lieblingssender in ihrer Reihenfolge, dann nach Nummer. Klick
   = einschalten (LS-07). Kontextmenü «Details», «Aufnehmen», «Zum Senderprogramm».
4. Reihe **«Gleich im Fernsehen»**: Sendungen, die in den nächsten 60 Minuten beginnen, gleiche
   Reihenfolge, Karte zeigt «ab 21:45» statt Fortschritt. Klick = Sendungsdetails.
5. Reihe **«Zuletzt gesehen»** (`Row` Variante `tiles`): `ChannelCard` (neu, 6.2) mit Logo, Nummer,
   Name, Jetzt-Titel und Fortschritt. Klick = einschalten. Höchstens die letzten 20 Sender, gezählt ab dem
   ersten sichtbaren Bild; Vorladen zählt nicht (`03` DR-15). Menü der Reihe: «Liste leeren».
6. Reihe **«Meine Sender»** (`ChannelCard`), «Alle»-Link zu LS-03.
7. Reihe **«Nach Genre»** (`Row` Variante `chips`, `GenreChip`): Nachrichten, Sport, Film, Serie,
   Dokumentation, Kinder, Musik, Show, Kultur. Die Genres stammen aus den Programmdaten, nur Genres
   mit Treffern in den nächsten 3 Stunden. Klick → LS-05 mit `genre=…&when=now`.
8. Einstiege (`LinkCard`, vier nebeneinander): «Programmzeitschrift», «Meine Aufnahmen · 1 läuft»,
   «Geplant · 5», «Erinnerungen · 2». Die zwei Aufnahme-Karten nur mit Recht.

**Tablet:** gleiche Reihen, Karten kleiner (`size.poster.*` wie Startseite). **Handy (Web und App):**
Reihen untereinander, waagrecht wischbar; Einstiege als 2 × 2-Raster. Handy-App: `MediaRow`,
`RowHeader`, `MediaCard`. **TV:** Reihen als `TvCard`-Reihen, oben eine Vorschau der fokussierten Karte
(Titel, Zeit, zwei Zeilen Beschreibung, Hintergrund `art()` nur mit echtem Sendungsbild, sonst ruhige
Fläche `media.backdrop`). Erste Reihe hat den Startfokus.

**Tastatur Web:** Tab springt von Reihe zu Reihe (eine Reihe = ein Tab-Halt, wie `Row`), ←/→ innerhalb
der Reihe, Enter öffnet, Shift+F10 bzw. Kontextmenütaste öffnet das Kontextmenü. **TV:** ↑/↓ zwischen
Reihen, jede Reihe merkt sich die letzte Kachel (`focusKey`), OK öffnet, langes OK nicht verwendet;
Menü-Aktionen über die Taste «Optionen» gibt es am TV nicht, darum öffnet OK auf einer
«Gleich»-Karte die Sendungsdetails (LS-06 als Seitenmenü).

**Zustände:** lädt = `Skeleton` in Endmass je Reihe; leer (kein Sender im Angebot) = `EmptyState`
«Noch keine Sender. Sobald der Server-Admin Sender einrichtet, erscheinen sie hier.»; ohne EPG
(kein Sender hat Daten) = Reihen 3, 4, 7 fehlen, darüber `Notice` info «Für die Sender gibt es gerade
keine Programmdaten. Fernsehen geht trotzdem.»; Fehler = `features/shared/SystemState.tsx`.

### 3.2 LS-02 Senderübersicht

**Zweck:** alle Sender finden, filtern, einschalten, favorisieren.

**Aufbau (Web Computer):**

1. Kopf: «Sender» und Zahl «16 Sender» bzw. «3 von 16 Sendern».
2. Werkzeugleiste: `SearchField` («Sender suchen», sucht Name und Nummer), `FacetSelect` «Gruppe»
   (Alle Sender · Meine Sender · Schweiz · Deutschland · Österreich · Nachrichten · Sport · Kinder ·
   Kultur · Regional · Vollprogramme), `FacetSelect` «Land», «Sprache», «Kategorie», Ansichtsschalter
   `ToggleToolbar` «Liste | Kacheln». Filter stehen im URL (wie `features/radio/RadioPage.tsx`).
3. `ActiveFilters` mit «Alle Filter entfernen».
4. Inhalt **Liste** (Standard): `VirtualList` (`web/src/ui/VirtualList.tsx`) mit `ChannelRow` (neu,
   6.1): Nummer · Logo · Name · Jetzt (Titel, «20:10–22:00», Fortschritt) · Danach (Titel, «ab 22:00») ·
   Abzeichen · Herz · Menü ⋯. Sortiert nach Nummer, Sender ohne Nummer am Ende nach Name.
   **Kacheln:** `ChannelCard` im Raster (Muster `StationTile`).
5. Bei Gruppenwahl ein Gruppenkopf «Gruppe Schweiz · 6 Sender».

**Handlungen:** Klick auf die Zeile oder Enter = einschalten (LS-07, Zapping-Liste = aktuelle Filterung,
`?list=`); Herz = Favorit an/aus (`toast` «SRF 1 ist jetzt in Meine Sender · Rückgängig»); Menü ⋯:
«Senderprogramm» (LS-15), «Jetzige Sendung: Details», «Zu Meine Sender» / «Aus Meine Sender».

**Handy:** Filter hinter einem Knopf «Filter (2)» als `FilterSheet` (LD-09); Zeile zweizeilig (oben
Nummer, Logo, Name, Herz; unten Jetzt mit Fortschritt; Danach entfällt). Handy-App: Muster
`audio/RadioScreen.kt` (Filter, Ländersheet), `ListRow`. **TV:** Kopf mit Zahl, Suche mit
TV-Tastatur (`keyboard()`), Filter als Seitenmenü von rechts («Gruppe», «Land», «Sprache»); Inhalt
als senkrechte Liste grosser `ChannelRow`-Zeilen (eine Zeile = ein Fokus), Herz über die Taste →
am Zeilenende.

**Tastatur Web:** Tab: Suche → Filter → Ansicht → Liste (ein Tab-Halt, Pfeile innerhalb, wie
`VirtualList`) ; in der Zeile → erreicht Herz und Menü; Enter schaltet ein; Zurück stellt Filter und
Scrollstelle her (wie Radio-Test `web/e2e/radio.spec.ts`). **TV:** ↑/↓ Zeilen, → zum Herz, OK
einschalten, Zurück schliesst zuerst das Filtermenü.

**Zustände:** leer «Kein Sender passt zu den Filtern» + «Filter entfernen»; Sender ohne EPG zeigt in
der Jetzt-Spalte «Keine Programmdaten» (gedämpft, aber ≥ 8:1); gestörter Sender (Server meldet ihn
nicht verfügbar) bleibt sichtbar mit Abzeichen «Gestört» (`StatusDot` warning) und Text «Gerade nicht
erreichbar»; einschalten ist möglich (Player zeigt 4.12). Ein vom Administrator **deaktivierter** oder aus
der Quelle **verschwundener** Sender fehlt dagegen ganz (404); Favoriten, Nummer und Planungen bleiben
gespeichert und wirken wieder, wenn er zurückkommt (`03` DR-16).

**So gebaut (Stufe 3, 30. November 2026):** Ein Sender, dessen Ströme alle auf ein noch nicht bestätigtes Ziel im
Heimnetz zeigen, ist nicht «Gestört», sondern «Noch nicht freigegeben» (Schloss ohne Warnfarbe). Das ist eine
Auslegung der Bau-Session; alle Stellen stehen in Abschnitt 16.

### 3.3 LS-03 Meine Sender

**Zweck:** persönliche Favoriten in eigener Reihenfolge. Sie bestimmen die Reihenfolge auf LS-01 und
die Zapping-Liste «Meine Sender» im Player.

**Aufbau:** Kopf «Meine Sender · 5»; Knopf «Ordnen»; Liste der `ChannelRow` in Favoriten-Reihenfolge.
Im **Ordnen-Modus** bekommt jede Zeile «Nach oben», «Nach unten», «Entfernen» (Muster
`RankedChoiceList`/`RankSelect`, keine Ziehgeste nötig); Knopf «Fertig». Speichern sofort je Schritt
(wie `SetRadioFavoriteOrder`).

**Geräte:** Handy wie Web schmal; TV: Ordnen über OK auf einer Zeile → Zeile «hängt» am Fokus, ↑/↓
verschiebt, OK legt ab, Zurück bricht ab (Sprechtext «SRF 1, Platz 2 von 5»).

**Tastatur Web:** im Ordnen-Modus Alt+↑/Alt+↓ verschiebt die fokussierte Zeile zusätzlich zu den
Knöpfen; der Fokus bleibt auf der Zeile.

**Leer:** `EmptyState` «Noch keine Lieblingssender. Tippe in der Senderliste aufs Herz.» + «Zu den
Sendern».

### 3.4 LS-04 Programmzeitschrift

Siehe Abschnitt 4.1 bis 4.4 (eigener Abschnitt wegen Umfang).

### 3.5 LS-05 Programmsuche

**Zweck:** senderübergreifend Sendungen finden (LTV-005), auch der Einstieg «Nach Genre».

**Aufbau:** `SearchField` «Sendungen suchen» (Titel und Episodentitel; die Beschreibung durchsucht
Stufe 2 nicht, `09` 8.4, `08` W-26); Filter
`ChoiceChips` «Wann»: Jetzt · Heute · Morgen · Nächste 7 Tage (bis zum Vorschauzeitraum);
`FacetSelect` «Genre», «Gruppe» (inkl. Meine Sender). Treffer gruppiert nach Tag («Heute», «Morgen»,
«Mo 30.11.»), je Treffer eine `ProgramRow` (Variante von `ChannelRow`, 6.1): Zeit «20:15–21:45» ·
Senderlogo + Name · Titel · Episodentitel · Genre · Abzeichen · Aktionen «Aufnehmen» ● und «Erinnern»
(Symbolknöpfe mit Namen). Laufende Treffer zeigen Fortschritt und «Einschalten».

Beispiel: Suche «tatort» → Sonntag 29.11.: 20:05 SRF 1 «Tatort: Die Stille nach dem Sturm»
(Abzeichen «Serie geplant»), 20:15 Das Erste dieselbe Folge (Abzeichen «Schon geplant»); Mittwoch 2.12.: 22:20
SRF 1 «Tatort: Spur im Nebel» (Wiederholung, Abzeichen «Aufgenommen»).

**Handy:** Filter im `FilterSheet`; Zeile zweizeilig. **TV:** Suche mit TV-Tastatur und Spracheingabe
wie die bestehende Suche; Treffer als Liste; OK öffnet LS-06 als Seitenmenü.

**Tastatur:** Tab: Suche → Wann → Filter → Ergebnisliste (ein Tab-Halt, ↑/↓ zwischen Treffern, →
erreicht die Aktionsknöpfe der Zeile); Enter auf der Zeile = Details.

**Zustände:** leer vor der Eingabe «Gib einen Titel ein oder wähle ein Genre.»; keine Treffer «Keine
Sendung gefunden. Programmdaten reichen bis Fr 4.12.»; Sender ohne EPG fehlen und werden genannt:
`Notice` info «Für 2 Sender gibt es keine Programmdaten: TeleZüri, phoenix (teilweise).»

### 3.6 LS-06 Sendungsdetails

**Zweck:** alles über eine Sendung, alle Aktionen an einem Ort.

**Aufbau (Web Computer), Muster Detailseite (`features/catalog/DetailHeader.tsx`, `ui/RoundAction.tsx`,
`ui/FactList.tsx`):**

1. Kopf: Bild der Sendung (16:9) nur, wenn die Programmdaten eines liefern; sonst kein Platzhalterbild,
   sondern das Senderlogo auf ruhiger Fläche. Darüber Titel «Ein starkes Team», darunter Episodentitel
   «Tödliche Ernte», Zeile «ZDF · Heute, 20:15–21:45 · 90 Min.», `Chip`s für Genre («Krimi»), und
   Kennzeichen aus den Daten: «Untertitel», «Audiodeskription», «16:9», «Wiederholung» (nur wenn die
   Daten sie angeben).
2. Zustandszeile: läuft → `ProgressBar` und «Läuft · noch 64 Min.»; vorbei → «Vorbei. Slouchcat bietet
   keine verpassten Sendungen an.» (und, falls aufgenommen, Link «Deine Aufnahme ansehen»).
3. Rundknöpfe (`RoundAction`), je nach Lage:
   - **Einschalten** (nur wenn läuft).
   - **Aufnehmen** (● Symbol `record`) → LD-01; wenn geplant: «Aufnahme geplant» (gefüllt) → LD-01 im
     Ändern-Modus; wenn läuft: «Nimmt auf» → Menü «Aufnahme beenden», «Zur Aufnahme».
   - **Serie aufnehmen** (Symbol `recordSeries`) → LD-02; nur wenn die Sendung als Serie erkennbar ist
     (Serienkennung oder Episodenangabe in den Daten); sonst fehlt der Knopf, und LD-02 ist über
     LD-01 «Stattdessen jede Ausstrahlung dieses Titels aufnehmen» erreichbar.
   - **Erinnern** (Symbol `reminder`) → LD-05; nur bei künftigen Sendungen; gesetzt = «Erinnerung um
     20:10». Bei Sendern ohne Programmdaten gibt es weder Erinnerung noch Aufnahme aus dem EPG (`03` DR-09).
   - **Senderprogramm** → LS-15.
4. Beschreibung, voller Text.
5. `FactList` nur mit Angaben aus den Daten: Originaltitel, Jahr, Land, Regie, Mitwirkende, Folge
   («Staffel 6, Folge 3»). Fehlende Zeilen fehlen; nichts wird ergänzt.
6. Abschnitt «Weitere Termine» (nächste 7 Tage, gleiche Serie oder gleicher Titel): Zeilen wie LS-05.

**Handy:** Bild oben, Knöpfe als Reihe von Symbolknöpfen mit Beschriftung darunter; Handy-App
`SlouchcatCard` + `Buttons.kt`. **TV:** als **Seitenmenü von rechts** (`TvSideMenu`) über dem Raster
oder der Startseite: Titel, Zeit, Beschreibung (6 Zeilen, Rest mit «Mehr» als `TvDialog`), Knöpfe
senkrecht: Einschalten · Aufnehmen · Serie aufnehmen · Erinnern · Senderprogramm. Zurück schliesst das
Menü und gibt den Fokus an die Zelle zurück.

**Tastatur:** Tab-Reihenfolge Kopf-Links → Rundknöpfe (eine `Toolbar`, Pfeile innerhalb) →
Beschreibung «Mehr» → Weitere Termine.

**Zustände:** Sendung nicht mehr im Programm (Programmdaten geändert) = Seite «Nicht gefunden» mit
Text «Diese Sendung steht nicht mehr im Programm.» und Link «Zum Senderprogramm».

**So gebaut (Stufe 6):** «Serie aufnehmen» erscheint in allen drei Clients nur, wenn der Server
`actions.recordSeries` meldet (Recht «Aufnahmen», Programmdaten, Sendung nicht vorbei, eine Folgenangabe in den Daten;
Auslegung der Bau-Session Z-19). Hat das Profil schon eine Regel für die Sendung (`mine.ruleId`), heisst der Knopf
«Serie geplant» und öffnet LD-02 im Ändern-Modus. Der Link in LD-01 heisst mit `recordSeries` «Stattdessen die Serie
aufnehmen» (5.1), ohne «Stattdessen jede Ausstrahlung dieses Titels aufnehmen» (hier); beide öffnen LD-02 (Z-27). Am TV
steht der Eintrag im Seitenmenü, im Web zusätzlich im Kontextmenü einer Rasterzelle. Weitere Abweichungen in Abschnitt 17.

### 3.7 LS-07 Live-Player

Siehe Abschnitt 4.5 bis 4.10.

### 3.8 LS-08 Meine Aufnahmen

**Zweck:** die private Aufnahmebibliothek des Profils (LTV-009).

**Aufbau (Web Computer):**

1. Kopf «Meine Aufnahmen»; rechts Knöpfe «Geplant (5)» → LS-11 und «Neue Aufnahme» → LD-03.
2. Speicherleiste `StorageMeter` (gebaut): «Speicher des Kontos: 142 von 200 GB belegt» mit Teilen
   «Du 82 GB» · «Übrige Profile 60 GB» · «Frei 58 GB». Keine Namen anderer Profile, keine Titel.
   Bei ≥ 90 %: `Notice` warning «Der Speicher des Kontos ist fast voll. Neue Aufnahmen können
   abgelehnt werden.» **Über dem Kontingent** (eine laufende Aufnahme ist darüber hinausgewachsen und
   läuft zu Ende, entschieden am 28. November 2026, E-28-46 (a), `11` 8.1): Leiste voll, `Notice` danger
   «Der Speicher des Kontos ist voll (21 von 20 GB). Die laufende Aufnahme wurde fertig aufgenommen. Neue
   Aufnahmen werden abgelehnt, bis wieder Platz frei ist.»
3. Hauptprofil mit Profilen mit Altersgrenze, die Aufnahmen haben: `LinkCard` «Aufnahmen meiner Profile
   · Luca, Mia» → LS-14.
4. Filter `ToggleToolbar` mit Zahlen: Alle 5 · Läuft 1 · Fertig 3 · Unvollständig 1 · Fehlgeschlagen 2;
   Sortierung `SelectField`: Neueste zuerst · Älteste zuerst · Sender · Titel · Grösse · Läuft bald ab.
5. Abschnitt **«Läuft»** (immer oben, wenn vorhanden): `ProgramCard` Variante Aufnahme mit pulsierendem
   ● (bei `prefers-reduced-motion` ohne Puls), «Nimmt auf seit 20:12 · bis 21:55», bisherige Grösse.
6. Raster `ProgramCard` Variante Aufnahme: Bild oder Senderlogo, Titel, «Das Erste · So 22.11. · 1 Std.
   42 Min.», Fortschritt (Wiedergabe), Abzeichen (Serie, Unvollständig, Neu = nie angesehen), Zeile
   Aufbewahrung «Wird am 27.12. gelöscht» oder «Behalten, bis du löschst» oder «Behalte die letzten
   10 Folgen». **Serien** sind als Stapel zusammengefasst («Tatort · 6 Folgen», `CollectionCard`-Art),
   Klick öffnet die Folgenliste (LS-08 mit `?series=`).
7. Abschnitt **«Fehlgeschlagen und nicht aufgenommen»** als Aufklapper (zu; Kopf «2 Aufnahmen»): Zeilen
   mit Titel, Sender, Zeit, **Grund in Klartext** nach den Gründen aus `11` 3.6 (Kontingent voll, Server
   ausgelastet, Sender nicht verfügbar, Quelle nicht erreichbar, Speicher voll oder fehlt, Server lief nicht),
   Knopf «Entfernen». Abgebrochene Aufnahmen mit Daten («abgebrochen, Recht entzogen», «unvollständig,
   Sender deaktiviert») bleiben abspielbar und stehen im Raster mit Abzeichen.

**Mehrfachauswahl:** Knopf «Auswählen» → Kartenecken mit Kontrollkästchen, Leiste «2 ausgewählt ·
10,0 GB · Löschen» → LD-06.

**Handy:** Liste statt Raster (`MediaListRow`), Speicherleiste als eine Zeile mit Balken. **TV:**
Reihen «Läuft», «Neu», «Serien», «Alle», «Fehlgeschlagen»; OK = LS-09.

**Tastatur:** Tab: Kopf-Knöpfe → Filter (`ToggleToolbar`, Pfeile) → Sortierung → Raster (ein Tab-Halt,
Pfeile 2D) → Aufklapper.

**Leer:** «Noch keine Aufnahmen. Plane Aufnahmen in der Programmzeitschrift oder starte eine im
Player.» + «Zum Programm». Gefiltert leer: «Keine Aufnahmen mit diesem Zustand.»

### 3.9 LS-09 Aufnahme-Detail

**Aufbau:** Kopf wie LS-06 (Bild/Logo, Titel, Sender, Datum, Dauer «1 Std. 42 Min., davon Vorlauf 2
Min. und Nachlauf 10 Min.», Grösse «5,8 GB»). Rundknöpfe: **Abspielen** / **Weiter ab 35:12** /
**Von vorne** (`ResumeChoice`-Muster) · **Aufbewahrung** → LD-11 · **Löschen** → LD-06 · bei laufender
Aufnahme **Aufnahme beenden**. Abschnitt **Zustand**:

- fertig: «Vollständig aufgenommen.»
- unvollständig: `Notice` warning «Unvollständig: 2 Lücken, zusammen 6 Minuten. Der Sender war von
  19:41 bis 19:44 und von 19:58 bis 20:01 nicht erreichbar.» und eine Zeitleiste der Aufnahme mit
  schraffierten Lücken (`LiveSeekBar` Variante Aufnahme, 6.5).
- Quelle gewechselt: Info «Um 19:44 auf eine Ersatzquelle gewechselt.» (keine Quellenadresse).
- Spuren: «Ton: Deutsch, Deutsch (Audiodeskription) · Untertitel: Deutsch (Videotext)» (alle
  empfangenen Spuren bleiben erhalten, LTV-020).
- Spuren ausserhalb des Hauptstroms (entschieden am 28. November 2026, E-28-44 (a), bedingt (b); `11` 5.1):
  Liefert die Quelle Untertitel oder eine Tonspur als eigene Liste neben dem Hauptstrom, nimmt Slouchcat sie
  in Stufe 5 nicht auf und sagt es: Info «Nicht aufgenommen: Untertitel Englisch (eigene Spur der Quelle).»
  Das ist ein Abstrich an LTV-020 auf Marcos Wort, bis die Begleitdatei (b) gebaut ist; (b) kommt, sobald
  V-1 solche Spuren bei Marcos Quellen zeigt.

Abschnitt **Herkunft**: «Aus der Serienaufnahme ‹Tatort›» (Link LS-11 Reiter Serien) oder «Einzeln
geplant am 20.11.» oder «Sofortaufnahme».

**Fehlgeschlagen:** statt Abspielen der Grund und «Entfernen». Ein Teilstück, das abspielbar ist, gilt
als «unvollständig», nicht als «fehlgeschlagen».

### 3.10 LS-10 Aufnahme-Player

Bestehender Videoplayer (`features/player/PlayerPage.tsx`, `ui/PlayerChrome.tsx`; Handy-App
`player/PlayerScreen.kt`; TV `player/PlayerScreen.kt`) mit der Aufnahme als Titel:

- Zeitleiste über die ganze Aufnahme, **Lücken schraffiert** (`state.track` mit Muster `live.gap`),
  Vorlauf und Nachlauf heller abgesetzt; Start standardmässig beim Beginn der Sendung (nach dem Vorlauf),
  `ResumeChoice` «Weiter ab 35:12 / Von vorne / Ab Aufnahmebeginn (mit Vorlauf)».
- Tasten wie heute: ←/→ ±10 s, **0–9 springen in Prozent** (hier sinnvoll, die Dauer ist bekannt),
  Ton/Untertitel/Qualität wie heute; keine Folgen- und Kapitelknöpfe (ausgegraut bleiben die
  Kapitelknöpfe nach Konzept 23 «Keine Kapitel»).
- **Laufende Aufnahme:** Zeitleiste wächst; rechts «Aufnahme läuft» mit Knopf «Zum aktuellen Stand»
  (Muster «Zurück zu Live», 4.6). Kein Timeshift-Recht nötig: es ist die eigene Aufnahme.
- Wiedergabefortschritt gehört dem Profil, dem die Aufnahme gehört. Spielt das Hauptprofil eine Aufnahme
  eines Profils mit Altersgrenze ab (LS-14), wird **kein** Fortschritt gespeichert, weder beim Profil noch
  beim Hauptprofil (`03` DR-21, `11` 6.3); der Player startet dann ohne `ResumeChoice` am Beginn der
  Sendung. Das Abspielen setzt «Live-TV» beim Hauptprofil selbst voraus (`03` DR-03).
- Die Wiedergabe einer Aufnahme ist ein Strom und zählt zu Stream-, Bandbreiten- und Auflösungsgrenze und
  zur Schauzeit (`03` DR-12); die Fehlerbilder der Grenzen sind dieselben wie in 4.12.

### 3.11 LS-11 Geplante Aufnahmen

**Aufbau:** Kopf «Geplant» mit «Neue Aufnahme» → LD-03; `Notice` warning, wenn Warnungen vorliegen
(«3 Termine mit Warnungen» → LS-12). Reiter (`Tabs`, `?tab=`):

**Reiter «Termine»** (Standard): alle kommenden konkreten Aufnahmen, egal ob einzeln, aus Serie oder
wiederkehrend, gruppiert nach Tag. Je Zeile (`DataTable` mit aufklappbaren Zeilen, gebaut):
Zeit «23:30–00:55» und darunter «Vorlauf 2 · Nachlauf 10 Min.» · Senderlogo + Name · Titel · Art
(`Chip`: Einzeln / Serie / Wiederkehrend / Manuell) · Zustand (`StatusDot` + Text: «Geplant»,
«Startet in 4 Min.», «Nimmt auf», «Warnung: Überschneidung», «Warnung: Sender weg», «Wird nicht
aufgenommen: Kontingent») · Aktionen «Ändern» (LD-01 bzw. LD-03) und «Abbrechen» (LD-06). Aufgeklappt:
Aufbewahrung, voraussichtliche Grösse, Herkunft, letzte Anpassung an das EPG («Zeit angepasst: neu
20:20 statt 20:15»).

**Reiter «Serien»:** Regeln als Zeilen: «Tatort · alle Sender · behalte 10 · 1 Termin geplant · 6
Aufnahmen»; mit Filtern der Regel zusätzlich «So · 20:00–22:30 · nur Erstausstrahlungen» (LD-02; E-28-53 (B));
ohne zuverlässige Folgenkennung zusätzlich der Satz «Folgen nicht erkennbar, Wiederholungen
werden mit aufgenommen» (entschieden am 28. November 2026, E-28-52 (a), `03` F-8; `11` 2.4). Aktionen «Ändern»
(LD-02), «Beenden» (LD-06).
Aufgeklappt: die nächsten Termine (höchstens 50 je Regel, sonst «weitere Termine folgen»), übersprungene
Ausstrahlungen mit Grund («übersprungen: Folge schon aufgenommen (S2 F5)», «gleiche Sendung auf einem anderen
Sender schon geplant», «vom Profil ausgelassen»), Knopf «Gedächtnis leeren» (`11` 2.4).

**Reiter «Wiederkehrend»:** «Tagesschau · SRF 1 · Mo–Fr ab 19:30, 25 Min. · behalte 5 · nächster Termin Mo
30.11.» (Termine 14 Tage im Voraus, `11` 2.1); manuelle Einmal-Aufnahmen stehen unter «Termine» mit Art
«Manuell». Aktionen wie oben.

**Handy:** Zeilen als Karten; Reiter als Chips. **TV:** Liste, OK öffnet ein Seitenmenü «Ändern /
Abbrechen / Zur Sendung».

**Tastatur:** Reiter (Pfeile) → Tabelle (Zeile = Fokus, ↑/↓, Enter klappt auf, → erreicht Aktionen).

**Leer:** Termine «Keine Aufnahmen geplant.» + «Zum Programm»; Serien «Keine Serienaufnahmen. Öffne
eine Sendung und wähle ‹Serie aufnehmen›.»; Wiederkehrend «Keine wiederkehrenden Aufnahmen.» + «Neue
Aufnahme».

### 3.12 LS-12 Konflikte und Warnungen

**Zweck:** alles an einem Ort, was einer geplanten Aufnahme im Weg steht. Es gibt **keine Tuner und
kein Anbieterlimit** in Slouchcat (LTV-017); darum gibt es keinen «Konflikt um einen Empfänger». Was
bleibt, sind Warnungen mit Folgen, die das Profil verstehen soll.

**Aufbau:** Liste von Karten (`Notice`-Stil, Rahmen nach Schwere), je Karte: Art, betroffene Termine,
Folge in Klartext, Aktionen. Die Konflikte sind die aus `11` 4.1 (K-1 bis K-6, `03` DR-11); dazu kommen
Hinweise, die keine Konflikte sind. Arten:

| Art | `11` | Schwere | Text (Beispiel) | Aktionen |
|---|---|---|---|---|
| **Kontingent** | K-1 | warning; danger, wenn schon jetzt voll | «Dein Kontingent reicht voraussichtlich nicht (noch 3,1 GB frei, gebraucht 6,4 GB). Ist beim Start nicht genug frei, wird die Aufnahme nicht gemacht und gemeldet.» | «Aufnahmen aufräumen» (LS-08 nach Grösse), «Trotzdem behalten» (Warnung bleibt sichtbar) |
| **Speicher des Servers** | K-2 | warning | «Auf dem Server wird der Speicher für Aufnahmen knapp. Aufnahmen können eine Lücke bekommen. Der Server-Admin ist informiert.» | keine (nur Information) |
| **Server ausgelastet** | K-3 | warning | «Zu dieser Zeit sind auf dem Server schon viele Aufnahmen geplant. Reicht der Platz nicht, wird diese Aufnahme nicht gemacht.» Gilt auch, wenn die vom Administrator eingestellte Höchstzahl gleichzeitiger Aufnahmen erreicht wäre (ab Werk keine Grenze; entschieden am 28. November 2026, E-28-49 (B), `03` LTV-008.27). Ungeschaute Dauersender zählen nicht als Hindernis, weil sie weichen (E-28-30 (a)) | keine |
| **Sender nicht verfügbar** | K-4 | danger | «TV24 ist nicht mehr im Angebot. 1 Aufnahme kann nicht starten.» | «Anderen Sender wählen» (LD-03), «Abbrechen» |
| **Nicht mehr im Programm** | K-5 | warning | «‹Arena› steht nicht mehr im Programm von SRF 1 (Fr 4.12.). Die Aufnahme läuft trotzdem zur alten Zeit.» | «Behalten», «Löschen» |
| **Nicht eindeutig** | (`11` 2.3) | warning | «Das Programm hat sich geändert, und ‹Arena› ist nicht eindeutig wiederzufinden. Die Aufnahme läuft zur alten Zeit.» | Auswahl der Kandidaten |
| **Recht fehlt** | K-6 | – | erscheint nicht: ohne Recht fehlt die Seite; Planungen ruhen (E-28-41 (a), `03` F-7) | – |
| Überschneidung | Hinweis | info | «‹Der Marsianer› (bis 00:35) und ‹das aktuelle sportstudio› (ab 23:28) überschneiden sich. Beide werden aufgenommen.» | keine |
| Doppelt geplant | Hinweis | info | «‹Tatort: Die Stille nach dem Sturm› ist schon über die Serienaufnahme geplant (So 20:05, SRF 1).» | «Einzelaufnahme entfernen» |
| Zeit geändert | Hinweis | info | «Neue Zeit nach Programmänderung: 20:20–21:50 statt 20:15–21:45. Angepasst.» | «OK» (blendet aus) |
| Sommer-/Winterzeit | Hinweis | info | «Am 28.3.2027 gibt es 02:30 nicht. Die Aufnahme beginnt um 03:00.» | «OK» |

Zwei Aufnahmen zur selben Zeit sind **kein** Konflikt (`03` DR-11); Aufnahmeprozesse zählen nicht zu den
Stream-Grenzen des Kontos (`03` DR-12). Wann was erscheint (beim Anlegen, nach Änderungen, nach jedem
EPG-Import, täglich, 10 Minuten vor Beginn; Meldung in der Glocke, wenn ein Termin neu in einen Konflikt
gerät), legt `11` 4.3 fest.

**Abzeichen** dafür überall: im Raster (Zelle), auf LS-11 (Zustand), auf LS-01 (Hinweisband).

**Leer:** «Alles in Ordnung. Keine geplante Aufnahme hat eine Warnung.»

### 3.13 LS-13 Erinnerungen

**Aufbau:** Liste nach Tag: Zeit · Sender · Titel · «Erinnert 5 Min. vorher» · Knöpfe «Ändern» (LD-05),
«Entfernen». Vergangene Erinnerungen verschwinden nach Sendungsbeginn.

**Erinnern im Moment selbst:**

- Web und Handy-App offen: `toast`-artiges Band oben (bleibt bis Klick, `role=status`): «Tatort beginnt
  in 5 Min. auf SRF 1» [Einschalten] [Schliessen]; dazu Eintrag in der Glocke (LS-23).
- App zu: über die Kanäle des Kontos (E-28-22 (a), `03` F-3) («Tatort beginnt um 20:05 auf SRF 1»; bei Profilen mit PIN nur
  «Eine Sendung beginnt gleich», `03` DR-05), Antippen öffnet LS-07. Pünktlichkeit über Push ist zu messen
  (`09` M-8).
- Ist der Sender deaktiviert oder das Recht entzogen, kommt keine Erinnerung (`03` DR-08).
- TV: `TvToastHost` unten rechts mit «OK: einschalten», 15 s sichtbar; läuft ein Player, erscheint
  der Hinweis über dem Bild und OK schaltet um (mit LD-10, falls zeitversetzt).
- Verschiebt das EPG die Sendung, folgt die Erinnerung (Zeile zeigt «Zeit geändert»). Entfällt die
  Sendung, verschwindet die Erinnerung mit Eintrag in der Glocke «Erinnerung entfällt: … steht nicht
  mehr im Programm».

**Leer:** «Keine Erinnerungen. Öffne eine Sendung und wähle ‹Erinnern›.»

### 3.14 LS-14 Aufnahmen meiner Profile (nur Hauptprofil)

**Regel (Marco, 28.11.2026):** Das Hauptprofil darf die Aufnahmen der Profile **mit Altersgrenze**
sehen, abspielen und löschen. Profile ohne Altersgrenze erscheinen hier nie.

**Aufbau:** Kopf «Aufnahmen meiner Profile» und Satz «Hier siehst du die Aufnahmen der Profile mit
Altersgrenze. Aufnahmen von Profilen ohne Altersgrenze bleiben privat.» Je Profil ein Aufklapper (zu),
Kopfzeile mit Avatar und Zusammenfassung «Mia · 4 Aufnahmen · 3,3 GB · 2 geplant». Aufgeklappt: Liste
wie LS-08 (Karten oder Zeilen) mit Abspielen und Löschen, ohne Fortschritt und ohne «Weiter ab»
(`03` DR-21). Darunter, entschieden am 28. November 2026 (E-28-43 (B), F-4; `03` LTV-009.13), die **geplanten
Termine und Regeln** des Profils, **nur lesend**: Titel, Sender, Zeit und Art (Einzeln, Serie,
Wiederkehrend, Manuell) wie auf LS-11, aber ohne «Ändern», «Abbrechen» und «Beenden»; dazu der Satz «Planungen
ändert nur Mia selbst.» Löschen geht auch, wenn das Recht «Aufnahmen» des Profils oder des
Kontos aus ist, damit Platz frei wird; Abspielen setzt «Live-TV» beim Hauptprofil voraus (`03` DR-03).

**Ohne eigenes Live-TV-Recht** des Hauptprofils (zum Beispiel, weil das Konto kein Live-TV mehr hat): Ausnahme
A-12 (entschieden am 28. November 2026, E-28-42 (a); `12` 1.1, `03` DR-03). Der Live-TV-Bereich fehlt, aber
LS-14 bleibt über die Profilverwaltung erreichbar, nur mit **Liste, Belegung und Löschen**; «Abspielen» fehlt,
mit dem Satz «Zum Abspielen braucht dein Profil selbst Live-TV.» Geplante Termine und Regeln erscheinen dann
nicht (`11` 7). So kann das Hauptprofil Speicher freigeben. Verworfen ist (b) «ohne Recht auch für das
Hauptprofil alles unsichtbar».

**Erreichbar** aus der Profilverwaltung (LS-21, Link «Aufnahmen meiner Profile», Ort nach `03` DR-02),
aus LS-08 (Karte) und über die Reiterleiste «Aufnahmen › Profile»; die Aufnahmen stehen nie vermischt mit
den eigenen. Fehlt ganz, wenn das Konto keine Profile mit Altersgrenze hat, die Aufnahmen oder Planungen
haben. Welche Aufnahmen als «Profil mit Altersgrenze» gelten, wenn die Grenze später gesetzt oder entfernt
wird, ist entschieden am 28. November 2026 (E-28-07, `04` F-10): Teil A (b), die Aufnahme entstand mit
Altersgrenze **und** das Profil hat heute noch eine; Teil B (a), es zählt die wirksame Grenze aus Profil und
Konto (`11` 7).

**Löschen** durch das Hauptprofil: LD-06 mit Satz «Mia sieht die Aufnahme danach nicht mehr.» Das
betroffene Profil bekommt einen Eintrag in seiner Glocke «Das Hauptprofil hat ‹Checker Tobi› gelöscht.»
(entschieden am 28. November 2026, E-28-43 (B), F-4; `03` LTV-009.14; LS-23; der Text nennt «das Hauptprofil», keinen
Namen, achter Nachtrag zu Frage 37).

**Leer:** «Die Profile Luca und Mia haben keine Aufnahmen.»

### 3.15 LS-15 Senderprogramm

**Zweck:** Tagesprogramm eines Senders als Liste; Ersatz für das Raster am Handy, Weg für «Zeit
aufnehmen» bei Sendern ohne EPG.

**Aufbau:** Kopf mit Logo, Nummer, Name, Knopf «Einschalten», Herz; Tagesleiste `ChoiceChips` (Heute,
Morgen, Mo 30.11. …); Liste `ProgramRow` von 00:00 bis Tagesende, die laufende Sendung markiert und
beim Öffnen in Sicht gescrollt; vergangene Zeilen mit «vorbei»-Kennzeichen (Hintergrund
`live.cell.past`, Text bleibt ≥ 8:1). Lücken als eigene Zeile «20:00–24:00 · Keine Programmdaten».

**Ohne EPG** (TeleZüri): «Für diesen Sender gibt es keine Programmdaten.» + Knöpfe «Einschalten» und
«Zeit aufnehmen» (LD-03 mit Sender vorbelegt). Auch jede **künftige Lücke** ohne Programmdaten bei einem
Sender mit EPG (KiKA ab 21:00) trägt «Zeit aufnehmen» mit der Lücke als vorbelegter Zeit (nachgezogen
aus dem Mockup, `19` 6).

---

## 4. Programmzeitschrift und Live-Player im Detail

### 4.1 LS-04 Programmzeitschrift: Raster (Web Computer und Tablet)

```
┌ Live-TV · Reiter ───────────────────────────────────────────────────────────────────────────┐
│ [Heute] [Morgen] [Mo 30.11.] [Di 1.12.] …   [Jetzt]  Uhrzeit [Hauptabend 20:15 ▾]            │
│ Gruppe [Alle Sender ▾]   [Im Programm suchen]                                                │
├──────────────┬──────────────────────────┬────────────────────────┬───────────────────────────┤
│              │ 20:00        20:30   ▼20:41  21:00        21:30        22:00                    │
├──────────────┼────────┬─────────────────┼─────────────────────────┬─────────────────────────┤
│ 1  SRF 1     │Tagessch│ Happy Day ━━━━━━┃━━━━━━━━━━━━━━━━━━━━━━━━━│Tagesschau Nacht         │
│ 2  SRF zwei  │ Eishockey: ZSC Lions – HC┃Davos ● nimmt auf        │Sport aktuell ⏰          │
│ 10 Das Erste │Tagess│Klein gegen Gross ━━┃━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━│
│ 17 phoenix   │░░░░░░░░ Keine Programmdaten ░┃░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░│
│ 18 KiKA      │Checker │Die Sendung mit ┃der Maus │░░░░ Keine Programmdaten ░░░░░░░░░░░░░░░░│
│ 7  TeleZüri  │░░░░░░░░░░ Keine Programmdaten · Sender läuft trotzdem ░░░░░░░░░░░░░░░░░░░░░░░░░░│
└──────────────┴──────────────────────────┴───────────────────────────────────────────────────┘
```

**Aufbau:**

1. **Werkzeugleiste** (klebt oben):
   - Tagesleiste `ChoiceChips`: «Heute», «Morgen», dann Wochentag und Datum bis zum Ende des
     Vorschauzeitraums (Verwaltung, Standard 7 Tage). Vergangene Tage gibt es nicht.
   - Knopf **«Jetzt»**: springt auf heute, Zeitachse so, dass die Jetzt-Linie bei einem Viertel der
     Breite steht, Fokus auf die laufende Sendung des obersten sichtbaren Senders.
   - **Uhrzeit-Sprung** `SelectField`: Morgen 06:00 · Mittag 12:00 · Vorabend 18:00 · Hauptabend 20:15 ·
     Spätabend 22:00 · Nacht 00:00 · «Andere Uhrzeit …» (LD-08).
   - **Gruppe** `FacetSelect`: Alle Sender · Meine Sender · Gruppen.
   - Link «Im Programm suchen» → LS-05.
2. **Zeitachse** (klebt oben unter der Werkzeugleiste): Beschriftung jede halbe Stunde, feine Striche
   jede Viertelstunde; die aktuelle Zeit als Marke «20:41» in Farbe `live.now-line`.
3. **Senderspalte** (klebt links, 200 px; Tablet 96 px nur Nummer und Logo): Nummer, Logo, Name; Klick
   = einschalten; Herz nicht hier.
4. **Zellen:** Breite proportional zur Dauer, Vorschlag 6 px je Minute (30 Min. = 180 px), Mindestbreite
   24 px; Höhe 64 px. Inhalt: Titel (abgeschnitten mit …), darunter Beginnzeit «20:10» und Kennzeichen.
   Keine Sendungsbilder in den Zellen (entschieden am 28. November 2026, E-28-27 (A), F-11).
   Sehr schmale Zellen zeigen nur das Kennzeichen und den Titel im Tooltip bzw. Fokus-Vorschau.
5. **Jetzt-Linie:** senkrecht über alle Zeilen, 2 px `live.now-line`, wandert jede Minute. Sie ist
   Schmuck; die Information «läuft» trägt zusätzlich die Zelle selbst.
6. **Fokus-Vorschau** (nur Computer, unter der Werkzeugleiste, einklappbar, standardmässig zu mit
   Zusammenfassung «Ein starkes Team · ZDF · 20:15–21:45»): die fokussierte Sendung mit zwei Zeilen
   Beschreibung und Knöpfen Einschalten / Aufnehmen / Erinnern. Aufgeklappt bleibt sie offen, bis man
   sie schliesst.

**Kennzeichen in Zellen** (Bauteil `RecordingBadge`, 6.8; immer Symbol **und** Text oder Name für
Bildschirmleser):

| Zustand | Darstellung |
|---|---|
| läuft | Hintergrund `live.cell.current`, Fortschrittslinie unten in der Zelle |
| vorbei | Hintergrund `live.cell.past`, Text unverändert hell (≥ 8:1), kein Ausgrauen der Schrift |
| Aufnahme geplant | ● hohl in `live.record` |
| nimmt auf | ● gefüllt in `live.record` |
| Serie geplant | ●● in `live.record` |
| Erinnerung | Symbol `reminder` |
| Warnung | ⚠ in `state.warning` |
| keine Programmdaten | Schraffur `live.cell.gap` (Streifen, Kontrast der Streifen zum Grund ≥ 3:1) mit Text «Keine Programmdaten»; ganze Zeile ohne Daten zusätzlich «Sender läuft trotzdem» (**so gebaut, Stufe 3:** bei einem Sender «Noch nicht freigegeben» entfällt «Sender läuft trotzdem», weil er nicht läuft; «Keine Programmdaten» bleibt; Abschnitt 16) |

**Virtuelles Scrollen bei 10'000 Sendern:** Zeilen sind virtuell (wie `VirtualList`): gezeichnet werden
nur sichtbare Zeilen plus ein Rand von etwa einer Bildschirmhöhe. Zeitlich lädt der Client die
Programmdaten fensterweise (z. B. je 6 Stunden für die sichtbaren Sender plus Rand); noch nicht geladene
Zellen zeigen `Skeleton`-Balken in Endmass, nie leere Fläche, die man mit «keine Daten» verwechseln
könnte. Die Bildlaufleiste zeigt die volle Senderzahl. Die Zeitachse reicht von heute 00:00 bis zum Ende
des Vorschauzeitraums; links davon steht nichts (kein Archiv). Die Abfrageform (Fenster × Sender) legt
`08-api.md` fest; hier nur das Verhalten.

**Handlungen:** Klick auf eine Zelle öffnet die Details (Web: LS-06 als Seite; Rückweg stellt Tag,
Zeit, Scrollstelle und Fokus her). Kontextmenü (Rechtsklick, Shift+F10, Kontextmenütaste): Einschalten
(wenn läuft) · Details · Aufnehmen · Serie aufnehmen · Erinnern bzw. entfernen.

**Tastatur Web** (Raster ist **ein** Tab-Halt mit wanderndem Fokus, `roving tabindex`):

| Taste | Wirkung |
|---|---|
| ←/→ | vorige/nächste Sendung derselben Zeile; Raster scrollt mit |
| ↑/↓ | Zeile darüber/darunter, Sendung, die den **Fokus-Zeitpunkt** abdeckt (der Zeitpunkt bleibt beim senkrechten Wandern gleich, auch über schmale Zellen) |
| Bild↑/Bild↓ | eine Seite Zeilen |
| Pos1 | Jetzt (wie Knopf) |
| Ende | letzte Sendung des Tages in der Zeile |
| Strg+←/Strg+→ | 2 Stunden zurück/vor |
| Alt+Bild↑/Alt+Bild↓ | Tag zurück/vor |
| Enter | Details |
| Leertaste | Einschalten, wenn die Sendung läuft; sonst Details |
| R | Aufnehmen (LD-01), nur mit Recht |
| E | Erinnern (LD-05) |
| Esc | Fokus zurück in die Werkzeugleiste |
| Tab | verlässt das Raster (keine Falle) |

Name für Bildschirmleser je Zelle: «ZDF, Ein starkes Team, 20:15 bis 21:45, läuft, Aufnahme geplant».
Spaltenköpfe sind nicht `grid`-Zellen im Sinn von ARIA, das Raster ist `role="grid"` mit Zeilen je
Sender (Empfehlung; Storybook-Fokustest).

**Tablet:** Wischen in beide Richtungen; Tippen = Details als Blatt von unten (`FilterSheet`-Art) mit den
Knöpfen; Senderspalte schmal.

### 4.2 LS-04 am Handy: «Jetzt und danach»

Ein Raster Sender × Zeit ist auf 360–412 px Breite kaum lesbar. Darum zeigt das Handy (Web unter
768 px und Handy-App bis 700 dp) eine **Liste je Sender**:

```
[Heute] [Morgen] [Mo 30.11.] …        [Jetzt ▾]   [Gruppe ▾]
──────────────────────────────────────────────────────────
 1 SRF 1        Happy Day                  20:10–22:00
                ━━━━━━━━━━━━━━━━━━━━━━━━━━━──────────────
                danach 22:00 Tagesschau Nacht
──────────────────────────────────────────────────────────
 2 SRF zwei     Eishockey: ZSC Lions – HC Davos  ● nimmt auf
                ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━──────
                danach 21:45 Sport aktuell  ⏰
──────────────────────────────────────────────────────────
17 phoenix      Keine Programmdaten
──────────────────────────────────────────────────────────
```

- Zeitwahl «Jetzt ▾» (`SelectField`): Jetzt · 20:15 · 22:00 · Andere Uhrzeit. Bei einer gewählten Zeit
  zeigt die Liste «Um 20:15» die Sendung zu dieser Zeit und «danach».
- Tippen auf die Sendungszeile = Details (LS-06); Tippen auf Logo und Name = einschalten; langes Drücken
  = Blatt mit Einschalten / Aufnehmen / Erinnern / Senderprogramm.
- «Ganzes Tagesprogramm» des Senders über das Blatt → LS-15.
- Querformat am Handy: weiterhin Liste (das Raster gibt es erst ab Tablet-Breite).
- Handy-App: `MediaListRow`-Muster mit Fortschritt (`ProgressBar` thin), `SlouchcatSheet`.
- Tablet in der Handy-App (ab 700 dp): Raster wie 4.1, Bedienung mit Touch.

### 4.3 LS-04 am TV

```
┌───────────────────────────────────────────────────────────────────────────────┐
│ Vorschau: Ein starkes Team · «Tödliche Ernte»                         20:41  │
│ ZDF · 20:15–21:45 · Krimi · läuft, noch 64 Min.                               │
│ Zwei Zeilen Beschreibung …                                                    │
├──────────┬─────────────────┬───────────────────────────┬──────────────────────┤
│ Heute ▾  │ Hauptabend ▾    │ Alle Sender ▾                                    │
├──────────┼───────────20:30─┼──────▼──21:00──────────────┼─────────21:30───────┤
│ 1 SRF 1  │ Happy Day  ━━━━━┃━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━ │
│ 2 SRF 2  │ Eishockey ●     ┃                          │ Sport aktuell ⏰       │
│ 10 Erste │ Klein gegen Gross ┃                                                │
│ 11 ZDF   │[Ein starkes Team ┃ ●                       ]│ heute-journal         │  ← Fokus
│ 12 3sat  │ Kabarett aus der Schweiz ┃                   │ Kulturzeit extra       │
│ …        │                                                                    │
└──────────┴────────────────────────────────────────────────────────────────────┘
```

- Oben ein Drittel **Vorschau** der fokussierten Zelle (Text; Sendungsbild als ruhiger Hintergrund nur,
  wenn vorhanden). **Kein laufendes Bild** des Senders (kein Bild-im-Bild).
- Darunter eine Zeile mit drei Auswahlknöpfen (Tag, Uhrzeit, Gruppe) als Seitenmenüs von rechts.
- Raster: 7 Zeilen sichtbar, 2½ Stunden Breite. Fokus springt **von Sendung zu Sendung**.
- **Seitenweise blättern:** ↓ in der untersten sichtbaren Zeile schiebt um eine Zeile (der Fokus bleibt
  auf Zeile 6, damit man sieht, was kommt); Kanal +/− (falls vorhanden) = eine Seite (7 Zeilen);
  Vorspulen/Zurückspulen-Taste = 2 Stunden vor/zurück; → am rechten Rand schiebt um 30 Minuten. Weil viele
  Fernbedienungen keine Spultasten haben, stehen in der Auswahlzeile zusätzlich zwei Knöpfe «− 2 Std.» und
  «+ 2 Std.» (nachgezogen aus dem Mockup, `19` 6).
- OK = Sendungsdetails als Seitenmenü (LS-06 TV); auf der Senderspalte = einschalten.
- Taste Wiedergabe/Pause auf einer laufenden Sendung = einschalten (Abkürzung).
- Zurück: schliesst Seitenmenü → verlässt Raster zur Reiterleiste → verlässt Seite.
- Taste GUIDE: öffnet LS-04 von überall (auch aus dem Player, dort als Überlagerung, 4.9).
- `focusKey`: Rückkehr aus den Details landet auf derselben Zelle.

### 4.4 Gemeinsame Regeln der Programmzeitschrift

- Zeiten in der Ortszeit des Geräts, Wechsel Sommer-/Winterzeit ohne Lücke in der Achse: In der Nacht
  der Umstellung zeigt die Achse die Stunde 02:00 doppelt (Herbst) bzw. springt von 01:59 auf 03:00
  (Frühling), mit Hinweis in der Zeitachse «Zeitumstellung».
- Fehlerhafte Zeiten aus den Daten (Überlappung zweier Sendungen) zeigt das Raster so, wie der Server
  sie liefert (der Server bereinigt, `09-epg.md`); der Client erfindet nichts.
- Ein EPG-Ausfall stoppt das Fernsehen nicht: `Notice` info über dem Raster «Die Programmdaten
  konnten nicht aktualisiert werden. Angezeigt wird der Stand von heute 06:00.»
- Das Raster zeigt keine Altersangaben und filtert nichts (LTV-015; entschieden am 28. November 2026,
  E-28-28 (A), F-8: Altersangaben der Programmdaten erscheinen nirgends).

### 4.5 LS-07 Live-Player: Aufbau je Client

**Web Computer (Leiste unten, wie `PlayerChrome` Layout `desktop`):**

```
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ ← Zurück    SRF zwei · Eishockey: ZSC Lions – HC Davos                ● Nimmt auf      │
│                                                                                       │
│                                    [ Bild ]                                           │
│                                                                                       │
│ ┌ Info (bei Umschalten und Taste I, 5 s) ─────────────┐                                │
│ │ 2  SRF zwei                                          │                               │
│ │ Jetzt 19:00–21:45  Eishockey: ZSC Lions – HC Davos   │                               │
│ │ ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━──────────    │                               │
│ │ Danach 21:45  Sport aktuell                          │                               │
│ └──────────────────────────────────────────────────────┘                               │
│ seit 20:03 ░░━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━●━━━━━━━━━━┤ Live  (LiveSeekBar)│
│ [◂ Sender] [−10] [❚❚] [+10] [Sender ▸] │ [● LIVE]  20:41     [● Aufnehmen] [≡ Sender]   │
│                                         [▦ Programm] [Ton] [Untertitel] [⚙] [⛶]        │
└──────────────────────────────────────────────────────────────────────────────────────┘
```

Reihenfolge der Leiste (eine `Toolbar`, Pfeiltasten innerhalb): **Vorheriger Sender** · −10 s ·
Wiedergabe/Pause · +10 s · **Nächster Sender** | **Live-Anzeige** · Uhrzeit der Position | Lautstärke
(`VolumeControl`) · **Aufnehmen** · **Senderliste** · **Programm** · Ton · Untertitel · Einstellungen
(Qualität, Info) · Vollbild. Die Sender-Knöpfe stehen dort, wo im Videoplayer «Vorherige/Nächste Folge»
stehen (Konzept 23, 3.1), mit Vorschaukarte beim Fokus: «Nächster Sender: 3 SRF info · Tagesschau».
Menüs öffnen über ihrem Knopf ohne X (Konzept 23, 4.1).

**Web Tablet:** wie Computer, Leiste zweizeilig ab 768 px nach bestehender Regel. Die Bedienleiste
blendet wie im Videoplayer nach 4 s aus.

**Web Handy und Handy-App hochkant:** Bild oben 16:9, darunter **nicht** schwarze Fläche, sondern:

1. Bedienzeile auf dem Bild (bei Tippen sichtbar, blendet nach 4 s aus wie heute): Mitte ◂ Sender ·
   −10 · ❚❚ · +10 · Sender ▸ (Muster Konzept 23 «Folgenknöpfe in der Mitte»), unten `LiveSeekBar`
   und Live-Anzeige, oben Zurück, Aufnehmen, Einstellungen (Blatt mit Ton, Untertitel, Qualität).
2. Unter dem Bild: Infokarte Jetzt/Danach (wie oben) mit Knöpfen «Aufnehmen», «Details».
3. Darunter **Senderliste** der aktuellen Zapping-Liste (`ChannelRow` kompakt), der laufende Sender
   markiert; Tippen schaltet um. Liste wählbar oben: «Alle · Meine Sender · Gruppe …».

**Handy quer:** Vollbild, Bedienung wie Computer verkleinert; Senderliste über Knopf «Sender» als Blatt
von rechts. Drehen ändert nichts an der Wiedergabe.

**TV:** Vollbild ohne Leiste; Bedienung erscheint unten bei OK; Senderliste links als Seitenmenü
(`TvSideMenu`-Art, gespiegelt von links); Info-Banner unten. Die Senderliste folgt der Herkunftsliste;
Lieblingssender sind darin nur mit dem Herz markiert (wie im Mockup).

**Hintergrund und Bildschirm aus (Handy-App, TV-App; `04` Abschnitt 10.3):** Geht die App in den
Hintergrund oder geht der Bildschirm aus, hält der Player an und die App beendet die Sitzung. Es gibt keinen
Ton im Hintergrund und kein Bild-im-Bild des Systems. Kommt man zurück, stellt die App denselben Sender neu
ein; der Zeitversatz ist dann weg, und die Leiste beginnt neu (Hinweis `toast` «Neu eingeschaltet»). Eine
kurze Unterbrechung unter 30 Sekunden (Anruf, Blick in eine andere App) übersteht die Sitzung; nach 30
Sekunden im Hintergrund beendet die App sie (`04` 14.4). Für einen
Browser-Tab im Hintergrund ist das Verhalten offen (`04` O-25, zu messen M-3/M-5); die Oberfläche zeigt
dort nichts Eigenes.

### 4.6 Live-Anzeige und «Zurück zu Live»

Bauteil `LiveIndicator` (neu, 6.6):

| Lage | Darstellung | Wirkung bei Klick/OK |
|---|---|---|
| an der Live-Kante | gefüllte Pille «● LIVE» (`live.record.base` als Punkt, Text `text.primary`) | keine (Name für Bildschirmleser «Live») |
| zeitversetzt | umrandete Pille «−12:30 · Zurück zu Live» | springt zur Live-Kante |
| pausiert | «Pausiert · −3:10» | Zurück zu Live: hebt die Pause auf, springt zur Live-Kante und spielt, **auch bei −0:00** (siebter Nachtrag zu Frage 37, Punkt 4; Auslegung der Bau-Session Z-4a: Web wie Android, ein Tipp auf die pausierte Pille an der Live-Kante setzt die Wiedergabe fort) |
| Puffer beginnt erst | «LIVE», Leiste noch kurz | – |

Tasten: **L** oder **Ende** = Zurück zu Live (Web), am TV über den Knopf in der Leiste und Taste
«Live» (wenn die Fernbedienung eine hat). Die Uhrzeit neben der Anzeige ist die **Wanduhrzeit der
Position** («20:28»), nicht die abgelaufene Zeit.

### 4.7 Timeshift-Leiste

Bauteil `LiveSeekBar` (neu, 6.5; baut auf den Spuren von `SeekBar`, `state.track`, `state.buffered`):

```
 Happy Day 20:10                                     │ Tagesschau Nacht 22:00 (später)
 ┊░░░░░░░┊━━━━━━━━━━━━━━━━━━━━━━━━━━━●━━━━━━━━━━━━━━┤ Live 20:41
 20:10   20:03 seit deinem Einschalten     20:28      
 └ vor deinem Einschalten, nicht verfügbar
```

- **Anfang** = eigener Einschaltzeitpunkt des aktuellen Senders («seit 20:03»). Davor gibt es nichts.
  Hat die laufende Sendung früher begonnen, zeigt ein kurzer schraffierter Stummel links mit
  Beschriftung «Vor 20:03 nicht verfügbar», damit klar ist, warum man nicht an den Sendungsbeginn kommt.
- **Ende** = Live-Kante, wächst mit der Zeit.
- **Sendungsgrenzen** als feine Marken mit Titel im Tooltip bzw. Fokus («ab 22:00 Tagesschau Nacht»).
- **Höchstdauer erreicht** (Werksvorgabe 60 Minuten, einstellbar 15, 30, 60, 120, 240; in der
  Beispielinstanz 2 Stunden): der Anfang wandert mit, Beschriftung «ab 18:41 (höchstens 2 Std.)». Kürzt
  der Server den Puffer, weil der Deckel über alle Puffer erreicht ist (zuerst der älteste Teil des grössten
  Puffers, nie unter 5 Minuten, `04` 14.6): `toast` «Der Zeitversatz wurde gekürzt: zurück bis 19:52.»
- **Anfang beim Einschalten:** Die Leiste beginnt an der letzten vollständigen Bildgruppe vor dem
  Einschalten (einige Sekunden, technisch nötig, `04` T-7); sie wird als «seit 20:03» angezeigt. Davor
  gibt es nichts (entschieden am 28. November 2026, E-28-35 (a), `04` F-7).
- **Senderwechsel:** Die Leiste beginnt neu beim neuen Einschaltpunkt (LTV-007). Zurückspulen auf den
  vorigen Sender gibt es nicht.
- **Spulen:** ←/→ ±10 s, Shift+←/→ ±60 s (Kapitel gibt es live nicht); Ziehen an der Leiste; am TV ←/→
  mit wachsenden Schritten wie heute (`PlayerScreen.kt`), Blase zeigt Uhrzeit statt Trickplay-Bild
  (Trickplay gibt es für Live nicht).
- **Ohne Recht Timeshift:** keine Leiste zum Spulen, nur die Live-Anzeige und der Sendungsfortschritt;
  Knopf Pause, −10, +10 fehlen. Drückt man Leertaste, K oder die Pause-Taste der Fernbedienung:
  `toast` «Anhalten und Zurückspulen sind für dieses Profil nicht freigegeben.» Hat der Server
  Timeshift ganz abgeschaltet oder gerade keinen Platz: «Zurückspulen ist gerade nicht möglich.»
- **Pause länger als der Puffer:** Der Puffer läuft weiter; ist die Position aus dem Fenster gefallen,
  springt die Wiedergabe an den **neuen Anfang des Fensters** (nicht an die Live-Kante, `10` 5) und zeigt
  `toast` «Die älteste Minute ist weggefallen. Weiter ab 18:41.»
- **Speicherort «Timeshift» voll oder weg:** Live läuft weiter, nur Zurückspulen fehlt, mit Hinweis
  «Zurückspulen ist gerade nicht möglich.» (`18` 4.7 Prüfliste 5).
- **Pause und Schauzeit:** Die tägliche Schauzeit zählt, was der Server **ausliefert** (jedes ausgelieferte
  Segment mit seiner Dauer), nicht die Angabe «Pause» des Players (`12` 10.3, SM-50, Regel 12). Eine Pause, in der
  der Player nichts mehr holt, zählt also nicht; holt er noch Vorlauf, zählen diese Sekunden mit. Die Anzeige
  «Pausiert» bleibt. Holt eine Sitzung 15 Minuten lang kein Segment (mit Zeitversatz: Höchstdauer plus 15
  Minuten), endet sie (`04` 14.4); beim Weiterdrücken stellt der Player neu ein und zeigt `toast` «Die
  Wiedergabe war zu lange angehalten und wurde neu gestartet.»

### 4.8 Senderwechsel im Player

**Wege:**

| Weg | Web | Handy | TV |
|---|---|---|---|
| Nächster/vorheriger Sender | Knöpfe ◂ Sender ▸; Tasten **Bild↑/Bild↓** und **N/P** | Knöpfe in der Bildmitte; Senderliste unter dem Bild | **Kanal +/−**; ohne Kanaltasten ↑/↓ (E-28-57 (A), F-7) |
| Senderliste über dem Bild | Knopf «Sender», Taste **C** | Liste unter dem Bild bzw. Blatt (quer) | OK bzw. ← öffnet sie links (E-28-57 (A), F-7) |
| Zifferneingabe | **0–9** | – (kein Zifferntastenfeld) | Zifferntasten |
| Letzter Sender | – | – | Taste LAST_CHANNEL, falls vorhanden |
| Aus dem Programm | Taste **G** → Überlagerung (4.9) | Knopf «Programm» → LS-04 | GUIDE |

**Zapping-Liste:** «Nächster Sender» folgt der Liste, aus der man gekommen ist: aus «Meine Sender» durch
die Favoriten, aus einer Gruppe durch die Gruppe, sonst durch alle Sender nach Nummer. Die Senderliste
zeigt oben, welche Liste gilt («Liste: Meine Sender ▾»), und lässt sie wechseln. Am Ende der Liste geht
es zum Anfang (ringförmig), mit kurzem Hinweis «Wieder am Anfang: 1 SRF 1».

**Schnelles Durchschalten:** Der Server nimmt je Profil höchstens ein Einstellen je Sekunde an, mit einem
Stoss von 5 (`04` 14.4). Drückt jemand schneller, zeigt der Player sofort den Banner des jeweils gewählten
Senders, stellt aber erst den zuletzt gewählten ein; eine Fehlermeldung gibt es dafür nicht.

**Senderliste über dem Bild** (Bauteil `ChannelZapList`, neu, 6.4): Spalte links, 360 px (TV 560 px),
Grund `scrim.*`, je Zeile Nummer · Logo · Name · Jetzt-Titel mit Fortschritt; der laufende Sender
markiert und beim Öffnen fokussiert. Das Bild läuft dahinter weiter (eine Wiedergabe, kein zweiter
Player). Web: ↑/↓ wandert, Enter schaltet um und schliesst, Esc schliesst; Tippen ausserhalb schliesst
(Konzept 23 Regeln). Suche in der Liste: Tippen von Buchstaben springt zum ersten passenden Sender
(Web, nur bei offener Liste).

**Zifferneingabe** (Bauteil `ChannelNumberEntry`, neu, 6.7):

- Erste Ziffer öffnet oben rechts ein Feld «1_» mit Vorschau des Senders, der zur bisherigen Eingabe
  passt («12 · 3sat»). Bis zu 4 Ziffern.
- Umschalten nach **2 Sekunden ohne weitere Ziffer** (Vorschlag dieses Dokuments; `04` nennt keinen
  Wert) oder sofort mit Enter/OK, oder sofort, wenn keine längere Sendernummer mit der bisherigen
  Eingabe beginnt; Esc/Zurück bricht ab.
- Die Eingabe zählt erst beim Umschalten als Einstellen (Bremse oben).
- Keine Nummer: «Kein Sender mit Nummer 812» für 2 s, kein Wechsel.
- **Lösung für die Web-Tastenbelegung:** Im **Live-Player** bedeuten 0–9 Sendernummern, weil eine
  Sprungweite in Prozent bei Live keinen Sinn hat (die Länge wächst). Im **Aufnahme-Player** (LS-10)
  und im Videoplayer bleiben 0–9 Prozentsprünge. Der Live-Player bekommt dafür eine eigene Tastenkarte
  `liveKeyAction` neben `playerKeyAction` (`web/src/features/player/keymap.ts`); die Hilfe (`?`,
  `ShortcutHelp`) zeigt je Player die gültige Karte.

**Tastenkarte Web Live-Player (Vorschlag):**

| Taste | Wirkung | Vergleich Videoplayer |
|---|---|---|
| Leertaste, K, Enter (auf dem Bild) | Pause/Weiter (nur mit Timeshift) | gleich |
| ←/→ | ±10 s im Puffer | gleich |
| Shift+←/→ | ±60 s | dort Kapitel |
| ↑/↓ | Lautstärke | gleich |
| Bild↑/Bild↓, N/P | nächster/vorheriger Sender | N/P = Folge |
| 0–9 | Sendernummer | dort Prozent |
| C | Senderliste | dort Kapitel |
| G | Programm-Überlagerung | neu |
| L, Ende | Zurück zu Live | neu |
| R | Aufnehmen (LD-04) | neu |
| I | Info Jetzt/Danach | dort Info |
| T, U, Q, M, F, ? | Ton, Untertitel, Qualität, Stumm, Vollbild, Hilfe | gleich |
| Esc, Backspace | Menü zu, sonst Player verlassen | gleich |

**Hinweis beim Wechsel, wenn zurückgespult** (LD-10): Ist die Position mehr als 60 s hinter Live oder
pausiert, fragt der Player vor dem Wechsel: «Du schaust 12 Minuten zeitversetzt. Beim Senderwechsel geht
das verloren.» [Wechseln] [Bleiben], dazu «Nicht mehr fragen» (gilt für dieses Gerät). **Schalter** (siebter Nachtrag zu Frage 37, Punkt 5): Die Rückfrage lässt sich in den Einstellungen wieder einschalten und ausschalten, Schalter «Vor dem Senderwechsel mit Zeitversatz fragen», Vorgabe an, im Abschnitt «Live-TV» auf der Seite Einstellungen (Web, TV-App, Handy-App; Auslegung der Bau-Session Z-5a: nur bei einem Profil mit «Live-TV», nicht auf der Seite «Profile», die es nur für das Hauptprofil gibt), mit dem Zusatz «Gilt nur auf diesem Gerät.» (Auslegung Z-5b). «Nicht mehr fragen» im Hinweis setzt denselben Merker; der Schalter setzt ihn zurück. Im Web ohne Speicher (privates Fenster) wirkt der Schalter für diesen Besuch. Bei Kanal +/−
und Ziffern genügt am TV und im Web ein **zweiter Druck** innerhalb von 3 s statt eines Klicks auf
«Wechseln» (Text: «Nochmals drücken zum Wechseln»). Schwelle und Rückfrage sind entschieden am
28. November 2026 (E-28-38 (B), F-9).

### 4.9 Programm-Überlagerung im Player

Taste G (Web) bzw. GUIDE (TV) bzw. Knopf «Programm» öffnet die Programmzeitschrift **über dem laufenden
Bild** (Grund `scrim.*` stark abgedunkelt, Ton läuft weiter). Inhalt und Bedienung wie LS-04 (Raster;
am Handy die Liste), Startfokus auf der laufenden Sendung des laufenden Senders. Auswahl einer laufenden
Sendung = Senderwechsel im selben Player (mit LD-10); Auswahl einer künftigen Sendung = Details als
Seitenmenü (Web: Seitenleiste rechts in der Überlagerung) mit Aufnehmen/Erinnern, ohne den Player zu
verlassen (nachgezogen aus dem Mockup, `19` 6). Zurück/Esc schliesst und gibt den Fokus an den Knopf
«Programm». Das ist kein Bild-im-Bild: Es gibt nur ein Bild, und es ist abgedeckt.

**Handy-App:** «Programm» öffnet im Player ein **Blatt von unten** mit der Liste «Jetzt und danach» (4.2)
statt einer Überlagerung, weil der Platz fehlt (nachgezogen aus dem Mockup). «Details» aus diesem Blatt
verlässt den Player und beendet die Wiedergabe (Grundsatz 6); «Einschalten» schaltet im Player um.

### 4.10 Info-Einblendung, Aufnahmeknopf, Ton, Untertitel, Qualität, Vollbild

**Info-Einblendung** (Bauteil `NowNextBanner`, neu, 6.6): erscheint 5 s nach jedem Senderwechsel und bei
Taste I/INFO; unten links. Inhalt: Nummer, Logo, Name; «Jetzt 20:10–22:00 Happy Day» mit Fortschritt;
«Danach 22:00 Tagesschau Nacht»; Abzeichen (● nimmt auf, Serie geplant, Erinnerung). Ohne EPG: «Keine
Programmdaten». Am TV zeigt → im Banner die übernächste Sendung, OK auf «Danach» öffnet deren Details.

**Aufnahmeknopf** (nur mit Recht Aufnahmen):

| Zustand | Knopf | Klick |
|---|---|---|
| keine Aufnahme | «● Aufnehmen» umrandet | LD-04 |
| diese Sendung ist geplant | «● Geplant» gefüllt hell | LD-01 Ändern |
| nimmt auf | «● Nimmt auf · 0:29» gefüllt `live.record` | Menü: «Bis Sendungsende verlängern» (bei «bis ich stoppe» mit EPG), «Aufnahme beenden» (LD-06), «Zu meinen Aufnahmen» |
| Kontingent voll | «● Aufnehmen» | LD-04 zeigt Fehler (5.4) |

Aufnahmen anderer Profile sind nirgends zu sehen.

**Ton, Untertitel, Qualität:** bestehende Menüs (`panels/TrackPanels.tsx`, `panels/SettingsPanel.tsx`,
`ui/PlayerPanel.tsx`; TV `PlayerMenus.kt`; Handy `PlayerSheets.kt`). Beispiel Ton: «Deutsch» ·
«Deutsch (Audiodeskription)» · «Englisch (Originalton)». Qualität: «Automatisch» · «Original (1080i)» ·
«720p» · «480p». Ein Wechsel, der den Strom neu aufbaut, zeigt kurz den Ladezustand «Wechsle Tonspur …».
Was technisch je Client geht, legt `16-client-kompatibilitaet.md` fest; die Oberfläche zeigt nur, was der
Server als Spur meldet.

**Untertitel, ehrlich je Client und Stufe** (`16` Matrix E, `04` F-15). LTV-004 verlangt
«individuelle Untertitelauswahl» ohne Stufe; vor Stufe E ist das im Browser nicht erfüllt und für
Teletext-Untertitel in keinem Client. Entschieden am 28. November 2026 (E-28-56): Stufung (a) mit (i):
Untertitel gehören für alle Clients zum Umfang; Teletext-Untertitel kommen als WebVTT ab Stufe E in alle
Clients, im Browser als eigene Textspur im Player neben hls.js. Zeigt V-1, dass Marcos Sender Untertitel vor
allem als Teletext führen, wird Teletext nach WebVTT vor das Release von Stufe 1a gezogen (b); dann gilt die
Spalte «ab Stufe E» schon ab Stufe 1a. Das ist eine bedingte Entscheidung, kein offener Punkt.

| Client | Stufen 1a bis vor E | ab Stufe E |
|---|---|---|
| Handy- und TV-App (Media3) | Menü «Untertitel» mit «Aus» und den Spuren, die Media3 liest: Untertitel im Bildstrom (CEA-608/708, belegt), DVB-Untertitel (Annahme, Stufe 1a prüft es), z. B. «Deutsch für Hörgeschädigte» | dazu Teletext-Untertitel als WebVTT, z. B. «Deutsch (Videotext 777)» |
| Browser (Chrome, Edge, Firefox) | **keine wählbaren Untertitel:** Knopf «Untertitel» ausgegraut (`aria-disabled`, fokussierbar) mit Hinweis «Untertitel gibt es im Browser noch nicht. Die Apps zeigen sie.» Ob Untertitel im Bildstrom trotzdem erscheinen, misst M-3; die Oberfläche verspricht nichts | Menü wie in den Apps, Teletext als WebVTT in einer eigenen Textspur neben hls.js (E-28-56 (i)) |
| Safari, iPhone, iPad (gebaut, nicht geprüft, nicht zugesagt; E-28-12 (b)) | wie Browser | wie Browser |
| Sender hat Untertitel nur als Teletext | in **keinem** Client wählbar; Knopf ausgegraut mit «Dieser Sender sendet Untertitel nur als Videotext. Slouchcat zeigt sie noch nicht an.» | wählbar |
| Sender ohne Untertitel | Knopf ausgegraut, «Dieser Sender sendet keine Untertitel.» | gleich |
| Quelle liefert Untertitel oder Ton als eigene Spur neben dem Hauptstrom (E-28-44 (a), `11` 5.1) | diese Spur ist in **keinem** Client wählbar; im Menü ein Hinweis «Diese Quelle liefert Untertitel Englisch als eigene Spur. Slouchcat zeigt sie noch nicht an.» | gleich, bis die Begleitdatei (E-28-44 (b)) gebaut ist |

Aufnahmen behalten alle empfangenen Untertitelspuren (LTV-020); im Aufnahme-Player gilt dieselbe Tabelle.

**Umwandlung im Browser:** Sender mit HEVC-Bild oder mit AC-3-, E-AC-3- oder LATM-Ton laufen im Browser über
eine Umwandlung je Zuschauer, weil der schlanke Bau von hls.js sie nicht abspielt (`05` 5.3, `04` 15.1, belegt
nach der Nachprüfung). Die Oberfläche zeigt das nur an zwei Stellen: im Qualitätsmenü als Zusatz
«umgewandelt» an der gewählten Stufe (Ton «Stereo, umgewandelt», wo der Sender 5.1 sendet), und beim
Umschalten über die längere Ladezeit (Zielwert unter 5 Sekunden statt unter 3, LTV-010). Am TV und am Handy
(Media3) entfällt das meist; die Grenze legt die Fähigkeitsabfrage fest (`16`). Eine Umwandlung gibt es nur,
wenn das Profil Umwandlung darf (bestehendes Recht) **und** der Server sie für Live-TV anbietet: Die
Umwandlung für Live-TV läuft nur mit wirksamer Sperre von FFmpeg (`12` SM-22, `04` T-27; entschieden am
28. November 2026, E-28-04 (b)). Fehlt die Sperre auf dem Server, gibt es nur den Direktweg; Sender, die
das Gerät nur mit Umwandlung abspielen kann, zeigen dann das Fehlerbild «Umwandlung nicht verfügbar» (4.12).
Dasselbe gilt für Sender mit sehr langen Bildgruppen ohne Zeitversatz (Segmente über 10 Sekunden, `04` 14.4,
`05` 3.6): Sie laufen nur über eine Umwandlung und starten langsamer («kein schneller Start»).

**Vollbild:** wie heute (F, Doppelklick, Knopf). Am Handy quer = Vollbild.

### 4.11 Ladezustände beim Umschalten

Ziel ist, dass in der **ersten Sekunde** schon klar ist, welcher Sender kommt, auch wenn noch kein Bild
da ist. Ablauf (Bauteil-Zustände von `MiniPlayer` als Vorbild: `starting/live/shifted/paused/error`):

```mermaid
stateDiagram-v2
  [*] --> Umschalten: Befehl
  Umschalten --> Laeuft: erstes Bild
  Umschalten --> Verbindet: nach 0,5 s ohne Bild
  Verbindet --> Laeuft: erstes Bild
  Verbindet --> Langsam: nach 3 s
  Langsam --> Laeuft: erstes Bild
  Langsam --> Fehler: Server meldet eine überschrittene Startfrist, spätestens nach 90 s
  Laeuft --> Unterbrochen: Strom stockt
  Unterbrochen --> Laeuft: weiter
  Unterbrochen --> Fehler: Server meldet «gestört»
  Fehler --> Umschalten: Erneut versuchen
```

| Zeit nach Befehl | Was man sieht |
|---|---|
| 0 s | altes Bild verschwindet sofort (schwarz, `media.backdrop`), **nie** ein stehendes Bild des alten Senders; `NowNextBanner` des **neuen** Senders sofort sichtbar; Leiste zeigt Live-Anzeige leer |
| ab 0,5 s | zusätzlich ruhige Ladeanzeige in der Mitte (kein Zucken bei schnellem Start) mit «SRF info wird geladen» |
| ab 3 s | Text «Dauert länger als üblich …» und, sobald der Server ihn meldet (Zustand «startet» mit Grund, `04` 15.3), der Grund: «Verbindung zur Quelle wird aufgebaut», «Warte auf den Bildanfang (lange Bildgruppen)», «Umwandlung startet» |
| überschrittene Startfrist (Meldung des Servers), spätestens 90 s | Fehlerbild (unten) |
| Strom stockt im Lauf | letztes Bild bleibt stehen, darüber Ladeanzeige «Verbindung wird wiederhergestellt …»; der Server verbindet nach der festen Leiter 1, 2, 5, 10, 20 s neu und meldet `retryInSeconds` (`04` 14.1, `08`) |

Die Schwellen und woher sie kommen (`04` 14.1): Der Server führt **drei Startfristen**. Frist 1: bis zum ersten
Byte der Quelle 15 s je Verbindungsversuch. Frist 2: vom ersten Byte bis «läuft» die gespeicherte Bildgruppe
plus 5 s, mindestens 15 s, höchstens 45 s (ohne gespeicherte Bildgruppe 30 s). Frist 3: bis zum ersten Segment
der Sitzung (Direktweg: Segmentdauer plus 5 s, mindestens 10 s; mit Umwandlung bis zu 10 s Warten auf
Einheiten plus 10 s). Alles zusammen höchstens **90 s**. Der Player zeigt das Fehlerbild erst, wenn der Server
eine Frist als überschritten meldet; einen eigenen Zeitgeber für den Fehler hat er nicht. **3 s** = die Antwort auf «einstellen» wartet bis zu 3 s auf das erste Segment (`04` 14.1, Annahme M-1) und
der Zielwert «noch nicht empfangener Sender unter 3 s» (LTV-010); **0,5 s** ist ein Vorschlag dieses
Dokuments gegen Flackern bei schnellem Start. Ein Stillstand gilt nach 10 s ohne Daten als Abbruch (bei
HLS-Quellen nach dem grösseren Wert aus 10 s und dem Anderthalbfachen der Zieldauer, `04` 14.1); bis dahin bleibt
das Bild stehen. Mit Umwandlung (4.10) gilt der Zielwert unter 5 s; die
Anzeige «dauert länger» kommt dann trotzdem nach 3 s. Schnelles Zappen zeigt nur den Banner des zuletzt
gewählten Senders (4.8). *Im Mockup* sind die Ladezeiten zur Vorführung verkürzt (`19` 4).

### 4.12 Fehlerzustände im Player

Jeder Fehler zeigt Senderlogo und Name, einen Satz in verständlicher Sprache und höchstens zwei Knöpfe.
Fokus liegt am TV auf dem ersten Knopf.

| Zustand | Text | Knöpfe |
|---|---|---|
| Sender nicht erreichbar | «ZDFinfo ist gerade nicht erreichbar. Slouchcat versucht es weiter.» (darunter «Nächster Versuch in 20 s») | «Erneut versuchen» · «Anderer Sender» (öffnet Senderliste) |
| Ersatzquelle aktiv | kein Fehlerbild; `toast` «Auf eine Ersatzquelle umgeschaltet.» (nur einmal je Sitzung); in der Info ein kleines Zeichen «Ersatzquelle» | – |
| Wiederverbindung | Ladeanzeige über dem letzten Bild «Verbindung wird wiederhergestellt …» | – |
| Grenze des Kontos oder Profils erreicht (gleichzeitige Wiedergaben; Live-TV und Aufnahmen zählen mit, `03` DR-12) | bestehender Text der Wiedergabegrenze (`features/player/labels.ts`), z. B. «Auf deinem Konto laufen schon 3 Wiedergaben gleichzeitig.» | «Zurück» |
| Bandbreite/Auflösung begrenzt | kein Fehler; Qualität wird gedeckelt, Hinweis im Qualitätsmenü «Höchstens 720p für dieses Profil» | – |
| Sehzeit des Tages aufgebraucht | bestehender Text der Sehzeit | «Zurück» |
| Recht entzogen (während des Schauens) | «Live-TV ist für dieses Profil nicht mehr freigegeben.» | «Zur Startseite» |
| Timeshift nicht erlaubt | kein Fehlerbild; 4.7 | – |
| Sender nicht mehr im Angebot (beim Einstellen) | «Diesen Sender gibt es nicht mehr.» | «Anderer Sender» |
| Sender vom Administrator deaktiviert (`04` T-29) | während der Wiedergabe nichts: sie läuft weiter, höchstens bis das Token abläuft (12 Stunden); danach und beim nächsten Einstellen «Dieser Sender ist nicht mehr verfügbar.» | «Anderer Sender» |
| Administrator «sofort beendet», Quelle entfernt oder geändert (Empfänger enden innert 5 s, `04` 14.1) | «Dieser Sender ist nicht mehr verfügbar.» | «Anderer Sender» |
| Umwandlung nicht verfügbar (Sperre fehlt auf dem Server, `12` SM-22) und das Gerät braucht sie | «Dieser Sender lässt sich auf diesem Gerät nur mit Umwandlung abspielen, und die Umwandlung ist auf diesem Server gerade aus.» | «Anderer Sender» |
| Auf diesem Gerät nicht abspielbar (Format, keine Umwandlung erlaubt) | «Dieser Sender lässt sich auf diesem Gerät nicht abspielen.» | «Anderer Sender» |
| Server ausgelastet (Obergrenze der Eingänge oder Live-Sitzungen, `04` 14.1, 14.4). Nur noch, wenn auch kein laufender Dauersender **ohne Abnehmer** weichen kann: ein solcher wird für den neuen Zuschauer zurückgestellt (entschieden am 28. November 2026, E-28-30 (a); zu LTV-002 eine Abweichung vom Auftrag auf Marcos Wort (E-28-30, 28. November 2026)). Ein Dauersender mit Zuschauer oder Aufnahme weicht nie; für den Zuschauer, der dadurch seinen Sender bekommt, gibt es kein Fehlerbild | «Der Server ist gerade ausgelastet. Versuche es gleich nochmals.» (die Ursache nennt der Player nicht) | «Erneut versuchen» |
| Quelle lehnt weitere Verbindung ab (`04` 5.3) | «Für diesen Sender ist gerade keine weitere Verbindung möglich. Versuche einen anderen Sender.» | «Anderer Sender» · «Erneut versuchen» |
| **So gebaut (Stufe 3):** Ziel im Heimnetz nicht bestätigt (Startcode `live_channel_not_permitted`, Abschnitt 16) | «Dieser Sender ist noch nicht freigegeben. Das gilt für alle Profile. Der Server-Admin kann das ändern.» | «Anderer Sender»; im Web für das Hauptprofil eines Administrators zusätzlich «Quellen verwalten» (LA-02); die Apps haben keinen Weg in die Verwaltung |
| Sender ohne Ton (vom Admin so gekennzeichnet) | kein Fehler; Info «Dieser Sender hat keinen Ton.» | – |
| Netz langsam | bestehendes `useSlowConnection` | – |

Fehlermeldungen enthalten nie Adressen, Zugangsdaten oder Anbieternamen.

### 4.13 Neue Tasten der TV-Fernbedienung

| Taste (`KeyEvent`) | Im Live-Player | Im Programm | Sonst |
|---|---|---|---|
| `KEYCODE_CHANNEL_UP/DOWN` | nächster/vorheriger Sender | Seite hoch/runter | – |
| `KEYCODE_0` … `KEYCODE_9` | Zifferneingabe | Sprung zum Sender mit der Nummer | – |
| `KEYCODE_GUIDE` | Programm-Überlagerung | – | öffnet LS-04 |
| `KEYCODE_INFO` | Info-Banner | Details der Zelle | – |
| `KEYCODE_LAST_CHANNEL` | zuletzt gesehener Sender | – | – |
| `KEYCODE_MEDIA_RECORD` | Sofortaufnahme LD-04 | Aufnehmen LD-01 | – |
| `KEYCODE_DVR` | – | – | öffnet LS-08 |

Heute kennt `android/app-tv/.../ui/TvRemoteKeys.kt` nur Medientasten; die neuen kommen dazu. Viele
Fernbedienungen (z. B. von Google-TV-Geräten) haben **weder Kanal- noch Zifferntasten**: Darum muss
alles auch mit Steuerkreuz, OK und Zurück gehen (E-28-57 (A), F-7). Im TV-Mockup kommen die Tasten in einer eigenen
Datei zur Tastenkarte und zur gezeichneten Fernbedienung (Baukasten 26: `core.js` und `index.html` sind
gesperrt; im Mockup-Bericht nennen).

**TV-Player mit Steuerkreuz (entschieden am 28. November 2026, E-28-57 (A), F-7):** ↑/↓ ohne sichtbare Bedienung = Sender
± (wie die bekannten Live-TV-Apps), ← = Senderliste links, → = Info-Banner, OK = Bedienleiste
(Fokus auf Pause), Wiedergabe/Pause-Taste = Pause, Zurück = Bedienung zu, sonst Player verlassen. Mit
sichtbarer Bedienleiste gelten die Regeln des Videoplayers (←/→ spulen in der Leiste, ↑/↓ zwischen
Leiste und Knöpfen).

---

## 5. Dialoge

Alle Dialoge: Web `Dialog`/`EditorDialog` (`web/src/ui/Dialog.tsx`, Handy Vollbild), Handy-App
`SlouchcatSheet` mit `SheetActions`, TV `TvDialog` oder `TvSideMenu`. Fokus beim Öffnen auf dem ersten
Feld, beim Schliessen zurück zum Auslöser (Storybook `dialog-focus.spec.ts`). Anlegen und Ändern im
selben Dialog: Titel «Aufnahme planen» bzw. «Aufnahme ändern», im Ändern-Modus zusätzlich ein
Gefahr-Link «Aufnahme abbrechen».

### 5.1 LD-01 Aufnahme planen (Einzelsendung)

```
Aufnahme planen
Ein starkes Team · «Tödliche Ernte»
ZDF · Heute, 20:15–21:45

Vorlauf      [Standard (2 Min.) ▾]     0 · 1 · 2 · 5 · 10 · 15 · 30 Min.
Nachlauf     [Standard (10 Min.) ▾]    0 · 5 · 10 · 15 · 30 · 60 Min.
Aufbewahren  [bis du löschst ▾]        7 · 14 · 30 · 90 Tage · bis du löschst

Aufnahme von 20:13 bis 21:55 · etwa 6,4 GB
⚠ (Warnungen, falls vorhanden, als Notice)

↳ Stattdessen die Serie aufnehmen
                                   [Abbrechen]  [Aufnahme planen]
```

- Werte «Standard» nennen den Wert aus der Verwaltung in Klammern (LA-14). Der Standard wird beim Speichern
  an der Planung festgehalten; eine spätere Änderung in der Verwaltung ändert die Planung nicht (`11` 1).
- **Aufbewahren** ist ab Werk «bis du löschst» (`03` DR-18). Eine Standardfrist der Verwaltung füllt das
  Feld nur vor und gilt erst, wenn das Profil so speichert (entschieden am 28. November 2026, E-28-47 (a), `03` F-10). Die Frist läuft ab dem Ende der
  Aufnahme (`11` 8.2).
- Läuft die Sendung schon: Hinweis «Die Sendung läuft seit 20:15. Die Aufnahme beginnt jetzt.»; Knopf
  heisst «Ab jetzt aufnehmen». Eine Aufnahme ab Sendungsbeginn gibt es nicht (kein Archiv).
- Grösse: erwartete Grösse nach `11` 4.2 (mittlere Bitrate des Senders × Dauer mit Vor- und Nachlauf ×
  1,05; ohne gemessene Bitrate mit 8 Mbit/s gerechnet, dann «etwa»).
- Hinweis zur Programmänderung, immer klein: «Ändert sich die Sendezeit, passt Slouchcat die Aufnahme an.»
  (nur, wenn die Verwaltung das eingeschaltet hat, LA-14).
- «Stattdessen die Serie aufnehmen» öffnet LD-02 (Stufe 6) und fehlt bei Sendern ohne Programmdaten.
- Fehler beim Speichern (`Form`, Serverfehler je Feld), z. B. «Diese Sendung ist schon vorbei.»

### 5.2 LD-02 Serienaufnahme

Felder nach `11` 1 und 2 (Vorgaben fett). Zeitfenster, Wochentage und «nur Erstausstrahlungen» sind
entschieden am 28. November 2026 (E-28-53 (B), F-23; `03` LTV-008.28, `11` 2.1, `07` 3.9) und gehören zu Stufe 6.

| Feld | Werte | Hinweis |
|---|---|---|
| Serie | «Tatort» (nur Anzeige) | Slouchcat nimmt jede Sendung mit **gleichem Titel** auf (`09` 7.3, vollständige Gleichheit nach Bereinigung, keine «ähnlichen» Titel) |
| Sender | **nur der Sender dieser Sendung (SRF 1)** · alle Sender, die du sehen kannst | Liste der gefundenen Sender: «SRF 1, Das Erste, ORF 2». Dieselbe Sendung zur selben Zeit auf mehreren Sendern gibt **einen** Termin (`11` 2.1) |
| Folgen | nur Anzeige: «Folgen werden erkannt (Staffel und Folge). Schon aufgenommene Folgen werden übersprungen.» oder «Folgen nicht identifizierbar: Wiederholungen werden mit aufgenommen.» (`03` DR-10; E-28-52 (a); `11` 2.4) | Schalter «Auch unsichere Folgenangaben nutzen» (Stufen C und D aus `09` 7.1, ab Werk **aus**), nur sichtbar, wenn die Programmdaten solche Angaben haben |
| Behalten | **alle Folgen** · die letzten 1 · 2 · 3 · 5 · 10 · 20 | bei Zahl: «Ist eine neue Folge fertig, löscht Slouchcat die älteste (nach Sendebeginn). Fehlgeschlagene zählen nicht.» (benannte Ausnahme: nur das Profil stellt das ein, `11` 8.2) |
| Vor-/Nachlauf, Aufbewahren | wie LD-01 | |
| Nur Erstausstrahlungen | an · **aus** | Lässt Sendungen weg, die die Programmdaten als Wiederholung kennzeichnen (XMLTV `previously-shown`, `11` 2.1); eine Sendung ohne diese Angabe wird aufgenommen. Wirkt nur, wo die Programmdaten das angeben; sonst gesperrt mit «Das Programm kennzeichnet Wiederholungen bei diesem Sender nicht.» |
| Zeitfenster | **jederzeit** · nur zwischen [20:00] und [22:30] (über Mitternacht möglich) | gilt für den Beginn der Sendung, in der Zeitzone der Regel (`11` 2.1, 3.5) |
| Wochentage | **alle** · Auswahl im `WeekdayPicker` (6.9) | gilt für den Beginn der Sendung |

Gestrichen gegenüber Fassung 1 (`11` 14.1a): die Wahl «nach Serienkennung oder nach Titel» und der Satz
«Ähnliche Titel können mitkommen» (widerspricht `09`), «Angesehene zuerst» beim Behalten (widerspricht E-4
«die letzten N»), der Schalter «Folgen nicht doppelt aufnehmen» (nicht Teil von E-28-53 (B); die Erkennung
schon aufgenommener Folgen wirkt immer, wo sie zuverlässig ist, `11` 2.4).

Vorschau unten: «Demnächst: So 29.11. 20:05 SRF 1 · (20:15 Das Erste: gleiche Folge, wird übersprungen)
· So 6.12. 20:05 SRF 1». Knöpfe «Abbrechen» · «Serie aufnehmen» bzw. im Ändern-Modus «Speichern» und
Gefahr-Link «Serienaufnahme beenden» (LD-06).

### 5.3 LD-03 Manuelle oder wiederkehrende Aufnahme

Manuell (einmal) gehört zu Stufe 5, wiederkehrend zu Stufe 6 (`11` 1). Felder nach `11` 1 und 2.1:

| Feld | Werte |
|---|---|
| Sender | Auswahl mit Suche (Nummer, Name) |
| Wiederholen | **einmal** · täglich · Mo–Fr · an Wochentagen [`WeekdayPicker`] (täglich und Mo–Fr sind nur Vorbelegungen der Wochentage) |
| Datum | nur bei «einmal»; Datumsfeld, Vorgabe heute |
| Beginn | Uhrzeit in Ortszeit |
| Ende (einmal) bzw. Dauer (wiederkehrend) | einmal: Uhrzeit, «Ende» vor «Beginn» heisst nächster Tag (Hinweis «endet am Folgetag»); wiederkehrend: Dauer in Minuten (`11` speichert Dauer, damit die Zeitumstellung nichts verlängert oder kürzt) |
| Vor-/Nachlauf | ab Werk **0** (die Zeiten sind schon gewählt, `11` 1) |
| Name | frei, Vorgabe «TeleZüri, Mo 30.11., 21:00» bzw. «TeleZüri, Mo–Fr 21:00» |
| Behalten | nur bei Wiederholung: **alle** · die letzten N |
| Aufbewahren | wie LD-01 |

Eine wiederkehrende Aufnahme läuft, **bis das Profil sie beendet** (LD-06); Termine entstehen 14 Tage im
Voraus (`11` 2.1). Ein Ende «am Datum» oder «nach N Aufnahmen» gibt es nicht: Es ist nicht Teil von
E-28-53 (B), Variante (C) ist verworfen (`11` 14.1a); das Feld entfällt.

Hinweis bei Zeitumstellung (siehe LS-12). Einstiege: LS-11 «Neue Aufnahme», LS-15 «Zeit aufnehmen»,
LS-12 «Anderen Sender wählen».

### 5.4 LD-04 Sofortaufnahme im Player

```
Jetzt aufnehmen
SRF zwei · Eishockey: ZSC Lions – HC Davos (bis 21:45)

(•) Bis Sendungsende (21:45, mit Nachlauf bis 21:55)
( ) Bis ich stoppe (höchstens 4 Stunden)
Aufbewahren [bis du löschst ▾]

Die Aufnahme beginnt jetzt (20:41), nicht am Anfang der Sendung.
                                   [Abbrechen]  [Aufnehmen]
```

- Zwei Wahlen nach `11` 1: bis Sendungsende plus Nachlauf, oder «bis ich stoppe» mit der Höchstdauer aus
  LA-14 (Vorgabe 4 Stunden). Kein Vorlauf. Ohne EPG gibt es nur «bis ich stoppe».
- *Im Mockup anders:* Das Mockup bietet zusätzlich «30 Minuten» und «1 Stunde» an; es entstand vor dem
  Abgleich mit `11`. Die festen Dauern sind nicht Teil des Umfangs und fallen im Mockup weg.
- Schaut man zeitversetzt: Knopf «Ab jetzt aufnehmen (live)» und Satz «Du schaust zeitversetzt.
  Aufgenommen wird ab dem Live-Zeitpunkt.» (`10` 7; entschieden am 28. November 2026, E-28-37 (a), `10` F-1).
- Fehler Kontingent: Dialog zeigt statt der Auswahl `Notice` danger «Im Speicher deines Kontos ist kein
  Platz frei (200 von 200 GB). Lösche Aufnahmen, um aufzunehmen.» [Meine Aufnahmen] [Schliessen].
- TV: `TvDialog` mit den Optionen als Liste, OK wählt und startet.
- Bestätigung: `toast` «Aufnahme läuft bis 21:55.» Eine gestoppte Sofortaufnahme gilt als «fertig»
  (`11` 3.6).

### 5.5 LD-05 Erinnerung

«Erinnern an ‹Tatort: Die Stille nach dem Sturm› · So 29.11., 20:05 · SRF 1». Zeitpunkt `ChoiceChips`
nach `03` DR-08: zum Beginn · **5** · 15 · 30 Min. vorher. Satz zum Weg: «Du bekommst die Erinnerung in
Slouchcat und über die Meldewege deines Kontos.» (Weg nach E-28-22 (a), `03` F-3). Knöpfe «Abbrechen», «Erinnern» bzw.
«Speichern» und «Erinnerung entfernen». Schnellweg im Raster (Taste E auf gesetzter Erinnerung):
entfernt ohne Dialog, `toast` «Erinnerung entfernt · Rückgängig». Nur für Sendungen aus dem Programm,
nicht für Sender ohne Programmdaten (`03` DR-09).

### 5.6 LD-06 Löschen und Abbrechen

| Fall | Text | Knöpfe |
|---|---|---|
| Aufnahme löschen | «‹Arena› (4,1 GB) löschen? Die Aufnahme wird endgültig entfernt und lässt sich nicht wiederherstellen.» | Abbrechen · **Löschen** (danger) |
| mehrere | «3 Aufnahmen (13,1 GB) löschen? …» | gleich |
| laufende Aufnahme löschen | «‹Arena› wird noch aufgenommen. Stoppen und löschen?» | Abbrechen · Nur stoppen · **Stoppen und löschen** |
| Aufnahme beenden (LS-07, LS-09, Menü des Players) | «‹Arena› läuft noch. Beenden, behalten oder auch löschen?», Titel «Aufnahme beenden» | **Weiter aufnehmen** (Fokus) · Nur stoppen, behalten (Hauptknopf) · Stoppen und löschen |
| Aufnahme eines Profils (LS-14) | zusätzlich «Mia sieht die Aufnahme danach nicht mehr.» | gleich |
| geplanten Termin abbrechen | «Aufnahme ‹Der Marsianer› heute 22:15 nicht machen?»; bei Serie/wiederkehrend Wahl «Nur diesen Termin auslassen» / «Ganze Regel beenden» | Behalten · **Nicht aufnehmen** |
| Serienaufnahme beenden | «Serienaufnahme ‹Tatort› beenden? 1 geplanter Termin entfällt. Deine 6 Aufnahmen: (•) behalten ( ) auch löschen (31,4 GB)» | Behalten · **Beenden** |

`ConfirmDialog` (gebaut). Fokus startet auf dem harmlosen Knopf.

**Auslegung der Bau-Session (Stufe 5, 1. Dezember 2026), bis Marco bestätigt:** Die Zeile «laufende Aufnahme» hiess
«Die Aufnahme läuft noch. Stoppen und löschen?» mit «Abbrechen · Nur stoppen · Stoppen und löschen» für beide Fälle.
Gebaut ist in Web, TV-App und Handy-App für «Aufnahme beenden» ein eigener Dialog wie im TV-Mockup: «Weiter
aufnehmen», «Nur stoppen, behalten», als dritte Wahl «Stoppen und löschen» (nicht hervorgehoben). Grund: «Abbrechen»
ist in einem Dialog «Aufnahme beenden» zweideutig (Abbruch des Dialogs oder der Aufnahme). Die Frage «… wird noch
aufgenommen. Stoppen und löschen?» bleibt nur fürs Löschen einer laufenden Aufnahme. Den Anfangsfokus auf «Weiter
aufnehmen» prüft im Web ein e2e-Test mit Tastatur; in der Handy-App ist er nur angefordert und am Gerät zu prüfen.

### 5.7 LD-07 Konflikt oder Warnung

Öffnet sich aus einem ⚠-Kennzeichen (Zelle, Zeile) und erscheint als `Notice` **im** Dialog LD-01/02/03,
bevor man speichert. Inhalt wie die Karte auf LS-12 (Art, Folge, Aktionen). Die Warnung verhindert
das Planen nicht (Ausnahme: Sender weg, Sendung vorbei). **Beim Start** entscheidet der Server: Ist das
Kontingent dann voll, wird die Aufnahme **abgelehnt**, und Profil und Hauptprofil bekommen eine Meldung
(Marco, 28.11.2026); in LS-08 erscheint sie unter «Nicht aufgenommen» mit Grund «Speicher des Kontos
war voll».

### 5.8 LD-08 Tag und Uhrzeit wählen

Liste der Tage (wie Tagesleiste) und Uhrzeitfeld (Stunden und Minuten, Schritt 15 Min.); «Springen».
TV: zwei Seitenmenüs nacheinander (Tag, dann Uhrzeit in 30-Min.-Schritten).

### 5.9 LD-09 Filterblatt (Handy)

`FilterSheet` (gebaut) mit Gruppe, Land, Sprache, Kategorie; «Anwenden», «Zurücksetzen». Esc/Zurück
schliesst ohne Änderung (wie Radio-Test `:191`).

### 5.10 LD-10 Senderwechsel bei Zeitversatz

Siehe 4.8 (auch für den Schalter, der die Rückfrage wieder einschaltet). Web als kleiner nicht-modaler Dialog über der Leiste (kein Fokusfang, Esc = bleiben); TV als
`TvToastHost`-Hinweis mit Zweitdruck-Regel.

### 5.11 LD-11 Aufbewahrung ändern

«Aufbewahren: (•) bis du löschst ( ) 7 ( ) 14 ( ) 30 ( ) 90 Tage ab Ende der Aufnahme». Bei Serien mit «behalte
N» zusätzlich «Diese Folge immer behalten (zählt nicht zu den 10)». Satz: «Abgelaufene Aufnahmen
löscht Slouchcat automatisch, weil du es so eingestellt hast.»

---

## 6. Neue Bauteile

Nur, wo nichts Bestehendes passt. Web in `web/src/ui` mit Story und Bildvergleich (Regel:
`e2e-storybook/components.spec.ts`), Handy in `android/app-mobile` bzw. `core/design`, TV in
`android/app-tv/.../ui`. «Erweitert» heisst: bestehendes Bauteil bekommt eine Variante.

| Nr. | Bauteil | Zweck | Varianten | Zustände | Wo |
|---|---|---|---|---|---|
| 6.1 | `ChannelRow` (neu) / `ProgramRow` (Variante) | Senderzeile mit Nummer, Logo, Name, Jetzt mit Fortschritt, Danach; Variante Sendungszeile mit Zeit | `full` (Computer), `compact` (Handy, Player-Liste), `tv` | normal, Fokus, läuft gerade (im Player), gestört, ohne EPG, Lieblingssender | LS-02, LS-03, LS-05, LS-07, LS-15 |
| 6.2 | `ChannelCard` (Erweiterung von `StationTile`) | Kachel mit Logo quer, Nummer, Jetzt-Titel, Fortschritt, Herz | Logo quer 16:9 (neu), quadratisch (Radio) | normal, Fokus, gestört, ohne EPG | LS-01, LS-02 Kacheln |
| 6.3 | `ProgramCard` (neu) | Sendung jetzt/gleich bzw. Aufnahme, 16:9 | `now` (Fortschritt), `upcoming` («ab 21:45»), `recording` (Wiedergabefortschritt, Aufbewahrung, Zustand) | Bild/ohne Bild (Logo), nimmt auf, unvollständig, fehlgeschlagen, neu | LS-01, LS-08, LS-14 |
| 6.4 | `ChannelZapList` (neu) | Senderliste über dem Bild mit Listenwahl | links (Web, TV), Blatt (Handy quer), unter dem Bild (Handy hoch) | offen, Fokus, laufender Sender, leer (Filter) | LS-07 |
| 6.5 | `LiveSeekBar` (neu, nutzt `SeekBar`-Spuren) | Zeitleiste in Wanduhrzeit: Einschaltpunkt, Live-Kante, Sendungsmarken, Stummel «nicht verfügbar»; Variante Aufnahme mit Lücken | `live`, `recording` | an Live, zeitversetzt, pausiert, gekürzt, ohne Timeshift (nur Anzeige) | LS-07, LS-09, LS-10 |
| 6.6 | `LiveIndicator` und `NowNextBanner` (neu) | «● LIVE» / «−12:30 · Zurück zu Live»; Info Jetzt/Danach | Pille; Banner Web/Handy/TV | live, versetzt, pausiert; mit/ohne EPG | LS-07 |
| 6.7 | `ChannelNumberEntry` (neu) | Anzeige der Zifferneingabe mit Vorschau | – | tippt, Treffer, kein Treffer | LS-07 Web und TV |
| 6.8 | `RecordingBadge` (neu, kleines Bauteil neben `Badge`) | Kennzeichen geplant ○, nimmt auf ●, Serie ●●, Erinnerung, Warnung, unvollständig, fehlgeschlagen | Symbol allein (Zelle), Symbol + Text | – | LS-01 bis LS-15 |
| 6.9 | `WeekdayPicker` (neu, auf `ChoiceChips` mit Mehrfachwahl) | Wochentage wählen | – | gewählt, Fokus | LD-02, LD-03 |
| 6.10 | `GuideGrid` (neu) | Programmraster Sender × Zeit, virtuell in beiden Richtungen, wandernder Fokus | Computer, Tablet (schmale Senderspalte), TV (`TvGuideGrid` in Compose) | lädt (Skeleton-Zellen), Lücken, Jetzt-Linie, Fokus, Kontextmenü | LS-04, Überlagerung 4.9 |
| 6.11 | Symbole in `web/src/ui/Icon.tsx` und `android/core/design/Icons.kt` | `record` (gefüllter Kreis), `recordSeries` (zwei Kreise), `reminder` (Glocke mit Uhrzeiger, verschieden von `bell` der Glocke), `calendar`, `clock` (fehlt im Web), `live` (Sendemast) | Strichstärke und Raster wie bestehende | – | überall |

**Wiederverwendet, ohne Änderung (gebaut):** `Row`, `RowList`, `VirtualList`, `SearchField`,
`FacetSelect`, `FilterSheet`, `ActiveFilters`, `ChoiceChips`, `ToggleToolbar`, `Tabs`, `DataTable`,
`DetailHeader`, `RoundAction`, `FactList`, `Chip`, `GenreChip`, `LinkCard`, `CollectionCard`,
`StorageMeter`, `ProgressBar`, `Notice`, `Skeleton`, `EmptyState`/`SystemState`, `Dialog`,
`ConfirmDialog`, `EditorDialog`, `Form`, `SelectField`, `RadioGroup`, `Switch`, `ResumeChoice`,
`PlayerChrome`, `PlayerPanel`, `VolumeControl`, `TrackPanels`, `InboxEntry`; Handy-App `MediaRow`,
`MediaCard`, `MediaListRow`, `ListRow`, `SwitchRow`, `SlouchcatSheet`, `SlouchcatChip`; TV `TvCard`,
`TvSideMenu`, `TvDialog`, `TvToastHost`, `focusKey`.

### 6.12 Neue Farb-Tokens (Vorschlag für `packages/design-tokens/tokens/color.json`)

Werte sind Vorschläge für das dunkle Thema (`bg.base #0b0c10`); der Bau prüft Kontraste mit
`colorTokens.test.ts`. Kein Hex im Code (Regel 9); Android bekommt sie über `SlouchcatTokens`.

| Token | Vorschlag | Zweck | Kontrast (Annahme, gegen `bg.base`) |
|---|---|---|---|
| `live.record.base` | `#ff5a52` | Aufnahme-Punkt, «nimmt auf» | ca. 6,3:1 |
| `live.record.on` | `#16080a` | Text auf gefülltem Aufnahme-Grund | ≥ 8:1 gegen `live.record.base` |
| `live.now-line` | `#ffd24a` | Jetzt-Linie, Zeitmarke der Achse | ca. 13:1 |
| `live.cell.current` | eine Stufe heller als `surface.2` | laufende Sendung im Raster | Rahmen zur Nachbarzelle ≥ 3:1 über `border.frame` |
| `live.cell.past` | zwischen `bg.base` und `surface.1` | vergangene Sendung; Text bleibt `text.primary`/`text.secondary` (≥ 8:1) | – |
| `live.cell.gap` | Streifen aus `surface.1` und `surface.3` | «Keine Programmdaten» | Streifen ≥ 3:1 untereinander, Text ≥ 8:1 auf beiden |

Warnung und Fehler nutzen die bestehenden `state.warning` und `state.danger`; der Fokus `state.focus-ring`.
Live-Anzeige «LIVE» nutzt `live.record.base` nur für den Punkt, damit «Live» und «Aufnahme» nicht
verwechselt werden: Die Pille sagt «LIVE» in Text, der Aufnahmeknopf trägt immer das Wort
«Aufnehmen»/«Nimmt auf». TV-eigene Masse (Zeilenhöhe Raster, Breite Senderspalte) als Tokens in
`tokens-tv/tv.json`.

---

## 7. Texte (Namensraum `live`)

Alle Texte in `web/src/locales/de.json`, `en.json`, bei ss-Wörtern und «Guillemets» auch `de-DE.json`
(ADR 0033). Für die Android-Apps kommt `live` in `android/strings-namespaces.txt`. Schlüssel sind
Vorschläge; Gliederung `live.<bereich>.<name>`.

| Schlüssel | Deutsch (Schweiz) | Englisch |
|---|---|---|
| `live.nav.title` | Live-TV | Live TV |
| `live.nav.count_other` | {{count}} Sender | {{count}} channels |
| `live.tabs.start / channels / guide / recordings / reminders` | Start · Sender · Programm · Aufnahmen · Erinnerungen | Start · Channels · Guide · Recordings · Reminders |
| `live.home.now` | Jetzt im Fernsehen | On now |
| `live.home.soon` | Gleich im Fernsehen | Coming up |
| `live.home.recent` | Zuletzt gesehen | Recently watched |
| `live.home.favorites` | Meine Sender | My channels |
| `live.home.genres` | Nach Genre | By genre |
| `live.channels.search` | Sender suchen | Search channels |
| `live.channels.group` | Gruppe | Group |
| `live.channels.allChannels` | Alle Sender | All channels |
| `live.channels.unavailable` | Gerade nicht erreichbar | Currently unavailable |
| `live.epg.none` | Keine Programmdaten | No programme data |
| `live.epg.noneButPlays` | Keine Programmdaten · Sender läuft trotzdem | No programme data · channel still plays |
| `live.epg.now` / `next` | Jetzt / Danach | Now / Next |
| `live.epg.from` | ab {{time}} | from {{time}} |
| `live.epg.remaining` | noch {{minutes}} Min. | {{minutes}} min left |
| `live.epg.past` | Vorbei. Slouchcat bietet keine verpassten Sendungen an. | This has ended. Slouchcat does not offer missed programmes. |
| `live.guide.jumpNow` | Jetzt | Now |
| `live.guide.today` / `tomorrow` | Heute / Morgen | Today / Tomorrow |
| `live.guide.primeTime` | Hauptabend | Prime time |
| `live.guide.searchProgram` | Im Programm suchen | Search the guide |
| `live.player.live` | LIVE | LIVE |
| `live.player.backToLive` | Zurück zu Live | Back to live |
| `live.player.behind` | {{offset}} zeitversetzt | {{offset}} behind live |
| `live.player.since` | seit {{time}} | since {{time}} |
| `live.player.notBeforeJoin` | Vor {{time}} nicht verfügbar | Not available before {{time}} |
| `live.player.nextChannel` / `previousChannel` | Nächster Sender / Vorheriger Sender | Next channel / Previous channel |
| `live.player.channelList` | Senderliste | Channel list |
| `live.player.noChannelNumber` | Kein Sender mit Nummer {{number}} | No channel number {{number}} |
| `live.player.loading` | {{channel}} wird geladen | Loading {{channel}} |
| `live.player.slow` | Dauert länger als üblich … | Taking longer than usual … |
| `live.player.reconnecting` | Verbindung wird wiederhergestellt … | Reconnecting … |
| `live.player.fallback` | Auf eine Ersatzquelle umgeschaltet. | Switched to a fallback source. |
| `live.errors.unreachable` | {{channel}} ist gerade nicht erreichbar. Slouchcat versucht es weiter. | {{channel}} is not reachable right now. Slouchcat keeps trying. |
| `live.errors.rightRevoked` | Live-TV ist für dieses Profil nicht mehr freigegeben. | Live TV is no longer enabled for this profile. |
| `live.errors.noTimeshift` | Anhalten und Zurückspulen sind für dieses Profil nicht freigegeben. | Pausing and rewinding are not enabled for this profile. |
| `live.errors.timeshiftUnavailable` | Zurückspulen ist gerade nicht möglich. | Rewinding is not possible right now. |
| `live.errors.notPlayable` | Dieser Sender lässt sich auf diesem Gerät nicht abspielen. | This channel cannot be played on this device. |
| `live.errors.gone` | Diesen Sender gibt es nicht mehr. | This channel no longer exists. |
| `live.errors.busy` | Der Server ist gerade ausgelastet. Versuche es gleich nochmals. | The server is busy. Please try again shortly. |
| `live.errors.sourceRefused` | Für diesen Sender ist gerade keine weitere Verbindung möglich. Versuche einen anderen Sender. | No further connection is possible for this channel right now. Try another channel. |
| `live.player.retuned` | Neu eingeschaltet | Tuned in again |
| `live.player.oldestGone` | Die älteste Minute ist weggefallen. Weiter ab {{time}}. | The oldest minute has been dropped. Continuing from {{time}}. |
| `live.zap.confirm` | Du schaust {{offset}} zeitversetzt. Beim Senderwechsel geht das verloren. | You are {{offset}} behind live. Switching channels discards it. |
| `live.zap.pressAgain` | Nochmals drücken zum Wechseln | Press again to switch |
| `live.rec.record` | Aufnehmen | Record |
| `live.rec.recording` | Nimmt auf | Recording |
| `live.rec.scheduled` | Aufnahme geplant | Recording scheduled |
| `live.rec.series` | Serie aufnehmen | Record series |
| `live.rec.plan` | Aufnahme planen | Schedule recording |
| `live.rec.edit` | Aufnahme ändern | Edit recording |
| `live.rec.padBefore` / `padAfter` | Vorlauf / Nachlauf | Start early / End late |
| `live.rec.keep` | Aufbewahren | Keep |
| `live.rec.keepUntilDeleted` | bis du löschst | until you delete |
| `live.rec.keepLast_other` | die letzten {{count}} Folgen | the last {{count}} episodes |
| `live.rec.episodesKnown` | Folgen werden erkannt. Schon aufgenommene Folgen werden übersprungen. | Episodes are recognised. Episodes already recorded are skipped. |
| `live.rec.episodesUnknown` | Folgen nicht identifizierbar: Wiederholungen werden mit aufgenommen. | Episodes cannot be identified: repeats are recorded too. |
| `live.rec.startNowLive` | Ab jetzt aufnehmen (live) | Record from now (live) |
| `live.rec.untilStopped` | Bis ich stoppe (höchstens {{hours}} Stunden) | Until I stop (at most {{hours}} hours) |
| `live.rec.startsNow` | Die Aufnahme beginnt jetzt ({{time}}), nicht am Anfang der Sendung. | Recording starts now ({{time}}), not at the beginning of the programme. |
| `live.rec.mine` | Meine Aufnahmen | My recordings |
| `live.rec.profiles` | Aufnahmen meiner Profile | My profiles' recordings |
| `live.rec.upcoming` / `seriesRules` / `recurring` | Termine / Serien / Wiederkehrend | Upcoming / Series / Recurring |
| `live.rec.state.done / incomplete / failed / rejected / running` | Fertig · Unvollständig · Fehlgeschlagen · Nicht aufgenommen · Läuft | Done · Incomplete · Failed · Not recorded · Recording |
| `live.rec.gaps_other` | {{count}} Lücken, zusammen {{minutes}} Minuten | {{count}} gaps, {{minutes}} minutes in total |
| `live.rec.reason.unreachable` | Der Sender war nicht erreichbar. | The channel was not reachable. |
| `live.rec.reason.quota` | Der Speicher des Kontos war voll. | The account's storage was full. |
| `live.rec.reason.serverDown` | Der Server lief zu dieser Zeit nicht. | The server was not running at that time. |
| `live.rec.reason.storage` | Auf dem Server war kein Speicher frei. | There was no free storage on the server. |
| `live.rec.reason.channelGone` | Den Sender gab es nicht mehr. | The channel no longer existed. |
| `live.rec.deletesOn` | Wird am {{date}} gelöscht | Will be deleted on {{date}} |
| `live.rec.quota` | Speicher des Kontos: {{used}} von {{total}} belegt | Account storage: {{used}} of {{total}} used |
| `live.warn.quota` | Für diese Aufnahme fehlt voraussichtlich Platz im Speicher des Kontos. | This recording will probably not fit into the account's storage. |
| `live.warn.overlap` | Überschneidet sich mit ‹{{title}}›. Beide werden aufgenommen. | Overlaps with ‘{{title}}’. Both will be recorded. |
| `live.warn.channelGone` | {{channel}} ist nicht mehr im Angebot. | {{channel}} is no longer available. |
| `live.warn.timeChanged` | Neue Zeit nach Programmänderung: {{from}}–{{to}}. | New time after a schedule change: {{from}}–{{to}}. |
| `live.reminder.set` | Erinnern | Remind me |
| `live.reminder.startsIn` | {{title}} beginnt in {{minutes}} Min. auf {{channel}} | {{title}} starts in {{minutes}} min on {{channel}} |
| `live.reminder.switchOn` | Einschalten | Watch now |
| `live.profile.block` | Live-TV | Live TV |
| `live.profile.liveTv` / `recordings` / `timeshift` | Live-TV / Aufnahmen / Timeshift | Live TV / Recordings / Timeshift |
| `live.profile.noAgeCheck` | Live-TV zeigt alles, was der Sender zeigt. Slouchcat prüft keine Altersfreigaben von Sendern oder Sendungen. | Live TV shows everything the channel broadcasts. Slouchcat does not check age ratings of channels or programmes. |
| `live.profile.capped` | Für dein Konto nicht freigeschaltet. Das kann der Server-Admin ändern. | Not enabled for your account. The server admin can change this. |
| `live.sample` | Beispieldaten, simulierte Wiedergabe | Sample data, simulated playback (nur Mockup) |

Englisch verwendet britische Schreibweise wie die bestehenden Texte (zu prüfen beim Bau gegen `en.json`).

---

## 8. Ausschlüsse in der Oberfläche

Damit kein Mockup sie aus Versehen andeutet: kein Knopf «Von vorne» / «Neu starten» bei laufenden
Sendungen; keine Mediathek, kein «Verpasst»; kein Bild-im-Bild, keine Vorschau mit laufendem Bild, kein
Mehrfachbild; kein Altersfilter, kein Jugendschutz-Hinweis je Sendung, keine Sperre nach EPG; keine
geteilten Aufnahmen, kein «Für alle Profile aufnehmen»; keine Suchwort-Aufnahme («alles mit ‹Federer›»),
keine Personen- oder Mannschaftsregeln; keine Werbeerkennung, keine KI-Vorschläge, keine
«Empfohlen für dich»-Reihe; keine Aufnahmen in Startseite, Bibliothek, Suche, Sammlungen, Downloads;
keine Qualitätswahl für Aufnahmen; keine Anbieter- oder Abo-Angaben; keine Filme oder Serien aus
Xtream-Bibliotheken.

---

## 9. Gestaltungsfragen (alle entschieden)

Erledigte oder in ein anderes Dokument gewanderte Fragen bleiben mit ihrer Nummer stehen. Alle Fragen sind
**entschieden am 28. November 2026** (`20`, Abschnitt «Deine Antworten vom 28. November 2026»); die Varianten
bleiben zur Nachvollziehbarkeit stehen, nicht gewählte heissen «verworfen».

**F-1 Vorgabe der Schalter beim Anlegen eines Profils und beim Start von Live-TV.** → `20` E-28-09;
**entschieden am 28. November 2026: (a) mit (i)** (`03` F-1): Profile mit Altersgrenze ab Werk aus (`03`
DR-01), Profile ohne Altersgrenze an, Konten aus; bei der Einführung alle Konten mit der Rolle Administrator an.
Umgesetzt in 1.3.

**F-2 Live-TV auf der Startseite der App.** → `20` erledigt (Anhang A). **Erledigt durch `03` DR-23:** keine Live-TV-Reihe auf der
Startseite (LS-26).

**F-3 Live-TV in der allgemeinen Suche.** → `20` E-28-23; **entschieden am 28. November 2026: (a)** (`03`
F-5): Programmsuche nur im Live-TV-Bereich, weil die allgemeine Suche altersgefiltert ist (`02` A-2). LS-24
bleibt unverändert. Verworfen ist (b), ein eigener Abschnitt in der allgemeinen Suche.

**F-4 Was das Hauptprofil bei Profilen mit Altersgrenze ausser den Aufnahmen sieht.** → `20` E-28-43;
**entschieden am 28. November 2026: (B)**, wie empfohlen und abweichend von der früheren Vorgabe (A).
Festgelegt war schon «sehen, löschen, abspielen» der Aufnahmen (E-3, `03` DR-02). Dazu sieht das Hauptprofil
die geplanten Termine und Regeln dieser Profile **nur lesend** (`03` LTV-009.13), und das Profil bekommt eine
Meldung in seiner Glocke, wenn das Hauptprofil eine seiner Aufnahmen löscht (`03` LTV-009.14). Verworfen sind
(A) nur Aufnahmen und (C) geplante auch abbrechen und ändern. Umgesetzt in LS-14 und LS-23.

**F-5 Wiedergabefortschritt, wenn das Hauptprofil eine Aufnahme eines Profils abspielt.** → `20` erledigt (Anhang A). **Erledigt durch
`03` DR-21 und `11` 6.3:** kein Fortschritt, weder beim Profil noch beim Hauptprofil (LS-10).

**F-6 Wohin Erinnerungen und Aufnahme-Meldungen gehen.** → `20` E-28-22; **entschieden am 28. November
2026: (a)** (`03` F-3): Posteingang des Profils (Glocke) und Kanäle des Kontos mit Profilpräfix, PIN-Profile
ohne Titel nach DR-05. Bei gemeinsamer E-Mail sehen andere Profile, dass eine Erinnerung kam; der Schalter
«Titel und Sender in Meldungen nach aussen nennen» (LS-22, `12` SM-56) ist ab Werk aus.

**F-7 Bedienung des TV-Players mit Steuerkreuz.** → `20` E-28-57; **entschieden am 28. November 2026:
(A)**. OK = Bedienleiste, ← = Senderliste links, → = Info, ↑/↓ ohne sichtbare Bedienung = Sender ±, Pause über
die Pausetaste (wie verbreitete Live-TV-Apps; **so ist das TV-Mockup gebaut**). Spulen bleibt in der
Bedienleiste mit ←/→. Verworfen ist (B), die Bedienung wie im Videoplayer (OK = Pause, ←/→ spulen,
Senderwechsel nur über Liste, Kanaltasten und Ziffern). Mit E-28-01 (c) gilt das ab der ersten Stufe (4.13).

**F-8 Altersangaben der Programmdaten anzeigen?** → `20` E-28-28; **entschieden am 28. November 2026: (A)**:
nie anzeigen, weil Slouchcat sie nicht prüft und die Anzeige Schutz vortäuschen könnte. Verworfen ist (B),
die Anzeige als reine Information. Gefiltert wird nicht (LTV-015).

**F-9 Rückfrage beim Senderwechsel aus dem Zeitversatz.** → `20` E-28-38; **entschieden am 28. November
2026: (B)**: erst ab 60 s Abstand zu Live oder bei Pause, mit «Nicht mehr fragen» (4.8, LD-10). Verworfen sind
(A) immer fragen und (C) nie fragen. Stufe 4 (`18` 4.7).

**F-10 Was mit bestehenden Aufnahmen geschieht, wenn das Recht «Aufnahmen» wegfällt.** → `20` E-28-41;
**entschieden am 28. November 2026: (a)** (`03` F-7): Vorhandene Aufnahmen sind für das Profil 404 und
bleiben gespeichert; Planungen ruhen; eine laufende Aufnahme endet und bleibt als «abgebrochen (Recht
entzogen)». Freigeben von Speicher geht über das Hauptprofil (`03` DR-03) oder nach Rückgabe des Rechts. Hat
das Konto gar kein Live-TV mehr, erreicht das Hauptprofil nach Ausnahme A-12 weiter Liste, Belegung und
Löschen, nicht das Abspielen (entschieden am 28. November 2026, E-28-42 (a), `08` F-1; LS-14).

**F-11 Sendungsbilder im Raster.** → `20` E-28-27; **entschieden am 28. November 2026: (A)**: im Raster nie
Bilder, nur Text (ruhig, schnell); Bilder in Fokus-Vorschau, Karten und Detailseite. Verworfen ist (B), kleine
Bilder in breiten Zellen.

**F-12 Live-TV-Eintrag in der Web-Navigation.** → `20` E-28-16; **entschieden am 28. November 2026: (B)**,
abweichend von Vorgabe und Empfehlung (A): ein Eintrag im Band «Meine Medien» der Seitenleiste wie Webradio
**und** zusätzlich ein Eintrag oben neben Start und Suche, beides nur bei wirksamem Recht (`03` DR-23; 1.1,
LS-20). Verworfen ist (A), der Eintrag nur in «Meine Medien». **Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026
bestätigt (`20` NF-7):** Der obere Eintrag hängt nur am Recht; blendet der Administrator Live-TV im Band «Meine
Medien» aus (LA-26), bleibt der obere Eintrag stehen.

**F-23 Zusätzliche Felder für Serien- und wiederkehrende Aufnahmen.** → `20` E-28-53; **entschieden am
28. November 2026: (B)**, abweichend von der früheren Vorgabe (A) (Sammelantwort, wie empfohlen). Der Auftrag
verlangt (LTV-008) Serienaufnahmen, wiederkehrende Aufnahmen, Vor- und Nachlauf, Aufbewahrung und das
Erkennen schon aufgenommener Folgen «sofern zuverlässig identifizierbar». Das deckt `11` ab. Dazu kommen nach
(B) Zeitfenster und Wochentage als Filter einer **Serienregel** und «nur Erstausstrahlungen», das nur wirkt,
wo die Programmdaten `previously-shown` liefern (`03` LTV-008.28, `11` 2.1, `07` 3.9; LD-02, Stufe 6). Es
bleibt ein vom Profil gewählter Filter, kein Suchwort (Ausschluss «suchwortbasierte Aufnahmen» bleibt
unberührt).
- **(A) Ohne diese Felder, wie `11` Fassung 3** (verworfen). Eine Serienregel nimmt jede Ausstrahlung mit
  gleichem Titel auf dem gewählten Sender oder allen Sendern auf.
- **(B) Mit Zeitfenster und Wochentagen für Serien** (und «nur Erstausstrahlungen», nur wo die
  Programmdaten «neu» oder «schon gezeigt» angeben) (**gewählt**). Das Profil kann «Tatort, nur Sonntag 20:00
  bis 22:30» sagen und so Wiederholungen ohne Folgenkennung ausschliessen.
- **(C) wie B, dazu ein Ende der wiederkehrenden Aufnahme** («am Datum» oder «nach N Aufnahmen»)
  (verworfen). Das Profil beendet eine wiederkehrende Aufnahme von Hand (LD-03).

Der Schalter «Folgen nicht doppelt aufnehmen» ist nicht Teil von (B) und entfällt; die Erkennung schon
aufgenommener Folgen wirkt immer, wo sie zuverlässig ist (`11` 2.4, 14.1a).

## 10. Abdeckung des Auftrags

| Auftrag | Stelle |
|---|---|
| LTV-014 Start: Aktuell im Fernsehen | LS-01 Reihe «Jetzt im Fernsehen» |
| LTV-014 Start: Demnächst | LS-01 «Gleich im Fernsehen» |
| LTV-014 Start: Zuletzt angesehene Sender | LS-01 «Zuletzt gesehen» |
| LTV-014 Start: Persönliche Senderfavoriten | LS-01 «Meine Sender», LS-03 |
| LTV-014 Start: Sendungen nach Genre | LS-01 «Nach Genre» → LS-05 |
| LTV-014 Start: Einstieg Programmzeitschrift, eigene und geplante Aufnahmen | LS-01 Einstiege, Reiterleiste 1.1 |
| LTV-014 Senderübersicht: Logos, Nummern, Namen, aktuelle/nächste Sendung, Fortschritt | LS-02, `ChannelRow` 6.1 |
| LTV-014 Senderübersicht: Gruppen, Filter, Suche, Favoriten | LS-02 Werkzeugleiste, LS-03 |
| LTV-014 Programmzeitschrift: tabellarisch, Sender vertikal, Zeit horizontal, Zeitmarkierung | 4.1 |
| LTV-014 Programmzeitschrift: Navigation Tage und Uhrzeiten | 4.1 Werkzeugleiste, LD-08, Tasten |
| LTV-014 Programmzeitschrift: aktuelle und zukünftige Sendungen, Details | 4.1, LS-06 |
| LTV-014 Programmzeitschrift: Aufnahmeplanung, Serienaufnahme, Erinnerung | 4.1 Kontextmenü, Tasten R/E, LD-01/02/05 |
| LTV-014 Sendungsdetails: Titel, Beschreibung, Sender, Bilder, Start/Ende, Dauer, Genre | LS-06 |
| LTV-014 Sendungsdetails: laufende Sendung abspielen, Aufnahme/Serie planen, Erinnerung | LS-06 Rundknöpfe |
| LTV-014 Player: Wiedergabe, Pause, Timeshift, zurück, vor, Live-Indikator, zurück zu Live | 4.5–4.7 |
| LTV-014 Player: Senderwechsel im Player | 4.8, 4.9, `ChannelZapList` |
| LTV-014 Player: aktuelle und kommende Sendung | 4.10 `NowNextBanner` |
| LTV-014 Player: Aufnahme starten | 4.10, LD-04 |
| LTV-014 Player: Audio, Untertitel, Qualität, Vollbild | 4.10 |
| LTV-014 Player: verständliche Lade- und Fehlerzustände | 4.11, 4.12 |
| LTV-014 Meine Aufnahmen: privat, laufend, abgeschlossen, fehlgeschlagen, Fortschritt, Wiedergabe, Löschen, Aufbewahrung | LS-08, LS-09, LS-10, LD-06, LD-11 |
| LTV-014 Geplante Aufnahmen: Einzel, Serie, wiederkehrend, Bearbeiten, Abbrechen, Konflikte, Vor-/Nachlauf, Zeitpunkt, Zustand | LS-11, LS-12, LD-01–03, LD-06 |
| LTV-014 Desktop, Smartphone, Tablet, Android TV, Google TV | je Seite «Geräte»; 1.1; 4.2, 4.3, 4.5 |
| LTV-014 Fire TV | Nicht-Ziel, nicht betrachtet; Abweichung vom Auftrag auf Marcos Wort (E-28-60, 28. November 2026); 1.1 |
| LTV-014 Smartphone, Tablet mit Safari/iPhone/iPad | gebaut wie die übrigen Browser, nicht geprüft, nicht zugesagt (E-28-12 (b)); V-3 wird nachgeholt, wenn ein Gerät da ist; 1.1 |
| LTV-014 und LTV-004 Untertitelauswahl | 4.10 Tabelle je Client und Stufe; entschieden (E-28-56 (a) mit (i), bedingt (b)); im Browser und für Teletext erst ab Stufe E erfüllt, ausser (b) zieht Teletext vor Stufe 1a |
| LTV-014 kein neues Designsystem | Grundsatz 8, Abschnitt 6 |
| LTV-005 Programmsuche, Erinnerungen, Aufnahme aus EPG, unvollständige Daten ehrlich, Ausfall stoppt TV nicht | LS-05, LS-13, 4.1, 4.4, Grundsatz 4 |
| LTV-007 Timeshift ab Einschalten, pausieren, zurück, vor, zu Live, Senderwechsel löscht, nicht vor Einschalten | 4.6, 4.7, 4.8, LD-10 |
| LTV-008 Sofort, geplant, aus EPG, manuell, Serie, wiederkehrend, Vor-/Nachlauf, Episoden erkennen «sofern zuverlässig», Fristen, Konflikte, EPG-Anpassung, Übersichten laufend/geplant/fertig/fehlgeschlagen, Wiedergabe, Löschen, unvollständig verständlich | LD-01–04 (Felder nach `11` 1 und 2; Zeitfenster, Wochentage, «nur Erstausstrahlungen» nach E-28-53 (B)), LS-08–12, LD-11; Höchstzahl gleichzeitiger Aufnahmen als K-3 (E-28-49 (B)) |
| LTV-009 privat je Profil, eigener Fortschritt, eigene Löschung, Kontingent je Konto | Grundsatz 3, LS-08 Speicherleiste (20 GB ab Werk, Überlauf nach E-28-46 (a)), LS-10 (Fortschritt nach `03` DR-21), LS-14 (Planungen lesend, E-28-43 (B)), LS-23 (Meldungen nach LTV-009.14, .15) |
| LTV-010 Fast Zapping in der Bedienung, Favoriten, Zielzeiten | 4.8 Zapping-Liste und Bremse, 4.11 Ladeschwellen, 4.10 Umwandlung im Browser |
| LTV-012 Rechte Konto und Profil, nie mehr als das Konto | 1.3 |
| LTV-015 Freigabe durch Hauptprofil, keine Altersprüfung, unsichtbar ohne Freigabe, Aufnahmen von Kinderprofilen | 1.3 (`03` DR-01), Grundsatz 1–2, LS-14 (`03` DR-02, DR-03, A-12), F-4, F-8 |
| LTV-016 ein Sender je Player; mehrere Geräte im Rahmen der Grenzen | Grundsatz 6, 4.9, 4.5 «Hintergrund», 4.12 Grenzen |
| 13.1 Startseite, Senderübersicht, Sendergruppen, Favoriten | LS-01, LS-02 (Gruppe), LS-03 |
| 13.1 Programmzeitschrift, Sendungsdetails | LS-04, LS-06 |
| 13.1 Live-Player, Senderwechsel im Player, Timeshift-Bedienung | LS-07, 4.5–4.9 |
| 13.1 Sofortaufnahme, geplante Aufnahme, Serienaufnahme | LD-04, LD-01, LD-02 |
| 13.1 Meine Aufnahmen, geplante Aufnahmen, Aufnahmekonflikte | LS-08, LS-11, LS-12 |
| 13.1 Sendungserinnerungen | LS-13, LD-05 |
| 13.1 Leere, Lade-, Fehlerzustände | Zustandstabelle Abschnitt 2, je Seite, 4.11, 4.12 |
| 13.3 Hauptnavigation, Profilverwaltung, Kinderprofil-Einstellungen | LS-20, LS-21 (1.3) |
| 13.3 weitere betroffene Seiten (Zuschauer) | LS-22 bis LS-26 |
| 13.4 realistische Beispieldaten, erkennbar simuliert | 0.1 (abgeglichen mit dem Mockup) |
| 13 Abgleich mit den gebauten Mockups | Abschnitt 11 |
| LTV-021 Stufen | Spalte «Stufe» in 1.2 und 2, Dialogliste; jede Stufe in allen drei Clients (E-28-01 (c)) |
| 16 Ausschlüsse | Abschnitt 8 |

---

## 11. Abweichungen der Mockups (Entscheid je Abweichung)

Grundlage: `19-mockups.md` Abschnitt 6. «Nachgezogen» heisst: dieses Dokument folgt dem Mockup.

| Abweichung (`19` 6) | Entscheid | Stelle |
|---|---|---|
| LS-21: Hinweis «zeigt alles» nur bei Profilen mit Altersgrenze | entspricht diesem Dokument | 1.3 |
| LS-15: auch künftige Lücken ohne Programmdaten haben «Zeit aufnehmen» | nachgezogen | 3.15 |
| LS-25, LD-10, LD-09, Ausblenden nach 4 s | entspricht diesem Dokument | 1.2, 5.10, 5.9, 4.5 |
| Programm-Überlagerung zeigt Details künftiger Sendungen als Seitenleiste | nachgezogen | 4.9 |
| «Recht entzogen» mit eigener Adresse im Mockup | nur Mockup; im Produkt Fehlerbild im Player, danach 404 | 4.12 |
| LS-14: geplante Termine nur als Zahl | Mockup zieht nach: geplante Termine und Regeln als lesende Liste (E-28-43 (B), F-4; Abschnitt 13) | 3.14 |
| TV: OK zeigt die Bedienleiste, ← die Senderliste | entspricht diesem Dokument: Variante A ist entschieden (E-28-57 (A), F-7) | 4.13, F-7 |
| TV: Senderliste folgt der Herkunftsliste, Favoriten nur mit Herz | nachgezogen | 4.5 |
| TV: «2 h»-Knöpfe im Raster | nachgezogen | 4.3 |
| TV: kein LD-09; LS-21, LS-23, LS-24, LS-26 minimal | entspricht diesem Dokument | 3.2, 1.2 |
| Handy: «Programm» im Player als Blatt | nachgezogen | 4.9 |
| Handy: «Details» im Player beendet die Wiedergabe | entspricht Grundsatz 6 | 4.9 |
| alle: Ladezeiten verkürzt | nur Mockup | 4.11 |
| (nicht in `19` 6) LD-04 mit festen Dauern 30 Min./1 Std. | **im Mockup anders**, weil vor dem Abgleich mit `11` gebaut; die Dauern gehören nicht zum Umfang und fallen im Mockup weg | 5.4 |
| (nicht in `19` 6) LD-02 mit Zeitfenster, «nur Erstausstrahlungen», «nach Titel/ähnlich» | Zeitfenster, Wochentage und Erstausstrahlung entschieden (E-28-53 (B), F-23); «ähnlich», «angesehene zuerst» und «Folgen nicht doppelt aufnehmen» gestrichen; Mockup nachzuziehen | 5.2 |
| (nicht in `19` 6) LD-05 mit Stufen 2 und 10 Minuten | im Mockup anzugleichen an `03` DR-08 (0, 5, 15, 30) | 5.5 |

---

## 12. Änderungen gegenüber der vorigen Fassung

Fassung 1 → 2 (Konsolidierung 1, 28. November 2026):

- **Kopf und Rahmen:** massgebliche Quellen genannt; Spalte «Stufe» für jede Seite und jeden Dialog nach
  `18` 4.3 bis 4.13; Reihenfolge der Clients nach `18` 5 und `03` F-6 (Koordinator).
- **Zahlen nach `04` 14:** Timeshift-Werksvorgabe 60 Minuten (Beispielinstanz 2 Stunden), Deckel mit
  Kürzung bis höchstens 5 Minuten, Ladeschwellen 0,5 / 3 / 15 Sekunden mit Herkunft, Stillstand 10 Sekunden,
  Wiederverbindungsleiter, Bremse beim Umschalten (`RUECKMELDUNGEN` 10/11 Nr. 1; `17`; Koordinator).
- **LD-02 und LD-03 an `11` angeglichen:** «ähnliche Titel», «nach Serienkennung oder Titel», «Angesehene
  zuerst» und der Schalter gegen doppelte Folgen gestrichen; Folgenerkennung als Anzeige mit Option für
  unsichere Angaben; wiederkehrend mit Beginn und Dauer, Vorlauf 0, Ende nur durch das Profil; Zeitfenster,
  Wochentage, «nur Erstausstrahlungen» und ein Ende der Wiederholung als Vorschlag hinter **neuer Frage
  F-23** (`11` 14.1a, O-6; `07` W-10, W-11; Nachtrag des Koordinators).
- **LD-04:** nur «bis Sendungsende» und «bis ich stoppe» (`11` 1); Knopf «Ab jetzt aufnehmen (live)» bei
  Zeitversatz (`10` 7, F-1 dort).
- **LD-05 und LS-13:** Vorlauf der Erinnerung 0, 5, 15, 30 Minuten nach `03` DR-08 (`07` W-2; Rückmeldung
  aus `09`); Kanäle nach `03` F-3; PIN-Profile nach DR-05.
- **LS-10, LS-14:** kein Fortschritt beim Abspielen durch das Hauptprofil (`03` DR-21, `07` W-20); Löschen
  ohne Recht, Abspielen nur mit eigenem Live-TV (DR-03); Zugang auch aus der Profilverwaltung (DR-02).
- **LS-12:** Konflikte K-1 bis K-6 aus `11` 4.1, Überschneidung ausdrücklich kein Konflikt, Aufnahmen
  zählen nicht zu den Stream-Grenzen (DR-11, DR-12).
- **LS-22:** drei Ereignisarten statt vier (`07` W-21). **LS-24:** nach `03` F-5. **LS-05:** keine Suche
  in der Beschreibung in Stufe 2 (`08` W-26).
- **Player:** Hintergrund und Bildschirm aus beenden die Sitzung in den Apps (`04` 10.3); Umwandlung von
  HEVC und AC-3 im Browser im Qualitätsmenü und in der Ladezeit sichtbar (`05` 5.3); neue Fehlerbilder
  «Quelle lehnt weitere Verbindung ab» und «sofort beendet» (`04` 5.3, T-29); Pause nach Fensterverlust an
  den neuen Fensteranfang (`10` 5).
- **Zuletzt gesehen:** 20 Sender (DR-15). **Deaktivierte und verschwundene Sender** unsichtbar (DR-16).
- **Fragen:** F-2 und F-5 erledigt; F-1, F-3, F-6, F-10 verweisen auf `03`; F-12 auf die Auslegung von
  DR-23 eingeengt; F-7 nennt das Mockup als Variante A; neu F-23.
- **Mockups:** Abschnitt 11 mit einem Entscheid je Abweichung (`19` 6).
- **Beispieldaten** an das Mockup angeglichen (Belegung 82 / 56,7 / 3,3 GB in 31 Aufnahmen).
- Restebereinigung nach Konsolidierung 1: Fragen mit Verweis auf `20` (Zuordnung im Anhang von `20`).

---

## 13. Mockup zieht nach

Was sich an den Seiten sichtbar ändert und im Mockup (`19`) nachzuziehen ist:

- **Player im Browser:** Knopf «Untertitel» ausgegraut mit Hinweis bis Stufe E; Teletext-Sender mit eigenem
  Hinweis in allen Clients (4.10).
- **Player, Ladezustand:** Grund des Zustands «startet» nach 3 s; Fehlerbild erst auf Meldung des Servers
  (4.11).
- **Neue Fehlerbilder:** «Umwandlung nicht verfügbar»; «ausgelastet» nur noch, wenn auch kein ungeschauter
  Dauersender weichen kann (E-28-30 (a)); deaktivierter Sender läuft weiter (kein Fehlerbild mitten in der
  Wiedergabe) (4.12).
- **Pause:** Hinweis «zu lange angehalten, neu gestartet» nach 15 Minuten ohne Abruf (4.7).
- **Apps im Hintergrund:** Sitzung endet nach 30 s, `toast` «Neu eingeschaltet» bei der Rückkehr (4.5).
- **LS-14 ohne eigenes Live-TV-Recht:** über die Profilverwaltung erreichbar, nur Liste, Belegung und Löschen,
  ohne «Abspielen» (A-12, E-28-42 (a); 3.14).
- **LS-14:** geplante Termine und Regeln der Profile nur lesend, Zahl «2 geplant» in der Kopfzeile bleibt
  (E-28-43 (B); 3.14). LS-23 mit den Einträgen «Anna hat ‹…› gelöscht.» und «Deine PIN wurde vom Hauptprofil
  geändert» (E-28-43 (B), E-28-63 (b)).
- **Web-Navigation:** zusätzlicher Eintrag «Live-TV» oben neben Start und Suche (E-28-16 (B); 1.1).
- **LD-02:** Zeitfenster, Wochentage und «nur Erstausstrahlungen» als echte Felder, nicht mehr kursiv als
  Vorschlag; kein Schalter «Folgen nicht doppelt aufnehmen» (E-28-53 (B); 5.2). **LD-03:** kein Ende der
  Wiederholung (5.3).
- **LS-08:** Zustand «über dem Kontingent» nach einer zu Ende gelaufenen Aufnahme (E-28-46 (a); 3.8);
  Beispielinstanz mit 200 GB, Werksvorgabe 20 GB (E-28-39; 0.1).
- **LS-09 und Player:** Hinweis auf Spuren der Quelle ausserhalb des Hauptstroms (E-28-44 (a); 3.9, 4.10).
- **Clients:** jede Seite in Web, Handy-App und TV-App in der Stufe, die sie nennt (E-28-01 (c)); kein Hinweis
  auf Fire TV (E-28-60 (b)).
- **LS-22:** Schalter «Titel und Sender in Meldungen nach aussen nennen» (ab Werk aus, für Profile mit PIN nie; `12` SM-56).
- **Aus der Konsolidierung 1, noch offen im Mockup:** LD-04 ohne feste Dauern, LD-05 mit 0/5/15/30 Minuten,
  LD-02 ohne «ähnliche Titel» und «Angesehene zuerst» (Abschnitt 11).

## 14. Änderungen gegenüber Fassung 2

Fassung 2 → 3 (Schlussbereinigung nach Review 4, 5, 6; 29. November 2026):

- Kopf: Grundregel «ohne Antwort gilt die wortlauttreue Vorgabe»; `04` Fassung 4 und `12` Fassung 3 als massgeblich;
  jede Frage mit Verweis `20` E-28-nn und Vorgabe bis zur Antwort (Koordinator, RG-01, RG-04).
- Grundsatz 1: Ausnahme A-12 und feste Reihenfolge der Prüfungen (`12` 1.1, 9.3; RT-09, RT-12).
- 1.1: Fire TV «berücksichtigt», Safari/iPhone/iPad «vorgesehen, ungeprüft ohne Gerät» als Auslegungen des
  Koordinators (RG-08; Review 4, Tabelle LTV-014).
- 3.14: Hauptprofil ohne eigenes Live-TV-Recht erreicht LS-14 (A-12).
- 4.5: Hintergrund der Apps nach 30 s (`04` 14.4).
- 4.7: Schauzeit nach dem, was der Server ausliefert; Sitzungsende nach 15 Minuten ohne Abruf (`12` SM-50, RT-04).
- 4.10: Untertitel je Client und Stufe ehrlich, Teletext in keinem Client vor Stufe E (RG-05, `16` Matrix E);
  Umwandlung nur mit Sperre, lange Bildgruppen (RT-01, `05` 3.6).
- 4.11: drei Startfristen, Gesamtfrist 90 s, Zustand «startet» mit Grund, Stillstand bei HLS (`04` 14.1, 15.3).
- 4.12: «Umwandlung nicht verfügbar»; «ausgelastet» bei Dauersendern, die nicht weichen (RG-02); T-29 mit
  12 Stunden und «Quelle entfernt oder geändert» innert 5 s (RB-05, RT-06).
- Abdeckung: Zeilen zu Fire TV, Safari/iPhone/iPad und Untertitel neu.
- Abschnitt 13 «Mockup zieht nach» neu.
- Letzte Angleichung: F-4 mit Vorgabe (A) ohne Zahl (`20` E-28-43); A-12 nur als Variante (`20` E-28-42); LS-22 mit dem Schalter «Titel und Sender in Meldungen nach aussen nennen» (`12` SM-56); Abschnitt 13 ergänzt.

## 15. Änderungen gegenüber Fassung 3

Fassung 3 → 4 (28. November 2026): Nachzug der Antworten E-28-01, -04, -07, -09, -12, -16, -22, -23, -27, -28,
-30, -35, -37, -38, -39, -41, -42, -43, -44, -46, -47, -49, -52, -53, -56, -57, -60, -63, -65. Konzept weiter nicht
freigegeben, keine Baufreigabe; nichts gebaut.

- Kopf: Grundregel «ohne Antwort gilt die Vorgabe» ersetzt durch den Stand «alle Fragen entschieden»; `04`
  Fassung 5 und `12` Fassung 4 als massgeblich. Stufen: jede Stufe in Web-App, TV-App und Handy-App
  (E-28-01 (c)); die Sammelstufe der Handy-App entfällt.
- Grundsatz 1: Ausnahme A-12 gilt (E-28-42 (a)); Planungen ruhen bei Entzug (E-28-41 (a)).
- 1.1 und LS-20: Live-TV in «Meine Medien» und oben neben Start und Suche (E-28-16 (B), abweichend von der
  früheren Vorgabe). Fire TV Nicht-Ziel und nicht betrachtet (E-28-60 (b), Abweichung vom Auftrag auf Marcos
  Wort). Safari, iPhone, iPad gebaut, nicht geprüft, nicht zugesagt (E-28-12 (b)).
- 1.2: LS-21 und LS-23 mit der Meldung beim PIN-Ersatz (E-28-63 (b), `03` LTV-009.15, `12` SM-57) und der
  Meldung beim Löschen durch das Hauptprofil (E-28-43 (B), LTV-009.14); LS-22 Kanäle (E-28-22 (a)); LS-24
  ohne Änderung (E-28-23 (a)); LS-25 (E-28-65 (a)). 1.3: Werkseinstellung (E-28-09 (a) mit (i)).
- 0.1: Kontingent der Beispielinstanz 200 GB, Werksvorgabe 20 GB (E-28-39).
- 3.8: Überlauf des Kontingents (E-28-46 (a)). 3.9 und 4.10: Spuren ausserhalb des Hauptstroms ehrlich
  angezeigt (E-28-44 (a), bedingt (b)). 3.11: Filter der Serienregel in der Zeile (E-28-53 (B)), E-28-52 (a).
  3.12: K-3 mit der Höchstzahl gleichzeitiger Aufnahmen (E-28-49 (B), LTV-008.27). 3.14: Planungen lesend und
  Meldung beim Löschen (E-28-43 (B), LTV-009.13, .14), A-12 (E-28-42 (a)), Altersgrenze (E-28-07).
- 4.1: keine Bilder im Raster (E-28-27 (A)). 4.4: keine Altersangaben (E-28-28 (A)). 4.7: Rückspulgrenze
  (E-28-35 (a)). 4.8: Rückfrage (E-28-38 (B)). 4.10: Untertitel (E-28-56 (a) mit (i), bedingt (b)), Umwandlung
  nur mit Sperre (E-28-04 (b)). 4.12: «ausgelastet» nur noch, wenn auch kein ungeschauter Dauersender weichen
  kann (E-28-30 (a), Abweichung vom Auftrag auf Marcos Wort zu LTV-002). 4.13: TV-Player (E-28-57 (A)).
- LD-01 Frist (E-28-47 (a)); LD-02 Zeitfenster, Wochentage, «nur Erstausstrahlungen» als Felder, Schalter
  «Folgen nicht doppelt aufnehmen» entfällt; LD-03 ohne Ende der Wiederholung (E-28-53 (B)); LD-04 Sofortaufnahme
  im Zeitversatz ab jetzt (E-28-37 (a)); LD-05 (E-28-22 (a)).
- Abschnitt 9 heisst «Gestaltungsfragen (alle entschieden)»; F-1 bis F-12 und F-23 mit Antwort. Abschnitte 10,
  11 und 13 nachgezogen. Keine Seite und kein Dialog neu, keine Kennung umnummeriert.
- **Nach Review 8** (`anhang/reviews/review-8-nachzug-antworten.md`): LS-21: beim PIN-Ersatz endet die
  Profilwahl, nicht die Anmeldung, die Clients zeigen wieder die Profilauswahl (RN-06); «App-Ausgaben dürfen kurz
  nach dem Server-Release folgen» (Einleitung und Abschnitt 2) – beides als «Festlegung des Koordinators beim Nachzug, von Marco zu bestätigen» (RN-10).

## 16. So gebaut: «Noch nicht freigegeben» (Stufe 3, 30. November 2026)

Nachtrag nach dem Bau, Zweig `claude/live-tv-empfang`, Vertrag 1.50.0. **Anlass:** Marcos Fund auf dev am
30. November 2026: Bei einer Quelle, deren Einträge auf noch nicht bestätigte Ziele im Heimnetz zeigen, standen alle
Sender auf «Gestört». Dieses Dokument kannte dafür keinen Zustand; `12` 4.5 und `15` LA-04, LA-05 kennen
«Ziel im Heimnetz nicht freigegeben» nur in der Verwaltung. **Alles in diesem Abschnitt ist Auslegung der
Bau-Session, nicht Marcos Wort.** Die Regeln des Servers stehen in ADR 0050 (Nachtrag nach den Reviews der Stufe 3).

**Zustand:** Zeigen alle vorhandenen Ströme eines Senders auf ein Ziel, das nicht bestätigt ist
(`local_not_allowed`), ist er für Zuschauer `not_permitted` (`LiveChannelState`), und ein Start endet mit
`live_channel_not_permitted`. Das ist kein Ausfall: kein «Gestört», keine Ausfallmeldung. Ein Sender mit einem
gesperrten und einem laufenden Strom bleibt schaubar und zeigt nichts davon.

**Darstellung, in Web, TV-App und Handy-App gleich:** ein Schloss ohne Warnfarbe und das Wort «Noch nicht
freigegeben»; wo Platz ist, dahinter «Gilt für alle Profile. Der Server-Admin kann das ändern.» Der Punkt «·»
zwischen Wort und Satz beginnt nie eine Zeile. Wo nur Zeichen und Wort Platz haben, sagt die Ansage den Satz mit.
«Gestört» bleibt ein eigener Zustand mit Warnpunkt. Einschalten bleibt überall möglich; der Player zeigt dann den
Fehler aus 4.12. Bei einem gesperrten Sender entfallen «Läuft», die Restminuten und der Fortschritt; die Zeiten
der Sendung bleiben. Der Zustand gilt für jede Sendung, die noch nicht vorbei ist, auch für künftige; «Gestört»
steht wie bisher nur bei der laufenden.

| Stelle | So gebaut |
|---|---|
| 3.1 LS-01 | Karten und Kacheln zeigen Schloss und Wort; am TV auch die Karten «Gleich im Fernsehen» und die Vorschau der fokussierten Karte. |
| 3.2 LS-02 | Zeile und Kachel zeigen den Zustand dort, wo sonst «Gestört» steht; die Handy-App auch im Raster ab 700 dp (Zeichen unter dem Logo). |
| 3.5 LS-05, 3.6 LS-06 | Treffer der Suche und Details zeigen den Zustand. In den Details der Apps ist «Einschalten» zweitrangig, am TV liegt der erste Fokus auf «Senderprogramm» (ohne Senderprogramm auf «Erinnern»). Zeilen der Suche, der Erinnerungen und der weiteren Ausstrahlungen zeigen in den Apps nur Zeichen und Wort, im Web die ganze Zeile. |
| 3.13 LS-13 | Erinnerungszeilen zeigen den Zustand. Das Erinnerungsband (Web und Handy-App) liest den Sender beim Erscheinen frisch, zeigt den Zustand unter dem Text und macht «Einschalten» zweitrangig; Text und Knöpfe bleiben. Am TV schaltet OK über dem Bild weiter um, auch zu einem gesperrten Sender, wie 3.13 es verlangt; darunter steht «OK: einschalten», nur solange OK wirklich umschaltet. |
| 3.15 LS-15 | Der Kopf nennt den Zustand. Die laufende Sendung bleibt markiert («Jetzt», ohne «Läuft») und wird beim Öffnen in Sicht gescrollt; sie und die künftigen Zeilen tragen Zeichen und Ansage, damit der Zustand auch ohne den Kopf im Bild zu erkennen ist. |
| 4.1 LS-04 Raster (Web) | Die Senderspalte zeigt Schloss und Wort, unter 1024 px nur das Zeichen. Die laufende Zelle eines gesperrten Senders sieht wie eine künftige aus, ohne Fortschrittslinie. Zeile ohne Programmdaten: «Sender läuft trotzdem» entfällt (Tabelle oben). |
| 4.2 LS-04 Handy, 4.3 LS-04 TV | «Jetzt und danach» ohne «Läuft» und ohne Fortschritt. Am TV nennt der Kopf des Programms den Zustand zuerst; ist das Beschreibungsfeld leer, steht der Satz dort. Die Tagesseite zeigt den Zustand über «Einschalten». |
| 4.8 Senderwechsel | Die Senderliste im Player zeigt das Schloss nach derselben Regel wie das Bild: Eine frische Antwort der Sitzung widerlegt ein altes Schloss, der Fehler `live_channel_not_permitted` zeigt es immer. Die aktuelle Zeile bleibt markiert und fokussiert, sagt bei einem Fehler aber nicht «Läuft gerade». Im Web nennt das Banner den Zustand nur beim Umschalten und beim Start, danach gilt die Sitzung; neben dem Schloss steht kein «LIVE». |
| 4.9 Programm-Überlagerung | Verhalten wie 4.9: Enter bzw. OK auf der laufenden Sendung eines gesperrten Senders schaltet um. Der Hinweis sagt das: Web «Enter schaltet {Sender} ein · Esc oder G schliesst», TV «OK schaltet {Sender} ein · Zurück oder Guide schliesst»; der Zellname im Web endet mit «Enter schaltet um». Auf Touch fehlt die Hinweiszeile, dort sagt es nur der Zellname. |
| 4.10 Info-Einblendung | Folgt der Regel aus 4.8; die Handy-App wiederholt den Zustand dort nicht, solange das Fehlerbild ihn schon nennt. |
| 4.12 Fehlerzustände | Eigene Zeile in der Tabelle von 4.12. Im Web stehen neben dem Fehler weder «LIVE» noch die Zeit. Ist die Senderliste oder das Programm offen, ist das Fehlerbild ausgeblendet; am TV will es dann keinen Fokus. |

**Offen, als Frage an Marco in der Liste der Bau-Session (gebaut wie im Konzept):** Soll OK bzw. Enter auf einem
gesperrten Sender im Programm über dem Bild (4.9) und beim TV-Erinnerungshinweis (3.13) etwas anderes tun als
umschalten? Heute verschwindet das laufende Bild, und es erscheint das Fehlerbild.

**Gemeldet, nicht geändert:** 4.2 verlangt auf dem quer gehaltenen Handy die Liste; die Handy-App zeigt ab 700 dp
schon vor Stufe 3 das Raster.


## 17. So gebaut: Serien und wiederkehrende Aufnahmen (Stufe 6, 1. Dezember 2026)

Nachtrag nach dem Bau, Zweig `claude/live-tv-serien`, Vertrag 1.53.0. **Alles in diesem Abschnitt ist Auslegung der
Bau-Session, nicht Marcos Wort**, soweit nicht anders vermerkt. Die Regeln des Servers stehen in `11` 15b und im
Nachtrag zu ADR 0053.

| Stelle | So gebaut |
|---|---|
| 3.6 LS-06 | siehe «So gebaut» in 3.6. |
| 3.8 LS-08 | Stapel einer Regel ab 2 Aufnahmen, nur im Filter «Alle» und ohne Auswahl (die Zahl des Servers zählt die ganze Bibliothek), für Serien und wiederkehrende Regeln; `?series=<Regel>` zeigt die Folgen mit «Alle Aufnahmen» und der Zeile «Behalte die letzten N». Am TV eine Reihe «Serien». Die Stapelkarte zeigt in allen drei Clients, was der Server zählt (Vertrag additiv `LiveRecordingSeries`): Bild, sonst das Logo des Senders der neuesten Aufnahme (nur mit `hash` geladen, sonst Initialen), «Serienaufnahme · Grösse», «letzte …», Chips «Serie», «N neu», «Unvollständig» und «Behalte die letzten N». |
| 3.9 LS-09 | Herkunft als Link auf LS-11 «Serien» bzw. «Wiederkehrend», nur für eigene Aufnahmen mit Recht «Aufnahmen»; ohne Regel ein Ersatztext («Aus einer beendeten …»). |
| 3.11 LS-11 | Reiter «Termine», «Serien», «Wiederkehrend» (`?tab=`), in den Apps nur, wenn der Server Regeln liefert (älterer Server: keine Reiter). Die Zeile einer Regel nennt Sender, Filter, Behalten, Zahl der Termine und Aufnahmen; aufgeklappt die nächsten Termine, die übersprungenen mit Grund und «Gedächtnis leeren» mit Rückfrage. Zu den Gründen der Übersprungenen kommen «von dir ausgelassen» und «Ende der Sendung unbekannt». Am TV öffnet OK ein Seitenmenü «Ändern / Serienaufnahme beenden / Gedächtnis leeren», bei Terminen «Zur Sendung» nur mit Programmverweis (`programmeRef`, Vertrag 1.53.0). In der Handy-App Karten und Chips; auf dem Tablet Reiter links und Inhalt mittig wie die Seiten der Stufe 5. Im Web am Computer eine Regelzeile mit der Zusammenfassung in einer Zeile, am Handy Karten (Termine mit Feldnamen, Serien als Satz: zwei Kartenformen, Mängelliste). Am TV stehen im Seitenmenü je drei nächste Termine und Übersprungene mit «und N weitere» über den Einträgen. Die Namen der Knöpfe beginnen mit dem sichtbaren Wort («Ändern: …», «Beenden: …», «Gedächtnis leeren: …»). |
| 3.14 LS-14 | Regeln der Profile mit Altersgrenze nur lesend, ohne übersprungene Ausstrahlungen und nur mit Terminen aus der Zeit mit Altersgrenze (Sicherheits-Review M-1). |
| 4.1 LS-04 | Das Abzeichen «Serie geplant» in den Rasterzellen fehlt: Der Vertrag gibt `LiveProgrammeBrief` kein `mine` (X-3 der Bau-Session, offen; schon in Stufe 5 ohne ●). |
| 5.2 LD-02 | Der Schalter «Auch unsichere Folgenangaben nutzen» setzt beide Stufen C und D (Z-14) und steht nur, wenn die Folgen nicht sicher erkennbar sind oder er schon an ist (kein Vertragsfeld «hat C/D-Angaben», daher kann er wirkungslos sein: Mängelliste, Web N4). In der Handy-App sind Vorlauf, Nachlauf, Aufbewahren und Behalten zugeklappt wie in LD-01. «Nur Erstausstrahlungen» gesperrt mit dem Satz aus der Tabelle (am TV als Satz statt Schalter). Ein kleineres «Behalten» nennt vor dem Speichern, wie viele ältere Folgen gelöscht werden. |
| 5.3 LD-03 | Titel bleibt «Manuelle Aufnahme», mit «Wiederholen»; im Ändern-Modus «Wiederkehrende Aufnahme ändern» ohne «einmal». Der Name ist bei «wiederholen» Pflicht, Vorgabe aus Sender und Zeit. Vorlauf und Nachlauf ab Werk 0 (Z-9). |
| 5.6 LD-06 | Abbrechen eines Regeltermins fragt «Nur diesen Termin auslassen» oder «Ganze … beenden»; bei «ganz» stehen Zahl der Termine, «Aufnahmen behalten» oder «auch löschen» und die Grösse im selben Dialog. Ohne Aufnahmen gibt es keine Wahl. Aufnahmen mit «immer behalten» löscht «auch löschen» nicht. |
| 5.11 LD-11 | «Diese Folge immer behalten (zählt nicht zu den N)» nur bei einer Regel mit «behalte N»; erst die Tage, dann der Schalter; solange er an ist, sind die Tage in allen drei Clients sichtbar gesperrt mit dem Grund «Ruht, solange diese Folge immer behalten wird» (Entscheid des Koordinators nach den Gestaltungsprüfungen). |
| 6.11 Symbol `recordSeries` | im Web nach dem Mockup gezeichnet; die Gestaltungsprüfung meldet, dass es sich wie ein Kippschalter liest (niedrig, Marco zeigen). |

## 18. So gebaut: Pille, Rückfrage-Schalter und «Ausgeschaltet» (Nacharbeit zum siebten Nachtrag, 2. Dezember 2026)

Zweig `claude/live-tv-nachtrag7`, Vertrag 1.54.0 (nur additiv). Grundlage: Marcos siebter Nachtrag zu Frage 37 (Punkte 4,
5, 7). Alles, was dort nicht Marcos Wort ist, ist **Auslegung der Bau-Session** und mit Z-… gekennzeichnet. Wo die
Bau-Pakete noch laufen, beschreibt dieser Abschnitt den Sollstand nach Plan.

- **Pille «Pausiert» (4.6; Punkt 4):** Ein Tipp, Enter oder OK auf die pausierte Pille hebt die Pause auf, springt zur
  Live-Kante und spielt. Im Web geschieht das auch bei −0:00 (Auslegung Z-4a, wie Android).
- **Schalter «Vor dem Senderwechsel mit Zeitversatz fragen» (4.8, LD-10; Punkt 5):** Abschnitt «Live-TV» auf der
  Seite Einstellungen, Zusatz «Gilt nur auf diesem Gerät.» (Z-5a, Z-5b; Vorgabe an).
- **Zustand `source_off` (Punkt 7):** Marco: Ist die einzige Quelle eines Senders ausgeschaltet, steht in der Verwaltung
  «Quelle ausgeschaltet» und für Zuschauer «Ausgeschaltet», ausgegraut. Auslegung Z-7a: `source_off` gilt, wenn der Sender
  mindestens einen vorhandenen Strom hat und **jeder** vorhandene Strom zu einer ausgeschalteten Quelle gehört; gemischte
  Fälle (aus und ohne Zugang, aus und an) bleiben wie gebaut. Auslegung Z-7b: Der Sender bleibt für Zuschauer sichtbar,
  **ausgegraut** (Logo und Sendungsbild ohne Farbe, also Graustufen, unter dem Schleier `scrim-medium` der Tokens, kein
  Hex; Texte bleiben in ihrem Kontrast) und mit dem Zeichen «Power» (Schalter) und dem Wort «Ausgeschaltet» (nicht nur
  Farbe, WCAG 1.4.1); wo
  Platz ist, dahinter «Gilt für alle Profile. Der Server-Admin kann das ändern.» Nie der Name der Quelle. Wie in
  Abschnitt 16: kein «Läuft», kein Fortschritt, die Zeiten der Sendung bleiben; gilt für jede Sendung, die nicht vorbei
  ist. Auslegung Z-7c: **Einschalten bleibt möglich**; der Start endet wie gebaut (kein neuer Fehlercode). Auslegung Z-7d:
  Alte Apps kennen den Wert nicht und zeigen den Sender wie `unknown`. In Web, TV-App und Handy-App gleich; die
  Darstellung folgt der von `not_permitted` aus Abschnitt 16, mit dem Zeichen «Power» an der Stelle des Schlosses.
  **Fehlerbild (4.12):** Der Start eines ausgeschalteten Senders endet wie gebaut (`live_source_unreachable` oder ein
  allgemeiner Fehler); das Fehlerbild sagt dann in allen drei Clients die Worte des Zustands, «Ausgeschaltet · Gilt für
  alle Profile. Der Server-Admin kann das ändern.» mit dem Zeichen «Power», nicht «… ist gerade nicht erreichbar.
  Slouchcat versucht es weiter.», ohne Countdown und ohne «Erneut versuchen»; «Anderer Sender» bleibt und hat den
  Fokus, im Web für das Hauptprofil eines Administrators dazu der Weg zu den Quellen wie bei «Noch nicht freigegeben»
  (die Apps haben keinen Weg in die Verwaltung).
