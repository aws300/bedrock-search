# AWS（中国）博客发布 —— 递交清单

> 本文走 **「1. SA 原创 Blog」** 路径(纯原创技术文章,无外部客户/合作伙伴合著)。
> 依据《AWS China Blog Publish Guide / AWS（中国）博客发布指南》整理。
> 发布平台后台为 **WordPress**,正文以 HTML 编辑,图片单独上传媒体库。

文章标题:**利用 AWS AgentCore 快速为您的 Agent 接入联网搜索和网页浏览**

---

## 本目录已为你备好的资料

| 文件 | 用途 | 状态 |
|------|------|------|
| `blog-bilingual.html` | **递交正文**:中英 toggle 单文件(图片内嵌)—— 推荐 | ✅ 已生成 |
| `blog-standalone.html` | 备用:纯中文、图片内嵌的单文件 | ✅ 已生成 |
| `blog.html` | 备用:中文、图片走相对路径(后台分离上传时用) | ✅ 已生成 |
| `cover.jpg` | Blog 封面图(800×400,< 2M,jpg) | ✅ 已生成(57KB) |
| `diagram-3-websearch.png` / `.en.png` | 正文配图:Web Search 工具架构(中/英) | ✅ 已生成 |
| `diagram-4-browser.png` / `.en.png` | 正文配图:Browser 工具架构(中/英) | ✅ 已生成 |
| `approval-email-template.md` | 给 L6+ Line Manager 的审批请求邮件草稿 | ✅ 模板 |
| `login.jpg` | 作者头像(命名为你的 `login.jpg`) | ⬜ 待你放入 |

> 作者信息(姓名/login/邮箱/简介)已在 Sharepoint 维护,无需随包提供。

---

## Step 1 — Write a Blog Doc / 撰写博客文档 ✅

- [x] 按 Wiki 规范撰写 blog doc(仅接受 **Doc / HTML**,不接受 markdown)
      → 以 **HTML** 递交,已由 `docs/blog.md` / `docs/blog.en.md` 转出
      `blog-bilingual.html`(中英 toggle)及备用单语 HTML。
- [x] **对照《AWS-CN 博客撰写规范》** 复核格式 —— 转换脚本已按规范处理:
  - 标题:博客标题=**标题1/h1**(仅一次)、章节=**标题2/h2**、子标题=**标题3/h3**;
  - 代码块带语言名与灰底;行内代码加**灰底**;
  - 图片**居左、~600px**,描述用 **【】**(英文版 `[]`)另起一行;
  - 列表用语义化 `<ul>/<ol>`。
- [ ] **提交 SIM 时在 Abstract 填摘要**(规范二:利于 SEO,**勿与标题相同**)。建议中文摘要:
      > 用 Amazon Bedrock AgentCore 的托管 Web Search 与 Browser 工具,通过一个标准 MCP
      > 端点,为任意支持 MCP 的 Agent 接入实时联网搜索与网页浏览;客户端只需一个 URL+Token,
      > 部署只需 AWS CLI 初始化加一条 helm install,数据不出 AWS、不额外消耗模型 token。
- [ ] 标点复核(规范七):中文用全角标点。本文已基本遵循,提交前快速通读一遍。

## Step 2 — Get Approval / 获准 ⬜（必须你本人完成）

- [ ] 在 team 内部审核,确认 **原创性**;定稿同时校对细节。
      > ⚠️ 此步以后尽量避免再改文章内容,**不要在未校对/未批准时就 cut SIM 上传**。
- [ ] 若文中有参考资料,**务必在文档中附上引文链接**(本文为原创,如引用了 AWS 官方文档
      请在文末补链接)。
- [ ] 获得 **L6 及以上 Line Manager 的 Approval**,留存邮件
      → 见 `approval-email-template.md`。
- [ ] (Optional)TFC Member Review。
- [ ] (本文不涉及)客户/合作伙伴合著 → **无需** Authorization 授权邮件。
      > 注:2025 年 3 月起 Blog 发布 **不再需要 Tax Manager Approval**。

## Step 3 — Add Author Introduction / 添加作者信息 ✅（已在 Sharepoint 完成）

- [x] 作者信息(姓名、login、邮箱、个人简介)已在 **Sharepoint** 维护,可直接进入 Step 4。

## Step 4 — Cut a SIM / 提出 SIM ⬜（必须你本人完成）

通过指南中的 **SIM 最新 tt 模板** 提出发布需求,SIM 中附上:

- [ ] **Blog 正文(HTML)的 Final Version** → `blog-bilingual.html`(或备用单语 HTML)
- [ ] **L6+ Line Manager 的 Approval** 邮件,或让 Line Manager 直接在 SIM 评论区 Approve
- [ ] 如有多位作者,**说明作者顺序**(本文如为单作者可忽略)
- [ ] (可选)封面图 `cover.jpg`(800×400,< 2M,jpg)
- [ ] (可选)作者头像 `login.jpg`(格式及命名:`login.jpg`;默认用 phone tool 照片)

## Preview & Publish / 预审和发布(提交后由编辑处理)

- 无特殊情况按提交日期顺序处理,**5 个工作日内响应**;内容全部上传完整后才进入流程。
- 编辑完成后,SIM Assignee 会在 SIM 中 @你 发 **Preview Link**,请你预审。
- 需修正:
  - 改动少 → 直接在 SIM 回复,**写清修改前 / 修改后**内容。
  - 改动多 → 重新上传 doc,并 **高亮需修改部分**(后台不支持全文一次性替换)。
- 你在 SIM 回复 **确认可发布** → Assignee 发布,留 **Live Link** 并 Resolve TT。
- 发布后若要再调整 → **重新开 SIM**。

---

## Q&A 要点(来自指南)

- **指定日期发布?** 可以,在 SIM 填 `due date`;留足审阅时间,一般 **7 个工作日内**处理。
- **能用 GitHub 交文档吗?** 不支持。后台是 WordPress,文字转 HTML 编辑、图片传媒体库。
  (本目录已直接给出 `blog.html` 与图片,符合该流程。)
- **能同步发到官方微信公众号等平台吗?** 可以,**另 Cut 一个 SIM**。
- **订阅 Blog 动态?** 加入邮件组 `aws-china-blog-authors@amazon.com`(收 Monthly Newsletter)。
- **其他问题联系谁?** 邮件 / Slack 联系 **Yawen(zhyawenm@amazon.com)**。

---

## SEO 复核(发布前自查,来自指南第三节)

- [x] 标题尽早出现核心关键词(AgentCore / 联网搜索 / 网页浏览),≤ 50 汉字。
- [x] 文章开头 1–2 句概括核心内容(已有导语)。
- [x] 使用 H2/H3 章节结构;开头有概述、结尾有小结。
- [x] 使用表格 / 列表整理对比信息与步骤(工具能力表、部署步骤)。
- [x] 首次出现产品名写全称,之后用简称 —— 已在 `blog.md` 补全:
      `Amazon Elastic Kubernetes Service(Amazon EKS)`、`AWS CloudTrail`、
      `IRSA(IAM Roles for Service Accounts)`、`AWS Cost Explorer`。
      (标题保留 `AWS AgentCore` 作 SEO 关键词;正文首现为全称 `Amazon Bedrock AgentCore`。)
- [x] 配图为架构示意图而非纯截图(正文要点均为文字,符合"勿用纯截图当核心内容")。
- [x] 内链:已在文末新增 **参考链接** 小节,4 条链接均用有意义锚文本(AgentCore 产品页 /
      开发者文档、MCP 规范、Amazon EKS IRSA 指南),HTML 中为可点击超链接。
