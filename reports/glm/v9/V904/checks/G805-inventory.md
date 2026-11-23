# G805 · 临时文件与环境清单
- t.TempDir(): fxtest roots, trust.json, api.json, assets.json, credentials.json, history.jsonl — 自动清理
- dist/: 构建产物（git 忽略）
- 回环: fxtest in-process sshd（内存 SFTP root）
- 真实目标: 授权环境待验
