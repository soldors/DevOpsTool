package ssh

import (
    "os"
    "os/exec"
    "path/filepath"
    "testing"
    "time"

    "opstool/internal/core"
)

const reviewSameMode = "OPSTOOL_REVIEW_SFTP_PHASE_MODE"
const reviewSameDir = "OPSTOOL_REVIEW_SFTP_PHASE_DIR"
const reviewSameExit = 71

func TestPersistentTransferSecondReviewRequiresAttemptSpecificPublishEvidence(t *testing.T) {
    for _, mode := range []string{"identical-existing-target", "retry-before-dial"} {
        t.Run(mode, func(t *testing.T) {
            dir := t.TempDir()
            target := filepath.Join(dir, "out.bin")
            data := []byte("same content was already present")
            if mode == "retry-before-dial" {
                writeM2Scene(t, dir, m2Scene{attemptID:"review-old",target:target,tempData:data,targetNow:[]byte("different existing content")})
                store,err := OpenTaskStore(dir); if err != nil { t.Fatal(err) }
                id := taskIDOfScene(t,dir)
                rec,err := store.LoadTask(id); if err != nil { t.Fatal(err) }
                rec.Spec.Overwrite = true
                rec.Spec.TargetFingerprint = rec.TempSHA256
                rec.TargetBound = true
                rec.State = TaskInFlight
                rec.Attempts[0].State = TaskInFlight
                if err := store.SaveTask(id,rec); err != nil { t.Fatal(err) }
                if err := store.Close(); err != nil { t.Fatal(err) }
            } else if err := os.WriteFile(target,data,0600); err != nil { t.Fatal(err) }

            exe,err := os.Executable(); if err != nil { t.Fatal(err) }
            child := exec.Command(exe,"-test.run","^TestPersistentTransferSecondReviewChild$")
            child.Env = append(os.Environ(),reviewSameMode+"="+mode,reviewSameDir+"="+dir)
            out,err := child.CombinedOutput()
            if exitCodeOf(err) != reviewSameExit { t.Fatalf("child did not reach interruption: %v %s",err,out) }
            id := taskIDOfScene(t,dir)
            store,err := OpenTaskStore(dir); if err != nil { t.Fatal(err) }
            before,err := store.LoadTask(id); if err != nil { t.Fatal(err) }
            if err := store.Close(); err != nil { t.Fatal(err) }
            _,mgr,err := reopenPersistent(t,dir,nil); if err != nil { t.Fatal(err) }
            defer mgr.Close()
            state,n,_ := mgr.TaskState(id)
            successAudit:=0
            _,err = mgr.ReconcileAudit(func(req TaskAuditRequest)(bool,error){if req.State=="succeeded"{successAudit++};return true,nil})
            if err != nil {t.Fatal(err)}
            if state == TaskSucceeded || successAudit > 0 {
                t.Fatalf("unpublished attempt reported success: prior phase=%q attempt=%d temp=%q state=%s successAudit=%d", before.Phase,n,before.TempPath,state,successAudit)
            }
        })
    }
}

func TestPersistentTransferSecondReviewChild(t *testing.T) {
    mode,dir := os.Getenv(reviewSameMode),os.Getenv(reviewSameDir)
    if mode == "" {t.Skip("subprocess helper")}
    if mode == "retry-before-dial" {
        store,err := OpenTaskStore(dir); if err != nil {t.Fatal(err)}
        defer store.Close()
        events := core.NewDispatcher()
        mgr,err := NewTransferManagerWithStore(nil,events,store); if err != nil {t.Fatal(err)}
        defer mgr.Close()
        events.Subscribe(func(ev core.Event){if ev.State=="running" && ev.Attempt==2{os.Exit(reviewSameExit)}})
                id := taskIDOfScene(t,dir)
        state,_,_ := mgr.TaskState(id)
        if state != TaskCommitUnknown {t.Fatalf("expected previous unknown, got %s", state)}
        if err := os.WriteFile(filepath.Join(dir,"out.bin"),[]byte("same content was already present"),0600); err != nil {t.Fatal(err)}
        if err := mgr.ReconfirmOverwrite(id); err != nil {t.Fatal(err)}
        if _,err := mgr.RetryTask(ctxBackground(),id,nil,nil); err != nil {t.Fatal(err)}
    } else {
        data := []byte("same content was already present")
        srv,_ := m2RetrySrv(t,data)
        trust := m2TrustFor(t,srv)
        _,mgr,err := reopenPersistent(t,dir,trust); if err != nil {t.Fatal(err)}
        defer mgr.Close()
        mgr.SetPhaseProbeForTest("commit-prepared",func(){os.Exit(reviewSameExit)})
        spec := NewTransferTaskSpec(core.NewAssetID(),ftpTarget(srv),"r.bin",filepath.Join(dir,"out.bin"),true)
        if _,err := mgr.DownloadTask(ctxBackground(),spec,core.Secrets{"username":"ops","password":"pw-secret"},nil); err != nil {t.Fatal(err)}
    }
    time.Sleep(3*time.Second)
    t.Fatal("interruption not reached")
}
