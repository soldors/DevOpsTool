package datatransfer

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strings"
)

// xlsxSharedStringDiskLimit 限制共享字符串落到临时文件的总文本量（字节）。
// 内存只保留每个字符串的偏移/长度和一个小 LRU，不随字符串总量增长。
const (
	xlsxSharedStringDiskLimit = 1 << 30
	xlsxSharedStringXMLStream = 1 << 30
	xlsxSharedCacheEntries    = 128
)

// xlsxSharedStrings 是磁盘索引 + 有限缓存的共享字符串表。
type xlsxSharedStrings struct {
	file    *os.File
	offsets []int64
	lengths []int32
	cache   map[int]string
	order   []int
}

// openXLSXSharedStrings 解压 sharedStrings.xml 一次，把每个 <si> 的文本写入
// 临时文件并记录偏移；返回值在 Close 时删除临时文件。
func openXLSXSharedStrings(zr *zip.Reader) (*xlsxSharedStrings, error) {
	var entry *zip.File
	for _, f := range zr.File {
		if f.Name == "xl/sharedStrings.xml" {
			entry = f
			break
		}
	}
	if entry == nil {
		return nil, nil
	}
	if entry.UncompressedSize64 > uint64(xlsxSharedStringXMLStream) {
		return nil, fmt.Errorf("XLSX 共享字符串 XML 超出预算")
	}
	rc, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	tmp, err := os.CreateTemp("", "opstool-xlsx-shared-*")
	if err != nil {
		return nil, err
	}
	table := &xlsxSharedStrings{file: tmp, cache: make(map[int]string, xlsxSharedCacheEntries)}
	cleanup := func() {
		table.Close()
	}
	limited := &xlsxBudgetReader{reader: rc, remaining: xlsxSharedStringXMLStream}
	dec := xml.NewDecoder(bufio.NewReaderSize(limited, 64*1024))
	var current strings.Builder
	var total int64
	inItem, inText, inPhonetic := false, false, false
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return table, nil
		}
		if err != nil {
			cleanup()
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "si":
				current.Reset()
				inItem, inText, inPhonetic = true, false, false
			case "rPh":
				inPhonetic = true
			case "t":
				inText = true
			}
		case xml.CharData:
			if inItem && inText && !inPhonetic {
				if total+int64(len(value)) > xlsxSharedStringDiskLimit {
					cleanup()
					return nil, fmt.Errorf("XLSX 共享字符串超出磁盘预算")
				}
				current.Write(value)
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t":
				inText = false
			case "rPh":
				inPhonetic = false
			case "si":
				if len(table.offsets) >= xlsxMaxSharedStringCount {
					cleanup()
					return nil, fmt.Errorf("XLSX 共享字符串数量超出预算")
				}
				data := []byte(current.String())
				if _, err := tmp.WriteAt(data, total); err != nil {
					cleanup()
					return nil, err
				}
				table.offsets = append(table.offsets, total)
				table.lengths = append(table.lengths, int32(len(data)))
				total += int64(len(data))
				inItem = false
			}
		}
	}
}

// Get 按共享字符串索引读取；命中有限缓存时不再访问磁盘。
func (t *xlsxSharedStrings) Get(index int) (string, error) {
	if index < 0 || index >= len(t.offsets) {
		return "", fmt.Errorf("XLSX 共享字符串索引无效")
	}
	if value, ok := t.cache[index]; ok {
		return value, nil
	}
	size := int(t.lengths[index])
	data := make([]byte, size)
	if size > 0 {
		if _, err := t.file.ReadAt(data, t.offsets[index]); err != nil {
			return "", err
		}
	}
	value := string(data)
	if len(t.order) >= xlsxSharedCacheEntries {
		delete(t.cache, t.order[0])
		t.order = t.order[1:]
	}
	t.cache[index] = value
	t.order = append(t.order, index)
	return value, nil
}

// Close 关闭并删除临时文件；重复调用安全。
func (t *xlsxSharedStrings) Close() error {
	if t == nil || t.file == nil {
		return nil
	}
	name := t.file.Name()
	err := t.file.Close()
	t.file = nil
	if removeErr := os.Remove(name); err == nil {
		err = removeErr
	}
	return err
}
