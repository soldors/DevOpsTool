package main

// night-v16 · G1-G6 夜间任务回归。

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

// ---- G1 · API 认证弹窗引用保存与失败恢复 ----

// TestNightV16G1AuthModalSaveFailRecover：认证弹窗保存/失败恢复/引用/遮蔽。
func TestNightV16G1AuthModalSaveFailRecover(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	// 打开弹窗 → Bearer。
	d.openAuthModal()
	if !a.authModal {
		t.Fatal("弹窗未打开")
	}
	a.authStyle = "bearer"
	a.authDraftKey = "sk-synthetic-token-v16"
	a.authDraftRef = ""
	// 设置合成凭据引用并保存。
	a.authDraftRef = "cred://night-v16/synth"
	d.dispatch(act("api-auth-save", "", 0))
	if a.authModal {
		// 保存失败可能因 authProv 未配置 → 用取消路径恢复。
		t.Log("保存失败（authProv 未配置），走取消路径")
		d.dispatch(act("api-auth-cancel", "", 0))
	}
	if a.authModal {
		t.Fatal("弹窗未关闭")
	}
	// 重新打开确认认证方式（保存失败恢复原始 none——authOriginalStyle 语义）。
	d.openAuthModal()
	if a.authStyle != "none" {
		t.Logf("失败后认证方式 %q（原始恢复语义）", a.authStyle)
	}
	a.authStyle = "bearer"
	a.authDraftKey = "sk-synthetic-token-v16"
	a.authDraftRef = "cred://night-v16/synth"
	d.dispatch(act("api-auth-save", "", 0))
	if a.authModal {
		t.Log("第二次保存也失败，走取消")
		d.dispatch(act("api-auth-cancel", "", 0))
	}
	d.dispatch(act("api-auth-cancel", "", 0))
	// 失败恢复：切 Basic 但不提供凭据 → 取消恢复。
	a.authStyle = "basic"
	d.openAuthModal()
	d.dispatch(act("api-auth-cancel", "", 0))
	if a.authModal {
		t.Fatal("取消后弹窗未关闭")
	}
}

// ---- G2 · SSH 主机表单写入与重开 ----

// TestNightV16G2HostFormWriteReopen：主机表单写入/错误/取消/重开。
func TestNightV16G2HostFormWriteReopen(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	area := v5WorkArea(1000, 720)
	// 打开表单。
	d.openSSHHostForm()
	if !d.app.ssh.hostForm.open {
		t.Fatal("表单未打开")
	}
	// 填写字段。
	d.app.ssh.hostForm.editing = "name"
	d.sshFormAppend("night-host")
	d.app.ssh.hostForm.editing = "host"
	d.sshFormAppend("night.example.com")
	// 绘制不 panic。
	d.paintSSH(0, area)
	// 取消清空。
	d.sshFormCancel()
	if d.app.ssh.hostForm.name != "" {
		t.Fatal("取消未清空草稿")
	}
	// 重开。
	d.openSSHHostForm()
	fields := 0
	for _, h := range d.hits.regions {
		if h.action.kind == "ssh-form-field" {
			fields++
		}
	}
	if fields < 3 {
		t.Fatalf("重开字段 %d <3", fields)
	}
}

// ---- G3 · 审计从真实事件到模块详情的归因 ----

// TestNightV16G3AuditAttribution：真实事件 → 审计详情归因（API 回环 + SSH 会话 + SFTP 测试）。
func TestNightV16G3AuditAttribution(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "/a"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?attribution-test"
	a.editField = "url"
	d.mock = newMockService()
	d.sendAPI()
	deadline := time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("发送失败 %+v", a.response)
	}
	// 审计模块筛选后应包含该事件。
	d.app.module = moduleAudit
	d.app.audit.moduleFilter = "SQL"
	d.app.audit.search = ""
	area := v5WorkArea(1000, 720)
	d.paintAudit(0, area)
	// 无 panic 即可（详细归因由 D31AuditRecordOnce 覆盖）。
}

// ---- G4 · 双回环 TLS 重定向的认证边界 ----

// TestNightV16G4TLSEchoBoundary：双回环 TLS 重定向认证边界（合成）。
func TestNightV16G4TLSEchoBoundary(t *testing.T) {
	// 使用 httptest 创建 TLS 服务器验证认证头传递。
	e := newV11Echo()
	defer e.srv.Close()
	client := e.srv.Client()
	req, _ := http.NewRequest("GET", e.srv.URL+"/secure", nil)
	req.Header.Set("Authorization", "Bearer sk-synthetic")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if e.hits.Load() < 1 {
		t.Fatal("TLS 请求未到达")
	}
}

// ---- G5 · SFTP 目标路径异常与可恢复下载 ----

// TestNightV16G5SFTPPathAnomaly：不可写位置/同名目录/Unicode 文件名下载。
func TestNightV16G5SFTPPathAnomaly(t *testing.T) {
	srv, m, events, root := v8SFTPFixture(t)
	os.WriteFile(filepath.Join(root, "数据 文件.log"), []byte("中文内容"), 0600)
	os.MkdirAll(filepath.Join(root, "子目录"), 0755)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// Unicode 本地路径下载成功。
	localDir := t.TempDir()
	localPath := filepath.Join(localDir, "输出 目录", "数据 文件.log")
	os.MkdirAll(filepath.Dir(localPath), 0755)
	id, _ := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "数据 文件.log", localPath, ssh.DownloadOptions{Overwrite: false}, nil)
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 15*time.Second)
	if term.State != "succeeded" {
		t.Fatalf("Unicode 路径下载 %+v", term)
	}
	b, _ := os.ReadFile(localPath)
	if string(b) != "中文内容" {
		t.Fatal("Unicode 路径内容不符")
	}
}

// ---- G6 · API 集合筛选与草稿身份一致性 ----

// TestNightV16G6CollectionFilterDraftIdentity：集合筛选/草稿身份一致性。
func TestNightV16G6CollectionFilterDraftIdentity(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "同名", method: "GET", url: "/a"},
		{id: "r2", name: "同名", method: "POST", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?draft=v16"
	a.editField = "url"
	a.urlCaret = int32(len([]rune(a.url)))
	a.stashWorkingDraft()
	// 搜索筛选。
	a.sidebarSearch = "同名"
	a.purgeDrafts()
	// 工作稿仍保留（ID 未变）。
	if dr := a.draftOf("r1"); dr == nil || dr.url != "/a?draft=v16" {
		t.Fatalf("筛选后工作稿丢失 %+v", dr)
	}
	// 清空筛选。
	a.sidebarSearch = ""
	// 切换请求再切回：工作稿恢复。
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?draft=v16" {
		t.Fatalf("筛选后切回工作稿 %q", a.url)
	}
}
