package schemacmp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"opstool/internal/core"
)

func tempPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(t.TempDir(), name)
}

func leftoverTemps(t *testing.T, dirs ...string) []string {
	t.Helper()
	var out []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("读取目录 %s 失败: %v", dir, err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".opstool-snapshot-") {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
	}
	return out
}

func saveErrIs(t *testing.T, err error, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("errors.Is(%v, %v) = false", err, target)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// mutateJSON 按对象结构改写快照文件，避免依赖压缩空格的文本替换。
func mutateJSON(t *testing.T, data []byte, fn func(map[string]any)) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	fn(doc)
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSaveLoadRoundTripConfirmsReadBack(t *testing.T) {
	snap := fixtureSnapshot(t)
	path := tempPath(t, "orders.json")
	info, err := Save(context.Background(), path, snap, SaveOptions{Pretty: true})
	if err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Path != path {
		t.Fatalf("应返回绝对路径：%+v", info)
	}
	if info.Bytes != stat.Size() || info.ReadBackBytes != stat.Size() {
		t.Fatalf("写入字节、独立读回字节与磁盘 stat 不一致：info=%+v stat=%d", info, stat.Size())
	}
	if info.ContentDigest != snap.ContentDigest || info.StructureDigest != snap.StructureDigest {
		t.Fatalf("返回摘要与封存摘要不一致：%+v", info)
	}
	if info.Relations != 2 || info.SnapshotID != snap.SnapshotID {
		t.Fatalf("返回清单信息错误：%+v", info)
	}
	loaded, err := Load(path, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ContentDigest != snap.ContentDigest || loaded.StructureDigest != snap.StructureDigest {
		t.Fatalf("读回摘要不符：%s/%s vs %s/%s", loaded.ContentDigest, loaded.StructureDigest, snap.ContentDigest, snap.StructureDigest)
	}
	if len(loaded.Relations) != 2 || loaded.Relations[0].Name != "orders" || loaded.Relations[1].Kind != "view" {
		t.Fatalf("读回关系不符：%+v", loaded.Relations)
	}
	if !loaded.CapturedAt.Equal(snap.CapturedAt) || loaded.SnapshotID != snap.SnapshotID {
		t.Fatal("读回身份信息不符")
	}
	if loaded.Scope.Schema != "public" || loaded.Source.Driver != core.DriverPostgres {
		t.Fatalf("读回范围/来源不符：%+v %+v", loaded.Scope, loaded.Source)
	}
	if !json.Valid([]byte(readFileString(t, path))) {
		t.Fatal("落盘内容不是合法 JSON")
	}
	if got := leftoverTemps(t, filepath.Dir(path)); len(got) != 0 {
		t.Fatalf("成功写入后残留临时文件：%v", got)
	}
	// 非 Pretty 与 Pretty 的结构摘要一致。
	compact := tempPath(t, "compact.json")
	if _, err := Save(context.Background(), compact, snap, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	compactSnap, err := Load(compact, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if compactSnap.StructureDigest != snap.StructureDigest {
		t.Fatal("缩进不应影响结构摘要")
	}
	if compactSnap.ContentDigest != snap.ContentDigest {
		t.Fatal("缩进不应影响内容摘要（同一封存字节）")
	}
}

func TestSaveRecomputesDigestsForMutatedSnapshot(t *testing.T) {
	snap := fixtureSnapshot(t)
	stale := snap.Clone()
	stale.Relations[0].Columns[2].DataType = "citext"
	if stale.ContentDigest != snap.ContentDigest {
		t.Fatal("克隆体应继承旧摘要")
	}
	path := tempPath(t, "mutated.json")
	info, err := Save(context.Background(), path, stale, SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if info.ContentDigest == snap.ContentDigest {
		t.Fatal("结构变化后应重算摘要")
	}
	loaded, err := Load(path, Limits{})
	if err != nil {
		t.Fatalf("改结构后应可重新封存并读回: %v", err)
	}
	if loaded.StructureDigest == snap.StructureDigest {
		t.Fatal("结构变化后摘要应不同")
	}
	if info.ContentDigest != loaded.ContentDigest || info.StructureDigest != loaded.StructureDigest {
		t.Fatal("返回摘要与文件摘要不一致")
	}
}

func TestSaveKeepsOldFileOnConflictAndCancel(t *testing.T) {
	path := tempPath(t, "keep.json")
	if _, err := Save(context.Background(), path, fixtureSnapshot(t), SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	original := []byte(readFileString(t, path))
	other := sideSnapshot(t, sideConfig{rels: []Relation{relation("totally", column("id", 1, "uuid", false, ""))},
		at: timeNowForTest()})

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Save(canceled, path, other, SaveOptions{Overwrite: true}); err == nil {
		t.Fatal("已取消的上下文应拒绝写入")
	} else if !core.IsKind(err, core.ErrCanceled) && !errors.Is(err, context.Canceled) {
		t.Fatalf("取消应报 canceled，实际 %v", err)
	}
	if now := []byte(readFileString(t, path)); !bytes.Equal(original, now) {
		t.Fatal("取消写入后旧文件被改动")
	}
	if got := leftoverTemps(t, filepath.Dir(path)); len(got) != 0 {
		t.Fatalf("取消后残留临时文件：%v", got)
	}

	// 临时文件已写完、读回校验通过后取消：仍不得发布，旧目标与临时文件都要干净。
	lateCtx, lateCancel := context.WithCancel(context.Background())
	if _, err := Save(lateCtx, path, other, SaveOptions{Overwrite: true, beforePublish: lateCancel}); err == nil {
		t.Fatal("发布前取消应拒绝写入")
	} else if !core.IsKind(err, core.ErrCanceled) && !errors.Is(err, context.Canceled) {
		t.Fatalf("发布前取消应报 canceled，实际 %v", err)
	}
	if now := []byte(readFileString(t, path)); !bytes.Equal(original, now) {
		t.Fatal("发布前取消后旧文件被改动")
	}
	if got := leftoverTemps(t, filepath.Dir(path)); len(got) != 0 {
		t.Fatalf("发布前取消后残留临时文件：%v", got)
	}

	if _, err := Save(context.Background(), path, other, SaveOptions{}); err == nil {
		t.Fatal("目标已存在时应拒绝覆盖")
	} else {
		saveErrIs(t, err, ErrExists)
	}
	if now := []byte(readFileString(t, path)); !bytes.Equal(original, now) {
		t.Fatal("覆盖冲突后旧文件被改动")
	}
	if got := leftoverTemps(t, filepath.Dir(path)); len(got) != 0 {
		t.Fatalf("覆盖冲突后残留临时文件：%v", got)
	}

	if _, err := Save(context.Background(), path, other, SaveOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	replaced := []byte(readFileString(t, path))
	if bytes.Equal(original, replaced) || !bytes.Contains(replaced, []byte("totally")) {
		t.Fatal("覆盖写入未生效")
	}
	if got := leftoverTemps(t, filepath.Dir(path)); len(got) != 0 {
		t.Fatalf("覆盖后残留临时文件：%v", got)
	}
}

// 发布前校验（深度/字节/结构/摘要）失败时必须保留旧目标并清理临时文件。
func TestSaveValidatesBeforePublishKeepsOldTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "validated.json")
	if _, err := Save(context.Background(), path, fixtureSnapshot(t), SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	original := readFileString(t, path)
	other := sideSnapshot(t, sideConfig{rels: []Relation{relation("totally", column("id", 1, "uuid", false, ""))}})
	bigRels := manyRelations(3, 3)
	bigRels[0].Indexes = append(bigRels[0].Indexes, Index{Name: "ix_extra", Columns: []KeyColumn{{Name: "c000", Position: 1}}})
	big := sideSnapshot(t, sideConfig{rels: bigRels})
	for _, tc := range []struct {
		name   string
		snap   *Snapshot
		limits Limits
	}{
		{"深度", other, Limits{MaxDepth: 1}},
		{"字节", other, Limits{MaxFileBytes: 16}},
		{"关系数", big, Limits{MaxRelations: 1}},
		{"列数", big, Limits{MaxColumns: 1}},
		{"子对象数", big, Limits{MaxChildren: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Save(context.Background(), path, tc.snap, SaveOptions{Overwrite: true, Limits: tc.limits}); err == nil {
				t.Fatalf("%s 超限应被拒绝", tc.name)
			} else {
				saveErrIs(t, err, ErrOverLimit)
			}
			if got := readFileString(t, path); got != original {
				t.Fatalf("%s 超限后旧目标被改动", tc.name)
			}
			if got := leftoverTemps(t, dir); len(got) != 0 {
				t.Fatalf("%s 超限后残留临时文件：%v", tc.name, got)
			}
		})
	}
	// 外部临时目录同样清理。
	tempDir := t.TempDir()
	for _, tc := range []struct {
		name   string
		limits Limits
	}{{"深度", Limits{MaxDepth: 1}}, {"字节", Limits{MaxFileBytes: 16}}} {
		if _, err := Save(context.Background(), path, other, SaveOptions{Overwrite: true, TempDir: tempDir, Limits: tc.limits}); err == nil {
			t.Fatalf("%s 超限应被拒绝", tc.name)
		}
		if got := readFileString(t, path); got != original {
			t.Fatalf("%s 超限后旧目标被改动（外部临时目录）", tc.name)
		}
		if got := leftoverTemps(t, tempDir, dir); len(got) != 0 {
			t.Fatalf("%s 超限后残留临时文件：%v", tc.name, got)
		}
	}
}

// 发布失败（目标被读者独占）时旧字节保留，临时文件由 Save 清理。
func TestSavePublishFailureKeepsOldTarget(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("依赖 Windows 共享模式：os.Open 不放行 DELETE 共享")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "locked.json")
	if _, err := Save(context.Background(), path, fixtureSnapshot(t), SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	original := readFileString(t, path)
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	other := sideSnapshot(t, sideConfig{rels: []Relation{relation("totally", column("id", 1, "uuid", false, ""))}})
	if _, err := Save(context.Background(), path, other, SaveOptions{Overwrite: true}); err == nil {
		t.Fatal("目标被读者独占时发布应失败")
	}
	if got := readFileString(t, path); got != original {
		t.Fatal("发布失败后旧目标被改动")
	}
	if got := leftoverTemps(t, dir); len(got) != 0 {
		t.Fatalf("发布失败后残留临时文件：%v", got)
	}
}

// Overwrite=false 使用原子不覆盖：检查后目标被其他写者抢先创建时返回 ErrExists，
// 且保留对方字节；Overwrite=true 时才替换。
func TestSaveNoOverwriteLosesRaceWithoutClobbering(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "raced.json")
	sentinel := []byte(`{"owner":"other-writer"}`)
	race := func() {
		if err := os.WriteFile(target, sentinel, 0o600); err != nil {
			t.Fatalf("模拟并发写者失败: %v", err)
		}
	}
	if _, err := Save(context.Background(), target, fixtureSnapshot(t), SaveOptions{beforePublish: race}); err == nil {
		t.Fatal("目标被抢先创建时应拒绝覆盖")
	} else {
		saveErrIs(t, err, ErrExists)
	}
	if got := readFileString(t, target); got != string(sentinel) {
		t.Fatalf("并发写者字节被覆盖：%q", got)
	}
	if got := leftoverTemps(t, dir); len(got) != 0 {
		t.Fatalf("拒绝覆盖后残留临时文件：%v", got)
	}
	// 允许覆盖时，同一竞态下应发布成功并整体替换。
	info, err := Save(context.Background(), target, fixtureSnapshot(t), SaveOptions{Overwrite: true, beforePublish: race})
	if err != nil {
		t.Fatalf("允许覆盖时应发布成功: %v", err)
	}
	if info.Bytes == 0 || info.Bytes != info.ReadBackBytes {
		t.Fatalf("发布结果字节不一致：%+v", info)
	}
	if got := readFileString(t, target); got == string(sentinel) || !strings.Contains(got, info.SnapshotID) {
		t.Fatal("允许覆盖时未发布新快照")
	}
	if got := leftoverTemps(t, dir); len(got) != 0 {
		t.Fatalf("覆盖发布后残留临时文件：%v", got)
	}
}

func TestSaveUsesExternalTempDirAndCleansUp(t *testing.T) {
	snap := fixtureSnapshot(t)
	targetDir := t.TempDir()
	tempDir := t.TempDir()
	path := filepath.Join(targetDir, "snap.json")
	if _, err := Save(context.Background(), path, snap, SaveOptions{TempDir: tempDir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("目标文件缺失: %v", err)
	}
	if got := leftoverTemps(t, tempDir, targetDir); len(got) != 0 {
		t.Fatalf("临时目录未清理：%v", got)
	}
	// 目标目录不存在时按需创建。
	nested := filepath.Join(targetDir, "a", "b", "snap2.json")
	if _, err := Save(context.Background(), nested, snap, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(nested); err != nil {
		t.Fatalf("未创建上级目录: %v", err)
	}
}

func TestSaveRejectsBeforeTouchingDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "never.json")
	if _, err := Save(context.Background(), path, nil, SaveOptions{}); err == nil {
		t.Fatal("空快照应被拒绝")
	}
	if _, err := Save(context.Background(), "   ", fixtureSnapshot(t), SaveOptions{}); err == nil {
		t.Fatal("空路径应被拒绝")
	}
	broken := fixtureSnapshot(t)
	broken.Relations = append(broken.Relations, broken.Relations[0])
	if _, err := Save(context.Background(), path, broken, SaveOptions{}); err == nil {
		t.Fatal("重复对象应被拒绝")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("校验失败不应产生文件：%v", err)
	}
	if _, err := Save(context.Background(), path, fixtureSnapshot(t),
		SaveOptions{Limits: Limits{MaxFileBytes: 16}}); err == nil {
		t.Fatal("超出字节上限应被拒绝")
	} else {
		saveErrIs(t, err, ErrOverLimit)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("超限不应产生文件：%v", err)
	}
	if _, err := Save(context.Background(), path, fixtureSnapshot(t),
		SaveOptions{Limits: Limits{MaxRelations: 1}}); err == nil {
		t.Fatal("关系数超限应被拒绝")
	} else {
		saveErrIs(t, err, ErrOverLimit)
	}
	if got := leftoverTemps(t, dir); len(got) != 0 {
		t.Fatalf("拒绝路径残留临时文件：%v", got)
	}
}

func TestLoadClassifiesCorruptFiles(t *testing.T) {
	path := tempPath(t, "fixture.json")
	if _, err := Save(context.Background(), path, fixtureSnapshot(t), SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	original := []byte(readFileString(t, path))
	cases := []struct {
		name   string
		data   []byte
		target error
	}{
		{"非法 JSON", []byte("{not json"), ErrCorrupt},
		{"空文件", []byte(""), ErrCorrupt},
		{"尾部多余内容", append(append([]byte(nil), original...), []byte("\n{}")...), ErrCorrupt},
		{"未知字段", mutateJSON(t, original, func(doc map[string]any) { doc["surprise"] = 1 }), ErrCorrupt},
		{"摘要被篡改", mutateJSON(t, original, func(doc map[string]any) {
			doc["contentDigest"] = "sha256:" + strings.Repeat("0", 64)
		}), ErrCorrupt},
		{"缺少摘要", mutateJSON(t, original, func(doc map[string]any) { delete(doc, "contentDigest") }), ErrCorrupt},
		{"结构摘要不符", mutateJSON(t, original, func(doc map[string]any) {
			rels, _ := doc["relations"].([]any)
			first, _ := rels[0].(map[string]any)
			first["name"] = "orders-renamed"
			doc["relations"] = rels
		}), ErrCorrupt},
		{"缺少格式版本", mutateJSON(t, original, func(doc map[string]any) { delete(doc, "formatVersion") }), ErrUnknownVersion},
		{"版本过旧", mutateJSON(t, original, func(doc map[string]any) { doc["formatVersion"] = 0 }), ErrUnknownVersion},
		{"版本过新", mutateJSON(t, original, func(doc map[string]any) { doc["formatVersion"] = float64(FormatVersion + 1) }), ErrUnknownVersion},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := tempPath(t, "case.json")
			if err := os.WriteFile(file, tc.data, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(file, Limits{})
			if err == nil {
				t.Fatal("损坏文件应被拒绝")
			}
			if !core.IsKind(err, core.ErrStorage) {
				t.Fatalf("应报 storage 类错误：%v", err)
			}
			saveErrIs(t, err, tc.target)
		})
	}
	// 关系名为空属于结构非法，同样拒绝，但不归类为版本问题。
	invalidName := mutateJSON(t, original, func(doc map[string]any) {
		rels, _ := doc["relations"].([]any)
		first, _ := rels[0].(map[string]any)
		first["name"] = ""
		doc["relations"] = rels
	})
	file := tempPath(t, "invalid-name.json")
	if err := os.WriteFile(file, invalidName, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(file, Limits{}); err == nil {
		t.Fatal("非法对象名应被拒绝")
	} else if errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("不应归为版本问题：%v", err)
	}
	if _, err := Load(filepath.Dir(path), Limits{}); err == nil {
		t.Fatal("目录路径应被拒绝")
	} else {
		saveErrIs(t, err, ErrCorrupt)
	}
	if _, err := Load(filepath.Join(filepath.Dir(path), "absent.json"), Limits{}); err == nil {
		t.Fatal("缺失文件应报错")
	} else {
		saveErrIs(t, err, ErrMissing)
	}
}

func manyRelations(count, columns int) []Relation {
	out := make([]Relation, 0, count)
	for i := 0; i < count; i++ {
		cols := make([]Column, 0, columns)
		for j := 0; j < columns; j++ {
			cols = append(cols, column(fmt.Sprintf("c%03d", j), j+1, "character varying(64)", true, fmt.Sprintf("'v%03d'::text", j)))
		}
		rel := relation(fmt.Sprintf("table_%04d", i), cols...)
		rel.PrimaryKey = &Key{Name: fmt.Sprintf("pk_%04d", i), Columns: []KeyColumn{{Name: "c000", Position: 1}}}
		rel.Indexes = []Index{{Name: fmt.Sprintf("ix_%04d", i), Columns: []KeyColumn{{Name: "c001", Position: 1}}}}
		out = append(out, rel)
	}
	return out
}

func TestLoadEnforcesLimits(t *testing.T) {
	snap := fixtureSnapshot(t)
	path := tempPath(t, "limits.json")
	if _, err := Save(context.Background(), path, snap, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		limits Limits
	}{
		{"文件字节", Limits{MaxFileBytes: 64}},
		{"关系数", Limits{MaxRelations: 1}},
		{"列数", Limits{MaxColumns: 2}},
		{"子对象数", Limits{MaxChildren: 1}},
	} {
		if _, err := Load(path, tc.limits); err == nil {
			t.Fatalf("%s 超限应被拒绝", tc.name)
		} else {
			saveErrIs(t, err, ErrOverLimit)
		}
	}
	if _, err := Load(path, Limits{MaxChildren: -1, MaxFileBytes: -1}); err != nil {
		t.Fatalf("负值应视为不设上限: %v", err)
	}
	deep := tempPath(t, "deep.json")
	depth := strings.Repeat("[", 39)
	deepJSON := `{"formatVersion":1,"k":` + depth + "1" + strings.Repeat("]", 39) + "}"
	if err := os.WriteFile(deep, []byte(deepJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(deep, Limits{MaxDepth: 8}); err == nil {
		t.Fatal("超深 JSON 应被拒绝")
	} else {
		saveErrIs(t, err, ErrOverLimit)
	}
	if _, err := Load(deep, Limits{MaxDepth: 64}); err == nil {
		t.Fatal("深度合规后仍应因字段问题报错")
	} else if errors.Is(err, ErrOverLimit) {
		t.Fatalf("不应再报超限：%v", err)
	}
	big := sideSnapshot(t, sideConfig{rels: manyRelations(600, 30)})
	bigPath := tempPath(t, "big.json")
	info, err := Save(context.Background(), bigPath, big, SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if info.Bytes <= inspectReadLimit {
		t.Fatalf("夹具未足够大：%d 字节", info.Bytes)
	}
	loaded, err := Load(bigPath, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Relations) != 600 {
		t.Fatalf("默认上限下应完整读回：%d", len(loaded.Relations))
	}
}

func TestInspectReadsHeaderOnly(t *testing.T) {
	small := fixtureSnapshot(t)
	smallPath := tempPath(t, "small.json")
	if _, err := Save(context.Background(), smallPath, small, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	summary, err := Inspect(smallPath)
	if err != nil {
		t.Fatal(err)
	}
	if summary.FormatVersion != FormatVersion || summary.SnapshotID != small.SnapshotID || summary.Relations != 2 {
		t.Fatalf("头部清单不符：%+v", summary)
	}
	if summary.Driver != core.DriverPostgres || summary.Database != "sales" || summary.Schema != "public" {
		t.Fatalf("来源归属不符：%+v", summary)
	}
	if summary.ContentDigest != small.ContentDigest || summary.StructureDigest != small.StructureDigest {
		t.Fatalf("摘要未读出：%+v", summary)
	}
	if summary.CapturedAt == "" || summary.Bytes <= 0 || summary.Path != smallPath {
		t.Fatalf("文件信息不符：%+v", summary)
	}
	big := sideSnapshot(t, sideConfig{rels: manyRelations(600, 30)})
	bigPath := tempPath(t, "big.json")
	if _, err := Save(context.Background(), bigPath, big, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if stat.Size() <= inspectReadLimit {
		t.Fatalf("夹具未超过头部读取上限（%d 字节）", stat.Size())
	}
	bigSummary, err := Inspect(bigPath)
	if err != nil {
		t.Fatalf("超大快照应仍可只读头部: %v", err)
	}
	if bigSummary.SnapshotID != big.SnapshotID || bigSummary.Schema != "public" || bigSummary.Relations != 600 {
		t.Fatalf("头部信息不符：%+v", bigSummary)
	}
	if bigSummary.Bytes != stat.Size() {
		t.Fatalf("字节数不符：%+v", bigSummary)
	}
	// 摘要位于关系数组之后，超出头部上限时按未知处理，不得整体失败。
	if bigSummary.ContentDigest != "" {
		t.Fatalf("超大文件的头部读取不应包含摘要：%+v", bigSummary)
	}
	absent := filepath.Join(filepath.Dir(smallPath), "absent.json")
	if _, err := Inspect(absent); err == nil {
		t.Fatal("缺失文件应报错")
	} else {
		saveErrIs(t, err, ErrMissing)
	}
	junk := filepath.Join(filepath.Dir(smallPath), "junk.json")
	if err := os.WriteFile(junk, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(junk); err == nil {
		t.Fatal("非法 JSON 应报错")
	} else {
		saveErrIs(t, err, ErrCorrupt)
	}
	if _, err := Inspect(filepath.Dir(smallPath)); err == nil {
		t.Fatal("目录应被拒绝")
	} else {
		saveErrIs(t, err, ErrCorrupt)
	}
	versionPath := tempPath(t, "future.json")
	data := mutateJSON(t, []byte(readFileString(t, smallPath)), func(doc map[string]any) { doc["formatVersion"] = float64(42) })
	if err := os.WriteFile(versionPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(versionPath); err == nil {
		t.Fatal("更高格式版本应显式报错")
	} else {
		saveErrIs(t, err, ErrUnknownVersion)
	}
}

func TestSnapshotFileCarriesNoCredentialsOrRows(t *testing.T) {
	snap := fixtureSnapshot(t)
	path := tempPath(t, "clean.json")
	if _, err := Save(context.Background(), path, snap, SaveOptions{Pretty: true}); err != nil {
		t.Fatal(err)
	}
	data := strings.ToLower(readFileString(t, path))
	for _, forbidden := range []string{
		"password", "passw0rd", "secret", "credential", "host", "localhost", "127.0.0.1", "5432",
		"asset-1", "port", "uservalue", "connection", "tls", "row", "insert ", "select ",
	} {
		if strings.Contains(data, forbidden) {
			t.Fatalf("快照文件包含疑似越界内容 %q", forbidden)
		}
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readFileString(t, path)), &envelope); err != nil {
		t.Fatal(err)
	}
	for key := range envelope {
		switch key {
		case "formatVersion", "snapshotId", "capturedAt", "source", "scope", "coverage", "stats", "relations", "contentDigest", "structureDigest":
		default:
			t.Fatalf("快照出现未知顶层字段 %q", key)
		}
	}
	var source map[string]json.RawMessage
	if err := json.Unmarshal(envelope["source"], &source); err != nil {
		t.Fatal(err)
	}
	for key := range source {
		switch key {
		case "driver", "engineVersion", "database", "catalogIdentity", "identifierRule", "collation", "consistencyMode", "providerOp":
		default:
			t.Fatalf("source 出现越界字段 %q", key)
		}
	}
}

func TestSealForSaveIsPureAndCanonicalStructureBytesAreStable(t *testing.T) {
	snap := fixtureSnapshot(t)
	sealed, err := SealForSave(snap)
	if err != nil {
		t.Fatal(err)
	}
	if sealed.ContentDigest != snap.ContentDigest || sealed.StructureDigest != snap.StructureDigest {
		t.Fatal("同一快照重复封存应产生同一摘要")
	}
	sealed.Relations[0].Columns[0].Name = "mutated"
	if snap.Relations[0].Columns[0].Name != "id" {
		t.Fatal("SealForSave 应返回副本")
	}
	first, err := CanonicalStructureBytes(snap)
	if err != nil {
		t.Fatal(err)
	}
	reordered := sideSnapshot(t, sideConfig{rels: reverseRelations(fixtureRelations(t)), at: snap.CapturedAt})
	second, err := CanonicalStructureBytes(reordered)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("同一结构在不同采集顺序下产生了不同结构字节：\n%s\n%s", first, second)
	}
	if DigestOfBytes(first) != snap.StructureDigest {
		t.Fatal("结构摘要应等于结构投影字节的摘要")
	}
	// 采集时间与引擎版本不得进入结构字节。
	if bytes.Contains(first, []byte("capturedAt")) || bytes.Contains(first, []byte("engineVersion")) {
		t.Fatal("结构投影混入了时间或引擎字段")
	}
	if _, err := CanonicalStructureBytes(nil); err == nil {
		t.Fatal("空快照应报错")
	}
}
