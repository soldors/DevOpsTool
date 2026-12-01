//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// TestReplaceOverwritesExistingTarget 校验目标已存在时被整体替换，且源文件不再残留。
func TestReplaceOverwritesExistingTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "publish.txt")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	from := newTempSource(t, dir, "new")
	if err := Replace(from, target); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if got := readFile(t, target); got != "new" {
		t.Fatalf("target content = %q, want new", got)
	}
	if _, err := os.Stat(from); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source survived replace: stat err = %v", err)
	}
}

// TestReplaceWhileTargetOpenWithShareDelete 是 os.Rename 覆盖不到的真实场景：
// 读者以 FILE_SHARE_DELETE 持有目标文件时，发布仍须成功且新读者看到新内容。
func TestReplaceWhileTargetOpenWithShareDelete(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "held.json")
	if err := os.WriteFile(target, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	reader := openShareDeleteReader(t, target)
	from := newTempSource(t, dir, "v2")
	if err := Replace(from, target); err != nil {
		t.Fatalf("replace while target is open for read: %v", err)
	}
	if got := readFile(t, target); got != "v2" {
		t.Fatalf("target content = %q, want v2", got)
	}
	if _, err := os.Stat(from); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source survived replace: stat err = %v", err)
	}
	// 已打开的旧句柄不得因此报错；它继续读自己已观察到的字节。
	buf := make([]byte, 8)
	if _, err := reader.Read(buf); err != nil && !errors.Is(err, os.ErrClosed) {
		t.Fatalf("read through pre-existing handle: %v", err)
	}
}

// TestReplaceBlockedByReaderWithoutShareDelete 固定可观测边界：Go 的 os.Open 不放行
// DELETE 共享，此时发布必须失败，但旧内容必须完整保留、临时源不得被吞掉。
func TestReplaceBlockedByReaderWithoutShareDelete(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "locked.json")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	from := newTempSource(t, dir, "new")
	if err := Replace(from, target); err == nil {
		t.Fatal("replace accepted while target blocks DELETE sharing")
	}
	if got := readFile(t, target); got != "old" {
		t.Fatalf("failed publish changed target to %q", got)
	}
	if _, err := os.Stat(from); err != nil {
		t.Fatalf("failed publish consumed the staging file: %v", err)
	}
}

// TestReplaceFallsBackWhenLevelUnsupported 覆盖老内核/异文件系统分支：
// FileRenameInfoEx 不被支持时必须退回 os.Rename，而不是直接报错。
func TestReplaceFallsBackWhenLevelUnsupported(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "legacy.txt")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	from := newTempSource(t, dir, "new")
	called := 0
	unsupported := []error{windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED,
		windows.ERROR_INVALID_PARAMETER, windows.ERROR_INVALID_LEVEL}
	for _, want := range unsupported {
		err := replaceWith(from, target, func(windows.Handle, uint32, *byte, uint32) error {
			return want
		}, func(a, b string) error {
			called++
			return os.Rename(a, b)
		})
		if err != nil {
			t.Fatalf("fallback for %v: %v", want, err)
		}
		if got := readFile(t, target); got != "new" {
			t.Fatalf("fallback for %v left %q", want, got)
		}
		// 每轮重新准备同名源与目标，验证覆盖语义在多轮下依然成立。
		if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		from = newTempSource(t, dir, "new")
	}
	if called != len(unsupported) {
		t.Fatalf("fallback invoked %d times, want %d", called, len(unsupported))
	}
}

// TestReplaceKeepsTargetOnMissingSource 确认失败路径不动目标内容。
func TestReplaceKeepsTargetOnMissingSource(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(filepath.Join(dir, "absent.tmp"), target); err == nil {
		t.Fatal("missing source accepted")
	}
	if got := readFile(t, target); got != "keep" {
		t.Fatalf("target content = %q, want keep", got)
	}
}

// TestLongPathPrefixesOnlyWhenNeeded 校验超长路径才补 \\?\ 前缀，普通路径保持原样。
func TestLongPathPrefixesOnlyWhenNeeded(t *testing.T) {
	dir := t.TempDir()
	short, err := longPath(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(short, `\\?\`) {
		t.Fatalf("short path got extended prefix: %s", short)
	}
	deep := filepath.Join(dir, strings.Repeat("d", 120)+"\\"+strings.Repeat("e", 120)+"\\"+strings.Repeat("f", 60)+".txt")
	long, err := longPath(deep)
	if err != nil {
		t.Fatal(err)
	}
	if len(deep) >= 248 && !strings.HasPrefix(long, `\\?\`) {
		t.Fatalf("path of %d chars missing extended prefix: %s", len(deep), long)
	}
}

// TestPublishNoReplaceRefusesExistingTarget 校验不覆盖发布：目标已存在时返回
// ErrExists，双方字节都不被改动，临时源仍在由调用方清理。
func TestPublishNoReplaceRefusesExistingTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "exists.txt")
	if err := os.WriteFile(target, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	from := newTempSource(t, dir, "mine")
	if err := Publish(from, target, false); !errors.Is(err, ErrExists) {
		t.Fatalf("publish without overwrite = %v, want ErrExists", err)
	}
	if got := readFile(t, target); got != "other" {
		t.Fatalf("target content = %q, want other", got)
	}
	if got := readFile(t, from); got != "mine" {
		t.Fatalf("staging content = %q, want mine", got)
	}
}

// TestPublishNoReplaceCreatesWhenAbsent 校验目标不存在时的原子创建。
func TestPublishNoReplaceCreatesWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "fresh.txt")
	from := newTempSource(t, dir, "mine")
	if err := Publish(from, target, false); err != nil {
		t.Fatalf("publish without overwrite: %v", err)
	}
	if got := readFile(t, target); got != "mine" {
		t.Fatalf("target content = %q, want mine", got)
	}
	if _, err := os.Stat(from); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging file survived publish: %v", err)
	}
}

// TestPublishOverwriteStillReplaces 校验 overwrite=true 保持原有替换语义。
func TestPublishOverwriteStillReplaces(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "replace.txt")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	from := newTempSource(t, dir, "new")
	if err := Publish(from, target, true); err != nil {
		t.Fatalf("publish overwrite: %v", err)
	}
	if got := readFile(t, target); got != "new" {
		t.Fatalf("target content = %q, want new", got)
	}
}

// TestPublishNoReplaceFallbackRefusesExisting 覆盖老内核回退分支：
// FileRenameInfoEx 不可用时 MoveFileExW 不带 REPLACE 也必须拒绝已存在的目标。
func TestPublishNoReplaceFallbackRefusesExisting(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "legacy-exists.txt")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	from := newTempSource(t, dir, "new")
	err := renameWith(from, target, 0, func(windows.Handle, uint32, *byte, uint32) error {
		return windows.ERROR_NOT_SUPPORTED
	}, moveFileNoReplace)
	if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) && !errors.Is(err, windows.ERROR_FILE_EXISTS) {
		t.Fatalf("fallback error = %v, want already-exists", err)
	}
	if got := readFile(t, target); got != "old" {
		t.Fatalf("fallback changed target to %q", got)
	}
}

// openShareDeleteReader 以 FILE_SHARE_DELETE 打开目标，模拟会放行原子替换的读者。
// Go 的 os.Open 不带 DELETE 共享，因此只能用 CreateFile 自行构造。
func openShareDeleteReader(t *testing.T, path string) *os.File {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	file := os.NewFile(uintptr(handle), path)
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func newTempSource(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "staging.tmp")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
