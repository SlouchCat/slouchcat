#!/usr/bin/env bash
# Self-test of scripts/env/refresh.sh (task ci:workflows). Fakes for pct, zfs, rsync, flock, curl
# and docker on PATH; a temporary tree stands for the host paths (SLOUCHCAT_ENV_TEST_ROOT). The
# fakes record every command; rsync copies for real inside the tree. Nothing touches a real host.
# pass always succeeds, so `[ ... ] && pass || fail` is an if-then-else here.
# shellcheck disable=SC2015
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script=$here/refresh.sh
setup_target=$here/setup-target.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
REAL_RSYNC=$(command -v rsync) || { echo "refresh.test.sh: rsync is needed" >&2; exit 1; }
export REAL_RSYNC

mkdir -p "$work/bin"

# --- the fakes ----------------------------------------------------------------------------------
cat >"$work/bin/pct" <<'EOF'
#!/usr/bin/env bash
# pct config|status|exec, answered from $FAKE_DIR and the tree below $SLOUCHCAT_ENV_TEST_ROOT.
set -euo pipefail
printf 'pct %s\n' "$*" >>"$FAKE_LOG"
deploy() { printf '%s/rpool/data/subvol-%s-disk-0/opt/slouchcat/deploy' "$SLOUCHCAT_ENV_TEST_ROOT" "$1"; }
envval() { awk -v k="$2" 'index($0, k "=") == 1 { v = substr($0, length(k) + 2) } END { print v }' "$1"; }
# own <deploy> <service> <key>: the value in compose.env.yaml, "" when it has none.
own() {
  [ -f "$1/compose.env.yaml" ] || { echo ""; return; }
  awk -v s="$2" -v k="$3" '/^  [a-z]+:$/ { svc = $1; sub(":", "", svc) }
    svc == s && $1 == k ":" { v = $2; gsub(/"/, "", v); print v; exit }' "$1/compose.env.yaml"
}
cmd=$1; shift
case "$cmd" in
  config) cat "$FAKE_DIR/ct$1.conf" 2>/dev/null || { echo "CT $1 does not exist" >&2; exit 2; } ;;
  status) if [ -e "$FAKE_DIR/ct$1.stopped" ]; then echo "status: stopped"; else echo "status: running"; fi ;;
  exec)
    id=$1; shift; [ "$1" = -- ] && shift
    if [ "$id" = 190 ]; then
      [ "$*" = "curl -fsS --max-time 10 http://127.0.0.1:8096/api/v1/healthz" ] || { echo "fake pct: $* in production" >&2; exit 99; }
      cat "$FAKE_DIR/health190.json"; exit 0
    fi
    d=$(deploy "$id")
    case "$1" in
      docker)
        case "$2" in
          version) [ ! -e "$FAKE_DIR/nodocker" ] || exit 1; echo 29.9.0 ;;
          ps) if [ -e "$FAKE_DIR/stack$id.up" ] && [ -e "$FAKE_DIR/down_noop" ]; then echo 0123abcd; fi ;;
          *) exit 98 ;;
        esac ;;
      test) [ ! -e "$FAKE_DIR/nopodcast" ] ;;
      curl)
        [ -e "$FAKE_DIR/stack$id.up" ] || exit 7
        [ ! -e "$FAKE_DIR/health_never" ] || exit 7
        if [ -f "$FAKE_DIR/health$id.json" ]; then cat "$FAKE_DIR/health$id.json"; exit 0; fi
        jq -nc --arg v "$(envval "$d/.env" SLOUCHCAT_VERSION)" --arg s "$(own "$d" slouchcat SLOUCHCAT_SANDBOX)" \
          --arg n "$(own "$d" slouchcat SLOUCHCAT_INSTANCE_NAME)" \
          '{status: "ok", version: $v, sandbox: ($s == "on"), instanceName: $n}' ;;
      bash)
        # bash -c '<cd and docker compose>' _ <deploy> <compose args...>
        shift 4; [ "$1" = /opt/slouchcat/deploy ] || exit 97; shift
        case "$1" in
          down) [ -e "$FAKE_DIR/down_noop" ] || rm -f "$FAKE_DIR/stack$id.up" ;;
          up) [ ! -e "$FAKE_DIR/up_fails" ] || exit 1; touch "$FAKE_DIR/stack$id.up" ;;
          config)
            files=$(envval "$d/.env" COMPOSE_FILE)
            sandbox=$(own "$d" slouchcat SLOUCHCAT_SANDBOX)
            [ ! -f "$FAKE_DIR/config_sandbox" ] || sandbox=$(cat "$FAKE_DIR/config_sandbox")
            jq -n --arg v "$(envval "$d/.env" SLOUCHCAT_VERSION)" --arg uv "$(envval "$d/.env" SLOUCHCAT_UPDATER_VERSION)" \
              --arg key "$(envval "$d/.env" SLOUCHCAT_TMDB_API_KEY)" --arg s "$sandbox" \
              --arg n "$(own "$d" slouchcat SLOUCHCAT_INSTANCE_NAME)" --arg c "$(own "$d" slouchcat SLOUCHCAT_UPDATE_CHANNEL)" \
              --arg uc "$(own "$d" updater SLOUCHCAT_UPDATE_CHANNEL)" --arg files ":$files:" '
              {services: ({slouchcat: {image: ("ghcr.io/slouchcat/slouchcat:" + $v),
                environment: ({SLOUCHCAT_TMDB_API_KEY: $key, SLOUCHCAT_SANDBOX: $s, SLOUCHCAT_INSTANCE_NAME: $n}
                  + (if $c == "" then {} else {SLOUCHCAT_UPDATE_CHANNEL: $c} end)),
                volumes: ([{type: "bind", source: "/srv/media", target: "/media", read_only: true}]
                  + (if ($files | contains(":compose.podcasts.yaml:")) then
                      [{type: "bind", source: "/srv/media/nas/Audiobookshelf/Podcast", target: "/media/nas/Audiobookshelf/Podcast"}]
                    else [] end))}}
              + (if ($files | contains(":compose.updater.yaml:")) then
                  {updater: {image: ("ghcr.io/slouchcat/slouchcat-updater:" + $uv),
                    environment: (if $uc == "" then {} else {SLOUCHCAT_UPDATE_CHANNEL: $uc} end)}}
                else {} end))}' ;;
          *) exit 96 ;;
        esac ;;
      *) echo "fake pct: unexpected command in CT $id: $*" >&2; exit 95 ;;
    esac ;;
  *) echo "fake pct: unexpected $cmd" >&2; exit 2 ;;
esac
EOF

cat >"$work/bin/zfs" <<'EOF'
#!/usr/bin/env bash
# zfs get|list|snapshot|destroy on the tree; a snapshot is a copy below <dataset>/.zfs/snapshot/.
set -euo pipefail
printf 'zfs %s\n' "$*" >>"$FAKE_LOG"
mnt() { printf '%s/rpool/data/%s' "$SLOUCHCAT_ENV_TEST_ROOT" "${1#rpool/data/}"; }
case "$1" in
  get)
    prop=${*: -2:1} ds=${*: -1}
    [ -d "$(mnt "$ds")" ] || exit 1
    case "$prop" in
      mountpoint) echo "/rpool/data/${ds#rpool/data/}" ;;
      available) cat "$FAKE_DIR/avail" 2>/dev/null || echo 107374182400 ;;
      *) exit 2 ;;
    esac ;;
  list) full=${*: -1}; [ -d "$(mnt "${full%@*}")/.zfs/snapshot/${full#*@}" ] ;;
  snapshot)
    full=$2 src=$(mnt "${2%@*}") dest=$(mnt "${2%@*}")/.zfs/snapshot/${2#*@}
    mkdir -p "$dest"
    (cd "$src" && tar --exclude=./.zfs -cf - .) | (cd "$dest" && tar -xf -)
    if [ -e "$FAKE_DIR/drift" ]; then
      sed -i 's/^SLOUCHCAT_VERSION=.*/SLOUCHCAT_VERSION=9.9.9/' "$dest/opt/slouchcat/deploy/.env"
    fi
    echo "$full" >>"$FAKE_DIR/snapshots.live" ;;
  destroy)
    [ ! -e "$FAKE_DIR/destroy_fails" ] || exit 1
    full=$2
    rm -rf "$(mnt "${full%@*}")/.zfs/snapshot/${full#*@}"
    grep -vxF "$full" "$FAKE_DIR/snapshots.live" >"$FAKE_DIR/snapshots.tmp" || true
    mv "$FAKE_DIR/snapshots.tmp" "$FAKE_DIR/snapshots.live" ;;
  *) exit 2 ;;
esac
EOF

cat >"$work/bin/rsync" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf 'rsync %s\n' "$*" >>"$FAKE_LOG"
[ ! -e "$FAKE_DIR/rsync_fails" ] || exit 23
exec "$REAL_RSYNC" "$@"
EOF

cat >"$work/bin/flock" <<'EOF'
#!/usr/bin/env bash
printf 'flock %s\n' "$*" >>"$FAKE_LOG"
[ ! -e "$FAKE_DIR/locked" ]
EOF

# On the host the script must never call curl or docker itself (only inside a container).
for tool in curl docker; do
  # shellcheck disable=SC2016 # the fake's own "$*" and "$FAKE_LOG"
  printf '#!/usr/bin/env bash\nprintf "%s %%s\\n" "$*" >>"$FAKE_LOG"\nexit 99\n' "$tool" >"$work/bin/$tool"
done
chmod +x "$work/bin/"*
export PATH="$work/bin:$PATH"

# --- the tree -----------------------------------------------------------------------------------
SECRET=tmdb-secret-4711
case_no=0
# setup <production version> [updater version]: a fresh tree, production on that version.
setup() {
  local v=$1 uv=${2:-$1} id
  case_no=$((case_no + 1))
  C=$work/case-$case_no
  export SLOUCHCAT_ENV_TEST_ROOT=$C/root FAKE_DIR=$C/fake FAKE_LOG=$C/calls.log
  mkdir -p "$FAKE_DIR"
  : >"$FAKE_LOG"
  : >"$FAKE_DIR/snapshots.live"
  PROD=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-190-disk-0
  P=$PROD/opt/slouchcat/deploy
  mkdir -p "$P/config/restore" "$P/cache/"{images,transcode,trickplay-session,radio,downloads} "$P/updater"
  cat >"$P/.env" <<ENV
SLOUCHCAT_VERSION=$v
COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.intel.yaml:compose.updater.yaml:compose.podcasts.yaml
PUID=1000
PGID=1000
TZ=Europe/Zurich
SLOUCHCAT_TMDB_API_KEY=$SECRET
MEDIA_DIR=/srv/media
RENDER_GID=993
SLOUCHCAT_BROWSE_ROOTS=/
SLOUCHCAT_DEPLOY_DIR=/opt/slouchcat/deploy
SLOUCHCAT_UPDATER_VERSION=$uv
PODCAST_DIR=/srv/media/nas/Audiobookshelf/Podcast
PODCAST_TARGET=/media/nas/Audiobookshelf/Podcast
ENV
  chmod 0600 "$P/.env"
  echo "SLOUCHCAT_TMDB_API_KEY=old-secret-0815" >"$P/.env.bak-vor-1.44.0"
  for f in compose.yaml compose.ct.yaml compose.intel.yaml compose.updater.yaml compose.podcasts.yaml compose.nvidia.yaml; do
    echo "# $f of production" >"$P/$f"
  done
  echo db >"$P/config/slouchcat.db"
  echo staged >"$P/config/restore/backup.tar"
  for d in images transcode trickplay-session radio downloads; do echo "$d" >"$P/cache/$d/file"; done
  echo tok-secret-999 >"$P/updater/token"
  echo '{"phase":"done","from":"1.44.0","to":"'"$v"'"}' >"$P/updater/state.json"
  echo '{"version":"'"$v"'","schemaBefore":80,"schemaAfter":80,"migratedAt":"2026-11-29T10:00:00Z"}' >"$P/updater/server.json"
  printf '{"status":"ok","version":"%s","contractVersion":"%s","sandbox":false}\n' "$v" "$v" >"$FAKE_DIR/health190.json"
  for id in 190 191 192; do
    printf 'arch: amd64\ncores: 4\nhostname: ct%s\nrootfs: local-zfs:subvol-%s-disk-0,size=64G\nunprivileged: 1\n' "$id" "$id" >"$FAKE_DIR/ct$id.conf"
  done
  for id in 191 192; do
    mkdir -p "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-$id-disk-0/opt/slouchcat/deploy"
  done
  bash "$setup_target" test --public-url http://slouchcat-test:8096 >/dev/null
  bash "$setup_target" dev --public-url http://slouchcat-dev:8096 >/dev/null
  T191=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-191-disk-0/opt/slouchcat/deploy
  T192=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-192-disk-0/opt/slouchcat/deploy
  PROD_SUM=$(tree_sum "$PROD")
}
# tree_sum <dir>: names, modes, sizes and contents below dir, without the snapshots.
tree_sum() {
  (cd "$1" && find . -path ./.zfs -prune -o -printf '%p %m %s\n' | sort && find . -path ./.zfs -prune -o -type f -print0 | sort -z | xargs -0 md5sum) | md5sum
}
OUT=
RC=0
run() { # run <case> <arguments of refresh.sh...>
  OUT=$C/out-$1.txt
  RC=0
  bash "$script" "${@:2}" >"$OUT" 2>&1 || RC=$?
}

pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; [ -z "${2:-}" ] || sed 's/^/  /' "$2"; failures=$((failures + 1)); }
expect_rc() { # expect_rc <case> <0|nonzero>
  if { [ "$2" = 0 ] && [ "$RC" = 0 ]; } || { [ "$2" = nonzero ] && [ "$RC" != 0 ]; }; then pass "$1: exit $RC"; else fail "$1: exit $RC, want $2" "$OUT"; fi
}
expect_out() { # expect_out <case> <pattern> [present|absent]
  if grep -qE -- "$2" "$OUT"; then
    [ "${3:-present}" = present ] && { pass "$1"; return; }
  else
    [ "${3:-present}" = absent ] && { pass "$1"; return; }
  fi
  fail "$1: '$2' ${3:-present} expected" "$OUT"
}
expect_calls() { # expect_calls <case> <pattern> [present|absent]
  if grep -qE -- "$2" "$FAKE_LOG"; then
    [ "${3:-present}" = present ] && { pass "$1"; return; }
  else
    [ "${3:-present}" = absent ] && { pass "$1"; return; }
  fi
  fail "$1: call '$2' ${3:-present} expected" "$FAKE_LOG"
}
expect_file() { # expect_file <case> <file> <pattern> [present|absent]
  if [ -f "$2" ] && grep -qE -- "$3" "$2"; then
    [ "${4:-present}" = present ] && { pass "$1"; return; }
  else
    [ "${4:-present}" = absent ] && { pass "$1"; return; }
  fi
  fail "$1: '$3' ${4:-present} expected in ${2#"$C"/}"
}
expect_path() { # expect_path <case> <path> <exists|missing>
  if [ -e "$2" ] || [ -L "$2" ]; then
    [ "$3" = exists ] && { pass "$1"; return; }
  else
    [ "$3" = missing ] && { pass "$1"; return; }
  fi
  fail "$1: ${2#"$C"/} should be $3"
}
# The invariants of every run: production unchanged and only read, no snapshot left, no secret
# in the output.
invariants() {
  local name=$1 bad
  [ "$(tree_sum "$PROD")" = "$PROD_SUM" ] && pass "$name: production's files unchanged" || fail "$name: production's files changed"
  bad=$(grep -E '^pct .*\b190\b' "$FAKE_LOG" | grep -vxE 'pct config 190|pct exec 190 -- curl -fsS --max-time 10 http://127.0.0.1:8096/api/v1/healthz' || true)
  [ -z "$bad" ] && pass "$name: pct reads production only" || fail "$name: pct writes production: $bad"
  bad=$(grep -E '^zfs .*subvol-190' "$FAKE_LOG" |
    grep -vE '^zfs get -H -o value mountpoint rpool/data/subvol-190-disk-0$|^zfs (list -H -t snapshot -o name|snapshot|destroy) rpool/data/subvol-190-disk-0@slouchcat-refresh-(test|dev)-[0-9]{8}T[0-9]{6}Z$' || true)
  [ -z "$bad" ] && pass "$name: zfs touches production only through its own snapshot" || fail "$name: other zfs use of production: $bad"
  bad=$(grep -E '^rsync ' "$FAKE_LOG" | awk '{ print $NF }' | grep -v '/subvol-19[12]-disk-0/opt/slouchcat/deploy/' || true)
  [ -z "$bad" ] && pass "$name: rsync writes into the target only" || fail "$name: rsync destination outside the target: $bad"
  bad=$(grep -E '^(curl|docker) ' "$FAKE_LOG" || true)
  [ -z "$bad" ] && pass "$name: no curl or docker on the host" || fail "$name: curl or docker on the host: $bad"
  if [ ! -s "$FAKE_DIR/snapshots.live" ] && [ -z "$(ls -A "$PROD/.zfs/snapshot" 2>/dev/null)" ]; then
    pass "$name: no snapshot left"
  else
    fail "$name: a snapshot is left: $(cat "$FAKE_DIR/snapshots.live")"
  fi
  if grep -qE "$SECRET|old-secret-0815|tok-secret-999" "$OUT"; then fail "$name: a secret reached the output" "$OUT"; else pass "$name: no secret in the output"; fi
}

# 1. Test, production on 1.44.1, explicit --target-version 1.45.0: the whole way.
setup 1.44.1
run 1 test --target-version 1.45.0
expect_rc "1 test with --target-version" 0
invariants "1"
expect_out "1 keeps the step numbers of the paper" '^\[10/10\] '
expect_out "1 says which version case applies" 'explicit: --target-version 1.45.0 \(production runs 1.44.1\)'
expect_file "1 COMPOSE_FILE of test: without podcasts, with compose.env.yaml last" "$T191/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.intel.yaml:compose.updater.yaml:compose.env.yaml$'
expect_file "1 the copy runs 1.45.0" "$T191/.env" '^SLOUCHCAT_VERSION=1.45.0$'
expect_file "1 its updater too" "$T191/.env" '^SLOUCHCAT_UPDATER_VERSION=1.45.0$'
expect_file "1 production's .env keeps 1.44.1" "$P/.env" '^SLOUCHCAT_VERSION=1.44.1$'
expect_file "1 the rest of .env is copied" "$T191/.env" "^SLOUCHCAT_TMDB_API_KEY=$SECRET\$"
[ "$(stat -c %a "$T191/.env")" = 600 ] && pass "1 .env keeps its mode" || fail "1 .env mode $(stat -c %a "$T191/.env")"
expect_path "1 bolt (b): the marker" "$T191/config/sandbox-required" exists
expect_path "1 config is copied" "$T191/config/slouchcat.db" exists
expect_path "1 config/restore is not" "$T191/config/restore" missing
expect_path "1 cache/images is copied" "$T191/cache/images/file" exists
expect_path "1 cache/downloads is copied" "$T191/cache/downloads/file" exists
expect_path "1 cache/transcode is not" "$T191/cache/transcode" missing
expect_path "1 cache/trickplay-session is not" "$T191/cache/trickplay-session" missing
expect_path "1 cache/radio is not" "$T191/cache/radio" missing
expect_path "1 the updater's token is not" "$T191/updater/token" missing
expect_path "1 nor state.json" "$T191/updater/state.json" missing
expect_path "1 no .env.bak-*" "$T191/.env.bak-vor-1.44.0" missing
expect_path "1 a compose file outside COMPOSE_FILE is not copied" "$T191/compose.nvidia.yaml" missing
expect_file "1 compose.env.yaml stays the target's" "$T191/compose.env.yaml" 'SLOUCHCAT_INSTANCE_NAME: "Test"'
expect_out "1 bolt (a) proven" 'ok +bolt \(a\): .*SLOUCHCAT_SANDBOX: "on"'
expect_out "1 bolt (b) proven" 'ok +bolt \(b\): config/sandbox-required'
expect_out "1 bolt (c) proven" 'ok +bolt \(c\): SLOUCHCAT_SANDBOX=on, name Test, image ghcr.io/slouchcat/slouchcat:1.45.0'
expect_out "1 bolt (c) sees the same channel in server and updater" 'channel candidate \(server\) and candidate \(updater'
expect_out "1 health proven" 'ok +healthz: version 1.45.0, sandbox true, name Test'
expect_calls "1 the stack is started" '^pct exec 191 -- bash -c .* up -d$'
expect_calls "1 the snapshot is destroyed" '^zfs destroy rpool/data/subvol-190-disk-0@slouchcat-refresh-test-'
[ -e "$FAKE_DIR/stack191.up" ] && pass "1 the stack runs at the end" || fail "1 the stack does not run"
# 1b. A second refresh of the same target: --delete removes what the copy had and production not.
echo stale >"$T191/config/stale.json"
: >"$FAKE_LOG"
run 1b test --target-version 1.45.0
expect_rc "1b second refresh" 0
expect_path "1b --delete inside config/" "$T191/config/stale.json" missing
expect_path "1b the marker survives the copy" "$T191/config/sandbox-required" exists
expect_calls "1b stops the running stack first" '^pct exec 191 -- bash -c .* down$'
# Order: the snapshot is taken after the target is stopped, and gone before the start.
order=$(grep -nE ' down$|^zfs snapshot|^zfs destroy| up -d$' "$FAKE_LOG" | cut -d: -f2- | awk '{print $1, $NF}' | tr '\n' ';')
[[ "$order" == "pct down;zfs rpool/data/subvol-190-disk-0@"*";zfs rpool/data/subvol-190-disk-0@"*";pct -d;" ]] &&
  pass "1b order: down, snapshot, destroy, up" || fail "1b order: $order"


# 2. Dev, production on 1.45.0, no flag: the source's version, no updater.
setup 1.45.0
run 2 dev
expect_rc "2 dev with the source's version" 0
invariants "2"
expect_out "2 says which version case applies" "the source's: the copy runs production's version 1.45.0"
expect_file "2 COMPOSE_FILE of dev: without podcasts and updater" "$T192/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.intel.yaml:compose.env.yaml$'
expect_file "2 the version stays" "$T192/.env" '^SLOUCHCAT_VERSION=1.45.0$'
expect_out "2 bolt (c) on dev: no updater" 'ok +bolt \(c\): SLOUCHCAT_SANDBOX=on, name Dev, .*no updater'
expect_out "2 health of dev" 'ok +healthz: version 1.45.0, sandbox true, name Dev'
expect_path "2 dev gets no updater folder" "$T192/updater" missing

# 3. Production below 1.45.0 without the flag: aborts before anything is copied.
setup 1.44.1
run 3 test
expect_rc "3 source 1.44.1 without --target-version" nonzero
invariants "3"
expect_out "3 names the reason" 'has no sandbox mode .*--target-version 1.45.0'
expect_calls "3 takes no snapshot" '^zfs snapshot' absent
expect_calls "3 copies nothing" '^rsync' absent
expect_calls "3 stops nothing" ' down$' absent

# 4. A target version below the source's, and one that is not X.Y.Z.
setup 1.46.0
run 4 test --target-version 1.45.0
expect_rc "4 --target-version below the source" nonzero
expect_out "4 names the reason" 'lower than production'
expect_calls "4 copies nothing" '^rsync' absent
run 4b test --target-version 1.46
expect_rc "4b --target-version not X.Y.Z" nonzero
expect_calls "4b takes no snapshot" '^zfs snapshot' absent

# 5. Counter-proof 1: no compose.env.yaml in the target.
setup 1.45.0
rm "$T191/compose.env.yaml"
run 5 test
expect_rc "5 compose.env.yaml missing" nonzero
invariants "5"
expect_out "5 names bolt (a)" 'FAIL +bolt \(a\): CT 191 has no compose.env.yaml'
expect_calls "5 copies nothing" '^rsync' absent
expect_calls "5 takes no snapshot" '^zfs snapshot' absent
# ... and one that does not say "on".
setup 1.45.0
sed -i 's/SLOUCHCAT_SANDBOX: "on"/SLOUCHCAT_SANDBOX: "off"/' "$T191/compose.env.yaml"
run 5b test
expect_rc "5b compose.env.yaml without the switch" nonzero
expect_calls "5b copies nothing" '^rsync' absent

# 6. Counter-proof 2: docker compose config does not show the switch; nothing starts.
setup 1.45.0
echo off >"$FAKE_DIR/config_sandbox"
run 6 test
expect_rc "6 compose config without the switch" nonzero
invariants "6"
expect_out "6 names bolt (c)" 'FAIL +bolt \(c\): docker compose config shows SLOUCHCAT_SANDBOX=off'
expect_calls "6 starts nothing" ' up -d$' absent
expect_out "6 never says ok for bolt (c)" 'ok +bolt \(c\)' absent

# 7. Counter-proof 3: the health check fails after the start; the stack is stopped again.
setup 1.45.0
echo '{"status":"ok","version":"1.45.0","sandbox":false,"instanceName":"Test"}' >"$FAKE_DIR/health191.json"
run 7 test
expect_rc "7 health reports no sandbox" nonzero
invariants "7"
expect_out "7 names the reason" 'reports sandbox false, not true'
expect_calls "7 stops the stack after the start" ' up -d$'
[ ! -e "$FAKE_DIR/stack191.up" ] && pass "7 the stack is down at the end" || fail "7 the stack still runs"
expect_out "7 says it stopped the stack" 'stack of CT 191 stopped'
# ... a wrong name, a wrong version, and no answer at all.
setup 1.45.0
echo '{"status":"ok","version":"1.45.0","sandbox":true,"instanceName":"Dev"}' >"$FAKE_DIR/health191.json"
run 7b test
expect_rc "7b health reports another name" nonzero
[ ! -e "$FAKE_DIR/stack191.up" ] && pass "7b the stack is down" || fail "7b the stack still runs"
setup 1.45.0
echo '{"status":"ok","version":"1.44.1","sandbox":true,"instanceName":"Test"}' >"$FAKE_DIR/health191.json"
run 7c test
expect_rc "7c health reports another version" nonzero
[ ! -e "$FAKE_DIR/stack191.up" ] && pass "7c the stack is down" || fail "7c the stack still runs"
setup 1.45.0
touch "$FAKE_DIR/health_never"
run 7d test
expect_rc "7d no health answer in time" nonzero
expect_out "7d names the timeout" 'did not answer healthz within'
[ ! -e "$FAKE_DIR/stack191.up" ] && pass "7d the stack is down" || fail "7d the stack still runs"
invariants "7d"

# 8. An install or a migration on production.
setup 1.45.0
echo '{"phase":"pulling","from":"1.45.0","to":"1.46.0"}' >"$P/updater/state.json"
PROD_SUM=$(tree_sum "$PROD")
run 8 test
expect_rc "8 the updater installs" nonzero
expect_out "8 names the phase" 'the updater is installing \(phase pulling\)'
expect_calls "8 copies nothing" '^rsync' absent
setup 1.45.0
echo '{"version":"1.45.0","schemaBefore":80}' >"$P/updater/server.json"
PROD_SUM=$(tree_sum "$PROD")
run 8b test
expect_rc "8b a migration in progress" nonzero
expect_out "8b names the migration" 'migration in progress'
expect_calls "8b takes no snapshot" '^zfs snapshot' absent
setup 1.45.0
echo '{"phase":"waiting","rollingBack":true}' >"$P/updater/state.json"
PROD_SUM=$(tree_sum "$PROD")
run 8c test
expect_rc "8c a rollback runs" nonzero

# 9. --dry-run changes nothing.
setup 1.44.1
T_SUM=$(tree_sum "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-191-disk-0")
run 9 test --target-version 1.45.0 --dry-run
expect_rc "9 dry run" 0
invariants "9"
expect_out "9 says nothing changed" 'dry run of test done: all checks passed, nothing changed'
expect_calls "9 takes no snapshot" '^zfs snapshot' absent
expect_calls "9 copies nothing" '^rsync' absent
expect_calls "9 stops and starts nothing" ' (down|up -d)$' absent
[ "$(tree_sum "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-191-disk-0")" = "$T_SUM" ] && pass "9 the target is unchanged" || fail "9 the target changed"
run 9b test --dry-run
expect_rc "9b dry run still applies the version rule" nonzero

# 10. A failure after the snapshot: the snapshot goes all the same.
setup 1.45.0
touch "$FAKE_DIR/rsync_fails"
run 10 test
expect_rc "10 rsync fails" nonzero
invariants "10"
expect_calls "10 the snapshot was taken" '^zfs snapshot'
expect_calls "10 and destroyed" '^zfs destroy'
expect_calls "10 starts nothing" ' up -d$' absent
# ... production changed between the checks and the snapshot.
setup 1.45.0
touch "$FAKE_DIR/drift"
run 10b test
expect_rc "10b production changed meanwhile" nonzero
expect_out "10b names it" 'changed between the checks and the snapshot'
expect_calls "10b copies nothing" '^rsync' absent
invariants "10b"
# ... the snapshot cannot be destroyed: loud, with the command.
setup 1.45.0
touch "$FAKE_DIR/destroy_fails" "$FAKE_DIR/rsync_fails"
run 10c test
expect_rc "10c destroy fails" nonzero
expect_out "10c tells how to remove it by hand" 'remove it by hand: zfs destroy rpool/data/subvol-190-disk-0@slouchcat-refresh-test-'
rm -f "$FAKE_DIR/destroy_fails"

# 11. --no-start: steps 1 to 8, nothing started.
setup 1.45.0
run 11 dev --no-start
expect_rc "11 --no-start" 0
invariants "11"
expect_out "11 bolt (c) still runs" 'ok +bolt \(c\)'
expect_calls "11 starts nothing" ' up -d$' absent
expect_out "11 says so" 'stopped after step 8 \(--no-start\)'
setup 1.44.1
run 11b dev --no-start
expect_rc "11b --no-start keeps the version rule" nonzero

# 12. Other refusals: a second run, a bad argument, a stopped target, a bad compose list, space,
#     a podcast folder outside the media folder, a test without updater, an own id map.
setup 1.45.0
touch "$FAKE_DIR/locked"
run 12 test
expect_rc "12 another run holds the lock" nonzero
expect_out "12 names the lock" 'another refresh runs'
run 12b prod
expect_rc "12b an unknown target" nonzero
run 12c 190
expect_rc "12c a number as target" nonzero
setup 1.45.0
touch "$FAKE_DIR/ct191.stopped"
run 12d test
expect_rc "12d the target does not run" nonzero
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:../etc/compose.x.yaml#' "$P/.env"
PROD_SUM=$(tree_sum "$PROD")
run 12e test
expect_rc "12e a path in COMPOSE_FILE" nonzero
expect_calls "12e copies nothing" '^rsync' absent
setup 1.45.0
echo 1024 >"$FAKE_DIR/avail"
run 12f test
expect_rc "12f not enough space" nonzero
expect_out "12f names the space" 'not enough space in CT 191'
setup 1.45.0
sed -i 's#^PODCAST_DIR=.*#PODCAST_DIR=/mnt/podcasts#' "$P/.env"
PROD_SUM=$(tree_sum "$PROD")
run 12g test
expect_rc "12g podcast folder outside the media folder" nonzero
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.ct.yaml#' "$P/.env"
PROD_SUM=$(tree_sum "$PROD")
run 12h test
expect_rc "12h test without the updater in production" nonzero
run 12i dev
expect_rc "12i dev without the updater is fine" 0
expect_file "12i COMPOSE_FILE of dev" "$T192/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.env.yaml$'
setup 1.45.0
echo 'lxc.idmap: u 0 100000 65536' >>"$FAKE_DIR/ct191.conf"
run 12j test
expect_rc "12j the target has its own id map" nonzero
setup 1.45.0 1.44.1
run 12k test
expect_rc "12k the updater of test would know no channel" nonzero
expect_out "12k names the updater" 'the updater of test would run'

# 13. Risk R-7: production on the candidate channel is a warning, not a stop.
setup 1.45.0
echo 'SLOUCHCAT_UPDATE_CHANNEL=candidate' >>"$P/.env"
PROD_SUM=$(tree_sum "$PROD")
run 13 test
expect_rc "13 production on candidate" 0
expect_out "13 warns (R-7)" 'WARN .*risk R-7'

# 14. A first refresh into an empty target: no stack to stop, the updater folder is created.
setup 1.45.0
run 14 test
expect_rc "14 first refresh" 0
expect_out "14 no stack yet" 'no stack in CT 191 yet'
expect_path "14 an empty updater folder for test" "$T191/updater" exists
[ "$(stat -c %a "$T191/updater")" = 700 ] && pass "14 updater folder mode 0700" || fail "14 updater folder mode $(stat -c %a "$T191/updater")"

if [ "$failures" -gt 0 ]; then
  echo "refresh.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "refresh.test.sh: all cases passed"
