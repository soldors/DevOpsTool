//go:build !windows

package export

import "os"

func night30OpenShared(path string) (*os.File, error) { return os.Open(path) }
