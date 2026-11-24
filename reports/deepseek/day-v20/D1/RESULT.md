# D1 · UIA 属性通知双架构调用验证 · RESULT

Status: PASS

Evidence: SOURCE|checks/D1-ref-x64.log
Evidence: SOURCE|checks/D1-ref-x86.log
Evidence: INJECT|checks/D1-abi-x64-tests.log
Evidence: INJECT|checks/D1-abi-x86-tests.log

## 结论

- 从 day-v19 的**按值 VARIANT 缺陷**着手，修正为正确 ABI 并用"原生调用对照 + Go 双架构实测"分别验证（R07）：
  - **原生已知正确对照**（`checks/d1-notify-ref.cpp`，MSVC 编译 x64/x86 实跑）：`sizeof(VARIANT)` x64=24 / x86=16，`offsetof(boolVal/bstrVal)=8`，`VARIANT_TRUE=-1`；`UiaRaiseAutomationPropertyChangedEvent`(BOOL TRUE→FALSE、BSTR 旧→新) 与 `UiaRaiseStructureChangedEvent`(provider, type, int* rt, len) 三调用均 `hr=S_OK(0x0)`。
  - **Go 修正实现**（本线 `ui_v20_a11y_notify_*.go`）实测两架构：VARIANT 布局 24/16、偏移 8、`VARIANT_TRUE=-1` 与原生一致；BOOL/BSTR(Name)/Structure 三调用返回 `S_OK(0x0)`，与原生对照一致。
- 缺陷根因（day-v19 联审）已修：①VARIANT 按值调用（原传指针）；②`VARIANT_TRUE` 应为 -1（原写 1）；③结构事件改用专用 4 参 `UiaRaiseStructureChangedEvent`。
- 生产候选沿用现有纯 Go 构建（无 C++ 依赖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x86-64（build 机器）。原生对照用 VS2022 MSVC 编译 x64/x86；Go go1.26.1 GOARCH=amd64/386。UIAutomationCore.dll 可用。

## 已验（原生对照，`checks/D1-ref-x64.log` / `D1-ref-x86.log`）

- x64：`sizeof(VARIANT)=24 offset 8 VARIANT_TRUE=-1`；`raise_bool_hr=0x0 old=-1 new=0`、`raise_name_hr=0x0`、`raise_structure_hr=0x0`。
- x86：`sizeof(VARIANT)=16 offset 8 VARIANT_TRUE=-1`；三 raise 均 `0x0`。

## 已验（Go 双架构，`checks/D1-abi-x64-tests.log` / `D1-abi-x86-tests.log`，各 4 PASS）

- `TestD20VariantLayoutMatchesNative`：sizeof/offset/VARIANT_TRUE 与原生对照一致（x64 24、x86 16）。
- `TestD20RaisePropertyBoolSOK` / `TestD20RaisePropertyNameSOK` / `TestD20RaiseStructureSOK`：以真实 host provider（`UiaHostProviderFromHwnd`）调用，返回 `S_OK(0x0)`（x64 用指针到拷贝=Win64 大结构按值；x86 用 `syscall.SyscallN` 以 4+4 dword 还原 stdcall 按值压栈）。

## 实现要点（本线所有权）

- `ui_v20_a11y_notify_windows.go`（procs + 语义：BOOL 用 VARIANT_TRUE、BSTR SysAllocStringLen/SysFreeString 生命周期、结构 4 参）。
- `ui_v20_a11y_notify_variant_amd64.go`(24B) / `_386.go`(16B，union `[2]uint32`) / `ui_v20_a11y_notify_call_amd64.go`(按值指针) / `_386.go`(SyscallN 按值)。无 .s 依赖。
- 未改共享 provider/路由。

## 预期 vs 实际

- 预期：两架构调用实测、已知正确对照、返回结果与参数值（只编译/纯数据单测记 PARTIAL）。
- 实际：原生对照 + Go 两架构**实际调用**（返回 S_OK、参数布局/值/VARIANT_TRUE 一致）——非仅编译/纯数据，达 PASS。

## 命令与退出码

```
# 原生对照（VS2022 MSVC）
cl /EHsc d1-notify-ref.cpp /link user32.lib ole32.lib oleaut32.lib uiautomationcore.lib ; d1-notify-ref-x64.exe / -x86.exe   # 0
# Go 双架构
GOARCH=amd64 go test ./cmd/opstool/ -run 'TestD20VariantLayoutMatchesNative|TestD20RaisePropertyBoolSOK|TestD20RaisePropertyNameSOK|TestD20RaiseStructureSOK' -v   # 0，4 PASS
GOARCH=386   go test ./cmd/opstool/ -run '...同上...' -v   # 0，4 PASS
GOARCH=amd64 go build ./... ; GOARCH=386 go build ./...   # 均 0
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v20_a11y_notify_windows.go`、`ui_v20_a11y_notify_variant_{amd64,386}.go`、`ui_v20_a11y_notify_call_{amd64,386}.go`、`ui_v20_a11y_notify_windows_test.go`；证据 `checks/d1-notify-ref.cpp` + 4 日志。无共享 diff。
