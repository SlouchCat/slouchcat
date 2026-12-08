# 05 Senderwechsel

**Stand:** 5. Dezember 2026, Fassung 2. Grundlage: LTV-001, LTV-004, LTV-005, F-9, F-10. Alle Zeiten sind
Schätzungen, bis Stufe 0 sie misst. Fassung 2 arbeitet die Prüfungen ein (`anhang/pruefung-4-umsetzung.md`,
R-01, R-03, R-08).

**Fassung 3** vom 8. Dezember 2026: arbeitet die Befunde aus Stufe 0 ein (`docs/perf/live-tv-stufe-0.md`
Abschnitt 8; LTV-024), hier K-2 (`503` nach dem Kopf), K-4 (Startfrist), K-8 und K-26 (grosser Vorrat, Obergrenze) und K-22 (kalter
Tonstart). Stufe 0 ist geschlossen; was sie nicht gemessen hat, misst die Abnahme von Stufe 1 (`14`
Abschnitt 6). Wo hier «Stufe 0 misst» steht, gilt das.

## 1. Woher die Zeit kommt und wer sie kürzt

| Anteil | Kalt, ohne Massnahme | Massnahme | Danach |
|---|---|---|---|
| Verbindung zur Quelle, Beitritt | 50 bis 500 ms | Sender ist warm | 0 |
| Warten auf PAT und PMT | bis 500 ms | Server sendet sie zuerst | 0 |
| Warten auf das nächste Vollbild | 0,5 bis 10 s | Start am Vollbild aus dem Ring | 0 |
| Verbindung Gerät zu Server | 1 bis 100 ms | bestehende Verbindung (HTTP/2) oder neue im Heimnetz | unter 5 ms |
| Schub übertragen (ein Vollbildabstand) | entfällt | Heimnetz: 1 bis 2 MB | 10 bis 50 ms |
| Format erkennen im Gerät | bis 5 s bei FFmpeg | kein FFmpeg; PAT und PMT stehen vorn | unter 10 ms |
| Decoder starten | 50 bis 300 ms | Decoder behalten, wenn das Format gleich ist | 0 bis 300 ms |
| Startpuffer des Spielers | 1000 ms Vorgabe in Media3 | klein einstellen; der Schub füllt ihn sofort | unter 100 ms |

Übrig bleiben bei einem warmen Sender: Anfrage, Schub, Decoder, erstes Bild. Ziel 0,3 Sekunden.

## 2. Warmhalten

### 2.1 Welche Sender warm sind

Je Zuschauer höchstens fünf Warmwünsche gleichzeitig (die Zeilen der Tabelle), das sind höchstens sechs
Sender. Die letzte Zeile gilt nur, solange der Zuschauer noch keinen Strom hat; sobald er schaut, treten die
ersten vier an ihre Stelle.

| Wunsch | Auslöser |
|---|---|
| Sender davor und danach | Start eines Stroms; berechnet der Server aus der Liste, in der der Zuschauer schaltet |
| Ein Sender weiter in Schaltrichtung | Das Gerät nennt beim Abruf die Richtung des letzten Wechsels |
| Zuletzt gesehener Sender | jeder Wechsel |
| Sender unter dem Fokus | Fokus steht 200 ms in Senderliste, Schnellliste oder Raster |
| Zuletzt geschauter Sender | Öffnen von Live-TV |

Die Liste, in der geschaltet wird, ist die Ansicht des Zuschauers: alle Sender, eine Gruppe oder die
Favoriten. Das Gerät nennt sie beim Abruf (`list=`); der Server nimmt nur Gruppen an, die das Profil sehen
darf. Sender, die das Gerät nicht spielen kann, zählen nicht als Nachbarn (LTV-017).

### 2.2 Regeln

Die Zahlen dieses Abschnitts sind Festlegungen des Koordinators. Am echten Anbieter prüft sie nach LTV-024
die Abnahme von Stufe 1, die Rate und die Karenz nur mit Marcos Wort (A-19, AK-1-33).

- Ein Warmwunsch ist ein Wunsch, kein Anspruch. Der `hub` erfüllt ihn, wenn die Obergrenzen es zulassen.
- **Zuschauer gehen vor.** Braucht ein Zuschauer einen Platz oder ist eine Obergrenze erreicht, weicht ein
  warmer Empfänger: der älteste Wunsch des Zuschauers, der die meisten warmen Sender hat. So verdrängen sich
  mehrere Zuschauer nicht dauernd gegenseitig.
- **Multicast:** Wünsche wirken sofort. Ein Beitritt kostet keinen Anbieter etwas.
- **HTTP-Quellen:** Ein Wunsch wirkt erst, wenn der Zuschauer 500 ms auf dem Sender oder dem Fokus bleibt.
  Je Zugang öffnet der Server höchstens zwei neue Verbindungen je Sekunde; weitere Wünsche warten, der
  neueste zuerst, überholte entfallen. Grund: Ein Verbindungssturm beim Durchschalten kann beim Anbieter eine
  Sperre auslösen.
- **Zugänge mit Limit:** warm nur auf freien Plätzen; ein Zuschauer verdrängt einen warmen Sender sofort
  (LTV-005). Folge, offen gesagt: Bei Limit 1 ist nie ein Sender warm, und jeder Wechsel ist kalt. Bei
  Limit 2 und einem Zuschauer ist ein Sender warm.
- Quellen mit ausgeschaltetem Schalter «Warmhalten»: keine warmen Empfänger.
- **Nachlauf:** Ein Sender ohne Zuschauer und ohne Wunsch empfängt 60 Sekunden weiter. Wer zurückschaltet,
  trifft ihn warm.
- Wünsche eines Zuschauers verfallen 60 Sekunden nach dem Ende seines Stroms.

**Last im Heimnetz:** Zwölf warme Multicast-Sender sind 100 bis 180 Mbit/s. Ohne IGMP-Snooping verteilt der
Switch sie im ganzen Heimnetz, auch ins WLAN. Der Assistent warnt, wenn die Karte für Multicast zugleich die
Karte des Heimnetzes ist, und nennt die Obergrenze warmer Sender als Stellschraube.

### 2.3 Wie das Gerät Wünsche meldet

- Nachbarn, Richtung und letzter Sender ergeben sich aus dem Abruf des Stroms selbst
  (`?list=favorites&dir=up`). Kein eigener Aufruf.
- Fokus und Öffnen: `POST /api/v1/live/warm` mit der Kennung des Senders. Antwort 204, ohne Inhalt; 404 für
  einen Sender, den das Profil nicht sehen darf. Das Gerät wartet nicht auf die Antwort.

## 3. Ablauf eines Wechsels

```mermaid
sequenceDiagram
  participant Z as Zuschauer
  participant G as Gerät
  participant S as Server
  participant Q as Quelle
  Note over S,Q: Sender 5 ist warm: Ring gefüllt
  Z->>G: Taste «Sender hoch» (4 nach 5)
  G->>G: Senderleiste für 5 zeigen, altes Bild abdunkeln
  G->>S: GET /live/channels/5/stream.ts?list=all&dir=up
  G-->>S: Strom von Sender 4 abbrechen
  S->>G: PAT, PMT, Schub ab Startbild
  G->>G: erstes Bild dekodieren und zeigen
  S->>G: laufende Pakete
  S->>Q: Sender 6 und 7 warm anfordern (Multicast sofort, HTTP nach 500 ms)
  G->>G: Abspieltempo regelt den Vorrat auf den Zielvorrat
  Note over S: Sender 4 bleibt warm (zuletzt gesehen), Sender 3 läuft 60 s nach
```

**Reihenfolge im Gerät**

1. Die Senderleiste erscheint mit dem Tastendruck, aus den Daten der Senderliste im Gerät. Sie wartet auf
   nichts.
2. Das alte Bild bleibt abgedunkelt stehen (F-10). Der Ton des alten Senders endet sofort.
3. Der neue Abruf geht hinaus, bevor der alte abgebrochen wird. Hält der alte Strom den letzten Platz eines
   Zugangs, übergibt der Server den Platz selbst (`04` Abschnitt 3.5).
4. Der Spieler bleibt bestehen. Er bekommt eine neue Quelle; Oberfläche und, bei gleichem Format, Decoder
   bleiben. Wie das je Plattform geschieht, steht in `06`; Stufe 0 misst die Varianten.
5. Das erste dekodierte Bild wird sofort gezeigt. Der Ton setzt ein, sobald er zum Bild passt. Beim kalten
   Start mit WASM-Ton im Browser wartet der Ton mit dem Bild (`06` Abschnitt 3.1, Befund K-22 aus Stufe 0).

**Schnelles Durchschalten.** Jeder Tastendruck löst sofort Schritt 1 bis 3 aus. Ein Abruf, dessen Bild noch
nicht da ist, wird abgebrochen. Es gibt keine Wartezeit vor dem Abruf: Ein Abruf eines warmen Senders kostet
den Server fast nichts. Hält eine Gerätesitzung mehr als zwei Abrufe zugleich, schliesst der Server den
ältesten.

**Ausnahme zu LTV-004** (B-9, von Marco bestätigt mit LTV-023): Für **kalte Sender eines Zugangs
mit Limit** wartet das Gerät 300 ms, ob ein weiterer Tastendruck folgt. Sonst würde beim Durchschalten für
jeden Sender eine Verbindung zum Anbieter auf- und abgebaut.

**Zifferneingabe.** Die Ziffern erscheinen sofort. Nach 1,2 Sekunden ohne weitere Ziffer oder mit OK wird
geschaltet. Schon während der Eingabe meldet das Gerät den wahrscheinlichsten Sender als Warmwunsch.

## 4. Kalter Start

Ist ein Sender nicht warm, läuft derselbe Abruf. Der Server antwortet sofort mit dem Kopf der Antwort und
sendet Daten, sobald das erste Vollbild im Ring steht.

```mermaid
sequenceDiagram
  participant G as Gerät
  participant S as Server
  participant Q as Quelle
  G->>S: GET /live/channels/9/stream.ts
  S->>G: Kopf der Antwort (200), noch keine Daten
  S->>Q: Platz nehmen, verbinden oder Gruppe beitreten
  Q->>S: Pakete mit PAT, PMT und erstem Vollbild
  S->>G: PAT, PMT, Strom ab dem ersten Vollbild
  G->>G: erstes Bild, Vorrat wächst über das Abspieltempo
```

| Quelle | Was dazukommt |
|---|---|
| Multicast | Beitritt, dann Warten auf das nächste Vollbild: im Mittel ein halber Vollbildabstand |
| Xtream, HTTP-TS | Verbindung zum Anbieter; viele Anbieter beginnen mit einem Vollbild. Bei Übergabe des Platzes kommt das Schliessen der alten Verbindung dazu, bei einer Abweisung die Karenz |
| HLS-Kette | Liste und zwei Segmente holen; Segmente beginnen in der Regel mit einem Vollbild |

Der Server kann diese Zeit nicht kürzen; er vermeidet sie durch Warmhalten. Das Ziel für kalte Sender ist
deshalb relativ: höchstens 0,3 Sekunden langsamer als VLC am selben Sender (LTV-019). Für Zugänge mit Limit
heisst es «VLC plus gemessene Karenz», weil VLC keine zweite Verbindung neben einer alten öffnen muss.

Kommt innerhalb der Startfrist kein Vollbild, gilt der Sender als `gestört` (`04` Abschnitt 4). Die
Startfrist ist der Vollbildabstand des Senders plus 5 s, bei unbekanntem Abstand 15 s (Festlegung des
Koordinators, Fassung 3, Befund K-4 aus Stufe 0).

Weil der Kopf der Antwort mit `200` sofort geht, kann ein wartender Abruf kein `503` mehr bekommen. Endet der
Empfänger nach 5 Minuten Störung, beendet der Server den Abruf ohne Daten; der nächste Abruf des Geräts
bekommt sofort `503 live_source_down` (Befund K-2 aus Stufe 0, `12` Abschnitt 2).

## 5. Vorrat, Abstand zu Live und Abspieltempo

Ein Zuschauer, der am Startbild beginnt, liegt um das Alter dieses Bildes hinter dem Sender: zwischen
0,5 Sekunden und einem Vollbildabstand plus 0,5 Sekunden. Dieser Abstand ist zugleich sein **Vorrat**: Der
Server liefert nach dem Schub im Takt der Quelle, also kommt nichts dazu. Ohne Regelung wäre der Vorrat je
Wechsel zufällig, und die Uhren von Sender und Gerät liefen auseinander (bis 0,36 s je Stunde bei
100 ppm): Der Vorrat liefe leer, oder der Abstand wüchse ohne Grenze.

Deshalb regelt jedes Gerät (R-01, Festlegung des Koordinators):

- Es hat einen **Zielvorrat**. Kandidat 1,0 s. Stufe 0 hat 0,5, 1,0 und 1,5 s am Aufbau gemessen: Über
  30 Minuten hielten alle drei an beiden Emulatoren und in Chromium mit WASM-Ton, ohne Unterbrechung
  (Bericht, A-03). Je Gerät und Quellenart misst ihn die Abnahme von Stufe 1; dort bestätigt Marco den Wert
  (Lesart des Koordinators aus LTV-024).
- Eine Regelschleife misst den Füllstand und stellt das Abspieltempo zwischen 0,98 und 1,02. Ist der Vorrat
  kleiner als das Ziel, spielt das Gerät etwas langsamer, bis er aufgefüllt ist; ist er grösser, etwas
  schneller, und der Abstand zu Live schrumpft. Im Gleichgewicht folgt das Tempo der Uhr des Senders.
- Das erste Bild wartet nicht auf den Zielvorrat. Das Ziel von 0,3 Sekunden bleibt.
- **Grosser Vorrat nach dem Wechsel** (Festlegung des Koordinators, Fassung 3, Befund K-8 aus Stufe 0; bei der
  Abnahme von Stufe 1 an echten Geräten zu messen): Unterhalb der Obergrenze springt das Gerät nicht; es
  regelt mit Tempo bis 1,02. In Kauf genommen: Nach dem Wechsel auf einen Sender mit langem Vollbildabstand
  liegt der Zuschauer einige Minuten weiter hinter Live, bei 8 s Vollbildabstand rund 6 Minuten bis zum
  Zielvorrat. Grund: Jeder Sprung landet wieder auf einem Vollbild; bei langem Vollbildabstand bringt weder
  ein neuer Abruf noch ein Sprung im Band den Vorrat näher ans Ziel.
- **Obergrenze** (Festlegung des Koordinators, Fassung 3, Befund K-26 aus Stufe 0; bei der Abnahme von
  Stufe 1 an echten Geräten zu messen): Im Live-Betrieb gilt für den Vorrat (Band plus Puffer des Spielers)
  die Obergrenze Zielvorrat plus 15 s. Darüber stellt das Gerät einen neuen Abruf am Kopf, zählt das als
  Unterbrechung und meldet es. Die Grenze gilt nicht bei Pause und Zeitversatz (Stufe 3). 15 s liegt über
  dem grössten erwarteten Startvorrat (Vollbildabstand bis 10 s nach Abschnitt 1, plus 0,5 s; am Aufbau
  gemessen bis 8 s), damit ein neuer Abruf nicht sofort wieder über
  der Grenze liegt. Grund: Ohne Grenze wuchsen am überlasteten Handy-Emulator, bei dauernd 1,02, das Band in
  30 Minuten auf 145 s und der Speicher der App von 68 auf 207 MB (verworfener Versuch im Bericht).

Zwei Zuschauer desselben Senders liegen nach wenigen Sekunden beide beim Zielvorrat und damit fast
gleichauf. Wer «Live» drückt, löst einen neuen Abruf aus und bekommt das dann neueste Startbild.

## 6. Schutz der laufenden Wiedergabe

Der Senderwechsel darf das laufende Bild nicht stören (Auftrag B 5).

- Warmhalten geschieht nur im Server. Im Gerät läuft nie ein zweiter Decoder und, ausser im Augenblick des
  Wechsels, nie ein zweiter Strom.
- Ein warmer Empfänger teilt nichts mit einem laufenden ausser Netz und Speicher; die Obergrenzen in `04`
  Abschnitt 9 begrenzen beides.
- Der Empfangspuffer je Multicast-Socket ist fest; ein weiterer Beitritt nimmt einem laufenden Sender nichts.
- Der Platzzähler lässt einen warmen Empfänger nie einen Platz halten, den ein Zuschauer braucht.

## 7. Messpunkte

Jede Messung der Umschaltzeit nutzt dieselben Zeitmarken. Das Gerät sendet sie nach dem ersten Bild an den
Server (`POST /api/v1/live/timing`, nur Zahlen und Kennungen, ohne auf die Antwort zu warten); die Diagnose
zeigt sie je Sender.

| Marke | Bedeutung |
|---|---|
| t0 | Tastendruck |
| t1 | Abruf abgeschickt |
| t2 | erstes Byte empfangen |
| t3 | erstes Bild gezeigt |
| t4 | erster Ton hörbar |
| Vorrat | Füllstand beim ersten Bild und nach 10 s |

Der Server legt dazu, was nur er weiss: ob der Sender beim Abruf warm war, die Zeit vom Abruf bis zum ersten
gesendeten Byte, Grösse und Dauer des Schubs. Ob ein Sender warm war, steht nicht im Kopf der Antwort; sonst
könnte ein Profil ablesen, was andere schauen (`11` S-26).
