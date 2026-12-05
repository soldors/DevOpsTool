package main

// ui_config_windows.go · 本地 UI 偏好持久化（侧栏宽度 + 收藏节点）。

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type uiConfig struct {
	SidebarWidth  int32                          `json:"sidebarWidth"`
	Favorites     []string                       `json:"favorites"`
	LeftCollapsed bool                           `json:"leftCollapsed"`
	DrawerOpen    bool                           `json:"drawerOpen"`
	DrawerWidth   int32                          `json:"drawerWidth"`
	Procedures    map[string]procedurePreference `json:"procedures,omitempty"`
}

func uiConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "OpsTool", "ui.json")
}

func loadUIConfig(d *nativeWindow) {
	path := uiConfigPath()
	if path == "" || d == nil {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cfg uiConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return
	}
	// 只恢复合理区间内的宽度（200~360 逻辑像素）；过宽的历史值回退到默认 268。
	if cfg.SidebarWidth >= 200 && cfg.SidebarWidth <= 360 {
		d.explorerWidth = cfg.SidebarWidth
	}
	d.explorerCollapsed = cfg.LeftCollapsed
	d.procedurePrefs = cfg.Procedures
	// 启动时右侧详情栏默认收起（不恢复上次展开状态）。
	d.app.inspector = false
	if cfg.DrawerWidth >= 240 {
		d.app.drawerWidth = min(480, cfg.DrawerWidth)
	}
	if len(cfg.Favorites) > 0 {
		d.uiFav = make(map[string]bool, len(cfg.Favorites))
		for _, id := range cfg.Favorites {
			d.uiFav[id] = true
		}
	}
}

func (d *nativeWindow) saveUIConfig() {
	if d == nil {
		return
	}
	path := uiConfigPath()
	if path == "" {
		return
	}
	cfg := uiConfig{SidebarWidth: d.explorerWidth, LeftCollapsed: d.explorerCollapsed,
		DrawerOpen: false, DrawerWidth: d.app.drawerWidth, Procedures: d.procedurePrefs}
	for id := range d.uiFav {
		cfg.Favorites = append(cfg.Favorites, id)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	if raw, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(path, raw, 0o644)
	}
}
