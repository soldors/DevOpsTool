package tracer

import "golang.org/x/sys/windows"

// Same-directory move without REPLACE_EXISTING also works on volumes without hard links.
func publishSnapshot(tmp, path string) error {
	src, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(src, dst, 0)
}
