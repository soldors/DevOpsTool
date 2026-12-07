package main

// snippet_format_windows.go · 片段文本规范化、单行预览、方言展示名与删除确认 seam。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// snippetNormalizeSQLForEdit 把多行 SQL 规范化为 CRLF（Win32 多行 EDIT 要求）。
func snippetNormalizeSQLForEdit(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.ReplaceAll(text, "\n", "\r\n")
}

// snippetNormalizeSQLFromEdit 把 EDIT 读回的文本规范化为 LF。
func snippetNormalizeSQLFromEdit(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// snippetOneLinePreview 把多行 SQL 折叠为单行：换行/制表/连续空白折叠为一个空格。
func snippetOneLinePreview(text string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(text, "\r", " ")), " ")
}

// snippetDialectLabel 统一方言展示名（列表与下拉框共用）。
func snippetDialectLabel(dialect string) string {
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "", "any", "通用":
		return "通用"
	case "postgres", "postgresql", "pg":
		return "PostgreSQL"
	case "mysql", "mariadb":
		return "MySQL"
	case "mssql", "sql server", "sqlserver":
		return "SQL Server"
	case "oracle":
		return "Oracle"
	}
	return strings.TrimSpace(dialect)
}

// snippetCompletionDetail 返回补全右侧辅助列：名称与触发词重复时改用单行 SQL 预览。
func snippetCompletionDetail(title, trigger, sqlText string) string {
	title = strings.TrimSpace(title)
	if title == "" || strings.EqualFold(title, strings.TrimSpace(trigger)) {
		if preview := snippetOneLinePreview(sqlText); preview != "" {
			return preview
		}
		return "SQL 片段"
	}
	return title
}

// snippetDeleteConfirm 删除片段二次确认（测试可注入）。
var snippetDeleteConfirm = func(owner uintptr, message string) bool {
	if testing.Testing() {
		return true
	}
	return wapi.MessageBoxW(owner, message, "删除 SQL 片段",
		wapi.MB_YesNo|wapi.MB_IconWarning|wapi.MB_DefButton2) == wapi.ID_YES
}

// snippetFieldCues 返回「保存 SQL 片段」各输入框的 Placeholder（绝不写入真实文本）。
func snippetFieldCues() map[string]string {
	return map[string]string{
		"title":   "例如：查询就诊记录",
		"group":   "例如：常用查询（可留空）",
		"trigger": "如 bvi，在编辑器输入后按 Tab 展开",
		"sql":     "输入 SQL 代码…",
		"filter":  "筛选名称、触发词或 SQL…",
	}
}
