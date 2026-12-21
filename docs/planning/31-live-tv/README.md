# Konzept 31: Live-TV («Fernsehen»), Neukonzeption

Stand: 10. Dezember 2026, Fassung 2 (nach unabhängiger Prüfung). **Von Marco am 10. Dezember 2026 freigegeben**,
mit den fünf Empfehlungen aus Abschnitt 21 (Frage 40 im Entscheidungsprotokoll). Grundlage ist allein Marcos Auftrag
vom 10. Dezember 2026 ([auftrag-2026-12-10.md](auftrag-2026-12-10.md)). Die früheren Live-TV-Konzepte 28 und 30
und ihre Entscheide sind aufgehoben und waren keine Vorlage (zur Frage, wie weit das gelungen ist, siehe die
Prüfung, Teil «Altlasten»). Die unabhängige Prüfung und was aus ihr folgte, steht in
[pruefung.md](pruefung.md), der Architekturentscheid in [ADR 0059](../../adr/0059-live-tv-ein-empfang-im-server.md)
(Status «angenommen»).

**Freigegeben ist das Konzept, noch nicht der Bau.** Live-TV ist damit im Umfang dieses Konzepts eine benannte
Ausnahme von den Nicht-Zielen (CLAUDE.md, Regel 11); gebaut wird erst auf Marcos Bauauftrag.

Motto: **Einfach. Schnell. Stabil. Ohne Schnickschnack.** Rangfolge bei Zielkonflikten: (1) Senderstart und
Senderwechsel, (2) Stabilität, (3) Einfachheit, (4) Ressourcen, (5) weitere Funktionen.

## Wie dieses Dokument zu lesen ist

Jede Aussage trägt, wo es zählt, eine Kennzeichnung:

| Zeichen | Bedeutung |
|---|---|
| **[M]** | Verbindliche Anforderung aus Marcos Auftrag |
| **[E]** | Technische Empfehlung dieses Konzepts (mit Marcos Freigabe vom 10. Dezember 2026 bestätigt) |
| **[D]** | Extern dokumentierte Eigenschaft (Norm, Herstellerdokumentation, Quellcode); Quelle in Abschnitt 22 |
| **[A]** | Technische Annahme, nicht praktisch geprüft |
| **[O]** | Produktentscheidung, siehe Abschnitt 21. Bei der Freigabe alle wie empfohlen entschieden; das Zeichen bleibt als Verweis auf die Begründung stehen |
| **[Z]** | Leistungsziel, nicht gemessen und nicht zugesichert |

**In diesem Konzept steht kein einziger eigener Messwert.** Der Auftrag verbietet Messungen, Prototypen und
Versuche in der Konzeptphase. Jede Zeitangabe ist eine Schätzung aus Dokumentation und Rechnung ([A] oder [Z])
oder ein Wert aus einer genannten fremden Quelle ([D]).

Anforderungen tragen neue Nummern mit dem Vorsatz `K31-` (`K31-F` Funktion, `K31-N` nichtfunktional, `K31-S`
Sicherheit). Sie haben keinen Bezug zu den Nummern früherer Konzepte (`LTV-…`, `NF-…`).

Begriffe: **Quelle** = eine Senderliste, ein Xtream-Zugang oder eine einzelne Strom-Adresse. **Sender** = ein
Eintrag daraus. **Empfang** = die eine Verbindung des Servers zu einem Sender (bei Multicast die Mitgliedschaft in
der Gruppe). **Empfangsplatz** = ein gleichzeitig erlaubter Empfang eines Zugangs (5.6). **Warm** = der Server empfängt
den Sender schon. **Kalt** = der Empfang muss erst aufgebaut werden. **Einstiegspunkt** = eine Stelle im Strom, ab
der ein Decoder ohne Vorwissen ein Bild zeigen kann (Random Access Point, RAP).

## 1. Ziele und Nicht-Ziele

### 1.1 Ziele

1. Fernsehen fühlt sich an wie ein Fernseher: Ein Tastendruck, und der neue Sender läuft. [M]
2. Alle Quellenarten des Auftrags laufen über **einen** Weg durch den Server: M3U (Datei, Adresse), einzelne
   Adresse, Xtream, Multicast über UDP und RTP, HTTP, HTTPS, HLS. [M]
3. Jeder Sender ist auf allen drei Clients (Web-App, Android-Handy-App, Android-TV-App) im Heimnetz und ausserhalb
   schaubar, auch Multicast-Sender, ohne dass das Gerät Multicast braucht. [M]
4. Pause, Fortsetzen und «zurück zu Live». Bis zum 15. Dezember 2026 mit Speicher allein im Gerät [M]; seither
   über einen Pause-Speicher im Server, für alle Geräte (Marcos Entscheid, Abschnitt 12).
5. Programmführer mit sicherer automatischer und mit händischer Zuordnung. [M]
6. Das Recht «Fernsehen» je Konto und Profil, im Server durchgesetzt. [M]
7. Eine Verwaltung, in der eine Senderliste in wenigen Schritten zum ersten Bild führt. [M]

### 1.2 Nicht-Ziele

Aus dem Auftrag, Abschnitt 21 [M]: Aufnahmen, DVR, Aufnahmeplanung, Serienaufnahmen, Timeshift im Server,
Catch-up, Xtream-VOD und Xtream-Bibliotheken, eigenes VPN, Cluster, externe Transcoding-Knoten, zusätzliche
Dienste, Enterprise-Funktionen, KI-Empfehlungen und KI-Vorhersagen, Analyseplattform, Werbung, DRM-Umgehung.
Nichts davon wird vorbereitet: keine Tabellen, Schnittstellen oder Module auf Vorrat. Einzige benannte Ausnahme
beim Timeshift im Server: der Pause-Speicher je pausierendem Player (Marcos Entscheid vom 15. Dezember 2026,
Abschnitt 12). Er kennt nur Pause, Fortsetzen und «Live»; Spulen, Aufnahmen und Catch-up bleiben ausgeschlossen.

**Nachtrag vom 19. Dezember 2026:** Marcos Auftrag vom 19. Dezember 2026 hebt den Ausschluss von Aufnahmen,
Aufnahmeplanung und Serienaufnahmen für genau die Funktion aus
[Konzept 32](../32-aufnahmen/README.md) auf (Frage 41 im Entscheidungsprotokoll,
[ADR 0062](../../adr/0062-fernsehaufnahmen-als-verbraucher-des-empfangs.md)). Für **dieses** Konzept bleibt der
Satz oben wahr: Fernsehen selbst nimmt nichts auf, und sein Pause-Speicher wird keine Aufnahmefunktion. Alle
anderen Nicht-Ziele dieses Abschnitts bleiben, auch Timeshift im Server ausserhalb tatsächlicher Aufnahmen und
Catch-up. Was Konzept 32 am Empfang ergänzt (Mitschnitt, Warten auf einen Platz, der ruhige Dauerversuch bis zum Ende des
Aufnahmefensters als benannte Ausnahme von K31-N-05), steht dort in Abschnitt 5.

Zusätzlich lässt dieses Konzept bewusst weg [E]: Vorschau beim Blättern, Bild-in-Bild, Mini-Player, Spulen im
Pause-Speicher, Erinnerungen, Suche im Programm, Sendergruppen je Profil, Altersfreigaben je Sendung,
Ersatzquelle je Sender, Hochladen eigener Logos, eine anpassbare Bitrate je Zuschauer, weitere Clients (Apple TV,
iOS-App, webOS, Tizen), Protokolle RTSP, RTMP, SRT und MMS, verschlüsselte Ströme jeder Art, HLS mit getrennter
Tonspur.

## 2. Funktionale Anforderungen

Spalte «Herkunft»: Abschnitt des Auftrags oder [E]. Jede Zeile ist nach dem Bau mit einem kurzen automatischen
Test oder einer Handprüfung an einer nachgestellten Quelle belegbar (Abschnitt 18).

### 2.1 Quellen

**Nachtrag vom 16. Dezember 2026 (Paket 14, 20.3):** Aus einer Liste oder einem Xtream-Zugang kommt nichts von selbst ins Angebot. Nach der Prüfung wählt Marco «Alles übernehmen» oder «Auswählen …» (ab 200 Sendern vorgewählt); gewählt wird in der Senderliste der Quelle. Das Abwählen von Gruppen im Formular (`disabledGroups`) entfällt. K31-F-53 (vier Handlungen bis zum Bild) gilt nur noch unter 200 Sendern (20.3.12, Punkt 7).

| ID | Anforderung | Abnahme | Herkunft |
|---|---|---|---|
| K31-F-01 | Eine Quelle entsteht aus **einem** Feld «Adresse oder Datei» (für Xtream zusätzlich drei Felder, K31-F-05). Der Server erkennt die Art selbst: M3U-Senderliste, Xtream-Zugang, einzelner Strom (HTTP/HTTPS als MPEG-TS, HLS, UDP- oder RTP-Multicast), Programmdatei. | Je Art eine nachgestellte Quelle: richtige Art, Ergebnis in einem Satz **vor** dem Speichern. Eine HLS-Playlist wird nie als Senderliste gelesen, eine Senderliste nie als Strom. Eine Webseite, RTSP oder eine XMLTV-Datei ergeben je einen eigenen klaren Fehlertext. | M 6, 12 |
| K31-F-02 | Aus der Liste übernommen: Name, Logo, Gruppe, Nummer, EPG-Kennung, EPG-Adresse, Strom-Adresse, Zugangsparameter (z. B. `user-agent`, `http-referrer`). | Testliste mit allen Attributen: jedes Feld steht beim Sender. Fehlende Attribute brechen nichts ab. | M 12 |
| K31-F-03 | Aktualisieren von Hand und nach Zeitplan. Eigener Name, Nummer, Gruppe, Ein/Aus, Bereithalten, Favoriten und EPG-Zuordnung bleiben erhalten. | Liste mit geänderter Reihenfolge, geänderten Adressen und umbenannten Sendern: Die eigenen Angaben stehen danach unverändert beim selben Sender. | M 12 |
| K31-F-04 | Eine leere, fehlerhafte oder stark geschrumpfte Antwort ersetzt den Bestand nie. | Leere Antwort, HTML statt Liste, abgeschnittene Liste, Liste mit weniger als der Hälfte der Sender: alter Stand bleibt, die Übersicht meldet ein Problem, «Trotzdem übernehmen» gibt es nur von Hand. | M 12 |
| K31-F-05 | Xtream: Einrichtung mit den drei Feldern Server, Benutzer, Passwort. Eine Xtream-M3U-Adresse (`get.php?username=…&password=…`) wird erkannt und als Xtream-Zugang vorgeschlagen. | Drei Felder ausfüllen: Zugang geprüft, Sender geladen. Adresse einfügen: Vorschlag «Xtream-Zugang erkannt», Felder vorausgefüllt. Nach dem Speichern steht die Adresse mit Zugangsdaten nirgends im Klartext (K31-S-01). | M 13 |
| K31-F-06 | Xtream liefert: Anmeldung, Live-Kategorien, Live-Sender, Namen, Logos, Programmdaten, Zustand des Zugangs, Ablaufdatum, erlaubte Verbindungen, soweit der Anbieter sie meldet. Nur Live. | Nachgestellter Anbieter: Werte stehen in der Verwaltung. Fehlen Felder, steht «unbekannt», nichts bricht ab. VOD- und Serien-Endpunkte ruft der Server nie auf. | M 13 |
| K31-F-07 | Xtream verträgt abweichende Anbieter: Zahl als Text, `null`, Liste als Objekt, Base64 in Texten, fehlende Felder, HTML-Fehlerseiten. | Tabellentest mit den Abweichungen aus Abschnitt 10.2: jede ergibt entweder den richtigen Wert oder einen benannten Fehler, nie einen Absturz und nie halbe Daten. | M 13 |
| K31-F-08 | Die Zahl gleichzeitiger Empfänge je Zugang («Empfangsplätze») wird **nie** überschritten: nicht durch Bereithalten, nicht durch schnelles Zappen, nicht durch Prüfläufe, nicht durch zwei Quellen desselben Zugangs, nicht nach einem Neustart. | Nachgestellter Anbieter zählt offene Verbindungen: bei jeder Folge aus Zappen, Bereithalten, Abgleich, «Sender prüfen», Neustart und zwei Quellen desselben Zugangs bleibt die Zahl ≤ Grenze. | M 9, 13 |

### 2.2 Wiedergabe

| ID | Anforderung | Abnahme | Herkunft |
|---|---|---|---|
| K31-F-10 | Jeder eingeschaltete Sender ist in Web-App, Handy-App und TV-App abspielbar, im Heimnetz und ausserhalb, über dieselbe Adresse des Servers und die bestehende Anmeldung. | Je Client ein Sender je Quellenart. Ausserhalb: derselbe Aufruf über die öffentliche Adresse der Installation. | M 6 |
| K31-F-11 | Multicast-Sender erreichen Geräte, die selbst kein Multicast empfangen können. Der Server empfängt, das Gerät bekommt HTTP. | Gerät in anderem Netz als die Quelle spielt einen Multicast-Sender. Am Gerät ist keine Multicast-Einstellung nötig. | M 10 |
| K31-F-12 | Schauen mehrere denselben Sender, gibt es **einen** Empfang. | Zwei und fünf Zuschauer desselben Senders: beim nachgestellten Anbieter ist genau eine Verbindung offen. | M 9, 13 |
| K31-F-13 | Senderwechsel ohne Zwischenschritt: vor, zurück, Direktwahl, Liste, Programmführer. Der zuletzt gewählte Sender gewinnt, alles davor wird beendet. | 10 Wechsel in 2 s: am Ende läuft der letzte Sender, im Server bleibt kein Zuschauer und kein Hilfsprozess der übersprungenen Sender zurück, die Empfangsplätze stimmen. | M 7, 16 |
| K31-F-14 | Pause, Fortsetzen, «Live» für alle Geräte über den Server (Abschnitt 12): Der Server speichert ab der Pause je Player in einen Ordner aus der Umgebung; das Gerät lädt in der Pause nichts. Ohne Pause entsteht keine Datei. **Neu gefasst am 15. Dezember 2026:** Bis dahin hiess die Anforderung «Der Speicher liegt nur im Gerät. Der Server legt für eine Pause nichts an.» Marcos Entscheid hebt das bewusst auf. | Tests mit Uhr-Attrappe (12.3): Pause und Fortsetzen ohne Lücke in den Paketen; «Live» verwirft den Ordner; ohne Lebenszeichen nach 90 s verworfen; Höchstdauer und Budget halten den Abzweig an, das Gespeicherte spielt, dann Live; neue Generation endet an der Naht; Neuabruf setzt fort; Browser mit `#EXT-X-ENDLIST`; 409 mit Grund; entzogenes Recht beendet die Pause; ein Senderstart ohne Pause legt keine Datei an. | M 15, aufgehoben durch Marcos Entscheid vom 15. Dezember 2026 |
| K31-F-15 | Der Server liefert einem Gerät nur eine Form, die es abspielen kann: das Original, eine Fassung mit umgewandeltem Ton, oder die klare Meldung «Dieser Sender kann hier nicht abgespielt werden». | Gerät ohne AC-3: Sender mit AC-3 läuft mit Ton. Browser und Sender mit MPEG-2-Bild: Meldung statt schwarzem Bild (siehe [O] 21.3). | M 17 |
| K31-F-16 | Nach einer Störung erholt sich die Wiedergabe selbst, mit begrenzten Versuchen. Danach steht eine Meldung mit Ursache und «Nochmals». | Mit Uhr-Attrappe: Quelle 5 s weg, Bild kommt ohne Eingriff zurück. Quelle 2 min weg: nach der Versuchsfolge aus 5.7 Meldung; ohne Zuschauer nur der ruhige Versuch für bereitgehaltene Sender. | M 16 |

### 2.3 Bereithalten

| ID | Anforderung | Abnahme | Herkunft |
|---|---|---|---|
| K31-F-20 | Der Administrator legt je Sender fest, ob der Server ihn dauernd empfängt («Bereithalten»). | Schalter an: Sender ist warm, ohne dass jemand schaut. Der Wechsel dorthin startet aus dem Startpuffer. | M 9 |
| K31-F-21 | Zuschauer gehen vor. Braucht ein Zuschauer einen Empfangsplatz, weicht zuerst ein nachlaufender, dann ein bereitgehaltener Sender. Ein Sender mit Zuschauern weicht nie. | Zugang mit 3 Plätzen, 2 bereitgehaltene Sender, ein Zuschauer auf einem dritten; ein zweiter Zuschauer wählt einen vierten: Ein bereitgehaltener endet, der zweite Zuschauer sieht sein Bild, der erste bleibt ungestört. | M 9, 13 |
| K31-F-22 | Auf Geräte geht nur der gewählte Sender. Kein Client lädt Sender im Voraus. | Zähler im Server beim Zappen eines Players: nie mehr als ein Abruf dieses Players gleichzeitig offen (beim Wechsel kurz der endende und der neue). | M 9 |
| K31-F-23 | Verlässt der letzte Zuschauer einen Sender, bleibt der Empfang kurz bestehen (Nachlauf). | Hin- und Herschalten zwischen zwei Sendern: Der zweite Wechsel zurück ist warm. | E |
| K31-F-24 | Für Multicast-Quellen hält der Server zusätzlich den vorherigen und den nächsten Sender der Liste des Zuschauers warm. | Zuschauer auf Sender 5 einer Multicast-Quelle: 4 und 6 sind sofort warm. Zugänge mit Limit: nie. | E |

### 2.4 Netz

| ID | Anforderung | Abnahme | Herkunft |
|---|---|---|---|
| K31-F-30 | Empfang von Multicast über UDP und über RTP, mit und ohne feste Quelladresse (SSM), auf einer bestimmten Netzwerkschnittstelle. | Nachgestellte Sender `udp://@gruppe:port`, `rtp://@gruppe:port`, `udp://quelle@gruppe:port`: je gültiges TS mit Einstiegspunkt beim Zuschauer. | M 10 |
| K31-F-31 | Braucht eine Quelle Zugriffe, die der Schutz des Servers sonst sperrt (Multicast-Gruppen, Adressen im Heimnetz), zeigt die Verwaltung **einen gebündelten Vorschlag je Quelle** mit «Freigeben», «Ablehnen», «Details». | Liste mit 300 Multicast-Sendern: ein Vorschlag, ein Klick. Ohne Freigabe öffnet der Server keinen dieser Zugriffe. | M 11 |
| K31-F-32 | Eine Freigabe gilt genau für die Ziele dieser Quelle (8.4) und nur für Fernsehen. Vorhandene passende Freigaben gelten weiter. Jede Freigabe ist widerrufbar. | Aktualisierte Liste mit 3 neuen Gruppen: Vorschlag nur für die 3 neuen. Widerruf: die betroffenen Sender enden sofort. | M 11 |
| K31-F-33 | Der Server erkennt, wenn Multicast nicht ankommt, und nennt die wahrscheinlichen Ursachen in Alltagsworten. Router, Firewall und Host ändert er nie. | Gruppe ohne Daten: Meldung nach 5 s mit Hinweisen (Netz des Containers, IGMP, Schnittstelle). Kein Befehl an fremde Geräte im Code. | M 10, 11 |

### 2.5 Programmführer

| ID | Anforderung | Abnahme | Herkunft |
|---|---|---|---|
| K31-F-40 | Programmdaten aus XMLTV: eigene Adresse, Verweis in der M3U-Liste, `xmltv.php` eines Xtream-Zugangs. Abruf nach Zeitplan im Hintergrund. | Je Herkunft eine Testdatei (auch gzip): Sendungen stehen bei den Sendern. | M 14 |
| K31-F-41 | Automatisch zugeordnet wird nur, was eindeutig ist. Alles andere ist ein Vorschlag, den der Administrator bestätigt, ändert oder verwirft. | Testsatz mit gleichen Namen, «+1»-Sendern, HD/SD-Paaren: keine falsche automatische Zuordnung. | M 14 |
| K31-F-42 | Händische und bestätigte Zuordnungen überleben jeden Abgleich. | Abgleich nach händischer Zuordnung: unverändert. | M 14 |
| K31-F-43 | Anzeige: laufende und nächste Sendung, Beginn, Ende, Beschreibung, einfaches Raster. Zeiten in der Zeitzone des Geräts, richtig über die Zeitumstellung. | Testdaten über die Umstellung Ende März und Ende Oktober: keine Lücke, keine Verschiebung um eine Stunde. | M 14 |
| K31-F-44 | Ein Sender ohne Programmdaten ist abspielbar. Beim Senderwechsel wird nie beim Anbieter nach Programmdaten gefragt. | Sender ohne Zuordnung spielt. Beim Zappen geht kein Aufruf an eine Programmquelle. | M 14 |

### 2.6 Bedienung und Rechte

| ID | Anforderung | Abnahme | Herkunft |
|---|---|---|---|
| K31-F-50 | Zuschauer haben in allen drei Clients: Senderliste, Gruppen, Vollbild, vor/zurück, Jetzt/Danach, Programmführer, Pause, Fortsetzen, Live. Keine Bestätigung, kein Dialog, keine Animation beim Wechsel. | Je Client die Schrittzahlen aus Abschnitt 11.5. Tastaturtest je Web-Seite, Oberflächentest je Handy-Seite (Regel 8). | M 18 |
| K31-F-51 | Die TV-App ist mit Steuerkreuz, OK und Zurück vollständig bedienbar. Kanal-, Ziffern-, Info- und Guide-Tasten sind Abkürzungen. | Jede Funktion ohne Sondertaste erreichbar. | M 18 |
| K31-F-52 | Favoriten je Profil: ein Stern je Sender, eine Gruppe «Favoriten». | Stern setzen: Sender steht in «Favoriten» dieses Profils, nicht bei anderen. | E (M 18 prüft) |
| K31-F-53 | Verwaltung im Web: Quellen hinzufügen, bearbeiten, aktualisieren, entfernen; Freigaben; Sender; Programmdaten zuordnen; Bereithalten; Probleme mit Ursache. | Von der M3U-Adresse bis zum ersten Bild höchstens 4 Handlungen, mit einer Netzwerkfreigabe 5 (Abschnitt 11.6). | M 12, 18 |
| K31-F-60 | Das Recht «Fernsehen» hat zwei Stufen: Der Administrator gibt es je Konto frei, das Hauptprofil schaltet es je Profil, auch für ein Kinderprofil (Abschnitt 14). | Kinderprofil mit eingeschaltetem Recht schaut. Kinderprofil ohne Recht: kein Eintrag in der Navigation; jeder Aufruf von Senderliste, Programmführer, Logo und Strom antwortet 404. | M 19 |
| K31-F-61 | Die bestehenden Grenzen des Profils gelten: tägliche Schauzeit und gleichzeitige Ströme. | Schauzeit aufgebraucht: Fernsehen endet mit dem vorhandenen Text. | M 19 |

## 3. Nichtfunktionale Anforderungen

| ID | Anforderung | Abnahme | Herkunft |
|---|---|---|---|
| K31-N-01 | Senderwechsel: Ziele aus Abschnitt 17. Bis zu einer von Marco beauftragten Messung sind es Ziele, keine Grenzwerte. | Abschnitt 17 nennt Ziele und spätere Kennzahlen. Gemessen wird erst, wenn Marco es beauftragt; der Bau enthält kein Messwerkzeug. | Z, M 23 |
| K31-N-02 | Der Server fügt beim warmen Wechsel keine Wartezeit hinzu: kein Prozessstart, keine Anfrage an den Anbieter, kein Warten auf einen Einstiegspunkt, kein Datenbankzugriff im Datenweg. | Test am Kern: Die Anfrage auf einen warmen Sender bekommt die ersten Bytes aus dem Speicher, ohne dass Empfang, Datenbank oder ein Prozess berührt werden (gezählt mit Attrappen). | M 7 |
| K31-N-03 | Dauerbetrieb über Stunden ohne wachsenden Speicher: Jeder Puffer hat eine feste Obergrenze, jede Warteschlange eine feste Länge. | Durchsicht und Test: Jeder Puffer des Kerns hat eine benannte Grenze; ein Test schreibt weit mehr als die Grenze und prüft die Grösse. | M 16 |
| K31-N-04 | Ein langsamer oder hängender Zuschauer bremst weder den Empfang noch andere Zuschauer. | Test: ein Zuschauer liest nicht; die anderen bekommen jedes Paket ohne Verzug; der hängende wird nach der Frist getrennt. | M 16 |
| K31-N-05 | Keine endlosen Wiederverbindungen, weder im Server noch im Client. Nach einer abgelehnten Anmeldung gar kein neuer Versuch. | Test mit Uhr-Attrappe: Folge der Versuche wie in Abschnitt 5.7, danach Ruhe. | M 16 |
| K31-N-06 | Wer nichts mehr braucht, gibt es frei: Zuschauer weg, Wechsel, Abbruch, Fehler. Empfang, Hilfsprozess und Verbindung enden innerhalb der Nachlaufzeit. | Test: nach jedem dieser Fälle sind Zähler für Zuschauer, Empfänge und Prozesse wieder auf dem erwarteten Stand. | M 16 |
| K31-N-07 | Programmdaten laden, speichern und zuordnen berührt den Datenweg der Ströme nicht. | Der Datenweg greift nie auf die Datenbank zu (K31-N-02); der Import schreibt in kleinen Transaktionen. | M 14 |
| K31-N-08 | Ein Prozess, kein neuer Dienst, keine neue Datenbank. Fremdprozesse nur über das Paket `transcode` (Regel 3) und nur für Wandlungen, nie für den Empfang und nie mit Netzzugriff. | Durchsicht: `depguard` und `forbidigo` bleiben grün; die ffmpeg-Aufrufe für Fernsehen enthalten keine Adresse. | M 22 |
| K31-N-09 | Andere Funktionen bleiben unberührt: Webradio, Abspielen, Transcoding-Plätze, Jobs. Ist Fernsehen nicht eingerichtet, läuft nichts davon. | Bestehende Tests grün; ohne Quelle startet der Server keinen Empfang, keinen Job-Lauf mit Wirkung und keinen Prozess. | M 4, 22 |
| K31-N-10 | Rechenlast und Speicher sind begrenzt und einstellbar: Empfänge je Zugang, warme Sender ohne Zuschauer insgesamt, Wandlungen gleichzeitig. | Grenze erreicht: klare Meldung statt Überlast (Abschnitt 16). | M 9, 20 |

Sicherheitsanforderungen (`K31-S`) stehen in Abschnitt 15.

## 4. Technologie- und Architekturvergleich

Schreibtischvergleich aus Normen, Herstellerdokumentation, Quellcode freier Projekte und veröffentlichten
Erfahrungen. Nichts davon ist hier gemessen. Quellen `[Qn]` stehen in Abschnitt 22.

### 4.1 Woraus eine Wechselzeit besteht

Gemessen wird vom Tastendruck bis zum ersten richtig dargestellten Bild des neuen Senders [M].

| Posten | Grösse | Wer bestimmt |
|---|---|---|
| Empfang öffnen | Multicast-Beitritt kurz, je nach Hausnetz [A]; HTTP-Anbieter mit TCP, TLS, Anmeldung und Weiterleitung 0,1 bis 0,8 s [A] | Netz, Anbieter |
| Warten auf Programmtabellen (PAT, PMT) | Bruchteile einer Sekunde [A] | Quelle |
| Warten auf den nächsten Einstiegspunkt | 0 bis eine Bildgruppe (GOP), im Mittel eine halbe. GOP im Fernsehen um 1 s, bei HEVC bis 5 s [D Q2] | Quelle |
| Startpuffer des Players | VLC 1000 ms, Media3 1000 ms als Vorgabe [D Q3, Q4] | Player, einstellbar |
| Decoder starten, erstes Bild | Zehntelsekunden, je nach Gerät [A] | Gerät |

Folgerung [E]: Die drei ersten Posten verschwinden, wenn der Server den Sender **schon empfängt** und die letzten
Sekunden mit den letzten Einstiegspunkten **im Arbeitsspeicher hält**. Der vierte schrumpft, wenn der Server dem
Gerät den Anfang als Stoss schickt statt in Echtzeit. So arbeiten SRS (`gop_cache`), msd_lite (Vorpuffer) und
die Schnellumschaltung nach RFC 6285 [D Q1, Q5, Q6]. Der Preis: Das Bild liegt um Bruchteile einer GOP hinter
der Sendekante. Eine veröffentlichte Messreihe dazu haben wir nicht gefunden; die Zeitangaben bleiben [A].

### 4.2 Untersuchte Techniken

| Technik (Auftrag, Abschnitt 8) | Befund | Urteil |
|---|---|---|
| Gerät spielt die Quelle direkt | Kein Multicast im Browser und ausser Haus, Zugangsdaten im Gerät, kein geteilter Empfang, Anbieterlimit je Gerät | verworfen |
| Weiterleitung über SlouchCat | Ein Empfang für alle, Rechte und Limits an einer Stelle, Multicast wird zu HTTP | **gewählt** |
| Gemeinsamer Strom für mehrere Zuschauer | Ein Ring je Sender, jeder Zuschauer mit eigenem Lesezeiger; bewährtes Muster (TVHeadend, msd_lite, SRS) [D Q5, Q6] | **gewählt** |
| MPEG-TS | Format fast aller IPTV-Quellen; trägt H.264, HEVC, MPEG-2, AAC, MP2, AC-3 ohne Umpacken; Media3 liest es [D Q13] | **gewählt** als inneres Format und als Endform für Android |
| UDP und RTP bis zum Gerät | Nur im Heimnetz, nicht im Browser, WLAN-Multicast unzuverlässig | nur für den Empfang im Server |
| HTTP, ein langer Abruf | Eine Anfrage, erste Bytes sofort abspielbar, läuft durch jeden Reverse Proxy mit abgeschalteter Pufferung [D Q19] | **gewählt** |
| HLS zum Gerät | Robust, aber kalt eine GOP langsamer (ein Segment muss fertig sein), Abfragetakt je Segment | für den Browser **gewählt** (vorhandene Bibliothek); für Android nur Ausweichweg |
| Low-Latency HLS | Verlangt Teilsegmente, Vorlade-Hinweise und blockierende Playlists; Rückstand laut Entwurf mindestens 2 bis 3 Teilsegmentdauern [D Q7]; viel Bau für keinen Gewinn beim Wechsel | verworfen |
| WebRTC | Browser müssen nur Opus und G.711 können, B-Bilder sind nicht vorgesehen [D Q8]: Ton und oft Bild müssten immer neu kodiert werden. Gewinn wäre Latenz, nicht Wechselzeit | verworfen |
| Umpacken (Remux) | Nötig für Browser (kein MPEG-TS in MSE von Chrome und Firefox [D Q9]) | **gewählt**, ein Prozess je Sender |
| Transcoding | Ton: nötig, wo das Gerät MP2, AC-3 oder E-AC-3 nicht kann. Bild: nur für Browser bei MPEG-2, Zeilensprung, HEVC ohne Decoder | Ton **gewählt**; Bild [O] 21.3 |
| Hardware-Dekodierung | Standard in Media3 (MediaCodec) und im Browser | genutzt, nichts zu bauen |
| Player-Instanz wiederverwenden | Eine Instanz je Vollbild, beim Wechsel nur neues Medium | **gewählt** |
| Decoder wiederverwenden | Media3 gibt Decoder im Vordergrundmodus nicht frei [D Q29]; ob ein Gerät ihn dann weiterbenutzt, hängt am Gerät [A] | eingestellt (11.2) |
| Kurzer Startpuffer im Server | Kern der Lösung (4.1) | **gewählt**, hart begrenzt |
| Sender vorladen | Macht aus kalt warm; im Server, nie im Gerät | **gewählt** (Abschnitt 7) |
| Verbindungen wiederverwenden | HTTP/2 oder Keep-Alive zum Server; zum Anbieter bringt es nichts (ein Strom je Verbindung) | genutzt |

### 4.3 Gesamtvarianten

Annahmen der Rechnung [A]: Heimnetz, HD-Sender mit 8 Mbit/s, GOP 1 s. Die Zeiten sind Schätzungen aus den
Posten in 4.1 und Abschnitt 6.

| | **A: Warmer TS-Ring; Android langer Abruf, Browser kurze Segmente mit hls.js** | A2: wie A, Browser mit endlosem fMP4 und eigenem Lader | B: wie A2, Browser-Umpacken in Go | C: TS für alle, Browser mit mpegts.js | D: Kurz-HLS für alle Clients | E: ffmpeg je warmem Sender vor dem Ring |
|---|---|---|---|---|---|---|
| Wechsel warm, Android | 0,1–0,4 s | wie A | wie A | wie A | 0,2–0,5 s | wie A plus Verzug des Muxers |
| Wechsel warm, Browser | 0,15–0,4 s, wenn die Wandlung läuft | etwa 0,1 s schneller | wie A2 | Browser packt selbst um | wie A | wie A |
| Start kalt | Empfang + Einstiegspunkt; Browser zusätzlich ein fertiges Segment | Browser ein halbes Segment schneller | wie A2 | wie A | überall **plus eine GOP** | plus Prozessstart je Kaltstart |
| Stabilität | Android: ein Abruf, Bruch = neuer Abruf. Browser: erprobte Bibliothek, die schon im Projekt ist | eigener Lader muss Pufferräumung, Kontingentfehler, Nahtstellen, Aufholen und iPhone selbst lösen | zwei Browser-Wege | Browser kann MP2, AC-3 nach DVB und MPEG-2 nicht (Beleg in 4.4) | sehr hoch | Prozess je warmem Sender |
| Pause im Browser | kurz (Puffer des Browsers, [O] 21.2) | lang möglich (eigener Speicher) | wie A2 | – | kurz | wie A |
| CPU | Durchreichen fast nichts; ffmpeg nur für geschaute Sender mit Wandlung | gleich | etwas weniger | Server wenig, Gerät mehr | wie A | Ton-Kodierung für jeden warmen Sender |
| RAM je warmem Sender | etwa 8 MB | gleich | gleich | gleich | mehr (mindestens 4 GOP) | 40–80 MB |
| Eigenbau | Paketleser, Ring, Verteilung | zusätzlich der Lader im Browser | zusätzlich ein fMP4-Muxer | Fremdbibliothek eines Einzelnen, Wandlung im Server trotzdem nötig | Segmentierer und Playlists für alle | hoch |
| Lizenzen | ffmpeg als Prozess (GPL, schon im Image), Go-Bibliotheken MIT/BSD, hls.js Apache-2.0 (vorhanden) | gleich | MIT | Apache-2.0 | wie A | wie A |

Früh verworfen: fertige Relais einbetten (MediaMTX, go2rtc, Dispatcharr, Threadfin: ein zweites System mit eigenen
Rechten und eigener Konfiguration), libVLC als zweite Engine in den Apps (92,6 MB, LGPL-2.1, doppelte Pflege
[D Q28]), ein Puffer je Zuschauer im Server (vom Auftrag verboten).

**Empfehlung: Variante A** [E]. Für Android ist der lange Abruf aus dem warmen Ring der schnellste Weg, und er hat
am wenigsten Teile. Für den Browser ist der Unterschied zwischen A und A2 klein (rund 0,1 s warm, ein halbes
Segment kalt [A]); A nimmt dafür eine Bibliothek, die das Projekt schon für die Bibliothek benutzt, statt einen
eigenen Lader zu bauen (Auftrag, Abschnitt 22). Der Preis von A ist eine kurze Pause im Browser. Weil das eine
Pflichtfunktion berührt, hat Marco entschieden: [O] 21.2, Variante A. D bleibt der beschriebene Ausweichweg für Android, falls
Quellen im Betrieb häufig brechen.

### 4.4 Bibliotheken und vorhandene Bausteine

| Baustein | Bibliothek | Stand, Lizenz | Urteil |
|---|---|---|---|
| Codec-Köpfe lesen (H.264, HEVC, MPEG-2) | `bluenviron/mediacommon` | v2.10.1, MIT, vom Autor von MediaMTX gepflegt | **neu** im Server. Sie bringt `go-astits` als Abhängigkeit mit [D Q34]; ob der Paketleser dessen Tabellenleser nutzt oder die zwei Tabellen (PAT, PMT) selbst liest, entscheidet der Bau |
| HLS-Playlists lesen | `bluenviron/gohlslib`, nur `pkg/playlist` | v2.4.9, MIT | **neu** im Server |
| Multicast-Beitritt | `golang.org/x/net/ipv4` | Go-Projekt, BSD | **neu** (Begleiter) [D Q17] |
| XMLTV | Go `encoding/xml` | Standardbibliothek | vorhanden [D Q22] |
| Ton wandeln, für den Browser umpacken | jellyfin-ffmpeg 7.1.4 als Prozess | GPL, schon im Image | vorhanden |
| Android | Media3 1.11.1 (`TsExtractor`) | Apache-2.0 | vorhanden; keine zweite Engine |
| Browser | hls.js 1.7.3 | Apache-2.0 | vorhanden; spielt heute die Bibliothek |
| nicht genommen | mpegts.js 1.8.2 (Einzelprojekt; laut eigener Anleitung ohne MPEG-2-Bild, und der Zweig für AC-3 nach DVB ist im Quelltext auskommentiert [D Q10, am 10.12.2026 nachgelesen]); pion (der RTP-Kopf sind 12 Byte); Media3-FFmpeg-Erweiterung (NDK-Bau oder GPL-3.0-Artefakt, an die Media3-Fassung gebunden [D Q28]) | | |

**Vorbild Webradio.** Das Radio hat im selben Server schon ein Relais je Sender für alle Hörer, Generationen bei
Stromwechsel, Wiederverbinden mit wachsendem Abstand, einen HLS-Quellenleser hinter `netguard`, einen
ffmpeg-Packager über Pipes, eine Logo-Kette und die Anrechnung auf die Tagesgrenze (`internal/radio`). Fernsehen
übernimmt diese **Muster** und die gemeinsamen Pakete (`netguard`, `secrets`, `transcode`, `jobs`). Den Code des
Radios fasst es nicht an und teilt ihn nicht [M 4]: Ton-Rahmen und TS-Pakete sind verschiedene Daten, und das Radio
führt einen Zeitversatz im Server, den Fernsehen nicht haben darf.

Eigenbau bleibt klein und ist kein Streaming-Stack: ein Paketleser für MPEG-TS (feste 188-Byte-Pakete, kein
Demuxer, kein Muxer) und der Ring. Es entsteht kein eigener Decoder, kein eigenes Protokoll und kein eigener
Player.

## 5. Empfohlene Architektur

### 5.1 Überblick

```
Quelle                  Server (ein Prozess)                                        Gerät
──────                  ────────────────────                                        ─────
Multicast (Socket vom ─┐
  Begleiter)           │
HTTP / Xtream ─────────┼─► Empfänger ─► Paketprüfer ─► TS-Ring ─┬─► «Original»: TS, ein langer Abruf ──► Android TV, Handy
HLS ───────────────────┘   (einer je     (Einstiegs-   (RAM,    │
                            Sender)       punkte)      ~8 s)    └─► ffmpeg (nur Pipes, einer je Sender, nur bei Bedarf)
                                                                      ├─► TS mit AAC, zweiter Ring ─► langer Abruf ─► Android ohne Tondecoder
                                                                      └─► fMP4-Segmente (Fenster) ──► hls.js ───────► Browser
```

Ein Sender, ein Empfang, ein Ring. Ein Android-Zuschauer ist **ein langer HTTP-Abruf** mit der normalen Anmeldung;
ein Senderwechsel ist: alten Abruf schliessen, neuen öffnen. Der Browser holt kurze Segmente mit dem vorhandenen
hls.js. Es gibt keine Wiedergabesitzung und kein Token.

### 5.2 Bausteine im Server

| Paket | Aufgabe |
|---|---|
| `internal/live` | Der Dienst: je Sender ein Verteiler mit Ring, Zuschauer, Regel fürs Bereithalten, Empfangsplätze, Freigabeliste, Rechteprüfung, Strom-Endpunkte (`http.Handler`, Regel 6), Verwaltung. |
| `internal/live/ts` | Paketprüfer: 188-Byte-Raster, Programmtabellen, Einstiegspunkte, Bruch-Erkennung, Erkennen verschlüsselter Pakete. Kein Demuxer. |
| `internal/live/source` | Empfänger (HTTP-TS, HLS, Multicast), M3U-Leser, Xtream-Client, Erkennung der Eingabe. |
| `internal/live/epg` | XMLTV-Leser und Zuordnung. |
| `internal/transcode` | Zwei neue ffmpeg-Aufrufe, beide nur mit Pipes (Regel 3): «Kompatibel» (TS hinein; TS mit AAC und fMP4 hinaus) und «HLS-fMP4 → TS». |
| `internal/netguard` | Ein Zusatz: ein Wähler, der vor dem Ablehnen einer lokalen Adresse eine Freigabeprüfung des Aufrufers fragt. Das Verhalten für alle heutigen Aufrufer bleibt. |
| `cmd/slouchcat`, Unterbefehl `multicast` | Der Begleiter für den Multicast-Empfang (Abschnitt 8). |
| `internal/jobs` | Zwei Aufträge: Quellen abgleichen, Programmdaten laden. |

Neue Dienste, Datenbanken oder Ports gibt es nicht [M 22]. Der Begleiter ist derselbe Server-Binärcode im selben
Image und hört nur auf einem Unix-Socket. Die Abfragen von Fernsehen betreffen keine Titel (`items`); sie liegen wie
die des Radios ausserhalb von `queries/scoped/` (Regel 2 bleibt unberührt).

### 5.3 Empfang

- **HTTP und Xtream:** `http.Client` mit dem Wähler von `netguard` und den Freigaben der Quelle, je Quelle ein
  eigener Transport (K31-S-12). Die ersten Bytes müssen MPEG-TS sein (dreimal `0x47` im 188er-Raster), sonst bricht
  der Empfang ab: Es fliesst nie beliebiger Inhalt durch. Kommen 10 s keine Daten, gilt der Empfang als gebrochen.
- **HLS-Quellen:** Der Server ist hier der Client. Er liest die Playlist, nimmt die beste Variante und beginnt
  **drei Zieldauern vor dem Ende**, wie es RFC 8216 für Clients verlangt [D Q7]; danach lädt er Segment für
  Segment, frühestens im Takt der halben Zieldauer. TS-Segmente gehen unverändert in den Prüfer. fMP4-Segmente
  laufen durch einen ffmpeg-Prozess, der nur umpackt. Der Startpunkt eines Zuschauers liegt bei HLS-Quellen
  mindestens eine Zieldauer zurück (Regel in 5.4), sonst stünde das Bild bei jedem Segmentwechsel. HLS-Quellen bleiben
  damit von Natur aus träger und weiter hinter Live [A]. Varianten mit getrennter Tonspur (`EXT-X-MEDIA` mit
  `TYPE=AUDIO`) unterstützt die erste Fassung nicht; der Sender bekommt den Grund «Ton getrennt, nicht unterstützt».
- **Multicast (UDP, RTP):** Der Begleiter tritt der Gruppe bei und reicht den Socket an den Server (8.2). Der
  Server liest selbst, entfernt den RTP-Kopf und zählt Lücken.
- ffmpeg öffnet **nie** eine Adresse. Alles Netz liegt in Go und damit unter `netguard` (K31-S-02).

### 5.4 Der Ring

- Ein fester Speicher je warmem Sender, bemessen nach der Bitrate: etwa 8 s, höchstens 32 MB [E]. Die Obergrenze
  geht vor; passt bei sehr langer GOP nur ein Einstiegspunkt hinein, bleibt dieser eine. Der Ring ist der «kurze,
  gemeinsame, technische Startpuffer» des Auftrags und nichts darüber hinaus: Niemand kann daraus zurückspulen, er
  gehört keinem Zuschauer, er liegt nie auf der Platte. Der Pause-Speicher (Abschnitt 12, seit dem 15. Dezember
  2026) ist kein Teil des Rings: Erst bei einer Pause liest ein eigener Leser aus dem Ring und schreibt in
  Dateien; der Ring selbst bleibt im Arbeitsspeicher und wird nicht länger.
- **Halt für den Start einer Wandlung** (Nachtrag vom 16. Dezember 2026): Solange der Eingang einer Wandlung
  startet, schneidet die Zeitgrenze von 8 s nichts ab, was dieser Eingang noch nicht gelesen hat; ffmpeg liest
  beim Starten nichts, und ein Anbieter, der seinen Puffer schneller als in Echtzeit schickt, füllt den Ring in
  dieser Zeit über die 8 s hinaus. Der Halt endet beim ersten von drei Ereignissen: Der Eingang liest am neuesten
  Paket, nachdem er mehr weitergegeben hat, als die Leitung zu ffmpeg fasst (ffmpeg liest also und hat
  aufgeholt); 10 s nach seinem Beginn (die Wartezeit, nach der ein Browser ohnehin aufgibt, `coldStartWait`; eine
  daraus abgeleitete Einstellung, kein Befund); die Generation des Eingangs endet. Die Obergrenze von 32 MB geht
  auch dem Halt vor. Danach fällt eine Wandlung, die langsamer als Echtzeit liest, wie jeder Zuschauer nach etwa
  8 s aus dem Ring.
- **Einstiegspunkte** sucht der Paketprüfer nur auf der Bild-PID und über Paketgrenzen hinweg: H.264 ein IDR-Bild,
  oder ein I-Bild mit Wiedereinstiegs-Hinweis (Recovery-Point-SEI), hilfsweise ein I-Bild allein; HEVC ein
  IRAP-Bild; MPEG-2 ein Sequenzkopf mit I-Bild. Ein wiederholter Parametersatz allein ist **kein** Einstiegspunkt.
  Das Bit `random_access_indicator` ist nur ein Hinweis [E, aus der Prüfung]. Die Verwaltung zählt je Sender die
  Einstiege ohne IDR.
- **Startpunkt eines Zuschauers:** der jüngste Einstiegspunkt, hinter dem schon so viel Strom liegt, wie der Player
  zum Loslaufen braucht: Startpuffer (300 ms, 11.2) plus 200 ms Spielraum, weil der Ton im Strom dem Bild oft
  nachläuft [A]. Gerechnet wird in Stromzeit (PCR), nicht in Ankunftszeit. Erfüllt das kein Punkt im Ring, gilt der
  älteste. Bei HLS-Quellen liegt der Startpunkt zusätzlich mindestens eine Zieldauer zurück (5.3). Der Wert folgt
  also aus dem Startpuffer und ist eine Einstellung, kein Befund. Das erste Bild kostet
  er nicht (es kommt vom Anfang des Stosses); er kostet Abstand zu Live.
- Vor die Daten stellt der Server die Programmtabellen, damit das Gerät nicht auf sie warten muss. Trägt ein Strom
  mehrere Programme, wählt der Server das erste mit einer Programmnummer ungleich 0 und reicht nur dessen PIDs
  durch; die Tabellen schreibt er nicht um. Füllpakete lässt er weg.
- **Verteilung:** Jeder Zuschauer hat einen eigenen Lesezeiger. Der Empfänger schreibt, ohne je auf einen
  Zuschauer zu warten. Jeder Schreibvorgang zum Gerät hat eine Frist von der Länge des Rings (8 s): Wer so lange
  nichts abnimmt, ist ohnehin aus dem Ring gefallen (`http.ResponseController` [D Q18]).
- **Langsamer Zuschauer:** Überholt der Ring seinen Lesezeiger, beendet der Server dessen Abruf. Das Gerät ruft
  neu ab und steht wieder an einem Einstiegspunkt. Das ist derselbe Weg wie beim Senderwechsel, also der am
  meisten benutzte und geprüfte.
- **Lebenszeichen:** Liefert die Quelle kurz nichts, schickt der Server jede Sekunde ein Füllpaket (gültiges TS,
  kein Inhalt). So laufen weder die Lesefrist des Geräts noch die eines Reverse Proxys ab, während der Server neu
  verbindet (5.7).

### 5.5 Die Endformen

| | Original | Kompatibel |
|---|---|---|
| Inhalt | MPEG-TS, wie empfangen (ein Programm, ohne Füllpakete) | Bild kopiert, Ton als AAC Stereo; in zwei Verpackungen aus **einer** Ton-Kodierung |
| Verpackung | – | (a) MPEG-TS mit AAC, (b) fMP4 in Segmenten |
| Entsteht durch | Kopie aus dem Ring | ein ffmpeg-Prozess **je Sender**, gespeist aus dem Ring |
| Ausgeliefert als | langer Abruf | (a) langer Abruf aus einem zweiten Ring, mit denselben Regeln wie das Original; (b) Playlist und Segmente für hls.js |
| Für | Android TV; Handys, die Bild- und Tonformat dekodieren | (a) Android-Geräte ohne passenden Tondecoder; (b) Browser |
| Lebt | solange der Sender warm ist | vom ersten Zuschauer dieser Form bis zum Ende des Nachlaufs |

Der Server entscheidet je Abruf, welche Form ein Gerät bekommt (Regel 12). Das Gerät meldet, was es dekodieren
kann (Android: wie ADR 0041; Browser: `MediaSource.isTypeSupported`). Der Server kennt die Formate eines Senders
aus dessen Programmtabellen, sobald er ihn einmal empfangen hat, und speichert sie.

Einzelheiten zu «Kompatibel» [E]:

- **Start:** ffmpeg bekommt den **ganzen** Ring ab dessen ältestem Einstiegspunkt, mit festem Eingangsformat
  (`-f mpegts`) und knapp begrenzter Analyse. Den Rückstand arbeitet es schneller als in Echtzeit ab; nach
  geschätzt 0,3 bis 0,8 s liegen die ersten Segmente vor [A]. Das ist der Zuschlag für den **ersten** Zuschauer
  dieser Form; jeder weitere startet ohne ihn.
  Nachtrag vom 16. Dezember 2026: Steht der Ring an seiner Obergrenze von 32 MB, beginnt der Eingang beim
  ältesten Einstiegspunkt, den diese Grenze noch mindestens 2 s Strom lang hält (`feedMargin`, eine Einstellung
  mit Raum für den Start des Prozesses, kein Befund), sonst beim jüngsten; gegen die Zeitgrenze schützt der Halt
  aus 5.4. Grund war Marcos Test auf dev: Wandlungen endeten etwa 0,7 s nach einem kalten Start mit
  «Could not open encoder before EOF», weil der Eingang von ffmpeg vor dem ersten Tonrahmen zu Ende ging. Die
  Ursache ist nicht bestätigt; geschlossen sind drei Wege dahin: der älteste Einstiegspunkt eines vollen Rings,
  der beim Start abgeschnitten wird, ein Anbieter, der beim Start schneller als in Echtzeit schickt, und eine
  neue Generation, die als Absturz zählte. Die knappe Analyse ist nicht der Grund: Ein Sender, dessen Ton erst
  nach der Analyse kommt, wird gewandelt (`TestLiveCompatLateSound`).
- **Segmente (b):** je Bildgruppe eines, jedes beginnt mit einem Einstiegspunkt. Der Server hält den Kopf
  (`init`) des laufenden Prozesses und ein Fenster der letzten sechs Segmente im Arbeitsspeicher und führt die
  Playlist. Das Fenster ist ein Startpuffer wie der Ring, kein Zeitversatz: Es ist für alle gleich und reicht
  wenige Sekunden zurück.
- **Nachbarn:** Schaut ein Zuschauer die Form «Kompatibel» und sind seine Nachbarsender warm (7.2), startet die
  Wandlung auch für diese, innerhalb der Grenze gleichzeitiger Wandlungen. So ist Blättern im Browser auf
  Multicast-Quellen nicht bei jedem Schritt ein Prozessstart.
- **Neue Generation** (5.7): Der Prozess startet neu; im Segmentfenster steht eine Nahtmarke
  (`EXT-X-DISCONTINUITY`). Das zählt nicht als Absturz, auch dann nicht, wenn der Prozess noch kein Segment
  geschrieben hat oder mit einem Fehler endet, weil sein Eingang früh abbricht (Nachtrag vom 16. Dezember 2026;
  vorher zählte das als Absturz). Das Protokoll nennt den Neustart mit seinem Grund («live conversion
  restarted»: neue Verbindung, andere Ströme, Zeitsprung), ein vom Server beendeter Abruf steht auf Stufe Debug
  («live fetch ended by the server»).
- **Absturz:** Abrufe dieser Form enden; neu gestartet wird höchstens dreimal in einer Minute, danach meldet der
  Sender «Wandlung gestört».
- Die Wandlungen haben eine eigene Grenze (Vorgabe 4 gleichzeitig) und laufen mit niedriger Priorität. Sie
  belegen keine Transcoding-Plätze der Bibliothek und verdrängen dort nichts; ist die Grenze erreicht, bekommt der
  Zuschauer eine klare Meldung.

Eine weitere Form mit neu kodiertem Bild (für Browser bei MPEG-2, Zeilensprung und HEVC ohne Decoder) ist [O] 21.3;
gebaut als Paket 9, siehe 20.2.

### 5.6 Empfangsplätze

- Empfangsplätze gehören einem **Zugang**, nicht einer Quelle: Quellen mit demselben Anbieter-Host und Benutzer
  teilen einen Zähler von selbst, andere kann der Administrator zusammenlegen («teilt Plätze mit …»). Sonst sähe
  der Anbieter zwei Verbindungen, wo SlouchCat je Quelle eine zählt.
- Zahl der Plätze: Xtream der gemeldete Wert `max_connections`; der Administrator kann ihn senken, nicht erhöhen.
  Andere HTTP- und HLS-Quellen: Eingabe des Administrators, Vorgabe 1. Multicast: Vorgabe 8, einstellbar; die
  Grenze setzen dort Bandbreite und Arbeitsspeicher, kein Anbieter und auch nicht der Kern (dessen Grenze für
  Mitgliedschaften zählt je Socket [D Q33], und jede Gruppe hat ihren eigenen).
- Ein Platz ist belegt, **bevor** der Server die Verbindung öffnet, und frei, wenn sie geschlossen ist. Das gilt
  für jeden Abruf einer Strom-Adresse: Zuschauer, Bereithalten, «Sender prüfen» und die Prüfung beim Hinzufügen.
  Ist kein Platz frei, wartet eine Prüfung («Prüfen, sobald ein Platz frei ist»).
- **Sperrzeit nach dem Schliessen:** Vorgabe 0. Weist ein Anbieter eine Verbindung wegen des Limits ab, obwohl der
  Server einen Platz frei sah, bekommt der Zugang eine Sperrzeit (1 s, bei jeder weiteren Abweisung verdoppelt,
  höchstens 30 s). Sie bleibt gespeichert, steht in der Verwaltung und ist dort änderbar. So kostet die Vorsicht
  nur dort Zeit, wo ein Anbieter sie verlangt [E].
- Bei Zugängen mit Limit läuft **ein** Verbindungsaufbau zugleich; Multicast-Beitritte laufen nebeneinander.
  Zwischen verschiedenen Geräten gilt die Reihenfolge der Ankunft. «Der jüngste Wunsch gewinnt» gilt nur innerhalb
  **eines** Players (6.4).
- Kein freier Platz für einen Zuschauer: Es weicht ein Sender ohne Zuschauer (Abschnitt 7). Haben alle Zuschauer,
  bekommt der neue die Antwort «Alle Empfangsplätze belegt» mit den Sendern, die gerade laufen und ohne neuen
  Platz schaubar sind (nur Sender, keine Personen). Niemand wird verdrängt [E].
- Nach einem Neustart des Servers öffnen bereitgehaltene Sender von Zugängen mit Limit erst nach 60 s und einzeln:
  Hart getrennte Verbindungen zählt ein Anbieter eine Weile weiter [A].
- Was der Server nicht sieht: Verbindungen anderer Programme mit demselben Zugang. Meldet Xtream `active_cons`,
  zeigt die Übersicht den Wert als Hinweis.

### 5.7 Störungen

| Fall | Server | Gerät |
|---|---|---|
| Quelle liefert kurz nichts oder bricht ab | verbindet neu mit den Wartezeiten 0 / 0,5 / 1 / 2 / 5 / 10 s vor dem jeweils nächsten Versuch (der letzte liegt 18,5 s nach dem Abbruch) und schickt solange Lebenszeichen (5.4); danach Sender «gestört» und die Abrufe enden. Nächster Versuch auf Wunsch eines Zuschauers; für bereitgehaltene Sender ruhig alle 60 s | Standbild, nach 1 s Hinweis; ruft **nicht** neu ab, solange Lebenszeichen kommen |
| Anmeldung abgelehnt, Zugang abgelaufen | **kein** neuer Versuch, auch nicht für bereitgehaltene Sender; Quelle «Anmeldung fehlgeschlagen» | Meldung |
| Anbieter meldet Limit, obwohl der Server einen Platz frei sieht | Sperrzeit setzen (5.6), ein zweiter Versuch danach, dann Fehler | Meldung «Empfangsplätze belegt» |
| Die Menge der Elementarströme ändert sich (andere PID oder anderes Format); die Stromzeit springt: Zwischen zwei Zeitmarken läuft sie mehr als 2 s weiter als die Wanduhr, oder sie geht selbst um mehr als 1 s zurück (ein blosser Stau im Netz ist kein Sprung); die Quelle wurde neu verbunden | **neue Generation**: Alle Abrufe enden sauber, der Ring beginnt beim nächsten Einstiegspunkt neu | ruft sofort neu ab; das Bild kommt mit dem nächsten Einstiegspunkt, also kurz kalt |
| Nur die Fassung der Programmtabelle ändert sich (Sprachkennung, Untertitel) | nichts | nichts |
| Überlauf der Zeitstempel (alle rund 26,5 Stunden) | nichts; kein Sprung im Sinn der Regel | Media3 behandelt ihn selbst [D Q14] |
| Paketverlust bei Multicast | reicht durch, zählt die Lücken für die Verwaltung | Decoder überbrückt |
| Zuschauer zu langsam, WLAN bricht, Wechsel WLAN ↔ Mobilfunk | beendet den Abruf (5.4) | ruft neu ab: sofort, nach 0,5 s, 1 s, 2 s, dann alle 5 s; nach 60 s Meldung mit «Nochmals» |
| Server startet neu | Bereitgehaltene Sender werden wieder warm (5.6) | ruft neu ab |

Es gibt genau **einen** Erholungsweg: Abruf endet, Gerät ruft neu ab. Der Server führt keinen Zustand je
Zuschauer über einen Abruf hinaus. Einzige Ausnahme ist seit dem 15. Dezember 2026 eine Pause (Abschnitt 12):
Sie gehört dem Player, nicht dem Abruf, und ein neuer Abruf desselben Players setzt sie fort. Eine neue
Generation beendet dabei nur den Abzweig der Pause; was gespeichert ist, spielt weiter (12.3). Zeitstempel schreibt er nie um. Die Verwaltung zählt je Sender die Generationen
je Stunde und meldet ab einer Schwelle «unruhige Quelle».

Die Fristen sind aufeinander abgestimmt [E]: Lebenszeichen jede Sekunde; Lesefrist der Geräte 15 s; Schreibfrist
des Servers 8 s; ein Reverse Proxy darf 60 s Stille erlauben (Vorgabe von nginx [D Q19]) und sieht nie mehr als 1 s. Caddy gibt
Antworten ohne bekannte Länge sofort weiter [D Q32].

### 5.8 Schnittstellen

**Nachtrag vom 16. Dezember 2026 (Paket 14, 20.3.6):** Der Vertrag bleibt 1.59.0 und ist unveröffentlicht; darum wird hier ersetzt statt ergänzt. `listLiveAdminChannels` weicht `searchLiveAdminChannels`, `disabledGroups` entfällt, die Senderliste der Quelle und Sammeländerungen für Gruppen kommen dazu. Operationen mit `x-clients` bleiben unverändert.

Vertrag `api/openapi.yaml`, alles additiv (Verträglichkeitsregel). JSON über den generierten Server, die Ströme
als `http.Handler` (Regel 6).

| Operation | Pfad | `x-visibility` | `x-clients` |
|---|---|---|---|
| Senderliste: Gruppen (seit Paket 12 nur sichtbare, je mit ihren Sendern in der Reihenfolge des Betreibers, `channelIds`), Nummern, Jetzt/Danach, Favorit, Hinweis «knappe Quelle» | `GET /live/channels` | scoped | app, tv |
| Programmführer für ein Zeitfenster | `GET /live/guide` | scoped | app, tv |
| Favorit setzen, lösen | `PUT`, `DELETE /live/favorites/{channelId}` | scoped | app, tv |
| Strom als langer Abruf (Original oder Kompatibel-TS). Parameter: Fähigkeiten des Geräts, bis zu zwei Nachbarsender; Kopf `X-Slouchcat-Player` (Zufallswert je Player) | `GET /live/channels/{channelId}/stream` | scoped | app, tv |
| Strom in Segmenten für den Browser: Playlist, Kopf, Segment | `GET /live/channels/{channelId}/hls/…` | scoped | keine (nur Web-App) |
| Senderlogo aus dem Zwischenspeicher des Servers | `GET /live/channels/{channelId}/logo` | scoped | app, tv |
| Pause, Fortsetzen, «Live» des Players (seit Paket 11, Abschnitt 12); Kopf `X-Slouchcat-Player` | `POST /live/channels/{channelId}/pause` (`setLivePause`) | scoped | app, tv |
| Eingabe prüfen, ohne zu speichern | `POST /admin/live/sources/probe` | admin | – |
| Quellen: anlegen, ändern, entfernen, abgleichen | `/admin/live/sources…` | admin | – |
| Freigaben: Vorschläge, bestätigen, ablehnen, entziehen | `/admin/live/grants…` | admin | – |
| Sender: Liste, ändern (auch mehrere), prüfen | `/admin/live/channels…` | admin | – |
| Gruppen (Pakete 10 und 12): Liste, anlegen, umbenennen und ausblenden (`updateLiveGroup`), ordnen, löschen; Sender einer Gruppe in ihrer Reihenfolge (`listLiveGroupChannels`) und platzieren: ordnen, aufnehmen, verschieben (`placeLiveGroupChannels`) | `/admin/live/groups…` | admin | – |
| Programmdaten: Zuordnungen, Vorschläge | `/admin/live/epg…` | admin | – |
| Zustand: Empfänge, Zuschauer, Plätze, Probleme; einen Zuschauer beenden | `/admin/live/status…` | admin | – |
| Recht | Felder `liveTv` in den vorhandenen Operationen für Konten, Profile und Einladungen | wie heute | wie heute |

Geprüft wird in fester Reihenfolge: Sitzung, Profil, Recht von Konto und Profil, Sender sichtbar und
eingeschaltet, «nur im Heimnetz». Scheitert eines davon, ist die Antwort **404**. Erst danach kommen 409
`live_slots_busy`, 403 `watch_limit_reached` und 409 `stream_limit_reached` (wie heute), 415
`live_not_playable`, 503 `live_no_signal`, 429 bei zu vielen Abrufen. So verrät kein Fehler, dass es einen Sender
gibt. Kopfzeilen: `Cache-Control: no-store`, `X-Accel-Buffering: no`, `X-Content-Type-Options: nosniff`.

Der Browser hat keinen langen Abruf. Als Zuschauer gilt dort, wer in den letzten drei Zieldauern die Playlist
geholt hat (gleicher Kopf `X-Slouchcat-Player`); das ist der einzige Zustand, den der Server über eine Anfrage
hinaus führt, und er verfällt von selbst. Ausnahme seit Paket 11: Während einer Pause ruht diese Regel, und die
Pause hat ihre eigene (Lebenszeichen, 90 s; Abschnitt 12).

### 5.9 Daten

**Nachtrag vom 16. Dezember 2026 (Paket 14, 20.3.2 und 20.3.3):** Migration 00108 bringt `live_source_entries` und `live_source_groups` als Senderliste neben dem Angebot, `live_channels.entry_id`, `live_groups.origin_source_id` statt `source_title`, `live_sources.list_version` und `sync_report`; `disabled_groups` entfällt. Eingefrorener Stand `testdata/db/fernsehen-13.sql`.

Acht Tabellen und drei Spalten. Migrationen nach Vorlage (Regel 5).

| Tabelle | Inhalt |
|---|---|
| `live_sources` | Art (Liste, Xtream, einzelner Strom, Programmdatei), Name, Adresse und Zugang **verschlüsselt**, Kennung gegenüber dem Anbieter (User-Agent), Zugang (für geteilte Empfangsplätze), Empfangsplätze, Sperrzeit, «nur im Heimnetz», Stand des letzten Abgleichs, Zustand des Xtream-Zugangs |
| `live_channels` | Quelle, stabiler Schlüssel, Name aus der Quelle und eigener Name, Nummer, Gruppe, Logo, Strom-Adresse **verschlüsselt**, ein/aus, bereithalten, Programmdaten-Zuordnung mit Art (Kennung, Name, von Hand, keine), gelernte Formate, «fehlt seit» |
| `live_grants` | Bestätigte oder abgelehnte Netzwerkfreigaben **einer** Quelle: Art, Adresse (als IP), Port, bei HTTP Schema und Pfad, Schnittstelle, wer, wann |
| `live_epg_channels` | Kanäle einer Programmquelle: Kennung, Anzeigenamen, für Vorschläge |
| `live_programmes` | Sendungen: Kanal, Beginn und Ende in UTC, Titel, Untertitel, Beschreibung |
| `live_favorites` | Profil, Sender |
| `live_groups` | Sendergruppen des Betreibers (Paket 10, Migration 00106): Name, Reihenfolge, Quellgruppe; seit Paket 12 (Migration 00107) `hidden` (Schalter «Ausgeblendet») |
| `live_channel_groups` | Zuordnung Sender zu Gruppe (n:m, Paket 10); seit Paket 12 `position`, der Platz des Senders in der Gruppe (nur steigend, Lücken erlaubt, bei Gleichstand Nummer, dann Kennung), Index `(group_id, position)` |
| Spalten `accounts.live_tv`, `profiles.live_tv`, `invitations.live_tv` | Recht je Konto, Schalter je Profil, Vorgabe einer Einladung (Abschnitt 14). Ohne Trigger an der Altersgrenze |

Nicht gespeichert, nur im Arbeitsspeicher: wer schaut, welche Sender warm sind, Jetzt/Danach als Nachschlagetabelle.
Für Aufnahmen, Timeshift oder Catch-up gibt es keine Spalte und keine Tabelle (Aufnahmen bekommen ihre eigenen
Tabellen mit Konzept 32, Abschnitt 12, nicht hier). Der Pause-Speicher (Abschnitt 12)
liegt nur in Dateien im Ordner `SLOUCHCAT_LIVE_PAUSE_DIR`, nicht in der Datenbank; Höchstdauer und Budget sind
zwei Einstellungen `live.*` ohne Migration.

### 5.10 Aufträge im Hintergrund

**Nachtrag vom 16. Dezember 2026 (Paket 14, 20.3.4 und 20.3.5):** Logos und Programmdaten gibt es nur für Sender im Angebot. Nach «Übernehmen» und nach einem Abgleich, der Sender ins Angebot brachte, stellt der Server das Laden der Programmquellen und den Logo-Job an. Der Abgleich schreibt ein Ergebnis, das bis «Schliessen» bleibt.

Zwei Jobarten im vorhandenen Paket `jobs`, mit einstellbarem Zeitplan (Konzept 09): **Quellen abgleichen**
(Vorgabe täglich) und **Programmdaten laden** (Vorgabe alle 12 Stunden). Bereithalten ist kein Job, sondern
Laufzeitzustand des Dienstes. Fehlertexte dieser Jobs gehen durch den Wäscher aus K31-S-01, bevor sie gespeichert
werden.

### 5.11 Testbetrieb (Regel 13)

**Am 14. Dezember 2026 aufgehoben** (Marcos Entscheid, `docs/planning/04-entscheidungen.md`; Nachtrag in ADR 0057).
Die frühere Sonderregel (nichts ohne Zuschauer, Empfänge nur bis `SLOUCHCAT_SANDBOX_LIVE_SLOTS`, Xtream nur auf
Knopfdruck) gilt nicht mehr. Jetzt gilt: Fernsehen läuft im Testbetrieb genau wie produktiv. Bereithalten,
Nachlauf, Nachbarn und die Prüfung nach einer Multicast-Freigabe laufen für alle Quellen; die Zahl der Empfänge
begrenzen nur die Plätze je Quelle; Xtream (`player_api.php`, `xmltv.php`) läuft auch nach Zeitplan. Regel 13
gilt nach ihrem Wortlaut: Empfänge, Listen, Programmdaten und Xtream-Aufrufe sind GET und «lesen nur». Die
Stellenart `live` in `sandboxguard` bleibt, damit jeder neue Abruf beurteilt wird, trägt aber keine Sperre.
Test und dev sind Kopien von produktiv mit denselben Zugangsdaten: Ein Empfang dort belegt beim Anbieter einen
Platz des Haushalts.

### 5.12 Was sich an den Regeln ändert, wenn gebaut wird

Mit der Freigabe (geschehen am 10. Dezember 2026): Regel 11 nennt Live-TV als Ausnahme mit Verweis auf dieses
Konzept und zählt die wichtigsten Nicht-Ziele aus 1.2 auf; Spec und Plan tragen den Verweis. Mit dem Paket, das es
umsetzt, zusammen mit Code und Test: Regel 10 bekommt die neuen Schlüsselnamen (K31-S-01), Regel 3 nennt die zwei
neuen ffmpeg-Aufrufe in `transcode`, Regel 13 und ADR 0057 bekommen den Nachtrag aus 5.11 (seit dem
14. Dezember 2026: Fernsehen wie produktiv), und
`docs/INSTALLATION.md` beschreibt die Zusatzdatei für Multicast und die Hinweise für Reverse Proxys.

## 6. Schnellstmögliche Senderwechsel

### 6.1 Der warme Wechsel, Schritt für Schritt

Heimnetz. Alle Werte [A]: geschätzt aus Dokumentation und Rechnung, nicht gemessen. Die unabhängige Prüfung hat
die erste Fassung dieser Tabelle als zu günstig beurteilt; die Spannen sind seither breiter.

| # | Schritt | Android TV (Original) | Handy | Browser (Segmente) | Wer bestimmt |
|---|---|---|---|---|---|
| 1 | Taste, alter Abruf endet, neues Medium | 5–30 ms | 5–30 ms | 5–20 ms | App |
| 2 | Anfragen beim Server | 1–10 ms (eine) | 1–10 ms (eine) | 5–30 ms (Playlist, Kopf, erstes Segment) | Netz |
| 3 | Recht prüfen, Startpunkt wählen (alles im Speicher) | < 1 ms | < 1 ms | < 1 ms | Server |
| 4 | Daten für das erste Bild und den Startpuffer beim Gerät (rund 0,5 MB) | am Kabel 2–20 ms, im WLAN 20–80 ms | 20–80 ms | 10–80 ms | Netz, Server (Stoss) |
| 5 | Lesen, an den Decoder geben | < 10 ms | < 10 ms | 20–100 ms | Gerät, App, Bibliothek |
| 6 | Decoder bereit | 0–10 ms, wenn er bleibt; sonst 50–250 ms | 50–250 ms | 30–150 ms | Gerät |
| 7 | Erstes Bild auf dem Schirm | 10–50 ms | 10–50 ms | 16–50 ms | Gerät |
| | **Summe bis zum ersten Bild** | **etwa 80–400 ms** | **etwa 100–450 ms** | **etwa 150–450 ms**, wenn die Wandlung für den Sender läuft; sonst **0,5–1,2 s** | |
| 8 | Ton im Gleichlauf | 20–100 ms nach dem Bild | ebenso | ebenso | Gerät |

Die Summe ist keine blosse Addition: Rechnerisch ergäben die besten Werte aller Zeilen rund 20 ms (Fernseher)
und rund 90 ms (Handy, Browser). Das untere Ende ist vorsichtiger angesetzt, weil nie alle Schritte zugleich am
besten laufen; das obere Ende ist die Addition, gerundet.

Lesehilfe: Das untere Ende für den Fernseher gilt nur, wenn der Decoder über den Wechsel hinweg bleibt und das
Gerät am Kabel hängt. Im Browser entscheidet, ob die Form «Kompatibel» für den Zielsender schon läuft: beim Blättern
auf Multicast-Quellen ja (5.5), bei einem Sprung auf einen beliebigen Sender nein.

Ausser Haus kommen Laufzeit und Bandbreite der Strecke dazu. Ohne HTTP/2 bis zum Gerät kostet jeder Wechsel einen
neuen Verbindungsaufbau, mit TLS zwei bis drei Umläufe mehr [A].

### 6.2 Zuschläge im kalten Fall

- Multicast: Beitritt (kurz, hängt am Hausnetz [A]), dann Warten auf die Programmtabellen und den Einstiegspunkt:
  im Mittel eine halbe GOP, schlimmstenfalls eine ganze. Bei GOP 1 s zusammen im Mittel 0,8 bis 1,5 s [A].
- HTTP und Xtream: Verbindung, TLS, Anmeldung und Weiterleitungen des Anbieters 0,1 bis 0,8 s, dann der
  Einstiegspunkt. Zusammen 0,8 bis 2,5 s [A], plus eine Sperrzeit, falls der Anbieter eine verlangt (5.6). Hier
  bestimmt der Anbieter.
- HLS-Quelle: Playlist und die ersten Segmente, 0,3 bis 1,5 s; dafür beginnt ein Segment mit einem Einstiegspunkt [A].
- Browser: zusätzlich der Start der Wandlung und ein fertiges Segment (eine GOP).
- Sender mit langer GOP (HEVC bis 5 s [D Q2]) starten kalt entsprechend langsamer. Das kann nur Bereithalten heilen.

### 6.3 Wartezeiten, die SlouchCat selbst verursachen könnte und vermeidet

| Mögliche Wartezeit | Vermieden durch |
|---|---|
| Anfrage «Wiedergabe starten», dann zweite Anfrage für den Strom | Android: ein einziger Abruf; kein Token, keine Sitzung |
| Datenbankzugriff beim Wechsel | Rechte, Senderliste und Plätze liegen im Speicher |
| Anfrage beim Anbieter (Anmeldung, Programmdaten) je Wechsel | Xtream-Adressen baut der Server selbst; Programmdaten liegen vor |
| Prozessstart je Wechsel | Original braucht keinen Prozess; die Wandlung ist ein Prozess je Sender, bleibt im Nachlauf und läuft für warme Nachbarn mit |
| Warten auf den nächsten Einstiegspunkt | Ring mit den letzten Einstiegspunkten |
| Warten auf Programmtabellen | werden vorangestellt |
| Startpuffer in Echtzeit füllen | Stoss aus dem Ring ab einem etwas älteren Einstiegspunkt |
| Formaterkennung im Player | das Gerät bekommt den Typ gesagt und probiert nicht |
| Neuer Player, neue Oberfläche, neuer Decoder | eine Player-Instanz, dieselbe Bildfläche, Decoder bleibt, wo das Gerät es erlaubt (11.2) |
| Vorsorgliche Pause vor einer neuen Anbieterverbindung | Sperrzeit nur, wenn ein Anbieter sie verlangt hat (5.6) |
| Warten nach dem Tastendruck, ob noch einer kommt | geladen wird sofort (6.4); Ausnahmen nur, wo ein Abruf den Anbieter kostet |
| Animation, Bestätigung, Dialog | gibt es nicht (Abschnitt 11) |
| Altes Bild bleibt stehen und täuscht Tempo vor | altes Bild endet sofort; gemessen wird bis zum neuen Bild |

### 6.4 Schnelles Durchzappen

1. Jeder Tastendruck zeigt **sofort** Name, Nummer und laufende Sendung des Zielsenders aus den Daten, die das
   Gerät schon hat. Das alte Bild und der alte Ton enden sofort.
2. Jeder Tastendruck **lädt sofort** und bricht den vorigen Abruf ab. Ein abgebrochener Abruf auf einen warmen
   Sender kostet den Server einen Lesezeiger, sonst nichts.
3. Zwei Ausnahmen, beide nur zum Schutz: Eine **gehaltene** Taste (Wiederholungen des Systems) lädt erst beim
   Loslassen. Sender von Zugängen mit höchstens zwei Empfangsplätzen lädt das Gerät erst, wenn 0,4 s keine Taste
   mehr kam; dort kostet jeder verworfene Versuch eine Verbindung beim Anbieter.
4. Im Server zählt je Player (Kopf `X-Slouchcat-Player`) nur der jüngste Abruf; ein neuer beendet den alten. Zwei
   Fenster derselben Sitzung stören sich so nicht. Ein Verbindungsaufbau zum Anbieter, den niemand mehr will, wird
   abgebrochen und zählt als geschlossen (K31-F-13). Mehr als 20 Abrufe in 10 s von einem Player beantwortet der
   Server mit 429.

### 6.5 Wechsel zwischen Formaten und Quellen

Ist der Zielsender warm, spielt die Quellenart keine Rolle: Multicast, Xtream und HLS sehen für das Gerät gleich
aus. Wechselt das Bildformat (H.264 zu HEVC oder MPEG-2), startet der Decoder neu: plus 50 bis 250 ms [A]. Die
Form «Kompatibel» hat immer denselben Ton (AAC).

## 7. Vorladen und Warmhalten

### 7.1 Die Möglichkeiten im Vergleich

| Möglichkeit (Auftrag, Abschnitt 9) | Befund | Urteil |
|---|---|---|
| Erst bei Bedarf öffnen | Jeder Wechsel kalt | nur der Rückfall |
| Häufig genutzte Sender dauernd empfangen | Bräuchte Statistik und Vorhersage | nein; der Administrator weiss es selbst |
| **Ausgewählte Sender dauernd empfangen** | Einfach, vorhersagbar, kostet je Sender Bitrate und etwa 8 MB | **ja**: «Bereithalten» |
| Alle Sender dauernd empfangen | 242 Sender einer TV7-Liste zu je 8 Mbit/s wären rund 2 Gbit/s; bei Xtream durch das Limit unmöglich | nein |
| **Sender vor und nach dem aktuellen** | Macht Blättern warm; kostet zwei Empfänge je Zuschauer | **ja, nur Multicast** (kostet dort keine Anbieterverbindung) |
| **Zuletzt genutzte warmhalten** | Macht Zurückschalten warm; kostet nichts Neues | **ja**: Nachlauf |
| Nach Senderliste vorladen | Entspricht «Nachbarn» | abgedeckt |
| Nach Favoriten vorladen | Favoriten gehören Profilen, Bereithalten gilt für den Haushalt | nein; der Administrator hält bereit, was der Haushalt schaut |
| Vorladen im Server | Kostet das Gerät keine Daten, auch im Mobilfunk | **ja**, einziger Ort |
| Vorladen im Gerät | Mehrere Ströme zum Gerät, mehrere Decoder; im Mobilfunk untragbar | nein [M] |

Antwort auf Marcos Frage: Ja, es ist sinnvoll, ausgewählte Sender dauernd zu empfangen, auch wenn niemand schaut.
Bei Multicast kostet es nur Bandbreite im Heimnetz. Bei Xtream und anderen Anbietern mit Limit nur, wenn mehr
Plätze da sind, als Zuschauer gleichzeitig schauen.

### 7.2 Die Regel

Warm ist ein Sender, wenn eines zutrifft. Die Reihenfolge ist der Vorrang.

1. **Geschaut:** mindestens ein Zuschauer. Weicht nie.
2. **Bereitgehalten:** Schalter des Administrators je Sender (Vorgabe: keiner).
3. **Nachlauf:** eine Weile, nachdem der letzte Zuschauer gegangen ist. Vorgabe 60 s, einstellbar von 0 bis 300 s.
   Der Wert ist eine Wahl, kein Befund: lang genug für «kurz umschalten und zurück», kurz genug, dass ein
   verlassener Sender nicht lange Bandbreite und einen Platz bindet [E].
4. **Nachbarn** (nur Multicast-Quellen): der vorherige und der nächste Sender in der Liste, die der Zuschauer
   gerade benutzt, **sofort** mit seinem Abruf, der in Blätterrichtung zuerst; gehalten bis zum Ende des Nachlaufs
   nach dem Weiterschalten. Das Gerät nennt die zwei Sender im Abruf; es bekommt sie nicht geschickt. Der Server
   nimmt sie nur an, wenn sie eingeschaltet sind, zur selben Multicast-Quelle gehören und in der Liste neben dem
   Sender stehen. Seit Paket 12 heisst «eingeschaltet» wirksam an (9.3), und «neben» gilt in der Liste der Quelle
   oder in einer sichtbaren Gruppe des Senders nach deren Reihenfolge. Der Browser nennt keine Nachbarn; für ihn
   nimmt der Server weiter die Nachbarn in der Liste der Quelle (20.2, Paket 4).

Nachbarn gibt es bei Zugängen mit Limit nicht, auch wenn Plätze frei wären: Jeder Nachbar wäre dort eine
zusätzliche Verbindung beim Anbieter, die beim Blättern im Sekundentakt auf- und abgebaut würde [E].

Grenzen: die Empfangsplätze des Zugangs (5.6) und eine Gesamtzahl warmer Sender ohne Zuschauer (Vorgabe 8,
einstellbar). Braucht ein Zuschauer einen Platz, weichen zuerst Nachbarn, dann Nachlauf, dann Bereitgehaltene,
jeweils der älteste. Bereithalten lässt sich je Zugang nur für «Plätze minus 1» Sender einschalten, sonst könnte
niemand mehr auf einen anderen Sender wechseln.

### 7.3 Zugänge mit einem einzigen Platz

Nichts wird bereitgehalten, es gibt keinen Nachlauf und keine Nachbarn. Wechselt der eine Zuschauer, schliesst der
Server die alte Verbindung und öffnet die neue (nach der Sperrzeit, falls der Anbieter eine verlangt hat). Jeder
Wechsel ist kalt; das kann SlouchCat nicht ändern, ohne das Limit zu überschreiten [M]. Will ein zweites Profil
einen anderen Sender, steht dort «Alle Empfangsplätze belegt» mit dem laufenden Sender zum Mitschauen. Denselben
Sender können beliebig viele schauen (K31-F-12).

### 7.4 Kosten

Je warmem Sender: seine Bitrate am Anschluss, etwa 8 MB Arbeitsspeicher, kaum Rechenzeit (Abschnitt 16). Die Form
«Kompatibel» wird nie bereitgehalten; sie läuft nur für geschaute Sender, im Nachlauf und für warme Nachbarn eines
Zuschauers dieser Form (5.5). Ein ffmpeg-Prozess je bereitgehaltenem Sender wäre dauernde Last für einen seltenen
Gewinn.

## 8. Multicast und Netzwerkfreigaben

### 8.1 Zwei getrennte Dinge

**Empfang:** Der Server muss die Multicast-Gruppe erreichen. Das hängt am Netz des Hauses (Router mit IGMP-Proxy,
Schalter, VLAN) und daran, wie der Container am Netz hängt. **Weiterleitung:** Das Gerät bekommt denselben
HTTP-Abruf wie bei jeder anderen Quelle, mit Anmeldung und, über den Reverse Proxy der Installation,
verschlüsselt. Ein Fernseher in einem anderen VLAN, ein Handy im Mobilfunk und ein Browser bei einem anderen
Anbieter unterscheiden sich für den Server nicht [M 10].

### 8.2 Empfang im Container

Ein Container im Bridge-Netz von Docker empfängt kein Multicast von aussen [D Q15]. Vier Wege:

| | Server ins Host-Netz | macvlan | **Begleiter im Host-Netz** | Fremdes Hilfsprogramm (udpxy, msd_lite) |
|---|---|---|---|---|
| Einrichtung | eine Zeile; aber Caddy und der Updater erreichen den Server heute über seinen Docker-Namen und müssten mit umgestellt werden | Elternschnittstelle, Subnetz und Adresse von Hand; Host und Container erreichen sich nicht [D Q15] | eine Zusatzdatei `compose.multicast.yaml` | eigener Dienst mit eigener Einrichtung |
| Was im Host-Netz läuft | der ganze Server | nichts | ein kleiner Prozess, der nur Multicast-Gruppen beitritt | ein fremder Dienst mit offenem HTTP-Port im Heimnetz |
| Installation ohne Multicast | ändert sich | ändert sich | bleibt, wie sie ist | bleibt |
| Rechte | keine besonderen | keine besonderen | keine besonderen: nicht root, nicht privilegiert, keine Capabilities | je nach Programm |

**Empfehlung: der Begleiter** [E], [O] 21.1. Er ist dasselbe Image mit dem Unterbefehl `slouchcat multicast`,
läuft als derselbe Benutzer und legt einen Unix-Socket in einen Ordner, den auch der Server einhängt (Vorbild:
der Updater-Begleiter, ADR 0024). Er arbeitet so [E, aus der Prüfung]:

- Der Server bittet über den Unix-Socket um eine Gruppe. Der Begleiter öffnet im Netz des Hosts einen UDP-Socket,
  tritt der Gruppe bei und **reicht den offenen Socket an den Server weiter** (`SCM_RIGHTS` [D Q31]). Ein Socket
  bleibt in dem Netz, in dem er entstand; der Server liest danach selbst. Durch den Begleiter fliesst kein einziges
  Paket, er führt keinen Zustand, und sein Neustart stört keinen laufenden Sender.
- Der Begleiter prüft **selbst**, unabhängig vom Server (K31-S-08): nur Multicast-Adressen, nie die
  Steuerbereiche des Heimnetzes (224.0.0.0/24, 239.255.255.250, ff02::/16), nur Ports ab 1024, nur Schnittstellen
  aus seiner eigenen Liste, höchstens 60 Beitritte je Minute. Er öffnet keinen Netzwerk-Port, sendet nie Daten und
  kennt keine Zugangsdaten und keine Konfiguration des Servers.
- Die Zusatzdatei hängt nur den Ordner des Sockets ein, gibt dem Begleiter keine Schlüssel aus der Umgebung des
  Servers, macht sein Dateisystem nur lesbar und nimmt ihm alle Capabilities.

Wer schon ein Gerät hat, das Multicast in HTTP wandelt (udpxy, msd_lite, ein Router mit dieser Funktion), braucht
den Begleiter nicht: Diese Adressen sind für SlouchCat gewöhnliche HTTP-Quellen.

### 8.3 Beitritt

- Go `x/net/ipv4`: `JoinGroup` oder, mit Quelladresse, `JoinSourceSpecificGroup`, immer auf einer benannten
  Schnittstelle [D Q17]. Der Kern spricht je nach Netz IGMPv2 oder IGMPv3; SlouchCat erzwingt nichts.
- Je Gruppe ein eigener Socket, gebunden an Gruppe und Port, mit `IP_MULTICAST_ALL` aus, damit kein Sender Pakete
  einer anderen Gruppe auf demselben Port bekommt [D Q16].
- RTP: Kopf von 12 Byte plus Erweiterungen entfernen; Nutzlast ist MPEG-TS (Typ 33 [D Q25]).
- Schnittstelle: Vorgabe ist die mit der Standardroute. Hat der Host mehrere (zweiter Anschluss, VLAN), probiert
  die Prüfung beim Hinzufügen jede erlaubte Schnittstelle kurz aus und schlägt die vor, auf der Daten ankommen. Die
  Wahl steht in der Freigabe.
- Der Server liest jeden Socket in einem eigenen Leser mit festem Empfangspuffer. Kommt er nicht nach, verwirft der
  Kern Pakete; der Server zählt die Lücken (5.7). Nichts staut sich.

### 8.4 Freigaben

`netguard` weist Verbindungen zu lokalen Adressen ab: privat, Loopback, Link-local, Multicast. Eine Ausnahme kennt
es heute nur für Podcasts, deren Feed der Administrator selbst im Heimnetz betreibt. Fernsehen ist strenger, weil
eine Senderliste vom Anbieter kommt und hunderte Adressen nennt: Es führt eine **Freigabeliste je Quelle**, und
nur der Empfang von Fernsehen fragt sie.

- Beim Prüfen einer Quelle sammelt der Server alle Ziele, die der Schutz sperren würde, und zeigt **einen
  Vorschlag je Quelle**:

  > **Diese Quelle braucht Zugriff auf dein Heimnetz**
  > Multicast: 300 Gruppen in 239.192.0.0/22, Port 5000, über Schnittstelle `eth0` (300 Sender)
  > Grund: Empfang der Sender dieser Liste. Ohne Freigabe sperrt SlouchCat Adressen im Heimnetz.
  > [Freigeben] [Ablehnen] [Details]

- Gespeichert wird **genau**, was die Quelle braucht. Multicast: jede Gruppe mit Port und Schnittstelle. Adressen
  im Heimnetz: Schema, Adresse (als IP), Port **und Pfad**; bei HLS die Playlist und der Ordner ihrer Segmente. Der
  zusammengefasste Bereich ist nur die Anzeige. Der ganze Multicast-Bereich oder ein ganzes privates Netz lässt
  sich nicht freigeben [M].
- Multicast-Gruppen und Adressen im Heimnetz stehen im Vorschlag **getrennt**, jede Art mit eigenem Knopf. Eine
  einzelne Adresse im Heimnetz kann sich so nicht unter 300 Gruppen verstecken; sie steht mit Adresse, Port und
  Pfad sichtbar da, nicht erst unter «Details».
- Ein Name wird bei der Freigabe aufgelöst; freigegeben sind die angezeigten Adressen. Löst der Name später
  anders auf, sind die betroffenen Sender aus, mit dem Grund «Adresse geändert».
- **Nie freigebbar:** der Server selbst (Loopback), Link-local samt `169.254.169.254`, unbestimmte Adressen, das
  Docker-Netz des Servers samt Updater-Begleiter. Vor dem Vergleich werden Schreibweisen vereinheitlicht
  (IPv4 in IPv6).
- Freigaben gehören **einer** Quelle. Vorhandene Freigaben derselben Quelle gelten bei jedem Abgleich weiter; neu
  vorgeschlagen wird nur, was dazukommt (auch ein neuer Pfad auf einer schon freigegebenen Adresse). Braucht eine
  zweite Quelle dieselben Multicast-Gruppen auf derselben Schnittstelle, übernimmt sie diese Freigaben von selbst
  [M: «bestehende geeignete Freigaben wiederverwenden»]: Eine Gruppe zu empfangen wirkt auf kein Gerät im Heimnetz.
  Adressen im Heimnetz übernimmt eine zweite Quelle nicht still; sie bekommt einen vorausgefüllten Vorschlag.
- «Details» zeigt die Sender je Adresse, warum SlouchCat sonst sperrt, und was die Freigabe erlaubt.
- Ohne Freigabe sind die Sender aus, mit dem Grund «Netzwerkfreigabe fehlt». Ablehnen und Entziehen sind jederzeit
  möglich; ein Entzug beendet laufende Empfänge und schliesst ruhende Verbindungen. Entfernen der Quelle entfernt
  ihre Freigaben.
- Öffentliche Adressen brauchen keine Freigabe. Eine Weiterleitung oder ein HLS-Segment, das von einer
  öffentlichen auf eine lokale Adresse zeigt, bleibt gesperrt, solange genau dieses Ziel nicht freigegeben ist.
- Zuschauer wählen Sender, nie Adressen. Fernsehen kann nicht als Proxy ins Heimnetz dienen (K31-S-03).

### 8.5 Wenn nichts ankommt

Nach «Freigeben» prüft der Server einen Sender der Quelle (über einen Empfangsplatz, 5.6). Kommt nichts, zeigt die
Verwaltung das Fehlerbild und was zu tun ist. SlouchCat ändert davon nichts selbst [M 11].

| Fehlerbild | Wahrscheinliche Ursache | Hinweis |
|---|---|---|
| Keine einzige Gruppe liefert | Begleiter fehlt, falsche Schnittstelle, Router ohne IGMP-Proxy, Firewall | Begleiter in der Verwaltung einschalten, ohne schaltbaren Updater von Hand (Konzept 33); Schnittstelle wählen; Anleitung des Anbieters für den Router |
| Einzelne Gruppen liefern nicht | Sender abgeschaltet oder Adresse geändert | Quelle abgleichen |
| Empfang endet nach einigen Minuten | IGMP-Snooping ohne Querier am Schalter oder an der Bridge des Hosts (Mitgliedschaft läuft ab) [D Q16] | Querier einschalten oder Snooping für diese Bridge ausschalten |
| Pakete kommen am Host an, nicht beim Server | `rp_filter` streng bei mehreren Schnittstellen [D Q16] | `rp_filter` für diese Schnittstelle lockern |
| Daten kommen, aber kein Bild | Strom verschlüsselt oder kein MPEG-TS | wird nicht unterstützt |

Das dritte Fehlerbild ist bei Docker in einem Container auf einem Virtualisierungs-Host mit Linux-Bridge der
Regelfall, nicht die Ausnahme [A, aus der Prüfung]. Es steht darum als Schritt in der Installationsanleitung für
Multicast, nicht nur in dieser Tabelle.

### 8.6 Anbieterbedingungen

Der Auftrag verlangt, Multicast-Sender auch ausserhalb des Quellnetzes zu schauen, «sofern die Nutzung zulässig
ist», und verbietet, Beschränkungen zu umgehen. Technisch umgeht SlouchCat nichts: Der Server empfängt im eigenen
Anschluss und reicht an angemeldete Mitglieder des Haushalts weiter. Vertraglich ist es je Anbieter verschieden.
Die Nutzungsbedingungen von Init7 TV7 (Fassung 01/2022) sprechen vom Empfang «innerhalb des Init7-Netzes in der
Schweiz» und «nur für seine eigenen privaten Zwecke» [D Q23]. Ob ein Familienmitglied unterwegs darunter fällt,
sagt der Text nicht; das ist keine Frage, die dieses Konzept beantworten kann. Darum [E], [O] 21.4: ein
Schalter je Quelle «Nur im Heimnetz», bei Multicast-Quellen als Vorgabe an, mit einem Satz zu den Bedingungen
des Anbieters. Dasselbe gilt für jeden anderen Anbieter: Ob dessen Bedingungen das Weiterreichen im Haushalt und
unterwegs erlauben, prüft der Betreiber der Installation; der Hilfetext an der Quelle sagt es.

**Was «im Heimnetz» heisst** [E]: Die Verwaltung führt eine Liste von Netzen (Vorgabe: die privaten Bereiche).
Massgeblich ist die Adresse des Geräts, wie der Server sie sieht. Steht ein Reverse Proxy davor, sieht der Server
nur dann die Adresse des Geräts, wenn der Proxy als vertrauenswürdig eingetragen ist
(`SLOUCHCAT_TRUSTED_PROXIES`). Kommt eine Anfrage erkennbar über einen Proxy, der nicht eingetragen ist, gilt das
Gerät als **ausser Haus**, und die Übersicht meldet es: Sonst gälte jeder Zugriff von aussen als «zu Hause».
Geräte, die auch zu Hause über einen fremden Proxy mit öffentlichem Namen zugreifen, gelten als ausser Haus; sie
brauchen einen lokalen Namenseintrag oder die lokale Adresse (19.2). Ohne eigene Liste gelten Loopback und die
Netze der eigenen Schnittstellen des Servers nicht als Heimnetz (Sicherheitsprüfung K31, 16. Dezember 2026): Hinter
docker-proxy, rootless Docker, Podman oder Docker Desktop sieht der Server dort das Gateway statt des Geräts. Solche
Installationen tragen ihre Heimnetze ein.

Programmdaten bietet Init7 nicht als dokumentierte XMLTV-Adresse an [D Q23]. Für TV7 trägt der Administrator
eine eigene XMLTV-Adresse ein (Abschnitt 13). Ein nicht dokumentiertes Backend fragt SlouchCat nicht ab.

## 9. M3U und IPTV-Quellen

Drei Quellenarten genügen [E]: **Liste** (M3U-Datei oder M3U-Adresse), **Xtream-Zugang** (Abschnitt 10),
**einzelner Strom**. Programmdateien sind eine vierte Art derselben Tabelle (Abschnitt 13).

### 9.1 Erkennen, was eingegeben wurde

Die Verwaltung hat ein Feld «Adresse oder Datei» und daneben den Weg «Xtream-Zugang» mit den drei Feldern Server,
Benutzer, Passwort [M 13]. Für das eine Feld gilt die Reihenfolge unten, billigste Prüfung zuerst. Jeder Abruf
hat ein Zeitlimit und eine Lesegrenze von 64 KiB, weil eine Strom-Adresse endlos liefert. Zeigt die Eingabe auf
einen Strom, geht die Prüfung über einen Empfangsplatz (5.6). Für Ziele im Heimnetz nennt die Prüfung nur eine
Fehlerklasse («nicht erreichbar», «keine Fernsehdaten», «Zeitüberschreitung»), nie den Text des Gegenübers.

1. Schema `udp://` oder `rtp://`: einzelner Multicast-Strom. `rtsp://`, `rtmp://`, `mms://`: «wird nicht unterstützt».
2. `http(s)://` mit Xtream-Merkmalen (`player_api.php`, `get.php`, `xmltv.php`, `username=` und `password=`, oder
   Pfad `/live/<benutzer>/<passwort>/<nummer>`): Der Server fragt `player_api.php`. Antwortet sie mit `user_info`
   und `server_info`, ist es ein Xtream-Zugang, und die drei Felder sind vorausgefüllt.
3. Sonst entscheiden die ersten Bytes, nie der `Content-Type` allein: gzip entpacken und neu prüfen; `#EXTM3U`
   mit `#EXT-X-STREAM-INF`, `#EXT-X-TARGETDURATION` oder `#EXT-X-MEDIA-SEQUENCE` ist ein **HLS-Strom**, ohne diese
   eine **Senderliste**; `<tv` ist eine Programmdatei; `0x47` dreimal im 188er-Raster ist MPEG-TS; `<html` oder
   `{` ist eine Fehlerseite.
4. Das Ergebnis steht in einem Satz unter dem Feld, bevor etwas gespeichert wird (K31-F-01).

### 9.2 Liste lesen

- Gelesen [D Q20]: aus `#EXTINF` Name (nach dem letzten Komma), `tvg-id`, `tvg-name`, `tvg-logo`, `group-title`,
  `tvg-chno` oder `channel-number`; aus dem Kopf `url-tvg` oder `x-tvg-url` (Adresse der Programmdaten);
  `#EXTGRP` als Gruppe; aus `#EXTVLCOPT` nur `http-user-agent` und `http-referrer`.
- Verträgt: fehlendes `#EXTM3U`, BOM, CRLF, leere Zeilen, Komma im Namen, einfache Anführungszeichen, doppelte
  `tvg-id`, mehrere Gruppen (die erste gilt).
- Nicht ausgewertet und nie aufgerufen: Catch-up-Attribute, `#KODIPROP`, Lizenz-Adressen. Ein Eintrag mit
  DRM-Angaben wird als «nicht abspielbar» markiert und ist aus.
- Ein Eintrag darf auf eine `.m3u8` zeigen: Dann ist dieser Sender eine HLS-Quelle; die Liste bleibt eine Liste.
- Grenzen gegen Missbrauch: höchstens 50 MB nach dem Entpacken, höchstens 50 000 Einträge, Zeilen und Namen
  gekürzt, Steuerzeichen entfernt (K31-S-05).

### 9.3 Abgleichen, ohne etwas zu verlieren

**Nachtrag vom 16. Dezember 2026 (Paket 14, 20.3.4):** Der Abgleich schreibt die Senderliste der Quelle. Ins Angebot kommen nur neue Sender gewählter Gruppen (eingeschaltet, Nummer wie unten, am Ende der Zielgruppe); herausgenommene Sender bleiben Ausnahmen. Alles andere Neue steht nur in der Senderliste, mit «neu». Die Schutzregel zählt alle Einträge der Liste. «Gruppen, die hereinkommen» gilt nur noch für gewählte Gruppen; ihr Ziel steht je Gruppe der Quelle statt in `source_title`.

- Jeder Sender hat einen **stabilen Schlüssel** innerhalb seiner Quelle: bei Xtream die `stream_id`; bei Listen
  `tvg-id`, falls in der Liste eindeutig, sonst Name und Gruppe. Die Strom-Adresse ist nur ein Wert und darf sich
  ändern (K31-F-03). Eigene Angaben hängen am Schlüssel.
- Neue Sender kommen eingeschaltet dazu, wenn ihre Gruppe der Liste eingeschaltet ist («Gruppen, die
  hereinkommen»; wirksam an sind sie nur, wenn sie nicht allein in ausgeblendeten Gruppen landen). Fehlt ein Sender in der neuen Liste,
  bleibt er als «fehlt in der Quelle» stehen und ist nicht schaubar; nach 14 Tagen wird er entfernt. Kommt er
  vorher zurück, ist alles wie zuvor.
- **Schutzregel** (K31-F-04): Ein Abgleich wird verworfen, wenn die Antwort leer ist, keine Liste ist, mitten im
  Eintrag endet oder weniger als die Hälfte der bisherigen Sender enthält. Der alte Stand bleibt, die Übersicht
  meldet es, «Trotzdem übernehmen» gibt es nur von Hand.
- Nummern: aus der Liste, sonst fortlaufend hinter dem letzten Sender. Der Administrator kann sie ändern; doppelte
  Nummern weist das Formular ab. Die Reihenfolge der Senderliste ist die Nummer.
- Gruppen verwaltet der Betreiber (Entscheid vom 15. Dezember 2026, Paket 10): Er legt sie an, benennt sie um,
  ordnet und löscht sie und weist Sender zu, auch mehrere auf einmal. Ein Sender kann in mehreren Gruppen
  stehen; die Gruppen gelten für alle Profile. Die Gruppenwahl der Zuschauer zeigt sie in der Reihenfolge des
  Betreibers, und nur Gruppen mit mindestens einem gezeigten Sender (ausser Haus verrät kein Gruppenname einen
  Sender «Nur im Heimnetz»). Favoriten bleiben je Profil (K31-F-52).
- **Reihenfolge in einer Gruppe** (Entscheid vom 15. Dezember 2026, Paket 12; hebt «Innerhalb einer Gruppe gilt
  die Sendernummer» aus Paket 10 auf): Jede Gruppe hat ihre eigene Reihenfolge, die der Betreiber frei setzt.
  Die Migration 00107 übernimmt sie je Gruppe nach Sendernummer (Sender ohne Nummer zuletzt, dann nach Kennung),
  also die Folge, der das Zappen bisher folgte. Ein Sender, der neu in eine Gruppe kommt (Abgleich,
  Sammelaktion, Dialog des Senders), steht an ihrem Ende, mehrere in Nummernfolge; eine bestehende Zuordnung
  behält ihren Platz. Zappen in einer Gruppe folgt ihrer Reihenfolge; «Alle» und «Favoriten» bleiben nach
  Sendernummer.
- **Ausgeblendete Gruppen** (Paket 12): Ein Schalter je Gruppe blendet sie bei den Zuschauern aus. Sie fehlt dann
  in der Gruppenwahl und in den `groupIds` jedes Senders. Ein Sender ist **wirksam an**, wenn sein eigener
  Schalter an ist UND er nicht «fehlt in der Quelle» UND er in keiner Gruppe ODER in mindestens einer sichtbaren
  Gruppe steht. Das wird beim Laden abgeleitet, nie geschrieben: Der eigene Schalter bleibt, wie er ist,
  Einblenden stellt alles wieder her, und ein neuer Sender, der nur in eine ausgeblendete Gruppe kommt, ist von
  selbst aus. Ein Sender, der auch in einer sichtbaren Gruppe steht, bleibt an und erscheint dort, in «Alle» und
  in «Favoriten». «Wirksam an» gilt für alles, was Zuschauer betrifft (Liste, Favoriten, Strom, HLS, Logo,
  Bereithalten, Nachbarn, Empfangsplätze, Nachprüfung, Pause). Logos holen, Programme speichern und der Zähler
  «folgen den Programmdaten» lesen weiter den eigenen Schalter, damit nach dem Einblenden Logo und Programm da
  sind. «Gruppen, die hereinkommen» je Quelle ist davon unberührt.
- **Sofortiges Ende** (Paket 12): Wird ein Sender durch eine Änderung nicht mehr wirksam an (ausgeschaltet,
  Gruppe ausgeblendet, oder eine Zuordnung oder Gruppe entfernt, sodass nur ausgeblendete Gruppen bleiben), enden seine Abrufe, Empfänge, Wandlungen, das
  Bereithalten und Pausen beim Neuladen des Katalogs sofort, nicht erst bei der Nachprüfung (Abschnitt 14).
- Gruppen und Abgleich: Die Gruppe der Liste (`group-title`, Xtream-Kategorie) ist nur noch Quellwert. Ein
  **neuer** Sender kommt in die Gruppe seiner Quellgruppe; fehlt sie (auch weil der Betreiber sie gelöscht hat),
  legt der Server sie am Ende an. Bestehende Zuordnungen, Namen und die Reihenfolge ändert kein Abgleich.
  «Gruppen, die hereinkommen» je Quelle meint weiter die Gruppen der Liste.

### 9.4 Was nicht geht

RTSP, RTMP, SRT, MMS; verschlüsseltes HLS (`EXT-X-KEY` oder `EXT-X-SESSION-KEY` mit einer Methode ausser `NONE`),
verschlüsseltes MPEG-TS (gesetzte Verschlüsselungsbits, Zugangsschutz in der Programmtabelle) und jede andere
Form von DRM: SlouchCat erkennt es, sagt es und versucht nie zu entschlüsseln. Ferner HLS mit getrennter Tonspur
(5.3), HTTP-Ströme, die kein MPEG-TS und kein HLS sind, und Unicast-UDP (der Server lauscht auf keinem Port).
Jeder Fall hat einen eigenen Fehlertext.

## 10. Xtream Codes API

Es gibt keine amtliche Spezifikation. Grundlage sind der Quellcode freier Projekte und eine Dokumentation der
Gemeinschaft, die sich stellenweise widerspricht [D Q21]. Darum gilt überall: tolerant lesen, nichts voraussetzen.

### 10.1 Aufrufe

| Wann | Aufruf | Wozu |
|---|---|---|
| Anlegen, auf Knopf, nach einem Fehler | `player_api.php` ohne Aktion | Anmeldung, Zustand, Ablauf, erlaubte Verbindungen, erlaubte Formate |
| Anlegen, Abgleich nach Zeitplan, auf Knopf | `get_live_categories`, `get_live_streams` | Gruppen, Sender, Namen, Logos, Programmkennung |
| Programmdaten nach Zeitplan | `xmltv.php` | Programmdaten als gewöhnliche XMLTV-Datei |
| Zuschauer schaut | `/live/<benutzer>/<passwort>/<nummer>.ts` | der Strom; `.m3u8` nur, wenn der Anbieter `ts` nicht erlaubt. Gebaut aus der Adresse, die der Administrator eingegeben hat, nicht aus `server_info` |

Nie aufgerufen: alles zu VOD, Serien, Catch-up, Timeshift; `get_short_epg` und `get_simple_data_table`
(uneinheitlich, teils Base64 [D Q21]); `direct_source` und andere fremde Adressen aus den Antworten. **Beim
Senderwechsel geht kein API-Aufruf an den Anbieter**: Die Strom-Adresse baut der Server aus gespeicherten Werten.

### 10.2 Robustheit

| Fall | Verhalten |
|---|---|
| Zahl als Text, Text als Zahl, `null`, fehlendes Feld | ein Lesetyp für alle; fehlt ein Wert, steht «unbekannt» |
| Liste als Objekt mit nummerierten Schlüsseln | wird als Liste gelesen |
| HTTP 200 mit Fehlertext, HTML-Seite, leerer Körper, `user_info: null` | benannter Fehler; alter Stand bleibt |
| Falsche Zugangsdaten, Zugang abgelaufen oder gesperrt | Quelle «Anmeldung fehlgeschlagen» oder «Zugang abgelaufen»; **kein** selbsttätiger neuer Versuch (Sperrgefahr [D Q21]); Warnung 14 Tage vor Ablauf |
| Anbieter nicht erreichbar | Abgleich: alter Stand bleibt. Strom: Regeln aus 5.7 |
| Strom-Adressen ändern sich, Weiterleitung auf anderen Host | der Server folgt (höchstens 5 Schritte, jeder geprüft, K31-S-02) und zählt es als **eine** Verbindung. Er schickt dabei nie einen `Referer` mit, der die alte Adresse nennt (K31-S-01) |
| Verbindungslimit erreicht | Empfangsplätze je Zugang (5.6); ob ein Anbieter abweist oder die älteste Verbindung verdrängt, ist nirgends dokumentiert [A]: Der Server öffnet deshalb nie mehr als erlaubt und schliesst die alte Verbindung, bevor er die neue öffnet. Zählt ein Anbieter eine geschlossene Verbindung noch nach (bei HLS üblich [A]), lernt der Zugang eine Sperrzeit |
| Kurze Störung | Wiederverbinden nach 5.7 |
| Mehrere Zuschauer | ein Empfang je Sender; verschiedene Sender nur bis zur Zahl der Plätze |
| Anbieter sperrt unbekannte Kennungen | User-Agent je Quelle als freies Feld, nie leer; Vorgabe `Slouchcat/<Version>`. Es gibt keine eingebauten Vorlagen fremder Player; der Hilfetext verweist auf die Bedingungen des Anbieters |
| Anbieter spricht nur HTTP | die Quelle trägt den Hinweis «Zugangsdaten gehen unverschlüsselt zum Anbieter» |

### 10.3 Zugangsdaten

Benutzer, Passwort und jede Adresse, die sie enthält, liegen verschlüsselt (K31-S-01). Die Verwaltung zeigt den
Benutzernamen; das Passwort ist nur schreibbar. Kein Gerät sieht je eine Adresse des Anbieters: nicht den Strom,
nicht das Logo (der Server holt Logos selbst).

## 11. Client-Architektur

### 11.1 Gemeinsam

- Ein Vollbild-Player je Client. Beim Öffnen von «Fernsehen» lädt das Gerät einmal die Senderliste mit
  Jetzt/Danach und führt sie an Sendungsgrenzen nach. Damit steht bei jedem Wechsel sofort die Einblendung.
- Senderwechsel: alten Abruf schliessen, neuen öffnen (6.4). Erholung: Endet ein Abruf, ruft das Gerät neu ab (5.7).
- **Abstand zu Live halten** [E, aus der Prüfung]: Die Uhr des Geräts und die des Senders laufen nie genau gleich.
  Ohne Ausgleich leert sich über Stunden der Vorrat (Bild stockt), oder der Abstand zu Live wächst. Im Zustand
  «Live» misst der Player darum seinen Vorrat und spielt in engem Band schneller oder langsamer (0,97 bis 1,03).
  Liegt der Vorrat mehr als 5 s über dem Ziel, oder ist das Tempo fest (Ton wird unverändert an einen Verstärker
  gegeben), ruft er neu ab. Media3 regelt das für einen langen Abruf nicht selbst [D Q29]; hls.js bringt die
  Regel mit [D Q30]. Hinter Live (nach einer Pause) gilt die Regel nicht.
- Das Gerät sagt im Abruf, was es dekodieren kann. Der Server wählt die Form (Regel 12).
- Startet Fernsehen, stoppt das Radio. Verlassen des Vollbilds beendet den Abruf.

### 11.2 Android: TV-App und Handy-App

Beide benutzen das vorhandene Modul `core/player` mit Media3. Es kommt **keine zweite Engine** und keine
Decoder-Erweiterung dazu [E].

- Ein `ExoPlayer` für die ganze Zeit im Vollbild, auf derselben Bildfläche. Wechsel: neues Medium setzen,
  vorbereiten. Der Typ ist immer MPEG-TS und fest vorgegeben, der Player probiert nicht.
- Der TS-Leser wird so eingestellt, dass er auch I-Bilder ohne IDR als Einstieg nimmt
  (`FLAG_ALLOW_NON_IDR_KEYFRAMES`) [D Q29]. Ohne diese Einstellung startet Media3 Sender nicht, die selten oder
  nie ein IDR-Bild senden.
- Der Player läuft im Vollbild im Vordergrundmodus (`setForegroundMode`), damit er die Decoder beim Wechsel
  nicht freigibt [D Q29]. Ob ein Gerät den Decoder dann wirklich weiterbenutzt, hängt am Gerät [A].
- Startpuffer 300 ms, nach einem Aussetzer 1000 ms; Vorrat nach oben begrenzt (rund 10 s) [E, am fertigen Stück zu
  bestätigen]. Der Stoss des Servers füllt den Startpuffer in einem Zug.
- `TsExtractor` kann nicht spulen, folgt einem Formatwechsel im Strom nicht und kennt keine Zeitsprünge
  [D Q14]. Darum erkennt der Server diese Brüche und beginnt eine neue Generation (5.7).
- Originalströme bringen alle Tonspuren mit; die Wahl der Tonspur ist das vorhandene Menü des Players.
- TV-App: Tasten nach 11.5. Handy-App: hochkant Bild oben und Liste darunter, quer Vollbild.

### 11.3 Web-App

- Der vorhandene Player mit hls.js, in einer Einstellung für Live: Start zwei Segmente vor dem Ende, Aufholen über
  das Abspieltempo, begrenzter Puffer [D Q30]. Safari auf iPhone und iPad spielt dieselbe Playlist mit seinem
  eingebauten HLS, in jeder Fassung von iOS, die die Web-App sonst unterstützt.
- Wechsel: neue Playlist laden; der Player bleibt derselbe.
- Die Abrufe laufen mit dem Cookie der Sitzung und nur vom eigenen Ursprung (K31-S-04). In keiner Adresse steht
  ein Geheimnis (K31-S-01).
- Es entsteht kein eigener Lader und kein Demuxer im Browser. Die Alternative (endloses fMP4, eigener Lader auf
  `MediaSource`, dafür lange Pause) ist [O] 21.2. Seit Paket 11 hat der Browser die lange Pause über den Server
  (Abschnitt 12), ohne eigenen Lader.

### 11.4 Welche Form für welches Gerät

| Sender | Android TV | Handy | Browser |
|---|---|---|---|
| H.264 ohne Zeilensprung, Ton AAC | Original | Original | Kompatibel (Bild kopiert) |
| Ton MP2, AC-3, E-AC-3 | Original, wenn das Gerät den Decoder meldet; sonst Kompatibel | ebenso | Kompatibel (Ton als AAC) |
| HEVC | Original, wenn gemeldet | Original, wenn gemeldet | Kompatibel, wenn der Browser HEVC meldet; sonst [O] 21.3 |
| MPEG-2-Bild | Original (auf Fernsehern Pflicht [D Q13]) | Original, wenn gemeldet; sonst [O] 21.3 | [O] 21.3 (kein Browser dekodiert es [D Q9]) |
| Zeilensprung | Original [A: Fernseher entflechten selbst] | Original [A] | Kompatibel; Kammstreifen bei Bewegung möglich [D Q27, schwacher Beleg], besser mit [O] 21.3 |

Bis zur Bild-Umwandlung (Paket 9) gilt für die Felder mit [O]: «Dieser Sender kann hier nicht abgespielt werden» (K31-F-15).
Seit Paket 9 (20.2) bekommen die Felder mit [O] die Fassung mit neu kodiertem Bild; die Meldung bleibt, wo der
Server kein Bild kodieren kann.

### 11.5 Bedienung für Zuschauer

Der Eintrag heisst in allen Clients **«Fernsehen»** und steht bei den Medien vor «Radio». Er erscheint nur, wenn
der Server für das aktive Profil Fernsehen meldet. Es gibt drei Ansichten, überall gleich:

- **Senderliste:** Gruppenwahl in einer Reihe («Favoriten», «Alle», die Gruppen). Je Zeile Nummer, Logo, Name,
  laufende Sendung mit Fortschritt, nächste Sendung, Stern. Keine Vorschau beim Blättern (jede Vorschau wäre ein
  Empfang). Die gewählte Gruppe ist der Ring für vor und zurück: eine Gruppe des Betreibers in ihrer eigenen
  Reihenfolge (`groups[].channelIds`, seit Paket 12), «Alle» und «Favoriten» nach Sendernummer. Ausgeblendete
  Gruppen erscheinen nicht.
- **Vollbild mit Einblendung:** Nummer, Logo, Name, Jetzt mit Zeiten und Fortschritt, Danach, rechts «LIVE» oder
  der Rückstand («−4:12»). Die Einblendung erscheint bei jedem Wechsel sofort und bleibt 4 s ab dem ersten Bild.
  Kein Übergang: altes Bild weg, Einblendung, neues Bild.
  **Form (Paket 13, Marcos Entscheid «Variante A», Mockup `docs/planning/mockups/31-live-tv-player/`):** Die
  Einblendung trägt den Rahmen des Players der Bibliothek, jede App den ihres eigenen Players. Oben stehen Zurück,
  Nummer, Senderlogo, Name, «LIVE» oder der Rückstand und darunter «Jetzt · Sendung»; im Browser oben rechts der
  Vollbild-Knopf (Taste `f`), in der TV-App die Uhr mit «Endet um». Unten stehen der Pausenzustand mit «Zu Live»,
  die Zeile «Danach» und, wo der Player der Bibliothek die Zeitleiste hat, der Fortschritt der laufenden Sendung
  mit Beginn, Ende und einer Marke für Live; der Balken lässt sich nicht ziehen. Darunter im Browser und am Handy
  die Knöpfe im Stil des Players (vorheriger Sender, Pause, nächster Sender, Ton, Senderliste, Programmführer,
  am Handy die Tonspur); in der TV-App gibt es keine Knöpfe, es gilt die Tastentabelle. Verläufe und Ein- und
  Ausblenden sind die des Players. Solange die Senderliste über dem Bild liegt, tritt der Rahmen zurück. Es gibt
  keine Pausenansicht.
- **Programmführer:** Zeilen sind Sender, Spalten Zeit in halben Stunden, eine Linie «jetzt», oben die
  Beschreibung der markierten Sendung. OK auf irgendeiner Zelle heisst «diesen Sender schauen». Höchstens 24 Stunden.
  **Nachtrag 21. Dezember 2026 (Konzept 32, 14.10, E-M23 bis E-M26):** Der Programmführer hat dieselbe Gruppenwahl
  wie die Senderliste (E-M23) und reicht so weit, wie die Programmdaten reichen, höchstens 7 Tage (E-M24), mit einer
  Tagesleiste über dem Raster und Nachladen beim Rollen (E-M25), in Web, Handy und TV (E-M26). `getLiveGuide` nimmt
  dafür `from` bis 168 Stunden voraus und nennt in `dataUntil`, wie weit die Daten der sichtbaren Sender reichen
  (Vertrag 1.60.0). Die «24 Stunden» oben gelten nur noch, wenn die Antwort kein `dataUntil` trägt.

| Taste (TV-App) | Im Vollbild | In der Senderliste | Im Programmführer |
|---|---|---|---|
| Hoch, Runter, Kanal +/− | nächster, vorheriger Sender | Zeile (Kanal: Seite) | Sender (Kanal: Seite) |
| Links | Senderliste über dem Bild | Gruppenwahl | frühere Sendung |
| Rechts, Info | Einblendung | Programmführer | spätere Sendung |
| OK | Senderliste über dem Bild | Sender schauen | Sender schauen |
| Zurück | Einblendung zu, sonst hinaus | Ebene zu, sonst hinaus | zurück |
| Ziffern | Direktwahl (lädt bei OK, bei eindeutiger Nummer oder nach 1,5 s) | Sprung zur Nummer | Sprung zur Nummer |
| Play/Pause | Pause, Fortsetzen | – | – |
| Vorspulen | zu Live | – | – |
| Guide | Programmführer | Programmführer | schliessen |

Im Browser gelten dieselben Pfeile, dazu Leertaste (Pause), `l` (Live), `g` (Programmführer), `f` (Vollbild),
Ziffern, Esc. Am
Handy: senkrecht wischen wechselt den Sender, Tippen zeigt die Einblendung mit allen Knöpfen; jede Geste hat auch
einen Knopf.

Schritte, prüfbar (K31-F-50): von der Leiste der TV-App zum Bild 2 Drucke; Senderwechsel 1; Direktwahl 1 bis 3
Ziffern; Programmführer aus dem Vollbild 2 (mit Guide-Taste 1); Pause 1 oder 2; zu Live 1 oder 2.

Zustände, überall gleich benannt: lädt (nach 1 s ohne Bild «Sender wird geladen»), gestört (Ursache in
Alltagsworten, «Nochmals»), keine Programmdaten, Empfangsplätze belegt (mit den laufenden Sendern zum Mitschauen),
hier nicht abspielbar, nicht freigegeben, pausiert, hinter Live.

Verwendet wird das bestehende Designsystem (Regel 9). Es entstehen keine neuen Grundbausteine und keine
Mockup-Reihen; ein Bild je Ansicht genügt vor dem Bau.

### 11.6 Verwaltung (nur Web, `/admin/tv`)

**Nachtrag vom 16. Dezember 2026 (Paket 14, 20.3.8):** Neu die Seite Senderliste je Quelle mit Entwurf und «Übernehmen …»; «Sender» und «Gruppen» bekommen Suche und Filter im Server, Auswahl über alle Treffer und Sammeländerungen; dazu der Streifen «Unterwegs». Bildschirme und Wörter nach dem Mockup `docs/planning/mockups/31-live-tv-senderverwaltung/`.

Reiter wie beim Radio: **Übersicht**, **Quellen**, **Sender**, **Programmdaten**, **Einstellungen**; dazu seit
Paket 10 der eigene Reiter **Gruppen**.

- **Quelle hinzufügen:** Knopf; Adresse einfügen oder Datei wählen (Prüfung startet selbst, Ergebnis in einem
  Satz, bei Listen die Gruppen zum Abwählen, falls nötig der Vorschlag zur Netzwerkfreigabe); «Hinzufügen»;
  «Ersten Sender abspielen». Das sind **4 Handlungen** bis zum Bild (K31-F-53), mit Freigabe 5. Unter dem Feld
  steht «Xtream-Zugang eingeben»: Server, Benutzer, Passwort (K31-F-05).
- **Übersicht:** Zustand je Quelle, Empfangsplätze («1 von 2 belegt»), wer was schaut (mit «Beenden»),
  bereitgehaltene Sender, offene Freigaben (seit Paket 11 je Zuschauer «pausiert» und der Abstand zu Live), und **Probleme**: je Zeile was, seit wann, wer betroffen ist, was zu
  tun ist. Gleiche Ursache steht einmal, nicht je Sender. «Details» zeigt die letzte technische Meldung ohne
  Zugangsdaten; für Ziele im Heimnetz nur die Fehlerklasse.
- **Sender:** Tabelle mit Suche und Filter; ändern von Name, Nummer, Gruppe, ein/aus, Bereithalten, Programmdaten;
  «Sender prüfen». Die Filter «ein» und «aus» meinen seit Paket 12 wirksam an (9.3); steht der Schalter eines
  Senders an, aber jede seiner Gruppen ist ausgeblendet, nennt die Verwaltung den Grund «Gruppe ausgeblendet»
  (`LiveAdminChannel.groupHidden`).
- **Gruppen** (Pakete 10 und 12): Gruppen anlegen, umbenennen, ordnen, löschen; je Gruppe der Schalter
  «Ausgeblendet» (9.3). Seit Paket 12 kommt das Werkzeug «Sender ordnen» mit zwei Spalten dazu (Marcos Antwort
  «Zwei Spalten»): links eine Gruppe, rechts eine zweite Gruppe oder alle Sender. Der Betreiber zieht Sender mit
  der Maus hinüber oder schiebt sie mit Knöpfen; Ziehen zwischen den Spalten verschiebt, innerhalb einer Spalte
  ordnet es. Jede Aktion speichert sofort, ohne «Speichern». Der Server bietet dafür `listLiveGroupChannels` und
  `placeLiveGroupChannels`; entfernen bleibt die Sammelaktion (`removeGroupId`). Die Oberfläche ist Soll nach
  Bauplan (D10, D11): Knöpfe, Tastaturbedienung und schmale Ansicht beschreibt erst der gebaute Stand.
- **Programmdaten:** Quellen, letzter Abruf, Zähler («248 automatisch, 31 Vorschläge, 33 ohne»), Arbeitsliste der
  Vorschläge mit «Bestätigen», «Anderer …», «Keine».
- **Einstellungen:** Freigaben (entziehen), Grenze warmer Sender, Nachlauf, Netze des Heimnetzes; seit Paket 11
  ein Block «Pause» mit Höchstdauer und Budget, dazu nur lesend Ordner, Zustand und Belegung des Pause-Speichers
  (12.2; die Oberfläche ist Soll nach Bauplan). Je Quelle im
  Formular der Quelle: Empfangsplätze, Sperrzeit, «teilt Plätze mit …», «Nur im Heimnetz», Kennung.
- Das Recht steht in den vorhandenen Formularen für Konto, Profil und Einladung; die Zuschauer stehen zusätzlich
  auf der Seite «Streams».

## 12. Pause über den Server

**Stand seit dem 15. Dezember 2026 (Paket 11).** Bis dahin hiess dieser Abschnitt «Lokale Pause»: Der Server
wusste von einer Pause nichts, das Gerät empfing weiter und speicherte selbst (Android im Cache der App, der
Browser in seinem Puffer). So verlangte es Abschnitt 15 des Auftrags vom 10. Dezember 2026, und so baute es
Paket 7 (20.2). Marcos Entscheid vom 15. Dezember 2026 (Entscheidungsprotokoll, «Sendergruppen als Verwaltung
und Pause über den Server», Antworten 1, 2, 4 und 5) hebt das Verbot eines Pause-Speichers auf dem Server
**bewusst** auf: Die Rückfrage nannte es ihm. Der Pause-Speicher der Android-Apps aus Paket 7 entfällt.
Architekturentscheid: [ADR 0060](../../adr/0060-pause-im-live-tv-ueber-den-server.md).

**Umfang [M, 15. Dezember 2026]:** Es gibt weiter nur **Pause, Fortsetzen und «Live»**. Spulen, Aufnahmen,
Aufnahmeplanung und Catch-up bleiben ausgeschlossen (1.2). Der Pause-Speicher gehört einem Player und einer
Pause, nicht einer Sendung, und überlebt weder das Ende der Pause noch einen Neustart des Servers.

Nachtrag vom 19. Dezember 2026: Aufnahmen und Aufnahmeplanung gibt es seit Marcos Auftrag vom 19. Dezember 2026
als eigene Funktion in [Konzept 32](../32-aufnahmen/README.md). Am Pause-Speicher ändert das nichts: Er bleibt
flüchtig und an einen Player gebunden; Aufnahmen nutzen ihn nicht (Nachtrag in ADR 0060).

### 12.1 Ein Verfahren für alle Geräte

Browser, Handy und Fernseher pausieren gleich: Der Server speichert, das Gerät lädt in der Pause nichts.

- **Abzweig je pausierendem Player** (Variante V1 des Bauplans, ADR 0060): Bei der ersten Pause legt der Server
  für diesen Player einen Pause-Speicher an. Ein eigener Leser hängt sich an die Ausgabe, die das Gerät bekommt,
  und schreibt sie ab der Pausenstelle in Dateien. Für die Apps ist das der Ring des Abrufs (Original oder
  Kompatibel-TS), gespeichert in Stücken von höchstens 8 MiB mit einem Index (erste Paketnummer, Stromzeit,
  Einstiegspunkte, Programmtabellen am Anfang). Für den Browser sind es die Segmente seiner Wandlung, eine Datei
  je Segment und ein `init` je Generation.
- **Pausenstelle:** die Stelle, die der Server dem Gerät zuletzt gesandt hat. Bei den Apps ist das der
  Lesezeiger des Abrufs, der noch im Ring liegt; beim Browser das Segment nach dem zuletzt ausgelieferten.
- **Nichts im Zustand «Live»** (Priorität 1): Ohne Pause gibt es keinen Abzweig, keine Datei und keinen
  Dateizugriff. Senderstart und Zappen laufen wie vor Paket 11. Der Abzweig beginnt erst mit der Pause-Operation.
- **Ein Pausierender bleibt Zuschauer:** Der Abzweig hält den Empfang und beim Browser die Wandlung (sie zählt
  zu `maxConversions` wie bisher). Der Empfangsplatz bleibt in der Pause belegt. Die gehaltenen Nachbarsender
  des Players enden mit der Pause; wer pausiert, zappt nicht.

Zustände je Pause:

| Zustand | Server | Gerät |
|---|---|---|
| `live` | kein Abzweig, kein Speicher | spielt wie bisher |
| `paused` | der Abzweig schreibt; Apps bekommen jede Sekunde ein Füllpaket (5.4), der Browser bekommt nichts | Bild steht, lädt nichts |
| `behind` («Fortsetzen») | der Abzweig schreibt weiter, das Gerät liest aus dem Speicher; Gelesenes wird gelöscht, der Speicher läuft als Durchlauf | spielt um den Abstand hinter Live |
| Ende | Abzweig zu, Ordner der Pause im Hintergrund gelöscht, ohne darauf zu warten | spielt wieder Live |

Eine erneute Pause im Zustand `behind` vergrössert den Abstand.

**Schnittstelle** (Vertrag 1.59.0, additiv; 5.8): `POST /live/channels/{channelId}/pause` (`setLivePause`) mit
dem Kopf `X-Slouchcat-Player` und `{state: paused | playing | live}`. Die Antwort `LivePause` nennt `state`
(`live`, `paused`, `behind`), `behindSeconds`, `storedSeconds` und, sobald der Abzweig nicht mehr schreibt,
`end` (`full` oder `source`). Die Operation gilt nur für den laufenden Abruf oder die Playlist **dieses**
Players auf **diesem** Sender; sonst 404 (K31-S-17). Der lange Abruf trägt den Antwortkopf
`X-Slouchcat-Live-Behind` (ganze Sekunden, 0 = Live).

**Lebenszeichen:** Im Zustand `paused` wiederholt das Gerät die Pause-Operation alle 30 s. Ein offener Abruf der
Pause, eine Playlist oder ein Segment der Pause zählen ebenso. Ohne jedes Lebenszeichen endet die Pause nach
90 s. Beim Browser ruht in der Pause die Regel der drei Zieldauern (5.8).

**Apps im Zustand `behind`:** Der Server gibt den Speicher in Echtzeit nach Stromzeit ab, höchstens 2 s voraus,
wie eine Quelle. Media3 verhält sich damit wie bei Live, und die Schreibfrist von 8 s gilt wie bisher. Bricht
der Abruf ab (Netz), setzt ein neuer Abruf desselben Players auf demselben Sender am Einstiegspunkt vor der
zuletzt gesandten Stelle fort, die Programmtabellen zuerst. An der Nahtstelle fehlt, was im Socket lag.

**Browser im Zustand `behind`:** Die Playlist zeigt sechs Segmente ab dem ältesten noch nicht gesandten, mit
fortlaufenden Nummern und ohne Nahtmarke, in derselben Form wie live. Ist der Speicher zu Ende und schreibt der
Abzweig nicht mehr, folgt `#EXT-X-ENDLIST`. Bei «Live» spielt ein Browser, der seine Wandlung noch hält, an der
Sendekante weiter; sonst endet sein Zuschauer, und der Player lädt neu.

**Clients (Soll nach Bauplan, Bau läuft):** Web, Handy und Fernseher rufen `setLivePause` auf, senden das
Lebenszeichen und zeigen Ablehnungen und das Ende der Pause als Hinweis, während das Bild weiterläuft. Der Web-
Player hält das Video an und lädt nicht nach. Die Android-Apps lesen nur noch den einen Abruf; der Pause-Speicher
in `core/player` und das Aufräumen beim Start der App entfallen.

### 12.2 Speicherort und Grenzen

- **Ordner aus der Umgebung:** `SLOUCHCAT_LIVE_PAUSE_DIR` (Flag `-live-pause-dir`), Vorgabe `/cache/live-pause`
  (`<SLOUCHCAT_CACHE_DIR>/live-pause`). Den Pfad gibt der Betreiber in `compose.yaml` bzw. `.env`; die
  Verwaltung zeigt ihn nur an. Wer die Pause im Arbeitsspeicher will, legt den Ordner auf ein tmpfs (Beispiel
  auskommentiert in `deploy/compose.yaml`). Einen zweiten Weg nur im Arbeitsspeicher gibt es nicht.
- **Prüfung des Ordners** beim Start und vor jeder neuen Pause (K31-S-15). Besteht er sie nicht, ist der Speicher
  «nicht brauchbar»: Jede neue Pause wird abgelehnt, Fernsehen läuft ohne Pause weiter. Der Grund steht nur im
  Log (`live pause store unusable`, Feld `problem`: `relative`, `config`, `library`, `create`, `writable`).
- **Höchstdauer** je Pause (`pauseMinutes`, 0 bis 240, Vorgabe 30; 0 schaltet die Pause aus): die gespeicherte
  Stromzeit, also der Abstand zu Live.
- **Budget** aller Pausen zusammen (`pauseBudgetGb`, 1 bis 2000 GiB, Vorgabe 10).
- **Fester Rest:** Im Dateisystem des Ordners bleiben 2 GiB frei. Eine neue Datei entsteht nur, wenn danach noch
  2 GiB frei wären. Lässt sich der freie Platz nicht lesen, gilt der Speicher als voll.
- **Je Konto höchstens 4 Pausen zugleich, je Player eine.**
- Eine Änderung von Höchstdauer und Budget gilt für neue Pausen. Ein kleineres Budget kürzt keine laufende Pause;
  sie hält beim nächsten Schreiben an, das es überschritte.
- **Ablehnung einer neuen Pause:** 409 `live_pause_unavailable` mit `reason` `off` (Höchstdauer 0), `full`
  (Budget, Rest oder freier Platz unbekannt), `unusable` (Ordner nicht brauchbar) oder `limit` (vier Pausen des
  Kontos). Das Bild läuft weiter.
- **Verwaltung** (Vertrag `LiveSettings`): Höchstdauer und Budget einstellbar; nur lesend `pauseStore` mit
  Ordner, Zustand (`ok`, `off`, `unusable`), belegten und freien Bytes und der Zahl laufender Pausen. Die Übersicht
  nennt je Zuschauer `paused` und `behindSeconds` (17.3).

### 12.3 Verhalten in den Fällen

Am Code von Paket 11 geprüft (`server/internal/live/pause.go`, `server/internal/live/pause/`). Was die Clients
zeigen, ist Soll nach Bauplan.

| Fall | Verhalten |
|---|---|
| Pause, dann Fortsetzen | Das Bild läuft an der Pausenstelle weiter, ohne Lücke in den Paketen. Das Gerät bleibt um die Pausendauer hinter Live |
| Höchstdauer, Budget oder Rest erreicht, Schreibfehler der Platte | Der Abzweig hält an (`end: full`); Empfangsplatz, Wandlung und Platz des Ordners sind frei, das Gespeicherte bleibt. Das Bild bleibt stehen, das Gerät meldet «Pause-Speicher voll». Fortsetzen spielt das Gespeicherte ab, dann endet die Pause, und das Gerät geht mit Hinweis zu Live. Bleibt eine volle Pause länger als nochmals die Höchstdauer pausiert, wird sie verworfen |
| Der Abzweig fällt aus dem Ring (8 s) oder aus dem Segmentfenster, etwa bei einem langsamen Ordner | wie «voll» |
| Neue Generation (5.7), Ende des Empfangs, Ende oder Absturz der Wandlung | Der Abzweig endet an der Naht (`end: source`); das Gespeicherte spielt, dann Live mit Hinweis «Quelle unterbrochen». Im Pause-Speicher gibt es keine Nahtstelle |
| «Live» | Pause verworfen, Ordner gelöscht; die Apps rufen neu ab, der Browser spielt an der Sendekante weiter |
| Anderer Sender desselben Players | Pause verworfen, Ordner gelöscht |
| Vollbild verlassen | Das Gerät meldet «Live» (Soll der Clients); ohne Meldung endet die Pause nach 90 s |
| Gerät weg, Tab geschlossen, App beendet oder vom System angehalten | Nach 90 s ohne Lebenszeichen verworfen |
| Netz unterbrochen | Das Gespeicherte bleibt bis zu 90 s. Ein neuer Abruf desselben Players setzt fort (12.1); an der Nahtstelle fehlt, was im Socket lag |
| Sitzung, Konto oder Profil beendet (Abmelden, Widerruf, Löschen), «Beenden» in der Verwaltung | Pause sofort beendet, Ordner gelöscht (Abschnitt 14) |
| Recht entzogen | Pause beendet bei der Nachprüfung (Abschnitt 14), auch zwischen zwei Abrufen |
| Sender nicht mehr wirksam an (ausgeschaltet, nur noch in ausgeblendeten Gruppen; 9.3) | Pause sofort beendet, Ordner gelöscht (seit Paket 12; vorher erst bei der Nachprüfung) |
| Server stoppt oder startet neu | Beim Stopp enden alle Pausen, ihre Ordner werden gelöscht. Beim Start löscht der Server Reste `p-*`. Das Gerät ruft neu ab und bekommt Live (`X-Slouchcat-Live-Behind: 0`) |
| Pause aus, Speicher voll, Ordner nicht brauchbar, vier Pausen des Kontos | 409 mit Grund; Fernsehen läuft weiter, das Gerät zeigt die Meldung |
| Mobilfunk | In der Pause lädt das Gerät nichts. Hinweis zum Datenverbrauch und die Grenze von 5 min im getakteten Netz (Paket 7) entfallen |

Den Senderwechsel bremst das nicht: Im Zustand «Live» liest und schreibt der Server keine Datei, und das Ende
einer Pause wartet nicht auf das Löschen ihres Ordners. Es entsteht keine Aufnahmefunktion: Der Speicher gehört
einem Player, hat einen Zufallsnamen, steht nicht in der Datenbank, nennt keinen Sender und keine Person und endet
mit der Pause.

Geprüft mit Uhr-Attrappe und nachgestelltem Strom: `TestPauseResumeWithoutGap`, `TestPauseLive`,
`TestPauseWithoutSignOfLife`, `TestPauseFull`, `TestPauseFullStanding`, `TestPauseNewGeneration`,
`TestPauseRefusals`, `TestPauseUnusable`, `TestPauseRightsTaken`, `TestPauseContinueAfterBreak`,
`TestPauseStatusAndSettings`, `TestPauseBrowser`, `TestPauseBrowserWithoutSignOfLife`; der Speicher in
`server/internal/live/pause` (Ordnerregeln, Budget, Rest, Schreibfehler, Aufräumen). Nicht gemessen: siehe 19.3.

## 13. EPG (Programmführer)

### 13.1 Woher die Daten kommen

XMLTV aus einer eigenen Adresse, aus dem Verweis im Kopf einer M3U-Liste (`url-tvg`, `x-tvg-url`) oder aus
`xmltv.php` eines Xtream-Zugangs. Verweise aus Listen und Xtream übernimmt der Server selbst (K31-F-40).

### 13.2 Laden

- Job nach Zeitplan (Vorgabe alle 12 Stunden) und auf Knopf. Abruf mit `ETag` und `Last-Modified`; unverändert
  heisst: nichts tun.
- Herunterladen in eine temporäre Datei mit Grössengrenze (200 MB gepackt), gzip am Inhalt erkennen, prüfen, dass
  die Datei mit `</tv>` endet. Erst dann lesen. Ein misslungener Abruf ändert nichts am Bestand.
- Lesen als Strom mit `encoding/xml`: Element für Element. HTML-Entitäten und fremde Zeichensätze werden
  angenommen [D Q22]. Externe Entitäten löst der Leser nicht auf.
- Grenzen beim Lesen (K31-S-06): höchstens 1 GB nach dem Entpacken, höchstens 64 KiB je Textfeld (der Rest wird
  überlesen, nicht geladen), höchstens 50 000 Kanäle und 2 000 Sendungen je Kanal im Zeitfenster, eine Laufzeitgrenze
  je Import.
- Zeiten: mit Zone wie angegeben; ohne Zone gilt UTC, wie es die DTD festlegt [D Q22]. Liefert eine Quelle
  Ortszeit ohne Zone, stellt der Administrator für diese Quelle eine Ersatzzone ein. Gespeichert wird immer UTC;
  das Gerät zeigt in seiner Zeitzone. Damit stimmen Sommer- und Winterzeit ohne Sonderfall (K31-F-43).
- Gespeichert werden nur Sendungen von Kanälen, die einem eingeschalteten Sender zugeordnet sind, von 3 Stunden
  zurück bis 7 Tage voraus (seit dem 21. Dezember 2026, E-M24 in Konzept 32, 14.10; vorher 48 Stunden [E]).
  Geschrieben wird in kleinen Transaktionen, je Kanal ausgetauscht.
- Unsaubere Daten: fehlendes Ende ist der nächste Beginn; Überschneidung wird am nächsten Beginn gekappt; Ende vor
  Beginn wird verworfen; bei gleichem Beginn gilt der letzte Eintrag. Lücken bleiben Lücken («keine Angabe»);
  erfunden wird nichts.

### 13.3 Zuordnen

1. **Automatisch** nur, wenn die Kennung des Senders (`tvg-id`, bei Xtream `epg_channel_id`) gleich der Kennung
   in den Programmdaten ist (ohne Gross/Klein, ohne Leerraum) **und** dort mindestens eine Sendung in den nächsten
   24 Stunden steht.
2. **Automatisch nach Namen** nur, wenn der volle, bereinigte Name (klein, ohne Satzzeichen, ohne `hd`, `uhd`,
   `fhd`, `sd`, `4k`) in den Programmdaten genau einmal und in der Senderliste genau einmal vorkommt und kein
   «+1»-artiger Zusatz im Namen steht.
3. **Alles andere ist ein Vorschlag**, sortiert nach Ähnlichkeit, mit der dort laufenden Sendung als Beleg. Der
   Administrator bestätigt, wählt einen anderen Kanal oder «Keine» (K31-F-41).
4. Bestätigte und händische Zuordnungen überschreibt kein Lauf. Verschwindet die Kennung aus den Programmdaten,
   steht die Zuordnung als «veraltet» da und bleibt (K31-F-42).
5. Je Sender sichtbar: aus Kennung, aus Namen, von Hand, veraltet, keine.

### 13.4 Trennung vom Datenweg

Jetzt/Danach für alle Sender liegt als Tabelle im Arbeitsspeicher; sie wird nach jedem Import und an
Sendungsgrenzen erneuert. Senderliste und Wechsel lesen nur diese Tabelle. Der Import läuft als Job in eigenen
kleinen Transaktionen und berührt keinen Strom (K31-N-07). Programmdaten werden nie beim Wechsel geholt (K31-F-44).

Nicht gebaut: Erinnerungen, Aufnahmeplanung, Suche im Programm, Serienerkennung, Bilder zu Sendungen. (Nachtrag vom
19. Dezember 2026: Aufnahmeplanung und das Behalten der Folgenangaben kommen mit Konzept 32, Abschnitte 7.4 bis 7.7.)

## 14. Benutzer und Berechtigungen

- **Ein Recht, zwei Stufen:** Der Administrator gibt Fernsehen je **Konto** frei; das Hauptprofil des Kontos
  schaltet es je **Profil**. Es wirkt nur beides zusammen. Die Einteilung ist dieselbe wie beim Wunschrecht
  (Konzept 25), samt der Vorgabe an einer Einladung. Kein neues Rollen- oder Gruppensystem [M].
- Vorgaben: Konten von Eigentümer und Administratoren an, Gästekonten aus. Profile ohne Altersgrenze an, Profile
  mit Altersgrenze **aus** [E]. Hilfetext am Schalter: «Fernsehen kennt keine Altersfreigaben.»
- Anders als beim Wunschrecht (ADR 0045) folgt das Recht der Altersgrenze **nicht** zwingend: Der Hauptnutzer kann
  Fernsehen für ein Kinderprofil einschalten [M 19]. Es gibt darum keinen Trigger an der Altersgrenze.
- Keine Einstufung einzelner Sendungen, keine Senderauswahl je Profil [M].
- **Durchsetzung im Server** (K31-F-60, K31-S-04): Jede Operation unter `/live/` prüft in der Reihenfolge aus 5.8.
  Fehlt etwas, ist die Antwort 404, wie überall sonst für Unsichtbares. Das gilt auch für Logo, Programmführer,
  Strom und Segmente und für geratene Sendernummern.
- Laufende Abrufe enden sofort bei: Abmelden, Profilwechsel, entzogenem Recht, ausgeschaltetem Sender (seit
  Paket 12 auch einem Sender nur in ausgeblendeten Gruppen, 9.3),
  entkoppeltem Gerät, widerrufener Sitzung, gelöschtem Konto, aufgebrauchter Schauzeit. Als Netz darunter wird
  jeder lange Abruf alle 60 s nachgeprüft; die Segmente des Browsers prüft jede Anfrage. Eine Pause (Abschnitt 12)
  endet mit Sitzung, Konto und Profil, bei entzogenem Recht und ausgeschaltetem Sender, auch wenn gerade kein
  Abruf läuft; ihr Ordner wird gelöscht (K31-S-17).
- Fernsehen zählt zur täglichen Schauzeit des Profils und als ein Strom zu «gleichzeitige Ströme» [E]. Gezählt
  wird die Schauzeit nach dem Muster des Radios (Gutschrift im Viertelstundenraster, ohne Datenbank im Datenweg).
  Die Grenzen für Bitrate und Bildhöhe des Profils gelten für Fernsehen nicht, weil der Server das Bild nicht
  umrechnet; das steht im Hilfetext der Grenzen.
- Der Client entscheidet nichts (Regel 12): Er zeigt den Eintrag, wenn der Server ihn meldet.

## 15. Sicherheit

Die unabhängige Sicherheitsprüfung hat 23 Befunde geliefert, davon 5 mit hohem Gewicht; alle stehen unten als
Anforderung (Einzelheiten in [pruefung.md](pruefung.md)).

| ID | Anforderung | Abnahme |
|---|---|---|
| K31-S-01 | **Zugangsdaten:** Passwörter und jede Adresse mit Zugangsdaten liegen verschlüsselt in der Datenbank (Paket `secrets`). Sie stehen nie in Logs, Fehlermeldungen, Diagnosen, Adressen im Browser, Antworten an Zuschauer, Testdaten oder Commits. Dafür: (a) die Redaction lernt die Parameter `username`, `password`, `user`, `pass` und das Pfadmuster von Xtream (`/live/<benutzer>/<passwort>/…`) sowie Benutzerangaben vor dem Host; (b) ein **Wäscher je Quelle** ersetzt in jedem Fehlertext die bekannten Werte von Benutzer, Passwort und die volle Adresse, **bevor** der Text gespeichert oder ausgeliefert wird (Log, Fehlertext eines Jobs, Zustand der Quelle, «Details»); (c) bei Weiterleitungen schickt der Server nie einen `Referer` mit, der die vorige Adresse nennt, und an Logo- und Programmdaten-Adressen nie Zugangsdaten. | Tabellentest mit Fehlertexten aus `net/http`, Playlist-Leser, ffmpeg-Ausgabe, Weiterleitung und Xtream-Antwort: Die Testzugangsdaten kommen in Log, Job-Tabelle und Verwaltungsantwort nicht vor. Attrappe A leitet einen Xtream-Strom auf Attrappe B um: B sieht weder Kopf noch Adresse mit dem Passwort. Vertragstest: Keine Antwort unter `/live/` enthält eine Quelladresse; die Verwaltung liefert das Passwort nie zurück. Testdaten sind erfunden. |
| K31-S-02 | **SSRF:** Jede Verbindung nach aussen (Liste, Programmdatei, Xtream, Strom, Logo, HLS-Playlist, jedes Segment, jede Weiterleitung) läuft über `netguard`. Geprüft wird die aufgelöste Adresse jeder einzelnen Verbindung, also auch nach DNS-Wechsel. Erlaubt sind nur `http`, `https` und, über den Begleiter, Multicast. Lokale Ziele nur mit einer Freigabe, die Schema, Adresse, Port **und Pfad** trifft (8.4). Globale IPv6-Adressen in den Netzen des Heimnetzes (8.6) gelten als lokal. | Tests mit nachgestelltem Gegenüber: Weiterleitung auf `127.0.0.1`, auf eine private Adresse, auf `169.254.169.254`; Name, der erst öffentlich und dann privat auflöst; `file://` und `gopher://` in einer Liste; freigegeben ist `http://10.0.0.5:8080/a.ts`, Liste, Weiterleitung oder Segment zeigen auf `http://10.0.0.5:8080/cgi/x`. Jeder Fall wird abgewiesen, die Attrappe zählt null Aufrufe. |
| K31-S-03 | **Kein Netzwerkproxy:** Zuschauer wählen Sendernummern, nie Adressen. Der Server reicht nur geprüftes MPEG-TS weiter. Die Prüfung einer Eingabe gibt eine Einordnung zurück, nie den Inhalt, und für lokale Ziele nur eine Fehlerklasse. Prüfungen sind begrenzt (10 je Minute) und werden mit Person und Quelle protokolliert. | Test: Eine Quelle, die HTML, JSON oder eine Datei liefert, erzeugt keinen Strom. Fehlertext für ein lokales Ziel enthält keinen Text des Gegenübers und keine Zertifikatsangaben. |
| K31-S-04 | **Zugriff:** Rechteprüfung im Server bei jeder Operation in der Reihenfolge aus 5.8 und laufend im Strom (Abschnitt 14). Keine Token in Adressen. Abrufe mit Cookie nimmt der Server nur vom eigenen Ursprung an (`Sec-Fetch-Site: same-origin`, sonst der vorhandene Schutzkopf); ein Link von aussen öffnet so keinen Empfang. | Vertragstest je Operation mit Profil ohne Recht: 404, auch im Testbetrieb und bei belegten Plätzen. Test: Recht entziehen oder Gerät entkoppeln beendet den laufenden Abruf. Abruf mit `Sec-Fetch-Site: cross-site`: 404, kein Empfang geöffnet. |
| K31-S-05 | **Manipulierte Listen:** Grössen- und Mengengrenzen (9.2). Texte aus Quellen werden im Server zu reinem Text (Steuer- und Richtungszeichen entfernt, Länge begrenzt) und in allen Clients nur als Text angezeigt. **Logos** nach dem Muster des Radios: geholt nur im Hintergrund, nie auf Anfrage eines Zuschauers; nur Rasterbilder, Grösse vor dem Dekodieren geprüft, immer neu kodiert, mit festem Typ ausgeliefert; Logos nutzen keine Netzwerkfreigaben. | Tests: übergrosse Liste, überlange Zeile, Skript und Richtungszeichen im Namen, Logo-Adresse auf lokales Ziel, SVG mit Skript, Bild mit riesigen Massen; Abruf eines Logos bei leerem Zwischenspeicher erzeugt keinen Aufruf nach aussen. |
| K31-S-06 | **Manipulierte Programmdaten und Antworten:** Stromleser, keine externen Entitäten, Grenzen nach dem Entpacken (13.2), gekürzte Felder; Xtream-Antworten höchstens 64 MB. | Tests: verschachtelte Entitäten, 10 MB gzip mit sehr grossem Inhalt, ein Textfeld von 100 MB, abgeschnittene Datei, falsche Kodierung, übergrosse Xtream-Antwort: benannter Fehler, Speicher des Tests unter fester Grenze, alter Stand bleibt. |
| K31-S-07 | **Ressourcen:** feste Obergrenzen für Empfänge je Zugang, warme Sender ohne Zuschauer insgesamt, Wandlungen, Ringgrösse, Schreibfrist je Zuschauer; Ströme je Profil über die vorhandene Grenze; Abrufe je Player begrenzt (6.4); Reihenfolge der Ankunft zwischen Geräten (5.6), damit ein Gerät andere nicht verdrängt; Nachbarn nur nach der Prüfung aus 7.2. | Tests zu K31-N-03, N-04, N-10. Test: Player A ruft 50-mal je Sekunde ab, Gerät B bekommt seinen Sender trotzdem. Nachbar aus fremder Quelle: kein Empfang. |
| K31-S-08 | **Freigaben und Begleiter:** nur Administratoren; genau die Ziele der Quelle; Freigaben gehören einer Quelle (Ausnahme Multicast-Gruppen, 8.4); nie freigebbare Ziele; widerrufbar; jede Freigabe mit Person und Zeit. Der Begleiter prüft selbst (8.2), sein Socket gehört dem Benutzer des Servers, und er prüft die Benutzerkennung des Gegenübers. | Tests: ohne Freigabe kein Zugriff; Quelle B mit derselben Heimnetz-Adresse wie A ist ohne eigene Bestätigung aus; Formular lehnt `127.0.0.1`, `::ffff:127.0.0.1`, `169.254.169.254` und das Docker-Netz ab; der Begleiter weist Unicast, `224.0.0.251:5353`, `239.255.255.250:1900` und Port 80 ab. Durchsicht: Die Zusatzdatei gibt dem Begleiter weder Schlüssel noch den Konfigurationsordner. |
| K31-S-09 | **Testbetrieb:** Fernsehen läuft im Testbetrieb wie produktiv (5.11, seit dem 14. Dezember 2026); jeder Abruf ist eine Stelle der eigenen Art `live` in `sandboxguard` und wird beurteilt. | `TestSandboxLiveAsInProduction`: Kein Code unter `internal/live` hat einen Schalter für den Testbetrieb oder antwortet `model.ErrSandbox`. `TestSandboxLiveFinderReportsNewSite`: Der Sucher meldet eine neu eingefügte Empfangsstelle ohne Eintrag. Bis zum 14. Dezember 2026 prüften Tests `TestSandboxLive…` die aufgehobene Sonderregel. |
| K31-S-10 | **Ausser Haus:** dieselbe Anmeldung, derselbe Weg, dieselbe Verschlüsselung wie der Rest von SlouchCat. Kein neuer Port, keine eigene Anmeldung für Fernsehen. «Nur im Heimnetz» nach 8.6, im Zweifel gesperrt. | Durchsicht: `compose.yaml` bekommt keinen neuen Port. Test: Anfrage über einen nicht eingetragenen Proxy auf eine Quelle «Nur im Heimnetz»: 404; mit eingetragenem Proxy und Adresse im Heimnetz: erlaubt. |
| K31-S-11 | **ffmpeg liest fremde Ströme.** Die zwei Aufrufe für Fernsehen bekommen: festes Eingangsformat, nur Pipes (`-protocol_whitelist pipe`), keine Daten- und Untertitelspuren, eine **leere Umgebung** (keine Schlüssel des Servers), einen leeren Arbeitsordner, Grenzen für Speicher und offene Dateien, Ende mit dem Server. Ein Absturz beendet nur die Abrufe dieser Form (5.5); die Fehlerausgabe wird gekürzt und gewaschen. | Durchsicht der Argumente. Test: Die Umgebung des Kindprozesses enthält keine Variable des Servers. Test: Absturz der Wandlung lässt Original-Zuschauer unberührt. |
| K31-S-12 | **Verbindungen je Quelle:** ein eigener HTTP-Transport je Quelle; Entzug einer Freigabe oder Entfernen der Quelle schliesst auch ruhende Verbindungen. | Test: Quelle A mit Freigabe hält eine Verbindung offen; Quelle B ohne Freigabe auf dieselbe Adresse wird abgewiesen; nach dem Entzug wird keine ruhende Verbindung wiederverwendet. |
| K31-S-13 | **HLS-Quellen:** Playlist höchstens 1 MiB und 1 000 Segmente, Segment höchstens 32 MB und 30 s Abrufzeit, Nachladen frühestens nach der halben Zieldauer (mindestens 1 s); jedes Segment wird am Inhalt geprüft; jede Adresse aus der Playlist läuft durch K31-S-02; Verschlüsselung heisst «nicht unterstützt» (9.4). | Tabellentest mit solchen Playlists gegen eine Attrappe; der Aufrufzähler bleibt unter der Grenze. |
| K31-S-14 | **Verschlüsselte und kaputte Ströme:** Der Paketprüfer erkennt verschlüsselte Pakete und Zugangsschutz in der Programmtabelle und markiert den Sender; er verwirft Pakete mit falschem Raster oder unmöglichen Längen, statt sie an die Geräte weiterzugeben. | Tabellentest mit solchen Paketen: Sender aus mit Grund; kein fehlerhaftes Paket in der Ausgabe; kein Absturz. |
| K31-S-15 | **Ordner des Pause-Speichers** (seit Paket 11, Abschnitt 12): Der Pfad kommt nur aus der Umgebung (`SLOUCHCAT_LIVE_PAUSE_DIR`), nie aus der Verwaltung. Beim Start und vor jeder neuen Pause prüft der Server: absolut und nicht `/`; weder gleich noch innerhalb noch oberhalb des Konfigurationsordners oder einer Bibliothekswurzel, lexikalisch und nach dem Auflösen von Symlinks (aufgelöst, bevor der Ordner angelegt wird); anlegbar und für den Server beschreibbar. Sonst ist der Speicher «nicht brauchbar», jede Pause wird abgelehnt, und Fernsehen läuft ohne Pause. Der Ordner hat die Rechte 0700, je Pause ein Unterordner `p-<16 Zufallshex>` (0700), Dateien 0600; Zugriff nur über `paths.Open` (`os.Root`, Regel 4). Beim Start löscht der Server nur Einträge `p-*`, nichts anderes in einem Ordner des Betreibers. | `TestOpenRefusesUnsafeFolders` (relativ, `/`, Konfigurationsordner selbst, darin, darüber, ebenso für eine Bibliothekswurzel, Symlink in den Konfigurationsordner, nicht beschreibbar), `TestCheckBeforeEveryPause`, `TestOpenCreatesTheFolderAndRemovesOnlyLeftovers`, `TestSpoolLayoutAndClose` (Rechte, Namen), `TestPauseUnusable`. |
| K31-S-16 | **Inhalt des Pause-Speichers:** Gespeichert wird nur die Ausgabe, die der Player ohnehin bekommt, ab seiner Pause und bis zu ihrem Ende. Dateinamen sind Zähler, Ordnernamen Zufallswerte; kein Sendername, kein Profil, kein Konto, keine Quelladresse in Datei- oder Ordnernamen. Nichts davon steht in der Datenbank. Das Log nennt nur Zahlen und Zustände (interne Sendernummer, Grund, gespeicherte Sekunden, Bytes, Problem-Code), nie den Pfad einer Pause; den Ordner selbst nennt nur die Startzeile der Konfiguration. Am Ende einer Pause und beim Stopp löscht der Server ihren Ordner. | `TestSpoolLayoutAndClose`, `TestPauseLive`, `TestPauseWithoutSignOfLife` (Ordner danach weg); Durchsicht der Logzeilen in `pause.go` und `pause/store.go`. |
| K31-S-17 | **Zugriff auf eine Pause:** `setLivePause` wirkt nur auf den laufenden Abruf oder die Playlist desselben Players (`X-Slouchcat-Player`) auf demselben Sender nach der Rechteprüfung aus 5.8; sonst 404, nie 403. Fremde Pausen sind nicht erreichbar, auch nicht mit geratenem Player-Kopf eines anderen Kontos, weil Pause und Abruf an Sitzung und Player hängen. Eine Pause endet mit ihrer Sitzung, ihrem Konto oder Profil, bei entzogenem Recht und ausgeschaltetem Sender (Nachprüfung, auch zwischen zwei Abrufen) und mit «Beenden» in der Verwaltung. Grenzen gegen Missbrauch: je Konto 4 Pausen, je Player eine, Budget, 2 GiB Rest. | `TestPauseRefusals` (anderer Player, anderer Sender, ohne Recht: 404; 409-Gründe), `TestPauseRightsTaken`, `TestLivePauseRefusal`, Vertragstest (Regel 7). |
| K31-S-18 | **Testbetrieb (Regel 13):** Der Pause-Speicher schreibt nur im eigenen Ordner der Installation und sendet nichts nach aussen. Er steht in `server/internal/sandboxguard/sites.txt` als `file internal/live/pause * inside` («bleibt in der Installation») und läuft im Testbetrieb wie produktiv. Liegt der Ordner in einer Bibliothek, lehnt K31-S-15 ihn ab, also schreibt er nie in einen Medienordner. | `TestSandboxCoversEveryOutwardSite` (Eintrag vorhanden); K31-S-15. |

Was bleibt [A]: ffmpeg läuft unter demselben Benutzer wie der Server und könnte bei einer Lücke in seinem Leser
dessen Dateien lesen. Das gilt heute schon für jede Datei der Bibliothek und jeden Radiostrom. Eine weitergehende
Abschottung (etwa Landlock) beträfe alle ffmpeg-Aufrufe und ist ein eigenes Vorhaben, kein Teil dieses Konzepts.

Geschwindigkeit ist nirgends gegen Sicherheit getauscht: Die Rechteprüfung beim Wechsel liest aus dem
Arbeitsspeicher und kostet keine messbare Zeit [A].

## 16. Geschätzter Ressourcenbedarf

Alles gerechnet oder angenommen [A], nichts gemessen. Rechenbeispiel: HD-Sender mit 8 Mbit/s.

| Posten | Bedarf | Rechenweg |
|---|---|---|
| Arbeitsspeicher je warmem Sender | etwa 8 MB; UHD mit 20 Mbit/s etwa 20 MB; Grenze 32 MB | 8 s × Bitrate |
| 10 warme HD-Sender | etwa 90 MB | 10 × 8 MB plus Verwaltung |
| Form «Kompatibel» je Sender | etwa 14 MB (zweiter Ring und Segmentfenster) plus 40 bis 80 MB für ffmpeg | Bild kopiert, Ton kodiert |
| Rechenzeit Durchreichen | 0,5 bis 2 % eines Kerns je Sender mit einem Zuschauer | 1 MB/s lesen, prüfen, schreiben |
| Rechenzeit «Kompatibel» | 1 bis 4 % eines Kerns je Sender | Ton dekodieren und als AAC kodieren |
| Rechenzeit Bild-Umwandlung ([O] 21.3) | mit Hardware 0,1 bis 0,3 Kern plus Grafikanteil; ohne 1,5 bis 3 Kerne je Sender | 1080i zu 720p50 H.264 |
| Netz je warmem Sender | seine Bitrate am Anschluss; 10 Sender = 80 Mbit/s | bei Multicast im Heimnetz, bei Xtream aus dem Internet |
| Netz je Zuschauer | die Bitrate des Senders, plus einmal 0,5 bis 1,5 MB Stoss beim Wechsel | ausser Haus im Upload des Heimanschlusses |
| Datenbank | einige zehntausend Zeilen Programmdaten; dazu wenige Zeilen Schauzeit je Profil und Tag | 250 Sender × 2 Tage × etwa 40 Sendungen |
| Platte im Server | ohne Pause nichts für Ströme; Logos im Zwischenspeicher. Je Pause (Abschnitt 12) die Datenrate des Senders mal die Pausendauer, höchstens bis Höchstdauer und Budget: bei 30 min und 8 Mbit/s etwa 1,8 GB | 8 Mbit/s ≈ 60 MB je Minute; Budget Vorgabe 10 GiB, dazu 2 GiB Rest im Dateisystem |
| Schreiben und Lesen je Pause | bei 8 Mbit/s rund 1 MB/s schreiben, im Zustand `behind` dazu rund 1 MB/s lesen | ein Abzweig je pausierendem Player; zwei Pausen desselben Senders schreiben zweimal |
| Gerät in der Pause | nichts: Das Gerät lädt in der Pause nicht (seit Paket 11; vorher Android bis 1,8 GB, Browser rund 100 MB) | |

Grenzen (K31-N-10): Empfangsplätze je Zugang, warme Sender ohne Zuschauer insgesamt (Vorgabe 8), gleichzeitige
Wandlungen (Vorgabe 4). An jeder Grenze steht eine klare Meldung. Die Wandlungen laufen mit niedriger Priorität
und neben den Transcoding-Plätzen der Bibliothek; auf einem schwachen Gerät teilen sie sich dieselben Kerne
(Risiko R-14). Ist Fernsehen nicht eingerichtet, verbraucht es nichts.

## 17. Performance-Ziele

### 17.1 Ziele

Alle Werte sind Ziele [Z]. Sie sind nicht gemessen und nicht als Grenzwerte freigegeben [M 23].

| Kennzahl | Ziel [Z] | Einschätzung [A] |
|---|---|---|
| Warmer Wechsel, Android TV, Heimnetz | unter 300 ms | Erreichbar, wenn der Decoder über den Wechsel bleibt und das Gerät am Kabel hängt (Rechnung 6.1: 80 bis 400 ms). Auf schwachen Geräten und mit neuem Decoder eher 150 bis 400 ms. Ein Ziel, keine Zusage |
| Warmer Wechsel im Alltag (Android, WLAN) | unter 500 ms | Realistisch |
| Warmer Wechsel im Browser | unter 500 ms, wenn die Wandlung für den Sender läuft; sonst unter 1,2 s | Beim Blättern auf Multicast-Quellen läuft sie für die Nachbarn mit; bei einem Sprung auf einen beliebigen Sender startet sie erst |
| Kalter Start, Multicast, GOP bis 1 s | um 1 s | Im Mittel 0,8 bis 1,5 s. «Unter 1 s» ist nur in günstigen Fällen erreichbar, weil im Mittel eine halbe GOP abgewartet werden muss |
| Kalter Start, Xtream und HTTP | unter 2,5 s | «Unter 1 s» ist hier **nicht** realistisch: Verbindungsaufbau und Anmeldung liegen beim Anbieter. Vergleichbar mit schnellen IPTV-Playern, denn die haben denselben Weg |
| Zusatzverzug des Servers beim warmen Wechsel | unter 20 ms | Speicherzugriffe und ein Schreibvorgang |
| Ton nach dem ersten Bild | unter 100 ms | bestimmt das Gerät |
| Rückstand hinter der Sendekante | 1 bis 3 s bei GOP 1 s; bis eine GOP plus 1 s bei längerer GOP; HLS-Quellen zusätzlich eine bis drei Zieldauern | Startpunkt plus Startpuffer; gewollter Preis für den schnellen Start. Gehalten durch die Regel aus 11.1 |
| Warmer Wechsel ausser Haus | unter 1 s | zusätzlich Laufzeit und Bandbreite der Strecke; ohne HTTP/2 ein Verbindungsaufbau je Wechsel |

Zu den Ausgangswerten des Auftrags: **Warm unter 300 ms** ist für den Fernseher ein vertretbares Ziel, für Handy
und Browser eher 500 ms. **Kalt unter 1 s** ist als Regel nicht erreichbar; realistisch ist «um 1 s» bei Multicast
und «unter 2,5 s» bei Anbietern im Internet. Wer kalte Starts vermeiden will, hält bereit (Abschnitt 7).

Was SlouchCat beeinflusst: die Wartezeiten aus 6.3 und, über die Regel in 7.2, wie viele Wechsel warm sind. Was
SlouchCat nicht beeinflusst: Abstand der Einstiegspunkte der Quelle, Antwortzeit des Anbieters, Multicast-Beitritt
im Hausnetz, Decoder-Start und Bildausgabe des Geräts, WLAN und Mobilfunk.

### 17.2 Kennzahlen für später

Sinnvoll, sobald Marco eine Messung beauftragt: Zeit bis zum ersten Bild und bis zum ersten Ton (getrennt nach
warm und kalt, nach Client und Quellenart), Median und 95. Perzentil der Wechselzeit, Anteil warmer Wechsel,
fehlgeschlagene Wechsel, Unterbrechungen je Stunde, Neuverbindungen und Generationen je Sender, Abstand zu Live,
Versatz von Bild und Ton, Rechenzeit, Arbeitsspeicher und Netz je warmem Sender.

### 17.3 Was der Bau dafür nicht tut

Er baut kein Messwerkzeug, keine Messkampagne und keine Messphase vor dem Baubeginn [M]. Die Verwaltung zeigt nur
Betriebszähler, die sie ohnehin braucht: Neuverbindungen, Generationen und Lücken je Sender, belegte Plätze,
Zuschauer; seit Paket 11 je Zuschauer «pausiert» und der Abstand zu Live in ganzen Sekunden, dazu Belegung,
freier Platz und Zahl der Pausen des Pause-Speichers. Nur Zahlen, keine Messreihe.

## 18. Schlanke Teststrategie

Kurze, wiederholbare, automatische Tests nach den vier Stufen aus CLAUDE.md. Keine Langläufe, keine Lasttests,
keine echten Anbieter, keine neue Testumgebung [M 24]. Zeitabhängige Regeln (Nachlauf, Wiederverbinden, Fristen,
Pause) prüfen die Tests mit einer Uhr-Attrappe, nicht in Echtzeit.

| Bereich | Wie geprüft | Nachgestellt durch |
|---|---|---|
| Listen, Xtream, Programmdaten lesen | Tabellentests je Abweichung (9.2, 10.2, 13.2) | Textdateien im Test, erfunden |
| Erkennen der Eingabe | Tabellentest je Art und je Fehlerbild | kleiner HTTP-Server im Test |
| Ring, Einstiegspunkte (auch ohne IDR), Verteilung, langsamer Zuschauer, Generationen, Überlauf der Zeitstempel | Paketweise Tests mit künstlich erzeugten TS-Paketen und einer Uhr-Attrappe | Go-Test, wenige Sekunden Strom aus dem vorhandenen Generator für Testmedien |
| Empfangsplätze, Vorrang, Zappen, Aufräumen | Zustandstests: Folgen von Zuschauer kommt, geht, wechselt, zwei Quellen eines Zugangs, Neustart; Zähler am Ende | Anbieter-Attrappe, die Verbindungen zählt |
| Xtream-Verhalten | Attrappe eines Panels mit Limit, Fehlertexten, Weiterleitung | Go-Test |
| Multicast | Begleiter und Socket-Übergabe gegen die Loopback-Schnittstelle, wo die CI es zulässt; sonst die Prüfregeln des Begleiters mit einer Attrappe | Go-Test |
| Sicherheit | Tests aus Abschnitt 15 | nachgestelltes Gegenüber |
| Rechte | Vertragstest je Operation (Regel 7), Profil ohne Recht bekommt 404 | vorhandenes Muster |
| Testbetrieb | `TestSandboxLiveAsInProduction`, `TestSandboxLiveFinderReportsNewSite` (Regel 13, 5.11) | vorhandenes Muster |
| Web | Playwright-Tastaturtest je neuer Seite (Regel 8) gegen einen kurzen künstlichen Strom | vorhandenes Muster |
| Android | Oberflächentest je Seite; Pause über `setLivePause` mit Uhr-Attrappe im Controller (seit Paket 11; der Unit-Test des Pause-Speichers im Gerät entfällt mit ihm) | vorhandenes Muster |
| Pause im Server | Zustandstests mit Uhr-Attrappe und künstlichem Strom (12.3); Ordnerregeln, Budget und Rest im Paket `live/pause` mit Ordnern in `t.TempDir()` | Go-Test |
| Bestehendes | die vorhandenen Suiten bleiben grün (K31-N-09) | `task ci` vor dem PR |

Echte Sender und echte Geräte sieht Fernsehen erst bei Marcos Abnahme, zuerst auf dev, dann am Kandidaten auf test
(Stufe 4 der bestehenden Arbeitsweise). Beide laufen im Testbetrieb, und Fernsehen läuft dort wie produktiv
(5.11, seit dem 14. Dezember 2026); ein Empfang belegt beim Anbieter einen Platz des Haushalts. Das ist die Abnahme des fertigen Pakets, keine Messphase. Dieses Konzept
verlangt von Marco weder Messungen noch Geräte noch Zugangsdaten.

## 19. Risiken und bekannte Einschränkungen

### 19.1 Risiken

| # | Risiko | Wirkung | Antwort |
|---|---|---|---|
| R-1 | Zeitangaben sind Schätzungen | Ziele in 17.1 werden auf einzelnen Geräten verfehlt | Ziele sind als Ziele gekennzeichnet; die Stellschrauben (Startpunkt, Startpuffer, Nachlauf) sind Einstellungen |
| R-2 | Quellen mit häufigen Brüchen (Formatwechsel, Zeitsprünge, Werbefenster in HLS) | viele Neuabrufe, kurze Bildstopps; die Wandlung startet jedes Mal neu | Generation nur bei echtem Wechsel (5.7); Zähler «unruhige Quelle»; Ausweichweg D aus 4.3 bleibt beschrieben |
| R-3 | Der Decoder bleibt beim Wechsel nicht erhalten | warmer Wechsel auf dem Fernseher eher 150 bis 400 ms | Einstellungen aus 11.2; mehr kann die App nicht tun |
| R-4 | ffmpeg startet langsamer als angenommen | Browser-Wechsel auf einen neuen Sender über 1,2 s | Wandlung für Nachbarn mitlaufen lassen (5.5); Nachlauf verlängern |
| R-5 | Anbieter zählen Verbindungen verzögert oder verdrängen statt abzuweisen | Fehler beim Wechsel bei einem Platz | gelernte Sperrzeit (5.6), klare Meldung; Restrisiko einer Sperre durch den Anbieter liegt beim Zugang |
| R-6 | Multicast im Hausnetz (IGMP, Bridge, mehrere Schnittstellen) | Empfang bricht ab oder kommt nicht an | Fehlerbilder mit Hinweisen (8.5), Schritt in der Anleitung; zu lösen ausserhalb von SlouchCat |
| R-7 | Zeilensprung im Browser und auf Handys | Kammstreifen | [O] 21.3 |
| R-8 | Ausser Haus: Upload des Anschlusses, Mobilfunk, feste Bitrate | Aussetzer unterwegs | ehrlicher Hinweis mit der Bitrate |
| R-9 | Reverse Proxy puffert oder trennt lange Antworten | Bild startet spät oder bricht ab | Kopfzeile `X-Accel-Buffering: no`, Lebenszeichen jede Sekunde (5.4); Hinweise in der Anleitung für Nginx Proxy Manager, Caddy, Traefik |
| R-10 | Cloudflare-Proxy vor der Installation | Die Bedingungen der Tarife ohne Enterprise schliessen Video über das normale CDN aus [D Q19] | Hinweis in Verwaltung und Anleitung. Die Entscheidung liegt beim Betreiber; siehe 19.2 |
| R-11 | Anbieterbedingungen (TV7: «innerhalb des Init7-Netzes») | Nutzung unterwegs kann den Bedingungen widersprechen | [O] 21.4; Verantwortung beim Betreiber |
| R-12 | Pause am Handy im Hintergrund, im Browser, auf dem iPhone | Pause kürzer als erwartet | seit Paket 11 über den Server: Die Pause hält 90 s ohne Lebenszeichen, das Gerät speichert nichts (12.3). Vorher klar benanntes Verhalten des Gerätespeichers; [O] 21.2 |
| R-13 | Der Paketleser erkennt Einstiegspunkte bei ungewöhnlichen Kodierungen nicht | Start mit Bildfehlern oder spät | Regel aus 5.4 mit Rückfall; Zähler je Sender; «Sender prüfen» |
| R-14 | Wandlungen laufen neben den Transcoding-Plätzen der Bibliothek | auf schwachen Geräten bremsen sich Fernsehen im Browser und ein Film mit Umwandlung gegenseitig | eigene Grenze, niedrige Priorität; die Bibliothek wird nie verdrängt |
| R-15 | Die Übergabe des Sockets vom Begleiter an den Server verhält sich in einer Umgebung anders als dokumentiert | Multicast über den Begleiter geht dort nicht | Rückfall: Der Begleiter reicht die Daten selbst durch (gleiche Zusatzdatei, mehr Code); oder Server im Host-Netz (21.1) |
| R-16 | Uhren von Gerät und Sender laufen auseinander | Stocken oder wachsender Abstand zu Live nach Stunden | Regel aus 11.1 |
| R-17 | Pause-Ordner langsam (Netzlaufwerk), zu klein (tmpfs) oder voll | Der Abzweig fällt aus dem Ring (8 s) oder erreicht den Rest von 2 GiB; die Pause ist früh «voll» | Ordner aus der Umgebung, Prüfung beim Start, Meldung «voll» mit Abspielen des Gespeicherten (12.3); Hinweise in der Installationsanleitung |
| R-18 | Ein pausierender Zuschauer hält Empfangsplatz und Wandlung | Auf Zugängen mit wenigen Plätzen kann eine lange Pause andere aussperren; im Browser läuft eine Wandlung (auch mit neu kodiertem Bild) weiter | gewollt (Abzweig bleibt Zuschauer, ADR 0060); Höchstdauer begrenzt es, «voll» gibt beides frei |

### 19.2 Bekannte Einschränkungen

- Sender von Zugängen mit einem einzigen Empfangsplatz starten immer kalt (7.3).
- Kein Browser spielt das Original; jeder Browser-Zuschauer braucht die Form «Kompatibel». 5.1-Ton gibt es im
  Browser nicht (AAC Stereo).
- Bis Paket 9 ([O] 21.3) spielen Browser keine Sender mit MPEG-2-Bild und HEVC nur, wo der Browser es kann.
  Seit Paket 9 gilt das nur noch, wo der Server keinen H.264-Encoder hat.
- Die Fassung mit neu kodiertem Bild ist an keiner echten Quelle und auf keiner Hardware gemessen (20.2, Paket 9).
- Eine Bitrate je Sender; keine Anpassung an die Leitung.
- Die Pause im Browser war bis Paket 11 kurz (21.2). Seit Paket 11 hält sie wie auf Android bis zur Höchstdauer
  (Vorgabe 30 min), mit dem Speicher im Server (Abschnitt 12).
- Eine Pause belegt Empfangsplatz und gegebenenfalls Wandlung bis zu ihrem Ende oder bis «voll» (R-18). Zwei
  Pausen desselben Senders teilen keinen Speicher.
- Kein Spulen in der Pause; keine Untertitel und kein Teletext in der ersten Fassung; Tonspurwahl nur in den
  Android-Apps.
- HLS-Quellen: weiter hinter Live, keine getrennten Tonspuren, keine Verschlüsselung.
- Multicast braucht die Zusatzdatei und ein Hausnetz, das Multicast bis zum Host bringt.
- Programmdaten für TV7 muss der Administrator selbst beibringen (8.6).
- Fernsehen läuft im Testbetrieb wie produktiv (5.11): Test und dev nutzen die Zugangsdaten von produktiv, und
  ein Empfang dort belegt beim Anbieter einen Platz des Haushalts. Bei ein bis zwei Plätzen kann das den Haushalt
  aussperren.
- **Ausser Haus über einen fremden Proxy:** Wer die Installation über einen Dienst wie Cloudflare veröffentlicht,
  schickt jeden Fernsehstrom durch diesen Dienst. Dessen Bedingungen können das ausschliessen (R-10). SlouchCat
  baut kein eigenes VPN und ändert kein Netz [M 21]. Dem Betreiber bleiben Wege ausserhalb von SlouchCat: ein
  Name ohne zwischengeschalteten Proxy, oder ein eigener Tunnel. Greifen auch die Geräte zu Hause über den
  öffentlichen Namen zu, gelten sie als «ausser Haus» (8.6) und gehen ebenfalls durch den fremden Dienst; ein
  lokaler Namenseintrag im Heimnetz behebt beides. Die Anleitung beschreibt es.

### 19.3 Annahmen, die nicht praktisch geprüft sind

1. Alle Zeiten in 6.1, 6.2 und 17.1.
2. Ein Startpunkt mit 0,5 s Strom dahinter füllt den Startpuffer in einem Stoss; 300 ms Startpuffer genügen in Media3.
3. Media3 behält den Decoder beim Senderwechsel, wenn das Format gleich bleibt und der Vordergrundmodus an ist.
4. ffmpeg liefert aus dem ganzen Ring in 0,3 bis 0,8 s die ersten Segmente.
5. hls.js startet mit sechs kurzen Segmenten im Fenster so schnell wie in 6.1 gerechnet.
6. Fernseher entflechten Zeilensprung selbst; Handys tun es ausreichend.
7. Welche Android-Geräte MP2, AC-3, E-AC-3 und MPEG-2 dekodieren (das Gerät meldet es; die Verteilung ist unbekannt).
8. Ein Anbieter-Limit lässt sich mit gelernter Sperrzeit sauber einhalten.
9. Der Begleiter tritt im Host-Netz ohne besondere Rechte bei, und der übergebene Socket empfängt im Server, auch
   bei Docker in einem LXC-Container.
10. ~~Der Cache-Ordner der App trägt eine Pause von 30 min auf üblichen Geräten; der Browser hält rund 100 MB.~~
    Entfällt mit Paket 11 (der Speicher liegt im Server).
11. Rechenzeit und Speicher aus Abschnitt 16.
12. Typische Abstände der Einstiegspunkte (um 1 s) bei den Sendern, die Marco schaut.
13. Das Abspieltempo lässt sich in Media3 im Band aus 11.1 regeln, ohne dass man es hört.
14. Pause über den Server (Paket 11): Der Plattendurchsatz für mehrere gleichzeitige Pausen (je rund 1 MB/s
    schreiben bei 8 Mbit/s, im Zustand `behind` ebenso viel lesen) reicht auf `/cache`; nicht gemessen, und das
    Messverbot des Auftrags gilt weiter.
15. hls.js setzt nach `stopLoad` und `startLoad` am nächsten Segment fort, wenn die Playlist fortlaufend
    nummeriert ist, und springt nicht selbst zur Sendekante.
16. Media3 liest in der Pause die Füllpakete weiter, ohne Frist und ohne dass sein Vorrat wächst (der Bestand
    nutzt dasselbe beim Ausfall einer Quelle, 5.7), und spielt den Speicher im Zustand `behind` wie einen
    Live-Strom.
17. Kein echtes Gerät, kein echter Browser und keine echte Platte hat die Pause über den Server gesehen; belegt
    sind nur die Tests aus 12.3 gegen Attrappen. Alle Werte der Pause (Lebenszeichen 30 s, Ende nach 90 s, 2 s
    Vorlauf, Stücke von 8 MiB, 2 GiB Rest, 4 Pausen je Konto, Vorgaben 30 min und 10 GiB) sind Festlegungen ohne
    Messung.

Jede dieser Annahmen klärt sich im zugehörigen Arbeitspaket am fertigen Stück oder bei Marcos Abnahme. Keine ist
eine Voraussetzung für den Baubeginn.

## 20. Entwicklungsplan

Acht Pakete. Jedes ist ein eigener Zweig mit PR, endet mit etwas, das man benutzen und prüfen kann, und geht vor
dem Merge auf dev. Der Kern kommt zuerst; es gibt **keine** vorgeschaltete Mess-, Versuchs- oder Prototypenphase
[M 28]. Vertragsänderungen sind additiv.

| # | Paket | Ergebnis | Prüfung |
|---|---|---|---|
| 1 | **Kern: ein Sender auf dem Fernseher.** Dienst `live` mit Empfänger (HTTP-TS), Paketprüfer, Ring, Verteilung, Generationen, Lebenszeichen, Erholung. Strom-Endpunkt mit Rechteprüfung. Quelle «einzelne Adresse» mit minimalem Formular. Recht je Konto, Profil und Einladung. TV-App: Vollbild-Player mit der Regel «Abstand zu Live». Regeln des Testbetriebs. | Eine HTTP-Adresse spielt in der TV-App; zweiter Zuschauer teilt den Empfang | K31-F-10, F-12, F-16, F-60, F-61, N-02 bis N-06, N-08, N-09, S-01 bis S-04, S-09, S-12, S-14 |
| 2 | **Multicast.** Begleiter und Zusatzdatei, UDP, RTP, SSM, Schnittstellenwahl, Freigaben mit Vorschlag, Fehlerbilder, Anleitung. | Eine Adresse `udp://@…` spielt in der TV-App | K31-F-11, F-30 bis F-33, S-08 |
| 3 | **Liste und Zappen.** M3U (Adresse, Datei), Senderliste, Zappen in TV-App und Handy-App (Tasten, Ziffern, Regel aus 6.4), Empfangsplätze je Zugang, Bereithalten, Nachlauf, Nachbarn. | Eine Liste ist importiert; Blättern ist warm | K31-F-01 bis F-04, F-08, F-13, F-20 bis F-24, F-50, F-51, N-10, S-05, S-07 |
| 4 | **Wandlung und Browser.** Form «Kompatibel» mit beiden Verpackungen, Seiten `/tv` und `/tv/$channelId` mit Tastaturtests, Entscheid der Form je Gerät, Handys ohne Tondecoder. | Fernsehen läuft im Browser und auf Handys ohne Tondecoder | K31-F-15, Zeile Browser in F-10, Web-Teil von F-50, S-11 |
| 5 | **Weitere Quellen.** Xtream (Zugang, Sender, Limit, Robustheit), HLS-Quellen, Erkennung der Eingabe vollständig, Abgleich nach Zeitplan mit Schutzregel. | Alle Quellenarten des Auftrags laufen | K31-F-05 bis F-07, S-13 |
| 6 | **Programmdaten.** Laden, Zuordnen, Jetzt/Danach, Programmführer in drei Clients, Reiter «Programmdaten». | Einblendung und Raster zeigen das Programm | K31-F-40 bis F-44, N-07, S-06 |
| 7 | **Pause.** Pause-Speicher in Android, Pause im Browser, Fortsetzen, Live, alle Fälle aus 12.2 (damalige Fassung). Seit dem 15. Dezember 2026 abgelöst durch Paket 11 (Pause über den Server, Abschnitt 12, 20.2). | Pause in drei Clients | K31-F-14 |
| 8 | **Verwaltung und Abschluss.** Übersicht mit Problemen, Sendertabelle, Favoriten, «Nur im Heimnetz», Einstellungen, Installationsanleitung, ADR auf «angenommen», Regeln in CLAUDE.md. | Abnahme des Ganzen | K31-F-52, F-53, S-10, N-01 |
| 9 | Bild-Umwandlung für Browser (Entscheid 21.3), erst nach Abnahme der Pakete 1 bis 8. | Sender mit MPEG-2, Zeilensprung, HEVC im Browser | Zeilen [O] in 11.4 |

Jedes Paket bringt die Verwaltung mit, die es selbst braucht (Paket 1: ein Feld; Paket 3: Senderliste ein/aus).
Paket 8 vervollständigt sie. Ab Paket 1 läuft ein Sender; ab Paket 3 ist es Fernsehen. Paket 1 lässt sich auf dev
mit einer frei zugänglichen Test-Adresse abnehmen (die Einstellung aus 5.11 ist seit dem 14. Dezember 2026
aufgehoben).

### 20.1 Paket 1: Entscheide beim Bau

Beim Bau von Paket 1 (Bauauftrag vom 10. Dezember 2026) hat das Konzept an einigen Stellen nichts oder nichts
Eindeutiges gesagt. Gewählt ist jeweils die kleinste Lösung; nichts davon ist gemessen.

| Thema | Entscheid | Warum |
|---|---|---|
| Migration | Nummer 00101 | 00087 bis 00100 hatte das verworfene Konzept 28 belegt; eine Datenbank, die sie je gesehen hat, soll laut scheitern, nicht still überspringen |
| Schauzeit | Tabelle `live_watch_time` zusätzlich zu den Tabellen aus 5.9, Form wie beim Radio | Abschnitt 14 verlangt die Gutschrift, 5.9 nannte keinen Speicher; die Tabelle des Radios bleibt unberührt |
| Tabellen | Paket 1 legt nur an, was es braucht: Quellen, Sender, Schauzeit und die drei Spalten für das Recht | nichts auf Vorrat |
| Adressen im Heimnetz | werden in Paket 1 abgewiesen, im Formular und beim Verbinden | Freigaben kommen mit Paket 2 |
| «Nur im Heimnetz» | entfällt in Paket 1 | Paket 8 |
| Empfangsplätze | fest 1 je Quelle, ohne Eingabe | die Eingabe kommt mit Paket 3 |
| Nachlauf | 0 in Paket 1 | Bereithalten und Nachlauf kommen mit Paket 3 |
| Halten nach eigenem Ende | Beendet der Server selbst den letzten Abruf (neue Generation, langsamer Zuschauer), hält er den Empfang 2 s für den sofortigen Neuabruf des Geräts. Geht der Zuschauer selbst, endet der Empfang sofort. Bis zum 14. Dezember 2026 entfiel das Halten im Testbetrieb (5.11, Punkt 1); seither gilt es auch dort | sonst öffnete jeder Bruch eine zweite Verbindung beim Anbieter |
| Zähler der Versuche | beginnt erst neu, wenn eine Verbindung 10 s gelaufen ist und einen Einstiegspunkt geliefert hat | eine Quelle, die jedes Mal sofort endet, verbände sich sonst endlos neu (K31-N-05) |
| Testbetrieb | `SLOUCHCAT_SANDBOX_LIVE_SLOTS` galt als Summe über alle Quellen mit Limit. Am 14. Dezember 2026 mit 5.11 aufgehoben: Fernsehen läuft im Testbetrieb wie produktiv | die strengere Lesart von 5.11 |
| Grenzen des Profils | Profile mit Schauzeit- oder Stromgrenze lesen beim Zulassen bis zu zweimal aus der Datenbank; Profile ohne Grenze nie | die Grenzen liegen nur dort; ein Spiegel im Speicher wäre mehr Bau, als Paket 1 trägt. Abweichung von K31-N-02 für diese Profile |
| Ohne Sitzung | antwortet die vorhandene Anmeldeprüfung wie überall (401); die Regel «404» aus 5.8 gilt ab dem Recht von Konto und Profil | bestehendes Verhalten bleibt |
| Verschlüsselter Sender | Empfang endet, die Quelle zeigt das Problem «verschlüsselt», Zuschauer bekommen «kein Signal» | das Ein und Aus je Sender kommt mit Paket 3 |
| Gerät: endgültige Antworten | 401, 403, 404, jedes 409 ausser «Plätze belegt» und jede andere Antwort 4xx beenden sofort; ebenso ein Strom, den das Gerät nicht entschlüsseln kann (Decoder, Verpackung), mit der Meldung «lässt sich auf diesem Gerät nicht abspielen» ohne «Nochmals». Nur «Plätze belegt», «kein Signal», Netzfehler, Antworten 5xx und das Ende des Stroms folgen der Versuchsfolge. Die Meldung kommt 60 s, nachdem das Bild ging, und beendet einen noch offenen Versuch. Die Folge beginnt erst neu, wenn das Bild 10 s gehalten hat | erneutes Fragen ändert diese Antworten nicht; eine Quelle, die jedes Mal sofort endet, liefe sonst in einer engen Schleife |
| Abstand zu Live | Ziel 1000 ms Vorrat, Ruheband ±250 ms, Tempo 0,97 bis 1,03; Neuabruf höchstens einmal je Minute; bei festem Tempo ab 2 s über dem Ziel. Massgebend ist der kleinste Vorrat der letzten 5 Prüfungen; solange der Player angehalten oder stumm gestellt ist, ruht die Regel | 11.1 nannte kein Ziel; Einstellungen im Code. Quellen, die in Schüben liefern, schaukelten das Tempo sonst auf |
| Weg zum Sender | Eintrag «Fernsehen» in der Leiste der TV-App vor «Radio», nur mit Recht; er spielt den ersten Sender | Senderliste und Zappen kommen mit Paket 3 |
| Radio in der TV-App | Startet Fernsehen, stoppt das Radio, wie beim Film | 11.1; zwei kleine Änderungen am Ton-Feature der TV-App, sonst ist das Radio unberührt |
| Gerät im Hintergrund | Verlässt die App den Vordergrund (Home, anderer HDMI-Eingang, Bildschirm weg), endet der Abruf und die Decoder werden freigegeben; ein Abruf beginnt nie im Hintergrund. Bei der Rückkehr startet der Sender neu, ausser es steht eine Meldung ohne «Nochmals» | 11.1: Verlassen beendet den Abruf. Sonst liefe der Strom hinter dem Startbildschirm oder am anderen Eingang weiter, belegte den Platz und zählte Schauzeit |
| Abgelehnte Anmeldung | Nach «Anmeldung abgelehnt» öffnet der Server keine Verbindung mehr, bis die Quelle in der Verwaltung neu gespeichert wird oder der Server neu startet; Zuschauer bekommen «kein Signal» | K31-N-05: gar kein neuer Versuch. Sonst löste jeder Neuabruf des Geräts eine Anmeldung aus |
| «Kein MPEG-TS», «verschlüsselt» | 60 s kein neuer Versuch, dann einer | eine vorübergehende Fehlerseite des Anbieters soll den Sender nicht für immer sperren |
| Verbindung ohne brauchbare Daten | 10 s ohne ein Paket, das die Prüfung besteht (nur Füllpakete, Müll), gelten als Abbruch; es folgt die Erholung aus 5.7 | sonst bliebe das Standbild ohne Meldung stehen und der Platz belegt |
| Abrufe je Sitzung | höchstens 4 gleichzeitig; ein fünfter beendet den ältesten derselben Sitzung | Schutz vor Überlast ohne neue Antwort; die Regel je Player und das 429 aus 6.4 kommen mit Paket 3 |
| Schauzeit bei Schüben | Eine Lücke zwischen zwei Datenstücken zählt mit höchstens 1 s | Quellen, die in Schüben liefern, schrieben sonst keine Schauzeit gut; echte Stille zählt weiterhin fast nichts |
| Gleichzeitiger Start an der Stromgrenze | Starten zwei Geräte im selben Augenblick an der Grenze, können beide abgewiesen werden; überschritten wird die Grenze nie | die Prüfung zählt den eigenen Abruf vor dem Lesen mit |
| Globale IPv6-Adressen des Heimnetzes | gelten erst mit Paket 2 als lokal (K31-S-02, letzter Satz) | der Server im Brückennetz des Containers kennt die Netze des Heimnetzes nicht, der Begleiter schon. Bis dahin kann die Weiterleitung eines Anbieters einen blinden Abruf an eine solche Adresse auslösen; Antworten sieht niemand ausser als Problemklasse in der Verwaltung |
| Beförderung zum Administrator | ändert das Recht «Fernsehen» nicht | Abschnitt 14 legt nur den Stand beim Anlegen fest |
| Schalter im Profilformular | ist gesperrt, wenn das Konto das Recht nicht hat; die Sitzung trägt dafür das Recht des Kontos (`Account.liveTv`) | sonst zeigte das Formular «an», obwohl nichts spielt |
| Sitzungen widerrufen | Passwortwechsel, Herabstufen, neues Koppeln desselben Geräts und das Entfernen eines Geräts beenden die Fernsehströme genau der widerrufenen Sitzungen sofort | Abschnitt 14 und K31-S-04; ohne das liefe der Strom bis zur Nachprüfung nach 60 s weiter |
| Herunterfahren | Der Dienst beendet die Zuschauer, sobald der Webserver herunterfährt, und schreibt die Schauzeit | Abrufe enden nie von selbst und hielten das Herunterfahren sonst bis zur Frist auf |

### 20.2 Pakete 2 bis 8: Entscheide beim Bau

Die Pakete 2 bis 8 sind in einem Zug gebaut (Marcos Auftrag vom 11. Dezember 2026: alles fertig bauen, auf dev
zeigen, CI erst nach seiner Freigabe). Auch hier hat das Konzept an Stellen nichts oder nichts Eindeutiges
gesagt. Gewählt ist jeweils die kleinste Lösung; nichts davon ist gemessen. Die Punkte aus 20.1, die ein späteres
Paket nannten, sind hier aufgelöst. Weicht der Bau von einem früheren Abschnitt ab, steht «Abweichung von …» mit
dem, was dort stand.

**Paket 2: Multicast und Freigaben**

| Thema | Entscheid | Warum |
|---|---|---|
| Begleiter | Unterbefehl `slouchcat multicast` im selben Image, gestartet von `deploy/compose.multicast.yaml`. Socket `multicast.sock` im Host-Ordner `./multicast`, Rechte 0600, nur ein Gegenüber mit derselben Benutzernummer (`SO_PEERCRED`). Der Server findet ihn über `SLOUCHCAT_MULTICAST_SOCKET`; der Begleiter nimmt seine Schnittstellen aus `SLOUCHCAT_MULTICAST_INTERFACES`, leer heisst die mit der Standardroute. Je Anfrage eine JSON-Zeile, bei `join` mit dem Socket als `SCM_RIGHTS` | 8.2; die Einzelheiten stehen im Nachtrag zu ADR 0059 |
| Tests ohne Beitritt | Kein Test tritt einer echten Gruppe bei. Die Prüfregeln des Begleiters sind Tabellentests; die Übergabe läuft über ein `socketpair` mit einem Beitreter, der einen UDP-Socket auf 127.0.0.1 öffnet | ein echter Beitritt braucht ein Hausnetz mit Multicast |
| Schnittstelle | Der Administrator wählt sie bei der Freigabe; vorgeschlagen ist die Schnittstelle der Standardroute des Begleiters. **Abweichung von 8.3:** Dort probiert die Prüfung beim Hinzufügen jede erlaubte Schnittstelle aus und schlägt die vor, auf der Daten ankommen | jeder Probelauf wäre ein Empfang mehr; die Wahl steht wie in 8.3 in der Freigabe |
| Genaue Freigabe | Freigegeben sind Schema, IP, Port und Pfad; bei HLS die Playlist und der Ordner ihrer Segmente (bis zum letzten `/`). Der Wähler jeder Quelle (`netguard.RefuseLocalUnless`) prüft jede Verbindung an der aufgelösten Adresse; den Pfad nimmt er aus dem Abruf. Ein Transport mit einer Freigabe im Heimnetz hält keine ruhenden Verbindungen | sonst diente eine offene Verbindung einem anderen Pfad auf demselben Gerät (K31-S-12) |
| Nie freigebbar | Loopback, Link-local samt `169.254.169.254`, unbestimmte Adressen, IPv4 in IPv6 vereinheitlicht; dazu die Netze jeder eigenen Schnittstelle des Server-Containers, beim Start einmal gelesen | 8.4; die eigenen Netze sind das Docker-Netz samt Updater-Begleiter |
| Adresse im Heimnetz vor der Freigabe | wird nicht abgerufen. Prüfen und Anlegen antworten mit der Art «einzelner Strom» und dem Vorschlag für das Heimnetz. Eine Senderliste auf einem Gerät im Heimnetz lädt der Administrator als Datei hoch | ein Abruf vor der Freigabe wäre genau der Zugriff, den erst die Freigabe erlaubt |
| Prüfung nach der Freigabe | Nach einer Multicast-Freigabe empfängt der Server den ersten Sender ohne Zuschauer kurz über einen Platz, damit die Verwaltung ein Fehlerbild aus 8.5 nennen kann, seit dem 14. Dezember 2026 auch im Testbetrieb | 8.5; 5.11 aufgehoben |
| Fehlerbilder | Probleme `companion_missing`, `no_multicast_data`, `multicast_stopped`, `some_groups_silent`; ohne Freigabe `grant_missing`, nach einer neuen Auflösung des Namens `address_changed`. **Geändert mit [Konzept 33](../33-multicast-begleiter-einschalten.md):** Der Hinweis zu `companion_missing` heisst nicht mehr «Zusatzdatei einrichten», sondern «Begleiter einschalten» in der Verwaltung, sonst von Hand | 8.4, 8.5; SlouchCat ändert am Netz nichts |
| Globale IPv6 des Heimnetzes | Der Begleiter meldet auf Anfrage die globalen IPv6-Präfixe seiner Schnittstellen; der Server zählt sie zum Heimnetz, beim Schutz wie bei «Nur im Heimnetz». Ohne Begleiter bleibt es beim Stand von 20.1 | löst den Punkt aus 20.1 |
| Update | Der Updater-Begleiter startet wie bisher nur den Dienst `slouchcat` neu (`--no-deps`). Der Multicast-Begleiter läuft im alten Container weiter, bis jemand `docker compose up -d` ausführt. **Geändert mit [Konzept 33](../33-multicast-begleiter-einschalten.md), Abschnitt 3.5:** Das Update erstellt einen eingeschalteten Multicast-Begleiter nach dem gesunden Start des Servers neu | damals: der Updater bleibt unverändert; die Anleitung sagt es. Seit Konzept 33 kennt er den Dienst `multicast` (Nachtrag zu ADR 0024) |

**Paket 3: Verwaltung und Zappen**

| Thema | Entscheid | Warum |
|---|---|---|
| Empfangsplätze | gehören einem Zugang: Host (klein, mit Port) plus Benutzer aus den Benutzerangaben der Adresse, dem Query `username` oder `user` oder dem Xtream-Benutzer. Nur im Speicher. Vorgaben: HTTP und HLS 1, Multicast 8, Xtream `max_connections` (senken ja, erhöhen nein). «Teilt Plätze mit» ist eine Spalte der Quelle; es gilt die kleinste Zahl der Quellen eines Zugangs | löst «Empfangsplätze» aus 20.1; 5.6 |
| Abweisung wegen Limit | erkennt der Server an 429, 458, 509 und 503. Dann Sperrzeit 1 s, je weitere Abweisung doppelt, höchstens 30 s, gespeichert und je Quelle änderbar. 401 und 403 bleiben «Anmeldung abgelehnt» | 5.6 nennt keine Antworten; diese vier benutzen Anbieter für ein Limit |
| Nachlauf | Vorgabe 60 s, einstellbar von 0 bis 300 s. Zugänge mit einem Platz haben keinen Nachlauf und kein Bereithalten (7.3). Das Halten von 2 s aus 20.1 bleibt; ein längerer Nachlauf deckt es. Im Testbetrieb gilt seit dem 14. Dezember 2026 dasselbe (vorher beides 0) | löst «Nachlauf» aus 20.1 |
| Einstellungen | Nachlauf, Grenze warmer Sender (Vorgabe 8), Grenze der Wandlungen und Netze des Heimnetzes liegen in der vorhandenen Tabelle `settings` (`live.*`); der Datenweg liest nur den Spiegel im Speicher | 5.9 nennt dafür keinen Ort; keine neue Tabelle |
| Abrufe je Player | Kopf `X-Slouchcat-Player` (1 bis 64 Zeichen `[A-Za-z0-9_-]`): je Player gilt nur der jüngste Abruf, ab dem 21. Abruf in 10 s antwortet der Server 429 `live_too_many_requests`. Ohne Kopf oder mit ungültigem Wert gilt die Sitzung als ein Player. Die Grenze 4 je Sitzung aus 20.1 bleibt. Das Gerät behandelt 429 wie 5xx | löst «Abrufe je Sitzung» aus 20.1; 6.4, K31-S-07 |
| Weg zum Sender | «Fernsehen» spielt den zuletzt auf diesem Gerät geschauten Sender, sonst den mit der kleinsten Nummer. OK oder Links öffnet die Liste über dem Bild | löst «Weg zum Sender» aus 20.1; die 2 Drucke aus 11.5 |
| Zapp-Ruhe | 0,4 s bei Sendern eines knappen Zugangs (`scarce`: höchstens 2 Plätze), in TV-App, Handy-App und Browser fest im Code. **Abweichung von 21.6:** Dort heisst es, alle Vorgaben seien einstellbar | eine Einstellung mehr für einen Wert, den noch niemand gemessen hat |
| Nicht abspielbare Sender | Der Grund steht beim Sender (Spalte `unplayable`), die Verwaltung zeigt ihn, Zuschauer sehen «hier nicht abspielbar». Listeneinträge mit DRM-Angaben kommen mit `drm` und ausgeschaltet. Die 60-s-Regel aus 20.1 bleibt | löst «Verschlüsselter Sender» aus 20.1; die kleinere Lesart von K31-S-14 |
| Nummern | Die Senderliste ist nach Nummer geordnet, nicht mehr nach Name (Paket 1). Nummern sind über alle Quellen eindeutig; neue Sender bekommen die nächste freie. Eine doppelte Nummer antwortet 422 `number_taken`, mehr Bereithalten als Plätze minus eins 422 `keep_warm_exceeds_slots` | 9.3 |
| Nachbarn | Die Android-Apps nennen sie immer (`prev`, `next` am Strom, Nachbarn in der gewählten Gruppe); der Server nimmt sie nur bei Multicast-Quellen an | 7.2, 21.6 |
| Prüfung einer Adresse | Jede Prüfung einer `http(s)`-Adresse belegt einen Platz des Zugangs; höchstens 10 je Minute und Administrator, dann 429; jede steht mit Konto und Ursprung im Log. **Abweichung von 9.1:** Dort geht nur die Prüfung eines Stroms über einen Platz | vor dem Abruf weiss der Server nicht, ob die Adresse ein Strom ist (K31-S-03) |
| Liste als Datei | `createLiveSourceFile` und `updateLiveSourceFile`, höchstens 50 MB. Eine Dateiquelle hat keine Adresse und keinen Abgleich; eine neue Fassung wird neu hochgeladen | 9.1, 9.2 |
| Fehlende Sender | bleiben als «fehlt in der Quelle» stehen und werden nach 14 Tagen entfernt; eigene Angaben (Nummer, Gruppe, ein/aus, Bereithalten) überschreibt kein Abgleich | 9.3 |
| Kennung je Listeneintrag | `http-user-agent` und `http-referrer` aus `#EXTVLCOPT` gehen beim ersten Abruf mit; der Referer folgt keiner Weiterleitung | 9.2, K31-S-01 |
| Zähler | Generationen und Einstiege ohne IDR je Sender in der letzten Stunde, nur im Speicher; nach einem Neustart beginnen sie bei 0. «Unruhige Quelle» ab 6 Generationen je Stunde | 5.7 nennt nur «ab einer Schwelle»; die Zahl ist gewählt, nicht gemessen |

**Paket 4: Formen und Browser**

| Thema | Entscheid | Warum |
|---|---|---|
| Fähigkeiten des Geräts | Query `codecs` am Strom (aus `h264`, `hevc`, `mpeg2`, `aac`, `ac3`, `eac3`, `mp2`). Ohne `codecs` oder solange die Formate des Senders unbekannt sind: «Original», wie in Paket 1. Die Formate lernt der Server beim ersten Empfang und speichert sie (`live_channels.formats`) | 5.5 |
| Bild ohne Decoder | 415 `live_not_playable`; der Server wandelt kein Bild (Paket 9). Fehlt nur der Ton und kann das Gerät AAC: «Kompatibel» | 11.4 |
| Eine Kodierung, zwei Verpackungen | ffmpeg schreibt über den Muxer `tee` TS mit AAC nach `pipe:1` und fMP4 nach `pipe:3`. Das TS speist einen zweiten Empfang mit eigenem Ring; aus dem fMP4 entstehen Segmente je Bildgruppe, im Fenster die letzten sechs. Neustart höchstens dreimal je Minute, dann Problem `conversion_failed` | 5.5 |
| Grenzen für ffmpeg | Umgebung leer, eigener leerer Arbeitsordner unter dem Cache, niedrige Priorität. Adressraum 1 GiB und 64 offene Dateien setzt `transcode` direkt nach dem Start (`unix.Prlimit`); ein Fenster von Mikrosekunden davor bleibt | Go gibt einem Kind keine Grenzen beim Start (K31-S-11) |
| Grenze der Wandlungen | Vorgabe 4, einstellbar von 0 bis 16; darüber 409 `live_conversions_busy` | K31-N-10 «klare Meldung» |
| Browser | holt immer HLS in der Form «Kompatibel». Zuschauer ist ein Player, solange er die Playlist in den letzten drei Zieldauern geholt hat; die Schauzeit ist die Summe der ausgelieferten Segmente. Sender mit bekanntem MPEG-2-Bild antworten 415. **Abweichung von 11.4:** Der Browser meldet keine Fähigkeiten; HEVC geht unverändert hinaus, ob der Browser es kann, zeigt erst sein Player | ein zweiter Fähigkeitsweg nur für HEVC wäre Bau für Paket 9 |
| Nachbarn im Browser | Die Playlist nennt keine. Der Server nimmt die Sender vor und nach dem geschauten in der Liste seiner Quelle und hält ihre Wandlung bei Multicast-Quellen warm, innerhalb der Grenze. **Abweichung von 5.8:** Dort nennt das Gerät die Nachbarn | hls.js kennt keine Nachbarn; die Gruppe des Browsers ist dem Server unbekannt |
| Browser-Endpunkte | `x-clients: [app]`. **Abweichung von 5.8:** Dort «keine (nur Web-App)» | Regel 7 verlangt für jede `scoped`-Operation eine Art; die Rechte prüft jede Anfrage |
| e2e ohne Strom | Die Tastaturtests der Seiten laufen gegen Listen aus Dateien und Adressen mit der Endung `.example` und spielen nichts ab; die Strompfade prüfen Go-Tests. **Abweichung von 18:** Dort «gegen einen kurzen künstlichen Strom» | der e2e-Server erreicht eine Attrappe nur über 127.0.0.1, und Loopback ist nie freigebbar |

**Paket 5: Xtream und HLS**

| Thema | Entscheid | Warum |
|---|---|---|
| Passwort | geht nie zurück. Die Prüfung einer Xtream-Adresse liefert nur Server und Benutzer; beim Anlegen mit `asXtream` nimmt der Server das Passwort selbst aus der Adresse. `LiveXtreamState.server` zeigt den gespeicherten Server mit Pfad ohne Zugangsdaten, damit der Bearbeiten-Dialog ihn nicht verliert | K31-S-01, 10.3 |
| Anmeldung | bei Anlegen, auf Knopf und nach einem Fehler; nach «Anmeldung fehlgeschlagen» nie von selbst. Zustand, Ablauf, `max_connections`, `active_cons` (als Hinweis in der Übersicht) und «nur HTTP» stehen an der Quelle | 10.1, 10.2 |
| Xtream im Testbetrieb | Gebaut am 14. Dezember 2026: wie produktiv. `player_api.php` läuft auf die Knöpfe, nach Zeitplan, bei der Prüfung einer Adresse und nach einem abgewiesenen Strom. Bis dahin lief es nur auf Knopfdruck, der Abgleich nach Zeitplan endete «übersprungen» | 5.11 aufgehoben (Marcos Entscheid vom 14. Dezember 2026) |
| Xtream-Server im Heimnetz | wird abgewiesen (`local_not_allowed`); vor der ersten Anmeldung gibt es keinen Weg zur Freigabe | eine Freigabe vor der Anmeldung bräuchte den Vorschlagsweg einer einzelnen Adresse; nicht gebaut |
| HLS-Quelle | erkennt der Server an `.m3u8` im Pfad (einzelne Adresse, Listeneintrag, Xtream-Strom) und sonst am Inhalt: Beginnt die erste Antwort einer HTTP-Adresse mit `#EXTM3U`, liest er sie von da an als HLS (ein zusätzlicher Abruf beim ersten Verbinden). Relative Adressen einer Wiedergabeliste gelten ab der Adresse, die nach Umleitungen geantwortet hat; nachgeladen wird die eingetragene Adresse. Eine Wiedergabeliste im Heimnetz ohne `.m3u8` bekommt keinen Vorschlag für ihren Segmentordner und endet mit «Freigabe fehlt» | Nachtrag vom 14. Dezember 2026 nach der ersten Abnahme: Adressen ohne `.m3u8` endeten mit `not_mpegts`; 9.1 |
| HLS-Empfang | beste Variante, Nachladen frühestens nach der halben Zieldauer, fMP4 über den zweiten ffmpeg-Aufruf (`StartLiveRepack`) zu TS. `EXT-X-KEY` gibt `encrypted_hls`, getrennter Ton `separate_audio`. Jede Adresse geht über den Transport der Quelle mit ihren Freigaben | 5.3, 9.4, K31-S-13 |
| Abgleich nach Zeitplan | Job `live.sources.sync`, täglich zwischen 03:30 und 05:30, Zeitplan einstellbar; Listen per Adresse und Xtream-Zugänge, mit der Schutzregel aus 9.3 | 5.10 |

**Paket 6: Programmdaten**

| Thema | Entscheid | Warum |
|---|---|---|
| Laden | Job `live.epg.load` alle 12 h mit `ETag` und `Last-Modified`. Laden auf Knopf holt die ganze Datei. Seit dem 16. Dezember 2026 lässt sich eine Programmquelle einzeln laden (`refreshLiveEpgSource`, ein Job je Quelle, ein zweiter Druck stellt nichts doppelt an); `LiveEpgSource.load` meldet je Quelle `queued` oder `running` (Marcos Wort: «Ich möchte die EPG Quellen einzeln abrufen können») | eine Zuordnung von Hand braucht Sendungen, die ein 304 nicht brächte |
| Herkunft | eigene XMLTV-Adresse, `url-tvg` einer Liste und `xmltv.php` eines Xtream-Zugangs als abgeleitete Quellen. Eine XMLTV-Datei zum Hochladen gibt es nicht; das ist keine Abweichung, 13.1 nennt keine | 13.1 |
| `xmltv.php` im Testbetrieb | Gebaut am 14. Dezember 2026: wie produktiv, auch im Job `live.epg.load` nach Zeitplan. Bis dahin nur auf Knopf | 5.11 aufgehoben (Marcos Entscheid vom 14. Dezember 2026) |
| Fehlergrund | Ein misslungenes Laden hält seine Klasse (`LiveGuideProblem`: nicht erreichbar, Zeitüberschreitung, Heimnetz ohne Freigabe, Anmeldung, Fehlerantwort, zu gross, unvollständig, keine Programmdaten) und meldet `guide_failed` in der Übersicht. Nur im Speicher: Nach einem Neustart fehlt der Grund bis zum nächsten Laden | gebaut über den Plan hinaus, damit der Reiter «Programmdaten» sagt, was fehlt |
| «Anderer …» | Operation `searchLiveEpgChannels` sucht in allen Kanälen der Programmquellen (Kennung und Anzeigename, ohne Gross/Klein, Satzzeichen, Leerraum), höchstens 50 Treffer | 13.3 Punkt 3; die Kandidaten der Vorschläge allein reichten nicht |
| Programmführer | `getLiveGuide` mit `from` (Vorgabe jetzt; höchstens 168 Stunden voraus seit E-M24, vorher 48) und `hours` (1 bis 24, Vorgabe 4); Beschreibung in der Antwort auf 1 000 Zeichen gekürzt, gespeichert bis 64 KiB; seit Vertrag 1.60.0 `dataUntil` (Beginn der spätesten Sendung der sichtbaren Sender, höchstens jetzt plus 7 Tage) | 11.5, 13.2 |
| Logos | Job `live.logos.fetch` täglich und nach jedem Abgleich: nur Rasterbilder, Masse vor dem Dekodieren geprüft, über `transcode` neu als WebP in der eigenen Form des Logos (längere Seite 256 px, ohne Auffüllen zum Quadrat; seit Paket 13, Nachtrag «Senderlogos in eigener Form») unter `<cacheDir>/images/live/<Sender>/`, versioniert über `logo_hash`. Ohne Freigaben, ohne Platz, ohne Zugangsdaten. Ist der Zwischenspeicher leer, antwortet der Abruf 404, nie mit einem Aufruf nach aussen. Seit dem 16. Dezember 2026 (Marcos Test mit einer Quelle von rund 25 000 Sendern): Der Job arbeitet in Portionen von 100 Logos und stellt den Rest neu an, damit wartende Jobs dazwischen drankommen; vor jedem Logo prüft er, ob der Sender noch eingeschaltet und gelistet ist und noch diese Logo-Adresse hat, sonst überspringt er ihn; Einschalten eines Senders (einzeln und in der Sammelaktion) stellt den Job an | K31-S-05, 10.3 |
| Jetzt und Danach in den Clients | Die Clients führen die Senderliste an Sendungsgrenzen nach; die Android-Apps höchstens einmal je 60 s mit einer Streuung von 0 bis 20 s, nie während eines Wechsels | 11.1 |

**Paket 7: Pause**

**Abgelöst am 15. Dezember 2026 durch Paket 11** (Abschnitt 12, Nachträge unten). Die Tabelle beschreibt den
Stand von Paket 7 mit dem Speicher im Gerät; die Verweise auf 12.1 und 12.2 meinen die damalige Fassung «Lokale
Pause». Mit Paket 11 entfallen der Pause-Speicher in `core/player`, die Grenzen auf Android und im Browser, der
Hinweis zum Mobilfunk und die drei Abweichungen unten.

| Thema | Entscheid | Warum |
|---|---|---|
| Datenweg auf Android | Ein eigener Leser (eine Verbindung je Stück) schreibt in den Pause-Speicher; Media3 öffnet den Strom nicht mehr selbst, sondern spielt die Stücke über `LivePauseDataSource`. Abweisungen (409, 5xx) meldet der Leser als Ereignis | 12.1 |
| Grenzen auf Android | 16 MB im Arbeitsspeicher, dann Dateien zu 8 MB im Cache der App; höchstens 30 min Stromzeit, die Hälfte des freien Kontingents, 500 MB bleiben frei; bei wenig Platz bis 64 MB mit «Kurze Pause: wenig Speicher»; im getakteten Netz höchstens 5 min. Reste löscht die App beim Start. **Abweichung von 12.1 und 21.6:** Die 30 min sind fest im Code, keine Einstellung | die Werte sind die des Konzepts; eine Einstellung kam im Bau nicht vor |
| Handy | Die Pause hält nur, solange die App sichtbar ist; im Hintergrund endet der Abruf und der Speicher wird verworfen | 12.2, erste Fassung |
| TV | Der Bildschirm bleibt in der Pause an | sonst schaltete der Fernseher während einer langen Pause ab |
| Grenzen im Browser | hls.js lädt in der Pause weiter, bis rund 100 MB oder 60 min im Puffer liegen. Als voll gilt der Puffer, wenn er vier Segmente vor der Sendekante stehen bleibt; dann hört der Browser auf zu laden, der Server beendet den Zuschauer, «Fortsetzen» spielt das Gespeicherte und springt danach mit Hinweis zu Live. In der Pause sagt die Seite «Dieser Browser hält die Pause nur kurz.» | 12.1, 12.2, Entscheid 21.2 A |
| Netzunterbruch im Browser | **Abweichung von 12.2:** Dort bleibt das Gespeicherte. Im Browser geht es beim Neuabruf verloren | nicht gebaut; einen eigenen Speicher im Browser hat Entscheid 21.2 (A) ausgeschlossen |
| Hinweis Mobilfunk | **Abweichung von 12.2:** Dort sagt die Einblendung beim Pausieren, wie viel die Pause über Mobilfunk lädt. Weder Browser noch Android-Apps zeigen das; der Text `liveTv.pauseMobileData` ist da, aber ungenutzt. Die Grenze von 5 min im getakteten Netz gilt auf Android | die Bitrate eines Senders kennt kein Client, und `navigator.connection` ist im Browser unzuverlässig |

**Paket 8: Übersicht, Favoriten und «Nur im Heimnetz»**

| Thema | Entscheid | Warum |
|---|---|---|
| Massgebliche Adresse | Die Adresse des Geräts, wie der Server sie nach `SLOUCHCAT_TRUSTED_PROXIES` sieht. Eine Anfrage mit `X-Forwarded-For` oder `Forwarded` von einem nicht eingetragenen Gegenüber gilt als ausser Haus (Problem `untrusted_proxy`) | 8.6, K31-S-10 |
| Vertrauter Proxy ohne Angabe des Geräts | Kommt eine Anfrage von einer eingetragenen Adresse ohne `X-Forwarded-For`, gilt das Gerät als ausser Haus (Problem `proxy_names_no_device`). `Forwarded` (RFC 7239) liest der Server nicht. Folge: Mit `SLOUCHCAT_TRUSTED_PROXIES=private` gelten Geräte, die zu Hause direkt auf den Server zugreifen, als ausser Haus und sehen die Sender «Nur im Heimnetz» nicht. Abhilfe: nur die genaue Adresse des Proxys eintragen. Marco am 11. Dezember 2026 genannt, Antwort offen | zuerst galt ein solches Gerät als zu Hause, und damit jedes Gerät hinter einem Proxy, der die Kette nicht setzt; im Zweifel gesperrt |
| Meldung in der Übersicht | Beide Proxy-Probleme stehen eine Stunde nach der letzten solchen Anfrage, ohne Adresse und ohne Kopfzeile, und nur, wenn eine solche Anfrage einen Sender «Nur im Heimnetz» berührte | 8.6 «die Übersicht meldet es»; Regel 10 |
| Wirkung | Ausser Haus fehlen die Sender «Nur im Heimnetz» in jeder Operation der Zuschauer: Liste (auch ihre Gruppen), Programmführer, Logo, Favoriten setzen und lösen, Strom und HLS (404 in der Reihenfolge 5.8). Ein Favorit bleibt gespeichert und erscheint zu Hause wieder | sonst verriete die Liste Sender, die der Strom verweigert |
| Netze des Heimnetzes | Vorgabe ohne Eintrag: die privaten Bereiche, dazu Loopback und Link-local (IPv4 und IPv6), dazu die globalen IPv6-Präfixe des Begleiters. Eine eigene Liste ersetzt die Vorgabe. **Abweichung von 8.6:** Dort ist die Vorgabe «die privaten Bereiche» | Loopback und Link-local erreichen den Server nur aus dem eigenen Netz |
| Vorgabe je Quelle | «Nur im Heimnetz» ist bei Multicast-Quellen an, bei den übrigen aus | 21.4 B |
| Kennung | je Quelle ein freies Feld; Vorrang hat der Wert eines Listeneintrags, dann der der Quelle, sonst `Slouchcat/<Version>`. Nie leer | 10.2 |
| Favoriten | Tabelle `live_favorites` je Profil, ohne Reihenfolge. Die Gruppe «Favoriten» steht zuerst, solange das Profil einen Stern hat. TV-App: Stern durch langes OK, ohne Hinweis am Bildschirm, dazu eine TalkBack-Aktion. Handy-App: Stern als Knopf je Zeile | 21.6; am Fernseher hat OK in der Liste schon «schauen» |
| Tonspur | in beiden Android-Apps wählbar, nur ab zwei Spuren; in der TV-App gilt die gewählte Sprache auch für die folgenden Sender | 11.2, 21.6 |
| Zuschauer | stehen in `getLiveStatus` mit Sender, Profil, Gerät, seit und Form; «Beenden» ruft `endLiveViewer`. Das Gerät fehlt, wenn es keinen Namen hat. `listStreams` bleibt unverändert. **Abweichung vom Bauplan B.31** (zusätzliches Feld an `listStreams`) | die Sitzung trägt nur die Gerätekennung, die Operation «Streams» bleibt wie sie ist |
| «Sender prüfen» | wartet im Speicher auf einen freien Platz («Prüfen, sobald ein Platz frei ist»), nicht über einen Neustart | 5.6 |
| Eintrag ohne Sender | `SessionInfo.liveTv` kennt den Ort nicht. Sind alle Sender «Nur im Heimnetz», sieht ein Gerät ausser Haus «Fernsehen» mit leerer Liste; die Clients zeigen dafür einen Leerzustand | den Eintrag nach dem Ort zu richten hiesse, jede Sitzungsabfrage nach dem Ort zu prüfen |

Im Browser (Bauschritt W-10): Die Verwaltung hat den Reiter «Übersicht» und öffnet mit ihm. Er zeigt den Zustand
je Quelle, die Plätze («1 von 2 belegt»), die Zuschauer mit Profil, Sender, Gerät («Gerät unbekannt», wenn der
Server keines nennt) und Form, «Beenden» mit Rückfrage, die bereitgehaltenen Sender, offene Freigaben und die
Probleme mit einem Satz, was zu tun ist; eine Problemart, die die Oberfläche nicht kennt, steht als «Anderes
Problem» da. Die Übersicht liest alle 5 Sekunden neu. Die Sendertabelle hat Suche, Filter und «Prüfen» je Zeile;
der Quellendialog die zugeklappte Gruppe «Heimnetz und Kennung»; die Einstellungen die Netze des Heimnetzes, eines
je Zeile. Auf `/tv` und in der Liste über dem Bild hat jede Zeile einen Stern als Knopf, «Favoriten» steht zuerst,
solange es einen Stern gibt. Die Seite «Streams» zeigt die Fernsehzuschauer als Kacheln aus `getLiveStatus`
(ohne Konto, der Server nennt dort nur das Profil) und beendet sie mit `endLiveViewer`. Nach «Hinzufügen» einer
Quelle steht über den Reitern der Hinweis «Ersten Sender abspielen» (K31-F-53).

**Vertrag**

| Thema | Entscheid | Warum |
|---|---|---|
| Fassung | Der ganze Vertrag der Pakete 2 bis 8 kam zu Beginn auf einmal, Fassung 1.59.0. 1.58.0 (Paket 1) ist nie veröffentlicht; 1.59.0 trennt die Stände auf dev und die Mindestfassung der Apps. Die Nummer bestätigt der Koordinator vor dem PR | alle Bahnen bauten gegen denselben erzeugten Client; `task gen` lief an einer Stelle |
| Noch nicht gebaute Operationen | antworteten während des Baus 501 `not_built`. Am Ende sind die Antwort, `model.ErrLiveNotBuilt` und `LiveNotBuilt` aus Server und Vertrag entfernt | kein Stub bleibt |
| Zusätze im Bau | `searchLiveEpgChannels`, `LiveXtreamState.server`, `LiveSyncState.problem` (`LiveGuideProblem`), Problemarten `guide_failed`, `untrusted_proxy`, `proxy_names_no_device` und `unsteady`, `LiveViewer.device` optional. Alles additiv in 1.59.0 | Befunde der Web-Bahn und der Kern-Korrekturen |
| Form gegen den Bauplan | `live_slots_busy` trägt die laufenden Sender als `channels` des Problems, nicht unter `extensions`. `listLiveAdminChannels` antwortet `{channels}`. `LiveSourceCreate.address` ist nicht Pflicht (Xtream kommt über `xtream`) | der Vertrag ist massgeblich, nicht der Text des Plans |
| Codes | 422 `number_taken` und `keep_warm_exceeds_slots` wie im Vertrag; `setLiveChannelEpg` antwortet bei unvollständiger oder unbekannter Zuordnung 422 `invalid_value` am Feld `epgChannelId`; jedes 429 von Fernsehen heisst `live_too_many_requests`, auch das der Prüfung | der Server folgt dem Vertrag; wo der Vertragstext falsch war, ist der Text korrigiert |
| Migrationen | 00102 (Umbau von `live_sources` und `live_channels`, vorhandene Sender bekommen Nummern nach Name), 00103 Freigaben, 00104 Programmdaten, 00105 Favoriten. Eingefrorener Stand `fernsehen-1.sql` bei 00101 | Regel 5; der Umbau ist an einem Stand geprüft, wie dev ihn hat |

**Testbetrieb**

| Thema | Entscheid | Warum |
|---|---|---|
| Wie produktiv | Gebaut am 14. Dezember 2026: Fernsehen kennt keinen Testbetrieb mehr. Der Dienst `live` hat keinen Schalter dafür und antwortet nie `model.ErrSandbox` (409 `sandbox`); Bereithalten, Nachlauf, Nachbarn, das Halten nach eigenem Ende, die Prüfung nach einer Multicast-Freigabe und Xtream nach Zeitplan laufen wie produktiv. `SLOUCHCAT_SANDBOX_LIVE_SLOTS` ist entfernt; ein Container, der die Variable noch setzt, startet normal (der Server liest nur Variablen, die er kennt) | Marcos Entscheid vom 14. Dezember 2026; 5.11 und 21.5 (B) aufgehoben |
| Stellen | Die Stellen der Art `live` in `sites.txt` bleiben, damit jeder neue Abruf beurteilt wird. Die GET-Abrufe (Strom, HLS, Listen, Programmdaten, Xtream, Logos) sind `reads`, der Socket des Multicast-Begleiters ist `inside`. Zeile 11 der Tabelle 8.1 prüft `TestSandboxLiveAsInProduction`; Nachtrag zu ADR 0057 | Regel 13 nach ihrem Wortlaut |
| Bis zum 14. Dezember 2026 | belegte jeder Abruf einer `http(s)`-Adresse einen Platz aus `SLOUCHCAT_SANDBOX_LIVE_SLOTS` (ohne Platz 409 `sandbox`), lief nichts ohne Zuschauer und Xtream nur auf Knopf; geprüft von `TestSandboxLiveXtreamOnlyByHand`, `TestSandboxLiveGuideXtreamByHand`, `TestSandboxLiveProbeNeedsSlot`, `TestSandboxLiveBrowser` und `TestSandboxLiveNoRejoinWait`, die mit der Regel entfallen sind | auf dev startete so jeder Senderwechsel kalt; das Umschalten liess sich nicht beurteilen |

**Sicherheit**

| Thema | Entscheid | Warum |
|---|---|---|
| Schlüssel im Log | neu `listurl`, `guideurl`, `logourl`, `playlisturl`, `segmenturl` in der Schwärzung (Regel 10) | diese Adressen tragen Zugangsdaten oder fremde Token |
| Zuschauer wählen Sender | nie Adressen; jede Verbindung (Strom, Liste, Programmdaten, Xtream, Logo, Playlist, Segment, Weiterleitung) geht über `netguard`, geprüft an der aufgelösten Adresse | K31-S-02, K31-S-03 |
| ffmpeg | öffnet keine Adresse (`-protocol_whitelist pipe`), bekommt keine Umgebung; beide Aufrufe stehen in `transcode` (Regel 3) | K31-S-11 |
| Begleiter | nicht root, nicht privilegiert, keine Capabilities, nur lesbares Dateisystem, nur `./multicast` eingehängt, keine Schlüssel des Servers in der Umgebung; prüft Gruppe, Port, Schnittstelle und die Zahl der Beitritte selbst (höchstens 60 je Minute) | 8.2, K31-S-08 |
| Vertrauter Proxy | siehe Paket 8: ohne `X-Forwarded-For` ausser Haus, `Forwarded` nicht gelesen | im Zweifel gesperrt (K31-S-10) |

**Nicht gebaut**

Für die Pakete 2 bis 8 nennen Konzept oder Bauplan diese Dinge, im Code fehlen sie:

- Die Probe jeder erlaubten Schnittstelle bei Multicast (8.3); die Schnittstelle wählt der Administrator.
- Der Rückfall aus R-15 (der Begleiter reicht die Daten selbst durch).
- Ein Freigabeweg für einen Xtream-Server im Heimnetz.
- Der Vorschlag für den Segmentordner einer HLS-Quelle im Heimnetz, deren Adresse nicht auf `.m3u8` endet.
- Der Hinweis zum Datenverbrauch über Mobilfunk beim Pausieren (damals 12.2), in allen drei Clients. Seit Paket 11
  entfallen: In der Pause lädt kein Gerät.
- Im Browser: «Das Gespeicherte bleibt» bei einem Netzunterbruch in der Pause (damals 12.2). Seit Paket 11 hält der
  Server das Gespeicherte 90 s (12.3).
- Die Einstellung der Pause-Grenze (30 min) und der Zapp-Ruhe (0,4 s); beide stehen fest im Code. Seit Paket 11
  ist die Höchstdauer der Pause eine Einstellung (12.2).
- Ein Eintrag «Fernsehen», der den Ort des Geräts kennt (`SessionInfo.liveTv`).

**Nicht geprüft**

Alles hier lief nur in kurzen automatischen Tests gegen Attrappen: nachgestellte Anbieter, Listen, Programmdaten,
Xtream-Antworten und HLS-Playlists aus `httptest`, künstliche TS-Pakete, eine Uhr-Attrappe. Nie gelaufen ist:

- kein Gerät, kein Emulator, kein echter Strom im Browser; die Wiedergabe über `LivePauseDataSource` lief nie in
  einem echten ExoPlayer, die Pause im Browser nur mit einer Attrappe statt hls.js (beides mit Paket 11
  entfallen; die Pause über den Server ist ebenso ungeprüft, 19.3 Nr. 14 bis 17);
- kein echter Anbieter, keine echte XMLTV-Datei, kein echter Xtream-Zugang, kein echter Reverse Proxy;
- keine echte Multicast-Gruppe, kein echter Begleiter-Container und kein Image-Bau mit dem Begleiter; die
  Übergabe des Sockets in Docker in einem LXC-Container (19.3 Nr. 9, R-15) ist ungeprüft;
- kein echtes ffmpeg im Pfad des Dienstes für die Form «Kompatibel», das Umpacken von HLS und die Logos: Die Tests
  von `transcode` rufen ffmpeg mit einem künstlichen Strom aus `lavfi`, der Dienst selbst lief nur mit
  Attrappen-Wandlern;
- Firefox und Safari: Die e2e-Tests der Seiten liefen nur mit Chromium (`task e2e:quick`); dazu das iPhone;
- die Befehle der Installationsanleitung (sysctl-Schreibweise, Pfade der Bridge, Unbound, «Advanced» im Nginx
  Proxy Manager);
- keine unabhängige Durchsicht, kein `task ci`, keine CI auf GitHub.

Für keine Zahl gibt es einen Messwert. Unbelegt sind unter anderem: der Puffer von rund 100 MB im Browser und
seine «anderthalb Minuten» bei 8 Mbit/s, «unruhig» ab 6 Generationen je Stunde, die Zapp-Ruhe von 0,4 s bei
knappen Zugängen, Nachlauf 60 s, 8 warme Sender, 4 Wandlungen, die 0,3 bis 0,8 s bis zu den ersten Segmenten der
Wandlung, das Fenster von sechs Segmenten, die Grenzen für ffmpeg (1 GiB, 64 Dateien), die Werte des
Pause-Speichers (16 MB, 8 MB, 30 min, 500 MB, 64 MB, 5 min), die Sperrzeit von 1 bis 30 s, 20 Abrufe in 10 s und
alle Ziele aus 17.1.

**Paket 9: Bild-Umwandlung (21.3 B)**

Umfang nach Marcos Antworten vom 15. Dezember 2026 (Entscheidungsprotokoll): mit Zeilensprung, Nachbarn mit neu
kodierter Fassung vorladen, Browser und Handy. Nichts davon ist gemessen; die Werte unten sind Festlegungen.

| Thema | Entscheid | Warum |
|---|---|---|
| Zwei Varianten der Wandlung | «Kompatibel» gibt es je Sender mit kopiertem und mit neu kodiertem Bild: derselbe ffmpeg-Aufruf, dieselben zwei Ausgänge, dasselbe Fenster, dieselben Neustart-Regeln. Der Server führt die Wandlungen je Sender und Variante. Stürzt eine Variante ab, bleiben die Zuschauer der anderen | 5.5 «eine weitere Form»; der Fernseher behält die kopierte Fassung |
| Eine Grenze | Jede laufende Variante zählt einmal zu `maxConversions` (Vorgabe 4). Keine zweite Grenze, kein neues Feld. Eine Wandlung ohne Zuschauer weicht einem Zuschauer wie bisher | 5.5, R-14 «eigene Grenze» meint: getrennt vom Budget der Bibliothek |
| Wer bekommt das neu kodierte Bild | Browser: MPEG-2 immer; HEVC, wenn `codecs` der Playlist kein `hevc` nennt; H.264, wenn der laufende Empfang Zeilensprung kennt. Handy: wenn `codecs` das Bildformat des Senders nicht nennt, aber `h264` und `aac`. Fernseher: unverändert (Original oder 415). Handy und Fernseher unterscheidet die Art der Sitzung (ADR 0040), nicht ein Header | 11.4, 21.3; Marcos Antwort «Browser und Handy» |
| Fähigkeit des Browsers | Der Player hängt `codecs=h264,hevc,aac` oder `codecs=h264,aac` an die Playlist, aus derselben Probe wie der Player der Bibliothek. Der Server liest daraus nur `hevc`. Löst die Abweichung von 11.4 aus Paket 4 auf | 11.4 |
| Zeilensprung erkennen | Der Empfang liest im SPS von H.264 `frame_mbs_only_flag` (0 = Zeilensprung möglich) und merkt es sich nur im Speicher. Unbekannt (SPS abgeschnitten oder länger als 32 Byte) zählt als ohne Zeilensprung. HEVC und MPEG-2 werden nicht geprüft: MPEG-2 wird für den Browser immer kodiert, der Filter entflicht nur als Zeilensprung markierte Bilder | R-7; kleinster verlässlicher Weg |
| Wann entschieden wird | Nach dem ersten Einstiegspunkt des Empfangs, mit den frischen Formaten. Vorher antwortet der Server nur dann 415, wenn die gespeicherten Formate ein kodiertes Bild brauchen und der Server keines kodieren kann | ein nie empfangener Sender wird richtig entschieden |
| Bildkette | Dekodieren und Filtern auf der CPU: `bwdif` (doppelte Bildrate, nur markierte Bilder), `scale` auf höchstens 720 Zeilen ohne Hochskalieren, Seitenverhältnis bleibt. Kodieren mit dem von `transcode` erkannten H.264-Encoder und den Schaltern der Bibliothek (`videoPipeline`), 4 Mbit/s (Stufe 720 der Bibliothek), Schlüsselbild alle 50 Bilder. Kein Hardware-Entflechten | 16 «1080i zu 720p50 H.264»; nur der schon erprobte Weg «CPU-Bild, dann Hardware-Encoder» |
| Segmentdauer | 1 s bei 50 Bildern je Sekunde; eine Quelle mit 25 Vollbildern bekommt Segmente von 2 s | `-g` zählt Bilder; kein erzwungenes Schlüsselbild nach Zeit |
| Grenzen | Die kodierte Variante läuft **ohne Adressraum-Grenze** (Marcos Entscheid vom 15. Dezember 2026, Entscheidungsprotokoll): Unter 1 GiB startete QSV bei HD-Sendern nicht (`Error initializing an MFX session: -4`), SD lief. 64 offene Dateien, leere Umgebung und eigener Arbeitsordner gelten weiter, die kopierte Variante behält 1 GiB. Die zuerst gebauten festen Thread-Zahlen (2 Filter, 2 Decoder, 4 Encoder) bestanden nur wegen der Grenze und sind wieder entfernt | Hardware-Encoder und ihre Treiber belegen mehr Adressraum, als die Grenze lässt; **Abweichung von K31-S-11** für diese Variante |
| Priorität | Die kodierte Variante läuft mit nice 19, die kopierte und die Bibliothek mit nice 10. Kein Platz aus dem Budget der Bibliothek | R-14 «niedrige Priorität; die Bibliothek wird nie verdrängt» |
| Kein Encoder | Erkennt `transcode` keinen H.264-Encoder, kodiert der Server kein Bild: MPEG-2 und HEVC ohne Decoder antworten 415 `live_not_playable`, H.264 mit Zeilensprung läuft wie bisher kopiert. Der Start ohne Encoder scheitert vor jedem Prozess | K31-F-15 |
| Nachbarn | Ein Zuschauer hält die Wandlungen seiner Nachbarn in der Variante, die er dort bekäme, auch die kodierte (Marcos Antwort «Vorladen»); innerhalb der Grenze, ohne etwas zu verdrängen. Ist der Zeilensprung eines Nachbarn noch unbekannt, wartet der Server auf dessen ersten Einstiegspunkt, statt eine Variante zu raten. Sind an der Grenze zwei Nachbarn offen, bekommt der den Platz, dessen Empfang zuerst so weit ist | 5.5, 5.8 |
| Protokoll | Die Zeilen einer Wandlung und ihres zweiten Empfangs nennen `picture=copied` oder `picture=encoded`; neu ist die Zeile «live conversion started» | Diagnose ohne Messung |
| Unverändert | Keine neue Einstellung, kein neues Feld der Übersicht, keine Migration, keine Änderung an den Apps. Vertrag bleibt 1.59.0 (ein optionaler Query und Texte) | Leitsatz |

Offen für die Abnahme, weil nur an echter Hardware und echten Sendern zu sehen: ob QSV, VAAPI und NVENC
alle 50 Bilder ein Schlüsselbild setzen und den Kopf für fMP4 liefern; die Rechenlast der Kette
auf der CPU; das Seitenverhältnis bei anamorphem SD ausser 16:9; Zeitsprünge der Quelle bei doppelter Bildrate.
Eine laufende Variante wechselt nicht: Ändert ein Sender mitten im Empfang zwischen Vollbild und Zeilensprung,
bleibt die Variante bis zum Neustart.

**Nachträge vom 15. Dezember 2026 (Marcos Aufträge, Entscheidungsprotokoll)**

| Thema | Entscheid | Warum |
|---|---|---|
| Empfangsplätze in den Einstellungen | Die Karte «Empfangsplätze» unter «Einstellungen» zeigt je Quelle «x von y belegt» und das Feld «Plätze»; gespeichert wird mit demselben «Speichern». Sperrzeit und «Teilt Plätze mit» bleiben im Dialog der Quelle | alle drei Grenzen an einem Ort |
| Lautstärke im Live-Player (Web) | Stumm-Knopf und Lautstärkeregler in der Leiste, derselbe Baustein und derselbe gemerkte Wert wie im Player der Bibliothek; Taste `m`, Mausrad über dem Bild. «Ton einschalten» entfällt: Ein vom Browser erzwungenes Stumm zeigt der Stumm-Knopf. Stumm bleibt bei Senderwechsel, Pause und Neuladen des Tabs (`sessionStorage`); ein neuer Tab startet mit Ton. Keine Verstärkung über 100 %, kein Nachtmodus. **Abweichung vom Player der Bibliothek:** Der merkt sich Stumm nicht | Marcos Auftrag; beim Zappen darf ein gewähltes Stumm nicht verloren gehen |
| Schnelles Zappen | Einstellung `zapping` für alle Geräte, vier Stufen: `off` (kein Nachbar), `next` (nur der nächste der Liste), `direction` (nur der Sender in der zuletzt gezappten Richtung; ohne vorherigen Sender der nächste der Liste), `both` (Vorgabe, wie bisher). Der Server wählt aus den Nachbarn aus, die er selbst bestimmt (Browser) oder die das Gerät nennt (Apps, `next` und `prev`); ohne gehaltenen Empfang auch keine gehaltene Wandlung. Am Ende der Liste gibt es keinen nächsten Sender. Eine Änderung gilt ab dem nächsten Senderwechsel; laufende Empfänge bleiben | Marcos Auftrag «Der Server Betreiber soll das entscheiden können»; Regel 12 |
| Beschädigter Startpunkt | Ein Zugriffspunkt wird erst Startpunkt, wenn seine Zugriffseinheit vollständig ist (das erste Paket der nächsten Bild-PES ist da); fehlt darin ein Paket, fällt er aus dem Ring, und ein neuer Zuschauer wartet auf den nächsten, höchstens `coldStartWait`. Ältere, ganze Zugriffspunkte bleiben. Der Web-Player überspringt nach einem Bildfehler das beschädigte Stück (höchstens dreimal in 30 Sekunden, danach die Versuchsfolge der Seite). Die Schlusszeile eines Empfangs nennt `video_gaps`, `damaged_raps` und bei Multicast `source_gaps`, `queue_dropped`: `queue_dropped` über 0 heisst, der eigene Leser kam nicht nach; `source_gaps` über 0 bei `queue_dropped` 0 heisst, der Verlust lag vor dem Socket | Ein Start blieb stehen: Chrome brach am beschädigten ersten Bild ab, die Bibliothek lud dasselbe Stück neu und meldete nichts mehr. Priorität 2 (Stabilität) |
| Senderlogo und Sendung auf «Streams» | Die Kachel eines Fernseh-Zuschauers zeigt das Senderlogo und die laufende Sendung. `LiveViewer` trägt dafür `logoVersion` und `now`; das Logo kommt über die neue Verwaltungs-Operation `getAdminLiveChannelLogo`, weil die der Zuschauer Profilrechte und «Nur im Heimnetz» prüft | Marcos Auftrag «Hier soll das Senderlogo angezeigt werden und die aktuelle Sendung» |
| Sendergruppen (Paket 10) | Tabellen `live_groups` (Name, Reihenfolge, Quellgruppe) und `live_channel_groups` (n:m), Migration 00106 übernimmt die heutigen Gruppen in der heutigen Reihenfolge. Vertrag: `LiveChannel.groupIds`, `LiveChannelList.groups` als `{id, name}`, fünf Verwaltungs-Operationen (`listLiveGroups`, `createLiveGroup`, `updateLiveGroup`, `deleteLiveGroup`, `setLiveGroupOrder`), `groupIds` am Sender, `addGroupId` und `removeGroupId` in der Sammelaktion. Nachbarn der Apps gelten in jeder Gruppe des Senders; der Browser bleibt bei den Nachbarn der Quelle. Verwaltung: eigener Reiter «Gruppen». Eine gelöschte Gruppe entsteht für einen neuen Sender ihrer Quellgruppe wieder (Marcos Antwort) | Marcos Auftrag «Kanal Gruppen erstellen und ändern», Antwort B mit mehreren Gruppen je Sender; hebt den alten Punkt in 9.3 auf |
| Pause über den Server (Paket 11) | Variante V1 «Abzweig je pausierendem Player» (ADR 0060): Erst die Pause-Operation `setLivePause` startet einen eigenen Leser auf der Ausgabe des Players, der ab der zuletzt gesandten Stelle in Dateien schreibt (Apps: TS in Stücken bis 8 MiB mit Index; Browser: Segmente und `init`). Zustände `paused`, `behind`, Ende; Lebenszeichen alle 30 s, Ende nach 90 s; Neuabruf setzt am Einstiegspunkt vor der zuletzt gesandten Stelle fort. Ordner aus `SLOUCHCAT_LIVE_PAUSE_DIR`, Vorgabe `/cache/live-pause` (Paket `server/internal/live/pause`, Regeln K31-S-15 bis K31-S-18). Einstellungen `live.pause_minutes` (Vorgabe 30, 0 = aus, bis 240) und `live.pause_budget_gb` (Vorgabe 10 GiB, 1 bis 2000) ohne Migration; 2 GiB Rest, 4 Pausen je Konto, 1 je Player. Vertrag 1.59.0 additiv: `setLivePause`, `LivePause`, `LivePauseRequest`, `LiveSettings.pauseMinutes`, `pauseBudgetGb`, `pauseStore` (`LivePauseStore`), `LiveViewer.paused` und `behindSeconds`, Kopf `X-Slouchcat-Live-Behind`, Problem `live_pause_unavailable` mit `reason`. `sites.txt`: `file internal/live/pause * inside`. Web und Android stellen auf `setLivePause` um, der Pause-Speicher der Android-Apps (Paket 7) entfällt. **Abweichungen vom Bauplan:** «Live» im Browser lädt nicht neu, solange der Browser seine Wandlung hält; der Grund eines unbrauchbaren Ordners steht nur im Log, nicht in der Verwaltung; die gehaltenen Nachbarsender enden mit der Pause; das Budget zählt in GiB | Marcos Entscheid vom 15. Dezember 2026 (Antworten 1, 2, 4, 5); hebt Abschnitt 15 des Auftrags, K31-F-14 und Paket 7 auf |
| Sender ordnen und Gruppen ausblenden (Paket 12) | Eigene Reihenfolge je Gruppe: Spalte `live_channel_groups.position`, Migration 00107 übernimmt sie je Gruppe nach Sendernummer (ohne Nummer zuletzt, dann Kennung); ein Sender, der neu in eine Gruppe kommt, steht an ihrem Ende. Schalter «Ausgeblendet» je Gruppe: Spalte `live_groups.hidden`. «Wirksam an» = eigener Schalter an, nicht fehlend und in keiner oder in mindestens einer sichtbaren Gruppe; eine Funktion (`effectiveOn`) für Katalog und Verwaltungsliste, nichts wird geschrieben. Logos, Programme und der Zähler «folgen den Programmdaten» lesen weiter den eigenen Schalter. Nachbarn der Apps (`adjacent`) folgen der Reihenfolge der sichtbaren Gruppen des Senders; der Browser bleibt bei den Nachbarn der Quelle. Vertrag 1.59.0 additiv: `LiveGroup.channelIds` (gezeigte Sender der Gruppe in der Reihenfolge des Betreibers, Ring der Clients), `LiveAdminGroup.hidden`, `LiveGroupUpdate` mit `name` und `hidden` (beide optional, ohne beide 422), `LiveAdminChannel.groupHidden`, neu `listLiveGroupChannels` und `placeLiveGroupChannels` (`LiveGroupPlace`: `channelIds`, `beforeChannelId`, `fromGroupId`; verschieben, ordnen, aufnehmen). Die Filter «ein» und «aus» der Senderliste meinen wirksam an. Die Android-Apps bilden den Ring einer Gruppe aus `channelIds`. **Behobener Befund:** Ein ausgeschalteter Sender beendete laufende Abrufe und Pausen bisher erst über die Nachprüfung (Takt 60 s), obwohl der Vertrag von `updateLiveChannel` «at once» sagt; seit Paket 12 beendet jedes Neuladen des Katalogs Abrufe, Empfänge, Wandlungen und Pausen von Sendern, die nicht mehr wirksam an sind, sofort. **Abweichungen vom Bauplan:** keine Operation «ganze Reihenfolge setzen» (`placeLiveGroupChannels` deckt Ziehen, Knöpfe und Mehrfachauswahl ab und verträgt einen gleichzeitigen Abgleich); das sofortige Ende gilt nach jedem Neuladen, auch nach Abgleich und Aufräumen fehlender Sender, nicht nur nach Änderungen der Verwaltung. Werkzeug mit zwei Spalten im Reiter «Gruppen» und der Ring des Web-Players nach `channelIds` sind Soll nach Bauplan (11.6). Nichts gemessen (Messverbot des Auftrags); offen ist, wie sich Ziehen in einer Spalte «Alle Sender» mit bis 50 000 Zeilen verhält | Marcos Entscheid vom 15. Dezember 2026 («Zwei Spalten», «Eigene Reihenfolge je Gruppe», «Ein Schalter»); hebt «Innerhalb einer Gruppe gilt die Sendernummer» aus Paket 10 auf (9.3) |
| Live-Player im Rahmen des Players der Bibliothek (Paket 13) | Variante A «Gleicher Rahmen» in Browser, Handy-App und TV-App (11.5 «Form»). Web: eigener Baustein `LiveFrame` mit den Werten von `PlayerChrome`, schmale Fenster im Handy-Layout des Players, neu Vollbild (Knopf und `f`). Android: Die Teile des Film-Players liegen je App in `PlayerChrome.kt` und tragen beide Bildschirme; die TV-App übernimmt nur das Aussehen (Verlauf, Titel, Uhr, Balken), nichts in der Einblendung ist fokussierbar. Inhalt und Dauer der Einblendung, Tasten und Gesten sind unverändert. | Marco: «Ich möchte, dass der LiveTV Player sich an dem orientiert wie bei normalen Medien. Es soll überall gleich oder zumindest ähnlich aussehen.» Nach dem Mockup-Vergleich: «Variante A: Das Senderlogo soll angezeigt werden.» «Derselbe Baustein» (eine Bedienfläche im Code für beide) wurde nicht gewählt, damit der Player der Bibliothek unberührt bleibt. |
| Senderlogos in eigener Form, Paket 13 | Der Server speichert ein Senderlogo nicht mehr auf 256 × 256 px aufgefüllt, sondern in seiner eigenen Form: längere Seite 256 px, die kürzere nach dem Seitenverhältnis gerundet und mindestens 1 px (auch ein Logo von 1000 : 1 ergibt eine gültige Datei), kleine Vorlagen werden wie bisher vergrössert, weiter WebP und nur über `transcode` (`FitImage`; das Radio behält `SquareImage`). Die Datei heisst neu `logo-fit256.webp`, `logo_hash` trägt vor dem SHA-256 der Vorlage die Marke `fit-`; damit ändert sich `logoVersion` und kein Client zeigt das alte Bild aus seinem Zwischenspeicher. Ein vorhandenes quadratisches Logo (Hash ohne Marke) ist für den Job `live.logos.fetch` wieder fällig: Der nächste Lauf (täglich oder nach einem Abgleich) holt die Vorlage mit GET erneut, kodiert sie neu und löscht die alte Datei `logo-w256.webp`. Bis dahin liefert der Server das alte Logo unter der alten Version; misslingt der Abruf, bleibt es und der nächste Lauf versucht es wieder. Keine Migration, kein neuer Job, Vertrag unverändert. Die Clients geben dem Logo der Einblendung eine feste Höhe und die Breite aus dem Bild; Listen und Programmführer behalten ihre feste Fläche mit «contain» | Marco zum Live-Player: «Das Logo darf deutlich grösser sein.» Ein breites Logo füllte im Quadrat nur einen schmalen Streifen |

### 20.3 Paket 14: Senderverwaltung für grosse Quellen (Nachtrag vom 16. Dezember 2026)

Bauplan, noch nicht gebaut. Anlass ist Marcos Test mit einer Quelle von rund 25 000 Sendern in 470 Gruppen
auf dev. Sein Auftrag: «In den Gruppen habe hunderte von Gruppen welche ich manuell deaktivieren müsste. Die
ganze Gruppenverwaltung und Senderverwaltung bedarf einer Überarbeitung damit solch viele Kanäle auch gehandhabt
werden können.» und «Es muss viele und gute Filterungen haben und mehrere Sender gleichzeitig bearbeiten können.
Konzipiere was gutes damit das ganze Handlebar bleibt. Ich benötige einen Bruchteil aller Kanäle.»

Das Verhalten legt das freigegebene Mockup fest (`docs/planning/mockups/31-live-tv-senderverwaltung/`;
`NOTIZEN.md` mit «Regeln», «Was Server und Vertrag dafür bräuchten» und «Marcos Antworten» vom 16. Dezember
2026). Wo das Mockup etwas festlegt, gilt es; dieser Abschnitt sagt, wie Server, Vertrag und Web es umsetzen,
und entscheidet, was das Mockup offen lässt. Leitsatz bleibt «Einfach. Schnell. Stabil. Ohne Schnickschnack.»
und Marcos Satz «Erfinde keine zusätzlichen Produktanforderungen».

**Reihenfolge:** Marco am 16. Dezember 2026: vor dem Merge von PR #280 und vor weiterer CI bauen, dann auf dev
zeigen. Das ersetzt «nach dem Merge von PR #280 als eigenes Paket auf einem neuen Zweig» aus den NOTIZEN
(20.3.12, Punkt 1). Gebaut wird auf `claude/fernsehen-paket-1`.

**Grenzen des Auftrags, auch für den Bau:** keine Messungen, Lasttests, Dauerläufe, Wegwerf-Prototypen, keine
Versuche gegen echte Quellen, nichts auf den Servern produktiv, test und dev (das Einspielen auf dev am Schluss
macht der Koordinator, 20.3.10), keine zusätzlichen Container, keine Zugangsdaten in Logs, Adressen, Antworten,
Testdaten oder Commits. Jede Grössenangabe unten ist Rechnung [A], kein Messwert.

#### 20.3.1 Was sich ändert

| Teil | Bis Paket 13 (1.59.0, unveröffentlicht) | Mit Paket 14 |
|---|---|---|
| Was hereinkommt | jeder Eintrag einer Liste oder eines Xtream-Zugangs wird ein Sender mit Nummer und Gruppe; `disabledGroups` schaltet neue Sender einer Gruppe nur aus | jede Quelle hat ihre **Senderliste**; ins **Angebot** kommt nur, was Marco dort wählt oder markiert und übernimmt |
| Gruppen der Quelle | jede wird eine Gruppe der Zuschauer | eine Gruppe der Quelle ist gewählt, teils markiert oder nichts; nur Sender im Angebot stehen in Gruppen der Zuschauer |
| Logos und Programmdaten | für jeden eingeschalteten Sender, also bis 25 000 | nur für Sender im Angebot; das folgt aus dem Datenmodell, nicht aus einer Bedingung je Abfrage |
| Sender und Gruppen in der Verwaltung | die ganze Liste im Browser, ein Filter | Suche und Filter im Server, Zahlen je Filterwert, Liste lädt beim Scrollen, Sammeländerungen «nach Filter, ausser diesen» |

#### 20.3.2 Datenmodell

**Entscheid: eine eigene Tabelle für die Senderliste neben `live_channels`.** `live_channels` bleibt genau das
Angebot. Die Senderliste einer Quelle steht in `live_source_entries`, ihre Gruppen in `live_source_groups`.

| Kriterium | A: eigene Tabelle (gewählt) | B: Zustand «im Angebot» auf der Senderzeile |
|---|---|---|
| Zuschauerweg (Rang 1 und 2 der Rangfolge) | unverändert: Katalog im Speicher, Strom, HLS, Logo, Programmführer, Favoriten, Nachbarn und Nummern lesen weiter `live_channels` | jede dieser Stellen braucht `offered = 1`; eine vergessene Bedingung macht einen Sender ausserhalb des Angebots sichtbar oder abspielbar |
| Regel 2 | gilt für `items`, `media_files` und `tracks`, nicht für die Fernsehtabellen. Ihr Gedanke (eine Tür; was nicht sichtbar ist, ist 404) spricht für A: Was nicht im Angebot ist, gibt es auf den Wegen der Zuschauer gar nicht | dieselbe Tür müsste in rund 25 Abfragen und im Katalog stehen |
| Logos und Programmdaten | `live.logos.fetch` und `live.epg.load` lesen `live_channels`: nur das Angebot, ohne Änderung | beide Jobs brauchen die neue Bedingung |
| Nummern | jeder Sender im Angebot hat eine, Einträge nie | 24 000 Zeilen mit Nummer NULL |
| Grösse | 25 000 Einträge je Quelle (so viele Zeilen wie heute in `live_channels`), dazu das Angebot ein zweites Mal; nach dem Aufräumen ist das Angebot «ein Bruchteil» | 25 000 Zeilen in `live_channels`; der Katalog lädt sie alle oder filtert |
| Was beim Herausnehmen bleibt | eigener Name und Zuordnung von Hand wandern auf den Eintrag (`kept_*`) | bleiben auf der Zeile |
| Abgleich | schreibt den Eintrag und, für Sender im Angebot, die geänderten Quellwerte auch auf den Sender (eine Transaktion) | schreibt eine Tabelle |

Die Werte aus der Quelle (Name, Kennungen, Logo-Adresse, Strom-Adresse, Kennung gegenüber dem Anbieter) stehen
darum zweimal: auf dem Eintrag als Senderliste und auf dem Sender, damit Katalog, Logo-Job, Programmdaten und
Xtream unverändert bleiben. Der Abgleich hält beide in derselben Transaktion gleich.

**`live_source_entries`** (neu): ein Eintrag der Senderliste.

| Spalte | Inhalt |
|---|---|
| `source_id`, `source_key` | Quelle und stabiler Schlüssel nach 9.3, zusammen eindeutig; geht mit der Quelle (`ON DELETE CASCADE`) |
| `source_group_id` | die Gruppe der Quelle (`live_source_groups`) |
| `name`, `tvg_id`, `tvg_name`, `list_number`, `logo_url_enc`, `http_user_agent`, `http_referrer`, `stream_url_enc`, `drm` | Werte der Quelle nach 9.2; `list_number` ist `tvg-chno` oder `channel-number` und zählt nur beim Hereinkommen; Adressen verschlüsselt wie bisher (K31-S-01) |
| `prefix`, `quality`, `backup`, `derived` | beim Abgleich aus dem Namen abgeleitet (Tabelle unten); `derived` ist die Fassung der Regeln, mit der sie berechnet sind |
| `is_new` | «neu»: seit einem Abgleich da, noch nicht angesehen |
| `missing_since` | fehlt in der Quelle seit (9.3) |
| `kept_own_name`, `kept_epg_source_id`, `kept_epg_channel_id` | was nach «Aus dem Angebot nehmen» gespeichert bleibt: eigener Name und eine Zuordnung von Hand |
| `created_at` | |

Indexe: eindeutig `(source_id, source_key)` (Abgleich; Lesen der ganzen Senderliste über den Präfix
`source_id`) und `(source_group_id)` (Zahlen je Gruppe). Gebaut (14.1) dazu `live_source_groups (group_id)`
(nur gesetzte Ziele; Umbenennen und Löschen einer Gruppe der Zuschauer) und eindeutig `live_channels (entry_id)`.

**`live_source_groups`** (neu): eine Gruppe der Senderliste.

| Spalte | Inhalt |
|---|---|
| `source_id`, `title` | Quelle und Gruppe, wie die Quelle sie nennt (`group-title`, Xtream-Kategorie; leer für Einträge ohne Gruppe), zusammen eindeutig |
| `prefix` | aus dem Titel abgeleitet, für den Filter «Präfix» der Gruppen |
| `chosen` | «gewählt»: neue Einträge kommen beim Abgleich ins Angebot |
| `is_new` | die Gruppe kam mit einem Abgleich |
| `group_id`, `group_name` | wohin neue Sender bei den Zuschauern kommen: `group_id` ist die Gruppe (`ON DELETE SET NULL`). Ist sie gelöscht, legt der Server beim nächsten neuen Sender eine Gruppe `group_name` am Ende an (9.3). Beide leer: «Keine Gruppe (nur in «Alle»)» |
| `created_at` | |

**Kein Feld für Ausnahmen** (NOTIZEN): Eine Ausnahme ist ein Eintrag einer gewählten Gruppe ohne Sender im
Angebot. «Teils markiert» ist eine Gruppe, die nicht gewählt ist und Sender im Angebot hat. Beides wird gezählt,
nie gespeichert. Den Umweg über «Nur markierte» und zurück merkt sich nur der Entwurf im Browser, wie das Mockup
sagt.

**Weitere Änderungen**

| Tabelle | Änderung | Warum |
|---|---|---|
| `live_channels` | neu `entry_id` (`REFERENCES live_source_entries ON DELETE CASCADE`, eindeutig, NULL bei Sendern einer einzelnen Adresse) | verbindet Sender und Eintrag; ein Eintrag, der nach 14 Tagen entfernt wird, nimmt seinen Sender mit |
| `live_groups` | `source_title` entfällt (Tabelle neu gebaut, Kennungen bleiben); neu `origin_source_id` (`ON DELETE SET NULL`, NULL = eigene Gruppe) | das Ziel neuer Sender steht jetzt je Gruppe der Quelle statt über einen Titel, der über alle Quellen eindeutig sein musste; die Herkunft brauchen der Filter «Herkunft» und das Wegfallen leerer Gruppen |
| `live_sources` | `disabled_groups` entfällt (`DROP COLUMN`); neu `list_version` (zählt jede Änderung der Senderliste) und `sync_report` (JSON des letzten Abgleichs, NULL nach «Schliessen») | `list_version` schützt «Übernehmen» gegen einen Abgleich dazwischen; das Ergebnis bleibt, bis Marco es schliesst |

**Aus dem Namen abgeleitet** (beim Abgleich gespeichert, Regeln aus dem Mockup, `js/liste.js` und `js/model.js`):

| Wert | Regel |
|---|---|
| Präfix | zwei Grossbuchstaben am Anfang, dann `:` oder `|`, davor höchstens ein Leerzeichen («DE:», «UK \|»); gespeichert ohne Zeichen («DE»). Dieselbe Regel für Sender und Gruppen der Quelle |
| Qualität | letztes Wort des Namens, ohne Gross/Klein: `4K` oder `UHD` gibt 4K; `FHD`, `HD`, `SD`, `HEVC`; sonst leer («Ohne Angabe»). Zeichen des Ersatzsenders am Ende («(backup)», «backup», «+1», «ALT») zählen nicht als letztes Wort: «Sport Alpin 1 HD (backup)» ist HD, wie in den Daten des Mockups (gebaut 14.1) |
| Ersatzsender | der Name enthält das Wort «backup» (ohne Gross/Klein), «+1» oder das Wort «ALT» |
| Vorschlag für den Gruppennamen | Titel ohne Präfix. Ein Titel ganz in Grossbuchstaben bekommt grosse Anfangsbuchstaben je Wort («CH\| SPORT ALPIN» wird «Sport Alpin»); Kürzel (TV, HD, FHD, UHD, SD, HEVC, 4K, 8K, VIP, PPV, XXL), Wörter mit Ziffern und Wörter unter zwei Zeichen bleiben; gemischte Schreibweise bleibt. Nicht gespeichert, beim Lesen gerechnet, eine Funktion in Go; der Browser rechnet nichts davon nach (Regel 12) |

SQLite kennt keine regulären Ausdrücke. Darum füllt der Server die abgeleiteten Werte nach der Migration beim
ersten Start in Portionen; derselbe Weg rechnet neu, wenn sich die Regeln einmal ändern (`derived` kleiner als
die Fassung im Code). Gebaut (14.1): Portionen von 500 je Schreibtransaktion, vor dem Laden des Katalogs. Den
Präfix der Gruppen der Quelle rechnet Migration 00108 selbst mit `GLOB` (dieselbe Regel); der Abgleich rechnet
ihn in Go für neue Gruppen.

**Was «Aus dem Angebot nehmen» tut** (Dialog des Mockups): Die Zeile in `live_channels` wird gelöscht.
Verloren gehen Nummer, Platz in Gruppen, Bereithalten, Favoriten der Profile (20.3.12, Punkt 3) und das Logo im
Zwischenspeicher (der Ordner `<cacheDir>/images/live/<Sender>/` wird nach dem Speichern gelöscht; kommt der
Eintrag wieder, hat der Sender eine neue Kennung und holt sein Logo neu). Auf dem Eintrag gespeichert bleiben
der eigene Name und eine Zuordnung von Hand (`epg_mode = manual`); kommt er wieder ins Angebot, gelten sie
wieder. Abrufe, Wandlungen, Bereithalten und Pausen des Senders enden sofort (Neuladen des Katalogs, Paket 12).
Eine Gruppe mit Herkunft aus einer Quelle, die dadurch leer wird, fällt weg; eigene Gruppen bleiben, auch leer.
Gehört der Sender zu einer gewählten Gruppe der Quelle, wird er dort Ausnahme; die Gruppe bleibt gewählt, auch
wenn er über «Sender» herausgenommen wird. Sender einer einzelnen Adresse haben keine Senderliste; sie gehen nur
mit ihrer Quelle, eine Sammelaktion überspringt sie und nennt ihre Zahl (20.3.12, Punkt 8).

#### 20.3.3 Übergang von heute (Migration 00108)

Nur vorwärts, nach `server/migrations/TEMPLATE.sql.txt`, eine Transaktion zwischen `PRAGMA foreign_keys=OFF`
und `PRAGMA foreign_key_check`. Kein `UPDATE … FROM`, weil sqlc die Migrationen liest; wie in 00107 über
korrelierte Unterabfragen oder eine Hilfstabelle.

1. `live_source_groups`: je Quelle der Art Liste oder Xtream und je Wert `group_title` ihrer Sender eine Zeile
   (ohne Gruppe: Titel leer). `chosen = 1`, ausser der Titel steht in `disabled_groups` dieser Quelle. Ein Name
   aus `disabled_groups`, den noch kein Sender trägt, bekommt ebenfalls eine Zeile, nicht gewählt (gebaut 14.1:
   sonst verlöre `LiveSource.disabledGroups` ihn bis 14.2, und der nächste Abgleich brächte seine Sender
   eingeschaltet). Ziel ist
   die Gruppe, deren `source_title` dem Titel ohne Gross/Klein gleicht, `group_name` ihr Name. Hat Marco diese
   Gruppe gelöscht, bleibt `group_id` leer und `group_name` ist der Titel, so wie der Server sie bisher wieder
   anlegte. Titel leer: kein Ziel.
2. `live_source_entries`: jeder Sender einer Liste oder eines Xtream-Zugangs wird ein Eintrag mit seinen
   Quellwerten, `missing_since` und `created_at`; `drm` aus `unplayable = 'drm'`; `is_new = 0`; `derived = 0`.
3. `live_channels.entry_id` nach Quelle und Schlüssel.
4. `live_groups` neu gebaut ohne `source_title`; `origin_source_id` ist die kleinste Quelle mit einer Gruppe
   der Quelle, die diese Gruppe als Ziel hat (gebaut 14.1; das sind die Quellen mit einem Sender dieses Titels und
   die mit dem Titel in `disabled_groups`); Gruppen ohne `source_title` sind eigene.
5. `live_sources`: `disabled_groups` weg, `list_version = 0`, `sync_report` leer.

**Danach** sind alle heutigen Sender im Angebot, mit Nummer, Gruppen, Platz in der Gruppe, Ein/Aus,
Bereithalten, Zuordnung und Favoriten. Nichts geht verloren. Gruppen, die nicht in `disabledGroups` standen,
sind gewählt. Gruppen aus `disabledGroups` sind nicht gewählt; ihre Sender bestehen heute schon als Zeilen (sie
kamen ausgeschaltet herein), bleiben im Angebot, und die Gruppe zeigt «teils markiert» (20.3.12, Punkt 2).

Marcos dev-Instanz kommt so als Mockup-Stand «Heute: alles hereingekommen» heraus: alle rund 25 000 Sender im
Angebot, unter «Sender» der Hinweis «In der Senderliste aufräumen» (ab 2 000 Sendern einer Quelle im Angebot,
wie im Mockup). Der Weg danach: Senderliste, «Alle 470 abwählen», die gewünschten Gruppen wählen, «Übernehmen …».
Der Dialog nennt, was wegfällt; die Gruppen aus dieser Quelle, die dabei leer werden, fallen von selbst weg.
Das löst Marcos ersten Satz ohne Handarbeit je Gruppe.

**Eingefrorener Stand** (Regel 5): `testdata/db/fernsehen-13.sql`, der Stand nach Migration 00107. Gebaut
(14.1) wie `fernsehen-1.sql`: `fernsehen-1.sql` eingespielt, mit `store.Open` bis 00107 migriert, per SQL mit
erfundenen Zeilen gefüllt, wie die Verwaltung sie bis Paket 13 schrieb (Adressen `.example`, mit einem
Wegwerfschlüssel verschlüsselt), dann `store.Dump`; Einzelheiten in `testdata/db/README.md`. Inhalt: eine Liste mit drei Gruppen, eine davon in `disabledGroups` (Sender
ausgeschaltet, mit Nummer), ein Sender mit eigenem Namen, einer bereitgehalten, einer mit Zuordnung von Hand,
ein Favorit, ein fehlender Sender, eine von Hand gelöschte Gruppe, eine eigene Gruppe, eine einzelne Adresse und
ein Xtream-Zugang mit erfundenen Zugangsdaten. Test `TestFrozenFernsehen13Migrates` nach dem Muster der
`frozen_*_test.go`. Vor dem Lauf sichert der Server die Datenbank wie immer mit `VACUUM INTO`.

#### 20.3.4 Abgleich (M3U und Xtream)

Ein Weg für beide (`syncLocked`), dieselbe Sperre je Quelle wie bisher, eine Transaktion.

| Fall | Was geschieht |
|---|---|
| Schutzregel (K31-F-04) | zählt weiter gegen die ganze Liste: die nicht fehlenden Einträge statt der Sender. «Weniger als die Hälfte» bedeutet dasselbe wie vorher |
| Neue Gruppe der Quelle | Zeile in `live_source_groups`, `is_new = 1`, nicht gewählt |
| Neuer Eintrag in einer gewählten Gruppe | Eintrag (`is_new = 0`) und Sender: eingeschaltet, Nummer nach 9.3 (aus der Liste, wenn frei, sonst hinter dem letzten Sender), am Ende der Zielgruppe. Ist das Ziel gelöscht, legt der Server die Gruppe `group_name` am Ende an (gibt es eine Gruppe dieses Namens ohne Gross/Klein, nimmt er sie), Herkunft diese Quelle. Kein Ziel: ohne Gruppe |
| Neuer Eintrag in einer anderen Gruppe | nur der Eintrag, `is_new = 1` |
| Bekannter Eintrag, nicht im Angebot | Quellwerte aktualisieren; er kommt nicht herein, auch wenn seine Gruppe gewählt ist (die Ausnahme bleibt) |
| Bekannter Eintrag im Angebot | Quellwerte auf Eintrag und Sender (wie `UpdateLiveListChannel` heute); eigene Angaben bleiben (K31-F-03) |
| Eintrag fehlt | `missing_since` auf Eintrag und Sender (nicht schaubar, wie bisher). Nach 14 Tagen wird der Eintrag gelöscht, der Sender mit ihm; eine Gruppe der Quelle ohne Einträge wird gelöscht. Kommt er vorher zurück, ist alles wie zuvor |
| Erstes Lesen beim Anlegen | nichts ist «neu». Mit «Alles übernehmen» sind alle Gruppen gewählt und alle Einträge kommen herein (Nummern nach 9.3; je Gruppe der Quelle die bestehende Gruppe mit dem vorgeschlagenen Namen, sonst eine neue mit diesem Namen, wie `takeAll` im Mockup). Mit «Auswählen …» ist nichts gewählt und nichts im Angebot |
| Danach | `list_version` + 1, wenn sich Einträge geändert haben; Katalog neu laden; Logo-Job anstellen (wie bisher); hat der Abgleich Sender ins Angebot gebracht, auch das Laden der Programmquellen (20.3.5, «Danach») |

**Ergebnis des Abgleichs** (`sync_report`, auch beim geplanten Abgleich): Zeit; geplant oder von Hand; neue
Sender in gewählten Gruppen; neue Sender in teils markierten Gruppen; neue Sender in Gruppen ohne Markierung
(20.3.12, Punkt 5); neue Gruppen mit der Zahl ihrer Sender; fehlende Einträge. Je Teil höchstens drei Titel und
die Zahl der übrigen. Den Satz baut der Browser aus diesen Zahlen mit den Wörtern der NOTIZEN; Teile mit null
fallen weg, ohne Neues steht «nichts Neues». Ein abgewiesener (Schutzregel) oder misslungener Abgleich
schreibt kein Ergebnis; er bleibt Zustand und Problem der Quelle wie bisher.

#### 20.3.5 Senderliste, Entwurf und «Übernehmen»

Das Modell ist das des Radios (Konzept 19, B4, `previewRadioOffer` und `applyRadioOffer`): Der Server hält
keinen Entwurf. Der Browser schickt den Entwurf als **Schritte**. Der Server wendet sie auf eine Kopie des
gespeicherten Stands an und antwortet mit der Senderliste, wie der Entwurf sie hat (Vorschau), oder speichert
sie (Übernehmen). Schritte sind relativ; darum übersteht ein Entwurf einen Abgleich dazwischen: Nach 409 holt
der Browser die Vorschau mit denselben Schritten neu und zeigt den Dialog wieder.

| Schritt | Wirkung im Entwurf |
|---|---|
| `groupMode` (Gruppen, `all`, `marked` oder `none`) | `all`: gewählt, alle Einträge markiert. `marked`: nicht gewählt, Markierungen bleiben. `none`: nicht gewählt, alle demarkiert |
| `groupModeMatching` (Filter der Gruppen, Modus, ausser diesen Gruppen) | dasselbe für alle Gruppen, die zum Filter passen («Alle n wählen / abwählen») |
| `mark`, `demark` (höchstens 5 000 Einträge) | einzelne Einträge; demarkieren in einer gewählten Gruppe ergibt eine Ausnahme |
| `markMatching`, `demarkMatching` (Filter, ausser diesen Einträgen) | alle Treffer eines Filters, auch nicht geladene; nie eine Liste von 24 000 Kennungen |

Höchstens 200 Schritte je Anfrage; unbekannte Kennungen ändern nichts.

**Lesen von 25 000 Einträgen** [A, nicht gemessen]: Der Server liest die Einträge einer Quelle mit einer Abfrage
über den Index `(source_id, …)` in kompakte Werte (Kennung, Gruppe, im Angebot, neu, fehlend, Präfix, Qualität,
Ersatzsender, Logo in der Quelle, Programmkennung, Suchtext klein geschrieben). Er wendet die Schritte an und
filtert, zählt und schneidet in **einem** Durchlauf in Go. Gerechnet (nicht gemessen) sind das um 150 Byte je
Eintrag mit Suchtext und Entwurf, rund 4 MB je Quelle. Diesen Stand hält der Server für die zuletzt gelesene Quelle
im Speicher, mit `list_version` gekennzeichnet (dazu der geladene Katalog und ein Zähler der Schreibvorgänge der
Senderliste, weil «Nicht mehr als neu zeigen» die Version nicht hebt), bis eine andere Quelle gelesen wird, die
Version sich ändert oder 10 Minuten nichts kommt; sonst
läse jede Seite beim Scrollen dieselben 25 000 Zeilen neu. Warum nicht alles in SQL: Die Zahlen je Filterwert
«ohne die eigene Wahl» (wie `runFilter` im Mockup) bräuchten je Filter eine eigene Gruppierung über alle Zeilen,
rund zwölf Abfragen je Seite, und der Entwurf steht ohnehin nicht in der Datenbank. Geblättert wird mit Versatz
und Länge (`offset`, `limit` bis 100) wie `web/src/lib/pagedList.ts`; Seite 0 trägt Trefferzahl, Gesamtzahl und
die Zahlen je Filterwert. Blättern über Schlüssel lohnt nicht, weil die Liste je Anfrage ohnehin ganz gerechnet
wird. Die Gruppen der Senderliste kommen ebenso in Seiten, weil eine Quelle eine Gruppe je Sender haben kann.

**Suche:** mehrere Wörter, alle müssen passen, «-wort» schliesst aus, ohne Gross/Klein; gesucht wird im Namen
aus der Quelle, im eigenen Namen, im Titel der Gruppe der Quelle und in den Gruppen der Zuschauer (`hayOf` im
Mockup).

**Filter** (eine Form für «Sender» und Senderliste, `LiveChannelFilter`): innerhalb eines Filters «oder»,
zwischen Filtern «und». Gemeinsam: Quelle, Gruppe der Quelle, Präfix, Qualität, Ersatzsender. Nur «Sender»:
Gruppe (auch «In keiner Gruppe»), Zustand (wirksam an, ausgeschaltet, Gruppe ausgeblendet, fehlt in der Quelle,
nicht abspielbar), Programmdaten (aus Kennung, aus Namen, von Hand, veraltet, mit Vorschlag, keine, wird
geladen), Logo (da, wird geholt, ohne), Bereithalten, «neu im Angebot seit» (für «Diese Sender zeigen»). Nur
Senderliste: Gruppe (oder «Alle n Sender der Quelle durchsuchen»), Markierung (markiert, ausgenommen, nicht
markiert), Neu, Entwurf (geändert, unverändert), Logo in der Quelle, Programmkennung.

**Übernehmen** schickt dieselben Schritte, dazu je gewählter Gruppe mit neuen Sendern das Ziel (bestehende
Gruppe, neue Gruppe mit Namen, keine), das Ziel einzeln markierter Sender, «Nummern ab» und `list_version`.
Fehlt ein Ziel (der Dialog zeigt fünf Gruppen; «Die übrigen … Gruppen bekommen je eine neue Gruppe mit ihrem
Namen ohne Präfix»), gilt: das gespeicherte Ziel der Gruppe, sonst die bestehende Gruppe mit dem vorgeschlagenen
Namen (ohne Gross/Klein), sonst eine neue Gruppe dieses Namens mit Herkunft dieser Quelle. Ist ein neuer Name
schon vergeben, wird die bestehende Gruppe Ziel (`resolveGroup` im Mockup). «Nummern ab» ist vorgegeben mit der
letzten Nummer plus eins; die neuen Sender bekommen fortlaufende Nummern in der Reihenfolge Gruppe der Quelle,
dann Eintrag, vergebene Nummern werden übersprungen, über 99999 lehnt der Server ab. Alles in einer
Transaktion, `list_version` + 1, dann Katalog neu laden.

Die **Vorschau** liefert, was Leiste und Dialog sagen: dazu, weg, neu gewählt, nicht mehr gewählt; je gewählter
Gruppe mit neuen Sendern Titel, Zustand (Zahl, markiert, Ausnahmen) und Zielvorschlag; die Zahl einzeln
markierter Sender; die Nummern von «Nummern ab» bis zur letzten. Für Sender, die wegfallen, liefert sie die
**Fakten des Herausnehmens** (`LiveRemovalFacts`): wer gerade schaut (aus dem Speicher des Dienstes, höchstens
vier Zeilen und die Zahl), frei werdende Nummern (Zahl, kleinste, grösste), Plätze in eigenen Gruppen (bis drei
Gruppen mit Zahl), Bereithalten, Favoriten, Gruppen aus der Quelle, die leer werden und wegfallen, gewählte
Gruppen, in denen sie Ausnahmen werden, eigene Namen und bestätigte Zuordnungen, die gespeichert bleiben, und
was von dieser Quelle im Angebot bleibt (Zahl und bis drei Gruppen). Dieselben Fakten liefert der Probelauf von
«Aus dem Angebot nehmen» unter «Sender».

**«neu»** entsteht nur beim Abgleich, nicht beim Anlegen und nicht durch die Migration. Es verschwindet, wenn
der Eintrag übernommen wird, oder mit «Bei n nicht mehr «neu» zeigen» für die Treffer eines Filters (sofort,
ohne Entwurf, wie im Mockup). Eine Gruppe ist «neu», bis sie keinen neuen Eintrag mehr hat oder einer ihrer
Einträge übernommen ist. Keine Frist (Marcos Antwort).

**Danach** (nach «Übernehmen» und nach einem Abgleich, der Sender ins Angebot brachte): Der Server stellt das
Laden jeder Programmquelle an (ein Job je Quelle; die vorhandene Entdoppelung verhindert Doppeltes) und danach
den Logo-Job. Die Programmdaten warten nicht auf die Logos, weil der Logo-Job in Portionen von 100 arbeitet und
sich hinten anstellt (Paket 6, Nachtrag vom 16. Dezember 2026). Sendungen speichert der Server wie bisher nur
für zugeordnete eingeschaltete Sender, also nur für das Angebot.

**«Unterwegs»** braucht keinen neuen Speicher. «Seit» ist die jüngste `created_at` in `live_channels`; ein
Übernehmen schreibt alle seine Sender mit derselben Zeit. Dazu: die Zahl dieser Sender, ihre Logos (da, wird
geholt, ohne, misslungen), je Programmquelle der Zustand (wartet, lädt, fertig, misslungen) mit Fortschritt,
soweit der bekannt ist (gelesene Bytes zur angekündigten Grösse; ohne Grösse nur der Zustand), und die Zahl der
Logos, die für das ganze Angebot noch ausstehen (der Fall «Heute: alles hereingekommen»). «Diese Sender zeigen»
setzt den Filter «neu im Angebot seit».

#### 20.3.6 Vertrag

Der Vertrag bleibt **1.59.0**. Nichts davon ist veröffentlicht (main trägt 1.45.0, Tag v1.45.1), und Konzept 31
kommt als ein Release, wie die Pakete 9 bis 13. Darum wird ersetzt, wo es einfacher ist. Jede neue Operation
trägt `x-visibility: admin`, keine trägt `x-clients`, jede bekommt ihren Eintrag im Vertragstest
(`TestContractCoversEveryOperation`, Regel 7). Keine Operation mit `x-clients` ändert sich: `/live/channels`,
`/live/guide`, Strom, HLS, Logo, Favoriten und Pause lesen `live_channels` wie bisher. `TestXClientsCompatibility`
bleibt unberührt, `docs/dev/VERTRAEGLICHKEIT.md` greift nicht.

Neu:

| Operation | Pfad | Zweck |
|---|---|---|
| `listLiveSourceGroups` | `POST /admin/live/sources/{sourceId}/list/groups` | Gruppen der Senderliste, wie der Entwurf sie hat: Suche, «Alle / Im Angebot / Mit Neuem», Präfix, Seiten; je Gruppe gesamt, markiert, Ausnahmen, neu, Zustand (`all`, `marked`, `none`) und Zielvorschlag; Seite 0 mit den Präfixen und ihren Zahlen. Körper: Schritte und Filter |
| `previewLiveSourceList` | `POST /admin/live/sources/{sourceId}/list/preview` | Einträge, wie der Entwurf sie hat (Filter, Seiten, Zahlen je Filterwert auf Seite 0), und die Zusammenfassung für Leiste und Dialog samt `LiveRemovalFacts` und Nummern |
| `applyLiveSourceList` | `POST /admin/live/sources/{sourceId}/list/apply` | Schritte, Ziele, «Nummern ab», `listVersion` speichern; Antwort: dazu, weg, angelegte und weggefallene Gruppen |
| `markLiveSourceEntriesSeen` | `POST /admin/live/sources/{sourceId}/list/seen` | «nicht mehr als neu zeigen» für die Treffer eines Filters (ausser Kennungen) oder für Kennungen; Antwort: Zahl |
| `dismissLiveSyncReport` | `DELETE /admin/live/sources/{sourceId}/sync-report` | Ergebnis des Abgleichs schliessen |
| `searchLiveAdminChannels` | `POST /admin/live/channels/search` | Liste «Sender»: Filter, Sortierung (Nummer, Name, Quelle und Gruppe), Seiten; Seite 0 mit Trefferzahl, Zahl im Angebot und Zahlen je Filterwert; mit Suche dazu je Quelle die Zahl passender Einträge ausserhalb des Angebots («Nicht im Angebot, aber in der Senderliste …», auch für «Sender hinzufügen …») |
| `moveLiveGroup` | `PUT /admin/live/groups/{groupId}/position` | Gruppe an Stelle n (1 bis Zahl der Gruppen; «Ganz nach oben / unten» sind 1 und n) |
| `updateLiveGroups` | `PATCH /admin/live/groups` | mehrere Gruppen ein- oder ausblenden (Kennungen) |
| `deleteLiveGroups` | `POST /admin/live/groups/delete` | mehrere Gruppen löschen; mit `dryRun` die Zahl der betroffenen Sender und welche Gruppen der Server beim nächsten neuen Sender wieder anlegt |
| `getLiveUnderway` | `GET /admin/live/underway` | der Streifen «Unterwegs» (20.3.5) |

Ersetzt oder erweitert:

| Bisher | Neu | Warum |
|---|---|---|
| `listLiveAdminChannels` (`GET /admin/live/channels`, ganze Liste, ein `filter`) | entfällt, ersetzt durch `searchLiveAdminChannels` | 25 000 Zeilen im Browser waren der Engpass; zwei Wege für dieselbe Liste wären doppelter Bau. Die Nutzer im Web (Sender, Spalte «Alle Sender» von «Sender ordnen», Programmdaten, erster Sender nach dem Anlegen) gehen auf die neue Operation |
| `updateLiveChannels`: `ids` mit `enabled`, `keepWarm`, `addGroupId`, `removeGroupId` | entweder `ids` (höchstens 5 000) oder `selection` (`filter` und `exceptIds`); genau eine Änderung je Anfrage: `enabled`, `keepWarm`, `addGroupId` oder `addGroupName` (legt die Gruppe an), `removeGroupId`, `numberFrom` mit `numberOrder` (`number`, `name`), `epg` (`confirmSuggestions`, `searchSource` mit Programmquelle, `none`) oder `takeOut`. `dryRun` antwortet mit dem Plan, ohne zu speichern: Zahl; Nummern (die ersten vier und die letzte, übersprungene, über 99999); bei `takeOut` `LiveRemovalFacts`; bei `enabled: false` wer gerade schaut | «Alle n Treffer auswählen» und die Dialoge des Mockups über einen Weg statt sechs Operationen. Mehrere Änderungen in einer Anfrage nutzt das Web nicht |
| `disabledGroups` in `LiveSource`, `LiveSourceCreate`, `LiveSourceUpdate` | entfällt; neu `LiveSourceCreate.take` (`all` oder `choose`, Pflicht bei Liste und Xtream) und der Teil `take` von `createLiveSourceFile` | Marcos Entscheid: nichts kommt von selbst |
| `LiveSource` | neu `offer` (gesamt, im Angebot, gewählte Gruppen, teils markierte Gruppen, einzeln markierte Sender, neue Gruppen, neue Einträge), `syncReport` (`LiveSyncReport`), `listVersion` | Karte unter «Quellen» und Kopf der Senderliste |
| `LiveSyncResult` | neu `report` | das Ergebnis gleich nach «Abgleichen» |
| `LiveAdminChannel` | neu `sourceGroupTitle`, `sourceGroupChosen`, `addedAt`, `logo` (`ok`, `pending`, `none`, `failed`) | Dialog des Senders («Gruppe der Quelle … (gewählt)»), Spalten, Filter |
| `LiveAdminGroup` | neu `originSourceId` und `recreatedBy` (Zahl gewählter Gruppen der Quelle mit dieser Gruppe als Ziel) | Filter «Herkunft»; Hinweis beim Löschen (9.3) |
| Zähler von `listLiveEpg` | neu `byId`, `byName`, `manual`, `stale`, `loading` | Kacheln «Zugeordnet (aus Kennung · aus Namen · von Hand), Veraltet, Mit Vorschlag, Keine, Wird geladen» (13.3, Punkt 5) |
| `LiveEpgSource` | neu `progress` (0 bis 1, nur bei bekannter Grösse) | NOTIZEN: «eine Programmquelle einzeln laden, mit Zustand und Fortschritt» |

Unverändert: `probeLiveSource` liefert schon `channels` und `groups`; die Zahl der Gruppen ist die Länge der
Liste. Die Vorwahl «unter 200 Sendern ‹Alles übernehmen›, ab 200 ‹Auswählen …›» ist nur die Vorwahl im
Formular; entscheiden tut Marco. `listLiveGroups` bleibt ganz (höchstens 2 000 Gruppen nach
`createLiveGroup`); die Gruppen filtert der Browser selbst, Sammeländerungen gehen über Kennungen.

**Beim Bau festgelegt (Paket 14.4):**

- `markLiveSourceEntriesSeen` und `updateLiveGroups` antworten mit `LiveChannelsUpdated` (`updated` ist die
  Zahl); ein eigenes Schema hätte dasselbe Feld getragen.
- `dismissLiveSyncReport` antwortet für jede bestehende Quelle mit 204, auch für eine einzelne Adresse oder eine
  Programmquelle (es gibt dort keinen Bericht zu schliessen); nur eine unbekannte Quelle ist 404.
- Sortierung `source` von `searchLiveAdminChannels`: nach Quelle (Kennung), dann Titel der Gruppe der Quelle,
  dann Nummer.
- `take` gibt es nur beim Anlegen (`LiveSourceCreate`, Teil `take` von `createLiveSourceFile`);
  `LiveSourceUpdate` hat keins. Bei einer einzelnen Adresse übergeht der Server `take`.
- Suchtext und Wertelisten der Filter (Senderliste und «Sender») haben gemeinsame Grenzen: höchstens 200 Zeichen
  und 10 Wörter, höchstens 500 Werte je Liste; mehr ist 422 `invalid_value` auf `q`, `filter` oder, in einem
  Schritt, `steps` (bei `selection` auf `selection`).
- Grenze des Körpers: 4 MiB für die vier Operationen der Senderliste (bis 200 Schritte mit je bis zu 5 000
  Kennungen), 1 MiB wie bisher für `updateLiveChannels`; die übrigen bleiben bei 64 KiB (2 000 Kennungen von
  Gruppen sind etwa 24 KB); `searchLiveAdminChannels` 256 KiB (der grösste Filter, drei Listen mit je 500
  Kennungen, 500 Präfixe und der Suchtext, sind etwa 40 KB, dazu `withinIds` mit bis zu 5 000 Kennungen
  etwa 100 KB; Nachtrag nach der Prüfung vom 17. Dezember 2026). Überlegt, nicht gemessen.
- Nachtrag nach der Prüfung vom 17. Dezember 2026: `LiveChannelSelection.expected` (Pflicht) ist die Zahl der
  Sender, die der Dialog zeigte; der Server löst die Auswahl in der Schreibtransaktion neu auf. Ein Probelauf
  übergeht `expected`. `LiveListSeen.listVersion` (Pflicht) wie beim Übernehmen. `LiveGroupsDeleted` trägt
  `becomeVisible`: eingeschaltete Sender, deren Gruppen alle ausgeblendet sind und gelöscht werden. `offset`
  der drei Seitenabfragen höchstens 1 000 000, ein Präfix im Filter höchstens 8 Zeichen. Mehr als 5 000 `ids`
  sind 422 auf `ids` mit dem Code `too_long`. `searchLiveAdminChannels` nimmt `withinIds` (bis 5 000
  Kennungen, je einmal): Die erste Seite nennt in `withinMatching` die davon, die zum Filter passen, in der
  gegebenen Reihenfolge. Damit prüft «Sender» nach einem Filterwechsel die Auswahl in einer Abfrage statt
  mit Probeläufen.

#### 20.3.7 Ablehnungen und Fehler

| Handlung | Antwort |
|---|---|
| Senderliste lesen, Vorschau, Übernehmen, «neu» zurücksetzen, Ergebnis schliessen: unbekannte Quelle | 404 `not_found` |
| dieselben (ausser «Ergebnis schliessen», das 204 antwortet) bei einer einzelnen Adresse oder einer Programmquelle | 409 `no_source_list` (neu) |
| Übernehmen, während sich die Senderliste geändert hat | 409 `live_list_changed` (neu); der Browser holt die Vorschau mit denselben Schritten und zeigt den Dialog wieder |
| «Nicht mehr als neu zeigen» mit einer anderen `listVersion` | 409 `live_list_changed`, nichts geändert |
| Sammeländerung nach Auswahl: beim Schreiben passen nicht mehr `expected` Sender | 409 `live_selection_changed` (neu), nichts geändert; ein Probelauf antwortet mit dem, was er findet |
| Seiten: `offset` über 1 000 000; Filter: ein Präfix über 8 Zeichen | 422 `validation_failed`, Feld `offset` oder `filter` (`q` bei der Suche) |
| ein Schritt ungültig, zu viele Schritte oder Kennungen, Filter ungültig | 422 `validation_failed`, Felder `steps`, `filter` |
| «Nummern ab» ausserhalb 1 bis 99999, oder die letzte Nummer läge darüber | 422 `validation_failed`, Feld `numberFrom`, Codes `invalid_value` und `numbers_exceed_max` (neu) |
| Ziel ist eine unbekannte Gruppe | 422 `validation_failed`, Feld `targets` |
| Sammeländerung: Bereithalten über Plätze minus eins | 422 `keep_warm_exceeds_slots` (wie bisher); der Satz nennt Quelle und Plätze wie im Mockup |
| Sammeländerung: keine oder mehr als eine Änderung | 422 `validation_failed`, Feld `change` |
| Sammeländerung: unbekannte Gruppe | 404 `not_found` (wie bisher) |
| Gruppe an eine Stelle ausserhalb verschieben | 422 `validation_failed`, Feld `position` |
| Ergebnis schliessen, das es nicht mehr gibt | 204 |

**Regel 13:** Nichts Neues wirkt nach aussen. Senderliste, Übernehmen, Sammeländerungen und «Unterwegs»
schreiben nur in die Datenbank und, beim Herausnehmen, im Zwischenspeicher der Logos (bleibt in der
Installation). Logos und Programmdaten holen weiter nur die bestehenden Jobs mit GET (Stellenart `live`, «liest
nur»). Darum kein 409 `sandbox` und kein Medienordner. `sites.txt` bekommt nur dann einen Eintrag, wenn
`TestSandboxCoversEveryOutwardSite` das Löschen des Logo-Ordners als Stelle meldet; er heisst dann «inside».

Fehler stehen dort, wo gehandelt wurde, mit `role="alert"` und «Schliessen» (Regel des Mockups); der Server
liefert nur Code und Felder, die Sätze stehen in `web/src/locales`.

#### 20.3.8 Web

Seiten unter `/admin/tv` nach dem Mockup. Wörter aus der Tabelle «Wörter» der NOTIZEN, Sätze aus den
Bildschirmen des Mockups, Zahlen über `intlLocale` (Sendernummern ohne Trennzeichen).

| Seite | Inhalt | Bausteine |
|---|---|---|
| Quellen (`SourcesTab`) | je Quelle «n von m im Angebot» mit Balken, «n gewählt · n teils markiert», Link auf Neues, «Senderliste», «Abgleichen», «Bearbeiten», «Entfernen»; darunter das Ergebnis des Abgleichs mit «Schliessen» | `ProgressBar`, `Notice`, `Button` |
| Quelle hinzufügen und bearbeiten (`SourceDialog`) | ein Formular. Nach der Prüfung «n Sender in m Gruppen» und die Wahl «Alles übernehmen» / «Auswählen …», vorgewählt nach 200; danach «Ersten Sender abspielen» oder die Senderliste mit dem Hinweis im Kopf. Das Abwählen von Gruppen im Formular entfällt | `RadioGroup`, `Dialog` |
| Senderliste (neue Route `/admin/tv/sources/$sourceId`) | Kopf als Karte, «Unterwegs», links die Gruppen der Quelle, rechts die Sender der Gruppe mit den drei Knöpfen der Gruppe und den Ausnahmen, Filter wie bei «Sender». Unter 1100 px zuerst die Gruppen, dann die Sender einer Gruppe als eigener Schritt mit «Alle Gruppen». Leiste des Entwurfs am unteren Rand (unter 700 px fest und einzeilig mit «Mehr»); Dialog «Übernehmen» | `DataTable … virtual` mit `usePagedList`, neu `FacetPanel`, `DraftBar`, `ComboField` |
| Sender (`ChannelsTab`) | Filterspalte, Chips der aktiven Filter mit «Alle Filter zurücksetzen», Trefferzahl im Titel, Sortierung, Spalten Nr., Name, Gruppen, Programmdaten, Ein, Bereithalten, Bearbeiten; Auswahl über alle Treffer; Leiste der Auswahl (klebt unten, Entscheid vom 17. Dezember 2026) mit den Aktionen des Mockups und ihren Dialogen; «Sender hinzufügen …»; «Nicht im Angebot, aber in der Senderliste …»; «Fehlt in der Quelle seit n Tagen»; «In der Senderliste aufräumen» | `ActiveFilters`, neu `FacetPanel`, `BulkBar`, `ComboField`, `DataTable … virtual` |
| Gruppen (`GroupsTab`) | Suche, Herkunft, «Alle / Eingeblendete / Ausgeblendete / Leere», Auswahl über alle Treffer, Ausblenden, Einblenden, Löschen …, Pfeile und «Verschieben …» (Feld mit Nummer, «Ganz nach oben / unten»). «Sender ordnen» bleibt; seine Spalte «Alle Sender» lädt in Seiten über `searchLiveAdminChannels` | neu `BulkBar`, `DataTable` |
| Programmdaten (`GuideTab`) | Kacheln Zugeordnet (aus Kennung · aus Namen · von Hand), Veraltet, Mit Vorschlag, Keine, Wird geladen; jede Programmquelle einzeln laden, mit Zustand und Fortschritt | `StatusStrip`, `StatTile`, `ProgressBar` |
| Unterwegs (Streifen über Senderliste und Sender, `Underway.tsx`) | eine Zeile mit «Einzelheiten»; nach «Übernehmen» geht der Fokus auf seinen Titel (ohne neue Sender auf den Titel der Senderliste); «Diese Sender zeigen» als eigener Chip | `Notice`, `ProgressBar` |

Neu in `web/src/ui`, je mit Story und Unit-Test. Regel 9: dieselben Bausteine für Verwaltung und Zuschauer,
keine Farbe und kein Text im Baustein, Texte kommen als Eigenschaften.

| Baustein | Was er kann | Warum neu |
|---|---|---|
| `ComboField` | durchsuchbares Auswahlfeld auf `ComboBox` von react-aria-components: tippen filtert, Pfeile wählen, Enter übernimmt, Escape schliesst nur die Liste; erster Eintrag «Neue Gruppe «getippter Name»», ohne Eingabe «Neue Gruppe …» und «Keine Gruppe (nur in «Alle»)» oben | es gibt noch keinen; jede Gruppenwahl in Dialogen (NOTIZEN, «Gruppenwahl in Dialogen») |
| `FacetPanel` | eine Filterspalte: Suche, Filter mit Werten und Zahlen, bei vielen Werten durchsuchbar (Gruppe der Quelle, Gruppe); schmal als `FilterSheet` | **ein** Filterbaustein für «Sender» und Senderliste. `FacetSelect` des Radios ist ein Knopf mit Popover für wenige Werte und bleibt, wie er ist |
| `BulkBar` | «n ausgewählt», «Alle n Treffer auswählen», «Auswahl aufheben», der Hinweis nach einem Filterwechsel, der Fehler der Sammelaktion mit `role="alert"`, die Aktionen (breit als Knöpfe, schmal als Auswahl mit «Ausführen»); klebt unten wie die Entwurfsleiste, in `BulkDock` (Entscheid vom 17. Dezember 2026, abweichend vom Mockup). Das Dock hält Platz so hoch wie die Leiste frei, auf «Sender» am Ende der Liste, auf «Gruppen» am Ende des Reiters nach «Sender ordnen»; der Platz schrumpft nur unterhalb des Fensters. An ihrer Stelle zeigt es nach einem Filterwechsel eine ruhige Zeile mit «Schliessen» («Die Auswahl ist aufgehoben …» auf «Sender», «n ausgewählte Gruppen passen nicht zum neuen Filter …» auf «Gruppen»). Kommt die Leiste über die Zeile mit dem Fokus oder die eben angeklickte Zeile, rückt diese über sie; nach einer Sammelaktion und nach «Auswahl aufheben» geht der Fokus auf eine sichtbare Zeile, die Seite bleibt stehen. Was getan ist, steht in derselben ruhigen Zeile, mit «Schliessen», nicht in der Statuszeile über den Reitern, die die Zeilen um ihre Höhe verschob (Marcos Entscheid vom 17. Dezember 2026, «Unten, am Platz der Leiste»): die Meldung einer Sammelaktion und, nach Lesart des Koordinators (Marco gemeldet), auch die Meldungen einzelner Zeilen (Sender schalten, bereithalten, prüfen, speichern; Gruppen aus- und einblenden, verschieben, anlegen, umbenennen, löschen, «Sender ordnen»). Ohne Auswahl steht sie am Platz der Leiste, bei stehender Auswahl als eigene Zeile über der Leiste; die neueste Meldung gilt, die Zeile der abgewählten Gruppen in der Leiste bleibt unberührt. Die nächste Änderung der Auswahl oder des Filters oder «Schliessen» nimmt sie weg. Jede Meldung hat eine eigene Kennung, derselbe Text zweimal wird zweimal gesagt; der Bereich `role="status"` steht vor dem Text. «Schliessen» gibt den Fokus ohne Scrollen zurück zum zuletzt fokussierten Element ausserhalb des Docks, wenn es im Fenster ist, sonst einer Zeile im Fenster, sonst einem Bedienelement im Fenster daneben, sonst dem Tabstopp der Liste. Ein nach einer Aktion in der Liste verlorener Fokus geht ohne Scrollen an eine Zeile im Fenster, sonst an den Tabstopp der Liste, der auch ausserhalb des Fensters liegen kann (der Preis dafür, dass nichts springt). Suche oder h1 nur ohne Zeilen, auch dann ohne Scrollen. Sobald «Sender» oder «Gruppen» der gezeigte Reiter wird (Klick, Zurück/Vorwärts, Link), leert sich die Statuszeile der Seite. Kommt die Zeile über das Bedienelement mit dem Fokus (ganz am Ende der Seite), rückt dieses über das Dock, wie bei der Leiste. Offen wie vorher: eine Meldung bei offenem modalem Dialog («Prüfen») hört der Screenreader nicht. Fehler und Ablehnungen bleiben unter der Zeile, in der Leiste oder im Dialog. Erscheint eine Ablehnung, während die Seite ganz am Ende steht und der Fokus in der Leiste ist, darf die gewachsene Leiste die letzte Zeile verdecken, bis man scrollt: selten, ein Scrollen zeigt die Zeile, die Seite hat den Platz; nichts gebaut (Marcos Entscheid vom 17. Dezember 2026, «So lassen»). In jeder Tabelle der Verwaltung scrollen ↑ an der ersten und ↓ an der letzten Zeile die Seite nicht mehr (der Fokus bleibt); bewusst in Kauf genommen: ↓ an der letzten Zeile führt nicht mehr zum Inhalt unter der Tabelle, Bild ab, Leertaste und Tab schon | Sender und Gruppen |
| `DraftBar` | Leiste des Entwurfs mit den Worten, «Nur Änderungen zeigen», «Verwerfen», «Übernehmen …»; `position: sticky; bottom`, unter 700 px fest und einzeilig mit «Mehr» | wie `.offerBar` in `OfferTab.tsx`; das Radio bleibt unverändert (NOTIZEN: «Radio ändert das Mockup nicht») |

Die Auswahl («Kennungen» oder «nach Filter, ausser diesen»; nach einem Filterwechsel bleibt ausgewählt, was noch
passt, und die Zahl der Herausgefallenen steht auf dem Bildschirm) ist eine reine Funktion in
`web/src/lib/selection.ts` mit Unit-Test. Neue Grössen braucht es nicht: 44 px für Berührziele gibt es schon
(`space.json`, über `control.height`). Keine neuen Farben (NOTIZEN, «Tokens»).

Tastatur und Fokus nach den NOTIZEN: jede lange Liste eine Zeile im Tab-Ablauf; Pfeile, Bild auf und ab, Pos1
und Ende auch zu Zeilen, die erst geladen werden (`useVirtualPlaces`); Leertaste wählt, Umschalt+Leertaste bis
zur zuletzt gewählten; `scroll-padding-top` und `scroll-padding-bottom` für die klebenden Leisten;
`aria-rowcount` und `aria-rowindex`; Escape schliesst Dialoge und gibt den Fokus an den Auslöser zurück.

Ein Playwright-Tastaturtest je Seite (Regel 8), in Chromium und Firefox, gegen Listen aus Dateien mit Adressen
`.example` wie seit Paket 4. Die grosse Liste erzeugt der Test selbst (etwa 600 Einträge in 30 Gruppen: über 200
für die Vorwahl, über 100 für das Nachladen); sie prüft Verhalten, nicht Geschwindigkeit.

| Spec | prüft |
|---|---|
| `admin-tv-sources.spec.ts` (neu) | Quellen, Formular mit der Wahl und der Vorwahl nach Grösse, Ergebnis des Abgleichs schliessen, Fokus |
| `admin-tv-list.spec.ts` (neu) | Gruppen und Sender mit Pfeilen, Pos1 und Ende über die Ladegrenze, Knöpfe der Gruppe, Ausnahme, Leiste des Entwurfs, Dialog «Übernehmen» mit `ComboField`, Fokus auf «Unterwegs», schmale Ansicht mit «Alle Gruppen» |
| `admin-tv-channels.spec.ts` (umgebaut) | Filterspalte, Chips, Auswahl aller Treffer, Leiste der Auswahl, Dialoge, Ablehnung unter der Zeile |
| `admin-tv-groups.spec.ts` (umgebaut) | Filter, Auswahl, Sammelaktionen, «Verschieben …» |
| `admin-tv-guide.spec.ts` (ergänzt) | Kacheln, einzelnes Laden |

Unit-Tests (Vitest): Filter in Adresse und Anfrage, Worte des Entwurfs und des Abgleichsergebnisses aus den
Zahlen, Auswahl, Vorwahl nach 200, die vier neuen Bausteine.

#### 20.3.9 Tests im Server

Je Verhalten der NOTIZEN ein benannter Test, im Paket `internal/live`, wo nicht anders genannt.

| Test | Verhalten |
|---|---|
| `TestFrozenFernsehen13Migrates` (`internal/store`) | Migration 00108 gegen `fernsehen-13.sql`: jeder Sender bleibt mit Nummer, Gruppen, Platz, Ein/Aus, Bereithalten, Zuordnung und Favorit; Einträge gleich Sender; gewählt ausser `disabledGroups`; Ziel und Herkunft; gelöschte Gruppe mit Namen zum Wiederanlegen; `foreign_key_check` leer |
| `TestDeriveFromName` | Präfix, Qualität, Ersatzsender, Namensvorschlag als Tabelle («CH\| SPORT ALPIN» → «Sport Alpin», HD und 4K bleiben, gemischte Schreibweise bleibt) |
| `TestDeriveBackfill` | Einträge mit `derived = 0` sind nach dem Start gefüllt |
| `TestSyncChosenGroupFollows` | neuer Eintrag einer gewählten Gruppe: im Angebot, eingeschaltet, Nummer nach 9.3, am Ende der Zielgruppe |
| `TestSyncKeepsExceptions` | ein demarkierter Eintrag einer gewählten Gruppe kommt nicht zurück |
| `TestSyncMarkedGroupDoesNotFollow` | neuer Eintrag einer teils markierten Gruppe: nur in der Senderliste, «neu» |
| `TestSyncNewGroupOnlyInList` | neue Gruppe: «neu», nicht gewählt, nichts im Angebot |
| `TestSyncRecreatesDeletedGroup` | Ziel gelöscht: Gruppe am Ende wieder angelegt (9.3); Ziel «keine»: ohne Gruppe |
| `TestSyncMissingRemovedAfter14Days` | Eintrag und Sender fehlen und sind nach 14 Tagen weg, auch bei einer ganz verschwundenen Gruppe; zurück vor 14 Tagen: wie zuvor |
| `TestSyncProtectionCountsWholeList` | Schutzregel gegen die Zahl der Einträge |
| `TestSyncCarriesSourceValues` | geänderte Strom- und Logo-Adresse gehen auf Eintrag und Sender, eigene Angaben bleiben |
| `TestSyncReport` | Teile, Teile mit null fehlen, «nichts Neues», geplant oder von Hand, ersetzt durch den nächsten, geschlossen bleibt geschlossen, eine Abweisung schreibt keines |
| `TestCreateSourceTakeAllOrChoose` | «Alles übernehmen» und «Auswählen …»; nichts «neu» |
| `TestNewLifecycle` | «neu» nur nach einem Abgleich; weg durch Übernehmen; weg durch «nicht mehr als neu» nach Filter mit Ausnahmen; Gruppe «neu», bis kein neuer Eintrag mehr da ist oder einer übernommen ist; keine Frist (Uhr-Attrappe weit vorgestellt) |
| `TestListStepsDraft` | `groupMode` all, marked, none; `mark`, `demark`; `markMatching` mit Ausnahmen; `groupModeMatching`; der gespeicherte Stand bleibt unverändert |
| `TestListFacetsCountWithoutOwnChoice` | Zahlen je Filterwert wie `runFilter` im Mockup |
| `TestListSearchWords` | mehrere Wörter, «-wort», Gruppe der Quelle und Gruppen im Suchtext |
| `TestListPaging` | Seite 0 mit Zahlen, Versatz, letzte Seite; eine neue `list_version` erneuert den Stand im Speicher |
| `TestApplyNumbersFrom` | fortlaufend ab, vergebene übersprungen, Reihenfolge, über 99999 abgelehnt |
| `TestApplyTargets` | bestehende Gruppe, neuer Name, vergebener Name, keine, Vorgabe aus dem Vorschlag |
| `TestApplyVersionConflict` | Abgleich dazwischen: 409, nichts geändert |
| `TestTakeOutKeepsAndLoses` | Nummer, Gruppen, Bereithalten, Favoriten und Logo-Ordner weg; eigener Name und Zuordnung von Hand gespeichert und beim Wiederkommen angewandt |
| `TestTakeOutMakesException` | auch über «Sender»: die Gruppe bleibt gewählt, der nächste Abgleich bringt den Sender nicht zurück |
| `TestTakeOutDropsEmptySourceGroups` | leere Gruppen aus der Quelle fallen weg, eigene bleiben |
| `TestTakeOutEndsStreams` | Abruf, Wandlung und Pause eines herausgenommenen Senders enden sofort |
| `TestRemovalFacts` | Probelauf: Nummernbereich, eigene Gruppen, Bereithalten, Favoriten, wer schaut, was bleibt |
| `TestBulkBySelectionExcept` | jede Änderung über Filter mit `exceptIds` und über Kennungen; Sender einzelner Adressen bei `takeOut` übersprungen und gezählt |
| `TestBulkNumberPlan` | Probelauf und Ausführung nach Nummer und nach Name, übersprungene Nummern, über 99999 |
| `TestBulkEpg` | Vorschläge bestätigen; in einer Programmquelle suchen (noch nie geladen: Laden angestellt); keine |
| `TestAdminChannelSearch` | Trefferzahl, Zahl im Angebot, Zahlen je Filterwert, Sortierungen, «neu im Angebot seit», Zahlen ausserhalb des Angebots je Quelle |
| `TestGroupsBulkAndMove` | mehrere ein- und ausblenden und löschen, Probelauf, an Stelle 1, n und mittendrin |
| `TestDeleteGroupKeepsNameForRecreation` | der Name des Ziels bleibt für das Wiederanlegen |
| `TestUnderway` | seit, Logos, Zustände der Programmquellen, Fortschritt |
| `TestOnlyOfferedGetLogosAndGuide` | Einträge ausserhalb des Angebots: kein Logo-Abruf, keine Sendungen |
| Vertragstest (`internal/api`) | jede neue Operation im Register, `x-visibility: admin`, keine Antwort enthält eine Quelladresse (K31-S-01) |

#### 20.3.10 Baupakete

Jedes Paket baut und prüft ein Agent allein nach Stufe 1: `task server:lint`, die berührten Go-Tests
(`go test ./internal/<paket> -run …`), `task gen`, wo eine Quelle des Codegens geändert ist,
`task web:check:fast`, die berührten e2e-Specs mit `task e2e:quick -- <spec>` in Chromium und Firefox,
`task storybook:test` bei neuen Bausteinen. Er meldet Befehl, Ausgabe und Commit-SHA. Höchstens drei Schreiber
gleichzeitig, nie zwei an denselben Dateien; parallele Pakete in eigenen Worktrees und mit eigenen e2e-Ports.

| # | Paket | Bereich und Dateien | Fertig, wenn | Fasst nicht an | Nach |
|---|---|---|---|---|---|
| 14.1 | Datenmodell (gebaut 17. Dezember 2026; bis 14.2 kommen neue Gruppen der Quelle beim Abgleich gewählt herein, weil neue Gruppen bisher eingeschaltet kamen) | `server/migrations/00108_live_source_list.sql`; `testdata/db/fernsehen-13.sql` mit Zeile im README; `internal/store/frozen_fernsehen_13_test.go`; `server/queries/live/entries.sql` (neu) und die Anpassungen in `lists.sql`, `groups.sql`; `internal/live/derive.go` (neu) mit dem Nachfüllen beim Start; ADR 0061 «Senderliste der Quelle neben dem Angebot». Übergang bis 14.2: Der Abgleich schreibt Einträge und Sender für jeden Eintrag wie bisher; `disabledGroups` beim Anlegen heisst «nicht gewählt», `LiveSource.disabledGroups` nennt die nicht gewählten Gruppen; der Vertrag ändert sich nicht | `TestFrozenFernsehen13Migrates`, `TestDeriveFromName`, `TestDeriveBackfill` und alle bisherigen Tests von `internal/live` grün | `api/`, `web/` | – |
| 14.T | Texte | `web/src/locales/de.json`, `en.json`, `de-DE.json`: alle Texte der Bildschirme und Dialoge des Mockups unter `admin.tv.*`, Wörter nach der Tabelle der NOTIZEN, Pluralformen | Schlüssel für 14.4 bis 14.7 vollständig, `i18n.test.ts` grün | alles andere | – |
| 14.U | Bausteine | `web/src/ui/ComboField`, `FacetPanel`, `BulkBar`, `DraftBar` (je `.tsx`, `.module.css`, `.stories.tsx`, `.test.tsx`), `web/src/ui/index.ts`, `web/src/lib/selection.ts` | Stories und Unit-Tests grün, `task storybook:test` | `features/`, Locales | – |
| 14.2 | Abgleich | `internal/live/lists.go`, `xtream.go`, `groups.go` (Ziel und Wiederanlegen beim Abgleich), Anlegen mit «alles» oder «auswählen» im Dienst, `sync_report`; Abfragen in `server/queries/live/sync.sql` (neu) | alle `TestSync…`, `TestCreateSourceTakeAllOrChoose`, Teil Abgleich von `TestNewLifecycle` | `api/`, `web/`, Dateien von 14.3 | 14.1 |
| 14.3 | Senderliste im Dienst | `internal/live/sourcelist.go` (neu: Stand im Speicher, Schritte, Filter, Zahlen, Seiten, Vorschau, Übernehmen, Herausnehmen mit Löschen leerer Gruppen und Merken des Namens, Fakten, «neu» zurücksetzen, Unterwegs), `internal/model/live_list.go` (neu), Abfragen in `server/queries/live/sourcelist.sql` (neu) | `TestList…`, `TestApply…`, `TestTakeOut…`, `TestRemovalFacts`, `TestUnderway`, `TestOnlyOfferedGetLogosAndGuide`, Rest von `TestNewLifecycle` | `lists.go`, `xtream.go`, `groups.go`, `api/`, `web/` | 14.1 |
| 14.4 | Vertrag und Schnittstelle | `api/openapi.yaml` nach 20.3.6; `task gen`; `internal/api/live_handlers.go` und Vertragstest; `internal/live/channels.go` (Suche, Sammeländerungen, Probeläufe), `groups.go` (Sammeln, Verschieben, Löschen über den Helfer aus 14.3), `epgadmin.go` (Zähler, Fortschritt); im Web `features/admin/livetv/queries.ts` (alle neuen Abfragen und Typen), `Underway.tsx` (neu) und nur so viel an den bestehenden Seiten, dass sie mit dem ersetzten Vertrag bauen | Vertragstest, `TestAdminChannelSearch`, `TestBulk…`, `TestGroupsBulkAndMove`, `TestDeleteGroupKeepsNameForRecreation`; `task gen` ohne Abweichung; `task web:check:fast` | Locales, `web/src/ui` | 14.2, 14.3, 14.T |
| 14.5 | Web: Quellen und Senderliste | `SourcesTab.tsx`, `SourceDialog.tsx`, `FirstChannel.tsx`, neu `SourceListPage.tsx` und `list/*`, Route in `web/src/app/router.tsx` und `paths.ts`, `admin-tv-sources.spec.ts`, `admin-tv-list.spec.ts` | Specs in Chromium und Firefox und Unit-Tests grün | Dateien von 14.6 und 14.7, Locales | 14.4, 14.U |
| 14.6 | Web: Sender | `ChannelsTab.tsx`, `ChannelDialog.tsx`, `BulkGroupDialog.tsx`, neu `channels/*` (Ausschalten, Gruppe, Nummerieren, Programmdaten, Herausnehmen, Sender hinzufügen), `admin-tv-channels.spec.ts` | dito | Dateien von 14.5 und 14.7, Locales | 14.4, 14.U |
| 14.7 | Web: Gruppen und Programmdaten | `GroupsTab.tsx`, `GroupDialog.tsx`, `GroupColumns.tsx`, `GuideTab.tsx`, `admin-tv-groups.spec.ts`, `admin-tv-guide.spec.ts` | dito | Dateien von 14.5 und 14.6, Locales | 14.4, 14.U |

**Wellen und Mergepunkte**

| Welle | gleichzeitig | Mergepunkt danach |
|---|---|---|
| 1 | 14.1, 14.T, 14.U (drei Schreiber, getrennte Dateien) | M1: alle drei in `claude/fernsehen-paket-1` (git-master; ohne Konflikt keine Tests) |
| 2 | 14.2 und 14.3 (zwei Schreiber); 14.U darf weiterlaufen, wenn es länger braucht | M2: beide in den Zweig, danach `task gen` einmal (eigene Abfragedateien, nur `models.go` und `db.go` sind geteilt) und `task check:fast` |
| 3 | 14.4 allein | M3: in den Zweig |
| 4 | 14.5, 14.6, 14.7 (drei Schreiber) | M4: alle drei in den Zweig |

Locales schreibt nur 14.T. Fehlt einem Web-Paket ein Text, nennt es den Schlüssel in seinem Bericht; der
Koordinator trägt die gesammelten Schlüssel bei M4 in einem Schritt nach. Nach M4 macht der Koordinator, nicht
ein Baupaket: Eintrag im Entscheidungsprotokoll mit Marcos Antworten vom 16. Dezember 2026,
`docs/dev/CURRENT_STATUS.md`, Einspielen auf dev mit `scripts/env/dev-deploy.sh` und `--keep-data` (gleicher
Zweig). Dort läuft Migration 00108 zum ersten Mal gegen Marcos rund 25 000 Sender. `task ci`, Push und PR-CI
erst auf Marcos Wort.

**Was wegfallen könnte, ohne Marcos Fall zu brechen** (nur Empfehlung, Marco hat das Ganze bestellt), in der
Reihenfolge, in der ich kürzen würde:

1. Programmdaten «In einer bestimmten Programmquelle suchen» als Sammelaktion; «Vorschläge bestätigen» und
   «Keine» bleiben.
2. Fortschritt beim Laden einer Programmquelle (`progress`); der Zustand bleibt.
3. «Sender hinzufügen …» und der Hinweis «Nicht im Angebot, aber in der Senderliste»; die Senderliste ist über
   «Quellen» erreichbar.
4. Sortieren nach Name oder Quelle und Nummerieren nach Name; die Nummer bleibt die Ordnung.
5. «Verschieben …» an eine Stelle; die Pfeile und «Sender ordnen» bleiben.

Nicht kürzbar, weil genau das Marcos Fall ist: Senderliste mit Schritten und Übernehmen, Abgleich nach den
neuen Regeln, die Migration, Suche und Filter unter «Sender» mit Sammeländerungen nach Filter, Sammelaktionen
für Gruppen und das Wegfallen leerer Gruppen aus der Quelle.

#### 20.3.11 Risiken und was ohne Gerät oder Messung ungeprüft bleibt

| Risiko | Folge | Was der Plan tut |
|---|---|---|
| Migration 00108 auf Marcos dev-Instanz: 25 000 Zeilen kopieren, `live_groups` neu bauen | Dauer unbekannt (nicht gemessen); ein Fehler bricht den Start ab | eine Transaktion; vorher `VACUUM INTO`; der eingefrorene Stand prüft die Richtigkeit, nur an kleinen Daten |
| Ein Übernehmen nimmt rund 24 000 Sender heraus | eine lange Schreibtransaktion; andere Schreiber (Jobs) warten so lange; Dauer unbekannt | eine Transaktion statt vieler kleiner, weil ein halbes Aufräumen schlimmer wäre; die Logo-Ordner löscht der Server erst nach dem Speichern, ohne die Datenbank. Bricht das ab, bleiben Ordner liegen, ohne Schaden |
| Stand einer Quelle im Speicher | Rechnung rund 4 MB je Quelle [A] | nur eine Quelle, 10 Minuten |
| Abgleich schreibt Einträge und Sender | wie bisher 25 000 Zeilen je Abgleich, jetzt in zwei Tabellen | nur geänderte Zeilen werden geschrieben, wie bisher |
| Regeln für Präfix, Qualität, Ersatzsender stammen aus den erfundenen Daten des Mockups | echte Listen schreiben Präfixe anders (etwa drei Buchstaben oder «\|DE\|»); die Filter sind dann weniger nützlich, nichts bricht | nachrechenbar über `derived`; Versuche gegen echte Listen sind verboten |
| Geplanter Abgleich (03:30 bis 05:30) während eines Entwurfs | 409 beim Übernehmen | Schritte sind relativ; Vorschau neu holen |
| Favoriten gehen beim Herausnehmen verloren | ein Profil vermisst einen Stern | der Dialog nennt es (20.3.12, Punkt 3) |
| Der Anbieter benennt eine Gruppe der Quelle um | Der Titel ist der Schlüssel: Die Einträge wandern in eine neue Gruppe (nicht gewählt, «neu»), die alte fällt leer weg (`dropEmptied`). Die Wahl und die Ausnahmen gehen verloren; die Sender im Angebot bleiben, neue Einträge der Gruppe kommen aber nicht mehr von selbst ins Angebot | offen, Frage an Marco; bis dahin zeigt der Bericht des Abgleichs die neue Gruppe |

Ungeprüft ohne Gerät oder Messung: Dauer von Migration, Übernehmen und Lesen der Senderliste bei 25 000
Einträgen; Scrollen der virtuellen Listen mit 25 000 Zeilen (e2e prüft rund 600); das Verhalten echter
Xtream-Zugänge und echter Namen; die Darstellung auf echten Handys (nur Breiten in Playwright); was ein
Bildschirmleser über die `aria`-Prüfung hinaus ansagt. Der erste wirkliche Lauf ist Marcos dev-Instanz.

#### 20.3.12 Widersprüche und offene Punkte, mit Empfehlung

1. **Reihenfolge.** NOTIZEN, «Marcos Antworten»: «nach dem Merge von PR #280 als eigenes Paket auf einem neuen
   Zweig». Am selben Tag später: vor dem Merge und vor weiterer CI bauen, dann auf dev. Empfehlung: das spätere
   Wort; Bau auf `claude/fernsehen-paket-1`, die NOTIZEN bekommen einen Nachtrag.
2. **Gruppen aus `disabledGroups`.** NOTIZEN: «Gruppen in `disabledGroups` werden «nichts»». Der Auftrag für
   diesen Plan: Jeder heutige Sender bleibt im Angebot. Beides geht zusammen, weil die Sender solcher Gruppen
   heute schon als Zeilen bestehen (ausgeschaltet hereingekommen): Die Gruppe wird nicht gewählt, ihre Sender
   bleiben im Angebot, die Gruppe zeigt «teils markiert». Empfehlung: so; «nichts» im Wortsinn hiesse, Sender
   mit Nummer still zu entfernen.
3. **Favoriten beim Herausnehmen.** Der Dialog des Mockups nennt sie weder unter «Geht verloren» noch unter
   «Bleibt gespeichert». Mit dem Löschen der Senderzeile gehen sie verloren (wie heute nach 14 Tagen fehlend).
   Empfehlung: verloren, und der Dialog sagt es («Favorit bei n Profilen»). Sie auf dem Eintrag aufzuheben
   bräuchte eine weitere Tabelle.
4. **Einspielen auf dev.** Die Grenzen verbieten den Baupaketen jede Arbeit auf den Servern; Marco will das
   Ergebnis auf dev. Empfehlung: Das Einspielen macht der Koordinator nach M4 mit `--keep-data`, Marco weiss,
   dass Migration 00108 dabei seine Daten umbaut und die Sicherung `VACUUM INTO` davor liegt.
5. **Ergebnis des Abgleichs für Gruppen ohne Markierung.** Das Mockup nennt neue Sender in gewählten und in
   teils markierten Gruppen, neue Gruppen und fehlende Sender, aber keinen Teil für neue Sender in bestehenden
   Gruppen ohne Markierung. Nach dem Aufräumen sind das die meisten Gruppen; ohne diesen Teil stünde «nichts
   Neues», obwohl Einträge mit «neu» kamen. Empfehlung: der Teil «n neue Sender in anderen Gruppen, nur in der
   Senderliste»; er folgt aus der Regel der NOTIZEN «Neue Sender anderer Gruppen … stehen nur in der
   Senderliste, mit «neu»».
6. **Nummer beim Abgleich.** NOTIZEN: «mit der nächsten freien Nummer». 9.3 und der Bau: aus der Liste, wenn
   frei, sonst hinter dem letzten Sender. Empfehlung: 9.3 bleibt, weil die Nummer der Liste die ist, die man
   kennt; «Nummern ab» im Dialog «Übernehmen» gilt wie im Mockup.
7. **K31-F-53, vier Handlungen bis zum Bild.** Gilt jetzt nur unter 200 Sendern; ab 200 ist «Auswählen …»
   vorgewählt und die Auswahl kommt dazu. Das folgt aus Marcos Antwort «ab 200 Sendern»; 2.1 trägt den Nachtrag.
8. **Sender einer einzelnen Adresse** haben keine Senderliste. Das Mockup sagt nicht, was «Aus dem Angebot
   nehmen» mit ihnen tut. Empfehlung: Sie gehen nur mit ihrer Quelle; eine Sammelaktion überspringt sie und
   nennt ihre Zahl.

## 21. Offene Entscheidungen

Fünf Entscheide brauchten Marcos Wort. **Marco hat am 10. Dezember 2026 alle fünf wie empfohlen entschieden**
(«Ja, freigeben» auf die Frage, ob er das Konzept mit den fünf Empfehlungen freigibt; Frage 40 im
Entscheidungsprotokoll). Die Tabellen bleiben als Begründung stehen. Die Festlegungen in 21.6 gelten mit der
Freigabe; Marco hat nichts eingewendet.

### 21.1 Wie empfängt der Container Multicast?

| | A: Begleiter im Host-Netz (reicht Sockets weiter) | B: Server im Host-Netz | C: macvlan | D: fremdes Hilfsprogramm (udpxy, msd_lite) |
|---|---|---|---|---|
| Vorteile | Server bleibt abgeschottet; ohne Multicast ändert sich nichts; eine Zusatzdatei | kein zusätzlicher Prozess | kein zusätzlicher Prozess, eigene Adresse im Netz | kein Eigenbau |
| Nachteile | ein zweiter kleiner Container, wenig eigener Code; ein Prozess im Host-Netz | ganzer Server im Host-Netz; Caddy und Updater müssen mit umgestellt werden | Einrichtung von Hand, fehleranfällig | fremder Dienst mit offenem Port im Heimnetz, eigene Einrichtung, keine Freigabeprüfung |
| Geschwindigkeit | gleich | gleich | gleich | ein Sprung mehr |
| Stabilität | gut; Neustart des Begleiters stört nicht | gut | abhängig von der Einrichtung | abhängig vom Programm |
| Komplexität | im Code etwas mehr, in der Einrichtung am wenigsten | in der Einrichtung mehr | in der Einrichtung am meisten | im Code keine, im Betrieb mehr |
| Ressourcen | vernachlässigbar | keine | keine | gering |

**Entschieden: A** (Begleiter im Host-Netz). D bleibt möglich für alle, die so ein Gerät schon haben (8.2).

### 21.2 Browser: vorhandene Bibliothek mit kurzer Pause, oder eigener Lader mit langer Pause?

Beide unabhängigen Prüfer haben diese Frage als Entscheid für Marco benannt.

| | A: Segmente mit dem vorhandenen hls.js (so beschrieben) | B: endloser Strom mit eigenem Lader auf `MediaSource` |
|---|---|---|
| Vorteile | kein eigener Player-Code; Nahtstellen, Aufholen, Pufferräumung und iPhone löst die Bibliothek; jedes iOS | Pause im Browser bis 30 min (eigener Speicher, nur über HTTPS); kalter Start rund ein halbes Segment schneller |
| Nachteile | Pause im Browser nur rund anderthalb Minuten bei HD | ein eigener Baustein von spürbarer Grösse mit vielen Sonderfällen; iPhone erst ab iOS 17.1 [D Q12] und dort trotzdem nur kurze Pause |
| Geschwindigkeit | warm 0,15 bis 0,45 s [A] | warm rund 0,1 s schneller [A] |
| Stabilität | erprobt, im Projekt schon im Einsatz | neu, erst am fertigen Stück beurteilbar |
| Komplexität | klein | Paket 4 und Paket 7 je deutlich grösser |
| Ressourcen | ein Segmentfenster von rund 6 MB je Sender | gleich |

**Entschieden: A** (vorhandenes hls.js, kurze Pause im Browser). Die lange Pause bleibt auf Fernseher und Handy, wo ferngesehen wird. B lässt sich später
nachrüsten, ohne den Server zu ändern, wenn die kurze Pause im Browser stört.

Seit dem 15. Dezember 2026 (Paket 11, Abschnitt 12) hat der Browser die lange Pause über den Server, weiter mit
hls.js. A bleibt; B ist für die Pause nicht mehr nötig.

### 21.3 Soll der Server für den Browser auch das Bild umwandeln?

Betroffen: Sender mit MPEG-2-Bild, mit Zeilensprung, und HEVC in Browsern ohne HEVC. Der Fernseher ist nicht
betroffen.

| | A: Nein | B: Ja, als letztes Paket |
|---|---|---|
| Vorteile | einfachster Stand; keine Dauerlast | Browser zeigt jeden Sender sauber |
| Nachteile | Browser: «kann hier nicht abgespielt werden» bei MPEG-2; Kammstreifen bei Zeilensprung | eine weitere Form; Last je geschautem Sender |
| Geschwindigkeit | unverändert | betroffene Sender im Browser 0,4 bis 0,9 s langsamer beim ersten Zuschauer [A] |
| Stabilität | unverändert | ein Encoder mehr, der ausfallen kann |
| Komplexität | keine | ein Paket; nutzt die vorhandene Hardware-Erkennung von `transcode` |
| Ressourcen | keine | mit Hardware 0,1 bis 0,3 Kern je Sender, ohne 1,5 bis 3 Kerne [A]; begrenzt auf wenige gleichzeitig |

**Entschieden: B, aber erst nach Abnahme der Pakete 1 bis 8** (Paket 9). Bis dahin gilt A.

Am 15. Dezember 2026 auf Marcos Wort vorgezogen: Paket 9 wird vor der Abnahme der Pakete 1 bis 8 gebaut
(Entscheidungsprotokoll, 15. Dezember 2026). Gebaut am selben Tag; der Umfang (mit Zeilensprung, Nachbarn
vorladen, auch das Handy) steht im Entscheidungsprotokoll und in 20.2, Paket 9.

### 21.4 Fernsehen ausser Haus: je Quelle einschränkbar?

| | A: Kein Schalter, nur Hinweis | B: Schalter «Nur im Heimnetz» je Quelle; Vorgabe an bei Multicast, aus bei den übrigen | C: wie B, Vorgabe bei allen an |
|---|---|---|---|
| Vorteile | nichts zu bauen | nimmt Anbieterbedingungen wie die von TV7 ernst; ein Klick, um es bewusst zu öffnen | am vorsichtigsten |
| Nachteile | Betreiber muss selbst daran denken | «im Heimnetz» erkennt der Server an der Adresse des Geräts (8.6): Hinter einem Reverse Proxy muss dieser eingetragen sein, sonst gilt jedes Gerät als ausser Haus; Geräte, die zu Hause über einen fremden Proxy zugreifen, ebenfalls | wie B; dazu ein Schritt mehr für jede Quelle |
| Geschwindigkeit, Stabilität, Ressourcen | keine Wirkung | keine Wirkung | keine Wirkung |
| Komplexität | keine | ein Feld, eine Liste von Netzen, eine Prüfung | wie B |

**Entschieden: B** (Schalter je Quelle; Vorgabe an bei Multicast, aus bei den übrigen). Unabhängig davon gilt für den Weg ausser Haus 19.2 (fremder Proxy).

### 21.5 Fernsehen im Testbetrieb (test und dev)

Test und dev sind Kopien von produktiv mit denselben Zugangsdaten. Jeder Empfang dort belegt beim Anbieter einen
Platz des Haushalts.

| | A: gesperrt | B: Zahl der Empfänge aus der Umgebung des Containers, ohne Angabe 0 (so beschrieben, 5.11) | C: wie produktiv, nur ohne Bereithalten |
|---|---|---|---|
| Vorteile | eine Kopie kann dem Haushalt nie einen Platz nehmen | Vorgabe ist sicher; für eine Abnahme öffnet Marco bewusst einen Platz | keine Sonderregel |
| Nachteile | Xtream-, HTTP- und HLS-Quellen lassen sich vor produktiv nie ansehen | eine Einstellung mehr | eine Kopie nimmt dem Haushalt Plätze weg, sobald dort jemand schaut |
| Geschwindigkeit, Ressourcen | keine Wirkung | keine Wirkung | keine Wirkung |
| Stabilität | Abnahme unmöglich, Fehler zeigen sich erst im Betrieb | Abnahme möglich | Abnahme möglich |
| Komplexität | klein | klein | keine |

**Entschieden: B** (Zahl der Empfänge aus der Umgebung des Containers, ohne Angabe 0).

Entscheid B am 14. Dezember 2026 aufgehoben: wie produktiv (5.11).

### 21.6 Festlegungen (mit der Freigabe angenommen)

- Der Eintrag heisst überall «Fernsehen» und steht vor «Radio».
- Ein Recht je Konto und ein Schalter je Profil; für Kinderprofile ab Werk aus, aber einschaltbar. Keine
  Sendergruppen je Profil.
- Sind alle Empfangsplätze belegt, wird abgelehnt, nicht verdrängt.
- Pause auf Android bis 30 min im Speicher des Geräts. Der Auftrag verlangt ein Speicherverfahren je Plattform;
  eine Pause nur im Arbeitsspeicher (rund eine Minute) erfüllte das nur dem Wortlaut nach. Seit dem
  15. Dezember 2026 ersetzt: Pause über den Server für alle Geräte, Höchstdauer 30 min als Einstellung (12.2).
- Ist der Pause-Speicher voll, bleibt das Bild angehalten (12.3). Die Alternative: Das Bild läuft von selbst an der
  Pausenstelle weiter, wie bei klassischen Empfängern.
- Favoriten: ja, ein Stern je Sender und Profil, ohne eigene Reihenfolge.
- Tonspurwahl in den Android-Apps; Untertitel und Teletext nicht in der ersten Fassung.
- Nachbarsender nur bei Multicast-Quellen.
- Fernsehen zählt zur Schauzeit und zu den gleichzeitigen Strömen des Profils.
- Vorgaben, alle einstellbar und ohne Messung gewählt: Ring 8 s, Startpuffer 300 ms, Nachlauf 60 s, Zapp-Ruhe
  0,4 s (nur knappe Zugänge), Sperrzeit 0 (gelernt), 8 warme Sender ohne Zuschauer, 4 Wandlungen.

Ideen ausserhalb dieses Konzepts, nur genannt: Aufnahmen (seit 19. Dezember 2026 Konzept 32), Untertitel und Teletext, «Übernehmen» eines belegten
Platzes, Bild-in-Bild, eine sparsamere Fassung für unterwegs (kleinere Bitrate), lange Pause im Browser (seit
Paket 11 über den Server gebaut), Abschottung aller ffmpeg-Aufrufe.

## 22. Quellen

Abgerufen am 10. Dezember 2026, soweit nicht anders vermerkt. «Suchauszug» heisst: nur über einen Suchtreffer
gelesen, nicht die ganze Seite.

| | Quelle |
|---|---|
| Q1 | RFC 6285, Unicast-Based Rapid Acquisition of Multicast RTP Sessions (Verfahren, keine Zeitangabe). <https://www.rfc-editor.org/rfc/rfc6285.html> |
| Q2 | ETSI TS 101 154 V2.10.1, DVB-Kodierung (Abstände der Einstiegspunkte; Suchauszug). <https://www.etsi.org/deliver/etsi_ts/101100_101199/101154/02.10.01_60/ts_101154v021001p.pdf> |
| Q3 | VLC, `src/libvlc-module.c` (`network-caching`). <https://raw.githubusercontent.com/videolan/vlc/master/src/libvlc-module.c> |
| Q4 | Android Media3, `DefaultLoadControl`. <https://developer.android.com/reference/androidx/media3/exoplayer/DefaultLoadControl> |
| Q5 | SRS, Low Latency (`gop_cache`). <https://ossrs.io/lts/en-us/docs/v6/doc/low-latency> |
| Q6 | msd_lite, README und Konfiguration; udpxy, README. <https://github.com/rozhuk-im/msd_lite>, <https://github.com/pcherenkov/udpxy> |
| Q7 | RFC 8216 (Abschnitt 6.3.3: Start nicht näher als drei Zieldauern am Ende) und draft-pantos-hls-rfc8216bis (HOLD-BACK, PART-HOLD-BACK). <https://www.rfc-editor.org/rfc/rfc8216>, <https://datatracker.ietf.org/doc/html/draft-pantos-hls-rfc8216bis> |
| Q8 | RFC 7742 und RFC 7874 (WebRTC-Codecs); MediaMTX, WebRTC-specific features. <https://www.rfc-editor.org/rfc/rfc7874.html>, <https://mediamtx.org/docs/features/webrtc-specific-features> |
| Q9 | Chromium, `media/base/supported_types.cc`. <https://chromium.googlesource.com/chromium/src/+/main/media/base/supported_types.cc> |
| Q10 | mpegts.js, README und `src/demux/ts-demuxer.ts`. <https://github.com/xqq/mpegts.js> |
| Q11 | Chrome Developers, «Exceeding the buffering quota». <https://developer.chrome.com/blog/quotaexceedederror> |
| Q12 | WebKit, Features in Safari 17.1 (ManagedMediaSource). <https://webkit.org/blog/14735/webkit-features-in-safari-17-1/> |
| Q13 | Android Media3, Supported formats; Android Compatibility Definition (Decoder auf Fernsehern). <https://developer.android.com/media/media3/exoplayer/supported-formats>, <https://source.android.com/docs/compatibility/17/android-17-cdd> |
| Q14 | Media3, `TsExtractor.java` und `TimestampAdjuster.java`. <https://raw.githubusercontent.com/androidx/media/release/libraries/extractor/src/main/java/androidx/media3/extractor/ts/TsExtractor.java> |
| Q15 | moby/moby Issue 23659 (kein externes Multicast im Bridge-Netz); Docker, Macvlan und Host network driver. <https://github.com/moby/moby/issues/23659>, <https://docs.docker.com/engine/network/drivers/macvlan/> |
| Q16 | Linux: IP Sysctl (`rp_filter`), Ethernet Bridging (Snooping, Querier), `IP_MULTICAST_ALL`. <https://docs.kernel.org/networking/ip-sysctl.html>, <https://docs.kernel.org/networking/bridge.html>, <https://man7.org/linux/man-pages/man2/IP_MULTICAST_ALL.2const.html> |
| Q17 | `golang.org/x/net/ipv4`. <https://pkg.go.dev/golang.org/x/net/ipv4> |
| Q18 | Go `net/http`, `ResponseController`. <https://pkg.go.dev/net/http#ResponseController> |
| Q19 | nginx, `ngx_http_proxy_module` (`X-Accel-Buffering`); Cloudflare, Service-Specific Terms (Stand 28.09.2026). <https://nginx.org/en/docs/http/ngx_http_proxy_module.html>, <https://www.cloudflare.com/service-specific-terms-application-services/> |
| Q20 | Kodi pvr.iptvsimple, README und `PlaylistLoader.cpp`; Jellyfin, `M3uParser.cs`. <https://github.com/kodi-pvr/pvr.iptvsimple>, <https://github.com/jellyfin/jellyfin/blob/master/src/Jellyfin.LiveTv/TunerHosts/M3uParser.cs> |
| Q21 | Xtream: Dispatcharr `core/xtream_codes.py`; Typen von `@iptv/xtream-api`; inoffizielle Dokumentation der Gemeinschaft; Emby, IPTV-Verbindungsgrenzen. <https://raw.githubusercontent.com/Dispatcharr/Dispatcharr/main/core/xtream_codes.py>, <https://cdn.jsdelivr.net/npm/@iptv/xtream-api@1.4.1/dist/types/index.d.ts>, <https://emby.media/learn/articles/live-tv/sources/capacity/TV-IPTV-Limits.html> |
| Q22 | XMLTV DTD; Go `encoding/xml`. <https://raw.githubusercontent.com/XMLTV/xmltv/master/xmltv.dtd>, <https://pkg.go.dev/encoding/xml> |
| Q23 | Init7: öffentliche Senderliste, Nutzungsbedingungen TV7 (01/2022), Vortrag RIPE 87. <https://api.init7.net/tvchannels.m3u>, <https://www.init7.net/media/Files/2022-01-nutzungsbedingungen-tv-init7.pdf>, <https://ripe87.ripe.net/wp-content/uploads/presentations/58-2_isp_perspective.pdf> |
| Q24 | MDN, Storage quotas and eviction criteria; Android, App-specific storage und `StorageManager`. <https://developer.mozilla.org/en-US/docs/Web/API/Storage_API/Storage_quotas_and_eviction_criteria>, <https://developer.android.com/training/data-storage/app-specific> |
| Q25 | RFC 3376 (IGMPv3), RFC 3550, RFC 2250, RFC 3551 (RTP, Nutzlasttyp 33). <https://www.rfc-editor.org/rfc/rfc3376.html>, <https://www.rfc-editor.org/rfc/rfc3551.html> |
| Q27 | Plex-Forum, «1080i (interlaced) in browsers does not work» (Suchauszug, schwacher Beleg). <https://forums.plex.tv/t/1080i-interlaced-in-browsers-does-not-work/911717> |
| Q28 | Maven Central: `org.videolan.android:libvlc-all` 3.7.8 (LGPL-2.1), `org.jellyfin.media3:media3-ffmpeg-decoder` (GPL-3.0); Media3 `decoder_ffmpeg/README.md`. <https://repo1.maven.org/maven2/org/videolan/android/libvlc-all/>, <https://raw.githubusercontent.com/androidx/media/release/libraries/decoder_ffmpeg/README.md> |
| Q29 | Media3: `DefaultTsPayloadReaderFactory.java` (`FLAG_ALLOW_NON_IDR_KEYFRAMES`), `ExoPlayerImplInternal.java` (Tempo-Regelung nur für dynamische Fenster; Freigabe der Decoder beim Stopp ausser im Vordergrundmodus), `ProgressiveMediaSource.java`. Von der unabhängigen Prüfung am Quelltext gelesen. <https://raw.githubusercontent.com/androidx/media/release/libraries/extractor/src/main/java/androidx/media3/extractor/ts/DefaultTsPayloadReaderFactory.java>, <https://raw.githubusercontent.com/androidx/media/release/libraries/exoplayer/src/main/java/androidx/media3/exoplayer/ExoPlayerImplInternal.java> |
| Q30 | hls.js, API (`liveSyncDurationCount`, `maxLiveSyncPlaybackRate`, `maxBufferLength`, `maxBufferSize`). Nicht am 10.12.2026 abgerufen; bekannte Einstellungen der im Projekt eingesetzten Bibliothek, beim Bau nachzulesen. <https://github.com/video-dev/hls.js/blob/master/docs/API.md> |
| Q31 | Linux, `unix(7)` (`SCM_RIGHTS`: Übergabe offener Dateien zwischen Prozessen). Nicht am 10.12.2026 abgerufen; die Anwendung zwischen zwei Containern ist Annahme 9 in 19.3. <https://man7.org/linux/man-pages/man7/unix.7.html> |
| Q32 | Caddy, `reverse_proxy` (`flush_interval`, `stream_timeout`). Von der unabhängigen Prüfung gelesen. <https://caddyserver.com/docs/caddyfile/directives/reverse_proxy> |
| Q33 | Linux, `net/ipv4/igmp.c`: `igmp_max_memberships` zählt je Socket. Von der unabhängigen Prüfung gelesen; darum beruft sich 5.6 nicht mehr auf diesen Wert. <https://raw.githubusercontent.com/torvalds/linux/master/net/ipv4/igmp.c> |
| Q34 | `bluenviron/mediacommon`, `go.mod` (Abhängigkeit `go-astits`). Von der unabhängigen Prüfung gelesen. <https://raw.githubusercontent.com/bluenviron/mediacommon/main/go.mod> |

Q26 ist nicht vergeben (in Fassung 2 entfallen). Die vollständigen Rechercheberichte und die drei Prüfberichte liegen als Arbeitsunterlagen ausserhalb des
Repositories.
