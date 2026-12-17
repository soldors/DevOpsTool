package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zmodemTestRW is a byte reader with a disposable Write side, used for header
// parsing tests that need an io.ReadWriter.
type zmodemTestRW struct {
	buf []byte
	off int
}

func (r *zmodemTestRW) Read(p []byte) (int, error) {
	if r.off >= len(r.buf) {
		return 0, io.EOF
	}
	n := copy(p, r.buf[r.off:])
	r.off += n
	return n, nil
}

func (r *zmodemTestRW) Write(p []byte) (int, error) { return len(p), nil }

func zmodemTestConn(rw io.ReadWriter) *zmodemConn {
	return newZmodemConn(context.Background(), rw, 2*time.Second)
}

func zmodemTestPayload(n int) []byte {
	special := []byte{
		0x18, 0x10, 0x11, 0x13, 0x90, 0x91, 0x93,
		0x00, 0x0d, 0x0a, 0x80, 0x9f, 0xff, 0x7f, '@', '*',
	}
	out := make([]byte, 0, n)
	for _, b := range special {
		if len(out) < n {
			out = append(out, b)
		}
	}
	for i := 0; len(out) < n; i++ {
		out = append(out, byte(i*73+19))
	}
	return out[:n]
}

func zmodemTestNeedsEscape(b byte) bool {
	switch b {
	case 0x18, 0x10, 0x11, 0x13, 0x90, 0x91, 0x93:
		return true
	}
	return false
}

// zmodemTestDataSubpacket encodes one data subpacket using test-local quoting
// logic and the production CRC functions (whose results are pinned by known
// vectors below).
func zmodemTestDataSubpacket(data []byte, end byte, crc32Mode bool) []byte {
	out := make([]byte, 0, len(data)+16)
	appendByte := func(b byte) {
		if zmodemTestNeedsEscape(b) {
			out = append(out, 0x18, b^0x40)
		} else {
			out = append(out, b)
		}
	}
	for _, b := range data {
		appendByte(b)
	}
	out = append(out, 0x18, end)
	body := make([]byte, len(data)+1)
	copy(body, data)
	body[len(data)] = end
	if crc32Mode {
		crc := zmodemCRC32(body)
		appendByte(byte(crc))
		appendByte(byte(crc >> 8))
		appendByte(byte(crc >> 16))
		appendByte(byte(crc >> 24))
	} else {
		crc := zmodemCRC16(body)
		appendByte(byte(crc >> 8))
		appendByte(byte(crc))
	}
	return out
}

func TestZmodemCRC(t *testing.T) {
	if got := zmodemCRC16([]byte("123456789")); got != 0x31c3 {
		t.Fatalf("zmodemCRC16 check vector = 0x%04x, want 0x31c3", got)
	}
	// Header type ZRINIT plus the flags used by lrzsz rz (0x23), as seen on
	// the wire in "**\x18B0100000023be50".
	if got := zmodemCRC16([]byte{0x01, 0x00, 0x00, 0x00, 0x23}); got != 0xbe50 {
		t.Fatalf("zmodemCRC16 lrzsz ZRINIT header = 0x%04x, want 0xbe50", got)
	}
	if got := zmodemCRC32([]byte("123456789")); got != 0xcbf43926 {
		t.Fatalf("zmodemCRC32 check vector = 0x%08x, want 0xcbf43926", got)
	}
	if got := zmodemCRC32([]byte{0x01, 0x00, 0x00, 0x00, 0x23}); got != 0x5925afdf {
		t.Fatalf("zmodemCRC32 lrzsz ZRINIT header = 0x%08x, want 0x5925afdf", got)
	}
}

func TestZmodemEncodeKnownHeader(t *testing.T) {
	wire := zmodemEncodeHeader(zmodemFormatHex, zmodemRINIT, [4]byte{0, 0, 0, 0x23}, false, false)
	want := "**\x18B0100000023be50\r\n\x11"
	if string(wire) != want {
		t.Fatalf("hex ZRINIT = %q, want %q", wire, want)
	}
}

func TestZmodemDecodeKnownLRZszHeaders(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		typ  byte
	}{
		{"zrinit", "**\x18B0100000023be50\r\x8a\x11", zmodemRINIT},
		{"zrqinit", "rz\r**\x18B00000000000000\r\x8a\x11", zmodemRQINIT},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rw := &zmodemTestRW{buf: []byte(tc.raw)}
			c := zmodemTestConn(rw)
			defer c.close()
			h, err := c.readHeader()
			if err != nil {
				t.Fatalf("readHeader: %v", err)
			}
			if h.typ != tc.typ {
				t.Fatalf("type = %d, want %d", h.typ, tc.typ)
			}
			if h.format != zmodemFormatHex {
				t.Fatalf("format = %s, want hex", h.format)
			}
			if tc.typ == zmodemRINIT && h.data[3] != 0x23 {
				t.Fatalf("ZRINIT flags = 0x%02x, want 0x23", h.data[3])
			}
		})
	}
}

func TestZmodemHeaderRoundTrip(t *testing.T) {
	dataCases := [][4]byte{
		{0, 0, 0, 0},
		{0x18, 0x11, 0x13, 0x90},
		{0x40, 0x0a, 0xff, 0x2a},
		{0x02, 0x42, 0x0d, 0x01},
	}
	formats := []zmodemHeaderFormat{zmodemFormatHex, zmodemFormatBin16, zmodemFormatBin32}
	for _, format := range formats {
		for _, data := range dataCases {
			for _, escCtrl := range []bool{false, true} {
				for _, esc8 := range []bool{false, true} {
					if format == zmodemFormatHex && (escCtrl || esc8) {
						continue
					}
					name := fmt.Sprintf("%s/%x/ctrl=%v/esc8=%v", format, data, escCtrl, esc8)
					t.Run(name, func(t *testing.T) {
						wire := zmodemEncodeHeader(format, zmodemACK, data, escCtrl, esc8)
						rw := &zmodemTestRW{buf: wire}
						c := zmodemTestConn(rw)
						defer c.close()
						h, err := c.readHeader()
						if err != nil {
							t.Fatalf("readHeader(%q): %v", wire, err)
						}
						if h.format != format || h.typ != zmodemACK || h.data != data {
							t.Fatalf("decoded %+v, want format=%s type=%d data=%x", h, format, zmodemACK, data)
						}
					})
				}
			}
		}
	}
}

func TestZmodemDecodeRejectsBadCRC(t *testing.T) {
	if _, err := zmodemDecodeHeader(zmodemFormatHex, zmodemRINIT, [4]byte{0, 0, 0, 0x23}, []byte{0x00, 0x00}); err == nil {
		t.Fatal("zmodemDecodeHeader accepted a bad CRC-16")
	}
	if _, err := zmodemDecodeHeader(zmodemFormatBin32, zmodemRINIT, [4]byte{0, 0, 0, 0x23}, []byte{0, 0, 0, 0}); err == nil {
		t.Fatal("zmodemDecodeHeader accepted a bad CRC-32")
	}
}

func TestZmodemDetectStart(t *testing.T) {
	cases := []struct {
		in   string
		want ZmodemDirection
		ok   bool
	}{
		{"**\x18B00", ZmodemDownload, true},
		{"**\x18B01", ZmodemUpload, true},
		{"*\x18B00", ZmodemDownload, true},
		{"\x18B00", ZmodemDownload, true},
		{"\x18B01", ZmodemUpload, true},
		{"junk**\x18B00more", ZmodemDownload, true},
		{"**\x18A\x00", ZmodemDownload, true},
		{"**\x18A\x01", ZmodemUpload, true},
		{"**\x18C\x00", ZmodemDownload, true},
		{"**\x18C\x01", ZmodemUpload, true},
		{"**\x18B02", ZmodemDirectionNone, false},
		{"**\x18B0", ZmodemDirectionNone, false},
		{"hello world", ZmodemDirectionNone, false},
		{"", ZmodemDirectionNone, false},
	}
	for _, tc := range cases {
		got, ok := DetectZmodemStart([]byte(tc.in))
		if got != tc.want || ok != tc.ok {
			t.Errorf("DetectZmodemStart(%q) = (%s, %v), want (%s, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestZmodemSnifferChunkBoundaries(t *testing.T) {
	payload := []byte("banner line\r\n**\x18B00rest-of-protocol")
	const wantTerminal = "banner line\r\n"
	const wantProtocol = "**\x18B00rest-of-protocol"

	for _, size := range []int{1, 2, 3, 5, 7} {
		t.Run(fmt.Sprintf("chunk-%d", size), func(t *testing.T) {
			s := NewZmodemSniffer()
			var terminal []byte
			started := false
			var dir ZmodemDirection
			for off := 0; off < len(payload); off += size {
				end := off + size
				if end > len(payload) {
					end = len(payload)
				}
				term, d, st := s.Feed(payload[off:end])
				terminal = append(terminal, term...)
				if st {
					started = true
					dir = d
				}
			}
			if !started || dir != ZmodemDownload {
				t.Fatalf("started=%v dir=%s, want download", started, dir)
			}
			if string(terminal) != wantTerminal {
				t.Fatalf("terminal = %q, want %q", terminal, wantTerminal)
			}
			if got := string(s.TakeProtocol()); got != wantProtocol {
				t.Fatalf("protocol = %q, want %q", got, wantProtocol)
			}
		})
	}
}

func TestZmodemSnifferWriteConsumed(t *testing.T) {
	payload := []byte("hello **\x18B01tail")
	const wantTerminal = "hello "
	const wantProtocol = "**\x18B01tail"
	for _, size := range []int{1, 2, 4} {
		s := &ZmodemSniffer{}
		var terminal []byte
		started := false
		for off := 0; off < len(payload); off += size {
			end := off + size
			if end > len(payload) {
				end = len(payload)
			}
			chunk := payload[off:end]
			n, ok := s.Write(chunk)
			terminal = append(terminal, s.TakeTerminal()...)
			if n > 0 {
				terminal = append(terminal, chunk[:n]...)
			}
			started = started || ok
		}
		if !started {
			t.Fatalf("size %d: start not detected", size)
		}
		if string(terminal) != wantTerminal {
			t.Fatalf("size %d: terminal = %q, want %q", size, terminal, wantTerminal)
		}
		if s.Direction() != ZmodemUpload {
			t.Fatalf("size %d: direction = %s, want upload", size, s.Direction())
		}
		if got := string(s.TakeProtocol()); got != wantProtocol {
			t.Fatalf("size %d: protocol = %q, want %q", size, got, wantProtocol)
		}
	}
}

func TestZmodemSnifferPassesOrdinaryOutput(t *testing.T) {
	input := []byte("normal terminal output * without a signature \x1b[31mred\x1b[0m\r\n")
	s := NewZmodemSniffer()
	term, dir, started := s.Feed(input)
	if started || dir != ZmodemDirectionNone {
		t.Fatalf("started=%v dir=%s, want no detection", started, dir)
	}
	if !bytes.Equal(term, input) {
		t.Fatalf("terminal = %q, want %q", term, input)
	}
	if s.Detected() {
		t.Fatal("sniffer reports detected")
	}
}

func TestZmodemSanitizeFileName(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"report.txt", "report.txt", false},
		{"../evil.txt", "", true},
		{"..\\evil.txt", "", true},
		{"a/../b.txt", "", true},
		{"..", "", true},
		{".", "", true},
		{"", "", true},
		{"a/b/c.txt", "c.txt", false},
		{"a\\b\\c.txt", "c.txt", false},
		{"bad:name<>?.txt", "bad_name___.txt", false},
		{"nul.txt", "_nul.txt", false},
		{"CON", "_CON", false},
		{"aux.tar.gz", "_aux.tar.gz", false},
		{"trailing. ", "trailing", false},
		{"a\x01b.txt", "a_b.txt", false},
	}
	for _, tc := range cases {
		got, err := zmodemSanitizeFileName(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("sanitize(%q) error = %v, wantErr=%v", tc.in, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// zmodemTestDownloadPeer is a tiny remote sz. It exercises ZRQINIT/ZRINIT
// exchange, ZFILE metadata, ZDATA subpackets with ZCRCW/ZCRCQ/ZCRCE, ZDLE
// escaping, ZEOF and the final ZFIN/"OO" handshake.
func zmodemTestDownloadPeer(conn net.Conn, crc32Mode bool, name string, content []byte, wantAdvertisedCRC32 bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pc := newZmodemConn(ctx, conn, 2*time.Second)
	defer pc.close()

	// The receiver starts by sending ZRINIT.
	h, err := pc.readHeader()
	if err != nil {
		return fmt.Errorf("read initial ZRINIT: %w", err)
	}
	if h.typ != zmodemRINIT {
		return fmt.Errorf("initial frame is %d, want ZRINIT", h.typ)
	}
	if h.format != zmodemFormatHex {
		return fmt.Errorf("initial ZRINIT format is %s, want hex", h.format)
	}
	if got := h.data[3]&zmodemCanFC32 != 0; got != wantAdvertisedCRC32 {
		return fmt.Errorf("ZRINIT CANFC32 = %v, want %v", got, wantAdvertisedCRC32)
	}

	// Exercise ZRQINIT -> another ZRINIT.
	if err := pc.writeHeader(zmodemFormatHex, zmodemRQINIT, [4]byte{}); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZRINIT after ZRQINIT: %w", err)
	}
	if h.typ != zmodemRINIT {
		return fmt.Errorf("after ZRQINIT got frame %d, want ZRINIT", h.typ)
	}

	format := zmodemFormatBin16
	if crc32Mode {
		format = zmodemFormatBin32
	}
	if err := pc.writeRaw(zmodemEncodeHeader(format, zmodemFILE, [4]byte{0, 0, 0, zmodemZCBin}, false, false)); err != nil {
		return err
	}
	info := append([]byte(name), 0)
	info = append(info, []byte(fmt.Sprintf("%d 0 100644 0 1 %d", len(content), len(content)))...)
	if err := pc.writeRaw(zmodemTestDataSubpacket(info, zmodemZCRCW, crc32Mode)); err != nil {
		return err
	}

	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZRPOS: %w", err)
	}
	if h.typ != zmodemRPOS || h.position() != 0 {
		return fmt.Errorf("got frame %d position %d, want ZRPOS 0", h.typ, h.position())
	}

	first := len(content) / 3
	second := 2 * len(content) / 3
	chunk1, chunk2, chunk3 := content[:first], content[first:second], content[second:]

	// Frame 1: one ZCRCW subpacket, which requires a ZACK.
	if err := pc.writeRaw(zmodemEncodeHeader(format, zmodemDATA, zmodemPositionData(0), false, false)); err != nil {
		return err
	}
	if err := pc.writeRaw(zmodemTestDataSubpacket(chunk1, zmodemZCRCW, crc32Mode)); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZACK: %w", err)
	}
	if h.typ != zmodemACK || h.position() != uint32(len(chunk1)) {
		return fmt.Errorf("got frame %d position %d, want ZACK %d", h.typ, h.position(), len(chunk1))
	}

	// Frame 2: a ZCRCQ subpacket (ZACK expected), then a final ZCRCE subpacket
	// in the same frame, followed by ZEOF.
	if err := pc.writeRaw(zmodemEncodeHeader(format, zmodemDATA, zmodemPositionData(uint32(len(chunk1))), false, false)); err != nil {
		return err
	}
	if err := pc.writeRaw(zmodemTestDataSubpacket(chunk2, zmodemZCRCQ, crc32Mode)); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZACK after ZCRCQ: %w", err)
	}
	if h.typ != zmodemACK || h.position() != uint32(len(chunk1)+len(chunk2)) {
		return fmt.Errorf("got frame %d position %d, want ZACK %d", h.typ, h.position(), len(chunk1)+len(chunk2))
	}
	if err := pc.writeRaw(zmodemTestDataSubpacket(chunk3, zmodemZCRCE, crc32Mode)); err != nil {
		return err
	}
	if err := pc.writeRaw(zmodemEncodeHeader(format, zmodemEOF, zmodemPositionData(uint32(len(content))), false, false)); err != nil {
		return err
	}

	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read post-ZEOF ZRINIT: %w", err)
	}
	if h.typ != zmodemRINIT {
		return fmt.Errorf("post-ZEOF frame is %d, want ZRINIT", h.typ)
	}
	if err := pc.writeHeader(zmodemFormatHex, zmodemFIN, [4]byte{}); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZFIN: %w", err)
	}
	if h.typ != zmodemFIN {
		return fmt.Errorf("got frame %d, want ZFIN", h.typ)
	}
	if _, err := conn.Write([]byte("OO")); err != nil {
		return err
	}
	return nil
}

func TestZmodemReceiveDownload(t *testing.T) {
	content := zmodemTestPayload(2500)
	for _, tc := range []struct {
		name  string
		crc32 bool
	}{
		{"crc16", false},
		{"crc32", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			peerErr := make(chan error, 1)
			go func() {
				peerErr <- zmodemTestDownloadPeer(server, tc.crc32, "download.bin", content, tc.crc32)
			}()

			dir := t.TempDir()
			var audits []ZmodemAuditRecord
			files, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
				Dir:          dir,
				Timeout:      2 * time.Second,
				DisableCRC32: !tc.crc32,
				Audit: func(record ZmodemAuditRecord) {
					audits = append(audits, record)
				},
			})
			if err != nil {
				t.Fatalf("ReceiveZmodem: %v", err)
			}
			if perr := <-peerErr; perr != nil {
				t.Fatalf("peer: %v", perr)
			}
			if len(files) != 1 {
				t.Fatalf("received %d files, want 1", len(files))
			}
			got, readErr := os.ReadFile(filepath.Join(dir, "download.bin"))
			if readErr != nil {
				t.Fatalf("read received file: %v", readErr)
			}
			if !bytes.Equal(got, content) {
				t.Fatalf("received content differs: got %d bytes, want %d", len(got), len(content))
			}
			if files[0].Name != "download.bin" || files[0].Size != int64(len(content)) {
				t.Fatalf("received metadata = %+v", files[0])
			}
			if len(audits) != 1 {
				t.Fatalf("audit records = %d, want 1", len(audits))
			}
			if audits[0].Direction != ZmodemDownload || audits[0].State != ZmodemStateCompleted ||
				audits[0].FileName != "download.bin" || audits[0].Bytes != int64(len(content)) || audits[0].Err != nil {
				t.Fatalf("audit = %+v", audits[0])
			}
		})
	}
}

func zmodemTestRejectPeer(conn net.Conn, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pc := newZmodemConn(ctx, conn, 2*time.Second)
	defer pc.close()

	h, err := pc.readHeader()
	if err != nil {
		return err
	}
	if h.typ != zmodemRINIT {
		return fmt.Errorf("initial frame is %d, want ZRINIT", h.typ)
	}
	if err := pc.writeRaw(zmodemEncodeHeader(zmodemFormatBin16, zmodemFILE, [4]byte{0, 0, 0, zmodemZCBin}, false, false)); err != nil {
		return err
	}
	info := append([]byte(name), 0)
	info = append(info, []byte("4 0 100644 0 1 4")...)
	if err := pc.writeRaw(zmodemTestDataSubpacket(info, zmodemZCRCW, false)); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return err
	}
	if h.typ != zmodemSKIP {
		return fmt.Errorf("rejected name got frame %d, want ZSKIP", h.typ)
	}
	if err := pc.writeHeader(zmodemFormatHex, zmodemFIN, [4]byte{}); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return err
	}
	if h.typ != zmodemFIN {
		return fmt.Errorf("got frame %d, want ZFIN", h.typ)
	}
	if _, err := conn.Write([]byte("OO")); err != nil {
		return err
	}
	return nil
}

func TestZmodemReceiveRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Dir(dir)

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peerErr := make(chan error, 1)
	go func() { peerErr <- zmodemTestRejectPeer(server, "../escape.txt") }()

	var audits []ZmodemAuditRecord
	files, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
		Dir:     dir,
		Timeout: 2 * time.Second,
		Audit: func(record ZmodemAuditRecord) {
			audits = append(audits, record)
		},
	})
	if err != nil {
		t.Fatalf("ReceiveZmodem: %v", err)
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	if len(files) != 0 {
		t.Fatalf("received %d files, want 0", len(files))
	}
	if _, statErr := os.Stat(filepath.Join(parent, "escape.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("path traversal target exists or stat failed: %v", statErr)
	}
	entries, readDirErr := os.ReadDir(dir)
	if readDirErr != nil {
		t.Fatalf("read dir: %v", readDirErr)
	}
	if len(entries) != 0 {
		t.Fatalf("destination directory is not empty: %v", entries)
	}
	if len(audits) != 1 || audits[0].State != ZmodemStateRejected || audits[0].Direction != ZmodemDownload {
		t.Fatalf("audit = %+v", audits)
	}
}

func TestZmodemReceiveSanitizesWindowsName(t *testing.T) {
	dir := t.TempDir()
	content := []byte("sanitized payload")
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peerErr := make(chan error, 1)
	go func() {
		peerErr <- zmodemTestDownloadPeer(server, false, "bad:name<>.txt", content, false)
	}()

	files, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
		Dir:          dir,
		Timeout:      2 * time.Second,
		DisableCRC32: true,
	})
	if err != nil {
		t.Fatalf("ReceiveZmodem: %v", err)
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	const wantName = "bad_name__.txt"
	if len(files) != 1 || files[0].Name != wantName {
		t.Fatalf("files = %+v, want name %q", files, wantName)
	}
	got, err := os.ReadFile(filepath.Join(dir, wantName))
	if err != nil {
		t.Fatalf("read sanitized destination: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("sanitized destination content = %q, want %q", got, content)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != wantName {
		t.Fatalf("destination directory = %v, want only %q", entries, wantName)
	}
}

func TestZmodemReceiveOverwritesWhenAllowed(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "existing.bin")
	if err := os.WriteFile(target, []byte("old contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	content := zmodemTestPayload(1200)
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peerErr := make(chan error, 1)
	go func() {
		peerErr <- zmodemTestDownloadPeer(server, false, "existing.bin", content, false)
	}()

	files, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
		Dir:          dir,
		Overwrite:    true,
		Timeout:      2 * time.Second,
		DisableCRC32: true,
	})
	if err != nil {
		t.Fatalf("ReceiveZmodem: %v", err)
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	if len(files) != 1 {
		t.Fatalf("received %d files, want 1", len(files))
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read overwritten file: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("overwritten content differs: got %d bytes, want %d", len(got), len(content))
	}
}

func TestZmodemCancelSendsSequence(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	found := make(chan []byte, 1)
	firstRead := make(chan struct{}, 1)
	go func() {
		buf := make([]byte, 0, 128)
		tmp := make([]byte, 32)
		for {
			n, err := server.Read(tmp)
			if n > 0 {
				select {
				case firstRead <- struct{}{}:
				default:
				}
				buf = append(buf, tmp[:n]...)
				if bytes.Contains(buf, []byte(zmodemCancelSequence)) {
					found <- []byte(zmodemCancelSequence)
					return
				}
			}
			if err != nil {
				found <- nil
				return
			}
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{Timeout: 2 * time.Second})
		result <- err
	}()

	select {
	case <-firstRead:
	case <-time.After(2 * time.Second):
		t.Fatal("receiver never wrote an initial frame")
	}
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReceiveZmodem error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReceiveZmodem did not return after cancellation")
	}

	select {
	case seq := <-found:
		if !bytes.Equal(seq, []byte(zmodemCancelSequence)) {
			t.Fatalf("peer did not observe the CAN*5/BS*5/NUL sequence")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("peer did not observe the cancel sequence")
	}
}

// zmodemTestPartialPeer sends one ZFILE and enough data to force a temporary
// file to exist, then waits for the receiver's cancellation sequence.
func zmodemTestPartialPeer(conn net.Conn, name string, first []byte, midfile chan<- struct{}, cancelSeen chan<- []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pc := newZmodemConn(ctx, conn, 2*time.Second)
	defer pc.close()

	h, err := pc.readHeader()
	if err != nil {
		return fmt.Errorf("read initial ZRINIT: %w", err)
	}
	if h.typ != zmodemRINIT {
		return fmt.Errorf("initial frame %d, want ZRINIT", h.typ)
	}
	if err := pc.writeRaw(zmodemEncodeHeader(zmodemFormatBin16, zmodemFILE, [4]byte{0, 0, 0, zmodemZCBin}, false, false)); err != nil {
		return err
	}
	info := append([]byte(name), 0)
	info = append(info, []byte(fmt.Sprintf("%d 0 100644 0 1 %d", len(first), len(first)))...)
	if err := pc.writeRaw(zmodemTestDataSubpacket(info, zmodemZCRCW, false)); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZRPOS: %w", err)
	}
	if h.typ != zmodemRPOS {
		return fmt.Errorf("got frame %d, want ZRPOS", h.typ)
	}
	if err := pc.writeRaw(zmodemEncodeHeader(zmodemFormatBin16, zmodemDATA, zmodemPositionData(0), false, false)); err != nil {
		return err
	}
	if err := pc.writeRaw(zmodemTestDataSubpacket(first, zmodemZCRCW, false)); err != nil {
		return err
	}
	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZACK: %w", err)
	}
	if h.typ != zmodemACK || h.position() != uint32(len(first)) {
		return fmt.Errorf("got frame %d position %d, want ZACK %d", h.typ, h.position(), len(first))
	}
	select {
	case midfile <- struct{}{}:
	default:
	}
	buf := make([]byte, 0, 32)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		b, rerr := pc.readRawByteWithTimeout(200 * time.Millisecond)
		if rerr != nil {
			if errors.Is(rerr, ErrZmodemTimeout) {
				continue
			}
			return rerr
		}
		buf = append(buf, b)
		if bytes.Contains(buf, []byte(zmodemCancelSequence)) {
			cancelSeen <- []byte(zmodemCancelSequence)
			return nil
		}
	}
	return errors.New("receiver did not send the cancel sequence")
}

func TestZmodemCancelCleansTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	first := zmodemTestPayload(700)
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	midfile := make(chan struct{}, 1)
	cancelSeen := make(chan []byte, 1)
	peerErr := make(chan error, 1)
	go func() {
		peerErr <- zmodemTestPartialPeer(server, "partial.bin", first, midfile, cancelSeen)
	}()

	var audits []ZmodemAuditRecord
	result := make(chan error, 1)
	go func() {
		_, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
			Dir:     dir,
			Timeout: 2 * time.Second,
			Audit:   func(record ZmodemAuditRecord) { audits = append(audits, record) },
		})
		result <- err
	}()

	select {
	case <-midfile:
	case <-time.After(3 * time.Second):
		t.Fatal("peer never reached the middle of the file transfer")
	}
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReceiveZmodem error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReceiveZmodem did not return after cancellation")
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	select {
	case seq := <-cancelSeen:
		if !bytes.Equal(seq, []byte(zmodemCancelSequence)) {
			t.Fatal("wrong cancel sequence observed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("peer did not observe the cancel sequence")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary file was not cleaned up: %v", entries)
	}
	if len(audits) != 1 {
		t.Fatalf("audit records = %d, want 1", len(audits))
	}
	if audits[0].State != ZmodemStateCanceled || audits[0].Direction != ZmodemDownload ||
		audits[0].FileName != "partial.bin" || audits[0].Bytes != int64(len(first)) {
		t.Fatalf("audit = %+v", audits[0])
	}
}

type zmodemTestPeerFile struct {
	name string
	data []byte
}

// zmodemTestUploadPeer is a tiny remote rz: it sends ZRINIT, reads ZFILE and
// its metadata, sends ZRPOS, acknowledges data frames, and closes with ZFIN/OO.
func zmodemTestUploadPeer(conn net.Conn, crc32Mode bool, wantFiles []zmodemTestPeerFile) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pc := newZmodemConn(ctx, conn, 2*time.Second)
	defer pc.close()

	h, err := pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZRQINIT: %w", err)
	}
	if h.typ != zmodemRQINIT {
		return fmt.Errorf("first frame is %d, want ZRQINIT", h.typ)
	}
	flags := byte(zmodemCanFdx | zmodemCanOvIo)
	if crc32Mode {
		flags |= zmodemCanFC32
	}
	rinit := [4]byte{0, 0, 0, flags}
	if err := pc.writeHeader(zmodemFormatHex, zmodemRINIT, rinit); err != nil {
		return err
	}

	wantFormat := zmodemFormatBin16
	if crc32Mode {
		wantFormat = zmodemFormatBin32
	}
	for _, want := range wantFiles {
		h, err := pc.readHeader()
		if err != nil {
			return fmt.Errorf("read ZFILE: %w", err)
		}
		if h.typ != zmodemFILE {
			return fmt.Errorf("got frame %d, want ZFILE", h.typ)
		}
		if h.format != wantFormat {
			return fmt.Errorf("ZFILE format is %s, want %s", h.format, wantFormat)
		}
		if h.data[3] != zmodemZCBin {
			return fmt.Errorf("ZFILE conversion byte = %d, want ZCBin", h.data[3])
		}
		infoData, err := pc.readDataFrame(h.format, zmodemMaxControlData)
		if err != nil {
			return fmt.Errorf("read ZFILE metadata: %w", err)
		}
		info := zmodemParseFileInfo(infoData)
		if info.name != want.name {
			return fmt.Errorf("ZFILE metadata name = %q, want %q", info.name, want.name)
		}
		if info.size != int64(len(want.data)) {
			return fmt.Errorf("ZFILE metadata size = %d, want %d", info.size, len(want.data))
		}
		if err := pc.writeHeader(zmodemFormatHex, zmodemRPOS, zmodemPositionData(0)); err != nil {
			return err
		}

		var received []byte
		fileDone := false
		for !fileDone {
			dh, derr := pc.readHeader()
			if derr != nil {
				return fmt.Errorf("read data header: %w", derr)
			}
			switch dh.typ {
			case zmodemDATA:
				frameDone := false
				for !frameDone {
					chunk, end, rerr := pc.readSubpacket(dh.format, zmodemMaxSubpacketSize)
					if rerr != nil {
						return fmt.Errorf("read data subpacket: %w", rerr)
					}
					received = append(received, chunk...)
					switch end {
					case zmodemZCRCG:
						// More data in the same frame.
					case zmodemZCRCQ:
						if err := pc.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(uint32(len(received)))); err != nil {
							return err
						}
					case zmodemZCRCW:
						if err := pc.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(uint32(len(received)))); err != nil {
							return err
						}
						frameDone = true
					case zmodemZCRCE:
						frameDone = true
					default:
						return fmt.Errorf("unexpected frame end %q", end)
					}
				}
			case zmodemEOF:
				if dh.position() != uint32(len(received)) {
					return fmt.Errorf("ZEOF position = %d, received %d", dh.position(), len(received))
				}
				if !bytes.Equal(received, want.data) {
					return fmt.Errorf("file %q content differs: got %d bytes, want %d", want.name, len(received), len(want.data))
				}
				if err := pc.writeHeader(zmodemFormatHex, zmodemRINIT, rinit); err != nil {
					return err
				}
				fileDone = true
			default:
				return fmt.Errorf("unexpected frame %d while receiving file %q", dh.typ, want.name)
			}
		}
	}

	// The engine sends ZFIN after the final ZRINIT. Answer and expect "OO".
	h, err = pc.readHeader()
	if err != nil {
		return fmt.Errorf("read ZFIN: %w", err)
	}
	if h.typ != zmodemFIN {
		return fmt.Errorf("got frame %d, want ZFIN", h.typ)
	}
	if err := pc.writeHeader(zmodemFormatHex, zmodemFIN, [4]byte{}); err != nil {
		return err
	}
	b1, err := pc.readRawByteWithTimeout(2 * time.Second)
	if err != nil {
		return fmt.Errorf("read OO: %w", err)
	}
	b2, err := pc.readRawByteWithTimeout(2 * time.Second)
	if err != nil {
		return fmt.Errorf("read OO: %w", err)
	}
	if b1 != 'O' || b2 != 'O' {
		return fmt.Errorf("final bytes = %q, want OO", []byte{b1, b2})
	}
	return nil
}

func TestZmodemSendUpload(t *testing.T) {
	content := zmodemTestPayload(2500)
	content2 := zmodemTestPayload(1300)
	wantFiles := []zmodemTestPeerFile{
		{name: "up.bin", data: content},
		{name: "second.bin", data: content2},
	}
	for _, tc := range []struct {
		name  string
		crc32 bool
	}{
		{"crc16", false},
		{"crc32", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			peerErr := make(chan error, 1)
			go func() {
				peerErr <- zmodemTestUploadPeer(server, tc.crc32, wantFiles)
			}()

			var audits []ZmodemAuditRecord
			err := SendZmodem(ctx, client, []ZmodemFile{
				{Name: "up.bin", Data: content},
				{Name: "second.bin", Data: content2},
			}, ZmodemSendOptions{
				Timeout: 2 * time.Second,
				Audit: func(record ZmodemAuditRecord) {
					audits = append(audits, record)
				},
			})
			if err != nil {
				t.Fatalf("SendZmodem: %v", err)
			}
			if perr := <-peerErr; perr != nil {
				t.Fatalf("peer: %v", perr)
			}
			if len(audits) != 2 {
				t.Fatalf("audit records = %d, want 2", len(audits))
			}
			for i, record := range audits {
				if record.Direction != ZmodemUpload || record.State != ZmodemStateCompleted || record.Err != nil {
					t.Fatalf("audit[%d] = %+v", i, record)
				}
				if record.FileName != wantFiles[i].name || record.Bytes != int64(len(wantFiles[i].data)) {
					t.Fatalf("audit[%d] = %+v, want name %q bytes %d", i, record, wantFiles[i].name, len(wantFiles[i].data))
				}
			}
		})
	}
}

func TestZmodemSendCancel(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	found := make(chan []byte, 1)
	firstRead := make(chan struct{}, 1)
	go func() {
		buf := make([]byte, 0, 128)
		tmp := make([]byte, 32)
		for {
			n, err := server.Read(tmp)
			if n > 0 {
				select {
				case firstRead <- struct{}{}:
				default:
				}
				buf = append(buf, tmp[:n]...)
				if bytes.Contains(buf, []byte(zmodemCancelSequence)) {
					found <- []byte(zmodemCancelSequence)
					return
				}
			}
			if err != nil {
				found <- nil
				return
			}
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	var audits []ZmodemAuditRecord
	result := make(chan error, 1)
	go func() {
		result <- SendZmodem(ctx, client, []ZmodemFile{{Name: "never.bin", Data: []byte("x")}},
			ZmodemSendOptions{
				Timeout: 2 * time.Second,
				Audit:   func(record ZmodemAuditRecord) { audits = append(audits, record) },
			})
	}()

	select {
	case <-firstRead:
	case <-time.After(2 * time.Second):
		t.Fatal("sender never wrote its first frame")
	}
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("SendZmodem error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SendZmodem did not return after cancellation")
	}

	select {
	case seq := <-found:
		if !bytes.Equal(seq, []byte(zmodemCancelSequence)) {
			t.Fatal("peer did not observe the cancel sequence")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("peer did not observe the cancel sequence")
	}

	if len(audits) != 1 || audits[0].State != ZmodemStateCanceled || audits[0].Direction != ZmodemUpload {
		t.Fatalf("audit = %+v, want one canceled upload record", audits)
	}
}

func TestZmodemReceiveSkipsExistingWithoutOverwrite(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.bin")
	if err := os.WriteFile(existing, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A minimal sender that offers the existing name, expects ZSKIP, then
	// finishes the session.
	peer := func(conn net.Conn) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		pc := newZmodemConn(ctx, conn, 2*time.Second)
		defer pc.close()
		h, err := pc.readHeader()
		if err != nil {
			return err
		}
		if h.typ != zmodemRINIT {
			return fmt.Errorf("initial frame %d, want ZRINIT", h.typ)
		}
		if err := pc.writeRaw(zmodemEncodeHeader(zmodemFormatBin16, zmodemFILE, [4]byte{0, 0, 0, zmodemZCBin}, false, false)); err != nil {
			return err
		}
		info := append([]byte("existing.bin"), 0)
		info = append(info, []byte("4 0 100644 0 1 4")...)
		if err := pc.writeRaw(zmodemTestDataSubpacket(info, zmodemZCRCW, false)); err != nil {
			return err
		}
		h, err = pc.readHeader()
		if err != nil {
			return err
		}
		if h.typ != zmodemSKIP {
			return fmt.Errorf("got frame %d, want ZSKIP", h.typ)
		}
		if err := pc.writeHeader(zmodemFormatHex, zmodemFIN, [4]byte{}); err != nil {
			return err
		}
		h, err = pc.readHeader()
		if err != nil {
			return err
		}
		if h.typ != zmodemFIN {
			return fmt.Errorf("got frame %d, want ZFIN", h.typ)
		}
		if _, err := conn.Write([]byte("OO")); err != nil {
			return err
		}
		return nil
	}

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peerErr := make(chan error, 1)
	go func() { peerErr <- peer(server) }()

	var audits []ZmodemAuditRecord
	files, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
		Dir:     dir,
		Timeout: 2 * time.Second,
		Audit:   func(record ZmodemAuditRecord) { audits = append(audits, record) },
	})
	if err != nil {
		t.Fatalf("ReceiveZmodem: %v", err)
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	if len(files) != 0 {
		t.Fatalf("received %d files, want 0", len(files))
	}
	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep me" {
		t.Fatalf("existing file changed to %q", got)
	}
	if len(audits) != 1 || audits[0].State != ZmodemStateSkipped {
		t.Fatalf("audit = %+v, want one skipped record", audits)
	}
}

func TestZmodemSnifferDetectsUploadDirection(t *testing.T) {
	s := &ZmodemSniffer{}
	term, dir, started := s.Feed([]byte("rz waiting.**\x18B01"))
	if !started || dir != ZmodemUpload {
		t.Fatalf("started=%v dir=%s, want upload", started, dir)
	}
	if string(term) != "rz waiting." {
		t.Fatalf("terminal = %q", term)
	}
	if got := string(s.TakeProtocol()); got != "**\x18B01" {
		t.Fatalf("protocol = %q", got)
	}
}

func TestZmodemReceiveConfirmOverwrite(t *testing.T) {
	// ConfirmOverwrite returning false must skip even when Overwrite is true.
	dir := t.TempDir()
	existing := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(existing, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peerErr := make(chan error, 1)
	go func() { peerErr <- zmodemTestRejectPeer(server, "keep.txt") }()
	called := false
	files, err := ReceiveZmodem(ctx, client, ZmodemReceiveOptions{
		Dir:       dir,
		Overwrite: true,
		Timeout:   2 * time.Second,
		ConfirmOverwrite: func(name string, existing os.FileInfo) (bool, error) {
			called = true
			if name != "keep.txt" {
				return false, fmt.Errorf("unexpected name %q", name)
			}
			return false, nil
		},
	})
	if err != nil {
		t.Fatalf("ReceiveZmodem: %v", err)
	}
	if perr := <-peerErr; perr != nil {
		t.Fatalf("peer: %v", perr)
	}
	if !called {
		t.Fatal("ConfirmOverwrite was not called")
	}
	if len(files) != 0 {
		t.Fatalf("received %d files, want 0", len(files))
	}
	got, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old" {
		t.Fatalf("existing file changed to %q", got)
	}
}

func TestZmodemAuditRecordString(t *testing.T) {
	if !strings.Contains(ZmodemDownload.String(), "download") || !strings.Contains(ZmodemUpload.String(), "upload") {
		t.Fatal("direction strings are not descriptive")
	}
}
