# C3200 语料、真库矩阵与未支持声明

## 语料入口

- 新语料与属性：`internal/core/sqltext/v31_sqltext_test.go` 的 `TestV31C31SQL`。
- 既有语料：`TestDay27C7DeterministicCorpus`、`TestDay27C7BoundedRandomScripts`、`TestDay27C3PostgresDialectBoundaries`、`TestC3SelectionEndInsideUTF8`。
- 真库对照：`internal/adapters/postgres/v31_sqltext_live_test.go` 的 `TestV31C31Dialect`。

## PG15.3 / PG16.3 矩阵

| 范围 | 结果 |
| --- | --- |
| 普通/E 字符串、quoted identifier、中文 dollar、位置参数 | 切片一致，真库执行值一致 |
| hint 注释、WITH、DO 块 | 词法边界正确；DO 写操作仍被权限拒绝 |
| psql `\dt` | 客户端不解释，驱动语法失败 |
| COPY FROM STDIN | 最小角色 ErrPermission，数据不变 |
| 末尾 NBSP | 客户端保留原字节，驱动拒绝 |
| Locate 选中片段 | 两库同区间 `[10,38)`，同值 `选中;值` |

## 明确未支持/不扩大范围

- psql 反斜杠元命令不是 SQL，不由客户端执行。
- U& Unicode 转义字符串未实现专门词法器；保持既有 PostgreSQL 驱动反馈。
- COPY 协议交互不由通用结果扫描器解释；只读权限仍由账号/会话保证。
- DO/存储过程只做词法切片，不解析过程体语义。
- Unicode 空白不静默裁剪；NBSP 等由 PostgreSQL 驱动决定。
- `Diagnose` 只报告未闭合字符串、标识符、dollar、块注释，不是完整 SQL 语法验证器。

## 构建产物

- amd64 SHA256：`edb6db5b50d042f1280409796158274b8440d41b9009b2dad923dcef0bfb2a70`。
- x86 SHA256：`d28e07468326080cc614f17cb17646a3f665c82a1ff8104ee1a34564b1beaf7a`。
- 路径：`.cache/v31-core-build/C31-02/`（工作树外）。
