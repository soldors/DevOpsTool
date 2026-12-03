package oracle

import (
	"context"
	"database/sql"
	"strings"
	"time"

	go_ora "github.com/sijms/go-ora/v2"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// QuoteIdent quotes an Oracle identifier with double quotes.
func QuoteIdent(name string) string { return sqlident.QuoteIdent("oracle", name) }

// PreviewSQL builds the 11g-compatible ROWNUM preview query.
func PreviewSQL(schema, name string, limit int) string {
	return sqlident.PreviewSQL("oracle", schema, name, limit)
}

const driverName = "oracle"

type Adapter struct {
	openDB func(context.Context, core.Target, core.Secrets) (*sql.DB, error)
}

var (
	_ core.Dialer                    = (*Adapter)(nil)
	_ core.QueryRunner               = (*Adapter)(nil)
	_ core.CatalogReader             = (*Adapter)(nil)
	_ browse.ExplorerCatalogReader   = (*Adapter)(nil)
	_ browse.CompletionCatalogReader = (*Adapter)(nil)
	_ browse.ObjectPreviewRunner     = (*Adapter)(nil)
)

func New() *Adapter { return &Adapter{openDB: open} }

func open(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	url, err := BuildURL(t, s)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(driverName, url)
	if err != nil {
		return nil, classify(err, "oracle.open", s)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, classify(err, "oracle.ping", s)
	}
	return db, nil
}

// BuildURL builds a pure-Go go-ora URL. Passwords are URL-escaped by BuildUrl.
func BuildURL(t core.Target, s core.Secrets) (string, error) {
	host := strings.TrimSpace(t.Host)
	if host == "" {
		return "", core.NewError(core.ErrInvalid, "oracle.config", "主机地址不能为空", nil)
	}
	port := t.Port
	if port <= 0 {
		port = 1521
	}
	service := strings.TrimSpace(t.Database)
	if service == "" {
		return "", core.NewError(core.ErrInvalid, "oracle.config", "Oracle 服务名或 SID 不能为空", nil)
	}
	user := strings.TrimSpace(t.ConnectUser)
	if user == "" {
		user = strings.TrimSpace(s["username"])
	}
	if user == "" {
		return "", core.NewError(core.ErrInvalid, "oracle.config", "缺少 Oracle 用户名", nil)
	}
	mode := strings.ToLower(strings.TrimSpace(t.OracleConnectMode))
	options := map[string]string{"CONNECTION TIMEOUT": "8"}
	if mode == "sid" {
		options["SID"] = service
		service = ""
	}
	switch strings.ToLower(strings.TrimSpace(t.OracleRole)) {
	case "sysdba":
		options["DBA PRIVILEGE"] = "SYSDBA"
	case "sysoper":
		options["DBA PRIVILEGE"] = "SYSOPER"
	}
	return go_ora.BuildUrl(host, port, service, user, s["password"], options), nil
}

func (a *Adapter) db(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	if a.openDB != nil {
		return a.openDB(ctx, t, s)
	}
	return open(ctx, t, s)
}

func (a *Adapter) Ping(ctx context.Context, t core.Target, s core.Secrets) (core.ServerInfo, error) {
	started := time.Now()
	db, err := a.db(ctx, t, s)
	if err != nil {
		return core.ServerInfo{}, err
	}
	defer db.Close()
	var version string
	if err := db.QueryRowContext(ctx, "SELECT BANNER FROM V$VERSION WHERE ROWNUM = 1").Scan(&version); err != nil {
		if fallback := db.QueryRowContext(ctx, "SELECT 1 FROM DUAL").Scan(&version); fallback != nil {
			return core.ServerInfo{}, classify(err, "oracle.probe", s)
		}
		version = "Oracle"
	}
	permission := core.PermissionReadWrite
	if t.ReadOnly {
		permission = core.PermissionReadOnly
	}
	return core.ServerInfo{Version: version, Elapsed: time.Since(started), Permission: permission,
		Database: t.Database, ServerHost: t.Host}, nil
}

func classify(err error, op string, s core.Secrets) error {
	if err == nil {
		return nil
	}
	msg := core.Scrub(err.Error())
	for _, secret := range s {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "***")
		}
	}
	kind := core.ErrInternal
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "context canceled"):
		kind = core.ErrCanceled
	case strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "timeout"):
		kind = core.ErrTimeout
	case strings.Contains(lower, "ora-01017"), strings.Contains(lower, "invalid username/password"):
		kind = core.ErrAuth
	case strings.Contains(lower, "ora-00942"), strings.Contains(lower, "insufficient privileges"), strings.Contains(lower, "ora-01031"):
		kind = core.ErrPermission
	case strings.Contains(lower, "no such host"), strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "network is unreachable"), strings.Contains(lower, "dial tcp"), strings.Contains(lower, "ora-12541"):
		kind = core.ErrAddress
	case strings.Contains(lower, "tls"), strings.Contains(lower, "certificate"):
		kind = core.ErrTLS
	}
	return core.NewError(kind, op, msg, err)
}
