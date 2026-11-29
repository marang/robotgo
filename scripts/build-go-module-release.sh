#!/usr/bin/env bash
# Build the reviewed module and its source receipt inside the release worker.
set -euo pipefail
umask 077

if [[ $# != 3 ]]; then
  printf 'Usage: %s TAG COMMIT WORKSPACE_DESTINATION\n' "$0" >&2
  exit 2
fi
tag="$1"
commit="$2"
output="$3"
[[ "$tag" =~ ^v1\.0\.(0|[1-9][0-9]*)$ && "$commit" =~ ^[0-9a-f]{40}$ ]]
test "$(git rev-parse HEAD)" = "$commit"
test -z "$(git status --porcelain --untracked-files=all)"
ref="refs/tags/$tag"
tag_object="$(git rev-parse --verify "$ref")"
test "$(git cat-file -t "$tag_object")" = tag
test "$(git rev-parse --verify "$ref^{commit}")" = "$commit"
tree="$(git rev-parse "$commit^{tree}")"
timestamp="$(TZ=UTC git show -s --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ "$commit")"

mkdir -p "$HOME" "$GOMODCACHE" "$GOCACHE" "$GOTMPDIR"
compare_version="$(awk '$1 == "toolchain" { print $2 }' go.mod)"
[[ "$compare_version" =~ ^go[0-9]+\.[0-9]+\.[0-9]+$ ]]
[[ "$tag_object" =~ ^[0-9a-f]{40}$ && "$tree" =~ ^[0-9a-f]{40}$ ]]
[[ "$timestamp" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ ]]
test "$(go env GOVERSION)" = "$compare_version"
git archive --format=zip "$commit" |
  CGO_ENABLED=0 go run ./internal/cmd/modulezip -version "$tag" -time "$timestamp" -out "$output"
git show "$commit:docs/releases/$tag.md" >"$output/release-notes.md"
test -s "$output/release-notes.md"
printf '{"tag":"%s","tag_object":"%s","commit":"%s","tree":"%s","commit_time":"%s","go_version":"%s"}\n' \
  "$tag" "$tag_object" "$commit" "$tree" "$timestamp" "$compare_version" >"$output/source.json"
