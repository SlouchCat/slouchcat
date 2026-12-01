# Konzept 28 · Live-TV

Stand: 1. Dezember 2026 · Fassung 3 · Status: **Konzept freigegeben (29. November 2026); Baufreigabe der Stufen 0 bis 6 am 29. November 2026 (dritter
Nachtrag zu Frage 37) und der Stufe H (vierter Nachtrag), Bau läuft: Stufen 0, 1a, H, 1b, 2, 3 und 4 gemergt
(Kandidaten `v1.46.0` bis `v1.51.0`), Stufe 5 im Bau, Stufe 6 offen. Die Stufen L, W und E haben keine
Baufreigabe. Übersicht: `docs/dev/CURRENT_STATUS.md`.** Marcos
Antworten auf alle 69 Fragen (28. November 2026) sind eingearbeitet; die acht Festlegungen des Koordinators
beim Nachzug hat Marco am 29. November 2026 bestätigt.

Slouchcat soll einen eigenen Bereich für Internetfernsehen bekommen: IPTV-Quellen, Sender, Programmzeitschrift,
schnelles Umschalten, persönliches Timeshift und Aufnahmen. Dieses Konzept ist die Antwort auf Marcos Auftrag vom
28. November 2026 mit 21 verbindlichen Grundsatzentscheiden (LTV-001 bis LTV-021). Es umfasst Analyse, Recherche,
Fach- und Technikkonzept, Sicherheits- und Testkonzept, Umsetzungsplan und klickbare Mockups für Web-App,
Android TV und Handy-App.

**Zwei Schritte brauchen Marcos Wort:** das Konzept annehmen («Konzept freigegeben») und danach je Stufe den Bau erlauben («Baufreigabe»). Das Konzept hat Marco am 29.
November 2026 freigegeben und am selben Tag die Baufreigabe der Stufen 0, 1a, 1b, 2, 3, 4, 5 und 6 erteilt; die
Messungen der Stufe V hat er ersatzlos gestrichen, sie sind kein Tor mehr (dritter Nachtrag zu Frage 37). Stufe H
hat er am selben Tag freigegeben, gebaut direkt nach 1a (vierter Nachtrag). Für die Stufen L, W und E entsteht bis
zu ihrer Baufreigabe kein Code, keine Migration und kein Vertrag (`CLAUDE.md` Regel 11).

## Für Marco: in dieser Reihenfolge

1. **Mockups ausprobieren:** `docs/planning/mockups/28-live-tv/index.html` doppelklicken (kein Server nötig).
   Vier Einstiege: Web-App, Verwaltung, Fernseher mit Fernbedienung, Handy und Tablet. Oben in jedem Mockup
   schaltet «Zustände» Profil, Rechte und Störungen um. Rundgang und Grenzen: [`19-mockups.md`](19-mockups.md).
2. **Deine Antworten gegenlesen:** [`20-offene-entscheidungen.md`](20-offene-entscheidungen.md), Abschnitt
   «Deine Antworten vom 28. November 2026». Alle 69 Fragen sind beantwortet und in den Papieren und Mockups
   nachgezogen. Die Tabelle «Festlegungen des Koordinators beim Nachzug» (NF-1 bis NF-8) nennt acht Stellen,
   an denen mehr festgelegt werden musste, als du gesagt hast; du hast sie am 29. November 2026 alle bestätigt.
   Weiter wichtig ist Teil C.3 «Was du beisteuern musst» (echte Quellen für Messungen, Zeit auf der Testinstanz,
   Messungen am Pixel und am Fernseher).
3. **Was wo vom Auftrag abweicht:** [`02-grundsatzentscheide.md`](02-grundsatzentscheide.md): deine 21 Entscheide,
   deine Antworten, was am Auftrag nicht zum Repo passte (er war für das alte Repo geschrieben), die **fünf
   Abweichungen vom Wortlaut deines Auftrags auf dein Wort** (Abschnitt 3.2) und die benannten Ausnahmen von
   bestehenden Regeln.
4. **In welchen Schritten gebaut würde:** [`18-umsetzungsplan.md`](18-umsetzungsplan.md).
5. **Wie geprüft wurde und was die Prüfer fanden:**
   [`23-agent-einsatz-und-reviews.md`](23-agent-einsatz-und-reviews.md).

## Was du wissen solltest, bevor du liest

- **Nichts ist gemessen.** Die Zielwerte fürs Umschalten (unter 1, 1, 3 und 5 Sekunden) sind zu prüfende
  Grössen. Ob ein noch nicht empfangener Sender in 3 Sekunden da ist, hängt vor allem an der Quelle
  (Abstand der Schlüsselbilder), nicht am Server. Die Messversuche vor dem Bau hast du am 29. November 2026
  gestrichen; was nicht stimmt, zeigt sich im Betrieb und wird dann korrigiert.
- **Im Browser läuft vieles nur mit Umwandlung.** Typische IPTV-Sender (Zeilensprung, Ton in MP2 oder AC-3,
  HEVC) kann der Browser nicht direkt abspielen. Auf kleiner Hardware begrenzt das die Zahl der
  Web-Zuschauer; die Android-Apps sind besser dran.
- **Einige Punkte des Auftrags kommen spät oder hängen an Messungen:** DASH und HLS mit fMP4, RTSP und RTMP,
  UDP/Multicast (braucht eine Netzänderung am Container), Untertitel im Browser, Erkennung eingefrorener
  Bilder. Jede dieser Stellen ist eine Frage in `20`.
- **Safari, iPhone und iPad werden gebaut, aber nicht geprüft und nicht zugesagt** (deine Antwort E-28-12), weil
  kein Gerät da ist. **Fire TV** bleibt Nicht-Ziel (E-28-60).
- **Jede Stufe liefert Web-App, TV-App und Handy-App** (deine Antwort E-28-01). Dadurch wird jede Stufe grösser
  und dauert länger.
- **Sicherheit:** Fremde Live-Daten werden nur umgewandelt, wenn die Abschottung von FFmpeg auf dem Server
  wirkt. Lokal wirkt sie (abgebrochener Versuch V-4); auf pve2, dem Host von dev, test und produktiv, ist Landlock
  sehr wahrscheinlich nicht aktiv. Dort gibt es darum nur den Direktweg ohne Umwandlung (E-28-04 (b)).

## Die Dokumente

| Datei | Inhalt |
|---|---|
| [`01-bestandsanalyse.md`](01-bestandsanalyse.md) | Was es heute gibt (gebaut, teilweise, nur spezifiziert, fehlt), am Code geprüft |
| [`02-grundsatzentscheide.md`](02-grundsatzentscheide.md) | Die 21 Entscheide, Abweichungen Auftrag ↔ Repo, Marcos Antworten, benannte Ausnahmen |
| [`03-fachkonzept.md`](03-fachkonzept.md) | Fachspezifikation: jede Zeile des Auftrags als Anforderung `LTV-nnn.mm`, Detailregeln |
| [`04-architektur.md`](04-architektur.md) | Architektur: tragende Entscheide T-1 bis T-29, Komponenten, Lebenszyklus, Überlast, massgebliche Werte |
| [`05-streaming-und-fast-zapping.md`](05-streaming-und-fast-zapping.md) | Empfang je Protokoll, Verteilung, Auslieferung je Client, Umschaltkette, Benchmark, Überwachung |
| [`06-ablaeufe.md`](06-ablaeufe.md) | Lebenszyklus und die 18 Situationen des Auftrags als Sequenzdiagramme |
| [`07-datenmodell.md`](07-datenmodell.md) | Tabellen, Beziehungen, Rechte, Import, Aufbewahrung (Entwurf, keine Migration) |
| [`08-api.md`](08-api.md) | Operationen, Modelle, Fehler, Streaming-Endpunkte, Verträglichkeit (Entwurf, kein Vertrag) |
| [`09-epg.md`](09-epg.md) | Programmdaten: Quellen, Import, Zuordnung, Suche, Erinnerungen |
| [`10-timeshift.md`](10-timeshift.md) | Persönliches Timeshift |
| [`11-dvr.md`](11-dvr.md) | Aufnahmen: Planung, Schreiben in Originalqualität, Kontingent, Privatsphäre |
| [`12-sicherheit.md`](12-sicherheit.md) | Bedrohungsmodell, Massnahmen mit Testfall, Restrisiken |
| [`13-ressourcen-und-performance.md`](13-ressourcen-und-performance.md) | Rechnungen für Bandbreite, Speicher, Umwandlungen; Überlast; Messplan |
| [`14-oberflaeche.md`](14-oberflaeche.md) | Zuschauerseiten für Web, Handy-App und TV |
| [`15-administration.md`](15-administration.md) | Verwaltungsseiten |
| [`16-client-kompatibilitaet.md`](16-client-kompatibilitaet.md) | Matrizen: Protokolle, Container, Codecs, Funktionen je Client |
| [`17-test-und-abnahme.md`](17-test-und-abnahme.md) | Testarten, Abnahmekriterien `AK-L-nnn`, Benchmark, Abnahme je Stufe |
| [`18-umsetzungsplan.md`](18-umsetzungsplan.md) | Stufen V, 0, 1a, 1b, 2, 3, H, 4, 5, 6, L, W, E und die Apps |
| [`19-mockups.md`](19-mockups.md) | Mockups öffnen, Rundgang, Abdeckung, Abweichungen, Grenzen |
| [`20-offene-entscheidungen.md`](20-offene-entscheidungen.md) | Fragen an Marco, offene technische Punkte, Messungen, Risiken |
| [`21-aenderungen-an-dokumenten.md`](21-aenderungen-an-dokumenten.md) | Was an Regel 11, Spec, Plan, Vision, Entscheidungsprotokoll und ADR geändert wurde |
| [`22-anforderungsmatrix.md`](22-anforderungsmatrix.md) | Rückverfolgung Entscheid → Anforderung → Dokument → Abnahmekriterium → Stufe |
| [`23-agent-einsatz-und-reviews.md`](23-agent-einsatz-und-reviews.md) | Welche Agents mit welchem Modell, was geprüft wurde, was gefunden und behoben |
| [`24-recherche-und-quellen.md`](24-recherche-und-quellen.md) | Recherche, Vergleichssysteme, Bibliotheken, Quellen und ihre Verlässlichkeit |
| `anhang/auftrag-2026-11-28.md` | Der Auftrag im Wortlaut |
| `anhang/reviews/` | Die unabhängigen Reviews im Wortlaut (1 bis 7 zum Entwurf, zwei Berichte «Review 8» und die Schlussprüfung «Review 9» zum Nachzug der Antworten) |
| `anhang/nachpruefung-quellen.md` | Nachprüfung der Rechercheaussagen an Primärquellen |

Ausserhalb dieses Ordners: Frage 37 in `docs/planning/04-entscheidungen.md`, ADR 0046 (angenommen am 29. November 2026) in
`docs/adr/`, der Nachtrag in `docs/spec/01-anforderungen-v1.md`, Regel 11 in `CLAUDE.md`.

## Kennungen

`LTV-001` … `LTV-021` Grundsatzentscheide · `LTV-nnn.mm` Anforderungen · `DR-nn` Detailregeln ·
`T-n` tragende technische Entscheide · `SM-nn` Sicherheitsmassnahmen · `AK-L-nnn` Abnahmekriterien ·
`LS-`/`LA-`/`LD-` Seiten und Dialoge · `E-28-nn` Fragen an Marco · `OT-28-nn` offene technische Punkte ·
`M-n`, `V-n` Messungen und Versuche. Die Kennungen tragen in diesen Papieren den Status «spezifiziert»; was davon gebaut ist, steht je Stufe in `docs/dev/CURRENT_STATUS.md`.

## Bilder

Die Mockups zeigen echte Senderlogos und Bilder nur, wenn der lokale Bildsatz vorhanden ist
(`~/.local/share/slouchcat-design/media/live-tv-2026-11-28`, verlinkt als
`docs/planning/mockups/28-live-tv/shared/img`). Diese Bilder gehören den Rechteinhabern: nie in Git, nie in
öffentliche Artefakte oder Texte. Ohne Bildsatz zeigen die Mockups Initialen und Flächen.
