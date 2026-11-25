# D29 · 四候选与运行证据 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D29-candidates.txt

## 结论

- 从同一源码 SHA 构建四候选并取真实哈希 + 当前机冒烟：
  - 标准 **x64**：`dist/ops-win-x64.exe` PE x86-64 SHA256=`550F9663AF5398E0FD64499B71C538F5CB2DDCC3C76AC364E97BFBB3083D14C4` exit0。
  - 标准 **x86**：`dist/ops-win-x86.exe` PE i386 SHA256=`1AF33EF67B29DD6FBE6885CD3FB2BF5D50D0DB30C5052E7204FAFD57C12CABF2` exit0。
  - **Win7 x86**（优先）：`dist/win7/OpsTool-Win7-x86.exe` PE i386 SHA256=`79F9D266DE578225023444F3D0F5D5C048B1E16F2820A48FB6FDC25C16B99FC4` exit0。
  - **Win7 x64**：`dist/win7/OpsTool-Win7-x64.exe` PE x86-64 SHA256=`940469B4212BF0A28641316D8634A5621F674C9ECFF1FFF2C62D02F8B2BB5939` exit0。
  - 构建工具 `go1.26.1 windows/amd64`（Win7 用补丁 Go）。
- **目标机（独立 Win7 SP1/Win10）冷启首帧/输入/保存/关窗**需目标环境 → **PARTIAL**（候选哈希 + 当前机冒烟已给，目标机手测路线见 D33/D34）。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Go 1.26.1 + Win7 补丁；无独立目标机。

## 已验（BUILD + LOCAL，`checks/D29-candidates.txt`）

- 四候选真实 SHA256 + 架构 + 当前机 `-smoke` exit0。

## 手测路线（目标机）

- `certutil SHA256` 核对（x64 550F9663…D14C4、x86 1AF33EF6…CABF2、Win7x86 79F9D266…B99FC4、Win7x64 940469B4…BB5939）→ 冷启首帧/字体/编辑器/保存对话框/关窗重开。优先 Win7 SP1 x86。

## 参考（R09 候选/交付）

- 参考候选构建/校验；采纳：SHA+架构+冒烟、目标机待验。

## 命令与退出码

```
go build -o dist/ops-win-x64.exe ./cmd/opstool        # 0
GOARCH=386 go build -o dist/ops-win-x86.exe ./cmd/opstool  # 0
scripts\build.ps1 -Win7 -GoExe <win7 go>              # 0
Start-Process <cand> -ArgumentList -smoke,-render,gdi -Wait -PassThru  # exit0 (4 cands)
```

## 源码改动

- 无产品源码改动。证据 `checks/D29-candidates.txt`。
