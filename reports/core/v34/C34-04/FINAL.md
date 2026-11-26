# C34-04 · FINAL
轮次 C3751–C3800 · start `v34-C34-04-start`。
## 状态（50/50：47 PASS / 3 PARTIAL / 0 BLOCKED）
- 准备信息 C3751–C3755：全 PASS
- 精确范围 C3756–C3760：全 PASS
- 路径诊断 C3761–C3765：全 PASS
- 进度事件 C3766–C3770：全 PASS
- 失败回读 C3771–C3775：全 PASS（保旧 + 临时清理 + 重试）
- 取消后体验 C3776–C3780：全 PASS
- 快照换代 C3781–C3785：全 PASS（深拷贝冻结）
- Windows 兼容 C3786–C3790：C3786/C3787/C3790 PASS；C3788/C3789 PARTIAL（Win7 目标机）
- 压力/失败 C3791–C3795：C3791–C3794 PASS；C3795 PARTIAL（-race 需 cgo/gcc）
- 包交接 C3796–C3800：全 PASS
## 产品改动
1. 新增 `internal/core/export/prepare.go`：`Prepare` / `ClassifyTarget`（准备信息与路径分类）。
2. `freezeRequest` 深拷贝快照（行/列/目标），确保任务冻结。
## 交给 DeepSeek UI 的接口
- `export.Prepare(req) (Preparation, *core.Error)`；`export.ClassifyTarget(path)`。
- 字段与语义见 `C3796-prepare-table.md`；CSV 读回见 `C3798-csv-reader.md`。
## 未验（3 项 PARTIAL）
C3788/C3789 Win7 x86/x64 目标机；C3795 `-race`（缺 gcc）。
