package logdata

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"
)

// Level is a parsed log level. Physical lines without a recognized level token
// are LevelUnknown; multiline stack traces therefore stay visible as Unknown
// records and are never dropped by name-based levels.
type Level uint8

const (
	LevelUnknown Level = iota
	LevelDebug
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
)

func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	case LevelFatal:
		return "FATAL"
	default:
		return "UNKNOWN"
	}
}

// LevelFilter selects one parsed level or all levels.
type LevelFilter uint8

const (
	FilterAll LevelFilter = iota
	FilterDebug
	FilterInfo
	FilterWarn
	FilterError
	FilterFatal
	FilterUnknown
)

func (f LevelFilter) String() string {
	switch f {
	case FilterDebug:
		return "DEBUG"
	case FilterInfo:
		return "INFO"
	case FilterWarn:
		return "WARN"
	case FilterError:
		return "ERROR"
	case FilterFatal:
		return "FATAL"
	case FilterUnknown:
		return "未知"
	default:
		return "全部等级"
	}
}

func (f LevelFilter) Allows(l Level) bool {
	switch f {
	case FilterAll:
		return true
	case FilterDebug:
		return l == LevelDebug
	case FilterInfo:
		return l == LevelInfo
	case FilterWarn:
		return l == LevelWarn
	case FilterError:
		return l == LevelError
	case FilterFatal:
		return l == LevelFatal
	case FilterUnknown:
		return l == LevelUnknown
	default:
		return false
	}
}

// ParseLevel recognizes a standalone, case-insensitive level token among the
// first 512 bytes of a line: DEBUG, INFO, WARN, WARNING, ERROR or FATAL.
// Tokens must be delimited by non-letter/non-digit/non-underscore bytes (for
// example "[INFO]" or "2026-01-02 03:04:05 ERROR ..."). The first matching
// token wins; otherwise the line is Unknown. A leading UTF-8 BOM is ignored.
func ParseLevel(content []byte) Level {
	content = lineText(content)
	if len(content) > 512 {
		content = content[:512]
	}
	start := -1
	classify := func(tok []byte) Level {
		switch string(tok) {
		case "DEBUG":
			return LevelDebug
		case "INFO":
			return LevelInfo
		case "WARN", "WARNING":
			return LevelWarn
		case "ERROR":
			return LevelError
		case "FATAL":
			return LevelFatal
		}
		return LevelUnknown
	}
	upper := make([]byte, 0, 16)
	for i := 0; i <= len(content); i++ {
		var b byte
		if i < len(content) {
			b = content[i]
		}
		isTok := (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
		if isTok {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			tok := content[start:i]
			if len(tok) <= 16 {
				upper = upper[:0]
				for _, c := range tok {
					if c >= 'a' && c <= 'z' {
						c -= 'a' - 'A'
					}
					upper = append(upper, c)
				}
				if lv := classify(upper); lv != LevelUnknown {
					return lv
				}
			}
			start = -1
		}
	}
	return LevelUnknown
}

// Query is a pre-searchable condition. Empty Text matches every line; all
// non-empty conditions are combined with AND. Level zero means all levels.
type Query struct {
	Text      string
	MatchCase bool
	Level     LevelFilter
}

func (q Query) IsEmpty() bool { return q.Text == "" && (q.Level == FilterAll || q.Level == 0) }

// Matcher is an immutable compiled Query, safe for concurrent use.
type Matcher struct {
	q             Query
	needle        []byte
	asciiNeedle   bool
	foldedUnicode string
}

// NewMatcher compiles q without reading any file content.
func NewMatcher(q Query) Matcher {
	m := Matcher{q: q, needle: []byte(q.Text), asciiNeedle: true}
	for _, b := range m.needle {
		if b >= 0x80 {
			m.asciiNeedle = false
			break
		}
	}
	if q.Text != "" && !q.MatchCase {
		if m.asciiNeedle {
			lower := make([]byte, len(m.needle))
			for i, b := range m.needle {
				if b >= 'A' && b <= 'Z' {
					b += 'a' - 'A'
				}
				lower[i] = b
			}
			m.needle = lower
		} else {
			m.foldedUnicode = strings.ToLower(q.Text)
		}
	}
	return m
}

func containsFoldASCII(hay, lowerNeedle []byte) bool {
	n := len(lowerNeedle)
	if n == 0 {
		return true
	}
	max := len(hay) - n
	for i := 0; i <= max; i++ {
		j := 0
		for ; j < n; j++ {
			b := hay[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != lowerNeedle[j] {
				break
			}
		}
		if j == n {
			return true
		}
	}
	return false
}

// Match applies level and text conditions to one physical line. content may
// include a leading BOM on the first line; zero allocations are needed for
// ASCII case-insensitive matching.
func (m Matcher) Match(content []byte, level Level) bool {
	if !m.q.Level.Allows(level) {
		return false
	}
	if len(m.q.Text) == 0 {
		return true
	}
	content = lineText(content)
	if m.q.MatchCase {
		return bytes.Contains(content, m.needle)
	}
	if m.asciiNeedle {
		return containsFoldASCII(content, m.needle)
	}
	return strings.Contains(strings.ToLower(string(content)), m.foldedUnicode)
}

// FilterProgress is a snapshot of a full-file search/filter scan. Done=false
// means later lines have not been scanned yet; matches and scanned lines are
// valid lower bounds for the completed prefix.
type FilterProgress struct {
	ScannedLines int64
	Matches      int64
	Done         bool
}

// FilterIndex contains no per-hit list: it retains only the source line number
// that starts each page of pageSize matches, plus the total match count. Thus
// memory is O(matches/PageSize), independent of the number of UI rows.
type FilterIndex struct {
	Query        Query
	PageSize     int
	Matches      int64
	ScannedLines int64
	Pages        []int64
	Done         bool
}

// PageCount returns zero when there are no matches.
func (f *FilterIndex) PageCount() int {
	if f == nil || f.Matches == 0 {
		return 0
	}
	return len(f.Pages)
}

// PageStart returns the 1-based source line where a 1-based result page begins.
func (f *FilterIndex) PageStart(page int) (int64, bool) {
	if f == nil || page < 1 || page > len(f.Pages) {
		return 0, false
	}
	return f.Pages[page-1], true
}

// ScanFilter scans the entire source in order, applying q to every physical
// line. Progress hides output safely even if the callback is slow because the
// scan remains cancellable between bounded chunks/lines. A non-nil error means
// no partial result is returned.
func (s *Source) ScanFilter(ctx context.Context, q Query, pageSize int, progress func(FilterProgress)) (*FilterIndex, error) {
	if s == nil {
		return nil, ErrClosed
	}
	if pageSize <= 0 {
		pageSize = s.PageSize()
	}
	m := NewMatcher(q)
	fi := &FilterIndex{Query: q, PageSize: pageSize}
	if progress != nil {
		progress(FilterProgress{})
	}
	const progressEvery = 4096
	var last time.Time
	err := s.walkRecords(ctx, 1, func(wl scanRecord) error {
		if wl.Number&255 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		ok, err := s.matchRecord(ctx, m, wl)
		if err != nil {
			return err
		}
		if ok {
			fi.Matches++
			if (fi.Matches-1)%int64(pageSize) == 0 {
				fi.Pages = append(fi.Pages, wl.Number)
			}
		}
		fi.ScannedLines = wl.Number
		if progress != nil && (wl.Number%progressEvery == 0) {
			now := time.Now()
			if now.Sub(last) >= 50*time.Millisecond {
				last = now
				progress(FilterProgress{ScannedLines: fi.ScannedLines, Matches: fi.Matches})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	fi.Done = true
	if progress != nil {
		progress(FilterProgress{ScannedLines: fi.ScannedLines, Matches: fi.Matches, Done: true})
	}
	return fi, nil
}

// CollectMatchPage streams matches beginning at the given source line (the
// first line of a result page) and returns at most pageSize immutable display
// lines. Matching uses full line content, independent of the preview limit.
func (s *Source) CollectMatchPage(ctx context.Context, q Query, startLine int64, pageSize int) ([]Line, error) {
	if s == nil {
		return nil, ErrClosed
	}
	if pageSize <= 0 {
		pageSize = s.PageSize()
	}
	m := NewMatcher(q)
	out := make([]Line, 0, pageSize)
	stop := errors.New("logdata: match page complete")
	err := s.walkRecords(ctx, startLine, func(wl scanRecord) error {
		ok, err := s.matchRecord(ctx, m, wl)
		if err != nil {
			return err
		}
		if ok {
			line, err := s.preview(ctx, wl)
			if err != nil {
				return err
			}
			out = append(out, line)
			if len(out) == pageSize {
				return stop
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, stop) {
		return nil, err
	}
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	return out, nil
}
