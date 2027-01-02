package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestP37Settings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "settings.json")

	got, err := Load(path)
	if err != nil {
		t.Fatalf("missing file: %v", err)
	}
	if got != Defaults() {
		t.Fatalf("missing defaults = %+v want %+v", got, Defaults())
	}
	if Defaults().Dark() || !(Settings{Theme: "dark"}).Dark() {
		t.Fatal("Dark helper wrong")
	}

	// Valid round trip through the private temp tree.
	want := Settings{Version: Version, Theme: "dark", PageSize: 200, MatchCase: true}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = Load(path)
	if err != nil || got != want {
		t.Fatalf("roundtrip = %+v err=%v want %+v", got, err, want)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"loganalyzer", "query", "path", "needle", "synthetic"} {
		if strings.Contains(strings.ToLower(string(raw)), forbidden) {
			t.Fatalf("settings unexpectedly contains %q: %s", forbidden, raw)
		}
	}
	for _, name := range dirNames(t, filepath.Dir(path)) {
		if strings.Contains(name, ".tmp-") {
			t.Fatalf("temp settings file left behind: %s", name)
		}
	}

	// Boundary values accepted.
	for _, s := range []Settings{
		{Version: Version, Theme: "light", PageSize: MinPageSize, MatchCase: false},
		{Version: Version, Theme: "dark", PageSize: MaxPageSize, MatchCase: true},
	} {
		if err := Save(path, s); err != nil {
			t.Fatalf("valid boundary %+v: %v", s, err)
		}
		if got, err := Load(path); err != nil || got != s {
			t.Fatalf("boundary roundtrip got=%+v err=%v", got, err)
		}
	}

	// Corrupt, unknown-field, trailing-data, version, theme and range cases
	// all fall back to defaults with an ErrInvalid error and leave the file
	// available for repair by a later successful Save.
	badFiles := map[string]string{
		"corrupt json":    `{"version":1,"theme":"dark"`,
		"unknown field":   `{"version":1,"theme":"dark","pageSize":100,"matchCase":false,"secret":"x"}`,
		"trailing data":   `{"version":1,"theme":"dark","pageSize":100,"matchCase":false}{}`,
		"bad version":     `{"version":99,"theme":"light","pageSize":100,"matchCase":false}`,
		"missing version": `{"theme":"light","pageSize":100,"matchCase":false}`,
		"bad theme":       `{"version":1,"theme":"blue","pageSize":100,"matchCase":false}`,
		"page too small":  `{"version":1,"theme":"light","pageSize":19,"matchCase":false}`,
		"page too big":    `{"version":1,"theme":"light","pageSize":501,"matchCase":false}`,
		"page zero":       `{"version":1,"theme":"light","pageSize":0,"matchCase":false}`,
		"negative page":   `{"version":1,"theme":"light","pageSize":-1,"matchCase":false}`,
		"wrong type":      `{"version":1,"theme":"light","pageSize":"100","matchCase":false}`,
		"not object":      `[1,2,3]`,
		"empty file":      ``,
	}
	for name, content := range badFiles {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("err=%v, want ErrInvalid", err)
			}
			if got != Defaults() {
				t.Fatalf("fallback=%+v want defaults", got)
			}
		})
	}

	// Save validation failures must not alter an existing valid file.
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	for _, bad := range []Settings{
		{Version: 0, Theme: "light", PageSize: 100},
		{Version: Version, Theme: "", PageSize: 100},
		{Version: Version, Theme: "light", PageSize: 19},
		{Version: Version, Theme: "light", PageSize: 501},
	} {
		if err := Save(path, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("save invalid %+v err=%v", bad, err)
		}
		after, _ := os.ReadFile(path)
		if string(after) != string(before) {
			t.Fatalf("invalid save altered existing file: %+v", bad)
		}
	}

	// Save I/O failure (parent path is a regular file) reports an error and
	// leaves no temporary file beside the blocker.
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(filepath.Join(blocker, "settings.json"), Defaults()); err == nil {
		t.Fatal("save below a regular file unexpectedly succeeded")
	}
	// Path is a directory: atomic rename over a directory must fail and clean
	// up its temp file without changing the directory.
	dirTarget := filepath.Join(dir, "settings-as-dir")
	if err := os.Mkdir(dirTarget, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Save(dirTarget, Defaults()); err == nil {
		t.Fatal("save over a directory unexpectedly succeeded")
	}
	if info, err := os.Stat(dirTarget); err != nil || !info.IsDir() {
		t.Fatalf("directory target damaged: %v", err)
	}
	for _, d := range []string{dir, filepath.Join(dir, "nested")} {
		for _, name := range dirNames(t, d) {
			if strings.Contains(name, ".tmp-") {
				t.Fatalf("temp left after failed save in %s: %s", d, name)
			}
		}
	}
	if _, err := Load(dirTarget); !errors.Is(err, ErrInvalid) {
		t.Fatalf("directory Load err=%v", err)
	}
	if _, err := Load(""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty path Load err=%v", err)
	}
	if err := Save("", Defaults()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty path Save err=%v", err)
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}
