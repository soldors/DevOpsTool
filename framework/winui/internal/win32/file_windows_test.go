package win32

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestFileDialogContract(t *testing.T) {
	var buffers fileBuffers
	want := uint32(88)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 152
	}
	for _, save := range []bool{false, true} {
		o, e := buffers.params(42, "打开", "目录", "样本.txt", "", nil, save)
		if o.filter != nil || o.index != 0 || o.defaultExt != nil {
			t.Fatal("unexpected filter defaults")
		}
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
		if _, err := buffers.params(1, "", "", s, "", nil, false); err == nil {
			t.Fatal("invalid path")
		}
	}
	filters := []FileFilter{{"脚本", "*.sql;*.txt"}, {"全部", "*.*"}}
	for i, ext := range []string{".sql", "sql"} {
		o, err := buffers.params(42, "保存", "目录", "查询", ext, filters[:i+1], true)
		if err != nil {
			t.Fatal(err)
		}
		data := "脚本\x00*.sql;*.txt\x00"
		if i == 1 {
			data += "全部\x00*.*\x00"
		}
		if o.index != 1 || !slices.Equal(buffers.filter, utf16.Encode([]rune(data+"\x00"))) ||
			!slices.Equal(buffers.defaultExt, []uint16{'s', 'q', 'l', 0}) ||
			o.filter != &buffers.filter[0] || o.defaultExt != &buffers.defaultExt[0] ||
			o.title != &buffers.title[0] || o.directory != &buffers.directory[0] || o.file != &buffers.file[0] {
			t.Fatal("bad native buffers", buffers.filter, buffers.defaultExt)
		}
	}
	for _, bad := range []FileFilter{{"", "*.sql"}, {"SQL", ""}, {"A\x00B", "*.*"}, {"SQL", "*.sql\x00"}} {
		if _, err := buffers.params(1, "", "", "", "", []FileFilter{bad}, false); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if _, err := buffers.params(1, "", "", "", ".s\x00ql", nil, true); err == nil {
		t.Fatal("embedded extension NUL")
	}
	if _, err := clipWords("a\x00b"); err == nil {
		t.Fatal("embedded NUL")
	}
	words, e := clipWords("本机🔎")
	if e != nil || len(words) != 5 || words[4] != 0 || string(utf16.Decode(words[:4])) != "本机🔎" {
		t.Fatal("unicode text")
	}
}
