#!/usr/bin/env bash
# Release 2 of concept 29 (section 6.4, ADR 0056), the work of promote.yml: make the candidate test
# has run "latest" by moving names only, never by building. It refuses everything except the one
# candidate the pointer `candidate` names, with the same image digests as the release vX.Y.Z.
#
# Checks, in this order; the first that fails stops the run with its reason:
#   1. VERSION has the form X.Y.Z (before it is used anywhere).
#   2. No run of release.yml is queued, waiting or in progress (the pointer could change meanwhile).
#   3. The pointer's manifest names exactly VERSION, and its image and updaterImage are the digests
#      of the manifest of the release vX.Y.Z, both references of IMAGE and UPDATER_IMAGE.
#   4. The title of vX.Y.Z does not carry the mark "nicht freigegeben" (a displaced candidate).
#   5. VERSION is higher than the version of the release GitHub lists as "latest" (no step back;
#      no latest release at all counts as lower).
#   6. Both digests exist in the registry, and their build provenance verifies: signed by
#      release.yml of REPO, built from the tag vX.Y.Z.
# Then, unless DRY_RUN=true:
#   1. `docker buildx imagetools create -t <image>:latest <image>@sha256:...` for the server and the
#      updater image, and afterwards `:latest` must resolve to exactly that digest, or the run stops
#      before the release is touched.
#   2. `gh release edit vX.Y.Z --prerelease=false --latest`, and afterwards releases/latest must
#      be vX.Y.Z.
# The step summary names the version, both digests and who started the run; a dry run says that
# nothing was changed and what would have been done.
#
# Env: VERSION (the input), DRY_RUN (true|false), REPO (owner/repo), IMAGE and UPDATER_IMAGE (the
# lower-case image names), ACTOR (who started the run). `gh` with GH_TOKEN (contents: write,
# actions: read, attestations: read); `docker` logged in to ghcr.io with packages: write.
# GITHUB_STEP_SUMMARY when set. Self-test: promote.test.sh.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=release-lib.sh
. "$here/release-lib.sh"

POINTER=candidate
summary_file=${GITHUB_STEP_SUMMARY:-/dev/null}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() { # fail <check> <reason>
  echo "::error::$1: $2" >&2
  printf '%s\n' "**Freigabe abgelehnt** ($1): $2" >>"$summary_file"
  exit 1
}
summary() { printf '%s\n' "$*" >>"$summary_file"; }
digest_of() { # digest_of <image reference>: the digest of the index or manifest it resolves to
  docker buildx imagetools inspect "$1" --format '{{json .Manifest}}' | jq -r '.digest // empty'
}

: "${REPO:?REPO is not set}" "${IMAGE:?IMAGE is not set}" "${UPDATER_IMAGE:?UPDATER_IMAGE is not set}"
[[ "$REPO" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || fail setup "REPO '$(clean "$REPO")' is not owner/repo"
case "${DRY_RUN-}" in
  true | false) ;;
  *) fail setup "DRY_RUN must be true or false, not '$(clean "${DRY_RUN-}")'" ;;
esac

# 1. The form of the input.
semver_valid "${VERSION-}" || fail "check 1" "the version '$(clean "${VERSION-}")' is not of the form X.Y.Z (digits, no leading zero, no v, no suffix)"
tag=v$VERSION
echo "check 1: $VERSION has the form X.Y.Z"

# 2. No release run is pending or running.
for status in queued in_progress waiting requested pending; do
  api_get "repos/$REPO/actions/workflows/release.yml/runs?status=$status&per_page=1" "$work/runs.json" ||
    fail "check 2" "could not list the runs of release.yml ($status)"
  count=$(jq -r '.total_count // empty' "$work/runs.json")
  [[ "$count" =~ ^[0-9]+$ ]] || fail "check 2" "the list of runs of release.yml ($status) has no count"
  [ "$count" = 0 ] || fail "check 2" "a run of release.yml is $status; the pointer may still change. Start the release again when it has finished"
done
echo "check 2: no run of release.yml is queued or in progress"

# 3. The pointer names this version, with the digests of its release.
manifest_of() { # manifest_of <tag> <file>: the manifest.json of that release, or fail
  local status=0
  api_get "repos/$REPO/releases/tags/$1" "$work/release-$1.json" || status=$?
  case $status in
    0) ;;
    4) fail "check 3" "there is no release $1" ;;
    *) fail "check 3" "could not read the release $1" ;;
  esac
  jq -e '[.assets[]?.name] | index("manifest.json")' "$work/release-$1.json" >/dev/null ||
    fail "check 3" "the release $1 has no manifest.json"
  gh release download "$1" --repo "$REPO" --pattern manifest.json --dir "$work/assets-$1" ||
    fail "check 3" "could not download the manifest.json of $1"
  cp "$work/assets-$1/manifest.json" "$2"
}
manifest_of "$POINTER" "$work/pointer.json"
manifest_of "$tag" "$work/candidate.json"
named=$(jq -r '.version // empty' "$work/pointer.json")
[ "$named" = "$VERSION" ] ||
  fail "check 3" "the pointer names $(clean "$named"), not $VERSION: only the candidate in test can be released"
[ "$(jq -r '.version // empty' "$work/candidate.json")" = "$VERSION" ] ||
  fail "check 3" "the manifest of $tag does not carry version $VERSION"
image=$(jq -r '.image // empty' "$work/candidate.json")
updater=$(jq -r '.updaterImage // empty' "$work/candidate.json")
digest_ref_valid "$image" "$IMAGE" || fail "check 3" "the image of $tag is not $IMAGE@sha256:<digest>: $(clean "$image")"
digest_ref_valid "$updater" "$UPDATER_IMAGE" || fail "check 3" "the updater image of $tag is not $UPDATER_IMAGE@sha256:<digest>: $(clean "$updater")"
[ "$(jq -r '.image // empty' "$work/pointer.json")" = "$image" ] ||
  fail "check 3" "the pointer's image is not the digest of $tag"
[ "$(jq -r '.updaterImage // empty' "$work/pointer.json")" = "$updater" ] ||
  fail "check 3" "the pointer's updater image is not the digest of $tag"
echo "check 3: the pointer names $VERSION with the digests of $tag"

# 4. Not a displaced candidate.
title=$(jq -r '.name // ""' "$work/release-$tag.json")
[[ "$title" != *"$UNRELEASED_MARK"* ]] ||
  fail "check 4" "the release $tag is marked «$UNRELEASED_MARK»: $(clean "$title")"
echo "check 4: $tag is not marked as displaced"

# 5. No step back.
latest=
status=0
api_get "repos/$REPO/releases/latest" "$work/latest.json" || status=$?
case $status in
  0)
    latest_tag=$(jq -r .tag_name "$work/latest.json")
    if [[ ! "$latest_tag" =~ ^v ]] || ! semver_valid "${latest_tag#v}"; then
      fail "check 5" "GitHub lists '$(clean "$latest_tag")' as latest, not a server release vX.Y.Z; set the released server release again by hand first"
    fi
    latest=${latest_tag#v}
    semver_gt "$VERSION" "$latest" || fail "check 5" "$VERSION is not higher than latest $latest; a step back is refused"
    ;;
  4) echo "there is no latest release" ;;
  *) fail "check 5" "could not read the latest release" ;;
esac
echo "check 5: $VERSION is higher than latest ${latest:-(none)}"

# 6. Both digests are in the registry, with a valid provenance from release.yml for this tag.
for ref in "$image" "$updater"; do
  [ "$(digest_of "$ref" 2>/dev/null || true)" = "${ref#*@}" ] ||
    fail "check 6" "the registry does not serve $ref"
  gh attestation verify "oci://$ref" --repo "$REPO" \
    --signer-workflow "$REPO/.github/workflows/release.yml" \
    --source-ref "refs/tags/$tag" >"$work/verify.txt" 2>&1 ||
    { sed 's/^/  /' "$work/verify.txt" | tr -cd '[:print:]\n' >&2; fail "check 6" "the provenance of $ref does not verify"; }
done
echo "check 6: both digests exist and their provenance verifies"

{
  echo "### Freigabe $VERSION"
  echo
  echo "- Server: \`$image\`"
  echo "- Updater: \`$updater\`"
  echo "- Gestartet von: $(clean "${ACTOR:-unbekannt}")"
  echo "- Bisher «latest»: ${latest:-keines}"
  echo
} >>"$summary_file"

if [ "$DRY_RUN" = true ]; then
  echo "dry run: all six checks passed, nothing was changed"
  summary "**Probelauf: Nichts wurde geändert.** Alle sechs Prüfungen bestanden. Scharf gestartet hätte der Lauf \`$IMAGE:latest\` und \`$UPDATER_IMAGE:latest\` auf die Digests oben gesetzt und das Release $tag zu «latest» gemacht (\`gh release edit $tag --prerelease=false --latest\`)."
  exit 0
fi

# Move the names: images first, each checked, and only then the release.
for pair in "$IMAGE $image" "$UPDATER_IMAGE $updater"; do
  name=${pair% *}
  ref=${pair#* }
  docker buildx imagetools create -t "$name:latest" "$ref"
  got=$(digest_of "$name:latest" || true)
  [ "$got" = "${ref#*@}" ] ||
    fail "latest image" "$name:latest resolves to '$(clean "$got")', not ${ref#*@}; the release $tag was not touched. Set $name:latest back by hand"
  echo "$name:latest is ${ref#*@}"
done
gh release edit "$tag" --repo "$REPO" --prerelease=false --latest
status=0
api_get "repos/$REPO/releases/latest" "$work/latest-after.json" || status=$?
if [ "$status" != 0 ] || [ "$(jq -r .tag_name "$work/latest-after.json")" != "$tag" ]; then
  fail "latest release" "GitHub does not list $tag as latest after the edit; check it by hand"
fi
echo "$tag is latest"
summary "**Freigegeben:** $tag ist «latest», \`$IMAGE:latest\` und \`$UPDATER_IMAGE:latest\` zeigen auf die Digests oben."
