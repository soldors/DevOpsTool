// sessionlog.go · SSH 终端会话输出记录器。
//
// 默认模式剥离 ANSI/CSI/OSC/DCS 控制序列与不可见控制字符，输出合法 UTF-8
// 文本，并为每一行加本地时间前缀 "[YYYY-MM-DD HH:MM:SS] "；RawANSI 模式
// 原样写入字节且不加时间戳。两种模式都按 MaxBytes 自动轮转文件。
package ssh

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultSessionLogMaxBytes 是单个会话日志文件默认的轮转阈值（50 MiB）。
	DefaultSessionLogMaxBytes int64 = 50 << 20

	sessionLogBufSize        = 32 << 10
	sessionLogFlushThreshold = 8 << 10
	sessionLogFlushInterval  = time.Second
)

// SessionLogOptions 配置 NewSessionRecorder 创建的记录器。
type SessionLogOptions struct {
	// Dir 是输出目录；空值表示当前目录。目录不存在时会被创建。
	Dir string

	// HostName 是文件名中的远端主机标签。按 Windows 文件系统规则清理；
	// 清理后为空时使用 "host"。
	HostName string

	// SessionID 追加到文件名。
	SessionID int

	// RawANSI 绕过所有转换：字节按原样写入，不剥离 ANSI、不修复 UTF-8，
	// 也不加行时间戳。
	RawANSI bool

	// MaxBytes 是单文件轮转阈值；达到后切换到 _2.log、_3.log 等。
	// <= 0 时使用 DefaultSessionLogMaxBytes。
	MaxBytes int64

	// Timestamp 表示调用方希望启用行时间戳。干净（非 raw）模式默认启用
	// 时间戳；关闭请使用 DisableTimestamp。RawANSI 模式从不写时间戳。
	Timestamp bool

	// DisableTimestamp 关闭干净模式的行时间戳前缀；对 RawANSI 模式无效。
	DisableTimestamp bool
}

// SessionRecorder 把一个 SSH 会话的终端输出持续写入本地日志文件。
//
// Write、Flush、Close、Path 与 Paths 可安全并发调用；Close 可重复调用。
type SessionRecorder struct {
	mu sync.Mutex

	dir        string
	base       string
	raw        bool
	timestamps bool
	maxBytes   int64
	clock      func() time.Time

	file  *os.File
	bw    *bufio.Writer
	size  int64
	index int
	path  string
	paths []string

	closed      bool
	atLineStart bool
	ansiMode    sessionLogANSIMode
	suppressLF  bool
	utf8Carry   []byte
	out         []byte
	lineFlushed bool
	lastFlush   time.Time
}

type sessionLogANSIMode uint8

const (
	sessionLogANSIGround sessionLogANSIMode = iota
	sessionLogANSIEsc
	sessionLogANSIEscIntermediate
	sessionLogANSICSI
	sessionLogANSIOSC
	sessionLogANSIOSCEsc
	sessionLogANSIString
	sessionLogANSIStringEsc
)

// NewSessionRecorder 创建日志目录并打开（或追加）第一个日志文件。
func NewSessionRecorder(opts SessionLogOptions) (*SessionRecorder, error) {
	dir := opts.Dir
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("ssh: session log: create directory: %w", err)
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultSessionLogMaxBytes
	}

	clock := time.Now
	createdAt := clock()
	base := createdAt.Format("20060102") + "_" + sanitizeSessionLogHost(opts.HostName) + "_" + strconv.Itoa(opts.SessionID)

	r := &SessionRecorder{
		dir:         dir,
		base:        base,
		raw:         opts.RawANSI,
		timestamps:  !opts.RawANSI && !opts.DisableTimestamp,
		maxBytes:    maxBytes,
		clock:       clock,
		index:       1,
		atLineStart: true,
		ansiMode:    sessionLogANSIGround,
		lastFlush:   createdAt,
	}

	path := filepath.Join(dir, base+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("ssh: session log: open: %w", err)
	}
	r.file = f
	r.bw = bufio.NewWriterSize(f, sessionLogBufSize)
	r.path = path
	r.paths = []string{path}
	if fi, statErr := f.Stat(); statErr == nil {
		r.size = fi.Size()
	}
	return r, nil
}

// sanitizeSessionLogHost 清理主机名中的 Windows 非法文件名字符与控制字符，
// 去掉结尾的点/空格；结果为空时返回 "host"。
func sanitizeSessionLogHost(host string) string {
	var b strings.Builder
	b.Grow(len(host))
	for _, ru := range host {
		switch {
		case unicode.IsControl(ru):
			b.WriteRune('_')
		case ru == '<' || ru == '>' || ru == ':' || ru == '"' ||
			ru == '/' || ru == '\\' || ru == '|' || ru == '?' || ru == '*':
			b.WriteRune('_')
		default:
			b.WriteRune(ru)
		}
	}
	name := strings.TrimRight(b.String(), ". ")
	if name == "" {
		return "host"
	}
	return name
}

// Write 记录一段终端输出。p 不会被保留。关闭后调用返回 os.ErrClosed。
func (r *SessionRecorder) Write(p []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return fmt.Errorf("ssh: session log: write: %w", os.ErrClosed)
	}
	if len(p) == 0 {
		return nil
	}
	r.lineFlushed = false

	if r.raw {
		if err := r.writeOut(p, false); err != nil {
			return err
		}
		if bytes.IndexByte(p, '\n') >= 0 || bytes.IndexByte(p, '\r') >= 0 {
			r.lineFlushed = true
		}
	} else {
		r.out = r.out[:0]
		for _, b := range p {
			r.consumeByte(b)
		}
		if len(r.out) > 0 {
			if err := r.writeOut(r.out, true); err != nil {
				return err
			}
		}
		r.out = r.out[:0]
	}
	return r.maybeFlushLocked()
}

// Flush 把缓冲数据写入文件。未完成的多字节 UTF-8 字符或转义序列会继续保留，
// 等待后续 Write。
func (r *SessionRecorder) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return fmt.Errorf("ssh: session log: flush: %w", os.ErrClosed)
	}
	return r.flushLocked()
}

// Close 刷出所有待写内容并关闭当前文件；重复调用安全且返回 nil。
// 关闭时仍不完整的 UTF-8 字节会以 U+FFFD 写出，未完成的转义序列被丢弃。
func (r *SessionRecorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return nil
	}
	r.closed = true

	var errs []error
	if !r.raw {
		r.out = r.out[:0]
		// 流结束时仍不完整的 UTF-8 字节不应丢失，也不能写出非法 UTF-8。
		for len(r.utf8Carry) > 0 {
			ru, size := utf8.DecodeRune(r.utf8Carry)
			if size <= 0 {
				size = 1
			}
			r.appendRune(ru)
			r.utf8Carry = r.utf8Carry[size:]
		}
		r.utf8Carry = nil
		r.suppressLF = false
		if len(r.out) > 0 {
			if err := r.writeOut(r.out, true); err != nil {
				errs = append(errs, err)
			}
		}
		r.out = r.out[:0]
	}
	if r.bw != nil {
		if err := r.bw.Flush(); err != nil {
			errs = append(errs, err)
		}
	}
	if r.file != nil {
		if err := r.file.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	r.file = nil
	r.bw = nil

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// Path 返回当前正在写入的日志文件路径。
func (r *SessionRecorder) Path() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.path
}

// Paths 返回本记录器依次打开过的全部日志文件路径（含轮转文件）。
func (r *SessionRecorder) Paths() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.paths))
	copy(out, r.paths)
	return out
}

// consumeByte 推进 ANSI 解析状态机；只有普通文本字节进入 UTF-8 累积器。
func (r *SessionRecorder) consumeByte(b byte) {
	switch r.ansiMode {
	case sessionLogANSIGround:
		r.groundByte(b)
	case sessionLogANSIEsc:
		switch {
		case b == 0x1b:
			// 新的 ESC 重新开始转义序列。
		case b == '[':
			r.ansiMode = sessionLogANSICSI
		case b == ']':
			r.ansiMode = sessionLogANSIOSC
		case b == 'P' || b == 'X' || b == '^' || b == '_':
			r.ansiMode = sessionLogANSIString
		case b == 'O' || b == 'N':
			// SS2/SS3：后跟参数字节与终止字节（如 ESC O P）。
			r.ansiMode = sessionLogANSICSI
		case b >= 0x20 && b <= 0x2f:
			r.ansiMode = sessionLogANSIEscIntermediate
		case b >= 0x30 && b <= 0x7e:
			r.ansiMode = sessionLogANSIGround
		default:
			// 非法后续（例如换行）：丢弃 ESC，按普通字节处理。
			r.ansiMode = sessionLogANSIGround
			r.groundByte(b)
		}
	case sessionLogANSIEscIntermediate:
		switch {
		case b == 0x1b:
			r.ansiMode = sessionLogANSIEsc
		case b >= 0x20 && b <= 0x2f:
			// 更多中间字节。
		case b >= 0x30 && b <= 0x7e:
			r.ansiMode = sessionLogANSIGround
		default:
			r.ansiMode = sessionLogANSIGround
			r.groundByte(b)
		}
	case sessionLogANSICSI:
		switch {
		case b == 0x1b:
			r.ansiMode = sessionLogANSIEsc
		case b >= 0x20 && b <= 0x3f:
			// 参数字节 / 中间字节。
		case b >= 0x40 && b <= 0x7e:
			r.ansiMode = sessionLogANSIGround
		case b == 0x7f:
			// 忽略序列中的 DEL。
		default:
			r.ansiMode = sessionLogANSIGround
			r.groundByte(b)
		}
	case sessionLogANSIOSC:
		switch {
		case b == 0x07:
			r.ansiMode = sessionLogANSIGround
		case b == 0x1b:
			r.ansiMode = sessionLogANSIOSCEsc
		default:
			// 丢弃 OSC 负载。
		}
	case sessionLogANSIOSCEsc:
		switch {
		case b == '\\' || b == 0x07:
			r.ansiMode = sessionLogANSIGround
		case b == 0x1b:
			// 保持等待 ST 的第二个字节。
		default:
			r.ansiMode = sessionLogANSIOSC
		}
	case sessionLogANSIString:
		if b == 0x1b {
			r.ansiMode = sessionLogANSIStringEsc
		}
	case sessionLogANSIStringEsc:
		switch {
		case b == '\\':
			r.ansiMode = sessionLogANSIGround
		case b == 0x1b:
			// 保持等待 ST 的第二个字节。
		default:
			r.ansiMode = sessionLogANSIString
		}
	}
}

// groundByte 处理普通文本与控制字符。CR/CRLF 归一化为一个换行；其它不可见
// 控制字符被丢弃。文本字节进入 UTF-8 累积器，避免跨 Write 拆坏多字节字符。
func (r *SessionRecorder) groundByte(b byte) {
	if r.suppressLF {
		r.suppressLF = false
		if b == '\n' {
			return
		}
	}
	switch b {
	case 0x1b:
		r.ansiMode = sessionLogANSIEsc
	case '\r':
		r.suppressLF = true
		r.feedUTF8('\n')
	case '\n', '\t':
		r.feedUTF8(b)
	default:
		if b < 0x20 || b == 0x7f {
			return
		}
		r.feedUTF8(b)
	}
}

// feedUTF8 累积普通文本字节；完整 UTF-8 字符立即输出，不完整的保留到后续
// Write。非法编码以 U+FFFD 输出，保证结果始终是合法 UTF-8。
func (r *SessionRecorder) feedUTF8(b byte) {
	r.utf8Carry = append(r.utf8Carry, b)
	for len(r.utf8Carry) > 0 {
		if !utf8.FullRune(r.utf8Carry) {
			return
		}
		ru, size := utf8.DecodeRune(r.utf8Carry)
		if size <= 0 {
			size = 1
		}
		r.appendRune(ru)
		r.utf8Carry = r.utf8Carry[size:]
	}
}

// appendRune 把完整字符追加到本次 Write 的输出缓冲，并处理行首时间戳与换行。
func (r *SessionRecorder) appendRune(ru rune) {
	if r.atLineStart {
		if r.timestamps {
			r.out = append(r.out, '[')
			r.out = append(r.out, r.clock().Format("2006-01-02 15:04:05")...)
			r.out = append(r.out, ']', ' ')
		}
		r.atLineStart = false
	}
	if ru == '\n' {
		r.out = append(r.out, '\n')
		r.atLineStart = true
		r.lineFlushed = true
		return
	}
	r.out = utf8.AppendRune(r.out, ru)
}

// maybeFlushLocked 在遇到换行、缓冲达到阈值或距上次刷出超过间隔时刷出。
func (r *SessionRecorder) maybeFlushLocked() error {
	if r.bw == nil {
		return nil
	}
	if !r.lineFlushed &&
		r.bw.Buffered() < sessionLogFlushThreshold &&
		time.Since(r.lastFlush) < sessionLogFlushInterval {
		return nil
	}
	return r.flushLocked()
}

func (r *SessionRecorder) flushLocked() error {
	if r.bw == nil {
		return nil
	}
	if err := r.bw.Flush(); err != nil {
		return err
	}
	r.lastFlush = time.Now()
	return nil
}

// writeOut 把 data 写入文件，必要时在 MaxBytes 边界拆分并轮转。clean 为真时
// 不在多字节 UTF-8 字符中间切开文件，保证每个日志文件自身是合法 UTF-8。
func (r *SessionRecorder) writeOut(data []byte, clean bool) error {
	for len(data) > 0 {
		if r.file == nil || r.bw == nil {
			return fmt.Errorf("ssh: session log: write: %w", os.ErrClosed)
		}
		if r.size >= r.maxBytes {
			if err := r.rotate(); err != nil {
				return err
			}
			if r.file == nil {
				return errors.New("ssh: session log: rotate: file unavailable")
			}
		}

		remaining := r.maxBytes - r.size
		n := len(data)
		if int64(n) > remaining {
			n = int(remaining)
		}
		if clean && n < len(data) && !utf8.RuneStart(data[n]) {
			// 切割点落在多字节字符内部，回退到该字符的起始字节。
			for n > 0 && !utf8.RuneStart(data[n]) {
				n--
			}
			if n == 0 {
				if r.size > 0 {
					// 当前文件放不下下一个完整字符，换新文件。
					if err := r.rotate(); err != nil {
						return err
					}
					continue
				}
				// 空文件的阈值比单个字符还小：宁可超出阈值，也不拆坏 UTF-8。
				_, size := utf8.DecodeRune(data)
				if size <= 0 {
					size = 1
				}
				n = size
				if n > len(data) {
					n = len(data)
				}
			}
		}
		if n <= 0 {
			// 只在阈值配置异常时可能出现；防御性轮转。
			if err := r.rotate(); err != nil {
				return err
			}
			continue
		}
		if _, err := r.bw.Write(data[:n]); err != nil {
			return err
		}
		r.size += int64(n)
		data = data[n:]
	}
	return nil
}

// rotate 刷出并关闭当前文件，切换到下一个 _N.log 文件。
func (r *SessionRecorder) rotate() error {
	var errs []error
	if r.bw != nil {
		if err := r.bw.Flush(); err != nil {
			errs = append(errs, err)
		}
	}
	if r.file != nil {
		if err := r.file.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	r.file = nil
	r.bw = nil

	r.index++
	path := filepath.Join(r.dir, r.sessionLogName(r.index))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		errs = append(errs, fmt.Errorf("ssh: session log: rotate open: %w", err))
		return errors.Join(errs...)
	}
	r.file = f
	r.bw = bufio.NewWriterSize(f, sessionLogBufSize)
	r.path = path
	r.paths = append(r.paths, path)
	r.size = 0
	if fi, statErr := f.Stat(); statErr == nil {
		r.size = fi.Size()
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (r *SessionRecorder) sessionLogName(index int) string {
	if index <= 1 {
		return r.base + ".log"
	}
	return r.base + "_" + strconv.Itoa(index) + ".log"
}
