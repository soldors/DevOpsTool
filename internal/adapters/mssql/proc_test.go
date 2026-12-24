package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"strings"
	"testing"
)

func TestFormatMSSQLParamType(t *testing.T) {
	cases := []struct {
		name      string
		typ       string
		maxLen    int64
		precision int
		scale     int
		want      string
	}{
		{"nvarchar 100 bytes -> 50", "nvarchar", 100, 0, 0, "nvarchar(50)"},
		{"nchar 20 -> 10", "nchar", 20, 0, 0, "nchar(10)"},
		{"nvarchar -1 -> MAX", "nvarchar", -1, 0, 0, "Nvarchar(MAX)"},
		{"varchar -1 -> MAX", "varchar", -1, 0, 0, "varchar(MAX)"},
		{"varchar 80", "varchar", 80, 0, 0, "varchar(80)"},
		{"decimal 18,4", "decimal", 0, 18, 4, "decimal(18,4)"},
		{"int passthrough", "int", 0, 0, 0, "int"},
		{"datetime2(7)", "datetime2", 0, 0, 7, "datetime2(7)"},
	}
	for _, tc := range cases {
		got := formatMSSQLParamType(tc.typ, tc.maxLen, tc.precision, tc.scale)
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestProcParamsQuery(t *testing.T) {
	for _, schema := range []string{" dbo ", ""} {
		q, args := procParamsQuery(browse.ProcRequest{Schema: schema, Name: "odd'name"})
		if strings.Contains(q, "OBJECT_ID(") || strings.Contains(q, "EXISTS") || strings.Contains(q, "odd'name") || strings.Contains(q, "sc.name = @schema") != (schema != "") {
			t.Fatal(q)
		}
		for _, part := range []string{"FROM sys.procedures", "JOIN sys.schemas", "JOIN sys.parameters", "JOIN sys.types", "o.is_ms_shipped = 0", "o.name = @name", "p.parameter_id > 0", "ORDER BY p.parameter_id", "OPTION (RECOMPILE)"} {
			if !strings.Contains(q, part) {
				t.Fatal(part, q)
			}
		}
		if args[0].(sql.NamedArg).Value != "odd'name" || (schema != "" && args[1].(sql.NamedArg).Value != "dbo") {
			t.Fatal(args)
		}
	}
}

type procFailConnector struct {
	poolConnector
	failure error
}
type procFailConn struct {
	*poolConn
	failure error
}

func (c *procFailConnector) Connect(context.Context) (driver.Conn, error) {
	return &procFailConn{&poolConn{owner: &c.poolConnector}, c.failure}, nil
}
func (c *procFailConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return nil, c.failure
}

func TestProcCatalogEvictsFailedPool(t *testing.T) {
	for _, tc := range []struct {
		err  error
		keep bool
	}{{context.DeadlineExceeded, false}, {errors.New("tcp: connection reset"), false}, {errors.New("permission denied"), true}} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			installPoolOpener(t, func(string) (*sql.DB, error) { return sql.OpenDB(&procFailConnector{failure: tc.err}), nil })
			a := &Adapter{}
			target, s, req := poolTarget("proc-test"), core.Secrets{"password": "fixture"}, browse.ProcRequest{Name: "sample"}
			for i := 0; i < 3; i++ {
				var err error
				switch i {
				case 0:
					_, err = a.ProcedureParams(context.Background(), target, s, req)
				case 1:
					_, err = a.ListProcedures(context.Background(), target, s, req)
				case 2:
					_, _, err = a.ListProceduresWithParams(context.Background(), target, s, req)
				}
				if !errors.Is(err, tc.err) || (poolSnapshot().Count != 0) != tc.keep {
					t.Fatalf("method %d: err=%v pools=%+v", i, err, poolSnapshot())
				}
			}
		})
	}
}
