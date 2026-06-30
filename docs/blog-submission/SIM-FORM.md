# SIM 提交表单填写内容

直接复制到 SIM 各字段。中英两版（双语博客）。

---

## Authors / 作者顺序

1. **Nash Li**
2. **Cathy Huang**

---

## Blog Title *

**中文：**
> 利用 Amazon Bedrock AgentCore 快速为您的 Agent 接入联网搜索和网页浏览

**English:**
> Add web search and browsing to your agents with Amazon Bedrock AgentCore

---

## Abstract *
> （规范：利于 SEO,**勿与标题相同**）

**中文：**
> 用 Amazon Bedrock AgentCore 的托管 Web Search 与 Browser 工具，通过一个标准 MCP 端点，为任意支持 MCP 的 Agent（Claude Code、Cline 等）接入实时联网搜索与网页浏览能力。客户端只需一个 URL 加一个 Token，部署只需 AWS CLI 初始化加一条 helm install；数据不出 AWS，工具调用本身不额外消耗模型 token。

**English:**
> Use the managed Web Search and Browser tools in Amazon Bedrock AgentCore to give any MCP-compatible agent (Claude Code, Cline, and more) real-time web search and browsing through a single standard MCP endpoint. The client needs just one URL and one token; deployment is AWS CLI initialization plus a single helm install. Data stays inside AWS, and the tool calls themselves consume no extra model tokens.

---

## Key Messages as Tag *
> （1-2 个核心信息：如降本、创新、行业方案等）

- 为 Agent 接入实时联网能力（Agentic AI / web-grounded agents）
- 托管 + 无服务器，免运维、按用量计费、数据不出 AWS(managed serverless, zero-ops, data stays in AWS)

---

## Major Services as Tag *

- Amazon Bedrock AgentCore
- Amazon EKS
- Model Context Protocol (MCP)

> 说明：Web Search Tool / Browser Tool 是 Amazon Bedrock AgentCore 的能力；若表单只接受标准服务名，填 **Amazon Bedrock AgentCore** + **Amazon EKS** 即可。
