package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
	"opstool/internal/adapters/tracer"
)

// OCI discovery is a point-in-time desktop inventory, never a SQL session.
type ociClient struct {
	name, arch, account, path string
	pid                       uint32
	created                   windows.Filetime
}

func (c ociClient) label() string { return fmt.Sprintf("%s · PID %d", c.name, c.pid) }

type ociInventory struct {
	generation    uint64
	cancel        context.CancelFunc
	loading, self bool
	rows          []ociClient
	selected      ociClient
}

func scanOCIClients(ctx context.Context, policy localOraclePolicy) ([]ociClient, error) {
	if policy.Disabled {
		return nil, nil
	}
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return nil, err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return nil, err
	}
	account, domain, _, lookupErr := user.User.Sid.LookupAccount("")
	if lookupErr != nil {
		account = user.User.Sid.String()
	} else if domain != "" {
		account = domain + "\\" + account
	}
	selfPID := windows.GetCurrentProcessId()
	var session uint32
	if err = windows.ProcessIdToSessionId(selfPID, &session); err != nil {
		return nil, err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var clients []ociClient
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var sid uint32
		if entry.ProcessID == 0 || entry.ProcessID == selfPID || windows.ProcessIdToSessionId(entry.ProcessID, &sid) != nil || sid != session {
			continue
		}
		if !policy.allows(windows.UTF16ToString(entry.ExeFile[:])) {
			continue
		}
		if c, ok := inspectOCI(entry.ProcessID, user.User.Sid); ok && policy.allows(c.name) {
			c.account = account
			clients = append(clients, c)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	slices.SortFunc(clients, func(a, b ociClient) int { return strings.Compare(a.label(), b.label()) })
	return clients, nil
}

func inspectOCI(pid uint32, owner *windows.SID) (ociClient, bool) {
	var empty ociClient
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return empty, false
	}
	defer windows.CloseHandle(p)
	var token windows.Token
	if windows.OpenProcessToken(p, windows.TOKEN_QUERY, &token) != nil {
		return empty, false
	}
	defer token.Close()
	who, err := token.GetTokenUser()
	if err != nil || !owner.Equals(who.User.Sid) {
		return empty, false
	}
	c := ociClient{pid: pid}
	var exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(p, &c.created, &exit, &kernel, &user) != nil {
		return empty, false
	}
	modules, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE|windows.TH32CS_SNAPMODULE32, pid)
	if err != nil {
		return empty, false
	}
	defer windows.CloseHandle(modules)
	var m windows.ModuleEntry32
	m.Size = uint32(unsafe.Sizeof(m))
	for err = windows.Module32First(modules, &m); err == nil; err = windows.Module32Next(modules, &m) {
		name := windows.UTF16ToString(m.Module[:])
		if c.name == "" {
			c.name = name
		}
		if strings.EqualFold(name, "oci.dll") {
			var wow bool
			c.arch = "未知位数"
			if windows.IsWow64Process(p, &wow) == nil {
				if wow || runtime.GOARCH == "386" {
					c.arch = "32 位"
				} else {
					c.arch = "64 位"
				}
			}
			path := make([]uint16, 32768)
			size := uint32(len(path))
			if windows.QueryFullProcessImageName(p, 0, &path[0], &size) == nil {
				c.path = windows.UTF16ToString(path[:size])
			}
			return c, true
		}
	}
	return empty, false
}

func (d *nativeWindow) refreshOCIClients() {
	st := &d.app.tracer
	policy, generation := d.app.settings.LocalOracle, st.oci.generation
	if policy.Disabled || st.oci.loading || d.hwnd == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.oci.cancel = cancel
	st.oci.loading = true
	d.invalidate()
	go func() {
		defer cancel()
		rows, err := scanOCIClients(ctx, policy)
		d.postToUI(func() {
			if st.oci.generation != generation {
				return
			}
			st.oci.cancel = nil
			st.oci.loading = false
			if err == nil {
				st.oci.update(rows)
			} else if d.app.module == moduleTrace {
				d.setToast("无法读取当前用户的进程列表")
			}
			d.invalidate()
		})
	}()
}

func (o *ociInventory) update(rows []ociClient) {
	o.rows = rows
	if !slices.Contains(rows, o.selected) {
		o.selected = ociClient{}
	}
}

func (o *ociInventory) clearSelection() {
	o.selected = ociClient{}
	o.self = false
}

func (c ociClient) alive() bool {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, c.pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var created, exit, kernel, user windows.Filetime
	return windows.GetProcessTimes(p, &created, &exit, &kernel, &user) == nil && created == c.created && exit == (windows.Filetime{})
}

// OCI inventory identifies the process. SQL comes from an authorized Oracle session view.
func (d *nativeWindow) openOCIClient(c ociClient) {
	var choices []explorerMenuEntry
	for _, t := range d.tracerTargets() {
		if t.engine == tracer.EngineOracle {
			choices = append(choices, explorerMenuEntry{kind: t.assetID, label: t.name, shortcut: t.host})
		}
	}
	switch len(choices) {
	case 0:
		d.setToast("追踪该进程需要先添加可读取 Oracle 会话的连接")
	case 1:
		d.startOCIClient(c, choices[0].kind)
	default:
		x, y := d.windowHover.x, d.windowHover.y
		if d.hwnd != 0 {
			pt := wapi.POINT{X: x, Y: y}
			wapi.ClientToScreen(d.hwnd, &pt)
			x, y = pt.X, pt.Y
		}
		d.openTitledContextMenu("选择进程使用的 Oracle 连接", choices, x, y, func(id string) { d.startOCIClient(c, id) })
	}
}

func (d *nativeWindow) startOCIClient(c ociClient, id string) {
	st := &d.app.tracer
	if !d.app.settings.LocalOracle.allows(c.name) {
		return
	}
	if !c.alive() {
		d.setToast("客户端已退出或不可访问，请刷新")
		d.refreshOCIClients()
		return
	}
	t, ok := d.tracerTargetByID(id)
	if !ok || t.engine != tracer.EngineOracle {
		return
	}
	m := currentOracleMachine()
	if m.host == "" && len(m.ips) == 0 {
		d.setToast("无法识别本机")
		return
	}
	s := d.tracerOpenTab(id, tracer.FilterSpec{}, false)
	if s == nil {
		return
	}
	s.machine = &m
	s.client = c
	s.mode = tracer.ModeSessionV
	s.connName = tracerTabTitle(st.sessions[:len(st.sessions)-1], c.label()+" · "+t.name)
	st.machine = m
	st.advancedOpen = false
	st.follow = true
	d.tracerFilterChanged()
	d.tracerStart(s)
}

func (d *nativeWindow) tracerTargetDoubleClick(x, y int32) bool {
	if d.modal.open || d.confirm.open || d.app.tracer.sidebarTab != 0 {
		return false
	}
	h, ok := d.hits.at(x, y)
	if !ok {
		return false
	}
	a := h.action
	switch a.kind {
	case "tracer-target":
		return d.tracerDispatch(act("tracer-target-open", a.a, a.n))
	case "tracer-net-entry":
		d.openTracerNetConfig(a.a, "")
		return true
	case "tracer-client":
		if !d.tracerDispatch(a) {
			return false
		}
		o := d.app.tracer.oci
		if o.self {
			d.requestLocalOracle()
		} else if o.selected.pid != 0 {
			d.requestLocalOCIClient(o.selected)
		}
		return true
	}
	return false
}
