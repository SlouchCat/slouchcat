#!/usr/bin/env bash
# Sets the environment test (CT 191) or dev (CT 192) to the state of production (CT 190): concept
# 29 section 10, docs/dev/UMGEBUNGEN.md. Runs as root on the Proxmox host. Production keeps running
# and is only read; the one thing this script creates on its side is a ZFS snapshot of its root
# disk with a name of its own, destroyed again on every way out.
#
#   refresh.sh <test|dev> [--target-version X.Y.Z] [--no-start] [--dry-run]
#
# Piped from the development machine (the script never reads its own path):
#   ssh root@<pve host> 'bash -s -- test' < scripts/env/refresh.sh
#
#   --target-version  the version the copy runs (and its updater), at least the source's; without
#                     it the copy runs the source's version. Needed while production is older than
#                     MIN_SANDBOX_VERSION, the first version with sandbox mode.
#   --no-start        steps 1 to 8, then stop: the stack of the target stays down (dev-deploy.sh
#                     sets the branch image and starts it itself).
#   --dry-run         the checks of steps 1 and 2; prints what steps 3 to 10 would do, changes
#                     nothing (no snapshot either).
#
# Never prints the content of an env file; of the configuration it names only the version and
# COMPOSE_FILE. No set -x.
set -euo pipefail
export LC_ALL=C

MIN_SANDBOX_VERSION=1.45.0
SOURCE_ID=190
DEPLOY=/opt/slouchcat/deploy
POOL=rpool/data
HEALTH_URL=http://127.0.0.1:8096/api/v1/healthz
SPACE_MARGIN_BYTES=$((5 * 1024 * 1024 * 1024))
RUNNING_PHASES=" checking backing_up pulling verifying restarting waiting "

# For the self-test only (scripts/env/refresh.test.sh): the host paths live below this directory,
# and the health wait is short. Unset on the host.
ROOT=${SLOUCHCAT_ENV_TEST_ROOT:-}
HEALTH_TIMEOUT=600
HEALTH_INTERVAL=5
if [[ -n "$ROOT" ]]; then
  HEALTH_TIMEOUT=${SLOUCHCAT_ENV_TEST_HEALTH_TIMEOUT:-2}
  HEALTH_INTERVAL=${SLOUCHCAT_ENV_TEST_HEALTH_INTERVAL:-0}
fi
LOCK_FILE=$ROOT/run/slouchcat-refresh.lock

TARGET='' TARGET_ID='' TARGET_NAME='' OPT_VERSION='' NO_START=0 DRY_RUN=0
SNAP='' STACK_STARTED=0 DONE=0
SRC_DS='' SRC_MNT='' SRC_DEPLOY='' TGT_MNT='' TGT_DEPLOY=''

say() { printf '%s\n' "$*"; }
step() { printf '\n[%s/10] %s\n' "$1" "$2"; }
ok() { printf '  ok    %s\n' "$*"; }
info() { printf '  ..    %s\n' "$*"; }
warn() { printf '  WARN  %s\n' "$*"; }
die() { printf '  FAIL  %s\n' "$*" >&2; exit 1; }

usage() {
  echo "usage: refresh.sh <test|dev> [--target-version X.Y.Z] [--no-start] [--dry-run]" >&2
  exit 2
}

# --- the commands, each through one function (the self-test puts fakes on PATH) ----------------
# None of them gets the lock (fd 9): a process left behind must not hold it.
run_pct() { pct "$@" </dev/null 9>&-; }
run_zfs() { zfs "$@" </dev/null 9>&-; }
run_rsync() { rsync "$@" </dev/null 9>&-; }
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

# copy <rsync arguments...> <destination>: the destination must lie in the target's deploy folder.
copy() {
  local dest=${!#}
  [[ "$dest" == "$TGT_DEPLOY/"* ]] || die "internal: copy destination outside the target: $dest"
  run_rsync "$@"
}

snapshot_destroy() {
  [[ -n "$SNAP" && "$SNAP" == "$SRC_DS@slouchcat-refresh-$TARGET-"* ]] || return 0
  if run_zfs destroy "$SNAP"; then
    info "snapshot $SNAP destroyed"
    SNAP=
    return 0
  fi
  printf '  FAIL  could not destroy the snapshot %s; remove it by hand: zfs destroy %s\n' "$SNAP" "$SNAP" >&2
  return 1
}

on_exit() {
  local rc=$?
  set +e
  if [[ "$STACK_STARTED" == 1 && "$DONE" != 1 ]]; then
    printf '  ..    stopping the stack of %s (CT %s) again\n' "$TARGET" "$TARGET_ID" >&2
    if target_compose down >/dev/null 2>&1; then
      printf '  ..    stack of CT %s stopped\n' "$TARGET_ID" >&2
    else
      printf '  FAIL  could not stop the stack of CT %s: stop it by hand\n' "$TARGET_ID" >&2
    fi
  fi
  snapshot_destroy || rc=1
  if [[ "$rc" != 0 ]]; then
    printf '\nrefresh of %s FAILED (exit %s); see the FAIL line above\n' "${TARGET:-?}" "$rc" >&2
  fi
  exit "$rc"
}

# --- small helpers ------------------------------------------------------------------------------
# env_get <file> <key>: the value of the last KEY= line, surrounding quotes removed; never printed.
env_get() {
  awk -v k="$2" 'index($0, k "=") == 1 { v = substr($0, length(k) + 2); found = 1 }
    END {
      if (!found) exit
      q = sprintf("%c", 39); n = length(v); a = substr(v, 1, 1); b = substr(v, n, 1)
      if (n >= 2 && ((a == "\"" && b == "\"") || (a == q && b == q))) v = substr(v, 2, n - 2)
      print v
    }' "$1"
}
# env_set <file> <key> <value>: KEY=value in place of the first KEY= line (later ones dropped),
# appended when missing; owner and mode stay. The content never reaches the output.
env_set() {
  local file=$1 key=$2 value=$3 tmp
  tmp=$(mktemp "$(dirname "$file")/.env.refresh.XXXXXX")
  awk -v k="$key" -v v="$value" 'index($0, k "=") == 1 { if (!done) print k "=" v; done = 1; next }
    { print } END { if (!done) print k "=" v }' "$file" >"$tmp"
  chown --reference="$file" "$tmp"
  chmod --reference="$file" "$tmp"
  mv -f "$tmp" "$file"
}
plain_version() { [[ "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; }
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
gib() { awk -v b="$1" 'BEGIN { printf "%.1f GiB", b / 1073741824 }'; }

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

# check_updater_files <deploy folder> <running version> <label>: no install and no migration under
# way, from state.json and server.json of the updater's shared folder.
check_updater_files() {
  local dir=$1/updater version=$2 label=$3 phase rolling rec_version migrated
  if [[ -f "$dir/state.json" ]]; then
    phase=$(jq -r '.phase // ""' "$dir/state.json" 2>/dev/null) || die "$label: updater/state.json does not parse"
    rolling=$(jq -r '.rollingBack // false' "$dir/state.json")
    [[ "$RUNNING_PHASES" != *" $phase "* ]] || die "$label: the updater is installing (phase $phase); try again when it is done"
    [[ "$rolling" != true ]] || die "$label: the updater is rolling an install back; try again when it is done"
    ok "$label: updater/state.json names no running install (phase ${phase:-none})"
  else
    ok "$label: no updater/state.json (the updater never installed)"
  fi
  [[ -f "$dir/server.json" ]] || die "$label: no updater/server.json: cannot tell whether a migration runs"
  rec_version=$(jq -r '.version // ""' "$dir/server.json" 2>/dev/null) || die "$label: updater/server.json does not parse"
  migrated=$(jq -r '.migratedAt // ""' "$dir/server.json")
  [[ "$rec_version" == "$version" ]] ||
    die "$label: updater/server.json describes version '$rec_version', the server answers $version"
  [[ -n "$migrated" ]] || die "$label: updater/server.json shows a migration in progress (no migratedAt)"
  ok "$label: updater/server.json: migrations of $version finished at $migrated"
}

# --- the run ------------------------------------------------------------------------------------
main() {
  # Piped through `bash -s`, stdin is this script: nothing below may read it.
  exec </dev/null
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

  trap on_exit EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM

  mkdir -p "$(dirname "$LOCK_FILE")"
  exec 9>"$LOCK_FILE"
  run_flock -n 9 || die "another refresh runs (lock $LOCK_FILE)"

  local mode=""
  [[ "$DRY_RUN" == 1 ]] && mode=" (dry run: checks only, nothing changes)"
  [[ "$NO_START" == 1 ]] && mode="$mode (--no-start: stops after step 8)"
  say "refresh $TARGET (CT $TARGET_ID, name $TARGET_NAME) from production (CT $SOURCE_ID)$mode"

  # [1] The source.
  step 1 "source: production CT $SOURCE_ID"
  check_ct "$SOURCE_ID"
  [[ -f "$SRC_DEPLOY/.env" ]] || die "production has no $DEPLOY/.env"
  local health src_version src_sandbox
  health=$(prod_health) || die "production does not answer $HEALTH_URL"
  src_version=$(jq -r '.version // ""' <<<"$health" 2>/dev/null) || die "the health answer of production does not parse"
  src_sandbox=$(jq -r '.sandbox // false' <<<"$health")
  plain_version "$src_version" || die "production runs version '$src_version', not a release X.Y.Z"
  ok "production answers healthz: version $src_version, sandbox $src_sandbox"
  local env_version env_updater env_compose env_media env_podcast env_podcast_target env_channel
  env_version=$(env_get "$SRC_DEPLOY/.env" SLOUCHCAT_VERSION)
  env_updater=$(env_get "$SRC_DEPLOY/.env" SLOUCHCAT_UPDATER_VERSION)
  env_compose=$(env_get "$SRC_DEPLOY/.env" COMPOSE_FILE)
  env_media=$(env_get "$SRC_DEPLOY/.env" MEDIA_DIR)
  env_podcast=$(env_get "$SRC_DEPLOY/.env" PODCAST_DIR)
  env_podcast_target=$(env_get "$SRC_DEPLOY/.env" PODCAST_TARGET)
  env_channel=$(env_get "$SRC_DEPLOY/.env" SLOUCHCAT_UPDATE_CHANNEL)
  [[ "$env_version" == "$src_version" ]] ||
    die "production's .env names SLOUCHCAT_VERSION '$env_version', the server answers $src_version"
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
  [[ "$status" == "status: running" ]] || die "CT $TARGET_ID does not run ($status)"
  ok "CT $TARGET_ID runs"
  local docker_version
  docker_version=$(target_exec docker version --format '{{.Server.Version}}') || die "Docker does not answer in CT $TARGET_ID"
  ok "Docker answers in CT $TARGET_ID (server $docker_version)"
  [[ -d "$TGT_DEPLOY" && ! -L "$TGT_DEPLOY" ]] || die "CT $TARGET_ID has no folder $DEPLOY (scripts/proxmox/setup-env.sh)"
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
    [[ "$name" != compose.env.yaml ]] || die "production's COMPOSE_FILE names compose.env.yaml, the target's own file"
    [[ "$seen" != *" $name "* ]] || die "production's COMPOSE_FILE names $name twice"
    seen="$seen$name "
    [[ -f "$SRC_DEPLOY/$name" && ! -L "$SRC_DEPLOY/$name" ]] || die "production has no regular file $name"
    [[ "$name" == compose.podcasts.yaml ]] && continue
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
    target_exec test -d "$env_podcast" || die "CT $TARGET_ID does not see production's podcast folder at the same path"
    ok "podcast folder lies below the media folder; CT $TARGET_ID sees it there (read-only, without compose.podcasts.yaml)"
  else
    ok "production uses no compose.podcasts.yaml"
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
    say "  [3/10] stop the stack of CT $TARGET_ID (docker compose down)"
    say "  [4/10] zfs snapshot $SRC_DS@slouchcat-refresh-$TARGET-<UTC time>"
    say "  [5/10] rsync -a --delete --numeric-ids from the snapshot into CT $TARGET_ID: config/ (without restore/),"
    say "         cache/ (without transcode, trickplay-session, radio), .env and ${src_files[*]}"
    say "  [6/10] set COMPOSE_FILE=$tgt_compose and SLOUCHCAT_VERSION=$tgt_version; write config/sandbox-required"
    say "  [7/10] destroy the snapshot"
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

  # [3] Stop the target.
  step 3 "stop the stack of CT $TARGET_ID"
  if [[ -f "$TGT_DEPLOY/compose.yaml" && -f "$TGT_DEPLOY/.env" ]]; then
    target_compose down >/dev/null || die "docker compose down failed in CT $TARGET_ID"
    ok "docker compose down"
  else
    ok "no stack in CT $TARGET_ID yet"
  fi
  local left
  left=$(target_exec docker ps -q --filter label=com.docker.compose.project=slouchcat) || die "docker ps failed in CT $TARGET_ID"
  [[ -z "$left" ]] || die "containers of the project slouchcat still run in CT $TARGET_ID"
  ok "no container of the project slouchcat runs in CT $TARGET_ID"

  # [4] The snapshot.
  step 4 "snapshot of production's root disk"
  local snap_name snap_deploy
  snap_name=slouchcat-refresh-$TARGET-$(date -u +%Y%m%dT%H%M%SZ)
  if run_zfs list -H -t snapshot -o name "$SRC_DS@$snap_name" >/dev/null 2>&1; then
    die "a snapshot $SRC_DS@$snap_name exists already; not touching it"
  fi
  run_zfs snapshot "$SRC_DS@$snap_name" || die "zfs snapshot failed"
  SNAP=$SRC_DS@$snap_name
  ok "zfs snapshot $SNAP"
  snap_deploy=$SRC_MNT/.zfs/snapshot/$snap_name$DEPLOY
  [[ -f "$snap_deploy/.env" ]] || die "the snapshot shows no $DEPLOY/.env at $snap_deploy"
  # Production may have changed between the checks and the snapshot: the copy must be what was checked.
  [[ "$(env_get "$snap_deploy/.env" SLOUCHCAT_VERSION)" == "$env_version" &&
    "$(env_get "$snap_deploy/.env" SLOUCHCAT_UPDATER_VERSION)" == "$env_updater" &&
    "$(env_get "$snap_deploy/.env" COMPOSE_FILE)" == "$env_compose" &&
    "$(env_get "$snap_deploy/.env" MEDIA_DIR)" == "$env_media" &&
    "$(env_get "$snap_deploy/.env" PODCAST_DIR)" == "$env_podcast" &&
    "$(env_get "$snap_deploy/.env" PODCAST_TARGET)" == "$env_podcast_target" ]] ||
    die "production's .env changed between the checks and the snapshot; run again"
  check_updater_files "$snap_deploy" "$src_version" snapshot
  for name in "${src_files[@]}"; do
    [[ -f "$snap_deploy/$name" && ! -L "$snap_deploy/$name" ]] || die "the snapshot has no regular file $name"
  done
  ok "the snapshot holds what steps 1 and 2 checked"

  # [5] Copy.
  step 5 "copy from the snapshot into CT $TARGET_ID"
  local -a rs=(-a --delete --delete-excluded --numeric-ids)
  copy "${rs[@]}" --filter='protect /sandbox-required' --exclude=/restore \
    "$snap_deploy/config/" "$TGT_DEPLOY/config/" || die "rsync of config/ failed"
  ok "config/ (without restore/; the marker of the target is kept)"
  copy "${rs[@]}" --exclude=/transcode --exclude=/trickplay-session --exclude=/radio \
    "$snap_deploy/cache/" "$TGT_DEPLOY/cache/" || die "rsync of cache/ failed"
  ok "cache/ (without transcode, trickplay-session, radio)"
  local -a files=("$snap_deploy/.env")
  for name in "${src_files[@]}"; do files+=("$snap_deploy/$name"); done
  copy -a --numeric-ids "${files[@]}" "$TGT_DEPLOY/" || die "rsync of .env and the compose files failed"
  ok ".env and ${src_files[*]} (not copied: updater/, compose.env.yaml, .env.bak-*, the rest)"

  # [6] The target's settings and the marker.
  step 6 "settings of the copy and the marker"
  env_set "$TGT_DEPLOY/.env" COMPOSE_FILE "$tgt_compose"
  ok "COMPOSE_FILE=$tgt_compose"
  if [[ -n "$OPT_VERSION" ]]; then
    env_set "$TGT_DEPLOY/.env" SLOUCHCAT_VERSION "$OPT_VERSION"
    env_set "$TGT_DEPLOY/.env" SLOUCHCAT_UPDATER_VERSION "$OPT_VERSION"
    ok "SLOUCHCAT_VERSION=$OPT_VERSION and SLOUCHCAT_UPDATER_VERSION=$OPT_VERSION in the copy's .env (production unchanged)"
  else
    ok "SLOUCHCAT_VERSION=$tgt_version as in production"
  fi
  [[ "$(env_get "$TGT_DEPLOY/.env" SLOUCHCAT_VERSION)" == "$tgt_version" ]] || die "the copy's .env does not name SLOUCHCAT_VERSION=$tgt_version"
  local owner marker=$TGT_DEPLOY/config/sandbox-required bolt_b
  owner=$(stat -c '%u:%g' "$TGT_DEPLOY/config")
  if [[ ! -e "$marker" && ! -L "$marker" ]]; then
    : >"$marker"
    chown "$owner" "$marker"
    chmod 0600 "$marker"
  fi
  [[ -e "$marker" || -L "$marker" ]] || die "bolt (b): the marker $marker is missing"
  bolt_b="config/sandbox-required ($(stat -c '%F, owner %u:%g, mode %a' "$marker"))"
  ok "bolt (b): $bolt_b"
  if [[ "$TARGET" == test && ! -d "$TGT_DEPLOY/updater" ]]; then
    install -d -m 0700 -o "${owner%:*}" -g "${owner#*:}" "$TGT_DEPLOY/updater"
    ok "updater/ created empty (owner $owner, mode 0700): the updater of test starts its own state"
  fi

  # [7] The snapshot goes.
  step 7 "destroy the snapshot"
  snapshot_destroy || exit 1
  ok "no snapshot of ours is left"

  # [8] Bolt (c).
  step 8 "check before the start: docker compose config in CT $TARGET_ID"
  local config_json seen_c
  config_json=$(target_compose config --format json 2>/dev/null) ||
    die "bolt (c): docker compose config failed in CT $TARGET_ID (run it there by hand to see why); nothing started"
  seen_c=$(jq -r '[.services.slouchcat.environment.SLOUCHCAT_SANDBOX // "-",
      .services.slouchcat.environment.SLOUCHCAT_INSTANCE_NAME // "-",
      .services.slouchcat.image // "-",
      .services.slouchcat.environment.SLOUCHCAT_UPDATE_CHANNEL // "-",
      (if .services.updater then (.services.updater.environment.SLOUCHCAT_UPDATE_CHANNEL // "-") else "none" end),
      (if .services.updater then (.services.updater.image // "-") else "none" end),
      ([.services.slouchcat.volumes[]? | select(.target == "/media")][0].read_only // false | tostring),
      ([.services.slouchcat.volumes[]? | select((.target // "") | startswith("/media/"))] | length | tostring)
    ] | map(tostring | if . == "" then "-" else gsub("\\s"; "_") end) | join(" ")' <<<"$config_json" 2>/dev/null) ||
    die "bolt (c): the output of docker compose config does not parse; nothing started"
  config_json=
  local c_sandbox c_name c_image c_channel u_channel u_image c_media_ro c_media_extra
  read -r c_sandbox c_name c_image c_channel u_channel u_image c_media_ro c_media_extra <<<"$seen_c"
  [[ "$c_sandbox" == on ]] || die "bolt (c): docker compose config shows SLOUCHCAT_SANDBOX=$c_sandbox for the server, not on; nothing started"
  [[ "$c_name" == "$TARGET_NAME" ]] || die "docker compose config shows the instance name $c_name, not $TARGET_NAME; nothing started"
  [[ "$c_image" == "ghcr.io/slouchcat/slouchcat:$tgt_version" ]] || die "docker compose config shows the image $c_image, not version $tgt_version; nothing started"
  [[ "$c_media_ro" == true ]] || die "docker compose config shows the media mount /media writable; nothing started"
  [[ "$c_media_extra" == 0 ]] || die "docker compose config mounts more below /media (the podcast folder?); nothing started"
  if [[ "$TARGET" == test ]]; then
    [[ "$c_channel" == candidate && "$u_channel" == candidate ]] ||
      die "docker compose config shows the channels server=$c_channel updater=$u_channel, not candidate for both; nothing started"
    [[ "$u_image" == "ghcr.io/slouchcat/slouchcat-updater:$tgt_updater" ]] || die "docker compose config shows the updater image $u_image; nothing started"
  else
    [[ "$u_channel" == none ]] || die "docker compose config shows an updater service on dev; nothing started"
  fi
  local bolt_c="SLOUCHCAT_SANDBOX=$c_sandbox, name $c_name, image $c_image, /media read-only"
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
    target_compose up -d >/dev/null 2>&1 || die "docker compose up -d failed in CT $TARGET_ID"
    ok "docker compose up -d"
    local start=$SECONDS answer=""
    while :; do
      if answer=$(target_health 2>/dev/null); then break; fi
      ((SECONDS - start < HEALTH_TIMEOUT)) || die "CT $TARGET_ID did not answer healthz within ${HEALTH_TIMEOUT}s"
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
