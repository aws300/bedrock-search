#!/usr/bin/env bash
# entrypoint.sh — start the bedrock-search server.
#
# Unlike kiro-search there is no interactive login gate: AWS credentials are
# provided by IRSA (the pod's ServiceAccount IAM role), so the server can start
# immediately. We optionally wait briefly for credentials to be resolvable.
set -euo pipefail

APP_DIR="${APP_DIR:-/home/core/app}"
SERVER_BIN="${SERVER_BIN:-$APP_DIR/bedrock-search}"

cd "$APP_DIR"
echo "[entrypoint] starting bedrock-search"
exec "$SERVER_BIN"
