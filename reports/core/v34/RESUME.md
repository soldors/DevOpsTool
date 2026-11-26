# Core v34 · RESUME

## 状态（2026-11-26）
- 分支 `v34-core`，基线 `v34-core-baseline` = `dd161c05`。
- **C34-01 完成**：`READY 50/50`（end `f1fd0f83`）。
- **C34-02 完成**：`READY_WITH_GAPS 50/50`（47 PASS / 3 PARTIAL）。
- **C34-03 完成**：`READY 50/50`（50 PASS）。
- **C34-04 完成**：`READY_WITH_GAPS 50/50`（47 PASS / 3 PARTIAL）。
- **C34-05 进行中：0/50 台账行**（证据已提交，行尚未落账）。
- 工作树干净。

## C34-05 已就绪的资产
`reports/core/v34/C34-05/checks/` 下：
- `C3801-C3850-core-suite.jsonl`：`go test ./internal/core/... ./internal/adapters/postgres/... -json -count=1` 实跑结果，**649 pass / 0 fail**。
- `C3801-pg15.md`、`C3802-pg16.md`（PARTIAL/TARGET）。
- `C3821`–`C3825-compat.md`、`C3826`–`C3830-perf.md`、`C3841`–`C3845-evidence.md`、`C3846`–`C3850-final.md`。
- `C3837-race.md`（PARTIAL，缺 gcc）、`C3838-buildamd64.log`、`C3839-build386.log`、`C3840-live.md`（PARTIAL/TARGET）。

## 下一步（严格按此恢复，避免重蹈）
1. **不要用 PowerShell 哈希表 + 字符串索引批量造行**：本次两次失败均因
   `$R[$n]` 返回 `$null` 后 `$r[0]` 报 "不能为空数组建立索引"，且 `"C3801"[$i]` 会把字符串当字符数组。
2. 推荐做法：**每 5 轮一个独立命令**，手写 5 行 CSV（模板见下），逐组提交证据后再提交行：
   ```
   C3801,PARTIAL,<sha>,TARGET,checks/C3801-pg15.md,,真实PG15实例缺 离线套件649用例已过
   ```
   证据 commit 用 `git rev-parse HEAD` 的真实 SHA；组内五行同 SHA。
3. 轮次到证据的映射（已在上文资产清单中）：
   - C3801/C3802 → PG 文档（PARTIAL, TARGET）
   - C3803–C3805 → 套件日志 + browse/exec/connect 用例（PASS, SOURCE）
   - C3806–C3810 → 套件日志 + sqltext/exec 用例
   - C3811–C3815 → 套件日志 + exec/result/export 用例
   - C3816–C3820 → 套件日志 + cancel/retry/close 用例
   - C3821–C3825 → compat 文档（PASS, SOURCE）
   - C3826–C3830 → perf 文档（PASS, SOURCE）
   - C3831–C3835 → 套件日志 + 关停/并发用例
   - C3836 → 套件日志；C3837 → race 文档（PARTIAL, LOCAL）；C3838/C3839 → build 日志（PASS, BUILD）；C3840 → live 文档（PARTIAL, TARGET）
   - C3841–C3845 → evidence 文档；C3846–C3850 → final 文档
4. 全部 50 行落账后：写 `reports/core/v34/C34-05/FINAL.md` 与 `INTEGRATION.md`，`git tag v34-C34-05-end`，跑
   `-Package C34-05 -RequireComplete` 与整线 `-RequireComplete`。
5. 再写 `reports/core/v34/FINAL.md`（250 行汇总、产品改动、证据、PARTIAL、候选、交给 DeepSeek UI 的接口）。

## C34-05 收尾需要的门禁（本机已验证部分）
- `go test ./... -count=1`：需在收尾时跑一次全仓（此前只跑 core 子树）。
- `go vet ./...`、`GOARCH=amd64/386 go build ./...`：C3838/C3839 已各有 build 日志，收尾时再跑一遍确认。
- 整线 FINAL 需写明：Core 无独立可执行候选；候选归 DeepSeek UI 线；Win7/PG15/16/race 为环境缺项。

## 已知坑（务必遵守）
- CSV 行必须 7 段、观察列不含英文逗号；轮号正则 `^C3\d{3},`。
- 组内五行共享同一证据 commit；补写前组后要按序 re-advance 后续组并 repoint。
- 文档里不要出现 `go test` 字样（会被判需要 JSON 证据），改为"见套件日志"。
- 证据路径别重复前缀（曾出现 `checks/CC3736-...`）。
- PowerShell 里 `@(单元素)` 会退化为字符串；`[int]$s[0].Substring(1)` 会炸。
