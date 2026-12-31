[English](2026-12-31-two-corpus-evaluation.md) | **中文**

# 两套语料，两个答案

<p class="essay-meta">2026-12-31 · 方法论</p>

*公开基准说 dense-only 检索够用，真实团队的知识库说它会摔倒。两边
说的都是真话——而这个分歧本身，成了整个实验最有用的发现。*

第二轮 pilot 开始之前，我们是信 dense-only 基本够用的。这个信念有
凭据：公开集（`eval/open-docs`，约 870 篇 K8s/Prometheus/Helm/
PostgreSQL 文档、420 条查询）冻结的 dense-only 操作点，holdout
Hit@10 0.924。

然后我们把同一套系统对准一个真实团队的知识库——54 篇运维笔记、
70 条查询——dense-only 直接摔倒：dev 0.879，而且失败不是擦边，
是整页的空结果。

<div class="scoreline">
  <div class="score"><span class="num">0.924</span><span class="label">dense-only · 公开集</span></div>
  <div class="score"><span class="num">0.879</span><span class="label">dense-only · 真实 repo</span></div>
  <div class="score"><span class="num win">1.000</span><span class="label">hybrid · 真实 repo</span></div>
</div>

## 零候选，不是候选错了

失败的查询全是同一类：标识符。集群 ID、机器名、工单号、告警名。
BGE-M3 没见过这些 token，只能把它们嵌进 dense floor 以下的低置信
雾里，floor 一滤，词法通道又没开，结果是零候选——不是候选错了，
是根本没有候选。

公开集从来没暴露过这个，因为散文里没有词表外标识符。两套测试集
说的都是真话，只是关于不同语料的真话。

## 给属性起个名字

于是我们不再问"哪个数字是对的"，改问"是哪种语料属性造成了差异"。
属性一旦有了名字——标识符密度——分歧就变成了预测：任何标识符
密集的语料都会击穿 dense-only，任何散文语料都能忍。这个预测才是
整个实验最有用的产出。

现在两套集的分工是这样的：公开集继续当可复现的回归门禁和可公开
数字的来源；真实语料的 pilot 在部署决策上权重更高，因为部署面对
的就是真实语料。pilot 的证据很薄——54 篇、70 条、单一团队域——
我们尽量不假装它不薄："标识符密集语料需要 hybrid"被证明了，
"所有语料都需要 hybrid"没有。

哪天部署语料的构成倒回散文为主，或者公开集长出标识符密集的分区，
这篇就该重写了。
