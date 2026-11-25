# C3150 可重复夹具与交接索引

## 夹具

- 源码：`internal/adapters/postgres/v31_catalog_live_test.go`。
- PG15.3 默认二进制：`C:\Program Files\PostgreSQL\15\bin`；覆盖变量 `OPSTOOL_V31_PG15`。
- PG16.3 默认二进制：`D:\Codes\DevOpsTool\.cache\night-v30\c44-integration\pg16-binaries\bin`；覆盖变量 `OPSTOOL_V31_PG16`。
- 门控：`live` 构建标签与 `OPSTOOL_PG_LIVE=1`。
- 每版本使用 `opstool-v31-pg15-*` / `opstool-v31-pg16-*` 临时根、独立数据目录、回环临时端口；`pg_ctl stop -m fast` 后删除根目录。
- 种子定义：`v31SeedStatements`；脚本摘要与清理断言见 C3110。

## 本包入口

- 目录基线：`TestV31C31Catalog`。
- 分页：`TestV31C31Paging`。
- 连接/权限/TLS：`TestV31C31Connect`。
- 列/取消/身份：`TestV31C31Columns`。
- 组合交付：`TestV31C31Final`。

## 本地产物

- amd64：`D:/Codes/DevOpsTool/.cache/v31-core-build/C31-01/opstool-amd64.exe`，SHA256 `1abeb3dbb2f53f1e60bfd7b48d4b1069aad4a09456ad91628c0d976ae0259377`。
- x86：`D:/Codes/DevOpsTool/.cache/v31-core-build/C31-01/opstool-x86.exe`，SHA256 `7d783a7a5cc8ebefedd28aa392a2c099f894c5b8587e4e809df0ea5c92f9e291`。
- 候选未放入 Git 工作树；跨机器复跑需提供对应版本的 PostgreSQL 二进制或设置两个覆盖变量。
