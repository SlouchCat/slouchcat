# 09 Oberflächen

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: LTV-013, LTV-015, LTV-016, LTV-017, F-4, F-5, F-6, F-10,
F-11; `05-senderwechsel.md`, `06-clients.md`, `10-datenmodell-und-api.md`, `12-fehler-und-betrieb.md`.
Fassung 2 arbeitet die drei unabhängigen Prüfungen ein (`anhang/pruefung-4-umsetzung.md`; `11` Fassung 2). Nur
Beschreibung; Mockups entstehen nach der Freigabe des Konzepts. «Festlegung des Koordinators» heisst: nicht
von Marco entschieden, steht zur Bestätigung an. Alle Texte in Anführungszeichen sind Entwürfe.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-15 (eigener Name für unterwegs, LTV-024 Punkt 4) und K-16 (Reihenfolge der
Compose-Dateien). «Festlegung des Koordinators (Fassung 3)» steht in `02` Abschnitt 4.4.

## 1. Regeln für alle Seiten

- Abschnitte zugeklappt, guter Kontrast, ein Formular je Seite (Marcos Gestaltungsregeln).
- Verwaltung und Zuschauer nutzen dieselben Bauteile aus `web/src/ui`. Farben nur aus Tokens, Texte nur aus
  `web/src/locales` (neuer Namensraum `live`; die Apps beziehen ihn über `android/strings-namespaces.txt`).
- Die Verwaltung gibt es nur im Web. Zuschauerseiten gibt es in Web, Handy-App und TV-App.
- Der Server entscheidet, was ein Profil sieht (Regel 12). Die Oberfläche zeigt, was sie bekommt.
- Technische Wörter stehen nur in der Verwaltung. Zuschauer sehen vier Fehlermeldungen (`12` Abschnitt 4);
  alle anderen Texte der Zuschauerseiten sind Hinweise.
- Pfade der Seiten in diesem Papier: Festlegung des Koordinators.

## 2. Assistent «Quelle hinzufügen» (LTV-016)

Einstieg: Verwaltung, «Live-TV», «Quellen», Knopf «Quelle hinzufügen». Pfad `/admin/live/sources/new`. Der
Assistent arbeitet an einem **Entwurf** im Arbeitsspeicher des Servers (`10` Abschnitt 4.2): Er verfällt nach
30 Minuten ohne Bedienung; erst «Speichern» schreibt. Abbrechen oder Schliessen hinterlässt nichts.

Der Entwurf gehört der Sitzung, die ihn anlegt (`11` S-34). Der Server gibt Adresse und Zugangsdaten auch
aus dem Entwurf nur gekürzt zurück. Das Passwort liegt nie im Speicher des Browsers (`localStorage`,
`sessionStorage`); nach einem Neuladen der Seite fragt Schritt 1 es neu.

### 2.1 Vier Schritte

| Schritt | Was man tut | Was der Server tut |
|---|---|---|
| 1 Quelle | Ein Feld: Adresse einfügen oder Datei ablegen. Erkennt das Feld einen Xtream-Zugang nicht aus der Adresse, erscheinen Benutzer und Passwort. Knopf «Prüfen». | Erkennt die Art: M3U, Xtream, einzelner Strom, Multicast (`07` Abschnitt 1). Eine Adresse der Form `get.php?username=…` legt er als Xtream an. |
| 2 Prüfung | Zusehen. Jede Zeile erscheint, sobald sie fertig ist. Nennt die Liste Ziele im Heimnetz, hält die Prüfung an der Zeile «Ziele im Heimnetz» und zeigt die Zeilen der Freigabe; ein Haken gibt sie frei, dann läuft der Rest. «Erneut prüfen» wiederholt nur Gelbes und Rotes. | Prüft in zwei Teilen (2.2): zuerst nur, was kein Ziel aus dem Inhalt der Liste abruft; nach der Bestätigung den Rest. Meldet Grün, Gelb oder Rot mit Lösungstext. |
| 3 Sender | Gruppen wählen. Vorschläge zum Zusammenlegen gesammelt bestätigen. Die freigegebenen Ziele stehen zum Nachlesen dabei. | Zählt Sender je Gruppe; findet gleiche `tvg-id` in der Senderliste |
| 4 Testbild | Ein Sender läuft im Fenster. Anderen Sender wählen. «Speichern». | Empfängt den Sender wie im Betrieb; schreibt beim Speichern Quelle, Einträge, gewählte Gruppen, Sender, Freigaben und Programmquellen in einem Zug. Gibt es die Quelle schon (gleicher Zugang oder gleiche Adresse), weist er das Speichern ab. |

Oben steht eine Schrittanzeige; «Zurück» verliert nichts. «Weiter» ist nur gesperrt, solange kein einziger
Sender der Quelle nutzbar ist (Festlegung des Koordinators). Gelb sperrt nie.

**Bestätigung der Ziele in Schritt 2 statt in Schritt 3** (Festlegung des Koordinators; weicht vom Wortlaut
von LTV-016 ab). Grund ist `11` S-15: Vor der Bestätigung ruft der Server kein Ziel im Heimnetz ab, das nur
im Inhalt der Liste steht, und tritt keiner solchen Gruppe bei. Bliebe die Bestätigung in Schritt 3, wäre die
Prüfung einer reinen Multicast-Liste leer, und man wählte Gruppen, ohne zu wissen, ob etwas ankommt. Die Zahl
der Schritte und die eine Bestätigung bleiben. Die eine Adresse, die der Administrator selbst eingibt, gilt
mit der Eingabe als bestätigt (`07` Abschnitt 6.3).

```mermaid
sequenceDiagram
  participant A as Administrator
  participant W as Assistent im Browser
  participant S as Server (Entwurf)
  participant Q as Quelle
  A->>W: Adresse oder Datei, «Prüfen»
  W->>S: Entwurf anlegen
  S->>Q: Liste oder Zugang lesen (nur die eingegebene Adresse)
  S-->>W: Art, Sender, Gruppen, Limit
  alt Liste nennt Ziele im Heimnetz
    S-->>W: «Ziele im Heimnetz: wartet auf Bestätigung», Zeilen der Freigabe
    A->>W: Haken «Freigeben»
    W->>S: Bestätigung
  end
  S->>Q: Schnittstelle finden, Stichprobe, Programmquellen
  S-->>W: Weg, Spielbarkeit je Gerät, Programm
  A->>W: Gruppen wählen, Zusammenlegen bestätigen
  W->>S: Auswahl
  S->>Q: Testbild empfangen
  S-->>W: Bild
  A->>W: «Speichern»
  W->>S: Speichern
  S-->>W: «240 Sender hinzugefügt.»
```

### 2.2 Was Schritt 2 prüft

Die Prüfungen 1 bis 5 rufen nur die eingegebene Adresse ab. Ab Prüfung 6 ruft der Server Ziele aus dem
Inhalt der Liste ab; liegen solche Ziele im Heimnetz, laufen diese Prüfungen erst nach der Bestätigung in
Prüfung 5.

| Nr. | Prüfung | Grün | Gelb | Rot |
|---|---|---|---|---|
| 1 | Erreichbarkeit | Antwort erhalten | langsam (über 5 s) | keine Antwort, Name unbekannt, Anmeldung abgewiesen, Zugang abgelaufen |
| 2 | Art und Protokoll | erkannt, je Stromart die Zahl der Sender | einzelne Einträge nicht unterstützt (Zahl und Grund) | nichts Unterstütztes |
| 3 | Sender und Gruppen | «240 Sender in 12 Gruppen» | Einträge übersprungen (Zahl) | Liste leer oder nicht lesbar |
| 4 | Limit | «2 Plätze, gelesen vom Anbieter» | Zugangsdaten, aber kein Limit lesbar: «Limit unbekannt, angenommen 1»; Feld unter «Erweitert» | – |
| 5 | Ziele im Heimnetz | keine, oder bestätigt | «wartet auf Bestätigung», mit den Zeilen der Freigabe und dem Haken | – |
| 6 | Host-Netz und Schnittstelle (Multicast) | «Empfang über `eth0.10`» | mehrere Karten mit Daten: wählen; die Karte ist zugleich die Karte des Heimnetzes | Host-Netz fehlt; kein Strom auf einer Karte |
| 7 | Stichprobe Bild und Ton | Formate gelesen, Zeit bis zum ersten Vollbild | Zugang voll oder Testbetrieb: Stichprobe ausgelassen | kein Sender der Stichprobe liefert Daten; alle verschlüsselt |
| 8 | Weg | «Weiterleitung über den Server» je Quelle (`07` Abschnitt 5); ab Stufe 4 auch «HLS wird durchgereicht» | vor Stufe 4: «12 HLS-Sender werden noch nicht unterstützt» | Kopierschutz: nicht unterstützt |
| 9 | Spielbarkeit je Gerät | alle Sender der Stichprobe auf TV-App, Handy-App und Browser | «12 Sender laufen im Browser nicht» | auf keinem Gerät spielbar |
| 10 | Programm (ab Stufe 2) | «Programm für 212 von 240 Sendern» | nicht gefunden; oder gefunden, wenige Treffer | – |
| 11 | Dauerprüfung Multicast | läuft 6 Minuten im Hintergrund weiter | Strom reisst nach Minuten ab | – |

- **Nicht unterstützt** (Prüfung 2 und 7, `07` Abschnitt 5): Ströme mit mehreren Programmen, Pakete zu 192
  oder 204 Byte, verschlüsselte Ströme, `rtsp://`, `rtmp://`, `srt://`. Betrifft es einzelne Einträge, ist die
  Zeile gelb und nennt Zahl und Grund; betrifft es alle, ist sie rot.
- **Stichprobe** (Festlegung des Koordinators): bis zu fünf Sender aus verschiedenen Gruppen, je höchstens
  5 Sekunden; bei Zugängen mit Limit nacheinander. Jede Probe geht durch den Platzzähler (`11` S-33) und läuft
  nie gleichzeitig mit dem Abruf von `player_api.php` oder `xmltv.php`. Die übrigen Sender prüft der Server
  nach dem Speichern im Hintergrund nach, wo kein Limit es verbietet (`07` Abschnitt 5).
- **Spielbarkeit:** Der Server vergleicht die Formate mit den Meldungen der Geräte, die er kennt (`06`
  Abschnitt 1.1), und sonst mit der Grundtabelle der drei Gerätearten (`06` Abschnitt 5).
- Die Prüfungen 1 bis 5 dauern Sekunden. Der Assistent wartet nie auf Prüfung 11.

### 2.3 Meldungen mit Lösungstext

| Lage | Farbe | Meldung | Lösung, die der Assistent zeigt |
|---|---|---|---|
| Host-Netz fehlt | Rot | «Diese Liste enthält Multicast-Sender. Slouchcat kann sie in der jetzigen Aufstellung nicht empfangen.» | Die Zeilen für `.env`, der eine Befehl zum Neustart, Knopf «Kopieren»; danach «Erneut prüfen». In der Zeile `COMPOSE_FILE` steht der Host-Netz-Zusatz nach dem Updater-Zusatz, als letzte Datei (Befund K-16 aus Stufe 0, `07` Abschnitt 6.1). Davor die Folge (`11` S-51, `07` Abschnitt 6.1): die Liste der Karten, auf denen Slouchcat danach erreichbar ist, mit Warnung bei einer Karte ohne Standard-Route ins Heimnetz. Andere Sender der Liste bleiben nutzbar. |
| Kein Strom auf einer Karte | Rot | «Beitritt gelungen, aber auf keiner Netzwerkkarte kommen Daten an.» | Geprüfte Karten und Gruppen; Ursachen der Reihe nach: IPTV-VLAN, IGMP-Proxy am Router, `rp_filter` bei mehreren Karten (`07` Abschnitt 6.4) |
| Strom reisst nach Minuten ab | Gelb | «Der Empfang brach nach 4 Minuten ab. Das deutet auf IGMP-Snooping ohne Abfrager.» | Befehl für den Host (Proxmox-Bridge); die Quelle bleibt gespeichert und zeigt den Hinweis, bis eine Prüfung 6 Minuten hält |
| Zugang voll | Gelb | «Alle Plätze dieses Zugangs sind belegt. Bild und Ton wurden nicht geprüft.» | «Erneut prüfen», sobald ein Platz frei ist; die laufenden Sender stehen dabei. Speichern geht trotzdem. |
| Format auf Gerät X nicht spielbar | Gelb | «12 von 240 Sendern laufen im Browser nicht (MPEG-2-Bild).» | Liste der Sender aufklappbar. Sie erscheinen dort als «auf diesem Gerät nicht verfügbar» (LTV-017). Keine Umwandlung. |
| Programm nicht gefunden | Gelb | «Die Liste nennt keine Programmdaten.» | Feld für eine XMLTV-Adresse unter «Erweitert»; oder später auf der Seite «Programm». Live-TV läuft ohne. |
| Adresse nicht erreichbar | Rot | «Keine Antwort von H.» | Adresse prüfen; läuft der Zugang nur über ein VPN, Hinweis auf `07` Abschnitt 8 |
| Ziele im Heimnetz | Gelb | «Diese Liste nennt Ziele in deinem Heimnetz. Slouchcat ruft sie erst nach deiner Bestätigung ab.» | Die Zeilen der Freigabe, je mit Protokoll, Netz oder Adresse und Port (`07` Abschnitt 6.3); ein Haken «Freigeben». Danach laufen die Prüfungen 6 bis 11. |
| Limit unbekannt | Gelb | «Diese Quelle trägt Zugangsdaten, nennt aber kein Limit. Slouchcat nimmt einen Platz an.» | Feld «Limit» unter «Erweitert». Bei einem Platz bleibt kein Sender warm (`05` Abschnitt 2.2). |
| Multicast über die Karte des Heimnetzes | Gelb | «Multicast kommt über dieselbe Netzwerkkarte wie dein Heimnetz.» | Ohne IGMP-Snooping am Switch landet der Verkehr jedes empfangenen und warmen Senders im ganzen Heimnetz. Abhilfen: Snooping einschalten, eigene Karte im IPTV-VLAN, «Warmhalten» für diese Quelle aus (`07` Abschnitt 6.2). |
| Einträge nicht unterstützt | Gelb oder Rot | «18 Sender werden nicht unterstützt (verschlüsselt: 12, mehrere Programme in einem Strom: 6).» | Liste aufklappbar. Diese Sender werden nicht angelegt. |
| HLS noch nicht unterstützt (vor Stufe 4) | Gelb | «12 HLS-Sender dieser Liste werden noch nicht unterstützt.» | Sie werden gespeichert und sind auf allen Geräten «nicht verfügbar», bis eine spätere Fassung sie durchreicht. |
| Testbetrieb | Gelb | «Testbetrieb: Der Empfang für diesen Zugang ist gesperrt. Bild und Ton wurden nicht geprüft.» | Kein Schalter in der Oberfläche (`11` S-50). Speichern geht. |
| Quelle gibt es schon | Rot, beim Speichern | «Diese Quelle gibt es schon.» | Weg zur vorhandenen Quelle; der Entwurf bleibt bis zum Ablauf. |

Die Meldungen nennen Host und Zahl, nie die ganze Adresse und nie Zugangsdaten (`11` S-02).

### 2.4 Einzelheiten

- **Gruppen wählen (Schritt 3):** Liste mit Zahl der Sender je Gruppe, «Alle», «Keine», Filterfeld. Bis 300
  Sender sind alle Gruppen vorgewählt, darüber keine (Festlegung des Koordinators).
- **Zusammenlegen:** «38 Sender gibt es schon. Als weitere Quelle anhängen?» Ein Schalter für alle; die
  Liste klappt auf und lässt einzelne ausnehmen (LTV-012).
- **Ziele bestätigen (Schritt 2, Prüfung 5):** Der Assistent zeigt die Zeilen, die wirklich freigegeben
  werden, nicht eine Zusammenfassung: «254 Multicast-Sender. Freigegeben wird: Multicast, Netz N, Port P.»
  Ein Haken für alle Zeilen (LTV-010, `11` S-12).
- **Geteilter Zugang:** Hat die Quelle Zugangsdaten, zeigt Schritt 4 vor dem Speichern einmal den Hinweis:
  «Slouchcat teilt diesen Zugang nur unter den Profilen dieser Installation und überschreitet das Limit nie.
  Ob dein Vertrag mit dem Anbieter mehrere Zuschauer erlaubt, liegt bei dir.» (`11` Abschnitt 3.)
- **Von unterwegs** (LTV-024 Punkt 4, Befund K-15 aus Stufe 0; `07` Abschnitt 7, `11` S-54): Am Ende des
  Assistenten ein Hinweis, zugeklappt: Live-TV von unterwegs braucht einen eigenen Namen ohne den Proxy eines
  Inhaltsverteilers. Er nennt die drei Folgen: Die Adresse des Anschlusses wird sichtbar; der Name braucht ein
  eigenes Zertifikat; im Heimnetz braucht er einen Eintrag im eigenen DNS, wenn der Router kein NAT-Loopback
  kann. Dazu ein Verweis auf die Anleitung. Der Assistent richtet den Namen nicht selbst ein.
- **Testbild:** Der Assistent wählt einen Sender, den der Browser der Verwaltung spielen kann. Gibt es
  keinen, zeigt er statt des Bilds die Tatsachen des Empfangs: Bitrate, Formate, Zeit bis zum ersten Vollbild.
- **«Erweitert»** ist in jedem Schritt zugeklappt erreichbar: Limit, Weg (Server oder «Direkt»), Warmhalten,
  Kopfzeilen, Programmquellen, Name der Quelle. Dort steht auch der Hinweis «Kein VPN in Slouchcat». Aus
  einer Liste übernimmt der Server nur `User-Agent`, `Referer` und `Origin`; alle anderen Kopfzeilen setzt
  man hier von Hand (`11` S-18).
- **«Direkt» einschalten** (`11` S-06): Der Schalter fehlt bei Multicast, bei Zugängen mit Limit und bei
  Xtream. Sonst verlangt er eine Bestätigung: «Die Adresse und die Zugangsdaten dieser Quelle gehen an die
  Apps. Das gilt nur über HTTPS und nicht für Profile mit Altersgrenze; alle anderen schauen über den Server.
  Ausschalten widerruft nichts: Danach musst du die Zugangsdaten beim Anbieter wechseln.»
- **Nach dem Speichern:** «240 Sender hinzugefügt.» mit den Wegen «Sender ordnen», «Programm zuordnen
  (19 Vorschläge)», «Rechte».

### 2.5 Die 14 Aufgaben aus dem Auftrag

| Nr. | Aufgabe | Wo erledigt |
|---|---|---|
| 1 | Auswahl der Quellenart | entfällt als Frage: Schritt 1 erkennt die Art |
| 2 | Eingabe oder Import der Quelle | Schritt 1 |
| 3 | Erreichbarkeit | Schritt 2, Prüfung 1 |
| 4 | Erkennung des Protokolls | Schritt 2, Prüfung 2 |
| 5 | Technische Kompatibilität | Schritt 2, Prüfungen 7 und 9 |
| 6 | Import der Sender | Schritt 3 (Auswahl), Schritt 4 (Speichern) |
| 7 | Senderlogos | von selbst beim Speichern (`08` Abschnitt 8) |
| 8 | Programmquelle erkennen und einrichten | Schritt 2, Prüfung 10; «Erweitert» |
| 9 | Zuordnung des Programms | von selbst (`08` Abschnitt 6); Rest im Zuordnungs-Assistenten |
| 10 | Wahl oder Empfehlung des Verfahrens | Schritt 2, Prüfung 8; «Erweitert» für «Direkt» |
| 11 | VPN und Netz | VPN entfällt (LTV-011), nur Hinweis; Netz: Prüfungen 5 und 6 |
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
Ampel. Die Plätze gehören dem Zugang; zwei Quellen mit demselben Zugang zeigen denselben Zähler (`04`
Abschnitt 3.5). Aufgeklappt: dasselbe Formular wie «Erweitert», dazu «Jetzt aktualisieren», «Erneut prüfen»
und «Löschen». Die Adresse erscheint gekürzt; ändern heisst neu eingeben. Während eine Aktualisierung läuft,
ist das Formular der Quelle gesperrt und sagt es.

Hinweise stehen an der Quelle, jeder klappt seinen Abschnitt auf:

| Hinweis | Abschnitt |
|---|---|
| «3 neue Ziele bestätigen» | die neuen Zeilen der Freigabe mit Protokoll, Netz oder Adresse und Port; «Freigeben» oder stehen lassen. Bis dahin ruhen die Einträge (`07` Abschnitt 6.3; `10` 4.2 `POST …/targets/confirm`). |
| «4 Vorschläge zum Zusammenlegen» | je Zeile der neue Eintrag und der vorhandene Sender, mit dem Grund («gleiche Kennung», «gleiches Ziel, neuer Name»); «Anhängen» oder «Eigener Sender», einzeln oder für alle. Abgelehnte kommen nicht wieder (`07` Abschnitt 3; `10` 4.2 `/admin/live/merge-suggestions`). |
| «12 neue Sender in nicht gewählten Gruppen» | Gruppen der Quelle mit Haken, wie in Schritt 3 |
| «5 Sender fehlen in der Liste» | Liste der Sender; nichts zu tun, sie kommen von selbst wieder |

**Löschen** nennt vorher die Zahl der Sender, die verschwinden, und die Zahl der Zuschauer, die gerade
schauen. Es beendet zuerst die Empfänger der Quelle; Zuschauer sehen «Sender im Moment nicht erreichbar» wie
bei einem Ausfall.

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
Profile mit Altersgrenze stehen auf Aus. Das tägliche Schauzeit-Limit des Profils gilt auch für Live-TV, und
Live-Minuten zählen darauf (`11` S-25); die Seite zeigt es nur an, eingestellt wird es am Profil.

**Einstellungen.** Ein Formular: Hauptschalter «Live-TV» (aus: der Bereich verschwindet auf allen Geräten,
Empfänger enden); zugeklappt «Obergrenzen» mit «Warm gehaltene Sender» (12), «Gleichzeitig empfangene
Sender» (32) und «Speicher für Live-TV» (512 MB). Beim ersten Einschalten ohne Quelle führt die Seite in den Assistenten.
Unter dem Hauptschalter derselbe Hinweis «Von unterwegs» wie im Assistenten (Abschnitt 2.4, Befund K-15 aus
Stufe 0), zugeklappt.

**Diagnose (F-6).** Eine Seite, die sich selbst auffrischt; Inhalt nach `12` Abschnitt 5. Je Sender der
Zustand (kalt, warm, läuft), Quelle, Bitrate, Paketfehler, Zuschauer; je Zugang die Plätze und die Geräte,
die sie halten (`11` S-35); letzte Fehler; gemessene Zeit bis zum Bild je Geräteart. Nur lesen, keine
Schalter.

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
liegt der Fokus auf dem zuletzt gesehenen Sender; er wird dabei warm (`05` Abschnitt 2.1). Die Liste kommt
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
  läuft weiter. Bleibt der Fokus kurz stehen, wird der Sender warm (Zeiten in `05` Abschnitt 2); OK wechselt.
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

Die gewählte Tonspur merkt das Gerät je Sender (F-1). Sie gilt nicht auf anderen Geräten; der Server
speichert sie nicht.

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
| Gestört | Vollbild | Letztes Bild bleibt. Nach 2 s ohne neues Bild ein kleines Ladezeichen, kein Text. Nach 10 s «Sender im Moment nicht erreichbar» mit «Anderen Sender wählen»; die Schnellliste bleibt bedienbar. Das Gerät versucht es im Hintergrund weiter. Nach 5 Minuten hört es damit auf; die Meldung bleibt und bekommt den Knopf «Erneut versuchen» (`12` Abschnitt 2). |
| Nicht verfügbar auf diesem Gerät | Liste, Schnellliste, Raster | abgeblendet mit Text; beim Wählen kurzer Hinweis, kein Start |
| Alle Plätze belegt | Vollbild | «Alle Plätze dieses Anbieters sind belegt. Diese Sender laufen gerade:» mit den laufenden Sendern dieses Zugangs aus den erlaubten Gruppen des Profils, ohne Namen von Zuschauern; OK startet einen davon, Zurück führt zur Senderliste. Nur hier erfährt ein Profil, was läuft (`11` S-26). Der eigene Wechsel löst die Meldung nie aus: Er übernimmt den Platz des bisherigen Senders (`04` Abschnitt 3.5). |
| «Schaust du noch?» (F-4) | Vollbild | Nur bei Zugängen mit Limit, nach 4 Stunden ohne Bedienung: Frage mit Zähler von 60 Sekunden und «Weiterschauen». Jede Taste zählt als Ja. Ohne Antwort beendet das Gerät den Strom; der Schirm zeigt «Wiedergabe beendet» mit «Weiter». Die Frage stellt und vollzieht nur das Gerät. |
| Pause | Vollbild | Standbild, Zeichen «Pause», die Leiste zeigt «12 Min. hinter Live» und den Rest «noch 48 Min. Speicher» |
| Zeitversetzt | Vollbild | Zeitleiste von der Pausenstelle bis «Live»; Abstand als Text; Knopf «Live» hervorgehoben |
| Speicher voll oder 60 Minuten erreicht | Vollbild | Die Wiedergabe läuft an der ältesten Stelle weiter; Hinweis «Pause-Speicher ausgeschöpft» |
| Mobilnetz (F-5) | Vollbild | Beim Pausieren einmal je Besuch: «Die Pause lädt im Mobilnetz weiter.» Nur dort, wo das Gerät die Netzart erkennt: in den Apps und im Browser nur mit Chromium auf Android. Sonst erscheint kein Hinweis. |
| Ohne Programm | Liste, Leiste, Raster | Zeile «Jetzt» fehlt; im Raster «Keine Angaben» |
| Keine Sender | Senderliste | «Noch keine Sender.» Für Administratoren mit dem Weg in die Verwaltung |
| Schauzeit-Limit erreicht | Vollbild | Ein laufender Strom endet zur vollen Minute mit der bestehenden Meldung des Schauzeit-Limits; ein neuer Start zeigt dieselbe Meldung. Senderliste und Raster bleiben sichtbar (`11` S-25). |
| Testbetrieb | Vollbild | Sender eines Zugangs mit Zugangsdaten oder Limit starten nicht; es erscheint die bestehende Meldung des Testbetriebs (`11` S-50) |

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
  die Bestätigung der Ziele in Schritt 2, «Erweitert» auf und zu, Abbrechen hinterlässt keinen Entwurf. Auf
  «Quellen»: die Abschnitte «neue Ziele» und «Vorschläge zum Zusammenlegen».
- **Handy-App:** jedes Bedienelement erreichbar und beschriftet, Zurück führt hinaus, zwei Breiten.
- **TV-App:** Steuerkreuz, OK, Zurück, dazu Kanal- und Zifferntasten über `testing/Dpad.kt`; jeder Knopf
  erreichbar, Fokus sichtbar, Zurück führt hinaus, keine Fokusfalle.
- Für jede Seite decken die Tests die Zustände aus Abschnitt 4.4 ab, die auf ihr vorkommen. Der Server
  dazu ist in den Tests ein falsches Gegenüber mit festen Antworten.
- Bauteile, die neu in `web/src/ui` entstehen (Senderzeile, Raster, Senderleiste, Ampelzeile), bekommen
  Storybook-Geschichten mit den Zuständen.
