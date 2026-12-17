package sshcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSSHConfigFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func sshConfigFindEntry(t *testing.T, result ImportResult, host string) Entry {
	t.Helper()
	for _, entry := range result.Entries {
		if entry.Host == host {
			return entry
		}
	}
	t.Fatalf("entry %q not found in %+v", host, result.Entries)
	return Entry{}
}

func sshConfigContains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func sshConfigAnyContains(list []string, substring string) bool {
	for _, item := range list {
		if strings.Contains(item, substring) {
			return true
		}
	}
	return false
}

func TestSSHConfigHostStarDefaults(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("home directory unavailable: %v", err)
	}
	data := `
# Global defaults, declared before the concrete hosts.
Host *
    User global-user
    Port 2200
    IdentityFile ~/.ssh/id_global
    ProxyJump bastion

Host web
    HostName web.example.com
    User web-user

Host db
    HostName = "db.example.com"
    IdentityFile "~/.ssh/id db"
`
	result, err := Parse([]byte(data), "", 0)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %+v, want 2 concrete hosts", result.Entries)
	}
	if len(result.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", result.Warnings)
	}
	if got := strings.Join(result.Skipped, ","); got != "*" {
		t.Fatalf("skipped = %q, want %q", got, "*")
	}

	web := sshConfigFindEntry(t, result, "web")
	if web.HostName != "web.example.com" {
		t.Fatalf("web HostName = %q", web.HostName)
	}
	if web.Port != "2200" {
		t.Fatalf("web Port = %q, want inherited 2200", web.Port)
	}
	if web.User != "web-user" {
		t.Fatalf("web User = %q, want explicit value over Host * default", web.User)
	}
	if want := filepath.Join(home, ".ssh", "id_global"); web.IdentityFile != want {
		t.Fatalf("web IdentityFile = %q, want %q", web.IdentityFile, want)
	}
	if web.ProxyJump != "bastion" {
		t.Fatalf("web ProxyJump = %q, want inherited bastion", web.ProxyJump)
	}
	if web.AuthKind != "key" {
		t.Fatalf("web AuthKind = %q, want key", web.AuthKind)
	}

	db := sshConfigFindEntry(t, result, "db")
	if db.HostName != "db.example.com" {
		t.Fatalf("db HostName = %q", db.HostName)
	}
	if db.Port != "2200" || db.User != "global-user" || db.ProxyJump != "bastion" {
		t.Fatalf("db defaults = %+v", db)
	}
	if want := filepath.Join(home, ".ssh", "id db"); db.IdentityFile != want {
		t.Fatalf("db IdentityFile = %q, want %q", db.IdentityFile, want)
	}
	if db.AuthKind != "key" {
		t.Fatalf("db AuthKind = %q, want key", db.AuthKind)
	}
}

func TestSSHConfigWildcardSkipped(t *testing.T) {
	data := `
Host *.example.com
    HostName ignored.example.com
Host web?
    User nobody
Host !bad
    Port 1
Host *
    User fallback
Host prod
    HostName prod.example.com
Host concrete-ok *.corp
    User mixed-user
`
	result, err := Parse([]byte(data), "", 0)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %+v, want prod and concrete-ok only", result.Entries)
	}
	if sshConfigFindEntry(t, result, "prod").HostName != "prod.example.com" {
		t.Fatalf("prod entry missing HostName: %+v", result.Entries)
	}
	if got := sshConfigFindEntry(t, result, "concrete-ok"); got.User != "mixed-user" || got.HostName != "" {
		t.Fatalf("concrete-ok = %+v, wildcard block options must not leak", got)
	}
	for _, host := range []string{"*.example.com", "web?", "!bad"} {
		if !sshConfigContains(result.Skipped, host) {
			t.Fatalf("skipped = %v, missing %q", result.Skipped, host)
		}
	}
	if got := strings.Join(result.Skipped, ","); got != "*.example.com,web?,!bad,*,*.corp" {
		t.Fatalf("skipped = %q", got)
	}
	if len(result.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", result.Warnings)
	}
}

func TestSSHConfigMultiplePatternsFirstValueWins(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("home directory unavailable: %v", err)
	}
	data := `
Host *
    Port 2200
Host alpha beta alpha
    User first
    HostName shared.example.com
    ProxyJump jump-alias
Host beta
    User second
    Port 2222
    IdentityFile ~/.ssh/id_beta
Host alpha
    HostName other.example.com
`
	result, err := Parse([]byte(data), "", 0)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %+v, duplicate aliases must be de-duplicated", result.Entries)
	}
	if result.Entries[0].Host != "alpha" || result.Entries[1].Host != "beta" {
		t.Fatalf("entry order = %q,%q", result.Entries[0].Host, result.Entries[1].Host)
	}

	alpha := sshConfigFindEntry(t, result, "alpha")
	if alpha.User != "first" || alpha.HostName != "shared.example.com" {
		t.Fatalf("alpha first-value merge = %+v", alpha)
	}
	if alpha.Port != "2200" {
		t.Fatalf("alpha Port = %q, want Host * default", alpha.Port)
	}
	if alpha.IdentityFile != "" || alpha.AuthKind != "agent" {
		t.Fatalf("alpha identity/auth = %q/%q, want empty/agent", alpha.IdentityFile, alpha.AuthKind)
	}
	if alpha.ProxyJump != "jump-alias" {
		t.Fatalf("alpha ProxyJump = %q", alpha.ProxyJump)
	}

	beta := sshConfigFindEntry(t, result, "beta")
	if beta.User != "first" || beta.HostName != "shared.example.com" {
		t.Fatalf("beta first-value merge = %+v", beta)
	}
	if beta.Port != "2222" {
		t.Fatalf("beta Port = %q, want explicit 2222", beta.Port)
	}
	if want := filepath.Join(home, ".ssh", "id_beta"); beta.IdentityFile != want {
		t.Fatalf("beta IdentityFile = %q, want %q", beta.IdentityFile, want)
	}
	if beta.AuthKind != "key" {
		t.Fatalf("beta AuthKind = %q, want key", beta.AuthKind)
	}
}

func TestSSHConfigProxyJumpPreserved(t *testing.T) {
	data := `
Host target
    HostName 10.0.0.5
    ProxyJump ops@bastion:2222
Host proxy-by-alias
    HostName 10.0.0.6
    proxyjump=jump-alias
`
	result, err := Parse([]byte(data), "", 0)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := sshConfigFindEntry(t, result, "target").ProxyJump; got != "ops@bastion:2222" {
		t.Fatalf("target ProxyJump = %q", got)
	}
	if got := sshConfigFindEntry(t, result, "proxy-by-alias").ProxyJump; got != "jump-alias" {
		t.Fatalf("proxy-by-alias ProxyJump = %q, must remain an alias for the caller", got)
	}
}

func TestSSHConfigIncludeGlobRelativeAndMissing(t *testing.T) {
	dir := t.TempDir()
	writeSSHConfigFile(t, filepath.Join(dir, "conf.d", "10-alpha.conf"), `
Host alpha
    HostName alpha.example.com
Include nested/more.conf
`)
	writeSSHConfigFile(t, filepath.Join(dir, "conf.d", "20-beta.conf"), `
Host beta
    HostName beta.example.com
    User beta-user
`)
	writeSSHConfigFile(t, filepath.Join(dir, "conf.d", "nested", "more.conf"), `
Host nested
    HostName nested.example.com
`)
	mainPath := filepath.Join(dir, "main.conf")
	writeSSHConfigFile(t, mainPath, `
Include conf.d/*.conf
Include missing-*.conf
Host root
    HostName root.example.com
`)

	result, err := ParseFile(mainPath)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if got := len(result.Entries); got != 4 {
		t.Fatalf("entries = %d (%+v), want 4", got, result.Entries)
	}
	wantOrder := []string{"alpha", "nested", "beta", "root"}
	for i, want := range wantOrder {
		if result.Entries[i].Host != want {
			t.Fatalf("entry %d = %q, want %q (full order %+v)", i, result.Entries[i].Host, want, result.Entries)
		}
	}
	if got := sshConfigFindEntry(t, result, "alpha").HostName; got != "alpha.example.com" {
		t.Fatalf("alpha HostName = %q", got)
	}
	if got := sshConfigFindEntry(t, result, "nested").HostName; got != "nested.example.com" {
		t.Fatalf("nested HostName = %q", got)
	}
	beta := sshConfigFindEntry(t, result, "beta")
	if beta.HostName != "beta.example.com" || beta.User != "beta-user" {
		t.Fatalf("beta = %+v", beta)
	}
	root := sshConfigFindEntry(t, result, "root")
	if root.HostName != "root.example.com" || root.User != "" {
		t.Fatalf("root = %+v, beta options must not leak into root", root)
	}
	if !sshConfigAnyContains(result.Warnings, "missing-*.conf") {
		t.Fatalf("warnings = %v, want missing include warning", result.Warnings)
	}
	if len(result.Warnings) != 1 {
		t.Fatalf("warnings = %v, want exactly the unmatched include warning", result.Warnings)
	}
}

func TestSSHConfigIncludeDepthAndCycle(t *testing.T) {
	t.Run("depth", func(t *testing.T) {
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.conf")
		writeSSHConfigFile(t, rootPath, `
Include inc1.conf
Host h0
    HostName h0.example.com
`)
		for i := 1; i <= 6; i++ {
			var content strings.Builder
			content.WriteString("Host h")
			content.WriteString(string(rune('0' + i)))
			content.WriteString("\n    HostName h")
			content.WriteString(string(rune('0' + i)))
			content.WriteString(".example.com\n")
			if i < 6 {
				content.WriteString("Include inc")
				content.WriteString(string(rune('0' + i + 1)))
				content.WriteString(".conf\n")
			}
			writeSSHConfigFile(t, filepath.Join(dir, "inc"+string(rune('0'+i))+".conf"), content.String())
		}

		result, err := ParseFile(rootPath)
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		for i := 1; i <= 5; i++ {
			name := "h" + string(rune('0'+i))
			entry := sshConfigFindEntry(t, result, name)
			if entry.HostName != name+".example.com" {
				t.Fatalf("%s = %+v", name, entry)
			}
		}
		if sshConfigFindEntry(t, result, "h0").HostName != "h0.example.com" {
			t.Fatalf("root host h0 missing")
		}
		for _, entry := range result.Entries {
			if entry.Host == "h6" {
				t.Fatalf("inc6.conf was parsed beyond max include depth: %+v", result.Entries)
			}
		}
		if len(result.Entries) != 6 {
			t.Fatalf("entries = %+v, want h0..h5", result.Entries)
		}
		if len(result.Warnings) != 1 || !sshConfigAnyContains(result.Warnings, "depth") {
			t.Fatalf("warnings = %v, want one include depth warning", result.Warnings)
		}
	})

	t.Run("cycle", func(t *testing.T) {
		dir := t.TempDir()
		aPath := filepath.Join(dir, "a.conf")
		writeSSHConfigFile(t, aPath, `
Host from-a
    HostName a.example.com
Include b.conf
`)
		writeSSHConfigFile(t, filepath.Join(dir, "b.conf"), `
Host from-b
    HostName b.example.com
Include a.conf
`)

		result, err := ParseFile(aPath)
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		if len(result.Entries) != 2 {
			t.Fatalf("entries = %+v, want from-a and from-b once", result.Entries)
		}
		if sshConfigFindEntry(t, result, "from-a").HostName != "a.example.com" {
			t.Fatalf("from-a missing/incorrect")
		}
		if sshConfigFindEntry(t, result, "from-b").HostName != "b.example.com" {
			t.Fatalf("from-b missing/incorrect")
		}
		if len(result.Warnings) != 1 || !sshConfigAnyContains(result.Warnings, "cycle") {
			t.Fatalf("warnings = %v, want one include cycle warning", result.Warnings)
		}
	})
}

func TestSSHConfigCommentsAndQuotes(t *testing.T) {
	data := `
# full-line comment
Host "quoted host" # trailing host comment
    # indented comment
    HostName = "quoted.example.com" # inline comment
    User 'alice smith'
    IdentityFile "/tmp/my keys/id_rsa"
    Port=2200 # trailing port comment
Host eq-host
    HostName=eq.example.com
    User=eq-user
    ProxyJump="jump host" # comment
`
	result, err := Parse([]byte(data), "", 0)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(result.Entries) != 2 || len(result.Skipped) != 0 || len(result.Warnings) != 0 {
		t.Fatalf("result = %+v, want two clean entries", result)
	}

	quoted := sshConfigFindEntry(t, result, "quoted host")
	if quoted.HostName != "quoted.example.com" {
		t.Fatalf("quoted HostName = %q", quoted.HostName)
	}
	if quoted.User != "alice smith" {
		t.Fatalf("quoted User = %q", quoted.User)
	}
	if quoted.IdentityFile != "/tmp/my keys/id_rsa" {
		t.Fatalf("quoted IdentityFile = %q", quoted.IdentityFile)
	}
	if quoted.Port != "2200" {
		t.Fatalf("quoted Port = %q", quoted.Port)
	}
	if quoted.AuthKind != "key" {
		t.Fatalf("quoted AuthKind = %q, want key", quoted.AuthKind)
	}

	eq := sshConfigFindEntry(t, result, "eq-host")
	if eq.HostName != "eq.example.com" || eq.User != "eq-user" || eq.ProxyJump != "jump host" {
		t.Fatalf("eq-host = %+v", eq)
	}
	if eq.Port != "" || eq.IdentityFile != "" || eq.AuthKind != "agent" {
		t.Fatalf("eq-host defaults = %+v, want empty port/identity and agent auth", eq)
	}
}

func TestSSHConfigMissingIncludeAndParseFileErrors(t *testing.T) {
	dir := t.TempDir()
	result, err := Parse([]byte("Include does-not-exist.conf\nHost ok\n    HostName ok.example.com\n"), dir, 0)
	if err != nil {
		t.Fatalf("Parse missing include: %v", err)
	}
	if len(result.Entries) != 1 || result.Entries[0].Host != "ok" {
		t.Fatalf("entries = %+v, want ok", result.Entries)
	}
	if len(result.Warnings) != 1 || !sshConfigAnyContains(result.Warnings, "does-not-exist.conf") {
		t.Fatalf("warnings = %v, want one unmatched include warning", result.Warnings)
	}

	if _, err := ParseFile(filepath.Join(dir, "missing.conf")); err == nil {
		t.Fatalf("ParseFile on a missing file returned nil error")
	}
}
