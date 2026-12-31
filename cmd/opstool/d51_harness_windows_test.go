package main

// D51 · 建立可复跑的原生验收样本。
//
// 目的：在任务基线（038f2af 之后）上，用一组不依赖网络的单测把 SQL、匿名 API、
// 字体、图标、重绘与焦点六个维度固化下来，作为 D51–D80 每轮回归的共同锚点。
// 同时显式记录“已有实测”与“模拟/待实机”的边界，并复现上一批遗留的三处待验入口：
//   (1) 真实中文 IME 组合输入；
//   (2) 真实系统 100%/125% DPI 与多系统实机；
//   (3) 屏幕阅读器播报与长值原值查看/复制交互。
//
// 运行：go test ./cmd/opstool/ -run 'TestD51'

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// TestD51SqlSamplesReusable 校验 SQL 首屏固定样本（与 ui-detail-refinement 验收基准一致）
// 可重复构造，且绑定目标与环境/权限标识到位——即原生对照样本可复跑。
func TestD51SqlSamplesReusable(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	if s == nil {
		t.Fatal("no SQL session in baseline sample")
	}
	if s.name == "" {
		t.Error("SQL sample session name empty")
	}
	a := d.app.assetFor(s.assetID)
	if a == nil {
		t.Fatalf("bound asset %q not found", s.assetID)
	}
	// 生产环境 / 只读标记应在样本中可见（对照原型）。
	if a.env.label() == "" {
		t.Error("asset env label empty")
	}
	if !a.readOnly {
		t.Logf("note: sample %q is not read-only (allowed for non-prod), but 验收基准默认只读", s.name)
	}
	// 两次构造样本应彼此独立（可复跑、无共享可变状态）。
	d2 := &nativeWindow{dpi: 96, app: newAppState()}
	if d.app == d2.app || d.app.currentSession() == d2.app.currentSession() {
		t.Fatal("sample state is shared between runs")
	}
}

// TestD51ApiAnonymousSampleReusable 校验匿名 API 样本（无认证）可重复构造，
// 且默认为“无认证 / 不发送”状态——对照匿名旧入口。
func TestD51ApiAnonymousSampleReusable(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	api := d.app.api
	if api.authStyle != "none" {
		t.Errorf("baseline api authStyle = %q, want none", api.authStyle)
	}
	// 打开/构造不应触发发送：无挂起请求标记。
	if api.pending {
		t.Error("api pending=true at construction (should be idle)")
	}
}

// TestD51FontAndIconAnchors 校验字体与图标锚点在 96/120/144 DPI 下可复跑，
// 与 D24/D48 一致（样本复现）。
func TestD51FontAndIconAnchors(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		if f := makeSpecFont(fontBody, dpi); f == 0 {
			t.Fatalf("UI font @%d dpi zero", dpi)
		} else {
			procDeleteObject.Call(f)
		}
		if f := makeMonoFont(fontCode, dpi); f == 0 {
			t.Fatalf("mono font @%d dpi zero", dpi)
		} else {
			procDeleteObject.Call(f)
		}
		old := gDPI
		gDPI = dpi
		r := wapi.RECT{Left: 0, Top: 0, Right: px(16), Bottom: px(16)}
		ic := newIcon(nativePainter{}, r)
		want := int32(16) * dpi / 96
		if ic.size != want {
			t.Errorf("icon @%d dpi size=%d want %d", dpi, ic.size, want)
		}
		gDPI = old
	}
}

// TestD51RepaintAnchor 校验双缓冲重绘锚点：同尺寸复用帧位图，空白移动零额外分配。
// 需要 GDI 设备上下文；无 DC 时跳过（CI/无桌面环境）。
func TestD51RepaintAnchor(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		t.Skip("no GDI device context")
	}
	defer procReleaseDC.Call(0, screen)
	var b paintBuffer
	defer b.release()
	if !b.prepare(screen, 100, 80) {
		t.Fatal("prepare failed")
	}
	bm, dc := b.bitmap, b.dc
	if !b.prepare(screen, 100, 80) {
		t.Fatal("re-prepare failed")
	}
	if b.bitmap != bm || b.dc != dc {
		t.Fatal("same-size prepare reallocated (防闪烁回归)")
	}
}

// TestD51FocusAnchor 校验焦点注册表锚点：addFocus 注册的区域均可枚举且带可读标签。
// 这是结构性/模拟验证；真实屏幕阅读器播报列为待实机。
func TestD51FocusAnchor(t *testing.T) {
	var h hitRegistry
	h.addFocus(wapi.RECT{Left: 0, Top: 0, Right: 10, Bottom: 10}, action{kind: "run"}, "运行查询")
	h.addFocus(wapi.RECT{Left: 0, Top: 20, Right: 10, Bottom: 30}, action{kind: "stop"}, "停止")
	h.addFocus(wapi.RECT{Left: 0, Top: 40, Right: 10, Bottom: 50}, action{kind: "conn"}, "连接选择")
	if h.focusCount() != 3 {
		t.Fatalf("focusCount=%d want 3", h.focusCount())
	}
	for i := 0; i < h.focusCount(); i++ {
		r, ok := h.focusRect(i)
		if !ok {
			t.Fatalf("focusRect(%d) not ok", i)
		}
		if r.label == "" {
			t.Errorf("focus %d blank label", i)
		}
	}
}

// TestD51PendingEntriesDocumented 把三处待验入口固定为显式记录，防止后续轮次遗忘。
// 这是一个“文档性”断言：只要环境不提供真实 IME/DPI/辅助技术，就应保留 note。
func TestD51PendingEntriesDocumented(t *testing.T) {
	pending := []string{
		"真实中文 IME 组合输入（组合态/提交/取消）",
		"真实系统 100%/125% DPI、Win7/Win10/Win11 与 RDP",
		"屏幕阅读器播报与长值原值查看/复制交互",
	}
	for _, p := range pending {
		t.Logf("D51 待实机入口：%s", p)
	}
	if len(pending) != 3 {
		t.Fatal("待验入口数量变化，请同步 PROGRESS/FINAL")
	}
}
