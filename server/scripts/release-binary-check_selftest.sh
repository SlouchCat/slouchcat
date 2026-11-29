#!/bin/sh
# Checks scripts/release-binary-check.sh against small throwaway binaries
# (`task server:build:check:selftest`): a clean build passes, a build with a test tag fails, and a
# build that links a package at the import path of internal/live/livetest fails. The module is
# built in a temporary directory without dependencies, so the test needs no network.
set -eu

script=$(cd "$(dirname "$0")" && pwd)/release-binary-check.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off GOFLAGS= GOPROXY=off GOTOOLCHAIN=local CGO_ENABLED=0

mod=example.com/slouchcat/server
mkdir -p "$work/internal/live/livetest" "$work/cmd/plain" "$work/cmd/withsim"
printf 'module %s\n\ngo 1.21\n' "$mod" >"$work/go.mod"
printf 'package livetest\n\n//go:noinline\nfunc Serve() int { return 42 }\n' >"$work/internal/live/livetest/livetest.go"
printf 'package main\n\nfunc main() {}\n' >"$work/cmd/plain/main.go"
printf 'package main\n\nimport "%s/internal/live/livetest"\n\nfunc main() { println(livetest.Serve()) }\n' "$mod" >"$work/cmd/withsim/main.go"

build() { # build <out> <pkg> [go build flags]
  out=$1 pkg=$2
  shift 2
  (cd "$work" && go build -trimpath -ldflags "-s -w" "$@" -o "$out" "$pkg")
}

fail=0
expect() { # expect <0|1> <binary> <case>
  if sh "$script" "$2" >/dev/null 2>&1; then got=0; else got=1; fi
  if [ "$got" = "$1" ]; then
    echo "ok   $3"
  else
    echo "FAIL $3: exit $got, want $1"
    fail=1
  fi
}

build "$work/plain" ./cmd/plain
build "$work/livetag" ./cmd/plain -tags livetest
build "$work/radiotag" ./cmd/plain -tags netgo,radiotest
build "$work/othertag" ./cmd/plain -tags netgo
build "$work/withsim" ./cmd/withsim

expect 0 "$work/plain" "clean build passes"
expect 1 "$work/livetag" "tag livetest fails"
expect 1 "$work/radiotag" "tag radiotest among others fails"
expect 0 "$work/othertag" "a tag that is no test tag passes"
expect 1 "$work/withsim" "linked package internal/live/livetest fails"
exit $fail
