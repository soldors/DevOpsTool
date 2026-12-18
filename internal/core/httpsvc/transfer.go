package httpsvc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"opstool/internal/core"
	"opstool/internal/core/atomicfile"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type UploadFile struct{ Field, Path string }
type Transfer struct {
	Files        []UploadFile
	DownloadPath string
	Progress     func(direction string, done, total int64)
}
type transferKey struct{}

func WithTransfer(ctx context.Context, t Transfer) context.Context {
	t.Files = append([]UploadFile(nil), t.Files...)
	return context.WithValue(ctx, transferKey{}, t)
}

type multipartStream struct {
	io.Reader
	files []*os.File
	once  sync.Once
}

func (m *multipartStream) Close() error {
	m.once.Do(func() {
		for _, f := range m.files {
			f.Close()
		}
	})
	return nil
}

type progressReader struct {
	r         io.Reader
	direction string
	n, total  int64
	last      time.Time
	fn        func(string, int64, int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, e := p.r.Read(b)
	p.n += int64(n)
	if p.fn != nil && (time.Since(p.last) >= 100*time.Millisecond || p.n == p.total || e == io.EOF) {
		p.last = time.Now()
		p.fn(p.direction, p.n, p.total)
	}
	return n, e
}

func (t Transfer) prepare(req *http.Request, fields string) (*multipartStream, error) {
	if len(t.Files) == 0 {
		return nil, nil
	}
	if req.Method == "GET" || req.Method == "HEAD" || len(t.Files) > 32 {
		return nil, errors.New("请选择可发送正文的方法，最多上传 32 个文件")
	}
	m := &multipartStream{}
	ready := false
	defer func() {
		if !ready {
			m.Close()
		}
	}()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	var parts []io.Reader
	var size int64
	flush := func() {
		b := bytes.Clone(buf.Bytes())
		parts = append(parts, bytes.NewReader(b))
		size += int64(len(b))
		buf.Reset()
	}
	for _, line := range strings.Split(fields, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) == "" || strings.ContainsAny(k, "\r\n\x00") {
			return nil, errors.New("文件上传文本字段应为每行 key=value")
		}
		if e := w.WriteField(strings.TrimSpace(k), v); e != nil {
			return nil, e
		}
	}
	for _, item := range t.Files {
		name := filepath.Base(item.Path)
		if strings.TrimSpace(item.Field) == "" || strings.ContainsAny(item.Field+name, "\r\n\x00") {
			return nil, errors.New("上传字段名或文件名无效")
		}
		f, e := os.Open(item.Path)
		if e != nil {
			return nil, errors.New("无法打开上传文件，请重新选择")
		}
		m.files = append(m.files, f)
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() {
			return nil, errors.New("只能上传普通文件")
		}
		if _, e = w.CreateFormFile(item.Field, name); e != nil {
			return nil, e
		}
		flush()
		parts = append(parts, io.LimitReader(f, info.Size()))
		size += info.Size()
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	flush()
	m.Reader = &progressReader{r: io.MultiReader(parts...), direction: "upload", total: size, fn: t.Progress}
	req.Body = m
	req.GetBody = nil
	req.ContentLength = size
	req.Header.Set("Content-Type", w.FormDataContentType())
	ready = true
	return m, nil
}

// 将选择的路径仅用于本次请求。临时文件与目标同目录，原子拒绝覆盖。
func (t Transfer) download(ctx context.Context, r *http.Response, limit int) ([]byte, int64, error) {
	path := t.DownloadPath
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		return nil, 0, errors.New("下载目标已存在或无法访问，请另选文件名")
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".opstool-api-*")
	if e != nil {
		return nil, 0, errors.New("无法创建下载临时文件")
	}
	defer os.Remove(f.Name())
	defer f.Close()
	reader := &progressReader{r: r.Body, direction: "download", total: r.ContentLength, fn: t.Progress}
	var preview bytes.Buffer
	b := make([]byte, 64<<10)
	for {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		n, err := reader.Read(b)
		if n > 0 {
			if _, e = f.Write(b[:n]); e != nil {
				return nil, 0, errors.New("写入下载文件失败")
			}
			if left := limit + 1 - preview.Len(); left > 0 {
				preview.Write(b[:min(n, left)])
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, errors.New("下载中断")
		}
	}
	if r.ContentLength >= 0 && reader.n != r.ContentLength {
		return nil, 0, errors.New("下载不完整")
	}
	if f.Sync() != nil || f.Close() != nil {
		return nil, 0, errors.New("下载写盘失败")
	}
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if e = atomicfile.Publish(f.Name(), path, false); e != nil {
		return nil, 0, errors.New("无法提交下载，请检查文件是否已经存在及目录权限")
	}
	return preview.Bytes(), reader.n, nil
}

// 限定请求的会话行为，禁止受保护内容随重定向流出。
type SessionOptions struct {
	NoRedirect bool
	Cookies    []*http.Cookie
	Capture    func(status int, h http.Header, body []byte, truncated bool) map[string]string
}
type sessionKey struct{}

func WithSession(ctx context.Context, opts SessionOptions) context.Context {
	return context.WithValue(ctx, sessionKey{}, opts)
}
func SecureSessionURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || isLoopbackHost(u.Hostname()))
}
func transferError(msg string) *core.Error {
	return core.NewError(core.ErrInvalid, "http.transfer", msg, nil)
}
