# C3799 · 失败对照表
| 阶段 | 注入方式 | 现象 | 错误分类 | 恢复 |
| flush | 写错误 | 目标不变、无残留 | internal | 直接重试 |
| sync | 同步错误 | 目标不变、无残留 | internal | 直接重试或换盘 |
| close | 关闭错误 | 目标不变 | internal | 重试 |
| rename | 提交失败（目标被占用） | 旧目标保留 | permission/state | 释放占用后重试 |
| 取消（写中） | Cancel | 目标不变、临时清理 | canceled | 重新发起 |
对应用例：`TestC3771DiskAndWriteFailures`、`TestC3772`–`TestC3775`、`TestC3776`–`TestC3780`。

