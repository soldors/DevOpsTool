# D46 · 独立 Win7 SP1 首帧 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D46-env.txt

## 结论

- 候选已构建（D29，源码 SHA 同批）：`dist/win7/OpsTool-Win7-x86.exe` PE i386 SHA256=`79F9D266DE578225023444F3D0F5D5C048B1E16F2820A48FB6FDC25C16B99FC4`；`OpsTool-Win7-x64.exe` x86-64 `940469B4212BF0A28641316D8634A5621F674C9ECFF1FFF2C62D02F8B2BB5939`；当前机 `-smoke` exit0（D29-candidates.txt）。
- **独立 Win7 SP1 x86 目标机首帧/字体/Scintilla/正常关闭**需目标环境；本会话无 → **PARTIAL**（候选+哈希+冒烟已给，目标机手测路线见下）。

## 实际环境

- 构建/当前机 Win11 build 26300；无独立 Win7 目标机。

## 缺什么 / 补测

- 拷 Win7 x86 候选 → `certutil SHA256` 核对 `79F9D266…B99FC4` → 冷启首帧/字体/图标/Scintilla 输入/最小化还原/正常关闭。优先 x86，x64 具备时补。

## 参考（R09 目标机）

- 参考 R09 候选/目标验证；采纳：哈希+冒烟先验、目标机待验。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe <win7 go>   # 0（见 D29）
Start-Process OpsTool-Win7-x86.exe -ArgumentList -smoke,-render,gdi -Wait -PassThru  # exit0 (LOCAL)
```
