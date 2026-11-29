# Testströme für Live-TV (`task testdata:live`)

Erzeugt die Testströme Q-A bis Q-P aus Konzept 28 (`docs/planning/28-live-tv/17-test-und-abnahme.md`,
Abschnitt 2.2) als MPEG-TS-Schleifen für den Quellen-Simulator (`server/internal/live/livetest`,
`task live:sim`) und schreibt die M3U-Korpora daneben. Alles landet in `testdata/media/live/`
(per `.gitignore` ausgeschlossen, rund 230 MB Ströme und 70 MB Korpora). Eingecheckt sind nur das
Skript und die Prüfliste `expected.txt`.

Bild und Ton stammen aus den ffmpeg-Quellen `testsrc2` und `sine`: im Bild eingebrannt die Kennung
des Stroms, eine laufende Uhr (Millisekunden) und ein Bildzähler, im Ton ein kurzer Piepton je
Sekunde. Die DVB-Untertitel von Q-J kommen aus `../make-pgs.py`. Jede Bildgruppe hat eine feste
Länge (Szenenwechsel-Erkennung aus); H.264 läuft mit konstanter Bitrate (Füll-NAL), MPEG-2 mit
offenen Bildgruppen wie im Rundfunk. Je Tonframe ein PES, wie DVB es sendet.

```bash
task testdata:live                  # alle Ströme, rund 20 s mit 24 Kernen
FORCE=1 task testdata:live          # neu erzeugen
ONLY="q-b q-k" task testdata:live   # nur diese
UPDATE_EXPECTED=1 FORCE=1 task testdata:live   # expected.txt neu schreiben (nach Prüfung!)
```

Voraussetzung: ffmpeg mit `libx264`, `libx265`, `mpeg2video`, `aac`, `mp2`, `ac3`, `eac3`, `dvbsub`
und für die Einblendung `drawtext` mit einer Schrift (Standard DejaVu Sans Mono Bold, sonst `FONT=`);
ohne `drawtext` entstehen die Ströme ohne Uhr und mit einer Warnung. Für die Korpora `go`.

| Datei | Bild | Ton | Bildgruppe | Bitrate | Schleife |
|---|---|---|---|---|---|
| `q-a.ts` | H.264 1080p25 | AAC | 1 s | 8 Mbit/s | 12 s |
| `q-b.ts` | H.264 1080p25 | AAC | 2 s | 8 Mbit/s | 12 s |
| `q-c.ts` | H.264 1080p25 | AAC | 4 s | 8 Mbit/s | 12 s |
| `q-d.ts` | H.264 1080p25 | AAC | 10 s | 8 Mbit/s | 20 s |
| `q-e.ts` | H.264 1080i50 (oberes Halbbild zuerst) | MP2 | 1 s | 10 Mbit/s | 12 s |
| `q-f.ts` | MPEG-2 576i50, 16:9 | MP2 | 12 Bilder (0,48 s; 0,5 s wären 12,5 Bilder) | 4 Mbit/s | 12 s |
| `q-g.ts` | HEVC 2160p50 | E-AC-3 | 2 s | 20 Mbit/s | 6 s (4K kodiert langsam) |
| `q-h.ts` | H.264 720p50 | AC-3 (`deu`), AAC (`eng`) | 2 s | 5 Mbit/s | 12 s |
| `q-i.ts` | H.264 720p25 | AAC (`deu`), MP2 (`eng`), AC-3 (`fra`) | 2 s | 6 Mbit/s | 12 s |
| `q-j.ts` | H.264 576p25, 16:9 | AAC (`deu`) | 2 s | 3 Mbit/s | 12 s, DVB-Untertitel `deu` und `eng` |
| `q-k.ts` | H.264 720p25 | keiner | 2 s | 2 Mbit/s | 12 s |
| `q-l-720.ts`, `q-l-1080.ts` | H.264 720p25 bzw. 1080p25 | MP2 bzw. AAC | 2 s | 5 bzw. 8 Mbit/s | 12 s; der Simulator wechselt auf Befehl (`switch`) |
| `q-m.ts` | wie Q-B, Zeitstempel ab 26,5 h (43 s vor dem 33-Bit-Überlauf) | AAC | 2 s | 8 Mbit/s | 12 s |
| `q-n.ts`, `q-o.ts`, `q-p.ts` | wie Q-B | AAC | 6, 8, 12 s | 8 Mbit/s | 12, 24, 24 s |
| `m3u/<korpus>.m3u` | die M3U-Korpora des Simulators mit Adressen auf `http://127.0.0.1:8190` (`CORPUS_BASE=` ändert sie) | | | | |

Am Ende prüft das Skript jede Datei mit ffprobe gegen `expected.txt` (Codec, Grösse, Bildrate,
Halbbildfolge, Abstand der Keyframes, Tonspuren mit Sprache, Untertitel, Dauer) und bricht bei einer
Abweichung ab. Die Werte stammen von ffmpeg 6.1.1; ein anderes ffmpeg kann Kleinigkeiten anders
melden (etwa die Halbbildfolge von HEVC): dann die Ströme ansehen und `UPDATE_EXPECTED=1` setzen.
Der Go-Test `TestGeneratedStreams` (`task server:test:livetest`) liest dieselbe Liste und prüft
Schleifenlänge und Keyframe-Abstand, so wie der Simulator sie sieht; ohne erzeugte Ströme überspringt
er sich mit Hinweis.
