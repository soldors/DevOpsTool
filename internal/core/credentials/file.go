package credentials

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"opstool/internal/core"
)

func renameFile(from, to string) error { return os.Rename(from, to) }

func readFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "credentials.open",
			"无法读取凭据文件", err)
	}
	return data, nil
}

// writeAll 以临时文件 + 原子重命名持久化。调用方必须已持有 s.mu。
func (s *Store) writeAll(entries map[core.CredentialRef]storedEntry) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return core.NewError(core.ErrStorage, "credentials.write", "无法创建凭据目录", err)
	}
	list := make([]storedEntry, 0, len(entries))
	for _, e := range entries {
		list = append(list, e)
	}
	data, err := json.MarshalIndent(envelope{Version: 1, Entries: list}, "", "  ")
	if err != nil {
		return core.NewError(core.ErrStorage, "credentials.write", "凭据序列化失败", err)
	}
	temp, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return core.NewError(core.ErrStorage, "credentials.write", "无法创建临时文件", err)
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		cleanup()
		return core.NewError(core.ErrStorage, "credentials.write", "凭据写入失败", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "credentials.write", "凭据写入失败", err)
	}
	if err := s.replaceFile(tempName, s.path); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "credentials.write", "凭据保存失败，旧数据未改动", err)
	}
	s.persisted = cloneMap(entries)
	return nil
}

func cloneMap(src map[core.CredentialRef]storedEntry) map[core.CredentialRef]storedEntry {
	dst := make(map[core.CredentialRef]storedEntry, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
