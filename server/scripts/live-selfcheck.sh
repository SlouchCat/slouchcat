#!/usr/bin/env bash
# Self-check of the live TV test suite (concept 28, AK-L-309; docs/planning/28-live-tv/
# 17-test-und-abnahme.md section 3), in `task server:check:fast`:
#
#   1. every one of the twelve test kinds has at least one named test (or the stage that brings
#      it): the table below names a file and a test function each, and the function must exist;
#   2. no live test skips or stands in: no t.Skip, .skip, .only, test.fixme or TODO in the Go tests
#      below internal/live, in the live tests of internal/api and in the web e2e specs of live TV;
#   3. every test stream of testdata/live/generate.sh stands in testdata/live/expected.txt;
#   4. stage H (home network, UDP, RTP, multicast; plan of stage H, section 3): every acceptance
#      criterion with a CI part names its test, and the test exists. A row "grep:TEXT" instead of
#      a function checks a task: the file must contain TEXT.
#   5. stage 1b (channel management: groups, bulk changes, duplicates, merge and split, own logos,
#      the refresh on a schedule and the held list; plan of stage 1b, section 3): the same for its
#      acceptance criteria, and the test fake of the contract (livegroupsfake_test.go) is gone.
#   6. stage 2 (programme guide: EPG sources, XMLTV, epg.db, mapping, guide, reminders, EPG in the
#      home network; plan of stage 2, section 3): the same for its acceptance criteria and the
#      cross tests of P10, and the test fake of the contract (liveepgfake_test.go) is gone.
#   7. stage 3 (reception: strategies, schedules, deferral, preloading, fallback sources,
#      monitoring, checks of resting channels, reports; plan of stage 3, section 3): the same for
#      its acceptance criteria and the cross tests and the end to end test of P8, and the test fake
#      of the contract (livereceptionfake_test.go) is gone.
#   8. stage 4 (personal timeshift: session buffers, the location «Timeshift», seek, the right
#      «Timeshift»; plan of stage 4, section 3): the same for its acceptance criteria, the cross
#      tests, the end to end test of P9 and its e2e spec against the real server, and the test
#      fake of the contract (livetimeshiftfake_test.go) is gone.
#   9. stage 5 (private recordings: the location «Aufnahmen», the writers, the planner, quota and
#      access, the hold «Aufnahme», the playback of a recording, the right «Aufnahmen» and the replaced
#      PIN, the messages, the administration, the EPG reconcile; plan of stage 5, section 5): the same
#      for its acceptance criteria, the cross tests, the wiring test of main, the end to end test of
#      P12 and its e2e spec against the real server, and the test fake of the contract
#      (liverecordingfake_test.go) is gone.
#  10. stage 6 (series and recurring recordings: the rules, their access, expand, keep the last N,
#      skip, the memory, the EPG reconcile and the care of the channels; plan of stage 6, section 5):
#      the same for its acceptance criteria, the cross tests, the wiring test of main and the end to
#      end tests of P7 (simulator and e2e spec against the real server), and the test fake of the
#      contract (liverulefake_test.go) is gone.
#
# It reads files only. Not checked here (named in the pull request): that the live tests pass
# without internet (they reach only the simulator on loopback, the guarded dialer refuses the
# rest) and the count of keyboard tests per page LS-nn and LA-nn and of XScreenTest per app page.
#
# Usage: scripts/live-selfcheck.sh [REPOSITORY_ROOT]   (default: the repository of this script)
set -euo pipefail

root=${1:-"$(cd "$(dirname "$0")/../.." && pwd)"}
failures=0
fail() {
  echo "live-selfcheck: $*" >&2
  failures=$((failures + 1))
}

# 1. Test kind | file below the repository | test function (or "stage N: reason" for a kind
#    whose first test comes with a later stage, per the build plan of stage 1a, section 5a).
kinds=(
  "Unit|server/internal/live/decide_test.go|TestDecisionMatrix"
  "Integration|server/internal/live/session_livetest_test.go|TestSessionDirectPathByteEqual"
  "End-to-End|server/internal/api/contract_live_sim_livetest_test.go|TestLiveSessionFlowSim"
  "API-Contract|server/internal/api/contract_live_test.go|TestLiveContractOperations"
  "Last|server/internal/live/session_livetest_test.go|TestSessionTwentyViewersOneStream"
  "Sicherheit|server/internal/api/live_cross_test.go|TestLiveAnswersCarryNoSecret"
  "Langzeit|server/internal/live/stream_livetest_test.go|TestManyStartsNoLeak"
  "Neustart|server/internal/live/stream_livetest_test.go|TestShutdown"
  "Ausfall|server/internal/live/livetest/fault_test.go|TestFaultCutAndDrop"
  "Performance-Benchmark|server/internal/live/preload_livetest_test.go|TestPreloadTiming"
  "Client-Kompatibilität|server/internal/live/decide_test.go|TestDecisionWithoutContainment"
  "Regression|server/internal/store/frozen_livetv_test.go|frozenLiveTVCoversTheStage"
)
covered=0
for row in "${kinds[@]}"; do
  IFS='|' read -r kind file fn <<<"$row"
  if [ "$file" = "-" ]; then
    case $fn in
      "stage "[2-6]:*) covered=$((covered + 1)) ;;
      *) fail "$kind: no test and no later stage named" ;;
    esac
    continue
  fi
  if [ ! -f "$root/$file" ]; then
    fail "$kind: $file is missing"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$kind: $file has no func $fn"
  else
    covered=$((covered + 1))
  fi
done
[ "$covered" -eq 12 ] || fail "$covered of 12 test kinds covered"

# 2. Nothing skipped, nothing left for later.
mapfile -t tests < <(cd "$root" && {
  find server/internal/live -name '*_test.go'
  find server/internal/netguard -name '*_test.go'
  find server/internal/api -name '*live*_test.go'
  find web/e2e -name '*live*.spec.ts' 2>/dev/null
} | sort)
for f in "${tests[@]}"; do
  if hits=$(grep -nE '\bt\.Skip(f|Now)?\(|\b(test|it|describe)\.(skip|only|fixme)\b|\bTODO\b|\bFIXME\b' "$root/$f"); then
    while IFS= read -r h; do fail "$f:$h"; done <<<"$hits"
  fi
done
[ "${#tests[@]}" -gt 10 ] || fail "only ${#tests[@]} live test files found"

# 3. Every generated test stream is described.
expected=$root/testdata/live/expected.txt
while IFS= read -r name; do
  grep -q "^$name\.ts|" "$expected" || fail "testdata/live/generate.sh makes $name.ts, expected.txt does not list it"
done < <(grep -oE '\bq-[a-z0-9-]+\b' "$root/testdata/live/generate.sh" | sort -u)

# 4. Stage H: AK-L | file below the repository | test function or grep:TEXT. The parts without
#    CI (AK-L-044, -240, the CT parts of -043 and -281, the recording part of -340) stand under
#    «Not covered» in docs/dev/CURRENT_STATUS.md.
stage_h=(
  "AK-L-043|server/internal/live/ingest/udp_livetest_test.go|TestUDPUnicastLoopback"
  "AK-L-043|server/internal/live/ingest/udp_livetest_test.go|TestMulticastLoopback"
  "AK-L-045|server/internal/api/live_nettargets_cross_test.go|TestLiveNetTargetsOnlyAdministrator"
  "AK-L-045|server/internal/api/live_nettargets_cross_sim_livetest_test.go|TestLiveNetTargetEndToEndSim"
  "AK-L-230|server/internal/live/ingest/nettargets_livetest_test.go|TestFixedTargetReachesOnlyItself"
  "AK-L-230|server/internal/netguard/guard_test.go|TestLiveUsesOnlyTheGuard"
  "AK-L-231|server/internal/live/ingest/nettargets_livetest_test.go|TestFixedTargetTransportPerSource"
  "AK-L-231|server/internal/live/catalog/fetch_livetest_test.go|TestFetchPerSourceAndRevision"
  "AK-L-235|server/internal/live/catalog/nettargets_test.go|TestImportLocalSummary"
  "AK-L-239|server/internal/live/ingest/udp_test.go|TestUDPReceiverNeverWrites"
  "AK-L-239|server/internal/live/ingest/udp_test.go|TestUDPSenderAllowed"
  "AK-L-239|server/internal/api/live_nettargets_cross_test.go|TestLiveNetTargetsOnlyAdministrator"
  "AK-L-254|server/internal/live/ingest/fuzz_rtp_test.go|FuzzRTP"
  "AK-L-270|server/internal/live/catalog/nettargets_test.go|TestSaveNetTargets"
  "AK-L-281|deploy/Taskfile.yml|grep:compose.live-hostnet.yaml"
  "AK-L-281|deploy/Taskfile.yml|grep:compose.live-macvlan.yaml"
  "AK-L-286|server/internal/api/contract_compat_test.go|TestXClientsCompatibility"
  "AK-L-340|server/internal/live/stream_udp_livetest_test.go|TestUDPSourceRevoked"
  "AK-L-340|server/internal/api/contract_live_heimnetz_sim_livetest_test.go|TestLiveHomeNetworkUDPSim"
  "AK-L-352|server/internal/netguard/targets_test.go|TestConfirmable"
  "AK-L-352|server/internal/live/catalog/nettargets_test.go|TestSaveNetTargets"
  "Regression H|server/internal/store/frozen_livetv_heimnetz_test.go|frozenLiveTVHeimnetzCoversTheStage"
)
for row in "${stage_h[@]}"; do
  IFS='|' read -r ak file fn <<<"$row"
  if [ ! -f "$root/$file" ]; then
    fail "$ak: $file is missing"
  elif [[ $fn == grep:* ]]; then
    grep -qF -- "${fn#grep:}" "$root/$file" || fail "$ak: $file does not name ${fn#grep:}"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$ak: $file has no func $fn"
  fi
done

# 5. Stage 1b: AK-L | file below the repository | test function. The parts without CI (the CT
#    times of AK-L-058 and -052, «Planung folgt» of AK-L-057 with stage 5, the device parts of
#    AK-L-296 and -297) stand under «Not covered» in docs/dev/CURRENT_STATUS.md.
stage_1b=(
  "AK-L-046|server/internal/live/catalog/schedule_test.go|TestScheduledRefresh"
  "AK-L-046|server/internal/live/catalog/schedule_test.go|TestNextRefresh"
  "AK-L-046|server/internal/live/catalog/import_test.go|TestRefreshIsOneJob"
  "AK-L-046|server/internal/live/catalog/schedule_test.go|TestHeldListChangesNothing"
  "AK-L-046|server/internal/live/catalog/schedule_livetest_test.go|TestSimulatorShrunkListHeld"
  "AK-L-046|server/internal/api/live_groups_cross_sim_livetest_test.go|TestLiveHeldListEndToEndSim"
  "AK-L-048|server/internal/live/catalog/merge_test.go|TestDuplicateSuggestions"
  "AK-L-048|server/internal/live/catalog/merge_test.go|TestMergeChannels"
  "AK-L-053|server/internal/live/catalog/groups_test.go|TestGroupsOfTheList"
  "AK-L-053|server/internal/live/catalog/groups_test.go|TestGroupAdministration"
  "AK-L-055|server/internal/live/catalog/bulk_test.go|TestBulkAssignNumbers"
  "AK-L-055|server/internal/live/catalog/logo_upload_test.go|TestUploadLogo"
  "AK-L-055|server/internal/live/catalog/logo_upload_test.go|FuzzDecodeUploadedLogo"
  "AK-L-057|server/internal/live/catalog/merge_test.go|TestMergeChannels"
  "AK-L-057|server/internal/live/catalog/merge_test.go|TestSplitStream"
  "AK-L-057|server/internal/live/stream_merge_livetest_test.go|TestReceiverEndedOnMerge"
  "AK-L-057|server/internal/live/stream_merge_livetest_test.go|TestReceiverEndedOnSplit"
  "AK-L-057|server/internal/api/live_groups_cross_sim_livetest_test.go|TestLiveMergeEndToEndSim"
  "AK-L-058|server/internal/live/catalog/bulk_test.go|TestBulkFiveHundred"
  "AK-L-058|server/internal/live/viewer_test.go|TestBulkFiveHundredInTheViewerFilters"
  "AK-L-245|server/internal/api/live_groups_cross_test.go|TestLiveManageThroughTheCatalogue"
  "AK-L-266|server/internal/api/live_groups_cross_test.go|TestLiveViewerGroupFilterHidesHiddenGroups"
  "AK-L-266|server/internal/api/live_groups_cross_test.go|TestLiveManageUnknownIDs404"
  "AK-L-279|server/internal/store/migration00092_test.go|TestMigration00092LiveChannelManagement"
  "AK-L-286|server/internal/api/contract_compat_test.go|TestXClientsCompatibility"
  "Regression 1b|server/internal/store/frozen_livetv_gruppen_test.go|frozenLiveTVGruppenCoversTheStage"
)
for row in "${stage_1b[@]}"; do
  IFS='|' read -r ak file fn <<<"$row"
  if [ ! -f "$root/$file" ]; then
    fail "$ak: $file is missing"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$ak: $file has no func $fn"
  fi
done
[ ! -e "$root/server/internal/api/livegroupsfake_test.go" ] ||
  fail "stage 1b: the test fake livegroupsfake_test.go still stands in for the catalogue (plan of stage 1b, R-7)"

# 6. Stage 2: AK-L | file below the repository | test function. The parts without CI (the numbers
#    of AK-L-118, -304, the CT part of -023 and -367, the run time of -114 to a device, the
#    recording, timeshift and series parts of stages 4 to 6, the device parts of -296 and -297)
#    stand under «Not covered» in docs/dev/CURRENT_STATUS.md.
stage_2=(
  "AK-L-019|server/internal/live/viewer_test.go|TestViewerNoAgeFilter"
  "AK-L-023|server/internal/live/epg/import_run_test.go|TestImpReadersSeeOldOrNew"
  "AK-L-104|server/internal/live/epg/xmltv/unpack_test.go|TestFormatsGiveSameProgrammes"
  "AK-L-104|server/internal/live/epg/import_livetest_test.go|TestImpSimPackings"
  "AK-L-105|server/internal/live/epg/mapping_test.go|TestMapAutoByID"
  "AK-L-106|server/internal/live/epg/mapping_test.go|TestMapManual"
  "AK-L-106|server/internal/live/epg/mapping_livetest_test.go|TestMapSim"
  "AK-L-106|server/internal/live/catalog/epgmap_test.go|TestMapMergeTakeEPG"
  "AK-L-107|server/internal/live/epg/xmltv/times_test.go|TestTimesTable"
  "AK-L-108|server/internal/live/epg/xmltv/times_test.go|TestClockChangeDays"
  "AK-L-109|server/internal/live/epg/xmltv/rules_test.go|TestDataQualityRules"
  "AK-L-110|server/internal/live/epg/guide_programme_test.go|TestGuideProgrammeDetails"
  "AK-L-110|server/internal/live/epg/guide_test.go|TestGuideNowNextOnTheChannelList"
  "AK-L-111|server/internal/live/epg/guide_test.go|TestGuideDayProgrammeAcrossClockChanges"
  "AK-L-112|server/internal/live/epg/import_run_test.go|TestImpPreviewAndLookback"
  "AK-L-113|server/internal/live/epg/guide_test.go|TestGuideUnreadableKeepsTheChannels"
  "AK-L-113|server/internal/live/epg/import_run_test.go|TestImpStaleAfterOutage"
  "AK-L-114|server/internal/live/reminder/service_test.go|TestRemFiresAtItsMoment"
  "AK-L-114|server/internal/live/reminder/service_test.go|TestRemSilentWithoutChannelOrRight"
  "AK-L-116|server/internal/live/epg/import_run_test.go|TestImpSchedule"
  "AK-L-116|server/internal/live/epg/import_run_test.go|TestImpRestartIdempotent"
  "AK-L-117|server/internal/live/reminder/identity_test.go|TestIdentityMatch"
  "AK-L-118|server/internal/store/epg_test.go|TestOpenEPGWrongVersion"
  "AK-L-118|server/internal/store/epg_test.go|TestEPGSeparateFromMainDatabase"
  "AK-L-119|server/internal/live/epg/guide_images_test.go|TestGuideImagesNeverLocal"
  "AK-L-179|server/internal/live/epg/guide_test.go|TestGuideStaleAndNoAgeFilter"
  "AK-L-224|server/internal/live/epg/import_run_test.go|TestImpJobTypes"
  "AK-L-224|server/internal/api/live_cross_test.go|TestLiveJobTypes"
  "AK-L-254|server/internal/live/epg/xmltv/fuzz_test.go|FuzzXMLTV"
  "AK-L-257|server/internal/live/epg/xmltv/hostile_test.go|TestEntitiesAreNeverExpanded"
  "AK-L-258|server/internal/live/epg/xmltv/unpack_test.go|TestGzipBombStopsAtTheRatio"
  "AK-L-259|server/internal/live/epg/guide_programme_test.go|TestGuideSearch"
  "AK-L-266|server/internal/api/live_epg_cross_test.go|TestLiveEPG404Matrix"
  "AK-L-266|server/internal/api/live_epg_cross_test.go|TestLiveEPGHiddenChannelNeverLeaks"
  "AK-L-266|server/internal/live/reminder/service_test.go|TestRemPrivateToTheProfile"
  "AK-L-279|server/internal/store/migration00093_test.go|TestMigration00093KeepsNotificationsAndDeliveries"
  "AK-L-279|server/internal/store/migration00094_test.go|TestMigration00094LiveEPG"
  "AK-L-286|server/internal/api/contract_compat_test.go|TestXClientsCompatibility"
  "AK-L-290|server/internal/notify/texts_test.go|TestServerTexts"
  "AK-L-347|server/internal/live/epg/xmltv/rules_test.go|TestProgrammesPerChannelAndDay"
  "AK-L-350|server/internal/notify/live_test.go|TestLiveReminderMessages"
  "AK-L-367|server/internal/live/catalog/epgdialer_livetest_test.go|TestEPGSourceInHomeNetwork"
  "AK-L-367|server/internal/live/catalog/epgdialer_test.go|TestEPGTargets"
  "Ende zu Ende 2|server/internal/api/live_epg_sim_livetest_test.go|TestLiveEPGSimEndToEnd"
  "Querschnitt 2|server/internal/api/live_epg_cross_test.go|TestLiveEPGAnswersCarryNoAddress"
  "Querschnitt 2|server/internal/api/live_epg_cross_test.go|TestLiveEPGOverview"
  "Querschnitt 2|server/internal/api/live_epg_cross_test.go|TestLiveEPGNotifyTitles"
  "RD-08|server/internal/admin/backup_live_test.go|TestBackupWithoutSecretsEPGSource"
  "Regel 13|server/internal/notify/sandbox_test.go|TestSandboxDeliveriesSkipped"
  "Regel 13|server/internal/sandboxguard/sites_test.go|TestSandboxCoversEveryOutwardSite"
  "Regression 2|server/internal/store/frozen_livetv_programm_test.go|frozenLiveTVProgrammCoversTheStage"
)
for row in "${stage_2[@]}"; do
  IFS='|' read -r ak file fn <<<"$row"
  if [ ! -f "$root/$file" ]; then
    fail "$ak: $file is missing"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$ak: $file has no func $fn"
  fi
done
[ ! -e "$root/server/internal/api/liveepgfake_test.go" ] ||
  fail "stage 2: the test fake liveepgfake_test.go still stands in for the programme guide (plan of stage 2, R-10)"

# 7. Stage 3: AK-L | file below the repository | test function. The parts without CI (the CT parts
#    of AK-L-005, -008 (c), -066, -087, -171, -201, -280; the benchmark AK-L-082 to -085 and the long
#    runs -103, -301, -302 on a CT, -305, -306, -307; the device parts of -086, -102, -296, -297; every
#    recording part, stage 5; the still picture, stage E) stand under «Not covered» in
#    docs/dev/CURRENT_STATUS.md. The web and app parts (LA-09, LS-07, Dpad and XScreenTest) are in
#    their own suites. A row says that a test exists, not that it proves the whole criterion; this
#    list can only name whole criteria. Two criteria are proven in part only:
#    - AK-L-092: every number but one is proven for two days and over restarts, with the factory
#      value of 24 hours (Marco, 30 November 2026). Not «jede höchstens 10 s», which contradicts
#      streaming 9.5 and architecture 5.3, and not channels with a recording (stage 5).
#    - AK-L-361: not the counter «Vorladen mangels Platz unterlassen». It does not exist, and the
#      concept names no place that shows it.
stage_3=(
  "AK-L-005|server/internal/live/reception_livetest_test.go|TestReceptionPermanentSim"
  "AK-L-006|server/internal/live/reception_test.go|TestReceptionAutomatic"
  "AK-L-006|server/internal/live/preload_livetest_test.go|TestPreloadEnds"
  "AK-L-007|server/internal/live/reception_test.go|TestReceptionSchedule"
  "AK-L-007|server/internal/live/reception_test.go|TestReceptionScheduleWindows"
  "AK-L-007|server/internal/api/live_reception_sim_livetest_test.go|TestLiveReceptionScheduledWindowSim"
  "AK-L-008|server/internal/live/preload_livetest_test.go|TestPreloadNeighboursAfterDwell"
  "AK-L-008|server/internal/live/preload_livetest_test.go|TestPreloadFastZapping"
  "AK-L-008|server/internal/api/live_reception_sim_livetest_test.go|TestLiveReceptionPreloadSim"
  "AK-L-024|server/internal/live/fallback_livetest_test.go|TestFallbackBreak"
  "AK-L-024|server/internal/live/fallback_livetest_test.go|TestFallbackRejected"
  "AK-L-024|server/internal/live/fallback_livetest_test.go|TestFallbackFrozen"
  "AK-L-024|server/internal/live/fallback_livetest_test.go|TestFallbackReturn"
  "AK-L-024|server/internal/api/live_reception_sim_livetest_test.go|TestLiveReceptionFallbackSim"
  "AK-L-061|server/internal/live/reception_test.go|TestReceptionStrategies"
  "AK-L-062|server/internal/live/reception_test.go|TestReceptionAutomatic"
  "AK-L-062|server/internal/api/live_reception_sim_livetest_test.go|TestLiveReceptionAutomaticFavouriteSim"
  "AK-L-065|server/internal/live/reception_test.go|TestReceptionStaggeredStart"
  "AK-L-065|server/internal/api/live_reception_sim_livetest_test.go|TestLiveReceptionPermanentAtBootSim"
  "AK-L-066|server/internal/live/reception_test.go|TestReceptionRankOrder"
  "AK-L-086|server/internal/live/preload_test.go|TestPreloadServerTiming"
  "AK-L-086|server/internal/live/preload_livetest_test.go|TestPreloadTiming"
  "AK-L-087|server/internal/live/monitor_livetest_test.go|TestMonitorPermanentInMemory"
  "AK-L-089|server/internal/live/preload_test.go|TestPreloadNeighbours"
  "AK-L-089|server/internal/live/preload_livetest_test.go|TestPreloadSwitchPerSource"
  "AK-L-092|server/internal/live/checks_livetest_test.go|TestCheckRestingChannels"
  "AK-L-092|server/internal/live/checks_day_test.go|TestCheckWholeDay"
  "AK-L-094|server/internal/live/monitor_livetest_test.go|TestMonitorStall"
  "AK-L-094|server/internal/live/monitor_livetest_test.go|TestMonitorStillPicture"
  "AK-L-095|server/internal/live/monitor_livetest_test.go|TestMonitorNoAudio"
  "AK-L-096|server/internal/live/monitor_livetest_test.go|TestMonitorLowBitrate"
  "AK-L-096|server/internal/live/monitor_livetest_test.go|TestMonitorCCErrors"
  "AK-L-096|server/internal/live/monitor_livetest_test.go|TestMonitorParams"
  "AK-L-099|server/internal/live/monitor_livetest_test.go|TestMonitorOutage"
  "AK-L-099|server/internal/notify/live_test.go|TestLiveAlerts"
  "AK-L-100|server/internal/live/fallback_test.go|TestFallbackQuarantineSteps"
  "AK-L-100|server/internal/live/preload_livetest_test.go|TestPreloadNoticeSourceSwitched"
  "AK-L-101|server/internal/live/preload_livetest_test.go|TestPreloadPatternA"
  "AK-L-102|server/internal/live/fallback_livetest_test.go|TestFallbackBreak"
  "AK-L-171|server/internal/live/monitor_livetest_test.go|TestMonitorPermanentInMemory"
  "AK-L-201|server/internal/live/overview_test.go|TestOverviewReception"
  "AK-L-209|server/internal/live/catalog/schedules_test.go|TestReceptionScheduleCRUD"
  "AK-L-209|server/internal/live/catalog/schedules_test.go|TestReceptionScheduleDelete"
  "AK-L-209|server/internal/live/catalog/schedules_test.go|TestReceptionBulkStrategy"
  "AK-L-209|server/internal/live/catalog/schedules_test.go|TestReceptionPreloadSwitch"
  "AK-L-212|server/internal/live/overview_test.go|TestOverviewReception"
  "AK-L-213|server/internal/live/events_test.go|TestDiagnosticsReception"
  "AK-L-245|server/internal/api/live_reception_cross_test.go|TestLiveReceptionThroughTheAPI"
  "AK-L-266|server/internal/api/live_reception_cross_test.go|TestLiveReceptionViewerFields404"
  "AK-L-279|server/internal/store/migration00096_test.go|TestMigration00096LiveReception"
  "AK-L-280|server/internal/live/reception_test.go|TestReceptionStaggeredStart"
  "AK-L-286|server/internal/api/contract_compat_test.go|TestXClientsCompatibility"
  "AK-L-286|server/internal/api/contract_live_reception_test.go|TestLiveReceptionContractShape"
  "AK-L-302|server/internal/live/preload_livetest_test.go|TestPreloadManySwitches"
  "AK-L-314|server/internal/live/reception_test.go|TestReceptionDeferAndResume"
  "AK-L-314|server/internal/api/live_reception_sim_livetest_test.go|TestLiveReceptionDeferralSim"
  "AK-L-315|server/internal/live/reception_test.go|TestReceptionStrategies"
  "AK-L-316|server/internal/live/preload_livetest_test.go|TestPreloadGivesWay"
  "AK-L-334|server/internal/live/reception_test.go|TestReceptionDurableNeverYieldsToPrecaution"
  "AK-L-335|server/internal/live/preload_livetest_test.go|TestPreloadPatternA"
  "AK-L-335|server/internal/live/reception_places_test.go|TestPlacesLateRelease"
  "AK-L-335|server/internal/live/reception_places_test.go|TestPlacesForeignUse"
  "AK-L-336|server/internal/live/preload_livetest_test.go|TestPreloadPatternB"
  "AK-L-336|server/internal/live/service_test.go|TestRestingEscalation"
  "AK-L-337|server/internal/live/reception_test.go|TestReceptionResumeRetry"
  "AK-L-358|server/internal/live/preload_livetest_test.go|TestPreloadSwitchPerSource"
  "AK-L-358|server/internal/live/reception_switch_test.go|TestSwitchOffMovesPrecaution"
  "AK-L-359|server/internal/live/reception_test.go|TestReceptionDeferAndResume"
  "AK-L-359|server/internal/live/reception_livetest_test.go|TestReceptionSingleStreamYields"
  "AK-L-360|server/internal/live/reception_test.go|TestReceptionViewerNeverFreed"
  "AK-L-361|server/internal/live/reception_test.go|TestReceptionDurableNeverYieldsToPrecaution"
  "Ende zu Ende 3|server/internal/api/live_reception_sim_livetest_test.go|TestLiveReceptionAdminSwitchSim"
  "Querschnitt 3|server/internal/api/live_reception_cross_test.go|TestLiveReceptionOnlyAdministrator"
  "Querschnitt 3|server/internal/api/contract_live_reception_test.go|TestLiveReceptionSchedules"
  "Regel 13|server/internal/notify/sandbox_test.go|TestSandboxDeliveriesSkipped"
  "Regel 13|server/internal/sandboxguard/sites_test.go|TestSandboxCoversEveryOutwardSite"
  "Regression 3|server/internal/store/frozen_livetv_empfang_test.go|frozenLiveTVEmpfangCoversTheStage"
)
for row in "${stage_3[@]}"; do
  IFS='|' read -r ak file fn <<<"$row"
  if [ ! -f "$root/$file" ]; then
    fail "$ak: $file is missing"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$ak: $file has no func $fn"
  fi
done
[ ! -e "$root/server/internal/api/livereceptionfake_test.go" ] ||
  fail "stage 3: the test fake livereceptionfake_test.go still stands in for the reception (plan of stage 3, R-8)"

# 8. Stage 4: AK-L | file below the repository | test function or grep:TEXT. The parts without CI
#    (AK-L-127, -129, -151; the timeshift part of -300; the CT parts of -293 and -307; the device
#    parts of -126, -192, -296, -297; the number of -121, M-2) stand under «Not covered» in
#    docs/dev/CURRENT_STATUS.md, the recording parts of -150, -156, -216, -261 to -263 come with
#    stage 5. The web and app parts (LS-07, LS-21, LA-15, LA-16, LA-22, Dpad, XScreenTest) are in
#    their own suites. As for stage 3, a row says that a test exists, not that it proves the whole
#    criterion; partly proven, as the status names them:
#    - AK-L-025 and AK-L-152: after a lowered cap the buffers stay above it until they roll on
#      (up to about 2.3 pieces), and the reserve holds against others filling the volume only up to
#      one tick of writing.
#    - AK-L-128: buffers end only in Marco's case (30 November 2026, «Puffer beenden»); between
#      «5 minutes fit» and «the next piece fits» they wait (question to Marco).
stage_4=(
  "AK-L-009|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftSeparateBuffers"
  "AK-L-009|server/internal/live/session_timeshift_livetest_test.go|TestTimeshiftSessionBuffersApart"
  "AK-L-010|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftCloseDeletes"
  "AK-L-010|server/internal/live/session_timeshift_livetest_test.go|TestTimeshiftSessionBufferPerTune"
  "AK-L-010|server/internal/live/session_timeshift_livetest_test.go|TestTimeshiftSessionEndsDeleteTheBuffer"
  "AK-L-011|server/internal/live/timeshift_play_http_livetest_test.go|TestTimeshiftPlayForeignBuffers"
  "AK-L-011|server/internal/live/timeshift_play_http_livetest_test.go|TestTimeshiftPlaySameTimeForUnknownAndForeign"
  "AK-L-011|server/internal/live/timeshift_seek_livetest_test.go|TestTimeshiftPlaySeekRefused"
  "AK-L-025|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftReserve"
  "AK-L-029|server/internal/auth/live_timeshift_rights_test.go|TestLiveTimeshiftCapAndRevocation"
  "AK-L-029|server/internal/live/session_timeshift_livetest_test.go|TestTimeshiftSessionRevokeTimeshiftOnly"
  "AK-L-120|server/internal/live/session_timeshift_livetest_test.go|TestTimeshiftSessionPause"
  "AK-L-121|server/internal/live/timeshift_seek_livetest_test.go|TestTimeshiftPlaySeekDirect"
  "AK-L-121|server/internal/live/timeshift_seek_livetest_test.go|TestTimeshiftPlaySeekTranscode"
  "AK-L-122|server/internal/live/timeshift_play_livetest_test.go|TestTimeshiftPlayListFromTheBuffer"
  "AK-L-123|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftRunUpPieceZero"
  "AK-L-123|server/internal/live/timeshift_play_livetest_test.go|TestTimeshiftPlayListFromTheBuffer"
  "AK-L-124|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftWindow"
  "AK-L-125|server/internal/live/session_timeshift_livetest_test.go|TestTimeshiftSessionLongSegmentsOriginal"
  "AK-L-126|server/internal/live/timeshift_seek_livetest_test.go|TestTimeshiftPlayOutputKeepsTheLimit"
  "AK-L-128|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftCap"
  "AK-L-128|server/internal/live/timeshift/rules_test.go|TestTimeshiftEndsTheLarger"
  "AK-L-128|server/internal/live/timeshift/round4_test.go|TestTimeshiftSpikeEndsNothing"
  "AK-L-150|server/internal/live/storage/storage_test.go|TestStorageFirstStart"
  "AK-L-150|server/internal/live/storage/storage_test.go|TestStorageMove"
  "AK-L-152|server/internal/live/storage/storage_test.go|TestStorageReserve"
  "AK-L-152|server/internal/live/storage/reserve_test.go|TestStorageSetReserve"
  "AK-L-152|server/internal/live/timeshift/round4_test.go|TestTimeshiftGuardReserve"
  "AK-L-154|server/internal/live/catalog/config_timeshift_test.go|TestConfigTimeshift"
  "AK-L-154|server/internal/live/overview_timeshift_test.go|TestTimeshiftAdminSettings"
  "AK-L-155|server/internal/live/storage/storage_test.go|TestStorageNoticeOncePerEvent"
  "AK-L-155|server/internal/notify/live_storage_test.go|TestLiveStorageProblem"
  "AK-L-156|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftSweep"
  "AK-L-157|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftLocationFails"
  "AK-L-158|server/internal/live/storage/storage_test.go|TestStorageMissing"
  "AK-L-160|server/internal/auth/live_timeshift_rights_test.go|TestLiveTimeshiftTruthTable"
  "AK-L-160|server/internal/store/migration00098_test.go|TestMigration00098LiveTimeshift"
  "AK-L-172|server/internal/api/contract_live_timeshift_test.go|TestLiveTimeshiftContractShape"
  "AK-L-172|server/internal/live/timeshift_play_http_livetest_test.go|TestTimeshiftPlayForeignBuffers"
  "AK-L-201|server/internal/live/overview_timeshift_test.go|TestTimeshiftAdminOverview"
  "AK-L-215|server/internal/live/catalog/config_timeshift_test.go|TestConfigTimeshift"
  "AK-L-216|server/internal/live/storage/storage_test.go|TestStorageCandidates"
  "AK-L-216|server/internal/live/storage/storage_test.go|TestStorageValidate"
  "AK-L-224|server/internal/notify/live_storage_test.go|TestLiveStorageProblem"
  "AK-L-260|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftReserve"
  "AK-L-261|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftOwner"
  "AK-L-262|server/internal/live/storage/storage_test.go|TestStorageMissing"
  "AK-L-263|server/internal/live/timeshift_play_http_livetest_test.go|TestTimeshiftPlayForeignBuffers"
  "AK-L-279|server/internal/store/migration00098_test.go|TestMigration00098LiveTimeshift"
  "AK-L-286|server/internal/api/contract_compat_test.go|TestXClientsCompatibility"
  "AK-L-286|server/internal/api/contract_live_timeshift_test.go|TestLiveTimeshiftContractShape"
  "AK-L-293|server/internal/live/timeshift/timeshift_test.go|TestTimeshiftCap"
  "AK-L-307|server/internal/api/live_timeshift_sim_livetest_test.go|TestLiveTimeshiftSim"
  "AK-L-307|web/e2e/live-timeshift-server.spec.ts|grep:the location full to the reserve"
  "Ende zu Ende 4|server/internal/api/live_timeshift_sim_livetest_test.go|TestLiveTimeshiftSim"
  "Ende zu Ende 4|web/e2e/live-timeshift-server.spec.ts|grep:startFreshServer"
  "Querschnitt 4|server/internal/api/live_timeshift_cross_test.go|TestLiveTimeshiftAdminOnly"
  "Querschnitt 4|server/internal/api/live_timeshift_cross_test.go|TestLiveTimeshiftSeekMatrix"
  "Querschnitt 4|server/internal/api/live_timeshift_cross_test.go|TestLiveTimeshiftSegmentStorageUnavailable"
  "Querschnitt 4|server/internal/api/live_timeshift_sim_livetest_test.go|TestLiveTimeshiftSeekWithoutBufferSim"
  "Verdrahtung 4|server/cmd/slouchcat/live_timeshift_wire_test.go|TestNewLiveTVWiresTheTimeshift"
  "AK-L-155|server/internal/notify/live_storage_test.go|TestLiveStorageFullSaysBuffersEnd"
  "AK-L-158|server/internal/live/storage/storage_test.go|TestStorageCheckMediaFolderLater"
  "Querschnitt 4|server/internal/api/contract_live_timeshift_test.go|TestLiveTimeshiftStorageSandbox"
  "Regel 13|server/internal/live/storage/storage_test.go|TestSandboxTimeshiftLocationStaysInCache"
  "Regel 13|server/internal/live/storage/cleanup_test.go|TestSandboxTimeshiftCleanupStaysInCache"
  "Regel 13|server/internal/sandboxguard/sites_test.go|TestSandboxCoversEveryOutwardSite"
  "Regression 4|server/internal/store/frozen_livetv_timeshift_test.go|frozenLiveTVTimeshiftCoversTheStage"
)
for row in "${stage_4[@]}"; do
  IFS='|' read -r ak file fn <<<"$row"
  if [ ! -f "$root/$file" ]; then
    fail "$ak: $file is missing"
  elif [[ $fn == grep:* ]]; then
    grep -qF -- "${fn#grep:}" "$root/$file" || fail "$ak: $file does not name ${fn#grep:}"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$ak: $file has no func $fn"
  fi
done
[ ! -e "$root/server/internal/api/livetimeshiftfake_test.go" ] ||
  fail "stage 4: the test fake livetimeshiftfake_test.go still stands in for the timeshift (plan of stage 4, R-8)"

# 9. Stage 5: AK-L | file below the repository | test function or grep:TEXT. The parts without CI
#    (CT, device, measurement) are named in the pull request and in docs/dev/CURRENT_STATUS.md.
stage_5=(
  "AK-L-279|server/internal/store/migration00099_test.go|TestMigration00099LiveRecordings"
  "AK-L-160|server/internal/store/migration00099_test.go|TestMigration00099LiveRecordings"
  "AK-L-160|server/internal/auth/live_record_rights_test.go|TestLiveRecordTruthTable"
  "AK-L-286|server/internal/api/contract_compat_test.go|TestXClientsCompatibility"
  "AK-L-286|server/internal/api/contract_live_recordings_test.go|TestLiveRecordingContractShape"
  "AK-L-173|server/internal/api/contract_live_recordings_test.go|TestLiveRecordingContractShape"
  "AK-L-330|server/internal/api/contract_live_recordings_test.go|TestLiveRecordingFlow"
  "AK-L-330|server/internal/live/dvr/service_test.go|TestDvrPlanSingleIdempotent"
  "AK-L-032|server/internal/live/storage/recordings_test.go|TestStorageRecordingsMissing"
  "AK-L-150|server/internal/live/storage/recordings_test.go|TestStorageRecordingsSetUp"
  "AK-L-156|server/internal/live/storage/recordings_test.go|TestStorageRecordingsOrphans"
  "AK-L-262|server/internal/live/storage/recordings_test.go|TestStorageRecordingsMissing"
  "AK-L-159|server/internal/live/storage/recordings_test.go|TestStorageRecordingsMoveReadOnly"
  "AK-L-216|server/internal/live/storage/recordings_test.go|TestStorageRecordingsMoveReadOnly"
  "AK-L-216|server/internal/live/dvr/admin_test.go|TestDvrAdminAccountUsage"
  "AK-L-277|server/internal/live/storage/recordings_test.go|TestStorageRecordingsOrphans"
  "AK-L-148|server/internal/library/liveroots_test.go|TestLibraryRefusesLiveRecordingRoots"
  "AK-L-148|server/cmd/slouchcat/live_recordings_wire_test.go|TestNewLiveTVWiresTheRecordings"
  "AK-L-014|server/internal/live/dvr/writer_test.go|TestDvrWriterOriginalBytes"
  "AK-L-015|server/internal/live/dvr/writer_sim_livetest_test.go|TestDvrWriterSimulatorAllTracks"
  "AK-L-027|server/internal/live/dvr/writer_gaps_test.go|TestDvrWriterOutageGap"
  "AK-L-027|server/internal/live/dvr/writer_gaps_test.go|TestDvrWriterStorageFullGap"
  "AK-L-027|server/internal/live/dvr/recover_test.go|TestDvrWriterShutdownAndRecover"
  "AK-L-142|server/internal/live/dvr/writer_gaps_test.go|TestDvrWriterOutageGap"
  "AK-L-144|server/internal/live/dvr/recover_test.go|TestDvrWriterShutdownAndRecover"
  "AK-L-182|server/internal/live/dvr/recover_test.go|TestDvrWriterRecoverOpenPart"
  "AK-L-370|server/internal/live/dvr/writer_test.go|TestDvrWriterOutOfStreamTracks"
  "AK-L-370|server/internal/live/recording_holds_test.go|TestRecordingStreamOutOfStreamTracks"
  "AK-L-012|server/internal/live/dvr/planner_test.go|TestDvrPlanRunsWithoutUser"
  "AK-L-016|server/internal/live/dvr/access_test.go|TestDvrPlanAccessMatrix"
  "AK-L-017|server/internal/live/dvr/quota_test.go|TestDvrPlanQuota"
  "AK-L-130|server/internal/live/dvr/service_test.go|TestDvrPlanInstant"
  "AK-L-131|server/internal/live/dvr/service_test.go|TestDvrPlanSingleIdempotent"
  "AK-L-132|server/internal/live/dvr/service_test.go|TestDvrPlanManual"
  "AK-L-135|server/internal/live/dvr/planner_test.go|TestDvrPlanChangeRunningActsOnFuture"
  "AK-L-137|server/internal/live/dvr/service_test.go|TestDvrPlanConflicts"
  "AK-L-141|server/internal/live/dvr/service_test.go|TestDvrPlanPurge"
  "AK-L-143|server/internal/live/dvr/service_test.go|TestDvrPlanRetention"
  "AK-L-145|server/internal/live/dvr/planner_test.go|TestDvrPlanRestart"
  "AK-L-146|server/internal/live/dvr/service_rights_test.go|TestDvrPlanDeleteProfile"
  "AK-L-163|server/internal/live/dvr/access_test.go|TestDvrPlanAccessMatrix"
  "AK-L-164|server/internal/live/dvr/access_test.go|TestDvrPlanAccessMatrix"
  "AK-L-199|server/internal/live/dvr/access_test.go|TestDvrPlanPrimaryWithoutLiveTV"
  "AK-L-278|server/internal/live/dvr/planner_test.go|TestDvrPlanClockJump"
  "AK-L-288|server/internal/live/dvr/jobs_test.go|TestDvrPlanJobsPauseKeepsRecording"
  "AK-L-288|server/internal/api/live_cross_test.go|TestLiveJobTypes"
  "AK-L-322|server/internal/live/dvr/service_rights_test.go|TestDvrPlanDeleteProfile"
  "AK-L-322|server/internal/live/dvr/quota_test.go|TestDvrPlanQuotaRace"
  "AK-L-356|server/internal/live/dvr/service_test.go|TestDvrPlanInstant"
  "AK-L-362|server/internal/live/dvr/quota_test.go|TestDvrPlanMaxConcurrent"
  "AK-L-364|server/internal/live/dvr/access_test.go|TestDvrPlanAccessMatrix"
  "AK-L-368|server/internal/live/dvr/access_test.go|TestDvrPlanOwnWithoutRight"
  "AK-L-029|server/internal/live/dvr/service_rights_test.go|TestDvrPlanRightRevoked"
  "AK-L-029|server/internal/auth/live_record_rights_test.go|TestLiveRecordChangedHook"
  "AK-L-013|server/internal/live/recording_holds_test.go|TestRecordingStreamConsumer"
  "AK-L-081|server/internal/live/recording_holds_test.go|TestRecordingStreamReader"
  "AK-L-136|server/internal/live/recording_holds_test.go|TestRecordingStreamNeverFreesConsumers"
  "AK-L-147|server/internal/live/recording_holds_test.go|TestRecordingStreamChannelDisabled"
  "AK-L-065|server/internal/live/recording_holds_test.go|TestRecordingStreamStartFirst"
  "AK-L-024|server/internal/live/recording_holds_test.go|TestRecordingStreamFreesDurable"
  "AK-L-360|server/internal/live/recording_holds_test.go|TestRecordingStreamHighestNumber"
  "AK-L-313|server/internal/live/recording_holds_test.go|TestRecordingStreamBreakAndEndNow"
  "AK-L-315|server/internal/live/recording_holds_test.go|TestRecordingStreamWaitsAndReturns"
  "AK-L-274|server/internal/live/recording_holds_test.go|TestRecordingStreamShutdown"
  "AK-L-140|server/internal/live/recording_play_livetest_test.go|TestRecordingPlayFinishedVOD"
  "AK-L-140|server/internal/live/recording_play_livetest_test.go|TestRecordingPlayRunningGrows"
  "AK-L-263|server/internal/live/recording_play_livetest_test.go|TestRecordingPlayAccess"
  "AK-L-266|server/internal/live/recording_play_livetest_test.go|TestRecordingPlayAccess"
  "AK-L-195|server/internal/live/recording_play_livetest_test.go|TestRecordingPlayStartAndProgress"
  "SM-36|server/internal/live/recording_play_livetest_test.go|TestRecordingPlayEnds"
  "AK-L-357|server/internal/auth/live_record_rights_test.go|TestProfilePinReplaced"
  "AK-L-366|server/internal/auth/live_record_rights_test.go|TestProfilePinReplaced"
  "AK-L-366|server/internal/notify/live_recordings_test.go|TestProfilePinChangedInTheBell"
  "AK-L-223|server/internal/auth/live_record_rights_test.go|TestLiveRecordAccountQuota"
  "AK-L-328|server/internal/notify/live_recordings_test.go|TestLiveRecordingMessages"
  "AK-L-350|server/internal/notify/live_recordings_test.go|TestLiveRecordingMessages"
  "AK-L-365|server/internal/notify/live_recordings_test.go|TestLiveRecordingBellOnly"
  "AK-L-153|server/internal/live/dvr/admin_test.go|TestDvrAdminAccountUsage"
  "AK-L-165|server/internal/live/overview_recordings_test.go|TestRecordingAdminStreams"
  "AK-L-222|server/internal/live/overview_recordings_test.go|TestRecordingAdminStreams"
  "AK-L-226|server/internal/live/dvr/admin_test.go|TestDvrAdminUpdateImpactWindow"
  "AK-L-275|server/internal/live/dvr/admin_test.go|TestDvrAdminUpdateImpactWindow"
  "AK-L-201|server/internal/live/overview_recordings_test.go|TestOverviewRecordings"
  "AK-L-214|server/internal/live/catalog/config_recordings_test.go|TestConfigRecordings"
  "AK-L-115|server/internal/live/dvr/reconcile_test.go|TestReconcileRecordingNeverGuesses"
  "AK-L-138|server/internal/live/dvr/reconcile_test.go|TestReconcileRecordingRunningTable"
  "AK-L-022|server/internal/live/catalog/merge_recordings_test.go|TestMergeRecordingsImportKeepsAppointments"
  "AK-L-323|server/internal/live/catalog/merge_recordings_test.go|TestMergeRecordingsImportRenumbered"
  "AK-L-281|server/internal/config/compose_live_test.go|TestComposeLiveRecordings"
  "Ende zu Ende 5|server/internal/api/live_recordings_sim_livetest_test.go|TestLiveRecordingsSim"
  "Querschnitt 5|server/internal/api/live_recordings_cross_test.go|TestLiveRecordingsAdminOnly"
  "Querschnitt 5|server/internal/api/live_recordings_cross_test.go|TestLiveRecordingsAccessMatrix"
  "Querschnitt 5|server/internal/api/live_recordings_cross_test.go|TestLiveRecordingsAdministrationNamesNone"
  "Querschnitt 5|server/internal/api/live_recordings_cross_test.go|TestLiveRunningRecordings"
  "Querschnitt 5|server/internal/api/live_recordings_cross_test.go|TestLiveRecordingsOverviewMeter"
  "Querschnitt 5|server/internal/api/contract_live_recordings_test.go|TestLiveRecordingStorageSandbox"
  "Verdrahtung 5|server/cmd/slouchcat/live_recordings_wire_test.go|TestNewLiveTVWiresTheRecordings"
  "Verdrahtung 5|server/internal/live/recording_wire_test.go|TestRecordingWireSingleStream"
  "Verdrahtung 5|server/internal/live/catalog/running_recordings_test.go|TestRunningRecordings"
  "Regel 13|server/internal/live/storage/recordings_test.go|TestSandboxRecordingsLocationStaysInCache"
  "Regel 13|server/internal/live/storage/recordings_test.go|TestSandboxRecordingOrphansRefused"
  "Regel 13|server/internal/live/dvr/dvp_sandbox_test.go|TestSandboxRecordingPurgeOutsideCacheSkipped"
  "Regel 13|server/internal/live/dvr/dvp_sandbox_test.go|TestSandboxRecordingPurgeLookupRefused"
  "Regel 13|server/internal/live/dvr/sandbox_test.go|TestSandboxRecordingWriterOnlyBelowOpenedRoot"
  "Regel 13|server/internal/sandboxguard/sites_test.go|TestSandboxCoversEveryOutwardSite"
  "AK-L-148|web/e2e/live-recordings-server.spec.ts|grep:AK-L-148"
  "Ende zu Ende 5|web/e2e/live-recordings-server.spec.ts|grep:startFreshServer"
  "Regression 5|server/internal/store/frozen_livetv_aufnahmen_test.go|frozenLiveTVAufnahmenCoversTheStage"
)
for row in "${stage_5[@]}"; do
  IFS='|' read -r ak file fn <<<"$row"
  if [ ! -f "$root/$file" ]; then
    fail "$ak: $file is missing"
  elif [[ $fn == grep:* ]]; then
    grep -qF -- "${fn#grep:}" "$root/$file" || fail "$ak: $file does not name ${fn#grep:}"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$ak: $file has no func $fn"
  fi
done
[ ! -e "$root/server/internal/api/liverecordingfake_test.go" ] ||
  fail "stage 5: the test fake liverecordingfake_test.go still stands in for the recordings (plan of stage 5, R-9)"

# 10. Stage 6: AK-L | file below the repository | test function or grep:TEXT. The parts without CI
#     (CT, device, Marco's list 18 4.9 on dev) are named in the pull request and in
#     docs/dev/CURRENT_STATUS.md.
stage_6=(
  "AK-L-279|server/internal/store/migration00101_test.go|TestMigration00101LiveRecordingRules"
  "AK-L-279|server/internal/store/frozen_livetv_serien_test.go|frozenLiveTVSerienCoversTheStage"
  "AK-L-286|server/internal/api/contract_live_rules_test.go|TestLiveRuleContractShape"
  "AK-L-286|server/internal/api/contract_compat_test.go|TestXClientsCompatibility"
  "AK-L-178|server/internal/api/contract_live_rules_test.go|TestLiveRuleContractShape"
  "AK-L-178|server/internal/live/dvr/rules_test.go|TestDvrRuleCreateRefuses"
  "AK-L-183|server/internal/api/contract_live_rules_test.go|grep:AK-L-183"
  "AK-L-330|server/internal/store/migration00101_test.go|TestMigration00101LiveRecordingRules"
  "AK-L-330|server/internal/api/contract_live_rules_test.go|TestLiveRuleFlow"
  "AK-L-330|server/internal/live/dvr/rules_test.go|TestDvrRuleCreateSeriesOnce"
  "AK-L-330|server/internal/live/dvr/expand_test.go|TestDvrExpandSeriesEpisodes"
  "AK-L-364|server/internal/live/dvr/rules_test.go|TestDvrRuleAccess"
  "AK-L-364|server/internal/api/contract_live_rules_test.go|TestLiveRulePrimaryReadsOnly"
  "AK-L-364|server/internal/api/live_rules_cross_test.go|TestLiveRulesAccessMatrix"
  "AK-L-164|server/internal/live/dvr/rules_test.go|TestDvrRuleAccess"
  "AK-L-164|server/internal/api/live_rules_cross_test.go|TestLiveRulesAccessMatrix"
  "AK-L-164|server/internal/api/live_rules_cross_test.go|TestLiveRuleIDsAreNotGuessable"
  "AK-L-346|server/internal/api/live_rules_cross_test.go|TestLiveRulesCheckOrder"
  "AK-L-139|server/internal/live/dvr/rules_test.go|TestDvrRuleList"
  "AK-L-139|server/internal/live/dvr/rules_test.go|TestDvrRuleRecordings"
  "AK-L-133|server/internal/live/dvr/expand_test.go|TestDvrExpandSeriesEpisodes"
  "AK-L-133|server/internal/live/dvr/expand_test.go|TestDvrExpandEpisodesNotDetectable"
  "AK-L-134|server/internal/live/dvr/expand_test.go|TestDvrExpandRecurringClockChange"
  "AK-L-134|server/internal/live/dvr/expand_test.go|TestDvrExpandRuleZone"
  "AK-L-363|server/internal/live/dvr/expand_test.go|TestDvrExpandFilters"
  "AK-L-363|server/internal/live/epg/series_livetest_test.go|TestGuideSeriesSim"
  "AK-L-196|server/internal/live/dvr/expand_test.go|TestDvrExpandSkippedStaysOut"
  "AK-L-196|server/internal/live/dvr/retention_rules_test.go|TestDvrSkipRuleAppointment"
  "AK-L-196|server/internal/live/dvr/reconcile_rules_test.go|TestReconcileRuleSkippedStaysOut"
  "AK-L-115|server/internal/live/epg/series_test.go|TestGuideSeriesAirings"
  "AK-L-115|server/internal/live/dvr/reconcile_rules_test.go|TestReconcileRuleMissingGoesSilently"
  "AK-L-138|server/internal/live/dvr/reconcile_rules_test.go|TestReconcileRuleMovedTakesNewKey"
  "AK-L-138|server/internal/live/dvr/reconcile_rules_test.go|TestReconcileRuleKeyCollision"
  "AK-L-143|server/internal/live/dvr/retention_rules_test.go|TestDvrKeepLastDeletesOldest"
  "AK-L-143|server/internal/live/dvr/retention_rules_test.go|TestDvrKeepLastAfterRuleRecording"
  "AK-L-029|server/internal/live/dvr/retention_rules_test.go|TestDvrRuleRestsWithoutRight"
  "AK-L-029|server/cmd/slouchcat/live_rules_wire_test.go|TestNewLiveTVWiresTheRules"
  "AK-L-197|server/internal/live/dvr/retention_rules_test.go|TestDvrRuleDuplicateWarning"
  "AK-L-022|server/internal/live/catalog/merge_rules_test.go|TestMergeRulesImportKeepsRules"
  "AK-L-323|server/internal/live/catalog/merge_rules_test.go|TestMergeRulesWander"
  "AK-L-323|server/internal/live/catalog/merge_rules_test.go|TestMergeRulesKeepTheMoreGenerousN"
  "AK-L-288|server/internal/live/dvr/expand_test.go|TestDvrExpandJob"
  "AK-L-288|server/internal/api/live_cross_test.go|TestLiveJobTypes"
  "Grabstein 6|server/internal/live/catalog/merge_rules_test.go|TestMergeRulesTombstone"
  "Sender zurueck 6|server/internal/live/catalog/merge_rules_test.go|TestMergeRulesChannelReturned"
  "Serie aufnehmen 6|server/internal/live/epg/guide_series_programme_test.go|TestGuideProgrammeSeries"
  "Ende zu Ende 6|server/internal/api/live_rules_sim_livetest_test.go|TestLiveRulesSim"
  "Ende zu Ende 6|web/e2e/live-rules-server.spec.ts|grep:startFreshServer"
  "AK-L-364|web/e2e/live-rules-server.spec.ts|grep:AK-L-364"
  "AK-L-196|web/e2e/live-rules-server.spec.ts|grep:AK-L-196"
  "Verdrahtung 6|server/cmd/slouchcat/live_rules_wire_test.go|TestNewLiveTVWiresTheRules"
  "Verdrahtung 6|server/cmd/slouchcat/live_rules_wire_test.go|TestLiveChannelReturned"
  "Regel 13|server/internal/sandboxguard/sites_test.go|TestSandboxCoversEveryOutwardSite"
)
for row in "${stage_6[@]}"; do
  IFS='|' read -r ak file fn <<<"$row"
  if [ ! -f "$root/$file" ]; then
    fail "$ak: $file is missing"
  elif [[ $fn == grep:* ]]; then
    grep -qF -- "${fn#grep:}" "$root/$file" || fail "$ak: $file does not name ${fn#grep:}"
  elif ! grep -qE "^func $fn\(" "$root/$file"; then
    fail "$ak: $file has no func $fn"
  fi
done
[ ! -e "$root/server/internal/api/liverulefake_test.go" ] ||
  fail "stage 6: the test fake liverulefake_test.go still stands in for the rules (plan of stage 6, P7)"

if [ "$failures" -gt 0 ]; then
  echo "live-selfcheck: $failures finding(s)" >&2
  exit 1
fi
echo "live-selfcheck: 12 of 12 test kinds, ${#tests[@]} live test files without skips, every test stream described," \
  "${#stage_h[@]} tests of stage H, ${#stage_1b[@]} tests of stage 1b, ${#stage_2[@]} tests of stage 2," \
  "${#stage_3[@]} tests of stage 3, ${#stage_4[@]} tests of stage 4, ${#stage_5[@]} tests of stage 5," \
  "${#stage_6[@]} tests of stage 6"
