# askqu 进度记录

状态：**MVP 功能完成，内部 pilot 可用**。
详细验收见 [docs/mvp-acceptance.md](docs/mvp-acceptance.md)。

## 已完成

- GitHub 只读导入：tarball + REST、frontmatter、增量同步、删除 tombstone、source ACL 快照
- KB 原生文档：新建、编辑、乐观锁、版本、发布、可见性
- 检索：精确词法 + BGE-M3 本地 embedding + pgvector HNSW + RRF 融合
- ACL / owner：源 ACL ∩ KB policy、默认 all-employees、restricted 白名单、fail-closed、admin superuser
- 治理：owner 转移、deprecated/reactivate/superseded、审计事件
- 认证：per-user 个人访问令牌（hash 存储、过期、撤销）、REST/MCP Bearer、UI 令牌登录
- MCP：`/mcp` Streamable HTTP，`kb_search`、`kb_outline`、`kb_read`、`kb_list`
- Web UI：搜索、文档列表/详情、新建/编辑、发布、可见性、治理面板
- 评测：`cmd/kbeval`、按 bucket 的 Hit/Recall/MRR/nDCG/section/leak/no-answer
- Glean 基础兜底：本地 0 结果触发、`X-Glean-ActAs`、外部来源标记
- 运维：`cmd/kbadmin` 初始化管理员、Dockerfile、Dockerfile.embed、`compose.yaml`（PostgreSQL+pgvector / embedding / API）和 `deploy/k8s/` 最小单副本清单
- Docker Compose 已实际 build/start 验证：容器内 DNS 互访、宿主机 `127.0.0.1:8080` Web/API、create→publish→同请求返回 lexical+dense 检索
- Embedding 供应商可选：本地 BGE-M3（`KB_EMBEDDING_MODE=http`）或 OpenAI-compatible 外接 API（`KB_EMBEDDING_MODE=openai`，可配 key/base URL/model/dim），并有 `cmd/kbreindex` 模型切换后的全量重建索引命令
- 独立文档：`docs/USER_GUIDE.md`（用户手册）与 `docs/ADMIN_GUIDE.md`（管理员手册）
- 管理员闭环：Web `/admin` 用户/组/Token/来源状态/立即同步/重建索引；任意用户 `/account` 管理自己的 Token；最后管理员移除有 409 保护
- 删除：KB 原生文档支持 owner/admin 永久删除（cascade versions/chunks/embeddings）；导入文档由源治理；新增 admin reindex 与 sources API
- 标签和过滤：`tags` 真正接入 schema/API/UI/导入 seed（frontmatter `tags` → repo `default_tags` → 空）；新建/编辑可维护；搜索支持 `doc_type`/`domain`/`audience`/`applies_to`/`tag` 过滤（UI 提供类型/domain/tag）
- 真实 GitHub 验证（2026-12-29）：用 `danl5/askqu` commit 83366ba、include README.md+docs/ 导入 5 篇 active（9 个 md 中按 include 取 5），0 errors；domain=askqu、tags=askqu/docs；查询 “How do I bootstrap a first admin token?” hybrid top-1 命中管理员手册
- 用户/管理员手册加入 7 张来自 Compose 真实页面的截图（登录、搜索首页/结果、文档详情、新建文档、账户 Token、管理员页），图片位于 `docs/images/`
- 1.0 固定检索 baseline：16 docs / 45 chunks / 51 golden queries（exact 11、fuzzy 11、mixed 8、ambiguous 5、filter 6、no_answer 5、permission 3、lifecycle 2）；`cmd/kbevalseed` 可重复 seed，`doc_key` → manifest 解析，doc_key 派生稳定 UUID；hybrid Hit@10=1.000、Recall=1.000、MRR=.972、section hit=41/41、leak=0、expected-empty=10/10；两次运行报告字节一致
- Dense 阈值修复：无阈值时 dense 对任意 query 返回 top neighbors，无答案/权限/生命周期负例全部误报；校准 `KB_DENSE_MIN_SCORE=0.50` 后 10/10 expected-empty 正确、leak 0。lexical-only ablation：Hit .927 / Recall .915 / MRR .881（确认 dense 对 fuzzy 与符号检索的贡献）
- 未适配 repo 的默认标签：`doc_type` 可从路径推断（runbooks/adr/faq/...）；tags 优先级为 frontmatter → repo `default_tags` + `path_tag_rules` → 内置路径目录/标题关键词（确定、可编辑、无 LLM）。新增单元测试；尝试把 tags 加入 chunk 检索文本会导致 section 命中下降，已回退
- Baseline 种子使用 doc_key 派生稳定 UUID，重复 seed 报告一致（最终 MRR .972 / nDCG .977 / section 1.0；两条排序弱项保留）
- 源配置控制面：`/admin` 可添加/编辑 GitHub 来源（repo URL/owner/repo、branch、space、domain、owner/default/reader group、include/exclude、default_tags、path_tag_rules），保存到 `source_connections.config`；`POST /api/admin/sources/github`；周期同步与“立即同步”均从 DB 读取配置，无需重启。`KB_GITHUB_REPOS_JSON` 只作首次 bootstrap，DB 配置优先；`KB_GITHUB_TOKEN` 仅是服务端 env secret
- 实测通过源配置 API 保存 `danl5/askqu` 并同步 5 篇文档（首次 CPU embedding 约 4 分钟，之后同 commit 返回 skipped）
- 品牌更新：AskQu（问渠），取自朱熹《观书有感》“问渠那得清如许？为有源头活水来。”；新增 Q 环/泉眼/水波 logo（`web/public/askqu-mark.svg` 为 favicon，`docs/images/askqu-logo.svg` 为完整 wordmark），同步界面、标题、文档与设计文档文件名
- 默认管理员与强制改密：`0004_password_auth.sql` 增加 `password_hash` / `must_change_password`；`Bootstrap` 仅首次创建 `admin/admin`（bcrypt）并加入 `kb-admins`，已有密码永不重置。新增 `POST /api/auth/login`（签发 30 天个人 token）、`POST /api/auth/change-password`、`/api/me.must_change_password` 和改密前 403 门禁；`/admin` 登录页改为账号密码/访问令牌/开发身份三模式
- 视觉重做：`Night Current（夜涌）` 深色主主题 + `Daylight（晨光）` 浅色备选，可切换并记住；自托管 Space Grotesk；极光渐变、玻璃面板、发光搜索框、新登录页/强制改密页。全部界面截图重拍
- 负载测试：`cmd/kbload`、201 docs / 802 chunks 结果保存在 [loadtest/](loadtest/README.md)

## 验证状态

`go test ./...`、`go vet ./...`、`npm run build`、PostgreSQL 全量集成测试通过。
201 docs 负载：lexical-only 约 98.7 QPS（p95 35 ms）；hybrid 冷查询约 53 QPS（MPS + batching），
query-vector 热缓存约 98 QPS（p95 47 ms）。

## 仍待外部输入 / 决策

- 真实 GitHub pilot repo + 只读 token，做一次 live sync 抽查
- 真实 Glean 实例与 token（目前 mock contract tests）
- 真实 golden queries 标注与 baseline
- hybrid 任意新查询 100 QPS：需要 GPU / 横向扩展 embedding worker，或接受较低容量
- Okta OIDC / 标准 MCP OAuth（当前 dev identity + personal access token）
- K8s 清单尚未 apply 到真实集群；浏览器 UI 自动化未做
