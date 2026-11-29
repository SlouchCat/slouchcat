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

if [ "$failures" -gt 0 ]; then
  echo "setup-target.test.sh: $failures check(s) failed" >&2
  exit 1
fi
echo "setup-target.test.sh: all cases passed"
