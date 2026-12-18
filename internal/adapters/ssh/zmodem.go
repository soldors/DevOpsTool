package ssh

// ZMODEM protocol core.
//
// This file implements the subset of ZMODEM needed to move files through a
// serial/PTY-like io.ReadWriter without depending on a real terminal:
//
//   - HEX, ZBIN (CRC-16) and ZBIN32 (CRC-32) headers.
//   - ZDLE quoting of binary headers and data subpackets.
//   - The request/offer/data/end-of-file/finish handshake used by lrzsz rz/sz.
//   - A streaming detector and sniffer for terminal output.
//   - Receive (remote sz, local download) and Send (remote rz, local upload)
//     helpers with safe names, temporary files and an audit callback.
//
// Wire details were checked against GNU lrzsz 0.12.21 (zm.c, lsZ.c, lrz.c):
// header flags live in the most significant byte of the four-byte header data
// field for ZRINIT/ZFILE, positions are little endian, CRC-16 is CRC-16/XMODEM
// over type+data (or data+frame-end), and CRC-32 is the usual reflected
// polynomial sent least-significant byte first.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ZMODEM protocol characters.
const (
	zmodemZPAD   = '*'
	zmodemZDLE   = 0x18
	zmodemZBIN   = 'A'
	zmodemZHEX   = 'B'
	zmodemZBIN32 = 'C'

	zmodemZCRCE = 'h' // CRC follows, frame ends
	zmodemZCRCG = 'i' // CRC follows, frame continues
	zmodemZCRCQ = 'j' // CRC follows, frame continues and ZACK is expected
	zmodemZCRCW = 'k' // CRC follows and ZACK is expected
	zmodemZRUB0 = 'l' // literal 0x7f
	zmodemZRUB1 = 'm' // literal 0xff
)

// Frame types (the values are part of the protocol).
const (
	zmodemRQINIT byte = iota
	zmodemRINIT
	zmodemSINIT
	zmodemACK
	zmodemFILE
	zmodemSKIP
	zmodemNAK
	zmodemABORT
	zmodemFIN
	zmodemRPOS
	zmodemDATA
	zmodemEOF
	zmodemFERR
	zmodemCRC
	zmodemCHALLENGE
	zmodemCOMPL
	zmodemCAN
	zmodemFREECNT
	zmodemCOMMAND
	zmodemSTDERR
)

// ZRINIT capability flags (ZF0).
const (
	zmodemCanFdx  = 0x01
	zmodemCanOvIo = 0x02
	zmodemCanFC32 = 0x20
	zmodemEscCtl  = 0x40
	zmodemEsc8    = 0x80
)

// ZFILE conversion/management options.
const (
	zmodemZCBin     = 1 // binary transfer, no newline conversion
	zmodemZF1ZMClob = 4 // replace an existing file
)

const (
	zmodemDefaultTimeout      = 15 * time.Second
	zmodemCancelWriteTimeout  = 500 * time.Millisecond
	zmodemFinalWaitTimeout    = 2 * time.Second
	zmodemShortPeekTimeout    = 150 * time.Millisecond
	zmodemMaxSubpacketSize    = 1 << 20
	zmodemMaxControlData      = 64 << 10
	zmodemCancelSequence      = "\x18\x18\x18\x18\x18\x08\x08\x08\x08\x08\x00"
	zmodemDefaultBlockSize    = 1024
	zmodemMaxSendAttempts     = 20
	zmodemDefaultAdvertisedRx = 0
)

var (
	// ErrZmodemTimeout is returned when no protocol byte arrives within the
	// configured idle timeout while a deadline-capable ReadWriter is in use.
	ErrZmodemTimeout = errors.New("zmodem: timeout")
	// ErrZmodemProtocol marks framing, CRC or handshake violations.
	ErrZmodemProtocol = errors.New("zmodem: protocol error")
	// ErrZmodemRemoteCancel means the peer sent ZCAN or CAN*5.
	ErrZmodemRemoteCancel = errors.New("zmodem: remote canceled the transfer")
)

var (
	errZmodemBadFrame = errors.New("zmodem: bad frame")
	errZmodemSkipped  = errors.New("zmodem: file skipped")
)

// ZmodemDirection tells which side of a transfer the remote peer wants.
type ZmodemDirection uint8

const (
	// ZmodemDirectionNone means no start signature was recognized.
	ZmodemDirectionNone ZmodemDirection = iota
	// ZmodemDownload means the remote peer is sending (sz): receive locally.
	ZmodemDownload
	// ZmodemUpload means the remote peer is receiving (rz): send locally.
	ZmodemUpload
)

// String implements fmt.Stringer.
func (d ZmodemDirection) String() string {
	switch d {
	case ZmodemDownload:
		return "download"
	case ZmodemUpload:
		return "upload"
	default:
		return "none"
	}
}

// ZmodemFileState is the final state reported for one file.
type ZmodemFileState string

const (
	ZmodemStateCompleted ZmodemFileState = "completed"
	ZmodemStateSkipped   ZmodemFileState = "skipped"
	ZmodemStateRejected  ZmodemFileState = "rejected"
	ZmodemStateCanceled  ZmodemFileState = "canceled"
	ZmodemStateFailed    ZmodemFileState = "failed"
)

// ZmodemAuditRecord is delivered to the optional audit callback once per file.
// It deliberately has no dependency on the application's audit package.
type ZmodemAuditRecord struct {
	Direction  ZmodemDirection
	FileName   string
	Bytes      int64
	State      ZmodemFileState
	Err        error
	StartedAt  time.Time
	FinishedAt time.Time
}

// ZmodemProgress is delivered repeatedly while a file is transferred. Total is
// the advertised size when known (0 if the peer did not advertise one).
type ZmodemProgress struct {
	Direction ZmodemDirection
	FileName  string
	Bytes     int64
	Total     int64
}

// ReceivedFile describes a file that was committed by ReceiveZmodem.
type ReceivedFile struct {
	Name    string
	Path    string
	Size    int64
	ModTime time.Time
}

// ZmodemFile describes one file for SendZmodem. Data, when non-nil, is used
// as-is. Otherwise Path is read into memory. If both are empty an empty file is
// sent. ZMODEM positions are 32-bit, so files larger than 4 GiB are rejected.
type ZmodemFile struct {
	Name    string
	Data    []byte
	Path    string
	ModTime time.Time
	Mode    os.FileMode
}

// ZmodemReceiveOptions controls ReceiveZmodem.
type ZmodemReceiveOptions struct {
	// Dir is the destination directory. Empty means the current directory.
	Dir string
	// Overwrite allows an existing destination to be replaced when no
	// ConfirmOverwrite callback is supplied. A callback, when present, is
	// always consulted for existing files and overrides this flag.
	Overwrite bool
	// ConfirmOverwrite decides whether an existing file may be replaced.
	// Returning an error aborts the transfer. Returning false answers with
	// ZSKIP and continues with the next file.
	ConfirmOverwrite func(name string, existing os.FileInfo) (bool, error)
	// Timeout is the per-read/write idle timeout. Zero uses 15 seconds.
	Timeout time.Duration
	// MaxFileSize, when positive, rejects files whose advertised or actual
	// size exceeds it. Oversized files are skipped (ZSKIP) when the size is
	// known from the ZFILE header.
	MaxFileSize int64
	// DisableCRC32 advertises CRC-16 only. Otherwise CRC-32 is offered via
	// CANFC32 and peers may choose it.
	DisableCRC32 bool
	// BufferSize is advertised as the receive buffer length. Zero uses the
	// conventional sender default (lrzsz clamps it to its own maximum).
	BufferSize int
	// Audit, when set, is called once per file with the final state.
	Audit func(record ZmodemAuditRecord)
	// Progress, when set, is called during transfer with byte progress. Calls
	// happen on the transfer goroutine; UI callers must marshal to their thread.
	Progress func(progress ZmodemProgress)
}

// ZmodemSendOptions controls SendZmodem.
type ZmodemSendOptions struct {
	// Overwrite requests replacement of an existing remote file. When false
	// the remote rz is asked to skip existing files.
	Overwrite bool
	// Timeout is the per-read/write idle timeout. Zero uses 15 seconds.
	Timeout time.Duration
	// BlockSize is the maximum payload in one data frame. Zero uses 1024.
	// The value is further limited by the buffer length advertised by the
	// receiver in ZRINIT.
	BlockSize int
	// Audit, when set, is called once per file with the final state.
	Audit func(record ZmodemAuditRecord)
	// Progress, when set, is called during transfer with byte progress. Calls
	// happen on the transfer goroutine; UI callers must marshal to their thread.
	Progress func(progress ZmodemProgress)
}

// zmodemCRC16 computes the ZMODEM CRC-16 (CRC-16/XMODEM, initial value 0) over
// p. ZMODEM sends this value over the frame type and four data bytes, or over
// a data subpacket plus its frame-end character. It was checked against the
// real lrzsz ZRINIT ("01 00000023" -> 0xbe50) and the XMODEM check vector.
func zmodemCRC16(p []byte) uint16 {
	var crc uint16
	for _, b := range p {
		crc = (crc << 8) ^ zmodemCRC16Table[byte(crc>>8)^b]
	}
	return crc
}

var zmodemCRC16Table = func() [256]uint16 {
	var table [256]uint16
	for i := 0; i < 256; i++ {
		c := uint16(i) << 8
		for j := 0; j < 8; j++ {
			if c&0x8000 != 0 {
				c = (c << 1) ^ 0x1021
			} else {
				c <<= 1
			}
		}
		table[i] = c
	}
	return table
}()

// zmodemCRC32 computes the ZMODEM CRC-32 (the reflected IEEE polynomial with
// initial value and final xor 0xffffffff). ZMODEM sends the four bytes least
// significant first after the complemented register value.
func zmodemCRC32(p []byte) uint32 {
	return crc32.ChecksumIEEE(p)
}

func zmodemNeedsEscape(b byte, escCtrl, esc8 bool) bool {
	switch b {
	case zmodemZDLE, 0x10, 0x11, 0x13, 0x90, 0x91, 0x93:
		return true
	}
	if escCtrl && (b < 0x20 || (b >= 0x80 && b < 0xa0)) {
		return true
	}
	// The legacy ESC8 flag is intentionally ignored. Receivers (including
	// lrzsz) use (c & 0x60) == 0x40 to recognize a ZDLE escape, which can only
	// represent bytes in 0x00-0x1f and 0x80-0x9f. Escaping other high-bit
	// bytes would produce frames lrzsz rejects. lrzsz itself only honours
	// ESCCTL, so matching it is the interoperable choice.
	_ = esc8
	return false
}

func zmodemAppendEscaped(dst, src []byte, escCtrl, esc8 bool) []byte {
	for _, b := range src {
		if zmodemNeedsEscape(b, escCtrl, esc8) {
			dst = append(dst, zmodemZDLE, b^0x40)
		} else {
			dst = append(dst, b)
		}
	}
	return dst
}

const zmodemHexDigits = "0123456789abcdef"

func zmodemHexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func zmodemAppendHex(dst []byte, b byte) []byte {
	return append(dst, zmodemHexDigits[(b>>4)&0x0f], zmodemHexDigits[b&0x0f])
}

type zmodemHeaderFormat uint8

const (
	zmodemFormatHex zmodemHeaderFormat = iota
	zmodemFormatBin16
	zmodemFormatBin32
)

func (f zmodemHeaderFormat) String() string {
	switch f {
	case zmodemFormatHex:
		return "hex"
	case zmodemFormatBin16:
		return "bin16"
	case zmodemFormatBin32:
		return "bin32"
	default:
		return "unknown"
	}
}

type zmodemHeader struct {
	format zmodemHeaderFormat
	typ    byte
	data   [4]byte
}

func (h zmodemHeader) position() uint32 {
	return binary.LittleEndian.Uint32(h.data[:])
}

func zmodemPositionData(pos uint32) [4]byte {
	var data [4]byte
	binary.LittleEndian.PutUint32(data[:], pos)
	return data
}

func zmodemBinaryFormat(crc32Mode bool) zmodemHeaderFormat {
	if crc32Mode {
		return zmodemFormatBin32
	}
	return zmodemFormatBin16
}

// zmodemEncodeHeader builds a complete wire header. Hex headers have the
// conventional CR LF (and XON except for ZFIN/ZACK) terminator. Binary headers
// use two ZPADs; receivers, including lrzsz, accept one or more.
func zmodemEncodeHeader(format zmodemHeaderFormat, typ byte, data [4]byte, escCtrl, esc8 bool) []byte {
	typ &= 0x7f
	body := [5]byte{typ, data[0], data[1], data[2], data[3]}
	switch format {
	case zmodemFormatHex:
		out := make([]byte, 0, 24)
		out = append(out, zmodemZPAD, zmodemZPAD, zmodemZDLE, zmodemZHEX)
		out = zmodemAppendHex(out, typ)
		for _, b := range data {
			out = zmodemAppendHex(out, b)
		}
		crc := zmodemCRC16(body[:])
		out = zmodemAppendHex(out, byte(crc>>8))
		out = zmodemAppendHex(out, byte(crc))
		out = append(out, '\r', '\n')
		if typ != zmodemFIN && typ != zmodemACK {
			out = append(out, 0x11)
		}
		return out
	case zmodemFormatBin16, zmodemFormatBin32:
		indicator := byte(zmodemZBIN)
		if format == zmodemFormatBin32 {
			indicator = zmodemZBIN32
		}
		out := make([]byte, 0, 32)
		out = append(out, zmodemZPAD, zmodemZPAD, zmodemZDLE, indicator)
		out = zmodemAppendEscaped(out, body[:], escCtrl, esc8)
		if format == zmodemFormatBin16 {
			crc := zmodemCRC16(body[:])
			fcs := [2]byte{byte(crc >> 8), byte(crc)}
			out = zmodemAppendEscaped(out, fcs[:], escCtrl, esc8)
		} else {
			crc := zmodemCRC32(body[:])
			fcs := [4]byte{byte(crc), byte(crc >> 8), byte(crc >> 16), byte(crc >> 24)}
			out = zmodemAppendEscaped(out, fcs[:], escCtrl, esc8)
		}
		return out
	default:
		return nil
	}
}

// zmodemDecodeHeader validates the FCS of a header whose type, four data bytes
// and FCS bytes have already been extracted. The high bit of type is stripped
// after CRC validation; lrzsz uses ZACK|0x80 internally.
func zmodemDecodeHeader(format zmodemHeaderFormat, typ byte, data [4]byte, fcs []byte) (zmodemHeader, error) {
	body := [5]byte{typ, data[0], data[1], data[2], data[3]}
	switch format {
	case zmodemFormatHex, zmodemFormatBin16:
		if len(fcs) != 2 {
			return zmodemHeader{}, fmt.Errorf("%w: CRC-16 field has %d bytes", errZmodemBadFrame, len(fcs))
		}
		got := binary.BigEndian.Uint16(fcs)
		if want := zmodemCRC16(body[:]); got != want {
			return zmodemHeader{}, fmt.Errorf("%w: header CRC-16 0x%04x, want 0x%04x", errZmodemBadFrame, got, want)
		}
	case zmodemFormatBin32:
		if len(fcs) != 4 {
			return zmodemHeader{}, fmt.Errorf("%w: CRC-32 field has %d bytes", errZmodemBadFrame, len(fcs))
		}
		got := binary.LittleEndian.Uint32(fcs)
		if want := zmodemCRC32(body[:]); got != want {
			return zmodemHeader{}, fmt.Errorf("%w: header CRC-32 0x%08x, want 0x%08x", errZmodemBadFrame, got, want)
		}
	default:
		return zmodemHeader{}, fmt.Errorf("%w: unknown header format", errZmodemBadFrame)
	}
	return zmodemHeader{format: format, typ: typ & 0x7f, data: data}, nil
}

// zmodemVerifyDataFCS validates the FCS of a data subpacket.
func zmodemVerifyDataFCS(format zmodemHeaderFormat, data []byte, end byte, fcs []byte) error {
	body := make([]byte, len(data)+1)
	copy(body, data)
	body[len(data)] = end
	if format == zmodemFormatBin32 {
		if len(fcs) != 4 {
			return fmt.Errorf("%w: data CRC-32 field has %d bytes", ErrZmodemProtocol, len(fcs))
		}
		got := binary.LittleEndian.Uint32(fcs)
		if want := zmodemCRC32(body); got != want {
			return fmt.Errorf("%w: data CRC-32 0x%08x, want 0x%08x", ErrZmodemProtocol, got, want)
		}
		return nil
	}
	if len(fcs) != 2 {
		return fmt.Errorf("%w: data CRC-16 field has %d bytes", ErrZmodemProtocol, len(fcs))
	}
	got := binary.BigEndian.Uint16(fcs)
	if want := zmodemCRC16(body); got != want {
		return fmt.Errorf("%w: data CRC-16 0x%04x, want 0x%04x", ErrZmodemProtocol, got, want)
	}
	return nil
}

// DetectZmodemStart recognizes a ZMODEM start header anywhere in p. A ZRQINIT
// from the remote sender (sz) means the local side should download; a ZRINIT
// from the remote receiver (rz) means the local side should upload. Both hex
// ("**\x18B00"/"**\x18B01", with one or two ZPADs) and binary (ZBIN/ZBIN32)
// initial headers are accepted. The "**" prefix is not required, so a stream in
// which leading padding was already consumed is still recognized.
func DetectZmodemStart(p []byte) (direction ZmodemDirection, ok bool) {
	_, dir, _, found := zmodemFindStart(p)
	if !found {
		return ZmodemDirectionNone, false
	}
	return dir, true
}

// zmodemFindStart returns the offset of the start of the first complete header
// signature, including up to two ZPAD bytes immediately before the ZDLE.
// sigLen is the length from that offset through the type bytes.
func zmodemFindStart(p []byte) (idx int, dir ZmodemDirection, sigLen int, ok bool) {
	for i := 0; i+1 < len(p); i++ {
		if p[i] != zmodemZDLE {
			continue
		}
		var typ byte
		var length int
		switch p[i+1] {
		case zmodemZHEX:
			if i+3 >= len(p) {
				continue
			}
			hi, ok1 := zmodemHexNibble(p[i+2])
			lo, ok2 := zmodemHexNibble(p[i+3])
			if !ok1 || !ok2 {
				continue
			}
			typ = hi<<4 | lo
			length = 4
		case zmodemZBIN, zmodemZBIN32:
			if i+2 >= len(p) {
				continue
			}
			typ = p[i+2]
			length = 3
			if typ == zmodemZDLE {
				if i+3 >= len(p) {
					continue
				}
				if p[i+3]&0x60 != 0x40 {
					continue
				}
				typ = p[i+3] ^ 0x40
				length = 4
			}
		default:
			continue
		}
		switch typ {
		case zmodemRQINIT:
			dir = ZmodemDownload
		case zmodemRINIT:
			dir = ZmodemUpload
		default:
			continue
		}
		start := i
		for n := 0; n < 2 && start > 0 && p[start-1] == zmodemZPAD; n++ {
			start--
		}
		return start, dir, length + (i - start), true
	}
	return 0, ZmodemDirectionNone, 0, false
}

// ZmodemSniffer watches terminal output for a ZMODEM start signature. It is
// intended to be fed every chunk of remote output before a transfer starts.
// Bytes that could be the beginning of a signature split across chunks are
// held back; once a signature is recognized every following byte is retained
// as protocol data so the caller can divert it from the terminal parser.
//
// The zero value is ready to use. A typical loop with Feed is:
//
//	terminal, dir, started := sniffer.Feed(chunk)
//	displayTerminal(terminal)
//	if started {
//	    proto := sniffer.TakeProtocol() // signature plus trailing bytes
//	    startTransfer(dir, proto)
//	}
//
// Write is the lower-level form: it reports how many leading bytes of chunk
// are confirmed terminal output and whether the sniffer has detected a start.
// Previously held bytes that became terminal are available from TakeTerminal.
type ZmodemSniffer struct {
	pending         []byte // held prefix before detection, protocol bytes after
	terminalPending []byte // released held bytes not yet handed to the caller
	detected        bool
	direction       ZmodemDirection
}

// zmodemSniffer is the unexported historical name for ZmodemSniffer.
type zmodemSniffer = ZmodemSniffer

// NewZmodemSniffer returns an empty sniffer.
func NewZmodemSniffer() *ZmodemSniffer { return &ZmodemSniffer{} }

// Write feeds one output chunk. It returns the number of leading bytes of p
// that are confirmed terminal output and whether a ZMODEM start is active. Any
// bytes of p not counted as terminal (from the signature onward) are retained
// for Protocol/TakeProtocol. Terminal bytes released from an earlier chunk's
// held prefix are retained for TakeTerminal/Feed. Once a start has been
// detected, Write retains all of p and returns (0, true).
func (s *ZmodemSniffer) Write(p []byte) (consumed int, ok bool) {
	held := len(s.pending)
	if s.detected {
		s.pending = append(s.pending, p...)
		return 0, true
	}
	combined := make([]byte, 0, len(s.pending)+len(p))
	combined = append(combined, s.pending...)
	combined = append(combined, p...)

	var terminalLen int
	var protocolStart int
	if idx, dir, _, found := zmodemFindStart(combined); found {
		terminalLen = idx
		protocolStart = idx
		s.detected = true
		s.direction = dir
	} else {
		hold := zmodemHoldbackLen(combined)
		terminalLen = len(combined) - hold
		protocolStart = terminalLen // leftover held prefix
	}
	consumed = terminalLen - held
	if consumed < 0 {
		consumed = 0
	}
	if consumed > len(p) {
		consumed = len(p)
	}
	if terminalLen > held {
		// All previously held bytes are now terminal; bytes of p from 0 are
		// reported through consumed.
		s.terminalPending = append(s.terminalPending, combined[:held]...)
	} else {
		s.terminalPending = append(s.terminalPending, combined[:terminalLen]...)
	}
	rest := combined[protocolStart:]
	if len(rest) > 0 {
		s.pending = append([]byte(nil), rest...)
	} else {
		s.pending = nil
	}
	return consumed, s.detected
}

// Feed is the convenient high-level form of Write. It returns terminal bytes
// that are safe to display (including bytes released from an earlier held
// prefix) and, when a signature is recognized, the direction and true. On a
// detection returning true, bytes from the signature onward are available from
// TakeProtocol and subsequent chunks should be passed to the ZMODEM engine
// instead (or may keep being fed to the sniffer and drained with TakeProtocol).
func (s *ZmodemSniffer) Feed(p []byte) (terminal []byte, direction ZmodemDirection, started bool) {
	consumed, ok := s.Write(p)
	if len(s.terminalPending) > 0 {
		terminal = append(terminal, s.terminalPending...)
		s.terminalPending = nil
	}
	if consumed > 0 {
		terminal = append(terminal, p[:consumed]...)
	}
	return terminal, s.direction, ok || s.detected
}

// TakeTerminal returns and clears terminal bytes released from a held prefix
// by Write. Feed callers do not need it.
func (s *ZmodemSniffer) TakeTerminal() []byte {
	if len(s.terminalPending) == 0 {
		return nil
	}
	out := s.terminalPending
	s.terminalPending = nil
	return out
}

// Detected reports whether a start signature has been recognized.
func (s *ZmodemSniffer) Detected() bool { return s.detected }

// Direction returns the recognized direction, or ZmodemDirectionNone.
func (s *ZmodemSniffer) Direction() ZmodemDirection { return s.direction }

// Protocol returns a copy of the protocol bytes retained since detection. It
// returns nil before detection.
func (s *ZmodemSniffer) Protocol() []byte {
	if !s.detected || len(s.pending) == 0 {
		return nil
	}
	return append([]byte(nil), s.pending...)
}

// TakeProtocol returns and clears the retained protocol bytes. The returned
// slice must not be modified.
func (s *ZmodemSniffer) TakeProtocol() []byte {
	if !s.detected || len(s.pending) == 0 {
		return nil
	}
	out := s.pending
	s.pending = nil
	return out
}

// Reset returns the sniffer to its empty state.
func (s *ZmodemSniffer) Reset() {
	s.pending = nil
	s.terminalPending = nil
	s.detected = false
	s.direction = ZmodemDirectionNone
}

// zmodemStartSignatures lists the complete initial-header signatures with zero,
// one or two ZPADs. Proper prefixes are derived from these for chunk-split
// detection.
func zmodemStartSignatures() []string {
	shapes := []string{
		"\x18B00", "\x18B01", // ZRQINIT, ZRINIT hex
		"\x18A\x00", "\x18A\x01", // ZRQINIT, ZRINIT bin16
		"\x18C\x00", "\x18C\x01", // ZRQINIT, ZRINIT bin32
	}
	out := make([]string, 0, len(shapes)*3)
	for _, shape := range shapes {
		for pads := 0; pads <= 2; pads++ {
			out = append(out, strings.Repeat("*", pads)+shape)
		}
	}
	return out
}

var zmodemStartSigs = zmodemStartSignatures()

func zmodemHoldbackLen(p []byte) int {
	maxLen := 0
	for _, sig := range zmodemStartSigs {
		if len(sig)-1 > maxLen {
			maxLen = len(sig) - 1
		}
	}
	if len(p) > maxLen {
		p = p[len(p)-maxLen:]
	}
	for n := len(p); n > 0; n-- {
		suffix := string(p[len(p)-n:])
		for _, sig := range zmodemStartSigs {
			if len(sig) > n && strings.HasPrefix(sig, suffix) {
				return n
			}
		}
	}
	return 0
}

// zmodemConn is the per-transfer protocol stream. It reads one byte at a time
// so bytes after the final handshake are not stolen from the terminal, skips
// XON/XOFF flow-control noise, and uses deadlines when the ReadWriter supports
// them so context cancellation can interrupt a blocked read.
type zmodemConn struct {
	ctx     context.Context
	rw      io.ReadWriter
	timeout time.Duration

	readDeadliner  interface{ SetReadDeadline(time.Time) error }
	writeDeadliner interface{ SetWriteDeadline(time.Time) error }

	deadlineMu        sync.Mutex
	noDeadlineUpdates bool

	unread []byte
	one    [1]byte

	stop      chan struct{}
	closeOnce sync.Once

	escCtrl bool
	esc8    bool
}

func newZmodemConn(ctx context.Context, rw io.ReadWriter, timeout time.Duration) *zmodemConn {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = zmodemDefaultTimeout
	}
	z := &zmodemConn{
		ctx:     ctx,
		rw:      rw,
		timeout: timeout,
		stop:    make(chan struct{}),
	}
	if d, ok := rw.(interface{ SetReadDeadline(time.Time) error }); ok {
		z.readDeadliner = d
	}
	if d, ok := rw.(interface{ SetWriteDeadline(time.Time) error }); ok {
		z.writeDeadliner = d
	}
	go z.watchContext()
	return z
}

func (z *zmodemConn) watchContext() {
	select {
	case <-z.ctx.Done():
		z.deadlineMu.Lock()
		if !z.noDeadlineUpdates {
			if z.readDeadliner != nil {
				_ = z.readDeadliner.SetReadDeadline(time.Now())
			}
			if z.writeDeadliner != nil {
				_ = z.writeDeadliner.SetWriteDeadline(time.Now())
			}
		}
		z.deadlineMu.Unlock()
	case <-z.stop:
	}
}

func (z *zmodemConn) close() {
	z.closeOnce.Do(func() {
		close(z.stop)
		z.deadlineMu.Lock()
		z.noDeadlineUpdates = true
		if z.readDeadliner != nil {
			_ = z.readDeadliner.SetReadDeadline(time.Time{})
		}
		if z.writeDeadliner != nil {
			_ = z.writeDeadliner.SetWriteDeadline(time.Time{})
		}
		z.deadlineMu.Unlock()
	})
}

func (z *zmodemConn) popUnread() (byte, bool) {
	n := len(z.unread)
	if n == 0 {
		return 0, false
	}
	b := z.unread[n-1]
	z.unread = z.unread[:n-1]
	return b, true
}

func (z *zmodemConn) unreadByte(b byte) {
	z.unread = append(z.unread, b)
}

func zmodemIsFlowControl(b byte) bool {
	return b == 0x11 || b == 0x13 || b == 0x91 || b == 0x93
}

func (z *zmodemConn) readRawByteWithTimeout(timeout time.Duration) (byte, error) {
	if err := z.ctx.Err(); err != nil {
		return 0, err
	}
	if b, ok := z.popUnread(); ok {
		return b, nil
	}
	zeroReads := 0
	for {
		if z.readDeadliner != nil {
			z.deadlineMu.Lock()
			if err := z.ctx.Err(); err != nil {
				z.deadlineMu.Unlock()
				return 0, err
			}
			deadline := time.Now().Add(timeout)
			if ctxDeadline, ok := z.ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
				deadline = ctxDeadline
			}
			_ = z.readDeadliner.SetReadDeadline(deadline)
			z.deadlineMu.Unlock()
		}
		n, err := z.rw.Read(z.one[:])
		if n == 1 {
			return z.one[0], nil
		}
		if err != nil {
			if ctxErr := z.ctx.Err(); ctxErr != nil {
				return 0, ctxErr
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return 0, fmt.Errorf("%w: %v", ErrZmodemTimeout, err)
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return 0, fmt.Errorf("%w: %v", ErrZmodemTimeout, err)
			}
			return 0, err
		}
		zeroReads++
		if zeroReads > 100 {
			return 0, io.ErrNoProgress
		}
	}
}

func (z *zmodemConn) readRawByte() (byte, error) {
	return z.readRawByteWithTimeout(z.timeout)
}

// readByte reads one protocol byte, discarding raw XON/XOFF flow-control
// characters. Senders are required to quote data that contains them.
func (z *zmodemConn) readByte() (byte, error) {
	for {
		b, err := z.readRawByte()
		if err != nil {
			return 0, err
		}
		if zmodemIsFlowControl(b) {
			continue
		}
		return b, nil
	}
}

func (z *zmodemConn) readByteWithin(timeout time.Duration) (byte, error) {
	for {
		b, err := z.readRawByteWithTimeout(timeout)
		if err != nil {
			return 0, err
		}
		if zmodemIsFlowControl(b) {
			continue
		}
		return b, nil
	}
}

// readEscapedByte reads a single value that may have been ZDLE quoted.
func (z *zmodemConn) readEscapedByte() (byte, error) {
	b, err := z.readByte()
	if err != nil {
		return 0, err
	}
	if b != zmodemZDLE {
		return b, nil
	}
	c, err := z.readByte()
	if err != nil {
		return 0, err
	}
	switch c {
	case zmodemZRUB0:
		return 0x7f, nil
	case zmodemZRUB1:
		return 0xff, nil
	case zmodemZCRCE, zmodemZCRCG, zmodemZCRCQ, zmodemZCRCW:
		return 0, fmt.Errorf("%w: frame-end marker inside an escaped field", errZmodemBadFrame)
	}
	if c&0x60 != 0x40 {
		return 0, fmt.Errorf("%w: invalid ZDLE escape 0x%02x", errZmodemBadFrame, c)
	}
	return c ^ 0x40, nil
}

// writeRaw writes all of p, respecting context cancellation and an optional
// write deadline.
func (z *zmodemConn) writeRaw(p []byte) error {
	for len(p) > 0 {
		if err := z.ctx.Err(); err != nil {
			return err
		}
		if z.writeDeadliner != nil {
			z.deadlineMu.Lock()
			if err := z.ctx.Err(); err != nil {
				z.deadlineMu.Unlock()
				return err
			}
			deadline := time.Now().Add(z.timeout)
			if ctxDeadline, ok := z.ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
				deadline = ctxDeadline
			}
			_ = z.writeDeadliner.SetWriteDeadline(deadline)
			z.deadlineMu.Unlock()
		}
		n, err := z.rw.Write(p)
		if n > 0 {
			p = p[n:]
		}
		if err != nil {
			if ctxErr := z.ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return fmt.Errorf("%w: %v", ErrZmodemTimeout, err)
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return fmt.Errorf("%w: %v", ErrZmodemTimeout, err)
			}
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

// sendCancel writes the conventional five CAN, five backspace, NUL sequence.
// It bypasses the context so cancellation still informs the peer, and uses a
// short write deadline when the transport support deadlines.
func (z *zmodemConn) sendCancel() {
	z.deadlineMu.Lock()
	z.noDeadlineUpdates = true
	if z.writeDeadliner != nil {
		_ = z.writeDeadliner.SetWriteDeadline(time.Now().Add(zmodemCancelWriteTimeout))
	}
	z.deadlineMu.Unlock()

	p := []byte(zmodemCancelSequence)
	for len(p) > 0 {
		n, err := z.rw.Write(p)
		if n > 0 {
			p = p[n:]
		}
		if err != nil || n == 0 {
			return
		}
	}
}

func (z *zmodemConn) writeHeader(format zmodemHeaderFormat, typ byte, data [4]byte) error {
	out := zmodemEncodeHeader(format, typ, data, z.escCtrl, z.esc8)
	if len(out) == 0 {
		return fmt.Errorf("%w: cannot encode header format %s", ErrZmodemProtocol, format)
	}
	return z.writeRaw(out)
}

// readHeader scans past non-ZMODEM bytes until a valid header is found. A
// header whose CRC fails is skipped rather than aborting; framing errors are
// left to the caller's state machine.
func (z *zmodemConn) readHeader() (zmodemHeader, error) {
	canRun := 0
	for {
		b, err := z.readByte()
		if err != nil {
			return zmodemHeader{}, err
		}
		if b != zmodemZDLE {
			canRun = 0
			continue
		}
		canRun++
		if canRun >= 5 {
			return zmodemHeader{}, ErrZmodemRemoteCancel
		}
		ind, err := z.readByte()
		if err != nil {
			return zmodemHeader{}, err
		}
		if ind == zmodemZDLE {
			// This ZDLE belongs to the run (or could start the next header).
			// Let the next iteration count it.
			z.unreadByte(ind)
			continue
		}
		var format zmodemHeaderFormat
		switch ind {
		case zmodemZHEX:
			format = zmodemFormatHex
		case zmodemZBIN:
			format = zmodemFormatBin16
		case zmodemZBIN32:
			format = zmodemFormatBin32
		default:
			canRun = 0
			continue
		}
		canRun = 0
		h, err := z.readHeaderBody(format)
		if err != nil {
			if errors.Is(err, errZmodemBadFrame) {
				continue
			}
			return zmodemHeader{}, err
		}
		return h, nil
	}
}

func (z *zmodemConn) readHeaderBody(format zmodemHeaderFormat) (zmodemHeader, error) {
	switch format {
	case zmodemFormatHex:
		var digits [14]byte
		for i := range digits {
			c, err := z.readByte()
			if err != nil {
				return zmodemHeader{}, err
			}
			v, ok := zmodemHexNibble(c)
			if !ok {
				return zmodemHeader{}, fmt.Errorf("%w: invalid hex header digit 0x%02x", errZmodemBadFrame, c)
			}
			digits[i] = v
		}
		typ := digits[0]<<4 | digits[1]
		data := [4]byte{
			digits[2]<<4 | digits[3],
			digits[4]<<4 | digits[5],
			digits[6]<<4 | digits[7],
			digits[8]<<4 | digits[9],
		}
		fcs := []byte{digits[10]<<4 | digits[11], digits[12]<<4 | digits[13]}
		h, err := zmodemDecodeHeader(format, typ, data, fcs)
		if err != nil {
			return zmodemHeader{}, err
		}
		// Consume CR [LF] [XON]. XON is optional but lrzsz emits it for every
		// hex header except ZFIN and ZACK; consuming it here keeps a
		// synchronous net.Pipe peer from blocking on its trailing byte.
		c, err := z.readByte()
		if err == nil {
			switch c {
			case '\r', 0x8d:
				c2, err2 := z.readRawByteWithTimeout(zmodemShortPeekTimeout)
				if err2 == nil {
					if c2 != '\n' && c2 != 0x8a {
						z.unreadByte(c2)
					}
				} else if !errors.Is(err2, ErrZmodemTimeout) {
					return zmodemHeader{}, err2
				}
			case '\n', 0x8a:
				// LF-terminated header; nothing more to consume.
			default:
				z.unreadByte(c)
			}
		} else if !errors.Is(err, ErrZmodemTimeout) {
			return zmodemHeader{}, err
		}
		if h.typ != zmodemFIN && h.typ != zmodemACK {
			c3, err3 := z.readRawByteWithTimeout(zmodemShortPeekTimeout)
			if err3 == nil {
				if !zmodemIsFlowControl(c3) {
					z.unreadByte(c3)
				}
			} else if !errors.Is(err3, ErrZmodemTimeout) {
				return zmodemHeader{}, err3
			}
		}
		return h, nil
	case zmodemFormatBin16, zmodemFormatBin32:
		n := 7
		if format == zmodemFormatBin32 {
			n = 9
		}
		raw := make([]byte, n)
		for i := range raw {
			b, err := z.readEscapedByte()
			if err != nil {
				return zmodemHeader{}, err
			}
			raw[i] = b
		}
		data := [4]byte{raw[1], raw[2], raw[3], raw[4]}
		h, err := zmodemDecodeHeader(format, raw[0], data, raw[5:])
		if err != nil {
			return zmodemHeader{}, err
		}
		return h, nil
	default:
		return zmodemHeader{}, fmt.Errorf("%w: unknown header format", errZmodemBadFrame)
	}
}

// readSubpacket reads one data subpacket through its frame-end marker and
// validates the FCS. The returned end is ZCRCE/ZCRCG/ZCRCQ/ZCRCW.
func (z *zmodemConn) readSubpacket(format zmodemHeaderFormat, limit int) ([]byte, byte, error) {
	if limit <= 0 || limit > zmodemMaxSubpacketSize {
		limit = zmodemMaxSubpacketSize
	}
	data := make([]byte, 0, min(limit, 256))
	for {
		b, err := z.readByte()
		if err != nil {
			return nil, 0, err
		}
		if b != zmodemZDLE {
			if len(data) >= limit {
				return nil, 0, fmt.Errorf("%w: data subpacket exceeds %d bytes", ErrZmodemProtocol, limit)
			}
			data = append(data, b)
			continue
		}
		c, err := z.readByte()
		if err != nil {
			return nil, 0, err
		}
		switch c {
		case zmodemZCRCE, zmodemZCRCG, zmodemZCRCQ, zmodemZCRCW:
			n := 2
			if format == zmodemFormatBin32 {
				n = 4
			}
			fcs := make([]byte, n)
			for i := range fcs {
				v, err := z.readEscapedByte()
				if err != nil {
					return nil, 0, err
				}
				fcs[i] = v
			}
			if err := zmodemVerifyDataFCS(format, data, c, fcs); err != nil {
				return nil, 0, err
			}
			return data, c, nil
		case zmodemZRUB0:
			if len(data) >= limit {
				return nil, 0, fmt.Errorf("%w: data subpacket exceeds %d bytes", ErrZmodemProtocol, limit)
			}
			data = append(data, 0x7f)
		case zmodemZRUB1:
			if len(data) >= limit {
				return nil, 0, fmt.Errorf("%w: data subpacket exceeds %d bytes", ErrZmodemProtocol, limit)
			}
			data = append(data, 0xff)
		default:
			if c&0x60 != 0x40 {
				return nil, 0, fmt.Errorf("%w: invalid data ZDLE escape 0x%02x", errZmodemBadFrame, c)
			}
			if len(data) >= limit {
				return nil, 0, fmt.Errorf("%w: data subpacket exceeds %d bytes", ErrZmodemProtocol, limit)
			}
			data = append(data, c^0x40)
		}
	}
}

// readDataFrame consumes all subpackets of a frame and returns their combined
// data. It is used for ZFILE metadata and other control frames.
func (z *zmodemConn) readDataFrame(format zmodemHeaderFormat, limit int) ([]byte, error) {
	var out []byte
	for {
		chunk, end, err := z.readSubpacket(format, limit)
		if err != nil {
			return nil, err
		}
		out = append(out, chunk...)
		switch end {
		case zmodemZCRCG:
			continue
		case zmodemZCRCQ:
			if err := z.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(0)); err != nil {
				return nil, err
			}
			continue
		case zmodemZCRCW, zmodemZCRCE:
			return out, nil
		default:
			return nil, fmt.Errorf("%w: unexpected frame end 0x%02x", ErrZmodemProtocol, end)
		}
	}
}

func (z *zmodemConn) sendDataSubpacket(data []byte, end byte, crc32Mode bool) error {
	out := make([]byte, 0, len(data)+len(data)/8+16)
	out = zmodemAppendEscaped(out, data, z.escCtrl, z.esc8)
	out = append(out, zmodemZDLE, end)
	body := make([]byte, len(data)+1)
	copy(body, data)
	body[len(data)] = end
	if crc32Mode {
		crc := zmodemCRC32(body)
		fcs := [4]byte{byte(crc), byte(crc >> 8), byte(crc >> 16), byte(crc >> 24)}
		out = zmodemAppendEscaped(out, fcs[:], z.escCtrl, z.esc8)
	} else {
		crc := zmodemCRC16(body)
		fcs := [2]byte{byte(crc >> 8), byte(crc)}
		out = zmodemAppendEscaped(out, fcs[:], z.escCtrl, z.esc8)
	}
	return z.writeRaw(out)
}

// Zmodem AUDIT and filename helpers.

func zmodemEmitAudit(cb func(ZmodemAuditRecord), record ZmodemAuditRecord) {
	if cb != nil {
		cb(record)
	}
}

// zmodemSanitizeFileName turns a name received in a ZFILE frame into a safe
// base name. Path traversal components are rejected; directories are flattened
// with filepath.Base; Windows-reserved characters, control characters and
// trailing dots/spaces are sanitized. The caller must place the result under
// the chosen destination directory.
func zmodemSanitizeFileName(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("empty file name")
	}
	if strings.IndexByte(raw, 0) >= 0 {
		raw = raw[:strings.IndexByte(raw, 0)]
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", errors.New("path traversal in file name")
		}
	}
	base := filepath.Base(normalized)
	base = strings.TrimRight(base, " .")
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return "", errors.New("invalid file name")
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteByte('_')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	name := b.String()
	if name == "" {
		return "", errors.New("file name became empty after sanitizing")
	}
	if zmodemIsReservedWindowsName(name) {
		name = "_" + name
	}
	return name, nil
}

func zmodemIsReservedWindowsName(name string) bool {
	stem := name
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CLOCK$":
		return true
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if len(stem) == len(prefix)+1 && strings.HasPrefix(stem, prefix) {
			c := stem[len(prefix)]
			if c >= '1' && c <= '9' {
				return true
			}
		}
	}
	return false
}

// zmodemDisplayName is the best-effort name used in audits for files that were
// never started.
func zmodemDisplayName(f ZmodemFile) string {
	if f.Name != "" {
		return f.Name
	}
	if f.Path != "" {
		return filepath.Base(f.Path)
	}
	return ""
}

type zmodemFileInfo struct {
	name    string
	size    int64
	modTime int64
	mode    uint32
}

// zmodemParseFileInfo parses the ZFILE metadata payload:
// "name\0size mtime mode 0 filesleft totalleft". Only the first three numeric
// fields are consumed; mtime and mode are octal, matching lrzsz.
func zmodemParseFileInfo(data []byte) zmodemFileInfo {
	var info zmodemFileInfo
	nameEnd := bytes.IndexByte(data, 0)
	if nameEnd < 0 {
		info.name = string(data)
		return info
	}
	info.name = string(data[:nameEnd])
	fields := strings.Fields(string(data[nameEnd+1:]))
	if len(fields) >= 1 {
		if v, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
			info.size = v
		}
	}
	if len(fields) >= 2 {
		if v, err := strconv.ParseInt(fields[1], 8, 64); err == nil {
			info.modTime = v
		}
	}
	if len(fields) >= 3 {
		if v, err := strconv.ParseUint(fields[2], 8, 32); err == nil {
			info.mode = uint32(v)
		}
	}
	return info
}

func zmodemTargetPath(dir, name string) (string, error) {
	target := filepath.Join(dir, name)
	rel, err := filepath.Rel(dir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("target escapes destination directory")
	}
	return target, nil
}

// receiveFile handles one ZFILE ... ZEOF exchange. It is responsible for its own
// audit record, temp-file cleanup and post-file frames. A non-nil *ReceivedFile
// may be returned together with an error when the file was safely committed but
// sending the following ZRINIT failed.
func (z *zmodemConn) receiveFile(h zmodemHeader, opts ZmodemReceiveOptions, dirAbs string) (rec *ReceivedFile, err error) {
	infoData, err := z.readDataFrame(h.format, zmodemMaxControlData)
	if err != nil {
		return nil, err
	}
	info := zmodemParseFileInfo(infoData)
	start := time.Now()
	auditName := info.name
	auditErr := error(nil)
	state := ZmodemStateFailed
	bytesWritten := int64(0)
	var temp *os.File
	tempPath := ""
	committed := false
	defer func() {
		if temp != nil && !committed {
			_ = temp.Close()
			_ = os.Remove(tempPath)
		}
		if state == ZmodemStateFailed && z.ctx.Err() != nil {
			state = ZmodemStateCanceled
		}
		if state == ZmodemStateCompleted {
			auditErr = nil
		} else if err != nil {
			auditErr = err
		}
		zmodemEmitAudit(opts.Audit, ZmodemAuditRecord{
			Direction:  ZmodemDownload,
			FileName:   auditName,
			Bytes:      bytesWritten,
			State:      state,
			Err:        auditErr,
			StartedAt:  start,
			FinishedAt: time.Now(),
		})
	}()

	name, nameErr := zmodemSanitizeFileName(info.name)
	if nameErr != nil {
		if werr := z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{}); werr != nil {
			return nil, werr
		}
		state = ZmodemStateRejected
		auditErr = nameErr
		return nil, nil
	}
	auditName = name

	target, targetErr := zmodemTargetPath(dirAbs, name)
	if targetErr != nil {
		if werr := z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{}); werr != nil {
			return nil, werr
		}
		state = ZmodemStateRejected
		auditErr = targetErr
		return nil, nil
	}

	existing, statErr := os.Lstat(target)
	if statErr == nil {
		if !existing.Mode().IsRegular() {
			if werr := z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{}); werr != nil {
				return nil, werr
			}
			state = ZmodemStateRejected
			auditErr = fmt.Errorf("destination is a directory: %s", name)
			return nil, nil
		}
		overwrite := opts.Overwrite
		if opts.ConfirmOverwrite != nil {
			ok, confirmErr := opts.ConfirmOverwrite(name, existing)
			if confirmErr != nil {
				_ = z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{})
				state = ZmodemStateFailed
				auditErr = confirmErr
				return nil, fmt.Errorf("zmodem: confirm overwrite %q: %w", name, confirmErr)
			}
			overwrite = ok
		}
		if !overwrite {
			if werr := z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{}); werr != nil {
				return nil, werr
			}
			state = ZmodemStateSkipped
			return nil, nil
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		_ = z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{})
		auditErr = statErr
		return nil, fmt.Errorf("zmodem: inspect destination %q: %w", name, statErr)
	}

	if opts.MaxFileSize > 0 && info.size > opts.MaxFileSize {
		if werr := z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{}); werr != nil {
			return nil, werr
		}
		state = ZmodemStateRejected
		auditErr = fmt.Errorf("advertised size %d exceeds limit %d", info.size, opts.MaxFileSize)
		return nil, nil
	}

	tf, createErr := os.CreateTemp(dirAbs, ".opstool-zmodem-*.part")
	if createErr != nil {
		_ = z.writeHeader(zmodemFormatHex, zmodemSKIP, [4]byte{})
		auditErr = createErr
		return nil, fmt.Errorf("zmodem: create temporary file: %w", createErr)
	}
	temp = tf
	tempPath = tf.Name()
	emitProgress := func(n int64) {
		if opts.Progress != nil {
			opts.Progress(ZmodemProgress{Direction: ZmodemDownload, FileName: name, Bytes: n, Total: info.size})
		}
	}
	emitProgress(0)

	if werr := z.writeHeader(zmodemFormatHex, zmodemRPOS, zmodemPositionData(0)); werr != nil {
		return nil, werr
	}

	for {
		fh, herr := z.readHeader()
		if herr != nil {
			return nil, herr
		}
		switch fh.typ {
		case zmodemDATA:
			pos := int64(fh.position())
			if pos > bytesWritten {
				_ = z.writeHeader(zmodemFormatHex, zmodemRPOS, zmodemPositionData(uint32(bytesWritten)))
				return nil, fmt.Errorf("%w: ZDATA offset %d beyond received offset %d", ErrZmodemProtocol, pos, bytesWritten)
			}
			if pos < bytesWritten {
				if _, serr := temp.Seek(pos, io.SeekStart); serr != nil {
					return nil, fmt.Errorf("zmodem: seek temporary file: %w", serr)
				}
				if terr := temp.Truncate(pos); terr != nil {
					return nil, fmt.Errorf("zmodem: truncate temporary file: %w", terr)
				}
				bytesWritten = pos
			}
			frameDone := false
			for !frameDone {
				chunk, end, rerr := z.readSubpacket(fh.format, zmodemMaxSubpacketSize)
				if rerr != nil {
					return nil, rerr
				}
				if int64(len(chunk)) > int64(^uint32(0))-bytesWritten {
					return nil, fmt.Errorf("%w: file exceeds the 32-bit ZMODEM offset limit", ErrZmodemProtocol)
				}
				if opts.MaxFileSize > 0 && bytesWritten+int64(len(chunk)) > opts.MaxFileSize {
					return nil, fmt.Errorf("%w: file exceeds the %d byte limit", ErrZmodemProtocol, opts.MaxFileSize)
				}
				if len(chunk) > 0 {
					if _, werr := temp.Write(chunk); werr != nil {
						return nil, fmt.Errorf("zmodem: write temporary file: %w", werr)
					}
					bytesWritten += int64(len(chunk))
					emitProgress(bytesWritten)
				}
				switch end {
				case zmodemZCRCG:
					// Another subpacket follows immediately.
				case zmodemZCRCQ:
					if werr := z.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(uint32(bytesWritten))); werr != nil {
						return nil, werr
					}
				case zmodemZCRCW:
					if werr := z.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(uint32(bytesWritten))); werr != nil {
						return nil, werr
					}
					frameDone = true
				case zmodemZCRCE:
					frameDone = true
				default:
					return nil, fmt.Errorf("%w: unexpected data frame end 0x%02x", ErrZmodemProtocol, end)
				}
			}
		case zmodemEOF:
			eofPos := int64(fh.position())
			if eofPos != bytesWritten {
				if werr := z.writeHeader(zmodemFormatHex, zmodemRPOS, zmodemPositionData(uint32(bytesWritten))); werr != nil {
					return nil, werr
				}
				continue
			}
			if cerr := temp.Close(); cerr != nil {
				return nil, fmt.Errorf("zmodem: close temporary file: %w", cerr)
			}
			if err := z.ctx.Err(); err != nil {
				return nil, err
			}
			commit := commitNewFile
			if existing != nil {
				current, e := os.Lstat(target)
				if e != nil || !os.SameFile(existing, current) || existing.Size() != current.Size() || !existing.ModTime().Equal(current.ModTime()) || existing.Mode() != current.Mode() {
					return nil, fmt.Errorf("zmodem: %q 已发生变化，请重新确认后再传输", name)
				}
				commit = os.Rename
			}
			if rerr := commit(tempPath, target); rerr != nil {
				return nil, fmt.Errorf("zmodem: commit %q: %w", name, rerr)
			}
			committed = true
			if existing == nil {
				_ = os.Remove(tempPath)
			}
			modTime := time.Time{}
			if info.modTime > 0 {
				modTime = time.Unix(info.modTime, 0)
				_ = os.Chtimes(target, modTime, modTime)
			}
			// Invite the sender's next file (or its ZFIN).
			if werr := z.writeHeader(zmodemFormatHex, zmodemRINIT, zmodemReceiveRinitData(opts)); werr != nil {
				state = ZmodemStateCompleted
				rec = &ReceivedFile{Name: name, Path: target, Size: bytesWritten, ModTime: modTime}
				return rec, werr
			}
			state = ZmodemStateCompleted
			rec = &ReceivedFile{Name: name, Path: target, Size: bytesWritten, ModTime: modTime}
			emitProgress(bytesWritten)
			return rec, nil
		case zmodemSKIP:
			state = ZmodemStateSkipped
			return nil, nil
		case zmodemFIN:
			return nil, fmt.Errorf("%w: sender ended the session before ZEOF", ErrZmodemProtocol)
		case zmodemABORT:
			return nil, fmt.Errorf("%w: sender aborted the file", ErrZmodemProtocol)
		case zmodemCAN:
			return nil, ErrZmodemRemoteCancel
		case zmodemNAK:
			if werr := z.writeHeader(zmodemFormatHex, zmodemRPOS, zmodemPositionData(uint32(bytesWritten))); werr != nil {
				return nil, werr
			}
		case zmodemSINIT:
			if _, derr := z.readDataFrame(fh.format, zmodemMaxControlData); derr != nil {
				return nil, derr
			}
			if werr := z.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(1)); werr != nil {
				return nil, werr
			}
		case zmodemSTDERR, zmodemCOMMAND, zmodemFILE:
			if _, derr := z.readDataFrame(fh.format, zmodemMaxControlData); derr != nil {
				return nil, derr
			}
		default:
			// Ignore unexpected control frames while a file is in flight.
		}
	}
}

func zmodemReceiveRinitData(opts ZmodemReceiveOptions) [4]byte {
	flags := byte(zmodemCanFdx | zmodemCanOvIo)
	if !opts.DisableCRC32 {
		flags |= zmodemCanFC32
	}
	buflen := opts.BufferSize
	if buflen < 0 || buflen > 0xffff {
		buflen = zmodemDefaultAdvertisedRx
	}
	return [4]byte{byte(buflen), byte(buflen >> 8), 0, flags}
}

// ReceiveZmodem receives one or more files from a remote sender (sz). It sends
// an initial ZRINIT, answers ZRQINIT with another ZRINIT, accepts ZSINIT and
// ZFILE, requests each file with ZRPOS, acknowledges data with ZACK, and ends
// the session by acknowledging ZFIN and consuming the peer's "OO".
//
// Completed files are returned even when a later error occurs. Destination
// names are sanitized; path traversal is refused with ZSKIP. Files are written
// to a temporary file in the destination directory and committed with
// os.Rename only after the matching ZEOF. Cancellation and failures remove the
// temporary file and send the standard CAN*5, BS*5, NUL sequence.
func ReceiveZmodem(ctx context.Context, rw io.ReadWriter, opts ZmodemReceiveOptions) (files []ReceivedFile, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if rw == nil {
		return nil, errors.New("zmodem: nil read/writer")
	}
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	dirAbs, absErr := filepath.Abs(dir)
	if absErr != nil {
		return nil, fmt.Errorf("zmodem: resolve destination directory: %w", absErr)
	}

	z := newZmodemConn(ctx, rw, opts.Timeout)
	defer z.close()
	defer func() {
		if err != nil {
			z.sendCancel()
		}
	}()

	rinit := zmodemReceiveRinitData(opts)
	if werr := z.writeHeader(zmodemFormatHex, zmodemRINIT, rinit); werr != nil {
		return files, fmt.Errorf("zmodem: send ZRINIT: %w", werr)
	}

	zrqinitCount := 0
	for {
		h, herr := z.readHeader()
		if herr != nil {
			if errors.Is(herr, ErrZmodemTimeout) {
				return files, fmt.Errorf("zmodem: waiting for sender: %w", herr)
			}
			return files, herr
		}
		switch h.typ {
		case zmodemRQINIT:
			if zrqinitCount < 10 {
				zrqinitCount++
				if werr := z.writeHeader(zmodemFormatHex, zmodemRINIT, rinit); werr != nil {
					return files, fmt.Errorf("zmodem: send ZRINIT: %w", werr)
				}
			}
		case zmodemRINIT:
			// Both sides claim receiver; ignore and keep waiting.
		case zmodemSINIT:
			if _, rerr := z.readDataFrame(h.format, zmodemMaxControlData); rerr != nil {
				return files, rerr
			}
			if werr := z.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(1)); werr != nil {
				return files, werr
			}
		case zmodemSTDERR:
			if _, rerr := z.readDataFrame(h.format, zmodemMaxControlData); rerr != nil {
				return files, rerr
			}
		case zmodemCOMMAND:
			if _, rerr := z.readDataFrame(h.format, zmodemMaxControlData); rerr != nil {
				return files, rerr
			}
			// Remote command execution is never performed.
			if werr := z.writeHeader(zmodemFormatHex, zmodemCOMPL, zmodemPositionData(0)); werr != nil {
				return files, werr
			}
		case zmodemFREECNT:
			if werr := z.writeHeader(zmodemFormatHex, zmodemACK, zmodemPositionData(0)); werr != nil {
				return files, werr
			}
		case zmodemCHALLENGE:
			if werr := z.writeHeader(zmodemFormatHex, zmodemACK, h.data); werr != nil {
				return files, werr
			}
		case zmodemFILE:
			rec, rerr := z.receiveFile(h, opts, dirAbs)
			if rec != nil {
				files = append(files, *rec)
			}
			if rerr != nil {
				return files, rerr
			}
		case zmodemFIN:
			// Acknowledge and finish. The sender answers "OO".
			if werr := z.writeHeader(zmodemFormatHex, zmodemFIN, [4]byte{}); werr != nil {
				return files, fmt.Errorf("zmodem: send ZFIN: %w", werr)
			}
			z.consumeOverAndOut()
			return files, nil
		case zmodemCAN:
			return files, ErrZmodemRemoteCancel
		case zmodemABORT:
			return files, fmt.Errorf("%w: sender aborted the batch", ErrZmodemProtocol)
		case zmodemNAK:
			if werr := z.writeHeader(zmodemFormatHex, zmodemRINIT, rinit); werr != nil {
				return files, werr
			}
		case zmodemDATA:
			// Data outside a file: consume it so the stream stays framed.
			if _, rerr := z.readDataFrame(h.format, zmodemMaxSubpacketSize); rerr != nil {
				return files, rerr
			}
		default:
			// ZEOF/ZACK/ZRPOS/ZSKIP and unknown headers are ignored here.
		}
	}
}

// consumeOverAndOut waits briefly for the sender's "OO" after the final ZFIN.
// Missing bytes are not treated as an error; the session is already closed from
// the protocol's point of view.
func (z *zmodemConn) consumeOverAndOut() {
	deadline := time.Now().Add(zmodemFinalWaitTimeout)
	if ctxDeadline, ok := z.ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	sawO := false
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return
		}
		b, err := z.readByteWithin(remaining)
		if err != nil {
			return
		}
		switch b {
		case 'O':
			if sawO {
				return
			}
			sawO = true
		case '\r', '\n', 0x8a, 0x8d, 0:
			// Ignore line endings and padding between ZFIN and "OO".
		default:
			if sawO {
				z.unreadByte(b)
			}
			return
		}
	}
}

// ReaderAt permits retries at ZRPOS without loading the file into memory.
type zmodemResolvedFile struct {
	name    string
	source  io.ReaderAt
	size    int64
	file    *os.File
	modTime time.Time
	mode    os.FileMode
}

func zmodemResolveFile(f ZmodemFile) (zmodemResolvedFile, error) {
	rawName := f.Name
	if rawName == "" {
		if f.Path == "" {
			return zmodemResolvedFile{}, errors.New("zmodem: file has neither Name nor Path")
		}
		rawName = filepath.Base(f.Path)
	}
	name, err := zmodemSanitizeFileName(rawName)
	if err != nil {
		return zmodemResolvedFile{}, err
	}
	rf := zmodemResolvedFile{name: name, source: bytes.NewReader(f.Data), size: int64(len(f.Data)), modTime: f.ModTime, mode: f.Mode}
	if f.Data == nil && f.Path != "" {
		file, e := os.Open(f.Path)
		if e != nil {
			return rf, e
		}
		stat, e := file.Stat()
		if e != nil {
			file.Close()
			return rf, e
		}
		if !stat.Mode().IsRegular() {
			file.Close()
			return rf, errors.New("zmodem: ordinary file required")
		}
		rf.file = file
		rf.source = file
		rf.size = stat.Size()
	}
	if rf.size > int64(^uint32(0)) {
		if rf.file != nil {
			rf.file.Close()
		}
		return rf, fmt.Errorf("zmodem: file %q exceeds the 32-bit ZMODEM size limit", name)
	}
	return rf, nil
}

// SendZmodem sends one or more files to a remote receiver (rz). It announces
// itself with ZRQINIT, waits for ZRINIT, sends ZFILE plus metadata, honors
// ZRPOS (including retransmission offsets), sends stop-and-wait ZDATA frames,
// waits for ZACK after each non-final frame, sends ZEOF, and finishes with
// ZFIN/"OO".
func SendZmodem(ctx context.Context, rw io.ReadWriter, Files []ZmodemFile, opts ZmodemSendOptions) (err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if rw == nil {
		return errors.New("zmodem: nil read/writer")
	}
	if len(Files) == 0 {
		return errors.New("zmodem: no files to send")
	}
	z := newZmodemConn(ctx, rw, opts.Timeout)
	defer z.close()

	nextAudit := 0
	defer func() {
		if err == nil {
			return
		}
		state := ZmodemStateFailed
		if ctx.Err() != nil {
			state = ZmodemStateCanceled
		}
		now := time.Now()
		for ; nextAudit < len(Files); nextAudit++ {
			zmodemEmitAudit(opts.Audit, ZmodemAuditRecord{
				Direction:  ZmodemUpload,
				FileName:   zmodemDisplayName(Files[nextAudit]),
				State:      state,
				Err:        err,
				StartedAt:  now,
				FinishedAt: now,
			})
		}
		z.sendCancel()
	}()

	// Sender handshake: announce with ZRQINIT and await the receiver's ZRINIT.
	if werr := z.writeHeader(zmodemFormatHex, zmodemRQINIT, [4]byte{}); werr != nil {
		return fmt.Errorf("zmodem: send ZRQINIT: %w", werr)
	}
	sentZRQINIT := 1
	crc32Mode := false
	blockSize := opts.BlockSize
	if blockSize <= 0 {
		blockSize = zmodemDefaultBlockSize
	}
	if blockSize > zmodemMaxSubpacketSize {
		blockSize = zmodemMaxSubpacketSize
	}
	ready := false
	for !ready {
		h, herr := z.readHeader()
		if herr != nil {
			if errors.Is(herr, ErrZmodemTimeout) && sentZRQINIT < 4 {
				sentZRQINIT++
				if werr := z.writeHeader(zmodemFormatHex, zmodemRQINIT, [4]byte{}); werr != nil {
					return fmt.Errorf("zmodem: send ZRQINIT: %w", werr)
				}
				continue
			}
			return fmt.Errorf("zmodem: waiting for receiver ZRINIT: %w", herr)
		}
		switch h.typ {
		case zmodemRINIT:
			flags := h.data[3]
			crc32Mode = flags&zmodemCanFC32 != 0
			z.escCtrl = flags&zmodemEscCtl != 0
			remoteBuf := int(h.data[0]) | int(h.data[1])<<8
			if remoteBuf >= 32 && remoteBuf < blockSize {
				blockSize = remoteBuf
			}
			ready = true
		case zmodemCHALLENGE:
			if werr := z.writeHeader(zmodemFormatHex, zmodemACK, h.data); werr != nil {
				return werr
			}
		case zmodemCAN:
			return ErrZmodemRemoteCancel
		case zmodemABORT:
			return fmt.Errorf("%w: receiver aborted the batch", ErrZmodemProtocol)
		case zmodemFIN:
			return fmt.Errorf("%w: receiver ended the session", ErrZmodemProtocol)
		default:
			// Ignore late ZRQINIT/ZACK/ZNAK or unknown headers.
		}
	}

	for i := range Files {
		rf, rerr := zmodemResolveFile(Files[i])
		if rerr != nil {
			zmodemEmitAudit(opts.Audit, ZmodemAuditRecord{
				Direction:  ZmodemUpload,
				FileName:   zmodemDisplayName(Files[i]),
				State:      ZmodemStateFailed,
				Err:        rerr,
				StartedAt:  time.Now(),
				FinishedAt: time.Now(),
			})
			nextAudit = i + 1
			return fmt.Errorf("zmodem: prepare %q: %w", zmodemDisplayName(Files[i]), rerr)
		}
		nextAudit = i + 1
		uerr := z.uploadFile(rf, crc32Mode, blockSize, opts, len(Files)-i)
		if rf.file != nil {
			rf.file.Close()
		}
		if uerr != nil {
			return uerr
		}
	}

	// Say goodbye. A peer that disappears after ZEOF/ZRINIT has all data; like
	// lrzsz, a missing final ZFIN is not treated as a transfer failure.
	if werr := z.writeHeader(zmodemFormatHex, zmodemFIN, [4]byte{}); werr != nil {
		return fmt.Errorf("zmodem: send ZFIN: %w", werr)
	}
	for {
		h, herr := z.readHeaderTimeout(zmodemFinalWaitTimeout)
		if herr != nil {
			if errors.Is(herr, ErrZmodemTimeout) || errors.Is(herr, ErrZmodemRemoteCancel) {
				return nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			return herr
		}
		switch h.typ {
		case zmodemFIN:
			if werr := z.writeRaw([]byte("OO")); werr != nil {
				return fmt.Errorf("zmodem: send OO: %w", werr)
			}
			return nil
		case zmodemCAN, zmodemABORT:
			return nil
		default:
			// Ignore stray RINIT/ZRQINIT frames while waiting for the final ZFIN.
		}
	}
}

func (z *zmodemConn) readHeaderTimeout(timeout time.Duration) (zmodemHeader, error) {
	old := z.timeout
	z.timeout = timeout
	defer func() { z.timeout = old }()
	return z.readHeader()
}

func (z *zmodemConn) uploadFile(rf zmodemResolvedFile, crc32Mode bool, blockSize int, opts ZmodemSendOptions, filesLeft int) (err error) {
	start := time.Now()
	state := ZmodemStateFailed
	auditErr := error(nil)
	sent := int64(0)
	total := rf.size
	emitProgress := func(n int64) {
		if opts.Progress != nil {
			opts.Progress(ZmodemProgress{Direction: ZmodemUpload, FileName: rf.name, Bytes: n, Total: total})
		}
	}
	emitProgress(0)
	defer func() {
		if state == ZmodemStateFailed && z.ctx.Err() != nil {
			state = ZmodemStateCanceled
		}
		if state == ZmodemStateCompleted {
			auditErr = nil
		} else if err != nil {
			auditErr = err
		}
		zmodemEmitAudit(opts.Audit, ZmodemAuditRecord{
			Direction:  ZmodemUpload,
			FileName:   rf.name,
			Bytes:      sent,
			State:      state,
			Err:        auditErr,
			StartedAt:  start,
			FinishedAt: time.Now(),
		})
	}()

	attempts := 0
	for {
		if werr := z.sendZFILE(rf, crc32Mode, opts.Overwrite, filesLeft); werr != nil {
			return werr
		}
		var startPos int64
		hasRpos := false
		resend := false
		// Wait for ZRPOS/ZSKIP. Stale frames (for example the receiver's second
		// ZRINIT caused by our initial ZRQINIT) must not make us resend ZFILE.
		for !hasRpos && !resend {
			h, herr := z.readHeader()
			if herr != nil {
				return herr
			}
			switch h.typ {
			case zmodemRPOS:
				startPos = int64(h.position())
				if startPos > rf.size {
					return fmt.Errorf("%w: ZRPOS %d beyond file size %d", ErrZmodemProtocol, startPos, rf.size)
				}
				hasRpos = true
			case zmodemSKIP:
				state = ZmodemStateSkipped
				return nil
			case zmodemCAN, zmodemABORT, zmodemFIN:
				return zmodemRemoteError(h.typ)
			case zmodemNAK:
				attempts++
				if attempts > zmodemMaxSendAttempts {
					return fmt.Errorf("%w: receiver kept rejecting ZFILE", ErrZmodemProtocol)
				}
				resend = true
			case zmodemRINIT:
				// A repeated/stale receiver init (for example the answer to
				// our initial ZRQINIT) must not make us send a duplicate
				// ZFILE; wait for the response to the offer already sent.
			default:
				// Ignore unexpected frames while waiting for ZRPOS/ZSKIP.
			}
		}
		if resend {
			continue
		}
		for {
			sent = startPos
			emitProgress(startPos)
			if derr := z.sendFileData(rf, startPos, crc32Mode, blockSize, &sent, emitProgress); derr != nil {
				if errors.Is(derr, errZmodemSkipped) {
					state = ZmodemStateSkipped
					return nil
				}
				return derr
			}
			needResend := false
			for {
				ah, aherr := z.readHeader()
				if aherr != nil {
					return aherr
				}
				switch ah.typ {
				case zmodemRINIT:
					state = ZmodemStateCompleted
					return nil
				case zmodemRPOS:
					pos := int64(ah.position())
					if pos > rf.size {
						return fmt.Errorf("%w: ZRPOS %d beyond file size %d", ErrZmodemProtocol, pos, rf.size)
					}
					startPos = pos
					needResend = true
				case zmodemACK:
					// lrzsz repeats ZEOF when it sees a stale ZACK.
					if werr := z.sendZEOF(uint32(rf.size), crc32Mode); werr != nil {
						return werr
					}
				case zmodemNAK:
					if werr := z.sendZEOF(uint32(rf.size), crc32Mode); werr != nil {
						return werr
					}
				case zmodemSKIP:
					state = ZmodemStateSkipped
					return nil
				case zmodemCAN, zmodemABORT, zmodemFIN:
					return zmodemRemoteError(ah.typ)
				default:
					// Ignore unexpected frames while waiting for completion.
				}
				if needResend {
					break
				}
			}
		}
	}
}

func zmodemRemoteError(typ byte) error {
	switch typ {
	case zmodemCAN:
		return ErrZmodemRemoteCancel
	case zmodemABORT:
		return fmt.Errorf("%w: remote aborted", ErrZmodemProtocol)
	case zmodemFIN:
		return fmt.Errorf("%w: remote finished the session unexpectedly", ErrZmodemProtocol)
	default:
		return fmt.Errorf("%w: remote sent frame type %d", ErrZmodemProtocol, typ)
	}
}

func (z *zmodemConn) sendZFILE(rf zmodemResolvedFile, crc32Mode bool, overwrite bool, filesLeft int) error {
	management := byte(0)
	if overwrite {
		management = zmodemZF1ZMClob
	}
	data := [4]byte{0, 0, management, zmodemZCBin}
	if err := z.writeHeader(zmodemBinaryFormat(crc32Mode), zmodemFILE, data); err != nil {
		return err
	}

	info := make([]byte, 0, len(rf.name)+64)
	info = append(info, rf.name...)
	info = append(info, 0)
	info = strconv.AppendInt(info, rf.size, 10)
	info = append(info, ' ')
	mtime := int64(0)
	if !rf.modTime.IsZero() {
		mtime = rf.modTime.Unix()
	}
	info = strconv.AppendInt(info, mtime, 8)
	info = append(info, ' ')
	mode := uint32(0100644)
	if rf.mode != 0 {
		mode = 0100000 | uint32(rf.mode.Perm())
	}
	info = strconv.AppendUint(info, uint64(mode), 8)
	info = append(info, ' ', '0', ' ')
	info = strconv.AppendInt(info, int64(filesLeft), 10)
	info = append(info, ' ', '0')
	return z.sendDataSubpacket(info, zmodemZCRCW, crc32Mode)
}

func (z *zmodemConn) sendZDATA(pos uint32, crc32Mode bool) error {
	return z.writeHeader(zmodemBinaryFormat(crc32Mode), zmodemDATA, zmodemPositionData(pos))
}

func (z *zmodemConn) sendZEOF(pos uint32, crc32Mode bool) error {
	return z.writeHeader(zmodemBinaryFormat(crc32Mode), zmodemEOF, zmodemPositionData(pos))
}

// sendFileData sends data from start to EOF using stop-and-wait frames. Each
// non-final frame holds one ZCRCW subpacket and waits for ZACK; the final frame
// holds one ZCRCE subpacket and is followed immediately by ZEOF. ZRPOS and ZNAK
// cause retransmission from the requested position.
func (z *zmodemConn) sendFileData(rf zmodemResolvedFile, start int64, crc32Mode bool, blockSize int, sent *int64, progress func(int64)) error {
	total := rf.size
	if start < 0 || start > total {
		return fmt.Errorf("%w: start offset %d out of range", ErrZmodemProtocol, start)
	}
	if blockSize <= 0 {
		blockSize = zmodemDefaultBlockSize
	}
	buf := make([]byte, blockSize)
	pos := start
	if total == 0 {
		if err := z.sendZDATA(0, crc32Mode); err != nil {
			return err
		}
		if err := z.sendDataSubpacket(nil, zmodemZCRCE, crc32Mode); err != nil {
			return err
		}
		if sent != nil {
			*sent = 0
		}
		if progress != nil {
			progress(0)
		}
		return z.sendZEOF(0, crc32Mode)
	}
	stalls := 0
	for pos < total {
		end := pos + int64(blockSize)
		if end > total {
			end = total
		}
		final := end == total
		marker := byte(zmodemZCRCW)
		if final {
			marker = zmodemZCRCE
		}
		if err := z.sendZDATA(uint32(pos), crc32Mode); err != nil {
			return err
		}
		chunk := buf[:end-pos]
		if _, err := rf.source.ReadAt(chunk, pos); err != nil {
			return err
		}
		if err := z.sendDataSubpacket(chunk, marker, crc32Mode); err != nil {
			return err
		}
		if sent != nil {
			*sent = end
		}
		if progress != nil {
			progress(end)
		}
		if final {
			pos = end
			break
		}
		nextPos := end
		for {
			h, err := z.readHeader()
			if err != nil {
				return err
			}
			switch h.typ {
			case zmodemACK:
				nextPos = int64(h.position())
			case zmodemRPOS:
				nextPos = int64(h.position())
			case zmodemNAK:
				nextPos = pos
			case zmodemSKIP:
				return errZmodemSkipped
			case zmodemCAN, zmodemABORT, zmodemFIN:
				return zmodemRemoteError(h.typ)
			case zmodemRINIT:
				return fmt.Errorf("%w: receiver sent ZRINIT while data was pending", ErrZmodemProtocol)
			default:
				continue
			}
			break
		}
		if nextPos < 0 || nextPos > total {
			return fmt.Errorf("%w: acknowledgement offset %d out of range", ErrZmodemProtocol, nextPos)
		}
		if nextPos == pos {
			stalls++
			if stalls > zmodemMaxSendAttempts {
				return fmt.Errorf("%w: receiver repeatedly rejected data at offset %d", ErrZmodemProtocol, pos)
			}
		} else {
			stalls = 0
		}
		pos = nextPos
		if sent != nil {
			*sent = pos
		}
	}
	return z.sendZEOF(uint32(total), crc32Mode)
}
