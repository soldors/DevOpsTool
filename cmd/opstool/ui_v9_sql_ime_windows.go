package main

import "unicode/utf16"

// decodeIMEText validates the UTF-16 units returned by IMM before applying them
// to a draft. A literal U+FFFD is valid input.
func decodeIMEText(units []uint16) string {
	end := len(units)
	for i := 0; i < end; i++ {
		u := units[i]
		switch {
		case u == 0:
			return string(utf16.Decode(units[:i]))
		case u >= 0xD800 && u <= 0xDBFF:
			if i+1 == end || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
				return ""
			}
			i++
		case u >= 0xDC00 && u <= 0xDFFF:
			return ""
		}
	}
	return string(utf16.Decode(units))
}
