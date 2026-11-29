#!/usr/bin/env bash
# Self-check of the live TV test suite (concept 28, AK-L-309; docs/planning/28-live-tv/
# 17-test-und-abnahme.md section 3), in `task server:check:fast`:
#
#   1. every one of the twelve test kinds has at least one named test (or the stage that brings
#      it): the table below names a file and a test function each, and the function must exist;
#   2. no live test skips or stands in: no t.Skip, .skip, .only, test.fixme or TODO in the Go tests
#      below internal/live, in the live tests of internal/api and in the web e2e specs of live TV;
#   3. every test stream of testdata/live/generate.sh stands in testdata/live/expected.txt.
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
  "Performance-Benchmark|-|stage 3: the zapping benchmark comes with stage 3 (plan of stage 1a, 5a: AK-L-309 «Benchmark 3»)"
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

if [ "$failures" -gt 0 ]; then
  echo "live-selfcheck: $failures finding(s)" >&2
  exit 1
fi
echo "live-selfcheck: 12 of 12 test kinds, ${#tests[@]} live test files without skips, every test stream described"
