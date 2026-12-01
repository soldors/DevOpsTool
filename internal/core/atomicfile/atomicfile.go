// Package atomicfile 提供「已写好的临时文件 → 目标文件」的原子发布原语。
//
// 约定与 internal/core/export、internal/adapters/mssql 一致：
// 先写临时文件并 fsync，再整体替换目标；替换失败时调用方删除临时文件，
// 目标保持旧内容（含源文件缺失、目标被独占持有）。Windows 用 FileRenameInfoEx
// 覆盖已存在的目标，实测仅在目标读者的共享模式含 FILE_SHARE_DELETE 时放行替换
// ——Go 的 os.Open 不含该共享，此时替换失败且旧字节保持不变；
// 内核或文件系统不支持该信息级别时回退到 os.Rename。
package atomicfile
