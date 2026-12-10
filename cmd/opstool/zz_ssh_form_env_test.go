package main

// zz_ssh_form_env_test.go · SSH 新建主机表单的环境单选沿用 SQL 已优化分段样式并可切换。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestSSHFormEnvSegment(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.app.module = moduleSSH
	d.app.ssh = sshState{hostForm: sshHostForm{open: true}}
	area := wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}
	d.hits.reset()
	d.paintSSHHostForm(0, area)
	var testR, prodR wapi.RECT
	foundT, foundP := false, false
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "ssh-form-env":
			if h.action.a == "test" {
				testR, foundT = h.rect, true
			} else if h.action.a == "prod" {
				prodR, foundP = h.rect, true
			}
		}
	}
	if !foundT || !foundP {
		t.Fatalf("env segment hits missing: test=%v prod=%v", foundT, foundP)
	}
	// 分段等宽且相邻不重叠
	if testR.Right > prodR.Left+1 || prodR.Right <= prodR.Left {
		t.Fatalf("env segment geometry odd: test=%+v prod=%+v", testR, prodR)
	}
	// 默认测试；点生产后 envProd=true，连接映射为 envProd
	if d.app.ssh.hostForm.envProd {
		t.Fatal("default should be 测试")
	}
	d.dispatch(act("ssh-form-env", "prod", 0))
	if !d.app.ssh.hostForm.envProd {
		t.Fatal("click prod should set envProd")
	}
	if got := sshFormEnv(&d.app.ssh.hostForm); got != envProd {
		t.Fatalf("sshFormEnv=%v want envProd", got)
	}
	d.dispatch(act("ssh-form-env", "test", 0))
	if sshFormEnv(&d.app.ssh.hostForm) != envTest {
		t.Fatal("click test should map envTest")
	}
}
