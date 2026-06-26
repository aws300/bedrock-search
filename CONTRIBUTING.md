# Contributing to bedrock-search

Thanks for your interest! This guide explains the codebase layout, how each part
works, the coding standards we follow, and — importantly for downstream users —
**where enterprises are expected to customize** (authentication first of all).

bedrock-search is a thin, deterministic MCP adapter in front of AWS Bedrock
AgentCore's managed Web Search and Browser tools. There is **no LLM in the
request path**; the server just authenticates, forwards, and returns results.

---

## 1. Repository structure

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
│   ├── configs/config.yaml  default config (overridden by Helm in cluster)
│   └── Dockerfile
├── aws/lambda/              AWS Lambda entrypoint — reuses backend/pkg/app verbatim
├── charts/                  Helm chart (Deployment, Service, Secret, HTTPRoute, SA)
├── scripts/                 setup_aws.sh, setup_irsa.sh, deploy.sh, mcp.json
├── docs/                    blog and supporting docs
└── .github/workflows/       CI: lint, build/publish image+chart, deploy to EKS
```

### How a request flows

1. An MCP client calls `POST /mcp` with `Authorization: Bearer <token>`.
2. `internal/auth` validates the token (constant-time compare against the list).
3. `internal/mcpserver` routes the MCP `tools/call` to one of three tools:
   - `search` → `internal/gateway` → AgentCore Gateway (SigV4) → Web Search Tool
   - `fetch`  → `internal/browser` → AgentCore Browser Tool (SigV4 WS + CDP)
   - `browser` → `internal/browsertool` → same Browser Tool, but stateful
4. The raw tool result is returned to the client, unmodified.

### One codebase, two deployments

`backend/pkg/app.Build()` constructs the bearer-gated MCP handler from a
`Config`. **Both** entrypoints call it, so they always run identical logic:

- `backend/cmd/server` wraps it in the `common-go` grpcmux server (stateful;
  supports the `browser` tool). This is what the Helm chart deploys.
- `aws/lambda` wraps the same handler with the Lambda Function-URL adapter in
  stateless mode.

When you change tool behavior, change it **once** in `internal/` or `pkg/app`;
both deployments inherit it. Avoid duplicating logic in the two entrypoints.

---

## 2. Build, test, lint

Prereqs: Go (see `backend/go.mod` for the version), `golangci-lint`, and
`helm`/`kubectl` for chart work.

```bash
cd backend
go build ./...          # compile
go test ./...           # unit tests
golangci-lint run ./... # lint (must be clean — see standards below)

# from repo root, for the chart:
helm lint charts/
```

The Lambda module is separate (it has its own `go.mod` with a `replace`
pointing at `../../backend`):

```bash
cd aws/lambda && go build ./...
```

---

## 3. Coding standards

- **Formatting**: `gofmt` / `goimports` clean. CI runs `golangci-lint` with
  `default: all` and a curated disable list in `backend/.golangci.yml`. New code
  must pass `golangci-lint run ./...` with **zero issues**. If you must suppress
  a check, use a narrowly-scoped `//nolint:<linter> // reason` with a real
  reason — don't broaden the global disable list casually.
- **Errors**: wrap with `%w` and context (`fmt.Errorf("dial ws: %w", err)`).
  Use package-level `errors.New(...)` sentinels rather than inline dynamic
  errors (the `err113` linter enforces this).
- **Logging**: use `common-go/log` with an action tag, e.g.
  `log.Action("Search").Info("query=%q", q)`. Never log secrets (tokens, AWS
  credentials, cookies).
- **Context**: pass `context.Context` through; the only intentional exceptions
  are detached cleanup paths (browser-session teardown), which are commented.
- **Tests**: add table-ish unit tests for pure logic (parsing, auth, response
  shaping). Anything that needs live AWS should be a manual/integration check,
  not a unit test that hits the network in CI.
- **Comments**: explain *why*, not *what*. Exported symbols get a doc comment.
- **Dependencies**: keep them minimal; this service deliberately ships no
  Chromium/Node (the browser runs remotely in AgentCore).

### Commit / PR

- Conventional-commit-style subjects are preferred (`feat:`, `fix:`, `docs:`,
  `chore:`, `ci:`).
- A PR should build, pass tests + lint, and `helm lint` if it touches the chart.
- Describe user-visible changes and any new config keys in the PR body.

---

## 4. Where enterprises customize

This project is meant to be forked and adapted. The points below are designed to
be changed; the rest of the code rarely needs to.

### 4.1 Authentication (the most common customization)

By default the MCP endpoint is gated by a **fixed Bearer-token list**
(`internal/auth/bearer.go`), supplied via `bedrockSearch.auth.tokens` in Helm
and rendered into a Kubernetes Secret. This is simple and stateless, but many
enterprises will want something stronger. Recommended approaches:

- **JWT / OIDC validation** — replace `auth.Bearer.Middleware` with a middleware
  that validates a signed JWT against your IdP (Cognito, Okta, Entra ID, …),
  checking `iss`/`aud`/`exp` and optionally scopes/claims. The middleware is a
  standard `func(http.Handler) http.Handler`, so swapping it is localized.
- **mTLS** — terminate client certs at your ingress/gateway and pass an identity
  header the middleware trusts.
- **API gateway in front** — keep the simple token here and put your existing
  API gateway / WAF / rate-limiter in front of `/mcp`.
- **Per-token scoping** — extend `Bearer` to map a token → allowed tools (e.g.
  some tokens get `search` only). The tool set is decided in
  `internal/mcpserver`, so you can gate registration on an identity carried in
  the request context.

Integration point: `backend/pkg/app.Build()` wires
`bearer.Middleware(mcpserver.NewHandler(...))`. Replace the middleware there and
keep the rest intact. **Do not** commit real tokens — `charts/values.yaml` ships
an empty list on purpose; inject at deploy time (`--set`) or via an external
secret manager.

### 4.2 Which tools are exposed

- Globally toggle the stateful `browser` tool with
  `bedrockSearch.browser.enabled` (default `true`).
- Clients can opt out per-connection with `?browser=off` on the MCP URL
  (handled in `internal/mcpserver`).
- To **add** a tool (e.g. another AgentCore connector, or an internal API), add
  an engine under `internal/` and register it in `mcpserver.newBaseServer`.
- To **remove** `fetch`/`search`, drop the corresponding `mcp.AddTool` call.

### 4.3 AWS wiring (regions, IAM, gateway)

- **Region**: Web Search and Browser tools are `us-east-1` today; the `*.region`
  values target them. The service itself can run anywhere.
- **IAM / credentials**: the pod uses **IRSA** (least-privilege role from
  `scripts/setup_irsa.sh` / `scripts/irsa-policy.json`). Adjust the policy if you
  add tools that need more actions. For non-EKS environments, the
  `awsauth` provider uses the default credential chain.
- **Gateway**: `scripts/setup_aws.sh` provisions the AgentCore Gateway + the
  `web-search` connector. You can add domain filtering or other connectors here.

### 4.4 Browser behavior and limits

`internal/browsertool` exposes knobs via config: `maxSessions` (concurrency cap),
`idleTimeoutSec` (reap idle sessions), `sessionTimeoutSec`, `navTimeoutSec`.
Tune these for your traffic. Content extraction logic (text/html selection,
screenshot format) lives in `internal/browsertool/actions.go`.

### 4.5 Packaging & deployment

- **Image registry / chart**: `charts/values.yaml` (`image.repository`) and
  `scripts/deploy.sh` default to a public registry; point them at your own
  registry and re-publish for internal use.
- **Ingress**: the chart's `HTTPRoute` assumes an Envoy Gateway. For a different
  ingress, replace `charts/templates/httproute.yaml`.
- **Resources / replicas / probes**: standard Helm values in `charts/`.

---

## 5. Reporting issues

Open a GitHub issue with: what you expected, what happened, the deployment path
(EKS or Lambda), relevant **non-secret** logs, and the region. Never paste real
Bearer tokens or AWS credentials into an issue.
