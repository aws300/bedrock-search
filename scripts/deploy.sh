#!/bin/bash
# deploy.sh — Build the backend image, push the Helm chart (OCI), and deploy.
#
# Image + chart are published to GitHub Container Registry (ghcr.io). The current
# kubeconfig context is used as-is.
#
# Usage:
#   ./deploy.sh docker    Build and push the backend image to ghcr.io
#   ./deploy.sh chart     Package and push the Helm chart to ghcr.io OCI
#   ./deploy.sh all       docker + chart + deploy
set -euo pipefail

GHCR_OWNER="${GHCR_OWNER:-your-org}"
GHCR_REGISTRY="ghcr.io"
GHCR_IMAGE="${GHCR_REGISTRY}/${GHCR_OWNER}/bedrock-search"

IMAGE_PLATFORM="${IMAGE_PLATFORM:-linux/arm64}"

HELM_RELEASE_NAME="${HELM_RELEASE_NAME:-app}"
HELM_NAMESPACE="${HELM_NAMESPACE:-bedrock-search}"
HELM_CHART_PATH="${HELM_CHART_PATH:-charts/}"
HELM_VALUES_FILE="${HELM_VALUES_FILE:-}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

log()  { echo "[deploy] $*"; }
info() { echo "[deploy] INFO:  $*"; }
warn() { echo "[deploy] WARN:  $*" >&2; }
fail() { echo "[deploy] ERROR: $*" >&2; exit 1; }

usage() {
    cat <<EOF
Usage: $0 <command>

Commands:
  docker    Build and push the backend image to ghcr.io
  chart     Package and push the Helm chart to oci://${GHCR_REGISTRY}/${GHCR_OWNER}
  all       docker + chart + deploy (EKS/Helm)
  lambda    Build the same Go code for Lambda and deploy behind a Function URL

Lambda env (for 'lambda'):
  SEARCH_GATEWAY_URL   required — AgentCore gateway MCP endpoint
  AUTH_TOKENS          comma-separated bearer tokens (recommended)
  BROWSER_ENABLED      true|false (default false; browser is stateful, not ideal on Lambda)
  AWS_REGION           Lambda region (default us-west-2)

GHCR auth (any one): GHCR_TOKEN, GITHUB_TOKEN, or 'gh auth token'.
Env: GHCR_OWNER (default your-org), IMAGE_PLATFORM (default linux/arm64),
     HELM_RELEASE_NAME (app), HELM_NAMESPACE (bedrock-search), HELM_VALUES_FILE.
EOF
}

check_deps() {
    local cmds=("$@")
    [[ ${#cmds[@]} -eq 0 ]] && cmds=(kubectl helm docker)
    local missing=()
    for cmd in "${cmds[@]}"; do
        command -v "$cmd" &>/dev/null || missing+=("$cmd")
    done
    [[ ${#missing[@]} -gt 0 ]] && fail "Missing tools: ${missing[*]}"
    info "Dependencies OK: ${cmds[*]}"
}

# ============================================================
# Lambda deployment (same Go code, Function URL transport)
# ============================================================
AWS_REGION="${AWS_REGION:-us-west-2}"
LAMBDA_NAME="${LAMBDA_NAME:-bedrock-search}"
LAMBDA_ROLE_NAME="${LAMBDA_ROLE_NAME:-BedrockSearchLambdaRole}"
LAMBDA_ARCH="${LAMBDA_ARCH:-arm64}"           # arm64 (Graviton) — cheaper/faster
LAMBDA_RUNTIME="provided.al2023"              # custom runtime for Go
LAMBDA_TIMEOUT="${LAMBDA_TIMEOUT:-60}"
LAMBDA_MEMORY="${LAMBDA_MEMORY:-512}"

# Env passed to the function. SEARCH_GATEWAY_URL + AUTH_TOKENS are required.
lambda_env_json() {
    cat <<JSON
{"Variables":{
  "SEARCH_GATEWAY_URL":"${SEARCH_GATEWAY_URL:-}",
  "SEARCH_REGION":"${SEARCH_REGION:-us-east-1}",
  "FETCH_REGION":"${FETCH_REGION:-us-east-1}",
  "BROWSER_ENABLED":"${BROWSER_ENABLED:-false}",
  "BROWSER_REGION":"${BROWSER_REGION:-us-east-1}",
  "AUTH_TOKENS":"${AUTH_TOKENS:-}",
  "MCP_PATH":"${MCP_PATH:-/mcp}"
}}
JSON
}

ensure_lambda_role() {
    local account_id trust perms
    account_id="$(aws sts get-caller-identity --query Account --output text)"
    trust='{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}'
    perms=$(cat <<JSON
{"Version":"2012-10-17","Statement":[
  {"Sid":"Logs","Effect":"Allow","Action":["logs:CreateLogGroup","logs:CreateLogStream","logs:PutLogEvents"],"Resource":"arn:aws:logs:*:${account_id}:*"},
  {"Sid":"BrowserTool","Effect":"Allow","Action":["bedrock-agentcore:StartBrowserSession","bedrock-agentcore:StopBrowserSession","bedrock-agentcore:GetBrowserSession","bedrock-agentcore:ListBrowserSessions","bedrock-agentcore:UpdateBrowserStream","bedrock-agentcore:ConnectBrowserAutomationStream","bedrock-agentcore:ConnectBrowserLiveViewStream"],"Resource":"*"},
  {"Sid":"GatewayInvoke","Effect":"Allow","Action":"bedrock-agentcore:InvokeGateway","Resource":"arn:aws:bedrock-agentcore:*:${account_id}:gateway/*"}
]}
JSON
)
    if aws iam get-role --role-name "$LAMBDA_ROLE_NAME" &>/dev/null; then
        info "Lambda role exists: $LAMBDA_ROLE_NAME" >&2
    else
        log "creating Lambda role $LAMBDA_ROLE_NAME" >&2
        aws iam create-role --role-name "$LAMBDA_ROLE_NAME" \
            --assume-role-policy-document "$trust" >/dev/null
        sleep 10
    fi
    aws iam put-role-policy --role-name "$LAMBDA_ROLE_NAME" \
        --policy-name bedrock-search --policy-document "$perms" >&2
    # ONLY the ARN goes to stdout (captured by the caller).
    echo "arn:aws:iam::${account_id}:role/${LAMBDA_ROLE_NAME}"
}

deploy_lambda() {
    log "========== Deploying to AWS Lambda (Function URL) =========="
    [[ -n "${SEARCH_GATEWAY_URL:-}" ]] || fail "SEARCH_GATEWAY_URL is required (run scripts/setup_aws.sh)"
    [[ -n "${AUTH_TOKENS:-}" ]] || warn "AUTH_TOKENS empty — the MCP endpoint will be OPEN"

    local role_arn build_dir
    role_arn="$(ensure_lambda_role)"
    info "Lambda role: $role_arn"

    build_dir="$(mktemp -d)"; trap "rm -rf '$build_dir' 2>/dev/null || true" EXIT
    log "building Go binary (${LAMBDA_RUNTIME}/${LAMBDA_ARCH})..."
    ( cd "$SCRIPT_DIR/aws/lambda" && \
      GOOS=linux GOARCH="$LAMBDA_ARCH" CGO_ENABLED=0 \
        go build -tags lambda.norpc -trimpath -ldflags="-s -w" -o "$build_dir/bootstrap" . ) \
      || fail "lambda build failed"
    ( cd "$build_dir" && zip -q function.zip bootstrap )
    info "package: $(du -h "$build_dir/function.zip" | cut -f1)"

    local lambda_arch_aws="arm64"; [[ "$LAMBDA_ARCH" == "amd64" ]] && lambda_arch_aws="x86_64"

    if aws lambda get-function --function-name "$LAMBDA_NAME" --region "$AWS_REGION" &>/dev/null; then
        log "updating function code + config..."
        aws lambda update-function-code --function-name "$LAMBDA_NAME" --region "$AWS_REGION" \
            --zip-file "fileb://$build_dir/function.zip" >/dev/null
        aws lambda wait function-updated --function-name "$LAMBDA_NAME" --region "$AWS_REGION"
        aws lambda update-function-configuration --function-name "$LAMBDA_NAME" --region "$AWS_REGION" \
            --timeout "$LAMBDA_TIMEOUT" --memory-size "$LAMBDA_MEMORY" \
            --environment "$(lambda_env_json)" >/dev/null
    else
        log "creating function $LAMBDA_NAME..."
        aws lambda create-function --function-name "$LAMBDA_NAME" --region "$AWS_REGION" \
            --runtime "$LAMBDA_RUNTIME" --architectures "$lambda_arch_aws" \
            --handler bootstrap --role "$role_arn" \
            --timeout "$LAMBDA_TIMEOUT" --memory-size "$LAMBDA_MEMORY" \
            --environment "$(lambda_env_json)" \
            --zip-file "fileb://$build_dir/function.zip" >/dev/null
        aws lambda wait function-active --function-name "$LAMBDA_NAME" --region "$AWS_REGION"
    fi

    # Function URL (public HTTPS). Auth is our Bearer-token layer, so NONE here.
    if ! aws lambda get-function-url-config --function-name "$LAMBDA_NAME" --region "$AWS_REGION" &>/dev/null; then
        aws lambda create-function-url-config --function-name "$LAMBDA_NAME" --region "$AWS_REGION" \
            --auth-type NONE >/dev/null
        aws lambda add-permission --function-name "$LAMBDA_NAME" --region "$AWS_REGION" \
            --statement-id FunctionURLAllowPublicAccess --action lambda:InvokeFunctionUrl \
            --principal "*" --function-url-auth-type NONE >/dev/null 2>&1 || true
    fi
    local url
    url="$(aws lambda get-function-url-config --function-name "$LAMBDA_NAME" --region "$AWS_REGION" \
        --query 'FunctionUrl' --output text)"
    info "Function URL: ${url}"
    info "MCP endpoint:  ${url%/}${MCP_PATH:-/mcp}"
    log "========== Lambda deploy complete =========="
}

_ghcr_token() {
    if [[ -n "${GHCR_TOKEN:-}" ]]; then echo "$GHCR_TOKEN"
    elif [[ -n "${GITHUB_TOKEN:-}" ]]; then echo "$GITHUB_TOKEN"
    elif command -v gh &>/dev/null; then gh auth token 2>/dev/null || true
    fi
}

ghcr_docker_login() {
    local token user
    token="$(_ghcr_token)"; user="${GHCR_USER:-${USER:-token}}"
    [[ -z "$token" ]] && fail "No GHCR token. Set GHCR_TOKEN / GITHUB_TOKEN, or run 'gh auth login'."
    echo "$token" | docker login "$GHCR_REGISTRY" --username "$user" --password-stdin \
        || fail "GHCR docker login failed"
    info "GHCR docker login OK"
}

ghcr_helm_login() {
    local token user
    token="$(_ghcr_token)"; user="${GHCR_USER:-${USER:-token}}"
    [[ -z "$token" ]] && fail "No GHCR token."
    echo "$token" | helm registry login "$GHCR_REGISTRY" --username "$user" --password-stdin \
        || fail "GHCR helm login failed"
    info "GHCR helm login OK"
}

GHCR_PULL_SECRET="${GHCR_PULL_SECRET:-ghcr-pull}"

ensure_pull_secret() {
    local token user
    token="$(_ghcr_token)"; user="${GHCR_USER:-${USER:-token}}"
    [[ -z "$token" ]] && fail "No GHCR token for pull secret."
    kubectl create namespace "$HELM_NAMESPACE" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
    kubectl create secret docker-registry "$GHCR_PULL_SECRET" \
        --namespace "$HELM_NAMESPACE" \
        --docker-server="$GHCR_REGISTRY" \
        --docker-username="$user" \
        --docker-password="$token" \
        --dry-run=client -o yaml | kubectl apply -f - \
        || fail "Failed to create image pull secret"
    info "Image pull secret OK: ${GHCR_PULL_SECRET}"
}

build_docker() {
    log "========== Building backend image (${IMAGE_PLATFORM}) =========="
    ghcr_docker_login
    info "Compiling backend (local check)..."
    cd "$SCRIPT_DIR/backend"
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-w -s" -o /dev/null ./cmd/server \
        || fail "backend compile failed"
    docker build --platform "$IMAGE_PLATFORM" -t "${GHCR_IMAGE}:backend" "$SCRIPT_DIR/backend" \
        || fail "backend build failed"
    docker push "${GHCR_IMAGE}:backend" || fail "backend push failed"
    info "Pushed: ${GHCR_IMAGE}:backend"
}

push_chart() {
    log "========== Packaging and pushing Helm chart =========="
    ghcr_helm_login
    local chart_dir="$SCRIPT_DIR/$HELM_CHART_PATH"
    [[ -d "$chart_dir" ]] || fail "Helm chart directory not found: $chart_dir"
    local version
    version="$(grep '^version:' "$chart_dir/Chart.yaml" | awk '{print $2}')"
    [[ -z "$version" ]] && fail "Could not read version from Chart.yaml"
    local pkg_dir; pkg_dir="$(mktemp -d)"; trap "rm -rf '$pkg_dir' 2>/dev/null || true" EXIT
    helm package "$chart_dir" --destination "$pkg_dir" || fail "helm package failed"
    local pkg_file; pkg_file="$(ls "$pkg_dir"/*.tgz | head -1)"
    helm push "$pkg_file" "oci://${GHCR_REGISTRY}/${GHCR_OWNER}" || fail "helm push failed"
    info "Helm chart pushed: oci://${GHCR_IMAGE}:${version}"
}

deploy_helm() {
    log "========== Deploying Helm chart =========="
    [[ -d "$SCRIPT_DIR/$HELM_CHART_PATH" ]] || fail "Chart dir not found"
    info "Release: $HELM_RELEASE_NAME  Namespace: $HELM_NAMESPACE"
    ensure_pull_secret
    local values_args=()
    if [[ -n "$HELM_VALUES_FILE" ]]; then
        [[ -f "$SCRIPT_DIR/$HELM_VALUES_FILE" ]] || fail "values file not found"
        values_args=(--values "$SCRIPT_DIR/$HELM_VALUES_FILE")
    fi
    helm upgrade --install "$HELM_RELEASE_NAME" "$SCRIPT_DIR/$HELM_CHART_PATH" \
        --namespace "$HELM_NAMESPACE" \
        --create-namespace \
        "${values_args[@]}" \
        --set-string "bedrockSearch.imagePullSecretName=${GHCR_PULL_SECRET}" \
        "$@" \
        || fail "Helm deploy failed"
    log "Helm deploy successful"
    kubectl get all -n "$HELM_NAMESPACE" 2>&1 || true
    cat <<EOF

[deploy] NOTE: the `search` path needs an AgentCore Gateway. If you haven't yet,
run scripts/setup_aws.sh and set bedrockSearch.search.gatewayUrl in the chart.
AWS credentials are provided to the pod via IRSA (bedrockSearch.irsaRoleArn).
EOF
}

COMMAND="${1:-}"
[[ -z "$COMMAND" ]] && { usage >&2; exit 1; }
shift || true
case "$COMMAND" in
    docker) check_deps docker;            build_docker ;;
    chart)  check_deps helm;              push_chart ;;
    all)    check_deps kubectl helm docker; build_docker && push_chart && deploy_helm "$@" ;;
    lambda) check_deps aws go zip;        deploy_lambda ;;
    *)      echo "[deploy] ERROR: Unknown command: $COMMAND" >&2; usage >&2; exit 1 ;;
esac
