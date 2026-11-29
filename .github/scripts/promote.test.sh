#!/usr/bin/env bash
# Self-test of promote.sh (task ci:workflows): a fake `gh` and a fake `docker` on PATH answer from
# fixtures and record every call, so each case can say which checks ran and which names moved.
# No network, no registry.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script=$here/promote.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

mkdir -p "$work/bin"
cat >"$work/bin/gh" <<'EOF'
#!/usr/bin/env bash
# `api --include <endpoint>`: the fixture with status 200, ERROR as 500, no fixture as 404.
# `release download <tag> ... --dir <d>`: copies the fixture asset-<tag>. `attestation verify
# oci://<ref> ...`: fails when the ref is listed in FAKE_ATTEST_FAIL. `release edit`: makes the
# release latest unless FAKE_EDIT_IGNORED is set. Every call goes to FAKE_CALLS.
set -euo pipefail
printf 'gh %s\n' "$*" >>"$FAKE_CALLS"
key() { printf '%s' "$1" | tr -c 'A-Za-z0-9' '_'; }
case "$1 ${2-}" in
  "api --include")
    file="$FAKE_DIR/$(key "$3")"
    if [ ! -f "$file" ]; then printf 'HTTP/2.0 404 Not Found\n\n{"message":"Not Found"}'; exit 1; fi
    if [ "$(cat "$file")" = ERROR ]; then printf 'HTTP/2.0 502 Bad Gateway\n\n{}'; exit 1; fi
    printf 'HTTP/2.0 200 OK\n\n'
    cat "$file"
    ;;
  "release download")
    tag=$3 dir=
    while [ $# -gt 0 ]; do [ "$1" = --dir ] && dir=$2; shift; done
    mkdir -p "$dir"
    cp "$FAKE_DIR/asset-$(key "$tag")" "$dir/manifest.json"
    ;;
  "attestation verify")
    if [ -n "${FAKE_ATTEST_FAIL:-}" ] && [ "$3" = "oci://$FAKE_ATTEST_FAIL" ]; then
      echo "verification failed"; exit 1
    fi
    ;;
  "release edit")
    [ -n "${FAKE_EDIT_IGNORED:-}" ] ||
      printf '{"tag_name":"%s"}\n' "$3" >"$FAKE_DIR/$(key repos/o/r/releases/latest)"
    ;;
  *) echo "fake gh: unexpected call: $*" >&2; exit 2 ;;
esac
EOF
cat >"$work/bin/docker" <<'EOF'
#!/usr/bin/env bash
# `buildx imagetools inspect <ref> --format ...`: {"digest": <the registry fixture of ref>}, or
# fails when there is none. `buildx imagetools create -t <name> <ref>`: <name> resolves to the
# digest of <ref> afterwards, or to FAKE_MOVED_DIGEST when set. Every call goes to FAKE_CALLS.
set -euo pipefail
printf 'docker %s\n' "$*" >>"$FAKE_CALLS"
key() { printf '%s' "$1" | tr -c 'A-Za-z0-9' '_'; }
[ "$1 $2" = "buildx imagetools" ] || exit 2
case "$3" in
  inspect)
    case "$4" in
      *@sha256:*) [ -f "$FAKE_DIR/registry-$(key "$4")" ] || exit 1; d=${4#*@} ;;
      *) d=$(cat "$FAKE_DIR/registry-$(key "$4")") || exit 1 ;;
    esac
    printf '{"mediaType":"application/vnd.oci.image.index.v1+json","digest":"%s","size":1}\n' "$d"
    ;;
  create)
    [ "$4" = -t ] || exit 2
    printf '%s\n' "${FAKE_MOVED_DIGEST:-${6#*@}}" >"$FAKE_DIR/registry-$(key "$5")"
    ;;
  *) exit 2 ;;
esac
EOF
chmod +x "$work/bin/gh" "$work/bin/docker"
export PATH="$work/bin:$PATH"

d1=sha256:$(printf '1%.0s' {1..64})
d2=sha256:$(printf '2%.0s' {1..64})
d3=sha256:$(printf '3%.0s' {1..64})
IMG=ghcr.io/o/r
UPD=ghcr.io/o/r-updater
key() { printf '%s' "$1" | tr -c 'A-Za-z0-9' '_'; }
fixture() { printf '%s\n' "$2" >"$FAKE_DIR/$(key "$1")"; }
manifest() { # manifest <tag> <version> <image ref> <updater ref>
  printf '{"version":"%s","image":"%s","updaterImage":"%s"}\n' "$2" "$3" "$4" >"$FAKE_DIR/asset-$(key "$1")"
}
release() { # release <tag> <title>
  fixture "repos/o/r/releases/tags/$1" "{\"tag_name\":\"$1\",\"name\":\"$2\",\"prerelease\":true,\"assets\":[{\"name\":\"manifest.json\"}]}"
}
runs() { # runs <status> <count>
  fixture "repos/o/r/actions/workflows/release.yml/runs?status=$1&per_page=1" "{\"total_count\":$2,\"workflow_runs\":[]}"
}
setup() { # the good case: latest 1.45.0, pointer and release 1.46.0 with the same digests
  n=$((${n:-0} + 1))
  export FAKE_DIR=$work/fx-$n FAKE_CALLS=$work/calls-$n GITHUB_STEP_SUMMARY=$work/summary-$n
  mkdir -p "$FAKE_DIR"
  : >"$FAKE_CALLS"
  : >"$GITHUB_STEP_SUMMARY"
  export VERSION=1.46.0 DRY_RUN=true REPO=o/r IMAGE=$IMG UPDATER_IMAGE=$UPD ACTOR=marco
  unset FAKE_ATTEST_FAIL FAKE_EDIT_IGNORED FAKE_MOVED_DIGEST
  for s in queued in_progress waiting requested pending; do runs "$s" 0; done
  release candidate 'Zeiger auf den Kandidaten, kein Release'
  release v1.46.0 'Slouchcat 1.46.0'
  manifest candidate 1.46.0 "$IMG@$d1" "$UPD@$d2"
  manifest v1.46.0 1.46.0 "$IMG@$d1" "$UPD@$d2"
  fixture repos/o/r/releases/latest '{"tag_name":"v1.45.0"}'
  : >"$FAKE_DIR/registry-$(key "$IMG@$d1")"
  : >"$FAKE_DIR/registry-$(key "$UPD@$d2")"
  printf '%s\n' "$d3" >"$FAKE_DIR/registry-$(key "$IMG:latest")"
  printf '%s\n' "$d3" >"$FAKE_DIR/registry-$(key "$UPD:latest")"
}
run() { # run <case> <want status>
  local got=0
  bash "$script" >"$work/out-$n" 2>&1 || got=$?
  if [ "$got" = "$2" ]; then
    echo "ok   $1: exit $got"
  else
    echo "FAIL $1: exit $got, want $2"; sed 's/^/  /' "$work/out-$n"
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
nothing_moved() { expect "$1: nothing moved" "$FAKE_CALLS" '^(docker buildx imagetools create|gh release edit)' absent; }
refused() { # refused <case> <check number> <reason pattern>
  run "$1" 1
  expect "$1: refused by check $2" "$work/out-$n" "::error::check $2: .*$3"
  expect "$1: reason in the summary" "$GITHUB_STEP_SUMMARY" "Freigabe abgelehnt\*\* \(check $2\)"
  nothing_moved "$1"
}

# P1. A dry run of the good case: six checks, nothing moved, the summary says so.
setup
run "P1 dry run" 0
nothing_moved P1
expect "P1 verifies the server provenance with signer and tag" "$FAKE_CALLS" "^gh attestation verify oci://$IMG@$d1 --repo o/r --signer-workflow o/r/.github/workflows/release.yml --source-ref refs/tags/v1.46.0$"
expect "P1 verifies the updater provenance" "$FAKE_CALLS" "^gh attestation verify oci://$UPD@$d2 "
expect "P1 summary says nothing changed" "$GITHUB_STEP_SUMMARY" 'Probelauf: Nichts wurde geändert'
expect "P1 summary names both digests" "$GITHUB_STEP_SUMMARY" "$UPD@$d2"
expect "P1 summary names who started it" "$GITHUB_STEP_SUMMARY" 'Gestartet von: marco'

# P2. Check 1: bad forms are refused before any call.
for bad in v1.46.0 1.46 1.046.0 1.46.0-rc1 '1.46.0;id' '' $'1.46.0\n'; do
  setup
  VERSION=$bad run "P2 refuses '$(printf '%q' "$bad")'" 1
  expect "P2 '$(printf '%q' "$bad")': check 1" "$work/out-$n" '::error::check 1:'
  expect "P2 '$(printf '%q' "$bad")': no call" "$FAKE_CALLS" . absent
done

# P3. Check 2: a release run queued or in progress, or the list unreadable.
setup
runs in_progress 1
refused "P3 release run in progress" 2 'is in_progress'
setup
runs queued 1
refused "P3 release run queued" 2 'is queued'
setup
fixture "repos/o/r/actions/workflows/release.yml/runs?status=waiting&per_page=1" ERROR
refused "P3 runs unreadable" 2 'could not list'

# P4. Check 3: the pointer names another version (a displaced candidate, or a typo).
setup
VERSION=1.45.9
release v1.45.9 'Slouchcat 1.45.9'
manifest v1.45.9 1.45.9 "$IMG@$d1" "$UPD@$d2"
refused "P4 pointer names another version" 3 'the pointer names 1.46.0, not 1.45.9'
setup
manifest candidate 1.46.0 "$IMG@$d3" "$UPD@$d2"
refused "P4 server digest differs" 3 "pointer's image is not"
setup
manifest candidate 1.46.0 "$IMG@$d1" "$UPD@$d3"
refused "P4 updater digest differs" 3 "pointer's updater image is not"
setup
rm "$FAKE_DIR/$(key repos/o/r/releases/tags/candidate)"
refused "P4 no pointer release" 3 'there is no release candidate'
setup
rm "$FAKE_DIR/$(key repos/o/r/releases/tags/v1.46.0)"
refused "P4 no release of the version" 3 'there is no release v1.46.0'
setup
manifest candidate 1.46.0 "ghcr.io/x/y@$d1" "$UPD@$d2"
manifest v1.46.0 1.46.0 "ghcr.io/x/y@$d1" "$UPD@$d2"
refused "P4 image of another repository" 3 'is not ghcr.io/o/r@sha256'
setup
manifest candidate 1.46.0 "$IMG:1.46.0" "$UPD@$d2"
manifest v1.46.0 1.46.0 "$IMG:1.46.0" "$UPD@$d2"
refused "P4 image by tag, not digest" 3 'is not ghcr.io/o/r@sha256'
setup
fixture repos/o/r/releases/tags/v1.46.0 '{"tag_name":"v1.46.0","name":"Slouchcat 1.46.0","assets":[]}'
refused "P4 release without manifest" 3 'has no manifest.json'

# P5. Check 4: a displaced candidate.
setup
release v1.46.0 'Slouchcat 1.46.0 – nicht freigegeben, ersetzt durch 1.46.1'
refused "P5 marked as displaced" 4 'nicht freigegeben'

# P6. Check 5: no step back.
setup
fixture repos/o/r/releases/latest '{"tag_name":"v1.46.0"}'
refused "P6 equal to latest" 5 'not higher than latest 1.46.0'
setup
fixture repos/o/r/releases/latest '{"tag_name":"v1.47.0"}'
refused "P6 below latest" 5 'not higher than latest 1.47.0'
setup
fixture repos/o/r/releases/latest '{"tag_name":"app-v1.0.4"}'
refused "P6 latest is an app release" 5 'not a server release'
setup
fixture repos/o/r/releases/latest ERROR
refused "P6 latest unreadable" 5 'could not read'
setup
rm "$FAKE_DIR/$(key repos/o/r/releases/latest)"
run "P6 no latest at all counts as lower" 0

# P7. Check 6: registry and provenance.
setup
rm "$FAKE_DIR/registry-$(key "$UPD@$d2")"
refused "P7 updater digest not in the registry" 6 "does not serve $UPD@$d2"
setup
export FAKE_ATTEST_FAIL="$IMG@$d1"
refused "P7 provenance does not verify" 6 "provenance of $IMG@$d1 does not verify"

# P8. For real: both names move, each is checked, then the release.
setup
DRY_RUN=false run "P8 promote" 0
expect "P8 moves the server image" "$FAKE_CALLS" "^docker buildx imagetools create -t $IMG:latest $IMG@$d1$"
expect "P8 moves the updater image" "$FAKE_CALLS" "^docker buildx imagetools create -t $UPD:latest $UPD@$d2$"
expect "P8 checks the server image afterwards" "$FAKE_CALLS" "^docker buildx imagetools inspect $IMG:latest "
expect "P8 makes the release latest" "$FAKE_CALLS" '^gh release edit v1.46.0 --repo o/r --prerelease=false --latest$'
expect "P8 edits the release last" <(grep -nE '^(docker buildx imagetools create|gh release edit)' "$FAKE_CALLS" | tail -1) 'gh release edit'
expect "P8 summary" "$GITHUB_STEP_SUMMARY" 'Freigegeben:\*\* v1.46.0 ist «latest»'
expect "P8 is no dry run" "$GITHUB_STEP_SUMMARY" Probelauf absent

# P9. :latest resolves to another digest after the move: stop before the release is touched.
setup
export FAKE_MOVED_DIGEST=$d3
DRY_RUN=false run "P9 digest changed by the move" 1
expect "P9 says so" "$work/out-$n" "ghcr.io/o/r:latest resolves to '$d3'"
expect "P9 leaves the release" "$FAKE_CALLS" '^gh release edit' absent

# P10. GitHub does not list the release as latest after the edit: the run is red.
setup
export FAKE_EDIT_IGNORED=1
DRY_RUN=false run "P10 latest not set" 1
expect "P10 says so" "$work/out-$n" 'does not list v1.46.0 as latest'

# P11. DRY_RUN must be true or false: anything else is no dry run by accident.
setup
DRY_RUN=yes run "P11 bad dry run value" 1
nothing_moved P11
expect "P11 makes no call" "$FAKE_CALLS" . absent

if [ "$failures" -gt 0 ]; then
  echo "promote.test.sh: $failures case(s) failed" >&2
  exit 1
fi
echo "promote.test.sh: all cases passed"
