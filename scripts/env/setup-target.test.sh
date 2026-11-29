#!/usr/bin/env bash
# Self-test of scripts/env/setup-target.sh (task ci:workflows): a temporary tree stands for the
# host paths (SLOUCHCAT_ENV_TEST_ROOT). Nothing touches a real host.
# pass always succeeds, so `[ ... ] && pass || fail` is an if-then-else here.
# shellcheck disable=SC2015,SC2016 # single quotes keep ${ literal on purpose
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script=$here/setup-target.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
export SLOUCHCAT_ENV_TEST_ROOT=$work/root
for id in 190 191 192; do mkdir -p "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-$id-disk-0/opt/slouchcat/deploy"; done
file() { printf '%s/rpool/data/subvol-%s-disk-0/opt/slouchcat/deploy/compose.env.yaml' "$SLOUCHCAT_ENV_TEST_ROOT" "$1"; }

pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; [ -z "${2:-}" ] || sed 's/^/  /' "$2"; failures=$((failures + 1)); }
accepts() { # accepts <name> <arguments...>
  if bash "$script" "${@:2}" >"$work/out" 2>&1; then pass "$1"; else fail "$1" "$work/out"; fi
}
refuses() { # refuses <name> <arguments...>
  if bash "$script" "${@:2}" >"$work/out" 2>&1; then fail "$1 (accepted)" "$work/out"; else pass "$1"; fi
}

accepts "writes the file of test" test --public-url http://slouchcat-test:8096
want_test='services:
  slouchcat:
    environment:
      SLOUCHCAT_SANDBOX: "on"
      SLOUCHCAT_INSTANCE_NAME: "Test"
      SLOUCHCAT_PUBLIC_URL: "http://slouchcat-test:8096"
      SLOUCHCAT_WORKERS: "1"
      SLOUCHCAT_UPDATE_CHANNEL: "candidate"
  updater:
    environment:
      SLOUCHCAT_UPDATE_CHANNEL: "candidate"'
if [ "$(grep -v '^#' "$(file 191)")" = "$want_test" ]; then pass "test: fixed values, channel on server and updater"; else fail "test: content" "$(file 191)"; fi
grep -q '^# .*stay last in COMPOSE_FILE' "$(file 191)" && pass "the file says it must stay last" || fail "no comment about COMPOSE_FILE"
grep -q 'never copies it' "$(file 191)" && pass "the file says it is never copied" || fail "no comment about copying"
grep -q '\${' "$(file 191)" && fail "the file refers to a variable" || pass "no reference to .env"
[ "$(stat -c %a "$(file 191)")" = 644 ] && pass "mode 0644" || fail "mode $(stat -c %a "$(file 191)")"
grep -q 'SLOUCHCAT_SANDBOX: "on"' "$work/out" && pass "prints the file it wrote" || fail "does not print the file" "$work/out"

accepts "writes the file of dev" dev --public-url https://192.168.1.44
grep -q 'SLOUCHCAT_INSTANCE_NAME: "Dev"' "$(file 192)" && pass "dev: name Dev" || fail "dev: name" "$(file 192)"
grep -q 'UPDATE_CHANNEL\|updater:' "$(file 192)" && fail "dev has a channel or an updater entry" "$(file 192)" || pass "dev: no channel, no updater"
accepts "rewrites the file when the address changes" test --public-url http://192.168.1.45:8096
grep -q 'SLOUCHCAT_PUBLIC_URL: "http://192.168.1.45:8096"' "$(file 191)" && pass "the new address" || fail "the address was not replaced"

refuses "refuses production as target" prod --public-url http://x:8096
refuses "refuses a number as target" 190 --public-url http://x:8096
refuses "refuses a missing URL" test
refuses "refuses a path in the URL" test --public-url http://slouchcat-test:8096/admin
refuses "refuses a trailing slash" test --public-url http://slouchcat-test:8096/
refuses "refuses another scheme" test --public-url ftp://slouchcat-test
refuses "refuses a user in the URL" test --public-url http://me@slouchcat-test
refuses "refuses a port out of range" test --public-url http://slouchcat-test:99999
refuses "refuses a variable in the URL" test --public-url 'http://${HOST}:8096'
refuses "refuses a query" test --public-url 'http://slouchcat-test:8096?x=1'
refuses "refuses quotes" test --public-url 'http://slouchcat-test"'
rm -rf "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-192-disk-0/opt/slouchcat/deploy"
refuses "refuses a container without the deploy folder" dev --public-url http://slouchcat-dev:8096

# A symbolic link planted inside the target never leads the write out of it (H-2): neither the
# deploy folder nor a folder above it.
prod=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-190-disk-0
prod_sum() { (cd "$prod" && find . -printf '%p %s %l\n' | sort) | md5sum; }
before=$(prod_sum)
ln -s "$prod/opt/slouchcat/deploy" "$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-192-disk-0/opt/slouchcat/deploy"
refuses "refuses a deploy folder that is a symbolic link" dev --public-url http://slouchcat-dev:8096
grep -q 'symbolic link' "$work/out" && pass "names the link" || fail "does not name the link" "$work/out"
t191=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-191-disk-0
mv "$t191/opt" "$t191/opt-real"
ln -s "$prod/opt" "$t191/opt"
refuses "refuses /opt as a symbolic link into production" test --public-url http://slouchcat-test:8096
grep -q 'symbolic link' "$work/out" && pass "names the link in the path" || fail "does not name the link in the path" "$work/out"
[ "$(prod_sum)" = "$before" ] && pass "production unchanged" || fail "production changed: $(ls -A "$prod/opt/slouchcat/deploy")"
[ ! -e "$prod/opt/slouchcat/deploy/compose.env.yaml" ] && pass "no compose.env.yaml in production" || fail "compose.env.yaml written into production"

# The O_NOFOLLOW layer itself (N-3): a python3 in front of the real one plants the link after the
# shell's pre-check, right before the write (root inside a running container can do the same).
# Production's tree is compared with its contents; nothing may be written outside the target.
real_py=$(command -v python3)
mkdir -p "$work/racebin"
cat >"$work/racebin/python3" <<EOF
#!/usr/bin/env bash
{ read -r link; read -r to; } <"$work/plant"
rm -rf "\$link"; ln -s "\$to" "\$link"
exec "$real_py" "\$@"
EOF
chmod +x "$work/racebin/python3"
full_sum() { (cd "$prod" && find . -printf '%p %m %s %l\n' | sort && find . -type f -print0 | sort -z | xargs -0 -r md5sum) | md5sum; }
# race <case> <link> <its target>: setup-target.sh dev with the link planted at that moment.
race() {
  local t192=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-192-disk-0 before_full
  rm -rf "$t192"
  mkdir -p "$t192/opt/slouchcat/deploy"
  printf '%s\n%s\n' "$2" "$3" >"$work/plant"
  before_full=$(full_sum)
  PATH=$work/racebin:$PATH bash "$script" dev --public-url http://slouchcat-dev:8096 >"$work/out" 2>&1 && RRC=0 || RRC=$?
  [ "$(full_sum)" = "$before_full" ] && pass "$1: production unchanged, contents too" || fail "$1: production changed" "$work/out"
  [ ! -e "$prod/opt/slouchcat/deploy/compose.env.yaml" ] && pass "$1: no compose.env.yaml in production" || fail "$1: compose.env.yaml written into production"
}
echo "SLOUCHCAT_TMDB_API_KEY=prod-secret" >"$prod/opt/slouchcat/deploy/.env"
d192=$SLOUCHCAT_ENV_TEST_ROOT/rpool/data/subvol-192-disk-0
race "race /opt" "$d192/opt" "$prod/opt"
[ "$RRC" != 0 ] && grep -q 'refusing to write: a part of /opt/slouchcat/deploy .* is a symbolic link' "$work/out" && pass "race /opt: refused by the write itself" || fail "race /opt: exit $RRC" "$work/out"
race "race deploy" "$d192/opt/slouchcat/deploy" "$prod/opt/slouchcat/deploy"
[ "$RRC" != 0 ] && grep -q 'refusing to write: a part of /opt/slouchcat/deploy' "$work/out" && pass "race deploy: refused by the write itself" || fail "race deploy: exit $RRC" "$work/out"
race "race compose.env.yaml" "$d192/opt/slouchcat/deploy/compose.env.yaml" "$prod/opt/slouchcat/deploy/.env"
[ "$RRC" = 0 ] && [ -f "$d192/opt/slouchcat/deploy/compose.env.yaml" ] && [ ! -L "$d192/opt/slouchcat/deploy/compose.env.yaml" ] &&
  pass "race compose.env.yaml: the link is replaced by the file, inside the target" || fail "race compose.env.yaml: exit $RRC" "$work/out"
grep -qx 'SLOUCHCAT_TMDB_API_KEY=prod-secret' "$prod/opt/slouchcat/deploy/.env" && pass "race compose.env.yaml: production's .env as it was" || fail "race compose.env.yaml: production's .env changed"

mkdir -p "$work/nopy"
for t in realpath stat; do ln -s "$(command -v "$t")" "$work/nopy/$t"; done
if PATH=$work/nopy "$BASH" "$script" dev --public-url http://slouchcat-dev:8096 >"$work/out" 2>&1; then
  fail "runs without python3" "$work/out"
else
  grep -q 'this host has no python3: apt install python3' "$work/out" && pass "names a missing python3 and the remedy" || fail "python3 missing: message" "$work/out"
fi

accepts "--help" --help
grep -q '^  --public-url ' "$work/out" && pass "--help prints the options" || fail "--help without the options" "$work/out"

if [ "$failures" -gt 0 ]; then
  echo "setup-target.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "setup-target.test.sh: all cases passed"
