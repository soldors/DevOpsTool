package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzXMLPathLookup(f *testing.F) {
	f.Add(`<Envelope><Body><Item id="1">alpha</Item><Item id="2">beta</Item></Body></Envelope>`, "Envelope.Body.Item[0]")
	f.Add(`<root status="ok"><Code><![CDATA[42]]></Code><x:y>ns</x:y></root>`, "//Code")
	f.Add(`<root status="ok"><Code>1</Code></root>`, "//root/@status")
	f.Add(`<root><Item>1</Item></root>`, `//Item[99999999999999999999]`)
	f.Add(`<a>`+strings.Repeat("<b>", 2000)+"\x00\xff"+strings.Repeat("</b>", 50), "//b")
	f.Add("<a>\x00</a>", "a")
	f.Add(`<a><b>1</b>`, `//b[0]`)
	f.Add(`<a><b>1</b></a>`, "//b[0].")

	f.Fuzz(func(t *testing.T, raw, expr string) {
		if len(raw) > 4<<20 {
			raw = raw[:4<<20]
		}
		got, ok := xmlPathLookup(raw, expr)
		if ok {
			if !utf8.ValidString(got) || got != strings.TrimSpace(got) {
				t.Fatalf("xmlPathLookup returned invalid/untrimmed text: %q", got)
			}
		}
	})
}

func TestXMLPathLookupDeepAndMalformedBounds(t *testing.T) {
	// 超深 XML（远超 128 层上限）必须快速返回 false 而非栈溢出。
	deep := strings.Repeat("<a>", 50000) + "x" + strings.Repeat("</a>", 50000)
	if _, ok := xmlPathLookup(deep, "//a"); ok {
		t.Fatal("50k-deep XML unexpectedly accepted")
	}
	// 超长与含 NUL 路径表达式直接拒绝。
	if _, ok := xmlPathLookup("<a><b>1</b></a>", strings.Repeat("b.", 600000)); ok {
		t.Fatal("oversized xpath expression accepted")
	}
	if _, ok := xmlPathLookup("<a><b>1</b></a>", "a\x00.b"); ok {
		t.Fatal("NUL xpath expression accepted")
	}
	// 正常路径仍可用。
	if got, ok := xmlPathLookup(`<Envelope><Body><Item id="2">hello</Item></Body></Envelope>`, "Envelope.Body.Item[0]"); !ok || got != "hello" {
		t.Fatalf("sanity xpath failed: %q %v", got, ok)
	}
}

func FuzzSFTPParentPathClean(f *testing.F) {
	f.Add("/srv/app/")
	f.Add("/")
	f.Add("..")
	f.Add("../../etc")
	f.Add(`..\..\windows\system32`)
	f.Add("a\x00b//../")
	f.Add(string([]byte{0xff, '/', '.'}))
	f.Add(strings.Repeat("a/", 8192))

	f.Fuzz(func(t *testing.T, p string) {
		if len(p) > 1<<20 {
			p = p[:1<<20]
		}
		got := sftpParentPath(p)
		if strings.HasPrefix(strings.TrimRight(p, "/"), "/") {
			// 绝对路径的上级仍为非空绝对路径（根目录上溯仍为根目录）。
			if got == "" || got[0] != '/' {
				t.Fatalf("absolute parent not absolute: p=%q got=%q", p, got)
			}
			if got != "/" && strings.HasSuffix(got, "/") {
				t.Fatalf("non-root absolute parent has trailing slash: %q", got)
			}
		}
	})
}

func TestSFTPParentPathRootStability(t *testing.T) {
	if sftpParentPath("/") != "/" || sftpParentPath("///") != "/" || sftpParentPath("") != "/" {
		t.Fatal("root parent stability broken")
	}
	if sftpParentPath("/srv/app/") != "/srv" {
		t.Fatalf("parent of /srv/app/ = %q", sftpParentPath("/srv/app/"))
	}
}
