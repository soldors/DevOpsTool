package datatransfer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"

	"opstool/internal/core"
)

// FingerprintSource 返回源文件大小/修改时间/SHA-256，供 UI 绑定预览。
func FingerprintSource(path string) (SourceFingerprint, error) { return fingerprintSource(path) }

// snapshotImportSource 在任何数据库写入前把确认过的源文件流式复制到任务独占的
// 临时文件，并复核摘要。之后导入只读取这份冻结副本；原路径在确认后变化也不会
// 把未确认的字节写入目标表。
func snapshotImportSource(ctx context.Context, plan *Plan) (string, func(), error) {
	if plan == nil {
		return "", func() {}, core.NewError(core.ErrInvalid, "datatransfer.import.source", "导入计划不能为空", nil)
	}
	source := plan.Source().Path
	in, err := os.Open(source)
	if err != nil {
		return "", func() {}, core.NewError(core.ErrInvalid, "datatransfer.import.source", "源文件无法读取，请重新预检", err)
	}
	defer in.Close()
	tmp, err := os.CreateTemp("", "opstool-import-source-*")
	if err != nil {
		return "", func() {}, core.NewError(core.ErrStorage, "datatransfer.import.source", "无法创建导入临时文件", err)
	}
	cleanup := func() {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Chmod(name, 0o600)
		_ = os.Remove(name)
	}
	hash := sha256.New()
	reader := &contextReader{ctx: ctx, reader: in}
	written, err := io.Copy(io.MultiWriter(tmp, hash), reader)
	if err != nil {
		cleanup()
		if ctx.Err() != nil {
			return "", func() {}, classifyImportError(ctx.Err(), "datatransfer.import.source")
		}
		return "", func() {}, core.NewError(core.ErrStorage, "datatransfer.import.source", "复制源文件失败", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", func() {}, core.NewError(core.ErrStorage, "datatransfer.import.source", "写入导入临时文件失败", err)
	}
	// 冻结副本只读，防止运行期间被其它进程按路径改写。
	if err := os.Chmod(tmp.Name(), 0o444); err != nil {
		cleanup()
		return "", func() {}, core.NewError(core.ErrStorage, "datatransfer.import.source", "无法冻结导入临时文件", err)
	}
	fingerprint := plan.SourceFingerprint()
	sum := fmt.Sprintf("%x", hash.Sum(nil))
	if written != fingerprint.Size || sum != fingerprint.SHA256 {
		cleanup()
		return "", func() {}, core.NewError(core.ErrState, "datatransfer.import.source", "源文件在预检后发生变化，请重新预检", nil)
	}
	return tmp.Name(), cleanup, nil
}

// withSourcePath 返回只替换源路径的副本；计划 ID、指纹和确认绑定保持不变。
func (p *Plan) withSourcePath(path string) *Plan {
	clone := *p
	clone.source.Path = path
	return &clone
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
