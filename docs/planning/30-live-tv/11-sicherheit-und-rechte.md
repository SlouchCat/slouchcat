# 11 Sicherheit und Rechte

**Stand:** 5. Dezember 2026, Fassung 1. Grundlage: V-19, LTV-003, LTV-010, LTV-011, LTV-013, F-7, F-8;
`04-architektur.md` Abschnitt 6. Eine unabhängige Sicherheitsprüfung dieses Papiers steht in `anhang/`.

## 1. Was zu schützen ist

| Gut | Gefahr |
|---|---|
| Zugangsdaten der Anbieter (Xtream, Adressen mit Benutzer und Passwort oder Token) | Abfluss über Logs, API, Diagnose, Fehlertexte, Direktweg |
| Der Server als Netzteilnehmer im Heimnetz | SSRF: eine importierte Liste lässt den Server Adressen im Heimnetz abrufen |
| Der Strom | Abruf ohne Anmeldung; Server als offener Proxy für beliebige Adressen |
| Plätze beim Anbieter | Überschreiten des Limits, Sperre des Zugangs |
| Der Server selbst | bösartige Listen und Programmdaten: Grösse, Entpacken, Parser |
| Kinderprofile | Zugriff auf Sender, die die Verwaltung nicht erlaubt hat |

## 2. Massnahmen

### 2.1 Zugangsdaten

| Nr. | Massnahme |
|---|---|
| S-01 | Adressen und Kopfzeilen von Quellen stehen nur verschlüsselt in der Datenbank (`secrets`, AES-GCM). Das gilt für die ganze Adresse, nicht nur für erkannte Passwörter: Viele Anbieter tragen das Geheimnis im Pfad. |
| S-02 | Die API der Verwaltung gibt Adressen nie im Klartext zurück. Sie zeigt Schema, Host und einen gekürzten Pfad; Benutzer, Passwort und Abfrageteil sind ersetzt. Ändern heisst neu eingeben. |
| S-03 | Logs nur über `slog` mit dem Redaction-Handler. Neue Schlüsselnamen in Liste und Test: `locator`, `sourceurl`, `streamurl`, `epgurl`, `playlisturl`, `segmenturl`, `keyurl`, `headers`, `xtreamuser`, `username`, `cookie`. Fehler von `net/http` enthalten die Adresse; sie werden vor dem Loggen auf Host und Fehlerart gekürzt. |
| S-04 | Inhalte von Quellen kommen nie ins Log: keine Zeile einer M3U, kein Antwortkörper, keine Kopfzeile. |
| S-05 | Die Diagnose zeigt Quellen mit ihrem Namen in Slouchcat, nie mit ihrer Adresse. |
| S-06 | Direktweg: Die Verwaltung bestätigt beim Einschalten, dass Adresse und Zugangsdaten an die Apps gehen. Die Antwort trägt `Cache-Control: no-store`. Die Apps loggen die Adresse nicht (`com.slouchcat.core.api.log.Log`, gleiche Schlüsselendungen). Der Browser bekommt sie nie (F-8). |

### 2.2 Netzschutz

| Nr. | Massnahme |
|---|---|
| S-10 | Jede Verbindung von `internal/live` nach aussen läuft über einen Wähler mit `netguard`. Geprüft wird die aufgelöste Adresse beim Verbinden, nicht der Name (Schutz vor DNS-Rebinding), und bei jeder Weiterleitung erneut. |
| S-11 | Ab Werk abgewiesen: Loopback, Link-Local, private Netze, CGNAT, Multicast, die Adressen des Servers selbst und der Metadatendienst `169.254.169.254`. |
| S-12 | Erlaubt wird ein Ziel im Heimnetz nur über `live_allowed_targets`: Netz und Portbereich, an eine Quelle gebunden, von einem Administrator im Assistenten bestätigt. Der Assistent zeigt, was freigegeben wird («254 Multicast-Sender im Bereich …, Port …»). Eine spätere Aktualisierung der Liste kann den Bereich nicht ausweiten; neue Ziele ausserhalb brauchen eine neue Bestätigung. |
| S-13 | Die Freigabe gilt nur für die Protokolle des Empfangs (UDP-Empfang, HTTP `GET`). Sie öffnet keinen anderen Dienst im Heimnetz für den Server: Portbereich und Netz sind so eng wie die Liste. |
| S-14 | Programmquellen und Logos gehen denselben Weg. Ein Logo im Heimnetz wird nicht geholt, ausser sein Ziel liegt in einem freigegebenen Bereich. |
| S-15 | Durchgereichtes HLS: Adressen in Listen werden gegen die Adresse nach der Weiterleitung aufgelöst und einzeln geprüft. Der Client sieht nur Kennungen, die der Server vergeben hat; er kann keine Adresse einschleusen. |

### 2.3 Zugriff auf den Strom

| Nr. | Massnahme |
|---|---|
| S-20 | Der Strom verlangt eine gültige Sitzung mit gewähltem Profil (`scoped`). Kein Geheimnis in der Adresse. |
| S-21 | Der Server entscheidet (Regel 12): Live-TV für das Profil ein, Sender in erlaubter Gruppe, erlaubte Tageszeit. Nicht erlaubt heisst 404, nie 403. Das Gerät blendet nur aus, was der Server nicht liefert. |
| S-22 | Das Gerät nennt nur Kennungen von Sendern. Es gibt keine Operation, die eine Adresse vom Gerät annimmt, ausser im Assistenten der Verwaltung. |
| S-23 | Der Browser holt den Strom mit seinem Cookie. Die Antwort trägt keine CORS-Freigabe; fremde Seiten können den Strom nicht lesen. Schreibende Operationen behalten den CSRF-Schutz der bestehenden API. |
| S-24 | Abgemeldete oder gesperrte Sitzungen: Der Server prüft laufende Ströme jede Minute gegen Sitzung, Recht und Tageszeit und schliesst sie. |

### 2.4 Grenzen

| Nr. | Massnahme |
|---|---|
| S-30 | Je Gerätesitzung höchstens zwei Ströme gleichzeitig (der laufende und der neue beim Wechsel) und fünf Warmwünsche. |
| S-31 | `POST /live/warm` und `POST /live/timing` sind je Sitzung begrenzt (`ratelimit`). |
| S-32 | Obergrenzen des Servers für warme und empfangene Sender (`04` Abschnitt 9). |
| S-33 | Der Platzzähler ist die einzige Stelle, die Verbindungen zu einem Zugang öffnet; auch Prüfung und Assistent gehen durch ihn. |
| S-34 | Assistent: höchstens drei Entwürfe gleichzeitig, jeder verfällt nach 30 Minuten. |

### 2.5 Fremde Daten lesen

| Nr. | Massnahme |
|---|---|
| S-40 | M3U: höchstens 50 MB und 200 000 Einträge, Zeilen höchstens 16 KiB. Lesen als Strom, kein ganzes Laden in den Speicher. |
| S-41 | XMLTV: höchstens 100 MB gepackt und 1 GB entpackt; der Entpacker bricht an der Grenze ab. `encoding/xml` löst keine externen Entitäten auf; Namen und Texte sind in der Länge begrenzt. |
| S-42 | Antworten der Xtream-Schnittstelle: höchstens 50 MB; Zahlen kommen dort als Text und werden streng gelesen. |
| S-43 | Logos: höchstens 2 MB, nur Bildformate, die der Server schon für Radio-Logos verarbeitet; gespeichert unter eigener Kennung. |
| S-44 | TS-Leser: feste Paketgrösse, alle Längenfelder gegen das Paket geprüft, kein Speicher nach Angaben aus dem Strom. Für `live/ts`, `live/m3u` und den XMLTV-Leser gibt es Fuzz-Tests. |
| S-45 | Texte aus Listen und Programmdaten (Sendernamen, Titel) sind Daten. Web und Apps geben sie als Text aus, nie als HTML. |

### 2.6 Testbetrieb und Betrieb

| Nr. | Massnahme |
|---|---|
| S-50 | Testbetrieb (Regel 13): Empfang und Abruf von Listen und Programmdaten lesen nur (`GET`, UDP-Empfang) und stehen in `sandboxguard/sites.txt` als «liest nur». Der Server sendet für Live-TV nie mit einer anderen Methode nach aussen. |
| S-51 | Host-Netz (LTV-010): Der Container teilt das Netz des Hosts. Der Server lauscht weiter nur auf seinem Port. Der Assistent nennt die Folge, bevor man den Zusatz einschaltet. |
| S-52 | Kein VPN in Slouchcat (LTV-011): Slouchcat kann nicht erkennen, ob ein VPN des Betreibers steht. Die Verwaltung liest das als Hinweis bei jeder Quelle unter «Erweitert». |

## 3. Rechte

| Wer | Darf |
|---|---|
| Administrator | Live-TV ein- und ausschalten, Quellen, Sender, Programm, Rechte, Diagnose |
| Profil mit Live-TV | Senderliste seiner erlaubten Gruppen sehen, schauen, pausieren, Favoriten, Raster |
| Profil ohne Live-TV | nichts; der Bereich erscheint nicht, jede Operation antwortet 404 |
| Konto ohne gewähltes Profil | nichts |

- Neue Profile ohne Altersgrenze: Live-TV ein, alle Gruppen. Profile mit Altersgrenze: aus, bis die
  Verwaltung es einschaltet (LTV-013).
- Die erlaubte Tageszeit des Profils gilt. Die Grenze für gleichzeitige Streams gilt nicht.
- Favoriten, zuletzt gesehener Sender und Tonspur sind je Profil und für andere Profile unsichtbar.
- Wer bei vollem Zugang abgewiesen wird, sieht die laufenden Sender seiner erlaubten Gruppen, keine Namen.

## 4. Offene Punkte für die Sicherheitsprüfung beim Bau

1. Der WASM-Tondecoder ist fremder Code im Browser: feste Fassung, Herkunft und Prüfsumme im Repo.
2. Der selbst gebaute FFmpeg-Tondecoder in den Apps: nur die drei Decoder einschalten, feste Fassung.
3. HTTP/2 ohne TLS im Heimnetz ist nicht vorgesehen; ohne TLS bleibt es bei HTTP/1.1 mit Reserveverbindung.
