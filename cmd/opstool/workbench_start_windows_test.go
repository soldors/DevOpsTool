package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
)

func TestWorkbenchStartsWithoutExampleData(t *testing.T) {
	dir := t.TempDir()
	d := &nativeWindow{app: newAppState()}
	if err := d.initLive(dir); err != nil {
		t.Fatal(err)
	}
	defer d.closeLiveBoth()
	if d.sshLive != nil {
		defer d.sshLive.close()
	}
	s := d.app.currentSession()
	// 18e5e810 起冷启动为 0 标签空态（见 TestV13SQLEmptyLayoutAndCreate），
	// 首次新建查询才创建空白标签。
	if len(d.app.assets) != 0 || len(d.app.sessions) != 0 || s != nil ||
		len(d.app.history) != 0 {
		t.Fatal("the live SQL workbench opened with prefilled data")
	}
	api := d.app.api
	if len(api.collections) != 0 || len(api.environments) != 0 || api.url != "" || api.response != nil {
		t.Fatal("the live API workbench opened with prefilled data")
	}
	if len(d.app.ssh.hosts) != 0 || len(d.app.ssh.sessions) != 0 {
		t.Fatal("the live SSH workbench opened with prefilled data")
	}
	for _, name := range []string{"api.json", "ssh_hosts.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("initialization unexpectedly created %s: %v", name, err)
		}
	}

	d.newSession()
	if s := d.app.currentSession(); s.text != "" || s.assetID != "" {
		t.Fatal("a new query must open blank")
	}
	d.openSessionFor("saved")
	if s := d.app.currentSession(); s.text != "" || s.assetID != "saved" {
		t.Fatal("a saved connection must open a blank query bound to that connection")
	}
}

func TestWorkbenchOmitsLegacyExamplesAndPreservesSavedConfiguration(t *testing.T) {
	for _, customized := range []bool{false, true} {
		name := "untouched"
		if customized {
			name = "edited"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			bridge, err := openAPILive(dir, core.NewDispatcher(), nil)
			if err != nil {
				t.Fatal(err)
			}
			bridge.seedIfEmpty()
			if err := bridge.store.SaveCollection(apicfg.Collection{ID: "saved", Name: "Saved API"}); err != nil {
				t.Fatal(err)
			}
			if customized {
				req, exists := bridge.store.GetRequest("req-demo")
				if !exists {
					t.Fatal("could not load the upgrade fixture")
				}
				req.URL = "{{base_url}}/custom"
				if err := bridge.store.SaveRequest(req); err != nil {
					t.Fatal(err)
				}
			}
			bridge.close()

			hosts := []sshHostRecord{
				{ID: "live-worker", Name: "worker-loopback", Host: "127.0.0.1", Port: "2222",
					User: "ops", CredRef: "cred://ssh/worker", Env: "test"},
				{ID: "saved-ssh", Name: "Saved SSH", Host: "ssh.invalid", Port: "22", User: "ops", Env: "test"},
			}
			if err := saveSSHHosts(filepath.Join(dir, "ssh_hosts.json"), hosts); err != nil {
				t.Fatal(err)
			}
			store, err := assets.Open(filepath.Join(dir, "assets.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Save(assets.Record{ID: "saved-sql", Name: "Saved SQL", Driver: core.DriverPostgres,
				Host: "db.invalid", Port: 5432, Database: "sample", Environment: core.EnvTesting,
				ReadOnly: true, CredentialRef: "fixture"}); err != nil {
				t.Fatal(err)
			}

			d := &nativeWindow{}
			if err := d.initLive(dir); err != nil {
				t.Fatal(err)
			}
			defer d.closeLiveBoth()
			if d.sshLive != nil {
				defer d.sshLive.close()
			}
			if len(d.app.ssh.hosts) != 1 || d.app.ssh.hosts[0].id != "saved-ssh" ||
				len(d.app.assets) != 1 || d.app.assets[0].id != "saved-sql" {
				t.Fatal("saved connections were lost or the legacy SSH example was still visible")
			}
			colls := d.live.api.store.ListCollections()
			req, hasReq := d.live.api.store.GetRequest("req-demo")
			_, hasEnv := d.live.api.store.GetEnvironment("env-local")
			if customized {
				if len(colls) != 2 || !hasReq || req.URL != "{{base_url}}/custom" || !hasEnv {
					t.Fatal("a customized request or its environment was lost")
				}
			} else if len(colls) != 1 || colls[0].ID != "saved" || hasReq || hasEnv {
				t.Fatal("unused examples remained or a saved collection was lost")
			}
		})
	}
}
