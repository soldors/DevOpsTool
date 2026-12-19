package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func assetAPIInfo(c apiCollection) (string, string) {
	var origin string
	counts := map[string]int{}
	var order []string
	for _, r := range c.reqs {
		if origin == "" {
			if u, err := url.Parse(strings.TrimSpace(r.url)); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && !strings.ContainsAny(u.Host, "{}") {
				origin = u.Scheme + "://" + u.Host
			}
		}
		m := strings.ToUpper(r.method)
		switch m {
		case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		default:
			m = "其他"
		}
		if counts[m] == 0 {
			order = append(order, m)
		}
		counts[m]++
	}
	for i, m := range order {
		order[i] = fmt.Sprintf("%s ×%d", m, counts[m])
	}
	return origin, strings.Join(order, " · ")
}

func (d *nativeWindow) copyAssetAddress(id string) {
	a := d.app.assetFor(id)
	if a == nil {
		return
	}
	text := assetAddressText(*a)
	if text == "" {
		text = a.name + " · " + assetCardMeta(*a)
	}
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制：" + text)
	} else {
		d.setToast("无法写入剪贴板")
	}
	d.invalidate()
}

type assetProbe struct {
	testID   core.TestID
	identity string
	token    string
}

func (d *nativeWindow) assetTesting(id string) bool { _, ok := d.app.inventory.tests[id]; return ok }

func (d *nativeWindow) testAsset(id string) {
	a := d.app.assetFor(id)
	if a == nil || a.kind == moduleAPI || d.assetTesting(id) {
		return
	}
	inv := &d.app.inventory
	if inv.tests == nil {
		inv.tests = map[string]assetProbe{}
	}
	defer d.invalidate()
	if a.kind == moduleSQL {
		if d.live == nil || d.live.assets == nil || d.live.connections == nil {
			d.setToast("演示连接无法测试")
			return
		}
		rec, ok := d.live.assets.Get(core.AssetID(id))
		if !ok {
			return
		}
		target := rec.Target()
		tid, err := d.live.connections.Start(d.live.ctx, target)
		if err != nil {
			d.setToast("无法启动连接测试")
			return
		}
		inv.tests[id] = assetProbe{testID: tid, identity: targetIdentity(target)}
		return
	}
	b := d.sshLive
	host := d.sshHostByID(strings.TrimPrefix(id, "ssh:"))
	if b == nil || b.client == nil || host == nil {
		d.setToast("未配置可测试的 SSH 主机")
		return
	}
	h := *host
	port, err := strconv.Atoi(h.port)
	if err != nil || port < 1 || port > 65535 {
		d.setToast("主机端口无效")
		return
	}
	token := core.NewID("probe")
	inv.tests[id] = assetProbe{token: token}
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 8*time.Second)
		defer cancel()
		ctx, secrets, err := b.transferAuth(ctx, h)
		if err == nil {
			_, err = b.client.Ping(ctx, core.Target{Host: h.host, Port: port, ConnectUser: h.user}, secrets)
		}
		d.postToUI(func() {
			if inv.tests[id].token != token {
				return
			}
			delete(inv.tests, id)
			d.invalidate()
			if current := d.sshHostByID(h.id); current == nil || *current != h {
				return
			}
			if err != nil {
				delete(inv.sshOK, id)
				d.setToast("SSH 测试失败，请检查网络、主机指纹和认证配置")
				return
			}
			if inv.sshOK == nil {
				inv.sshOK = map[string]sshHost{}
			}
			inv.sshOK[id] = h
			d.setToast("SSH 连接成功")
		})
	}()
}

func (d *nativeWindow) finishAssetTest(ev core.Event) bool {
	if d.app == nil || ev.ID == "" {
		return false
	}
	for id, probe := range d.app.inventory.tests {
		if string(probe.testID) != ev.ID {
			continue
		}
		if !core.TestState(ev.State).Terminal() {
			return true
		}
		delete(d.app.inventory.tests, id)
		d.invalidate()
		if d.connectionIdentity(id) != probe.identity {
			return true
		}
		ok := ev.Err == nil && core.TestState(ev.State) == core.TestSucceeded
		if ev.Err == nil || ev.Err.Kind != core.ErrCanceled {
			d.markAssetHealth(id, probe.identity, ok)
		}
		if ok {
			d.setToast("数据库连接成功")
		} else {
			d.setToast("连接测试失败，请检查网络、凭据和权限")
		}
		return true
	}
	return false
}

func (d *nativeWindow) cloneAsset(id string) {
	a := d.app.assetFor(id)
	if a == nil {
		return
	}
	defer d.invalidate()
	base := a.name + " 副本"
	name := base
	used := map[string]bool{}
	for _, other := range d.app.assets {
		used[strings.ToLower(other.name)] = true
	}
	for n := 2; used[strings.ToLower(name)]; n++ {
		name = base + " " + itoa(n)
	}
	switch a.kind {
	case moduleSSH:
		if host := d.sshHostByID(strings.TrimPrefix(id, "ssh:")); host != nil {
			d.duplicateSSHHost(*host)
			d.refreshAssetsFromModules()
		}
		return
	case moduleSQL:
		if d.live == nil || d.live.assets == nil {
			copy := *a
			copy.name = name
			copy.id = string(core.NewAssetID())
			d.app.assets = append(d.app.assets, copy)
			break
		}
		rec, ok := d.live.assets.Get(core.AssetID(id))
		if !ok {
			return
		}
		rec.ID = core.NewAssetID()
		rec.Name = name
		var ref core.CredentialRef
		if rec.CredentialRef != "" {
			ref = core.CredentialRef(core.NewID("pg"))
			if d.live.creds == nil || d.live.creds.Copy(rec.CredentialRef, ref) != nil {
				d.setToast("无法复制凭据")
				return
			}
			rec.CredentialRef = ref
		}
		if err := d.live.assets.Save(rec); err != nil {
			if ref != "" {
				_ = d.live.creds.Delete(ref)
			}
			d.setToast("克隆连接失败")
			return
		}
		d.reloadLiveAssets()
	case moduleAPI:
		api := &d.app.api
		cid := strings.TrimPrefix(id, "api:")
		i := api.findCollectionIndex(cid)
		if i < 0 {
			return
		}
		copy := apiCollection{id: core.NewID("coll"), name: name}
		if api.liveMode {
			if d.live == nil || d.live.api == nil {
				return
			}
			store := d.live.api.store
			reqs := store.ListRequests(cid)
			if len(reqs) == 0 {
				if err := store.SaveCollection(apicfg.Collection{ID: copy.id, Name: name}); err != nil {
					d.setToast("克隆集合失败")
					return
				}
			} else {
				c, items, err := store.ImportCollection(apicfg.ImportPlan{Name: name, Requests: reqs})
				if err != nil {
					d.setToast("克隆集合失败，请检查请求名称和地址")
					return
				}
				copy.id = c.ID
				for _, r := range items {
					copy.reqs = append(copy.reqs, apiSpecFromConfig(r))
				}
			}
		} else {
			for _, r := range api.collections[i].reqs {
				r.id = core.NewID("reqcfg")
				r.headers = append([]apiHeader(nil), r.headers...)
				r.asserts = append([]apiAssert(nil), r.asserts...)
				copy.reqs = append(copy.reqs, r)
			}
		}
		api.collections = append(api.collections, copy)
		d.refreshAssetsFromModules()
	}
	d.setToast("已克隆：" + name)
}
