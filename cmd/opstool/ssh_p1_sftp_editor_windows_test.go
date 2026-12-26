package main

import (
	"bytes"
	"context"
	"golang.org/x/text/encoding/simplifiedchinese"
	"opstool/internal/adapters/ssh"
	"opstool/internal/editor"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSFTPVisibleEntriesFilterAndSortFields(t *testing.T) {
	s := &sshSession{sftpPath: "/tmp", sftpEntries: []sftpEntry{{name: "a.log", size: 20}, {name: "B.LOG", size: 10, modTime: time.Now()}, {name: "log", isDir: true}, {name: "other"}}, sftpFilter: "LoG"}
	for i, want := range []string{"a.log", "B.LOG", "a.log", "B.LOG", "B.LOG", "a.log"} {
		s.sftpSortField = i / 2
		s.sftpSortDesc = i%2 == 1
		rows := sftpVisibleEntries(s)
		if len(rows) != 4 || !rows[0].isParent || !rows[1].isDir || rows[2].name != want {
			t.Fatalf("%d %v", i, rows)
		}
	}
}
func TestSFTPMultiSelectCtrlAndShiftRange(t *testing.T) {
	s := &sshSession{sftpPath: "/tmp", sftpEntries: []sftpEntry{{name: "a"}, {name: "b"}, {name: "c"}}}
	s.selectSFTP("a", false, false)
	s.selectSFTP("c", true, false)
	if len(s.sftpSelectedSet) != 2 {
		t.Fatal(s.sftpSelectedSet)
	}
	s.selectSFTP("c", true, false)
	if len(s.sftpSelectedSet) != 1 || !s.sftpSelectedSet["a"] {
		t.Fatal(s.sftpSelectedSet)
	}
	s.selectSFTP("c", false, false)
	s.selectSFTP("a", false, true)
	if len(s.sftpSelectedSet) != 3 {
		t.Fatal(s.sftpSelectedSet)
	}
	s.selectSFTP("..", true, false)
	if len(s.sftpSelectedSet) != 0 {
		t.Fatal("parent selected")
	}
}
func TestSFTPRecursiveUploadAndDownloadSafePaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "file"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	skipped := 0
	if os.Symlink(root, filepath.Join(root, "a", "loop")) == nil {
		skipped++
	}
	n, k, e := ssh.PlanLocalTree(context.Background(), root, "/tmp")
	if e != nil || n != 4 || k != skipped {
		t.Fatalf("tree %d %d %v", n, k, e)
	}
	for _, name := range []string{"../evil", "..", "/abs", "a\\b", "A:stream", "NUL", "x."} {
		if ssh.SafeTreeName(name) {
			t.Fatal(name)
		}
	}
}
func TestRemoteEditorEncodingRoundTripUTF8BOMAndGB18030(t *testing.T) {
	text := "配置=中文\r\n"
	gbk, _ := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(text))
	for _, raw := range [][]byte{[]byte(text), []byte("\ufeff" + text), gbk} {
		v, enc, bom := decodeRemoteText(raw)
		out, err := encodeRemoteText(v, enc, bom)
		if err != nil || v != text || !bytes.Equal(out, raw) {
			t.Fatalf("%s %q %v", enc, v, err)
		}
	}
	if _, enc, _ := decodeRemoteText([]byte{0x81}); enc != "" {
		t.Fatal("invalid sequence accepted")
	}
}
func TestEditorLexerNameMappingForCommonConfigFiles(t *testing.T) {
	for ext, want := range map[string]string{".sh": "bash", ".JSON": "json", ".xml": "xml", ".yaml": "yaml", ".conf": "props", ".sql": "sql", ".log": "null", ".env": "props"} {
		if got := editor.LexerNameForFilename("a" + ext); got != want {
			t.Errorf("%s %s", ext, got)
		}
	}
}
