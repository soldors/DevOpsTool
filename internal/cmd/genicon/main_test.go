package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// repoRoot resolves the module root from this test package directory.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func readICO(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), icoSourcePath))
	if err != nil {
		t.Fatalf("read %s: %v", icoSourcePath, err)
	}
	return data
}

func TestParseICOCoversAllSizes(t *testing.T) {
	icon, err := ParseICO(readICO(t))
	if err != nil {
		t.Fatalf("ParseICO: %v", err)
	}
	if icon.Type != 1 {
		t.Fatalf("ico type=%d want 1", icon.Type)
	}
	want := map[int]bool{16: false, 24: false, 32: false, 48: false, 64: false, 128: false, 256: false}
	if len(icon.Entries) < 7 {
		t.Fatalf("entries=%d want >= 7", len(icon.Entries))
	}
	for _, e := range icon.Entries {
		w, h := e.Dimensions()
		if w != h {
			t.Fatalf("non-square entry %dx%d", w, h)
		}
		if len(e.Data) == 0 || int(e.Bytes) != len(e.Data) {
			t.Fatalf("entry %dx%d payload len=%d declared=%d", w, h, len(e.Data), e.Bytes)
		}
		if _, ok := want[w]; ok {
			want[w] = true
		}
	}
	for size, seen := range want {
		if !seen {
			t.Errorf("missing icon size %d", size)
		}
	}
}

func TestGroupIconEntriesPointToResources(t *testing.T) {
	icon, err := ParseICO(readICO(t))
	if err != nil {
		t.Fatalf("ParseICO: %v", err)
	}
	group := BuildGroupIcon(icon.Entries)
	if len(group) != 6+len(icon.Entries)*14 {
		t.Fatalf("group len=%d want %d", len(group), 6+len(icon.Entries)*14)
	}
	if got := binary.LittleEndian.Uint16(group[4:6]); int(got) != len(icon.Entries) {
		t.Fatalf("group count=%d want %d", got, len(icon.Entries))
	}
	for i := 0; i < len(icon.Entries); i++ {
		e := group[6+i*14:]
		id := binary.LittleEndian.Uint16(e[12:14])
		if id != uint16(i+1) {
			t.Fatalf("entry %d nID=%d want %d", i, id, i+1)
		}
		if got := binary.LittleEndian.Uint32(e[8:12]); got != icon.Entries[i].Bytes {
			t.Fatalf("entry %d bytes=%d want %d", i, got, icon.Entries[i].Bytes)
		}
	}
}

func TestGeneratedCOFFHeadersAndRelocations(t *testing.T) {
	ico := readICO(t)
	icon, err := ParseICO(ico)
	if err != nil {
		t.Fatalf("ParseICO: %v", err)
	}
	for _, target := range Targets {
		t.Run(target.GOARCH, func(t *testing.T) {
			obj, err := Generate(ico, target)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			// IMAGE_FILE_HEADER
			if m := binary.LittleEndian.Uint16(obj[0:2]); m != target.Machine {
				t.Fatalf("Machine=%#x want %#x", m, target.Machine)
			}
			if n := binary.LittleEndian.Uint16(obj[2:4]); n != 1 {
				t.Fatalf("NumberOfSections=%d want 1", n)
			}
			if ts := binary.LittleEndian.Uint32(obj[4:8]); ts != 0 {
				t.Fatalf("TimeDateStamp=%d want 0 (deterministic)", ts)
			}
			symPtr := binary.LittleEndian.Uint32(obj[8:12])
			numSyms := binary.LittleEndian.Uint32(obj[12:16])
			if numSyms != 1 {
				t.Fatalf("NumberOfSymbols=%d want 1", numSyms)
			}
			sh := obj[20:60]
			if name := string(bytes.TrimRight(sh[0:8], "\x00")); name != ".rsrc" {
				t.Fatalf("section name=%q want .rsrc", name)
			}
			dataSize := binary.LittleEndian.Uint32(sh[16:20])
			relocPtr := binary.LittleEndian.Uint32(sh[24:28])
			relocCount := binary.LittleEndian.Uint16(sh[32:34])
			wantRelocs := uint16(len(icon.Entries) + 1) // N RT_ICON + 1 RT_GROUP_ICON
			if relocCount != wantRelocs {
				t.Fatalf("NumberOfRelocations=%d want %d", relocCount, wantRelocs)
			}
			if dataSize == 0 {
				t.Fatal("empty .rsrc section")
			}
			// Symbol table references the .rsrc section.
			if sym := obj[symPtr : symPtr+18]; string(bytes.TrimRight(sym[0:8], "\x00")) != ".rsrc" || binary.LittleEndian.Uint16(sym[12:14]) != 1 {
				t.Fatalf("bad .rsrc symbol: % x", sym)
			}
			// Every relocation targets symbol 0 with the architecture-specific type.
			for i := uint16(0); i < relocCount; i++ {
				off := relocPtr + uint32(i)*10
				va := binary.LittleEndian.Uint32(obj[off : off+4])
				sym := binary.LittleEndian.Uint32(obj[off+4 : off+8])
				typ := binary.LittleEndian.Uint16(obj[off+8 : off+10])
				if typ != target.RelType {
					t.Fatalf("reloc %d type=%#x want %#x", i, typ, target.RelType)
				}
				if sym != 0 {
					t.Fatalf("reloc %d symbol index=%d want 0", i, sym)
				}
				if va+4 > dataSize {
					t.Fatalf("reloc %d VA=%d outside .rsrc size %d", i, va, dataSize)
				}
			}
			// Consecutive generation must be byte-identical.
			again, err := Generate(ico, target)
			if err != nil {
				t.Fatalf("second Generate: %v", err)
			}
			if !bytes.Equal(obj, again) {
				t.Fatalf("%s output is not deterministic", target.GOARCH)
			}
		})
	}
}

func TestCommittedSysoMatchesIcon(t *testing.T) {
	root := repoRoot(t)
	generated, err := GenerateAll(root)
	if err != nil {
		t.Fatalf("GenerateAll: %v", err)
	}
	for _, target := range Targets {
		disk, err := os.ReadFile(filepath.Join(root, target.OutPath))
		if err != nil {
			t.Fatalf("read %s: %v", target.OutPath, err)
		}
		if !bytes.Equal(disk, generated[target.OutPath]) {
			t.Fatalf("%s is stale; run go run ./internal/cmd/genicon", target.OutPath)
		}
		if len(disk) == 0 {
			t.Fatalf("%s is empty", target.OutPath)
		}
	}
}
