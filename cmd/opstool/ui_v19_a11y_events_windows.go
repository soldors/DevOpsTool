package main

// ui_v19_a11y_events_windows.go · day-v19 D2: 实验 UIA 通知接线（在 provider 视图刷新时 Raise 事件）。
//
// 参考 DevTools R07。背景：day-v18 联审指出 provider 更新快照时未通知客户端（UiaRaiseAutomationEvent/
// PropertyChanged 未调用），而 D9 探针零计数无法证明未发出。本文件在 publish(old→new view) 处对**差异**
// 发出 UIA 事件：属性变化(Name/IsEnabled)→ UiaRaiseAutomationPropertyChangedEvent；聚焦变化→
// UiaRaiseAutomationEvent(UIA_AutomationFocusChangedEventId)；新增/移除子项→ StructureChanged。
//
// 安全约束：仅在 UiaClientsAreListening() 为真时 Raise；整体 recover（Raise 失败/崩溃绝不影响 GDI 绘制）；
// 实验 UIA 默认关闭（providerShouldActivate 门禁不变）；无监听时零开销、GDI 回退不变。
// 真实外部客户端事件投递需交互终端（见 D1：无有效阳性对照→D2 事件投递 PARTIAL）；diff 计划逻辑可单测。

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	uiaAutomationFocusChangedEventId = 20005
	uiaStructureChangedEventId       = 20002
	uiaNamePropertyId                = 30005
	uiaIsEnabledPropertyId           = 30010

	uiaVTBool   = 11 // VT_BOOL
	uiaVTI4     = 3  // VT_I4
	uiaVTBstr   = 8  // VT_BSTR
)

var (
	uiaEvCore            = windows.NewLazySystemDLL("UIAutomationCore.dll")
	uiaRaiseAutomationEvent    = uiaEvCore.NewProc("UiaRaiseAutomationEvent")
	uiaRaisePropertyChanged    = uiaEvCore.NewProc("UiaRaiseAutomationPropertyChangedEvent")
	uiaClientsAreListening     = uiaEvCore.NewProc("UiaClientsAreListening")
)

func uiaEventsAvailable() bool {
	return uiaRaiseAutomationEvent.Find() == nil && uiaRaisePropertyChanged.Find() == nil && uiaClientsAreListening.Find() == nil
}

func uiaClientsListening() bool {
	if !uiaEventsAvailable() {
		return false
	}
	r, _, _ := uiaClientsAreListening.Call()
	return r != 0
}

// uiaProviderFor 返回窗口内指定 item id 的稳定 provider 对象（index 缓存，UI 线程专用）。
func uiaProviderFor(window *uiaWindow, id int32) *uiaWindowProvider {
	if window == nil || id <= 0 {
		return nil
	}
	if window.providers == nil {
		window.providers = map[int32]*uiaWindowProvider{}
	}
	if p, ok := window.providers[id]; ok {
		return p
	}
	p := newUIAObject(window, id)
	window.providers[id] = p
	return p
}

// uiaPlanEvent 是视图差异产生的一条待发事件计划（纯数据，可单测）。
type uiaPlanEvent struct {
	kind     string // "property-name" / "property-enabled" / "focus" / "structure"
	id       int32
	name     string // 新名称/名称变化时
	enabled  bool   // 新 enabled 状态
	oldName  string
	oldEnabled bool
}

// uiaPlanViewDiff 计算 old→view 的待发事件计划（纯函数，无副作用，可单测）。
// old 为 nil 时视为首次发布，仅结构事件（可选，本实现首次不发）。
func uiaPlanViewDiff(old, view *uiaView) []uiaPlanEvent {
	if view == nil || old == nil {
		return nil
	}
	var plans []uiaPlanEvent
	prev := map[int32]uiaItem{}
	for _, it := range old.items {
		prev[it.id] = it
	}
	cur := map[int32]bool{}
	for _, it := range view.items {
		cur[it.id] = true
		last, ok := prev[it.id]
		if !ok {
			plans = append(plans, uiaPlanEvent{kind: "structure", id: it.id})
			continue // 新节点结构事件；其属性由客户端首次读取
		}
		if last.name != it.name {
			plans = append(plans, uiaPlanEvent{kind: "property-name", id: it.id, name: it.name, oldName: last.name})
		}
		if last.enabled != it.enabled {
			plans = append(plans, uiaPlanEvent{kind: "property-enabled", id: it.id, enabled: it.enabled, oldEnabled: last.enabled})
		}
		if last.focused != it.focused && it.focused {
			plans = append(plans, uiaPlanEvent{kind: "focus", id: it.id})
		}
	}
	for id := range prev {
		if !cur[id] {
			plans = append(plans, uiaPlanEvent{kind: "structure", id: id})
		}
	}
	return plans
}

// uiaRaiseViewDiff 在 publish 后按差异 Raise 事件；任何失败/异常吞掉，绝不影响 GDI。
func uiaRaiseViewDiff(window *uiaWindow, old, view *uiaView) {
	if window == nil || view == nil || !uiaClientsListening() {
		return
	}
	defer func() { _ = recover() }()
	for _, plan := range uiaPlanViewDiff(old, view) {
		p := uiaProviderFor(window, plan.id)
		if p == nil || p.window == nil || p.window.hwnd.Load() == 0 {
			continue
		}
		simple := uintptr(unsafe.Pointer(&p.simple))
		switch plan.kind {
		case "structure":
			uiaRaiseAutomationEvent.Call(simple, uintptr(uiaStructureChangedEventId))
		case "focus":
			uiaRaiseAutomationEvent.Call(simple, uintptr(uiaAutomationFocusChangedEventId))
		case "property-name":
			uiaRaisePropString(simple, uiaNamePropertyId, plan.oldName, plan.name)
		case "property-enabled":
			uiaRaisePropBool(simple, uiaIsEnabledPropertyId, plan.oldEnabled, plan.enabled)
		}
	}
}

// uiaRaisePropString Raise 一个 BSTR 属性变化（Name）。
func uiaRaisePropString(simple uintptr, prop uintptr, oldS, newS string) {
	var ov, nv uiaVariant
	ov.kind = uiaVTBstr
	nv.kind = uiaVTBstr
	ov.value[0] = uiaBSTR(oldS)
	nv.value[0] = uiaBSTR(newS)
	uiaRaisePropertyChanged.Call(simple, prop, uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&nv)))
	sysFreeBSTR(ov.value[0])
	sysFreeBSTR(nv.value[0])
}

// uiaRaisePropBool Raise 一个 BOOL 属性变化（IsEnabled）。
func uiaRaisePropBool(simple uintptr, prop uintptr, oldB, newB bool) {
	var ov, nv uiaVariant
	ov.kind = uiaVTBool
	nv.kind = uiaVTBool
	if oldB {
		ov.value[0] = 1
	}
	if newB {
		nv.value[0] = 1
	}
	uiaRaisePropertyChanged.Call(simple, prop, uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&nv)))
}

func uiaBSTR(s string) uintptr {
	if s == "" {
		return 0
	}
	v, err := windows.UTF16FromString(s)
	if err != nil {
		return 0
	}
	b, _, _ := uiaSysAllocStringLen.Call(uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)-1))
	return b
}

var uiaOleAut32V19 = windows.NewLazySystemDLL("oleaut32.dll")
var uiaSysFreeStringV19 = uiaOleAut32V19.NewProc("SysFreeString")

func sysFreeBSTR(b uintptr) {
	if b != 0 && uiaSysFreeStringV19.Find() == nil {
		uiaSysFreeStringV19.Call(b)
	}
}

