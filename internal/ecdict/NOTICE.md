# ECDICT 本地词典数据

本项目内置了 [skywind3000/ECDICT](https://github.com/skywind3000/ECDICT) 的本地英汉词典数据。

- 来源：`https://github.com/skywind3000/ECDICT`（`master` 分支，2026-11-02 的提交 `39cfb9672c0906b63569e0453c2e6abfb9ab182a`）
- 原始数据：`ecdict.csv`，770611 条词条
- 许可：MIT License，见同目录 [LICENSE](LICENSE)
- 精简方式：仅保留 word、phonetic、translation、definition、exchange、tags 六个字段，转换为按小写单词主键索引的 SQLite 数据库，并以 gzip 压缩为 `data/ecdict.db.gz`
- 运行时第一次使用“添加单词”时会解压到 `%APPDATA%\PetVocab\ecdict-v1.db`，随后完全离线查询

ECDICT CSV 的 `pos`、`detail`、`audio` 字段基本为空；本项目从中文释义的行首词性标记（如 `n.`、`vt.`、`a.`）和 `exchange` 词形变化字段中提取词性与用法信息。整句例句目前不在 ECDICT CSV 数据中，详情会显示音标、词性、中英文释义、词形变化和考试标签。
