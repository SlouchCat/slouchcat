# ADR 0062: Fernsehaufnahmen als Verbraucher des einen Empfangs

- Status: **angenommen** (22. Dezember 2026, mit Marcos Abnahme von dev, Frage 41 im Entscheidungsprotokoll und
  Zeile vom 22. Dezember) und **gebaut** (Konzept 32, Pakete 2 bis 8). Vorgeschlagen am 19. Dezember 2026. Die nach
  Empfehlung entschiedenen Punkte O-2 bis O-14 hat Marco nicht einzeln bestätigt.
- Quelle: Konzept `docs/planning/32-aufnahmen/README.md` in Fassung 2 (Abschnitte 4 bis 12, 17), Marcos Auftrag vom
  19. Dezember 2026 (`docs/planning/32-aufnahmen/auftrag-2026-12-19.md`, DVR-001 bis DVR-019), Prüfung
  `docs/planning/32-aufnahmen/pruefung.md`.
- Ergänzt [ADR 0059](0059-live-tv-ein-empfang-im-server.md) (ein Empfang im Server) und
  [ADR 0060](0060-pause-im-live-tv-ueber-den-server.md) (Pause über den Server); beide bleiben in Kraft. Ändert
  den Satz in ADR 0060 «Aufnahmen, Aufnahmeplanung … bleiben ausgeschlossen» und bekommt einen Nachtrag in
  [ADR 0057](0057-testbetrieb-keine-wirkung-nach-aussen.md) (Testbetrieb).
- Harte Regeln, die es berührt: 2 (eigene Tabellen ausserhalb von `items`), 3 (`os/exec` nur in `transcode`),
  4 (Dateizugriff nur über `paths`), 5 (Migrationen), 6 und 7 (Ströme als `http.Handler`, `x-visibility`,
  `x-clients`), 10 (keine Geheimnisse in Logs), 11 (Nicht-Ziele), 12 (Entscheid im Server), 13 (Testbetrieb).
  Regel 11 ändert sich mit dem Konzept, die Regeln 3 und 13 mit dem Bau (Konzept 32, Abschnitt 22).
- Geprüft: Fassung 1 des Konzepts und dieses ADR haben ein Kritiker, ein zweiter Architekt und ein
  Sicherheitsprüfer gelesen, die nicht mitgeschrieben haben. Die Entscheide 1 bis 3, 6, 10 und 11 sind danach
  geändert (Prüfung, Abschnitt 3).
- Messwerte: keine. Der Auftrag vom 19. Dezember 2026 verbietet Messphasen, Prototypen, Lasttests und Langläufe.
  Aussagen zur Last sind Annahmen und im Konzept so gekennzeichnet (19.3).

## Kontext

Bis zum 19. Dezember 2026 waren Aufnahmen ein Nicht-Ziel (CLAUDE.md Regel 11, Konzept 31 Abschnitt 1.2,
ADR 0060). Marcos Auftrag vom 19. Dezember hebt den Ausschluss für genau eine Funktion auf: Sendungen und Serien
aus dem Fernsehen aufnehmen, je Konto, in Originalqualität, mit festem Vor- und Nachlauf, ohne automatische
Löschung, auf Web-App, Android-Handy-App und Android-TV-App. Die Rangfolge des Auftrags stellt die Leistung des
bestehenden Fernsehens an erste Stelle und verbietet eine zweite Engine, einen zweiten Transcoder und jeden
zusätzlichen Dienst.

Die Analyse des Stands 1.59.1 fand 16 Stellen, an denen der Bestand der Aufnahme widerspricht (Konzept 32,
3.3). Die wichtigsten für die Architektur:

- Der Empfang kennt nur flüchtige Leser; eine Störung beendet sie.
- Empfangsplätze kennen nur «sofort oder abgelehnt», kein Warten.
- Der Wächter `TestSandboxLiveAsInProduction` verbietet jeden Riegel des Testbetriebs unter `internal/live`.
- Der Pause-Ordner darf nur aus der Umgebung kommen, der Aufnahmeordner muss aus der Verwaltung kommen.
- Metadaten, Bilder, Fortschritt und Wiedergabe hängen an `items` und damit an einer Bibliothek; Aufnahmen
  dürfen in keiner Bibliothek stehen.
- Die Wiedergabe der Bibliothek verlangt eine fertige Datei mit bekannter Dauer; der Transcoder kennt einen
  festen Plan, einen Kopf je Sitzung und den Eingang über einen Pfad.
- Das Job-System plant auf die Minute und holt einen abgestürzten Lauf erst nach fünf Minuten wieder.

## Entscheid

1. **Die Aufnahme ist ein weiterer Leser am Ring.** `live.Service` bekommt eine schmale, exportierte
   Schnittstelle «Mitschnitt»: einen Empfang geschützt halten, seine Pakete über einen eigenen Lesezeiger lesen
   und das Ende mit einem festen Grund erfahren. Die Lesefunktion ist eine eigene (nicht die des Pause-Abzweigs):
   Sie überlebt eine neue Generation und einen Überlauf, setzt am ältesten vorhandenen abgeschlossenen
   Einstiegspunkt neu auf und meldet die Naht. Läuft der Empfang, entsteht keine zweite Verbindung zum Anbieter.
   Läuft er nicht, startet ihn der Mitschnitt über denselben Weg wie ein Zuschauer; in der Platzverwaltung gilt
   er als Zuschauer, einen eigenen Zweck gibt es dort nicht. Ein Mitschnitt ist kein Zuschauer in der Zählung:
   keine Schauzeit, kein Strom des Profils.
2. **Vorrang: Zuschauer und Aufnahmen weichen nie; eine laufende Aufnahme behält ihren Platz.** Für beide
   weichen Nachbarn, Nachlauf und bereitgehaltene Sender. Ohne freien Platz bekommt der Zuschauer die vorhandene
   Meldung, die Aufnahme **wartet** bis zum Ende ihres Fensters. `live` meldet dafür, wenn ein Platz verfügbar
   geworden sein könnte (frei, weichbar, geänderte Zahl); das Signal löst nie selbst einen Anlauf aus. Eine
   wartende Aufnahme lässt einem umschaltenden Zuschauer zwei Sekunden Vortritt. Hat eine Aufnahme begonnen,
   hält sie ihren Platz bis zu ihrem Ende, auch während einer Störung (Konzept 32, O-8).
3. **Der vorhandene ruhige Dauerversuch, bis zum Ende des Fensters.** Ein Empfang mit Mitschnitt endet nach der
   Folge der Wiederverbindungen nicht, sondern geht in den Dauerversuch, den bereitgehaltene Sender schon
   haben: ein Versuch je 30 s, das Problem bleibt sichtbar. Ein erneutes Öffnen über den Weg der Zuschauer wäre
   falsch: Es liefe jedes Mal die ganze Folge durch und verlängerte die Sperrzeit des Zugangs. Begrenzt ist der
   Dauerversuch durch das Ende des Aufnahmefensters (höchstens zwölf Stunden), nie nach einem endgültigen
   Fehler. Das ist die benannte Ausnahme von K31-N-05; für Zuschauer ändert sich nichts.
4. **Eigenes Paket `internal/recording`.** Planer, Zustände, Rechte, Kontingent, Dateien und der Riegel des
   Testbetriebs liegen ausserhalb von `internal/live`. `live` weiss nichts von Konten, Plänen und Dateien und
   bleibt ohne Riegel.
5. **Der Planer ist ein Dienst, kein Job.** Sein Bestand steht in SQLite; im Arbeitsspeicher hält er einen
   Wecker und die Tabelle der laufenden Schreiber. Jeder Übergang ist eine bedingte Änderung in der Datenbank
   und damit idempotent. Nach einem Neustart setzt er laufende Aufnahmen in derselben Datei fort. Jobs gibt es
   nur für Nebenarbeit.
6. **Eine Datei je Aufnahme und Konto, nur anhängen.** MPEG-TS, wie der Ring es hält, ohne Neukodierung und
   ohne geänderte Zeitstempel, mit den Programmtabellen vor jedem Einstiegspunkt. Daneben ein Index der
   abgeschlossenen Einstiegspunkte mit Byte-Stelle, Aufnahmezeit, Empfangszeit und Marke «Naht» samt Lücke.
   **Der Index ist die Wahrheit** über Zeit und Grenzen; nach einem Absturz wird er gegen die Datei geprüft und
   notfalls gekürzt. Je Konto eine eigene Datei, keine gemeinsamen Dateien, keine Hardlinks. Je Aufnahme
   arbeiten zwei Goroutinen: Die eine liest am Ring in einen festen Zwischenpuffer, die andere schreibt und
   zwingt auf die Platte. Ein langsamer Schreiber verliert nur eigene Sendezeit und hält weder den Ring noch das
   pünktliche Ende der Aufnahme auf.
7. **Aufnahmeordner aus der Verwaltung, gültig nur mit Marke.** Der Pfad steht in der Datenbank und wird über
   den Ordner-Browser gewählt (ADR 0012). Der Server schreibt und löscht nur, wenn im Ordner eine Marke mit der
   Kennung des Speichers und dem passenden Betrieb liegt. Eine Marke legt er nur in einem leeren Ordner an, den
   der Betreiber festlegt; eine vorhandene ändert er nie, und keine Prüfung des Ordners schreibt. Kontoordner
   und Aufnahmeordner tragen zufällige Schlüssel, nie Namen, E-Mail-Adressen oder Kontonummern; der Kontoordner
   wird als eigene Wurzel geöffnet, gelöscht werden genau die zwei Dateien einer Aufnahme.
8. **Eigene Tabellen, ein Besitzer, keine Bibliothek.** Aufnahmen, Serienregeln, Metadaten, Bilder,
   Fortschritt, gespielte Zeit und Verlauf stehen in eigenen Tabellen (Vorbild: Wunschtitel, Konzept 25), die
   nur das Paket `recording` liest und schreibt. Keine Zeile in `items`, `media_files` oder `tracks`. Der
   Aufnahmeordner darf in keiner Bibliothek liegen und umgekehrt.
9. **Sichtbarkeit an einer Stelle.** Fernsehrecht wie beim Schauen, Kontotrennung, «Nur im Heimnetz» und die
   Altersregel der Bibliothek (`COALESCE(Freigabe, 18) <= Grenze`) prüft der Aufnahmedienst an einer Stelle für
   jeden Weg, auch für Bilder, jedes Segment und Serienregeln (eine Regel ist für ein Profil mit Grenze nur
   sichtbar, wenn eine ihrer Aufnahmen es ist). Nicht sichtbar heisst 404.
10. **Wiedergabe mit den vorhandenen Mitteln, gespeist aus Datei und Index.** Zwei Formen: «Original» (eine
    HLS-Playlist, die der Server aus dem Index bildet, Segmente sind Stücke der Aufnahmedatei, ohne ffmpeg) und
    «Wandlung» (der vorhandene Transcoder mit einer Quelle «Aufnahme»: Plan aus dem Index, ffmpeg und ffprobe
    bekommen die Daten über eine Pipe, nie einen Pfad, über eine eigene Startfunktion). Kein Lauf geht über eine
    Naht; jeder Abschnitt hat seinen eigenen Kopf. Eine laufende Aufnahme ist eine Playlist vom Typ `EVENT`, die
    wächst. Die Wiedergabe öffnet nie einen Empfang. Sitzungen, Fortschritt und Grenzen führt ein eigener
    Sitzungsdienst im Paket `recording`; die Zählung der Ströme und das Beenden von Sitzungen bekommen dafür
    gemeinsame Stellen für Bibliothek, Fernsehen und Aufnahmen.
11. **Testbetrieb über Herkunft, nicht über einen Schalter am Fernsehen.** Aufnahmen und Serienregeln tragen,
    in welchem Betrieb sie entstanden sind; der Server führt nur aus, was im laufenden Betrieb entstanden ist.
    Das gilt beim Beginn, beim Wiederherstellen nach dem Start (vor allem anderen), beim Anwenden von
    Serienregeln (eine Aufnahme erbt die Herkunft ihrer Regel) und bei Löschliste und Abgleich. Zusammen mit der
    Marke im Ordner (Entscheid 7) führt eine Kopie von produktiv keine Pläne von produktiv aus und schreibt nicht
    in dessen Ordner. Die Schreibstellen bekommen in der Liste des Testbetriebs eine eigene Klasse. Der Entscheid
    vom 14. Dezember 2026 («Fernsehen wie produktiv») bleibt für das Schauen.

## Verworfen

| Variante | Grund |
|---|---|
| Eigene Verbindung zum Anbieter je Aufnahme | zweiter Weg an den Empfangsplätzen vorbei, zweite Engine; verstösst gegen DVR-001 und Abschnitt 7 des Auftrags |
| Aufnahme über ffmpeg (Remux beim Schreiben) | ein Fremdprozess je Aufnahme, CPU und Speicher im zeitkritischen Pfad; DVR-007 verlangt minimale Last, und der Ring liefert schon fertiges MPEG-TS |
| Den Pause-Speicher (ADR 0060) zur Aufnahme ausbauen | er gehört einem Player, ist flüchtig, wird beim Start gelöscht und kennt weder Konto noch Sendung; ein Umbau träfe die Pause und den Senderwechsel |
| Paket unter `internal/live` | der Wächter des Testbetriebs verbietet dort jeden Riegel; der Entscheid vom 14. Dezember müsste gelockert werden |
| Planung über das Job-System | Start auf die Minute, Abholen im Sekundentakt, Wiederaufnahme erst nach fünf Minuten; zu grob für pünktliche Starts und stundenlange Läufe |
| Aufnahmen als Titel einer Bibliothek (`items`) | DVR-009 verbietet es; Rechte, Startseite, Suche und Abgleich der Bibliothek würden Aufnahmen erfassen |
| Eine Datei für mehrere Konten, Hardlinks | DVR-010 verlangt je Konto eine eigene Datei |
| Eine Datei je Abschnitt | mehr Dateien und Sonderfälle bei Wiedergabe und Kontingent; eine Datei mit Index und Nähten reicht |
| Zeitstempel beim Schreiben neu setzen | Eingriff in den Datenweg und Fehlerquelle; der Index macht es unnötig |
| Umpacken nach MP4 oder MKV am Ende | zweite Kopie und Last ohne Bedarf; DVR-007 erlaubt es nur «falls nötig» |
| Wiedergabe über den Dateipfad im vorhandenen Transcoder | er verlangt eine bekannte Dauer und liest mit Zeitsuche; an einer wachsenden Datei mit Nähten liefert das falsche Grenzen und fehlende Segmente |
| ffmpeg am Dateiende mitlaufen lassen | Prozess ohne festes Ende je Zuschauer; Läufe mit fester Grenze sind einfacher und begrenzt |
| Aufnahmeordner nur aus der Umgebung (wie der Pause-Ordner) | DVR-015 verlangt die Festlegung in der Verwaltung |
| Aufnahmen im Testbetrieb ganz sperren | die Abnahme auf dev wäre nicht möglich; die Herkunftsmarke schützt, was der Auftrag verlangt |
| Erneutes Öffnen des Empfangs alle 30 s über den Weg der Zuschauer (Fassung 1) | jedes Öffnen liefe die ganze Folge der Wiederverbindungen durch (sechs Verbindungen in rund 18 s), stundenlang, und verlängerte die Sperrzeit des Zugangs; der ruhige Dauerversuch ist vorhanden und schont den Anbieter |
| Platz zwischen den Versuchen freigeben | ein Zuschauer nähme ihn, und die laufende Aufnahme wäre zugunsten eines neuen Zuschauers unterbrochen (DVR-001) |
| `tapRead` des Pause-Abzweigs als Lesefunktion (Fassung 1) | es endet bei einer neuen Generation und nennt Einstiegspunkte, die der Ring später verwirft |
| Ein Lauf des Transcoders über eine Naht | Zeitstempel springen, Format und Auflösung können wechseln; ein Kopf je Sitzung reicht dann nicht |
| Eigener Zweck `forRecording` in der Platzverwaltung (Fassung 1) | die Platzverwaltung braucht die Unterscheidung nicht; sie liegt im Mitschnitt |
| Obergrenze gleichzeitiger Aufnahmen je Konto | dritte Grenze neben Plätzen und Kontingent, im Auftrag nicht vorgesehen; als Alternative offen (Konzept 32, O-9) |
| Reservierung der erwarteten Grösse im Kontingent | DVR-002 verlangt eine Zulassungsgrenze nach tatsächlich belegtem Platz; die Grösse ist vorher nicht bekannt |

## Folgen

- **`live`:** der Mitschnitt mit eigener Lesefunktion und Endgrund, ein Zähler der Mitschnitte am Empfang, der
  Dauerversuch für Empfänge mit Mitschnitt, das Signal «Platz verfügbar», die Schonfrist für umschaltende
  Zuschauer, kein Nachlauf nach einer reinen Aufnahme, und ein Rückruf nach dem Laden der Programmdaten. Ring,
  Verteilung, Formen, Zappen, Bereithalten und Pause bleiben unverändert; ihre Tests bleiben unverändert grün.
  Der Eingriff ist ein eigenes Baupaket mit eigener Architekturprüfung.
- **Programmdaten:** Der Leser behält Folgenangaben (`episode-num`, `category`, `date`); `live_programmes`
  bekommt Spalten.
- **Transcoder:** Quelle «Aufnahme». Sie ist nicht rein additiv: Die Sitzung bekommt eine Schnittstelle für
  feste und wachsende Pläne und einen Kopf je Abschnitt; dazu eine eigene Argumentliste, eine eigene Playlist
  und eine eigene Startfunktion. Der Weg der Bibliothek darf sich im Verhalten nicht ändern; die vorhandenen
  Tests des Transcoders sind der Pflichtnachweis.
- **Wiedergabe-Sitzungen und Limits:** ein zweiter Sitzungsdienst neben dem der Bibliothek. Die Zählung der
  Ströme wird in drei Richtungen verdrahtet, das Beenden von Sitzungen über einen gemeinsamen Verteiler.
- **Daten:** Migrationen ab 00109, neue Tabellen `recordings`, `recording_rules`, `recording_meta`,
  `recording_images`, `recording_progress`, `recording_watch_time`, `recording_history`,
  `recording_deletions`; Spalten an `accounts`; Tabellenumbau für zwei neue Benachrichtigungsarten.
- **Vertrag 1.60.0, additiv:** Operationen unter `/live/recordings` (`scoped`, `x-clients: [app, tv]`) und unter
  `/admin/live/recordings` (`admin`); freiwillige Felder an `LiveProgramme` und `Stats`.
- **Betrieb:** Zusatzdatei `deploy/compose.recordings.yaml` für den beschreibbaren Aufnahmeordner;
  `scripts/env/refresh.sh` und `scripts/env/dev-deploy.sh` übernehmen sie nicht von produktiv.
- **Vorrang beim Anbieter:** Bei einem Zugang mit einem Platz belegt eine laufende Aufnahme den Zugang; ein
  Zuschauer bekommt für einen anderen Sender dieses Zugangs die Meldung «Plätze belegt». Das ist DVR-001. Das
  gilt auch, solange die Quelle der Aufnahme gestört ist, bis zum Ende des Fensters.
- **Kinderprofile:** Aufnahmen ohne bekannte Altersfreigabe bleiben für Profile mit Altersgrenze unsichtbar,
  auch wenn dieselbe Sendung live zu sehen war. Das ist DVR-006.
- **Nicht gemessen:** Last einer Aufnahme, Verhalten der Wandlung aus Index und Pipe, Verhalten von hls.js und
  Media3 an wachsenden Playlists. Die offenen Annahmen stehen im Konzept, 19.3; die meisten klärt je ein
  gezielter Test im Bau.
