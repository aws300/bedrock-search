# bedrock-search backend — remote MCP server wrapping AWS Bedrock AgentCore
# Web Search Tool (search) + Browser Tool (fetch).
#
# Much slimmer than a browser-bundling image: the headless browser runs REMOTELY
# in AgentCore, driven over CDP on a SigV4-signed WebSocket. No Chromium / Node
# ship here — just the static Go binary. AWS credentials come from IRSA at
# runtime (no secrets baked in).

# ---- stage 1: build Go binary --------------------------------------------
FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
        -o /out/bedrock-search ./cmd/server

# ---- stage 2: runtime ------------------------------------------------------
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*

# Create user 'core' (UID/GID 1000), matching the platform convention.
RUN groupadd -g 1000 core \
    && useradd -m -u 1000 -g 1000 -s /bin/bash core

RUN mkdir -p /home/core/app/configs \
    && chown -R core:core /home/core/app

COPY --from=build /out/bedrock-search /home/core/app/bedrock-search
COPY entrypoint.sh /home/core/app/entrypoint.sh
COPY configs/ /home/core/app/configs/
RUN chmod +x /home/core/app/bedrock-search /home/core/app/entrypoint.sh \
    && chown -R core:core /home/core/app

USER core
WORKDIR /home/core/app

ENV APP_DIR=/home/core/app \
    SERVER_BIN=/home/core/app/bedrock-search

EXPOSE 8080 9090

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD curl -fsS http://localhost:8080/healthz || exit 1

ENTRYPOINT ["/home/core/app/entrypoint.sh"]
