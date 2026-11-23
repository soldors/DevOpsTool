package main

// ui_v10_a11y_windows.go · V1007 实验 UIA provider 的激活门与 WM_GETOBJECT 决策（可独立测试）。
//
// 真实 COM IRawElementProviderSimple 服务端 + WM_GETOBJECT 挂载需正式平台接口；本线 native/main
// 由 DeepSeek 独占，但完整 COM vtable 与真实 UIA 客户端验收由 Codex 联调（INTEGRATION 给最小 diff）。
// 本文件把“是否激活 provider”“WM_GETOBJECT 是否路由到 provider”提成纯逻辑，供窗口过程调用与单测，
// 默认走 GDI（gate 关闭），缺 DLL 也回退。

// providerShouldActivate 报告实验 provider 是否应激活：需实验开关开 + DLL 可用。
// 缺任一条件返回 false（回退 GDI）。
func (d *nativeWindow) providerShouldActivate() bool {
	if !d.uiaExperimental {
		return false
	}
	return probeUIAutomationCore()
}

// handleGetObject 返回 WM_GETOBJECT 是否应由 provider 处理（true）还是交 DefWindowProc（false）。
// 仅当 provider 应激活且为根/MSAA 请求时路由。d 为 nil 或未就绪时 false。
func (d *nativeWindow) handleGetObject(wParam uintptr, lParam uintptr) bool {
	if d == nil || !d.providerShouldActivate() {
		return false
	}
	// UiaRootObjectId = -25 (0xFFFFFFE7)；MSAA OBJID_CLIENT = 0xFFFFFFFC。
	// 仅对本窗口根请求路由（lParam 为根对象 id）。
	const uiaRootObjectId = uintptr(0xFFFFFFE7)
	const objidClient = uintptr(0xFFFFFFFC)
	return lParam == uiaRootObjectId || lParam == objidClient
}

// providerSupportedClients 返回本机可用的 UIA 客户端探测说明（文档/测试辅助）。
func providerSupportedClients() []string {
	if probeUIAutomationCore() {
		return []string{"UIAutomationCore.dll available", "Inspect/Accessibility Insights (interactive desktop)", "Narrator (interactive)"}
	}
	return []string{"UIAutomationCore.dll unavailable -> GDI fallback"}
}
