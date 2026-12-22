package tnsnet

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"strings"
	"unicode/utf16"

	"opstool/internal/adapters/tracer"
)

type bindOccurrence struct {
	name string
	out  bool
}

type decodedBind struct {
	typ   string
	value string
	ok    bool
}

// extractTTCBindParameters maps unique named binds to structured tracer.Param
// values. Any value not unambiguously decoded stays explicit rather than
// presenting arbitrary TTC bytes as a parameter value.
func extractTTCBindParameters(sql string, payload []byte) []tracer.Param {
	occurrences := uniqueBindOccurrences(scanBindOccurrences(sql))
	if len(occurrences) == 0 {
		return nil
	}
	area := locateTTCBindArea(payload, sql)
	if len(area) == 0 {
		area = payload
	}
	outNames := make(map[string]bool)
	for _, occurrence := range occurrences {
		if occurrence.out {
			outNames[strings.ToUpper(occurrence.name)] = true
		}
	}
	// PL/SQL procedure calls commonly pass an OUT ref cursor as the last
	// positional argument without the ":name :=" syntax.
	if isProcedureCall(sql) {
		last := occurrences[len(occurrences)-1]
		outNames[strings.ToUpper(last.name)] = true
	}
	inputCount := 0
	for _, occurrence := range occurrences {
		if !outNames[strings.ToUpper(occurrence.name)] {
			inputCount++
		}
	}
	values := parseTTCBindRecords(area, inputCount)
	params := make([]tracer.Param, 0, len(occurrences))
	inputIndex := 0
	for _, occurrence := range occurrences {
		param := tracer.Param{Name: ":" + occurrence.name}
		if outNames[strings.ToUpper(occurrence.name)] {
			param.Type = "OUT"
			param.Value = "<OUT参数，服务端返回值未解析>"
		} else {
			param.Type, param.Value = "BIND", "<未解析>"
			if inputIndex < len(values) && values[inputIndex].ok {
				param.Type, param.Value = values[inputIndex].typ, values[inputIndex].value
			}
			inputIndex++
		}
		params = append(params, param)
	}
	return params
}

// extractBindParameters is the narrow explicit envelope form (BE16 length
// followed by one value per unique bind), kept for direct callers/tests.
func extractBindParameters(sql string, bindArea []byte) []tracer.Param {
	occurrences := uniqueBindOccurrences(scanBindOccurrences(sql))
	if len(occurrences) == 0 {
		return nil
	}
	values := parseTTCBindValues(bindArea, len(occurrences))
	params := make([]tracer.Param, 0, len(occurrences))
	for i, occurrence := range occurrences {
		param := tracer.Param{Name: ":" + occurrence.name, Type: "BIND", Value: "<未解析>"}
		if occurrence.out {
			param.Type, param.Value = "OUT", "<OUT参数，服务端返回值未解析>"
		} else if i < len(values) && values[i].ok {
			param.Type, param.Value = values[i].typ, values[i].value
		}
		params = append(params, param)
	}
	return params
}

func uniqueBindOccurrences(in []bindOccurrence) []bindOccurrence {
	seen := make(map[string]struct{}, len(in))
	out := make([]bindOccurrence, 0, len(in))
	for _, occurrence := range in {
		key := strings.ToUpper(occurrence.name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, occurrence)
	}
	return out
}

func isProcedureCall(sql string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(sql))
	return strings.HasPrefix(trimmed, "begin ") && strings.Contains(trimmed, "(") && strings.HasSuffix(strings.TrimSpace(trimmed), "end;")
}

// scanBindOccurrences ignores single-quoted literals, quoted identifiers,
// line comments and block comments (e.g. 'HH24:mi:ss' is not a bind).
func scanBindOccurrences(sql string) []bindOccurrence {
	var out []bindOccurrence
	intoList := false
	for i := 0; i < len(sql); {
		switch {
		case sql[i] == '\'':
			i++
			for i < len(sql) {
				if sql[i] == '\'' {
					if i+1 < len(sql) && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case sql[i] == '"':
			i++
			for i < len(sql) {
				if sql[i] == '"' {
					if i+1 < len(sql) && sql[i+1] == '"' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case sql[i] == '-' && i+1 < len(sql) && sql[i+1] == '-':
			i += 2
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		case sql[i] == '/' && i+1 < len(sql) && sql[i+1] == '*':
			i += 2
			for i+1 < len(sql) && !(sql[i] == '*' && sql[i+1] == '/') {
				i++
			}
			if i+1 < len(sql) {
				i += 2
			}
		case sql[i] == ':' && i+1 < len(sql) && isBindStart(sql[i+1]):
			start := i + 1
			i = start + 1
			for i < len(sql) && isBindPart(sql[i]) {
				i++
			}
			name := sql[start:i]
			j := i
			for j < len(sql) && (sql[j] == ' ' || sql[j] == '\t' || sql[j] == '\r' || sql[j] == '\n') {
				j++
			}
			out = append(out, bindOccurrence{name: name, out: intoList || (j+1 < len(sql) && sql[j] == ':' && sql[j+1] == '=')})
		default:
			if isBindStart(sql[i]) {
				start := i
				i++
				for i < len(sql) && isBindPart(sql[i]) {
					i++
				}
				switch strings.ToUpper(sql[start:i]) {
				case "INTO":
					intoList = true
				case "FROM", "WHERE", "VALUES", "RETURNING", "SET", "END":
					intoList = false
				}
			} else {
				if intoList && (sql[i] == ';' || sql[i] == '\n') {
					intoList = false
				}
				i++
			}
		}
	}
	return out
}

func isBindStart(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
}

func isBindPart(c byte) bool {
	return isBindStart(c) || (c >= '0' && c <= '9') || c == '$' || c == '#' || c == '_'
}

func parseTTCBindValues(payload []byte, count int) []decodedBind {
	if count <= 0 || len(payload) < 2 {
		return nil
	}
	values := make([]decodedBind, 0, count)
	for len(values) < count && len(payload) >= 2 {
		length := int(binary.BigEndian.Uint16(payload[:2]))
		payload = payload[2:]
		if length == 0 {
			values = append(values, decodedBind{typ: "NULL", value: "NULL", ok: true})
			continue
		}
		if length > 4096 || length > len(payload) {
			return nil
		}
		value, typ, ok := decodeBindValue(payload[:length])
		payload = payload[length:]
		if !ok {
			return nil
		}
		values = append(values, decodedBind{typ: typ, value: value, ok: true})
	}
	return values
}

func locateTTCBindArea(payload []byte, sql string) []byte {
	trimmed := strings.TrimSpace(sql)
	if trimmed == "" {
		return nil
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return nil
	}
	keyword := strings.ToUpper(fields[0])
	for i := 0; i+len(keyword) <= len(payload); i++ {
		if !strings.EqualFold(string(payload[i:i+len(keyword)]), keyword) {
			continue
		}
		end := i + len(keyword)
		for end < len(payload) {
			if payload[end] == 0 {
				return payload[end+1:]
			}
			if payload[end] < 0x20 && payload[end] != '\r' && payload[end] != '\n' && payload[end] != '\t' {
				break
			}
			end++
		}
		return payload[end:]
	}
	for i := 0; i+len(keyword)*2 <= len(payload); i++ {
		matched := true
		for j := range keyword {
			if payload[i+j*2] != keyword[j] || payload[i+j*2+1] != 0 {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		for end := i; end+1 < len(payload); end += 2 {
			if payload[end] == 0 && payload[end+1] == 0 {
				return payload[end+2:]
			}
		}
	}
	return nil
}

// parseTTCBindRecords decodes the HIS6 TTC bind records after the stable
// prefix 54 03 01 00 00 00 00. Type 07 is length-prefixed text; 06 is
// printable text terminated by a TTC control byte; 01 is metadata/OUT.
func parseTTCBindRecords(area []byte, count int) []decodedBind {
	if count <= 0 {
		return nil
	}
	marker := []byte{0x54, 0x03, 0x01, 0x00, 0x00, 0x00, 0x00}
	values := make([]decodedBind, 0, count)
	searchFrom := 0
	for len(values) < count {
		if searchFrom > len(area) {
			break
		}
		markerAt := bytes.Index(area[searchFrom:], marker)
		if markerAt < 0 {
			break
		}
		markerAt += searchFrom
		bodyStart := markerAt + len(marker)
		nextMarker := bytes.Index(area[bodyStart:], marker)
		bodyEnd := len(area)
		if nextMarker >= 0 {
			bodyEnd = bodyStart + nextMarker
		}
		body := area[bodyStart:bodyEnd]
		for len(values) < count && len(body) > 0 {
			kind := body[0]
			body = body[1:]
			switch kind {
			case 0x07:
				if len(body) == 0 {
					body = nil
					break
				}
				length := int(body[0])
				body = body[1:]
				if length <= len(body) && length <= 4096 {
					value, typ, ok := decodeBindValue(body[:length])
					body = body[length:]
					if ok {
						values = append(values, decodedBind{typ: typ, value: value, ok: true})
					} else {
						values = append(values, decodedBind{ok: false})
					}
				} else {
					body = nil
				}
			case 0x06:
				end := 0
				for end < len(body) && body[end] >= 0x20 && body[end] < 0x7f {
					end++
				}
				raw := body[:end]
				body = body[end:]
				value, typ, ok := decodeBindValue(raw)
				if len(raw) == 0 {
					values = append(values, decodedBind{typ: "NULL", value: "NULL", ok: true})
				} else if ok {
					values = append(values, decodedBind{typ: typ, value: value, ok: true})
				} else {
					values = append(values, decodedBind{ok: false})
				}
			case 0x01:
				// Metadata/OUT record: consume no positional input value.
				body = nil
			default:
				body = nil
			}
		}
		if nextMarker < 0 {
			break
		}
		searchFrom = bodyEnd
	}
	return values
}

func decodeBindValue(raw []byte) (value, typ string, ok bool) {
	value = strings.TrimSpace(decodeOracleBindValue(raw))
	if value == "" {
		return "NULL", "NULL", true
	}
	if !plausibleBindValue(value) {
		return "", "", false
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return value, "NUMBER", true
	}
	return value, "STRING", true
}

func decodeOracleBindValue(raw []byte) string {
	if len(raw) >= 2 && raw[1] == 0 {
		units := make([]uint16, 0, len(raw)/2)
		for i := 0; i+1 < len(raw); i += 2 {
			units = append(units, binary.LittleEndian.Uint16(raw[i:i+2]))
		}
		return string(utf16.Decode(units))
	}
	return decodeOracleText(string(raw))
}

func plausibleBindValue(value string) bool {
	if value == "" || len(value) > 512 {
		return false
	}
	for _, r := range value {
		if r < 0x20 && r != '\t' && r != '\r' && r != '\n' {
			return false
		}
	}
	return true
}
