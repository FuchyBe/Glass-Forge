#!/usr/bin/env bash
# Publish a release prepared by tools/release.sh as a GitHub release of
# FuchyBe/Glass-Forge (REST API through gh). ONLY with Fabian's explicit
# approval. The release is a normal (not pre-) release so that
# releases/latest/download/beta.json, the address the app checks, points
# to it. COMMIT = the commit to tag (default: HEAD, which must be pushed).
#
#   TAG=v0.1.0-alpha.2 tools/publish.sh
set -euo pipefail
cd "$(dirname "$0")/.."
: "${TAG:?TAG=vX.Y.Z required}"
REPO=FuchyBe/Glass-Forge
DIR="dist/release/$TAG"
COMMIT="${COMMIT:-$(git rev-parse HEAD)}"
for f in Glass-Forge.exe beta.json beta.json.sig; do [ -f "$DIR/$f" ] || { echo "missing $DIR/$f" >&2; exit 1; }; done
go run ./tools/signkey -verify "$DIR/beta.json"
NOTES=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["notes"])' "$DIR/beta.json")
ID=$(gh api "repos/$REPO/releases" -f tag_name="$TAG" -f target_commitish="$COMMIT" -f name="Glass Forge ${TAG#v}" \
  -f body="$NOTES" -F prerelease=false -F draft=true -q .id)
echo "draft release $ID"
for f in "$DIR"/*; do
  n=$(basename "$f")
  ct=application/octet-stream
  case "$n" in *.json) ct=application/json;; *.pdf) ct=application/pdf;; *.sig) ct=text/plain;; esac
  gh api -X POST "https://uploads.github.com/repos/$REPO/releases/$ID/assets?name=$(python3 -c 'import urllib.parse,sys;print(urllib.parse.quote(sys.argv[1]))' "$n")" \
    -H "Content-Type: $ct" --input "$f" -q .browser_download_url
done
gh api -X PATCH "repos/$REPO/releases/$ID" -F draft=false -q .html_url
