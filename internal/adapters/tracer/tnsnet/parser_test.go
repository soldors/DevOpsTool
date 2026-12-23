package tnsnet

import (
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"opstool/internal/adapters/tracer"
)

func tnsDataPacket(payload string) []byte {
	return tnsDataBytes([]byte(payload))
}

func tnsDataBytes(payload []byte) []byte {
	total := tnsHeaderLen + 2 + len(payload)
	buf := make([]byte, total)
	binary.BigEndian.PutUint16(buf[0:2], uint16(total))
	buf[4] = tnsTypeData
	copy(buf[tnsHeaderLen+2:], payload)
	return buf
}

type emittedSQL struct {
	sql    string
	params []tracer.Param
	ms     float64
}

type sqlCollector struct {
	mu   sync.Mutex
	list []emittedSQL
}

func (c *sqlCollector) add(sql string, params []tracer.Param, ms float64, _ time.Time) {
	c.mu.Lock()
	c.list = append(c.list, emittedSQL{sql, params, ms})
	c.mu.Unlock()
}

func (c *sqlCollector) snapshot() []emittedSQL {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]emittedSQL(nil), c.list...)
}

func TestTNSParserConcurrentFeedAndResponse(t *testing.T) {
	var col sqlCollector
	p := newParser(col.add)

	p.feed(tnsDataPacket("SELECT * FROM HIS_PATIENT WHERE ID = 100"))
	time.Sleep(35 * time.Millisecond)
	p.response(time.Now())
	got := col.snapshot()
	if len(got) != 1 || !strings.Contains(got[0].sql, "HIS_PATIENT") {
		t.Fatalf("first SQL emission = %#v", got)
	}
	if got[0].ms < 20 || got[0].ms > 2000 {
		t.Fatalf("RTT = %.3f ms, want approximately 35 ms", got[0].ms)
	}

	// Three consecutive requests with no intervening response: the previous
	// pending SQL must be flushed (not overwritten) each time.
	p.feed(tnsDataPacket("SELECT 1111 FROM dual_a"))
	p.feed(tnsDataPacket("SELECT 2222 FROM dual_b"))
	p.feed(tnsDataPacket("SELECT 3333 FROM dual_c"))
	p.response(time.Now())
	got = col.snapshot()
	if len(got) != 4 {
		t.Fatalf("continuous SQL lost: got %d emissions", len(got))
	}
	wantOrder := []string{"dual_a", "dual_b", "dual_c"}
	for i, want := range wantOrder {
		if !strings.Contains(got[i+1].sql, want) {
			t.Fatalf("emission %d = %q, want %q", i+1, got[i+1].sql, want)
		}
	}

	// Concurrent feed/response on one parser must not race (also run with -race).
	var col2 sqlCollector
	p2 := newParser(col2.add)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 80; i++ {
			p2.feed(tnsDataPacket(fmt.Sprintf("SELECT %d FROM concurrent_t", i)))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 80; i++ {
			p2.response(time.Now())
			time.Sleep(time.Microsecond)
		}
	}()
	wg.Wait()
	p2.response(time.Now())
	if len(col2.snapshot()) == 0 {
		t.Fatal("concurrent feed/response captured no SQL")
	}
}

func TestTNSParserEncodingsAndOPI(t *testing.T) {
	want := "SELECT name FROM dict_number WHERE name='患者'"
	raw, _, err := transform.String(simplifiedchinese.GB18030.NewEncoder(), want)
	if err != nil {
		t.Fatalf("encode GB18030 sample: %v", err)
	}
	if got := decodeOracleText(raw); got != want {
		t.Fatalf("decodeOracleText(GB18030) = %q, want %q", got, want)
	}
	if got := decodeOracleText(want); got != want {
		t.Fatalf("decodeOracleText changed valid UTF-8: %q", got)
	}

	units := utf16.Encode([]rune(want))
	wide := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(wide[i*2:], u)
	}
	if got := readUTF16SQL(wide); got != want {
		t.Fatalf("readUTF16SQL = %q, want %q", got, want)
	}

	opiASCII := append([]byte{0x03, 0x66}, []byte("SELECT 42 FROM dual")...)
	if got := extractWithOpi(opiASCII); got != "SELECT 42 FROM dual" {
		t.Fatalf("extractWithOpi ASCII = %q", got)
	}
	opiUTF16 := append([]byte{0x03, 0x47}, wide...)
	if got := extractWithOpi(opiUTF16); got != want {
		t.Fatalf("extractWithOpi UTF16 = %q, want %q", got, want)
	}

	if got := decodeOracleText("SELECT \xffname FROM dual"); got != "SELECT name FROM dual" {
		t.Fatalf("decodeOracleText did not strip HIS 0xFF replacement: %q", got)
	}

	encrypted := 0
	var events []emittedSQL
	p := newParser(func(sql string, params []tracer.Param, ms float64, now time.Time) {
		events = append(events, emittedSQL{sql, params, ms})
	})
	p.onEncrypt = func() { encrypted++ }
	marker := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	payload := append(append([]byte{0, 0}, marker...), []byte("SELECT 1 FROM dual")...)
	p.feed(tnsDataBytes(payload))
	p.feed(tnsDataBytes(payload))
	p.response(time.Now())
	if encrypted != 1 {
		t.Fatalf("encrypted notice called %d times, want 1", encrypted)
	}
	if len(events) != 0 {
		t.Fatalf("encrypted stream emitted plaintext SQL: %#v", events)
	}

	redirect := []byte("(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=10.0.0.5)(PORT=1521)))")
	pkt := make([]byte, tnsHeaderLen+len(redirect))
	binary.BigEndian.PutUint16(pkt[0:2], uint16(len(pkt)))
	pkt[4] = tnsTypeRedirect
	copy(pkt[tnsHeaderLen:], redirect)
	if got := parseRedirect(pkt); got != "10.0.0.5:1521" {
		t.Fatalf("parseRedirect = %q", got)
	}
}

func TestParserFeedResyncAfterLargeGarbage(t *testing.T) {
	var col sqlCollector
	p := newParser(col.add)
	garbage := make([]byte, 12000) // invalid zero-length TNS headers force resync
	packet := tnsDataPacket("SELECT garbage_resync FROM dual")
	half := len(packet) / 2
	first := append(append([]byte(nil), garbage...), packet[:half]...)
	p.feed(first)
	if cap(p.buf) > 64*1024 {
		t.Fatalf("parser buffer capacity grew unexpectedly after garbage: cap=%d", cap(p.buf))
	}
	p.feed(packet[half:])
	p.response(time.Now())
	got := col.snapshot()
	if len(got) != 1 || !strings.Contains(got[0].sql, "garbage_resync") {
		t.Fatalf("parser did not resync and extract SQL after garbage: %#v", got)
	}
	if len(p.buf) != 0 || cap(p.buf) > 256*1024 {
		t.Fatalf("parser buffer not reset after drain: len=%d cap=%d", len(p.buf), cap(p.buf))
	}
}

func BenchmarkParserExtractSQL(b *testing.B) {
	payload := append([]byte{0x03, 0xFF, 0x00, 0x2A}, []byte("SELECT id, name FROM biz_visit_info WHERE id = 12345 AND name = 'alice'")...)
	packet := tnsDataBytes(payload)
	p := newParser(nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.feed(packet)
	}
}

func TestTTCBindDecoderStructuredParams(t *testing.T) {
	marker := []byte{0x54, 0x03, 0x01, 0x00, 0x00, 0x00, 0x00}
	build := func(sql string, records ...[]byte) []byte {
		payload := append([]byte("prefix "+sql), 0x00)
		for _, record := range records {
			payload = append(payload, marker...)
			payload = append(payload, record...)
		}
		return payload
	}
	sql1 := "select func_get_param(:p_param_id,:p_dept_id) from dual"
	payload := build(sql1, []byte{0x07, 0x02, 's', 'a'}, []byte{0x06, '7', '0', '0', '0', '0', '2'})
	got := extractTTCBindParameters(sql1, payload)
	if len(got) != 2 {
		t.Fatalf("params = %#v", got)
	}
	if got[0].Name != ":p_param_id" || got[0].Type != "STRING" || got[0].Value != "sa" {
		t.Fatalf("param[0] = %#v", got[0])
	}
	if got[1].Name != ":p_dept_id" || got[1].Type != "NUMBER" || got[1].Value != "700002" {
		t.Fatalf("param[1] = %#v", got[1])
	}

	sql2 := "select :p_id from t where created_at >= to_date('2026-08-27 15:00:40', 'yyyy-MM-dd HH24:mi:ss') and id=:p_id -- :COMMENTED\n"
	got = extractTTCBindParameters(sql2, nil)
	if len(got) != 1 || got[0].Name != ":p_id" || got[0].Type != "BIND" || got[0].Value != "<未解析>" {
		t.Fatalf("dedupe/comment/date scan = %#v", got)
	}
	occ := uniqueBindOccurrences(scanBindOccurrences(sql2))
	if len(occ) != 1 || occ[0].name != "p_id" {
		t.Fatalf("uniqueBindOccurrences = %#v", occ)
	}

	sql3 := "begin :Result := SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'); end;"
	got = extractTTCBindParameters(sql3, build(sql3, []byte{0x01, 0x00}))
	if len(got) != 1 || got[0].Name != ":Result" || got[0].Type != "OUT" || got[0].Value != "<OUT参数，服务端返回值未解析>" {
		t.Fatalf("OUT bind = %#v", got)
	}

	sql4 := "begin proc_get_file(:p_user_id, :p_dept_id, :p_out_cur); end;"
	got = extractTTCBindParameters(sql4, build(sql4,
		[]byte{0x07, 0x04, 'u', 's', 'e', 'r'},
		[]byte{0x07, 0x06, '7', '0', '0', '0', '0', '2'}))
	if len(got) != 3 || got[0].Value != "user" || got[1].Type != "NUMBER" || got[2].Type != "OUT" {
		t.Fatalf("procedure OUT cursor params = %#v", got)
	}

	sql5 := "begin select count(*) into :MaxCharLength, :MinCharLength from dual; end;"
	got = extractTTCBindParameters(sql5, nil)
	if len(got) != 2 || got[0].Type != "OUT" || got[1].Type != "OUT" {
		t.Fatalf("INTO binds = %#v", got)
	}
}
