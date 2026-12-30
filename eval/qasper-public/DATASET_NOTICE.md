**English** | [中文](DATASET_NOTICE.zh-CN.md)

# QASPER validation dataset notice

Files derived from **QASPER: A Dataset of Information-Seeking Questions and
Answers Anchored in Research Papers** (Dasigi et al., ACL 2021), version 0.3.

- Official page: https://allenai.org/data/qasper
- Official loader: https://huggingface.co/datasets/allenai/qasper
- License: **CC BY 4.0** (https://creativecommons.org/licenses/by/4.0/)
- Validation split: 281 papers, 1,005 questions.
- `validation.parquet` is the official validation split copied from the public
  Hugging Face mirror https://huggingface.co/datasets/kothasuhas/qasper
  (`data/validation-00000-of-00001.parquet`), pinned by SHA-256 below.
  The field structure matches the official version 0.3 train/dev JSON.
- SHA-256 of `validation.parquet`:
  `3c4e310878707716235e2a1b79805bfbb3d1b9b5f184e2b2a3eaac62477d1474`

Citation:

```text
Dasigi, P., Lo, K., Beltagy, I., Cohan, A., Smith, N. A., & Gardner, M. (2021).
A Dataset of Information-Seeking Questions and Answers Anchored in Research
Papers. In Proceedings of NAACL-HLT 2021.
```
