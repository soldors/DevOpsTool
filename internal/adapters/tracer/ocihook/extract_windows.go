//go:build windows

package ocihook

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// extractedPaths writes the embedded hook assets to
// %LOCALAPPDATA%\OpsTool\runtime\ocihook\<sha256>\ and returns their paths.
// No asset is ever loaded into the OpsTool process itself.
func extractedPaths() (hookPath, hook386Path, injectorPath string, err error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, err = os.UserCacheDir()
		if err != nil {
			return "", "", "", err
		}
	}
	hookName := "opstool_ocihook_" + runtime.GOARCH + ".dll"
	hookPath, err = writeRuntimeAsset(base, hookName, hookAsset)
	if err != nil {
		return "", "", "", err
	}
	if len(hook386Asset) > 0 {
		hook386Path, err = writeRuntimeAsset(base, "opstool_ocihook_386.dll", hook386Asset)
		if err != nil {
			return "", "", "", err
		}
	}
	if len(injector386Asset) > 0 {
		injectorPath, err = writeRuntimeAsset(base, "opstool_ociinject_386.exe", injector386Asset)
		if err != nil {
			return "", "", "", err
		}
	}
	return hookPath, hook386Path, injectorPath, nil
}

func writeRuntimeAsset(base, name string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("ocihook: embedded asset %s is empty", name)
	}
	sum := sha256.Sum256(data)
	dir := filepath.Join(base, "OpsTool", "runtime", "ocihook", hex.EncodeToString(sum[:]))
	path := filepath.Join(dir, name)
	if existing, err := os.ReadFile(path); err == nil {
		if sha256.Sum256(existing) != sum {
			return "", fmt.Errorf("ocihook: 运行时缓存校验失败: %s", path)
		}
		return path, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".oci-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		if existing, readErr := os.ReadFile(path); readErr != nil || sha256.Sum256(existing) != sum {
			return "", err
		}
	}
	return path, nil
}
