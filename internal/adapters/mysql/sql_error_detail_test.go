package mysql

import (
	"errors"
	"opstool/internal/core"
	"strings"
	"testing"
)

func TestSQLInvalidDetail(t *testing.T) {
	for _, msg := range []string{"Error 1054: 未知列", "Error 1064: 语法", "Error 1146: 表", "Error 1052: 列", "Error 1062: 重复", "Error 3065: 排序", "unknown column"} {
		got := classify(errors.New(msg+" bad_key private123"), "run", core.Secrets{"password": "private123"}).(*core.Error)
		if got.Kind != core.ErrInvalid || !strings.Contains(got.Message, "bad_key") || strings.Contains(got.Message, "private123") {
			t.Fatal(got)
		}
	}
}
