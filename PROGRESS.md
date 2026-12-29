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

## 真实源 pilot 测试（2026-12-29，本地环境）

环境：本地 PG14 + pgvector 0.8.6（源码编译，brew bottle 不支持 pg14）、BGE-M3 on MPS（`--device mps`）、真实 GitHub 源 `danl5/askqu`(5 docs) + `danl5/prometheus`(22 docs) = 27 docs / 364 chunks。

**已验证**：hybrid 检索（exact/fuzzy/跨语言/mixed top1 全对）、domain+doc_type+tag 过滤、restricted 权限（搜索/列表/直读三入口零泄露、admin superuser、恢复即时生效、审计）、draft 生命周期、MCP 全握手 + kb_search、Web UI。

**发现的问题**（按优先级）：

1. **P0 输入校验**：`PUT /api/docs/{id}/visibility` 传组名（非 UUID）→ PG uuid 解析错误 → 500 internal_error，应为 400 + 明确消息；`decodeJSON` 把未知字段报成"request body must be valid JSON"，误导。
2. **P1 无答案查询无低相关信号**：语料外问题（如"GPT-4 的上下文窗口"）返回 5 条貌似合理的结果，响应无 `fallback_recommended`（设计 §8.7 的字段未实现）、无分数、无提示；未配 Glean 时完全无感知。词法通道对常用词（"上下文"、"filters"）产生跨领域噪音（EC2 SD 文档命中"filters"）。
3. **P1 导入文档 summary 为空**（无 frontmatter 时无兜底），影响结果展示与 embedding 上下文——LLM 摘要可并入已记录的 LLM 辅助功能。
4. **P2 文档列表重名**（"Configuration"×2、"Prometheus"×2），列表需展示路径消歧。
5. **P2 标题推断 tag 噪音**：同时保留词干与拆分词（"getting"、"getting_started"、"started"）。
6. **P2 doc_type 推断覆盖有限**：prometheus 文档大多落入默认 "note"，需逐 repo 配 path_tag_rules 才有好的类型覆盖（符合设计，但 pilot 证实配置工作量）。
7. **P3 运维细节**：启动即自动 sync，紧接着手动 sync 返回 `skipped:true, files:0` 令人困惑（行为正确，提示可改善）；embed_server 默认 CPU，`--device mps` 需显式指定；homebrew PG 超级用户是本机用户而非 `postgres`（README 示例用 postgres role）。

## 真实源 pilot 第二轮：luobu_compute_notes（2026-12-29 下午）

源：`RobloxChina/luobu_compute_notes`（private，SAML 组织；classic PAT + SSO 授权，token 在 `/tmp/.gh_pilot_token` mode 600，**pilot 结束需吊销**）。配置：`reader_group=compute`（首个非 allow_all 真实源）、`owner_group=compute`、`domain=luobu-compute`、`exclude=[".agents/"]`、24 条 path_tag_rules（按目录打 topic 标签 + CellBringup→postmortem / CellManager·Vault→runbook）。

**导入**：84 docs / 1099 chunks / 1099 embeddings（100%）/ 0 errors，首次全量 87s（含 MPS embedding）。repo 85 篇 md 中 .agents 3 篇正确排除（84 vs 85 差 1 未追查，无 error）。**该 repo 全部文档无 frontmatter**——path_tag_rules 是唯一标签来源，验证通过（标签合并、默认值、doc_type 首命中均正确）；summary 全空（已知 P1，LLM 摘要动机再 +1）。

**ACL（reader_group=compute，组内仅 alice）**：bob 搜索 0 结果 ✓、直读 404 ✓、列表 0 篇 ✓；alice 三入口正常 ✓。

**检索 golden smoke（12 条，top3 命中 9）**：精确事故、跨语言、EN 精确、roster 全中；无答案控制（"如何申请婚假"）返回**空结果**（第一轮 P1 的"貌似合理的垃圾"未复现，疑似 dense 阈值起了作用，待确认）。tag 过滤 3/3 ✓（注意 API 是 `tag` 单数，一次一个）。

**新发现问题**：

1. **P1 排序噪音**：通用词淹没精确匹配——"cell bringup 踩坑"中 pitfalls 文档（标题含"bringup 踩坑"）排 #4，前三被 CellManager/cell-chef 的 "cell" 词频文档占据；"IMOC 值班 排查 方法"中方法论 playbook 输给 IMOC 日报（日期文件词频高）；"chaos 实验设计"输给另两篇 chaos 设计文档（目标文档标题是纯中文"混沌实验与演练总体规划"，跨语言标题不匹配）。方向：title 字段加权 / 日期类文档降权 / BM25 常用词。
2. **P3 sync 统计失真确认**：无变更时重同步报 `files:0, unchanged:0`（应为 unchanged:84），第一轮的"skipped 困惑"升级为统计值不可信。
3. **P3 运维**：`KB_EMBEDDING_URL` 必须含 `/embed` 路径（404 时检索静默降级 lexical-only，仅 `degraded:true`，无日志）——embed 失败应记 warning 日志。

**环境教训**：Shell 工具前台命令里的 `nohup ... &` / `&!` 会在调用结束时被清理进程组，服务必须用 `block_until_ms:0` 的后台任务方式启动。

**Hillclimb 轮次 1（2026-12-29，keep）**：校准相关性下限修 no_answer。新增 `cmd/kbscore` 分数标定工具；`KB_DENSE_MIN_SCORE=0.58`（仅 env，默认仍 0.50）+ 新增 `KB_LEXICAL_MIN_SCORE`（代码改动：`internal/retrieval/config.go` + `service.go` 过滤 + 两个 cmd 接线，默认关闭）。结果：no_answer 0.25→0.75、MRR 0.848→0.909、ambiguous nDCG 0.673→0.820、hit@10 保持 1.0。残留 noans-002（lex 0.8 与 answerable 冲突，需查询类型识别）。详见 `eval/BASELINE.luobu.md` 轮次 1。运行中 kb 已带阈值重启并 live 验证。

**Hillclimb 轮次 2（2026-12-29，keep）**：noans-002 根因是 loose query 单字符词 `'5'` 打满全场（非阈值问题）。`lexicalLooseQuery` 丢弃 rune 长度 <2 的词（共享函数一处修改）；票号类多字符数字词保留。no_answer **0.75→1.00**，hit@10 保持 1.0，其余指标不变；合成语料仅 6 条查询失去 "I"（停用词级，无风险）。测试加两例。LLM 打标/摘要暂缓（内部网关 token 获取困难，待供应解决）。

**调参通用性与自动化（2026-12-29 结论）**：三类改动源特异性不同——单字符丢弃是通用 bug 修复（永久有效）；dense 下限跟随 embedding 模型（换模型才需重调）；lexical 下限弱跟随语料规模。阈值架构上是**部署级全局**（查询跨源混合排序，不存在 per-source 参数），换同类源不用重调，语料量级剧变时复检。自动化流水线：新源导入 → 标注 30-40 条 golden queries（**唯一人工环节**，LLM 辅助标注待网关）→ `cmd/kbscore` dump 分数 → `tools/tune_thresholds.py` 网格搜索（零误伤硬约束 + 最大 no_answer + 最不激进 tie-break，emptiness 由双通道 top 分决定无需重跑检索）→ kbeval 确认排序指标 → 部署 env + CI 门禁（`kbeval -min-hit`）。tune_thresholds 在 luobu 集上复现人工分析（残留 q-noans-002 指向代码修复）；当前部署沿用人工确认的 0.65/0.58（工具建议的 0.5001/0.5709 更保守但未做排序验证）。

## 已决策待实施

### LLM 辅助打标（2026-12-29 决策，待排期）

先做**辅助工具**，验证接受率后再考虑进导入流程自动化。对应设计文档 §11.6 / Phase 2 的 LLM 建议队列。

- **Schema 无需改动**：`document_tags` 已有 `source='llm'` / `state='suggested'` / `confidence` / `confirmed_by/at`；检索过滤只认 `state='accepted'`（`internal/store/search.go`），未确认建议不污染过滤。
- **v1 范围**：admin 按 source/space 触发 → 取最小上下文（title + summary + heading paths + 正文前 ~1.5k tokens）→ 内部 LLM 网关（prompt 带受控词表，优先复用现有 tag，新词单独标记）→ 写 `source='llm', state='suggested'` → 文档详情页/审核队列一键接受或驳回。
- **约束**：confidence 只用于排序分诊，不作自动接受依据；不进同步热路径（独立任务、可断点续跑）；只碰 tags，暂不碰 `doc_type`/`domain`/`audience`；每批记录 model/version。
- **自动化晋升条件**：高置信度桶接受率 ≥ 90% 且样本量足够；自动化只对新导入 draft 文档自动接受高置信建议（发布环节仍有人审）；存量文档永远走队列；上线后持续抽样，接受率下跌即回退。
- **外部依赖**：内部 LLM 网关 base URL / 认证 / 可用模型列表（待确认，见下）。

## 仍待外部输入 / 决策

- 内部 LLM 网关（2026-12-29 已确认清单，来源 `Roblox/llm-gateway` 的 `litellm_config*.yaml`）：LiteLLM 网关，prod `https://llm-gateway.simulprod.com/llm-gateway-internal/v1`（`sapi lca-token -a rbx.prod.llm-gateway`），sitetest `https://apis.sitetest3.simulpong.com/llm-gateway/v1`（LCA token / `Roblox-Api-Key`）；OpenAI 兼容 API 面含 `/v1/chat/completions`、`/v1/embeddings`、`/v1/models`。**Embedding**：云端 `text-embedding-3-large/small`、`text-embedding-ada-002`、`gemini-embedding-001`；on-prem TEI/vLLM `intfloat/multilingual-e5-large`、`Alibaba-NLP/gte-large-en-v1.5`、`sentence-transformers/all-MiniLM-L6-v2`、`Qwen/Qwen3-Embedding-0.6B/4B`。**Chat**：Claude opus/sonnet/haiku 4.x–5.x、GPT 4.1–6.3 系列、Gemini 2.0–4.x、grok-4.6、o4-mini；on-prem kimi-k2.6/k2.7/k3/k31、glm-5.3、deepseek-v4.x、Qwen3.x、Llama、Mistral、gpt-oss-120b 等。设计负责人已确认：内部网关不算"外部 API"，embedding 走网关不违反数据安全约束（设计文档 §12.3 修订待回填）。**仍缺**：`sapi lca-token` 获取（本机无 sapi），拿到 token 后实测 `/v1/embeddings` 连通与延迟
- ~~真实 GitHub pilot repo + 只读 token~~（2026-12-29 完成：luobu_compute_notes 已导入验证，见上节；token 待吊销）
- 真实 Glean 实例与 token（目前 mock contract tests）
- ~~真实 golden queries 标注与 baseline~~（2026-12-29 完成：luobu 40 条分桶用例 + kbeval baseline，见 `eval/BASELINE.luobu.md`；hit@10=1.0、MRR=0.85、no_answer=0.25、权限零泄露）
- hybrid 任意新查询 100 QPS：需要 GPU / 横向扩展 embedding worker，或接受较低容量
- Okta OIDC / 标准 MCP OAuth（当前 dev identity + personal access token）
- K8s 清单尚未 apply 到真实集群；浏览器 UI 自动化未做
