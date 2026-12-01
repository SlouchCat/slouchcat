#!/bin/sh
# Fails when a server binary carries test code (concept 28, security SM-26, AK-L-255):
#
#   - a build tag that ends in "test" (livetest, radiotest and every later test tag), read from
#     the build settings that `go version -m` prints, and
#   - a test helper package linked in (internal/live/livetest, internal/radio/radiotest and the
#     other packages the depguard rule "test-helpers" keeps out of shipped code), found by its
#     import path in the function table, which -s -w does not strip.
#
# Usage: scripts/release-binary-check.sh <binary>. Runs after every release build: in the image
# (deploy/Dockerfile, so every image that CI and the release workflow build is checked) and in
# `task server:build`. The e2e binary bin/slouchcat-e2e carries radiotest on purpose and is never
# checked here. scripts/release-binary-check_selftest.sh checks this script.
set -eu

bin=${1:?usage: release-binary-check.sh <binary>}
[ -f "$bin" ] || { echo "release-binary-check: $bin: no such file" >&2; exit 2; }

settings=$(go version -m "$bin") || { echo "release-binary-check: $bin: no Go build information" >&2; exit 2; }
tags=$(printf '%s\n' "$settings" | awk '$1 == "build" && index($2, "-tags=") == 1 { print substr($2, 7) }')
bad=$(printf '%s\n' "$tags" | tr ',' '\n' | grep -E 'test$' || true)
if [ -n "$bad" ]; then
  echo "release-binary-check: $bin was built with the test tag(s): $(printf '%s' "$bad" | tr '\n' ' ')" >&2
  exit 1
fi

found=""
for pkg in internal/live/livetest internal/live/mpegts/mpegtstest internal/radio/radiotest internal/store/storetest \
  internal/visibility/vistest internal/seerr/seerrtest internal/arr/arrtest internal/live/dvr/dvrtest; do
  if grep -aqF "/server/$pkg." "$bin"; then
    found="$found $pkg"
  fi
done
if [ -n "$found" ]; then
  echo "release-binary-check: $bin links the test package(s):$found" >&2
  exit 1
fi
echo "release-binary-check: $bin carries no test tag and no test package"
