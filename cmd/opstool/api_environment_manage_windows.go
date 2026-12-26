package main

import (
	"errors"
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"strings"
)

func environmentView(e apicfg.Environment) apiEnvironment {
	out := apiEnvironment{id: e.ID, name: e.Name}
	for _, v := range e.Variables {
		val := v.Value
		if v.Secret {
			val = ""
		}
		out.vars = append(out.vars, apiVar{key: v.Key, value: val, secret: v.Secret, credRef: string(v.CredentialRef)})
	}
	return out
}

func (d *nativeWindow) changeEnvironment(id, op string, index int, input string) error {
	a := &d.app.api
	if a.pending || a.batch.active {
		return errors.New("请求进行中，请稍后管理环境")
	}
	if a.unavailable != "" {
		return errors.New(a.unavailable)
	}
	var store *apicfg.Store
	if a.liveMode {
		if d.live == nil || d.live.api == nil || d.live.api.store == nil {
			return errors.New("环境存储不可用")
		}
		store = d.live.api.store
		if len(store.PendingLegacySecrets()) > 0 {
			return errors.New("请先迁移旧版受保护变量")
		}
	}
	pos := a.findEnvIndex(id)
	e := apicfg.Environment{ID: id}
	if op == "new" {
		e.ID = core.NewID("env")
	} else {
		if pos < 0 || id != a.activeEnvironmentID() {
			return errors.New("环境已改变，请重新选择")
		}
		view := a.environments[pos]
		if store != nil {
			var ok bool
			e, ok = store.GetEnvironment(id)
			if !ok {
				return errors.New("环境已不存在")
			}
		} else {
			e.Name = view.name
			for _, v := range view.vars {
				e.Variables = append(e.Variables, apicfg.Variable{Key: v.key, Value: v.value, Secret: v.secret, CredentialRef: core.CredentialRef(v.credRef)})
			}
		}
		if op == "edit" || op == "remove" {
			if index < 0 || index >= len(e.Variables) || index >= len(view.vars) || e.Variables[index].Key != view.vars[index].key {
				return errors.New("变量已改变，请重新选择")
			}
			if e.Variables[index].Secret {
				return errors.New("受保护变量仅允许通过凭据管理修改")
			}
		}
	}
	switch op {
	case "delete":
		if store != nil {
			if err := store.DeleteEnvironment(id); err != nil {
				return err
			}
		}
		a.environments = append(a.environments[:pos], a.environments[pos+1:]...)
		a.activeEnv = -1
		a.envFirst = 0
		return nil
	case "new", "rename":
		e.Name = strings.TrimSpace(input)
		if e.Name == "" {
			return errors.New("环境名称不能为空")
		}
		for _, other := range a.environments {
			if other.id != e.ID && strings.EqualFold(e.Name, other.name) {
				return errors.New("环境名称重复")
			}
		}
	case "add", "edit":
		k, v, ok := strings.Cut(input, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.ContainsAny(k, "{}") || v == "" {
			return errors.New("请按 名称=值 填写公开变量")
		}
		for i, existing := range e.Variables {
			if existing.Key == k && (op == "add" || index != i) {
				return errors.New("变量名已存在")
			}
		}
		variable := apicfg.Variable{Key: k, Value: v}
		if op == "add" {
			e.Variables = append(e.Variables, variable)
		} else {
			e.Variables[index] = variable
		}
	case "remove":
		e.Variables = append(e.Variables[:index], e.Variables[index+1:]...)
	default:
		return errors.New("未知环境操作")
	}
	if store != nil {
		if err := store.SaveEnvironment(e); err != nil {
			return err
		}
	}
	if op == "new" {
		pos = len(a.environments)
		a.environments = append(a.environments, apiEnvironment{})
	}
	a.environments[pos] = environmentView(e)
	a.activeEnv = pos
	if op == "add" {
		a.envFirst = len(a.environments) + len(e.Variables)
	} else if op == "new" {
		a.envFirst = pos
	}
	return nil
}

func (d *nativeWindow) environmentDialog(op string, i int) {
	a := &d.app.api
	env := a.activeEnvironment()
	if op != "new" && env == nil {
		d.setToast("请先选择环境")
		return
	}
	id := a.activeEnvironmentID()
	apply := func(text string, _ bool) {
		if err := d.changeEnvironment(id, op, i, text); err != nil {
			d.setToast(err.Error())
		} else {
			d.setToast("环境配置已更新")
		}
		d.invalidate()
	}
	title, value, hint := "新建环境", "", "环境名称"
	switch op {
	case "delete":
		d.showConfirmWith("删除环境", "确认删除「"+env.name+"」和其中的变量配置？", "删除", func() { apply("", false) })
		return
	case "rename":
		title, value = "重命名环境", env.name
	case "add", "edit", "remove":
		title, hint = "添加公开变量", "名称=值，例如 base_url=https://example.org。公开变量明文保存，请勿填写密钥。"
		if op != "add" {
			if i < 0 || i >= len(env.vars) || env.vars[i].secret {
				return
			}
			v := env.vars[i]
			if op == "remove" {
				d.showConfirmWith("删除变量", "从「"+env.name+"」删除 "+v.key+"？", "删除", func() { apply("", false) })
				return
			}
			title, value = "编辑公开变量", v.key+"="+v.value
		}
	}
	d.showModal(modalInput, title, hint, value, "", false, "", "", "保存", apply)
}

func (d *nativeWindow) paintAPIEnvTab(dc uintptr, r wapi.RECT, pal v4Palette) {
	a, p, px := &d.app.api, d.painter, d.px
	env := a.activeEnvironment()
	y, h := r.Top, px(28)
	btn := func(b wapi.RECT, name, op string, i int) {
		d.toolbarAction(dc, b, name, true, d.hoverIn(b))
		d.hits.addFocus(b, act("api-env-edit", op, i), name)
	}
	w := (r.Right - r.Left) / 4

	if env != nil {
		p.textLeft(dc, box(r.Left, y, w, h), p.bodyStrong, pal.Text, env.name)
		btn(box(r.Left+w, y, w, h), "批量编辑…", "bulk", 0)
		btn(box(r.Left+2*w, y, w, h), "重命名", "rename", 0)
		btn(box(r.Left+3*w, y, w, h), "删除环境", "delete", 0)
	}
	y += h + px(4)
	p.hLine(dc, r.Left, y, r.Right-r.Left, pal.Border)
	order := a.apiEnvFiltered()
	var vars []int
	if env != nil {
		q := lowerTrim(a.sidebarSearch)
		for i, v := range env.vars {
			if q == "" || sidebarFilterContains(lowerTrim(env.name+" "+v.key), q) {
				vars = append(vars, i)
			}
		}
	}
	total := len(order) + len(vars)
	if env != nil {
		total++
	}
	a.envFirst = max(0, min(a.envFirst, total-max(1, int((r.Bottom-y)/h))))
	if total == 0 {
		p.textLeft(dc, box(r.Left, y, r.Right-r.Left, h), p.status, pal.Text3, "暂无匹配的环境或变量")
	}
	for n := a.envFirst; n < total && y+h <= r.Bottom; n++ {
		row := box(r.Left, y, r.Right-r.Left, h)
		if n < len(order) {
			i := order[n]
			entry := a.environments[i]
			if i == a.activeEnv {
				aaFillRoundRect(dc, p, row, px(6), pal.AccentSoft)
			} else if d.hoverIn(row) {
				aaFillRoundRect(dc, p, row, px(6), pal.Surface3)
			}
			v4DatabaseIcon(dc, box(r.Left+px(6), y+px(7), px(13), px(13)), pal.Text3)
			p.textLeft(dc, box(r.Left+px(24), y, r.Right-r.Left-px(60), h), p.body, pal.Text, entry.name)
			v4CountPillAt(d, dc, row, y+px(6), int64(len(entry.vars)), pal)
			d.hits.addFocus(row, act("api-env-pick", "", i), "切换环境 "+entry.name)
		} else {
			if n == len(order) {
				p.hLine(dc, r.Left, y, r.Right-r.Left, pal.Border)
				p.textLeft(dc, box(r.Left+px(4), y, r.Right-r.Left-px(78), h), p.bodyStrong, pal.Text, env.name+" · 变量")
				btn(box(r.Right-px(74), y, px(74), h), "+ 变量", "add", 0)
				y += h
				continue
			}
			i := vars[n-len(order)-1]
			v := env.vars[i]
			keyW := (r.Right - r.Left - px(30)) * 2 / 5
			p.textLeft(dc, box(r.Left+px(4), y, keyW-px(6), h), p.code, pal.Text2, v.key)
			if v.secret {
				p.textLeft(dc, box(r.Left+keyW, y, r.Right-r.Left-keyW, h), p.status, pal.Orange, "•••• 受保护")
			} else {
				shown := v.value
				if shown == "" {
					shown = "待补值"
				}
				p.textLeft(dc, box(r.Left+keyW, y, r.Right-r.Left-keyW-px(32), h), p.code, pal.Text, shown)
				row.Right -= px(30)
				d.hits.addFocus(row, act("api-env-edit", "edit", i), "编辑公开变量 "+v.key)
				btn(box(row.Right, y, px(30), h), "删", "remove", i)
			}
		}
		y += h
	}
}
