# Blog Submission Package —— bedrock-search

为《利用 AWS AgentCore 快速为您的 Agent 接入联网搜索和网页浏览》准备的 AWS（中国）博客
发布资料。源文档:`../blog.md`。

## 文件清单

| 文件 | 说明 |
|------|------|
| **`SUBMISSION-CHECKLIST.md`** | 👉 **从这里开始**。完整递交清单,逐步勾选 + Q&A + SEO 自查 |
| **`blog-bilingual.html`** | 中英 toggle 单文件页(图片内嵌,走到哪都能显示)—— 推荐 |
| `blog-standalone.html` | 纯中文、图片内嵌的单文件版 |
| `blog.html` | 中文、图片走相对路径(WordPress 后台分离上传时用) |
| `blog.docx` | Blog Doc 的 Final Version(Word),作为 SIM 附件 |
| `cover.jpg` | 封面图,800×400,jpg(< 2M) |
| `diagram-3-websearch.png` / `.en.png` | 正文配图:Web Search 工具架构(中/英) |
| `diagram-4-browser.png` / `.en.png` | 正文配图:Browser 工具架构(中/英) |
| `approval-email-template.md` | 给 L6+ Line Manager 的审批请求邮件草稿 |
| `MCP-ACCESS.md` | 部署后服务的 MCP 接入说明(skill / Agent 调用) |

> 源文档:中文 `../blog.md`、英文 `../blog.en.md`。
> `.mmd/` 为生成用的中间文件(mermaid 源等),可忽略。
> 重新生成:`python3 ../../scripts/md2doc.py ../blog.md .`(docx/html);
> `python3 ../../scripts/build_bilingual_html.py ../blog.md ../blog.en.md .`(双语页)。
>
> 注:作者信息已在 Sharepoint 维护,无需随包提供。

## 你需要本人完成的事(无法自动化)

1. 对照《AWS-CN 博客撰写规范》复核 `blog.docx` 格式。
2. 发审批邮件给 L6+ Line Manager(`approval-email-template.md`),留存 Approval。
3. 用 SIM 模板开工单,附:blog 正文(`blog.docx` 或 HTML)、Approval、`cover.jpg`、作者顺序。

详见 `SUBMISSION-CHECKLIST.md`。
