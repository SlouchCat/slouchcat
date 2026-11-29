#!/usr/bin/env bash
# Deploys a branch or a commit to dev (CT 192): concept 29 section 11, docs/dev/UMGEBUNGEN.md.
# Runs on the development machine inside a checkout (it needs git and Go) and talks over ssh to
# the Proxmox host (for the refresh) and to the dev container (build, start, check).
#
#   dev-deploy.sh <branch or commit> [--replace] [--keep-data] [--target-version X.Y.Z] [--dry-run]
#
#   --replace         dev shows another branch now: take it over (the occupancy file names it).
#   --keep-data       the same branch stays: no refresh, its data stay.
#   --target-version  passed on to refresh.sh, needed while production runs a version without
#                     sandbox mode (refresh.sh, MIN_SANDBOX_VERSION).
#   --dry-run         prints the steps, runs nothing.
#
# Environment: SLOUCHCAT_PVE_HOST (default root@192.168.1.102), SLOUCHCAT_DEV_CT (default
# root@slouchcat-dev, an address works too), SLOUCHCAT_DEV_WHO (who deploys, for the occupancy
# file; default git user.name).
#
# Order: guards 1 and 2 for exactly this commit (go test), occupancy, build the image on dev,
# refresh dev without start (refresh.sh --no-start: steps 1 to 8), set the branch image, check
# docker compose config, start, check healthz. Dev never starts in between: the refresh leaves the
# stack down, and the stack starts only with the branch image whose guards were green.
set -euo pipefail

PVE=${SLOUCHCAT_PVE_HOST:-root@192.168.1.102}
DEV=${SLOUCHCAT_DEV_CT:-root@slouchcat-dev}
DEPLOY=/opt/slouchcat/deploy
OCCUPANCY=$DEPLOY/dev-occupancy.json
IMAGE=ghcr.io/slouchcat/slouchcat
HEALTH_URL=http://127.0.0.1:8096/api/v1/healthz
HEALTH_TIMEOUT=${SLOUCHCAT_DEV_HEALTH_TIMEOUT:-600}
HEALTH_INTERVAL=${SLOUCHCAT_DEV_HEALTH_INTERVAL:-5}
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

REF='' REPLACE=0 KEEP_DATA=0 TARGET_VERSION='' DRY_RUN=0
STARTED=0 DONE=0 BUILD_DIR='' EXPORT=''

step() { printf '\n[%s/9] %s\n' "$1" "$2"; }
ok() { printf '  ok    %s\n' "$*"; }
info() { printf '  ..    %s\n' "$*"; }
die() { printf '  FAIL  %s\n' "$*" >&2; exit 1; }
usage() {
  echo "usage: dev-deploy.sh <branch or commit> [--replace] [--keep-data] [--target-version X.Y.Z] [--dry-run]" >&2
  exit 2
}

# Every remote command goes through these two (the self-test puts a fake ssh on PATH).
pve_ssh() { ssh -o BatchMode=yes "$PVE" "$@"; }
dev_ssh() { ssh -o BatchMode=yes "$DEV" "$@"; }
dev_compose() { dev_ssh "cd $DEPLOY && docker compose $*"; }

on_exit() {
  local rc=$?
  set +e
  if [[ "$STARTED" == 1 && "$DONE" != 1 ]]; then
    printf '  ..    stopping the stack of dev again\n' >&2
    dev_compose down >/dev/null 2>&1 || printf '  FAIL  could not stop the stack of dev: stop it by hand\n' >&2
  fi
  if [[ -n "$BUILD_DIR" ]]; then dev_ssh "rm -rf $BUILD_DIR" >/dev/null 2>&1; fi
  if [[ -n "$EXPORT" ]]; then rm -rf "$EXPORT"; fi
  if [[ "$rc" != 0 ]]; then printf '\ndev-deploy FAILED (exit %s); see the FAIL line above\n' "$rc" >&2; fi
  exit "$rc"
}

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
if [[ -n "$TARGET_VERSION" && ! "$TARGET_VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  die "--target-version must be a plain X.Y.Z"
fi
trap on_exit EXIT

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
ok "commit $sha, branch $branch, image $IMAGE:$tag (VERSION=$tag, a development build)"

if [[ "$DRY_RUN" == 1 ]]; then
  echo ""
  echo "dry run: the steps would be"
  echo "  [2/9] git archive $short, go test ./... -run '^TestSandbox' -count=1 in its server/ (guards 1 and 2)"
  echo "  [3/9] read $OCCUPANCY on $DEV; another branch needs --replace"
  echo "  [4/9] build $IMAGE:$tag on $DEV from git archive"
  if [[ "$KEEP_DATA" == 1 ]]; then
    echo "  [5/9] keep the data of dev (--keep-data, only for the same branch)"
  else
    echo "  [5/9] refresh dev without start on $PVE (refresh.sh dev --no-start${TARGET_VERSION:+ --target-version $TARGET_VERSION})"
  fi
  echo "  [6/9] SLOUCHCAT_VERSION=$tag in the .env of dev; require sandbox on, name Dev, this image in docker compose config"
  echo "  [7/9] docker compose up -d; require healthz version $tag, sandbox true, name Dev"
  echo "  [8/9] write $OCCUPANCY"
  echo "  [9/9] remove older branch images of ours on dev"
  DONE=1
  exit 0
fi

# [2] Guards 1 and 2 for this commit (concept 29 section 8.4, item 4).
step 2 "guards of sandbox mode for $short"
command -v go >/dev/null || die "go is not on PATH (export PATH=\"\$HOME/.local/bin:\$PATH\")"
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
log=${TMPDIR:-/tmp}/slouchcat-dev-deploy-$tag.log
info "go test ./... -run '^TestSandbox' -count=1 (log $log)"
rc=0
(cd "$EXPORT/server" && nice -n 10 go test ./... -run '^TestSandbox' -count=1 -v) >"$log" 2>&1 || rc=$?
if [[ "$rc" != 0 ]]; then
  grep -E '^(--- FAIL|FAIL|panic:)|_test\.go:[0-9]+:' "$log" | head -40 | sed 's/^/        /' >&2 || true
  die "guards red for $short (exit $rc): nothing is built or deployed"
fi
for t in TestSandboxHasATestPerRow TestSandboxCoversEveryOutwardSite; do
  grep -q -- "--- PASS: $t " "$log" || die "guard $t did not run for $short: nothing is built or deployed"
done
ok "guards green: $(grep -c -- '^--- PASS: TestSandbox' "$log") TestSandbox tests passed, TestSandboxHasATestPerRow and TestSandboxCoversEveryOutwardSite among them"
rm -rf "$EXPORT"
EXPORT=''

# [3] Occupancy.
step 3 "occupancy of dev"
occ=$(dev_ssh "cat $OCCUPANCY 2>/dev/null || true") || die "no ssh to $DEV"
occ_branch=''
if [[ -n "$occ" ]]; then
  occ_branch=$(jq -r '.branch // ""' <<<"$occ" 2>/dev/null) || die "$OCCUPANCY on dev does not parse"
  info "dev shows $(jq -r '"branch \(.branch // "?"), commit \(.commit // "?"), since \(.since // "?"), by \(.who // "?")"' <<<"$occ")"
else
  info "dev shows nothing yet"
fi
if [[ -n "$occ_branch" && "$occ_branch" != "$branch" && "$REPLACE" != 1 ]]; then
  die "dev shows another branch ($occ_branch); give --replace to take it over"
fi
if [[ "$KEEP_DATA" == 1 && "$occ_branch" != "$branch" ]]; then
  die "--keep-data only for the same branch; dev shows '${occ_branch:-nothing}'"
fi
ok "dev may take $branch"

# [4] Build on dev.
step 4 "build $IMAGE:$tag on dev"
BUILD_DIR=/root/build-$tag
git -C "$repo" archive "$sha" | dev_ssh "rm -rf $BUILD_DIR && mkdir -p $BUILD_DIR && tar -x -C $BUILD_DIR" || die "could not send the archive to dev"
dev_ssh "docker build -f $BUILD_DIR/deploy/Dockerfile --build-arg VERSION=$tag -t $IMAGE:$tag $BUILD_DIR" || die "docker build failed on dev"
dev_ssh "rm -rf $BUILD_DIR" || true
BUILD_DIR=''
ok "built $IMAGE:$tag"

# [5] Data.
step 5 "data of dev"
if [[ "$KEEP_DATA" == 1 ]]; then
  dev_compose down >/dev/null || die "docker compose down failed on dev"
  ok "kept (--keep-data, same branch); stack stopped"
else
  args="dev --no-start${TARGET_VERSION:+ --target-version $TARGET_VERSION}"
  info "refresh.sh $args on $PVE"
  pve_ssh "bash -s -- $args" <"$here/refresh.sh" || die "the refresh of dev failed; nothing started"
  ok "refreshed without start"
fi

# [6] The branch image and the check before the start.
step 6 "set the branch image and check before the start"
# shellcheck disable=SC2016 # the remote script's own variables
dev_ssh "bash -s -- $tag" <<'EOF' || die "could not set SLOUCHCAT_VERSION in the .env of dev"
set -euo pipefail
f=/opt/slouchcat/deploy/.env
[ -f "$f" ] || { echo "dev has no .env (refresh first)" >&2; exit 1; }
tmp=$(mktemp /opt/slouchcat/deploy/.env.deploy.XXXXXX)
awk -v v="$1" 'index($0, "SLOUCHCAT_VERSION=") == 1 { if (!d) print "SLOUCHCAT_VERSION=" v; d = 1; next }
  { print } END { if (!d) print "SLOUCHCAT_VERSION=" v }' "$f" >"$tmp"
chown --reference="$f" "$tmp"
chmod --reference="$f" "$tmp"
mv -f "$tmp" "$f"
EOF
ok "SLOUCHCAT_VERSION=$tag in the .env of dev"
dev_ssh "test -e $DEPLOY/config/sandbox-required" || die "bolt (b): dev has no config/sandbox-required; nothing started"
ok "bolt (b): config/sandbox-required is there"
config=$(dev_compose config --format json 2>/dev/null) || die "bolt (c): docker compose config failed on dev; nothing started"
seen=$(jq -r '[.services.slouchcat.environment.SLOUCHCAT_SANDBOX // "-", .services.slouchcat.environment.SLOUCHCAT_INSTANCE_NAME // "-",
    .services.slouchcat.image // "-", (if .services.updater then "updater" else "none" end),
    ([.services.slouchcat.volumes[]? | select(.target == "/media")][0].read_only // false | tostring)]
  | map(tostring | if . == "" then "-" else gsub("\\s"; "_") end) | join(" ")' <<<"$config" 2>/dev/null) ||
  die "bolt (c): the output of docker compose config does not parse; nothing started"
config=''
read -r c_sandbox c_name c_image c_updater c_media_ro <<<"$seen"
[[ "$c_sandbox" == on ]] || die "bolt (c): docker compose config shows SLOUCHCAT_SANDBOX=$c_sandbox, not on; nothing started"
[[ "$c_name" == Dev ]] || die "docker compose config shows the name $c_name, not Dev; nothing started"
[[ "$c_image" == "$IMAGE:$tag" ]] || die "docker compose config shows the image $c_image, not $IMAGE:$tag; nothing started"
[[ "$c_updater" == none ]] || die "docker compose config shows an updater service on dev; nothing started"
[[ "$c_media_ro" == true ]] || die "docker compose config shows /media writable; nothing started"
ok "bolt (c): SLOUCHCAT_SANDBOX=on, name Dev, image $IMAGE:$tag, no updater, /media read-only"

# [7] Start and check.
step 7 "start dev"
STARTED=1
dev_compose up -d >/dev/null 2>&1 || die "docker compose up -d failed on dev"
start=$SECONDS
answer=''
until answer=$(dev_ssh "curl -fsS --max-time 10 $HEALTH_URL" 2>/dev/null); do
  ((SECONDS - start < HEALTH_TIMEOUT)) || die "dev did not answer healthz within ${HEALTH_TIMEOUT}s"
  sleep "$HEALTH_INTERVAL"
done
h_version=$(jq -r '.version // ""' <<<"$answer" 2>/dev/null) || die "the health answer of dev does not parse"
h_sandbox=$(jq -r '.sandbox // false' <<<"$answer")
h_name=$(jq -r '.instanceName // ""' <<<"$answer")
[[ "$h_version" == "$tag" ]] || die "dev reports version '$h_version', not $tag"
[[ "$h_sandbox" == true ]] || die "dev reports sandbox $h_sandbox, not true"
[[ "$h_name" == Dev ]] || die "dev reports the name '$h_name', not Dev"
DONE=1
ok "healthz: version $h_version, sandbox true, name Dev"

# [8] Occupancy.
step 8 "write the occupancy"
who=${SLOUCHCAT_DEV_WHO:-$(git -C "$repo" config user.name || echo unknown)}
jq -n --arg b "$branch" --arg c "$sha" --arg s "$(date -u +%Y-%m-%dT%H:%M:%SZ)" --arg w "$who" --arg t "$tag" \
  '{branch: $b, commit: $c, image: $t, since: $s, who: $w}' |
  dev_ssh "cat >$OCCUPANCY.tmp && mv -f $OCCUPANCY.tmp $OCCUPANCY" || die "could not write $OCCUPANCY (dev runs all the same)"
ok "$OCCUPANCY: $branch, $short, by $who"

# [9] Older branch images.
step 9 "remove older branch images"
removed=0
while IFS= read -r old; do
  [[ -n "$old" && "$old" != "$tag" ]] || continue
  [[ "$old" =~ ^[a-z][a-z0-9.-]*-[0-9a-f]{7,40}$ ]] || continue
  if dev_ssh "docker rmi $IMAGE:$old" >/dev/null 2>&1; then
    info "removed $IMAGE:$old"
    removed=$((removed + 1))
  else
    info "kept $IMAGE:$old (in use?)"
  fi
done < <(dev_ssh "docker images $IMAGE --format '{{.Tag}}'" || true)
ok "$removed older branch image(s) removed; $IMAGE:$tag runs"

echo ""
echo "dev runs $branch ($short) as $IMAGE:$tag, sandbox on"
