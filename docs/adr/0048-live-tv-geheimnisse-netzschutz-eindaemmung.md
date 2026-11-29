# ADR 0048: Live-TV: Geheimnisse der Quellen, Netzschutz nur öffentlich, Eindämmung von FFmpeg

- Status: **angenommen (29. November 2026, Stufe 1a)**, Planschritt 1.5 von Konzept 28, auf Grund der
  Baufreigabe der Stufen 0 bis 6 (dritter Nachtrag zu Frage 37 in `docs/planning/04-entscheidungen.md`).
  Der Zuschnitt folgt `18-umsetzungsplan.md` (Stufe 1a, Zeile «Doku»): ADR 0047 nennt Empfang, Verteilung,
  Sitzungen und Auslieferung, dieses ADR die drei Sicherheitsentscheide T-27, T-28 und den Teil «öffentlich»
  von T-5. Die Stufe H (Ziele im Heimnetz) hat keine Baufreigabe; ihr Teil von T-5 ist hier nicht entschieden.
- Quelle: Konzept `docs/planning/28-live-tv/` (`04-architektur.md` T-5, T-27, T-28, Abschnitte 10.5, 10.8,
  14.7; `12-sicherheit.md` Abschnitte 4.1 bis 4.4, 5 und 6; `17-test-und-abnahme.md` AK-L-248 bis AK-L-253,
  AK-L-321, AK-L-341 bis AK-L-343); Marcos Antworten vom 28. November 2026 in `20-offene-entscheidungen.md`,
  vor allem E-28-04 (b), E-28-05 (a), E-28-06 (a), E-28-11 (a), E-28-64 (a) und E-28-68 (b)
- Grundlage: ADR 0046 (Live-TV als eigener Bereich, Ausnahme zu Regel 3), ADR 0025 (Radio, `netguard`),
  ADR 0057 (Testbetrieb)
- Harte Regeln: 3 (FFmpeg nur über `transcode`), 10 (keine Geheimnisse in Logs), 12 (Entscheid im Server)

## Kontext

Live-TV holt Ströme und Listen aus beliebigen Quellen im Internet und gibt FFmpeg zum ersten Mal Video, Ton und
Untertitel fremder Herkunft. Drei Dinge waren im Bestand dafür nicht gemacht:

1. **Adressen sind Geheimnisse.** Bei IPTV steckt der Zugang oft in der Adresse selbst (Xtream-Pfade, Token in der
   Abfrage), nicht nur in Benutzer und Passwort. Eine Erkennung «Adresse mit Zugangsdaten» nach Muster versagt bei
   unbekannten Namen; Klartext landete in jeder Sicherung (RS-05). Ohne feste Ursprünge erntet ein gekaperter
   Listen-Host die Kopfzeilen der Quelle (RS-06).
2. **Der Netzfilter** (`internal/netguard`) sperrte private Netze, liess aber einige Präfixe offen, die eine
   Adresse im Heimnetz oder im Container einbetten (NAT64 lokal, Teredo, SIIT, reservierte Bereiche).
3. **FFmpeg lief mit den Rechten des Servers.** Es erbte die ganze Umgebung (`SLOUCHCAT_*`) und konnte
   `/config/secret.key` und die Datenbank lesen und innerhalb ihrer Grösse überschreiben. Für die Dateien des
   Haushalts war das vertretbar, für Daten fremder Quellen nicht: Ein Fehler in einem Decoder würde zur Übernahme
   des Eigentümerkontos (R-1 in `12`).

## Entscheid

### 1. Jede Adresse einer Quelle ist ein Geheimnis (T-28)

1. **Ganz verschlüsselt gespeichert** wird jede Adresse einer Quelle und jede Stream-Adresse eines Senders, dazu
   Benutzer, Passwort und alle Kopfzeilen-Werte (bestehender Schlüsselbund, `internal/secrets`). Im Klartext steht
   daneben nur `site` (Schema, Host, Port) für Anzeige, Suche und Protokoll. Neue Werte binden Tabelle, Spalte und
   Zeile mit ein (Fassung v2 von `secrets`), damit ein in eine andere Zeile kopierter Wert nicht entschlüsselbar
   ist.
2. **Keine Antwort gibt ein Geheimnis zurück, auch nicht maskiert.** Die Verwaltung bekommt `site` und die Namen
   der Kopfzeilen; Felder für Adresse, Passwort und Kopfzeilen sind nur schreibbar, «leer» heisst unverändert.
   Eine Adresse mit `benutzer:passwort@` wird beim Anlegen zerlegt.
3. **Feste Ursprünge.** Zugangsdaten und Kopfzeilen gehen nur an Ursprünge (Schema, Host **und** Port), die der
   Administrator bestätigt hat; ab Werk nur an den der eingetragenen Adresse. Jede andere Anfrage bekommt nur
   `User-Agent` und `Accept`. Wechselt eine Weiterleitung den Ursprung, fallen alle übrigen Kopfzeilen weg.
4. **Nie von `https` nach `http`.** Eine solche Weiterleitung bricht immer ab, auch bei Quellen ohne Zugangsdaten
   (E-28-05 (a)). Die Prüfung des Zertifikats ist nie abschaltbar (E-28-06 (a)).
5. **Xtream:** Stream- und EPG-Adressen baut der Server im Speicher aus dem eingetragenen Host; Host und Port aus
   der Antwort der Anmeldung werden nicht verwendet. Der Import speichert je Sender nur die Kennung des Stroms.
6. **Sicherung ohne Geheimnisse** (E-28-11 (a)): Ohne `secret.key` sind die Adressen nach einer Wiederherstellung
   unlesbar und werden neu eingegeben. Wird eine Quelle entfernt oder geändert, verwirft der Empfang die
   entschlüsselten Werte und beendet ihre Verbindungen innert 5 Sekunden (T-29).
7. **Schwärzung** (Regel 10): Die Schlüssel der Live-Geheimnisse stehen seit Stufe 0 in der Liste des
   Redaction-Handlers; Fehlermeldungen nennen den Ursprung, nie die Adresse.

### 2. Netzschutz: in Stufe 1a nur öffentliche Ziele (T-5, Teil «öffentlich»)

1. **Jede ausgehende Verbindung des Live-TV** (Liste, Xtream-Schnittstelle, Sender, Weiterleitung, Unterliste,
   Segment, Schlüssel, Logo) läuft über den Dialer von `netguard`, der die Adresse **nach** der Namensauflösung
   und nach jeder Weiterleitung prüft. Erlaubt sind nur öffentliche Adressen; eine lokale ist in Stufe 1a nie
   erreichbar. Kein Proxy aus der Umgebung, kein Abruf mit eigener Namensauflösung neben der Verbindung.
2. **Gesperrt** sind zusätzlich zum Bestand NAT64 lokal (`64:ff9b:1::/48`), Teredo (`2001::/32`), IPv4-übersetzt
   (`::ffff:0:0:0/96`), `192.0.0.0/24`, `240.0.0.0/4` und Broadcast sowie die eigenen Adressen des Containers
   (`12` Abschnitt 4.4). Der strengere Filter gilt auch für Radio und Podcasts (E-28-64 (a), mit Hinweis im
   Release-Text).
3. **Feste Ziele im Heimnetz** (eine bestätigte Adresse mit einem Port je Eintrag) sind die Stufe H. Sie ist nicht
   freigegeben; bis dahin gibt es sie nicht, und dieses ADR entscheidet nichts darüber.
4. Grenzen für Grösse, Zeit und Kompression der Abrufe stehen in `05` Abschnitt 2.3 und `12` Abschnitt 4.1
   (`Accept-Encoding: identity`, Kopf höchstens 64 KiB, Antwortkopf innert 15 s).

### 3. Kein Live-FFmpeg ohne wirksame Eindämmung (T-27, E-28-04 (b))

1. **Hülle vor FFmpeg.** Jeder Live-FFmpeg und jede Probe startet als Unterbefehl des Servers
   (`slouchcat sandbox-exec`, Paket `internal/transcode/contain`). Der Unterbefehl ist die erste Anweisung von
   `main`, lädt keine Konfiguration und liest `secret.key` nie. Er bindet sich an seinen Betriebssystem-Faden und
   setzt auf diesem Faden, in dieser Reihenfolge: kleine Umgebung (`PATH`, `LANG`, `TZ`, die Variablen der
   Hardware; keine `SLOUCHCAT_*`, kein `http_proxy`), Grenzen (keine Speicherabbilder, 256 offene Dateien,
   Dateigrösse 0, auf dem Software-Backend 2 GiB Adressraum; **kein** `RLIMIT_NPROC`), `no_new_privs`,
   «stirb mit dem Server» (`PR_SET_PDEATHSIG`), Landlock hart (Lesen nur System, Bibliotheken, eigener
   `/proc`-Eintrag; Schreiben nur `/dev/null` und die Gerätedateien der GPU; kein `/config`, `/cache`, `/media`;
   für Umwandlung und Probe kein Netz) und einen Seccomp-Filter als Erlaubnisliste (Architekturprüfung, keine
   32-Bit- und x32-Aufrufe, kein `socket()`, kein `io_uring`, kein `ptrace`, `bpf`, `userfaultfd`,
   `perf_event_open`; alles Übrige beendet den Prozess). Vor dem `execve` prüft die Hülle am eigenen Faden, dass
   `NoNewPrivs: 1` und `Seccomp: 2` gelten und `secret.key` nicht zu öffnen ist; sonst bricht sie ab.
2. **Ohne Sperre keine Umwandlung.** Fehlt Landlock oder ist der Filter nicht setzbar, startet kein Live-FFmpeg,
   auch keine Probe. Live-TV läuft dann nur im **Original** (Direktweg in Go, `transcode` ist nicht beteiligt);
   ein Sender, den ein Client nur mit Ton- oder Bild-Umwandlung spielen kann, ist für diesen Client «auf diesem
   Server nicht abspielbar: Eindämmung nicht verfügbar» (Ablehnung `containment_unavailable` im Entscheid je
   Sitzung). Die Verwaltung zeigt den Zustand mit Grund (`landlock_missing`, `seccomp_missing` …) und Folge
   (`original_only`). Eine Wahl «trotzdem erlauben» gibt es nicht und wird nicht gebaut; die Betriebsart «so gut
   es geht» (`BestEffort`) wird nicht verwendet. Der Server prüft die Sperre einmal beim Start
   (`contain.Check`); jede einzelne Hülle prüft sie trotzdem selbst, und ein Abbruch der Hülle wird als
   Eindämmungsfehler gemeldet, nie still übergangen.
3. **Argumentlisten nur aus Zahlen und festen Listen** (`12` 6.1): PIDs, Grössen, Bitraten, Bildraten als Bruch;
   Codec, Filter, Backend, Pixelformat nur aus Listen im Code. Kein Text aus Quelle, EPG oder Profil, auch nicht
   als Sprachkennung oder in einem Filter: Spuren wählt der Server über die PID. Eingang immer `-f mpegts` mit
   `-protocol_whitelist pipe` über `pipe:0`, Ausgabe TS über `pipe:1`, auch für `ffprobe`. Ein Test prüft jede
   erzeugte Argumentliste Element für Element gegen eine Erlaubnisliste. Was die Probe meldet, übernimmt der
   Server nur als geprüfte Zahl oder Listenwert.
4. **Laufzeit und Waisen.** Kein Lauf geht über einen Überlauf der 33-Bit-Uhr der Quelle und keiner dauert länger
   als 24 Stunden; der nächste Lauf derselben Sitzung beginnt am nächsten Keyframe der Quelle mit derselben
   Reservierung. Jeder Prozess hat einen Besitzer (die Live-Sitzung); ein Abgleich beendet Prozesse ohne Besitzer
   und protokolliert sie. Stirbt der Server, stirbt FFmpeg mit (`PR_SET_PDEATHSIG`).
5. **Alle übrigen FFmpeg-Aufrufe** (Filme, Untertitel, Bilder, Probe der Bibliothek) bekommen seit Stufe 0 dieselbe
   kleine Umgebung und keine Speicherabbilder, aber keine Dateisperre (E-28-68 (b)); ihr Verhalten bleibt gleich.
6. **Regel 3 bleibt:** Prozesse startet nur `internal/transcode`; `syscall.Exec`, `unix.Exec`, `syscall.ForkExec`
   und `os.StartProcess` sind ausserhalb davon per Lint verboten (ADR 0046).

## Folgen

- **Kapazität ohne Sperre:** Auf einem Host ohne Landlock (oder mit einem Docker-Profil, das die Aufrufe
  verweigert) gibt es für Live-TV nur das Original. Im Browser heisst das: Sender mit Zeilensprung, MPEG-2, HEVC,
  AC-3, E-AC-3 oder AAC-LATM sind dort nicht abspielbar. Das ist gewollt; die Alternative hätte FFmpeg mit
  Lesezugriff auf `secret.key` und Schreibzugriff auf die Datenbank laufen lassen.
- **CI braucht Landlock.** Die Prüfreihe der Hülle läuft auf einem Runner mit Landlock und ist rot, wenn er fehlt,
  nie übersprungen (AK-L-341).
- **Hardware ungeprüft.** Für QSV und VAAPI gibt die Sperre `/dev/dri` mit `ioctl` frei, für NVENC die Dateien
  `/dev/nvidia*`, dazu die Konfigurationsdateien der Treiber zum Lesen. Ob die Erlaubnisliste von Seccomp und die
  Adressraum-Grenze mit diesen Treibern tragen, ist ohne die Geräte nicht belegt (M-25); bis dahin gilt die
  Grenze des Adressraums nur für das Software-Backend. Ein Treiber, der einen fehlenden Aufruf braucht, zeigt
  sich als Eindämmungsfehler beim Start, nicht als ungesperrter Lauf.
- **Restrisiko:** Mit Sperre kann ein kompromittierter FFmpeg rechnen und seine eigene Ausgabe verfälschen, aber
  nichts lesen oder schreiben ausser seinen Pipes. Weltweite IPv6-Adressen von Geräten im Heimnetz sind von
  fremden nicht zu unterscheiden, und die öffentliche Adresse des eigenen Anschlusses gilt als öffentlich (R-4).
- **Sicherung:** Wer `secret.key` verliert, gibt die Adressen der Quellen nach einer Wiederherstellung neu ein.

## Verworfen

- **Nur erkannte Zugangsdaten verschlüsseln, in der Oberfläche maskieren:** versagt bei unbekannten Mustern und
  lässt Klartext in der Sicherung (T-28).
- **Live-FFmpeg ohne Sperre weiterlaufen lassen und nur anzeigen** (`12` F-1 (c), Ausnahme A-13): nicht gewählt
  (E-28-04 (b)), weil die Grenze der Dateigrösse ein Überschreiben innerhalb der Grösse nicht verhindert.
- **`go-landlock` mit `BestEffort`:** beschränkt ohne Kernel-Unterstützung unbemerkt nichts.
- **Sperre nach dem Start setzen** (Fassung 2 von `04`): FFmpeg liefe einen Augenblick ohne Grenzen; ohne Bindung an
  den Faden auch danach (Messung V-4).
- **Globale Freigabe des Heimnetzes oder ein Ja-Nein-Schalter je Quelle:** hätte blinde Abrufe ins ganze Heimnetz
  erlaubt (RS-01); die festen Ziele kommen mit Stufe H.
