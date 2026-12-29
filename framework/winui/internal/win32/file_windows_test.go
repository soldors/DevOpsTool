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
		o, e := buffers.params(42, FileOptions{Title: "打开", Directory: "目录", Name: "样本.txt", Save: save}, false)
		if o.filter != nil || o.index != 0 || o.defaultExt != nil {
			t.Fatal("unexpected filter defaults")
		}
		if e != nil || o.size != want || o.owner != 42 || o.capacity != 32768 || o.flags&8 == 0 || (o.flags&2 != 0) != save || (o.flags&0x1000 == 0) != save {
			t.Fatalf("parameters %+v %v", o, e)
		}
		if path, ok, e := fileResult(buffers.file, false, 0, true, 0); e != nil || !ok || len(path) != 1 || path[0] != "样本.txt" {
			t.Fatal(path, ok, e)
		}
		if path, ok, e := fileResult(buffers.file, false, 0, false, 0); e != nil || ok || path != nil {
			t.Fatal("cancel", path, ok, e)
		}
		if _, ok, e := fileResult(buffers.file, false, 0, false, 1); ok || e == nil {
			t.Fatal("missing native error")
		}
	}
	for _, s := range []string{"a\x00b", strings.Repeat("x", 32768)} {
		if _, err := buffers.params(1, FileOptions{Name: s}, false); err == nil {
			t.Fatal("invalid path")
		}
	}
	filters := []FileFilter{{"脚本", "*.sql;*.txt"}, {"全部", "*.*"}}
	for i, ext := range []string{".sql", "sql"} {
		o, err := buffers.params(42, FileOptions{Title: "保存", Directory: "目录", Name: "查询", DefaultExt: ext, Filters: filters[:i+1], Save: true}, false)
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
		if _, err := buffers.params(1, FileOptions{Filters: []FileFilter{bad}}, false); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if _, err := buffers.params(1, FileOptions{DefaultExt: ".s\x00ql", Save: true}, false); err == nil {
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

func TestFileDialogMultiSelect(t *testing.T) {
	var b fileBuffers
	for _, ext := range []string{"*", ".*", ".", ""} {
		o, err := b.params(42, FileOptions{Save: true, NoOverwritePrompt: true, DefaultExt: ext}, false)
		if err != nil || o.defaultExt != nil || o.flags&(2|0x200|0x1000) != 0 {
			t.Fatalf("save %q: %+v %v", ext, o, err)
		}
	}
	if _, err := b.params(0, FileOptions{Save: true}, true); err == nil {
		t.Fatal("accepted multi-select save")
	}
	o, err := b.params(12, FileOptions{}, true)
	if err != nil || o.flags&(0x200|0x1000|2) != 0x200|0x1000 {
		t.Fatal(o, err)
	}
	for _, tc := range []struct {
		data   string
		offset uint16
		want   []string
	}{
		{"D:\\文档\\单个.txt\x00", 6, []string{"D:\\文档\\单个.txt"}},
		{"D:\\a\x00stale\x00", 3, []string{"D:\\a"}},
		{"D:\\a\x00\x00", 0, []string{"D:\\a"}},
		{"D:\\文档\x00甲📂.txt\x00b b.txt\x00\x00", 6, []string{"D:\\文档\\甲📂.txt", "D:\\文档\\b b.txt"}},
		{"\\\\srv\\share\x00a\x00b\x00\x00", 12, []string{"\\\\srv\\share\\a", "\\\\srv\\share\\b"}},
	} {
		got, ok, err := fileResult(utf16.Encode([]rune(tc.data)), true, tc.offset, true, 0)
		if !ok || err != nil || !slices.Equal(got, tc.want) {
			t.Fatalf("%q: %v %t %v", tc.data, got, ok, err)
		}
	}
	if got, ok, err := fileResult(nil, true, 0, false, 0); got != nil || ok || err != nil {
		t.Fatal(got, ok, err)
	}
	if _, ok, err := fileResult(nil, true, 0, false, 0x3003); ok || err == nil || !strings.Contains(err.Error(), "fewer files") {
		t.Fatal(ok, err)
	}
	for _, bad := range []string{"", "\x00", "dir\x00name", "dir\x00name\x00"} {
		if _, ok, err := fileResult(utf16.Encode([]rune(bad)), true, 0, true, 0); ok || err == nil {
			t.Fatalf("accepted truncated %q", bad)
		}
	}
}
