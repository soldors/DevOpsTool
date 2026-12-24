//go:build !windows

package tracer

import "os"

func publishSnapshot(tmp, path string) error { return os.Link(tmp, path) }
