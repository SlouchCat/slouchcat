#!/usr/bin/env bash
# Sets the environment test (CT 191) or dev (CT 192) to the state of production (CT 190): concept
# 29 section 10, docs/dev/UMGEBUNGEN.md. Runs as root on the Proxmox host. Production keeps running
# and is only read; the one thing this script creates on its side is a ZFS snapshot of its root
# disk with a name of its own, destroyed again on every way out.
#
# The order protects the two things that matter most: production is never written, and a copy
# never runs without sandbox mode.
# - The target container is stopped while its files are written (steps 3 to 7), and every path
#   written to is checked to resolve to itself below the target's root disk, right before the
#   write: a symbolic link planted inside the target cannot lead a write into production.
# - The marker config/sandbox-required is written before anything is copied, production's .env
#   arrives under an incoming name and replaces .env only once rewritten, and the compose files
#   come after it: whatever moment the script dies at, the target holds no unsandboxed setup.
# - SIGPIPE is ignored and no output is needed for the clean-up: a dropped ssh connection does not
#   leave the target's stack up or the snapshot behind.
#
# Piped from the development machine (the script never reads its own path); the guide names the
# way that survives a dropped connection (systemd-run):
#   ssh root@<pve host> 'bash -s -- test' < scripts/env/refresh.sh
#
# The small helpers (say, die, env_get, ...) are copied on purpose into each script of
# scripts/env/: a script piped through `bash -s` cannot source a library. Keep them in step.
#
# Never prints the content of an env file; of the configuration it names only the version and
# COMPOSE_FILE. No set -x.
set -euo pipefail
set -E
export LC_ALL=C

usage_text() {
  cat <<'EOF'
usage: refresh.sh <test|dev> [--target-version X.Y.Z] [--no-start] [--dry-run]

  test | dev        the target: test (CT 191) or dev (CT 192); production (CT 190) is the source
  --target-version  the version the copy runs (and its updater), at least the source's; without
                    it the copy runs the source's version. Needed while production is older than
                    1.45.0, the first version with sandbox mode.
  --no-start        steps 1 to 8, then stop: the stack of the target stays down (dev-deploy.sh
                    sets the branch image and starts it itself).
  --dry-run         the checks of steps 1 and 2; prints what steps 3 to 10 would do, changes
                    nothing (no snapshot either).
  -h, --help        this text

Runs as root on the Proxmox host; docs/dev/UMGEBUNGEN.md, «Auffrischen».
EOF
}

MIN_SANDBOX_VERSION=1.45.0
SOURCE_ID=190
DEPLOY=/opt/slouchcat/deploy
POOL=rpool/data
HEALTH_URL=http://127.0.0.1:8096/api/v1/healthz
SPACE_MARGIN_BYTES=$((5 * 1024 * 1024 * 1024))
# The phases in which the updater installs: Phase.Running() in server/internal/updater/updater.go.
# Keep in step with it.
RUNNING_PHASES=" checking backing_up pulling verifying restarting waiting "
# The phases in which the updater switches the multicast companion on or off, or takes that back:
# CompanionPhase.Running() in server/internal/updater/multicast.go. Keep in step with it.
COMPANION_PHASES=" checking preparing starting restarting waiting removing "
# Production's .env arrives under this name and replaces .env only once rewritten (step 6).
INCOMING=.env.refresh-incoming

# For the self-test only (scripts/env/refresh.test.sh): the host paths live below this directory,
# and the waits are short. Unset on the host.
ROOT=${SLOUCHCAT_ENV_TEST_ROOT:-}
HEALTH_TIMEOUT=600
HEALTH_INTERVAL=5
DOCKER_TIMEOUT=120
if [[ -n "$ROOT" ]]; then
  HEALTH_TIMEOUT=${SLOUCHCAT_ENV_TEST_HEALTH_TIMEOUT:-2}
  HEALTH_INTERVAL=${SLOUCHCAT_ENV_TEST_HEALTH_INTERVAL:-0}
  DOCKER_TIMEOUT=2
fi
LOCK_FILE=$ROOT/run/slouchcat-refresh.lock

TARGET='' TARGET_ID='' TARGET_NAME='' OPT_VERSION='' NO_START=0 DRY_RUN=0
SNAP='' STACK_STARTED=0 TARGET_STOPPED=0 DONE=0 INCOMING_PATH=''
TMP_FILES=()
SRC_DS='' SRC_MNT='' SRC_DEPLOY='' TGT_MNT='' TGT_DEPLOY=''

# Printing never stops the script: after a dropped connection every write fails, and the run
# (or at least its clean-up) must go on all the same.
say() { printf '%s\n' "$*" 2>/dev/null || true; }
step() { printf '\n[%s/10] %s\n' "$1" "$2" 2>/dev/null || true; }
ok() { printf '  ok    %s\n' "$*" 2>/dev/null || true; }
info() { printf '  ..    %s\n' "$*" 2>/dev/null || true; }
warn() { printf '  WARN  %s\n' "$*" 2>/dev/null || true; }
err() { printf '  FAIL  %s\n' "$*" >&2 2>/dev/null || true; }
die() { err "$*"; exit 1; }

usage() { usage_text >&2 2>/dev/null || true; exit 2; }

# A command that fails outside a check (an exit through set -e) names its line and its name; never
# its arguments.
on_err() {
  local rc=$? line=$1 cmd=$2
  [[ "$BASH_SUBSHELL" == 0 ]] || return 0
  cmd=${cmd%% *}
  err "line $line: ${cmd:0:40} failed (exit $rc); the script stops here"
}

# need_tools <tool>=<remedy>...: every tool the script calls on the host is there.
need_tools() {
  local t missing=0
  for t in "$@"; do
    if ! command -v "${t%%=*}" >/dev/null 2>&1; then
      err "this host has no ${t%%=*}: ${t#*=}"
      missing=1
    fi
  done
  [[ "$missing" == 0 ]] || die "tools missing on the host; nothing was checked or changed"
}

# --- the commands, each through one function (the self-test puts fakes on PATH) ----------------
# None of them gets the lock (fd 9) or the saved output (fds 7 and 8): a process left behind must
# not hold them.
run_pct() { pct "$@" </dev/null 7>&- 8>&- 9>&-; }
run_zfs() { zfs "$@" </dev/null 7>&- 8>&- 9>&-; }
# The copy runs on a pool that production serves from: the lowest CPU priority. The idle I/O class
# is asked for as well (when the host has ionice; -t: never fail because of it), but ZFS schedules
# its I/O itself and most likely ignores it: what counts is nice.
run_rsync() {
  if command -v ionice >/dev/null 2>&1; then
    ionice -t -c3 nice -n 19 rsync "$@" </dev/null 7>&- 8>&- 9>&-
  else
    nice -n 19 rsync "$@" </dev/null 7>&- 8>&- 9>&-
  fi
}
run_flock() { flock "$@"; }

# Production: the one command that runs inside it reads its health.
prod_health() { run_pct exec "$SOURCE_ID" -- curl -fsS --max-time 10 "$HEALTH_URL"; }

# The target: every command inside a container goes here, and here only for the target.
target_exec() {
  [[ "$TARGET_ID" == 191 || "$TARGET_ID" == 192 ]] || die "internal: target id $TARGET_ID"
  run_pct exec "$TARGET_ID" -- "$@"
}
target_compose() {
  # shellcheck disable=SC2016 # $1 and $@ belong to the shell inside the container
  target_exec bash -c 'cd "$1" && shift && exec docker compose "$@"' _ "$DEPLOY" "$@"
}
target_health() { target_exec curl -fsS --max-time 10 "$HEALTH_URL"; }
# by_hand <compose arguments>: the command an operator runs on the host to see compose's own
# messages (they are not printed here: they can carry values of .env).
by_hand() { printf "pct exec %s -- bash -c 'cd %s && docker compose %s'" "$TARGET_ID" "$DEPLOY" "$*"; }

# --- the path guard -----------------------------------------------------------------------------
# inside_target <path>: the path exists below the target's root disk and resolves to itself: no
# component of it (/opt, the deploy folder, config, ...) is a symbolic link. Root inside the target
# can plant such a link; followed by root on the host, a write would land elsewhere, production
# included. Every write of this script goes to a path checked here right before it, while the
# target container is stopped, so nothing inside it can swap a component in between.
inside_target() {
  local p=$1 real
  [[ "$p" == "$TGT_MNT/"* ]] || die "internal: $p lies outside the root disk of CT $TARGET_ID"
  if [[ -L "$p" ]]; then
    die "refusing to write: ${p#"$TGT_MNT"} in CT $TARGET_ID is a symbolic link (to $(readlink -- "$p" || echo '?')). Nothing was written through it. Look at it on the host (ls -la ${p%/*}), remove the link, run again"
  fi
  real=$(realpath -e -- "$p" 2>/dev/null) || die "${p#"$TGT_MNT"} is missing in CT $TARGET_ID"
  [[ "$real" == "$p" ]] ||
    die "refusing to write: ${p#"$TGT_MNT"} in CT $TARGET_ID resolves to $real: a symbolic link in its path leads elsewhere. Nothing was written there. Find it on the host (namei -l $p), remove it, run again"
}
# ensure_dir <path> <owner uid:gid> <mode>: the folder exists (created with that owner and mode
# when missing) and passes the guard.
ensure_dir() {
  local p=$1 owner=$2 mode=$3
  if [[ ! -e "$p" && ! -L "$p" ]]; then
    inside_target "$(dirname "$p")"
    mkdir -m "$mode" -- "$p" || die "could not create ${p#"$TGT_MNT"} in CT $TARGET_ID"
    chown "$owner" -- "$p" || die "could not set the owner of ${p#"$TGT_MNT"} in CT $TARGET_ID"
  fi
  inside_target "$p"
  [[ -d "$p" ]] || die "${p#"$TGT_MNT"} in CT $TARGET_ID is not a folder; remove it by hand and run again"
}

# copy <rsync arguments...> <destination>: the destination (a folder with a trailing slash, or a
# file whose folder) lies in the target's deploy folder and passes the guard. rsync never follows
# a symbolic link it finds inside the destination (-a without -K/--keep-dirlinks: it replaces the
# link); what it follows is the path given, and that is the guard's part.
copy() {
  local dest=${!#}
  [[ "$dest" == "$TGT_DEPLOY/"* ]] || die "internal: copy destination outside the target: $dest"
  if [[ "$dest" == */ ]]; then inside_target "${dest%/}"; else inside_target "$(dirname "$dest")"; fi
  run_rsync "$@"
}

snapshot_destroy() {
  [[ -n "$SNAP" && "$SNAP" == "$SRC_DS@slouchcat-refresh-$TARGET-"* ]] || return 0
  if run_zfs destroy "$SNAP" >/dev/null 2>&1; then
    info "snapshot $SNAP destroyed"
    SNAP=
    return 0
  fi
  err "could not destroy the snapshot $SNAP; remove it by hand: zfs destroy $SNAP"
  return 1
}

# The way out, on success and on failure. A second Ctrl-C or a dropped connection must not cut it
# short, and nothing in it depends on being able to print.
on_exit() {
  local rc=$?
  trap '' INT TERM HUP
  trap - ERR
  set +e
  # A signal during a command whose output goes to /dev/null runs this handler inside that
  # redirection: back to the output of the run (saved in main). Left to right and without a
  # group: a group would give stderr back to /dev/null when it ends.
  exec 2>/dev/null 1>&7 2>&8
  # The incoming and temporary files hold the content of production's .env. They exist only while
  # the target is stopped (step 7 removes the rest before its start); nothing below the target's
  # tree is removed once it runs again.
  if [[ "$TARGET_STOPPED" == 1 ]]; then
    remove_incoming
  fi
  if [[ "$STACK_STARTED" == 1 && "$DONE" != 1 ]]; then
    info "stopping the stack of $TARGET (CT $TARGET_ID) again"
    if target_compose down >/dev/null 2>&1; then
      info "stack of CT $TARGET_ID stopped"
    else
      err "could not stop the stack of CT $TARGET_ID: stop it by hand: $(by_hand down)"
    fi
  fi
  snapshot_destroy || rc=1
  if [[ "$TARGET_STOPPED" == 1 ]]; then
    # Started again with its stack down and the marker in place: the next run can begin there. A
    # signal during pct shutdown (Ctrl-C, systemctl stop of the unit: the whole group) can kill pct
    # after the container's init got the request: it says running now and stops a moment later.
    # So a running one is stopped first (its stack is down; a failure is tolerated), then started,
    # and pct status judges the outcome.
    if [[ "$(run_pct status "$TARGET_ID" 2>/dev/null)" == "status: running" ]]; then
      run_pct stop "$TARGET_ID" >/dev/null 2>&1
    fi
    run_pct start "$TARGET_ID" >/dev/null 2>&1
    if [[ "$(run_pct status "$TARGET_ID" 2>/dev/null)" == "status: running" ]]; then
      info "CT $TARGET_ID started again (its stack stays down)"
    else
      err "could not start CT $TARGET_ID again: pct start $TARGET_ID (its stack stays down)"
      rc=1
    fi
  fi
  if [[ "$rc" != 0 ]]; then
    printf '\nrefresh of %s FAILED (exit %s); see the FAIL line above. The stack of the target is down; run again once the cause is fixed\n' "${TARGET:-?}" "$rc" >&2 2>/dev/null || true
  fi
  exit "$rc"
}

# remove_incoming: the incoming .env and the temporary files of env_rewrite go; called only while
# the target is stopped.
remove_incoming() {
  local t
  if [[ -n "$INCOMING_PATH" ]]; then
    rm -f -- "$INCOMING_PATH" "$(dirname "$INCOMING_PATH")/.$INCOMING".* 2>/dev/null
    INCOMING_PATH=''
  fi
  for t in "${TMP_FILES[@]}"; do rm -f -- "$t" 2>/dev/null; done
  TMP_FILES=()
}

# --- small helpers ------------------------------------------------------------------------------
# env_get <file> <key>: the value of the last KEY= line; never printed. Quotes around it go, and so
# does a comment after it (` # ...`, after the closing quote or after an unquoted value). Fails
# (exit 3) for a line it cannot read safely: a quote without its end, or text after the closing
# quote.
env_get() {
  K=$2 awk 'BEGIN { k = ENVIRON["K"]; q = sprintf("%c", 39) }
    index($0, k "=") == 1 { v = substr($0, length(k) + 2); found = 1 }
    END {
      if (!found) exit
      a = substr(v, 1, 1)
      if (a == "\"" || a == q) {
        rest = substr(v, 2); e = index(rest, a)
        if (e == 0) exit 3
        tail = substr(rest, e + 1)
        if (tail !~ /^([ \t]+#.*)?[ \t]*$/) exit 3
        v = substr(rest, 1, e - 1)
      } else {
        sub(/[ \t]+#.*$/, "", v); sub(/[ \t]+$/, "", v)
      }
      print v
    }' "$1"
}
# env_value <file> <key> <label>: env_get, or a stop that names the line.
env_value() {
  env_get "$1" "$2" ||
    die "$3: the line $2= cannot be read safely (a quote without its end, or text after the closing quote); write it as $2=value or $2=\"value\""
}
# check_env_form <file> <shown name> <whose>: only KEY=value lines this script can read.
check_env_form() {
  if grep -q $'\r' "$1"; then
    die "$3$2 has Windows line ends (CR LF): every value would carry a hidden CR. Convert it in the container (sed -i 's/\\r\$//' $DEPLOY/.env; in production only on Marco's word) and run again"
  fi
  if grep -qE '^[[:space:]]*export[[:space:]]' "$1"; then
    die "$3$2 has lines that start with export: this script reads KEY=value lines only. Remove the word export there (in production only on Marco's word) and run again"
  fi
}
# env_rewrite <file> <awk program>: the file through the program, in place; owner and mode stay.
# The content never reaches the output.
env_rewrite() {
  local file=$1 dir tmp
  dir=$(dirname "$file")
  inside_target "$dir"
  tmp=$(mktemp "$dir/.env.refresh.XXXXXX") || die "could not create a temporary file in ${dir#"$TGT_MNT"}"
  TMP_FILES+=("$tmp")
  awk "$2" "$file" >"$tmp" || die "could not rewrite ${file#"$TGT_MNT"}"
  { chown --reference="$file" "$tmp" && chmod --reference="$file" "$tmp"; } ||
    die "could not set owner and mode of ${file#"$TGT_MNT"}"
  mv -f -- "$tmp" "$file" || die "could not replace ${file#"$TGT_MNT"}"
  TMP_FILES=("${TMP_FILES[@]/#"$tmp"/}")
}
# env_set <file> <key> <value>: KEY=value in place of the first KEY= line (later ones dropped),
# appended when missing. env_del <file> <key>: every KEY= line goes.
# shellcheck disable=SC2016 # the awk programs use their own fields
env_set() {
  K=$2 V=$3 env_rewrite "$1" 'BEGIN { k = ENVIRON["K"]; v = ENVIRON["V"] }
    index($0, k "=") == 1 { if (!done) print k "=" v; done = 1; next }
    { print } END { if (!done) print k "=" v }'
}
# shellcheck disable=SC2016
env_del() { K=$2 env_rewrite "$1" 'BEGIN { k = ENVIRON["K"] } index($0, k "=") != 1'; }
env_has() { grep -q "^$2=" "$1"; }

plain_version() { [[ "$1" =~ ^(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}$ ]]; }
# version_ge <a> <b>: a >= b for plain X.Y.Z.
version_ge() {
  local a1 a2 a3 b1 b2 b3
  IFS=. read -r a1 a2 a3 <<<"$1"
  IFS=. read -r b1 b2 b3 <<<"$2"
  if ((10#$a1 != 10#$b1)); then ((10#$a1 > 10#$b1)); return; fi
  if ((10#$a2 != 10#$b2)); then ((10#$a2 > 10#$b2)); return; fi
  ((10#$a3 >= 10#$b3))
}
# size_of <dir> [excluded top-level names...]: bytes below dir without the excluded entries.
size_of() {
  local dir=$1 total=0 entry name n skip
  shift
  [[ -d "$dir" ]] || { echo 0; return; }
  for entry in "$dir"/* "$dir"/.[!.]* "$dir"/..?*; do
    [[ -e "$entry" || -L "$entry" ]] || continue
    name=${entry##*/} skip=0
    for n in "$@"; do [[ "$name" == "$n" ]] && skip=1; done
    [[ "$skip" == 1 ]] && continue
    total=$((total + $(du -sb -- "$entry" | awk '{print $1}')))
  done
  echo "$total"
}
gib() { B=$1 awk 'BEGIN { printf "%.1f GiB", ENVIRON["B"] / 1073741824 }'; }

# check_ct <id>: the container uses its subvol-<id>-disk-0 on this pool as root disk and the
# default id map (unprivileged, no lxc.idmap), so numeric owners mean the same in 190 and target.
check_ct() {
  local id=$1 conf mnt
  conf=$(run_pct config "$id") || die "pct config $id failed: does CT $id exist?"
  grep -qE "^rootfs: [^:,]+:subvol-$id-disk-0(,|$)" <<<"$conf" ||
    die "CT $id: the root disk is not subvol-$id-disk-0"
  grep -qx 'unprivileged: 1' <<<"$conf" || die "CT $id is not unprivileged"
  if grep -q '^lxc.idmap' <<<"$conf"; then die "CT $id has its own lxc.idmap: owners would not match"; fi
  mnt=$(run_zfs get -H -o value mountpoint "$POOL/subvol-$id-disk-0") ||
    die "zfs: no dataset $POOL/subvol-$id-disk-0"
  [[ "$mnt" == "/rpool/data/subvol-$id-disk-0" ]] ||
    die "dataset $POOL/subvol-$id-disk-0 is mounted at $mnt, not /rpool/data/subvol-$id-disk-0"
  ok "CT $id: root disk $POOL/subvol-$id-disk-0, unprivileged, default id map"
}

# check_updater_files <deploy folder> <running version> <label>: no install, no order for the
# multicast companion (concept 33: .env may name half of it) and no migration under way, from
# state.json, multicast.json and server.json of the updater's shared folder.
check_updater_files() {
  local dir=$1/updater version=$2 label=$3 phase rolling rec_version migrated
  if [[ -f "$dir/state.json" ]]; then
    phase=$(jq -r '.phase // ""' "$dir/state.json" 2>/dev/null) ||
      die "$label: updater/state.json does not parse; look at it in CT $SOURCE_ID and run again when the updater is idle"
    rolling=$(jq -r '.rollingBack // false' "$dir/state.json")
    [[ "$RUNNING_PHASES" != *" $phase "* ]] || die "$label: the updater is installing (phase $phase); try again when it is done"
    [[ "$rolling" != true ]] || die "$label: the updater is rolling an install back; try again when it is done"
    ok "$label: updater/state.json names no running install (phase ${phase:-none})"
  else
    ok "$label: no updater/state.json (the updater never installed)"
  fi
  if [[ -f "$dir/multicast.json" ]]; then
    phase=$(jq -r '.phase // ""' "$dir/multicast.json" 2>/dev/null) ||
      die "$label: updater/multicast.json does not parse; look at it in CT $SOURCE_ID and run again when the updater is idle"
    [[ "$COMPANION_PHASES" != *" $phase "* ]] ||
      die "$label: the updater is switching the multicast companion on or off (phase $phase); try again when it is done"
    ok "$label: updater/multicast.json names no running order (phase ${phase:-none})"
  fi
  [[ -f "$dir/server.json" ]] || die "$label: no updater/server.json: cannot tell whether a migration runs (the server writes it at its start)"
  rec_version=$(jq -r '.version // ""' "$dir/server.json" 2>/dev/null) || die "$label: updater/server.json does not parse"
  migrated=$(jq -r '.migratedAt // ""' "$dir/server.json")
  [[ "$rec_version" == "$version" ]] ||
    die "$label: updater/server.json describes version '$rec_version', the server answers $version; try again in a minute"
  [[ -n "$migrated" ]] || die "$label: updater/server.json shows a migration in progress (no migratedAt); try again when it is done"
  ok "$label: updater/server.json: migrations of $version finished at $migrated"
}

# write_marker <config folder> <owner uid:gid>: bolt (b), a regular file config/sandbox-required.
write_marker() {
  local dir=$1 owner=$2 marker=$1/sandbox-required
  inside_target "$dir"
  if [[ -L "$marker" ]] || [[ -e "$marker" && ! -f "$marker" ]]; then
    [[ -L "$marker" || ! -d "$marker" ]] ||
      die "bolt (b): config/sandbox-required in CT $TARGET_ID is a folder; remove it by hand (rm -r $marker) and run again"
    rm -f -- "$marker" || die "bolt (b): could not remove the odd config/sandbox-required in CT $TARGET_ID"
  fi
  if [[ ! -e "$marker" ]]; then
    (set -C && : >"$marker") || die "bolt (b): could not write $marker"
    { chown "$owner" -- "$marker" && chmod 0600 -- "$marker"; } || die "bolt (b): could not set owner and mode of $marker"
  fi
  [[ -f "$marker" && ! -L "$marker" ]] || die "bolt (b): the marker $marker is missing"
}

# target_wait_docker: Docker answers in the target, within DOCKER_TIMEOUT seconds.
target_wait_docker() {
  local start=$SECONDS
  until target_exec docker version --format '{{.Server.Version}}' >/dev/null 2>&1; do
    ((SECONDS - start < DOCKER_TIMEOUT)) || die "Docker does not answer in CT $TARGET_ID within ${DOCKER_TIMEOUT}s after the start; look with: pct exec $TARGET_ID -- systemctl status docker"
    sleep 1
  done
}
# target_nothing_runs <when>: no container at all runs in the target.
target_nothing_runs() {
  local names
  names=$(target_exec docker ps --format '{{.Names}}') || die "docker ps failed in CT $TARGET_ID"
  [[ -z "$names" ]] ||
    die "containers run in CT $TARGET_ID $1: $(tr '\n' ' ' <<<"$names")- stop them there (pct exec $TARGET_ID -- docker stop <name>) and run again"
}

# --- the run ------------------------------------------------------------------------------------
main() {
  # Piped through `bash -s`, stdin is this script: nothing below may read it.
  exec </dev/null
  local a
  for a in "$@"; do
    if [[ "$a" == -h || "$a" == --help ]]; then usage_text; exit 0; fi
  done
  [[ $# -ge 1 ]] || usage
  TARGET=$1
  shift
  case "$TARGET" in
    test) TARGET_ID=191 TARGET_NAME=Test ;;
    dev) TARGET_ID=192 TARGET_NAME=Dev ;;
    *) usage ;;
  esac
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --target-version) [[ $# -ge 2 ]] || usage; OPT_VERSION=$2; shift 2 ;;
      --no-start) NO_START=1; shift ;;
      --dry-run) DRY_RUN=1; shift ;;
      *) usage ;;
    esac
  done
  if [[ -n "$OPT_VERSION" ]] && ! plain_version "$OPT_VERSION"; then
    die "--target-version must be a plain X.Y.Z, not '$OPT_VERSION'"
  fi

  SRC_DS=$POOL/subvol-$SOURCE_ID-disk-0
  SRC_MNT=$ROOT/rpool/data/subvol-$SOURCE_ID-disk-0
  SRC_DEPLOY=$SRC_MNT$DEPLOY
  TGT_MNT=$ROOT/rpool/data/subvol-$TARGET_ID-disk-0
  TGT_DEPLOY=$TGT_MNT$DEPLOY

  exec 7>&1 8>&2
  trap on_exit EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  trap '' PIPE
  trap 'on_err "$LINENO" "$BASH_COMMAND"' ERR

  need_tools pct="run this script on the Proxmox host" zfs="apt install zfsutils-linux" \
    rsync="apt install rsync" jq="apt install jq" flock="apt install util-linux" \
    realpath="apt install coreutils" find="apt install findutils" awk="apt install mawk"

  mkdir -p "$(dirname "$LOCK_FILE")"
  exec 9>"$LOCK_FILE"
  run_flock -n 9 || die "another refresh runs (lock $LOCK_FILE, shared by test and dev); wait for it to end, then run again"

  local mode=""
  [[ "$DRY_RUN" == 1 ]] && mode=" (dry run: checks only, nothing changes)"
  [[ "$NO_START" == 1 ]] && mode="$mode (--no-start: stops after step 8)"
  say "refresh $TARGET (CT $TARGET_ID, name $TARGET_NAME) from production (CT $SOURCE_ID)$mode"

  # [1] The source.
  step 1 "source: production CT $SOURCE_ID"
  check_ct "$SOURCE_ID"
  # The lock is held: a snapshot of ours that exists now is left from a run killed hard (SIGKILL,
  # a crash of the host). Named, never destroyed here: this script destroys only what it created.
  local stale stale_n=0
  if stale=$(run_zfs list -H -t snapshot -o name -d 1 "$SRC_DS" 2>/dev/null); then
    while IFS= read -r a; do
      [[ "$a" == "$SRC_DS@slouchcat-refresh-"* ]] || continue
      warn "a snapshot of an earlier refresh is left on production's disk: $a"
      warn "  it holds production's data and grows; remove it by hand: zfs destroy $a"
      stale_n=$((stale_n + 1))
    done <<<"$stale"
    [[ "$stale_n" != 0 ]] || ok "no snapshot of an earlier refresh is left"
  else
    warn "could not list the snapshots of $SRC_DS (zfs list -t snapshot -d 1 $SRC_DS); the refresh goes on"
  fi
  [[ -f "$SRC_DEPLOY/.env" ]] || die "production has no $DEPLOY/.env (looked at $SRC_DEPLOY/.env)"
  check_env_form "$SRC_DEPLOY/.env" "$DEPLOY/.env" "production's "
  local health src_version src_sandbox
  health=$(prod_health 2>/dev/null) || die "production does not answer $HEALTH_URL (pct exec $SOURCE_ID -- curl ...): is it up? Nothing was changed"
  src_version=$(jq -r '.version // ""' <<<"$health" 2>/dev/null) || die "the health answer of production does not parse as JSON"
  src_sandbox=$(jq -r '.sandbox // false' <<<"$health")
  plain_version "$src_version" || die "production runs version '$src_version', not a release X.Y.Z"
  ok "production answers healthz: version $src_version, sandbox $src_sandbox"
  local env_version env_updater env_compose env_media env_podcast env_podcast_target env_recordings env_channel rec_dir
  env_version=$(env_value "$SRC_DEPLOY/.env" SLOUCHCAT_VERSION "production's .env")
  env_updater=$(env_value "$SRC_DEPLOY/.env" SLOUCHCAT_UPDATER_VERSION "production's .env")
  env_compose=$(env_value "$SRC_DEPLOY/.env" COMPOSE_FILE "production's .env")
  env_media=$(env_value "$SRC_DEPLOY/.env" MEDIA_DIR "production's .env")
  env_podcast=$(env_value "$SRC_DEPLOY/.env" PODCAST_DIR "production's .env")
  env_podcast_target=$(env_value "$SRC_DEPLOY/.env" PODCAST_TARGET "production's .env")
  env_recordings=$(env_value "$SRC_DEPLOY/.env" RECORDINGS_DIR "production's .env")
  env_channel=$(env_value "$SRC_DEPLOY/.env" SLOUCHCAT_UPDATE_CHANNEL "production's .env")
  # rec_dir: production's recording folder without trailing slashes, for bolt (c). A value set that
  # is empty after that (RECORDINGS_DIR=/) would switch the comparison off: stop.
  rec_dir=$env_recordings
  while [[ "$rec_dir" == */ ]]; do rec_dir=${rec_dir%/}; done
  [[ -z "$env_recordings" || -n "$rec_dir" ]] ||
    die "production's .env names RECORDINGS_DIR=$env_recordings: nothing is left after the trailing slashes, so bolt (c) could not compare production's recording folder; nothing copied"
  [[ "$env_version" == "$src_version" ]] ||
    die "production's .env names SLOUCHCAT_VERSION '$env_version', the server answers $src_version (an update half done?); try again later"
  ok "production's .env: SLOUCHCAT_VERSION=$env_version"
  check_updater_files "$SRC_DEPLOY" "$src_version" production
  if [[ -n "$env_channel" && "$env_channel" != stable ]]; then
    warn "production's .env names an update channel other than stable (risk R-7): production"
    warn "would install candidates. Tell Marco; the refresh goes on."
  else
    ok "production's update channel: stable"
  fi

  # [2] The target, the compose files and the version rule.
  step 2 "target: $TARGET CT $TARGET_ID"
  check_ct "$TARGET_ID"
  local status
  status=$(run_pct status "$TARGET_ID") || die "pct status $TARGET_ID failed"
  [[ "$status" == "status: running" ]] || die "CT $TARGET_ID does not run ($status): start it (pct start $TARGET_ID) and run again"
  ok "CT $TARGET_ID runs"
  local docker_version
  docker_version=$(target_exec docker version --format '{{.Server.Version}}' 2>/dev/null) ||
    die "Docker does not answer in CT $TARGET_ID; look with: pct exec $TARGET_ID -- systemctl status docker"
  ok "Docker answers in CT $TARGET_ID (server $docker_version)"
  if [[ ! -e "$TGT_DEPLOY" && ! -L "$TGT_DEPLOY" ]]; then
    die "CT $TARGET_ID has no folder $DEPLOY (scripts/proxmox/setup-env.sh creates it)"
  fi
  inside_target "$TGT_DEPLOY"
  [[ -d "$TGT_DEPLOY" ]] || die "$DEPLOY in CT $TARGET_ID is not a folder"
  for a in config cache updater multicast; do
    if [[ -e "$TGT_DEPLOY/$a" || -L "$TGT_DEPLOY/$a" ]]; then inside_target "$TGT_DEPLOY/$a"; fi
  done
  ok "the deploy folder of CT $TARGET_ID and its config, cache, updater and multicast hold no symbolic link"
  local own=$TGT_DEPLOY/compose.env.yaml bolt_a
  [[ -f "$own" && ! -L "$own" ]] ||
    die "bolt (a): CT $TARGET_ID has no compose.env.yaml (scripts/env/setup-target.sh $TARGET --public-url ...); nothing copied"
  bolt_a=$(grep -E '^[[:space:]]+SLOUCHCAT_SANDBOX:[[:space:]]*"on"[[:space:]]*$' "$own" | head -1 | sed -E 's/^[[:space:]]+//') || true
  [[ -n "$bolt_a" ]] ||
    die "bolt (a): compose.env.yaml of CT $TARGET_ID does not name SLOUCHCAT_SANDBOX: \"on\"; nothing copied"
  ok "bolt (a): $DEPLOY/compose.env.yaml of CT $TARGET_ID names $bolt_a"

  local -a src_files=() tgt_files=()
  local name seen=" "
  [[ -n "$env_compose" ]] || die "production's .env names no COMPOSE_FILE"
  IFS=: read -r -a src_files <<<"$env_compose"
  for name in "${src_files[@]}"; do
    [[ "$name" =~ ^compose[A-Za-z0-9._-]*\.yaml$ ]] || die "production's COMPOSE_FILE names '$name': only compose*.yaml without a path"
    [[ "$name" != *bak* ]] || die "production's COMPOSE_FILE names '$name', a backup of the updater"
    [[ "$name" != compose.env.yaml ]] || die "production's COMPOSE_FILE names compose.env.yaml, the target's own file"
    [[ "$seen" != *" $name "* ]] || die "production's COMPOSE_FILE names $name twice"
    seen="$seen$name "
    [[ -f "$SRC_DEPLOY/$name" && ! -L "$SRC_DEPLOY/$name" ]] || die "production has no regular file $name (named in its COMPOSE_FILE)"
    [[ "$name" == compose.podcasts.yaml ]] && continue
    # The recording folder of production is never mounted writable on a copy (concept 32,
    # K32-S-19); bolt (c) checks it once more.
    [[ "$name" == compose.recordings.yaml ]] && continue
    [[ "$TARGET" == dev && "$name" == compose.updater.yaml ]] && continue
    tgt_files+=("$name")
  done
  tgt_files+=(compose.env.yaml)
  local tgt_compose
  tgt_compose=$(IFS=:; echo "${tgt_files[*]}")
  ok "production's COMPOSE_FILE=$env_compose"
  info "target's COMPOSE_FILE will be $tgt_compose"
  if [[ "$TARGET" == test && "$seen" != *" compose.updater.yaml "* ]]; then
    die "production's COMPOSE_FILE has no compose.updater.yaml: test needs the updater"
  fi

  if [[ "$seen" == *" compose.podcasts.yaml "* ]]; then
    [[ -n "$env_media" && -n "$env_podcast" && -n "$env_podcast_target" ]] ||
      die "production uses compose.podcasts.yaml, but its .env lacks MEDIA_DIR, PODCAST_DIR or PODCAST_TARGET"
    [[ "$env_podcast" == "${env_media%/}/"* ]] ||
      die "production's PODCAST_DIR does not lie below its MEDIA_DIR: the copy would not see the podcast folder"
    [[ "$env_podcast_target" == "/media/${env_podcast#"${env_media%/}/"}" ]] ||
      die "production's PODCAST_TARGET is not the path of PODCAST_DIR below the media mount /media"
    target_exec test -d "$env_podcast" ||
      die "CT $TARGET_ID does not see production's podcast folder at $env_podcast: is the NAS mounted there (mp1)?"
    ok "podcast folder lies below the media folder; CT $TARGET_ID sees it there (read-only, without compose.podcasts.yaml)"
  else
    ok "production uses no compose.podcasts.yaml"
  fi
  if [[ "$seen" == *" compose.recordings.yaml "* ]]; then
    [[ "$env_recordings" == /* ]] ||
      die "production uses compose.recordings.yaml, but its .env names no absolute RECORDINGS_DIR"
    ok "production's recording folder stays out of the copy (without compose.recordings.yaml)"
  else
    ok "production uses no compose.recordings.yaml"
  fi

  local need_config need_cache have_avail have_old need have
  need_config=$(size_of "$SRC_DEPLOY/config" restore)
  need_cache=$(size_of "$SRC_DEPLOY/cache" transcode trickplay-session radio)
  have_avail=$(run_zfs get -Hp -o value available "$POOL/subvol-$TARGET_ID-disk-0") || die "zfs get available failed"
  [[ "$have_avail" =~ ^[0-9]+$ ]] || die "zfs reports no free space for $POOL/subvol-$TARGET_ID-disk-0"
  have_old=$(($(size_of "$TGT_DEPLOY/config") + $(size_of "$TGT_DEPLOY/cache")))
  need=$((need_config + need_cache + SPACE_MARGIN_BYTES))
  have=$((have_avail + have_old))
  local space
  space="needs $(gib "$need") (config $(gib "$need_config"), cache $(gib "$need_cache"), margin $(gib "$SPACE_MARGIN_BYTES")), has $(gib "$have") (free plus the old copy)"
  ((have >= need)) || die "not enough space in CT $TARGET_ID: $space"
  ok "space: $space"

  local tgt_version tgt_updater case_line
  if [[ -n "$OPT_VERSION" ]]; then
    version_ge "$OPT_VERSION" "$src_version" ||
      die "--target-version $OPT_VERSION is lower than production's $src_version: an older server on a newer database"
    tgt_version=$OPT_VERSION tgt_updater=$OPT_VERSION
    case_line="explicit: --target-version $OPT_VERSION (production runs $src_version); the copy's .env gets SLOUCHCAT_VERSION and SLOUCHCAT_UPDATER_VERSION=$OPT_VERSION"
  else
    tgt_version=$src_version tgt_updater=$env_updater
    case_line="the source's: the copy runs production's version $src_version"
  fi
  version_ge "$tgt_version" "$MIN_SANDBOX_VERSION" ||
    die "the copy would run $tgt_version, which has no sandbox mode (needs $MIN_SANDBOX_VERSION or later); nothing copied. Add --target-version $MIN_SANDBOX_VERSION (or later)"
  if [[ "$TARGET" == test ]]; then
    if ! plain_version "$tgt_updater" || ! version_ge "$tgt_updater" "$MIN_SANDBOX_VERSION"; then
      die "the updater of test would run '$tgt_updater', which knows no update channel (needs $MIN_SANDBOX_VERSION or later); add --target-version"
    fi
  fi
  ok "version: $case_line"

  if [[ "$DRY_RUN" == 1 ]]; then
    say ""
    say "dry run: steps 3 to 10 would"
    say "  [3/10] stop the stack of CT $TARGET_ID (docker compose down), require that no container runs, stop CT $TARGET_ID"
    say "  [4/10] zfs snapshot $SRC_DS@slouchcat-refresh-$TARGET-<UTC time>"
    say "  [5/10] write config/sandbox-required first; rsync -a --delete --numeric-ids from the snapshot into"
    say "         CT $TARGET_ID: config/ (without restore/), cache/ (without transcode, trickplay-session, radio),"
    say "         .env as $INCOMING"
    say "  [6/10] in $INCOMING: COMPOSE_FILE=$tgt_compose, SLOUCHCAT_VERSION=$tgt_version, no COMPOSE_PROFILES"
    say "         or COMPOSE_PROJECT_NAME; empty updater/; remove .env.bak-* and compose*.yaml.bak-*;"
    local -a dry_files=()
    for name in "${tgt_files[@]}"; do [[ "$name" == compose.env.yaml ]] || dry_files+=("$name"); done
    [[ " ${tgt_files[*]} " != *" compose.multicast.yaml "* ]] ||
      say "         multicast/ for the socket of the multicast companion (mode 0700, owner of config/);"
    say "         then $INCOMING becomes .env, then ${dry_files[*]} (the files of the target's COMPOSE_FILE;"
    say "         one of production's list it leaves out is removed from the target)"
    say "  [7/10] destroy the snapshot, start CT $TARGET_ID, wait for Docker"
    say "  [8/10] require SLOUCHCAT_SANDBOX=on, name $TARGET_NAME and image $tgt_version in docker compose config"
    if [[ "$NO_START" == 1 ]]; then
      say "  then stop (--no-start)"
    else
      say "  [9/10] docker compose up -d, wait up to ${HEALTH_TIMEOUT}s for healthz"
      say " [10/10] require version $tgt_version, sandbox true, name $TARGET_NAME"
    fi
    say ""
    say "dry run of $TARGET done: all checks passed, nothing changed"
    DONE=1
    return 0
  fi

  # [3] Stop the target: its stack, then the container, so that nothing inside it runs while its
  # files are written.
  step 3 "stop the stack and the container CT $TARGET_ID"
  if [[ -f "$TGT_DEPLOY/compose.yaml" && -f "$TGT_DEPLOY/.env" ]]; then
    target_compose down >/dev/null 2>&1 || die "docker compose down failed in CT $TARGET_ID; see why with: $(by_hand down)"
    ok "docker compose down"
  else
    ok "no stack in CT $TARGET_ID yet"
  fi
  target_nothing_runs "after docker compose down"
  ok "no container runs in CT $TARGET_ID"
  # Set before the shutdown: a signal during it leaves the exit handler in charge of the start.
  TARGET_STOPPED=1
  if ! run_pct shutdown "$TARGET_ID" --timeout 120 >/dev/null 2>&1; then
    run_pct stop "$TARGET_ID" >/dev/null 2>&1 || die "could not stop CT $TARGET_ID (pct shutdown and pct stop failed)"
  fi
  status=$(run_pct status "$TARGET_ID") || die "pct status $TARGET_ID failed"
  [[ "$status" == "status: stopped" ]] || die "CT $TARGET_ID does not stop ($status)"
  ok "CT $TARGET_ID stopped (until step 7)"

  # [4] The snapshot.
  step 4 "snapshot of production's root disk"
  local snap_name snap_deploy
  snap_name=slouchcat-refresh-$TARGET-$(date -u +%Y%m%dT%H%M%SZ)
  if run_zfs list -H -t snapshot -o name "$SRC_DS@$snap_name" >/dev/null 2>&1; then
    die "a snapshot $SRC_DS@$snap_name exists already; not touching it. Run again in a second; if it stays, remove it by hand: zfs destroy $SRC_DS@$snap_name"
  fi
  run_zfs snapshot "$SRC_DS@$snap_name" || die "zfs snapshot failed"
  SNAP=$SRC_DS@$snap_name
  ok "zfs snapshot $SNAP"
  snap_deploy=$SRC_MNT/.zfs/snapshot/$snap_name$DEPLOY
  [[ -f "$snap_deploy/.env" ]] || die "the snapshot shows no $DEPLOY/.env at $snap_deploy"
  check_env_form "$snap_deploy/.env" "$DEPLOY/.env" "the snapshot's "
  # Production may have changed between the checks and the snapshot: the copy must be what was checked.
  local k v same=1
  for k in SLOUCHCAT_VERSION:"$env_version" SLOUCHCAT_UPDATER_VERSION:"$env_updater" COMPOSE_FILE:"$env_compose" \
    MEDIA_DIR:"$env_media" PODCAST_DIR:"$env_podcast" PODCAST_TARGET:"$env_podcast_target"; do
    v=$(env_value "$snap_deploy/.env" "${k%%:*}" "the snapshot's .env")
    [[ "$v" == "${k#*:}" ]] || same=0
  done
  [[ "$same" == 1 ]] || die "production's .env changed between the checks and the snapshot; run again"
  check_updater_files "$snap_deploy" "$src_version" snapshot
  for name in "${src_files[@]}"; do
    [[ -f "$snap_deploy/$name" && ! -L "$snap_deploy/$name" ]] || die "the snapshot has no regular file $name"
  done
  [[ -d "$snap_deploy/config" && -d "$snap_deploy/cache" ]] || die "the snapshot has no folder config/ or cache/ in $DEPLOY"
  ok "the snapshot holds what steps 1 and 2 checked"

  # [5] The marker first, then the copy; .env only under its incoming name.
  step 5 "the marker, then copy from the snapshot into CT $TARGET_ID"
  inside_target "$TGT_DEPLOY"
  INCOMING_PATH=$TGT_DEPLOY/$INCOMING
  rm -f -- "$INCOMING_PATH" "$TGT_DEPLOY/.$INCOMING".* "$TGT_DEPLOY"/.env.refresh.* ||
    die "could not remove the incoming files of an earlier run in CT $TARGET_ID"
  local cfg_owner cfg_mode
  cfg_owner=$(stat -c '%u:%g' "$snap_deploy/config")
  cfg_mode=$(stat -c '%a' "$snap_deploy/config")
  ensure_dir "$TGT_DEPLOY/config" "$cfg_owner" "$cfg_mode"
  write_marker "$TGT_DEPLOY/config" "$cfg_owner"
  ok "bolt (b) before any copy: config/sandbox-required (owner $cfg_owner, the owner of production's config/)"
  local -a rs=(-a --delete --delete-excluded --numeric-ids)
  copy "${rs[@]}" --filter='protect /sandbox-required' --exclude=/restore \
    "$snap_deploy/config/" "$TGT_DEPLOY/config/" || die "rsync of config/ failed"
  ok "config/ (without restore/; the marker of the target is kept)"
  ensure_dir "$TGT_DEPLOY/cache" "$(stat -c '%u:%g' "$snap_deploy/cache")" "$(stat -c '%a' "$snap_deploy/cache")"
  copy "${rs[@]}" --exclude=/transcode --exclude=/trickplay-session --exclude=/radio \
    "$snap_deploy/cache/" "$TGT_DEPLOY/cache/" || die "rsync of cache/ failed"
  ok "cache/ (without transcode, trickplay-session, radio)"
  copy -a --numeric-ids "$snap_deploy/.env" "$INCOMING_PATH" || die "rsync of .env failed"
  ok "production's .env as $INCOMING (it becomes .env in step 6, once rewritten)"

  # [6] The target's settings, then .env and the compose files.
  step 6 "settings of the copy, then .env and the compose files"
  env_set "$INCOMING_PATH" COMPOSE_FILE "$tgt_compose"
  ok "COMPOSE_FILE=$tgt_compose"
  if [[ -n "$OPT_VERSION" ]]; then
    env_set "$INCOMING_PATH" SLOUCHCAT_VERSION "$OPT_VERSION"
    env_set "$INCOMING_PATH" SLOUCHCAT_UPDATER_VERSION "$OPT_VERSION"
    ok "SLOUCHCAT_VERSION=$OPT_VERSION and SLOUCHCAT_UPDATER_VERSION=$OPT_VERSION in the copy's .env (production unchanged)"
  else
    ok "SLOUCHCAT_VERSION=$tgt_version as in production"
  fi
  # A compose profile (https starts Caddy, which would ask for certificates of production's
  # domain) or another project name has no place in a copy.
  for k in COMPOSE_PROFILES COMPOSE_PROJECT_NAME; do
    if env_has "$INCOMING_PATH" "$k"; then
      env_del "$INCOMING_PATH" "$k"
      ok "$k removed from the copy's .env (production keeps it)"
    fi
  done
  [[ "$(env_value "$INCOMING_PATH" SLOUCHCAT_VERSION "the copy's .env")" == "$tgt_version" ]] ||
    die "the copy's .env does not name SLOUCHCAT_VERSION=$tgt_version"
  [[ "$(env_value "$INCOMING_PATH" COMPOSE_FILE "the copy's .env")" == "$tgt_compose" ]] ||
    die "the copy's .env does not name COMPOSE_FILE=$tgt_compose"
  if env_has "$INCOMING_PATH" COMPOSE_PROFILES || env_has "$INCOMING_PATH" COMPOSE_PROJECT_NAME; then
    die "the copy's .env still names COMPOSE_PROFILES or COMPOSE_PROJECT_NAME"
  fi
  # The updater of the target starts its state anew (concept 29 section 10.3): nothing of an
  # earlier lifetime of the copy may steer its recovery at the start.
  local udir=$TGT_DEPLOY/updater n
  if [[ "$TARGET" == test ]]; then
    ensure_dir "$udir" "$cfg_owner" 0700
  fi
  if [[ -e "$udir" || -L "$udir" ]]; then
    inside_target "$udir"
    n=$(find "$udir" -mindepth 1 -maxdepth 1 -printf . | wc -c)
    find "$udir" -mindepth 1 -delete || die "could not empty updater/ in CT $TARGET_ID"
    ok "updater/ is empty ($n entries of the last copy removed): its updater starts its own state"
  fi
  # The multicast companion comes along with production's list (concept 33 section 11.1), its socket
  # folder does not. Docker would create a missing one as root, and the companion could not create
  # its socket. The owner is the one of config/, which is PUID:PGID as this host sees it: the ids of
  # an unprivileged container are shifted here, so the numbers in .env would name another user.
  local mdir=$TGT_DEPLOY/multicast
  if [[ " ${tgt_files[*]} " == *" compose.multicast.yaml "* ]]; then
    ensure_dir "$mdir" "$cfg_owner" 0700
    { chown "$cfg_owner" -- "$mdir" && chmod 0700 -- "$mdir"; } ||
      die "could not set owner and mode of multicast/ in CT $TARGET_ID"
    ok "multicast/ for the socket of the multicast companion (owner $cfg_owner, mode 0700)"
  fi
  local -a baks=()
  inside_target "$TGT_DEPLOY"
  mapfile -t baks < <(find "$TGT_DEPLOY" -mindepth 1 -maxdepth 1 \( -name '.env.bak-*' -o -name 'compose*.yaml.bak-*' \) -printf '%f\n')
  for name in "${baks[@]}"; do rm -rf -- "${TGT_DEPLOY:?}/$name" || die "could not remove $name in CT $TARGET_ID"; done
  ok "${#baks[@]} backup(s) of the updater in the copy removed (.env.bak-*, compose*.yaml.bak-*)"
  inside_target "$TGT_DEPLOY"
  mv -fT -- "$INCOMING_PATH" "$TGT_DEPLOY/.env" || die "could not put $INCOMING in place of .env in CT $TARGET_ID"
  INCOMING_PATH=''
  ok ".env of the copy in place (mode $(stat -c %a "$TGT_DEPLOY/.env"))"
  # Only the files the target's COMPOSE_FILE names; one of production's list that the target
  # leaves out (compose.podcasts.yaml, compose.recordings.yaml, on dev compose.updater.yaml) goes if
  # an earlier copy left it.
  local -a files=() copied=() dropped=()
  for name in "${tgt_files[@]}"; do
    [[ "$name" == compose.env.yaml ]] && continue
    files+=("$snap_deploy/$name") copied+=("$name")
  done
  for name in "${src_files[@]}"; do
    [[ " ${copied[*]} " == *" $name "* ]] || dropped+=("$name")
  done
  for name in "${dropped[@]}"; do
    if [[ -e "$TGT_DEPLOY/$name" || -L "$TGT_DEPLOY/$name" ]]; then
      inside_target "$TGT_DEPLOY"
      rm -rf -- "${TGT_DEPLOY:?}/$name" || die "could not remove $name in CT $TARGET_ID"
      ok "$name of an earlier copy removed (not in the target's COMPOSE_FILE)"
    fi
  done
  copy -a --numeric-ids "${files[@]}" "$TGT_DEPLOY/" || die "rsync of the compose files failed"
  ok "${copied[*]} (not copied:${dropped[*]:+ ${dropped[*]},} updater/, compose.env.yaml, .env.bak-*, the rest)"
  local bolt_b marker=$TGT_DEPLOY/config/sandbox-required
  [[ -f "$marker" && ! -L "$marker" ]] || die "bolt (b): the marker $marker is missing after the copy"
  bolt_b="config/sandbox-required ($(stat -c '%F, owner %u:%g, mode %a' "$marker"))"
  ok "bolt (b): $bolt_b"

  # [7] The snapshot goes; the target starts again, its stack stays down.
  step 7 "destroy the snapshot, start CT $TARGET_ID"
  snapshot_destroy || exit 1
  ok "no snapshot of ours is left"
  remove_incoming
  run_pct start "$TARGET_ID" >/dev/null 2>&1 || die "pct start $TARGET_ID failed; start it by hand (pct start $TARGET_ID) and run again"
  TARGET_STOPPED=0
  target_wait_docker
  target_nothing_runs "right after its start (a container with a restart policy of its own?)"
  ok "CT $TARGET_ID runs, Docker answers, no container runs"

  # [8] Bolt (c).
  step 8 "check before the start: docker compose config in CT $TARGET_ID"
  local config_json seen_c
  # rec_writable: writable mounts of any service at /recordings or below, or of production's
  # recording folder (RECORDINGS_DIR: the folder, a folder in it or one above it, rec_dir from
  # step 1), concept 32 K32-S-19. Sources are host paths of the container; production names its
  # folder the same way.
  config_json=$(target_compose config --format json 2>/dev/null) ||
    die "bolt (c): docker compose config failed in CT $TARGET_ID; nothing started. See why with: $(by_hand config -q)"
  seen_c=$(jq -r '[.name // "-",
      .services.slouchcat.environment.SLOUCHCAT_SANDBOX // "-",
      .services.slouchcat.environment.SLOUCHCAT_INSTANCE_NAME // "-",
      .services.slouchcat.image // "-",
      .services.slouchcat.environment.SLOUCHCAT_UPDATE_CHANNEL // "-",
      (if .services.updater then (.services.updater.environment.SLOUCHCAT_UPDATE_CHANNEL // "-") else "none" end),
      (if .services.updater then (.services.updater.image // "-") else "none" end),
      ([.services.slouchcat.volumes[]? | select(.target == "/media")][0].read_only // false | tostring),
      ([.services.slouchcat.volumes[]? | select((.target // "") | startswith("/media/"))] | length | tostring),
      ([.services[]?.volumes[]? | select((.read_only // false) | not)
        | select((.target // "") as $t | $t == "/recordings" or ($t | startswith("/recordings/"))
          or ($rec != "" and ((.source // "") as $s | $s != "" and
            ($s == $rec or ($s | startswith($rec + "/")) or ($rec | startswith(($s | rtrimstr("/")) + "/"))))))]
        | length | tostring)
    ] | map(tostring | if . == "" then "-" else gsub("\\s"; "_") end) | join(" ")' --arg rec "$rec_dir" <<<"$config_json" 2>/dev/null) ||
    die "bolt (c): the output of docker compose config does not parse; nothing started"
  config_json=
  local c_project c_sandbox c_name c_image c_channel u_channel u_image c_media_ro c_media_extra c_rec_writable
  read -r c_project c_sandbox c_name c_image c_channel u_channel u_image c_media_ro c_media_extra c_rec_writable <<<"$seen_c"
  [[ "$c_sandbox" == on ]] || die "bolt (c): docker compose config shows SLOUCHCAT_SANDBOX=$c_sandbox for the server, not on; nothing started"
  [[ "$c_project" == slouchcat ]] || die "docker compose config shows the project $c_project, not slouchcat; nothing started"
  [[ "$c_name" == "$TARGET_NAME" ]] || die "docker compose config shows the instance name $c_name, not $TARGET_NAME; nothing started"
  [[ "$c_image" == "ghcr.io/slouchcat/slouchcat:$tgt_version" ]] || die "docker compose config shows the image $c_image, not version $tgt_version; nothing started"
  [[ "$c_media_ro" == true ]] || die "docker compose config shows the media mount /media writable; nothing started"
  [[ "$c_media_extra" == 0 ]] || die "docker compose config mounts more below /media (the podcast folder?); nothing started"
  [[ "$c_rec_writable" == 0 ]] ||
    die "bolt (c): docker compose config mounts /recordings or production's recording folder writable; nothing started"
  if [[ "$TARGET" == test ]]; then
    [[ "$c_channel" == candidate && "$u_channel" == candidate ]] ||
      die "docker compose config shows the channels server=$c_channel updater=$u_channel, not candidate for both; nothing started"
    [[ "$u_image" == "ghcr.io/slouchcat/slouchcat-updater:$tgt_updater" ]] ||
      die "docker compose config shows the updater image $u_image, not version $tgt_updater; nothing started"
  else
    [[ "$u_channel" == none ]] || die "docker compose config shows an updater service on dev; nothing started"
  fi
  local bolt_c="SLOUCHCAT_SANDBOX=$c_sandbox, name $c_name, image $c_image, /media read-only, no recording folder writable"
  if [[ "$TARGET" == test ]]; then
    bolt_c="$bolt_c, channel $c_channel (server) and $u_channel (updater $u_image)"
  else
    bolt_c="$bolt_c, no updater"
  fi
  ok "bolt (c): $bolt_c"

  local h_line="not started (--no-start)"
  if [[ "$NO_START" != 1 ]]; then
    # [9] Start and wait.
    step 9 "start the stack of CT $TARGET_ID"
    STACK_STARTED=1
    target_compose up -d >/dev/null 2>&1 ||
      die "docker compose up -d failed in CT $TARGET_ID. Its messages are not shown here (they can carry values of .env); see them, starting nothing, with: $(by_hand up --no-start); then $(by_hand down)"
    ok "docker compose up -d"
    local start=$SECONDS answer=""
    while :; do
      if answer=$(target_health 2>/dev/null); then break; fi
      ((SECONDS - start < HEALTH_TIMEOUT)) ||
        die "CT $TARGET_ID did not answer healthz within ${HEALTH_TIMEOUT}s; its log: pct exec $TARGET_ID -- docker logs --tail 50 slouchcat"
      sleep "$HEALTH_INTERVAL"
    done
    ok "healthz answers after $((SECONDS - start))s"

    # [10] The health answer.
    step 10 "check after the start"
    local h_version h_sandbox h_name
    h_version=$(jq -r '.version // ""' <<<"$answer" 2>/dev/null) || die "the health answer of CT $TARGET_ID does not parse"
    h_sandbox=$(jq -r '.sandbox // false' <<<"$answer")
    h_name=$(jq -r '.instanceName // ""' <<<"$answer")
    [[ "$h_version" == "$tgt_version" ]] || die "CT $TARGET_ID reports version '$h_version', not $tgt_version"
    [[ "$h_sandbox" == true ]] || die "CT $TARGET_ID reports sandbox $h_sandbox, not true"
    [[ "$h_name" == "$TARGET_NAME" ]] || die "CT $TARGET_ID reports the name '$h_name', not $TARGET_NAME"
    h_line="version $h_version, sandbox $h_sandbox, name $h_name"
    ok "healthz: $h_line"
  else
    say ""
    say "stopped after step 8 (--no-start): the stack of CT $TARGET_ID stays down"
  fi
  DONE=1

  say ""
  say "summary of the refresh of $TARGET (CT $TARGET_ID)"
  say "  source version:  $src_version"
  say "  target version:  $tgt_version ($case_line)"
  say "  bolt (a):        compose.env.yaml names $bolt_a"
  say "  bolt (b):        $bolt_b"
  say "  bolt (c):        $bolt_c"
  say "  health:          $h_line"
  say "  copied:          config $(gib "$need_config"), cache $(gib "$need_cache")"
  say "  duration:        ${SECONDS}s"
}

main "$@"
