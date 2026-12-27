package tracer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SnapshotVersion 是快照格式版本（向前兼容用）。
const SnapshotVersion = 1

// MaxSnapshotBytes caps a single snapshot load; snapshots hold whole event
// slices and json.Unmarshal keeps the file bytes alive during decode.
const MaxSnapshotBytes int64 = 64 << 20

// SnapshotMeta 是快照的连接元信息。
type SnapshotMeta struct {
	Name     string     `json:"name"`
	Engine   Engine     `json:"engine"`
	Mode     Mode       `json:"mode"`
	Host     string     `json:"host"`
	Port     string     `json:"port"`
	Database string     `json:"database"`
	SavedAt  time.Time  `json:"savedAt"`
	Events   int        `json:"events"`
	Filter   FilterSpec `json:"filter,omitempty"`
	Redacted bool       `json:"redacted,omitempty"`
}

// Snapshot 是完整快照文件。
type Snapshot struct {
	Version int          `json:"version"`
	Meta    SnapshotMeta `json:"meta"`
	Events  []TraceEvent `json:"events"`
}

// 文件名清洗：去掉 Windows 非法字符，长度受限。
func snapshotFileBase(name string) string {
	bad := []string{"\\", "/", ":", "*", "?", "\"", "<", ">", "|"}
	out := name
	for _, ch := range bad {
		out = strings.ReplaceAll(out, ch, "_")
	}
	out = strings.TrimSpace(out)
	if out == "" {
		out = "snapshot"
	}
	r := []rune(out)
	if len(r) > 64 {
		out = string(r[:64])
	}
	return out
}

// SaveSnapshot 把事件写入 dir 下的 JSON 文件，返回完整路径。
func SaveSnapshot(dir string, meta SnapshotMeta, events []TraceEvent) (string, error) {
	return SaveSnapshotWithOptions(dir, meta, events, ExportOptions{})
}

// SaveSnapshotWithOptions 在 SaveSnapshot 基础上支持 RedactSQL 脱敏导出。
func SaveSnapshotWithOptions(dir string, meta SnapshotMeta, events []TraceEvent, opts ExportOptions) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", fmt.Errorf("tracer: empty snapshot dir")
	}
	if opts.RedactSQL {
		events = RedactEventsForExport(events)
		meta.Redacted = true
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	meta.SavedAt = time.Now()
	meta.Events = len(events)
	snap := Snapshot{Version: SnapshotVersion, Meta: meta, Events: events}
	// 文件名：<连接名>-<时间戳>.json，保证同一连接多次保存不覆盖。
	stamp := meta.SavedAt.Format("20060102-150405.000000000")
	// Reserve a distinct staging name in the destination directory. Publish only
	// closed, complete JSON and never truncate an existing snapshot.
	f, err := os.CreateTemp(dir, snapshotFileBase(meta.Name)+"-"+stamp+"-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = json.NewEncoder(f).Encode(snap); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	path := strings.TrimSuffix(tmp, ".tmp") + ".json"
	if err = publishSnapshot(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

// LoadSnapshot 读取快照文件。
func LoadSnapshot(path string) (*Snapshot, error) {
	info, statErr := os.Stat(path)
	if statErr != nil {
		return nil, statErr
	}
	if info.Size() > MaxSnapshotBytes {
		return nil, fmt.Errorf("tracer: 快照文件过大（%d MB，上限 %d MB）；请拆分或导出为 CSV", info.Size()>>20, MaxSnapshotBytes>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("tracer: 快照格式无效: %w", err)
	}
	if snap.Version > SnapshotVersion {
		return nil, fmt.Errorf("tracer: 快照版本 %d 高于当前支持 %d", snap.Version, SnapshotVersion)
	}
	return &snap, nil
}

// SnapshotFile 是快照列表项（侧栏「记录」页签展示）。
type SnapshotFile struct {
	Path     string
	Name     string
	Engine   Engine
	Mode     Mode
	Host     string
	Database string
	SavedAt  time.Time
	Events   int
	Err      string
}

// snapshotHeader 只承载列表页需要的版本与元信息，解码时由 encoding/json
// 跳过 events 内容而不分配事件结构体，避免扫描记录目录时把全部历史事件读入内存。
type snapshotHeader struct {
	Version int          `json:"version"`
	Meta    SnapshotMeta `json:"meta"`
}

func skipSnapshotValue(dec *json.Decoder) error {
	depth := 0
	for {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('['), json.Delim('{'):
			depth++
		case json.Delim(']'), json.Delim('}'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

func loadSnapshotHeader(path string) (snapshotHeader, error) {
	f, err := os.Open(path)
	if err != nil {
		return snapshotHeader{}, err
	}
	defer f.Close()
	var h snapshotHeader
	dec := json.NewDecoder(f)
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return h, fmt.Errorf("tracer: 快照格式无效")
	}
	var version, meta bool
	for dec.More() && !(version && meta) {
		key, err := dec.Token()
		if err != nil {
			return h, err
		}
		switch key {
		case "version":
			err = dec.Decode(&h.Version)
			version = true
		case "meta":
			err = dec.Decode(&h.Meta)
			meta = true
		default:
			// Legacy or externally reordered files. Skip one token at a time.
			err = skipSnapshotValue(dec)
		}
		if err != nil {
			return h, err
		}
	}
	if !version || !meta {
		return h, fmt.Errorf("tracer: 快照格式无效")
	}
	if h.Version > SnapshotVersion {
		return snapshotHeader{}, fmt.Errorf("tracer: 快照版本 %d 高于当前支持 %d", h.Version, SnapshotVersion)
	}
	return h, nil
}

// ListSnapshots 扫描目录下的快照文件（按保存时间倒序），仅解析轻量头部。
func ListSnapshots(dir string) []SnapshotFile {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]SnapshotFile, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		h, err := loadSnapshotHeader(path)
		if err != nil {
			out = append(out, SnapshotFile{Path: path, Name: e.Name(), Err: err.Error()})
			continue
		}
		out = append(out, SnapshotFile{
			Path: path, Name: h.Meta.Name, Engine: h.Meta.Engine, Mode: h.Meta.Mode,
			Host: h.Meta.Host, Database: h.Meta.Database,
			SavedAt: h.Meta.SavedAt, Events: h.Meta.Events,
		})
	}
	sortSnapshots(out)
	return out
}

// sortSnapshots 按保存时间倒序（时间相同按路径稳定排序）。
func sortSnapshots(list []SnapshotFile) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0; j-- {
			a, b := list[j-1], list[j]
			swap := b.SavedAt.After(a.SavedAt) || (b.SavedAt.Equal(a.SavedAt) && b.Path < a.Path)
			if !swap {
				break
			}
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
}

// DeleteSnapshot 删除快照文件。
func DeleteSnapshot(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("tracer: empty snapshot path")
	}
	return os.Remove(path)
}
