# N10 · G231–G260 最终报告（非 SQL 五页交付前验收）

## 环境与摘要

- Agent：GLM / ZCode（夜间线）；工作目录：`D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui`
- start：`night-20261123-N10-start`（= N08-end `27e85f2`）；**end：`night-20261123-N10-end`**（见 tags）
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**
- 摘要：五包收拢对账；API/SSH/SFTP 闭环走查（13 个终验测试）；终版 14 张浅/深/DPI/紧凑矩阵；六模块键盘探针 96/120/144×双主题全 PASS；全量门禁 + 双架构；所有权与共享常量核对；Codex 收件清单去重定稿（6 项 + PARTIAL×2）。

## 30 轮一览（详见 PROGRESS.csv，检查点 SHA 59fdf56 + 终提交）

- G231–G235：五包映射、终版矩阵截图（10 张浅/深）、锚点复述、紧凑入口、深色关键场景
- G236–G240：API 闭环（集合→环境→编辑→认证→发送→取消）、详情溯源、长 URL 窄窗可达、夹具成功/失败证据、apicfg 兼容
- G241–G245：SSH 走查、指纹三态、SFTP 走查（含中文目录；记录 demo 导航重灌 mockDirEntries 行为）、紧凑焦点、mock/回环/门禁/真实主机分级
- G246–G250：追踪/审计/资产复走（既有套件全绿）、`inv-kind-pick`/`inv-env-pick` 接线现状终验（未接线、命中就绪、合并后自动生效）、无多余解释回潮
- G251–G255：DPI 96/120/144 × 双主题探针、全量门禁、业务断言保留核对、所有权/常量核对、证据索引
- G256–G260：Git 范围核对、x64/x86 构建、G111–G260 对账、Codex 收件清单、结项

## 测试命令与退出码（G251/G252/G257 实测）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go test ./cmd/opstool/`（含 13 个 N10 终验） | 0 | ok |
| `go test ./...` | 0 | 16 包 ok（全夜间 60+ 新测试） |
| `go vet ./...` | 0 | 干净 |
| `-keyboardprobe -forcedpi 120 / 144`、`-theme dark -keyboardprobe/-paintprobe` | 0 | 全 PASS |
| `-smoke` | 0 | PASS |
| `CGO_ENABLED=0 GOARCH=amd64/386 go build` | 0 | X64_OK / X86_OK（dist/，Git 忽略） |

## 截图（shots/，14 张，Demo 数据）

final-{api,ssh,trace,audit,assets}-{light,dark}.png（1440×900）、final-api-dpi120.png、final-assets-dpi144.png（模拟 DPI，1700×1000）、final-{api,assets}-compact.png（1000×720 / 800×600）。捕获脚本 batch.ps1 可复跑。

## 待验与真实未验收项

| 项 | 状态 | 影响 |
| --- | --- | --- |
| N02 G132 `inv-kind-pick`/`inv-env-pick` 接线 | PARTIAL | Codex 2 case；命中/测试就绪，合并即生效 |
| N04 G158 下载启动原生另存为 | PARTIAL | 人工路径；状态机级已覆盖 |
| 实机 Win7/10/11、RDP、IME/SR、真实 DPI | 待实机 | 模拟证据固化（本包 + 各包 shots/checks） |

五包总体：150/150 轮完成，148 PASS + 2 PARTIAL + 0 BLOCKED。
