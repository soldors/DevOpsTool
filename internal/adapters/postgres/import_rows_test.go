package postgres

import (
	"context"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestImportRowsRejectsContinueOnErrorBeforeConnect(t *testing.T) {
	_, err := New().ImportRows(context.Background(), core.Target{}, core.Secrets{}, `"public"."t"`, []string{"id"}, [][]string{{"1"}}, 1, true, true, nil)
	if err == nil || !core.IsKind(err, core.ErrInvalid) || !strings.Contains(err.Error(), "continueOnError") {
		t.Fatalf("err=%v", err)
	}
}
