# ADR 0059: Live-TV – ein Empfang im Server, ein langer Abruf je Gerät

- Status: **angenommen** (10. Dezember 2026, mit Marcos Freigabe von Konzept 31, Frage 40 im
  Entscheidungsprotokoll). Angenommen ist der Entscheid, noch nicht der Bau: Gebaut wird auf Marcos Bauauftrag.
- Quelle: Konzept `docs/planning/31-live-tv/README.md` (Abschnitte 4 bis 8, 11, 12), Marcos Auftrag vom
  10. Dezember 2026 (`docs/planning/31-live-tv/auftrag-2026-12-10.md`), Prüfung `docs/planning/31-live-tv/pruefung.md`.
- Ersetzt nichts: ADR 0058 (Konzept 30) wurde mit Konzept 30 entfernt; seine Nummer bleibt verbraucht. Wie weit
  dieses ADR davon unabhängig ist, beurteilt die Prüfung (Teil «Altlasten»): nichts abgeschrieben, aber derselbe
  Kern im Datenweg, hier mit fremden Quellen belegt.
- Harte Regeln, die es berührt: 3 (Fremdprozesse nur in `transcode`), 5 (Migrationen), 6 und 7 (Strom als
  `http.Handler`, `x-visibility`, `x-clients`), 10 (keine Geheimnisse in Logs), 11 (Nicht-Ziele), 12 (Entscheid
  im Server), 13 (Testbetrieb).
- Messwerte: keine. Der Auftrag verbietet Messungen in der Konzeptphase. Alle Zeitangaben des Konzepts sind
  Schätzungen und dort so gekennzeichnet.

## Kontext

Marcos Auftrag verlangt Fernsehen, das sich wie ein Fernseher anfühlt: schnellster Senderstart und Senderwechsel
vor Stabilität, Einfachheit, Ressourcen und Funktionen. Quellen sind M3U-Listen, Xtream-Zugänge, einzelne
Adressen, Multicast über UDP und RTP, HTTP und HLS. Geräte sind Web-App, Android-Handy-App und Android-TV-App, im
Heimnetz und ausserhalb. Die Pause speichert nur im Gerät. Anbieterlimits dürfen nie überschritten werden.

Eine Wechselzeit besteht aus: Empfang öffnen, auf den nächsten Einstiegspunkt im Strom warten, Startpuffer des
Players füllen, Decoder starten. Die ersten zwei Posten sind die grössten, und nur der Server kann sie wegnehmen.

## Entscheid

1. **Ein Empfang je Sender im Server.** Geräte spielen nie die Quelle selbst. Alle Zuschauer eines Senders teilen
   einen Empfang. Damit liegen Rechte, Zugangsdaten und Anbieterlimits an einer Stelle, und Multicast wird für
   jedes Gerät zu HTTP.
2. **Inneres Format ist MPEG-TS, wie empfangen.** Der Server packt nicht um und schreibt keine Zeitstempel um (einzige
   Ausnahme: HLS-Quellen mit fMP4-Segmenten, die ein ffmpeg-Prozess einmal zu MPEG-TS umpackt). Ein
   Paketleser erkennt Programmtabellen, Einstiegspunkte (auch ohne IDR-Bild), Brüche und verschlüsselte Pakete; er
   ist kein Demuxer.
3. **Ein Ring im Arbeitsspeicher je warmem Sender** (rund 8 s, höchstens 32 MB) mit den letzten Einstiegspunkten.
   Ein neuer Zuschauer bekommt Programmtabellen und die Daten ab einem Einstiegspunkt als Stoss. Der Ring ist der
   kurze gemeinsame Startpuffer, kein Timeshift: Er liegt nie auf der Platte und gehört keinem Zuschauer.
4. **Android: ein langer HTTP-Abruf je Gerät**, mit der normalen Anmeldung (Bearer), ohne Manifest, ohne Sitzung,
   ohne Token in der Adresse. Ein Senderwechsel ist: alten Abruf schliessen, neuen öffnen.
5. **Zwei Formen.** «Original»: der TS-Strom, für Android TV und für Handys mit passenden Decodern.
   «Kompatibel»: Bild kopiert, Ton als AAC, erzeugt von einem ffmpeg-Prozess **je Sender** (nicht je Zuschauer),
   der nur über Pipes liest und schreibt. Er liefert zwei Verpackungen aus einer Ton-Kodierung: MPEG-TS für
   Android-Geräte ohne Tondecoder (derselbe lange Abruf) und fMP4-Segmente für den Browser, die das vorhandene
   hls.js spielt. Der Server wählt die Form je Abruf. (Browser-Weg: Entscheid 21.2 des Konzepts.)
6. **Ein Erholungsweg.** Bei jedem Bruch (Quelle neu verbunden, andere Elementarströme, Zeitsprung, Zuschauer zu
   langsam) endet der Abruf, und das Gerät ruft neu ab. Der Server hält keinen Zustand je Zuschauer über einen
   Abruf hinaus. Während er eine Quelle neu verbindet, schickt er Lebenszeichen.
7. **Warm nach einer festen Regel**, ohne Vorhersage: geschaut, vom Administrator bereitgehalten, Nachlauf, bei
   Multicast die zwei Nachbarsender. Zuschauer gehen vor. Vorgeladen wird nur im Server, nie im Gerät.
8. **Empfangsplätze je Zugang** als harter Zähler im Server. Ein Platz ist belegt, bevor die Verbindung öffnet;
   das gilt auch für Prüfabrufe. Eine Sperrzeit nach dem Schliessen gibt es nur, wo ein Anbieter sie verlangt hat.
9. **Multicast: ein Begleiter im Host-Netz** (dasselbe Image, Unterbefehl `slouchcat multicast`, ohne besondere
   Rechte) tritt der Gruppe bei und reicht den offenen Socket über einen Unix-Socket an den Server. Der Server
   bleibt im Bridge-Netz und liest selbst. (Entscheid 21.1 des Konzepts.)
10. **Netzwerkfreigaben** sind eine Liste genauer Ziele je Quelle (Multicast: Gruppe, Port, Schnittstelle; Heimnetz:
    Schema, Adresse, Port, Pfad), die der Administrator als Bündel bestätigt. `netguard` bekommt dafür einen Wähler
    mit Freigabeprüfung; sein Verhalten für alle heutigen Aufrufer bleibt. ffmpeg bekommt nie eine Adresse.
11. **Pause nur im Gerät.** Das Gerät empfängt in der Pause weiter und speichert selbst (Android: eigener Leser,
    Dateien im internen Cache-Ordner der App; Browser: der Puffer des Browsers). Der Server weiss von einer Pause
    nichts.
12. **Abstand zu Live** hält das Gerät über das Abspieltempo; Media3 tut es für einen langen Abruf nicht selbst.
13. **Testbetrieb:** nichts ohne Zuschauer; Zugänge mit Limit öffnen nur so viele Empfänge, wie die Umgebung des
    Containers erlaubt (ohne Angabe keinen). Eine Kopie von produktiv darf dem Haushalt keinen Empfangsplatz
    wegnehmen. (Entscheid 21.5 des Konzepts.)

## Verworfen

| Variante | Grund |
|---|---|
| Gerät spielt die Quelle direkt | kein Multicast im Browser und ausser Haus, Zugangsdaten im Gerät, Limit je Gerät |
| HLS zum Gerät für alle Clients | auf Android kalt eine Bildgruppe langsamer; dort nur der beschriebene Ausweichweg |
| Low-Latency HLS | viel Bau, kein Gewinn beim Wechsel |
| WebRTC | Ton und oft Bild müssten immer neu kodiert werden |
| mpegts.js im Browser | löst MP2, AC-3 nach DVB und MPEG-2 nicht; Wandlung im Server bliebe nötig |
| Eigener Lader im Browser auf `MediaSource` | Variante B des Entscheids 21.2; Marco hat A gewählt (kurze Pause im Browser, kein Eigenbau). Lässt sich später nachrüsten, ohne den Server zu ändern |
| Umpacken für den Browser in Go | zweiter Browser-Weg, obwohl ffmpeg wegen des Tons nötig bleibt |
| ffmpeg je warmem Sender vor dem Ring | ein Prozess je bereitgehaltenem Sender, langsamer Kaltstart |
| libVLC oder FFmpeg-Erweiterung in den Apps | zweite Engine oder gebundener Zusatzbau; die Form «Kompatibel» gibt es ohnehin |
| Fertiges Relais einbetten (MediaMTX, go2rtc, Dispatcharr) | zweites System mit eigenen Rechten und eigener Konfiguration |
| Puffer je Zuschauer im Server | vom Auftrag verboten |
| Server im Host-Netz, macvlan, fremdes Hilfsprogramm | siehe Konzept 8.2 und 21.1 |

## Folgen

- Neu im Server: Paket `internal/live` mit Unterpaketen, zwei ffmpeg-Aufrufe in `transcode`, ein Wähler mit
  Freigabeprüfung in `netguard`, der Unterbefehl `multicast`, zwei Jobarten, sechs Tabellen und drei Spalten, eine
  neue Art von Stelle in `sandboxguard`. Neue Go-Abhängigkeiten: `bluenviron/mediacommon` (bringt `go-astits`
  mit), `bluenviron/gohlslib` (nur der Playlist-Leser), `golang.org/x/net/ipv4`.
- Neu in den Clients: ein Vollbild-Player für Fernsehen je Client; in den Android-Apps der Pause-Speicher in
  `core/player`. Keine neue Bibliothek in Web und Android; der Browser nutzt das vorhandene hls.js.
- Neu im Betrieb: eine optionale Datei `compose.multicast.yaml`. Ohne sie ändert sich an einer Installation nichts.
- Bekannter Preis: Das Bild liegt 1 bis 3 s hinter der Sendekante (bei einer Bildgruppe von 1 s; sonst mehr). Zugänge mit einem einzigen Empfangsplatz
  starten immer kalt. Browser bekommen Stereo-Ton und nur eine kurze Pause. Eine Bitrate je Sender.
- Mit der Annahme dieses ADR ändern sich CLAUDE.md (Regel 11), die Spec und der Plan. Die Regeln 10 (neue
  Schlüsselnamen der Redaction) und 13 (neue Art von Stelle im Testbetrieb) und der Nachtrag zu ADR 0057 kommen
  mit dem Paket, das sie umsetzt, zusammen mit Code und Test.
