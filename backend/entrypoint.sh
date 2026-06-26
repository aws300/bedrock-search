#!/usr/bin/env bash
# entrypoint.sh — start the bedrock-search server.
#
# There is no interactive login gate: AWS credentials are provided by IRSA (the
# pod's ServiceAccount IAM role), so the server can start immediately.
set -euo pipefail

APP_DIR="${APP_DIR:-/home/core/app}"
SERVER_BIN="${SERVER_BIN:-$APP_DIR/bedrock-search}"

cd "$APP_DIR"
echo "[entrypoint] starting bedrock-search"
exec "$SERVER_BIN"
