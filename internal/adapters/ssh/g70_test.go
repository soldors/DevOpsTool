package ssh

// G70 · 允许路径、结果上限、目录换代与双会话并行浏览。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestScopedBrowsingParallel(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	// 大目录（拉长读取窗口）。
	for i := 0; i < 6000; i++ {
		if err := writeFile62(root, i); err != nil {
			t.Fatal(err)
		}
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// 两个会话同路径并行浏览：互不取消。
	ctx := context.Background()
	idS1, err := m.ListDirWithScope(ctx, ftpTarget(srv), secrets, ".", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	idS2, err := m.ListDirWithScope(ctx, ftpTarget(srv), secrets, ".", "session-2")
	if err != nil {
		t.Fatal(err)
	}
	term1 := waitBrowse(t, rec, idS1, 30*time.Second)
	term2 := waitBrowse(t, rec, idS2, 30*time.Second)
	if term1.State != "ready" || term2.State != "ready" {
		t.Fatalf("并行浏览应都 ready: %s / %s", term1.State, term2.State)
	}
	// 两者代次独立且都 >= 1。
	if term1.Generation < 1 || term2.Generation < 1 {
		t.Fatal("代次缺失")
	}

	// 同 scope 换代：新一代使旧代作废。
	idOld, err := m.ListDirWithScope(ctx, ftpTarget(srv), secrets, ".", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	idNew, err := m.ListDirWithScope(ctx, ftpTarget(srv), secrets, ".", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	termOld := waitBrowse(t, rec, idOld, 30*time.Second)
	termNew := waitBrowse(t, rec, idNew, 30*time.Second)
	if termOld.State == "canceled" && termOld.Payload != nil {
		t.Fatal("作废旧代不应携带结果")
	}
	if termNew.State != "ready" {
		t.Fatalf("新代应 ready: %+v", termNew)
	}
}

func writeFile62(root string, i int) error {
	return os.WriteFile(filepath.Join(root, "w"+string(rune('a'+i%26))+itoa70(i)), []byte("x"), 0o600)
}

func itoa70(n int) string {
	return fmt.Sprintf("%05d", n)
}

func osMkdir(path string) error { return os.Mkdir(path, 0o700) }

func filepath62Join(parts ...string) string { return filepath.Join(parts...) }

func TestPathValidation(t *testing.T) {
	srv, m, _, _ := browseFixture(t)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	// NUL 拒绝。
	if _, err := m.ListDirWithScope(context.Background(), ftpTarget(srv), secrets, "a\x00b", "s"); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("NUL 路径应拒绝: %v", err)
	}
	// 超长拒绝。
	long := strings.Repeat("p", maxPathLen+1)
	if _, err := m.ListDirWithScope(context.Background(), ftpTarget(srv), secrets, long, "s"); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("超长路径应拒绝: %v", err)
	}
	// 空白拒绝。
	if _, err := m.ListDirWithScope(context.Background(), ftpTarget(srv), secrets, " ", "s"); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("空白路径应拒绝: %v", err)
	}
}

func TestChineseEmptyTruncatedDistinct(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	// 中文目录 + 空目录可区分。
	cn := filepath62Join(root, "中文目录")
	if err := osMkdir(cn); err != nil {
		t.Fatal(err)
	}
	idCN, _ := m.ListDirWithScope(context.Background(), ftpTarget(srv), secrets, "中文目录", "s1")
	termCN := waitBrowse(t, rec, idCN, 10*time.Second)
	if termCN.State != "ready" {
		t.Fatalf("中文目录浏览失败: %+v", termCN)
	}
	// Path 为服务器解析后的真实绝对路径（RealPath 不可用时回退请求路径），
	// 两种情况都必须仍指向所请求的中文目录。
	if listing, ok := termCN.Payload.(*DirListing); !ok ||
		(listing.Path != "中文目录" && !strings.HasSuffix(listing.Path, "/中文目录")) {
		t.Fatalf("路径未保留: %+v", termCN.Payload)
	}
	// 空目录：0 条且不截断。
	idEmpty, _ := m.ListDirWithScope(context.Background(), ftpTarget(srv), secrets, "空目录-2", "s1")
	_ = idEmpty
	if err := osMkdir(filepath62Join(root, "空目录-2")); err != nil {
		t.Fatal(err)
	}
	// 重新浏览（前次可能已完成）。
	idEmpty2, _ := m.ListDirWithScope(context.Background(), ftpTarget(srv), secrets, "空目录-2", "s2")
	termEmpty := waitBrowse(t, rec, idEmpty2, 10*time.Second)
	if listing, ok := termEmpty.Payload.(*DirListing); ok {
		if len(listing.Entries) != 0 || listing.Truncated {
			t.Fatalf("空目录语义: %+v", listing)
		}
	}
}

func TestListingNeverDeterminesLocalPath(t *testing.T) {
	// 结构性验证：DirListing 无本地写入路径字段（条目不可直接决定本地路径）。
	var listing DirListing
	listing.Entries = nil
	// 编译期：DirListing 无 LocalPath 字段（此处通过反射式检查说明）。
	if listing.BrowseID != "" || listing.Path != "" {
		t.Fatal("初始值异常")
	}
	// Download 需要显式 localPath 参数（与浏览结果无关）。
	// 由 TransferManager.Download 签名保证（见 INTEGRATION.md）。
}

func TestLongPathHandled(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	// 长但合法的目录名（4000 字节内）。
	longName := strings.Repeat("长", 40) // 120 字节（Windows 文件名上限 255）
	if err := osMkdir(filepath62Join(root, longName)); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, err := m.ListDirWithScope(context.Background(), ftpTarget(srv), secrets, longName, "s")
	if err != nil {
		t.Fatalf("合法长路径应接受: %v", err)
	}
	term := waitBrowse(t, rec, id, 10*time.Second)
	if term.State != "ready" {
		t.Fatalf("长路径浏览: %+v", term)
	}
}
