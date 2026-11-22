//go:build !windows

package credentials

import "errors"

// 非 Windows 平台没有 DPAPI。OpsTool 的兼容基线是 Windows；
// 此实现保证其他平台可以编译，但运行时明确报错。
type unsupportedProtector struct{}

func SystemProtector() Protector { return unsupportedProtector{} }

func (unsupportedProtector) Protect([]byte) ([]byte, error) {
	return nil, errors.New("当前平台未提供受保护的凭据存储")
}

func (unsupportedProtector) Unprotect([]byte) ([]byte, error) {
	return nil, errors.New("当前平台未提供受保护的凭据存储")
}
