package sqlident

import (
	"strings"
	"testing"
)

func spec(dialect, schema, pkg, name string, params []ProcParamSpec, vals map[string]ProcArgValue) ProcCallSpec {
	return ProcCallSpec{Dialect: dialect, Schema: schema, Package: pkg, Name: name, Params: params, Values: vals}
}

func TestBuildProcExecSQL_MSSQL_Out(t *testing.T) {
	got, err := BuildProcExecSQL(spec("mssql", "dbo", "", "GetOrders",
		[]ProcParamSpec{{Name: "id", Direction: "IN", DataType: "int"}, {Name: "total", Direction: "OUT", DataType: "int"}},
		map[string]ProcArgValue{"id": {Name: "id", Value: "42"}, "total": {Name: "total"}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DECLARE @total int;", "EXEC [dbo].[GetOrders]", "@id = 42", "@total = @total OUTPUT", "SELECT @total AS [total];"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestBuildProcExecSQL_MSSQL_StringEscape(t *testing.T) {
	got, err := BuildProcExecSQL(spec("mssql", "dbo", "", "P",
		[]ProcParamSpec{{Name: "n", Direction: "IN", DataType: "nvarchar(50)"}},
		map[string]ProcArgValue{"n": {Name: "n", Value: "O'Brien"}}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "'O''Brien'") {
		t.Fatalf("quote not escaped:\n%s", got)
	}
}

func TestBuildProcExecSQL_NumericInvalid(t *testing.T) {
	_, err := BuildProcExecSQL(spec("mssql", "dbo", "", "P",
		[]ProcParamSpec{{Name: "n", Direction: "IN", DataType: "int"}},
		map[string]ProcArgValue{"n": {Name: "n", Value: "abc"}}))
	if err == nil {
		t.Fatal("expected numeric validation error")
	}
}

func TestBuildProcExecSQL_Null(t *testing.T) {
	got, _ := BuildProcExecSQL(spec("mssql", "dbo", "", "P",
		[]ProcParamSpec{{Name: "n", Direction: "IN", DataType: "int"}},
		map[string]ProcArgValue{"n": {Name: "n", Null: true}}))
	if !strings.Contains(got, "= NULL") {
		t.Fatalf("expected NULL literal:\n%s", got)
	}
}

func TestBuildProcExecSQL_OraclePackage(t *testing.T) {
	got, err := BuildProcExecSQL(spec("oracle", "HR", "EMP_PKG", "RAISE_SAL",
		[]ProcParamSpec{{Name: "P_ID", Direction: "IN", DataType: "NUMBER"}},
		map[string]ProcArgValue{"P_ID": {Name: "P_ID", Value: "100"}}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `BEGIN`) || !strings.Contains(got, `"HR"."EMP_PKG"."RAISE_SAL"(100)`) || !strings.Contains(got, "END;") {
		t.Fatalf("oracle block wrong:\n%s", got)
	}
}

func TestBuildProcExecSQL_OracleIdentEscape(t *testing.T) {
	got, _ := BuildProcExecSQL(spec("oracle", `Sch"ema`, "", `P"roc`,
		[]ProcParamSpec{{Name: "a", Direction: "IN", DataType: "NUMBER"}},
		map[string]ProcArgValue{"a": {Name: "a", Value: "1"}}))
	if !strings.Contains(got, `"Sch""ema"."P""roc"`) {
		t.Fatalf("ident not escaped:\n%s", got)
	}
}

func TestBuildProcExecSQL_MySQL(t *testing.T) {
	got, err := BuildProcExecSQL(spec("mysql", "shop", "", "doThing",
		[]ProcParamSpec{{Name: "a", Direction: "IN", DataType: "int"}, {Name: "b", Direction: "OUT", DataType: "varchar(10)"}},
		map[string]ProcArgValue{"a": {Name: "a", Value: "5"}, "b": {Name: "b"}}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "CALL `shop`.`doThing`(5, @b);") {
		t.Fatalf("mysql call wrong:\n%s", got)
	}
}

func TestBuildProcExecSQL_Postgres(t *testing.T) {
	got, err := BuildProcExecSQL(spec("postgres", "public", "", "proc1",
		[]ProcParamSpec{{Name: "x", Direction: "IN", DataType: "integer"}},
		map[string]ProcArgValue{"x": {Name: "x", Value: "9"}}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `CALL "public"."proc1"(9);`) {
		t.Fatalf("pg call wrong:\n%s", got)
	}
}

func TestBuildProcExecSQL_OracleOut(t *testing.T) {
	got, err := BuildProcExecSQL(spec("oracle", "HR", "", "CALC",
		[]ProcParamSpec{
			{Name: "P_IN", Direction: "IN", DataType: "NUMBER"},
			{Name: "P_OUT", Direction: "OUT", DataType: "VARCHAR2(4000)"},
			{Name: "P_INOUT", Direction: "INOUT", DataType: "NUMBER"},
		},
		map[string]ProcArgValue{
			"P_IN":    {Name: "P_IN", Value: "1"},
			"P_INOUT": {Name: "P_INOUT", Value: "100"},
		}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"DECLARE",
		"v_P_OUT VARCHAR2(4000);",
		"v_P_INOUT NUMBER := 100;",
		`"HR"."CALC"(1, v_P_OUT, v_P_INOUT)`,
		"BEGIN",
		"END;",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "/* ") && strings.Contains(got, " OUT */ NULL") {
		t.Fatalf("OUT still passed as NULL literal:\n%s", got)
	}
}

func TestBuildProcExecSQL_OracleRefCursorOut(t *testing.T) {
	got, err := BuildProcExecSQL(spec("oracle", "HR", "", "GET_ROWS",
		[]ProcParamSpec{{Name: "P_CUR", Direction: "OUT", DataType: "SYS_REFCURSOR"}},
		map[string]ProcArgValue{}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "DECLARE") || !strings.Contains(got, "v_P_CUR SYS_REFCURSOR;") ||
		!strings.Contains(got, `"HR"."GET_ROWS"(v_P_CUR)`) {
		t.Fatalf("ref cursor OUT wrong:\n%s", got)
	}
}

func TestBuildProcExecSQL_NoParams(t *testing.T) {
	got, err := BuildProcExecSQL(spec("postgres", "public", "", "proc0", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `CALL "public"."proc0"();`) {
		t.Fatalf("no-param call wrong:\n%s", got)
	}
}
