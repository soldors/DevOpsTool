package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/credentials"
)

func (d *nativeWindow) editLiveConnection(id string) {
	rec, ok := d.live.assets.Get(core.AssetID(id))
	if !ok {
		return
	}
	title := "编辑 PostgreSQL 连接"
	driver := "PostgreSQL"
	switch rec.Driver {
	case core.DriverMSSQL:
		title, driver = "编辑 SQL Server 连接", "SQL Server"
	case core.DriverMySQL:
		title, driver = "编辑 MySQL 连接", "MySQL"
	case core.DriverOracle:
		title, driver = "编辑 Oracle 连接", "Oracle"
	}
	c := &connDialogState{
		title: title, live: true, id: rec.ID, ref: rec.CredentialRef,
		name: rec.Name, driver: driver, host: rec.Host, port: strconv.Itoa(rec.Port), db: rec.Database,
		envProd: rec.Environment == core.EnvProduction, readOnly: rec.ReadOnly, readOnlyLocked: rec.ReadOnlyLocked, sshRoute: rec.SSHTunnelHostID, tlsMode: core.NormalTLSMode(rec.TLSMode),
		oracleMode: rec.OracleConnectMode, oracleRole: rec.OracleRole,
	}
	if c.envProd {
		c.tlsMode = core.TLSVerifyFull
	}
	// 编辑态回填已保存用户名：用户名只存在凭据里，不在资产记录中。
	if d.live != nil && d.live.creds != nil && rec.CredentialRef != "" {
		if secrets, err := d.live.creds.Resolve(context.Background(), rec.CredentialRef); err == nil {
			c.username = secrets["username"]
		}
	}
	d.showConnDialog(c)
}

func (c *connDialogState) connectionInput() (assets.Record, core.Secrets, error) {
	driver := connDriverOptionFor(c.driver).Driver
	host := strings.TrimSpace(c.host)
	port := 1433
	if driver != core.DriverMSSQL || !strings.Contains(strings.ToLower(host), `\pipe\`) {
		var err error
		port, err = strconv.Atoi(strings.TrimSpace(c.port))
		if err != nil {
			return assets.Record{}, nil, fmt.Errorf("端口必须是 1–65535 之间的整数")
		}
	}
	database := strings.TrimSpace(c.db)
	if driver == core.DriverMSSQL && database == "" {
		database = "master"
	}
	rec := assets.Record{
		ID: c.id, Name: strings.TrimSpace(c.name), Driver: driver,
		Host: host, Port: port, Database: database,
		Environment: core.EnvTesting, ReadOnly: c.readOnly, ReadOnlyLocked: c.readOnlyLocked, CredentialRef: c.ref, TLSMode: c.tlsMode, SSHTunnelHostID: c.sshRoute,
		OracleConnectMode: c.oracleMode, OracleRole: c.oracleRole,
	}
	if c.envProd {
		rec.Environment, rec.TLSMode = core.EnvProduction, core.TLSVerifyFull
	}
	if err := assets.Validate(rec); err != nil {
		return assets.Record{}, nil, err
	}
	username := strings.TrimSpace(c.username)
	// 编辑态：用户名可单独更新；密码留空则沿用已存密码（不要求重填）。
	if c.ref != "" && c.password == "" {
		if username == "" {
			return rec, nil, nil // 全空：完全沿用既有凭据
		}
		return rec, core.Secrets{"username": username}, nil
	}
	if username == "" || c.password == "" {
		return assets.Record{}, nil, fmt.Errorf("请填写用户名和密码")
	}
	return rec, core.Secrets{"username": username, "password": c.password}, nil
}

func connectionTestKey(rec assets.Record, fields core.Secrets) [32]byte {
	rec.Name = ""
	data, _ := json.Marshal([]any{rec, fields})
	return sha256.Sum256(data)
}

// Username-only changes preserve the saved password. Unchanged credentials retain their identity.
func (b *liveWorkbench) connectionFields(rec assets.Record, fields core.Secrets) (core.Secrets, error) {
	if rec.CredentialRef == "" || fields == nil || fields["password"] != "" {
		return fields, nil
	}
	saved, err := b.creds.Resolve(context.Background(), rec.CredentialRef)
	if err != nil {
		return nil, err
	}
	if saved["username"] == fields["username"] {
		return nil, nil
	}
	return core.Secrets{"username": fields["username"], "password": saved["password"]}, nil
}

func (d *nativeWindow) testLiveConnection(c *connDialogState) {
	if c.saving || c.testID != "" {
		return
	}
	rec, fields, err := c.connectionInput()
	if err != nil {
		c.tested = err.Error()
		return
	}
	c.testOK = false
	c.testFingerprint = connectionTestKey(rec, fields)
	fields, err = d.live.connectionFields(rec, fields)
	if err != nil {
		c.tested = "无法读取已保存的凭据"
		return
	}
	ctx := d.live.ctx
	target := rec.Target()
	if target.AssetID == "" {
		target.AssetID = "connection-test"
	}
	if fields != nil {
		target.CredentialRef = "connection-test"
		ctx = context.WithValue(ctx, testCredentialsKey{}, fields)
	}
	id, err := d.live.connections.Start(ctx, target)
	if err != nil {
		c.tested = err.Error()
		return
	}
	c.testID, c.tested = id, "正在测试连接…"
}

func (d *nativeWindow) cancelLiveConnTest() {
	if d.live != nil && d.conn != nil && d.conn.testID != "" {
		d.live.connections.Cancel(d.conn.testID)
		d.conn.testID, d.conn.tested = "", ""
	}
}

func (d *nativeWindow) onLiveConnectionTest(ev core.Event) {
	if d.finishAssetTest(ev) {
		return
	}
	c := d.conn
	if c == nil || c.testID != core.TestID(ev.ID) || !core.TestState(ev.State).Terminal() {
		return
	}
	c.testID = ""
	out, _ := ev.Payload.(*core.TestOutcome)
	version := ""
	if out != nil && out.Info != nil {
		version = strings.Join(strings.Fields(out.Info.Version), " ")

	}
	switch {
	case ev.Err != nil:
		c.tested = "连接失败 · " + ev.Err.Message
	case core.TestState(ev.State) == core.TestSucceeded && out != nil && out.Info != nil && c.driver == "Oracle" && !c.readOnly && out.Info.Permission == core.PermissionReadWrite:
		c.tested = fmt.Sprintf("连接成功 · %s · %d ms · 探测通过", firstNonEmpty(version, c.driver), out.Elapsed.Milliseconds())
	case out != nil && out.Info != nil && c.driver == "SQL Server":
		c.tested = fmt.Sprintf("连接成功 · %s · %d ms · 目录可读", firstNonEmpty(version, "SQL Server"), out.Elapsed.Milliseconds())
	case out != nil && out.Info != nil && out.Info.Permission == core.PermissionReadOnly:
		c.tested = fmt.Sprintf("连接成功 · %s · %d ms · 会话只读", firstNonEmpty(version, c.driver), out.Elapsed.Milliseconds())
	default:
		c.tested = "连接失败 · 服务器未确认只读会话"
	}
	c.testOK = ev.Err == nil && core.TestState(ev.State) == core.TestSucceeded && strings.HasPrefix(c.tested, "连接成功")
	if d.live != nil {
		d.live.evictConnectionPools("connection-test")
		if c.id != "" {
			d.live.evictConnectionPools(string(c.id))
		}
	}
	invalidate(d.connSurfaceHWND())
}

func (b *liveWorkbench) persistConnection(rec assets.Record, fields core.Secrets) error {
	if fields != nil {
		rec.CredentialRef = core.CredentialRef(core.NewID("pg"))
		if err := b.creds.Put(rec.CredentialRef, credentials.KindUserPass, fields); err != nil {
			return err
		}
	}
	if err := b.assets.Save(rec); err != nil {
		if fields != nil {
			_ = b.creds.Delete(rec.CredentialRef)
		}
		return err
	}
	return nil
}

func (d *nativeWindow) saveLiveConnection(c *connDialogState) {
	if c.saving {
		return
	}
	rec, fields, err := c.connectionInput()
	if err != nil {
		c.tested = err.Error()
		return
	}
	verified := c.testOK && c.testFingerprint == connectionTestKey(rec, fields)
	if rec.ID == "" {
		rec.ID = core.NewAssetID()
	}
	d.cancelLiveConnTest()
	c.saving, c.tested = true, "正在保存连接…"
	b := d.live
	b.writes.Add(1)
	go func() {
		defer b.writes.Done()
		effective, err := b.connectionFields(rec, fields)
		if err == nil {
			err = b.persistConnection(rec, effective)
		}
		d.postToUI(func() {
			if err == nil {
				d.live.evictConnectionPools(string(rec.ID))
				d.reloadLiveAssets()
				if verified {
					d.markAssetHealth(string(rec.ID), d.connectionIdentity(string(rec.ID)), true)
				}
			}
			if d.conn == c {
				c.saving = false
				if err != nil {
					c.tested = "保存失败 · " + err.Error()
					invalidate(d.connSurfaceHWND())
					return
				}
				c.password = ""
				d.connSurfaceClose()
			}
			if err == nil {
				d.setToast("已保存连接 " + rec.Name)
			}
		})
	}()
}
