# Blog Submission Package —— bedrock-search

为《利用 AWS AgentCore 快速为您的 Agent 接入联网搜索和网页浏览》准备的 AWS（中国）博客
发布资料。源文档:`../blog.md`。

## 文件清单

| 文件 | 说明 |
|------|------|
| **`SUBMISSION-CHECKLIST.md`** | 👉 **从这里开始**。完整递交清单,逐步勾选 + Q&A + SEO 自查 |
| `blog.docx` | Blog Doc 的 Final Version(Word),作为 SIM 附件 |
| `blog.html` | WordPress 后台编辑用的干净 HTML(图片用相对路径) |
| `cover.jpg` | 封面图,800×400,jpg,57KB(< 2M) |
| `diagram-3-websearch.png` | 正文配图:Web Search 工具架构 |
| `diagram-4-browser.png` | 正文配图:Browser 工具架构 |
| `approval-email-template.md` | 给 L6+ Line Manager 的审批请求邮件草稿 |
| `author-intro-template.md` | Author Introduction 草稿(待填作者信息) |
| `login.jpg` | ⬜ 待你放入:作者头像,命名为你的 `login.jpg` |

> `.mmd/` 为生成用的中间文件(mermaid 源、puppeteer 配置、封面 HTML),可忽略或删除。
> 重新生成正文:`python3 ../../scripts/md2doc.py ../blog.md .`

## 你需要本人完成的事(无法自动化)

1. 对照《AWS-CN 博客撰写规范》复核 `blog.docx` 格式。
2. 发审批邮件给 L6+ Line Manager(`approval-email-template.md`),留存 Approval。
3. 填好 `author-intro-template.md` 并在 Sharepoint 添加 Author Introduction。
4. 放入头像 `login.jpg`。
5. 用 SIM 模板开工单,附:`blog.docx`、Approval、`cover.jpg`、`login.jpg`、作者顺序。

详见 `SUBMISSION-CHECKLIST.md`。
