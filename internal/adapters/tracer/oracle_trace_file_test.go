package tracer

import (
	"strings"
	"testing"
)

func TestParseOracleTraceExecutions(t *testing.T) {
	const query = "SELECT id\nFROM employees\nWHERE dept = :1"
	const cursor = `PARSING IN CURSOR #120 len=40 dep=0 uid=42 oct=3 lid=42 tim=1000000000 hv=1 ad='abcd' sqlid='abc123'
` + query + `
END OF STMT
`
	const first = `EXEC #120:c=1000,e=2500,p=1,cr=3,cu=2,mis=0,r=0,dep=0,og=1,plh=10,tim=1000002500
`
	const fetch = `FETCH #120:c=500,e=1000,p=2,cr=4,cu=1,mis=0,r=7,dep=0,og=1,plh=10,tim=1000003500
`
	type result struct {
		elapsed, cpu      float64
		gets, reads, rows int64
		failed            bool
	}
	for _, tc := range []struct {
		name    string
		input   string
		want    []result
		wantErr bool
	}{
		{
			name: "multiline SQL and separate executions on one cursor",
			input: cursor + first + fetch + `FETCH #120:c=250,e=500,p=0,cr=2,cu=0,mis=0,r=3,dep=0,og=1,plh=10,tim=1000004000
EXEC #120:c=2000,e=7000,p=0,cr=1,cu=0,mis=0,r=0,dep=0,og=1,plh=10,tim=1000011000
FETCH #120:c=1000,e=2000,p=1,cr=2,cu=1,mis=0,r=4,dep=0,og=1,plh=10,tim=1000013000
`,
			want: []result{{4, 1.75, 12, 3, 10, false}, {9, 3, 4, 1, 4, false}},
		},
		{
			name:  "execution error",
			input: cursor + first + "ERROR #120:err=942 tim=1000002600\n",
			want:  []result{{2.5, 1, 5, 1, 0, true}},
		},
		{
			name: "recursive cursor between execution and fetch",
			input: cursor + first + `PARSING IN CURSOR #121 len=18 dep=1 uid=0 oct=3 lid=0 tim=1000002600 hv=2 ad='ef01' sqlid='def456'
SELECT 1 FROM dual
END OF STMT
EXEC #121:c=100,e=200,p=5,cr=7,cu=2,mis=0,r=0,dep=1,og=1,plh=11,tim=1000002800
FETCH #121:c=100,e=200,p=3,cr=9,cu=0,mis=0,r=1,dep=1,og=1,plh=11,tim=1000003000
` + fetch,
			want: []result{{3.5, 1.5, 10, 3, 7, false}},
		},
		{name: "unrecognized input", input: "garbage\nnot a trace\n", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events, err := ParseOracleTrace(strings.NewReader(tc.input))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v, wantErr=%v", err, tc.wantErr)
			}
			if len(events) != len(tc.want) {
				t.Fatalf("got %d events, want %d: %+v", len(events), len(tc.want), events)
			}
			for i, ev := range events {
				if ev.SQLID != "abc123" || strings.TrimSpace(ev.SQL) != query || ev.Executions != 1 {
					t.Fatalf("event %d: SQL_ID=%q SQL=%q executions=%d", i, ev.SQLID, ev.SQL, ev.Executions)
				}
				got := result{ev.DurationMS, ev.CPUMS, ev.BufferGets, ev.DiskReads, ev.RowCount, ev.Error}
				if got != tc.want[i] {
					t.Errorf("event %d: %+v, want %+v", i, got, tc.want[i])
				}
			}
		})
	}
}
