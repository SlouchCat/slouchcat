#!/usr/bin/env bash
# Helpers shared by release-pointer.sh and promote.sh (concept 29, ADR 0056). Sourced, not run.
# Self-test: release-lib.test.sh.

# semver_valid <X.Y.Z>: a plain release version, numeric parts without a leading zero (so no two
# spellings of one version) and at most nine digits each (so bash arithmetic cannot overflow).
# The same form the server offers as an update (updater.ValidRelease takes X.Y.Z only).
semver_valid() {
  [[ "${1-}" =~ ^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$ ]]
}

# semver_gt <a> <b>: true when a is higher than b, part by part as numbers (not `sort -V`). Both
# must be valid; an invalid one is an error (status 2), never an answer.
semver_gt() {
  semver_valid "${1-}" && semver_valid "${2-}" || return 2
  local IFS=. i
  local -a a b
  read -r -a a <<<"$1"
  read -r -a b <<<"$2"
  for i in 0 1 2; do
    if ((a[i] > b[i])); then return 0; fi
    if ((a[i] < b[i])); then return 1; fi
  done
  return 1
}

# api_get <endpoint> <body file>: GET through `gh api`, the body into the file. Status 0 for 200,
# 4 for 404 (read from the response's status line, not from an error text), 1 for anything else.
# api_error holds the last line gh wrote to stderr, cleaned (empty when there was none), so a
# caller can name the cause of a failure that is no HTTP error (authentication, network, limit).
api_error=
api_get() {
  local raw err status
  raw=$(mktemp)
  err=$(mktemp)
  # shellcheck disable=SC2064 # the names are fixed now, on purpose
  trap "rm -f -- $(printf '%q %q' "$raw" "$err"); exit 130" INT TERM HUP
  gh api --include "$1" >"$raw" 2>"$err" || true
  api_error=$(clean "$(grep -v '^[[:space:]]*$' "$err" | tail -n 1)")
  status=$(head -n 1 "$raw" | awk '{ print $2 }')
  # The headers end at the first empty line.
  sed '1,/^\r*$/d' "$raw" >"$2"
  rm -f -- "$raw" "$err"
  trap - INT TERM HUP
  case "$status" in
    200) return 0 ;;
    404) return 4 ;;
    *) return 1 ;;
  esac
}

# api_cause: " (<api_error>)" after a failed api_get, nothing when gh named no cause.
api_cause() { [ -z "$api_error" ] || printf ' (%s)' "$api_error"; }

# clean <text>: one line without control characters; printable text, UTF-8 included, stays.
# Titles and versions come from releases; printed into a job log, a line starting with `::` would
# be a workflow command, and `##[` works anywhere.
clean() { printf '%s' "${1-}" | LC_ALL=C tr -d '\000-\037\177' | sed 's/##\[/# #[/g'; }

# digest_ref_valid <ref> <image name>: the form release.yml writes and the updater accepts
# (server/cmd/updater, digestRef), for exactly this image: <image>@sha256:<64 lower-case hex>.
digest_ref_valid() {
  [[ "${1-}" =~ ^(.+)@sha256:[0-9a-f]{64}$ ]] && [ "${BASH_REMATCH[1]}" = "${2-}" ]
}

# The mark a displaced candidate's title gets (decision F-6); promote.sh refuses a release with it.
# Used by the scripts that source this file.
# shellcheck disable=SC2034
UNRELEASED_MARK='nicht freigegeben'
