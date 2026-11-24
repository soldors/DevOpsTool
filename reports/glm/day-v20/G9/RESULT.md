# G9 · 选择下载路径时会话改变 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G9-run.log

## 结论（注入范围注明：选择器注入，会话状态注入，传输真实回环）

- 注入选址后会话改变（gen 2→3 + 断开）→ **startDownload 的 stillCurrent 校验阻止失效传输**：无传输、目标文件未创建、零残留。
- 恢复：重连（信任已确认直连）→ 独立目录真实下载成功（g9-content 字节一致）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV20G9SelectorSessionChanged' -v` → exit 0。

（检查点前移。）
