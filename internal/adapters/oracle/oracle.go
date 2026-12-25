package oracle

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	go_ora "github.com/sijms/go-ora/v2"

	"opstool/internal/adapters/dbpool"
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
	pool   *dbpool.Manager
}

var (
	_ core.Dialer                    = (*Adapter)(nil)
	_ core.QueryRunner               = (*Adapter)(nil)
	_ core.CatalogReader             = (*Adapter)(nil)
	_ browse.ExplorerCatalogReader   = (*Adapter)(nil)
	_ browse.CompletionCatalogReader = (*Adapter)(nil)
	_ browse.ObjectPreviewRunner     = (*Adapter)(nil)
)

func New() *Adapter { return &Adapter{pool: dbpool.New()} }

// tunnelDialer 把驱动的 TCP 拨号改道到 ResolveSSHTunnel 分配的本地端口；
// URL 仍保留原始主机名，TLS 校验/SNI 不受隧道改写影响。
type tunnelDialer struct{ target core.Target }

func (d tunnelDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return core.SSHTunnelDialContext(d.target)(ctx, network, addr)
}

func open(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	url, err := BuildURL(t, s)
	if err != nil {
		return nil, err
	}
	var db *sql.DB
	if t.SSHTunnelHostID != "" {
		connector := go_ora.NewConnector(url)
		if oc, ok := connector.(*go_ora.OracleConnector); ok {
			oc.Dialer(tunnelDialer{target: t})
		}
		db = sql.OpenDB(connector)
	} else {
		db, err = sql.Open(driverName, url)
		if err != nil {
			return nil, classify(err, "oracle.open", s)
		}
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(3 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, classify(err, "oracle.ping", s)
	}
	return db, nil
}

func (a *Adapter) Evict(connID string) {
	if a.pool != nil {
		a.pool.Evict(connID)
	}
}
func (a *Adapter) CloseAll() {
	if a.pool != nil {
		a.pool.CloseAll()
	}
}

func dsnHash(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:8])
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
	switch strings.ToLower(strings.TrimSpace(t.TLSMode)) {
	case "", core.TLSDisable:
	case core.TLSPrefer:
		options["SSL"] = "enable"
		options["SSL Verify"] = "false"
	case core.TLSRequire:
		options["SSL"] = "enable"
		options["SSL Verify"] = "true"
	case core.TLSVerifyFull:
		options["SSL"] = "enable"
		options["SSL Verify"] = "true"
	default:
		return "", core.NewError(core.ErrInvalid, "oracle.config", "Oracle TLS 模式不受支持", nil)
	}
	return go_ora.BuildUrl(host, port, service, user, s["password"], options), nil
}

func (a *Adapter) db(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	if a.openDB != nil {
		return a.openDB(ctx, t, s)
	}
	url, err := BuildURL(t, s)
	if err != nil {
		return nil, err
	}
	if a.pool == nil {
		a.pool = dbpool.New()
	}
	key := strings.Join([]string{string(t.AssetID), strings.TrimSpace(t.Database),
		strings.TrimSpace(t.OracleConnectMode), strings.TrimSpace(t.OracleRole), dsnHash(url)}, "\x1f")
	if t.SSHTunnelHostID != "" {
		key += "\x1fssh:" + t.SSHTunnelHostID
	}
	tunneled := t.SSHTunnelHostID != ""
	return a.pool.DB(key, string(t.AssetID), func() (*sql.DB, error) {
		var db *sql.DB
		if tunneled {
			connector := go_ora.NewConnector(url)
			if oc, ok := connector.(*go_ora.OracleConnector); ok {
				oc.Dialer(tunnelDialer{target: t})
			}
			db = sql.OpenDB(connector)
		} else {
			var oerr error
			db, oerr = sql.Open(driverName, url)
			if oerr != nil {
				return nil, classify(oerr, "oracle.open", s)
			}
		}
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(2)
		db.SetConnMaxIdleTime(3 * time.Minute)
		db.SetConnMaxLifetime(15 * time.Minute)
		if err := db.PingContext(ctx); err != nil {
			db.Close()
			return nil, classify(err, "oracle.ping", s)
		}
		return db, nil
	})
}

func (a *Adapter) Ping(ctx context.Context, t core.Target, s core.Secrets) (core.ServerInfo, error) {
	started := time.Now()
	db, err := a.db(ctx, t, s)
	if err != nil {
		return core.ServerInfo{}, err
	}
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
	if op == "oracle.ping" && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || err.Error() == "EOF") {
		return core.NewError(core.ErrAddress, op, "EOF，核对端口及 TCP/TCPS", err)
	}
	msg := core.Scrub(err.Error())
	for _, secret := range s {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "***")
		}
	}
	kind := core.ErrInternal
	lower := strings.ToLower(err.Error())
	if _, tail, ok := strings.Cut(lower, "ora-"); ok && len(tail) >= 5 {
		switch tail[:5] {
		case "00900", "00904", "00918", "00923", "00933", "00936", "00972", "01722", "01861", "00001":
			return core.NewError(core.ErrInvalid, op, msg, err)
		}
	}
	switch {
	case strings.Contains(lower, "context canceled"):
		kind = core.ErrCanceled
	case strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "timeout"):
		kind = core.ErrTimeout
	// 行锁/资源忙/死锁等待失败（ORA-00054 resource busy、ORA-00060 deadlock、
	// ORA-30006 resource busy）：同样按超时类上报，便于提示重试。
	case strings.Contains(lower, "ora-00054"), strings.Contains(lower, "ora-00060"), strings.Contains(lower, "ora-30006"):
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
