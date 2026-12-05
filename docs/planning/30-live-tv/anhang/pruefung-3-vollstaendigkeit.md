# Prüfung 3: Vollständigkeit und Widerspruchsfreiheit von Konzept 30 (Live-TV)

**Datum:** 5. Dezember 2026. **Art:** unabhängige Prüfung, nicht am Konzept beteiligt. Nur Dokumente gelesen, nichts geändert.

**Geprüft:** `01-analyse.md`, `03` bis `15`, `README.md`, gegen `anhang/auftrag-2026-12-05.md` (Teil A und B) und `02-entscheide.md` (V-01 bis V-20, LTV-001 bis LTV-022, F-1 bis F-13). Verweise «04 3.3» heissen `04-architektur.md`, Abschnitt 3.3.

## 0. Ergebnis in Zahlen

| Prüfpunkt | Anzahl |
|---|---|
| Entscheide ohne Fundstelle in den Papieren | 0 (LTV-020 nur teilweise, ein Halbsatz fehlt) |
| Entscheide, denen ein Papier widerspricht | 5 (LTV-004, LTV-007 leicht, F-1, F-3 mittelbar, F-5); dazu F-11 und F-13 leicht |
| Widersprüche zwischen Papieren (Abschnitt 3.A) | 19 |
| Lücken ohne Heimat (Abschnitt 3.B) | 10 |
| Falsche oder tote Verweise (Abschnitt 3.C) | 6 |
| Auftragspunkte «fehlt» ganz | 3 (Nutzungsbedingungen, Energie, Jitter/schwankende Bandbreite); weitere 5 «teilweise» |
| Festlegungen des Koordinators (Abschnitt 4), zusammengefasst | 117 Zeilen (K-001 bis K-117): 34 im Text markiert, 6 teilweise, 77 nicht markiert |
| Rechtschreibung | kein Eszett gefunden (ss durchgehend) |
| Echte Multicast-Adressen, Zugangsdaten, persönliche Daten | keine gefunden |

**Wichtigste Befunde:** (1) A3: Der Wächter nach 15 s und das Leerpaket alle 2 s (12 §2) schliessen sich aus. (2) A1: Tonspur-Merker liegt laut 06 im Gerät, laut 10 und 11 im Server. (3) A2: Hauptschalter aus gibt 404 (03, 14, 15) oder 503 (10). (4) A4: 05 §3 führt eine Wartezeit von 300 ms ein, LTV-004 sagt «startet jeder Tastendruck sofort». (5) A5: F-5 sagt «nichts zu erkennen», drei Papiere setzen eine Netzerkennung voraus. (6) B1: Ring mit Obergrenze 16 MB kann bei langem Vollbildabstand kein Startbild halten. (7) 02 und README verweisen auf einen «Abschnitt 4» der Festlegungen, den es nicht gibt; die Liste in Abschnitt 4 unten (117 Zeilen, 77 davon unmarkiert) ersetzt ihn.

## 1. Entscheide gegen Papiere

Spalten: Fundstelle der Umsetzung; Widerspruch (Verweis auf Abschnitt 3); Urteil. «ok» heisst: umgesetzt, kein Widerspruch gefunden.

### 1.1 Vorgaben V-01 bis V-20

| Nr | Umsetzung (Datei, Abschnitt, Satz) | Widerspruch | Urteil |
|---|---|---|---|
| V-01 | `README.md`: «Speed first. Stability first. Simplicity first.»; Ziele in `14` §1 | Rangfolge der sieben Stufen steht nur in `02`, in `03` nicht als Anforderung | ok (schwach) |
| V-02 | `03` FA-001 bis FA-006; `07` §1 Tabelle «Quellenarten» | – | ok |
| V-03 | `03` FA-025 «Direkt einschalten, je Sender übersteuern»; `04` §7 | – | ok |
| V-04 | `03` FA-011 «höchstens einmal, gleich wie viele Zuschauer»; `04` §3.5 | – | ok |
| V-05 | `03` FA-020 «Limit … übersteuern»; `04` §3.5; `10` `conn_limit` | – | ok |
| V-06 | `03` FA-042 bis FA-046; `06` §4 | – | ok |
| V-07 | `03` FA-014 Ring; `04` §3.2 | – | ok |
| V-08 | `03` §3 «Aufnahme, Videorecorder, serverseitiger Zeitversatz» | – | ok |
| V-09 | `03` FA-030, FA-048; `06` §1.2; `12` §2 «Da nie etwas vorgeladen wird» | A5 (Erkennung des Mobilnetzes) | ok, mit A5 |
| V-10 | `03` §3 «Vorladen von Nachbarsendern im Gerät»; LTV-004 | – | ok |
| V-11 | `03` FA-017, FA-073, FA-074; `07` §6 | – | ok |
| V-12 | `03` §3 «VPN, Netzpfad je Quelle, Proxy»; `07` §8 | – | ok (entfällt) |
| V-13 | `03` FA-049 bis FA-051; `08` §2, §6 | – | ok |
| V-14 | `03` FA-056; `08` §1 «darf nie einen Senderwechsel bremsen»; `08` §12 | – | ok |
| V-15 | `03` FA-067 bis FA-072; `09` §2 | – | ok |
| V-16 | `03` FA-008; `07` §3; `08` §6 «Neue Läufe» | A7 (M3U-Datei wird nie von selbst aktualisiert) | ok |
| V-17 | `03` FA-013 «kein FFmpeg»; `04` §1 | – | ok |
| V-18 | `14` §1.2 «Das Ziel ist relativ»; `14` Kopf «Vorher gilt keine Zahl als zugesagt» | – | ok |
| V-19 | `03` NA-015 bis NA-020; `11` §2 | A6 (Platte) berührt «keine Datei» nicht V-19 | ok |
| V-20 | `15` Kopf «Gebaut wird erst, wenn Marco das ganze Konzept ausdrücklich freigegeben hat» | – | ok |

### 1.2 Entscheide LTV-001 bis LTV-022

| Nr | Umsetzung (Datei, Abschnitt, Satz) | Widerspruch | Urteil |
|---|---|---|---|
| LTV-001 | `04` §1 «reicht die Bytes unverändert als MPEG-TS über HTTP»; `13` §4.1 | B1 (16-MB-Grenze gegen lange Vollbildabstände) | ok |
| LTV-002 | `03` FA-066, NA-001 «an allen drei Geräten»; `06` §1 | – | ok |
| LTV-003 | `03` FA-025; `04` §7 «Gesperrt für Multicast und für Quellen mit Limit»; `10` `direct`, `direct_override` | – | ok |
| LTV-004 | `05` §2, §3; `03` FA-037 «bricht den vorigen ab» | **A4:** `05` §3 «wartet das Gerät 300 ms» gegen «startet jeder Tastendruck sofort» | **Widerspruch** (klein, unmarkiert) |
| LTV-005 | `05` §2.1 Tabelle; `03` FA-028 bis FA-034 | `05` §2.2 «Ein Platz bleibt immer für Zuschauer frei» ist Zusatz (Abschnitt 4, K-025) | ok |
| LTV-006 | `06` §2 «Ein `ExoPlayer` je Besuch»; §2.1 FFmpeg-Tondecoder | – | ok |
| LTV-007 | `06` §3 «Umpacker», «WASM-Decoder im Worker» | **A12:** `06` §3 spielt AC-3/E-AC-3 über MSE, «wo `isTypeSupported` es bejaht»; LTV-007 nennt dafür den WASM-Decoder | **Widerspruch** (leicht) |
| LTV-008 | `04` §3.5 «Reihenfolge bei vollem Zähler»; `03` FA-021, FA-022; `09` §4.4 «Alle Plätze belegt» | – | ok |
| LTV-009 | `06` §4; `03` FA-042 bis FA-047 | – | ok |
| LTV-010 | `07` §6.1 bis §6.4; `03` FA-073, FA-074; `09` §2.3 | `07` §6.4: 6 Minuten, LTV: «länger als 5 Minuten» (vereinbar) | ok |
| LTV-011 | `07` §8 «Kein VPN in Slouchcat»; `11` S-52 | Hinweis «Kein VPN in Slouchcat» in «Erweitert» (`09` §2.4) ist Zusatz zu «Gar nichts» (Abschnitt 4, K-046) | ok |
| LTV-012 | `03` FA-023, FA-075; `10` `live_channel_sources`; `09` §2.4 «Zusammenlegen» | – | ok |
| LTV-013 | `03` FA-079 bis FA-083; `11` §3; `10` `live_profile_access`, `live_profile_groups` | – | ok |
| LTV-014 | `08` §2 bis §6; `03` FA-049 bis FA-055; `08` §13 «Kein EIT» | – | ok |
| LTV-015 | `03` FA-057 bis FA-059; `09` §4 | – | ok |
| LTV-016 | `03` FA-067 bis FA-072; `09` §2.1 «Vier Schritte» | – | ok |
| LTV-017 | `03` FA-040, FA-062, FA-076; `06` §1.1; `10` `409 live_unplayable` | – | ok |
| LTV-018 | `04` §3.4; `07` §5; `03` FA-004, FA-018, FA-019 | `06` §4.3 und `15` Stufe 4 zur Pause bei durchgereichtem HLS (A16) | ok |
| LTV-019 | `03` NA-001 bis NA-007, NA-028; `14` §1, §3 | – | ok |
| LTV-020 | `06` §5 Spalte iPhone; `03` §3 «Fire TV, iOS-App» | «das Konzept hält fest, was für sie später nötig wäre»: kein Papier tut das (B7) | **teilweise** |
| LTV-021 | `15` §2 Stufen 0 bis 4 | Inhalt je Stufe stimmt mit LTV-021 überein; Lücke B3 und B2 | ok |
| LTV-022 | `02` §2.1; `15` §5 | Liste zur Bestätigung («Abschnitt 4» in `02`) fehlt (C1, B6) | ok |

### 1.3 Festlegungen F-1 bis F-13

| Nr | Umsetzung (Datei, Abschnitt, Satz) | Widerspruch | Urteil |
|---|---|---|---|
| F-1 | `03` FA-026, FA-060; `06` §1 «Tonspuren» | **A1:** `06` «Der Merker liegt im Gerät, nicht im Server» gegen `10` §2 `live_profile_state.audio_prefs` und `PUT /live/channels/{id}/audio` | **Widerspruch** |
| F-2 | `03` FA-061; `06` §1 «Untertitel»; `15` Stufe 1 und 4 | – | ok |
| F-3 | `04` §4; `12` §2; `06` §1.2; `03` FA-063, NA-009 | **A3:** `12` §2 «sendet alle 2 Sekunden ein leeres TS-Paket» gegen Wächter «15 s ohne Daten» | **Widerspruch** (mittelbar) |
| F-4 | `03` FA-065; `09` §4.4; `12` §3; `14` AK-4-3 | `12` §3 «Server schliesst nach 4 h 5 min» ist Zusatz (Abschnitt 4, K-017) | ok |
| F-5 | `03` FA-030, FA-048; `06` §4.2 «Mobilnetz»; `09` §4.4 | **A5:** «es gibt nichts zu erkennen» gegen Hinweis im Mobilnetz (`09` §4.4) und «Auf einer Verbindung mit Volumengrenze (F-5)» (`08` §11) | **Widerspruch** |
| F-6 | `03` FA-077; `12` §5; `09` §3 «Diagnose» | Stufe 1 zeigt nur Teile, Rest Stufe 4 (gedeckt durch LTV-021) | ok |
| F-7 | `04` §6; `10` §5 «Was das Gerät nie bekommt»; `11` S-22; `07` §6.3 | – | ok |
| F-8 | `03` FA-025; `04` §7 «Der Browser bekommt 404»; `10` `…/direct` | – | ok |
| F-9 | `03` FA-014, FA-034; `04` §3.2, §9; `12` §6 | B1, A19 (Grenzen gegen lange Vollbildabstände, 32 mal 16 MB) | ok |
| F-10 | `03` FA-035; `05` §3 «Reihenfolge im Gerät»; `09` §4.2 | – | ok |
| F-11 | `03` FA-007, FA-009; `07` §3; `09` §3 «ohne Verlust» | A7 (M3U-Datei «Keine Aktualisierung von selbst») | ok, mit A7 |
| F-12 | `03` FA-002, FA-006, FA-010; `07` §2 | – | ok |
| F-13 | `15` §5 Tabellen; `03` NA-016, NA-023; `10` §1 | A15: F-13 sagt «ein ADR», `13` §4.4, `06` §2.1, `11` §4 verlangen weitere ADRs, `15` §5 listet sie nicht | ok, mit A15 |

## 2. Auftrag gegen Konzept

Status: **gedeckt** (Fundstelle), **gestrichen** (durch Entscheid), **teilweise**, **fehlt**. Teil A des Auftrags ist in Teil B enthalten; zusätzlich geprüft, siehe Zeile «Teil A».

### 2.1 Abschnitte 1 bis 2 und Teil A

| Punkt | Status | Fundstelle |
|---|---|---|
| Teil A: m3u-Dateien oder einzelne Pfade; Pause im Gerät; Server zwischenladen und weiterleiten; keine Aufnahme; schnelles Zappen; Nachbarn vorstreamen (optional); Multicast; EPG aus M3U; Mobilnetz nur aktueller Sender; Xtream-Limit mit geteiltem Strom; Assistent | gedeckt | `03` FA-001, FA-042, FA-011, FA-030; `07` §1; `08` §2; `09` §2. Nachbarn im Gerät vorstreamen: gestrichen durch LTV-004 («wird nicht gebaut») |
| Teil A: VPN («Da braucht man halt einen VPN») | gestrichen | LTV-011, V-12, `07` §8 |
| Teil A, erste Fassung: «Kanäle von Ausland aus erreichbar» | gedeckt | `07` §7 «Zugriff von ausserhalb des Heimnetzes», LTV-003 |
| B 1 Ausgangslage, Einlesen, Alt-Bau nur analysieren | gedeckt | `01` §1 bis §3 |
| B 2 sieben Prioritäten, VLC-Analyse | gedeckt | `13` §1 «Warum VLC schnell ist»; `01` §4; Rangfolge nur in `02` V-01 |

### 2.2 Abschnitt 3 Quellen

| Punkt | Status | Fundstelle |
|---|---|---|
| M3U-Datei, M3U/M3U8-URL, einzelne URL, Xtream, UDP, RTP, HTTP/HTTPS, HLS, MPEG-TS | gedeckt | `07` §1, §5; `03` FA-001 bis FA-006, FA-018, FA-019 |
| «Prüfe, welche weiteren Protokolle sinnvoll sind» | teilweise | F-12 und `03` FA-010 schliessen RTSP, SRT, RTMP aus, aber keine Bewertung mit Gründen; `07` §6.5 begründet nur FEC und IPv6 |
| Einheitliche Verwaltung der Quellen | gedeckt | `07` §1, `10` `live_sources`, `live_entries` |
| Multicast einfach einrichten | gedeckt | `07` §6.1, §6.2; `09` §2.1 |
| Netzwerkschnittstellen, VLANs, Gruppen, IGMP, Segmente, mehrere Karten | gedeckt | `07` §6.2 («VLAN-Unterschnittstellen»), §6.4, §6.5 |
| Zugriff von Geräten ausserhalb | gedeckt | `07` §7 |
| Codecs und Container | gedeckt | `06` §5; `14` §3.1; `04` §3.2 |
| Kein unnötiges Transcoding, Remuxing, Pufferung | gedeckt | V-17, `04` §1; Remuxing nur im Browser (`06` §3) |

### 2.3 Abschnitt 4 Streamingarchitektur

| Punkt | Status | Fundstelle |
|---|---|---|
| 4.1 Direct Streaming | gedeckt | `04` §7, F-8 |
| 4.2 Server Relay (sieben Anlässe) | gedeckt | `04` §3; Multicast, Limit, Geo über LTV-003, LTV-011 |
| 4.3 Dynamischer Auf- und Abbau | gedeckt | `04` §4, `05` §2.2 «Nachlauf» |
| 4.3 Sofortiger Beitritt | gedeckt | `04` §3.3 «Schub» |
| 4.3 Unterschiedliche Positionen durch lokales Timeshift | teilweise | `06` §4.1 «Leser und Spieler getrennt», `05` §5; kein Satz, dass Zuschauer mit Pause den geteilten Empfang nicht berühren |
| 4.3 Zentrale Wiederverbindung | gedeckt | `04` §4 «Wiederverbinden» |
| 4.3 Keine mehrfachen Upstream-Verbindungen | gedeckt | `03` FA-011, `14` AK-1-3 |
| 4.3 Verbindungslimits je Anbieter | gedeckt | `04` §3.5, LTV-008 |
| 4.3 Schutz vor unnötig geöffneten Streams | gedeckt | `03` FA-027, NA-014, F-4 |
| 4.3 Auswirkung von Prefetching auf Limits | gedeckt | `05` §2.2 «Quellen mit Limit»; `05` §3 300 ms |
| 4.3 «Gemeinsame Nutzung ausschliesslich im Rahmen der autorisierten Zugänge und Nutzungsbedingungen» | **fehlt** | Suche nach «Nutzungsbedingung», «autorisiert» ohne Treffer |
| 4.4 Automatische Auswahl, Ebenen global bis Netztyp | gestrichen | LTV-003 «keine Einstellung je Gerät oder Netz, keine Automatik» |

### 2.4 Abschnitt 5 Zapping

| Punkt | Status | Fundstelle |
|---|---|---|
| Prefetching, Prebuffering | gestrichen im Gerät (LTV-004); im Server gedeckt | `05` §2 «Warmhalten» |
| Preconnecting, Wiederverwendung von Verbindungen | gedeckt | `05` §3 Schritt 3 (HTTP/2, Reserveverbindung); `04` §3.3 |
| Wiederverwendung Player und Decoder, ohne Neuinitialisierung | gedeckt | `06` §2 «Decoder behalten», `03` FA-036 |
| Vorinitialisierung, intelligentes Caching, kurze Ringpuffer | gedeckt | `04` §3.2 |
| Schnelles Erkennen der Formate | gedeckt | `04` §3.3 (PAT, PMT zuerst), `live/probe` |
| Optimierung Startpuffer, adaptives Buffering | teilweise | `06` §2 Startpuffer 100 bis 250 ms, «nach Stocken 500 bis 1000 ms»; kein weiteres adaptives Verfahren |
| Keyframes und GOP | gedeckt, Risiko B1 | `04` §3.2, `05` §5 |
| Multicast Join und Leave | gedeckt | `07` §6.5, `05` §4 |
| Vorhersage des nächsten Senders | gedeckt | `05` §2.1, §3 «Zifferneingabe» |
| Minimierung von Protokollumwandlung | gedeckt | V-17 |
| Unterscheidung: normal, schnelles Hoch/Runter, Direktwahl, aktive und nicht aktive Streams, Multicast, Xtream mit Limit, lange Keyframe-Abstände | gedeckt | `05` §3, §4; `14` §4 Achse «Zustand» |
| Stabilität der laufenden Wiedergabe schützen | gedeckt | `05` §6 |

### 2.5 Abschnitte 6 bis 9

| Punkt | Status | Fundstelle |
|---|---|---|
| 6 Mobilnetz: nur aktueller Sender | gedeckt | F-5, `03` FA-030 |
| 6 Zuverlässige Erkennung des Netztyps, Grenzen je Plattform | teilweise | `06` §3.2 «Netzart»; Android-Erkennung für den Hinweis nicht beschrieben (A5) |
| 6 Manueller Datensparmodus | gestrichen (stillschweigend) | F-5 «es gibt nichts zu erkennen»; kein Papier sagt es für den Datensparmodus |
| 6 WLAN-Mobilfunk-Wechsel | gedeckt | `12` §2 |
| 6 Mobile Hotspots | fehlt (folgt aus F-5, aber nicht erwähnt) | Suche «Hotspot» ohne Treffer |
| 6 Sofortiges Beenden, Alternativen zu Prefetching | gedeckt | `06` §2.2, `05` §3, `04` §3.3 |
| 6 Konservative Strategie bei Unsicherheit | gedeckt | F-5 «immer nur der gewählte Sender» |
| 7 Pause: Ringpuffer, Dateien, RAM, Browser-Speicher, OPFS, Limits, Plattformen, Aufräumen, voller Speicher, Senderwechsel, Schliessen, Netzunterbruch, Zeitversatz, Rückkehr zu Live | gedeckt | `06` §4.1 bis §4.3, `03` FA-042 bis FA-048 |
| 7 Transparenz bei Geräten ohne Timeshift | gedeckt | `06` §4.3 «Browser ohne OPFS», «iPhone», `06` §5 |
| 7 Kurzer serverseitiger Puffer; keine dauerhafte Speicherung | gedeckt | `04` §3.2, V-07 |
| 8 Keine Aufnahme | gedeckt | V-08, `03` §3 |
| 9 VPN, WireGuard, OpenVPN, Policy Routing, DNS, IPv4/IPv6, Überwachung | gestrichen | LTV-011, V-12; `07` §8 behandelt «ausserhalb lösen», `07` §9 IPv4/IPv6 |

### 2.6 Abschnitte 10 bis 12

| Punkt | Status | Fundstelle |
|---|---|---|
| 10 XMLTV, M3U-EPG-URLs, Xtream-EPG, TVG-ID, Name, manuell, mehrere Quellen, Aktualisierung, Logos, Zeitzonen, Sommerzeit, Sprachen | gedeckt | `08` §2 bis §9 |
| 10 EPG aus DVB/MPEG-TS prüfen | gedeckt (verworfen) | `08` §13, LTV-014 |
| 10 Mapping-Assistent; fehlende Daten bremsen nicht | gedeckt | `08` §7, §12 |
| 11 Wiederverbindung, kurze Unterbrechungen, Paketverlust, kaputte Streams, Abbrüche, HLS-Discontinuities, Zeitstempel, Formatwechsel, unerreichbare Quelle, Ersatzquelle, Multicast-Abriss, hängende Player | gedeckt | `04` §4, `12` §1 bis §3, `06` §1.2 |
| 11 Adaptive Puffergrössen | teilweise | siehe 2.4 |
| 11 Netzwerk-Jitter, schwankende Bandbreite | **fehlt** | «Jitter» nur als VLC-Einstellung in `13` §1.1; Bandbreite nur als hingenommener Preis (LTV-001, `07` §7) |
| 11 VPN-Ausfälle | gestrichen | LTV-011, `07` §8 |
| 11 Kurz, anhaltend, unverträglich; kein Technikdeutsch für Zuschauer; Diagnose für Admins | gedeckt | `12` §1, §4, §5 |
| 12 Assistent, 14 Aufgaben | gedeckt | `09` §2.5 Tabelle «Die 14 Aufgaben», jede mit Fundstelle |
| 12 Einfach und für Experten; «Erweitert» zugeklappt; Aktualisierung ohne Verlust | gedeckt | `09` §2.4, §3 |

### 2.7 Abschnitte 13 bis 17

| Punkt | Status | Fundstelle |
|---|---|---|
| 13 Desktop-Browser, PWA, Smartphone, Android TV, Google TV | gedeckt | `06` §5, LTV-020 |
| 13 Tablets | teilweise | nur indirekt (Browser, Handy-App); kein eigener Eintrag |
| 13 Fire TV, zukünftige native Apps | gestrichen | LTV-020; B7: «was später nötig wäre» fehlt |
| 13 Je Plattform: Engine, Protokolle, Codecs, Direkt, Relay, Multicast, Timeshift, Prefetch, Speicher, Fernbedienung, Einschränkungen | gedeckt | `06` §2, §3, §5 |
| 13 Je Plattform: Hardwarebeschleunigung | teilweise | `13` §4.3 «mit Hardware», `01` §6; keine Spalte in `06` §5 |
| 14 CPU, RAM, Netz, Platte, Anzahl Streams und User, Skalierbarkeit | gedeckt (dünn) | `04` §9, `12` §6, `14` §4 «Last» |
| 14 Hardwarebeschleunigung des Servers | gestrichen (kein Transcoding) | `04` §1, `12` §6 Tabelle |
| 14 «auf vergleichsweise schwacher Serverhardware» | teilweise | keine Referenzhardware im Konzept genannt |
| 14 Energieverbrauch | **fehlt** | Suche «Energie» ohne Treffer |
| 14 Vermeidung von Hintergrundprozessen, Freigabe von Ressourcen | gedeckt | `12` §6 «Freigabe» |
| 14 Wirkung von Direkt, Relay, Shared, Remux, Transcoding | gedeckt | `12` §6 Tabelle «Wirkung der Wege» |
| 15 Dreizehn Kennzahlen | gedeckt | `14` §2 Tabelle, alle dreizehn vorhanden |
| 15 VLC als Referenz, gleiche Bedingungen, Ziele nach Einfluss getrennt, keine Zusage, Testmatrix | gedeckt | `14` §3.3, §1.1, §1.2, §4 |
| 16 Alle zwölf Punkte (VPN-Zugangsdaten entfallen) | gedeckt | `11` §2.1 bis §2.5, S-01 bis S-45 |
| 17 Technologien (libVLC, FFmpeg, GStreamer, libmpv, Media3, hls.js, mpegts.js, MSE, WebCodecs, eigene Komponenten) | gedeckt | `13` §2.1 bis §2.3 |
| 17 «Native Wiedergabe-Engines» (zum Beispiel Plattform-Player) | teilweise | nicht eigens bewertet |
| 17 Alle elf Kriterien | gedeckt | `13` §2.1 Zeilen von «Wiedergabestart» bis «Zukunft» |
| 17 Belege aus offiziellen Quellen | gedeckt | `13` §3 «belegt»/«nicht belegt» |

### 2.8 Abschnitte 18 bis 21

| Punkt | Status | Fundstelle |
|---|---|---|
| 18 Interview, Nummerierung LTV, Dokumentation | gedeckt | `02` §2 (LTV-001 bis LTV-022) |
| 19 Agents, unabhängige Prüfung | gedeckt, noch offen | `README.md` nennt `anhang/pruefung-*.md`; zur Prüfzeit lag nur der Auftrag in `anhang/` (C5) |
| 21 Grundsatz, Hinterfragen jeder Schicht | gedeckt | `README.md`; `13` §1.3 «Nicht übernommen» |

### 2.9 Die 31 Ergebnisse aus Abschnitt 20

| Nr | Ergebnis | Status | Fundstelle |
|---|---|---|---|
| 1 | Funktionale Anforderungen | gedeckt | `03` §1 |
| 2 | Nichtfunktionale Anforderungen | gedeckt | `03` §2 |
| 3 | Vollständige Entscheidungsdokumentation | gedeckt | `02` (Festlegungsliste «Abschnitt 4» fehlt, C1) |
| 4 | Systemarchitektur | gedeckt | `04` §2, §3 |
| 5 | Streamingarchitektur | gedeckt | `04` §3.1 bis §3.5 |
| 6 | Clientarchitektur | gedeckt | `06` §1, `04` §5 |
| 7 | Playerarchitektur | gedeckt | `06` §2, §3 |
| 8 | Netzwerkarchitektur | gedeckt | `07` |
| 9 | Multicast-Konzept | gedeckt | `07` §6 |
| 10 | VPN-Konzept | gestrichen | LTV-011; `07` §8 als Hinweis |
| 11 | Shared-Streaming-Konzept | gedeckt | `04` §3.3, §3.5; `05` §2 (kein eigenes Papier) |
| 12 | Timeshift-Konzept | gedeckt | `06` §4 |
| 13 | Zapping-Optimierungskonzept | gedeckt | `05` |
| 14 | EPG-Konzept | gedeckt | `08` |
| 15 | Einrichtungsassistent | gedeckt | `09` §2 |
| 16 | Datenmodell | gedeckt | `10` §2, §3 |
| 17 | API-Konzept | gedeckt | `10` §4 |
| 18 | Sicherheitskonzept | gedeckt | `11` |
| 19 | Berechtigungskonzept | gedeckt | `11` §3, `10` `live_profile_*` |
| 20 | Fehlerbehandlung | gedeckt | `12` §1 bis §4 |
| 21 | Monitoring und Diagnose | gedeckt | `12` §5, `09` §3 |
| 22 | Ressourcenmanagement | gedeckt | `12` §6, `04` §9 |
| 23 | Technologiebewertung | gedeckt | `13` |
| 24 | Architektur- und Sequenzdiagramme | teilweise | Architektur und Zustände (`04` §2, §4), Wechsel (`05` §3), Pause (`06` §4.1); kein Sequenzdiagramm für Beitritt zu geteiltem Empfang, Störung, Assistent (B9) |
| 25 | Performance-Ziele | gedeckt | `14` §1 |
| 26 | Benchmark-Konzept | gedeckt | `14` §2, §3 |
| 27 | Testkonzept | gedeckt | `14` §4, §5 |
| 28 | Migrationskonzept | gedeckt | `15` §3 |
| 29 | Rückfallstrategie | gedeckt | `15` §4 |
| 30 | Implementierungsphasen | gedeckt | `15` §2 |
| 31 | Technische Akzeptanzkriterien | gedeckt | `14` §6 |

### 2.10 Nur die Zeilen «fehlt», mit Detail

| Nr | Auftragspunkt | Was fehlt | Vorschlag |
|---|---|---|---|
| M-1 | B 4.3 «ausschliesslich im Rahmen der autorisierten Zugänge und Nutzungsbedingungen» | Kein Satz zur Nutzung geteilter Zugänge (Anbieterbedingungen können Weitergabe an mehrere Personen verbieten) | Hinweis im Assistenten bei Xtream mit Limit und Satz in `11` §1 oder `07` §4; Entscheid des Eigentümers |
| M-2 | B 14 Energieverbrauch | Keine Aussage, nicht einmal «keine Arbeit ohne Zuschauer nach 60 s» als Energiebeleg | Ein Satz in `12` §6 mit Verweis auf `NA-014` |
| M-3 | B 11 Netzwerk-Jitter und schwankende Bandbreite | Kein Verfahren, keine Aussage; nur «Bitrate passt sich nicht an» | Ein Absatz in `12` §3: Jitter fangen Startpuffer und Band im Gerät auf; Bandbreite: bewusst keine Anpassung (LTV-001) |
| M-4 (teilweise) | B 6 Hotspot und Datensparmodus | Nicht erwähnt, obwohl F-5 sie erledigt | Ein Satz in `06` §3.2 |
| M-5 (teilweise) | LTV-020 «was für Fire TV und iOS-App später nötig wäre» | Fehlt in allen Papieren | Abschnitt in `15` «Nach Stufe 4» oder `06` |

## 3. Widersprüche zwischen den Papieren

Schwere: hoch = ändert Verhalten oder verhindert den Bau; mittel = Papier muss angeglichen werden; niedrig = Zahl oder Wort.

### 3.A Widersprüche

| Nr | Schwere | Stelle 1 | Stelle 2 | Befund und Vorschlag |
|---|---|---|---|---|
| A1 | mittel | `06` §1 «Tonspuren»: «Der Merker liegt im Gerät, nicht im Server» (als Festlegung markiert) | `10` §2 `live_profile_state` (`audio_prefs`), §4.1 `PUT /live/channels/{id}/audio` «gewählte Tonspur merken»; `11` §3 «Tonspur sind je Profil» | Ein Ort wählen. Wenn im Gerät: Tabellenspalte und Operation streichen; wenn im Server: `06` ändern (gilt dann auf allen drei Geräten gleich) |
| A2 | mittel | `03` FA-078, `15` §4, `14` AK-1-14: Hauptschalter aus, Operationen für Zuschauer «antworten 404» | `10` §4.1 «`503 live_disabled`» | 404 oder 503 festlegen; 404 passt zu Regel «nicht sichtbar heisst 404» |
| A3 | hoch | `12` §2 Absatz nach Tabelle: «sendet alle 2 Sekunden ein leeres TS-Paket (PID `0x1FFF`)» während der Störung | `06` §1.2 «Der Wächter misst ankommende Bytes»; F-3 und `12` §2 Zeile «15 s ohne ein Byte auf der Verbindung»; `06` §1.2 «10 s ohne Daten» | Mit dem Leerpaket kommen immer Bytes: der Wächter löst nie aus, «ohne Daten» ist unklar. Das Leerpaket steht weder in `04` noch in `06`. Festlegen: Wächter zählt nur Nutzdaten (Pakete mit Bild oder Ton) oder Leerpaket streichen |
| A4 | mittel | LTV-004: «startet jeder Tastendruck sofort und bricht den vorigen Abruf ab» | `05` §3 und `03` FA-038: Gerät wartet 300 ms bei kalten Sendern mit Limit | Als Ausnahme kennzeichnen (Festlegung des Koordinators) und von Marco bestätigen lassen |
| A5 | mittel | F-5: «es gibt nichts zu erkennen»; `06` §3.2 «Nach F-5 wird sie nicht gebraucht» | F-5 selbst («Pause im Mobilnetz … zeigt einmal einen Hinweis»); `09` §4.4 «Mobilnetz (F-5)»; `08` §11 «Auf einer Verbindung mit Volumengrenze (F-5) lädt das Gerät Raster und Logos nur für das Sichtbare» | Hinweis und Spar-Verhalten brauchen eine Erkennung, die für den Browser (ausser Chrome Android) fehlt. Festlegen: Hinweis nur dort, wo erkennbar; Raster-Sparen streichen oder erklären |
| A6 | mittel | `04` §1 «keine Datei auf der Platte des Servers»; `03` NA-011; `14` AK-1-11 «schreibt im Betrieb keine Datei» | `08` §8 «Gespeichert im Zwischenspeicher des Servers» (Logos, ab Stufe 1 beim Import); `08` §4 «Zwischendatei»; `07` §1 M3U-Datei ablegen; `10` `live-epg.db` | Ausnahmen für Logos, Zwischendatei und abgelegte Dateien in `04` §1 und AK-1-11 nennen, oder die Logos im Arbeitsspeicher und in der Datenbank halten |
| A7 | niedrig | `03` FA-007 «Jede Quelle wird täglich und auf Knopfdruck aktualisiert» | `07` §1 «M3U-Datei: Keine Aktualisierung von selbst» | FA-007 auf Quellen mit Adresse einschränken |
| A8 | niedrig | F-3, `04` §4, `12` §2: Ersatzquelle nach 3 s | `14` AK-1-8: «läuft nach höchstens 5 s die zweite» | Grenze (3 s plus Wiedereinsatz) erklären oder gleichsetzen |
| A9 | niedrig | `14` §2 «mindestens 30 Wechsel je Fall» | `14` §3.3 «Je Sender und Gerät 10 Wechsel» | Unterschied Stufe 0 und Abnahme benennen oder angleichen |
| A10 | niedrig | `12` §2 letzte Zeile «5 min: Empfänger endet … ein Tastendruck stellt neu» | `04` §4 «gestört → aus: kein Zuschauer mehr»; `06` §1.2 «weitere Versuche alle 5 s, bis Daten kommen» | Das Gerät versucht alle 5 s neu und hält damit den Empfänger am Leben; die 5 Minuten greifen nie. Klären |
| A11 | niedrig | `03` FA-030 «im Gerät läuft kein zweiter Strom» | `05` §3 Schritt 3 (neuer Abruf vor Abbruch), `11` S-30 «höchstens zwei Ströme» | FA-030 auf «kein zweiter dauerhafter Strom» ändern |
| A12 | niedrig | LTV-007: AC-3, E-AC-3, MP2 «dekodiert ein WASM-Decoder» | `06` §3 «AC-3 oder E-AC-3, wo `isTypeSupported` es bejaht: als fMP4 über MSE» | Zusatz kennzeichnen (Festlegung) |
| A13 | niedrig | `15` §1 «höchstens fünf Kandidaten» | LTV-021 und `15` §2: Stufe 0 ohne Produktcode, also höchstens vier | «vier» |
| A14 | niedrig | `10` §1 «rund 40 Operationen» | `10` §4: gezählt 53 Operationen (Verb und Pfad), 42 Pfade | Vergleich mit den «121 Operationen» des alten Baus in gleicher Einheit |
| A15 | niedrig | F-13 «ein ADR» | `13` §4.4, `06` §2.1, `11` §4: ADR für FFmpeg-Tondecoder und WASM-Decoder; `15` §5 nennt nur einen neuen ADR und den Nachtrag zu ADR 0004 | Zwei Abhängigkeits-ADRs in `15` §5 aufnehmen |
| A16 | niedrig | `15` Stufe 4 «Pause dafür» (durchgereichtes HLS) | `06` §4.3 «Eine längere Pause … gehört nicht zur ersten Fassung» (nur Puffer von 30 bis 60 s) | Wortlaut angleichen: «kurze Pause im Puffer» |
| A17 | niedrig | `05` §2.1 «höchstens fünf Warmwünsche» | Tabelle nennt sechs Sender (davor, danach, einen weiter, zuletzt gesehen, Fokus, zuletzt geschaut) bei fünf Zeilen | «fünf Wünsche» meint Zeilen; Zahl der Sender angeben |
| A18 | niedrig | `09` §1 und `12` §4 «Zuschauer sehen vier Meldungen» | `09` §4.4 weitere Texte: «Wiedergabe beendet», «Pause-Speicher ausgeschöpft», «Kein Sender 123», «Die Pause lädt im Mobilnetz weiter» | «vier Fehlermeldungen» |
| A19 | niedrig | `03` NA-012, `04` §9 «unter 300 MB bei 12 warmen und 6 laufenden» | `04` §9 Obergrenze 32 empfangene Sender mal 16 MB = 512 MB | Höchstwert nennen |

Stufeninhalt `15` gegen LTV-021: Stufe 1 bis 4 stimmen Punkt für Punkt überein; die Untertitel-Auslegung (F-2) steht in `15` unter Stufe 4 und in `02`. Kein Widerspruch.

### 3.B Lücken und Anforderungen ohne Heimat

| Nr | Schwere | Befund | Fundstelle |
|---|---|---|---|
| B1 | hoch | Ring höchstens 16 MB und «zwei Vollbildabstände». Bei 15 Mbit/s und 10 s Vollbildabstand ist ein Vollbildabstand 18,75 MB: der Ring hält kein ganzes Startbild, nichts definiert, was dann geschieht (kein Start? kein Schub? Warnung?) | F-9; `04` §3.2 «wächst bis zur Obergrenze»; `05` §1 «0,5 bis 10 s» |
| B2 | mittel | Keine Zuordnung der Tabellen und Migrationen zu Stufen; `15` §1 Regel 3 verbietet «keine Migration» aus späterer Stufe, `10` liefert ein Modell | `10` §2, `15` §1 |
| B3 | mittel | Nicht kettbare HLS-Quellen (fMP4, getrennter Ton): `09` §2.2 Prüfung 7 meldet «wird durchgereicht» schon in Stufe 1, durchreichen gibt es erst in Stufe 4; Verhalten in Stufe 1 bis 3 undefiniert | `09` §2.2, `15` Stufe 1 und 4, `10` `hls_pass` |
| B4 | niedrig | Ziele in `14` §1.1 ohne Anforderung: «Senderleiste unter 50 ms» (Verweis auf FA-035 trägt keine Zahl), «Server bis erstes Byte unter 10 ms» (Verweis auf NA-004 trägt keine Zahl). NA-005 (Import 10 000 in unter 5 s) hat kein Messverfahren und kein Kriterium. NA-021 (Hinweis bei «Direkt») hat keinen Platz in `09` | `14` §1.1; `03` NA-004, NA-005, NA-021, FA-035 |
| B5 | niedrig | Bausteine ohne Paket in `04` §3: Entwurf des Assistenten, Logo-Abruf (`live.logo.fetch`), Wähler mit Netzschutz und Freigaben, Schnittstellenfindung, Warmhalter (Abschnitt 3.6, aber kein Paket) | `04` §3, `08` §8, `07` §6.2, `11` S-10 |
| B6 | mittel | `02` §2.1 und `README.md` verweisen auf eine Liste der Festlegungen in `02` «Abschnitt 4»; sie fehlt. In `05`, `11` und `12` steht keine einzige Markierung «Festlegung des Koordinators», obwohl dort Zahlen und Verhalten gewählt sind | `02` Zeile 77; `README.md` «Regeln»; Abschnitt 4 unten |
| B7 | niedrig | LTV-020: «das Konzept hält fest, was für sie [Fire TV, iOS-App] später nötig wäre» | nirgends |
| B8 | niedrig | Auftragspunkte ohne Text: M-1 bis M-4 (Abschnitt 2.10) | siehe dort |
| B9 | niedrig | Sequenzdiagramme für Beitritt weiterer Zuschauer, Störung und Wiederverbindung, Assistent fehlen | `04`, `05`, `06`, `09` |
| B10 | niedrig | Täglicher Abruf der Senderlisten (FA-007) hat kein Zeitfenster und keinen Jobnamen; für Programmdaten gibt es beides | `08` §3, `12` §6 |

### 3.C Falsche oder tote Verweise

| Nr | Stelle | Verweis | Befund |
|---|---|---|---|
| C1 | `02` Zeile 77, `README.md` «Regeln» | «in Abschnitt 4 zur Bestätigung» | `02` hat nur die Abschnitte 1 bis 3; Liste fehlt (siehe B6) |
| C2 | `07` §2 Zeile `tvg-logo` | «`08` Abschnitt 6» | Logos stehen in `08` §8; §6 ist die Zuordnung |
| C3 | `08` §7 erster Satz | «`09` Abschnitt 2.3» | Seite «Programm» steht in `09` §3; §2.3 sind die Meldungen des Assistenten |
| C4 | `09` §4.1 | «(`05` Abschnitt 1)» für «er wird dabei warm» | richtig: `05` §2.1 (Zeile «Zuletzt geschauter Sender») |
| C5 | `11` Kopf «Eine unabhängige Sicherheitsprüfung dieses Papiers steht in `anhang/`»; `README.md` `anhang/pruefung-*.md` | Dateien | zur Prüfzeit in `anhang/` nur `auftrag-2026-12-05.md` |
| C6 | `13` §1.3 Zeile «Takt nach dem Sender» | «`04` 3.2» | `04` §3.2 sagt nichts zum Takt; Aussage steht nur in `13` |

Weitere Verweise (rund 70 Stichproben auf «04 3.3», «05 2.1», «11 S-xx» und andere) stimmen. Alle 31 Massnahmen S-01 bis S-52 sind definiert; alle genannten S-Nummern in `07`, `08`, `09` existieren.

### 3.D Formale Prüfung

| Punkt | Ergebnis |
|---|---|
| Schweizer Schreibweise | kein Eszett in allen Dateien des Ordners |
| Kopfzeile mit Stand und Fassung | `01`, `03` bis `15`: «Stand: 5. Dezember 2026, Fassung 1». `02`: nur «Stand», keine Fassung. `README.md`: Stand, «Fassung 1» im Satz darunter, nicht in der Kopfzeile. `anhang/auftrag…`: bewusst wörtlich, ohne Kopf |
| README listet alle Papiere | Beim Beginn der Prüfung nur drei (`auftrag`, `01`, `02`) mit Text «Die übrigen Papiere … entstehen nach dem Interview». Während der Prüfung wurde die README ergänzt; jetzt stehen `01` bis `15`, Auftrag und `anhang/pruefung-*.md`. Zu klären bleibt C1 |
| Echte Multicast-Adressen eines Anbieters | keine (Suche nach 224 bis 239 und allen IPv4-Mustern: ohne Treffer ausser dem Metadatendienst in `11` S-11); Beispiele nur als `gruppe:port`, «X bis Y, Port Z» |
| Zugangsdaten, persönliche Daten | keine. `07` §4 nennt `username=&password=` leer als Aufrufmuster. Namen: nur «Marco», «Pixel» als Gerät |

## 4. Festlegungen des Koordinators (Liste zur Bestätigung durch Marco)

Gesammelt aus allen Papieren: alles, was Marco nicht entschieden hat (V-, LTV-, F-Nummern), aber in einem Papier als Zahl, Vorgabe, Verhalten oder Ausschluss steht. «markiert» heisst: das Papier nennt es «Festlegung des Koordinators» oder gleichwertig. Technische Mechanismen ohne Wirkung für Marco (zum Beispiel `recvmmsg`, Namen der Unterpakete) sind nicht aufgeführt. Zahlen, die LTV-019 ausdrücklich als vorläufig freigibt (NA-001 bis NA-007), sind ebenfalls nicht aufgeführt. Doppelte Aussagen sind zusammengefasst.

### 4.1 Ring, Empfang, Abgabe

| Nr | Festlegung | Fundstelle | markiert |
|---|---|---|---|
| K-001 | Empfangspuffer 4 MiB je Multicast-Socket | `04` §3.1 | nein |
| K-002 | Startbild = neuestes Vollbild mindestens 500 ms hinter dem Kopf, sonst das vorletzte | `04` §3.3 | teils («bestätigt oder ändert Stufe 0») |
| K-003 | Vollbild-Erkennung zuerst über `random_access_indicator`, dann über den Bildanfang (H.264, HEVC, MPEG-2) | `04` §3.2, `03` FA-016 | nein (technisch) |
| K-004 | Langsamer Zuschauer: Zeiger springt auf neuestes Startbild; beim dritten Mal in einer Minute schliesst der Server | `04` §3.3, `03` FA-024 | nein |
| K-005 | Durchgereichtes HLS: Segmente drei Zieldauern im Arbeitsspeicher, Warmhalten = Liste lesen und neueste Segmente voraus holen | `04` §3.4 | nein |
| K-006 | Karenz von 2 s, bis ein geschlossener Strom beim Anbieter nicht mehr zählt | `04` §3.5, `07` §4 | nein («Vorgabe», Stufe 0 prüft) |
| K-007 | Die Prüfung im Assistenten nimmt einen Platz am Zähler | `04` §3.5, `07` §5 | nein |
| K-008 | Fristen der Zustände: 5 s bis `gestört` beim Start, 2 s ohne Daten bei `empfängt` | `04` §4, `07` §6.5 | nein |
| K-009 | Wiederverbinden des Servers: sofort, nach 1, 2, 5 s, dann alle 5 s | `04` §4, `12` §2 | nein (für das Gerät markiert, für den Server nicht) |
| K-010 | Obergrenze 32 empfangene Sender; bei Erreichen weicht zuerst ein warmer, dann wird abgewiesen | `04` §9, `03` FA-034, `10` `max_receiving` | nein |
| K-011 | Strom wird bei Tageszeitende zur vollen Minute geschlossen; Server prüft jede Minute Sitzung, Recht, Tageszeit | `04` §6, `03` FA-081, `11` S-24 | nein |
| K-012 | Bei Tageszeitende bleibt der Strom nicht bis zum Sendungsende offen | `04` §6 | nein |
| K-013 | Sitzung (Cookie oder Bearer) statt kurzlebigem Token in der Adresse | `04` §6 | ja |
| K-014 | Direktweg: kein Start am Vollbild, kein Warmhalten, keine Ersatzquelle | `04` §7 | nein (Folge von F-8, nicht entschieden) |
| K-015 | Leeres TS-Paket (PID `0x1FFF`) alle 2 s während einer Störung | `12` §2 | nein (siehe A3) |
| K-016 | Empfänger endet nach 5 Minuten Störung, wenn kein Zuschauer wartet | `12` §2 | nein (siehe A10) |
| K-017 | Server schliesst bei «Schaust du noch?» nach 4 h 5 min selbst, falls das Gerät nicht antwortet | `12` §3 | nein |
| K-018 | Xtream-Fehler bei vollem Limit: wirksames Limit um 1 senken bis zur nächsten `user_info` | `12` §3 | nein |
| K-019 | HLS-Kette: nach drei Zieldauern ohne Segment gilt die Quelle als gestört; abgelaufene Adressen neu von der Einstiegsadresse | `12` §3 | nein |
| K-020 | Kein Neustart bei Zeitstempelsprüngen; Paketverlust wird nicht repariert | `12` §3 | nein (Lehre aus dem alten Bau) |
| K-021 | Kein Aufholen durch schnelleres Abspielen; «Live» löst einen neuen Abruf aus | `05` §5 | nein |

### 4.2 Warmhalten und Senderwechsel

| Nr | Festlegung | Fundstelle | markiert |
|---|---|---|---|
| K-022 | Höchstens fünf Warmwünsche je Zuschauer, Zusammensetzung nach Tabelle | `05` §2.1, `11` S-30 | nein |
| K-023 | Fokus muss 200 ms stehen, bevor ein Warmwunsch geht | `05` §2.1, `03` FA-029 | nein |
| K-024 | Bei Platzmangel endet der warme Empfänger mit dem ältesten Wunsch | `05` §2.2 | nein |
| K-025 | Quellen mit Limit grösser 1: ein Platz bleibt immer für Zuschauer frei; bei Limit 1 nichts warm | `05` §2.2, `03` FA-032 | nein |
| K-026 | Wünsche eines Zuschauers verfallen 60 s nach Ende seines Stroms | `05` §2.2 | nein |
| K-027 | Gerät wartet 300 ms auf einen weiteren Tastendruck, wenn der Sender kalt ist und die Quelle ein Limit hat | `05` §3, `03` FA-038 | nein (siehe A4) |
| K-028 | Zifferneingabe: Schalten nach 1,2 s oder mit OK; wahrscheinlichster Sender wird schon während der Eingabe Warmwunsch | `05` §3, `03` FA-039 | nein |
| K-029 | Je Gerätesitzung höchstens zwei Ströme gleichzeitig; Ratenbegrenzung für `warm` und `timing` | `11` S-30, S-31 | nein (Werte der Rate offen) |

### 4.3 Quellen, Import, Aktualisierung

| Nr | Festlegung | Fundstelle | markiert |
|---|---|---|---|
| K-030 | M3U: Datei höchstens 50 MB, 200 000 Einträge, Zeile 16 KiB; Windows-1252 als Rückfall; BOM entfernt; `#EXTM3U` darf fehlen | `07` §2, `11` S-40 | nein |
| K-031 | `tvg-shift` wird eingerechnet; `catchup*` und `#KODIPROP` werden gelesen und verworfen | `07` §2 | teils (Catch-up in `03` §3 ausgeschlossen) |
| K-032 | `udp://` ohne `@` und ohne Multicast-Adresse nicht unterstützt | `07` §2 | ja |
| K-033 | Stabile Kennung: `stream_id`, `tvg-id` (wenn eindeutig), sonst Hash aus bereinigtem Namen und Gruppe | `07` §3, `10` §2 | nein |
| K-034 | Umbenannter Eintrag wird über gleiches Ziel erkannt und übernimmt Sender und Zuordnungen | `07` §3 | ja |
| K-035 | Fehlender Eintrag wird erst nach drei Läufen in Folge ausgeblendet | `07` §3, `10` §2 | nein |
| K-036 | Aktualisierung gilt als fehlgeschlagen bei leerer Liste oder unter der Hälfte der Einträge | `07` §3 | ja |
| K-037 | M3U-Datei wird nicht von selbst aktualisiert, neu ablegen ersetzt (siehe A7) | `07` §1 | nein |
| K-038 | Xtream: Filme und Serien nie gelesen; neutraler User-Agent als Vorgabe; höchstens fünf Weiterleitungen; Antworten höchstens 50 MB; `user_info` nur bei Import, Aktualisierung und nach Abweisung | `07` §4, `11` S-42 | nein |
| K-039 | HLS mit `SAMPLE-AES` oder anderem Kopierschutz: nicht unterstützt | `07` §5 | nein |
| K-040 | Erkennung der Art: M3U8 mit `#EXTINF` = Liste, mit `#EXT-X-TARGETDURATION` oder `#EXT-X-STREAM-INF` = Strom | `07` §1, §5 | nein |
| K-041 | Multicast-Suche: erste Gruppe 3 s auf allen Karten, bei Misserfolg zweite und dritte Gruppe; Docker-Brücken ausgeschlossen | `07` §6.2 | nein |
| K-042 | Dauerprüfung Multicast 6 Minuten, blockiert das Speichern nicht | `07` §6.4, `09` §2.2 | nein (LTV-010: «länger als 5 Minuten») |
| K-043 | Host-Netz erkannt über `SLOUCHCAT_HOST_NETWORK=on` | `07` §6.1 | ja |
| K-044 | Freigabe = kleinstes Netz und Portbereich, die alle Einträge decken; Aktualisierung kann sie nicht ausweiten | `07` §6.3, `11` S-12 | nein (LTV-010: «genau diese Ziele») |
| K-045 | Kein FEC (SMPTE 2022-1); kein IPv6-Multicast | `07` §6.5, §9 | IPv6 ja, FEC nein |
| K-046 | Hinweis «Kein VPN in Slouchcat» in «Erweitert» und bei nicht erreichbarer Adresse | `07` §8, `09` §2.3, §2.4, `11` S-52 | nein (LTV-011: «Gar nichts») |
| K-047 | Täglicher Abruf der Senderlisten (ohne Zeitfenster) | `03` FA-007, `12` §6 | nein |

### 4.4 Programmdaten und Logos

| Nr | Festlegung | Fundstelle | markiert |
|---|---|---|---|
| K-048 | Rang der Programmquellen: von Hand eingetragene zuerst, dann nach Import | `08` §2 | ja |
| K-049 | Ein Sender bezieht sein Programm aus genau einer Quelle, nie gemischt | `08` §2 | ja |
| K-050 | Abrufzeiten 04:30 bis 06:30 und 16:30 bis 18:30 Ortszeit des Servers | `08` §3 | ja |
| K-051 | Wiederholung nach Fehler nach 15 Minuten und einer Stunde | `08` §3 | ja |
| K-052 | XMLTV: nur unverpackt und gzip, `xz` und `zip` nicht | `08` §4 | ja |
| K-053 | Textlängen Titel 300, Beschreibung 4000 Zeichen | `08` §4 | ja |
| K-054 | Grösse XMLTV 100 MB gepackt, 1 GB entpackt | `08` §4, `11` S-41 | nein |
| K-055 | Zeiten in UTC; fehlender Versatz gilt als UTC; fehlendes Ende = Beginn der nächsten; bei Überlappung gewinnt die spätere Sendung; Lücken bleiben | `08` §5 | nein |
| K-056 | Namensbereinigung (HD, FHD, UHD, 4K, SD, Länderpräfix, Klammern) und Sperrgründe (+1, Regionalfenster, Länder, Ziffern, Mehrfachtreffer) | `08` §6 | nein |
| K-057 | Zuordnungs-Assistent: drei ähnlichste Vorschläge; «Alle Vorschläge übernehmen» nur bei hoher Ähnlichkeit; abgelehnte Vorschläge werden gemerkt | `08` §6, §7 | nein |
| K-058 | «Kein Programm» ist eine Zuordnung von Hand | `08` §7 | nein |
| K-059 | Logos: Server holt und speichert, Geräte laden nur von Slouchcat; Rangfolge mit «von der Verwaltung gesetzt» zuerst; höchstens 2 MB | `08` §8, `11` S-43 | nein |
| K-060 | Logo, das nicht ladbar ist, wird nach 7 Tagen neu versucht | `08` §8 | ja |
| K-061 | Programmtexte in der Sprache des Profils, sonst erste der Datei | `08` §5 | nein |
| K-062 | Abbild «Jetzt/Danach» wird jede Minute neu berechnet; Raster 6 Stunden und 50 Sender je Seite | `08` §10, §11 | Raster ja, Minute nein |
| K-063 | Abruf und Zuordnung mit niedriger Priorität und einer Verbindung | `08` §12 | nein |
| K-064 | `xmltv.php` zählt nicht als Verbindung im Sinn des Limits; `get_short_epg` wird nicht genutzt | `08` §9 | nein («nicht belegt») |
| K-065 | Programmdaten in eigener Datei `live-epg.db`, nicht in der Sicherung | `08` §10, `10` §3 | ja |

### 4.5 Oberflächen und Rechte

| Nr | Festlegung | Fundstelle | markiert |
|---|---|---|---|
| K-066 | Pfade der Seiten (`/admin/live/…`, `/live/…`) | `09` §1, §3, §4 | ja |
| K-067 | Entwurf des Assistenten verfällt nach 30 Minuten; höchstens drei Entwürfe | `09` §2, `10` §4.2, `11` S-34 | nein |
| K-068 | «Weiter» im Assistenten gesperrt, solange kein Sender nutzbar ist | `09` §2.1 | ja |
| K-069 | Stichprobe im Assistenten: bis fünf Sender, je 5 s, nacheinander bei Limit | `09` §2.2 | ja |
| K-070 | Gruppen bis 300 Sender vorgewählt, darüber keine | `09` §2.4 | ja |
| K-071 | Nicht spielbarer Sender bleibt wählbar, startet aber nicht | `09` §4.1 | ja |
| K-072 | Senderleiste schliesst nach 4 s ohne Bedienung | `09` §4.2 | ja |
| K-073 | Ladezeichen nach 2 s Störung, Drehrad erst nach 2 s Ladezeit | `09` §4.4, `12` §2 | nein |
| K-074 | «Schaust du noch?»: jede Taste zählt als Ja; Text «Wiedergabe beendet» mit «Weiter» | `09` §4.4 | nein |
| K-075 | Reiter «Favoriten» nur wenn vorhanden; Favorit setzen mit langem OK; Raster zeigt «Heute» bis «+6» | `09` §4.1, §4.3 | nein |
| K-076 | Eintrag «Live-TV» nur, wenn das Profil das Recht und mindestens einen Sender hat | `09` §4 | nein |
| K-077 | Quelle löschen löscht Sender ohne weitere Quelle samt Favoriten | `10` §2, `09` §3 | nein |
| K-078 | Hauptschalter «Live-TV» ab Werk aus; bei «aus» 404 (oder 503, siehe A2) | `03` FA-078, `15` §4, `10` §4.1 | ja (404/503 nein) |
| K-079 | Neue Profile ohne Altersgrenze: Live-TV ein, alle Gruppen | `11` §3 | nein |
| K-080 | Wer abgewiesen wird, sieht nur laufende Sender seiner erlaubten Gruppen | `11` §3 | nein |
| K-081 | Gestaltung: Abschnitte zugeklappt, ein Formular je Seite, Texte nur als Entwurf | `09` §1 | nein (Verweis auf Marcos Regeln) |

### 4.6 Clients und Pause

| Nr | Festlegung | Fundstelle | markiert |
|---|---|---|---|
| K-082 | Tonspur-Merker im Gerät (siehe A1) | `06` §1 | ja |
| K-083 | DVB-Untertitel ab Werk aus | `06` §1 | nein |
| K-084 | Wächter: weitere Versuche alle 5 s; Verbindung zum Server: Takt sofort, 1, 2, 5, dann 5 s | `06` §1.2 | ja |
| K-085 | Spielerfehler: neu vorbereiten, beim zweiten Fehler in 10 s neuer Abruf; Spieler ohne Bild trotz Daten nach 5 s neu | `06` §1.2 | nein |
| K-086 | Startpuffer-Kandidat 100 bis 250 ms, Puffer höchstens 15 s | `06` §2 | nein (Stufe 0 misst) |
| K-087 | Decoder wird nur bei gleichem Codec, Profil, Bildgrösse und Bildrate behalten | `06` §2 | nein |
| K-088 | Sender mit unbekannten Formaten gelten als spielbar | `06` §1.1 | nein |
| K-089 | Bedienung in Apps (Kanaltasten, Wischen, «Last») und Browser (Tasten) | `06` §2.2, §3.2 | ja |
| K-090 | Handy-App nur im Vordergrund; Verlassen beendet den Abruf und löscht das Gespeicherte | `06` §2.2 | ja |
| K-091 | Browser-Tab im Hintergrund spielt weiter | `06` §3.2 | nein |
| K-092 | WASM-Ton in Stereo; `playbackRate` bis 2 %; Regelschleife 250 ms; Ziel unter 40 ms | `06` §3.1 | Stereo und 2 % ja, Rest nein |
| K-093 | FFmpeg-Zusatz ohne GPL-Teile, als austauschbare `.so`; WASM-Decoder als eigene Datei | `06` §2.1, `13` §4.3 | nein |
| K-094 | Ringdatei in Stücken zu 64 MB; Zeitverzeichnis je Sekunde | `06` §4.2 | nein |
| K-095 | Reserve der Pause: Apps 1 GB oder 10 %, Browser 500 MB | `06` §4.2 | ja |
| K-096 | Spulen springt zum nächsten Vollbild; weitere Pause an der Grenze erst nach «Live» oder Vorspulen | `06` §4.2 | nein |
| K-097 | Browser ohne OPFS: Pause höchstens 64 MB im Arbeitsspeicher | `06` §4.3 | ja |
| K-098 | iPhone: Pause bis Stufe 3 nicht zugesagt | `06` §4.3 | nein |
| K-099 | Durchgereichtes HLS: nur Pause im Puffer von 30 bis 60 s, längere nicht in der ersten Fassung | `06` §4.3 | ja |
| K-100 | Pufferpflege MSE: 10 s hinter, höchstens 10 s vor der Abspielstelle | `06` §3 | nein |

### 4.7 Technologie, Messung, Stufen, Repo

| Nr | Festlegung | Fundstelle | markiert |
|---|---|---|---|
| K-101 | go-astits und mediacommon als Vergleich und Rückfall; mpegts.js nur unter Bedingungen | `13` §4.1, §4.3 | ja |
| K-102 | Rückfall libVLC: bei klar verfehlten Zielen libVLC messen und Marco fragen | `13` §4.2 | nein |
| K-103 | Kein HTTP/2 ohne TLS; keine CORS-Freigabe am Strom | `11` §4, S-23 | nein |
| K-104 | Wegwerf-Zweig für Stufe 0, nie gemergt | `14` §3.2 | ja |
| K-105 | Geräte der Stufe 0 (TV-Box, Pixel, Rechner mit Chrome und Firefox, Safari) | `14` §3.4 | ja |
| K-106 | Messverfahren: Kamera mit 240 Bildern je Sekunde, 10 Wechsel je Sender und Gerät (Stufe 0), 30 Wechsel (Abnahme) | `14` §2, §3.3 | nein |
| K-107 | Zusätzliche Ziele: Senderleiste unter 50 ms, Server bis erstes Byte unter 10 ms | `14` §1.1 | nein |
| K-108 | Schätzwerte: Import 10 000 Einträge unter 5 s; unter 300 MB RAM; CPU unter 2 % | `03` NA-005, NA-012, NA-013 | NA-013 ja, Rest als Schätzung benannt |
| K-109 | CI meldet Verschlechterung der Umschaltzeit über 20 % | `14` §5 | ja |
| K-110 | Alle Akzeptanzkriterien AK-0 bis AK-4 mit ihren Zahlen (1000 Wechsel, 30 Sender, 5 Wechsel je Sekunde, 30 Minuten Pause, vier Stunden) | `14` §6 | nein |
| K-111 | Pflicht-Kombinationen der Testmatrix | `14` §4 | nein |
| K-112 | Programm-Ziele für Stufe 2: unter 60 s und unter 150 MB | `08` §14 | ja |
| K-113 | Reihenfolge innerhalb Stufe 1 | `15` §2 | ja |
| K-114 | Stufe 1 ein Kandidat; ein Kandidat je Stufe; höchstens fünf | `15` §1, §2 | nein |
| K-115 | Migration: neue Migrationen wieder ab 00087; dev neu aufgesetzt; test aufgefrischt | `15` §3 | nein (Verlust von dev von Marco am 5.12. in Kauf genommen) |
| K-116 | Liste der Repo-Änderungen bei Freigabe und im Bau (Titel des ADR, Wortlaut Regel 11, eigener PR vor Stufe 0) | `15` §5 | nein (teils durch F-13 gedeckt) |
| K-117 | Namen der Tabellen und Operationen sind Vorschläge | `10` Kopf | ja |
