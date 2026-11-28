package main

// sql_tab_state_windows.go · 标签命名、脏状态与防误关确认。

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// nextQueryTabTitle 统一命名：查询 N（N 为当前最大编号 + 1，避免同名）。
func (d *nativeWindow) nextQueryTabTitle() string {
	max := 0
	for _, s := range d.app.sessions {
		name := strings.TrimSuffix(s.name, ".sql")
		name = strings.TrimSpace(strings.TrimPrefix(name, "查询"))
		if n, err := strconv.Atoi(strings.TrimSpace(name)); err == nil && n > max {
			max = n
		}
	}
	return fmt.Sprintf("查询 %d", max+1)
}

func sessionTextHash(text string) [32]byte { return sha256.Sum256([]byte(text)) }

// currentTabText 返回会话当前文本（活动标签优先实时编辑器内容）。
func (d *nativeWindow) currentTabText(s *session) string {
	if s == nil {
		return ""
	}
	if pane, ok := d.panes[s.id]; ok && pane != nil {
		return pane.GetText()
	}
	return s.text
}

// sessionDirty 比较当前文本与保存基线。
func (d *nativeWindow) sessionDirty(s *session) bool {
	if s == nil {
		return false
	}
	// 没有保存基线（例如演示/旧会话）不视为脏，避免误弹确认。
	if s.savedHash == ([32]byte{}) && !s.dirty {
		return false
	}
	return sessionTextHash(d.currentTabText(s)) != s.savedHash
}

func (d *nativeWindow) anyDirtySessions() bool {
	for _, s := range d.app.sessions {
		if d.sessionDirty(s) {
			return true
		}
	}
	return false
}

// confirmDirtyClose 未保存修改的关闭确认。
func (d *nativeWindow) confirmDirtyClose(s *session) bool {
	text := "当前脚本有未保存的修改，确定关闭？"
	if s != nil {
		text = fmt.Sprintf("「%s」有未保存的修改，确定关闭？", s.name)
	}
	answer := wapi.MessageBoxW(d.hwnd, text, windowTitle, wapi.MB_YesNo|wapi.MB_IconWarning|wapi.MB_DefButton2)
	return answer == wapi.ID_YES
}
