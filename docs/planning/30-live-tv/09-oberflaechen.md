# 09 Oberflächen

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: LTV-013, LTV-015, LTV-016, LTV-017, F-4, F-5, F-6, F-10,
F-11; `05-senderwechsel.md`, `06-clients.md`, `10-datenmodell-und-api.md`, `12-fehler-und-betrieb.md`. Nur
Beschreibung; Mockups entstehen nach der Freigabe des Konzepts. «Festlegung des Koordinators» heisst: nicht
von Marco entschieden, steht zur Bestätigung an. Alle Texte in Anführungszeichen sind Entwürfe.

## 1. Regeln für alle Seiten

- Abschnitte zugeklappt, guter Kontrast, ein Formular je Seite (Marcos Gestaltungsregeln).
- Verwaltung und Zuschauer nutzen dieselben Bauteile aus `web/src/ui`. Farben nur aus Tokens, Texte nur aus
  `web/src/locales` (neuer Namensraum `live`; die Apps beziehen ihn über `android/strings-namespaces.txt`).
- Die Verwaltung gibt es nur im Web. Zuschauerseiten gibt es in Web, Handy-App und TV-App.
- Der Server entscheidet, was ein Profil sieht (Regel 12). Die Oberfläche zeigt, was sie bekommt.
- Technische Wörter stehen nur in der Verwaltung. Zuschauer sehen vier Meldungen (`12` Abschnitt 4).
- Pfade der Seiten in diesem Papier: Festlegung des Koordinators.

## 2. Assistent «Quelle hinzufügen» (LTV-016)

Einstieg: Verwaltung, «Live-TV», «Quellen», Knopf «Quelle hinzufügen». Pfad `/admin/live/sources/new`. Der
Assistent arbeitet an einem **Entwurf** im Arbeitsspeicher des Servers (`10` Abschnitt 4.2): Er verfällt nach
30 Minuten ohne Bedienung; erst «Speichern» schreibt. Abbrechen oder Schliessen hinterlässt nichts.

### 2.1 Vier Schritte

| Schritt | Was man tut | Was der Server tut |
|---|---|---|
| 1 Quelle | Ein Feld: Adresse einfügen oder Datei ablegen. Erkennt das Feld einen Xtream-Zugang nicht aus der Adresse, erscheinen Benutzer und Passwort. Knopf «Prüfen». | Erkennt die Art: M3U, Xtream, einzelner Strom, Multicast (`07` Abschnitt 1) |
| 2 Prüfung | Zusehen. Jede Zeile erscheint, sobald sie fertig ist. «Erneut prüfen» wiederholt nur Gelbes und Rotes. | Prüft der Reihe nach (2.2) und meldet Grün, Gelb oder Rot mit Lösungstext |
| 3 Sender | Gruppen wählen. Vorschläge zum Zusammenlegen gesammelt bestätigen. Ziele im Heimnetz bestätigen. | Zählt Sender je Gruppe; findet gleiche `tvg-id` in der Senderliste; berechnet die Freigabe (`07` Abschnitt 6.3) |
| 4 Testbild | Ein Sender läuft im Fenster. Anderen Sender wählen. «Speichern». | Empfängt den Sender wie im Betrieb; schreibt beim Speichern Quelle, Einträge, Sender, Freigaben und Programmquellen in einem Zug |

Oben steht eine Schrittanzeige; «Zurück» verliert nichts. «Weiter» ist nur gesperrt, solange kein einziger
Sender der Quelle nutzbar ist (Festlegung des Koordinators). Gelb sperrt nie.

### 2.2 Was Schritt 2 prüft

| Nr. | Prüfung | Grün | Gelb | Rot |
|---|---|---|---|---|
| 1 | Erreichbarkeit | Antwort erhalten | langsam (über 5 s) | keine Antwort, Name unbekannt, Anmeldung abgewiesen, Zugang abgelaufen |
| 2 | Art und Protokoll | erkannt, je Stromart die Zahl der Sender | einzelne Einträge nicht unterstützt (Zahl und Grund) | nichts Unterstütztes |
| 3 | Sender und Gruppen | «240 Sender in 12 Gruppen» | Einträge übersprungen (Zahl) | Liste leer oder nicht lesbar |
| 4 | Limit (Xtream) | «2 Plätze, gelesen vom Anbieter» | kein Wert gelesen: von Hand unter «Erweitert» | – |
| 5 | Host-Netz und Schnittstelle (Multicast) | «Empfang über `eth0.10`» | mehrere Karten mit Daten: wählen | Host-Netz fehlt; kein Strom auf einer Karte |
| 6 | Stichprobe Bild und Ton | Formate gelesen, Zeit bis zum ersten Vollbild | Zugang voll: Stichprobe ausgelassen | kein Sender der Stichprobe liefert Daten |
| 7 | Weg | «Weiterleitung über den Server» oder «HLS wird durchgereicht» je Quelle (`07` Abschnitt 5) | – | Kopierschutz: nicht unterstützt |
| 8 | Spielbarkeit je Gerät | alle Sender der Stichprobe auf TV-App, Handy-App und Browser | «12 Sender laufen im Browser nicht» | auf keinem Gerät spielbar |
| 9 | Programm (ab Stufe 2) | «Programm für 212 von 240 Sendern» | nicht gefunden; oder gefunden, wenige Treffer | – |
| 10 | Dauerprüfung Multicast | läuft 6 Minuten im Hintergrund weiter | Strom reisst nach Minuten ab | – |

- **Stichprobe** (Festlegung des Koordinators): bis zu fünf Sender aus verschiedenen Gruppen, je höchstens
  5 Sekunden; bei Quellen mit Limit nacheinander. Jede Probe geht durch den Platzzähler (`11` S-33).
- **Spielbarkeit:** Der Server vergleicht die Formate mit den Meldungen der Geräte, die er kennt (`06`
  Abschnitt 1.1), und sonst mit der Grundtabelle der drei Gerätearten (`06` Abschnitt 5).
- Die Prüfungen 1 bis 4 dauern Sekunden. Der Assistent wartet nie auf Prüfung 10.

### 2.3 Meldungen mit Lösungstext

| Lage | Farbe | Meldung | Lösung, die der Assistent zeigt |
|---|---|---|---|
| Host-Netz fehlt | Rot | «Diese Liste enthält Multicast-Sender. Slouchcat kann sie in der jetzigen Aufstellung nicht empfangen.» | Die eine Zeile für `.env`, der Befehl zum Neustart, Knopf «Kopieren»; danach «Erneut prüfen». Hinweis auf die Folge (`11` S-51). Andere Sender der Liste bleiben nutzbar. |
| Kein Strom auf einer Karte | Rot | «Beitritt gelungen, aber auf keiner Netzwerkkarte kommen Daten an.» | Geprüfte Karten und Gruppen; Ursachen der Reihe nach: IPTV-VLAN, IGMP-Proxy am Router, `rp_filter` bei mehreren Karten (`07` Abschnitt 6.4) |
| Strom reisst nach Minuten ab | Gelb | «Der Empfang brach nach 4 Minuten ab. Das deutet auf IGMP-Snooping ohne Abfrager.» | Befehl für den Host (Proxmox-Bridge); die Quelle bleibt gespeichert und zeigt den Hinweis, bis eine Prüfung 6 Minuten hält |
| Zugang voll | Gelb | «Alle Plätze dieses Zugangs sind belegt. Bild und Ton wurden nicht geprüft.» | «Erneut prüfen», sobald ein Platz frei ist; die laufenden Sender stehen dabei. Speichern geht trotzdem. |
| Format auf Gerät X nicht spielbar | Gelb | «12 von 240 Sendern laufen im Browser nicht (MPEG-2-Bild).» | Liste der Sender aufklappbar. Sie erscheinen dort als «auf diesem Gerät nicht verfügbar» (LTV-017). Keine Umwandlung. |
| Programm nicht gefunden | Gelb | «Die Liste nennt keine Programmdaten.» | Feld für eine XMLTV-Adresse unter «Erweitert»; oder später auf der Seite «Programm». Live-TV läuft ohne. |
| Adresse nicht erreichbar | Rot | «Keine Antwort von H.» | Adresse prüfen; läuft der Zugang nur über ein VPN, Hinweis auf `07` Abschnitt 8 |
| Quelle im Heimnetz | Gelb | «Diese Quelle liegt im Heimnetz (H).» | Bestätigung in Schritt 3 |

Die Meldungen nennen Host und Zahl, nie die ganze Adresse und nie Zugangsdaten (`11` S-02).

### 2.4 Einzelheiten

- **Gruppen wählen (Schritt 3):** Liste mit Zahl der Sender je Gruppe, «Alle», «Keine», Filterfeld. Bis 300
  Sender sind alle Gruppen vorgewählt, darüber keine (Festlegung des Koordinators).
- **Zusammenlegen:** «38 Sender gibt es schon. Als weitere Quelle anhängen?» Ein Schalter für alle; die
  Liste klappt auf und lässt einzelne ausnehmen (LTV-012).
- **Ziele bestätigen:** «254 Multicast-Sender im Bereich X bis Y, Port Z freigeben». Ein Haken (LTV-010).
- **Testbild:** Der Assistent wählt einen Sender, den der Browser der Verwaltung spielen kann. Gibt es
  keinen, zeigt er statt des Bilds die Tatsachen des Empfangs: Bitrate, Formate, Zeit bis zum ersten Vollbild.
- **«Erweitert»** ist in jedem Schritt zugeklappt erreichbar: Limit, Weg (Server oder «Direkt»), Warmhalten,
  Kopfzeilen, Programmquellen, Name der Quelle. Dort steht auch der Hinweis «Kein VPN in Slouchcat».
- **Nach dem Speichern:** «240 Sender hinzugefügt.» mit den Wegen «Sender ordnen», «Programm zuordnen
  (19 Vorschläge)», «Rechte».

### 2.5 Die 14 Aufgaben aus dem Auftrag

| Nr. | Aufgabe | Wo erledigt |
|---|---|---|
| 1 | Auswahl der Quellenart | entfällt als Frage: Schritt 1 erkennt die Art |
| 2 | Eingabe oder Import der Quelle | Schritt 1 |
| 3 | Erreichbarkeit | Schritt 2, Prüfung 1 |
| 4 | Erkennung des Protokolls | Schritt 2, Prüfung 2 |
| 5 | Technische Kompatibilität | Schritt 2, Prüfungen 6 und 8 |
| 6 | Import der Sender | Schritt 3 (Auswahl), Schritt 4 (Speichern) |
| 7 | Senderlogos | von selbst beim Speichern (`08` Abschnitt 8) |
| 8 | Programmquelle erkennen und einrichten | Schritt 2, Prüfung 9; «Erweitert» |
| 9 | Zuordnung des Programms | von selbst (`08` Abschnitt 6); Rest im Zuordnungs-Assistenten |
| 10 | Wahl oder Empfehlung des Verfahrens | Schritt 2, Prüfung 7; «Erweitert» für «Direkt» |
| 11 | VPN und Netz | VPN entfällt (LTV-011), nur Hinweis; Netz: Prüfung 5, Bestätigung in Schritt 3 |
| 12 | Verbindungslimits | Schritt 2, Prüfung 4; «Erweitert» |
| 13 | Testwiedergabe | Schritt 4 |
| 14 | Abschluss | Schritt 4, «Speichern» |

## 3. Verwaltung

Ein Zweig «Live-TV» in der Seitenleiste der Verwaltung mit sechs Seiten.

| Seite | Pfad | Stufe |
|---|---|---|
| Quellen | `/admin/live/sources` | 1 |
| Sender | `/admin/live/channels` | 1 |
| Programm | `/admin/live/epg` | 2 |
| Rechte | `/admin/live/access` | 1 (Schalter), 2 (Gruppen) |
| Einstellungen | `/admin/live/settings` | 1 |
| Diagnose | `/admin/live/diag` | 1 (Grundseite), 4 (Ausbau) |

**Quellen.** Eine Zeile je Quelle: Name, Art, Zahl der Sender, Plätze «1 von 2», letzter Abruf, Zustand als
Ampel. Aufgeklappt: dasselbe Formular wie «Erweitert», dazu «Jetzt aktualisieren», «Erneut prüfen» und
«Löschen» (nennt vorher die Zahl der Sender, die verschwinden). Die Adresse erscheint gekürzt; ändern heisst
neu eingeben. Hinweise stehen an der Quelle: «3 neue Ziele bestätigen», «12 neue Sender in nicht gewählten
Gruppen», «5 Sender fehlen in der Liste».

**Quelle aktualisieren ohne Verlust (F-11).** Täglich und von Hand. Danach zeigt die Quelle eine Zeile
«+4 neu, 2 fehlen, 0 geändert». Namen, Nummern, Gruppen, Reihenfolge, Zusammenlegungen und Zuordnungen von
Hand bleiben; Fehlendes wird ausgeblendet, nie gelöscht (`07` Abschnitt 3).

**Sender.** Eine Liste in der Reihenfolge der Zuschauer, gefiltert nach Gruppe, Quelle, Zustand («ausgeblendet»,
«ohne Programm», «fehlt», «nicht überall spielbar») und Name.

| Aufgabe | Bedienung |
|---|---|
| Reihenfolge | Ziehen; mit der Tastatur «Verschieben» und Pfeiltasten; «Nach Nummer der Quelle ordnen» |
| Nummern | Feld in der Zeile; «Neu durchnummerieren» für Auswahl oder Gruppe; doppelte Nummern werden gemeldet |
| Gruppen | Gruppen anlegen, umbenennen, ordnen; Sender einzeln oder als Auswahl zuweisen |
| Zusammenlegen | Auswahl von zwei oder mehr Sendern, «Zusammenlegen»; der erste gibt Name, Nummer und Logo |
| Trennen | Am Sender: Quellen in Reihenfolge, je Quelle «Abtrennen»; Reihenfolge durch Ziehen |
| Ein- und Ausblenden | Schalter in der Zeile; für die Auswahl gesammelt |
| Mehrfachauswahl | Haken je Zeile, «Alle im Filter»; Leiste mit Ausblenden, Einblenden, Gruppe, Zusammenlegen, Löschen |
| Einzelner Sender (aufgeklappt) | Name, Logo, Programm (Suche), «Direkt» für diesen Sender, Spielbarkeit je Geräteart, «Testbild» |

**Programm.** Zwei Bereiche. «Programmquellen»: Liste in Rangfolge mit letztem Abruf, Zahl der Sender,
Fehler; hinzufügen (Adresse oder Datei), ordnen, «Jetzt aktualisieren». «Zuordnung»: der
Zuordnungs-Assistent (`08` Abschnitt 7).

**Rechte (LTV-013).** Eine Zeile je Profil: Schalter «Live-TV»; aufgeklappt «Alle Gruppen» oder eine Auswahl.
Profile mit Altersgrenze stehen auf Aus. Die erlaubte Tageszeit des Profils gilt und wird hier nur angezeigt.

**Einstellungen.** Ein Formular: Hauptschalter «Live-TV» (aus: der Bereich verschwindet auf allen Geräten,
Empfänger enden); zugeklappt «Obergrenzen» mit «Warm gehaltene Sender» (12) und «Gleichzeitig empfangene
Sender» (32). Beim ersten Einschalten ohne Quelle führt die Seite in den Assistenten.

**Diagnose (F-6).** Eine Seite, die sich selbst auffrischt; Inhalt nach `12` Abschnitt 5. Je Sender der
Zustand (kalt, warm, läuft), Quelle, Bitrate, Paketfehler, Zuschauer; je Zugang die Plätze; letzte Fehler;
gemessene Zeit bis zum Bild je Geräteart. Nur lesen, keine Schalter.

## 4. Zuschauer (LTV-015)

Der Eintrag «Live-TV» steht in der Navigation jeder Oberfläche, wenn das Profil das Recht und mindestens
einen Sender hat. Drei Ansichten; keine Suche, keine Erinnerungen, kein Bild-in-Bild.

| Ansicht | Web | Stufe |
|---|---|---|
| Senderliste | `/live` | 1 (ohne Programm und Favoriten), 2 |
| Vollbild | `/live/watch/$channelId` | 1; Pause 3 |
| Programmraster | `/live/guide` | 2 |

### 4.1 Senderliste

**Inhalt.** Reiter: «Favoriten» (wenn vorhanden), «Alle», dann die Gruppen. Je Zeile Nummer, Logo, Name,
«Jetzt» mit Fortschrittsbalken, «Danach». Reihenfolge und Nummern stammen von der Verwaltung. Beim Öffnen
liegt der Fokus auf dem zuletzt gesehenen Sender; er wird dabei warm (`05` Abschnitt 1). Die Liste kommt
einmal und rollt ohne Nachladen.

| Aktion | Fernbedienung | Tastatur | Finger |
|---|---|---|---|
| Sender wählen | hoch, runter | Pfeiltasten | rollen |
| Reiter wechseln | links, rechts | Tab zum Reiter, Pfeiltasten | tippen, wischen |
| Starten | OK | Enter | tippen |
| Favorit setzen | OK lang drücken | Knopf in der Zeile | Stern in der Zeile |
| Zum Raster | Knopf «Programm» oben | derselbe | derselbe |
| Hinaus | Zurück | Zurück des Browsers | Zurück |

Ein Sender, den das Gerät nicht spielen kann, steht abgeblendet mit «Auf diesem Gerät nicht verfügbar». Er
bleibt wählbar, startet aber nicht (Festlegung des Koordinators).

### 4.2 Vollbild

**Inhalt.** Das Bild füllt den Schirm. Darüber liegen bei Bedarf:

- **Senderleiste** unten: Nummer, Logo, Name, «Jetzt» mit Fortschritt, «Danach», Uhrzeit; Knöpfe «Letzter
  Sender», «Pause», «Live», «Tonspur», «Untertitel», «Programm». Sie erscheint bei jedem Wechsel sofort, vor
  dem Bild, aus den Daten der Liste (F-10); das alte Bild bleibt abgedunkelt stehen. Sie schliesst nach
  4 Sekunden ohne Bedienung (Festlegung des Koordinators).
- **Schnellliste** am Rand: die Sender des aktuellen Reiters um den laufenden herum, mit «Jetzt». Das Bild
  läuft weiter. Der Fokus meldet nach 200 ms einen Warmwunsch (`05`); OK wechselt.
- **Zifferneingabe:** Die Zahl erscheint gross; der Wechsel folgt nach 1,2 Sekunden oder mit OK. Gibt es die
  Nummer nicht: «Kein Sender 123», das Bild bleibt.
- **Sendung:** Ein Druck auf «Jetzt» klappt Titel, Zeit und Beschreibung auf (ab Stufe 2).

| Aktion | Fernbedienung | Tastatur | Finger |
|---|---|---|---|
| Sender hoch, runter | Kanal +/−, hoch, runter | Pfeil hoch, runter | wischen hoch, runter |
| Schnellliste | OK | Enter | tippen, dann Listenknopf |
| Nummer | Ziffern | Ziffern | über die Schnellliste |
| Letzter Sender | «Last», sonst Knopf | Knopf | Knopf |
| Pause, Weiter | Play/Pause | Leertaste | tippen, dann Knopf |
| Spulen (nur zeitversetzt) | links, rechts | Pfeil links, rechts | an der Zeitleiste ziehen |
| Live | Knopf | `L` | Knopf |
| Tonspur, Untertitel | Knöpfe der Leiste | Tab zu den Knöpfen | Knöpfe |
| Hinaus | Zurück: erst Leiste zu, dann hinaus | Esc | Zurück |

Die Tasten folgen `06` Abschnitte 2.2 und 3.2. Sender, die das Gerät nicht spielen kann, überspringt hoch und
runter (LTV-017). «Hoch, runter» folgt dem Reiter, aus dem man kam.

### 4.3 Programmraster

**Inhalt.** Zeilen sind Sender (Nummer, Logo, Name, fest am Rand), Spalten die Zeit; eine Linie zeigt «jetzt».
Oben die Gruppen als Reiter und die Tage «Heute» bis «+6». Geladen wird seitenweise (`08` Abschnitt 11);
leere Zellen zeigen «Keine Angaben». Der Fokus sendet hier keine Warmwünsche.

| Aktion | Fernbedienung | Tastatur | Finger |
|---|---|---|---|
| Bewegen | Steuerkreuz: Sender und Zeit | Pfeiltasten | rollen in beide Richtungen |
| Tag wechseln | Reiter oben; Kanal +/− blättert einen Tag | Reiter mit Tab | Reiter |
| Zu «jetzt» | Knopf «Jetzt» | derselbe | derselbe |
| Sendung öffnen | OK | Enter | tippen |
| Hinaus | Zurück: erst Blatt zu, dann hinaus | Esc | Zurück |

Eine geöffnete Sendung zeigt Titel, Zeit, Beschreibung. Läuft sie gerade, gibt es «Ansehen» und der Sender
startet. Liegt sie in der Zukunft, gibt es nur «Schliessen».

### 4.4 Zustände

| Zustand | Wo | Was man sieht |
|---|---|---|
| Lädt (Wechsel) | Vollbild | Senderleiste sofort, altes Bild abgedunkelt, alter Ton aus. Kein Drehrad vor 2 Sekunden. |
| Lädt (erster Start) | Vollbild | Schwarzer Grund mit Senderleiste; Drehrad nach 2 Sekunden |
| Gestört | Vollbild | Letztes Bild bleibt. Nach 2 s kleines Ladezeichen. Nach 10 s «Sender im Moment nicht erreichbar» mit «Anderen Sender wählen»; die Schnellliste bleibt bedienbar (`12` Abschnitt 2). |
| Nicht verfügbar auf diesem Gerät | Liste, Schnellliste, Raster | abgeblendet mit Text; beim Wählen kurzer Hinweis, kein Start |
| Alle Plätze belegt | Vollbild | «Alle Plätze dieses Anbieters sind belegt. Diese Sender laufen gerade:» mit der Liste der laufenden Sender des Profils zum Mitschauen; OK startet einen davon. Der bisherige Sender steht mit in der Liste. |
| «Schaust du noch?» (F-4) | Vollbild | Nur bei Quellen mit Limit, nach 4 Stunden ohne Bedienung: Frage mit Zähler von 60 Sekunden und «Weiterschauen». Jede Taste zählt als Ja. Ohne Antwort endet der Strom; der Schirm zeigt «Wiedergabe beendet» mit «Weiter». |
| Pause | Vollbild | Standbild, Zeichen «Pause», die Leiste zeigt «12 Min. hinter Live» und den Rest «noch 48 Min. Speicher» |
| Zeitversetzt | Vollbild | Zeitleiste von der Pausenstelle bis «Live»; Abstand als Text; Knopf «Live» hervorgehoben |
| Speicher voll oder 60 Minuten erreicht | Vollbild | Die Wiedergabe läuft an der ältesten Stelle weiter; Hinweis «Pause-Speicher ausgeschöpft» |
| Mobilnetz (F-5) | Vollbild | Beim Pausieren einmal je Besuch: «Die Pause lädt im Mobilnetz weiter.» |
| Ohne Programm | Liste, Leiste, Raster | Zeile «Jetzt» fehlt; im Raster «Keine Angaben» |
| Keine Sender | Senderliste | «Noch keine Sender.» Für Administratoren mit dem Weg in die Verwaltung |
| Ausserhalb der erlaubten Tageszeit | überall | Der Bereich verhält sich wie nicht vorhanden; ein laufender Strom endet mit der bestehenden Meldung der Tageszeit |

## 5. Seitenliste und Pflichttests (Regel 8)

Jede Zuschauerseite bekommt in ihrer Stufe alle drei Tests, jede Seite der Verwaltung den Playwright-Test.

| Seite | Stufe | Playwright-Tastaturtest (Web) | Oberflächentest Handy-App | Tastentest TV-App |
|---|---|---|---|---|
| Senderliste | 1 | `live-channels.keyboard.spec.ts` | `LiveChannelsScreenTest` | `LiveChannelsScreenTest` |
| Vollbild mit Senderleiste und Schnellliste | 1 | `live-watch.keyboard.spec.ts` | `LiveWatchScreenTest` | `LiveWatchScreenTest` |
| Programmraster mit Sendungsblatt | 2 | `live-guide.keyboard.spec.ts` | `LiveGuideScreenTest` | `LiveGuideScreenTest` |
| Assistent | 1 | `admin-live-wizard.keyboard.spec.ts` | – | – |
| Quellen | 1 | `admin-live-sources.keyboard.spec.ts` | – | – |
| Sender | 1 | `admin-live-channels.keyboard.spec.ts` | – | – |
| Programm | 2 | `admin-live-epg.keyboard.spec.ts` | – | – |
| Rechte | 1 | `admin-live-access.keyboard.spec.ts` | – | – |
| Einstellungen | 1 | `admin-live-settings.keyboard.spec.ts` | – | – |
| Diagnose | 1 | `admin-live-diag.keyboard.spec.ts` | – | – |

Was die Tests je Seite belegen:

- **Web:** Pfeiltasten, Tab, Enter, Zurück; sichtbarer Fokus; keine Fokusfalle. Im Vollbild zusätzlich:
  Ziffern, Leertaste, `L`, Esc schliesst erst die Leiste. Im Assistenten: alle vier Schritte nur mit Tastatur,
  «Erweitert» auf und zu, Abbrechen hinterlässt keinen Entwurf.
- **Handy-App:** jedes Bedienelement erreichbar und beschriftet, Zurück führt hinaus, zwei Breiten.
- **TV-App:** Steuerkreuz, OK, Zurück, dazu Kanal- und Zifferntasten über `testing/Dpad.kt`; jeder Knopf
  erreichbar, Fokus sichtbar, Zurück führt hinaus, keine Fokusfalle.
- Für jede Seite decken die Tests die Zustände aus Abschnitt 4.4 ab, die auf ihr vorkommen. Der Server
  dazu ist in den Tests ein falsches Gegenüber mit festen Antworten.
- Bauteile, die neu in `web/src/ui` entstehen (Senderzeile, Raster, Senderleiste, Ampelzeile), bekommen
  Storybook-Geschichten mit den Zuständen.
