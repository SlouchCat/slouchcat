#!/usr/bin/env bash
# Self-test of scripts/env/dev-deploy.sh (task ci:workflows): a throwaway git repository, fakes
# for ssh and go on PATH that record every call. The fake ssh plays the Proxmox host: it accepts
# only `pct exec 192 -- <command>` (and the piped refresh) and runs that command here, with the
# paths of dev mapped below $FAKE_DIR and fakes for docker and curl, so the small scripts that
# dev-deploy.sh sends into the container run for real. Nothing touches a real host.
# pass always succeeds, so `[ ... ] && pass || fail` is an if-then-else here.
# shellcheck disable=SC2015
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# The repository: branches, the scripts under test, generated test media beside it.
R=$work/repo
mkdir -p "$R/scripts/env" "$R/server" "$R/deploy" "$R/testdata/media/Movies" "$R/testdata/media/Podcasts"
cp "$here/dev-deploy.sh" "$here/refresh.sh" "$R/scripts/env/"
echo "package main" >"$R/server/main.go"
echo "FROM scratch" >"$R/deploy/Dockerfile"
echo "FROM scratch" >"$R/deploy/Dockerfile.updater"
cp "$here/../../deploy/compose.updater.yaml" "$here/../../deploy/compose.multicast.yaml" "$R/deploy/"
printf 'testdata/media/\n' >"$R/.gitignore"
git -C "$R" init -q -b main
git -C "$R" -c user.name=Test -c user.email=t@example.test add -A
git -C "$R" -c user.name=Test -c user.email=t@example.test commit -qm init
git -C "$R" branch claude/feature-a
git -C "$R" branch claude/feature-b
git -C "$R" branch 1.2.3-hotfix
# claude/next descends from the commit of the branches above, claude/side is another line from there.
child() { git -C "$R" -c user.name=Test -c user.email=t@example.test commit-tree -p HEAD -m "$1" 'HEAD^{tree}'; }
git -C "$R" branch claude/next "$(child next)"
git -C "$R" branch claude/side "$(child side)"
# claude/without-<file>: a commit without that file of deploy/.
for f in Dockerfile.updater compose.updater.yaml compose.multicast.yaml; do
  cp "$R/.git/index" "$work/index"
  GIT_INDEX_FILE=$work/index git -C "$R" rm -q --cached "deploy/$f"
  c=$(GIT_INDEX_FILE=$work/index git -C "$R" write-tree)
  git -C "$R" branch "claude/without-$f" "$(git -C "$R" -c user.name=Test -c user.email=t@example.test commit-tree -p HEAD -m "without $f" "$c")"
done
script=$R/scripts/env/dev-deploy.sh

mkdir -p "$work/bin" "$work/inner"
cat >"$work/bin/go" <<'EOF'
#!/usr/bin/env bash
# go test in the exported server/: needs the test media beside it.
printf 'go %s (in %s)\n' "$*" "$PWD" >>"$FAKE_LOG"
[ "${PWD##*/}" = server ] && [ -d ../testdata/media/Movies ] || { echo "test media missing"; exit 1; }
if [ -e "$FAKE_DIR/go_red" ]; then echo "--- FAIL: TestSandboxCoversEveryOutwardSite (0.10s)"; echo FAIL; exit 1; fi
echo "--- PASS: TestSandboxHasATestPerRow (0.06s)"
[ -e "$FAKE_DIR/go_noguard" ] || echo "--- PASS: TestSandboxCoversEveryOutwardSite (0.61s)"
echo "--- PASS: TestSandboxSwitchIsWired (0.02s)"
EOF
# Knobs: refresh_fails, refresh_no_marker (the refresh leaves no config/sandbox-required), occ_race
# (another session writes the occupancy right before the claim).
cat >"$work/bin/ssh" <<'EOF'
#!/usr/bin/env bash
# ssh [-o opt]... <host> <command line>: only the Proxmox host is known.
while [ "$1" = -o ]; do shift 2; done
host=$1; shift
cmd="$*"
printf 'ssh %s %s\n' "$host" "$cmd" >>"$FAKE_LOG"
[ "$host" = root@pve ] || { echo "fake ssh: unknown host $host" >&2; exit 255; }
rc=0
case "$cmd" in
  "bash -s -- dev --no-start"*)
    head -1 >"$FAKE_DIR/refresh_stdin"
    if [ -e "$FAKE_DIR/refresh_fails" ]; then rc=1; else
      # As refresh.sh leaves dev: production's version, no updater, its folder empty.
      sed -i 's/^SLOUCHCAT_VERSION=.*/SLOUCHCAT_VERSION=1.45.0/; /^COMPOSE_FILE=/s/:compose.updater.yaml//' "$FAKE_DIR/deploy/.env"
      rm -rf "$FAKE_DIR/deploy/compose.updater.yaml" "$FAKE_DIR/deploy/updater"
      mkdir -p "$FAKE_DIR/deploy/config"; touch "$FAKE_DIR/deploy/config/sandbox-required"
      [ ! -e "$FAKE_DIR/refresh_no_marker" ] || rm -f "$FAKE_DIR/deploy/config/sandbox-required"
    fi ;;
  "pct exec 192 -- "*)
    eval "set -- ${cmd#pct exec 192 -- }"
    args=()
    for a in "$@"; do a=${a//\/opt\/slouchcat\/deploy/$FAKE_DIR/deploy}; args+=("${a//\/root\//$FAKE_DIR/root/}"); done
    if [ -e "$FAKE_DIR/occ_race" ] && [[ "${args[*]}" == *flock* ]]; then
      rm -f "$FAKE_DIR/occ_race"; echo '{"state":"running","branch":"claude/other"}' >"$FAKE_DIR/deploy/dev-occupancy.json"
    fi
    (cd "$FAKE_DIR/root" && PATH="$INNER_BIN:$PATH" "${args[@]}") || rc=$? ;;
  *) echo "fake ssh: unexpected command on the host: $cmd" >&2; rc=90 ;;
esac
# The real ssh reads what its stdin holds while the command runs, whether the command wants it or
# not, and ends with the command.
timeout 0.3 cat >/dev/null || true
exit "$rc"
EOF
# The docker of dev. Knobs: build_fails, updater_build_fails, switch_during_build (an order for the
# companion starts), config_jq, term_on_down, kill_reader_on_up, updater_state (docker inspect).
# compose config shows the updater when COMPOSE_FILE names its file, as deploy/compose.updater.yaml
# resolves it.
cat >"$work/inner/docker" <<'EOF'
#!/usr/bin/env bash
printf 'docker %s (in %s)\n' "$*" "${PWD#"$FAKE_DIR"}" >>"$FAKE_LOG"
envval() { awk -v k="$1" 'index($0, k "=") == 1 { v = substr($0, length(k) + 2) } END { print v }' "$FAKE_DIR/deploy/.env"; }
case "$1 $2" in
  "compose config")
    filter='.'; [ ! -e "$FAKE_DIR/config_jq" ] || filter=$(cat "$FAKE_DIR/config_jq")
    jq -n --arg v "$(envval SLOUCHCAT_VERSION)" --arg u "$(envval SLOUCHCAT_UPDATER_VERSION)" --arg files ":$(envval COMPOSE_FILE):" \
      --arg d /opt/slouchcat/deploy '{name: "slouchcat", services: {slouchcat: {image: ("ghcr.io/slouchcat/slouchcat:" + $v),
      environment: {SLOUCHCAT_SANDBOX: "on", SLOUCHCAT_INSTANCE_NAME: "Dev"},
      volumes: [{type: "bind", source: "/srv/media", target: "/media", read_only: true}]}}}
      | if ($files | contains(":compose.updater.yaml:")) then .services.updater = {image: ("ghcr.io/slouchcat/slouchcat-updater:" + $u),
          environment: {SLOUCHCAT_DEPLOY_DIR: $d, SLOUCHCAT_UPDATE_CHANNEL: ""},
          volumes: [{type: "bind", source: "/var/run/docker.sock", target: "/var/run/docker.sock", bind: {}},
            {type: "bind", source: $d, target: $d, bind: {}},
            {type: "tmpfs", target: ($d + "/config"), read_only: true, tmpfs: {size: "4096"}},
            {type: "tmpfs", target: ($d + "/cache"), read_only: true, tmpfs: {size: "4096"}}]}
          | .services.slouchcat.volumes += [{type: "bind", source: ($d + "/updater"), target: "/run/slouchcat-updater", bind: {}}]
        else . end' | jq "$filter" ;;
  "compose up")
    touch "$FAKE_DIR/up"
    if [ -e "$FAKE_DIR/kill_reader_on_up" ]; then
      pid=$(cat "$FAKE_DIR/reader.pid"); kill "$pid"
      while [ -e "/proc/$pid" ] && [ "$(awk '{print $3}' "/proc/$pid/stat" 2>/dev/null)" != Z ]; do sleep 0.05; done
    fi ;;
  "compose down")
    rm -f "$FAKE_DIR/up"
    printf 'down with COMPOSE_FILE=%s\n' "$(envval COMPOSE_FILE)" >>"$FAKE_LOG"
    # TERM, not INT: a job started with & ignores SIGINT, and the run of the test is one.
    if [ -e "$FAKE_DIR/term_on_down" ]; then kill -TERM "$(cat "$FAKE_DIR/deploy.pid")"; sleep 0.2; fi ;;
  "build "*)
    if [[ "$3" == */Dockerfile.updater ]]; then
      if [ -e "$FAKE_DIR/switch_during_build" ]; then
        mkdir -p "$FAKE_DIR/deploy/updater"; echo '{"phase":"restarting"}' >"$FAKE_DIR/deploy/updater/multicast.json"
      fi
      [ ! -e "$FAKE_DIR/updater_build_fails" ]
    else [ ! -e "$FAKE_DIR/build_fails" ]; fi ;;
  "inspect "*)
    [ "${!#}" = slouchcat-updater ] && [ -e "$FAKE_DIR/up" ] || exit 1
    cat "$FAKE_DIR/updater_state" 2>/dev/null || echo "running 0" ;;
  "images ghcr.io/slouchcat/slouchcat-updater") printf '1.45.0\nclaude-feature-a-2222222\n%s\n' "$(envval SLOUCHCAT_UPDATER_VERSION)" ;;
  "images "*) printf '1.45.0\nclaude-feature-a-0000000\nclaude-feature-b-1111111\n%s\n' "$(envval SLOUCHCAT_VERSION)" ;;
  "rmi "*) ;;
  *) echo "fake docker: unexpected $*" >&2; exit 91 ;;
esac
EOF
cat >"$work/inner/curl" <<'EOF'
#!/usr/bin/env bash
printf 'curl %s\n' "$*" >>"$FAKE_LOG"
[ -e "$FAKE_DIR/up" ] || exit 7
s=true; [ ! -e "$FAKE_DIR/health_off" ] || s=false
v=$(awk 'index($0, "SLOUCHCAT_VERSION=") == 1 { v = substr($0, 19) } END { print v }' "$FAKE_DIR/deploy/.env")
jq -nc --arg v "$v" --argjson s "$s" '{version: $v, sandbox: $s, instanceName: "Dev"}'
EOF
# git: the real one; notes each call in $FAKE_DIR/git.log.
REAL_GIT=$(command -v git)
export REAL_GIT
cat >"$work/bin/git" <<'EOF'
#!/usr/bin/env bash
[ -z "${FAKE_DIR:-}" ] || printf 'git %s\n' "$*" >>"$FAKE_DIR/git.log"
exec "$REAL_GIT" "$@"
EOF
# docker on the development machine itself would be a mistake.
# shellcheck disable=SC2016 # the fake's own "$*" and "$FAKE_LOG"
printf '#!/usr/bin/env bash\necho "docker $* (on the development machine)" >>"$FAKE_LOG"\nexit 99\n' >"$work/bin/docker"
chmod +x "$work/bin/"* "$work/inner/"*
# SLOUCHCAT_DEV_CT is gone: an address of its own must never be used (H-3).
export PATH="$work/bin:$PATH" INNER_BIN=$work/inner SLOUCHCAT_PVE_HOST=root@pve SLOUCHCAT_DEV_CT=root@prod SLOUCHCAT_DEV_WHO=tester
export SLOUCHCAT_DEV_HEALTH_TIMEOUT=1 SLOUCHCAT_DEV_HEALTH_INTERVAL=0 TMPDIR=$work/tmp
mkdir -p "$TMPDIR"

pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; [ -z "${2:-}" ] || sed 's/^/  /' "$2"; failures=$((failures + 1)); }
n=0
# fresh: a new dev, set up and refreshed once: compose.env.yaml, .env, the marker.
fresh() {
  n=$((n + 1))
  export FAKE_DIR=$work/fake-$n FAKE_LOG=$work/calls-$n.log
  D=$FAKE_DIR/deploy
  mkdir -p "$D/config" "$FAKE_DIR/root"
  : >"$FAKE_LOG"
  printf 'services:\n  slouchcat:\n    environment:\n      SLOUCHCAT_SANDBOX: "on"\n      SLOUCHCAT_INSTANCE_NAME: "Dev"\n' >"$D/compose.env.yaml"
  printf 'SLOUCHCAT_VERSION=1.45.0\nCOMPOSE_FILE=compose.yaml:compose.env.yaml\nSECRET=abc\n' >"$D/.env"
  chmod 600 "$D/.env"
  echo "name: slouchcat" >"$D/compose.yaml"
  chmod 640 "$D/compose.yaml"
  touch "$D/config/sandbox-required"
}
OCC() { printf '%s' "$D/dev-occupancy.json"; }
run() {
  OUT=$work/out-$n; RC=0
  bash "$script" "$@" >"$OUT" 2>&1 &
  echo $! >"$FAKE_DIR/deploy.pid"
  wait "$(cat "$FAKE_DIR/deploy.pid")" || RC=$?
}
run_pipe() {
  OUT=$work/out-$n; RC=0
  rm -f "$work/fifo"; mkfifo "$work/fifo"
  cat "$work/fifo" >"$OUT" &
  echo $! >"$FAKE_DIR/reader.pid"
  bash "$script" "$@" </dev/null >"$work/fifo" 2>&1 || RC=$?
  wait "$(cat "$FAKE_DIR/reader.pid")" 2>/dev/null || true
}
has() { grep -qE -- "$2" "$3" && pass "$1" || fail "$1: '$2' expected" "$3"; }
hasnt() { grep -qE -- "$2" "$3" && fail "$1: '$2' not expected" "$3" || pass "$1"; }
occ_is() { # occ_is <case> <jq expression> <want>
  local got
  got=$(jq -r "$2" "$(OCC)" 2>/dev/null || echo '(no file)')
  [ "$got" = "$3" ] && pass "$1" || fail "$1: occupancy $2 is '$got', want '$3'"
}
# Every remote command goes to the host and runs inside CT 192 (or is the piped refresh) (H-3).
channel() {
  local bad
  bad=$(grep '^ssh ' "$FAKE_LOG" | grep -vE '^ssh root@pve (pct exec 192 -- |bash -s -- dev --no-start)' || true)
  [ -z "$bad" ] && pass "$1: every ssh goes to the host, inside CT 192" || fail "$1: other ssh: $bad"
  bad=$(grep -oE 'pct [a-z]+ [0-9]+' "$FAKE_LOG" | grep -v '^pct exec 192$' || true)
  [ -z "$bad" ] && pass "$1: no other container id" || fail "$1: other ids: $bad"
  hasnt "$1: nothing to the address of SLOUCHCAT_DEV_CT" 'root@prod' "$FAKE_LOG"
  hasnt "$1: no docker on the development machine" 'on the development machine' "$FAKE_LOG"
  if grep -q 'SECRET=abc' "$OUT"; then fail "$1: the .env of dev reached the output" "$OUT"; else pass "$1: no .env content in the output"; fi
}
short=$(git -C "$R" rev-parse --short=7 HEAD)
sha=$(git -C "$R" rev-parse HEAD)

# 1. A first deployment: occupancy, guards, build, refresh without start, branch image, checks.
fresh
run claude/feature-a
[ "$RC" = 0 ] && pass "1 deploys" || fail "1 exit $RC" "$OUT"
channel "1"
has "1 the tag is slug and short sha" "image ghcr.io/slouchcat/slouchcat:claude-feature-a-$short" "$OUT"
has "1 the guards run in the export with the test media" "^go test ./\.\.\. -run \^TestSandbox -count=1 -v \(in .*/server\)$" "$FAKE_LOG"
has "1 VERSION is the tag" "^docker build -f .*/root/build-claude-feature-a-$short/deploy/Dockerfile --build-arg VERSION=claude-feature-a-$short -t ghcr.io/slouchcat/slouchcat:claude-feature-a-$short " "$FAKE_LOG"
has "1 the refresh runs without start" '^ssh root@pve bash -s -- dev --no-start$' "$FAKE_LOG"
grep -q '^#!/usr/bin/env bash' "$FAKE_DIR/refresh_stdin" && pass "1 refresh.sh is piped to the host" || fail "1 refresh.sh not piped"
has "1 checks that CT 192 is dev first" 'CT 192 is dev: compose.env.yaml names the instance Dev' "$OUT"
order=$(grep -oE 'compose.env.yaml$|flock|^go test|^docker build|--no-start|SLOUCHCAT_VERSION=|^docker compose config|^docker compose up -d' "$FAKE_LOG" | uniq | tr '\n' ';')
[ "$order" = "compose.env.yaml;flock;go test;docker build;--no-start;SLOUCHCAT_VERSION=;docker compose config;docker compose up -d;flock;" ] &&
  pass "1 order: dev?, claim, guards, build, refresh, image, check, start, occupancy" || fail "1 order: $order"
has "1 healthz checked" 'ok +healthz: version claude-feature-a-[0-9a-f]+, sandbox true, name Dev' "$OUT"
grep -q "^SLOUCHCAT_VERSION=claude-feature-a-$short$" "$D/.env" && pass "1 the .env of dev names the tag" || fail "1 .env of dev" "$D/.env"
grep -q '^SECRET=abc$' "$D/.env" && [ "$(stat -c %a "$D/.env")" = 600 ] && pass "1 the rest of .env and its mode stay" || fail "1 .env changed otherwise"
occ_is "1 occupancy running" .state running
occ_is "1 occupancy names the branch" .branch claude/feature-a
occ_is "1 occupancy names who" .who tester
has "1 an older branch image goes" "docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-a-0000000" "$FAKE_LOG"
has "1 and the second one too (ssh does not swallow the loop)" "docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-b-1111111" "$FAKE_LOG"
hasnt "1 a release image stays" 'docker rmi ghcr.io/slouchcat/slouchcat:1\.45\.0' "$FAKE_LOG"
hasnt "1 the running image stays" "docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-a-$short" "$FAKE_LOG"
# ... and the updater of dev (concept 33): built from the same commit, in the list before
# compose.env.yaml, with the compose files of the commit; the multicast companion stays off.
has "1 builds the updater" "^docker build -f .*/root/build-claude-feature-a-$short/deploy/Dockerfile.updater --build-arg VERSION=claude-feature-a-$short -t ghcr.io/slouchcat/slouchcat-updater:claude-feature-a-$short " "$FAKE_LOG"
env_line() { grep -qxF -- "$2" "$D/.env" && pass "$1" || fail "$1: no line $2" "$D/.env"; }
env_line "1 the updater's version is the tag" "SLOUCHCAT_UPDATER_VERSION=claude-feature-a-$short"
env_line "1 the deploy folder is named" "SLOUCHCAT_DEPLOY_DIR=$D"
env_line "1 the updater is in the list, compose.env.yaml last" 'COMPOSE_FILE=compose.yaml:compose.updater.yaml:compose.env.yaml'
[ "$(cut -d= -f1 "$D/.env" | sort | uniq -d)" = "" ] && pass "1 no line of .env is doubled" || fail "1 doubled lines" "$D/.env"
for f in compose.updater.yaml compose.multicast.yaml; do
  cmp -s "$D/$f" "$R/deploy/$f" && [ "$(stat -c '%a %u:%g' "$D/$f")" = "$(stat -c '%a %u:%g' "$D/compose.yaml")" ] &&
    pass "1 $f of the commit, owner and mode of compose.yaml" || fail "1 $f"
done
[ -z "$(find "$D" -name '*.deploy.*')" ] && pass "1 no temporary file left" || fail "1 temporary files left"
has "1 the updater runs" 'ok +slouchcat-updater runs' "$OUT"
has "1 an older updater image goes" 'docker rmi ghcr.io/slouchcat/slouchcat-updater:claude-feature-a-2222222' "$FAKE_LOG"
hasnt "1 the updater's release and running image stay" "docker rmi ghcr.io/slouchcat/slouchcat-updater:(1\.45\.0|claude-feature-a-$short)" "$FAKE_LOG"
[ -z "$(ls -A "$TMPDIR")" ] && pass "1 the guard log is removed after green guards" || fail "1 left in TMPDIR: $(ls -A "$TMPDIR")"
[ -z "$(ls -A "$FAKE_DIR/root")" ] && pass "1 the build folder is gone" || fail "1 build folder left"
cp "$(OCC)" "$work/occ-a.json"

# 2. A second branch needs --replace; nothing is built without it.
fresh
cp "$work/occ-a.json" "$(OCC)"
run claude/feature-b
[ "$RC" != 0 ] && pass "2 another branch without --replace stops" || fail "2 exit $RC" "$OUT"
has "2 names the branch on dev" 'dev shows another branch \(claude/feature-a\); give --replace' "$OUT"
hasnt "2 builds nothing" 'docker build' "$FAKE_LOG"
cmp -s "$work/occ-a.json" "$(OCC)" && pass "2 occupancy unchanged" || fail "2 occupancy changed"
fresh
cp "$work/occ-a.json" "$(OCC)"
run claude/feature-b --replace
[ "$RC" = 0 ] && pass "2b --replace takes it over" || fail "2b exit $RC" "$OUT"
occ_is "2b occupancy names the new branch" .branch claude/feature-b

# 3. A red guard: nothing is built or deployed, the occupancy is as before, the log stays.
fresh
cp "$work/occ-a.json" "$(OCC)"
touch "$FAKE_DIR/go_red"
run claude/feature-a
[ "$RC" != 0 ] && pass "3 red guard stops" || fail "3 exit $RC" "$OUT"
has "3 says so" 'guards red .* nothing is built or deployed; the log stays at' "$OUT"
hasnt "3 builds nothing" 'docker build|--no-start' "$FAKE_LOG"
cmp -s "$work/occ-a.json" "$(OCC)" && pass "3 the occupancy is given back" || fail "3 occupancy" "$(OCC)"
[ -n "$(ls -A "$TMPDIR")" ] && pass "3 the guard log stays" || fail "3 the guard log is gone"
has "3 says dev was not touched" 'Dev was not touched' "$OUT"
rm -f "$TMPDIR"/*
fresh
touch "$FAKE_DIR/go_noguard"
run claude/feature-a
[ "$RC" != 0 ] && pass "3b a commit without the list test stops" || fail "3b exit $RC" "$OUT"
hasnt "3b builds nothing" 'docker build' "$FAKE_LOG"
[ ! -e "$(OCC)" ] && pass "3b no occupancy, as before" || fail "3b occupancy left" "$(OCC)"
rm -f "$TMPDIR"/*

# 4. --keep-data: no refresh for the same running branch, nor with --replace for a descendant of the
#    commit on dev; refused for everything else, and then nothing has changed.
fresh
cp "$work/occ-a.json" "$(OCC)"
run claude/feature-a --keep-data
[ "$RC" = 0 ] && pass "4 --keep-data for the same branch" || fail "4 exit $RC" "$OUT"
hasnt "4 no refresh" 'dev --no-start' "$FAKE_LOG"
has "4 says why the data stay" 'kept \(--keep-data, same branch\); stack stopped' "$OUT"
# keep_refused <case> <jq filter over the occupancy of claude/feature-a> <pattern> <arguments...>
keep_refused() {
  fresh
  jq -c "$2" "$work/occ-a.json" >"$(OCC)"
  cp "$(OCC)" "$work/occ-before.json"
  run "${@:4}"
  [ "$RC" != 0 ] && pass "$1 stops" || fail "$1 exit $RC" "$OUT"
  has "$1 says why" "$3" "$OUT"
  cmp -s "$work/occ-before.json" "$(OCC)" && pass "$1 the occupancy is unchanged" || fail "$1 the occupancy changed" "$(OCC)"
  hasnt "$1 no guard, build, refresh, stop or claim" '^go |^docker |--no-start|flock' "$FAKE_LOG"
}
keep_ok() { # keep_ok <case> <jq filter> <reason in the output> <arguments...>
  fresh
  jq -c "$2" "$work/occ-a.json" >"$(OCC)"
  run "${@:4}"
  [ "$RC" = 0 ] && pass "$1 deploys" || fail "$1 exit $RC" "$OUT"
  hasnt "$1 no refresh" 'dev --no-start' "$FAKE_LOG"
  has "$1 stops the stack" '^docker compose down ' "$FAKE_LOG"
  has "$1 says why the data stay" "kept \(--keep-data, $3\); stack stopped" "$OUT"
  occ_is "$1 occupancy running" .state running
  occ_is "$1 occupancy names the branch" .branch "$4"
}
next=$(git -C "$R" rev-parse claude/next)
side=$(git -C "$R" rev-parse claude/side)
tree=$(git -C "$R" rev-parse 'HEAD^{tree}')
keep_refused 4b . 'dev shows another branch \(claude/feature-a\); give --replace' claude/next --keep-data
only='only while a deployment runs on dev; dev shows .claude/feature-a.'
keep_refused 4c '.state = "stopped"' "$only \(stopped\)" claude/feature-a --keep-data
keep_refused 4c2 '.state = "stopped"' "$only \(stopped\)" claude/next --replace --keep-data
keep_refused 4c3 '.state = "pending"' "$only \(pending\)" claude/next --replace --keep-data
keep_refused 4c4 '.state = "pending"' 'under way \(or died\) .*give --replace' claude/next --keep-data
fresh
run claude/next --replace --keep-data
[ "$RC" != 0 ] && [ ! -e "$(OCC)" ] && pass "4c5 an empty dev has no data to keep" || fail "4c5 exit $RC" "$OUT"
# ... another branch: a descendant, or the same commit under another name.
keep_ok 4d . "claude/next descends from $short of claude/feature-a" claude/next --replace --keep-data
keep_ok 4e . "claude/feature-b descends from $short of claude/feature-a" claude/feature-b --replace --keep-data
# ... an older commit, and one of another line.
keep_refused 4f ".branch = \"claude/next\" | .commit = \"$next\"" \
  "commit running on dev \(${next:0:7}, claude/next\) is no ancestor of $short" claude/feature-a --replace --keep-data
keep_refused 4g ".branch = \"claude/side\" | .commit = \"$side\"" \
  "commit running on dev \(${side:0:7}, claude/side\) is no ancestor of ${next:0:7}" claude/next --replace --keep-data
# ... a commit this repository does not have, or an object that is no commit.
keep_refused 4h '.commit = ("d" * 40)' \
  'the commit running on dev \(d{40}, claude/feature-a\) is not in this repository' claude/next --replace --keep-data
keep_refused 4i ".commit = \"$tree\"" 'is not in this repository' claude/next --replace --keep-data
# ... no full hash: git is never asked about it.
no_hash() { # no_hash <case> <jq value of commit>
  keep_refused "$1" ".commit = $2" 'names no full commit hash' claude/next --replace --keep-data
  hasnt "$1 git never sees it" 'merge-base|cat-file' "$FAKE_DIR/git.log"
}
no_hash 4j '""'
no_hash 4k null
no_hash 4l "\"$short\""
no_hash 4m '"--output=evil"'
no_hash 4n '"claude/feature-a"'
no_hash 4o "\"$sha\\n--all\""
no_hash 4p "\"$sha^\""
no_hash 4q "{\"a\": \"$sha\"}"
# ... an occupancy that is no JSON.
fresh
printf '%s\n' '{"state":"running","commit":' >"$(OCC)"
cp "$(OCC)" "$work/occ-before.json"
run claude/next --replace --keep-data
[ "$RC" != 0 ] && cmp -s "$work/occ-before.json" "$(OCC)" && pass "4u an unreadable occupancy stops, unchanged" || fail "4u exit $RC" "$OUT"
has "4u says why" 'dev-occupancy.json on dev does not parse' "$OUT"
hasnt "4u no guard, build, refresh, stop or claim" '^go |^docker |--no-start|flock' "$FAKE_LOG"
# ... the same branch does not look at the commit, as before.
keep_ok 4r '.commit = "junk"' 'same branch' claude/feature-a --keep-data
keep_ok 4s 'del(.commit)' 'same branch' claude/feature-a --keep-data
# ... and without --keep-data another branch is refreshed whatever its commit.
fresh
jq -c '.commit = "junk"' "$work/occ-a.json" >"$(OCC)"
run claude/next --replace
[ "$RC" = 0 ] && pass "4t --replace alone does not look at the commit" || fail "4t exit $RC" "$OUT"
has "4t refreshes" 'dev --no-start' "$FAKE_LOG"

# 5. The checks before and after the start (bolt c, j-10).
config_refused() { # config_refused <case> <jq filter> <pattern>
  fresh
  printf '%s\n' "$2" >"$FAKE_DIR/config_jq"
  run claude/feature-a
  [ "$RC" != 0 ] && pass "$1 stops" || fail "$1 exit $RC" "$OUT"
  has "$1 says why" "$3" "$OUT"
  hasnt "$1 starts nothing" 'compose up -d' "$FAKE_LOG"
  occ_is "$1 occupancy: stopped" .state stopped
}
config_refused 5 '.services.slouchcat.environment.SLOUCHCAT_SANDBOX = "off"' 'SLOUCHCAT_SANDBOX=off, not on'
config_refused 5d '.services.slouchcat.environment.SLOUCHCAT_INSTANCE_NAME = "Test"' 'shows the name Test, not Dev'
config_refused 5e '.services.slouchcat.image = "ghcr.io/slouchcat/slouchcat:1.45.0"' 'shows the image ghcr.io/slouchcat/slouchcat:1.45.0'
# The updater of dev (concept 33): there, exactly the branch image, no channel, no manifest address,
# and nothing mounted but the Docker socket, the deploy folder and the two masks over it.
config_refused 5f 'del(.services.updater)' 'shows no updater service on dev'
config_refused 5f2 '.services.updater.image = "ghcr.io/slouchcat/slouchcat-updater:1.59.1"' 'shows the updater image ghcr.io/slouchcat/slouchcat-updater:1.59.1, not '
config_refused 5f3 '.services.updater.environment.SLOUCHCAT_UPDATE_CHANNEL = "stable"' 'update channel stable on dev'
for s in slouchcat updater; do
  config_refused "5f4 $s" ".services.$s.environment.SLOUCHCAT_UPDATE_MANIFEST_URL = \"https://example.test/m.json\"" 'shows a SLOUCHCAT_UPDATE_MANIFEST_URL on dev'
done
extra='mounts more into the updater than the Docker socket'
config_refused 5f5 '.services.updater.volumes += [{type: "bind", source: "/srv/media", target: "/media", read_only: true}]' "$extra"
config_refused 5f6 '.services.updater.volumes += [{type: "bind", source: "/srv/own", target: "/opt/slouchcat/deploy/config"}]' "$extra"
config_refused 5f7 '.services.updater.volumes[1].source = "/opt/slouchcat"' "$extra"
config_refused 5f8 '.services.updater.volumes_from = ["slouchcat"]' "$extra"
config_refused 5f9 'del(.services.updater.volumes[2])' 'does not hide config and cache of /opt/slouchcat/deploy from the updater'
config_refused 5g '.services.slouchcat.environment.SLOUCHCAT_UPDATE_CHANNEL = "candidate"' 'update channel candidate on dev'
# Since 1.45.1 compose.yaml passes the channel through as ${SLOUCHCAT_UPDATE_CHANNEL:-}: on dev,
# whose .env has none, the server sees an empty value. That is no channel.
fresh
printf '%s\n' '.services.slouchcat.environment.SLOUCHCAT_UPDATE_CHANNEL = ""' >"$FAKE_DIR/config_jq"
run claude/feature-a
[ "$RC" = 0 ] && pass "5j an empty update channel is no channel" || fail "5j exit $RC" "$OUT"
config_refused 5h '.services.slouchcat.volumes[0].read_only = false' '/media writable'
config_refused 5i '.services.slouchcat.volumes += [{type: "bind", source: "/srv/media/nas/x", target: "/media/nas/x"}]' 'mounts more below /media'
# Concept 32, K32-S-19: no writable /recordings, and production's recording folder (RECORDINGS_DIR
# in the .env the refresh copied from production) at no target writable: the folder, a folder in it
# or one above it. Read-only, or a folder beside it, is fine.
config_refused 5k '.services.slouchcat.volumes += [{type: "bind", source: "/srv/own", target: "/recordings"}]' \
  "mounts /recordings or production's recording folder writable"
rec_case() { # rec_case <case> <source> <read_only> <0|nonzero>
  fresh
  printf 'RECORDINGS_DIR="/srv/nas/recordings/"\n' >>"$D/.env"
  printf '.services.slouchcat.volumes += [{type: "bind", source: "%s", target: "/elsewhere", read_only: %s}]\n' "$2" "$3" >"$FAKE_DIR/config_jq"
  run claude/feature-a
  if [ "$4" = 0 ]; then
    [ "$RC" = 0 ] && pass "$1 source $2, read_only $3 starts" || fail "$1 exit $RC" "$OUT"
    has "$1 bolt (c) passes" 'bolt \(c\): .*no recording folder writable' "$OUT"
  else
    [ "$RC" != 0 ] && pass "$1 source $2, read_only $3 stops" || fail "$1 exit $RC" "$OUT"
    has "$1 says why" "mounts /recordings or production's recording folder writable" "$OUT"
    hasnt "$1 starts nothing" 'compose up -d' "$FAKE_LOG"
  fi
}
rec_case 5l /srv/nas/recordings false nonzero
rec_case 5m /srv/nas/recordings/accounts/x false nonzero
rec_case 5n /srv/nas false nonzero
rec_case 5o /srv/nas/recordings true 0
rec_case 5p /srv/nas/recordings-test false 0
# RECORDINGS_DIR is read as refresh.sh reads it (security review S-N3), and a value that is empty
# without its trailing slashes stops (S-N4): it would switch the comparison off.
rec_env_refused() { # rec_env_refused <case> <line> <reason>
  fresh
  printf '%s\n' "$2" >>"$D/.env"
  printf '.services.slouchcat.volumes += [{type: "bind", source: "/srv/nas", target: "/elsewhere"}]\n' >"$FAKE_DIR/config_jq"
  run claude/feature-a
  [ "$RC" != 0 ] && pass "$1 $2 stops" || fail "$1 exit $RC" "$OUT"
  has "$1 says why" "$3" "$OUT"
  hasnt "$1 starts nothing" 'compose up -d' "$FAKE_LOG"
}
rec_env_refused 5q 'RECORDINGS_DIR=/' 'names RECORDINGS_DIR=/: nothing is left after the trailing slashes'
rec_env_refused 5r 'RECORDINGS_DIR="//"' 'names RECORDINGS_DIR=//: nothing is left after the trailing slashes'
rec_env_refused 5s 'RECORDINGS_DIR="/srv/nas/recordings' 'the line RECORDINGS_DIR= in the .env of dev cannot be read safely'
rec_env_refused 5t 'RECORDINGS_DIR="/srv/nas/recordings" x' 'the line RECORDINGS_DIR= in the .env of dev cannot be read safely'
# ... a quoted value with a comment is read as the folder: production's folder below it stops.
rec_env_refused 5u 'RECORDINGS_DIR="/srv/nas" # production' "mounts /recordings or production's recording folder writable"
# Concept 33, section 11.1: the multicast companion comes along with production's COMPOSE_FILE. Its
# service, as deploy/compose.multicast.yaml resolves it, passes bolt (c), with a refresh and with
# --keep-data, and starts with the rest: up names no service.
companion_jq='.services.multicast = {image: .services.slouchcat.image, container_name: "slouchcat-multicast",
    command: ["multicast"], user: "1000:1000", network_mode: "host", read_only: true, cap_drop: ["ALL"],
    environment: {TZ: "Europe/Zurich", SLOUCHCAT_MULTICAST_INTERFACES: ""},
    volumes: [{type: "bind", source: "/opt/slouchcat/deploy/multicast", target: "/run/slouchcat-multicast"}]}
  | .services.slouchcat.depends_on = {multicast: {condition: "service_started", required: true}}
  | .services.slouchcat.volumes += [{type: "bind", source: "/opt/slouchcat/deploy/multicast", target: "/run/slouchcat-multicast"}]'
for c in "5v" "5w --keep-data"; do
  fresh
  sed -i 's/^COMPOSE_FILE=.*/COMPOSE_FILE=compose.yaml:compose.multicast.yaml:compose.env.yaml/' "$D/.env"
  printf 'RECORDINGS_DIR=/srv/recordings\n' >>"$D/.env"
  printf '%s\n' "$companion_jq" >"$FAKE_DIR/config_jq"
  cp "$work/occ-a.json" "$(OCC)"
  read -r -a words <<<"$c"
  run claude/feature-a "${words[@]:1}"
  [ "$RC" = 0 ] && pass "$c the multicast companion passes" || fail "$c exit $RC" "$OUT"
  has "$c bolt (c) passes" 'ok +bolt \(c\): ' "$OUT"
  has "$c starts the whole stack" '^docker compose up -d \(in ' "$FAKE_LOG"
  env_line "$c the companion stays in the list, the updater joins it" 'COMPOSE_FILE=compose.yaml:compose.multicast.yaml:compose.updater.yaml:compose.env.yaml'
done
# A second deployment with --keep-data: the list that names the updater already stays as Marco's
# switch left it, the old stack goes down with its old list, the updater's state stays, and a link
# at the name of a compose file is replaced, not followed.
for list in compose.yaml:compose.updater.yaml:compose.env.yaml compose.yaml:compose.multicast.yaml:compose.updater.yaml:compose.env.yaml; do
  fresh
  sed -i "s/^COMPOSE_FILE=.*/COMPOSE_FILE=\"$list\" # by hand/" "$D/.env"
  printf 'SLOUCHCAT_UPDATER_VERSION=old-0000000\nSLOUCHCAT_DEPLOY_DIR=/elsewhere\n' >>"$D/.env"
  mkdir "$D/updater"; echo '{"phase":"done"}' | tee "$D/updater/state.json" >"$D/updater/multicast.json"
  echo "outside" >"$FAKE_DIR/outside"; ln -s "$FAKE_DIR/outside" "$D/compose.updater.yaml"
  cp "$work/occ-a.json" "$(OCC)"
  run claude/feature-a --keep-data
  [ "$RC" = 0 ] && pass "5x $list deploys again" || fail "5x exit $RC" "$OUT"
  env_line "5x the list stays" "COMPOSE_FILE=$list"
  env_line "5x the updater's version" "SLOUCHCAT_UPDATER_VERSION=claude-feature-a-$short"
  env_line "5x the deploy folder" "SLOUCHCAT_DEPLOY_DIR=$D"
  has "5x the stack goes down with the updater in its list" "^down with COMPOSE_FILE=\"$list\"" "$FAKE_LOG"
  [ -e "$D/updater/multicast.json" ] && pass "5x the updater's state stays" || fail "5x the updater's state is gone"
  [ "$(cat "$FAKE_DIR/outside")" = outside ] && [ ! -L "$D/compose.updater.yaml" ] && cmp -s "$D/compose.updater.yaml" "$R/deploy/compose.updater.yaml" &&
    pass "5x a link is replaced, its target untouched" || fail "5x the link was followed or stays"
done
# A list the updater could not read, or one that does not end with the file of dev.
list_refused() { # list_refused <case> <value of COMPOSE_FILE> <reason>
  fresh
  sed -i "s#^COMPOSE_FILE=.*#COMPOSE_FILE=$2#" "$D/.env"
  run claude/feature-a
  [ "$RC" != 0 ] && pass "$1 COMPOSE_FILE=$2 stops" || fail "$1 exit $RC" "$OUT"
  has "$1 says why" "$3" "$OUT"
  hasnt "$1 starts nothing" 'compose up -d' "$FAKE_LOG"
  occ_is "$1 occupancy: stopped" .state stopped
}
list_refused 5y 'compose.env.yaml:compose.yaml' 'does not end with compose.env.yaml'
list_refused 5y2 '' 'does not end with compose.env.yaml'
list_refused 5y3 '../compose.yaml:compose.env.yaml' 'is no plain list of compose\*.yaml'
list_refused 5y4 '"compose.yaml:compose.env.yaml' 'the line COMPOSE_FILE= in the .env of dev cannot be read safely'
# The updater does not run steadily, or not at all: the stack goes down again.
for s in "restarting 3" "running 2" "exited 0"; do
  fresh
  echo "$s" >"$FAKE_DIR/updater_state"
  run claude/feature-a
  [ "$RC" != 0 ] && pass "5z updater $s stops" || fail "5z exit $RC" "$OUT"
  has "5z says why" "the updater of dev does not run steadily \(status ${s% *}, ${s#* } restarts\)" "$OUT"
  [ ! -e "$FAKE_DIR/up" ] && pass "5z the stack is stopped again" || fail "5z the stack still runs"
  occ_is "5z occupancy: stopped" .state stopped
done
# The updater of dev is at work: nothing is claimed, built or stopped. The phases are those of
# refresh.sh and of server/internal/updater.
busy_refused() { # busy_refused <case> <file> <content> <reason>
  fresh
  cp "$work/occ-a.json" "$(OCC)"
  mkdir "$D/updater"; printf '%s\n' "$3" >"$D/updater/$2"
  run claude/feature-a --keep-data
  [ "$RC" != 0 ] && pass "$1 $2 $3 stops" || fail "$1 exit $RC" "$OUT"
  has "$1 says why" "$4" "$OUT"
  cmp -s "$work/occ-a.json" "$(OCC)" && pass "$1 the occupancy is unchanged" || fail "$1 the occupancy changed" "$(OCC)"
  hasnt "$1 no guard, build, refresh, stop or claim" '^go |^docker |--no-start|flock' "$FAKE_LOG"
}
phases() { sed -n "s/^$1=\" \(.*\) \"\$/\1/p" "$2"; }
for v in RUNNING_PHASES COMPANION_PHASES; do
  [ -n "$(phases "$v" "$script")" ] && [ "$(phases "$v" "$script")" = "$(phases "$v" "$here/refresh.sh")" ] &&
    pass "5B $v as in refresh.sh" || fail "5B $v differs from refresh.sh"
done
for ph in $(phases RUNNING_PHASES "$script"); do
  busy_refused 5B state.json "{\"phase\":\"$ph\"}" 'the updater of dev is installing or taking an install back'
done
busy_refused 5B2 state.json '{"phase":"failed","rollingBack":true}' 'the updater of dev is installing or taking an install back'
for ph in $(phases COMPANION_PHASES "$script"); do
  busy_refused 5B3 multicast.json "{\"phase\":\"$ph\"}" "is switching the multicast companion \(updater/multicast.json, phase $ph\)"
done
busy_refused 5B4 multicast.json '{"phase":' 'updater/multicast.json on dev does not parse'
fresh
mkdir "$D/updater"; ln -s ../.env "$D/updater/state.json"
run claude/feature-a
[ "$RC" != 0 ] && [ ! -e "$(OCC)" ] && pass "5B5 a link as state file stops" || fail "5B5 exit $RC" "$OUT"
has "5B5 says why" 'cannot read updater/state.json on dev as a regular file' "$OUT"
# ... and an order that began while the images were built: dev keeps running as it was.
fresh
cp "$work/occ-a.json" "$(OCC)"
touch "$FAKE_DIR/switch_during_build" "$FAKE_DIR/up"
run claude/feature-a --keep-data
[ "$RC" != 0 ] && pass "5C an order during the build stops" || fail "5C exit $RC" "$OUT"
[ -e "$FAKE_DIR/up" ] && pass "5C the stack of dev still runs" || fail "5C the stack was stopped"
cmp -s "$work/occ-a.json" "$(OCC)" && pass "5C the occupancy is given back" || fail "5C occupancy" "$(OCC)"
has "5C says dev was not touched" 'Dev was not touched' "$OUT"
# A commit without a file the updater needs: refused before anything on dev is even read.
for f in Dockerfile.updater compose.updater.yaml compose.multicast.yaml; do
  fresh
  run "claude/without-$f"
  [ "$RC" != 0 ] && pass "5D a commit without $f stops" || fail "5D exit $RC" "$OUT"
  has "5D says why" "has no regular file deploy/$f, which the updater of dev needs" "$OUT"
  [ ! -s "$FAKE_LOG" ] && pass "5D runs nothing" || fail "5D called something" "$FAKE_LOG"
done
fresh
touch "$FAKE_DIR/health_off"
run claude/feature-a
[ "$RC" != 0 ] && pass "5b health without sandbox stops" || fail "5b exit $RC" "$OUT"
[ ! -e "$FAKE_DIR/up" ] && pass "5b the stack is stopped again" || fail "5b the stack still runs"
occ_is "5b occupancy says stopped" .state stopped
occ_is "5b and why" .reason "dev reports sandbox false, not true"
has "5b says the stack is down" 'The stack of dev is down' "$OUT"
fresh
touch "$FAKE_DIR/refresh_fails"
run claude/feature-a
[ "$RC" != 0 ] && pass "5c a failed refresh stops" || fail "5c exit $RC" "$OUT"
hasnt "5c starts nothing" 'compose up -d' "$FAKE_LOG"
occ_is "5c occupancy says stopped" .state stopped
fresh
cp "$work/occ-a.json" "$(OCC)"
touch "$FAKE_DIR/build_fails"
run claude/feature-b --replace
[ "$RC" != 0 ] && pass "5j a failed build stops" || fail "5j exit $RC" "$OUT"
hasnt "5j no refresh" '--no-start' "$FAKE_LOG"
cmp -s "$work/occ-a.json" "$(OCC)" && pass "5j dev untouched: the occupancy is given back" || fail "5j occupancy" "$(OCC)"
[ -z "$(ls -A "$FAKE_DIR/root")" ] && pass "5j the build folder is gone" || fail "5j build folder left"
fresh
cp "$work/occ-a.json" "$(OCC)"
cp "$D/.env" "$work/env-before"
touch "$FAKE_DIR/updater_build_fails"
run claude/feature-b --replace
[ "$RC" != 0 ] && pass "5j2 a failed build of the updater stops" || fail "5j2 exit $RC" "$OUT"
hasnt "5j2 no refresh, no stop" '--no-start|compose down' "$FAKE_LOG"
cmp -s "$work/occ-a.json" "$(OCC)" && cmp -s "$work/env-before" "$D/.env" && [ ! -e "$D/compose.updater.yaml" ] &&
  pass "5j2 dev untouched" || fail "5j2 dev changed" "$(OCC)"
[ -z "$(ls -A "$FAKE_DIR/root")" ] && pass "5j2 the build folder is gone" || fail "5j2 build folder left"

# 6. Tags never read as a release; a bare commit; --dry-run runs nothing; --help.
fresh
run 1.2.3-hotfix --dry-run
has "6 a branch named like a version gets a prefix" "slouchcat:b-1.2.3-hotfix-$short" "$OUT"
fresh
run "$sha" --dry-run
has "6b a bare commit" "branch commit:[0-9a-f]{40}, image ghcr.io/slouchcat/slouchcat:commit-$short" "$OUT"
[ ! -s "$FAKE_LOG" ] && pass "6c --dry-run runs nothing" || fail "6c dry run called something" "$FAKE_LOG"
run claude/next --replace --keep-data --dry-run
has "6f the dry run names the rule of --keep-data" 'descends from the commit running on dev; checked in step 2' "$OUT"
[ ! -s "$FAKE_LOG" ] && pass "6f and runs nothing" || fail "6f dry run called something" "$FAKE_LOG"
run no-such-branch
[ "$RC" != 0 ] && pass "6d an unknown ref" || fail "6d exit $RC"
run --help
[ "$RC" = 0 ] && grep -q '^  --keep-data ' "$OUT" && pass "6e --help prints the options" || fail "6e --help" "$OUT"

# 7. CT 192 is not dev: nothing changes (H-3).
fresh
sed -i 's/"Dev"/"Test"/' "$D/compose.env.yaml"
run claude/feature-a
[ "$RC" != 0 ] && pass "7 a CT 192 that is not dev stops" || fail "7 exit $RC" "$OUT"
has "7 says why" 'CT 192 is not dev as this script knows it' "$OUT"
[ ! -e "$(OCC)" ] && pass "7 claims nothing" || fail "7 occupancy written"
hasnt "7 runs no guard" '^go ' "$FAKE_LOG"
channel "7"
fresh
printf '      SLOUCHCAT_UPDATE_CHANNEL: "candidate"\n' >>"$D/compose.env.yaml"
run claude/feature-a
[ "$RC" != 0 ] && pass "7b a dev with an update channel stops" || fail "7b exit $RC" "$OUT"

# 8. A pending deployment of another run, and a stopped dev.
fresh
jq -c '.state = "pending" | .branch = "claude/feature-b"' "$work/occ-a.json" >"$(OCC)"
run claude/feature-a
[ "$RC" != 0 ] && pass "8 a pending deployment stops another one" || fail "8 exit $RC" "$OUT"
has "8 says how to go on" 'under way \(or died\) .*give --replace' "$OUT"
hasnt "8 runs no guard" '^go ' "$FAKE_LOG"
fresh
jq -c '.state = "stopped" | .branch = "claude/feature-b"' "$work/occ-a.json" >"$(OCC)"
run claude/feature-a
[ "$RC" = 0 ] && pass "8b a stopped dev takes another branch without --replace" || fail "8b exit $RC" "$OUT"
fresh
touch "$FAKE_DIR/occ_race"
run claude/feature-a
[ "$RC" != 0 ] && pass "8c the occupancy changes during the claim" || fail "8c exit $RC" "$OUT"
has "8c says so" 'changed while this run looked at it' "$OUT"
hasnt "8c runs no guard" '^go ' "$FAKE_LOG"

# 9. The output pipe closes while dev starts (a dropped connection): the clean-up still stops
#    the stack and writes the occupancy (J-4).
fresh
touch "$FAKE_DIR/kill_reader_on_up" "$FAKE_DIR/health_off"
run_pipe claude/feature-a
[ "$RC" != 0 ] && pass "9 a dropped connection, then a bad health answer" || fail "9 exit $RC"
[ ! -e "$FAKE_DIR/up" ] && pass "9 the stack is down although nobody reads the output" || fail "9 the stack still runs"
occ_is "9 occupancy says stopped" .state stopped

# 10. A second signal during the clean-up does not cut it short (J-4).
fresh
touch "$FAKE_DIR/health_off" "$FAKE_DIR/term_on_down"
run claude/feature-a
[ "$RC" != 0 ] && pass "10 a signal while the stack is stopped again" || fail "10 exit $RC" "$OUT"
occ_is "10 occupancy still written" .state stopped

# 11. A tool missing on the development machine (J-2).
fresh
mkdir -p "$work/nojq"
for t in git ssh tar dirname cat; do ln -sf "$(command -v "$t")" "$work/nojq/$t"; done
OUT=$work/out-$n RC=0
PATH=$work/nojq "$BASH" "$script" claude/feature-a >"$OUT" 2>&1 || RC=$?
[ "$RC" != 0 ] && pass "11 jq missing stops" || fail "11 exit $RC" "$OUT"
has "11 names jq and the remedy" 'this machine has no jq: apt install jq' "$OUT"
[ ! -s "$FAKE_LOG" ] && pass "11 runs nothing" || fail "11 called something" "$FAKE_LOG"
# ... and Go, checked with the others before dev is claimed (N-10).
fresh
mkdir -p "$work/nogo"
# The fakes without go, then the system's tools without go: everything the run uses up to the
# claim of dev is there, only go is missing. The system directories are linked entry by entry into
# a folder of their own, because a machine may have /usr/bin/go (the CI runners do).
# SLOUCHCAT_DEV_DEPLOY_TEST_SYSDIRS names other directories, for a check of this case itself.
for t in "$work/bin/"*; do [ "${t##*/}" = go ] || ln -sf "$t" "$work/nogo/${t##*/}"; done
mkdir -p "$work/sys"
IFS=: read -r -a sysdirs <<<"${SLOUCHCAT_DEV_DEPLOY_TEST_SYSDIRS:-/usr/bin:/bin}"
for d in "${sysdirs[@]}"; do
  [ -d "$d" ] || continue
  find "$d/" -mindepth 1 -maxdepth 1 ! -name go ! -name gofmt -exec ln -sf -t "$work/sys" {} +
done
[ ! -e "$work/sys/go" ] && pass "11b the tools of the case hold no go" || fail "11b go among the tools"
OUT=$work/out-$n RC=0
PATH=$work/nogo:$work/sys "$BASH" "$script" claude/feature-a >"$OUT" 2>&1 || RC=$?
[ "$RC" != 0 ] && pass "11b go missing stops" || fail "11b exit $RC" "$OUT"
has "11b names go and the remedy" 'this machine has no go: the Go of server/go.mod on PATH' "$OUT"
[ ! -s "$FAKE_LOG" ] && pass "11b runs nothing, claims nothing" || fail "11b called something" "$FAKE_LOG"

# 12. Bolt (b) in step 6 (N-4): the refresh left no marker; nothing starts.
fresh
touch "$FAKE_DIR/refresh_no_marker"
run claude/feature-a
[ "$RC" != 0 ] && pass "12 no marker after the refresh stops" || fail "12 exit $RC" "$OUT"
has "12 names bolt (b)" 'FAIL +bolt \(b\): dev has no config/sandbox-required; nothing started' "$OUT"
hasnt "12 starts nothing" 'compose up -d' "$FAKE_LOG"
hasnt "12 does not even ask compose" 'compose config' "$FAKE_LOG"
occ_is "12 occupancy: stopped" .state stopped

if [ "$failures" -gt 0 ]; then
  echo "dev-deploy.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "dev-deploy.test.sh: all cases passed"
