package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// useTemporaryUserProfile isolates desktop tests and self-checks from the
// user's settings, favorites, history and default workbench.
func useTemporaryUserProfile() (func(), error) {
	root, err := os.MkdirTemp("", "opstool-verification-")
	if err != nil {
		return nil, fmt.Errorf("无法创建临时验证配置目录：%w", err)
	}
	names := [...]string{"APPDATA", "LOCALAPPDATA"}
	var previous [len(names)]string
	var present [len(names)]bool
	for i, name := range names {
		previous[i], present[i] = os.LookupEnv(name)
	}
	cleanup := func() {
		for i, name := range names {
			if present[i] {
				_ = os.Setenv(name, previous[i])
			} else {
				_ = os.Unsetenv(name)
			}
		}
		_ = os.RemoveAll(root)
	}
	for _, name := range names {
		dir := filepath.Join(root, name)
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			err = os.Setenv(name, dir)
		}
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("无法初始化临时验证配置目录：%w", err)
		}
	}
	return cleanup, nil
}
