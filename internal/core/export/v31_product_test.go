package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

func TestV31C31ProductChain(t *testing.T) {
	t.Run("C3294", func(t *testing.T) { testV31C3294(t) })
}

func testV31C3294(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "retry.csv")
	before := c9WriteOldTarget(t, path)
	service, events := c9NewService()
	var closeCalls int
	service.closeFile = func(file *os.File) error {
		closeCalls++
		closeErr := file.Close()
		if closeCalls == 1 {
			return errors.New("inject: close condition")
		}
		return closeErr
	}
	request := Request{TargetPath: path, Snapshot: snap([][]string{{"retry"}}, core.Column{Name: "value"}), IncludeHeader: true}
	failedID, err := service.Start(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	failed := c9WaitTerminal(t, events, failedID)
	if failed.State != "failed" || !core.IsKind(failed.Err, core.ErrStorage) {
		t.Fatalf("injected close terminal=%+v", failed)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)

	retryID, err := service.Start(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	succeeded := c9WaitTerminal(t, events, retryID)
	service.Close()
	if succeeded.State != "succeeded" || retryID == failedID {
		t.Fatalf("retry terminal=%+v id=%q", succeeded, retryID)
	}
	got := c9ReadFile(t, path)
	want := append([]byte{0xEF, 0xBB, 0xBF}, []byte("value\r\nretry\r\n")...)
	if !bytes.Equal(got, want) {
		t.Fatalf("retry bytes=%x want=%x", got, want)
	}
	if closeCalls != 2 {
		t.Fatalf("close calls=%d", closeCalls)
	}
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("failed_id=%s retry_id=%s close_calls=2 old_preserved=true retry_sha256=%x", failedID, retryID, sha256.Sum256(got))
}
