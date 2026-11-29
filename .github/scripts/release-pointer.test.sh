#!/usr/bin/env bash
# Self-test of release-pointer.sh (task ci:workflows): a fake `gh` on PATH answers `gh api
# --include` from fixtures (no fixture: 404) and records every call, so each case can say which
# writes happened. No network.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script=$here/release-pointer.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

mkdir -p "$work/bin"
cat >"$work/bin/gh" <<'EOF'
#!/usr/bin/env bash
# The fake gh: every call goes to FAKE_GH_CALLS. `api --include <endpoint>` prints the fixture of
# the endpoint with status 200, the text ERROR in a fixture as status 500, no fixture as 404.
# `release download <tag> ... --dir <d>` copies the fixture asset-<tag> (no fixture: fails); create
# and upload only record, edit too unless FAKE_GH_EDIT_FAIL is set.
set -euo pipefail
printf '%s\n' "$*" >>"$FAKE_GH_CALLS"
key() { printf '%s' "$1" | tr -c 'A-Za-z0-9' '_'; }
case "$1 ${2-}" in
  "api --include")
    file="$FAKE_GH_DIR/$(key "$3")"
    if [ ! -f "$file" ]; then printf 'HTTP/2.0 404 Not Found\n\n{"message":"Not Found"}'; exit 1; fi
    if [ "$(cat "$file")" = ERROR ]; then printf 'HTTP/2.0 502 Bad Gateway\n\n{}'; exit 1; fi
    printf 'HTTP/2.0 200 OK\nContent-Type: application/json\n\n'
    cat "$file"
    ;;
  "release download")
    tag=$3 dir=
    while [ $# -gt 0 ]; do [ "$1" = --dir ] && dir=$2; shift; done
    mkdir -p "$dir"
    cp "$FAKE_GH_DIR/asset-$(key "$tag")" "$dir/manifest.json"
    ;;
  "release edit") [ -z "${FAKE_GH_EDIT_FAIL:-}" ] || { echo "HTTP 422" >&2; exit 1; } ;;
  "release create" | "release upload") ;;
  *) echo "fake gh: unexpected call: $*" >&2; exit 2 ;;
esac
EOF
chmod +x "$work/bin/gh"
export PATH="$work/bin:$PATH"

fixture() { printf '%s\n' "$2" >"$FAKE_GH_DIR/$(printf '%s' "$1" | tr -c 'A-Za-z0-9' '_')"; }
release() { # release <tag> <prerelease> [title]
  local title=${3:-Slouchcat ${1#v}}
  fixture "repos/o/r/releases/tags/$1" "{\"tag_name\":\"$1\",\"name\":\"$title\",\"prerelease\":$2,\"assets\":[{\"name\":\"manifest.json\"}]}"
}
latest() { fixture "repos/o/r/releases/latest" "{\"tag_name\":\"$1\",\"prerelease\":false}"; }
pointer() { # pointer <version named> [prerelease]
  fixture "repos/o/r/releases/tags/candidate" "{\"tag_name\":\"candidate\",\"name\":\"Zeiger auf den Kandidaten, kein Release\",\"prerelease\":${2:-true},\"assets\":[{\"name\":\"manifest.json\"}]}"
  printf '{"version":"%s"}\n' "$1" >"$FAKE_GH_DIR/asset-candidate"
}
setup() { # setup <tag>: a fresh fixture set, and this run's manifest for the tag's version
  n=$((${n:-0} + 1))
  export FAKE_GH_DIR=$work/fx-$n FAKE_GH_CALLS=$work/calls-$n GITHUB_STEP_SUMMARY=$work/summary-$n GITHUB_OUTPUT=$work/output-$n
  mkdir -p "$FAKE_GH_DIR" "$work/run-$n"
  : >"$FAKE_GH_CALLS"
  : >"$GITHUB_STEP_SUMMARY"
  : >"$GITHUB_OUTPUT"
  unset FAKE_GH_EDIT_FAIL
  export TAG=$1 VERSION=${1#v} REPO=o/r DEFAULT_BRANCH=main MANIFEST=$work/run-$n/manifest.json
  printf '{"version":"%s"}\n' "$VERSION" >"$MANIFEST"
}
run() { # run <case> <command> <want status>
  local got=0
  bash "$script" "$2" >"$work/out-$n" 2>&1 || got=$?
  if [ "$got" = "$3" ]; then
    echo "ok   $1: exit $got"
  else
    echo "FAIL $1: exit $got, want $3"; sed 's/^/  /' "$work/out-$n"
    failures=$((failures + 1))
  fi
}
expect() { # expect <case> <file> <pattern> [present|absent]
  if grep -qE -- "$3" "$2"; then
    [ "${4:-present}" = present ] && { echo "ok   $1"; return; }
  else
    [ "${4:-present}" = absent ] && { echo "ok   $1"; return; }
  fi
  echo "FAIL $1: '$3' ${4:-present} expected in $(basename "$2")"; sed 's/^/  /' "$2"
  failures=$((failures + 1))
}
no_writes() { expect "$1: no write" "$FAKE_GH_CALLS" '^release (create|upload|edit)' absent; }

# E1. A re-run: the release exists, so nothing is built and the pointer is left alone.
setup v1.46.0
release v1.46.0 true
run "E1 release exists" exists 0
expect "E1 says existed" "$GITHUB_OUTPUT" '^existed=true$'
expect "E1 summary says nothing was done" "$GITHUB_STEP_SUMMARY" 'nichts gebaut und nichts veröffentlicht'
expect "E1 summary names the manual way and what it does not check" "$GITHUB_STEP_SUMMARY" 'gh release download v1.46.0 --repo o/r --pattern manifest.json --dir /tmp/zeiger-v1.46.0 && gh release upload candidate /tmp/zeiger-v1.46.0/manifest.json --repo o/r --clobber`. Der Handgriff prüft nicht'
no_writes E1

# E2. A first run: no release yet.
setup v1.46.0
run "E2 release missing" exists 0
expect "E2 says not existed" "$GITHUB_OUTPUT" '^existed=false$'

# E3. The API fails: the run stops before building.
setup v1.46.0
fixture "repos/o/r/releases/tags/v1.46.0" ERROR
run "E3 API error" exists 1
expect "E3 writes no answer" "$GITHUB_OUTPUT" existed absent

# U1. A tag with a suffix never touches the pointer.
setup v1.46.0-rc1
latest v1.45.0
pointer 1.45.0
run "U1 suffix" update 0
no_writes U1
expect "U1 summary" "$GITHUB_STEP_SUMMARY" 'Vorabversion v1.46.0-rc1'

# U2. A backport below latest is no candidate.
setup v1.44.2
latest v1.45.0
pointer 1.45.0
run "U2 below latest" update 0
no_writes U2
expect "U2 summary" "$GITHUB_STEP_SUMMARY" 'nicht höher als «latest» 1.45.0'

# U3. Equal to latest is not higher.
setup v1.45.0
latest v1.45.0
pointer 1.45.0
run "U3 equal to latest" update 0
no_writes U3

# U4. The first candidate: no pointer release yet, so the run creates it, as a pre-release that is
# never latest, with this run's manifest.
setup v1.46.0
latest v1.45.0
run "U4 pointer missing" update 0
expect "U4 creates the pointer as a pre-release, not latest" "$FAKE_GH_CALLS" '^release create candidate .*/manifest.json --repo o/r --title Zeiger auf den Kandidaten, kein Release --notes .* --prerelease --latest=false --target main$'
expect "U4 marks nothing" "$FAKE_GH_CALLS" '^release edit' absent
expect "U4 summary" "$GITHUB_STEP_SUMMARY" '^Kandidat 1.46.0 veröffentlicht, «latest» bleibt 1.45.0\.$'

# U5. The pointer names the released version (after a promote): replaced, nothing marked.
setup v1.46.0
latest v1.45.0
pointer 1.45.0
run "U5 pointer names latest" update 0
expect "U5 replaces the manifest" "$FAKE_GH_CALLS" '^release upload candidate .*/manifest.json --repo o/r --clobber$'
expect "U5 marks nothing" "$FAKE_GH_CALLS" '^release edit' absent
expect "U5 creates nothing" "$FAKE_GH_CALLS" '^release create' absent

# U6. A new candidate displaces one that was never released: replaced and marked.
setup v1.46.1
latest v1.45.0
pointer 1.46.0
release v1.46.0 true
run "U6 displaces a candidate" update 0
expect "U6 replaces the manifest" "$FAKE_GH_CALLS" '^release upload candidate .* --clobber$'
expect "U6 marks the displaced one" "$FAKE_GH_CALLS" '^release edit v1.46.0 --repo o/r --title Slouchcat 1.46.0 – nicht freigegeben, ersetzt durch 1.46.1$'
expect "U6 summary names it" "$GITHUB_STEP_SUMMARY" 'Der Kandidat 1.46.0 ist verdrängt'
expect "U6 uploads before it marks" <(grep -nE '^release (upload|edit)' "$FAKE_GH_CALLS" | head -1) 'release upload'

# U7. An urgent fix on the line of latest displaces the candidate of main (section 5.3).
setup v1.44.2
latest v1.44.1
pointer 1.45.0
release v1.45.0 true
run "U7 urgent fix" update 0
expect "U7 replaces the manifest" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U7 marks the candidate of main" "$FAKE_GH_CALLS" '^release edit v1.45.0 .*ersetzt durch 1.44.2$'

# U8. A displaced candidate marked already keeps its title.
setup v1.46.2
latest v1.45.0
pointer 1.46.1
release v1.46.1 true 'Slouchcat 1.46.1 – nicht freigegeben, ersetzt durch 1.46.2'
run "U8 marked already" update 0
expect "U8 replaces the manifest" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U8 does not mark twice" "$FAKE_GH_CALLS" '^release edit' absent

# U9. The previous version is no pre-release (released by hand): its title stays.
setup v1.46.1
latest v1.45.0
pointer 1.46.0
release v1.46.0 false
run "U9 previous released" update 0
expect "U9 replaces the manifest" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U9 marks nothing" "$FAKE_GH_CALLS" '^release edit' absent

# U10. The pointer names a version whose release is gone: replaced, nothing marked.
setup v1.46.1
latest v1.45.0
pointer 1.46.0
run "U10 previous release missing" update 0
expect "U10 replaces the manifest" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U10 warns" "$work/out-$n" 'there is no release v1.46.0'

# U11. The pointer release exists without a manifest (the gap of --clobber, R-3): replaced.
setup v1.46.0
latest v1.45.0
fixture "repos/o/r/releases/tags/candidate" '{"tag_name":"candidate","prerelease":true,"assets":[]}'
run "U11 pointer without manifest" update 0
expect "U11 uploads" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U11 reads no manifest" "$FAKE_GH_CALLS" '^release download' absent

# U12. No latest release at all (404): the version counts as higher, and the candidate the pointer
# named is no "latest", so it is marked when its release exists.
setup v1.46.0
pointer 1.45.0
release v1.45.0 true
run "U12 no latest" update 0
expect "U12 uploads" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U12 marks the pointer's version, which is not latest" "$FAKE_GH_CALLS" '^release edit v1.45.0 .*ersetzt durch 1.46.0$'
expect "U12 summary" "$GITHUB_STEP_SUMMARY" '«latest» bleibt \(noch keines\)'
setup v1.46.0
pointer 1.45.0
run "U12 no latest, the pointer's release gone" update 0
expect "U12 gone: uploads" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U12 gone: marks nothing" "$FAKE_GH_CALLS" '^release edit' absent

# U13. GitHub lists an app release as latest: stop, touch nothing.
setup v1.46.0
latest app-v1.0.4
pointer 1.45.0
run "U13 latest is no server release" update 1
no_writes U13

# U14. The latest release cannot be read: stop, touch nothing.
setup v1.46.0
fixture "repos/o/r/releases/latest" ERROR
pointer 1.45.0
run "U14 latest unreadable" update 1
no_writes U14

# U15. A pointer that is no pre-release could become latest: stop, touch nothing.
setup v1.46.0
latest v1.45.0
pointer 1.45.0 false
run "U15 pointer no pre-release" update 1
no_writes U15

# U16. The pointer release cannot be read: stop, touch nothing.
setup v1.46.0
latest v1.45.0
fixture "repos/o/r/releases/tags/candidate" ERROR
run "U16 pointer unreadable" update 1
no_writes U16

# U17. The manifest of this run carries another version: stop, touch nothing.
setup v1.46.0
latest v1.45.0
printf '{"version":"1.45.9"}\n' >"$MANIFEST"
run "U17 manifest of another version" update 1
no_writes U17

# U18. A leading zero is no plain version: treated like a suffix, the pointer stays.
setup v1.046.0
latest v1.45.0
run "U18 leading zero" update 0
no_writes U18

# E4. A re-run after a run that created the release and failed before the pointer step: it moves
# the pointer with the release's own manifest, builds nothing.
setup v1.46.0
latest v1.45.0
pointer 1.45.0
release v1.46.0 true
printf '{"version":"1.46.0","from":"release"}\n' >"$FAKE_GH_DIR/asset-v1_46_0"
MANIFEST='' run "E4 existing, pointer names a lower version" existing 0
expect "E4 downloads the release's manifest" "$FAKE_GH_CALLS" '^release download v1.46.0 --repo o/r --pattern manifest.json --dir '
expect "E4 uploads it to the pointer" "$FAKE_GH_CALLS" '^release upload candidate .*/existing/manifest.json --repo o/r --clobber$'
expect "E4 marks nothing (the pointer named latest)" "$FAKE_GH_CALLS" '^release edit' absent
expect "E4 summary" "$GITHUB_STEP_SUMMARY" '^Kandidat 1.46.0 bestand schon'

# E5. The same with no pointer release at all: created.
setup v1.46.0
latest v1.45.0
release v1.46.0 true
cp "$MANIFEST" "$FAKE_GH_DIR/asset-v1_46_0"
run "E5 existing, no pointer" existing 0
expect "E5 creates the pointer" "$FAKE_GH_CALLS" '^release create candidate .*/existing/manifest.json .*--prerelease --latest=false'

# E6. The pointer names this version already: uploaded again, nothing marked (no change in effect).
setup v1.46.0
latest v1.45.0
pointer 1.46.0
release v1.46.0 true
cp "$MANIFEST" "$FAKE_GH_DIR/asset-v1_46_0"
run "E6 existing, pointer names this version" existing 0
expect "E6 uploads again" "$FAKE_GH_CALLS" '^release upload candidate'
expect "E6 marks nothing" "$FAKE_GH_CALLS" '^release edit' absent

# E7. The pointer names a higher version: it stays, nothing is written.
setup v1.46.0
latest v1.45.0
pointer 1.46.1
release v1.46.0 true
cp "$MANIFEST" "$FAKE_GH_DIR/asset-v1_46_0"
run "E7 existing, pointer names a higher version" existing 0
no_writes E7
expect "E7 summary" "$GITHUB_STEP_SUMMARY" 'Zeiger bleibt bei 1.46.1'

# E8. A displaced candidate run again never becomes the pointer again.
setup v1.46.0
latest v1.44.1
pointer 1.44.2
release v1.46.0 true 'Slouchcat 1.46.0 – nicht freigegeben, ersetzt durch 1.44.2'
cp "$MANIFEST" "$FAKE_GH_DIR/asset-v1_46_0"
run "E8 existing, marked as displaced" existing 0
no_writes E8
expect "E8 downloads nothing" "$FAKE_GH_CALLS" '^release download' absent

# E9. The release's manifest cannot be downloaded: stop with the manual way, write nothing.
setup v1.46.0
latest v1.45.0
pointer 1.45.0
release v1.46.0 true
run "E9 existing, manifest not downloadable" existing 1
no_writes E9
expect "E9 says so" "$work/out-$n" 'could not download the manifest.json of v1.46.0'

# U20. A re-run of a cancelled lower tag on the candidate's line: the pointer stays.
setup v1.46.0
latest v1.45.0
pointer 1.46.1
run "U20 lower tag on the candidate's line" update 0
no_writes U20
expect "U20 summary" "$GITHUB_STEP_SUMMARY" 'Zeiger bleibt bei 1.46.1'

# U21. A lower version on the line of latest while the pointer is on the same line and higher.
setup v1.44.2
latest v1.44.1
pointer 1.44.3
run "U21 lower on the line of latest" update 0
no_writes U21
expect "U21 summary" "$GITHUB_STEP_SUMMARY" 'Zeiger bleibt bei 1.44.3'

# U22. The same version again (idempotent): uploaded again, nothing marked.
setup v1.46.0
latest v1.45.0
pointer 1.46.0
release v1.46.0 true
run "U22 equal to the pointer" update 0
expect "U22 uploads again" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U22 marks nothing" "$FAKE_GH_CALLS" '^release edit' absent

# U23. A version between latest and the pointer, not on the line of latest: the pointer stays.
setup v1.45.0
latest v1.44.1
pointer 1.46.0
run "U23 between latest and the pointer" update 0
no_writes U23

# U24. VERSION is not the version of TAG.
setup v1.46.0
latest v1.45.0
VERSION=1.46.1 run "U24 VERSION differs from TAG" update 1
no_writes U24

# U25. MANIFEST must be named manifest.json.
setup v1.46.0
latest v1.45.0
cp "$MANIFEST" "$work/run-$n/other.json"
MANIFEST=$work/run-$n/other.json run "U25 manifest of another name" update 1
no_writes U25

# U26. The pointer's manifest cannot be downloaded: stop, write nothing.
setup v1.46.0
latest v1.45.0
pointer 1.45.0
rm "$FAKE_GH_DIR/asset-candidate"
run "U26 pointer manifest not downloadable" update 1
no_writes U26

# U27. The pointer's manifest names no valid version: counts as naming nothing.
setup v1.46.0
latest v1.45.0
pointer 'not-a-version'
run "U27 pointer without a valid version" update 0
expect "U27 uploads" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U27 marks nothing" "$FAKE_GH_CALLS" '^release edit' absent
expect "U27 warns" "$work/out-$n" "named 'not-a-version', not a version"

# U28. The displaced release cannot be read after the pointer moved: a warning, the run stays green.
setup v1.46.1
latest v1.45.0
pointer 1.46.0
fixture "repos/o/r/releases/tags/v1.46.0" ERROR
run "U28 displaced release unreadable" update 0
expect "U28 uploads" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U28 warns" "$work/out-$n" '::warning::could not read the release v1.46.0'
expect "U28 summary says it is not marked" "$GITHUB_STEP_SUMMARY" '1.46.0 konnte nicht markiert werden'

# U29. Marking the displaced release fails: a warning, the run stays green.
setup v1.46.1
latest v1.45.0
pointer 1.46.0
release v1.46.0 true
export FAKE_GH_EDIT_FAIL=1
run "U29 mark fails" update 0
expect "U29 uploads" "$FAKE_GH_CALLS" '^release upload candidate'
expect "U29 summary says it is not marked" "$GITHUB_STEP_SUMMARY" '1.46.0 konnte nicht markiert werden'

# U30. A v tag that is not semver: like a suffix, the pointer stays.
setup v1.46.x
latest v1.45.0
run "U30 v tag not semver" update 0
no_writes U30

# U31. A body that is no JSON stops the run with a message naming it.
setup v1.46.0
fixture "repos/o/r/releases/latest" '<html>rate limited</html>'
pointer 1.45.0
run "U31 latest no JSON" update 1
expect "U31 says so" "$work/out-$n" '::error::the latest release from the API is no JSON'
no_writes U31
setup v1.46.0
latest v1.45.0
fixture "repos/o/r/releases/tags/candidate" '<html>'
run "U31 pointer no JSON" update 1
expect "U31 pointer says so" "$work/out-$n" '::error::the pointer release from the API is no JSON'
no_writes U31p

# U19. Bad input.
setup v1.46.0
REPO='o/r; rm -rf /' run "U19 bad repository" exists 1
TAG='v1.46.0/../x' run "U19 bad tag" exists 1
run "U19 bad command" frobnicate 1

if [ "$failures" -gt 0 ]; then
  echo "release-pointer.test.sh: $failures case(s) failed" >&2
  exit 1
fi
echo "release-pointer.test.sh: all cases passed"
