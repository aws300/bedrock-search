#!/usr/bin/env bash
# render-values.sh — emit a deploy-time Helm values override on stdout.
#
# Keeps the chart's value structure (the bedrockSearch.* keys) out of CI: the
# workflow passes only generic inputs via env vars, this script owns the schema.
#
# Inputs (env):
#   IMAGE_REPO          required  container image repository (no tag)
#   MCP_HOST            optional  public host; emitted only when set
#   IRSA_ROLE_ARN       optional  IAM role ARN for the pod's ServiceAccount (IRSA)
#   SEARCH_GATEWAY_URL  optional  AgentCore Gateway MCP endpoint for `search`
#   MCP_TOKENS          optional  comma-separated Bearer tokens -> YAML list
#
# IRSA_ROLE_ARN and SEARCH_GATEWAY_URL must be set for a working deploy — the
# chart's values.yaml ships <your-account-id>/<your-gateway-id> placeholders for
# public release, so without these the pod can't assume its role or reach the
# search gateway. They are emitted only when non-empty so callers can override
# elsewhere, but a real deploy should always provide them.
set -euo pipefail

: "${IMAGE_REPO:?IMAGE_REPO is required}"

{
  echo "bedrockSearch:"
  echo "  image:"
  echo "    repository: \"${IMAGE_REPO}\""
  if [ -n "${MCP_HOST:-}" ]; then
    echo "  host: \"${MCP_HOST}\""
  fi
  if [ -n "${IRSA_ROLE_ARN:-}" ]; then
    echo "  irsaRoleArn: \"${IRSA_ROLE_ARN}\""
  fi
  if [ -n "${SEARCH_GATEWAY_URL:-}" ]; then
    echo "  search:"
    echo "    gatewayUrl: \"${SEARCH_GATEWAY_URL}\""
  fi
  echo "  auth:"
  echo "    tokens:"
  IFS=',' read -ra TOKS <<< "${MCP_TOKENS:-}"
  for t in "${TOKS[@]}"; do
    t="$(echo "$t" | xargs)"   # trim whitespace
    [ -n "$t" ] && echo "      - \"${t}\""
  done
}
