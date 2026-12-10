# Konzept 31: unabhängige Prüfung und was aus ihr folgte

Stand: 10. Dezember 2026. Geprüft wurde Fassung 1 von [README.md](README.md) samt ADR 0059. Dieses Papier fasst
die drei Prüfberichte zusammen und sagt je Befund, was Fassung 2 daraus gemacht hat. Die Berichte selbst sind
Arbeitsunterlagen und liegen nicht im Repository.

## 1. Wer geprüft hat, und wie

| Prüfer | Auftrag | Ergebnis |
|---|---|---|
| Kritiker (OMC `critic`) | die 20 Fragen aus Abschnitt 26 des Auftrags (ohne Frage 16), Vollständigkeit gegen den Auftrag, innere Widersprüche, Prüfbarkeit der Abnahmen | «überarbeiten, nicht verwerfen»; 25 Befunde, davon 1 kritisch |
| Zweiter Architekt (OMC `architect`) | Technik des Datenwegs an Quelltext und Dokumentation von Media3, Browsern, Linux und Proxys; dazu Frage 16 («altes Konzept übernommen?») mit Lesezugriff auf das verworfene Konzept 30 | Grundweg für Android richtig; 15 Änderungen; Altlasten siehe Abschnitt 3 |
| Sicherheitsprüfer (OMC `security-reviewer`) | SSRF, Freigaben, Zugangsdaten, Rechte, Ressourcen, ffmpeg, Testbetrieb, Clients, rechtliches Minimum | 23 Befunde: 0 kritisch, 5 hoch, 9 mittel, 9 niedrig |

Keiner der drei hat am Konzept mitgeschrieben. Alle drei haben nur Dokumente, Quelltext und öffentliche
Dokumentation gelesen: keine Messung, kein Prototyp, kein Probecode, kein Zugriff auf Server oder Geräte, keine
echte Quelle. Eingearbeitet wurde in **einer** Runde; eine zweite Prüfrunde der Architektur gab es nicht (Auftrag:
keine Endlosschleifen). Fassung 2 hat danach ein Verifier (OMC `verifier`) nur auf innere Stimmigkeit und gegen
dieses Papier gelesen: 14 kleine Unstimmigkeiten (Zahlen, Verweise, eine unmögliche Testanordnung), alle behoben.

## 2. Die Fragen des Auftrags

| # | Frage | Urteil der Prüfer zu Fassung 1 | Folge in Fassung 2 |
|---|---|---|---|
| 1 | Schnellstmögliche sinnvolle Architektur? | Android ja. Browser nur, wenn die Wandlung schon läuft; die Schätzung dort war geschönt | Zeiten in 6.1 und 17.1 breiter und ehrlicher; Wandlung läuft für warme Nachbarn mit (5.5) |
| 2 | Unnötige Wartezeiten? | Ja: Zapp-Ruhe 0,4 s für alle, vorsorgliche Wartezeit 1 s nach jedem Schliessen, Nachbarn erst nach 2 s | Geladen wird sofort (6.4); Sperrzeit nur, wenn ein Anbieter sie verlangt hat (5.6); Nachbarn sofort (7.2) |
| 3 | Entfernbare Komponenten? | Eigener Lader im Browser; zweite Container-Form für Handys | Browser nutzt das vorhandene hls.js; Handys ohne Tondecoder bekommen MPEG-TS wie alle Android-Geräte (5.5, 11.3) |
| 4 | Unnötige Komplexität? | Viele Stellschrauben; vier Sonderregeln im Testbetrieb | Verweilzeit der Nachbarn gestrichen; Testbetrieb auf eine Regel mit einem Wert aus der Umgebung gebracht (5.11). Die Zahl der Vorgaben bleibt hoch (Liste in 21.6) |
| 5 | Etablierte Bibliotheken? | hls.js und das Radio-Relais blieben ungenutzt | hls.js gewählt; Abschnitt «Vorbild Webradio» (4.4) |
| 6 | Langfristig stabil? | Überwiegend. Lücken: bereitgehaltener Sender wird nach Störung nie wieder warm; Überlauf der Zeitstempel; **Uhren von Gerät und Sender laufen auseinander** | Ruhiger Dauerversuch (5.7); Überlauf ausgenommen (5.7); Regel «Abstand zu Live halten» (11.1) |
| 7 | Multicast ausserhalb des Quellnetzes? | Technisch ja. «Nur im Heimnetz» versagte still hinter einem Reverse Proxy | Erkennung beschrieben, im Zweifel gesperrt (8.6, K31-S-10) |
| 8 | Xtream ausreichend? | Formular mit drei Feldern fehlte; Bauregel der Strom-Adresse offen | ergänzt (9.1, 10.1, 11.6, K31-F-05) |
| 9 | Anbieterlimits eingehalten? | Im Normalfall ja. Überschreitbar durch zwei Quellen desselben Zugangs, Prüfabrufe ohne Platz, Neustart mit sofortigem Bereithalten, nachzählende Anbieter | Zähler je Zugang; jeder Abruf über den Zähler; verzögertes Bereithalten nach dem Start; gelernte Sperrzeit (5.6, K31-F-08) |
| 10 | Pause nur im Gerät? | Ja. Auf Android fehlte der eigene Leser (sonst trennt der Server); im Browser sprang die Regel zur Sendekante die Pause weg | eigener Leser und Stücke je Verbindung (12.1); im Browser die Bibliothek |
| 11 | Freigaben einfach und sicher? | Einfach ja. Sicher nicht: zu grob (nur Adresse und Port), über Quellen hinweg wiederverwendbar, einzelne Heimnetz-Adresse versteckbar | Freigabe mit Pfad, je Quelle, getrennt nach Art, nie freigebbare Ziele (8.4, K31-S-02, S-08) |
| 12 | Beeinträchtigt der EPG den Datenweg? | Nein | – |
| 13 | Ziele nachvollziehbar? | Überwiegend; einzelne Posten zu günstig | 6.1, 6.2, 17.1 überarbeitet; «kalt unter 1 s» ausdrücklich als nicht erreichbar benannt |
| 14 | Schätzungen als Messungen ausgegeben? | Nein. Zwei Belege trugen nicht (`igmp_max_memberships` zählt je Socket; eine Zeitangabe stand nicht in RFC 6285) | beide Stellen berichtigt (5.6, 4.1) |
| 15 | Für Homelabs passend? | Ja. Wandlungen laufen neben den Transcoding-Plätzen | als Risiko R-14 benannt, eigene Grenze, niedrige Priorität |
| 16 | Altes Konzept übernommen? | siehe Abschnitt 3 | siehe Abschnitt 3 |
| 17 | Einfachere Lösung? | Für Android nein. Für den Browser hls.js; für den Begleiter die Übergabe des Sockets | beides übernommen (11.3, 8.2) |
| 18 | Bestehende Funktionen beeinträchtigt? | Webradio nein. Testbetrieb und Abnahme ja (kritisch) | 5.11 neu, offener Entscheid 21.5 |
| 19 | Unnötige Funktionen? | «Sparsamere Fassung für unterwegs» war erfunden | zu den Ideen verschoben |
| 20 | Entspricht dem Motto? | Überwiegend; «einfach» litt am Eigenbau im Browser | siehe 3 und 17 |

## 3. Altlasten: Wurde ein altes Konzept übernommen?

Der zweite Architekt hat das verworfene Konzept 30 aus der Git-Historie gelesen, nur für diesen Vergleich.

**Sein Befund:** Nichts ist abgeschrieben. Der Kern des Datenwegs ist aber derselbe wie in Konzept 30: ein Empfang
je Sender, ein Ring im Arbeitsspeicher, Start ab einem etwas älteren Einstiegspunkt als Stoss, jeder Bruch beendet
den Abruf, Empfangsplatz vor dem Öffnen, Pause im Gerät mit Cache-Ordner. Die meisten dieser Punkte sind in
Konzept 31 mit fremden Quellen belegt (das Muster steht so in SRS, msd_lite und TVHeadend) und in 4.3 gegen
Alternativen gestellt. Drei Zahlenwerte standen ohne eigene Herleitung da und stimmten mit dem alten Konzept
überein: 0,5 s Startpunkt, 10 s Schreibfrist, 60 s Nachlauf. Umgekehrt fehlten zwei sachlich richtige Punkte des
alten Konzepts (Ausgleich der Uhren, eigener Leser für die Pause); der Prüfer wertet das als Zeichen gegen eine
blinde Übernahme und hat beide unabhängig am Quelltext von Media3 hergeleitet.

**Was daraus folgte:**

- Die drei Werte sind in Fassung 2 hergeleitet oder als blosse Einstellung gekennzeichnet: Der Startpunkt folgt aus
  dem Startpuffer (5.4), die Schreibfrist aus der Länge des Rings (5.4), der Nachlauf ist eine einstellbare Wahl
  ohne Beleg (7.2).
- Anderes ist in Konzept 31 eigenständig oder gegenläufig: Begleiter statt Server im Host-Netz, ffmpeg für die
  Wandlung, Bibliothek im Browser, Programmdaten in der Hauptdatenbank, Bereithalten durch den Administrator,
  genaue Freigaben, keine Messphase.

**Ehrliche Einschränkung:** Konzept 31 hat dieselbe Hauptsession geschrieben, die auch an Konzept 30 gearbeitet
hat. Recherche und Architekturvorschlag kamen von frischen Agenten ohne Zugriff auf die alten Papiere, und alte
Messwerte, Prototypen und Entscheide wurden nicht herangezogen. Dass der Kern trotzdem gleich aussieht, lässt sich
auf zwei Arten lesen: als naheliegende Lösung für diese Anforderungen, oder als Prägung. Die Prüfung kann das
zweite nicht ausschliessen. Belegt ist nur, dass jeder Baustein des Kerns heute eine eigene, fremd belegte
Begründung hat und dass die verglichenen Alternativen (4.3) aus dem Auftrag stammen, nicht aus dem alten Papier.

## 4. Befunde und Umsetzung

### 4.1 Kritisch und hoch

| Befund | Umsetzung |
|---|---|
| Testbetrieb sperrte Xtream-, HTTP- und HLS-Quellen ganz; test und dev laufen immer im Testbetrieb, also wäre keine Abnahme vor produktiv möglich gewesen | 5.11: Zahl der Empfänge aus der Umgebung des Containers, ohne Angabe 0; offener Entscheid 21.5 |
| Einstiegspunkt falsch bestimmt («Parametersatz am Bildanfang»); Media3 startet H.264 ohne IDR in der Grundeinstellung nicht | 5.4, 11.2 |
| Kein Ausgleich zwischen der Uhr des Geräts und der des Senders: Stocken oder wachsender Rückstand nach Stunden | 11.1 |
| Anbieterlimit überschreitbar (zwei Quellen eines Zugangs, Prüfabrufe, Neustart) | 5.6 |
| Freigaben nur auf Adresse und Port: eine fremde Liste könnte beliebige Pfade auf einem freigegebenen Gerät im Heimnetz aufrufen | 8.4, K31-S-02 |
| Bündel und Wiederverwendung: eine Heimnetz-Adresse versteckt sich unter hunderten Gruppen; eine zweite Quelle erbt Zugriff | 8.4, K31-S-08 |
| Die vorhandene Redaction kennt die Zugangsdaten von Xtream nicht (Parameter, Pfad); Fehlertexte von Jobs werden ungefiltert gespeichert | K31-S-01, 5.10 |
| Go schickt bei Weiterleitungen einen `Referer` mit der alten Adresse, bei Xtream also mit dem Passwort | K31-S-01 |
| ffmpeg liest fremde Ströme und erbt heute die ganze Umgebung des Servers mit allen Schlüsseln | K31-S-11 |

### 4.2 Wichtig und mittel

| Befund | Umsetzung |
|---|---|
| «Nur im Heimnetz» und der Weg ausser Haus übersahen Reverse Proxy und fremde Proxy-Dienste | 8.6, 19.2, K31-S-10, 21.4 |
| «Der jüngste Wunsch gewinnt» galt über Geräte hinweg; Multicast-Beitritte liefen nacheinander | 5.6, 6.4, K31-S-07 |
| Form «Kompatibel» unvollständig beschrieben (Kopf je Prozess, Nahtstellen, Start, Neustart je Generation) | 5.5 |
| HLS-Quellen: Start beim jüngsten Segment führt zu regelmässigem Stocken; getrennte Tonspur unbehandelt; keine Grenzen | 5.3, 9.4, K31-S-13 |
| Neue Generation bei jeder Fassung der Programmtabelle wäre zu oft | 5.7 |
| Stille während einer Störung: Lesefristen von Gerät und Proxy laufen ab | Lebenszeichen, abgestimmte Fristen (5.4, 5.7) |
| Begleiter prüfte selbst zu wenig; Datenstrom durch den Begleiter unnötig | 8.2, K31-S-08 |
| Recht «wie das Wunschrecht» hätte Kinderprofile ausgeschlossen; Spalte an der Einladung fehlte | 14, 5.9, K31-F-60 |
| Programmdaten und Antworten ohne Grenze nach dem Entpacken | 13.2, K31-S-06 |
| Logos: SVG vom eigenen Ursprung, Abruf auf Anfrage eines Zuschauers | K31-S-05 |
| Verbindungen über Quellen hinweg geteilt; Entzug ohne Wirkung auf ruhende Verbindungen | K31-S-12 |
| `sandboxguard` findet GET-Abrufe und Beitritte heute nicht | 5.11, K31-S-09 |

### 4.3 Klein

Rückstand bei langer GOP (17.1), Vorrang im Ring (5.4), Aussagen zu `netguard` und `go-astits` berichtigt (8.4,
4.4), Zuordnung der Anforderungen zu den Paketen vervollständigt (20), Abnahmen mit Uhr-Attrappe statt Echtzeit
(2.2, 18), «Freigabezeit» in «Sperrzeit» umbenannt, `active_cons` als Hinweis (5.6), Antwort «Plätze belegt» ohne
Personen (5.6), Fehlerklassen statt Fehlertexte für Ziele im Heimnetz (9.1), verschlüsseltes MPEG-TS erkannt
(9.4, K31-S-14), keine Vorlagen fremder Kennungen (10.2), Abrufe mit Cookie nur vom eigenen Ursprung (K31-S-04),
Reihenfolge der Prüfungen vor jedem anderen Fehler (5.8), Pause-Dateien im internen Speicher (12.2), Hinweis bei
Anbietern ohne HTTPS (10.2), Kennung je Player statt je Sitzung (6.4).

### 4.4 Nicht übernommen, mit Grund

| Vorschlag | Warum nicht |
|---|---|
| Den HLS-Leser des Radios mitbenutzen statt `gohlslib` | Hiesse, Code des Radios anzufassen oder zu teilen; der Auftrag verbietet Änderungen am Webradio. Übernommen ist das Muster |
| Jede Heimnetz-Adresse einzeln bestätigen | Der Auftrag verlangt gebündelte Freigaben. Stattdessen: getrennt nach Art und sichtbar aufgeführt |
| Multicast nur aus drei festen Adressbereichen | Anbieter benutzen auch andere Bereiche. Gesperrt sind die Steuerbereiche des Heimnetzes |
| Nachbarsender auch bei Anbietern mit freien Plätzen | Jeder Nachbar wäre eine weitere Verbindung beim Anbieter im Sekundentakt (7.2) |
| Eigener offener Entscheid «Weg ausser Haus hinter einem fremden Proxy» | Das ist eine Frage des Betriebs, keine des Konzepts: SlouchCat baut kein VPN und ändert kein Netz. Beschrieben als Einschränkung mit den Wegen des Betreibers (19.2) |
| Abschottung von ffmpeg mit Landlock; Härtung der Haupt-Compose-Datei | Beträfe alle ffmpeg-Aufrufe und jede bestehende Installation, nicht nur Fernsehen. Als Idee vermerkt (21.6) |
| Eigene Grenze «zwei Sender je Profil» | Die vorhandene Grenze «gleichzeitige Ströme» des Profils deckt es |
| Bei einem Platz einen laufenden Verbindungsaufbau nie abbrechen | Verlängerte jeden Wechsel; die Zapp-Ruhe für knappe Zugänge und die gelernte Sperrzeit decken den Fall |
| Automatisch auf den gemeldeten HTTPS-Port eines Xtream-Anbieters wechseln | Gemeldete Ports sind unzuverlässig; es bleibt beim Hinweis |
| Fuzz-Test des Paketprüfers | Der Auftrag verlangt kurze, wiederholbare Tests; es bleibt bei Tabellentests mit kaputten Paketen |
| Das Konzept um rund 10 % kürzen | Nicht gelungen: Fassung 2 ist länger als Fassung 1, weil die Befunde Regeln ergänzt haben |

## 5. Was offen bleibt

- Die zwei Fragen, die beide Prüfer als Entscheid für Marco benannt haben, standen in 21.2 (Browser) und 21.5
  (Testbetrieb). Marco hat am 10. Dezember 2026 alle fünf Entscheide aus Abschnitt 21 wie empfohlen getroffen.
- Ob Media3 den Decoder beim Wechsel wirklich behält, ob die Übergabe des Sockets zwischen zwei Containern
  überall trägt, und alle Zeitangaben: Annahmen, Liste in 19.3. Sie klären sich am fertigen Stück, nicht vorher.
- Belege, die nicht am 10. Dezember 2026 nachgelesen wurden, sind in Abschnitt 22 so vermerkt (Q30, Q31).
