package ssh

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func sessionLogTestRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

// TestSessionLogStripsANSIWithSplitChunks 按单字节写入覆盖 ESC/CSI/OSC/DCS/ST、
// 两字节转义、SS3、C0 控制字符与多字节 UTF-8 的每一个切分点。
func TestSessionLogStripsANSIWithSplitChunks(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:              dir,
		HostName:         "ansi",
		SessionID:        1,
		DisableTimestamp: true,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}

	input := "\x1b[31mred\x1b[0m text\r\n" +
		"\x1b]0;window title\x07line2\n" +
		"\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\\n" +
		"\x1bPq#0;2;0;0;0\x1b\\dcs-ok\n" +
		"\x1b(Bcharset\x1b7\x1b8 ok\n" +
		"\x1bOPf1\x1bOQf2\n" +
		"\x1b[?25l\u4e2d\x1b[1;32m\u6587\x1b[0m\n" +
		"bell\x07del\x7fback\b\n"
	want := "red text\nline2\nlink\ndcs-ok\ncharset ok\nf1f2\n\u4e2d\u6587\nbelldelback\n"

	for i := 0; i < len(input); i++ {
		if err := rec.Write([]byte{input[i]}); err != nil {
			t.Fatalf("Write(byte %d): %v", i, err)
		}
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	got := sessionLogTestRead(t, rec.Path())
	if !utf8.Valid(got) {
		t.Fatalf("output is not valid UTF-8: %q", got)
	}
	if string(got) != want {
		t.Fatalf("output mismatch:\n got: %q\nwant: %q", got, want)
	}
}

// TestSessionLogTimestampPrefixPerLine 验证默认/显式打开时间戳时每行（含空行）
// 恰有一个前缀，跨块的行不重复加前缀，CRLF 不产生额外空行；也可显式关闭。
func TestSessionLogTimestampPrefixPerLine(t *testing.T) {
	cases := []struct {
		name string
		opts SessionLogOptions
	}{
		{name: "default-enabled"},
		{name: "explicit-timestamp", opts: SessionLogOptions{Timestamp: true}},
		{name: "disabled", opts: SessionLogOptions{DisableTimestamp: true}},
	}
	wantLines := []string{"hello", "", "world", "tail"}
	pieces := []string{"hel", "lo\n", "\n", "wor", "ld\r", "\n", "tail"}
	prefixRE := regexp.MustCompile(`^\[(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})\] (.*)$`)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.Dir = t.TempDir()
			opts.HostName = "ts"
			opts.SessionID = 1
			rec, err := NewSessionRecorder(opts)
			if err != nil {
				t.Fatalf("NewSessionRecorder: %v", err)
			}
			for i, piece := range pieces {
				if err := rec.Write([]byte(piece)); err != nil {
					t.Fatalf("Write piece %d: %v", i, err)
				}
			}
			if err := rec.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}

			data := sessionLogTestRead(t, rec.Path())
			if !utf8.Valid(data) {
				t.Fatalf("output is not valid UTF-8: %q", data)
			}
			lines := strings.Split(string(data), "\n")
			if len(lines) != len(wantLines) {
				t.Fatalf("got %d lines %q, want %d lines", len(lines), lines, len(wantLines))
			}
			for i, line := range lines {
				if tc.opts.DisableTimestamp {
					if line != wantLines[i] {
						t.Fatalf("line %d = %q, want %q (no timestamp)", i, line, wantLines[i])
					}
					continue
				}
				m := prefixRE.FindStringSubmatch(line)
				if m == nil {
					t.Fatalf("line %d %q has no/invalid timestamp prefix", i, line)
				}
				if m[2] != wantLines[i] {
					t.Fatalf("line %d content = %q, want %q", i, m[2], wantLines[i])
				}
				if _, err := time.ParseInLocation("2006-01-02 15:04:05", m[1], time.Local); err != nil {
					t.Fatalf("line %d timestamp %q is not a local time: %v", i, m[1], err)
				}
			}
		})
	}
}

// TestSessionLogRawANSIMode 验证 RawANSI 原样写入：不剥离、不改 CRLF、不修
// 复不完整 UTF-8、不丢弃控制字节，也不加时间戳；Flush 后内容即可见。
func TestSessionLogRawANSIMode(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:       dir,
		HostName:  "raw",
		SessionID: 2,
		RawANSI:   true,
		Timestamp: true,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}
	chunks := [][]byte{
		[]byte("\x1b[31mred"),
		[]byte("\x1b[0m\r\n"),
		{0xe4, 0xb8}, // 拆开的多字节 UTF-8，raw 模式必须原样保留
		{0xad, 0x00, 0xff, '\n'},
	}
	for i, chunk := range chunks {
		if err := rec.Write(chunk); err != nil {
			t.Fatalf("Write chunk %d: %v", i, err)
		}
	}
	if err := rec.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	got := sessionLogTestRead(t, rec.Path())
	want := bytes.Join(chunks, []byte{})
	if !bytes.Equal(got, want) {
		t.Fatalf("raw output mismatch:\n got: %q\nwant: %q", got, want)
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestSessionLogFilenameSanitization(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"web-01.example.com", "web-01.example.com"},
		{`a<b>c:d"e/f\g|h?i*j`, "a_b_c_d_e_f_g_h_i_j"},
		{"server. ", "server"},
		{"host..", "host"},
		{"...", "host"},
		{"", "host"},
		{"bad\x00\x1f\x7fhost", "bad___host"},
		{"caf\u00e9", "caf\u00e9"},
	}
	for _, tc := range cases {
		if got := sanitizeSessionLogHost(tc.in); got != tc.want {
			t.Errorf("sanitizeSessionLogHost(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// 目录不存在时由构造器创建；文件名形如 <YYYYMMDD>_<host>_<id>.log。
	dir := filepath.Join(t.TempDir(), "nested", "logs")
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:       dir,
		HostName:  "web:01 ",
		SessionID: 7,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}
	today := time.Now().Format("20060102")
	wantName := today + "_web_01_7.log"
	if got := filepath.Base(rec.Path()); got != wantName {
		t.Fatalf("log base name = %q, want %q", got, wantName)
	}
	if got := filepath.Base(filepath.Dir(rec.Path())); got != "logs" {
		t.Fatalf("log parent directory = %q, want %q", got, "logs")
	}
	if _, err := os.Stat(rec.Path()); err != nil {
		t.Fatalf("log file was not created: %v", err)
	}
	if paths := rec.Paths(); len(paths) != 1 || paths[0] != rec.Path() {
		t.Fatalf("Paths() = %v, want [%s]", paths, rec.Path())
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// TestSessionLogRotationAtSmallMaxBytes 用很小的阈值验证多次 Write 跨轮转边界时
// 内容不丢不重，按 _2.log、_3.log 顺序轮转，每个文件不超过阈值。
func TestSessionLogRotationAtSmallMaxBytes(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:       dir,
		HostName:  "rot",
		SessionID: 9,
		RawANSI:   true,
		MaxBytes:  16,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}
	input := []byte("0123456789abcdefghijklmnopqrstuvwxyzABCD") // 40 字节
	chunks := [][]byte{input[:5], input[5:20], input[20:21], input[21:]}
	for i, chunk := range chunks {
		if err := rec.Write(chunk); err != nil {
			t.Fatalf("Write chunk %d: %v", i, err)
		}
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	paths := rec.Paths()
	if len(paths) != 3 {
		t.Fatalf("got %d files %v, want 3", len(paths), paths)
	}
	date := time.Now().Format("20060102")
	wantNames := []string{
		date + "_rot_9.log",
		date + "_rot_9_2.log",
		date + "_rot_9_3.log",
	}
	wantSizes := []int64{16, 16, 8}
	var combined []byte
	for i, path := range paths {
		if got := filepath.Base(path); got != wantNames[i] {
			t.Errorf("file %d name = %q, want %q", i, got, wantNames[i])
		}
		data := sessionLogTestRead(t, path)
		if int64(len(data)) != wantSizes[i] {
			t.Errorf("file %d size = %d, want %d", i, len(data), wantSizes[i])
		}
		if int64(len(data)) > 16 {
			t.Errorf("file %d exceeds MaxBytes: %d", i, len(data))
		}
		combined = append(combined, data...)
	}
	if !bytes.Equal(combined, input) {
		t.Fatalf("concatenated rotated files = %q, want %q", combined, input)
	}
	if got := rec.Path(); got != paths[len(paths)-1] {
		t.Fatalf("Path() = %q, want current file %q", got, paths[len(paths)-1])
	}
	if _, err := os.Stat(filepath.Join(dir, date+"_rot_9_4.log")); !os.IsNotExist(err) {
		t.Fatalf("unexpected _4.log file (stat err = %v)", err)
	}
}

// TestSessionLogRotationKeepsUTF8Valid 验证干净模式在极小的 MaxBytes 下轮转时
// 不会从多字节 UTF-8 字符中间切开，每个文件自身仍是合法 UTF-8。
func TestSessionLogRotationKeepsUTF8Valid(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:              dir,
		HostName:         "utf8rot",
		SessionID:        4,
		MaxBytes:         10,
		DisableTimestamp: true,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}
	input := []byte("\u4e2d\u6587abc\u4e2d\u6587def\u4e2d\u6587") // 24 字节
	// 切分点故意落在 UTF-8 字符内部，同时覆盖跨 Write 的字符与跨文件的字符。
	chunks := [][]byte{input[:2], input[2:7], input[7:15], input[15:]}
	for i, chunk := range chunks {
		if err := rec.Write(chunk); err != nil {
			t.Fatalf("Write chunk %d: %v", i, err)
		}
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	paths := rec.Paths()
	if len(paths) < 2 {
		t.Fatalf("expected rotation, got %d file(s)", len(paths))
	}
	var combined []byte
	for _, path := range paths {
		data := sessionLogTestRead(t, path)
		if !utf8.Valid(data) {
			t.Errorf("file %s is not valid UTF-8: %q", filepath.Base(path), data)
		}
		if len(data) > 10 {
			t.Errorf("file %s size %d exceeds MaxBytes 10", filepath.Base(path), len(data))
		}
		combined = append(combined, data...)
	}
	if !bytes.Equal(combined, input) {
		t.Fatalf("concatenated rotated files = %q, want %q", combined, input)
	}
	if !utf8.Valid(combined) {
		t.Fatalf("concatenated output is not valid UTF-8: %q", combined)
	}
}

// TestSessionLogCloseFlushesAndIsIdempotent 验证 Close 会刷出未换行的缓冲数据，
// 重复 Close 返回 nil，Close 后的 Write/Flush 返回 os.ErrClosed。
func TestSessionLogCloseFlushesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:       dir,
		HostName:  "close",
		SessionID: 1,
		RawANSI:   true,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}
	payload := []byte("buffered without newline\x00\xff")
	if err := rec.Write(payload); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("second Close: %v, want nil", err)
	}
	got := sessionLogTestRead(t, rec.Path())
	if !bytes.Equal(got, payload) {
		t.Fatalf("file content after Close = %q, want %q", got, payload)
	}
	if err := rec.Write([]byte("after close")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Write after Close = %v, want os.ErrClosed", err)
	}
	if err := rec.Flush(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Flush after Close = %v, want os.ErrClosed", err)
	}
}

// TestSessionLogCloseReplacesIncompleteUTF8 验证干净模式 Close 时残留的不完整
// UTF-8 字节以 U+FFFD 写出，不丢数据也不输出非法 UTF-8。
func TestSessionLogCloseReplacesIncompleteUTF8(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:              dir,
		HostName:         "utf8close",
		SessionID:        1,
		DisableTimestamp: true,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}
	if err := rec.Write([]byte("ok\xe4\xb8")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got := sessionLogTestRead(t, rec.Path())
	if !utf8.Valid(got) {
		t.Fatalf("output is not valid UTF-8: %q", got)
	}
	if string(got) != "ok\uFFFD\uFFFD" {
		t.Fatalf("output = %q, want %q", got, "ok\uFFFD\uFFFD")
	}
}

// TestSessionLogConcurrentWrites 验证并发 Write 不会丢行、撕行或破坏轮转顺序。
func TestSessionLogConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:       dir,
		HostName:  "conc",
		SessionID: 1,
		RawANSI:   true,
		MaxBytes:  128,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}

	const workers = 8
	const perWorker = 40
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				line := fmt.Sprintf("worker-%02d-line-%02d\n", w, i)
				if err := rec.Write([]byte(line)); err != nil {
					errCh <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent Write: %v", err)
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	paths := rec.Paths()
	if len(paths) < 2 {
		t.Fatalf("expected rotation, got %d file(s)", len(paths))
	}
	var all []byte
	for _, path := range paths {
		data := sessionLogTestRead(t, path)
		if len(data) > 128 {
			t.Errorf("file %s size %d exceeds MaxBytes 128", filepath.Base(path), len(data))
		}
		all = append(all, data...)
	}
	lines := strings.Split(strings.TrimSuffix(string(all), "\n"), "\n")
	if len(lines) != workers*perWorker {
		t.Fatalf("got %d lines, want %d", len(lines), workers*perWorker)
	}
	seen := make(map[string]int, len(lines))
	for _, line := range lines {
		seen[line]++
	}
	for w := 0; w < workers; w++ {
		for i := 0; i < perWorker; i++ {
			key := fmt.Sprintf("worker-%02d-line-%02d", w, i)
			if seen[key] != 1 {
				t.Errorf("line %q appeared %d times, want 1", key, seen[key])
			}
		}
	}
}

func TestSessionLogDefaultMaxBytes(t *testing.T) {
	if DefaultSessionLogMaxBytes != 50<<20 {
		t.Fatalf("DefaultSessionLogMaxBytes = %d, want %d", DefaultSessionLogMaxBytes, int64(50<<20))
	}
	rec, err := NewSessionRecorder(SessionLogOptions{
		Dir:       t.TempDir(),
		HostName:  "defaults",
		SessionID: 1,
	})
	if err != nil {
		t.Fatalf("NewSessionRecorder: %v", err)
	}
	if rec.maxBytes != DefaultSessionLogMaxBytes {
		t.Fatalf("default maxBytes = %d, want %d", rec.maxBytes, DefaultSessionLogMaxBytes)
	}
	if err := rec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
