# 审批请求邮件模板 —— 发给 L6+ Line Manager

> 用途:获取 **L6 及以上 Line Manager 的 Approval**(指南 Step2 必需),留存邮件作为 SIM 附件。
> 也可不发邮件,改为请 Line Manager 直接在 SIM 评论区 Approve —— 二选一即可。
> 发送前请替换所有 `[方括号]` 占位符。

---

**收件人:** `[Line Manager 邮箱]`
**抄送:** `[如需,team / co-author]`
**主题:** [Blog Approval Request] 利用 AWS AgentCore 快速为您的 Agent 接入联网搜索和网页浏览

---

Hi `[Manager 名字]`,

我准备在 AWS（中国）博客发布一篇原创技术文章,想请您 Approve 后我提交 SIM 走发布流程。

**文章标题:** 利用 AWS AgentCore 快速为您的 Agent 接入联网搜索和网页浏览

**一句话摘要:** 介绍如何用 Amazon Bedrock AgentCore 的托管 Web Search 与 Browser 工具,
通过一个标准 MCP 端点,为任意支持 MCP 的 Agent(Claude Code、Cline 等)接入实时联网搜索
与网页浏览能力 —— 客户端只需一个 URL + Token,部署只需 AWS CLI 初始化 + 一条 helm install。

**类型:** SA 原创 Blog(纯原创,无外部客户/合作伙伴合著)。
**原创性声明:** 内容为本人原创;文中涉及的区域可用性与 API 形态以 AWS 官方文档为准,
相关参考链接已在文档中标注。
**配套开源:** 文中方案的全部源代码与 Helm Chart 已开源(github.com/aws300/bedrock-search)。

文档 Final Version(HTML)、封面图与架构配图见附件 / 链接:`[附 blog-bilingual.html 或 Wiki 链接]`。

如内容 OK,**麻烦回复本邮件确认 Approve**(或在我后续提交的 SIM 评论区直接 Approve),
我将据此提交发布。谢谢!

Best,
`[你的姓名 / login]`

---

> 留存提示:收到 Approve 回复后,将该邮件导出为 `.eml` 或截图,作为 SIM 附件之一。
