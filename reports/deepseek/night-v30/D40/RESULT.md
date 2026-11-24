# D40 · Scintilla CJK 字节行 · RESULT

Status: PASS

Evidence: INJECT|checks/D40-cjkbytes.log

## 结论

- 真实 Scintilla 子窗（`internal/editor`，本线所有权）：
  - 含**补充平面 𝕏😀** + 多行中文文本 **roundtrip 完全一致**（`GetText`==原文）。
  - **反向选区**覆盖补充平面字节区间：端点 `a=e, c=s`（anchor>caret）方向正确。
  - **首可见行**设置保持（=1），操作后文本不变。
- 结论：按原字节操作（多行/补充平面/反向选区）后文本一致、选区端点正确、视口保持——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla。

## 已验（INJECT，`checks/D40-cjkbytes.log`）

- 文本 roundtrip、反向选区端点、首可见行保持。

## 参考（R05 Scintilla/CJK 字节）

- 参考 R05 编辑器字节级；采纳：UTF-8 字节选区、补充平面、视口保持。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30ScintillaCJKBytes' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_cjkbytes_windows_test.go`（1 用例）。
