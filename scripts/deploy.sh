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

GHCR_OWNER="${GHCR_OWNER:-aws300}"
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
  all       docker + chart + deploy

GHCR auth (any one): GHCR_TOKEN, GITHUB_TOKEN, or 'gh auth token'.
Env: GHCR_OWNER (default aws300), IMAGE_PLATFORM (default linux/arm64),
     HELM_RELEASE_NAME (app), HELM_NAMESPACE (bedrock-search), HELM_VALUES_FILE.
EOF
}

check_deps() {
    local missing=()
    for cmd in kubectl helm docker; do
        command -v "$cmd" &>/dev/null || missing+=("$cmd")
    done
    [[ ${#missing[@]} -gt 0 ]] && fail "Missing tools: ${missing[*]}"
    info "Dependencies OK: kubectl / helm / docker"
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
check_deps
case "$COMMAND" in
    docker) build_docker ;;
    chart)  push_chart ;;
    all)    build_docker && push_chart && deploy_helm "$@" ;;
    *)      echo "[deploy] ERROR: Unknown command: $COMMAND" >&2; usage >&2; exit 1 ;;
esac
