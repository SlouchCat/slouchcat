#!/usr/bin/env bash
# Release 2 of concept 29 (section 6.4, ADR 0056), the work of promote.yml: make the candidate test
# has run "latest" by moving names only, never by building. It refuses everything except the one
# candidate the pointer `candidate` names, with the same image digests as the release vX.Y.Z.
#
# Checks, in this order; the first that fails stops the run with its reason:
#   1. VERSION has the form X.Y.Z (before it is used anywhere).
#   2. No run of release.yml is queued, waiting or in progress (the pointer could change meanwhile).
#   3. The pointer's manifest names exactly VERSION, its image and updaterImage are references of
#      IMAGE and UPDATER_IMAGE by digest, and it is byte for byte the manifest.json of the release
#      vX.Y.Z. Every compose*.yaml asset of vX.Y.Z has the sha256 that manifest names for it under
#      deploy, and every file named there is an asset (the updater fetches those files and writes
#      them next to the running project).
#   4. The title of vX.Y.Z does not carry the mark "nicht freigegeben" (a displaced candidate).
#   5. VERSION is higher than the version of the release GitHub lists as "latest" (no step back;
#      no latest release at all counts as lower).
#   6. Both digests exist in the registry, and their build provenance verifies: signed by
#      release.yml of REPO, built from the tag vX.Y.Z.
# Then, unless DRY_RUN=true:
#   0. The pointer's manifest is read again and must be the one the checks used.
#   1. `docker buildx imagetools create -t <image>:latest <image>@sha256:...` for the server and the
#      updater image, and afterwards `:latest` must resolve to exactly that digest, or the run stops
#      before the release is touched.
#   2. `gh release edit vX.Y.Z --prerelease=false --latest`, and afterwards releases/latest must
#      be vX.Y.Z (three tries, LATEST_CHECK_PAUSE seconds apart, 5 by default).
# A failure in an action stops the run with the stage and the names moved so far, in the log and in
# the step summary. A second run is the normal repair: no check depends on `:latest`, and check 5
# passes while the release is not "latest" (docs/dev/HANDOVER.md, section 5).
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
  printf '%s\n' "**${fail_title:-Freigabe abgelehnt}** ($1): $2" >>"$summary_file"
  exit 1
}
moved=()
abort() { # abort <stage> <reason>: a failed action, with what has moved already
  local list=nothing
  [ ${#moved[@]} = 0 ] || list=$(printf '%s, ' "${moved[@]}" | sed 's/, $//')
  summary "Abgebrochen in der Stufe «$1». Schon umgestellt: ${list/nothing/nichts}. Reparatur: promote.yml noch einmal scharf starten; zurückstellen von Hand: docs/dev/HANDOVER.md, Abschnitt 5."
  fail_title="Freigabe abgebrochen" fail "$1" "$2; moved already: $list"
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
    fail "check 2" "could not list the runs of release.yml ($status)$(api_cause)"
  count=$(jq -r '.total_count // empty' "$work/runs.json") ||
    fail "check 2" "the list of runs of release.yml ($status) is no JSON"
  [[ "$count" =~ ^[0-9]+$ ]] || fail "check 2" "the list of runs of release.yml ($status) has no count"
  [ "$count" = 0 ] || fail "check 2" "a run of release.yml is $status; the pointer may still change. Start the release again when it has finished"
done
echo "check 2: no run of release.yml is queued or in progress"

# 3. The pointer names this version, with the digests of its release.
manifest_of() { # manifest_of <tag> <file> <stage>: the manifest.json of that release, or fail
  local status=0 has dir
  api_get "repos/$REPO/releases/tags/$1" "$work/release-$1.json" || status=$?
  case $status in
    0) ;;
    4) fail "$3" "there is no release $1" ;;
    *) fail "$3" "could not read the release $1$(api_cause)" ;;
  esac
  has=$(jq -r '[.assets[]?.name] | index("manifest.json") != null' "$work/release-$1.json") ||
    fail "$3" "the release $1 from the API is no JSON"
  [ "$has" = true ] || fail "$3" "the release $1 has no manifest.json"
  dir=$(mktemp -d "$work/assets-XXXXXX")
  gh release download "$1" --repo "$REPO" --pattern manifest.json --dir "$dir" ||
    fail "$3" "could not download the manifest.json of $1"
  cp "$dir/manifest.json" "$2"
}
field() { # field <check> <file> <jq filter>: one value of a JSON file, or fail when it is no JSON.
  # Called as x=$(field ...) || exit 1: fail runs in the subshell, the exit ends the run.
  jq -r "$3" "$2" || fail "$1" "$(basename "$2") from the API is no JSON"
}
manifest_of "$POINTER" "$work/pointer.json" "check 3"
manifest_of "$tag" "$work/candidate.json" "check 3"
named=$(field "check 3" "$work/pointer.json" '.version // empty') || exit 1
[ "$named" = "$VERSION" ] ||
  fail "check 3" "the pointer names $(clean "$named"), not $VERSION: only the candidate in test can be released"
own=$(field "check 3" "$work/candidate.json" '.version // empty') || exit 1
[ "$own" = "$VERSION" ] ||
  fail "check 3" "the manifest of $tag does not carry version $VERSION"
image=$(field "check 3" "$work/candidate.json" '.image // empty') || exit 1
updater=$(field "check 3" "$work/candidate.json" '.updaterImage // empty') || exit 1
digest_ref_valid "$image" "$IMAGE" || fail "check 3" "the image of $tag is not $IMAGE@sha256:<digest>: $(clean "$image")"
digest_ref_valid "$updater" "$UPDATER_IMAGE" || fail "check 3" "the updater image of $tag is not $UPDATER_IMAGE@sha256:<digest>: $(clean "$updater")"
p_image=$(field "check 3" "$work/pointer.json" '.image // empty') || exit 1
p_updater=$(field "check 3" "$work/pointer.json" '.updaterImage // empty') || exit 1
[ "$p_image" = "$image" ] ||
  fail "check 3" "the pointer's image is not the digest of $tag"
[ "$p_updater" = "$updater" ] ||
  fail "check 3" "the pointer's updater image is not the digest of $tag"
cmp -s "$work/pointer.json" "$work/candidate.json" ||
  fail "check 3" "the pointer's manifest is not byte for byte the manifest.json of $tag"
# The compose files the updater fetches from the release: each asset as its manifest names it.
assets=$(jq -r '.assets[]?.name | select(startswith("compose") and endswith(".yaml"))' "$work/release-$tag.json") ||
  fail "check 3" "the release $tag from the API is no JSON"
named_files=$(jq -r '(.deploy // {}) | keys[]' "$work/candidate.json") ||
  fail "check 3" "the manifest of $tag has no deploy map"
[ -n "$named_files" ] || fail "check 3" "the manifest of $tag names no compose file under deploy"
while IFS= read -r name; do
  [ -n "$name" ] || continue
  [[ "$name" =~ ^compose[a-z0-9.-]*\.yaml$ ]] || fail "check 3" "the release $tag has a compose asset of a name the updater never fetches: $(clean "$name")"
  want=$(jq -r --arg n "$name" '.deploy[$n] // empty' "$work/candidate.json")
  [ -n "$want" ] || fail "check 3" "the release $tag has the asset $name, which its manifest does not name under deploy"
  mkdir -p "$work/deploy"
  gh release download "$tag" --repo "$REPO" --pattern "$name" --dir "$work/deploy" ||
    fail "check 3" "could not download $name of $tag"
  got=$(sha256sum "$work/deploy/$name" | cut -d' ' -f1)
  [ "$got" = "$want" ] || fail "check 3" "$name of $tag has sha256 $got, its manifest names $(clean "$want")"
done <<<"$assets"
while IFS= read -r name; do
  grep -qxF -- "$name" <<<"$assets" || fail "check 3" "the manifest of $tag names $(clean "$name") under deploy, but the release has no such asset"
done <<<"$named_files"
echo "check 3: the pointer names $VERSION with the manifest of $tag, and its compose files match"

# 4. Not a displaced candidate.
title=$(field "check 4" "$work/release-$tag.json" '.name // ""') || exit 1
[[ "$title" != *"$UNRELEASED_MARK"* ]] ||
  fail "check 4" "the release $tag is marked «$UNRELEASED_MARK»: $(clean "$title")"
echo "check 4: $tag is not marked as displaced"

# 5. No step back.
latest=
status=0
api_get "repos/$REPO/releases/latest" "$work/latest.json" || status=$?
case $status in
  0)
    latest_tag=$(field "check 5" "$work/latest.json" .tag_name) || exit 1
    if [[ ! "$latest_tag" =~ ^v ]] || ! semver_valid "${latest_tag#v}"; then
      fail "check 5" "GitHub lists '$(clean "$latest_tag")' as latest, not a server release vX.Y.Z; set the released server release again by hand first"
    fi
    latest=${latest_tag#v}
    semver_gt "$VERSION" "$latest" || fail "check 5" "$VERSION is not higher than latest $latest; a step back is refused"
    ;;
  4) echo "there is no latest release" ;;
  *) fail "check 5" "could not read the latest release$(api_cause)" ;;
esac
echo "check 5: $VERSION is higher than latest ${latest:-(none)}"

# 6. Both digests are in the registry, with a valid provenance from release.yml for this tag.
for ref in "$image" "$updater"; do
  [ "$(digest_of "$ref" 2>/dev/null || true)" = "${ref#*@}" ] ||
    fail "check 6" "the registry does not serve $ref"
  gh attestation verify "oci://$ref" --repo "$REPO" \
    --signer-workflow "$REPO/.github/workflows/release.yml" \
    --source-ref "refs/tags/$tag" >"$work/verify.txt" 2>&1 ||
    {
      while IFS= read -r l; do printf '  %s\n' "$(clean "$l")"; done <"$work/verify.txt" >&2
      fail "check 6" "the provenance of $ref does not verify"
    }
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

# The pointer must still be what the checks saw.
manifest_of "$POINTER" "$work/pointer-again.json" "pointer"
cmp -s "$work/pointer.json" "$work/pointer-again.json" ||
  fail "pointer" "the pointer's manifest changed since the checks; nothing was moved. Start the release again"

# move <name> <ref>: <name>:latest to the digest of <ref>, checked, and listed as moved.
move() {
  local got
  if ! docker buildx imagetools create -t "$1:latest" "$2" >"$work/move.txt" 2>&1; then
    while IFS= read -r l; do printf '  %s\n' "$(clean "$l")"; done <"$work/move.txt" >&2
    abort "latest image" "could not set $1:latest to ${2#*@}; the release $tag is unchanged"
  fi
  got=$(digest_of "$1:latest" 2>/dev/null || true)
  if [ "$got" != "${2#*@}" ]; then
    moved+=("$1:latest (resolves to '$(clean "$got")')")
    abort "latest image" "$1:latest resolves to '$(clean "$got")', not ${2#*@}; the release $tag is unchanged"
  fi
  moved+=("$1:latest")
  echo "$1:latest is ${2#*@}"
}

# Move the names: images first, each checked, and only then the release.
move "$IMAGE" "$image"
move "$UPDATER_IMAGE" "$updater"
gh release edit "$tag" --repo "$REPO" --prerelease=false --latest >"$work/edit.txt" 2>&1 || {
  while IFS= read -r l; do printf '  %s\n' "$(clean "$l")"; done <"$work/edit.txt" >&2
  abort "latest release" "gh release edit $tag failed; $tag is still a pre-release, not latest"
}
moved+=("$tag (edit sent)")
pause=${LATEST_CHECK_PAUSE:-5}
[[ "$pause" =~ ^[0-9]+$ ]] || pause=5
for try in 1 2 3; do
  status=0
  api_get "repos/$REPO/releases/latest" "$work/latest-after.json" || status=$?
  got=
  [ "$status" != 0 ] || got=$(jq -r .tag_name "$work/latest-after.json" 2>/dev/null) || got=
  [ "$got" != "$tag" ] || break
  [ "$try" != 3 ] ||
    abort "latest release" "GitHub does not list $tag as latest after the edit (three tries, ${pause} s apart). A second run will then refuse at check 5; when releases/latest names $VERSION, that refusal means done"
  sleep "$pause"
done
echo "$tag is latest"
summary "**Freigegeben:** $tag ist «latest», \`$IMAGE:latest\` und \`$UPDATER_IMAGE:latest\` zeigen auf die Digests oben."
