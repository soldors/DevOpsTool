package ssh

// sftp_manage.go · SFTP 远端文件管理（新建/重命名/删除/chmod/小文件读写）。
//
// 所有写操作都在调用方审计钩子上记录；删除拒绝 /、.、.. 等危险路径，
// 递归删除可被 context 取消。小文件写入先落同目录临时文件再原子替换，
// 保留原权限并检测编辑期间的远端并发修改。

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"opstool/internal/core"
)

const (
	// SFTPMaxSmallFileBytes 是远端文本编辑默认上限（2 MiB）。
	SFTPMaxSmallFileBytes = 2 << 20
	sftpBinaryProbeBytes  = 8 << 10
)

var (
	ErrSFTPBinary   = errors.New("sftp: binary file")
	ErrSFTPTooLarge = errors.New("sftp: file too large")
	ErrSFTPConflict = errors.New("sftp: remote file changed")
)

// SFTPAuditHook 记录远端管理操作（op=name/path/error），由 UI 接到审计服务。
type SFTPAuditHook func(op, path string, err error)

// AuditHook 可在 SFTPClient 上设置；为空时不记录。
func (sc *SFTPClient) SetAuditHook(h SFTPAuditHook) { sc.audit = h }

func (sc *SFTPClient) auditOp(op, p string, err error) {
	if sc != nil && sc.audit != nil {
		sc.audit(op, p, err)
	}
}

func validateSFTPName(name string) error {
	if strings.TrimSpace(name) == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\`) {
		return core.NewError(core.ErrInvalid, "sftp.mkdir", "目录名无效：不能为空、包含路径分隔符或为 . / ..", nil)
	}
	return nil
}

func dangerousRemotePath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return true
	}
	clean := path.Clean(strings.ReplaceAll(p, `\`, "/"))
	if clean == "/" || clean == "." || clean == ".." {
		return true
	}
	return false
}

// Mkdir 在远端新建目录（path 的末段校验名称合法性）。
func (sc *SFTPClient) Mkdir(ctx context.Context, p string) error {
	if err := ctx.Err(); err != nil {
		return core.NewError(core.ErrCanceled, "sftp.mkdir", "操作已取消", err)
	}
	if err := validateSFTPName(path.Base(strings.TrimRight(p, "/"))); err != nil {
		sc.auditOp("mkdir", p, err)
		return err
	}
	err := sc.client.Mkdir(p)
	if err != nil {
		err = classifySFTP("sftp.mkdir", err, nil)
	}
	sc.auditOp("mkdir", p, err)
	return err
}

// Rename 重命名文件或目录。
func (sc *SFTPClient) Rename(ctx context.Context, oldPath, newPath string) error {
	if err := ctx.Err(); err != nil {
		return core.NewError(core.ErrCanceled, "sftp.rename", "操作已取消", err)
	}
	if dangerousRemotePath(oldPath) || dangerousRemotePath(newPath) {
		err := core.NewError(core.ErrInvalid, "sftp.rename", "重命名路径无效", nil)
		sc.auditOp("rename", oldPath, err)
		return err
	}
	err := sc.client.Rename(oldPath, newPath)
	if err != nil {
		err = classifySFTP("sftp.rename", err, nil)
	}
	sc.auditOp("rename", oldPath+" -> "+newPath, err)
	return err
}

// Remove 删除文件或目录；递归删除仅在 recursive=true 时允许，并支持取消。
func (sc *SFTPClient) Remove(ctx context.Context, p string, recursive bool) error {
	if err := ctx.Err(); err != nil {
		return core.NewError(core.ErrCanceled, "sftp.remove", "操作已取消", err)
	}
	if dangerousRemotePath(p) {
		err := core.NewError(core.ErrInvalid, "sftp.remove", "拒绝删除危险路径", nil)
		sc.auditOp("remove", p, err)
		return err
	}
	info, err := sc.client.Lstat(p)
	if err != nil {
		err = classifySFTP("sftp.remove", err, nil)
		sc.auditOp("remove", p, err)
		return err
	}
	if !info.IsDir() {
		if err := ctx.Err(); err != nil {
			return core.NewError(core.ErrCanceled, "sftp.remove", "操作已取消", err)
		}
		err := sc.client.Remove(p)
		if err != nil {
			err = classifySFTP("sftp.remove", err, nil)
		}
		sc.auditOp("remove", p, err)
		return err
	}
	if !recursive {
		err := core.NewError(core.ErrInvalid, "sftp.remove", "目录非空或需要递归删除确认", nil)
		sc.auditOp("remove", p, err)
		return err
	}
	// 先收集后逆序删除；任何一步取消都立即停止。
	walker := sc.client.Walk(p)
	var paths []string
	for walker.Step() {
		if err := ctx.Err(); err != nil {
			sc.auditOp("remove", p, core.NewError(core.ErrCanceled, "sftp.remove", "操作已取消", err))
			return core.NewError(core.ErrCanceled, "sftp.remove", "操作已取消", err)
		}
		if walker.Err() != nil {
			err := classifySFTP("sftp.remove", walker.Err(), nil)
			sc.auditOp("remove", p, err)
			return err
		}
		paths = append(paths, walker.Path())
	}
	for i := len(paths) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			sc.auditOp("remove", p, core.NewError(core.ErrCanceled, "sftp.remove", "操作已取消", err))
			return core.NewError(core.ErrCanceled, "sftp.remove", "操作已取消", err)
		}
		fi, lerr := sc.client.Lstat(paths[i])
		if lerr != nil {
			err := classifySFTP("sftp.remove", lerr, nil)
			sc.auditOp("remove", p, err)
			return err
		}
		if fi.IsDir() {
			lerr = sc.client.RemoveDirectory(paths[i])
		} else {
			lerr = sc.client.Remove(paths[i])
		}
		if lerr != nil {
			err := classifySFTP("sftp.remove", lerr, nil)
			sc.auditOp("remove", p, err)
			return err
		}
	}
	sc.auditOp("remove", p, nil)
	return nil
}

// Chmod 修改远端权限位。
func (sc *SFTPClient) Chmod(ctx context.Context, p string, mode os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return core.NewError(core.ErrCanceled, "sftp.chmod", "操作已取消", err)
	}
	if dangerousRemotePath(p) {
		err := core.NewError(core.ErrInvalid, "sftp.chmod", "路径无效", nil)
		sc.auditOp("chmod", p, err)
		return err
	}
	err := sc.client.Chmod(p, mode)
	if err != nil {
		err = classifySFTP("sftp.chmod", err, nil)
	}
	sc.auditOp("chmod", p, err)
	return err
}

// ReadSmallFile 读取远端小文本文件，返回内容、修改时间与权限。
func (sc *SFTPClient) ReadSmallFile(ctx context.Context, p string, maxBytes int64) ([]byte, time.Time, os.FileMode, error) {
	if err := ctx.Err(); err != nil {
		return nil, time.Time{}, 0, core.NewError(core.ErrCanceled, "sftp.read", "操作已取消", err)
	}
	if maxBytes <= 0 {
		maxBytes = SFTPMaxSmallFileBytes
	}
	info, err := sc.client.Lstat(p)
	if err != nil {
		return nil, time.Time{}, 0, classifySFTP("sftp.read", err, nil)
	}
	if !info.Mode().IsRegular() {
		return nil, time.Time{}, 0, core.NewError(core.ErrInvalid, "sftp.read", "不能在线编辑目录", nil)
	}
	if info.Size() > maxBytes {
		return nil, info.ModTime(), info.Mode(), core.NewError(core.ErrInvalid, "sftp.read",
			"远端文件超过文本编辑大小上限", ErrSFTPTooLarge)
	}
	f, err := sc.client.Open(p)
	if err != nil {
		return nil, info.ModTime(), info.Mode(), classifySFTP("sftp.read", err, nil)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, info.ModTime(), info.Mode(), classifySFTP("sftp.read", err, nil)
	}
	if int64(len(data)) > maxBytes {
		return nil, info.ModTime(), info.Mode(), core.NewError(core.ErrInvalid, "sftp.read",
			"远端文件超过文本编辑大小上限", ErrSFTPTooLarge)
	}
	if !utf8.Valid(data) {
		return nil, info.ModTime(), info.Mode(), core.NewError(core.ErrInvalid, "sftp.read", "仅支持 UTF-8 文本", ErrSFTPBinary)
	}
	probe := data
	for _, b := range probe {
		if b == 0 {
			return nil, info.ModTime(), info.Mode(), core.NewError(core.ErrInvalid, "sftp.read",
				"远端文件包含二进制内容，拒绝以文本方式打开", ErrSFTPBinary)
		}
	}
	sc.auditOp("read", p, nil)
	return data, info.ModTime(), info.Mode(), nil
}

// WriteSmallFile 写回远端小文件；优先临时文件 + 原子替换并恢复权限。
// expectedModTime 非零且与当前远端不一致且 !force 时返回 ErrSFTPConflict。
func (sc *SFTPClient) WriteSmallFile(ctx context.Context, p string, data []byte, origMode os.FileMode,
	expectedModTime time.Time, force bool, baseline ...[32]byte) error {
	if len(data) > SFTPMaxSmallFileBytes {
		return ErrSFTPTooLarge
	}
	if err := ctx.Err(); err != nil {
		return core.NewError(core.ErrCanceled, "sftp.write", "操作已取消", err)
	}
	if dangerousRemotePath(p) {
		err := core.NewError(core.ErrInvalid, "sftp.write", "路径无效", nil)
		sc.auditOp("write", p, err)
		return err
	}
	info, err := sc.client.Lstat(p)
	if err != nil {
		return classifySFTP("sftp.write", err, nil)
	}
	if !info.Mode().IsRegular() {
		return core.NewError(core.ErrInvalid, "sftp.write", "仅允许编辑普通文件", nil)
	}
	if !force && !expectedModTime.IsZero() && !info.ModTime().Equal(expectedModTime) {
		err := core.NewError(core.ErrState, "sftp.write",
			"远端文件在编辑期间已被修改，请确认是否覆盖", ErrSFTPConflict)
		sc.auditOp("write", p, err)
		return err
	}
	dir := path.Dir(p)
	tmp := path.Join(dir, ".opstool-edit-"+strings.TrimPrefix(core.NewID("tmp"), "tmp-")+".tmp")
	f, err := sc.client.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY)
	if err != nil {
		return classifySFTP("sftp.write", err, nil)
	}
	cleanup := func() { _ = sc.client.Remove(tmp) }
	if _, err := f.Write(data); err != nil {
		f.Close()
		cleanup()
		sc.auditOp("write", p, err)
		return classifySFTP("sftp.write", err, nil)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return classifySFTP("sftp.write", err, nil)
	}
	mode := origMode
	if mode == 0 {
		mode = info.Mode().Perm()
	}
	if mode != 0 {
		if err := sc.client.Chmod(tmp, mode.Perm()); err != nil {
			cleanup()
			return classifySFTP("sftp.write", err, nil)
		}
	}
	if !force && len(baseline) > 0 {
		current, mtime, _, e := sc.ReadSmallFile(ctx, p, SFTPMaxSmallFileBytes)
		if e != nil {
			cleanup()
			return e
		}
		if sha256.Sum256(current) != baseline[0] || (!expectedModTime.IsZero() && !mtime.Equal(expectedModTime)) {
			cleanup()
			return ErrSFTPConflict
		}
	}
	if ctx.Err() != nil {
		cleanup()
		return ctx.Err()
	}
	if err := sc.client.PosixRename(tmp, p); err != nil {
		cleanup()
		wrapped := core.NewError(core.ErrStorage, "sftp.write", "原子替换失败，未删除原文件", err)
		sc.auditOp("write", p, wrapped)
		return wrapped
	}
	sc.auditOp("write", p, nil)
	return nil
}
