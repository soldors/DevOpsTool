// Package ocihook implements OpsTool's local OCI Hook tracing engine.
//
// protocol.go is pure Go (no Windows imports) so the binary protocol can be
// unit-tested on any host. The native side is native/ocihook/include/protocol.h.
package ocihook

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"opstool/internal/adapters/tracer"
)

const (
	Magic      uint32 = 0x4F434954
	Version    uint8  = 1
	MaxBody           = 256 << 10
	SQLLimit          = 32 << 10
	ValueLimit        = 4 << 10
	MaxBinds          = 128
)

const (
	FrameHello     uint8 = 1
	FrameSQLExec   uint8 = 2
	FrameFetchDone uint8 = 3
	FrameTxEvent   uint8 = 4
	FrameHeartbeat uint8 = 5
	FrameCmdStart  uint8 = 16
	FrameCmdStop   uint8 = 17
	FrameCmdPing   uint8 = 18
)

const (
	FlagTruncatedSQL   uint16 = 1 << 0
	FlagTruncatedBinds uint16 = 1 << 1
	FlagIsError        uint16 = 1 << 2
)

const (
	TxCommit   uint8 = 1
	TxRollback uint8 = 2
)

var (
	ErrBadMagic      = errors.New("ocihook: bad frame magic")
	ErrBadVersion    = errors.New("ocihook: unsupported protocol version")
	ErrFrameTooLarge = errors.New("ocihook: frame body exceeds 256 KiB")
	ErrTruncated     = errors.New("ocihook: truncated frame")
)

// Frame is one decoded protocol frame. Body is bounded to MaxBody.
type Frame struct {
	Type  uint8
	Flags uint16
	Body  []byte
}

type Hello struct {
	Protocol uint32
	Arch     uint32
	PID      uint32
	Reserved uint32
}

type Heartbeat struct {
	TimestampUnixNs int64
	Dropped         uint64
}

type Bind struct {
	Name     string
	TypeName string
	Value    string
}

type SQLExec struct {
	Seq             uint64
	Dropped         uint64
	StmtPtr         uint64
	SvcPtr          uint64
	TimestampUnixNs int64
	DurationUS      uint64
	RowCount        int64
	OraCode         int32
	Login           string
	Database        string
	SQL             string
	OraMsg          string
	Binds           []Bind
}

type FetchDone struct {
	ExecSeq         uint64
	StmtPtr         uint64
	RowCount        int64
	FetchDurationUS uint64
	TimestampUnixNs int64
}

type TxEvent struct {
	Seq             uint64
	Dropped         uint64
	SvcPtr          uint64
	TimestampUnixNs int64
	DurationUS      uint64
	Kind            uint8
	Login           string
	Database        string
}

// EncodeFrame builds a complete frame (header + body).
func EncodeFrame(typ uint8, flags uint16, body []byte) ([]byte, error) {
	if len(body) > MaxBody {
		return nil, ErrFrameTooLarge
	}
	out := make([]byte, 12+len(body))
	binary.LittleEndian.PutUint32(out[0:4], Magic)
	out[4] = Version
	out[5] = typ
	binary.LittleEndian.PutUint16(out[6:8], flags)
	binary.LittleEndian.PutUint32(out[8:12], uint32(len(body)))
	copy(out[12:], body)
	return out, nil
}

func EncodeControl(typ uint8) []byte {
	b, _ := EncodeFrame(typ, 0, nil)
	return b
}

// DecodeFrameBytes validates a single complete frame.
func DecodeFrameBytes(data []byte) (Frame, error) {
	if len(data) < 12 {
		return Frame{}, ErrTruncated
	}
	if binary.LittleEndian.Uint32(data[0:4]) != Magic {
		return Frame{}, ErrBadMagic
	}
	if data[4] != Version {
		return Frame{}, ErrBadVersion
	}
	n := binary.LittleEndian.Uint32(data[8:12])
	if n > MaxBody {
		return Frame{}, ErrFrameTooLarge
	}
	if len(data) != 12+int(n) {
		return Frame{}, ErrTruncated
	}
	return Frame{Type: data[5], Flags: binary.LittleEndian.Uint16(data[6:8]), Body: append([]byte(nil), data[12:]...)}, nil
}

// ReadFrame reads one frame. Unknown frame types are left to the caller.
func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	if binary.LittleEndian.Uint32(hdr[0:4]) != Magic {
		return Frame{}, ErrBadMagic
	}
	if hdr[4] != Version {
		return Frame{}, ErrBadVersion
	}
	n := binary.LittleEndian.Uint32(hdr[8:12])
	if n > MaxBody {
		return Frame{}, fmt.Errorf("%w: %d bytes", ErrFrameTooLarge, n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Frame{}, ErrTruncated
		}
		return Frame{}, err
	}
	return Frame{Type: hdr[5], Flags: binary.LittleEndian.Uint16(hdr[6:8]), Body: body}, nil
}

// ---- body builders ----

type bodyWriter struct{ b []byte }

func (w *bodyWriter) u8(v uint8)   { w.b = append(w.b, v) }
func (w *bodyWriter) u16(v uint16) { w.b = binary.LittleEndian.AppendUint16(w.b, v) }
func (w *bodyWriter) u32(v uint32) { w.b = binary.LittleEndian.AppendUint32(w.b, v) }
func (w *bodyWriter) u64(v uint64) { w.b = binary.LittleEndian.AppendUint64(w.b, v) }
func (w *bodyWriter) i32(v int32)  { w.u32(uint32(v)) }
func (w *bodyWriter) i64(v int64)  { w.u64(uint64(v)) }
func (w *bodyWriter) str(s string) { w.u32(uint32(len(s))); w.b = append(w.b, s...) }

func EncodeHello(h Hello) []byte {
	var w bodyWriter
	w.u32(h.Protocol)
	w.u32(h.Arch)
	w.u32(h.PID)
	w.u32(h.Reserved)
	b, _ := EncodeFrame(FrameHello, 0, w.b)
	return b
}

func EncodeSQLExec(e SQLExec) ([]byte, uint16) {
	var w bodyWriter
	w.u64(e.Seq)
	w.u64(e.Dropped)
	w.u64(e.StmtPtr)
	w.u64(e.SvcPtr)
	w.i64(e.TimestampUnixNs)
	w.u64(e.DurationUS)
	w.i64(e.RowCount)
	w.i32(e.OraCode)
	w.str(e.Login)
	w.str(e.Database)
	w.str(e.SQL)
	w.str(e.OraMsg)
	w.u32(uint32(len(e.Binds)))
	for _, b := range e.Binds {
		w.str(b.Name)
		w.str(b.TypeName)
		w.str(b.Value)
	}
	b, _ := EncodeFrame(FrameSQLExec, 0, w.b)
	return b, 0
}

func EncodeFetchDone(e FetchDone) []byte {
	var w bodyWriter
	w.u64(e.ExecSeq)
	w.u64(e.StmtPtr)
	w.i64(e.RowCount)
	w.u64(e.FetchDurationUS)
	w.i64(e.TimestampUnixNs)
	b, _ := EncodeFrame(FrameFetchDone, 0, w.b)
	return b
}

func EncodeTxEvent(e TxEvent) []byte {
	var w bodyWriter
	w.u64(e.Seq)
	w.u64(e.Dropped)
	w.u64(e.SvcPtr)
	w.i64(e.TimestampUnixNs)
	w.u64(e.DurationUS)
	w.u8(e.Kind)
	w.str(e.Login)
	w.str(e.Database)
	b, _ := EncodeFrame(FrameTxEvent, 0, w.b)
	return b
}

func EncodeHeartbeat(e Heartbeat) []byte {
	var w bodyWriter
	w.i64(e.TimestampUnixNs)
	w.u64(e.Dropped)
	b, _ := EncodeFrame(FrameHeartbeat, 0, w.b)
	return b
}

// ---- body decoder ----

type bodyReader struct {
	b   []byte
	pos int
}

func (r *bodyReader) need(n int) error {
	if n < 0 || r.pos+n > len(r.b) {
		return ErrTruncated
	}
	return nil
}
func (r *bodyReader) u8() (uint8, error) {
	if err := r.need(1); err != nil {
		return 0, err
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}
func (r *bodyReader) u32() (uint32, error) {
	if err := r.need(4); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	return v, nil
}
func (r *bodyReader) u64() (uint64, error) {
	if err := r.need(8); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint64(r.b[r.pos:])
	r.pos += 8
	return v, nil
}
func (r *bodyReader) str() (string, error) {
	n, err := r.u32()
	if err != nil {
		return "", err
	}
	if uint64(n) > uint64(len(r.b)-r.pos) {
		return "", ErrTruncated
	}
	if err := r.need(int(n)); err != nil {
		return "", err
	}
	s := string(r.b[r.pos : r.pos+int(n)])
	r.pos += int(n)
	return s, nil
}
func (r *bodyReader) done() error {
	if r.pos != len(r.b) {
		return fmt.Errorf("ocihook: trailing %d bytes in frame body", len(r.b)-r.pos)
	}
	return nil
}

func DecodeHello(body []byte) (Hello, error) {
	r := bodyReader{b: body}
	var h Hello
	var err error
	if h.Protocol, err = r.u32(); err != nil {
		return h, err
	}
	if h.Arch, err = r.u32(); err != nil {
		return h, err
	}
	if h.PID, err = r.u32(); err != nil {
		return h, err
	}
	if h.Reserved, err = r.u32(); err != nil {
		return h, err
	}
	return h, r.done()
}

func DecodeHeartbeat(body []byte) (Heartbeat, error) {
	r := bodyReader{b: body}
	var h Heartbeat
	ts, err := r.u64()
	if err != nil {
		return h, err
	}
	h.TimestampUnixNs = int64(ts)
	if h.Dropped, err = r.u64(); err != nil {
		return h, err
	}
	return h, r.done()
}

func DecodeSQLExec(flags uint16, body []byte) (SQLExec, error) {
	r := bodyReader{b: body}
	var e SQLExec
	var err error
	if e.Seq, err = r.u64(); err != nil {
		return e, err
	}
	if e.Dropped, err = r.u64(); err != nil {
		return e, err
	}
	if e.StmtPtr, err = r.u64(); err != nil {
		return e, err
	}
	if e.SvcPtr, err = r.u64(); err != nil {
		return e, err
	}
	ts, err := r.u64()
	if err != nil {
		return e, err
	}
	e.TimestampUnixNs = int64(ts)
	if e.DurationUS, err = r.u64(); err != nil {
		return e, err
	}
	rows, err := r.u64()
	if err != nil {
		return e, err
	}
	e.RowCount = int64(rows)
	code, err := r.u32()
	if err != nil {
		return e, err
	}
	e.OraCode = int32(code)
	if e.Login, err = r.str(); err != nil {
		return e, err
	}
	if e.Database, err = r.str(); err != nil {
		return e, err
	}
	if e.SQL, err = r.str(); err != nil {
		return e, err
	}
	if e.OraMsg, err = r.str(); err != nil {
		return e, err
	}
	n, err := r.u32()
	if err != nil {
		return e, err
	}
	if n > MaxBinds {
		return e, fmt.Errorf("ocihook: implausible bind count %d", n)
	}
	if int(n) > len(body)/6+1 { // each bind has at least three u32 length fields
		return e, ErrTruncated
	}
	e.Binds = make([]Bind, 0, n)
	for i := uint32(0); i < n; i++ {
		var b Bind
		if b.Name, err = r.str(); err != nil {
			return e, err
		}
		if b.TypeName, err = r.str(); err != nil {
			return e, err
		}
		if b.Value, err = r.str(); err != nil {
			return e, err
		}
		e.Binds = append(e.Binds, b)
	}
	return e, r.done()
}

func DecodeFetchDone(body []byte) (FetchDone, error) {
	r := bodyReader{b: body}
	var f FetchDone
	var err error
	if f.ExecSeq, err = r.u64(); err != nil {
		return f, err
	}
	if f.StmtPtr, err = r.u64(); err != nil {
		return f, err
	}
	v, err := r.u64()
	if err != nil {
		return f, err
	}
	f.RowCount = int64(v)
	if f.FetchDurationUS, err = r.u64(); err != nil {
		return f, err
	}
	ts, err := r.u64()
	if err != nil {
		return f, err
	}
	f.TimestampUnixNs = int64(ts)
	return f, r.done()
}

func DecodeTxEvent(body []byte) (TxEvent, error) {
	r := bodyReader{b: body}
	var e TxEvent
	var err error
	if e.Seq, err = r.u64(); err != nil {
		return e, err
	}
	if e.Dropped, err = r.u64(); err != nil {
		return e, err
	}
	if e.SvcPtr, err = r.u64(); err != nil {
		return e, err
	}
	ts, err := r.u64()
	if err != nil {
		return e, err
	}
	e.TimestampUnixNs = int64(ts)
	if e.DurationUS, err = r.u64(); err != nil {
		return e, err
	}
	if e.Kind, err = r.u8(); err != nil {
		return e, err
	}
	if e.Login, err = r.str(); err != nil {
		return e, err
	}
	if e.Database, err = r.str(); err != nil {
		return e, err
	}
	return e, r.done()
}

// ---- conversion to tracer.TraceEvent ----

// LocalSensitive mirrors cmd/opstool/tracer_self_windows.go's localSensitive.
// SQL that may contain credentials is omitted, never partially redacted.
var LocalSensitive = regexp.MustCompile(`(?i)\b(identified|password|credential|secret|token)\b`)

func sanitizeLocalSQL(sql string) (string, bool) {
	if len(sql) > SQLLimit {
		return "[SQL 超过 32 KiB，已省略]", true
	}
	if LocalSensitive.MatchString(sql) {
		return "[可能包含凭据，已省略 SQL]", true
	}
	return sql, false
}

type ConvertOptions struct {
	TargetPID int
	AppName   string
	Host      string
	SlowMS    float64
}

func ConvertSQLExec(flags uint16, e SQLExec, opt ConvertOptions) tracer.TraceEvent {
	sql, _ := sanitizeLocalSQL(e.SQL)
	if flags&FlagTruncatedSQL != 0 {
		sql = "[SQL 超过 32 KiB，已省略]"
	}
	ev := tracer.TraceEvent{
		Engine: tracer.EngineOracle, Kind: tracer.KindSQL,
		OracleSample: "本机 OCI", ClientPID: opt.TargetPID, AppName: opt.AppName, ClientHost: opt.Host,
		Login: e.Login, Database: e.Database, SQL: sql, RowCount: e.RowCount,
		DurationMS: float64(e.DurationUS) / 1000.0, Executions: 1,
		At: time.Unix(0, e.TimestampUnixNs),
	}
	if ev.At.IsZero() || e.TimestampUnixNs == 0 {
		ev.At = time.Now()
	}
	for _, b := range e.Binds {
		ev.Params = append(ev.Params, tracer.Param{Name: b.Name, Type: b.TypeName, Value: b.Value})
	}
	ev.Error = flags&FlagIsError != 0 || e.OraCode != 0
	slow := opt.SlowMS
	if slow <= 0 {
		slow = 500
	}
	ev.Slow = ev.DurationMS >= slow
	ev.Raw = map[string]string{"result": "OK"}
	if ev.Error {
		ev.Raw["result"] = "ERROR"
		if e.OraMsg != "" {
			ev.Raw["message"] = e.OraMsg
		} else if e.OraCode != 0 {
			ev.Raw["message"] = fmt.Sprintf("ORA-%05d", e.OraCode)
		}
	}
	if e.OraCode != 0 {
		ev.Raw["oraCode"] = itoa(int64(e.OraCode))
	}
	if e.Dropped != 0 {
		ev.Raw["dropped"] = itoa64(int64(e.Dropped))
	}
	if flags&FlagTruncatedSQL != 0 {
		ev.Raw["sqlTruncated"] = "1"
	}
	if flags&FlagTruncatedBinds != 0 {
		ev.Raw["bindsTruncated"] = "1"
	}
	root := strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";")))
	switch root {
	case "COMMIT", "COMMIT WORK":
		ev.Kind = "COMMIT"
	case "ROLLBACK", "ROLLBACK WORK":
		ev.Kind = "ROLLBACK"
	}
	ev.Fingerprint = tracer.Fingerprint(ev)
	return ev
}

func ConvertFetchDone(f FetchDone, opt ConvertOptions) tracer.TraceEvent {
	return tracer.TraceEvent{
		Engine: tracer.EngineOracle, Kind: "FETCH", OracleSample: "本机 OCI",
		ClientPID: opt.TargetPID, AppName: opt.AppName, ClientHost: opt.Host,
		At: time.Unix(0, f.TimestampUnixNs), RowCount: f.RowCount,
		DurationMS: float64(f.FetchDurationUS) / 1000.0,
		Raw:        map[string]string{"ociFetchFor": itoa64(int64(f.ExecSeq)), "ociStmt": itoa64(int64(f.StmtPtr))},
	}
}

func ConvertTxEvent(e TxEvent, opt ConvertOptions) tracer.TraceEvent {
	kind := tracer.EventKind("COMMIT")
	sql := "COMMIT"
	if e.Kind == TxRollback {
		kind, sql = "ROLLBACK", "ROLLBACK"
	}
	ev := tracer.TraceEvent{
		Engine: tracer.EngineOracle, Kind: kind, OracleSample: "本机 OCI",
		ClientPID: opt.TargetPID, AppName: opt.AppName, ClientHost: opt.Host,
		Login: e.Login, Database: e.Database, SQL: sql,
		DurationMS: float64(e.DurationUS) / 1000.0, Executions: 1, At: time.Unix(0, e.TimestampUnixNs),
		Raw: map[string]string{"result": "OK"},
	}
	if e.TimestampUnixNs == 0 {
		ev.At = time.Now()
	}
	ev.Fingerprint = tracer.Fingerprint(ev)
	return ev
}

func itoa(v int64) string   { return fmt.Sprintf("%d", v) }
func itoa64(v int64) string { return fmt.Sprintf("%d", v) }
