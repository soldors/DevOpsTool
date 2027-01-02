// Package logdata implements the bounded, read-only log data engine used by
// the standalone log analyzer. It knows nothing about WinUI or user settings.
package logdata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	// DefaultPageSize is the default number of records shown per table page.
	DefaultPageSize = 100
	// DefaultPreviewLimit bounds the display/search-detail preview of one line.
	DefaultPreviewLimit = 64 << 10
	// DefaultCacheLimit bounds retained page preview bytes.
	DefaultCacheLimit int64 = 8 << 20
	// DefaultIndexStride records one sparse checkpoint per this many lines.
	DefaultIndexStride int64 = 256
	// ScanChunkBytes is the bounded read buffer used for every file scan.
	ScanChunkBytes = 64 << 10
)

var (
	ErrClosed          = errors.New("logdata: source is closed")
	ErrIndexNotReady   = errors.New("logdata: sparse index not ready for this page")
	ErrFileChanged     = errors.New("logdata: source file changed while reading")
	ErrInvalidPage     = errors.New("logdata: page must be at least one")
	ErrSameSource      = errors.New("logdata: export target is the source file or an alias")
	ErrTargetExists    = errors.New("logdata: export target already exists")
	ErrExportCanceled  = errors.New("logdata: export canceled")
	ErrPreviewTooLarge = errors.New("logdata: invalid preview limit")
)

// Backend is the minimal read-only random-access dependency of Source.
// Implementations may be real files, in-memory fixtures, or >2 GiB virtual
// readers used to verify 64-bit offsets on 386.
type Backend interface {
	ReadAt(p []byte, off int64) (int, error)
	Size() int64
}

// ModTimeProvider is optional. FileBackend implements it so same-size edits
// are also reported as file changes.
type ModTimeProvider interface {
	ModTime() time.Time
}

// LiveStatProvider is optional. FileBackend implements it so size and mtime
// changes are detected even when the filesystem timestamp granularity is
// coarse or the path was replaced by a rename.
type LiveStatProvider interface {
	LiveStat() (size int64, mod time.Time, err error)
}

// FileBackend reads a real file read-only.
type FileBackend struct {
	opened os.FileInfo
	f      *os.File
	size   int64
	mod    time.Time
	path   string
}

// OpenFileBackend opens path read-only and records its initial size and mtime.
func OpenFileBackend(path string) (*FileBackend, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("logdata: not a regular file")
	}
	return &FileBackend{f: f, opened: info, size: info.Size(), mod: info.ModTime(), path: path}, nil
}

func (b *FileBackend) ReadAt(p []byte, off int64) (int, error) { return b.f.ReadAt(p, off) }
func (b *FileBackend) Size() int64                             { return b.size }
func (b *FileBackend) ModTime() time.Time                      { return b.mod }
func (b *FileBackend) Path() string                            { return b.path }
func (b *FileBackend) LiveStat() (int64, time.Time, error) {
	info, err := os.Stat(b.path)
	if err != nil {
		return 0, time.Time{}, err
	}
	return info.Size(), info.ModTime(), nil
}
func (b *FileBackend) Close() error {
	if b == nil || b.f == nil {
		return nil
	}
	return b.f.Close()
}

// Options tunes resource bounds. Zero values select the documented defaults.
type Options struct {
	PageSize     int
	PreviewLimit int
	CacheLimit   int64
	IndexStride  int64
}

func (o Options) normalized() Options {
	if o.PageSize <= 0 {
		o.PageSize = DefaultPageSize
	}
	if o.PreviewLimit <= 0 {
		o.PreviewLimit = DefaultPreviewLimit
	}
	if o.CacheLimit <= 0 {
		o.CacheLimit = DefaultCacheLimit
	}
	if o.IndexStride <= 0 {
		o.IndexStride = DefaultIndexStride
	}
	return o
}

type checkpoint struct {
	Line   int64
	Offset int64
}

type indexState struct {
	points []checkpoint
	lines  int64
	done   bool
}

// Line is one bounded display record. Text is a sanitized UTF-8 preview capped
// at the Source preview limit; Truncated reports that more text exists. Full
// text is always available to matching, CSV export and raw export.
type Line struct {
	Number     int64
	Offset     int64
	ContentLen int64
	TermLen    int
	Text       string
	Level      Level
	Truncated  bool
	ValidUTF8  bool
}

// Page is an immutable page snapshot returned by PageContext.
type Page struct {
	Page      int
	StartLine int64
	Lines     []Line
	More      bool
}

// CacheStats reports bounded preview-cache behaviour.
type CacheStats struct {
	Bytes     int64
	Peak      int64
	Hits      int64
	Misses    int64
	Evictions int64
	Entries   int
}

// IndexStats reports sparse-index progress.
type IndexStats struct {
	Lines  int64
	Points int
	Done   bool
}

// Source owns a read-only backend plus its sparse index and bounded page cache.
// Methods are safe for concurrent use by one UI thread and background workers.
// Close must happen after workers are canceled.
type Source struct {
	mu           sync.Mutex
	b            Backend
	closer       io.Closer
	path         string
	size         int64
	mod          time.Time
	hasMod       bool
	pageSize     int
	previewLimit int
	cacheLimit   int64
	indexStride  int64
	index        indexState
	cache        map[int]*Page
	order        []int
	cacheBytes   int64
	cachePeak    int64
	hits         int64
	misses       int64
	evictions    int64
	closed       bool
	bytesRead    atomic.Int64
}

// Open opens path read-only with bounded defaults.
func Open(path string, opts Options) (*Source, error) {
	b, err := OpenFileBackend(path)
	if err != nil {
		return nil, err
	}
	s := newSource(b, opts)
	s.closer = b
	s.path = b.Path()
	return s, nil
}

// NewSource wraps an existing backend. If b also implements io.Closer, Close
// closes it. The backend is never written to by this package.
func NewSource(b Backend, opts Options) *Source {
	return newSource(b, opts)
}

func newSource(b Backend, opts Options) *Source {
	o := opts.normalized()
	s := &Source{
		b:            b,
		size:         b.Size(),
		pageSize:     o.PageSize,
		previewLimit: o.PreviewLimit,
		cacheLimit:   o.CacheLimit,
		indexStride:  o.IndexStride,
		cache:        make(map[int]*Page),
		index:        indexState{points: []checkpoint{{Line: 1, Offset: 0}}},
	}
	if closer, ok := b.(io.Closer); ok {
		s.closer = closer
	}
	if p, ok := b.(interface{ Path() string }); ok {
		s.path = p.Path()
	}
	if m, ok := b.(ModTimeProvider); ok {
		s.mod = m.ModTime()
		s.hasMod = true
	}
	return s
}

// Path returns the real source path recorded by FileBackend, or "" for a
// synthetic backend.
func (s *Source) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Source) Size() int64 {
	if s == nil {
		return 0
	}
	return s.size
}

func (s *Source) PageSize() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pageSize
}

func (s *Source) PreviewLimit() int {
	if s == nil {
		return 0
	}
	return s.previewLimit
}

// SetPageSize changes the page grid and drops cached pages. It does not touch
// the sparse line index.
func (s *Source) SetPageSize(n int) error {
	if s == nil {
		return ErrClosed
	}
	if n <= 0 {
		return fmt.Errorf("logdata: page size must be positive")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if n == s.pageSize {
		return nil
	}
	s.pageSize = n
	s.clearCacheLocked()
	return nil
}

// SetCacheLimit changes the retained preview-byte budget. Lowering the limit
// evicts oldest pages immediately.
func (s *Source) SetCacheLimit(n int64) {
	if s == nil || n <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cacheLimit = n
	s.evictLocked()
}

// ClearCache drops retained page previews without touching the index or
// cumulative statistics. It is useful when measuring cold page loads.
func (s *Source) ClearCache() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.clearCacheLocked()
	s.mu.Unlock()
}

// BytesRead reports bytes returned by backend reads (including overlap from
// checkpoint skips). It is cumulative until ResetReadStats.
func (s *Source) BytesRead() int64 {
	if s == nil {
		return 0
	}
	return s.bytesRead.Load()
}

func (s *Source) ResetReadStats() {
	if s != nil {
		s.bytesRead.Store(0)
	}
}

// Close releases the backend and all cached previews. It is idempotent.
func (s *Source) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	closer := s.closer
	s.closer = nil
	s.clearCacheLocked()
	s.index = indexState{}
	s.mu.Unlock()
	if closer != nil {
		return closer.Close()
	}
	return nil
}

func (s *Source) clearCacheLocked() {
	s.cache = make(map[int]*Page)
	s.order = s.order[:0]
	s.cacheBytes = 0
}

func (s *Source) CacheStats() CacheStats {
	if s == nil {
		return CacheStats{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := 0
	if s.cache != nil {
		entries = len(s.cache)
	}
	return CacheStats{
		Bytes:     s.cacheBytes,
		Peak:      s.cachePeak,
		Hits:      s.hits,
		Misses:    s.misses,
		Evictions: s.evictions,
		Entries:   entries,
	}
}

func (s *Source) IndexStats() IndexStats {
	if s == nil {
		return IndexStats{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return IndexStats{Lines: s.index.lines, Points: len(s.index.points), Done: s.index.done}
}

// Check file identity at operation boundaries, including cache hits. During
// scanning only check size and modification time, to avoid opening the
// path for file ID lookups on every 64 KiB block.
func (s *Source) ensureReady() error {
	if err := s.checkSource(); err != nil {
		return err
	}
	if b, ok := s.b.(*FileBackend); ok {
		current, err := os.Stat(b.path)
		if err != nil || !os.SameFile(b.opened, current) {
			return ErrFileChanged
		}
	}
	return nil
}

func (s *Source) checkSource() error {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return ErrClosed
	}
	if s.b == nil {
		return ErrClosed
	}
	if live, ok := s.b.(LiveStatProvider); ok {
		size, mod, err := live.LiveStat()
		if err != nil {
			return ErrFileChanged
		}
		if size != s.size {
			return ErrFileChanged
		}
		if s.hasMod && !mod.Equal(s.mod) {
			return ErrFileChanged
		}
		return nil
	}
	if s.b.Size() != s.size {
		return ErrFileChanged
	}
	if s.hasMod {
		if m, ok := s.b.(ModTimeProvider); ok && !m.ModTime().Equal(s.mod) {
			return ErrFileChanged
		}
	}
	return nil
}

func (s *Source) readAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n, err := s.b.ReadAt(p, off)
	if n < 0 || n > len(p) {
		return 0, io.ErrUnexpectedEOF
	}
	return n, err
}

// scanRecord borrows a prefix until the callback returns. Size excludes
// the terminator and can exceed the address space on 386.
type scanRecord struct {
	WalkLine
	size int64
}

// Locate newlines without retaining a whole file when one is missing.
// A CR on the previous block is remembered even beyond the preview.
func (s *Source) readLines(ctx context.Context, startOffset int64, fn func(scanRecord) error) error {
	buf := make([]byte, ScanChunkBytes)
	limit := max(ScanChunkBytes, s.previewLimit)
	if limit <= int(^uint(0)>>1)-utf8.UTFMax {
		limit += utf8.UTFMax
	}
	pending := make([]byte, 0, 512)
	start := startOffset
	end := startOffset
	var last byte
	emit := func(term int) error {
		size := end - start - int64(term)
		rec := scanRecord{WalkLine: WalkLine{Offset: start, Content: pending[:min(int64(len(pending)), size)], TermLen: term}, size: size}
		if err := fn(rec); err != nil {
			return err
		}
		start = end
		pending = pending[:0]
		return nil
	}
	for end < s.size {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.checkSource(); err != nil {
			return err
		}
		n, err := s.readAt(buf, end)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if n == 0 || int64(n) > s.size-end {
			return ErrFileChanged
		}
		s.bytesRead.Add(int64(n))
		chunk := buf[:n]
		for len(chunk) > 0 {
			i := bytes.IndexByte(chunk, '\n')
			if i < 0 {
				i = len(chunk)
			}
			if i > 0 {
				pending = append(pending, chunk[:min(i, limit-len(pending))]...)
				last = chunk[i-1]
				end += int64(i)
			}
			if i == len(chunk) {
				break
			}
			term := 1
			if end > start && last == '\r' {
				term = 2
			}
			end++
			if err := emit(term); err != nil {
				return err
			}
			chunk = chunk[i+1:]
		}
		if errors.Is(err, io.EOF) && end < s.size {
			return io.ErrUnexpectedEOF
		}
	}
	if end > start {
		if err := emit(0); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.ensureReady()
}

func (s *Source) checkpointFor(line int64) (checkpoint, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	points := s.index.points
	if line <= 1 {
		return checkpoint{Line: 1, Offset: 0}, true
	}
	lo, hi := 0, len(points)
	for lo < hi {
		mid := (lo + hi) / 2
		if points[mid].Line <= line {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return checkpoint{}, false
	}
	cp := points[lo-1]
	if cp.Line > line {
		return checkpoint{}, false
	}
	return cp, true
}

// BuildIndex scans the whole source once, recording one sparse checkpoint per
// IndexStride lines and no line text. Progress is called at checkpoints and at
// completion. Cancellation leaves the index incomplete.
func (s *Source) BuildIndex(ctx context.Context, progress func(lines int64)) error {
	if s == nil {
		return ErrClosed
	}
	if err := s.ensureReady(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	s.index = indexState{points: []checkpoint{{Line: 1, Offset: 0}}}
	s.mu.Unlock()
	if progress != nil {
		progress(0)
	}
	stride := s.indexStride
	points := []checkpoint{{Line: 1, Offset: 0}}
	var lines int64
	err := s.readLines(ctx, 0, func(record scanRecord) error {
		lines++
		if (lines-1)%stride == 0 {
			if len(points) == 0 || points[len(points)-1].Line != lines {
				points = append(points, checkpoint{Line: lines, Offset: record.Offset})
			}
			if progress != nil {
				progress(lines)
			}
		}
		return nil
	})
	if err != nil {
		s.mu.Lock()
		s.index = indexState{lines: lines}
		s.mu.Unlock()
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	s.index = indexState{points: points, lines: lines, done: true}
	s.mu.Unlock()
	if progress != nil {
		progress(lines)
	}
	return nil
}

func lineText(content []byte) []byte {
	if len(content) >= 3 && content[0] == 0xEF && content[1] == 0xBB && content[2] == 0xBF {
		return content[3:]
	}
	return content
}

func previewText(content []byte, limit int) (string, bool, bool) {
	visible := lineText(content)
	valid := utf8.Valid(visible)
	truncated := len(visible) > limit
	cut := visible
	if truncated {
		cut = visible[:limit]
		if !utf8.Valid(cut) {
			for k := 1; k <= 3 && limit-k > 0; k++ {
				trial := visible[:limit-k]
				if utf8.Valid(trial) {
					cut = trial
					break
				}
			}
		}
	}
	return strings.ToValidUTF8(string(cut), "\uFFFD"), truncated, valid
}

func makeLine(number, offset int64, content []byte, termLen int, previewLimit int) Line {
	text, truncated, valid := previewText(content, previewLimit)
	return Line{
		Number:     number,
		Offset:     offset,
		ContentLen: int64(len(content)),
		TermLen:    termLen,
		Text:       text,
		Level:      ParseLevel(content),
		Truncated:  truncated,
		ValidUTF8:  valid,
	}
}

func pageBytes(p *Page) int64 {
	if p == nil {
		return 0
	}
	var n int64 = 128
	for i := range p.Lines {
		n += int64(len(p.Lines[i].Text)) + 96
	}
	return n
}

func (s *Source) cacheGetLocked(page int) *Page {
	if p, ok := s.cache[page]; ok {
		s.hits++
		for i, k := range s.order {
			if k == page {
				copy(s.order[i:], s.order[i+1:])
				s.order[len(s.order)-1] = page
				break
			}
		}
		return p
	}
	s.misses++
	return nil
}

func (s *Source) evictLocked() {
	for s.cacheBytes > s.cacheLimit && len(s.order) > 0 {
		evict := s.order[0]
		s.order = s.order[1:]
		if p, ok := s.cache[evict]; ok {
			s.cacheBytes -= pageBytes(p)
			delete(s.cache, evict)
			s.evictions++
		}
	}
	if s.cacheBytes < 0 {
		s.cacheBytes = 0
	}
}

func (s *Source) cachePutLocked(page int, p *Page) {
	sz := pageBytes(p)
	if sz > s.cacheLimit {
		return
	}
	if old, ok := s.cache[page]; ok {
		s.cacheBytes -= pageBytes(old)
		for i, k := range s.order {
			if k == page {
				s.order = append(s.order[:i], s.order[i+1:]...)
				break
			}
		}
	}
	s.cache[page] = p
	s.order = append(s.order, page)
	s.cacheBytes += sz
	s.evictLocked()
	if s.cacheBytes > s.cachePeak {
		s.cachePeak = s.cacheBytes
	}
}

// PageContext loads a bounded page. Page one starts at offset zero and works
// before the sparse index is ready; later pages require the covering
// checkpoint. Returned pages are immutable and may be retained by callers.
func (s *Source) PageContext(ctx context.Context, page int) (*Page, error) {
	if s == nil {
		return nil, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if page < 1 {
		return nil, ErrInvalidPage
	}
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrClosed
	}
	pageSize := s.pageSize
	if p := s.cacheGetLocked(page); p != nil {
		s.mu.Unlock()
		return p, nil
	}
	s.mu.Unlock()
	if int64(page-1) > (1<<63-2)/int64(pageSize) {
		return nil, ErrInvalidPage
	}
	startLine := int64(page-1)*int64(pageSize) + 1
	var cp checkpoint
	if startLine == 1 {
		cp = checkpoint{Line: 1, Offset: 0}
	} else {
		var ok bool
		cp, ok = s.checkpointFor(startLine)
		if !ok {
			return nil, ErrIndexNotReady
		}
	}
	skip := startLine - cp.Line
	lines := make([]Line, 0, pageSize)
	var lastEnd int64
	stopped := errors.New("logdata: page complete")
	err := s.readLines(ctx, cp.Offset, func(record scanRecord) error {
		if skip > 0 {
			skip--
			return nil
		}
		n := startLine + int64(len(lines))
		record.Number = n
		l, err := s.preview(ctx, record)
		if err != nil {
			return err
		}
		lines = append(lines, l)
		lastEnd = record.Offset + record.size + int64(record.TermLen)
		if len(lines) == pageSize {
			return stopped
		}
		return nil
	})
	if err != nil && !errors.Is(err, stopped) {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	more := len(lines) == pageSize && lastEnd < s.size
	p := &Page{Page: page, StartLine: startLine, Lines: lines, More: more}
	s.mu.Lock()
	// A concurrent settings change may have invalidated this grid.
	if !s.closed && s.pageSize == pageSize {
		s.cachePutLocked(page, p)
	}
	s.mu.Unlock()
	return p, nil
}

// Page loads page with context.Background.
func (s *Source) Page(page int) (*Page, error) {
	return s.PageContext(context.Background(), page)
}

// WalkLine is delivered transiently by Walk. Content excludes CRLF/LF; TermLen
// identifies the original terminator. Content is valid only during fn.
type WalkLine struct {
	Number  int64
	Offset  int64
	Content []byte
	TermLen int
}

// Walk streams lines starting at startLine (1-based) in source order. It uses
// the sparse index when available and otherwise skips from offset zero, so it
// remains correct before indexing completes. Full line content is supplied
// without preview truncation. This full-slice helper is for small records
// only. The viewer, index, search and exports all use bounded scans.
func (s *Source) Walk(ctx context.Context, startLine int64, fn func(WalkLine) error) error {
	return s.walkRecords(ctx, startLine, func(r scanRecord) error {
		if r.long() {
			if r.size > 16<<20 {
				return errors.New("logdata: record exceeds 16 MiB full-slice Walk limit")
			}
			r.Content = make([]byte, int(r.size))
			if _, err := io.ReadFull(s.recordReader(ctx, r), r.Content); err != nil {
				return err
			}
		}
		return fn(r.WalkLine)
	})
}

func (s *Source) walkRecords(ctx context.Context, startLine int64, fn func(scanRecord) error) error {
	if s == nil {
		return ErrClosed
	}
	if startLine < 1 {
		startLine = 1
	}
	if err := s.ensureReady(); err != nil {
		return err
	}
	startOffset := int64(0)
	skip := int64(0)
	lineNo := int64(1)
	if startLine > 1 {
		if cp, ok := s.checkpointFor(startLine); ok {
			startOffset = cp.Offset
			lineNo = cp.Line
			skip = startLine - cp.Line
		} else {
			skip = startLine - 1
		}
	}
	return s.readLines(ctx, startOffset, func(wl scanRecord) error {
		if skip > 0 {
			skip--
			lineNo++
			return nil
		}
		wl.Number = lineNo
		lineNo++
		return fn(wl)
	})
}

// IsCanceled reports whether err is context cancellation.
func IsCanceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
