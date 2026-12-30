package main

// V902 · G711–G760 API 实际编辑与请求恢复回归。

import (
	"strings"
	"testing"
	"time"
)

func v9API() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

// TestV902G711EntryActions：URL/参数/请求头动作清点（v8 已接线）。
func TestV902G711EntryActions(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "https://x.com/p?k=1"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "https://x.com/p?k=1"
	area := v5WorkArea(1000, 720)
	a.tab = 0
	d.hits.reset()
	// 统一工作区后 URL 位于整行地址栏（Row2），与请求子标签面板一并绘制。
	_, row2, _ := d.apiWorkRows(area)
	d.paintAPIAddressBar(0, row2)
	d.paintAPIRequest(0, area)
	hits := nightHits(d)
	for _, k := range []string{"api-url", "api-pkey", "api-pval", "api-pdel", "api-padd"} {
		if len(hits[k]) == 0 {
			t.Fatalf("缺 %s", k)
		}
	}
	a.tab = 1
	d.hits.reset()
	d.paintAPIRequest(0, area)
	if len(nightHits(d)["api-hadd"]) == 0 {
		t.Fatal("缺请求头添加")
	}
}

// TestV902G712SameNameThreeStates：两个同名请求 + 三种保存状态（已保存/工作稿/未挂靠）。
func TestV902G712SameNameThreeStates(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名", method: "GET", url: "/a"},
		{id: "r2", name: "同名", method: "GET", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	// 已保存（基线）。
	if a.collections[0].reqs[0].url != "/a" {
		t.Fatal("基线不符")
	}
	// 工作稿：编辑 → stash。
	a.url = "/a?draft"
	a.stashWorkingDraft()
	if a.draftOf("r1") == nil {
		t.Fatal("工作稿缺失")
	}
	// 切到 r2 再回来：工作稿恢复。
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?draft" {
		t.Fatalf("工作稿恢复 %q", a.url)
	}
	// 显式保存 → spec 更新、工作稿清除。
	d.saveAPIRequest()
	if a.collections[0].reqs[0].url != "/a?draft" {
		t.Fatal("保存未落 spec")
	}
	if a.hasWorkingDraft("r1") {
		t.Fatal("工作稿未清除")
	}
	// 未挂靠：无选中编辑。
	a.activeColl, a.activeReq = -1, -1
	a.url = "orphan://test"
	d.selectAPIRequest("c1", "r1")
	if a.orphanDraft == nil {
		t.Fatal("未挂靠丢失")
	}
}

// TestV902G716ClickToCaret：点击位置→rune 边界（用内存 DC 真实测量）。
func TestV902G716ClickToCaret(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	dc, release := v8MemoryDC(t)
	defer release()
	u := "https://x.com/api/orders"
	font := d.painter.code
	// 每个字符位置的 x 映射回该位置。
	for i := 0; i <= 10; i++ {
		x := urlCaretX(dc, font, u, i)
		got := urlCaretFromX(dc, font, u, x)
		if got != i {
			t.Fatalf("位置 %d 映射回 %d", i, got)
		}
	}
}

// TestV902G721UnicodeBoundaries：中文与 emoji 位置和删除边界。
func TestV902G721UnicodeBoundaries(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://x.com/订单服务?tag=🎉"
	a.editField = "url"
	// 光标到末尾，退格移除 🎉。
	apiURLCaretEnd(a)
	n := len([]rune(a.url))
	apiURLDeleteBefore(a)
	if len([]rune(a.url)) != n-1 {
		t.Fatal("emoji 退格未按 rune")
	}
	// 中段插入中文。
	a.urlCaret = 14
	apiURLInsertAt(a, "中文")
	if !strings.Contains(a.url, "中文") {
		t.Fatal("中文插入失败")
	}
	if int(a.urlCaret) != 14+2 {
		t.Fatalf("光标推进 %d ≠ %d", a.urlCaret, 14+2)
	}
}

// TestV902G726ParamRoundTrip：保序重复键、裸键、转义往返。
func TestV902G726ParamRoundTrip(t *testing.T) {
	u := "https://x.com/p?a=1&b&a=2&c=%E4%B8%AD"
	rows := apiParseParams(u)
	if len(rows) != 4 || rows[0].value != "1" || !rows[1].bare || rows[2].value != "2" || rows[3].value != "中" {
		t.Fatalf("解析不符 %+v", rows)
	}
	rows[1].value = "bare-val"
	rows[1].bare = false
	u2 := apiApplyParams(u, rows)
	if !strings.Contains(u2, "b=bare-val") {
		t.Fatalf("裸键转有值失败 %q", u2)
	}
}

// TestV902G731CrossSwitchPosition：跨同名切换保留编辑位置（工作稿）。
func TestV902G731CrossSwitchPosition(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = v7TwoCollections()
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?edit"
	a.editField = "url"
	a.urlCaret = int32(len([]rune("/a?edit")))
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?edit" || int(a.urlCaret) != len([]rune("/a?edit")) {
		t.Fatalf("位置恢复 %q/%d", a.url, a.urlCaret)
	}
}

// TestV902G732OrphanInheritOnce：未挂靠恰好继承一次。
func TestV902G732OrphanInheritOnce(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c"}}
	a.activeColl, a.activeReq = 0, -1
	a.url = "orphan://x"
	d.addAPIRequest()
	if a.orphanDraft != nil {
		t.Fatal("孤儿未清除")
	}
	a.activeColl, a.activeReq = 0, -1
	a.url = "orphan://y"
	d.addAPIRequest()
	reqs := a.collections[0].reqs
	if len(reqs) != 2 || reqs[1].url != "orphan://y" {
		t.Fatalf("第二次继承 %+v", reqs)
	}
}

// TestV902G735EnvSwitchNoDraftChange：环境切换不修改草稿 URL。
func TestV902G735EnvSwitchNoDraftChange(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "e1", name: "t", vars: []apiVar{{key: "base_url", value: "https://t.example.com"}}}}
	a.activeEnv = 0
	a.url = "{{base_url}}/orders"
	d.cycleAPIEnv()
	if a.url != "{{base_url}}/orders" {
		t.Fatal("环境切换改写了草稿")
	}
}

// TestV902G741SendSnapshotFrozen：发送中编辑不影响已冻结快照。
func TestV902G741SendSnapshotFrozen(t *testing.T) {
	d := v9API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://api.example.com/slow"
	d.mock = newMockService()
	d.sendAPI()
	if !a.pending {
		t.Fatal("未进入 pending")
	}
	// 编辑中（模拟用户输入）。
	a.url = "https://api.example.com/changed"
	// 恢复后快照保持原内容。
	deadline := time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("原快照未完成 %+v", a.response)
	}
	if a.url != "https://api.example.com/changed" {
		t.Fatal("编辑内容被覆盖")
	}
}
