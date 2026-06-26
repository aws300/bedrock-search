# GitHub Actions 变量约定与可复用编写规则

本文说明本仓库 CI/CD 工作流(`.github/workflows/`)所依赖的变量,以及它们的
编写约定。**核心目标:让同一份 workflow YAML 不做任何修改,就能直接复制到
`aws300` org 下的其他仓库使用。**

---

## 1. 变量分层:org 共享 vs repo 专属

GitHub 的 `vars.*` 会按 **repo 级 > org 级** 的优先级自动合并,workflow 里
统一用 `${{ vars.X }}` 引用,无需关心它来自哪一层。我们据此把变量分成两层:

### Org 级(`aws300`,所有仓库共享)

在 **Org → Settings → Secrets and variables → Actions → Variables** 配置,
visibility 设为 `All repositories`。这些是跨仓库一致的基础设施值,新仓库无需
重复配置即可继承:

| 变量 | 当前值 | 含义 |
|------|--------|------|
| `AWS_ACCOUNT_ID` | `867344450900` | 共享的 AWS 账号 ID |
| `AWS_REGION` | `us-west-2` | EKS 集群所在区域 |
| `EKS_CLUSTER` | `nxdev` | 共享的 EKS 集群名 |
| `DOMAIN` | `nx.run` | 共享的公网域名(主机名后缀) |
| `DOCKERHUB_USERNAME` | `aws300` | (历史遗留,本仓库未用) |

### Repo 级(`bedrock-search` 专属)

在 **仓库 → Settings → Secrets and variables → Actions** 配置,仅本仓库可见。
这些是与具体应用绑定、各仓库各不相同的值:

| 类型 | 名称 | 当前值 | 含义 |
|------|------|--------|------|
| Variable | `IRSA_ROLE_ARN` | `arn:aws:iam::867344450900:role/BedrockSearchIRSARole` | 本应用 ServiceAccount 绑定的 IAM 角色(IRSA) |
| Variable | `SEARCH_GATEWAY_URL` | `https://bedrock-search-gw-...amazonaws.com/mcp` | AgentCore Gateway 的 MCP 端点 |
| Secret | `MCP_TOKENS` | (加密,不可见) | 逗号分隔的 MCP Bearer token 列表 |

> **判断原则**:一个值如果对 org 下"任意仓库"都成立(账号、区域、集群、域名),
> 放 org 级;如果是"这个应用"独有的资源(本应用的 IAM 角色、网关、密钥),放 repo 级。

---

## 2. 当前 workflow 依赖一览

两个 workflow 都把全部外部依赖集中声明在文件顶部的 `env:` 块里,job 正文只引用
`env.*`(或 `run:` 里的 shell 变量),这样"这个 workflow 需要什么"一眼可见。

### `release.yml`(构建镜像 + 滚动重启)
依赖:`AWS_ACCOUNT_ID`、`AWS_REGION`、`EKS_CLUSTER`(均 org 级)+ 自动令牌
`secrets.GITHUB_TOKEN`(GitHub 自动注入,无需配置)。

### `aws_eks.yml`(Helm 部署)
依赖:`AWS_ACCOUNT_ID`、`AWS_REGION`、`EKS_CLUSTER`、`DOMAIN`(org 级)+
`IRSA_ROLE_ARN`、`SEARCH_GATEWAY_URL`(repo 级)+ `MCP_TOKENS`(repo secret)。

---

## 3. 让 YAML 跨仓库复用的编写规则

要做到"复制即用、零改动",遵循以下约定:

### 规则 1 —— 仓库相关的值用 GitHub 上下文动态派生,绝不硬编码

不要写死仓库名、镜像名、命名空间、主机名。用内置上下文 + 共享变量组合得出:

```yaml
APP:        ${{ github.event.repository.name }}            # 仓库名 = 应用名 = 命名空间 = deployment 名
IMAGE_REPO: ghcr.io/${{ github.repository }}               # owner/repo,镜像路径
HOST:       ${{ github.event.repository.name }}.${{ vars.DOMAIN }}  # <repo>.<域名>
```

这样换一个仓库,`APP`/`IMAGE_REPO`/`HOST` 全部自动跟着变。例如复制到
`my-svc` 仓库后,`HOST` 自动变成 `my-svc.nx.run`,无需改 YAML。

> `github.repository` = `owner/repo`(如 `aws300/bedrock-search`);
> `github.event.repository.name` = 纯仓库名(如 `bedrock-search`)。两者都是
> GitHub 自动提供的,不属于"需要配置的依赖"。

### 规则 2 —— 所有需要配置的外部依赖,集中在顶部 `env:` 块

把每一个 `vars.*` / 派生值都提到文件顶部 `env:`,正文只引用 `env.*`。
迁移到新仓库时,只要照着 `env:` 块和顶部注释配齐变量即可,无需通读整个文件。

```yaml
env:
  AWS_ACCOUNT_ID: ${{ vars.AWS_ACCOUNT_ID }}
  AWS_REGION:     ${{ vars.AWS_REGION || 'us-west-2' }}   # 可给安全默认值
  EKS_CLUSTER:    ${{ vars.EKS_CLUSTER }}
  # ...
```

### 规则 3 —— 引用方式按上下文区分

- 在 `with:`、`name:` 等表达式位置 → `${{ env.X }}`
- 在 `run:` 的 shell 脚本里 → 直接用 shell 变量 `"$X"` / `"${X}"`
  (`env:` 块的值会作为环境变量自动注入到 step 的 shell 中)

```yaml
- name: Roll the EKS deployment
  run: |
    aws eks update-kubeconfig --name "${EKS_CLUSTER}" --region "${AWS_REGION}"
    kubectl rollout restart deployment/"$APP" -n "$APP"
```

### 规则 4 —— 业务字段结构留在脚本里,不写进 YAML

部署用的 Helm values 结构(`bedrockSearch.*` 等业务字段)由
`scripts/render-values.sh` 渲染,workflow 只通过 env 把通用输入(`IMAGE_REPO`、
`HOST`、`IRSA_ROLE_ARN`、`SEARCH_GATEWAY_URL`、`MCP_TOKENS`)传给脚本。这样
workflow 不含任何应用专属字段名,换仓库时只需替换脚本或其输入。

### 规则 5 —— secret 留在使用它的 step 上

secret 不是 repo variable,且应最小暴露。像 `MCP_TOKENS` 只在渲染 step 用到,
就放在该 step 的 `env:` 里,而非顶层。顶部注释中标注它的存在即可。

---

## 4. 把这套 workflow 用到 org 下新仓库的步骤

1. 复制 `.github/workflows/*.yml`(和需要的 `scripts/`、`charts/`)到新仓库,
   **YAML 无需改动**。
2. org 级变量(`AWS_ACCOUNT_ID`/`AWS_REGION`/`EKS_CLUSTER`/`DOMAIN`)已自动继承,
   无需配置。
3. 只需补该仓库专属的 repo 级值:
   - `IRSA_ROLE_ARN`、`SEARCH_GATEWAY_URL`(若该应用用到 IRSA / 搜索网关)
   - secret `MCP_TOKENS`(若该应用用到)
4. 确认 AWS 侧前置条件:`GithubActionsRole` 的信任策略覆盖 `repo:aws300/*`
   且已是目标 EKS 集群的 access entry(本 org 已配置)。

> 仓库越"标准化"(仓库名 = 应用名 = 命名空间 = 镜像名 = 主机名前缀),
> 需要补的 repo 级变量就越少,理想情况下只剩应用独有的 AWS 资源 ARN/URL。
