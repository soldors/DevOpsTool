package oracle

import (
	"errors"
	"opstool/internal/core"
	"strings"
	"testing"
)

func TestSQLInvalidDetail(t *testing.T) {
	for _, msg := range []string{"ORA-00900: 标识符", "ORA-00904: 标识符", "ORA-00918: 标识符", "ORA-00923: 标识符", "ORA-00933: 标识符", "ORA-00936: 标识符", "ORA-00972: 标识符", "ORA-01722: 标识符", "ORA-01861: 标识符", "ORA-00001: 标识符"} {
		got := classify(errors.New(msg+" bad_key private123"), "run", core.Secrets{"password": "private123"}).(*core.Error)
		if got.Kind != core.ErrInvalid || !strings.Contains(got.Message, "bad_key") || strings.Contains(got.Message, "private123") {
			t.Fatal(got)
		}
	}
}
