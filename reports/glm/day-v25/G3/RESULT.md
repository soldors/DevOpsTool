# G3 · 审计坏行后恢复读取、追加和去重 · RESULT

Status: PASS

Evidence: INJECT|checks/G3-run.log

## 缺陷修复（audit.go，本线所有权）

`ReadAll` 使用 bufio.Scanner（上限 1MB）——**超限行触发 ErrTooLong 中止扫描，其后全部记录丢失**。修复：改 bufio.Reader.ReadBytes 逐行读取，超限（>1MB）行计损坏并跳过到换行，不再中止；扫描错误不再中断读取。

## 复演（>1.1MB 超限行夹在前后两条完整记录间）

- 重开读取：前后记录均可读（g3-audit-1/g3-audit-3）、超限行计损坏。
- 续写：g3-audit-4 干净落行；ID 去重（无重复）。
- 轮转归档：既有 rotation 回归覆盖（audit 包测试通过），本轮聚焦活动文件坏行。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G3OversizeLineRecovery' -v` → exit 0。

## 补测条件

轮转归档中的超限行（需跨轮转夹具——既有 rotation 回归覆盖主路径）。

（检查点前移：独立提交 G3。）
