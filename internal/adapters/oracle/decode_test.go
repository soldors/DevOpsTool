package oracle

import (
	go_ora "github.com/sijms/go-ora/v2"
	"testing"
)

func TestCellDecodesOracleClobAndBlob(t *testing.T) {
	clob := cell(go_ora.Clob{String: "中文", Valid: true}, "CLOB")
	if clob.Text != "中文" {
		t.Fatalf("clob=%+v", clob)
	}
	if invalid := cell(go_ora.Clob{Valid: false}, "CLOB"); invalid.Text != "" {
		t.Fatalf("invalid clob=%+v", invalid)
	}
	blob := cell(go_ora.Blob{Data: []byte{1, 2, 3}}, "BLOB")
	if blob.Text != "0x010203" {
		t.Fatalf("blob=%+v", blob)
	}
}
