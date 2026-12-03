# Konzept 28 · Administration

Stand: 28. November 2026 · Fassung 4 · Status: Konzept freigegeben (29. November 2026, nach Gesamtreview); Baufreigabe steht aus

Dieses Dokument beschreibt die Verwaltung von Live-TV in der Web-App (`/admin`). Die TV-App und die
Handy-App haben keine Verwaltung (Konzept 26 E-7, Konzept 27); wer verwaltet, nimmt den Browser. Es ist
die Bauvorlage für das klickbare Verwaltungs-Mockup (`docs/planning/mockups/28-live-tv/`, gebaut, siehe
`19-mockups.md`) und später für den Bau. Die Zuschauerseiten stehen in `14-oberflaeche.md`.

Alles hier ist **spezifiziert**, nichts gebaut. **Stand der Fragen:** Marco hat am 28. November 2026 alle
Fragen beantwortet (`20-offene-entscheidungen.md`, Abschnitt «Deine Antworten vom 28. November 2026»); jede
Frage hier nennt ihre Nummer (E-28-nn) und die Antwort. Das war noch nicht «Konzept freigegeben» und keine Baufreigabe; das Konzept hat Marco am 29.
November 2026 gesondert freigegeben, die Baufreigabe steht für jede Stufe aus. **Massgeblich** sind für jede Zahl `04-architektur.md` (Fassung 5) Abschnitt 14, für Sicherheit
`12-sicherheit.md` (Fassung 4; wo es strenger ist als `04`, gilt `12`: feste Ziele, Schauzeit, Grenze von
T-29) («Massgebliche Werte»), für fachliche Regeln `03-fachkonzept.md` (DR-nn), für Aufnahmen
`11-dvr.md`, für Timeshift `10-timeshift.md`, für das EPG `09-epg.md`, für Schema und Schnittstellen `07` und
`08`, für die Stufen `18-umsetzungsplan.md`. Nennt dieses Dokument eine Zahl, steht die Herkunft dabei; wo
keine steht, ist es ein Vorschlag der Oberfläche. Die Streaming-Engine legt dieses Dokument nicht fest: Zeigt
eine Seite einen technischen Wert (Bitrate, Codec, Belegung), heisst das nur, dass der Server ihn liefern
soll. Die Gestaltungsfragen stehen als **F-13** bis **F-22** in Abschnitt 6 (Fortsetzung der Nummern aus
`14-oberflaeche.md`; alle entschieden am 28. November 2026); `20-offene-entscheidungen.md` führt sie als «`15` F-n».

**Stufen:** Die Verwaltung gibt es nur in der Web-App, auch nach E-28-01 (c) (alle drei Clients in jeder
Stufe gilt für die Zuschauerseiten, `14`). Jede Seite nennt ihre Stufe nach `18` 4.3 bis 4.13
(1a, 1b, 2, 3, H, 4, 5, 6, L, W, E).

Kurz erklärt: Eine **Quelle** ist eine Senderliste oder ein einzelner Stream, den der Administrator
einträgt (M3U-Liste, Xtream-Zugang, einzelne Adresse). Ein **Sender** ist das, was Zuschauer sehen;
er kann aus mehreren Quellen gespeist werden (Hauptquelle und **Ersatzquellen**). Ein **Eingang** ist
eine laufende Verbindung von Slouchcat zu einer Quelle; viele Zuschauer und Aufnahmen teilen sich einen
Eingang (LTV-004). **M3U** ist das übliche Dateiformat für Senderlisten, **Xtream Codes** eine
verbreitete Schnittstelle von IPTV-Anbietern, **XMLTV** das übliche Format für Programmdaten. **Feste
Ziele** sind Adressen im Heimnetz, die der Administrator für genau eine Quelle bestätigt (`04` T-5).

---

## 0. Grundsätze

1. **Bestehende Verwaltung, kein Sondersystem.** Seitenrahmen `AdminPage` (`web/src/ui/AdminPage.tsx`:
   h1, Hilfeknopf, Live-Anzeige, Hauptaktionen, `StatusStrip`, Abschnitte), Bereichsreiter `AreaTabs`,
   Seitenleiste `AdminSideNav` (aufklappbarer Baum), Einstellungen mit `SettingRow` + `SaveBar`,
   Tabellen `DataTable`, Formulare mit `Form`, Kennzahlen `StatTile`/`DashCard`/`StatusStrip`,
   Speicher `StorageMeter`, Aufklapper `BandPanel`/`DisclosureGroup`. Kompakte Dichte der Verwaltung
   (`web/src/ui/density.css`, `admin-look.css`). Alles **gebaut**.
2. **Marcos Regeln:** Klappbares zu mit Zusammenfassung in der Kopfzeile (Ausnahmen: Sprunglink öffnet
   sein Ziel, eben Angelegtes ist offen, Aufklapper mit Fehler öffnet sich); Rahmen ≥ 3:1, gedämpfter
   Text ≥ 8:1; **Anlegen und Ändern im selben Formular**.
3. **Kein Anbieterlimit, ein Schalter je Quelle.** Slouchcat zählt keine Verbindungen je Anbieter,
   kennt keine Abos und keine Laufzeiten (LTV-017). Entschieden am 28. November 2026 (E-28-02 (b), E-28-29 (b)):
   Je Quelle gibt es **einen** Schalter **«Vorladen für Sender dieser Quelle»** (an/aus, `live_sources.preload_enabled`,
   API `preloadEnabled`; `03` LTV-017.04, `12` SM-58). Er gilt für allen **vorsorglichen Empfang ohne
   Abnehmer**: das Vorladen der Nachbarsender und die Strategie «automatisch». Er gilt **nicht** für
   «dauerhaft» und «zeitgesteuert» (die stellt der Administrator je Sender ausdrücklich ein, LA-06), nicht für
   Zuschauer, Aufnahmen und Prüfungen der Senderüberwachung. Marcos Wort ist der Schalter für das Vorladen;
   dieser Geltungsbereich und die Regel für Sender mit Strömen aus mehreren Quellen (`04` 6.1: der erste Strom,
   dessen Quelle den Schalter an hat; sonst kein Vorladen) sind eine Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt.
   **Ab Werk** ist das Vorladen global **an**
   (Obergrenzen wie bisher, LA-09) und der Schalter je Quelle **aus**: Eine neue Quelle lädt nicht vor, bevor
   der Administrator sie dafür vorsieht. **Eine Zahl je Quelle gibt es nicht** (Variante (c) ist nicht
   gewählt): kein Verbindungslimit, keine Reservierung. Der Schalter ist eine **Abweichung vom Auftrag auf
   Marcos Wort (E-28-02, 28. November 2026)**: Er berührt LTV-017 (keine Verwaltung von Verbindungen je
   Anbieter). LTV-017 gilt im Übrigen weiter: Der Administrator verantwortet die Verbindungszahl. Die
   Verwaltung sagt das in einem Hinweis (V-7). Als **Sicherheitsnetz** bleibt die Laufzeitregel für Quellen
   mit eingeschaltetem Schalter und für gleichzeitige Abnehmer: Lehnt eine Quelle eine weitere Verbindung ab
   (**Muster A**) oder trennt sie eine ältere, sobald eine neue aufgebaut wird (**Muster B**), **ruht der
   vorsorgliche Empfang dieser Quelle von selbst** für 30 Minuten, bei Wiederholung 6, dann 24 Stunden; bei
   Muster B gilt für dieselbe Frist der Ein-Strom-Betrieb (`04` 5.3, 14.1). Das ist Laufzeitverhalten, keine
   Verwaltung eines Limits; es wird über einen Neustart nicht gemerkt (E-28-69 (a)); die Diagnose zeigt es
   (LA-13).
4. **Privatsphäre:** Der Administrator sieht nie Titel fremder Aufnahmen und nie, welches Konto gerade
   welchen Sender aufnimmt (Abschnitt 4; `03` DR-17; Review 2 RD-06).
5. **Geheimnisse gehen nie an den Browser** (`04` T-28, `07`, `08`): Jede Adresse einer Quelle und jede
   Stream-Adresse eines Senders ist ein Geheimnis. Die Oberfläche zeigt davon nur **Schema, Host und Port**
   (`https · iptv.example.net · 443`), nie den Pfad oder die Abfrage, auch nicht maskiert. Zugangsdaten und
   Werte von Kopfzeilen sind **nur schreibbar**: Die Oberfläche zeigt bei Zugangsdaten «gesetzt» oder «nicht
   gesetzt», bei Kopfzeilen nur deren **Namen** mit «gesetzt»; überschreiben und entfernen geht, lesen nie.
   Fehlermeldungen nennen höchstens Schema und Host (Muster `netguard.Clean`). «Technische Angaben
   kopieren» (LA-13) läuft über dieselbe Schwärzung im Server.
6. **Sender deaktivieren und Quelle entfernen sind verschieden** (`04` T-29, 14.1; `12` RT-06):
   - **Sender deaktivieren** macht ihn sofort für alles **Neue** unsichtbar (kein Einstellen, keine neue
     Aufnahme, kein Vorladen, keine Prüfung) und beendet nichts Laufendes: Aufnahmen laufen bis zu ihrem Ende,
     Wiedergaben, bis der Zuschauer geht, **höchstens 12 Stunden** (bis ihr Token abläuft). Das ist **kein
     Sicherheitsmittel**; Laufendes beendet nur der eigene Befehl **«Sofort beenden»** mit Rückfrage.
   - **Quelle entfernen oder ändern** (Adresse, Zugangsdaten, Kopfzeilen, Ursprünge, feste Ziele) **beendet
     ihre Empfänger innert 5 Sekunden**; vorher fragt die Seite mit der Zahl der betroffenen Zuschauer und
     Aufnahmen.
7. **Texte** im Namensraum `live.admin` (`web/src/locales/*.json`), Farben aus Tokens (Regel 9).
8. **Reihenfolge der Prüfungen** (`12` 9.3): Auch die Verwaltung antwortet in fester Reihenfolge
   (Anmeldung, CSRF, Recht, Objekt, erst dann Grenzen und Zustände). Für die Zuschauer heisst das: Ein
   Profil ohne Recht sieht nie, ob Live-TV ausgelastet ist; die Verwaltung zeigt Auslastung nur hier.

### 0.1 Beispieldaten für das Mockup

Alle Adressen auf `example.*`-Domänen, keine echten Anbieter, keine Logos (Initialen). Uhrzeit im
Mockup: Samstag, 28. November 2026, 20:41.

**Quellen** (angezeigt wird nur Schema, Host, Port):

| Name | Art | Anzeige der Adresse | Sender (aktiv / gesamt) | Aktualisierung | Zustand | Vorladen für Sender dieser Quelle · vorsorglicher Empfang | Feste Ziele |
|---|---|---|---|---|---|---|---|
| Kabelanbieter Schweiz | M3U-URL | `https · iptv.example.net · 443` | 398 / 412 | alle 24 h, zuletzt heute 06:00 | in Ordnung | an · läuft | – |
| Xtream Beispielanbieter | Xtream | `http · xtream.example.com · 8080`; Benutzer und Passwort gesetzt | 120 / 9'874 | alle 12 h, zuletzt heute 05:00 **fehlgeschlagen** (Server antwortet 503), bisherige Liste aktiv | Warnung | an · **ruht bis 20:28** (Muster A: Quelle lehnte um 19:58 eine weitere Verbindung ab) | – |
| Senderliste Region | M3U-Datei | `senderliste-region.m3u` (1,2 MB, hochgeladen 20.11.) | 64 / 66 | nur von Hand | in Ordnung | aus (Werkszustand) | – |
| Heimnetz Multicast | Einzelströme UDP | `udp · 239.10.0.1 · 5000`, `udp · 239.10.0.2 · 5000` | 2 / 2 | – | in Ordnung | aus (Werkszustand) | **2** (Stufe H) |

**Sender:** 584 aktiv von 10'354 importierten; 571 verfügbar, 13 nicht verfügbar. Beispiele wie in
`14-oberflaeche.md` 0.1 (SRF 1, SRF zwei, SRF info, Das Erste, ZDF, ZDFinfo gestört, phoenix,
KiKA, TeleZüri ohne EPG, TV24 verschwunden).

**EPG-Quellen:** «XMLTV Schweiz und Deutschland» `https · epg.example.org · 443` (gepackt), alle 24 h,
zuletzt heute 04:10, 214 Kanäle, 48'312 Sendungen, reicht bis Sa 5.12.; «Programmdaten Xtream» (vom
Xtream-Zugang), alle 24 h, zuletzt gestern 05:05, Warnung «312 Sendungen ohne Zeitzone, als Ortszeit
gelesen».

**Zuordnungen:** 531 automatisch sicher, 22 automatisch unsicher, 19 von Hand, 12 fehlen.

**Aktive Eingänge** (jetzt; Obergrenze 8, `04` 14.1): SRF 1 (dauerhaft, 2 Zuschauer), SRF zwei (1 Zuschauer,
2 Aufnahmen), ZDF (1 Zuschauer), SRF info (vorgeladen), Das Erste (Zeitplan «Abends»), ZDFinfo
(wiederverbindet, Ersatzquelle 2 bereit); dazu ein **zurückgestellter** Sender: 3sat (dauerhaft; lief ohne
Zuschauer und **wich um 20:36 einem neuen Zuschauer**, weil die Obergrenze der Eingangsströme erreicht war;
kommt von selbst wieder, sobald Platz ist). Ein Dauersender ohne Abnehmer weicht einem Zuschauer oder einer
Aufnahme, einer mit Abnehmer nie (entschieden am 28. November 2026, E-28-30 (a); `04` 5.1, 5.3).

**Konten** (Werksvorgabe des Kontingents 20 GB je Konto, entschieden am 28. November 2026, E-28-39; höhere
Werte hat der Administrator gesetzt): `familie.keller@example.ch` (Kontingent 200 GB, belegt 142 GB, 31
Aufnahmen), `grosseltern@example.ch` (20 GB, 12 GB, 4), `wg-langstrasse@example.ch` (100 GB, 97 GB, 22,
Warnung), `admin@example.ch` (Live-TV an, Kontingent 20 GB, nichts belegt).

**Speicherorte:** Startpuffer immer im **Arbeitsspeicher des Servers** (`04` T-25; E-28-10 (b); Byte-Budget 512 MB,
belegt 96 MB); Timeshift `<cache>/live/timeshift` (SSD, 256 GB frei, belegt 18,4 GB; Deckel 50 GB);
Aufnahmen `/recordings` (Netzlaufwerk NFS, 4 TB, belegt 1,2 TB). Timeshift-Höchstdauer: Werksvorgabe
60 Minuten, **in der Beispielinstanz auf 2 Stunden gestellt** (so auch im Mockup).

---

## 1. Einordnung in die Verwaltung

### 1.1 Neuer Bereich «Live-TV»

Heute hat die Verwaltung fünf Bereiche (`web/src/features/admin/sections.ts`: `media`, `people`,
`home`, `automation`, `system`). Live-TV wird ein **sechster Bereich** `livetv` mit Symbol `tv`, in der
Seitenleiste nach «Medien». Begründung: zu viele Seiten für einen Reiter unter «Medien» (Radio hat vier
Reiter), und der Bereich ist für Server ohne Live-TV überflüssig. Entschieden am 28. November 2026 (E-28-15 (C),
F-13): Der Bereich erscheint erst, sobald eine Quelle besteht oder der Administrator in der
Verwaltungsübersicht (LA-20) «Live-TV einrichten» wählt; bis dahin gibt es nur diesen Eintrag.

```mermaid
flowchart TD
  A[Seitenleiste Verwaltung] --> O[Übersicht]
  A --> M[Medien]
  A --> L["Live-TV  (Pille: 3 gestört)"]
  L --> L1[Übersicht · LA-01]
  L --> L2[Quellen · LA-02/03/04]
  L --> L3["Sender · LA-05/06/07/08"]
  L --> L4["EPG · LA-10/11"]
  L --> L5["Empfang · LA-09"]
  L --> L6[Streams · LA-12]
  L --> L7[Diagnose · LA-13]
  L --> L8["Aufnahmen und Speicher · LA-14/15/16"]
  A --> P[Nutzer & Geräte]
  A --> H[Startseite]
  A --> Au[Automatisierung]
  A --> S[System]
```

**Bereichsreiter** (`AreaTabs`, je ein Eintrag in `adminSections` mit `area: 'livetv'`):

| Reiter | Pfad | Seiten (Reiter innerhalb mit `Tabs`, `?tab=`) | Stufe |
|---|---|---|---|
| Übersicht | `/admin/live` | LA-01 | 1a |
| Quellen | `/admin/live/sources` | LA-02; Formular LA-03 unter `/admin/live/sources/new` und `/admin/live/sources/$sourceId`; LA-04 unter `/admin/live/sources/$sourceId/import/$runId` | 1a |
| Sender | `/admin/live/channels` | `?tab=channels` LA-05 (Bearbeiten LA-06 als Dialog `?edit=$channelId`), `?tab=groups` LA-08, `?tab=duplicates` LA-07 | 1a; Gruppen und Duplikate 1b |
| EPG | `/admin/live/epg` | `?tab=sources` LA-10, `?tab=mapping` LA-11 | 2 |
| Empfang | `/admin/live/reception` | LA-09 mit `?tab=strategy`, `?tab=schedules`, `?tab=overrides` | 3 |
| Streams | `/admin/live/streams` | LA-12 | 1a |
| Diagnose | `/admin/live/diagnostics` | LA-13 (`?channel=$id` für einen Sender) | 1a (Grundteil), 3 (erweitert) |
| Aufnahmen und Speicher | `/admin/live/storage` | `?tab=dvr` LA-14, `?tab=timeshift` LA-15, `?tab=storage` LA-16 | 4 (Timeshift, Speicherort «Timeshift»), 5 (Aufnahmen, Speicherort «Aufnahmen») |

Ein Reiter, dessen Stufe noch nicht gebaut ist, fehlt (kein leerer Reiter).

**Seitenleiste:** Der Baum zeigt «Live-TV» mit Unterpunkten wie oben. Alarm-Pillen nach bestehendem
Muster (`AdminSideNav.tsx`): «3 gestört» am Bereich und an «Diagnose», «Fehler» an «Quellen» bei
fehlgeschlagenem Import, «Speicher knapp» an «Aufnahmen und Speicher». **Suchpalette** Strg+K
(`AdminFinder.tsx`) findet die Seiten und, ab drei Buchstaben, Sender und Quellen nach Namen
(«SRF 1 › Sender bearbeiten»).

**Handy-Breite:** Seitenleiste als Blatt `AdminSideNavMenu` (gebaut); Tabellen wechseln in die
Kartenansicht von `DataTable`; Formulare einspaltig; `EditorDialog` als Vollbild.

### 1.2 Bestehende Seiten, die sich ändern

| Kennung | Seite | Änderung | Stufe |
|---|---|---|---|
| LA-20 | Verwaltungsübersicht `/admin` (`AdminHomePage.tsx`) | neue `DashCard` «Live-TV»; ohne Quelle nur der Eintrag «Live-TV einrichten» (E-28-15 (C)); Live-Zuschauer in «Aktive Wiedergaben»; Live-TV-Fälle in «Braucht Aufmerksamkeit» | 1a |
| LA-21 | Aktive Wiedergaben `/admin/streams` (`StreamsPage.tsx`) | neue Gruppe «Live-TV» in der `ToggleToolbar`; Kachel je Live-Zuschauer; Bandbreite enthält Live-TV; Kachel «Private Aufnahme» für die Wiedergabe einer Aufnahme | 1a; «Private Aufnahme» 5 |
| LA-22 | Konten `/admin/accounts` (`AccountsPage.tsx`, `AccountDetail.tsx`, `accounts/AccessForm.tsx`) und Einladungen | Block «Live-TV» mit drei Schaltern und Kontingent; Belegung in der Kontodetailseite; Spalte «Live-TV» in der Liste | 1a (Live-TV), 4 (Timeshift), 5 (Aufnahmen, Kontingent) |
| LA-23 | Hintergrundjobs `/admin/jobs` (`JobsPage.tsx`) | neue Gruppe «Live-TV» mit den Jobarten `livetv.*` | 1a, je Stufe ergänzt |
| LA-24 | Benachrichtigungen der Verwaltung `/admin/notifications` | neue Fehlerquellen für Live-TV (Import, Ausfall, EPG, Speicher) | 1a (Import), 2 (EPG), 3 (Ausfall), 4/5 (Speicher) |
| LA-25 | Seitenleiste und Suchpalette | Bereich und Pillen (1.1) | 1a |
| LA-26 | Meine Medien `/admin/my-media` (`features/admin/mymedia`) | Eintrag «Live-TV» (`livetv`) ordnen und ausblenden wie «Radio» | 1a |
| LA-27 | Server › Update (`ServerPage.tsx`, Update-Dialog) | Warnung vor dem Update, wenn Aufnahmen laufen oder in den nächsten **15 Minuten** beginnen (`04` 14.8; E-28-48 (a)) | 5 |
| LA-28 | Sicherung `/admin/backup` | Hinweise, was Live-TV nicht sichert | 1a; Satz zu Programmdaten 2, zu Aufnahmen 5 |
| – | Ersteinrichtung | **keine Änderung** (Empfehlung): Live-TV ist freiwillig und wird später in der Verwaltung eingerichtet; die Übersicht LA-01 hat dafür einen eigenen Einstieg | – |
| – | Statistiken | keine neue Ansicht in Konzept 28; die Sehzeit zählt Live-TV mit, ohne Sender (`03` DR-12) | – |

---

## 2. Seiteninventar

| Kennung | Seite | Zweck | Route | Bestehende Bauteile | Neue Bauteile | LTV / Auftrag | Stufe |
|---|---|---|---|---|---|---|---|
| LA-01 | Live-TV-Übersicht | Zustand auf einen Blick, Fehler und Warnungen | `/admin/live` | `AdminPage`, `StatusStrip`, `StatTile`, `DashCard`, `StreamRow`, `Notice`, `ActivityFeed` | – | 9.1 | 1a (Kosten des vorsorglichen Empfangs 3, Zahl der festen Ziele H) |
| LA-02 | Quellen | alle Quellen, Zustand, Aktualisieren, Testen | `/admin/live/sources` | `DataTable`, `StatusDot`, `ConfirmDialog` | – | 9.2, 018 | 1a (Abzeichen Heimnetz H) |
| LA-03 | Quelle anlegen und ändern | ein Formular für M3U-Datei, M3U-URL, Xtream, Einzelstrom, mit Test | `/admin/live/sources/new`, `/admin/live/sources/$id` | `Form`, `TextField`, `SelectField`, `RadioGroup`, `Switch`, `SettingRow`, `SaveBar`, `BandPanel`, Schrittfolge wie im Einrichtungsassistenten | `HeaderNameList` (Kopfzeilen: nur Namen, Wert nur schreibbar), `NetTargetList` (feste Ziele) | 9.2, 003, 017, 018 | 1a (HTTP(S), HLS-TS, MPEG-TS, M3U, Xtream); H (feste Ziele, UDP, RTP, Multicast); L (RTSP, RTMP); W (DASH, HLS mit fMP4); Zeitplan der Aktualisierung 1b |
| LA-04 | Import-Vorschau und -Ergebnis | was ein Import ändert und was er geändert hat | `/admin/live/sources/$id/import/$runId` | `DataTable`, `ToggleToolbar`, `Notice` | – | 018 | 1a («zurückgehaltene Liste» 1b) |
| LA-05 | Sender | Tabelle mit Filter, Suche, Massenbearbeitung | `/admin/live/channels?tab=channels` | `DataTable`, `VirtualList`, `SearchField`, `FacetSelect`, `ActiveFilters`, `Switch` | `BulkBar` (Leiste für ausgewählte Zeilen) | 9.3, 006 | 1a (Massenbearbeitung, Nummern 1b) |
| LA-06 | Sender bearbeiten | alle Angaben eines Senders, Quellen mit Rangfolge, Empfang, Technik | Dialog `?edit=$id` | `EditorDialog`, `Form`, `RankedChoiceList`, `BandPanel`, `FactList` | – | 9.3, 002, 006, 011 | 1a (Logo-Upload 1b, Programmdaten 2, Empfang 3) |
| LA-07 | Duplikate | Vorschläge prüfen, Sender zusammenführen | `/admin/live/channels?tab=duplicates` | `DataTable`, `Dialog`, `RadioGroup` | – | 006 | 1b |
| LA-08 | Sendergruppen | Gruppen aus Quellen und eigene Gruppen | `/admin/live/channels?tab=groups` | `DataTable`, `EditorDialog`, `RankSelect` | – | 006 | 1b (Gruppen aus Quellen 1a) |
| LA-09 | Empfang | globale Strategie und Vorladen, Zeitpläne, Ausnahmen je Sender, Anzeige des vorsorglichen Empfangs je Quelle | `/admin/live/reception` | `RadioGroup`, `SettingRow`, `SaveBar`, `DataTable` | `WeekdayPicker` (aus `14` 6.9) | 002, 9.3 | 3 |
| LA-10 | EPG-Quellen | Programmdaten-Quellen, Intervall, Status, Fehler, Vorschauzeitraum | `/admin/live/epg?tab=sources` | `DataTable`, `Form`, `SettingRow` | – | 005, 9.4 | 2 |
| LA-11 | EPG-Zuordnungen | Sender ↔ EPG-Kanal: automatisch, von Hand, fehlend | `/admin/live/epg?tab=mapping` | `DataTable`, Auswahlfeld mit Suche aus `SelectField`, `ToggleToolbar` | – | 005, 9.4 | 2 |
| LA-12 | Aktive Streams | laufende Eingänge mit Zuschauern, Aufnahmen (als Zahl), Technik | `/admin/live/streams` | `StreamTile`, `DataTable`, `StatusStrip`, `ConfirmDialog` | – | 9.5 | 1a (Quellwechsel, «zurückgestellt» 3) |
| LA-13 | Überwachung und Diagnose | Ausfälle, Wiederverbindungen, Quellwechsel, Protokoll, Prüfung | `/admin/live/diagnostics` | `DataTable`, `ActivityFeed`, `Notice`, `HeatGrid` (Ausfälle je Stunde) | – | 011, 9.7 | 1a (Grundteil), 3 (erweitert), E (stehendes Bild) |
| LA-14 | Aufnahmen (DVR) | Vor-/Nachlauf, Fristen, Planerregeln | `/admin/live/storage?tab=dvr` | `SettingRow`, `SaveBar`, `SelectField` | – | 008, 9.6 | 5 |
| LA-15 | Timeshift | Höchstdauer, Deckel | `/admin/live/storage?tab=timeshift` | `SettingRow`, `SaveBar` | – | 007, 019 | 4 |
| LA-16 | Speicher | drei Speicherorte, Grenzen, Reserven, Belegung je Konto, Warnungen, Wechsel | `/admin/live/storage?tab=storage` | `StorageMeter`, `DataTable`, `PathList`, `Dialog` | – | 019, 9.6 | 4 (Timeshift), 5 (Aufnahmen, Belegung je Konto) |

**Zustände, die jede Seite hat:** lädt (`Skeleton` in Endmass), leer (eigener Text mit nächstem
Schritt), Fehler (`Notice` danger mit «Erneut laden»), Teilfehler (Seite bleibt, `Notice` warning über
dem betroffenen Abschnitt). Live-Werte (LA-01, LA-12, LA-13) laden alle 5 s neu wie `StreamsPage`
(pausiert, solange ein Dialog offen ist); die Kopfzeile zeigt die Live-Anzeige von `AdminPage`
(«Aktualisiert vor 3 s»).

---

## 3. Die Seiten

### 3.1 LA-01 Live-TV-Übersicht

**Aufbau:**

1. Kopf «Live-TV» mit Hauptaktionen «Quelle hinzufügen», «Sender verwalten».
2. **Einrichtungsband**, nur solange keine Quelle besteht (Muster Einrichtungsband `AdminHomePage.tsx`):
   «Live-TV einrichten: 1. Quelle hinzufügen · 2. Sender prüfen · 3. Programmdaten hinzufügen ·
   4. Konten freischalten». Jeder Schritt ist ein Link; erledigte Schritte mit Haken.
3. `StatusStrip` (eine Zeile Kennzahlen, je Kachel ein Link):
   - **Zustand:** «Bereit», «Eingeschränkt (13 Sender nicht verfügbar)», «Keine Quelle», «Programmdaten
     veraltet» (berechnet; kein eigener Hauptschalter, F-13). Im Beispiel «Eingeschränkt» (so das Mockup).
   - **Sender:** 584 aktiv · 571 verfügbar · 13 nicht verfügbar.
   - **Eingänge:** 6 von 8 · davon 1 dauerhaft · 1 vorgeladen · 1 nach Zeitplan · 1 zurückgestellt
     (wich einem Zuschauer; E-28-30 (a)).
   - **FFmpeg-Sperre:** «aktiv» oder **«Eindämmung nicht verfügbar: Umwandlung für Live-TV aus»** mit dem
     Grund und der Folge «Live-TV nur im Original; Sender, die ein Gerät nur mit Umwandlung abspielen kann,
     laufen dort nicht» (`12` SM-22, `04` T-27, 10.8; entschieden am 28. November 2026, E-28-04 (b):
     Umwandlung nur mit wirksamer Sperre; einen Schalter für «Umwandlung ohne Sperre» gibt es nicht). Stufe 1a.
   - **Zuschauer:** 4 · **Umwandlungen** (Transcodes): 2.
   - **Aufnahmen:** 2 laufen · 23 geplant (nächste 24 h).
   - **Bandbreite:** ein 38,4 Mbit/s · aus 22,1 Mbit/s.
   - Ab Stufe H: **Feste Ziele im Heimnetz:** 2 bei 1 Quelle; Hinweis, falls das Netz für Multicast vermutlich fehlt
     (`18` 4.6).
4. `DashCard` **«Braucht Aufmerksamkeit»** (Fehler zuerst, dann Warnungen; je Zeile Satz, Zeit, Link):
   - danger «ZDFinfo ist seit 20:12 nicht erreichbar.» → LA-13
   - warning «Import ‹Xtream Beispielanbieter› fehlgeschlagen (Server antwortet 503). Die bisherige
     Liste bleibt aktiv.» → LA-04
   - warning «3sat (dauerhaft) ist seit 20:36 zurückgestellt: Er lief ohne Zuschauer und hat einem neuen
     Zuschauer Platz gemacht (Obergrenze der Eingangsströme erreicht). Slouchcat startet ihn von selbst,
     sobald die Zulassung 60 Sekunden lang gelänge.» → LA-12 (E-28-30 (a); gemeldet nach E-28-32 (A), wenn er
     länger als 10 Minuten nicht empfangen wird, LA-24)
   - warning (wenn zutreffend) «Dauerhaft und nach Zeitplan empfangene Sender belegen 5 von 8 Eingängen.
     Läuft einer davon ohne Zuschauer, macht er neuen Zuschauern und Aufnahmen Platz; der Dauerempfang hat
     dann Lücken.» (mehr als die Hälfte, `04` 8.2)
   - info «Vorsorglicher Empfang für ‹Xtream Beispielanbieter› ruht bis 20:28: Die Quelle hat eine weitere
     Verbindung abgelehnt.» → LA-13
   - warning «Konto wg-langstrasse@example.ch: 97 von 100 GB für Aufnahmen belegt.» → LA-16
   - warning «12 aktive Sender ohne Programmdaten.» → LA-11 gefiltert
   - info «TV24 ist aus ‹Kabelanbieter Schweiz› verschwunden und für Zuschauer ausgeblendet.» → LA-05
     gefiltert
5. `DashCard` **«Aktive Eingänge»**: die fünf mit den meisten Abnehmern (Sender, Grund, Zuschauer,
   Zahl der Aufnahmen, Bitrate) → LA-12. Keine Konten bei Aufnahmen.
6. `DashCard` **«Aufnahmen»**: «2 laufen · 23 geplant in 24 h · höchstens 4 gleichzeitig (heute 20:15)»;
   **keine Titel, keine Konten, keine Sender** (Abschnitt 4).
7. `DashCard` **«Ressourcen»**: CPU 31 % · GPU 12 % · RAM 2,1 GB von Slouchcat · Byte-Budget 96 von
   512 MB · Speicher je Speicherort als `StorageMeter` (Timeshift 18,4 GB von höchstens 50 GB, Aufnahmen
   1,2 von 4 TB). Werte, die der Server nicht lesen kann, zeigen «–» mit Hinweis «Nicht verfügbar auf diesem
   System» (E-28-19 (A), F-22). Ab Stufe 3 zusätzlich «Vorsorglicher Empfang: 2 Eingänge ohne Zuschauer» (Kosten des
   Vorladens und Dauerempfangs). Daneben der Zähler «Vorladen mangels Platz unterlassen: 3-mal seit dem Serverstart»
   (`17` `AK-L-361`; achter Nachtrag zu Frage 37, X-3, Wortlaut der Option: «Zähler in LA-01»): gezählt seit
   Serverstart, nur eine Zahl, ohne Sendernamen, additiv im Vertrag als Feld der Übersicht.
8. `DashCard` **«Programmdaten»**: «Stand heute 04:10 · reicht bis Sa 5.12. · 2 Quellen · 1 Warnung».
9. Fusszeile: Verantwortungshinweis (Abschnitt 5, Text V-1).

**Leer:** Einrichtungsband statt Kennzahlen; Kennzahlen zeigen «–».

### 3.2 LA-02 Quellen

**Aufbau:** Kopf «Quellen», Hauptaktion «Quelle hinzufügen» (→ LA-03 neu). Hinweis V-2 (Abschnitt 5)
als `Notice` info, zuklappbar.

`DataTable` (Zeile aufklappbar):

| Spalte | Inhalt |
|---|---|
| Name | «Kabelanbieter Schweiz» |
| Art | M3U-URL · M3U-Datei · Xtream · Einzelstrom |
| Sender | «398 aktiv / 412» |
| Letzte Aktualisierung | «heute 06:00 · in Ordnung» bzw. «heute 05:00 · fehlgeschlagen» (`StatusDot`) |
| Nächste | «morgen 06:00» bzw. «nur von Hand» |
| Vorladen | «an» oder «aus»: Schalter «Vorladen für Sender dieser Quelle» (ab Stufe 3; ab Werk aus; E-28-02 (b), E-28-29 (b)); geändert wird er in LA-03 Schritt 5 oder in LA-09 Abschnitt «Quellen» |
| Schnittstelle | «Schnittstelle fehlt», wenn die Quelle ein bestätigtes UDP-, RTP- oder Multicast-Ziel und keine Schnittstelle hat (siebter Nachtrag zu Frage 37, Punkt 8; Regel im Server, Feld `LiveSource.interfaceMissing`, Auslegung der Bau-Session Z-8a); der Schalter «Aktiv» der Zeile ist dann gesperrt und nennt den Grund |
| Abzeichen | «vorsorglicher Empfang ruht bis 20:28» (ab Stufe 3, nur wenn er ruht), «Ein-Strom-Betrieb» (Muster B), «2 feste Ziele im Heimnetz» (ab Stufe H) |
| Aktionen | «Jetzt aktualisieren» · «Testen» · Menü ⋯ («Bearbeiten», «Letzter Import», «Entfernen») |

Aufgeklappt: Schema, Host und Port der Adresse; Intervall; «Neue Sender sofort anbieten: an»; Gruppenzahl;
Zahl der verschwundenen Sender; Sammelzeile «n Sender zeigen auf Ziele im Heimnetz ausserhalb der
Freigabe» (Netze und Ports gezählt, `12` 4.5; ab Stufe H; seit dem neunten Nachtrag zu Frage 37 je Netz /28 bzw.
/124, mit dem Knopf «Diese Ziele freigeben», der den Dialog «Vorschlag» aus LA-03 öffnet); die letzten fünf Läufe (Zeit, Ergebnis,
neu/geändert/verschwunden) mit Link auf LA-04.

**Jetzt aktualisieren:** startet den Job (LA-23); Zeile zeigt «läuft … 2'300 von 9'874 Einträgen»
(Fortschritt des Jobs); danach `toast` «Aktualisiert: 3 neu, 12 geändert, 1 verschwunden · Details».

**Entfernen** (`ConfirmDialog`, danger): «Quelle ‹Senderliste Region› entfernen? 64 Sender stammen aus
dieser Quelle; 41 davon haben keine andere Quelle.» Wahl: (•) «Diese 41 Sender behalten, ohne Quelle und
ausgeblendet» ( ) «Diese 41 Sender löschen». Sätze: «Gerade laufen 1 Zuschauer und 2 Aufnahmen über diese
Quelle. Sie enden innert 5 Sekunden; die Aufnahmen behalten, was sie haben, und gelten als unvollständig.»
(`04` T-29, 14.1) · «Favoriten, Zuordnungen und geplante Aufnahmen bleiben bei behaltenen
Sendern erhalten. Geplante Aufnahmen gelöschter Sender schlagen mit ‹Sender nicht verfügbar› fehl; die
Profile bekommen eine Warnung.» (`03` DR-16, `04` T-29) Knöpfe «Abbrechen» · «Entfernen».

**Leer:** «Noch keine Quelle. Füge eine Senderliste (M3U), einen Xtream-Zugang oder einen einzelnen
Stream hinzu.» + «Quelle hinzufügen».

### 3.3 LA-03 Quelle anlegen und ändern

Ein Formular für alle Arten. **Neu** führt es in Schritten durch (Schrittanzeige oben wie
Einrichtungsassistent); **Ändern** zeigt dieselben Felder als Aufklapper (zu, Zusammenfassung in der
Kopfzeile; ein Aufklapper mit Fehler öffnet sich), dazu `SaveBar`.

**Ablauf «Quelle hinzufügen»:**

```mermaid
flowchart LR
  S1["1 Art wählen"] --> S2["2 Adresse und Zugang"]
  S2 --> S2b["2a Feste Ziele (nur bei Adresse im Heimnetz, Stufe H)"]
  S2 --> S3["3 Testen"]
  S2b --> S3
  S3 -->|erkannt: Senderliste| S4["4 Vorschau (LA-04)"]
  S3 -->|erkannt: einzelner Stream| S4b["4 Sender anlegen oder als Ersatzquelle"]
  S3 -->|Fehler| S2
  S4 --> S5["5 Einstellungen"]
  S4b --> S5
  S5 --> S6["6 Übernehmen"]
```

**Schritt 1 · Art** (`RadioGroup` als grosse Karten; Arten späterer Stufen fehlen, bis sie gebaut sind):

| Art | Satz | Stufe |
|---|---|---|
| Senderliste als Adresse (M3U/M3U8-URL) | «Der Anbieter gibt dir eine Adresse zu einer Senderliste.» | 1a |
| Senderliste als Datei (M3U/M3U8) | «Du hast eine Datei mit Sendern.» | 1a |
| Xtream-Codes-Zugang | «Der Anbieter gibt dir Server, Benutzername und Passwort. Übernommen wird nur Live-TV, keine Filme und Serien.» | 1a |
| Einzelner Stream | «Eine Adresse für einen Sender.» Protokolle je Stufe: HTTP(S) mit MPEG-TS oder HLS-TS (1a); UDP, RTP, Multicast (H); RTSP, RTMP (L); MPEG-DASH ohne Kopierschutz und HLS mit fMP4 (W) | 1a, H, L, W |

**Schritt 2 · Adresse und Zugang** (Felder je Art, Vorgaben fett):

| Feld | Arten | Werte / Prüfung |
|---|---|---|
| Name | alle | frei, Pflicht, z. B. «Kabelanbieter Schweiz» |
| Adresse | URL, Einzelstrom | Pflicht; nur schreibbar. Nach dem Speichern zeigt das Feld «`https · iptv.example.net · 443` · Adresse gespeichert» und einen Knopf «Neue Adresse eingeben»; die gespeicherte Adresse kommt nie zurück in den Browser (`04` T-28) |
| Datei | Datei | Hochladen (`.m3u`, `.m3u8`), höchstens **200 MiB** (`04` 14.9); «Ersetzen» im Ändern-Modus |
| Server | Xtream | `http(s)://host:port`; Anzeige danach wie bei «Adresse» |
| Benutzername, Passwort | Xtream; optional bei URL/Einzelstrom (HTTP-Anmeldung) | nur schreibbar; Anzeige «gesetzt» oder «nicht gesetzt», Knöpfe «Ändern», «Entfernen» |
| Kopfzeilen | URL, Xtream, Einzelstrom | `HeaderNameList`: Zeilen mit **Name** (z. B. `Referer`, `X-Token`) und Wert. Gespeicherte Zeilen zeigen nur den Namen und «gesetzt»; der Wert lässt sich überschreiben oder die Zeile entfernen, nie lesen (`04` T-28, Review 1 RS-17). Kopfzeilen aus der Senderliste selbst übernimmt Slouchcat nur als `User-Agent` und `Referer`, je höchstens 256 Zeichen (`04` 14.9) |
| User-Agent | URL, Xtream, Einzelstrom | (•) **Standard von Slouchcat** ( ) eigener: [Text] (nur schreibbar wie eine Kopfzeile) |
| Ursprünge für Zugangsdaten und Kopfzeilen | URL, Xtream, Einzelstrom | Liste der **Ursprünge** (je Eintrag **Schema, Host und Port**, z. B. `https · cdn.example.net · 443`), an die Zugangsdaten und Kopfzeilen gehen dürfen; ab Werk **nur der Ursprung der eingetragenen Adresse**. «Ursprung hinzufügen» einzeln. Vorschläge aus der Liste stehen **einzeln** da, mit der Zahl der Sender je Ursprung und dem Satz «Die Senderliste nennt diesen Ursprung»; ein «alle übernehmen» gibt es nicht. Geheimnisse einer `https`-Quelle gehen nie an einen `http`-Ursprung (`04` T-28, 10.5; `12`; Review 6 RT-14) |

**Schritt 2a · Feste Ziele im Heimnetz** (ab Stufe H; erscheint, wenn die Adresse oder der Test auf eine
Adresse im Heimnetz zeigt, und im Ändern-Modus als Aufklapper «Ziele im Heimnetz · 2 bestätigt»):

Es gibt **keinen Ja-Nein-Schalter** für das ganze Heimnetz. Der Administrator bestätigt je Quelle eine
Liste fester Ziele (`04` T-5 und 10.9, `12` 4.5), Bauteil `NetTargetList`:

| Feld | Werte |
|---|---|
| Ziel | **Vorgabe: eine einzelne Adresse** (`192.168.1.20`) oder ein Hostname; ein Hostname wird beim Freigeben aufgelöst, die gefundenen Adressen werden einzeln angezeigt und als Adressen gespeichert |
| Port | **ein einzelner Port**; bei UDP, RTP, Multicast die Lausch-Adresse mit Port und die Gruppe (`udp · 239.10.0.1 · 5000`) |
| Netz oder Portbereich (nur auf eigenen Knopf «Netz statt Adresse …») | höchstens **16 Adressen** (IPv4 /28, IPv6 /124) und **16 Ports**; nie, wenn das Standard-Gateway darin liegt; mit **zweiter Bestätigung**: «Damit darf die Senderliste dieser Quelle jedes Gerät in diesem Bereich auf diesen Ports ansprechen, auch ohne dass du es merkst.» (`04` 14.9, 10.9; `12` 4.5; Review 6 RT-05) |
| Bestätigung | Kästchen mit Text V-3; ohne Bestätigung kein Speichern |

Höchstens 16 Einträge je Quelle (Annahme, `12` 4.5). **Nie freigebbar** und mit Fehlermeldung abgelehnt:
Loopback, `0.0.0.0/8`, Link-Local (darin die Metadaten-Adressen), die eigenen Adressen des Containers, im
Netzmodus «host» die des Hosts, das Standard-Gateway in einem Netz. Entzieht der Administrator ein Ziel oder
einen Ursprung, enden laufende Verbindungen dorthin innert 5 Sekunden (Rückfrage mit der Zahl der
Betroffenen, `04` 14.1). Ändert sich die Auflösung eines Hostnamens später, fragt die Seite neu
(`!` am Ziel, «Neue Adresse bestätigen»); bis dahin gelten die gespeicherten Adressen. Jede Freigabe und
jede Änderung steht im Protokoll der Verwaltung. Für UDP und Multicast braucht der Container eine
Zusatzdatei (`04` 10.6; entschieden am 28. November 2026, E-28-34: eigenes Netz des Containers, wenn V-6 es
bestätigt, sonst Netzmodus «host»); fehlt sie vermutlich, zeigt der Schritt «Vermutlich fehlt das Netz für
Multicast. Siehe Installationsanleitung.»

**So gebaut (Stufe 3, 30. November 2026): Anleitung für wartende Einträge.** Auslegung der Bau-Session, nicht Marcos
Wort; keine Grenze ist geändert. Über dem Formular stehen die wartenden Einträge der Quelle als Zeilen «Art · Netz
/24 bzw. /64 · Port · Zahl», nie eine Adresse der Liste (`12` 4.5), dazu «n bestätigt» von höchstens 16 und wie
viele Einträge noch warten; die Zahl stimmt nach dem Speichern ohne Neuladen. Darunter Schritte je Art der
Zeilen: für HTTP das Gerät mit Port eintragen; für Multicast die Schnittstelle wählen (falls keine gewählt ist),
eine Gruppe eintragen oder über «Netz statt Adresse …» ein Netz bis /28 (IPv6 /124) und bei Bedarf einen Bereich bis
16 nebeneinanderliegender Ports, prüfen, die zweite Bestätigung geben, V-3 bestätigen und speichern; für Unicast über
UDP oder RTP die Absenderadresse. Gemischte Quellen bekommen die Schritte je Art getrennt. Bei vielen Gruppen
erklärt ein eigener Teil, dass ein /24 aus 16 Netzen /28 besteht, jedes ein eigenes Ziel mit eigener zweiter
Bestätigung ist und 16 Ziele genau ein /24 decken (mit einem Port oder einem Portbereich); bei IPv6 fehlt diese
Rechnung, weil 16 × /124 kein /64 decken. Dieser Teil ist zugeklappt, sobald die Quelle ein Ziel hat. «Prüfen» geht höchstens 10-mal je Minute (`08`
`resolveLiveNetTarget`); die Anleitung sagt das, und eine Antwort 429 `live_too_fast` nennt als Information (kein
Fehler) die Wartezeit aus `Retry-After`. Mehrere Ziele lassen sich nacheinander eintragen und zusammen speichern, spätestens 10 Minuten
nach dem ersten «Prüfen» (so lange gilt eine Prüfung). Sind 16 Ziele im
Formular, aber nicht alle gespeichert, nennt die Anleitung nur noch «bestätigen und speichern» (im Assistenten
«Weiter»; gespeichert wird dort erst mit «Quelle speichern und Sender übernehmen»). Sind 16 Ziele gespeichert und
warten noch Einträge, fehlen Feld und Knopf. Die Seite zählt dann die eigenen Ziele je Netz nach Ports (eigene Ziele
dürfen einzeln erscheinen, `12` 4.5) und rät für einen wartenden Port: jedes eigene Ziel, in dessen Netz solche
Einträge liegen, entziehen und mit einem Portbereich neu eintragen, der die Ports umfasst. Welche Netze das sind,
zeigt Slouchcat nicht, im Zweifel alle. Fehlt bei UDP- oder RTP-Zielen die Schnittstelle,
steht ein eigener Hinweis da, und der Aufklapper ist offen (ohne Schnittstelle empfängt die Quelle nichts über
UDP, RTP oder Multicast; ADR 0050, S-13). **Siebter Nachtrag zu Frage 37, Punkt 8 (S-13 erledigt):** Der Kopf von LA-03 und die Zeile in LA-02 zeigen «Schnittstelle fehlt», der Schalter «Aktiv» ist gesperrt, und `createLiveSource` und `updateLiveSource` antworten beim Einschalten mit 422 `interface_missing` am Feld `enabled` (Auslegung Z-8b: nur wenn der Schreibvorgang Einschalten, Ziele oder Schnittstelle ändert; eine schon eingeschaltete Quelle bleibt an, zeigt aber den Hinweis; Text «Wähle zuerst eine Schnittstelle. Ohne Schnittstelle empfängt die Quelle nichts über UDP, RTP oder Multicast.»). Auslegung Z-8c: Im Assistenten verlangt «Quelle speichern und Sender übernehmen» die Schnittstelle, sobald ein UDP-Ziel bestätigt ist. **Laut Konzept** (`04` 5.1, T-29, `12` SM-47) verbindet jede Änderung der
Ziele die laufenden Empfänger der Quelle einmal neu, auch ein zusätzliches Ziel.
**Neunter Nachtrag zu Frage 37 (2. Dezember 2026): Dialog «Vorschlag».** Marcos Wort: «Der Server soll die Vorschläge
berechnen und die Freigabe vorschlagen und der Serverbetreiber soll dies einfach nur akzeptieren können.» Die wartenden
Einträge stehen seither je Netz /28 (IPv6 /124) statt /24 (/64). Der Knopf «Diese Ziele freigeben» (LA-02, LA-03, LA-04 bei
einer gespeicherten Quelle) öffnet einen Dialog mit dem Vorschlag des Servers (`08` `getLiveNetTargetProposal`, `12` 4.5):
je Netz Art (HTTP oder UDP/RTP), Netz, Port und Zahl der Einträge; darüber die Summe («4 Netze, 64 Adressen, 212 Einträge;
danach 6 von 16 Zielen»); darunter, was der Vorschlag nicht deckt, je Netz mit Grund (Grenze von 16 Zielen erreicht,
Gateway, bei Unicast-Netzen auch eine Adresse auf .1 oder .254, nie bei Multicast-Gruppen, oder sonst nach `12` 4.4
nicht freigebbar) und die Zahl der Einträge ohne Adresse; der Text V-3 als Kästchen und,
wenn die Liste aus dem Internet kommt, der Zusatzsatz aus `12` 4.5. Braucht die Quelle danach eine Schnittstelle und hat
keine, fragt der Dialog sie ab. **Ein** Knopf «Vorschlag annehmen» nimmt alle Netze an (`acceptLiveNetTargetProposal`);
Zuschauer der Quelle werden wie bei jeder Änderung der Ziele genannt (Rückfrage mit `confirm`). Antwortet der Server 409
`changed`, rechnet der Dialog den Vorschlag neu und zeigt ihn wieder; der Eintrag von Hand (Schritt 2a) bleibt für alles,
was der Vorschlag nicht deckt. Auslegungen der Bau-Session im neunten Nachtrag (`docs/planning/04-entscheidungen.md`).
**So gebaut (3. Dezember 2026), Auslegung der Bau-Session (nicht Marcos Wort), nach Design- und Code-Review:** Das
Kästchen trägt den Satz, der zählt, was es umfasst («Ich gebe 15 Netze mit zusammen 240 Adressen frei, jedes mit einem
Port. Damit darf die Senderliste …»), so wie die zweite Bestätigung beim Eintrag von Hand; der Text V-3 und, für eine
Liste aus dem Internet, der Zusatzsatz aus `12` 4.5 stehen in Textgrösse direkt darüber und beschreiben das Kästchen
(`aria-describedby`). Der Dialog zählt «Sender» wie die Sammelzeilen der Seite, die das Protokoll nennen («UDP/RTP»,
«HTTP»). Die Netze stehen je Protokoll und Port in einem Aufklapper, je Netz eine Zeile mit der Zahl der Sender; ab mehr
als 5 Netzen sind die Aufklapper zu, die Summe steht immer da. In LA-03 trägt der grosse Hinweis den einzigen Knopf
«Diese Ziele freigeben», solange er steht; sonst steht der Knopf bei den wartenden Einträgen. Mit geänderten Zielen im
Formular öffnet der Knopf den Abschnitt «Ziele im Heimnetz» wie bisher. LA-01 («Braucht Aufmerksamkeit») und LA-12
führen weiter als Link in LA-03.

Der grosse Hinweis in LA-02 und LA-03 erscheint, wenn mindestens ein und mindestens die Hälfte der Sender der
Quelle «nicht freigegeben» sind (`LiveSource.notPermittedAttention`, dieselbe Regel wie `source_not_permitted` in
LA-01, wo er zuoberst in «Braucht Aufmerksamkeit» steht); die Anleitung in LA-03 steht schon ab einem wartenden
Eintrag da, auch für ausgeschaltete Sender und für gesperrte Ersatzströme.

**Schritt 3 · Testen** (Knopf «Testen», auch später in LA-02 und im Ändern-Modus): Slouchcat ruft die
Adresse einmal ab und zeigt das Ergebnis als `Notice` mit `FactList`:

- **Senderliste erkannt:** «M3U-Senderliste · 412 Einträge · 18 Gruppen · 397 mit Logo · 380 mit
  EPG-Kennung · Programmdaten-Adresse in der Liste gefunden (`https · epg.example.org`)» mit Angebot
  «Als EPG-Quelle hinzufügen» (Häkchen, Vorgabe an; ab Stufe 2).
- **Einzelner HLS-Stream erkannt** (obwohl als Senderliste eingetragen): «Das ist kein Senderverzeichnis,
  sondern ein einzelner Stream (HLS-Manifest). Als Einzelstrom anlegen?» [Als Einzelstrom anlegen]
  (LTV-003: M3U-Senderliste und HLS-Manifest unterscheiden).
- **Stream erkannt (Einzelstrom):** «Bild H.264 1920 × 1080, 25 Bilder/s, interlaced · Ton AAC Stereo,
  AC-3 5.1 · Untertitel: Videotext · Bitrate etwa 8 Mbit/s · erstes Bild nach 1,4 s».
- **Xtream:** «Zugang in Ordnung · 9'874 Live-Sender in 212 Kategorien». Angaben des Anbieters zu
  Verbindungszahl oder Ablaufdatum zeigt Slouchcat **nicht** (keine Abo- und Limitverwaltung, LTV-017).
- **Fehler** in Klartext, ohne Passwort und ohne Pfad: «Anmeldung abgelehnt (Benutzername oder Passwort
  falsch).» · «Server nicht erreichbar (Zeitüberschreitung).» · «Antwort ist keine Senderliste (Zeile 1:
  erwartet ‹#EXTM3U›).» · «Kopiergeschützter Stream (DRM). Slouchcat spielt solche Streams nicht ab.» ·
  «Weiterleitung von https auf http abgelehnt.» (immer, `04` T-28; entschieden am 28. November 2026,
  E-28-05 (a)) · «Zertifikat ungültig oder nicht vertrauenswürdig.» Einen Schalter, die Zertifikatsprüfung
  einer Quelle abzuschalten, gibt es nicht (entschieden am 28. November 2026, E-28-06 (a); `12`).
- **Ziele im Heimnetz ohne Orakel** (`12` 4.5 und O-10): Für eine Adresse, die der Administrator **selbst
  eingetippt** hat und die im Heimnetz liegt, nennt der Test die Adresse: «Die Adresse liegt im Heimnetz
  (192.168.1.20). Bestätige sie als festes Ziel dieser Quelle (Stufe H).» Slouchcat verbindet dabei
  **nicht**. Für Einträge **aus einer Liste**, die auf das Heimnetz zeigen, gibt es nur den einen Zustand
  «Ziel im Heimnetz nicht freigegeben», ohne Verbindungsversuch, ohne Unterschied zwischen «antwortet»,
  «abgelehnt» und «Zeitüberschreitung», und ohne einzelne Adressen (nur gezählte Netze und Ports).
  Verbindungszustände und Antwortzeiten zeigt der Test nur für öffentliche und für freigegebene Ziele.

**Schritt 4 · Vorschau:** bei Listen LA-04 im Vorschau-Modus. Beim Einzelstrom: (•) «Neuen Sender
anlegen» mit Name, Nummer, Gruppe ( ) «Als Ersatzquelle zu einem bestehenden Sender hinzufügen»
[Sender wählen ▾].

**Schritt 5 · Einstellungen:**

| Feld | Vorgabe | Werte | Stufe |
|---|---|---|---|
| Automatisch aktualisieren | **alle 24 Stunden** (Xtream: alle 12 Stunden; Vorschlag) | alle 6 · 12 · 24 Stunden · wöchentlich · nur von Hand; Uhrzeit «um 06:00» | 1b (in 1a nur von Hand) |
| Neue Sender sofort anbieten | **an** (`03` DR-16, `07` W-6) | aus: neue Sender kommen inaktiv in LA-05 mit Filter «Neu» | 1a |
| Gruppen der Quelle übernehmen | **an** | aus: keine Gruppen aus der Liste | 1a |
| Kanalnummern der Quelle übernehmen | **an** (nur für neue Sender) | aus | 1a |
| Vorladen für Sender dieser Quelle | **aus** (Werkszustand; entschieden am 28. November 2026, E-28-02 (b), E-28-29 (b); `07` `live_sources.preload_enabled`, `08` `preloadEnabled`) | an: Slouchcat darf Sender dieser Quelle vorsorglich empfangen, ohne dass jemand schaut (Vorladen der Nachbarsender, Strategie «automatisch»). «Dauerhaft» und «zeitgesteuert», Zuschauer, Aufnahmen und Prüfungen der Senderüberwachung betrifft der Schalter nicht. Hat ein Sender Ströme aus mehreren Quellen, lädt Slouchcat ihn über den ersten Strom vor, dessen Quelle den Schalter an hat; hat keiner das, wird er nicht vorgeladen (Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt; `04` 6.1). Text darunter: «Das ist eine Einstellung des Vorladens, kein Anbieterlimit. Slouchcat zählt keine Verbindungen. Schalte es nur ein, wenn dein Zugang mehrere gleichzeitige Verbindungen erlaubt.» | 3 |

Eine **Zahl** je Quelle (Verbindungslimit, Reservierung) gibt es nicht (Grundsatz 3; E-28-02 (c) nicht
gewählt). Unter der Tabelle steht ab Stufe 3 der Hinweis V-7 mit Link auf LA-09. Jede Änderung des Schalters
steht im Protokoll der Verwaltung (`12` SM-58, SM-41).

**Quelle ändern:** Wer Adresse, Zugangsdaten, Kopfzeilen, Ursprünge oder feste Ziele einer Quelle ändert, die
gerade empfangen wird, bekommt vor dem Speichern die Rückfrage «Über diese Quelle laufen gerade 3 Zuschauer
und 1 Aufnahme. Mit der Änderung enden sie innert 5 Sekunden und verbinden neu.» [Abbrechen] [Ändern].

**Verschwundene Sender** sind sofort für Zuschauer unsichtbar; Favoriten, Nummer, Gruppen, Zuordnung und
Planungen bleiben gespeichert und wirken wieder, wenn der Sender zurückkommt; Slouchcat löscht einen Sender
nie von selbst (`03` DR-16, `07` W-7). Eine Wahl dafür gibt es nicht. **Schutz vor unvollständigen Listen**
ist immer an: Fehlt mehr als ein Drittel der bisherigen Sender (Annahme, `07` W-15), wird die Liste
zurückgehalten; nichts wird als verschwunden markiert, und LA-04 fragt (Stufe 1b).

**Schritt 6 · Übernehmen:** «Quelle speichern und Sender übernehmen». Ergebnis LA-04, die neue Quelle
steht in LA-02 offen aufgeklappt (eben Angelegtes ist offen).

**Ändern-Modus:** Aufklapper «Adresse und Zugang · Xtream, `http · xtream.example.com · 8080`, Benutzer
und Passwort gesetzt», «Kopfzeilen und User-Agent · 1 Kopfzeile gesetzt (Referer), Standard-User-Agent»,
«Ursprünge · 1 Host», «Aktualisierung · alle 12 Stunden um 05:00», «Übernahme · neue Sender sofort, Gruppen
an, Nummern an», «Ziele im Heimnetz · keine»; ab Stufe 3 «Vorladen · an, läuft» bzw. «Vorladen · an, ruht bis
20:28 (Muster A)» bzw. «Vorladen · aus» (Schalter wie in Schritt 5). Gefahr-Link «Quelle
entfernen» (LA-02).

**Tastatur:** Schritte sind Abschnitte mit Überschrift; «Weiter» und «Zurück» als Knöpfe; Enter im
letzten Feld eines Schritts = «Weiter»; Fokus nach Schrittwechsel auf der Überschrift.

### 3.4 LA-04 Import-Vorschau und -Ergebnis

Gleiche Seite für **Vorschau** (vor dem Übernehmen, beim Anlegen und bei «Testen» einer bestehenden
Quelle) und **Ergebnis** (nach einem Lauf).

**Aufbau:** Kopf «Import ‹Kabelanbieter Schweiz› · heute 06:00»; Zusammenfassung als `StatusStrip`:
**Neu 3 · Geändert 12 · Verschwunden 1 · Mögliche Duplikate 2 · Ziel im Heimnetz nicht freigegeben 0 ·
Fehlerhafte Einträge 4 · Unverändert 396**. `ToggleToolbar` mit diesen Gruppen, darunter `DataTable` der
gewählten Gruppe:

| Gruppe | Spalten | Aktionen |
|---|---|---|
| Neu | Name in der Liste, Gruppe, Nummer, Logo ja/nein, EPG-Kennung | Vorschau: «übernehmen» je Zeile (Vorgabe an) |
| Geändert | Sender, was sich geändert hat («Adresse geändert» ohne Adresse, «Name in der Quelle: ‹SRF1 HD› statt ‹SRF 1 HD›», «Logo der Quelle geändert») und ob es wirkt («Dein Name ‹SRF 1› bleibt», «Dein Logo bleibt») | – |
| Verschwunden | Sender, seit wann, betroffene Favoriten und geplante Aufnahmen (nur Zahl); Satz «für Zuschauer ausgeblendet, Angaben bleiben gespeichert» | «Sender löschen …» (mit Rückfrage, die Favoriten und Planungen nennt, `03` DR-16) |
| Mögliche Duplikate | Eintrag und vermuteter bestehender Sender, Grund («gleiche EPG-Kennung», «Name gleich nach Bereinigung») | «Zusammenführen» (LA-07), «Kein Duplikat» |
| Ziel im Heimnetz nicht freigegeben (Stufe H) | Zahl je Netz (/28 bzw. /124 seit dem neunten Nachtrag zu Frage 37) und Port, keine einzelnen Adressen | «Diese Ziele freigeben» → Dialog «Vorschlag» (LA-03) bei einer gespeicherten Quelle, sonst LA-03 Schritt 2a |
| Fehlerhafte Einträge | Zeile in der Datei, Grund («Adresse fehlt», «ungültige Angabe ‹tvg-chno=abc›», «Zeile länger als 64 KiB») | – |

**Fehlgeschlagener Import** (Ergebnis): `Notice` danger oben, nicht zuklappbar: «Die Liste konnte nicht
gelesen werden (Zeile 1'204: unvollständige Datei). **Die bisherigen 412 Sender bleiben unverändert.**
Nächster Versuch morgen 06:00.» [Jetzt erneut versuchen]. **Zurückgehaltene Liste** (Stufe 1b): `Notice`
warning «Die neue Liste hat 61 % weniger Sender als bisher. Slouchcat hat sie zurückgehalten und keine
Sender ausgeblendet.» [Liste trotzdem so übernehmen] [So lassen].

Erhalten bleiben immer (Text im Kopf der Seite, LTV-018): eigene Namen, eigene Logos, Gruppen,
Kanalnummern, Favoriten der Zuschauer, EPG-Zuordnungen, geplante Aufnahmen. Ändert ein Import die Adresse
eines laufenden Senders, bleibt die laufende Verbindung bestehen; die neue gilt ab der nächsten (`04` 9).

**So gebaut (Stufe 3, 30. November 2026), «Ziel im Heimnetz nicht freigegeben»:** Die Vorschau nennt Netze
(/24, /64; seit dem neunten Nachtrag zu Frage 37 /28, /124) und Ports mit der Zahl der Einträge aus `LiveSourceTest.localNotAllowed` (Vertrag 1.50.0, höchstens 100
Zeilen, ein doppelter Eintrag zählt einmal). Das gilt beim Anlegen (Vorschau und danach Schritt 2a) und bei «Testen»
einer bestehenden Quelle in LA-02 und im Ändern-Modus von LA-03. Die Zeilen stehen nur in der Antwort des Tests; der
Server speichert sie nicht, nach einem Neuladen sind sie weg. Gespeichert gilt `LiveSource.localNotAllowed`. Der
Knopf heisst wie hier «Diese Ziele freigeben» und öffnet Schritt 2a. Zeigt die eingetragene Adresse selbst ins
Heimnetz, heisst der Knopf am Testergebnis «Ziele im Heimnetz öffnen». Ein gespeicherter Lauf fordert nur dann zum
Freigeben auf, wenn die Quelle jetzt noch gesperrte Einträge hat (Auslegungen der Bau-Session).

### 3.5 LA-05 Sender

**Aufbau:** Kopf «Sender · 584 aktiv von 10'354»; Hauptaktionen «Sender hinzufügen» (= Einzelstrom,
LA-03), «Nummern vergeben …» (1b). Reiter Sender · Gruppen · Duplikate (Zahl: «Duplikate 7»).

Werkzeugleiste: `SearchField` (Name, Nummer, Name in der Quelle), `FacetSelect` **Zustand** (Alle ·
Aktiv · Inaktiv · Neu · Gestört · Verschwunden · Ohne Quelle · Ziel nicht freigegeben · Quelle ausgeschaltet), **Quelle**,
**Gruppe**, **Land**, **Sprache**, **Kategorie**, **EPG** (zugeordnet · unsicher · fehlt), **Empfang**
(Standard · dauerhaft · automatisch · bei Bedarf · Zeitplan; ab Stufe 3). `ActiveFilters`. Filter im URL.

`DataTable`, virtuell (10'000 Zeilen), Spalten:

| Spalte | Beispiel |
|---|---|
| Auswahl | Kontrollkästchen |
| Nr. | 1 |
| Logo | Logo klein bzw. Initialen (die Regel «Bilder ohne Rahmen» gilt für die Zuschauer-App; hier ist ein feiner Rahmen erlaubt) |
| Name, darunter Gruppen | «SRF 1», darunter klein «Schweiz, Vollprogramme» und, wenn anders, «Quelle: SRF1 HD CH» (Gruppen stehen unter dem Namen statt in einer eigenen Spalte; nachgezogen aus dem Mockup, `19` 6) |
| Land / Sprache | CH · Deutsch |
| Kategorie | Vollprogramm |
| Quellen | «2 (aktiv: Kabelanbieter Schweiz)» |
| EPG | «zugeordnet» / «unsicher» / «fehlt» |
| Empfang | «Dauerhaft» / «Standard (bei Bedarf)» (ab Stufe 3) |
| Zustand | `StatusDot` «Verfügbar» / «Gestört seit 20:12» / «Verschwunden seit 26.11.» / «Ziel im Heimnetz nicht freigegeben» / «Quelle ausgeschaltet» (siebter Nachtrag zu Frage 37, Punkt 7; `AdminLiveChannelStatus` `source_off`) |
| Aktiv | `Switch` |

Sortierung: Nummer (Vorgabe), Name, Zustand. Klick auf die Zeile = LA-06.

**So gebaut (Stufe 3, 30. November 2026), Auslegung der Bau-Session:** Der Filter heisst wie der Zustand in der
Spalte «Ziel im Heimnetz nicht freigegeben», nicht kurz «Ziel nicht freigegeben»; so tragen Filter und Zeile
denselben Text. Er findet nur Sender, bei denen alle vorhandenen Ströme auf ein nicht bestätigtes Ziel zeigen
(`AdminLiveChannelStatus` `not_permitted`). Ein Sender mit einem gesperrten und einem laufenden Strom ist
«Verfügbar»; seine Zeile zählt die gesperrten Ströme («1 Stream nicht freigegeben»), und LA-06 zeigt den Zustand
jedes Stroms (ADR 0050, `model.LiveHealthOf`).

**Zustand «Quelle ausgeschaltet» (siebter Nachtrag zu Frage 37, Punkt 7):** Marcos Wort: ist die einzige Quelle eines Senders ausgeschaltet, steht «Quelle ausgeschaltet». Auslegung der Bau-Session Z-7a: Der Zustand gilt, wenn der eingeschaltete, nicht verschwundene Sender mindestens einen vorhandenen Strom hat und jeder vorhandene Strom zu einer ausgeschalteten Quelle gehört; gemischte Fälle bleiben wie gebaut. Rang in der Verwaltung: Verschwunden > Ohne Quelle > Neu > Inaktiv > Quelle ausgeschaltet > Gestört und Ziel nicht freigegeben > Verfügbar. Der Filter «Quelle ausgeschaltet» und die Zahl in `counts.byStatus` (Schlüssel `source_off`) gehören dazu; LA-06 nennt den Zustand im Kopf. Das Einschalten der Quelle bleibt möglich (Z-7c).

**Aktiv-Schalter aus** (`04` T-29): Der Sender ist sofort für alles Neue unsichtbar; laufende
Wiedergaben und Aufnahmen laufen weiter. Läuft gerade etwas, öffnet sich ein kleiner Dialog: «SRF zwei
ausblenden? 1 Zuschauer und 2 Aufnahmen laufen weiter: die Aufnahmen bis zu ihrem Ende, die Wiedergabe
höchstens 12 Stunden. Ausblenden ist kein Sicherheitsmittel.» [Abbrechen] [Ausblenden] [Ausblenden und sofort
beenden …]. Der dritte Knopf ist der Befehl «Sofort beenden» (LA-06). Wer einen Zugang sofort sperren muss,
entfernt oder ändert die Quelle (Grundsatz 6).

**Massenbearbeitung** (Stufe 1b): Mit Auswahl erscheint unten die `BulkBar` (neu, klebt wie `SaveBar`): «23
ausgewählt» · Aktivieren · Deaktivieren · Zu Gruppe hinzufügen … · Aus Gruppe entfernen … · Land …
· Sprache … · Kategorie … · Empfang … · Nummern vergeben … · Zusammenführen (ab 2) · Auswahl
aufheben. Jede Aktion öffnet einen kleinen Dialog mit einem Feld und dem Satz «Gilt für 23 Sender.»;
«Deaktivieren» nennt wie oben, was weiterläuft. «Alle 412 Treffer auswählen» als Link, wenn eine Seite voll
ausgewählt ist.

**Löschen …** (zehnter Nachtrag zu Frage 37, Vertrag 1.56.0): Marcos Wahl «Sammel-Löschen» für die Sender, die beim
Entfernen einer Quelle behalten wurden: Filter «Ohne Quelle», «Alle 412 Treffer auswählen», «Löschen …». `ConfirmDialog`
danger: «412 Sender löschen?» «Favoriten dieser Sender gehen verloren. Geplante Aufnahmen auf ihnen werden abgesagt, und
die Profile bekommen eine Meldung; Aufnahmeregeln planen auf ihnen keine Termine mehr. Fertige Aufnahmen bleiben
erhalten.» [Abbrechen] [Löschen]; der Fokus steht beim Öffnen auf «Abbrechen», damit zweimal Enter nichts löscht.
Danach «412 Sender gelöscht.», die Auswahl ist aufgehoben, der Fokus geht auf die Überschrift (wie nach
«Zusammenführen»). Hat einer der Sender inzwischen wieder eine Quelle, wird keiner gelöscht; über der Tabelle steht
«Nichts gelöscht: 1 Sender hat noch eine Quelle.» mit dem Sender, der Hinweis bekommt den Fokus und steht über der
Leiste, und die Tabelle liest ihre Zeilen neu. Die Wahl «Behalten» beim Entfernen einer Quelle (LA-02) bleibt die Vorgabe. **Auslegung der
Bau-Session:** Die Aktion steht nur in der Leiste, wenn jeder gewählte Sender «Ohne Quelle» oder «Verschwunden» ist oder
alle Treffer unter einem dieser beiden Filter gewählt sind (sonst fehlt sie, statt ausgegraut zu stehen); sie steht in
der Gefahrfarbe, im Menü unter «Gefahr». Die Rückfrage nennt die Folgen ohne Zahlen, weil die Zeilen der Tabelle keine
Zahlen zu Favoriten und Planungen tragen; die Regel ist die von «Sender löschen» (LA-06, `07` 10.4).

**Nummern vergeben** (Dialog): «Nummern ab [101] in der aktuellen Sortierung, Schritt [1]; bestehende
Nummern (•) überschreiben ( ) nur leere füllen». Doppelte Nummern verhindert das Formular mit
Fehlermeldung je Zeile («Nummer 12 hat schon 3sat»). **Manuelle Sortierung** heisst in Slouchcat:
Die Kanalnummer bestimmt die Reihenfolge; ohne Nummer folgen die Sender alphabetisch (entschieden am
28. November 2026, E-28-17 (A), F-15).

**Leer:** «Noch keine Sender. Füge zuerst eine Quelle hinzu.»; gefiltert leer «Kein Sender passt».

### 3.6 LA-06 Sender bearbeiten

`EditorDialog` (bis 1100 px, Handy Vollbild), Muster Radio `features/admin/radio/StationEditor.tsx`.
Kopf: Logo, Nummer, Name, `Switch` «Aktiv» (Wirkung wie in LA-05), Zustand. Aufklapper (zu,
Zusammenfassung; mit Fehler offen; über einen Sprunglink aus LA-13 öffnet sich das Ziel, z. B.
«Quellen»):

1. **Allgemein · «SRF 1 · Nr. 1 · CH · Deutsch · Vollprogramm»:** Name (Vorgabe aus der Quelle,
   «Zurück zum Namen der Quelle»), Nummer, Land (Liste), **eine** Sprache (Liste; `03` LTV-006.14, `07`
   W-16), Kategorie (feste, übersetzte Liste; entschieden am 28. November 2026, E-28-18 (a), F-16).
2. **Logo · «aus der Quelle»:** (•) aus der Quelle ( ) eigene Adresse [URL, nur öffentlich] ( ) Datei
   hochladen (1b); Vorschau auf dunklem und hellem Grund, bei einer eigenen Adresse erst nach dem Speichern (nur
   der Server ruft fremde Hosts ab, `08` 3.8); «Zurücksetzen».
3. **Gruppen · «Schweiz, Vollprogramme»:** Mehrfachwahl aus Gruppen (eigene und aus Quellen).
4. **Programmdaten · «XMLTV Schweiz und Deutschland: SRF1.ch»** (Stufe 2): Zuordnung wie LA-11 für diesen
   Sender, Vorschau der nächsten drei Sendungen, «Dieser Sender hat keine Programmdaten» (bewusst ohne).
5. **Quellen · «2 Quellen, aktiv: Kabelanbieter Schweiz»:** `RankedChoiceList` in Rangfolge; je
   Eintrag: Quelle, **Schema, Host, Port** der Stream-Adresse (nie der Pfad), Zustand, zuletzt geprüft,
   «Testen», «Nach oben», «Nach unten», «Als eigenen Sender abtrennen». Satz: «Fällt die erste Quelle aus,
   wechselt Slouchcat zur nächsten.» (automatischer Wechsel ab Stufe 3) «Quelle hinzufügen» (bestehende
   Einzelströme oder andere Sender zusammenführen → LA-07).
6. **Empfang · «Standard (bei Bedarf)»** (Stufe 3): `RadioGroup` (•) Standard des Servers ( ) Dauerhaft
   ( ) Automatisch ( ) Bei Bedarf ( ) Nach Zeitplan [Zeitplan ▾]. Bei «Dauerhaft» und «Nach Zeitplan»
   Hinweis V-4. Vorladen regeln die globalen Einstellungen (LA-09) und der Schalter «Vorladen für Sender
   dieser Quelle» (LA-03; er gilt für «Automatisch», nicht für «Dauerhaft» und «Nach Zeitplan»; E-28-02 (b)).
   Ein laufender dauerhafter Sender **ohne Zuschauer und ohne Aufnahme** macht einem neuen Zuschauer oder einer
   Aufnahme Platz und heisst dann «zurückgestellt»; mit Abnehmer weicht er nie (E-28-30 (a), `04` 5.3).
7. **Technik · «H.264 1080i · AAC + AC-3 · 8,1 Mbit/s»** (nur lesen, letzte Messung): Bild-Codec,
   Auflösung, Bildrate, Zeilensprung, **lange Bildgruppen** («kein schneller Start»; Segmente über 10 s:
   «ohne Zeitversatz nur mit Umwandlung abspielbar», `04` 14.4, 14.5, `05` 3.6), «nur mit Umwandlung
   abspielbar» für Geräte ohne passenden Codec (zeigt sich, wenn die Eindämmung fehlt, LA-01),
   Ton-Spuren mit Sprache und Codec, Untertitel-Spuren, Bitrate, Messzeit; `Switch` **«Sender hat keinen
   Ton»** (dann meldet die Überwachung fehlenden Ton nicht als Fehler, LTV-011) und **«Sender hat kein
   Bild»** (reiner Tonsender).
8. **Verfügbarkeit · «Verfügbar, 2 Ausfälle in 7 Tagen»:** letzte Ausfälle, Wiederverbindungen,
   Quellwechsel; Link «Diagnose öffnen» (LA-13 `?channel=`).
9. **Nutzung · «12 Favoriten · 3 geplante Aufnahmen»:** nur Zahlen, keine Profile, keine Konten. **So gebaut (Stufe 6):**
   «12 Favoriten · 2 Aufnahmeregeln» (`usage.rules`, nur wenn der Server die Zahl schickt) mit einem Erklärsatz; die
   Rückfrage vor dem Löschen des Senders nennt die Zahl der Regeln und dass sie danach keine Termine mehr planen
   (Regel `channel_gone`, `07` 10.4). Der Begriff «Aufnahmeregel» für die Verwaltung ist Auslegung der Bau-Session.
   Die Zahl der geplanten Aufnahmen und der Erinnerungen fehlt weiter, weil der Vertrag nur `favorites` und `rules`
   kennt (X-5 der Bau-Session, Lücke der Stufen 2 und 5).

Fuss: «Abbrechen», «Speichern»; Befehl **«Sofort beenden …»** (nur, wenn gerade etwas läuft;
`ConfirmDialog` danger: «Alles Laufende auf SRF zwei sofort beenden? 1 Zuschauer sieht ‹Sender nicht
verfügbar›, 2 Aufnahmen enden als ‹unvollständig, Sender deaktiviert›.» [Abbrechen] [Sofort beenden]; der
Sender wird dabei deaktiviert; `04` T-29); Gefahr-Link «Sender löschen» (nur bei Sendern ohne Quelle oder
verschwundenen; `ConfirmDialog` mit Favoriten und Planungen wie in LA-02; seit Vertrag 1.56.0 nennt die Rückfrage wie
«Löschen …» in LA-05 auch, dass geplante Aufnahmen abgesagt werden, die Profile eine Meldung bekommen und fertige
Aufnahmen bleiben).

### 3.7 LA-07 Duplikate und Zusammenführen

**Reiter Duplikate:** Liste der Vorschläge (automatische Erkennung), je Zeile zwei oder mehr Sender
mit Grund («gleiche EPG-Kennung ‹SRF1.ch›», «Name gleich nach Bereinigung», «gleiche Stream-Adresse»)
und Vorschlag, welcher bleibt. Aktionen «Zusammenführen …», «Kein Duplikat» (merkt sich das Paar).
Manuell: in LA-05 zwei oder mehr Sender wählen → «Zusammenführen».

**Ablauf «Sender zusammenführen»** (Dialog):

1. «Welcher Sender bleibt?» (`RadioGroup`, Vorgabe: der mit Nummer und meisten Favoriten).
2. «Was übernimmt der bleibende Sender?» je Angabe wählen: Name · Logo · Nummer · Gruppen (Vereinigung
   als Vorgabe, abwählbar; `08` `unionGroups`) · Programmdaten-Zuordnung · Land/Sprache/Kategorie.
3. «Quellen in dieser Reihenfolge» (`RankedChoiceList` aller Quellen beider Sender).
4. Zusammenfassung: «SRF 1 bleibt. ‹SRF1 HD (Xtream)› wird zur Ersatzquelle 2. 4 Favoriten und 1
   geplante Aufnahme gehen auf SRF 1 über.» (`03` DR-14) [Abbrechen] [Zusammenführen].

Rückgängig: in LA-06 «Quellen» → «Als eigenen Sender abtrennen». Leer: «Keine möglichen Duplikate.»

### 3.8 LA-08 Sendergruppen

`DataTable`: Name · Herkunft («aus Quelle ‹Xtream› · Kategorie ‹CH | Allgemein›» oder «eigene») · Sender
(Zahl) · Für Zuschauer sichtbar (`Switch`) · Reihenfolge («Nach oben/unten», `RankSelect`) · Aktionen.
«Gruppe hinzufügen» und «Bearbeiten» im selben `EditorDialog`: Name, Sender (Suche und Mehrfachwahl,
Liste der gewählten), sichtbar. Gruppen aus Quellen lassen sich umbenennen (der eigene Name bleibt bei
Aktualisierungen) und ausblenden, nicht löschen, solange die Quelle sie liefert. Satz im Kopf:
«Gruppen ordnen Sender für die Zuschauer. Sie sind keine Rechte: Wer Live-TV darf, sieht alle aktiven
Sender.» (LTV-006, LTV-012). Leer: «Keine Gruppen.»

### 3.9 LA-09 Empfang: Strategien und Zeitpläne (Stufe 3)

Kurz erklärt (Text oben): **Dauerhaft** = Slouchcat empfängt den Sender rund um die Uhr, auch ohne
Zuschauer. **Automatisch** = «Solange jemand im Haushalt Live-TV schaut, hält der Server die
meistgenutzten Sender der letzten 14 Tage bereit, und noch 10 Minuten danach.» (Wortlaut `04` 6.2). **Bei
Bedarf** = Empfang erst, wenn jemand schaut oder eine Aufnahme ihn braucht. **Nach Zeitplan** = Empfang in
festen Zeiten. Dauerhafter Empfang heisst nicht Aufzeichnung (LTV-013).

**Reiter «Strategie»** (`SettingRow` + `SaveBar`; Bereiche und Werte aus `04` 6.3 und 14.1/14.2. Werkszustand
entschieden am 28. November 2026 (E-28-29 (b), `04` F-9): **Vorladen ist global an**, mit vorsichtigen
Obergrenzen, weil LTV-010 es verlangt, und wirkt **nur für Quellen mit eingeschaltetem Schalter** «Vorladen
für Sender dieser Quelle» (ab Werk aus; Abschnitt «Quellen» unten, LA-03). Alle Werte bleiben einstellbar wie
im Entwurf (entschieden am 28. November 2026, E-28-67 (a))):

| Einstellung | Wert im Beispiel | Bereich | Quelle |
|---|---|---|---|
| Standard für alle Sender | **Bei Bedarf** | Dauerhaft · Automatisch · Bei Bedarf · Nach Zeitplan | `04` 14.2 |
| Vorladen (global) | **an** | an/aus; aus = kein Vorladen und kein «automatisch» für alle Quellen; an = nur für Quellen mit eingeschaltetem Schalter je Quelle | `04` 14.2, E-28-29 (b) |
| Benachbarte Sender vorladen | **1 davor und 1 danach** | 0 · 1 · 2 je Richtung | `04` 14.2 |
| Vorgeladene Sender insgesamt | **4** | 0 bis 16 | `04` 14.2 |
| Bei «automatisch» bereitgehaltene Sender (N) | **3** | 0 bis 10 | `04` 14.2 |
| Lieblingssender der schauenden Profile zuerst | **an** | an/aus | `04` 6.2 (LTV-010.07) |
| Empfang nach dem Weggehen des letzten Zuschauers halten (Karenz) | **30 Sekunden** | 15 Sekunden bis 5 Minuten | `04` 14.1 |
| Eingangsströme insgesamt | **8** | 1 bis 200 | `04` 14.1 |
| Arbeitsspeicher für Startpuffer (Byte-Budget) | **ein Achtel des Arbeitsspeichers, höchstens 512 MB** | 64 MB bis 8 GB; der Startpuffer liegt immer im Arbeitsspeicher, einstellbar ist nur die Grösse (E-28-10 (b)) | `04` 14.3 |
| Empfang vor einer Aufnahme starten (Aufwärmzeit) | **30 Sekunden vor Beginn des Vorlaufs** (wirksam mindestens die gespeicherte Bildgruppe plus 10 s) | 10 bis 120 Sekunden | `04` 14.1, `11` 3.3 |
| Ruhende Sender prüfen | **alle 24 Stunden** | alle 6 Stunden · alle 24 Stunden · aus; bei 6 Stunden wird ein Favorit bis zu viermal am Tag geprüft | Marcos Wort vom 30. November 2026; `05` 9.5 |
| Übrige ruhende Sender prüfen (global) | **aus**; an: höchstens einmal je Tag und Sender in einem Nachtfenster | an/aus | `05` 9.5 |

Sätze unter den Feldern:
- Karenz: «Gilt nur, wenn ein Zuschauer von sich aus geht (Stopp, App zu, 60 Sekunden ohne Lebenszeichen).
  Nach einem Senderwechsel, dem Ende einer Aufnahme oder eines Zeitfensters endet der Empfang sofort.»
  (`04` T-17)
- Vorladen und «automatisch»: «Vorladen öffnet nur den Empfang. Eine Umwandlung für ein Gerät startet erst,
  wenn jemand schaut.» (LTV-010: keine vorsorglichen Umwandlungen) · «Vorladen und ‹automatisch› wirken nur
  bei Quellen mit ‹Vorladen für Sender dieser Quelle: an› (unten).» · Hinweis V-7 · «Lehnt eine Quelle eine
  weitere Verbindung ab, ruht der vorsorgliche Empfang dieser Quelle von selbst (30 Minuten, bei Wiederholung
  länger); die Diagnose zeigt es.» (`04` 5.3)
- Schutz: «Laufende Wiedergaben und Aufnahmen beendet kein Einstellungswechsel.» · «Nach einem Neustart
  nimmt der Server dauerhaft und nach Zeitplan empfangene Sender von selbst wieder auf, höchstens zwei
  Starts je Sekunde.» (`04` 14.1)
- Hinweis V-4 als `Notice` info.

**Abschnitt «Quellen»** (im selben Reiter): je Quelle der Schalter **«Vorladen für Sender dieser Quelle:
an/aus»** (dieselbe Einstellung wie LA-03 Schritt 5, ab Werk aus; E-28-02 (b), E-28-29 (b)), beschriftet mit
«Einstellung des Vorladens, kein Anbieterlimit», und daneben der Zustand des vorsorglichen Empfangs: «aus»,
«läuft» oder «ruht bis 20:28 · Muster A: Quelle lehnte um 19:58 eine weitere Verbindung ab» bzw. «ruht bis
morgen 02:10 · Muster B: Quelle trennte die ältere Verbindung; Ein-Strom-Betrieb», mit Link auf die Diagnose
(LA-13). Die Frist ruht nach Ändern oder Testen der Quelle zurück auf 30 Minuten. Eine Zahl je Quelle gibt es
nicht. Das Mockup zeigt hier einen Schalter je Quelle; Beschriftung und Werkszustand sind nachzuziehen (Abschnitt 8).

**Reiter «Zeitpläne»:** `DataTable`: Name · Zeiten («Mo–Fr 18:00–23:30, Sa–So 10:00–24:00») · Sender
(Zahl) · Aktionen. Anlegen/Ändern im selben Dialog: Name, Zeilen «Wochentage (`WeekdayPicker`) · von ·
bis» (mehrere), Zeitzone des Servers (Anzeige). Beispiel «Abends» für Das Erste, ZDF, SRF 1. Zeitpläne
hängen nicht am Schalter der Quelle (ausdrücklicher Auftrag des Administrators, `04` 6.1). Löschen eines
verwendeten Zeitplans: «3 Sender nutzen ‹Abends›. Sie fallen auf den Standard zurück.»

**Reiter «Ausnahmen je Sender»:** alle Sender, deren Empfang nicht «Standard» ist: Sender · Strategie ·
Zeitplan · Zustand («läuft», «zurückgestellt seit 20:36: hat einem Zuschauer Platz gemacht», «zurückgestellt:
konnte nicht starten, Obergrenze erreicht, 2 Versuche», «gestört») · «Auf Standard zurück». Darüber `StatTile`:
«Dauerhaft: 2 Sender (belegen dauerhaft 2 von 8 Eingängen)» · «Nach Zeitplan: 3 Sender» · «Zurückgestellt: 1».
Belegen dauerhafte und Zeitplan-Sender mehr als die Hälfte der Eingänge, warnt die Seite: «Läuft einer davon
ohne Zuschauer, macht er neuen Zuschauern und Aufnahmen Platz; der Dauerempfang hat dann Lücken.» (`04` 8.2)

**Abnehmer gehen vor ungeschautem Dauersender** (entschieden am 28. November 2026, E-28-30 (a); `04` 5.1,
5.3, 8.2): Ein laufender dauerhafter oder Zeitplan-Sender (in seinem Fenster) **ohne Abnehmer** (kein
Zuschauer, keine Aufnahme) wird **zurückgestellt**, wenn ein Zuschauer oder eine Aufnahme sonst keinen Platz
bekäme. Er kommt von selbst wieder, sobald Platz ist. Reihenfolge des Weichens nach der Rangfolge in `04` 8.2:
zuerst Ströme ohne Haltegrund (Karenz), dann Vorgeladenes, «automatisch» Gehaltenes, Prüfungen, Offline-Downloads
und zurückstellbare Hintergrundjobs, zuletzt Dauersender ohne Abnehmer (der zuletzt gestartete zuerst). Reicht
auch das nicht, wird die **neue** Anfrage abgelehnt (Zuschauer sehen «ausgelastet»). Ein Dauersender **mit**
Abnehmer weicht nie; einem **Vorladen** weicht ein Dauersender nie; eine laufende Wiedergabe und eine laufende
Aufnahme werden nie beendet (E-28-40 (a)). An einer Quelle im Ein-Strom-Betrieb gilt unter Abnehmern weiter
«wer hat, behält»; ein Dauersender ohne Abnehmer weicht auch dort einem Abnehmer. Dass ein Dauersender ohne
Abnehmer einem Zuschauer oder einer Aufnahme weicht, ist eine **Abweichung vom Auftrag auf Marcos Wort (E-28-30,
28. November 2026)** zu LTV-002: Der Dauerempfang ist nicht mehr lückenlos. Die Reihenfolge des Weichens und das
Weichen im Ein-Strom-Betrieb sind eine Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt (der Fragetext von E-28-30 nannte für den
Ein-Strom-Betrieb «wer hat, behält» in beiden Varianten).
**Zurückgestellt** entsteht also auf zwei Wegen: Ein Dauersender **hat einem Abnehmer Platz gemacht**, oder er
**konnte nicht starten**, entweder aus Mangel (Obergrenze der Eingänge, Byte-Budget, Speicher des
Betriebssystems; typisch beim Hochfahren oder zu Beginn eines Fensters) oder weil die Quelle die Verbindung
nicht gibt (Muster A nach drei Versuchen, Muster B im Ein-Strom-Betrieb). Die Seiten zeigen «zurückgestellt
seit …» mit **Grund** (Platz gemacht, Obergrenze, Quelle lehnt ab) und Zahl der Versuche; der Sender startet von
selbst, wenn die Zulassung 60 Sekunden lang gelänge bzw. 60 Sekunden lang keine andere Verbindung zur Quelle
offen ist. Der Administrator bekommt dafür eine Zeile in «Braucht Aufmerksamkeit» (LA-01); gemeldet wird nach
E-28-32 (A) (LA-24): wenn ein Dauersender länger als 10 Minuten nicht empfangen wird, und beim Hochfahren einmal
mit der Zahl der zurückgestellten Sender (`04` 5.1, 10.2). Verworfen ist (b) «der Dauersender bleibt».

### 3.10 LA-10 EPG-Quellen (Stufe 2)

`DataTable`: Name · Art (XMLTV-Adresse, XMLTV-Datei, gepackt `.gz`/`.xz`, von Xtream) · Intervall ·
Letzter Import (Zeit, Ergebnis) · Kanäle · Sendungen · Reicht bis · Aktionen («Jetzt laden», «Testen»,
«Bearbeiten», «Entfernen»). Aufgeklappt: Importverlauf (letzte zehn Läufe), Fehler und Warnungen in
Klartext: «312 Sendungen ohne Zeitzone, als Europe/Zurich gelesen», «41 Sendungen mit Ende vor Beginn
übersprungen», «Datei zu gross: Import abgebrochen, bisherige Daten bleiben».

Formular (anlegen und ändern): Name · Adresse oder Datei (Adresse nur schreibbar, Anzeige Schema, Host,
Port) · Aktualisieren **alle 24 Stunden** (6 · 12 · 24 · nur von Hand; `09` 2.5, `07` W-14) ·
Zeitkorrektur **keine** (−12 bis +12 Stunden, für Quellen mit falschen Zeiten; `09`). Kopfzeilen und
User-Agent gibt es für EPG-Quellen nicht (`09` 13.1, `08` W-27). **Adressen im Heimnetz** (entschieden am
28. November 2026, E-28-25 (a), `09` F-4; `03` LTV-Q-10.66; Stufe H): erlaubt, mit **festen Zielen je
EPG-Quelle** wie bei Senderquellen (LA-03 Schritt 2a: Einzeladresse mit Port, bestätigt und protokolliert; nie
Loopback oder der Server selbst; nie ein Ja-Nein-Schalter, `04` 15.2). Die Ausnahme A-3 gilt damit auch für
EPG-Quellen (`12`). Die Form (Spalte, API-Feld, Schema) steht in Stufe 2 fest; die Funktion (Abruf einer
EPG-Quelle im Heimnetz) und ihre Abnahme kommen in Stufe H. Das Feld fehlt in der Verwaltung, bis Stufe H gebaut
ist; bis dahin lehnt der Server für EPG-Quellen Loopback und Adressen im Heimnetz ab.

Abschnitt **Einstellungen** (`SettingRow`): **Vorschauzeitraum 7 Tage** (1–14; Vorschlag, `09`), Satz
«So weit in die Zukunft zeigt das Programm und plant Serienaufnahmen.» Vergangene Sendungen bleiben
24 Stunden (`03` DR-20). Ein EPG-Ausfall beeinträchtigt das Fernsehen nicht (Satz). Hinweis: «Die
Programmdaten liegen in einer eigenen Datei und sind nicht Teil der Sicherung; nach einer Wiederherstellung
lädt Slouchcat sie neu.» (`18` 4.4; entschieden am 28. November 2026, E-28-24 (a), `09` F-1)

**Leer:** «Noch keine Programmdaten. Ohne sie läuft Fernsehen trotzdem, aber Programm, Erinnerungen
und Serienaufnahmen fehlen.» + «EPG-Quelle hinzufügen».

### 3.11 LA-11 EPG-Zuordnungen (Stufe 2)

**Aufbau:** `ToggleToolbar` mit Zahlen: Alle 584 · Automatisch sicher 531 · **Unsicher 22** · Von Hand
19 · **Fehlt 12** · Bewusst ohne 0. Suche. `DataTable`:

| Spalte | Beispiel |
|---|---|
| Sender | 1 SRF 1 |
| Zuordnung | «XMLTV Schweiz und Deutschland › SRF1.ch» |
| Art | automatisch · von Hand · fehlt · bewusst ohne |
| Grund | «gleiche Kennung (tvg-id)» · «Name ähnlich (92 %)» |
| Vorschau | «20:10 Happy Day · 22:00 Tagesschau Nacht» |
| Aktionen | «Bestätigen» (macht «unsicher» zu «von Hand») · «Ändern …» · «Entfernen» · «Ohne Programmdaten» |

**Ablauf «Zuordnung korrigieren»:** «Ändern …» öffnet eine Auswahl mit Suche über alle Kanäle aller
EPG-Quellen («ZDFinfo» findet «ZDFinfo.de», «zdf.info.de»), je Treffer Quelle und die nächsten zwei
Sendungen zur Kontrolle; Auswahl speichert als «von Hand». Je Sender gilt **genau eine** Quelle; ein
Zusammenführen mehrerer EPG-Quellen für einen Sender gibt es nicht (`03` DR-19, Ausschluss in LTV-005).
Zuordnungen von Hand überstehen jede Aktualisierung von Quellen und EPG (LTV-018).

Knopf «Automatisch zuordnen» (oben): ordnet nur Sender ohne Zuordnung neu zu und zeigt das Ergebnis
als `toast` «9 Sender zugeordnet, 3 bleiben ohne».

### 3.12 LA-12 Aktive Streams

**Zweck:** jeder laufende **Eingang** mit allem Technischen (Auftrag 9.5). Die einzelnen Wiedergaben je
Gerät stehen wie bisher auf «Aktive Wiedergaben» (LA-21).

**Aufbau:** `StatusStrip`: Eingänge 6 von 8 · Zuschauer 4 · Aufnahmen 2 · Umwandlungen 2 · ein
38,4 Mbit/s · aus 22,1 Mbit/s. `ToggleToolbar` Grund: Alle · Zuschauer · Aufnahme · Dauerhaft ·
Vorgeladen · Automatisch · Zeitplan · Karenz · Zurückgestellt · Gestört. Kachelraster `StreamTile`
(Pfeiltasten im Raster wie `StreamsPage.tsx`) oder Tabelle (Umschalter):

| Feld | Beispiel SRF zwei |
|---|---|
| Sender | 2 SRF zwei |
| Aktive Quelle | «Kabelanbieter Schweiz» (Hauptquelle) bzw. «Ersatzquelle 2: Xtream» |
| Empfangsstatus | Verbindet · Startet (mit Grund: «warte auf Bildanfang») · Läuft · Wartet (Wiederverbindung, nächster Versuch in 10 s) · Gestört · Zugang prüfen (nächster Versuch in 30 Min.) · Karenz (endet in 22 s) · Zurückgestellt mit Grund: «ein Abnehmer braucht den Platz» (API-Ursache `yielded`, `08` `LiveIngest`; E-28-30 (a)) oder «konnte nicht starten» (Ursache, Versuche) · Endet (`04` 5.1, `08`) |
| Grund | Zuschauer · Aufnahme · Dauerhaft · Vorgeladen · Automatisch · Zeitplan «Abends» · Prüfung |
| Laufzeit | 1 Std. 41 Min. |
| Zuschauer | 1 |
| Aufnahmen | **2** (Zahl erst ab 2; läuft genau eine, steht «Aufnahmen laufen», `12` SM-45) |
| Bitrate | 7,4 Mbit/s |
| Bild | H.264 · 1920 × 1080 · 50 Halbbilder/s |
| Ton | AAC Stereo (de), AC-3 5.1 (de) |
| Umwandlung | «1 direkt · 0 umgewandelt» bzw. «1 umgewandelt (Hardware QSV)» |
| Speicher | Startpuffer 12 MB · Timeshift 3,1 GB (1 Puffer) · Aufnahmen gesamt 2,9 GB |
| Fehler | «2 Bildaussetzer in 10 Min.» oder – |

Aufgeklappt: **Zuschauer** (Abschnitt 4) mit Konto, Profil, Gerät, Modus («direkt», «umgewandelt 720p»),
«Live» oder «zeitversetzt»; wie heute bei Videos. **Aufnahmen erscheinen nur als Zahl ab 2, sonst als
«Aufnahmen laufen», ohne Konto, ohne Profil, ohne Titel, ohne Kennung** (`03` DR-17, `07` 5.1, `12` SM-45,
Review 2 RD-06, Review 6 RT-19): Ein Eingang ist ein Sender zu einer Zeit, und mit dem Konto daneben verriete
das öffentliche Programm den Titel.

**Aktionen** je Eingang: «Neu verbinden» · «Zur nächsten Quelle wechseln» (ab Stufe 3) · «Beenden». Beenden
(`ConfirmDialog` danger): «Empfang von SRF zwei beenden? 1 Zuschauer wird unterbrochen, laufende Aufnahmen
bekommen eine Lücke. Dauerhafte Sender startet Slouchcat danach wieder.» [Abbrechen] [Beenden]. Wer einen
Sender aus dem Angebot nehmen will, deaktiviert ihn (LA-05, T-29); wer einen Zugang sofort stilllegen muss,
entfernt oder ändert die Quelle (Grundsatz 6).

**Leer:** «Gerade empfängt Slouchcat keinen Sender.»

### 3.13 LA-13 Überwachung und Diagnose

**Aufbau:**

1. **Jetzt** (`DataTable`, sortiert nach Schwere): nicht erreichbare Sender («ZDFinfo · seit 20:12 ·
   alle Quellen fehlgeschlagen · nächster Versuch 20:43»), fehlerhafte Streams («arte · kein Bild seit
   20:38», «phoenix · kein Ton seit 20:30»; ein stehendes Bild in einem sonst laufenden Strom erst ab Stufe E,
   `18` 4.12), laufende Wiederverbindungen, «Quelle lehnt eine weitere Verbindung ab», zurückgestellte
   Dauersender mit Ursache («ein Abnehmer braucht den Platz», API `yielded`, E-28-30 (a); «konnte nicht starten») und Versuchen, Quellen mit «Zugang prüfen». Dazu je Quelle, deren vorsorglicher
   Empfang ruht: «Xtream Beispielanbieter · vorsorglicher Empfang ruht bis 20:28 · Muster A (lehnte eine
   weitere Verbindung ab), 1. Mal» bzw. «… ruht bis morgen 02:10 · Muster B (trennte die ältere Verbindung),
   Ein-Strom-Betrieb, 3. Mal» (Fristen 30 Minuten, 6 Stunden, 24 Stunden; `04` 14.1). Je Zeile «Prüfen»,
   «Sender bearbeiten» (Sprunglink, öffnet in LA-06 «Quellen»).
2. **Letzte 7 Tage** (Aufklapper, zu, Zusammenfassung «14 Ausfälle · 38 Wiederverbindungen · 6
   Quellwechsel»): `HeatGrid` Ausfälle je Stunde × Tag; Tabelle je Sender: Ausfälle, Dauer gesamt,
   Wiederverbindungen, Quellwechsel. Kein Qualitätsverlauf darüber hinaus (LTV-011: kein historisches
   Bewertungssystem).
3. **Protokoll** (`ActivityFeed`/`DataTable`, Filter Sender, Art, Zeitraum): «20:12:04 ZDFinfo · Quelle
   ‹Kabelanbieter Schweiz› liefert keine Daten (Stillstand 10 s) · Wiederverbindung nach 1 s», «20:13:30
   ZDFinfo · Wechsel auf Ersatzquelle 2 ‹Xtream›», «20:14:02 ZDFinfo · Ersatzquelle 2: Anmeldung abgelehnt
   (403), Quelle lehnt eine weitere Verbindung ab». Texte ohne Zugangsdaten, Adressen nur als Host.
   Freigaben fester Ziele stehen hier ebenfalls (ab Stufe H).
4. **Regeln der Überwachung** (Aufklapper, zu, Zusammenfassung «Meldung nach 10 Min. · Prüfungen sparsam»),
   nur lesen; die eine Einstellung dazu steht global in LA-09:

   | Regel | Wert | Quelle |
   |---|---|---|
   | Wiederverbindung | feste Leiter 1, 2, 5, 10, 20 Sekunden, danach «gestört»; bei dauerhaftem Haltegrund langsamer weiter (60 s, dann 300 s, ab einer Stunde 900 s); nicht einstellbar | `04` 14.1, `07` W-8 |
   | Stillstand | 10 Sekunden ohne Daten; bei HLS-Quellen der grössere Wert aus 10 Sekunden und dem Anderthalbfachen der Zieldauer | `04` 14.1 |
   | Startfristen | bis zum ersten Byte 15 s je Versuch; bis «läuft» gespeicherte Bildgruppe plus 5 s (15 bis 45 s); bis zum ersten Segment einer Sitzung zusätzlich, zusammen höchstens 90 s | `04` 14.1 |
   | Administrator benachrichtigen | wenn ein dauerhaft oder nach Zeitplan empfangener Sender oder der Sender einer laufenden oder in 30 Minuten beginnenden Aufnahme länger als **10 Minuten** gestört ist; einmal je Quelle und Stunde | `04` 10.2, 14.8; E-28-32 (A), F-19 |
   | Prüfung ruhender Sender | je Sender ab Werk höchstens einmal in 24 Stunden (Takt aus LA-09, Marcos Wort vom 30. November 2026), auch über einen Neustart; nicht bei Quellen, deren vorsorglicher Empfang gerade ruht; nur Lieblingssender irgendeines Profils, Sender mit Aufnahme in 24 Stunden (und 30 Minuten vor Beginn), Sender mit Zeitplan vor dem Fenster; übrige nur, wenn global eingeschaltet (LA-09), dann einmal je Tag im Nachtfenster; eine Prüfung endet, sobald der Strom läuft, spätestens mit den Startfristen; eine zugleich, 5 Sekunden Pause; nie bei einer Quelle, von der gerade empfangen wird | `05` 9.5, `04` 14.2 |

   Satz: «Eine Liste mit 10'000 Sendern wird nicht reihum geprüft.»

**Diagnose eines Senders** (`?channel=$id`): Kopf mit Sender und Zustand; Knopf **«Jetzt prüfen»**:
verbindet einmal mit jeder Quelle nacheinander (nicht, wenn von derselben Quelle gerade empfangen wird;
dann Hinweis), liest bis der Strom läuft, höchstens bis zu den Startfristen, und zeigt je Quelle: erreichbar ja/nein, Antwortzeit, Zeit bis
zum ersten Bild, Bild-Codec und Auflösung, Ton-Spuren, Untertitel, Bitrate, kein Ton erkannt, Meldung des
Servers in Klartext. Für Ziele im Heimnetz ausserhalb der festen Ziele nur «Ziel im Heimnetz nicht
freigegeben» (kein Verbindungsversuch). Knopf **«Technische Angaben kopieren»**: Text aus dem Server, durch
die Schwärzung (nur Schema und Host, keine Kopfzeilen-Werte, keine Zugangsdaten). Darunter Verlauf dieses
Senders (Protokoll gefiltert).

### 3.14 LA-14 Aufnahmen (DVR-Einstellungen, Stufe 5)

`SettingRow` + `SaveBar`:

| Einstellung | Vorgabe (Vorschlag) | Werte | Quelle |
|---|---|---|---|
| Standard-Vorlauf | **2 Minuten** | 0 · 1 · 2 · 5 · 10 · 15 · 30 | `11` 1 |
| Standard-Nachlauf | **10 Minuten** | 0 · 5 · 10 · 15 · 30 · 60 | `11` 1 |
| Vorschlag für die Aufbewahrung | **bis das Profil löscht** | 7 · 14 · 30 · 90 Tage · bis das Profil löscht; nur Vorschlag (entschieden am 28. November 2026, E-28-47 (a), `03` F-10) | `03` DR-18; `11` 8.2 |
| Längste Sofortaufnahme «bis ich stoppe» | **4 Stunden** | 1–12 | `11` 1 |
| Geplante Aufnahmen an Programmänderungen anpassen | **an** | an/aus; Satz «Laufende Aufnahmen werden verlängert, nie gekürzt.» | `11` 2.3 |
| Termine im Voraus planen | Serien: so weit wie die Programmdaten; wiederkehrend: 14 Tage | nur Anzeige. **So gebaut (Stufe 6):** «Serien: so weit wie die Programmdaten (N Tage) · wiederkehrend: 14 Tage», Hilfe «höchstens 50 Termine je Regel», Link «Ändern unter EPG»; die Zeile steht wie in dieser Tabelle vor «Höchstzahl» (im ersten Bau stand sie danach; Korrekturrunde Web `aa911e72`, Gestaltungsprüfung N1) | `11` 2.1 |
| Höchstzahl gleichzeitiger Aufnahmen | **keine Grenze** | Zahl 1 bis 100 oder keine (Schutz der Hardware, nicht des Anbieters). Satz: «Ist die Zahl erreicht, startet eine weitere Aufnahme nicht und wird mit ‹Server ausgelastet› gemeldet. Eine laufende Aufnahme endet nie deswegen.» | entschieden am 28. November 2026 (E-28-49 (B), F-21); `03` LTV-008.27, `07` `live_config.dvr_max_concurrent`, `08` `maxConcurrent`, `11` K-3, 8.3 |

Sätze im Kopf: «Aufnahmen speichern das Signal in Originalqualität, ohne Neucodierung. Alle
empfangenen Ton- und Untertitelspuren bleiben erhalten.» (LTV-020) · «Die Aufbewahrung ist nur ein
Vorschlag, den der Planer vorfüllt. Gelöscht wird automatisch nur, was ein Profil selbst eingestellt hat:
Aufbewahrungsfrist und ‹behalte die letzten N Folgen›. Ist das Kontingent eines Kontos voll, nimmt Slouchcat
nicht auf und meldet es dem Profil und dem Hauptprofil. Eine laufende Aufnahme läuft zu Ende, auch wenn sie
dabei über das Kontingent wächst; danach werden neue abgelehnt.» (Marco, 28.11.2026; E-28-47 (a), E-28-46 (a);
E-28-46 (a) ist eine Abweichung vom Auftrag auf Marcos Wort zu Auftrag 15.1, `02` AW-5; `11` 8.1) · «Aufnahmen laufen
auch, wenn niemand angemeldet ist.» · «Der Empfang startet 30 Sekunden vor Beginn des Vorlaufs (LA-09).»

### 3.15 LA-15 Timeshift (Stufe 4)

| Einstellung | Werksvorgabe | Werte | Quelle |
|---|---|---|---|
| Höchstdauer je Zuschauer | **60 Minuten** (Beispielinstanz: 2 Stunden, so im Mockup: «Werksvorgabe 1 Stunde, eingestellt 2 Stunden») | 15 · 30 · 60 · 120 · 240 Minuten | `04` 14.6, `03` DR-07 |
| Deckel über alle Puffer | **der kleinere Wert aus 20 % des beim Einrichten freien Platzes und 50 GB** | Zahl in GB | `04` 14.6 |
| Wenn der Deckel erreicht ist | nur Anzeige: «Slouchcat kürzt zuerst den ältesten Teil des grössten Puffers, nie unter 5 Minuten. Die betroffenen Zuschauer sehen die kürzere Rückspulgrenze.» | – | `04` 14.6, `10` 10 |

Sätze: «Jeder Zuschauer hat seinen eigenen Puffer ab dem Einschalten. Beim Senderwechsel und am Ende
der Wiedergabe wird er gelöscht. Es gibt keinen gemeinsamen Puffer und kein Archiv.» (LTV-007) ·
«Der kurze Startpuffer für schnelles Umschalten (15 Sekunden, bei langen Segmenten bis 30 Sekunden) ist davon
getrennt und nicht einstellbar.» (`04` T-7, 14.3; eine Einstellung der Ringlänge gibt es nicht) · Rechenhilfe als `StatTile`: «Bei 8 Mbit/s braucht ein voller Puffer von 60
Minuten etwa 3,6 GB.» (`04` 15.1). Ob Profile Timeshift dürfen, steht in den Konten (LA-22) und Profilen.

### 3.16 LA-16 Speicher (Stufen 4 und 5)

**Aufbau:**

1. **Drei Speicherorte** als Karten (je eine `DashCard`), Kopfzeile mit Zustand (`04` T-25):

   | Speicherort | Feld | Beispiel | Stufe |
   |---|---|---|---|
   | Startpuffer | Grösse (Byte-Budget, LA-09); **kein Ort** | **Arbeitsspeicher des Servers**, immer · 96 von 512 MB. Eine Ortswahl (Ordner, RAM-Disk) gibt es nicht (entschieden am 28. November 2026, E-28-10 (b), `04` F-2; Abweichung vom Auftrag auf Marcos Wort (E-28-10, 28. November 2026) zu LTV-019 Punkt 1); «Ändern …» öffnet den Dialog «Grösse des Startpuffers» mit dem Byte-Budget (`07` `live_config.ring_budget_mb`, dasselbe Feld wie in LA-09); die Ringlänge ist keine Einstellung (`04` T-7); «Prüfen» fehlt | 1a |
   | Timeshift | Pfad, Art, frei/belegt, Deckel (LA-15) | `<cache>/live/timeshift` · SSD (ext4) · 18,4 GB belegt · 256 GB frei | 4 |
   | Aufnahmen | Pfad, Art, frei/belegt, globale Grenze | `/recordings` · Netzlaufwerk (NFS) · 1,2 TB von 4 TB | 5 |

   Je Karte: `StorageMeter`, Zustand (`StatusDot`): «Bereit» · «Nicht beschreibbar» · «Netzlaufwerk
   nicht eingehängt: Slouchcat schreibt nicht auf die lokale Platte darunter» · «Fast voll» · «Voll»;
   Knöpfe «Prüfen», «Ändern …». Slouchcat schreibt nie an einen Ort, den der Administrator nicht gewählt
   hat; einen stillen Ausweichordner gibt es nicht.
2. **Grenzen** (`SettingRow` + `SaveBar`):

   | Einstellung | Vorgabe | Quelle |
   |---|---|---|
   | Aufnahmen insgesamt höchstens | **ohne Grenze** (oder Zahl in GB/TB) | `11` 8.3 |
   | Mindestens frei lassen: Aufnahmen | **der grössere Wert aus 20 GB und 5 %** | `04` 14.6 |
   | Mindestens frei lassen: Timeshift | **der grössere Wert aus 5 GB und 5 %** | `04` 14.6 |
   | Warnen, wenn frei weniger als | **Mindestreserve + 10 %** | `11` 8.3 |
   | Vorgabe-Kontingent für neue Konten | **20 GB** (rund 5,5 Stunden HD bei 8 Mbit/s) | entschieden am 28. November 2026 (E-28-39, F-20; `03` F-2, LTV-008.12, LTV-019.11); `13` H-6 |

3. **Belegung je Konto** (`DataTable`, Stufe 5): Konto (E-Mail) · Kontingent · belegt · Anteil
   (`ProgressBar`) · Anzahl Aufnahmen · geplant in 7 Tagen (Prognose in GB) · Fehlerzustände (Zahl) ·
   Zustand («≥ 90 %» warning, «voll» danger) · Link «Kontingent ändern» (LA-22). Keine Titel, keine
   Profile, keine Sender, keine Zeiten (`03` DR-17, `11` 4.3).
4. **Aufräumen** (Aufklapper, zu, Zusammenfassung «Verwaiste Dateien: 1,2 GB · zuletzt heute 03:00»):
   «Nach einem Absturz können Pufferdateien liegen bleiben. Slouchcat löscht Timeshift-Dateien beim Start
   und verwaiste nach 60 Sekunden ohne Sitzung; verwaiste Aufnahmedateien prüft die Aufräumarbeit.»
   [Jetzt aufräumen] (`04` 14.5, `08` `deleteLiveOrphanRecordingFiles`). Laufende Aufnahmen sind immer
   geschützt (Satz).

**Ablauf «Speicherort wechseln»** (Dialog in Schritten):

1. **Neuer Pfad:** Auswahl aus den als schreibbar eingebundenen Ordnern des Containers (Regel 4, Wurzeln
   wie ADR 0029; `PathList`), kein freies Tippen ausserhalb.
2. **Prüfungen** (automatisch, je Zeile ✓ oder ✗ mit Satz):
   - Ordner vorhanden und beschreibbar (Probedatei angelegt und gelöscht);
   - freier Platz «3,4 TB frei» gegen die Mindestreserve;
   - Art erkannt «Netzlaufwerk (SMB)»; bei Netzlaufwerk: eingehängt (Markerdatei und Gerät verschieden vom
     Elternordner);
   - nicht der Medienordner (der ist schreibgeschützt eingebunden) und nicht derselbe Ort wie ein anderer
     Speicherort (Warnung, kein Fehler).
3. **Bestehende Inhalte:** Timeshift: «Laufende Puffer bleiben am alten Ort, bis sie enden. Neue entstehen
   am neuen Ort.» Aufnahmen: Neue Aufnahmen gehen an den neuen Ort; eine laufende schreibt am alten zu Ende
   (`11` 10.5). Bestehende Aufnahmen nach F-17 (entschieden am 28. November 2026, E-28-51 (A)): Sie bleiben
   am alten Ort abspielbar, der alte Ort bleibt «nur lesen» eingetragen, bis er leer ist. Kein automatisches
   Verschieben (LTV-019). Den Speicherort des Startpuffers gibt es nicht (E-28-10 (b)); gewechselt werden nur
   die Orte für Timeshift und Aufnahmen.
4. **Bestätigen:** «Neue Aufnahmen ab jetzt in `/mnt/aufnahmen-neu`.»

Ein Fehlschlag (✗) sperrt «Weiter» und öffnet den Aufklapper mit der Erklärung.

### 3.17 Geänderte bestehende Seiten im Einzelnen

**LA-20 Verwaltungsübersicht:** neue `DashCard` «Live-TV» in der Reihe der Bereichskarten:
«Eingeschränkt · 4 Zuschauer · 2 Aufnahmen laufen · 13 Sender gestört» → LA-01. In «Aktive Wiedergaben»
erscheinen Live-Zuschauer als `StreamRow` («Anna · SRF zwei · Wohnzimmer-TV · Live»). «Braucht
Aufmerksamkeit» übernimmt die Fehler aus LA-01 (höchstens drei, Link «Alle in Live-TV»).

**LA-21 Aktive Wiedergaben:** `ToggleToolbar` bekommt «Live-TV» neben Video, Hörbuch, Podcast, Radio.
`StreamTile` für Live (`03` DR-17, wie heute Titel bei Videos): Senderlogo und Name, laufende Sendung
(öffentliche Programmangabe), Konto, Profil, Gerät, Modus (direkt/umgewandelt, Hardware), Auflösung,
Bitrate, «Live» oder «−12:30 zeitversetzt», seit; Aktion «Beenden» (bestehend). Für die **Wiedergabe einer
Aufnahme** (Stufe 5; sie ist ein Strom und zählt zu den Grenzen, `03` DR-12): Kachel «Private Aufnahme» mit
Konto, Profil, Gerät und nur **grober Technik** (Direktweg oder Umwandlung, Zielqualität wie «720p»), **ohne
Titel, ohne Sender, ohne Zeit und ohne Quellparameter** (Auflösung, Bildrate und Bitrate der Quelle fehlen;
sonst liesse sich die Kachel über die Technik einem Eingang in LA-12 zuordnen, `12` SM-45, Review 6 RT-19). Laufende
Aufnahmeprozesse erscheinen hier nicht (sie sind keine Wiedergabe). `StatusStrip`-Bandbreite enthält
Live-TV.

**LA-22 Konten und Einladungen:** In `AccessForm` ein neuer Block (Aufklapper, zu) «Live-TV · an ·
Aufnahmen an (200 GB) · Timeshift an»:

```
[■] Live-TV          Das Konto darf Live-TV nutzen. Das Hauptprofil entscheidet für seine Profile.
[■] Aufnahmen        Kontingent [200] GB   (leer = Vorgabe 20 GB)    belegt 142 GB
[■] Timeshift        Anhalten und Zurückspulen bis zum eigenen Einschalten.
ⓘ Live-TV kennt keine Altersprüfung. Profile mit Altersgrenze sehen alle Sender, wenn das
  Hauptprofil sie freigibt.
```

- Werkseinstellung, entschieden am 28. November 2026 (E-28-09 (a) mit (i), `03` F-1): **neue Konten aus**;
  bei Einführung alle Konten mit der Rolle Administrator an, alle anderen aus (`07` W-24, `07` F-2); dieselbe
  Werkseinstellung für «Timeshift» und «Aufnahmen». Die frühere Fassung «für bestehende Konten alles aus» ist
  damit nachgezogen. Profile mit Altersgrenze haben ab Werk alles aus (`03` DR-01); das stellt das
  Hauptprofil, nicht der Administrator.
- «Aufnahmen» und «Timeshift» nur wählbar mit «Live-TV» (`03` DR-22).
- Senkt der Administrator das Kontingent unter die Belegung: Hinweis «Belegt sind 142 GB. Neue
  Aufnahmen werden abgelehnt, bis das Konto Platz freigibt. Es wird nichts gelöscht.» (`11` 8.1)
- Schaltet er Live-TV oder Aufnahmen aus: Satz nach E-28-41 (a) (entschieden am 28. November 2026, `03`
  F-7): «Laufende Wiedergaben enden. Laufende Aufnahmen enden als ‹abgebrochen›. Geplante Aufnahmen ruhen.
  Vorhandene Aufnahmen bleiben gespeichert und zählen zum Kontingent, sind für die Profile aber nicht
  sichtbar, bis das Recht zurückkommt.» Schaltet er Live-TV aus, dazu: «Das Hauptprofil kann die Aufnahmen
  seiner Profile mit Altersgrenze weiter sehen und löschen, aber nicht abspielen.» (Ausnahme A-12, E-28-42 (a))
- Bestehende Grenzen (gleichzeitige Streams, Bitrate, Auflösung, Umwandlung) bleiben in `LimitFields`
  und gelten für Live-TV mit; kein eigenes Feld (`03` DR-12).
- **Kontenliste:** Spalte bzw. `Chip` «Live-TV» (an/aus), Filter «Mit Live-TV».
- **Kontodetail:** Zeile «Aufnahmen: 142 von 200 GB · 31 Aufnahmen» (keine Titel); im Mockup zeigt das
  Kontodetail nur das Neue (`19` 6).
- **Einladung:** derselbe Block im Einladungsformular (Rechte und Kontingent gehen auf das neue Konto über).
- «Konto des Administrators» heisst jedes Konto mit der Rolle Administrator (Zusatz (i) von E-28-09, `07` F-2).

**LA-23 Hintergrundjobs:** neue Gruppe «Live-TV» mit Zeitplänen und Fortschritt wie bestehende Jobs. Namen
mit Präfix `livetv.` (`07` W-18); wo `09`, `11` einen Namen festlegen, gilt er, sonst Vorschlag:

| Jobart | Anzeige | Zeitplan | Stufe |
|---|---|---|---|
| `livetv.sources.poll` / `livetv.sources.refresh` (Vorschlag, Muster `podcast.poll`/`podcast.fetch`) | Senderlisten aktualisieren (wählt fällige Quellen, je Quelle ein Lauf) | Planer alle 15 Min. | 1b (von Hand 1a) |
| `livetv.logo.fetch` (Vorschlag) | Logos holen | gedrosselt | 1a |
| `livetv.epg.poll`, `livetv.epg.import` | Programmdaten laden | je EPG-Quelle (LA-10) | 2 |
| `livetv.epg.reconcile` | Programmänderungen mit Planungen und Erinnerungen abgleichen | nach jedem EPG-Import | 2 |
| `livetv.reminder.fire` | Erinnerungen zustellen | je Erinnerung | 2 |
| `livetv.channels.check` (Vorschlag) | Verfügbarkeit ruhender Sender prüfen (LA-13) | nach den Regeln aus `05` 9.5 | 3 |
| `livetv.dvr.expand` | Termine aus Serien und wiederkehrenden Regeln berechnen | nach EPG-Import, täglich | 6 (so gebaut: Zeitplan täglich und nach jedem Abgleich mit neuen Programmdaten, dazu als Ereignis bei Recht zurück und «Sender wieder sichtbar»; der Satz der Jobgruppe nennt das Planen der Aufnahmeregeln) |
| `livetv.dvr.retention` | Aufbewahrungsfristen und «behalte N» anwenden | stündlich | 5 |
| `livetv.dvr.purge` | Dateien gelöschter Aufnahmen entfernen | nach Bedarf | 5 |
| Zusatzaufgaben von `jobs.prune` | alte Importberichte, Programmdaten nach 24 Stunden | wie heute | 1a, 2 |

Laufende Aufnahmen, der Aufnahmeplaner und der Empfang sind **keine** Jobs und erscheinen hier nicht (sie
laufen im Dienst `live`; LA-01, LA-12; `04` 8). Satz in der Jobgruppe: «Pausieren hält Importe und Prüfungen
an, nie Empfang oder Aufnahmen.»

**LA-24 Benachrichtigungen (Verwaltung):** In der Liste der Fehlerquellen neue Einträge, die über das
bestehende Ereignis «Fehler» an Administratoren gehen: «Live-TV: Sender länger ausgefallen» (Regel LA-13),
«Live-TV: Import einer Senderliste fehlgeschlagen», «Live-TV: Programmdaten veraltet», «Live-TV:
Speicherort voll oder nicht eingehängt». Nicht an den Administrator: abgelehnte Aufnahmen einzelner Konten
(gehen an Profil und Hauptprofil). Neu: «Live-TV: Dauersender zurückgestellt», wenn ein Dauersender länger als
10 Minuten nicht empfangen wird (weil er Platz gemacht hat oder nicht starten konnte), einmal je Sender und
Stunde, und beim Hochfahren einmal mit der Zahl der zurückgestellten Sender (entschieden am 28. November 2026,
E-28-32 (A), E-28-30 (a); `04` 5.1, 10.2). Das Ruhen des vorsorglichen Empfangs einer Quelle meldet Slouchcat
nicht (nur Anzeige in LA-13).

**LA-26 Meine Medien:** Eintrag «Live-TV» in der Liste zum Ordnen und Ausblenden. Satz: «Ausblenden
entfernt nur den Eintrag aus der Navigation. Wer Live-TV darf, regeln die Konten.» Das Ausblenden betrifft
nur das Band «Meine Medien»; der Eintrag oben neben Start und Suche hängt nur am Recht und bleibt (Festlegung
des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt; `20` NF-7).

**LA-27 Server › Update** (entschieden am 28. November 2026, E-28-48 (a), `04` F-6; `04` 14.8; `08` `getLiveUpdateImpact`): Vor der Bestätigung: `Notice`
warning «2 Aufnahmen laufen, 1 beginnt in den nächsten 15 Minuten. Ein Update unterbricht sie (Lücke von
etwa einer Minute).» [Trotzdem aktualisieren] [Später]. Nur Zahlen, keine Titel, keine Sender, keine Konten.

**LA-28 Sicherung:** Hinweise «Aufnahmen und Puffer sind nicht Teil der Sicherung. Gesichert werden Quellen,
Sender, Zuordnungen und Planungen.» · ab Stufe 2 «Programmdaten liegen in einer eigenen Datei und werden
nach einer Wiederherstellung neu geladen.» Verschlüsselte Zugangsdaten der Quellen werden in einer «Sicherung
ohne Geheimnisse» geleert (entschieden am 28. November 2026, E-28-11 (a), `12` F-4); Satz: «Nach einer
Wiederherstellung gibst du die Zugänge der Quellen neu ein.»

---

## 4. Privatsphäre

Grundlage: Aufnahmen gehören dem Profil (LTV-009); Marcos Auslegung vom 28.11.2026: Der Administrator
sieht nie Titel fremder Aufnahmen, nur Belegung je Konto und technische Zustände; `03` DR-17. Für laufende
Wiedergaben gilt die bestehende Regel der Verwaltung weiter (heute zeigt «Aktive Wiedergaben» Konto,
Profil und Titel, `server/internal/model/model.go` `AdminStream`). **Neu klargestellt** (Review 2 RD-06):
Nirgends steht ein Konto neben dem Sender einer laufenden Aufnahme, weil das öffentliche Programm daraus den
Titel verrät.

| Ort | Sichtbar | Nicht sichtbar |
|---|---|---|
| LA-21 Live-Zuschauer | Konto, Profil, Gerät, Sender, laufende Sendung (öffentliche Programmangabe), Modus, Technik | – (wie heute bei Videos) |
| LA-21 Wiedergabe einer Aufnahme | «Private Aufnahme», Konto, Profil, Gerät, grobe Technik (Direktweg oder Umwandlung, Zielqualität) | Titel, Sender, Aufnahmezeit, Quellparameter |
| LA-12 Eingang | Zuschauer wie LA-21; Aufnahmen als **Zahl ab 2**, sonst «Aufnahmen laufen» | Konto, Profil, Kennung und Titel einer Aufnahme |
| LA-01 Aufnahmen | Zahl laufend/geplant, Spitze gleichzeitiger Aufnahmen je Stunde | Titel, Konten, Profile, Sender |
| LA-16 Belegung | Konto, Kontingent, Belegung, Anzahl, Prognose, Zahl der Fehlerzustände | Titel, Profile, Sender, Zeiten |
| LA-22 Kontodetail | Belegung und Anzahl | Titel |
| LA-06 Nutzung | Zahl der Favoriten und geplanten Aufnahmen des Senders | Konten, Profile |
| LA-27 Update | Zahl laufender und bald beginnender Aufnahmen | alles andere |
| Protokolle (LA-13), Fehlerring | Sender, Quelle (Host), technische Meldung; bei Aufnahmen nur deren Kennung | Konto, Profil, Titel, Zugangsdaten |
| Statistiken | Sehzeit je Profil wie heute, ohne Sender | Aufnahmetitel |

Fehlersuche an einer einzelnen Aufnahme (z. B. «warum unvollständig?») geschieht über die Kennung der
Aufnahme in Protokollzeilen (nur Kennung, Sender, Zeit, Grund; ohne Konto und Profil), nicht über ihren
Titel. Der Administrator kann fremde Aufnahmen nicht abspielen und nicht löschen; er kann nur das
Kontingent ändern; auch in einer Notlage (Speicher voll) löscht er keine Aufnahmen eines Kontos (entschieden
am 28. November 2026, E-28-45 (A), F-18).

---

## 5. Hinweise zur Verantwortung (Texte auf den Seiten)

Als `Notice` info, zuklappbar mit Zusammenfassung «Verantwortung für Quellen»; Schlüssel
`live.admin.responsibility.*`.

| Text | Ort | Wortlaut (Vorschlag) |
|---|---|---|
| V-1 | LA-01 Fuss, LA-02 Kopf | «Du bist dafür verantwortlich, dass du die eingetragenen Quellen nutzen und im Haushalt verteilen darfst. Slouchcat prüft keine Nutzungsrechte.» |
| V-2 | LA-02, LA-03 Schritt 1 | «Slouchcat zählt keine Verbindungen je Anbieter und kennt keine Abos. Wie viele gleichzeitige Verbindungen dein Anbieter erlaubt, musst du selbst im Blick behalten.» |
| V-3 | LA-03 Schritt 2a, LA-10 | «Mit dieser Freigabe darf Slouchcat für diese Quelle genau diese Ziele in deinem Heimnetz aufrufen. Gib nur Geräte frei, die du kennst. Andere Quellen und andere Teile von Slouchcat bleiben vom Heimnetz getrennt.» |
| V-4 | LA-06 Empfang, LA-09 | «Jeder dauerhaft, vorgeladen oder nach Zeitplan empfangene Sender belegt eine Verbindung zur Quelle, auch ohne Zuschauer.» |
| V-5 | LA-03 Test bei DRM | «Kopiergeschützte Streams spielt Slouchcat nicht ab und umgeht keinen Schutz.» |
| V-6 | LA-03 Xtream | «Von Xtream-Zugängen übernimmt Slouchcat nur Live-TV. Filme und Serien des Anbieters werden nicht übernommen.» |
| V-7 | LA-09 «Vorladen» und Abschnitt «Quellen», LA-03 Schritt 5 | «Zugang mit nur einer Verbindung? Dann lass ‹Vorladen für Sender dieser Quelle› ausgeschaltet; das ist der Werkszustand. Für Sender dieser Quelle lädt Slouchcat dann nichts vorsorglich. Slouchcat zählt keine Verbindungen und kennt keine Anbieterlimits.» (E-28-02 (b), E-28-29 (b)) |

---

## 6. Gestaltungsfragen (alle entschieden)

Erledigte oder in ein anderes Dokument gewanderte Fragen bleiben mit ihrer Nummer stehen. Alle Fragen sind
**entschieden am 28. November 2026** (`20`, Abschnitt «Deine Antworten vom 28. November 2026»); die Varianten
bleiben zur Nachvollziehbarkeit stehen, nicht gewählte heissen «verworfen».

**F-13 Eigener Bereich oder Seite unter «Medien».** → `20` E-28-15; **entschieden am 28. November 2026: (C)**.
(A) eigener Bereich «Live-TV» mit acht Reitern, immer sichtbar (verworfen); (B) eine Seite «Live-TV» unter
«Medien» mit Reitern wie Radio (verworfen); (C) eigener Bereich, aber nur sichtbar, sobald eine Quelle besteht
oder der Administrator «Live-TV einrichten» wählt (**gewählt**). Genug Platz für die vielen Seiten, und Server
ohne Live-TV sehen nur einen Eintrag «Live-TV einrichten» in der Übersicht statt eines leeren Bereichs (1.1,
LA-20). Dazu: kein eigener Hauptschalter; die Konto-Rechte genügen.

**F-14 Neue Sender aus einer Quelle sofort anbieten?** → `20` erledigt (Anhang A) **Erledigt durch `03` DR-16:** ab Werk aktiv,
einstellbar je Quelle (`07` W-6). Die frühere Empfehlung «ab Werk aus» ist zurückgezogen; der Hinweis
bleibt, dass Xtream-Listen mit 10'000 Einträgen dann sofort für Zuschauer erscheinen. Wer das nicht will,
schaltet beim Anlegen «Neue Sender sofort anbieten» aus.

**F-15 Manuelle Sortierung.** → `20` E-28-17; **entschieden am 28. November 2026: (A)**: Reihenfolge =
Kanalnummer, Sender ohne Nummer alphabetisch danach (eine Wahrheit, Zifferneingabe und Zapping folgen ihr).
Verworfen ist (B), eine eigene Reihenfolge je Gruppe.

**F-16 Kategorien.** → `20` E-28-18; **entschieden am 28. November 2026: (a)**: feste Liste (Vollprogramm,
Nachrichten, Sport, Film und Serie, Dokumentation, Kinder, Musik, Kultur, Regional, Unterhaltung, Sonstiges),
übersetzt, gleich in allen Clients; frei benennbar sind schon die Gruppen. Verworfen ist (b), frei vom
Administrator anlegbare Kategorien.

**F-17 Bestehende Aufnahmen beim Wechsel des Speicherorts.** → `20` E-28-51; **entschieden am 28. November
2026: (A)** (Sammelantwort). LTV-019 schliesst automatisches Verschieben älterer Aufnahmen aus. Bestehende
Aufnahmen bleiben am alten Ort abspielbar; der alte Ort bleibt lesend eingetragen, bis er leer ist (`11` 10.5:
jeder Teil speichert seinen Speicherort). Verworfen sind (B) Wechsel nur bei leerem altem Ort und (C)
einmaliges Verschieben auf Knopfdruck.

**F-18 Notfall-Löschen durch den Administrator.** → `20` E-28-45; **entschieden am 28. November 2026: (A)**:
Der Administrator kann nie fremde Aufnahmen löschen, nur Kontingente senken und Profile benachrichtigen; der
Server lehnt neue Aufnahmen ab, statt alte zu löschen (passt zu «privat» und zu «nichts löscht
automatisch»). Verworfen ist (B), «älteste Aufnahmen bis X GB löschen».

**F-19 Welche Ausfälle der Administrator gemeldet bekommt.** → `20` E-28-32; **entschieden am 28. November
2026: (A)**: nur dauerhaft oder nach Zeitplan empfangene Sender und Sender einer laufenden oder in 30 Minuten
beginnenden Aufnahme, nach 10 Minuten Störung (so LA-13); dazu zurückgestellte Dauersender nach derselben Regel
(LA-24, `04` 5.1). Keine Meldungsflut bei grossen Listen (LTV-011); Zuschauer sehen den Ausfall ohnehin selbst.
Verworfen sind (B) zusätzlich Sender, die gerade jemand schaut, und (C) jeder aktive Sender.

**F-20 Vorgabe-Kontingent.** → `20` E-28-39; **entschieden am 28. November 2026: 20 GB je Konto** (eigene
Angabe Marcos, `03` F-2), abweichend von der früheren Vorgabe 100 GB. Bei 8 Mbit/s (3,6 GB je Stunde, `13`
H-6) sind das rund **5,5 Stunden** HD. Der Administrator ändert den Wert je Konto (LA-22).

**F-21 Höchstzahl gleichzeitiger Aufnahmen auf dem Server.** → `20` E-28-49; **entschieden am 28. November
2026: (B)** (Sammelantwort), abweichend von der früheren Vorgabe (A): einstellbare Grenze, ab Werk «keine
Grenze» (LA-14; `03` LTV-008.27). Eine Grenze schützt die Hardware, nicht den Anbieter (kein Anbieterlimit,
LTV-017). `11` K-3 rechnet damit (Konflikt «Server ausgelastet»). Vorrang bei Mangel: E-28-40 (a). Verworfen
ist (A), keine Einstellung.

**F-22 CPU-, RAM- und GPU-Werte.** → `20` E-28-19; **entschieden am 28. November 2026: (A)**: auf LA-01
anzeigen, wo das System sie hergibt, sonst «–». Der Server liest sie heute nicht. Ob GPU-Last auf allen
Plattformen lesbar ist: zu messen (`13`). Verworfen ist (B), weglassen.

**Weitere Antworten, die diese Seiten betreffen** (entschieden am 28. November 2026): E-28-02 (b) und E-28-29
(b) Schalter «Vorladen für Sender dieser Quelle», global an (Grundsatz 3, LA-03, LA-09); E-28-04 (b) Umwandlung
nur mit Sperre, es bleibt der Zustand «Eindämmung nicht verfügbar» (LA-01); E-28-05 (a), E-28-06 (a)
Weiterleitung und Zertifikat (LA-03); E-28-09 (a) mit (i) Werkseinstellung der Rechte (LA-22); E-28-10 (b)
Startpuffer nur im Arbeitsspeicher (LA-09, LA-16); E-28-11 (a) Zugangsdaten in der Sicherung (LA-28); E-28-24
(a), E-28-25 (a) Programmdaten und EPG im Heimnetz (LA-10); E-28-30 (a) Dauersender ohne Abnehmer weicht (LA-09);
E-28-41 (a), E-28-42 (a) Entzug der Rechte und A-12 (LA-22); E-28-46 (a), E-28-47 (a) Kontingent und Frist
(LA-14); E-28-48 (a) Update (LA-27); E-28-67 (a): Alle Einstellungen dieses Dokuments bleiben einstellbar wie im
Entwurf.

---

## 7. Abdeckung des Auftrags

| Auftrag | Stelle |
|---|---|
| 9 Integration in bestehende Verwaltung und Navigation | 1.1, 1.2, Grundsatz 1 |
| 9.1 Status der Live-TV-Funktion | LA-01 Zustand |
| 9.1 Anzahl konfigurierter, verfügbarer, nicht verfügbarer Sender | LA-01 `StatusStrip` |
| 9.1 Aktive Eingangsstreams, permanent, vorgeladen | LA-01, LA-12 (mit «zurückgestellt») |
| 9.1 Aktive Zuschauer, Transcodes, laufende und geplante Aufnahmen | LA-01 |
| 9.1 Ein- und ausgehende Bandbreite | LA-01, LA-12 |
| 9.1 CPU, GPU, RAM, Speicherverbrauch | LA-01 «Ressourcen», F-22 (E-28-19 (A)) |
| 9.1 Aktuelle Fehler und Warnungen | LA-01 «Braucht Aufmerksamkeit» |
| 9.2 Quellen hinzufügen, bearbeiten, entfernen | LA-02, LA-03 |
| 9.2 M3U-Dateien, M3U-URLs, authentifizierte Quellen, Xtream, einzelne Streams | LA-03 Schritte 1–2 |
| 9.2 Quellen testen | LA-03 Schritt 3, LA-02 |
| 9.2 Automatische Aktualisierung | LA-03 Schritt 5, LA-23 |
| 9.2 Importfehler anzeigen | LA-04, LA-02 aufgeklappt |
| 9.3 Sender bearbeiten, Gruppen, Nummern, Logos | LA-06, LA-08, LA-05 «Nummern vergeben» |
| 9.3 Ersatzquellen | LA-06 «Quellen» |
| 9.3 Empfangsstrategie, Empfangszeitpläne | LA-06 «Empfang», LA-09 |
| 9.3 Massenbearbeitung | LA-05 `BulkBar` |
| 9.3 Duplikaterkennung | LA-07, LA-04 |
| 9.3 Senderverfügbarkeit, technische Parameter | LA-06 «Technik», «Verfügbarkeit», LA-05 Zustand |
| 9.4 EPG-Quellen, Intervalle, Importstatus, Fehler, Vorschauzeitraum | LA-10 |
| 9.4 Senderzuordnungen, automatisch, fehlend | LA-11 |
| 9.5 Sender, Quelle, Status, Laufzeit, Zuschauer, Aufnahmen, Bitrate, Codecs, Auflösung, Fehler, Transcoding, Speicher | LA-12 |
| 9.5 Privatsphäre | Abschnitt 4 (RD-06) |
| 9.6 Globale Einstellungen, Vor-/Nachlauf, Fristen | LA-14 |
| 9.6 Speicherpfade, Limits, Kontingente, verfügbarer Platz, Verbrauch, Warnungen | LA-16, LA-22 |
| 9.6 Timeshift-Einstellungen | LA-15 |
| 9.7 Nicht erreichbare, fehlerhafte Sender, Wiederverbindungen, Ersatzquellen, Protokolle, Benachrichtigungen, Fehlerdiagnose | LA-13, LA-24 |
| 9 bestehende Komponenten, Seiten nur erweitern, wo nötig | Grundsatz 1, 1.2 |
| 13.2 Dashboard, Quellenverwaltung, M3U-Import, Xtream, manuelle Streams | LA-01, LA-02, LA-03, LA-04 |
| 13.2 Senderverwaltung, Gruppen, Senderbearbeitung, Ersatzquellen | LA-05, LA-08, LA-06 |
| 13.2 Empfangsstrategien, Empfangszeitpläne | LA-09 |
| 13.2 EPG-Verwaltung, EPG-Zuordnungen | LA-10, LA-11 |
| 13.2 Aktive Streams, Streamüberwachung, Fehlerdiagnose | LA-12, LA-13 |
| 13.2 DVR-, Timeshift-Einstellungen, Speicherverwaltung | LA-14, LA-15, LA-16 |
| 13.3 Benutzerberechtigungen, Serverübersicht, aktive Wiedergaben, weitere betroffene Seiten | LA-22, LA-20, LA-21, LA-23 bis LA-28 |
| 13 Abgleich mit den gebauten Mockups | Abschnitt 8 |
| LTV-002 Strategien, global und je Sender, Vorladen, Start für Aufnahmen, Freigabe, Schutz laufender Wiedergaben und Aufnahmen, Wiederherstellung nach Neustart | LA-09 (Vorladen global an und je Quelle mit Schalter, E-28-02 (b), E-28-29 (b); Dauersender ohne Abnehmer weicht und heisst «zurückgestellt», E-28-30 (a), Abweichung vom Auftrag auf Marcos Wort), LA-06, LA-05 (T-29, 12 h), LA-02 (Quelle entfernen beendet Empfänger) |
| LTV-003 Protokolle, Header, User-Agent, Authentifizierung, mehrere Quellen, Rangfolge, M3U vs. HLS-Manifest, UDP/RTP/Multicast mit festen Zielen; keine Tuner, kein DRM, kein Xtream-VOD | LA-03 (Stufen je Protokoll), LA-06, V-3, V-5, V-6 |
| LTV-006 Gruppen aus M3U, eigene, mehrfach, aktiv/inaktiv, umbenennen, Logos, Sortierung, Nummern, Zusammenführen, Rangfolge, Land, Sprache, Kategorie, Massenbearbeitung, Duplikate manuell und automatisch | LA-05 bis LA-08, F-15, F-16 |
| LTV-011 Prüfungen, Wiederverbindung, eingefroren, ohne Ton/Bild, Bitrate, Auflösung, Codecs, Ersatzquelle, Fehlermeldungen, Protokoll, Benachrichtigung, legitime Sender ohne Ton, keine Flut, keine übermässigen Prüfungen | LA-13 (Regeln nach `05` 9.5, `04` 10.2), LA-06 «Technik», LA-24, F-19 |
| LTV-012 Rechte je Konto, bestehende Grenzen | LA-22 |
| LTV-017 keine Anbieterlimits, sichere Zugangsdaten, Verantwortung | Grundsatz 3 und 5, V-1, V-2, V-7, LA-03; der Schalter je Quelle ist eine Abweichung vom Auftrag auf Marcos Wort (E-28-02, LTV-017.04) |
| LTV-018 automatisch, Intervall je Quelle, von Hand, neue Sender, verschwundene kennzeichnen, URLs aktualisieren, Erhalt von Namen, Logos, Gruppen, Nummern, Favoriten, Zuordnungen, Planungen, fehlerhafter Import zerstört nichts | LA-03 Schritt 5, LA-04 |
| LTV-019 drei Speicherorte, Speicherarten, globale und Konto-Grenzen, Timeshift-Dauer, Reserven, Fristen, Bereinigung, Warnungen, Übersicht, Schutz laufender Aufnahmen, verwaiste Dateien, Netzlaufwerk fehlt, Prüfungen | LA-15, LA-16, F-17; Startpuffer ohne Ortswahl, nur Grösse: Abweichung vom Auftrag auf Marcos Wort (E-28-10, zu LTV-019 Punkt 1) |
| LTV-020 Originalqualität | LA-14 Kopf |
| LTV-021 Stufen | Spalte «Stufe» in 1.1, 1.2, 2 |
| 16 Ausschlüsse (Anbieterlimits, Abos, Xtream-VOD, DRM, gemeinsame Puffer, Tuner) | Grundsatz 3, V-2, V-5, V-6, V-7, LA-15 |

---

## 8. Abweichungen der Mockups (Entscheid je Abweichung)

Grundlage: `19-mockups.md` Abschnitt 6, Zeilen «Verwaltung».

| Abweichung | Entscheid | Stelle |
|---|---|---|
| LA-05: Gruppen unter dem Sendernamen statt eigener Spalte | nachgezogen | 3.5 |
| LA-01: Zustand «Eingeschränkt» | entspricht diesem Dokument | 3.1 |
| LA-05, LA-11: Tabellen nur mit Beispielsendern, Köpfe zählen auf 584 | nur Mockup | – |
| LA-22, LA-26: nur das Neue gezeigt | entspricht diesem Dokument (der Rest bleibt unverändert) | 3.17 |
| LA-09: Schalter je Quelle «vorsorglich zusätzliche Verbindungen öffnen», beschriftet «kein Anbieterlimit» | Schalter je Quelle entschieden (E-28-02 (b), E-28-29 (b)); **im Mockup anders** nur in Beschriftung und Werkszustand: er heisst «Vorladen für Sender dieser Quelle», ist ab Werk aus und steht auch in LA-03 Schritt 5 und als Spalte in LA-02; Mockup zieht nach | 3.9, 3.3, 3.2 |
| «3sat zurückgestellt», weil ein Zuschauer den Platz brauchte | entspricht diesem Dokument (E-28-30 (a)), mit dem Grund «hat einem Zuschauer Platz gemacht»; zeigt das Mockup inzwischen «konnte nicht starten», zieht es zurück | 0.1, 3.1, 3.9 |
| LA-15: «Werksvorgabe 1 Stunde, eingestellt 2 Stunden» | nachgezogen | 3.15, 0.1 |
| (nicht in `19` 6) LA-03 mit Schalter «Ziele im Heimnetz erlauben», falls das Mockup ihn noch zeigt | **im Mockup anders**, weil vor `04` Fassung 3 gebaut; massgeblich sind feste Ziele (Schritt 2a); Mockup nachzuziehen | 3.3 |
| (nicht in `19` 6) maskierte Adressen und Kopfzeilen-Werte, falls das Mockup sie zeigt | dito: nur Schema, Host, Port und Namen der Kopfzeilen | Grundsatz 5 |

---

## 9. Änderungen gegenüber der vorigen Fassung

Fassung 1 → 2 (Konsolidierung 1, 28. November 2026):

- **Zahlen nach `04` 14:** Timeshift-Werksvorgabe 60 Minuten statt 2 Stunden (Beispielinstanz 2 Stunden),
  Deckel «kleinerer Wert aus 20 % und 50 GB» statt 64 GB, Kürzung nie unter 5 Minuten, Rechenhilfe 3,6 GB;
  Mindestreserven (Aufnahmen 20 GB oder 5 %, Timeshift 5 GB oder 5 %, Startpuffer-Ordner 10 %); Karenz
  30 Sekunden statt 60 und nur nach Weggehen eines Zuschauers; Meldeschwelle 10 statt 15 Minuten;
  Update-Warnfenster 15 statt 30 Minuten; Upload M3U 200 MiB statt 20 MB; Eingangsströme 8, vorgeladene
  4, Byte-Budget, Aufwärmzeit vor dem Vorlauf; Wiederverbindungsleiter fest statt «5 Versuche» einstellbar;
  Prüfungen nach `05` 9.5 (eine zugleich). Quellen: `04` 15.1; `07` W-1, W-8, W-9, W-22; `08` W-28;
  `RUECKMELDUNGEN` (10/11 Nr. 1 und 5, 12 Nr. 5, 13, 17).
- **«100 GB ≈ 27,8 Stunden HD»** statt 17 Stunden (`13` H-6); F-20 verweist auf `03` F-2.
- **Heimnetz als feste Ziele** je Quelle (Adresse oder Netz und Port, bestätigt, protokolliert) statt
  Schalter (`04` T-5, 10.9; `12` 4.5; Review 1 RS-01; `07` W-4).
- **Geheimnisse:** Adressen nur als Schema, Host, Port; Zugangsdaten «gesetzt/nicht gesetzt»; Kopfzeilen nur
  mit Namen, Werte nur schreibbar; Ursprünge für Zugangsdaten; https → http immer abgelehnt (`04` T-28;
  Review 1 RS-17; `07` W-5).
- **Quellentest ohne Orakel:** Adresse im Heimnetz nur bei selbst eingetippter Adresse, sonst ein Zustand
  ohne Verbindungsversuch (`12` O-10, `RUECKMELDUNGEN` 12 Nr. 8).
- **Privatsphäre:** LA-12 und LA-01 zeigen bei laufenden Aufnahmen kein Konto und keinen Sender neben einem
  Konto, nur Zahlen (Review 2 RD-06, `03` DR-17); Abschnitt 4 nachgeführt.
- **Neue Sender ab Werk aktiv** (`03` DR-16, `07` W-6); F-14 erledigt. **Verschwundene Sender** sofort
  unsichtbar, Wahl «nach 7 Tagen abschalten» entfällt (`07` W-7).
- **T-29:** Deaktivieren beendet nichts Laufendes; eigener Befehl «Sofort beenden» mit Rückfrage (LA-05,
  LA-06; `04` T-29).
- **Schalter je Quelle «weitere gleichzeitige Verbindungen erlaubt»** in LA-03 und LA-09, ausdrücklich
  «kein Anbieterlimit», gebunden an `04` F-3 und F-9; Schalter «Darf vorgeladen werden» je Sender
  gestrichen (`04` T-18, `07` W-23; `04` 15.1).
- **Zustand «zurückgestellt»** in LA-01, LA-09, LA-12 (`04` T-17, 5.1).
- **Startpuffer** ab Werk im Arbeitsspeicher; Ordnerwahl nur nach `04` F-2 (`04` T-25, 15.1).
- **EPG-Quellen:** Intervall 24 Stunden, keine Kopfzeilen (`07` W-14, `08` W-27).
- **Sprache eines Senders:** eine (`07` W-16). **Jobnamen** `livetv.*` (`07` W-18).
- **LA-22:** Werkseinstellung nach `03` F-1 (a), Konto des Administrators bei Einführung an (`07` W-24);
  Folgen eines Rechteentzugs nach `03` F-7.
- **LA-28:** Hinweise zu `epg.db` und zu `12` F-4.
- **Stufen** je Seite und Feld nach `18` 4.3 bis 4.13.
- **F-19** an `04` 10.2 angeglichen; **F-17** mit Verweis auf `11` 10.5.
- **Mockups:** Abschnitt 8 mit einem Entscheid je Abweichung (`19` 6).
- Restebereinigung nach Konsolidierung 1: Schalter je Quelle heisst «Vorladen für Sender dieser Quelle: an/aus»,
  Einstellung des Vorladens ohne Verbindungsrechnung (Grundsatz 3, LA-03 Schritt 5, LA-09, V-7, Abschnitt 8);
  LA-06 Logo-Vorschau einer eigenen Adresse erst nach dem Speichern; LA-07 Vereinigung der Gruppen abwählbar;
  Fragen mit Verweis auf `20`. Quelle: Koordinator (RM-01), `07`/`08` Fassung 2, `20` U-10.
- Restebereinigung nach Konsolidierung 1, Nachtrag: Protokolltext in LA-13 «Quelle lehnt eine weitere Verbindung ab» (`20` U-18).

Hinweis: Die Einträge zum Schalter je Quelle oben beschreiben Fassung 2; in Fassung 3 ist er entfallen.

Fassung 2 → 3 (Schlussbereinigung nach Review 4, 5, 6; 29. November 2026):

- **Kopf:** Grundregel «ohne Antwort gilt die wortlauttreue Vorgabe»; `04` Fassung 4 und `12` Fassung 3 als
  massgeblich; jede Frage mit Vorgabe bis zur Antwort nach `20` (Koordinator, RG-01).
- **Kein Schalter und keine Zahl je Quelle** (RG-03, `04` 14.2, 15.3): aus LA-03, LA-09, LA-13, V-7 und der
  Quellenliste entfernt; Vorladen und Prüfung übriger Sender nur global (LA-09); Hinweis für Zugänge mit einer
  Verbindung; Diagnose zeigt «vorsorglicher Empfang ruht bis …» mit Muster A oder B, Frist und Zahl (LA-13,
  LA-02, LA-09, LA-01).
- **Dauerempfang weicht nicht** (RG-02, `04` 5.3): «zurückgestellt» nur, wenn ein Dauersender nicht starten
  kann, mit Ursache und Zahl der Versuche; Warnung bei mehr als der Hälfte der Eingänge; Meldung an den
  Administrator (LA-01, LA-09, LA-12, LA-24, Beispieldaten).
- **T-29 mit 12-Stunden-Grenze** und «kein Sicherheitsmittel»; **Quelle entfernen oder ändern** beendet ihre
  Empfänger innert 5 s, mit Rückfrage und Zahl der Betroffenen (Grundsatz 6, LA-02, LA-03, LA-05, LA-12;
  RB-05, RT-06).
- **Feste Ziele** als Einzeladresse mit Port; Netz höchstens /28 und 16 Ports mit zweiter Bestätigung, nie mit
  dem Gateway; Entzug beendet Verbindungen innert 5 s (LA-03 Schritt 2a; `04` 14.9, `12` 4.5, RT-05).
- **Ursprung = Schema, Host und Port**, Vorschläge einzeln, kein «übernehmen», nie `https`→`http` (LA-03;
  RT-14).
- **Privatsphäre:** LA-12 Aufnahmen als Zahl erst ab 2, sonst «Aufnahmen laufen»; LA-21 «Private Aufnahme»
  nur mit grober Technik (Abschnitt 4; `12` SM-45, RT-19).
- **Eindämmung:** Zustand «Eindämmung nicht verfügbar: Umwandlung für Live-TV aus» mit Folge in LA-01; je
  Sender «nur mit Umwandlung abspielbar» und «lange Bildgruppen» in LA-06 (RT-01, `04` 15.3).
- **Werte:** Startfristen, Stillstand bei HLS, Prüfdauer bis «läuft», Aufwärmzeit mindestens Bildgruppe plus
  10 s, Ringlänge 15 bis 30 s ohne Einstellung (LA-09, LA-13, LA-15; `04` 14).
- **Reihenfolge der Prüfungen** als Grundsatz 8 (`12` 9.3, RT-12).
- Abschnitt 10 «Mockup zieht nach» neu.

---

## 10. Mockup zieht nach

- **LA-02, LA-03 und LA-09:** Schalter je Quelle «Vorladen für Sender dieser Quelle» (ab Werk aus) in LA-03
  Schritt 5, als Spalte in LA-02 und im Abschnitt «Quellen» von LA-09, mit Zustand «aus / läuft / ruht bis …»;
  globaler Schalter «Vorladen» an; globale «Übrige ruhende Sender prüfen»; Hinweis V-7 neu (E-28-02 (b),
  E-28-29 (b)). Die Fassung 3 verlangte hier das Gegenteil (Schalter entfernen); sie gilt nicht mehr.
- **LA-13:** Zeilen «vorsorglicher Empfang ruht bis … · Muster A/B · n. Mal», zurückgestellte Dauersender mit
  Ursache, Startfristen in den Regeln.
- **LA-01, LA-09, LA-12:** «3sat» als «zurückgestellt: hat einem Zuschauer Platz gemacht» (E-28-30 (a));
  Warnung «Dauersender belegen mehr als die Hälfte» mit neuem Satz; Zustand «FFmpeg-Sperre aktiv / Eindämmung
  nicht verfügbar» ohne Schalter (E-28-04 (b)).
- **LA-05, LA-06:** Dialog «Ausblenden» mit 12 Stunden und «kein Sicherheitsmittel».
- **LA-02, LA-03:** Rückfrage beim Entfernen und Ändern einer Quelle mit der Zahl der Betroffenen und «enden
  innert 5 Sekunden».
- **LA-03 Schritt 2 und 2a:** Ursprünge als Schema, Host, Port; feste Ziele als einzelne Adresse und Port, Netz
  nur über «Netz statt Adresse …» mit zweiter Bestätigung.
- **LA-12, LA-21:** Aufnahmen bei genau einer als «Aufnahmen laufen»; Kachel «Private Aufnahme» ohne
  Quellparameter.
- **LA-14:** Feld «Höchstzahl gleichzeitiger Aufnahmen», ab Werk «keine Grenze» (E-28-49 (B)).
- **LA-16 und LA-22:** Vorgabe-Kontingent 20 GB (E-28-39); Startpuffer-Karte ohne Ortswahl, «Ändern …» nur mit dem Dialog «Grösse des Startpuffers»,
  Zeile «Mindestens frei lassen: Ordner des Startpuffers» entfällt (E-28-10 (b)).
- **LA-10:** feste Ziele im Heimnetz für EPG-Quellen (Stufe H; E-28-25 (a)).
- **LA-20 und Seitenleiste:** Bereich «Live-TV» erst mit Quelle, vorher nur «Live-TV einrichten» (E-28-15 (C)).
- **LA-22:** Satz zu A-12 beim Ausschalten von Live-TV (E-28-42 (a)).

## 11. Änderungen gegenüber Fassung 3

Fassung 3 → 4 (28. November 2026): Nachzug der Antworten E-28-02, -04, -05, -06, -09, -10, -11, -15, -17, -18,
-19, -24, -25, -29, -30, -32, -39, -41, -42, -45, -46, -47, -48, -49, -51, -67, -69. Konzept weiter nicht
freigegeben, keine Baufreigabe; nichts gebaut.

- **Kopf:** Grundregel «ohne Antwort gilt die Vorgabe» ersetzt durch den Stand «alle Fragen entschieden»; `04`
  Fassung 5 und `12` Fassung 4 massgeblich; Verwaltung bleibt nur in der Web-App, auch mit E-28-01 (c).
- **Grundsatz 3, LA-02, LA-03, LA-09, V-7:** Schalter «Vorladen für Sender dieser Quelle» (an/aus, ab Werk aus;
  `live_sources.preload_enabled`, `preloadEnabled`; `03` LTV-017.04, `12` SM-58), Spalte in der Quellenliste,
  Zeile in LA-03 Schritt 5, Abschnitt «Quellen» in LA-09; global an; keine Zahl je Quelle (E-28-02 (b),
  E-28-29 (b); Abweichung vom Auftrag auf Marcos Wort zu LTV-017). Laufzeitregel als Sicherheitsnetz, nicht über
  einen Neustart gemerkt (E-28-69 (a)).
- **Dauersender ohne Abnehmer weicht** (E-28-30 (a); Abweichung vom Auftrag auf Marcos Wort zu LTV-002):
  Zustand «zurückgestellt» mit Grund «hat Platz gemacht» oder «konnte nicht starten» in LA-01, LA-06, LA-09,
  LA-12, Beispieldaten; Meldungen nach E-28-32 (A) in LA-24.
- **Startpuffer nur im Arbeitsspeicher** (E-28-10 (b); Abweichung vom Auftrag auf Marcos Wort zu LTV-019 Punkt
  1): LA-16 ohne Ortswahl, Zeile «Ordner des Startpuffers» entfällt; LA-09 nur Grösse.
- **LA-01:** Eindämmung ohne Schalter (E-28-04 (b)). **LA-03:** E-28-05 (a), kein Schalter für die
  Zertifikatsprüfung (E-28-06 (a)). **LA-10:** EPG im Heimnetz mit festen Zielen, Stufe H (E-28-25 (a),
  LTV-Q-10.66); E-28-24 (a). **LA-14:** Höchstzahl gleichzeitiger Aufnahmen, ab Werk keine Grenze (E-28-49 (B),
  LTV-008.27); Frist (E-28-47 (a)), Überlauf (E-28-46 (a)). **LA-16, LA-22, Beispieldaten:** Kontingent ab Werk
  20 GB (E-28-39). **LA-22:** Werkseinstellung (E-28-09 (a) mit (i)), Entzug (E-28-41 (a)), A-12 (E-28-42 (a)).
  **LA-27:** E-28-48 (a). **LA-28:** E-28-11 (a). **Abschnitt 4:** E-28-45 (A).
- **1.1 und LA-20:** Bereich erst mit Quelle (E-28-15 (C)). **LA-05, LA-06:** E-28-17 (A), E-28-18 (a).
- **Abschnitt 6** heisst «Gestaltungsfragen (alle entschieden)»; F-13 bis F-22 mit Antwort; E-28-67 (a): alle
  Einstellungen bleiben einstellbar. Abschnitte 7, 8 und 10 nachgezogen. Keine Seite neu, keine Kennung
  umnummeriert.
- **Nach Review 8** (`anhang/reviews/review-8-nachzug-antworten.md`): Grundsatz 3 und LA-09 verweisen für die
  Reihenfolge des Weichens auf `04` 8.2 (RN-01); Geltungsbereich des Schalters, Sender mit mehreren Quellen,
  Reihenfolge des Weichens und Ein-Strom-Betrieb als «Festlegung des Koordinators beim Nachzug, von Marco zu
  bestätigen» gekennzeichnet (RN-02, RN-04, RN-09); LA-10: Form der festen Ziele in Stufe 2, Funktion in Stufe H
  (RN-03); LA-14: E-28-46 (a) als Abweichung vom Auftrag benannt (RN-05). Timeshift-Vorgabe 60 Minuten und
  Warnfenster 15 Minuten stimmen mit `04` 14 und `17` überein.
