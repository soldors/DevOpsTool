package main

// V608 · 连接表单统一校验与口径（GLM 本线专用）。
//
// 卡片分页已由集成版提供（paint_grid? 见 ui_v5 assets：上一屏/下一屏资产，
// asset-page dispatch 已接线），本文件不重复实现。

import (
	"fmt"
	"strconv"
	"strings"

	"opstool/internal/core"
)

// connDialogValidate 连接表单统一反馈（G362）：必填/端口/驱动/凭据引用。
// live 路径已由 assets.Validate 兜底；本函数供 Demo 保存路径接线（Codex）与直测。
func connDialogValidate(c *connDialogState) string {
	if strings.TrimSpace(c.name) == "" {
		return "请填写连接名称"
	}
	if strings.TrimSpace(c.host) == "" {
		return "请填写主机地址"
	}
	if strings.ContainsAny(c.host, ",@/\\ \t\r\n") {
		return "主机地址含非法字符"
	}
	port := strings.TrimSpace(c.port)
	if port == "" {
		return "请填写端口"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "端口必须在 1-65535 之间"
	}
	if connDriverOptionFor(c.driver).Driver == core.DriverOracle && strings.TrimSpace(c.db) == "" {
		return "请填写 Oracle 服务名或 SID"
	}
	if !c.live && strings.TrimSpace(c.cred) == "" {
		return "请填写凭据引用"
	}
	switch c.tlsMode {
	case "", "disable", "prefer", "require", "verify-full":
	default:
		return "TLS 模式不受支持"
	}
	return ""
}

// connDialogProdHint 生产环境提示文本（表单与资产徽标共用口径）。
func connDialogProdHint(prod bool) string {
	if prod {
		return "生产环境：连接将以只读会话建立并记录审计"
	}
	return "测试环境：连接以只读会话建立"
}

// connDialogSummary 连接目标摘要（G359：只读/生产口径一致）。
func connDialogSummary(c *connDialogState) string {
	env := "测试环境"
	if c.envProd {
		env = "生产环境"
	}
	ro := "可写"
	if c.readOnly {
		ro = "只读"
	}
	return fmt.Sprintf("%s · %s:%s · %s · TLS %s", env, c.host, c.port, ro, c.tlsMode)
}
