package main

// api_auth_modal_windows.go：API 认证设置弹窗的共用业务助手。
// P30 起弹窗本体（布局、控件、消息与焦点）迁至 winui_api_auth_windows.go 的
// WinUI 视图；本文件仅保留样式表、注入提示与引用统计等跨视图共用实现。

import (
	"fmt"
	"strings"

	"opstool/internal/core"
)

const (
	apiAuthModalWidth  = 540
	apiAuthModalHeight = 440
	apiAuthHeaderH     = 60
	apiAuthFooterH     = 68
	apiAuthPadX        = 24
	apiAuthLabelCol    = 96
	apiAuthFieldH      = 34
	apiAuthFieldGap    = 4
	apiAuthListRowH    = 24
)

var apiAuthStyleOrder = []string{"none", "bearer", "basic", "apikey"}
var apiAuthStyleLabels = []string{"无认证", "Bearer", "Basic", "API Key"}

func apiAuthStyleIndex(style string) int {
	for i, s := range apiAuthStyleOrder {
		if s == style {
			return i
		}
	}
	return 0
}

func apiAuthStyleHint(style string) string {
	switch style {
	case "bearer":
		return "发送时自动注入请求头：Authorization: Bearer <Token>"
	case "basic":
		return "发送时自动注入请求头：Authorization: Basic <Base64(用户名:密码)>"
	case "apikey":
		return "发送时自动注入请求头：X-API-Key: <API Key>"
	default:
		return "当前请求不自动附加认证头；如已在「请求头」手动填写 Authorization，将按原样发送。"
	}
}

func (d *nativeWindow) apiAuthHasDeleter() bool {
	if d == nil || d.authProv == nil {
		return false
	}
	_, ok := d.authProv.(interface {
		Delete(core.CredentialRef) error
	})
	return ok
}

// apiAuthRefUsageCount 统计当前工作区里请求与受保护变量对该凭据的引用数。
func (d *nativeWindow) apiAuthRefUsageCount(ref string) int {
	if d == nil || d.app == nil || strings.TrimSpace(ref) == "" {
		return 0
	}
	n := 0
	for _, c := range d.app.api.collections {
		for _, req := range c.reqs {
			if req.credRef == ref {
				n++
			}
		}
	}
	for _, env := range d.app.api.environments {
		for _, v := range env.vars {
			if v.credRef == ref {
				n++
			}
		}
	}
	return n
}

// apiAuthDeleteConfirmHint 是首次点击删除后底部提示栏的文本。
func (d *nativeWindow) apiAuthDeleteConfirmHint(ref string) string {
	if usage := d.apiAuthRefUsageCount(ref); usage > 0 {
		return fmt.Sprintf("该凭据正被 %d 个请求/变量引用，再次点击「确认删除」将移除", usage)
	}
	return "再次点击「确认删除」移除该凭据，点击其他区域取消"
}

func (d *nativeWindow) apiAuthDraftMatchesSaved() bool {
	a := &d.app.api
	style := effectiveAuthDraftStyle(a)
	if !isProtectedAuthStyle(style) {
		return false
	}
	norm, msg := normalizeAPIAuthRef(a.authDraftRef)
	if msg != "" {
		return false
	}
	kind := string(authKindForStyle(style))
	for _, r := range a.authRefs {
		if r.ref == norm && r.kind == kind {
			return true
		}
	}
	return false
}

func (d *nativeWindow) apiAuthSecretCue(style string) string {
	if d.apiAuthDraftMatchesSaved() {
		return "留空沿用已保存凭据"
	}
	switch style {
	case "bearer":
		return "粘贴 Bearer Token"
	case "basic":
		return "输入登录密码"
	case "apikey":
		return "粘贴 API Key"
	}
	return "秘密值"
}
