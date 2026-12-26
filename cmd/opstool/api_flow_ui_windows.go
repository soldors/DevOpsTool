package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func (d *nativeWindow) currentAPISession() (*apiSession, *url.URL, error) {
	a := &d.app.api
	k, u, err := apiFlowURL(a.snapshotAPIRequest(), a.flowEnvironment())
	if err != nil {
		return nil, nil, err
	}
	return a.sessionFor(k), u, nil
}
func (d *nativeWindow) apiSessionMenu(kind string) []toolPopupItem {
	a := &d.app.api
	if kind == "api-uploads" {
		files := a.fileDrafts[a.fileDraftKey()]
		items := []toolPopupItem{{title: "添加文件…", sub: "可重复添加，文本字段每行 key=value", value: "attach", disabled: len(files) >= 32},
			{title: "清空附件", value: "clear-files", disabled: len(files) == 0}}
		start := min(a.flowPage*6, max(0, (len(files)-1)/6)*6)
		for i, f := range files {
			if i < start || i >= start+6 {
				continue
			}
			items = append(items, toolPopupItem{title: filepath.Base(f.Path), sub: f.Field + " · 点击移除", value: "remove:" + itoa(i)})
		}
		if len(files) > 6 {
			items = append(items, toolPopupItem{title: "下一页", sub: fmt.Sprintf("%d / %d", start/6+1, (len(files)+5)/6), value: "next-files"})
		}
		return items
	}
	session, u, e := d.currentAPISession()
	if e != nil {
		return []toolPopupItem{{title: e.Error(), disabled: true}}
	}
	cookies := session.jar.Cookies(u)
	items := []toolPopupItem{
		{title: "自动保持 Cookie", sub: u.Host, checked: !session.disabled, value: "toggle-cookies"},
		{title: "新增或修改 Cookie…", sub: "仅本次会话有效", value: "cookie-edit"},
		{title: "清空站点 Cookie", value: "clear-cookies"},
		{title: "清空提取值", sub: firstNonEmptyString(apiSessionNames(session), "暂无会话变量"), value: "clear-vars"},
	}
	start := min(a.flowPage*6, max(0, (len(cookies)-1)/6)*6)
	for i, c := range cookies {
		if i < start || i >= start+6 {
			continue
		}
		items = append(items, toolPopupItem{title: c.Name, sub: "值已隐藏 · 点击删除", value: "delete-cookie:" + c.Name})
	}
	if len(cookies) > 6 {
		items = append(items, toolPopupItem{title: "下一页", sub: fmt.Sprintf("%d / %d", start/6+1, (len(cookies)+5)/6), value: "next-cookies"})
	}
	return items
}
func (d *nativeWindow) apiFlowAction(op string) {
	a := &d.app.api
	if a.pending || a.batch.active {
		return
	}
	id := a.fileDraftKey()
	prompt := func(title, hint, initial string, apply func(string) error) {
		d.showModal(modalInput, title, hint, initial, "", false, "", "", "确定", func(value string, _ bool) {
			if a.fileDraftKey() != id || a.pending {
				return
			}
			if err := apply(strings.TrimSpace(value)); err != nil {
				d.setToast(err.Error())
			}
			d.invalidate()
		})
	}
	defer d.invalidate()
	switch op {
	case "api-report", "api-sql-window", "api-ssh-link":
		a.diagPage = 0
		if op == "api-sql-window" {
			if a.response == nil {
				return
			}
			a.diagWindow = a.response.window
		}
		d.openToolPopup(op, a.curlAnchor)
	case "next-files":
		a.flowPage = (a.flowPage + 1) % max(1, (len(a.fileDrafts[id])+5)/6)
		d.openToolPopup("api-uploads", a.curlAnchor)
	case "next-cookies":
		if session, u, e := d.currentAPISession(); e == nil {
			a.flowPage = (a.flowPage + 1) % max(1, (len(session.jar.Cookies(u))+5)/6)
			d.openToolPopup("api-cookies", a.curlAnchor)
		}
	case "api-cookies", "api-uploads":
		a.flowPage = 0
		d.openToolPopup(op, a.curlAnchor)
	case "collection":
		d.importAPICollection()
	case "extract":
		prompt("提取响应变量", "token=$.data.token;id=$.id;trace=header:X-Trace;sid=xml://SessionId", a.flow.Extract, func(v string) error {
			if _, e := apiRules(v); e != nil {
				return e
			}
			a.flow.Extract = v
			d.setToast("规则已更新，发送成功后可用 {{变量名}} 引用")
			return nil
		})
	case "token":
		prompt("关联 Bearer Token", "填写提取的变量名，例如 token。留空取消关联。", a.flow.Bearer, func(v string) error {
			if v != "" && !apiVarKey.MatchString(v) {
				return errors.New("请填写变量名，不含花括号")
			}
			if v != "" && isProtectedAuthStyle(a.authStyle) {
				return errors.New("请先切换为无认证")
			}
			a.flow.Bearer = v
			return nil
		})
	case "download":
		if d.live == nil || !a.liveMode {
			d.setToast("请在真实工作区下载")
			return
		}
		if strings.TrimSpace(a.url) == "" {
			d.setToast("请先填写请求地址")
			return
		}
		if a.method != "GET" && a.method != "HEAD" && !d.confirmAction("发送并下载", "将发送一次 "+a.method+" 请求，可能修改服务端数据。确认继续？", "继续") {
			return
		}
		path := d.saveAnyFileDialog("发送并下载响应（请选择新文件名）", "response.bin")
		if path == "" {
			return
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			d.setToast("请选择不存在的文件，未发送请求")
			return
		}
		a.downloadNext = path
		d.sendAPI()
		a.downloadNext = ""
	case "attach":
		if a.method == "GET" || a.method == "HEAD" {
			d.setToast("请先选择 POST、PUT 等支持正文的方法")
			return
		}
		if strings.TrimSpace(a.body) != "" && a.bodyType != apiBodyMultipart {
			d.setToast("请先将请求体切换为 multipart 并检查文本字段")
			return
		}
		scope, _, err := apiFlowURL(a.snapshotAPIRequest(), a.flowEnvironment())
		if err != nil {
			d.setToast(err.Error())
			return
		}
		if len(a.fileDrafts[id]) > 0 && a.fileScopes[id] != scope {
			d.setToast("目标已改变，请先清空附件")
			return
		}
		path, ok := pickLocalUploadFile(d.fileDialogOwner(), "选择上传文件")
		if !ok {
			return
		}
		prompt("上传字段名", filepath.Base(path)+" · 仅附加到当前请求，不保存文件路径", "file", func(v string) error {
			if v == "" || strings.ContainsAny(v, "\r\n") {
				return errors.New("请填写有效字段名")
			}
			if a.fileDrafts == nil {
				a.fileDrafts = map[string][]apiFile{}
			}
			if a.fileScopes == nil {
				a.fileScopes = map[string]apiSessionKey{}
			}
			a.fileScopes[id] = scope
			a.fileDrafts[id] = append(a.fileDrafts[id], apiFile{Field: v, Path: path})
			a.bodyType = apiBodyMultipart
			d.setToast("已添加 " + filepath.Base(path) + "，可继续添加或发送")
			return nil
		})
	case "clear-files":
		delete(a.fileScopes, id)
		delete(a.fileDrafts, id)
	default:
		if index, ok := strings.CutPrefix(op, "remove:"); ok {
			files := a.fileDrafts[id]
			i := atoiSafe(index)
			if i >= 0 && i < len(files) {
				a.fileDrafts[id] = append(files[:i], files[i+1:]...)
			}
			return
		}
		s, u, e := d.currentAPISession()
		if e != nil {
			d.setToast(e.Error())
			return
		}
		switch op {
		case "toggle-cookies":
			s.disabled = !s.disabled
		case "clear-cookies":
			s.jar = newAPIJar()
		case "clear-vars":
			clear(s.vars)
		case "cookie-edit":
			prompt("设置站点 Cookie", "填写 name=value，仅发送到 "+u.Host, "", func(v string) error {
				name, value, ok := strings.Cut(v, "=")
				c := &http.Cookie{Name: strings.TrimSpace(name), Value: value, Path: "/", Secure: u.Scheme == "https"}
				if !ok || c.Valid() != nil {
					return errors.New("Cookie 名称或值无效")
				}
				deleteAPICookie(s, u, c.Name)
				s.jar.SetCookies(u, []*http.Cookie{c})
				s.disabled = false
				return nil
			})
		default:
			if name, ok := strings.CutPrefix(op, "delete-cookie:"); ok {
				deleteAPICookie(s, u, name)
			}
		}
	}
}

func deleteAPICookie(s *apiSession, u *url.URL, name string) {
	// CookieJar 只公开匹配当前地址的值，按该地址所有可能匹配的路径删除同名项。
	for n := len(u.Path); n > 0; n-- {
		if n == len(u.Path) || u.Path[n-1] == '/' || u.Path[n] == '/' {
			s.jar.SetCookies(u, []*http.Cookie{{Name: name, Path: u.Path[:n], MaxAge: -1}})
		}
	}
	s.jar.SetCookies(u, []*http.Cookie{{Name: name, Path: "/", MaxAge: -1}})
}
func (d *nativeWindow) importAPICollection() {
	a := &d.app.api
	if a.pending || a.batch.active {
		return
	}
	path, ok := pickLocalUploadFile(d.fileDialogOwner(), "导入 Postman / OpenAPI / Swagger 集合（JSON）")
	if !ok {
		return
	}
	f, e := os.Open(path)
	if e != nil {
		d.setToast("集合文件无法打开")
		return
	}
	data, e := io.ReadAll(io.LimitReader(f, apicfg.MaxImportBytes+1))
	f.Close()
	if e != nil {
		d.setToast("读取集合失败")
		return
	}
	plan, e := apicfg.ImportDocument(data)
	if e != nil {
		d.setToast(e.Error())
		return
	}
	hint := fmt.Sprintf("%d 个请求 · 请检查正文和 URL 中的敏感内容，导入后不会自动发送", len(plan.Requests))
	if len(plan.Warnings) > 0 {
		hint = fmt.Sprintf("%d 个请求 · %s", len(plan.Requests), strings.Join(plan.Warnings, "，"))
	}
	d.showModal(modalInput, "导入集合 · 确认名称", hint, plan.Name, "", false, "", "", "导入", func(v string, _ bool) {
		plan.Name = strings.TrimSpace(v)
		if plan.Name == "" || a.pending || a.batch.active {
			return
		}
		if err := d.applyAPIImport(plan); err != nil {
			d.setToast(err.Error())
			return
		}
		d.setToast(fmt.Sprintf("已导入 %d 个请求", len(plan.Requests)))
		d.invalidate()
	})
}
func (d *nativeWindow) applyAPIImport(plan apicfg.ImportPlan) error {
	a := &d.app.api
	if len(plan.Requests) == 0 {
		return errors.New("没有请求")
	}
	for _, c := range a.collections {
		if strings.EqualFold(c.name, plan.Name) {
			return errors.New("同名集合已存在")
		}
	}
	id := core.NewID("coll")
	reqs := plan.Requests
	if a.liveMode {
		if d.live == nil || d.live.api == nil {
			return errors.New("工作区不可用")
		}
		coll, items, e := d.live.api.store.ImportCollection(plan)
		if e != nil {
			return e
		}
		id, reqs = coll.ID, items
	}
	c := apiCollection{id: id, name: plan.Name}
	for _, r := range reqs {
		if r.ID == "" {
			r.ID = core.NewID("reqcfg")
		}
		c.reqs = append(c.reqs, apiSpecFromConfig(r))
	}
	a.collections = append(a.collections, c)
	d.setAPISearch("")
	d.selectAPIRequest(id, c.reqs[0].id)
	return nil
}

func (a *apiState) moveOrphanFiles(id string) {
	a.moveDraftFiles("", id)
}
func (a *apiState) moveDraftFiles(from, id string) {
	if files := a.fileDrafts[from]; len(files) > 0 {
		a.fileDrafts[id] = files
		if a.fileScopes != nil {
			a.fileScopes[id] = a.fileScopes[from]
			delete(a.fileScopes, from)
		}
		delete(a.fileDrafts, from)
	}
}
