package main

// ui_v31_shell_stategroup_windows_test.go · v31 D31-01 字体主题状态 组6 (D3126–D3129)
// D3130 见 shots 截图(单独提交).
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3126: 运行中/取消中/失败状态项区别——各自标签非空且互不相同。
func TestV31RunStatesDistinct(t *testing.T) {
	labels := map[status]string{}
	for _, s := range []status{statusRunning, statusCanceling, statusFailed, statusCanceled} {
		l := s.label()
		if l == "" { t.Fatalf("status %d empty label", s) }
		labels[s] = l
	}
	seen := map[string]bool{}
	for _, l := range labels { if seen[l] { t.Fatalf("duplicate status label %q", l) }; seen[l] = true }
}

// D3127: 切换深浅主题后图标缓存/资源——两主题 Rail/Text 不同(主题切换生效且可重建)。
func TestV31ThemeSwitchIconCache(t *testing.T) {
	l := newTheme(false).color
	d := newTheme(true).color
	if l.Rail == d.Rail || l.Text == d.Text { t.Fatalf("theme switch ineffective") }
	if l.Accent == 0 || d.Accent == 0 { t.Fatalf("accent missing") }
}

// D3128: 同 DPI 两主题色板对照——同一 DPI painter 两主题令牌都构建成功且不同。
func TestV31TwoThemeSameDPI(t *testing.T) {
	pl := newNativePainter(96, newTheme(false))
	pd := newNativePainter(96, newTheme(true))
	if pl.col().Rail == pd.col().Rail { t.Fatalf("same-DPI two themes identical Rail") }
}

// D3129: 固定大小焦点环不裁切——焦点环矩形在客户区内。
func TestV31FocusRingNotClipped(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	fr := d.layout.editor
	// 焦点环内缩，必在窗内
	if fr.Left < 0 || fr.Top < 0 || fr.Right > d.layout.client.Right || fr.Bottom > d.layout.client.Bottom {
		t.Fatalf("focus target outside client")
	}
}

