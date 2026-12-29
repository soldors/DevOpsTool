package win32

import (
	"errors"
	"slices"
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

func TestFolderFallback(t *testing.T) {
	if pickFolderOptions != 0x860 || fileSystemPath != 0x80058000 || folderCancelled != 0x800704C7 {
		t.Fatal("shell constants")
	}
	if ok, err := folderShowResult(0); !ok || err != nil {
		t.Fatal("Show success")
	}
	var title uint16
	for _, tc := range []struct {
		name                 string
		sta                  bool
		hr                   uintptr
		unavailable, wantErr bool
		flags                []uint32
		path                 string
	}{
		{"cancel", true, 0x800704C7, false, false, nil, ""},
		{"show failed", true, 0x80004005, false, true, nil, ""},
		{"success", true, 0, false, false, nil, "modern"},
		{"activation failed, shell cancel", true, 0, true, false, []uint32{0x51}, ""},
		{"activation failed, shell success", true, 0, true, false, []uint32{0x51}, "shell"},
		{"MTA classic", false, 0, false, false, []uint32{0x51, 1}, "classic"},
		{"MTA shell error", false, 0, false, true, []uint32{0x51}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []uint32
			tried := false
			dialog := func(owner uintptr, label *uint16) (string, bool, error) {
				tried = true
				if owner != 42 || label != &title {
					t.Fatal("bad owner/title")
				}
				if tc.unavailable {
					return "", false, errFolderCOMUnavailable
				}
				if ok, err := folderShowResult(tc.hr); !ok {
					return "", false, err
				}
				return "modern", true, nil
			}
			browse := func(owner uintptr, label *uint16, flags uint32) (string, bool, error) {
				if owner != 42 || label != &title {
					t.Fatal("bad owner/title")
				}
				calls = append(calls, flags)
				if tc.wantErr {
					return "", false, errors.New("shell path unavailable")
				}
				if flags == 1 {
					return "classic", true, nil
				}
				if tc.path == "shell" {
					return "shell", true, nil
				}
				return "", false, nil
			}
			path, ok, err := selectFolder(42, &title, tc.sta, dialog, browse)
			if tried != tc.sta || path != tc.path || ok != (tc.path != "") || (err != nil) != tc.wantErr || !slices.Equal(calls, tc.flags) {
				t.Fatalf("COM %v path %q ok %v err %v flags %v", tried, path, ok, err, calls)
			}
		})
	}
}
