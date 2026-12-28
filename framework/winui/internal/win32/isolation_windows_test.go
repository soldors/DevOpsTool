package win32_test

import (
	"os"
	"testing"

	"github.com/soldors/winui/host"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }
