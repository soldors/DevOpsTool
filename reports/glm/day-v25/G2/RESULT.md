# G2 · SFTP 文件完整性与故障恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/G2-copy-tests.log

## 缺陷修复（sftp.go，本线所有权）

`copyWithProgress` 两处完整性缺口：
1. **远端提前 EOF**：`_ = total` 忽略 stat 尺寸——EOF 时已写字节 < 总尺寸即按成功返回，截断文件被提交。修复：current < total 时报 `远端提前关闭，文件不完整`。
2. **本地短写**：dst.Write 返回 n<len 且无错误时静默继续。修复：短写报 `本地短写入，文件不完整`。

修前失败 / 修后通过证据：G2-copy-tests.log（stash 对照：两个用例修前 FAIL，修复后 PASS；完整读取用例始终 PASS）。远端变化的既有契约保持（total 为 stat 快照，不做二次核验——既有口径）。

## 命令与退出码

`go test ./internal/adapters/ssh/ -run 'TestNV25G2' -v` → exit 0。

## 补测条件

无（直接函数级注入覆盖短写/提前 EOF/完整三分支）。

（检查点前移：独立提交 G2。）
