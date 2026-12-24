# Konzept: Server teilen – die Handy-App per QR-Code einrichten

- **Status: Fassung 2 (23. Dezember 2026), freigegeben von Marco am 23. Dezember 2026 («Konzept
  freigeben»).** Bauauftrag am selben Tag («Jetzt bauen»). Drei Weichen hat Marco am 22. Dezember 2026 über Rückfragen
  entschieden (Abschnitt 9), O-1 bis O-3 mit der Freigabe nach Vorschlag (Abschnitt 10). Fassung 1 hat ein Kritiker gegen den Code gelesen (REVISE, kein Blocker, 5 Major,
  5 Minor); Fassung 2 arbeitet die Befunde ein (Abschnitt 12).
- **Auslöser:** Marco am 22. Dezember 2026: «Ich möchte, wenn ich als Server Betreiber einen User auf
  meinen Server einlade folgenden Ablauf anbieten», darin die Schritte «Ich generiere auf meinem Phone
  ein QR Code» und «Der User scannt diesen Code und die Server Einstellungen werden direkt übernommen».
- **Verankert gegen:** `main` **`4f64d1ec7`** («Merge pull request #290»), Server und Vertrag **1.61.0**.
- **Nummern:** Dieses Papier ist **Konzept 35** und reserviert **Frage 44**. Konzept 34 (Kanäle
  hinzufügen, noch nicht in `main`) belegt Frage 43. Eine neue ADR braucht es nicht: Der Bau schreibt
  einen Nachtrag zu ADR 0040. Vertrags- und Versionsnummern vergibt der Bau.
- **Mockup:** `docs/planning/mockups/35-server-teilen/` (`index.html` Handy-App, `web.html` Web-App).
- Nach Namen suchen, nicht nach Zeile. Bei Widerspruch gilt: Entscheidungsprotokoll > Plan > Spec.

## 1. Worum es geht

Der ganze Ablauf und was heute davon steht (am Code gelesen, nicht auf Geräten getestet):

| Schritt | Heute | Dieses Konzept |
|---|---|---|
| 1. Betreiber lädt ein | gebaut (`createInvitation`) | Link nimmt die öffentliche Adresse (Abschnitt 6) |
| 2. User erstellt den Zugang | gebaut (`/invite/$token`) | danach Seite «Zugang erstellt» (5.1) |
| 3. User lädt die Handy-App | nicht im Play Store | nicht Teil dieses Konzepts (O-2) |
| 4. Betreiber zeigt den QR-Code am Handy | fehlt | «Server teilen» (4.1) |
| 5. User scannt, Server wird übernommen | fehlt, nur Tippen | «QR-Code scannen» (4.2) |
| 6. User meldet sich an | gebaut (`appLogin`) | unverändert |
| 7. Fernseher per Scan | gebaut (Konzept 26 und 27) | unverändert |

## 2. Was sich nicht ändert

- **Kein Zugang im Code.** Er trägt weder Passwort noch Token noch Einladung. Wer ihn scannt, muss
  sich anmelden.
- **Die Verwaltung bleibt aus der App** (E-14). «Server teilen» braucht keine Verwaltungsrechte.
- **Kein Link in die App** (K-5): Die App nimmt den Code nur aus ihrem eigenen Scanner. Das Manifest
  meldet weiterhin keinen Deep Link an.
- Die Kopplung des Fernsehers, ihr Code und die Vermittlung (`relay/`). «Server teilen» braucht die
  Vermittlung nicht.
- Eine App, ein Server (F-31). Die Adresse von Hand einzutippen bleibt möglich.

## 3. Der Code

### 3.1 Inhalt

Reiner Text mit vier Feldern, getrennt durch Punkte:

```
SLOUCHCAT-SERVER.1.<Adresse, base64url>.<Serverschlüssel, base64url>
```

| Feld | Regel |
|---|---|
| Kennung | fest `SLOUCHCAT-SERVER` |
| Fassung | `1` |
| Adresse | `http` oder `https`, Pfad erlaubt, ohne Schrägstrich am Ende, ohne Benutzer, Query und Fragment (die Regeln von `ServerAddress.parse`, aber das Schema ist Pflicht); normalisiert (Punycode, Kleinschreibung, ohne Standard-Port), als UTF-8 in base64url ohne Auffüllzeichen |
| Serverschlüssel | `getHealth.serverKey`: Ed25519, 32 Byte, 43 Zeichen base64url |

- **Warum kein Link:** Marco hat «Nichts Brauchbares» gewählt. Die normale Kamera soll nur Zeichen
  zeigen. Darum steht die Adresse kodiert im Code; im Klartext würden viele Kameras einen Link
  anbieten.
- **Kodiert heisst nicht geheim.** Adresse und öffentlicher Schlüssel sind keine Geheimnisse.
  `getHealth` nennt den Schlüssel jedem.
- **Gültigkeit:** unbegrenzt, solange Adresse und Schlüssel stimmen. Man darf den Code ausdrucken.
- **Grenze:** höchstens 512 Zeichen, wie `ScannedCode.MAX_LENGTH`. Ist die Adresse dafür zu lang,
  zeigen App und Web nur die Adresse.
- **Ohne Schlüssel kein Code:** Fehlt `serverKey` oder ist er ungültig, zeigt die Seite einen Fehler.
- **Dieselben Testvektoren für Web und App** in `testdata/crypto/server-code.json`: gültige Codes,
  Umlaut-Domain, Pfad, Port, falsche Fassung, kaputte Felder.

### 3.2 Welche Adresse hineinkommt

1. Die **öffentliche Adresse** des Servers, wenn sie gesetzt ist (`SLOUCHCAT_PUBLIC_URL` oder
   Verwaltung › Integrationen › «Öffentliche Adresse»).
2. Sonst die Adresse, über die das zeigende Gerät **selbst gerade verbunden** ist: in der App die
   gespeicherte, im Browser `window.location.origin`. Darunter steht dann: «Das ist die Adresse, über
   die du gerade verbunden bist. Unterwegs funktioniert sie nur, wenn der Server dort erreichbar ist.»

Der Hinweis hängt nur daran, ob die öffentliche Adresse fehlt. Die Seite rät nicht, ob eine Adresse im
Heimnetz liegt: Ein Browser kann das an einem Namen nicht erkennen. Einzige Ausnahme: Ist die eigene
Adresse `localhost`, `127.0.0.1` oder `[::1]`, gibt es weder Code noch «Nur hier im Netz». Eine solche
öffentliche Adresse gilt als nicht gesetzt. Fehlt dann
auch die öffentliche Adresse, steht dort der Hinweis, sie einzutragen.

**Wahl der Adresse (O-1).** Schritt 5 findet oft beim Betreiber zu Hause statt. In manchen
Heimnetzen ist die öffentliche Adresse von innen nicht erreichbar (kein NAT-Loopback), dann scheitert
der Scan. Unterscheiden sich die öffentliche und die eigene Adresse, steht über dem Code darum eine
Wahl: «Überall» (Vorgabe) und «Nur hier im Netz». Sie gilt für «Server teilen» und für das Bauteil
`ServerCode` der Web-App. Verglichen werden die normalisierten Adressen.

«Nur hier im Netz» hat einen Preis: Eine andere Adresse gilt in der App als anderer Server
(`SessionManager`). Wer später für unterwegs wechselt, meldet sich neu an. Ein Fernseher, den dieses
Handy verbindet, bekommt ebenfalls die Heimnetz-Adresse. Der Hinweis beim Code sagt darum: «Dieser
Code gilt nur in diesem Netz. Für unterwegs trägt das andere Handy später die Adresse für überall ein
und meldet sich neu an.» Geprüft beim Bau (am Code gelesen): Der Wechsel
selbst löscht keine Downloads. Das Abmelden davor fragt danach, mit «Löschen» als Vorauswahl. Diese
Frage genügt, der Hinweis erwähnt Downloads nicht.

## 4. Handy-App

### 4.1 «Server teilen»

- **Ort:** «Mehr», Abschnitt «Server», neue Zeile «Server teilen» mit «QR-Code für ein anderes Handy».
  Dieser Abschnitt ist heute fest gebaut (`ServerSection` in `MoreScreen`); er bekommt einen Eintrag
  `MoreSection.Server`, damit die Zeile wie die anderen aus einem `Feature` kommt.
- **Wer:** jedes angemeldete Profil (Marco, 22. Dezember 2026).
- **Inhalt:** der QR-Code gross auf hellem Grund, darunter Servername und Adresse, «Adresse kopieren»,
  drei kurze Schritte (App öffnen, «QR-Code scannen» wählen, mit dem eigenen Konto anmelden) und der
  Satz «Der Code enthält nur die Adresse des Servers, kein Passwort.»
- **Unverschlüsselt:** Bei einer `http`-Adresse steht der bestehende Warnhinweis dabei.
- **Daten:** `getServerShare` (Abschnitt 7).
  - 404 (Server ohne diese Operation): Die App nimmt die gespeicherte Adresse und den Schlüssel aus
    `getHealth`.
  - Keine Antwort: Fehlermeldung mit «Nochmals versuchen», kein Code.
- **Helligkeit:** Solange die Seite offen ist, bleibt der Bildschirm an und wird hell. Beim Verlassen
  gilt wieder die Einstellung des Handys.
- Gezeichnet wird mit ZXing wie am Fernseher; `QrCode` zieht dafür von `app-tv` nach `core:design`,
  das `zxing-core` als Abhängigkeit bekommt. `QrCode` zeichnet keinen Rand; die Seite legt vier Module
  hellen Rand darum.

### 4.2 «QR-Code scannen» auf der Seite «Serveradresse»

- Über dem Adressfeld steht der Knopf «QR-Code scannen», darunter «oder Adresse eintippen».
- Der Scanner ist der vorhandene `CodeScanner` (Bauart `play`: Scanner von Google; `foss`: eigene
  Kameraseite). Er zieht aus `tvlink` in ein gemeinsames Paket der App.
- **Nach dem Scan:** Die App trägt die Adresse ein, prüft sie wie beim Tippen (`ServerProbe`) und zeigt
  die bekannte Karte «Gefunden» mit Adresse, Version und Verschlüsselung. «Weiter» führt zur Anmeldung.
  Der User tippt also nichts, bestätigt aber einmal (O-3).
- **Schlüssel vergleichen:** Nur wenn `getHealth.serverKey` genau der Schlüssel im Code ist, erscheint
  «Gefunden». Sonst sendet die App nichts weiter und zeigt den Fehler. Damit ist der Scan sicherer als
  das Tippen, das dem Schlüssel beim ersten Kontakt vertraut (F-38).
- Der erwartete Schlüssel liegt mit der Adresse im `SavedStateHandle`. So überlebt er das Ende des
  Prozesses, auch bei offener HTTP-Warnung. Ändert jemand die Adresse von Hand, löscht ihn
  `onAddressChange`.
- **Umleitung auf `https`:** Beim Tippen setzt die App die neue Adresse ins Feld und verlangt ein
  zweites «Verbinden». Nach einem Scan folgt sie der `https`-Adresse desselben Hosts einmal selbst,
  vergleicht den Schlüssel und zeigt «Gefunden» mit der `https`-Adresse.
- Die Warnung vor unverschlüsseltem HTTP ausserhalb des Heimnetzes bleibt auch nach einem Scan.
- Unter derselben gespeicherten Adresse gilt bei einem anderen Schlüssel die bestehende Rückfrage
  (`keyChange`).

| Gescannt | Meldung |
|---|---|
| Server-Code, Server antwortet | Karte «Gefunden» |
| Server-Code, keine Antwort | «Der Server antwortet nicht. Seid ihr im selben WLAN? Dann wähle auf dem anderen Handy ‹Nur hier im Netz›, falls es dort steht, und scanne nochmals. Sonst ist die Adresse vielleicht nur zu Hause erreichbar.» |
| Server-Code, anderer Schlüssel | «Unter dieser Adresse antwortet ein anderer Server. Lass dir den Code neu zeigen.» |
| Server-Code mit höherer Fassung | «Dieser Code braucht eine neuere App.» |
| Code eines Fernsehers | «Das ist der Code eines Fernsehers. Richte zuerst dieses Handy ein, danach verbindest du den Fernseher unter ‹Mehr›.» |
| Etwas anderes | `play`: «Das ist kein Code von Slouchcat.» `foss`: keine Meldung, die Kamera sucht weiter |
| Server zu alt oder kein Slouchcat | die bestehenden Texte der Seite (`TooOld`, `NotSlouchcat`) |
| Scanner geht nicht auf | die bestehenden Texte von «Fernseher verbinden» (`ScannerTrouble`) |

Umgekehrt meldet «Fernseher verbinden» bei einem Server-Code: «Das ist der Code eines Servers, nicht
der eines Fernsehers.»

**Was der Scanner annimmt (`accepts`):** Auf beiden Seiten Server- und Fernseher-Codes jeder Fassung.
Heute lehnt «Fernseher verbinden» alles andere als Fernseher-Codes ab; in `foss` erschiene die neue
Meldung sonst nie, weil der eigene Scanner abgelehnte Texte stumm übergeht.

Alle Texte stehen in den Namensräumen der App in allen Sprachen.

## 5. Web-App

Ein Bauteil `ServerCode` in `web/src/ui` zeichnet Code, Adresse, «Kopieren» und Hinweis. Beide Orte
benutzen es, samt der Wahl aus 3.2. «Kopieren» braucht über HTTP den Ersatzweg aus `CreatedLink`
(markieren statt Zwischenablage). Die Module des QR-Codes sind dunkel auf hellem Grund, mit vier Modulen Rand, Farben aus
den Tokens. Für das Kodieren braucht `web/` eine kleine Bibliothek ohne Netzaufruf; Wahl und Lizenz
(verträglich mit der AGPL) prüft der Bau.

### 5.1 «Zugang erstellt»

Heute landet der User nach dem Annehmen der Einladung direkt auf der Startseite. Neu kommt dazwischen
die Seite `/welcome` mit dem Knopf «Weiter zu Slouchcat».

- **Am PC:** der Server-Code mit den drei Schritten für die Handy-App.
- **Am Handy** (schmale Anzeige mit Touch): kein Code, denn den eigenen Bildschirm kann man nicht
  scannen. Stattdessen die Serveradresse mit «Kopieren» und die Schritte als Text. Den Code zeigt
  «QR-Code trotzdem zeigen», zugeklappt.
- **iPhone und iPad:** «Die App gibt es für Android. Auf iPhone und iPad benutzt du Slouchcat im Browser.»
  Auf diesen Geräten steht der Satz vor den Schritten, am PC darunter. Ein Android-Handy zeigt ihn nicht.
- **Adresswahl am Handy:** Die Wahl aus 3.2 steht direkt über der Adresse, ausserhalb des Aufklappers.
- Eigene Adresse, damit ein Neuladen nicht auf der verbrauchten Einladung (410) endet. Die Seite ist
  `account`. Kein Menüpunkt führt später hin; den Code zeigen dann «Server teilen» und die Verwaltung.
- `web/e2e/invite.spec.ts` erwartet heute nach dem Annehmen die Startseite und wird angepasst.
- Woher man die App bekommt, sagt ein Satz, der sich mit der Veröffentlichung ändert (O-2).

### 5.2 Verwaltung

- **Konten:** Knopf «Server-Code zeigen» neben «Konto einladen». Er öffnet einen Dialog mit dem Code.
- **Einladung erstellt:** Unter dem Einladungslink ein Aufklapper «Server-Code für die Handy-App»,
  zugeklappt. Dabei steht: «Der Code ersetzt den Einladungslink nicht. Zuerst öffnet die Person den
  Link und erstellt ihren Zugang.»
- **Fehlt die öffentliche Adresse,** führt der Hinweis mit einem Link zu Verwaltung › Integrationen.

## 6. Einladungslink mit der richtigen Adresse

`CreatedLink` baut den Link heute aus `window.location.origin`. Wer die Verwaltung über die
Heimnetz-Adresse öffnet, verschickt einen Link, der auswärts nicht geht.

Neu gilt: öffentliche Adresse, sonst die eigene mit dem Hinweis aus 3.2. Eine Wahl gibt es hier nicht.

- **Quelle:** `getServerShare`, geladen beim Öffnen des Dialogs «Konto einladen».
- **Kein Wechsel vor den Augen:** Der Link erscheint nur einmal und wird sofort markiert. Darum zeigt
  der Dialog ihn erst, wenn die Antwort da ist, und tauscht ihn danach nie aus.
- **Fehler beim Laden:** Der Link nimmt die eigene Adresse, mit dem Hinweis «Die öffentliche Adresse
  liess sich nicht laden. Prüfe den Link, bevor du ihn verschickst.»

Der Text zur
«Öffentlichen Adresse» in der Verwaltung nennt neben E-Mails und Nachrichten auch Einladungen und den
Server-Code.

## 7. Server und Vertrag

Eine neue Operation, rein lesend, keine Migration:

| | |
|---|---|
| Name | `getServerShare`, `GET /server/share` |
| `x-visibility` | `account` (auch ohne gewähltes Profil) |
| `x-clients` | `[app]` |
| Antwort | `publicUrl` (fehlt, wenn nicht gesetzt) und `serverKey` |

- Der Server liefert die Bausteine, nicht den fertigen Code: Ohne öffentliche Adresse kennt nur das
  zeigende Gerät seine Adresse.
- `getHealth` bekommt die öffentliche Adresse **nicht**. Sonst könnte jeder im Netz ohne Anmeldung
  Heimnetz-Adresse und öffentlichen Namen verknüpfen.
- `getAdminSettings` taugt nicht dafür: Es ist `admin`, und die App hat diese Rechte nie.
- Additiv, also verträglich nach `docs/dev/VERTRAEGLICHKEIT.md`. `MIN_CONTRACT` der Apps bleibt.

## 8. Sicherheit und Regeln

- **Untergeschobener Code:** Jemand kann einen Code für seinen eigenen Server zeigen und hoffen, dass
  der User dort sein Passwort eintippt. Der Schlüsselvergleich hilft dagegen nicht, denn Code und Server
  passen zusammen. Darum zeigt die App vor der Anmeldung die Adresse und wartet auf «Weiter». Das Risiko
  ist dasselbe wie bei einer genannten falschen Adresse.
- **HTTP:** Der Vergleich auf der Karte «Gefunden» ist noch kein Beweis, denn `getHealth.serverKey` ist
  öffentlich und lässt sich abschreiben. Den Beweis verlangt vor der Anmeldung die bestehende Sperre
  (`ServerIdentityGate`, `proveServer`): Die Gegenstelle muss mit dem gemerkten Schlüssel
  unterschreiben, und das ist nach dem Scan der aus dem Code. Das schützt nicht vor
  Mitlesen und nicht vor einem Rechner, der alles an den echten Server weiterreicht. Dagegen
  hilft nur HTTPS (ADR 0040).
- **Neuer Serverschlüssel** (Neuinstallation, Sicherung ohne `secret.key`): Alte, ausgedruckte Codes
  melden «anderer Server». Man zeigt den Code neu.
- **Logs:** Der gescannte Text geht nicht ins Log der App. Fehlermeldungen beim Prüfen der Adresse
  können sie schon heute enthalten; das bleibt, denn sie ist kein Geheimnis.
- **Regel 7:** neue Operation mit `x-visibility`, `x-clients` und Eintrag im Vertragstest.
- **Regel 8:** Tastaturtest für `/welcome` und den Dialog; `ScreenTest` für «Server teilen» und den
  Scan auf der Seite «Serveradresse», je zwei Breiten.
- **Regel 13:** Es entsteht keine Wirkung nach aussen; der Testbetrieb braucht keinen Riegel.

## 9. Entscheide von Marco (22. Dezember 2026, Rückfragen)

| Nr. | Frage | Antwort |
|---|---|---|
| W-1 | Wer darf den Code in der Handy-App zeigen? | «Alle Angemeldeten» |
| W-2 | Wo erscheint er ausserdem? | «Nach ‹Zugang erstellt›» und «In der Verwaltung» |
| W-3 | Was geschieht beim Scan mit der normalen Kamera? | «Nichts Brauchbares», der Code ist reiner Text für die App |

## 10. Mit der Freigabe entschieden (23. Dezember 2026)

Marco hat auf die Frage «Gibst du das Konzept mit meinen Vorschlägen zu O-1 bis O-3 frei?» mit «Konzept
freigeben» geantwortet. Damit gelten die drei Vorschläge.

| Nr. | Frage | Entscheid |
|---|---|---|
| O-1 | Wahl «Überall» / «Nur hier im Netz», wenn sich die zwei Adressen unterscheiden (3.2)? | ja, sonst scheitert der Scan zu Hause ohne NAT-Loopback. Preis: Wer «Nur hier im Netz» scannt, meldet sich beim späteren Wechsel neu an |
| O-2 | Was steht auf «Zugang erstellt», solange die App nicht im Play Store ist? | «Die App bekommst du von der Person, die dich eingeladen hat.» Mit der Veröffentlichung kommt der Store-Link |
| O-3 | Nach dem Scan die Karte «Gefunden» mit «Weiter», oder direkt zur Anmeldung? | Karte mit «Weiter»: ein Tipp mehr, dafür sieht der User, mit welchem Server er sich verbindet (Abschnitt 8) |

## 11. Bau und Abnahme

Drei Schritte, ein Pull Request. Danach je eine Ausgabe des Servers und der Handy-App; die TV-App bleibt.

1. **Server:** `getServerShare`, Vertragstest, Testvektoren.
2. **Web-App:** `ServerCode`, `/welcome`, Verwaltung, Einladungslink.
3. **Handy-App:** Scanner und `QrCode` verschieben, «Server teilen», Scan auf «Serveradresse».

Der Server geht zuerst hinaus. Eine neue App an einem alten Server fällt auf 4.1 (404) zurück.

**Abgenommen ist es, wenn:**

- ein Handy mit frischer App den Code eines zweiten Handys scannt und ohne Tippen einer Adresse bei
  der Anmeldung steht, in beiden Bauarten und mit echter Kamera;
- derselbe Scan vom PC-Bildschirm gelingt («Zugang erstellt» und Verwaltung);
- jede Zeile der Tabelle in 4.2 ihre Meldung zeigt, je Bauart wie dort beschrieben;
- ein Test die Seite «Serveradresse» bei offener HTTP-Warnung wiederherstellt und der Schlüssel danach
  noch verglichen wird;
- der Einladungslink die öffentliche Adresse trägt, auch wenn die Verwaltung über die Heimnetz-Adresse
  offen ist;
- die normale Kamera eines Android-Handys und eines iPhones keinen Link anbietet;
- der ganze Ablauf aus Abschnitt 1 einmal durchläuft, samt Fernseher. Schritt 3 geschieht dabei von
  Hand mit der signierten APK.

## 12. Kritik an Fassung 1 und was daraus wurde

| Befund | Kern | Eingearbeitet in |
|---|---|---|
| M1 | in `foss` erscheinen zwei Meldungen nie, weil der Scanner abgelehnte Texte übergeht | 4.2 (`accepts`), Tabelle |
| M2 | Umleitung auf `https` endet heute in einem Fehler; Fehlerfälle fehlten | 4.2 |
| M3 | erwarteter Schlüssel ginge beim Prozessende verloren | 4.2, 11 |
| M4 | Folge von «Nur hier im Netz» zu klein beschrieben, Geltung im Web unklar | 3.2, 5, O-1 |
| M5 | Einladungslink: Laden und Fehler nicht geregelt | 6 |
| m1 | Vergleich und Form der Adresse | 3.1, 3.2 |
| m2 | der Schlüsselvergleich allein beweist nichts | 8 |
| m3 | Adresse steht schon heute in Fehlermeldungen des Logs | 8 |
| m4 | Abschnitt «Server» nicht erweiterbar; `zxing-core` und Rand | 4.1 |
| m5 | `/welcome` ohne Wiedereinstieg, bestehender Test bricht | 5, 5.1 |
| Lücken | `localhost`; Server ohne Schlüssel | 3.1, 3.2 |

Diese Einarbeitung hat kein Dritter mehr gelesen. Nicht geprüft: ob Kameras für den reinen Text eine
Websuche anbieten, und der Scan mit echten Geräten.
