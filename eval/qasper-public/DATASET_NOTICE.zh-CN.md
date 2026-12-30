[English](DATASET_NOTICE.md) | **中文**

# QASPER validation 数据集说明

衍生自 **QASPER: A Dataset of Information-Seeking Questions and
Answers Anchored in Research Papers**(Dasigi 等,ACL 2021),版本 0.3。

- 官方页面:https://allenai.org/data/qasper
- 官方加载器:https://huggingface.co/datasets/allenai/qasper
- 许可证:**CC BY 4.0**(https://creativecommons.org/licenses/by/4.0/)
- Validation split:281 篇论文,1,005 个问题。
- `validation.parquet` 是从公开的 Hugging Face 镜像
  https://huggingface.co/datasets/kothasuhas/qasper 复制的官方
  validation split(`data/validation-00000-of-00001.parquet`),
  通过下方的 SHA-256 固定。字段结构与官方 0.3 版 train/dev JSON 一致。
- `validation.parquet` 的 SHA-256:
  `3c4e310878707716235e2a1b79805bfbb3d1b9b5f184e2b2a3eaac62477d1474`

引用:

```text
Dasigi, P., Lo, K., Beltagy, I., Cohan, A., Smith, N. A., & Gardner, M. (2021).
A Dataset of Information-Seeking Questions and Answers Anchored in Research
Papers. In Proceedings of NAACL-HLT 2021.
```
