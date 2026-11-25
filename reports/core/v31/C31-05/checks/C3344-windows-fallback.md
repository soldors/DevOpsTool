# C3344 · 原生 Windows fallback 范围

## 主路径

- `internal/core/export/replace_windows.go:19` `replaceTarget` 将临时文件转为完整路径，长路径按需加 `\\?\`。
- `replace_windows.go:37-39` 以 DELETE 访问打开临时文件，并共享读、写、删除。
- `replace_windows.go:47-51` 使用 `FileRenameInfoEx`，标志为 `FILE_RENAME_REPLACE_IF_EXISTS | FILE_RENAME_POSIX_SEMANTICS`。

## fallback

- `replace_windows.go:54-57` 仅对 `ERROR_INVALID_FUNCTION`、`ERROR_NOT_SUPPORTED`、`ERROR_INVALID_PARAMETER`、`ERROR_INVALID_LEVEL` 回退到 `os.Rename`。
- 其余错误直接返回 `ErrStorage`，不误报成功；旧目标保持，临时文件由 export 清理。
- fallback 是旧 Windows/文件系统 API 兼容路径，不是对共享占用、ACL 拒绝或磁盘失败的绕过。

## 已验证边界

- C3262/C3296：共享删除旧句柄下替换，旧句柄与新路径各自完整。
- C3264：独占旧文件导致 storage 失败，旧文件不变。
- C3265/C3269：ACL 拒绝父目录写入或临时文件创建，旧文件不变且无残留。
- C3268：注入旧 API 不支持错误后 fallback 成功。
- 当前主机为 Windows 10.0.26300 amd64；Win7 真实 fallback 运行未在本会话重测。
