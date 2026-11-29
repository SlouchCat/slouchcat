#!/usr/bin/env bash
# Checks that the named exceptions of live TV stand where concept 28 wants them (AK-L-272, SM-43;
# docs/planning/28-live-tv/17-test-und-abnahme.md): every exception A-1 to A-12 with its limit in
# the table of 02-grundsatzentscheide.md section 4 and of ADR 0046, A-13 there marked as dropped
# (E-28-04 (b)), both tables with the same numbers and no other, every A-n of 12-sicherheit.md
# section 1.1 in ADR 0046, A-1 to A-12 in the live TV addendum of the spec, and in CLAUDE.md the
# rules that carry them (rule 2: store/liveq, rule 3: A-11, rule 11: ADR 0046 with A-1 to A-12).
# A few limits are checked by their key words: A-3 holds for EPG sources too (E-28-25 (a)), A-10
# (path W) needs the hard sandbox, M-10 and never network mode host, A-11 stays in
# internal/transcode, A-12 does not reach playback.
#
# It reads text only and knows nothing of the code; that no live rule deviates without an entry
# is what the reviewers check against ADR 0046.
#
# Usage: scripts/live-exceptions-check.sh [REPOSITORY_ROOT]   (default: the repository of this script)
set -euo pipefail

root=${1:-"$(cd "$(dirname "$0")/../.." && pwd)"}
principles=$root/docs/planning/28-live-tv/02-grundsatzentscheide.md
security=$root/docs/planning/28-live-tv/12-sicherheit.md
adr=$root/docs/adr/0046-live-tv-als-eigener-bereich.md
spec=$root/docs/spec/01-anforderungen-v1.md
rules=$root/CLAUDE.md

failures=0
fail() {
  echo "live-exceptions-check: $*" >&2
  failures=$((failures + 1))
}

for f in "$principles" "$security" "$adr" "$spec" "$rules"; do
  [ -f "$f" ] || { echo "live-exceptions-check: missing $f" >&2; exit 2; }
done

# The table rows of the exceptions, "| A-n | ... |" (indented in a list, too), without the
# indentation and with an escaped pipe kept inside its cell.
rows() { grep -E '^[[:space:]]*\| A-[0-9]+ \|' "$1" | sed -e 's/^[[:space:]]*//' -e 's/\\|/¦/g' || true; }
# Cell n (1 = number) of the row of exception $2 in file $1.
cell() { rows "$1" | awk -F'|' -v id="$2" -v n="$3" '{ gsub(/ /, "", $2) } $2 == id { print $(n + 1) }'; }
# The numbers of the rows, sorted.
ids() { rows "$1" | awk -F'|' '{ gsub(/ /, "", $2); print $2 }' | sort -V; }
# Whether text $2 names exception $1 as a word (A-1 is not A-10).
names() { grep -Eq "(^|[^A-Za-z0-9-])$1([^0-9]|$)" <<<"$2"; }
# The lines of file $1 from the line matching $2 up to, not including, the next line matching $3.
block() { awk -v from="$2" -v to="$3" '$0 ~ from { on = 1; print; next } on && $0 ~ to { exit } on' "$1"; }

want=$(for n in $(seq 1 13); do echo "A-$n"; done)

check_table() {
  local file=$1 name=$2 text_cell=$3 limit_cell=$4 n id text limit
  [ "$(ids "$file")" = "$want" ] ||
    fail "$name: the exception rows are $(ids "$file" | paste -sd ' ' -), want A-1 to A-13"
  for n in $(seq 1 12); do
    id=A-$n
    text=$(cell "$file" "$id" "$text_cell")
    limit=$(cell "$file" "$id" "$limit_cell")
    [ -n "${text//[[:space:]]/}" ] || fail "$name: $id has no exception"
    [ -n "${limit//[[:space:]]/}" ] || fail "$name: $id has no limit"
  done
  grep -qi 'entfällt' <<<"$(cell "$file" A-13 "$text_cell") $(cell "$file" A-13 "$limit_cell")" ||
    fail "$name: A-13 is not marked as dropped (entfällt, E-28-04 (b))"
  local a3 a10 a11 a12
  a3=$(rows "$file" | grep -E '^\| A-3 \|')
  a10=$(rows "$file" | grep -E '^\| A-10 \|')
  a11=$(rows "$file" | grep -E '^\| A-11 \|')
  a12=$(rows "$file" | grep -E '^\| A-12 \|')
  grep -q 'EPG' <<<"$a3" || fail "$name: A-3 does not name EPG sources (E-28-25 (a))"
  grep -q 'Sperre' <<<"$a10" || fail "$name: A-10 does not name the sandbox"
  grep -q 'M-10' <<<"$a10" || fail "$name: A-10 does not name M-10"
  grep -q '«host»' <<<"$a10" || fail "$name: A-10 does not exclude network mode «host»"
  grep -q 'internal/transcode' <<<"$a11" || fail "$name: A-11 is not limited to internal/transcode"
  grep -qi 'abspielen' <<<"$a12" || fail "$name: A-12 does not say what happens to playback"
}

# 02 section 4: | Nr. | rule | exception | limit | source |; ADR 0046 point 5: | Nr. | exception | limit |.
check_table "$principles" "02-grundsatzentscheide.md section 4" 3 4
check_table "$adr" "ADR 0046" 2 3

grep -Eq '^- Status: \*\*angenommen' "$adr" || fail "ADR 0046: the status is not «angenommen»"

# Every exception that 12 section 1.1 names stands in ADR 0046.
known=$(ids "$adr")
section=$(block "$security" '^### 1\.1 ' '^### ')
[ -n "$section" ] || fail "12-sicherheit.md: section 1.1 not found"
while read -r id; do
  [ -z "$id" ] || grep -qx "$id" <<<"$known" || fail "12-sicherheit.md 1.1 names $id, which ADR 0046 does not list"
done < <(grep -Eo '(^|[^A-Za-z0-9-])A-[0-9]+' <<<"$section" | grep -Eo 'A-[0-9]+' | sort -uV)

# The live TV addendum of the spec names A-1 to A-12 and drops A-13.
addendum=$(block "$spec" '^## Nachtrag vom 28\. November 2026 – Live-TV' '^## ')
[ -n "$addendum" ] || fail "spec: the live TV addendum of 28 November 2026 not found"
for n in $(seq 1 12); do
  names "A-$n" "$addendum" || fail "spec: the live TV addendum does not name A-$n"
done
grep -Eq 'A-13[^0-9].*nicht gewählt' <<<"$addendum" || fail "spec: A-13 is not marked as not chosen"

# CLAUDE.md: the rules that carry an exception.
rule2=$(block "$rules" '^2\. \*\*' '^3\. \*\*')
rule3=$(block "$rules" '^3\. \*\*' '^4\. \*\*')
rule11=$(block "$rules" '^11\. \*\*' '^12\. \*\*')
grep -q 'store/liveq' <<<"$rule2" || fail "CLAUDE.md rule 2 does not name store/liveq"
names A-11 "$rule3" || fail "CLAUDE.md rule 3 does not name A-11"
grep -q 'internal/transcode' <<<"$rule3" || fail "CLAUDE.md rule 3 does not limit A-11 to internal/transcode"
grep -q 'ADR 0046' <<<"$rule11" || fail "CLAUDE.md rule 11 does not name ADR 0046"
grep -q 'A-1 bis A-12' <<<"$rule11" || fail "CLAUDE.md rule 11 does not name the exceptions A-1 bis A-12"

if [ "$failures" -gt 0 ]; then
  echo "live-exceptions-check: $failures finding(s); the exceptions of live TV belong in 02, ADR 0046, the spec and CLAUDE.md (AK-L-272)" >&2
  exit 1
fi
echo "live-exceptions-check: A-1 to A-12 with their limits in 02, ADR 0046, spec and CLAUDE.md; A-13 dropped"
