#!/usr/bin/env bash
# setup_irsa.sh — create a dedicated, least-privilege IAM role for bedrock-search
# bound to its Kubernetes ServiceAccount via IRSA (IAM Roles for Service Accounts).
#
# Models the scaffold/scripts pattern: a policy JSON template (irsa-policy.json)
# with placeholders, materialized and attached to a role whose trust policy is
# scoped to the EKS cluster's OIDC provider + the pod's ServiceAccount.
#
# The role grants ONLY what bedrock-search needs:
#   - AgentCore Browser Tool: start/stop/get/list sessions + connect streams
#   - AgentCore Gateway: InvokeGateway (for the `search` path)
#
# Output: prints the role ARN to set as bedrockSearch.irsaRoleArn in the chart.
#
# Usage:
#   AWS_REGION=us-west-2 EKS_CLUSTER=my-cluster ./setup_irsa.sh
set -euo pipefail

EKS_CLUSTER="${EKS_CLUSTER:-my-cluster}"
CLUSTER_REGION="${AWS_REGION:-us-west-2}"   # region of the EKS cluster
GW_REGION="${GW_REGION:-us-east-1}"         # region of AgentCore gateway/browser
NAMESPACE="${HELM_NAMESPACE:-bedrock-search}"
SERVICE_ACCOUNT="${SERVICE_ACCOUNT:-bedrock-search}"
ROLE_NAME="${ROLE_NAME:-BedrockSearchIRSARole}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ACCOUNT_ID="$(aws sts get-caller-identity --query Account --output text)"

log() { echo "[irsa] $*"; }
fail() { echo "[irsa] ERROR: $*" >&2; exit 1; }

command -v jq >/dev/null || fail "jq is required"

# --- 1. Resolve the cluster OIDC provider -----------------------------------
OIDC_ISSUER="$(aws eks describe-cluster --name "$EKS_CLUSTER" --region "$CLUSTER_REGION" \
  --query 'cluster.identity.oidc.issuer' --output text)"
[[ -z "$OIDC_ISSUER" || "$OIDC_ISSUER" == "None" ]] && fail "cluster $EKS_CLUSTER has no OIDC issuer"
OIDC_HOST="${OIDC_ISSUER#https://}"
OIDC_ARN="arn:aws:iam::${ACCOUNT_ID}:oidc-provider/${OIDC_HOST}"
log "OIDC provider: $OIDC_HOST"

# Ensure the IAM OIDC provider exists (idempotent).
if ! aws iam get-open-id-connect-provider --open-id-connect-provider-arn "$OIDC_ARN" >/dev/null 2>&1; then
  log "creating IAM OIDC provider for the cluster"
  THUMB="$(echo | openssl s_client -servername "$OIDC_HOST" -connect "${OIDC_HOST}:443" 2>/dev/null \
    | openssl x509 -fingerprint -sha1 -noout 2>/dev/null | sed 's/.*=//; s/://g' | tr 'A-F' 'a-f')"
  aws iam create-open-id-connect-provider \
    --url "$OIDC_ISSUER" \
    --client-id-list "sts.amazonaws.com" \
    --thumbprint-list "$THUMB" >/dev/null || log "OIDC provider may already exist; continuing"
fi

# --- 2. Trust policy scoped to this ServiceAccount --------------------------
TRUST=$(cat <<JSON
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Principal": {"Federated": "${OIDC_ARN}"},
    "Action": "sts:AssumeRoleWithWebIdentity",
    "Condition": {
      "StringEquals": {
        "${OIDC_HOST}:aud": "sts.amazonaws.com",
        "${OIDC_HOST}:sub": "system:serviceaccount:${NAMESPACE}:${SERVICE_ACCOUNT}"
      }
    }
  }]
}
JSON
)

# --- 3. Permissions policy from the template --------------------------------
PERMS="$(sed -e "s/__ACCOUNT_ID__/${ACCOUNT_ID}/g" -e "s/__GW_REGION__/${GW_REGION}/g" \
  "$SCRIPT_DIR/irsa-policy.json")"

# --- 4. Create / update the role --------------------------------------------
if aws iam get-role --role-name "$ROLE_NAME" >/dev/null 2>&1; then
  log "role $ROLE_NAME exists; updating trust + policy"
  aws iam update-assume-role-policy --role-name "$ROLE_NAME" --policy-document "$TRUST"
else
  log "creating role $ROLE_NAME"
  aws iam create-role --role-name "$ROLE_NAME" \
    --assume-role-policy-document "$TRUST" \
    --description "IRSA role for bedrock-search (AgentCore browser + gateway)" >/dev/null
fi
aws iam put-role-policy --role-name "$ROLE_NAME" \
  --policy-name bedrock-search --policy-document "$PERMS"

ROLE_ARN="arn:aws:iam::${ACCOUNT_ID}:role/${ROLE_NAME}"
log "=================================================="
log "IRSA role ready. Set this in charts/values.yaml:"
echo "  bedrockSearch.irsaRoleArn: \"${ROLE_ARN}\""
log "Bound to ServiceAccount ${NAMESPACE}/${SERVICE_ACCOUNT}"
log "=================================================="
