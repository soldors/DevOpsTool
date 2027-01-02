package uitest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestP39Documentation(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	docFiles := []string{
		"README.md", "AGENTS.md",
		"docs/QUICKSTART.md", "docs/COMPONENTS.md", "docs/TEMPLATES.md", "docs/AGENT_GUIDE.md",
	}
	texts := map[string]string{}
	for _, rel := range docFiles {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("required documentation missing %s: %v", rel, err)
		}
		texts[rel] = string(data)
		if strings.TrimSpace(texts[rel]) == "" {
			t.Fatalf("documentation is empty: %s", rel)
		}
	}

	// The component handbook must cover the scenario matrix with real public
	// symbols rather than merely naming files.
	components := texts["docs/COMPONENTS.md"]
	for _, symbol := range []string{
		"host.Run", "host.Options", "host.Frame", "Window.Post", "Window.Done", "host.RunChecks",
		"gfx.DefaultTheme", "gfx.NewTheme", "gfx.FontSet", "Frame.Px", "Window.SetTheme",
		"widget.Arranger", "Arranger.Row", "Arranger.Column", "Arranger.Grid", "Arranger.Stack", "Arranger.SplitPane",
		"widget.Layout", "widget.Split",
		"widget.TextField", "widget.TextFieldIn", "host.Edit", "Frame.Edit", "host.Window.IMECandidateBounds",
		"host.KeyView", "host.ShortcutBinding", "host.ShortcutConflictError", "host.ShortcutScopeWindow",
		"Window.RegisterShortcut", "Window.DispatchShortcut", "Window.MoveFocus",
		"host.AccessibilityTreeView", "host.AccessibilitySnapshot", "Table.AccessibilityTreeNodes",
		"Window.EnableHighContrast", "gfx.HighContrastTheme", "widget.HighContrastFocusFrame",
		"widget.OpenMenu", "widget.OpenContextMenu", "widget.OpenMessage", "widget.OpenDatePicker",
		"widget.OpenPopover", "Window.ChooseFile", "host.FileDialog",
		"widget.Table", "widget.TableRows", "widget.CellSelection", "widget.CellExport", "widget.TableView", "widget.PageLoader",
		"widget.TextView", "widget.LogView", "widget.DiffView", "widget.ComputeDiff",
		"widget.TreeTable", "widget.CardGrid", "widget.PropertyGrid", "widget.SideNav", "widget.Toolbar",
		"widget.StatusBar", "widget.Feedback", "widget.Pager", "widget.EmptyState",
		"widget.BarChart", "widget.GaugeRing", "gfx.NewImage", "Frame.Image", "gfx.NewDIB", "gfx.Raster",
		"Window.HandleSessionEvent", "uitest.StableHandleBaseline",
	} {
		if !strings.Contains(components, symbol) {
			t.Errorf("docs/COMPONENTS.md does not cover public symbol %q", symbol)
		}
	}
	for _, term := range []string{"常见错误", "真实限制", "状态归属", "多行", "只读"} {
		if !strings.Contains(components, term) {
			t.Errorf("docs/COMPONENTS.md missing scenario guidance term %q", term)
		}
	}

	// All relative Markdown links in the handbook set must resolve inside the
	// standalone framework tree; absolute/local links would break extraction.
	linkRe := regexp.MustCompile(`!?\[[^\]]*\]\(([^)]+)\)`)
	absPathRe := regexp.MustCompile(`(?m)(^|[^A-Za-z0-9_])[A-Za-z]:[\\/]`)
	for _, rel := range docFiles {
		text := texts[rel]
		if absPathRe.MatchString(text) {
			t.Errorf("%s contains a local absolute drive path; use relative placeholders", rel)
		}
		if strings.Contains(text, "/Users/") || strings.Contains(text, "/home/") {
			t.Errorf("%s contains a local user directory path", rel)
		}
		m := linkRe.FindAllStringSubmatch(text, -1)
		for _, match := range m {
			target := strings.TrimSpace(match[1])
			target = strings.Trim(target, "<>")
			if i := strings.IndexByte(target, ' '); i > 0 && !strings.HasPrefix(target, "<") {
				// Markdown optional title after a space; paths in this repo do
				// not contain spaces in links.
				target = target[:i]
			}
			if target == "" || strings.HasPrefix(target, "#") {
				continue
			}
			if regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`).MatchString(target) {
				continue
			}
			pathPart := strings.SplitN(target, "#", 2)[0]
			if pathPart == "" {
				continue
			}
			linkPath := filepath.Join(root, filepath.FromSlash(filepath.Dir(rel)), filepath.FromSlash(pathPart))
			if _, err := os.Stat(linkPath); err != nil {
				t.Errorf("%s: broken relative link %q: %v", rel, match[1], err)
			}
		}
		// Balanced fences keep the guide readable after extraction.
		if strings.Count(text, "```")%2 != 0 {
			t.Errorf("%s has unbalanced triple-backtick fences", rel)
		}
		if strings.Count(text, "~~~")%2 != 0 {
			t.Errorf("%s has unbalanced tilde fences", rel)
		}
	}

	combined := strings.Join([]string{texts["README.md"], texts["docs/QUICKSTART.md"], texts["docs/TEMPLATES.md"]}, "\n")
	for _, needle := range []string{
		"new-winui-project.ps1", "-Template Workbench", "-ProjectDir", "-Module",
		"amd64", "386", "-smoke", "Win7",
	} {
		if !strings.Contains(combined, needle) {
			t.Errorf("creation/quickstart docs missing %q", needle)
		}
	}
	if strings.Count(combined, "-Template Workbench") < 2 {
		t.Error("README and QUICKSTART should both provide the Workbench creation command")
	}
	if !strings.Contains(texts["README.md"], "未公开发行") && !strings.Contains(texts["README.md"], "尚未公开发行") {
		t.Error("README does not state that the standalone module is not publicly released")
	}
	if strings.Contains(combined, "go get github.com/soldors/winui") {
		t.Error("docs present a public go get download path for the unreleased module")
	}
	if !strings.Contains(combined, "本地 `replace`") && !strings.Contains(combined, "本地 replace") {
		t.Error("README/QUICKSTART do not explain the local replace model")
	}
	if !strings.Contains(texts["docs/TEMPLATES.md"], "-Template Minimal") ||
		!strings.Contains(texts["docs/TEMPLATES.md"], "WORKBENCH_SMOKE_PASS") ||
		!strings.Contains(texts["docs/TEMPLATES.md"], "Ctrl+F") ||
		!strings.Contains(texts["docs/TEMPLATES.md"], "CanClose") {
		t.Error("TEMPLATES.md is missing Minimal/Workbench navigation and smoke details")
	}
	for _, rel := range []string{
		"templates/main_windows.go.tmpl",
		"templates/workbench/main_windows.go.tmpl",
		"templates/workbench/workbench.go.tmpl",
		"templates/workbench/items.go.tmpl",
		"scripts/new-winui-project.ps1",
		"examples/layout/main_windows.go",
		"examples/controls/main_windows.go",
		"examples/monitor/main_windows.go",
		"examples/monitor/draw_windows.go",
		"examples/monitor/process_view_windows.go",
		"examples/monitor/settings_windows.go",
		"examples/accessibility/main_windows.go",
		"examples/accessibility/main_windows_test.go",
		"examples/textviewer/main_windows.go",
		"examples/workspace/main_windows.go",
		"examples/gallery",
		"examples/hello/main_windows.go",
		"examples/controls/p29_windows.go",
		"examples/controls/note_windows.go",
		"examples/gallery/text_windows.go",
		"uitest/consumer_windows_test.go",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("documented example path %s missing: %v", rel, err)
		}
	}

	guide := texts["docs/AGENT_GUIDE.md"]
	agents := texts["AGENTS.md"]
	if !strings.Contains(agents, "widget -> host -> gfx -> internal/win32") {
		t.Error("AGENTS.md does not state the five-package layering")
	}
	for _, phrase := range []string{"widget", "host", "gfx", "internal/win32", "uitest", "线程", "稳定", "IME", "代次", "只读", "敏感", "句柄", "96/144/192", "host.RunChecks", "amd64", "386", "Win7", "框架维护"} {
		if !strings.Contains(agents, phrase) {
			t.Errorf("AGENTS.md missing engineering rule term %q", phrase)
		}
	}
	for _, phrase := range []string{
		"业务消费项目", "框架维护", "可复制", "任务提示词", "线程亲和", "稳定标识", "焦点与输入法",
		"状态与代次", "只读与隐私", "布局与 DPI", "视觉与资源", "隔离与双架构", "框架目录（只读）",
		"业务需求", "CGO_ENABLED=0", "GOWORK=off", "GOPROXY=off", "-smoke", "host.RunChecks",
	} {
		if !strings.Contains(guide, phrase) {
			t.Errorf("docs/AGENT_GUIDE.md missing %q", phrase)
		}
	}
	if strings.Contains(guide, "D:\\") || strings.Contains(guide, "C:\\") {
		t.Error("AGENT_GUIDE references a machine-local drive path")
	}
	if !strings.Contains(guide, "```text") || !strings.Contains(guide, "```") {
		t.Error("AGENT_GUIDE is missing copyable prompt code blocks")
	}
}
