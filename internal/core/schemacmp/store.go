package schemacmp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/atomicfile"
)

// 快照文件规模上限：超出即显式报错，不静默截断内容。
const (
	defaultMaxFileBytes int64 = 64 << 20
	defaultMaxDepth           = 24
	inspectReadLimit    int64 = 256 << 10
)

// 文件侧错误分类：调用方用 errors.Is 区分，不依赖文案。
var (
	// ErrUnknownVersion 表示文件由更新的格式版本写出。
	ErrUnknownVersion = errors.New("unknown-version")
	// ErrCorrupt 表示文件不是合法的快照（JSON 损坏、字段缺失、摘要不符）。
	ErrCorrupt = errors.New("corrupt")
	// ErrOverLimit 表示文件或结构规模超出读取上限。
	ErrOverLimit = errors.New("over-limit")
	// ErrExists 表示目标文件已存在且未允许覆盖。
	ErrExists = errors.New("exists")
	// ErrMissing 表示快照文件不存在或不可读。
	ErrMissing = errors.New("missing")
)

// Limits 是读回快照时的规模上限。零值字段使用默认值；负值表示该维度不设上限。
type Limits struct {
	MaxFileBytes int64
	MaxRelations int
	MaxColumns   int
	MaxChildren  int
	MaxDepth     int
}

func (l Limits) normalize() Limits {
	out := l
	if out.MaxFileBytes == 0 {
		out.MaxFileBytes = defaultMaxFileBytes
	}
	if out.MaxRelations == 0 {
		out.MaxRelations = maxRelationsPerSchema
	}
	if out.MaxColumns == 0 {
		out.MaxColumns = maxColumnsPerRelation
	}
	if out.MaxChildren == 0 {
		out.MaxChildren = maxChildrenPerRelation
	}
	if out.MaxDepth == 0 {
		out.MaxDepth = defaultMaxDepth
	}
	return out
}

// SaveOptions 控制落盘行为。
type SaveOptions struct {
	// TempDir 为临时文件目录，默认与目标文件同目录（保证同盘重命名）。
	TempDir string
	// Overwrite 为 false 时，目标已存在则拒绝写入并保留旧文件。
	Overwrite bool
	// Pretty 以缩进 JSON 写出，便于人工查看；摘要与字节格式无关。
	Pretty bool
	// Limits 为写入侧规模上限，零值使用默认值。
	Limits Limits
	// beforePublish 是测试注入点：在临时文件校验完成、发布之前执行，
	// 用于模拟其他写者在检查与发布之间抢先创建目标。
	beforePublish func()
}

// SaveInfo 是一次成功写入的可核对结果。
type SaveInfo struct {
	Path            string `json:"path"`
	Bytes           int64  `json:"bytes"`
	ContentDigest   string `json:"contentDigest"`
	StructureDigest string `json:"structureDigest"`
	// ReadBackBytes 为独立读回确认到的字节数。
	ReadBackBytes int64 `json:"readBackBytes"`
	SnapshotID    string
	Relations     int
}

// Summary 是仅从文件头部读到的快照清单信息（不解析全部关系）。
type Summary struct {
	FormatVersion   int
	SnapshotID      string
	CapturedAt      string
	Driver          core.Driver
	Database        string
	Schema          string
	Relations       int
	ContentDigest   string
	StructureDigest string
	Path            string
	Bytes           int64
}

func encodeSnapshot(snap *Snapshot, pretty bool) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(snap); err != nil {
		return nil, invalid("schemacmp.store", fmt.Sprintf("快照序列化失败: %v", err))
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// SealForSave 返回可安全落盘的副本：稳定排序后重算两类摘要。
func SealForSave(snap *Snapshot) (*Snapshot, error) {
	if snap == nil {
		return nil, invalid("schemacmp.store", "快照为空")
	}
	out := snap.Clone()
	out.Sort()
	if err := out.Validate(); err != nil {
		return nil, err
	}
	if err := Seal(out); err != nil {
		return nil, err
	}
	return out, nil
}

// Save 以「临时文件 + 独立读回 + 原子发布」写出快照。
//
// 发布之前完成全部校验：结构/深度/字节上限、摘要复算，以及临时文件的独立读回。
// 任何失败（取消、写入错误、超限、覆盖冲突）都不会改动既有目标文件，且临时文件
// 一定被清理。
func Save(ctx context.Context, path string, snap *Snapshot, opts SaveOptions) (*SaveInfo, error) {
	if strings.TrimSpace(path) == "" {
		return nil, storeError("schemacmp.store", "缺少快照文件路径", nil)
	}
	if err := ctx.Err(); err != nil {
		return nil, wrapCapture(ctx, err, nil)
	}
	sealed, err := SealForSave(snap)
	if err != nil {
		return nil, err
	}
	limits := opts.Limits.normalize()
	if err := checkStructuralLimits(sealed, limits); err != nil {
		return nil, err
	}
	data, err := encodeSnapshot(sealed, opts.Pretty)
	if err != nil {
		return nil, err
	}
	// 发布前校验：字节、JSON 嵌套深度与两类摘要都必须先通过。
	if limits.MaxFileBytes > 0 && int64(len(data)) > limits.MaxFileBytes {
		return nil, overLimit(fmt.Sprintf("快照字节数 %d 超出上限 %d", len(data), limits.MaxFileBytes))
	}
	if err := checkDepth(data, limits.MaxDepth); err != nil {
		return nil, err
	}
	if err := verifyDigests(sealed); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, storeError("schemacmp.store", fmt.Sprintf("无法解析快照路径: %v", err), nil)
	}
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, storeError("schemacmp.store", fmt.Sprintf("无法创建快照目录: %v", err), nil)
	}
	tempDir := opts.TempDir
	if strings.TrimSpace(tempDir) == "" {
		tempDir = dir
	} else {
		if tempDir, err = filepath.Abs(tempDir); err != nil {
			return nil, storeError("schemacmp.store", fmt.Sprintf("无法解析临时目录: %v", err), nil)
		}
		if err := os.MkdirAll(tempDir, 0o755); err != nil {
			return nil, storeError("schemacmp.store", fmt.Sprintf("无法创建临时目录: %v", err), nil)
		}
	}
	temp, err := os.CreateTemp(tempDir, ".opstool-snapshot-*.json.tmp")
	if err != nil {
		return nil, storeError("schemacmp.store", fmt.Sprintf("无法创建临时快照文件: %v", err), nil)
	}
	tempName := temp.Name()
	cleanup := func() { _ = temp.Close(); _ = os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return nil, storeError("schemacmp.store", fmt.Sprintf("写入临时快照失败: %v", err), nil)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return nil, storeError("schemacmp.store", fmt.Sprintf("快照落盘未确认: %v", err), nil)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return nil, storeError("schemacmp.store", fmt.Sprintf("关闭临时快照失败: %v", err), nil)
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(tempName)
		return nil, wrapCapture(ctx, err, nil)
	}
	// 独立读回临时文件：确认真正落盘的字节满足深度/版本/结构/摘要校验后才发布。
	// 读回失败时旧目标保持不变，临时文件立即清理。
	readBack, err := readAndVerify(tempName, sealed, limits)
	if err != nil {
		_ = os.Remove(tempName)
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(tempName)
		return nil, wrapCapture(ctx, err, nil)
	}
	if opts.beforePublish != nil {
		opts.beforePublish()
	}
	// 最后一道取消检查：测试注入点或并发取消在发布前生效时不得落盘。
	if err := ctx.Err(); err != nil {
		_ = os.Remove(tempName)
		return nil, wrapCapture(ctx, err, nil)
	}
	if err := publish(tempName, abs, opts.Overwrite); err != nil {
		_ = os.Remove(tempName)
		return nil, err
	}
	return &SaveInfo{
		Path: abs, Bytes: int64(len(data)), ContentDigest: sealed.ContentDigest,
		StructureDigest: sealed.StructureDigest, ReadBackBytes: readBack,
		SnapshotID: sealed.SnapshotID, Relations: len(sealed.Relations),
	}, nil
}

// publish 把临时文件发布到目标路径。overwrite=false 时用原子「不覆盖」重命名：
// 目标在检查之后被其他写者抢先创建时返回 ErrExists，并保留对方字节。
func publish(temp, target string, overwrite bool) error {
	if err := atomicfile.Publish(temp, target, overwrite); err != nil {
		if errors.Is(err, atomicfile.ErrExists) {
			return existsError(fmt.Sprintf("快照文件已存在，未覆盖：%s", target))
		}
		return storeError("schemacmp.store", fmt.Sprintf("发布快照失败: %v", err), nil)
	}
	return nil
}

func readAndVerify(path string, want *Snapshot, limits Limits) (int64, error) {
	loaded, size, err := loadFile(path, limits)
	if err != nil {
		return 0, err
	}
	if loaded.ContentDigest != want.ContentDigest || loaded.StructureDigest != want.StructureDigest {
		return size, storeError("schemacmp.store",
			fmt.Sprintf("读回摘要与写入摘要不一致（content %s/%s，structure %s/%s）", loaded.ContentDigest, want.ContentDigest, loaded.StructureDigest, want.StructureDigest), ErrCorrupt)
	}
	if !loaded.CapturedAt.Equal(want.CapturedAt) || loaded.SnapshotID != want.SnapshotID {
		return size, storeError("schemacmp.store", "读回的身份信息与写入不一致", ErrCorrupt)
	}
	if len(loaded.Relations) != len(want.Relations) {
		return size, storeError("schemacmp.store", fmt.Sprintf("读回关系数 %d != 写入 %d", len(loaded.Relations), len(want.Relations)), ErrCorrupt)
	}
	return size, nil
}

// Load 读取并校验快照文件（含结构上限、格式版本、摘要一致性）。
func Load(path string, limits Limits) (*Snapshot, error) {
	snap, _, err := loadFile(path, limits)
	if err != nil {
		return nil, err
	}
	return snap, nil
}

func loadFile(path string, limits Limits) (*Snapshot, int64, error) {
	lim := limits.normalize()
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, storeError("schemacmp.load", fmt.Sprintf("快照文件不存在：%s", path), ErrMissing)
		}
		return nil, 0, storeError("schemacmp.load", fmt.Sprintf("无法读取快照文件: %v", err), ErrMissing)
	}
	if info.IsDir() {
		return nil, 0, storeError("schemacmp.load", "快照路径是目录，不是文件", ErrCorrupt)
	}
	if lim.MaxFileBytes > 0 && info.Size() > lim.MaxFileBytes {
		return nil, 0, overLimit(fmt.Sprintf("快照文件 %d 字节超出上限 %d", info.Size(), lim.MaxFileBytes))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, storeError("schemacmp.load", fmt.Sprintf("读取快照失败: %v", err), ErrMissing)
	}
	if int64(len(data)) != info.Size() {
		return nil, 0, storeError("schemacmp.load",
			fmt.Sprintf("快照在读取期间发生变化（stat %d，读取 %d 字节）", info.Size(), len(data)), ErrCorrupt)
	}
	if err := checkDepth(data, lim.MaxDepth); err != nil {
		return nil, 0, err
	}
	// 先看版本，避免把「更高版本」误报成损坏。
	var envelope struct {
		FormatVersion int `json:"formatVersion"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, 0, corrupt("快照不是合法的 JSON 文档")
	}
	if envelope.FormatVersion > FormatVersion {
		return nil, 0, storeError("schemacmp.load",
			fmt.Sprintf("快照格式版本 %d 高于本程序支持的 %d，请升级后再读取", envelope.FormatVersion, FormatVersion), ErrUnknownVersion)
	}
	snap := &Snapshot{}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(snap); err != nil {
		return nil, 0, corrupt(fmt.Sprintf("快照字段无法解析: %v", err))
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, 0, corrupt("快照文件包含多余内容")
	}
	if snap.FormatVersion < FormatVersion {
		return nil, 0, storeError("schemacmp.load",
			fmt.Sprintf("快照格式版本 %d 过旧，本程序只写入 %d", snap.FormatVersion, FormatVersion), ErrUnknownVersion)
	}
	if err := snap.Validate(); err != nil {
		return nil, 0, err
	}
	if err := checkStructuralLimits(snap, lim); err != nil {
		return nil, 0, err
	}
	if err := verifyDigests(snap); err != nil {
		return nil, 0, err
	}
	return snap, info.Size(), nil
}

// verifyDigests 重算两类摘要并与文件内的摘要比对。
func verifyDigests(snap *Snapshot) error {
	if snap.ContentDigest == "" || snap.StructureDigest == "" {
		return corrupt("快照缺少摘要，无法确认完整性")
	}
	probe := snap.Clone()
	probe.ContentDigest = ""
	probe.StructureDigest = ""
	content, err := canonicalJSON(probe)
	if err != nil {
		return err
	}
	if got := digestOf(content); got != snap.ContentDigest {
		return corrupt(fmt.Sprintf("内容摘要不符（重算 %s，记录 %s）", got, snap.ContentDigest))
	}
	structure, err := canonicalJSON(snap.structureProjection())
	if err != nil {
		return err
	}
	if got := digestOf(structure); got != snap.StructureDigest {
		return corrupt(fmt.Sprintf("结构摘要不符（重算 %s，记录 %s）", got, snap.StructureDigest))
	}
	return nil
}

// Inspect 只解析文件头部的清单字段，供快照选择界面使用。
func Inspect(path string) (*Summary, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, storeError("schemacmp.inspect", fmt.Sprintf("快照文件不存在：%s", path), ErrMissing)
		}
		return nil, storeError("schemacmp.inspect", fmt.Sprintf("无法打开快照文件: %v", err), ErrMissing)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, storeError("schemacmp.inspect", fmt.Sprintf("无法 stat 快照文件: %v", err), ErrMissing)
	}
	if info.IsDir() {
		return nil, corrupt("快照路径是目录，不是文件")
	}
	limited := io.LimitReader(f, inspectReadLimit)
	dec := json.NewDecoder(bufio.NewReader(limited))
	dec.UseNumber()
	if _, err := dec.Token(); err != nil {
		return nil, corrupt("快照不是合法的 JSON 文档")
	}
	out := &Summary{Path: path, Bytes: info.Size(), Relations: -1}
	want := map[string]bool{"formatVersion": true, "snapshotId": true, "capturedAt": true, "source": true, "scope": true, "stats": true, "contentDigest": true, "structureDigest": true}
	found := map[string]bool{}
	for len(found) < len(want) {
		keyToken, err := dec.Token()
		if err != nil {
			break
		}
		key, ok := keyToken.(string)
		if !ok {
			break
		}
		if !want[key] {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				break
			}
			continue
		}
		switch key {
		case "formatVersion":
			var v int
			if err := dec.Decode(&v); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
			out.FormatVersion = v
		case "snapshotId":
			if err := dec.Decode(&out.SnapshotID); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
		case "capturedAt":
			if err := dec.Decode(&out.CapturedAt); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
		case "source":
			var src struct {
				Driver   string `json:"driver"`
				Database string `json:"database"`
			}
			if err := dec.Decode(&src); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
			out.Driver = core.Driver(src.Driver)
			out.Database = src.Database
		case "scope":
			var scope struct {
				Schema string `json:"schema"`
			}
			if err := dec.Decode(&scope); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
			out.Schema = scope.Schema
		case "stats":
			var stats struct {
				Relations int `json:"relations"`
			}
			if err := dec.Decode(&stats); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
			out.Relations = stats.Relations
		case "contentDigest":
			if err := dec.Decode(&out.ContentDigest); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
		case "structureDigest":
			if err := dec.Decode(&out.StructureDigest); err != nil {
				return nil, corrupt("快照头部无法解析")
			}
		}
		found[key] = true
	}
	if out.FormatVersion == 0 {
		return nil, corrupt("快照缺少格式版本字段")
	}
	if out.FormatVersion > FormatVersion {
		return nil, storeError("schemacmp.inspect",
			fmt.Sprintf("快照格式版本 %d 高于本程序支持的 %d", out.FormatVersion, FormatVersion), ErrUnknownVersion)
	}
	return out, nil
}

func checkStructuralLimits(snap *Snapshot, limits Limits) error {
	if limits.MaxRelations > 0 && len(snap.Relations) > limits.MaxRelations {
		return overLimit(fmt.Sprintf("关系数 %d 超出上限 %d", len(snap.Relations), limits.MaxRelations))
	}
	for _, rel := range snap.Relations {
		if limits.MaxColumns > 0 && len(rel.Columns) > limits.MaxColumns {
			return overLimit(fmt.Sprintf("关系 %s 的列数 %d 超出上限 %d", rel.Name, len(rel.Columns), limits.MaxColumns))
		}
		children := len(rel.Indexes) + len(rel.UniqueKeys) + len(rel.ForeignKeys) + len(rel.Checks)
		if limits.MaxChildren > 0 && children > limits.MaxChildren {
			return overLimit(fmt.Sprintf("关系 %s 的子对象数 %d 超出上限 %d", rel.Name, children, limits.MaxChildren))
		}
	}
	return nil
}

// checkDepth 在解析前限制 JSON 嵌套深度，拒绝构造超深文件。
func checkDepth(data []byte, maxDepth int) error {
	if maxDepth <= 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	depth := 0
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return corrupt("快照不是合法的 JSON 文档")
		}
		switch delim, isDelim := token.(json.Delim); {
		case !isDelim:
			continue
		case delim == '{' || delim == '[':
			depth++
			if depth > maxDepth {
				return overLimit(fmt.Sprintf("快照 JSON 嵌套深度超过上限 %d", maxDepth))
			}
		case delim == '}' || delim == ']':
			depth--
			if depth < 0 {
				return corrupt("快照 JSON 结构不闭合")
			}
		}
	}
}

func corrupt(message string) error {
	return storeError("schemacmp.file", message, ErrCorrupt)
}

func overLimit(message string) error {
	return storeError("schemacmp.file", message, ErrOverLimit)
}

func existsError(message string) error {
	return storeError("schemacmp.store", message, ErrExists)
}

func storeError(op, message string, cause error) *core.Error {
	return core.NewError(core.ErrStorage, op, message, cause)
}
