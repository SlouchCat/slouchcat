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

## Nachtrag vom 11. Dezember 2026: gebaut in den Paketen 2 bis 8

Der Status bleibt «angenommen». Gebaut sind die Entscheide 5, 9 und 10 so; Abweichungen vom Konzept sind
benannt. Die übrigen Entscheide des Baus stehen im Konzept, Abschnitt 20.2.

**Begleiter (Entscheid 9).** Unterbefehl `slouchcat multicast` (`server/cmd/slouchcat/multicast.go`,
Paket `server/internal/live/companion`), gestartet von `deploy/compose.multicast.yaml`: im Netz des
Rechners (`network_mode: host`), als `PUID:PGID`, `cap_drop: [ALL]`, `no-new-privileges`, nur lesbares
Dateisystem, eingehängt nur `./multicast` unter `/run/slouchcat-multicast`, in der Umgebung nur `TZ` und
`SLOUCHCAT_MULTICAST_INTERFACES`. Der Socket `multicast.sock` (`SLOUCHCAT_MULTICAST_SOCKET`, bei beiden
derselbe Standard) hat die Rechte `0600`; der Begleiter nimmt nur ein Gegenüber mit derselben
Benutzernummer an (`SO_PEERCRED`). Je Verbindung eine JSON-Zeile hin und zurück (`join`, `interfaces`),
bei `join` mit dem Socket als `SCM_RIGHTS`. Er prüft selbst: nur Multicast, nie `224.0.0.0/24`,
`239.255.255.250` und link- oder schnittstellenlokale IPv6-Gruppen, Ports ab 1024, nur seine
Schnittstellen (ohne Liste die mit der Standardroute), höchstens 60 Beitritte je Minute. Auf
`interfaces` meldet er die globalen IPv6-Präfixe seiner Schnittstellen; der Server zählt sie zum
Heimnetz. Ohne Begleiter: Problem `companion_missing`.

- Abweichung von 8.3: Die Prüfung probiert nicht jede erlaubte Schnittstelle aus. Die Schnittstelle
  wählt der Administrator bei der Freigabe; vorgeschlagen ist die mit der Standardroute.
- Nach einer Multicast-Freigabe empfängt der Server den ersten Sender ohne Zuschauer kurz über einen
  Platz (8.5), damit die Verwaltung das Fehlerbild nennt; im Testbetrieb nicht.
- Der Rückfall aus R-15 (Begleiter reicht die Daten selbst durch) ist nicht gebaut.

**Formen (Entscheid 5).** Die Form wählt der Server je Abruf aus dem Query `codecs` des Geräts
(`h264`, `hevc`, `mpeg2`, `aac`, `ac3`, `eac3`, `mp2`) und den gelernten Formaten des Senders
(`live_channels.formats`). Ohne `codecs` oder solange die Formate unbekannt sind: «Original». Ein Bild,
das das Gerät nicht dekodiert, antwortet 415 `live_not_playable`; Bilder wandelt der Server nicht
(Paket 9). Fehlt nur der Ton und kann das Gerät AAC: «Kompatibel». Der Browser holt immer HLS
(`/live/channels/{id}/hls/…`) in der Form «Kompatibel»; Zuschauer ist er, solange er die Playlist in den
letzten drei Zieldauern geholt hat. Eine Wandlung je Sender, höchstens `maxConversions` gleichzeitig
(Vorgabe 4, 0 bis 16), darüber 409 `live_conversions_busy`. Die zwei ffmpeg-Aufrufe stehen in
`transcode` (`StartLiveCompat`, `StartLiveRepack`; CLAUDE.md Regel 3).

**Freigaben (Entscheid 10).** Zwei Arten je Quelle: `multicast` (Gruppe, Port, Schnittstelle, bei
fester Quelle deren Adresse) und `local` (Schema, IP, Port, Pfad; bei HLS die Playlist und der Ordner
ihrer Segmente bis zum letzten `/`). `netguard.RefuseLocalUnless` prüft jede Verbindung an der
aufgelösten Adresse; nie freigebbar sind die Bereiche von `netguard.NeverGrantable` und die Netze der
eigenen Schnittstellen des Servers. Ein Transport mit einer Freigabe im Heimnetz hält keine ruhenden
Verbindungen (`DisableKeepAlives`). Eine Adresse im Heimnetz wird vor ihrer Freigabe nicht abgerufen:
Prüfen und Anlegen antworten mit der Art `stream` und `grantsNeeded.local`; eine Senderliste im
Heimnetz lädt der Administrator als Datei hoch. Multicast-Freigaben derselben Gruppe und Schnittstelle
übernimmt eine zweite Quelle von selbst, Adressen im Heimnetz nicht. Ändert ein freigegebener Name seine
Adresse: Problem `address_changed`; ohne Freigabe: `grant_missing`.

## Nachtrag vom 15. Dezember 2026: Bild-Umwandlung (Paket 9)

Der Satz «Bilder wandelt der Server nicht (Paket 9)» im Nachtrag vom 11. Dezember gilt nicht mehr. Auf Marcos
Wort vom 15. Dezember 2026 ist Paket 9 gebaut (Konzept 31, Abschnitt 20.2 «Paket 9», Entscheid 21.3 B):

- Die Wandlung «Kompatibel» gibt es je Sender in zwei Varianten: Bild kopiert, oder Bild als H.264 neu
  kodiert (entflochten, höchstens 720 Zeilen). Beide zählen zu `maxConversions`; es gibt keine zweite Grenze.
- Das neu kodierte Bild bekommt der Browser bei MPEG-2, bei HEVC ohne `hevc` im Query `codecs` der Playlist
  und bei H.264 mit Zeilensprung; das Handy, wenn es das Bildformat des Senders nicht meldet. Der Fernseher
  bleibt unverändert. Der Entscheid fällt im Server (Regel 12), nach dem ersten Einstiegspunkt des Empfangs.
- Der Aufruf bleibt in `transcode` (`StartLiveCompat` mit `LiveCompatInput.Encode`, Regel 3) und nutzt die
  dort erkannte Hardware und die Encoder-Schalter der Bibliothek. Ohne H.264-Encoder bleibt es bei 415
  `live_not_playable`.
- Die kodierte Variante läuft ohne Adressraum-Grenze (Marcos Entscheid vom 15. Dezember 2026: QSV startete
  unter 1 GiB bei HD nicht); 64 offene Dateien und leere Umgebung bleiben, die kopierte Variante behält
  1 GiB. Sie läuft mit nice 19 und belegt kein Budget der Bibliothek.
- Keine neue Stelle für Regel 13: ffmpeg liest und schreibt nur Pipes und den eigenen Arbeitsordner.

Nichts davon ist gemessen (Auftrag vom 10. Dezember 2026); die offenen Punkte stehen im Konzept.

## Nachtrag vom 15. Dezember 2026: Pause über den Server (Paket 11)

Entscheid 11 («Pause nur im Gerät») und die Zeile «Puffer je Zuschauer im Server» der Tabelle «Verworfen» gelten
nicht mehr. Auf Marcos Entscheid vom 15. Dezember 2026 pausieren alle Geräte über einen Pause-Speicher im Server;
der Pause-Speicher der Android-Apps aus Paket 7 entfällt. Entscheid, verworfene Wege und Folgen stehen in
[ADR 0060](0060-pause-im-live-tv-ueber-den-server.md), das Verfahren im Konzept, Abschnitt 12. Der Ring
(Entscheid 3) bleibt im Arbeitsspeicher und gehört keinem Zuschauer.

## Nachtrag vom 16. Dezember 2026: Restrisiko des Sockets aus dem Begleiter

Die Sicherheitsprüfung von Konzept 31 (16. Dezember 2026, Befund 7) hält ein Restrisiko fest, das bleibt: Der
Multicast-Begleiter tritt der Gruppe im Netz des Hosts bei und reicht dem Server den UDP-Socket als
Dateideskriptor weiter (`companion/join.go`, `companion/server.go`). Der Server hält damit einen Socket des
Netz-Namensraums des Hosts. Wer im Server Code ausführen kann, kann über diesen Socket im Netz des Hosts
senden, an der Grenze des Docker-Netzes vorbei. Das setzt eine Codeausführung im Server voraus, die schon für
sich alles offenlegt, was der Server hält. Ein `shutdown(fd, SHUT_WR)` vor der Übergabe ist für einen nicht
verbundenen UDP-Socket nicht geprüft und darum nicht gebaut. Das Risiko ist angenommen; der Begleiter läuft
nur, wer Multicast nutzt (`compose.multicast.yaml`).

## Nachtrag vom 19. Dezember 2026: Aufnahmen als weiterer Leser (Konzept 32)

> **Angenommen** am 22. Dezember 2026 mit Marcos Abnahme von dev (Frage 41 im Entscheidungsprotokoll,
> [ADR 0062](0062-fernsehaufnahmen-als-verbraucher-des-empfangs.md)) und gebaut (Konzept 32, Pakete 2 bis 8).

Marcos Auftrag vom 19. Dezember 2026 hebt den Ausschluss von Aufnahmen für die Funktion aus Konzept 32 auf.
Der Kern dieses ADR bleibt: ein Empfang je Sender im Server, ein Ring, Leser mit eigenem Lesezeiger. Neu ist
ein weiterer Leser:

- **Mitschnitt:** `live.Service` stellt eine schmale Schnittstelle bereit, mit der das Paket
  `internal/recording` einen Empfang hält, seine Pakete mit einer eigenen Lesefunktion über Generationen und
  Überläufe hinweg liest und das Ende mit einem festen Grund erfährt. Ein Empfang mit Mitschnitt weicht nie,
  wie ein Empfang mit Zuschauer, läuft nach einer reinen Aufnahme nicht nach und zählt nicht zu den
  Bereitgehaltenen. Ein Mitschnitt zählt nicht als Zuschauer (keine Schauzeit, kein Strom).
- **Platz:** Der Mitschnitt belegt einen Platz über den Weg der Zuschauer; in der Platzverwaltung gibt es
  keinen eigenen Zweck. Für ihn weichen Nachbarn, Nachlauf und bereitgehaltene Sender, nie Zuschauer oder
  andere Aufnahmen. Eine laufende Aufnahme behält ihren Platz bis zu ihrem Ende, auch während einer Störung
  (Konzept 32, O-8).
- **Warten:** Ohne freien Platz wartet eine Aufnahme; `live` meldet dafür, wenn ein Platz verfügbar geworden
  sein könnte. Eine wartende Aufnahme lässt einem umschaltenden Zuschauer zwei Sekunden Vortritt. Für
  Zuschauer bleibt es bei der sofortigen Meldung 409 `live_slots_busy`.
- **Dauerversuch:** Ein Empfang mit Mitschnitt endet nach der Folge der Wiederverbindungen nicht, sondern geht
  in den ruhigen Dauerversuch, den dieses ADR für bereitgehaltene Sender schon kennt (ein Versuch je 30 s),
  begrenzt durch das Ende des Aufnahmefensters, nie nach einem endgültigen Fehler. Das ist die benannte
  Ausnahme von K31-N-05 («keine endlosen Wiederverbindungen»); für Zuschauer ändert sich nichts, sie bekommen
  nach der Folge wie heute «gestört».

Ring, Verteilung, Formen, Senderwechsel, Bereithalten und Pause bleiben, wie sie sind. Der Satz «kein Timeshift»
gilt weiter für das Fernsehen: Das Abspielen einer laufenden Aufnahme liest deren Datei und hängt nicht am Ring.

## Nachtrag vom 22. Dezember 2026: Der Begleiter lässt sich in der Verwaltung einschalten (Konzept 33)

Gilt mit dem Merge des Zweigs `claude/multicast-einschalten` (Konzept 33,
`docs/planning/33-multicast-begleiter-einschalten.md`, Frage 42). Entscheid 9 bleibt: derselbe Begleiter,
dieselben Rechte, dieselbe Zusatzdatei `compose.multicast.yaml`. Neu ist, wer sie einträgt:

- **Einschalten und Ausschalten** geht über den Updater-Begleiter (ADR 0024, Nachtrag vom 22. Dezember 2026), mit
  einem Knopf auf der Karte «Multicast-Begleiter» und, nur das Einschalten, an den Stellen, die bisher auf die
  Zusatzdatei verwiesen: im Quell-Dialog nach dem Speichern, bei den Freigaben einer Quelle und in der Problemzeile
  `companion_missing`. Beides erstellt den Server-Container neu; laufende Wiedergaben brechen ab. Ohne schaltbaren
  Updater zeigt die Verwaltung den Grund und die Schritte von Hand, bei einem veralteten Updater den Befehl, der ihn
  hebt. Der Weg von Hand bleibt gültig.
- **Ab Werk** bleibt der Begleiter aus, und eine Installation ohne Multicast ändert sich nicht (Abschnitt «Folgen»).
- **Freigaben (Entscheid 10)** bleiben, wie sie sind: Den Begleiter einzuschalten gibt keine Gruppe frei.
- **Update:** Der Updater erstellt einen eingeschalteten Begleiter nach dem gesunden Start des Servers neu. Bisher
  lief er im alten Image weiter, bis jemand `docker compose up -d` ausführte.
- **Restrisiko** (Nachtrag vom 16. Dezember 2026): Ein übernommener Server konnte den Socket des Begleiters nur
  missbrauchen, wo ein Administrator ihn eingerichtet hatte. Mit einem Updater kann er den Begleiter jetzt selbst
  einschalten.
