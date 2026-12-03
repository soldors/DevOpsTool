package oracle

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestBuildURLServiceSIDAndRole(t *testing.T) {
	url, err := BuildURL(core.Target{Host: "db", Port: 1521, Database: "ORCL", ConnectUser: "scott",
		OracleConnectMode: "service_name"}, core.Secrets{"password": "p@ss:/?&"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(url, "/ORCL") || !strings.Contains(url, "scott") || !strings.Contains(url, "CONNECTION") {
		t.Fatalf("service url=%q", url)
	}
	url, err = BuildURL(core.Target{Host: "db", Port: 1521, Database: "XE", ConnectUser: "sys",
		OracleConnectMode: "sid", OracleRole: "sysdba"}, core.Secrets{"password": "p"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(url, "SID=XE") || !strings.Contains(url, "DBA PRIVILEGE=SYSDBA") {
		t.Fatalf("sid url=%q", url)
	}
}
