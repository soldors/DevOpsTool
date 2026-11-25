package export

import (
	"bytes"
	"reflect"
	"testing"

	"opstool/internal/core"
)

func TestV33C3506FileProtocol(t *testing.T) {
	t.Run("C3506", func(t *testing.T) {
		data, outcome := c8Export(t, "bom", snap([][]string{{"中文"}}, core.Column{Name: "值"}), nil, true)
		if !bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) || bytes.Count(data, []byte{0xef, 0xbb, 0xbf}) != 1 {
			t.Fatalf("BOM bytes = %x", data)
		}
		v33AssertRecords(t, data, [][]string{{"值"}, {"中文"}})
		v33AssertOutcome(t, outcome, 1, len(data))
	})
	t.Run("C3507", func(t *testing.T) {
		data, outcome := c8Export(t, "crlf", snap([][]string{{"a"}, {"b"}}, core.Column{Name: "value"}), nil, true)
		want := append([]byte{0xef, 0xbb, 0xbf}, []byte("value\r\na\r\nb\r\n")...)
		if !bytes.Equal(data, want) {
			t.Fatalf("CRLF bytes = %q, want %q", data, want)
		}
		v33AssertRecords(t, data, [][]string{{"value"}, {"a"}, {"b"}})
		v33AssertOutcome(t, outcome, 2, len(data))
	})
	t.Run("C3508", func(t *testing.T) {
		data, outcome := c8Export(t, "multiline", snap([][]string{{"first\r\nsecond", "bare\nline"}}, core.Column{Name: "multi"}, core.Column{Name: "bare"}), nil, true)
		if !bytes.Contains(data, []byte("\"first\r\nsecond\"")) || !bytes.Contains(data, []byte("\"bare\nline\"")) {
			t.Fatalf("multiline quoting bytes = %q", data)
		}
		v33AssertRecords(t, data, [][]string{{"multi", "bare"}, {"first\nsecond", "bare\nline"}})
		v33AssertOutcome(t, outcome, 1, len(data))
	})
	t.Run("C3509", func(t *testing.T) {
		data, outcome := c8Export(t, "quotes", snap([][]string{{"a,b", "say \"hi\""}}, core.Column{Name: "comma"}, core.Column{Name: "quote\"head"}), nil, true)
		want := append([]byte{0xef, 0xbb, 0xbf}, []byte("comma,\"quote\"\"head\"\r\n\"a,b\",\"say \"\"hi\"\"\"\r\n")...)
		if !bytes.Equal(data, want) {
			t.Fatalf("quote bytes = %q, want %q", data, want)
		}
		v33AssertRecords(t, data, [][]string{{"comma", "quote\"head"}, {"a,b", "say \"hi\""}})
		v33AssertOutcome(t, outcome, 1, len(data))
	})
	t.Run("C3510", func(t *testing.T) {
		inputs := []string{"=1+1", "+SUM(A1:A2)", "@cmd", "\tstart", "\rstart", "\nstart", "-9007199254740993", "-1e1000"}
		rows := make([][]string, 1)
		columns := make([]core.Column, len(inputs))
		for i, value := range inputs {
			rows[0] = append(rows[0], value)
			columns[i] = core.Column{Name: value}
		}
		snapshot := snap(rows, columns...)
		before := append([]string(nil), inputs...)
		data, outcome := c8Export(t, "formula", snapshot, nil, true)
		v33AssertRecords(t, data, [][]string{
			{"'=1+1", "'+SUM(A1:A2)", "'@cmd", "'\tstart", "'\rstart", "'\nstart", "-9007199254740993", "-1e1000"},
			{"'=1+1", "'+SUM(A1:A2)", "'@cmd", "'\tstart", "'\rstart", "'\nstart", "-9007199254740993", "-1e1000"},
		})
		if !reflect.DeepEqual(inputs, before) {
			t.Fatalf("formula source changed: %v", inputs)
		}
		for i, value := range inputs {
			if snapshot.Rows[0][i].Text != value || snapshot.Columns[i].Name != value {
				t.Fatalf("formula snapshot changed at %d: %+v %+v", i, snapshot.Rows[0][i], snapshot.Columns[i])
			}
		}
		v33AssertOutcome(t, outcome, 1, len(data))
	})
}
