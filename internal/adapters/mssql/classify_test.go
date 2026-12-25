package mssql

import (
	"fmt"
	"strings"
	"testing"

	msdriver "github.com/microsoft/go-mssqldb"

	"opstool/internal/core"
)

func TestClassifySurfacesServerErrorNumber(t *testing.T) {
	err := error(msdriver.Error{Number: 208, LineNo: 1, Message: "Invalid object name 'biz_visit_info'."})
	ce := classify(err, "mssql.run", nil)
	if ce == nil {
		t.Fatal("nil error")
	}
	if !strings.Contains(ce.Message, "208") || !strings.Contains(ce.Message, "biz_visit_info") {
		t.Fatalf("错误文案缺少编号或对象: %q", ce.Message)
	}
	if ce.Kind != core.ErrInvalid {
		t.Fatalf("kind=%q 期望 invalid", ce.Kind)
	}
}

func TestClassifyChineseSQLServer(t *testing.T) {
	for _, tc := range []struct {
		n   int32
		msg string
		k   core.ErrorKind
	}{
		{207, "列名 'invalid' 无效。", core.ErrInvalid},
		{208, "对象名 'foo' 无效。", core.ErrInvalid},
		{102, "',' 附近有语法错误。", core.ErrInvalid},
		{229, "权限被拒绝。", core.ErrPermission},
		{1205, "死锁。", core.ErrTimeout},
		{18452, "登录失败。", core.ErrAuth},
		{4060, "数据库不存在。", core.ErrNotFound},
	} {
		e := msdriver.Error{Number: tc.n, LineNo: 1, Message: tc.msg + " hideMe"}
		got := classify(e, "mssql.run", core.Secrets{"password": "hideMe"})
		if got.Kind != tc.k || !strings.Contains(got.Message, fmt.Sprintf("SQL Server 错误 %d（第 1 行）：%s", tc.n, tc.msg)) || strings.Contains(got.Message, "hideMe") {
			t.Fatalf("%d: %v", tc.n, got)
		}
	}
	first := msdriver.Error{Number: 207, LineNo: 1, Message: "列名 'timeout' 无效。"}
	last := msdriver.Error{Number: 3621, LineNo: 2, Message: "语句已终止。"}
	last.All = []msdriver.Error{first, last}
	got := classify(&last, "mssql.run", nil)
	if got.Kind != core.ErrInvalid || !strings.Contains(got.Message, first.Message) || strings.Count(got.Message, last.Message) != 1 {
		t.Fatal(got)
	}
}
