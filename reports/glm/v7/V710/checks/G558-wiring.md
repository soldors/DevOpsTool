# G558 · 跨线接线复验入口（按优先级）

| 优先 | 接入点 | 最小 diff | 复验 |
| --- | --- | --- | --- |
| 1 | interaction_windows.go：api-pkey/pval/pdel/padd + 打字路由 + Enter api-url | v6 G285 清单 | 资产—API 参数表点击/打字 |
| 2 | interaction_windows.go：trace-row→traceRowOpenByIndex、trace-detail-close、trace/audit 翻页、Esc | v6 G345 清单 | 追踪详情/翻页 E2E |
| 3 | chrome_windows.go conn-save demo 分支调 connDialogValidate + demo 资产 NewID | v6 G374 清单 | demo 保存→资产出现 |
| 4 | native/chrome WM_CLOSE → sshShutdownAll(d, 3s) | v7 G468 清单 | 关窗后句柄归零、探针退出正常 |
| 5 | 可选：ssh-sess-close Enter 白名单、histrow addFocus、URL 鼠标定位光标 | 各包清单 | 键盘链路 |

每项接入后重跑：各包 INTEGRATION「复验命令」+ 对应 E2E 步骤。
