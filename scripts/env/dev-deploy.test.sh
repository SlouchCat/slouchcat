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
printf 'testdata/media/\n' >"$R/.gitignore"
git -C "$R" init -q -b main
git -C "$R" -c user.name=Test -c user.email=t@example.test add -A
git -C "$R" -c user.name=Test -c user.email=t@example.test commit -qm init
# A branch from before stage H of live TV: its commit has no compose.live-hostnet.yaml.
git -C "$R" branch claude/old-base
cp "$here/../../deploy/compose.live-hostnet.yaml" "$R/deploy/"
git -C "$R" -c user.name=Test -c user.email=t@example.test add deploy/compose.live-hostnet.yaml
git -C "$R" -c user.name=Test -c user.email=t@example.test commit -qm hostnet
git -C "$R" branch claude/feature-a
git -C "$R" branch claude/feature-b
git -C "$R" branch 1.2.3-hotfix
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
# Knobs: refresh_fails, refresh_no_marker (the refresh leaves no config/sandbox-required),
# refresh_no_env_last (the refresh leaves compose.env.yaml not last in COMPOSE_FILE), occ_race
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
      # Like refresh.sh: the version and COMPOSE_FILE come anew from production.
      sed -i 's/^SLOUCHCAT_VERSION=.*/SLOUCHCAT_VERSION=1.45.0/; s/^COMPOSE_FILE=.*/COMPOSE_FILE=compose.yaml:compose.env.yaml/' "$FAKE_DIR/deploy/.env"
      mkdir -p "$FAKE_DIR/deploy/config"; touch "$FAKE_DIR/deploy/config/sandbox-required"
      [ ! -e "$FAKE_DIR/refresh_no_marker" ] || rm -f "$FAKE_DIR/deploy/config/sandbox-required"
      [ ! -e "$FAKE_DIR/refresh_no_env_last" ] || sed -i 's/^COMPOSE_FILE=.*/COMPOSE_FILE=compose.env.yaml:compose.yaml/' "$FAKE_DIR/deploy/.env"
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
# The docker of dev. Knobs: build_fails, config_jq, term_on_down, kill_reader_on_up. Its compose
# config follows COMPOSE_FILE of dev's .env: with compose.live-hostnet.yaml (and the file there)
# network mode host without ports, otherwise the bridge network with 8096.
cat >"$work/inner/docker" <<'EOF'
#!/usr/bin/env bash
printf 'docker %s (in %s)\n' "$*" "${PWD#"$FAKE_DIR"}" >>"$FAKE_LOG"
envval() { awk -v k="$1" 'index($0, k "=") == 1 { v = substr($0, length(k) + 2) } END { print v }' "$FAKE_DIR/deploy/.env"; }
case "$1 $2" in
  "compose config")
    filter='.'; [ ! -e "$FAKE_DIR/config_jq" ] || filter=$(cat "$FAKE_DIR/config_jq")
    hn=false
    case ":$(envval COMPOSE_FILE):" in *:compose.live-hostnet.yaml:*) [ ! -f "$FAKE_DIR/deploy/compose.live-hostnet.yaml" ] || hn=true ;; esac
    jq -n --arg v "$(envval SLOUCHCAT_VERSION)" --argjson hn "$hn" '{name: "slouchcat", services: {slouchcat: {image: ("ghcr.io/slouchcat/slouchcat:" + $v),
      environment: {SLOUCHCAT_SANDBOX: "on", SLOUCHCAT_INSTANCE_NAME: "Dev"},
      volumes: [{type: "bind", source: "/srv/media", target: "/media", read_only: true}]}}}
      | if $hn then .services.slouchcat.network_mode = "host" | .services.slouchcat.environment.SLOUCHCAT_LIVE_NETWORK = "host"
        else .services.slouchcat.ports = [{target: 8096, published: "8096", protocol: "tcp"}] end' | jq "$filter" ;;
  "compose up")
    touch "$FAKE_DIR/up"
    if [ -e "$FAKE_DIR/kill_reader_on_up" ]; then
      pid=$(cat "$FAKE_DIR/reader.pid"); kill "$pid"
      while [ -e "/proc/$pid" ] && [ "$(awk '{print $3}' "/proc/$pid/stat" 2>/dev/null)" != Z ]; do sleep 0.05; done
    fi ;;
  "compose down")
    rm -f "$FAKE_DIR/up"
    # TERM, not INT: a job started with & ignores SIGINT, and the run of the test is one.
    if [ -e "$FAKE_DIR/term_on_down" ]; then kill -TERM "$(cat "$FAKE_DIR/deploy.pid")"; sleep 0.2; fi ;;
  "build "*) [ ! -e "$FAKE_DIR/build_fails" ] ;;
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
  printf 'services: {}\n' >"$D/compose.yaml"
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
order=$(grep -oE 'compose.env.yaml$|flock|^go test|^docker build|--no-start|SLOUCHCAT_VERSION=|COMPOSE_FILE=|^docker compose config|^docker compose up -d' "$FAKE_LOG" | uniq | tr '\n' ';')
[ "$order" = "compose.env.yaml;flock;go test;docker build;--no-start;SLOUCHCAT_VERSION=;COMPOSE_FILE=;docker compose config;docker compose up -d;flock;" ] &&
  pass "1 order: dev?, claim, guards, build, refresh, image, live network, check, start, occupancy" || fail "1 order: $order"
has "1 healthz checked" 'ok +healthz: version claude-feature-a-[0-9a-f]+, sandbox true, name Dev' "$OUT"
grep -q "^SLOUCHCAT_VERSION=claude-feature-a-$short$" "$D/.env" && pass "1 the .env of dev names the tag" || fail "1 .env of dev" "$D/.env"
# Live TV network (ADR 0051): the commit has compose.live-hostnet.yaml, so host by default; the
# refresh wrote COMPOSE_FILE anew without it, the deployment puts it back before compose.env.yaml.
has "1 names the live TV network" 'ok +live TV network: host \(the commit' "$OUT"
grep -qx 'COMPOSE_FILE=compose.yaml:compose.live-hostnet.yaml:compose.env.yaml' "$D/.env" &&
  pass "1 COMPOSE_FILE names the host network right before compose.env.yaml, after the refresh" || fail "1 COMPOSE_FILE" "$D/.env"
[ "$(grep -c '^COMPOSE_FILE=' "$D/.env")" = 1 ] && pass "1 one COMPOSE_FILE line" || fail "1 COMPOSE_FILE lines" "$D/.env"
cmp -s "$D/compose.live-hostnet.yaml" "$R/deploy/compose.live-hostnet.yaml" &&
  [ "$(stat -c %a "$D/compose.live-hostnet.yaml")" = 640 ] &&
  pass "1 the commit's compose.live-hostnet.yaml is on dev, mode of compose.yaml" || fail "1 compose.live-hostnet.yaml on dev"
has "1 bolt (c) checks the network" 'ok +bolt \(c\): .*network host$' "$OUT"
[ -z "$(find "$D" -maxdepth 1 -name '*.deploy*')" ] && pass "1 no temporary files left" || fail "1 temporary files left in the deploy folder"
grep -q '^SECRET=abc$' "$D/.env" && [ "$(stat -c %a "$D/.env")" = 600 ] && pass "1 the rest of .env and its mode stay" || fail "1 .env changed otherwise"
occ_is "1 occupancy running" .state running
occ_is "1 occupancy names the branch" .branch claude/feature-a
occ_is "1 occupancy names who" .who tester
has "1 an older branch image goes" "docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-a-0000000" "$FAKE_LOG"
has "1 and the second one too (ssh does not swallow the loop)" "docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-b-1111111" "$FAKE_LOG"
hasnt "1 a release image stays" 'docker rmi ghcr.io/slouchcat/slouchcat:1\.45\.0' "$FAKE_LOG"
hasnt "1 the running image stays" "docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-a-$short" "$FAKE_LOG"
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

# 4. --keep-data: no refresh for the same running branch, refused for another or a stopped one.
fresh
cp "$work/occ-a.json" "$(OCC)"
run claude/feature-a --keep-data
[ "$RC" = 0 ] && pass "4 --keep-data for the same branch" || fail "4 exit $RC" "$OUT"
hasnt "4 no refresh" 'dev --no-start' "$FAKE_LOG"
grep -qx 'COMPOSE_FILE=compose.yaml:compose.live-hostnet.yaml:compose.env.yaml' "$D/.env" &&
  pass "4 the host network is in COMPOSE_FILE without a refresh" || fail "4 COMPOSE_FILE" "$D/.env"
# Once more with --keep-data: still named once (idempotent).
run claude/feature-a --keep-data
[ "$RC" = 0 ] && grep -qx 'COMPOSE_FILE=compose.yaml:compose.live-hostnet.yaml:compose.env.yaml' "$D/.env" &&
  pass "4 a second --keep-data names it once" || fail "4 second --keep-data: exit $RC" "$D/.env"
fresh
cp "$work/occ-a.json" "$(OCC)"
run claude/feature-b --replace --keep-data
[ "$RC" != 0 ] && pass "4b --keep-data for another branch is refused" || fail "4b exit $RC" "$OUT"
fresh
jq -c '.state = "stopped"' "$work/occ-a.json" >"$(OCC)"
run claude/feature-a --keep-data
[ "$RC" != 0 ] && pass "4c --keep-data after a failed deployment is refused" || fail "4c exit $RC" "$OUT"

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
config_refused 5f '.services.updater = {image: "x"}' 'shows an updater service on dev'
config_refused 5g '.services.slouchcat.environment.SLOUCHCAT_UPDATE_CHANNEL = "candidate"' 'update channel candidate on dev'
# Since 1.45.1 compose.yaml passes the channel through as ${SLOUCHCAT_UPDATE_CHANNEL:-}: on dev,
# whose .env has none, the server sees an empty value. That is no channel.
fresh
printf '%s\n' '.services.slouchcat.environment.SLOUCHCAT_UPDATE_CHANNEL = ""' >"$FAKE_DIR/config_jq"
run claude/feature-a
[ "$RC" = 0 ] && pass "5j an empty update channel is no channel" || fail "5j exit $RC" "$OUT"
config_refused 5h '.services.slouchcat.volumes[0].read_only = false' '/media writable'
config_refused 5i '.services.slouchcat.volumes += [{type: "bind", source: "/srv/media/nas/x", target: "/media/nas/x"}]' 'mounts more below /media'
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

# 6. Tags never read as a release; a bare commit; --dry-run runs nothing; --help.
fresh
run 1.2.3-hotfix --dry-run
has "6 a branch named like a version gets a prefix" "slouchcat:b-1.2.3-hotfix-$short" "$OUT"
fresh
run "$sha" --dry-run
has "6b a bare commit" "branch commit:[0-9a-f]{40}, image ghcr.io/slouchcat/slouchcat:commit-$short" "$OUT"
[ ! -s "$FAKE_LOG" ] && pass "6c --dry-run runs nothing" || fail "6c dry run called something" "$FAKE_LOG"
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

# 13. The live TV network (concept 28 stage H, ADR 0051): explicit choice, bolt (c) checks it.
fresh
cp "$work/occ-a.json" "$(OCC)"
run claude/feature-a --live-network bridge
[ "$RC" = 0 ] && pass "13 --live-network bridge deploys" || fail "13 exit $RC" "$OUT"
grep -qx 'COMPOSE_FILE=compose.yaml:compose.env.yaml' "$D/.env" && [ ! -e "$D/compose.live-hostnet.yaml" ] &&
  pass "13 no host network: not in COMPOSE_FILE, no file" || fail "13 COMPOSE_FILE" "$D/.env"
has "13 bolt (c) checks the bridge network" 'ok +bolt \(c\): .*network bridge$' "$OUT"
# From host back to bridge with --keep-data: the name and the file go.
run claude/feature-a --keep-data
run claude/feature-a --keep-data --live-network bridge
[ "$RC" = 0 ] && grep -qx 'COMPOSE_FILE=compose.yaml:compose.env.yaml' "$D/.env" && [ ! -e "$D/compose.live-hostnet.yaml" ] &&
  pass "13b host back to bridge with --keep-data" || fail "13b exit $RC" "$D/.env"
fresh
run claude/old-base
[ "$RC" = 0 ] && pass "13c a commit without compose.live-hostnet.yaml deploys" || fail "13c exit $RC" "$OUT"
has "13c and stays in the bridge network" 'ok +live TV network: bridge' "$OUT"
grep -qx 'COMPOSE_FILE=compose.yaml:compose.env.yaml' "$D/.env" && pass "13c COMPOSE_FILE without it" || fail "13c COMPOSE_FILE" "$D/.env"
fresh
run claude/old-base --live-network host
[ "$RC" != 0 ] && pass "13d --live-network host without the file in the commit stops" || fail "13d exit $RC" "$OUT"
has "13d says why" 'has no deploy/compose.live-hostnet.yaml' "$OUT"
[ ! -s "$FAKE_LOG" ] && pass "13d before anything reaches dev" || fail "13d called something" "$FAKE_LOG"
fresh
run claude/feature-a --live-network
[ "$RC" = 2 ] && pass "13e --live-network without a value is a usage error" || fail "13e exit $RC" "$OUT"
run claude/feature-a --live-network own
[ "$RC" = 2 ] && pass "13e --live-network own is a usage error" || fail "13e own: exit $RC" "$OUT"
fresh
run claude/feature-a --dry-run
has "13f the dry run names the live TV network" 'live TV network host \(copy deploy/compose.live-hostnet.yaml' "$OUT"
# Bolt (c) for the network: what docker compose config shows must be what the run chose.
config_refused 13g '.services.slouchcat.ports = [{target: 8096, published: "8096"}]' 'published ports in network mode host'
config_refused 13h '.services.caddy = {image: "caddy"}' 'another service beside slouchcat in network mode host'
config_refused 13i 'del(.services.slouchcat.network_mode)' 'network mode bridge and SLOUCHCAT_LIVE_NETWORK host, not host'
config_refused 13j '.services.slouchcat.environment.SLOUCHCAT_LIVE_NETWORK = ""' 'network mode host and SLOUCHCAT_LIVE_NETWORK none, not host'
fresh
printf '%s\n' '.services.slouchcat.network_mode = "host"' >"$FAKE_DIR/config_jq"
run claude/feature-a --live-network bridge
[ "$RC" != 0 ] && pass "13k bridge chosen, host shown: stops" || fail "13k exit $RC" "$OUT"
has "13k says why" 'network mode host and SLOUCHCAT_LIVE_NETWORK none, not the bridge network' "$OUT"
hasnt "13k starts nothing" 'compose up -d' "$FAKE_LOG"
# A COMPOSE_FILE without compose.env.yaml last (bolt (a)) is never rewritten.
fresh
touch "$FAKE_DIR/refresh_no_env_last"
run claude/feature-a
[ "$RC" != 0 ] && pass "13l COMPOSE_FILE without compose.env.yaml last stops" || fail "13l exit $RC" "$OUT"
has "13l says why" 'could not put compose.live-hostnet.yaml' "$OUT"
hasnt "13l starts nothing" 'compose up -d' "$FAKE_LOG"
[ ! -e "$D/compose.live-hostnet.yaml" ] && pass "13l no file written" || fail "13l file written"

if [ "$failures" -gt 0 ]; then
  echo "dev-deploy.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "dev-deploy.test.sh: all cases passed"
