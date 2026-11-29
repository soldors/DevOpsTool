package datatransfer

import "golang.org/x/text/encoding/simplifiedchinese"

func gb18030Bytes(s string) ([]byte, error) {
	return simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(s))
}
