package sqlident

import "golang.org/x/text/encoding/simplifiedchinese"

func simplifiedchineseBytes(s string) ([]byte, error) {
	return simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(s))
}
