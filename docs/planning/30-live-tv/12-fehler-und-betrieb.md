# 12 Fehlerbehandlung, Diagnose und Ressourcen

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: F-3, F-4, F-6, F-9, LTV-008, LTV-012; `04-architektur.md`.
Fassung 2 arbeitet die Prüfungen ein (`anhang/pruefung-4-umsetzung.md`, R-02, R-03, R-12). Abschnitt 2 ist
die einzige Stelle, die den Ablauf einer Störung festlegt; die anderen Papiere verweisen hierher.

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024): K-1 (Ziel nach einem Bruch), K-2 (Ende nach 5 Minuten Störung), K-3 (Grenze für
HLS-Ketten), K-4 (Startfrist). Stufe 0 ist geschlossen; was dieses Papier Stufe 0 zuschreibt, ist gemessen,
soweit der Bericht es nennt, sonst misst es die Abnahme von Stufe 1 (`14` Abschnitt 6). «Festlegung des
Koordinators (Fassung 3)» steht in `02` Abschnitt 4.4.

## 1. Drei Arten von Störung

| Art | Merkmal | Antwort |
|---|---|---|
| Kurz | Daten bleiben bis 2 s aus; einzelne Paketverluste | Niemand merkt mehr als ein stehendes Bild. Der Server wartet. |
| Anhaltend | Quelle über 2 s weg (HLS-Kette: über 1,5 Zieldauern plus 2 s) oder antwortet mit Fehler | Bruch nach Abschnitt 2: neuer Abruf, Neuverbinden, nach 3 s ohne Nutzpaket Ersatzquelle, falls vorhanden. Nach 10 s Meldung am Gerät, Versuch läuft weiter. Nach 5 min endet der Versuch. |
| Unverträglich | Format, das das Gerät nicht dekodiert; Quelle, die kein MPEG-TS und kein HLS liefert; verschlüsselt, mehrere Programme, Pakete zu 192 oder 204 Byte | Sender ist auf diesem Gerät als nicht verfügbar markiert oder im Assistenten abgewiesen. Kein Versuch beim Schauen. |

## 2. Ablauf bei einer Störung

**Grundregel (R-02): Jeder Bruch beendet die HTTP-Antwort. Das Gerät stellt sofort einen neuen Abruf. Bleibt
der Inhalt gleich (langsamer Zuschauer), bekommt es einen warmen Start; nach neuem Inhalt (neue PMT, Wechsel
der Quelle, Ersatzquelle) liegt kein gültiges Vollbild im Ring, und der Abruf wartet wie ein kalter Start auf
das nächste** (LTV-024, Befund K-1 aus Stufe 0; die zwei Ziele stehen in `14` Abschnitt 1.1). Der Server schreibt kein Paket um, setzt kein Kennzeichen im Strom und sendet
keine Leerpakete. Grund: Die Spieler verdauen Brüche mitten im Strom nicht verlässlich. Media3 liest nach
der ersten PMT keine weitere und beachtet `discontinuity_indicator` nicht (Prüfung 1, am Bytecode von
Media3 1.11.1 geprüft); im Browser bräuchte jeder Bruch ohnehin ein neues Aufsetzen. Ein neuer Abruf ist
der eine Weg, der überall geht, und er ist so schnell wie ein Senderwechsel.

Als Daten zählen TS-Pakete der PIDs des Programms. Leerpakete der Quelle (PID `0x1FFF`) zählen nicht.

Für HLS-Ketten gilt in der Tabelle statt 2 s die Grenze 1,5 Zieldauern plus 2 s, weil Daten dort nur einmal
je Zieldauer kommen (Festlegung des Koordinators, Fassung 3, Befund K-3 aus Stufe 0; `04` Abschnitt 4). Die
übrigen Zeiten zählen ab dieser Grenze gleich weiter.

| Zeit seit dem letzten Nutzpaket | Server | Gerät |
|---|---|---|
| 0 bis 2 s | wartet | spielt seinen Vorrat, dann steht das Bild |
| 2 s | Sender `gestört`. Schliesst die Antworten aller Zuschauer des Senders. Verbindet die Quelle neu: sofort, dann nach 1, 2 und 5 s, danach alle 5 s | Antwort zu Ende: sofort neuer Abruf. Das letzte Bild bleibt stehen (F-10). Nach 2 s ohne neues Bild ein kleines Ladezeichen, kein Text |
| solange `gestört` | hält den neuen Abruf offen wie bei einem kalten Start und sendet erst, wenn wieder ein Vollbild im Ring steht | wartet |
| 3 s | wechselt auf die nächste Quelle des Senders, falls vorhanden | |
| Daten wieder da | PAT, PMT und Schub ab dem Startbild an alle wartenden Abrufe | zeigt das Bild; keine Meldung |
| 10 s ohne Bild | versucht weiter | Meldung «Sender im Moment nicht erreichbar», mit «Anderen Sender wählen»; die Senderliste bleibt bedienbar |
| 15 s ohne ein Byte auf einem Abruf | | der Wächter im Gerät bricht den Abruf ab und stellt ihn sofort neu, auch wenn der Server ihn nur offen hält; der Spieler hängt nie |
| 5 min `gestört` | beendet den Empfänger und gibt den Platz frei. Wartende Abrufe haben ihren Kopf mit `200` schon bekommen; der Server beendet sie ohne Daten. Er merkt sich je Gerät, dessen Abruf er so beendet hat, ein einmaliges `503 live_source_down` für diesen Sender, höchstens 60 s lang (so lang wie der Nachlauf), und beantwortet dessen nächsten Abruf sofort damit (Befund K-2 aus Stufe 0) | stellt nach dem Ende sofort neu, bekommt `503`, bleibt bei der Meldung und stellt nicht mehr von selbst neu; ein Tastendruck versucht es wieder und startet den Sender neu |

Dazu gilt:

- Der Wächter greift auch bei einem Abruf, den der Server offen hält (gestörter Sender, kalter Start einer
  langsamen Quelle). Das Gerät stellt dann alle 15 s einen neuen Abruf. Das kostet nichts: Ein wartender
  Abruf belegt keinen eigenen Platz; den Platz hält der Empfänger des Senders, und der neue Abruf tritt
  demselben Empfänger bei.
- Die 5 Minuten zählt der Server je Sender ab dem Wechsel auf `gestört`, nicht je Abruf. Ein neu gestellter
  Abruf setzt sie nicht zurück; erst ein Vollbild im Ring beendet die Störung.
- Das einmalige `503` je Gerät, höchstens 60 s lang, ist eine Festlegung des Koordinators (Fassung 3, Befund
  K-2 aus Stufe 0): Der sofortige neue Abruf des Geräts erfährt so den Zustand; der nächste Abruf, nach einem
  Tastendruck, startet den Sender neu. Geräte, die nicht zuschauten, bekommen kein `503`, sondern einen
  kalten Start. Die API ändert sich dafür nicht.
- Ein gestörter Sender ohne wartenden Abruf endet nach dem Nachlauf von 60 s. Die Lücke zwischen dem
  abgebrochenen und dem neuen Abruf des Wächters liegt weit darunter.
- Scheitert ein Abruf an Netz oder Server (kein `200`, Verbindung weg), stellt das Gerät ihn neu: sofort,
  nach 1, 2, 5 s, dann alle 5 s. `404`, `403` und `409` wiederholt es nicht.
- Auf der Ersatzquelle bleibt der Sender, bis sie ausfällt oder der Empfänger endet (`04` Abschnitt 4).
- AK-1-8 misst die Ersatzquelle so: 3 s bis zum Wechsel plus Start der zweiten Quelle, zusammen höchstens 5 s.

```mermaid
sequenceDiagram
  participant G as Gerät
  participant S as Server
  participant Q1 as Quelle 1
  participant Q2 as Quelle 2
  Q1--xS: Daten bleiben aus
  Note over S: 2 s ohne Nutzpaket: gestört
  S--xG: Antwort beendet (Bruch)
  G->>S: neuer GET, letztes Bild bleibt stehen
  S->>Q1: neu verbinden (sofort, 1 s)
  Note over S: 3 s: Ersatzquelle
  S->>Q2: Platz nehmen, verbinden
  Q2->>S: Pakete, erstes Vollbild
  S->>G: PAT, PMT, Strom ab Vollbild
  G->>G: Bild läuft wieder, keine Meldung
```

**Netzausfall des Geräts:** Der Abruf bricht ab. Das Gerät stellt ihn mit denselben Abständen neu. Der Sender
ist im Server meist noch warm (Nachlauf 60 s); der Wiedereinstieg ist ein warmer Start.

**Wechsel WLAN zu Mobilfunk:** wie Netzausfall. Da nie etwas vorgeladen wird, ändert sich sonst nichts (F-5).

**Unruhiges Netz und schwankende Bandbreite** (Auftrag B 11): Unregelmässige Ankunft fängt der Vorrat des
Geräts auf; die Regelschleife des Abspieltempos füllt ihn wieder (`05` Abschnitt 5). Reicht die Bandbreite
dauerhaft nicht für die Bitrate des Senders, fällt der Zeiger des Zuschauers aus dem Ring, und der Server
beendet die Antwort; das Gerät stellt neu und sieht den Sender in Stücken. Der Server passt die Bitrate
nicht an: Das ist der in Kauf genommene Preis von LTV-001 und LTV-017. Die Diagnose zählt diese Brüche je
Gerät, damit die Ursache sichtbar ist.

## 3. Einzelne Fälle

| Fall | Verhalten |
|---|---|
| Paketverlust bei Multicast | Der Server zählt Sprünge im Paketzähler und in der RTP-Folge. Er repariert nichts und reicht weiter; die Decoder verbergen kurze Fehler. Die Diagnose zeigt die Rate je Sender. |
| Format ändert sich im laufenden Sender (neue Fassung der PMT) | Bruch: Der Server merkt die neue PMT für neue Abrufe, liest die Formate neu und beendet die Antworten. Die Geräte stellen neu und bereiten ihren Spieler mit dem neuen Format vor. |
| Zeitstempel springen oder laufen über (33 Bit) | Der Server rechnet Vollbildabstand und Startbild mit der PCR und behandelt den Überlauf. Ein Sprung löst im Server nie einen Neustart des Empfängers aus (Lehre aus dem alten Bau). Springt die PCR um mehr als 10 s, ohne dass die Quelle neu verbunden wurde, ist das ein Bruch. Die Leser in den Geräten rechnen den Überlauf selbst. |
| HLS-Kette: `EXT-X-DISCONTINUITY` | Bruch; PAT und PMT werden neu gemerkt. |
| HLS-Kette: Liste bleibt stehen | Nach drei Zieldauern ohne neues Segment gilt die Quelle als gestört. |
| HLS: Adresse mit abgelaufenem Token | Die Liste wird neu von der gespeicherten Einstiegsadresse geholt, nie von einer gemerkten Zwischenadresse. |
| Anbieter weist eine Verbindung ab, obwohl der Zähler einen Platz frei hat | Der Server wartet die Karenz des Zugangs und versucht es einmal neu. Nach drei Abweisungen in zehn Minuten senkt er das wirksame Limit um 1, nie unter 1, bis zur nächsten erfolgreichen Abfrage von `user_info`, und meldet es in der Diagnose. |
| Multicast: Beitritt ohne Daten | Nach 5 s `gestört`. Die Diagnose nennt die wahrscheinliche Ursache (Schnittstelle, Snooping, Rückwegprüfung). |
| Sender startet, liefert aber nie ein Vollbild | Nach der Startfrist (Vollbildabstand plus 5 s, unbekannt 15 s; Befund K-4 aus Stufe 0, `04` Abschnitt 4) `gestört`; der Eintrag bekommt in der Diagnose das Kennzeichen «kein Vollbild erkannt». |
| Vollbildabstand zu lang für den Ring | Der Sender hat kein Startbild: Jeder Einstieg wartet auf das nächste Vollbild. Diagnose und Assistent zeigen es (`04` Abschnitt 3.2). |
| Alle Plätze belegt | `409 live_source_full` mit den laufenden Sendern dieses Zugangs (LTV-008). Keine Wiederholung von selbst. |
| Eigener Wechsel bei vollem Zugang | Übergabe des Platzes, kein `409` (`04` Abschnitt 3.5). |
| «Schaust du noch?» | Zugang mit Limit, 4 h ohne Bedienung: Das Gerät fragt 60 s lang, dann beendet es den Strom (F-4). Frage und Ende sind Sache des Geräts; der Server schliesst nicht von sich aus und braucht dafür keine Operation. |
| Quelle wird gelöscht, während ihre Sender laufen | Der Server beendet zuerst die Empfänger; die Zuschauer sehen die Meldung wie bei einem Ausfall. |
| Server startet neu | Alle Ströme enden. Die Geräte stellen neu. |

## 4. Was der Zuschauer sieht

Nur vier Fehlermeldungen, alle ohne technische Wörter. Weitere Texte der Oberfläche sind Hinweise, keine
Fehler (`09`).

| Lage | Text (Entwurf) |
|---|---|
| Quelle anhaltend weg | «Sender im Moment nicht erreichbar.» |
| Alle Plätze belegt | «Alle Plätze dieses Anbieters sind belegt. Diese Sender laufen gerade:» |
| Format nicht spielbar | «Auf diesem Gerät nicht verfügbar.» |
| Server nicht erreichbar | die bestehende Meldung der App |

Dazu kommt die bestehende Meldung des Schauzeit-Limits (`11` S-25). Alles Weitere steht in der Diagnose der
Verwaltung.

## 5. Diagnose für die Verwaltung

Eine Seite, die sich selbst auffrischt (F-6).

| Bereich | Inhalt |
|---|---|
| Übersicht | empfangene Sender (davon warm), Zuschauer, RAM der Ringe, Obergrenzen |
| Je Zugang | belegte Plätze von Limit, wirksames Limit, Karenz, letzter Fehler des Anbieters, welche Geräte Plätze halten |
| Je empfangenem Sender | Zustand, aktive Quelle, Art des Empfangs, Bitrate, Vollbildabstand, Alter des letzten Vollbilds, Paketfehler je Minute, Zuschauer, Brüche je Zuschauer, Dauer seit Start |
| Je Sender, Verlauf | die letzten 20 Ereignisse (Start, Störung mit Ursache, Wechsel der Quelle, Ende), die letzten Zeitmarken t0 bis t4 und der Vorrat je Gerät |
| Multicast | Schnittstelle, beigetretene Gruppen, Empfangspuffer (gewünscht und erhalten), verworfene Pakete des Sockets, Pakete fremder Absender |
| Programm | je Quelle letzter Abruf, Zahl der Sendungen, Sender ohne Programm |

Die Ereignisse liegen in einem Ring im Arbeitsspeicher (je Sender 20, gesamt 2000) und gehen als
strukturierte Zeilen ins Log. Die Ursache ist ein fester Wert mit Zahl, nie ein Text der Quelle (`11` S-04).
Es gibt keine eigene Tabelle dafür.

Die Zeitmarken der Wechsel fasst der Server je Gerät zu Median und 95-Prozent-Wert der letzten 200 Wechsel
zusammen. Das ist dieselbe Zahl, an der die Ziele gemessen werden (`14`).

## 6. Ressourcen

| Regel | Wert ab Werk |
|---|---|
| Ring je Sender | zwei Vollbildabstände, 3 s bis 16 MB (F-9), in Ausnahmen bis 48 MB |
| Ringe und HLS-Segmente zusammen | höchstens 512 MB |
| Warme Sender | höchstens 12, gerecht unter den Zuschauern geteilt |
| Empfangene Sender insgesamt | höchstens 32 |
| Neue Verbindungen je Zugang | höchstens 2 je Sekunde |
| Nachlauf ohne Zuschauer | 60 s |
| HLS-Segmente im Speicher | drei Zieldauern je Sender, höchstens 64 MiB |
| Entwürfe des Assistenten | drei, je 30 min |
| Ereignisse der Diagnose | 2000 |

**Freigabe:** Ein Empfänger endet, wenn kein Zuschauer, kein Warmwunsch und kein Nachlauf mehr besteht. Mit
ihm gehen Ring, Socket und Platz. Ohne Zuschauer läuft nach spätestens 60 Sekunden nichts mehr: kein Verkehr,
keine CPU, kein belegter Platz. Es gibt keine Hintergrundprozesse ausser dem Abruf von Listen (täglich,
Job `live.sources.refresh`) und Programmdaten (zweimal täglich) über die bestehende Job-Warteschlange.

**Energie** (Auftrag B 14): Der Server dekodiert und kodiert nie; seine Arbeit ist Kopieren. Ohne Zuschauer
ist Live-TV nach 60 Sekunden ganz still. Was dauernd Strom kostet, ist nur das Warmhalten, und das läuft nur,
solange jemand schaut. Gemessen wird die CPU-Last in Stufe 1 (`14`); eine Messung der Leistung in Watt ist
nicht vorgesehen. Auf schwacher Hardware begrenzen die Obergrenzen für warme und empfangene Sender die Last.

**Wirkung der Wege auf den Server**

| Weg | CPU | RAM | Netz | Platte |
|---|---|---|---|---|
| Direkt | 0 | 0 | 0 | 0 |
| Durchreichen, ein Zuschauer | sehr klein | ein Ring | einmal herein, einmal hinaus | 0 |
| Durchreichen, n Zuschauer | sehr klein | ein Ring | einmal herein, n-mal hinaus | 0 |
| Warm | sehr klein | ein Ring | einmal herein | 0 |
| HLS durchreichen | sehr klein | drei Zieldauern | einmal herein, n-mal hinaus | 0 |
| Umwandlung (nicht in der ersten Fassung) | hoch | hoch | wie Durchreichen | 0 |

Messwerte dazu liefert Stufe 1 nach `docs/perf/live-tv.md`.
