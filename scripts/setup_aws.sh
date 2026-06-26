#!/usr/bin/env bash
# setup_aws.sh — one-time AWS provisioning for bedrock-search's `search` path.
#
# The Web Search Tool is only reachable as an MCP tool through an AgentCore
# Gateway. This script creates:
#   1. A Gateway execution role (assumed by AgentCore to invoke the connector).
#   2. An MCP Gateway with AWS_IAM inbound auth (callers sign with SigV4).
#   3. A `web-search` connector target on the gateway.
#
# Output: prints the Gateway MCP endpoint URL to put in config (search.gatewayUrl).
#
# Requires: aws CLI with admin-ish perms, jq. Region defaults to us-east-1
# (Web Search Tool availability).
set -euo pipefail

REGION="${AWS_REGION:-us-east-1}"
GW_NAME="${GW_NAME:-bedrock-search-gw}"
ROLE_NAME="${ROLE_NAME:-BedrockSearchGatewayRole}"
ACCOUNT_ID="$(aws sts get-caller-identity --query Account --output text)"

log() { echo "[setup] $*"; }

# --- 1. Execution role ------------------------------------------------------
TRUST=$(cat <<JSON
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Principal": {"Service": "bedrock-agentcore.amazonaws.com"},
    "Action": "sts:AssumeRole",
    "Condition": {
      "StringEquals": {"aws:SourceAccount": "${ACCOUNT_ID}"},
      "ArnLike": {"aws:SourceArn": "arn:aws:bedrock-agentcore:${REGION}:${ACCOUNT_ID}:gateway/*"}
    }
  }]
}
JSON
)
PERMS=$(cat <<JSON
{
  "Version": "2012-10-17",
  "Statement": [
    {"Sid":"InvokeGateway","Effect":"Allow","Action":"bedrock-agentcore:InvokeGateway","Resource":"arn:aws:bedrock-agentcore:${REGION}:${ACCOUNT_ID}:gateway/*"},
    {"Sid":"InvokeWebSearch","Effect":"Allow","Action":"bedrock-agentcore:InvokeWebSearch","Resource":"arn:aws:bedrock-agentcore:${REGION}:aws:tool/web-search.v1"}
  ]
}
JSON
)

if aws iam get-role --role-name "$ROLE_NAME" >/dev/null 2>&1; then
  log "role $ROLE_NAME exists; updating trust + policy"
  aws iam update-assume-role-policy --role-name "$ROLE_NAME" --policy-document "$TRUST"
else
  log "creating role $ROLE_NAME"
  aws iam create-role --role-name "$ROLE_NAME" --assume-role-policy-document "$TRUST" >/dev/null
fi
aws iam put-role-policy --role-name "$ROLE_NAME" --policy-name websearch --policy-document "$PERMS"
ROLE_ARN="arn:aws:iam::${ACCOUNT_ID}:role/${ROLE_NAME}"
log "role arn: $ROLE_ARN"
sleep 8  # allow IAM propagation

# --- 2. Gateway (AWS_IAM inbound auth, MCP protocol) ------------------------
GW_ID="$(aws bedrock-agentcore-control list-gateways --region "$REGION" \
  --query "items[?name=='${GW_NAME}'].gatewayId | [0]" --output text 2>/dev/null || true)"
if [[ -z "$GW_ID" || "$GW_ID" == "None" ]]; then
  log "creating gateway $GW_NAME"
  GW_ID="$(aws bedrock-agentcore-control create-gateway \
    --region "$REGION" \
    --name "$GW_NAME" \
    --role-arn "$ROLE_ARN" \
    --protocol-type MCP \
    --authorizer-type AWS_IAM \
    --query 'gatewayId' --output text)"
else
  log "gateway exists: $GW_ID"
fi
log "gateway id: $GW_ID"

# --- 3. web-search connector target -----------------------------------------
HAS_TARGET="$(aws bedrock-agentcore-control list-gateway-targets --region "$REGION" \
  --gateway-identifier "$GW_ID" --query "items[?name=='web-search'].name | [0]" --output text 2>/dev/null || true)"
if [[ -z "$HAS_TARGET" || "$HAS_TARGET" == "None" ]]; then
  log "adding web-search connector target"
  aws bedrock-agentcore-control create-gateway-target \
    --region "$REGION" \
    --gateway-identifier "$GW_ID" \
    --name "web-search" \
    --target-configuration '{"mcp":{"connector":{"source":{"connectorId":"web-search"},"configurations":[{"name":"WebSearch","parameterValues":{}}]}}}' \
    --credential-provider-configurations '[{"credentialProviderType":"GATEWAY_IAM_ROLE"}]' >/dev/null
else
  log "web-search target exists"
fi

# --- 4. Resolve MCP endpoint ------------------------------------------------
GW_URL="$(aws bedrock-agentcore-control get-gateway --region "$REGION" \
  --gateway-identifier "$GW_ID" --query 'gatewayUrl' --output text 2>/dev/null || true)"
log "=================================================="
log "Gateway MCP endpoint (set as search.gatewayUrl):"
echo "$GW_URL"
log "Region: $REGION"
log "=================================================="
