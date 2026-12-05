# Prüfung 5: Gegenprüfung der Umsetzung von Fassung 2

**Datum:** 5. Dezember 2026. **Art:** unabhängige Gegenprüfung von Fassung 2 (Konzept 30, Live-TV). Nur gelesen, nichts geändert. Geprüft: `01` bis `15`, `README.md`, `anhang/pruefung-1` bis `-4`.

**Stand der Befunde:** alle behoben; die Beschlüsse dazu stehen in `pruefung-4-umsetzung.md` (R-16). Der Bericht
beschreibt den Stand von Commit `53eee2966`; Zeilennummern und die Zählung «B-1 bis B-18» gelten für diesen
Stand. Der Prüfer hatte kein Schreibwerkzeug; der Koordinator hat den Bericht unverändert gespeichert.

Schwere: hoch = ändert Verhalten oder verhindert den Bau; mittel = Papiere widersprechen sich; niedrig = Zahl, Wort, Verweis. «Z. n» heisst Zeile n der Datei.

## 0. Ergebnis in Zahlen

| Schwere | Anzahl |
|---|---|
| hoch | 1 |
| mittel | 15 |
| niedrig | 9 |
| Befunde gesamt | 25 |

- R-01 bis R-15 stehen in allen Papieren, ausser an den Stellen in Abschnitt 1. Alter Stand (Leerpakete, `discontinuity_indicator`, springender Lesezeiger, Zuschauer behalten Verbindung, «erlaubte Tageszeit», `GET /live/running`, `X-Live-Warm`, `audio_prefs`, `503 live_disabled`, «ein Platz bleibt immer frei», Platzzähler je Quelle, Logos über FFmpeg, Sparen nach Netzart, «fünf Kandidaten») ist ausser 1-1 und 1-7 nirgends mehr.
- Verweise: 156 Abschnittsverweise zwischen Papieren stimmen. Alle FA/NA (FA-001 bis FA-104, NA-001 bis NA-043), AK, A-01 bis A-28, S-01 bis S-61 und LTV-Nummern sind definiert.
- Kopfzeile «Fassung 2» steht in `01` bis `15` und `README.md`. Kein Eszett. Keine Multicast-Adressen eines Anbieters (nur `224.0.0.0/4`, `/24`, `169.254.169.254`), keine Zugangsdaten. 10 Mermaid-Diagramme geprüft, eine Stelle fehlerhaft (5-1).
- `10`: 14 Tabellen, 54 Operationen (14 Zuschauer, 40 Verwaltung) nachgezählt, stimmt.
- `02` Abschnitt 4: B-1 bis B-18 und README «18 Punkte» stimmen. Fundstellen stimmen, bis auf die Befunde in Abschnitt 3.

## 1. Beschlüsse R-01 bis R-15 gegen die Papiere

| Nr | Schwere | Stelle 1 | Stelle 2 | Vorschlag |
|---|---|---|---|---|
| 1-1 | mittel | `11` §4 Schluss: «ohne TLS bleibt es bei HTTP/1.1 mit Reserveverbindung» | `04` §3.3: «Eine Reserveverbindung gibt es nicht»; R-13 L-1 | Satz auf «bleibt es bei HTTP/1.1 und einer eigenen Verbindung je Abruf» ändern |
| 1-2 | mittel | `12` §2 Zeile «solange gestört»: «hält den neuen Abruf offen wie bei einem kalten Start» (kein Byte) | `12` §2: «15 s ohne ein Byte auf einem Abruf … Wächter bricht den Abruf ab»; `06` 1.2; `03` NA-009 | Festlegen, ob der Wächter erst nach dem ersten Byte des Abrufs greift oder bei gehaltenem Abruf alle 15 s neu stellt; Folge für die 5 min und das Limit nennen (G-9 nur halb gelöst) |
| 1-3 | mittel | `12` §1 «Kurz: Daten bleiben bis 3 s aus … Niemand merkt mehr als ein stehendes Bild» | `12` §2: «2 s: Sender gestört. Schliesst die Antworten aller Zuschauer» | «bis 3 s» in §1 auf «bis 2 s» setzen |
| 1-4 | mittel | `04` §4 Störung: «Nach 3 Sekunden wechselt er auf die nächste Quelle» | `12` §2 Spalte «Zeit seit dem letzten Nutzpaket»: 3 s; AK-1-8: «spätestens 5 s nach dem Ausfall» | In `04` «3 Sekunden nach dem letzten Nutzpaket» schreiben |
| 1-5 | mittel | `13` §5: «(A-01 bis A-25)» | `14` §3.2: A-01 bis A-28; AK-0-4: «A-01 bis A-28» | `13` auf A-28 ändern (R-06) |
| 1-6 | niedrig | `07` §4 Karenz: «Vorgabe 0 s … (Vorgabe 2 s; Stufe 0 misst …)» | `04` §3.5: «`grace_ms`, Vorgabe 2 s»; `03` FA-089 | «Vorgabe 2 s, nur nach Abweisung» in `07` einzeln sagen |
| 1-7 | niedrig | `02` LTV-013: «Die erlaubte Tageszeit des Profils gilt auch für Live-TV» | R-15: «In allen Papieren heisst es neu: … Schauzeit-Limit» | Hinweis direkt am Entscheid (Fussnote «Zu LTV-013» steht darunter), kein Eingriff in Marcos Wortlaut nötig |
| 1-8 | niedrig | R-11 B9: «kalter Start (`04`)» | Diagramm «Kalter Start» liegt in `05` §4; `04` hat Beitritt und voller Zugang | R-11 oder `04` angleichen |
| 1-9 | niedrig | R-07: Updater-Port auf `127.0.0.1`, `SLOUCHCAT_UPDATER_URL` (steht in `07` §6.1, `15` §5) | `11` S-51 nennt nur Caddy | S-51 um den Updater-Satz ergänzen |

## 2. Widersprüche zwischen den Papieren

| Nr | Schwere | Stelle 1 | Stelle 2 | Vorschlag |
|---|---|---|---|---|
| 2-1 | hoch | `02` §4.1 B-5: «Für die Vorführung auf dev und die Abnahme auf test öffnet ihn nur ein Schalter»; `11` S-50: «und für Marcos Abnahme eines Kandidaten auf test öffnet nur ein Schalter … den Empfang» | `15` §1: «Auf test bleibt der Empfang für Zugänge gesperrt»; `03` NA-022: «für eine Vorführung auf dev»; `14` AK-1-19: «auf dev» | Entscheiden, ob test den Schalter bekommt; B-5, S-50, `15` §1, NA-022 und AK-1-19 danach gleich schreiben (Marco bestätigt B-5) |
| 2-2 | mittel | `03` FA-069: «Schritt 3 lässt … Ziele im Heimnetz bestätigen» | `09` §2.1: «Bestätigung der Ziele in Schritt 2 statt in Schritt 3»; `02` B-17; `11` S-15 | FA-069 auf Schritt 2 umstellen |
| 2-3 | mittel | `10` §4.1 `GET /live/channels/{id}/direct` Stufe 1; §2 `live_sources.direct`, `live_channels.direct_override` Stufe 1 | `15` §2 Stufe 1 nennt keinen Direktweg, keine Stufe tut es; `14` §6 hat keinen AK dafür | Direktweg in `15` Stufe 1 und in einen AK aufnehmen, oder die Stufe in `10` ändern |
| 2-4 | niedrig | `14` §1.1 Z. 20/21: «FA-035 nennt keine Zahl», «NA-004 nennt keine Zahl» | `03` NA-029 (50 ms), NA-030 (10 ms) tragen die Zahlen | Anforderungsspalte auf NA-029 und NA-030 setzen |
| 2-5 | niedrig | `10` §4.2 Diagnose Stufe 1: «`GET /admin/live/diag/channels/{id}` (letzte Fehler, Zeitmarken)» | `15` Stufe 1: «Diagnose-Grundseite (Zustand, Quelle, Zuschauer, Plätze, Zeit bis Bild)»; Stufe 4: «letzte Fehler» | Stufe der Operation oder Inhalt der Grundseite angleichen |
| 2-6 | niedrig | `13` §3 Belege «B-1 bis B-31» | `02` §4.1 Punkte «B-1 bis B-18» | Belege in `13` umbenennen (z. B. «Q-1») |
| 2-7 | niedrig | `06` §1.2: «404, 403 watch_limit_reached, 409 live_source_full, 409 live_unplayable: Kein Wiederholen» | `10` §4.1 führt zusätzlich «409 sandbox» («nein») | `409 sandbox` in `06` ergänzen |

## 3. Abschnitt 4 von `02-entscheide.md`

| Nr | Schwere | Stelle 1 | Stelle 2 | Vorschlag |
|---|---|---|---|---|
| 3-1 | (= 2-1) | B-5 | `15` §1 | siehe 2-1, nicht doppelt gezählt |
| 3-2 | mittel | B-7: «nimmt Caddy und den Updater mit ins Host-Netz» | `07` §6.1: Updater «veröffentlicht seinen Port … auf `127.0.0.1`»; `14` A-18 | B-7 auf «Caddy im Host-Netz, Updater mit Port auf 127.0.0.1» setzen |
| 3-3 | mittel | B-1 «Das erste Bild kommt so früh wie bisher» nennt die Startbild-Regel nicht | `04` §3.3 «neueste Vollbild … mindestens 500 ms hinter dem Kopf»; LTV-001 «am letzten Vollbild» | Regel samt 500 ms in B-1 aufnehmen |
| 3-4 | mittel | fehlt in B-1 bis B-18: `06` §3 «Festlegung des Koordinators (Zusatz zu LTV-007): Auch AC-3 und E-AC-3 gehen über MSE» | LTV-007 «dekodiert ein WASM-Decoder» (R-11 A12 nennt es «Festlegung») | neuer Punkt B-19 |
| 3-5 | mittel | fehlt: `06` §3.1 «Ausgabe in Stereo; Mehrkanalton mischt der Decoder herunter» | F-1 «Alle Tonspuren werden durchgereicht» | neuer Punkt (spürbar bei Mehrkanalton) |
| 3-6 | mittel | fehlt: `06` §2.2 «Verlässt man die App, endet der Abruf sofort und das Gespeicherte wird gelöscht»; «kein Ton im Hintergrund» | LTV-015, LTV-009 | neuer Punkt |
| 3-7 | mittel | fehlt: `15` Stufe 4 / `06` §4.3 «kurze Pause im Puffer», 30 bis 60 s für durchgereichtes HLS (R-11 A16) | LTV-018 «brauchen für die Pause eine eigene Lösung»; LTV-009 | neuer Punkt |
| 3-8 | mittel | fehlt: `03` FA-048 «Wo das Gerät das Netz erkennt … zeigt es einmal einen Hinweis» (R-11 A5) | F-5 «zeigt einmal einen Hinweis» | neuer Punkt (verengt F-5) |
| 3-9 | niedrig | fehlt: `07` §2 «`udp://` ohne `@` … nicht unterstützt»; §6.5 «Kein IPv6-Multicast» | V-02, F-12 «UDP und RTP» | in B-10 oder neuem Punkt nennen |

Fundstellen von B-1 bis B-18 (ausser B-5 und B-7) stimmen mit den Papieren überein.

## 4. Offene Befunde aus den drei Prüfberichten (kritisch, hoch, gewichtig, mittel)

| Nr | Schwere | Befund aus Prüfbericht | Stand in Fassung 2 | Vorschlag |
|---|---|---|---|---|
| 4-1 | (= 1-2) | Prüfung 1 G-9, Prüfung 3 A3: Wächter und Lebenszeichen | Leerpakete gestrichen, Tabelle in `12` §2 da; Wächter gegen gehaltenen Abruf ungeklärt | siehe 1-2 |
| 4-2 | (= 2-1) | Prüfung 1 G-6, Prüfung 2 M-7: Plätze von test und dev | Sperre da (S-50), Schalter widersprüchlich beschrieben | siehe 2-1 |

Alle anderen Befunde mit Schwere kritisch, hoch, gewichtig oder mittel sind umgesetzt: Prüfung 1 K-1 bis K-3 und G-1 bis G-8, Prüfung 2 H-1, H-2 und M-1 bis M-12, Prüfung 3 A1 bis A19, B1 bis B10, C1 bis C6. Die Prüfung belegt die Stellen: `04` §3.2 und §3.5, `05` §5, `07` §6.1, `10` §2 und §4, `11` S-03 bis S-61, `12` §2 bis §6.

## 5. Verweise und Form

| Nr | Schwere | Stelle | Befund | Vorschlag |
|---|---|---|---|---|
| 5-1 | mittel | `05` §4 Mermaid Z. 131: `Q->>S: Pakete; PAT, PMT, erstes Vollbild`; Z. 133: `G->>G: erstes Bild; Vorrat wächst über das Abspieltempo` | Semikolon trennt in Mermaid Anweisungen, der Rest ist ungültig: Diagramm lässt sich nicht darstellen | Semikolon durch Komma oder Punkt ersetzen |

Ohne Befund: tote Abschnittsverweise, Kopfzeile «Fassung 2» (`anhang/pruefung-4-umsetzung.md` trägt keine Fassung, als Anhang gewollt), Eszett, Anbieter-Adressen, Zugangsdaten, Betriebsnamen (CT 190/191/192 in `15` §3 stehen auch in `CLAUDE.md`).
