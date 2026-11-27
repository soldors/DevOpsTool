package main

import (
	"context"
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
	title := "编辑 PostgreSQL 只读连接"
	driver := "PostgreSQL"
	if rec.Driver == core.DriverMSSQL {
		title, driver = "编辑 SQL Server 只读连接", "SQL Server"
	}
	c := &connDialogState{
		title: title, live: true, id: rec.ID, ref: rec.CredentialRef,
		name: rec.Name, driver: driver, host: rec.Host, port: strconv.Itoa(rec.Port), db: rec.Database,
		envProd: rec.Environment == core.EnvProduction, readOnly: true, tlsMode: core.NormalTLSMode(rec.TLSMode),
	}
	if c.envProd {
		c.tlsMode = core.TLSVerifyFull
	}
	d.showConnDialog(c)
}

func (c *connDialogState) swapDriver() {
	oldPort, newPort := "5432", "1433"
	if c.driver == "SQL Server" {
		c.driver = "PostgreSQL"
		oldPort, newPort = newPort, oldPort
	} else {
		c.driver = "SQL Server"
	}
	if c.port == oldPort || strings.TrimSpace(c.port) == "" {
		c.port = newPort
	}
	c.tested = ""
}

func (c *connDialogState) connectionInput() (assets.Record, core.Secrets, error) {
	driver := core.DriverPostgres
	if strings.EqualFold(strings.TrimSpace(c.driver), "SQL Server") || strings.EqualFold(strings.TrimSpace(c.driver), "mssql") {
		driver = core.DriverMSSQL
	}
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
		Environment: core.EnvTesting, ReadOnly: true, CredentialRef: c.ref, TLSMode: c.tlsMode,
	}
	if c.envProd {
		rec.Environment, rec.TLSMode = core.EnvProduction, core.TLSVerifyFull
	}
	if err := assets.Validate(rec); err != nil {
		return assets.Record{}, nil, err
	}
	if rec.Database == "" {
		return assets.Record{}, nil, fmt.Errorf("请填写默认数据库")
	}
	username := strings.TrimSpace(c.username)
	if c.ref != "" && username == "" && c.password == "" {
		return rec, nil, nil
	}
	if username == "" || c.password == "" {
		return assets.Record{}, nil, fmt.Errorf("请填写用户名和密码")
	}
	return rec, core.Secrets{"username": username, "password": c.password}, nil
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
	c := d.conn
	if c == nil || c.testID != core.TestID(ev.ID) || !core.TestState(ev.State).Terminal() {
		return
	}
	c.testID = ""
	out, _ := ev.Payload.(*core.TestOutcome)
	switch {
	case ev.Err != nil:
		c.tested = "连接失败 · " + ev.Err.Message
	case out != nil && out.Info != nil && c.driver == "SQL Server":
		c.tested = fmt.Sprintf("连接成功 · %d ms · 目录可读", out.Elapsed.Milliseconds())
	case out != nil && out.Info != nil && out.Info.Permission == core.PermissionReadOnly:
		c.tested = fmt.Sprintf("连接成功 · %d ms · 会话只读", out.Elapsed.Milliseconds())
	default:
		c.tested = "连接失败 · 服务器未确认只读会话"
	}
	invalidate(d.popup)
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
	d.cancelLiveConnTest()
	c.saving, c.tested = true, "正在保存连接…"
	b := d.live
	b.writes.Add(1)
	go func() {
		defer b.writes.Done()
		err := b.persistConnection(rec, fields)
		d.postToUI(func() {
			if err == nil {
				d.reloadLiveAssets()
			}
			if d.conn == c {
				c.saving = false
				if err != nil {
					c.tested = "保存失败 · " + err.Error()
					invalidate(d.popup)
					return
				}
				c.password = ""
				d.closePopup()
			}
			if err == nil {
				d.setToast("已保存连接 " + rec.Name)
			}
		})
	}()
}
