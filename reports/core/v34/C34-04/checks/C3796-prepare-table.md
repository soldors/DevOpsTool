# C3796 · 导出准备信息表（交给 DeepSeek UI）
| 字段 | 含义 | UI 用途 |
| runId | 本次结果快照 RunID | 显示"本次导出对应结果" |
| targetPath | 目标文件路径 | 对话框回填 |
| targetExists / targetSize | 目标是否已存在及其字节数 | 覆盖提示 |
| rows | 将写出的数据行数（按 Order/Columns） | 行数确认 |
| columns | 投影后的表头 | 列确认 |
| includeHeader | 是否写表头 | 格式确认 |
| estimatedBytes | 估算输出字节 | 空间提示 |
| truncated | 快照是否被预览上限截断 | 截断提示 |
| guarded | 公式防护命中单元格数 | 提示会被转义 |
| problems | parent-missing / is-dir / locked / too-long / short-row | 阻断或提示 |
同时提供 `ClassifyTarget(path)` 返回同一组分类字符串。

