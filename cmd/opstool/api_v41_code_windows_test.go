package main

// V41 API 阶段二：JSON 格式化/高亮、响应导出、状态徽章与快捷键。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV41JSONFormatAndHighlight(t *testing.T) {
	src := `{"a":1,"b":true,"c":null,"d":"x"}`
	pretty, ok := apiJSONPretty(src)
	if !ok || !strings.Contains(pretty, "\n") {
		t.Fatalf("pretty failed: %q ok=%v", pretty, ok)
	}
	minified, ok := apiJSONMinify(pretty)
	if !ok || strings.Contains(minified, "\n") {
		t.Fatalf("minify failed: %q", minified)
	}
	broken := `{"a":`
	if got, ok := apiJSONPretty(broken); ok || got != broken {
		t.Fatalf("invalid JSON mutated: %q ok=%v", got, ok)
	}
	spans := apiJSONSpans(`"key": "value", "n": 12, "b": true, "z": null`)
	kinds := map[apiJSONTokenKind]bool{}
	for _, s := range spans {
		kinds[s.kind] = true
	}
	for _, k := range []apiJSONTokenKind{apiJSONKey, apiJSONString, apiJSONNumber, apiJSONLiteral} {
		if !kinds[k] {
			t.Fatalf("missing token kind %v in %+v", k, spans)
		}
	}
	for _, theme := range []colorToken{lightTheme, darkTheme} {
		seen := map[uint32]bool{}
		for _, k := range []apiJSONTokenKind{apiJSONKey, apiJSONString, apiJSONNumber, apiJSONLiteral} {
			c := apiJSONColor(theme, k)
			if seen[c] {
				t.Fatalf("token colors not distinct in theme: %v", k)
			}
			seen[c] = true
		}
	}
}

func TestV41ResponseCopy(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.response = &apiResponse{status: "200 OK", code: 200, body: `{"copy":true}`}
	prev := clipboardWriter
	var got string
	clipboardWriter = func(_ uintptr, text string) bool { got = text; return true }
	t.Cleanup(func() { clipboardWriter = prev })
	if !d.copyAPIResponseBody() || got != `{"copy":true}` {
		t.Fatalf("copy=%q ok=%v", got, got != "")
	}
}

func TestV41ResponseExportAndBadge(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.response = &apiResponse{status: "200 OK", code: 200, body: `{"ok":true}`}
	dir := t.TempDir()
	path := filepath.Join(dir, "response.json")
	if err := d.exportAPIResponseBody(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"ok":true}` {
		t.Fatalf("export=%q err=%v", data, err)
	}
	for code, want := range map[int]string{200: "2xx", 301: "3xx", 404: "4xx", 503: "5xx", 0: "unknown"} {
		if got := apiStatusBadgeKind(code); got != want {
			t.Fatalf("badge %d=%s want %s", code, got, want)
		}
	}
}

func TestV41XMLHighlight(t *testing.T) {
	spans := apiXMLSpans(`<root id="1">value</root>`)
	hasKey, hasString := false, false
	for _, s := range spans {
		if s.kind == apiJSONKey {
			hasKey = true
		}
		if s.kind == apiJSONString && strings.Contains(s.text, "1") {
			hasString = true
		}
	}
	if !hasKey || !hasString {
		t.Fatalf("XML spans=%+v", spans)
	}
}

func TestV41APIShortcutMapping(t *testing.T) {
	if got := apiShortcutAction(vkReturn, true, false); got != "send" {
		t.Fatalf("Ctrl+Enter=%q", got)
	}
	if got := apiShortcutAction(0x53, true, false); got != "save" {
		t.Fatalf("Ctrl+S=%q", got)
	}
	if got := apiShortcutAction(vkEscape, false, false); got != "cancel" {
		t.Fatalf("Esc=%q", got)
	}
}
