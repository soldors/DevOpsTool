package ssh

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCommitNewFileConcurrent(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "result")
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, value := range []string{"first", "second"} {
		src := filepath.Join(dir, value)
		if err := os.WriteFile(src, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
		go func() {
			<-start
			results <- commitNewFile(src, dst)
		}()
	}
	close(start)
	var committed, rejected int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			committed++
		case errors.Is(err, os.ErrExist):
			rejected++
		default:
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(dst)
	if committed != 1 || rejected != 1 || err != nil || (string(data) != "first" && string(data) != "second") {
		t.Fatalf("commits=%d rejected=%d result=%q err=%v", committed, rejected, data, err)
	}
}
