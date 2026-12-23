# Konzept: Kanäle hinzufügen, geführt in fünf Schritten

- **Status: gebaut, noch nicht abgenommen** (Zweig `claude/kanaele-hinzufuegen`, Vertrag 1.62.0, Migration 00118,
  ADR 0063). Fassung 2, freigegeben von Marco am 22. Dezember 2026 («Konzept freigeben»), W-1 bis W-5 nach Empfehlung;
  Bauauftrag am selben Tag («Bauen und auf dev»). Abweichungen vom Mockup: Abschnitt 14. Ein unabhängiger Kritiker las
  Fassung 1 gegen den Code: REVISE, 1 Blocker, 8 Major, 7 Minor. Alle Befunde sind eingearbeitet (Abschnitt 13), die
  Einarbeitung selbst ist nicht nochmals unabhängig geprüft.
- **Auslöser:** Marco am 22. Dezember 2026: «Ich bin noch nicht zufrieden wie ich Kanäle hinzufügen soll. Es ist
  mir zu kompliziert.» Dazu sein Ablauf: Quelle angeben, Art erkennen, Kanallisten anlegen und füllen, Programm
  zuordnen, bei Multicast das Netz freigeben und den Begleiter starten, vorher alles speichern.
- **Mockup:** `docs/planning/mockups/31-live-tv-kanaele-hinzufuegen/`. Marco dazu: «Ablauf passt». Bestätigt ist
  der Ablauf. Was dieses Papier darüber hinaus festlegt, gilt seit der Freigabe.
- **Verankert gegen:** `main` `4f64d1ec7`, Vertrag 1.61.0, letzte Migration 00117, letzte ADR 0062, letzte Frage 42.
- **Nummern:** Konzept 34, **Frage 43**, **ADR 0063** (schreibt der Bau). Versionen und Migrationen vergibt der Bau.
- Codepfade ohne Präfix liegen unter `server/internal/live/`. Nach Namen suchen, nicht nach Zeile.

## 1. Kurzfassung

Ein geführter Ablauf ersetzt vier Stationen von heute: Quelle anlegen, Senderliste übernehmen, Gruppen ordnen,
Programmdaten zuordnen. Der Kern ist eine Regel:

> **Was in einer Kanalliste liegt, ist im Fernsehen. Was in keiner liegt, ist es nicht.**

Damit entfallen für den Betreiber die Begriffe Angebot, Senderliste, «gewählt», «teils markiert» und «Ausnahme».
Das Datenmodell aus ADR 0061 bleibt: Eine Kanalliste ist eine bestehende Gruppe (`live_groups`), ein Kanal ein
Sender im Angebot (`live_channels`). Zuschauer, Favoriten, Aufnahmen und Apps lesen weiter dieselben Tabellen.

Fünf Weichen hat Marco entschieden (Abschnitt 11). Drei davon ersetzen frühere Entscheide von ihm.

## 2. Heute und neu

| Aufgabe | Heute | Neu |
|---|---|---|
| Quelle anlegen | Dialog «Quelle hinzufügen», dabei «Alles übernehmen» oder «Auswählen …» | Schritt 1, ohne diese Wahl |
| Kanäle wählen | Seite Senderliste: Gruppen der Quelle wählen oder Sender markieren, dann «Übernehmen …» mit Zielen und Nummern | Schritt 2: Liste anlegen, Logos anklicken |
| Kanäle ordnen | Reiter Gruppen, «Sender ordnen» mit zwei Spalten | in derselben Ansicht, «In der Liste» |
| Programm | Reiter Programmdaten: Quelle anlegen, warten, Vorschläge abarbeiten | Schritt 3, vor dem Speichern sichtbar |
| Multicast | Freigabe im Quell-Dialog, Begleiter als Nachfrage, danach zurück zur Freigabe | Schritt 4, ein Knopf |

## 3. Kanallisten

1. **Eine Kanalliste ist eine Zeile in `live_groups`.** Name, Reihenfolge, Schalter «Ausgeblendet» und eigene
   Reihenfolge der Kanäle gibt es schon.
2. **Ein Kanal darf in mehreren Listen liegen** (heute schon so, `live_channel_groups`).
3. **Eine Liste darf Kanäle aus mehreren Quellen enthalten.** Eine zweite Quelle füllt vorhandene Listen weiter.
   Schritt 2 zeigt darum alle Listen samt den Kanälen anderer Quellen. Sobald es mehr als eine Quelle gibt, steht
   der Name der Quelle am Kanal.
4. **Hineinlegen** bringt einen Eintrag der Quelle ins Angebot, falls er noch nicht dort ist. Der Weg ist
   `offerEntries`, wie heute beim «Übernehmen».
5. **Aus der letzten Liste nehmen** nimmt ihn aus dem Angebot. Der Weg ist `takeOutTx`. Verloren gehen Nummer,
   Favoriten und Bereithalten; eigener Name und Zuordnung von Hand bleiben am Eintrag. Vor dem Speichern sagt ein
   Dialog, was wegfällt, mit den Fakten von heute (`LiveRemovalFacts`). **Neu nennt er auch betroffene
   Aufnahmeregeln und geplante Aufnahmen.** Diese Fakten fehlen heute, obwohl Aufnahmen sonst mit `channel_gone`
   enden (Konzept 32).
6. **Der Kanal einer einzelnen Adresse** (`udp://…`, eine HLS-Adresse) hat keinen Eintrag in einer Senderliste.
   `takeOutTx` überspringt ihn. Er kommt wie jeder andere in eine Liste. Nimmt man ihn aus der letzten, wird er
   ausgeschaltet; gelöscht wird er mit seiner Quelle. Legt man ihn wieder in eine Liste, geht er wieder an.
7. **Eine leere Liste** ist erlaubt und bei Zuschauern unsichtbar, wie heute. Auch eine Liste, die aus einer Quelle
   entstand, fällt nicht mehr von selbst weg. `dropEmptyGroups` entfällt darum an allen Stellen, auch bei der
   Sammelaktion unter «Alle Kanäle».
8. **Eine Liste löschen** nimmt die Kanäle, die nur dort lagen, aus dem Fernsehen. Heute bleiben sie in «Alle».
   Auch das nennt der Dialog vorher. Weiche W-5.
9. **Nummern:** Neue Kanäle bekommen Nummern hinter der letzten vergebenen, in der Reihenfolge der Listen und ihrer
   Plätze. Bestehende Nummern ändern sich nie. «Alle» bleibt nach Nummer, eine Liste nach ihrer Reihenfolge.

### 3.1 Bestehende Installationen

- **Jede Gruppe wird mit gleichem Namen, gleicher Reihenfolge und gleichen Kanälen eine Kanalliste.** Dafür ist
  keine Migration nötig.
- **Kanäle in keiner Gruppe** gibt es heute. Sie bleiben, wie sie sind, sichtbar in «Alle». Die Verwaltung zeigt
  sie in einer Zeile «Ohne Liste», mit den Aktionen «In eine Liste legen» und «Aus dem Fernsehen nehmen». Der
  Server räumt nichts von selbst auf. Die Regel aus Abschnitt 1 gilt für alles, was neu gespeichert wird.
- **Gewählte Gruppen der Quelle** (`chosen`) bringen heute neue Sender von selbst herein. Was damit geschieht, ist
  Weiche W-2.

## 4. Schritt für Schritt

### 4.1 Quelle

- Ein Feld für den Link, dazu «Datei wählen …». `probeLiveSource` erkennt die Art heute schon. Neu ist nur die
  Darstellung: «Multicast» oder «Unicast», Zahl der Kanäle, Namensvorschlag.
- **Multicast oder Unicast ergibt sich aus den Kanälen, nicht aus dem Link.** Der Link zur Liste von init7 beginnt
  mit `https://`, seine Kanäle mit `udp://`. `LiveProbe` bekommt dafür die Zahl der Multicast-Kanäle;
  `grantsNeeded.multicast` zählt heute
  verschiedene Ziele, nicht Kanäle. Gemischte Listen
  gibt es: Dann steht «120 Multicast, 30 Unicast» da, und Schritt 4 gilt für den Multicast-Teil.
- Ein Xtream-Zugang fragt nach Benutzer und Passwort. Ein Link mit Zugangsdaten wird wie heute erst geprüft, wenn
  der Fokus das Feld verlässt (`hasLogin`).
- **«Weiter» legt die Quelle an**, mit `take: choose`: Alle Einträge sind gelesen, nichts ist im Fernsehen. Ab hier
  liegen Zugangsdaten verschlüsselt im Server und nie im Entwurf.
- Ist der Link schon als Quelle da, bietet der Schritt an, diese zu bearbeiten.
- **Eine einzelne Adresse** legt heute sofort einen eingeschalteten Kanal an. Im neuen Weg entsteht er ausgeschaltet
  und geht erst an, wenn er in einer Liste gespeichert ist.
- **Eine Senderliste auf einer Adresse im Heimnetz** liest der Server vor der Freigabe nicht. Heute speichert er sie
  darum als einzelne Adresse, das ergäbe einen falschen Kanal. Neu fragt Schritt 1 zuerst: «Adresse im Heimnetz
  lesen?» Mit dem Ja wird genau diese Adresse freigegeben und die Art danach erkannt. Bei Nein bleibt der Schritt
  stehen.
- Die Erkennung einer reinen Programmquelle (`guide`) führt zum Hinweis «Das ist eine Programmquelle» mit einem
  Link in die Verwaltung der Programmquellen.

### 4.2 Kanallisten

- Links die Listen, rechts die Kanäle der Quelle als Logos. Ein Klick legt hinein, nochmals nimmt heraus. Suche,
  Gruppen des Anbieters, «Alle n hinzufügen» mit Rückgängig. «In der Liste» ordnet mit Ziehen, Pfeilen und
  Platznummer.
- **Suche und Filter rechnet der Server**, seitenweise, über den Stand im Speicher (`listState`). Der Browser lädt
  nie alle 28 000 Einträge.
- **«Alle n hinzufügen»** holt mit demselben Filter nur die Kennungen, je Kachel die vorgewählte Qualität, höchstens
  5 000. Bei mehr Treffern sagt die Seite, dass man eingrenzen soll.
- **Vorschläge für Listen** (Deutsch, Sport, Kinder, News, Doku, Musik, Film, weitere Sprachen): Das Mockup benutzt
  Regeln, die auf zwei bekannte Quellen zugeschnitten sind. Der Server bekommt allgemeine Regeln als Daten in Go:
  Sprache aus Präfix und Gruppe der Quelle, Thema aus Wörtern in Gruppe und Name. Ein Vorschlag erscheint nur mit
  Treffern. **Grenze:** Bei einem Anbieter mit ungewohnten Bezeichnungen sind die Vorschläge schwach oder fehlen.
  Eigene Namen, Suche und Gruppen funktionieren immer.
- **Logos vor der Auswahl sind neu.** Heute holt der Server Logos nur für Sender im Angebot. 28 000 Logos auf Vorrat
  zu holen wäre falsch. Neu holt der Server ein Logo, wenn die Seite es zeigt:
  - Der Browser fragt nur den Server, nie den Anbieter.
  - Es gilt derselbe geschützte Abruf wie heute (`logo.Fetch`: keine Freigaben, keine Zugangsdaten, neu kodiert).
  - Höchstens vier Abrufe gleichzeitig, eigener Ordner im Cache mit Obergrenze (Vorschlag 200 MB, Ältestes zuerst
    weg), kein Eintrag in der Datenbank.
  - Ein misslungener Abruf wird eine Stunde lang nicht wiederholt.
  - Ohne Logo zeigt die Kachel den Namen.

### 4.3 Qualitäten

Ein Anbieter führt «RTL FHD», «RTL HD» und «RTL SD» als drei Einträge. Die Auswahl zeigt **eine** Kachel.

- Zusammen gehören Einträge **derselben Quelle** und **derselben Gruppe der Quelle**, deren Name ohne Qualität
  gleich ist. Ersatzsender («backup», «+1») zählen nie dazu. Lieber zwei Kacheln als eine falsche.
- Die Qualität kennt der Server schon (`live_source_entries.quality`). Das Zusammenfassen rechnet er beim Lesen,
  gespeichert wird es nicht.
- Ins Fernsehen kommt **ein** Eintrag. Welche Qualität vorgewählt ist, ist Weiche W-3.
- **Wechseln** geht später beim Kanal, Feld «Qualität». Der Server hängt den Kanal an den anderen Eintrag und behält
  die Kennung. Nummer, Listen, Favoriten und Aufnahmeregeln bleiben. Dabei wechseln `entry_id`, `source_key` und alle
  Quellwerte in einer Transaktion, `list_version` steigt. Die bisherige Zuordnung zum Programm wird als «von Hand»
  festgehalten, sonst könnte der nächste Lauf sie ändern.
- **Liegt die andere Qualität schon als eigener Kanal im Fernsehen**, ist sie nicht wählbar, mit dem Grund «schon als
  Kanal … vorhanden».
- Beim Zuordnen zählt `hevc` neu auch als Qualitätswort (`qualityWords`), wie 4K und HD.
- Sind heute schon zwei Qualitäten im Angebot, bleiben beide eigene Kacheln.
- Nicht dabei: selbsttätiges Umschalten bei einer Störung.

### 4.4 Programm

- Zur Wahl stehen vorhandene Programmquellen, eine eigene Adresse und «Ohne Programm». Nennt die Quelle selbst ein
  Programm (`url-tvg` der Liste, `xmltv.php` des Zugangs), hat der Server es beim Anlegen schon übernommen
  (`ensureDerivedGuide`); es ist dann vorgewählt. Ob Slouchcat darüber hinaus TV7 EPG kennt, ist Weiche W-4.
- **Zuordnen vor dem Speichern ist neu.** `epg.Match` arbeitet heute auf Sendern im Angebot, am Ende eines Ladelaufs.
  Schritt 3 braucht dasselbe für gewählte Einträge. Die Funktion bleibt, sie bekommt eine zweite Quelle für «Ours».
  Es gibt keine zweite Fassung der Regeln. Gerechnet wird immer mit dem ganzen Angebot **plus** der Auswahl, sonst
  wiche die Vorschau vom späteren Lauf ab.
- **Was die Wahl der Programmquelle bewirkt:** Eine neue Adresse wird als Programmquelle angelegt. Der Server vergleicht
  wie heute mit allen Programmquellen. Kommt ein Kanal in mehreren vor, gilt in Schritt 3 der Treffer aus der gewählten
  Quelle; er wird als «von Hand» gespeichert, damit der nächste Lauf ihn nicht verwirft.
- **«Ohne Programm»** legt keine Quelle an und speichert keine Zuordnung. Findet sich später ein Programm, bekommen die
  Kanäle es von selbst. Wer das bei einem Kanal nicht will, wählt dort «Ohne Programm lassen» (heute «Keine»).
- Die Regeln bleiben (Konzept 31, 13.3): gleiche Kennung oder eindeutig gleicher Name gilt sofort. Ähnliches ist ein
  Vorschlag und gilt erst nach «Stimmt».
- **«Jetzt läuft …» fehlt vor dem ersten Speichern oft.** Der Server speichert Sendungen nur für zugeordnete Kanäle.
  Der Ladelauf merkt sich darum je Programmkanal den Titel der laufenden Sendung und ob in den nächsten
  24 Stunden etwas läuft (`Channel.Current`, `Channel.Upcoming`). Das Zweite braucht die sichere Zuordnung nach Kennung.
  Beides liegt nur im Speicher. Fehlt es nach einem Neustart, lädt Schritt 3 die Datei neu.
- **Nach dem Speichern wird das Programm unbedingt neu gelesen** (`byHand`). Heute fragt der Folgelauf nur, ob sich die
  Datei geändert hat. Bei «unverändert» läse er nichts, und die neuen Kanäle blieben ohne Sendungen.
- Sendungsbilder wie im Mockup gibt es im Produkt nicht, der Server liest keine Bilder aus Programmdaten. Die Zeilen
  zeigen Logo, Name und laufende Sendung.
- Ein Programm zu laden kann dauern. Der Schritt zeigt den Zustand aus dem Job, «Weiter» bleibt möglich. Was danach
  sicher zugeordnet wird, gilt auch ohne diesen Schritt.

### 4.5 Netzwerk (nur mit Multicast-Kanälen)

Ohne Multicast-Kanäle entfällt der Schritt. Schritt 3 endet dann mit «Speichern und fertigstellen».

Ein Knopf löst eine feste Folge aus:

1. **Alles speichern** (Abschnitt 5). Erst wenn das gelungen ist, geht es weiter.
2. **Netz freigeben.** `decideLiveGrants` gibt genau die Gruppen der gewählten Kanäle frei. Das ist heute schon so,
   weil der Vorschlag aus dem Angebot gerechnet wird (`needed`).
3. **Begleiter einschalten**, falls er aus ist (`enableLiveMulticastCompanion`, Konzept 33). Slouchcat startet neu.
4. **Empfang prüfen:** ein Kanal je Liste (`checkLiveChannel`), nacheinander.

Festlegungen:

- **Den Netzwerkanschluss kennt nur der laufende Begleiter.** Ist er aus, kann die Seite `eth0` nicht nennen, anders
  als im Mockup. Dort steht dann «wird automatisch gewählt». Die Freigabe wird ohne Anschluss gespeichert; das heisst
  schon heute «Anschluss mit der Standardroute» (`companion/server.go`).
- **Eine zweite Quelle übernimmt Freigaben für dieselben Multicast-Gruppen von selbst** (Konzept 31, 8.4). Das
  vergleicht heute den Anschluss mit. Eine Freigabe ohne Anschluss muss dabei als Standardanschluss gelten, sonst fragt
  Slouchcat ein zweites Mal.
- **Ein anderer Anschluss** («Mit eth1 versuchen») erscheint nur, wenn der Begleiter mehr als einen erlaubt
  (`SLOUCHCAT_MULTICAST_INTERFACES`). Ab Werk erlaubt er genau einen. Sonst steht dort die Anleitung. Neu braucht es
  dafür einen Weg, den Anschluss bestehender Freigaben einer Quelle in einem Schritt zu ändern; heute müsste man
  jede Freigabe entziehen.
- **Der Neustart unterbricht die Seite, nicht die Einrichtung.** Speichern und Freigeben sind vorher erledigt, den
  Auftrag führt der Updater. Kommt die Seite zurück, liest sie den Zustand und setzt bei Punkt 4 fort. Schliesst
  jemand das Fenster, fehlt nur die Prüfung.
- **Kann der Updater nicht schalten**, gelten Hinweise und Handschritte aus Konzept 33 (7.1 und 7.5).
- **«Netzwerk später freigeben»** speichert nur. Auf «Fernsehen» steht dann «Netzwerk noch nicht freigegeben». Das
  folgt aus offenen Vorschlägen und Begleiterzustand, gespeichert wird es nicht.
- Adressen im Heimnetz über HTTP (`local`) stehen getrennt und mit eigenem Knopf (Konzept 31, 8.4). Sie laufen nie im
  gemeinsamen Knopf mit.
- Meldet der Test bei einem Kanal kein Signal, bei anderen schon, ist das Netz in Ordnung. Meldet keiner etwas, zeigt
  der Schritt die Ursachen aus Konzept 31, 8.5.

### 4.6 Fertig

Eine Vorschau der Listen mit Logos und laufender Sendung. Kein laufendes Bild, damit kein Empfangsplatz belegt wird.
Ein Knopf führt in den echten Player.

## 5. Speichern und Entwurf

### 5.1 Entwurf

- Neu: `live_sources.setup` (JSON, `NULL` = fertig). Inhalt: Schritt, Listen mit ihren Kanälen in Reihenfolge,
  entfernte Kanäle, umbenannte und gelöschte Listen, Programmquelle, Zuordnungen von Hand. Keine Adressen, keine
  Zugangsdaten.
- Der Browser speichert ihn bei jedem Schrittwechsel und kurz nach einer Änderung. So lässt sich auch an einem
  anderen Gerät weitermachen.
- Eine Quelle mit Entwurf steht auf «Fernsehen» als «angefangen», mit «Weitermachen» und «Entwurf verwerfen».
  Verwerfen löscht die Quelle; sie hat noch nichts im Fernsehen.
- **Einen Entwurf gibt es nur für eine Quelle, die noch nie gespeichert wurde.** Der Server erzwingt das. So kann
  «Verwerfen» nie eine laufende Quelle löschen. Bei späteren Änderungen gilt das Mockup: Verlassen verwirft, mit
  «Rückgängig».
- Ein Abgleich läuft auch für eine Quelle mit Entwurf. Einträge, die danach fehlen, zeigt der Entwurf als fehlend und
  lässt sie beim Speichern aus.

### 5.2 Eine Operation speichert alles

`saveLiveLists` nimmt die geänderten Listen und die Zuordnungen und schreibt in **einer** Transaktion: Listen
anlegen, umbenennen, löschen; Einträge ins Angebot; Reihenfolge; Kanäle heraus; Zuordnungen; `setup = NULL`. Mit
`dryRun` liefert sie nur, was wegfällt.

- Je Liste schickt der Browser die Reihenfolge und **ausdrücklich, was entfernt wurde**. Ein Kanal, den die Anfrage
  nicht nennt, bleibt und rückt ans Ende. So löscht ein alter Stand im Browser nie, was inzwischen dazukam.
- **Aus dem Fernsehen fällt nur, wer durch diese Anfrage seine letzte Liste verliert**, geprüft in der Transaktion.
  Kanäle, die schon vorher in keiner Liste lagen (3.1), bleiben unberührt.
- Ein Kanal aus einer Senderliste wird über seinen **Eintrag** angesprochen, eine einzelne Adresse über ihren Kanal.
  Die Kennung eines Kanals ändert sich, wenn er herausgenommen und wieder hineingelegt wird, die des Eintrags nicht.
- Danach: `reloadAdopting` je betroffener Quelle, Programme unbedingt neu lesen (4.4), Logo-Job anstellen, Logos
  entfernter Kanäle löschen. `list_version` jeder betroffenen Quelle steigt.
- Dieselbe Operation speichert auch spätere Änderungen. **Ändern sieht aus wie Hinzufügen**, mit «Änderungen
  speichern» statt «Weiter». Gibt es danach offene Freigaben, führt die Seite zu Schritt 4.

### 5.3 Vertrag

Alle neuen Operationen tragen `x-visibility: admin`. Operationen mit `x-clients` ändern sich nicht. **Handy- und
TV-App brauchen keine neue Fassung, damit das funktioniert.**

| Operation | Zweck |
|---|---|
| `searchLiveEntries` | Kacheln für Schritt 2: Suche, Gruppe, Vorschlag, Qualitäten zusammengefasst, Seiten; oder nur die Kennungen aller Treffer |
| `listLiveListSuggestions` | Themen mit Treffern in einer Quelle |
| `getAdminLiveEntryLogo` | Logo eines Eintrags (`http.Handler`, Regel 6) |
| `saveLiveSetup` | Entwurf speichern |
| `matchLiveEntries` | Zuordnung für gewählte Einträge rechnen, nichts speichern |
| `saveLiveLists` | Abschnitt 5.2, mit `dryRun` |
| `setLiveGrantInterface` | Anschluss aller Multicast-Freigaben einer Quelle ändern |
| `updateLiveChannel` | erweitert um `entryId` (Qualität wechseln) |
| `probeLiveSource`, `createLiveSource` | erweitert: Zahl der Multicast-Kanäle, Entwurf, Adresse im Heimnetz lesen |

## 6. Verwaltung danach

| Heute | Neu |
|---|---|
| Übersicht | bleibt; oben Kanallisten und Quellen wie im Mockup |
| Quellen, mit Seite Senderliste | Quellen bleiben, Senderliste entfällt (W-1) |
| Sender | «Alle Kanäle»: Tabelle für Nummern, Bereithalten, Ausschalten, Sammeländerungen |
| Gruppen, «Sender ordnen» | entfällt, ersetzt durch «Kanallisten» (W-1) |
| Programmdaten | bleibt für Programmquellen und spätere Korrekturen |
| Einstellungen, Aufnahmen | bleiben |

Alte Links auf entfallene Reiter leiten auf «Kanallisten» um.

## 7. Wörter

- In der Verwaltung und bei den Zuschauern heisst es für das Fernsehen auf Deutsch **Kanal** und **Kanalliste** statt
  Sender und Gruppe. **Das Radio behält Sender.** Interne Namen und Vertrag bleiben.
- Betroffen sind auf Deutsch rund 445 Texte unter `admin.tv` und wenige unter `liveTv` und `tv.liveTv` (gezählt in
  `de.json`: Texte mit «Sender» oder «Gruppe», nicht einzeln geprüft).
- Die anderen Sprachen sagen für den Fernsehsender schon Channel, Chaîne, Kanał. Dort ändert sich vor allem
  «Gruppe». Achtung: «Senderliste» heisst dort schon «Channel list». Der Bau legt im Glossar für die Kanalliste
  ein eigenes Wort fest, bevor übersetzt wird.
- Die Apps übernehmen die neuen Wörter mit ihrer nächsten Version. Bis dahin steht dort «Gruppe».

## 8. Sicherheit und Regeln

- **Logos** (Regel 10, K31-S-05): Heute holt nur der Hintergrundjob Logos, «never on a viewer's request». Neu löst auch
  das Blättern eines **Administrators** einen Abruf aus. Für Zuschauer bleibt es beim Verbot. Der Eintrag in `sites.txt`
  wird angepasst. Logo-Adressen erscheinen nie im Vertrag oder in Logs.
- **Freigaben** bleiben eine Entscheidung des Administrators: Schritt 4 zeigt Netze und Kanäle vor dem Klick.
- **Testbetrieb** (Regel 13): Lesen und Empfangen wie produktiv; für das Schalten gilt Konzept 33.
- **Migration** (Regel 5): eine Spalte `setup`; mit W-2 dazu `chosen = 0` für alle Gruppen der Quellen. Eingefrorener
  Stand davor nach `testdata/db/`.
- **Oberfläche** (Regeln 8 und 9): Tastaturtest je Schritt. Die Kachelwand ist **ein** Tab-Halt mit Pfeiltasten.
  Ziehen hat immer eine Entsprechung mit Tasten.

## 9. Bau in Paketen

| Paket | Inhalt | Hängt ab von |
|---|---|---|
| 1 | Server: Migration, Entwurf, Suche mit Qualitäten, Vorschläge, `saveLiveLists`, Fakten für Aufnahmen | – |
| 2 | Server: Logos auf Abruf, Zuordnung vor dem Speichern, laufende Sendung, Anschluss ändern, Qualität wechseln | – |
| 3 | Vertrag, Codegen, Vertragstest | 1, 2 |
| 4 | Web: Schritte 1 und 2, Ansicht Kanallisten | 3 |
| 5 | Web: Schritte 3 bis 5, Seite «Fernsehen» | 3 |
| 6 | Entfernen, was W-1 streicht; Wörter in `de` und `en`; Hilfe und Glossar | 4, 5 |

Danach dev, dann Marcos Abnahme. Übersetzungen, `task ci` und Pull Request erst nach seiner Freigabe.

**Tests mit Gewicht:** Speichern in einer Transaktion samt Abbruch; Kanal in zwei Listen aus einer genommen;
letzte Liste mit Favorit und Aufnahmeregel; Kanal ohne Liste bleibt; Programmquelle antwortet «unverändert»; zwei
Quellen
mit denselben Multicast-Gruppen; belegte Qualität; Verwerfen bei gespeicherter Quelle abgewiesen; alter Browserstand
löscht nichts; Qualität wechseln behält die Kennung;
Wiederaufnahme nach dem Neustart mit falschem Updater; Logo-Abruf auf lokale Adresse abgewiesen.

## 10. Risiken

| Risiko | Was das Konzept tut |
|---|---|
| Logos aus einer Quelle mit 28 000 Einträgen laden beim Blättern langsam | nur Sichtbares, vier gleichzeitig, Cache. Dauer nicht gemessen |
| Qualitäten falsch zusammengefasst | enge Regel, Qualität beim Kanal sichtbar und änderbar |
| Wer eine Liste löscht, verliert Kanäle, die nur dort lagen | Dialog mit Zahlen, vor dem Speichern |
| Ein Umbau an frisch abgenommenen Seiten | neuer Weg zuerst, Entfernen zuletzt (Paket 6) |
| Anbieter ändert Namen oder Gruppen | der stabile Schlüssel ohne `tvg-id` hängt an Name und Gruppe; wie heute gilt der Eintrag dann als neu und der alte als fehlend |

## 11. Entscheide von Marco (22. Dezember 2026)

Marco hat das Papier auf die Frage «Gibst du das Konzept mit allen fünf Empfehlungen frei?» freigegeben. **Es gilt
überall die Spalte «Entscheid».**

| Nr. | Frage | Entscheid (wie empfohlen) | Nicht gewählt |
|---|---|---|---|
| **W-1** | Fallen die Seite Senderliste und der Reiter Gruppen weg? | **Ja.** Zwei Wege für dasselbe wären wieder kompliziert. Sammeländerungen bleiben unter «Alle Kanäle» | Beide bleiben als «Erweitert» |
| **W-2** | Was geschieht, wenn der Anbieter neue Kanäle bringt? | **Nichts kommt von selbst.** Auf «Fernsehen» steht «12 neue Kanäle bei init7», mit Link in die Auswahl und «Nicht mehr zeigen». Bestehende gewählte Gruppen der Quelle werden beim Update abgewählt, ihre Kanäle bleiben | Gewählte Gruppen folgen weiter der Quelle |
| **W-3** | Welche Qualität ist vorgewählt? | **FHD, dann HD, 4K, HEVC, ohne Angabe, SD.** Manche Browser spielen 4K und HEVC nur nach Umwandlung im Server | Immer die höchste, wie im Mockup |
| **W-4** | Schlägt Slouchcat TV7 EPG von selbst vor? | **Nur bei einer Quelle von init7**, als Hinweis, den man wählt. Eine feste Adresse kann veralten | Gar nicht, nur eigene Adressen |
| **W-5** | Was geschieht mit Kanälen, wenn man ihre einzige Liste löscht? | **Sie fallen aus dem Fernsehen**, nach einem Dialog mit Zahlen. Das folgt aus der Regel in Abschnitt 1 | Sie bleiben in «Alle», unter «Ohne Liste» |

**Das ersetzt frühere Entscheide:**

- **W-1** ersetzt «Zwei Spalten» vom 15. Dezember und die Senderverwaltung aus Paket 14 vom 16. Dezember 2026.
- **W-2** ersetzt die Antworten 1 und 2 vom 16. Dezember: gewählte Gruppen folgen der Quelle, neue Sender kommen
  eingeschaltet ins Angebot.
- **W-5** ersetzt «Wieder anlegen» vom 15. Dezember und die bisherige Regel, dass Kanäle einer gelöschten Gruppe
  bleiben.

## 12. Nicht Teil dieses Konzepts

- Selbsttätiger Wechsel auf eine andere Qualität oder Quelle bei einer Störung
- Eigene Listen je Profil (Favoriten bleiben)
- Sendungsbilder im Programmführer
- Änderungen an Player, Pause, Aufnahmen und Begleiter

## 13. Kritik an Fassung 1 und was daraus wurde

| Befund | Eingearbeitet in |
|---|---|
| Blocker: Nach dem Speichern bleibt das Programm leer, wenn die Quelle «unverändert» antwortet | 4.4 |
| Speichern hätte bestehende Kanäle ohne Liste gelöscht | 5.2 |
| Entwurf ohne Entfernungen; Verwerfen konnte eine laufende Quelle löschen | 5.1 |
| Einzelne Adressen und Listen im Heimnetz passten nicht in Schritt 1 | 4.1 |
| Zweite Quelle übernimmt Freigaben ohne Anschluss nicht | 4.5 |
| Wirkung der gewählten Programmquelle war offen | 4.4 |
| Qualität wechseln: Konfliktfall und Zuordnung fehlten | 4.3 |
| Ersetzte Entscheide waren nicht benannt | 11, W-5 neu |
| «Alle n hinzufügen» hatte keinen Weg im Vertrag | 4.2, 5.3 |
| Sieben kleinere Punkte | 3, 4.1, 4.2, 4.5, 5.2, 8, 11 |

## 14. Gebaut: Abweichungen vom Mockup und vom Papier

**Vom Mockup, vom Papier so festgelegt:**

- Vorgewählt ist FHD, nicht die höchste Qualität (W-3).
- Der Netzwerkanschluss heisst «wird automatisch gewählt», solange der Begleiter aus ist (4.5).
- Die Programmzeilen zeigen Logo, Name und laufende Sendung, keine Sendungsbilder (4.4). «Fertig» zeigt kein laufendes
  Bild (4.6).

**Beim Bau dazugekommen:**

- Ohne Schritt 4 heisst der Knopf bei «Ohne Programm» «Speichern und fertigstellen» und speichert sofort. Mit Schritt 4
  heisst er «Ohne Programm weiter» und führt dorthin.
- `LiveEntryMapping` trägt im Entwurf den Namen des Programmkanals (`epgName`), damit nach dem Neuladen der Name statt der
  Kennung dasteht. `pinned` kennzeichnet dort, was die Seite selbst festgehalten hat und niemand gewählt hat: Eine andere
  Programmquelle verwirft nur diese Zuordnungen, alle von Hand bleiben. Beim Speichern der Listen zählen beide nicht.
- Der Entwurf trägt eine Revision. Eine Änderung kurz vor dem Schliessen geht beim Verlassen der Seite noch hinaus.
  Kommt die Seite aus dem Zwischenspeicher des Browsers zurück, liest sie den Stand neu. Hat ihn inzwischen jemand anders
  geändert, sagt sie es und überschreibt nichts.
- «Aus Kanalliste …» unter «Alle Kanäle» und die Kanallisten im Dialog eines Kanals folgen der Regel aus Abschnitt 1: Wer
  dabei die letzte Kanalliste verliert, fällt nach dem Dialog «Was wegfällt» aus dem Fernsehen (eine einzelne Adresse ist
  danach ausgeschaltet). Kanäle, die schon vorher in keiner Liste lagen, bleiben.
- Ein ausgeschalteter Kanal ohne Liste geht beim Hineinlegen an; ein Kanal in einer Liste, der von Hand aus ist, bleibt
  aus (Entscheide des Koordinators).
- Neue Kanäle bekommen immer die Nummer hinter der letzten (3, Punkt 9). Die Nummer der Quelle (`tvg-chno`) zählt nicht
  mehr.
- Die Gruppen, die der Anbieter liefert, heissen weiter «Gruppe», seine Liste «M3U-Liste». Kanalliste heisst nur, was
  der Betreiber füllt.

**Was mit den alten Seiten wegfiel und nirgends steht:** Sammelaktionen über viele Listen zugleich (suchen, ausblenden,
löschen, «Verschieben an Platz n»). Einzeln geht alles unter «Kanallisten».

**Wo die übrigen Fähigkeiten stehen:** Sammeländerungen an Kanälen und fehlende Kanäle unter «Alle Kanäle», Reihenfolge
und Ausblenden der Listen unter «Kanallisten», Abgleichsbericht und «Trotzdem übernehmen» unter «Quellen», neue Kanäle
auf der Übersicht und als Filter «Neue» in den Kanallisten, Programmquellen unter «Programmdaten».

**Offen:** Übersetzung in die übrigen zwanzig Sprachen (nach Marcos Freigabe), Schalten des Begleiters und Empfang mit
echtem Multicast, Dauer bei grossen Quellen (nicht gemessen).
