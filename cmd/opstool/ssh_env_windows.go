package main

// ssh_env_windows.go · SSH 主机环境（生产/测试/开发/自定义）的持久化与语义风险色。
//
// 环境只通过主题语义色表达风险：生产 Danger、测试 Accent、开发 Success、自定义 Muted。
// 这里不出现任何裸 RGB；绘制方通过 envRiskColor / envRiskBg 取色。

import "github.com/twgh/xcgui/wapi"

// envCanonical 返回写入 ssh_hosts.json 的规范环境名。
// 读取侧同时兼容旧值 "prod" / "test" 与 "production" / "testing"。
func envCanonical(e environment) string {
	switch e {
	case envProd:
		return "production"
	case envDev:
		return "development"
	case envCustom:
		return "custom"
	}
	return "testing"
}

// shortLabel 返回分段控件与徽标使用的短环境名。
func (e environment) shortLabel() string {
	switch e {
	case envProd:
		return "生产"
	case envDev:
		return "开发"
	case envCustom:
		return "自定义"
	}
	return "测试"
}

// riskLabel 返回环境风险文案（生产高、测试中、开发低）。
func (e environment) riskLabel() string {
	switch e {
	case envProd:
		return "生产 · 高风险"
	case envDev:
		return "开发 · 低风险"
	case envCustom:
		return "自定义环境"
	}
	return "测试 · 中风险"
}

// envRiskColor 返回环境前景/强调色（仅消费语义色）。
func envRiskColor(c colorToken, e environment) uint32 {
	switch e {
	case envProd:
		return c.Danger
	case envDev:
		return c.Success
	case envCustom:
		return c.Muted
	}
	return c.Accent
}

// envRiskBg 返回环境浅底色（仅消费语义色）。
func envRiskBg(c colorToken, e environment) uint32 {
	switch e {
	case envProd:
		return c.DangerBg
	case envDev:
		return c.SuccessBg
	case envCustom:
		return c.Raised
	}
	return c.AccentSoft
}

// sshEnvMarker 返回状态栏使用的环境标记，例如 "[生产]"。
func sshEnvMarker(e environment) string { return "[" + e.shortLabel() + "]" }

// envSegmentIndex 把环境映射到分段控件下标（生产/测试/开发/自定义）。
func envSegmentIndex(e environment) int {
	switch e {
	case envProd:
		return 0
	case envDev:
		return 2
	case envCustom:
		return 3
	}
	return 1
}

// envSegmentValue 把分段控件下标还原为环境。
func envSegmentValue(i int) environment {
	switch i {
	case 0:
		return envProd
	case 2:
		return envDev
	case 3:
		return envCustom
	}
	return envTest
}

type sshEnvLegendEntry struct {
	Env   environment
	Label string
	Color uint32
	Bg    uint32
}

// sshEnvLegend 返回环境图例（标签 + 语义色），供导入预览等位置绘制。
func sshEnvLegend(c colorToken) []sshEnvLegendEntry {
	envs := []environment{envProd, envTest, envDev, envCustom}
	out := make([]sshEnvLegendEntry, 0, len(envs))
	for _, e := range envs {
		out = append(out, sshEnvLegendEntry{
			Env: e, Label: e.shortLabel(), Color: envRiskColor(c, e), Bg: envRiskBg(c, e),
		})
	}
	return out
}

// sshEnvForHost 返回主机环境；主机缺失时返回 false。
func (d *nativeWindow) sshEnvForHost(hostID string) (environment, bool) {
	if h := d.sshHostByID(hostID); h != nil {
		return h.env, true
	}
	return envTest, false
}

// sshStatusEnvMarker 返回 SSH 状态栏环境标记与语义色；无会话/主机时返回 false。
func (d *nativeWindow) sshStatusEnvMarker() (string, uint32, bool) {
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return "", 0, false
	}
	env, ok := d.sshEnvForHost(sess.hostID)
	if !ok {
		return "", 0, false
	}
	return sshEnvMarker(env), envRiskColor(d.painter.col(), env), true
}

// paintSSHEnvLegend 绘制一行环境图例（圆点 + 短标签）。
func (d *nativeWindow) paintSSHEnvLegend(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	x := r.Left
	cy := (r.Top + r.Bottom) / 2
	for _, item := range sshEnvLegend(c) {
		aaCircleFill(dc, x+px(3), cy, px(3), item.Color)
		x += px(10)
		labelW := textWidth(dc, p.status, item.Label)
		p.textLeft(dc, box(x, r.Top, labelW+px(2), r.Bottom-r.Top), p.status, c.Muted, item.Label)
		x += labelW + px(14)
	}
}
