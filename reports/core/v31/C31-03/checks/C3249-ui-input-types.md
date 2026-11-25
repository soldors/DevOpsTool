# C3249 · UI 排序/筛选输入类型交接

## Core 契约

- 排序列使用零基位置 `column`，不使用显示名；重复列名必须保持位置身份。证据：`internal/core/result/view.go:31`、`internal/core/result/view.go:97`。
- 排序请求为 `{"column":0,"desc":false}`；多键按数组顺序比较，同值保持快照原序。
- 筛选请求为 `{"column":1,"op":"ge","value":"10"}`；值始终传字符串，不在 UI 转 float64。证据：`internal/core/result/view.go:53`、`internal/core/result/view.go:127`。
- 操作符固定为 `eq/ne/contains/prefix/gt/ge/lt/le/is-null/is-not-null`；NULL 只响应两个 null 操作符。
- `RowID` 为 `r<原始行号>`，排序、筛选、分页后不变；消费端用 `RowIndexOf` 判断选中行是否仍可见。证据：`internal/core/result/view.go:28`、`internal/core/result/view.go:189`。

## PostgreSQL TypeName 分类

| TypeName 示例 | Core 比较语义 | UI 输入建议 |
| --- | --- | --- |
| `int2/int4/int8/bigint/serial/bigserial/oid` | 精确十进制 | 保留原始整数字符串 |
| `numeric/decimal/money` | 精确十进制，支持超长指数 | 禁止数值控件回写，保留原始文本 |
| `float4/float8` | 按可解析十进制精确比较 | 保留驱动输出文本 |
| `timestamp/timestamptz/date/time/interval` | 可解析值按实际时刻，非法文本排后 | 传 ISO/数据库文本，不预先本地解析 |
| `bool/boolean/text/uuid/jsonb/bytea/未知类型` | UTF-8 字节序；文本谓词大小写不敏感 | 按文本处理，不猜测数值 |

类型识别入口：`internal/core/result/view.go:296`、`internal/core/result/view.go:306`。快照 TypeName 来自 PostgreSQL 字段描述：`internal/adapters/postgres/snapshot.go:35`。

## DeepSeek 接线注意事项

1. 列选择器保存 `column + TypeName` 快照；重跑结果后按位置重新绑定，不沿用旧显示名。
2. 数值筛选值使用文本框；空值与空字符串分别提交 `is-null` 和 `eq ""`。
3. 排序状态只提交键数组；清空排序调用视图 Reset，同时恢复源序与全部行。
4. 选中项保存 RowID；筛选后若 `RowIndexOf` 返回 false，消费端应清除可见选择，但不得改写快照。
5. 本交接不要求公共窗口过程、输入路由或全局状态改动；这些仍归 Codex 共享接线。
