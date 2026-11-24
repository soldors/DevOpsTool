# G2 · 另存为期间的会话与路径归属 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G2-run.log

## 结论（选址回调注入 gen 变化 → stillCurrent 守卫生效）

- 真实回环连接 + 抽屉列表 + 下载入口点击 → 选址回调返回路径前递增 `sess.gen`（模拟断开/重连/切会话）。
- stillCurrent 守卫检测 gen 不匹配 → 传输**不发起**：sftpTrans 为 nil、目标文件不存在、零临时残留。
- 现有契约保持：只有 gen/directoryGen/sftpPath 三条件均匹配时传输才继续。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV29G2SaveAsSessionPathOwnership' -v` → exit 0。

## 补测条件

无（注入选址先验；专用前台另存为三步留 G21/G22）。
