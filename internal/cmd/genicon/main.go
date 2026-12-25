// Command genicon converts assets/opstool.ico into deterministic Windows COFF
// resource objects (.syso) for both amd64 and 386, without any external resource
// compiler. The generated files are linked automatically by `go build` because
// their names carry the GOARCH suffix
// (cmd/opstool/rsrc_windows_amd64.syso, cmd/opstool/rsrc_windows_386.syso).
//
// Usage:
//
//	go run ./internal/cmd/genicon         regenerate both .syso files
//	go run ./internal/cmd/genicon -check  verify disk files match the .ico (read-only)
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const (
	icoSourcePath = "assets/opstool.ico"

	rtIcon      = 3
	rtGroupIcon = 14
	langUS      = 0x0409
	groupIconID = 1

	// Relocation types for the 32-bit section-relative OffsetToData field.
	relAMD64Addr32NB = 0x0003
	relI386Dir32NB   = 0x0007

	resourceSymbol = ".rsrc"
	scnCntInitData = 0x00000040 // IMAGE_SCN_CNT_INITIALIZED_DATA
	scnMemRead     = 0x40000000 // IMAGE_SCN_MEM_READ
)

// Target describes one generated resource object.
type Target struct {
	GOARCH  string
	Machine uint16
	RelType uint16
	OutPath string
}

// Targets lists the two architectures shipped by OpsTool.
var Targets = []Target{
	{GOARCH: "amd64", Machine: 0x8664, RelType: relAMD64Addr32NB, OutPath: "cmd/opstool/rsrc_windows_amd64.syso"},
	{GOARCH: "386", Machine: 0x014c, RelType: relI386Dir32NB, OutPath: "cmd/opstool/rsrc_windows_386.syso"},
}

// IconEntry is one image from an .ico directory.
type IconEntry struct {
	Width      byte
	Height     byte
	ColorCount byte
	Reserved   byte
	Planes     uint16
	BitCount   uint16
	Bytes      uint32
	Offset     uint32
	Data       []byte
}

// IconFile is a parsed .ico file.
type IconFile struct {
	Type    uint16
	Entries []IconEntry
}

// ParseICO parses a standard ICONDIR + ICONDIRENTRY + image payload list.
func ParseICO(data []byte) (*IconFile, error) {
	if len(data) < 6 {
		return nil, errors.New("ico: file too short")
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	typ := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || typ != 1 {
		return nil, fmt.Errorf("ico: bad header reserved=%d type=%d", reserved, typ)
	}
	if count == 0 {
		return nil, errors.New("ico: no images")
	}
	dirEnd := 6 + count*16
	if dirEnd > len(data) {
		return nil, fmt.Errorf("ico: directory exceeds file size (%d)", len(data))
	}
	f := &IconFile{Type: typ, Entries: make([]IconEntry, 0, count)}
	for i := 0; i < count; i++ {
		o := 6 + i*16
		raw := data[o : o+16]
		size := binary.LittleEndian.Uint32(raw[8:12])
		off := binary.LittleEndian.Uint32(raw[12:16])
		if size == 0 || uint64(off)+uint64(size) > uint64(len(data)) {
			return nil, fmt.Errorf("ico: image %d range [%d+%d) outside file (%d)", i, off, size, len(data))
		}
		if int(off) < dirEnd {
			return nil, fmt.Errorf("ico: image %d overlaps directory at offset %d", i, off)
		}
		img := make([]byte, size)
		copy(img, data[off:off+size])
		f.Entries = append(f.Entries, IconEntry{
			Width:      raw[0],
			Height:     raw[1],
			ColorCount: raw[2],
			Reserved:   raw[3],
			Planes:     binary.LittleEndian.Uint16(raw[4:6]),
			BitCount:   binary.LittleEndian.Uint16(raw[6:8]),
			Bytes:      size,
			Offset:     off,
			Data:       img,
		})
	}
	return f, nil
}

// Dimensions returns the pixel size of an entry (0 means 256 in .ico).
func (e IconEntry) Dimensions() (w, h int) {
	w, h = int(e.Width), int(e.Height)
	if w == 0 {
		w = 256
	}
	if h == 0 {
		h = 256
	}
	return w, h
}

// BuildGroupIcon returns a GRPICONDIR payload for RT_GROUP_ICON: a 6-byte
// header followed by one 14-byte GRPICONDIRENTRY per image. Each entry's nID
// is the RT_ICON resource id (1..N) of the matching image.
func BuildGroupIcon(entries []IconEntry) []byte {
	var buf bytes.Buffer
	writeU16(&buf, 0) // reserved
	writeU16(&buf, 1) // type: icon
	writeU16(&buf, uint16(len(entries)))
	for i, e := range entries {
		buf.WriteByte(e.Width)
		buf.WriteByte(e.Height)
		buf.WriteByte(e.ColorCount)
		buf.WriteByte(e.Reserved)
		writeU16(&buf, e.Planes)
		writeU16(&buf, e.BitCount)
		writeU32(&buf, e.Bytes)
		writeU16(&buf, uint16(i+1)) // nID -> RT_ICON id i+1
	}
	return buf.Bytes()
}

// resource holds one leaf resource payload.
type resource struct {
	typeID uint32
	subID  uint32
	langID uint32
	data   []byte
}

// BuildIconResources returns the RT_ICON (ids 1..N) and RT_GROUP_ICON (id 1)
// resources for an ICO, all in language 0x0409.
func BuildIconResources(icon *IconFile) []resource {
	res := make([]resource, 0, len(icon.Entries)+1)
	for i, e := range icon.Entries {
		res = append(res, resource{typeID: rtIcon, subID: uint32(i + 1), langID: langUS, data: e.Data})
	}
	res = append(res, resource{
		typeID: rtGroupIcon,
		subID:  groupIconID,
		langID: langUS,
		data:   BuildGroupIcon(icon.Entries),
	})
	return res
}

// BuildCOFF wraps a built .rsrc payload into a Windows COFF object file with a
// single .rsrc section, one symbol table entry for .rsrc, and one relocation per
// resource data entry (relocating the 32-bit section-relative OffsetToData
// field relative to the .rsrc symbol). TimeDateStamp is 0, so the output is
// byte-for-byte deterministic.
func BuildCOFF(rsrc []byte, target Target) ([]byte, error) {
	const (
		fileHeaderSize   = 20
		sectionHeaderLen = 40
		symbolSize       = 18
		relocSize        = 10
		sectionName      = ".rsrc"
	)

	leafs := DataEntryOffsets(rsrc)
	if len(leafs) == 0 {
		return nil, errors.New("coff: no resource data entries")
	}
	for _, pos := range leafs {
		if int(pos)+4 > len(rsrc) {
			return nil, fmt.Errorf("coff: data entry offset %d outside section (%d)", pos, len(rsrc))
		}
	}

	// RawDataSize is a multiple of 4; data follows the section header. The
	// relocation table follows raw data, the symbol table follows relocations,
	// and the COFF string table follows the symbol table. Every region starts
	// on a 4-byte boundary.
	rawDataSize := uint32(align4(uint32(len(rsrc))))
	rawDataPtr := align4(fileHeaderSize + sectionHeaderLen)
	relocPtr := rawDataPtr + rawDataSize
	relocBytes := align4(uint32(len(leafs) * relocSize))
	symPtr := relocPtr + relocBytes
	strPtr := symPtr + symbolSize

	stringTable := make([]byte, 4+len(sectionName)+1)
	binary.LittleEndian.PutUint32(stringTable, uint32(len(stringTable)))
	copy(stringTable[4:], sectionName)

	out := make([]byte, strPtr+uint32(len(stringTable)))

	// IMAGE_FILE_HEADER.
	binary.LittleEndian.PutUint16(out[0:2], target.Machine)
	binary.LittleEndian.PutUint16(out[2:4], 1) // NumberOfSections
	binary.LittleEndian.PutUint32(out[4:8], 0) // TimeDateStamp (deterministic)
	binary.LittleEndian.PutUint32(out[8:12], symPtr)
	binary.LittleEndian.PutUint32(out[12:16], 1) // NumberOfSymbols
	binary.LittleEndian.PutUint16(out[16:18], 0) // SizeOfOptionalHeader
	binary.LittleEndian.PutUint16(out[18:20], 0) // Characteristics

	// IMAGE_SECTION_HEADER for .rsrc.
	sh := out[fileHeaderSize : fileHeaderSize+sectionHeaderLen]
	copy(sh[0:8], sectionName)
	binary.LittleEndian.PutUint32(sh[8:12], 0)            // VirtualSize
	binary.LittleEndian.PutUint32(sh[12:16], 0)           // VirtualAddress
	binary.LittleEndian.PutUint32(sh[16:20], rawDataSize) // SizeOfRawData
	binary.LittleEndian.PutUint32(sh[20:24], rawDataPtr)  // PointerToRawData
	binary.LittleEndian.PutUint32(sh[24:28], relocPtr)    // PointerToRelocations
	binary.LittleEndian.PutUint32(sh[28:32], 0)           // PointerToLinenumbers
	binary.LittleEndian.PutUint16(sh[32:34], uint16(len(leafs)))
	binary.LittleEndian.PutUint16(sh[34:36], 0) // NumberOfLinenumbers
	binary.LittleEndian.PutUint32(sh[36:40], scnCntInitData|scnMemRead)

	// Section contents (zero padded to rawDataSize).
	copy(out[rawDataPtr:rawDataPtr+uint32(len(rsrc))], rsrc)

	// Relocations: ADDR32NB on amd64, DIR32NB on 386, targeting symbol 0 (.rsrc).
	relPos := relocPtr
	for _, pos := range leafs {
		binary.LittleEndian.PutUint32(out[relPos:relPos+4], pos) // VirtualAddress inside .rsrc
		binary.LittleEndian.PutUint32(out[relPos+4:relPos+8], 0) // SymbolTableIndex (.rsrc)
		binary.LittleEndian.PutUint16(out[relPos+8:relPos+10], target.RelType)
		relPos += relocSize
	}

	// Symbol table: one static symbol for the .rsrc section symbol (index 0).
	sym := out[symPtr : symPtr+symbolSize]
	copy(sym[0:8], sectionName)
	binary.LittleEndian.PutUint32(sym[8:12], 0)  // Value
	binary.LittleEndian.PutUint16(sym[12:14], 1) // SectionNumber (1-based)
	binary.LittleEndian.PutUint16(sym[14:16], 0) // Type
	sym[16] = 3                                  // IMAGE_SYM_CLASS_STATIC
	sym[17] = 0                                  // NumberOfAuxSymbols

	copy(out[strPtr:], stringTable)
	return out, nil
}

// BuildRSRC lays out a complete .rsrc section: the three-level resource
// directory tree (type -> id -> language), the IMAGE_RESOURCE_DATA_ENTRY
// records, and the payloads aligned to 4 bytes. Offsets in directory entries
// and data entries are section-relative.
func BuildRSRC(resources []resource) []byte {
	type groupKey struct {
		typ, id, lang uint32
	}
	groups := make(map[groupKey][]byte, len(resources))
	for _, r := range resources {
		groups[groupKey{r.typeID, r.subID, r.langID}] = r.data
	}
	keys := make([]groupKey, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.typ != b.typ {
			return a.typ < b.typ
		}
		if a.id != b.id {
			return a.id < b.id
		}
		return a.lang < b.lang
	})

	type typeNode struct {
		id   uint32
		ids  []uint32
		addr uint32
	}
	type idNode struct {
		typ, id uint32
		langs   []uint32
		addr    uint32
	}
	var types []*typeNode
	var ids []*idNode
	typeByID := map[uint32]*typeNode{}
	idByKey := map[[2]uint32]*idNode{}
	for _, k := range keys {
		tn := typeByID[k.typ]
		if tn == nil {
			tn = &typeNode{id: k.typ}
			typeByID[k.typ] = tn
			types = append(types, tn)
		}
		tn.ids = append(tn.ids, k.id)
		ik := [2]uint32{k.typ, k.id}
		in := idByKey[ik]
		if in == nil {
			in = &idNode{typ: k.typ, id: k.id}
			idByKey[ik] = in
			ids = append(ids, in)
		}
		in.langs = append(in.langs, k.lang)
	}

	// Directory nodes: 16-byte header + 8 bytes per entry.
	const dirEntrySize = 8
	const dataEntrySize = 16

	// Directory layout: root (type), type (id), id (lang leaf).
	// Offsets below are section-relative.
	off := uint32(0)
	rootAddr := off
	off += 16 + uint32(len(types))*dirEntrySize
	for _, tn := range types {
		tn.addr = off
		off += 16 + uint32(len(tn.ids))*dirEntrySize
	}
	for _, in := range ids {
		in.addr = off
		off += 16 + uint32(len(in.langs))*dirEntrySize
	}
	dataEntryAddr := map[groupKey]uint32{}
	for _, k := range keys {
		dataEntryAddr[k] = off
		off += dataEntrySize
	}
	payload := map[groupKey]uint32{}
	for _, k := range keys {
		off = align4(off)
		payload[k] = off
		off += uint32(len(groups[k]))
	}

	out := make([]byte, off)
	writeHeader := func(at uint32, count int) {
		// Characteristics=0, TimeDateStamp=0, Major/MinorVersion=0,
		// NumberOfNamedEntries=0, NumberOfIdEntries=count.
		binary.LittleEndian.PutUint16(out[at+14:at+16], uint16(count))
	}
	writeEntry := func(at uint32, id, target uint32, isDir bool) {
		binary.LittleEndian.PutUint32(out[at:at+4], id)
		if isDir {
			target |= 0x80000000
		}
		binary.LittleEndian.PutUint32(out[at+4:at+8], target)
	}

	writeHeader(rootAddr, len(types))
	for i, tn := range types {
		writeEntry(rootAddr+16+uint32(i)*dirEntrySize, tn.id, tn.addr, true)
	}
	for _, tn := range types {
		writeHeader(tn.addr, len(tn.ids))
		for i, id := range tn.ids {
			in := idByKey[[2]uint32{tn.id, id}]
			writeEntry(tn.addr+16+uint32(i)*dirEntrySize, id, in.addr, true)
		}
	}
	// Id directories -> language entries pointing directly at data entries.
	// (Three levels: root -> type -> id. The id directory's entry is the
	// language id; its OffsetToData has the high bit clear and points at an
	// IMAGE_RESOURCE_DATA_ENTRY.)
	for _, in := range ids {
		writeHeader(in.addr, len(in.langs))
		p := in.addr + 16
		for _, lg := range in.langs {
			writeEntry(p, lg, dataEntryAddr[groupKey{in.typ, in.id, lg}], false)
			p += dirEntrySize
		}
	}
	for _, k := range keys {
		de := dataEntryAddr[k]
		binary.LittleEndian.PutUint32(out[de:de+4], payload[k]) // OffsetToData (section-relative)
		binary.LittleEndian.PutUint32(out[de+4:de+8], uint32(len(groups[k])))
		copy(out[payload[k]:], groups[k])
	}
	return out
}

// DataEntryOffsets walks the resource directory tree and returns the
// section-relative offsets of every IMAGE_RESOURCE_DATA_ENTRY.OffsetToData
// field, in ascending order.
func DataEntryOffsets(rsrc []byte) []uint32 {
	var out []uint32
	var walkDir func(off uint32, depth int)
	walkDir = func(off uint32, depth int) {
		if int(off)+16 > len(rsrc) {
			return
		}
		n := int(binary.LittleEndian.Uint16(rsrc[off+12:off+14])) + int(binary.LittleEndian.Uint16(rsrc[off+14:off+16]))
		for i := 0; i < n; i++ {
			e := off + 16 + uint32(i)*8
			if int(e)+8 > len(rsrc) {
				return
			}
			rel := binary.LittleEndian.Uint32(rsrc[e+4 : e+8])
			isDir := rel&0x80000000 != 0
			child := rel & 0x7fffffff
			if isDir {
				walkDir(child, depth+1)
			} else {
				out = append(out, child)
			}
		}
	}
	walkDir(0, 0)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func align4(v uint32) uint32 { return (v + 3) &^ 3 }

func writeU16(b *bytes.Buffer, v uint16) {
	var t [2]byte
	binary.LittleEndian.PutUint16(t[:], v)
	b.Write(t[:])
}

func writeU32(b *bytes.Buffer, v uint32) {
	var t [4]byte
	binary.LittleEndian.PutUint32(t[:], v)
	b.Write(t[:])
}

// Generate builds the .syso bytes for one target from raw .ico bytes.
func Generate(icoBytes []byte, target Target) ([]byte, error) {
	icon, err := ParseICO(icoBytes)
	if err != nil {
		return nil, err
	}
	rsrc := BuildRSRC(BuildIconResources(icon))
	return BuildCOFF(rsrc, target)
}

// GenerateAll builds both architecture objects from the repository icon.
func GenerateAll(root string) (map[string][]byte, error) {
	icoBytes, err := os.ReadFile(filepath.Join(root, icoSourcePath))
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(Targets))
	for _, t := range Targets {
		obj, err := Generate(icoBytes, t)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.GOARCH, err)
		}
		out[t.OutPath] = obj
	}
	return out, nil
}

func main() {
	check := flag.Bool("check", false, "verify disk .syso files match assets/opstool.ico without writing")
	flag.Parse()
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	generated, err := GenerateAll(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *check {
		var bad []string
		for _, t := range Targets {
			disk, err := os.ReadFile(filepath.Join(root, t.OutPath))
			if err != nil {
				bad = append(bad, fmt.Sprintf("%s (%v)", t.OutPath, err))
				continue
			}
			if !bytes.Equal(disk, generated[t.OutPath]) {
				bad = append(bad, t.OutPath)
			}
		}
		if len(bad) > 0 {
			for _, b := range bad {
				fmt.Fprintf(os.Stderr, "genicon: out of date or missing: %s\n", b)
			}
			fmt.Fprintln(os.Stderr, "请先执行 go run ./internal/cmd/genicon 更新图标资源")
			os.Exit(1)
		}
		fmt.Println("genicon: both .syso objects match assets/opstool.ico")
		return
	}
	for _, t := range Targets {
		path := filepath.Join(root, t.OutPath)
		if err := os.WriteFile(path, generated[t.OutPath], 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("genicon: wrote %s (%d bytes)\n", t.OutPath, len(generated[t.OutPath]))
	}
}
