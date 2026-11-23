# V1103 · UIA 动作、焦点与读屏实验 · FINAL（D1261–D1310）

## 摘要

- 起始 `v11-V1103-start`=`b4c4748`（=V1101-end）。结论：50 轮，PASS 26 / PARTIAL 24 / BLOCKED 0。
- 环境：Win11 内核 26300；外部 UIA 客户端可用；默认 GDI 正常。

## 结论（按 decision 分阶段）

- 现有窗口动作/模态焦点/会话代次/焦点链/默认回退等**可独立复验项**以 INJECT/LOCAL 验证 PASS。
- **依赖外部 UIA Invoke / ControlPattern Stop / Inspect / Narrator 读屏**且无本应用真实证据的项目标 PARTIAL（Go provider 子树/Invoke 未接通；参考 C++ 已验平台可行）。Codex 独立处理正式 COM 接线。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0/0/0 | 0 FAIL |
| 动作/焦点定向（TestD53/D51/V601/V903/V1007/V807） | 0 | 25 PASS |
| `-keyboardprobe` / `-smoke gdi/d2d` | 0 | PASS |

## 证据与十组 SHA

`checks/D1261-D1265.md`…`D1306-D1310.md`、`D1266-D1295-action-focus-tests.log`、`D1286-keyboardprobe.log`、`D1307-*.log`。
十组 SHA：`03bc1e9 f2c6f4a 9d72605 57c1f93 3c30cbc 89f3b7c 2b01a07 5748410 e35169a 6b0d28e`。

## 待验（PARTIAL 24 项见 CSV）

- 外部 UIA Invoke/Stop/焦点读回/Inspect/Narrator 读屏（D1265/1266/1268/1270/1271/1272/1275/1276/1278/1279/1281–1285/1287/1288/1291/1293/1294/1296/1297/1298/1306）——PARTIAL：Go provider 子树/pattern 需按 C++ 参考接 Codex 后，用外部客户端复验。
