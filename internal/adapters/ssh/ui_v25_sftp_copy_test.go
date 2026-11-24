package ssh

// day-v25 G2 · copyWithProgress 短写与远端提前 EOF（修前失败/修后通过）。

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

// shortWriter 模拟底层 Writer 短写（n<len, err=nil）。
type shortWriter struct{ inner *bytes.Buffer }

func (w *shortWriter) Write(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:len(p)-1]
	}
	n, err := w.inner.Write(p)
	return n, err
}

// earlyEOFReader 先返回部分数据，随后提前 EOF。
type earlyEOFReader struct {
	data []byte
	pos  int
}

func (r *earlyEOFReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func TestNV25G2ShortWriteRejected(t *testing.T) {
	var inner bytes.Buffer
	total := int64(len("short-write-payload"))
	w := &shortWriter{inner: &bytes.Buffer{}}
	n, xerr := copyWithProgress(context.Background(), w, strings.NewReader("short-write-payload"), total, func(int64) {})
	if xerr == nil {
		t.Fatalf("短写应报错而非成功（written=%d）", n)
	}
	if !strings.Contains(xerr.Message, "短写") && !strings.Contains(xerr.Message, "不完整") {
		t.Fatalf("错误口径 %q", xerr.Message)
	}
	_ = total
	_ = inner
	t.Logf("G2 短写错误 %q", xerr.Message)
}

func TestNV25G2EarlyEOFRejected(t *testing.T) {
	// 远端 stat 尺寸 100，实际只送达 40 字节后 EOF → 截断文件不得按成功提交。
	r := &earlyEOFReader{data: []byte("partial-data-40-bytes-aaaaaaaaaaaaaaaaaaaa")}
	var dst bytes.Buffer
	n, xerr := copyWithProgress(context.Background(), &dst, r, 100, func(int64) {})
	if xerr == nil {
		t.Fatalf("远端提前 EOF 应报错（written=%d/100）", n)
	}
	if !strings.Contains(xerr.Message, "提前") && !strings.Contains(xerr.Message, "不完整") {
		t.Fatalf("错误口径 %q", xerr.Message)
	}
	t.Logf("G2 提前 EOF 错误 %q written=%d", xerr.Message, n)
}

func TestNV25G2FullReadSucceeds(t *testing.T) {
	var dst bytes.Buffer
	payload := "complete-download-content"
	n, xerr := copyWithProgress(context.Background(), &dst, strings.NewReader(payload), int64(len(payload)), func(int64) {})
	if xerr != nil || n != int64(len(payload)) || dst.String() != payload {
		t.Fatalf("完整读取 n=%d err=%v", n, xerr)
	}
}
