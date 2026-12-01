package schemacmp

import (
	"context"
	"testing"
)

func TestSaveLoadCompareOfflineFlow(t *testing.T) {
	left := sideSnapshot(t, sideConfig{rels: []Relation{
		relation("a", column("id", 1, "integer", false, "")),
		relation("b", column("id", 1, "bigint", false, "")),
	}})
	right := sideSnapshot(t, sideConfig{rels: []Relation{
		relation("a", column("id", 1, "integer", false, "")),
		relation("b", column("id", 1, "bigint", true, ""), column("c", 2, "text", true, "")),
	}})
	leftPath, rightPath := tempPath(t, "left.json"), tempPath(t, "right.json")
	if _, err := Save(context.Background(), leftPath, left, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(context.Background(), rightPath, right, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	reloadedLeft, err := Load(leftPath, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	reloadedRight, err := Load(rightPath, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	offline := mustCompare(t, reloadedLeft, reloadedRight)
	direct := mustCompare(t, left, right)
	if offline.Summary != direct.Summary {
		t.Fatalf("离线对照与内存对照不一致：%+v vs %+v", offline.Summary, direct.Summary)
	}
	if offline.Left.SnapshotID != left.SnapshotID || offline.Right.ContentDigest != right.ContentDigest {
		t.Fatal("对照两侧身份应来自文件")
	}
	b := relDiff(t, offline, "b")
	if b.Kind != ChangeModified {
		t.Fatalf("b 应为 modified：%+v", b)
	}
	if !findChange(t, b, SideColumns, "presence", "c").Proven {
		t.Fatal("两份完整快照之间的新增列应可判定")
	}
	if hasFields(b, SideColumns) != 2 {
		t.Fatalf("b 应只有 nullable+presence 两条：%+v", b.Changes)
	}
}
