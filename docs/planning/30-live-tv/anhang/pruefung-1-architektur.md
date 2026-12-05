# Prüfung 1: Architektur, Kernweg, Clients, Netz, Datenmodell

**Datum:** 5. Dezember 2026
**Art:** unabhängige Prüfung, nicht am Konzept beteiligt. Gelesen: README, Auftrag, `01` bis `15`, die
Rohberichte A1, A2, R1 bis R4, `CLAUDE.md`, `deploy/` und die Bytecodes von Media3 1.11.1 (`TsExtractor`,
`MediaCodecRenderer`) aus dem Gradle-Zwischenspeicher. Die Entscheide LTV-001 bis LTV-022 und F-1 bis F-13
werden nicht angefochten; wo ein Entscheid ein verstecktes Risiko schafft, steht es dabei.

**Urteil: ÜBERARBEITEN.** Der Grundgedanke (einmal empfangen, Ring, Start am Vollbild, Durchreichen) ist
richtig und schlanker als der alte Bau. Drei Stellen im Kernweg sind aber so beschrieben, dass sie im Bau
scheitern oder eine neue Architekturentscheidung verlangen, und Stufe 0 prüft genau diese drei nicht.

Zählung: **3 KRITISCH, 9 GEWICHTIG, 18 KLEIN.**

Lesart der Sicherheit: «hoch» = am Quelltext oder an Repo-Dateien nachgeprüft; «mittel» = Fachwissen, nicht
nachgeprüft.

---

## 1. Kritisch

### K-1 Keine Regelung von Uhr und Abstand: der Puffer ist zufällig und läuft weg

- **Wo:** `04` 3.3 (Startbild «mindestens 500 ms hinter dem Kopf»), `05` 5 («Aufholen durch schnelleres
  Abspielen ist nicht vorgesehen»), `06` 2 (Startpuffer 100 bis 250 ms), `13` 1.3 («Die Geräte takten nach PCR
  und PTS des Stroms»), NA-006 und AK-1-2 (vier Stunden ohne Unterbruch).
- **Problem:** Der Server liefert nach dem Schub im Takt der Quelle. Das Gerät spielt mit der Uhr seines
  Tonausgangs (Media3) oder der Systemuhr (MSE) mit 1,0x. Der Vorrat im Gerät ist damit genau das Alter des
  Startbilds: zwischen 0,5 s und einem Vollbildabstand plus 0,5 s, je Wechsel zufällig. Er wird nie
  aufgefüllt. Zwei Folgen:
  1. **Uhrdrift:** Quarze billiger TV-Boxen weichen 20 bis 100 ppm ab. 100 ppm sind 0,36 s je Stunde. Ein
     Vorrat von 0,5 bis 1 s ist nach ein bis drei Stunden leer, dann stockt das Bild. Läuft das Gerät
     langsamer, wächst der Abstand zu Live ohne Grenze. Weder Media3 (Progressive, kein Live-Fenster) noch das
     `video`-Element takten nach PCR. Die Aussage in `13` 1.3 ist für beide Engines falsch. R1 Zeile 19 und 29
     sagt es selbst: VLC holt die Uhr aus der PCR mit Jitter-Ausgleich; «im Client schwer».
  2. **Jitter:** VLC startet Netzströme mit 1000 ms `network-caching` (`13` 1.1, belegt). Das Konzept startet
     im ungünstigen Fall mit 0,5 s und legt nie nach. Xtream über das Internet liefert in TCP-Schüben; ein
     Aussetzer über 0,5 s ist ein Stocken. Das trifft Priorität 3 (Stabilität) direkt.
- **Warum wichtig:** AK-1-2 ist das Tor von Stufe 1. Es fällt erst nach dem ganzen Bau von Stufe 1 auf, weil
  Stufe 0 keinen Dauerlauf hat (`14` 3.2; nur der WASM-Gleichlauf über 30 Minuten). Die Korrektur berührt
  Startbild-Regel, alle drei Spieler und die Zielzahl 0,3 s.
- **Vorschlag:**
  - Eine **Zielverzögerung** je Gerät festlegen (Kandidat 1,0 bis 1,5 s, Stufe 0 misst), als ausdrückliche
    Abwägung gegen NA-001: Das erste Bild darf früh kommen, der Vorrat muss die Zielverzögerung erreichen.
  - Startbild nach **Medienzeit** (PTS/PCR) wählen, nicht nach Ankunft: das neueste Vollbild, dessen Abstand
    zum Kopf mindestens die Zielverzögerung ist, sonst das älteste im Ring.
  - Im Gerät eine **Regelschleife über den Füllstand** des Bands: Abspieltempo 0,99 bis 1,01
    (`ExoPlayer.setPlaybackParameters`, `video.playbackRate`), damit der Vorrat bei der Zielverzögerung bleibt.
    `05` 5 entsprechend ändern; `13` 1.3 berichtigen.
  - Stufe 0: Dauerlauf von mindestens 4 Stunden je Gerät am Wegwerf-Aufbau, mit gemessener Drift.
- **Sicherheit:** hoch für die Mechanik (Vorrat = Alter des Startbilds folgt aus `04` 3.3 und `06` 4.1);
  mittel für die ppm-Werte einzelner Geräte.

### K-2 Brüche im laufenden Strom: Ersatzquelle, Neuverbinden, neue PMT und Überspringen gehen in Media3 und MSE nicht so

- **Wo:** `04` 4 («Die Zuschauer behalten ihre Verbindung; … `discontinuity_indicator`, damit die Spieler ihre
  Uhr neu setzen»), `04` 3.3 (langsamer Zuschauer springt auf das neueste Startbild), `06` 2 (`MODE_SINGLE_PMT`),
  `12` 2 und 3 («Die Spieler bekommen die neue PMT im Strom und stellen sich um»; `EXT-X-DISCONTINUITY`),
  NA-008, F-3.
- **Problem, nachgeprüft am Bytecode von Media3 1.11.1:**
  1. `TsExtractor$PmtReader` entfernt sich ausserhalb von `MODE_HLS` nach der ersten PMT selbst aus
     `tsPayloadReaders` (`SparseArray.remove(pid)`) und ruft `endTracks()`. Eine neue PMT wird **nicht
     gelesen**. Andere PIDs oder ein anderer Codec nach dem Wechsel der Quelle, ein neuer Tonstrom am
     Sendungswechsel: kein Bild oder kein Ton, bis der Spieler neu vorbereitet wird.
  2. `TsExtractor` liest im Anpassungsfeld nur `random_access_indicator` (Maske `0x40`), nicht
     `discontinuity_indicator` (`0x80`). Ein Sprung der PTS nach Ersatzquelle oder Neuverbinden wird nicht als
     Bruch erkannt. Springt die Zeit vorwärts, wartet der Renderer; springt sie rückwärts, rechnet der
     `TimestampAdjuster` mit Überlauf. Das Bild hängt.
  3. Gleicher Zählerstand (`continuity_counter`) wie das vorige Paket derselben PID gilt als Doppel und wird
     verworfen. Trifft das zufällig das erste Paket des Vollbilds nach dem Bruch, fehlt das Vollbild.
  4. «Unverändert durchreichen» und «erstes Paket trägt `discontinuity_indicator`» widersprechen sich: Ein
     volles Nutzpaket hat keinen Platz für ein Anpassungsfeld. Der Server müsste Pakete umschreiben oder eigene
     Pakete einschieben; das ist nirgends beschrieben.
  5. Im Browser braucht eine neue PMT ein neues Init-Segment, ein neuer Codec `changeType()` oder eine neue
     `SourceBuffer`; ein Zeitsprung hinterlässt eine Lücke in `buffered`, an der das `video`-Element stehen
     bleibt. `06` 3 beschreibt nichts davon.
  6. Das Überspringen des langsamen Zuschauers erzeugt denselben Bruch mitten in der Antwort.
- **Warum wichtig:** Ersatzquelle nach 3 s (F-3), Wiederkehr in 3 s (NA-007, AK-1-7) und AK-1-8 sind
  Kernversprechen der Stabilität. Stufe 0 prüft es nicht: `06` 6 Punkt 3 und `13` O-4 nennen es, `14` 3.2
  nicht, und AK-0-4 bindet nur `14` 3.2.
- **Vorschlag:** Eine Regel statt vieler: **Jeder Bruch beendet die HTTP-Antwort.** Wechsel der Quelle, neue
  PMT-Fassung, `EXT-X-DISCONTINUITY`, Neuverbinden mit neuem Zeitbezug, Überspringen eines langsamen
  Zuschauers: Der Server schliesst die Antwort sauber (Kennung im Kopf oder im letzten Block, z. B. ein
  Schlusspaket), das Gerät stellt sofort einen neuen Abruf und bekommt den warmen Start (rund 0,3 s). Kein
  Umschreiben von Paketen, kein `discontinuity_indicator`, keine Annahme über PMT-Wechsel im Spieler; der Satz
  «unverändert» bleibt wahr. NA-008, `04` 4, `12` 2 und 3 und `13` 1.3 anpassen. Zusätzlich in Stufe 0 messen:
  Neustart des Spielers nach Bruch an allen drei Geräten.
- **Sicherheit:** hoch für 1 bis 3 (Bytecode), hoch für 4, mittel für 5.

### K-3 Senderwechsel an Zugängen mit Limit 1 oder 2: abgewiesen oder mindestens 2 s

- **Wo:** `04` 3.5 (Platz erst frei nach Schliessen plus 2 s Karenz), `05` 3 Schritt 3 («Der neue Abruf geht
  hinaus, bevor der alte abgebrochen wird»), `05` 2.2 (bei Limit 1 nichts warm; bei Limit 2 bleibt ein Platz
  frei), `12` 3 (Limit um 1 senken bei Abweisung), LTV-008, LTV-019 (kalt höchstens 0,3 s hinter VLC).
- **Problem:**
  - Ein einzelner Zuschauer auf einem Zugang mit Limit 1 schaltet: Der neue Abruf kommt an, solange der alte
    Strom den Platz hält, oder während der Karenz. Nach `04` 3.5 gibt es keinen warmen Empfänger zu
    verdrängen, keine zweite Quelle, also `409 live_source_full` gegen den eigenen Wechsel. Ob der Server
    stattdessen wartet, steht nirgends.
  - Wartet er die Karenz ab, kostet jeder Wechsel 2 s plus Verbindung. VLC schliesst und öffnet ohne Karenz;
    das relative Ziel «höchstens 0,3 s hinter VLC» ist damit per Bauart verfehlt.
  - Bei Limit 1 und 2 (die üblichen Xtream-Zugänge) gibt es nach `05` 2.2 **nie** einen warmen Sender. Für
    diese Quellen ist jeder Wechsel kalt. Das steht nirgends als Folge von LTV-005.
  - `12` 3: Weist der Anbieter ab, senkt der Server das Limit um 1. Bei Limit 1 wird es 0, die Quelle ist tot,
    bis `user_info` wieder gelesen wird; `07` 4 liest `user_info` aber gerade nach jeder Abweisung, was das
    Limit sofort zurücksetzt. Die häufigste Ursache einer Abweisung ist die Karenz des Anbieters, nicht ein
    falsches Limit.
  - Der Zähler hängt an der Quelle (`04` 3.5 «eine Quelle mit Zugangsdaten»). Derselbe Zugang als Xtream und
    als M3U-Adresse (`get.php?...type=m3u_plus`) oder zweimal angelegt ergibt zwei Zähler und überschreitet
    das Limit.
- **Warum wichtig:** Xtream mit Limit ist ausdrücklich im Auftrag (A, B 4.3). Ohne Regel kann der Bau den
  Wechsel nicht umsetzen; mit der naheliegenden Umsetzung meldet das Gerät «Alle Plätze belegt», wenn ein
  Mensch allein umschaltet.
- **Vorschlag:**
  - **Übergabe des Platzes:** Ein Abruf derselben Gerätesitzung auf denselben Zugang übernimmt den Platz ihres
    bisherigen Stroms. Der Server schliesst den alten Empfänger sofort (falls kein anderer Zuschauer), wartet
    die gemessene Karenz des Anbieters und verbindet dann. Kein 409 gegen sich selbst.
  - Karenz je Zugang aus Stufe 0, Vorgabe 0 s, und nur dann warten, wenn der Anbieter tatsächlich abweist
    (einmal wiederholen nach Karenz statt vorher warten).
  - Ziel für kalte Wechsel an Quellen mit Limit eigens nennen (VLC plus gemessene Karenz) oder offen sagen,
    dass sie das Ziel nicht erreichen.
  - `12` 3 ändern: keine Senkung unter 1, keine Senkung bei der ersten Abweisung innerhalb der Karenz.
  - Zugang erkennen an Host und Benutzer, nicht an der Quelle; `get.php` als Xtream erkennen.
- **Sicherheit:** hoch (Widerspruch aus dem Text).

---

## 2. Gewichtig

### G-1 Vollbild-Erkennung zu knapp beschrieben

- **Wo:** `04` 3.2, FA-016, `14` 5.
- **Problem:** (a) `random_access_indicator` muss auf die Bild-PID beschränkt sein; Muxer setzen ihn auch auf
  Ton- oder PCR-Paketen. (b) Vor der ersten Bildscheibe stehen oft AUD, SPS, PPS und SEI; zusammen mit dem
  PES-Kopf passt das häufig nicht in 184 Byte. Die NAL-Suche muss über Paket- und PES-Grenzen gehen
  (Startcode über zwei Pakete verteilt) und dann auf das Paket mit `payload_unit_start_indicator` zurückgehen.
  «Liest nur den Anfang eines Bildes» lässt beides offen. (c) Nicht-IDR-Vollbilder (SEI recovery point,
  offene GOP, HEVC CRA mit RASL, MPEG-2 ohne `closed_gop`): Die vorausgehenden B-Bilder verweisen auf Bilder vor
  dem Start. Media3 hat dafür `FLAG_ALLOW_NON_IDR_KEYFRAMES`; der Umpacker für MSE muss diese Bilder verwerfen,
  sonst Bildfehler oder Dekodierfehler in Chrome. (d) Verschlüsselte Ströme (`transport_scrambling_control`
  ungleich 0, CA-Deskriptor in der PMT): Die NAL-Suche findet im Zufall falsche Vollbilder.
- **Vorschlag:** `04` 3.2 um diese vier Regeln ergänzen; der TS-Erzeuger in `14` 5 braucht Fälle für
  aufgeteilte Startcodes, grosse SEI, offene GOP und verschlüsselte Pakete; der Assistent meldet
  Verschlüsselung als «nicht unterstützt».

### G-2 Ankunftszeit als Zeitbasis passt nicht zur HLS-Kette und zu schubweisen Quellen

- **Wo:** `04` 3.1 (HLS-Kette «Start mit dem neuesten Segment»), `04` 3.2 (Vollbildabstand «laufend gemessen»,
  Ankunftszeit im Verzeichnis), `04` 3.3 (500 ms hinter dem Kopf), `05` 4.
- **Problem:** Ein HLS-Segment kommt in einem Stück, in Zehntelsekunden, enthält aber 2 bis 10 s Bild. Nach
  Ankunftszeit ist jedes Vollbild darin «0 ms alt»; Ringgrösse, Startbild und Vollbildabstand werden falsch.
  Mit dem neuesten Segment als Start hat das Gerät höchstens eine Segmentdauer Vorrat und steht, wenn das
  nächste Segment etwas später erscheint. HLS-Spieler beginnen deshalb drei Zieldauern vor dem Ende. Dasselbe
  gilt abgeschwächt für Xtream über TCP.
- **Vorschlag:** Zeitbasis im Ring ist die PCR (oder PTS der Bild-PID), Ankunftszeit nur für «Daten bleiben
  aus». HLS-Kette startet zwei Segmente vor dem Ende; der Schub enthält entsprechend mehr. Mit K-1 abstimmen.

### G-3 Stufe 0 prüft die riskantesten Annahmen nicht

- **Wo:** `06` 6 (8 Punkte), `13` 5 (O-1 bis O-14), `14` 3.2 (4 Zeilen), `15` 2 «Kann Entscheide berühren»,
  AK-0-4 («Jede Annahme aus Abschnitt 3.2»).
- **Problem:** Die drei Listen decken sich nicht; nur `14` 3.2 ist Tor. Nicht im Tor: Brüche und neue PMT
  (`06` 6.3, O-4; siehe K-2), Startpuffer über 4 Stunden (O-2; siehe K-1), MP2 im FFmpeg-Zusatz (O-6),
  AC-3 über MSE in Safari und Edge (O-10), `ManagedMediaSource` und installierte PWA (O-11), OPFS ohne HTTPS
  (`06` 6.8), Last des Servers (O-13), Lizenzpflichten (O-14). Ebenso fehlt: Host-Netz-Zusatz mit Caddy und
  Updater (G-4), Verhalten eines Anbieters bei schnellem Auf- und Abbau (G-5).
- **Die drei riskantesten Annahmen** und ob Stufe 0 sie prüft:
  1. Gerät spielt stundenlang mit kleinem, nie nachgefülltem Vorrat ohne Driftregelung (K-1): **nein**.
  2. Brüche im laufenden Strom werden von Media3 und dem eigenen Browserweg verdaut (K-2): **nein**, für Media3
     am Bytecode bereits widerlegt.
  3. WASM-Ton neben MSE-Bild hält Gleichlauf unter 40 ms und Ton 0,2 s nach Bild, auch auf dem iPhone:
     **teilweise** (30 Minuten Chrome/Firefox ja, iPhone und PWA nein).
- **Vorschlag:** Eine einzige Liste der Annahmen in `14` 3.2, die anderen Papiere verweisen darauf; AK-0-4
  bindet alle; K-1, K-2, G-4, G-5 aufnehmen.

### G-4 Der Zusatz «Host-Netz» bricht das HTTPS-Profil und den Updater

- **Wo:** `07` 6.1, LTV-010, `15` 4 «Host-Netz»; Repo: `deploy/Caddyfile` Zeile 21 `reverse_proxy
  slouchcat:8096`, `deploy/compose.yaml` `SLOUCHCAT_UPDATER_URL: http://slouchcat-updater:8099`,
  `deploy/compose.https-only.yaml` (`ports: !reset []`).
- **Problem:** Mit `network_mode: host` hängt der Server nicht mehr im Compose-Netz und nutzt nicht dessen
  Namensdienst. Caddy findet `slouchcat` nicht mehr, der Server findet `slouchcat-updater` nicht mehr. Das
  Profil «nur über Caddy» ist ausgehebelt, weil der Server im Host-Netz auf allen Karten am Port 8096 lauscht
  (auch im IPTV-VLAN). Das HTTPS-Profil ist aber Bedingung für OPFS (Pause im Browser, `06` 3.2) und für
  HTTP/2 beim Wechsel. Multicast und Pause im Browser schliessen sich damit in der Standardaufstellung aus.
  `07` 6.1 nennt nur «Zusammenspiel prüfen».
- **Vorschlag:** Vor Stufe 1 entscheiden und in den Zusatz schreiben: Caddy ebenfalls im Host-Netz mit
  `reverse_proxy 127.0.0.1:8096`, Updater mit Port auf `127.0.0.1` und eigener URL im Zusatz; Server bindet im
  Host-Netz an eine einstellbare Adresse. In Stufe 0 auf dev ausprobieren.
- **Sicherheit:** hoch für Caddy und Updater (Dateien gelesen); Docker-Verhalten im Host-Netz: hoch.

### G-5 Warmhalten erzeugt Verbindungssturm beim Anbieter und Multicast-Last im Heimnetz

- **Wo:** `05` 2 und 3 (kein Warten beim Durchschalten ausser kalt mit Limit; Fokus nach 200 ms), LTV-005
  (ab Werk ein), `04` 3.5 («Ohne Limit ist er unbegrenzt»), `07` 6.2.
- **Problem:** Jeder Tastendruck beim Durchschalten erzeugt bis zu drei neue Warmwünsche; jeder Fokus von
  200 ms in einer Liste einen weiteren. Bei 5 Wechseln je Sekunde (AK-1-6) öffnet und schliesst der Server bis
  zu 15 Verbindungen je Sekunde zum Anbieter. M3U-Adressen ohne erklärtes Limit gelten als unbegrenzt, obwohl
  sie meist ein Xtream-Zugang mit Limit sind. Viele Anbieter sperren bei solchen Mustern die Adresse. Bei
  Multicast tritt der Server je Wunsch einer Gruppe bei; 12 warme Sender sind 100 bis 180 Mbit/s, die bei
  fehlendem IGMP-Snooping im ganzen Heimnetz und im WLAN landen. Die Obergrenze 12 mit «ältester Wunsch
  weicht» lässt bei drei oder mehr Zuschauern die Wünsche einander dauernd verdrängen. Die Entscheidung LTV-005
  ist bindend; die Papiere verschweigen diese Folgen.
- **Vorschlag:** Warmwunsch erst nach Verweilen (z. B. 1 s auf einem Sender oder Fokus), nicht je Tastendruck;
  Obergrenze für neue Verbindungen je Quelle und Sekunde; «Warmhalten» ab Werk aus für HTTP-Quellen ohne
  bekanntes Limit (der Assistent schlägt es vor), für Xtream und Multicast an; Warnung im Assistenten, wenn die
  Multicast-Karte die Karte des Heimnetzes ist. Gerechte Verteilung der 12 Plätze je Zuschauer statt «ältester
  Wunsch».

### G-6 Test und dev verbrauchen die Plätze des produktiven Zugangs

- **Wo:** `11` S-50 (Empfang gilt im Testbetrieb als «liest nur»), `07` 4 («Im Testbetrieb gelten sie als
  liest nur»), `15` 3 (test wird aus produktiv aufgefrischt), `docs/dev/UMGEBUNGEN.md`.
- **Problem:** `refresh.sh` kopiert produktiv samt Quellen und Zugangsdaten nach test; dev läuft mit
  `--keep-data`. Jede Instanz hat ihren eigenen Platzzähler. Schaut jemand auf test, während die Familie auf
  produktiv schaut, überschreiten die Instanzen zusammen das Limit; das Versprechen FA-020 «nie mehr als das
  Limit» gilt nur je Instanz. Folge: Abweisung auf produktiv oder Sperre des Zugangs beim Anbieter.
- **Vorschlag:** Regel 13 sinngemäss: Im Testbetrieb belegt Live-TV keine Plätze bei Quellen mit Limit
  (Empfang nur aus Multicast und Quellen ohne Limit, oder Live-TV-Hauptschalter beim Auffrischen aus). Als
  Zeile in `sandboxguard/sites.txt` mit Test, nicht als «liest nur».
- **Sicherheit:** mittel (die Regel 13 erfasst nur Methoden, nicht Plätze; die Folge ist aber zwingend).

### G-7 Datenmodell: fehlende Daten und offene Wettläufe

- **Wo:** `10` 2 und 4, `07` 3 und 6.3, F-11.
- **Fehlt:**
  - Gewählte Gruppen je Quelle («Neue Sender gewählter Gruppen kommen dazu», F-11): keine Spalte, keine
    Tabelle (`live_source_groups`).
  - Vorschläge zum Zusammenlegen aus der täglichen Aktualisierung (`07` 3 «oder ein Vorschlag zum
    Zusammenlegen»): kein Speicherort und keine Operation zum Bestätigen ausserhalb des Assistenten.
  - Ruhende Einträge mit neuem Ziel («3 neue Ziele bestätigen», `07` 6.3): keine Operation.
  - Zugang als eigene Einheit für den Platzzähler (K-3).
  - Tonspur: `06` 1 legt fest «Der Merker liegt im Gerät», `10` hat `live_profile_state.audio_prefs` und
    `PUT /live/channels/{id}/audio`, `11` 3 nennt die Tonspur je Profil. Widerspruch.
  - Wann `last_channel_id` geschrieben wird, obwohl der Abruf nie schreibt (NA-004).
- **Wettläufe:** Aktualisierung im Hintergrund gegen Zusammenlegen von Hand (verlorene Änderung); Löschen
  einer Quelle mit laufenden Empfängern und belegten Plätzen (was passiert mit den Zuschauern?); zwei Entwürfe
  für dieselbe Adresse, beide gespeichert (doppelte Quelle).
- **Vorschlag:** Tabelle und Operationen ergänzen; eine Sperre je Quelle für Aktualisierung und Bearbeitung;
  Löschen beendet zuerst Empfänger und Zuschauer (Meldung wie bei Ausfall); `commit` weist eine Quelle mit
  gleichem Zugang ab; Tonspur an einem Ort festlegen.

### G-8 Die Wechselmechanik im Spieler ist nicht festgelegt

- **Wo:** `06` 2 («`setMediaSource` und `prepare` auf demselben Spieler»; «Ob `setMediaSource` den Decoder ohne
  das behält, ist nicht belegt»), `06` 3 (nichts zum Wechsel in MSE), F-10, FA-036.
- **Problem:** In Media3 1.11.1 ruft `MediaCodecRenderer.onDisabled` `flushOrReleaseCodec`, `onReset`
  `releaseCodec`. Ob ein Ersetzen der Quelle die Renderer nur deaktiviert oder zurücksetzt, entscheidet über
  0 oder 50 bis 300 ms je Wechsel; der übliche Weg zur Wiederverwendung ist ein Übergang in der Wiedergabeliste,
  nicht `setMediaSource`. Im Browser ist offen, ob je Wechsel eine neue `MediaSource` entsteht (neue Adresse am
  `video`-Element, das alte Bild verschwindet, F-10 gebrochen) oder dieselbe `SourceBuffer` mit `abort()`,
  `remove()`, `timestampOffset` und `changeType()` weiterläuft. Beides sind Architekturentscheide mit direkter
  Wirkung auf Priorität 1.
- **Vorschlag:** Beide Varianten je Plattform in Stufe 0 messen und das Ergebnis als Regel in `06` schreiben;
  für das stehende Bild im Browser eine Lösung festlegen (letztes Bild in ein `canvas` kopieren und überlagern).

### G-9 Wächter, Lebenszeichen und Ende des Empfängers widersprechen sich

- **Wo:** F-3 und NA-009 («Nach 15 s ohne Daten beendet ein Wächter den Abruf»), `06` 1.2 (Wächter misst
  ankommende Bytes; neuer Abruf nach 15 s), `12` 2 (Server sendet während einer Störung alle 2 s ein
  Nullpaket; Wächter nur bei «15 s ohne ein Byte»; Empfänger endet nach 5 min), `04` 4 (`gestört → aus`, sobald
  kein Zuschauer), `12` 6 (Nachlauf 60 s).
- **Problem:** Mit dem Lebenszeichen greift der Wächter bei einem Ausfall der Quelle nie. Ein Gerät, das vor
  einem gestörten Sender wartet, hält ewig eine Verbindung, und der Server verbindet alle 5 s neu; bei einer
  Quelle mit Limit bleibt der Platz belegt. Drei verschiedene Enden des Empfängers (sofort, 60 s, 5 min).
  «10 s ohne Daten» im Gerät setzt voraus, dass der Leser Nullpakete erkennt; das steht nur in `12`.
- **Vorschlag:** Eine Tabelle in `12`, auf die `04`, `06` und `03` verweisen: was zählt als Daten (Nutzpakete
  ohne PID `0x1FFF`), wann der Wächter greift, wann der Empfänger endet (z. B. 5 min Störung, dann Ende und
  Meldung am Gerät), was mit dem Platz geschieht.

---

## 3. Klein

| Nr. | Wo | Befund | Vorschlag |
|---|---|---|---|
| L-1 | `04` 3.3, `05` 3, `06` 2 | HTTP/2 beim schnellen Durchschalten: Bytes eines abgebrochenen Schubs liegen schon im Sendepuffer des Kerns und kommen vor dem neuen Schub an (Warten am Kopf der Leitung). Getrennte Verbindungen haben das nicht. Die Reserveverbindung ohne TLS spart im Heimnetz rund 1 ms und ist Ballast. | HTTP/2 nicht als überlegen setzen; Messung in `14` 3.2 entscheidet. Reserveverbindung streichen, ausser Stufe 0 zeigt einen Nutzen. |
| L-2 | `04` 3.2, F-9, `04` 9 | 16 MB reichen bei 20 Mbit/s für 6,4 s; bei langen Vollbildabständen liegt kein Vollbild im Ring. 32 Empfänger mal 16 MB sind 512 MB, mit Go-Speicherbereinigung ein Mehrfaches; «unter 300 MB» gilt nur für 18. | Ring als fester Block je Sender vorab belegen (keine Paket-Slices); Regel für «kein Vollbild im Ring» (wie kalter Start). |
| L-3 | `04` 3.1, `07` 5 | MPTS (mehrere Programme in einer Gruppe, `#EXTVLCOPT:program=`), Pakete zu 192 oder 204 Byte und Verlust der Synchronisation mitten im Strom sind nicht behandelt. | Programmwahl je Eintrag; 192/204 erkennen und kürzen oder ablehnen; Neusynchronisation beschreiben. |
| L-4 | `06` 3, `14` 5 | PTS-Überlauf nach rund 26,5 h trifft einen 4-Stunden-Lauf mit rund 15 % Wahrscheinlichkeit; der eigene TS-Leser im Browser muss ihn rechnen. | Fall im TS-Erzeuger und im Browser-Test. |
| L-5 | `04` 3.3 | «sonst das vorletzte»: Beim kalten Start gibt es nur ein Vollbild. | Kalten Start eigens regeln (erstes Vollbild, Ton folgt). |
| L-6 | LTV-017, `09` 2.2 | Die Stichprobe prüft fünf Sender; LTV-017 setzt voraus, dass der Server die Formate «jedes Senders» kennt. Ungeprüfte Sender gelten als spielbar und scheitern beim Durchschalten im Browser. | Formate aller Sender im Hintergrund nachprüfen (Multicast, Quellen ohne Limit), sonst beim ersten Warmhalten. |
| L-7 | `11` S-30 | Höchstens zwei Ströme je Sitzung; beim schnellen Durchschalten kommt der Abbruch oft nach dem neuen Abruf an. | Beim dritten Abruf den ältesten schliessen statt abweisen. |
| L-8 | `12` 3, F-4 | «Schaust du noch?»: Keine Operation meldet dem Server eine Bedienung; er schliesst nach 4 h 5 min auch bei einem aktiven Zuschauer. Widerspricht NA-006 an Quellen mit Limit. | Antwort als Operation oder als neuer Abruf mit Kennzeichen. |
| L-9 | `10` 3 | `live-epg.db` ohne Migrationen ist eine Ausnahme von Regel 5 und braucht Nennung im ADR. | Ausnahme benennen. |
| L-10 | `10` 1, `15` 1 | «rund 40 Operationen»: gezählt sind rund 52. «höchstens fünf Kandidaten» bei vier Stufen mit Produkt. | Zahlen berichtigen. |
| L-11 | `08` 13, F-5 | «Auf einer Verbindung mit Volumengrenze lädt das Gerät nur das Sichtbare» setzt Erkennung voraus, die F-5 für unnötig erklärt. `12` 3 «Senderliste aus dem Zwischenspeicher» gegen `08` 13 «nicht dauerhaft». | Angleichen. |
| L-12 | `11` S-51 | Im Host-Netz lauscht der Server auf allen Karten, auch im IPTV-VLAN des Anbieters. | Bindeadresse einstellbar, Vorgabe Heimnetz. |
| L-13 | `07` 7 | Die öffentliche Adresse läuft laut Betriebsnotizen über den Proxy eines Inhaltsverteilers. Dessen Bedingungen für Videoverkehr und Pufferung sind nicht benannt. | Ausdrücklich prüfen; sonst eigener Name ohne Proxy für Live-TV. |
| L-14 | `07` 4 | Xtream nennt in `user_info` die erlaubten Ausgabeformate; `.ts` kann gesperrt sein. | Feld lesen; sonst Meldung im Assistenten. |
| L-15 | `04` 4, F-3 | Rückkehr zur ersten Quelle nach Ausfall und Wechsel zur Ersatzquelle ist nicht geregelt; ebenso, ob die erste Quelle weiter versucht wird (Platz). | Regel ergänzen. |
| L-16 | `02` 2.1 | «steht in Abschnitt 4 zur Bestätigung»: `02` hat keinen Abschnitt 4; die Frage zur Sitzung statt Token fehlt in der Liste der offenen Punkte. README «Interview läuft», nennt drei Papiere und zwei Rohberichte. | Nachführen. |
| L-17 | Auftrag 20, LTV-020, B 4.3, B 14 | Sequenzdiagramme fehlen für kalten Start, Ersatzquelle, vollen Zugang, Assistent und Erkennung der Karte. LTV-020 verspricht, festzuhalten, was Fire TV später bräuchte; das steht nirgends. «Im Rahmen der Nutzungsbedingungen» (B 4.3) und Energieverbrauch (B 14) sind nicht behandelt. | Ergänzen. |
| L-18 | `07` 3 | Die Regel für umbenannte Einträge (Festlegung des Koordinators) ist zusätzliche Logik mit Fehlzuordnungen bei Anbietern, die Ports oder Pfade neu vergeben. | Streichen oder nur als Vorschlag zur Bestätigung. |

---

## 4. Antworten auf die gestellten Fragen in Kürze

1. **Kernweg:** Tragfähig, mit K-1, K-2, G-1, G-2. Nicht behandelt: Uhrdrift, PMT-Wechsel in Media3,
   `discontinuity_indicator` in Media3, offene GOP im Umpacker, verschlüsselte Ströme, MPTS, 192/204 Byte,
   PTS-Überlauf im Browser, Ankunftszeit als Zeitbasis, HOL bei HTTP/2. Nullpakete als Lebenszeichen sind für
   die Spieler unschädlich, setzen aber den Wächter ausser Kraft (G-9).
2. **0,3 s warm:** Im Kabelnetz mit gleichem Codec plausibel für TV-App und Handy, wenn der Decoder bleibt.
   Der wahrscheinlichste Bruch ist das Neuanlegen des Decoders auf TV-Boxen (50 bis 300 ms) und, im Browser,
   der Start von MSE samt Umpacken und Ton aus WASM. Ein Vorrat nach K-1 verlängert die Zeit bis zum Bild
   nicht zwingend. Warmhalten und Limit sind nicht stimmig: Bei Limit 1 und 2 gibt es nie warme Sender (K-3).
3. **Clients:** Media3 machbar; offen sind Wiederverwendung des Decoders (G-8), Brüche (K-2) und Drift (K-1).
   FFmpeg-Tondecoder: bekannter Weg. Browser: machbar, aber mit vier eigenen Bauteilen (Leser, Umpacker, WASM,
   Regelschleife) das grösste Risiko; Pause im Browser braucht HTTPS, das mit dem Host-Netz kollidiert (G-4).
4. **Quellen und Netz:** Erkennung der Karte über Beitritt je Karte mit `IP_MULTICAST_ALL=0` ist plausibel.
   Nicht wie geschrieben: Host-Netz mit Caddy und Updater (G-4), Multicast-Last im Heimnetz (G-5), Zählung je
   Quelle statt je Zugang (K-3), Ankunftszeit bei der HLS-Kette (G-2).
5. **Datenmodell:** G-7.
6. **Fehler und Betrieb:** G-9, G-6, L-8, L-15.
7. **Widersprüche:** K-2 (`12` 3 gegen `06` 2), K-1 (`13` 1.3 gegen `05` 5), G-3, G-7 (Tonspur), G-9, L-10,
   L-11, L-16.
8. **Regeln und Auftrag 20:** Regel 13 verfehlt die Plätze (G-6); Regel 5 braucht eine Ausnahme (L-9); Regel 2
   und 3 sind eingehalten; Auftrag 20: L-17.
9. **Zu viel:** Reserveverbindung (L-1), Überspringen des langsamen Zuschauers (durch Schliessen ersetzen, K-2),
   Umbenennungs-Regel (L-18). **Zu wenig:** Driftregelung (K-1), Bruchregel (K-2), Übergabe des Platzes (K-3),
   Wechselmechanik je Spieler (G-8), Zeitbasis (G-2), Host-Netz-Aufstellung (G-4).

## 5. Offene Fragen ohne Wertung

- Spielt Chrome oder Firefox MPEG-1 Layer II in fMP4 über MSE (`mp4a.6B`)? Dann entfiele WASM für MP2.
- Wie verhält sich der eingesetzte Xtream-Anbieter bei 2 bis 15 Verbindungsaufbauten je Sekunde?
- Begrenzt der Zugangsanbieter von Marcos Multicast die Zahl gleichzeitiger Gruppen je Anschluss? Das
  begrenzt das Warmhalten bei Multicast.
- Behält `ExoPlayer` bei `setMediaSource` mit `resetPosition` die Renderer aktiv oder setzt er sie zurück?
  (Hinweis: `onReset` gibt den Decoder frei.)
