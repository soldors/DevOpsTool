package main

import (
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/soldors/winui/widget"
)

const (
	filePageLines   = 64
	fileReadChunk   = 64 << 10
	fileMaxCached   = 6
	filePageTarget  = 2 << 20
	fileLineLimit   = 8 << 20
	fileCacheLimit  = 16 << 20
	fileIndexLimit  = 1 << 20
	filePlaceholder = "… 正在按需读取分页 …"
)

var (
	errFileIndex   = errors.New("文件稀疏索引超出 1048576 页上限")
	errFileLine    = errors.New("文件单行超过 8 MiB 查看上限")
	errFileUTF8    = errors.New("文件不是有效的 UTF-8 文本")
	errFileBinary  = errors.New("文件包含 NUL，按二进制处理")
	errFileChanged = errors.New("文件在查看期间被截短或替换")
	errFileTooMany = errors.New("文件行数超出当前平台整数范围")
)

var fileMaxInt = int(^uint(0) >> 1)

type fileCheckpoint struct {
	offset int64
	row    int
}

type filePage struct {
	lines []string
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
// A background pass builds a compact sparse checkpoint table (at most 64 lines per page,
// split earlier for large payloads); pages are read by bounded background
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
	checkpoints []fileCheckpoint
	err         error

	cache              map[int]*filePage
	cacheOrder         []int
	pending            map[int]bool
	requests           chan int
	closeOnce          sync.Once
	drawing, requested bool
	closed             bool
}

func newFileSource(path string, onChange func()) *fileTextSource {
	ctx, cancel := context.WithCancel(context.Background())
	return &fileTextSource{path: path, gen: 1, ctx: ctx, cancel: cancel, onChange: onChange, indexing: true, requests: make(chan int, fileMaxCached), cache: make(map[int]*filePage), pending: make(map[int]bool)}
}

// open executes on the reader worker in the viewer. Do not hold mu across
// file system calls, including Stat (which may involve a network redirector).
func (s *fileTextSource) open() error {
	f, err := os.Open(s.path)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		if err != nil {
			return err
		}
		return errors.New("请选择普通文本文件")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		f.Close()
		return context.Canceled
	}
	s.file, s.info, s.size, s.modTime = f, info, info.Size(), info.ModTime()
	if s.size == 0 {
		s.indexing = false
		s.indexDone = true
	}
	s.mu.Unlock()
	return nil
}

func (s *fileTextSource) run() {
	defer s.wg.Done()
	if s.size == 0 {
		s.notify()
		return
	}
	s.indexLoop()
	if !s.Ready() {
		return
	}
	for {
		select {
		case <-s.ctx.Done():
			return
		case page := <-s.requests:
			s.loadPage(page)
		}
	}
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

func (s *fileTextSource) stillSamePath() bool {
	cur, err := os.Stat(s.path)
	if err != nil {
		return false
	}
	return cur.Size() == s.size && cur.ModTime().Equal(s.modTime) && os.SameFile(s.info, cur)
}

func indexUTF8Chunk(data []byte, carry *[]byte) error {
	buf := data
	if len(*carry) != 0 {
		buf = append(*carry, data...)
	}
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
	s.mu.Lock()
	f := s.file
	size := s.size
	ctx := s.ctx
	s.mu.Unlock()
	if f == nil {
		return
	}
	buf := make([]byte, fileReadChunk)
	checkpoints := []fileCheckpoint{{}}
	var lineIndex int
	var lineStart int64
	finishLine := func(next int64) error {
		if lineIndex >= fileMaxInt-1 {
			return errFileTooMany
		}
		lineIndex++
		lineStart = next
		last := checkpoints[len(checkpoints)-1]
		if lineIndex-last.row >= filePageLines || next-last.offset >= filePageTarget {
			if len(checkpoints) >= fileIndexLimit {
				return errFileIndex
			}
			checkpoints = append(checkpoints, fileCheckpoint{offset: next, row: lineIndex})
		}
		return nil
	}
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
			for i, b := range chunk {
				abs := off + int64(i)
				if pendingCR {
					pendingCR = false
					if b == '\n' {
						listErr = finishLine(abs + 1)
						if listErr != nil {
							break
						}
						continue
					}
					if listErr = finishLine(abs); listErr != nil {
						break
					}
				}
				switch b {
				case '\r':
					pendingCR = true
				case '\n':
					listErr = finishLine(abs + 1)
				default:
					if abs-lineStart >= fileLineLimit {
						listErr = errFileLine
					}
				}
				if listErr != nil {
					break
				}
			}
			if listErr != nil {
				break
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
		listErr = finishLine(size)
	}
	if listErr == nil && len(carry) != 0 {
		listErr = errFileUTF8
	}
	if listErr == nil && !s.stillSamePath() {
		listErr = errFileChanged
	}
	if listErr != nil {
		s.setErr(listErr)
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.lineCount = lineIndex + 1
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
		Pending:     len(s.pending),
		Indexing:    s.indexing,
	}
	for _, p := range s.cache {
		st.CachedBytes += p.bytes
	}
	return st
}

// Placeholder rows are short. Avoid queuing a whole screen of pages before
// the first real wrapped row has arrived and its visual height is known.
func (s *fileTextSource) setDrawing(active bool) {
	s.mu.Lock()
	s.drawing, s.requested = active, false
	s.mu.Unlock()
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
	pageIdx := sort.Search(len(s.checkpoints), func(i int) bool { return s.checkpoints[i].row > row }) - 1
	if p := s.cache[pageIdx]; p != nil {
		text := p.lines[row-s.checkpoints[pageIdx].row]
		s.touchLocked(pageIdx)
		s.mu.Unlock()
		return widget.LogEntry{Text: text}
	}
	if s.drawing {
		if s.requested {
			s.mu.Unlock()
			return widget.LogEntry{Text: filePlaceholder}
		}
		s.requested = true
	}
	if !s.pending[pageIdx] {
		select {
		case s.requests <- pageIdx:
			s.pending[pageIdx] = true
		default: // A completion invalidates the view and retries visible misses.
		}
	}
	s.mu.Unlock()
	return widget.LogEntry{Text: filePlaceholder}
}

func (s *fileTextSource) touchLocked(pageIdx int) {
	for i, x := range s.cacheOrder {
		if x == pageIdx {
			copy(s.cacheOrder[i:], s.cacheOrder[i+1:])
			s.cacheOrder[len(s.cacheOrder)-1] = pageIdx
			return
		}
	}
	s.cacheOrder = append(s.cacheOrder, pageIdx)
	var used int64
	for _, p := range s.cache {
		used += p.bytes
	}
	for len(s.cacheOrder) > fileMaxCached || used > fileCacheLimit {
		old := s.cacheOrder[0]
		used -= s.cache[old].bytes
		delete(s.cache, old)
		s.cacheOrder = s.cacheOrder[1:]
	}
}

func (s *fileTextSource) loadPage(pageIdx int) {
	s.mu.Lock()
	if s.closed || s.err != nil {
		s.mu.Unlock()
		return
	}
	f := s.file
	start := s.checkpoints[pageIdx]
	end := fileCheckpoint{offset: s.size, row: s.lineCount}
	if pageIdx+1 < len(s.checkpoints) {
		end = s.checkpoints[pageIdx+1]
	}
	s.mu.Unlock()

	page, err := s.readPage(f, start, end)
	s.mu.Lock()
	delete(s.pending, pageIdx)
	if s.closed {
		s.mu.Unlock()
		return
	}
	if err != nil {
		s.err = err
	} else {
		s.cache[pageIdx] = page
		s.touchLocked(pageIdx)
	}
	s.mu.Unlock()
	s.notify()
}

// Read precisely up to the next checkpoint. Reading past it and decoding
// the entire last chunk would reject a split rune in an unrelated page.
func (s *fileTextSource) readPage(f *os.File, start, end fileCheckpoint) (*filePage, error) {
	size := end.offset - start.offset
	if size < 0 || size > filePageTarget+fileLineLimit+2 || !s.stillSamePath() {
		return nil, errFileChanged
	}
	buf := make([]byte, int(size))
	for pos := 0; pos < len(buf); {
		if err := s.ctx.Err(); err != nil {
			return nil, err
		}
		part := buf[pos:min(len(buf), pos+fileReadChunk)]
		n, err := f.ReadAt(part, start.offset+int64(pos))
		if err == io.EOF || n != len(part) {
			return nil, errFileChanged
		}
		if err != nil {
			return nil, err
		}
		pos += n
	}
	if !s.stillSamePath() || !utf8.Valid(buf) {
		return nil, errFileChanged
	}
	page := &filePage{bytes: size, lines: make([]string, 0, end.row-start.row)}
	rest := string(buf)
	for row := start.row; row < end.row; row++ {
		i := strings.IndexAny(rest, "\r\n")
		if i < 0 {
			if row != end.row-1 || end.offset != s.size {
				return nil, errFileChanged
			}
			page.lines = append(page.lines, rest)
			rest = ""
			break
		}
		page.lines = append(page.lines, rest[:i])
		if rest[i] == '\r' && i+1 < len(rest) && rest[i+1] == '\n' {
			i++
		}
		rest = rest[i+1:]
	}
	if len(rest) != 0 {
		return nil, errFileChanged
	}
	return page, nil
}

func (s *fileTextSource) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.cancel()
		f := s.file
		s.file = nil
		s.checkpoints = nil
		s.cache = nil
		s.cacheOrder = nil
		s.pending = nil
		s.onChange = nil
		s.mu.Unlock()
		if f != nil {
			_ = f.Close()
		}
		s.wg.Wait()
	})
}
