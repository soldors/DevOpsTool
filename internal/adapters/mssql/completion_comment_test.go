package mssql

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestCompletionFallbackLogRedactsSecrets(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	secret := "topsecret-password"
	connector := &completionConnector{err: errors.New("permission denied password=" + secret)}
	adapter, db := completionAdapter(connector)
	defer db.Close()
	_, err := adapter.Complete(context.Background(), core.Target{Driver: core.DriverMSSQL, Database: "demo"}, core.Secrets{"password": secret}, browse.CompletionRequest{
		List: browse.CompletionColumns, Schema: "dbo", Table: "items",
	})
	if err == nil || !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("fallback error: %v", err)
	}
	if strings.Contains(output.String(), secret) || strings.Contains(err.Error(), secret) {
		t.Fatalf("completion fallback leaked a secret: log=%q err=%v", output.String(), err)
	}
}

func TestCompletionColumnsCommentQueryShape(t *testing.T) {
	q, _, err := completionQueryWithComments("demo", browse.CompletionRequest{List: browse.CompletionColumns, Schema: "dbo", Table: "biz_visit_info"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sys.extended_properties", "MS_Description", "ep.class = 1", "ISNULL(CONVERT(nvarchar(4000), ep.value), N''"} {
		if !strings.Contains(q, want) {
			t.Fatalf("列补全查询缺少 %q:\n%s", want, q)
		}
	}
	base, _, err := completionQueryWithComments("demo", browse.CompletionRequest{List: browse.CompletionColumns, Schema: "dbo", Table: "biz_visit_info"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(base, "extended_properties") {
		t.Fatalf("降级查询仍包含扩展属性 JOIN:\n%s", base)
	}
	if !strings.Contains(base, "CAST(N'' AS nvarchar(4000))") {
		t.Fatalf("降级查询未保留空注释列:\n%s", base)
	}
}
