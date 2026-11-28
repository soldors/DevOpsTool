package mssql

import (
	"errors"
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
	_ = errors.Is
}
