package win32

import (
	"strings"
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestFileDialogContract(t *testing.T) {
	want := uint32(88)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 152
	}
	for _, save := range []bool{false, true} {
		o, e := fileParams(42, "打开", "目录", "样本.txt", save)
		if e != nil || o.size != want || o.owner != 42 || o.capacity != 32768 || o.flags&8 == 0 || (o.flags&2 != 0) != save || (o.flags&0x1000 == 0) != save {
			t.Fatalf("parameters %+v %v", o, e)
		}
		if path, ok, e := fileResult(o, true, 0); e != nil || !ok || path != "样本.txt" {
			t.Fatal(path, ok, e)
		}
		if path, ok, e := fileResult(o, false, 0); e != nil || ok || path != "" {
			t.Fatal("cancel", path, ok, e)
		}
		if _, ok, e := fileResult(o, false, 1); ok || e == nil {
			t.Fatal("missing native error")
		}
	}
	for _, s := range []string{"a\x00b", strings.Repeat("x", 32768)} {
		if _, err := fileParams(1, "", "", s, false); err == nil {
			t.Fatal("invalid path")
		}
	}
	if _, err := clipWords("a\x00b"); err == nil {
		t.Fatal("embedded NUL")
	}
	words, e := clipWords("本机🔎")
	if e != nil || len(words) != 5 || words[4] != 0 || string(utf16.Decode(words[:4])) != "本机🔎" {
		t.Fatal("unicode text")
	}
}
