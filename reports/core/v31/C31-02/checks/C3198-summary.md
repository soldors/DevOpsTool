# C3198 live 标签编译与运行门控

- amd64 `live` 标签测试二进制：sqltext 与 postgres 两包均编译成功，构建日志 0 字节。
- 未设置 `OPSTOOL_PG_LIVE=1` 时运行 `TestV31C31Dialect`，明确 SKIP，见 `C3198-live-skip.txt`。
- 编译成功不等于真库运行；PG15/PG16 实跑证据见 C3152、C3166、C3174、C3176–C3180、C3191/C3192/C3194。
