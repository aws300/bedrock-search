# Contributing to bedrock-search

bedrock-search is a thin, deterministic MCP adapter in front of AWS Bedrock
AgentCore's managed Web Search and Browser tools. There is **no LLM in the
request path** — the server just authenticates, forwards, and returns results.

This guide covers the codebase layout and, importantly, **where enterprises are
expected to customize** (authentication first of all).

> Standard Go workflow applies: `go build ./...`, `go test ./...`, and
> `golangci-lint run ./...` (config in `backend/.golangci.yml`); `helm lint
> charts/` for chart changes. Keep lint clean.

---

## Repository structure

```
bedrock-search/
├── backend/                 Go service (the MCP server)
│   ├── cmd/server/          long-running server entrypoint (EKS)
│   ├── pkg/app/             SHARED handler builder — single source of truth
│   ├── internal/
│   │   ├── mcpserver/       MCP tool registration + Streamable-HTTP handler
│   │   ├── auth/            Bearer-token middleware  ← common customization point
│   │   ├── gateway/         `search` engine: SigV4 MCP call to AgentCore Gateway
│   │   ├── browser/         `fetch` engine: one-shot page fetch over CDP
│   │   ├── browsertool/     `browser` tool: stateful, multi-action automation
│   │   ├── cdp/             minimal Chrome DevTools Protocol client
│   │   ├── sigv4ws/         SigV4-signed WebSocket dialer (for the CDP stream)
│   │   └── awsauth/         AWS credential provider (default chain / IRSA)
│   └── configs/config.yaml  default config (overridden by Helm in cluster)
├── aws/lambda/              AWS Lambda entrypoint — reuses backend/pkg/app verbatim
├── charts/                  Helm chart (Deployment, Service, Secret, HTTPRoute, SA)
├── scripts/                 setup_aws.sh, setup_irsa.sh, deploy.sh, mcp.json
└── docs/                    blog and supporting docs
```

### How a request flows

1. An MCP client calls `POST /mcp` with `Authorization: Bearer <token>`.
2. `internal/auth` validates the token.
3. `internal/mcpserver` routes the MCP `tools/call` to one of three tools:
   - `search` → `internal/gateway` → AgentCore Gateway (SigV4) → Web Search Tool
   - `fetch`  → `internal/browser` → AgentCore Browser Tool (SigV4 WS + CDP)
   - `browser` → `internal/browsertool` → same Browser Tool, but stateful
4. The raw tool result is returned to the client, unmodified.

### One codebase, two deployments

`backend/pkg/app.Build()` constructs the bearer-gated MCP handler from a
`Config`. **Both** entrypoints call it, so they always run identical logic:
`cmd/server` (the Helm-deployed EKS service, stateful) and `aws/lambda` (the
stateless Function-URL adapter). Change tool behavior **once** in `internal/` or
`pkg/app`; both inherit it — don't duplicate logic across entrypoints.

---

## Where enterprises customize

This project is meant to be forked and adapted. The points below are designed to
be changed; the rest of the code rarely needs to.

### Authentication (the most common customization)

By default the MCP endpoint is gated by a **fixed Bearer-token list**
(`internal/auth/bearer.go`), supplied via `bedrockSearch.auth.tokens` in Helm
and rendered into a Kubernetes Secret. Simple and stateless, but many
enterprises will want something stronger:

- **JWT / OIDC validation** — replace `auth.Bearer.Middleware` with a middleware
  that validates a signed JWT against your IdP (Cognito, Okta, Entra ID, …),
  checking `iss`/`aud`/`exp` and optionally scopes/claims.
- **mTLS** — terminate client certs at your ingress and trust an identity header.
- **API gateway in front** — keep the simple token here and put your existing
  API gateway / WAF / rate-limiter ahead of `/mcp`.
- **Per-token scoping** — extend `Bearer` to map a token → allowed tools.

Integration point: `backend/pkg/app.Build()` wires
`bearer.Middleware(mcpserver.NewHandler(...))`. The middleware is a standard
`func(http.Handler) http.Handler`, so swap it there and keep the rest intact.
**Do not commit real tokens** — `charts/values.yaml` ships an empty list on
purpose; inject at deploy time (`--set`) or via an external secret manager.

### Which tools are exposed

- Globally toggle the stateful `browser` tool with
  `bedrockSearch.browser.enabled` (default `true`).
- Clients can opt out per-connection with `?browser=off` on the MCP URL.
- **Add** a tool: add an engine under `internal/` and register it in
  `mcpserver.newBaseServer`. **Remove** one: drop its `mcp.AddTool` call.

### AWS wiring (regions, IAM, gateway)

- **Region**: Web Search and Browser tools are `us-east-1` today; the `*.region`
  values target them. The service itself can run anywhere.
- **IAM / credentials**: the pod uses **IRSA** (least-privilege role from
  `scripts/setup_irsa.sh` + `scripts/irsa-policy.json`). Extend the policy if you
  add tools that need more actions. Off-EKS, `awsauth` uses the default chain.
- **Gateway**: `scripts/setup_aws.sh` provisions the AgentCore Gateway and the
  `web-search` connector (where you'd add domain filtering or more connectors).

### Browser behavior, packaging, ingress

- Browser limits via config: `maxSessions`, `idleTimeoutSec`,
  `sessionTimeoutSec`, `navTimeoutSec`. Extraction logic lives in
  `internal/browsertool/actions.go`.
- Point `image.repository` (in `charts/values.yaml`) and `scripts/deploy.sh` at
  your own registry for internal use.
- The chart's `HTTPRoute` assumes an Envoy Gateway; replace
  `charts/templates/httproute.yaml` for a different ingress.

---

## Reporting issues

Open a GitHub issue with: what you expected, what happened, the deployment path
(EKS or Lambda), relevant **non-secret** logs, and the region. Never paste real
Bearer tokens or AWS credentials.
