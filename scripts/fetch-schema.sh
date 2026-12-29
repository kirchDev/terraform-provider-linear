#!/usr/bin/env bash
# Fetch Linear's GraphQL schema (SDL) to .linear-schema.graphql.
#
# This is the field source of truth while building resources: which mutations
# exist, which inputs they take, which fields are nullable. Linear's own SDK
# repo generates it from the live API on every release, so this pulls that
# artifact rather than running an introspection query (which would need a token).
#
# The file is ~1.6 MB of generated SDL and gitignored — regenerate it, don't
# commit it. Handy lookups once it's there:
#
#   awk '/^input CustomViewCreateInput \{/,/^\}/' .linear-schema.graphql
#   awk '/^type Mutation \{/,/^\}/' .linear-schema.graphql | grep -oE '^  [a-zA-Z]+\('
#
# Use --pinned to reproduce the SDK 104.3.0 contract check. With no
# argument, fetch the current SDK branch to review upstream changes.
# Requires curl and, for --pinned, sha256sum or shasum.
set -euo pipefail

REPO="$(cd "$(dirname "$0")/.." && pwd)"
OUT="${REPO}/.linear-schema.graphql"
expected=''
case "$*" in
  "") ref=master ;;
  --pinned)
    read -r sdk ref expected < "${REPO}/scripts/linear-sdk.txt"
    [[ "$ref" =~ ^[0-9a-f]{40}$ && "$expected" =~ ^[0-9a-f]{64}$ ]] || {
      echo "invalid SDK pin" >&2
      exit 1
    }
    echo "==> using SDK ${sdk}"
    ;;
  *) echo "usage: $0 [--pinned]" >&2; exit 2 ;;
esac
URL="https://raw.githubusercontent.com/linear/linear/${ref}/packages/sdk/src/schema.graphql"
tmp="$(mktemp "${OUT}.XXXXXX")"
trap 'rm -f "$tmp"' EXIT

echo "==> fetching ${URL}"
curl -fsSL "$URL" -o "$tmp"
if [[ -n "${expected:-}" ]]; then
  if command -v sha256sum >/dev/null; then
    actual="$(sha256sum < "$tmp")"
  else
    actual="$(shasum -a 256 < "$tmp")"
  fi
  if [[ "${actual%% *}" != "$expected" ]]; then
    echo "Linear SDK schema checksum mismatch" >&2
    exit 1
  fi
fi
mv "$tmp" "$OUT"
echo "==> wrote ${OUT} ($(wc -l < "$OUT") lines)"
