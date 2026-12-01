package ssh

import (
	"path/filepath"
	"testing"
)

func TestSFTPIndependentColdRecovery(t *testing.T) {
	for _, mode := range []string{"unknown-attempt", "published-target-deleted", "audit-marker-after-reconfirm"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			payload := []byte("review payload")
			scene := m2Scene{attemptID: "review-attempt", target: filepath.Join(dir, "out"), tempData: payload}
			if mode == "unknown-attempt" {
				scene.targetNow = payload
			}
			if mode == "published-target-deleted" {
				scene.phase = "published"
			}
			writeM2Scene(t, dir, scene)
			id := taskIDOfScene(t, dir)
			store, mgr, err := reopenPersistent(t, dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer mgr.Close()
			state, _, _ := mgr.TaskState(id)
			rec, err := store.LoadTask(id)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			var auditState string
			audit := func(r TaskAuditRequest) (bool, error) { calls++; auditState = r.State; return true, nil }
			if _, err := mgr.ReconcileAudit(audit); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "unknown-attempt":
				if state != TaskCommitUnknown || rec.Attempts[0].State != TaskCommitUnknown {
					t.Fatalf("manager=%s persisted task=%s persisted attempt=%s", state, rec.State, rec.Attempts[0].State)
				}
			case "published-target-deleted":
				if state != TaskCommitUnknown || rec.Phase != "published" || auditState != "" {
					t.Fatalf("state=%s stored phase=%s audit=%q", state, rec.Phase, auditState)
				}
			case "audit-marker-after-reconfirm":
				reconciled, err := store.LoadTask(id)
				if err != nil {
					t.Fatal(err)
				}
				if !reconciled.Attempts[0].AuditWritten {
					t.Fatal("audit was never marked")
				}
				if err := mgr.ReconfirmOverwrite(id); err != nil {
					t.Fatal(err)
				}
				reconfirmed, err := store.LoadTask(id)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := mgr.ReconcileAudit(audit); err != nil {
					t.Fatal(err)
				}
				if !reconfirmed.Attempts[0].AuditWritten || calls != 1 {
					t.Fatalf("after reconciliation=%t after reconfirmation=%t callbacks=%d", reconciled.Attempts[0].AuditWritten, reconfirmed.Attempts[0].AuditWritten, calls)
				}
			}
		})
	}
}
