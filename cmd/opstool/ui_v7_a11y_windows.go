package main

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func probeUIAutomationCore() bool {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return false
	}
	module, err := windows.LoadLibrary(filepath.Join(dir, "UIAutomationCore.dll"))
	if err != nil {
		return false
	}
	defer windows.FreeLibrary(module)
	_, err = windows.GetProcAddress(module, "UiaReturnRawElementProvider")
	return err == nil
}
