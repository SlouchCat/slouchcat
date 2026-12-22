# ADR 0060: Pause im Live-TV über den Server

- Status: **angenommen** (15. Dezember 2026, Marcos Entscheid im Entscheidungsprotokoll, Zeile «Konzept 31:
  Sendergruppen als Verwaltung und Pause über den Server», Antworten 1, 2, 4 und 5). Gebaut als Paket 11 auf dem
  Zweig `claude/fernsehen-paket-1`, noch nicht abgenommen.
- Quelle: Konzept `docs/planning/31-live-tv/README.md` (Abschnitt 12, K31-F-14, K31-S-15 bis K31-S-18, 20.2
  «Nachträge vom 15. Dezember 2026»), Bauplan von Paket 11.
- Ersetzt Entscheid 11 von [ADR 0059](0059-live-tv-ein-empfang-im-server.md) («Pause nur im Gerät») und die
  Zeile «Puffer je Zuschauer im Server» seiner Tabelle «Verworfen». Die übrigen Entscheide von ADR 0059 bleiben.
- Harte Regeln, die es berührt: 4 (Dateizugriff nur über `paths`), 6 und 7 (Strom als `http.Handler`,
  `x-visibility`, `x-clients`), 10 (keine Geheimnisse in Logs), 11 (Nicht-Ziele), 12 (Entscheid im Server),
  13 (Testbetrieb). Keine Regel in CLAUDE.md ändert sich.
- Messwerte: keine. Das Messverbot des Auftrags vom 10. Dezember 2026 gilt weiter; alle Grössen sind gerechnet.

## Kontext

Der Auftrag vom 10. Dezember 2026 (Abschnitt 15, «Pause-Funktion und ausschliesslich lokaler Timeshift»)
verbot jeden Pause-Speicher auf dem Server: keine temporären Timeshift-Dateien, keine Speicherung vergangener
Sendungen für die Pause. ADR 0059 legte darum fest: Pause nur im Gerät. Paket 7 baute das so: Die Android-Apps
lasen den Abruf in der Pause mit einem eigenen Leser weiter und speicherten im Cache der App (bis 30 min), der
Browser hielt nur seinen eigenen Puffer (rund 100 MB, bei HD etwa anderthalb Minuten). Folgen: Das Gerät lud in
der Pause weiter, auch über Mobilfunk; die Pause im Browser war kurz; am Handy hielt sie nur, solange die App
sichtbar war.

Am 15. Dezember 2026 verlangte Marco: «Zusätzlich soll Pause über den Server laufen. Der Serverbetreiber soll die
Einstellungen vornehmen können.» Die Rückfrage nannte ihm das Verbot aus dem Auftrag; er hob es bewusst auf.
Seine Antworten: Speicher als **Pfad** (kein eigener Weg im Arbeitsspeicher; wer RAM will, legt ein tmpfs auf den
Ordner), **alle Geräte**, der Pfad steht **in compose** (`SLOUCHCAT_LIVE_PAUSE_DIR`), Vorgabe
**`/cache/live-pause`**. Aufnahmen, Aufnahmeplanung, Catch-up und Spulen bleiben ausgeschlossen.

Priorität 1 des Konzepts bleibt: Senderstart und Senderwechsel dürfen sich nicht ändern.

## Entscheid

1. **Abzweig je pausierendem Player (Variante V1).** Erst die Pause-Operation `setLivePause` legt für diesen
   Player einen Pause-Speicher an. Ein eigener Leser hängt sich an die Ausgabe, die das Gerät bekommt, und
   schreibt sie ab der zuletzt gesandten Stelle in Dateien: für die Apps den Ring des Abrufs (Original oder
   Kompatibel-TS) in Stücken bis 8 MiB mit Index, für den Browser die Segmente seiner Wandlung und ein `init` je
   Generation. Im Zustand «Live» gibt es keinen Abzweig und keinen Dateizugriff.
2. **Drei Zustände:** `paused` (der Abzweig schreibt, das Gerät bekommt nichts; die Apps bekommen jede Sekunde ein
   Füllpaket), `behind` (das Gerät liest aus dem Speicher, der Abzweig schreibt weiter, Gelesenes wird gelöscht),
   Ende (Abzweig zu, Ordner im Hintergrund gelöscht). Nur Pause, Fortsetzen und «Live».
3. **Die Pause gehört dem Player**, nicht dem Abruf: Ein neuer Abruf desselben Players auf demselben Sender setzt
   am Einstiegspunkt vor der zuletzt gesandten Stelle fort. Lebenszeichen alle 30 s; ohne Lebenszeichen, offenen
   Abruf oder Playlist endet die Pause nach 90 s. Die Apps bekommen den Speicher in Echtzeit nach Stromzeit
   (höchstens 2 s voraus), der Browser eine Playlist mit sechs Segmenten aus dem Speicher und am Ende
   `#EXT-X-ENDLIST`.
4. **Ein Pausierender bleibt Zuschauer.** Der Abzweig hält Empfang und Wandlung. Hält er an (Höchstdauer, Budget,
   Rest, Plattenfehler, aus dem Ring gefallen, neue Generation, Ende der Quelle), werden Empfangsplatz und Wandlung
   frei, das Gespeicherte spielt noch ab, dann geht das Gerät mit Hinweis zu Live.
5. **Ordner aus der Umgebung:** `SLOUCHCAT_LIVE_PAUSE_DIR`, Vorgabe `<SLOUCHCAT_CACHE_DIR>/live-pause`. Die
   Verwaltung zeigt ihn nur an. Prüfung beim Start und vor jeder Pause: absolut, nicht `/`, nicht gleich, in
   oder über dem Konfigurationsordner oder einer Bibliothekswurzel (auch nach dem Auflösen von Symlinks),
   beschreibbar. Ordner 0700, je Pause `p-<16 Zufallshex>`, Dateien 0600, Namen nur Zähler. Beim Start löscht der
   Server nur Einträge `p-*`. Nichts in der Datenbank.
6. **Grenzen:** Höchstdauer je Pause (`pauseMinutes`, Vorgabe 30, 0 = aus, bis 240), Budget aller Pausen
   (`pauseBudgetGb`, Vorgabe 10 GiB, 1 bis 2000), 2 GiB frei im Dateisystem, je Konto 4 Pausen, je Player eine.
   Eine abgelehnte Pause antwortet 409 `live_pause_unavailable` mit `reason` (`off`, `full`, `unusable`,
   `limit`); das Bild läuft weiter.
7. **Testbetrieb:** Der Speicher bleibt in der Installation (`sites.txt`: `file internal/live/pause * inside`) und
   läuft wie produktiv.

## Verworfen

| Variante | Grund |
|---|---|
| V2: geteilter Speicher je Empfang (der Ring wächst auf die Platte, gekürzt nach dem ältesten Zeiger) | spart Schreiben bei mehreren Pausen desselben Senders, braucht aber Zählung der Zeiger über Zuschauer, Wandlungen und Generationen und Plattenzugriff im heissen Pfad des Empfangs (K31-N-04); mehr Zustände |
| V3: eine Form für alle (nur rohes TS speichern) | der Browser bräuchte beim Fortsetzen eine eigene Wandlung je Zuschauer (ein ffmpeg je Pause, gegen `maxConversions` und Priorität 4), oder die Apps müssten auf HLS umsteigen |
| Pause-Speicher im Gerät behalten (Paket 7) | Marcos Antwort «Alle Geräte»; das Gerät lud in der Pause weiter, im Browser war die Pause kurz |
| Zweiter Weg nur im Arbeitsspeicher | Marcos Antwort «Pfad»; ein tmpfs auf dem Ordner leistet dasselbe ohne eigenen Code |
| Pfad in der Verwaltung | ein Pfad im Container muss ohnehin eingehängt werden, und ein Pfad aus der Oberfläche könnte auf `/config` oder Medien zeigen (Marcos Antwort «In compose») |
| Vorgabe im Konfigurationsordner (`/config/live-pause`) | `/config` ist «nur lokale Platte» für SQLite und steht in den Sicherungen; der Cache ist neu erzeugbar (Marcos Antwort `/cache/live-pause`) |

## Folgen

- **Platte:** Je Pause schreibt der Server die Datenrate des Senders, im Zustand `behind` liest er ebenso viel
  (bei 8 Mbit/s je rund 1 MB/s, gerechnet). Bei 30 min und 8 Mbit/s belegt eine Pause rund 1,8 GB. Zwei Pausen
  desselben Senders schreiben zweimal. Ein langsamer oder kleiner Ordner macht die Pause früh «voll». Der Rest
  von 2 GiB gilt auch auf einem tmpfs: Ein tmpfs braucht Platz für die Pausen und dazu 2 GiB.
- **Empfang:** Der Empfangsplatz bleibt in der Pause belegt, beim Browser auch die Wandlung. Gehaltene
  Nachbarsender enden mit der Pause.
- **Geräte:** In der Pause lädt kein Gerät. Der Pause-Speicher der Android-Apps (`core/player`, Paket 7), die
  Grenze im getakteten Netz und der Hinweis zum Mobilfunk entfallen. Web und Android steuern die Pause über
  `setLivePause` (Umbau läuft mit Paket 11).
- **Vertrag 1.59.0, additiv:** `setLivePause`, `LivePause`, `LivePauseRequest`, `LiveSettings.pauseMinutes`,
  `pauseBudgetGb`, `pauseStore`, `LiveViewer.paused` und `behindSeconds`, Kopf `X-Slouchcat-Live-Behind`.
- **Server:** neues Paket `server/internal/live/pause` (Speicher), `server/internal/live/pause.go` (Pausen je
  Player), Einstellungen `live.pause_minutes` und `live.pause_budget_gb` ohne Migration, Konfiguration
  `LivePauseDir`.
- **Betrieb:** eine Umgebungsvariable, ein auskommentiertes tmpfs-Beispiel in `deploy/compose.yaml`;
  `docs/INSTALLATION.md` und `deploy/README.md` beschreiben beides.
- Nicht gemessen: Plattendurchsatz bei mehreren Pausen, das Verhalten von hls.js und Media3 an echten Geräten,
  alle Werte aus Entscheid 3 und 6. Offene Annahmen stehen im Konzept, 19.3.

## Nachtrag vom 19. Dezember 2026: Aufnahmen (Konzept 32)

> **Angenommen** am 22. Dezember 2026 mit Marcos Abnahme von dev (Frage 41 im Entscheidungsprotokoll,
> [ADR 0062](0062-fernsehaufnahmen-als-verbraucher-des-empfangs.md)) und gebaut (Konzept 32, Pakete 2 bis 8).

Der Satz im Kontext «Aufnahmen, Aufnahmeplanung, Catch-up und Spulen bleiben ausgeschlossen» gilt für
**Aufnahmen und Aufnahmeplanung** nicht mehr: Marcos Auftrag vom 19. Dezember 2026 hebt den Ausschluss für die
Funktion aus Konzept 32 auf. Catch-up bleibt ausgeschlossen, ebenso das Spulen im laufenden Fernsehen.

Am Pause-Speicher ändert sich nichts. Er bleibt, was dieses ADR beschreibt: Er gehört einem Player und einer
Pause, ist flüchtig, steht nicht in der Datenbank, kommt aus `SLOUCHCAT_LIVE_PAUSE_DIR` und wird beim Start
geleert. Aufnahmen nutzen ihn nicht und bauen ihn nicht um; sie haben einen eigenen Ordner, den der Betreiber in
der Verwaltung festlegt und der nicht gleich, in oder über dem Pause-Ordner liegen darf (Konzept 32, 6.1). Das
Verfahren des Pause-Speichers (Programmtabellen vor dem Einstiegspunkt, Index der Einstiegspunkte, feste Reserve
von 2 GiB, Zugriff über `os.Root`) ist die Vorlage für die Aufnahmedatei.

Das Abspielen einer laufenden Aufnahme (Konzept 32, 11.3) ist kein Ausbau der Pause: Es liest die Datei der
Aufnahme, nie den Pause-Speicher und nie den Ring, und gibt es nur für eine tatsächlich begonnene Aufnahme.
