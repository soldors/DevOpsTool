package main

// explorer_menu_actions_windows.go · 菜单动作实现：编辑连接、危险确认、结构导出。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

var messageBoxNative = user32.NewProc("MessageBoxW")

// confirmDanger 危险操作二次确认（原生 MessageBox，是/否）。
func confirmDanger(owner uintptr, title, text string) bool {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	const mbYesNo = 0x00000004
	const mbIconWarning = 0x00000030
	const idYes = 6
	if ok, _, _ := messageBoxNative.Call(owner, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbYesNo|mbIconWarning|0x00010000); ok == idYes {
		return true
	}
	return false
}

// openConnEditor 复用连接弹窗编辑已有连接（预填字段并保留 ID）。
func (d *nativeWindow) openConnEditor(a *asset) {
	if a == nil || d.live == nil {
		d.setToast("编辑连接仅支持本地连接")
		return
	}
	cd := newConnDialog()
	cd.live = true
	cd.title = "编辑只读数据库连接"
	cd.id = core.AssetID(a.id)
	cd.name = a.name
	cd.driver = a.driver
	cd.host = a.host
	cd.port = a.port
	cd.db = a.db
	cd.readOnly = a.readOnly
	cd.envProd = a.env == envProd
	d.showConnDialog(cd)
}

// exportTableStructure 导出表/视图列结构为 CSV（文档目录，自动命名）。
func (d *nativeWindow) exportTableStructure(s *session, n *explorerNode) {
	if s == nil || n == nil {
		return
	}
	rows := [][3]string{{"列名", "类型", "备注"}}
	var visit func(id string)
	visit = func(id string) {
		node := s.explorer.nodes[id]
		if node == nil {
			return
		}
		if node.entry.Kind == browse.ExplorerColumn {
			detail := strings.TrimSpace(node.entry.Detail)
			parts := strings.SplitN(detail, " ", 2)
			typ, comment := "", detail
			if len(parts) == 2 {
				typ, comment = parts[0], parts[1]
			}
			rows = append(rows, [3]string{node.label, typ, comment})
		}
		for _, child := range node.children {
			visit(child)
		}
	}
	visit(n.id)
	if len(rows) == 1 {
		// 未展开列：退化为表信息。
		rows = append(rows, [3]string{n.label, string(n.entry.Kind), n.entry.Comment})
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		d.setToast("无法定位导出目录")
		return
	}
	out := filepath.Join(dir, "Documents", "OpsTool")
	if err := os.MkdirAll(out, 0o755); err != nil {
		d.setToast("无法创建导出目录")
		return
	}
	name := fmt.Sprintf("%s-structure-%s.csv", sanitizeFileName(n.label), time.Now().Format("20060102-150405"))
	path := filepath.Join(out, name)
	var b strings.Builder
	for _, row := range rows {
		b.WriteString(strings.Join([]string{csvField(row[0]), csvField(row[1]), csvField(row[2])}, ","))
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		d.setToast("导出失败：" + err.Error())
		return
	}
	d.setToast("已导出：" + path)
}

func csvField(v string) string {
	if strings.ContainsAny(v, ",\"\n") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}

func sanitizeFileName(v string) string {
	repl := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	out := strings.TrimSpace(repl.Replace(v))
	if out == "" {
		out = "object"
	}
	return out
}

func browseColumnKind() browse.ExplorerKind { return browse.ExplorerColumn }
