# Konzept 32: unabhängige Prüfung und was aus ihr folgte

Stand: 19. Dezember 2026. Geprüft wurde Fassung 1 von [README.md](README.md) samt ADR 0062 und den Nachträgen
in ADR 0057, 0059 und 0060. Dieses Papier fasst die drei Prüfberichte zusammen und sagt je Befund, was Fassung 2
daraus gemacht hat. Die Berichte selbst sind Arbeitsunterlagen und liegen nicht im Repository.

## 1. Wer geprüft hat, und wie

| Prüfer | Auftrag | Ergebnis |
|---|---|---|
| Kritiker (OMC `critic`) | Vollständigkeit gegen den Auftrag (DVR-001 bis DVR-019, Abschnitte 6 bis 13), innere Widersprüche, Prüfbarkeit der Abnahmekriterien, Kennzeichnung von Vorgabe, Festlegung und Entscheid | «überarbeiten»; 27 Befunde |
| Zweiter Architekt (OMC `architect`) | Technik am Quelltext des Stands 1.59.1: Empfang, Plätze, Erholung, Transcoder, Wiedergabe-Sitzungen, Programmdaten, Löschen von Konten; Rangfolge des Auftrags (Fernsehen zuerst) | «tragfähig mit Änderungen»; 29 Befunde, davon 2 kritisch für Rang 1 |
| Sicherheitsprüfer (OMC `security-reviewer`) | Testbetrieb und Kopie von produktiv, Pfade und Marke, Rechte und Altersregel, Erschöpfung, ffmpeg, Zugangsdaten, Grenzen der Wiedergabe | 25 Befunde: 1 kritisch, 4 hoch, 10 mittel, 10 niedrig |

Keiner der drei hat am Konzept mitgeschrieben. Alle drei haben nur Dokumente und Quelltext gelesen: keine
Messung, kein Prototyp, kein Probecode, kein Zugriff auf Server oder Geräte, keine echte Quelle (Auftrag,
Abschnitt 10). Eingearbeitet wurde in **einer** Runde; die drei Prüfer haben Fassung 2 nicht noch einmal gelesen.

Danach hat ein vierter Leser (OMC `verifier`, am Schreiben nicht beteiligt) Fassung 2 **nur auf innere
Stimmigkeit** gelesen: Widersprüche zwischen Abschnitten, tote Verweise, Nummern, Reste von Fassung 1, dieses
Papier gegen das Konzept, Abnahmekriterien gegen den Text, Begleitdokumente, Zitate aus dem Auftrag. Den
Quelltext, die Architektur und die Entscheide O-2 bis O-14 hat er nicht geprüft. Er fand elf Unstimmigkeiten,
zwei davon gewichtig für den Bau; sie stehen in Abschnitt 3.5 und sind eingearbeitet. Auch diese Einarbeitung
hat niemand ein weiteres Mal gegengelesen.

## 2. Wo Fassung 1 den Bestand falsch beschrieb

Der zweite Architekt hat am Quelltext neun Stellen gefunden, an denen Fassung 1 den Stand 1.59.1 falsch oder
zu günstig beschrieb. Alle sind berichtigt:

| Fassung 1 | Bestand | Fassung 2 |
|---|---|---|
| `tapRead` des Pause-Abzweigs als Vorlage für den Mitschnitt | endet bei einer neuen Generation und nennt Einstiegspunkte, die der Ring später verwirft | eigene Lesefunktion mit Wiederaufsetzen, nur abgeschlossene Einstiegspunkte (5.1) |
| «neue Anläufe alle 30 s» über den Weg der Zuschauer | jedes Öffnen läuft die ganze Folge durch (sechs Verbindungen in rund 18 s) und setzt die Sperrzeit neu | der vorhandene ruhige Dauerversuch der bereitgehaltenen Sender (5.4) |
| «Stromzeit aus dem Empfang» im Index | der Ring kennt die Zeit des Bildes nicht, nur eine Ringzeit aus der Programmuhr, die je Generation bei null beginnt | Feld gestrichen; Zeit der Wiedergabe aus der Aufnahmezeit (6.4, 11.2) |
| Zweck `forRecording` in der Platzverwaltung nötig | `slots` unterscheidet nur «bereithalten» von allem anderen | gestrichen; der Mitschnitt gilt dort als Zuschauer (5.2) |
| Vorrangtabelle mit Unterschieden, die es nicht gibt | Verdrängen kennt nur den Zuschauer | Tabelle bereinigt (5.2) |
| «Signal bei `slots.release`» | ein Platz wird auch verfügbar, wenn ein Empfang weichbar wird oder die Zahl der Plätze sich ändert | Signal «Platz verfügbar» für alle drei Fälle, ausserhalb der Sperren (5.3) |
| Quelle «Aufnahme» im Transcoder «additiv» | fester Plan, ein Kopf je Sitzung, Eingang über Pfad, Zeitsuche und `-copyts` | drei benannte Eingriffe, eigene Argumentliste, Tests des Transcoders als Pflichtnachweis (11.6) |
| Löschen von Profil und Konto «nach dem Muster der Wünsche» | die Rückrufe halten je genau eine Funktion, und die Wünsche belegen sie | Kette der Rückrufe; laufende Aufnahmen enden vor der Transaktion (9.4) |
| Sofortaufnahme «am jüngsten Einstiegspunkt» | der jüngste Einstiegspunkt im Ring liegt vor dem Knopfdruck | Beginn am ersten Einstiegspunkt nach dem Knopfdruck (7.5) |

## 3. Befunde und Umsetzung

### 3.1 Sicherheit

| # | Gewicht | Befund | Folge in Fassung 2 |
|---|---|---|---|
| S-1 | kritisch | Eine Serienregel von produktiv plant auf der Kopie neue Aufnahmen; die tragen die Herkunft des Augenblicks und laufen | Aufnahmen erben die Herkunft der Regel; Regeln fremder Herkunft werden nie angewendet (7.6, 17.2); Test `TestSandboxRecordingForeignRuleNeverPlans` |
| S-2 | hoch | Das Wiederherstellen beim Start setzt eine als «Läuft» kopierte Aufnahme fort, bevor die Herkunft geprüft ist | Herkunft vor allem anderen (K32-T-25, 17.2); Test `TestSandboxRecordingForeignNeverResumes` |
| S-3 | hoch | Die Schreibprobe der Ordnerprüfung schreibt, bevor die Marke geprüft ist; der Server könnte eine fremde Marke ersetzen | keine Prüfung schreibt; Marke vor jedem Schreiben; neue Marke nur im leeren Ordner; vorhandene nie geändert (6.1) |
| S-4 | hoch | Keine Grenze für gleichzeitige Aufnahmen und für die Länge eines Fensters; Aufnahmeordner auf der Platte des Servers | Fenster höchstens 12 Stunden (7.2); Warnung bei gemeinsamer Platte (6.1). Obergrenze je Konto **nicht** eingeführt, als Entscheid O-9 mit Alternative vorgelegt (3.4) |
| S-5 | hoch | Zuordnung für eine ganze Serie setzt die Altersfreigabe vieler Aufnahmen auf einmal, auch unsichtbarer | gestrichen, «Nicht gebaut» (10.5) |
| S-6 | mittel | Eine auf dev vergessene Serienregel belastet die Plätze des Haushalts über Wochen | Regeln aus dem Testbetrieb ruhen nach 48 Stunden (17.2, O-14) |
| S-7 | mittel | Tageslimit lässt sich unterlaufen, wenn der Client keine Fortschritte meldet | Meldepflicht: ohne Meldung nach 60 s keine Segmente (11.1); Restrisiko wie bei der Bibliothek benannt (19.2) |
| S-8 | mittel | Sofortaufnahme mit Dauer **und** Sendung nimmt die Folgesendung unter fremdem Titel und fremder Freigabe auf | mit Sendung keine Dauer (422); Aufnahmen ohne Sendung werden nie automatisch zugeordnet (7.5, 10.2) |
| S-9 | mittel | Serienregeln haben keine Freigabe; ihre Liste verrät Serientitel verborgener Aufnahmen | Regel für ein Profil mit Grenze nur sichtbar, wenn eine ihrer Aufnahmen es ist (9.3) |
| S-10 | mittel | `os.Root` folgt Symlinks innerhalb der Wurzel; ein Konto käme in den Ordner eines anderen | Kontoordner als eigene Wurzel, nur echte Ordner und gewöhnliche Dateien, Form der Schlüssel geprüft (6.2) |
| S-11 | mittel | Rechte des Ordners nur beim Festlegen geprüft | Prüfungen bei jedem Start, vor jedem Beginn, täglich; beschreibbar für Gruppe oder andere als Warnung (6.1) |
| S-12 | mittel | ffprobe liest die Aufnahmedatei über den Weg der Bibliothek (Pfad, geerbte Umgebung, keine Grenzen) | ffprobe über die Pipe wie ffmpeg (11.2, K32-S-16) |
| S-13 | mittel | Start von ffmpeg für die Wiedergabe ohne feste Umgebung und Grenzen | eigene Startfunktion mit begrenzter Umgebung und Grenzen; Test, dass kein Lauf den Start der Bibliothek nutzt; Annahme zu Hardware-Wegen benannt (11.6, 19.3) |
| S-14 | mittel | «Nur im Heimnetz» lässt sich umgehen, wenn der Sender erst nach der Aufnahme markiert wird | es gilt das Strengere aus gemerktem und heutigem Stand (9.5) |
| S-15 | mittel | 9.2 widersprach sich zu dem, was die Verwaltung sieht; der Verlauf hielt das Profil | 9.2 klargestellt (Sender, Zeit, Zustand, Konto; keine Titel, kein Eingriff); Verlauf ohne Profil (16.2) |
| S-16 | niedrig | Löschen «des Ordners» liesse sich als rekursives Löschen bauen | genau zwei Dateien und der leere Ordner (6.6) |
| S-17 | niedrig | Löschliste nur beim Start abgearbeitet; nach dem Löschen des Kontos fehlt der Kontoschlüssel | auch täglich und bei wieder verfügbarem Ordner; die Liste hält den ganzen Pfad (6.6) |
| S-18 | niedrig | Rückrufe beim Löschen halten nur eine Funktion | Kette, mit Test für beide Nutzer (9.4) |
| S-19 | niedrig | Fehlertexte des Empfangs und Dateinamen der Probe könnten Adressen tragen | Mitschnitt nennt nur feste Gründe; Probe ohne Dateinamen (5.1, K32-S-11) |
| S-20 | niedrig | Fortlaufende Kennungen verraten die Zahl der Aufnahmen anderer Konten | zufällige Kennungen nach aussen (13) |
| S-21 | niedrig | Abrufe von Playlist, Segment und Bild durch fremde Websites | abgewiesen wie beim Fernsehen (9.6, K32-S-21) |
| S-22 | niedrig | `dev-deploy.sh` hat einen eigenen Riegel (c) | beide Skripte genannt (17.2) |
| S-23 | niedrig | Speicheranzeige verrät einem Kinderprofil, dass eine verborgene Aufnahme läuft | benannt und hingenommen (9.3, 17.1) |
| S-24 | niedrig | Viele Bestellungen fluten die Metadaten-Dienste | eine Anfrage je Suchschlüssel, gedrosselt (10.1) |
| S-25 | niedrig | `admin` oder `owner` für den Aufnahmeordner? | `admin` bleibt, wie beim Anlegen von Bibliotheken; begründet (13.2, 21.3) |

### 3.2 Kritik

| # | Befund | Folge in Fassung 2 |
|---|---|---|
| K-1 | wie S-3 (Schreibprobe vor der Marke) | 6.1 |
| K-2 | «Abgebrochen» war widersprüchlich: mit Daten, ohne Daten, im Testbetrieb, in Listen und Statistik | Tabelle der Endzustände; «Abgebrochen» ohne Daten ist keine vorhandene Aufnahme und nur als Merker einer Regel bis zum Fensterende da (7.1) |
| K-3 | «Abgeschlossen» verlangte null fehlende Sendezeit; jede kurze Neuverbindung machte «Unvollständig» | Toleranz von 10 s, als Entscheid O-10 vorgelegt; Messregel für fehlende Sendezeit (6.4, 7.1) |
| K-4 | Ob die Aufnahme ihren Platz zwischen den Versuchen behält, war nicht gesagt | entschieden: Sie behält ihn (5.2, O-8), mit Preis und Alternative |
| K-5 | wie S-9 (Serienregeln und Altersregel) | 9.3 |
| K-6 | Die strenge Lesart von O-4 nimmt Profilen mit Altersgrenze Rechte aus DVR-005 und DVR-014; das stand nirgends | Preis offen benannt, Alternative ausgeschrieben, Abgleich schon beim Bestellen (9.3, 10.1, 21.2) |
| K-7 | wie S-5 (Zuordnung für eine ganze Serie) | 10.5 |
| K-8 | Reihenfolge von Nachziehen und Serienregeln offen; abgesagte Merker; Zusammenstoss zweier Zeilen | erst nachziehen, dann Regeln; Merker ziehen mit; Regel für den Zusammenstoss (7.4) |
| K-9 | Vergleich der Folgen bei verschiedenen Schlüsselarten unklar; Rolle der Kennungen der Metadaten-Dienste | stärkster gemeinsamer Schlüssel; Zugehörigkeit nur aus den Programmdaten, Grenze benannt (7.7, 19.2) |
| K-10 | Abnahmekriterien fehlten für mehrere zugesagte Verhaltensweisen | Abschnitt 18 ergänzt (Datei fehlt, Löschliste, Absturz im Schreiber, beide Formen, O-5 bis O-8, Schutzgrenzen, Meldungen, 409 `recording_active`, Senderliste) |
| K-11 | Annahmen zur Wiedergabe auf Android ohne genannte Testart | je Annahme die Klärung oder «nicht geprüft» (19.3) |
| K-12 | Regel 11 in CLAUDE.md und die Zeile im Entscheidungsprotokoll sagten nicht genau, worauf der Bau wartet | beide präzisiert |
| K-13 | Die Spec sagte in derselben Liste noch «DVR bleibt Nicht-Ziel» | berichtigt |
| K-14 | Produktentscheide standen als Festlegungen in 21.3 | nach 21.2 verschoben, je mit Alternative (O-9 bis O-13) |
| K-15 | Stopp im Nachlauf nach Sendungsende wäre «Abgebrochen», obwohl die Sendung ganz da ist | dann «Abgeschlossen» (7.1) |
| K-16 | Abgleich nur bei Beginn und Ende; ein Ausfall des Dienstes bleibt für immer | täglicher Versuch, längstens sieben Tage (10.1) |
| K-17 | Tageslimit als Festlegung statt als Vorgabe; O-7 ohne Bezug auf den Auftrag | als [M] gekennzeichnet; O-7 stützt sich auf Auftrag 8 (21.2, 21.3) |
| K-18 | Staffel und Folge im Programmführer und Bedienungsdetails standen als Vorgabe | Felder gestrichen; Bedienung als [E, bis Mockup] (13.1, 14) |
| K-19 | Verhalten an der Grenze von 500 geplanten Aufnahmen offen | nichts Neues, Hinweis an der Regel, später nachgeholt (7.6) |
| K-20 | Allgemeine Regel für Endzustand und Grund fehlte | Tabelle und Rangfolge der Gründe (7.1) |
| K-21 | Bauplan: Löschen von Konten, Rechte an der Speicheranzeige, eingefrorene Datenbankstände nicht zugeordnet | zugeordnet (20.1, 20.2) |
| K-22 | Kriterium zu DVR-007 behauptete «Pakete unverändert», obwohl Tabellen eingefügt werden | Wortlaut berichtigt (6.3, 18) |
| K-23 | `pruefung.md` fehlte | dieses Papier |
| K-24 | Die Meldung «Plätze belegt» nennt Sender, die nur wegen fremder Aufnahmen laufen | benannt und hingenommen, ohne Unterscheidung (5.2, 9.3) |
| K-25 | Statuscodes der Sofortaufnahme uneinheitlich | Tabelle der Fehlercodes; kein Platz ist kein Fehler (13.1) |
| K-26 | Woher «bisher gespielte Zeit» im Verlauf kommt, war offen | jede Gutschrift geht in derselben Transaktion in den Verlauf (11.5, 16.2) |
| K-27 | Gruppenschlüssel der Serienansicht wechselte mit dem Abgleich | Schlüssel immer aus den Programmdaten (7.7, K32-T-55) |

### 3.3 Architektur

| # | Befund | Folge in Fassung 2 |
|---|---|---|
| A-1 | kritisch: Eine wartende Aufnahme gewinnt den Platz, den ein umschaltender Zuschauer für einen Augenblick freigibt | Schonfrist von 2 s; nie vor einem Anlauf eines Zuschauers (5.3, K32-T-52) |
| A-2 | kritisch: erneutes Öffnen über `attach` läuft die ganze Folge, setzt die Sperrzeit neu und lässt den Status flackern | ruhiger Dauerversuch, nie vor einem wartenden Zuschauer (5.4) |
| A-3 | Eine hängende Platte hält den Lesezeiger am Ring auf und verhindert das pünktliche Ende | zwei Goroutinen je Aufnahme, fester Zwischenpuffer, Schliessen von jeder Goroutine aus (5.1, 5.5) |
| A-4 | `tapRead` taugt nicht (siehe 2) | eigene Lesefunktion (5.1) |
| A-5 | 11.6 nicht additiv (siehe 2) | 11.6 neu |
| A-6 | Ein Lauf über eine Naht bricht Zeit und Kopf | jeder Lauf endet an der Naht; ein Kopf je Abschnitt (11.2) |
| A-7 | Der Mitschnitt braucht den Grund des Endes; Reihenfolge von Start und Stopp der Dienste; «Sender nicht gefunden» beim Start | Endgrund als fester Wert; Aufnahmedienst startet nach und stoppt vor dem Fernsehen; endgültig erst mit geladenen Sendern (5.1, 5.4) |
| A-8 | Löschen des Kontos: Warten auf einen Schreiber in der Schreibtransaktion blockiert den Server | laufende Aufnahmen enden vorher; in der Transaktion nur Zeilen und Löschliste (9.4) |
| A-9 | «Platz verfügbar» hat mehr Anlässe als `release`; nie synchron aus dem Signal anlaufen | 5.3 |
| A-10 | Sofortaufnahme und K32-T-20 rechneten vom falschen Punkt | erster Einstiegspunkt nach dem Knopfdruck (7.1, 7.5) |
| A-11 | Stromzählung braucht drei Richtungen unter einer Sperre | 11.1 |
| A-12 | «Schlanke Sitzungen» sind ein zweiter Sitzungsdienst; die Stellen, an denen Sitzungen enden, sind einzeln verdrahtet | eigenes Teilpaket 5b; gemeinsamer Verteiler zuerst (11.1, 20.2) |
| A-13 | Nach einer Abweisung wegen des Limits zu früh erneut verbinden | frühestens nach der höchsten Sperrzeit, ein Versuch (5.4) |
| A-14 | Fortsetzen nach Neustart an Zugängen mit Limit trifft noch gezählte Verbindungen | 60 s Wartezeit wie für bereitgehaltene Sender (7.3) |
| A-15 | Wiederaufsetzen am jüngsten Einstiegspunkt verliert unnötig Sendezeit | ältester noch vorhandener Einstiegspunkt, ohne den Ring festzuhalten (5.1) |
| A-16 | Wiederfinden über die kopierte Zuordnung des Programmkanals findet nach einer Neuzuordnung nichts | gesucht wird im heute zugeordneten Kanal (7.4) |
| A-17 | Der Rückruf nach den Programmdaten fehlte bei frühen Abbrüchen des Ladens und lief unter dessen Sperre | Rückruf nach jedem Lauf, mit den geladenen Quellen, ausserhalb der Sperre (7.4) |
| A-18 | Eindeutigkeit für Sofortaufnahmen ohne Sendung griff nicht (leerer Sendungsbeginn) | eigene Bedingung (7.5, 12) |
| A-19 | Die Schreibstellen passen in keine Klasse von `sites.txt` | eigene Klasse `marked`, Wächter und Regel 13 im selben Commit (17.2, 20.2) |
| A-20 | Nach einem Absturz kann der Index der Datei voraus sein | Prüfung von hinten, Index kürzen (6.5) |
| A-21 | Zieldauer einer wachsenden Playlist darf sich nicht ändern | fest 10 s; Annahme zum Abstand der Einstiegspunkte (11.2, 19.3) |
| A-22 | `forRecording` unnötig (siehe 2) | gestrichen |
| A-23 | Zähler der Mitschnitte am Empfang; neuer Wert in der Übersicht gegen die Verträglichkeit prüfen | Zähler (5.1); Operation der Verwaltung ohne `x-clients`, geprüft (13.2) |
| A-24 | Pakete 3, 4 und 5 zu gross; Zulassung braucht die Tabelle der Planung | 3a/3b, 4a/4b/4c, 5a/5b/5c; Mitschnitt zuerst mit eigener Architekturprüfung; Zulassung in 3b (20) |
| A-25 | Mehrere Pakete sollten `recordingq` importieren | ein Besitzer: `recording` (10.1, 12, 16) |
| A-26 | Sperre je Konto neben der einen Schreibverbindung überflüssig; Belegung hinkt bis zu 10 s nach | Sperre gestrichen, Verzögerung benannt (8.1, 8.2) |
| A-27 | Lesefunktion sucht bei jedem Aufruf alle Einstiegspunkte ab | sucht ab ihrem Zeiger (5.1) |
| A-28 | Nachlauf nach einer reinen Aufnahme belegt einen Platz unter den Bereitgehaltenen | kein Nachlauf (5.1) |
| A-29 | Der Mitschnitt umgeht Prüfungen, die nur der Weg der Zuschauer macht (eingeschaltet, abspielbar, abgewiesen) | der Mitschnitt prüft sie selbst (5.1) |

Dazu hat der Architekt fünf fehlende Annahmen genannt; alle stehen jetzt in 19.3 (Nummern 2, 13 bis 16).

### 3.4 Nicht oder anders übernommen, mit Grund

| Vorschlag | Was Fassung 2 tut | Grund |
|---|---|---|
| Feste Obergrenze gleichzeitiger Aufnahmen je Konto (S-4) | keine Grenze; als O-9 mit dieser Alternative vorgelegt | Der Auftrag kennt zwei Grenzen (Plätze, Kontingent) und verbietet eigenmächtige Ergänzungen; die Frage gehört Marco |
| Platz zwischen den Versuchen freigeben, damit ein toter Sender keinen Platz blockiert (K-4, als Möglichkeit genannt) | Platz bleibt gehalten; als O-8 mit dieser Alternative vorgelegt | DVR-001: eine laufende Aufnahme wird nicht zugunsten eines neuen Zuschauers unterbrochen. «Blockierte Empfangsplätze» (DVR-012) ist durch das Fensterende und die Grenze von 12 Stunden begrenzt |
| Zeit des Bildes im Schreiber aus dem Strom lesen (A-4, als eine von zwei Möglichkeiten) | Feld gestrichen | Die Wiedergabe braucht es nicht mehr; weniger Arbeit im Schreibpfad |
| Aufnahmen im Testbetrieb ganz sperren (Alternative zu S-1, S-2, S-6) | Herkunft an jeder Stelle, Regeln ruhen nach 48 Stunden | Die Abnahme auf dev (Stufe 4 der Prüfung, Marcos Regel «dev vor Merge») wäre sonst nicht möglich; bleibt Alternative zu O-3 |
| `owner` statt `admin` für den Aufnahmeordner (S-25, als Frage) | `admin` | wie beim Anlegen von Bibliotheken und in der übrigen Fernsehverwaltung |

### 3.5 Lesung auf Stimmigkeit (Fassung 2)

| # | Gewicht | Unstimmigkeit | Berichtigung |
|---|---|---|---|
| V-1 | hoch | Aufnahme fremder Herkunft: «endet sofort» (7.3) gegen «wird nicht angefasst» und «endet nach dem Fenster» (17.2); «ohne Daten» stimmte für eine als «Läuft» kopierte Zeile nicht | Es gilt 17.2: Die Zeile bleibt bis zum Ende ihres Fensters unverändert; danach schliesst die Kopie sie ab (geplant: verschwindet; als «Läuft» kopiert: «Abgebrochen» mit Daten). Die Datei bleibt unberührt (7.1, 7.3, 17.2, ADR 0057) |
| V-2 | hoch | Zulassung «in einer Transaktion mit dem Übergang zu Läuft» (8.2) gegen die Prüfreihe «Kontingent, dann Mitschnitt» (7.3): nicht beides baubar | Reihenfolge festgelegt: Vorprüfung des Kontingents ohne Wirkung nach aussen, dann der Mitschnitt, dann die Zulassung als Transaktion; scheitert sie, wird der Mitschnitt sofort geschlossen. «Läuft» gilt nie ohne Platz (K32-T-26, K32-T-39) |
| V-3 | mittel | Wiederaufsetzen nach neuer Generation: «ältester vorhandener Einstiegspunkt» (5.1) gegen «der neuen Generation» (5.4) | Neue Generation: alte zu Ende lesen, dann erster abgeschlossener Einstiegspunkt der neuen. Überlauf: ältester noch vorhandener. Dazu neu gesagt, wo ein Mitschnitt beim ersten Öffnen beginnt (5.1) |
| V-4 | mittel | «Abgebrochen» bei jedem Stopp vor dem Sendungsende (7.1) gegen «Abgeschlossen», wenn höchstens 10 s fehlen (K32-T-21) | 7.1 und das Kriterium zu DVR-014 nennen die Grenze von 10 s |
| V-5 | mittel | Nachtrag in Konzept 31 nannte noch den Zweck «Aufnahme» und «erneute Anläufe» aus Fassung 1 | berichtigt |
| V-6 | niedrig | Verweis auf 14.3 statt 14.4 | berichtigt |
| V-7 | niedrig | Grund nach einem Neustart: `missed` auch für eine «Wartende»; Rangfolge der Gründe ordnete `disk_full` und `storage_unavailable` nur dem vorzeitigen Ende zu; `source_failed` ohne Auslöser | «Wartend» behält ihren Wartegrund; Rangfolge neu gefasst; `source_failed` definiert (7.2, 7.3) |
| V-8 | niedrig | «Nur im Heimnetz» als Eigenschaft des Senders; Konzept 31 führt den Schalter je Quelle | Wortlaut berichtigt (9.5, 12, 18, 21.2) |
| V-9 | niedrig | Adressraum-Grenze für kodierende Läufe als offen geführt; Marco hat sie am 15. Dezember 2026 für das Fernsehen entschieden | Verweis auf den Entscheid: kopierende Läufe 1 GiB, kodierende ohne (11.6, 19.3) |
| V-10 | niedrig | Zusagen ohne Abnahmekriterium (Skripte, Zustand `unset`, Warnungen, Kopie mit eigenem Ordner, Zusammenstoss, Listen-Abrufe, Selbstprüfung des Mitschnitts, «gesehen»); «drei Dateien mit gleichem Inhalt» ohne gemeinsamen Anfang nicht prüfbar | Kriterien in 18 ergänzt; DVR-010 «ab dem ersten gemeinsamen Einstiegspunkt» |
| V-11 | niedrig | Tabelle in 12 ohne den Übergang an das Hauptprofil; Paket 2 nannte Felder, die erst 3b und 4c liefern; «wörtlich» bei einer gekürzten Aufzählung | berichtigt; `getLiveRecordingStorage` und die Belegung wandern von Paket 2 nach 3b (20.2) |

## 4. Entscheide, die aus der Prüfung kamen

Sieben Fragen sind durch die Prüfung als Produktentscheide sichtbar geworden. Marco hat am 19. Dezember 2026
geschrieben, den Empfehlungen zu folgen; sie sind darum nach Empfehlung entschieden und in Konzept 32, 21.2,
mit ihrer Alternative aufgeführt: O-8 (Platz bei gestörter Quelle), O-9 (keine Obergrenze je Konto), O-10
(Toleranz 10 s), O-11 (Vorgabe 50 GB), O-12 (Regel ohne Einstellbares), O-13 (kein Eingriff der Verwaltung),
O-14 (Regeln im Testbetrieb ruhen nach 48 Stunden). Bestätigt hat Marco keine davon einzeln.

## 5. Was offen bleibt

- **Das Mockup** (O-1) fehlt weiter. Abschnitt 14 des Konzepts ist darum von keinem Prüfer gegen eine visuelle
  Grundlage gelesen worden.
- **Keine zweite Runde.** Die drei Prüfer haben Fassung 2 nicht gesehen. Ob jede Folge ihren Befund trifft, ist
  ihr Urteil nicht. Die Lesung auf Stimmigkeit (3.5) ersetzt das nicht: Sie hat den Quelltext nicht geprüft.
- **Nichts ist praktisch geprüft.** Was erst ein Test im Bau zeigt, steht in Konzept 32, 19.3, mit der Art der
  Klärung; was eine Annahme bleibt, steht dort ebenfalls.
- **Paket 4a** (Mitschnitt im Paket `live`) bekommt im Bau eine eigene Architekturprüfung am Code, bevor es
  committet wird: Der Eingriff trifft den Kern des Fernsehens.
