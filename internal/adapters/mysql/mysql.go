package mysql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"opstool/internal/adapters/dbpool"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// QuoteIdent quotes a MySQL identifier with backticks.
func QuoteIdent(name string) string { return sqlident.QuoteIdent("mysql", name) }

// PreviewSQL builds the standard MySQL first-N-rows query.
func PreviewSQL(schema, name string, limit int) string {
	return sqlident.PreviewSQL("mysql", schema, name, limit)
}

const driverName = "mysql"

// Adapter is the pure-Go MySQL/MariaDB adapter.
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

func open(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	cfg, err := buildRuntimeConfig(t, s)
	if err != nil {
		return nil, err
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, classify(err, "mysql.open", s)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(3 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, classify(err, "mysql.ping", s)
	}
	return db, nil
}

// Evict closes all resident MySQL pools for a connection.
func (a *Adapter) Evict(connID string) {
	if a.pool != nil {
		a.pool.Evict(connID)
	}
}

// CloseAll closes all resident pools (application shutdown).
func (a *Adapter) CloseAll() {
	if a.pool != nil {
		a.pool.CloseAll()
	}
}

func dsnHash(dsn string) string {
	sum := sha256.Sum256([]byte(dsn))
	return hex.EncodeToString(sum[:8])
}

// BuildDSN builds a mysql.Config DSN; password escaping is delegated to the driver.
func BuildDSN(t core.Target, s core.Secrets) (string, error) {
	cfg, err := buildConfig(t, s)
	if err != nil {
		return "", err
	}
	return cfg.FormatDSN(), nil
}

func buildConfig(t core.Target, s core.Secrets) (*mysql.Config, error) {
	host := strings.TrimSpace(t.Host)
	if host == "" {
		return nil, core.NewError(core.ErrInvalid, "mysql.config", "主机地址不能为空", nil)
	}
	port := t.Port
	if port <= 0 {
		port = 3306
	}
	user := strings.TrimSpace(t.ConnectUser)
	if user == "" {
		user = strings.TrimSpace(s["username"])
	}
	if user == "" {
		return nil, core.NewError(core.ErrInvalid, "mysql.config", "缺少 MySQL 用户名", nil)
	}
	cfg := mysql.NewConfig()
	cfg.User = user
	cfg.Passwd = s["password"]
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	cfg.DBName = strings.TrimSpace(t.Database)
	cfg.ParseTime = true
	cfg.Loc = time.Local
	cfg.MultiStatements = false
	cfg.Timeout = 8 * time.Second
	cfg.ReadTimeout = 30 * time.Second
	cfg.WriteTimeout = 30 * time.Second
	cfg.Params = map[string]string{"charset": "utf8mb4"}
	switch strings.ToLower(core.NormalTLSMode(t.TLSMode)) {
	case core.TLSDisable:
		cfg.TLSConfig = ""
	case core.TLSRequire:
		cfg.TLSConfig = "skip-verify"
	case core.TLSVerifyFull:
		cfg.TLSConfig = "true"
	default:
		cfg.TLSConfig = "preferred"
	}
	return cfg, nil
}

// buildRuntimeConfig 为实际拨号构造配置：配置了 SSHTunnelHostID 时
// 保持原始 Addr（TLS ServerName/连接属性不变），仅替换 DialFunc 走隧道。
func buildRuntimeConfig(t core.Target, s core.Secrets) (*mysql.Config, error) {
	cfg, err := buildConfig(t, s)
	if err != nil {
		return nil, err
	}
	if t.SSHTunnelHostID != "" {
		cfg.DialFunc = core.SSHTunnelDialContext(t)
	}
	return cfg, nil
}

func (a *Adapter) db(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	if a.openDB != nil {
		return a.openDB(ctx, t, s)
	}
	cfg, err := buildRuntimeConfig(t, s)
	if err != nil {
		return nil, err
	}
	dsn := cfg.FormatDSN()
	tunneled := t.SSHTunnelHostID != ""
	if a.pool == nil {
		a.pool = dbpool.New()
	}
	key := string(t.AssetID) + "\x1f" + strings.TrimSpace(t.Database) + "\x1f" + dsnHash(dsn)
	if tunneled {
		key += "\x1fssh:" + t.SSHTunnelHostID
	}
	return a.pool.DB(key, string(t.AssetID), func() (*sql.DB, error) {
		var db *sql.DB
		if tunneled {
			connector, cerr := mysql.NewConnector(cfg)
			if cerr != nil {
				return nil, classify(cerr, "mysql.open", s)
			}
			db = sql.OpenDB(connector)
		} else {
			var oerr error
			db, oerr = sql.Open(driverName, dsn)
			if oerr != nil {
				return nil, classify(oerr, "mysql.open", s)
			}
		}
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(2)
		db.SetConnMaxIdleTime(3 * time.Minute)
		db.SetConnMaxLifetime(15 * time.Minute)
		if err := db.PingContext(ctx); err != nil {
			db.Close()
			return nil, classify(err, "mysql.ping", s)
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
	if err := db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
		return core.ServerInfo{}, classify(err, "mysql.probe", s)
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
	lower := strings.ToLower(err.Error())
	var server *mysql.MySQLError
	var number int
	if errors.As(err, &server) {
		number = int(server.Number)
	} else if _, tail, ok := strings.Cut(lower, "error "); ok {
		n := 0
		for n < len(tail) && tail[n] >= '0' && tail[n] <= '9' {
			n++
		}
		number, _ = strconv.Atoi(tail[:n])
	}
	switch number {
	case 1052, 1054, 1062, 1064, 1146, 3065:
		return core.NewError(core.ErrInvalid, op, msg, err)
	}
	switch {
	case strings.Contains(lower, "context canceled"):
		kind = core.ErrCanceled
	case strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "timeout"):
		kind = core.ErrTimeout
	// 行锁等待超时（MySQL 1205 Lock wait timeout exceeded）：归入超时类，
	// 上层据此提示"稍后重试"，而不是当成不可恢复的内部错误。
	case strings.Contains(lower, "lock wait timeout"), strings.Contains(lower, "error 1205"):
		kind = core.ErrTimeout
	case strings.Contains(lower, "access denied"), strings.Contains(lower, "authentication"):
		kind = core.ErrAuth
	case strings.Contains(lower, "unknown column"), strings.Contains(lower, "syntax"), strings.Contains(lower, "doesn't exist"), strings.Contains(lower, "ambiguous"), strings.Contains(lower, "duplicate entry"):
		kind = core.ErrInvalid
	case strings.Contains(lower, "no such host"), strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "network is unreachable"), strings.Contains(lower, "dial tcp"):
		kind = core.ErrAddress
	case strings.Contains(lower, "tls"), strings.Contains(lower, "certificate"):
		kind = core.ErrTLS
	}
	return core.NewError(kind, op, msg, err)
}
