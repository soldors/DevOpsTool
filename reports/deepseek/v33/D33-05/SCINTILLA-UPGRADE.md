# Scintilla / Lexilla 升级到最新上游（待 Codex 合并）

## 变更
| 资产 | 旧版本 | 新版本 | 旧字节 | 新字节 |
| internal/editor/assets/amd64/Scintilla.dll | 4.4.6 | **5.6.9** | 828416 | 1054208 |
| internal/editor/assets/amd64/Lexilla.dll | 4.4.6 | **5.4.0** | 910336 | 1241600 |
| internal/editor/assets/386/Scintilla.dll | 4.4.6 | **5.6.9** | 600576 | 837632 |
| internal/editor/assets/386/Lexilla.dll | 4.4.6 | **5.4.0** | 631296 | 1027072 |

## 构建方式（可复跑）
- 源码：`scintilla569.zip`、`lexilla540.zip`（scintilla.org）。
- 工具链：VS2022 Community `vcvars64.bat` / `vcvars32.bat` + `nmake`；
  `scintilla\win32\scintilla.mak`、`lexilla\src\lexilla.mak`（Lexilla 需同级 `scintilla\include`，已复制）。
- 产物即上表 DLL；`-MT` 静态 CRT，无额外运行库依赖。

## 验证（x64 实测）
- `go build ./...` = 0；`go test ./... -count=1` = **1430 pass / 0 fail / 10 skip**（含 Scintilla 子窗生命周期、高亮、选区/视口恢复用例）。
- 冒烟：x64/x86 `-smoke` exit 0（`workbench visible, SQL editors highlighted, 3000 UI callbacks`）。
- `-paintprobe` RESULT=PASS（GDI 104→103）；`-keyboardprobe` 六模块 OK。
- 截图：`shots/scintilla-569-sql.png`、`shots/scintilla-569-editor.png`（SQL 关键字/字符串/注释/数字着色正常，中文正常）。

## 所有权与合并
- `internal/editor/assets/**` 不在 DeepSeek v33 所有权内（属共享/Codex）；本分支仅提交该升级，`v33-deepseek` 主线保持原 4.4.6 与封存状态。
- 合并建议：Codex 复核 ABI（4.x→5.x 文本编码/结构变更）后合入；合入后重跑 `-RequireComplete` 与四候选构建。
