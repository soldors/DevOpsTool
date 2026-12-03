package mysql

import (
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"

	"opstool/internal/core"
)

func TestBuildDSNPasswordEscapingAndDefaults(t *testing.T) {
	dsn, err := BuildDSN(core.Target{Host: "127.0.0.1", Port: 3306, Database: "demo", ConnectUser: "u"},
		core.Secrets{"password": "p@ss:/?&="})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Passwd != "p@ss:/?&=" || cfg.DBName != "demo" || !cfg.ParseTime || cfg.MultiStatements {
		t.Fatalf("dsn config=%+v", cfg)
	}
	if !strings.Contains(dsn, "charset=utf8mb4") || cfg.Addr != "127.0.0.1:3306" {
		t.Fatalf("dsn params addr=%q dsn=%q", cfg.Addr, dsn)
	}
}
