package apicfg

// history_test.go · 历史脱敏与持久化（阶段二·1）。

import (
	"path/filepath"
	"testing"
)

func TestRedactURLForHistory(t *testing.T) {
	cases := map[string]string{
		"https://user:pass@example.com/path?a=1&b=2": "https://example.com/path?a=\u2026&b=\u2026",
		"https://example.com/x?token=secret":         "https://example.com/x?token=\u2026",
		"http://127.0.0.1:8080/health":               "http://127.0.0.1:8080/health",
		"https://example.com/p?":                     "https://example.com/p?", // 空查询
	}
	for in, want := range cases {
		if got := RedactURLForHistory(in); got != want {
			t.Fatalf("RedactURLForHistory(%q)=%q want %q", in, got, want)
		}
	}
	// 必须不含密码与查询值
	red := RedactURLForHistory("https://admin:hunter2@h/x?secret=abcd")
	if strContains(red, "hunter2") || strContains(red, "abcd") || strContains(red, "admin:") {
		t.Fatalf("redaction leaked sensitive parts: %q", red)
	}
}

func strContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestHistoryAppendAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := s.AppendHistory(HistoryEntry{Method: "GET", URL: "https://h/x?a=\u2026", Label: "请求"}); err != nil {
			t.Fatal(err)
		}
	}
	// 重新打开：历史恢复（倒序最新在前）
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	hist := s2.ListHistory()
	if len(hist) != 3 {
		t.Fatalf("history restored=%d want 3", len(hist))
	}
	if !hist[0].At.After(hist[2].At) && !hist[0].At.Equal(hist[2].At) {
		t.Fatal("history must be newest-first")
	}
	// 追加超过上限裁剪
	for i := 0; i < HistoryMax+10; i++ {
		_ = s2.AppendHistory(HistoryEntry{Method: "GET", URL: "https://h/y"})
	}
	s3, _ := Open(path)
	if n := len(s3.ListHistory()); n > HistoryMax {
		t.Fatalf("history exceeds max: %d", n)
	}
}

// 集合写入不得丢弃历史（snapshotEnv 保留 History）。
func TestHistorySurvivesCollectionWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s, _ := Open(path)
	_ = s.AppendHistory(HistoryEntry{Method: "GET", URL: "https://h/x"})
	if err := s.SaveCollection(Collection{ID: "c1", Name: "集合"}); err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(path)
	if len(s2.ListHistory()) != 1 {
		t.Fatal("collection write must not drop history")
	}
}
