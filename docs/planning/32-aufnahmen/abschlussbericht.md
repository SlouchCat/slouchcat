# Konzept 32 (Fernsehaufnahmen): Abschlussbericht

Stand: 22. Dezember 2026, Commit `6cca8dee8`. Der Bericht erfüllt Abschnitt 13 des
[Auftrags](auftrag-2026-12-19.md): je Vorgabe DVR-001 bis DVR-019 Stand, Komponenten, Dateien, Schnittstellen,
Migrationen, Nachweise, Einschränkungen und offene Punkte.

**Kurz:**

- Alle 19 Vorgaben sind im Server und, soweit sie eine Oberfläche haben, in den Oberflächen umgesetzt. Eine
  unabhängige Durchsicht am 22. Dezember 2026 fand DVR-001 bis DVR-019 im Code erfüllt.
- **Nicht geprüft** ist die Wiedergabe an einem Gerät oder Emulator (DVR-013, DVR-017). Für Android gibt es nur
  Robolectric-Tests, also Tests ohne Gerät und ohne echten Decoder.
- Marco hat am 22. Dezember 2026 den Stand auf dev abgenommen (Wortlaut im Entscheidungsprotokoll). Die Punkte
  O-2 bis O-14 hat er dabei nicht einzeln bestätigt, und er hat nicht gesagt, ob er die Apps an einem Gerät
  ausprobiert hat.

## 1. Wie der Bericht zu lesen ist

| Stand | Bedeutung |
|---|---|
| **Vollständig umgesetzt** | Das Verhalten ist gebaut, und Tests für die Kriterien aus Abschnitt 18 des Konzepts sind benannt |
| **Teilweise umgesetzt** | Ein Teil der Vorgabe fehlt im Code |
| **Nicht umgesetzt** | Nichts davon ist gebaut |
| **Nicht geprüft** | Gebaut, aber ohne Nachweis; was genau fehlt, steht dabei |

Ein grüner Testlauf allein belegt nicht, dass eine Vorgabe erfüllt ist. Die Tests laufen gegen künstliche Ströme,
nachgebaute Anbieter und eine austauschbare Uhr. Dieser Bericht nennt Tests, die es im Code gibt; er ist kein
Laufbeleg. Die Laufbelege stehen in [CURRENT_STATUS.md](../../dev/CURRENT_STATUS.md) (je Paket) und im Pull Request
(`task ci` und CI des zusammengeführten Stands).

Namen ohne Pfad: `Test…` sind Go-Tests unter `server/internal/`. Die Orte der übrigen Tests:

| Kürzel | Ort |
|---|---|
| Web | `web/src/features/livetv/`, `web/src/features/admin/livetv/`, `web/src/features/admin/stats/` (`*.test.tsx`) |
| e2e | `web/e2e/*.spec.ts` (Playwright, Chromium und Firefox, mit Tastaturtest) |
| Handy | `android/app-mobile/src/test/kotlin/com/slouchcat/app/mobile/` (Robolectric) |
| TV | `android/app-tv/src/test/kotlin/com/slouchcat/app/tv/` (Robolectric) |
| Kern | `android/core/{browse,media,player}/src/test/` |

## 2. Gemeinsames

**Komponenten**

| Teil | Dateien |
|---|---|
| Planung, Schreiber, Löschen, Metadaten, Wiedergabe, Statistik | `server/internal/recording/` |
| Ordner, Marke, sichere Pfade | `server/internal/recording/store/` |
| Mitschnitt am einen Empfang | `server/internal/live/tap.go` |
| Wandlung für Geräte ohne MPEG-TS | `server/internal/transcode/recording.go`, `recording_run.go`, `recording_anchor.go`; Entscheid in `server/internal/playback/recording.go` |
| Titelsuche für die Zuordnung | `server/internal/metadata/recording_titles.go` |
| Schnittstelle | `api/openapi.yaml`, `server/internal/api/recording_handlers.go`, `recording_match_handlers.go`, `recording_playback_handlers.go` |
| Web-App | `web/src/features/livetv/`; Verwaltung `web/src/features/admin/livetv/RecordingsTab.tsx`; Statistik `web/src/features/admin/stats/RecordingsStats.tsx` |
| Handy-App | `android/app-mobile/src/main/kotlin/com/slouchcat/app/mobile/recordings/`, `…/livetv/LiveTvRecordings.kt`, `…/player/RecordingPlayer.kt` |
| TV-App | `android/app-tv/src/main/kotlin/com/slouchcat/app/tv/recordings/`, `…/player/RecordingPlayer.kt` |
| Gemeinsam für beide Apps | `android/core/browse/…/recordings/`, `android/core/media/…/RecordingsRepository.kt`, `android/core/player/…/LiveRecordingPlayback.kt` |
| Betrieb | `deploy/compose.recordings.yaml`, `scripts/env/refresh.sh`, `scripts/env/dev-deploy.sh` |

**Schnittstellen.** Der Vertrag ist nur ergänzt, nichts ist gebrochen. Gebaut wurde unter 1.60.0; veröffentlicht
wird es mit 1.61.0. Die Operationen stehen im [Konzept](README.md), 13.1 (Zuschauer, `x-clients: [app, tv]`) und
13.2 (Verwaltung), die späteren Ergänzungen in 13.4. Über das Konzept hinaus kamen im Bau dazu:
409 `recording_folder_invalid`, 422 `rule_limit_reached`, 409 `recording_not_playable` und 409 `progress_required`.

**Migrationen** (alle nur vorwärts):

| Nr. | Inhalt | Vorgaben |
|---|---|---|
| 00109 | Aufnahmeordner, Kontoschlüssel, Kontingente | DVR-002, 010, 015 |
| 00110 | Folgenangaben der Programmdaten | DVR-003, 011 |
| 00111 | Aufnahmen, Sicht `visible_recordings` | DVR-001, 005, 006, 011, 012, 014, 018 |
| 00112 | Serienregeln | DVR-003, 004 |
| 00113 | Löschliste und Verlauf | DVR-016, 019 |
| 00114 | Metadaten der Aufnahmen | DVR-006, 008 |
| 00115 | Wiedergabe und Fortschritt | DVR-009, 013, 019 |
| 00116 | Wiedergabezeit je Viertelstunde | DVR-019 |
| 00117 | Programmdaten nach dem Update neu holen | Programmführer, sieben Tage |

## 3. Stand je Vorgabe

### DVR-001: Empfang geteilt, Plätze geschützt

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `live/tap.go`, `recording/planner.go`, `recording/writer.go`.
- **Schnittstellen:** Zustand `waiting` mit Grund `no_slot`; `getLiveStatus` nennt «Aufnahme» als Grund.
- **Migrationen:** 00111.
- **Nachweise:** `TestTapJoinsARunningReception`, `TestTapKeepsItsSlotAgainstAViewer`,
  `TestTapTakesNoSlotOfAViewerOrARecording`, `TestTapDisplacesReceptionsWithoutAViewer`,
  `TestTapWaitsWhileAViewerSwitchesChannels`, `TestRecordingAndAViewerOnOneSlot`,
  `TestRecordingThreeAccountsOneConnection`, `TestPlannerWaitingTriesAgain`.
- **Einschränkungen:** Eine laufende Aufnahme behält ihren Platz auch bei gestörter Quelle bis zum Ende ihres
  Fensters (O-8). Bei einem Zugang mit einem Platz ist so lange kein anderer Sender schaubar.
- **Offen:** Kein Nachweis gegen einen echten Anbieter.

### DVR-002: Kontingent je Konto

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/quota.go`, `recording/planner.go`; Verwaltung `RecordingsTab.tsx`,
  `AccountRecordings.tsx`; Speicheranzeige in allen drei Apps.
- **Schnittstellen:** `getLiveRecordingStorage`, `listLiveRecordingAccounts`, `setLiveRecordingQuota`,
  `updateLiveRecordingSettings`.
- **Migrationen:** 00109.
- **Nachweise:** `TestQuotas`, `TestPlannerQuotaAndAdmission`, `TestPlannerQuotaLimit`,
  `TestPlannerConcurrentAdmissions`, `TestCreateInstantChecksStorageAndQuota`,
  `TestDeleteRecordingLetsAWaitingRecordingBegin`; e2e `admin-tv-recordings.spec.ts`; Handy
  `RecordingBlocksTest` (`theStorageCardIsOneText`); TV `RecordingsPageTest`
  (`theQuotaAndAnUnavailableFolderAreSaid`).
- **Einschränkungen:** Das Kontingent entscheidet nur über den Beginn. Eine laufende Aufnahme darf es
  überschreiten. Die Belegung laufender Aufnahmen ist bis zu 10 Sekunden alt.
- **Offen:** nichts.

### DVR-003: Serienaufnahme, jede Folge einmal

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/rules.go`, `recording/series.go`, `live/epg/`.
- **Schnittstellen:** `createLiveRecordingRule`, `listLiveRecordingRules`, `deleteLiveRecordingRule`.
- **Migrationen:** 00110, 00112.
- **Nachweise:** `TestRulePlansEachEpisodeOnce`, `TestRuleSkipsOnlyWholeEpisodes`, `TestRuleAfterAFailedEpisode`,
  `TestRuleRecordsAgainAfterAnInstantEpisode`, `TestRuleMarkerBlocksTheAiring`, `TestSameEpisode`,
  `TestMatchEpisodeKeyInTheRule`, `TestRuleSurvivesRestart`, `TestRuleStopsAtThePlannedLimit`; Handy
  `LiveTvRecordingsFeatureTest` (`theSeriesOfARunningProgrammeRecordsTheEpisodeToo`); TV
  `LiveTvGuideRecordingsTest` (`aSeriesWhoseProgrammeIsStillToComeOrdersTheRuleOnly`).
- **Einschränkungen:** Wie gut Folgen erkannt werden, hängt an den Programmdaten des Anbieters. Im Zweifel wird
  doppelt aufgenommen. Eine spätere Ausstrahlung einer abgesagten Folge wird wieder geplant.
- **Offen:** nichts.

### DVR-004: Regel nur für ihren Sender

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/rules.go`.
- **Schnittstellen:** wie DVR-003; Zustand «Sender fehlt» an der Regel.
- **Migrationen:** 00112.
- **Nachweise:** `TestRulePlansEachEpisodeOnce` (die Folge auf einem zweiten Sender wird nicht geplant),
  `TestRuleWithoutItsChannel`, `TestRuleChannelSwitchedOff`.
- **Einschränkungen:** keine bekannt.
- **Offen:** nichts.

### DVR-005: Ändern und Löschen

- **Stand:** vollständig umgesetzt, eingeschränkt durch O-4 (siehe unten).
- **Komponenten:** `recording/recordings.go`, `recording/delete.go`, `recording/correct.go`.
- **Schnittstellen:** 403 `recording_not_yours`; `canEdit` an Aufnahmen, Regeln und Kennzeichen des
  Programmführers.
- **Migrationen:** 00111, 00112.
- **Nachweise:** `TestRecordingViewerRights`, `TestRecordingRights`, `TestRecordingRuleViewers`,
  `TestDeleteRecordingRights`, `TestProfileDeletingHandsOver`, `TestActivityNamesNoTitle`; Handy
  `RecordingScreenTest` (`withoutTheRightNothingChanges`); TV `RecordingPagesTest`
  (`withoutTheRightToChangeTheDetailsSaySoAndTheFocusIsOnTheInformation`).
- **Einschränkungen:** Ein Profil mit Altersgrenze kann seine eigene Bestellung nicht absagen, solange deren
  Freigabe unbekannt oder zu hoch ist (O-4). Das Hauptprofil kann es.
- **Offen:** O-4 und O-13 sind von Marco nicht einzeln bestätigt.

### DVR-006: Altersregel

- **Stand:** vollständig umgesetzt.
- **Komponenten:** Sicht `visible_recordings`, `recording/recordings.go`, `recording/match.go`,
  `recording/playback.go`.
- **Schnittstellen:** 404 für alles nicht Sichtbare; 202 ohne Inhalt für eine Bestellung, die das Profil nicht
  sehen darf.
- **Migrationen:** 00111, 00114.
- **Nachweise:** `TestRecordingsAgeRule`, `TestRuleVisibility`, `TestCreateHiddenOrderAnswersLikeANewOne`,
  `TestMatchAgeRule`, `TestMatchAgeFollowsTheCountry`, `TestRecordingQueriesCarryTheRules`,
  `TestLibrarySearchKeepsTheRules`, `TestRecordingEntryFollowsTheVisibility`; Kern `RecordingsRepositoryTest`
  (`anOrderTheProfileMayNotSeeStandsHidden`).
- **Einschränkungen:** Sendungen ohne Treffer, etwa Nachrichten und Sport, haben keine Freigabe und bleiben für
  Profile mit Altersgrenze unsichtbar. Das ist so gewollt.
- **Offen:** Ein Profil kann viele Aufträge anlegen, die es selbst nicht sieht (Abschnitt 6, Frage 1).

### DVR-007: Originalqualität

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/writer.go`, `recording/store/file.go`.
- **Schnittstellen:** keine Einstellung zur Qualität.
- **Migrationen:** keine eigene.
- **Nachweise:** `TestWriterRecordsAProgramme`, `TestRecordingEndToEnd` (die Datei gleicht dem gesendeten Strom
  Paket für Paket), `TestWriterTablesChange`, `TestRecordingStartsNoTranscoder`,
  `TestRecordingWritePathImportsNoTranscoder`, `TestRecordingContractHasNoQualityKnob`.
- **Einschränkungen:** Der Empfang einer HLS-Quelle in fMP4 wird wie beim Schauen umgepackt und verliert dabei die
  Untertitel. Die Aufnahme bleibt im Original; erst beim **Abspielen** im Browser wird der Ton in AAC gewandelt.
  Browser zeigen DVB-Untertitel und Teletext nicht.
- **Offen:** Kein Test auf Dienstebene nimmt eine HLS-Quelle in fMP4 auf.

### DVR-008: Metadaten und Korrektur

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/match.go`, `recording/correct.go`, `metadata/recording_titles.go`; Web
  `MatchRecordingDialog.tsx`; TV `RecordingMatchScreen.kt`; Handy `RecordingDetail.kt`.
- **Schnittstellen:** `searchLiveRecordingMatch`, `setLiveRecordingMatch`, `clearLiveRecordingMatch`,
  `getLiveRecordingImage`.
- **Migrationen:** 00114.
- **Nachweise:** `TestMatchUniqueness`, `TestMatchKeepsHand`, `TestMatchNeverInThePlanner`, `TestMatchCorrection`,
  `TestMatchSchedule`; Web `MatchRecordingDialog.test.tsx`; Handy `RecordingScreenTest`
  (`theCorrectionAsksItsPage`); TV `RecordingMatchPageTest`
  (`choosingAHitAndSavingGoesBackToTheDetailsWhichReadTheRecordingAgain`).
- **Einschränkungen:** Nur TMDB. Ein kurzer, häufiger Titel bekommt keinen automatischen Treffer.
- **Offen:** TVDB und fanart.tv (Abschnitt 6, Frage 5).

### DVR-009: Nur unter Fernsehen › Aufnahmen

- **Stand:** vollständig umgesetzt.
- **Komponenten:** eigene Tabellen ausserhalb der Bibliothek; Seiten «Aufnahmen» in allen drei Apps.
- **Schnittstellen:** `listLiveRecordings`, `getLiveRecording`; kein Download.
- **Migrationen:** 00111, 00115.
- **Nachweise:** `TestRecordingMatchStaysOutOfTheLibrary`, `TestValidateNewRootRefusesTheRecordingFolder`,
  `TestLibraryGroupsSeries`, `TestPlaybackWatchedStays`, `TestPlaybackProgressInAnswers`; e2e
  `tv-recordings.spec.ts`, `tv-recordings-content.spec.ts`, `tv-recording-detail.spec.ts`; Handy
  `RecordingsScreenTest` (`everyTabPhone`); TV `RecordingsPageTest`
  (`theRowsStartAtTheFirstCardAndEveryControlIsReachable`).
- **Einschränkungen:** Aufnahmen erscheinen nicht in der globalen Suche. Die TV-App hat keine Suche in den
  Aufnahmen.
- **Offen:** nichts.

### DVR-010: Eigene Datei je Konto, Schreiber entkoppelt

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/writer.go`, `recording/store/account.go`, `recording/store/file.go`.
- **Schnittstellen:** keine.
- **Migrationen:** 00109.
- **Nachweise:** `TestWriterThreeAccountsOneChannel`, `TestRecordingThreeAccountsOneConnection`,
  `TestWriterHangingDisk`, `TestWriterStopsWithAHangingDisk`, `TestWriterBufferRunsOver`,
  `TestWriterPanicEndsOneRecording`.
- **Einschränkungen:** Nehmen mehrere Konten dieselbe Sendung auf, liegt sie mehrfach auf der Platte. Das ist so
  verlangt.
- **Offen:** Wie viele Aufnahmen zugleich eine Platte trägt, ist nicht gemessen (O-9, keine Obergrenze).

### DVR-011: Vor- und Nachlauf, Programmänderungen

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/planner.go`, `recording/follow.go`.
- **Schnittstellen:** `programmeLost` als Hinweis «Sendung nicht mehr in den Programmdaten».
- **Migrationen:** 00110, 00111.
- **Nachweise:** `TestPlannerBeginsAtTheWindowAndEndsAtItsEnd`, `TestFollowMovesAPlannedRecording`,
  `TestFollowOnlyExtendsWhatRuns`, `TestFollowFindsOnlyForSure`, `TestFollowAcrossTheTimeChange`,
  `TestWriterFollowsTheExtendedEnd`, `TestWriterOverlappingWindowsOneChannel`,
  `TestWriterOverlappingWindowsTwoChannels`.
- **Einschränkungen:** Slouchcat folgt nur den Programmdaten. Überzieht eine Sendung, ohne dass sie dort nachgeführt
  wird, bleibt es bei fünf Minuten Nachlauf.
- **Offen:** nichts.

### DVR-012: Störung, Neustart, Zustände

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/planner.go`, `recording/writer.go`, `live/tap.go`.
- **Schnittstellen:** sieben Zustände, Gründe zum Warten und zum Ende, fehlende Sekunden, Zahl der Nähte.
- **Migrationen:** 00111.
- **Nachweise:** `TestEndState`, `TestPlannerEndStates`, `TestPlannerRestore`,
  `TestPlannerDoubleStartBeginsOnce`, `TestWriterDisturbance`, `TestWriterResumeAfterRestart`,
  `TestRecordingResumeChecksTheIndex`, `TestTapHoldsOnWhenItsSourceStaysAway`,
  `TestRecordingAcrossASourceChange`, `TestPlannerWaitsUntilTheChannelsAreLoaded`; Handy `RecordingsScreenTest`
  (`theStatesShowInPlace`); TV `RecordingFallbackCardTest` (`everyWordOfAStateStandsWholeInGerman`).
- **Einschränkungen:** Nach einem Absturz fehlt, was nach dem letzten Einstiegspunkt geschrieben war. Bis zu
  10 fehlende Sekunden gelten als «Abgeschlossen» (O-10).
- **Offen:** nichts.

### DVR-013: Laufende Aufnahme abspielen und spulen

- **Stand:** vollständig umgesetzt; **nicht geprüft** ist die Wiedergabe an einem Gerät oder Emulator.
- **Komponenten:** `recording/playback.go`, `transcode/recording*.go`; Web `RecordingPlayerPage.tsx`; Handy und TV
  `RecordingPlayer.kt`; Kern `LiveRecordingPlayback.kt`.
- **Schnittstellen:** `startLiveRecordingPlayback`, `reportLiveRecordingProgress`, `endLiveRecordingPlayback`,
  `getLiveRecordingPlaylist`, `getLiveRecordingInit`, `getLiveRecordingSegment`.
- **Migrationen:** 00115.
- **Nachweise:** `TestPlaybackGrowingRecording`, `TestPlaybackPlaylistAndSegments`, `TestPlaybackChangesNothing`,
  `TestPlaybackEndsWithTheData`, `TestConversionGrows`, `TestRecordingGrowing`, `TestRecordingSeam`,
  `TestRecordingAACHeadNamesTheSound`, `TestDecideRecordingSoundWithinTheLimit`; e2e
  `tv-recording-play.spec.ts` (Bedienung des Players); Handy `RecordingPlayerTest` (`aRunningRecordingGrows`,
  `aRunningRecordingSaysHowFarItIsRecorded`); TV `RecordingPlayerTest` (`okOnARunningTilePlaysItGrowing`); Kern
  `LiveRecordingPlaybackTest` (`aRunningRecordingGrowsWithItsPlaylist`).
- **Einschränkungen:** Auf dev lehnte Chromium eine Aufnahme mit kopiertem AAC-Ton ab. Seit `1e3353f21` wird der
  Ton in der Wandlung immer kodiert. Springt die Zeit des Senders ohne Naht, spielt das eine Segment zur falschen
  Zeit.
- **Offen:** Media3 mit wachsender Playlist auf Handy und Android TV; Wandlung über Grafikchip (VAAPI, QSV,
  NVENC). Die Android-Nachweise sind ausschliesslich Robolectric.

### DVR-014: Sofortaufnahme

- **Stand:** vollständig umgesetzt, eingeschränkt durch O-4.
- **Komponenten:** `recording/recordings.go`; Knopf in Senderliste, Player und Programmführer.
- **Schnittstellen:** `createLiveRecording` mit `instant` und, ohne Programmdaten, `minutes`.
- **Migrationen:** 00111.
- **Nachweise:** `TestCreateInstant`, `TestCreateInstantOfAProgramme`, `TestCreateInstantOfAProgrammeEdges`,
  `TestCreateInstantWithThePlanner`, `TestWriterInstantFromTheFirstEntryPoint`, `TestWriterStopByProfile`; Web
  `RecordDialog.test.tsx`, `LiveTvChannelRecording.test.tsx`; e2e `tv-recordings-area.spec.ts`; Handy
  `LiveTvRecordingsFeatureTest` (`theButtonOrdersAnInstantRecordingAndTheListReadsItsMarksAgain`); TV
  `LiveTvPictureRecordingsTest` (`theRecordKeyInThePictureRecordsTheProgrammeNow`).
- **Einschränkungen:** Was vor dem Knopfdruck lief, fehlt. Rückwirkend nimmt Slouchcat nicht auf. Ein Profil mit
  Altersgrenze sieht seine Sofortaufnahme ohne bekannte Freigabe nicht (O-4).
- **Offen:** Die Aufnahmetaste einer echten Fernbedienung ist nicht geprüft.

### DVR-015: Aufnahmeordner und sichere Pfade

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/store/check.go`, `marker.go`, `account.go`; `RecordingsTab.tsx`;
  `deploy/compose.recordings.yaml`.
- **Schnittstellen:** `getLiveRecordingSettings`, `updateLiveRecordingSettings`.
- **Migrationen:** 00109.
- **Nachweise:** `TestInspectNeverWrites`, `TestInspectBelowRoot`, `TestInspectNotLibrary`,
  `TestInspectNotReserved`, `TestCreateMarkerOnlyInAnEmptyFolder`, `TestOpenAccountRefusesSymlinks`,
  `TestUpdateSettingsChangesTheFolder`, `TestRecordingFolderLockedWhileARecordingRuns`; e2e
  `admin-tv-recordings.spec.ts`; Handy `LiveTvRecordingsFeatureTest`
  (`withoutAFolderNothingOfTheRecordingsShows`); TV `RecordingsPageTest`
  (`withoutAFolderOrTheRightThereIsNoEntry`).
- **Einschränkungen:** Ein Wechsel des Ordners verknüpft nur neu; die Dateien verschiebt der Betreiber selbst (O-2).
  Ein eingehängter Unterordner des Speichers von produktiv verdeckt die Marke; das fängt der Server nicht ab.
- **Offen:** nichts.

### DVR-016: Unbegrenzt aufbewahren

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/delete.go`, `recording/maintain.go`, `recording/store/remove.go`.
- **Schnittstellen:** `deleteLiveRecording`; 409 `recording_active` für eine laufende Aufnahme.
- **Migrationen:** 00113.
- **Nachweise:** `TestNoAutomaticDeletion`, `TestSweeperRemovesExactlyTheTwoFilesAndTheFolder`,
  `TestDeleteRecordingKeepsAForeignFile`, `TestSweepAfterACrashBetweenFilesAndRow`,
  `TestAccountDeletionPutsItsFilesOnTheList`; Handy `RecordingsScreenTest`
  (`aFinishedRecordingIsDeletedAfterTheQuestion`); TV `RecordingPagesTest`
  (`deletingOnTheDetailsAsksAndBackOnTheListTheNeighbourHasTheFocus`).
- **Einschränkungen:** Mit einem Konto werden seine Aufnahmen gelöscht (O-5). Eine ganze Serie auf einmal lässt sich
  nicht löschen (E-M6).
- **Offen:** nichts.

### DVR-017: Voller Umfang auf Web, Handy und TV

- **Stand:** vollständig umgesetzt; **nicht geprüft** an einem Gerät oder Emulator.
- **Schnittstellen:** alle Operationen aus 13.1 mit `x-clients: [app, tv]`.
- **Migrationen:** keine eigene.
- **Nachweise:** je Funktion ein benannter Test. Die Web-Spalte nennt die Datei, Handy und TV die Testklasse.

| Funktion | Web | Handy | TV |
|---|---|---|---|
| Sofortaufnahme | `tv-recordings-area.spec.ts` | `LiveTvRecordingsFeatureTest` | `LiveTvPictureRecordingsTest` |
| Einzelaufnahme programmieren | `tv-guide-recordings.spec.ts` | `LiveTvRecordingsFeatureTest` | `LiveTvGuideRecordingsTest` |
| Serienaufnahme programmieren | `GuideRecordings.test.tsx` | `LiveTvRecordingsFeatureTest` | `LiveTvGuideRecordingsTest` |
| Planung ansehen | `tv-recordings-content.spec.ts` | `RecordingsScreenTest` | `RecordingsPageTest` |
| Laufende Aufnahmen ansehen | `RecordingsPageContent.test.tsx` | `RecordingsScreenTest` | `RecordingsPageTest` |
| Fertige Aufnahmen ansehen | `tv-recordings.spec.ts` | `RecordingsScreenTest` | `RecordingsPageTest` |
| Abspielen | `tv-recording-play.spec.ts` | `RecordingPlayerTest` | `RecordingPlayerTest` |
| Laufende zeitversetzt abspielen | `tv-recording-play.spec.ts` | `RecordingPlayerTest` | `RecordingPlayerTest` |
| Löschen | `tv-recording-detail.spec.ts` | `RecordingsScreenTest` | `RecordingPagesTest` |
| Geplante abbrechen | `tv-recordings-content.spec.ts` | `LiveTvGuideRecordingsTest` | `LiveTvGuideRecordingsTest` |
| Serienregeln verwalten | `tv-recordings-content.spec.ts` | `RecordingsScreenTest` | `RecordingPagesTest` |
| Metadaten korrigieren | `MatchRecordingDialog.test.tsx` | `RecordingScreenTest` | `RecordingMatchPageTest` |
| Kontingent einsehen | `RecordingsPageContent.test.tsx` | `RecordingBlocksTest` | `RecordingsPageTest` |

- **Einschränkungen:** Die TV-App zeigt Reihen statt Reiter (E-M15) und hat keine Suche in den Aufnahmen.
  Kontingente ändern und die Statistik gibt es nur in der Verwaltung der Web-App.
- **Offen:** Wiedergabe, TalkBack und die Menütaste an einem echten Gerät.

### DVR-018: Fernsehrecht

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/recordings.go`, `recording/planner.go`.
- **Schnittstellen:** 404 für alle Operationen ohne Fernsehrecht.
- **Migrationen:** 00111.
- **Nachweise:** `TestRecordingsWithoutTheRight`, `TestRecordingViewers`,
  `TestPlannerResumeChecksTheRightAndTheChannel`, `TestPlannerCheckOrder`; TV `RecordingsPageTest`
  (`withoutTvThereIsNoEntryAndNoQuestion`).
- **Einschränkungen:** Verliert ein Konto das Recht, enden laufende Aufnahmen, und geplante beginnen nicht; die
  Dateien bleiben (O-6).
- **Offen:** nichts.

### DVR-019: Statistik

- **Stand:** vollständig umgesetzt.
- **Komponenten:** `recording/stats.go`, `RecordingsStats.tsx`.
- **Schnittstellen:** `getStats`, Abschnitt `recordings`.
- **Migrationen:** 00113, 00115, 00116.
- **Nachweise:** `TestStatsEveryValue`, `TestStatsDeletedRecording`, `TestStatsDeletedAccount`,
  `TestStatsRecordingsRunning`, `TestStatsRecordingsSection`, `TestPlaybackPlayedTime`,
  `TestHistoryHasNoTitleAndNoProfile`, `TestRecordingWritesNoWatchTime`; Web `RecordingsStats.test.tsx`; e2e
  `admin-stats-recordings.spec.ts`.
- **Einschränkungen:** Der erste und der letzte Tag der Tagesreihe sind angebrochen. Wird ein Profil gelöscht, sinkt
  die Wiedergabezeit.
- **Offen:** nichts.

### Testbetrieb und Sicherheit (Auftrag, Abschnitt 8)

- **Stand:** vollständig umgesetzt.
- **Komponenten:** Herkunftsmarke an Aufnahmen und Regeln, Marke im Ordner, Klasse `marked` in
  `server/internal/sandboxguard/sites.txt`, Riegel in `refresh.sh` und `dev-deploy.sh`.
- **Nachweise:** `TestSandboxRecordingForeignNeverBegins`, `TestSandboxRecordingForeignNeverResumes`,
  `TestSandboxRecordingForeignRuleNeverPlans`, `TestSandboxRecordingProductionFolderIsReadonly`,
  `TestSandboxRecordingWriterKeepsOutOfProduction`, `TestSandboxRecordingSweeperKeepsOutOfProduction`,
  `TestSandboxRecordingRuleRestsAfter48Hours`, `TestRecordingsHomeOnly`, `TestProbeRecordingArgsNoPathNoAddress`,
  `TestRecordingRunLogsNoPath`, `TestWriterLogsNoPath`.
- **Einschränkungen:** Die Herkunftsmarke unterscheidet produktiv und Testbetrieb, nicht einzelne Installationen.

## 4. Entscheide, die Marco nicht einzeln bestätigt hat

O-1 (das Mockup) ist erledigt. O-2 bis O-14 sind am 19. Dezember 2026 auf sein Wort «folge den Empfehlungen» nach
Empfehlung entschieden und so gebaut. Jede Frage steht mit ihrer Alternative im [Konzept](README.md), 21.2. Die mit den
spürbarsten Folgen im Alltag sind O-4 (Kinderprofile sehen ihre eigene Bestellung oft nicht), O-8 (gestörte Aufnahme
behält den Platz), O-9 (keine Obergrenze gleichzeitiger Aufnahmen) und O-10 (10 Sekunden Toleranz).

Dazu hat der Bau selbst Festlegungen getroffen, die über das Konzept hinausgehen. Die wichtigsten:

- Ein Zuschauer verdrängt eine laufende Aufnahme nie.
- Der Ring des Fernsehens behält bei sehr niedriger Datenrate mindestens zwei Blöcke. Das gilt auch fürs Schauen.
- Unvollständige automatische Treffer werden bis zu sieben Tage lang neu versucht.
- Der Browser bekommt Bilder mit Zeilensprung entflochten, die Apps bekommen sie wie beim Fernsehen.
- Aufnahmen, die gerade gelöscht werden, halten einen Wechsel des Aufnahmeordners nicht auf.

## 5. Nicht durchgeführte Prüfungen und offene Annahmen

**Nicht durchgeführt:**

- **Wiedergabe an einem Gerät oder Emulator.** Es gibt keinen Emulator-Test für Aufnahmen. Dazu gehören Media3 mit
  einer wachsenden Playlist, TalkBack, die Menütaste und die Aufnahmetaste.
- **Wandlung über einen Grafikchip** mit den Argumenten der Aufnahmen (VAAPI, QSV, NVENC).
- **Läufe gegen echte Anbieter** und Aufnahmen über viele Stunden, als Teil einer Prüfung.
- **Messungen.** Der Auftrag schliesst sie aus. Zur Last mehrerer Aufnahmen und zu Startzeiten auf langsamem
  Speicher gibt es darum keine Aussage.
- **Aufnahme einer HLS-Quelle in fMP4** auf Dienstebene. Das Umpacken selbst ist in `live/source` geprüft.

**Annahmen, die bleiben** (Konzept, 19.3): Abstand der Einstiegspunkte höchstens 10 Sekunden; Bildzeit und
Programmuhr eines Senders weichen weniger als 2 Sekunden voneinander ab; dazu die Annahmen 14 bis 19.

## 6. Offene Punkte

**Vor dem Release:**

1. Erledigt am 22. Dezember 2026: Die 574 Texte der Web-App und 8 des Servers sind in die zwanzig Sprachen ausser
   `de`, `de-DE` und `en` übersetzt und zweitgelesen. `task i18n:check` bleibt das Gate vor dem Tag.
2. Abnahme des Kandidaten auf test. Tag und Freigabe-Lauf brauchen Marcos ausdrückliches Wort.
3. Wiedergabe je einmal auf einem Handy und auf Android TV ausprobieren, auch an einer laufenden Aufnahme.

**Fragen an Marco, ohne Eile:**

1. Soll es eine Grenze je Profil geben für offene Aufträge, die das Profil selbst nicht sieht? Heute gilt nur die
   Grenze von 500 je Konto.
2. Soll die Zeit begrenzt sein, die eine Sofortaufnahme auf ihren ersten Einstiegspunkt warten darf, ohne dass sie
   als Lücke zählt?
3. Sollen Sender ohne Bild (nur Ton) schaubar und aufnehmbar werden? Das geht über Konzept 31 hinaus.
4. Sollen die Meldungen «Aufnahme fehlgeschlagen» und «Aufnahme unvollständig» für neue Konten vorgewählt sein?
5. Sollen Aufnahmen neben TMDB auch TVDB und fanart.tv fragen?
