package widget

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf8"
	"unsafe"
)

func TestP21LiteralSearchCaseFoldOriginalByteOffsets(t *testing.T) {
	type tc struct {
		text      string
		query     string
		matchCase bool
		wantSub   []string
	}
	cases := []tc{
		{"xȺ中文Ⱥy", "ⱥ", false, []string{"Ⱥ", "Ⱥ"}},
		{"aİbİc", "i", false, []string{"İ", "İ"}},
		{"aİbİc", "İ", false, []string{"İ", "İ"}},
		{"kKK", "k", false, []string{"k", "K", "K"}},
		{"Error ERROR error", "error", true, []string{"error"}},
		{"Error ERROR error", "error", false, []string{"Error", "ERROR", "error"}},
		{"错误码 error 错误 再试", "错误", true, []string{"错误", "错误"}},
		{"aaaa", "aa", true, []string{"aa", "aa"}},
		{"中文😀Emoji测试", "😀", true, []string{"😀"}},
	}
	for i, c := range cases {
		fq := foldQueryLower(c.query)
		spans, _, exhausted := lineSearchSpans(c.text, c.query, fq, c.matchCase, 0, 0, nil)
		if !exhausted {
			t.Fatalf("case %d expected exhausted=true with maxCount=0", i)
		}
		if len(spans) != len(c.wantSub) {
			t.Fatalf("case %d (%q in %q) got %d spans %v, want %d %v", i, c.query, c.text, len(spans), spans, len(c.wantSub), c.wantSub)
		}
		for j, sp := range spans {
			if sp[0] < 0 || sp[1] <= sp[0] || sp[1] > len(c.text) {
				t.Fatalf("invalid span %v", sp)
			}
			if !utf8.RuneStart(c.text[sp[0]]) || (sp[1] < len(c.text) && !utf8.RuneStart(c.text[sp[1]])) {
				t.Fatalf("span cuts inside UTF-8 rune: %v text=%q", sp, c.text)
			}
			if c.text[sp[0]:sp[1]] != c.wantSub[j] {
				t.Fatalf("case %d span %d text = %q, want %q (all spans %v)", i, j, c.text[sp[0]:sp[1]], c.wantSub[j], spans)
			}
		}
	}

	// Resumable maxCount batching never duplicates or drops matches:
	longLine := "中文needle_A needle_b needleC needle"
	full, _, _ := lineSearchSpans(longLine, "needle", foldQueryLower("needle"), true, 0, 0, nil)
	var collected [][2]int
	pos := 0
	for {
		part, next, done := lineSearchSpans(longLine, "needle", foldQueryLower("needle"), true, pos, 2, nil)
		collected = append(collected, part...)
		pos = next
		if done {
			break
		}
	}
	if len(collected) != len(full) {
		t.Fatalf("batched resume got %v want %v", collected, full)
	}
	for i := range full {
		if collected[i] != full[i] {
			t.Fatalf("batched mismatch at %d: %v vs %v", i, collected[i], full[i])
		}
	}

	// 1 MiB+ line search bounded allocations:
	line1M := strings.Repeat("ab", 524000) + "NEEDLE_mid" + strings.Repeat("cd", 262000) + "NEEDLE_end"
	if len(line1M) < 1<<20 {
		t.Fatal("line must be at least 1 MiB")
	}
	wantPos0 := 2 * 524000
	wantPos1 := wantPos0 + len("NEEDLE_mid") + 2*262000
	// Case-sensitive search finds exact original byte positions:
	spCS, _, _ := lineSearchSpans(line1M, "NEEDLE", foldQueryLower("NEEDLE"), true, 0, 0, nil)
	if len(spCS) != 2 || line1M[spCS[0][0]:spCS[0][1]] != "NEEDLE" {
		t.Fatalf("1MiB line case-sensitive search wrong: %v", spCS)
	}
	// Case-insensitive search on 1 MiB ASCII uses zero-alloc ASCII fast path -> 0 heap allocations:
	allocs := testing.AllocsPerRun(20, func() {
		sp, _, _ := lineSearchSpans(line1M, "needle", "needle", false, 0, 16, nil)
		if len(sp) != 2 || sp[0][0] != wantPos0 || sp[1][0] != wantPos1 {
			t.Fatalf("unexpected 1MiB ci spans: %v want pos0=%d pos1=%d", sp, wantPos0, wantPos1)
		}
	})
	if allocs > 4 {
		t.Fatalf("1MiB ASCII case-insensitive search allocs = %.2f, want constant <= 4 (independent of 1 MiB line size)", allocs)
	}
	t.Logf("1MiB ASCII case-insensitive search allocations per run = %.1f (bounded, independent of line size)", allocs)
	t.Logf("struct sizes (bytes): boundedLineSlot=%d LineMatch=%d BoundedLogStats=%d", unsafe.Sizeof(boundedLineSlot{}), unsafe.Sizeof(LineMatch{}), unsafe.Sizeof(BoundedLogStats{}))
}

type shortAcceptWriter struct {
	buf            bytes.Buffer
	maxPerCall     int
	zeroNil        bool
	failAfter      int // fail on call index >= failAfter (-1 never)
	err            error
	calls          int
	callsAfterFail int
	cancelCtx      context.CancelFunc
	cancelOnCall   int
}

func (w *shortAcceptWriter) Write(p []byte) (int, error) {
	w.calls++
	if w.failAfter >= 0 && w.calls-1 >= w.failAfter {
		if w.calls-1 > w.failAfter {
			w.callsAfterFail++ // strictly AFTER the first failing call
		}
		return 0, w.err
	}
	if w.cancelOnCall > 0 && w.calls == w.cancelOnCall && w.cancelCtx != nil {
		w.cancelCtx()
	}
	if w.zeroNil {
		return 0, nil
	}
	n := min(len(p), w.maxPerCall)
	w.buf.Write(p[:n])
	if n < len(p) {
		return n, nil // short write with nil error
	}
	return n, nil
}

func TestP21SelectionWriteShortWritesErrorsAndCancel(t *testing.T) {
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 500, MaxBytes: 10 << 20})
	var wantLines []string
	for i := 0; i < 40; i++ {
		s := strings.Repeat("日志😀line", i%5+1) + strings.Repeat("x", 5000) // includes multi-KB lines
		src.AppendLine(s)
		wantLines = append(wantLines, s)
	}

	// 1. Short writes accepting 7 bytes per call -> complete output via retry loop.
	w1 := &shortAcceptWriter{maxPerCall: 7, failAfter: -1}
	written, err := WriteSelectionTo(context.Background(), w1, src, 3, 10, SelectionWriteOptions{ChunkBytes: 512})
	wantText := strings.Join(wantLines[3:11], "\n")
	if err != nil || int(written) != len(wantText) || w1.buf.String() != wantText {
		t.Fatalf("short write loop failed: err=%v written=%d want=%d lenBuf=%d", err, written, len(wantText), w1.buf.Len())
	}

	// 2. Zero-progress (0, nil) writer -> io.ErrShortWrite immediately (no spin).
	w0 := &shortAcceptWriter{zeroNil: true, failAfter: -1}
	_, err = WriteSelectionTo(context.Background(), w0, src, 0, 5, SelectionWriteOptions{})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected io.ErrShortWrite on (0,nil) writer, got %v", err)
	}

	// 3. Error after K partial writes stops immediately, preserves accepted byte count.
	boom := errors.New("simulated disk full")
	wf := &shortAcceptWriter{maxPerCall: 100, failAfter: 5, err: boom}
	writtenF, errF := WriteSelectionTo(context.Background(), wf, src, 0, 20, SelectionWriteOptions{ChunkBytes: 1024})
	if !errors.Is(errF, boom) || wf.callsAfterFail != 0 || int(writtenF) != wf.buf.Len() {
		t.Fatalf("write error not handled cleanly: err=%v callsAfterFail=%d written=%d bufLen=%d", errF, wf.callsAfterFail, writtenF, wf.buf.Len())
	}

	// 4. Cancellation before call writes 0 bytes.
	ctxC, cancelC := context.WithCancel(context.Background())
	cancelC()
	wc := &shortAcceptWriter{maxPerCall: 1024, failAfter: -1}
	wcN, wcErr := WriteSelectionTo(ctxC, wc, src, 0, 20, SelectionWriteOptions{})
	if !errors.Is(wcErr, context.Canceled) || wcN != 0 || wc.buf.Len() != 0 {
		t.Fatalf("pre-canceled write wrong: n=%d err=%v", wcN, wcErr)
	}

	// 5. Mid-stream cancellation stops promptly.
	ctxM, cancelM := context.WithCancel(context.Background())
	wm := &shortAcceptWriter{maxPerCall: 1024, failAfter: -1, cancelCtx: cancelM, cancelOnCall: 3}
	wmN, wmErr := WriteSelectionTo(ctxM, wm, src, 0, 30, SelectionWriteOptions{ChunkBytes: 1024})
	if !errors.Is(wmErr, context.Canceled) || wmN >= int64(len(wantText)*4) {
		t.Fatalf("mid-stream cancel did not stop: n=%d err=%v calls=%d", wmN, wmErr, wm.calls)
	}

	// 6. Bounded short copy obeys byte cap at UTF-8 boundary and reports truncated flag.
	short, trunc := selectedTextBounded(src, 0, 30, 500)
	if !trunc || int64(len(short)) > 500 || !utf8.ValidString(short) {
		t.Fatalf("bounded copy invalid: len=%d trunc=%v valid=%v", len(short), trunc, utf8.ValidString(short))
	}
	exact, truncE := selectedTextBounded(src, 0, 1, int64(len(src.At(0).Text)+1+len(src.At(1).Text)))
	if truncE || exact != src.At(0).Text+"\n"+src.At(1).Text {
		t.Fatalf("exact bounded copy mismatch: trunc=%v len=%d", truncE, len(exact))
	}

	// Nil writer & empty source safe.
	if _, err := WriteSelectionTo(context.Background(), nil, src, 0, 1, SelectionWriteOptions{}); err == nil {
		t.Fatal("nil dst writer accepted")
	}
}
