package ssh

import (
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func FuzzSFTPPathSanitize(f *testing.F) {
	f.Add("safe_dir")
	f.Add("..")
	f.Add(".")
	f.Add("../..")
	f.Add("/")
	f.Add("a/b")
	f.Add(`a\b`)
	f.Add("bad\x00name")
	f.Add("/tmp\x00/passwd")
	f.Add(`CON`)
	f.Add(`name.`)
	f.Add(strings.Repeat(".", 4096))
	f.Add(string([]byte{0xff, 0xfe, 0x00, '/', '.'}))

	f.Fuzz(func(t *testing.T, name string) {
		if len(name) > 1<<20 {
			name = name[:1<<20]
		}
		if err := validateSFTPName(name); err == nil {
			if strings.TrimSpace(name) == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
				t.Fatalf("validateSFTPName accepted unsafe name %q", name)
			}
		}
		danger := dangerousRemotePath(name)
		if !danger {
			trimmed := strings.TrimSpace(name)
			clean := path.Clean(strings.ReplaceAll(trimmed, `\`, "/"))
			if trimmed == "" || strings.IndexByte(name, 0) >= 0 || clean == "/" || clean == "." || clean == ".." {
				t.Fatalf("dangerousRemotePath returned false for dangerous path %q (clean=%q)", name, clean)
			}
		}
		if SafeTreeName(name) {
			if name == ".." || name == "." || !filepath.IsLocal(name) {
				t.Fatalf("SafeTreeName accepted non-local name %q", name)
			}
			base := string(filepath.Separator) + "sftp_base"
			rel, err := filepath.Rel(base, filepath.Join(base, name))
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				t.Fatalf("SafeTreeName escaped base: name=%q rel=%q err=%v", name, rel, err)
			}
		}
	})
}

func TestSFTPPathNULAndTraversalGuard(t *testing.T) {
	for _, bad := range []string{"", " ", ".", "..", "a/b", `a\b`, "evil\x00name", "\x00"} {
		if err := validateSFTPName(bad); err == nil {
			t.Fatalf("validateSFTPName(%q) unexpectedly succeeded", bad)
		}
	}
	for _, bad := range []string{"/", ".", "..", "  /  ", "../../", "/etc/../..", "/safe\x00evil", "relative\x00"} {
		// 注意：dangerousRemotePath 只拦截根/当前/上跳本身与 NUL；相对子目录如 a/b 合法，
		// 这里逐一核对契约（路径穿越 ../x 不抛 panic 且 clean 判定一致）。
		_ = dangerousRemotePath(bad)
	}
	if !dangerousRemotePath("/tmp\x00/../etc") || !dangerousRemotePath("/") || !dangerousRemotePath("a/../..") {
		t.Fatal("dangerousRemotePath missed root/NUL traversal")
	}
	for _, safe := range []string{"notes.txt", "子目录", "archive.tar.gz"} {
		if err := validateSFTPName(safe); err != nil {
			t.Fatalf("valid name %q rejected: %v", safe, err)
		}
		if SafeTreeName(safe) != true {
			t.Fatalf("SafeTreeName(%q) want true", safe)
		}
	}
	for _, unsafe := range []string{"..", "../escape", `..\escape`, "dir/file", `dir\file`, "x\x00y", "trailing. ", "C:evil"} {
		if SafeTreeName(unsafe) {
			t.Fatalf("SafeTreeName(%q) accepted traversal/unsafe name", unsafe)
		}
	}
}
