# 用 Amazon Bedrock AgentCore 为任意 AI Agent 构建一个「联网搜索 + 网页读取」MCP 服务

> 本文介绍如何把 Amazon Bedrock AgentCore 的托管 **Web Search Tool** 与 **Browser
> Tool** 封装成一个标准的 **MCP(Model Context Protocol)服务**,让 Claude Code、
> Cline、Cursor 以及你自研的任意 Agent,只需配置一个 URL 和一个 Bearer Token,就能
> 获得「实时联网搜索」和「任意网页内容读取」的能力。全流程**不经过任何大模型推理**,
> 因此不消耗模型 token,延迟低、行为确定。配套的开源实现可同时部署到 **Amazon EKS**
> 或 **AWS Lambda**。

## 背景:Agent 的「信息鸿沟」与落地难题

大语言模型的知识停留在训练截止时刻。当用户问「今天的股价」「一小时前刚发布的版本」
时,仅靠模型自身无法给出准确答案。给 Agent 接入联网能力,是绝大多数生产级 Agent 的
刚需。

但自己从零搭建这套能力并不轻松:你需要采购第三方搜索 API、管理 Key 与配额、处理各家
不一致的返回格式、编写正文抽取逻辑(让模型拿到的是干净段落而不是一堆 HTML),还要回答
合规团队那个绕不开的问题——「用户的查询会发到哪里、会被如何留存?」

Amazon Bedrock AgentCore 把其中两块硬骨头变成了**托管能力**:

- **Web Search Tool**:由 Amazon 自建并运营的网页索引(覆盖数百亿文档)+ 知识图谱 +
  面向模型上下文优化的语义片段抽取。查询全程在 AWS 内部完成,**不出 AWS**。
- **Browser Tool**:一个托管的、会话隔离的无头浏览器沙箱,可导航网页、执行 JS、提取
  内容、截图。

不过这两个工具默认是面向「在 Bedrock 生态内编排的 Agent」设计的。如果你想让**外部的、
任意框架的 Agent**(比如本地的 Claude Code)直接用上它们,中间还缺一座「桥」。本文要
构建的 `bedrock-search`,就是这座桥——一个把它们暴露为标准 MCP 工具的轻量服务。

## 方案概览

MCP 已经成为 Agent 与外部工具之间事实上的标准协议。我们把 AgentCore 的能力包装成三个
MCP 工具:

| 工具 | 能力 | 后端 |
|------|------|------|
| `search` | 联网搜索,返回结构化结果 | AgentCore Web Search Tool(经 Gateway) |
| `fetch` | 读取指定 URL 的正文 | AgentCore Browser Tool(CDP) |
| `browser`(可选) | 完整的浏览器自动化 | AgentCore Browser Tool(CDP) |

一个关键的设计取舍:**请求路径上没有任何大模型**。`search` 把查询原样转发、把结果原样
返回;`fetch` 直接驱动浏览器导航并抽取文本。整个服务是一个确定性的「适配器」,因此不
产生模型 token 费用,也没有「模型自由发挥」带来的不确定性。

### 架构

```mermaid
flowchart LR
    A["MCP 客户端<br/>(Claude Code / Cline / 自研 Agent)"]
    subgraph svc["bedrock-search (Go)"]
        B["MCP Server<br/>Streamable HTTP /mcp"]
        S["search 引擎"]
        F["fetch 引擎<br/>(CDP + SigV4 WS)"]
    end
    subgraph aws["Amazon Bedrock AgentCore"]
        GW["AgentCore Gateway<br/>web-search 连接器"]
        WS["Web Search Tool"]
        BT["Browser Tool<br/>(托管无头 Chrome)"]
    end
    A -- "MCP + Bearer Token" --> B
    B --> S -- "SigV4 MCP tools/call" --> GW --> WS
    B --> F -- "SigV4 WebSocket / 原生 CDP" --> BT
```

## 实现中的三个关键技术点

在把上述架构落地为 Go 代码的过程中,有三处值得展开。

### 1. Web Search Tool 只能经由 Gateway 调用

AgentCore 的 Web Search Tool **没有**一个公开的 `InvokeWebSearch` API;它只能作为一个
MCP 工具,挂在 **AgentCore Gateway** 的 `web-search` 连接器后面被调用。因此服务的
`search` 路径,本质是用 **SigV4(`AWS_IAM` 授权)** 对 Gateway 的 MCP 端点发起一次
`tools/call`,再把连接器返回的结果原样透传。这一步用 AWS 凭证签名,**不涉及任何模型**。

### 2. Browser Tool 的自动化流是「SigV4 签名的 WebSocket 上的原生 CDP」

调用 `StartBrowserSession` 后,AgentCore 会返回一个 automation stream 的 `wss://`
地址。它实际上就是一个 **Chrome DevTools Protocol(CDP)** 端点——只是 WebSocket 的
握手需要用 SigV4 签名。这里有个工程上的坑:**主流 Go CDP 库无法在 WS 握手阶段注入自定义
头(SigV4 需要)**。所以本项目自己实现了带 SigV4 签名的 WebSocket 拨号
(`internal/sigv4ws`),并在其上实现了一个精简的 CDP 客户端(`internal/cdp`),直接
`Page.navigate` + `Runtime.evaluate` 抽取正文。

由此带来一个很好的副作用:**浏览器跑在 AgentCore 远端,我们的容器镜像里完全不需要打包
Chromium 或 Node**,镜像因此非常精简。

### 3. 同一份代码,两种部署形态

服务核心(MCP handler + 各引擎)被抽到一个共享包 `backend/pkg/app`,被两个入口复用:

- **长驻服务**(`backend/cmd/server`):跑在 EKS 上,使用有状态的 Streamable HTTP,
  支持需要跨多次调用保持会话的 `browser` 工具。
- **AWS Lambda**(`lambda/main.go`):用 `aws-lambda-go-api-proxy` 适配器把同一个
  handler 暴露在 Function URL 之后,MCP 以**无状态 + JSON 响应**模式运行(每次调用相互
  独立)。`search` 与 `fetch` 天生无状态,非常适合 Lambda。

## 动手部署

下面是在你自己的 AWS 账户上开通的核心步骤(完整命令见仓库 README)。

### 第一步:创建 AgentCore Gateway(供 `search` 使用)

```bash
AWS_REGION=us-east-1 ./scripts/setup_aws.sh
```

脚本会创建 Gateway、执行角色,以及 `web-search` 连接器目标,并打印出 Gateway 的 MCP
URL。把它填进 `charts/values.yaml` 的 `search.gatewayUrl`(或作为 Lambda 的环境变量)。
`fetch` / `browser` 用的 Browser Tool 是内置的 `aws.browser.v1`,无需任何配置。

> 注意:截至本文撰写,Web Search Tool 与 Browser Tool 仅在 **`us-east-1`** 提供,
> 因此相关 region 配置请保持 `us-east-1`,即使服务本身部署在其他区域。

### 第二步:创建最小权限的 IAM 角色(IRSA)

```bash
AWS_REGION=<集群区域> EKS_CLUSTER=<集群名> ./scripts/setup_irsa.sh
```

脚本基于集群的 OIDC Provider,创建一个**仅授予** AgentCore 浏览器会话操作 +
`InvokeGateway` 的角色,并绑定到服务的 Kubernetes ServiceAccount。Pod 因此无需任何静态
AWS 密钥。

### 第三步:部署

部署到 EKS(支持 `browser` 工具):

```bash
GHCR_OWNER=<你的组织> ./scripts/deploy.sh all \
  --set 'bedrockSearch.auth.tokens={你的Token1,你的Token2}'
```

或部署到 Lambda(适合 `search` + `fetch`):

```bash
SEARCH_GATEWAY_URL="https://<gateway-id>.gateway.bedrock-agentcore.us-east-1.amazonaws.com/mcp" \
AUTH_TOKENS="你的Token1,你的Token2" \
AWS_REGION=us-east-1 \
./scripts/deploy.sh lambda
```

### 第四步:在 Agent 中接入并验证

把服务加入任意 MCP 客户端(以 Claude Code 为例):

```bash
claude mcp add --transport http web https://<你的域名>/mcp \
  --header "Authorization: Bearer <你的Token>"
```

用 key `web` 时,工具会以 `web_search` / `web_fetch` 的名字出现。也可以直接 curl 验证:

```bash
curl -sS -X POST "https://<你的域名>/mcp" \
  -H "Authorization: Bearer <你的Token>" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```

## 安全与成本

- **鉴权**:服务用固定的 Bearer Token 列表保护 `/mcp`,Token 通过 Helm values 注入为
  Kubernetes Secret——切勿把真实 Token 提交进代码仓库,建议部署时用 `--set` 注入并定期
  轮换。
- **凭证**:Pod / 函数通过 IRSA 或最小权限执行角色获取 AWS 访问权,镜像中没有长期密钥。
- **数据路径**:Web Search 的查询全程在 AWS 内完成,不发往第三方搜索引擎。
- **成本**:请求路径不经过大模型,因此没有模型 token 费用;你只为底层 AgentCore 的搜索
  与浏览器会话用量付费。`browser` 会话会占用远端浏览器时长,服务内置了空闲回收与并发
  上限来控制开销。

## 小结

借助 Amazon Bedrock AgentCore 的托管 Web Search Tool 与 Browser Tool,我们用一份精简的
Go 代码,就为任意 MCP 兼容的 Agent 提供了「实时搜索 + 网页读取 + 浏览器自动化」三种
能力,并且:

- **零模型 token**——纯 API / CDP,确定性强、延迟低;
- **凭证不出 AWS**、最小权限、镜像无密钥;
- **一份代码、两种形态**——既能常驻 EKS,也能以 Lambda 无服务器方式运行。

完整源码、Helm Chart、部署脚本与架构细节都在开源仓库中,欢迎在你自己的 AWS 账户上一键
开通,并按需扩展更多 AgentCore 工具。

---

*本文配套开源实现包含完整的 Helm Chart、Lambda 适配与一键部署脚本。文中涉及的区域可用性、
API 形态请以 AWS 官方文档为准。*
