# G7 · SSH 往返断线和焦点恢复 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G7-run.log

## 结论（双回环真实 SSH）

- 双机（node-a/node-b）预确认信任 → 真实连接/主动断开（真实断开路径 disconnectSSH）→ **会话代次递增 2→3**（旧代次事件按守卫丢弃语义成立）。
- 切换 B 机重连 → sshConnected；变更阻断卡关闭（Esc/拒绝）→ 焦点回落（prompt 关闭无残留）。
- 注入时序与真实前台会话分层：连接/断开/重连均为真实回环协议；焦点卡为状态机注入。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV18G7ReconnectGenerationFocus' -v` → exit 0。

（检查点前移：独立提交。）
