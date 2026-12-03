package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
)

type isolatedWorkspaceRunner struct {
	assetName string
	sql       string
	result    string
}

func (r isolatedWorkspaceRunner) RunQuery(_ context.Context, target core.Target, secrets core.Secrets, sql string, _ int) (*core.ResultSnapshot, error) {
	if target.AssetName != r.assetName || secrets["username"] != r.assetName || sql != r.sql {
		return nil, fmt.Errorf("query used another workspace's target, credential or statement")
	}
	return &core.ResultSnapshot{
		Columns:  []core.Column{{Name: "result", TypeName: "text"}},
		Rows:     []core.Row{{{Value: r.result, Text: r.result}}},
		ReadRows: 1, CompletedAt: time.Now(),
	}, nil
}

func TestD28DualDataDirIsolation(t *testing.T) {
	open := func(dir string) (*nativeWindow, func()) {
		d := makeAnchorWindow()
		d.hwnd = 1 // Keep the model's posted callbacks available to the test.
		if err := d.initLive(dir); err != nil {
			d.painter.release()
			t.Fatal(err)
		}
		close := func() {
			if d.live == nil {
				return
			}
			if d.sshLive != nil {
				d.sshLive.close()
			}
			d.closeLiveBoth()
			d.live = nil
			d.painter.release()
		}
		t.Cleanup(close)
		return d, close
	}

	type workspace struct {
		dir   string
		want  isolatedWorkspaceRunner
		d     *nativeWindow
		close func()
	}
	var workspaces []workspace
	for _, fixture := range []isolatedWorkspaceRunner{
		{"workspace-A", "SELECT 'A';", "甲,\"引用\"\n续行"},
		{"workspace-B", "SELECT 'B';", "乙,\"引用\"\n第二行"},
	} {
		dir := t.TempDir()
		d, close := open(dir)
		const assetID = "workspace-shared-id"
		record := assets.Record{
			ID: assetID, Name: fixture.assetName, Driver: core.DriverPostgres, Environment: core.EnvTesting,
			Host: "127.0.0.1", Port: 5432, Database: "sample", ReadOnly: true,
			TLSMode: core.TLSDisable, CredentialRef: "cred://workspace/shared-id",
		}
		if err := d.live.persistConnection(record, core.Secrets{"username": fixture.assetName, "password": "fixture"}); err != nil {
			t.Fatal(err)
		}
		d.live.queries.RegisterRunner(core.DriverPostgres, fixture)
		if d.app.currentSession() == nil {
			d.app.sessions = append(d.app.sessions, &session{id: 1, name: "查询 1.sql", view: defaultView()})
			d.app.active = 0
		}
		session := d.app.currentSession()
		session.assetID, session.text = assetID, fixture.sql
		d.submitLiveQuery(session, session.text)
		workspaces = append(workspaces, workspace{dir, fixture, d, close})
	}

	for _, work := range workspaces {
		d := work.d
		session := d.app.currentSession()
		if !drainUntil(t, d, func() bool { return session.status == statusDone && session.result != nil }, 5*time.Second) {
			t.Fatalf("%s query did not finish: %v, %s", work.want.assetName, session.status, d.app.toast)
		}
		path := filepath.Join(work.dir, "result.csv")
		d.exportDialogTarget = func(_, _ string) string { return path }
		d.dispatch(act("export", "", 0))
		if !drainUntil(t, d, func() bool { return d.exportUI.phase == exportDone }, 5*time.Second) {
			t.Fatalf("%s export did not finish: %v, %s", work.want.assetName, d.exportUI.phase, d.app.toast)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body, hasBOM := bytes.CutPrefix(data, []byte{0xef, 0xbb, 0xbf})
		rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
		if err != nil || !hasBOM || !reflect.DeepEqual(rows, [][]string{{"result"}, {work.want.result}}) {
			t.Fatalf("%s export = %q, BOM=%v, err=%v", work.want.assetName, rows, hasBOM, err)
		}
		work.close()

		reopened, _ := open(work.dir)
		if got := reopened.app.history; len(got) != 1 || got[0].target != work.want.assetName ||
			got[0].title != "run-query" || got[0].status != statusDone {
			t.Fatalf("%s history on reopen = %+v", work.want.assetName, got)
		}
		got := reopened.app.assetFor(session.assetID)
		if got == nil || got.name != work.want.assetName {
			t.Fatalf("%s asset on reopen = %+v", work.want.assetName, got)
		}
	}
}
