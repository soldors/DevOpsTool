// Package postgres 是 PostgreSQL 协议适配器（G05）。
//
// 驱动：github.com/jackc/pgx/v5（纯 Go，CGO 关闭可用，MIT/BSL双许可，
// v5 自 v5.0 起回归 MIT）。连接策略：
//
//   - Ping / RunQuery 使用一次性独立连接：取消或超时直接断开 socket，
//     无残留会话；常驻连接池由 OpenPool 提供（对象树等批量读取使用）。
//   - 每个连接初始化时执行只读会话设置与 statement_timeout。
//   - TLS 由 sslmode 映射：disable/prefer/require/verify-full。
package postgres

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
)

// Adapter 实现 core.Dialer、core.QueryRunner（G05/G08）与
// core.CatalogReader（G06）。
type Adapter struct {
	// ApplicationName 出现在 pg_stat_activity 与服务器日志中。
	ApplicationName string
	// ReadOnlySession 为 true 时每个连接初始化为只读事务模式。
	// 只读资产必须置 true（G08）。
	ReadOnlySession bool
}

// New 返回适配器实例。
func New() *Adapter { return &Adapter{ApplicationName: "OpsTool"} }

// BuildConnURL 把目标与凭据组装成 pgx 连接 URL。
// 用户名优先取 Target.ConnectUser，其次 Secrets["username"]；
// 密码取 Secrets["password"]（trust/peer 认证允许为空）。
func BuildConnURL(t core.Target, s core.Secrets) (string, error) {
	if t.Host == "" {
		return "", core.NewError(core.ErrInvalid, "postgres.config", "主机地址不能为空", nil)
	}
	if t.Port < 1 || t.Port > 65535 {
		return "", core.NewError(core.ErrInvalid, "postgres.config", "端口必须在 1-65535 之间", nil)
	}
	user := t.ConnectUser
	if user == "" {
		user = s["username"]
	}
	if user == "" {
		return "", core.NewError(core.ErrInvalid, "postgres.config", "缺少数据库用户名", nil)
	}
	// v4：默认库为可选项；留空时连接服务器默认库 postgres。
	database := t.Database
	if strings.TrimSpace(database) == "" {
		database = "postgres"
	}
	u := url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(strings.Trim(t.Host, "[]"), strconv.Itoa(t.Port)),
		Path:   "/" + database,
	}
	u.User = url.UserPassword(user, s["password"])
	q := url.Values{}
	q.Set("sslmode", core.NormalTLSMode(t.TLSMode))
	q.Set("connect_timeout", "10")
	q.Set("application_name", "OpsTool")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// openConn 建立一次性连接并初始化只读会话。
// buildTunneledConfig 在目标配置 SSHTunnelHostID 时把连接主机改写为
// 127.0.0.1 的临时隧道端口，同时把 TLS ServerName 固定为原始主机，
// 保证 verify-full 仍按原主机名校验证书。返回的 release 由调用方在
// 建立连接后释放（连接自身另持有引用，随 net.Conn Close 释放）。
func buildTunneledConfig(ctx context.Context, t core.Target, s core.Secrets) (*pgx.ConnConfig, func(), error) {
	resolved, release, err := core.ResolveSSHTunnel(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	dsn, err := BuildConnURL(resolved, s)
	if err != nil {
		if release != nil {
			release()
		}
		return nil, nil, err
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		if release != nil {
			release()
		}
		return nil, nil, classify(err, "postgres.config", s)
	}
	if t.SSHTunnelHostID != "" {
		applyTunnelServerName(cfg, t.Host)
		cfg.DialFunc = core.SSHTunnelDialContext(t)
	}
	return cfg, release, nil
}

func applyTunnelServerName(cfg *pgx.ConnConfig, originalHost string) {
	host := strings.Trim(originalHost, "[]")
	if host == "" {
		return
	}
	if cfg.TLSConfig != nil {
		cfg.TLSConfig.ServerName = host
	}
	for _, fallback := range cfg.Fallbacks {
		if fallback != nil && fallback.TLSConfig != nil {
			fallback.TLSConfig.ServerName = host
		}
	}
}

func (a *Adapter) openConn(ctx context.Context, t core.Target, s core.Secrets, statementTimeoutMillis int) (*pgx.Conn, bool, error) {
	cfg, release, err := buildTunneledConfig(ctx, t, s)
	if err != nil {
		return nil, false, err
	}
	if release != nil {
		defer release()
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, false, classify(err, "postgres.connect", s)
	}
	_, tlsUsed := conn.PgConn().Conn().(*tls.Conn)
	adapter := *a
	adapter.ReadOnlySession = adapter.ReadOnlySession || t.ReadOnly
	if err := adapter.initSession(ctx, conn, statementTimeoutMillis); err != nil {
		conn.Close(context.Background())
		return nil, tlsUsed, classify(err, "postgres.session", s)
	}
	return conn, tlsUsed, nil
}

// initSession 把会话固定为只读并设置语句超时（G08 复用）。
// 服务器端 statement_timeout 与客户端 ctx 双保险，单位毫秒。
func (a *Adapter) initSession(ctx context.Context, conn *pgx.Conn, statementTimeoutMillis int) error {
	for _, sql := range SessionInitSQL(statementTimeoutMillis, a.ReadOnlySession) {
		if _, err := conn.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// SessionInitSQL 生成本连接的初始化语句（G45 回归：纯函数便于验收）。
// readOnly=true 时固定只读事务模式。
func SessionInitSQL(statementTimeoutMillis int, readOnly bool) []string {
	var script []string
	if statementTimeoutMillis > 0 {
		script = append(script, fmt.Sprintf("SET statement_timeout = %d", statementTimeoutMillis))
	}
	if readOnly {
		script = append(script, "SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY")
	}
	return script
}

// Close 不持全局资源；一次性连接由调用方关闭。预留以实现 Closeable 语义。
func (a *Adapter) Close(context.Context) error { return nil }
