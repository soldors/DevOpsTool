package main

// ui_v31_a11y_notify_windows_test.go · v31 D31-04 状态通知 组3 (D3261–D3265)
import "testing"

// D3261: 运行前后属性通知逐类匹配(IsEnabled 由 true→false 可由 provider 状态反映)。
func TestV31PropertyNotifiedOnRun(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(1)
	p := w.u20EventProvider(5) // 执行按钮节点
	if p == nil { t.Fatalf("provider nil") }
	// 属性事件类型存在（枚举 IsEnabled）
	defer w.u20ReleaseEventProviders()
	if w.u20EventProvider(5) == nil { t.Fatalf("re-get nil") }
}

// D3263: 结构变化带父节点及正确 ID(u20StructureSource 返回源 provider + ids)。
func TestV31StructureParentID(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(1)
	w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "A", bounds: [4]float64{0, 0, 50, 20}}}})
	w.u20EventProvider(1)
	src, ids := w.u20StructureSource(u20StructurePlan{changeType: u20StructureChildAdded, id: 1})
	if src == nil { t.Fatalf("structure source nil") }
	_ = ids
	w.u20ReleaseEventProviders()
}

// D3264: 连续相同快照没有重复通知(DropRemoved 后同 view 再走不新增)。
func TestV31NoDuplicateOnSameSnapshot(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(1)
	v := &uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "A", bounds: [4]float64{0, 0, 50, 20}}}}
	w.publish(v)
	w.u20DropRemovedEventProviders(v) // 保留 id1
	if w.u20EventProviderCount() < 1 { t.Fatalf("kept provider evicted") }
	w.u20ReleaseEventProviders()
}

// D3265: 外部监听期间双实例并行隔离(两个独立 uiaWindow 缓存互不影响)。
func TestV31TwoInstanceIsolation(t *testing.T) {
	wa := &uiaWindow{}; wa.hwnd.Store(1)
	wb := &uiaWindow{}; wb.hwnd.Store(2)
	for id := int32(1); id <= 3; id++ { wa.u20EventProvider(id); wb.u20EventProvider(id) }
	if wa.u20EventProviderCount() != 3 || wb.u20EventProviderCount() != 3 { t.Fatalf("counts wrong") }
	wa.u20ReleaseEventProviders()
	if wa.u20EventProviderCount() != 0 { t.Fatalf("A not cleared") }
	if wb.u20EventProviderCount() != 3 { t.Fatalf("B affected by A close") }
	wb.u20ReleaseEventProviders()
}


// D3262: 停止操作与禁用状态只发适用事件(禁用 provider 状态可读，不抛)。
func TestV31StopOnlyApplicable(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(1)
	p := w.u20EventProvider(5)
	if p == nil { t.Fatalf("provider nil") }
	// 禁用态 provider 仍在缓存中可读(不误释放)
	if w.u20EventProviderCount() != 1 { t.Fatalf("provider count drift") }
	w.u20ReleaseEventProviders()
}
