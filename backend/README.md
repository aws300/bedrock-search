# bedrock-search backend

Go service exposing two MCP tools over Streamable HTTP at `/mcp`, gated by a
fixed Bearer-token list. Built on the `common-go` framework (`config` + `log` +
`grpcmux`); the MCP handler is mounted at `/mcp`.

Both tools are **pure API/CDP — no LLM is involved**, so requests never consume
model tokens.

## Tools

- **search** → forwards the query, as-is, to the AWS Bedrock AgentCore **Web
  Search Tool**. The tool is only reachable as an MCP tool behind an AgentCore
  **Gateway**; we call the gateway's MCP `tools/call` over HTTP, SigV4-signed
  (`AWS_IAM` authorizer). The connector's result is returned verbatim.
- **fetch** → retrieves a URL's content via the AgentCore **Browser Tool**. We
  `StartBrowserSession`, open the returned automation WebSocket (signed with
  SigV4 on the upgrade), speak **raw Chrome DevTools Protocol** to create a page,
  navigate, and extract `document.body.innerText` (+ title, optional HTML), then
  stop the session.

Tool names are bare (`search`/`fetch`); MCP clients prefix the config key, so
with key `web` they surface as `web_search` / `web_fetch`.

## Packages

- `internal/awsauth` — AWS credential provider (default chain → IRSA in-cluster).
- `internal/sigv4ws` — SigV4-signed WebSocket dialer (gobwas/ws). Required
  because Go CDP libraries can't inject custom headers on the WS upgrade.
- `internal/cdp` — minimal CDP client over the signed WS (no third-party CDP dep).
- `internal/browser` — fetch engine: session lifecycle, concurrency cap, retry,
  text extraction.
- `internal/gateway` — search forwarder: SigV4 MCP `tools/call` to the gateway.
- `internal/mcpserver` — registers `search`/`fetch` on the Go MCP SDK.
- `internal/auth` — fixed Bearer-token-list middleware.
- `cmd/server` — wires config → engines → MCP handler → grpcmux.

## Config (`configs/config.yaml`)

```yaml
apis: { httpAddr: ":8080", metricsAddr: ":9090" }
mcpPath: "/mcp"
search:
  gatewayUrl: "https://<gw-id>.gateway.bedrock-agentcore.us-east-1.amazonaws.com/mcp"
  region: "us-east-1"
fetch:
  region: "us-east-1"
  maxConcurrent: 3
  sessionTimeoutSec: 120
  settleSeconds: 4
  maxRetries: 1
auth:
  tokens: ["..."]   # empty => open (dev only)
```

## Run locally

```bash
# requires AWS creds in env (the live default chain) + the gateway created via
# ../scripts/setup_aws.sh
# run from the backend dir so the server finds ./configs/config.yaml
go build -o ./bedrock-search ./cmd/server
./bedrock-search
go test ./...
```

## One-time AWS setup

`../scripts/setup_aws.sh` creates the AgentCore Gateway, its execution role, and
the `web-search` connector target, and prints the gateway MCP URL to put in
`search.gatewayUrl`. The Browser Tool needs no setup (uses `aws.browser.v1`).
