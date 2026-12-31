[English](README.md) | **中文**

# AskQu 决策日志

*来自 AskQu 团队的、带数据的决策记录。AskQu 是一个自托管知识库——
带引用地回答、带权限地回答、没答案时诚实地拒答。*

这里每篇都从一个我们真正被问过的问题开始——dense 检索够吗？
为什么不直接 grep repo？这个索引值它的服务器吗？——以证据结束：
查询集、门禁和数字，包括那些不好看的数字。

<p class="index-date">2026-12-31</p>

- [两套语料，两个答案](2026-12-31-two-corpus-evaluation.zh-CN.md)
  <span class="teaser">公开基准说 dense-only 够用，真实团队的知识库说不行。两个都对。</span>
- [第二轮到底定下来了什么](2026-12-31-evidence-grades-for-technical-decisions.zh-CN.md)
  <span class="teaser">一个被证明，一个被否证，一个未证，一个连错都谈不上——以及为什么"没有数据"是合法答案。</span>
- [摘要的两个职能，和一个需要小心读的零](2026-12-31-summary-two-roles.zh-CN.md)
  <span class="teaser">我们测了摘要索引两个职能中的一个。数字是零——而对它的两种诱人读法都是错的。</span>
- [直接读 repo 的 agent vs 检索服务](2026-12-31-direct-read-vs-retrieval-service.zh-CN.md)
  <span class="teaser">为什么不直接让 agent 读 repo？我们跑了对照实验。比分 29/31 vs 31/31，而两个 miss 才是整个故事。</span>

<p class="index-date">2026-12-30</p>

- [代码默认值不是部署推荐](2026-12-30-defaults-are-not-recommendations.zh-CN.md)
  <span class="teaser">pilot 说 hybrid 必需，我们仍然没有改代码默认值——一场赌，带止损线。</span>
- [双通道、RRF，和我们拒绝造的那个路由器](2026-12-30-two-channels-rrf-no-llm-router.zh-CN.md)
  <span class="teaser">让 LLM 给查询选通道是时髦的设计。我们选择每个查询两个通道都跑。</span>
- [no_answer 的口径是空结果](2026-12-30-no-answer-means-empty.zh-CN.md)
  <span class="teaser">故意选的最严格拒答定义——它产出的 0.40 是路标，不是耻辱。</span>
- [机制优先于调阈值](2026-12-30-mechanism-over-threshold-tuning.zh-CN.md)
  <span class="teaser">一场带硬规则的网格搜索，把调参的念头杀死得干干净净，以后谁都不用再痒。</span>
- [relevance hint：拒答是消费层的职责](2026-12-30-relevance-hint-consumer-side-abstention.zh-CN.md)
  <span class="teaser">服务分不开"弱但真实"和"貌似合理但错误"，所以它出信号，不出判决。</span>
