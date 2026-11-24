# day-v27 Core 联审

来源 `day-v27-core` @ `3749a00`，派发基线 `ae1d0a8`。十项收件均 READY，来源状态为 9 PASS、1 PARTIAL。主线接收 Core 源码和定向回归，并修复 C9 涉及的 PostgreSQL 适配器。原始报告保留在来源工作树。

## 主线改动与复验

- **视图与 CSV。** Core 视图把缺列按 NULL 比较，时间等值按实际时刻；混合数值排序复用每次比较的解析结果。CSV 临时文件按 Flush、Sync、Close、Rename 顺序提交。复验写入、落盘和关闭错误的文件保护，以及同步、异步导出的取消、提交边界和重试。
- **PostgreSQL 分词。** 复审额外确认 `foo$$bar$` 的连续美元符会吞掉语句边界，符号形态的 dollar tag 会把文本里的分号误切。修复按 PostgreSQL 词法消费整个未引用标识符，标签识别接受非 ASCII 字节。PG16 回环确认 `foo$$bar$` 与 `$😀$` 两个新增场景均正确分割，现有 Unicode、反斜杠转义、嵌套注释及参数用例通过。 [PostgreSQL 16 词法规则](https://www.postgresql.org/docs/16/sql-syntax-lexical.html) · [扫描器源码](https://github.com/postgres/postgres/blob/REL_16_STABLE/src/backend/parser/scan.l)
- **C9 时间精度与时区。** 修前复跑得到 `2024-01-01 07:30:00`，UTC 等值返回 0 行，CSV 只有表头。适配器现在将 `timestamptz` 输出为 UTC RFC 3339 文本 `2023-12-31T23:30:00Z`，保留微秒与时区语义；无时区 timestamp 和 date 沿用现有文本格式。PG16 回环验证 UTC、+01:00 和 +08:00 的同一时刻均匹配 3 行；从 CSV 读回顺序 `same, precise, base`，精确 NUMERIC 原值一致。

## 门禁

主线复跑全量 Go 测试、常规及 live 的 vet、amd64/x86 构建、x86 定向用例、CPU 1/2/4 导出压力和 SQL 分词 fuzz。C3、C9 与既有七项 PostgreSQL 回环测试均通过。Race detector 在来源环境未完成，所需 C 编译器在当前终端也未找到。该项单列为工具链缺口。
