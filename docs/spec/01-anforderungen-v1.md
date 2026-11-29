# Deep Interview Spec: Slouchcat – Vision und Anforderungen Version 1

## Metadata
- Interview ID: 1988ea7e-cb27-4242-876d-c7f32bfc0756
- Rounds: 19 (plus Runde 0 Topologie und Nachtrag Runde 20 vom 22. Oktober 2026)
- Final Ambiguity Score: 10 %
- Type: greenfield
- Generated: 2026-10-18
- Threshold: 0.2
- Threshold Source: default
- Initial Context Summarized: no
- Status: PASSED
- Sprache: Deutsch (Schweizer Schreibweise)

## Clarity Breakdown
| Dimension | Score | Weight | Weighted |
|-----------|-------|--------|----------|
| Goal Clarity | 0.90 | 0.40 | 0.360 |
| Constraint Clarity | 0.92 | 0.30 | 0.276 |
| Success Criteria | 0.85 | 0.30 | 0.255 |
| **Total Clarity** | | | **0.891** |
| **Ambiguity** | | | **0.109** |

## Topology
| Component | Status | Description | Coverage / Deferral Note |
|-----------|--------|-------------|--------------------------|
| Konten, Profile und Zugriff | active | Hauptbenutzer (E-Mail-Konto), Netflix-artige Profile, Altersstufen, PIN, Bibliotheksrechte, Schauzeit-Limits, Gäste per Einladung, Remote-Zugriff | Kriterien K-1 bis K-8 |
| Video-Bibliothek und Metadaten | active | Filme und Serien: Scannen, Erkennen, TMDB/TVDB, Versionen, Trailer, Extras, Pflegewerkzeuge | Kriterien B-1 bis B-9 |
| Hörbücher und Podcasts | active | Hörbücher mit Kapiteln, Podcast-Abos per Feed, Fortschritt je Profil | Kriterien H-1 bis H-4; **Musik, Fotos, Live-TV zurückgestellt** (Runde 4). *Nachtrag 28. November 2026: Live-TV ist kein Nicht-Ziel mehr (Frage 37, Konzept 28). Stand: Konzept freigegeben (29. November 2026); Baufreigabe der Stufen 0 bis 6 am 29. November 2026 (dritter Nachtrag zu Frage 37), Bau läuft. Die Stufen H, L, W und E haben keine Baufreigabe; für sie gilt dasselbe wie für ein Nicht-Ziel. Siehe Nachträge vom 28. und 29. November 2026 am Ende.* |
| Wiedergabe und Transcoding | active | Direct Play, GPU-Transcoding zu HLS, Tonemapping, Qualitätsregeln, Komfortfunktionen, Geräte-Fähigkeiten | Kriterien W-1 bis W-10 |
| Entdecken und Kuratierung | active | Startseite mit Karussell „User-Empfehlungen“ (bis Konzept 17 „Cat's Empfehlungen“) und fünf Reihen, Suche mit Filtern, Trakt-Top-Listen aus der eigenen Bibliothek, Favoriten mit Benachrichtigung (seit Konzept 20 Stufe 3: Merkliste mit Benachrichtigung, siehe E-8) | Kriterien E-1 bis E-9; **algorithmische Empfehlungen, Profil-Interaktion sowie Assistent, Zufall, Trailer-Reel und Themenlisten zurückgestellt** (Runden 6 und 18); Ausnahme seit 8. November 2026: anonyme Empfehlungen zwischen Profilen (Frage 25, ADR 0028) |
| Offline-Wiedergabe | active | Downloads einzelner Titel, Staffeln, Auto-Downloads, kein Ablauf, Profilregeln offline | Kriterien O-1 bis O-7 |
| Clients und Design | active | Web-App als PWA für Desktop, Handy, Tablet; eigenes Design-System; Admin-Oberfläche gleichwertig | Kriterien C-1 bis C-5; **TV-Apps und native Mobile-Apps zurückgestellt** (Runde 3). Seit 21. November 2026 Ziel: native Android-Handy-App (Frage 35, Konzept 27) und Android-TV-App (Frage 34, Konzept 26) |
| Server-Administration | active | Einrichtungsassistent, zentrale Verwaltung, Dashboard, Sicherung, Update-Hinweis, Benachrichtigungen, Statistiken, Ankündigungen | Kriterien A-1 bis A-9 |
| Integrationen | active | Radarr/Sonarr-Webhooks für schnelles Einlesen, Bazarr für Untertitel, Trakt (öffentliche Listen), YouTube-Trailer | Kriterien I-5, I-7, I-8; **Statusanzeige, Wünschen über Seerr, SABnzbd und die Steuerung der Arr-Dienste zurückgestellt** (Runden 12 und 20). *Nachtrag 17. November 2026: Ausnahme Wünsche über Seerr (Frage 33, Konzept 25, ADR 0037).* |

## Goal
Slouchcat ist ein selbst gehosteter, vollständig eigenständiger Media-Server für einen Haushalt und dessen eingeladene Gäste. Nutzer erleben ihn wie einen persönlichen Streamingdienst: Netflix-artige Profile mit Altersfreigabe und PIN, eine kuratierte Startseite mit „Cat's Empfehlungen“ (vom Hauptbenutzer gepflegte Top Picks), verlässliche Wiedergabe mit Transcoding und echte Offline-Wiedergabe. Server und Produkt sind gleichwertig: Die Admin-Oberfläche erhält dieselbe Design-Sorgfalt wie die Zuschauerseite, und die API ist von Anfang an für Fremd-Clients dokumentiert. Version 1 deckt Filme, Serien, Hörbücher und Podcasts ab, läuft als Docker-Stack auf Linux und wird über eine Web-App (PWA) bedient. Alle wichtigen Funktionen von Jellyfin sind enthalten; darüber hinaus Kuratierung, Schauzeit-Limits, Geräte-Fähigkeitsprofile, Trakt-Top-Listen aus der eigenen Bibliothek und Favoriten mit Benachrichtigung bei neuen Folgen (Nachtrag: seit Konzept 20 Stufe 3 durch die Merkliste abgelöst, siehe E-8). Radarr und Sonarr melden neue und geänderte Dateien per Webhook, damit sie ohne Verzögerung in der Bibliothek erscheinen.

## Constraints
- Betrieb ausschliesslich als Docker-Compose-Stack auf Linux (Heimserver oder NAS); GPU-Beschleunigung optional (NVENC, QuickSync, VAAPI). Kein natives Paket, keine Cloud-Variante in Version 1.
- Ein Server pro Haushalt. Hauptbenutzer-Konto mit E-Mail-Adresse; Profile darunter nur mit Namen; Gäste erhalten eigene Konten per Einladungslink.
- Genau ein Client in Version 1: Web-App als PWA für Desktop, Handy und Tablet. Offline-Speicher liegt im Browser; dessen Grenzen (Quota, iOS-Eviction) sind in der Architektur zu adressieren. *(Nachtrag 28. November 2026: Seit 21. November 2026 kommen die native Android-Handy-App und die Android-TV-App dazu, Fragen 34 und 35, siehe Non-Goals.)*
- Medientypen Version 1: Filme, Serien, Hörbücher, Podcasts. Architektur hält Musik, Fotos und Live-TV offen, baut sie aber nicht. *(Nachtrag 28. November 2026: Live-TV ist kein Nicht-Ziel mehr (Frage 37, Konzept 28). Stand: Konzept freigegeben (29. November 2026); Baufreigabe der Stufen 0 bis 6 am 29. November 2026 (dritter Nachtrag zu Frage 37), Bau läuft. Die Stufen H, L, W und E haben keine Baufreigabe; für sie gilt dasselbe wie für ein Nicht-Ziel. Live-TV ist ein eigener Bereich, kein Medientyp der Bibliothek. Musik und Fotos bleiben offen und ungebaut.)*
- Untertitel-Beschaffung erfolgt über Bazarr, nicht in Slouchcat. Anzeige und Umschalten vorhandener Untertitel sind Slouchcats Aufgabe.
- Wünschen von Inhalten erfolgt ausserhalb von Slouchcat direkt in Seerr (Overseerr/Jellyseerr); Slouchcat baut weder eine eigene Wunschverwaltung noch einen Seerr-Bereich (Runde 20). *(Nachtrag 17. November 2026, Frage 33, ADR 0037: Wünsche verwaltet Seerr. Slouchcat legt sie dort im Namen des Seerr-Benutzers des Kontos an, zeigt ihren Zustand und meldet die Verfügbarkeit; eine eigene Wunschverwaltung baut es nicht.)*
- YouTube-Trailer werden eingebettet oder gestreamt, nicht heruntergeladen (Nutzungsbedingungen). Die Suche nach passenden Trailern darf über eine KI-API laufen, muss aber nicht.
- Trakt liefert nur öffentliche Listen über einen Server-API-Schlüssel; kein Trakt-Login für Profile, kein Hochladen des Schauverlaufs.
- Solo-Entwicklung mit Claude Code und oh-my-claudecode-Agenten, keine feste Deadline. Erstes Etappenziel: vertikaler Durchstich (Bibliothek scannen, Film abspielen, Startseite) innerhalb der ersten Wochen.
- Design-Richtung: dunkel und kinoartig (Nähe zu Apple TV+ und Netflix): grosse Bildflächen, ruhige Typografie, wenig Rahmen und Linien, weiche Bewegung bei Fokus und Scrollen, eine Akzentfarbe je Profil wählbar, Posterfarben färben den Hintergrund dezent. Sehr modern, schön und vor allem ordentlich und übersichtlich; Übersichtlichkeit hat Vorrang vor Effekten.
- Sprache, Framework und Datenbank sind bewusst offen; der Plan entscheidet nach drei Kriterien: sehr stabil, läuft überall gut (Docker auf Linux, auch auf schwachem NAS), performant. Die Begründung muss für Nicht-Entwickler verständlich sein.
- Offline auf iOS: Version 1 liefert Offline in der PWA auf allen Plattformen mit ehrlichem Hinweis auf die Apple-Grenzen (Speicherlimit, Löschung nach sieben Tagen Inaktivität). Zeigt der Durchstich, dass Downloads auf dem iPhone verschwinden, wird eine native iOS-App als erste Ergänzung nach Version 1 eingeplant, nicht Version 1 verzögert.
- Dokumentation auf Deutsch (Schweizer Schreibweise), Code und Bezeichner auf Englisch.

## Non-Goals
- Musik, Fotos, Live-TV und DVR (spätere Versionen). Ausnahme seit 6. November 2026: Live-Webradio
  (Frage 23 im Entscheidungsprotokoll, Konzept 16, ADR 0025); Musikbibliothek und Aufnahmen von Webradio bleiben
  Nicht-Ziele. Ausnahme seit 28. November 2026: Live-TV mit EPG, Timeshift und DVR für Fernsehsender aus
  IPTV-Quellen (ADR 0046, angenommen am 29. November 2026). Live-TV ist kein Nicht-Ziel mehr (Frage 37, Konzept 28). Stand:
  Konzept freigegeben (29. November 2026); Baufreigabe der Stufen 0 bis 6 am 29. November 2026 (dritter Nachtrag
  zu Frage 37), Bau läuft. Die Stufen H, L, W und E haben keine Baufreigabe; für sie gilt dasselbe wie für ein
  Nicht-Ziel. Was ausgeschlossen bleibt, steht im Nachtrag vom 28. November 2026 am Ende. Fotos bleiben Nicht-Ziel.
- TV-Apps (Apple TV, webOS, Tizen, Fire TV) und native iOS-Apps (spätere Versionen). Ausnahme seit
  21. November 2026: die native Android-Handy-App (Frage 35 im Entscheidungsprotokoll, Konzept 27) und die
  Android-TV-App (Frage 34, Konzept 26) sind Ziel.
- Plugin-System oder Erweiterungs-Marktplatz.
- Automatische, algorithmische Empfehlungen („Weil du X gesehen hast") und Interaktion zwischen Profilen (Bewertungen, Empfehlungen untereinander). Ausnahme seit 8. November 2026: anonyme
  Empfehlungen zwischen Profilen (Frage 25 im Entscheidungsprotokoll, Konzept 18 Teil B, ADR 0028); Bewertungen,
  Kommentare und Nachrichten zwischen Profilen bleiben Nicht-Ziele.
- Entdecken-Hilfen „Was schauen wir heute?“-Assistent, Zufallsauswahl, Trailer-Reel und automatische Themenlisten (Kandidaten für Version 1.x, in Runde 18 nicht gewählt).
- Trakt-Konten je Profil, Scrobbling, Import von Trakt-Watchlists.
- Freigabe-Anfragen von Kinderprofilen an den Hauptbenutzer.
- Eigene Wunschverwaltung und ein Bereich „Wünschen“ über die Seerr-API in Slouchcat; Wünsche entstehen direkt in Seerr (Runde 20). Ausnahme seit 17. November 2026:
  Wünsche über Seerr (Frage 33 im Entscheidungsprotokoll, Konzept 25, ADR 0037). Seerr bleibt die Wunschverwaltung;
  Slouchcat legt an, zeigt den Zustand, zieht zurück und reicht für Administratoren Freigeben und Ablehnen durch.
  Slouchcat eröffnet für jedes Konto einen Benutzer in Seerr mit demselben Login, legt den Sammelbenutzer
  «slouchcat-gaeste» an und schreibt die Limits; die Seiten «Entdecken», «Filme», «Serien» und «Suche» zeigen Titel
  zum Anfordern. Eine eigene Wunschverwaltung bleibt Nicht-Ziel.
- Beschaffungsstatus aus Radarr/Sonarr am Titel und in der Suche („gewünscht“, „in Beschaffung“, „verfügbar“) sowie die Benachrichtigung bei Verfügbarkeit (Runde 20, Kandidaten für die Ideensammlung). Ausnahme seit 17. November 2026, nur beim
  Wunsch (Frage 33, ADR 0037): der Zustand eigener Wünsche aus Seerr, der Download-Fortschritt aus Radarr und Sonarr
  beim Wunsch («Meine Wünsche», Wunschkarte, Verwaltung) und die Benachrichtigung, wenn ein gewünschter Titel in
  Slouchcat abspielbar ist. Am Titel der Bibliothek, in Reihen und in der Suche bleibt ein Beschaffungsstatus
  Nicht-Ziel, ebenso der Suchfilter «in Beschaffung».
- Download-Fortschritt aus SABnzbd am Titel (Runde 20).
- Steuerung von Radarr, Sonarr, SABnzbd aus Slouchcat heraus (Qualitätsprofile, Warteschlangen). Ausnahme seit
  17. November 2026 (Frage 33, ADR 0037): Slouchcat legt in Radarr und Sonarr Tags an und hängt sie an Titel, um zu
  zeigen, welches Profil gewünscht hat. Warteschlange und Dateistand der gewünschten Titel liest es nur, für den
  Download-Fortschritt bei Wünschen, und ändert sie nie. Sonst nichts.
- Eigene Untertitel-Beschaffung (Bazarr übernimmt).
- Mandantenfähigkeit (mehrere gleichberechtigte Haushalte auf einem Server).
- Cloud-Betrieb, natives Installationspaket, Windows- oder macOS-Server. Ausnahme seit 21. November 2026
  (Frage 35, Konzept 27): zwei kleine Dienste im Internet, die Vermittlung für das Einrichten eines Fernsehers
  per Scan und die Push-Weiterleitung an die Handy-App. Sie halten keine Konten und keine Inhalte und sehen
  Pakete und Meldungen nur verschlüsselt. Der Server selbst läuft weiter nur beim Nutzer.
- Download von YouTube-Inhalten auf den Server.

## Acceptance Criteria

### Konten, Profile und Zugriff (K)
- [ ] K-1 Der Hauptbenutzer meldet sich mit E-Mail-Adresse und Passwort an; Profile darunter tragen nur einen Namen und optional ein Bild.
- [ ] K-2 Der Hauptbenutzer legt Profile an, ändert und löscht sie und setzt je Profil eine Altersstufe (FSK 0, 6, 12, 16, 18), eine optionale PIN und Bibliotheksrechte.
- [ ] K-3 Ein Profil sieht Inhalte über seiner Altersstufe nirgends: nicht auf der Startseite, nicht in Top Picks, nicht in der Suche, nicht in Sammlungen, nicht in Downloads. Negativtest mit Kinderprofil ist Pflicht für jede Liste. *(Nachtrag 28. November 2026: vorgesehene benannte Ausnahme für Live-TV nach Frage 37, siehe Nachtrag vom 28. November 2026 am Ende; für Titel der Bibliothek gilt K-3 unverändert.)*
- [ ] K-4 Der Wechsel in ein PIN-geschütztes Profil verlangt die PIN; falsche Eingaben werden gebremst.
- [ ] K-5 Je Profil lässt sich ein tägliches Schauzeit-Limit setzen; bei Erreichen stoppt die Wiedergabe mit Hinweis, und der Hauptbenutzer sieht einen Verlaufsbericht je Profil.
- [ ] K-6 Der Hauptbenutzer erzeugt Einladungslinks; ein Gast erstellt damit ein eigenes Konto mit eigenen Profilen und eingeschränkten Rechten.
- [ ] K-7 Der Hauptbenutzer entzieht Gastzugriff jederzeit; danach sind Sitzungen des Gastes sofort ungültig und seine Downloads nicht mehr abspielbar.
- [ ] K-8 Zugriff von ausserhalb des Heimnetzes funktioniert über HTTPS mit denselben Konten; alle Rechte werden serverseitig durchgesetzt.

### Video-Bibliothek und Metadaten (B)
- [ ] B-1 Der Admin legt Bibliotheken auf Ordner an (Typ Filme oder Serien) und bindet Medien read-only ein. *(Nachtrag 12. November 2026, ADR 0029 und ADR 0032: Die Vorgabe bleibt read-only. Einen Ordner, den der Betreiber selbst schreibbar einbindet, nutzt Slouchcat für neue Podcast-Folgen und, nur auf Befehl des Administrators, zum Löschen der Dateien eines Titels; nichts löscht automatisch.)*
- [ ] B-2 Dateien in üblicher Benennung (Plex/Jellyfin-Konvention) sowie NFO-Dateien werden korrekt als Film, Serie, Staffel, Folge erkannt.
- [ ] B-3 Metadaten und Bilder kommen von TMDB und TVDB in Deutsch und Englisch; Sprache ist je Profil wählbar.
- [ ] B-4 Änderungen im Ordner (neu, umbenannt, gelöscht) erscheinen ohne manuellen Scan innerhalb einer Minute.
- [ ] B-5 Mehrere Versionen desselben Films (4K, 1080p) erscheinen als ein Titel mit wählbarer Version.
- [ ] B-6 Falsch erkannte Titel kann der Admin manuell einem TMDB/TVDB-Eintrag zuordnen; die Zuordnung übersteht erneute Scans.
- [ ] B-7 Extras (Trailer, Making-of, gelöschte Szenen) aus Unterordnern werden erkannt und am Titel angezeigt.
- [ ] B-8 Zu jedem Film und jeder Serie wird automatisch ein YouTube-Trailer gefunden und eingebettet abgespielt; sind Trailer in mehreren Sprachen vorhanden, kann das Profil die Sprache wählen; der Admin kann den Trailer manuell ersetzen.
- [ ] B-9 Pflegewerkzeuge zeigen Duplikate, Titel ohne Metadaten oder Bilder, verwaiste Datenbankeinträge und nicht abspielbare Dateien und erlauben deren Bereinigung.

### Hörbücher und Podcasts (H)
- [ ] H-1 Hörbuch-Bibliotheken erkennen Bücher mit Kapiteln (aus Dateien oder Kapitelmarken) und zeigen Autor, Sprecher, Cover.
- [ ] H-2 Podcasts werden per Feed-URL abonniert; neue Episoden erscheinen automatisch.
- [ ] H-3 Fortschritt wird je Profil und Titel gespeichert, auch mitten in einem Kapitel; Wiedergabegeschwindigkeit ist einstellbar.
- [ ] H-4 Hörbücher und Podcasts unterliegen denselben Profil-, Altersstufen- und Offline-Regeln wie Video.

### Wiedergabe und Transcoding (W)
- [ ] W-1 Kann das Gerät Datei und Codec abspielen, erfolgt Direct Play ohne Umwandlung.
- [ ] W-2 Andernfalls wird automatisch zu HLS transcodiert, mit GPU wenn vorhanden, inklusive HDR-zu-SDR-Tonemapping.
- [ ] W-3 Ein 4K-HEVC-Film startet im Handy-Browser in unter fünf Sekunden; Spulen funktioniert auch im laufenden Transcode.
- [ ] W-4 Tonspur und Untertitel lassen sich während der Wiedergabe wechseln; Untertitel werden als Text oder eingebrannt geliefert, je nach Gerät.
- [ ] W-5 Fortschritt wird je Profil gespeichert und auf allen Geräten fortgesetzt.
- [ ] W-6 Der Admin sieht laufende Streams mit Profil, Gerät, Titel, Qualität und Transcoding-Status und kann Streams beenden.
- [ ] W-7 Der Admin sieht je Gerät Eigentümer, letzten Kontakt und ein Fähigkeitsprofil (unterstützte Container, Video- und Audio-Codecs, maximale Auflösung, HDR).
- [ ] W-8 Je Profil und je Gast lassen sich Bandbreite, maximale Qualität und Anzahl gleichzeitiger Streams begrenzen; im Player ist die Qualität manuell wählbar.
- [ ] W-9 Intro und Abspann lassen sich überspringen, die nächste Folge startet automatisch, Kapitelmarken sind anwählbar.
- [ ] W-10 Trailer lassen sich von der Detailseite aus abspielen.

### Entdecken und Kuratierung (E)
- [ ] E-1 Die Startseite beginnt mit einem Karussell „User-Empfehlungen“ (die Empfehlungen der Profile, E-2; bis Konzept 17 „Cat's Empfehlungen“); darunter folgen die Reihen Weiterschauen, Neu hinzugefügt, Merkliste sowie Sammlungen und Genres.
- [ ] E-2 Die Profile des Besitzerkontos empfehlen Titel anonym über den Stern der Titelseite; jeder Titel steht einmal in der Liste, neueste Empfehlung zuerst, für alle Profile aller Konten, die ihn sehen dürfen. Eine Empfehlung läuft N Tage nach der jüngsten Empfehlung des Titels ab (ab Werk 60, einstellbar 7 bis 365 Tage in der Verwaltung); die eigene Empfehlung lässt sich zurücknehmen, der Administrator entfernt jeden Eintrag (Neufassung 8. November 2026, Frage 25; vorher pflegte der Hauptbenutzer die Liste mit Zielprofil, Reihenfolge, Notiz und Zeitraum).
- [ ] E-3 Die User-Empfehlungen respektieren die Altersstufe und die Bibliotheksrechte: Ein Profil sieht nur Empfehlungen von Titeln, die es sehen darf, und empfiehlt nur solche.
- [ ] E-4 Die Suche findet Titel, Personen und Sammlungen ab dem zweiten Zeichen und filtert nach Genre, Jahr, Altersfreigabe, Medientyp und Verfügbarkeit (lokal, Download, in Beschaffung).
- [ ] E-5 Jedes Profil hat eine eigene Merkliste.
- [ ] E-6 Sammlungen entstehen automatisch aus TMDB-Reihen und manuell durch den Admin.
- [ ] E-7 Reihen „Trending bei Trakt“ und „Beliebt bei Trakt“ (Filme und Serien, Top 20) zeigen ausschliesslich Titel, die in der eigenen Bibliothek vorhanden sind, und aktualisieren sich täglich.
- [ ] E-8 Ein Profil markiert Serien als Favorit; erscheint eine neue Folge in der Bibliothek, wird das Profil benachrichtigt (In-App und über seine Kanäle aus A-6). (Nachtrag Konzept 20 Stufe 3, P-2: Favorit durch Merkliste abgelöst. Steht eine Serie oder ein Podcast auf der Merkliste eines Profils, meldet sie neue Folgen, und neue Podcast-Folgen fallen unter die Offline-Regel O-3; der Favorit samt Knopf und Schnittstelle entfällt, bestehende Favoriten sind in die Merkliste übernommen. Das Herz beim Radio bleibt.)
- [ ] E-9 Die Startseite bleibt übersichtlich: höchstens acht Reihen, keine leeren Reihen, klare Reihenfolge, die der Hauptbenutzer anpassen kann. (Ab Konzept 15 Stufe 3, Frage 22 F-12: höchstens fünfzehn sichtbare Reihen.)

### Offline-Wiedergabe (O)
- [ ] O-1 Ein Profil lädt einen Film, eine Folge, ein Hörbuch oder eine Podcast-Episode in wählbarer Qualität auf das Gerät.
- [ ] O-2 Ganze Staffeln lassen sich mit einer Aktion laden.
- [ ] O-3 Auto-Downloads laden die nächste Folge einer begonnenen Serie und neue Episoden abonnierter Podcasts nach einstellbaren Regeln (nur im WLAN, maximale Anzahl).
- [ ] O-4 Geladene Inhalte spielen im Flugmodus ab, inklusive Untertitel und gewählter Tonspur.
- [ ] O-5 Fortschritt aus der Offline-Wiedergabe wird beim nächsten Kontakt mit dem Server zusammengeführt.
- [ ] O-6 Downloads haben kein Ablaufdatum; sie verschwinden nur, wenn das Profil sie löscht oder der Hauptbenutzer den Zugriff entzieht.
- [ ] O-7 Altersstufe und Bibliotheksrechte gelten offline wie online; der verfügbare Speicher und seine Grenzen werden dem Profil angezeigt.

### Clients und Design (C)
- [ ] C-1 Die Web-App läuft als PWA auf Desktop, Handy und Tablet, ist installierbar und startet offline mit den geladenen Inhalten.
- [ ] C-2 Ein eigenes Design-System (Tokens für Farbe, Typografie, Abstände, Bewegung) trägt Zuschauer- und Admin-Oberfläche gleichermassen; keine Farbe und kein Text steht hart im Code.
- [ ] C-3 Die Oberfläche ist in Deutsch und Englisch verfügbar, umschaltbar je Profil.
- [ ] C-4 Bedienung per Tastatur und Fernbedienungs-ähnlicher Navigation (Pfeiltasten, Enter, Zurück) funktioniert auf allen Hauptseiten.
- [ ] C-5 Die API ist als OpenAPI-Dokument veröffentlicht und so vollständig, dass ein Fremd-Client alle Zuschauerfunktionen umsetzen kann.

### Server-Administration (A)
- [ ] A-1 Beim ersten Start führt ein Einrichtungsassistent durch Hauptbenutzer-Konto, erste Bibliothek, GPU-Erkennung und Metadaten-Schlüssel. *Seit Konzept 22 (Vertrag 1.35.0): neun Schritte, die GPU wird erkannt und ist wählbar (F-10).*
- [ ] A-2 Bibliotheken, Konten, Profile, Gäste, Geräte, Integrationen und Top Picks werden an einem Ort verwaltet, mit derselben Design-Sorgfalt wie die Zuschauerseite.
- [ ] A-3 Ein Dashboard zeigt laufende Streams, Hintergrundjobs, Speicherplatz, Integrationsstatus und Fehler.
- [ ] A-4 Datenbank und Konfiguration lassen sich per Knopf sichern und aus einer Sicherung wiederherstellen; Medien sind nie Teil der Sicherung.
- [ ] A-5 Ein Hinweis erscheint, wenn eine neue Slouchcat-Version verfügbar ist. Ist der freiwillige Updater-Begleiter eingerichtet, installiert der Administrator sie per Knopf «Update installieren»: Sicherung von `.env`, Prüfung des Image-Digests, Rücknahme eines gescheiterten Starts ohne Migration. Ohne Begleiter zeigt der Knopf die Befehle für das Update von Hand. (Konzept 15 Abschnitt 9, Frage 22 F-13 bis F-15, ADR 0024.)
- [ ] A-6 Benachrichtigungskanäle (E-Mail, Web-Push, Telegram) sind je Konto konfigurierbar für neue Inhalte, Beschaffungsstatus, Fehler und Einladungen.
- [ ] A-7 Der Hauptbenutzer veröffentlicht Ankündigungen (News), die Profile beim nächsten Start sehen und die optional per E-Mail an Gastkonten gehen.
- [ ] A-8 Statistiken zeigen meistgesehene Titel, Schauzeit je Profil, Transcoding-Anteil und Geräteverteilung.
- [ ] A-9 Protokolle enthalten keine Geheimnisse (Passwörter, Tokens, API-Schlüssel).

### Integrationen (I)
- [ ] I-5 Von Bazarr beschaffte Untertitel werden nach Ablage erkannt und sofort im Player angeboten.
- [ ] I-7 Trakt wird über einen Server-API-Schlüssel angebunden und liefert nur öffentliche Listen; fällt Trakt aus, verschwinden die Reihen aus E-7 ohne weitere Auswirkung.
- [ ] I-8 Radarr und Sonarr melden Import, Umbenennung und Löschung einer Datei per Webhook an Slouchcat. Jede Integration hat eine eigene Adresse mit eigenem Token; Slouchcat prüft das Token, setzt den gemeldeten Pfad gemäss der Umsetzungstabelle der Integration auf eine Bibliothekswurzel um und scannt gezielt diesen Ordner, sodass die Änderung ohne Voll-Scan sichtbar wird. Ohne eingerichteten Webhook bleibt der reguläre Abgleich die einzige Quelle, und es geht nichts verloren.

> *Nachtrag 17. November 2026: Neue Kriterien I-9 (Wunsch anlegen und Zustand, mit Download-Fortschritt), I-10
> (Benachrichtigung bei Verfügbarkeit) und I-11 (fehlende Titel in der Suche und auf den Wünsche-Seiten, nie auf der
> Startseite) stehen in ADR 0037 (Frage 33, Konzept 25); die Liste hier bleibt unverändert.*

> I-1 bis I-4 und I-6 (Statusanzeige, Benachrichtigung bei Verfügbarkeit, Bereich „Wünschen“ über Seerr, SABnzbd-Fortschritt) sind in Runde 20 entfallen und stehen in den Non-Goals. Die Nummern bleiben unbesetzt, damit ältere Verweise lesbar bleiben.

### Live-TV (L)

> *Nachtrag 29. November 2026, Stufe 0 von Konzept 28 (Frage 37, ADR 0046): Ein Kriterium je Grundsatzentscheid
> LTV-001 bis LTV-021 des Auftrags, dazu L-22 bis L-24 quer. Die Anforderungen stehen in
> `docs/planning/28-live-tv/03-fachkonzept.md` Abschnitt 3, die Abnahmekriterien `AK-L-nnn` in
> `docs/planning/28-live-tv/17-test-und-abnahme.md` (unten `17`), die Zuordnung in `22-anforderungsmatrix.md`
> Matrix A. Ein Kriterium ist erst erfüllt, wenn alle seine `AK-L` grün sind (`AK-L-310`). Baufreigabe haben die
> Stufen 0 bis 6; was erst die Stufen H, L, W oder E bringen, bleibt bis zu deren Baufreigabe offen.*

- [ ] L-1 Live-TV ist ein eigener Bereich mit dem Umfang von L-2 bis L-21; Sender, Sendungen und Aufnahmen sind keine Titel und erscheinen nie auf der Startseite, in Top Picks, Sammlungen, der Merkliste, der allgemeinen Suche oder den Downloads der Bibliothek (LTV-001, E-28-23 (a); `AK-L-082`, `AK-L-188`, `AK-L-312`; ADR 0046 Punkt 1).
- [ ] L-2 Jeder Sender wird nach einer von vier Strategien empfangen (dauerhaft, automatisch, bei Bedarf, zeitgesteuert), mit globaler Vorgabe und Einstellung je Sender; ein Dauersender ohne Abnehmer weicht einem Zuschauer oder einer Aufnahme, eine laufende Wiedergabe oder Aufnahme endet dafür nie (LTV-002, Abweichung vom Auftrag auf Marcos Wort E-28-30 (a); `17` 5.3).
- [ ] L-3 Der Administrator trägt M3U/M3U8 als Datei oder Adresse, einzelne Stream-Adressen und Xtream-Codes-Live ein; Zugangsdaten und Kopfzeilen liegen verschlüsselt, gehen nur an die festen Ursprünge ihrer Quelle und bis Stufe H nur an öffentliche Ziele (LTV-003; ADR 0046 A-3; `17` 5.1).
- [ ] L-4 Ein Sender wird möglichst nur einmal empfangen und an alle Zuschauer und Aufnahmen verteilt; braucht ein Zuschauer eine Umwandlung, bekommt er einen eigenen FFmpeg-Prozess, aber nur mit wirksamer Sperre, sonst nur den Direktweg mit dem Hinweis «Eindämmung nicht verfügbar» (LTV-004, E-28-04 (b); `17` 5.4).
- [ ] L-5 Programmdaten kommen aus XMLTV (Datei, Adresse, komprimiert, mehrere Quellen) und erscheinen in einer Programmzeitschrift mit Programmsuche nur im Live-TV-Bereich, Aufnahmeplanung und Erinnerungen; ohne Programmdaten spielt ein Sender trotzdem (LTV-005, E-28-23 (a); `17` 5.7).
- [ ] L-6 Der Administrator pflegt die Sender (Gruppen, Nummern, Logos, Rangfolge der Quellen, Zusammenführen, Massenbearbeitung), und jeder Sender behält eine stabile Identität unabhängig von seiner Stream-Adresse (LTV-006; `17` 5.2).
- [ ] L-7 Jeder Zuschauer mit wirksamem Recht «Timeshift» hat ab dem Einschalten einen eigenen Zeitversatz zum Pausieren und Spulen, der beim Senderwechsel und beim Beenden gelöscht wird (LTV-007; `17` 5.8).
- [ ] L-8 Ein Profil mit wirksamem Recht «Aufnahmen» nimmt sofort, geplant, als Serie und wiederkehrend auf, auch wenn niemand angemeldet ist; eine laufende Aufnahme läuft über das Kontingent des Kontos zu Ende, danach werden neue abgelehnt und gemeldet (LTV-008, E-4, Abweichung vom Auftrag auf Marcos Wort E-28-46 (a); `17` 5.9).
- [ ] L-9 Aufnahmen, Planungen und Regeln gehören dem Profil und sind für andere Profile und Konten unsichtbar (404); nur das Hauptprofil sieht, löscht und spielt die Aufnahmen seiner Profile mit Altersgrenze (LTV-009, E-3, E-28-07, E-28-42 (a); ADR 0046 A-6 und A-12; `17` 5.11).
- [ ] L-10 Ein Senderwechsel nutzt laufende Ströme sofort, einen kleinen Startpuffer im Arbeitsspeicher und das Vorladen benachbarter Sender; die Zielwerte prüft der Benchmark (LTV-010; `17` Abschnitt 6).
- [ ] L-11 Slouchcat prüft die Ströme, verbindet neu, wechselt auf Ersatzquellen und meldet längere Ausfälle dem Administrator über die bestehenden Benachrichtigungen (LTV-011; `17` 5.6).
- [ ] L-12 Die Rechte «Live-TV», «Aufnahmen» und «Timeshift» setzt der Administrator je Konto als Deckel und das Hauptprofil je Profil; wirksam ist ein Recht nur, wenn beide an sind, ohne Recht antwortet jede Live-Operation 404, und Live-TV zählt zu den bestehenden Grenzen (W-8) und zur Schauzeit (K-5) (LTV-012; ADR 0046 Punkt 3; `17` 5.11).
- [ ] L-13 Es gibt kein Catch-up TV und kein serverweites Archiv; Dauerempfang zeichnet nichts auf (LTV-013; `17` 5.12).
- [ ] L-14 Live-TV hat in Web, TV-App und Handy-App eigene Seiten im bestehenden Design (Startseite, Senderübersicht, Programmzeitschrift, Sendungsdetails, Player, «Meine Aufnahmen», «Geplante Aufnahmen»), erreichbar über «Meine Medien» und oben neben Start und Suche; Fire TV wird nicht betrachtet (LTV-014, E-28-01 (c), E-28-16 (B), Abweichung vom Auftrag auf Marcos Wort E-28-60 (b); `17` 5.13).
- [ ] L-15 Live-TV hat keine Altersprüfung: Ein Profil mit Altersgrenze sieht Live-TV erst, wenn das Hauptprofil es freigibt, und dann alle Sender des Kontos; für Titel der Bibliothek gilt K-3 unverändert (LTV-015; ADR 0046 A-2 und A-5; `17` 5.11).
- [ ] L-16 Ein Player zeigt genau einen Sender; Multi-View und Bild-in-Bild gibt es nicht (LTV-016; `17` 5.12).
- [ ] L-17 Slouchcat verwaltet keine Verbindungslimits je Anbieter; je Quelle gibt es nur den Schalter «Vorladen für Sender dieser Quelle», ab Werk aus (LTV-017, Abweichung vom Auftrag auf Marcos Wort E-28-02 (b) und E-28-29 (b); `17` 5.12).
- [ ] L-18 Senderlisten werden automatisch und von Hand aktualisiert, in einer Schreibtransaktion je Quelle, ohne dass Pflege, Favoriten, Zuordnungen und Planungen verloren gehen oder ein fehlerhafter Import eine funktionierende Liste zerstört (LTV-018; `17` 5.1).
- [ ] L-19 Timeshift und Aufnahmen haben getrennt einstellbare, schreibbare Speicherorte mit Grenze, Reserve, Bereinigung und Warnung, der Startpuffer liegt nur im Arbeitsspeicher, und ein voller oder fehlender Datenträger bringt Slouchcat nicht zum Absturz (LTV-019, Abweichung vom Auftrag auf Marcos Wort E-28-10 (b); ADR 0046 A-7; `17` 5.10).
- [ ] L-20 Aufnahmen werden ohne Neucodierung mit allen Ton- und Untertitelspuren des empfangenen TS-Stroms gespeichert; Spuren ausserhalb des TS-Stroms zeigen Player und Aufnahme ehrlich als fehlend (LTV-020, E-28-44 (a); `17` 5.9).
- [ ] L-21 Gebaut wird je Stufe erst nach Marcos Baufreigabe; freigegeben sind die Stufen 0 bis 6 (29. November 2026), für H, L, W und E gilt bis dahin dasselbe wie für ein Nicht-Ziel (LTV-021, Frage 37; `docs/planning/28-live-tv/18-umsetzungsplan.md`).
- [ ] L-22 Alle bestehenden Sicherheitsregeln gelten für Live-TV fort; eine Abweichung gibt es nur als benannte Ausnahme A-1 bis A-12 mit ihrer Grenze in ADR 0046, was ein Skript prüft (`AK-L-272`), und Geheimnisse der Quellen erscheinen nie in Protokollen (A-9) oder in Argumenten von FFmpeg (`docs/planning/28-live-tv/12-sicherheit.md`; `17` 5.14).
- [ ] L-23 Was der Auftrag in Abschnitt 16 ausschliesst, gibt es nicht, und je Ausschluss belegt das ein Negativtest (`17` 5.12; `22-anforderungsmatrix.md` Matrix D).
- [ ] L-24 Bestehende Funktionen ändern sich durch Live-TV nicht, ausser durch die benannten Verschärfungen: Adressfilter auch für Radio und Podcasts (E-28-64 (a)), kleine Umgebung für jeden FFmpeg-Aufruf (E-28-68 (b)) und Härtung der Compose-Datei (E-28-03 (a)) (`17` 5.16).

## Assumptions Exposed & Resolved
| Assumption | Challenge | Resolution |
|------------|-----------|------------|
| Nur der eigene Haushalt nutzt den Server | Runde 1: Haushalt, Gäste oder Mandanten? | Haushalt plus eingeladene Gäste, kein Mandantenmodell |
| Server soll überall laufen | Runde 2: Docker, nativ, Cloud? | Nur Docker auf Linux, GPU optional |
| Offline braucht native Apps | Runde 3: Clients dieser Version? | Nur Web/PWA; Offline über Browser-Speicher, Risiko dokumentiert |
| „Alle Medientypen" | Runde 4 (Contrarian): nur Filme und Serien? | Filme, Serien, Hörbücher, Podcasts; Musik, Fotos, Live-TV später (Nachtrag 28. November 2026: Live-TV ist kein Nicht-Ziel mehr, Frage 37; Konzept freigegeben am 29. November 2026, Baufreigabe der Stufen 0 bis 6 am selben Tag; siehe Nachträge am Ende) |
| Downloads laufen ab | Runde 5: Ablauf nach 30 Tagen? | Kein Ablauf; Entzug nur durch Profil oder Hauptbenutzer |
| Startseite braucht Algorithmus-Empfehlungen | Runde 6 (Simplifier): kleinste Startseite? | Top-Picks-Karussell plus fünf Reihen, keine Algorithmen |
| „Transcoding muss funktionieren" ist eine Anforderung | Runde 7: prüfbare Kriterien? | Zehn Kriterien inklusive Geräte-Fähigkeitsprofilen |
| Produkt vor Server | Runde 8 (Ontologist): was IST Slouchcat? | Server und Produkt gleichwertig; API dokumentiert; kein Plugin-System |
| Team und Deadline unbekannt | Runde 9 | Solo mit Agenten, keine Deadline, früher Durchstich |
| Profile = Netflix-Kopie | Runde 10 | Plus Schauzeit-Limits und Berichte; keine Freigabe-Anfragen |
| Bibliothek = Jellyfin-Parität | Runde 11 | Plus Trailer (YouTube), Extras, Pflegewerkzeuge; Untertitel via Bazarr; Arr-Dienste als neuer Baustein |
| „Voll integriert" = steuern | Runde 12 | Nur Status lesen und benachrichtigen |
| Statusanzeige und Wünschen gehören zu Version 1 | Runde 20 | Nein: von den Arr-Diensten bleibt nur der Webhook-Empfang (I-8); I-1 bis I-4 und I-6 entfallen |
| Design-Richtung ergibt sich später | Runde 14 | Dunkel und kinoartig, Akzentfarbe je Profil, Posterfarben im Hintergrund; ordentlich und übersichtlich |
| Stack braucht eine Vorgabe des Auftraggebers | Runde 15 | Keine Vorgabe; Kriterien stabil, überall lauffähig, performant; Plan entscheidet |
| Kein Ablaufdatum gilt auch auf iOS | Runde 16 | PWA zuerst mit Hinweis; native iOS-App nach Version 1 bei Bedarf |
| Entdecken = Startseite plus Suche | Runden 17–18 | Plus Trakt-Top-Listen aus der eigenen Bibliothek und Favoriten-Benachrichtigung (seit Konzept 20 Stufe 3 über die Merkliste, E-8); Top Picks heissen „Cat's Empfehlungen“; lokale Hilfen nicht gewählt |
| Trakt heisst Konto-Sync | Runde 19 | Nur öffentliche Listen, kein Login, kein Scrobbling |
| Admin-Oberfläche ist Nebensache | Runde 13 | Gleichwertig, mit Benachrichtigungen, Statistiken, Ankündigungen; Hauptbenutzer per E-Mail (Wünschen via Seerr in Runde 20 gestrichen) |

## Offene Punkte für die Planungsphase (mit Empfehlung, im Plan zu bestätigen)
1. **Seerr-Einbettung:** entfallen. In Runde 20 gestrichen, Slouchcat bindet Seerr weder über die API noch als Einbettung an (siehe Non-Goals).
2. **Ankündigungen:** Nur In-App und E-Mail an Gastkonten, oder alle Kanäle aus A-6. Empfehlung: dieselben Kanäle wie A-6.
3. **Trailer-Beschaffung:** YouTube-Data-API mit eigener Heuristik oder KI-API als Vermittler. Beide erfüllen B-8; Empfehlung: YouTube-API zuerst, KI-API als austauschbarer Anbieter dahinter.
4. Offline auf iOS: entschieden in Runde 16 (siehe Constraints).

## Technical Context
Greenfield. Leeres Repository unter `/mnt/Nerdcloud/NerdcloudDaten/06_KI/01_Slouchcat` (README, Vision, .gitignore). Betrieb als Docker-Compose-Stack auf Linux, GPU optional. Ein Web-Client als PWA. Externe Dienste: TMDB, TVDB, YouTube (eingebettet), Radarr und Sonarr (nur eingehende Webhooks), Bazarr, optional eine KI-API für die Trailer-Suche. Sprache, Framework, Datenbank und Transcoding-Werkzeug (voraussichtlich ffmpeg) werden in der Architekturphase entschieden. Entwicklungsumgebung: Linux Mint mit NVIDIA-GPU, Claude Code mit oh-my-claudecode.

## Ontology (Key Entities)
| Entity | Type | Fields | Relationships |
|--------|------|--------|---------------|
| Server | core domain | Version, Konfiguration, GPU | hat viele Bibliotheken, Konten, Geräte, Integrationen |
| Konto (Hauptbenutzer, Gastkonto) | core domain | E-Mail, Passwort, Rolle, Benachrichtigungskanäle | hat viele Profile; Hauptbenutzer erzeugt Einladungen |
| Profil | core domain | Name, Bild, Altersstufe, PIN, Sprache, Schauzeit-Limit, Bibliotheksrechte | gehört zu Konto; hat Fortschritte, Merkliste, Downloads |
| Einladung | supporting | Token, Ablauf, Rechte | erzeugt Gastkonto |
| Bibliothek | core domain | Typ, Pfade, Metadatenquellen | enthält Titel |
| Titel (Film, Serie, Staffel, Folge, Hörbuch, Podcast, Episode) | core domain | Metadaten, Bilder, Altersfreigabe, Versionen, Extras, Trailer | gehört zu Bibliothek; hat Medien-Dateien |
| Version / Medien-Datei | supporting | Pfad, Container, Codecs, Auflösung, HDR | gehört zu Titel |
| Trailer | supporting | Quelle (YouTube), Sprache, manuell gesetzt | gehört zu Titel |
| Sammlung | supporting | Name, automatisch/manuell | gruppiert Titel |
| User-Empfehlung (bis Konzept 17 Cat's Empfehlung, Top Pick) | core domain | Titel, empfehlendes Profil (nie angezeigt), Zeitpunkt; Ablauf N Tage nach der jüngsten Empfehlung des Titels (seit Frage 25; vorher Zielprofil, Reihenfolge, Notiz, Zeitraum) | Profil × Titel |
| Favorit | supporting | Serie, Benachrichtigung aktiv | Profil × Serie (Nachtrag Konzept 20 Stufe 3: Favorit durch Merkliste abgelöst, siehe E-8) |
| Trakt-Liste | external system | Typ (Trending, Beliebt), Einträge, Stand | gefiltert auf Titel der Bibliothek |
| Merkliste | supporting | Einträge | gehört zu Profil |
| Fortschritt | supporting | Position, Zeitpunkt, Gerät | Profil × Titel |
| Gerät | core domain | Name, Eigentümer-Konto, Fähigkeitsprofil, letzter Kontakt | hat Sitzungen, Downloads |
| Fähigkeitsprofil | supporting | Container, Codecs, max. Auflösung, HDR | gehört zu Gerät |
| Stream | supporting | Profil, Gerät, Titel, Qualität, Transcoding-Status | läuft auf Server |
| Download | core domain | Titel/Version, Qualität, Grösse, Zustand | Profil × Gerät; Download-Regel steuert Auto-Downloads |
| Download-Regel | supporting | nur WLAN, max. Anzahl, nächste Folge, neue Episoden | gehört zu Profil |
| Altersstufe | supporting | FSK 0/6/12/16/18 | Profil und Titel |
| Ankündigung | supporting | Text, Zeitraum, Zielgruppe, Kanäle | vom Hauptbenutzer |
| Benachrichtigungskanal | supporting | E-Mail, Web-Push, Telegram, Ereignisse | gehört zu Konto |
| Webhook-Integration (Radarr, Sonarr) | external system | Name, Typ, Token (als Prüfsumme), Pfad-Umsetzung, letzter Kontakt | meldet geänderte Pfade an den Scan |
| API-Client | supporting | OpenAPI-Dokument | nutzt Server |

## Ontology Convergence
| Round | Entity Count | New | Changed | Stable | Stability Ratio |
|-------|-------------|-----|---------|--------|----------------|
| 1 | 8 | 8 | - | - | - |
| 2 | 9 | 1 | 0 | 8 | 100 % |
| 3 | 10 | 1 | 0 | 9 | 100 % |
| 4 | 12 | 2 | 0 | 10 | 100 % |
| 5 | 14 | 2 | 0 | 12 | 100 % |
| 6 | 16 | 2 | 0 | 14 | 100 % |
| 7 | 19 | 3 | 0 | 16 | 100 % |
| 8 | 20 | 1 | 0 | 19 | 100 % |
| 9 | 20 | 0 | 0 | 20 | 100 % |
| 10 | 22 | 2 | 0 | 20 | 100 % |
| 11 | 25 | 3 | 0 | 22 | 100 % |
| 12 | 26 | 1 | 0 | 25 | 100 % |
| 13 | 29 | 3 | 0 | 26 | 100 % |

Keine Entität wurde umbenannt oder entfernt; das Modell wuchs nur durch bewusst neu aufgenommene Konzepte.

## Interview Transcript
<details>
<summary>Vollständige Fragen und Antworten (13 Runden)</summary>

### Runde 0 – Topologie
**F:** Sechs Bausteine vorgeschlagen (Konten/Profile, Bibliothek, Wiedergabe, Kuratierung, Offline, Clients/Design). Stimmt das?
**A:** Es fehlen Server-Administration, weitere Medientypen, Remote-Zugriff und Teilen, Suche und Entdecken. → Zusammengefasst zu acht Bausteinen; Integrationen kamen in Runde 11 als neunter dazu.

### Runde 1 – Konten/Zugriff, Ziel
**F:** Wer nutzt Slouchcat?
**A:** Ein Server pro Haushalt mit Hauptbenutzer und Familienprofilen plus eingeladene Gäste mit eigenen Konten.
**Mehrdeutigkeit:** 85.5 %

### Runde 2 – Server-Administration, Grenzen
**F:** Wo läuft Slouchcat?
**A:** Docker Compose auf Linux-Heimserver oder NAS, GPU optional. Nicht nativ, nicht Cloud.
**Mehrdeutigkeit:** 81 %

### Runde 3 – Clients/Design, Ziel
**F:** Welche Clients in dieser Version?
**A:** Nur Web-App als PWA. TV und native Apps später.
**Mehrdeutigkeit:** 74 %

### Runde 4 – Medientypen, Grenzen (Contrarian)
**F:** Was, wenn nur Filme und Serien?
**A:** Filme und Serien plus Hörbücher und Podcasts. Musik, Fotos, Live-TV später.
**Mehrdeutigkeit:** 67 %

### Runde 5 – Offline, Kriterien
**F:** Wann ist Offline erfüllt?
**A:** Einzeltitel, Staffeln, Auto-Downloads, Flugmodus-Wiedergabe, Fortschritt-Sync, Profilregeln offline, kein Ablaufdatum.
**Mehrdeutigkeit:** 59 %

### Runde 6 – Entdecken, Ziel (Simplifier)
**F:** Kleinste überzeugende Startseite?
**A:** Fünf Reihen plus Suche; Top Picks als Karussell. Keine Algorithmen, keine Profil-Interaktion.
**Mehrdeutigkeit:** 50.5 %

### Runde 7 – Wiedergabe, Kriterien
**F:** Wann ist Wiedergabe erfüllt?
**A:** Direct Play, GPU-Transcoding, Tonemapping, 5-Sekunden-Start, Spulen, Spurwechsel, Fortschritt, Stream-Übersicht; plus Qualitätsregeln; plus Komfortfunktionen; plus Geräteübersicht mit Codec-Fähigkeiten.
**Mehrdeutigkeit:** 41 %

### Runde 8 – Gesamtbild (Ontologist)
**F:** Was IST Slouchcat?
**A:** Server und Produkt gleichwertig; Admin-Oberfläche mit gleicher Design-Sorgfalt; API dokumentiert.
**Mehrdeutigkeit:** 35.8 %

### Runde 9 – Rahmen, Grenzen
**F:** Wer entwickelt, welcher Zeitrahmen?
**A:** Solo mit Agenten, keine Deadline, früher Durchstich, Stack offen.
**Mehrdeutigkeit:** 31.3 %

### Runde 10 – Konten/Profile, Kriterien
**F:** Wann ist Profilverwaltung erfüllt?
**A:** Altersstufen, PIN, Bibliotheksrechte, Kinderprofil sieht nichts Überstufiges, Einladungslinks, Entzug; plus Schauzeit-Limits und Berichte. Keine Freigabe-Anfragen.
**Mehrdeutigkeit:** 25.4 %

### Runde 11 – Bibliothek, Kriterien
**F:** Wann ist die Bibliothek erfüllt?
**A:** Wie vorgeschlagen plus Trailer und Extras; Trailer automatisch von YouTube mit wählbarer Sprache, ggf. via KI-API; Untertitel über Bazarr; Radarr und Sonarr voll integrieren, SABnzbd optional.
**Mehrdeutigkeit:** 25.2 %

### Runde 12 – Integrationen, Ziel
**F:** Was heisst „voll integriert"?
**A:** Nur Statusanzeige und Benachrichtigung; kein Wünschen durch Profile, keine Steuerung.
**Mehrdeutigkeit:** 20.2 %

### Runde 13 – Administration, Kriterien
**F:** Wann ist Administration erfüllt?
**A:** Wie vorgeschlagen plus Benachrichtigungskanäle und Statistiken; Bibliothekspflege; Seerr-Bereich zum Wünschen; Hauptbenutzer per E-Mail für Ankündigungen, Profile nur Namen.
**Mehrdeutigkeit:** 15.8 %

### Runde 14 – Clients/Design, Ziel
**F:** Welche Design-Richtung?
**A:** Dunkel und kinoartig, grosse Bildflächen, ruhige Typografie, weiche Bewegung, Akzentfarbe je Profil, Posterfarben im Hintergrund. Nachtrag: sehr modern, schön, ordentlich und übersichtlich.
**Mehrdeutigkeit:** 13 %

### Runde 15 – Rahmen, Grenzen
**F:** Vorgabe für Sprache und Stack?
**A:** Keine; Kriterien sehr stabil, läuft überall gut, performant; Plan entscheidet und erklärt verständlich.
**Mehrdeutigkeit:** 12.4 %

### Runde 16 – Offline, Grenzen
**F:** Umgang mit den Apple-Grenzen für Offline?
**A:** PWA zuerst mit Hinweis; native iOS-App als erste Ergänzung nach Version 1, falls nötig.
**Mehrdeutigkeit:** 11 %

### Runde 17 – Entdecken, Ziel
**F:** Welche Entdecken-Hilfen gehören in Version 1?
**A:** Zum Beispiel Top 20 von Trakt.tv (Filme und Serien), aber nur Titel aus der eigenen Bibliothek. Ausserdem Favoriten mit Benachrichtigung bei neuen Folgen. (Nachtrag: Favorit durch Merkliste abgelöst, Konzept 20 Stufe 3, siehe E-8.)
**Mehrdeutigkeit:** 14 %

### Runde 18 – Entdecken, Ziel
**F:** Welche der vier lokalen Hilfen zusätzlich?
**A:** „Cat's Empfehlungen“ (die Administratoren-Empfehlungen). Interpretation: Top Picks heissen so; keine der vier Hilfen gewählt.
**Mehrdeutigkeit:** 12 %

### Runde 19 – Integrationen, Grenzen
**F:** Wie weit geht Trakt?
**A:** Nur öffentliche Listen über Server-Schlüssel; kein Login je Profil, kein Scrobbling.
**Mehrdeutigkeit:** 10 %

</details>

---

## Nachtrag vom 22. Oktober 2026 – Runde 20: Integrationen neu zugeschnitten

Dieser Abschnitt stammt nicht aus dem ursprünglichen Interview, sondern aus einem Nachgespräch mit dem
Auftraggeber vor Meilenstein M9. Verbindlich protokolliert als Frage 10 in `docs/planning/04-entscheidungen.md`.

**F:** Soll Slouchcat den Beschaffungsstatus der Arr-Dienste anzeigen und einen eigenen Bereich zum Wünschen
über Seerr bekommen?

**A:** Nein. Von den Integrationen bleibt nur der Webhook-Empfang: Radarr und Sonarr melden Import,
Umbenennung und Löschung samt Pfad, damit Änderungen ohne Verzögerung in der Bibliothek erscheinen —
insbesondere auf Netzfreigaben, wo der reguläre Abgleich langsam ist (AN-12). I-1 bis I-4 und I-6 entfallen
und stehen in den Non-Goals; neu ist I-8. Je Integration eine eigene Adresse mit eigenem Token, eine
Pfad-Umsetzungstabelle im Admin, ein Ereignisprotokoll der letzten 20 Meldungen und eine Kachel im Dashboard.
Der in M8 angelegte Benachrichtigungskanal „Beschaffung“ wird vollständig entfernt, weil sein Erzeuger (I-1)
entfällt.

## Nachtrag vom 28. November 2026 – Live-TV als eigener Funktionsbereich

Dieser Abschnitt stammt nicht aus dem ursprünglichen Interview, sondern aus Marcos Auftrag vom
28. November 2026. Verbindlich protokolliert als Frage 37 in `docs/planning/04-entscheidungen.md`; ausgearbeitet in
Konzept 28 (`docs/planning/28-live-tv/`, Wortlaut des Auftrags in `anhang/auftrag-2026-11-28.md`).

**Entscheid:** Marco hat am 28. November 2026 entschieden, dass Live-TV (Internetfernsehen aus IPTV-Quellen mit
Programmzeitschrift, persönlichem Timeshift und Aufnahmen) einen eigenen Funktionsbereich bildet. **Live-TV ist kein
Nicht-Ziel mehr (Frage 37, Konzept 28). Stand: Konzept freigegeben (29. November 2026); Baufreigabe der Stufen 0 bis 6
am 29. November 2026 (dritter Nachtrag zu Frage 37), Bau läuft. Die Stufen H, L, W und E haben keine Baufreigabe;
für sie gilt dasselbe wie für ein Nicht-Ziel** (Grundsatz LTV-021): für sie kein Live-TV-Code, keine Migration,
keine Vertragsfassung. Die Kriterien für Live-TV
(Baustein L) stehen seit Stufe 0 des Baus oben unter «Live-TV (L)», die Abnahmekriterien `AK-L-nnn` im Konzept.

**Umfang** (21 Grundsatzentscheide LTV-001 bis LTV-021, `02-grundsatzentscheide.md`):

- Quellen: M3U/M3U8 als Datei oder Adresse, einzelne Stream-Adressen, Xtream-Codes-Live; Empfang über HTTP(S),
  HLS, MPEG-TS, DASH ohne DRM, RTSP, RTMP, UDP, RTP und Multicast; Senderverwaltung mit stabiler Identität.
- Empfang: jeder Sender möglichst nur einmal, intern an alle Zuschauer und Aufnahmen verteilt; Umwandlung je
  Zuschauer einzeln; schnelles Umschalten; Streamüberwachung mit Ersatzquellen.
- Programmzeitschrift aus XMLTV mit Suche, Aufnahmeplanung und Erinnerungen; Wiedergabe auch ohne EPG.
- Persönliches Timeshift je Zuschauer ab dem Einschalten, gelöscht beim Senderwechsel und Beenden.
- Aufnahmen (DVR) von Fernsehsendern in Originalqualität, privat je Profil, Kontingent je Konto; Rechte
  «Live-TV», «Aufnahmen», «Timeshift» je Konto und je Profil.

**Ausgeschlossen bleibt** (vollständig: Auftrag Abschnitt 16): physische Tuner, SAT>IP, HDHomeRun, TVHeadend,
DVB-Empfang, DRM-Streams und jede Umgehung von Kopierschutz, Catch-up TV und serverweite Archive, gemeinsame
Timeshift-Puffer, gemeinsam sichtbare Aufnahmebibliotheken, Xtream-VOD und -Serien, Multi-View und Bild-in-Bild,
Verbindungslimits und Abonnementverwaltung je Anbieter (der Schalter «Vorladen für Sender dieser Quelle» nach
Marcos Antwort E-28-02 ist kein Limit: er schaltet nur den vorsorglichen Empfang einer Quelle ein oder aus; eine
Zahl je Quelle gibt es nicht), automatische Werbeerkennung, KI-Funktionen, automatische
Altersprüfung von Sendungen, Komprimierung und Konvertierung von Aufnahmen, Übernahme von Aufnahmen in Film- und
Serienbibliotheken, suchwortbasierte Aufnahmen, neue Benutzergruppen, externe Transcoding-Nodes, eigene
Live-TV-Microservices und Pflicht-Middleware. Webradio bleibt unverändert und ohne Aufnahmen (Frage 23, F-1).
Alle übrigen Non-Goals gelten unverändert, auch «TV-Apps (Apple TV, webOS, Tizen, Fire TV)».

**Marcos Antworten vom 28. November 2026** (alle 69 Fragen des Konzepts; Tabelle in
`docs/planning/28-live-tv/20-offene-entscheidungen.md`, Abschnitt «Deine Antworten vom 28. November 2026»):
Fire TV bleibt Nicht-Ziel und wird für Live-TV nicht betrachtet (E-28-60); Plattform-Streams wie YouTube oder
Twitch werden nicht eigens unterstützt, Aufnahmen davon bleiben verboten (E-28-61); Download und Offline von
Aufnahmen sind nicht geplant (E-28-62); Safari, iPhone und iPad werden gebaut wie die übrigen Browser, aber nicht
geprüft und nicht zugesagt, solange kein Gerät da ist (E-28-12); kein eigener Dienst von Slouchcat im Internet
für Live-TV (E-28-59). **Fünf Antworten weichen vom Wortlaut des Auftrags ab, auf Marcos Wort:** ein Schalter je
Quelle «Vorladen für Sender dieser Quelle» (LTV-017, E-28-02 und E-28-29); ein Dauersender, den niemand schaut,
weicht einem Zuschauer oder einer Aufnahme (LTV-002, E-28-30); der Startpuffer liegt nur im Arbeitsspeicher
(LTV-019, E-28-10); Fire TV wird nicht betrachtet (LTV-014, E-28-60); eine laufende Aufnahme läuft über das
Kontingent des Kontos hinaus zu Ende (Auftrag 15.1 «Account-Speicherlimits werden eingehalten», E-28-46). «Konzept freigegeben» und «Baufreigabe einer Stufe» sind damit nicht gesagt;
das Konzept hat Marco am 29. November 2026 gesondert freigegeben, am selben Tag die Baufreigabe der Stufen 0 bis 6
erteilt (Nachtrag vom 29. November 2026 unten).

**Benannte Ausnahmen von bestehenden Kriterien** (je nur für Live-TV, Grenzen in `02-grundsatzentscheide.md`
Abschnitt 4 und ADR 0046 Punkt 5, A-1 bis A-12; A-13 ist nach Marcos Antwort E-28-04 (b) nicht gewählt und
entfällt; Stand: angenommen mit ADR 0046 am 29. November 2026, Stufe 0; gebaut wird je Stufe). **A-1:** Das
Nicht-Ziel «Live-TV und DVR» ist für Fernsehsender aufgehoben, ohne DRM, ohne Umgehung und ohne die Ausschlüsse
oben.

- **K-3 und AN-1 (Altersmodell, A-2):** gelten für Live-TV nicht. Das Hauptprofil schaltet Live-TV für ein Profil mit
  Altersgrenze frei oder sperrt es; freigegeben sieht es alle Sender des Kontos ohne Prüfung von Sender, Sendung
  oder Programmdaten. Für Filme, Serien, Hörbücher, Podcasts und alle Bibliotheken gilt K-3 unverändert;
  Sender, Sendungen und Aufnahmen erscheinen nie auf der Startseite, in Top Picks, Sammlungen oder Downloads der
  Bibliothek; die Programmsuche gibt es nur im Live-TV-Bereich, nicht in der allgemeinen Suche (E-28-23).
- **Sichtbarkeit privater Aufnahmen (A-6, A-12):** Aufnahmen gehören dem Profil. Nur das Hauptprofil desselben Kontos darf
  die Aufnahmen seiner Profile mit Altersgrenze sehen, löschen und abspielen; Profile ohne Altersgrenze bleiben
  ganz privat. Der Administrator sieht keine Titel fremder Aufnahmen, nur Belegung und technische Zustände.
  Das Hauptprofil verwaltet diese Aufnahmen auch ohne eigenes Recht «Live-TV» (A-12, E-28-42): Liste,
  Belegung und Löschen, nicht das Abspielen. Geplante Aufnahmen und Regeln dieser Profile sieht es nur lesend;
  löscht es eine Aufnahme, bekommt das Profil eine Meldung (E-28-43).
- **ADR 0032 und B-1 (nichts löscht automatisch, Medien nur lesend; A-4, A-7):** Aufnahmen werden nur nach der
  Aufbewahrungsfrist oder «behalte die letzten N Folgen» gelöscht, die das Profil selbst gewählt hat; ein volles
  Kontingent lehnt die neue Aufnahme ab und meldet sie. Aufnahmen und Puffer liegen in eigenen, schreibbaren
  Live-TV-Speicherorten, nur über `paths`, nie in Bibliotheksordnern; der Startpuffer liegt nur im
  Arbeitsspeicher (E-28-10 (b)).
- **«Nichts im lokalen Netz» (ADR 0025; A-3, A-9):** Quellen im Heimnetz sowie UDP, RTP und Multicast nur, wenn der
  Administrator sie mit festen Einzelzielen je Quelle freigibt (je Eintrag eine Adresse mit einem Port; ein kleines
  Netz bis /28 nur mit zweiter Bestätigung und nie mit dem Gateway); Loopback und Link-Local nie. Dasselbe gilt
  für EPG-Quellen des Administrators (E-28-25 (a)). Netzmodus «host» und veröffentlichte UDP-Ports nur als
  freiwillige Zusatzdatei, nie in der Standard-Compose-Datei (A-9). Alles erst mit Stufe H; Radio, Podcasts und
  Bilder bleiben unverändert.
- **ADR 0025 «FFmpeg sieht keine Adresse» und Regel 3:** FFmpeg liest DASH und HLS mit fMP4 nur über den
  Weiterleiter des Servers, nur mit erzwungener Sperre, erst nach der Messung M-10 und nie im Netzmodus «host»
  (A-10, Stufe W, nicht gebaut); `execve` für die Hülle vor FFmpeg nur im Paket `internal/transcode` (A-11). Eine
  Umwandlung ohne Sperre gibt es nicht: A-13 ist nicht gewählt (E-28-04 (b)), ohne Sperre nur der Direktweg.
- **ADR 0045 (A-5):** Die drei Live-TV-Rechte folgen nicht der Altersgrenze; das Wunschrecht bleibt unter ADR 0045.
- **A-8 (Kinderprofil-Vertragstest):** Sender, Sendungen und Aufnahmen sind keine Titel mit Altersfreigabe und
  zählen im Test nicht als Verstoss; Live-Antworten tragen keine `ItemRef`, für Titel bleibt der Test unverändert.

**Verweis:** Konzept 28 (`docs/planning/28-live-tv/`), Mockups `docs/planning/mockups/28-live-tv/`, Übersicht
der Dokumentänderungen `docs/planning/28-live-tv/21-aenderungen-an-dokumenten.md`, ADR 0046 (angenommen).

**Nachtrag vom 29. November 2026: Baufreigabe Stufen 0 bis 6** (dritter Nachtrag zu Frage 37 in
`docs/planning/04-entscheidungen.md`). Marco hat die Baufreigabe für die Stufen 0, 1a, 1b, 2, 3, 4, 5 und 6 aus
`docs/planning/28-live-tv/18-umsetzungsplan.md` erteilt und die Messungen der Stufe V ersatzlos gestrichen; sie sind
kein Tor mehr. Die Stufen H, L, W und E haben keine Baufreigabe. Jede Live-Umwandlung läuft nur mit wirksamer Sperre;
ohne Sperre gibt es nur den Direktweg (E-28-04 (b)). Alle Ausschlüsse oben bleiben.
