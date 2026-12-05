# 12 Fehlerbehandlung, Diagnose und Ressourcen

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: F-3, F-4, F-6, F-9, LTV-008, LTV-012; `04-architektur.md`.

## 1. Drei Arten von Störung

| Art | Merkmal | Antwort |
|---|---|---|
| Kurz | Daten bleiben bis 3 s aus; einzelne Paketverluste | Niemand merkt mehr als ein stehendes Bild. Der Server verbindet neu. |
| Anhaltend | Quelle über 3 s weg oder antwortet mit Fehler | Ersatzquelle, falls vorhanden. Nach 10 s Meldung am Gerät, Versuch läuft weiter. |
| Unverträglich | Format, das das Gerät nicht dekodiert; Quelle, die kein MPEG-TS und kein HLS liefert | Sender ist auf diesem Gerät als nicht verfügbar markiert oder im Assistenten abgewiesen. Kein Versuch beim Schauen. |

## 2. Ablauf bei einer Störung

| Zeit seit dem letzten Paket | Server | Gerät |
|---|---|---|
| 0 bis 2 s | wartet | spielt aus seinem Puffer, dann steht das Bild |
| 2 s | Sender `gestört`; verbindet neu (sofort, dann 1, 2, 5 s, danach alle 5 s) | zeigt nach 2 s ein kleines Ladezeichen, keinen Text |
| 3 s | wechselt auf die nächste Quelle des Senders, falls vorhanden; behält die Verbindungen der Zuschauer | |
| Daten wieder da | sendet PAT, PMT und ab einem Vollbild; erstes Paket mit `discontinuity_indicator` | setzt die Uhr neu, zeigt das Bild; keine Meldung |
| 10 s | versucht weiter | Meldung «Sender im Moment nicht erreichbar», mit «Anderen Sender wählen»; die Senderliste bleibt bedienbar |
| 15 s ohne ein Byte auf der Verbindung | | der Wächter im Gerät bricht den Abruf ab und stellt ihn neu; der Spieler hängt nie |
| 5 min | Empfänger endet, wenn kein Zuschauer mehr wartet | bleibt bei der Meldung; ein Tastendruck stellt neu |

Der Server hält die Verbindung der Zuschauer während einer Störung offen und sendet alle 2 Sekunden ein
leeres TS-Paket (PID `0x1FFF`). Daran erkennt das Gerät «Server lebt, Quelle fehlt» und unterscheidet es vom
eigenen Netzausfall.

**Netzausfall des Geräts:** Der Abruf bricht ab. Das Gerät stellt ihn mit denselben Abständen neu. Der Sender
ist im Server meist noch warm (Nachlauf 60 s); der Wiedereinstieg ist ein warmer Start.

**Wechsel WLAN zu Mobilfunk:** wie Netzausfall. Da nie etwas vorgeladen wird, ändert sich sonst nichts (F-5).

## 3. Einzelne Fälle

| Fall | Verhalten |
|---|---|
| Paketverlust bei Multicast | Der Server zählt Sprünge im Paketzähler und in der RTP-Folge. Er repariert nichts und reicht weiter; die Decoder verbergen kurze Fehler. Die Diagnose zeigt die Rate je Sender. |
| Format ändert sich im laufenden Sender (neue PMT) | Der Server erkennt die neue PMT-Fassung, merkt sie für neue Zuschauer und liest die Formate neu. Die Spieler bekommen die neue PMT im Strom und stellen sich um. |
| Zeitstempel springen oder laufen über (33 Bit) | Der Server rechnet nicht mit Zeitstempeln; er sucht nur Vollbilder. Uhrensprünge sind Sache der Spieler. Ein Sprung löst im Server nie einen Neustart aus (Lehre aus dem alten Bau). |
| HLS-Kette: `EXT-X-DISCONTINUITY` | Das erste Paket danach bekommt `discontinuity_indicator`; PAT und PMT werden neu gemerkt. |
| HLS-Kette: Liste bleibt stehen | Nach drei Zieldauern ohne neues Segment gilt die Quelle als gestört. |
| HLS: Adresse mit abgelaufenem Token | Die Liste wird neu von der gespeicherten Einstiegsadresse geholt, nie von einer gemerkten Zwischenadresse. |
| Xtream antwortet mit Fehler bei vollem Limit | Der Platzzähler hätte es verhindern sollen. Der Server senkt das wirksame Limit dieses Zugangs um 1 bis zur nächsten erfolgreichen Abfrage von `user_info` und meldet es in der Diagnose. |
| Multicast: Beitritt ohne Daten | Nach 5 s `gestört`. Die Diagnose nennt die wahrscheinliche Ursache (Schnittstelle, Snooping, Rückwegprüfung). |
| Sender startet, liefert aber nie ein Vollbild | Nach 5 s `gestört`; der Eintrag bekommt in der Diagnose das Kennzeichen «kein Vollbild erkannt». |
| Alle Plätze belegt | `409 live_source_full` mit den laufenden Sendern (LTV-008). Keine Wiederholung von selbst. |
| «Schaust du noch?» | Quelle mit Limit, 4 h ohne Bedienung: Das Gerät fragt 60 s lang, dann beendet es den Strom (F-4). Die Frage stellt das Gerät; der Server schliesst nach 4 h 5 min selbst, falls das Gerät nicht geantwortet hat. |
| Server startet neu | Alle Ströme enden. Die Geräte stellen neu; die Senderliste kommt aus ihrem Zwischenspeicher. |

## 4. Was der Zuschauer sieht

Nur vier Meldungen, alle ohne technische Wörter:

| Lage | Text (Entwurf) |
|---|---|
| Quelle anhaltend weg | «Sender im Moment nicht erreichbar.» |
| Alle Plätze belegt | «Alle Plätze dieses Anbieters sind belegt. Diese Sender laufen gerade:» |
| Format nicht spielbar | «Auf diesem Gerät nicht verfügbar.» |
| Server nicht erreichbar | die bestehende Meldung der App |

Alles Weitere steht in der Diagnose der Verwaltung.

## 5. Diagnose für die Verwaltung

Eine Seite, die sich selbst auffrischt (F-6).

| Bereich | Inhalt |
|---|---|
| Übersicht | empfangene Sender (davon warm), Zuschauer, RAM der Ringe, Obergrenzen |
| Je Zugang | belegte Plätze von Limit, wirksames Limit, letzter Fehler des Anbieters |
| Je empfangenem Sender | Zustand, aktive Quelle, Art des Empfangs, Bitrate, Vollbildabstand, Alter des letzten Vollbilds, Paketfehler je Minute, Zuschauer, Dauer seit Start |
| Je Sender, Verlauf | die letzten 20 Ereignisse (Start, Störung mit Ursache, Wechsel der Quelle, Ende), die letzten Zeitmarken t0 bis t4 je Gerät |
| Multicast | Schnittstelle, beigetretene Gruppen, Empfangspuffer (gewünscht und erhalten), verworfene Pakete des Sockets |
| Programm | je Quelle letzter Abruf, Zahl der Sendungen, Sender ohne Programm |

Die Ereignisse liegen in einem Ring im Arbeitsspeicher (je Sender 20, gesamt 2000) und gehen als
strukturierte Zeilen ins Log. Es gibt keine eigene Tabelle dafür.

Die Zeitmarken der Wechsel fasst der Server je Gerät zu Median und 95-Prozent-Wert der letzten 200 Wechsel
zusammen. Das ist dieselbe Zahl, an der die Ziele gemessen werden (`14`).

## 6. Ressourcen

| Regel | Wert ab Werk |
|---|---|
| Ring je Sender | zwei Vollbildabstände, 3 s bis 16 MB (F-9) |
| Warme Sender | höchstens 12 |
| Empfangene Sender insgesamt | höchstens 32 |
| Nachlauf ohne Zuschauer | 60 s |
| HLS-Segmente im Speicher | drei Zieldauern je Sender |
| Entwürfe des Assistenten | drei, je 30 min |
| Ereignisse der Diagnose | 2000 |

**Freigabe:** Ein Empfänger endet, wenn kein Zuschauer, kein Warmwunsch und kein Nachlauf mehr besteht. Mit
ihm gehen Ring, Socket und Platz. Ohne Zuschauer läuft nach spätestens 60 Sekunden nichts mehr: kein Verkehr,
keine CPU, kein belegter Platz. Es gibt keine Hintergrundprozesse ausser dem Abruf von Listen (täglich) und
Programmdaten (zweimal täglich) über die bestehende Job-Warteschlange.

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
