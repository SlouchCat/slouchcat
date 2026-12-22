# ADR 0057: Testbetrieb – keine Wirkung nach aussen

- Status: gebaut auf dem Zweig `claude/drei-umgebungen-stufe-1` (28. und 29. November 2026),
  **angenommen mit dem Merge**.
- Quelle: Konzept `docs/planning/29-drei-umgebungen.md` Abschnitte 8 und 9 (Fassung 3), **Frage 38**
  in `docs/planning/04-entscheidungen.md`: Marcos Entscheid E-3 («Schalter im Server») und die
  Antworten F-3 (keine Firewall als zweiter Gurt), F-4 (keine Ausnahme für ein Testkonto), F-10
  (die Apps zeigen Name und Testbetrieb mit ihrer nächsten Version) und F-11 (kein Riegel im
  Netzwerkweg aller Clients); ADR 0056 (Drei Umgebungen)
- Vertrag **1.45.0** (zusätzlich: `Health.sandbox`, `Health.instanceName`, Problemart `sandbox`
  mit Status 409), keine Migration
- Harte Regeln: 7 (Vertrag), 9 (Texte und Farben), 10 (keine Geheimnisse in Logs), 11 (keine
  Nicht-Ziele: der Testbetrieb sperrt Bestehendes, er steuert nichts Neues), 12 (Entscheid im
  Server), 13 (neu: Wirkung nach aussen nur mit Riegel des Testbetriebs)

## Kontext

Test und dev laufen mit einer frischen Kopie von produktiv (ADR 0056). Wer `config/` kopiert,
kopiert `secret.key`, die Schlüssel für Web-Push, alle Push-Anmeldungen, die Zugangsdaten zu Seerr
und die Warteschlange der Jobs. Eine solche Kopie tut nach aussen dasselbe wie produktiv: Dieselben
Handys bekommen jede Meldung zweimal, wartende Zustellungen gehen sofort raus, die Kopie schreibt
in dasselbe Seerr, lädt Folgen in denselben Podcast-Ordner und verbraucht das Tageskontingent der
YouTube-Suche. Einen Schalter «nichts nach aussen» gab es nicht, nur Einzelschalter in der
Datenbank, also in der Kopie.

Marco hat entschieden: ein Schalter im Server, kein Skript, das nach jeder Kopie einzeln
abschaltet (E-3). Eine Firewall dahinter gibt es nicht (F-3). Was die Kopie zurückhält, ist allein
dieser Schalter.

## Entscheid

1. **Eine Einstellung aus der Umgebung:** `SLOUCHCAT_SANDBOX`. In der Oberfläche heisst sie
   «Testbetrieb». Werte: `on`, `off` oder leer. Jeder andere Wert (`true`, `1`, `On`, ` on`) ist ein
   Konfigurationsfehler, und der Server startet nicht: Ein Tippfehler darf nicht «aus» bedeuten.
   Verglichen wird genau, ohne Kürzen und ohne Kleinschreiben. Es gibt keinen Befehlszeilenschalter
   dafür.
2. **Nie in der Datenbank, nie in der Verwaltung.** Eine kopierte Datenbank kann den Testbetrieb
   weder ein- noch ausschalten; er gehört dem Container, nicht den Daten.
3. **Marke der Kopie.** Liegt in `config/` die Datei `sandbox-required`, startet der Server nur
   mit `SLOUCHCAT_SANDBOX=on`. Sonst bricht er mit einer klaren Meldung und dem Code 2 ab, bevor er
   die Datenbank öffnet oder die Warteschlange anfasst (`Config.CheckSandboxMarker`, geprüft in
   `serve`). Lässt sich die Marke nicht prüfen, startet er ebenfalls nicht. **Der Server legt die
   Marke selbst,** sobald er im Testbetrieb startet (`Config.EnsureSandboxMarker`): Ein Ordner
   `config/`, der einmal im Testbetrieb lief, läuft nie wieder ohne, bis jemand die Datei von Hand
   löscht. Das fängt den Fall, dass der Schalter beim ersten Start gesetzt war und bei einem
   späteren fehlt (nur in der Shell gesetzt, dann vom Updater neu erstellt; von Hand ohne die
   Variable gestartet). Vor dem **ersten** Start einer Kopie schützt nur, wer die Marke vorher
   legt: Das tut das Auffrischen (Stufe 2). Eine Sicherung aus der Verwaltung enthält die Marke
   nie: Das Archiv hat genau drei Einträge (Manifest, Datenbank, bei Bedarf `secret.key`); eine
   Wiederherstellung lässt eine liegende Marke stehen.
4. **Eine Fehlerklasse:** `model.ErrSandbox`. Ein Job, dessen Auftrag darauf trifft, endet
   **übersprungen** (`done`, `skipped`): kein Fehler, keine Wiederholung, keine Meldung an
   Administratoren (`jobs.Worker`). Ein Aufruf aus der Oberfläche wird mit **409 und der Problemart
   `sandbox`** abgelehnt, und die Seite zeigt den Text dazu.
5. **Gesperrt wird an benannten Stellen, nicht nach HTTP-Methode.** Die Tabelle unten nennt jede.
   Seerr und Radarr/Sonarr haben je eine Stelle, durch die alle Aufrufe gehen (`Session.exchange`,
   `Client.exchange`); dort entscheidet eine Liste der schreibenden Aufrufe. Eine Sperre nach
   Methode träfe den Verbindungstest von Seerr (`CSRFProtection`), der ein POST ist und nur liest.
   Ein Aufruf, der kein GET ist und in keiner der beiden Listen steht, wird abgelehnt.
6. **Was der Benutzer auslöst, wird abgelehnt; was ein Job tut, endet übersprungen; was nur im
   Server wirkt, geschieht.** Ein Passwort ändert sich in Slouchcat, nur der Abgleich mit Seerr
   entfällt. Ein Konto lässt sich löschen, nur der Seerr-Benutzer bleibt, wie er ist. Ein
   ausgelassener Abgleich hinterlässt keinen Fehlerzustand und keine Wiederholung.
7. **Was bleibt:** alles, was nur liest oder nur im Container wirkt. Update-Prüfung und Updater
   (dafür ist test da), Metadaten und Bilder, Podcast-Feeds lesen, Seerr, Radarr und Sonarr lesen,
   eingehende Webhooks, Abspielen, Umwandeln, Scannen, Downloads für offline, die Meldungen in der
   App (sie liegen in der Datenbank). Ausdrücklich erlaubt, obwohl technisch ein POST: der
   Prüfaufruf bei Seerr, die Anmeldung bei TVDB, Abfragen bei AniList und Wikidata, bei Telegram die
   reine Prüfung des Tokens (`getMe`).
8. **Sichtbar.** `Health.sandbox` (öffentlich, auch vor der Anmeldung); in der Verwaltung ein
   Hinweisband auf jeder Seite und der Fakt «Testbetrieb: an» unter Server; Seiten, deren Wirkung
   gesperrt ist, sagen es an der Stelle. Beim Start schreibt der Server eine `WARN`-Zeile mit
   `sandbox=on`.
9. **Name der Instanz:** `SLOUCHCAT_INSTANCE_NAME` (freier Text, höchstens 20 Zeichen, druckbar;
   sonst startet der Server nicht). Die Web-App zeigt ihn als Marke neben dem Logo und stellt ihn
   dem Seitentitel voran; das Muster des Titels steht in den Sprachdateien, der Name selbst ist
   Daten. Vertrag: `Health.instanceName`, nur gesendet, wenn gesetzt.
10. **`Health` ist der richtige Ort für beide Felder** (Papier, Abschnitt 18 Punkt 11). Die Web-App
    braucht sie vor der Anmeldung (Anmeldeseite, Profilwahl, Ersteinrichtung), und die Apps lesen
    `getHealth` als Erstes. Beide Felder sind freiwillig: Ein Pflichtfeld bräche eine künftige App
    an einem älteren Server (`docs/dev/VERTRAEGLICHKEIT.md`).

### Was gesperrt ist

| Zeile aus Konzept 29, Abschnitt 8.1 | Benannte Stelle | Im Testbetrieb |
|---|---|---|
| Zustellung: E-Mail, Web-Push, Push an die Handy-App, Telegram; auch «Einladung angenommen» und «Gerät verbunden» | `notify`: `deliver`, `sendOn`; dahinter die Sender (`sandboxMailer`, `sandboxPusher`, `sandboxTelegram`) | Die Zustellung endet `skipped` mit dem Grund `sandbox`, der Job übersprungen. Gilt auch für wartende und gescheiterte Zeilen einer kopierten Warteschlange. Keine Push-Anmeldung wird gelöscht. |
| Testnachrichten | `notify.TestChannel`, `notify.SendTestEmail` | abgelehnt, bevor `notify` etwas zählt oder liest. Davor steht nur, was nichts sendet: bei `testMyChannel` die Prüfung des Hauptprofils, bei der Testmail der Verwaltung deren eigene Prüfungen (Versuchszähler, Adresse, ob ein Mailserver eingestellt ist). |
| Telegram: Versand, Abruf beim Bot, Bestätigung der Kopplung | `notify.CreateTelegramLink`, `pollTelegramLinks`, `linkChat` | Kopplung abgelehnt, kein `getUpdates`, kein Versand. `getMe` bleibt. |
| Seerr schreiben: `CreateUser`, `SetPassword`, `SetPermissions`, `SetUserSettings`, `CreateRequest`, `DeleteRequest`, `ApproveRequest`, `DeclineRequest`, `RetryRequest` | `seerr.Session.exchange` mit der Liste `callClass`; in `wishes` die Jobs `seerr.provision`, `wishes.submit`, `wishes.withdraw` und die Aufrufe der Verwaltung (`ApproveWish`, `DeclineWish`, `RetryWish`, `ProvisionAccount`, `ProvisionAll`) | Jobs übersprungen, Aufrufe aus der Verwaltung abgelehnt. Der Job `seerr.users` liest nur und läuft; was er einreihen würde, wird nicht eingereiht. |
| Wunsch anlegen | `wishes.CreateWish` | abgelehnt, bevor ein Wunsch gespeichert, das Stundenlimit gezählt oder ein Titel geholt wird. Zurückziehen bleibt möglich: Es wirkt in Slouchcat, der Job nach Seerr entfällt. |
| Passwort eines Kontos ändern | `wishes.PasswordSeen` | Das Passwort in Slouchcat ändert sich; der Abgleich mit Seerr entfällt, ohne Vermerk «beim nächsten Anmelden». Ebenso bei Einladung, Anmeldung und geänderter E-Mail. |
| Radarr, Sonarr schreiben: `EnsureTag` (anlegen), `AttachTag` | `arr.Client.exchange` (jeder Aufruf ausser GET ist abgelehnt; `callClass` nennt die zwei schreibenden); in `wishes` der Job `wishes.tag` | Der Job endet übersprungen, bevor er etwas liest. Nach einem Wunsch wird er im Testbetrieb nicht eingereiht; der Zeitplan reiht ihn weiter ein, und jeder dieser Läufe endet übersprungen. Der Client selbst lässt das Lesen der Etiketten zu und lehnt nur das Anlegen und Anhängen ab. |
| Podcast: Folgen laden, Schreibprobe des Ordners | `library`: `handlePodcastDownload`, `podcastDownload`, `syncPodcast`, `CheckPodcastFolder`, `DownloadPodcastEpisodes`, `sweepPodcastLeftovers` | Der Job `podcast.download` endet übersprungen, der Planer reiht keinen Download ein, «Laden» wird abgelehnt. Die Prüfung des Ordners schreibt keine Probedatei und meldet `read_only`; freier Platz wird weiter gelesen. Reste (`.slouchcat-*`) bleiben liegen. Folge: «Speichern» lässt sich für eine Bibliothek oder einen Podcast im Testbetrieb nicht einschalten (`root_not_writable`), wie an einem nur lesbar eingehängten Ordner. |
| Dateien einer Bibliothek löschen | `library.DeleteItem` mit Dateien; dahinter `removeFile` und `removeEmptyFolders` | abgelehnt, bevor etwas geladen, gesperrt oder entfernt wird. Nur die Zeilen eines Titels zu löschen bleibt erlaubt, ebenso das Löschen einer ganzen Bibliothek (`library.delete`): Beides fasst keine Mediendatei an. |
| Quellen mit kleinem Tageskontingent: die YouTube-Suche | `metadata.trailerChain` | Der Schritt YouTube entfällt wie ohne Schlüssel: keine Suche, die Zähler des Kontingents bleiben, der Titel wartet nicht auf das Kontingent. TMDB und der Rest der Kette laufen. Die Prüfung des Schlüssels (eine Einheit) bleibt. |

Wo ein Abgleich nach einer Änderung nur eingereiht würde (`queueProvision`, `queueWish`,
`tagsSoon` in `wishes`), reiht der Server im Testbetrieb nichts ein. Was ein Zeitplan einreiht
(`wishes.tag`), endet übersprungen. Die Änderung in Slouchcat selbst geschieht: Limit, Wunschrecht,
Zuordnung, Löschen eines Kontos.

### Die Wächter

Die Sperre ist eine Liste, und eine Liste veraltet. Drei Wächter laufen in der CI, der vierte
kommt mit Stufe 2:

1. **Je Zeile der Tabelle ein Test mit falschem Gegenüber** (`TestSandbox…`): Im Testbetrieb
   erreicht kein Aufruf das Gegenüber, der Job endet übersprungen, die Oberfläche bekommt die
   Problemart; mit ausgeschaltetem Schalter erreicht derselbe Aufruf das Gegenüber, sonst könnte
   der Test nicht rot werden. `TestSandboxHasATestPerRow` führt die Zeilen mit ihren Tests
   (`server/internal/sandboxguard/rows.txt`) und schlägt fehl, wenn einer fehlt.
2. **Der Listentest** `TestSandboxCoversEveryOutwardSite` (`server/internal/sandboxguard`) sucht
   im typgeprüften Code des Servers jede Stelle, die nach aussen senden kann: jeden HTTP-Aufruf mit
   anderer Methode als GET und HEAD, jeden Aufruf von SMTP und Web-Push und jeden Schreibzugriff
   auf Dateien. Jede Stelle steht in `sites.txt` mit Klasse und Grund: `blocked` (im Testbetrieb
   gesperrt, mit dem Test, der es belegt), `reads` (liest nur, obwohl kein GET), `inside` (bleibt in
   der Installation: der Auftrag an den Updater-Begleiter, Dateien in `config/` und `cache/`) oder
   `helper` (schreibt an einem Pfad, den der Aufrufer wählt; dann zählt jeder Aufrufer als Stelle).
   Eine Stelle, die nicht in der Liste steht, macht den Test rot, ebenso ein Eintrag ohne Stelle
   oder ohne Test. Das Papier nannte zwei Klassen; `inside` und `helper` sind beim Bau dazugekommen,
   weil «liest nur» für den Begleiter und für Dateien im eigenen Ordner nicht stimmt.
   `TestSandboxSwitchIsWired` prüft daneben die Verdrahtung: Jede Option `WithSandbox` wird
   aufgerufen, in `cmd/slouchcat` mit dem Wert aus der Umgebung. Er prüft den Aufruf, nicht, dass
   die Option danach den Dienst erreicht; das belegen für Meldungen und Wünsche der e2e-Test und
   für die Clients von Seerr, Radarr und Sonarr ein Test durch den Dienst selbst.
3. **Ein e2e-Test im Testbetrieb** (`web/e2e/sandbox.spec.ts`): ein eigener Server mit
   `SLOUCHCAT_SANDBOX=on`; das Hinweisband ist sichtbar, ein Wunsch und eine Testnachricht werden
   mit Meldung abgelehnt, und die Attrappen haben nichts empfangen.
4. **Vor jedem Einspielen auf dev** (Stufe 2) laufen Wächter 1 und 2 für den Zweig:
   `task server:test:sandbox` (`go test ./... -run '^TestSandbox'`).

## Folgen

- **Test beweist nicht alles.** Push, Mail und Wünsche lassen sich auf einer Kopie nicht bis zum
  Empfänger prüfen. Wer das braucht, prüft es vor dem Merge mit den Attrappen oder nach der
  Freigabe auf produktiv. Eine Ausnahme «nur an dieses eine Konto» gibt es nicht (F-4).
- **Der Testbetrieb schützt die Aussenwelt vor der Kopie, nicht die Kopie.** Auf test und dev
  liegen die echten Konten und Sitzungen; darum sind beide nur im Heimnetz erreichbar (ADR 0056).
- **Die Apps** bekommen auf einem Server im Testbetrieb an drei Operationen mit `x-clients` einen
  Fehler, wo sonst Erfolg käme: `createWish`, `testMyChannel` und `createTelegramLink`. Das trifft
  nie einen produktiven Server (`docs/dev/VERTRAEGLICHKEIT.md`, «Sonderfall Testbetrieb»). Eine
  App, die den Code `sandbox` nicht kennt, zeigt ihren allgemeinen Fehlertext; Name und Testbetrieb
  zeigen Handy- und TV-App mit ihrer nächsten Version (F-10).
- **Zustellungen:** Im Testbetrieb endet jede Zustellung in der Tabelle `deliveries` als `skipped`
  mit dem Grund `sandbox`. Eine Seite, die diesen Verlauf zeigt, gibt es nicht; der Grund steht in
  der Tabelle.
- **Tageskontingente** (Papier, Abschnitt 18 Punkt 5): Im Code und in der Dokumentation der Dienste
  hat nur die YouTube-Suche eine Grenze je Tag (100 Suchen). TMDB, TVDB, Fanart, AniList, Trakt,
  Radio-Browser, Wikidata und die Buchquellen haben Grenzen je Sekunde oder Minute und bleiben
  erlaubt.
- **Telegram** (Punkt 6): `getUpdates` bestätigt Nachrichten und nimmt sie damit produktiv weg; es
  ist gesperrt. `getMe` prüft nur das Token und bleibt. Gegen den echten Dienst ist das nicht
  geprüft, es folgt aus der Dokumentation der Bot-API.
- Ein Server ohne `SLOUCHCAT_SANDBOX` verhält sich wie vor diesem Entscheid.

## Grenzen

- Die Sperre greift an benannten Stellen. Eine neue Stelle, die nach aussen schreibt, fangen allein
  die Wächter. Ein Riegel im Netzwerkweg aller Clients wird nicht gebaut (F-11).
- Der Listentest sieht HTTP-Aufrufe, SMTP, Web-Push und Schreibzugriffe auf Dateien. Er sieht
  nicht: rohe Netzwerkverbindungen ausserhalb dieser vier Formen; was ein Programm schreibt, das
  der Server startet (ffmpeg schreibt dort, wohin `transcode` es schickt; `os/exec` ist auf
  `transcode` und den Updater beschränkt, Regel 3); einen Schreibzugriff, der über eine
  Schnittstelle statt über `os`, `*os.Root` oder `*os.File` läuft; Dateien hinter einem
  Bau-Schalter, der für diesen Bau nicht gilt; direkte Systemaufrufe (`syscall`, `x/sys/unix`).
- Zwei Arten von Einträgen der Liste sind Aussagen, die ein Mensch geprüft hat und kein Test
  nachrechnet: dass ein ganzes Paket mit seinen eigenen Dateizugriffen nie in einen Medienordner
  schreibt (eine Paketzeile), und dass die Sender in `notify` (SMTP, Web-Push, Telegram) nur über
  die gesperrten Einstiege und die gesperrten Hüllen erreicht werden. Die Einstiege belegen die
  Tests der Zeilen. Jede andere gesperrte Stelle prüft den Schalter in ihrem eigenen Rumpf. Ein
  Helfer, der dort schreibt, wo sein Aufrufer will, hat immer eine eigene Zeile je Aufrufer; eine
  Paketzeile deckt ihn nicht.
- Einen zweiten Gurt im Netz gibt es nicht (F-3). Versagen die drei Riegel vor dem ersten Job einer
  Kopie (Datei des Ziels, Prüfung vor dem Start, Marke in `config/`; die ersten zwei kommen mit
  Stufe 2), gehen Mail und Push raus.

## Verworfen

- **Skript, das nach jeder Kopie einzeln abschaltet:** von Marco verworfen (E-3). Die Liste läge
  ausserhalb des Codes und veraltete still.
- **Seerr, Radarr und Sonarr pauschal nach HTTP-Methode sperren:** träfe lesende POST.
- **Der Schalter in der Datenbank oder in der Verwaltung:** Die Kopie brächte ihn mit.
- **«`on`, sonst aus»:** machte aus einem Tippfehler «aus».
- **Ein eigener Endzustand «übersprungen» für Jobs:** Die Warteschlange kennt `done` mit der Marke
  `skipped` schon (Konzept 09); ein neuer Zustand verlangte eine Migration und einen neuen Wert im
  Vertrag.
- **Ein neuer Wert für den Zustand des Podcast-Ordners:** `read_only` sagt, was gilt; die Seite
  ergänzt den Satz zum Testbetrieb.
- **Firewall gegen Mailserver und Push-Weiterleitung als zweiter Gurt:** von Marco verworfen (F-3).
- **Ausnahme im Testbetrieb für ein Testkonto:** von Marco verworfen (F-4).
- **Riegel im Netzwerkweg aller Clients:** von Marco verworfen (F-11).
- **Eine Operation mit Sitzung statt `Health`:** Die Marke fehlte vor der Anmeldung, wo die
  Verwechslung beginnt.

## Nachtrag vom 10. Dezember 2026: Empfänge von Fernsehen (Konzept 31)

> **Überholt** durch den Nachtrag vom 14. Dezember 2026: Fernsehen läuft im Testbetrieb wie produktiv.
> Die Regeln unten gelten nicht mehr; sie stehen hier zur Nachvollziehbarkeit.

**Anlass:** Konzept 31 (Live-TV, Frage 40) holt Sender als Strom von einem Anbieter. Ein Stromabruf ist
ein GET und fiele nach diesem ADR unter «liest nur». Er nimmt aber dem Haushalt einen Empfangsplatz
seines Abonnements weg, wenn die Instanz eine Kopie von produktiv ist, und der Anbieter kann ihn zählen.
Test und dev laufen im Testbetrieb, und dort nimmt Marco jedes Paket ab; ganz sperren ginge also nicht
(Konzept 31, Abschnitt 5.11).

**Entscheid:**

- Im Testbetrieb gibt es beim Fernsehen nichts ohne Zuschauer: kein Bereithalten, kein Nachlauf, keine
  Nachbarn.
- Empfänge öffnet der Server im Testbetrieb nur bis `SLOUCHCAT_SANDBOX_LIVE_SLOTS`, zusammen über alle
  Quellen. Ohne Angabe gilt 0: Der Abruf antwortet 409 `sandbox`, bevor eine Verbindung aufgeht. Der Wert
  kommt wie der Schalter selbst nur aus der Umgebung, nie aus der Datenbank oder der Verwaltung.
- `sandboxguard` kennt dafür eine neue Art von Stelle, **`live`**: in Paketen unter `internal/live` jeder
  Aufruf von `Do`, `Get` und `Head` eines `*http.Client` (und des Standard-Clients), von `RoundTrip`,
  von `Dial` und `DialContext` eines `*net.Dialer` und von `net.Dial…`, auch als GET. Jede solche Stelle
  steht in `sites.txt`, gesperrt mit den Tests `TestSandboxLiveNoSlotsNoReception`,
  `TestSandboxLiveCapHolds` und `TestSandboxLiveNothingWithoutViewer`. Der Test
  `TestSandboxLiveFinderReportsNewSite` schleust einen Empfang in ein Paket unter `internal/live` und in
  ein anderes ein und prüft, dass nur der erste als Stelle gilt.
- Tabelle 8.1 von Konzept 29 hat dafür Zeile 11, `rows.txt` und `tableRows` zählen mit.

**Grenzen:** Die Art `live` gilt nur unter `internal/live`. Ein Empfang, den jemand ausserhalb dieses
Pakets baut, findet der Sucher nicht; das verbietet die Gliederung von Konzept 31 und prüft die
Durchsicht. Die Anmeldung bei Xtream (Punkt 3 von 5.11) und Multicast kommen mit späteren Paketen; sie
fallen dann unter dieselbe Art.

## Nachtrag vom 11. Dezember 2026: Fernsehen, Pakete 2 bis 8 (Konzept 31)

> **Überholt** durch den Nachtrag vom 14. Dezember 2026: Die Stellen der Art `live` sind nicht mehr
> gesperrt, und die genannten Tests `TestSandboxLive…` gibt es nicht mehr (ausser
> `TestSandboxLiveFinderReportsNewSite`). Der Text unten beschreibt den Stand bis dahin.

**Anlass:** Die Pakete 2 bis 8 von Konzept 31 bringen Multicast, Senderlisten, HLS-Quellen, Xtream,
Programmdaten und Logos. Der Nachtrag vom 10. Dezember liess Xtream und Multicast für später offen. Hier
steht, wie die Stellen gebaut sind; massgeblich ist `server/internal/sandboxguard/sites.txt`.

**Die Art `live`** findet unter `internal/live` jeden Aufruf von `Do`, `Get` und `Head` eines
`*http.Client`, von `RoundTrip`, von `Dial` und `DialContext` eines `*net.Dialer` und von `net.Dial`,
`DialTimeout`, `DialTCP`, `DialUDP`, `DialIP` und `DialUnix`. Gebaut sind diese Stellen:

| Stelle | Klasse | Im Testbetrieb | Tests |
|---|---|---|---|
| `source.NewHTTP` (Wähler), `(*HTTP).Open`, `grants.(Transport).RoundTrip` | gesperrt | jeder Abruf einer Adresse mit `http` oder `https` belegt vorher einen Platz (`slots.acquire`): der Strom eines Senders, die Prüfung einer Adresse, das Laden einer Senderliste, jeder Xtream-Aufruf. Zusammen höchstens `SLOUCHCAT_SANDBOX_LIVE_SLOTS`, ohne Angabe keiner (`model.ErrSandbox`, 409 `sandbox`); nie ein Platz ohne Zuschauer | `TestSandboxLiveNoSlotsNoReception`, `TestSandboxLiveCapHolds`, `TestSandboxLiveNothingWithoutViewer`, `TestSandboxLiveProbeNeedsSlot` |
| `source.(*HLS).get` | gesperrt | Playlist und Segmente einer HLS-Quelle nur in einem Empfang für einen Zuschauer | wie oben |
| `xtream.(*Client).fetch` | gesperrt | jeder Aufruf von `player_api.php` gilt als Anmeldung und läuft nur auf einen Knopf (Hinzufügen, Speichern mit neuen Zugangsdaten, `refreshLiveSource`); der Job `live.sources.sync` lässt Xtream-Zugänge aus und endet `model.ErrSandbox` «übersprungen»; die Prüfung einer Adresse mit Xtream-Merkmalen meldet sich nicht an, und ein abgewiesener Strom fragt das Panel nicht von selbst | `TestSandboxLiveXtreamOnlyByHand` |
| `live.(*Service).fetchGuide` | gesperrt | `xmltv.php` eines Xtream-Zugangs nur, wenn der Administrator das Laden startet; der Job `live.epg.load` lässt es aus und endet «übersprungen». Eigene Adressen und `url-tvg` einer Liste laden wie sonst | `TestSandboxLiveGuideXtreamByHand` |
| `companion.NewClient` | `inside` | Unix-Socket zum Multicast-Begleiter derselben Installation; nichts verlässt den Rechner, der Begleiter sendet nichts | – |
| `logo.Fetch` | `reads` | GET eines Logos ohne Zugangsdaten und ohne Platz, nur im Hintergrundjob | – |

Dazu bleiben in der Installation (Art `file`, Klasse `inside`): der Socket des Begleiters
(`companion.Listen`), die Zwischendatei der Programmdaten (`epg.Spool`, `(*File).Close`) und die Logos
unter `<cacheDir>/images/live/` (`logo.Store`, `logo.Remove`).

**Was sonst gilt:**

- Multicast belegt keinen Platz der Umgebung: Der Beitritt geschieht im Begleiter, der Server liest den
  übergebenen Socket. Ein Multicast-Sender läuft aber auch im Testbetrieb nur mit Zuschauer; die Prüfung
  eines Senders nach einer Multicast-Freigabe entfällt.
- Ohne Zuschauer läuft nichts: kein Bereithalten, kein Nachlauf, keine Nachbarn, und ein Empfang endet
  sofort mit seinem letzten Abruf (`TestSandboxLiveNoRejoinWait`). Ohne Plätze bekommt auch die Playlist
  des Browsers 409 `sandbox` (`TestSandboxLiveBrowser`).
- Tabelle 8.1 von Konzept 29 behält elf Zeilen; Zeile 11 nennt die Empfänge und die drei Tests aus
  `rows.txt`. Die übrigen Stellen belegen ihre Tests über `sites.txt`.

**Abweichung vom Konzept:** 5.11 Punkt 4 sagt, Listen liefen im Testbetrieb wie sonst. Gebaut belegt das
Laden einer Senderliste über eine Adresse einen Platz wie eine Prüfung (Bauplan B.17): Ohne
`SLOUCHCAT_SANDBOX_LIVE_SLOTS` lädt eine Testinstanz keine Liste von einer Adresse, und der Abgleich nach
Zeitplan endet «übersprungen». Hochgeladene Listen lesen nichts von aussen.

**Grenzen:** Wie im Nachtrag vom 10. Dezember: Die Art `live` gilt nur unter `internal/live`.
`os/exec` für ffmpeg liegt in `transcode` und öffnet keine Verbindung; ffmpeg bekommt nie eine Adresse.

## Nachtrag vom 14. Dezember 2026: Fernsehen wie produktiv (Konzept 31)

**Anlass:** Bei der Abnahme der Pakete 2 bis 8 auf dev startete jeder Senderwechsel im Browser kalt,
weil der Testbetrieb Bereithalten, Nachlauf und Nachbarn abschaltete; das Umschalten liess sich dort
nicht beurteilen. Marco hat am 14. Dezember 2026 entschieden, dass der Testbetrieb beim Fernsehen
genau wie der produktive Betrieb funktioniert, und von drei Angeboten «Alles wie produktiv» gewählt
(`docs/planning/04-entscheidungen.md`, Nachtrag zu Frage 40).

**Entscheid:**

- Die Nachträge vom 10. und 11. Dezember 2026 sind aufgehoben, ebenso Abschnitt 5.11 und der Entscheid
  21.5 (B) von Konzept 31. Bereithalten, Nachlauf, Nachbarn, das Halten nach eigenem Ende und die Prüfung
  nach einer Multicast-Freigabe laufen im Testbetrieb wie produktiv, für alle Quellen.
- `SLOUCHCAT_SANDBOX_LIVE_SLOTS` entfällt. Die Zahl der Empfänge begrenzen nur die Plätze je Quelle. Ein
  Container, der die Variable noch setzt, startet normal: Der Server liest nur Variablen, die er kennt.
- Xtream (`player_api.php`, `xmltv.php`) läuft auch nach Zeitplan.
- Für Fernsehen gilt Regel 13 nach ihrem Wortlaut: Empfänge, Listen, Programmdaten und Xtream-Aufrufe
  sind GET und «lesen nur». Der Dienst `live` hat keinen Schalter für den Testbetrieb und antwortet nie
  `model.ErrSandbox`.
- Alles andere am Testbetrieb bleibt, wie es ist: E-Mail, Push, Telegram, Seerr, Radarr, Sonarr,
  Podcast-Downloads und das Löschen von Dateien der Bibliothek sind weiter gesperrt.

**Wie die Stellen jetzt eingeordnet sind** (`server/internal/sandboxguard/sites.txt`): Die Art `live`
bleibt, damit der Sucher jeden Abruf unter `internal/live` meldet und ein neuer beurteilt werden muss
(`TestSandboxLiveFinderReportsNewSite`). Keine dieser Stellen ist gesperrt:

| Stelle | Klasse | Grund |
|---|---|---|
| `source.NewHTTP` (Wähler), `source.(*HTTP).Open`, `grants.(Transport).RoundTrip` | `reads` | GET des Stroms eines Empfangs und einer Prüfung |
| `source.(*HLS).get` | `reads` | GET von Playlist und Segmenten einer HLS-Quelle |
| `xtream.(*Client).fetch` | `reads` | GET von `player_api.php`, auch nach Zeitplan |
| `live.(*Service).fetchGuide` | `reads` | GET von Programmdaten, auch `xmltv.php` nach Zeitplan |
| `logo.Fetch` | `reads` | GET eines Logos (unverändert) |
| `companion.NewClient` | `inside` | Unix-Socket zum Begleiter derselben Installation (unverändert) |

Sendete eine Stelle unter `internal/live` mit einer anderen Methode als GET oder HEAD, wäre sie zugleich
eine Stelle der Art `http` und bräuchte eine eigene Zeile. Zeile 11 der Tabelle 8.1 von Konzept 29 prüft
jetzt `TestSandboxLiveAsInProduction`: Kein Code unter `internal/live` hat eine Funktion `WithSandbox`
oder benutzt `model.ErrSandbox`. Entfallen sind mit der Regel `TestSandboxLiveNoSlotsNoReception`,
`TestSandboxLiveCapHolds`, `TestSandboxLiveNothingWithoutViewer`, `TestSandboxLiveXtreamOnlyByHand`,
`TestSandboxLiveGuideXtreamByHand` und `TestSandboxLiveBrowser`. `TestSandboxLiveProbeNeedsSlot` und
`TestSandboxLiveNoRejoinWait` prüfen ihren produktiven Teil weiter als `TestProbeRealReceiverTakesASlot`
und `TestRejoinWaitAfterNewGeneration`; Xtream nach Zeitplan prüfen neu `TestXtreamScheduledSync` und
`TestGuideXtreamScheduled`.

**Genannt und in Kauf genommen:** Test und dev sind Kopien von produktiv mit denselben Zugangsdaten. Ein
Empfang dort belegt beim Anbieter einen Platz des Haushalts; bei einem Anbieter mit ein bis zwei Plätzen
kann das den Haushalt aussperren.

## Nachtrag vom 19. Dezember 2026: Fernsehaufnahmen (Konzept 32)

> **Angenommen** am 22. Dezember 2026 mit Marcos Abnahme von dev (Frage 41 im Entscheidungsprotokoll,
> [ADR 0062](0062-fernsehaufnahmen-als-verbraucher-des-empfangs.md)) und gebaut (Konzept 32, Pakete 2 bis 8).

**Anlass:** Marcos Auftrag vom 19. Dezember 2026 (`docs/planning/32-aufnahmen/auftrag-2026-12-19.md`,
Abschnitt 8) verlangt: Eine Kopie der Produktivdatenbank darf auf test oder dev nicht unkontrolliert
geplante Produktivaufnahmen ausführen, nicht auf Produktivpfade schreiben und keine Anbieterlimits
belasten. `refresh.sh` kopiert die ganze Datenbank, also auch Pläne, Serienregeln und den Pfad des
Aufnahmeordners.

**Entscheid** (Konzept 32, Abschnitt 17.2):

- Der Nachtrag vom 14. Dezember 2026 bleibt: Fernsehen **schauen** läuft im Testbetrieb wie produktiv, der
  Dienst `live` hat keinen Schalter für den Testbetrieb und antwortet nie `model.ErrSandbox`. Der Wächter
  `TestSandboxLiveAsInProduction` bleibt unverändert.
- Aufnahmen liegen im eigenen Paket `server/internal/recording`, ausserhalb von `internal/live`. Dort sitzt
  der Riegel.
- **Herkunftsmarke:** Jede Aufnahme und jede Serienregel trägt, ob sie im Testbetrieb angelegt wurde. Der
  Server führt nur aus, was im laufenden Betrieb entstanden ist, und zwar an jeder Stelle, an der etwas
  beginnen, weiterlaufen oder entstehen könnte: beim Beginn; beim Wiederherstellen nach dem Start, vor allem
  anderen (eine als «Läuft» kopierte Aufnahme wird nicht fortgesetzt); beim Anwenden von Serienregeln (eine
  Regel fremder Herkunft plant nichts, und eine Aufnahme erbt die Herkunft ihrer Regel, nicht den Schalter
  des Augenblicks); bei Löschliste und Abgleich. Auf einer Kopie beginnen Pläne und Regeln von produktiv
  nie. Solange ihr Fenster offen ist, ändert der Server an ihrer Zeile nichts; danach schliesst er sie in der
  Datenbank der Kopie als «Abgebrochen» mit dem Grund `sandbox` ab, ohne Meldung, und fasst die Datei einer
  als «Läuft» kopierten Aufnahme nie an. Was auf test oder dev selbst angelegt wird, läuft wie das Schauen
  dort.
- **Serienregeln aus dem Testbetrieb** planen dort nur in den ersten 48 Stunden nach dem Anlegen und ruhen
  danach (Konzept 32, O-14, nach Empfehlung entschieden): Eine vergessene Regel soll die Plätze des
  Haushalts beim Anbieter nicht über Wochen belegen.
- **Ordnermarke:** Der Server schreibt und löscht im Aufnahmeordner nur, wenn dessen Marke
  (`.slouchcat-recordings`) zur Einstellung und zum laufenden Betrieb passt. Die Prüfung der Marke steht vor
  jedem Schreiben; keine Prüfung des Ordners schreibt selbst. Eine Marke legt der Server nur in einem leeren
  Ordner an, den der Betreiber festlegt; eine vorhandene ändert, ersetzt oder löscht er nie. Ein Ordner mit
  der Marke von produktiv ist auf einer Kopie nur lesbar; ein Aufruf aus der Oberfläche, der dort schreiben
  oder löschen würde, bekommt 409 `sandbox`.
- **Skripte:** `scripts/env/refresh.sh` und `scripts/env/dev-deploy.sh` übernehmen `compose.recordings.yaml`
  nicht von produktiv, und ihr Riegel (c) prüft, dass der Aufnahmeordner von produktiv auf der Kopie nicht
  beschreibbar eingehängt ist.

**Wie die Stellen eingeordnet werden** (`server/internal/sandboxguard/sites.txt`, mit dem Bau): Die Stellen
in `internal/recording`, die im Aufnahmeordner schreiben oder löschen, passen in keine der vorhandenen
Klassen. Sie sind im Testbetrieb nicht einfach gesperrt (selbst Angelegtes läuft), und «bleibt in der
Installation» trifft nur zu, wenn die Marke stimmt. Sie bekommen eine **eigene Klasse** (`marked`: schreibt
nur in einen Ordner, dessen Marke zum laufenden Betrieb gehört), jede mit ihrem Test `TestSandboxRecording…`
(falsches Gegenüber: ein Ordner mit der Marke von produktiv; kein Schreiben und kein Löschen kommt an; dazu
Tests für die Regel fremder Herkunft und für das Wiederherstellen). Der Wächter
`TestSandboxCoversEveryOutwardSite` lernt die Klasse im selben Commit, in dem Regel 13 in CLAUDE.md sie
nennt. Lesestellen stehen als «liest nur». Der Mitschnitt ist kein neuer Abruf: Er liest aus dem Ring eines
Empfangs, dessen Abrufe unter `internal/live` schon eingeordnet sind.

**Genannt und in Kauf genommen:** Eine Aufnahme, die Marco auf test oder dev selbst anlegt, belegt wie
jeder Empfang dort einen Platz des Haushalts beim Anbieter (wie im Nachtrag vom 14. Dezember genannt). Die
Herkunftsmarke unterscheidet produktiv und Testbetrieb, nicht einzelne Installationen: Eine Kopie von einer
Testinstanz auf eine andere führte deren Aufnahmen aus; die Skripte kopieren nur von produktiv.
