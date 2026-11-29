#!/usr/bin/env bash
# The pointer step of release.yml (concept 29 section 6.2 and 6.3, ADR 0056): a tag is a candidate,
# never "latest", and the release `candidate` carries the manifest of the one candidate test
# instances are offered. Three commands, all called by release.yml with everything in env:
#
#   release-pointer.sh exists     before anything is built: does the release of TAG exist already?
#                                 Writes existed=true|false to GITHUB_OUTPUT. A run that finds it (a
#                                 re-run) builds and publishes nothing.
#   release-pointer.sh existing   in such a re-run instead of building: downloads that release's own
#                                 manifest.json and runs the pointer step with it, so a run that
#                                 failed after creating the release is repaired by running it again.
#                                 A release marked "nicht freigegeben" never becomes the pointer again.
#   release-pointer.sh update     after this run created the release of TAG: the pointer step.
#
# The pointer step. Only a plain vX.Y.Z above the version of the release GitHub lists as "latest"
# (releases/latest; none at all counts as below) can move the pointer, and only when one of these
# holds for the version N the pointer names now:
#   - the pointer names no valid version (no pointer release, no manifest.json, no X.Y.Z in it);
#   - VERSION is above N;
#   - VERSION equals N (the same manifest is uploaded again, nothing is marked);
#   - VERSION is on the line of "latest" (same major.minor) and N on a higher line: the urgent fix
#     of section 5.3 displaces the candidate of main.
# Otherwise the pointer stays where it is, so a re-run of a lower tag, or two tags whose runs finish
# in the wrong order, never moves it back. A pointer that moved to another version marks the
# candidate it displaces "nicht freigegeben, ersetzt durch X.Y.Z" (decision F-6) unless that one is
# "latest" or no pre-release; the mark is best effort (a warning when it fails), the pointer is what
# counts, and promote.sh refuses every version the pointer does not name anyway.
#
# Env: TAG (vX.Y.Z or with a suffix), REPO (owner/repo); for existing and update also VERSION (TAG
# without v) and DEFAULT_BRANCH (target of the pointer release when it has to be created); for
# update MANIFEST (path of this run's manifest.json). `gh` with GH_TOKEN (contents: write).
# GITHUB_OUTPUT and GITHUB_STEP_SUMMARY when set. Self-test: release-pointer.test.sh.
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

# The manual way when no run can set the pointer, with what it does not check.
manual="Von Hand, nur als letzter Ausweg und nur wenn $TAG höher ist als «latest» und das Release \`$POINTER\` besteht: \`gh release download $TAG --repo $REPO --pattern manifest.json --dir /tmp/zeiger-$TAG && gh release upload $POINTER /tmp/zeiger-$TAG/manifest.json --repo $REPO --clobber\`. Der Handgriff prüft nicht, ob der Zeiger schon eine höhere Version nennt, und markiert den verdrängten Kandidaten nicht (promote.yml lehnt ihn trotzdem ab, weil der Zeiger ihn nicht mehr nennt; docs/dev/HANDOVER.md)."

case "${1-}" in
  exists)
    status=0
    api_get "repos/$REPO/releases/tags/$TAG" "$work/release.json" || status=$?
    case $status in
      0)
        echo "existed=true" >>"$output_file"
        echo "::notice::The release $TAG exists already; this run builds and publishes nothing, the next step checks the pointer with the release's own manifest.json"
        summary "Das Release $TAG bestand schon (ein wiederholter Lauf): Dieser Lauf hat nichts gebaut und nichts veröffentlicht. Der nächste Schritt prüft den Zeiger \`$POINTER\` mit dem \`manifest.json\` dieses Releases nach denselben Regeln wie beim ersten Lauf. $manual"
        ;;
      4)
        echo "existed=false" >>"$output_file"
        echo "The release $TAG does not exist yet"
        ;;
      *) fail "could not read the release $TAG from the API$(api_cause); nothing was built" ;;
    esac
    exit 0
    ;;
  existing | update) mode=$1 ;;
  *) fail "usage: release-pointer.sh exists|existing|update" ;;
esac

: "${VERSION:?VERSION is not set}" "${DEFAULT_BRANCH:?DEFAULT_BRANCH is not set}"
[ "$VERSION" = "${TAG#v}" ] || fail "VERSION $(clean "$VERSION") is not the version of $TAG"
if [ "$mode" = update ]; then
  done_what="veröffentlicht"
else
  done_what="bestand schon (wiederholter Lauf, nichts gebaut)"
fi

if [[ ! "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || ! semver_valid "$VERSION"; then
  echo "$TAG has a suffix: a pre-release nobody is offered; the pointer stays as it is"
  summary "Vorabversion $TAG $done_what (Tag mit Zusatz, wird niemandem angeboten). Zeiger \`$POINTER\` und «latest» unverändert."
  exit 0
fi

if [ "$mode" = existing ]; then
  # The release this re-run found: its own manifest, and never one marked as displaced.
  status=0
  api_get "repos/$REPO/releases/tags/$TAG" "$work/release.json" || status=$?
  [ "$status" = 0 ] || fail "could not read the release $TAG from the API$(api_cause); the pointer was not touched. $manual"
  title=$(jq -r '.name // ""' "$work/release.json") || fail "the release $TAG from the API is no JSON; the pointer was not touched"
  if [[ "$title" == *"$UNRELEASED_MARK"* ]]; then
    echo "$TAG is marked as displaced: the pointer stays as it is"
    summary "Das Release $TAG bestand schon und ist als «$UNRELEASED_MARK» markiert: Der Zeiger \`$POINTER\` bleibt, wie er ist."
    exit 0
  fi
  mkdir -p "$work/existing"
  gh release download "$TAG" --repo "$REPO" --pattern manifest.json --dir "$work/existing" ||
    fail "could not download the manifest.json of $TAG; the pointer was not touched. $manual"
  MANIFEST=$work/existing/manifest.json
fi
: "${MANIFEST:?MANIFEST is not set}"

[ "$(basename "$MANIFEST")" = manifest.json ] || fail "MANIFEST must be a file named manifest.json"
own=$(jq -r .version "$MANIFEST") || fail "$MANIFEST is no JSON"
[ "$own" = "$VERSION" ] || fail "$MANIFEST does not carry version $VERSION"

# The version of "latest" (GitHub's own choice, not the highest tag).
latest=
status=0
api_get "repos/$REPO/releases/latest" "$work/latest.json" || status=$?
case $status in
  0)
    latest_tag=$(jq -r .tag_name "$work/latest.json") ||
      fail "the latest release from the API is no JSON; the release $TAG is published as a pre-release, the pointer was not touched"
    if [[ ! "$latest_tag" =~ ^v ]] || ! semver_valid "${latest_tag#v}"; then
      fail "GitHub lists '$(clean "$latest_tag")' as latest, not a server release vX.Y.Z; set the released server release again (gh release edit vX.Y.Z --latest) and run this release again. The release $TAG is published as a pre-release"
    fi
    latest=${latest_tag#v}
    ;;
  4) echo "There is no latest release; $VERSION counts as higher" ;;
  *) fail "could not read the latest release from the API$(api_cause); the release $TAG is published as a pre-release, the pointer was not touched" ;;
esac

if [ -n "$latest" ] && ! semver_gt "$VERSION" "$latest"; then
  echo "$VERSION is not above latest $latest: no candidate, the pointer stays as it is"
  summary "Release $VERSION als Vorabversion $done_what, aber nicht höher als «latest» $latest: kein Kandidat, der Zeiger \`$POINTER\` bleibt unverändert, «latest» bleibt $latest."
  exit 0
fi

# The pointer release: what it names now.
named=
pointer_status=0
api_get "repos/$REPO/releases/tags/$POINTER" "$work/pointer.json" || pointer_status=$?
case $pointer_status in
  0)
    # A pointer that is not a pre-release could become "latest"; that must never happen.
    prerelease=$(jq -r .prerelease "$work/pointer.json") ||
      fail "the pointer release from the API is no JSON; the release $TAG is published as a pre-release, the pointer was not touched"
    [ "$prerelease" = true ] ||
      fail "the release '$POINTER' is not a pre-release; fix it by hand (gh release edit $POINTER --prerelease) before a candidate is published to it"
    has_manifest=$(jq -r '[.assets[]?.name] | index("manifest.json") != null' "$work/pointer.json") ||
      fail "the pointer release from the API is no JSON; the pointer was not touched"
    if [ "$has_manifest" = true ]; then
      gh release download "$POINTER" --repo "$REPO" --pattern manifest.json --dir "$work/previous" ||
        fail "could not read the manifest of the pointer; the release $TAG is published as a pre-release, the pointer was not touched"
      named=$(jq -r '.version // empty' "$work/previous/manifest.json" 2>/dev/null) || named=
      if ! semver_valid "$named"; then
        echo "::warning::The pointer named '$(clean "$named")', not a version; it counts as naming nothing, no release is marked"
        named=
      fi
    fi
    ;;
  4) echo "The pointer release does not exist yet" ;;
  *) fail "could not read the pointer release from the API$(api_cause); the release $TAG is published as a pre-release, the pointer was not touched" ;;
esac

# line_of <X.Y.Z>: the version of its line, X.Y.0, for comparing lines with semver_gt.
line_of() { printf '%s.0' "${1%.*}"; }
move=false
if [ -z "$named" ] || [ "$named" = "$VERSION" ] || semver_gt "$VERSION" "$named"; then
  move=true
elif [ -n "$latest" ] && [ "$(line_of "$VERSION")" = "$(line_of "$latest")" ] && semver_gt "$(line_of "$named")" "$(line_of "$VERSION")"; then
  move=true
fi
if [ "$move" != true ]; then
  echo "The pointer names $named, which this version must not displace: the pointer stays"
  summary "Release $VERSION als Vorabversion $done_what. Zeiger bleibt bei $named: $VERSION verdrängt diesen Kandidaten nicht (niedriger auf derselben oder einer höheren Linie). «latest» bleibt ${latest:-(noch keines)}, nichts markiert."
  exit 0
fi

if [ "$pointer_status" = 0 ]; then
  gh release upload "$POINTER" "$MANIFEST" --repo "$REPO" --clobber
else
  echo "Creating the pointer release"
  gh release create "$POINTER" "$MANIFEST" --repo "$REPO" \
    --title "$POINTER_TITLE" \
    --notes "Kein Release. Dieses Release trägt nur \`manifest.json\`, das Manifest des Kandidaten, den Testinstanzen angeboten bekommen (SLOUCHCAT_UPDATE_CHANNEL=candidate). Der Release-Lauf ersetzt die Datei bei jedem Kandidaten; freigegeben wird nur, was es nennt (promote.yml). Konzept 29, ADR 0056." \
    --prerelease --latest=false --target "$DEFAULT_BRANCH"
fi
echo "The pointer names $VERSION now"

replaced='' unmarked=''
if [ -n "$named" ] && [ "$named" != "$VERSION" ] && [ "$named" != "$latest" ]; then
  status=0
  api_get "repos/$REPO/releases/tags/v$named" "$work/previous.json" || status=$?
  if [ "$status" = 0 ]; then
    if ! title=$(jq -r '.name // ""' "$work/previous.json") || ! prerelease=$(jq -r .prerelease "$work/previous.json"); then
      echo "::warning::The release v$named from the API is no JSON; it is not marked"
      unmarked=$named
    elif [ "$prerelease" != true ]; then
      echo "::warning::v$named is no pre-release; its title stays"
    elif [[ "$title" == *"$UNRELEASED_MARK"* ]]; then
      echo "v$named is marked already"
    elif gh release edit "v$named" --repo "$REPO" --title "$title – $UNRELEASED_MARK, ersetzt durch $VERSION"; then
      replaced=$named
      echo "Marked v$named as displaced by $VERSION"
    else
      echo "::warning::could not mark v$named; the pointer names $VERSION"
      unmarked=$named
    fi
  elif [ "$status" = 4 ]; then
    echo "::warning::The pointer named $named, but there is no release v$named; nothing is marked"
  else
    echo "::warning::could not read the release v$named$(api_cause); the pointer names $VERSION, v$named is not marked"
    unmarked=$named
  fi
fi

line="Kandidat $VERSION $done_what, «latest» bleibt ${latest:-(noch keines)}."
[ -z "$replaced" ] || line="$line Der Kandidat $replaced ist verdrängt und als «$UNRELEASED_MARK» markiert."
[ -z "$unmarked" ] || line="$line Der verdrängte Kandidat $unmarked konnte nicht markiert werden; promote.yml lehnt ihn trotzdem ab, weil der Zeiger ihn nicht nennt. Den Titel bei Bedarf von Hand ergänzen («– $UNRELEASED_MARK, ersetzt durch $VERSION»)."
summary "$line"
