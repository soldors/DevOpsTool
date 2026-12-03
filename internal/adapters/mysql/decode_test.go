package mysql

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestCellDecodesTextBytesAndMarksBinary(t *testing.T) {
	text := cell([]byte("中文"), "VARCHAR")
	if text.Text != "中文" || text.Value != "中文" {
		t.Fatalf("text=%+v", text)
	}
	blob := cell([]byte{0xDE, 0xAD, 0xBE, 0xEF}, "BLOB")
	if !strings.HasPrefix(blob.Text, "0xdeadbeef") {
		t.Fatalf("blob=%+v", blob)
	}
	if nul := cell(nil, "VARCHAR"); nul.Text != "" || nul.Value != nil {
		t.Fatalf("null=%+v", nul)
	}
	var _ core.Cell
}
