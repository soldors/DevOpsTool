package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

func TestSSHGroupFlatAndEmpty(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.liveDataDir = t.TempDir()
	s := &d.app.ssh
	s.hosts = []sshHost{{id: "a", name: "a"}}
	s.sidebar.CollapsedGroups = []string{""}
	paint := func() {
		d.hits.reset()
		d.paintSSHHosts(0, box(0, 0, 268, 610))
	}
	paint()
	if top, _, ok := s.sshHostRowOffset(0); !ok || top != 0 || len(nightHits(d)["ssh-group"]) != 0 || sshP2HostHitCount(d) != 1 {
		t.Fatal("flat sidebar must ignore stale collapse")
	}
	d.dispatch(act("ssh-host-new", "", 0))
	if items := d.explorerMenu.items; len(items) != 2 || items[0].kind != "new" || items[1].kind != "new-group" {
		t.Fatalf("new menu: %+v", items)
	}
	d.explorerMenuDispatch(0)
	d.drainPending()
	if !s.hostForm.open {
		t.Fatal("new host not opened")
	}
	s.hostForm = sshHostForm{}
	if !d.changeSSHGroup("", " A ") || d.changeSSHGroup("", "A") || d.changeSSHGroup("", "未分组") || !d.sshRenameGroup("A", "B") {
		t.Fatal("empty group validation")
	}
	s.sidebar.sshSidebarData = sshSidebarData{}
	d.loadSSHSidebar()
	paint()
	if len(nightHits(d)["ssh-group"]) != 2 || !slices.Contains(d.sshHostGroupOptions(), "B") {
		t.Fatal("empty group lost on reload")
	}
	s.hostFilter = "a"
	paint()
	if len(nightHits(d)["ssh-group"]) != 1 || sshP2HostHitCount(d) != 1 {
		t.Fatal("search must hide empty groups and expand matches")
	}
	s.hostFilter = ""
	if !d.changeSSHGroup("B", "") {
		t.Fatal("cannot delete empty group")
	}
	paint()
	if len(nightHits(d)["ssh-group"]) != 0 || sshP2HostHitCount(d) != 1 {
		t.Fatal("did not return to flat mode")
	}
}

func TestSSHGroupMoveAndDelete(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.liveDataDir = t.TempDir()
	s := &d.app.ssh
	s.hosts = []sshHost{{id: "h", name: "host", host: "db", port: "22", user: "ops", Group: "old", env: envProd, credRef: "cred://ssh/h", JumpHostID: "b"}, {id: "b", name: "b", Group: "new"}}
	want := sshHostRecords(s.hosts)
	for i := range want {
		want[i].Group = ""
	}
	d.sshSetGroupCollapsed("new", true)
	_, items := d.sshHostMenu(&s.hosts[0])
	idx := slices.IndexFunc(items, func(e explorerMenuEntry) bool { return e.kind == "move-group" })
	if idx < 0 || len(items[idx].children) < 2 {
		t.Fatal("missing group submenu")
	}
	d.handleSSHHostMenu("h", items[idx].children[1].kind)
	if s.hosts[0].Group != "new" || s.sshGroupCollapsed("new") || !slices.Contains(s.sshGroupNames(), "old") {
		t.Fatal("move lost group or hid destination")
	}
	if d.sshRenameGroup("new", "old") {
		t.Fatal("merged duplicate groups")
	}
	d.handleSSHGroupMenu("new", "delete-group")
	if d.confirm.onOK == nil || s.hosts[0].Group != "new" {
		t.Fatal("missing confirmation")
	}
	d.confirm.onOK()
	d.loadLiveSSHHosts(d.liveDataDir)
	d.loadSSHSidebar()
	if !slices.Equal(sshHostRecords(s.hosts), want) || !slices.Equal(s.sshGroupNames(), []string{"old"}) {
		t.Fatalf("unexpected hosts/groups: %+v %v", s.hosts, s.sshGroupNames())
	}
	if !d.moveSSHHostToGroup("h", "lab", true) || s.hosts[0].Group != "lab" {
		t.Fatal("create and move")
	}
}

func TestSSHGroupRollback(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.liveDataDir = t.TempDir()
	s := &d.app.ssh
	s.hosts = []sshHost{{id: "h", Group: "old"}}
	if err := os.Mkdir(filepath.Join(d.liveDataDir, "ssh_hosts.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if d.sshRenameGroup("old", "new") {
		t.Fatal("unexpected success")
	}
	d.loadSSHSidebar()
	if s.hosts[0].Group != "old" || !slices.Equal(s.sshGroupNames(), []string{"old"}) {
		t.Fatal("failed write changed group")
	}
}

func TestSSHGroupNativeMenuFlow(t *testing.T) {
	d, sess := sshViewportNativeWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.liveDataDir = t.TempDir()
	t.Cleanup(func() { d.closeMenuPopup(); d.closeModal(); pumpMessages() })
	paint := func() { d.hits.reset(); d.paintSSHHosts(0, box(0, 0, 268, 610)) }
	paint()
	d.dispatch(sshSidebarTestHit(t, d, "ssh-host-new", "").action)
	d.explorerMenuDispatch(1)
	d.drainPending()
	if d.modal.edit == 0 {
		t.Fatal("missing name input")
	}
	d.modalAccept()
	if !d.modal.open || d.modal.inlineErr == "" {
		t.Fatal("blank name accepted")
	}
	wapi.SendMessageW(d.modal.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("运维"))))
	d.modalAccept()
	if d.modal.open {
		t.Fatal("group not saved")
	}
	paint()
	d.dispatch(sshSidebarTestHit(t, d, "ssh-host-more", sess.hostID).action)
	i := slices.IndexFunc(d.explorerMenu.items, func(e explorerMenuEntry) bool { return e.kind == "move-group" })
	d.explorerMenuDispatch(i)
	if len(d.explorerMenu.subItems) == 0 || d.explorerMenu.subItems[0].label != "运维" {
		t.Fatal("missing move destination")
	}
	d.explorerSubChoose(0)
	d.drainPending()
	if d.sshHostByID(sess.hostID).Group != "运维" || d.app.ssh.activeSession() != sess {
		t.Fatal("move failed or session replaced")
	}
}
