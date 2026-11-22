//go:build !windows

package ssh

import "os"

func commitNewFile(from, to string) error {
	// The caller removes the temporary name after the destination is linked.
	return os.Link(from, to)
}
