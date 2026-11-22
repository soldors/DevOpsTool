package main

// D57/D58 · 认证方式、凭据引用与遮蔽录入模型测试。

import (
	"strings"
	"testing"

	"opstool/internal/core/credentials"
)

func TestD57AuthStatesDistinguished(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState(), authProv: newMockAuthProvider()}
	a := &d.app.api
	// 无认证
	a.authStyle = "none"
	if k := authStateKind(a); k != "none" {
		t.Fatalf("none -> %q", k)
	}
	// 未配置
	a.authStyle = "bearer"
	a.credRef = ""
	if k := authStateKind(a); k != "unconfigured" {
		t.Fatalf("unconfigured -> %q", k)
	}
	// 已引用
	d.refreshAuthRefs()
	_ = d.authProv.Put("cred://api/token", credentials.KindAPIKey, map[string]string{"apiKey": "secret"})
	d.refreshAuthRefs()
	a.credRef = "cred://api/token"
	if k := authStateKind(a); k != "referenced" {
		t.Fatalf("referenced -> %q", k)
	}
	// 失效（引用不在列表）
	a.credRef = "cred://gone"
	if k := authStateKind(a); k != "invalid" {
		t.Fatalf("invalid -> %q", k)
	}
}

func TestD57MaskedSecretNotReadBack(t *testing.T) {
	if got := maskedSecret("supersecretvalue"); got == "supersecretvalue" || got == "" {
		t.Fatalf("maskedSecret=%q must be masked and non-empty", got)
	}
	if got := maskedSecret(""); got != "" {
		t.Fatalf("empty masked=%q want empty", got)
	}
}

func TestD58CommitSavesReference(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState(), authProv: newMockAuthProvider()}
	a := &d.app.api
	a.authStyle = "apikey"
	d.openAuthModal()
	a.authDraftRef = "cred://api/payments"
	a.authDraftKey = "topsecret"
	if !d.commitAuthDraft() {
		t.Fatalf("commit failed: %s", a.authErr)
	}
	if a.credRef != "cred://api/payments" {
		t.Fatalf("credRef=%q", a.credRef)
	}
	if a.authDraftKey != "" {
		t.Fatal("draft secret not cleared after success")
	}
	if a.authModal {
		t.Fatal("modal should close on success")
	}
	// 引用出现在列表，可解析到秘密。
	found := false
	for _, r := range a.authRefs {
		if r.ref == "cred://api/payments" {
			found = true
		}
	}
	if !found {
		t.Fatal("saved ref not in authRefs")
	}
	if authStateKind(a) != "referenced" {
		t.Fatalf("state=%q want referenced", authStateKind(a))
	}
}

func TestD58FailurePreservesPriorBindingAndDraft(t *testing.T) {
	mp := newMockAuthProvider()
	d := &nativeWindow{dpi: 96, app: newAppState(), authProv: mp}
	a := &d.app.api
	a.authStyle = "apikey"
	// 先建立有效绑定。
	d.openAuthModal()
	a.authDraftRef = "cred://api/good"
	a.authDraftKey = "k1"
	if !d.commitAuthDraft() {
		t.Fatal("initial commit failed")
	}
	prev := a.credRef
	// 注入存储失败，尝试替换。
	mp.failPut = true
	d.openAuthModal()
	a.authDraftRef = "cred://api/bad"
	a.authDraftKey = "k2"
	if d.commitAuthDraft() {
		t.Fatal("commit should fail under failPut")
	}
	// 既有绑定不变，草稿保留。
	if a.credRef != prev {
		t.Fatalf("credRef changed to %q on failure, want %q", a.credRef, prev)
	}
	if a.authDraftRef != "cred://api/bad" || a.authDraftKey != "k2" {
		t.Fatal("draft not preserved on failure")
	}
	if a.authErr == "" {
		t.Fatal("expected error message on failure")
	}
	if strings.Contains(a.authErr, "k2") {
		t.Fatal("error message leaked secret")
	}
}

func TestD58CancelDoesNotChangeBinding(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState(), authProv: newMockAuthProvider()}
	a := &d.app.api
	a.authStyle = "apikey"
	a.credRef = "cred://api/existing"
	d.openAuthModal()
	a.authDraftRef = "cred://api/new"
	a.authDraftKey = "shoulddiscard"
	d.cancelAuthModal()
	if a.credRef != "cred://api/existing" {
		t.Fatalf("cancel changed credRef to %q", a.credRef)
	}
	if a.authDraftKey != "" || a.authModal {
		t.Fatal("cancel did not clear draft/modal")
	}
}
