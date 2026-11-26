# C3797 · 旧目标摘要
- 覆盖导出：先写同目录临时文件 → flush → sync → 原子替换（Win11 走 ReplaceFileW 语义，受限环境回退 os.Rename）→ 旧文件被替换为新内容。
- 失败导出：flush/sync/close/rename 任一步失败或取消 → 目标文件保持原字节，临时文件被清理。
- 观察方式：导出前后对比目标文件 SHA256；导出目录中不应残留 `.part`/临时文件。

