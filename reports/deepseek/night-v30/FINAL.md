# night-v30 DeepSeek · FINAL

## 基线与交接
- 工作树 `D:\Codes\DevOpsTool\.cache\night-v30\deepseek-ui` · 分支 `night-v30-deepseek`。
- 起点 `night-v30-follow-up-base` = `e6ab5bb`（产品基线 `f210da4`）。
- 两轮连续执行：第一轮 D1–D15 主 + D31–D45 候补；第二轮 D16–D30 主 + D46–D60 候补。
- 两轮原交接点为 `3b8587e`；D1 联审补修检查点为 `72cd049`。当前交付 HEAD 以分支为准。

## 60 项逐项状态（47 PASS / 13 PARTIAL / 0 BLOCKED）

| ID | 状态 | ID | 状态 | ID | 状态 |
| --- | --- | --- | --- | --- | --- |
| D1 | PASS | D21 | PASS | D41 | PASS |
| D2 | PASS | D22 | PASS | D42 | PASS |
| D3 | PASS | D23 | PASS | D43 | PASS |
| D4 | PASS | D24 | PASS | D44 | PARTIAL |
| D5 | PASS | D25 | PASS | D45 | PASS |
| D6 | PASS | D26 | PARTIAL | D46 | PARTIAL |
| D7 | PASS | D27 | PASS | D47 | PARTIAL |
| D8 | PASS | D28 | PASS | D48 | PARTIAL |
| D9 | PASS | D29 | PARTIAL | D49 | PARTIAL |
| D10 | PASS | D30 | PASS | D50 | PARTIAL |
| D11 | PASS | D31 | PASS | D51 | PASS |
| D12 | PASS | D32 | PASS | D52 | PARTIAL |
| D13 | PASS | D33 | PASS | D53 | PASS |
| D14 | PASS | D34 | PASS | D54 | PARTIAL |
| D15 | PASS | D35 | PASS | D55 | PARTIAL |
| D16 | PASS | D36 | PASS | D56 | PASS |
| D17 | PASS | D37 | PASS | D57 | PASS |
| D18 | PASS | D38 | PASS | D58 | PASS |
| D19 | PARTIAL | D39 | PASS | D59 | PASS |
| D20 | PARTIAL | D40 | PASS | D60 | PASS |

（逐项检查点 SHA 见 `D60/RESULT.md` 对账表与各 `D<ID>/RESULT.md`。）

## 累积实际产品改动（本线 ownership 内真实缺陷修复）
- **D1** `cmd/opstool/chrome_windows.go clampFocusIndex` — 重绘后修正过界焦点索引，保留鼠标选中结果行时的无控件焦点，避免顶栏获得焦点导致 Ctrl+C 失效。修复前后用鼠标点击、重绘及注入剪贴板复测。定向测试、全量 Go 测试、vet 和 x64/x86 构建均通过。
- **D10** `cmd/opstool/layout_windows.go computeLayout` — 以宽高从原点布局，修复负坐标显示器负宽/负高退化。
- 其余项为既有行为正向验证 + 定向回归；drivers 新增 `uia_receiver.cpp`(--barrier)/`d21_common_trigger.ps1`/`capture_attribution.ps1`/`verify_offline.ps1` 等（本线 drivers）。

## 失败与缺项（13 PARTIAL，均环境/前台缺失，非产品缺陷）
- 原生前台/导出：D19、D55。外部 UIA 坐标/隐藏控件：D20、D54。RDP/多屏实机：D26、D52。目标机 Win7/Win10/Win11：D46、D47、D48、D29。截图归属实拍：D44。真实 IME：D49。真实 Narrator：D50。
- 每项已保存实证、适用范围、复现/补测路线与复跑命令（见各自 RESULT 的「缺什么/补测」）。

## 跨线事项（交 Codex）
- `interaction_windows.go`/公共输入路由、Core（`internal/core/result|export|sqltext`、`adapters/postgres`）、GLM 模块**未改**；执行/导出/目录服务语义归各自线路（本线只读验证：D5/D7/D15/D19/D25/D56）。
- UIA 外部屏幕坐标（D20/D54）、真实 IME（D49）、Narrator（D50）、RDP（D26/D52）、目标机（D46-48）需专用环境。

## 门禁
- `go test ./... -count=1` = ok（exit 0）
- `go vet ./...` = 0
- x64 `go build ./...` = 0；x86 `go build ./...` = 0
- 60 项 check-follow-up（-Queue night-v30 -Agent DeepSeek）全 READY。

## 证据索引
- 各 `reports/deepseek/night-v30/<ID>/checks|shots/`；批次索引 `INDEX-01.md`（D1–D5）；轮次 `ROUND-1.md`/`ROUND-2.md`；交接对账 `D60/RESULT.md`。
- 候选哈希 `D29/checks/D29-candidates.txt`（x64 550F9663…D14C4 / x86 1AF33EF6…CABF2 / Win7x86 79F9D266…B99FC4 / Win7x64 940469B4…BB5939）。

## 候选与代码
- 代码与候选留本地（dist 产物为临时，哈希见 D29）；交 Codex 晨间联审。
