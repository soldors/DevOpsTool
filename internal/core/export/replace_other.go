//go:build !windows

package export

import "os"

func replaceTarget(from, to string) error { return os.Rename(from, to) }
