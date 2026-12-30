package widget

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func allLinesOf(b *BoundedLogSource) []string {
	n := b.Len()
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i] = b.At(i).Text
	}
	return out
}

func TestP21BoundedSourceCRLFChunkSplitsAndUTF8(t *testing.T) {
	type tc struct {
		in   string
		want []string
	}
	cases := []tc{
		{"a\r\nb\rc\nd", []string{"a", "b", "c", "d"}},
		{"\r\n", []string{""}},
		{"\n\n", []string{"", ""}},
		{"\r\r\n", []string{"", ""}},
		{"a\r\n\r\n", []string{"a", ""}},
		{"单行无换行中文😀", []string{"单行无换行中文😀"}},
		{"x\r", []string{"x"}},
		{"\r\na\n\r\n", []string{"", "a", ""}},
	}
	for ci, c := range cases {
		// Unsplit baseline with Flush:
		b0 := NewBoundedLogSource(BoundedLogConfig{MaxLines: 100, MaxBytes: 10000})
		b0.AppendChunk([]byte(c.in))
		b0.Flush()
		got0 := allLinesOf(b0)
		if strings.Join(got0, "|") != strings.Join(c.want, "|") || len(got0) != len(c.want) {
			t.Fatalf("case %d unsplit got %q want %q", ci, got0, c.want)
		}
		// Every single split position:
		for k := 0; k <= len(c.in); k++ {
			b := NewBoundedLogSource(BoundedLogConfig{MaxLines: 100, MaxBytes: 10000})
			b.AppendChunk([]byte(c.in[:k]))
			b.AppendChunk([]byte(c.in[k:]))
			b.Flush()
			got := allLinesOf(b)
			if len(got) != len(c.want) {
				t.Fatalf("case %d split %d lines=%q want %q", ci, k, got, c.want)
			}
			for j := range got {
				if got[j] != c.want[j] {
					t.Fatalf("case %d split %d row %d = %q want %q", ci, k, j, got[j], c.want[j])
				}
			}
			// Flush again must not add phantom line:
			b.Flush()
			if b.Len() != len(c.want) {
				t.Fatalf("second Flush added phantom row: %d != %d", b.Len(), len(c.want))
			}
		}
		// Every 3-way split position:
		for i := 0; i <= len(c.in); i++ {
			for j := i; j <= len(c.in); j++ {
				b := NewBoundedLogSource(BoundedLogConfig{MaxLines: 100, MaxBytes: 10000})
				b.AppendChunk([]byte(c.in[:i]))
				b.AppendChunk([]byte(c.in[i:j]))
				b.AppendChunk([]byte(c.in[j:]))
				b.Flush()
				got := allLinesOf(b)
				if len(got) != len(c.want) {
					t.Fatalf("case %d 3-split (%d,%d) got %q want %q", ci, i, j, got, c.want)
				}
				for k := range got {
					if got[k] != c.want[k] {
						t.Fatalf("case %d 3-split (%d,%d) row %d got %q want %q", ci, i, j, k, got[k], c.want[k])
					}
				}
			}
		}
	}

	// Explicit AppendLine including empty lines and invalid UTF-8 sanitization.
	b := NewBoundedLogSource(BoundedLogConfig{MaxLines: 10, MaxBytes: 1000})
	b.AppendLine("甲")
	b.AppendLine("")
	b.AppendLine("bad" + string([]byte{0xff, 0xfe}) + "尾")
	if b.Len() != 3 || b.At(0).Text != "甲" || b.At(1).Text != "" {
		t.Fatalf("AppendLine rows wrong: %+v", allLinesOf(b))
	}
	if !utf8.ValidString(b.At(2).Text) || !strings.Contains(b.At(2).Text, "bad") || !strings.Contains(b.At(2).Text, "尾") {
		t.Fatalf("invalid UTF-8 not sanitized to valid string: %q", b.At(2).Text)
	}

	// Chunk split mid-multibyte UTF-8 rune must reconstruct intact rune when line completes:
	raw := "中文😀尾\n"
	for k := 0; k <= len(raw); k++ {
		sb := NewBoundedLogSource(BoundedLogConfig{MaxLines: 10, MaxBytes: 1000})
		sb.AppendChunk([]byte(raw[:k]))
		sb.AppendChunk([]byte(raw[k:]))
		if sb.Len() != 1 || sb.At(0).Text != "中文😀尾" {
			t.Fatalf("mid-rune split %d produced %q", k, allLinesOf(sb))
		}
	}
}

func TestP21BoundedSourceDualCapsTruncationAndMonotonicIDs(t *testing.T) {
	// Line count cap: max 5 lines, large byte cap -> retains newest 5 lines.
	b := NewBoundedLogSource(BoundedLogConfig{MaxLines: 5, MaxBytes: 100000, MaxLineBytes: 1024})
	prevID := uint64(0)
	for i := 1; i <= 30; i++ {
		b.AppendLine(fmt.Sprintf("L%02d", i))
		st := b.Stats()
		if st.Lines != min(5, i) || st.Bytes > st.MaxBytes || st.Lines > st.MaxLines || st.PendingBytes > st.MaxLineBytes {
			t.Fatalf("step %d stats invariant broken: %+v", i, st)
		}
		if i > 5 {
			lid := b.LineID(b.Len() - 1)
			if lid <= prevID {
				t.Fatalf("line IDs not strictly increasing: %d <= %d", lid, prevID)
			}
			prevID = lid
		}
	}
	if st := b.Stats(); b.At(0).Text != "L26" || b.At(4).Text != "L30" || st.BaseLineID != b.LineID(0) || st.EvictedLines != 25 {
		t.Fatalf("newest 5 lines wrong or evict count wrong: base=%q last=%q stats=%+v", b.At(0).Text, b.At(4).Text, st)
	}
	// O(1) IndexOfLineID exact for retained, false for evicted:
	firstID := b.LineID(0)
	if idx, ok := b.IndexOfLineID(firstID + 2); !ok || idx != 2 {
		t.Fatalf("IndexOfLineID idx=%d ok=%v want 2", idx, ok)
	}
	if _, ok := b.IndexOfLineID(firstID - 1); ok {
		t.Fatal("evicted LineID resolved to an index")
	}

	// Byte budget cap evicts before MaxLines when total bytes exceed MaxBytes:
	bb := NewBoundedLogSource(BoundedLogConfig{MaxLines: 100, MaxBytes: 100, MaxLineBytes: 60})
	for i := 0; i < 10; i++ {
		bb.AppendLine(strings.Repeat("x", 30)) // 30 bytes per line -> at most 3 retained within 100 bytes
		st := bb.Stats()
		if st.Bytes > 100 || st.Bytes+int64(st.PendingBytes) > 100 {
			t.Fatalf("byte budget exceeded: %+v", st)
		}
	}
	if bb.Len() != 3 || bb.Stats().EvictedLines != 7 {
		t.Fatalf("expected 3 lines retained by 100-byte cap and 7 evicted, got len=%d stats=%+v", bb.Len(), bb.Stats())
	}

	// Generation & monotonic line IDs across Reset:
	genBefore := bb.Generation()
	maxIDBefore := bb.LineID(bb.Len() - 1)
	bb.Reset()
	if bb.Generation() != genBefore+1 || bb.Len() != 0 {
		t.Fatalf("Reset generation/len wrong: %+v", bb.Stats())
	}
	bb.AppendLine("after-reset")
	newID := bb.LineID(0)
	if newID <= maxIDBefore {
		t.Fatalf("line ID reused after Reset: new=%d oldMax=%d", newID, maxIDBefore)
	}
	if _, ok := bb.IndexOfLineID(maxIDBefore); ok {
		t.Fatal("old epoch line ID resolved after Reset")
	}

	// Newline-free long input: bounded pending, exact dropped byte count for ASCII, UTF-8 boundary stop.
	bl := NewBoundedLogSource(BoundedLogConfig{MaxLines: 10, MaxBytes: 4000, MaxLineBytes: 100})
	const totalIn = 100003 // not divisible by 100 to test exact byte math
	fed := 0
	for fed < totalIn {
		n := min(777, totalIn-fed)
		chunk := strings.Repeat("a", n)
		bl.AppendChunk([]byte(chunk))
		fed += n
		st := bl.Stats()
		if st.PendingBytes > 100 || st.Bytes+int64(st.PendingBytes) > st.MaxBytes || st.Bytes > st.MaxBytes {
			t.Fatalf("newline-free input exceeded bounds: %+v", st)
		}
	}
	stBeforeFlush := bl.Stats()
	if stBeforeFlush.PendingBytes != 100 {
		t.Fatalf("pending line should fill cap 100, got %d", stBeforeFlush.PendingBytes)
	}
	// ASCII conservation: total input bytes = retained emitted bytes + pending bytes + dropped bytes (no other lines in buffer):
	if uint64(stBeforeFlush.Bytes)+uint64(stBeforeFlush.PendingBytes)+stBeforeFlush.DroppedBytes != uint64(totalIn) {
		t.Fatalf("byte conservation mismatch: stats=%+v want total=%d", stBeforeFlush, totalIn)
	}
	bl.Flush()
	if bl.Len() != 1 || len(bl.At(0).Text) != 100 || !bl.LineTruncated(0) || !utf8.ValidString(bl.At(0).Text) {
		t.Fatalf("flushed truncated line wrong: len=%d stats=%+v", bl.Len(), bl.Stats())
	}
	// Second Flush does not emit another row:
	bl.Flush()
	if bl.Len() != 1 {
		t.Fatalf("second Flush emitted extra row: %d", bl.Len())
	}

	// Multibyte newline-free cut never splits UTF-8 rune in stored line:
	bm := NewBoundedLogSource(BoundedLogConfig{MaxLines: 5, MaxBytes: 1000, MaxLineBytes: 35})
	// 20 Chinese runes = 60 bytes in a single chunk; MaxLineBytes=35 -> cuts before 12th rune boundary (12*3=36 > 35 -> 11 runes = 33 bytes or boundary <=35):
	bm.AppendChunk([]byte(strings.Repeat("汉", 20)))
	if bm.Stats().PendingBytes > 35 {
		t.Fatal("multibyte pending over cap")
	}
	bm.Flush()
	gotLine := bm.At(0).Text
	if !utf8.ValidString(gotLine) || len(gotLine) > 35 || len(gotLine)%3 != 0 {
		t.Fatalf("multibyte line cut off boundary: len=%d %q", len(gotLine), gotLine)
	}
	if bm.Stats().DroppedBytes == 0 {
		t.Fatal("DroppedBytes must report discarded excess bytes")
	}
}
