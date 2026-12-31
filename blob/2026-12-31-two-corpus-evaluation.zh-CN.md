[English](2026-12-31-two-corpus-evaluation.md) | **中文**

# 两套语料，两个答案

<p class="essay-meta">2026-12-31 · 方法论</p>

*公开基准说 dense-only 检索够用，真实团队的知识库说它会摔倒。两边
说的都是真话——而这个分歧本身，成了整个实验最有用的发现。*

第二轮 pilot 开始之前，我们基本相信 dense-only 够用。这个信念有
凭据：公开集（`eval/open-docs`，约 870 篇 K8s/Prometheus/Helm/
PostgreSQL 文档、420 条查询）在 dense-only 下冻结了操作点，
holdout Hit@10 0.924。

然后我们把同一套系统对准一个真实团队的知识库：54 篇运维笔记、
70 条查询。结果 dense-only 当场败下阵来，dev Hit@10 只有 0.879，
而且失败的方式不是擦边丢分，而是整页的空结果。

<div class="scoreline">
  <div class="score"><span class="num">0.924</span><span class="label">dense-only · 公开集</span></div>
  <div class="score"><span class="num">0.879</span><span class="label">dense-only · 真实 repo</span></div>
  <div class="score"><span class="num win">1.000</span><span class="label">hybrid · 真实 repo</span></div>
</div>

## 零候选是怎么发生的

失败的查询全部属于同一类：标识符查询，比如集群 ID、机器名、
工单号、告警名。这些 token 从未在 BGE-M3 的训练数据里出现过，
模型只能给出低置信度的嵌入，得分全部落在 dense floor 之下。
floor 把它们滤掉之后，词法通道又没有开启，最后返回的候选数量
是零。也就是说，系统并不是把候选排错了序，而是从头到尾没能
产生任何候选。

公开集从未暴露这个问题，因为散文文档里几乎没有词表外标识符。
两套测试集说的都是真话，只是关于不同语料的真话。

## 给属性起个名字

于是我们不再问"哪个数字是对的"，改问"是哪种语料属性造成了
差异"。属性一旦有了名字——标识符密度——分歧就变成了一个可
检验的预测：标识符密集的语料会击穿 dense-only，散文为主的语料
则不会。这个预测是整个实验最有用的产出。

目前两套集的分工是：公开集继续充当可复现的回归门禁和可公开
数字的来源；真实语料的 pilot 在部署决策上权重更高，因为部署
面对的就是真实语料。pilot 的证据很薄——54 篇、70 条、单一
团队域——所以我们也小心地限定结论的边界："标识符密集语料
需要 hybrid"已经被证明，"所有语料都需要 hybrid"则没有。

证据的厚度也解释了代码默认值为什么没动。pilot 之后我们差点
把默认从 dense-only 翻成 hybrid，最后没有：默认值服务的是中位
部署，而我们中位的可复现证据仍然是散文为主的公开集；悄悄改
变每个现存部署的升级行为，也不是一个 54 篇证据的决定该做的
事。取而代之的是一个留给部署者的环境变量
（`KB_LEXICAL_MIN_SCORE=0` 即开启 hybrid），外加一根绊线——
再有两个真实语料 pilot 复现同样的结构性失败，默认值就翻转。

哪天部署语料的构成倒回散文为主，或者公开集长出标识符密集的
分区，这篇就该重写了。
