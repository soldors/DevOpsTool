package main

// V1101 · 子树数据层回归（可独立测试，不含 COM；数据供真实 provider 消费）。

import "testing"

func TestV1101ExposedChildrenWhitelist(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.setUIAExperimental(true)
	kids := d.exposedChildrenData()
	if len(kids) == 0 {
		t.Fatal("expected exposed children (nav tabs/run/stop/status)")
	}
	// 只含白名单角色，且不含 SQL 正文/敏感词。
	for _, k := range kids {
		switch k.Role {
		case roleTab, roleButton, roleText:
		default:
			t.Fatalf("unexpected role %q in exposed children", k.Role)
		}
		for _, bad := range []string{"SELECT ", "password", "token", "postgres://"} {
			if containsFold(k.Name, bad) {
				t.Fatalf("child %q leaks %q", k.Name, bad)
			}
		}
	}
	// 关实验开关时数据源为空（默认 GDI 不暴露）。
	d.setUIAExperimental(false)
	if len(d.exposedChildrenData()) != 0 {
		t.Fatal("disabled provider should expose no children")
	}
}

func TestV1101RuntimeIDStable(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.setUIAExperimental(true)
	k1 := d.exposedChildrenData()
	if len(k1) == 0 {
		t.Fatal("no children")
	}
	id1 := runtimeIDForChild(k1[0])
	// 稳定：再次枚举同节点 runtimeID 一致（D1231/D1233）。
	k2 := d.exposedChildrenData()
	id2 := runtimeIDForChild(k2[0])
	if len(id1) != len(id2) {
		t.Fatalf("runtimeID len changed %v vs %v", id1, id2)
	}
	for i := range id1 {
		if id1[i] != id2[i] {
			t.Fatalf("runtimeID differs %v vs %v", id1, id2)
		}
	}
	if id1[0] != 42 {
		t.Fatalf("root sentinel want 42 got %d", id1[0])
	}
}

func TestV1101ScreenRectSingleConversion(t *testing.T) {
	ch := a11yExposedChild{Rect: [4]int32{10, 20, 100, 30}}
	r := exposedChildScreenRect(ch, 200, 100) // window origin
	if r != [4]float64{210, 120, 100, 30} {
		t.Fatalf("screen rect=%v want [210 120 100 30]", r)
	}
}

func TestV1101RoleToControlType(t *testing.T) {
	// 角色映射供 provider 消费（Tab->Tab, Button->Button, Text->Text）。
	if childControlType(roleTab) != uiaControlTypeTabV11 {
		t.Fatal("tab mapping")
	}
	if childControlType(roleButton) != uiaControlTypeButtonV11 {
		t.Fatal("button mapping")
	}
}

