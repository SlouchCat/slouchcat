# ADR 0056: Drei Umgebungen, Kandidat und Freigabe

- Status: **angenommen** mit Frage 38 (28. November 2026). **Gebaut ist Stufe 1** auf dem Zweig
  `claude/drei-umgebungen-stufe-1` (28. und 29. November 2026): der Update-Kanal in Server und Updater-Begleiter, die Anhänge
  des Releases und die Anleitung ohne Versionsnummer. **Noch nicht gebaut** sind die Container und
  Skripte (Stufe 2) und der Release-Weg mit Kandidat, Zeiger und Freigabe-Lauf (Stufe 3); jede Stufe
  beginnt auf Marcos Wort. **Stufe 3 ist gebaut** auf dem Zweig `claude/drei-umgebungen-stufe-3`
  (29. November 2026): `release.yml` ohne «latest» mit Zeiger, `promote.yml`, die Skripte mit
  Selbsttests unter `.github/scripts/` und die Regeln und Dokumente; die Abnahme mit dem ersten
  Kandidaten steht aus. Abweichungen vom Papier: unten «Bau von Stufe 3».
- Quelle: Konzept `docs/planning/29-drei-umgebungen.md` (Fassung 3), **Frage 38** in
  `docs/planning/04-entscheidungen.md` mit Marcos Entscheiden E-1 bis E-4 und den Antworten F-1 bis
  F-11; ADR 0024 (Updater-Begleiter) mit dem Nachtrag vom 28. November 2026; ADR 0057
  (Testbetrieb); ADR 0013 (CI)
- Vertrag **1.45.0** (zusätzlich: `UpdateState.channel`; die Felder des Testbetriebs und des
  Namens stehen in ADR 0057), keine Migration
- Harte Regeln: 7 (Vertrag), 10 (keine Geheimnisse in Logs), 11 (keine Nicht-Ziele: der Kanal wählt
  zwischen zwei festen Adressen und steuert nichts Neues)

## Kontext

CT 190 war bis zu diesem Entscheid Testserver, Abnahmeserver und der Server der Familie zugleich.
Vor einem Release lief dort ein Zweig-Image zur Abnahme; eine Migration eines unfertigen Zweigs
traf damit den echten Bestand, und Migrationen laufen nur vorwärts (Regel 5). Der Release-Lauf
machte einen Tag `vX.Y.Z` sofort zum «latest»-Release, und Update-Prüfung wie Begleiter lasen nur
«latest». Eine Testinstanz konnte ein Release vor der Freigabe also nicht sehen.

Marco will drei Container (produktiv, test, dev), Änderungen ohne CI-Lauf auf dev, das Update auf
test über die Update-Funktion des Servers, und «latest» erst nach seiner zweiten Freigabe
(28. November 2026).

## Entscheid

1. **Drei Umgebungen mit festen Rollen.** Produktiv (CT 190, künftig `slouchcat-prod`) läuft nur mit
   freigegebenen Releases. Test (CT 191) läuft nur mit Releases und prüft den Kandidaten samt
   Update-Schritt an einer frischen Kopie von produktiv. Dev (CT 192) zeigt Zweig-Images ohne CI,
   ebenfalls an einer Kopie. Auf produktiv und auf test läuft nie ein Zweig-Image. Test und dev sind
   nur im Heimnetz erreichbar und laufen im Testbetrieb (ADR 0057).
2. **Die CI fällt nicht weg, sie wandert.** Dev läuft ohne CI. Vor test stehen der Pull Request mit
   grüner CI, der Merge und der Tag. Test prüft so nie einen ungeprüften Stand.
3. **Einmal bauen, dasselbe Paket befördern.** Ein Tag `vX.Y.Z` ist ein **Kandidat**: gebaut,
   signiert, als Vorabversion und ohne «latest» veröffentlicht. Das Image, das test geprüft hat, ist
   das Image, das produktiv bekommt, derselbe Digest. Tags mit Zusatz (`-rc1`) gibt es für diesen
   Weg nicht; sie bleiben Vorabversionen, die niemandem angeboten werden.
4. **Ein Zeiger für den Kanal «Kandidat».** Ein Release mit dem festen Tag `candidate` trägt nur
   `manifest.json`. Seine Adresse ist
   `https://github.com/SlouchCat/slouchcat/releases/download/candidate/manifest.json`. Der
   Release-Lauf ersetzt die Datei bei jedem Kandidaten. Der Abruf in Server und Begleiter
   verarbeitet diese Adresse mit dem vorhandenen Code, samt Ausweichweg über die API; test prüft
   damit auch den Abruf von produktiv.
5. **Freigabe ist ein eigener Lauf.** `promote.yml` startet nur von Hand, prüft die Version gegen
   den Zeiger und die Digests gegen das Release und hängt dann nur Namen um (`:latest`, «latest»).
   Es gibt immer nur einen Kandidaten; ein neuer Tag ersetzt den liegenden. Tag und Freigabe-Lauf
   führt Claude nur auf Marcos ausdrückliches Wort für genau dieses Release aus, oder Marco selbst
   (F-1). Einen Pflichtklick in GitHub gibt es nicht.
6. **Der Update-Kanal ist eine Auswahl aus zwei festen Adressen** (gebaut in Stufe 1). Die
   Einstellung `SLOUCHCAT_UPDATE_CHANNEL` kennt leer oder `stable` (das Manifest von «latest») und
   `candidate` (das Manifest des Zeigers). Server und Begleiter lesen sie. Ein anderer Wert ist ein
   Konfigurationsfehler: Weder der Server noch der Begleiter startet. Eine frei wählbare Adresse
   ausserhalb des Entwicklungsmodus bleibt ausgeschlossen, denn das Manifest bestimmt, welches
   Image läuft (ADR 0024).
7. **Kanal und Adresse zugleich: Der Begleiter startet nicht.** `SLOUCHCAT_UPDATE_MANIFEST_URL`
   behält seine Bedeutung (Server: nur im Entwicklungsmodus; Begleiter: Spiegel und Tests). Sind im
   Begleiter Kanal und Adresse beide gesetzt, bricht er ab. Sonst läse der Server das eine Manifest
   und der Begleiter das andere.
8. **Der Kanal kommt nur aus der Umgebung.** `deploy/compose.yaml` reicht ihn an den Server durch,
   `deploy/compose.updater.yaml` an den Begleiter, je mit leerer Vorgabe. Der Updater ändert in
   `.env` nur die Versionszeilen; der Kanal überlebt jedes Update. Ein Test belegt das Durchreichen
   (`TestComposePassesEnvironmentSettings`).
9. **Sichtbar.** Der Vertrag bekommt additiv `UpdateState.channel` (`stable`, `candidate`).
   Verwaltung › Server zeigt den Fakt «Update-Kanal», wenn er nicht «stabil» ist.
10. **Anhänge und Anleitung** (gebaut in Stufe 1). Am Release hängen neu `Caddyfile` und die
    Vorlage der `.env`. GitHub benennt Anhänge mit führendem Punkt um; die Vorlage heisst als
    Anhang darum `env.example`. `docs/INSTALLATION.md` und `deploy/README.md` nennen keine
    Versionsnummer mehr und holen jede Datei von «latest». Wer neu installiert, erwischt so nie
    einen Kandidaten, und die Anleitung muss je Release nicht mehr angefasst werden.

## Folgen

- **Stufe 1 ist das letzte Release auf dem alten Weg:** Sein Tag wird sofort «latest». Es muss
  zuerst auf produktiv laufen, denn eine Kopie läuft mit der Version von produktiv, und erst diese
  Version kennt Testbetrieb, Name und Kanal.
- Bis Stufe 3 gibt es das Zeiger-Release nicht. Ein Server mit `candidate` bekommt bis dahin auf die
  Update-Prüfung die Antwort «nicht gefunden»; die Prüfung meldet den Fehler und bietet nichts an.
- Versionsnummern können ab Stufe 3 Lücken haben: Ein Kandidat, der nicht freigegeben wird, behält
  seine Nummer, bleibt Vorabversion und bekommt im Titel «nicht freigegeben, ersetzt durch X.Y.Z»
  (F-6). Die Regel «Vertrag = Tag» bleibt.
- `docs/dev/VERTRAEGLICHKEIT.md` misst ab Stufe 3 am zuletzt **freigegebenen** Release.
- Was sich nicht ändert: Es gibt keine Wahl einer bestimmten Version und keinen Rückschritt
  (ADR 0024, Punkt 9). `updater.ValidRelease` und `updater.Newer` bleiben.
- Wer `candidate` auf einem eigenen Server setzt, bekommt Releases vor der Freigabe. Das ist dann
  seine Wahl; die Anleitung sagt es.

## Bau von Stufe 3 (29. November 2026)

- **Das Zeiger-Release legt der Release-Lauf an, wenn es fehlt** (Papier, Abschnitt 6.3: «einmal von
  Hand angelegt»). Gleiches Ergebnis ohne Handgriff: Vorabversion, nie «latest», Titel «Zeiger auf
  den Kandidaten, kein Release», Ziel der Standardzweig. Ein Zeiger-Release, das keine Vorabversion
  ist, hält den Zeiger-Schritt an, bevor er den Zeiger anfasst; das Release `vX.Y.Z` steht dann
  schon als Vorabversion, und ein neuer Start des Laufs setzt den Zeiger, sobald das Zeiger-Release
  wieder eine Vorabversion ist.
- **Ein wiederholter Lauf baut nichts.** Findet der Release-Lauf sein Release schon vor, überspringt
  er Bau und Herkunftsnachweis: Sonst trüge der Image-Tag `X.Y.Z` danach ein Image, das test nie
  gesehen hat. Den Zeiger prüft er mit dem `manifest.json` des vorgefundenen Releases; so repariert
  ein neuer Start einen Lauf, der nach dem Anlegen des Releases scheiterte.
- **Der Zeiger geht nie zurück.** Er bewegt sich zu einer Version über «latest» nur, wenn er keine
  gültige nennt, wenn sie höher ist als seine oder gleich, oder wenn sie auf der Linie von «latest»
  liegt und er auf einer höheren (die Eilkorrektur); ein Release mit dem Vermerk «nicht
  freigegeben» wird nie wieder Zeiger (Konzept 29, Abschnitt 20, C-10 und C-11).
- **`promote.yml` prüft den Herkunftsnachweis strenger als «gültig»:** signiert von `release.yml`
  dieses Repositorys und gebaut aus dem Tag `vX.Y.Z` (`--signer-workflow`, `--source-ref`), und nach
  dem Freigeben, dass `releases/latest` wirklich `vX.Y.Z` ist.
- **«latest» ist kein Server-Release** (etwa ein App-Release nach einer Panne): Release-Lauf und
  Freigabe-Lauf halten an und nennen den Handgriff, statt eine Version zu vergleichen, die keine ist.
- `task server:freeze:x-clients` verlangt `REF` (Papier, Abschnitt 6.5).

## Verworfen

- **Vorabversion `-rc1` für test, danach `X.Y.Z` neu bauen:** Produktiv bekäme ein Image, das test
  nie gesehen hat. Dazu müssten `ValidRelease`, `Newer`, die Namen der Sicherungen und
  `ReleaseFileURL` Zusätze lernen.
- **Der Kanal liest die Liste aller Releases über die API und nimmt das höchste:** ein neuer
  Abrufweg nur für test (test prüfte nicht mehr den Abruf von produktiv), die Grenze von 60
  Abfragen je Stunde ohne Anmeldung, und eine Listenantwort mit Notizen kann die Grössengrenze des
  Abrufs sprengen.
- **Kandidat als gewöhnliches Release mit `--latest=false`:** Bestimmt GitHub «latest» neu, könnte
  es den Kandidaten nehmen. Die Markierung als Vorabversion schliesst das aus.
- **Freie Manifest-Adresse ausserhalb des Entwicklungsmodus:** ein neuer Angriffsweg auf jede
  Installation.
- **Test im Entwicklungsmodus betreiben:** schaltet rund zehn weitere Dinge um; test wäre nicht
  mehr, was produktiv ist.
- **Test mit eigenen Testdaten:** von Marco verworfen (E-2). Die Migration liefe nie am echten
  Bestand.
- **Pflichtklick in GitHub vor Tag und Freigabe-Lauf:** von Marco nicht gewählt (F-1).
- **Kopie über Sicherung und Wiederherstellung der Verwaltung, oder `pct clone`:** mehr bewegliche
  Teile als ein Schnappschuss; ein Klon kopiert auch, was dem Ziel gehören muss.
- **Produktiv aktualisiert sich nach der Freigabe selbst:** nicht bestellt. Marco klickt weiter
  selbst (Entscheid vom 9. November 2026).
- **Die Vorlage als Anhang `.env.example`:** GitHub benennt den Anhang um; die Adresse der
  Anleitung zeigte ins Leere.
