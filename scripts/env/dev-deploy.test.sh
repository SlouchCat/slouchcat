#!/usr/bin/env bash
# Self-test of scripts/env/dev-deploy.sh (task ci:workflows): a throwaway git repository, fakes
# for ssh and go on PATH that record every call. Nothing touches a real host.
# pass always succeeds, so `[ ... ] && pass || fail` is an if-then-else here.
# shellcheck disable=SC2015
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# The repository: two branches, the scripts under test, generated test media beside it.
R=$work/repo
mkdir -p "$R/scripts/env" "$R/server" "$R/deploy" "$R/testdata/media/Movies" "$R/testdata/media/Podcasts"
cp "$here/dev-deploy.sh" "$here/refresh.sh" "$R/scripts/env/"
echo "package main" >"$R/server/main.go"
echo "FROM scratch" >"$R/deploy/Dockerfile"
printf 'testdata/media/\n' >"$R/.gitignore"
git -C "$R" init -q -b main
git -C "$R" -c user.name=Test -c user.email=t@example.test add -A
git -C "$R" -c user.name=Test -c user.email=t@example.test commit -qm init
git -C "$R" branch claude/feature-a
git -C "$R" branch claude/feature-b
git -C "$R" branch 1.2.3-hotfix
script=$R/scripts/env/dev-deploy.sh

mkdir -p "$work/bin"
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
cat >"$work/bin/ssh" <<'EOF'
#!/usr/bin/env bash
# ssh [-o opt]... <host> <command...>, answered from $FAKE_DIR.
while [ "$1" = -o ]; do shift 2; done
host=$1; shift
cmd="$*"
printf 'ssh %s %s\n' "$host" "$cmd" >>"$FAKE_LOG"
version() { cat "$FAKE_DIR/dev_version" 2>/dev/null || echo 1.45.0; }
case "$host:$cmd" in
  root@pve:"bash -s -- dev --no-start"*)
    head -1 >"$FAKE_DIR/refresh_stdin"; cat >/dev/null
    [ ! -e "$FAKE_DIR/refresh_fails" ] || exit 1
    echo 1.45.0 >"$FAKE_DIR/dev_version"; touch "$FAKE_DIR/marker" ;;
  root@dev:"cat /opt/slouchcat/deploy/dev-occupancy.json 2>/dev/null || true") cat "$FAKE_DIR/occupancy.json" 2>/dev/null || true ;;
  root@dev:"rm -rf /root/build-"*" && mkdir -p "*) cat >/dev/null ;;
  root@dev:"rm -rf /root/build-"*) ;;
  root@dev:"docker build "*) [ ! -e "$FAKE_DIR/build_fails" ] ;;
  root@dev:"bash -s -- "*) cat >/dev/null; echo "${cmd#bash -s -- }" >"$FAKE_DIR/dev_version" ;;
  root@dev:"test -e /opt/slouchcat/deploy/config/sandbox-required") [ -e "$FAKE_DIR/marker" ] ;;
  root@dev:"cd /opt/slouchcat/deploy && docker compose config --format json")
    s=on; [ ! -e "$FAKE_DIR/config_off" ] || s=off
    jq -n --arg v "$(version)" --arg s "$s" '{services: {slouchcat: {image: ("ghcr.io/slouchcat/slouchcat:" + $v),
      environment: {SLOUCHCAT_SANDBOX: $s, SLOUCHCAT_INSTANCE_NAME: "Dev"},
      volumes: [{type: "bind", source: "/srv/media", target: "/media", read_only: true}]}}}' ;;
  root@dev:"cd /opt/slouchcat/deploy && docker compose up -d") touch "$FAKE_DIR/up" ;;
  root@dev:"cd /opt/slouchcat/deploy && docker compose down") rm -f "$FAKE_DIR/up" ;;
  root@dev:"curl -fsS --max-time 10 http://127.0.0.1:8096/api/v1/healthz")
    [ -e "$FAKE_DIR/up" ] || exit 7
    s=true; [ ! -e "$FAKE_DIR/health_off" ] || s=false
    jq -nc --arg v "$(version)" --argjson s "$s" '{version: $v, sandbox: $s, instanceName: "Dev"}' ;;
  root@dev:"cat >/opt/slouchcat/deploy/dev-occupancy.json.tmp && mv -f "*) cat >"$FAKE_DIR/occupancy.json" ;;
  root@dev:"docker images ghcr.io/slouchcat/slouchcat --format '{{.Tag}}'") printf '1.45.0\nclaude-feature-a-0000000\n%s\n' "$(version)" ;;
  root@dev:"docker rmi "*) ;;
  *) echo "fake ssh: unexpected $host $cmd" >&2; exit 90 ;;
esac
EOF
chmod +x "$work/bin/"*
export PATH="$work/bin:$PATH" SLOUCHCAT_PVE_HOST=root@pve SLOUCHCAT_DEV_CT=root@dev SLOUCHCAT_DEV_WHO=tester
export SLOUCHCAT_DEV_HEALTH_TIMEOUT=1 SLOUCHCAT_DEV_HEALTH_INTERVAL=0 TMPDIR=$work

pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; [ -z "${2:-}" ] || sed 's/^/  /' "$2"; failures=$((failures + 1)); }
n=0
fresh() { n=$((n + 1)); export FAKE_DIR=$work/fake-$n FAKE_LOG=$work/calls-$n.log; mkdir -p "$FAKE_DIR"; : >"$FAKE_LOG"; }
run() { OUT=$work/out-$n; RC=0; bash "$script" "$@" >"$OUT" 2>&1 || RC=$?; }
has() { grep -qE -- "$2" "$3" && pass "$1" || fail "$1: '$2' expected" "$3"; }
hasnt() { grep -qE -- "$2" "$3" && fail "$1: '$2' not expected" "$3" || pass "$1"; }
short=$(git -C "$R" rev-parse --short=7 HEAD)

# 1. A first deployment: guards, build, refresh without start, branch image, checks, occupancy.
fresh
run claude/feature-a
[ "$RC" = 0 ] && pass "1 deploys" || fail "1 exit $RC" "$OUT"
has "1 the tag is slug and short sha" "image ghcr.io/slouchcat/slouchcat:claude-feature-a-$short" "$OUT"
has "1 the guards run in the export with the test media" "^go test ./\.\.\. -run \^TestSandbox -count=1 -v \(in .*/server\)$" "$FAKE_LOG"
has "1 VERSION is the tag" "docker build .* --build-arg VERSION=claude-feature-a-$short -t ghcr.io/slouchcat/slouchcat:claude-feature-a-$short" "$FAKE_LOG"
has "1 the refresh runs without start" '^ssh root@pve bash -s -- dev --no-start$' "$FAKE_LOG"
grep -q '^#!/usr/bin/env bash' "$FAKE_DIR/refresh_stdin" && pass "1 refresh.sh is piped to the host" || fail "1 refresh.sh not piped"
order=$(grep -oE 'go test|docker build|--no-start|bash -s -- claude|compose config|compose up -d' "$FAKE_LOG" | tr '\n' ';')
[ "$order" = "go test;docker build;--no-start;bash -s -- claude;compose config;compose up -d;" ] &&
  pass "1 order: guards, build, refresh, image, check, start" || fail "1 order: $order"
has "1 healthz checked" 'ok +healthz: version claude-feature-a-[0-9a-f]+, sandbox true, name Dev' "$OUT"
[ "$(jq -r .branch "$FAKE_DIR/occupancy.json")" = claude/feature-a ] && pass "1 occupancy written" || fail "1 occupancy" "$FAKE_DIR/occupancy.json"
[ "$(jq -r .who "$FAKE_DIR/occupancy.json")" = tester ] && pass "1 occupancy names who" || fail "1 who"
has "1 an older branch image goes" '^ssh root@dev docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-a-0000000$' "$FAKE_LOG"
hasnt "1 a release image stays" 'docker rmi ghcr.io/slouchcat/slouchcat:1\.45\.0' "$FAKE_LOG"
hasnt "1 the running image stays" "docker rmi ghcr.io/slouchcat/slouchcat:claude-feature-a-$short" "$FAKE_LOG"

# 2. A second branch needs --replace; nothing is built without it.
cp "$FAKE_DIR/occupancy.json" "$work/occ-a.json"
fresh
cp "$work/occ-a.json" "$FAKE_DIR/occupancy.json"
run claude/feature-b
[ "$RC" != 0 ] && pass "2 another branch without --replace stops" || fail "2 exit $RC" "$OUT"
has "2 names the branch on dev" 'dev shows another branch \(claude/feature-a\); give --replace' "$OUT"
hasnt "2 builds nothing" 'docker build' "$FAKE_LOG"
fresh
cp "$work/occ-a.json" "$FAKE_DIR/occupancy.json"
run claude/feature-b --replace
[ "$RC" = 0 ] && pass "2b --replace takes it over" || fail "2b exit $RC" "$OUT"

# 3. A red guard: nothing is built or deployed; a missing guard counts as red.
fresh
touch "$FAKE_DIR/go_red"
run claude/feature-a
[ "$RC" != 0 ] && pass "3 red guard stops" || fail "3 exit $RC" "$OUT"
has "3 says so" 'guards red .* nothing is built or deployed' "$OUT"
hasnt "3 no ssh at all" '^ssh ' "$FAKE_LOG"
fresh
touch "$FAKE_DIR/go_noguard"
run claude/feature-a
[ "$RC" != 0 ] && pass "3b a commit without the list test stops" || fail "3b exit $RC" "$OUT"
hasnt "3b no ssh at all" '^ssh ' "$FAKE_LOG"

# 4. --keep-data: no refresh for the same branch, refused for another.
fresh
cp "$work/occ-a.json" "$FAKE_DIR/occupancy.json"
touch "$FAKE_DIR/marker"
run claude/feature-a --keep-data
[ "$RC" = 0 ] && pass "4 --keep-data for the same branch" || fail "4 exit $RC" "$OUT"
hasnt "4 no refresh" 'dev --no-start' "$FAKE_LOG"
fresh
cp "$work/occ-a.json" "$FAKE_DIR/occupancy.json"
run claude/feature-b --replace --keep-data
[ "$RC" != 0 ] && pass "4b --keep-data for another branch is refused" || fail "4b exit $RC" "$OUT"

# 5. The checks before and after the start.
fresh
touch "$FAKE_DIR/config_off"
run claude/feature-a
[ "$RC" != 0 ] && pass "5 compose config without the switch stops" || fail "5 exit $RC" "$OUT"
hasnt "5 starts nothing" 'compose up -d' "$FAKE_LOG"
fresh
touch "$FAKE_DIR/health_off"
run claude/feature-a
[ "$RC" != 0 ] && pass "5b health without sandbox stops" || fail "5b exit $RC" "$OUT"
[ ! -e "$FAKE_DIR/up" ] && pass "5b the stack is stopped again" || fail "5b the stack still runs"
[ ! -e "$FAKE_DIR/occupancy.json" ] && pass "5b no occupancy written" || fail "5b occupancy written"
fresh
touch "$FAKE_DIR/refresh_fails"
run claude/feature-a
[ "$RC" != 0 ] && pass "5c a failed refresh stops" || fail "5c exit $RC" "$OUT"
hasnt "5c starts nothing" 'compose up -d' "$FAKE_LOG"

# 6. Tags never read as a release; a bare commit; --dry-run runs nothing.
fresh
run 1.2.3-hotfix --dry-run
has "6 a branch named like a version gets a prefix" "slouchcat:b-1.2.3-hotfix-$short" "$OUT"
fresh
run "$(git -C "$R" rev-parse HEAD)" --dry-run
has "6b a bare commit" "branch commit:[0-9a-f]{40}, image ghcr.io/slouchcat/slouchcat:commit-$short" "$OUT"
[ ! -s "$FAKE_LOG" ] && pass "6c --dry-run runs nothing" || fail "6c dry run called something" "$FAKE_LOG"
run no-such-branch
[ "$RC" != 0 ] && pass "6d an unknown ref" || fail "6d exit $RC"

if [ "$failures" -gt 0 ]; then
  echo "dev-deploy.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "dev-deploy.test.sh: all cases passed"
