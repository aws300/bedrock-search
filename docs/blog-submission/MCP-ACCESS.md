# bedrock-search MCP 接入说明(给 skill / Agent 调用)

本服务已部署在 EKS 集群 **cathyorbit0419** 的 `bedrock-search` 命名空间,以一个标准 MCP
端点对外提供 `search` / `fetch` / `browser` 三个工具。本文档说明如何让 skill / Agent 调用。

> ⚠️ Token 是明文密钥,**不写入本文件 / git**。下面用 `<TOKEN>` 占位,实际值见单独私下渠道
> (或重新生成,见文末)。

## 端点

| 场景 | URL |
|------|-----|
| **集群内**(如当前 box pod、同集群其它 Pod) | `http://bedrock-search.bedrock-search.svc.cluster.local:8080/mcp` |
| 集群外(本地等) | 先 `kubectl port-forward -n bedrock-search svc/bedrock-search 8080:8080`,再用 `http://localhost:8080/mcp` |

- 鉴权:HTTP 头 `Authorization: Bearer <TOKEN>`
- 集群内直连**无需 port-forward**(已验证 box pod 可直接访问 service DNS)。

## 注册为 MCP server(推荐)

skill / Claude Code 把它当 MCP server 注册后,Agent 自动获得 `web_search` / `web_fetch` /
`web_browser` 三个工具(`web_` 前缀来自下面的 server key `web`)。

### 方式一:`claude mcp add`

```bash
claude mcp add --transport http web \
  http://bedrock-search.bedrock-search.svc.cluster.local:8080/mcp \
  --header "Authorization: Bearer <TOKEN>"
# 验证:claude mcp list  → 应显示 web ... ✔ Connected
```

`--scope` 选项:`local`(默认,仅当前目录)/ `user`(当前用户全局)/ `project`(写入项目
`.mcp.json`,随仓库共享)。给 skill 长期使用建议 `--scope user`。

### 方式二:写进 MCP 配置文件(`mcp.json` / `.mcp.json`)

```json
{
  "mcpServers": {
    "web": {
      "type": "http",
      "url": "http://bedrock-search.bedrock-search.svc.cluster.local:8080/mcp",
      "headers": { "Authorization": "Bearer <TOKEN>" }
    }
  }
}
```

> 若 skill 只需搜索 + 读取、不需要有状态浏览器,把 URL 改为
> `...:8080/mcp?browser=off`,即可只暴露 `web_search` / `web_fetch`。

## 工具速查(注册后 Agent 看到的名字带 `web_` 前缀)

| 工具 | 参数 | 返回 |
|------|------|------|
| `web_search` | `query`(必填)、`maxResults`(1–25,默认 10) | `results[]`,每条含 `text` / `url` / `publishedDate` |
| `web_fetch` | `url`(必填) | `{url, title, text}`,动态页已渲染 |
| `web_browser` | `action` + 对应参数(见下) | 视 action 而定 |

`web_browser` 是有状态工具,典型流程:

```
init_session            → 返回 {sessionId}
navigate {sessionId,url}
get_text {sessionId}    → {text}
close {sessionId}       ← 用完务必关闭
```

其它 action:`click` / `type` / `press_key` / `evaluate` / `get_html` / `screenshot` /
`get_cookies` / `set_cookies` / `new_tab` / `switch_tab` / `close_tab` / `list_tabs` /
`network_intercept` / `execute_cdp`。除 `init_session` 外都需带 `sessionId`。

## 直接用自然语言(注册后)

接好后无需特殊操作,直接对 Agent 说,例如:
- 「搜索 2026 年最新的 AI Agent 框架并对比优缺点」→ 自动调 `web_search`
- 「读取 https://example.com/x 这篇文章,三句话总结」→ 自动调 `web_fetch`
- 「打开某站点、登录、截图」→ 自动用 `web_browser`

## 运维备注

- 查看状态:`kubectl get pods -n bedrock-search`
- 日志:`kubectl logs -n bedrock-search deploy/bedrock-search`
- 轮换 Token:`openssl rand -hex 32` 生成新值后
  `helm upgrade ... --set 'bedrockSearch.auth.tokens={<新TOKEN>}'`(或直接改 Secret 并重启 Pod)。
- Gateway(Web Search 用)位于 us-east-1;Browser 工具由 IRSA 角色 `BedrockSearchIRSARole`
  授权访问 AgentCore。
