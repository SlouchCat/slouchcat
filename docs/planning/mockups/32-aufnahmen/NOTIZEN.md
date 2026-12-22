# Mockup zu Konzept 32 (Aufnahmen): Notizen

## Die Datei

- Titel im Dokument: «SlouchCat – DVR Design & Statistiken · V3».
- Datei: `SlouchCat_DVR_Mockups_V3.html`, Fassung V3, von Marco geliefert am 20. Dezember 2026.
- Grösse: 3 369 217 Bytes.
- SHA-256: `2f8b31875d436419872ceb539dfdc80e49e83123f232ecdb3dc5387733487cf1`.
- Rolle: das freigegebene Mockup aus Marcos Auftrag vom 19. Dezember 2026 und damit die verbindliche visuelle
  Grundlage von Konzept 32 (`docs/planning/32-aufnahmen/README.md`, Abschnitt 14.1).

## Warum sie nicht in Git liegt

Die Datei bettet echte Cover, Standbilder und Senderlogos ein und sagt selbst, dass sie nicht ins öffentliche
Repository gehört. Sie bleibt darum ausserhalb von Git. Nichts aus ihr (Bilder, Bildadressen) kommt ins
Repository, in ein Artefakt oder ins Produkt. Die `.gitignore` in diesem Ordner lässt den Link und einen Ordner
`img` aus.

## Wo sie liegt und wie man den Link wiederherstellt

Die Datei liegt nur lokal, schreibgeschützt, unter
`~/.local/share/slouchcat-design/mockups/32-aufnahmen/SlouchCat_DVR_Mockups_V3.html`. In diesem Ordner zeigt
der Link `SlouchCat_DVR_Mockup.html` darauf (der Name, den der Auftrag nennt). Fehlt der Link, etwa in einem
neuen Arbeitsbaum, stellt man ihn im Wurzelordner des Arbeitsbaums so wieder her:

```sh
ln -s ~/.local/share/slouchcat-design/mockups/32-aufnahmen/SlouchCat_DVR_Mockups_V3.html docs/planning/mockups/32-aufnahmen/SlouchCat_DVR_Mockup.html
```

Ob die lokale Datei die richtige ist, zeigt `sha256sum` gegen den Wert oben.

## Was sie zeigt

Eine einzige Seite ohne Serververbindung, mit Beispieldaten:

- **Geräte:** Umschalter Web, Handy, Android TV; dieselben Seiten in drei Rahmen.
- **Vorschau-Profile:** ein Profil mit Verwaltungsrechten, ein weiteres Profil desselben Kontos, ein Kinderprofil,
  ein Profil ohne Fernsehrecht.
- **Seiten:** «Fernsehen» (Senderliste mit Aufnahmebereich), Programmführer, «Aufnahmen» mit den Reitern
  «Fertig», «Läuft gerade», «Geplant», «Serienregeln», Einzelheiten (Film, Serie, Sendung ohne Treffer,
  unvollständige Aufnahme), Player (live, fertige und laufende Aufnahme), Verwaltung «Fernsehen · Aufnahmen»,
  Statistik mit Reiter «Aufnahmen».
- **Dialoge:** Sendung aufnehmen bzw. Aufnahme programmieren (mit Wahl Einzel- oder Serienaufnahme), Menü einer
  geplanten Aufnahme, Aufnahme beenden, Aufnahme löschen, Serienregel löschen, Metadaten korrigieren, dazu kurze
  Meldungen.

## Was sie nicht zeigt

Unter anderem die Zustände «Wartend», «Abgebrochen» und «Fehlgeschlagen», Gründe und Hinweise, Speicher «fast
voll» und «Ordner nicht verfügbar», die Sofortaufnahme ohne Programmdaten, den Aufnahmeindikator im Live-Player,
die Zustände, Prüfungen und Warnungen des Aufnahmeordners, die «Aktuelle Lage» der Verwaltung, Laden und Fehler,
Blätter auf dem Handy, Seitenmenüs und Fokusführung auf dem TV. Konzept 32 Abschnitt 14.10 sagt, wie das
abgeleitet wird. Gezeichnet ist es in der Ergänzung zum Mockup unter `ergaenzung/` in diesem Ordner (Einstieg
`ergaenzung/index.html`, läuft ohne Server; Verzeichnis aller Ansichten und Weichen in `ergaenzung/ERGAENZUNG.md`).
Sie liegt seit dem 20. Dezember 2026 vor und enthält keine Bilder, nur gezeichnete Ersatzkarten und erfundene
Namen. Marco hat sie am 20. Dezember 2026 freigegeben, samt den Vorschlägen zur Bedienung aus Konzept 32
Abschnitt 21.5, und ihre 13 Weichen entschieden (E-M9 bis E-M21, Tabelle in Konzept 32 Abschnitt 14.10). Wo
`ergaenzung/ERGAENZUNG.md` eine Weiche oder einen Vorschlag noch als offen führt, gilt der Entscheid in 14.10.
Am Abend kam E-M22 dazu (keine Suche auf der TV-Seite «Aufnahmen»). Marco hat am 20. Dezember 2026 auch den
Bauauftrag für die Pakete 6 und 7 erteilt (Konzept 32 Abschnitt 20.2).

## Bildschirmfotos

Bildschirmfotos aller Ansichten (Web, Handy, Android TV, alle vier Vorschau-Profile) liegen nur lokal unter
`~/.local/share/slouchcat-design/out/k32-mockup-v3/`, mit dem Verzeichnis `INDEX.md`. Sie enthalten dieselben
echten Bilder und kommen nie in Git.

## Gemessene Werte

- Schrift im Mockup: Inter. Im Produkt gelten die Schriften der Tokens.
- Rahmen gegen Fläche im Mockup: rund 1,3:1 bis 1,4:1. Im Produkt gelten die Tokens und Marcos Kontrastregeln
  (Rahmen mindestens 3:1, gedämpfter Text mindestens 8:1).

## Was gilt

Wo das Mockup dem Konzept widerspricht, gilt es nach der Rangregel aus Konzept 32 Abschnitt 14.1. Marcos acht
Entscheide vom 20. Dezember 2026 (E-M1 bis E-M8), die ohne Rückfrage entschiedenen Punkte und die Abweichungen
stehen in Konzept 32 Abschnitt 14.10.
