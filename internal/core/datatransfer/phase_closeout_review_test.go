package datatransfer

import (
    "context"
    "os"
    "testing"

    "opstool/internal/core"
)

type phaseReviewSourceDriftBackend struct {
    *fakeImportBackend
}

func (b *phaseReviewSourceDriftBackend) OpenImport(ctx context.Context, plan *Plan, secrets core.Secrets, transactional bool) (ImportSession, error) {
    // Simulate a normal editor saving the CSV while the app opens its connection.
    if err := os.WriteFile(plan.Source().Path, []byte("id,label\n1,new\n"), 0600); err != nil {
        return nil,err
    }
    return b.fakeImportBackend.OpenImport(ctx,plan,secrets,transactional)
}

func TestPhaseCloseoutReviewUnconfirmedBytesNeverCommit(t *testing.T) {
    desc:=TableDescription{Exists:true,Kind:"table",Columns:[]TableColumn{
        {Name:"id",TypeName:"integer",Ordinal:1,CanInsert:true},
        {Name:"label",TypeName:"text",Ordinal:2,CanInsert:true},
    }}
    plan,confirmation,backend:=importPlanForTest(t,"id,label\n1,old\n",ModeAppend,TransactionPerBatch,desc)
    result,err:=ExecuteImport(context.Background(),ImportRequest{Plan:plan,Confirmation:confirmation},&phaseReviewSourceDriftBackend{backend},nil)
    if err==nil || result.RowsCommitted!=0 || backend.session.insertCount!=0 {
        t.Fatalf("unconfirmed source rows executed: state=%s tx=%s committed=%d args=%v err=%v",
            result.State,result.Transaction,result.RowsCommitted,backend.session.args,err)
    }
}
