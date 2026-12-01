package ssh

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSFTPG111ColdRecoveryAttemptConsistency(t *testing.T) {
	for _, mode := range []string{"target-unreadable", "attempt-registered-before-dial"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "out")
			writeM2Scene(t, dir, m2Scene{attemptID: "first", target: target, tempData: []byte("payload")})
			id := taskIDOfScene(t, dir)
			want := TaskCommitUnknown
			if mode == "target-unreadable" {
				if err := os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				store, err := OpenTaskStore(dir)
				if err != nil {
					t.Fatal(err)
				}
				rec, err := store.LoadTask(id)
				if err != nil {
					t.Fatal(err)
				}
				rec.Phase = ""
				rec.TempSHA256 = ""
				rec.TempBytes = 0
				if err := store.SaveTask(id, rec); err != nil {
					t.Fatal(err)
				}
				if err := store.Close(); err != nil {
					t.Fatal(err)
				}
				want = TaskFailed
			}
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
			if state != want || rec.State != want || rec.Attempts[0].State != want {
				t.Fatalf("expected %s: manager=%s persisted task=%s persisted attempt=%s", want, state, rec.State, rec.Attempts[0].State)
			}
		})
	}
}
