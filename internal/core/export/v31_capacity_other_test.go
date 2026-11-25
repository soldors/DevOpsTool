//go:build !windows

package export

import "os"

func v31PressureRead(path string) ([]byte, error) {
	return os.ReadFile(path)
}
