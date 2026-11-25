# C3148 Core 包测试与 vet

- 运行范围：`internal/core/result`、`export`、`sqltext`、`exec`、`browse`、`connect` 与 `internal/adapters/postgres`。
- JSON 模式、`-count=1`、`CGO_ENABLED=0`；原始事件见 `C3148-tests.jsonl`。
- 命名测试/子测试通过数：253。分包计数：result 61、export 66、sqltext 48、exec 21、browse 9、connect 14、postgres 34。
- 代表性子测试：`TestV31C31Paging/C3115`、`TestV31C31Connect/C3124`、`TestV31C31Columns/C3140`、`TestIdentityKeysAreStableAndLengthSafe`。
- vet 对同一范围执行成功，输出文件 `C3148-vet.txt` 为 0 字节。
