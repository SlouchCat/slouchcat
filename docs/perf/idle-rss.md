# Ruhe-RSS des leeren Containers (Messung vom 2. Dezember 2026)

Das Tor «Ruhe-RSS < 80 MB» (`deploy/scripts/measure-healthy.sh`, 3 s nach healthy, leerer Container,
`--network none`) streute bei gleichem Servercode zwischen 60 und 95 MB (PR #264: 77,4 MB, main
Lauf 46957027908: 94,6 MB). Gestreut hat nur `RssAnon` (27 bis 62 MB), `RssFile` blieb bei 34 bis 35 MB.

## Befund

- Kein Hintergrundjob und keine Live-TV-Arbeit läuft im Messfenster. Alle geplanten Läufe beim Start
  (`jobs.prune`, `livetv.*`, `wishes.*` …) enden in 15 ms mit Laufzeiten von 40 µs bis 0,9 ms; «listening»
  steht bei 1,35 s.
- Die Ursache ist kurzlebiger Müll des Starts, den die Go-Laufzeit erst nach Sekunden dem Betriebssystem
  zurückgibt (`GODEBUG=gctrace=1`, `smaps_rollup` bei 1, 2, 3, 5, 8, 15, 30 s):
  - `goose.NewProvider` parst alle 101 eingebetteten Migrationen parallel (errgroup) und holt je Lauf
    (und für jede verschachtelte Prüfung `endsWithSemicolon`) einen 4-MiB-Puffer aus einem `sync.Pool`.
    Heap-Profil (`alloc_space`): 24 MB in `sqlparser.init.func1`. Der Pool wird bei jedem GC geleert.
  - `gen.GetSpec()` in `api.NewHandler` parst den OpenAPI-Vertrag für die Routentabellen: 12 MB
    kurzlebige Zuteilungen (`kin-openapi`).
  - Spitze des Heaps 41 bis 52 MB bei 1,28 s, danach fällt die Live-Grösse auf 8 bis 12 MB. Der Hintergrund-Scavenger gibt
    die Seiten in zufälligem Tempo frei: Bei einem Lauf war `RssAnon` bei 8 s von 52 auf 41 MB gefallen,
    bei einem anderen noch bei 15 s bei 53 MB. Wer bei 3 s nach healthy misst, trifft mal vor, mal nach
    dem Freigeben. Das ist die Streuung.
- Eine Änderung der Migrationsphase allein (GC aus während `migrate`) senkte die Heap-Spitze von 41 auf
  33 MB, aber nicht den RSS bei 3 s; verworfen.

## Änderung

`debug.FreeOSMemory()` einmal nach «listening» in `serveUntilSignal` (`server/cmd/slouchcat/main.go`): ein GC
und das sofortige Zurückgeben. Kosten: geschätzt wenige Millisekunden (nicht gemessen), einmal je Start; der
Server bedient Anfragen dabei schon, weil `srv.Serve` vorher in einer eigenen Goroutine läuft.

## Messung (lokal, Image aus demselben Stand, 8 Läufe je Variante, `measure-healthy.sh`)

| Variante | Ruhe-RSS | RssAnon |
|---|---|---|
| vorher | 69,2 bis 83,6 MB (Mittel ca. 79) | 37 bis 52 MB |
| nachher | 58,4 bis 60,6 MB | 27,4 bis 28,6 MB |

Der Rest (RssFile 33 MB, RssAnon 28 MB) ist der Dauerzustand des leeren Servers.

Auf dem CI-Läufer (PR #266, Lauf 46966899367): 59,5 MB, `RssAnon` 26,3 MB.
