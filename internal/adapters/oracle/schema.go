package oracle

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"

	"opstool/internal/core/sqlident"
)

// withOracleSchema runs fn on one exclusive connection with CURRENT_SCHEMA
// switched for the duration, then restores the login schema before returning
// the physical connection to the pool. If restoration fails the connection is
// poisoned with driver.ErrBadConn so different tabs can never leak a schema.
func withOracleSchema(ctx context.Context, db *sql.DB, schema string, fn func(*sql.Conn) error) error {
	if db == nil {
		return errors.New("oracle: nil db")
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	schema = strings.TrimSpace(schema)
	if schema == "" {
		defer conn.Close()
		return fn(conn)
	}
	var login string
	if err := conn.QueryRowContext(ctx, "SELECT USER FROM DUAL").Scan(&login); err != nil {
		_ = conn.Close()
		return err
	}
	if strings.EqualFold(strings.TrimSpace(login), schema) {
		defer conn.Close()
		return fn(conn)
	}
	alter := `ALTER SESSION SET CURRENT_SCHEMA = ` + sqlident.QuoteIdent("oracle", schema)
	if _, err := conn.ExecContext(ctx, alter); err != nil {
		_ = conn.Close()
		return err
	}
	runErr := fn(conn)
	restoreErr := error(nil)
	if login != "" {
		restore := `ALTER SESSION SET CURRENT_SCHEMA = ` + sqlident.QuoteIdent("oracle", login)
		if _, err := conn.ExecContext(ctx, restore); err != nil {
			restoreErr = err
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}
	_ = conn.Close()
	if runErr != nil {
		return runErr
	}
	return restoreErr
}
