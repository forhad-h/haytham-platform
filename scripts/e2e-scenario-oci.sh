#!/usr/bin/env bash
# Plan 09 acceptance: push every repo scenario to an OCI registry as an artifact, pull it back into an
# empty directory and check it round-trips byte for byte and validates.
#
# Usage: scripts/e2e-scenario-oci.sh [registry]   (default localhost:5000, a plain-http registry:2)
# Start one with: docker run -d -p 5000:5000 registry:2
set -euo pipefail

REGISTRY="${1:-localhost:5000}"
BIN="${HAYTHAM_BIN:-bin/haytham}"
TAG="e2e-$(date +%s)"
OUT="$(mktemp -d)"
trap 'rm -rf "$OUT"' EXIT

[[ -x "$BIN" ]] || { echo "build first: make build (missing $BIN)" >&2; exit 1; }

"$BIN" scenario validate scenarios/*/

for dir in scenarios/*/; do
  slug="$(basename "$dir")"
  ref="$REGISTRY/haytham/scenarios/$slug:$TAG"
  echo "--- $slug"
  push_out="$("$BIN" scenario push --plain-http "$dir" "$ref")"
  echo "$push_out"
  pushed_digest="$(awk '/^digest:/ {print $2}' <<<"$push_out")"

  pull_out="$("$BIN" scenario pull --plain-http --dir "$OUT" "$ref")"
  echo "$pull_out"
  pulled_digest="$(awk '/^digest:/ {print $2}' <<<"$pull_out")"
  [[ "$pushed_digest" == "$pulled_digest" ]] || { echo "digest changed: $pushed_digest -> $pulled_digest" >&2; exit 1; }
  diff -r "$dir" "$OUT/$slug"

  # A second pull must refuse to overwrite; --force replaces.
  if "$BIN" scenario pull --plain-http --dir "$OUT" "$ref" >/dev/null 2>&1; then
    echo "pull overwrote $OUT/$slug without --force" >&2; exit 1
  fi
  "$BIN" scenario pull --plain-http --dir "$OUT" --force "$ref" >/dev/null

  # Pushing the same directory again gives the same digest.
  again="$("$BIN" scenario push --plain-http "$dir" "$REGISTRY/haytham/scenarios/$slug:$TAG-again" | awk '/^digest:/ {print $2}')"
  [[ "$again" == "$pushed_digest" ]] || { echo "push not reproducible: $pushed_digest vs $again" >&2; exit 1; }
done

# Something that is not a scenario is refused.
if "$BIN" scenario pull --plain-http --dir "$OUT/none" "$REGISTRY/haytham/scenarios/missing:nope" >/dev/null 2>&1; then
  echo "pulled a reference that does not exist" >&2; exit 1
fi

echo "scenario OCI round trip: ok"
