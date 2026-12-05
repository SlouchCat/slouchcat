# Prüfung 2: Sicherheit des Konzepts 30 Live-TV

**Datum:** 5. Dezember 2026
**Art:** unabhängige Prüfung, nicht am Konzept beteiligt. Nur gelesen; kein Code, kein Commit.
**Gelesen:** `02-entscheide.md`, `04` bis `12` (Schwerpunkt `11-sicherheit-und-rechte.md`), dazu die
bestehenden Bausteine `server/internal/netguard`, `secrets`, `logging`, `sandboxguard/sites.txt`,
`api/session.go`, `radio/dialer.go`, `playback/enclosure.go`, `deploy/compose*.yaml`, `deploy/Caddyfile`,
`scripts/env/refresh.sh` und die Regeln 2, 3, 4, 6, 7, 10, 12, 13 aus `CLAUDE.md`.

## Ergebnis

**Gesamtrisiko: MITTEL**, mit zwei Befunden HOCH, die vor der Freigabe in den Text gehören. Das Konzept hat
die richtigen Grundzüge (Prüfung der aufgelösten Adresse beim Verbinden, kein Geheimnis in der Adresse,
404 statt 403, Platzzähler als einzige Stelle, verschlüsselte ganze Adressen). Die Lücken liegen dort, wo
das Konzept fremde Bytes oder fremde Adressen weiterreicht (HLS durchreichen, Weiterleitungen, Assistent
vor der Bestätigung) und dort, wo das Host-Netz bestehende Schutzannahmen der Installation aufhebt.

| Schwere | Zahl |
|---|---|
| KRITISCH | 0 |
| HOCH | 2 |
| MITTEL | 12 |
| NIEDRIG | 9 |

Kurzliste:

| Nr. | Schwere | Befund | Ort |
|---|---|---|---|
| H-1 | HOCH | Host-Netz hebt `compose.https-only.yaml` und die Vertrauensgrenze für `X-Forwarded-For` auf und öffnet den Port auf allen Karten, auch im IPTV-VLAN | `11` S-51, `07` 6.1, LTV-010 |
| H-2 | HOCH | Durchgereichtes HLS: Umschreiben nicht als Positivliste beschrieben; Adressen der Quelle und fremde Ziele erreichen Geräte; fremde Bytes ohne festen Medientyp aus dem Ursprung von Slouchcat | `04` 3.4, `11` S-15, `10` 4.1 |
| M-1 | MITTEL | Keine Grenzen für HLS (Liste, Segment, Zieldauer, Varianten, Schlüssel); HLS fehlt bei den Fuzz-Tests | `11` S-40 bis S-44, `04` 3.1, 3.4 |
| M-2 | MITTEL | Assistent ruft Ziele aus der Liste ab (Stichprobe, `url-tvg`, Logos), bevor Heimnetz-Ziele bestätigt sind | `09` 2.1, 2.2, `08` 3, `07` 6.3 |
| M-3 | MITTEL | `live_allowed_targets` ohne Protokoll und Höchstbreite; «kleinstes Netz» kann weit über die Liste hinausgehen | `11` S-12, S-13, `07` 6.3, `10` 2 |
| M-4 | MITTEL | Globale IPv6-Adressen im Heimnetz und «Adressen des Servers selbst» im Host-Netz nicht abgedeckt | `11` S-11, `07` 9 |
| M-5 | MITTEL | Weiterleitungen tragen Zugangsdaten weiter (Referer, Kopfzeilen, Herabstufung auf HTTP) | `04` 3.1, `07` 4, `11` S-10 |
| M-6 | MITTEL | Schwärzung: `password=`/`username=` und Xtream-Pfade werden vom Redaction-Handler nicht erkannt; Liste kürzer als Regel 10; `logo_url` im Klartext | `11` S-03, `10` 2 |
| M-7 | MITTEL | Testbetrieb: Empfang als «liest nur» eingestuft, obwohl er Plätze beim Anbieter belegt; test und dev tragen die Zugangsdaten von produktiv | `11` S-50, Regel 13 |
| M-8 | MITTEL | «Erlaubte Tageszeit» gibt es im Produkt nicht; das bestehende Schauzeit-Limit (K-5) gilt für Live-TV nicht | `11` S-21, S-24, `04` 6, LTV-013 |
| M-9 | MITTEL | Direktweg: Zugangsdaten über unverschlüsseltes HTTP, an jedes Profil, ohne Widerruf | `04` 7, `11` S-06 |
| M-10 | MITTEL | Keine Schreibfrist für endlose Antworten; S-24 kann einen blockierten Strom nicht schliessen | `04` 3.3, `11` S-24 |
| M-11 | MITTEL | `GET /live/running` und `X-Live-Warm` zeigen jedem Profil, was andere gerade schauen | `10` 4.1, `11` 3, `05` 7 |
| M-12 | MITTEL | Native FFmpeg- und WASM-Decoder verarbeiten fremden Ton; Lieferkette und Härtung erst «beim Bau» | `11` 4, `06` 2.1, 3.1 |
| L-1 | NIEDRIG | Strom-`GET` mit Cookie ohne CSRF-Kopf; fehlende Kopfzeilen `nosniff`, CORP, `private` | `11` S-23, `08` 8 |
| L-2 | NIEDRIG | `list=`, `dir=` und Warmwünsche gegen die Rechte prüfen; 404 vor 409 | `05` 2.3, `10` 4.1 |
| L-3 | NIEDRIG | Entwurf des Assistenten: Bindung, kein Echo, keine Speicherung im Browser, Grenze für Uploads | `10` 4.2, `09` 2 |
| L-4 | NIEDRIG | Logos werden über FFmpeg skaliert (Widerspruch zu LTV-017); Pixelgrenze fehlt | `08` 8, `11` S-43 |
| L-5 | NIEDRIG | Kopfzeilen aus Listen: Positivliste der Namen fehlt | `07` 2 |
| L-6 | NIEDRIG | Ursachen in Diagnose und Log als feste Werte; Felder von `POST /live/timing` begrenzen | `12` 5, `05` 7 |
| L-7 | NIEDRIG | Pausenspeicher: beim Abmelden und Kontowechsel löschen | `06` 4.2 |
| L-8 | NIEDRIG | Keine Grenze je Konto für belegte Empfänger und Plätze; als Restrisiko benennen | LTV-013, `11` S-30 |
| L-9 | NIEDRIG | Xtream-JSON und XMLTV-Zwischendatei: Speicher und Platte | `11` S-42, `08` 4, `04` 9 |

---

## HOCH

### H-1 Host-Netz hebt Schutz der Installation auf

**Ort:** `11` S-51, `07` 6.1, LTV-010; bestehend `deploy/compose.yaml` (Kopfkommentar), `compose.https-only.yaml`,
`Caddyfile`.

**Befund.** S-51 sagt: «Der Server lauscht weiter nur auf seinem Port.» Das stimmt für die Zahl der Ports,
nicht für ihre Erreichbarkeit:

1. `compose.https-only.yaml` schützt heute, indem es `ports` leert («nothing but Caddy reaches the server»).
   Im Host-Netz gilt `ports` nicht; der Server hört mit `SLOUCHCAT_LISTEN=:8096` auf **jeder** Karte des
   Hosts. Der Kopfkommentar von `compose.yaml` nennt die Folge selbst: Mit `SLOUCHCAT_TRUSTED_PROXIES=private`
   kann dann jedes Gerät im Heimnetz `X-Forwarded-For` setzen und die Sperre gegen Anmeldeversuche leeren.
   Dazu kommt Anmeldung über unverschlüsseltes HTTP an Caddy vorbei (Cookie ohne `Secure`).
2. Caddy erreicht `slouchcat:8096` nicht mehr über den Dienstnamen, sobald der Server im Host-Netz läuft.
   Wer es «repariert», stellt meist auf die Host-Adresse um und lässt den Port offen.
3. LTV-010 nennt ausdrücklich eine Karte im IPTV-VLAN (`eth0.10`). Im Host-Netz hört der Server auch dort:
   Die Anmeldeseite von Slouchcat ist dann aus dem Netz des Fernsehanbieters erreichbar.
4. Der Container verliert die Trennung vom Host: Dienste auf `127.0.0.1` des Hosts sind für den Prozess
   erreichbar. Live-TV weist Loopback ab, aber die bestehende Ausnahme der Podcasts (`netguard.Clients.For`,
   lokaler Feed des Administrators) reicht dann bis in den Host.

**Szenario.** Marco schaltet Multicast ein, hängt `compose.hostnet.yaml` an, behält das HTTPS-Profil. Ein
Gerät im WLAN (Gast, kompromittiertes IoT) spricht direkt `http://host:8096`, setzt bei jedem Versuch eine
neue `X-Forwarded-For` und rät Passwörter ohne Bremse.

**Änderung am Text** (S-51 ersetzen, `07` 6.1 ergänzen):

- Der Zusatz `compose.hostnet.yaml` setzt `SLOUCHCAT_LISTEN` auf eine Adresse statt `:8096`: mit HTTPS-Profil
  `127.0.0.1:8096`, und Caddy läuft im selben Zusatz ebenfalls im Host-Netz mit
  `reverse_proxy 127.0.0.1:8096`; ohne HTTPS-Profil die Adresse der Heimnetz-Karte.
- Der Server startet nicht, wenn `SLOUCHCAT_HOST_NETWORK=on`, `SLOUCHCAT_TRUSTED_PROXIES` gesetzt und die
  Adresse in `SLOUCHCAT_LISTEN` keine Loopback-Adresse ist (Abbruch mit klarer Meldung, kein stilles Weiterlaufen).
- Der Assistent zeigt vor dem Einschalten die Liste der Karten, auf denen Slouchcat danach erreichbar ist,
  und warnt bei einer Karte ohne Standard-Route ins Heimnetz (IPTV-VLAN).
- «Vor dem Bau zu prüfen» in `07` 6.1 wird eine Bedingung der Stufe 1 mit Test: «mit Host-Netz und
  HTTPS-Profil antwortet Port 8096 auf der Heimnetz-Adresse nicht».

### H-2 Durchgereichtes HLS: Positivliste, feste Medientypen

**Ort:** `04` 3.4, `07` 5, `10` 4.1 (`GET /live/channels/{id}/hls/{name}`), `11` S-15, F-7.

**Befund.** `04` 3.4 sagt, Segmente und Schlüssel tragen eigene Kennungen und «die Adresse der Quelle
erscheint nie». Wie das erreicht wird, steht nicht da. Ein Umschreiber, der nur `#EXTINF`-Zeilen und
`#EXT-X-KEY` ersetzt und den Rest durchlässt, lässt Adressen in vielen anderen Tags stehen:
`#EXT-X-MAP`, `#EXT-X-MEDIA`, `#EXT-X-I-FRAME-STREAM-INF`, `#EXT-X-SESSION-KEY`, `#EXT-X-SESSION-DATA`,
`#EXT-X-PART`, `#EXT-X-PRELOAD-HINT`, `#EXT-X-RENDITION-REPORT`, `#EXT-X-CONTENT-STEERING`, und über
`#EXT-X-DEFINE` (Variablen, auch `QUERYPARAM`) zusammengesetzte Adressen. Folgen:

1. Adresse und Token der Quelle gehen an jedes Gerät, auch an den Browser und an Kinderprofile (Bruch von F-7).
2. Der Spieler im Gerät (hls.js, Safari, `HlsMediaSource`) ruft die fremde Adresse **selbst** ab. Das ist
   SSRF auf der Seite des Geräts: Eine bösartige Liste lässt Geräte im Heimnetz `http://192.168.1.1/...`
   abrufen. `netguard` im Server sieht davon nichts.
3. Segmente sind fremde Bytes, ausgeliefert aus dem Ursprung von Slouchcat. Übernimmt der Server den
   `Content-Type` der Quelle, kann ein Anbieter oder ein Angreifer auf der unverschlüsselten HTTP-Strecke
   (bei IPTV üblich) `text/html` liefern. Ein Klick auf die Adresse des Segments (Cookie `SameSite=Lax` geht
   bei Navigation mit) führt dann Skript im Ursprung von Slouchcat aus: alle Aufrufe der Verwaltung mit
   CSRF-Kopf. Das Projekt kennt die Lösung schon (`playback/enclosure.go`: `nosniff` und
   `Content-Security-Policy: sandbox; default-src 'none'`), das Konzept nennt sie nicht.
4. Schlüssel (AES-128) gehen über denselben Weg; ihre Länge ist nicht geprüft.

**Änderung am Text** (neue Massnahme S-16 in `11` 2.2, Verweis in `04` 3.4):

> S-16 Durchgereichte HLS-Listen werden nicht umgeschrieben, sondern aus dem gelesenen Modell neu
> geschrieben. Ausgegeben werden nur die Tags einer festen Liste (`EXTM3U`, `EXT-X-VERSION`,
> `EXT-X-TARGETDURATION`, `EXT-X-MEDIA-SEQUENCE`, `EXT-X-DISCONTINUITY-SEQUENCE`, `EXTINF`,
> `EXT-X-DISCONTINUITY`, `EXT-X-PROGRAM-DATE-TIME`, `EXT-X-KEY` mit `METHOD=AES-128` oder `NONE`,
> `EXT-X-MAP`, `EXT-X-MEDIA`, `EXT-X-STREAM-INF`, `EXT-X-INDEPENDENT-SEGMENTS`). Jede Adresse darin ist eine
> Kennung des Servers. Ein Tag mit Adresse, den der Server nicht kennt, und `EXT-X-DEFINE` werden
> verworfen; enthält die Ausgabe trotzdem `://`, antwortet der Server 502. Antworten tragen feste Typen
> (`application/vnd.apple.mpegurl`, `video/mp2t`, `video/mp4`, `application/octet-stream` für Schlüssel),
> nie den Typ der Quelle, dazu `X-Content-Type-Options: nosniff`,
> `Content-Security-Policy: sandbox; default-src 'none'`, `Cache-Control: no-store`. Schlüssel haben
> genau 16 Byte, sonst Störung.

Test dazu: Liste mit jedem bekannten Tag mit `URI=` und mit `EXT-X-DEFINE`; die Ausgabe enthält keine
fremde Adresse. In Go etwa:

```go
// BAD: copy upstream headers and lines
w.Header().Set("Content-Type", upstream.Header.Get("Content-Type"))
// GOOD: fixed type per kind, never the upstream one
h := w.Header()
h.Set("Content-Type", "video/mp2t")
h.Set("X-Content-Type-Options", "nosniff")
h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
h.Set("Cache-Control", "no-store")
```

---

## MITTEL

### M-1 Grenzen für HLS fehlen

**Ort:** `11` S-40 bis S-44, `04` 3.1 (HLS-Kette), 3.4.

**Befund.** Für M3U, XMLTV, Xtream und Logos gibt es Schranken, für HLS keine: Grösse einer Liste, Zahl der
Einträge, Grösse eines Segments (im Arbeitsspeicher gehalten), Höhe von `EXT-X-TARGETDURATION` (bestimmt, wie
lange Segmente im Speicher bleiben und wie oft abgerufen wird), Tiefe von Hauptliste zu Unterliste, Zahl der
Varianten. Eine Quelle (oder ein Angreifer auf HTTP) liefert ein Segment ohne Ende oder `TARGETDURATION:86400`
und füllt den Speicher. Warmhalten und Wiederverbinden wiederholen den Abruf, nach einem Neustart auch; so
entsteht eine Absturzschleife des ganzen Servers.

**Änderung:** S-46 neu: «HLS: Liste höchstens 1 MiB und 10 000 Zeilen; eine Stufe Hauptliste, dann
Medienliste, keine weitere; höchstens 32 Varianten; `TARGETDURATION` 1 bis 30 s, sonst Störung; Segment
höchstens 32 MiB oder das Zehnfache von Bitrate mal Zieldauer, Abbruch beim Lesen; Summe der gehaltenen
Segmente je Sender höchstens 64 MiB und zählt zur Obergrenze der Ringe.» In S-44 die Fuzz-Ziele um
`live/hlspass` (Liste lesen und schreiben), den HLS-Leser der Kette und den RTP-Kopf ergänzen.

### M-2 Assistent ruft Ziele vor der Bestätigung ab

**Ort:** `09` 2.1 und 2.2 (Schritt 2: Stichprobe, Prüfung 5 und 9), `08` 3 («Import: Programmquellen
sofort geholt»), `08` 8 (Logos nach dem Import), `07` 6.3.

**Befund.** Die Bestätigung von Heimnetz-Zielen liegt in Schritt 3. Schritt 2 holt aber schon Stichproben
von bis zu fünf Einträgen, die Programmquellen aus dem Kopf der M3U und tritt Multicast-Gruppen bei. Diese
Adressen stammen aus der Liste, also vom Anbieter, nicht vom Administrator. Offen ist, mit welchem Wähler der
Entwurf arbeitet. Arbeitet er mit der Ausnahme «Quelle liegt im Heimnetz» (wie `netguard.Clients.For` für
Podcasts), dann ruft der Server vor jeder Bestätigung Adressen im Heimnetz ab, die eine fremde Liste nennt.

**Änderung** (`07` 6.3 und `11` S-12 ergänzen): «Vor der Bestätigung gilt im Entwurf nur der Wähler ohne
Freigaben. Einzige Ausnahme ist die eine Adresse, die der Administrator selbst eingegeben hat, ohne
Weiterleitung ins Heimnetz. Einträge, Programmquellen und Logos aus dem Inhalt der Liste, die ins Heimnetz
zeigen, werden in Schritt 2 nicht abgerufen; die Prüfung zeigt sie als «wartet auf Bestätigung». Multicast-
Beitritte in Schritt 2 nur für Gruppen, die der Administrator als Adresse eingegeben hat, oder nach der
Bestätigung.» Den Ablauf so ordnen, dass die Bestätigung vor Prüfung 5, 6 und 9 kommt, wenn die Liste
Heimnetz-Ziele enthält.

### M-3 Freigabemodell zu grob

**Ort:** `11` S-12, S-13; `07` 6.3; `10` 2 (`live_allowed_targets`: `cidr`, `port_from`, `port_to`).

**Befund.**
1. Die Tabelle hat kein Protokoll. S-13 («nur UDP-Empfang und HTTP `GET`») lässt sich daraus nicht
   durchsetzen: Eine Freigabe für einen HTTP-Empfänger gilt technisch auch für jede andere Art des Abrufs,
   etwa Logos und Programmquellen anderer Quellen, die denselben Wähler nehmen.
2. «Das kleinste Netz, das alle Einträge deckt» hat keine Obergrenze. `239.0.0.1` und `239.255.0.1` ergeben
   `239.0.0.0/8`; `239.127.255.255` und `239.128.0.0` ebenso. Bei HTTP-Zielen im LAN (`192.168.1.20` und
   `192.168.1.200`) ergäbe dieselbe Regel `192.168.1.0/24` und gäbe jedem Gerät im Heimnetz frei. Der
   Assistent zeigt aber «Bereich X bis Y», nicht das Netz, das wirklich freigegeben wird.
3. Ein Portbereich «der alle deckt» (`1234` bis `8001`) öffnet jeden Port dazwischen.

**Änderung** (`10` 2 und `07` 6.3):
- Spalte `proto` (`udp_mcast`, `http`) und `kind` des Ziels; der Wähler prüft Protokoll, Adresse, Port.
- Multicast: Bereich als Liste von Präfixen, je höchstens `/24`, nur aus `224.0.0.0/4` ohne `224.0.0.0/24`
  (Steuerverkehr); der Assistent zeigt die Präfixe selbst. HTTP im Heimnetz: nur einzelne Adresse und
  einzelner Port je Zeile (`/32`, `/128`), nie ein Netz, nie ein Bereich.
- Eine Freigabe gehört einer Quelle und gilt nur für Abrufe im Namen dieser Quelle. Im Bau heisst das:
  ein `http.Transport` je Quelle (oder ein `Control`, der die Quelle aus dem Kontext kennt), damit keine
  Verbindung aus dem Vorrat einer Quelle für eine andere wiederverwendet wird.

```go
// GOOD: per-source dial control; the guard sees the resolved address of every dial
d := &net.Dialer{Control: func(network, addr string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return netguard.ErrRefused
	}
	if !netguard.Local(ap.Addr()) && !ownAddr(ap.Addr()) {
		return nil
	}
	if src.Allowed(protoHTTP, ap) { // exact address and port, confirmed for this source
		return nil
	}
	return fmt.Errorf("%w: %s", netguard.ErrRefused, ap.Addr())
}}
```

### M-4 IPv6 im Heimnetz und eigene Adressen

**Ort:** `11` S-11 («die Adressen des Servers selbst»), `07` 9 (Restrisiko wie ADR 0025).

**Befund.** `netguard.Local` erkennt globale IPv6-Adressen im Heimnetz nicht; ADR 0025 hat das für Radio
hingenommen, weil dort Sender aus einem Katalog kommen. Bei Live-TV bestimmt ein Anbieter die Adressen und
kann sie mit jeder täglichen Aktualisierung ändern; ein NAS mit globaler IPv6-Adresse ist für den Server
dann ein «öffentliches» Ziel. «Die Adressen des Servers selbst» prüft `netguard` heute gar nicht. Im
Host-Netz sind das auch die globalen IPv6- und eventuell öffentlichen IPv4-Adressen des Hosts, hinter denen
andere Dienste des Hosts lauschen.

**Änderung** (S-11 ergänzen): «Abgewiesen werden zusätzlich alle Adressen der eigenen Karten und, für
IPv6, die Präfixe der eigenen Karten (`net.InterfaceAddrs`, beim Start und alle 5 Minuten neu gelesen).
Im Host-Netz deckt das das Heimnetz auch für IPv6. Das Restrisiko aus `07` 9 gilt nur noch für Heimnetze
mit mehreren IPv6-Präfixen, die der Server nicht sieht.» Ob das auch für Radio und Podcasts gelten soll,
ist eine eigene Frage.

### M-5 Weiterleitungen tragen Zugangsdaten weiter

**Ort:** `04` 3.1 (HTTP-TS «Weiterleitungen folgen»), `07` 4 (Xtream, fünf Sprünge), `11` S-10.

**Befund.** `net/http` setzt beim Folgen einer Weiterleitung die Kopfzeile `Referer` mit der vorigen Adresse
samt Pfad und Abfrage. Bei Xtream steht das Passwort im Pfad (`/live/benutzer/passwort/<id>.ts`) und in der
Abfrage (`player_api.php?username=&password=`). Jeder Host, auf den weitergeleitet wird, erhält es. Eigene
Kopfzeilen aus der Liste oder aus «Erweitert» gehen ebenfalls mit; nur `Authorization`, `Cookie` und
`WWW-Authenticate` entfernt Go beim Wechsel der Domain. Eine Weiterleitung von HTTPS auf HTTP gibt
Zugangsdaten im Klartext weiter. Das Sprunglimit steht nur bei Xtream, nicht für M3U, XMLTV und Logos.

**Änderung** (S-10 ergänzen): «Alle Abrufe von `internal/live` nutzen ein `CheckRedirect`, das: höchstens
fünf Sprünge erlaubt, `Referer` entfernt, eigene Kopfzeilen nur an denselben Host weitergibt, eine
Herabstufung von HTTPS auf HTTP abweist und jedes neue Ziel auch gegen die Freigabe der Quelle prüft.» Test:
Weiterleitung auf einen zweiten Testserver, der keine Zugangsdaten, keinen `Referer` und keine eigene
Kopfzeile sieht.

```go
// GOOD
client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	prev := via[len(via)-1]
	if prev.URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("redirect downgrades to http")
	}
	req.Header.Del("Referer")
	if req.URL.Host != via[0].URL.Host {
		for name := range sourceHeaders {
			req.Header.Del(name)
		}
	}
	return nil
}
```

### M-6 Lücken der Schwärzung

**Ort:** `11` S-03, S-04; `10` 2 (`live_entries.logo_url`); bestehend `internal/logging/logging.go`.

**Befund.**
1. `logging.RedactString` maskiert in Werten nur Abfrageteile mit den Namen `api_key`, `apikey`, `key`,
   `client_key`, `st`, `dt`, `rt`, `auth`, `token`, `access_token`, `secret`, `sig`, `signature`. Es fehlen
   `password`, `username`, `user`, `pass`, `pwd`, `u`, `p`; die Xtream-Pfade (`/live/<u>/<p>/`,
   `/movie/…`, `/series/…`, `/timeshift/…`) und Benutzerteile `user:pass@host` erkennt es nicht. S-03 setzt
   nur Schlüsselnamen dazu. Jede Adresse, die unter einem anderen Namen (`url`, `target`, im Text einer
   Meldung, in einem eigenen Fehler) ins Log gerät, trägt das Passwort ungeschwärzt.
2. Die Liste in S-03 ist kürzer als Regel 10 in `CLAUDE.md` (dort u. a. `manifesturl`, `keyurl`,
   `sourceheaders`, `setcookie`, `epgurl`, `playlisturl`, Endungen `pass`, `pwd`, `sig`, `auth`).
3. `live_entries.logo_url` liegt im Klartext. Anbieter liefern Logos teils auf ihrem Host mit Token in der
   Abfrage.

**Änderung** (S-03 ersetzen): «Der Redaction-Handler maskiert zusätzlich: Abfrageteile `username`,
`password`, `user`, `pass`, `pwd`, `u`, `p`; den Benutzerteil jeder Adresse; die Pfadteile nach `/live/`,
`/movie/`, `/series/`, `/timeshift/` bis zum letzten Segment. Schlüsselnamen nach Regel 10. Ein Test loggt
eine Xtream-Adresse unter einem neutralen Namen (`target`) und als Fehlertext und findet das Passwort nicht.»
`logo_url` wie die anderen Adressen als `logo_url_enc` speichern oder bei Speicherung den Abfrageteil
verschlüsselt ablegen.

### M-7 Testbetrieb: Empfang ist nicht «liest nur»

**Ort:** `11` S-50, `07` 4 («Im Testbetrieb gelten sie als liest nur»), `08` 3; Regel 13; bestehend
`scripts/env/refresh.sh` (test und dev erhalten die Daten von produktiv samt `secret.key`).

**Befund.** Regel 13 sperrt Wirkung nach aussen. Ein Abruf eines Stroms ist zwar `GET`, belegt aber einen
Platz beim Anbieter. test (CT 191) und dev (CT 192) haben nach `refresh.sh` dieselben Xtream-Zugänge wie
produktiv, aber je einen eigenen Platzzähler. Läuft auf test ein Warmhalter, die Stichprobe des Assistenten
oder die tägliche Aktualisierung, sieht der Anbieter mehr Verbindungen als `max_connections`: Abweisung der
Zuschauer zuhause oder Sperre des Zugangs. Multicast-Beitritte von test gehen ins selbe Netz.

**Änderung** (S-50 ersetzen): «Im Testbetrieb sind Empfänger für Quellen mit Zugangsdaten oder Limit
gesperrt (`model.ErrSandbox`, Zuschauer bekommen 409 `sandbox`), ebenso Warmhalten, Stichprobe und
Testbild für diese Quellen. Erlaubt bleiben Quellen ohne Zugangsdaten und Multicast. Abruf von Listen und
Programmdaten bleibt «liest nur». In `sandboxguard/sites.txt`: Empfänger mit Limit «gesperrt» mit Test
`TestSandboxLiveLimitedSourceBlocked`, Listen und Programm «liest nur».» Falls Marco test bewusst mit echtem
Empfang prüfen will, ist das ein eigener Schalter in der Umgebung, nie in der Datenbank.

### M-8 «Erlaubte Tageszeit» gibt es nicht; Schauzeit-Limit umgehbar

**Ort:** `11` S-21, S-24, Abschnitt 3; `04` 6; LTV-013; `09` (Rechte, Zustände).

**Befund.** Das Konzept verlässt sich auf eine «erlaubte Tageszeit des Profils». Im Code habe ich keine
gefunden. Es gibt K-5, ein **tägliches Schauzeit-Limit** in Minuten (`model.ErrWatchLimit`, Antwort 403
`watch_limit_reached`), und `01-analyse.md` nennt es «Tageszeit (K-5)». Das Konzept sagt nicht, ob
Live-Minuten auf dieses Limit zählen. Zählen sie nicht, umgeht ein Kinderprofil sein Limit über Live-TV.
Profile mit Schauzeit-Limit, aber ohne Altersgrenze, haben Live-TV ab Werk eingeschaltet (LTV-013).
**Unsicher:** Falls eine Tageszeit-Regel in einem anderen Zweig liegt, gilt nur der zweite Teil.

**Änderung:** «Tageszeit» durch «tägliches Schauzeit-Limit (K-5)» ersetzen, oder die Tageszeit als neue
Funktion ausdrücklich benennen (dann Entscheid nötig). Dazu: «Live-Minuten zählen auf das Schauzeit-Limit;
der Server schreibt den Verbrauch im Takt der Prüfung aus S-24 (jede Minute), ohne Schreibzugriff im
Abruf. Ist das Limit erreicht, schliesst der Server den Strom; neue Abrufe bekommen die bestehende Antwort
`watch_limit_reached`.» Den Widerspruch 404 (S-21) gegen 403 (bestehend) klären: Das Limit ist kein
«Sender existiert nicht».

### M-9 Direktweg

**Ort:** `04` 7, `11` S-06, `10` 4.1 (`GET …/direct`), F-8.

**Befund.**
1. Die Antwort enthält Adresse und Zugangsdaten. Läuft Slouchcat ohne TLS (im Heimnetz üblich), liest jeder
   im WLAN sie mit. Die App spricht danach die Quelle direkt an, unterwegs aus fremden Netzen.
2. Jedes Profil mit Recht auf den Sender bekommt sie, auch ein Kinderprofil auf dem Handy.
3. Ausschalten des Direktwegs widerruft nichts; das Konzept sagt das nicht.
4. Mit Xtream-Zugangsdaten kann ein Nutzer den ganzen Zugang ausserhalb von Slouchcat nutzen (Film,
   Serien, weitere Geräte), was den Platzzähler aushebelt. LTV-003 sperrt nur «Quellen mit Limit»; bei
   Quellen ohne eingetragenes Limit greift das nicht.

**Änderung** (S-06 ergänzen): «`GET …/direct` antwortet nur über TLS (sonst 404) und nur Profilen ohne
Altersgrenze. Gesperrt für Xtream-Quellen, auch ohne eingetragenes Limit. Beim Einschalten zeigt die
Verwaltung: Ausschalten widerruft nichts, die Zugangsdaten müssen beim Anbieter gewechselt werden.»

### M-10 Endlose Antworten ohne Schreibfrist

**Ort:** `04` 3.3 («Langsamer Zuschauer»), `11` S-24, S-30; bestehend `cmd/slouchcat/main.go` (kein
`WriteTimeout`, richtig für Ströme).

**Befund.** Die Regel für langsame Zuschauer arbeitet am Lesezeiger im Ring. Ein Gerät, das gar nicht mehr
liest (TCP-Fenster null), lässt den `Write` im Handler hängen; der Zeiger wird nie geprüft, die Goroutine
und der Platz in S-30 bleiben belegt. S-24 («schliesst sie») braucht eine Möglichkeit, einen hängenden
`Write` abzubrechen. Dasselbe gilt für den Server als Leser bei Quellen, die Daten tröpfeln.

**Änderung** (`04` 3.3 ergänzen): «Jeder Schreibvorgang an einen Zuschauer hat eine Frist
(`http.ResponseController.SetWriteDeadline`, 10 s je Bündel). Abgelaufene Frist schliesst die Verbindung.
S-24 schliesst über den Kontext des Abrufs und die Frist, nicht über den nächsten Schreibversuch. Empfänger
haben eine Lesefrist von 2 s je Paketbündel (passt zu `gestört` nach 2 s).»

### M-11 Sehverhalten anderer Profile sichtbar

**Ort:** `10` 4.1 (`GET /live/running`, Kopf `X-Live-Warm`), `11` 3 («sieht die laufenden Sender»),
`05` 7.

**Befund.** `11` 3 sagt, Favoriten und zuletzt gesehener Sender sind für andere Profile unsichtbar.
`GET /live/running` ist aber eine eigene, jederzeit aufrufbare Operation und zeigt jedem Profil, welche Sender
im Haushalt gerade laufen. `X-Live-Warm: 1` verrät dazu, ob jemand einen Sender in den letzten 60 s geschaut
oder fokussiert hat. Ein Profil kann so andere Profile laufend beobachten.

**Änderung:** `GET /live/running` streichen; die Liste steht nur im Körper der Antwort `409
live_source_full` und enthält nur Sender **dieses** Zugangs aus den erlaubten Gruppen. `X-Live-Warm` nur in
der Antwort für Administratoren oder nur dann, wenn das Profil selbst den Sender warm gewünscht hat; die
Messung in `05` 7 kann den Wert auch im Server zur Zeitmarke legen statt im Kopf der Antwort.

### M-12 Fremder Ton in nativen und WASM-Decodern

**Ort:** `11` 4 (Punkte 1 und 2 «beim Bau»), `06` 2.1, 3.1.

**Befund.** Die Bytes des Tons kommen unverändert vom Anbieter (oder von jedem, der auf der HTTP-Strecke
oder im Multicast-Segment einspeisen kann: ohne Quellfilter nimmt der Socket Pakete jedes Absenders der
Gruppe an). FFmpeg in C dekodiert sie im Prozess der App, die das Bearer-Token und im Direktweg die
Zugangsdaten hält. AC-3/E-AC-3 hatten in FFmpeg mehrfach Speicherfehler. Der WASM-Decoder ist eingesperrt,
läuft aber im Worker mit Cookie-`fetch` im Ursprung von Slouchcat. Herkunft, Fassung und Aktualisierung
sind Sicherheitsanforderungen, keine Bauentscheide.

**Änderung** (`11` 4 in Massnahmen S-60 bis S-62 umwandeln):
- S-60 FFmpeg für die Apps: `--disable-everything --enable-decoder=ac3,eac3,mp2,mp2float,mp3,mp3float`
  (genaue Liste in Stufe 0), keine Demuxer, kein Netz; mit `-fstack-protector-strong`,
  `-D_FORTIFY_SOURCE=2`, PIE; Quelle mit SHA-256 im Repo; Sicherheitsmeldungen zu den eingeschalteten
  Decodern werden beobachtet und innert 14 Tagen in einer App-Fassung nachgezogen.
- S-61 WASM-Decoder: Fassung und SHA-256 im Repo, Bau in der CI aus Quelle, kein Laden von fremden Hosts,
  kein `eval` im Klebecode; nötige CSP-Ergänzung (`'wasm-unsafe-eval'`) nur für den Worker benennen.
- S-62 Multicast mit bekanntem Absender nutzt den Beitritt mit Absender; sonst prüft der Empfänger, dass alle
  Pakete einer Gruppe vom ersten gesehenen Absender kommen, und zählt fremde als Fehler.

---

## NIEDRIG

### L-1 Strom-`GET` und Kopfzeilen

**Ort:** `11` S-23, `04` 3.3, `08` 8 (Logos «lange Gültigkeit»).

Der Strom-Abruf startet Empfänger, Warmwünsche und belegt Plätze; er ist also nicht wirkungsfrei. Mit
`SameSite=Lax` sendet der Browser das Cookie bei einer Navigation von einer fremden Seite mit: Eine fremde
Seite kann Fenster auf `stream.ts?list=…` öffnen und Plätze und die Obergrenze von 32 Empfängern belegen.
Andere Ursprünge derselben Site (anderer Port auf demselben Host) bekommen das Cookie auch bei
Unterabrufen. Weil der Browser den Strom mit `fetch` holt, kann er den CSRF-Kopf mitschicken.

**Änderung:** «Strom, HLS und `warm` verlangen bei Cookie-Sitzungen `X-Requested-With: Slouchcat` oder
`Sec-Fetch-Site: same-origin`. Alle Antworten von Live-TV tragen `X-Content-Type-Options: nosniff` und
`Cross-Origin-Resource-Policy: same-origin`. Logos `Cache-Control: private, max-age=…, immutable`, nie
`public`, damit ein vorgeschalteter Dienst (Cloudflare) sie nicht für alle zwischenspeichert.»

### L-2 Parameter und Reihenfolge der Prüfungen

**Ort:** `05` 2.3 (`list=`, `dir=`), `10` 4.1 (Fehler 404, 409).

`list=` nennt eine Gruppe oder die Favoriten; ohne Prüfung könnten Nachbarn aus einer nicht erlaubten Gruppe
warm werden (Rechenzeit, Plätze, Nebenkanal über `X-Live-Warm`). **Änderung:** «`list=` gilt nur für
erlaubte Gruppen, sonst wie `all` der erlaubten Sender; `POST /live/warm` für einen nicht erlaubten Sender
antwortet 404. 404 wird vor 409 `live_source_full` und 409 `live_unplayable` geprüft.»

### L-3 Entwurf des Assistenten

**Ort:** `10` 4.2, `09` 2.

**Änderung:** «Ein Entwurf gehört der Sitzung, die ihn anlegt; Kennung zufällig (128 Bit). `GET` eines
Entwurfs gibt Adresse und Zugangsdaten nur gekürzt zurück (wie S-02). Das Passwortfeld ist kein Entwurf der
Seite nach S-17 und landet nie in `localStorage` oder `sessionStorage`. Der Upload einer M3U- oder XMLTV-
Datei hebt die Körpergrenze von 64 KiB nur für diese zwei Operationen an (50 und 100 MB), gestreamt in eine
Zwischendatei.»

### L-4 Logos über FFmpeg

**Ort:** `08` 8 («auf eine einheitliche Grösse verkleinert»), `11` S-43, LTV-017 («FFmpeg kommt in Live-TV
nicht vor»).

Radio-Logos werden über `transcode.ScaleImage` skaliert, also mit FFmpeg. Das widerspricht dem Satz in
LTV-017 und bringt fremde Bilder in einen weiteren C-Decoder. **Änderung:** entweder den Satz auf «kein
FFmpeg im Weg des Stroms» genau fassen, oder die Logos in Go dekodieren. Vor dem Dekodieren
`image.DecodeConfig` mit Höchstmass (etwa 4096 × 4096) prüfen, damit 2 MB komprimiert nicht zu
Gigabyte im Speicher werden.

### L-5 Kopfzeilen aus Listen

**Ort:** `07` 2 (`#EXTVLCOPT`, `Adresse|User-Agent=X&Referer=Y`).

**Änderung:** «Aus Listen übernommen werden nur `User-Agent`, `Referer` und `Origin`. `Host`, `Cookie`,
`Authorization`, `X-Forwarded-*` und alle anderen nur von Hand unter «Erweitert».»

### L-6 Diagnose und Log

**Ort:** `12` 5 (Ereignisse «als strukturierte Zeilen ins Log»), `05` 7 (`POST /live/timing`).

**Änderung:** «Die Ursache eines Ereignisses ist ein fester Wert (`timeout`, `http_status`, `refused`,
`tls`, `no_keyframe`, …) mit Zahl, nie ein Text der Quelle. `POST /live/timing` nimmt nur Zahlen und
Kennungen an, höchstens 1 KiB; Fehlertexte des Geräts als feste Werte.»

### L-7 Pausenspeicher im Gerät

**Ort:** `06` 4.2.

OPFS gehört dem Ursprung, nicht dem Konto. **Änderung:** «Abmelden und Profilwechsel löschen `live/` in
OPFS und `cacheDir/live`, wie Senderwechsel und Schliessen.»

### L-8 Keine Grenze je Konto

**Ort:** LTV-013 («Grenze für gleichzeitige Streams gilt nicht»), `11` S-30, `04` 9.

S-30 begrenzt je Gerätesitzung; Sitzungen je Konto sind unbegrenzt. Ein Konto kann über mehrere Sitzungen
alle Plätze eines Zugangs oder alle 32 Empfänger halten, und «kein Zuschauer verliert seinen Sender».
Marcos Entscheid gilt; **Änderung:** das Restrisiko in `11` benennen, und F-4 («Schaust du noch?») auch bei
voller Obergrenze der Empfänger anwenden, nicht nur bei Quellen mit Limit.

### L-9 Grosse Antworten

**Ort:** `11` S-42, `08` 4, `04` 9 («Platte: keine Zugriffe»).

**Änderung:** «Xtream `get_live_streams` wird mit `json.Decoder` Eintrag für Eintrag gelesen, nicht als
Ganzes.» Die XMLTV-Zwischendatei für den zweiten Durchgang (bis 1 GB) liegt auf der Platte des Servers und
widerspricht `04` 9; Ort (`cache`), Grenze und Löschen nach dem Abruf nennen.

---

## Widersprüche zwischen dem Sicherheitspapier und den anderen Papieren

| Aussage in `11` | Widerspruch | Befund |
|---|---|---|
| S-51 «lauscht weiter nur auf seinem Port» | `07` 6.1 offen, `compose.https-only.yaml` wirkt im Host-Netz nicht | H-1 |
| S-15 «Client sieht nur Kennungen» | `04` 3.4 beschreibt kein Verfahren | H-2 |
| S-12 «Bereich kann nicht ausweiten» | `07` 6.3 «kleinstes Netz» ohne Obergrenze | M-3 |
| S-12 Bestätigung im Assistenten | `09` 2.1: Abrufe aus der Liste in Schritt 2, Bestätigung in Schritt 3 | M-2 |
| S-11 «Adressen des Servers selbst» | `netguard` kennt keine eigenen Adressen | M-4 |
| S-50 «liest nur» | Empfang belegt Plätze beim Anbieter | M-7 |
| S-21, S-24 «erlaubte Tageszeit» | Produkt kennt nur das Schauzeit-Limit K-5 | M-8 |
| Abschnitt 3 «für andere Profile unsichtbar» | `10` 4.1 `GET /live/running`, `X-Live-Warm` | M-11 |
| S-33 Platzzähler einzige Stelle | `08` 9: `xmltv.php` und `player_api.php` laufen am Zähler vorbei (nicht belegt, ob sie zählen) | in Stufe 0 klären; ohne eigenen Befund |
| LTV-017 «kein FFmpeg» | `08` 8 Logos über `transcode` | L-4 |
| `04` 9 «Platte: keine Zugriffe» | `08` 4 Zwischendatei | L-9 |

## Was so bleiben soll

Nur genannt, wo es eine Änderung begründet oder verhindert:

- **Kein Token in der Adresse** (`04` 6, S-20): richtig. Mit L-1 (CSRF-Kopf bei `fetch`) braucht es kein
  kurzlebiges Token.
- **Prüfung der aufgelösten Adresse beim Verbinden** (S-10) mit `Control` des Wählers: richtig und schützt
  gegen DNS-Rebinding. Die Änderungen in M-3 bis M-5 bauen darauf auf, nicht daneben.
- **Verschlüsselung der ganzen Adresse** (S-01): richtig, weil Anbieter Geheimnisse im Pfad tragen.
- **Eigener OkHttp-Client ohne Anmeldung im Direktweg** (`06` 2): richtig; nicht zusammenlegen.
- **Kein Empfang an einem Port des Servers** (`udp://` ohne `@`, `07` 2) und **Socket an Gruppe gebunden**
  mit `IP_MULTICAST_ALL=0` (`07` 6.5): richtig; im Host-Netz nimmt so kein Socket Unicast von beliebigen
  Absendern an.

## Wo ich unsicher bin

- M-8: Ich habe im Code und in Spec, Plan und ADR keine Regel «erlaubte Tageszeit» gefunden, nur K-5. Liegt
  sie anderswo, entfällt der erste Teil.
- H-1: Wie Compose `ports` und `network_mode: host` zusammen behandelt, habe ich nicht ausgeführt; die
  Aussage zum offenen Port folgt aus `network_mode: host` selbst.
- M-12: Welche FFmpeg-Decoder MP2 tatsächlich abdecken (`mp2` oder `mp3`), klärt Stufe 0; für die Sicherheit
  zählt nur, dass genau diese und keine weiteren eingeschaltet sind.
- Abhängigkeitsprüfung (`govulncheck`, `pnpm audit`) ist hier nicht gelaufen: Es gibt noch keinen Code und
  keine neuen Abhängigkeiten. Sie gehört an den Anfang von Stufe 1, sobald mpegts.js, der WASM-Decoder und
  der FFmpeg-Bau festgelegt sind.
