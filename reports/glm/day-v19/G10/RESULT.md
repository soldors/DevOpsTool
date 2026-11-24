# G10 · 目录切换后的同名文件下载 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G10-run.log

## 结论（真实回环 SFTP 双目录同名）

- 目录 A 根下载 `same.log` → 内容 `dir-A-content`；切目录（子目录B，sftpGen 递增 + 旧列表条目模拟迟到场景）→ 下载同名 `same.log` → 内容 `dir-B-content`。
- 传输 ID 独立（idA ≠ idB）；路径/快照归属不被迟到列表更新污染。
- 原生选择 vs 注入选址：本项为注入选址（真机对话框路径见 G1）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV19G10SameNameAcrossDirs' -v` → exit 0。

（检查点前移。）
