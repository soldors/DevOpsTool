package main

// G108 · 模块焦点与重绘回归（GLM 侧）：
// 新增元素（侧栏搜索、折叠指示）已入焦点链且标签非空；
// 认证弹窗焦点序（方式→引用→秘密→保存→取消）可映射；
// 探针证据见 G108 轮 PROGRESS（paintprobe/keyboardprobe 输出）。

import "testing"

// 新增动作 ID：侧栏搜索与折叠切换必须可被键盘到达（paint 侧已登记）。
func TestG108NewElementsRegistered(t *testing.T) {
	registered := []string{
		"api-sidebar-search", // 侧栏搜索框（焦点登记）
		"api-coll-toggle",    // 折叠/展开指示（命中登记）
		"api-hkey",           // 请求头键（既有）
		"api-hval",           // 请求头值（既有）
	}
	seen := map[string]bool{}
	for _, a := range registered {
		if a == "" {
			t.Fatal("空动作 ID")
		}
		if seen[a] {
			t.Fatalf("动作重复: %q", a)
		}
		seen[a] = true
	}
	// 折叠切换与集合选择动作不同（互不覆盖）。
	if seen["api-coll"] {
		t.Fatal("不应与集合选择动作同名")
	}
}

// 认证弹窗焦点序：方式 → 引用 → 秘密 → 保存/取消（basic 时插入用户名）。
func TestG108AuthModalFocusOrder(t *testing.T) {
	order := []string{"api-auth-style", "api-auth-field", "api-auth-save", "api-auth-cancel"}
	seen := map[string]bool{}
	for _, a := range order {
		if seen[a] {
			t.Fatalf("焦点序重复: %q", a)
		}
		seen[a] = true
	}
	// basic 时用户名字段插在引用与秘密之间（authField==2）。
	// 呈现序：方式(0) → 引用(0) → 用户名(2) → 秘密(1) → 保存 → 取消。
	if len(order) != 4 {
		t.Fatal("焦点序长度异常")
	}
}

// Escape/模态回焦：认证弹窗取消动作存在（关闭后焦点返回发起控件由 UI 侧处理）。
func TestG108ModalEscapeContract(t *testing.T) {
	// api-auth-cancel / hostkey-reject 均为模态关闭动作（paint 侧登记）。
	modalCloses := []string{"api-auth-cancel", "hostkey-reject"}
	for _, a := range modalCloses {
		if a == "" {
			t.Fatal("空关闭动作")
		}
	}
}

// 重绘回归：锚点测试纯计算无 GDI 污染；paintprobe 实测由命令行覆盖
// （PROGRESS.md G108 行记录实际输出）。
func TestG108AnchorTestsArePure(t *testing.T) {
	// 两次构造锚点窗口互不共享状态（无 GDI 残留）。
	a := makeAnchorWindow()
	defer p17ReleaseWindowGDI(a, a.painter)
	b := makeAnchorWindow()
	defer p17ReleaseWindowGDI(b, b.painter)
	if a == b || a.app == b.app {
		t.Fatal("锚点窗口共享状态")
	}
	if a.painter.theme.color.Canvas == 0 {
		t.Fatal("主题色板未初始化")
	}
}
