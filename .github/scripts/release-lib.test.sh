#!/usr/bin/env bash
# Self-test of release-lib.sh (task ci:workflows): version form, comparison, digest references.
# No network.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=release-lib.sh
. "$here/release-lib.sh"
failures=0
check() { # check <case> <want status> <command...>
  local name=$1 want=$2 got=0
  shift 2
  "$@" || got=$?
  if [ "$got" = "$want" ]; then
    echo "ok   $name"
  else
    echo "FAIL $name: status $got, want $want"
    failures=$((failures + 1))
  fi
}
hex=$(printf 'a%.0s' {1..64})

check "takes a plain version" 0 semver_valid 1.45.0
check "takes zeros" 0 semver_valid 0.0.0
check "takes nine digits" 0 semver_valid 123456789.0.1
check "refuses ten digits" 1 semver_valid 1234567890.0.1
check "refuses a leading zero" 1 semver_valid 1.045.0
check "refuses a leading v" 1 semver_valid v1.45.0
check "refuses a suffix" 1 semver_valid 1.45.0-rc1
check "refuses two parts" 1 semver_valid 1.45
check "refuses four parts" 1 semver_valid 1.45.0.1
check "refuses an empty value" 1 semver_valid ""
check "refuses a trailing newline" 1 semver_valid $'1.45.0\n'
check "refuses a leading space" 1 semver_valid " 1.45.0"

check "patch higher" 0 semver_gt 1.45.1 1.45.0
check "minor higher with fewer digits" 0 semver_gt 1.10.0 1.9.9
check "major higher" 0 semver_gt 2.0.0 1.99.99
check "equal is not higher" 1 semver_gt 1.45.0 1.45.0
check "lower is not higher" 1 semver_gt 1.44.9 1.45.0
check "compares numbers, not text" 1 semver_gt 1.9.0 1.10.0
check "an invalid left side is an error" 2 semver_gt 1.045.0 1.0.0
check "an invalid right side is an error" 2 semver_gt 1.0.0 x

check "a digest reference of the image" 0 digest_ref_valid "ghcr.io/o/r@sha256:$hex" ghcr.io/o/r
check "a digest reference of another image" 1 digest_ref_valid "ghcr.io/o/r-updater@sha256:$hex" ghcr.io/o/r
check "a tag instead of a digest" 1 digest_ref_valid "ghcr.io/o/r:1.45.0" ghcr.io/o/r
check "a short digest" 1 digest_ref_valid "ghcr.io/o/r@sha256:abc" ghcr.io/o/r
check "an upper-case digest" 1 digest_ref_valid "ghcr.io/o/r@sha256:${hex^^}" ghcr.io/o/r

if [ "$(clean $'::error::x\n##[warning]y')" = '::error::x# #[warning]y' ]; then
  echo "ok   clean joins lines and breaks up ##["
else
  echo "FAIL clean: $(clean $'::error::x\n##[warning]y')"
  failures=$((failures + 1))
fi

if [ "$failures" -gt 0 ]; then
  echo "release-lib.test.sh: $failures case(s) failed" >&2
  exit 1
fi
echo "release-lib.test.sh: all cases passed"
