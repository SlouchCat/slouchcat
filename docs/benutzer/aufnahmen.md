# Fernsehen aufnehmen

Diese Anleitung ist für alle, die mit Slouchcat Sendungen aufnehmen und ansehen, in der Web-App, auf dem Handy
und auf dem Fernseher mit Android TV. Wie du den Aufnahmeordner einrichtest, steht in
[docs/INSTALLATION.md](../INSTALLATION.md), Abschnitt «Aufnahmen von Fernsehen».

Aufnehmen kann jedes Profil, das fernsehen darf. Siehst du nirgends etwas von Aufnahmen, hat der Betreiber noch
keinen Aufnahmeordner festgelegt, oder dein Profil darf nicht fernsehen.

## Eine Sendung aufnehmen

- **Was gerade läuft:** In der Senderliste steht nach dem Stern der Knopf «Aufnehmen». Während du schaust, nimmst
  du auch im Player auf (in der Web-App mit der Taste `r`, auf dem Fernseher mit der Aufnahmetaste der
  Fernbedienung oder über das Menü).
- **Was noch kommt:** Wähl die Sendung im Programmführer und dann «Aufnehmen».

Danach wählst du «Nur diese Sendung» oder «Serie aufnehmen».

Eine geplante Aufnahme beginnt fünf Minuten vor der Sendung und endet fünf Minuten danach. Verschiebt der Sender
die Sendung und stehen die neuen Zeiten in den Programmdaten, zieht die Planung nach. Eine Sofortaufnahme beginnt
jetzt; was schon vorbei ist, fehlt. Hat der Sender keine Programmdaten, wählst du eine Dauer von 30 Minuten bis
3 Stunden. Eine Aufnahme dauert höchstens 12 Stunden.

Aufgenommen wird in Originalqualität. Eine Aufnahme läuft auf dem Server weiter, auch wenn du den Fernseher, das
Handy oder den Browser ausmachst.

**Beenden und absagen.** Eine laufende Aufnahme beendest du mit demselben Knopf; was bis dahin aufgezeichnet ist,
bleibt abspielbar. Eine geplante sagst du im Programmführer oder unter «Geplant» ab.

## Eine Serie aufnehmen

«Serie aufnehmen» legt eine **Serienregel** an. Sie nimmt jede Folge einmal auf, nur auf diesem Sender. Folgen
plant sie, sobald sie in den nächsten 48 Stunden laufen. Lässt sich nicht sicher sagen, ob es eine Folge schon
gibt, nimmt Slouchcat sie lieber noch einmal auf.

- Legst du die Regel während einer laufenden Folge an, beginnt diese ab jetzt. Eine spätere Ausstrahlung derselben
  Folge wird nochmals ganz aufgenommen.
- Sagst du eine einzelne Folge ab, bleibt die Regel bestehen und plant diese Ausstrahlung nicht neu.
- Löschst du die Regel, fallen ihre geplanten Aufnahmen weg. Laufende und vorhandene bleiben.

Die Regeln stehen unter Fernsehen › Aufnahmen, «Serienregeln». Einstellen lässt sich an ihnen nichts.

| Eine Regel ist … | Das heisst |
|---|---|
| Aktiv | Sie plant jede neue Folge selbst |
| Sender fehlt | Der Sender ist weg oder abgeschaltet; die Regel plant nichts |
| Grenze erreicht | Es sind zu viele Aufnahmen geplant (höchstens 500 je Konto); weitere Folgen kommen erst dazu, wenn Platz ist |
| Ruht | Nur auf einer Testinstanz: Die Regel plant nichts mehr |
| Läuft nicht auf diesem Server | Nur auf einer Testinstanz: Die Regel ist vom richtigen Server kopiert |

Ein Konto kann höchstens 100 Serienregeln haben.

## Aufnahmen finden und ansehen

Alles steht unter **Fernsehen › Aufnahmen**: fertige, laufende und geplante Aufnahmen und die Serienregeln. Folgen
einer Serie sind zusammengefasst. Fertige Aufnahmen kannst du nach Filmen, Serien und Sendungen filtern, in der
Web-App und auf dem Handy auch durchsuchen. In der Bibliothek erscheinen Aufnahmen nicht, und herunterladen lassen
sie sich nicht.

- «Fortsetzen» spielt dort weiter, wo dein Profil aufgehört hat, «Von Beginn ansehen» am Anfang.
- **Eine laufende Aufnahme** kannst du schon ansehen, von Anfang an und bis zum bisher aufgezeichneten Ende. Das
  braucht keinen zusätzlichen Platz beim Anbieter.
- Schauzeit und Zahl der gleichzeitigen Wiedergaben zählen wie bei Filmen.
- Aufnahmen eines Senders, der nur im Heimnetz läuft, spielen ebenfalls nur zu Hause.

**Falscher Titel oder falsches Bild?** Slouchcat ordnet Aufnahmen selbst Filmen und Serien zu, wenn es sicher ist,
und zeigt sonst die Angaben aus den Programmdaten. Mit «Zuordnung korrigieren» wählst du den richtigen Treffer oder
«Programmdaten behalten». Die Korrektur gilt nur für diese eine Aufnahme.

## Was die Zustände bedeuten

| Zustand | Bedeutung |
|---|---|
| Geplant | Die Aufnahme beginnt zur Sendezeit |
| Wartend | Die Sendezeit läuft, aber die Aufnahme kann noch nicht beginnen; der Grund steht dabei |
| Aufnahme läuft | Es wird aufgezeichnet |
| Abgeschlossen | Die Sendung ist da; es fehlen höchstens 10 Sekunden |
| Unvollständig | Ein Teil fehlt; der Rest lässt sich ansehen |
| Fehlgeschlagen | Es wurde nichts Brauchbares aufgezeichnet |
| Abgebrochen | Jemand hat die Aufnahme beendet, oder sie durfte nicht weiterlaufen |

Die häufigsten Gründe und was hilft:

| Grund | Was hilft |
|---|---|
| Wartet auf einen freien Platz beim Anbieter | Der Anbieter erlaubt nur eine begrenzte Zahl Sender zugleich. Schaut oder nimmt gerade jemand einen anderen Sender auf, wartet deine Aufnahme. Sie beginnt, sobald ein Platz frei wird |
| Wartet, bis im Kontingent Platz frei ist | Lösch Aufnahmen, die niemand mehr braucht |
| Wartet auf den Aufnahmeordner, oder auf freien Platz auf der Platte | Sag es dem Betreiber |
| Der Empfang war unterbrochen | Der Sender war gestört. Slouchcat hat es bis zum Ende weiter versucht |
| Die Aufnahme begann zu spät; der Anfang fehlt | Beim Beginn war etwas im Weg, meist ein belegter Platz |
| Der Server lief zur Sendezeit nicht | Der Server war aus |
| Der Anbieter hat den Empfang verweigert | Sag es dem Betreiber; oft stimmt der Zugang nicht mehr |

**Erlaubt euer Anbieter nur einen Sender zugleich,** kann während einer Aufnahme niemand einen anderen Sender dieses
Anbieters schauen, nur denselben. Das gilt auch, wenn der Sender gestört ist: Die Aufnahme behält ihren Platz bis
zum Ende. Wer sie angelegt hat, oder das Hauptprofil, kann sie beenden und den Platz so freigeben.

## Speicher und Kontingent

Der Speicher gilt für das **ganze Konto**: Alle Profile teilen ihn. Ab Werk sind es 50 GB; der Betreiber kann einen
anderen Wert setzen. Wie viel belegt ist, steht auf der Seite «Aufnahmen».

- Ab 90 Prozent erscheint «Speicher fast voll».
- Ist das Kontingent erreicht, beginnen keine neuen Aufnahmen. Geplante warten, bis Platz frei ist. Laufende werden
  zu Ende aufgenommen.
- Slouchcat löscht **nie von selbst**. Platz schaffst nur du, mit «Löschen» an einer Aufnahme.
- Löschen gilt für das ganze Konto und lässt sich nicht rückgängig machen.

## Wer was darf

Alle Profile eines Kontos sehen dieselben Aufnahmen, soweit ihre Altersgrenze es erlaubt. Beenden, absagen,
löschen und korrigieren darf nur das Profil, das die Aufnahme angelegt hat, und das Hauptprofil. Andere Konten
sehen deine Aufnahmen nie. Die Verwaltung sieht Sender, Zeit, Zustand und Konto, aber keine Titel.

Wird ein Konto gelöscht, werden auch seine Aufnahmen gelöscht.

## Kinderprofile

Ein Profil mit Altersgrenze sieht nur Aufnahmen, deren Altersfreigabe **bekannt und erlaubt** ist. Viele Sendungen,
etwa Nachrichten, Sport und Shows, haben keine bekannte Freigabe. Sie bleiben für dieses Profil unsichtbar.

Das gilt auch für Aufnahmen, die das Kind selbst bestellt: Slouchcat nimmt auf und sagt «Die Aufnahme ist bestellt;
dieses Profil darf sie nicht sehen.» Das Kind kann sie dann weder ansehen noch absagen, bis die Freigabe bekannt
und erlaubt ist.

Das Hauptprofil sieht die Aufnahme, sofern es selbst keine Altersgrenze hat. Es kann sie absagen, beenden oder
löschen. Mit «Zuordnung korrigieren» kann es den richtigen Film oder die richtige Serie wählen; ist deren Freigabe
für das Kind erlaubt, erscheint die Aufnahme danach auch dort.
