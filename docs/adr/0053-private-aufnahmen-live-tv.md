# ADR 0053: Private Aufnahmen von Live-TV: Abzweig am Verteiler, Originalqualität, Speicherort «Aufnahmen»

- Status: **angenommen (1. Dezember 2026, Stufe 5)**, auf Grund der Baufreigabe der Stufen 0 bis 6 (dritter
  Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`). Der Zuschnitt folgt
  `docs/planning/28-live-tv/18-umsetzungsplan.md` (Stufe 5) ohne alles aus Stufe 6 (keine Regeln, kein «behalte N»,
  kein Folgengedächtnis).
- Nachtrag: 1. Dezember 2026, Marcos Antworten auf die Widersprüche der Stufe 5 (achter Nachtrag zu Frage 37;
  Abschnitt «Nachtrag» am Schluss)
- Quelle: Konzept `docs/planning/28-live-tv/` (`11-dvr.md` ganz; `04-architektur.md` T-1, T-2, T-8, T-16, T-17, T-19,
  T-25, T-29, 8.1, 14.8; `07-datenmodell.md` 1.4, 3.1, 3.8 bis 3.11, 4.3, 4.4, 5.1a, 10.1 bis 10.6, 11.2;
  `08-api.md` 2.4, 2.10 bis 2.12, 3.4, 3.5, 3.8; `12-sicherheit.md` A-12, SM-32 bis SM-37, SM-45, SM-46, SM-56, SM-57;
  `14-oberflaeche.md` LS-08 bis LS-14, LD-01 bis LD-11; `15-administration.md` LA-01, LA-12, LA-14, LA-16, LA-21 bis
  LA-28; `17-test-und-abnahme.md` 8.1); Marcos Antworten vom 28. November 2026 in `20-offene-entscheidungen.md`:
  E-28-07, -22, -37, -39 bis -51, -62, -63 und NF-3, NF-4, NF-5
- Grundlage: ADR 0046 (Live-TV als eigener Bereich), ADR 0047 (Empfang, Verteilung, Sitzungen), ADR 0048
  (Eindämmung), ADR 0050 (Empfang und Rangfolge), ADR 0052 (Timeshift, Speicherort mit Marker), ADR 0057
  (Testbetrieb)
- Harte Regeln: 2 (`live_recordings*` nur über `liveq` in `internal/live`), 3 (keine neue FFmpeg-Stelle ausserhalb
  der Hülle: Aufnahmen schreiben das Original, die Umwandlung beim Abspielen läuft in der Hülle), 4 (jede Datei
  relativ zur geöffneten Wurzel), 10 (Logzeilen nur mit Aufnahme-Kennung, Bytes und Grund), 11 (nur private
  Aufnahmen: keine Übernahme in die Bibliothek, kein Teilen, kein Download, kein Catch-up), 12 (der Client entscheidet
  nichts, er liest `actions`), 13 (Schreiben und Löschen im Ort «Aufnahmen» ist eine Wirkung im Medienordner)

## Kontext

Bis Stufe 4 konnte ein Zuschauer nur sehen, was gerade läuft, und im eigenen Puffer zurückspulen. Marco hat entschieden,
dass Profile Sendungen privat aufnehmen (sofort, aus dem Programm oder mit Sender und Zeit), dass jedes Konto ein
Kontingent hat (E-28-39), dass eine laufende Aufnahme über das Kontingent zu Ende läuft und erst die nächste abgelehnt
wird (E-28-46 (a)), dass es ab Werk keine Höchstzahl gleichzeitiger Aufnahmen gibt (E-28-49 (B)), dass beim Wechsel
des Speicherorts gilt: «alter Ort bleibt lesend eingetragen, bis er leer ist» (E-28-51 (A), Variante (A) in `20`),
dass das Hauptprofil die Aufnahmen eines Profils mit Altersgrenze sieht und löscht (E-28-07, E-28-43 (B)) und dass der
Ersatz einer PIN durch das Hauptprofil die Profilwahl beendet (E-28-63 (b), NF-5). Dass der Server nie auf einen
anderen Ort ausweicht, ist keine Antwort von Marco, sondern die Regel des Konzepts (`04` T-25, `11` 10.3).

## Entscheid

1. **Abzweig am Verteiler, Originalqualität:** Eine Aufnahme ist ein Abnehmer wie ein Zuschauer (Haltegrund
   «Aufnahme», T-2): sie hält ihren Sender sofort und ohne Staffelung, verdrängt nie eine laufende Wiedergabe oder
   Aufnahme und liest mit einem eigenen Leser am Ring. Geschrieben werden die TS-Pakete unverändert in Teilen
   `<ulid>/<seq:06>.ts` mit Index `.idx` (0700/0600); ein neuer Teil nur bei Beginn, neuem Zeitabschnitt, Quellwechsel,
   Neustart oder nach einer Speicherlücke. `fdatasync` alle 10 Sekunden und am Teilende, der Stand geht ausserhalb
   jeder Transaktion in die Datenbank. Rückstau höchstens min(64 MiB, 60 s), ein Mindestteil von 16 MiB je Aufnahme
   gegen das Byte-Budget; ein überholter Schreiber bekommt eine Lücke `disk_too_slow`.
2. **Teile und Lücken:** Jede Zeit ohne Daten ist eine Lücke mit Zeit und Grund (elf Gründe aus `07` 3.9). Beim Start
   repariert der Server offene Teile (Index aus dem TS, Länge auf die Wirklichkeit, höchstens 30 Sekunden) und schreibt
   eine laufende Aufnahme mit der Lücke `server_not_running` weiter. Eine Sofortaufnahme beginnt mit dem ersten
   Keyframe an der Live-Kante; die Zeit bis dahin ist keine Lücke (Auslegung der Bau-Session, damit eine vom Profil
   gestoppte Sofortaufnahme mit Daten «fertig» ist, `11` 3.6).
3. **Planer im Dienst, keine Jobart:** ein Zeitgeber im Aufnahmedienst (`live/dvr`) mit monotoner Uhr gegen Wanduhr,
   Aufwärmzeit, Reservierung 2 Minuten vor dem Schreibbeginn (Z-5), `rev` und bedingten Übergängen (RD-14, RD-15).
   Aufnahmen laufen ohne Anmeldung. Nur Aufbewahrung (`livetv.dvr.retention`) und Löschen (`livetv.dvr.purge`) sind
   Jobarten (Z-18); eine Pause der Jobs hält keine Aufnahme an.
4. **Speicherort «Aufnahmen» mit Marker, ohne Ausweichen** (`live_storage` Rolle `recordings`, `11` 10): ab Werk
   kein Ort (Z-3); der Administrator wählt einen eingehängten, beschreibbaren Ordner, nie eine Medienwurzel, nie
   `/config`. Marker `.slouchcat-live-store`, Typ, Gerätenummer, Schreibprobe, Reserve max(20 GB, 5 %), Grenze
   «insgesamt höchstens» frei. Fehlt der Ort, bekommt eine laufende Aufnahme eine Lücke und eine fällige schlägt fehl
   (`storage_missing`, Z-24); geschrieben wird nirgends sonst hin. Ein Wechsel schreibt Neues an den neuen Ort, der
   alte bleibt `read_only`, bis keine Aufnahme mehr auf ihn zeigt. Verwaiste Dateien werden nur gezählt und nur auf
   Befehl mit der genannten Zahl gelöscht. Die Bibliothek lehnt jeden Ort «Aufnahmen» und alles darunter und darüber
   als Wurzel ab (AK-L-148).
5. **Kontingent 20 GB je Konto** (`default_quota_bytes`, je Konto und Einladung änderbar): geprüft im bedingten
   Startübergang; eine laufende Aufnahme läuft über das Kontingent zu Ende, die nächste wird abgelehnt (`quota_full`)
   und dem Profil und dem Hauptprofil gemeldet; gelöscht wird dafür nichts (E-4). Die Höchstzahl gleichzeitiger
   Aufnahmen ist ab Werk leer; erreicht, startet die nächste nicht (`server_busy`), eine laufende endet nie.
6. **Löschen nur nach Frist des Profils:** Aufbewahrung je Planung (7, 14, 30, 90 Tage oder «bis ich lösche»),
   «behalten» schützt; laufende, wartende und gerade abgespielte Aufnahmen bleiben. Gelöscht wird über `deleting` und
   `livetv.dvr.purge` Datei für Datei unter dem Marker; eine gelöschte Aufnahme beendet ihre Wiedergaben (410).
7. **Einsicht des Hauptprofils mit A-12:** Eine Aufnahme sieht ihr Profil; das Hauptprofil sieht, misst und löscht die
   Aufnahmen eines Profils seines Kontos mit Altersgrenze, auch ohne eigenes «Live-TV» (A-12), spielt sie nur mit
   eigenem «Live-TV» und sieht deren Termine nur lesend. Jede andere Anfrage ist dasselbe 404 wie für eine
   unbekannte Aufnahme. Das gelöschte Profil bekommt den Eintrag `live_recording_deleted` in seiner Glocke.
8. **Recht «Aufnahmen» und PIN-Ersatz:** `can_live_record` auf Konto, Profil und Einladung, wirksam nur mit
   «Live-TV», Werkseinstellung wie «Live-TV» (RD-05). Entzug lässt Termine ruhen und beendet eine laufende Aufnahme.
   Ersetzt oder entfernt das Hauptprofil die PIN eines Profils ohne Altersgrenze, endet dessen Profilwahl in allen
   Sitzungen (nicht die Anmeldung), seine Live-Wiedergabe endet (`revoked`, Z-21, Z-22), und es bekommt
   `profile_pin_changed`.
9. **Spuren ausserhalb des TS** (U-16): Untertitel-Listen einer HLS-Quelle werden erkannt und ehrlich als «nicht
   aufgenommen» angezeigt (`outOfStreamTracks`); eine eigene Tonliste lehnt der Empfänger schon ab (X-7).
10. **Testbetrieb (Z-2, ADR 0057):** einziger Kandidat `<cache>/live/recordings`; ein anderer Ordner 409 `sandbox`;
    der Purge an einem Ort ausserhalb des Caches endet «übersprungen», verwaiste Dateien ausserhalb nie.
11. **Betrieb:** Beim Signal hält zuerst der Planer an, dann schliessen die Schreiber ihre Teile parallel zum Warten
    auf die Anfragen; die Aufnahmen bleiben `recording` und laufen nach dem Start mit Lücke weiter. Auf den Planer
    wartet der Server vor den Strömen und danach je höchstens 2 Sekunden (Auslegung der Bau-Session); eine Aktion,
    die dann noch hängt, trifft auf die geschlossene Datenbank und schreibt nur ins Protokoll. Die Compose-Datei
    gibt 30 Sekunden (`stop_grace_period`), `compose.live.yaml` bindet `RECORDINGS_DIR` schreibbar als `/recordings`
    ein. Ein Update fragt, solange Aufnahmen laufen oder in 15 Minuten beginnen (`confirmLiveRecordings`).
12. **Vertrag 1.52.0 additiv:** 13 neue Operationen, Erweiterungen nach `08` 2.4, 2.10 bis 2.12, 3.4, 3.5, 3.8, alle
    neuen Felder freiwillig. Die Verwaltung sieht nur Zahlen und Summen je Konto, nie Titel, Sender oder Profil einer
    Aufnahme; ein Sender nennt genau eine laufende Aufnahme nur als `recordingsActive`, die Zahl erst ab 2 (SM-45).

## Folgen

- Bei 8 Mbit/s braucht eine Stunde Aufnahme rund 3,6 GB; 20 GB Kontingent reichen für rund 5 Stunden. Die Planung
  des Platzes steht in `docs/INSTALLATION.md` («Aufnahmen von Live-TV»).
- Ohne gewählten Ort nimmt der Server nichts auf; die Übersicht zeigt «nicht eingerichtet».
- Die Sicherung enthält die Angaben der Aufnahmen, nicht ihre Dateien. Nach einer Datenbankkopie ohne den Ort
  (test, dev) bleibt der Ort «fehlt», bis er neu eingerichtet ist.
- Die Auslegungen Z-1 bis Z-24 und die Widersprüche X-1 bis X-8 stehen in `docs/dev/CURRENT_STATUS.md`; Marcos
  Antworten darauf im Nachtrag unten.

## Verworfen

- **Aufnahme hinter der Umwandlung:** kostet je Aufnahme FFmpeg und verliert Spuren; aufgenommen wird das Original.
- **Planer als Jobart:** eine Pause der Jobs oder ein voller Worker würde Aufnahmen verpassen (T-1).
- **Ausweichen auf einen anderen Ordner, wenn der Ort fehlt:** würde in einen leeren Einhängepunkt oder die
  Systemplatte schreiben (Konzeptregel `04` T-25, `11` 10.3).
- **Ältere Aufnahmen löschen, wenn das Kontingent voll ist:** von Marco nicht gewählt (E-28-46 (a), E-4).
- **Gemeinsame Aufnahmen und Übernahme in die Bibliothek:** Regel 11.

## Nachtrag: Marcos Antworten auf die Widersprüche der Stufe 5 (1. Dezember 2026)

Achter Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`, Vorlage der Bau-Session; X-2 war mit dem
siebten Nachtrag erledigt (Wortlaut der Option: «Ohne 10-s-Grenze», `AK-L-092`), X-5 gestrichen. Von Marco am
1. Dezember 2026 per Auswahl entschieden, je die Empfehlung, mit dem Wortlaut der Option (wörtlich aus dem
Entscheidungsprotokoll):

- **X-1** «Keine festen Dauern»: Die Sofortaufnahme kennt nur «bis Sendungsende» und «bis ich stoppe», kein `minutes`; `08` 3.5 wird nachgeführt.
- **X-3** «Zähler in LA-01»: Der Zähler «Vorladen mangels Platz unterlassen» (`AK-L-361`) erscheint in der Verwaltung unter Ressourcen neben dem Vorladen, gezählt seit Serverstart, additiv im Vertrag, ohne Sendernamen.
- **X-4** «Liste in LA-23 gilt»: `AK-L-288` nennt künftig die Liste der Live-Jobarten aus `15` LA-23 statt der Zahl fünf.
- **X-6** «Nur Live endet»: Beim PIN-Ersatz durch das Hauptprofil endet die Profilwahl und die Live-Wiedergabe des Profils; Film und Radio laufen weiter (Auslegung Z-21 wird Entscheid).
- **X-7** «Tonteil streichen»: `AK-L-370` verlangt keine Tonspur ausserhalb des Transportstroms mehr, solange Weg W abgelehnt ist; Untertitel ausserhalb des TS bleiben.
- **X-8** «So lassen»: keine eigene Jobart «Prüfung auf verwaiste Dateien»; die Prüfung läuft täglich im Takt des Speicher-Managers und auf «Jetzt prüfen», zählt nur; `11` 3.1, 10.7 und 12 werden nachgeführt.
- **`AK-L-027` (b)** «Jede Sekunde während Lücke»: Während einer Aufnahmelücke wegen vollem Speicher prüft der Schreiber den Platz jede Sekunde, sonst alle 30 s; das Kriterium bleibt.
- **Gestoppte Aufnahme mit Daten** «Zählt und läuft ab»: Jede Aufnahme mit Daten zählt zum Kontingent und läuft nach der Aufbewahrung ab, auch im Zustand `cancelled`; `07` 5.1a wird nachgeführt (Sicherheits-Review M-2).
- **Glocke «Sender weg»** «Neue Meldungsart»: `live_channel_gone`, eine Glocke je Profil und Sender, nennt die Zahl der abgesagten Termine (`07` 3.11 ergänzen).
- **Verlängern einer laufenden Aufnahme** «So lassen»: nur die Dauergrenze je Art, keine Kontingentprüfung (E-28-46 (a) bleibt).
- **Glocke «Aufnahme gelöscht»** «Das Hauptprofil»: Text nennt «das Hauptprofil», keinen Namen; `14` LS-23 wird nachgeführt.

**Folgen für den Bau der Stufe 5:** vier Änderungen am Gebauten (X-3 Zähler, `AK-L-027` Sekundentakt in der Lücke, `cancelled` zählt und läuft ab, Meldungsart `live_channel_gone`), der Rest bestätigt das Gebaute; die Papiere `07`, `08`, `11`, `14`, `17` werden im Zweig der Stufe 5 nachgeführt.

Was das für diesen ADR heisst:

- **Punkt 3:** Die Prüfung auf verwaiste Dateien bleibt ohne Jobart (X-8); die Auslegung Z-4 ist Marcos Entscheid.
- **Punkt 4:** Während einer Lücke `storage_full` prüft der Schreiber den Platz jede Sekunde, bei `storage_missing`
  weiter alle 30 Sekunden.
- **Punkt 5:** Die Belegung zählt jede Aufnahme mit Daten, auch eine abgebrochene; die Aufbewahrung lässt sie
  ablaufen. «Mit Daten» heisst gesicherte Bytes oder ein Teil, der nicht `missing` ist (Festlegung der Bau-Session
  nach Review N-1, `07` 5.1a). Verlängern einer laufenden Aufnahme prüft kein Kontingent.
- **Punkt 7:** Die Glocke `live_recording_deleted` nennt «das Hauptprofil», keinen Namen. Neu dazu `live_channel_gone`
  (Migration 00100, `07` 3.11): `live_ref` ist einer der abgesagten Termine, `live_detail` nennt Sender und Zahl.
- **Punkt 8:** Der PIN-Ersatz beendet die Profilwahl und die Live-Wiedergabe, nicht Film und Radio (Z-21 ist
  Marcos Entscheid).
- **Punkt 9:** Nur Untertitel ausserhalb des TS werden erkannt und angezeigt; den Tonteil verlangt `AK-L-370` nicht
  mehr (X-7).
- **Punkt 12:** Die Sofortaufnahme kennt kein `minutes` (X-1); additiv kommen die Meldungsart `live_channel_gone` und
  das Feld des Zählers «Vorladen mangels Platz unterlassen» an der Übersicht (X-3).
