package sqltext

import (
	"strings"
	"testing"
)

func TestProcedureCloneSQLKeepsBodyAndCreatesNewObject(t *testing.T) {
	for _, tt := range []struct{ dialect, source string }{
		{"mssql", "CREATE OR ALTER PROC [a].[Get]]Data] AS SELECT 1"},
		{"postgres", `CREATE OR REPLACE PROCEDURE "a"."Get]Data"() LANGUAGE SQL AS $$ SELECT 1 $$;`},
		{"oracle", `CREATE OR REPLACE EDITIONABLE PROCEDURE "a"."Get]Data" AS BEGIN NULL; END;`},
		{"mysql", "CREATE DEFINER=`root`@`localhost` PROCEDURE `a`.`Get]Data`() SELECT 1"},
	} {
		got, err := ProcedureCloneSQL(tt.source, tt.dialect, "a", "Get]Data", "copy")
		if err != nil || !strings.HasPrefix(got, "CREATE PROCEDURE ") || !strings.Contains(got, "copy") || strings.Contains(got, "DEFINER") || strings.Contains(got, "OR ALTER") {
			t.Fatalf("%s: %s, %v", tt.dialect, got, err)
		}
	}
	if _, err := ProcedureCloneSQL("CREATE PROCEDURE [other].[p] AS SELECT 1", "mssql", "a", "p", "copy"); err == nil {
		t.Fatal("unexpected source schema was accepted")
	}
}
