# G4090 · 无锁清理脚本
本线不使用文件锁；候选与日志在 dist/ 与 reports/ 下，清理脚本为删除 dist/cand 与临时日志。
复跑：Remove-Item dist/cand -Recurse。

