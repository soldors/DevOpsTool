package editor

import (
	"os"
	"sync/atomic"
	"testing"

	"github.com/soldors/winui/host"
)

func TestMain(m *testing.M) {
	os.Exit(host.RunChecks(0, func() int {
		var text atomic.Value
		text.Store("")
		UseCheckClipboard(func() string { return text.Load().(string) }, func(s string) bool { text.Store(s); return true })
		return m.Run()
	}))
}
