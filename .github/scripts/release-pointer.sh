#!/usr/bin/env bash
# The pointer step of release.yml (concept 29 section 6.2 and 6.3, ADR 0056): a tag is a candidate,
# never "latest", and the release `candidate` carries the manifest of the one candidate test
# instances are offered. Two commands, both called by release.yml with everything in env:
#
#   release-pointer.sh exists   before anything is built: does the release of TAG exist already?
#                               Writes existed=true|false to GITHUB_OUTPUT. A run that finds it (a
#                               re-run of an old run) builds nothing, publishes nothing and never
#                               touches the pointer, or it could point back at a displaced candidate.
#   release-pointer.sh update   after this run created the release of TAG: move the pointer when
#                               TAG is a plain vX.Y.Z above the version of the release GitHub lists
#                               as "latest" (releases/latest; none at all counts as below), and mark
#                               the candidate it displaces "nicht freigegeben, ersetzt durch X.Y.Z"
#                               (decision F-6) unless that one is "latest" or no pre-release.
#
# Env: TAG (vX.Y.Z or with a suffix), REPO (owner/repo); for update also VERSION (TAG without v),
# MANIFEST (path of this run's manifest.json) and DEFAULT_BRANCH (target of the pointer release
# when it has to be created). `gh` with GH_TOKEN (contents: write). GITHUB_OUTPUT and
# GITHUB_STEP_SUMMARY when set. Self-test: release-pointer.test.sh.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=release-lib.sh
. "$here/release-lib.sh"

POINTER=candidate
POINTER_TITLE='Zeiger auf den Kandidaten, kein Release'
summary_file=${GITHUB_STEP_SUMMARY:-/dev/null}
output_file=${GITHUB_OUTPUT:-/dev/null}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
  echo "::error::$*" >&2
  exit 1
}
summary() { printf '%s\n' "$*" >>"$summary_file"; }

: "${TAG:?TAG is not set}" "${REPO:?REPO is not set}"
[[ "$REPO" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || fail "REPO '$(clean "$REPO")' is not owner/repo"
# A tag release.yml accepts (on: push: tags: v*.*.*); it goes into API paths below.
[[ "$TAG" =~ ^v[0-9A-Za-z.+-]+$ ]] || fail "tag '$(clean "$TAG")' is not a release tag"

case "${1-}" in
  exists)
    status=0
    api_get "repos/$REPO/releases/tags/$TAG" "$work/release.json" || status=$?
    case $status in
      0)
        echo "existed=true" >>"$output_file"
        echo "::notice::The release $TAG exists already; this run builds and publishes nothing and leaves the pointer alone"
        summary "Das Release $TAG bestand schon (ein wiederholter Lauf): Dieser Lauf hat nichts gebaut, nichts veröffentlicht und den Zeiger \`$POINTER\` nicht angefasst. Fehlte nach dem ersten Lauf der Zeiger, setzt ihn \`gh release upload $POINTER manifest.json --clobber\` mit dem \`manifest.json\` dieses Releases (docs/dev/HANDOVER.md)."
        ;;
      4)
        echo "existed=false" >>"$output_file"
        echo "The release $TAG does not exist yet"
        ;;
      *) fail "could not read the release $TAG from the API; nothing was built" ;;
    esac
    exit 0
    ;;
  update) ;;
  *) fail "usage: release-pointer.sh exists|update" ;;
esac

: "${VERSION:?VERSION is not set}" "${MANIFEST:?MANIFEST is not set}" "${DEFAULT_BRANCH:?DEFAULT_BRANCH is not set}"
[ "$VERSION" = "${TAG#v}" ] || fail "VERSION $(clean "$VERSION") is not the version of $TAG"

if [[ ! "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || ! semver_valid "$VERSION"; then
  echo "$TAG has a suffix: a pre-release nobody is offered; the pointer stays as it is"
  summary "Vorabversion $TAG veröffentlicht (Tag mit Zusatz, wird niemandem angeboten). Zeiger \`$POINTER\` und «latest» unverändert."
  exit 0
fi

[ "$(basename "$MANIFEST")" = manifest.json ] || fail "MANIFEST must be a file named manifest.json"
[ "$(jq -r .version "$MANIFEST")" = "$VERSION" ] || fail "$MANIFEST does not carry version $VERSION"

# The version of "latest" (GitHub's own choice, not the highest tag).
latest=
status=0
api_get "repos/$REPO/releases/latest" "$work/latest.json" || status=$?
case $status in
  0)
    latest_tag=$(jq -r .tag_name "$work/latest.json")
    if [[ ! "$latest_tag" =~ ^v ]] || ! semver_valid "${latest_tag#v}"; then
      fail "GitHub lists '$(clean "$latest_tag")' as latest, not a server release vX.Y.Z; set the released server release again (gh release edit vX.Y.Z --latest) and set the pointer by hand. The release $TAG is published as a pre-release"
    fi
    latest=${latest_tag#v}
    ;;
  4) echo "There is no latest release; $VERSION counts as higher" ;;
  *) fail "could not read the latest release from the API; the release $TAG is published as a pre-release, the pointer was not touched" ;;
esac

if [ -n "$latest" ] && ! semver_gt "$VERSION" "$latest"; then
  echo "$VERSION is not above latest $latest: no candidate, the pointer stays as it is"
  summary "Release $VERSION als Vorabversion veröffentlicht, aber nicht höher als «latest» $latest: kein Kandidat, der Zeiger \`$POINTER\` bleibt unverändert, «latest» bleibt $latest."
  exit 0
fi

# The pointer release: read what it names now, then replace its manifest.
previous=
status=0
api_get "repos/$REPO/releases/tags/$POINTER" "$work/pointer.json" || status=$?
case $status in
  0)
    # A pointer that is not a pre-release could become "latest"; that must never happen.
    [ "$(jq -r .prerelease "$work/pointer.json")" = true ] ||
      fail "the release '$POINTER' is not a pre-release; fix it by hand (gh release edit $POINTER --prerelease) before a candidate is published to it"
    if jq -e '[.assets[]?.name] | index("manifest.json")' "$work/pointer.json" >/dev/null; then
      gh release download "$POINTER" --repo "$REPO" --pattern manifest.json --dir "$work/previous" ||
        fail "could not read the manifest of the pointer"
      previous=$(jq -r '.version // empty' "$work/previous/manifest.json")
      if ! semver_valid "$previous"; then
        echo "::warning::The pointer named '$(clean "$previous")', not a version; no release is marked"
        previous=
      fi
    fi
    gh release upload "$POINTER" "$MANIFEST" --repo "$REPO" --clobber
    ;;
  4)
    echo "The pointer release does not exist yet; creating it"
    gh release create "$POINTER" "$MANIFEST" --repo "$REPO" \
      --title "$POINTER_TITLE" \
      --notes "Kein Release. Dieses Release trägt nur \`manifest.json\`, das Manifest des Kandidaten, den Testinstanzen angeboten bekommen (SLOUCHCAT_UPDATE_CHANNEL=candidate). Der Release-Lauf ersetzt die Datei bei jedem Kandidaten; freigegeben wird nur, was es nennt (promote.yml). Konzept 29, ADR 0056." \
      --prerelease --latest=false --target "$DEFAULT_BRANCH"
    ;;
  *) fail "could not read the pointer release from the API; the release $TAG is published as a pre-release, the pointer was not touched" ;;
esac
echo "The pointer names $VERSION now"

replaced=
if [ -n "$previous" ] && [ "$previous" != "$VERSION" ] && [ "$previous" != "$latest" ]; then
  status=0
  api_get "repos/$REPO/releases/tags/v$previous" "$work/previous.json" || status=$?
  if [ "$status" = 0 ]; then
    title=$(jq -r '.name // ""' "$work/previous.json")
    if [ "$(jq -r .prerelease "$work/previous.json")" != true ]; then
      echo "::warning::v$previous is no pre-release; its title stays"
    elif [[ "$title" == *"$UNRELEASED_MARK"* ]]; then
      echo "v$previous is marked already"
    else
      gh release edit "v$previous" --repo "$REPO" --title "$title – $UNRELEASED_MARK, ersetzt durch $VERSION"
      replaced=$previous
      echo "Marked v$previous as displaced by $VERSION"
    fi
  elif [ "$status" = 4 ]; then
    echo "::warning::The pointer named $previous, but there is no release v$previous; nothing is marked"
  else
    fail "could not read the release v$previous; the pointer names $VERSION, but v$previous is not marked"
  fi
fi

line="Kandidat $VERSION veröffentlicht, «latest» bleibt ${latest:-(noch keines)}."
[ -z "$replaced" ] || line="$line Der Kandidat $replaced ist verdrängt und als «$UNRELEASED_MARK» markiert."
summary "$line"
