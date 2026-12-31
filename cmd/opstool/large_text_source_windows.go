package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/soldors/winui/widget"
	"opstool/internal/core/atomicfile"
)

// A part borrows an immutable string, never its parent session. Between
// message records the logical document has one LF. Within a record keep the
// exact original terminators, including the final blank line.
type textPart struct {
	text   string
	first  int
	starts []int
}

type largeTextSource struct {
	parts []textPart
	count int
}

var errViewerBinary = errors.New("内容不是可查看的 UTF-8 文本")

func indexLargeText(ctx context.Context, records []string) (*largeTextSource, error) {
	src := &largeTextSource{parts: make([]textPart, len(records))}
	for k, text := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := &src.parts[k]
		p.text, p.first = text, src.count
		// Store only starts after the first line. Check cancellation even for a
		// single enormous line. Keep a complete rune across scan boundaries.
		breaks := 0
		for i := 0; i < len(text); {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			end := i + min(len(text)-i, 64<<10)
			for end < len(text) && !utf8.RuneStart(text[end]) && end-i < (64<<10)+utf8.UTFMax {
				end++
			}
			if end < len(text) && text[end-1] == '\r' && text[end] == '\n' {
				end++
			}
			chunk := text[i:end]
			if !utf8.ValidString(chunk) || strings.IndexByte(chunk, 0) >= 0 {
				return nil, errViewerBinary
			}
			breaks += strings.Count(chunk, "\n")
			if strings.IndexByte(chunk, '\r') >= 0 {
				breaks += strings.Count(chunk, "\r") - strings.Count(chunk, "\r\n")
			}
			i = end
		}
		// Size the index once. Growing a million-entry slice by append alone
		// creates several times its retained size in temporary arrays.
		if breaks > 0 {
			p.starts = make([]int, 0, breaks)
			for i := 0; i < len(text); i++ {
				if i&65535 <= 1 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				switch text[i] {
				case '\r', '\n':
					if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
						i++
					}
					p.starts = append(p.starts, i+1)
				}
			}
		}
		src.count += len(p.starts) + 1
	}
	return src, nil
}

func (s *largeTextSource) Len() int { return s.count }
func (s *largeTextSource) At(row int) widget.LogEntry {
	if row < 0 || row >= s.count {
		return widget.LogEntry{}
	}
	i := sort.Search(len(s.parts), func(i int) bool { return s.parts[i].first > row }) - 1
	p := &s.parts[i]
	n := row - p.first
	begin, end := 0, len(p.text)
	if n > 0 {
		begin = p.starts[n-1]
	}
	if n < len(p.starts) {
		end = p.starts[n]
	}
	return widget.LogEntry{Text: strings.TrimRight(p.text[begin:end], "\r\n")}
}

// A negative start means the entire document. The selected range is
// inclusive and has the TextView contract (LF between selected lines).
type largeTextRange struct {
	src        *largeTextSource
	start, end int
}

func (r largeTextRange) write(ctx context.Context, dst io.Writer) error {
	if r.start >= 0 {
		_, err := widget.WriteSelectionTo(ctx, dst, r.src, r.start, r.end, widget.SelectionWriteOptions{})
		return err
	}
	for i, p := range r.src.parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i != 0 {
			if n, err := io.WriteString(dst, "\n"); err != nil {
				return err
			} else if n != 1 {
				return io.ErrShortWrite
			}
		}
		for s := p.text; len(s) > 0; {
			if err := ctx.Err(); err != nil {
				return err
			}
			chunk := s[:min(len(s), 32<<10)]
			n, err := io.WriteString(dst, chunk)
			if err != nil {
				return err
			}
			if n != len(chunk) {
				return io.ErrShortWrite
			}
			s = s[n:]
		}
	}
	return ctx.Err()
}

const largeTextCopyLimit = 4 << 20

func (r largeTextRange) copyText(ctx context.Context) (string, bool) {
	if r.start >= 0 {
		// Bound work even when there are many empty lines.
		if r.end-r.start > largeTextCopyLimit {
			return "", false
		}
		var b cappedText
		if r.write(ctx, &b) != nil {
			return "", false
		}
		return b.buf.String(), true
	}
	var size int
	for i, p := range r.src.parts {
		if ctx.Err() != nil {
			return "", false
		}
		if i > 0 {
			size++
		}
		if len(p.text) > largeTextCopyLimit-size {
			return "", false
		}
		size += len(p.text)
	}
	if len(r.src.parts) == 1 {
		return r.src.parts[0].text, true
	}
	var b strings.Builder
	b.Grow(size)
	if r.write(ctx, &b) != nil {
		return "", false
	}
	return b.String(), true
}

type cappedText struct{ buf strings.Builder }

func (b *cappedText) Write(p []byte) (int, error) {
	if len(p) > largeTextCopyLimit-b.buf.Len() {
		return 0, io.ErrShortWrite
	}
	return b.buf.Write(p)
}

// Never truncate an existing file on a failed, short or canceled write.
// The caller claims publication exactly once, racing only against cancellation.
func saveLargeText(path string, write func(io.Writer) error, claim func() bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".opstool-text-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	buf := bufio.NewWriterSize(f, 64<<10)
	err = write(buf)
	if err == nil {
		err = buf.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !claim() {
		return context.Canceled
	}
	return atomicfile.Replace(name, path)
}
