#!/usr/bin/env bash
# render-values.sh — emit a deploy-time Helm values override on stdout.
#
# Keeps the chart's value structure (the bedrockSearch.* keys) out of CI: the
# workflow passes only generic inputs via env vars, this script owns the schema.
#
# Inputs (env):
#   IMAGE_REPO   required  container image repository (no tag)
#   MCP_HOST     optional  public host; emitted only when set
#   MCP_TOKENS   optional  comma-separated Bearer tokens -> YAML list
set -euo pipefail

: "${IMAGE_REPO:?IMAGE_REPO is required}"

{
  echo "bedrockSearch:"
  echo "  image:"
  echo "    repository: \"${IMAGE_REPO}\""
  if [ -n "${MCP_HOST:-}" ]; then
    echo "  host: \"${MCP_HOST}\""
  fi
  echo "  auth:"
  echo "    tokens:"
  IFS=',' read -ra TOKS <<< "${MCP_TOKENS:-}"
  for t in "${TOKS[@]}"; do
    t="$(echo "$t" | xargs)"   # trim whitespace
    [ -n "$t" ] && echo "      - \"${t}\""
  done
}
