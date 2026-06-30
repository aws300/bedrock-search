# Give Your Agent Web Search and Web Browsing in Minutes with AWS AgentCore

A large language model's knowledge is frozen at its training cutoff — it can't answer "today's news" or "the version released an hour ago." This article shows you how to use the managed capabilities of **Amazon Bedrock AgentCore** to give any agent that speaks **MCP (Model Context Protocol)** — Claude Code, Cline, OpenCode, or your own agent — two capabilities:

- **Web search**: structured, cited, real-time results powered by Amazon's web index plus a knowledge graph;
- **Web browsing**: read the main content of any URL with a managed headless browser, and even perform automated interactions.

The whole service is exposed behind a single standard MCP endpoint — **deployment takes two steps, and client integration takes only a few lines of config**.

### Background and enterprise pain points

Adding web access to a single agent isn't hard — calling a search API from a script and spinning up a Chrome instance seems to work. The real challenge appears once you **roll agents out at scale inside an enterprise** — dozens to hundreds of agents firing thousands of concurrent search and scraping requests at once, where the technical debt of a do-it-yourself solution erupts all at once:

- **The operational nightmare of self-hosted headless Chrome**: browser processes eat memory, crash, hang, and get blocked by anti-bot defenses; you have to build process pools, health checks, crash restarts, concurrency throttling, image security updates… each one a long-term investment, and all prone to cascading failure under high concurrency.
- **The fragility of third-party search APIs**: quotas, rate limits, billing, inconsistent response formats across vendors, and the constant risk of changes or shutdowns — plus queries leak outside, triggering compliance review.
- **The elasticity-versus-cost dilemma**: reserve a fleet of always-on browser instances to handle peaks and you burn money during quiet periods; don't reserve them and the peaks knock you over.

**AWS Bedrock AgentCore cures these problems with a managed + serverless approach:**

- **Serverless elasticity**: search and browser sessions are provisioned on demand and scale automatically by AWS. From one request to large-scale concurrency, you never pre-provision or operate any browser/search cluster, and you don't pay for idle instances during quiet periods. (Note: a single Browser resource has a default cap on concurrent sessions; very high concurrency requires splitting across multiple Browser resources or requesting a quota increase — see the official Service Quotas.)
- **Higher stability**: session isolation (each session runs in its own microVM) and automatic reclamation on expiry are handled by the platform; search is Amazon's own managed engine, not dependent on a third-party relay that can change at any time. Its stability under concurrency at scale far exceeds a self-built solution.
- **Managed capabilities that aid compliance**: session isolation, AWS CloudTrail auditing (recording control-plane API calls), and queries that never leave AWS significantly reduce the security and compliance review burden. But under the AWS shared-responsibility model, IAM configuration, data governance, and retention policies remain your responsibility — these capabilities *aid* compliance rather than *automatically satisfy* it.

In one sentence: **it turns the toy script of "getting one agent online" into the production-grade infrastructure of "getting the whole company's agents reliably online."**

---

## 1. See the end result first

Assume the service is already deployed at `https://your-host.example.com/mcp` (the next section gives the deployment commands). Your agent integrates with it using just a snippet of config.

### Integrate in your MCP client

Add the following to your client's MCP config file (for example, `mcp.json`):

```json
{
  "mcpServers": {
    "web": {
      "type": "http",
      "url": "https://your-host.example.com/mcp",
      "headers": {
        "Authorization": "Bearer YOUR_TOKEN"
      }
    }
  }
}
```

If you use Claude Code, a single command adds it:

```bash
claude mcp add --transport http web https://your-host.example.com/mcp \
  --header "Authorization: Bearer YOUR_TOKEN"
```

Once connected, the agent gains the following tool capabilities:

| Tool | Function | Typical scenarios |
|------|------|---------|
| **`web_search`** | Web search returning structured, cited, real-time results | Latest news, market data, competitor moves, fact-checking |
| **`web_fetch`** | Read the main content of a given URL (dynamic pages auto-rendered) | Closely read an article, doc, or product page |
| **`web_browser`** (optional) | Full browser automation | Flows needing clicks, form fills, login, multi-tab, screenshots |

`web_browser` is a **stateful browser-operation tool** whose actions cover a complete browsing flow:

- **Session management**: `init_session` (open a session), `close` (close a session)
- **Page navigation**: `navigate` (open a URL), `refresh`, `back` / `forward`
- **Element interaction**: `click`, `type`, `press_key`, `evaluate` (run a script)
- **Content extraction**: `get_text` (main content), `get_html`, `screenshot`, `get_cookies`
- **Advanced**: `set_cookies`, `new_tab` / `switch_tab` / `close_tab` / `list_tabs` (multi-tab), `network_intercept`, `execute_cdp` (low-level browser-protocol passthrough)

> By default only the two stateless tools `web_search` and `web_fetch` are enabled — already enough for the vast majority of "search + read" needs; enable `web_browser` when you need complex web interactions.

### Just talk to your agent

After connecting, no extra steps are needed — simply ask in natural language. For example:

> **Prompt:** "Search for the latest AI agent frameworks in 2026 and compare their pros and cons."

The agent automatically calls `web_search` to fetch real-time results and summarize. Another example:

> **Prompt:** "Read this article https://example.com/blog/whats-new and summarize the key points in three sentences."

The agent calls `web_fetch` to grab the page's main content and summarize. Or:

> **Prompt:** "First search for the latest progress on the Kubernetes Gateway API, then open the official docs page to confirm the stable features in v1.5."

This "search + read" combination is exactly what lets the agent give cited, verifiable answers.

It's that simple — **on the reader's side you only configure one URL and one token**. The next section tells you how to deploy this service.

---

## 2. Deploy to your own AWS in two steps

Prerequisite: you already have an **Amazon Elastic Kubernetes Service (Amazon EKS) cluster** with an ingress gateway installed.
> Note: the ingress routing in this article is based on Envoy Gateway; if you use a different ingress, swap the routing resource accordingly.

Every command in this section can be copied and run directly, **with no dependency on any local code or files**.

> **Version requirement**: the AgentCore Web Search Tool and the Gateway `connector` target type became GA in June 2026. Upgrade your AWS CLI / boto3 to a version released after that date; older versions (such as aws-cli 2.34.x) ship a local service model that doesn't yet include the `connector` type and will fail parameter validation when creating the target. Run `aws --version` first and upgrade.

### Step 1: Initialize AgentCore and permissions with the AWS CLI

**1) Create an AgentCore Gateway and attach the managed Web Search Tool.** Web search is exposed through an AgentCore Gateway; web browsing uses the built-in browser and needs no creation.

> **Region note**: the Web Search Tool is currently available only in `us-east-1`, so the Gateway and the Web Search target must be created in `us-east-1` (the default in the commands below is correct). The Browser Tool is available in more regions (across several AgentCore regions); for simplicity this article keeps everything in `us-east-1`.

```bash
REGION=us-east-1
ACCOUNT=$(aws sts get-caller-identity --query Account --output text)

# 1. Create the Gateway execution role (assumed by AgentCore to invoke the managed connector)
aws iam create-role --role-name BedrockSearchGatewayRole \
  --assume-role-policy-document '{
    "Version":"2012-10-17",
    "Statement":[{"Effect":"Allow",
      "Principal":{"Service":"bedrock-agentcore.amazonaws.com"},
      "Action":"sts:AssumeRole"}]}'

aws iam put-role-policy --role-name BedrockSearchGatewayRole \
  --policy-name websearch --policy-document "{
    \"Version\":\"2012-10-17\",
    \"Statement\":[
      {\"Effect\":\"Allow\",\"Action\":\"bedrock-agentcore:InvokeGateway\",
       \"Resource\":\"arn:aws:bedrock-agentcore:${REGION}:${ACCOUNT}:gateway/*\"},
      {\"Effect\":\"Allow\",\"Action\":\"bedrock-agentcore:InvokeWebSearch\",
       \"Resource\":\"arn:aws:bedrock-agentcore:${REGION}:aws:tool/web-search.v1\"}]}"

# 2. Create an MCP-protocol, IAM-authorized Gateway
GW_ID=$(aws bedrock-agentcore-control create-gateway \
  --region "$REGION" --name bedrock-search-gw \
  --role-arn "arn:aws:iam::${ACCOUNT}:role/BedrockSearchGatewayRole" \
  --protocol-type MCP --authorizer-type AWS_IAM \
  --query 'gatewayId' --output text)

# 3. Attach the managed web-search connector to the Gateway
aws bedrock-agentcore-control create-gateway-target \
  --region "$REGION" --gateway-identifier "$GW_ID" --name web-search \
  --target-configuration '{"mcp":{"connector":{"source":{"connectorId":"web-search"},
    "configurations":[{"name":"WebSearch","parameterValues":{}}]}}}' \
  --credential-provider-configurations '[{"credentialProviderType":"GATEWAY_IAM_ROLE"}]'

# Note the Gateway's MCP URL (needed at deploy time)
aws bedrock-agentcore-control get-gateway --region "$REGION" \
  --gateway-identifier "$GW_ID" --query 'gatewayUrl' --output text
```

**2) Create an IRSA (IAM Roles for Service Accounts) role so the Amazon EKS Pod accesses AgentCore with least privilege.** The commands below use the cluster's OIDC provider to bind the role to the service's ServiceAccount, **using only the AWS CLI, with no files introduced**:

```bash
CLUSTER=<your-EKS-cluster-name>; CLUSTER_REGION=<cluster-region>; GW_REGION=us-east-1
ACCOUNT=$(aws sts get-caller-identity --query Account --output text)
OIDC=$(aws eks describe-cluster --name "$CLUSTER" --region "$CLUSTER_REGION" \
  --query 'cluster.identity.oidc.issuer' --output text | sed 's~https://~~')

# Trust policy: only the same-named ServiceAccount in the bedrock-search namespace may assume this role
aws iam create-role --role-name BedrockSearchIRSARole \
  --assume-role-policy-document "{
    \"Version\":\"2012-10-17\",
    \"Statement\":[{\"Effect\":\"Allow\",
      \"Principal\":{\"Federated\":\"arn:aws:iam::${ACCOUNT}:oidc-provider/${OIDC}\"},
      \"Action\":\"sts:AssumeRoleWithWebIdentity\",
      \"Condition\":{\"StringEquals\":{
        \"${OIDC}:aud\":\"sts.amazonaws.com\",
        \"${OIDC}:sub\":\"system:serviceaccount:bedrock-search:bedrock-search\"}}}]}"

# Permissions: browser sessions + invoking the Gateway only
aws iam put-role-policy --role-name BedrockSearchIRSARole \
  --policy-name bedrock-search --policy-document "{
    \"Version\":\"2012-10-17\",
    \"Statement\":[
      {\"Effect\":\"Allow\",\"Action\":[
        \"bedrock-agentcore:StartBrowserSession\",\"bedrock-agentcore:StopBrowserSession\",
        \"bedrock-agentcore:GetBrowserSession\",\"bedrock-agentcore:ListBrowserSessions\",
        \"bedrock-agentcore:UpdateBrowserStream\",
        \"bedrock-agentcore:ConnectBrowserAutomationStream\",
        \"bedrock-agentcore:ConnectBrowserLiveViewStream\"],\"Resource\":\"*\"},
      {\"Effect\":\"Allow\",\"Action\":\"bedrock-agentcore:InvokeGateway\",
       \"Resource\":\"arn:aws:bedrock-agentcore:${GW_REGION}:${ACCOUNT}:gateway/*\"}]}"

echo "IRSA role: arn:aws:iam::${ACCOUNT}:role/BedrockSearchIRSARole"
```

### Step 2: One-command deploy to EKS with Helm

The service's Helm chart is publicly published and anyone can install it directly, **with no need to clone any repository**. Fill in the Gateway URL and IRSA role ARN from the two steps above, plus your own access token:

```bash
helm install bedrock-search oci://ghcr.io/aws300/bedrock-search \
  --version 0.2.0 \
  --namespace bedrock-search --create-namespace \
  --set-string bedrockSearch.host=your-host.example.com \
  --set-string bedrockSearch.search.gatewayUrl="<the Gateway MCP URL from above>" \
  --set-string bedrockSearch.irsaRoleArn="arn:aws:iam::<account-id>:role/BedrockSearchIRSARole" \
  --set bedrockSearch.browser.enabled=true \
  --set 'bedrockSearch.auth.tokens={YOUR_TOKEN}'
```

After deployment, the service provides its MCP endpoint at `https://your-host.example.com/mcp`. Put that URL and token into your client config (see the integration example at the top of this article), and your agent gains web search and web browsing.

> The command above enables the `browser` automation tool (on by default). If a particular MCP client doesn't need it, just change the integration URL to `https://your-host.example.com/mcp?browser=off` to hide `browser` for that client alone and keep only `web_search` and `web_fetch` — no server-side change needed.

> Generate a strong token: `openssl rand -hex 32`. Do not use the example value.
>
> The Helm chart and container image are publicly published (`oci://ghcr.io/aws300/bedrock-search`); anyone can `helm install` them anonymously without cloning any repository. Enterprises can customize on top of this (adjusting the auth method, resource sizing, adding/removing tools, etc.) and then push to their own image registry and chart repository before deploying.

---

## 3. Why use AWS AgentCore's managed tools

Many web-access solutions are just thin wrappers over a third-party search engine. AgentCore's two managed tools are architecturally different.

### The Web Search Tool: Amazon's own web search engine

```mermaid
flowchart LR
    A["Your Agent"] -->|MCP| GW["AgentCore Gateway"]
    GW --> WS["Web Search Tool"]
    WS --> IDX["Amazon web index<br/>(tens of billions of pages)"]
    WS --> KG["Knowledge graph"]
    WS --> EX["Semantic snippet extraction"]
```

Its advantages show in four areas:

- **Broad coverage**: Amazon's own web search engine spans tens of billions of pages, hitting long-tail questions too — not just the most popular pages.
- **Continuously updated, fresh enough**: the index refreshes continuously; new content is reflected within minutes. Ask "what happened today" and you get today's events.
- **Knowledge graph for grounded facts**: for factual questions like "who holds a position" or "when was a company founded," the knowledge graph gives high-confidence answers, reducing the fact drift that comes from a model stitching together page snippets alone.
- **Semantic extraction built for model context**: it returns query-relevant semantic snippets rather than whole HTML pages — higher information density per token and more precise citations.

In addition, **queries are processed entirely within AWS** and are not sent to a third-party search engine — a key advantage for teams with data-egress compliance requirements.

### The Browser Tool: a managed, isolated browser sandbox

```mermaid
flowchart LR
    A["Your Agent"] -->|MCP| SVC["MCP service"]
    SVC --> BT["AgentCore Browser Tool"]
    BT --> CH["Managed headless Chrome<br/>(session isolation / auto-reclaim)"]
    CH --> WEB["Target page<br/>(incl. JS dynamic rendering)"]
```

A pure search tool can only give a page summary; **reading the full main content of a specific URL requires a real browser**. Advantages of the AgentCore Browser Tool:

- **Managed, zero ops**: no need to maintain your own browser cluster; sessions are managed by AWS and auto-reclaimed.
- **Session isolation, observable**: each session runs in an isolated, containerized environment with CloudTrail auditing and session-replay capabilities.
- **Handles dynamic pages**: a real Chrome engine can execute JavaScript and read modern pages that require rendering, not just static HTML.

Combine the two and the agent gains a complete loop of "search with Amazon's engine first, then read closely with a real browser."

---

## 4. Cost

The cost structure of this solution is clear:

- **The tool calls themselves consume no extra LLM tokens**: searching and reading a page are **actions** that call AgentCore directly, with no extra LLM inference on the request path. But note: the agent's decision of "whether to search, which page to read" is usually still driven by model inference; and once search results and page content flow back into the conversation context, they are billed as input tokens by the model as usual (often the bulk of tokens in web-browsing scenarios).
- **Usage-based billing**: Web Search is billed per number of queries; the Browser Tool is billed by **active resource consumption** (vCPU-hours + memory GB-hours, billed per second, with idle and I/O-wait time free), rather than by a session's wall-clock hold time. The service has built-in idle reclamation and a concurrency cap for browser sessions, preventing forgotten sessions from continuing to consume resources.
- **Lightweight infrastructure**: the service itself is a stateless adapter layer with a tiny footprint on EKS (default request roughly 0.1 vCPU / 128Mi).

Actual costs follow official AWS pricing; during testing, use AWS Cost Explorer to observe AgentCore's real usage.

---

## 5. Summary

With Amazon Bedrock AgentCore's managed Web Search and Browser tools, we gave any agent real-time web search and web browsing through a single standard MCP endpoint — and:

- **Integration is minimal** — the client needs just one URL plus one token;
- **Deployment is minimal** — AWS CLI initialization plus a single `helm install` to go live;
- **Data stays inside AWS, results are more accurate, and no extra model tokens are consumed.**

Whether you're building a customer-service agent, a research assistant, or a competitor-monitoring tool, this is a low-barrier, quick-to-land way to add web access. Try it now in your own AWS account.

---

## References

- [Amazon Bedrock AgentCore product page](https://aws.amazon.com/bedrock/agentcore/)
- [Amazon Bedrock AgentCore developer documentation](https://docs.aws.amazon.com/bedrock-agentcore/)
- [Model Context Protocol (MCP) specification](https://modelcontextprotocol.io/)
- [Amazon EKS User Guide: IAM Roles for Service Accounts (IRSA)](https://docs.aws.amazon.com/eks/latest/userguide/iam-roles-for-service-accounts.html)

---

*Region availability and API shapes mentioned in this article are subject to the official AWS documentation.*
