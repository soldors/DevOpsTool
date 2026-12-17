package main

import (
	"opstool/internal/core/apicfg"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAPI030Params(t *testing.T) {
	d := apiBatchWindow(t)
	a := &d.app.api
	orig := "https://x?a=a%20b&a=2&flag&token={{name}}#section"
	a.url = orig
	a.toggleParam(1)
	a.toggleParam(0)
	if a.snapshotAPIRequest().url != "https://x?flag&token={{name}}#section" {
		t.Fatal(a.url)
	}
	d.selectAPIRequest("c1", "r2")
	if len(a.pausedParams) > 0 {
		t.Fatal("leaked params")
	}
	d.selectAPIRequest("c1", "r1")
	a.toggleParam(3)
	a.toggleParam(3)
	if a.url != orig {
		t.Fatal(a.url)
	}
	if a.appendParams("x=y\nbad") || a.url != orig {
		t.Fatal("partial import")
	}
	if !a.appendParams("k=a=b\r\nk\t中&文") || !strings.HasSuffix(a.url, "&k=a%3Db&k=%E4%B8%AD%26%E6%96%87#section") {
		t.Fatal(a.url)
	}
}

func TestAPI030Body(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 100), act("api-body", "", 0), "")
	d.focusIndex = 0
	a.body = "中文😀"
	d.bodyKey(vkLeft)
	d.applyTextToFocus("A")
	if a.body != "中文A😀" {
		t.Fatal(a.body)
	}
	d.bodyKey(vkDelete)
	if a.body != "中文A" {
		t.Fatal(a.body)
	}
	d.onChar(26)
	if a.body != "中文A😀" || a.editor().pos != len("中文A") {
		t.Fatal(a.body, a.editor().pos)
	}
	a.body = "{"
	d.onChar(vkReturn)
	if a.body != "{\n  " {
		t.Fatal(a.body)
	}
	a.body = "{\n  \"中\":!}"
	d.validateBody()
	if !strings.Contains(a.editor().diagnostic, "第 2 行，第 7 列") || a.body[a.editor().pos] != '!' {
		t.Fatal(a.editor().diagnostic)
	}
	a.body = "{\"id\":9007199254740993}"
	if !d.formatAPIRequestBody() || !strings.Contains(a.body, "9007199254740993") {
		t.Fatal(a.body)
	}
	d.onChar(26)
	if a.body != "{\"id\":9007199254740993}" {
		t.Fatal("undo format", a.body)
	}
}

func TestAPI030EnvStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "env.json")
	store, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e := apicfg.Environment{ID: "prod", Name: "线上", Variables: []apicfg.Variable{{Key: "key", Secret: true, CredentialRef: "cred://api/one"}}}
	if err = store.SaveEnvironment(e); err != nil {
		t.Fatal(err)
	}
	d := apiUXWindow(t)
	a := &d.app.api
	d.live = &liveWorkbench{api: &apiLive{store: store}}
	a.liveMode = true
	a.environments = []apiEnvironment{environmentView(e)}
	a.activeEnv = 0
	a.sidebarTab = 2
	before := a.viewID
	d.setAPISearch("abc")
	if a.viewID != before {
		t.Fatal("environment search switched requests")
	}
	if err = d.changeEnvironment("prod", "add", 0, "base=https://x?q=a=b"); err != nil {
		t.Fatal(err)
	}
	if d.changeEnvironment("prod", "edit", 0, "key=forbidden") == nil || d.changeEnvironment("prod", "add", 0, "base=duplicate") == nil {
		t.Fatal("unsafe overwrite")
	}
	if err = d.changeEnvironment("prod", "rename", 0, "开发"); err != nil {
		t.Fatal(err)
	}
	re, err := apicfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := re.GetEnvironment("prod")
	if !ok || v.Name != "开发" || len(v.Variables) != 2 || v.Variables[0].CredentialRef != "cred://api/one" || v.Variables[1].Value != "https://x?q=a=b" {
		t.Fatal("env round trip")
	}
	if err = d.changeEnvironment("prod", "remove", 1, ""); err != nil {
		t.Fatal(err)
	}
	if err = d.changeEnvironment("prod", "new", 0, "演示"); err != nil {
		t.Fatal(err)
	}
	id := a.activeEnvironmentID()
	if id == "prod" || id == "" {
		t.Fatal(id)
	}
	if err = d.changeEnvironment(id, "delete", 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.GetEnvironment(id); ok || a.activeEnvironment() != nil {
		t.Fatal("deleted environment")
	}
}

func TestAPI030TreeModes(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	raw := " { \"a\":[1,2] } "
	a.response = &apiResponse{body: raw}
	if !d.setResponseMode("格式化") || !d.setResponseMode("树形") {
		t.Fatal("tree mode")
	}
	d.apiTreeAction(1, false)
	if !a.response.tree[1].folded {
		t.Fatal("not folded")
	}
	d.apiFindOpen()
	if a.respMode != "" || a.response.body != raw || a.response.tree != nil {
		t.Fatal("lost raw response")
	}
	a.response.truncate = true
	if d.setResponseMode("树形") {
		t.Fatal("truncated tree")
	}
	if _, err := parseAPIJSONTree(strings.Repeat("[", 130) + strings.Repeat("]", 130)); err == nil {
		t.Fatal("depth guard")
	}
}

func TestAPI030Layout(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{true, false} {
			d := &nativeWindow{dpi: dpi, app: newAppState(), paintHover: &hoverState{}}
			d.app.module = moduleAPI
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(dpi, d.app.theme)
			surf, _, ok := newIconBitmap(0, d.px(600))
			if !ok {
				t.Fatal("surface")
			}
			a := &d.app.api
			*a = newAPIState()
			a.body = strings.Repeat("中文😀\n", 85)
			a.url = "https://x?a=1&b=2"
			a.response = &apiResponse{body: "[" + strings.Repeat("1,", 55) + "0]"}
			if !d.setResponseMode("树形") {
				t.Fatal("tree")
			}
			for _, width := range []int32{305, 500} {
				r := box(0, 0, d.px(width), d.px(450))
				for _, kind := range []string{"api-body", "api-tree-fold", "api-ptoggle", "api-env-edit"} {
					d.hits.reset()
					switch kind {
					case "api-body":
						a.tab = 2
						a.editField = "body"
						d.paintAPIRequest(surf.dc, r)
					case "api-ptoggle":
						a.tab = 0
						d.paintAPIRequest(surf.dc, r)
					case "api-tree-fold":
						d.paintAPIResponse(surf.dc, r)
					case "api-env-edit":
						d.paintAPIEnvTab(surf.dc, r, d.ideSidePanel())
					}
					found := false
					for _, h := range d.hits.regions {
						if h.action.kind == kind {
							found = true
						}
						if h.rect.Right > r.Right || h.rect.Left < 0 || h.rect.Bottom > r.Bottom {
							t.Fatalf("%s %s dpi=%d rect=%v", kind, h.action.kind, dpi, h.rect)
						}
					}
					if !found {
						t.Fatalf("missing %s", kind)
					}
				}
			}
			surf.release()
			d.painter.release()
		}
	}
}
