# ADR 0058: Live-TV durch Durchreichen von MPEG-TS

- Status: **vorgeschlagen** (5. Dezember 2026, mit der Freigabe von Konzept 30), **angenommen mit
  Stufe 1**. Bis dahin wird kein Produktcode gebaut; Stufe 0 misst nur, auf Wegwerf-Zweigen. Nachtrag vom
  8. Dezember 2026: Stufe 0 ist ohne erfüllte Abnahme geschlossen (LTV-024); Stufe 1 beginnt.
- Quelle: Konzept `docs/planning/30-live-tv/` (Fassung 2), **Frage 39** in
  `docs/planning/04-entscheidungen.md`; Marcos Entscheide LTV-001 bis LTV-024 und die bestätigten
  Festlegungen F-1 bis F-13 (LTV-022) und B-1 bis B-23 (LTV-023) in `02-entscheide.md`; die
  Beschlüsse R-01 bis R-16 in `anhang/pruefung-4-umsetzung.md`
- Vertrag und Migrationen: noch keine. Die Tabellen `live_*` kommen ab Stufe 1 mit Migrationen ab
  `00087` (`10-datenmodell-und-api.md` Abschnitt 2), die Programmdaten ab Stufe 2 in `live-epg.db`
- Harte Regeln: 3 (`os/exec` nur in `transcode`: Live-TV startet keinen Prozess und braucht keine
  Ausnahme), 5 (Migrationen; Ausnahme für `live-epg.db`, unten), 11 (Live-TV ist im Umfang von
  Konzept 30 und nur für Stufen mit Baufreigabe kein Nicht-Ziel mehr). Die Änderungen an den Regeln 2,
  8, 10 und 13 kommen mit Stufe 1 (`15-stufen.md` Abschnitt 5).

## Kontext

Der erste Bau von Live-TV (Konzept 28) ist am 5. Dezember 2026 zurückgerollt worden (PR #271,
Eintrag vom selben Tag im Entscheidungsprotokoll). Marco: «so wie es jetzt ist, ist nicht brauchbar».
`01-analyse.md` Abschnitt 3 hält fest, was der alte Weg war und warum er langsam und instabil war:

- **Der alte Weg:** Quelle, Empfang in Go, Ring im Arbeitsspeicher, bei Timeshift eine Kopie je
  Sitzung auf der Platte, **ein FFmpeg je Zuschauer**, Segmente zu 2 Sekunden, HLS zum Spieler.
- **Langsam:** HLS als einziger Ausgang (ein ganzes Segment muss fertig sein), ein FFmpeg-Start je
  Senderwechsel, Deinterlacing im Server für jeden Browser, eine feste Wartezeit von 3 Sekunden.
  Gemessen: Kaltstart über Multicast rund 5 bis 7 s, über eine HLS-Quelle rund 2,5 bis 4 s. Eine Zeit
  von Tastendruck bis Bild wurde an einer echten Quelle nie gemessen.
- **Instabil:** Puffergrössen, die kein Vielfaches von 188 Byte waren; dadurch falsch erkannte
  Uhrensprünge und Neustarts von FFmpeg; ein Neustartbudget, das den nächsten Start bis 10 Sekunden
  aufhielt.
- **Umfang:** 66 000 Zeilen Go, 34 Tabellen, 121 Operationen; elf Kandidaten in fünf Tagen, keiner
  abgenommen.
- **Bewährt:** ein Ring je Sender im Arbeitsspeicher, paketgenau; Start aus dem Ring als Schub;
  Host-Netz für Multicast.

Marcos Auftrag für den zweiten Anlauf setzt schnelle Senderwechsel und schnellen Start an die
Spitze und nennt VLC als Referenz («Speed first. Stability first. Simplicity first.»). Der grösste
Anteil an der Umschaltzeit ist das Warten auf das nächste Vollbild (`01-analyse.md` Abschnitt 5). Ihn
kürzt nur ein Server, der den Sender schon empfängt und am letzten Vollbild beginnt.

## Entscheid

1. **Durchreichen statt Umwandeln (LTV-001).** Der Server empfängt jeden Sender höchstens einmal,
   gleich wie viele Zuschauer ihn sehen. Er hält je Sender einen Ring im Arbeitsspeicher mit einem
   Verzeichnis der Vollbilder und reicht den MPEG-TS-Strom unverändert über HTTP an jeden Zuschauer
   weiter. Ein neuer Zuschauer bekommt PAT und PMT und alles ab einem Vollbild als Schub (B-1: das
   neueste Vollbild, das mindestens 500 ms hinter dem Kopf des Rings liegt). Dekodiert wird nur im
   Gerät: in den Apps mit Media3 und einem FFmpeg-Tondecoder (LTV-006), im Browser mit MSE und einem
   WASM-Tondecoder (LTV-007).
2. **Kein FFmpeg in Live-TV (LTV-001, LTV-017).** Kein Prozess je Sender oder Zuschauer, keine
   Segmente, keine Datei im Weg des Stroms. Auch das Prüfen der Formate liest der Server selbst
   (`live/probe`). Die erste Fassung wandelt nichts um; was ein Gerät nicht spielen kann, ist dort als
   «auf diesem Gerät nicht verfügbar» markiert.
3. **Ring (F-9, B-11).** Zwei Vollbildabstände, mindestens 3 s, höchstens 16 MB je Sender, in
   Ausnahmen bis 48 MB, alle Ringe zusammen höchstens 512 MB; nur Arbeitsspeicher. Passt ein
   Vollbildabstand nicht, startet der Sender ohne Startbild.
4. **Bruchregel (R-02, B-2).** Jeder Bruch im Strom (Störung der Quelle, Wechsel auf die
   Ersatzquelle, neue Fassung der PMT, Bruch in einer HLS-Kette, ein Zuschauer, dessen Lesezeiger aus
   dem Ring fällt) beendet die HTTP-Antwort. Das Gerät stellt sofort einen neuen Abruf. Ohne neuen
   Inhalt (zu langsamer Zuschauer) ist das ein warmer Start; nach neuem Inhalt (neue PMT, Wechsel der
   Quelle, Ersatzquelle) wartet der Abruf auf das nächste Vollbild (LTV-024, Befund K-1 aus Stufe 0). Der Server schreibt kein Paket um, setzt kein `discontinuity_indicator` und
   sendet keine Leerpakete: «unverändert durchreichen» bleibt wörtlich wahr.
5. **Platzzähler je Zugang (LTV-008, B-3).** Der Server zählt jede Verbindung zu einem Anbieter je
   Zugang (Host und Benutzer), nicht je Quelle. Zuschauer desselben Senders teilen einen Platz. Wer
   umschaltet, übergibt seinen Platz und wird nie gegen sich selbst abgewiesen. Bei vollem Zugang:
   erst einen warmen Sender verdrängen, dann denselben Sender aus einer anderen Quelle nehmen, sonst
   abweisen mit der Liste der laufenden Sender. Kein Zuschauer verliert seinen Sender.
6. **Warmhalten im Server (LTV-004, LTV-005).** Der Server empfängt Nachbarsender und den zuletzt
   gesehenen Sender im Voraus in den Ring; zum Gerät fliesst nur der gewählte Sender. Bei Quellen mit
   Limit nur auf freien Plätzen.
7. **Ausnahme von Regel 5 (R-13 L-9; `10-datenmodell-und-api.md` Abschnitt 3).** Die Programmdaten
   liegen ab Stufe 2 in einer eigenen Datei `live-epg.db` neben der Hauptdatenbank. Sie hat ein
   festes Schema **ohne Migrationen**: Ändert es sich, wird die Datei neu angelegt, und der nächste
   Abruf füllt sie wieder. Sie gehört nicht in die Sicherung. Für alle Tabellen in der Hauptdatenbank
   gilt Regel 5 unverändert.

## Verworfen

Aus `02-entscheide.md` und `13-technologie.md` Abschnitte 2 und 4:

- **HLS für alle Geräte (LTV-001 B) und Low-Latency-HLS (LTV-001 C):** Ein ganzes Segment muss
  fertig sein, bevor das Bild kommt; das war die Hauptursache der Langsamkeit im alten Bau.
- **FFmpeg im Server:** ein Prozess je Sender, Start und Analyse des Stroms vor dem ersten Byte, CPU
  auch ohne Umwandlung, und C liest fremde Ströme. Das eigene Go-Relay gibt ab dem Startbild als Schub
  ab, Warmhalten kostet nur den Empfang, und Regel 3 bleibt unberührt.
- **Umwandlung als Ausnahme von Anfang an (LTV-017 B):** Über eine Umwandlung entscheiden die Formate
  der echten Quellen, sobald sie erhoben sind, spätestens bei der Abnahme von Stufe 1 (LTV-024).
- **libVLC in den Apps (LTV-006 B, C):** zweite Engine mit fremdem C-Code, grosse Bibliothek, und in
  der Java-Bindung wurde keine eigene Datenquelle gefunden, an der Pause und Wächter hängen. libVLC
  bleibt Rückfall: Verfehlt Media3 an den echten Geräten (nach LTV-024 bei der Abnahme von Stufe 1) die
  Ziele deutlich, wird es am selben Aufbau gemessen
  und Marco neu gefragt.
- **hls.js als Hauptweg im Browser:** nur HLS, also Segmente. Es bleibt für durchgereichtes HLS
  (LTV-018).
- **Eigene WebCodecs-Kette im Browser (LTV-007 B):** nur mit HTTPS, nicht in Firefox auf Android,
  offene Fehler in Chrome; viele Installationen laufen im Heimnetz ohne HTTPS.
- **libmedia (LTV-007 C):** LGPL-3.0, eigener Spieler statt Baustein, Threads nur mit HTTPS.
- **Ton-Umwandlung im Server (LTV-007 D):** widerspricht dem Durchreichen; der Browser bekommt dafür
  einen WASM-Tondecoder.
- **Vorladen der Nachbarsender im Gerät (LTV-004 B, C):** Der Server hält warm; zum Gerät fliesst nur
  der gewählte Sender, auch im Mobilnetz.
- **Paket für Paket umschreiben (Leerpakete, `discontinuity_indicator`):** Media3 liest nach der
  ersten PMT keine weitere und beachtet das Bruch-Kennzeichen nicht (B-2). Ein neuer Abruf geht auf
  allen Geräten.
- **RTSP, SRT, RTMP (F-12):** RTSP mit eigener Aushandlung, SRT für die Zuführung zwischen Studios,
  RTMP trägt FLV und müsste umgepackt werden.

## Folgen

- **Keine Anpassung der Bitrate.** Wer eine zu langsame Leitung hat, bekommt einen Bruch und einen
  neuen Abruf, keine kleinere Qualität. Von Marco mit LTV-001 angenommen.
- **Das Bild liegt bis zu einem Vollbildabstand hinter dem Sender.** Von Marco mit LTV-001
  angenommen.
- **Einzelne Sender fehlen auf einzelnen Geräten** (MPEG-2-Bild im Browser, allenfalls am Handy);
  Zeilensprung wird durchgereicht, wie er ist (LTV-017).
- **Die Geräte tragen mehr:** eigener Leser in Media3, FFmpeg-Tondecoder in den Apps, TS-Leser,
  Umpacker und WASM-Ton im Browser. Die zwei neuen Abhängigkeiten bekommen mit Stufe 1 je einen
  eigenen ADR, dazu ein Nachtrag zu ADR 0004 (zweiter Spieler im Web) und zu ADR 0057 (Empfang
  belegt Plätze beim Anbieter, Schalter `SLOUCHCAT_SANDBOX_LIVE=receive`).
- **Der Server bleibt ohne neue Abhängigkeit;** der TS-Leser ist eigener Code im Paket `live/ts`.
- **Den Takt halten die Geräte:** Media3 und das `video`-Element takten nicht nach der Uhr des
  Senders. Jedes Gerät hält einen Zielvorrat und regelt das Abspieltempo zwischen 0,98 und 1,02 (B-1,
  R-01).
- **Die Zahlen sind vorläufig.** Ring, Vorrat, Obergrenzen und Ziele misst nach LTV-024 die Abnahme von
  Stufe 1 an den echten Quellen und Geräten (Stufe 0 hat am 8. Dezember 2026 ohne sie geschlossen); die
  endgültigen Ziele bestätigt Marco dort (LTV-019, geändert durch LTV-024; Lesart des Koordinators aus LTV-024). Hält eine
  Annahme nicht, geht der betroffene Entscheid an Marco zurück, und dieser ADR wird vor der Abnahme von
  Stufe 1 nachgeführt.
- **Rückfall ohne Rückbau:** Der Hauptschalter «Live-TV» ist ab Werk aus; bei «aus» antwortet jede
  Operation für Zuschauer 404 (B-15).
