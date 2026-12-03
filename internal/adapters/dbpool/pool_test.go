package dbpool

import (
	"database/sql"
	"testing"

	_ "github.com/go-sql-driver/mysql"
)

func TestManagerReusesAndEvicts(t *testing.T) {
	m := New()
	opened := 0
	open := func() (*sql.DB, error) {
		opened++
		return sql.Open("mysql", "u:p@tcp(127.0.0.1:1)/d")
	}
	a, err := m.DB("k1", "conn1", open)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.DB("k1", "conn1", open)
	if err != nil || a != b || opened != 1 {
		t.Fatalf("reuse failed opened=%d", opened)
	}
	if _, err = m.DB("k2", "conn1", open); err != nil || opened != 2 {
		t.Fatalf("different key did not open")
	}
	m.Evict("conn1")
	c, err := m.DB("k1", "conn1", open)
	if err != nil || c == a || opened != 3 {
		t.Fatalf("evicted key was not reopened opened=%d", opened)
	}
	m.CloseAll()
}
