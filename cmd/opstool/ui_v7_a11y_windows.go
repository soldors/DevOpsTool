package main

// ui_v7_a11y_windows.go · V707 原生无障碍最小验证（实验入口，可隔离、可回退）。
//
// 在 v6 语义树（ui_v6_a11y_windows.go 的 buildAccessibleTree）之上，本文件提供：
//   - 实验入口开关与 UIAutomationCore 加载探测（不激活 provider，安全回退 GDI）；
//   - 最小 Invoke 映射：仅把明确的导航/运行/停止元素映射到既有动作，非破坏性；
//   - 覆盖清单（可/不可暴露）与 WM_GETOBJECT 交 Codex 接线说明。
//
// 真实 provider（IRawElementProviderSimple + WM_GETOBJECT）需 COM 与 Win7 兼容实测，属
// Codex/共享接线；本线只提供可验证的语义快照与探针，默认路径仍为原生 GDI。

import (
	"syscall"
	"unsafe"
)

var (
	uiaKernel32      = syscall.NewLazyDLL("kernel32.dll")
	uiaProcLoadLib   = uiaKernel32.NewProc("LoadLibraryW")
	uiaProcFreeLib   = uiaKernel32.NewProc("FreeLibrary")
	uiaProcGetModule = uiaKernel32.NewProc("GetModuleHandleW")
)

// uiaExperimentalEnabled 报告实验入口是否开启（默认关闭 → 走 GDI）。
func (d *nativeWindow) uiaExperimentalEnabled() bool { return d.uiaExperimental }

// setUIAExperimental 切换实验入口；关闭即回退 GDI（无 provider 残留）。
func (d *nativeWindow) setUIAExperimental(on bool) {
	d.uiaExperimental = on
}

// probeUIAutomationCore 探测 UIAutomationCore.dll 是否可在本机加载。
// 仅加载/释放，不注册 provider、不创建 COM 对象；失败安全返回 false（回退 GDI）。
// 返回 (available, moduleLoaded)。moduleLoaded 表示本次是否新加载了模块。
func probeUIAutomationCore() (available bool, moduleLoaded bool) {
	name, err := syscall.UTF16PtrFromString("UIAutomationCore.dll")
	if err != nil {
		return false, false
	}
	// 已加载？直接可用。
	if h, _, _ := uiaProcGetModule.Call(uintptr(unsafe.Pointer(name))); h != 0 {
		return true, false
	}
	h, _, _ := uiaProcLoadLib.Call(uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return false, false
	}
	uiaProcFreeLib.Call(h)
	return true, true
}

// a11yInvokeAllowed 报告某可访问元素名是否允许最小 Invoke（仅非破坏控件，D513）。
func (d *nativeWindow) a11yInvokeAllowed(name string) bool {
	// 导航（任意模块标签）允许；运行/停止仅在可用时由 a11yInvokeAction 再判。
	if _, ok := d.a11yInvokeAction(name); ok {
		return true
	}
	return false
}

// a11yInvokeAction 把可访问元素名映射到既有动作（复用调度语义，不新增行为）。
// 仅映射明确的导航与非破坏控件：模块标签→切换、执行→run、停止→stop。
func (d *nativeWindow) a11yInvokeAction(name string) (action, bool) {
	// 模块导航标签。
	for _, m := range moduleOrder {
		if m.label() == name {
			return act("module", "", int(m)), true
		}
	}
	switch name {
	case "执行查询", "运行中（执行查询）":
		return act("run", "", 0), true
	case "停止":
		return act("stop", "", 0), true
	}
	return action{}, false
}

// a11yCoverage 返回本原型可/不可暴露的最小控件清单（D369/D527）。
func a11yCoverage() (supported []string, unsupported []string) {
	supported = []string{
		"顶栏模块导航（Tab，含选中态）",
		"SQL 执行查询（Button，随运行禁用）",
		"SQL 停止（Button，随运行启用）",
		"生产环境 / 只读连接（Text，可朗读）",
		"执行目标（Text）",
	}
	unsupported = []string{
		"Scintilla 编辑器正文（由原生 Scintilla 子树自提供，本模型不重复）",
		"结果表格单元格（自绘，未映射 UIA 元素）",
		"对象树动态节点（自绘，未映射）",
		"资产/API/SSH 等非 SQL 页（GLM 归属，未纳入本线原型）",
		"真实 IMAGE/Provider 事件（需 COM provider，属 Codex 接线）",
	}
	return
}
