#!/usr/bin/env bash
# Prepare a Glass Forge release in dist/release/v<VERSION>/ — nothing is
# published. Publishing (tools/publish.sh) needs Fabian's explicit approval.
#
#   VERSION=0.1.0-alpha.2 NOTES="Profile saved, built-in update, debug log, manual" tools/release.sh
#
# Steps: build (tests included), copy the exe and the PDF manual, write
# beta.json (version, url, sha256, notes, date, changelog newest first) and
# sign it with the Forge key (Ed25519, tools/signkey) into beta.json.sig,
# then verify the signature against the keys embedded in the exe.
# Key: $FORGE_SIGN_KEY, default /home/claude/glass-forge-signing.key.
# The changelog is kept in releases/changelog.json (committed).
set -euo pipefail
cd "$(dirname "$0")/.."
: "${VERSION:?VERSION=x.y.z required}"
: "${NOTES:?NOTES=\"what changed\" required}"
KEY="${FORGE_SIGN_KEY:-/home/claude/glass-forge-signing.key}"
[ -f "$KEY" ] || { echo "signing key not found: $KEY" >&2; exit 1; }
REPO=FuchyBe/Glass-Forge
TAG="v$VERSION"
OUT="dist/release/$TAG"

VERSION="$VERSION" ./build.sh
rm -rf "$OUT" && mkdir -p "$OUT"
cp dist/Glass-Forge.exe "$OUT/"
if [ -f dist/Glass-Forge-Manual.pdf ]; then
  # the PDF must be the manual of this version (tools/manual/pdf.py first)
  if command -v pdftotext >/dev/null && ! pdftotext -l 1 dist/Glass-Forge-Manual.pdf - | grep -q "$VERSION"; then
    echo "ERROR: dist/Glass-Forge-Manual.pdf is not the manual of $VERSION: run tools/manual/pdf.py" >&2; exit 1
  fi
  cp dist/Glass-Forge-Manual.pdf "$OUT/"
else echo "WARNING: no dist/Glass-Forge-Manual.pdf" >&2; fi
if [ -f dist/Glass-Forge-Manuel-FR.pdf ]; then
  if command -v pdftotext >/dev/null && ! pdftotext -l 1 dist/Glass-Forge-Manuel-FR.pdf - | grep -q "$VERSION"; then
    echo "ERROR: dist/Glass-Forge-Manuel-FR.pdf is not the manual of $VERSION: run tools/manual/pdf.py on /manual/fr/" >&2; exit 1
  fi
  cp dist/Glass-Forge-Manuel-FR.pdf "$OUT/"
fi

mkdir -p releases
[ -f releases/changelog.json ] || echo "[]" > releases/changelog.json
SUM=$(sha256sum "$OUT/Glass-Forge.exe" | cut -d' ' -f1)
python3 - "$VERSION" "$NOTES" "$SUM" "$REPO" "$TAG" "$OUT/beta.json" <<'EOF'
import json, sys, datetime
version, notes, sha, repo, tag, out = sys.argv[1:]
date = datetime.date.today().isoformat()
log = [e for e in json.load(open("releases/changelog.json")) if e["version"] != version]
log.insert(0, {"version": version, "date": date, "notes": notes})
log = log[:40]
json.dump(log, open("releases/changelog.json", "w"), indent=2, ensure_ascii=False)
open("releases/changelog.json", "a").write("\n")
m = {"version": version, "url": f"https://github.com/{repo}/releases/download/{tag}/Glass-Forge.exe",
     "sha256": sha, "notes": notes, "date": date, "changelog": log}
with open(out, "w", newline="\n") as f:
    json.dump(m, f, indent=2, ensure_ascii=False)
    f.write("\n")
EOF
# Signature of the exact bytes above: never re-format beta.json after this.
go run ./tools/signkey -sign "$OUT/beta.json" -key "$KEY"
go run ./tools/signkey -verify "$OUT/beta.json"
# what the GitHub workflow publishes (.github/workflows/release.yml)
mkdir -p "releases/$TAG"
cp "$OUT/beta.json" "$OUT/beta.json.sig" "releases/$TAG/"
[ -f "$OUT/Glass-Forge-Manual.pdf" ] && cp "$OUT/Glass-Forge-Manual.pdf" "releases/$TAG/"
[ -f "$OUT/Glass-Forge-Manuel-FR.pdf" ] && cp "$OUT/Glass-Forge-Manuel-FR.pdf" "releases/$TAG/"
echo
echo "Ready in $OUT and releases/$TAG (not published):"
ls -la "$OUT"
echo "Publish only with Fabian's approval: commit and push releases/$TAG, then GitHub › Actions › release › Run workflow (branch, version ${TAG#v})"
