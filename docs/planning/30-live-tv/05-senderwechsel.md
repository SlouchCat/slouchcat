# 05 Senderwechsel

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: LTV-001, LTV-004, LTV-005, F-9, F-10. Alle Zeiten sind
Schätzungen, bis Stufe 0 sie misst.

## 1. Woher die Zeit kommt und wer sie kürzt

| Anteil | Kalt, ohne Massnahme | Massnahme | Danach |
|---|---|---|---|
| Verbindung zur Quelle, Beitritt | 50 bis 500 ms | Sender ist warm | 0 |
| Warten auf PAT und PMT | bis 500 ms | Server sendet sie zuerst | 0 |
| Warten auf das nächste Vollbild | 0,5 bis 10 s | Start am Vollbild aus dem Ring | 0 |
| Verbindung Gerät zu Server | 1 bis 100 ms | HTTP/2 oder Reserveverbindung | unter 5 ms |
| Schub übertragen (ein Vollbildabstand) | entfällt | Heimnetz: 1 bis 2 MB | 10 bis 50 ms |
| Format erkennen im Gerät | bis 5 s bei FFmpeg | kein FFmpeg; PAT und PMT stehen vorn | unter 10 ms |
| Decoder starten | 50 bis 300 ms | Decoder behalten, wenn das Format gleich ist | 0 bis 300 ms |
| Startpuffer des Spielers | 1000 ms Vorgabe in Media3 | klein einstellen; der Schub füllt ihn sofort | unter 100 ms |

Übrig bleiben bei einem warmen Sender: Anfrage, Schub, Decoder, erstes Bild. Ziel 0,3 Sekunden.

## 2. Warmhalten

### 2.1 Welche Sender warm sind

Je Zuschauer höchstens fünf Warmwünsche gleichzeitig. Die letzte Zeile gilt nur, solange der Zuschauer noch
keinen Strom hat; sobald er schaut, treten die ersten vier an ihre Stelle.

| Wunsch | Auslöser |
|---|---|
| Sender davor und danach | Start eines Stroms; berechnet der Server aus der Liste, in der der Zuschauer schaltet |
| Ein Sender weiter in Schaltrichtung | Das Gerät nennt beim Abruf die Richtung des letzten Wechsels |
| Zuletzt gesehener Sender | jeder Wechsel |
| Sender unter dem Fokus | Fokus steht 200 ms in Senderliste, Schnellliste oder Raster |
| Zuletzt geschauter Sender | Öffnen von Live-TV |

Die Liste, in der geschaltet wird, ist die Ansicht des Zuschauers: alle Sender, eine Gruppe oder die
Favoriten. Das Gerät nennt sie beim Abruf (`list=`). Sender, die das Gerät nicht spielen kann, zählen nicht
als Nachbarn (LTV-017).

### 2.2 Regeln

- Ein Warmwunsch ist ein Wunsch, kein Anspruch. Der `hub` erfüllt ihn, wenn die Obergrenzen es zulassen.
- **Zuschauer gehen vor.** Braucht ein Zuschauer einen Platz oder ist eine Obergrenze erreicht, endet der
  warme Empfänger, dessen Wunsch am ältesten ist.
- Quellen mit Limit: warm nur auf freien Plätzen. Ein Platz bleibt immer für Zuschauer frei, wenn das Limit
  grösser als 1 ist. Bei Limit 1 wird nichts warmgehalten.
- Quellen mit ausgeschaltetem Schalter «Warmhalten»: keine warmen Empfänger.
- **Nachlauf:** Ein Sender ohne Zuschauer und ohne Wunsch empfängt 60 Sekunden weiter. Wer zurückschaltet,
  trifft ihn warm.
- Wünsche eines Zuschauers verfallen 60 Sekunden nach dem Ende seines Stroms.

### 2.3 Wie das Gerät Wünsche meldet

- Nachbarn, Richtung und letzter Sender ergeben sich aus dem Abruf des Stroms selbst
  (`?list=favorites&dir=up`). Kein eigener Aufruf.
- Fokus und Öffnen: `POST /api/v1/live/warm` mit der Kennung des Senders. Antwort 204, ohne Inhalt. Das
  Gerät wartet nicht auf die Antwort.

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
  S->>Q: Sender 6 und 7 warm anfordern
  G->>G: erstes Bild dekodieren und zeigen
  S->>G: laufende Pakete
  Note over S: Sender 4 bleibt warm (zuletzt gesehen), Sender 3 läuft 60 s nach
```

**Reihenfolge im Gerät**

1. Die Senderleiste erscheint mit dem Tastendruck, aus den Daten der Senderliste im Gerät. Sie wartet auf
   nichts.
2. Das alte Bild bleibt abgedunkelt stehen (F-10). Der Ton des alten Senders endet sofort.
3. Der neue Abruf geht hinaus, bevor der alte abgebrochen wird. Über HTTP/2 ist das ein neuer Strom auf der
   bestehenden Verbindung. Ohne HTTP/2 nimmt das Gerät seine Reserveverbindung und öffnet im Hintergrund
   eine neue Reserve.
4. Der Spieler bleibt bestehen. Er bekommt eine neue Quelle; Oberfläche und, bei gleichem Format, Decoder
   bleiben.
5. Das erste dekodierte Bild wird sofort gezeigt. Der Ton setzt ein, sobald er zum Bild passt.

**Schnelles Durchschalten.** Jeder Tastendruck löst sofort Schritt 1 bis 3 aus. Ein Abruf, dessen Bild noch
nicht da ist, wird abgebrochen. Es gibt keine Wartezeit vor dem Abruf: Ein Abruf eines warmen Senders kostet
den Server fast nichts. Ausnahme: Für **kalte Sender einer Quelle mit Limit** wartet das Gerät 300 ms, ob
ein weiterer Tastendruck folgt, damit beim Durchschalten nicht für jeden Sender eine Verbindung zum Anbieter
auf- und abgebaut wird.

**Zifferneingabe.** Die Ziffern erscheinen sofort. Nach 1,2 Sekunden ohne weitere Ziffer oder mit OK wird
geschaltet. Schon während der Eingabe meldet das Gerät den wahrscheinlichsten Sender als Warmwunsch.

## 4. Kalter Start

Ist ein Sender nicht warm, läuft derselbe Abruf. Der Server antwortet sofort mit dem Kopf der Antwort und
sendet Daten, sobald das erste Vollbild im Ring steht.

| Quelle | Was dazukommt |
|---|---|
| Multicast | Beitritt, dann Warten auf das nächste Vollbild: im Mittel ein halber Vollbildabstand |
| Xtream, HTTP-TS | Verbindung zum Anbieter; viele Anbieter beginnen mit einem Vollbild |
| HLS-Kette | Liste und neuestes Segment holen; Segmente beginnen in der Regel mit einem Vollbild |

Der Server kann diese Zeit nicht kürzen; er vermeidet sie durch Warmhalten. Das Ziel für kalte Sender ist
deshalb relativ: höchstens 0,3 Sekunden langsamer als VLC am selben Sender (LTV-019).

Kommt nach 5 Sekunden kein Vollbild, gilt der Sender als `gestört` (`04` Abschnitt 4).

## 5. Abstand zu Live

Ein Zuschauer, der am Startbild beginnt, liegt um das Alter dieses Bildes hinter dem Sender: zwischen 0,5
Sekunden und einem Vollbildabstand plus 0,5 Sekunden. Der Abstand bleibt bestehen, solange er schaut. Das
ist der Preis des sofortigen Bildes (LTV-001). Zwei Zuschauer desselben Senders können deshalb um bis zu einen
Vollbildabstand versetzt sein.

Aufholen durch schnelleres Abspielen ist nicht vorgesehen. Wer «Live» drückt, löst einen neuen Abruf aus und
bekommt das dann neueste Startbild.

## 6. Schutz der laufenden Wiedergabe

Der Senderwechsel darf das laufende Bild nicht stören (Auftrag B 5).

- Warmhalten geschieht nur im Server. Im Gerät läuft nie ein zweiter Decoder und nie ein zweiter Strom.
- Ein warmer Empfänger teilt nichts mit einem laufenden ausser Netz und Speicher; die Obergrenzen in `04`
  Abschnitt 9 begrenzen beides.
- Der Empfangspuffer je Multicast-Socket ist fest; ein weiterer Beitritt nimmt einem laufenden Sender nichts.
- Der Platzzähler lässt einen warmen Empfänger nie einen Platz halten, den ein Zuschauer braucht.

## 7. Messpunkte

Jede Messung der Umschaltzeit nutzt dieselben Zeitmarken. Das Gerät sendet sie nach dem ersten Bild an den
Server (`POST /api/v1/live/timing`, ohne auf die Antwort zu warten); die Diagnose zeigt sie je Sender.

| Marke | Bedeutung |
|---|---|
| t0 | Tastendruck |
| t1 | Abruf abgeschickt |
| t2 | erstes Byte empfangen |
| t3 | erstes Bild gezeigt |
| t4 | erster Ton hörbar |
| warm | war der Sender beim Abruf im Zustand `empfängt` (meldet der Server im Kopf der Antwort) |

Der Server misst dazu: Zeit vom Abruf bis zum ersten gesendeten Byte, Grösse und Dauer des Schubs.
