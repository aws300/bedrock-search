# bedrock-search

Remote **MCP server** wrapping **AWS Bedrock AgentCore** managed tools, exposed
to any MCP client (Claude Code, Cline, other agents) over Streamable HTTP at
**https://bedrock-search.nx.run/mcp**.

- **search** → forwards the query, as-is, to the AgentCore **Web Search Tool**
  (Amazon's own web index + knowledge graph), reached through an AgentCore
  **Gateway** MCP endpoint (SigV4 / `AWS_IAM`).
- **fetch** → retrieves a URL's content via the AgentCore **Browser Tool**: a
  remote headless Chrome driven over **raw CDP** on a SigV4-signed WebSocket.

**No LLM is involved on either path** — both are pure API/CDP, so requests never
consume model tokens.

```
Agent ──MCP (Streamable HTTP, Bearer)──▶ bedrock-search ──┬─ SigV4 MCP ─▶ AgentCore Gateway ─▶ Web Search Tool
  (MCP client)                            (Go backend)     └─ SigV4 WS/CDP ─▶ AgentCore Browser Tool
```

## Why a custom backend (vs. calling AgentCore directly)

- The Web Search Tool is **only** reachable as an MCP tool behind an AgentCore
  Gateway — there's no public `InvokeWebSearch` API. We front it so any MCP
  client can use it with a simple Bearer token.
- The Browser Tool's automation stream is **CDP over a SigV4-signed WebSocket**.
  Go CDP libraries can't inject SigV4 headers on the WS upgrade, so we own the
  dial (`internal/sigv4ws`) and speak CDP ourselves (`internal/cdp`). The browser
  runs remotely in AgentCore — **no Chromium/Node in our image**.

## Layout (backend-only, mirrors kiro-search)

```
backend/    Go service (common-go framework); see backend/README.md for internals
charts/     Deployment + Service + token Secret + HTTPRoute + ServiceAccount (IRSA)
scripts/    deploy.sh, setup_aws.sh (creates the Gateway), mcp.json
.github/    CI: lint, build/publish to GHCR, deploy to EKS
```

## Tool names

The server exposes bare tools `search` / `fetch`. MCP clients prefix the config
key, so with key **`web`** they surface as `web_search` and `web_fetch`.

## Authentication

```
Authorization: Bearer <one-of-the-configured-tokens>
```
Tokens are a list in Helm values (`bedrockSearch.auth.tokens`), rendered into a
Kubernetes Secret and mounted into the backend config. `/healthz` is open. AWS
credentials for AgentCore come from **IRSA** (no AWS secrets in the image).

## One-time AWS setup (search path)

```bash
./scripts/setup_aws.sh        # creates Gateway + web-search target + exec role
# -> prints the gateway MCP URL; put it in charts/values.yaml (search.gatewayUrl)
```

## Deploy

```bash
./scripts/deploy.sh all        # build+push image, push chart, deploy (current kube ctx)
```
CI builds the arm64 image + chart to GHCR on push to `main` and deploys to EKS
cluster `nxdev`.

## Use from another agent (`scripts/mcp.json`)

```json
{
  "mcpServers": {
    "web": {
      "type": "http",
      "url": "https://bedrock-search.nx.run/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```
