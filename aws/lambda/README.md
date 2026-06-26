# bedrock-search on AWS Lambda

Runs the **exact same Go code** as the server, on Lambda, behind a Lambda
Function URL. Achieved by reusing `backend/pkg/app` (the shared MCP-handler
builder) — this directory only adds the Lambda adapter.

```
lambda/main.go ──> backend/pkg/app.Build() ──> same search / fetch / browser tools
   (httpadapter.NewV2 + lambda.Start)            (mcpserver + gateway + browser)
```

## How the code is shared

`backend/pkg/app` builds the bearer-gated MCP `http.Handler` from a `Config`.
Both entrypoints call it:

- `backend/cmd/server` — wraps it in common-go grpcmux (long-running, stateful).
- `lambda/main.go` — wraps it with `aws-lambda-go-api-proxy/httpadapter.NewV2`
  and `lambda.Start`, in **Stateless + JSON-response** MCP mode (required: each
  Lambda invocation is independent, no SSE, no session retention).

Config comes from environment variables (no config.yaml mount):

| Env | Meaning |
|-----|---------|
| `SEARCH_GATEWAY_URL` | AgentCore gateway MCP endpoint (required) |
| `SEARCH_REGION` / `FETCH_REGION` | default us-east-1 |
| `AUTH_TOKENS` | comma-separated bearer tokens |
| `BROWSER_ENABLED` | `true`/`false` (default false — see caveat) |
| `MCP_PATH` | default `/mcp` |

## Stateless caveat

`search` and `fetch` are inherently stateless → ideal for Lambda. The `browser`
tool keeps multi-call sessions in memory, which do **not** survive across Lambda
invocations (different/cold containers). It is therefore **off by default** here;
enable only for single-call use or if you accept best-effort behavior.

## Build & deploy

```bash
# from the project root:
SEARCH_GATEWAY_URL="https://<gw-id>.gateway.bedrock-agentcore.us-east-1.amazonaws.com/mcp" \
AUTH_TOKENS="tok1,tok2" \
AWS_REGION=us-west-2 \
./scripts/deploy.sh lambda
```

`deploy.sh lambda` cross-compiles `provided.al2023`/arm64, zips a `bootstrap`,
creates/updates the function + a least-privilege execution role
(`BedrockSearchLambdaRole`: AgentCore browser + InvokeGateway + logs), and
configures a Function URL.

## Invoking

If your org allows public Lambda Function URLs, the printed URL serves MCP at
`<url>/mcp` with `Authorization: Bearer <token>`:

```bash
curl -X POST "<function-url>/mcp" \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```

> NOTE: in this account an Organization SCP blocks anonymous Function URLs (even
> valid SigV4/IAM returns 403 AccessDeniedException). The function itself is
> verified working via direct invoke (`aws lambda invoke`): initialize + search
> + fetch all return 200. To expose a public HTTPS endpoint, front the function
> with an API Gateway HTTP API (payload v2.0; no code change), or lift the SCP.
