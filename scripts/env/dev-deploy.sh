#!/usr/bin/env bash
# Deploys a branch or a commit to dev (CT 192): concept 29 section 11, docs/dev/UMGEBUNGEN.md.
# Runs on the development machine inside a checkout (it needs git, jq and Go) and talks over ssh
# to the Proxmox host only: every command for dev runs there as `pct exec 192 -- ...`, bound to the
# id, never through an address of dev's own (a name that points elsewhere cannot make this script
# stop or rewrite another container). Before its first change it checks through that channel
# that CT 192 is dev: its compose.env.yaml names the instance Dev and sandbox mode.
#
#   dev-deploy.sh <branch or commit> [--replace] [--keep-data] [--target-version X.Y.Z]
#                 [--live-network host|bridge] [--dry-run]
#
# Environment: SLOUCHCAT_PVE_HOST (default root@192.168.1.102), SLOUCHCAT_DEV_WHO (who deploys,
# for the occupancy file; default git user.name).
#
# Order: occupancy (read, then claimed as "pending"), guards 1 and 2 for exactly this commit
# (go test), build the image on dev, refresh dev without start (refresh.sh --no-start: steps 1
# to 8), set the branch image and the network of live TV (--live-network; ADR 0051), check docker
# compose config, start, check healthz, occupancy "running". Dev never starts in between: the
# refresh leaves the stack down, and the stack starts only with the branch image whose guards were
# green. A failure after the data were touched leaves dev's stack down and the occupancy "stopped"
# with the reason; a failure before that gives the occupancy back as it was.
#
# The refresh is the checkout's scripts/env/refresh.sh, not the deployed commit's: the refresh is
# infrastructure, the commit is the payload. The guard tests come from the deployed commit itself.
#
# The small helpers (ok, die, need_tools, ...) are copied on purpose into each script of
# scripts/env/: the piped ones cannot source a library. Keep them in step.
set -euo pipefail
set -E

usage_text() {
  cat <<'EOF'
usage: dev-deploy.sh <branch or commit> [--replace] [--keep-data] [--target-version X.Y.Z]
                     [--live-network host|bridge] [--dry-run]

  <branch or commit>  what dev shows next (a local or origin/ branch, or a commit)
  --replace           dev shows another branch (or a deployment is pending): take it over
  --keep-data         the same branch stays: no refresh, its data stay
  --target-version    passed on to refresh.sh, needed while production runs a version without
                      sandbox mode (below 1.45.0)
  --live-network      the network of the container for live TV (ADR 0051): host takes the
                      commit's deploy/compose.live-hostnet.yaml (network mode host, multicast from
                      the home network), bridge leaves it out. Default: host when the commit has
                      the file, bridge otherwise
  --dry-run           prints the steps, runs nothing
  -h, --help          this text

Environment: SLOUCHCAT_PVE_HOST (default root@192.168.1.102), SLOUCHCAT_DEV_WHO.
Runs on the development machine; docs/dev/UMGEBUNGEN.md, «Einspielen auf dev».
EOF
}

PVE=${SLOUCHCAT_PVE_HOST:-root@192.168.1.102}
DEV_ID=192
DEPLOY=/opt/slouchcat/deploy
OCCUPANCY=$DEPLOY/dev-occupancy.json
IMAGE=ghcr.io/slouchcat/slouchcat
HEALTH_URL=http://127.0.0.1:8096/api/v1/healthz
HEALTH_TIMEOUT=${SLOUCHCAT_DEV_HEALTH_TIMEOUT:-600}
HEALTH_INTERVAL=${SLOUCHCAT_DEV_HEALTH_INTERVAL:-5}
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

REF='' REPLACE=0 KEEP_DATA=0 TARGET_VERSION='' LIVE_NET='' DRY_RUN=0
STARTED=0 DONE=0 BUILD_DIR='' EXPORT='' GUARD_LOG='' GUARDS_RED=0 FAIL_REASON=''
CLAIMED=0 DISTURBED=0 OCC_FINAL=0 PREV_OCC='' PENDING='' RUNNING_OCC=''
branch='' sha='' tag='' who=''

# Printing never stops the script: after a dropped connection every write fails, and the
# clean-up must go on all the same.
step() { printf '\n[%s/9] %s\n' "$1" "$2" 2>/dev/null || true; }
ok() { printf '  ok    %s\n' "$*" 2>/dev/null || true; }
info() { printf '  ..    %s\n' "$*" 2>/dev/null || true; }
say() { printf '%s\n' "$*" 2>/dev/null || true; }
err() { printf '  FAIL  %s\n' "$*" >&2 2>/dev/null || true; }
die() { FAIL_REASON=$*; err "$*"; exit 1; }
usage() { usage_text >&2 2>/dev/null || true; exit 2; }
on_err() {
  local rc=$? line=$1 cmd=$2
  [[ "$BASH_SUBSHELL" == 0 ]] || return 0
  cmd=${cmd%% *}
  FAIL_REASON="line $line: ${cmd:0:40} failed"
  err "line $line: ${cmd:0:40} failed (exit $rc); the script stops here"
}
need_tools() {
  local t missing=0
  for t in "$@"; do
    if ! command -v "${t%%=*}" >/dev/null 2>&1; then
      err "this machine has no ${t%%=*}: ${t#*=}"
      missing=1
    fi
  done
  [[ "$missing" == 0 ]] || die "tools missing on the development machine; nothing was done"
}

# --- the channel to dev: the Proxmox host, bound to CT 192 (the self-test puts a fake ssh on PATH)
# pve_ssh gives ssh no stdin: inside a `while read` loop ssh would swallow the loop's input.
pve_ssh() { ssh -o BatchMode=yes "$PVE" "$@" </dev/null; }
pve_stream() { ssh -o BatchMode=yes "$PVE" "$@"; }
# dev_cmd <command> [args...]: the host's command line that runs it inside CT 192, each argument
# quoted for the host's shell.
dev_cmd() {
  local q
  printf -v q ' %q' "$@"
  printf 'pct exec %s --%s' "$DEV_ID" "$q"
}
dev_run() { pve_ssh "$(dev_cmd "$@")"; }
dev_run_in() { pve_stream "$(dev_cmd "$@")"; }
dev_sh() { dev_run bash -c "$1" _ "${@:2}"; }
# shellcheck disable=SC2016 # $1 and $@ belong to the shell inside the container
dev_compose() { dev_sh 'cd "$1" && shift && exec docker compose "$@"' "$DEPLOY" "$@"; }
by_hand() { printf "ssh %s \"pct exec %s -- bash -c 'cd %s && docker compose %s'\"" "$PVE" "$DEV_ID" "$DEPLOY" "$*"; }

# The occupancy file, changed only under a lock on dev and only when it still holds what this run
# read (compare and swap): two sessions cannot both take dev. Arguments: file, expected content,
# new content (empty: remove). Exit 3: the file changed meanwhile. No process stays behind.
OCC_CAS=$(
  cat <<'EOF'
set -eu
f=$1 old=$2 new=$3
exec 8>>"$f.lock"
flock -w 10 8 || { echo "the occupancy of dev is locked by another run" >&2; exit 75; }
cur=$(cat -- "$f" 2>/dev/null || true)
[ "$cur" = "$old" ] || exit 3
if [ -z "$new" ]; then rm -f -- "$f"; else printf '%s\n' "$new" >"$f.tmp" && mv -f -- "$f.tmp" "$f"; fi
EOF
)
occ_cas() { dev_sh "$OCC_CAS" "$OCCUPANCY" "$1" "$2"; }
# occ_json <state> [reason]: the occupancy of this run.
occ_json() {
  jq -nc --arg st "$1" --arg r "${2:-}" --arg b "$branch" --arg c "$sha" --arg t "$tag" --arg w "$who" \
    --arg s "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    '{state: $st, branch: $b, commit: $c, image: $t, since: $s, who: $w} + (if $r == "" then {} else {reason: $r} end)'
}

# SLOUCHCAT_VERSION=<tag> in dev's .env, in place; owner and mode stay, the content is never shown.
SET_VERSION=$(
  cat <<'EOF'
set -eu
f=$1/.env
[ -f "$f" ] || { echo "dev has no .env (refresh first)" >&2; exit 1; }
tmp=$(mktemp "$1/.env.deploy.XXXXXX")
trap 'rm -f "$tmp"' EXIT
V=$2 awk 'BEGIN { v = ENVIRON["V"] }
  index($0, "SLOUCHCAT_VERSION=") == 1 { if (!d) print "SLOUCHCAT_VERSION=" v; d = 1; next }
  { print } END { if (!d) print "SLOUCHCAT_VERSION=" v }' "$f" >"$tmp"
chown --reference="$f" "$tmp"
chmod --reference="$f" "$tmp"
mv -f "$tmp" "$f"
trap - EXIT
EOF
)

# The network of live TV on dev (concept 28 stage H, ADR 0051), in dev's .env and deploy folder.
# Arguments: deploy folder, host or bridge. host: compose.live-hostnet.yaml from stdin (the deployed
# commit's file) into the folder, owner and mode of compose.yaml, and named in COMPOSE_FILE right
# before compose.env.yaml, which stays last (bolt (a)). bridge: neither the name nor the file.
# Idempotent: the refresh writes COMPOSE_FILE anew from production, --keep-data keeps the last one.
SET_LIVE_NET=$(
  cat <<'EOF'
set -eu
d=$1 mode=$2 f=compose.live-hostnet.yaml
[ -f "$d/.env" ] || { echo "dev has no .env (refresh first)" >&2; exit 1; }
cur=$(awk 'index($0, "COMPOSE_FILE=") == 1 { print substr($0, 14); exit }' "$d/.env")
new=$(M=$mode F=$f awk -v s="$cur" 'BEGIN {
  n = split(s, a, ":"); out = ""
  if (n == 0 || a[n] != "compose.env.yaml") exit 3
  for (i = 1; i <= n; i++) {
    if (a[i] !~ /^compose[A-Za-z0-9._-]*\.yaml$/) exit 4
    if (a[i] == ENVIRON["F"]) continue
    if (i == n && ENVIRON["M"] == "host") out = out ENVIRON["F"] ":"
    out = out a[i] (i < n ? ":" : "")
  }
  print out }') || { echo "the COMPOSE_FILE of dev does not end with compose.env.yaml or names more than compose*.yaml files" >&2; exit 1; }
tmp=$(mktemp "$d/.env.deploy.XXXXXX")
trap 'rm -f "$tmp" "$d/.$f.deploy"' EXIT
if [ "$mode" = host ]; then
  cat >"$d/.$f.deploy"
  grep -q '^ *network_mode: host$' "$d/.$f.deploy" || { echo "the $f of the commit does not set network_mode: host" >&2; exit 1; }
  chown --reference="$d/compose.yaml" "$d/.$f.deploy"
  chmod --reference="$d/compose.yaml" "$d/.$f.deploy"
  mv -f "$d/.$f.deploy" "$d/$f"
else
  rm -f -- "$d/$f"
fi
V=$new awk 'BEGIN { v = ENVIRON["V"] }
  index($0, "COMPOSE_FILE=") == 1 { if (!d) print "COMPOSE_FILE=" v; d = 1; next }
  { print }' "$d/.env" >"$tmp"
chown --reference="$d/.env" "$tmp"
chmod --reference="$d/.env" "$tmp"
mv -f "$tmp" "$d/.env"
trap - EXIT
printf '%s\n' "$new"
EOF
)

# The way out. A second Ctrl-C or a dropped connection must not cut it short.
on_exit() {
  local rc=$? new
  trap '' INT TERM HUP
  trap - ERR
  set +e
  if [[ "$STARTED" == 1 && "$DONE" != 1 ]]; then
    info "stopping the stack of dev again"
    dev_compose down >/dev/null 2>&1 || err "could not stop the stack of dev: stop it by hand: $(by_hand down)"
  fi
  if [[ -n "$BUILD_DIR" ]]; then dev_run rm -rf -- "$BUILD_DIR" >/dev/null 2>&1; fi
  if [[ -n "$EXPORT" ]]; then rm -rf "$EXPORT"; fi
  if [[ "$CLAIMED" == 1 && "$OCC_FINAL" != 1 ]]; then
    if [[ "$DONE" == 1 ]]; then
      new=$RUNNING_OCC
    elif [[ "$DISTURBED" == 1 ]]; then
      new=$(occ_json stopped "${FAIL_REASON:-dev-deploy ended with exit $rc}") || new=''
    else
      new=$PREV_OCC
    fi
    if occ_cas "$PENDING" "$new" >/dev/null 2>&1; then
      if [[ "$DONE" != 1 && "$DISTURBED" == 1 ]]; then info "occupancy of dev: stopped (the reason is in it)"; fi
    else
      err "could not write $OCCUPANCY on dev; it still says pending (the next run needs --replace)"
    fi
  fi
  if [[ -n "$GUARD_LOG" && "$GUARDS_RED" != 1 ]]; then rm -f "$GUARD_LOG"; fi
  if [[ "$rc" != 0 ]]; then
    if [[ "$DISTURBED" == 1 ]]; then
      say "" && say "dev-deploy FAILED (exit $rc); see the FAIL line above. The stack of dev is down; run again once the cause is fixed" >&2
    else
      say "" && say "dev-deploy FAILED (exit $rc); see the FAIL line above. Dev was not touched" >&2
    fi
  fi
  exit "$rc"
}

for a in "$@"; do
  if [[ "$a" == -h || "$a" == --help ]]; then usage_text; exit 0; fi
done
while [[ $# -gt 0 ]]; do
  case "$1" in
    --replace) REPLACE=1; shift ;;
    --keep-data) KEEP_DATA=1; shift ;;
    --target-version) [[ $# -ge 2 ]] || usage; TARGET_VERSION=$2; shift 2 ;;
    --live-network) [[ $# -ge 2 && ("$2" == host || "$2" == bridge) ]] || usage; LIVE_NET=$2; shift 2 ;;
    --dry-run) DRY_RUN=1; shift ;;
    -*) usage ;;
    *) [[ -z "$REF" ]] || usage; REF=$1; shift ;;
  esac
done
[[ -n "$REF" ]] || usage
if [[ -n "$TARGET_VERSION" && ! "$TARGET_VERSION" =~ ^(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}$ ]]; then
  die "--target-version must be a plain X.Y.Z"
fi
trap on_exit EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
trap '' PIPE
trap 'on_err "$LINENO" "$BASH_COMMAND"' ERR

# Go on every run, also with --keep-data: the guards of step 3 run for each deployment.
need_tools git="apt install git" jq="apt install jq" ssh="apt install openssh-client" tar="apt install tar" \
  go="the Go of server/go.mod on PATH (export PATH=\"\$HOME/.local/bin:\$PATH\")"
repo=$(git -C "$here" rev-parse --show-toplevel)

# [1] The commit, the branch and the tag.
step 1 "resolve $REF"
sha=$(git -C "$repo" rev-parse --verify --quiet "$REF^{commit}") || die "$REF is no branch or commit here"
short=$(git -C "$repo" rev-parse --short=7 "$sha")
name=${REF#origin/}
if git -C "$repo" show-ref --verify --quiet "refs/heads/$name" || git -C "$repo" show-ref --verify --quiet "refs/remotes/origin/$name"; then
  branch=$name
  slug=$(printf '%s' "$name" | LC_ALL=C tr '[:upper:]' '[:lower:]' | sed -E 's/[^a-z0-9.]+/-/g; s/^[-.]+//; s/[-.]+$//' | cut -c1-60 | sed -E 's/[-.]+$//')
  [[ -n "$slug" ]] || slug=branch
else
  branch="commit:$sha"
  slug=commit
fi
# A tag that reads as a semantic version would count as a release (isRelease in
# server/internal/admin/update.go) and offer an install; a branch image must never.
[[ "$slug" =~ ^v?[0-9] ]] && slug="b-$slug"
tag="$slug-$short"
[[ "$tag" =~ ^[a-z][a-z0-9.-]{0,127}$ ]] || die "internal: tag '$tag'"
who=${SLOUCHCAT_DEV_WHO:-$(git -C "$repo" config user.name || echo unknown)}
ok "commit $sha, branch $branch, image $IMAGE:$tag (VERSION=$tag, a development build)"
# The network of live TV: what the run does is named here and checked before the start (bolt (c)).
HOSTNET=deploy/compose.live-hostnet.yaml
has_hostnet=0
git -C "$repo" cat-file -e "$sha:$HOSTNET" 2>/dev/null && has_hostnet=1
if [[ -z "$LIVE_NET" ]]; then
  if [[ "$has_hostnet" == 1 ]]; then LIVE_NET=host; else LIVE_NET=bridge; fi
elif [[ "$LIVE_NET" == host && "$has_hostnet" != 1 ]]; then
  die "--live-network host, but commit $short has no $HOSTNET"
fi
if [[ "$LIVE_NET" == host ]]; then
  ok "live TV network: host (the commit's $HOSTNET, right before compose.env.yaml)"
else
  ok "live TV network: bridge (no compose.live-hostnet.yaml)"
fi

if [[ "$DRY_RUN" == 1 ]]; then
  say ""
  say "dry run: the steps would be, every command for dev through $PVE as pct exec $DEV_ID -- ..."
  say "  [2/9] check that CT $DEV_ID is dev (compose.env.yaml: name Dev, sandbox on); read $OCCUPANCY,"
  say "        another branch or a pending deployment needs --replace; claim it as pending"
  say "  [3/9] git archive $short, go test ./... -run '^TestSandbox' -count=1 in its server/ (guards 1 and 2)"
  say "  [4/9] build $IMAGE:$tag on dev from git archive"
  if [[ "$KEEP_DATA" == 1 ]]; then
    say "  [5/9] keep the data of dev (--keep-data, only for the same branch); stop its stack"
  else
    say "  [5/9] refresh dev without start on $PVE (refresh.sh dev --no-start${TARGET_VERSION:+ --target-version $TARGET_VERSION})"
  fi
  say "  [6/9] SLOUCHCAT_VERSION=$tag in the .env of dev; live TV network $LIVE_NET ($(if [[ "$LIVE_NET" == host ]]; then
    echo "copy $HOSTNET of $short, COMPOSE_FILE with it before compose.env.yaml"
  else echo "COMPOSE_FILE without compose.live-hostnet.yaml"; fi));"
  say "        require sandbox on, name Dev, this image, no updater, no update channel, /media read-only"
  say "        without more below it, network mode $LIVE_NET in docker compose config"
  say "  [7/9] docker compose up -d; require healthz version $tag, sandbox true, name Dev"
  say "  [8/9] write $OCCUPANCY (running)"
  say "  [9/9] remove older branch images of ours on dev"
  DONE=1
  exit 0
fi

# [2] Dev and its occupancy: cheap, read-only, before the guards; then claimed.
step 2 "dev (CT $DEV_ID through $PVE) and its occupancy"
# shellcheck disable=SC2016 # $1 belongs to the shell inside the container
own=$(dev_sh 'cat -- "$1"' "$DEPLOY/compose.env.yaml" 2>/dev/null) ||
  die "cannot read $DEPLOY/compose.env.yaml in CT $DEV_ID through $PVE: does ssh to the host work, does CT $DEV_ID run (pct status $DEV_ID), is it set up (scripts/env/setup-target.sh dev)? Nothing was changed"
if ! grep -qE '^[[:space:]]+SLOUCHCAT_INSTANCE_NAME:[[:space:]]*"Dev"[[:space:]]*$' <<<"$own" ||
  ! grep -qE '^[[:space:]]+SLOUCHCAT_SANDBOX:[[:space:]]*"on"[[:space:]]*$' <<<"$own"; then
  die "CT $DEV_ID is not dev as this script knows it: its compose.env.yaml does not name SLOUCHCAT_INSTANCE_NAME \"Dev\" and SLOUCHCAT_SANDBOX \"on\". Nothing was changed; look at it on the host (pct exec $DEV_ID -- cat $DEPLOY/compose.env.yaml)"
fi
if grep -q 'SLOUCHCAT_UPDATE_CHANNEL' <<<"$own"; then
  die "the compose.env.yaml of CT $DEV_ID names an update channel: dev has none. Nothing was changed; write it anew (scripts/env/setup-target.sh dev)"
fi
ok "CT $DEV_ID is dev: compose.env.yaml names the instance Dev and sandbox mode"
# shellcheck disable=SC2016
PREV_OCC=$(dev_sh 'cat -- "$1" 2>/dev/null || true' "$OCCUPANCY") || die "cannot read $OCCUPANCY in CT $DEV_ID"
occ_state='' occ_branch=''
if [[ -n "$PREV_OCC" ]]; then
  occ_state=$(jq -r '.state // "running"' <<<"$PREV_OCC" 2>/dev/null) ||
    die "$OCCUPANCY on dev does not parse; look at it (pct exec $DEV_ID -- cat $OCCUPANCY) and remove it if it is junk"
  occ_branch=$(jq -r '.branch // ""' <<<"$PREV_OCC")
  info "dev: $(jq -r '"\(.state // "running"), branch \(.branch // "?"), commit \(.commit // "?"), since \(.since // "?"), by \(.who // "?")" + (if .reason then ", reason: \(.reason)" else "" end)' <<<"$PREV_OCC")"
else
  info "dev shows nothing yet"
fi
case "$occ_state" in
  '' | stopped) ;;
  pending)
    [[ "$REPLACE" == 1 ]] ||
      die "a deployment of $occ_branch to dev is under way (or died) since $(jq -r '.since // "?"' <<<"$PREV_OCC"), by $(jq -r '.who // "?"' <<<"$PREV_OCC"); if that run is gone, give --replace"
    ;;
  *)
    if [[ "$occ_branch" != "$branch" && "$REPLACE" != 1 ]]; then
      die "dev shows another branch ($occ_branch); give --replace to take it over"
    fi
    ;;
esac
if [[ "$KEEP_DATA" == 1 && ("$occ_state" != running || "$occ_branch" != "$branch") ]]; then
  die "--keep-data only for the same branch running on dev; dev shows '${occ_branch:-nothing}' (${occ_state:-empty})"
fi
PENDING=$(occ_json pending)
rc=0
occ_cas "$PREV_OCC" "$PENDING" || rc=$?
case "$rc" in
  0) CLAIMED=1 ;;
  3) die "the occupancy of dev changed while this run looked at it (another session?); run again" ;;
  *) die "could not claim $OCCUPANCY on dev (exit $rc)" ;;
esac
ok "dev is claimed for $branch (occupancy: pending)"

# [3] Guards 1 and 2 for this commit (concept 29 section 8.4, item 4).
step 3 "guards of sandbox mode for $short"
EXPORT=$(mktemp -d)
git -C "$repo" archive "$sha" | tar -x -C "$EXPORT"
[[ -d "$EXPORT/server" ]] || die "commit $short has no server/"
# What the tests need beyond the commit: the generated test media (gitignored, task
# testdata:media), read-only. The embedded web build needs nothing: dist/.gitkeep is committed.
media=''
for cand in "$repo/testdata/media" "$(git -C "$repo" rev-parse --path-format=absolute --git-common-dir)/../testdata/media"; do
  if [[ -d "$cand/Movies" && -d "$cand/Podcasts" ]]; then media=$(cd "$cand" && pwd); break; fi
done
[[ -n "$media" ]] || die "no generated test media (run task testdata:media in the repository root)"
mkdir -p "$EXPORT/testdata"
rm -rf "$EXPORT/testdata/media"
ln -s "$media" "$EXPORT/testdata/media"
GUARD_LOG=$(mktemp "${TMPDIR:-/tmp}/slouchcat-dev-deploy-$tag.XXXXXX.log")
info "go test ./... -run '^TestSandbox' -count=1 (log $GUARD_LOG, removed unless red)"
rc=0
(cd "$EXPORT/server" && nice -n 10 go test ./... -run '^TestSandbox' -count=1 -v) >"$GUARD_LOG" 2>&1 || rc=$?
if [[ "$rc" != 0 ]]; then
  GUARDS_RED=1
  grep -E '^(--- FAIL|FAIL|panic:)|_test\.go:[0-9]+:' "$GUARD_LOG" | head -40 | sed 's/^/        /' >&2 || true
  die "guards red for $short (exit $rc): nothing is built or deployed; the log stays at $GUARD_LOG"
fi
for t in TestSandboxHasATestPerRow TestSandboxCoversEveryOutwardSite; do
  if ! grep -q -- "--- PASS: $t " "$GUARD_LOG"; then
    GUARDS_RED=1
    die "guard $t did not run for $short: nothing is built or deployed; the log stays at $GUARD_LOG"
  fi
done
ok "guards green: $(grep -c -- '^--- PASS: TestSandbox' "$GUARD_LOG") TestSandbox tests passed, TestSandboxHasATestPerRow and TestSandboxCoversEveryOutwardSite among them"
rm -rf "$EXPORT"
EXPORT=''

# [4] Build on dev.
step 4 "build $IMAGE:$tag on dev"
BUILD_DIR=/root/build-$tag
# shellcheck disable=SC2016 # $1 belongs to the shell inside the container
git -C "$repo" archive "$sha" | dev_run_in bash -c 'rm -rf -- "$1" && mkdir -p -- "$1" && tar -x -C "$1"' _ "$BUILD_DIR" ||
  die "could not send the archive to dev"
dev_run docker build -f "$BUILD_DIR/deploy/Dockerfile" --build-arg "VERSION=$tag" -t "$IMAGE:$tag" "$BUILD_DIR" ||
  die "docker build failed on dev (its output is above); dev was not touched"
dev_run rm -rf -- "$BUILD_DIR" || true
BUILD_DIR=''
ok "built $IMAGE:$tag"

# [5] Data.
step 5 "data of dev"
DISTURBED=1
if [[ "$KEEP_DATA" == 1 ]]; then
  dev_compose down >/dev/null 2>&1 || die "docker compose down failed on dev; see why with: $(by_hand down)"
  ok "kept (--keep-data, same branch); stack stopped"
else
  args="dev --no-start${TARGET_VERSION:+ --target-version $TARGET_VERSION}"
  info "refresh.sh $args on $PVE (the checkout's refresh.sh)"
  pve_stream "bash -s -- $args" <"$here/refresh.sh" || die "the refresh of dev failed (its FAIL line is above); nothing started"
  ok "refreshed without start"
fi

# [6] The branch image and the check before the start.
step 6 "set the branch image and check before the start"
dev_sh "$SET_VERSION" "$DEPLOY" "$tag" || die "could not set SLOUCHCAT_VERSION in the .env of dev"
ok "SLOUCHCAT_VERSION=$tag in the .env of dev"
if [[ "$LIVE_NET" == host ]]; then
  compose_files=$(git -C "$repo" show "$sha:$HOSTNET" | dev_run_in bash -c "$SET_LIVE_NET" _ "$DEPLOY" host) ||
    die "could not put compose.live-hostnet.yaml of $short into COMPOSE_FILE of dev"
else
  compose_files=$(dev_sh "$SET_LIVE_NET" "$DEPLOY" bridge) || die "could not take compose.live-hostnet.yaml out of COMPOSE_FILE of dev"
fi
ok "live TV network $LIVE_NET: COMPOSE_FILE=$compose_files"
dev_run test -f "$DEPLOY/config/sandbox-required" || die "bolt (b): dev has no config/sandbox-required; nothing started"
ok "bolt (b): config/sandbox-required is there"
config=$(dev_compose config --format json 2>/dev/null) ||
  die "bolt (c): docker compose config failed on dev; nothing started. See why with: $(by_hand config -q)"
seen=$(jq -r '[.name // "-",
    .services.slouchcat.environment.SLOUCHCAT_SANDBOX // "-", .services.slouchcat.environment.SLOUCHCAT_INSTANCE_NAME // "-",
    .services.slouchcat.image // "-", (if .services.updater then "updater" else "none" end),
    (.services.slouchcat.environment.SLOUCHCAT_UPDATE_CHANNEL // "" | if . == "" then "none" else . end),
    ([.services.slouchcat.volumes[]? | select(.target == "/media")][0].read_only // false | tostring),
    ([.services.slouchcat.volumes[]? | select((.target // "") | startswith("/media/"))] | length | tostring),
    (.services.slouchcat.network_mode // "bridge"), (.services.slouchcat.ports // [] | length | tostring),
    (.services.slouchcat.environment.SLOUCHCAT_LIVE_NETWORK // "" | if . == "" then "none" else . end),
    ([.services // {} | keys[] | select(. != "slouchcat")] | length | tostring)]
  | map(tostring | if . == "" then "-" else gsub("\\s"; "_") end) | join(" ")' <<<"$config" 2>/dev/null) ||
  die "bolt (c): the output of docker compose config does not parse; nothing started"
config=''
read -r c_project c_sandbox c_name c_image c_updater c_channel c_media_ro c_media_extra c_netmode c_ports c_livenet c_others <<<"$seen"
[[ "$c_sandbox" == on ]] || die "bolt (c): docker compose config shows SLOUCHCAT_SANDBOX=$c_sandbox, not on; nothing started"
[[ "$c_project" == slouchcat ]] || die "docker compose config shows the project $c_project, not slouchcat; nothing started"
[[ "$c_name" == Dev ]] || die "docker compose config shows the name $c_name, not Dev; nothing started"
[[ "$c_image" == "$IMAGE:$tag" ]] || die "docker compose config shows the image $c_image, not $IMAGE:$tag; nothing started"
[[ "$c_updater" == none ]] || die "docker compose config shows an updater service on dev; nothing started"
[[ "$c_channel" == none ]] || die "docker compose config shows the update channel $c_channel on dev, which has none; nothing started"
[[ "$c_media_ro" == true ]] || die "docker compose config shows /media writable; nothing started"
[[ "$c_media_extra" == 0 ]] || die "docker compose config mounts more below /media (the podcast folder?); nothing started"
if [[ "$LIVE_NET" == host ]]; then
  [[ "$c_netmode" == host && "$c_livenet" == host ]] ||
    die "docker compose config shows network mode $c_netmode and SLOUCHCAT_LIVE_NETWORK $c_livenet, not host; nothing started"
  [[ "$c_ports" == 0 ]] || die "docker compose config shows published ports in network mode host; nothing started"
  [[ "$c_others" == 0 ]] || die "docker compose config shows another service beside slouchcat in network mode host; nothing started"
else
  [[ "$c_netmode" == bridge && "$c_livenet" == none ]] ||
    die "docker compose config shows network mode $c_netmode and SLOUCHCAT_LIVE_NETWORK $c_livenet, not the bridge network; nothing started"
fi
ok "bolt (c): SLOUCHCAT_SANDBOX=on, name Dev, image $IMAGE:$tag, no updater, no channel, /media read-only, network $LIVE_NET"

# [7] Start and check.
step 7 "start dev"
STARTED=1
dev_compose up -d >/dev/null 2>&1 ||
  die "docker compose up -d failed on dev. Its messages are not shown here (they can carry values of .env); see them, starting nothing, with: $(by_hand up --no-start)"
start=$SECONDS
answer=''
until answer=$(dev_run curl -fsS --max-time 10 "$HEALTH_URL" 2>/dev/null); do
  ((SECONDS - start < HEALTH_TIMEOUT)) || die "dev did not answer healthz within ${HEALTH_TIMEOUT}s"
  sleep "$HEALTH_INTERVAL"
done
h_version=$(jq -r '.version // ""' <<<"$answer" 2>/dev/null) || die "the health answer of dev does not parse"
h_sandbox=$(jq -r '.sandbox // false' <<<"$answer")
h_name=$(jq -r '.instanceName // ""' <<<"$answer")
[[ "$h_version" == "$tag" ]] || die "dev reports version '$h_version', not $tag"
[[ "$h_sandbox" == true ]] || die "dev reports sandbox $h_sandbox, not true"
[[ "$h_name" == Dev ]] || die "dev reports the name '$h_name', not Dev"
RUNNING_OCC=$(occ_json running)
DONE=1
ok "healthz: version $h_version, sandbox true, name Dev"

# [8] Occupancy.
step 8 "write the occupancy"
rc=0
occ_cas "$PENDING" "$RUNNING_OCC" || rc=$?
OCC_FINAL=1
case "$rc" in
  0) ok "$OCCUPANCY: running, $branch, $short, by $who" ;;
  3) info "$OCCUPANCY changed meanwhile (another session took dev over with --replace); left as it is" ;;
  *) err "could not write $OCCUPANCY (exit $rc); dev runs all the same, the file still says pending" ;;
esac

# [9] Older branch images.
step 9 "remove older branch images"
removed=0
while IFS= read -r old; do
  [[ -n "$old" && "$old" != "$tag" ]] || continue
  [[ "$old" =~ ^[a-z][a-z0-9.-]*-[0-9a-f]{7,40}$ ]] || continue
  if dev_run docker rmi "$IMAGE:$old" >/dev/null 2>&1; then
    info "removed $IMAGE:$old"
    removed=$((removed + 1))
  else
    info "kept $IMAGE:$old (in use?)"
  fi
done < <(dev_run docker images "$IMAGE" --format '{{.Tag}}' || true)
ok "$removed older branch image(s) removed; $IMAGE:$tag runs"

say ""
say "dev runs $branch ($short) as $IMAGE:$tag, sandbox on"
