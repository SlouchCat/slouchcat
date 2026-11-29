# ADR 0046: Live-TV als eigener Bereich

- Status: **vorgeschlagen** (28. November 2026, Konzept 28). **Live-TV ist kein Nicht-Ziel mehr (Frage 37,
  Konzept 28). Stand: Konzept freigegeben (29. November 2026); Baufreigabe der Stufen 0 bis 6 am 29. November 2026
  (dritter Nachtrag zu Frage 37), Bau läuft. Die Stufen H, L, W und E haben keine Baufreigabe; für sie gilt dasselbe
  wie für ein Nicht-Ziel.** Das Nicht-Ziel ist mit Frage 37 aufgehoben. Dieses ADR nennt die Ausnahmen von
  ADR 0025, ADR 0032, ADR 0045 und Regel 3, die Live-TV braucht; «angenommen» wird es mit Stufe 0 (Planschritt
  0.3). Stand 28. November 2026: Marcos Antworten auf die 69 Fragen E-28-01 bis
  E-28-69 sind eingearbeitet (Entscheid Punkt 1, 5 und 7); nach Review 8 ist E-28-46 (a) als fünfte Abweichung
  benannt, und Festlegungen des Koordinators sind als solche gekennzeichnet. Am 29. November 2026 hat Marco das Konzept freigegeben (zweiter Nachtrag zu Frage 37) und am selben Tag die Baufreigabe der Stufen 0 bis 6 erteilt, die Messungen der Stufe V ersatzlos gestrichen (dritter Nachtrag zu Frage 37). Der Status bleibt bis Planschritt 0.3 «vorgeschlagen» und wird dort «angenommen».
- Quelle: Konzept `docs/planning/28-live-tv/` (vor allem `02-grundsatzentscheide.md` Abschnitte 1, 3 und 4,
  `03-fachkonzept.md` Abschnitt 1.2, `04-architektur.md` T-1 bis T-29 und Abschnitt 11, `12-sicherheit.md`,
  `18-umsetzungsplan.md` Stufe 0); **Frage 37** in `docs/planning/04-entscheidungen.md` mit Marcos Antworten
  E-1 bis E-4; Wortlaut des Auftrags `docs/planning/28-live-tv/anhang/auftrag-2026-11-28.md` (21
  Grundsatzentscheide LTV-001 bis LTV-021, Ausschlussliste Abschnitt 16); Marcos Antworten vom 28. November
  2026 in `docs/planning/28-live-tv/20-offene-entscheidungen.md` (E-28-01 bis E-28-69)
- Kein Vertrag, keine Migration. Vertragsfassung und Migrationsnummern vergibt der Bau.
- Betroffene Spec-IDs: K-3 (Altersstufe), K-5 (Schauzeit), W-8 (Stream-Grenzen), B-1 (Medien nur lesend),
  A-6 (Benachrichtigungen), A-9 (keine Geheimnisse in Protokollen); neuer Baustein L (Live-TV), der mit Stufe 0
  in die Spec kommt
- Harte Regeln: 2 (Sender, Sendungen und Aufnahmen sind keine Titel), 3 (FFmpeg nur in `transcode`),
  4 (Schreiben nur über `paths`), 6 (Live-HLS als `http.Handler`), 7 (`x-visibility`, `x-clients`),
  10 (Zugangsdaten von Quellen nie im Log), 11 (benannte Ausnahme «Live-TV»), 12 (Entscheid im Server)

## Kontext

Live-TV, EPG und DVR waren seit der Spec Version 1 Nicht-Ziele («Musik, Fotos, Live-TV und DVR»), bestätigt in
Frage 23 («Musikbibliothek, Fotos, Live-TV und DVR bleiben Nicht-Ziele»). Am 28. November 2026 hat Marco
entschieden, dass Live-TV einen eigenständigen Funktionsbereich bildet: Internetfernsehen aus IPTV-Quellen mit
Programmzeitschrift, persönlichem Timeshift und Aufnahmen, festgelegt in 21 verbindlichen Grundsatzentscheiden.
Der Auftrag wurde für ein altes Repo geschrieben; Marco hat am selben Tag entschieden, dass er für das aktuelle
Go-Produkt gilt (E-1).

Das nächste Vorbild ist das Webradio (ADR 0025): Live-Ströme ohne Titel, über den Server geleitet, mit
Zeitversatz. Drei seiner Regeln binden aber nur das Radio und widersprechen dem Auftrag, wenn man sie übernähme:
der Puffer nur im Arbeitsspeicher, «keine Sender im lokalen Netz» und «alle Profile, ohne Schalter». Dazu
kollidiert der Auftrag mit dem Altersmodell (K-3), mit «nichts löscht automatisch» (ADR 0032), mit «ein Recht
folgt der Altersgrenze» (ADR 0045) und mit «Medien nur lesend» (B-1).

## Entscheid

1. **Live-TV ist ein eigener Funktionsbereich, kein Medientyp der Bibliothek.** Sender, Sendungen und Aufnahmen
   sind keine Titel (`items`); sie erscheinen nie auf der Startseite, in Top Picks, Sammlungen, Merkliste oder
   Downloads der Bibliothek. Sendungen erscheinen nicht in der allgemeinen Suche; die Programmsuche gibt es nur
   im Live-TV-Bereich (entschieden am 28. November 2026, E-28-23 (a)). Aufnahmen stehen nur in «Meine
   Aufnahmen» des Profils. Umfang: LTV-001 bis LTV-021 mit Marcos Antworten E-1 bis E-4 und E-28-01 bis
   E-28-69.
   **Marcos Entscheide** sind die 21 Grundsatzentscheide, E-1 bis E-4 und seine Antworten vom 28. November
   2026 auf die 69 Fragen E-28-01 bis E-28-69 (`20-offene-entscheidungen.md`). **Von Marco bestätigt
   (E-28-59)** sind die früheren Auslegungen des Koordinators AU-1 bis AU-4 und AU-9; sie heissen nicht mehr
   Auslegung: Der Administrator setzt die drei Rechte je Konto als Deckel, das Hauptprofil die seiner Profile
   (AU-1); Live-TV zählt zu den bestehenden Grenzen und zur Schauzeit (AU-2); Quellen im Heimnetz nur vom
   Administrator, an festen Zielen je Quelle (AU-3); «Kinderprofil» heisst jedes Profil mit wirksamer
   Altersgrenze unter 18 (AU-4); kein eigener Dienst von Slouchcat im Internet für Live-TV (AU-9). Einzeln
   entschieden: Fire TV bleibt Nicht-Ziel und wird nicht betrachtet (E-28-60 (b); Punkt 7); Plattform-Streams
   (YouTube, Twitch) werden nicht eigens unterstützt, Aufnahmen davon bleiben verboten (E-28-61 (a)); Download
   und Offline von Aufnahmen sind nicht geplant (E-28-62 (a)); Safari, iPhone und iPad werden gebaut wie die
   übrigen Browser, sind aber nicht geprüft und nicht zugesagt, bis ein Gerät da ist (E-28-12 (b)).
2. **Ein Dienst im Serverprozess** (T-1). Empfang, Verteilung, Sitzungen, Aufnahmen und der Planer laufen als
   Dienst `live` im bestehenden Prozess mit eigener Laufschleife, wie das Radio. Das bestehende Jobsystem
   bekommt nur Stapelarbeit (Listen- und EPG-Import, Logos, Prüfungen, Aufräumen). Kein zweiter Container, kein
   Microservice, keine externe Middleware, kein zweites Benutzer-, Rechte-, Job- oder Transcoding-System.
3. **Rechte:** drei Schalter «Live-TV», «Aufnahmen», «Timeshift» je Konto (Administrator setzt den Deckel) und je
   Profil (Hauptprofil des Kontos); wirksam nur, wenn beide an sind. Ohne Recht ist der Bereich unsichtbar: 404,
   nie 403. Live-TV zählt zu den bestehenden Stream-, Bandbreiten- und Auflösungsgrenzen und zur Schauzeit.
4. **Verhältnis zu bestehenden ADR:**

   | ADR | Was fortgilt | Was als benannte Ausnahme abweicht |
   |---|---|---|
   | 0001 Stack | Go, SQLite mit einer Schreibverbindung, eigene Job-Queue, ein Container | nichts; Abschnitt 5 des Auftrags (PostgreSQL, Redis, BullMQ, `.deb`) gilt nur im Sinn (E-1) |
   | 0003 HLS-Segmenter | gilt unverändert für Dateien (absolute Zeitachse, Suchmodell) | Live-HLS ist ein neuer Fall mit eigenem Segmentierer im Paket `live`; 0003 wird nicht geändert |
   | 0025 Webradio | Regel «FFmpeg sieht keine Anbieter-Adresse» gilt für Live-TV fort (T-4); Radio unverändert, ohne Aufnahmen, Puffer nur im RAM, keine lokalen Sender | A-3, A-9: Quellen im Heimnetz und Multicast nur für Live-TV; A-10: Weg W als einzige, noch nicht gebaute Ausnahme von «nur Pipes», nur mit erzwungener Sperre, erst nach M-10, nie im Netzmodus «host» (T-4) |
   | 0032 Dateien löschen | gilt für alle Bibliotheksdateien | A-4: Aufnahmen löscht Slouchcat nur nach Wahl des Profils; Puffer sind flüchtig |
   | 0041 Ton- und Spurfähigkeiten | Geräteprofil in der Entscheidung, additiv erweitert (T-12, T-14) | nichts |
   | 0045 Wunschrecht | gilt für das Wunschrecht unverändert | A-5: die drei Live-TV-Rechte folgen nicht der Altersgrenze |

5. **Benannte Ausnahmen** (je nur für Live-TV; Wortlaut und volle Grenzen `02-grundsatzentscheide.md` Abschnitt 4):

   | Nr. | Ausnahme | Grenze |
   |---|---|---|
   | A-1 | Nicht-Ziel «Live-TV und DVR» aufgehoben: Live-TV, EPG, Timeshift und Aufnahmen von **Fernsehsendern** | Webradio ohne Aufnahmen; kein DRM und keine Umgehung; Ausschlussliste Auftrag Abschnitt 16 bleibt; übrige Nicht-Ziele (auch Apple TV, webOS, Tizen und Fire TV; Fire TV nach E-28-60 (b)) unverändert; Plattform-Streams nicht eigens unterstützt (E-28-61 (a)); kein eigener Internetdienst (von Marco bestätigt, E-28-59) |
   | A-2 | Altersmodell (K-3, AN-1, Plan 10.2) gilt für Live-TV nicht; das Hauptprofil gibt Live-TV für ein Profil mit Altersgrenze frei, dann alle Sender des Kontos | nicht für Filme, Serien, Hörbücher, Podcasts und andere Bibliotheken; Administrator-Deckel bleibt |
   | A-3 | Quellen im Heimnetz, UDP, RTP und Multicast; seit dem 28. November 2026 erweitert auf **EPG-Quellen im Heimnetz** (E-28-25 (a)) | nur vom Administrator, nur an festen Einzelzielen je Quelle: je Eintrag eine Adresse (/32 bzw. /128) mit einem Port; ein kleines Netz (bis /28 bzw. /124) oder bis 16 Ports nur mit zweiter Bestätigung und nie mit dem Gateway; Prüfung für jede Verbindung; Loopback, unspezifizierte Adressen, Link-Local und eigene Adressen nie. Für EPG-Quellen gilt dasselbe je EPG-Quelle (Einzeladresse mit Port, nie Loopback und nie der Server selbst); die Form (Spalte, API-Feld, Schema) steht in Stufe 2 fest, die Funktion und ihre Abnahme kommen in Stufe H. Logos und EPG-Bilder nur öffentlich |
   | A-4 | automatisches Löschen von Aufnahmen | nur nach Aufbewahrungsfrist oder «behalte die letzten N Folgen» des Profils; nie bei vollem Kontingent (E-4), nie eine laufende Aufnahme |
   | A-5 | Live-TV-Rechte ohne Kopplung an die Altersgrenze | nur «Live-TV», «Aufnahmen», «Timeshift»; Wunschrecht bleibt unter ADR 0045 |
   | A-6 | Hauptprofil sieht, löscht und spielt Aufnahmen seiner Profile mit Altersgrenze ab (E-3); dazu sieht es, nur lesend, deren geplante Termine und Regeln (E-28-43 (B)) | nur dasselbe Konto, nur Profile mit Altersgrenze: Die Aufnahme entstand mit Grenze **und** das Profil hat heute noch eine; es zählt die wirksame Grenze aus Profil und Konto (E-28-07, Teil A (b) und Teil B (a)). Abspielen nur mit bei ihm wirksamem «Live-TV»; Profile ohne Altersgrenze ganz privat; Administrator sieht keine Titel fremder Aufnahmen. Löscht das Hauptprofil eine Aufnahme, bekommt das Profil eine Meldung (E-28-43 (B)) |
   | A-7 | Slouchcat schreibt Aufnahmen und Puffer (B-1) | nur in eingerichtete Live-TV-Speicherorte, nur über `paths`, nie in Bibliotheksordner |
   | A-8 | Kinderprofil-Vertragstest zählt Live-TV nicht | Live-TV-Antworten tragen keine `ItemRef`; für Titel bleibt der Test unverändert |
   | A-9 | Netzmodus «host» und veröffentlichte UDP-Ports | nur als freiwillige Zusatzdatei, nie in der Standard-Compose-Datei, nur für Stufe H, mit vier benannten Folgen |
   | A-10 | Weg W: FFmpeg liest DASH und HLS mit fMP4 selbst, aber nur vom Weiterleiter des Servers (ADR 0025) | nur unverschlüsseltes HTTP an `127.0.0.1` auf Ersatzpfade; nur mit hart gesetzter Sperre; erst nach dem Beleg M-10; nie im Netzmodus «host»; ohne Sperre und M-10 wird Weg W nicht gebaut |
   | A-11 | Zusatz zu Regel 3: `execve` für die Hülle vor FFmpeg | nur im Paket `internal/transcode`, mit Argumentliste und eigener Umgebung |
   | A-12 | **Gilt** (entschieden am 28. November 2026, E-28-42 (a)): Hat das Konto kein Live-TV mehr, erreicht das Hauptprofil weiter die Aufnahmen des Kontos nach E-3 | nur Liste, Belegung und Löschen nach A-6; nicht das Abspielen (das bleibt an wirksames «Live-TV» gebunden); jede andere Live-Operation ohne Recht bleibt 404 |
   | A-13 | Umwandlung ohne Sperre: **entfällt, nicht gewählt** | Marco hat am 28. November 2026 E-28-04 (b) gewählt: Ohne wirksame Sperre gibt es keine Live-Umwandlung, nur den Direktweg. Die Wahl des Betreibers «Umwandlung ohne Sperre» (`12` F-1 (c)) wird nicht gebaut. Die Kennung A-13 bleibt mit diesem Vermerk stehen und wird nicht neu vergeben |

6. **Technische Einzelentscheide** T-1 bis T-29 stehen in `04-architektur.md`. Sie werden **nicht** hier
   festgehalten, sondern als eigene ADR mit der Baustufe, die sie baut.
7. **Fünf Abweichungen vom Auftrag auf Marcos Wort** (28. November 2026). Sie sind keine Auslegung: Marco hat
   sie als Antwort auf eine Frage gewählt, die ihm die Abweichung vom Wortlaut seines Auftrags offen nannte.

   | Antwort | Berührt im Auftrag | Was gilt |
   |---|---|---|
   | E-28-02 (b), E-28-29 (b) | LTV-017 (keine Verwaltung von Verbindungen je Anbieter) | Je Quelle gibt es **einen** Schalter «Vorladen für Sender dieser Quelle» (an oder aus). Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt: Er gilt für allen vorsorglichen Empfang ohne Abnehmer, also das Vorladen der Nachbarsender und die Strategie «automatisch», nicht für «dauerhaft» und «zeitgesteuert», nicht für Zuschauer, Aufnahmen und Prüfungen; bei einem Sender mit Strömen aus mehreren Quellen nimmt vorsorglicher Empfang den ersten Strom, dessen Quelle den Schalter an hat (`04` 6.1). Ab Werk ist das Vorladen global an und je Quelle aus. Es gibt keine Zahl je Quelle, kein Verbindungslimit und keine Reservierung. LTV-017 gilt im Übrigen weiter: Der Administrator verantwortet die Verbindungszahl. Die Laufzeitregel (Muster A und B, `04` 5.3) bleibt als Sicherheitsnetz und wird nicht über einen Neustart gemerkt (E-28-69 (a)) |
   | E-28-30 (a) | LTV-002 (Dauerempfang «unabhängig davon, ob jemand zuschaut») | Ein laufender Dauersender ohne Abnehmer (kein Zuschauer, keine Aufnahme) wird zurückgestellt, wenn ein Zuschauer oder eine Aufnahme sonst keinen Platz bekäme, und kommt von selbst wieder, sobald Platz ist. Der Dauerempfang ist nicht mehr lückenlos. Die Reihenfolge des Weichens (`04` 8.2) und das Weichen auch an einer Quelle im Ein-Strom-Betrieb (der Fragetext nannte dort «wer hat, behält» in beiden Varianten) sind eine Festlegung des Koordinators beim Nachzug, von Marco am 29. November 2026 bestätigt. Ein Dauersender mit Abnehmer weicht nie; einem Vorladen weicht ein Dauersender nie; eine laufende Wiedergabe und eine laufende Aufnahme werden nie beendet (E-28-40 (a)) |
   | E-28-10 (b) | LTV-019 Punkt 1 (einstellbarer Speicherort auch für den Startpuffer) | Der Startpuffer liegt immer im Arbeitsspeicher; einstellbar ist seine Grösse. Die Ortswahl und die zweite Bauform des Rings entfallen. Die Speicherorte für Timeshift und Aufnahmen bleiben wählbar |
   | E-28-60 (b) | LTV-014 («Berücksichtige … Fire TV») | Fire TV bleibt Nicht-Ziel des Repos und wird im Konzept nicht betrachtet: keine Prüfung auf Fire OS, kein eigener Client, keine Zusage |
   | E-28-46 (a) | Auftrag 15.1 («Account-Speicherlimits werden eingehalten»; LTV-008, LTV-019) | Eine laufende Aufnahme läuft zu Ende, auch über das Kontingent des Kontos; das Kontingent wird um höchstens eine Aufnahme überschritten, danach werden neue Aufnahmen abgelehnt. Nichts wird automatisch gelöscht (E-4) |

## Verworfen

| Alternative | Grund |
|---|---|
| Live-TV bleibt Nicht-Ziel oder wird nur als Idee in `docs/ideas/` geführt | Marcos Entscheid vom 28. November 2026 |
| Sender als `items`, Sitzungen in `playback_sessions` | zöge Sichtbarkeit, Altersregeln, Suche und Startseite der Bibliothek auf Sender (`04` Abschnitt 11) |
| eigener Live-TV-Dienst oder zweiter Container, externe Middleware (TVHeadend, Dispatcharr, Threadfin), MediaMTX oder go2rtc als Prozess | Auftrag Abschnitt 16 und Abschnitt 5 im Sinn; zweiter Serverprozess |
| Redis oder ein anderer Zwischenspeicher | zweiter Dienst; der Ring im Prozess leistet dasselbe |
| FFmpeg als Dauerempfänger je Sender | Adresse und Zugangsdaten in der Argumentliste, kein Netzschutz, Wiederverbindung als Blackbox |
| Regeln des Radios unverändert übernehmen (Puffer nur im RAM, keine lokalen Quellen, alle Profile ohne Schalter) | trägt für Video und für den Auftrag nicht (LTV-003, LTV-007, LTV-012) |
| Freigabe lokaler Ziele als Ja-Nein-Schalter | öffnet das ganze Heimnetz für jede Adresse einer Liste |
| Nichts je Quelle, oder eine Verbindungszahl je Quelle (E-28-02 (a), (c)) | Marcos Antwort vom 28. November 2026: der eine Schalter je Quelle (b) |
| Ein laufender Dauersender weicht niemandem (E-28-30 (b)) | Marcos Antwort: Zuschauer und Aufnahmen gehen einem ungeschauten Dauersender vor (a) |
| Wählbarer Speicherort für den Startpuffer (E-28-10 (a)) | Marcos Antwort: nur Arbeitsspeicher (b) |
| Fire TV berücksichtigen (E-28-60 (a)) | Marcos Antwort: bleibt Nicht-Ziel, wird nicht betrachtet (b) |
| Umwandlung ohne Sperre auf Wahl des Betreibers (A-13; E-28-04 (c)) | Marcos Antwort: nur mit Sperre (b) |

## Folgen

- Regel 11, Spec, Plan, Vision, Handover und Frage 37 sind schon in der Konzeptphase nachgeführt
  (`docs/planning/28-live-tv/21-aenderungen-an-dokumenten.md`) und nennen denselben Stand wie dieses ADR.
- Stufe 0 des Baus bringt: neue Schlüssel und Muster in der Redaction-Liste (Regel 10, `12-sicherheit.md`
  Abschnitt 5.4), Regel 8 für die TV-App und die Handy-App (sie bekommen Live-TV nach E-28-01 (c) in jeder
  Stufe: Tastentest und je Seite der Handy-App ein `XScreenTest` in derselben Stufe), Regel 3 für die Hülle vor
  FFmpeg (A-11), Riegel für `store/liveq`, die Härtung der Compose-Datei für alle Installationen nach einem
  Probelauf (E-28-03 (a)), eine kleine Umgebung ohne Geheimnisse und `RLIMIT_CORE 0` für **jeden**
  FFmpeg-Aufruf, auch für Filme, Untertitel und Bilder (E-28-68 (b); die volle Hülle mit Dateisperre bleibt
  Live-TV vorbehalten), und die Nachträge zu ADR 0025, 0029, 0032 und 0045.
- Neue Operationen tragen `x-visibility` und `x-clients` und fallen unter `docs/dev/VERTRAEGLICHKEIT.md`; nach
  E-28-01 (c) gilt die Verträglichkeitsregel ab der ersten Stufe für `app` und `tv`.
- Aufnahmen sind nie Teil der Sicherung (ADR 0009); ihre Zeilen in der Datenbank schon.
- Bekannte Grenze: Mit A-9 (Netzmodus «host») wird die Lücke «weltweite IPv6-Adresse im Heimnetz nicht
  erkennbar» wirksam; die Verwaltung und die Installationsanleitung nennen das.
- Marco hat am 28. November 2026 alle 69 Fragen E-28-01 bis E-28-69 beantwortet
  (`docs/planning/28-live-tv/20-offene-entscheidungen.md`, Abschnitt «Deine Antworten vom 28. November 2026»);
  dieses ADR nennt den Stand danach. «Konzept freigegeben» und «Baufreigabe einer Stufe» hat er damit nicht gesagt; das Konzept hat er am 29. November 2026 gesondert
  freigegeben, am selben Tag die Baufreigabe der Stufen 0 bis 6 erteilt (dritter Nachtrag zu Frage 37); die Stufen
  H, L, W und E haben keine Baufreigabe.
- Deaktivieren eines Senders beendet nichts Laufendes (T-29); eine entfernte oder geänderte Quelle beendet ihre
  Empfänger innert der Frist.

## Spec-Wortlaut, der hier abgelöst wird (ohne die Spec umzuschreiben)

- **Topologie** «Musik, Fotos, Live-TV zurückgestellt», **Constraint** «Architektur hält … Live-TV offen, baut
  sie aber nicht» und **Non-Goal** «Musik, Fotos, Live-TV und DVR»: Live-TV ist kein Nicht-Ziel mehr,
  Konzept freigegeben (29. November 2026), Baufreigabe der Stufen 0 bis 6 am 29. November 2026 (Nachträge vom 28. und
  29. November 2026 in der Spec).
- **K-3** und **B-1**: benannte Ausnahmen A-2 und A-7.
