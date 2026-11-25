# C3189 amd64 / x86 语料摘要对照

- amd64 与 x86 测试二进制均执行 `TestV31C31SQL/C3189`。
- 摘要完全一致：

```text
0:8:SELECT 1;10:18:SELECT 2;|0:17:SELECT '中😀;';19:49:SELECT $标签$甲;乙$标签$;|0:20:SELECT 1 AS foo$bar$;43:51:SELECT 2;|0:16:SELECT E'a\'b;c';18:27:SELECT $1;|
```

- 原始输出：`C3189-amd64.txt`、`C3189-x86.txt`。
- 二进制留在工作树外 `.cache/v31-core-build/C31-02/`。
