# 08 Programm

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: LTV-014, LTV-012, V-13, V-14, V-16, F-7, F-11;
`04-architektur.md`, `10-datenmodell-und-api.md`, `11-sicherheit-und-rechte.md`. «Nicht belegt» heisst:
Fachwissen aus der Recherche ohne Nachprüfung an einer Quelle. «Festlegung des Koordinators» heisst: nicht
von Marco entschieden, steht zur Bestätigung an.

## 1. Grundsatz

Das Programm ist Beiwerk. Es darf nie einen Senderwechsel bremsen und nie einen Sender unbrauchbar machen
(V-14). Der Weg des Stroms liest keine Programmdaten. Fehlen sie, läuft alles; es fehlt nur der Text.

Das Paket `live/epg` holt, liest, ordnet zu und speichert. Die Senderliste liefert «Jetzt» und «Danach» aus
einem Abbild im Arbeitsspeicher.

## 2. Quellen und Rangfolge

| Art | Woher | Entsteht |
|---|---|---|
| Kopf der M3U | `url-tvg`, `x-tvg-url`, `tvg-url` in der Zeile `#EXTM3U`; mehrere Adressen mit Komma | von selbst beim Import; je Adresse eine Programmquelle |
| Xtream | `xmltv.php` des Zugangs | von selbst mit der Quelle |
| XMLTV-Adresse | eine Adresse, die die Verwaltung einträgt | von Hand |
| XMLTV-Datei | abgelegte Datei | von Hand; kein Abruf, neu ablegen ersetzt |

**Rangfolge.** Jede Programmquelle hat einen Rang; die Verwaltung ordnet durch Ziehen. Vorgabe (Festlegung
des Koordinators): von Hand eingetragene Quellen zuerst, danach die von selbst entstandenen in der
Reihenfolge ihres Imports.

**Ein Sender, eine Programmquelle.** Ein Sender bezieht sein Programm aus genau einer Quelle: der
ranghöchsten, in der er zugeordnet ist. Sendungen verschiedener Quellen werden nie gemischt (Festlegung des
Koordinators): Sonst entstehen doppelte und überlappende Einträge. Eine Zuordnung von Hand geht jeder
Rangfolge vor.

Dieselbe Adresse in zwei Listen ergibt eine Programmquelle, nicht zwei.

## 3. Abruf

| Anlass | Was geschieht |
|---|---|
| Import einer Quelle | Die Programmquellen der Liste werden sofort geholt; der Assistent zeigt das Ergebnis (`09`) |
| Zweimal täglich | Job `live.epg.refresh` holt alle Programmquellen |
| Von Hand | Knopf «Jetzt aktualisieren» an der Programmquelle |
| Nach dem Aktualisieren einer Senderliste | Nur die Zuordnung läuft neu, ohne Abruf |

- **Zeitfenster** (Festlegung des Koordinators): 04:30 bis 06:30 und 16:30 bis 18:30 Ortszeit des Servers,
  über den bestehenden Zeitplaner; in der Verwaltung unter «Hintergrundjobs» einstellbar wie die anderen.
- **Schonend:** Der Server sendet `If-None-Match` und `If-Modified-Since`. Antwortet die Quelle mit 304,
  bleibt alles, wie es ist.
- **Fehler:** Ein fehlgeschlagener Abruf lässt die alten Daten stehen. Die Programmquelle zeigt den Fehler und
  den Zeitpunkt des letzten guten Abrufs. Der Job versucht es nach 15 Minuten und nach einer Stunde erneut
  (Festlegung des Koordinators).
- **Netzschutz:** Der Abruf läuft über den geschützten Wähler wie jede Quelle (`11` S-14). Eine
  Programmquelle im Heimnetz braucht eine freigegebene Adresse.
- **Testbetrieb:** Der Abruf ist `GET` und gilt als «liest nur» (`11` S-50).
- Kopfzeilen der Senderquelle (User-Agent) gelten auch für ihre Programmquellen aus dem Kopf der M3U und für
  `xmltv.php`.

## 4. XMLTV lesen

Der Leser arbeitet als Strom: Er hält nie die ganze Datei im Speicher.

| Punkt | Regel |
|---|---|
| Verpackung | unverpackt und gzip, erkannt am Anfang des Inhalts, nicht an der Endung. `xz` und `zip` nicht in der ersten Fassung (Festlegung des Koordinators). |
| Grösse | höchstens 100 MB verpackt und 1 GB entpackt; der Entpacker bricht an der Grenze ab (`11` S-41) |
| Texte | Titel höchstens 300 Zeichen, Beschreibung höchstens 4000; länger wird gekürzt (Festlegung des Koordinators) |
| Externe Verweise | werden nicht aufgelöst; `encoding/xml` kennt keine externen Entitäten |
| Zeichensatz | UTF-8; eine andere Angabe im Kopf wird umgewandelt, soweit Go sie kennt |
| Kaputte Datei | Bis zum Fehler Gelesenes wird verworfen. Die alten Daten bleiben. |

**Was gelesen wird.**

| Element | Verwendung |
|---|---|
| `<channel id>` | Schlüssel des Senders in dieser Programmquelle |
| `<display-name>` (mehrere) | Namen für die Zuordnung |
| `<icon src>` am Sender | Logo, zweite Wahl (Abschnitt 8) |
| `<programme start stop channel>` | Sendung |
| `<title lang>`, `<sub-title lang>`, `<desc lang>` | Texte, je Sprache |
| `<category>` | erste Kategorie, nur zur Anzeige |
| alles andere (`episode-num`, `rating`, `credits`, Bilder der Sendung) | überlesen |

**Zwei Durchgänge in einem Abruf.**

1. Alle `<channel>` lesen und zuordnen (Abschnitt 6). XMLTV stellt die Sender voran. Tut eine Datei das
   nicht, liest der Server sie ein zweites Mal aus der Zwischendatei.
2. `<programme>` lesen. Behalten wird nur, was zu einem Sender der Senderliste gehört **und** im Fenster
   liegt. Alles andere wird beim Lesen verworfen.

So bleibt die gespeicherte Menge klein, auch wenn die Datei Tausende Sender führt: einige Hundert Sender mal
sieben Tage sind einige Zehntausend Zeilen.

Für die Suche im Zuordnungs-Assistenten behält der Server von **allen** Sendern der Programmquelle Schlüssel,
Namen und Logo (`epg_channels`), aber keine Sendungen.

## 5. Zeit und Sprache

- **Fenster:** Sendungen, die jetzt laufen oder in den nächsten sieben Tagen beginnen. Vergangenes fällt
  beim nächsten Abruf weg; dazwischen blendet die Abfrage es aus.
- **Zeitpunkte in UTC.** XMLTV schreibt `JJJJMMTThhmmss ±hhmm`. Der Leser rechnet mit dem Versatz in UTC um.
  Fehlt der Versatz, gilt UTC (nicht belegt; so beschreibt es das Format).
- **`tvg-shift`:** Die Verschiebung eines Eintrags in Stunden wird beim Speichern eingerechnet, je Sender.
- **Zeitzone und Sommerzeit rechnet das Gerät.** Der Server liefert feste Zeitpunkte. Web und Apps zeigen
  sie in der Zeitzone des Geräts. Eine Sendung über die Zeitumstellung hat so immer die richtige Dauer.
- **Fehlendes Ende:** Hat eine Sendung kein `stop`, endet sie mit dem Beginn der nächsten desselben Senders.
- **Überlappung:** Die später beginnende Sendung gewinnt; die frühere wird gekürzt.
- **Lücken** bleiben Lücken. Das Raster zeigt «Keine Angaben».
- **Mehrsprachige Texte:** Der Server speichert je Sendung alle Sprachen. Geliefert wird die Sprache des
  Profils, sonst die erste der Datei. Texte ohne Sprachangabe gelten als «erste».

## 6. Zuordnung in drei Stufen

Zugeordnet wird ein Sender der Senderliste zu einem Sender einer Programmquelle. Massgeblich sind `tvg-id`
und Namen der Einträge des Senders, in der Reihenfolge seiner Quellen (LTV-012); bei Xtream `epg_channel_id`.

| Stufe | Regel | Ergebnis | Kennzeichen |
|---|---|---|---|
| 1 | gleiche Kennung: `tvg-id` gleich `<channel id>`, ohne Gross und klein, ohne Leerzeichen am Rand | von selbst | «nach Kennung» |
| 2 | eindeutig gleicher Name | von selbst | «nach Name» |
| 3 | ähnlicher Name | Vorschlag im Zuordnungs-Assistenten | «offen» |
| – | von Hand gesetzt oder abgelehnt | bleibt | «von Hand» |

**Stufe 2: «eindeutig gleicher Name».** Beide Namen werden bereinigt und verglichen.

| Bereinigung | Beispiel |
|---|---|
| Gross und klein angleichen, Akzente und Umlaute auf Grundbuchstaben | «Télé» wird «tele» |
| Qualitätszusätze am Ende entfernen: `HD`, `FHD`, `UHD`, `4K`, `SD`, `HEVC`, `H265` | «SRF 1 HD» wird «srf 1» |
| Leerzeichen, Punkte, Bindestriche, Unterstriche, Klammern samt Inhalt entfernen | «SRF 1 (Backup)» wird «srf1» |
| Länderpräfix der Liste entfernen (`CH:`, `DE \|`), aber als Land merken | «CH: SRF 1» wird «srf1», Land CH |

Von selbst zugeordnet wird nur, wenn **genau ein** Sender der Programmquelle den bereinigten Namen trägt und
keiner der Sperrgründe gilt. `tvg-name` und alle `<display-name>` zählen als Namen.

**Nie von selbst zusammengeführt** (auch nicht bei gleichem bereinigtem Namen):

| Sperrgrund | Beispiel |
|---|---|
| Zeitversetzte Sender: `+1`, `+2`, `+24`, «Timeshift» | «Sender +1» ist nicht «Sender» |
| Regionalfenster: der Name trägt einen Zusatz, den der andere nicht hat | «Sender Nord» ist nicht «Sender» |
| Verschiedene Länder: Präfix der Liste oder Endung der Kennung (`.ch`, `.de`) widersprechen sich | «srf1.ch» ist nicht «DE: …» |
| Verschiedene Ziffern | «Sender 1» ist nicht «Sender 2» |
| Mehrere Treffer | zwei Sender der Programmquelle heissen gleich |

Diese Wörter und Zeichen werden vor der Bereinigung erkannt und nie entfernt.

**Stufe 3: Vorschläge.** Für jeden Sender ohne Zuordnung sucht der Server die drei ähnlichsten Namen (gleiche
Bereinigung, dann Abstand der Zeichenfolgen). Ein Vorschlag wird nie von selbst wirksam.

**Neue Läufe.** Nach jedem Abruf und nach jeder Aktualisierung einer Senderliste läuft die Zuordnung neu,
aber nur für Sender mit Kennzeichen «offen» oder ohne Programm. «Von Hand», «nach Kennung» und «nach Name»
bleiben. Verschwindet der zugeordnete Sender aus der Programmquelle, bleibt die Zuordnung stehen und der
Sender ist vorübergehend ohne Programm; kommt er wieder, ist das Programm wieder da (V-16).

**Zusammengelegte Sender** (LTV-012) haben ein Programm, nicht eines je Quelle. Beim Trennen behält jeder Teil
die Zuordnung, wenn sie von seinem Eintrag stammt; sonst läuft sie für ihn neu.

## 7. Zuordnungs-Assistent und Zuordnung von Hand

Seite «Programm» der Verwaltung, Bereich «Zuordnung» (`09` Abschnitt 2.3).

- Zeigt nur, was Arbeit braucht: Sender mit Vorschlag und Sender ohne Programm. Die Zahl steht oben:
  «212 von 240 Sendern haben ein Programm. 19 Vorschläge, 9 ohne Treffer.»
- Je Zeile: Sender mit Logo, der beste Vorschlag mit Namen, Programmquelle und der laufenden Sendung als
  Beleg. Knöpfe «Übernehmen», «Anderer», «Kein Programm».
- «Alle Vorschläge übernehmen» nimmt nur Vorschläge mit hoher Ähnlichkeit; der Rest bleibt stehen.
- «Anderer» öffnet die Suche über alle Sender aller Programmquellen.
- Einträge «nach Name» lassen sich filtern und einzeln lösen: Die Automatik soll prüfbar sein.
- **Abgelehnte Vorschläge** merkt sich der Server (`live_epg_map_rejects`) und schlägt sie nicht wieder vor.
- **«Kein Programm»** ist eine Zuordnung von Hand: Der Sender bleibt ohne Programm und erscheint nicht mehr
  im Assistenten.

Die Zuordnung von Hand am einzelnen Sender (Seite «Sender») nutzt dieselbe Suche.

## 8. Logos

| Rang | Quelle |
|---|---|
| 1 | von der Verwaltung gesetzt (Adresse oder Datei) |
| 2 | `tvg-logo` der M3U oder `stream_icon` von Xtream, in der Reihenfolge der Quellen des Senders |
| 3 | `<icon>` des zugeordneten Senders der Programmquelle |
| 4 | kein Logo: Nummer und Name auf neutralem Feld |

- **Der Server holt und speichert.** Geräte laden Logos nur von Slouchcat (`GET /live/logos/{ref}`), nie bei
  der Quelle: Sonst erfährt ein fremder Host die Adressen der Zuschauer, und Kopfzeilen der Quelle fehlen.
- Der Job `live.logo.fetch` holt Logos nach dem Import und nach dem Abruf des Programms, mit kleiner
  Parallelität und einer Frist je Bild. Die Senderliste wartet nie darauf.
- Schranken: höchstens 2 MB, nur die Bildformate der Radio-Logos, Netzschutz wie jede Quelle (`11` S-43, S-14).
- Gespeichert im Zwischenspeicher des Servers unter eigener Kennung, auf eine einheitliche Grösse verkleinert.
  Ein Bild, das nicht ladbar ist, wird nach 7 Tagen neu versucht (Festlegung des Koordinators).
- Die Antwort trägt eine lange Gültigkeit; ändert sich das Logo, ändert sich die Kennung.

## 9. Programm von Xtream

- Der Server nutzt `xmltv.php`: ein Abruf für alle Sender, derselbe Leser, dieselben Schranken.
- Die Zuordnung der Stufe 1 nimmt `epg_channel_id` des Senders als Kennung.
- `get_short_epg` und `get_simple_data_table` (Abrufe je Sender, Titel in Base64) nutzt der Server nicht:
  Hunderte Abrufe statt einem, und die Zeitangaben sind je Anbieter verschieden (nicht belegt).
- Liefert ein Zugang kein `xmltv.php`, hat die Quelle kein eigenes Programm. Die Verwaltung kann eine
  XMLTV-Adresse dazunehmen; die Zuordnung nach Name greift dann wie sonst.
- Der Abruf des Programms zählt nicht als Verbindung im Sinn des Limits (nicht belegt; Stufe 0 prüft).

## 10. Speicherung

Eigene SQLite-Datei `live-epg.db` neben der Hauptdatenbank (Festlegung des Koordinators, `10` Abschnitt 3).

| Wo | Was |
|---|---|
| `live-epg.db` | `epg_channels` (alle Sender jeder Programmquelle), `epg_programmes` (nur zugeordnete Sender, nur das Fenster) |
| Hauptdatenbank | Programmquellen (`live_epg_sources`), Zuordnung am Sender (`epg_ref`, `epg_match`), abgelehnte Vorschläge |
| Arbeitsspeicher | Abbild «Jetzt» und «Danach» je Sender |

- **Neu aufbauen:** Die Datei ist nicht in der Sicherung. Fehlt sie oder passt ihr Schema nicht, legt der
  Server sie leer an und stösst den Abruf an. Was von Hand entstand, liegt in der Hauptdatenbank und bleibt.
- **Ersetzen je Programmquelle:** Ein Abruf schreibt in einer Transaktion: alte Zeilen der Quelle weg, neue
  hinein. Leser sehen den alten Stand bis zum Abschluss (WAL). Der übrige Server ist davon unberührt.
- **Abbild:** Nach jedem Abruf und jede Minute berechnet der Server «Jetzt» und «Danach» neu. `GET
  /live/channels` und `GET /live/now` lesen nur das Abbild und berühren keine Datei.
- Der Zugriff auf `live-epg.db` gehört allein `live/epg`. Die Datei enthält keine Titel der Bibliothek.

## 11. Was das Gerät bekommt

| Operation | Inhalt | Wann |
|---|---|---|
| `GET /live/channels` | Senderliste mit «Jetzt» (Titel, Beginn, Ende) und «Danach» (Titel, Beginn) | beim Öffnen von Live-TV; mit `ETag` |
| `GET /live/now` | nur «Jetzt» und «Danach» aller erlaubten Sender | jede Minute, solange Liste oder Senderleiste sichtbar ist, und am Ende der laufenden Sendung |
| `GET /live/guide` | Raster seitenweise: ein Zeitfenster von 6 Stunden und 50 Sender je Seite, gefiltert nach Gruppe; nur Titel, Beginn, Ende, Kennung | beim Blättern im Raster |
| `GET /live/programmes/{id}` | eine Sendung mit Untertitel, Beschreibung, Kategorie | beim Öffnen einer Sendung |

- Seitengrösse und Fenster des Rasters: Festlegung des Koordinators.
- Alle Operationen sind `scoped`: Ein Profil sieht nur Sendungen seiner erlaubten Sender; sonst 404.
- Die Senderleiste beim Wechsel braucht keinen Abruf: Sie zeigt «Jetzt» aus der Liste, die das Gerät schon
  hat (`05` Abschnitt 2).
- Das Gerät hält die Senderliste und das zuletzt geladene Raster im Speicher, nicht dauerhaft.
- Auf einer Verbindung mit Volumengrenze (F-5) lädt das Gerät Raster und Logos nur für das Sichtbare.

## 12. Verhalten ohne Programm (V-14)

| Lage | Verhalten |
|---|---|
| Sender ohne Zuordnung | Liste und Senderleiste zeigen Nummer, Logo, Name; die Zeile «Jetzt» fehlt. Das Raster zeigt den Sender mit «Keine Angaben». |
| Programmquelle seit Tagen nicht erreichbar | Vorhandene Daten gelten, bis sie ablaufen; danach wie ohne Zuordnung. Die Verwaltung sieht den Fehler an der Programmquelle und in der Diagnose. |
| Gar keine Programmquelle | Live-TV läuft. Der Eintrag «Programm» der Zuschauer-Navigation fehlt. |
| Abruf oder Zuordnung läuft gerade | Kein Einfluss auf Wiedergabe und Wechsel; der Job läuft mit niedriger Priorität und einer Verbindung. |
| `live-epg.db` beschädigt | Der Server legt sie neu an; bis zum Abruf wie ohne Programm. |

## 13. Kein EIT

Der Server liest keine Programmdaten aus dem Strom (EIT, PID `0x12`). Gründe: IPTV-Ströme führen sie oft nicht
oder nur «jetzt und danach»; der Server müsste jeden Sender empfangen, um sie zu sammeln, und das widerspricht
Limits und Warmhalte-Regel (LTV-014).

## 14. Was Stufe 0 und der Bau prüfen

1. Grösse und Dauer: Abruf und Lesen von Marcos echten Programmquellen; Ziel unter 60 Sekunden und unter
   150 MB Arbeitsspeicher (Festlegung des Koordinators, als Akzeptanzwert für Stufe 2 vorgeschlagen).
2. Trefferquote der Stufen 1 und 2 an Marcos echten Listen, und jede falsche Zuordnung «nach Name» einzeln.
3. Ob `xmltv.php` als Verbindung zählt.
4. Ob Dateien ohne vorangestellte `<channel>` in der Praxis vorkommen.
