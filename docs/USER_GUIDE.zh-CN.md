[English](USER_GUIDE.md) | **中文**

# AskQu（问渠）用户手册

本文面向使用知识库搜索、阅读和写文档的成员。部署和管理见 [管理员手册](ADMIN_GUIDE.md)。
页面截图来自本机 Compose 示例环境，仅用于说明界面。

## 1. 入口与登录

- Web：`http://<kb-host>:8080/`
- REST API：同一地址的 `/api/...`
- Agent MCP：`http://<kb-host>:8080/mcp`（Streamable HTTP）

登录方式：

1. **账号密码**：全新部署默认管理员是 `admin` / `admin`。首次登录会被要求立刻设置至少 8 个字符的新密码，改密前无法进入工作台。
2. **个人访问令牌**：在登录页粘贴 `kb_...` 令牌。管理员也可以替你创建令牌。
3. 本地开发环境开启 `KB_DEV_AUTH=1` 时，可用开发身份（例如 `alice`）登录。这个方式不能暴露到不受信任网络。

令牌只代表你本人，权限取你当前所在的 KBGroup；撤销或过期后立即失效。

登录后从左侧导航进入“账户”，可以查看自己的 Token、创建新 Token（只显示一次）或撤销旧 Token。管理员可在“管理台”替你签发。

界面支持两套主题：默认的深色“夜涌”和浅色“晨光”，在左侧导航底部切换，选择会保存在浏览器本地。

![登录页：账号密码 / 访问令牌 / 开发身份三种方式，首次启动默认管理员 admin/admin](images/user-login.png)

![账户与访问令牌页](images/user-account.png)

## 2. 搜索与阅读

![搜索首页：顶部为搜索框，下方可按类型、domain、tag 过滤](images/user-search-home.png)

1. 在首页输入自然语言、错误码、字段名或路径；可选按文档类型、`domain`、`tag` 过滤。
2. 结果按**文档**聚合，每篇最多显示若干命中章节；`匹配原因` 为 `exact` / `semantic` / `both` 的提示。
3. 点开文档后可以按章节阅读。GitHub 导入的文档会显示“打开源文件”链接。
4. 默认只搜索 `active` 文档；`deprecated` / `superseded` 不会出现在普通搜索中。
5. 如果本地没有结果且管理员配置了 Glean，页面会出现“Glean 外部结果”，它不属于本地知识库，也不会写入本地索引。
6. 如果页面提示 `degraded`，说明当前只完成了词法检索（embedding 服务未配置或暂时不可用），语义召回可能缺失。

结果只提供证据和章节，不生成最终答案；请打开命中章节核对原文后再引用。

![搜索结果页：显示命中文档、章节锚点、snippet 与匹配原因](images/user-search-results.png)

![文档详情页：正文、元数据、标签、可见性与治理入口](images/user-document-detail.png)

## 3. 新建与编辑 KB 原生文档

1. 在首页点“新建文档”。
2. 填写标题、摘要、文档类型、领域 `domain`、受众 `audience`、适用范围 `applies_to` 和 Markdown 正文。
3. 保存后是 `draft`：只有创建者、owner 和 admin 可见，不进入默认搜索。
4. 确认无误后点“发布”；发布前会先完成索引，成功后才变为 `active`。
5. 再次编辑时页面会提交 `lock_version` 做乐观锁；如果别人已经改过，会收到冲突提示，请刷新后修改。
6. KB 原生文档的 owner / owner group / admin 可在正文页点“删除”永久删除（没有回收站）。GitHub 导入文档只能在源系统删除或在 KB 中标记过期。

GitHub 导入文档的标题和正文以 GitHub 为准，KB 内只允许改摘要、类型、领域、受众、适用范围、可见性等治理信息。

管理员可在管理台“摘要”标签为缺失摘要的文档批量生成摘要；生成结果在搜索结果和文档详情中会显示“AI 摘要”标记以及模型/生成时间。人工编辑摘要后来源转为人工，后续默认补齐任务不会覆盖。

![新建 KB 原生文档：填写标题、类型、domain、audience、tags 与 Markdown 正文](images/user-new-document.png)

## 4. 元数据与标签

当前可手动设置的发现元数据是：

- `doc_type`：`reference` / `howto` / `runbook` / `adr` / `faq` / `postmortem` / `note`
- `domain`：领域，例如 `compute`、`payments`
- `audience`：面向读者，例如 `sre`、`engineering`
- `applies_to`：版本、环境等适用范围
- `tags`：可选的自由标签，例如 `retry`、`payments`；用于搜索过滤和展示，自动转小写、去重

从 GitHub 首次导入的文档会自动得到一组默认标签（来自前台元数据/仓库配置，或路径目录与标题关键词）；之后可在“编辑”中修改。未做任何配置的 repo 也可能出现 `runbook`、`payment` 这类标签；它们只是在帮助发现和筛选，不代表权限。

`audience` 只是提示，不是权限。权限只由文档可见性（inherit / restricted）决定。

在新建/编辑页面可以填写 `tags`（逗号分隔），或 `PATCH /api/docs/{id}` 传 `"tags":["retry"]`（需要 `lock_version`）。`PATCH` 里的 `tags` 会替换整份标签列表；不传则该字段不变。对导入文档改标签不会改源文件，后续 GitHub 同步也不会覆盖已编辑的控制面元数据。

## 5. 可见性、Owner 与生命周期

- `inherit`：继承所属 space 的默认可见组（通常为 `all-employees`）。
- `restricted`：只对列出的 KBGroup / 用户可见，不会与默认组取并集。
- 只有 owner、owner group 成员或 admin 能修改可见性和元数据。
- 文档可以在“治理”面板中转移给一个 KBGroup，或标记为过期 / 重新启用。
- **复核计划**：治理面板可设置复核策略（常青 / 有信号时复核 / 定期复核）和下次复核日期；到期的文档出现在侧边栏「待办」（`/workspace`），一键「标记已复核」。「待办」还列出标签从未被人工确认过的文档（多为导入的机器标签），确认后标签带上人工来源。两个队列都只含你有权管理的文档。
- **读者反馈**：每篇文档页面都有「反馈」卡片（任何读者可用），可标记内容有误、已过时、视角不对或内容重复，并附补充说明。反馈进入 owner 的「待办」队列（「读者反馈」区块），处理后可标记已处理。
- 「待办」还会展示**疑似重复**（内容完全一致的活跃文档——建议保留一篇、其余标记过期），以及仅管理员可见的**无主文档**（owner 用户已停用或 owner 组无成员；请在「治理」面板转移 owner）。
- `deprecated` 文档默认不再进入搜索，但记录还在；KB 原生文档可以在正文页永久删除，没有回收站。

## 6. 连接 GitHub 知识源

侧边栏「知识源」（`/sources`）允许任何登录用户连接 GitHub 仓库：

- **创建**：粘贴仓库 URL 或 `owner/repo`，可选分支、读者 KBGroup、指定读者、include/exclude 路径前缀，以及源专属 GitHub PAT（加密存储、只写不回显；需服务端配置 `KB_SECRET_KEY`，否则使用服务端全局 token）。
- **所有权**：你创建的源归你所有，只有你自己和管理员可以编辑、同步、轮换凭证或删除。新源默认仅你自己可检索，通过读者组或用户列表共享后才对他人可见。
- **三层可见性**：「我的源」列出你管理的源（含文档/索引/摘要计数与最近一次同步运行），「共享给我」是他人分享给你的源，「发现全部」展示其余源的名称/描述/所有者，方便你申请访问。
- **访问申请**：在「发现全部」里点击源的「申请访问」（可附理由）——所有者在同页的「访问申请」面板看到申请；批准后你会加入该源读者列表，立即可以检索其中文档。待审批的申请可以「撤回」，被拒绝后可以再次申请。
- **删除**为软删除：文档立即停止被检索，重新添加同名仓库可恢复整个源。
- **暂停/恢复**：「暂停」停止同步（推送源则停止写入），已导入内容照常可检索；「恢复」后继续。
- **配额**：每用户源数量、每源文档数量均有上限（默认 20 / 5000，管理员可用 `KB_MAX_SOURCES_PER_USER`、`KB_MAX_DOCUMENTS_PER_SOURCE` 调整）；超限会收到 `quota_exceeded`，删除旧源或联系管理员扩容。
- 重复创建同一仓库会被拒绝并指向已存在的源——请联系其所有者或管理员开通访问。
- **Confluence 源**（创建表单里的「Confluence」）导入整个空间：填写地址（如 `https://team.atlassian.net/wiki`）+ 空间 Key，可选账号邮箱 + API Token（只写不回显、加密存储；留空则用服务端全局 `KB_CONFLUENCE_EMAIL`/`KB_CONFLUENCE_API_TOKEN`）。同步按页面修改时间增量进行，页面消失后对应文档立即退出检索；页面标签会变成文档标签。
- **推送源**（创建表单里的「推送 API」）通过 HTTP 写入文档而不是从 GitHub 拉取——适合 Obsidian 仓库、Notion 导出或 CI 任务。创建后用个人令牌调用 `POST /api/sources/<id>/ingest`，Body 如 `{"external_id": "notes/a.md", "title": "...", "markdown": "# ..."}`（按 `external_id` 幂等；发送 `"deleted": true` 删除该文档）。共享规则与 GitHub 源相同。

## 7. 让 Agent 使用 MCP

在 MCP 客户端中配置 Streamable HTTP 端点并带上你的个人访问令牌：

```json
// 例：~/.cursor/mcp.json（其他客户端见各自配置格式）
{
  "mcpServers": {
    "askqu": {
      "url": "http://<kb-host>:8080/mcp",
      "headers": { "Authorization": "Bearer kb_..." }
    }
  }
}
```

工具：

- `kb_search`：搜索可见文档的命中章节；
- `kb_outline(doc_id)`：查看文档目录；
- `kb_read(doc_id, anchor)`：读取某节正文；
- `kb_list`：浏览可见文档。

每次调用都按当前令牌用户重新鉴权，不提供 Agent 写入接口。

**安装使用规程 skill（推荐）**：把仓库里的 [`skills/askqu/SKILL.zh-CN.md`](../skills/askqu/SKILL.zh-CN.md) 拷到 agent 的 skills 目录并改名为 `SKILL.md`（如 `~/.cursor/skills/askqu/SKILL.md`；英文版为 [`skills/askqu/SKILL.md`](../skills/askqu/SKILL.md)）。它教 agent 正确的检索流程（search → outline → read 核实）、`relevance` 提示的解读，以及"无答案就明说"的契约。不配也能用，但配上能显著减少"引用貌似相关文档凑答案"的误用。

## 8. 常见问题

- **401**：令牌无效、过期或被撤销；重新登录/向管理员要新令牌。
- **搜不到某篇文档**：确认它是 `active`，且你在对应 KBGroup 或 white-list 中。
- **搜索提示 degraded**：管理员需检查 embedding 服务；词法结果仍可用。
- **提交编辑报版本冲突**：别人先改过，刷新页面后重做。
- **中文搜索效果不稳定**：当前词法分词较基础，主要依赖语义通道；管理员可查看管理员手册的检索限制。
