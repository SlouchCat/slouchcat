#!/usr/bin/env bash
# Deploys a branch or a commit to dev (CT 192): concept 29 section 11, docs/dev/UMGEBUNGEN.md.
# Runs on the development machine inside a checkout (it needs git, jq and Go) and talks over ssh
# to the Proxmox host only: every command for dev runs there as `pct exec 192 -- ...`, bound to the
# id, never through an address of dev's own (a name that points elsewhere cannot make this script
# stop or rewrite another container). Before its first change it checks through that channel
# that CT 192 is dev: its compose.env.yaml names the instance Dev and sandbox mode.
#
#   dev-deploy.sh <branch or commit> [--replace] [--keep-data] [--target-version X.Y.Z] [--dry-run]
#
# Environment: SLOUCHCAT_PVE_HOST (default root@192.168.1.102), SLOUCHCAT_DEV_WHO (who deploys,
# for the occupancy file; default git user.name).
#
# Order: occupancy (read, then claimed as "pending"), guards 1 and 2 for exactly this commit
# (go test), build the two images on dev, refresh dev without start (refresh.sh --no-start: steps 1
# to 8), set the branch images, check docker compose config, start, check healthz and the updater,
# occupancy "running". Dev never starts in between: the refresh leaves the stack down, and the stack
# starts only with the branch images whose guards were green. A failure after the data were touched
# leaves dev's stack down and the occupancy "stopped" with the reason; a failure before that gives
# the occupancy back as it was.
#
# Dev has an updater companion of its own, built from the same commit, for one purpose: it switches
# the multicast companion (concept 33, Marco's decision of 2026-12-22). It never installs a release
# there. It has no update channel, and the tag of both images, which is their version too, does not
# read as a version: updater.Newer finds no release newer than a running version it cannot parse, so
# /install is refused, and selfUpdate of server/cmd/updater ends at once for the same reason.
# refresh.sh still leaves dev without an updater; this script adds it in step 6.
#
# The refresh is the checkout's scripts/env/refresh.sh, not the deployed commit's: the refresh is
# infrastructure, the commit is the payload. The guard tests come from the deployed commit itself.
#
# --keep-data leaves out the refresh, so dev's database stays with every migration applied to it. The
# same branch may do that. Another one may with --replace, if the commit running on dev (from the
# occupancy) is an ancestor of the one deployed: only a descendant knows all those migrations.
#
# The small helpers (ok, die, need_tools, ...) are copied on purpose into each script of
# scripts/env/: the piped ones cannot source a library. Keep them in step.
set -euo pipefail
set -E

usage_text() {
  cat <<'EOF'
usage: dev-deploy.sh <branch or commit> [--replace] [--keep-data] [--target-version X.Y.Z] [--dry-run]

  <branch or commit>  what dev shows next (a local or origin/ branch, or a commit)
  --replace           dev shows another branch (or a deployment is pending): take it over
  --keep-data         no refresh, the data of dev stay: for the branch running on dev, or with
                      --replace for another one that descends from the commit running on dev
  --target-version    passed on to refresh.sh, needed while production runs a version without
                      sandbox mode (below 1.45.0)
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
UPDATER_IMAGE=ghcr.io/slouchcat/slouchcat-updater
UPDATER_CONTAINER=slouchcat-updater
# The phases in which the updater installs, and those in which it switches the multicast companion:
# Phase.Running() in server/internal/updater/updater.go and CompanionPhase.Running() in multicast.go
# there. Keep in step with them and with refresh.sh.
RUNNING_PHASES=" checking backing_up pulling verifying restarting waiting "
COMPANION_PHASES=" checking preparing starting restarting waiting removing "
HEALTH_URL=http://127.0.0.1:8096/api/v1/healthz
HEALTH_TIMEOUT=${SLOUCHCAT_DEV_HEALTH_TIMEOUT:-600}
HEALTH_INTERVAL=${SLOUCHCAT_DEV_HEALTH_INTERVAL:-5}
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

REF='' REPLACE=0 KEEP_DATA=0 TARGET_VERSION='' DRY_RUN=0
STARTED=0 DONE=0 BUILD_DIR='' EXPORT='' GUARD_LOG='' GUARDS_RED=0 FAIL_REASON=''
CLAIMED=0 DISTURBED=0 OCC_FINAL=0 PREV_OCC='' PENDING='' RUNNING_OCC='' KEEP_WHY=''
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

# ENV_GET <file> <key>: the value of the last KEY= line, read as env_get in refresh.sh reads it
# (keep them in step): quotes around it go, and so does a comment after it. Exit 3 for a line it
# cannot read safely: a quote without its end, or text after the closing quote.
ENV_GET=$(
  cat <<'EOF'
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
EOF
)
# occ_json <state> [reason]: the occupancy of this run.
occ_json() {
  jq -nc --arg st "$1" --arg r "${2:-}" --arg b "$branch" --arg c "$sha" --arg t "$tag" --arg w "$who" \
    --arg s "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    '{state: $st, branch: $b, commit: $c, image: $t, since: $s, who: $w} + (if $r == "" then {} else {reason: $r} end)'
}

# SET_ENV <deploy folder> <KEY=value>...: sets these lines in dev's .env, all in one replacement of
# the file; owner and mode stay, the content is never shown.
SET_ENV=$(
  cat <<'EOF'
set -eu
d=$1 f=$1/.env
shift
[ -f "$f" ] || { echo "dev has no .env (refresh first)" >&2; exit 1; }
tmp=$(mktemp "$d/.env.deploy.XXXXXX")
trap 'rm -f "$tmp"' EXIT
S=$(printf '%s\n' "$@") awk 'BEGIN {
    n = split(ENVIRON["S"], s, "\n")
    for (i = 1; i <= n; i++) k[i] = substr(s[i], 1, index(s[i], "="))
  }
  { for (i = 1; i <= n; i++) if (index($0, k[i]) == 1) { if (!d[i]) print s[i]; d[i] = 1; next }
    print }
  END { for (i = 1; i <= n; i++) if (!d[i]) print s[i] }' "$f" >"$tmp"
chown --reference="$f" "$tmp"
chmod --reference="$f" "$tmp"
mv -f "$tmp" "$f"
trap - EXIT
EOF
)

# PUT_COMPOSE <deploy folder> <name>: stdin becomes this compose file, in one step, with owner and
# mode of the compose.yaml there. A link at that name is replaced, never followed.
PUT_COMPOSE=$(
  cat <<'EOF'
set -eu
f=$1/$2 ref=$1/compose.yaml
[ -f "$ref" ] && [ ! -L "$ref" ] || { echo "dev has no regular compose.yaml (refresh first)" >&2; exit 1; }
tmp=$(mktemp "$1/.$2.deploy.XXXXXX")
trap 'rm -f "$tmp"' EXIT
cat >"$tmp"
[ -s "$tmp" ] || { echo "$2 arrived empty" >&2; exit 1; }
chown --reference="$ref" "$tmp"
chmod --reference="$ref" "$tmp"
mv -fT "$tmp" "$f"
trap - EXIT
EOF
)

# GET_STATE <file>: a state file of the updater, nothing for a missing one. The server of dev can
# write that folder: anything but a regular file is refused.
GET_STATE=$(
  cat <<'EOF'
[ -e "$1" ] || [ -L "$1" ] || exit 0
[ -f "$1" ] && [ ! -L "$1" ] || exit 4
exec head -c 65536 -- "$1"
EOF
)
# updater_idle: dies while the updater of dev installs or switches the multicast companion: .env may
# name half of an order then (concept 33). Dev without an updater so far has neither file.
updater_idle() {
  local f raw phase rolling
  for f in state.json multicast.json; do
    raw=$(dev_sh "$GET_STATE" "$DEPLOY/updater/$f") || die "cannot read updater/$f on dev as a regular file; dev was not touched"
    phase=$(jq -r '.phase // ""' <<<"$raw" 2>/dev/null) ||
      die "updater/$f on dev does not parse; look at it (pct exec $DEV_ID -- cat $DEPLOY/updater/$f). Dev was not touched"
    rolling=$(jq -r '.rollingBack // false' <<<"$raw")
    if [[ "$f" == state.json ]]; then
      [[ "$RUNNING_PHASES" != *" $phase "* && "$rolling" != true ]] ||
        die "the updater of dev is installing or taking an install back (updater/state.json); run again when it is done. Dev was not touched"
    else
      [[ "$COMPANION_PHASES" != *" $phase "* ]] ||
        die "the updater of dev is switching the multicast companion (updater/multicast.json, phase $phase); run again when it is done. Dev was not touched"
    fi
  done
}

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
# The same holds for the updater of dev, whose version is this tag too: only a version it cannot parse
# keeps /install and its self-update from putting a release on dev (see the head of this file).
[[ "$tag" =~ ^[a-z][a-z0-9.-]{0,127}$ && ! "$tag" =~ ^v?[0-9] ]] || die "internal: tag '$tag'"
who=${SLOUCHCAT_DEV_WHO:-$(git -C "$repo" config user.name || echo unknown)}
ok "commit $sha, branch $branch, image $IMAGE:$tag (VERSION=$tag, a development build)"
for f in deploy/Dockerfile.updater deploy/compose.updater.yaml deploy/compose.multicast.yaml; do
  [[ "$(git -C "$repo" ls-tree "$sha" -- "$f")" == 100644\ blob\ * ]] ||
    die "commit $short has no regular file $f, which the updater of dev needs. Nothing was changed"
done

if [[ "$DRY_RUN" == 1 ]]; then
  say ""
  say "dry run: the steps would be, every command for dev through $PVE as pct exec $DEV_ID -- ..."
  say "  [2/9] check that CT $DEV_ID is dev (compose.env.yaml: name Dev, sandbox on); read $OCCUPANCY,"
  say "        another branch or a pending deployment needs --replace; require an idle updater; claim it as pending"
  say "  [3/9] git archive $short, go test ./... -run '^TestSandbox' -count=1 in its server/ (guards 1 and 2)"
  say "  [4/9] build $IMAGE:$tag and $UPDATER_IMAGE:$tag on dev from git archive"
  if [[ "$KEEP_DATA" == 1 ]]; then
    say "  [5/9] keep the data of dev (--keep-data: the branch running on dev, or with --replace another one"
    say "        that descends from the commit running on dev; checked in step 2); stop its stack"
  else
    say "  [5/9] refresh dev without start on $PVE (refresh.sh dev --no-start${TARGET_VERSION:+ --target-version $TARGET_VERSION})"
  fi
  say "  [6/9] compose.updater.yaml and compose.multicast.yaml of the commit into $DEPLOY; in the .env of dev"
  say "        SLOUCHCAT_VERSION and SLOUCHCAT_UPDATER_VERSION=$tag, SLOUCHCAT_DEPLOY_DIR, and compose.updater.yaml"
  say "        in COMPOSE_FILE (compose.multicast.yaml stays in or out of it, as it is); require sandbox on, name"
  say "        Dev, these images, no update channel or manifest address, an updater with nothing but the Docker"
  say "        socket and $DEPLOY, /media read-only without more below it in docker compose config"
  say "  [7/9] docker compose up -d; require healthz version $tag, sandbox true, name Dev, and a running updater"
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
if [[ "$KEEP_DATA" == 1 ]]; then
  [[ "$occ_state" == running ]] ||
    die "--keep-data only while a deployment runs on dev; dev shows '${occ_branch:-nothing}' (${occ_state:-empty}). Nothing was changed"
  if [[ "$occ_branch" == "$branch" ]]; then
    KEEP_WHY="same branch"
  else
    # Another branch, with --replace (required above). The commit comes from a file on dev: it reaches
    # git only as a full hash.
    occ_commit=$(jq -r '.commit // ""' <<<"$PREV_OCC" 2>/dev/null) || occ_commit=''
    [[ "$occ_commit" =~ ^[0-9a-f]{40}$ ]] ||
      die "--keep-data for another branch: the occupancy of dev names no full commit hash, so nobody can tell which migrations its data have. Nothing was changed; without --keep-data the refresh replaces the data of dev"
    git -C "$repo" cat-file -e "$occ_commit^{commit}" 2>/dev/null ||
      die "--keep-data for another branch: the commit running on dev ($occ_commit, $occ_branch) is not in this repository. Nothing was changed; fetch it and run again"
    rc=0
    git -C "$repo" merge-base --is-ancestor "$occ_commit" "$sha" || rc=$?
    case "$rc" in
      0) KEEP_WHY="$branch descends from ${occ_commit:0:7} of $occ_branch" ;;
      1) die "--keep-data for another branch: the commit running on dev (${occ_commit:0:7}, $occ_branch) is no ancestor of $short, which may lack migrations the data of dev already have. Nothing was changed; merge it first, or without --keep-data the refresh replaces the data of dev" ;;
      *) die "--keep-data for another branch: git merge-base failed (exit $rc). Nothing was changed" ;;
    esac
  fi
  ok "the data of dev can stay: $KEEP_WHY"
fi
updater_idle
ok "the updater of dev is idle (or dev has none yet)"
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
step 4 "build the images of $tag on dev"
BUILD_DIR=/root/build-$tag
# shellcheck disable=SC2016 # $1 belongs to the shell inside the container
git -C "$repo" archive "$sha" | dev_run_in bash -c 'rm -rf -- "$1" && mkdir -p -- "$1" && tar -x -C "$1"' _ "$BUILD_DIR" ||
  die "could not send the archive to dev"
dev_run docker build -f "$BUILD_DIR/deploy/Dockerfile" --build-arg "VERSION=$tag" -t "$IMAGE:$tag" "$BUILD_DIR" ||
  die "docker build failed on dev (its output is above); dev was not touched"
ok "built $IMAGE:$tag"
dev_run docker build -f "$BUILD_DIR/deploy/Dockerfile.updater" --build-arg "VERSION=$tag" -t "$UPDATER_IMAGE:$tag" "$BUILD_DIR" ||
  die "docker build of the updater failed on dev (its output is above); dev was not touched"
ok "built $UPDATER_IMAGE:$tag"
dev_run rm -rf -- "$BUILD_DIR" || true
BUILD_DIR=''

# [5] Data. Guards and builds took minutes: somebody may have switched the companion meanwhile. Both
# ways stop the stack with dev's old .env, whose list names the updater if one runs.
step 5 "data of dev"
updater_idle
DISTURBED=1
if [[ "$KEEP_DATA" == 1 ]]; then
  dev_compose down >/dev/null 2>&1 || die "docker compose down failed on dev; see why with: $(by_hand down)"
  ok "kept (--keep-data, $KEEP_WHY); stack stopped"
else
  args="dev --no-start${TARGET_VERSION:+ --target-version $TARGET_VERSION}"
  info "refresh.sh $args on $PVE (the checkout's refresh.sh)"
  pve_stream "bash -s -- $args" <"$here/refresh.sh" || die "the refresh of dev failed (its FAIL line is above); nothing started"
  ok "refreshed without start"
fi

# [6] The branch images, the updater and the check before the start. compose.multicast.yaml only lies
# ready for the switch: whether the list names it is Marco's choice on dev (or production's, after a
# refresh) and stays.
step 6 "set the branch images and check before the start"
for f in compose.updater.yaml compose.multicast.yaml; do
  git -C "$repo" show "$sha:deploy/$f" | dev_run_in bash -c "$PUT_COMPOSE" _ "$DEPLOY" "$f" ||
    die "could not write $f of $short into $DEPLOY on dev; nothing started"
done
ok "compose.updater.yaml and compose.multicast.yaml of $short in $DEPLOY"
list=$(dev_sh "$ENV_GET" "$DEPLOY/.env" COMPOSE_FILE) ||
  die "the line COMPOSE_FILE= in the .env of dev cannot be read safely (a quote without its end, or text after the closing quote); nothing started"
IFS=: read -r -a files <<<"$list"
for f in "${files[@]}"; do
  [[ "$f" =~ ^compose[A-Za-z0-9._-]*\.yaml$ ]] ||
    die "COMPOSE_FILE in the .env of dev is no plain list of compose*.yaml; nothing started. Run again without --keep-data (the refresh writes it anew)"
done
[[ ${#files[@]} -gt 0 && "${files[-1]}" == compose.env.yaml ]] ||
  die "COMPOSE_FILE in the .env of dev does not end with compose.env.yaml; nothing started. Run again without --keep-data (the refresh writes it anew)"
if [[ ":$list:" != *:compose.updater.yaml:* ]]; then
  files=("${files[@]:0:${#files[@]}-1}" compose.updater.yaml compose.env.yaml)
fi
list=$(IFS=:; echo "${files[*]}")
dev_sh "$SET_ENV" "$DEPLOY" "COMPOSE_FILE=$list" "SLOUCHCAT_DEPLOY_DIR=$DEPLOY" "SLOUCHCAT_VERSION=$tag" "SLOUCHCAT_UPDATER_VERSION=$tag" ||
  die "could not set the versions and COMPOSE_FILE in the .env of dev; nothing started"
ok "SLOUCHCAT_VERSION=$tag and SLOUCHCAT_UPDATER_VERSION=$tag in the .env of dev, COMPOSE_FILE=$list"
dev_run test -f "$DEPLOY/config/sandbox-required" || die "bolt (b): dev has no config/sandbox-required; nothing started"
ok "bolt (b): config/sandbox-required is there"
# Production's recording folder (concept 32, K32-S-19): the refresh copies production's .env, so
# RECORDINGS_DIR on dev names production's folder; refresh.sh never takes compose.recordings.yaml.
# Read as refresh.sh reads it (ENV_GET); a value set that is empty without its trailing slashes
# (RECORDINGS_DIR=/) would switch the comparison off: stop.
rec_set=$(dev_sh "$ENV_GET" "$DEPLOY/.env" RECORDINGS_DIR) ||
  die "bolt (c): the line RECORDINGS_DIR= in the .env of dev cannot be read safely (a quote without its end, or text after the closing quote); nothing started"
rec_dir=$rec_set
while [[ "$rec_dir" == */ ]]; do rec_dir=${rec_dir%/}; done
[[ -z "$rec_set" || -n "$rec_dir" ]] ||
  die "bolt (c): the .env of dev names RECORDINGS_DIR=$rec_set: nothing is left after the trailing slashes, so production's recording folder cannot be compared; nothing started"
config=$(dev_compose config --format json 2>/dev/null) ||
  die "bolt (c): docker compose config failed on dev; nothing started. See why with: $(by_hand config -q)"
# The updater holds the Docker socket: besides it and the deploy folder it mounts nothing, and the two
# empty tmpfs hide config/ and cache/ from it.
seen=$(jq -r '[.name // "-",
    .services.slouchcat.environment.SLOUCHCAT_SANDBOX // "-", .services.slouchcat.environment.SLOUCHCAT_INSTANCE_NAME // "-",
    .services.slouchcat.image // "-", (if .services.updater then .services.updater.image // "-" else "none" end),
    ([.services.slouchcat, .services.updater | .environment.SLOUCHCAT_UPDATE_CHANNEL // "" | select(. != "")][0] // "none"),
    ([.services.slouchcat, .services.updater | .environment.SLOUCHCAT_UPDATE_MANIFEST_URL // "" | select(. != "")] | length | tostring),
    (([.services.updater.volumes[]? | select(
        (.type == "bind" and .source == "/var/run/docker.sock" and .target == "/var/run/docker.sock")
        or (.type == "bind" and .source == $dep and .target == $dep)
        or (.type == "tmpfs" and (.target == $dep + "/config" or .target == $dep + "/cache")) | not)] | length)
      + (.services.updater.volumes_from // [] | length) | tostring),
    ([.services.updater.volumes[]? | select(.type == "tmpfs") | .target | select(. == $dep + "/config" or . == $dep + "/cache")]
      | unique | length | tostring),
    ([.services.slouchcat.volumes[]? | select(.target == "/media")][0].read_only // false | tostring),
    ([.services.slouchcat.volumes[]? | select((.target // "") | startswith("/media/"))] | length | tostring),
    ([.services[]?.volumes[]? | select((.read_only // false) | not)
      | select((.target // "") as $t | $t == "/recordings" or ($t | startswith("/recordings/"))
        or ($rec != "" and ((.source // "") as $s | $s != "" and
          ($s == $rec or ($s | startswith($rec + "/")) or ($rec | startswith(($s | rtrimstr("/")) + "/"))))))]
      | length | tostring)]
  | map(tostring | if . == "" then "-" else gsub("\\s"; "_") end) | join(" ")' --arg rec "$rec_dir" --arg dep "$DEPLOY" <<<"$config" 2>/dev/null) ||
  die "bolt (c): the output of docker compose config does not parse; nothing started"
config=''
read -r c_project c_sandbox c_name c_image c_updater c_channel c_manifest c_upd_extra c_upd_masks c_media_ro c_media_extra c_rec_writable <<<"$seen"
[[ "$c_sandbox" == on ]] || die "bolt (c): docker compose config shows SLOUCHCAT_SANDBOX=$c_sandbox, not on; nothing started"
[[ "$c_project" == slouchcat ]] || die "docker compose config shows the project $c_project, not slouchcat; nothing started"
[[ "$c_name" == Dev ]] || die "docker compose config shows the name $c_name, not Dev; nothing started"
[[ "$c_image" == "$IMAGE:$tag" ]] || die "docker compose config shows the image $c_image, not $IMAGE:$tag; nothing started"
[[ "$c_updater" != none ]] || die "docker compose config shows no updater service on dev; nothing started"
[[ "$c_updater" == "$UPDATER_IMAGE:$tag" ]] || die "docker compose config shows the updater image $c_updater, not $UPDATER_IMAGE:$tag; nothing started"
[[ "$c_channel" == none ]] || die "docker compose config shows the update channel $c_channel on dev, which has none; nothing started"
[[ "$c_manifest" == 0 ]] || die "docker compose config shows a SLOUCHCAT_UPDATE_MANIFEST_URL on dev, which has none; nothing started"
[[ "$c_upd_extra" == 0 ]] ||
  die "bolt (c): docker compose config mounts more into the updater than the Docker socket, $DEPLOY and the empty config and cache; nothing started"
[[ "$c_upd_masks" == 2 ]] ||
  die "bolt (c): docker compose config does not hide config and cache of $DEPLOY from the updater; nothing started"
[[ "$c_media_ro" == true ]] || die "docker compose config shows /media writable; nothing started"
[[ "$c_media_extra" == 0 ]] || die "docker compose config mounts more below /media (the podcast folder?); nothing started"
[[ "$c_rec_writable" == 0 ]] ||
  die "bolt (c): docker compose config mounts /recordings or production's recording folder writable; nothing started"
ok "bolt (c): SLOUCHCAT_SANDBOX=on, name Dev, image $IMAGE:$tag, updater $UPDATER_IMAGE:$tag without media, no channel, /media read-only, no recording folder writable"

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
ok "healthz: version $h_version, sandbox true, name Dev"
# The updater starts before the server: one that ends at its start has restarted by now.
u_state=$(dev_run docker inspect -f '{{.State.Status}} {{.RestartCount}}' "$UPDATER_CONTAINER" 2>/dev/null) ||
  die "the container $UPDATER_CONTAINER is missing on dev"
[[ "$u_state" == "running 0" ]] ||
  die "the updater of dev does not run steadily (status ${u_state% *}, ${u_state##* } restarts); see why, starting only it, with: $(by_hand up updater)"
RUNNING_OCC=$(occ_json running)
DONE=1
ok "$UPDATER_CONTAINER runs"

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
for img in "$IMAGE" "$UPDATER_IMAGE"; do
  while IFS= read -r old; do
    [[ -n "$old" && "$old" != "$tag" ]] || continue
    [[ "$old" =~ ^[a-z][a-z0-9.-]*-[0-9a-f]{7,40}$ ]] || continue
    if dev_run docker rmi "$img:$old" >/dev/null 2>&1; then
      info "removed $img:$old"
      removed=$((removed + 1))
    else
      info "kept $img:$old (in use?)"
    fi
  done < <(dev_run docker images "$img" --format '{{.Tag}}' || true)
done
ok "$removed older branch image(s) removed; $IMAGE:$tag and $UPDATER_IMAGE:$tag run"

say ""
say "dev runs $branch ($short) as $IMAGE:$tag, sandbox on"
