package mssql

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestFormatCellTypes(t *testing.T) {
	guidBytes := []byte{0x33, 0x22, 0x11, 0x00, 0x55, 0x44, 0x77, 0x66, 0x88, 0x99, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}
	cases := []struct {
		value    any
		typeName string
		want     string
	}{
		{nil, "NVARCHAR", "NULL"},
		{[]byte("123.45"), "DECIMAL", "123.45"},
		{[]byte("9"), "MONEY", "9"},
		{guidBytes, "UNIQUEIDENTIFIER", "00112233-4455-6677-8899-AABBCCDDEEFF"},
		{true, "BIT", "true"},
		{int64(42), "INT", "42"},
		{[]byte("中文文本"), "NVARCHAR", "中文文本"},
		{[]byte{0xDE, 0xAD, 0xBE, 0xEF}, "VARBINARY", "0xDEADBEEF"},
		{time.Date(2026, 11, 28, 1, 30, 0, 0, time.Local), "DATETIME", "2026-11-28 01:30:00"},
	}
	for _, tc := range cases {
		got := formatCell(tc.value, tc.typeName)
		if got.Text != tc.want {
			t.Fatalf("formatCell(%v,%s)=%q want %q", tc.value, tc.typeName, got.Text, tc.want)
		}
	}
}

func TestHexPreviewTruncatesLongValues(t *testing.T) {
	long := make([]byte, 100)
	text := hexPreview(long)
	if !strings.Contains(text, "100 字节") || !strings.HasPrefix(text, "0x") {
		t.Fatalf("long binary preview=%q", text)
	}
	short := hexPreview([]byte{1, 2, 3})
	if short != "0x010203" {
		t.Fatalf("short preview=%q", short)
	}
}

func TestConnStringUsesTargetDatabase(t *testing.T) {
	target := core.Target{Driver: core.DriverMSSQL, Host: "10.0.0.5", Port: 1433,
		Database: "IcsHis6", ConnectUser: "sa"}
	dsn, err := ConnString(target, core.Secrets{"password": "p"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "database=\"IcsHis6\"") {
		t.Fatalf("DSN 未包含目标库: %s", dsn)
	}
	master := target
	master.Database = "master"
	if poolKey(target, nil) == poolKey(master, nil) {
		t.Fatal("不同数据库的连接池键必须不同")
	}
}
