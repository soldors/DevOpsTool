package winruntime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"golang.org/x/sys/windows"
)

// LoadEmbedded loads a verified copy from the user's cache. The OS keeps the
// returned module loaded for the lifetime of the demo's windows.
func LoadEmbedded(name string, data []byte) (windows.Handle, string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return 0, "", err
	}
	digest := sha256.Sum256(data)
	dir := filepath.Join(cache, "OpsTool", "runtime", runtime.GOARCH, fmt.Sprintf("%x", digest))
	path := filepath.Join(dir, name)
	if err := cacheLibrary(path, data, digest); err != nil {
		return 0, "", err
	}
	module, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		// LOAD_LIBRARY_SEARCH_* needs Windows 8 or Windows 7 SP1 with
		// KB2533623. Fall back to the legacy absolute-path load before giving up.
		var err2 error
		module, err2 = windows.LoadLibraryEx(path, 0, 0x00000008) // LOAD_WITH_ALTERED_SEARCH_PATH
		if err2 != nil {
			module, err2 = windows.LoadLibrary(path)
		}
		if err2 != nil {
			return 0, "", fmt.Errorf("加载 %s 失败（Windows 7 SP1 需安装 KB2533623）: %w", name, err)
		}
	}
	return module, path, nil
}

func cacheLibrary(path string, data []byte, digest [32]byte) error {
	existing, err := os.ReadFile(path)
	if err == nil {
		if sha256.Sum256(existing) != digest {
			return fmt.Errorf("DLL 缓存校验失败: %s", path)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".dll-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		// Another instance may have created and loaded the same file first.
		if existing, readErr := os.ReadFile(path); readErr != nil || sha256.Sum256(existing) != digest {
			return err
		}
	}
	return nil
}
