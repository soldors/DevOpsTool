//go:build !d2d
// +build !d2d

package main

// d2d_stub_windows.go · 默认工作台构建下的 D2D 自检降级入口。
//
// D2D 画布自检（cmd/opstool/d2d_windows.go）依赖 xcgui 的 App/Window/Widget 直绘，
// 只用于渲染能力验证，不属于生产工作台路径。默认构建把它排除在外，
// 既减小二进制、也避免把 D2D 自检代码混入主构建；需要时用 `-tags d2d` 单独构建。
//
// 保持 `xcgui/wapi` 的 Win32 绑定不动：本文件不含任何 UI 依赖。

import "fmt"

// runDirect2DDemo 在默认构建中不可用，给出清晰的自检指引。
func runDirect2DDemo(smoke bool) error {
	_ = smoke
	return fmt.Errorf("D2D 自检未编入本构建：请用 `go build -tags d2d ./cmd/opstool` 生成自检版，再以 -render=d2d -smoke 运行")
}
