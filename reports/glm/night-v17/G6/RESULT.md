# G6 · API 方法切换与正文草稿边界 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G6-run.log

## 结论

- **切换前后实际方法**：r1 置 POST，切 r2 再切回，a.method 保持 POST（随工作稿恢复）。
- **请求 ID / 草稿保留状态**：多行中文正文（38 字节，含换行与中文键值）随请求 ID r1 隔离——切换瞬间 r2 body 为空（不串稿），切回 r1 正文逐字节恢复。
- **回环收到的体长与摘要**：切回后真实发送 POST → httptest 回环收包体长 38 与 SHA256=`9046c4a1…d24e88` 均与草稿一致（冻结请求按现有 snapshotAPIRequest 口径）。
- **回环响应**：code 200 落 UI。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G6MethodSwitchBodyDraft' -v` → exit 0（见证据日志）。

## 观察值

- 服务端收包 = 工作稿正文（非空串/非 r2 草稿），新旧草稿未误写为同一请求。

## 补测条件

无（GET/HEAD 等其余方法循环切换由既有 v602 回归覆盖）。
