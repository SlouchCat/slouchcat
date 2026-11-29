#!/usr/bin/env bash
# Reads changed paths (one per line, relative to the repository root) on stdin and prints `true`
# when every one of them is documentation no check of the workflow reads, else `false`. The job
# "changes" of ci.yml feeds it the files of a pull request; `true` lets the heavy jobs skip
# (ADR 0013, addendum of 3 November 2026).
#
# Documentation here means docs/, Markdown files and release notes (release-notes*.txt) at the top
# level -- with these exceptions, because a check does or may read those:
#
#  - web/ and packages/: `prettier --check web packages` (root package.json, format:check) checks
#    their Markdown files too, so a README there can turn the web job red.
#  - deploy/: the image copies deploy/licenses/FFMPEG-NOTICE.md (deploy/Dockerfile).
#  - docs/store/grafiken/: web/src/ui/logoMark.test.ts holds the store graphics to the logo.
#  - docs/INSTALLATION.md: a server test holds it free of live TV middleware variables
#    (server/internal/api/live_cross_test.go).
#  - the code and data of the other modules (server/, relay/, android/, testdata/, scripts/,
#    api/): a test or a tool there may list or read every file of a folder, so a README inside
#    counts as a change of the module.
#
# No input at all (an empty diff) prints `false`: what cannot be judged runs everything.
set -euo pipefail

seen=0
docs_only=true
while IFS= read -r path; do
  [ -n "$path" ] || continue
  seen=1
  case "$path" in
    web/* | packages/* | deploy/* | docs/store/grafiken/* | docs/INSTALLATION.md | server/* | relay/* | android/* | \
      testdata/* | scripts/* | api/*) docs_only=false ;;
    docs/* | *.md | release-notes*.txt) ;;
    *) docs_only=false ;;
  esac
done

[ "$seen" = 1 ] || docs_only=false
echo "$docs_only"
