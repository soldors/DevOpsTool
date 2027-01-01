package main

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/soldors/winui/widget"
)

const (
	filePageLines   = 64
	fileReadChunk   = 64 << 10
	fileMaxCached   = 6
	filePlaceholder = "… 正在按需读取分页 …"
)

var (
	errFileUTF8    = errors.New("文件不是有效的 UTF-8 文本")
	errFileBinary  = errors.New("文件包含 NUL，按二进制处理")
	errFileChanged = errors.New("文件在查看期间被截短或替换")
	errFileTooMany = errors.New("文件行数超出当前平台整数范围")
)

var fileMaxInt = int(^uint(0) >> 1)

type fileLine struct {
	text string
	term string
}

type filePage struct {
	index int
	lines []fileLine
	bytes int64
}

type fileTextStats struct {
	Ready       bool
	IndexDone   bool
	Lines       int
	Checkpoints int
	CachedPages int
	CachedBytes int64
	Pending     int
	Indexing    bool
}

// fileTextSource is an on-demand UTF-8 file LogSource for the example viewer.
// A background pass builds a compact sparse checkpoint table (one int64 offset
// per 64 logical lines); lines are read in fixed pages by bounded background
// I/O and kept in a small LRU cache. At never performs file I/O on the UI
// thread: a missing page returns a placeholder and schedules its load, then the
// onChange callback asks the view to repaint when the page arrives.
type fileTextSource struct {
	path     string
	mu       sync.Mutex
	file     *os.File
	info     os.FileInfo
	size     int64
	modTime  time.Time
	gen      uint64
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	onChange func()

	indexing    bool
	indexDone   bool
	lineCount   int
	checkpoints []int64
	err         error

	cache      map[int]*filePage
	cacheOrder []int
	pending    map[int]bool
	loading    int
	closed     bool
}

func openFileTextSource(path string, onChange func()) (*fileTextSource, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if info.IsDir() {
		f.Close()
		return nil, errors.New("不能打开目录")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &fileTextSource{
		path: path, file: f, info: info, size: info.Size(), modTime: info.ModTime(),
		gen: 1, ctx: ctx, cancel: cancel, onChange: onChange,
		cache: make(map[int]*filePage), pending: make(map[int]bool),
	}
	if info.Size() == 0 {
		s.indexDone = true
		s.lineCount = 0
		return s, nil
	}
	s.indexing = true
	s.wg.Add(1)
	go s.indexLoop()
	return s, nil
}

func (s *fileTextSource) notify() {
	s.mu.Lock()
	closed := s.closed
	cb := s.onChange
	s.mu.Unlock()
	if !closed && cb != nil {
		cb()
	}
}

func (s *fileTextSource) setErr(err error) {
	s.mu.Lock()
	s.indexing = false
	s.indexDone = true
	if s.err == nil {
		s.err = err
	}
	s.lineCount = 0
	s.mu.Unlock()
	s.notify()
}

func (s *fileTextSource) stillSamePathLocked() bool {
	cur, err := os.Stat(s.path)
	if err != nil {
		return false
	}
	return cur.Size() == s.size && cur.ModTime().Equal(s.modTime) && os.SameFile(s.info, cur)
}

func indexUTF8Chunk(data []byte, carry *[]byte) error {
	buf := make([]byte, 0, len(*carry)+len(data))
	buf = append(buf, *carry...)
	buf = append(buf, data...)
	*carry = (*carry)[:0]
	for i := 0; i < len(buf); {
		if buf[i] == 0 {
			return errFileBinary
		}
		r, sz := utf8.DecodeRune(buf[i:])
		if r == utf8.RuneError && sz == 1 {
			if !utf8.FullRune(buf[i:]) {
				if len(buf)-i > utf8.UTFMax-1 {
					return errFileUTF8
				}
				*carry = append(*carry, buf[i:]...)
				return nil
			}
			return errFileUTF8
		}
		i += sz
	}
	return nil
}

func (s *fileTextSource) indexLoop() {
	defer s.wg.Done()
	s.mu.Lock()
	f := s.file
	size := s.size
	ctx := s.ctx
	s.mu.Unlock()
	if f == nil {
		return
	}
	buf := make([]byte, fileReadChunk)
	checkpoints := []int64{0}
	var lineIndex int64
	var off int64
	pendingCR := false
	var carry []byte
	var listErr error
	for off < size {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return
		}
		want := int64(len(buf))
		if rem := size - off; rem < want {
			want = rem
		}
		n, err := f.ReadAt(buf[:want], off)
		if n > 0 {
			chunk := buf[:n]
			if verr := indexUTF8Chunk(chunk, &carry); verr != nil {
				listErr = verr
				break
			}
			for i := 0; i < n; i++ {
				b := chunk[i]
				abs := off + int64(i)
				if pendingCR {
					pendingCR = false
					if b == '\n' {
						lineIndex++
						if lineIndex%int64(filePageLines) == 0 {
							checkpoints = append(checkpoints, abs+1)
						}
						continue
					}
					lineIndex++
					if lineIndex%int64(filePageLines) == 0 {
						checkpoints = append(checkpoints, abs)
					}
				}
				switch b {
				case '\r':
					pendingCR = true
				case '\n':
					lineIndex++
					if lineIndex%int64(filePageLines) == 0 {
						checkpoints = append(checkpoints, abs+1)
					}
				}
			}
			off += int64(n)
		}
		if err == io.EOF || n == 0 {
			if off < size {
				listErr = errFileChanged
			}
			break
		}
		if err != nil {
			listErr = err
			break
		}
	}
	if listErr == nil && pendingCR {
		lineIndex++
		if lineIndex%int64(filePageLines) == 0 {
			checkpoints = append(checkpoints, size)
		}
	}
	if listErr == nil && len(carry) != 0 {
		listErr = errFileUTF8
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if listErr == nil && !s.stillSamePathLocked() {
		listErr = errFileChanged
	}
	if listErr != nil {
		s.indexing = false
		s.indexDone = true
		s.err = listErr
		s.lineCount = 0
		s.mu.Unlock()
		s.notify()
		return
	}
	// A non-empty file always has at least the current (possibly trailing
	// empty) logical line.
	count64 := lineIndex + 1
	if count64 > int64(fileMaxInt) {
		s.indexing = false
		s.indexDone = true
		s.err = errFileTooMany
		s.lineCount = 0
		s.mu.Unlock()
		s.notify()
		return
	}
	s.lineCount = int(count64)
	if s.lineCount < 1 {
		s.lineCount = 1
	}
	s.checkpoints = checkpoints
	s.indexing = false
	s.indexDone = true
	s.mu.Unlock()
	s.notify()
}

func (s *fileTextSource) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.indexDone || s.err != nil {
		return 0
	}
	return s.lineCount
}

func (s *fileTextSource) Generation() uint64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

func (s *fileTextSource) Ready() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && s.indexDone && s.err == nil
}

func (s *fileTextSource) Err() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *fileTextSource) Closed() bool {
	if s == nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *fileTextSource) stats() fileTextStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := fileTextStats{
		Ready:       !s.closed && s.indexDone && s.err == nil,
		IndexDone:   s.indexDone,
		Lines:       s.lineCount,
		Checkpoints: len(s.checkpoints),
		CachedPages: len(s.cache),
		Pending:     len(s.pending) + s.loading,
		Indexing:    s.indexing,
	}
	for _, p := range s.cache {
		st.CachedBytes += p.bytes
	}
	return st
}

// At returns the cached line or a bounded placeholder while its page loads in
// the background. It never performs disk I/O on the caller (UI) thread.
func (s *fileTextSource) At(row int) widget.LogEntry {
	if s == nil {
		return widget.LogEntry{}
	}
	s.mu.Lock()
	if s.closed || s.err != nil || !s.indexDone || row < 0 || row >= s.lineCount {
		s.mu.Unlock()
		return widget.LogEntry{}
	}
	pageIdx := row / filePageLines
	if p := s.cache[pageIdx]; p != nil {
		local := row - pageIdx*filePageLines
		text := ""
		if local >= 0 && local < len(p.lines) {
			text = p.lines[local].text
		}
		s.mu.Unlock()
		return widget.LogEntry{Text: text}
	}
	if !s.pending[pageIdx] {
		s.pending[pageIdx] = true
		s.wg.Add(1)
		go s.loadPage(pageIdx)
	}
	s.mu.Unlock()
	return widget.LogEntry{Text: filePlaceholder}
}

func (s *fileTextSource) touchLocked(pageIdx int) {
	for i, x := range s.cacheOrder {
		if x == pageIdx {
			copy(s.cacheOrder[i:], s.cacheOrder[i+1:])
			s.cacheOrder = s.cacheOrder[:len(s.cacheOrder)-1]
			break
		}
	}
	s.cacheOrder = append(s.cacheOrder, pageIdx)
	for len(s.cacheOrder) > fileMaxCached {
		old := s.cacheOrder[0]
		s.cacheOrder = s.cacheOrder[1:]
		delete(s.cache, old)
	}
}

func (s *fileTextSource) loadPage(pageIdx int) {
	defer s.wg.Done()
	s.mu.Lock()
	f := s.file
	ctx := s.ctx
	if s.closed || s.err != nil || f == nil || pageIdx < 0 || pageIdx >= len(s.checkpoints) {
		delete(s.pending, pageIdx)
		s.mu.Unlock()
		return
	}
	offset := s.checkpoints[pageIdx]
	if pageIdx > fileMaxInt/filePageLines {
		delete(s.pending, pageIdx)
		s.mu.Unlock()
		return
	}
	startRow := pageIdx * filePageLines
	expected := min(filePageLines, s.lineCount-startRow)
	size := s.size
	s.loading++
	s.mu.Unlock()

	page, err := s.readPage(ctx, f, pageIdx, offset, expected, size)

	s.mu.Lock()
	s.loading--
	delete(s.pending, pageIdx)
	if s.closed {
		s.mu.Unlock()
		return
	}
	if err != nil {
		if s.err == nil {
			s.err = err
		}
	} else if s.err == nil {
		s.cache[pageIdx] = page
		s.touchLocked(pageIdx)
	}
	s.mu.Unlock()
	s.notify()
}

func (s *fileTextSource) readPage(ctx context.Context, f *os.File, pageIdx int, offset int64, expected int, size int64) (*filePage, error) {
	if expected <= 0 {
		return &filePage{index: pageIdx}, nil
	}
	s.mu.Lock()
	same := s.stillSamePathLocked()
	s.mu.Unlock()
	if !same {
		return nil, errFileChanged
	}
	buf := make([]byte, fileReadChunk)
	page := &filePage{index: pageIdx, lines: make([]fileLine, 0, expected)}
	var line []byte
	pendingCR := false
	emitted := 0
	var carry []byte
	off := offset
	stopped := false
	emit := func(term string) {
		text := string(line)
		page.lines = append(page.lines, fileLine{text: text, term: term})
		page.bytes += int64(len(text) + len(term))
		line = line[:0]
		emitted++
	}
	for off < size && emitted < expected && !stopped {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		want := int64(len(buf))
		if rem := size - off; rem < want {
			want = rem
		}
		n, err := f.ReadAt(buf[:want], off)
		if n > 0 {
			chunk := buf[:n]
			if verr := indexUTF8Chunk(chunk, &carry); verr != nil {
				return nil, verr
			}
			for i := 0; i < n; i++ {
				b := chunk[i]
				if pendingCR {
					pendingCR = false
					if b == '\n' {
						emit("\r\n")
						if emitted >= expected {
							stopped = true
							break
						}
						continue
					}
					emit("\r")
					if emitted >= expected {
						stopped = true
						break
					}
				}
				switch b {
				case '\r':
					pendingCR = true
				case '\n':
					emit("\n")
					if emitted >= expected {
						stopped = true
					}
				default:
					line = append(line, b)
				}
				if stopped {
					break
				}
			}
			off += int64(n)
		}
		if stopped {
			break
		}
		if err == io.EOF || n == 0 {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if !stopped && emitted < expected {
		if pendingCR {
			emit("\r")
		}
		if emitted < expected {
			emit("")
		}
	}
	if emitted != expected {
		return nil, errFileChanged
	}
	if len(carry) != 0 {
		return nil, errFileUTF8
	}
	s.mu.Lock()
	same = s.stillSamePathLocked()
	s.mu.Unlock()
	if !same {
		return nil, errFileChanged
	}
	return page, nil
}

// Close cancels background indexing/page I/O and closes the file handle
// immediately, before waiting for helper goroutines to observe cancellation.
func (s *fileTextSource) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	f := s.file
	s.file = nil
	s.cache = nil
	s.cacheOrder = nil
	s.pending = nil
	s.onChange = nil
	s.mu.Unlock()
	if f != nil {
		_ = f.Close()
	}
	s.wg.Wait()
}
