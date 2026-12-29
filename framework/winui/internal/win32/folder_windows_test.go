package win32

import (
	"testing"
	"unsafe"
)

func TestFolderContract(t *testing.T) {
	want := 32
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 64
	}
	if got := unsafe.Sizeof(browseInfo{}); int(got) != want {
		t.Fatal(got)
	}
	if _, ok, err := ChooseFolder(0, "bad\x00title"); ok || err == nil {
		t.Error("embedded NUL accepted")
	}
}
