package ocihook

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestProtocolRoundTrip(t *testing.T) {
	in := SQLExec{
		Seq: 42, Dropped: 3, StmtPtr: 0x1234, SvcPtr: 0x5678,
		TimestampUnixNs: time.Now().UnixNano(), DurationUS: 12345, RowCount: 7, OraCode: 942,
		Login: "scott", Database: "ORCLPDB1", SQL: "SELECT :x FROM dual", OraMsg: "ORA-00942: missing",
		Binds: []Bind{{Name: ":x", TypeName: "NUMBER", Value: "<NULL>"}, {Name: ":y", TypeName: "CHAR", Value: "中文"}},
	}
	raw, _ := EncodeSQLExec(in)
	f, err := DecodeFrameBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != FrameSQLExec || f.Flags != 0 {
		t.Fatalf("frame header: %+v", f)
	}
	out, err := DecodeSQLExec(f.Flags, f.Body)
	if err != nil {
		t.Fatal(err)
	}
	if out.Seq != in.Seq || out.SQL != in.SQL || out.OraCode != 942 || len(out.Binds) != 2 || out.Binds[1].Value != "中文" {
		t.Fatalf("roundtrip mismatch: %+v", out)
	}
	fd := FetchDone{ExecSeq: 42, StmtPtr: 1, RowCount: 12, FetchDurationUS: 555, TimestampUnixNs: 99}
	gotFd, err := DecodeFetchDone(mustBody(t, FrameFetchDone, EncodeFetchDone(fd)))
	if err != nil || gotFd != fd {
		t.Fatalf("fetch roundtrip: %+v %v", gotFd, err)
	}
	tx := TxEvent{Seq: 9, SvcPtr: 2, TimestampUnixNs: 123, DurationUS: 8, Kind: TxCommit, Login: "scott", Database: "db"}
	gotTx, err := DecodeTxEvent(mustBody(t, FrameTxEvent, EncodeTxEvent(tx)))
	if err != nil || gotTx != tx {
		t.Fatalf("tx roundtrip: %+v %v", gotTx, err)
	}
	hello := Hello{Protocol: 1, Arch: 1, PID: 3000}
	hb, err := ReadFrame(bytes.NewReader(EncodeHello(hello)))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeHello(hb.Body); err != nil || got != hello {
		t.Fatalf("hello roundtrip: %+v %v", got, err)
	}
	heart := Heartbeat{TimestampUnixNs: 77, Dropped: 4}
	gb, err := ReadFrame(bytes.NewReader(EncodeHeartbeat(heart)))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeHeartbeat(gb.Body); err != nil || got != heart {
		t.Fatalf("heartbeat roundtrip: %+v %v", got, err)
	}
}

func mustBody(t *testing.T, typ uint8, frame []byte) []byte {
	t.Helper()
	f, err := DecodeFrameBytes(frame)
	if err != nil || f.Type != typ {
		t.Fatalf("decode frame %d: %v (%+v)", typ, err, f)
	}
	return f.Body
}

func TestProtocolMalformed(t *testing.T) {
	if _, err := EncodeFrame(FrameSQLExec, 0, make([]byte, MaxBody+1)); err == nil {
		t.Fatal("oversize body accepted")
	}
	valid, _ := EncodeSQLExec(SQLExec{SQL: "select 1"})
	if _, err := DecodeFrameBytes(valid[:3]); err == nil {
		t.Fatal("truncated header accepted")
	}
	bad := append([]byte(nil), valid...)
	bad[0] ^= 1
	if _, err := DecodeFrameBytes(bad); err == nil {
		t.Fatal("bad magic accepted")
	}
	bad = append([]byte(nil), valid...)
	bad[4] = 99
	if _, err := DecodeFrameBytes(bad); err == nil {
		t.Fatal("bad version accepted")
	}
	bad = append([]byte(nil), valid...)
	bad[8], bad[9], bad[10], bad[11] = 0, 1, 5, 0
	if _, err := DecodeFrameBytes(append(bad, make([]byte, 10)...)); err == nil {
		t.Fatal("oversize header accepted")
	}
	if _, err := ReadFrame(bytes.NewReader([]byte{1, 2, 3})); err == nil {
		t.Fatal("short stream accepted")
	}
	for n := 0; n < len(valid); n++ {
		if _, err := DecodeFrameBytes(valid[:n]); err == nil {
			t.Fatalf("accepted truncated prefix len=%d", n)
		}
	}
	if _, err := DecodeSQLExec(0, make([]byte, 64)); err == nil {
		t.Fatal("malformed SQL body accepted")
	}
	// ABSURD bind count (0xFFFFFFFF) must fail before allocation.
	body := make([]byte, 0, 200)
	add := func(v uint64) {
		for i := 0; i < 8; i++ {
			body = append(body, byte(v>>(8*i)))
		}
	}
	for i := 0; i < 7; i++ {
		add(0)
	}
	body = append(body, 0, 0, 0, 0) // oraCode
	for i := 0; i < 4; i++ {
		body = append(body, 0, 0, 0, 0) // login, database, sql, oraMsg
	}
	body = append(body, 0xFF, 0xFF, 0xFF, 0xFF)
	if _, err := DecodeSQLExec(0, body); err == nil {
		t.Fatal("absurd bind count accepted")
	}
	body = make([]byte, 0, 100)
	for i := 0; i < 7; i++ {
		add(0)
	}
	body = append(body, make([]byte, 4+4*4)...)
	body = append(body, 129, 0, 0, 0)
	if _, err := DecodeSQLExec(0, body); err == nil {
		t.Fatal("129 bind count accepted")
	}
}

func TestSQLConversionSanitizeAndFields(t *testing.T) {
	large := "select '" + strings.Repeat("x", SQLLimit+10) + "' from dual"
	ev := ConvertSQLExec(0, SQLExec{TimestampUnixNs: 123, DurationUS: 600000, SQL: large}, ConvertOptions{TargetPID: 7})
	if ev.SQL != "[SQL 超过 32 KiB，已省略]" {
		t.Fatalf("large SQL not omitted: %q", ev.SQL[:20])
	}
	ev = ConvertSQLExec(0, SQLExec{SQL: "ALTER USER x IDENTIFIED BY y"}, ConvertOptions{})
	if ev.SQL != "[可能包含凭据，已省略 SQL]" {
		t.Fatalf("sensitive SQL not omitted: %q", ev.SQL)
	}
	flags := uint16(FlagTruncatedBinds | FlagIsError)
	e := SQLExec{
		Seq: 5, Dropped: 2, TimestampUnixNs: time.Now().UnixNano(), DurationUS: 1500, RowCount: 3, OraCode: 942,
		Login: "scott", Database: "ORCL", SQL: "select :a from dual", OraMsg: "ORA-00942: bad",
		Binds: []Bind{{Name: ":a", TypeName: "NUMBER", Value: "123"}},
	}
	ev = ConvertSQLExec(flags, e, ConvertOptions{TargetPID: 1234, AppName: "app.exe", Host: "myhost"})
	if ev.Engine != "oracle" || ev.OracleSample != "本机 OCI" || ev.ClientPID != 1234 || ev.AppName != "app.exe" ||
		ev.ClientHost != "myhost" || ev.Login != "scott" || ev.Database != "ORCL" || ev.RowCount != 3 ||
		ev.DurationMS != 1.5 || len(ev.Params) != 1 || ev.Params[0].Value != "123" || ev.Params[0].Type != "NUMBER" {
		t.Fatalf("conversion mismatch: %+v", ev)
	}
	if !ev.Error || ev.Raw["message"] != "ORA-00942: bad" || ev.Raw["bindsTruncated"] != "1" || ev.Raw["dropped"] != "2" {
		t.Fatalf("error/raw fields: %+v raw=%+v", ev, ev.Raw)
	}
	if ev.Fingerprint == "" || ev.Slow {
		t.Fatalf("fingerprint/slow: %+v", ev)
	}
	if ev.Executions != 1 {
		t.Fatalf("OCI exec event must count as one execution for Top SQL, got %d", ev.Executions)
	}
	truncated := ConvertSQLExec(FlagTruncatedSQL, SQLExec{SQL: strings.Repeat("x", 32<<10)}, ConvertOptions{})
	if truncated.SQL != "[SQL 超过 32 KiB，已省略]" {
		t.Fatalf("native truncated SQL flag not reflected in SQL text: %q", truncated.SQL)
	}
	slow := ConvertSQLExec(0, SQLExec{SQL: "select 1", DurationUS: 600000}, ConvertOptions{})
	if !slow.Slow {
		t.Fatal("600ms event must be Slow with default threshold")
	}
	tx := ConvertTxEvent(TxEvent{Seq: 1, TimestampUnixNs: 1, DurationUS: 2000, Kind: TxRollback}, ConvertOptions{})
	if tx.Kind != "ROLLBACK" || tx.SQL != "ROLLBACK" || tx.DurationMS != 2 {
		t.Fatalf("rollback conversion: %+v", tx)
	}
}
