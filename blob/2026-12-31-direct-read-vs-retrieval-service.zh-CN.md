[English](2026-12-31-direct-read-vs-retrieval-service.md) | **中文**

# 直接读 repo 的 agent vs 检索服务：检验零假设

<p class="essay-meta">2026-12-31 · 已决策——产品定位</p>

*每个知识库产品头顶都悬着同一个不舒服的问题：为什么不直接让
编程 agent 读 repo？如果这条路够用了，AskQu 解决的就是一个
不存在的问题。所以我们把这场对比真跑了。*

agent 手上已经有 `ls`、`grep` 和文件读取；在小而整洁的仓库上，
这看起来够了。与其争论，不如实验：从 pilot 查询集抽了 31 例
样本（exact 8、fuzzy 8、mixed 8、ambiguous 7），让四个子 agent
扮演直接读取方案——只有导航、grep 和读文件，每问最多 8 跳，
必须指名一篇答案文档。同样的问题问 AskQu 的 hybrid 检索。

## 比分

<div class="scoreline">
  <div class="score"><span class="num win">31/31</span><span class="label">AskQu hybrid</span></div>
  <div class="score"><span class="num">29/31</span><span class="label">direct-read · 平均 2.9 跳</span></div>
</div>

| bucket | direct-read | AskQu |
|---|---|---|
| exact | 6/8 | **8/8** |
| fuzzy | 8/8 | 8/8 |
| mixed | 8/8 | 8/8 |
| ambiguous | 7/7 | 7/7 |

## 两个 miss 的解剖

比比分更有意思的，是失败的方式。两个 miss 都是词表外标识符
查询——和击穿 dense-only 检索的是同一类。两次 grep 都完成了
任务，在多篇文档里命中了标识符；失败发生在那之后的判断上。
有一次，agent 选了一篇框架写着"操作前请先读这个"的 runbook，
而不是故障真正的主文档，因为那篇 runbook *听起来*更权威。

还有一点值得注意：agent 们 8 题答了 8 题，零弃答——包括答错
的两题。这种"自信地错"，正是我们在所有没有分数信号的系统上
一再看到的失败模式。

## 结构性清单

剩下的弱点都属于结构性的问题。direct-read 没有任何拒答
信号。它每问 2.9 跳之所以可能，是因为这个特定的 repo 维护着
一份人工策展的导航索引，按主题点名候选文档——没有索引的仓库
成本高得多，而索引本身会腐化。每个问题要花大约三次 LLM 往返，
而不是一次毫秒级 API 调用；语料到几千篇时，全库 grep 就塞不进
上下文窗口了。ACL 则完全没有：有 repo 权限就能看到一切，这在
跨团队边界下足以直接否决这个方案。也没有遥测——没有东西可
审计、可度量、可对着改进。

## direct-read 占优的地方

公平起见也要说：零基础设施；永远读到最新（没有同步延迟）；
agent 已经在 repo 里工作时它是免费的。一个人、一个 repo、没有
权限边界，它是完全合理的默认。

## 护城河

我们的结论：竞争对手不是 grep——是 grep 加一个自信的叙述者。
检索的护城河从来不是"找到"（谁都找得到），而是歧义下的排序、
在没有答案时说"这里没有"、以及执行谁可以看什么。exact 桶是两
种朴素基线一起失败、hybrid 独胜的位置——这轮 pilot 最硬挣来
的证据。哪天 agent 导航工具有了实质进步——repo 自带维护中的
语义索引，或者 agent 能给自己的 grep 命中排序——我们会用新
样本重跑这场对照。
