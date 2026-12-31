[English](AGENTS.md) | **中文**

# AGENTS.md — AskQu 项目指南

修改 AskQu 前请先阅读本文件。然后阅读：

1. [HANDOFF.md](HANDOFF.md) —— 当前会话状态、最新决策、后续步骤
2. [docs/askqu-design.md](docs/askqu-design.md) —— 总体设计
3. [docs/eval-dataset-v1-plan.md](docs/eval-dataset-v1-plan.md) —— 公开/私有评估方法

## 硬性约束

- 文档采用双语维护（用户决定 2026-12-30）：静态文档包含英文规范版本
  `X.md` 和中文版本 `X.zh-CN.md`，两者在顶部互相链接。创建或修改静态
  文档时，必须在同一次提交中更新**两个**版本。豁免：活文档
  （`HANDOFF.md`、`PROGRESS.md`）以及 `eval/open-docs/sources/` 下的
  第三方语料（受许可约束的 fixtures）。
- 公开仓库：**不要**提交内部团队文档、内部域名/URL、真实用户查询日志、
  密钥、令牌或私有试点数据。
- 不要在代码、文档或提交中的任何地方重新引入此前已移除的内部品牌/名称
  或内部地址。
- 公开测试只能使用公开许可的语料、公开基准，以及项目自建的
  Apache-2.0 fixtures。
- 不要将 OpenViking 基准代码复制到本 Apache-2.0 仓库中（OpenViking 采用
  AGPL-3.0 许可）。只能在其各自许可下复用其公开数据集。
- 绝不要在冻结的 holdout 集上调优阈值/权重。保持 dev 集与 holdout 集
  在文档和时间上互不相交。不要使用检索输出来定义 gold labels。
- 不要打印或提交 GitHub token。如凭据不可用，请向用户询问。
  不要 force-push。

## 项目地图

- Go API/MCP：`cmd/`、`internal/`
- Web UI：`web/`
- 评估框架与公开数据集：`eval/`
- 决策日志（博客式，每决策一文件）：`blob/`；写作规范（读者、
  文风、脱敏）见 `blob/CONTRIBUTING.md`——新增或修改条目前必读
- 当前评估方法/计划：`docs/eval-dataset-v1-plan.md`
- 背景/状态：`PROGRESS.md`、`docs/mvp-acceptance.md`
- 部署：`compose.yaml`、`deploy/`
- 管理员指南：`docs/ADMIN_GUIDE.md`；用户指南：`docs/USER_GUIDE.md`

## 常用检查

```bash
export GOCACHE=$PWD/.cache/go-build GOMODCACHE=$PWD/.cache/go-mod \
  GOPATH=$PWD/.cache/gopath GOSUMDB=off GOTOOLCHAIN=local
go test ./...
```

评估命令以及本地一次性数据库/embedding 环境的搭建方法见
[`eval/README.md`](eval/README.md) 和 [HANDOFF.md](HANDOFF.md)。

接手工作时：查看 `git status`，阅读 `HANDOFF.md`，保持提交范围聚焦，
运行相关检查，并在交接前更新 `HANDOFF.md`。

## 交接协议（必须遵守）

本仓库由不同环境中的不同 agent 协作开发。仓库本身（尤其是
`HANDOFF.md`）是唯一事实来源；不要依赖聊天记忆、本地缓存或其他
agent 的上下文。

在每个任务**开始**时：

1. 运行 `git status` 和 `git log -5 --oneline`；记录当前分支、最新提交
   以及任何未提交的更改。绝不要覆盖无关的更改。
2. 阅读 `AGENTS.md`、`HANDOFF.md` 以及与任务相关的设计/计划文档。

在**每个工作项结束时** —— 包括仅文档的工作、调查和被阻塞的尝试，
而不仅仅是代码更改：

1. 在结束前更新 `HANDOFF.md`。它必须反映当前的真实情况：
   - 最后更新日期、最新提交和工作区状态
   - 当前任务/目标及状态（`done` / `in progress` / `blocked`）
   - 已完成的内容、关键结果和做出的决策
   - 实际运行的验证（测试/命令及结果）
   - 确切的后续步骤、未决问题和具体的阻塞点
   - 环境或凭据方面的注意事项（绝不包含机密值）
2. 保持交接内容简洁且最新：替换过时的条目，而不是无休止地追加。
   包含新接手的 agent 所需的文件路径/命令。
3. 将 `HANDOFF.md` 的更新与其所描述的工作一起提交。除非用户明确要求
   WIP，否则不要留下未提交的更改；如果 WIP 不可避免，在 `HANDOFF.md`
   中记录未提交的路径及原因。
4. 如果被阻塞，仍要记录阻塞条件、已尝试的方法，以及下一步要检查的
   确切命令/文件。
5. 如果没有代码更改，仍要刷新交接状态（过时的交接是一个 bug）。
