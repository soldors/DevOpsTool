# C3591 PostgreSQL 二进制收件

| 主版本 | 实际版本 | 本地来源 | PE | SHA256 |
| --- | --- | --- | --- | --- |
| PG15 | `postgres (PostgreSQL) 15.3` | `C:/Program Files/PostgreSQL/15/bin/postgres.exe` | PE32+ x86-64 | `b6674478bb38ebfed4dbb9ed759265125198b09fef71777e9d48aeaf2cf0287e` |
| PG16 | `postgres (PostgreSQL) 16.3` | `D:/Codes/DevOpsTool/.cache/night-v30/c44-integration/pg16-binaries/bin/postgres.exe` | PE32+ x86-64 | `fbbeed4b570cc50649042b066fa4779ee0b010d84677b6b1aea64d9c87cbe3f0` |

可重跑输入：

```text
"/c/Program Files/PostgreSQL/15/bin/postgres.exe" --version
"D:/Codes/DevOpsTool/.cache/night-v30/c44-integration/pg16-binaries/bin/postgres.exe" --version
sha256sum "/c/Program Files/PostgreSQL/15/bin/postgres.exe" "D:/Codes/DevOpsTool/.cache/night-v30/c44-integration/pg16-binaries/bin/postgres.exe"
file "/c/Program Files/PostgreSQL/15/bin/postgres.exe" "D:/Codes/DevOpsTool/.cache/night-v30/c44-integration/pg16-binaries/bin/postgres.exe"
```

回环夹具默认读取这两个目录，也可用 `OPSTOOL_V33_PG15`、`OPSTOOL_V33_PG16` 显式覆盖。版本观察同时出现在 `C3556-C3560-permissions-readback.jsonl`：PG15 `150003`、PG16 `160003`。
