#!/usr/bin/env bash
# Self-test of scripts/env/refresh.sh (task ci:workflows). Fakes for pct, zfs, rsync, flock, curl
# and docker on PATH; a temporary tree stands for the host paths (SLOUCHCAT_ENV_TEST_ROOT). The
# fakes record every command; rsync copies for real inside the tree. Nothing touches a real host.
# Knobs: a file of that name in $FAKE_DIR turns a fake branch on (the list stands at each fake).
# pass always succeeds, so `[ ... ] && pass || fail` is an if-then-else here.
# shellcheck disable=SC2015
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script=$here/refresh.sh
setup_target=$here/setup-target.sh
# The path guard compares real paths: the tree must not lie below a symbolic link itself.
work=$(realpath -e "$(mktemp -d)")
trap 'rm -rf "$work"' EXIT
failures=0
REAL_RSYNC=$(command -v rsync) || { echo "refresh.test.sh: rsync is needed" >&2; exit 1; }
export REAL_RSYNC

mkdir -p "$work/bin"

# --- the fakes ----------------------------------------------------------------------------------
# pct knobs: ct<id>.stopped (state), nodocker, nopodcast, down_noop (down leaves the stack up),
# foreign_container (a container outside the project runs), up_fails, stop_fails, start_fails,
# prod_health_fails, plant_on_stop (two lines: a link and its target, made while CT stops),
# kill_reader_on_up (closes the output pipe of the run), config_jq (a jq filter over the answer
# of docker compose config), health<id>.json (the target's answer), signal_before_stop and
# signal_after_stop (a TERM to the script during the shutdown, the container still running or
# stopped), plant_tmp_on_start (root inside the started target makes a file at each path the
# script got from mktemp), shutdown_late (pct shutdown is killed with the script while the
# container already shuts down: it reports running for two more answers, then stopped; a start
# meanwhile fails, pct stop ends the shutdown at once). Like the real pct, starting a running
# container fails.
cat >"$work/bin/pct" <<'EOF'
#!/usr/bin/env bash
# pct config|status|shutdown|stop|start|exec, answered from $FAKE_DIR and the tree below
# $SLOUCHCAT_ENV_TEST_ROOT.
set -euo pipefail
printf 'pct %s\n' "$*" >>"$FAKE_LOG"
knob() { [ -e "$FAKE_DIR/$1" ]; }
deploy() { printf '%s/rpool/data/subvol-%s-disk-0/opt/slouchcat/deploy' "$SLOUCHCAT_ENV_TEST_ROOT" "$1"; }
# envval <file> <key>: the value as compose reads it (quotes and a trailing comment removed).
envval() {
  awk -v k="$2" 'index($0, k "=") == 1 { v = substr($0, length(k) + 2) }
    END { if (v ~ /^"/) { v = substr(v, 2); sub(/".*$/, "", v) } else sub(/[ \t]+#.*$/, "", v); print v }' "$1"
}
# own <deploy> <service> <key>: the value in compose.env.yaml, "" when it has none.
own() {
  [ -f "$1/compose.env.yaml" ] || { echo ""; return; }
  awk -v s="$2" -v k="$3" '/^  [a-z]+:$/ { svc = $1; sub(":", "", svc) }
    svc == s && $1 == k ":" { v = $2; gsub(/"/, "", v); print v; exit }' "$1/compose.env.yaml"
}
cmd=$1; shift
case "$cmd" in
  config) cat "$FAKE_DIR/ct$1.conf" 2>/dev/null || { echo "CT $1 does not exist" >&2; exit 2; } ;;
  status)
    if knob "stop_pending$1"; then
      n=$(cat "$FAKE_DIR/stop_pending$1")
      if [ "$n" -gt 1 ]; then echo $((n - 1)) >"$FAKE_DIR/stop_pending$1"
      else rm -f "$FAKE_DIR/stop_pending$1"; touch "$FAKE_DIR/ct$1.stopped"; fi
      echo "status: running"
    elif knob "ct$1.stopped"; then echo "status: stopped"; else echo "status: running"; fi ;;
  shutdown|stop)
    id=$1
    [ "$id" != 190 ] || exit 99
    if knob signal_before_stop; then kill -TERM "$PPID"; exit 1; fi
    if [ "$cmd" = shutdown ] && knob shutdown_late; then
      rm -f "$FAKE_DIR/stack$id.up"; echo 2 >"$FAKE_DIR/stop_pending$id"; kill -TERM "$PPID"; exit 1
    fi
    rm -f "$FAKE_DIR/stop_pending$id"
    ! knob stop_fails || exit 1
    if knob plant_on_stop; then
      { read -r link; read -r to; } <"$FAKE_DIR/plant_on_stop"
      rm -rf "$link"; ln -s "$to" "$link"
    fi
    rm -f "$FAKE_DIR/stack$id.up"; touch "$FAKE_DIR/ct$id.stopped"
    if knob signal_after_stop; then kill -TERM "$PPID"; fi ;;
  start)
    [ "$1" != 190 ] || exit 99
    ! knob start_fails || exit 1
    if knob "stop_pending$1" || ! knob "ct$1.stopped"; then echo "CT $1 already running" >&2; exit 1; fi
    rm -f "$FAKE_DIR/ct$1.stopped"
    if knob plant_tmp_on_start && [ -f "$FAKE_DIR/mktemp.log" ]; then
      while read -r p; do echo planted >"$p"; done <"$FAKE_DIR/mktemp.log"
    fi ;;
  exec)
    id=$1; shift; [ "$1" = -- ] && shift
    if [ "$id" = 190 ]; then
      [ "$*" = "curl -fsS --max-time 10 http://127.0.0.1:8096/api/v1/healthz" ] || { echo "fake pct: $* in production" >&2; exit 99; }
      ! knob prod_health_fails || exit 7
      cat "$FAKE_DIR/health190.json"; exit 0
    fi
    if knob "ct$id.stopped"; then echo "CT $id not running" >&2; exit 1; fi
    d=$(deploy "$id")
    case "$1" in
      docker)
        case "$2" in
          version) ! knob nodocker || exit 1; echo 29.9.0 ;;
          ps)
            if [ -e "$FAKE_DIR/stack$id.up" ]; then echo slouchcat; fi
            # docker ps --filter label=com.docker.compose.project=slouchcat sees only the project.
            if knob foreign_container && [[ "$*" != *label=com.docker.compose.project=slouchcat* ]]; then echo other-app; fi ;;
          *) exit 98 ;;
        esac ;;
      test) ! knob nopodcast ;;
      curl)
        [ -e "$FAKE_DIR/stack$id.up" ] || exit 7
        ! knob health_never || exit 7
        if [ -f "$FAKE_DIR/health$id.json" ]; then cat "$FAKE_DIR/health$id.json"; exit 0; fi
        jq -nc --arg v "$(envval "$d/.env" SLOUCHCAT_VERSION)" --arg s "$(own "$d" slouchcat SLOUCHCAT_SANDBOX)" \
          --arg n "$(own "$d" slouchcat SLOUCHCAT_INSTANCE_NAME)" \
          '{status: "ok", version: $v, sandbox: ($s == "on"), instanceName: $n}' ;;
      bash)
        # bash -c '<cd and docker compose>' _ <deploy> <compose args...>
        shift 4; [ "$1" = /opt/slouchcat/deploy ] || exit 97; shift
        case "$1" in
          down)
            envval "$d/.env" COMPOSE_FILE >"$FAKE_DIR/down$id.list"
            knob down_noop || rm -f "$FAKE_DIR/stack$id.up" ;;
          up)
            ! knob up_fails || exit 1
            touch "$FAKE_DIR/stack$id.up"
            if knob kill_reader_on_up; then
              pid=$(cat "$FAKE_DIR/reader.pid"); kill "$pid"
              while [ -e "/proc/$pid" ] && [ "$(awk '{print $3}' "/proc/$pid/stat" 2>/dev/null)" != Z ]; do sleep 0.05; done
            fi ;;
          config)
            files=$(envval "$d/.env" COMPOSE_FILE)
            filter='.'; ! knob config_jq || filter=$(cat "$FAKE_DIR/config_jq")
            jq -n --arg v "$(envval "$d/.env" SLOUCHCAT_VERSION)" --arg uv "$(envval "$d/.env" SLOUCHCAT_UPDATER_VERSION)" \
              --arg key "$(envval "$d/.env" SLOUCHCAT_TMDB_API_KEY)" --arg s "$(own "$d" slouchcat SLOUCHCAT_SANDBOX)" \
              --arg n "$(own "$d" slouchcat SLOUCHCAT_INSTANCE_NAME)" --arg c "$(own "$d" slouchcat SLOUCHCAT_UPDATE_CHANNEL)" \
              --arg uc "$(own "$d" updater SLOUCHCAT_UPDATE_CHANNEL)" --arg files ":$files:" '
              {name: "slouchcat", services: ({slouchcat: {image: ("ghcr.io/slouchcat/slouchcat:" + $v),
                environment: ({SLOUCHCAT_TMDB_API_KEY: $key, SLOUCHCAT_SANDBOX: $s, SLOUCHCAT_INSTANCE_NAME: $n}
                  + (if $c == "" then {} else {SLOUCHCAT_UPDATE_CHANNEL: $c} end)),
                volumes: ([{type: "bind", source: "/srv/media", target: "/media", read_only: true}]
                  + (if ($files | contains(":compose.podcasts.yaml:")) then
                      [{type: "bind", source: "/srv/media/nas/Audiobookshelf/Podcast", target: "/media/nas/Audiobookshelf/Podcast"}]
                    else [] end)
                  + (if ($files | contains(":compose.recordings.yaml:")) then
                      [{type: "bind", source: "/srv/recordings", target: "/recordings"}]
                    else [] end))}}
              + (if ($files | contains(":compose.updater.yaml:")) then
                  {updater: {image: ("ghcr.io/slouchcat/slouchcat-updater:" + $uv),
                    environment: (if $uc == "" then {} else {SLOUCHCAT_UPDATE_CHANNEL: $uc} end)}}
                else {} end))}' | jq "$filter" ;;
          *) exit 96 ;;
        esac ;;
      *) echo "fake pct: unexpected command in CT $id: $*" >&2; exit 95 ;;
    esac ;;
  *) echo "fake pct: unexpected $cmd" >&2; exit 2 ;;
esac
EOF

# zfs knobs: drift (production changes at the snapshot), companion_at_snapshot (an order for the
# multicast companion runs at the snapshot), destroy_fails, snap_exists, signal_on_destroy (an INT
# to the script once the snapshot is gone).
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
  list)
    full=${*: -1}
    if [[ "$full" != *@* ]]; then
      # zfs list -H -t snapshot -o name -d 1 <dataset>: its snapshots.
      for d in "$(mnt "$full")"/.zfs/snapshot/*; do [ ! -d "$d" ] || echo "$full@${d##*/}"; done
      exit 0
    fi
    [ ! -e "$FAKE_DIR/snap_exists" ] || exit 0
    [ -d "$(mnt "${full%@*}")/.zfs/snapshot/${full#*@}" ] ;;
  snapshot)
    full=$2 src=$(mnt "${2%@*}") dest=$(mnt "${2%@*}")/.zfs/snapshot/${2#*@}
    mkdir -p "$dest"
    (cd "$src" && tar --exclude=./.zfs -cf - .) | (cd "$dest" && tar -xf -)
    if [ -e "$FAKE_DIR/drift" ]; then
      sed -i 's/^SLOUCHCAT_VERSION=.*/SLOUCHCAT_VERSION=9.9.9/' "$dest/opt/slouchcat/deploy/.env"
    fi
    if [ -e "$FAKE_DIR/companion_at_snapshot" ]; then
      echo '{"direction":"on","phase":"preparing"}' >"$dest/opt/slouchcat/deploy/updater/multicast.json"
    fi
    echo "$full" >>"$FAKE_DIR/snapshots.live" ;;
  destroy)
    [ ! -e "$FAKE_DIR/destroy_fails" ] || exit 1
    full=$2
    rm -rf "$(mnt "${full%@*}")/.zfs/snapshot/${full#*@}"
    grep -vxF "$full" "$FAKE_DIR/snapshots.live" >"$FAKE_DIR/snapshots.tmp" || true
    mv "$FAKE_DIR/snapshots.tmp" "$FAKE_DIR/snapshots.live"
    if [ -e "$FAKE_DIR/signal_on_destroy" ]; then kill -INT "$PPID"; fi ;;
  *) exit 2 ;;
esac
EOF

# rsync knobs: rsync_fails, signal_on_env_copy (a TERM to the script right after .env is copied).
# Each call notes its CPU niceness and I/O class in rsync.prio.
cat >"$work/bin/rsync" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf 'rsync %s\n' "$*" >>"$FAKE_LOG"
printf 'nice %s io %s\n' "$(nice)" "$(ionice -p $$ 2>/dev/null | cut -d: -f1 || echo none)" >>"$FAKE_DIR/rsync.prio"
[ ! -e "$FAKE_DIR/rsync_fails" ] || exit 23
"$REAL_RSYNC" "$@"
if [ -e "$FAKE_DIR/signal_on_env_copy" ]; then
  for a in "$@"; do
    if [[ "$a" == */.env ]]; then kill -TERM "$PPID"; break; fi
  done
fi
EOF

# mktemp: the real one; notes each path it made in mktemp.log.
REAL_MKTEMP=$(command -v mktemp)
export REAL_MKTEMP
cat >"$work/bin/mktemp" <<'EOF'
#!/usr/bin/env bash
out=$("$REAL_MKTEMP" "$@") || exit
[ -z "${FAKE_DIR:-}" ] || echo "$out" >>"$FAKE_DIR/mktemp.log"
echo "$out"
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
  echo "# an old compose.yaml" >"$P/compose.yaml.bak-vor-1.44.0"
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
  TM191=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-191-disk-0
  T191=$TM191/opt/slouchcat/deploy
  T192=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-192-disk-0/opt/slouchcat/deploy
  PROD_SUM=$(tree_sum "$PROD")
}
# reseal: production was changed on purpose by the case; its checksum starts again from here.
reseal() { PROD_SUM=$(tree_sum "$PROD"); }
# tree_sum <dir>: names, modes, sizes and contents below dir, without the snapshots.
tree_sum() {
  (cd "$1" && find . -path ./.zfs -prune -o -printf '%p %m %s %l\n' | sort && find . -path ./.zfs -prune -o -type f -print0 | sort -z | xargs -0 md5sum) | md5sum
}
OUT=
RC=0
run() { # run <case> <arguments of refresh.sh...>
  OUT=$C/out-$1.txt
  RC=0
  bash "$script" "${@:2}" >"$OUT" 2>&1 || RC=$?
}
# run_split <case> <arguments...>: like run, stdout and stderr apart ($OUT_ERR); $OUT holds both.
OUT_ERR=
run_split() {
  OUT_ERR=$C/err-$1.txt
  RC=0
  bash "$script" "${@:2}" >"$C/stdout-$1.txt" 2>"$OUT_ERR" || RC=$?
  OUT=$C/out-$1.txt
  cat "$C/stdout-$1.txt" "$OUT_ERR" >"$OUT"
}
expect_err() { # expect_err <case> <pattern> [present|absent]: on stderr of run_split
  if grep -qE -- "$2" "$OUT_ERR"; then
    [ "${3:-present}" = present ] && { pass "$1"; return; }
  else
    [ "${3:-present}" = absent ] && { pass "$1"; return; }
  fi
  fail "$1: '$2' ${3:-present} expected on stderr" "$OUT_ERR"
}
# run_pipe <case> <arguments...>: the run writes into a pipe whose reader a fake kills (a dropped
# ssh connection); what the reader got is in $OUT.
run_pipe() {
  OUT=$C/out-$1.txt
  RC=0
  rm -f "$C/fifo"
  mkfifo "$C/fifo"
  cat "$C/fifo" >"$OUT" &
  echo $! >"$FAKE_DIR/reader.pid"
  bash "$script" "${@:2}" >"$C/fifo" 2>&1 || RC=$?
  wait "$(cat "$FAKE_DIR/reader.pid")" 2>/dev/null || true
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
# refused <case> <pattern> <arguments...>: the run stops with that message and changes nothing.
refused() {
  run "$1" "${@:3}"
  expect_rc "$1" nonzero
  expect_out "$1 says why" "$2"
  expect_calls "$1 copies nothing" '^rsync' absent
  invariants "$1"
}
# The invariants of every run: production unchanged and only read, no snapshot left, no secret
# in the output, the target not left stopped.
invariants() {
  local name=$1 bad
  [ "$(tree_sum "$PROD")" = "$PROD_SUM" ] && pass "$name: production's files unchanged" || fail "$name: production's files changed"
  bad=$(grep -E '^pct .*\b190\b' "$FAKE_LOG" | grep -vxE 'pct config 190|pct exec 190 -- curl -fsS --max-time 10 http://127.0.0.1:8096/api/v1/healthz' || true)
  [ -z "$bad" ] && pass "$name: pct reads production only" || fail "$name: pct writes production: $bad"
  bad=$(grep -E '^zfs .*subvol-190' "$FAKE_LOG" |
    grep -vE '^zfs get -H -o value mountpoint rpool/data/subvol-190-disk-0$|^zfs list -H -t snapshot -o name -d 1 rpool/data/subvol-190-disk-0$|^zfs (list -H -t snapshot -o name|snapshot|destroy) rpool/data/subvol-190-disk-0@slouchcat-refresh-(test|dev)-[0-9]{8}T[0-9]{6}Z$' || true)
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
  if grep -qE '^pct (shutdown|stop) ' "$FAKE_LOG" && ls "$FAKE_DIR"/ct*.stopped >/dev/null 2>&1 && [ ! -e "$FAKE_DIR/start_fails" ]; then
    fail "$name: the script left a target container stopped"
  else
    pass "$name: no target container left stopped"
  fi
  bad=$(find "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data" -path '*/.zfs' -prune -o \( -name '*.env.refresh*' -o -name '.env.refresh-incoming*' \) -print)
  [ -z "$bad" ] && pass "$name: no incoming or temporary .env file left" || fail "$name: left: $bad"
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
expect_path "1 no compose.yaml.bak-*" "$T191/compose.yaml.bak-vor-1.44.0" missing
expect_path "1 a compose file outside COMPOSE_FILE is not copied" "$T191/compose.nvidia.yaml" missing
expect_path "1 nor compose.podcasts.yaml, which test leaves out of its COMPOSE_FILE" "$T191/compose.podcasts.yaml" missing
expect_path "1 compose.updater.yaml is copied for test" "$T191/compose.updater.yaml" exists
bad=$(grep -v '^nice 19 io idle$' "$FAKE_DIR/rsync.prio" || true)
[ -s "$FAKE_DIR/rsync.prio" ] && [ -z "$bad" ] && pass "1 every rsync runs with niceness 19 and the idle I/O class" || fail "1 rsync priority: $(sort -u "$FAKE_DIR/rsync.prio" | tr '\n' ' ')"
expect_out "1 no snapshot of an earlier refresh" 'ok +no snapshot of an earlier refresh is left'
expect_file "1 compose.env.yaml stays the target's" "$T191/compose.env.yaml" 'SLOUCHCAT_INSTANCE_NAME: "Test"'
expect_out "1 bolt (a) proven" 'ok +bolt \(a\): .*SLOUCHCAT_SANDBOX: "on"'
expect_out "1 bolt (b) proven" 'ok +bolt \(b\): config/sandbox-required'
expect_out "1 bolt (c) proven" 'ok +bolt \(c\): SLOUCHCAT_SANDBOX=on, name Test, image ghcr.io/slouchcat/slouchcat:1.45.0'
expect_out "1 bolt (c) sees the same channel in server and updater" 'channel candidate \(server\) and candidate \(updater'
expect_out "1 health proven" 'ok +healthz: version 1.45.0, sandbox true, name Test'
expect_calls "1 the stack is started" '^pct exec 191 -- bash -c .* up -d$'
expect_calls "1 the snapshot is destroyed" '^zfs destroy rpool/data/subvol-190-disk-0@slouchcat-refresh-test-'
[ -e "$FAKE_DIR/stack191.up" ] && pass "1 the stack runs at the end" || fail "1 the stack does not run"
# The order of a run: the marker before the first copy, .env in place before the compose files,
# the target stopped while written.
order=$(grep -E '^rsync |^pct (shutdown|start) 191' "$FAKE_LOG" | awk '$1 == "pct" { print $1, $2; next } { print $1, $NF }' | sed -E "s#$T191/##" | tr '\n' ';')
[[ "$order" == "pct shutdown;rsync config/;rsync cache/;rsync .env.refresh-incoming;rsync ;pct start;" ]] &&
  pass "1 order: stop CT, config, cache, .env as incoming, compose files, start CT" || fail "1 order: $order"
# 1b. A second refresh of the same target: --delete removes what the copy had and production not,
#     and nothing of the copy's own updater state or backups survives (J-1).
echo stale >"$T191/config/stale.json"
echo '{"phase":"pulling","from":"1.45.0","to":"1.46.0"}' >"$T191/updater/state.json"
echo '{"version":"1.45.0"}' >"$T191/updater/server.json"
echo '{}' >"$T191/updater/self-update.json"
echo tok >"$T191/updater/token"
echo "SLOUCHCAT_VERSION=1.44.1" >"$T191/.env.bak-vor-1.45.0"
echo "# old" >"$T191/compose.yaml.bak-vor-1.45.0"
echo "# old" >"$T191/compose.updater.yaml.bak-vor-1.45.0"
echo "# left by an older copy" >"$T191/compose.podcasts.yaml"
: >"$FAKE_LOG"
run 1b test --target-version 1.45.0
expect_rc "1b second refresh" 0
invariants "1b"
expect_path "1b a compose.podcasts.yaml of an earlier copy is removed" "$T191/compose.podcasts.yaml" missing
expect_out "1b says so" 'ok +compose.podcasts.yaml of an earlier copy removed'
expect_path "1b --delete inside config/" "$T191/config/stale.json" missing
expect_path "1b the marker survives the copy" "$T191/config/sandbox-required" exists
expect_calls "1b stops the running stack first" '^pct exec 191 -- bash -c .* down$'
expect_path "1b updater/ stays" "$T191/updater" exists
left=$(find "$T191/updater" -mindepth 1 -printf '%f ')
[ -z "$left" ] && pass "1b updater/ holds no state of the last copy" || fail "1b updater/ holds: $left"
left=$(find "$T191" -maxdepth 1 -name '*.bak-*' -printf '%f ')
[ -z "$left" ] && pass "1b no backup of the last copy is left" || fail "1b backups left: $left"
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
expect_path "2 dev gets no compose.updater.yaml" "$T192/compose.updater.yaml" missing
expect_path "2 nor compose.podcasts.yaml" "$T192/compose.podcasts.yaml" missing
expect_out "2 names what is not copied" 'compose.yaml compose.ct.yaml compose.intel.yaml \(not copied: compose.updater.yaml compose.podcasts.yaml,'
# ... dev as dev-deploy.sh leaves it, with an updater of its own (concept 33): the stack goes down with
# the old .env, whose list names that updater, and a refresh by hand leaves dev without one: not in
# the list, its folder emptied, its compose file gone.
mkdir -p "$T192/updater" && echo '{"phase":"waiting"}' >"$T192/updater/state.json"
echo "# left by an older copy" >"$T192/compose.updater.yaml"
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.updater.yaml:compose.env.yaml#' "$T192/.env"
run 2b dev
expect_rc "2b dev again" 0
expect_file "2b the stack goes down with the updater in its list" "$FAKE_DIR/down192.list" '^compose.yaml:compose.ct.yaml:compose.updater.yaml:compose.env.yaml$'
expect_file "2b the new list has no updater" "$T192/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.intel.yaml:compose.env.yaml$'
expect_out "2b dev runs without an updater" 'ok +bolt \(c\): SLOUCHCAT_SANDBOX=on, name Dev, .*no updater'
expect_path "2b a compose.updater.yaml of an earlier copy is removed from dev" "$T192/compose.updater.yaml" missing
[ -z "$(ls -A "$T192/updater")" ] && pass "2b the updater folder of dev is emptied" || fail "2b updater/ of dev holds state"

# 3. Production below 1.45.0 without the flag: aborts before anything is copied.
setup 1.44.1
run 3 test
expect_rc "3 source 1.44.1 without --target-version" nonzero
invariants "3"
expect_out "3 names the reason" 'has no sandbox mode .*--target-version 1.45.0'
expect_calls "3 takes no snapshot" '^zfs snapshot' absent
expect_calls "3 copies nothing" '^rsync' absent
expect_calls "3 stops nothing" ' down$|^pct (shutdown|stop) ' absent

# 4. A target version below the source's, and ones that are not X.Y.Z.
setup 1.46.0
run 4 test --target-version 1.45.0
expect_rc "4 --target-version below the source" nonzero
expect_out "4 names the reason" 'lower than production'
expect_calls "4 copies nothing" '^rsync' absent
run 4b test --target-version 1.46
expect_rc "4b --target-version not X.Y.Z" nonzero
expect_calls "4b takes no snapshot" '^zfs snapshot' absent
run 4c test --target-version 01.46.0
expect_rc "4c --target-version with a leading zero" nonzero
expect_out "4c names the form" 'must be a plain X.Y.Z'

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

# 6. Counter-proof 2: docker compose config does not show what it must; nothing starts.
# bolt_c <case> <target> <jq filter> <pattern of the refusal>
bolt_c() {
  setup 1.45.0
  printf '%s\n' "$3" >"$FAKE_DIR/config_jq"
  run "$1" "$2"
  expect_rc "$1" nonzero
  expect_out "$1 says why" "$4"
  expect_calls "$1 starts nothing" ' up -d$' absent
  expect_out "$1 never says ok for bolt (c)" 'ok +bolt \(c\)' absent
  invariants "$1"
}
bolt_c 6 test '.services.slouchcat.environment.SLOUCHCAT_SANDBOX = "off"' 'FAIL +bolt \(c\): docker compose config shows SLOUCHCAT_SANDBOX=off'
bolt_c 6b test '.services.slouchcat.environment.SLOUCHCAT_INSTANCE_NAME = "Produktiv"' 'shows the instance name Produktiv, not Test'
bolt_c 6c test '.services.slouchcat.image = "ghcr.io/slouchcat/slouchcat:1.44.1"' 'shows the image ghcr.io/slouchcat/slouchcat:1.44.1, not version 1.45.0'
bolt_c 6d test '.services.slouchcat.volumes[0].read_only = false' 'media mount /media writable'
bolt_c 6e test '.services.slouchcat.volumes += [{type: "bind", source: "/srv/media/nas/x", target: "/media/nas/x"}]' 'mounts more below /media'
bolt_c 6f test '.services.updater.environment.SLOUCHCAT_UPDATE_CHANNEL = "stable"' 'channels server=candidate updater=stable'
bolt_c 6g test '.services.updater.image = "ghcr.io/slouchcat/slouchcat-updater:1.44.1"' 'shows the updater image ghcr.io/slouchcat/slouchcat-updater:1.44.1'
bolt_c 6h dev '.services.updater = {image: "ghcr.io/slouchcat/slouchcat-updater:1.45.0"}' 'shows an updater service on dev'
bolt_c 6i test '.name = "slouchcat-copy"' 'shows the project slouchcat-copy, not slouchcat'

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
# ... a wrong name, a wrong version, no answer at all, and an answer that does not parse.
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
setup 1.45.0
echo 'not json' >"$FAKE_DIR/health191.json"
run 7e test
expect_rc "7e health that does not parse" nonzero
expect_out "7e names it" 'health answer of CT 191 does not parse'
[ ! -e "$FAKE_DIR/stack191.up" ] && pass "7e the stack is down" || fail "7e the stack still runs"
# ... docker compose up fails: the remedy, never compose's own messages.
setup 1.45.0
touch "$FAKE_DIR/up_fails"
run 7f test
expect_rc "7f docker compose up fails" nonzero
expect_out "7f names the command to see why" "see them, starting nothing, with: pct exec 191 -- bash -c 'cd /opt/slouchcat/deploy && docker compose up --no-start'"
[ ! -e "$FAKE_DIR/stack191.up" ] && pass "7f nothing runs" || fail "7f the stack runs"
invariants "7f"

# 8. An install or a migration on production, and updater files that cannot be read.
setup 1.45.0
echo '{"phase":"pulling","from":"1.45.0","to":"1.46.0"}' >"$P/updater/state.json"
reseal
refused 8 'the updater is installing \(phase pulling\)' test
setup 1.45.0
echo '{"version":"1.45.0","schemaBefore":80}' >"$P/updater/server.json"
reseal
refused 8b 'migration in progress' test
setup 1.45.0
echo '{"phase":"done","rollingBack":true}' >"$P/updater/state.json"
reseal
refused 8c 'rolling an install back' test
setup 1.45.0
echo '{"phase":' >"$P/updater/state.json"
reseal
refused 8d 'updater/state.json does not parse' test
setup 1.45.0
rm "$P/updater/server.json"
reseal
refused 8e 'no updater/server.json' test
setup 1.45.0
echo '{"version":"1.44.1","migratedAt":"2026-11-29T10:00:00Z"}' >"$P/updater/server.json"
reseal
refused 8f "server.json describes version '1.44.1', the server answers 1.45.0" test
# ... nor an order for the multicast companion (concept 33), its way back included: production's
# .env may name half of it. The phases are those of CompanionPhase.Running().
for phase in checking preparing starting restarting waiting removing; do
  setup 1.45.0
  echo '{"direction":"on","phase":"'"$phase"'","envBackup":".env.bak-vor-multicast-an"}' >"$P/updater/multicast.json"
  reseal
  refused "8g-$phase" "production: the updater is switching the multicast companion on or off \\(phase $phase\\)" test
  expect_calls "8g-$phase takes no snapshot" '^zfs snapshot' absent
done
setup 1.45.0
echo '{"direction":"on","phase":"restarting","rollingBack":true}' >"$P/updater/multicast.json"
reseal
refused 8h 'switching the multicast companion' dev
setup 1.45.0
echo '{"phase":' >"$P/updater/multicast.json"
reseal
refused 8i 'updater/multicast.json does not parse' test
for phase in idle 'done' rolled_back failed; do
  setup 1.45.0
  echo '{"direction":"off","phase":"'"$phase"'"}' >"$P/updater/multicast.json"
  reseal
  run "8j-$phase" test
  expect_rc "8j-$phase an order that ended" 0
  expect_out "8j-$phase says so" "ok +production: updater/multicast.json names no running order \\(phase $phase\\)"
  expect_path "8j-$phase multicast.json is not copied" "$T191/updater/multicast.json" missing
  expect_path "8j-$phase no socket folder without compose.multicast.yaml" "$T191/multicast" missing
  invariants "8j-$phase"
done
# ... an order that begins between the checks and the snapshot stops the run as well.
setup 1.45.0
touch "$FAKE_DIR/companion_at_snapshot"
run 8k test
expect_rc "8k an order in the snapshot" nonzero
expect_out "8k says why" 'snapshot: the updater is switching the multicast companion on or off \(phase preparing\)'
expect_calls "8k copies nothing" '^rsync' absent
invariants "8k"

# 9. --dry-run changes nothing.
setup 1.44.1
T_SUM=$(tree_sum "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-191-disk-0")
run 9 test --target-version 1.45.0 --dry-run
expect_rc "9 dry run" 0
invariants "9"
expect_out "9 says nothing changed" 'dry run of test done: all checks passed, nothing changed'
expect_calls "9 takes no snapshot" '^zfs snapshot' absent
expect_calls "9 copies nothing" '^rsync' absent
expect_calls "9 stops and starts nothing" ' (down|up -d)$|^pct (shutdown|stop|start) ' absent
expect_out "9 names only the files of the target's COMPOSE_FILE" 'then compose.yaml compose.ct.yaml compose.intel.yaml compose.updater.yaml \(the files of the target'
[ "$(tree_sum "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-191-disk-0")" = "$T_SUM" ] && pass "9 the target is unchanged" || fail "9 the target changed"
run 9b test --dry-run
expect_rc "9b dry run still applies the version rule" nonzero
run 9c --help
expect_rc "9c --help" 0
expect_out "9c --help prints the options" '^  --no-start '
expect_out "9c --help names --target-version" '^  --target-version '

# 10. A failure after the snapshot: the snapshot goes all the same.
setup 1.45.0
touch "$FAKE_DIR/rsync_fails"
run 10 test
expect_rc "10 rsync fails" nonzero
invariants "10"
expect_calls "10 the snapshot was taken" '^zfs snapshot'
expect_calls "10 and destroyed" '^zfs destroy'
expect_calls "10 starts nothing" ' up -d$' absent
expect_calls "10 the target is started again" '^pct start 191$'
# The marker lies before the first byte is copied (N-2): this first refresh fails at the first rsync.
expect_path "10 the marker is in the target although nothing was copied" "$T191/config/sandbox-required" exists
expect_path "10 nothing of production arrived" "$T191/config/slouchcat.db" missing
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
# ... a snapshot of that name exists already.
setup 1.45.0
touch "$FAKE_DIR/snap_exists"
run 10d test
expect_rc "10d the snapshot name is taken" nonzero
expect_out "10d says so" 'exists already; not touching it'
expect_calls "10d takes no snapshot" '^zfs snapshot' absent
expect_calls "10d destroys nothing" '^zfs destroy' absent
expect_calls "10d the target is started again" '^pct start 191$'
# ... a second signal while the exit handler cleans up does not cut it short (J-4).
setup 1.45.0
touch "$FAKE_DIR/rsync_fails" "$FAKE_DIR/signal_on_destroy"
run 10e test
expect_rc "10e a signal during the clean-up" nonzero
expect_calls "10e the target is started again" '^pct start 191$'
expect_out "10e the clean-up ends with its last line" 'refresh of test FAILED'
invariants "10e"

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
expect_out "12 names the lock" 'another refresh runs .*shared by test and dev'
run 12b prod
expect_rc "12b an unknown target" nonzero
run 12c 190
expect_rc "12c a number as target" nonzero
setup 1.45.0
touch "$FAKE_DIR/ct191.stopped"
run 12d test
expect_rc "12d the target does not run" nonzero
expect_out "12d names the remedy" 'start it \(pct start 191\) and run again'
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:../etc/compose.x.yaml#' "$P/.env"
reseal
refused 12e 'only compose\*.yaml without a path' test
setup 1.45.0
echo 1024 >"$FAKE_DIR/avail"
refused 12f 'not enough space in CT 191' test
setup 1.45.0
sed -i 's#^PODCAST_DIR=.*#PODCAST_DIR=/mnt/podcasts#' "$P/.env"
reseal
refused 12g 'PODCAST_DIR does not lie below its MEDIA_DIR' test
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.ct.yaml#' "$P/.env"
reseal
refused 12h 'test needs the updater' test
run 12i dev
expect_rc "12i dev without the updater is fine" 0
expect_file "12i COMPOSE_FILE of dev" "$T192/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.env.yaml$'
setup 1.45.0
echo 'lxc.idmap: u 0 100000 65536' >>"$FAKE_DIR/ct191.conf"
refused 12j 'own lxc.idmap' test
setup 1.45.0 1.44.1
refused 12k 'the updater of test would run' test
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.yaml:compose.updater.yaml#' "$P/.env"
reseal
refused 12l 'names compose.yaml twice' test
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.updater.yaml:compose.env.yaml#' "$P/.env"
reseal
refused 12m "names compose.env.yaml, the target's own file" test
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.updater.yaml:compose.extra.yaml#' "$P/.env"
reseal
refused 12n 'production has no regular file compose.extra.yaml' test
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.updater.yaml:compose.yaml.bak-vor-1.44.0.yaml#' "$P/.env"
echo x >"$P/compose.yaml.bak-vor-1.44.0.yaml"
reseal
refused 12o 'a backup of the updater' test
setup 1.45.0
touch "$FAKE_DIR/nodocker"
refused 12p 'Docker does not answer in CT 191' test
setup 1.45.0
touch "$FAKE_DIR/nopodcast"
refused 12q "does not see production's podcast folder" test

# 13. Risk R-7: production on the candidate channel is a warning, not a stop.
setup 1.45.0
echo 'SLOUCHCAT_UPDATE_CHANNEL=candidate' >>"$P/.env"
reseal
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

# 15. A symbolic link planted inside the target never leads a write out of it (H-2).
setup 1.45.0
ln -s "$P/config" "$T191/config"
refused 15 'config in CT 191 is a symbolic link' test
expect_calls "15 takes no snapshot" '^zfs snapshot' absent
setup 1.45.0
mv "$T191" "$T191.real"
ln -s "$P" "$T191"
refused 15b 'opt/slouchcat/deploy in CT 191 is a symbolic link' test
setup 1.45.0
mv "$TM191/opt" "$TM191/opt-real"
ln -s "$TM191/opt-real" "$TM191/opt"
refused 15c 'opt/slouchcat/deploy in CT 191 resolves to .*/opt-real/slouchcat/deploy' test
# ... one planted at the last moment, while the container stops: the check right before the
# first write sees it.
setup 1.45.0
printf '%s\n%s\n' "$T191/config" "$P/config" >"$FAKE_DIR/plant_on_stop"
run 15d test
expect_rc "15d a link planted while the target stops" nonzero
expect_out "15d names it" 'config in CT 191 is a symbolic link'
expect_calls "15d copies nothing" '^rsync' absent
expect_calls "15d the target is started again" '^pct start 191$'
invariants "15d"

# 16. The script dies right after production's .env is copied (H-1): the target holds the marker,
#     no .env below 1.45.0 and no incoming file; the snapshot is gone.
expect_no_old_env() { # expect_no_old_env <case>
  local v
  if [ ! -e "$T191/.env" ]; then pass "$1: no .env in the target"; return; fi
  v=$(awk -F= '$1 == "SLOUCHCAT_VERSION" { print $2 }' "$T191/.env")
  [ "$v" = 1.45.0 ] && pass "$1: .env of the target names $v" || fail "$1: .env of the target names '$v'"
  grep -q '^COMPOSE_FILE=.*compose.env.yaml$' "$T191/.env" && pass "$1: .env lists compose.env.yaml" || fail "$1: .env without compose.env.yaml"
}
setup 1.44.1
touch "$FAKE_DIR/signal_on_env_copy"
run 16 test --target-version 1.45.0
expect_rc "16 a signal after the copy of .env (first refresh)" nonzero
expect_path "16 the marker is in the target" "$T191/config/sandbox-required" exists
expect_no_old_env "16"
expect_path "16 no compose.yaml without its .env" "$T191/compose.yaml" missing
expect_calls "16 starts nothing" ' up -d$' absent
invariants "16"
setup 1.44.1
run 16b-first test --target-version 1.45.0
touch "$FAKE_DIR/signal_on_env_copy"
run 16b test --target-version 1.45.0
expect_rc "16b a signal after the copy of .env (second refresh)" nonzero
expect_path "16b the marker is in the target" "$T191/config/sandbox-required" exists
expect_no_old_env "16b"
invariants "16b"

# 17. The output pipe closes while the stack starts (a dropped ssh connection): the clean-up runs
#     all the same and stops the stack again (J-4).
setup 1.45.0
touch "$FAKE_DIR/kill_reader_on_up" "$FAKE_DIR/health_never"
run_pipe 17 test
expect_rc "17 a dropped connection, then no health answer" nonzero
[ ! -e "$FAKE_DIR/stack191.up" ] && pass "17 the stack is down although nobody reads the output" || fail "17 the stack still runs"
expect_calls "17 the clean-up stopped it" ' down$'
invariants "17"

# 18. Containers that still run after down, or outside the project (M-2).
setup 1.45.0
run 18-first test
touch "$FAKE_DIR/down_noop"
: >"$FAKE_LOG"
run 18 test
expect_rc "18 the stack does not go down" nonzero
expect_out "18 names what runs" 'containers run in CT 191 after docker compose down: slouchcat'
expect_calls "18 copies nothing" '^rsync' absent
expect_calls "18 does not stop the container" '^pct (shutdown|stop) ' absent
rm -f "$FAKE_DIR/down_noop" "$FAKE_DIR/stack191.up"
touch "$FAKE_DIR/foreign_container"
refused 18b 'containers run in CT 191 after docker compose down: other-app' test

# 19. Production's side: no .env, no health, a health answer that does not parse, a .env that
#     names another version, odd forms of .env (j-14), a profile and a project name (L-5).
setup 1.45.0
rm "$P/.env"
reseal
refused 19 'production has no /opt/slouchcat/deploy/.env' test
setup 1.45.0
touch "$FAKE_DIR/prod_health_fails"
refused 19b 'production does not answer' test
setup 1.45.0
echo '<html>' >"$FAKE_DIR/health190.json"
refused 19c 'the health answer of production does not parse' test
setup 1.45.0
sed -i 's/^SLOUCHCAT_VERSION=.*/SLOUCHCAT_VERSION=1.44.1/' "$P/.env"
reseal
refused 19d "names SLOUCHCAT_VERSION '1.44.1', the server answers 1.45.0" test
setup 1.45.0
sed -i 's/$/\r/' "$P/.env"
reseal
refused 19e 'Windows line ends' test
setup 1.45.0
sed -i 's/^TZ=/export TZ=/' "$P/.env"
reseal
refused 19f 'lines that start with export' test
setup 1.45.0
sed -i 's/^SLOUCHCAT_VERSION=.*/SLOUCHCAT_VERSION="1.45.0" # pinned by the updater/' "$P/.env"
reseal
run 19g test
expect_rc "19g a comment after a quoted value" 0
expect_out "19g reads the version" "production's .env: SLOUCHCAT_VERSION=1.45.0$"
setup 1.45.0
sed -i 's/^MEDIA_DIR=.*/MEDIA_DIR="\/srv\/media/' "$P/.env"
reseal
refused 19h 'the line MEDIA_DIR= cannot be read safely' test
setup 1.45.0
printf 'COMPOSE_PROFILES=https\nCOMPOSE_PROJECT_NAME=family\n' >>"$P/.env"
reseal
run 19i test
expect_rc "19i production with a profile and a project name" 0
expect_file "19i no profile in the copy" "$T191/.env" '^COMPOSE_PROFILES=' absent
expect_file "19i no project name in the copy" "$T191/.env" '^COMPOSE_PROJECT_NAME=' absent
expect_out "19i says so" 'COMPOSE_PROFILES removed from the copy'
invariants "19i"

# 20. A tool missing on the host (J-2): named with the remedy before anything runs.
setup 1.45.0
mkdir -p "$C/bin-nojq"
for t in pct zfs rsync flock; do ln -s "$work/bin/$t" "$C/bin-nojq/$t"; done
for t in realpath find awk; do ln -s "$(command -v "$t")" "$C/bin-nojq/$t"; done
OUT=$C/out-20.txt RC=0
PATH=$C/bin-nojq "$BASH" "$script" test >"$OUT" 2>&1 || RC=$?
expect_rc "20 jq missing" nonzero
expect_out "20 names jq and the remedy" 'this host has no jq: apt install jq'
expect_calls "20 runs nothing" '^(pct|zfs|rsync|flock) ' absent

# 21. A snapshot of ours left from a run killed hard (N-1): named with the command, never destroyed;
#     the run goes on, the dry run shows it too.
setup 1.45.0
stale=slouchcat-refresh-dev-20261101T000000Z
mkdir -p "$PROD/.zfs/snapshot/$stale" "$PROD/.zfs/snapshot/daily-20261128"
run 21 test --dry-run
expect_rc "21 dry run with a stale snapshot" 0
expect_out "21 warns with the exact command" "WARN +.*remove it by hand: zfs destroy rpool/data/subvol-190-disk-0@$stale$"
expect_out "21 a snapshot of another name is not ours" 'daily-20261128' absent
run 21b test
expect_rc "21b the refresh goes on" 0
expect_out "21b warns as well" "WARN +a snapshot of an earlier refresh is left on production's disk: rpool/data/subvol-190-disk-0@$stale$"
expect_calls "21b never destroys it" "^zfs destroy .*@$stale" absent
expect_path "21b it is still there" "$PROD/.zfs/snapshot/$stale" exists
rm -rf "$PROD/.zfs/snapshot/$stale" "$PROD/.zfs/snapshot/daily-20261128"
invariants "21b"

# 22. A signal during the shutdown of the target (N-5), a command whose output goes to /dev/null:
#     the exit handler leaves the target running, and its stderr reaches the operator.
setup 1.45.0
touch "$FAKE_DIR/signal_after_stop"
run_split 22 test
expect_rc "22 a signal once the target stopped" nonzero
expect_calls "22 the handler starts it again" '^pct start 191$'
[ ! -e "$FAKE_DIR/ct191.stopped" ] && pass "22 the target runs at the end" || fail "22 the target is left stopped"
expect_calls "22 copies nothing" '^rsync' absent
expect_err "22 the last line reaches stderr" '^refresh of test FAILED \(exit 143\)'
invariants "22"
setup 1.45.0
touch "$FAKE_DIR/signal_before_stop"
run_split 22b test
[ "$RC" = 143 ] && pass "22b a signal while the target still runs: exit 143" || fail "22b exit $RC, want 143" "$OUT"
expect_calls "22b brings it to a known state first" '^pct stop 191$'
[ ! -e "$FAKE_DIR/ct191.stopped" ] && pass "22b the target runs at the end" || fail "22b the target is left stopped"
expect_out "22b says it runs" 'CT 191 started again \(its stack stays down\)'
expect_err "22b the last line reaches stderr" '^refresh of test FAILED \(exit 143\)'
expect_err "22b no second failure" 'could not start CT 191' absent
invariants "22b"
# ... pct shutdown dies with the script while the container already shuts down: running at first,
#     stopped a moment later; the handler must neither take the first answer for the end state
#     nor wait on a start that fails while the shutdown is under way.
setup 1.45.0
touch "$FAKE_DIR/shutdown_late"
run_split 22c test
[ "$RC" = 143 ] && pass "22c a shutdown under way: exit 143" || fail "22c exit $RC, want 143" "$OUT"
[ ! -e "$FAKE_DIR/ct191.stopped" ] && [ ! -e "$FAKE_DIR/stop_pending191" ] && pass "22c the target runs at the end, no shutdown under way" ||
  fail "22c the target is left stopped or still shutting down"
expect_calls "22c started again" '^pct start 191$'
expect_err "22c no error" 'could not start' absent
invariants "22c"
# ... the start in the handler fails: said on stderr, with the command, and the exit is 1.
setup 1.45.0
touch "$FAKE_DIR/signal_after_stop" "$FAKE_DIR/start_fails"
run_split 22d test
[ "$RC" = 1 ] && pass "22d a failed start in the handler: exit 1" || fail "22d exit $RC, want 1" "$OUT"
expect_err "22d names the command" 'FAIL +could not start CT 191 again: pct start 191'

# 23. Once the target runs again, the exit handler removes nothing below its tree (N-5): root
#     inside it makes files at the paths of the script's temporary files; a later failure keeps them.
setup 1.45.0
touch "$FAKE_DIR/plant_tmp_on_start" "$FAKE_DIR/health_never"
run 23 test
expect_rc "23 no health answer after the start" nonzero
planted=0 gone=''
while read -r p; do
  planted=$((planted + 1))
  [ -f "$p" ] || gone="$gone ${p#"$C"/}"
done <"$FAKE_DIR/mktemp.log"
[ "$planted" -gt 0 ] && [ -z "$gone" ] && pass "23 the $planted file(s) made in the running target stay" || fail "23 removed after the start ($planted planted):$gone"
xargs rm -f <"$FAKE_DIR/mktemp.log"
invariants "23"

# 24. A command that fails outside a check names its line and its name (N-8, the ERR trap).
setup 1.45.0
touch "$SLOUCHCAT_ENV_TEST_ROOT/run"
run 24 test
expect_rc "24 the folder of the lock cannot be made" nonzero
expect_out "24 names line and command" '^  FAIL  line [0-9]+: mkdir failed \(exit 1\); the script stops here$'
expect_calls "24 runs nothing" '^(rsync|zfs snapshot)' absent

# 25. Counter-proof b of the guide (UMGEBUNGEN.md «Gegenproben»): a compose.env.yaml whose line
#     passes bolt (a) but sets nothing for compose; the copy is made, nothing starts.
setup 1.45.0
printf 'x-gegenprobe: |\n  SLOUCHCAT_SANDBOX: "on"\n' >"$T191/compose.env.yaml"
run 25 test
expect_rc "25 the switch only in a block of text" nonzero
expect_out "25 bolt (a) passes" 'ok +bolt \(a\): .*SLOUCHCAT_SANDBOX: "on"'
expect_out "25 bolt (c) refuses" 'FAIL +bolt \(c\): docker compose config shows SLOUCHCAT_SANDBOX=- for the server, not on; nothing started'
expect_calls "25 copies first" '^rsync'
expect_calls "25 starts nothing" ' up -d$' absent
expect_path "25 the marker lies" "$T191/config/sandbox-required" exists
invariants "25"

# 26. Recordings (concept 32, K32-S-19): production mounts its recording folder writable with
#     compose.recordings.yaml. The copy leaves that file out, and bolt (c) passes.
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#&:compose.recordings.yaml#' "$P/.env"
echo "RECORDINGS_DIR=/srv/recordings" >>"$P/.env"
echo "# compose.recordings.yaml of production" >"$P/compose.recordings.yaml"
reseal
echo "# left by an older copy" >"$T191/compose.recordings.yaml"
run 26 test
expect_rc "26 production with a recording folder" 0
invariants "26"
expect_out "26 names the recording folder" "ok +production's recording folder stays out of the copy \(without compose.recordings.yaml\)"
expect_file "26 COMPOSE_FILE of test: without recordings" "$T191/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.intel.yaml:compose.updater.yaml:compose.env.yaml$'
expect_path "26 compose.recordings.yaml of an earlier copy is removed" "$T191/compose.recordings.yaml" missing
expect_out "26 bolt (c) sees no recording folder writable" 'ok +bolt \(c\): .*/media read-only, no recording folder writable'
# ... without RECORDINGS_DIR in its .env production cannot use compose.recordings.yaml.
setup 1.45.0
sed -i 's#^COMPOSE_FILE=.*#&:compose.recordings.yaml#' "$P/.env"
echo "# compose.recordings.yaml of production" >"$P/compose.recordings.yaml"
reseal
run 26b test
expect_rc "26b compose.recordings.yaml without RECORDINGS_DIR" nonzero
expect_out "26b says why" 'production uses compose.recordings.yaml, but its .env names no absolute RECORDINGS_DIR'
expect_calls "26b copies nothing" '^rsync' absent
invariants "26b"
# ... bolt (c) refuses /recordings writable, whatever the source.
bolt_c 26c test '.services.slouchcat.volumes += [{type: "bind", source: "/srv/own", target: "/recordings"}]' \
  "FAIL +bolt \(c\): docker compose config mounts /recordings or production's recording folder writable"
bolt_c 26d dev '.services.slouchcat.volumes += [{type: "bind", source: "/srv/own", target: "/recordings/tv"}]' \
  "mounts /recordings or production's recording folder writable"
# ... and production's recording folder writable at any target: the folder, a folder in it, one
# above it; read-only it is fine, and so is a folder of the copy's own.
rec_case() { # rec_case <case> <source> <read_only> <0|nonzero>
  setup 1.45.0
  echo "RECORDINGS_DIR=/srv/nas/recordings/" >>"$P/.env"
  reseal
  printf '.services.slouchcat.volumes += [{type: "bind", source: "%s", target: "/elsewhere", read_only: %s}]\n' "$2" "$3" >"$FAKE_DIR/config_jq"
  run "$1" test
  expect_rc "$1 source $2, read_only $3" "$4"
  if [ "$4" = 0 ]; then
    expect_out "$1 bolt (c) passes" 'ok +bolt \(c\): .*no recording folder writable'
  else
    expect_out "$1 says why" "FAIL +bolt \(c\): docker compose config mounts /recordings or production's recording folder writable"
    expect_calls "$1 starts nothing" ' up -d$' absent
  fi
  invariants "$1"
}
rec_case 26e /srv/nas/recordings false nonzero
rec_case 26f /srv/nas/recordings/accounts false nonzero
rec_case 26g /srv/nas false nonzero
rec_case 26h /srv/nas/recordings true 0
rec_case 26i /srv/nas/recordings-test false 0
# ... a RECORDINGS_DIR that is empty without its trailing slashes would switch the comparison off:
# the refresh stops before it copies anything (security review S-N4). Unset or empty is no folder.
for c in "26j /" "26k //" "26l \"/\""; do
  setup 1.45.0
  echo "RECORDINGS_DIR=${c#* }" >>"$P/.env"
  reseal
  refused "${c%% *}" "production's .env names RECORDINGS_DIR=/+: nothing is left after the trailing slashes" test
done
setup 1.45.0
echo "RECORDINGS_DIR=" >>"$P/.env"
reseal
run 26m test
expect_rc "26m an empty RECORDINGS_DIR" 0
invariants "26m"

# 27. The multicast companion (concept 33 section 11.1): production's list names
#     compose.multicast.yaml. test and dev get the file and the empty socket folder, owned like
#     config/ (PUID:PGID of the container) with mode 0700; production's folder is not copied.
with_companion() {
  setup 1.45.0
  sed -i 's#^COMPOSE_FILE=.*#COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.multicast.yaml:compose.updater.yaml#' "$P/.env"
  echo "# compose.multicast.yaml of production" >"$P/compose.multicast.yaml"
  mkdir -m 0700 "$P/multicast"
  echo socket >"$P/multicast/multicast.sock"
  reseal
}
companion_folder() { # companion_folder <case> <deploy folder of the target>
  local got
  got=$(stat -c '%a %u:%g' "$2/multicast" 2>/dev/null || echo none)
  [ -d "$2/multicast" ] && [ "$got" = "700 $(stat -c '%u:%g' "$P/config")" ] && pass "$1 multicast/ mode 0700, owner of config/" || fail "$1 multicast/ is: $got"
}
with_companion
run 27 test
expect_rc "27 test with the companion" 0
invariants "27"
expect_file "27 COMPOSE_FILE of test names it" "$T191/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.multicast.yaml:compose.updater.yaml:compose.env.yaml$'
expect_path "27 the compose file is copied" "$T191/compose.multicast.yaml" exists
companion_folder 27 "$T191"
expect_path "27 production's socket is not copied" "$T191/multicast/multicast.sock" missing
expect_out "27 says so" 'ok +multicast/ for the socket of the multicast companion \(owner [0-9]+:[0-9]+, mode 0700\)'
with_companion
run 27b dev
expect_rc "27b dev with the companion" 0
invariants "27b"
expect_file "27b COMPOSE_FILE of dev names it" "$T192/.env" '^COMPOSE_FILE=compose.yaml:compose.ct.yaml:compose.multicast.yaml:compose.env.yaml$'
companion_folder 27b "$T192"
# ... a folder Docker or an earlier copy left gets the right mode; what lies in it stays.
with_companion
mkdir -m 0755 "$T191/multicast"
echo old >"$T191/multicast/multicast.sock"
run 27c test
expect_rc "27c an existing folder" 0
companion_folder 27c "$T191"
expect_path "27c its content stays" "$T191/multicast/multicast.sock" exists
# ... a link in its place leads no write out of the target (H-2), also one planted while CT 191 stops.
with_companion
ln -s "$P/multicast" "$T191/multicast"
refused 27d 'multicast in CT 191 is a symbolic link' test
with_companion
printf '%s\n%s\n' "$T191/multicast" "$P/multicast" >"$FAKE_DIR/plant_on_stop"
run 27e test
expect_rc "27e a link planted during the stop" nonzero
expect_out "27e names it" 'multicast in CT 191 is a symbolic link'
expect_calls "27e starts nothing" ' up -d$' absent
invariants "27e"
# ... the dry run names the folder and creates nothing.
with_companion
run 27f test --dry-run
expect_rc "27f dry run" 0
expect_out "27f names the folder" 'multicast/ for the socket of the multicast companion \(mode 0700, owner of config/\)'
expect_path "27f creates nothing" "$T191/multicast" missing
invariants "27f"

if [ "$failures" -gt 0 ]; then
  echo "refresh.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "refresh.test.sh: all cases passed"
