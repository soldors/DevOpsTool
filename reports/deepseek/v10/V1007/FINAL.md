# V1007 · 实验 UIA 原生 provider 与真实客户端 · FINAL（D1111–D1160）

## 摘要

- 起始 `v10-V1007-start` = `ec17464`（= V1005-end）；结论：50 轮，PASS 42 / PARTIAL 8（真实 UIA 客户端/读屏/Win7/多屏环境缺失）/ BLOCKED 0。
- 环境：桌面未锁屏；OS Win11 内核 26300；UIAutomationCore.dll available=true。

## 参考出处（R07）

- DevTools `layout/shell.go` `layoutNavItem`（导航可读名）+ `datagrid_focus_test.go`（焦点测试法）。
- 本线实现：`cmd/opstool/ui_v10_a11y_windows.go`（新增，本线所有）—— `providerShouldActivate()`（实验开关+DLL 双门）、`handleGetObject(wParam,lParam)`（WM_GETOBJECT 路由 UiaRootObjectId 0xFFFFFFE7 / OBJID_CLIENT 0xFFFFFFFC，其余交 DefWindowProc）、`providerSupportedClients()`。数据源 v9 `enumerateA11y`/`a11yParent`/`ChildAt`/`ScreenBounds`/`VisibleTree`/`ScaleRect`。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go test ./...` | 0/0 | 通过（0 FAIL） |
| `go test -run 'TestV1007|TestV907|TestV807'` | 0 | PASS |
| `-uia-probe` | 0 | available=true |
| `GOARCH=amd64 go build` | 0 | sha256 `C716C194904B84A8C74DC6C8A8F934AAA3EBADCE0151105C1157B7DFD33A35C7` |
| `GOARCH=386 go build` | 0 | sha256 `068CA5D6AD32E94E3460C351A342C16C09203FC714544C37A46A608A7B77944C` |
| `-paintprobe` / `-smoke gdi/d2d` | 0 | PASS |

## 证据与十组 SHA

`checks/D1111-*.log`…`D1156-D1160.md`、`D1153-paintprobe.log`、`D1154-*.log`。
十组 SHA：`603cede`(D1111-1115) `5c4278f`(D1116-1120) `063e29a`(D1121-1125) `1c07e0a`(D1126-1130) `f3e9e85`(D1131-1135) `5ccdf85`(D1136-1140) `05e5a51`(D1141-1145) `ef3aa65`(D1146-1150) `76dfad9`(D1151-1155) `f71f038`(D1156-1160)。

## 验证层级（严格区分）

- **模型 + DLL 探针**（`enumerateA11y`/`-uia-probe`/gate）：本机 PASS。
- **真实 COM provider（WM_GETOBJECT + IRawElementProviderSimple vtable）**：本线提供 gate + handleGetObject 决策；完整 vtable 由 Codex 接线（INTEGRATION 最小 diff）。
- **真实 UIA 客户端（Inspect）/读屏（Narrator）/Win7/多屏**：PARTIAL（无挂载 provider 客户端 / 环境缺失，见各 checks）。

## 待实机 / 待 Codex

- Codex：接 `providerFromEnum`（v9 `enumerateA11y` → IRawElementProviderSimple），在 `nativeWindowProc` 加 `case wmGetObject: if d.handleGetObject(...) { return UiaReturnRawElementProvider(...) }`。
- 真机：Inspect/读屏枚举、Win7 SP1、负坐标多屏。
