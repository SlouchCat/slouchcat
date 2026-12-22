# Konzept 32: Fernsehaufnahmen («Aufnahmen»)

Stand: 22. Dezember 2026, Fassung 2 (nach unabhängiger Prüfung), nachgeführt mit dem Mockup V3, Marcos
Entscheiden zu den Oberflächen (14.10) und seiner Abnahme von dev. Grundlage ist Marcos Auftrag vom 19. Dezember 2026
([auftrag-2026-12-19.md](auftrag-2026-12-19.md)) mit den 19 verbindlichen Entscheiden DVR-001 bis DVR-019. Der
Auftrag hebt den bisherigen Ausschluss von Aufnahmen auf, und zwar nur für die hier beschriebene Funktion; alle
anderen Nicht-Ziele bleiben. Der Architekturentscheid steht in
[ADR 0062](../../adr/0062-fernsehaufnahmen-als-verbraucher-des-empfangs.md). Fassung 1 haben drei Prüfer gelesen,
die nicht mitgeschrieben haben (Kritik, Architektur, Sicherheit); was sie fanden und was diese Fassung daraus
gemacht hat, steht in [pruefung.md](pruefung.md).

**Status: gebaut und von Marco auf dev abgenommen (22. Dezember 2026).** Marco: «Ich nehme alles ab von dev. Kannst
du nun alles mergen, prüfen und weitermachen damit ich dies bald in test und prod habe» (Entscheidungsprotokoll,
22. Dezember 2026). Was gebaut ist, was geprüft ist und was offen bleibt, steht je Vorgabe im
[Abschlussbericht](abschlussbericht.md); die Anleitung für die Benutzung ist
[docs/benutzer/aufnahmen.md](../../benutzer/aufnahmen.md).

**Wie es dazu kam.** Der Auftrag verlangte, nach Paket 1 (Analyse, Spezifikation, Bauplan) anzuhalten. Während der Analyse hat Marco am 19. Dezember 2026 geschrieben: «Ich gehe schlafen. Mache einfach
weiter und folge den Empfehlungen. Du bist autonom.» Die Produktfragen, die die Analyse aufgeworfen hat, sind
darum in Abschnitt 21 **nach der jeweiligen Empfehlung entschieden** und dort einzeln mit ihrer Alternative
aufgeführt (O-2 bis O-14). Einzeln bestätigt hat Marco sie auch mit der Abnahme nicht, und er kann jede
umstossen. Den Merge hat er am 22. Dezember 2026 beauftragt. Tag und Freigabe-Lauf brauchen weiter sein
ausdrückliches Wort für das Release (Konzept 29, ADR 0056).

**Das Mockup liegt vor.** Seit dem 20. Dezember 2026 liegt das freigegebene Mockup aus dem Auftrag in der
Fassung V3 vor (`SlouchCat_DVR_Mockups_V3.html`, SHA-256
`2f8b31875d436419872ceb539dfdc80e49e83123f232ecdb3dc5387733487cf1`). Es enthält echte Cover und Senderlogos und
liegt darum nur lokal; im Arbeitsbaum zeigt der Link `docs/planning/mockups/32-aufnahmen/SlouchCat_DVR_Mockup.html`
darauf, und Git lässt ihn aus ([NOTIZEN.md](../mockups/32-aufnahmen/NOTIZEN.md)). Bilder und Bildadressen aus dem
Mockup kommen nie ins Produkt. Abschnitt 14 beschreibt die Oberflächen nach dem Mockup und nach Marcos acht
Entscheiden vom selben Tag (E-M1 bis E-M8, Abschnitt 14.10) und nach der freigegebenen Ergänzung zum Mockup
(E-M9 bis E-M22). Für die Oberflächen-Pakete 6 und 7 hat Marco am 20. Dezember 2026 den Bauauftrag erteilt
(20.2).

Motto: **Einfach. Schnell. Stabil.** Rangfolge bei Zielkonflikten (Auftrag, Abschnitt 1): (1) die Leistung des
bestehenden Fernsehens erhalten, (2) zuverlässige Aufnahmen, (3) einfache Bedienung, (4) wenig zusätzliche
Ressourcen, (5) vorhandene Architektur und Bausteine wiederverwenden, (6) keine unnötige Komplexität.

## Wie dieses Dokument zu lesen ist

| Zeichen | Bedeutung |
|---|---|
| **[M]** | Verbindliche Anforderung aus Marcos Auftrag (DVR-001 bis DVR-019 und die Abschnitte 6 bis 12 des Auftrags) |
| **[E]** | Technische Festlegung dieses Konzepts, gewöhnliches Umsetzungsdetail; mit der Freigabe angenommen |
| **[Mockup]** | Festlegung zur Oberfläche, die das freigegebene Mockup V3 trifft (14.1) |
| **[E-M1]** bis **[E-M8]** | Marcos Entscheid vom 20. Dezember 2026 zu einer Frage, die das Mockup offen liess oder in der es dem Auftrag, dem Konzept oder dem Bestand widersprach (14.10) |
| **[O]** | Produktentscheidung, siehe Abschnitt 21. Auf Marcos Wort vom 19. Dezember 2026 nach der Empfehlung entschieden, von ihm noch nicht einzeln bestätigt; das Zeichen bleibt als Verweis auf Begründung und Alternative stehen |
| **[A]** | Technische Annahme, nicht praktisch geprüft. In Abschnitt 14 auch: Vorschlag zur Bedienung, aus dem Stil des Mockups abgeleitet und von Marco nicht einzeln entschieden; die in 21.5 gesammelten hat er mit der Freigabe der Ergänzung zum Mockup angenommen |

**In diesem Konzept steht kein Messwert.** Der Auftrag verbietet Messphasen, Prototypen, Lasttests und Langläufe
(Abschnitt 10). Aussagen zu Last und Geschwindigkeit sind begründete Architekturannahmen ([A]).

Die 19 Vorgaben behalten ihre Nummern aus dem Auftrag (`DVR-001` bis `DVR-019`). Was dieses Konzept zur
Umsetzung festlegt, trägt den Vorsatz `K32-` (`K32-T` Technik, `K32-S` Sicherheit). Abschnitt 18 ordnet jeder
Vorgabe ihre Abnahmekriterien und Testnachweise zu. Die Begriffe aus Konzept 31 gelten weiter (Quelle, Sender,
Empfang, Empfangsplatz, warm, Einstiegspunkt, Generation).

Neue Begriffe:

- **Aufnahme** = ein Auftrag, eine Sendung eines Senders für ein Konto aufzuzeichnen, samt dem, was davon auf
  der Platte liegt. Eine Aufnahme gehört genau einem Konto und kennt das Profil, das sie angelegt hat.
- **Sendezeit** = Beginn und Ende der Sendung laut Programmdaten. **Aufnahmefenster** = Sendezeit mit fünf
  Minuten Vorlauf und fünf Minuten Nachlauf.
- **Serienregel** = der dauerhafte Auftrag eines Kontos, jede Folge einer Serie auf einem Sender einmal
  aufzunehmen.
- **Mitschnitt** = der Verbraucher, mit dem eine Aufnahme am Empfang eines Senders hängt (5.1).
- **Abschnitt** = ein zusammenhängend aufgezeichnetes Stück einer Aufnahme. **Naht** = die Stelle zwischen zwei
  Abschnitten (Störung, Neustart, Überlauf, neuer Aufbau des Stroms); meist fehlt dort Sendezeit.
- **Herkunft** = ob eine Aufnahme oder Serienregel im produktiven Betrieb oder im Testbetrieb angelegt wurde
  (17.2). **Fremde Herkunft** = nicht im laufenden Betrieb entstanden.
- **Aufnahmeordner** = der eine Ordner, den der Betreiber für alle Aufnahmen festlegt. **Kontoordner** = der
  Unterordner eines Kontos darin.

## 1. Ziele und Nicht-Ziele

### 1.1 Ziele

1. Eine Sendung aus dem Programmführer oder dem laufenden Bild aufnehmen, eine Serie dauerhaft aufnehmen, und
   beides auf Web-App, Android-Handy-App und Android-TV-App ansehen und verwalten. [M DVR-014, DVR-003, DVR-017]
2. Aufnahmen stören das Fernsehen nicht: kein zweiter Empfang für einen Sender, der schon läuft, keine
   Verbindung an den Empfangsplätzen vorbei, kein Zuschauer wird verdrängt. [M DVR-001]
3. Aufnahmen sind zuverlässig: Sie überstehen Störungen und Neustarts, und was auf der Platte liegt, ist
   ehrlich gekennzeichnet (vollständig, unvollständig, fehlgeschlagen). [M DVR-012]
4. Aufnahmen gehören einem Konto, liegen in einem Ordner des Betreibers, zählen gegen ein Kontingent und
   werden nie von selbst gelöscht. [M DVR-002, DVR-010, DVR-015, DVR-016]
5. Aufnahmen stehen nur unter **Fernsehen › Aufnahmen** und folgen den Rechten und Altersregeln von SlouchCat.
   [M DVR-005, DVR-006, DVR-009, DVR-018]
6. Der Betreiber sieht in der vorhandenen Statistik, ob und wie die Funktion genutzt wird. [M DVR-019]

### 1.2 Nicht-Ziele

Aus dem Auftrag, Abschnitt 9 (dort im Wortlaut), unverändert verbindlich [M]: kein Catch-up, kein allgemeiner
Timeshift im Server ausserhalb tatsächlicher Aufnahmen, keine rückwirkende Aufnahme, keine Werbeerkennung und
kein Entfernen von Werbung, keine KI-Bearbeitung, keine Komprimierung, keine Qualitätsprofile, keine
einstellbaren Vor- und Nachlaufzeiten, keine automatische Löschung, keine Aufbewahrungsregeln, keine eigene
Ersatzplanung, keine senderübergreifenden Serienaufnahmen, keine gemeinsamen Dateien zwischen Konten, kein
Export in Bibliotheken, keine Anbindung an Sonarr oder Radarr, keine neuen Clients, keine Telemetrie, keine neue
Statistikplattform, keine Cloud-Aufnahmen, keine externen Aufnahme-Worker, kein VPN, keine DRM-Umgehung, kein
allgemeiner Umbau des Fernsehens.

Dazu aus dem Auftrag, Abschnitt 7: kein zusätzlicher Datenbankserver, kein Message-Broker, keine Microservices,
keine zweite Fernseh-Engine, keine externe DVR-Software.

Nichts wird eigenmächtig ergänzt. Wo dieses Konzept eine Möglichkeit bewusst **nicht** baut, steht das beim
jeweiligen Abschnitt («Nicht gebaut»).

## 2. Die 19 Vorgaben im Überblick

Der Wortlaut steht im Auftrag und gilt bei Widerspruch. Diese Tabelle sagt je Vorgabe in einem Satz, was sie
verlangt, und wo dieses Konzept sie umsetzt. Die Abnahmekriterien und Testnachweise stehen in Abschnitt 18.

| Vorgabe | Kern | Umsetzung |
|---|---|---|
| DVR-001 | Laufende Aufnahmen und Zuschauer sind beide geschützt; Anbieterlimits gelten; ein laufender Empfang wird geteilt; ohne Platz wartet die Aufnahme | 5 (Platz behalten: 5.2, O-8) |
| DVR-002 | Kontingent je Konto (Vorgabe und Abweichung), nur der Betreiber ändert es; Zulassungsgrenze, kein Abbruch, nie Löschen | 8 |
| DVR-003 | Serienaufnahme: jede eindeutig erkannte Folge einmal; bei Zweifel aufnehmen | 7.6, 7.7 |
| DVR-004 | Serienregel gilt nur für ihren Sender | 7.6 |
| DVR-005 | Ändern und Löschen: das anlegende Profil und das Hauptprofil; nie über Konten hinweg | 9.2 (Einschränkung für Profile mit Altersgrenze: O-4) |
| DVR-006 | Altersregel von SlouchCat; unbekannte Freigabe ist für eingeschränkte Profile unsichtbar; nicht sichtbar heisst 404 | 9.3 |
| DVR-007 | Originalqualität ohne Neukodierung, alle Tonspuren und Untertitel; MPEG-TS | 6.3, 11 |
| DVR-008 | Metadaten automatisch bei eindeutigem Treffer, sonst Programmdaten; Korrektur von Hand; nie im Schreibpfad | 10 |
| DVR-009 | Nur unter Fernsehen › Aufnahmen; keine Bibliothek, kein Export; Verlauf je Profil | 9, 11.5, 14 |
| DVR-010 | Je Konto eine eigene Datei; der Empfang wird geteilt; Schreiber sind entkoppelt | 5.5, 6 |
| DVR-011 | Fünf Minuten Vor- und Nachlauf, fest; Programmänderungen werden nachgezogen, nie eine andere Sendung | 7.2, 7.4 |
| DVR-012 | Bei Störung bis zum geplanten Ende weiter versuchen, mit der vorhandenen Wiederverbindungslogik; Neustart setzt fort; sieben unterscheidbare Zustände | 5.4, 7.1, 7.3 |
| DVR-013 | Laufende Aufnahme abspielen und im Aufgezeichneten spulen, ohne zweiten Empfang | 11.3 |
| DVR-014 | Sofortaufnahme im Player bis fünf Minuten nach Sendungsende; ohne Programmdaten begrenzte Dauer | 7.5 |
| DVR-015 | Ein Aufnahmeordner, in der Verwaltung festgelegt; Kontoordner mit stabilen Kennungen; sichere Pfade | 6.1, 6.2 |
| DVR-016 | Unbegrenzt aufbewahren, nur von Hand löschen | 6.6 |
| DVR-017 | Volle Funktion auf Web-App, Handy-App und TV-App; der Server ist die Wahrheit | 13, 14 |
| DVR-018 | Ohne Fernsehrecht kein Zugriff; kein eigener Schalter; Entzug löscht nichts | 9.1 |
| DVR-019 | Kennzahlen in der vorhandenen Statistik; Bestand und Verlauf getrennt; Verlauf überlebt das Löschen | 16 |

## 3. Ausgangslage im Repository

Untersucht am Stand `dd617cb1d` (Release 1.59.1, Vertrag 1.59.0, letzte Migration `00108_live_source_list.sql`),
nur lesend, in sieben getrennten Analysen: Empfang, Programmdaten und Aufträge, Metadaten und Wiedergabe, Rechte
und Statistik und Testbetrieb, Web-App, Android-Apps, Wiedergabe wachsender Dateien.

### 3.1 Was vorhanden ist und trägt

- **Empfang** (`server/internal/live`): ein Empfang je Sender mit Ring (8 s, höchstens 32 MiB). Der Schreiber
  wartet nie auf einen Leser; jeder Leser hat nur einen eigenen Lesezeiger und 64 KiB Kopierpuffer
  (`viewer.go`). Ein Leser, der zurückfällt, endet mit `errOverrun` und bremst niemanden. Das ist die
  Entkopplung, die DVR-010 verlangt, schon heute.
- **Vorrang** (`reception.go`, `warm.go`): Ein Empfang mit Zuschauer weicht nie (`yieldRank`). Nachbarn,
  Nachlauf und Bereitgehaltene weichen in dieser Reihenfolge. Das deckt DVR-001, sobald eine Aufnahme den Empfang
  hält wie ein Zuschauer.
- **Empfangsplätze** (`slots.go`): je Zugang gezählt, vor der Verbindung belegt, mit Sperrzeit und Reihenfolge
  bei Zugängen mit Limit.
- **Pause-Speicher** (`live/pause`, ADR 0060): Stücke mit Programmtabellen am Anfang und Index der
  Einstiegspunkte, Budget, feste Reserve von 2 GiB, Ordnerprüfung, Zugriff über `os.Root`. Das Verfahren ist die
  Vorlage für die Aufnahmedatei; der Speicher selbst ist flüchtig und bleibt unverändert.
- **Rechte** (`live/rights.go`): `mayWatch` = Sitzung mit Profil, Recht am Konto, Recht am Profil; ohne Recht
  404. Hauptprofil über `Session.IsPrimary()`.
- **Metadaten** (`server/internal/metadata`): Anbieter für TMDB, TVDB und fanart.tv hinter einer Schnittstelle;
  Vorbild ausserhalb der Bibliothek sind die Wunschtitel (`external_titles`, Konzept 25) mit eigener Tabelle,
  eigener Altersregel «unbekannt gilt als 18» und eigener Bildroute.
- **Statistik** (`admin/stats.go`, `queries/system/admin_stats.sql`, `web/src/features/admin/StatsPage.tsx`):
  eine Operation `getStats` mit den Zeiträumen 7, 30, 90 und 365 Tage.
- **Clients**: Seiten, Programmführer und Vollbild-Player für Fernsehen in allen drei Clients; Bausteine für
  Karten, Reihen, Dialoge, Speicheranzeige und Tabellen.

### 3.2 Altlasten

Konzept 28 hatte eine Aufnahmefunktion (`server/internal/live/dvr`, `docs/planning/28-live-tv/11-dvr.md`,
`web/src/features/admin/live/DvrTab.tsx`). Sie wurde am 5. Dezember 2026 mit dem ganzen Konzept 28 aus `main`
genommen (PR #271). In `main` steht davon nichts: keine Tabelle, kein Code, keine Operation, kein Text (geprüft
mit Suche nach `dvr`, `recording` und `aufnahme` in `server/`, `web/src/`, `android/` und `api/openapi.yaml`).
Reste liegen nur in der Git-Geschichte und in einem alten Arbeitsbaum. **Nichts davon wird übernommen**; dieses
Konzept ist neu aus dem Auftrag entwickelt. Die Migrationsnummern 00087 bis 00100 bleiben frei (Konzept 31,
20.1); die erste Migration der Aufnahmen ist 00109. Benutzerdaten sind nicht betroffen: produktiv hat die
Migrationen von Konzept 28 nie gesehen.

### 3.3 Widersprüche zur bestehenden Architektur

Jeder Widerspruch ist hier benannt und in dem genannten Abschnitt aufgelöst.

| # | Bestand | Was die Aufnahme braucht | Auflösung |
|---|---|---|---|
| W-1 | Aufnahmen sind Nicht-Ziel: CLAUDE.md Regel 11, Konzept 31 (1.2, 5.9, 12), ADR 0060, Spec, Plan | Aufnahmen im Umfang dieses Konzepts | Der Auftrag hebt den Ausschluss auf; die Stellen werden gezielt geändert (22) |
| W-2 | Der Empfang kennt nur flüchtige Leser: Eine neue Generation oder ein Überlauf beendet den Leser, das Gerät ruft neu ab | Ein Verbraucher, der über Nähte hinweg lebt | Mitschnitt mit eigenem Wiederaufsetzen (5.1, 5.4) |
| W-3 | Plätze kennen nur «sofort oder 409»; die Platzverwaltung meldet niemandem etwas | Warten auf einen Platz bis zum Ende des Fensters | Wartende Aufnahmen, ein Signal «Platz verfügbar» und eine Schonfrist für umschaltende Zuschauer (5.3) |
| W-4 | Die Erholung endet für Zuschauer nach sechs Versuchen (rund 18 s); K31-N-05 verbietet endlose Wiederverbindungen | Weiter versuchen bis zum geplanten Ende | Der vorhandene ruhige Dauerversuch der bereitgehaltenen Sender (ein Versuch je 30 s), begrenzt durch das Fensterende (5.4) |
| W-5 | Fernsehen läuft im Testbetrieb genau wie produktiv (Entscheid vom 14. Dezember 2026); der Wächter `TestSandboxLiveAsInProduction` verbietet jeden Riegel unter `internal/live` | Eine Kopie von produktiv darf keine geplanten Aufnahmen ausführen und nicht in Produktivordner schreiben | Eigenes Paket `internal/recording` mit Herkunftsmarke und Ordnermarke; der Entscheid vom 14. Dezember bleibt für das Schauen (17.2) |
| W-6 | Der Pause-Ordner kommt nur aus der Umgebung (K31-S-15), damit eine Kopie der Datenbank keinen Pfad mitbringt | Der Aufnahmeordner wird in der Verwaltung festgelegt (DVR-015) | Der Pfad steht in der Datenbank, gilt aber nur zusammen mit einer Marke im Ordner (6.1) |
| W-7 | Programmdaten behalten je Sendung nur Titel, Untertitel, Beschreibung, Beginn, Ende; eine Sendung hat keine stabile Kennung, jeder Lauf löscht und schreibt neu; nach drei Stunden ist sie weg | Folgen erkennen, eine Sendung nach einer Verschiebung wiederfinden | Der Leser behält Folgenangaben; die Aufnahme kopiert ihre Sendung und findet sie nach festen Regeln wieder (7.4, 7.7) |
| W-8 | Metadaten, Bilder, Fortschritt und Wiedergabe-Sitzungen hängen an `items` und damit an einer Bibliothek; `visible_items` filtert nach Bibliotheksrechten | Aufnahmen ausserhalb jeder Bibliothek (DVR-009) | Eigene Tabellen, eigene Sichtbarkeitsprüfung nach dem Vorbild der Wunschtitel und ein eigener Sitzungsdienst (9.3, 10, 11.1, 12) |
| W-15 | Der Transcoder kennt nur fertige Dateien: fester Plan, ein Kopf je Sitzung, Eingang über einen Pfad | Wachsende Aufnahmen mit Nähten, Eingang über die Pipe | Drei benannte Eingriffe in den Transcoder, mit den vorhandenen Tests als Pflichtnachweis (11.6) |
| W-16 | Die Zählung der Ströme und das Beenden von Sitzungen sind je an einer Stelle für Bibliothek und Fernsehen verdrahtet (ein Rückruf, einzelne Aufrufe) | Eine dritte Quelle von Strömen und Sitzungen | Zusammengesetzte Rückrufe und ein gemeinsamer Verteiler «Sitzungen beenden» (11.1) |
| W-9 | Fernsehen hat bewusst keine Altersregel (`rights.go`) | Aufnahmen haben eine (DVR-006) | Die Regel gilt für Aufnahmen, nicht für das laufende Programm (9.3) |
| W-10 | Die Wiedergabe der Bibliothek verlangt eine fertige Datei mit bekannter Dauer und vollständigem Index der Einstiegspunkte | Eine laufende Aufnahme abspielen (DVR-013) | Abschnitt 11 |
| W-11 | Der Verlauf der Statistik hängt an `items` und `profiles` | Verlauf, der das Löschen einer Aufnahme überlebt (DVR-019) | Eigene Verlaufstabelle ohne Bezug auf die Aufnahme (16) |
| W-12 | `accounts.id` ist nicht `AUTOINCREMENT`; SQLite kann die Nummer eines gelöschten Kontos neu vergeben | Stabile Kennung im Pfad (DVR-015) | Eigener zufälliger Ordnerschlüssel je Konto (6.2) |
| W-13 | Das Job-System plant auf die Minute, nimmt Arbeit im Sekundentakt und holt einen abgestürzten Lauf erst nach fünf Minuten wieder | Pünktliche Starts, stundenlange Läufe, schnelles Fortsetzen | Der Planer ist ein eigener Dienst mit Bestand in der Datenbank; Jobs nur für Nebenarbeit (7.3) |
| W-14 | Benachrichtigungsarten stehen als `CHECK`-Listen in zwei Tabellen und im Vertrag | Meldungen zu Aufnahmen | Eine Migration mit Tabellenumbau nach Vorlage (15) |

## 4. Architektur im Überblick

```
Anbieter ──► Empfang ──► Ring ──┬──► Zuschauer (Original, Kompatibel, Browser)        unverändert
 (ein Platz)  (live)            ├──► Pause-Abzweig (ADR 0060)                         unverändert
                                └──► Mitschnitt ──► Schreiber je Aufnahme ──► Kontoordner/<Aufnahme>/
                                                                               aufnahme.ts + index

Planer (recording) ◄──► SQLite: Aufnahmen, Serienregeln, Verlauf        Programmdaten ──► Abgleich nach jedem Lauf
Wiedergabe (recording) ──► Original: HLS aus dem Index, ohne ffmpeg
                       └─► Wandlung: vorhandener Transcoder (transcode.Manager), über eine Pipe gespeist aus Datei und Index
```

Die Aufnahme ist ein **weiterer Verbraucher des einen Empfangs** [M 7.1]. Es gibt keine zweite Engine, keinen
zweiten Weg zum Anbieter, keinen zweiten Transcoder und keinen neuen Dienst ausserhalb des Servers.

| Baustein | Ort | Aufgabe | Art |
|---|---|---|---|
| Mitschnitt | `server/internal/live` | Exportierte, schmale Schnittstelle: einen Empfang geschützt halten, seine Pakete über Nähte hinweg lesen, das Ende mit Grund erfahren; Signal «Platz verfügbar»; Dauerversuch für Empfänge mit Mitschnitt | Erweiterung |
| Programmdaten | `server/internal/live/epg`, `live/guide.go` | Folgenangaben behalten; Rückruf nach jedem Lauf | Erweiterung |
| Aufnahmedienst | `server/internal/recording` (neu) | Planer, Zustände, Rechte, Kontingent, Riegel des Testbetriebs, Löschen, Abgleich mit dem Dateisystem; einziger Besitzer der Tabellen | neu |
| Aufnahmespeicher | `server/internal/recording/store` (neu) | Ordnerprüfung und Marke, Schreiber, Index, Leser | neu |
| Wiedergabe | `server/internal/recording` (Teilpaket für Sitzungen) und `server/internal/transcode` | Sitzungen, Entscheid der Form über `playback.Decide`, Original-Playlist, Fortschritt und Grenzen; im Transcoder eine Quelle «Aufnahme» | neu, Erweiterung |
| Abgleich mit Metadaten | `server/internal/metadata` | Treffer suchen und Bilder holen; das Ergebnis geht an `recording`, das allein schreibt | Erweiterung |
| Statistik | `server/internal/admin` | Abschnitt «Aufnahmen» in `getStats`, Zahlen aus `recording` | Erweiterung |
| Daten | `server/migrations`, `server/queries/recordings/`, `store/recordingq` | Eigene Tabellen und eigene Abfragen | neu |

Warum ein eigenes Paket `recording` und nicht `live/recording`: Der Wächter `TestSandboxLiveAsInProduction`
verbietet jeden Riegel des Testbetriebs unter `internal/live` (W-5). Der Aufnahmedienst braucht einen. Das Paket
`live` bleibt frei davon; es stellt nur den Mitschnitt bereit und weiss nichts von Planung, Konten oder Dateien.
In der Platzverwaltung gilt ein Mitschnitt als Zuschauer; ein eigener Zweck ist dort nicht nötig (5.2).

Berührte harte Regeln: 2 (kein SQL auf `items`, `media_files`, `tracks` in den neuen Paketen; die Tabellen der
Aufnahmen sind eigene), 3 (`os/exec` nur in `transcode`), 4 (Dateien nur über `paths`), 5 (Migrationen nach
Vorlage), 6 und 7 (Ströme als `http.Handler`, `x-visibility`, `x-clients`), 8 und 9 (Tastaturtests, Texte und
Farben), 10 (Redaction), 11 (Nicht-Ziele), 12 (Entscheid im Server), 13 (Testbetrieb). Was sich an Regeln
ändert, steht in Abschnitt 22.

## 5. Empfang: die Aufnahme als Verbraucher

### 5.1 Der Mitschnitt

**K32-T-01** [E]. `live.Service` bekommt eine exportierte Schnittstelle «Mitschnitt» (`Tap`), die das Paket
`recording` nutzt. `live` kennt `recording` nicht; es kennt nur diese Schnittstelle und zwei Rückrufe (5.3, 7.4).

- **Öffnen** für einen Sender: Läuft der Empfang, hängt sich der Mitschnitt an (kein zweiter Anbieter-Strom,
  DVR-001). Läuft er nicht, startet er ihn über denselben Weg wie ein Zuschauer: Platz vor der Verbindung,
  Sperrzeit und Reihenfolge des Zugangs, Verdrängen von Nachbarn, Nachlauf und Bereitgehaltenen. Der Mitschnitt
  prüft selbst, was heute nur der Weg der Zuschauer prüft: Sender eingeschaltet, abspielbar, Quelle nicht
  abgewiesen.
- **Halten**: Ein Empfang mit Mitschnitt weicht nie (`yieldRank` meldet «weicht nicht»), geht nicht in den
  Nachlauf und zählt nicht zu den bereitgehaltenen Sendern (`maxWarm`). Der Empfang zählt seine Mitschnitte
  selbst.
- **Lesen**: eine eigene Lesefunktion mit eigenem Lesezeiger. `tapRead` des Pause-Abzweigs taugt nur als
  Vorbild: Es endet bei einer neuen Generation und nennt auch Einstiegspunkte, die der Ring später verwirft. Die
  Lesefunktion des Mitschnitts liefert Läufe ganzer Pakete, nennt nur **abgeschlossene** Einstiegspunkte samt
  ihrer Art, die Programmtabellen bei jeder Änderung (sie gelten für den Lauf, mit dem sie kommen), die
  Ringzeit des Blocks und die Generation. Bei einer neuen Generation leert sich der Ring, wie er es heute für
  Zuschauer tut: Was der Mitschnitt von der alten noch nicht gelesen hat, fehlt, und er setzt am ersten
  abgeschlossenen Einstiegspunkt der neuen auf. Nach einem Überlauf setzt sie am **ältesten noch vorhandenen**
  abgeschlossenen Einstiegspunkt auf. Beides meldet sie als Naht. Sie hält den Ring dabei nie fest und sucht die
  Einstiegspunkte ab ihrem Zeiger, nicht jedes Mal alle. Die neuesten 64 Pakete lässt sie liegen, bis
  entschieden ist, ob dort ein Einstiegspunkt beginnt (fester Wert, nicht gemessen).
- **Beginn**: Ein neuer Mitschnitt liest ab dem ersten Einstiegspunkt, der **nach** dem Öffnen beginnt. Aus der
  Zeit davor liest er nichts, auch nicht, was der Ring noch hält: Es gibt keine rückwirkende Aufnahme [M].
- **Ende mit Grund**: Endet der Empfang, nennt der Mitschnitt den Grund als festen Wert (`shutdown`,
  `source_changed`, `channel_gone`, `final`, `disturbed`, `limit`), nie einen Fehlertext (K32-S-11). Heute sieht
  ein Leser für Herunterfahren, geänderte Quelle und entfernten Sender dasselbe Ende; der Mitschnitt braucht die
  Unterscheidung.
- **Schliessen**: gibt den Halt frei, von jeder Goroutine aus und unabhängig davon, ob der Schreiber noch
  arbeitet. Hat der Empfang danach weder Zuschauer noch Mitschnitt, gilt die vorhandene Regel (Nachlauf,
  Bereithalten). Ein Empfang, der nie einen Zuschauer hatte, läuft nicht nach: Er nähme sonst einem Sender den
  Platz unter den Bereitgehaltenen, zu dem jemand zurückschalten will.

**K32-T-02** [M]. Ein Mitschnitt ist **kein Zuschauer**: kein `watcher`, keine Gutschrift in `live_watch_time`,
kein Strom in `ActiveStreams`, keine Zeile unter den Zuschauern der Übersicht. Die Übersicht der Verwaltung
zeigt ihn als eigene Art «Aufnahme» (ein neuer Wert an einer vorhandenen Antwort der Verwaltung). Damit zählt
eine Aufnahme ohne Zuschauer nie als Schauzeit (DVR-019).

**K32-T-03** [M]. Das Ende eines Zuschauers beendet den Empfang nicht, solange ein Mitschnitt hängt. Das Ende
eines Mitschnitts beendet ihn nicht, solange ein Zuschauer oder ein weiterer Mitschnitt hängt.

### 5.2 Vorrang

Die Regel aus Konzept 31 (7.2) bekommt eine Zeile; sonst ändert sich nichts. [M DVR-001]

| Wer einen Platz braucht | Dafür weichen | Es weichen nie | Ohne freien Platz |
|---|---|---|---|
| Zuschauer | Nachbarn, Nachlauf, Bereitgehaltene (ältester zuerst) | Zuschauer, Aufnahmen | 409 `live_slots_busy` mit der Liste der laufenden Sender, wie heute |
| Aufnahme | Nachbarn, Nachlauf, Bereitgehaltene (ältester zuerst) | Zuschauer, Aufnahmen | Die Aufnahme wartet (5.3) |
| Bereithalten, Nachbar | niemand | alle | entfällt, wie heute |

**K32-T-04** [E]. In der Platzverwaltung (`slots`) gilt der Mitschnitt als Zuschauer (`forViewer`); einen
eigenen Zweck braucht es dort nicht, der Unterschied liegt allein im Mitschnitt. Listen- und Xtream-Abrufe und
«Sender prüfen» belegen wie heute kurz einen Platz und weichen nicht; eine Aufnahme, die genau dann beginnen
will, wartet diese Sekunden.

**K32-T-53** [M DVR-001]. **Eine laufende Aufnahme behält ihren Platz.** Vom Beginn bis zum Ende behält sie den
Platz ihres Empfangs, auch während einer Störung und zwischen zwei Versuchen (5.4). Ein neuer Zuschauer bekommt
diesen Platz nicht: «Laufende Aufnahmen dürfen nicht zugunsten neuer Zuschauer unterbrochen werden.» Die Zahl der
Verbindungen zum Anbieter bleibt dabei immer höchstens die Zahl der Plätze. Der Platz wird frei, wenn die
Aufnahme endet: Fensterende, Stopp durch ein berechtigtes Profil, endgültiger Fehler.

Die Meldung an Zuschauer bleibt die vorhandene [M]. Ein Sender, der nur wegen einer Aufnahme läuft, steht in
der Liste der laufenden Sender der Meldung wie jeder andere laufende Sender, ohne Hinweis, wem die Aufnahme
gehört: Der Zuschauer kann ihn ohne weiteren Platz schauen.

Folgen, die der Betreiber kennen muss:

- Bei einem Zugang mit einem einzigen Platz belegt eine laufende Aufnahme den Zugang. Wer in dieser Zeit einen
  anderen Sender dieses Zugangs schauen will, bekommt die Meldung. Das ist die Entscheidung «Variante B».
- Das gilt auch, wenn die Quelle der Aufnahme gerade gestört ist: Der Platz bleibt bis zum Ende des
  Aufnahmefensters gehalten (O-8). Ein berechtigtes Profil kann die Aufnahme beenden und den Platz freigeben.
- Ein Konto kann mit mehreren gleichzeitigen Aufnahmen alle Plätze eines Zugangs belegen. Der Auftrag kennt
  dafür zwei Grenzen (Plätze des Anbieters, Kontingent); eine dritte baut dieses Konzept nicht (O-9).

Beides steht in der Anleitung.

### 5.3 Warten auf einen Platz

**K32-T-05** [M]. Bekommt eine Aufnahme zu Beginn ihres Fensters keinen Platz, geht sie in den Zustand
«Wartend». Warten belegt keinen Platz, öffnet keine Verbindung und verdrängt keinen Zuschauer.

`live` meldet dem Aufnahmedienst, wenn an einem Zugang ein Platz verfügbar geworden sein könnte: Ein Platz wird
frei, ein Empfang wird weichbar (sein letzter Zuschauer ist weg), die Zahl der Plätze ändert sich, der Anlauf
eines Zuschauers, der eine Aufnahme abgewiesen hat, ist zu Ende, oder die Wartezeit nach dem Start des Servers
ist vorbei. Das Signal kommt um die Schonfrist (K32-T-52) verzögert, damit der folgende Versuch nicht an ihr
scheitert. Heute meldet die Platzverwaltung niemandem etwas. Das Signal ist ein Hinweis ohne Inhalt, blockiert nie und entsteht
ausserhalb der Sperren des Empfangs; der Anlauf selbst läuft danach im Aufnahmedienst über den normalen Weg
(5.1), nie aus dem Signal heraus. Zur Sicherheit versucht eine Wartende es alle 10 s.

**K32-T-52** [E, Rang 1]. **Zuschauer gehen beim Umschalten vor.** Beim Senderwechsel gibt ein Zuschauer seinen
Platz für einen Augenblick frei, bevor sein neuer Sender ihn belegt. Eine wartende Aufnahme nimmt einen Platz
darum frühestens **2 s**, nachdem er frei geworden ist, und nicht, solange an diesem Zugang ein Anlauf eines
Zuschauers läuft oder wartet. Ohne diese Schonfrist verlöre ein Zuschauer bei einem Zugang mit einem Platz beim
Zappen seinen Platz an die Aufnahme.

Mehrere Wartende desselben Zugangs kommen in der Reihenfolge ihres Fensterbeginns zum Zug.

- Beginnt sie noch vor dem Ende ihres Fensters, läuft sie. Fehlt ihr dadurch Sendezeit über der Toleranz (7.1),
  ist sie am Ende «Unvollständig» (Grund `late_start`).
- Endet das Fenster, ohne dass sie beginnen konnte, ist sie «Fehlgeschlagen» (Grund `no_slot`).

### 5.4 Störungen, Generationen, weitere Versuche

Der Empfang behandelt Störungen wie heute: eine Folge von Versuchen mit Wartezeiten 0, 0,5, 1, 2, 5 und 10 s;
jede neue Verbindung, jeder Wechsel des Aufbaus und jeder Zeitsprung ist eine neue Generation (Konzept 31, 5.7).
Nach der Folge endet der Empfang für Zuschauer mit «gestört». Für bereitgehaltene Sender kennt er daneben schon
den **ruhigen Dauerversuch**: ein Versuch alle 60 s, das Problem bleibt in der Übersicht sichtbar.

**K32-T-06** [M DVR-012, E]. **Ein Empfang mit Mitschnitt geht nach der Folge in den ruhigen Dauerversuch**,
statt zu enden: ein Versuch alle 30 s, bis der Mitschnitt schliesst, also längstens bis zum Ende des
Aufnahmefensters. Das ist die vorhandene Wiederverbindungslogik, nicht eine neue: Ein neues Öffnen über den Weg
der Zuschauer liefe jedes Mal die ganze Folge durch (sechs Verbindungen in rund 18 s), stundenlang, und
verlängerte bei Zugängen mit Limit die Sperrzeit für alle Zuschauer. Zuschauer desselben Empfangs bekommen nach
der Folge wie heute «gestört». Das ist die benannte Ausnahme von K31-N-05 («keine endlosen Wiederverbindungen»):
begrenzt durch das Fensterende, nie nach einem endgültigen Fehler, nie vor einem wartenden Zuschauer in der
Reihenfolge des Zugangs.

**K32-T-56** [E, Rang 1; Befund der Architekturprüfung von Paket 4a]. **Der Dauerversuch kostet Zuschauer
nichts.** Seine Versuche lernen keine Sperrzeit: Eine Absage des Anbieters verlängert die Sperrzeit des Zugangs
nicht und wird nicht gespeichert; sonst stünde sie nach zwei Minuten auf dem Höchstwert, und jeder Zuschauer
dieses Zugangs bekäme «Plätze belegt», auch nach der Aufnahme. Ein Versuch beginnt nur, wenn an der Reihenfolge
des Zugangs niemand wartet und kein Anlauf eines Zuschauers läuft; stellt sich während seines Aufbaus jemand an,
bricht er den Aufbau ab und versucht es in der nächsten Runde wieder. Ein stehender Strom wird dafür nie
abgebrochen. Solange Zuschauer des Zugangs starten, entfallen darum Runden, und die Aufnahme bleibt länger
gestört (19.2).

| Ereignis | Verhalten des Mitschnitts | In der Aufnahme |
|---|---|---|
| Neue Generation (Empfang lebt weiter) | setzt am ersten abgeschlossenen Einstiegspunkt der neuen auf; der ungelesene Rest der alten fehlt | Naht |
| Überlauf (der Schreiber war länger als der Ring zurück) | setzt am ältesten noch vorhandenen Einstiegspunkt auf | Naht |
| Folge erschöpft («gestört») | ruhiger Dauerversuch, ein Versuch alle 30 s; der Platz bleibt gehalten (K32-T-53) | Naht |
| Quelle geändert (neue Adresse oder neue Freigabe; der Empfang wird dafür geschlossen) | öffnet neu, sobald die Schonfrist vorbei ist (bis zu 2 s): Zuschauer, deren Empfänge durch dieselbe Änderung endeten, kommen zuerst wieder an ihre Plätze | Naht |
| Limit des Anbieters abgewiesen (429, 458, 509, 503, zweimal in Folge) | ein neuer Versuch frühestens nach der höchsten Sperrzeit (30 s) | Naht |
| Empfang endet endgültig (Anmeldung abgewiesen, kein MPEG-TS, verschlüsselt, Freigabe fehlt, Art nicht unterstützt) | kein weiterer Versuch | Ende mit Grund `source_refused` |
| Sender ausgeschaltet, gelöscht oder Quelle entfernt | kein weiterer Versuch | Ende mit Grund `channel_gone` |
| Server fährt herunter | Schreiber schliesst sauber, Zustand bleibt «Läuft» | nach dem Start: Naht (7.3) |

Der Aufnahmedienst startet nach dem Fernsehen und hält vor ihm an. «Sender nicht gefunden» gilt erst als
endgültig, wenn das Fernsehen seine Sender geladen hat; sonst endete eine Aufnahme beim Start des Servers
fälschlich mit `channel_gone`.

**K32-T-07** [M]. Was vor einer Störung geschrieben wurde, bleibt. Wie viel Sendezeit an einer Naht fehlt, misst
der Server (6.4); daraus folgt am Ende «Abgeschlossen» oder «Unvollständig» (7.1).

### 5.5 Mehrere Aufnahmen, entkoppelte Schreiber

**K32-T-08** [M DVR-010]. Nehmen mehrere Konten denselben Sender auf, gibt es **einen** Empfang, je Aufnahme
einen Mitschnitt mit eigenem Lesezeiger und je Aufnahme einen eigenen Schreiber mit eigener Datei. Kein Schreiber
teilt mit einem anderen einen Puffer, eine Sperre oder eine Datei.

**K32-T-09** [M, E]. Je Aufnahme arbeiten **zwei** Goroutinen: Die eine liest aus dem Ring in einen
Zwischenpuffer fester Grösse (16 MiB, wächst nie), die andere schreibt aus dem Zwischenpuffer in die Datei und
zwingt die Daten auf die Platte. So hält ein langsames `Sync` auf einem Netzlaufwerk den Lesezeiger am Ring
nicht auf. Läuft der Zwischenpuffer über oder fällt der Leser hinter den Ring (8 s, höchstens 32 MiB) zurück,
verliert **diese eine** Aufnahme Sendezeit (Naht), nicht der Empfang, nicht ein Zuschauer und nicht eine andere
Aufnahme: Der Schreiber des Rings wartet nie auf einen Leser.

**K32-T-10** [M]. Ein Schreibfehler (Platte voll, Ordner weg, Ein-/Ausgabefehler) beendet nur die betroffene
Aufnahme (8.3). Ein Absturz im Schreiber einer Aufnahme wird abgefangen und beendet nur sie. Hängt die Platte
ganz, endet die Aufnahme trotzdem pünktlich: Der Planer schliesst den Mitschnitt am Ende des Fensters, auch wenn
der Schreiber nicht antwortet, und der Platz beim Anbieter wird frei.

### 5.6 Was sich am Fernsehen nicht ändert

Ring, Verteilung, Formen, Zappen, Bereithalten, Pause und die Wege der Zuschauer bleiben, wie sie sind. Eine
Aufnahme kostet den Empfang einen weiteren Leser (einen Lesezeiger). Was sich im Paket `live` ändert, ist in
5.1 bis 5.4 vollständig genannt: der Mitschnitt mit seiner Lesefunktion, der Zähler der Mitschnitte am Empfang,
der Dauerversuch für Empfänge mit Mitschnitt, das Signal «Platz verfügbar», die Schonfrist, der Verzicht auf
Nachlauf nach einer reinen Aufnahme. Annahme [A]: Der Aufwand je Aufnahme ist ein fortlaufendes Schreiben mit
der Bitrate des Senders und das Lesen der Paketköpfe; kein ffmpeg, keine GPU, höchstens rund 17 MiB
Arbeitsspeicher (Zwischenpuffer). Gemessen ist das nicht.

## 6. Aufnahmeordner und Datei

### 6.1 Der Aufnahmeordner

**K32-T-11** [M DVR-015]. Es gibt genau einen Aufnahmeordner. Der Betreiber legt ihn in der Verwaltung fest
(Fernsehen › Aufnahmen). Gespeichert wird er als Einstellung `recording.root`. Gewählt wird er mit dem
vorhandenen Ordner-Browser (ADR 0012): eine freigegebene Wurzel (`SLOUCHCAT_BROWSE_ROOTS`) plus relativer Pfad,
nie ein frei getippter absoluter Pfad.

**K32-S-01** [M]. Der Server nimmt einen Ordner nur an, wenn alle Prüfungen bestehen. Vorlage ist die Prüfung
des Pause-Ordners (K31-S-15). **Keine dieser Prüfungen schreibt**:

1. Er liegt unter einer freigegebenen Wurzel; Symlinks sind aufgelöst, das Ergebnis liegt weiter darunter.
2. Er ist nicht `/`, nicht gleich, in oder über dem Konfigurationsordner, dem Cache oder dem Pause-Ordner.
3. Er ist nicht gleich, in oder über einer Bibliothekswurzel, und keine Bibliothekswurzel liegt in ihm. Umgekehrt
   lehnt `library.ValidateNewRoot` eine neue Bibliothek in oder über dem Aufnahmeordner ab. So wird eine
   Aufnahme nie zum Bibliothekstitel (DVR-009).
4. Er existiert und ist ein echter Ordner.
5. Er ist leer oder trägt eine passende Marke (K32-S-02), und **kein Ordner über ihm** trägt eine Marke: Ein
   Speicher liegt nie in einem anderen Speicher. Geprüft wird der aufgelöste Pfad bis `/`, auch über die
   freigegebene Wurzel hinaus (Befund der Sicherheitsprüfung von Paket 2: Sonst legte eine Kopie in einem
   leeren Unterordner des Speichers von produktiv ihren eigenen an und schriebe in dessen Baum).
6. Er lässt sich nach Rechten und Einhängung beschreiben. Geprüft wird das ohne Schreibprobe, nach dem Vorbild
   von `paths.MayDeleteIn`; ob das Schreiben wirklich gelingt, zeigt die erste Aufnahme, und ein Fehler dort
   trifft nur sie (8.3).

Dieselben Prüfungen laufen bei jedem Start des Servers, vor jedem Beginn einer Aufnahme und einmal täglich; der
Ordner kann sich seit dem Festlegen geändert haben.

Zwei Befunde sind **Warnungen**, kein Hindernis [E]: Der Ordner ist für Gruppe oder andere beschreibbar (auf
Freigaben eines NAS üblich), und der Ordner liegt auf demselben Dateisystem wie Konfiguration oder Cache (volle
Aufnahmen können dann den Server treffen; die Reserve aus 8.3 schützt davor nur bis 2 GiB).

Das Ergebnis jeder Prüfung sieht der Betreiber im Klartext, dazu freien und belegten Platz.

**K32-S-02** [E]. Im Aufnahmeordner liegt eine **Marke** (`.slouchcat-recordings`): eine zufällige Kennung des
Speichers und die Angabe, ob er im Testbetrieb angelegt wurde. Dieselbe Kennung steht in der Einstellung
`recording.store`, und jede Aufnahme merkt sich die Kennung des Speichers, in den sie geschrieben wurde.

- Der Server legt eine Marke **nur** an, wenn der Betreiber einen **leeren** Ordner festlegt: mit einer neuen
  Kennung und dem laufenden Betrieb. Das ist der einzige Schreibzugriff ohne vorhandene Marke.
- Eine vorhandene Marke ändert, ersetzt oder löscht der Server **nie**.
- Der Server schreibt und löscht im Aufnahmeordner nur, wenn die Marke vorhanden ist, ihre Kennung zur
  Einstellung passt und ihr Betrieb der laufende ist. Die Prüfung der Marke steht vor jedem Schreiben und vor
  jedem Löschen.
- Abspielbar, löschbar und im Kontingent gezählt ist eine Aufnahme nur im Speicher mit ihrer Kennung.

Das hat drei Wirkungen:

- **Nicht eingehängt.** Fehlt die Einhängung, ist der Ordner leer und die Marke fehlt. Der Server schreibt dann
  nicht in das Dateisystem des Containers und legt auch keine neue Marke an, sondern meldet «Aufnahmeordner
  nicht verfügbar».
- **Kopie von produktiv.** Eine Kopie der Datenbank bringt Pfad und Kennung mit. Ist der Ordner von produktiv
  auf der Kopie eingehängt, passt der Betrieb der Marke nicht: Die Kopie liest, schreibt aber nichts und löscht
  nichts (17.2).
- **Fremder Ordner.** Ein Ordner mit der Marke einer anderen Installation wird nicht stillschweigend
  übernommen.

**K32-T-12** [E]. Zustände des Aufnahmeordners, wie die Verwaltung und die Clients sie sehen: `unset` (nicht
festgelegt: die Aufnahmefunktion ist aus, die Clients zeigen keine Aufnahme-Knöpfe), `ok`, `unavailable` (Ordner
oder Marke fehlt, nicht beschreibbar), `foreign` (Marke passt nicht, oder der Ordner liegt im Speicher eines
anderen), `readonly` (Testbetrieb mit dem Ordner von produktiv **dieser** Installation: gleiche Kennung, anderer
Betrieb; eine andere Kennung ist `foreign`). In allen Zuständen ausser `ok` beginnt keine Aufnahme (fällige warten, 7.3); vorhandene Aufnahmen
bleiben abspielbar, soweit ihre Dateien lesbar sind. Im Zustand `unset` nimmt der Server keine Bestellung an
(409 `recording_storage_unavailable`).

**Docker** [M]. `deploy/compose.yaml` hängt Medien nur lesbar ein. Für Aufnahmen kommt eine Zusatzdatei
`deploy/compose.recordings.yaml` dazu (Muster `compose.podcasts.yaml`): `${RECORDINGS_DIR:?}:/recordings`,
beschreibbar, ausserhalb von `/media`. `/recordings` gehört dann in `SLOUCHCAT_BROWSE_ROOTS`. Die
Installationsanleitung beschreibt das.

### 6.2 Aufbau im Ordner

```
<Aufnahmeordner>/
  .slouchcat-recordings                 Marke
  accounts/
    <Kontoschlüssel>/                   je Konto, vom Server angelegt
      <Aufnahmeschlüssel>/              je Aufnahme
        aufnahme.ts                     die Aufnahme
        index                           Index der Einstiegspunkte
```

**K32-S-03** [M]. Der **Kontoschlüssel** ist eine zufällige Kennung (26 Zeichen, Crockford-Base32), die der
Server beim ersten Bedarf erzeugt und in `accounts.recording_key` speichert. Er ist nicht die Kontonummer
(W-12) und enthält weder E-Mail-Adresse noch Namen. Der **Aufnahmeschlüssel** ist eine ULID. Kein Bestandteil
eines Pfads stammt aus einer Eingabe eines Benutzers, aus Programmdaten oder aus einem Sendernamen. Bevor ein
Schlüssel aus der Datenbank in einen Pfad geht, prüft der Server seine Form (Länge und Zeichen): Eine Kopie
oder eine beschädigte Datenbank darf keinen Pfad einschleusen.

**K32-S-04** [M]. Jeder Zugriff läuft über `paths` (Regel 4). `os.Root` allein genügt nicht: Es folgt Symlinks
innerhalb der Wurzel, und über einen Symlink im Aufnahmeordner käme ein Konto in den Ordner eines anderen.
Darum gilt:

- Der Server öffnet je Zugriff den **Kontoordner als eigene Wurzel**, nachdem er geprüft hat, dass
  `accounts` und der Kontoordner echte Ordner sind (keine Symlinks). Was ein Konto liest, schreibt oder löscht,
  liegt damit unter seinem Kontoordner.
- `aufnahme.ts` und `index` müssen gewöhnliche Dateien sein; alles andere wird nicht geöffnet.
- Ordner werden mit 0700, Dateien mit 0600 angelegt.
- Der Server legt nur Pfade der Form oben an und löscht nur die zwei Dateien, die er selbst angelegt hat (6.6).

### 6.3 Die Datei

**K32-T-13** [M DVR-007]. Eine Aufnahme ist **eine** MPEG-TS-Datei. Sie enthält die Nutzpakete, wie der Ring sie
hält, unverändert: das Programm des Senders mit Bild, allen Tonspuren, Untertiteln und Teletext, soweit die
Programmtabelle sie nennt (Konzept 31, Paketprüfer). Der Server kodiert nichts neu, wählt nichts aus und ändert
keinen Zeitstempel. Das Einzige, was er einfügt, sind Wiederholungen der Programmtabellen (K32-T-14). Es gibt
keine Qualitätswahl und keine nachträgliche Komprimierung.

**K32-T-14** [E]. Der Schreiber hängt nur an. Vor jedem Einstiegspunkt, den der Index nennt, schreibt er die
gültigen Programmtabellen (PAT, PMT) in die Datei, wie der Pause-Speicher es am Anfang jedes Stücks tut. Damit
beginnt die Wiedergabe an jeder Stelle des Index ohne Vorwissen. Jeder Abschnitt beginnt an einem
Einstiegspunkt.

Grenzen, die aus dem Empfang stammen und für Aufnahmen gelten [A]: Aufgenommen wird das erste Programm der
Quelle; fremde Tabellen (SDT, EIT) fehlen. Bei HLS-Quellen in fMP4 packt der Server vor dem Ring um und verliert
dabei Untertitel und Datenströme (Konzept 31, K31-S-11); solche Aufnahmen enthalten Bild und Ton, keine
Untertitel. Verschlüsselte Sender lassen sich nicht empfangen und nicht aufnehmen.

Nicht gebaut: Umpacken in ein anderes Format beim Abschluss. DVR-007 erlaubt es, falls nötig; nötig ist es
nicht, weil die Wiedergabe den Index nutzt (11).

### 6.4 Der Index

**K32-T-15** [E]. Neben der Datei liegt ein Index, der nur wächst. Ein Eintrag je abgeschlossenem
Einstiegspunkt:

| Feld | Bedeutung |
|---|---|
| Byte-Stelle | wo in `aufnahme.ts` die Tabellen vor dem Einstiegspunkt beginnen |
| Aufnahmezeit | Millisekunden seit Beginn der Aufnahme, über Nähte hinweg fortlaufend (je Abschnitt aus der Ringzeit des Empfangs gerechnet, die aus der Programmuhr des Stroms stammt) |
| Empfangszeit | Uhrzeit des Servers beim Eintreffen (UTC) |
| Art | ob ein Decoder an diesem Einstiegspunkt ohne Vorwissen beginnen kann |
| Marken | «Naht davor» mit der Lücke in Millisekunden, «Tabellen geändert» |

Den Zeitstempel des Bildes im Strom hält der Index nicht: Die Wiedergabe setzt ihre Zeit aus der Aufnahmezeit
(11.2). Der Schreiber schreibt erst die Daten, dann den Eintrag; der Index zeigt nie auf Bytes, die nicht
geschrieben sind. Die Datenbank hält die Zusammenfassung (Bytes, Dauer, Zahl der Nähte, fehlende Sendezeit) und
wird während der Aufnahme höchstens alle 10 s nachgeführt, nicht je Paket (eine Schreibverbindung für den ganzen
Server).

**K32-T-16** [E]. Welche Sendezeit fehlt, rechnet der Server aus den Empfangszeiten: Beginn des ersten
Abschnitts gegen den Sendungsbeginn, Ende des letzten gegen das Sendungsende, dazu die Lücke an jeder Naht (die
Zeit zwischen dem letzten Paket davor und dem ersten danach, soweit sie über das hinausgeht, was die Programmuhr
des Stroms erklärt). Eine Naht, an der der Strom ohne Unterbruch weiterlief, hat die Lücke null. Das ist die
Grundlage für «Abgeschlossen» und «Unvollständig» (7.1).

### 6.5 Schreiben, Abschliessen, Wiederaufnehmen

- **Schreiben.** Die Datei entsteht an ihrem endgültigen Ort; es gibt keine temporäre Datei und kein
  Umbenennen. Ob sie fertig ist, sagt allein der Zustand in der Datenbank. Daten werden alle 5 s und beim
  Abschluss auf die Platte gezwungen (`Sync`), nicht je Paket, und nie von der Goroutine, die am Ring liest
  (5.5).
- **Abschliessen.** Der Schreiber schliesst Datei und Index, der Server trägt Bytes, Dauer, Nähte, fehlende
  Sendezeit und den Endzustand ein (K32-T-21).
- **Wiederaufnehmen nach Neustart oder Absturz.** Der Server liest den Index und prüft seine Einträge von
  hinten: Die Byte-Stelle muss in der Datei liegen und dort ein Paket beginnen (Kennbyte `0x47`). Einträge, die
  das nicht erfüllen, schneidet er vom Index ab (nach einem Absturz kann der Index der Datei voraus sein, wenn
  das Dateisystem die Reihenfolge nicht hält). Ein angefangenes Paket am Ende der Datei wird abgeschnitten, sonst
  nichts. Dann hängt er einen neuen Abschnitt an. Er überschreibt nie aufgezeichnete Daten und legt für dieselbe
  Aufnahme nie eine zweite Datei an.

### 6.6 Löschen und Abgleich mit dem Dateisystem

**K32-T-17** [M DVR-016]. Der Server löscht eine Aufnahme nur, wenn ein berechtigtes Profil sie löscht (9.2)
oder ihr Konto gelöscht wird (9.4). Es gibt keine Löschung nach Zeit, nach dem Ansehen, bei vollem Kontingent,
beim Anlegen neuer Aufnahmen oder am Ende einer Serie.

**K32-T-18** [E]. Löschen läuft in zwei Schritten, damit Datenbank und Dateisystem nicht auseinanderlaufen: In
einer Transaktion wird die Aufnahme als «wird gelöscht» markiert (sofort unsichtbar, laufende Wiedergaben
enden) und ihr Ort in eine Löschliste eingetragen (Kennung des Speichers und der ganze Pfad relativ zum
Aufnahmeordner, damit die Liste auch nach dem Löschen des Kontos genügt). Danach entfernt der Server **genau
die zwei Dateien** `aufnahme.ts` und `index` (`paths.RemoveExpected`) und dann den leeren Ordner
(`paths.RemoveEmptyDir`); ein rekursives Löschen gibt es nicht. Liegt im Ordner etwas, das der Server nicht
angelegt hat, bleibt der Ordner stehen und zählt zu den «unbekannten Dateien». Zuletzt verschwinden Zeile und
Listeneintrag.

Die Löschliste arbeitet der Server beim Start, einmal täglich und immer dann ab, wenn der Aufnahmeordner wieder
`ok` wird; bricht er dazwischen ab oder ist der Ordner gerade nicht da, bleibt der Eintrag stehen. Der Platz im
Kontingent ist frei, sobald die Transaktion steht.

**K32-T-19** [M 7.3]. Ein Abgleich (beim Start und einmal täglich als Job) vergleicht Datenbank und Ordner, nur
für Aufnahmen des eingestellten Speichers:

| Befund | Verhalten |
|---|---|
| Aufnahme in der Datenbank, Datei fehlt (von Hand gelöscht, Ordner nicht eingehängt) | Kennzeichen «Datei fehlt», nicht abspielbar, zählt nicht zum Kontingent; die Zeile bleibt, der Benutzer kann sie löschen. Ist die Datei später wieder da, verschwindet das Kennzeichen |
| Dateigrösse weicht von der Datenbank ab | Die Datenbank wird nachgeführt |
| Ordner oder Datei im Aufnahmeordner, die die Datenbank nicht kennt | **Nichts wird gelöscht.** Die Verwaltung zeigt Zahl und Grösse als «Unbekannte Dateien» |
| Aufnahme «Läuft» ohne laufenden Schreiber | siehe Neustart (7.3) |

Im Zustand `readonly` und für Aufnahmen fremder Herkunft (17.2) ändert der Abgleich nichts.

### 6.7 Wechsel des Aufnahmeordners

**[O-2]**, entschieden nach Empfehlung. Ein Wechsel darf vorhandene Dateien nicht löschen, überschreiben oder
unerreichbar machen [M]. Der Server verschiebt deshalb **nichts** selbst:

- Gibt es keine Aufnahme, kann der Betreiber den Ordner frei wechseln (leerer Ordner, neue Marke).
- Gibt es Aufnahmen, nimmt der Server einen neuen Ordner nur an, wenn dieser die **Marke desselben Speichers**
  trägt, der Betreiber den Inhalt also selbst dorthin verschoben oder kopiert hat (Wiederverknüpfen nach dem
  Muster des Wurzelwechsels, ADR 0023). Der Server prüft das und nennt, wie viele Aufnahmen er am neuen Ort
  findet.
- Sonst lehnt er den Wechsel ab und nennt die Schritte: Aufnahmen beenden, Ordner verschieben, neuen Pfad
  eintragen.
- Während eine Aufnahme läuft, lässt sich der Ordner nicht wechseln.
- Im Testbetrieb zählen Aufnahmen fremder Herkunft nicht als Bestand: Auf einer Kopie von produktiv legt der
  Betreiber einen eigenen, leeren Ordner fest, ohne dass die kopierten Zeilen ihn daran hindern. Sie gehören
  zum Speicher von produktiv und sind auf der Kopie dann nicht abspielbar.

Nicht gebaut und nur auf Marcos Entscheid: ein Verschieben der Aufnahmen durch den Server («Sonderfunktion» im
Sinn von DVR-015).

## 7. Planung

### 7.1 Zustände

[M DVR-012] Sieben Zustände, im Vertrag als Aufzählung, in der Oberfläche mit diesen Worten:

| Zustand | Vertrag | Bedeutung |
|---|---|---|
| Geplant | `planned` | Das Fenster hat noch nicht begonnen |
| Wartend | `waiting` | Das Fenster läuft, die Aufnahme kann noch nicht beginnen: kein Platz beim Anbieter, Kontingent erreicht, Aufnahmeordner nicht verfügbar oder Platte voll. Der Wartegrund steht dabei |
| Läuft | `recording` | Es wird aufgezeichnet (auch während einer Störung, solange das Fenster läuft) |
| Abgeschlossen | `completed` | Die Sendezeit ist aufgezeichnet; es fehlen höchstens 10 s (O-10) |
| Unvollständig | `incomplete` | Es gibt abspielbare Daten, aber es fehlt mehr Sendezeit |
| Fehlgeschlagen | `failed` | Es gibt keine abspielbaren Daten |
| Abgebrochen | `cancelled` | Ein berechtigtes Profil hat die Aufnahme abgesagt oder so früh beendet, dass mehr als 10 s Sendezeit fehlen. Was bis dahin aufgezeichnet wurde, bleibt und ist abspielbar |

**K32-T-20** [E]. **Was fehlt.** Der Server misst die fehlende Sendezeit einer Aufnahme (6.4): die Zeit vom
Sendungsbeginn bis zum ersten aufgezeichneten Einstiegspunkt, die Zeit vom letzten aufgezeichneten Paket bis zum
Sendungsende und an jeder Naht die Zeit, in der nichts empfangen oder geschrieben wurde. Eine Naht ohne solche
Lücke (Wechsel des Aufbaus, Zeitsprung im Strom) zählt nicht. Vor- und Nachlauf zählen nicht: Eine Störung in
den fünf Minuten davor oder danach macht die Aufnahme nicht unvollständig. Bei einer Sofortaufnahme beginnt die
Rechnung am ersten Einstiegspunkt nach dem Knopfdruck.

**K32-T-21** [M, E]. **Endzustand.** Er folgt aus den Daten und daraus, wer die Aufnahme beendet hat:

| Am Ende | Beendet durch Fensterende, Fehler oder Entzug | Beendet durch ein berechtigtes Profil |
|---|---|---|
| Kein Einstiegspunkt in der Datei | «Fehlgeschlagen» | «Abgebrochen», ohne Daten |
| Daten, höchstens 10 s fehlen | «Abgeschlossen» | «Abgeschlossen» (etwa ein Stopp im Nachlauf: Die Sendung ist ganz da) |
| Daten, mehr fehlt | «Unvollständig» | «Abgebrochen», mit Daten |

«Unvollständig» und «Abgebrochen mit Daten» bleiben abspielbar und werden nie von selbst gelöscht. Eine
Aufnahme ist nie «Abgeschlossen», wenn mehr als die Toleranz fehlt.

**«Abgebrochen» ohne Daten** (Absage vor Beginn, Stopp vor dem ersten Einstiegspunkt) ist keine vorhandene
Aufnahme: Sie steht in keiner Liste der vorhandenen, zählt nirgends und ist nicht abspielbar. Ihre Zeile wird
sofort entfernt. Gehört sie zu einer Serienregel, bleibt sie bis zum Ende ihres Fensters als Merker «abgesagt»
stehen, damit die Regel sie nicht neu plant (7.6), und wird dann entfernt. Eine Aufnahme fremder Herkunft bleibt
im Testbetrieb bis zum Ende ihres Fensters stehen und endet dann nach 17.2.

Jeder Endzustand ausser «Abgeschlossen» und jeder Wartende trägt einen **Grund** (Aufzählung im Vertrag); die
Oberfläche übersetzt ihn in einen Satz. Es gibt ein Feld; treffen mehrere zu, gilt der erste dieser Reihe:

1. Was die Aufnahme beendet oder am Beginn gehindert hat: `stopped_by_user`, `sandbox`, `no_right`,
   `channel_gone`, `source_refused`, `disk_full`, `write_error`, `storage_unavailable`, `quota`, `no_slot`.
2. `missed` (der Server lief im Fenster nicht), dann `source_failed` (die Aufnahme hatte ihren Platz, aber die
   Quelle lieferte bis zum Fensterende keinen Einstiegspunkt).
3. `gap` (Unterbrechungen), dann `late_start`.

Daneben stehen an jeder Aufnahme die Zahlen: fehlende Sekunden und Zahl der Nähte.

```
planned ──► waiting ──► recording ──► completed | incomplete | cancelled (mit Daten)
   │           │            └────────► failed | cancelled (ohne Daten)
   │           └──────────────────────► failed       (Fenster vorbei: no_slot, quota, disk_full, storage_unavailable)
   ├──► failed (no_right, channel_gone, missed)
   └──► cancelled ohne Daten (Absage; im Testbetrieb: sandbox)
```

**Ganze Sendung.** Jede Aufnahme hält zusätzlich fest, ob sie die **ganze** Sendung enthält (gemessen am
Sendungsbeginn der Programmdaten, mit derselben Toleranz). Eine Sofortaufnahme, die mitten in der Sendung
begann, kann «Abgeschlossen» sein, enthält aber nicht die ganze Sendung; für Serien zählt das Kennzeichen (7.7).

### 7.2 Aufnahmefenster

**K32-T-22** [M DVR-011]. Fenster = Sendungsbeginn minus 5 min bis Sendungsende plus 5 min. Die Werte sind
Konstanten im Server; es gibt keine Einstellung, weder für den Betreiber noch für Benutzer. Alle Zeiten stehen
als UTC in Datenbank und Vertrag; die Anzeige rechnet das Gerät um. Sommerzeit, Winterzeit und Mitternacht
brauchen damit keine Sonderbehandlung im Planer: Ein Fenster ist ein Paar von UTC-Zeitpunkten.

Überlappen zwei Fenster desselben Kontos auf demselben Sender (zwei Sendungen hintereinander), sind es zwei
Aufnahmen mit je eigener Datei über denselben Empfang. Überlappen Fenster auf verschiedenen Sendern, braucht
jede ihren Platz (5.2).

**K32-T-54** [E, Schutzgrenze]. Ein Fenster ist höchstens **12 Stunden** lang. Eine Sendung, deren Fenster
länger wäre, lässt sich nicht aufnehmen (422 `programme_too_long`); eine Verlängerung aus den Programmdaten
(7.4) endet an dieser Grenze. Grund: Programmdaten enthalten Platzhalter, die einen ganzen Tag dauern, und eine
laufende Aufnahme hält ihren Platz beim Anbieter bis zum Ende.

### 7.3 Der Planer

**K32-T-23** [M 7.2, E]. Der Planer ist ein Teil des Aufnahmedienstes, kein Job (W-13). Sein Bestand steht
vollständig in der Datenbank; im Arbeitsspeicher hält er nur einen Wecker auf das nächste fällige Ereignis
(frühester Fensterbeginn einer geplanten, frühestes Fensterende einer laufenden Aufnahme) und eine Tabelle der
laufenden Schreiber. Jede Änderung stellt den Wecker neu; zur Sicherheit prüft er alle 30 s. Die Uhr ist im
Dienst austauschbar, damit Tests die Zeit steuern (`testing/synctest`). Der Planer startet nach dem Fernsehen
und hält vor ihm an (5.4).

**K32-T-24** [M]. Jeder Übergang ist **idempotent**: Er ist eine bedingte Änderung in der Datenbank («setze auf
`recording`, wenn der Zustand `planned` oder `waiting` ist») und wirkt nur, wenn sie genau eine Zeile trifft.
Je Aufnahme gibt es höchstens einen Schreiber (Tabelle im Dienst, eine Sperre je Aufnahme). Ein doppelt
ausgelöster Start erzeugt weder eine zweite Datei noch eine zweite Verbindung.

**K32-T-25** [M DVR-012]. Beim Start des Servers stellt der Planer aus der Datenbank wieder her. **Zuerst**
prüft er für jede Zeile die Herkunft (17.2): Was nicht im laufenden Betrieb entstanden ist, setzt er nicht
fort und beginnt er nicht, und die Datei fasst er nicht an; für solche Zeilen gilt allein 17.2. Für alles
andere gilt:

| Vorgefunden | Verhalten |
|---|---|
| «Läuft», Fenster noch offen | setzt fort: neuer Abschnitt in derselben Datei, Naht für die Ausfallzeit |
| «Läuft», Fenster vorbei | schliesst ab nach K32-T-21 (in der Regel «Unvollständig», Grund `gap`) |
| «Geplant» oder «Wartend», Fenster offen | beginnt jetzt; fehlt dadurch Sendezeit, wird sie «Unvollständig» (`late_start`) |
| «Geplant», Fenster vorbei | «Fehlgeschlagen» (Grund `missed`) |
| «Wartend», Fenster vorbei | «Fehlgeschlagen» mit ihrem Wartegrund |

Beim geordneten Herunterfahren schliesst jeder Schreiber Datei und Index; der Zustand bleibt «Läuft», damit der
Start fortsetzt. Eine fortgesetzte Aufnahme behält ihren Platz (K32-T-53). An einem Zugang mit Limit öffnet sie
ihre Verbindung aber erst nach der vorhandenen Wartezeit von 60 s nach dem Start des Servers (dieselbe, die für
bereitgehaltene Sender gilt): Anbieter zählen hart getrennte Verbindungen noch eine Weile, und eine abgewiesene
Verbindung verlängerte die Sperrzeit für die Zuschauer. Die Aufnahme hat durch den Neustart ohnehin eine Naht.
Findet die Fortsetzung keinen Platz oder keinen Ordner, bleibt sie «Läuft» wie eine gestörte Aufnahme: Der
Planer versucht es in jeder Runde wieder (beim Signal «Platz verfügbar» und alle 10 s) und schliesst sie am
Ende des Fensters nach K32-T-21 ab. Vor der Fortsetzung prüft er wie vor jedem Beginn das Fernsehrecht des
Kontos und den Sender (K32-T-26, zweite Prüfung); fehlt eines, endet sie nach K32-T-21 mit dem, was da ist.

**K32-T-26** [E]. Vor jedem Beginn prüft der Planer in dieser Reihenfolge:

1. Herkunft und Riegel des Testbetriebs (17.2). Passt die Herkunft nicht, beginnt die Aufnahme nie; sie bleibt
   mit ihrem Hinweis stehen, bis ihr Fenster vorbei ist, und endet dann nach 17.2.
2. Fernsehrecht des Kontos (9.1), Sender vorhanden und eingeschaltet. Fehlt eines, endet sie «Fehlgeschlagen»
   (`no_right`, `channel_gone`).
3. Aufnahmeordner `ok` (6.1), freier Platz auf der Platte (8.3) und Kontingent (8.2), noch ohne Wirkung nach
   aussen: Solange das Kontingent erreicht ist, wird kein Empfang geöffnet.
4. Der Mitschnitt (5.1): Platz und Empfang.
5. Die **Zulassung** (K32-T-39): In einer Transaktion prüft der Server das Kontingent noch einmal und setzt den
   Zustand auf «Läuft». Erst danach schreibt der Schreiber. Scheitert die Zulassung, weil das Konto sein
   Kontingent in der Zwischenzeit erreicht hat, schliesst der Server den Mitschnitt sofort wieder.

Fehlt in den Schritten 3 bis 5 etwas, **wartet** die Aufnahme mit dem passenden Wartegrund und versucht es bis
zum Ende ihres Fensters erneut: bei jedem Signal «Platz verfügbar», nach jedem Löschen einer Aufnahme des Kontos
und zur Sicherheit alle 10 s. Endet das Fenster, ist sie «Fehlgeschlagen» mit diesem Grund. «Läuft» ist eine
Aufnahme damit nur, wenn sie ihren Platz hat.

Jobs gibt es nur für Nebenarbeit, die nicht zeitkritisch ist: Abgleich mit Metadaten (10), täglicher Abgleich
mit dem Dateisystem (6.6), Aufräumen abgelaufener Verlaufszeilen und Merker (16.4).

### 7.4 Programmänderungen

**K32-T-27** [E]. Eine Sendung hat in den Programmdaten keine stabile Kennung (W-7). Jede Aufnahme trägt darum
eine **eigene Kopie** ihrer Sendung: Sender, Beginn, Ende, Titel, Untertitel, Beschreibung, Folgenangaben. Sie
hängt an keiner Zeile von `live_programmes` und übersteht deren Löschen.

**K32-T-28** [M DVR-011]. Die vorhandene Aktualisierung der Programmdaten (Job «Programmdaten laden», alle 12 h
oder nach dem Zeitplan des Betreibers) ruft am Ende jedes Laufs einen Rückruf auf, den der Aufnahmedienst
einträgt: auch nach einem teilweise gescheiterten oder abgebrochenen Lauf, mit der Liste der Quellen, deren
Sendungen neu gespeichert wurden, und ausserhalb der Sperre des Ladens, damit ein langsamer Abgleich das Laden
nicht aufhält. Die Liste ist nur ein Hinweis und kann leer sein (etwa wenn sich allein die Zuordnung eines
Senders geändert hat): Der Dienst prüft nach jedem Rückruf alle offenen Zeilen und Regeln. Enden mehrere Läufe,
während ein Rückruf läuft, folgt ein einziger weiterer Aufruf. Es gibt keine zusätzliche Überwachung und keinen häufigeren Abruf wegen einer Aufnahme.

Der Dienst sucht dann für jede geplante, wartende oder laufende Aufnahme und jeden Merker «abgesagt» ihre
Sendung im neuen Stand. Gesucht wird im Programmkanal, der dem Sender **jetzt** zugeordnet ist (die Zuordnung
kann sich von selbst oder von Hand geändert haben); die Kopie dient nur als Rückfall, wenn der Sender keine
Zuordnung mehr hat.

1. **Selbe Sendung am selben Beginn** (gleicher Titel), sofern nicht eine gemeinsame Folgenangabe eine andere
   Folge nennt [E, Entscheid des Koordinators M-4]: Das Ende wird übernommen.
2. Sonst **eindeutig wiedergefunden** in einem Abstand von höchstens drei Stunden: genau eine Sendung mit
   derselben Folgenkennung der Programmdaten; oder genau eine mit gleichem Titel und gleicher Folge nach der
   stärksten Angabe, die beide haben (7.7: Staffel und Nummer vor Untertitel); oder, wenn die Aufnahme keine Folgenangabe hat, genau eine mit gleichem Titel.
   Beginn und Ende werden übernommen.
3. Sonst **unsicher** (keine oder mehrere): Die Aufnahme behält ihre Zeiten und bekommt den Hinweis «Sendung
   in den Programmdaten nicht mehr gefunden». Eine andere Sendung wird nie an ihre Stelle gesetzt [M].

Für **geplante** Aufnahmen und Merker gilt das Ergebnis in beide Richtungen (früher, später, kürzer, länger);
das Fenster wird mit Vor- und Nachlauf neu gesetzt. Bei einer **geplanten** Aufnahme, deren Sendung sicher
wiedergefunden ist, wird auch die Kopie der Angaben (K32-T-27: Titel, Untertitel, Beschreibung, Folgenangaben,
Kategorien, Jahr) aufgefrischt [E, Entscheid des Koordinators vom 21. Dezember 2026]: Tage im Voraus sind die Daten oft
dünn. Eine fehlende Angabe ersetzt nie eine vorhandene; Treffer und Korrekturen (10) bleiben unberührt, mit
einer Ausnahme: Wird die Aufnahme dadurch serienartig (10.2) und hat sie einen **automatischen Filmtreffer**, fällt er
in derselben Transaktion samt Angaben, Bildern und Altersfreigabe weg, und der Abgleich läuft neu. Die Freigabe eines
Films gilt so nie für eine Folge; bis zum neuen Treffer ist die Freigabe unbekannt (9.3). Was ein Mensch gesetzt oder
gelöst hat, bleibt. Für
**laufende** Aufnahmen wird nur verlängert, nie gekürzt [E]. Eine Änderung erzeugt nie eine zweite Aufnahme: Sie ändert die vorhandene Zeile.

**Reihenfolge und Zusammenstoss** [E]. Nach einem Lauf zieht der Dienst **zuerst** alle vorhandenen Zeilen nach
und wendet **danach** die Serienregeln an (7.6); so plant keine Regel eine Sendung neu, deren Aufnahme nur
verschoben wurde. Das Nachziehen geht in zwei Schritten: Zuerst bekommt jede Zeile ihr Ziel aus dem neuen Stand,
ohne dass etwas geschrieben wird; dann schreibt eine einzige Transaktion alle Zeilen, so dass keine Zeile auf eine
andere trifft, die nur noch nicht nachgezogen ist (etwa wenn ein ganzer Block Sendungen eine Stunde später
beginnt). Ein Zusammenstoss ist nur, wenn zwei Zeilen desselben Kontos **nach** dem Nachziehen dieselbe Sendung
(Sender und Beginn) haben (etwa eine Einzelaufnahme neben einer Aufnahme aus einer Regel): Dann bleibt die
vorhandene, und die verschobene wird entfernt, wenn sie noch nicht begonnen hat. Hat sie begonnen, behält sie
ihre Zeiten.

**Unsichere Zeile am Ziel** [E, Entscheid des Koordinators M-3, zur Bestätigung durch Marco]. Liegt am Ziel
einer sicher wiedergefundenen Zeile eine unsichere (Stufe 3), bekommt die wiedergefundene den Platz, weil dort
nach den Programmdaten nachweislich ihre Sendung läuft. Die unsichere wird entfernt, wenn sie noch nicht
begonnen hat (wie «Abgebrochen ohne Daten»; eine Zeile einer Regel ohne Merker). Hat sie begonnen, bleibt sie,
und die wiedergefundene wird entfernt, wenn sie noch nicht begonnen hat. Ein Merker «abgesagt» verdrängt nie
eine Aufnahme.

Wie gut das greift, hängt von Qualität und Aktualität der Programmdaten ab [M]. Bei einem Lauf alle 12 h kommt
eine kurzfristige Überziehung oft zu spät an; der Nachlauf von fünf Minuten fängt kleine Verschiebungen. Der
Betreiber kann den Zeitplan des vorhandenen Jobs verkürzen (Konzept 09).

### 7.5 Einzelaufnahme und Sofortaufnahme

**Einzelaufnahme.** Der Benutzer wählt eine künftige Sendung im Programmführer. Der Client nennt Sender und
Sendungsbeginn; der Server sucht die Sendung selbst und kopiert sie. Findet er sie nicht (die Programmdaten
haben sich seit der Anzeige geändert), antwortet er 409 `programme_changed`, und der Client lädt den
Programmführer neu.

**K32-T-29** [M DVR-014]. **Sofortaufnahme.** Ein Knopfdruck im Live-Player oder auf eine laufende Sendung im
Programmführer:

- beginnt sofort, am **ersten Einstiegspunkt nach dem Knopfdruck**. Was davor lief, wird nicht aufgenommen, auch
  nicht die Sekunden, die der Ring noch hält;
- übernimmt die laufende Sendung aus den Programmdaten und endet fünf Minuten nach deren Ende; ändert sich das
  Ende, gilt 7.4. Eine Dauer nimmt der Server in diesem Fall nicht an (422): Sonst liesse sich unter dem Titel
  einer Sendung die folgende mit aufnehmen;
- gibt es für den Sender keine verwertbare Sendung (keine Programmdaten, oder die Sendung ist schon vorbei),
  verlangt der Server eine Dauer aus der festen Liste 30, 60, 90, 120 oder 180 Minuten; ohne Dauer antwortet er
  422. Eine Aufnahme ohne Ende gibt es nicht. Eine solche Aufnahme hat keinen Sendungstitel und bekommt darum
  keinen automatischen Treffer bei den Metadaten (10.2);
- prüft Aufnahmeordner, Platte und Kontingent sofort: 409 `recording_storage_unavailable` oder 409
  `recording_quota_reached`. Fehlt nur ein Platz beim Anbieter, wird sie angelegt und wartet (5.3);
- lässt sich von einem berechtigten Profil vorzeitig beenden (9.2); der Endzustand folgt K32-T-21.
- nennt der Client dazu den Beginn der gemeinten Sendung (Ergänzung vom 21. Dezember 2026), nimmt der Server
  nur auf, wenn jetzt laut Programmdaten genau diese Sendung auf dem Sender läuft. Sonst antwortet er 409
  `programme_changed` und legt nichts an: wenn noch die vorherige läuft, wenn keine läuft, wenn sie vorbei ist
  oder es sie nicht gibt. So nimmt ein Gerät, dessen Uhr vorgeht, nicht die Sendung davor unter dem falschen
  Titel auf. Eine Dauer nimmt der Server mit einem Sendungsbeginn nie an (422). Für eine bekannte Sendung
  schicken die Clients den Beginn immer mit; ohne ihn gilt, was gerade läuft.

**K32-T-30** [M]. **Keine Doppelten.** Je Konto gibt es für dieselbe Sendung (Sender und Sendungsbeginn)
höchstens eine Aufnahme, die geplant ist, wartet oder läuft; ohne Programmdaten höchstens eine laufende oder
wartende Sofortaufnahme je Sender. Ein zweiter Auftrag, auch von einem anderen Profil desselben Kontos, legt
nichts an und gibt die vorhandene Aufnahme zurück (soweit das Profil sie sehen darf, 9.3). Zwei eindeutige
Bedingungen in der Datenbank sichern das gegen gleichzeitige Aufrufe: eine für Aufnahmen mit Sendungsbeginn, eine
eigene für Sofortaufnahmen ohne Sendung (ein leerer Sendungsbeginn gälte sonst als immer verschieden).
Beide gelten je Herkunft (17.2): Auf einer Kopie kann eine eigene Zeile neben der fremden derselben Sendung
stehen, und nur die eigene läuft.

### 7.6 Serienregeln

**K32-T-31** [M DVR-003, DVR-004]. Eine Serienregel entsteht aus einer Sendung im Programmführer («Serie
aufnehmen»). Sie gehört einem Konto, kennt das anlegende Profil und gilt für **genau den Sender**, auf dem sie
angelegt wurde. Sie hält den Titel der Serie (und die Serienkennung der Programmdaten, wenn es eine gibt). Sie
hat keine einstellbaren Eigenschaften: kein anderer Sender, keine eigenen Zeiten, keine Qualität, keine
Aufbewahrung; zu bearbeiten gibt es an ihr darum nichts, sie lässt sich ansehen und löschen (O-12). Sie steht in
der Datenbank und übersteht Neustarts. Je Konto, Sender und Serie gibt es eine Regel.

**K32-T-32** [M]. Die Regel wird **angewendet** beim Anlegen, nach jedem Lauf der Programmdaten (nach dem
Nachziehen, 7.4) und wenn eine ihrer Aufnahmen anders als «Abgeschlossen» endet. Anwenden heisst: Für jede
Sendung des Senders in den nächsten 48 Stunden, die zur Serie gehört, wird eine Aufnahme geplant (die Programmdaten
reichen seit E-M24 bis 7 Tage, die Regel folgt ihnen nicht), ausser

- die Folge ist im Konto schon **vollständig vorhanden** (7.7), oder
- für dieselbe Folge ist im Konto schon eine Aufnahme geplant, wartend oder laufend, oder
- genau diese Ausstrahlung hat ein Benutzer abgesagt (Merker, 7.1).

Läuft eine Folge im Fenster zweimal, wird die erste Ausstrahlung geplant. Endet deren Aufnahme unvollständig
oder fehlgeschlagen, plant die nächste Anwendung die spätere Ausstrahlung: Das ist die Regel selbst, keine
eigene Ersatzplanung [M].

Eine Aufnahme aus einer Regel **erbt die Herkunft der Regel** (17.2), nie den Schalter des laufenden Betriebs;
eine Regel, die nicht im laufenden Betrieb entstanden ist, wird nicht angewendet.

Ist die Schutzgrenze von 500 geplanten Aufnahmen des Kontos erreicht (17.1), plant die Regel nichts Neues und
zeigt den Hinweis «Grenze der geplanten Aufnahmen erreicht»; die nächste Anwendung holt nach.

Verschwindet der Sender (gelöscht, Quelle entfernt), bleibt die Regel stehen und zeigt «Sender fehlt»; sie plant
nichts, bis der Benutzer sie löscht. Sie sucht nie auf einem anderen Sender [M DVR-004].

Löschen einer Regel sagt ihre geplanten Aufnahmen ab; laufende und vorhandene Aufnahmen bleiben.

### 7.7 Folgen erkennen

**K32-T-33** [E]. Der Leser der Programmdaten behält zusätzlich, was heute verworfen wird: `episode-num` in den
Systemen `xmltv_ns` (Staffel und Folge), `onscreen` (soweit als «S02E05» oder «2x05» lesbar) und `dd_progid`
(Serien- und Folgenkennung), dazu `category` und `date` (Jahr). `live_programmes` bekommt dafür Spalten.
Verwendet werden sie für Aufnahmen (Folgen erkennen, Abgleich mit Metadaten, Anzeige an der Aufnahme); der
Programmführer zeigt sie nicht. Altersangaben und Bilder aus den Programmdaten werden nicht übernommen (9.3,
10.4).

**K32-T-34** [M DVR-003]. Zur **Serie** gehört eine Sendung, wenn ihre Serienkennung der der Regel gleicht
oder, ohne Kennung, ihr Titel dem der Regel gleicht (verglichen ohne Gross- und Kleinschreibung und mit
vereinheitlichten Leerzeichen und Zeichenformen). Die Zugehörigkeit kommt aus den Programmdaten: Eine künftige
Sendung hat noch keine Kennung eines Metadaten-Dienstes.

Verglichen wird die Serienkennung **normiert** [E, Befund aus dem Review von Paket 3a]: Programmdaten nach dem
Muster von Gracenote führen dieselbe Serie in Folgen als `EP01234567.0042` und in Serienzeilen als
`SH01234567.0000`. Hat der Teil vor dem Punkt die Form «`EP` oder `SH`, dann nur Ziffern», zählen nur die
Ziffern; jede andere Kennung gilt unverändert. Sonst träfe eine Regel aus einer Serienzeile keine ihrer Folgen.
Staffel 0 (Sonderfolgen, `S00E05`) liest der Leser nicht als Staffel: Solche Sendungen haben dann keinen
Schlüssel aus Staffel und Folge und werden im Zweifel aufgenommen.

Jede Sendung und jede Aufnahme trägt **alle** Schlüssel, die sie hat, vom stärksten zum schwächsten:

1. Folgenkennung der Programmdaten (`dd_progid` mit Folgenteil),
2. Staffel und Folgennummer (aus den Programmdaten; an einer Aufnahme zusätzlich aus dem Abgleich mit Metadaten,
   sobald er Staffel und Folge kennt: So gehen die Kennungen der Metadaten-Dienste in den Vergleich ein),
3. Untertitel (Folgentitel), wenn er nicht leer ist und nicht dem Serientitel gleicht.

**Dieselbe Folge** sind eine Sendung und eine Aufnahme, wenn sie mindestens eine Schlüsselart gemeinsam haben
und ihr **stärkster gemeinsamer** Schlüssel gleich ist. Weicht der stärkste gemeinsame ab, sind es verschiedene
Folgen. Haben sie keine Schlüsselart gemeinsam oder hat die Sendung gar keinen Schlüssel, gilt sie als nicht
eindeutig erkannt und wird **aufgenommen**. Es wird nie eine Folge auf Verdacht übersprungen [M].

**K32-T-35** [M]. «Vollständig vorhanden» ist eine Folge nur, wenn das Konto eine Aufnahme derselben Serie und
derselben Folge hat, die «Abgeschlossen» ist, die ganze Sendung enthält (7.1) und deren Datei nicht fehlt.
«Unvollständig», «Fehlgeschlagen», «Abgebrochen» und gelöschte Aufnahmen zählen nicht. Verglichen wird im
ganzen Aufnahmebestand des Kontos, auch über Sender hinweg; geplant wird nur auf dem Sender der Regel.

**K32-T-55** [E]. **Gruppe in der Anzeige.** Aufnahmen stehen als Serie zusammen, wenn sie dieselbe
Serienkennung der Programmdaten oder, ohne Kennung, denselben vereinheitlichten Sendungstitel haben und
«serienartig» sind: Sie haben einen Folgenschlüssel, stammen aus einer Serienregel oder sind als Serie
zugeordnet. Der Gruppenschlüssel kommt damit immer aus den Programmdaten und ändert sich durch den Abgleich
nicht; zugeordnete und nicht zugeordnete Folgen bleiben eine Gruppe. Titel und Bild der Gruppe stammen von der
jüngsten für das Profil sichtbaren Folge mit Treffer, sonst aus den Programmdaten. Alles andere steht einzeln.

## 8. Kontingente und Speicher

### 8.1 Kontingent je Konto

**K32-T-36** [M DVR-002]. Der Betreiber legt eine **Vorgabe** für alle Konten fest (Einstellung
`recording.quota_default_gb`, ab Werk 50 GB, O-11) und kann je Konto einen **abweichenden Wert** setzen
(`accounts.recording_quota_gb`, leer heisst Vorgabe). Zulässig sind ganze Gigabyte von 1 bis 100 000. Ändern
kann beides nur die Verwaltung (`x-visibility: admin`); kein Konto und kein Profil ändert sein eigenes
Kontingent. Das Kontingent gilt für das Konto, nicht je Profil.

**K32-T-37** [M]. **Belegt** ist die Summe der tatsächlichen Dateigrössen aller Aufnahmen des Kontos im
eingestellten Speicher (Datei und Index), laufende eingeschlossen. Nicht eingeschlossen sind Aufnahmen mit dem
Kennzeichen «Datei fehlt», solche, die gelöscht werden, und Aufnahmen eines anderen Speichers (6.1). Nach dem
Löschen ist der Platz sofort wieder frei (K32-T-18). Für laufende Aufnahmen gilt der Stand der Datenbank, der
bis zu 10 s hinter der Datei liegt (6.4).

### 8.2 Zulassung

**K32-T-38** [M]. Das Kontingent ist eine **Zulassungsgrenze**: Eine Aufnahme beginnt nur, wenn «belegt»
kleiner als das Kontingent ist. Geprüft wird beim tatsächlichen Beginn (K32-T-26), nicht beim Planen. Planen
ist auch bei erreichtem Kontingent erlaubt (der Benutzer kann bis zum Beginn löschen); die Oberfläche warnt.

- Eine laufende Aufnahme wird nie wegen des Kontingents abgebrochen. Sie darf es überschreiten und endet
  regulär.
- Solange das Kontingent erreicht oder überschritten ist, beginnt keine weitere. Eine fällige Aufnahme
  **wartet** mit dem Wartegrund `quota`; löscht jemand im Konto etwas, beginnt sie verspätet. Endet ihr Fenster
  vorher, ist sie «Fehlgeschlagen» (Grund `quota`). Eine Sofortaufnahme wird mit 409 abgelehnt.
- Senkt der Betreiber ein Kontingent unter den belegten Wert, wird nichts gelöscht und nichts abgebrochen; es
  beginnt nur nichts Neues.
- Beginnen mehrere Aufnahmen eines Kontos, solange es noch unter dem Kontingent liegt, laufen alle zu Ende; das
  Konto kann sein Kontingent so um mehr als eine Aufnahme überschreiten. Das folgt aus der Vorgabe (keine
  Reservierung, kein Abbruch) und ist durch die Reserve der Platte begrenzt (8.3, O-9).

**K32-T-39** [M]. Prüfung und Übergang in den Zustand «Läuft» geschehen **in einer Transaktion** über die eine
Schreibverbindung des Servers. Sie steht am Ende der Prüfreihe (K32-T-26): Der Platz beim Anbieter ist dann
schon belegt, damit «Läuft» nie ohne Platz gilt. Die Vorprüfung des Kontingents davor entscheidet nichts
endgültig; sie verhindert nur, dass ein Konto am Kontingent bei jedem Versuch einen Empfang öffnet. Zwei Aufnahmen desselben Kontos, die im selben Augenblick beginnen, werden damit
nacheinander geprüft; das Ergebnis hängt nicht von der Reihenfolge der Goroutinen ab, und es gibt nie einen
halben Zustand. Eine zusätzliche Sperre im Dienst braucht es nicht. Eine Reservierung nach erwarteter Grösse
gibt es nicht [E]: Die Vorgabe verlangt eine Zulassungsgrenze nach tatsächlich belegtem Platz, und die Grösse
einer Aufnahme ist vorher nicht bekannt.

### 8.3 Die Platte als harte Grenze

**K32-T-40** [M, E]. Der Server hält auf dem Dateisystem des Aufnahmeordners eine **feste Reserve von 2 GiB**
frei (derselbe Wert wie beim Pause-Speicher; nicht einstellbar, DVR-015 verlangt keine einstellbare Reserve).
Vor dem Beginn und während des Schreibens prüft er den freien Platz:

| Lage | Vor dem Beginn | Während der Aufnahme |
|---|---|---|
| Weniger frei als die Reserve | Die Aufnahme wartet (`disk_full`); am Fensterende «Fehlgeschlagen» | Der Schreiber hört auf; Endzustand nach K32-T-21 (mit Daten «Unvollständig»), Grund `disk_full`; was geschrieben ist, bleibt |
| Schreibfehler | entfällt | wie oben, Grund `write_error` |
| Aufnahmeordner nicht `ok` (6.1) | Die Aufnahme wartet (`storage_unavailable`); am Fensterende «Fehlgeschlagen» | wie oben, Grund `storage_unavailable` |

Jede dieser Lagen betrifft nur die einzelne Aufnahme; der Server läuft weiter, Fernsehen läuft weiter. Der
Betreiber bekommt eine Meldung der vorhandenen Art «Fehler» (höchstens eine je Stunde und Ursache), das Konto
eine Meldung zur Aufnahme (15).

### 8.4 Was der Benutzer sieht

[M] Belegt, zugewiesen und verfügbar, als Balken und in Zahlen, dazu ein Hinweis ab 90 % («Speicher fast voll»)
und bei erreichtem oder überschrittenem Kontingent («Kontingent erreicht: Neue Aufnahmen beginnen erst wieder,
wenn Platz frei ist»). Ist der Aufnahmeordner nicht verfügbar, steht das statt des Balkens. Die Anzeige sieht
jedes Profil mit Fernsehrecht (9.1); sie ist eine Summe über das Konto und nennt keine einzelne Aufnahme (9.3).

## 9. Rechte, Sichtbarkeit, Altersregel

Alle Entscheide fallen im Server (Regel 12). Kein Client blendet etwas nur aus.

### 9.1 Fernsehrecht

**K32-S-05** [M DVR-018]. Jede Operation zu Aufnahmen verlangt dasselbe Recht wie das Fernsehen selbst
(`mayWatch`: Sitzung mit Profil, Recht am Konto, Recht am Profil). Ohne Recht antwortet jede Operation 404, vor
jeder anderen Prüfung: Liste, Einzelheiten, Bilder, Wiedergabe, Anlegen, Sofortaufnahme, Serienregeln,
Verwaltung der eigenen Aufnahmen, Speicheranzeige. Es gibt **keinen eigenen Schalter** für Aufnahmen: Wer
fernsehen darf, darf aufnehmen. Der Betreiber steuert über die vorhandenen Rechte (Konto) und das Kontingent,
das Hauptprofil über den vorhandenen Schalter je Profil.

### 9.2 Wer was darf

[M DVR-005] Jede Aufnahme und jede Serienregel gehört einem Konto und nennt das Profil, das sie angelegt hat.

| Handlung | Anlegendes Profil | Hauptprofil des Kontos | Andere Profile des Kontos | Anderes Konto |
|---|---|---|---|---|
| Sehen, Einzelheiten, Bilder, abspielen | ja | ja | ja | 404 |
| Geplante Aufnahme absagen | ja | ja | 403 | 404 |
| Laufende Aufnahme beenden | ja | ja | 403 | 404 |
| Aufnahme löschen | ja | ja | 403 | 404 |
| Serienregel löschen | ja | ja | 403 | 404 |
| Metadaten korrigieren | ja | ja | 403 | 404 |

«Ja» steht immer unter 9.1 und 9.3: Was ein Profil nicht sehen darf, kann es auch nicht ändern. Das 403 trägt
den Code `recording_not_yours`; es kommt erst nach allen Prüfungen der Sichtbarkeit und verrät nichts, was das
Profil nicht ohnehin sehen darf. «Bearbeiten» einer Serienregel (Auftrag, DVR-005) hat in dieser Fassung keinen
Gegenstand, weil eine Regel keine einstellbaren Eigenschaften hat (O-12).

**Administratoren** haben über die Verwaltung keinen Zugriff auf Dateien, Titel, Metadaten oder Wiedergabe der
Aufnahmen fremder Konten und beenden oder löschen dort nichts (O-13); ihr Hebel sind Recht und Kontingent. Sie
sehen je Konto die Belegung und in der aktuellen Lage je laufender oder geplanter Aufnahme Sender, Zeit, Zustand
und Konto (14.7). Das entspricht dem Stand: Die Übersicht des Fernsehens zeigt der Verwaltung heute schon,
welches Konto welchen Sender schaut. Aus Sender und Zeit lässt sich die Sendung erschliessen; das ist hier
benannt und hingenommen.

### 9.3 Altersregel

**K32-S-06** [M DVR-006]. Ein Profil sieht eine Aufnahme nur, wenn ihre Altersfreigabe innerhalb seiner Grenze
liegt. Die Formel ist die der Bibliothek (`visible_items`): `COALESCE(Altersfreigabe, 18) <= min(Grenze des
Profils, Grenze des Kontos)`. Eine Aufnahme **ohne bekannte Freigabe gilt als 18** und ist für jedes Profil mit
Altersgrenze unsichtbar. Profile ohne Grenze sehen alle Aufnahmen ihres Kontos.

Die Regel steht an **einer** Stelle im Aufnahmedienst und gilt für jede Aufnahme in jedem Zustand und auf jedem
Weg:

- Listen, Einzelheiten, Serienübersichten (eine Serie erscheint nur mit ihren sichtbaren Folgen; Zähler zählen
  nur Sichtbares), ebenso die Suche und der Filter nach Art der Liste (V-3, V-4, 13.4): Sie
  finden und zählen nur, was die Liste auch ohne sie zeigt; Treffer und `total` folgen denselben Regeln wie die
  Liste (eigenes Konto 9.2, Altersregel 9.3, ausser Haus ohne Sender «Nur im Heimnetz» 9.5),
- **Serienregeln:** Ein Profil mit Altersgrenze sieht eine Regel nur, wenn mindestens eine Aufnahme der Regel
  für es sichtbar ist; «nächste Folge» und «vorhandene Folgen» nennen nur Sichtbares. Eine Regel hat selbst
  keine Freigabe; ohne diese Bindung verriete ihre Liste Serientitel verborgener Aufnahmen,
- Kennzeichen im Programmführer («Geplant», «Läuft», «Serie», 14.3) und der Aufnahmeindikator im Live-Player,
- Bilder,
- Beginn der Wiedergabe und **jede** Anfrage an Playlist und Segmente,
- Benachrichtigungen (15),
- Antworten auf Anlegen und Ändern.

Nicht sichtbar heisst 404, nie 403 [M]. Kein Titel, kein Bild und keine Zahl einer verborgenen Aufnahme steht
in einer Antwort. Zwei Summen sind ausgenommen und hier benannt: die **Belegung des Kontingents** (sie wächst
auch, während eine verborgene Aufnahme läuft) und die **Liste der laufenden Sender** in der Meldung «Plätze
belegt» (sie nennt wie heute jeden laufenden Sender, auch einen, der nur wegen einer Aufnahme läuft, ohne zu
sagen, weshalb er läuft). Beide nennen keinen Titel und keine einzelne Aufnahme.

**Woher die Freigabe kommt** [M]. Aus dem Abgleich mit den Metadaten-Diensten (10): die Freigaben des Titels im
Freigabeland des Servers, umgerechnet wie bei Bibliothek und Wunschtiteln; ebenso nach einer Korrektur von Hand.
Ohne Treffer bleibt sie unbekannt. Altersangaben aus den Programmdaten werden nicht verwendet [E]: Der Auftrag
nennt die Metadaten-Dienste, und die Angaben der Programmdaten sind je Anbieter uneinheitlich.

Ändert sich die Freigabe (Abgleich, Korrektur, Wechsel des Freigabelandes), gilt die neue Sichtbarkeit sofort;
eine laufende Wiedergabe eines Profils, das die Aufnahme nicht mehr sehen darf, endet.

**[O-4]**, entschieden nach Empfehlung: **strenge Lesart.** Ein Profil mit Altersgrenze und Fernsehrecht darf
aufnehmen (9.1). Die Aufnahme ist für dieses Profil aber erst sichtbar, wenn ihre Freigabe bekannt und erlaubt
ist, auch als geplante oder laufende. Der Server antwortet auf das Anlegen dann mit 202 ohne Inhalt, gleich ob
es die Aufnahme schon gab, und der Client zeigt: «Die Aufnahme ist bestellt. Für dieses Profil wird sie
sichtbar, sobald ihre Altersfreigabe bekannt und erlaubt ist.»

Das hat einen Preis, der hier offen steht: Solange die Freigabe fehlt oder zu hoch ist, sieht ein Profil mit
Altersgrenze **seine eigene Bestellung nicht**, bekommt keinen Aufnahmeindikator und kann sie weder absagen noch
beenden. Für diese Profile gelten die Rechte aus DVR-005 (eigene Aufnahmen absagen, beenden, löschen) und aus
DVR-014 (Indikator, vorzeitig beenden) also erst, wenn die Aufnahme sichtbar ist; bis dahin handelt das
Hauptprofil. Damit die Zeit kurz bleibt, läuft der Abgleich schon beim Bestellen (10.1): Bei einem eindeutigen
Treffer mit erlaubter Freigabe erscheint die Aufnahme kurz darauf. Die Alternative steht in 21.2.

Die Regel für das laufende Fernsehprogramm bleibt unverändert [M]: Fernsehen selbst kennt keine Altersgrenze
(W-9).

Folge, die Marco kennen muss: Nachrichten, Sport und alles ohne Treffer bei den Metadaten-Diensten bleiben für
Kinderprofile als Aufnahme unsichtbar, obwohl sie dieselbe Sendung live sehen dürfen. Das ist DVR-006.

### 9.4 Konto, Profil und Recht ändern sich

| Ereignis | Verhalten | Kennzeichen |
|---|---|---|
| Profil gelöscht | Seine Aufnahmen und Serienregeln gehen an das Hauptprofil über (wie die Wünsche); sein Fortschritt wird gelöscht | [E] |
| Konto gelöscht | Seine Aufnahmen werden gelöscht. **Vor** der Transaktion des Löschens enden laufende Aufnahmen und Wiedergaben des Kontos (dort, wo heute schon Sitzungen enden); **in** der Transaktion verschwinden die Zeilen, und die Dateien kommen auf die Löschliste (6.6). In der Transaktion wartet nichts auf einen Schreiber: Der Server hat eine einzige Schreibverbindung. Der Dialog «Konto löschen» nennt Zahl und Grösse | **[O-5]** |
| Fernsehrecht des **Kontos** entzogen | Dateien bleiben [M]. Laufende Aufnahmen des Kontos enden (Grund `no_right`), geplante beginnen nicht (Grund `no_right`), Serienregeln ruhen. Bekommt das Konto das Recht zurück, ist alles wieder da | **[O-6]** |
| Fernsehrecht eines **Profils** entzogen | Das Profil hat keinen Zugriff mehr. Seine Aufnahmen und Regeln gehören weiter dem Konto und laufen weiter; das Hauptprofil verwaltet sie | [E] |
| Altersgrenze eines Profils geändert | Sichtbarkeit sofort neu (9.3) | [M] |

Die Rückrufe beim Löschen von Profil und Konto (`WithProfileDeleting`, `WithAccountDeleting`) halten heute je
genau eine Funktion, und die Wünsche belegen sie. Sie werden zu einer Kette; ein Test belegt, dass Wünsche und
Aufnahmen beide laufen.

### 9.5 «Nur im Heimnetz»

**[O-7]**, entschieden nach Empfehlung, gestützt auf den Auftrag (Abschnitt 8: «Bestehende Netzwerkfreigaben
respektieren»). Trägt die Quelle eines Senders die Eigenschaft «Nur im Heimnetz» (Schalter je Quelle,
Konzept 31, 21.4), gilt sie auch für die Aufnahmen dieses Senders: Aufnehmen, Sehen und Abspielen nur von einem
Gerät im Heimnetz, sonst 404. Die Aufnahme merkt sich den Wert beim Anlegen, damit er auch gilt, wenn Sender
oder Quelle später verschwinden. Es gilt das **Strengere** aus dem gemerkten und dem heutigen Wert der Quelle:
Schränkt der Betreiber eine Quelle später ein, gilt das auch für ältere Aufnahmen ihrer Sender. Der Planer selbst prüft das Netz nicht: Er läuft im Server, und der steht im Heimnetz.

### 9.6 Prüfreihenfolge

Für jede Operation eines Zuschauers: Sitzung, Profil, Fernsehrecht von Konto und Profil (404), Aufnahme gehört
zum Konto (404), Heimnetz (404), Altersregel (404), Berechtigung zum Ändern (403), dann Zustand und Grenzen
(409, 422, 403 `watch_limit_reached`, 409 `stream_limit_reached`, 409 `sandbox`).

Abrufe von Playlist, Segmenten und Bildern weist der Server zusätzlich ab (404), wenn eine andere Website sie
ausgelöst hat, wie beim Fernsehen (`crossSite` in `live/rights.go`). Für ändernde Aufrufe gilt die vorhandene
Regel des Servers gegen fremd ausgelöste Anfragen.

## 10. Metadaten und Bilder

### 10.1 Ablauf

**K32-T-41** [M DVR-008]. Der Abgleich ist ein Job (`recording.match`, allgemeiner Pool, niedrige Priorität).
Er wird eingereiht,

- wenn eine Aufnahme **bestellt** wird (so ist die Altersfreigabe bei einem eindeutigen Treffer schon vor dem
  Beginn bekannt, 9.3),
- noch einmal, wenn sie endet und keinen Treffer hat,
- und danach einmal täglich für Aufnahmen ohne Treffer, längstens sieben Tage nach ihrem Ende (ein Dienst kann
  am Tag der Aufnahme gefehlt haben).

Er läuft nie im Planer, nie im Schreiber und nie im Empfang; scheitert er, fehlt ein Dienst oder gibt es keinen
Treffer, ändert das am Zustand der Aufnahme nichts. Aufnahme und Wiedergabe brauchen ihn nicht: Titel,
Untertitel, Beschreibung, Sender und Zeit aus den Programmdaten sind immer da.

Gesucht wird mit den Mitteln des Pakets `metadata` (Anbieter, Schlüssel, Zwischenspeicher, Bildabruf für TMDB,
TVDB und fanart.tv). `metadata` liefert das Ergebnis zurück; **geschrieben** wird es vom Paket `recording`, dem
die Tabellen der Aufnahmen allein gehören (12). IMDb-Kennungen kommen nur aus den Zuordnungen dieser Anbieter;
es gibt kein Auslesen von IMDb [M]. Der Abgleich berührt weder `items` noch die Wunschtitel noch sonst etwas der
Bibliothek [M].

Aufnahmen mit demselben Suchschlüssel (Art, Titel, Jahr) teilen eine Anfrage: Der Job fragt je Schlüssel einmal
und gedrosselt. Eine Serienregel mit vielen Folgen oder ein Konto mit vielen Bestellungen erzeugt so keine Flut
von Anfragen an die Dienste [E].

### 10.2 Was als eindeutig gilt

Heute nimmt der Abgleich der Bibliothek den ersten Kandidaten. Für Aufnahmen gilt eine strengere Regel
**K32-T-42** [M, E]: Übernommen wird nur ein **eindeutiger** Treffer.

- **Serie** (die Sendung hat Staffel und Folge, einen Folgentitel, eine Serienkategorie oder gehört zu einer
  Serienregel): Suche nach dem Titel. Eindeutig ist genau ein Kandidat, dessen Titel oder Originaltitel dem
  Sendungstitel gleicht (Vergleich wie in 7.7). Danach die Folge: über Staffel und Nummer, sonst über genau
  eine Folge der Serie mit gleichem Folgentitel. Ist die Serie eindeutig, die Folge nicht, werden die Angaben der
  Serie übernommen und Folgentitel und Beschreibung der Programmdaten behalten.
- **Film** (keine Folgenangabe): Suche nach Titel und, wenn die Programmdaten ein Jahr nennen, dem Jahr.
  Eindeutig ist genau ein Kandidat mit gleichem Titel (und Jahr ±1, wenn bekannt).
- **Alles andere** (kein oder mehr als ein Kandidat): kein Treffer. Die Programmdaten bleiben stehen.
- **Aufnahmen ohne Sendung** (Sofortaufnahme mit Dauer, 7.5) werden nie automatisch zugeordnet: Sie haben
  keinen Sendungstitel. Sie bleiben damit für Profile mit Altersgrenze unsichtbar, bis ein berechtigtes Profil
  sie von Hand zuordnet.

Nachrichten, Sport, Reportagen, Unterhaltung und regionale Sendungen fallen meist in die dritte Zeile und sind
ohne Einschränkung aufnehmbar und abspielbar [M].

Ein späterer Lauf ersetzt einen automatischen Treffer nur durch einen anderen eindeutigen. Eine **Zuordnung von
Hand** oder ein von Hand entfernter Treffer wird nie automatisch überschrieben [M] (Kennzeichen an der
Aufnahme).

### 10.3 Was gespeichert wird

Bei einem Treffer, soweit der Dienst es liefert [M]: Titel in den Sprachen des Servers und Originaltitel,
Beschreibung, Jahr, Art (Film oder Serie), Staffel, Folge, Folgentitel, Besetzung, Genres, Freigaben je Land
und daraus die Altersfreigabe, die Kennungen (TMDB, TVDB, IMDb) und die Bilder (10.4). Die Kopie der
Programmdaten bleibt daneben erhalten; entfernt jemand den Treffer, ist sie wieder die Anzeige. Staffel und
Folge aus einem Treffer gehen als Folgenschlüssel in den Vergleich der Serienregeln ein (7.7).

### 10.4 Bilder

**K32-T-43** [M 6.3]. Poster, Hintergrundbild (Fanart) und Folgenbild holt der vorhandene Bildabruf mit seinem
Schutz (feste Anbieter, kein freier Abruf fremder Adressen) und legt sie im Cache ab, nicht im Aufnahmeordner;
gleiche Bilder mehrerer Aufnahmen liegen einmal. Ausgeliefert werden sie über eine eigene Route der Aufnahmen
mit Skalierung wie bei den Wunschtiteln, geprüft nach 9.1 bis 9.6. Ohne Bild zeigt der Client eine
Ersatzdarstellung aus Programmdaten und Senderlogo (14.4). Bilder aus den Programmdaten (`icon`) werden nicht
geholt [E]: Das wäre ein neuer Abruf fremder Adressen.

### 10.5 Korrektur von Hand

**K32-T-44** [M 6.5]. Ein Profil, das ändern darf (9.2), kann

- sehen, was zugeordnet ist,
- nach Film oder Serie suchen (Titel, optional Jahr),
- einen Treffer wählen, bei Serien mit Staffel und Folge,
- die Zuordnung entfernen.

Die Suche läuft über den vorhandenen Suchweg der Metadaten mit der Altersfilterung der Wunschtitel: Ein Profil
mit Altersgrenze bekommt keine Treffer über seiner Grenze und kann keinen Treffer über seiner Grenze setzen.
Die Suche ist je Konto begrenzt (vorhandener Begrenzer). Eine Korrektur gilt für **diese eine** Aufnahme.

Nicht gebaut: eine Zuordnung für alle Aufnahmen einer Serie auf einmal. Sie setzte mit einem Griff die
Altersfreigabe vieler Aufnahmen, auch solcher, die das Profil nicht sieht, und der Auftrag verlangt die
Korrektur je Aufnahme.

## 11. Wiedergabe

### 11.1 Grundsatz

**K32-T-45** [M DVR-007, 7.4]. Aufnahmen werden mit den vorhandenen Mitteln abgespielt: derselbe Entscheid
(`playback.Decide`), derselbe Transcoder (`transcode.Manager` mit seinem Budget, seiner Hardware-Wahl und seinen
Segmenten), dieselben Player in den Clients. Es entsteht kein zweiter Transcoder.

Neu ist der **Einstieg**. Die Wiedergabe der Bibliothek hängt an `items` (W-8); Aufnahmen brauchen darum einen
eigenen Sitzungsdienst im Paket `recording`. Er ist kein Nebenbei, sondern ein eigenes Teilpaket (20.2, 5b):
Sitzung anlegen, Form entscheiden, Transcoder-Sitzung führen, Fortschritt annehmen, Leerlauf erkennen, beenden.
Er muss an allen Stellen enden, an denen heute eine Wiedergabe der Bibliothek endet: Abmelden, Profilwechsel,
Entzug eines Geräts, Erreichen des Tageslimits, Löschen von Profil oder Konto; dazu, wenn die Aufnahme gelöscht
oder für das Profil unsichtbar wird. Heute ruft jede dieser Stellen die Wiedergabe einzeln auf. Als
vorbereitender Schritt entsteht darum ein gemeinsamer Verteiler «Sitzungen dieses Profils, Kontos oder Geräts
beenden», an dem Bibliothek, Radio, Fernsehen und Aufnahmen hängen [E].

**K32-S-07** [M 8]. Die Grenzen der Wiedergabe gelten unverändert und lassen sich über Aufnahmen nicht umgehen:

- **Ströme.** Eine Wiedergabe einer Aufnahme ist ein Strom des Profils. Gezählt werden Bibliothek, Fernsehen
  und Aufnahmen zusammen, jede Quelle einmal; am Limit 409 `stream_limit_reached`. Das verlangt drei Richtungen:
  Die Zulassung der Bibliothek sieht Fernsehen und Aufnahmen, das Fernsehen sieht Bibliothek und Aufnahmen, die
  Aufnahmen sehen beide. Heute gibt es dafür einen einzigen Rückruf, den das Fernsehen belegt; er wird zu einem
  zusammengesetzten Rückruf, das Fernsehen bekommt einen gleichartigen, und alle drei zählen unter derselben
  Sperre gegen gleichzeitige Starts.
- **Tageslimit.** Die gespielte Zeit zählt zum Tageslimit des Profils (11.5); am Limit 403
  `watch_limit_reached`, eine laufende Wiedergabe endet.
- **Meldepflicht** (K32-S-22). Eine Wiedergabe bekommt Segmente nur, solange sie Fortschritt meldet: Liegt die
  letzte Meldung länger als 60 s zurück, liefert der Server keine weiteren Segmente, bis eine kommt. So lässt
  sich das Tageslimit nicht umgehen, indem ein Client die Meldungen unterdrückt. Was bleibt, ist dasselbe
  Restrisiko wie bei der Bibliothek: ein eigens gebauter Client, der falsche Zeiten meldet (19.2).
- **Grenzen des Profils** für Bitrate und Bildhöhe gehen in den Entscheid ein wie bei der Bibliothek.
- **Jede Anfrage** an Playlist, Segment und Bild prüft Sitzung, Recht und Sichtbarkeit neu (9.6). Zugangsdaten
  stehen nie in einer Adresse; die Sitzung der Wiedergabe ist eine zufällige Kennung, die nur zusammen mit der
  Anmeldung des Profils gilt, das sie begonnen hat.

### 11.2 Zwei Formen

| Form | Für | Weg | ffmpeg |
|---|---|---|---|
| **Original** | Geräte, die MPEG-TS und die Codecs der Aufnahme können (die Android-Apps melden das) | HLS-Playlist, die der Server aus dem Index bildet; die Segmente sind Stücke der Aufnahmedatei zwischen zwei Einstiegspunkten | nein |
| **Wandlung** | alle anderen (Browser; Geräte ohne passenden Decoder; Grenzen des Profils) | vorhandener Transcoder: Remux (Bild kopiert, Ton immer als AAC kodiert, 11.6) oder Transcode, als HLS mit fMP4 wie bei der Bibliothek | ja |

Welche Form gilt, entscheidet `Decide` aus Probe, Fähigkeiten des Geräts und Grenzen des Profils. Die Probe
(ffprobe) entsteht einmal, sobald die Aufnahme genug Daten hat, und steht an der Aufnahme, ohne Dateinamen. Auch
ffprobe bekommt die Daten **über die Pipe** (die ersten Megabyte ab dem ersten Indexeintrag), mit festem
Eingabeformat, `-protocol_whitelist pipe`, leerer Umgebung und den Grenzen der Live-Aufrufe: Der Inhalt stammt
von einem fremden Anbieter. Der ffprobe-Aufruf der Bibliothek (Pfad, geerbte Umgebung) wird für Aufnahmen nicht
verwendet.

**K32-T-46** [E]. **Original.** Die Playlist nennt je Segment ein Stück von rund vier Sekunden, geschnitten an
Einstiegspunkten des Index, an denen ein Decoder beginnen kann; an jeder Naht steht eine Diskontinuität
(`EXT-X-DISCONTINUITY`). Die Nummern der Segmente folgen fest aus dem Index und ändern sich nie mehr. Die
Zieldauer der Playlist (`EXT-X-TARGETDURATION`) ist fest 10 s, weil sie sich bei einer wachsenden Playlist nicht
ändern darf; liegt zwischen zwei Einstiegspunkten mehr, gilt Annahme 19.3. Der Server liefert nur Bytes aus, die
der Index schon nennt. Zeitstempel bleiben, wie sie sind; Sprünge an Nähten und der Überlauf der Stromzeit sind
Sache des Players, der dafür die Diskontinuität hat.

**K32-T-47** [E]. **Wandlung.** Der Transcoder bekommt eine Quelle «Aufnahme» (11.6):

- Der Plan der Segmente kommt aus dem Index statt aus der Zeitachse der Datei.
- ffmpeg bekommt die Daten vom Server **über eine Pipe**, ab der Byte-Stelle eines Einstiegspunkts und bis zu
  einer festen Byte-Stelle, nie einen Pfad. Die Zeit der Ausgabe setzt der Server aus dem Index.
- **Jeder Lauf endet spätestens an der nächsten Naht.** Kein Lauf geht über eine Naht: Dort springen die
  Zeitstempel, und Format oder Auflösung können wechseln.
- **Jeder Abschnitt hat seinen eigenen Kopf** (Init-Segment). Die Playlist setzt an der Naht eine Diskontinuität
  und nennt den neuen Kopf (`EXT-X-MAP`). Heute kennt eine Sitzung genau einen Kopf.

Damit ist der Index die Wahrheit über Zeit und Grenzen, unabhängig davon, wo die Stromzeit beginnt, ob sie
überläuft und ob es Nähte gibt.

Zeilensprung [E]: Für Aufnahmen mit Zeilensprung wandelt der Transcoder das Bild für den Browser mit
Entflechtung, wie es die Bild-Umwandlung des Fernsehens tut. Die Android-Apps zeigen Zeilensprung in der Form
Original so wie beim Fernsehen.

### 11.3 Laufende Aufnahmen

**K32-T-48** [M DVR-013]. Eine Aufnahme ist abspielbar, sobald ihr erster Abschnitt einige Sekunden lang ist.
Für beide Formen gilt:

- Die Playlist ist vom Typ `EVENT` ohne Ende und beginnt am Anfang (`EXT-X-START` mit Versatz 0; der Client
  setzt die gemerkte Stelle). Sie wächst, während die Aufnahme läuft, und bekommt ihr Ende, wenn die Aufnahme
  endet.
- Abspielen, Pause, Fortsetzen und Spulen gehen im ganzen schon aufgezeichneten Bereich. Dahinter gibt es
  nichts: Die Playlist endet dort, die Antwort auf `play` nennt die verfügbare Dauer, und ein Segment jenseits
  davon gibt es nicht.
- Die Wiedergabe liest nur die Datei. Sie öffnet keinen Empfang, belegt keinen Platz und hängt nicht am Ring
  [M]. Das gilt auch, wenn derselbe Sender gerade läuft.
- Leser und Schreiber teilen nichts ausser der Datei: Der Schreiber hängt an, der Leser liest bis zur zuletzt
  im Index genannten Stelle. Abspielen, Spulen, Pause oder das Ende eines Players ändern an der Aufnahme nichts
  [M].
- In der Form Wandlung endet jeder ffmpeg-Lauf an der Stelle, bis zu der beim Start aufgezeichnet war (oder an
  der Naht davor); der Plan bekommt neue Segmente angehängt, Grenzen bekannter Segmente ändern sich nie. Wer
  dicht am Ende der Aufnahme schaut, löst darum häufiger einen neuen Lauf aus [A]; ein Mitlaufen von ffmpeg am
  Dateiende wird nicht gebaut.

Das ist kein Timeshift des Fernsehens [M]: Es gibt die Funktion nur für eine tatsächlich begonnene Aufnahme,
und die Pause des Fernsehens (ADR 0060) bleibt unverändert und getrennt.

### 11.4 Tonspuren und Untertitel

Die Aufnahme enthält alles, was der Empfang liefert (6.3). In der Form **Original** wählt das Gerät Tonspur und
Untertitel selbst, soweit sein Player sie kann [A]. In der Form **Wandlung** gilt die Tonspurwahl des
Transcoders nach Sprache; die Spuren werden für Aufnahmen über ihre Kennung im Strom (PID) gewählt, damit ein
Wechsel der Tabellen an einer Naht keine falsche Spur trifft. DVB-Untertitel und Teletext kann der Transcoder
heute weder als Text ausgeben noch einbrennen; im Browser gibt es sie für Aufnahmen darum in der ersten Fassung
nicht (bekannte Einschränkung, 19.2, wie beim Fernsehen im Browser).

### 11.5 Fortschritt, Verlauf, gespielte Zeit

**K32-T-49** [M DVR-009]. Je Profil und Aufnahme merkt sich der Server die Stelle, die Dauer zu diesem
Zeitpunkt und ob die Aufnahme gesehen ist (Regel der Bibliothek für «gesehen», angewendet auf Aufnahmen mit
Endzustand). «Weiterschauen» und der Balken an der Karte kommen daraus. Die Aufnahme gehört dem Konto, der
Fortschritt dem Profil.

**K32-T-50** [M DVR-019]. **Gespielte Zeit** misst der Server wie bei der Bibliothek: Der Player meldet alle
zehn Sekunden Stelle und tatsächlich gespielte Zeit seit der letzten Meldung; der Server begrenzt sie auf die
Zeit, die seit der letzten Meldung dieser Wiedergabe wirklich vergangen ist (Formel von `boundPlayed`, als
eigene Fassung auf den Tabellen der Aufnahmen). Pause zählt nicht, Spulen zählt nicht, zweimal Ansehen zählt
zweimal, mehrere Profile zählen je für sich. Jede Meldung trägt eine fortlaufende Nummer; eine wiederholte oder
verspätete Meldung zählt nicht noch einmal. Nach einem Neustart des Servers beginnt der Client eine neue
Wiedergabe; gutgeschrieben ist, was bis dahin gemeldet war.

Jede Gutschrift geht in derselben Transaktion an zwei Stellen: je Profil und Viertelstunde in eine eigene
Tabelle (Muster `live_watch_time`) und als Summe in die Verlaufszeile der Aufnahme (16.2), aus der die
Wiedergabequote kommt. Die beiden Summen des Tageslimits (`SumPlayedMs`, `SumPlayedMsByQuarterHour`) bekommen
die Viertelstunden als vierte Quelle. Jede Sekunde steht in genau einer Quelle des Tageslimits: Fernsehen
schreibt nur für Zuschauer des Fernsehens, eine Aufnahme ohne Wiedergabe schreibt nirgends, die Wiedergabe einer
Aufnahme schreibt nur in die Tabelle der Aufnahmen.

Nicht gebaut: Vorschaubilder beim Spulen, Herunterladen von Aufnahmen aufs Gerät, «als gesehen markieren» von
Hand. Nichts davon verlangt der Auftrag.

### 11.6 Was sich am Transcoder ändert

Die Quelle «Aufnahme» ist **nicht rein additiv**. Sie berührt drei vorhandene Stellen in
`server/internal/transcode`; der Weg der Bibliothek darf sich dabei im Verhalten nicht ändern, und die
vorhandenen Tests des Transcoders sind dafür der Pflichtnachweis [E]:

1. **Sitzung** (`session.go`). Heute hält sie einen festen Plan und einen Kopf. Sie bekommt eine Schnittstelle
   für den Plan (fest wie bisher oder wachsend), führt Zustände von Segmenten, die dazukommen, liest den Plan
   unter ihrer Sperre und kennt je Abschnitt einen Kopf. Die Lebenszeit des Zubringers hängt am Lauf: Endet oder
   stirbt ein Lauf, endet sein Zubringer.
2. **Argumente** (`pipeline.go`). Aufnahmen bekommen eine eigene Argumentliste (`recordingArgs`) statt Zweigen
   in der vorhandenen: Eingang über die Pipe mit festem Format, ohne Zeitsuche im Eingang, Ausgabezeit aus dem
   Index und der Bildzeit am Einstiegspunkt (siehe Nachtrag), Wahl der Spuren über die PID, Entflechtung bei
   Zeilensprung (die Probe bekommt die Felder dafür).

   **Nachtrag aus dem Bau (Paket 5c, 20. Dezember 2026; Entscheid des Koordinators, von Marco zu bestätigen).**
   Vorgesehen war «ohne `-copyts`, Ausgabezeit aus dem Index». Der gezielte Test zu 19.3 Zeile 1 und 2 hat das
   widerlegt: Ohne `-copyts` zieht ffmpeg den frühesten Zeitstempel der Eingabe ab, und der hängt vom Tonvorlauf
   am Einstiegspunkt ab; dasselbe Bild bekam in zwei Läufen 14,021 s und 14,245 s. Gebaut ist darum:
   - Ein Lauf behält die Zeitstempel des Stroms (`-copyts`) und verschiebt sie mit `-output_ts_offset` so, dass
     das Bild am Einstiegspunkt auf seine Zeit im Index plus 10 s fällt (**Anker**). Die Bildzeit liest der
     Server vor dem Start aus den ersten Bytes ab dem Einstiegspunkt (begrenzt, geprüfter Leser). Alle Läufe
     eines Abschnitts nutzen den Anker seines ersten Einstiegspunkts, solange der eigene höchstens 2 s davon
     abweicht.
   - Die **Grenzen** der Segmente bleiben die Einstiegspunkte des Index (11.2). Die **Schnittzeit** jeder
     Grenze kommt aber aus der Bildzeit an diesem Einstiegspunkt, nicht aus dem Abstand der Indexzeiten: Der
     Index misst die Programmuhr beim Eintreffen, und Bildzeit und Programmuhr schwanken gegeneinander um
     einige 100 ms. So trifft jeder Schnitt in jedem Lauf dasselbe Bild. Die Playlist bleibt aus dem Index;
     die Dauer eines Segments weicht um diese Schwankung von ihr ab (begrenzt, läuft nicht auf).
   - Ist an einer Grenze keine Bildzeit lesbar, gilt für diese eine Grenze die Zeit des Index. Bei anderer
     Bild-PID, bei einer Zeit, die nicht nach der vorigen liegt, und bei mehr als 2 s Abstand zum Index endet
     der Lauf vor der Grenze; ein neuer Lauf beginnt dort.
   - Ein Lauf deckt höchstens 150 Segmente (die Liste der Schnittzeiten ist ein Argument und muss unter der
     Grenze des Kerns für ein Argument bleiben); danach beginnt ein neuer Lauf.
   - Die Aufnahme wird je Vorbereitung eines Laufs einmal geöffnet; Anker, Grenzen und die Bytes des Laufs
     kommen über denselben Leser.

   **Nachtrag vom 22. Dezember 2026 (Befund auf dev).** Die Form Wandlung kopiert den Ton nie, sie kodiert ihn
   immer als AAC: Stereo, mehr Kanäle nur für ein Gerät, das sie meldet. Bei AC-3 galt das schon, bei AAC wurde
   noch kopiert. Ein MPEG-TS führt AAC als ADTS; der Kopf der fMP4-Ausgabe entsteht vor
   dem ersten Tonpaket, und ihm fehlte darum die Beschreibung des Tons (`AudioSpecificConfig`). Chromium lehnte
   die Aufnahme deshalb ab. Das Bild wird weiter kopiert, die Form Original ist nicht betroffen.
3. **Playlist** (`playlist.go`). Neben der vorhandenen Playlist für fertige Dateien eine für Aufnahmen: Typ
   `EVENT`, Diskontinuitäten, ein Kopf je Abschnitt, Ende erst, wenn die Aufnahme endet.

Dazu neu: der Plan aus dem Index (`NewRecordingPlan`: Grenzen aus den Einstiegspunkten, erzwungene Grenze an
jeder Naht, je Segment die Byte-Stelle; `NewPlan` bleibt) und die Probe über die Pipe (11.2).

**K32-S-16** [M 8, E]. **Start von ffmpeg für Aufnahmen.** Läufe für Aufnahmen starten über eine **eigene**
Startfunktion, nie über die der Bibliothek: nur Pipes (`-protocol_whitelist pipe`, festes Eingabeformat), nie
ein Pfad und nie eine Adresse, leerer Arbeitsordner unter dem Cache, eine Umgebung, die nur enthält, was die
gewählte Hardware-Beschleunigung braucht (feste Liste, sonst leer), feste Grenze für offene Dateien. Für den
Adressraum gilt, was Marco am 15. Dezember 2026 für das Fernsehen entschieden hat (Konzept 31, Abweichung von
K31-S-11): Läufe, die das Bild nur kopieren, behalten die Grenze von 1 GiB; Läufe, die das Bild kodieren, laufen
ohne sie, weil Hardware-Encoder unter ihr nicht starten. Ein Test belegt, dass kein
Lauf für eine Aufnahme über die Startfunktion der Bibliothek geht. Regel 3 gilt weiter: `os/exec` nur in
`transcode`, nur Argumentlisten.

Was davon nur ein gezielter Test klärt, steht in 19.3.

## 12. Daten

Migrationen ab 00109, nur vorwärts, nach Vorlage (Regel 5); jedes Paket mit Migration friert seinen Stand in
`testdata/db/` ein. Abfragen in `server/queries/recordings/`, erzeugter Speicher `store/recordingq`. Die Tabellen
haben **einen** Besitzer: Eine `depguard`-Regel erlaubt den Import von `recordingq` nur dem Paket `recording`
(wie heute jedes Abfragepaket einen Besitzer hat). Der Abgleich mit Metadaten liefert sein Ergebnis an
`recording` (10.1), die Statistik fragt `recording` (16). Keine Abfrage der Aufnahmen berührt `items`,
`media_files` oder `tracks` (Regel 2).

| Tabelle oder Spalte | Inhalt | Löschverhalten |
|---|---|---|
| `recordings` | Kennung nach aussen (die ULID des Aufnahmeschlüssels), Konto, anlegendes Profil, Serienregel, Art (`single`, `instant`, `series`), Herkunft Testbetrieb, Kennung des Speichers, Sender (Verweis und Kopie von Name, Nummer und dem Wert «Nur im Heimnetz» seiner Quelle), Kanal der Programmdaten, Kopie der Sendung, Serien- und Folgenschlüssel, Sendezeit, Fenster, Zustand, Grund, Merker «abgesagt», Hinweis «Sendung nicht mehr gefunden», tatsächlicher Beginn und Ende, Bytes, Dauer, Nähte, fehlende Sendezeit, «ganze Sendung», Probe (ohne Dateinamen), «Datei fehlt», «wird gelöscht» | Konto: mit dem Konto (9.4). Profil: geht an das Hauptprofil über (9.4). Sender und Regel: Verweis wird leer, Kopie bleibt |
| `recording_rules` | Kennung nach aussen (zufällig), Konto, anlegendes Profil, Sender (Verweis und Kopie des Namens), Kanal der Programmdaten, Serientitel, Serienschlüssel, Herkunft Testbetrieb, angelegt am | mit dem Konto; Profil: geht an das Hauptprofil über |
| `recording_meta` | je Aufnahme: Art der Zuordnung (`none`, `auto`, `manual`, `manual_none`), Film oder Serie, Kennungen, Texte je Sprache, Jahr, Genres, Freigaben, Altersfreigabe, Besetzung, Staffel, Folge, Folgentitel | mit der Aufnahme |
| `recording_images` | je Aufnahme und Art der Verweis auf das Bild im Cache | mit der Aufnahme |
| `recording_progress` | je Profil und Aufnahme: Stelle, Dauer, gesehen | mit Profil oder Aufnahme |
| `recording_watch_time` | je Profil und Viertelstunde: gespielte Zeit (höchstens 900 000 ms) | mit dem Profil; nach 400 Tagen |
| `recording_history` | Verlauf für die Statistik (16.2): eine Zeile je Aufnahme, ohne Titel und ohne Profil | mit dem Konto; nach 400 Tagen; **nicht** mit der Aufnahme |
| `recording_deletions` | Löschliste (6.6): Kennung des Speichers und Pfad relativ zum Aufnahmeordner | nach dem Entfernen der Dateien |
| `accounts.recording_key`, `accounts.recording_quota_gb` | Ordnerschlüssel, eigenes Kontingent | |
| `settings` | `recording.root`, `recording.store`, `recording.quota_default_gb` | |
| `live_programmes` | neue Spalten: Staffel, Folge, Folgenkennung, Serienkennung, Kategorien, Jahr | |
| `notifications`, `deliveries` | neue Arten (15), neuer Bezug auf eine Aufnahme; Tabellenumbau nach Vorlage | |

Eindeutig in `recordings`: die Kennung; je Konto, Sender und Sendungsbeginn höchstens eine Zeile in den
Zuständen `planned`, `waiting`, `recording`; für Sofortaufnahmen ohne Sendung je Konto und Sender höchstens eine
Zeile in `waiting` oder `recording` (eigene Bedingung, K32-T-30); je Serienregel und Sendungsbeginn höchstens
eine Zeile (auch Merker «abgesagt», K32-T-32).

Bestehende Daten ändern sich nicht: Alle neuen Spalten sind leer oder haben eine Vorgabe; keine Migration
löscht oder verändert Benutzerdaten.

## 13. Schnittstellen

Vertrag **1.60.0**, rein additiv. Neue Fehlercodes stehen nur an neuen Operationen; an keiner bestehenden
Operation kommt ein neuer Fehler dazu (Verträglichkeit, `docs/dev/VERTRAEGLICHKEIT.md`). Alle JSON-Operationen
laufen über den generierten strict server, Ströme und Bilder als `http.Handler` mit Beschreibung im Vertrag
(Regel 6). Jede Operation bekommt ihren Eintrag im Vertragstest (Regel 7).

Kennungen nach aussen sind nie fortlaufende Zahlen: Aufnahmen tragen ihre ULID, Serienregeln und Sitzungen der
Wiedergabe eine zufällige Kennung. So lässt sich aus einer Kennung nicht auf die Zahl der Aufnahmen anderer
Konten schliessen.

### 13.1 Operationen für Zuschauer

Alle `x-visibility: scoped`, `x-clients: [app, tv]`. Jede verlangt das Fernsehrecht (9.1), auch
`getLiveRecordingStorage`.

| Operation | Methode und Pfad | Zweck |
|---|---|---|
| `listLiveRecordings` | GET `/live/recordings` | Liste nach Ansicht: `upcoming` (geplant, wartend), `running`, `library` (alles mit Endzustand und Daten, dazu «Fehlgeschlagen»); Serien als Gruppen, mit `series=<Schlüssel>` die Folgen einer Serie nach Staffel und Folge; seit Paket 6 in `library` Suche `q` und Filter `media` (V-3, V-4, 13.4); Blättern mit Cursor |
| `getLiveRecording` | GET `/live/recordings/{recordingId}` | Einzelheiten: Zustand, Grund, Sender, Zeiten, fehlende Sekunden, Metadaten, Bilder, Fortschritt, Rechte des Profils (`canEdit`) |
| `createLiveRecording` | POST `/live/recordings` | Einzelaufnahme (`channelId`, `programmeStart`) oder Sofortaufnahme (`channelId`, `instant`, `minutes` nur ohne Sendung); 201 mit der Aufnahme (auch wenn sie auf einen Platz wartet), 200 mit der vorhandenen, 202 ohne Inhalt (9.3) |
| `stopLiveRecording` | POST `/live/recordings/{recordingId}/stop` | geplante absagen, wartende absagen, laufende beenden |
| `deleteLiveRecording` | DELETE `/live/recordings/{recordingId}` | Aufnahme mit Endzustand löschen, samt Datei; eine laufende zuerst beenden (409 `recording_active`) |
| `listLiveRecordingRules` | GET `/live/recordings/rules` | Serienregeln des Kontos, soweit das Profil sie sehen darf (9.3) |
| `createLiveRecordingRule` | POST `/live/recordings/rules` | Serienregel aus einer Sendung (`channelId`, `programmeStart`) |
| `deleteLiveRecordingRule` | DELETE `/live/recordings/rules/{ruleId}` | Regel löschen, geplante Aufnahmen der Regel absagen |
| `getLiveRecordingStorage` | GET `/live/recordings/storage` | belegt, zugewiesen, verfügbar, Lage (`ok`, `near`, `reached`), Zustand des Aufnahmeordners |
| `searchLiveRecordingMatch` | POST `/live/recordings/{recordingId}/match/search` | Suche für die Korrektur |
| `setLiveRecordingMatch` | PUT `/live/recordings/{recordingId}/match` | Zuordnung dieser Aufnahme setzen |
| `clearLiveRecordingMatch` | DELETE `/live/recordings/{recordingId}/match` | Zuordnung entfernen |
| `startLiveRecordingPlayback` | POST `/live/recordings/{recordingId}/play` | Wiedergabe beginnen: Fähigkeiten hinein; Form, Adresse der Playlist, Sitzung, gemerkte Stelle, verfügbare Dauer, «wächst noch» heraus |
| `reportLiveRecordingProgress` | POST `/live/recordings/sessions/{sessionId}/progress` | Stelle und gespielte Zeit melden (11.5) |
| `endLiveRecordingPlayback` | DELETE `/live/recordings/sessions/{sessionId}` | Wiedergabe beenden |
| `getLiveRecordingPlaylist`, `getLiveRecordingInit`, `getLiveRecordingSegment` | GET `/live/recordings/sessions/{sessionId}/…` | Playlist, Kopf und Segmente (`http.Handler`) |
| `getLiveRecordingImage` | GET `/live/recordings/{recordingId}/images/{kind}/{size}` | Poster, Hintergrund, Folgenbild (`http.Handler`) |

Bestehende Schemas bekommen nur freiwillige Felder: `LiveProgramme` und `LiveProgrammeBrief` um das Kennzeichen
einer Aufnahme (Kennung und Zustand) und das einer Serienregel, beide nach 9.3 gefiltert und seit Paket 6 mit
`canEdit` (V-6, 13.4); `Notification.kind` um die neuen Arten (15); `Stats` um den Abschnitt `recordings` (16),
seit Paket 6 mit `running` im Bestand (V-5). Staffel und Folge bekommen die Sendungen des
Programmführers nicht: Der Auftrag verlangt sie dort nicht.

Fehlercodes an den neuen Operationen:

| Code | Wann |
|---|---|
| 403 `recording_not_yours` | Ändern durch ein Profil, das weder angelegt hat noch Hauptprofil ist (9.2) |
| 403 `watch_limit_reached`, 409 `stream_limit_reached` | Wiedergabe, wie bei der Bibliothek (11.1) |
| 409 `programme_changed` | Die genannte Sendung gibt es in den Programmdaten nicht mehr (7.5) |
| 409 `recording_quota_reached` | Sofortaufnahme bei erreichtem Kontingent (8.2) |
| 409 `recording_storage_unavailable` | Sofortaufnahme, Aufnahmeordner nicht `ok` oder Platte unter der Reserve (8.3); jede Bestellung, solange kein Aufnahmeordner festgelegt ist (6.1) |
| 409 `recording_active` | Löschen einer laufenden Aufnahme: erst beenden |
| 409 `sandbox` | Schreiben oder Löschen scheitert an Herkunft oder Marke (17.2) |
| 422 `programme_too_long` | Das Fenster wäre länger als 12 Stunden (7.2) |
| 422 | ungültige Eingaben, etwa eine Dauer zu einer Sendung oder ausserhalb der Liste, erreichte Schutzgrenze (17.1) |
| 404 | alle Fälle aus 9.6 |

Fehlt nur ein Platz beim Anbieter, ist das kein Fehler: Die Sofortaufnahme wird angelegt und wartet (201).

### 13.2 Operationen der Verwaltung

Alle `x-visibility: admin` (Betreiber ist jede Administratorin und jeder Administrator, wie in der übrigen
Fernsehverwaltung und beim Anlegen von Bibliotheken [E]).

| Operation | Methode und Pfad | Zweck |
|---|---|---|
| `getLiveRecordingSettings` | GET `/admin/live/recordings/settings` | Aufnahmeordner mit Zustand, Prüfergebnissen und Warnungen, freier und belegter Platz der Platte, Belegung durch Aufnahmen, unbekannte Dateien, Vorgabe-Kontingent |
| `updateLiveRecordingSettings` | PUT `/admin/live/recordings/settings` | Aufnahmeordner (Wurzel und relativer Pfad) und Vorgabe-Kontingent setzen |
| `listLiveRecordingAccounts` | GET `/admin/live/recordings/accounts` | je Konto: belegt, Kontingent (eigenes oder Vorgabe), Zahl der Aufnahmen und Regeln |
| `setLiveRecordingQuota` | PUT `/admin/live/recordings/accounts/{accountId}/quota` | eigenes Kontingent setzen oder auf die Vorgabe zurückstellen |
| `getLiveRecordingActivity` | GET `/admin/live/recordings/activity` | aktuelle Lage: laufende und wartende Aufnahmen mit Sender, Konto, Beginn, Ende und Zustand, die nächsten geplanten, Probleme; **ohne Titel** (9.2) |
| `getStats` (vorhanden) | GET `/admin/stats` | neuer Abschnitt `recordings` |

Die vorhandene Übersicht des Fernsehens in der Verwaltung bekommt für Empfänge, die eine Aufnahme hält, einen
neuen Wert «Aufnahme». Sie ist eine Operation der Verwaltung ohne `x-clients`; die Regeln der Verträglichkeit
für die Apps gelten für sie nicht, die Web-App wird im selben Release angepasst.

### 13.3 Verträglichkeit mit den Apps

Die Apps in der heutigen Fassung kennen die neuen Operationen nicht und rufen sie nicht auf; für sie ändert
sich nichts. Die neuen Felder sind freiwillig, die neuen Werte in `Notification.kind` sind nach den Regeln der
Verträglichkeit kein Bruch (eine alte App zeigt eine unbekannte Art als allgemeine Meldung). Der Stand der
Operationen mit `x-clients` wird erst nach der Freigabe des Releases eingefroren, wie üblich.

### 13.4 Ergänzungen für die Oberflächen (gebaut mit Paket 6, Schritt A)

**Gebaut** am 20. Dezember 2026 als erster Schritt von Paket 6 (20.2), vor jeder Oberfläche. Das Mockup und
Marcos Entscheide (14.10) verlangen sechs Ergänzungen am Vertrag 1.60.0, dazu das Ziel der Meldungen (L-1). Alle
sind additiv: neue freiwillige Felder und neue freiwillige Parameter; ohne die neuen Parameter antwortet
`listLiveRecordings` wie vorher. Der Vertrag bleibt 1.60.0 (noch nicht veröffentlicht). Die Namen hat der Bau so
festgelegt:

| Nr. | Ergänzung | Gebaut | Grund |
|---|---|---|---|
| V-1 | Profil, das angelegt hat | Feld `createdByProfile` (Name des Profils, höchstens 60 Zeichen) an `LiveRecording` und `LiveRecordingRule`; fehlt, wenn das Profil nicht mehr besteht. Nur der Name eines Profils desselben Kontos, keine Kennung; nie in Operationen der Verwaltung. Nicht `createdBy`: das heisst im Vertrag schon «E-Mail des Kontos» | «Erstellt von …» im Mockup; 9.2 («nennt das Profil, das sie angelegt hat») |
| V-2 | Serie einer Regel | Feld `seriesKey` an `LiveRecordingRule`, derselbe Schlüssel wie `LiveRecording.seriesKey` (32 Hex-Zeichen, je Konto signiert) | Bild der Regel und Weg von der Regel zu ihren Folgen (`listLiveRecordings` mit `series`) |
| V-3 | Filter nach Art | Parameter `media` an `listLiveRecordings` (Schema `LiveRecordingListMedia`), Werte `movie`, `show`, `programme` (`programme` = ohne Treffer, auch nach «Zuordnung entfernt»). Eine Gruppe zählt nach den Metadaten, die ihr Eintrag zeigt (`metadata.media`): nach dem Treffer der Kopf-Folge, der jüngsten Folge, die das Profil sieht (K32-T-55), und hat sie keinen, nach der jüngsten sichtbaren Folge der Gruppe mit Treffer; nach «Zuordnung entfernt» zählt der Eintrag als `programme`, eine verborgene Folge zählt nie. Antwort und Filter widersprechen sich so nie (Korrekturrunde, W-1); `total` zählt nach dem Filter | Filter «Filme», «Serien», «Sendungen» (E-M3) |
| V-4 | Suche | Parameter `q` an `listLiveRecordings`, 2 bis 100 Zeichen nach dem Kürzen der Leerzeichen wie die übrigen `q` des Vertrags. Jedes Wort (ohne Gross- und Kleinschreibung, Zeichenformen vereinheitlicht) muss im Titel oder Folgentitel der Programmdaten oder, mit Treffer, in einem Titel des Treffers in irgendeiner Sprache, im Originaltitel oder im Titel der Folge stehen. `%` und `_` sind gewöhnliche Zeichen. Eine Gruppe ist ein Treffer, wenn eine ihrer sichtbaren Folgen trifft. Mit `q` und `media` zusammen gelten beide | Suchfeld «Aufnahmen suchen» (E-M3); ohne Parameter durchsuchte der Client nur geladene Seiten |
| V-5 | Laufende Aufnahmen im Bestand | Feld `running` (Zahl) an `StatsRecordingsStock`: die laufenden Aufnahmen im eingestellten Speicher, nach denselben Regeln wie der übrige Bestand (16.3) | Kachel «Laufende Aufnahmen» der Statistik (16) |
| V-6 | Recht an den Kennzeichen | Feld `canEdit` an `LiveRecordingMark` und `LiveRecordingRuleMark`, nach derselben Regel wie `LiveRecording.canEdit` und `LiveRecordingRule.canEdit` (9.2): wahr für das anlegende Profil und das Hauptprofil | Die Auswahl im Programmführer (E-M1, 14.3) zeigt «Aufnahme absagen» und «Aufnahme beenden» nur dem, der es darf, ohne die Aufnahme vorher zu laden; von Marco am 20. Dezember 2026 bestätigt |
| L-1 | Ziel der Meldungen | `recording_failed` und `recording_incomplete` führen nach `/tv/recordings` statt `/tv`; die Meldung trägt weiter keine Kennung und keinen Titel (K32-S-08, 15). Die Handy-App lernt die Adresse in Paket 7 | Die Seite der Aufnahmen kommt mit Paket 6 |

**Regeln für `q` und `media`.** Beide gelten nur mit `view=library` und nicht zusammen mit `series`; sonst
antwortet der Server 422 `validation_failed` mit dem Feld `q` bzw. `media` und dem Code `not_allowed`, wie bei
`series` mit falscher Ansicht. `q` zu kurz oder zu lang gibt `too_short` bzw. `too_long`, ein unbekannter Wert von
`media` `invalid_value`. Ohne Fernsehrecht ist die Antwort zuerst 404 (9.6). Der Cursor trägt nur die Stelle in
der Ansicht, nicht `q` oder `media`; er gilt mit denselben Filtern wie die Seite, die ihn lieferte. Ein Cursor aus
der Liste ohne Filter führt mit Filter ab derselben Stelle weiter, ohne Doppelte und ohne Verborgenes. Das
Zugriffslog des Servers ersetzt den Wert von `q` für `GET /live/recordings` durch `[redacted]`, weil der Suchtext
verrät, was ein Konto aufgenommen hat; die übrigen Parameter und die anderen Suchen des Vertrags stehen dort wie
bisher.

**Sichtbarkeit.** Suche und Filter laufen **innerhalb** der Menge, die die Liste ohne sie zeigt: Die Abfrage
`ListVisibleLibraryRecordings` liest nur Aufnahmen des eigenen Kontos (9.2), nach der Altersregel (9.3) und
ausser Haus ohne Sender von Quellen «Nur im Heimnetz» (9.5), und davon nur Kennung, Titel und Art des Treffers
(keine Beschreibung, keine Übersichtstexte); nur diese werden im Dienst gruppiert, verglichen und gezählt. Die
Zeilen einer Seite liest danach `ListVisibleLibraryRecordingsByID` unter denselben Regeln. Eine verborgene Aufnahme erreicht den Vergleich nie, also hängen weder Treffer noch `total` noch die
Antwortzeit von ihr ab. Kein Text der Anfrage geht in SQL. Der Wächter `TestRecordingQueriesCarryTheRules` führt
beide neuen Abfragen unter den Abfragen mit Regeln.

Nicht vorgesehen: Bilder an den Treffern der Korrektur (`LiveRecordingMatchHit` bleibt ohne Bild, 14.6), ein Bild
aus dem Video (E-M8), das Löschen einer ganzen Serie (E-M6), eine Suche ausserhalb von `view=library` und
Aufnahmen in der globalen Suche (21.3).

## 14. Oberflächen

### 14.1 Grundlage

Verbindliche visuelle Grundlage ist das freigegebene Mockup `SlouchCat_DVR_Mockup.html` [M]. Es liegt seit dem
20. Dezember 2026 in der Fassung V3 vor (`SlouchCat_DVR_Mockups_V3.html`, 3 369 217 Bytes, SHA-256
`2f8b31875d436419872ceb539dfdc80e49e83123f232ecdb3dc5387733487cf1`). Die Datei enthält echte Cover, Standbilder
und Senderlogos. Sie liegt darum nur lokal unter `~/.local/share/slouchcat-design/mockups/32-aufnahmen/`; im
Arbeitsbaum zeigt der Link `docs/planning/mockups/32-aufnahmen/SlouchCat_DVR_Mockup.html` darauf, und Git lässt
ihn aus (`docs/planning/mockups/32-aufnahmen/NOTIZEN.md`). Anordnung, Abstände, Tasten und Aussehen folgen dem
Mockup; wo es dem Text hier widerspricht, gilt das Mockup, ausser es verlangte eine Funktion, die der Auftrag
ausschliesst. Ebenso wenig gilt es, wo es eine harte Regel des Projekts bräche (CLAUDE.md, vor allem die Regeln
2, 3, 4, 9, 11 und 12), und wo es nur vereinfacht (Beispieldaten, wenige der sieben Zustände, Textfeld statt
Ordnerwahl); dort gelten Auftrag, Konzept und Vertrag. Wo das Mockup eine Frage offen liess oder dem Auftrag oder
dem Bestand widersprach, hat Marco am 20. Dezember 2026 entschieden (E-M1 bis E-M8, 14.10). Die Unterabschnitte
nennen die Herkunft jeder Festlegung zur Bedienung: [Mockup], [E-M1] bis [E-M8] oder [A] für einen Vorschlag, der
aus dem Stil des Mockups abgeleitet ist. Aus dem Mockup werden keine Beispielbilder und keine fremden Bildadressen
ins Produkt übernommen [M].

Es gelten die Regeln des Designsystems: Farben nur aus Tokens, Texte nur aus `web/src/locales` (neu in `de`,
`en` und, wo nötig, `de-DE`; für Android als erzeugte Ressourcen, neuer Namensraum in
`android/strings-namespaces.txt`), dieselben Bausteine aus `web/src/ui` für Zuschauer und Verwaltung, je neuer
Seite ein Playwright-Tastaturtest und je Seite der Apps ein Oberflächentest (Regeln 8 und 9). Das Mockup nutzt
eigene Farben, die Schrift Inter und Rahmen mit rund 1,3:1 gegen die Fläche; im Produkt gelten die Tokens und
Marcos Gestaltungsregeln vom 16. November 2026 (Aufklappbares beginnt zu und zeigt im Kopf eine Zusammenfassung,
Rahmen mindestens 3:1, gedämpfter Text mindestens 8:1, Bilder in der Zuschauer-App ohne Rahmen, Anlegen und
Bearbeiten im selben Formular). Gebaut wird mit den Design-Agents des Projekts; die Skills von aussen (UI UX Pro
Max, ui-consistency) sind Ratgeber, Mockup und Designsystem gehen vor. Wer baut, prüft nicht selbst.

Gemeinsam für alle drei Clients: dieselben Wörter und dieselbe Reihenfolge der Blöcke, verschiedene Eingabe. Alle
Entscheide über Rechte, Alter und Sichtbarkeit fallen im Server (Regel 12); ob eine Aktion erscheint, sagt
`canEdit`.

### 14.2 Web-App: Seite «Fernsehen» und Navigation

Heute ist `/tv` einspaltig (`LiveTvPage.tsx`, `ChannelList.tsx`). Neu [M 6.1]:

- **Navigation** [Mockup]: ein eigener Eintrag «Aufnahmen» in der Seitenleiste direkt nach «Fernsehen», mit dem
  Ziel `/tv/recordings` und dem Pfad «Fernsehen › Aufnahmen» im Kopf der Seite. «Fernsehen» steht heute in der
  Gruppe «Meine Medien» vor «Radio» (ohne «Radio» am Ende der Gruppe), nur solange der Server dem Profil das
  Fernsehen erlaubt (`AppLayout.tsx`, `SessionInfo.liveTv`); «Aufnahmen» folgt dort direkt, also vor «Radio». Heute
  gilt «Fernsehen» für jeden Pfad unter `/tv/` als aktuelle Seite; auf `/tv/recordings` ist nur «Aufnahmen» als
  aktuell markiert [A]. Das ist Navigation, kein Einbau in die Bibliotheken (DVR-009). Den Eintrag gibt es nur mit
  Fernsehrecht und festgelegtem Aufnahmeordner (18, DVR-015). Ein Profil ohne Fernsehrecht sieht weder «Fernsehen»
  noch «Aufnahmen» (Bestand, 9.1); das Mockup zeigt für ein solches Profil beide Einträge und einen Hinweis, das
  gilt nicht.
- **Breite Bildschirme** [Mockup]: links die Senderliste, unverändert in allen Funktionen (Nummer, Logo, Name,
  Jetzt und Danach, Fortschritt, Favoriten, Gruppenfilter, Tastatur). Rechts, im heute freien Raum, der
  **Aufnahmebereich** unter der Überschrift «Aufnahmen» mit «Alle Aufnahmen», in dieser Reihenfolge:
  1. Speicher des Kontos: Balken, «belegt / zugewiesen GB», frei, der Vermerk «Alle Profile» (8.4).
  2. «Läuft gerade» mit der Zahl im Kopf: je laufender Aufnahme eine Karte mit Hintergrundbild, Sender, Titel,
     «n von m Min.», Grösse, Fortschritt, «Von Beginn ansehen» und, mit `canEdit`, «Beenden».
  3. «Geplant» mit «Alle»: die nächsten zwei Aufnahmen als Zeilen (Tag, Beginn, Senderlogo, Titel, «Sender ·
     Einzelaufnahme» oder «Serienaufnahme», Menü «…»). Wartende stehen zuerst, mit dem Etikett «Wartend» (7.1) und dem
     Wartegrund in einem Satz [A].
  4. «Serienaufnahmen» mit Zahl und «Alle»: höchstens zwei Regeln als Zeilen [A]. Der Auftrag verlangt den Block
     (6.1); das Mockup zeigt ihn nicht.
  5. «Zuletzt aufgenommen» mit «Alle»: drei Karten wie in 14.4.

  Leer zeigt jeder Block einen Satz («Keine laufenden Aufnahmen», «Keine geplanten Aufnahmen» [Mockup]).
- **Senderzeile** [E-M4]: Nach dem Stern steht je Zeile ein Knopf «Aufnehmen». Das Mockup zeigt ihn vor dem Stern;
  Marco hat die Reihenfolge getauscht. Die Pfeiltaste nach rechts erreicht wie heute den Stern, ein zweiter Druck
  den Knopf «Aufnehmen»; die Tabulatorfolge der Liste wird nicht länger. Der Knopf öffnet den Dialog «Sendung
  aufnehmen» (14.5). Nimmt das Konto den Sender gerade auf und darf das Profil die Aufnahme sehen, sagt der Knopf
  das mit Wort und Zeichen, nicht nur mit Farbe, und bietet mit `canEdit` «Aufnahme beenden» an, sonst «Aufnahme
  öffnen» [A].
- **Die Senderliste wird nicht schlechter bedienbar** [M]: Die vorhandenen Tests der Senderliste (Tastatur,
  Fokus, Filter, Favoriten) bleiben unverändert grün, und ein Test belegt, dass die Tabulatorfolge der Liste
  nicht durch den Aufnahmebereich führt. Der Aufnahmebereich steht im Dokument nach der Liste (`<aside>`) [A].
- **Schmale Bildschirme** [Mockup]: dieselben Inhalte untereinander, erst die Senderliste, dann der
  Aufnahmebereich; einen Umschalter gibt es nicht. Ein Sprunglink «Zu den Aufnahmen» vor der Liste erspart den
  Weg durch alle Sender [A].
- Ist der Aufnahmeordner nicht festgelegt, gibt es weder den Bereich noch den Eintrag «Aufnahmen» noch
  Aufnahme-Knöpfe in Senderzeile, Programmführer und Live-Player, und die Seite bleibt, wie sie ist (18). Auch der
  Programmführer bleibt dann in allen Clients genau, wie er ist: keine Kennzeichen, keine Auswahl, Enter schaut
  direkt wie heute [E-M9].

### 14.3 Programmführer

[M 6.2] Der vorhandene Programmführer bleibt (Raster, Zeitachse, Navigation, Tasten). Das einfache Raster des
Mockups mit vier Zeitspalten ist Beispiel, nicht Vorlage; der Auftrag verlangt keinen neuen Programmführer.

- **Klick und Enter auf eine Sendung** [E-M1] öffnen, sobald es Aufnahmen gibt (Aufnahmeordner festgelegt), eine
  kleine Auswahl an der Zelle. «Schauen» steht zuoberst und ist vorgewählt; Enter bestätigt es. Darunter stehen
  die zutreffenden Aufnahme-Aktionen: «Aufnehmen» (öffnet den Dialog aus 14.5 mit der Wahl «Nur diese Sendung»
  oder «Serie aufnehmen»); bei einer geplanten, wartenden oder laufenden Aufnahme stattdessen «Aufnahme öffnen»
  und, mit `canEdit` (am Kennzeichen über V-6, 13.4), «Aufnahme absagen» bzw. «Aufnahme beenden»; bei einer
  Sendung einer Serienregel zusätzlich «Serienregel öffnen». Escape schliesst die Auswahl ohne Wirkung, der Fokus
  kehrt zur Zelle zurück. Schauen kostet damit einen Druck mehr als heute. Die Leertaste, die heute wie Enter
  sofort schaut, öffnet ebenfalls die Auswahl [A].
- **Ohne Aufnahmeordner** [E-M9] bleibt der Programmführer in allen Clients, wie er ist: keine Auswahl, auch keine
  mit «Schauen» allein; Enter und Leertaste schauen direkt wie heute, `r` hat keine Wirkung, es gibt keine
  Kennzeichen, keine Legende und keinen Knopf «Aufnahmen».
- **Taste `r`** öffnet an der markierten Sendung direkt den Dialog «Aufnahme programmieren» [A]. Die Taste ist
  frei: Das Raster des Programmführers belegt heute Pfeile, Bildtasten, Pos1, Ende, Ziffern, Enter und Leertaste;
  Escape, Rücktaste, `g` und die Taste `Guide` schliessen den Führer, an seinem eigenen Rahmen
  (`ProgrammeGuide.tsx`) und zusätzlich auf den Seiten, die ihn zeigen (`LiveTvPage.tsx`,
  `LiveTvChannelPage.tsx`); das Vollbild belegt die Tasten aus `livetv/keys.ts`, die App `/` und Strg/Cmd+K
  (`AppLayout.tsx`). Keine davon ist `r`.
- **Kennzeichen** [Mockup, Auftrag 6.2]: Zellen tragen im Stil des Mockups eine Akzentkante, einen Punkt und ein
  Wort: «Geplant» (auch für wartende), «Läuft» oder «Serie». Das Mockup zeigt nur ein Kennzeichen für geplant und
  laufend; der Auftrag verlangt auch Serien erkennbar. Kein Kennzeichen wirkt allein über Farbe. Der Server liefert
  die Kennzeichen nur für Aufnahmen und Regeln, die das Profil sehen darf (9.3).
- Über dem Raster eine Legende der Kennzeichen und der Satz «Sendung wählen, um zu schauen oder aufzunehmen.»; im
  Kopf ein Knopf «Aufnahmen», der zum Reiter «Geplant» führt [Mockup].

### 14.4 Aufnahmen

[M 6.3] Unter **Fernsehen › Aufnahmen** (`/tv/recordings`), und nur dort (DVR-009). Erreichbar über den
Eintrag der Navigation, über «Alle Aufnahmen» im Aufnahmebereich und über den Knopf im Programmführer.

- **Kopf** [Mockup]: Titel «Aufnahmen», darunter «Alle Aufnahmen deines Kontos», Knopf «Programmführer», der
  Speicherbalken.
- **Reiter** [Mockup]: «Fertig», «Läuft gerade», «Geplant», «Serienregeln», je mit Zahl (aus `total` der Ansicht
  bzw. der Länge der Regelliste). Der gewählte Reiter steht in der Adresse [A].
- **Fertig**: alle Aufnahmen mit Endzustand als Karten im Raster; Filme und einzelne Sendungen je eine Karte,
  Serien eine Karte je Serie mit «n Folgen». Darüber die Filter «Alle», «Filme», «Serien», «Sendungen»
  («Sendungen» sind alle ohne Treffer) und das Suchfeld «Aufnahmen suchen» [E-M3]. Filter «Dokumentation» und
  «Sport» gibt es nicht. Filter und Suche brauchen V-3 und V-4 (13.4).
- **Karte**: Bild, Titel, darunter Sender und Aufnahmezeit (DVR-009). Das Etikett an der Karte nennt den Zustand
  mit dem Wort aus 7.1; der Reiter darf «Fertig» heissen, die Karte nicht. Bei «Unvollständig», «Abgebrochen» und
  «Fehlgeschlagen» steht der Grund in einem Satz dabei, bei den Hinweisen «Datei fehlt», «Sendung nicht mehr in
  den Programmdaten» und «läuft nicht auf diesem Server» ebenso [A]. Der Fortschritt des Profils steht als Balken
  unten auf dem Bild.
- **Ersatzkarte** [E-M8]: Fehlt ein Bild, zeigt die Karte Senderlogo, eine Oberzeile (Untertitel der
  Programmdaten, sonst der Sendername), Titel, Datum und Dauer, im Stil der Sportkarte des Mockups, ohne Foto
  (vorhandener Baustein `PosterFallback` als Ausgang). Ein Bild aus dem Video gibt es nicht (Regel 3 bleibt).
- **Läuft gerade**: dieselben Karten wie im Aufnahmebereich. **Geplant**: dieselben Zeilen wie im Aufnahmebereich,
  wartende zuerst. Das Menü «…» öffnet «Geplante Aufnahme» [Mockup] mit Titel, Sender, Tag, Zeit, Art und
  «Erstellt von», dazu «Aufnahme öffnen» und, mit `canEdit`, «Planung entfernen» (ohne weitere Rückfrage; die
  Meldung «Planung entfernt» folgt). Ohne Recht steht der Satz «Nur der Ersteller und das Hauptprofil dürfen die
  Planung ändern.» (9.2). Eine abgesagte Folge einer Serienregel wird nicht neu geplant (7.1); der Dialog sagt es
  [A].
- **Serienregeln**: je Regel eine Zeile mit Bild der Serie (über V-2, sonst Senderlogo), Titel, «Sender · Jede
  Folge einmal · Nur dieser Sender», nächste geplante Folge, Zahl der vorhandenen Folgen, «Erstellt von» und dem
  Zustand der Regel («Aktiv», «Ruht», «Sender fehlt», «Grenze erreicht»); mit `canEdit` «Serienregel löschen» mit
  Rückfrage. Die Rückfrage sagt, dass geplante Folgen wegfallen und laufende und vorhandene bleiben.
- **Einzelheiten** [Mockup]: Zurück «Aufnahmen»; Bild mit den Etiketten Art und Zustand, Titel, die Zeile «Jahr ·
  Sender · Dauer · Grösse · Originalqualität», Beschreibung; «Abspielen» und, mit `canEdit`, «Zuordnung
  korrigieren» und «Löschen». Eine Altersfreigabe steht im Kopf nicht, wie in den Einzelheiten der Bibliothek
  [E-M10]; das Mockup zeigt sie, Marco hat sie weggelassen. Über die Sichtbarkeit entscheidet allein der Server
  (9.3, Regel 12). Darunter «Aufnahmeinformationen»: Datum, Sender, Speicher, «Vorlauf /
  Nachlauf 5 / 5 Min.» (7.2), Metadaten («Zugeordnet» oder «Programmdaten»), Aufnahme- und Sendezeit, fehlende
  Sekunden und Nähte, falls es sie gibt [A], und «Erstellt von <Profil> · Datum». Eine Zeile «Vorschaubild» gibt
  es nicht (E-M8).
- **Serie**: Kopf wie Einzelheiten, ohne «Löschen» und ohne «Zuordnung korrigieren»; darunter Staffeln mit
  Folgenzeilen (Folgenbild oder Ersatz, «E01 · Folgentitel», Sender, Dauer, Datum, Zustand, Abspielen). Löschen,
  Korrigieren und Beenden stehen im Menü der einzelnen Folge [E-M6]; eine ganze Serie lässt sich nicht auf einmal
  löschen oder zuordnen.
- **Rückfragen** [Mockup]: «Aufnahme löschen?» nennt Titel und frei werdende Grösse und sagt, dass die Aufnahme für
  das ganze Konto gelöscht wird und die Statistik erhalten bleibt. «Aufnahme beenden?» sagt: «Was bisher
  aufgezeichnet ist, bleibt als ‹Abgebrochen› abspielbar.» Das Mockup nennt den Zustand «unvollständig»; nach 7.1
  ist er «Abgebrochen».
- **Speicher**: Balken und Zahlen (8.4), mit den Hinweisen ab 90 % und bei erreichtem Kontingent; ist der
  Aufnahmeordner nicht verfügbar, steht das statt des Balkens.

Bilder sind die echten Bilder aus dem Abgleich über die Bildroute der Aufnahmen. Aktionen (abspielen, absagen,
beenden, löschen, Metadaten korrigieren) erscheinen nur, wenn das Profil sie darf (`canEdit` aus dem Server).

### 14.5 Aufnehmen und Player

**Dialog «Aufnehmen»** [Mockup]. Ein Dialog für alle Wege (Senderzeile, Programmführer, Live-Player): Titel
«Aufnahme programmieren» für eine künftige Sendung, «Sendung aufnehmen» für die laufende. Er zeigt Senderlogo,
Titel, Sender und Zeit bzw. «Ab sofort bis 5 Min. nach Sendungsende», aber kein Poster: Sendungen haben vor dem
Abgleich keine Bilder (10.4). Darunter die Wahlkarten «Nur diese Sendung» (mit «5 Min. Vorlauf und Nachlauf»
bzw. «Aufnahme startet sofort») und «Serie aufnehmen» («Jede Folge einmal · nur <Sender>»), der Satz
«Originalqualität · gemeinsames Kontingent des Kontos» und der Knopf «Programmieren» bzw. «Aufnehmen». Ohne
Programmdaten wählt der Dialog statt der Sendung die Dauer: 30, 60, 90, 120 oder 180 Minuten (7.5) [A].

**Bei erreichtem Kontingent** [E-M5]: Beim Planen («Aufnahme programmieren») warnt der Dialog oben
(«Kontingent erreicht: Die Aufnahme beginnt erst, wenn Platz frei ist.»), der Knopf bleibt. Planen ist erlaubt
(8.2).

Für die Sofortaufnahme («Sendung aufnehmen») gilt das nicht: Der Server lehnt sie bei erreichtem Kontingent ab
(409 `recording_quota_reached`, 8.2, K32-T-29), und die Oberfläche zeigt die Ablehnung als Meldung [E-M5]. Die
Warnung oben sagt dort, dass im Moment nicht aufgenommen werden kann, solange das Kontingent erreicht ist; der
Knopf «Aufnehmen» bleibt, weil der Server entscheidet und die Anzeige nicht den neuesten Stand haben muss
(Regel 12; die Belegung selbst kennt der Server bei laufenden Aufnahmen bis zu 10 s alt, 19.2) [A].

**«Serie aufnehmen» an einer laufenden Sendung** [E-M11]: Im Dialog «Sendung aufnehmen» nimmt die Wahlkarte «Serie
aufnehmen» die Serie und die laufende Folge ab sofort auf. Vertrag und Server bleiben gleich; der Client ruft
zweimal auf: zuerst `createLiveRecordingRule` mit der laufenden Sendung, danach `createLiveRecording` als
Sofortaufnahme (`instant: true`, ohne `programmeStart`). Die Regel allein nähme die laufende Folge nicht auf, weil
sie nur Sendungen plant, die noch nicht begonnen haben (K32-T-32). Lehnt der Server den zweiten Aufruf ab (409
`recording_quota_reached` oder ein anderer Fehler der Sofortaufnahme, K32-T-29), steht die Regel trotzdem, und die
Oberfläche meldet den halben Erfolg: «Serienregel angelegt, aber die laufende Folge wird nicht aufgenommen: …» mit
dem Grund. Bei erreichtem Kontingent ist das der Fall: Die Regel prüft das Kontingent nicht, die Sofortaufnahme
schon (K32-T-29, K32-T-38). Die mitten in der Sendung begonnene Folge ist nicht die ganze Sendung (7.1) und zählt
darum nicht als vorhanden (K32-T-35); die Regel nimmt eine spätere Ausstrahlung derselben Folge nochmals auf. Die
Wahlkarte sagt beides. Das gilt in Web, Handy und TV, denn der Dialog ist überall derselbe. Scheitert schon der
erste Aufruf, unterbleibt der zweite, und die Meldung nennt den Fehler der Regel [A].

**Live-Player** [M 6.4]: Der Live-Player (`LiveFrame.tsx`) bekommt in seiner Knopfreihe den Knopf «Aufnehmen»
[Mockup]; er öffnet den Dialog. Solange der Sender für das Konto aufgenommen wird und das Profil diese Aufnahme
sehen darf (9.3), steht oben im Rahmen neben «LIVE · Sender» das Etikett «● Aufnahme» mit Text für
Bildschirmleser, und der Knopf heisst «Aufnahme beenden» (mit `canEdit`, Rückfrage) [A].

**Wiedergabe**: Fertige und laufende Aufnahmen spielt der vorhandene Player der Bibliothek (`PlayerChrome`,
`SeekBar`, Tonspur- und Untertitelwahl) über eine eigene Route; neu ist nur seine Quelle (11). Bei einer
laufenden Aufnahme zeigt die Zeitleiste den aufgezeichneten Bereich und wächst; oben steht «Laufende Aufnahme»,
darunter der Satz, dass Spulen bis zum bisher aufgezeichneten Ende geht und kein Empfangsplatz belegt wird
[Mockup]. Zurück führt dorthin, woher die Wiedergabe kam.

### 14.6 Metadaten korrigieren

[M 6.5] Ein Dialog im vorhandenen Stil (`FormDialog`, Suche aus `MatchSearch`) mit dem Titel «Metadaten
korrigieren»; der Knopf dazu heisst «Zuordnung korrigieren» [Mockup]. Oben steht, was zugeordnet ist [A];
darunter das Suchfeld, mit dem Titel vorbelegt, und die Treffer als Wahlkarten mit Titel, Jahr und Art. Die
Treffer haben im Vertrag keine Bilder (`LiveRecordingMatchHit`); die Karten zeigen keine Poster. Die Wahl
«Programmdaten behalten» entfernt eine bestehende Zuordnung. Ohne Treffer sagt ein Satz, dass die Aufnahme mit
den Programmdaten bleibt. Die Korrektur gilt je Aufnahme, bei Serien je Folge (E-M6).

### 14.7 Verwaltung

[M 6.6] In der Fernsehverwaltung (`/admin/tv`) ein neuer Reiter «Aufnahmen» aus vorhandenen Bausteinen, in der
Anordnung des Mockups:

- **Aufnahmespeicher**: der Aufnahmeordner als Anzeige des Pfads mit dem Knopf «Ordner wählen»
  (`PathBrowserButton`: Wurzel und relativer Pfad, Regel 4). Das Textfeld des Mockups gilt nicht, weil der Vertrag
  einen Ordner nur relativ zu einer registrierten Wurzel annimmt. Dazu der Satz, dass für jedes Konto ein
  Unterordner entsteht, der Zustand, die Prüfergebnisse und Warnungen im Klartext, und das Feld
  «Vorgabe-Kontingent je Konto (GB)» mit dem Satz «Laufende Aufnahmen dürfen das Kontingent überschreiten; neue
  beginnen erst, wenn Platz frei ist.» (8.2). Die Vorgabe ab Werk bleibt 50 GB (O-11); die 100 GB im Mockup sind
  ein Beispiel.
- **Physischer Speicher**: belegt durch Aufnahmen, Grösse und freier Platz des Dateisystems, laufende Aufnahmen,
  Zustand des Ordners, unbekannte Dateien.
- **Kontingente**: Tabelle der Konten (E-Mail-Adresse, belegt, eigenes Kontingent als Eingabe, leer heisst
  Vorgabe, Auslastung mit Balken); ein Knopf speichert die geänderten Zeilen (je Konto `setLiveRecordingQuota`),
  Fehler stehen an der Zeile [A].
- **Aktuelle Lage** [A]: laufende und wartende Aufnahmen mit Sender, Zeit, Zustand und Konto, die nächsten
  geplanten, Probleme. Keine Titel, keine Aktionen an fremden Aufnahmen (9.2). Das Mockup zeigt den Block nicht;
  der Auftrag (6.6) verlangt ihn. Laufende stehen offen, «Geplant» und «Probleme» beginnen zugeklappt mit der Zahl
  im Kopf.
- Ein Knopf «Statistiken» führt zum Reiter «Aufnahmen» der Statistik [Mockup].

Der Dialog «Konto löschen» der Benutzerverwaltung nennt Zahl und Grösse der Aufnahmen, die mit gelöscht werden.
Die Nutzungszahlen stehen in der vorhandenen Statistik (16), nicht hier.

### 14.8 Android-Handy-App

[M DVR-017] Alle Funktionen aus der Liste des Auftrags, für Berührung gebaut, aus den vorhandenen Bausteinen
(`core:design`, `MediaCard`, `SlouchcatSheet`), mit denselben Wörtern und derselben Reihenfolge wie im Web.

- **«Fernsehen» öffnet ohne Live-Bild** [E-M2]: die Senderliste (☆, dann ●, wie E-M4) und darunter der
  Aufnahmebereich mit denselben Blöcken wie im Web. Live startet erst, wenn ein Sender gewählt wird; das Öffnen
  belegt keinen Empfangsplatz. **Damit ändert sich ein bestehendes Verhalten der App:** Heute startet «Fernsehen»
  sofort den zuletzt gesehenen Sender (`livetv/LiveTvScreen.kt`, `LiveTvViewModel`). Der zuletzt gesehene Sender
  bleibt gemerkt wie heute; die Liste öffnet mit diesem Sender in Sicht und dem Vermerk «Zuletzt gesehen», ein
  Antippen startet ihn [A]. Über der Senderliste steht eine Kurzzeile mit der laufenden und der nächsten
  geplanten Aufnahme; sie führt zum Aufnahmebereich unter der Liste, der dort bleibt [E-M13].
- **Live-Bild nach der Senderwahl** [E-M14]: wie heute über der Liste; die Leiste des Fernsehens bleibt. Einen
  eigenen Bildschirm für das Live-Bild gibt es nicht.
- **Leiste des Fernsehens** [E-M2]: unten «Fernsehen», «Programm», «Aufnahmen». Innerhalb des Fernsehens ersetzt
  sie die Unterleiste der App («Start», «Suche», «Downloads», «Wünsche», «Mehr»; `shell/AppShell.kt`,
  `shell/Registry.kt`); die Hauptziele der App sind von dort nur über Zurück erreichbar, und Zurück führt aus dem
  Fernsehen dorthin, woher es geöffnet wurde [A]. Ab 700 dp, wo die App statt der Unterleiste eine Seitenspalte
  zeigt, steht die Leiste des Fernsehens als Seitenspalte; dieselbe Regel wie schmal: Sie ersetzt die Navigation
  der App, zurück zur App über Zurück [E-M12]. Den Eintrag «Statistik» des Mockups gibt es nicht (E-M7).
- **Aufnahmen**: Reiter, Filter, Suche, Karten, Einzelheiten und Serie wie im Web (14.4).
- **Aktionen** als Blatt von unten (`SlouchcatSheet`) statt der mittigen Dialoge des Mockups, mit denselben
  Inhalten, auch «Serie aufnehmen» an einer laufenden Sendung (E-M11, 14.5) [A]. Die Korrektur der Metadaten ist
  ein Blatt in voller Höhe mit dem Suchfeld oben [A].
- **Programmführer** [E-M1]: Antippen öffnet wie heute die Tafel der Sendung; sie bekommt neben «Diesen Sender
  schauen» (heute `liveTv.watchChannel`, `livetv/LiveTvGuideScreen.kt`) die Aufnahme-Aktionen aus 14.3. Die
  Kennzeichen wie im Web.
- **Keine Freigabe** im Kopf der Einzelheiten, wie im Web [E-M10].
- **Live-Player**: Knopf «Aufnehmen» und Indikator wie im Web; Wiedergabe über Media3 (HLS).
- Meldungen zu Aufnahmen öffnen die Aufnahme. Speicheranzeige wie im Web.
- **Keine Statistik und keine Verwaltung** in der App [E-M7].

### 14.9 Android-TV-App

[M DVR-017] Dieselben Funktionen, für die Fernbedienung gebaut. Inhalt, Reihenfolge und Wörter folgen dem Mockup;
Rahmen, Fokusführung und Menüs kommen aus der vorhandenen TV-Shell (Leiste aus `shell/Registry.kt`,
`TvSideMenu`, `TvDialog`) [A]. Das Mockup zeigt im Fernseher-Rahmen das Bild der Web-App mit mittigen Dialogen
und einer geometrischen Pfeilführung; die gelten nicht.

- **«Fernsehen» öffnet ohne Live-Bild, in zwei Seiten** [E-M2, E-M17]: Die Fernsehseite mit der Senderliste links
  und dem Aufnahmebereich rechts wie im Mockup steht im Rahmen der TV-Shell mit ihrer Leiste; das Live-Bild ist
  eine eigene Seite ohne Leiste. Live startet erst mit OK auf einem Sender; das Öffnen belegt keinen
  Empfangsplatz. **Damit ändert sich ein bestehendes Verhalten der App:** Heute ist «Fernsehen» eine einzige Seite
  ohne Leiste, die sofort den zuletzt gesehenen Sender spielt. Zurück vom Live-Bild führt auf die Fernsehseite;
  Zurück von der Fernsehseite führt zu Start wie auf jeder Seite der Leiste, unverändert [E-M18]. Der zuletzt
  gesehene Sender bleibt gemerkt; beim Öffnen liegt der Fokus auf seiner Zeile, ein OK startet ihn; die
  Zifferntasten springen wie heute [A].
- **Senderzeile** [E-M4, E-M16]: «Rechts» geht in die Zeile: zum Stern, dann zu «Aufnehmen». Vom letzten Knopf
  der Zeile führt «Rechts» in den Aufnahmebereich, «Links» von dort zurück zur zuletzt gewählten Zeile. Heute
  öffnet «Rechts» auf einer Senderzeile den Programmführer an dieser Zeile; das entfällt auf der Fernsehseite.
  Den Programmführer erreicht man dort über die Taste `Guide` der Fernbedienung und den Knopf «Programmführer» im
  Kopf der Seite, und wie heute aus dem Live-Bild. Menütaste und langes OK öffnen an der Senderzeile ein Menü mit
  «Schauen», «Favorit», «Aufnehmen» und «Programmführer»; das lange OK schaltet den Stern nicht mehr direkt, der
  Stern ist als Knopf der Zeile mit «Rechts» erreichbar (E-M21, gewählte Ansicht der Ergänzung).
- **Live-Bild** [E-M20]: OK öffnet wie heute die Senderliste über dem Bild; in ihrem Kopf steht neben «Tonspur»
  der Knopf «Aufnehmen» (OK, Hoch, OK). Die Aufnahmetaste der Fernbedienung nimmt weiter direkt auf, wo es sie
  gibt. Das Tastenmodell des Live-Bilds aus Konzept 31 (11.5) bleibt, die Einblendung nimmt weiter keinen Fokus.
  Darum öffnet «Rechts» in der Senderliste über dem Bild weiter den Programmführer an der Zeile; E-M16 gilt für
  die Senderzeile der Fernsehseite [A].
- **Eigener Eintrag «Aufnahmen»** in der Leiste direkt nach «Fernsehen» [Mockup]. Die Seite zeigt Reihen in der
  Reihenfolge des Aufnahmebereichs: «Läuft gerade», «Geplant», «Serienregeln», «Fertig» [E-M15], mit den
  vorhandenen Karten (`MediaCard` aus `browse/TvMedia.kt`). Reiter gibt es auf dem Fernseher nicht; die Filter
  «Alle», «Filme», «Serien», «Sendungen» stehen an der Reihe «Fertig». Ein Suchfeld gibt es auf dem Fernseher
  nicht; E-M3 gilt dort ohne Suche, die Suche (V-4) gibt es in Web und Handy [E-M22]. Zurück führt von dieser
  Seite zu Start wie auf jeder Seite der Leiste, von einer Folge oder Serie eine Ebene hinaus [A].
- **Aktionen an Folge, Karte und Zeile** [E-M21]: Die Menütaste oder ein langes OK öffnet an Karten und Zeilen ein
  Seitenmenü (`TvSideMenu`) mit den Aktionen aus 14.4; dieselben Aktionen stehen als Knöpfe auf der Seite der
  Folge, sodass jede ohne Geste erreichbar ist. Ein sichtbarer Hinweis nennt das Menü.
- **Einzelheiten** ohne Freigabe im Kopf, wie im Web [E-M10].
- **Programmführer** [E-M1, E-M9, E-M19]: Mit Aufnahmeordner öffnet OK die Auswahl aus 14.3 als Seitenmenü,
  «Schauen» vorgewählt; ohne Aufnahmeordner schaut OK direkt wie heute. Über dem Raster steht der Knopf
  «Aufnahmen»; Hoch aus der ersten Zeile erreicht ihn (heute ist im Programmführer nur das Raster fokussierbar).
  Die Aufnahmetaste der Fernbedienung öffnet direkt den Aufnahmedialog [A].
- **Korrektur der Metadaten** auf eigener Seite mit der vorhandenen Texteingabe der Suche (Bildschirmtastatur,
  Sprache, Hardware-Tastatur).
- **Keine Statistik und keine Verwaltung** in der App [E-M7]. Serverkonfiguration (Ordner, Kontingente) gibt es
  nur in der Web-Verwaltung [M].

### 14.10 Mockup V3: was gilt und was abweicht

**Marcos Entscheide vom 20. Dezember 2026.** Die Rückfragen stammen aus dem Abgleich des Mockups mit diesem
Konzept und dem gebauten Vertrag.

| Nr. | Frage | Antwort | Folge |
|---|---|---|---|
| E-M1 | Was tun Klick und Enter auf eine Sendung im Programmführer? (Mockup: Aufnahmedialog; Bestand: Sender schauen) | Eine kleine Auswahl, «Schauen» zuoberst und vorgewählt, darunter die Aufnahme-Aktionen. **Gegen die Empfehlung gewählt** (Empfehlung: schauen wie heute, Aktionen im Kopf und unter `r`) | Schauen kostet einen Druck mehr; die Tests des Programmführers in Web und TV ändern sich (20.2). Auf dem Handy öffnet Antippen wie heute die Tafel, neu mit den Aufnahme-Aktionen (14.3, 14.8, 14.9) |
| E-M2 | Was öffnet «Fernsehen» auf Handy und TV? (Mockup: Senderliste mit Aufnahmebereich; Bestand: sofort der letzte Sender) | Wie Mockup, ohne Live-Bild; Live startet erst mit der Wahl eines Senders; Handy mit der Leiste «Fernsehen», «Programm», «Aufnahmen». **Gegen die Empfehlung gewählt** (Empfehlung: Bestand und ein eigener Eintrag «Aufnahmen») | Ändert das heutige Verhalten beider Apps; die zwei Fernsehseiten werden umgebaut; kein Empfangsplatz nur fürs Öffnen (14.8, 14.9, 20.2). Sichtbare Folge auf dem Handy: Im Fernsehen ersetzt die Leiste «Fernsehen», «Programm», «Aufnahmen» die Unterleiste der App («Start», «Suche», «Downloads», «Wünsche», «Mehr»); deren Hauptziele sind dort nur über Zurück erreichbar (14.8, [A]) |
| E-M3 | Filter und Suche in «Aufnahmen» (Mockup: Film, Serie, Dokumentation, Sport) | «Alle», «Filme», «Serien», «Sendungen» (alles ohne Treffer) und das Suchfeld | Kein Filter «Dokumentation» und «Sport»; Vertrag bekommt Filter und Suche (V-3, V-4, 13.4) |
| E-M4 | Aufnahmeknopf in der Senderzeile (Mockup: vor dem Stern) | Stern zuerst, dann Aufnahme | → bleibt beim Stern, ein zweiter Druck erreicht die Aufnahme; die vorhandenen Tests der Senderliste bleiben (14.2) |
| E-M5 | Planen bei erreichtem Kontingent (Mockup: gesperrt) | Planen erlaubt, mit Warnung | Wie gebaut (8.2, K32-T-38); Sofortaufnahme 409 als Meldung (14.5). Der Satz «beginnt erst, wenn Platz frei ist» steht nur beim Planen; die Warnung der Sofortaufnahme sagt, dass im Moment nicht aufgenommen werden kann (14.5, [A]) |
| E-M6 | Löschen und Korrigieren einer ganzen Serie (Mockup: wirkt auf alle Folgen) | Nur je Folge | Vertrag bleibt; Aktionen im Menü der Folge (14.4) |
| E-M7 | Statistik der Aufnahmen in den Apps (Mockup: auch Handy und TV) | Nur im Web | Reiter «Aufnahmen» in der Statistik der Web-App (16); in den Apps weder «Statistik» noch «Verwaltung» |
| E-M8 | Karte ohne Metadaten-Treffer (Mockup: Einzelbild aus dem Video) | Ersatzkarte ohne Foto | Senderlogo, Oberzeile, Titel und Datum im Stil der Sportkarte; kein neuer ffmpeg-Aufruf, Regel 3 bleibt (14.4) |

**Marcos Entscheide zur Ergänzung des Mockups, 20. Dezember 2026.** Marco hat die Ergänzung zum Mockup
(`docs/planning/mockups/32-aufnahmen/ergaenzung/`, 98 Ansichten) am 20. Dezember 2026 freigegeben, samt den
Vorschlägen zur Bedienung aus 21.5, und ihre 13 Weichen entschieden. Damit ist die Voraussetzung für die Pakete 6
und 7 erfüllt (20.2). Zwölf Entscheide folgen der Empfehlung, E-M11 nicht. Am Abend desselben Tages kam E-M22
dazu, und Marco hat den Bauauftrag für die Pakete 6 und 7 erteilt; Voraussetzung und Bauauftrag liegen damit vor
(20.2).

| Nr. | Frage | Antwort | Folge |
|---|---|---|---|
| E-M9 | Was tut Enter im Programmführer ohne Aufnahmeordner? | Enter schaut direkt wie heute; keine Auswahl mit «Schauen» allein | Ohne Aufnahmeordner bleibt der Programmführer in allen Clients, wie er ist; E-M1 gilt nur, wenn es Aufnahmen gibt (14.2, 14.3, 14.9) |
| E-M10 | Steht die Altersfreigabe im Kopf der Einzelheiten? (Mockup: ja) | Weglassen wie in der Bibliothek | Überstimmt das Mockup; die Clients brauchen für die Aufnahmen keine Bezeichnung des Freigabelands (14.4, 14.8, 14.9) |
| E-M11 | Was geschieht mit der laufenden Folge bei «Serie aufnehmen» an einer laufenden Sendung? | Serie und diese Folge ab sofort. **Gegen die Empfehlung gewählt** (Empfehlung: Serie ab der nächsten Folge, mit Satz auf der Wahlkarte) | Der Client ruft zweimal auf (Regel, dann Sofortaufnahme); Vertrag und Server bleiben. Scheitert die Sofortaufnahme, steht die Regel, und eine eigene Meldung nennt den halben Erfolg; eine spätere Ausstrahlung derselben Folge wird nochmals aufgenommen. Gilt in Web, Handy und TV (14.5) |
| E-M12 | Wo steht die Leiste des Fernsehens auf dem Handy ab 700 dp? | Als Seitenspalte | Die Regel von schmal gilt auch breit: Sie ersetzt die Navigation der App, zurück zur App über Zurück (14.8) |
| E-M13 | Wie findet man auf dem Handy den Aufnahmebereich unter einer langen Senderliste? | Kurzzeile oben, Bereich unter der Liste | Neue Kurzzeile über der Senderliste mit laufender und nächster Aufnahme, sie führt zum Bereich (14.8) |
| E-M14 | Wo läuft auf dem Handy das Live-Bild nach der Senderwahl? | Über der Liste, die Leiste bleibt | Wie heute; kein eigener Bildschirm für das Live-Bild (14.8) |
| E-M15 | Wie ist die Seite «Aufnahmen» auf dem TV gegliedert? | Reihen in der Reihenfolge des Aufnahmebereichs | «Läuft gerade», «Geplant», «Serienregeln», «Fertig»; keine Reiter; Filter an «Fertig» (14.9) |
| E-M16 | Wie erreicht man auf dem TV Stern und «Aufnehmen» an einem Sender? (heute öffnet «Rechts» den Programmführer) | «Rechts» geht in die Zeile: Stern, dann «Aufnehmen» (E-M4 wörtlich) | «Rechts» öffnet auf der Senderzeile der Fernsehseite nicht mehr den Programmführer; der Test dazu ändert sich (14.9, 20.2) |
| E-M17 | Welchen Rahmen hat die Fernsehseite des TV? (heute eine Seite ohne Leiste) | Zwei Seiten: Liste mit Leiste, Live-Bild ohne | Die heutige Seite wird geteilt: Senderliste mit Aufnahmebereich im Rahmen der TV-Shell, das Live-Bild als eigene Seite (14.9, 20.2) |
| E-M18 | Wohin führt Zurück aus dem Fernsehen auf dem TV? | Zu Start wie in der Shell | Keine Änderung am Verhalten (14.9) |
| E-M19 | Wie kommt man auf dem TV vom Programmführer zu den Aufnahmen? | Knopf «Aufnahmen» im Kopf, Hoch aus der ersten Zeile | Im Programmführer der TV-App wird über dem Raster ein Knopf fokussierbar (14.9) |
| E-M20 | Wo sitzt «Aufnehmen» im Live-Bild des TV, wenn die Fernbedienung keine Aufnahmetaste hat? | Knopf «Aufnehmen» im Kopf der Senderliste über dem Bild | Die Aufnahmetaste wirkt weiter, wo es sie gibt; das Tastenmodell des Live-Bilds (Konzept 31, 11.5) bleibt (14.9) |
| E-M21 | Wie erreicht man auf dem TV die Aktionen an Folge, Karte und Zeile? | Menütaste oder langes OK, dazu die Seite der Folge | Seitenmenü an Karten und Zeilen, dieselben Aktionen als Knöpfe auf der Seite der Folge, ein sichtbarer Hinweis nennt das Menü (14.9) |
| E-M22 | Kann man auf der TV-Seite «Aufnahmen» suchen? (die Ergänzung zeigt nur die Filter) | Nur die vier Filter, keine Suche | E-M3 gilt auf dem Fernseher ohne Suchfeld; die Suche (V-4) gibt es in Web und Handy (14.9) |

Dazu hat Marco die Vertragsergänzung V-6 bestätigt (`canEdit` an den Kennzeichen, 13.4). Das Etikett einer
wartenden Aufnahme heisst «Wartend», das Wort aus 7.1.

**Nach der Rangregel (14.1) ohne Rückfrage entschieden:**

- «Aufnahmen» ist ein eigener Eintrag der Navigation (Mockup gilt), Ziel `/tv/recordings`, nur mit Fernsehrecht
  und festgelegtem Aufnahmeordner; ohne Fernsehrecht weder «Fernsehen» noch «Aufnahmen» (Bestand gilt gegen das
  Mockup).
- Der vorhandene Programmführer bleibt (Auftrag 6.2); aus dem Mockup kommen Kennzeichen, Legende und der Knopf
  «Aufnahmen». Drei Kennzeichen mit Wort statt eines (Auftrag 6.2: Serien erkennbar).
- Nach «Beenden» heisst die Aufnahme «Abgebrochen» (7.1, Vertrag), nicht «Unvollständig». Der Reiter heisst
  «Fertig», das Etikett an der Karte nennt den Zustand.
- Der Aufnahmeordner wird über die Ordnerwahl festgelegt (Vertrag `rootId` und `rel`, Regel 4), nicht über ein
  Textfeld. Vorgabe ab Werk 50 GB (O-11), nicht 100 GB.
- Ob ein Profil ändern darf, sagt `canEdit` aus dem Server, nicht die Rolle (Regel 12); der Satz des Mockups
  zu Ersteller und Hauptprofil stimmt mit 9.2 überein. Das Mockup filtert Alter und Sichtbarkeit im Client; gebaut
  wird das nur im Server (9.3, O-4).
- Keine Altersfreigabe im Kopf der Einzelheiten (E-M10); das Mockup zeigt dort «FSK 12».
- Kein Poster im Dialog einer künftigen Sendung (keine Daten, 10.4): Senderlogo, Titel und Zeit.
- Kein Bild an den Treffern der Korrektur; der Vertrag liefert keines.
- Statistik als Reiter in der vorhandenen Seite; Balken je Tag nach Ausgang getrennt, Wiedergabequote und Konten
  wie im Vertrag, Sender bis zehn (16).
- Das TV zeigt Inhalt und Wörter des Mockups in der vorhandenen TV-Shell, nicht das Web-Bild.
- Stimmig und unverändert: fünf Minuten Vor- und Nachlauf (7.2), «Laufende Aufnahmen dürfen das Kontingent
  überschreiten» (8.2), «kein Empfangsplatz» bei der Wiedergabe (11), die Sätze beim Löschen einer Aufnahme und
  einer Serienregel (7.6, 16.2), «Erstellt von» (9.2; braucht V-1).

**Was das Mockup nicht zeigt und wie es abgeleitet wird.** Gezeichnet wird es in der Ergänzung zum Mockup unter
`docs/planning/mockups/32-aufnahmen/ergaenzung/`; sie liegt seit dem 20. Dezember 2026 vor (Einstieg `index.html`,
Verzeichnis `ERGAENZUNG.md`). Marco hat sie am 20. Dezember 2026 freigegeben, samt den Vorschlägen zur Bedienung
aus 21.5; ihre Weichen sind oben als E-M9 bis E-M21 entschieden. Wo die Ergänzung und diese Liste von einem
Entscheid abweichen, gilt der Entscheid.

- Drei der sieben Zustände (Wartend, Abgebrochen, Fehlgeschlagen), die Gründe und Wartegründe in einem Satz und
  die Hinweise an Aufnahme und Regel: als Etikett und Satz an Karte und Zeile (14.4).
- Speicher «fast voll», «Ordner nicht verfügbar» und «nicht festgelegt» (8.4, 14.4).
- Block «Serienaufnahmen» im Aufnahmebereich (14.2).
- Sofortaufnahme ohne Programmdaten mit Wahl der Dauer (14.5).
- Indikator und «Aufnahme beenden» im Live-Player und in der Senderzeile (14.2, 14.5).
- Die Auswahl im Programmführer (E-M1) und die Kennzeichen «Läuft» und «Serie» (14.3).
- Verwaltung: Zustände des Ordners, Prüfungen, Warnungen, unbekannte Dateien, «Aktuelle Lage», Satz im Dialog
  «Konto löschen», das Wort «Aufnahme» in der Übersicht des Fernsehens (14.7, 13.2).
- Laden und Fehler je Block mit den vorhandenen Bausteinen (`Skeleton`, `Notice` mit «Erneut versuchen»).
- Meldungen `recording_failed` und `recording_incomplete` im vorhandenen Eingang (15).
- Handy: Blätter statt Dialoge, die Fernsehseite ohne Live-Bild mit dem zuletzt gesehenen Sender, die Tafel des
  Programmführers mit Aufnahme-Aktionen (14.8).
- TV: Seitenmenüs, Reihen, Fokusführung, Aufnahmetaste, Fernsehseite ohne Live-Bild (14.9).
- Tastatur und Fokus: Bereich nach der Liste, Sprunglink, keine Fokusfalle in Auswahl und Dialogen (14.2, 14.3).

**Marcos Befunde und Entscheide bei der Abnahme auf dev, 21. Dezember 2026.** Befund 1: «Wenn ich im EPG Bereich
bin, kann ich nicht mehr zwischen Senderlisten hin und her wechseln.» Befund 2: «Zusätzlich kann ich nicht um weitere
Tage, Stunden etc nach hinten verschieben. Sprich: Ich sehe nicht was in 3 Tagen läuft im EPG.»

| Nr. | Frage | Antwort | Folge |
|---|---|---|---|
| E-M23 | Gruppenwahl im Programmführer (aus Befund 1, ohne Rückfrage) | Der Führer hat dieselbe Gruppenwahl wie die Senderliste («Favoriten», «Alle», Gruppen) | Gilt für jeden Programmführer, auch den über dem Live-Bild |
| E-M24 | Wie weit voraus soll der Programmführer reichen? (heute höchstens 24 Stunden) | «Bis 7 Tage»: so weit die Programmdaten der Quelle reichen, höchstens 7 Tage | Konzept 31, 11.5 nachgeführt; `getLiveGuide` nimmt `from` bis 168 Stunden voraus und nennt `dataUntil` (Vertrag 1.60.0, additiv); gespeichert werden Programmdaten bis 7 Tage voraus (Konzept 31, 13.2; vorher 48 Stunden). Serienregeln planen weiter 48 Stunden voraus |
| E-M25 | Wie kommt man im Programmführer zu einem späteren Tag? | «Tagesleiste und Rollen»: Über dem Raster stehen «Jetzt», «Heute», «Morgen» und die Wochentage; ein Klick springt zum Tag. Dazu rollt das Raster weiter und lädt nach | Die Achse reicht bis `dataUntil` (ohne den Wert 24 Stunden wie bisher); geladen wird nach Sichtbarkeit in Fenstern; Sprung, Anzeige des Tages und Fokus stehen beim Bau (`docs/dev/CURRENT_STATUS.md`, «Abnahme auf dev: Programmführer») |
| E-M26 | Für welche Clients? | «Web, Handy und TV», alle drei gleich | Der Server wird in jedem Fall angepasst |

**Nachtrag vom 22. Dezember 2026 zu E-M25** (Marcos Befund auf dev: zu viele Tage, zu wenig Daten): Die Tagesleiste
lässt Tage weg, an denen von 6 Uhr bis Mitternacht kein sichtbarer Sender ein Programm hat. Der Server nennt diese
Lücken in `gaps` (Vertrag 1.61.0, additiv).

## 15. Benachrichtigungen

[M DVR-002, DVR-006] Genutzt werden die vorhandenen Wege (`notify.Emit`, Eingang in der App, E-Mail, Push,
Telegram nach den Einstellungen des Kontos).

| Anlass | An wen | Art |
|---|---|---|
| Aufnahme «Fehlgeschlagen» | Konto der Aufnahme | neu: `recording_failed` |
| Aufnahme «Unvollständig» | Konto der Aufnahme | neu: `recording_incomplete` |
| Aufnahmeordner nicht verfügbar, Platte voll, Schreibfehler | Administratoren | vorhanden: `errors`, höchstens einmal je Stunde und Ursache |

Keine Meldung für «Abgeschlossen», «Abgebrochen» oder geplante Aufnahmen: Der Auftrag verlangt Meldungen für
Fehler und Speicherprobleme. Keine Meldung für Aufnahmen, die im Testbetrieb wegen ihrer Herkunft nicht laufen
(17.2).

**K32-S-08** [M]. Meldungen verraten keine verborgene Aufnahme:

- Der Eintrag im **Eingang** steht beim anlegenden Profil, wenn es die Aufnahme sehen darf, sonst beim
  Hauptprofil. Beim Lesen wird die Sichtbarkeit neu geprüft (9.3); ein Profil sieht nie einen Eintrag zu einer
  Aufnahme, die es nicht sehen darf.
- Meldungen **nach aussen** (E-Mail, Push, Telegram) nennen keinen Titel: «Eine Aufnahme ist fehlgeschlagen.
  Einzelheiten unter Fernsehen › Aufnahmen.» Sie gehen an das Konto und können auf einem Gerät erscheinen, das
  ein Kind benutzt.

Die neuen Arten brauchen eine Migration mit Tabellenumbau (`CHECK`-Listen in `notifications` und `deliveries`,
neuer Bezug auf eine Aufnahme), Einträge in `eventNames`, Texte in `notify/locales` und die neuen Werte im
Vertrag. Im Testbetrieb sendet nichts nach aussen (vorhandener Riegel).

## 16. Statistik

[M DVR-019] Ein neuer Abschnitt «Aufnahmen» in der vorhandenen Statistik (`getStats`, `admin/stats.go`,
`StatsPage.tsx`), mit den vorhandenen Zeiträumen 7, 30, 90 und 365 Tage. Keine eigene Seite, keine Telemetrie,
nichts verlässt den Server. Die Zahlen liefert das Paket `recording`, dem die Tabellen gehören (12).

In der Oberfläche ist der Abschnitt ein Reiter «Aufnahmen» neben der vorhandenen Übersicht derselben Seite, mit
demselben Zeitraum in der Adresse (`?days=`) [Mockup]. Es gibt ihn nur in der Web-App; die Handy- und die TV-App
zeigen keine Statistik [E-M7].

### 16.1 Bestand und Verlauf

Die Oberfläche trennt sichtbar zwei Gruppen:

- **Bestand** («jetzt»): hängt nicht vom gewählten Zeitraum ab und steht unter einer eigenen Überschrift ohne
  Zeitraum.
- **Verlauf** («im gewählten Zeitraum»): folgt dem Zeitfilter.

### 16.2 Der Verlauf

**K32-T-51** [M]. Die Tabelle `recording_history` hält je Aufnahme eine Zeile: Konto, Sender (Kennung und Kopie
des Namens), Art, Ausgang, Grund, Ende, aufgezeichnete Dauer, Grösse, bisher gespielte Zeit, «gelöscht am». Sie
enthält **keinen Titel und kein Profil**. Die Zeile entsteht, wenn die Aufnahme beginnt oder fehlschlägt, und
bekommt ihren Ausgang am Ende. Jede Gutschrift gespielter Zeit (11.5) erhöht in derselben Transaktion ihre
Summe. Sie hängt nicht an der Aufnahme: Wird die Aufnahme gelöscht, bleibt die Zeile und bekommt nur «gelöscht
am». Eine Aufnahme, die ohne Daten abgesagt wurde oder im Testbetrieb wegen ihrer Herkunft nicht lief, bekommt
keine Zeile (es gab keine Aufnahmetätigkeit).

### 16.3 Die Kennzahlen

| Kennzahl | Gruppe | Definition |
|---|---|---|
| Aufnahmen insgesamt | Bestand | Aufnahmen mit Daten auf der Platte: «Abgeschlossen», «Unvollständig», «Abgebrochen» mit Daten, «Läuft»; ohne «Fehlgeschlagen», ohne «Datei fehlt», ohne Gelöschte |
| Speicherverbrauch | Bestand | Summe der Dateigrössen dieser Aufnahmen; daneben frei und gesamt auf der Platte des Aufnahmeordners |
| Speicherauslastung pro Konto | Bestand | je Konto belegt im Verhältnis zu seinem Kontingent |
| Serienaufnahmen | Bestand | Zahl der Serienregeln |
| Aufnahmen pro Zeitraum | Verlauf | Zeilen des Verlaufs nach dem Tag ihres Endes (Zeitzone des Servers), als Reihe über den Zeitraum, getrennt nach Ausgang |
| Aktive Konten | Verlauf | Konten mit mindestens einer Aufnahme, die im Zeitraum endete, oder mit Wiedergabe einer Aufnahme im Zeitraum |
| Aufnahmezeit | Verlauf | Summe der tatsächlich aufgezeichneten Dauer (Dauer der Datei, mit Vor- und Nachlauf, ohne Lücken) der Aufnahmen, die im Zeitraum endeten |
| Wiedergabezeit | Verlauf | Summe der gespielten Zeit von Aufnahmen im Zeitraum (11.5) |
| Wiedergabequote | Verlauf | Von den Aufnahmen mit Daten, die im Zeitraum endeten: Anteil der **angesehenen** |
| Erfolgsquote | Verlauf | Zahl und Anteil von «Abgeschlossen», «Unvollständig» und «Fehlgeschlagen» unter den Aufnahmen, die im Zeitraum endeten |
| Beliebteste Sender | Verlauf | die zehn Sender mit den meisten Aufnahmen, die im Zeitraum endeten und Daten haben |

Festlegungen [E], wie der Auftrag sie verlangt:

- **Angesehen** ist eine Aufnahme, wenn über alle Profile zusammen mindestens zwei Minuten von ihr gespielt
  wurden, oder die Hälfte ihrer Dauer, falls das weniger ist. Gezählt wird bis heute, nicht nur im Zeitraum:
  Die Quote sagt, wie viel von dem, was im Zeitraum aufgenommen wurde, bisher jemand angesehen hat. Gelöschte
  Aufnahmen zählen mit dem Stand beim Löschen.
- **Erfolgsquote:** Der Nenner ist «Abgeschlossen» plus «Unvollständig» plus «Fehlgeschlagen». **«Abgebrochen»
  steht nicht im Nenner**, weil der Benutzer es so wollte; die Zahl der abgebrochenen steht daneben.
- **Zeitzuordnung:** Eine Aufnahme zählt in dem Zeitraum, in dem sie endete. Eine laufende Aufnahme zählt im
  Bestand, im Verlauf erst nach ihrem Ende.

**Darstellung** [Mockup, mit den Abweichungen nach 14.1]:

- «Nutzung im Zeitraum»: Kacheln «Aufnahmen» (Abgeschlossen, Unvollständig und Fehlgeschlagen zusammen), «Aktive
  Konten», «Aufnahmezeit», «Wiedergabezeit», «Wiedergabequote» und «Erfolgsquote». Die Wiedergabequote ist
  `watchedShare` des Vertrags (Nenner: Aufnahmen mit Daten, auch «Abgebrochen» mit Daten), nicht der Nenner des
  Mockups.
- «Aufnahmen im Zeitverlauf»: Balken je Tag aus `period.days`, **nach Ausgang getrennt** (gestapelt), nicht ein
  Wert je Intervall wie im Mockup. Bei 90 und 365 Tagen fasst der Client die Tage zu Wochen bzw. Monaten
  zusammen [A]. Eine Tabelle mit denselben Zahlen ist die Textalternative; die Balken sind keine Knöpfe.
- «Aufnahmeergebnisse»: Anteile und Zahlen von Abgeschlossen, Unvollständig und Fehlgeschlagen, daneben die Zahl
  der abgebrochenen.
- «Aktueller Bestand» unter eigener Überschrift ohne Zeitraum: gespeicherte Aufnahmen, Speicherverbrauch mit frei
  und gesamt, Serienregeln, laufende Aufnahmen (V-5, 13.4).
- «Speicherauslastung pro Konto» mit der E-Mail-Adresse des Kontos, wie der Vertrag sie liefert, nicht mit Namen.
- «Beliebteste Sender»: alle, die der Vertrag liefert (bis zehn), nicht vier.
- Der Hinweis, dass der Verlauf das Löschen einer Aufnahme überlebt und Aufnahmezeit keine Zuschauerzeit ist.

### 16.4 Aufbewahrung und Datenschutz

Verlauf und gespielte Zeit werden 400 Tage aufbewahrt (wie beendete Wiedergabe-Sitzungen der Bibliothek) und
danach gelöscht; das deckt den längsten Zeitraum. Derselbe Job entfernt Merker «abgesagt», deren Fenster vorbei
ist (7.1). Wird ein Konto gelöscht, verschwinden seine Zeilen, wie heute der Verlauf der Bibliothek mit Profil
und Konto verschwindet; Zahlen vergangener Zeiträume können dadurch sinken. Die Statistik zeigt Konten, wie die
Verwaltung sie ohnehin zeigt, und keine Titel einzelner Aufnahmen.

### 16.5 Keine Doppelzählung

Die Statistik des Servers zählt heute nichts aus dem Fernsehen; der neue Abschnitt ist der einzige Ort für
Aufnahmen. Aufnehmen ist keine Schauzeit (K32-T-02). Die Wiedergabe einer Aufnahme steht nur in den Tabellen der
Aufnahmen und geht genau einmal in das Tageslimit ein (11.5); sie erscheint nicht unter den Titeln, Geräten und
Zeiten der Bibliothek.

## 17. Sicherheit und Testbetrieb

### 17.1 Sicherheit

Alle Regeln aus CLAUDE.md, den ADRs und der Spec gelten weiter [M]. Für Aufnahmen heisst das:

| Nr. | Anforderung |
|---|---|
| K32-S-01 bis S-04 | Aufnahmeordner, Marke, Schlüssel, Pfade (6.1, 6.2) |
| K32-S-05 bis S-08 | Fernsehrecht, Altersregel, Grenzen der Wiedergabe, Meldungen (9, 11.1, 15) |
| K32-S-09 | **Kontotrennung.** Jede Abfrage der Aufnahmen trägt das Konto der Sitzung als Bedingung; keine Operation nimmt eine Kontonummer vom Client. Ein fremdes Konto bekommt für jede Kennung 404, gleich ob es sie gibt |
| K32-S-10 | **Ströme und Bilder.** Playlist, Segmente und Bilder sind nie ohne Anmeldung erreichbar und prüfen je Anfrage neu (9.6). Eine Sitzung der Wiedergabe gilt nur für das Profil, das sie begonnen hat |
| K32-S-11 | **Keine Zugangsdaten.** Antworten und Logs zu Aufnahmen enthalten nie die Adresse einer Quelle. Die Aufnahme speichert Sendername und Senderkennung, nie eine Stromadresse. Der Mitschnitt nennt als Ende nur feste Gründe, nie den Fehlertext des Empfangs (5.1); die gespeicherte Probe enthält keinen Dateinamen. Neue Schlüssel mit Geheimnissen gibt es nicht; kommt beim Bau einer dazu, gehört er in die Redaction und ihren Test (Regel 10) |
| K32-S-12 | **Kein neuer Abruf nach aussen.** Aufnahmen öffnen keine eigene Verbindung: Empfang nur über den Mitschnitt, Metadaten und Bilder nur über die vorhandenen Abrufe mit ihrem Schutz (feste Anbieter, Schutz vor Abrufen ins eigene Netz). Der Schutz der Fernsehquellen (Freigaben, Konzept 31, Abschnitt 8) bleibt unberührt |
| K32-S-13 | **Anbieterlimits.** Kein Weg an den Empfangsplätzen vorbei (5.1); die Wiedergabe öffnet nie einen Empfang (11.3) |
| K32-S-14 | **Eingaben.** Dauer der Sofortaufnahme nur aus der festen Liste und nur ohne Sendung; Kontingent in festen Grenzen; Suche der Korrektur begrenzt in Länge und Häufigkeit; Kennungen nach aussen sind zufällig, nie fortlaufend (13); kein Pfad aus einer Eingabe |
| K32-S-15 | **Erschöpfung.** Je Konto höchstens 500 geplante Aufnahmen und 100 Serienregeln; ein Fenster höchstens 12 Stunden (7.2); der Abgleich mit Metadaten fragt je Suchschlüssel einmal (10.1). Das sind Schutzgrenzen, keine Funktion. Eine Obergrenze gleichzeitiger Aufnahmen je Konto gibt es nicht (O-9, 19.1) |
| K32-S-16 | **ffmpeg und ffprobe.** Für Aufnahmen bekommen beide nie einen Pfad und nie eine Adresse, nur Daten über die Pipe, mit eigener Startfunktion, begrenzter Umgebung und Grenzen (11.2, 11.6) |
| K32-S-21 | **Fremd ausgelöste Abrufe.** Playlist, Segmente und Bilder weist der Server ab, wenn eine andere Website sie ausgelöst hat; ändernde Aufrufe schützt die vorhandene Regel des Servers (9.6) |
| K32-S-22 | **Meldepflicht der Wiedergabe.** Ohne Fortschrittsmeldung in den letzten 60 s gibt es keine weiteren Segmente (11.1) |

Benannt und hingenommen [E]: Die Speicheranzeige und die Liste der laufenden Sender zeigen einem Profil mit
Altersgrenze Summen, in denen verborgene Aufnahmen stecken (9.3); die Verwaltung sieht Sender, Zeit und Konto
jeder laufenden Aufnahme und kann daraus die Sendung erschliessen (9.2).

### 17.2 Testbetrieb (Regel 13, ADR 0057)

**[O-3]**, entschieden nach Empfehlung. Der Auftrag verlangt [M 8]: Eine Kopie der Produktivdatenbank darf auf
test oder dev nicht unkontrolliert geplante Produktivaufnahmen ausführen, nicht auf Produktivpfade schreiben
und keine Anbieterlimits belasten. Fernsehen selbst läuft im Testbetrieb wie produktiv (Entscheid vom
14. Dezember 2026); das bleibt so. Die Lage: `refresh.sh` kopiert die ganze Datenbank, also Pläne, Regeln, den
Pfad des Aufnahmeordners und die Zugangsdaten der Quellen.

**K32-S-17** [E]. **Herkunftsmarke.** Jede Aufnahme und jede Serienregel trägt, ob sie im Testbetrieb angelegt
wurde (aus dem Schalter der Umgebung beim Anlegen). Der Server führt nur aus, was im **laufenden** Betrieb
entstanden ist. Das gilt an jeder Stelle, an der etwas beginnen, weiterlaufen oder entstehen könnte:

- **Beginn.** Eine Aufnahme fremder Herkunft beginnt nie (K32-T-26, erste Prüfung).
- **Start des Servers.** Die Herkunft wird geprüft, bevor der Planer irgendetwas wiederherstellt (K32-T-25):
  Eine Aufnahme fremder Herkunft, die in der Kopie als «Läuft» steht, wird nicht fortgesetzt, ihre Datei wird
  nicht angefasst.
- **Serienregeln.** Eine Regel fremder Herkunft wird nicht angewendet. Eine Aufnahme aus einer Regel erbt die
  Herkunft der **Regel**, nicht den Schalter des Augenblicks: Aus einer Regel von produktiv entsteht auf der
  Kopie nichts, was dort laufen dürfte.
- **Löschliste und Abgleich.** Einträge und Zeilen fremder Herkunft bleiben unberührt (6.6).

Auf einer Kopie heisst das: Pläne und Regeln von produktiv bleiben sichtbar, tragen den Hinweis «im Testbetrieb
nicht ausgeführt» und beginnen nie. Solange ihr Fenster offen ist, ändert der Server an ihrer Zeile nichts. Ist
das Fenster vorbei, schliesst er sie in der Datenbank der Kopie ab, ohne Meldung, ohne Verlaufszeile und ohne
Folgen für Serienregeln:

- Eine geplante oder wartende Aufnahme endet als «Abgebrochen» ohne Daten (Grund `sandbox`); ihre Zeile
  verschwindet wie jede solche (7.1).
- Eine Aufnahme, die als «Läuft» kopiert wurde, endet als «Abgebrochen» mit Daten (Grund `sandbox`). Ihre Datei
  liegt im Speicher von produktiv; die Kopie fasst sie nie an und kann sie nur abspielen, wenn dieser Ordner
  lesbar eingehängt ist.

Was Marco auf test oder dev selbst anlegt, läuft, wie das Schauen dort läuft, und ist damit kontrolliert.
Die Eindeutigkeit nach K32-T-30 gilt je Herkunft: Auf einer Kopie kann eine eigene Zeile neben der fremden
derselben Sendung stehen; die fremde bleibt und beginnt nie.

**K32-S-23** [O-14]. **Serienregeln im Testbetrieb ruhen nach 48 Stunden.** Eine Regel, die im Testbetrieb
angelegt wurde, plant dort nur in den ersten 48 Stunden nach dem Anlegen und zeigt danach «ruht im
Testbetrieb». Einzel- und Sofortaufnahmen sind einzelne, bewusste Aufträge und laufen normal. So nimmt eine
vergessene Regel auf dev nicht über Wochen die Plätze des Haushalts beim Anbieter.

**K32-S-18** [E]. **Ordnermarke.** Der Server schreibt und löscht im Aufnahmeordner nur, wenn dessen Marke zum
laufenden Betrieb passt, und er ändert eine vorhandene Marke nie (K32-S-02). Ist auf einer Kopie der Ordner von
produktiv eingehängt, kann sie dort lesen (abspielen), aber weder schreiben noch löschen: Aufnahmen beginnen
nicht, Löschen antwortet 409 `sandbox`. Für eigene Versuche legt der Betreiber auf test oder dev einen eigenen,
leeren Ordner fest (6.7); der bekommt die Marke «Testbetrieb».

**K32-S-19** [E]. **Skripte.** `scripts/env/refresh.sh` und `scripts/env/dev-deploy.sh` übernehmen
`compose.recordings.yaml` nicht von produktiv (wie heute `compose.podcasts.yaml`), und ihr Riegel (c) prüft
zusätzlich, dass der Aufnahmeordner von produktiv auf der Kopie nicht beschreibbar eingehängt ist. Gebaut ist
der Riegel strenger [E]: Er hält bei **jeder** beschreibbaren Einhängung am Ziel `/recordings` an, auch bei
einem eigenen Ordner der Kopie, und beim Ordner aus `RECORDINGS_DIR` von produktiv an jedem Ziel. Ein eigener
Versuchsordner wird darum an einem anderen Ziel eingehängt (Rezept in `docs/dev/UMGEBUNGEN.md`). Der Riegel
erkennt den Ordner von produktiv nur am Host-Pfad und am Ziel; liegt dieselbe Freigabe unter einem anderen Pfad,
fängt sie allein die Marke (K32-S-18, K32-S-01 Punkt 5).

**K32-S-20** [M]. **Liste des Testbetriebs.** Die Stellen in `internal/recording`, die im Aufnahmeordner
schreiben oder löschen, passen in keine der vorhandenen Klassen von `sites.txt`: Sie sind im Testbetrieb nicht
einfach gesperrt (selbst Angelegtes läuft), und sie bleiben nur dann «in der Installation», wenn die Marke
stimmt. Sie bekommen darum eine **eigene Klasse** (`marked`: «schreibt nur in einen Ordner, dessen Marke zum
laufenden Betrieb gehört») mit ihrem Test `TestSandboxRecording…` (falsches Gegenüber: Ordner mit der Marke von
produktiv; kein Schreiben und kein Löschen kommt an; dazu `TestSandboxRecordingForeignRuleNeverPlans` und
`TestSandboxRecordingForeignNeverResumes`). Der Wächter `TestSandboxCoversEveryOutwardSite` lernt die Klasse
im selben Commit, in dem Regel 13 in CLAUDE.md sie nennt (Paket 2). Lesestellen stehen als «liest nur».

Der Mitschnitt selbst ist kein neuer Abruf; die Abrufe unter `internal/live` bleiben, wie sie eingetragen sind,
und der Wächter `TestSandboxLiveAsInProduction` bleibt unverändert grün, weil der Riegel im Paket `recording`
sitzt. Ein Aufruf aus der Oberfläche, der an Herkunft oder Marke scheitert, bekommt 409 `sandbox` (Eintrag im
«Sonderfall Testbetrieb» der Verträglichkeit).

Damit ist kein bestehender Schutz gelockert [M]: Was am 14. Dezember freigegeben wurde (Schauen), bleibt; neu
gesperrt ist, was nicht in diesem Betrieb entstanden ist.

### 17.3 Datenschutz

Pfade enthalten nur zufällige Schlüssel (K32-S-03). Der Verlauf enthält keine Titel und kein Profil (16.2). Mit
dem Konto verschwinden Aufnahmen, Fortschritt, gespielte Zeit und Verlauf (9.4, 16.4). Nichts geht an Dritte
ausser den Suchanfragen an die Metadaten-Dienste, die SlouchCat schon nutzt (Titel und Jahr einer Sendung).

## 18. Abnahmekriterien und Testnachweise

Jede Vorgabe gilt erst als umgesetzt, wenn **alle** ihre Kriterien nachgewiesen sind [M]. Ein grüner Lauf allein
ist kein Nachweis; der Abschlussbericht (Auftrag, Abschnitt 13) nennt je Vorgabe die Tests mit Namen und was
nicht geprüft ist.

Arten von Nachweisen, alle gezielt, schnell und wiederholbar [M 10]:

- **G** Go-Test im betroffenen Paket: simulierter Anbieter (`livetest.Upstream` zählt Verbindungen und liefert
  einen erzeugten Strom), erzeugte Programmdaten, gesteuerte Zeit (`testing/synctest`), Ordner im
  Testverzeichnis.
- **V** Vertrags- und Handlertest: Rechte, Statuscodes, `TestContractCoversEveryOperation`.
- **S** Liste des Testbetriebs (`TestSandboxCoversEveryOutwardSite`) und `TestSandboxRecording…`.
- **W** Web: Vitest für Bausteine, Playwright mit Tastaturtest je neuer Seite (Chromium und Firefox).
- **A** Android: Robolectric- und Compose-Tests je Seite, Tests der Controller.
- **F** Wiedergabe mit ffmpeg an einer kurzen erzeugten Aufnahme (Sekunden, mit Naht), in den vorhandenen
  ffmpeg-Tests des Transcoders.
- **E** Emulator-Test der Android-Apps (vorhandener CI-Lauf `android-emulator`) für das, was nur ein echter
  Player zeigt.

Nicht Teil der Nachweise [M]: Messungen, Lasttests, Langläufe, echte Anbieter. Aussagen zur Last bleiben
Annahmen (19.3).

Ein Nachweis mit «neu mit Paket 6» oder «neu mit Paket 7» gehört zu einer Ergänzung oder einem Entscheid, die
erst mit diesem Paket gebaut werden (13.4, 14.10); der Test entsteht dort. «Angepasst» heisst: ein vorhandener
Test, der sich mit Marcos Entscheid bewusst ändert (20.2).

| Vorgabe | Kriterium | Nachweis |
|---|---|---|
| **DVR-001** | Aufnahme eines laufenden Senders öffnet keine zweite Verbindung | G: Zähler des Anbieters bleibt 1 |
| | Aufnahme und Zuschauer teilen den Empfang; das Ende des einen beendet den anderen nicht | G |
| | Zugang mit einem Platz, Zuschauer auf Sender A: Aufnahme von B verdrängt nicht, wartet, beginnt nach dem Freiwerden und endet «Unvollständig» | G |
| | Zugang mit einem Platz, Aufnahme auf A: Zuschauer für B bekommt 409 `live_slots_busy`; die Aufnahme läuft lückenlos weiter | G, V |
| | Zugang mit einem Platz, Aufnahme auf A, Quelle gestört: Zuschauer für B bekommt weiter 409; die Aufnahme setzt fort, sobald die Quelle wieder liefert | G |
| | Zugang mit einem Platz, Aufnahme von B wartet, Zuschauer schaltet von A nach C: Der Zuschauer bekommt C, die Aufnahme wartet weiter | G |
| | Aufnahme verdrängt Nachbar, Nachlauf und bereitgehaltenen Sender in dieser Reihenfolge | G |
| | Wartende Aufnahme beginnt, wenn der letzte Zuschauer eines anderen Senders geht (Empfang wird weichbar) | G |
| | Fenster endet ohne Platz: «Fehlgeschlagen», Grund `no_slot` | G |
| | Zahl der Verbindungen je Zugang überschreitet nie die Plätze, auch mit wartenden und gestörten Aufnahmen | G |
| | Mitschnitt für jede Quellenart: HTTP-TS, HLS, Xtream, Multicast (über den vorhandenen Testempfänger) | G |
| | Nach einer reinen Aufnahme läuft der Empfang nicht nach und zählt nicht zu den Bereitgehaltenen | G |
| | Läuft ein Listen- oder Xtream-Abruf auf dem letzten Platz, wartet die Aufnahme und beginnt danach | G |
| | Mitschnitt für einen ausgeschalteten, nicht abspielbaren oder abgewiesenen Sender öffnet keine Verbindung | G |
| | Ein neuer Mitschnitt liest nichts aus der Zeit vor dem Öffnen | G |
| | «Läuft» nur mit Platz: Scheitert die Zulassung nach dem Öffnen, wird der Mitschnitt geschlossen, und der Platz ist frei | G |
| | Die vorhandenen Tests des Empfangs bleiben unverändert grün | G |
| | Zugang mit zwei Plätzen, Aufnahme auf A im Dauerversuch nach Absagen wegen des Limits: Die Sperrzeit des Zugangs ist danach dieselbe wie ohne Aufnahme, und ein Zuschauer für B startet ohne zusätzliche Wartezeit (K32-T-56) | G |
| | Hängt der Aufbau eines Versuchs des Dauerversuchs, öffnet ein Zuschauer eines anderen Senders desselben Zugangs seine Verbindung, ohne darauf zu warten; läuft ein Anlauf eines Zuschauers, entfällt die Runde | G |
| | Ein Mitschnitt, der wegen eines laufenden Anlaufs eines Zuschauers keinen Platz bekam, bekommt nach dessen Ende das Signal; ebenso nach der Wartezeit nach dem Start | G |
| **DVR-002** | Vorgabe gilt für Konten ohne eigenen Wert; eigener Wert geht vor | G, V |
| | Nur die Verwaltung ändert Kontingente; ein Konto bekommt für die Operationen der Verwaltung keinen Zugriff | V |
| | Laufende Aufnahme überschreitet das Kontingent und endet regulär | G |
| | Bei erreichtem Kontingent beginnt keine weitere: Sie wartet und endet am Fensterende mit `quota`; Sofortaufnahme 409 | G, V |
| | Nach dem Löschen beginnt eine wartende verspätet | G |
| | Zwei gleichzeitige Beginne eines Kontos: Ergebnis unabhängig von der Reihenfolge, nie ein halber Zustand | G mit `-race` |
| | Kontingent gesenkt: nichts gelöscht, nichts abgebrochen | G |
| | Platte unter der Reserve vor und während der Aufnahme; Schreibfehler; Ordner weg: nur die eine Aufnahme ist betroffen, mit Grund, der Server läuft weiter | G |
| | Anzeige belegt, zugewiesen, verfügbar, Hinweise | V, W, A |
| | Meldungen bei Fehlschlag und Speicherproblem; an die Verwaltung höchstens eine je Stunde und Ursache | G |
| **DVR-003** | Regel plant jede erkannte Folge einmal; zweite Ausstrahlung derselben Folge wird nicht geplant | G |
| | Vollständig vorhandene Folge wird nicht erneut geplant, auch wenn sie von einem anderen Sender stammt | G |
| | Unvollständige, fehlgeschlagene, abgebrochene oder gelöschte Folge zählt nicht als vorhanden; die spätere Ausstrahlung wird geplant | G |
| | Sendung ohne Folgenschlüssel und Sendung ohne gemeinsame Schlüsselart wird geplant | G |
| | Vergleich über den stärksten gemeinsamen Schlüssel: gleich heisst dieselbe Folge, ungleich eine andere | G, Tabelle der Fälle |
| | Von Hand abgesagte Ausstrahlung wird nicht neu geplant | G |
| | Verschobene Aufnahme einer Regel erzeugt nach dem Lauf der Programmdaten keine zweite | G |
| | 500 geplante erreicht: nichts Neues, Hinweis an der Regel, später nachgeholt | G |
| | Regel steht nach Neustart | G |
| | Leser der Programmdaten behält `episode-num` (drei Systeme), `category`, `date` | G |
| **DVR-004** | Dieselbe Serie auf einem anderen Sender wird nicht geplant | G |
| | Sender der Regel verschwindet: Regel ruht, sucht nicht woanders | G |
| **DVR-005** | Matrix aus 9.2 für alle Handlungen: anlegendes Profil, Hauptprofil, anderes Profil (403), anderes Konto (404) | V |
| | Profil gelöscht: Aufnahmen und Regeln beim Hauptprofil | G |
| | Profil verliert das Fernsehrecht: kein Zugriff mehr; seine Aufnahmen laufen weiter, das Hauptprofil verwaltet sie | G, V |
| | Die Verwaltung hat keine Operation, die eine fremde Aufnahme beendet, löscht oder ihren Titel zeigt | V |
| **DVR-006** | Profil mit Grenze sieht nur Aufnahmen bis zu seiner Grenze; unbekannte Freigabe ist unsichtbar | G, V |
| | 404 auf jedem Weg: Liste samt Suche und Filter nach Art (V-3, V-4), Einzelheiten, Serienübersicht und Zähler, Serienregeln, Kennzeichen im Programmführer, Indikator im Player, Bild, `play`, Playlist, Segment, Fortschritt, Korrektur | V |
| | Suche `q` und Filter `media` finden und zählen nur, was die Liste ohne sie zeigt: nur Aufnahmen des eigenen Kontos (9.2), nach der Altersregel (9.3) und ausser Haus ohne Sender von Quellen «Nur im Heimnetz» (9.5); `total` folgt denselben Regeln. Fälle: ein Profil mit Grenze findet eine verborgene Aufnahme weder über Titel und Originaltitel noch über Folgentitel oder den Titel der Programmdaten; eine Aufnahme eines anderen Kontos mit passendem Titel ist kein Treffer und zählt nicht in `total`; eine Aufnahme eines Senders «Nur im Heimnetz» ist ausser Haus kein Treffer und zählt nicht, im Heimnetz schon | V (neu mit Paket 6) |
| | Serienregel ist für ein Profil mit Grenze nur sichtbar, wenn eine ihrer Aufnahmen es ist | V |
| | Meldung im Eingang nur für Profile, die sehen dürfen; Text nach aussen ohne Titel | G |
| | Freigabe ändert sich: Sichtbarkeit sofort, laufende Wiedergabe endet | G |
| | Anlegen durch ein Profil mit Grenze bei unbekannter Freigabe: 202 ohne Inhalt, gleich ob es die Aufnahme schon gab | V |
| | Schauen des laufenden Programms unverändert (vorhandene Tests der Rechte bleiben grün) | G |
| **DVR-007** | Die Datei enthält die Nutzpakete des Rings unverändert, mit allen Spuren der Programmtabelle; eingefügt sind nur Programmtabellen | G: Vergleich mit dem erzeugten Strom |
| | Während der Aufnahme läuft kein ffmpeg | G: kein Start im Transcoder |
| | Es gibt keine Operation und keine Einstellung für Qualität oder Komprimierung | V |
| **DVR-008** | Eindeutiger Treffer wird übernommen (Film, Serie mit Folge) | G mit falschem Anbieter |
| | Kein oder mehrere Kandidaten: Programmdaten bleiben; Aufnahme ohne Sendung wird nie automatisch zugeordnet | G |
| | Von Hand gesetzt oder entfernt: ein späterer Lauf überschreibt nicht | G |
| | Abgleich scheitert oder Dienst fehlt: Zustand der Aufnahme unverändert, abspielbar; späterer täglicher Versuch | G |
| | Abgleich läuft als Job, nie im Planer oder Schreiber | G |
| | Abgleich ändert keine Zeile ausserhalb der Tabellen der Aufnahmen; nur `recording` importiert `recordingq` | G, Lint |
| | Korrektur: Suche, Wahl, Entfernen; Suche und Setzen mit Altersfilter; nur für die eine Aufnahme | V, W, A |
| **DVR-009** | Aufnahmen erscheinen in keiner Operation der Bibliothek, der Startseite oder der Suche | V |
| | Aufnahmeordner in oder über einer Bibliothek wird abgelehnt und umgekehrt | G |
| | Darstellung: Filme einzeln, Serien nach Staffel und Folge, Ersatz ohne Bild, Zustand, Sender, Zeit | W, A |
| | Fortschritt je Profil getrennt; «gesehen» nach der Regel der Bibliothek; «Weiterschauen» aus der gemerkten Stelle | G, V |
| **DVR-010** | Drei Konten, ein Sender: eine Verbindung, drei Dateien in drei Kontoordnern, ab dem ersten gemeinsamen Einstiegspunkt Byte für Byte gleich | G |
| | Keine Hardlinks: Die Dateien sind eigene Dateien | G |
| | Ein langsamer, hängender oder fehlerhafter Schreiber: die anderen Dateien sind lückenlos, ein Zuschauer bleibt versorgt | G mit gebremstem Schreiber |
| | Hängender Schreiber: Die Aufnahme endet am Fensterende, der Platz wird frei | G |
| | Absturz im Schreiber einer Aufnahme beendet nur diese | G |
| | Belegung zählt je Konto die eigene Datei voll | G |
| **DVR-011** | Fenster = Sendezeit −5 min, +5 min | G |
| | Verschiebung, Verlängerung, Verkürzung einer geplanten Aufnahme | G |
| | Verlängerung einer laufenden Aufnahme; keine Kürzung; Ende an der Grenze von 12 Stunden | G |
| | Unsicher: Zeiten bleiben, keine andere Sendung | G |
| | Wiederholte Aktualisierung erzeugt keine zweite Aufnahme | G |
| | Zusammenstoss: Trifft eine verschobene Zeile auf eine andere Aufnahme derselben Sendung, bleibt die vorhandene; die verschobene verschwindet, wenn sie noch nicht begonnen hat | G |
| | Rückruf läuft auch nach einem teilweise gescheiterten Lauf der Programmdaten | G |
| | Geänderte Zuordnung des Programmkanals: Die Sendung wird im neuen Kanal gefunden | G |
| | Sendung über Mitternacht; Wechsel auf Sommerzeit und auf Winterzeit | G |
| | Zwei überlappende Fenster auf einem Sender und auf zwei Sendern | G |
| **DVR-012** | Störung: weiter bis zum Ende des Fensters; Daten davor bleiben; Ergebnis nach der fehlenden Sendezeit | G |
| | Dauerversuch: nach der Folge ein Versuch je 30 s, nie die ganze Folge erneut | G: Zähler des Anbieters unter gesteuerter Zeit |
| | Neustart mitten in der Aufnahme: derselbe Auftrag, dieselbe Datei, neue Naht, nichts überschrieben | G |
| | Neustart mit Index, der der Datei voraus ist: Index wird gekürzt, Datei bleibt | G |
| | Neustart nach dem Fenster; verpasster Beginn | G |
| | Doppelt ausgelöster Start: ein Schreiber, eine Datei, eine Verbindung | G |
| | Endgültiger Fehler der Quelle: kein weiterer Versuch | G |
| | Nach dem Ende des Fensters kein Versuch mehr; der Platz ist frei | G |
| | Alle sieben Zustände erreichbar und unterscheidbar; Gründe nach der Rangfolge gesetzt | G, V |
| | Endzustand nach der Tabelle in K32-T-21, jede Zelle | G |
| | Fehlende Sendezeit: 10 s sind «Abgeschlossen», 11 s «Unvollständig»; Lücke im Vor- oder Nachlauf zählt nicht; Naht ohne Lücke zählt nicht | G |
| | Aufnahme ohne Einstiegspunkt ist «Fehlgeschlagen», nie «Abgeschlossen» | G |
| | Beim Start des Servers endet keine Aufnahme mit `channel_gone`, bevor die Sender geladen sind | G |
| **DVR-013** | Laufende Aufnahme: Playlist beginnt am Anfang, wächst, endet beim Aufgezeichneten | G, F |
| | Segment jenseits des Aufgezeichneten gibt es nicht | G |
| | Wiedergabe öffnet keine Verbindung zum Anbieter | G: Zähler |
| | Datei der Aufnahme ist mit und ohne gleichzeitige Wiedergabe gleich | G |
| | Abgeschlossene und unvollständige Aufnahme in beiden Formen abspielbar | G, F |
| | Abspielen, Spulen, Pause auf Web, Handy und TV | W, A, E |
| | Naht in der Aufnahme: Diskontinuität in der Playlist, eigener Kopf je Abschnitt, kein Lauf über die Naht | G, F |
| | Die vorhandenen Tests des Transcoders bleiben unverändert grün | G, F |
| **DVR-014** | Beginn sofort, Sendung aus den Programmdaten, Ende Sendungsende +5 min | G |
| | Ohne Programmdaten: Dauer nötig, nur aus der Liste; mit Sendung wird eine Dauer abgelehnt | V |
| | Kein Platz: angelegt und wartend (201); Kontingent oder Speicher: 409 | V |
| | Vorzeitiges Beenden durch Berechtigte: «Abgebrochen», abspielbar; fehlen dabei höchstens 10 s Sendezeit (etwa im Nachlauf beendet): «Abgeschlossen» | G, V |
| | Zweiter Knopfdruck, auch von einem anderen Profil: keine zweite Aufnahme; ebenso ohne Programmdaten | G, V |
| | Nichts von vor dem Knopfdruck in der Datei | G |
| | Knopf und Indikator in drei Clients; Indikator nur für sichtbare Aufnahmen | W, A |
| **DVR-015** | Jede Prüfung aus K32-S-01 einzeln, mit Symlink nach aussen und `..`; keine Prüfung schreibt | G |
| | Kontoordner entsteht von selbst; Pfad enthält nur Schlüssel; Schlüssel falscher Form wird abgelehnt | G |
| | Symlink statt Kontoordner oder statt Datei: kein Zugriff | G |
| | Ohne Marke oder mit fremder Marke kein Schreiben; eine vorhandene Marke wird nie geändert | G |
| | Wechsel des Ordners: frei ohne Bestand, nur mit gleicher Marke mit Bestand, nie während einer Aufnahme | G, V |
| | Abgleich: Datei fehlt wird gekennzeichnet und zählt nicht; Grösse wird nachgeführt; unbekannte Datei wird nie gelöscht | G |
| | Warnungen (für Gruppe oder andere beschreibbar; gleiche Platte wie Konfiguration oder Cache) erscheinen und hindern nicht | G |
| | Ordner nicht festgelegt: Zustand `unset`, jede Bestellung 409, kein Aufnahmebereich und keine Aufnahme-Knöpfe in den Clients | V, W, A |
| | Nur die Verwaltung setzt den Ordner | V |
| **DVR-016** | Kein Weg im Code löscht ohne Auftrag: nach Zeit, nach Ansehen, bei vollem Kontingent, beim Anlegen, am Ende einer Serie | G je Fall |
| | Löschen entfernt genau zwei Dateien und den leeren Ordner; Fremdes im Ordner bleibt | G |
| | Abbruch zwischen den Schritten des Löschens: Die Löschliste wird beim Start, täglich und bei wieder verfügbarem Ordner fortgesetzt | G |
| | Löschen einer laufenden Aufnahme: 409 `recording_active` | V |
| | Konto gelöscht: laufende Aufnahmen enden vor der Transaktion, Dateien über die Löschliste; Wünsche und Aufnahmen laufen beide (Kette der Rückrufe) | G |
| **DVR-017** | Jede der 13 Funktionen des Auftrags auf Web, Handy und TV | W, A; Liste im Abschlussbericht |
| | Web: Tastaturtest je neuer Seite; schmale und breite Ansicht; Senderliste unverändert bedienbar | W |
| | TV: Fokus und Zurück je Seite; Handy: Bedienelemente erreichbar und beschriftet, zwei Breiten | A |
| | Operationen tragen `x-clients: [app, tv]` | V |
| **DVR-018** | Ohne Recht 404 an jeder Operation, auch an der Speicheranzeige | V |
| | Kein eigener Schalter im Vertrag und in den Oberflächen | V |
| | Recht des Kontos entzogen: Dateien bleiben, laufende endet, geplante beginnt nicht; Recht zurück: alles wieder da | G |
| **DVR-019** | Jede Kennzahl aus 16.3 an einem festen Datensatz | G |
| | Bestand unabhängig vom Zeitraum; Verlauf folgt 7, 30, 90, 365 | G, V |
| | Löschen: Bestand sinkt, Verlauf bleibt | G |
| | Gespielte Zeit: Pause, Spulen, zweimal, zwei Profile, laufende und unvollständige Aufnahme, wiederholte Meldung, Neustart; Summe im Verlauf stimmt mit den Viertelstunden überein | G |
| | Aufnehmen ohne Zuschauer schreibt keine Schauzeit | G |
| | Tageslimit zählt die Wiedergabe genau einmal; ohne Fortschrittsmeldung gibt es nach 60 s keine Segmente | G |
| | Stromlimit zählt Bibliothek, Fernsehen und Aufnahmen zusammen, in allen drei Richtungen | G |
| | Abschnitt in der Oberfläche der Statistik | W |
| **13.4 (V-1 bis V-6)** | `createdByProfile` an Aufnahme und Serienregel nennt das anlegende Profil und fehlt, wenn es nicht mehr besteht (V-1) | V (neu mit Paket 6) |
| | `seriesKey` an der Serienregel gleicht dem ihrer Aufnahmen; `listLiveRecordings` mit diesem `series` liefert nur die sichtbaren Folgen (V-2) | V (neu mit Paket 6) |
| | `media` und `q` gelten nur mit `view=library`; `media` ordnet Filme, Serien und Sendungen ohne Treffer, eine Gruppe nach ihrer Kopf-Folge (K32-T-55); `q` nimmt 2 bis 100 Zeichen (V-3, V-4) | V (neu mit Paket 6) |
| | `running` im Bestand der Statistik zählt die laufenden Aufnahmen (V-5) | G, V (neu mit Paket 6) |
| | `canEdit` an `LiveRecordingMark` und `LiveRecordingRuleMark` folgt derselben Regel wie an `LiveRecording` und `LiveRecordingRule` (9.2): wahr für das anlegende Profil und das Hauptprofil des Kontos, sonst falsch (V-6) | V (neu mit Paket 6) |
| | Alle sechs Ergänzungen sind additiv: Die vorhandenen Vertragstests, `TestContractCoversEveryOperation` und `TestXClientsCompatibility` bleiben grün | V |
| **14.10 (E-M1 bis E-M8)** | E-M1, Web: Klick und Enter auf eine Sendung öffnen die Auswahl, «Schauen» ist vorgewählt, ein zweites Enter schaut; darunter steht «Aufnehmen», auf einer geplanten, wartenden oder laufenden Aufnahme stattdessen «Aufnahme öffnen» und mit `canEdit` «Aufnahme absagen» bzw. «Aufnahme beenden», bei einer Sendung einer Serienregel dazu «Serienregel öffnen» (14.3); Escape schliesst ohne Wirkung, der Fokus steht wieder auf der Zelle; keine Fokusfalle | W (`web/e2e/tv.spec.ts` angepasst, 20.2; neue Fälle mit Paket 6) |
| | E-M1, TV: OK öffnet die Auswahl als Seitenmenü, «Schauen» vorgewählt, darunter dieselben Aktionen wie im Web (14.3); Zurück schliesst ohne Wirkung, der Fokus steht wieder auf der Sendung | A (`LiveTvGuideScreenTest.kt` der TV-App angepasst, 20.2; neue Fälle mit Paket 7) |
| | E-M1, Handy: Antippen öffnet wie heute die Tafel; sie zeigt neben «Diesen Sender schauen» die Aufnahme-Aktionen aus 14.3; «Aufnahme absagen» und «Aufnahme beenden» nur mit `canEdit` | A (neue Fälle in `LiveTvGuideScreenTest.kt` der Handy-App, neu mit Paket 7) |
| | E-M2: Das Öffnen von «Fernsehen» in Handy- und TV-App startet keinen Empfang und belegt keinen Empfangsplatz; Live startet erst mit der Wahl eines Senders; der zuletzt gesehene Sender bleibt gemerkt, startet aber nicht von selbst | A (Tests aus 20.2 angepasst; neue Fälle mit Paket 7) |
| | E-M3: Über «Fertig» stehen die Filter «Alle», «Filme», «Serien», «Sendungen» und, in Web und Handy, das Suchfeld; einen Filter «Dokumentation» oder «Sport» gibt es nicht | W (neu mit Paket 6), A (neu mit Paket 7) |
| | E-M4, Web und TV: Der Pfeil nach rechts erreicht den Stern, ein zweiter Druck den Knopf «Aufnehmen»; im Web wird die Tabulatorfolge der Liste nicht länger | W (neu mit Paket 6), A (TV, neu mit Paket 7) |
| | E-M4, Handy: In der Senderzeile steht der Stern vor dem Knopf «Aufnehmen»; beide sind beschriftet und einzeln erreichbar | A (neu mit Paket 7) |
| | E-M5: Planen bei erreichtem Kontingent zeigt die Warnung und bleibt möglich; die Ablehnung einer Sofortaufnahme (409 `recording_quota_reached`) erscheint als Meldung | W (neu mit Paket 6), A (neu mit Paket 7) |
| | E-M6: Löschen, Korrigieren und Beenden stehen im Menü der einzelnen Folge; an der Serie gibt es keine Aktion, die auf alle Folgen wirkt | W (neu mit Paket 6), A (neu mit Paket 7) |
| | E-M7: Handy- und TV-App zeigen weder «Statistik» noch «Verwaltung» der Aufnahmen; die Operationen der Verwaltung und `getStats` tragen kein `x-clients` (Regel 7) | A (neu mit Paket 7), V |
| | E-M8: Ohne Bild zeigt die Karte Senderlogo, Oberzeile, Titel, Datum und Dauer, ohne Foto und ohne Bild aus dem Video | W (neu mit Paket 6), A (neu mit Paket 7) |
| **14.10 (E-M9 bis E-M22)** | E-M9: Ohne Aufnahmeordner öffnet Enter (Web) bzw. OK (TV) auf einer Sendung keine Auswahl und schaut sofort; die Tafel des Handys zeigt keine Aufnahme-Aktionen; kein Kennzeichen | W (`web/e2e/tv.spec.ts`, der heutige Fall bleibt unverändert grün; neuer Fall mit Paket 6), A (TV und Handy, neu mit Paket 7) |
| | E-M10: Die Einzelheiten einer Aufnahme zeigen im Kopf keine Altersfreigabe, auch wenn `minAge` gesetzt ist | W (neu mit Paket 6), A (neu mit Paket 7) |
| | E-M11, Oberfläche: «Serie aufnehmen» an einer laufenden Sendung ruft `createLiveRecordingRule` und danach `createLiveRecording` mit `instant: true`; lehnt der Server den zweiten Aufruf ab (409 `recording_quota_reached`), steht die Regel, und die Meldung des halben Erfolgs nennt den Grund; die Wahlkarte nennt die laufende Folge und die spätere Ausstrahlung | W (neu mit Paket 6), A (Handy und TV, neu mit Paket 7) |
| | E-M11, Server (unverändert): Eine angelegte Regel plant die laufende Sendung nicht; eine nicht vollständige Aufnahme derselben Folge zählt nicht als vorhanden, und die Regel plant die nächste Ausstrahlung | G (`TestRuleSkipsOnlyWholeEpisodes`, `TestRuleAfterAFailedEpisode` in `server/internal/recording/rules_test.go`; die Folge aus einer Sofortaufnahme ohne den Anfang der Sendung als eigener Fall: Lücke, neu mit Paket 6) |
| | E-M12: Auf dem Handy ab 700 dp steht die Leiste des Fernsehens als Seitenspalte statt der Seitenspalte der App; Zurück führt hinaus | A (zweite Breite im Oberflächentest, neu mit Paket 7) |
| | E-M13: Die Kurzzeile über der Senderliste nennt die laufende und die nächste geplante Aufnahme und führt zum Aufnahmebereich; ohne Aufnahmeordner fehlt sie | A (neu mit Paket 7) |
| | E-M14: Nach der Wahl eines Senders läuft das Live-Bild über der Liste, die Leiste des Fernsehens bleibt | A (Handy, neu mit Paket 7) |
| | E-M15: Die Seite «Aufnahmen» des TV zeigt die Reihen «Läuft gerade», «Geplant», «Serienregeln», «Fertig» in dieser Reihenfolge, ohne Reiter; die Filter stehen an «Fertig»; Hoch und runter wechselt die Reihe | A (TV, neu mit Paket 7) |
| | E-M16: Auf der Senderzeile der Fernsehseite des TV führt «Rechts» zum Stern, dann zu «Aufnehmen», dann in den Aufnahmebereich, und öffnet nicht den Programmführer; «Links» aus dem Bereich führt zur zuletzt gewählten Zeile; `Guide` und der Knopf «Programmführer» im Kopf öffnen den Programmführer | A (`LiveTvGuideScreenTest.kt` der TV-App angepasst, 20.2; neue Fälle mit Paket 7) |
| | E-M17: «Fernsehen» öffnet auf dem TV die Liste im Rahmen der Shell mit Leiste; OK auf einem Sender öffnet das Live-Bild als eigene Seite ohne Leiste; Zurück vom Bild führt auf die Liste | A (`LiveTvScreenTest.kt` und `LiveTvListScreenTest.kt` der TV-App angepasst, 20.2; neue Fälle mit Paket 7) |
| | E-M18: Zurück von der Fernsehseite des TV führt zu Start wie auf jeder Seite der Leiste | A (TV, neu mit Paket 7) |
| | E-M19: Im Programmführer des TV erreicht Hoch aus der ersten Zeile den Knopf «Aufnahmen» über dem Raster; OK öffnet die Seite «Aufnahmen» | A (TV, neu mit Paket 7) |
| | E-M20: In der Senderliste über dem Live-Bild des TV steht der Knopf «Aufnehmen» (OK, Hoch, OK); die Aufnahmetaste nimmt direkt auf; die Einblendung nimmt weiter keinen Fokus | A (TV, neu mit Paket 7; `theOverlayWearsTheFrameOfTheVideoPlayerAndTakesNoFocus` in `LiveTvScreenTest.kt` bleibt unverändert grün) |
| | E-M21: Menütaste und langes OK öffnen an Karten und Zeilen der Aufnahmen das Seitenmenü; dieselben Aktionen stehen als Knöpfe auf der Seite der Folge; der Hinweis auf das Menü ist sichtbar und beschriftet | A (TV, neu mit Paket 7) |
| | E-M21, Senderzeile: Menütaste und langes OK öffnen an der Senderzeile der Fernsehseite das Menü «Schauen», «Favorit», «Aufnehmen», «Programmführer»; das lange OK schaltet den Stern nicht mehr direkt | A (`LiveTvListScreenTest.kt` der TV-App angepasst, 20.2; neue Fälle mit Paket 7) |
| | E-M22: Die TV-Seite «Aufnahmen» zeigt an «Fertig» die vier Filter und kein Suchfeld | A (TV, neu mit Paket 7) |
| **Auftrag 8** | Kopie von produktiv: Pläne beginnen nicht; eine Regel von produktiv plant nichts; eine als «Läuft» kopierte Aufnahme wird nicht fortgesetzt | G, S |
| | Ordner von produktiv wird nicht beschrieben; Löschen 409 `sandbox`; die Marke bleibt unverändert | G, S |
| | Fenster auf der Kopie vorbei: eine geplante verschwindet; eine als «Läuft» kopierte endet «Abgebrochen» mit Daten (`sandbox`), ihre Datei bleibt unberührt; keine Meldung, keine Verlaufszeile | G, S |
| | Kopie mit eigenem leerem Ordner: lässt sich trotz kopierter Zeilen festlegen; kopierte Aufnahmen sind dort nicht abspielbar und zählen nicht zur Belegung | G |
| | `refresh.sh` und `dev-deploy.sh` übernehmen `compose.recordings.yaml` nicht; Riegel (c) schlägt an, wenn der Aufnahmeordner von produktiv beschreibbar eingehängt ist | Tests der Skripte (`scripts/env/refresh.test.sh`, `dev-deploy.test.sh`) |
| | Regel aus dem Testbetrieb ruht nach 48 Stunden | G |
| | «Nur im Heimnetz»: Aufnehmen, Sehen und Abspielen von aussen 404; eine später eingeschränkte Quelle gilt auch für ältere Aufnahmen ihrer Sender | V |
| | Abrufe von Playlist, Segment und Bild, die eine andere Website auslöst: 404 | V |
| | Sitzungen der Wiedergabe enden bei Abmelden, Profilwechsel, Entzug des Geräts, Tageslimit, Löschen | G |
| | ffmpeg und ffprobe für Aufnahmen: nur Pipe, eigene Startfunktion; kein Lauf über den Start der Bibliothek | G |
| | Schutzgrenzen: 500 geplante, 100 Regeln, 12 Stunden | G, V |
| | Kein Fehlertext des Empfangs in Antworten, Logs oder Gründen | G |

## 19. Risiken, Einschränkungen, Annahmen

### 19.1 Risiken

| Risiko | Wirkung | Gegenmittel |
|---|---|---|
| Programmdaten ohne Folgenangaben | Serienregeln nehmen Wiederholungen mehrfach auf («bei Zweifel aufnehmen»); das Kontingent füllt sich | So verlangt (DVR-003). Untertitel und der Schlüssel aus dem Abgleich helfen; die Speicheranzeige warnt; nichts wird von selbst gelöscht |
| Programmdaten selten aktualisiert (alle 12 h) | Kurzfristige Verschiebungen und Überziehungen kommen zu spät an | Nachlauf von fünf Minuten; der Betreiber kann den vorhandenen Zeitplan verkürzen; so im Auftrag benannt |
| Zugang mit einem Platz | Während einer Aufnahme ist auf diesem Zugang kein anderer Sender schaubar | Gewollt (DVR-001, Variante B); die Meldung nennt den laufenden Sender; Hinweis in der Anleitung |
| Tote Quelle hält einen Platz | Eine laufende Aufnahme, deren Quelle ausfällt, hält ihren Platz bis zum Fensterende (längstens 12 Stunden) | Entschieden (O-8); ein berechtigtes Profil kann beenden; die Verwaltung sieht die Lage; Alternative in 21.2 |
| Keine Obergrenze gleichzeitiger Aufnahmen je Konto | Ein Konto kann alle Plätze eines Zugangs belegen und sein Kontingent mehrfach überschreiten | Entschieden (O-9); Hebel des Betreibers sind Fernsehrecht und Kontingent; die Reserve der Platte bleibt; Alternative in 21.2 |
| Eingriff in `live` (Mitschnitt, Dauerversuch, Signal, Schonfrist) | Berührt den Kern des Fernsehens, Rang 1 der Prioritäten | Eigenes Paket 4a mit kleinster Fläche; vorhandene Tests des Empfangs bleiben unverändert grün; eigenes Review durch die Architektur vor dem Commit |
| Eingriff in den Transcoder (Sitzung, Argumente, Playlist) | Wiedergabe der Bibliothek | Eigene Argumentliste und eigene Playlist für Aufnahmen; vorhandene Tests des Transcoders als Pflichtnachweis (11.6) |
| Zweiter Sitzungsdienst für die Wiedergabe | Eine Stelle, an der Sitzungen enden müssen, wird vergessen; ein Limit wird umgangen | Gemeinsamer Verteiler «Sitzungen beenden» als erster Schritt; Tests je Anlass (18) |
| Wandlung aus Index und Pipe ist neu | Bild-Ton-Versatz, falsche Segmentzeiten, Hänger am Ende einer laufenden Aufnahme | Gezielte ffmpeg-Tests an kurzen erzeugten Aufnahmen (19.3); die Form Original braucht kein ffmpeg und bleibt als Weg für die Android-Apps |
| Aufnahmeordner auf einem Netzlaufwerk hängt | Nähte in Aufnahmen | Entkopplung über zwei Goroutinen und einen festen Zwischenpuffer (5.5): nur die betroffene Aufnahme verliert Zeit; Meldung an den Betreiber |
| Aufnahmeordner auf der Platte von Konfiguration oder Cache | Volle Aufnahmen treffen den Server | Warnung in der Verwaltung (6.1), Reserve von 2 GiB |
| Kopie von produktiv | Aufnahmen auf test oder dev, Schreiben in den Ordner von produktiv | Herkunftsmarke an jeder Stelle, Ordnermarke, Skripte (17.2) |
| Kinderprofile sehen kaum Aufnahmen | Viele Sendungen haben keinen Treffer und damit keine Freigabe | Gewollt (DVR-006); Korrektur von Hand durch ein berechtigtes Profil setzt eine Freigabe |
| Das Mockup fehlte (erledigt: V3 liegt seit dem 20. Dezember 2026 vor, 14.1); es zeigt nicht alle Zustände | Zustände, Gründe und Hinweise, die das Mockup nicht zeigt, könnten im Bau je Client verschieden entstehen | 14.10 nennt, wie die fehlenden Zustände abgeleitet werden. Die Ergänzung zum Mockup unter `docs/planning/mockups/32-aufnahmen/ergaenzung/` zeichnet sie für alle drei Clients; Marco hat sie am 20. Dezember 2026 freigegeben (14.10, E-M9 bis E-M21) |
| Auf dem Handy ersetzt im Fernsehen die Leiste «Fernsehen», «Programm», «Aufnahmen» die Unterleiste der App (E-M2, 14.8) | Im Fernsehen sind die Hauptziele der App nur über Zurück erreichbar; wer von dort zu «Start» oder «Suche» will, braucht einen Schritt mehr | Von Marco mit der Ergänzung angenommen (21.5), ab 700 dp als Seitenspalte (E-M12); Zurück führt immer dorthin, woher das Fernsehen geöffnet wurde |
| Die Fernsehseiten beider Apps werden umgebaut (E-M2; auf dem TV zwei Seiten und «Rechts» in die Senderzeile, E-M16, E-M17) | Ein bestehendes Verhalten (sofort der letzte Sender, auf dem TV «Rechts» zum Programmführer) entfällt; Fehler treffen das Fernsehen der Apps, Rang 1 der Prioritäten | Eigener Schritt in Paket 7 mit eigener Prüfung; die betroffenen Tests werden bewusst angepasst (20.2), die übrigen Tests des Fernsehens bleiben unverändert grün |

### 19.2 Bekannte Einschränkungen

- Aufgenommen wird das erste Programm einer Quelle, ohne fremde Tabellen. HLS-Quellen in fMP4 verlieren schon
  vor dem Ring Untertitel und Datenströme. Verschlüsselte Sender lassen sich nicht aufnehmen.
- Im Browser gibt es für Aufnahmen in der ersten Fassung keine DVB-Untertitel und keinen Teletext.
- Einzelaufnahmen und Serienregeln lassen sich nur aus Sendungen anlegen, die der Programmführer zeigt
  (höchstens 7 Tage voraus, E-M24). Eine Serienregel plant nur 48 Stunden voraus und mit jedem Lauf der
  Programmdaten weiter; das Kennzeichen «Serie wird aufgenommen» steht auch an späteren Sendungen der Serie.
- Eine Sendung, deren Fenster länger als 12 Stunden wäre, lässt sich nicht aufnehmen.
- Ob eine Sendung zu einer Serie gehört, entscheiden die Programmdaten (Kennung oder Titel). Die Kennungen der
  Metadaten-Dienste helfen beim Vergleich der Folgen, nicht bei der Zugehörigkeit: Eine künftige Sendung hat
  noch keine. Schreibt ein Anbieter denselben Serientitel verschieden, erkennt die Regel die Sendung nicht.
- Ein Profil mit Altersgrenze sieht seine eigene Bestellung erst, wenn ihre Freigabe bekannt und erlaubt ist,
  und kann sie bis dahin nicht absagen (O-4).
- Ein Wechsel des Aufnahmeordners mit Bestand verlangt, dass der Betreiber die Dateien selbst verschiebt (6.7).
- Die Ordnermarke schützt den Speicher von produktiv nur, wo sie zu sehen ist. Hängt jemand auf einer Kopie
  bewusst nur einen **Unterordner** dieses Speichers unter einem anderen Pfad ein, liegt die Marke über dem
  Einhängepunkt, und ein leerer Ordner darin liesse sich als eigener Speicher festlegen. Weder die Marke noch
  die Riegel der Skripte fangen das (Nachprüfung der Sicherheit zu Paket 2); die Skripte erkennen den Ordner von
  produktiv nur am Host-Pfad und am Ziel `/recordings`.
- Schreibt der Server die Einstellung des Aufnahmeordners und scheitert genau der Abschluss in der Datenbank,
  nachdem die Marke angelegt ist, bleibt eine Marke mit einer Kennung liegen, die der Server nicht kennt. Der
  Ordner gilt dann als fremd, bis der Betreiber die Marke von Hand entfernt. Der Server löscht nie eine Marke.
- Liefert eine Programmquelle Zeiten ohne Zone, ist die doppelte Stunde bei der Umstellung auf Winterzeit
  mehrdeutig; das ist heute schon so (Leser der Programmdaten) und trifft dann auch Aufnahmen dieser Stunde.
- Das Tageslimit hängt wie bei der Bibliothek an den Zeiten, die der Client meldet. Ein eigens gebauter Client,
  der zu kleine Zeiten meldet, kann es unterlaufen; die Meldepflicht (11.1) schliesst nur das Weglassen der
  Meldungen aus.
- Die Belegung des Kontingents ist bei laufenden Aufnahmen bis zu 10 s alt.
- Die Herkunftsmarke unterscheidet «produktiv» und «Testbetrieb», nicht einzelne Installationen: Eine Kopie
  von einer Testinstanz auf eine andere führte deren Aufnahmen aus. Die Skripte kopieren nur von produktiv.
- Ein gestörter Empfang einer Aufnahme versucht es hinter den Zuschauern seines Zugangs: Solange dort
  Zuschauer starten, entfallen seine Versuche, und die Aufnahme bleibt länger gestört (K32-T-56).
- Die Schonfrist gilt je Zugang, nicht je Platz: Auch ein eben frei gewordener Platz eines anderen Senders
  hält eine wartende Aufnahme bis zu 2 s auf.
- Von mehreren Änderungen der Programmtabellen, die der Mitschnitt noch nicht gelesen hat, kommt nur die letzte
  bei ihm an.
- App-Fassungen vor diesem Release kennen keine Aufnahmen.
- Keine Vorschaubilder beim Spulen, kein Herunterladen aufs Gerät, kein «als gesehen markieren», keine
  Zuordnung und kein Löschen für eine ganze Serie auf einmal (E-M6), kein Bild aus dem Video (E-M8).
- Der Filter «Sendungen» fasst alles ohne Treffer zusammen; Dokumentationen und Sport lassen sich nicht eigens
  filtern (E-M3).
- Der Filter nach Art (V-3) ordnet eine Gruppe nach ihrer Kopf-Folge (K32-T-55). Eine Serie aus den
  Programmdaten, deren Folgen keinen Treffer bei den Metadaten-Diensten haben, steht darum unter «Sendungen»,
  nicht unter «Serien», obwohl ihre Karte «n Folgen» zeigt.

### 19.3 Annahmen, die nicht praktisch geprüft sind

Alle [A]. Hinter jeder steht, wie sie im Bau geklärt wird, oder dass sie eine Annahme bleibt, weil der Auftrag
Messungen ausschliesst.

| # | Annahme | Klärung |
|---|---|---|
| 1 | ffmpeg, über die Pipe ab einem Einstiegspunkt mit Tabellen davor gespeist, beginnt mit einem Schlüsselbild, ohne Tonversatz, und die Segmentzeit entspricht der Zeit des Index | F: ohne `-copyts` **widerlegt** (der Tonvorlauf verschiebt die Segmentzeit), mit `-copyts` und Anker geklärt (11.6, Nachtrag): Der Lauf beginnt mit einem Schlüsselbild, die Segmentzeit folgt dem Index bis auf die Schwankung zwischen Bildzeit und Programmuhr (im Test mit festem Multiplex rund 430 ms je Segment, läuft nicht auf). **Annahme bleibt:** Diese Schwankung liegt bei echten Sendern unter 2 s |
| 2 | Zwei Läufe nacheinander innerhalb eines Abschnitts ergeben an der Grenze eine fehlerfreie Wiedergabe und passen zum selben Kopf | F: geklärt mit Schnittzeiten aus der Bildzeit der Einstiegspunkte (11.6, Nachtrag): gleiche Bilder je Segment in zwei Läufen, auch wenn der Index bis ±800 ms neben der Bildzeit liegt; der Ton des späteren Laufs überlappt um bis zu 300 ms. Annahme wie Zeile 1 |
| 3 | Über eine Naht spielt die Wiedergabe mit Diskontinuität und neuem Kopf weiter | F; im Browser W mit hls.js |
| 4 | Ein Überlauf der Stromzeit (33 Bit) innerhalb eines Abschnitts stört weder die Form Original noch die Wandlung | F mit erzeugtem Strom |
| 5 | Ton, der erst spät im Strom beginnt (AC-3), stört den Start über die Pipe nicht | F |
| 6 | Die Wahl der Spuren über die PID wirkt auch nach einem Wechsel der Programmtabelle | F |
| 7 | ffprobe liefert über die Pipe aus den ersten Megabyte eine brauchbare Probe | F |
| 8 | hls.js spielt eine `EVENT`-Playlist mit `EXT-X-START` vom Anfang und folgt dem Wechsel zum Ende | W (Playwright mit erzeugter Aufnahme) |
| 9 | Media3 spielt die Form Original (MPEG-TS-Segmente mit Diskontinuitäten, `EVENT`) mit allen Spuren | E; was der Emulator nicht zeigt (Hardware-Decoder einzelner Geräte), bleibt **nicht geprüft** bis zur Abnahme am Gerät |
| 10 | Die Entflechtung arbeitet mit jedem Hardware-Weg des Transcoders | F auf dem Software-Weg; Hardware-Wege **nicht geprüft** bis zur Abnahme auf dev |
| 11 | Die Grenze von 1 GiB für den Adressraum reicht bei Aufnahmen für Läufe, die das Bild kopieren und nur den Ton wandeln | F; kodierende Läufe haben die Grenze nach dem Entscheid vom 15. Dezember 2026 nicht (11.6) |
| 12 | Der Abschluss eines Segments am Ende einer laufenden Aufnahme verlangt keinen Folgepunkt, den es noch nicht gibt (sonst gilt «Lauf endet an der bekannten Grenze», 11.3) | F |
| 13 | Einstiegspunkte liegen dichter als 10 s (feste Zieldauer der Playlist, 11.2) | bleibt Annahme; liegt einer weiter, verletzt die Playlist ihre Zieldauer, und Player können stocken |
| 14 | Die Platte des Aufnahmeordners schreibt samt `Sync` so schnell, dass der Zwischenpuffer von 16 MiB nicht überläuft | bleibt Annahme; ein Überlauf ist eine Naht, kein Schaden am Fernsehen |
| 15 | Anbieter dulden einen Verbindungsversuch je 30 s über Stunden | bleibt Annahme; bereitgehaltene Sender versuchen es heute alle 60 s |
| 16 | 2 s Schonfrist genügen, damit ein umschaltender Zuschauer seinen Platz behält | G mit gesteuerter Zeit für die Regel; der Wert bleibt Annahme |
| 17 | Eine Aufnahme belastet den Server nur wenig (5.6) | bleibt Annahme |
| 18 | Das Nachführen der Datenbank alle 10 s je laufender Aufnahme stört die eine Schreibverbindung nicht | bleibt Annahme |
| 19 | Der Planer beginnt eine Aufnahme auf rund eine Sekunde genau | bleibt Annahme |

## 20. Bauplan

Paket 1 ist dieses Konzept. Die Pakete 2 bis 9 folgen dem Auftrag (Abschnitt 11). Nach der Architekturprüfung
sind die Pakete 3, 4 und 5 geteilt (jedes war für einen Lauf zu gross), und einzelne Inhalte sind aus technischen
Gründen verschoben (20.3). Keine Vorgabe entfällt.

### 20.1 Ablauf

- **Freigabe.** Der Auftrag verlangt vor dem Bau die Freigabe dieses Konzepts. Marcos Wort vom 19. Dezember
  2026 («Mache einfach weiter und folge den Empfehlungen. Du bist autonom.») wird so gelesen: Der Bau der
  Server-Pakete darf auf einem eigenen Zweig beginnen, lokal und umkehrbar. Die Freigabe des Konzepts und der
  Entscheide aus 21.2 durch Marco steht aus; ändert er einen Entscheid, wird das Gebaute angepasst.
- **Ein Zweig** `claude/aufnahmen` für den ganzen Bau, abgezweigt vom Konzeptzweig. Kein Merge nach `main`,
  kein Tag, kein Release, nichts auf produktiv oder test ohne Marcos ausdrückliches Wort [M 12].
- **Je Paket** [M 12]: gezielte Tests (Stufe 1: `task check:fast` und die Tests, die das Paket anfasst), ein
  unabhängiges Review (nie durch den, der gebaut hat), Befunde beheben, Dokumentation und
  `docs/dev/CURRENT_STATUS.md` nachführen, ein nachvollziehbarer Commit (oder wenige), Meldung.
- **Vertrag zuerst:** Jedes Paket, das Operationen bringt, beginnt mit `api/openapi.yaml` und `task gen` als
  eigenem Commit (Lehre aus Konzept 31).
- **Migrationen:** Jedes Paket mit Migration friert seinen Datenbankstand in `testdata/db/` ein (Regel 5).
- **Push und volle Prüfung** [Abweichung vom Auftrag, begründet]: Der Auftrag nennt «Push gemäss
  Projektworkflow» je Paket. Der Projektworkflow (Marcos Regel «erst fertig, dann CI») sieht `task ci`, Push
  und die CI des Pull Requests einmal auf dem fertigen Zweig vor, nach seiner Freigabe auf dev; der Auftrag
  selbst verbietet wiederholte volle Läufe (Abschnitt 10). Die Pakete werden darum lokal committet; gepusht wird
  auf Marcos Wort.
- **dev:** Der Zweig geht vor dem Merge auf dev, **auf Marcos Wort**: dev hält derzeit seinen Stand des
  Fernsehens, und ein Zweigwechsel ersetzt dort die Daten.
- Höchstens drei Executor gleichzeitig; schwere Läufe nur über die Task-Ziele; Gradle nie in zwei Bahnen.

### 20.2 Pakete

Reihenfolge der Ausführung: 2, 4a, 3a, 3b, 4b, 4c, 5a, 5b, 5c, 8 (Server-Teil); 6 und 7 auf Marcos Bauauftrag, mit
6 auch die Oberfläche von 8 (Reiter «Aufnahmen» der Statistik); 9 zum Schluss. Voraussetzung für die Pakete 6 und 7
ist, dass die Ergänzung zum Mockup (`docs/planning/mockups/32-aufnahmen/ergaenzung/`) vorliegt und von Marco
freigegeben ist; das ist seit dem 20. Dezember 2026 erfüllt (14.10, E-M9 bis E-M22). Am 20. Dezember 2026 hat Marco
den Bauauftrag für die Pakete 6 und 7 erteilt: lokal auf dem Zweig `claude/aufnahmen`, ohne Push, ohne Pull
Request, ohne `task ci`, ohne Einspielen auf dev. **Nachtrag vom 22. Dezember 2026:** Die Pakete 2 bis 8 sind
gebaut und liefen auf dev, Marco hat den Stand abgenommen; damit sind auch `task ci`, Push, Pull Request und
Merge beauftragt. Paket 9 (Abschluss) umfasst Anleitung, Benutzerdokumentation, Nachträge und den
[Abschlussbericht](abschlussbericht.md). Gemeinsame Bausteine der Oberflächen werden herausgelöst, wo es sinnvoll
ist, statt kopiert (Marcos Antwort vom selben Tag); die Liste steht in den Bauaufträgen. 4a kommt früh, weil es den
Kern des Fernsehens berührt (Rang 1) und nichts von den Aufnahmen voraussetzt.

| # | Paket | Inhalt | Ergebnis | Vorgaben |
|---|---|---|---|---|
| 2 | **Speicher** | Migration (Kontoschlüssel, Kontingent je Konto, Einstellungen); `recording/store`: Ordnerprüfung, Marke, Kontoordner, freier Platz; Gegenprüfung in `library.ValidateNewRoot`; Operationen der Verwaltung für Ordner und Kontingente (Belegung, Zahl der Aufnahmen und Regeln kommen mit 3b dazu, unbekannte Dateien mit 4c); `deploy/compose.recordings.yaml` und Installationsanleitung; Klasse `marked` im Wächter des Testbetriebs, Einträge in `sites.txt` mit `TestSandboxRecording…`, Regel 13 in CLAUDE.md; `refresh.sh` und `dev-deploy.sh` | Der Betreiber legt Ordner und Kontingente über die Schnittstelle fest | DVR-015, DVR-002 (Einstellen), Auftrag 8 |
| 4a | **Mitschnitt** | Nur `live`: Mitschnitt mit eigener Lesefunktion und Endgrund, Zähler am Empfang, Dauerversuch für Empfänge mit Mitschnitt, Platz bleibt gehalten, Signal «Platz verfügbar», Schonfrist, kein Nachlauf nach reiner Aufnahme, Art «Aufnahme» in der Übersicht. Eigenes Review durch die Architektur; die vorhandenen Tests des Empfangs bleiben unverändert grün | Ein Test-Verbraucher liest einen Empfang über Störungen hinweg mit | DVR-001, DVR-012 (Empfang) |
| 3a | **Programmdaten** | Leser behält Folgenangaben, Migration der Spalten, Rückruf nach jedem Lauf | Folgenangaben stehen in der Datenbank | DVR-003 (Grundlage), DVR-011 (Grundlage) |
| 3b | **Planung** | Tabellen `recordings` und `recording_rules`; Planer mit austauschbarer Uhr, Zustände, Neustart, Herkunft; Einzelaufnahme, Sofortaufnahme, Serienregeln, Folgenschlüssel; Nachziehen nach den Programmdaten; Rechte und Sichtbarkeit an allen Operationen; Zulassung nach Kontingent; `getLiveRecordingStorage` mit der Rechteprüfung aus 9.1 und Belegung in den Operationen der Verwaltung; Kennzeichen im Programmführer (im Handler); Löschen von Profil und Konto (Zeilen, Kette der Rückrufe). Die Engine ist hier eine Schnittstelle mit Attrappe | Pläne entstehen, verschieben sich mit den Programmdaten und überstehen Neustarts | DVR-002 (Zulassung), DVR-003, DVR-004, DVR-005, DVR-006 (Regel), DVR-011, DVR-014, DVR-018 |
| 4b | **Schreiber** | Zwei Goroutinen je Aufnahme, Datei, Index, Nähte, fehlende Sendezeit, Warten, Fortsetzen nach Neustart mit Prüfung des Index, Endzustände | Eine geplante Aufnahme liegt als Datei im Kontoordner, mit ehrlichem Zustand | DVR-001, DVR-007, DVR-010, DVR-012 |
| 4c | **Löschen, Abgleich, Verlauf, Meldungen** | Löschen mit Löschliste, Abgleich mit dem Dateisystem (samt «unbekannte Dateien» in der Verwaltung), Verlaufstabelle, Meldungen samt Migration, Dateien beim Löschen eines Kontos | Löschen ist sicher, Probleme werden gemeldet, der Verlauf läuft | DVR-016, DVR-002 (Meldungen), DVR-019 (Grundlage) |
| 5a | **Metadaten** | Abgleich als Job mit Eindeutigkeitsregel (`metadata` liefert das Ergebnis, `recording` schreibt), Bilder, Bildroute, Korrektur, Altersfreigabe | Aufnahmen haben Bilder und Freigabe | DVR-006, DVR-008, DVR-009 |
| 5b | **Wiedergabe Original** | Verteiler «Sitzungen beenden»; Sitzungsdienst, Entscheid, Stromzählung in drei Richtungen, Fortschritt, gespielte Zeit im Tageslimit, Meldepflicht; Probe über die Pipe; Playlist aus dem Index, auch für laufende Aufnahmen | Aufnahmen sind in der Form Original abspielbar | DVR-009, DVR-013 |
| 5c | **Wiedergabe Wandlung** | Quelle «Aufnahme» im Transcoder (11.6), eigene Startfunktion, Entflechtung; gezielte ffmpeg-Tests zu den Annahmen 19.3 | Aufnahmen sind im Browser abspielbar | DVR-013 |
| 6 | **Web-App** | Voraussetzung erfüllt: Die Ergänzung zum Mockup ist seit dem 20. Dezember 2026 von Marco freigegeben (14.10). Erster Schritt, eigener Commit mit eigener Prüfung: die Vertragsergänzungen V-1 bis V-6 im Server (13.4: `api/openapi.yaml`, `task gen`, Handler, Vertragstest, Prüfung der Verträglichkeit). Danach nach Mockup, Ergänzung und 14.10 (E-M1 bis E-M21): Navigation, Aufnahmebereich auf «Fernsehen», Aufnahmeknopf in der Senderzeile, Seiten unter `/tv/recordings` mit Reitern, Filter und Suche, Einzelheiten ohne Freigabe im Kopf (E-M10) und Serie, Dialoge samt «Serie aufnehmen» mit der laufenden Folge (E-M11), Auswahl und Kennzeichen im Programmführer mit `canEdit` (V-6), ohne Aufnahmeordner unverändert (E-M9), Knopf und Indikator im Live-Player, Wiedergabe, Korrektur, Reiter «Aufnahmen» der Verwaltung, Hinweis im Dialog «Konto löschen». Aufwand: **gross** | Volle Funktion im Browser | DVR-017, Auftrag 6 |
| 7 | **Android-Handy und Android-TV** | Voraussetzung erfüllt: Die Ergänzung zum Mockup ist seit dem 20. Dezember 2026 von Marco freigegeben (14.10). Umbau der zwei Fernsehseiten (E-M2): «Fernsehen» ohne Live-Bild mit Senderliste und Aufnahmebereich, der zuletzt gesehene Sender in der Liste; Handy mit der Leiste «Fernsehen», «Programm», «Aufnahmen», ab 700 dp als Seitenspalte (E-M12), Kurzzeile über der Liste (E-M13), Live-Bild über der Liste (E-M14); TV in zwei Seiten, Liste mit Leiste und Live-Bild ohne (E-M17), «Rechts» in die Senderzeile (E-M16), Zurück zu Start (E-M18), Eintrag «Aufnahmen» in der Leiste mit Reihen in der Reihenfolge des Aufnahmebereichs (E-M15), Knopf «Aufnahmen» im Programmführer (E-M19), Knopf «Aufnehmen» in der Senderliste über dem Bild (E-M20), Menütaste oder langes OK an Karten und Zeilen (E-M21), auf der Seite «Aufnahmen» Filter ohne Suche (E-M22). Dazu dieselben Funktionen wie im Web in beiden Apps (14.8, 14.9), samt E-M9, E-M10, E-M11 und V-6, Wiedergabe über Media3, Meldungen, neue App-Fassungen; keine Statistik und keine Verwaltung (E-M7). Aufwand: **gross** | Volle Funktion in beiden Apps | DVR-017 |
| 8 | **Statistik** | Auswertung des Verlaufs, Abschnitt `recordings` in `getStats` (Server-Teil); Abschnitt in der Oberfläche als Reiter «Aufnahmen» der Statistik, nur Web (16, E-M7), wartet mit Paket 6 auf Marcos Bauauftrag | Der Betreiber sieht die Nutzung | DVR-019 |
| 9 | **Abschluss** | Unabhängige Reviews (Architektur, Sicherheit, Code, Oberflächen), Prüfung jeder Vorgabe gegen Abschnitt 18, Dokumentation (Installation, Benutzer, HANDOVER, Verträglichkeit, Umgebungen), übrige Regeln in CLAUDE.md (22), ADR 0062 auf «angenommen», `task ci`, Abschlussbericht nach Abschnitt 13 des Auftrags | Abnahme | alle |

Tests, die sich mit Marcos Entscheiden ändern (bewusst angepasst, nicht übersprungen):

- **E-M1, Programmführer:** `web/e2e/tv.spec.ts` (Enter auf einer Zelle schaut heute sofort, im Führer über dem Bild
  und auf der Seite des Führers; neu öffnet Enter die Auswahl, ein zweites Enter schaut);
  `android/app-tv/src/test/kotlin/com/slouchcat/app/tv/livetv/LiveTvGuideScreenTest.kt`
  (`theKeysOfTheGuideAndOkWatchesTheChannel`). Auf dem Handy wird die Tafel nur ergänzt;
  `android/app-mobile/src/test/kotlin/com/slouchcat/app/mobile/livetv/LiveTvGuideScreenTest.kt` bekommt neue Fälle.
- **E-M2, Fernsehseiten der Apps:** Handy `LiveTvFeatureTest.kt` (`theEntryOpensTheFirstChannelAndBackLeaves`)
  und `LiveTvViewModelTest.kt` (gemerkter Sender startet beim Öffnen) unter
  `android/app-mobile/src/test/kotlin/com/slouchcat/app/mobile/livetv/`; TV `LiveTvScreenTest.kt`
  (`theEntrySitsBeforeTheRadioAndPlaysTheFirstChannel`), `LiveTvViewModelTest.kt`
  (`theChannelWatchedLastPlaysFirstElseTheSmallestNumber`, `aRememberedChannelStartsAndAnUnknownOneIsIgnored`,
  `theReturnPlaysTheChannelZappedToLast`), `LiveTvListScreenTest.kt` (`theEntryPlaysTheChannelWatchedLastAtOnce`,
  `withoutAChannelWatchedLastTheSmallestNumberPlaysAndIsRemembered`) und `LiveTvGuideScreenTest.kt` (Weg zum
  Führer) unter `android/app-tv/src/test/kotlin/com/slouchcat/app/tv/livetv/`.
- **E-M4, Senderzeile:** In Web und Handy ändert sich keine vorhandene Prüfung (`web/e2e/tv.spec.ts`,
  `Favorites.test.tsx`, `LiveTvPage.test.tsx`, `LiveTvListScreenTest.kt` der Handy-App); neue Fälle belegen den
  zweiten Druck nach rechts und die unveränderte Tabulatorfolge (14.2).
- **E-M21, langes OK auf der Senderzeile des TV:** Heute setzt das lange OK den Stern
  (`okHeldSetsTheStarAndTheGroupFavoritesShowsIt` in `LiveTvListScreenTest.kt` der TV-App). Auf der Senderzeile
  der Fernsehseite öffnet es neu das Menü «Schauen», «Favorit», «Aufnehmen», «Programmführer»; der Fall wird
  dafür umgeschrieben.
- **E-M16, «Rechts» auf der Senderzeile des TV:** Heute öffnet «Rechts» auf einer Zeile den Programmführer
  (`LiveTvListScreen.kt`, Tasten `DirectionRight` und `Info`); belegt in `LiveTvGuideScreenTest.kt`
  (`theListShowsNowAndNextAndRightOpensTheGuideAtTheLine`) unter
  `android/app-tv/src/test/kotlin/com/slouchcat/app/tv/livetv/`. Auf der Senderzeile der Fernsehseite geht
  «Rechts» neu zum Stern und zu «Aufnehmen»; der Fall wird dafür umgeschrieben. Die Senderliste über dem
  Live-Bild behält «Rechts» zum Programmführer (Tastenmodell aus Konzept 31, 11.5, E-M20) [A].
- **E-M17, geteilte Fernsehseite des TV:** Die Fälle, in denen «Fernsehen» heute als eine Seite ohne Leiste
  sofort spielt und Zurück die Leiste wieder zeigt, in `LiveTvScreenTest.kt` (etwa
  `theEntrySitsBeforeTheRadioAndPlaysTheFirstChannel`, `aProfileWithoutTheRightGetsItsMessageWithoutRetry`,
  `whileTheListLoadsTheHintComesAfterASecondAndBackLeaves`) und `LiveTvListScreenTest.kt` der TV-App: neu öffnet
  «Fernsehen» die Liste im Rahmen der Shell, OK auf einem Sender die Seite des Live-Bilds, Zurück von dort die
  Liste. Die Fälle zu E-M2 oben überschneiden sich damit.
- **E-M10:** Das Herauslösen von `ProfileSettingsUiState.ratingLabel` in einen gemeinsamen Helfer der Handy-App
  entfällt; keine vorhandene Prüfung ändert sich.

### 20.3 Verschiebungen gegenüber dem Auftrag

1. **Zulassung nach Kontingent in Paket 3b statt 2:** Sie rechnet über die Tabelle der Aufnahmen, die erst mit
   der Planung entsteht. Paket 2 bringt Ordner, Marke und das Einstellen der Kontingente.
2. **Verlaufstabelle in Paket 4c statt 8:** Sie muss von der ersten Aufnahme an geführt werden, sonst fehlt
   Verlauf. Paket 8 bringt die Auswertung.
3. **Oberfläche der Verwaltung in Paket 6 statt 2:** Sie folgt dem Mockup (14.7). Paket 2 bringt die
   Operationen; bis Paket 6 lässt sich über die Schnittstelle einstellen.
4. **Rechte und Altersregel schon in Paket 3b:** Keine Operation für Zuschauer geht ohne sie in den Zweig. Die
   Freigabe selbst kommt mit dem Abgleich in Paket 5a; bis dahin ist jede Aufnahme für Profile mit Altersgrenze
   unsichtbar (die sichere Seite).
5. **Meldungen in Paket 4c:** Sie hängen an den Endzuständen.
6. **Regel 13 in CLAUDE.md schon in Paket 2:** Die neue Klasse im Wächter des Testbetriebs und die Regel gehören
   in denselben Commit.

Die Pakete 2 bis 5c und 8 (Server-Teil) hängen nicht vom Mockup ab. Für die Pakete 6 und 7 liegen Mockup,
freigegebene Ergänzung und Marcos Bauauftrag vom 20. Dezember 2026 vor (20.2). Gebaut und auf dev abgenommen
sind sie seit dem 22. Dezember 2026.

Fassungen: gebaut als Server und Vertrag 1.60.0, ausgeliefert wird mit 1.61.0. Die Handy-App und die TV-App bekommen mit Paket 7 je eine neue Fassung;
Nummern legt der Bau fest.

## 21. Entscheide und offene Punkte

### 21.1 Offen: braucht Marco

Nichts. O-1 (das Mockup) ist erledigt: Es liegt seit dem 20. Dezember 2026 vor, und Marco hat die Fragen dazu
entschieden (21.4). Erledigt ist auch die Freigabe der Ergänzung zum Mockup samt ihren Weichen (E-M9 bis E-M21,
21.4). Die Vorschläge zur Bedienung, die er nicht einzeln entschieden hat, stehen gesammelt in 21.5; er hat sie
mit der Freigabe der Ergänzung angenommen. Den Bauauftrag für die Pakete 6 und 7 hat er am 20. Dezember 2026
erteilt (20.2). Am 22. Dezember 2026 hat er den Stand auf dev abgenommen und Merge und Prüfung beauftragt. Sein
Wort braucht noch das Release (Tag und Freigabe-Lauf). Ohne Nachweis sind die Wiedergabe an einem Gerät oder
Emulator und die übrigen Grenzen im [Abschlussbericht](abschlussbericht.md), Abschnitte 4 und 5.

### 21.2 Auf Marcos Wort nach Empfehlung entschieden

Marco am 19. Dezember 2026: «Mache einfach weiter und folge den Empfehlungen.» Jede dieser Fragen ist eine
Produktentscheidung, die der Auftrag offen lässt oder bei der zwei seiner Sätze gegeneinander stehen.
Entschieden ist jeweils die Empfehlung, **von Marco nicht einzeln bestätigt** (auch nicht mit der Abnahme vom
22. Dezember 2026); die Alternative steht dabei,
damit er sie mit einem Wort wählen kann. O-8 bis O-14 sind nach der unabhängigen Prüfung dazugekommen.

| Nr. | Frage | Entschieden (Empfehlung) | Alternative | Grund |
|---|---|---|---|---|
| O-2 | Wechsel des Aufnahmeordners, wenn es Aufnahmen gibt | Nur Wiederverknüpfen: Der Betreiber verschiebt selbst, der Server prüft die Marke (6.7) | Der Server verschiebt die Dateien (Sonderfunktion, nicht gebaut) | Einfach und ohne Risiko für vorhandene Dateien; Muster des Wurzelwechsels. DVR-015 verlangt für die Sonderfunktion Marcos Entscheid |
| O-3 | Aufnahmen im Testbetrieb | Herkunftsmarke und Ordnermarke: Was von produktiv kopiert ist, läuft nie; selbst Angelegtes läuft in einem eigenen Ordner (17.2) | Aufnahmen im Testbetrieb ganz sperren | Schützt, was der Auftrag verlangt, und lässt die Abnahme auf dev zu; lockert den Entscheid vom 14. Dezember nicht |
| O-4 | Profil mit Altersgrenze nimmt eine Sendung ohne bekannte Freigabe auf | Streng: für dieses Profil unsichtbar, in jedem Zustand, bis die Freigabe bekannt und erlaubt ist. **Preis:** Das Profil sieht seine eigene Bestellung so lange nicht, hat keinen Indikator und kann sie nicht absagen; das schränkt DVR-005 und DVR-014 für diese Profile ein (9.3) | Das anlegende Profil sieht seinen eigenen Auftrag (Sender, Zeit, Sendungstitel, Zustand) immer und darf ihn absagen und beenden; nur Inhalt, Bilder und Metadaten folgen der Altersregel. Hält DVR-005 und DVR-014 ganz ein, zeigt dem Profil aber eine Aufnahme ohne erlaubte Freigabe | DVR-006 nennt keine Ausnahme, und «nicht sichtbar heisst 404» gilt in SlouchCat vor jedem Recht. Der Auftrag lässt den Zusammenstoss offen |
| O-5 | Konto wird gelöscht | Seine Aufnahmen werden gelöscht; der Dialog nennt Zahl und Grösse (9.4) | Aufnahmen bleiben als Dateien liegen | Ein gelöschtes Konto hinterlässt keine Daten, wie bei allem anderen in SlouchCat |
| O-6 | Fernsehrecht eines Kontos wird entzogen | Dateien bleiben; laufende Aufnahmen enden, geplante beginnen nicht, Regeln ruhen (9.4) | Schon geplante Aufnahmen laufen noch | Ohne Recht darf das Konto keinen Platz beim Anbieter mehr belegen |
| O-7 | Sender einer Quelle «Nur im Heimnetz» | Die Eigenschaft gilt auch für Aufnahmen des Senders, im strengeren Stand (9.5) | Aufnahmen sind überall abspielbar | Sonst liesse sich die Einschränkung mit einer Aufnahme umgehen (Auftrag 8: «Bestehende Netzwerkfreigaben respektieren») |
| O-8 | Quelle einer laufenden Aufnahme fällt aus | Die Aufnahme behält ihren Platz beim Anbieter bis zum Ende ihres Fensters und versucht es alle 30 s (5.2, 5.4). **Preis:** Bei einem toten Sender ist der Platz bis dahin belegt; ein berechtigtes Profil kann die Aufnahme beenden | Der Platz wird zwischen den Versuchen frei; nimmt ihn ein Zuschauer, kann die Aufnahme nicht weiter | DVR-001: «Laufende Aufnahmen dürfen nicht zugunsten neuer Zuschauer unterbrochen werden»; DVR-012: bis zum geplanten Ende fortsetzen |
| O-9 | Obergrenze gleichzeitiger Aufnahmen je Konto | Keine. Es gelten die zwei Grenzen des Auftrags: Plätze beim Anbieter und Kontingent als Zulassung. **Preis:** Ein Konto kann alle Plätze eines Zugangs mit Aufnahmen belegen und sein Kontingent mit mehreren gleichzeitigen Aufnahmen überschreiten, bis zur Reserve der Platte | Feste Zahl je Konto (etwa vier); weitere warten | Eine dritte Grenze wäre eine zusätzliche Funktion; der Hebel des Betreibers ist das Fernsehrecht. Von der Sicherheitsprüfung als Risiko benannt (19.1) |
| O-10 | Wann ist eine Aufnahme «Abgeschlossen»? | Wenn in der Sendezeit höchstens **10 Sekunden** fehlen (7.1). Fehlende Sekunden stehen an der Aufnahme | Keine Toleranz (jede Unterbrechung macht «Unvollständig»), oder eine grössere (60 s) | Ohne Toleranz macht jede kurze Neuverbindung eine Aufnahme «Unvollständig», löst eine Meldung aus und lässt Serienregeln eine Folge erneut aufnehmen, die praktisch ganz da ist |
| O-11 | Vorgabe des Kontingents ab Werk | 50 GB je Konto (8.1) | Anderer Wert; oder ohne Vorgabe keine Aufnahme, bis der Betreiber eine setzt | Rund 15 bis 25 Stunden HD; der Betreiber ändert den Wert mit einem Feld |
| O-12 | Serienregel bearbeiten (DVR-005 nennt «Bearbeiten») | Eine Regel hat nichts Einstellbares; sie lässt sich ansehen und löschen (7.6) | Einstellbare Eigenschaften, die der Auftrag ausschliesst oder nicht nennt | DVR-004 bindet die Regel an ihren Sender; Zeiten, Qualität und Aufbewahrung sind Nicht-Ziele |
| O-13 | Greifen Administratoren in Aufnahmen fremder Konten ein? | Nein: Die Verwaltung beendet und löscht keine Aufnahmen fremder Konten und sieht keine Titel; sie sieht Sender, Zeit, Zustand und Konto (9.2) | Administratoren dürfen laufende Aufnahmen beenden | Der Auftrag gibt Rechte nur dem anlegenden Profil und dem Hauptprofil; «aktuelle Aufnahmesituation» verlangt nur die Anzeige |
| O-14 | Serienregeln, die im Testbetrieb angelegt werden | Sie ruhen dort 48 Stunden nach dem Anlegen; Einzel- und Sofortaufnahmen laufen normal (17.2) | Sie laufen dort unbegrenzt wie produktiv | Eine vergessene Regel auf dev nähme sonst über Wochen die Plätze des Haushalts beim Anbieter; der Auftrag verlangt, Anbieterlimits von test und dev aus nicht unkontrolliert zu belasten |

### 21.3 Festlegungen (mit der Freigabe angenommen)

Gewöhnliche Umsetzungsdetails [E], hier gesammelt, damit sie auffindbar sind:

- «Betreiber» ist jede Administratorin und jeder Administrator (`admin`), wie in der übrigen Fernsehverwaltung
  und beim Anlegen von Bibliotheken, die ebenfalls Pfade festlegen.
- Fehlende Sendezeit wird gemessen; Vor- und Nachlauf zählen nicht (7.1).
- Feste Reserve von 2 GiB auf der Platte des Aufnahmeordners (8.3).
- Kontingent in ganzen Gigabyte von 1 bis 100 000 (8.1).
- Kann eine Aufnahme nicht beginnen (Platz, Kontingent, Ordner, Platte), wartet sie bis zum Ende ihres Fensters
  und versucht es alle 10 s und bei jedem Anlass (7.3).
- Eine wartende Aufnahme lässt einem umschaltenden Zuschauer 2 s Vortritt (5.3).
- Weitere Versuche nach einer Störung alle 30 s über den vorhandenen ruhigen Dauerversuch (5.4); nach einem
  Neustart an Zugängen mit Limit erst nach 60 s (7.3).
- Schutzgrenzen: Fenster höchstens 12 Stunden (7.2), 500 geplante Aufnahmen und 100 Serienregeln je Konto (17.1).
- Sofortaufnahme ohne Programmdaten: 30, 60, 90, 120 oder 180 Minuten; mit Sendung keine Dauer (7.5).
- Eine Sendung wird nach einer Verschiebung höchstens drei Stunden entfernt wiedergefunden; laufende Aufnahmen
  werden verlängert, nie gekürzt (7.4).
- Der Bestand an Folgen wird kontoweit verglichen, geplant wird nur auf dem Sender der Regel; dieselbe Folge ist
  es beim gleichen stärksten gemeinsamen Schlüssel (7.7).
- Altersfreigaben nur aus den Metadaten-Diensten, nicht aus den Programmdaten (9.3); keine Bilder aus den
  Programmdaten (10.4).
- Meldungen nur bei Problemen; nach aussen ohne Titel (15).
- Hinweis zum Speicher ab 90 % und bei erreichtem Kontingent (8.4).
- Statistik: «angesehen» ab zwei Minuten oder der halben Dauer; «Abgebrochen» nicht im Nenner der Erfolgsquote;
  Verlauf 400 Tage, ohne Profil und ohne Titel (16).
- Eine Aufnahme ist eine Datei; Zeitstempel bleiben unverändert; der Index ist die Wahrheit für die Wiedergabe
  (6.3, 11.2).
- Aufnahmen erscheinen nicht in der Suche von SlouchCat (DVR-009: nur unter Fernsehen › Aufnahmen); das
  Suchfeld der Seite «Aufnahmen» (E-M3) sucht nur dort.
- Kennungen von Aufnahmen und Regeln nach aussen sind zufällig, nicht fortlaufend (13).

Verbindlich aus dem Auftrag und darum keine Festlegung dieses Konzepts [M]: Die Wiedergabe einer Aufnahme zählt
als Strom und zum Tageslimit des Profils (Auftrag 8: «Bestehende globale Zeit- und Wiedergabebeschränkungen
dürfen durch die Aufnahme-Wiedergabe nicht umgangen werden»).

### 21.4 Mit dem Mockup entschieden (20. Dezember 2026)

Mit dem Mockup V3 hat Marco am 20. Dezember 2026 acht Fragen zu den Oberflächen beantwortet (E-M1 bis E-M8):
Auswahl mit «Schauen» zuerst im Programmführer, «Fernsehen» auf Handy und TV ohne Live-Bild, Filter «Alle»,
«Filme», «Serien», «Sendungen» mit Suche, Stern vor dem Aufnahmeknopf, Planen bei vollem Kontingent mit Warnung,
Aktionen nur je Folge, Statistik nur im Web, Ersatzkarte ohne Foto. E-M1 und E-M2 sind gegen die Empfehlung
gewählt. Die Tabelle mit Frage, Antwort und Folge, die nach der Rangregel ohne Rückfrage entschiedenen Punkte und
die Liste dessen, was das Mockup nicht zeigt, stehen in 14.10. Keiner der Entscheide aus 21.2 und 21.3 ist damit
überholt.

Am selben Tag hat Marco die Ergänzung zum Mockup (`docs/planning/mockups/32-aufnahmen/ergaenzung/`) freigegeben
und ihre 13 Weichen entschieden (E-M9 bis E-M21, Tabelle in 14.10): Ohne Aufnahmeordner schaut Enter im
Programmführer direkt; keine Altersfreigabe im Kopf der Einzelheiten; «Serie aufnehmen» an einer laufenden
Sendung nimmt auch die laufende Folge auf (gegen die Empfehlung); auf dem Handy die Leiste des Fernsehens ab
700 dp als Seitenspalte, eine Kurzzeile zum Aufnahmebereich und das Live-Bild über der Liste; auf dem TV die
Seite «Aufnahmen» in Reihen in der Reihenfolge des Aufnahmebereichs, «Rechts» in die Senderzeile, zwei Seiten
für Liste und Live-Bild, Zurück zu Start, ein Knopf «Aufnahmen» im Programmführer, ein Knopf «Aufnehmen» in der
Senderliste über dem Bild, Aktionen über Menütaste oder langes OK samt der Seite der Folge. Dazu hat er die
Vertragsergänzung V-6 bestätigt (13.4) und die Vorschläge aus 21.5 angenommen, soweit E-M10 (Freigabe) und E-M15
(Reihenfolge) nichts anderes sagen. Am Abend hat er E-M22 entschieden (keine Suche auf der TV-Seite
«Aufnahmen»), das Herauslösen gemeinsamer Bausteine statt Kopien gewählt und den Bauauftrag für die Pakete 6
und 7 erteilt, lokal auf dem Zweig, ohne Push, Pull Request, `task ci` und dev (20.2).

### 21.5 Vorschläge zur Bedienung, von Marco nicht einzeln entschieden

Abschnitt 14 leitet einige Fragen der Bedienung aus dem Stil des Mockups ab und kennzeichnet sie mit [A]. Die
folgenden sind echte Weichen, bei denen auch eine andere Lösung trüge. Marco hat sie am 20. Dezember 2026 mit der
Freigabe der Ergänzung zum Mockup angenommen, soweit seine Entscheide E-M9 bis E-M21 (14.10) nichts anderes
sagen; E-M10 (keine Freigabe im Kopf) und E-M15 (Reihenfolge der Reihen auf dem TV) gehen vor. Die Spalte «Stand»
nennt, welcher Vorschlag durch einen Entscheid genauer gefasst ist.

| Vorschlag | Abschnitt | Stand |
|---|---|---|
| Handy: Im Fernsehen ersetzt die Leiste «Fernsehen», «Programm», «Aufnahmen» die Unterleiste der App; deren Hauptziele sind dort nur über Zurück erreichbar. Ab 700 dp steht die Leiste als Seitenspalte | 14.8, 14.10 (E-M2), 19.1 | Angenommen; ab 700 dp entschieden (E-M12) |
| Handy: Die Senderliste öffnet mit dem zuletzt gesehenen Sender in Sicht und dem Vermerk «Zuletzt gesehen»; ein Antippen startet ihn. TV: Der Fokus liegt beim Öffnen auf seiner Zeile | 14.8, 14.9 | Angenommen; auf dem TV auf der Liste mit Leiste (E-M17) |
| Web: Taste `r` öffnet im Programmführer an der markierten Sendung direkt «Aufnahme programmieren» | 14.3 | Angenommen; nur mit Aufnahmeordner (E-M9) |
| Web: Die Leertaste öffnet im Programmführer wie Enter die Auswahl, statt wie heute sofort zu schauen | 14.3 | Angenommen; ohne Aufnahmeordner schaut sie wie Enter sofort (E-M9) |
| TV: Die Aufnahmetaste der Fernbedienung öffnet im Programmführer direkt den Aufnahmedialog | 14.9 | Angenommen |
| Web, schmal: Sprunglink «Zu den Aufnahmen» vor der Senderliste | 14.2 | Angenommen |
| Web: Der Aufnahmebereich steht im Dokument nach der Senderliste (`<aside>`); die Tabulatorfolge der Liste führt nicht durch ihn | 14.2 | Angenommen |
| Web: Auf `/tv/recordings` ist nur «Aufnahmen» in der Seitenleiste als aktuelle Seite markiert, nicht auch «Fernsehen» | 14.2 | Angenommen |
| Senderzeile: Nimmt das Konto den Sender auf, sagt der Knopf das mit Wort und Zeichen und bietet «Aufnahme beenden» oder «Aufnahme öffnen» an | 14.2 | Angenommen |
| Aufnahmebereich: Wartende stehen in «Geplant» zuerst, mit «Wartend» und dem Wartegrund; «Serienaufnahmen» zeigt höchstens zwei Regeln | 14.2 | Angenommen |
| Der gewählte Reiter der Seite «Aufnahmen» steht in der Adresse | 14.4 | Angenommen; auf dem TV gibt es keine Reiter (E-M15) |
| Sofortaufnahme bei erreichtem Kontingent: Die Warnung sagt, dass im Moment nicht aufgenommen werden kann; der Knopf «Aufnehmen» bleibt, die Ablehnung des Servers erscheint als Meldung | 14.5 | Angenommen; bei «Serie aufnehmen» als Meldung des halben Erfolgs (E-M11) |
| Verwaltung: Ein Knopf speichert alle geänderten Kontingente; Fehler stehen an der Zeile | 14.7 | Angenommen |
| Handy: Aktionen als Blatt von unten statt mittiger Dialoge; die Korrektur der Metadaten als Blatt in voller Höhe | 14.8 | Angenommen |

## 22. Was sich an Regeln und Dokumenten ändert

**Mit diesem Konzept** (Paket 1):

- `CLAUDE.md`, Regel 11: Aufnahmen sind im Umfang dieses Konzepts eine benannte Ausnahme von den Nicht-Zielen;
  Timeshift im Server ausserhalb von Aufnahmen, Catch-up und die übrigen Ausschlüsse bleiben. Die Regel nennt
  auch, worauf der Bau wartet.
- `docs/spec/01-anforderungen-v1.md` und `docs/planning/03-plan-v1.md`: derselbe Nachtrag bei den Nicht-Zielen.
- Konzept 31: Nachträge in 1.2, 5.9, 12, 13 und 21.6.
- ADR 0062 neu (Status damals «vorgeschlagen», seit dem 22. Dezember 2026 «angenommen»); Nachträge in ADR 0057 (Testbetrieb), ADR 0059 (ein Empfang) und
  ADR 0060 (Pause); alle gelten mit der Freigabe dieses Konzepts.
- `docs/planning/04-entscheidungen.md`: Frage 41, Nachtrag vom 20. Dezember 2026 zum Mockup (14.10).
- `docs/dev/CURRENT_STATUS.md`: Stand.

**Mit dem Bau** (im jeweiligen Paket, der Rest gesammelt in Paket 9):

- `CLAUDE.md`, Regel 13, schon in Paket 2: Aufnahmen im Testbetrieb (Herkunftsmarke, Ordnermarke, die Klasse
  `marked` in `sites.txt`).
- `CLAUDE.md`, Regel 3 (ffmpeg und ffprobe für die Wiedergabe von Aufnahmen: Zubringer über die Pipe, eigene
  Startfunktion), Regel 10 (nur falls ein neuer Schlüssel mit Geheimnis entsteht), Regel 2 (Hinweis auf
  `recordingq` und seinen einen Besitzer).
- `server/internal/sandboxguard/sites.txt` und sein Wächter, `docs/dev/VERTRAEGLICHKEIT.md` («Sonderfall
  Testbetrieb»), `docs/dev/UMGEBUNGEN.md`, `docs/dev/HANDOVER.md`, `scripts/env/refresh.sh`,
  `scripts/env/dev-deploy.sh`.
- `docs/INSTALLATION.md` und `deploy/`: Aufnahmeordner einhängen, `SLOUCHCAT_BROWSE_ROOTS`, Hinweis zu Zugängen
  mit einem Platz und zu gehaltenen Plätzen bei gestörter Quelle.
- Benutzerdokumentation: Aufnehmen, Serien, Zustände und Gründe, Speicher, Kinderprofile
  (`docs/benutzer/aufnahmen.md`).
