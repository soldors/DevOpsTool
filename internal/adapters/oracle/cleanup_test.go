package oracle

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestTraceLostAcknowledgement(t *testing.T) {
	for _, offline := range []bool{true, false} {
		enabled, submitted := false, false
		state := func(ctx context.Context) (string, string, error) {
			if submitted && offline {
				return "", "", io.EOF
			}
			if enabled {
				return "ENABLED", "", nil
			}
			return "DISABLED", "", nil
		}
		exec := func(ctx context.Context, on bool) error {
			enabled = on
			submitted = true
			if on {
				return io.EOF
			}
			return nil
		}
		err := runSessionTrace(context.Background(), context.Background(), state, exec, func(string) { t.Fatal("false ready") })
		if err == nil || enabled != offline || strings.Contains(err.Error(), "SESSION_TRACE_DISABLE") != offline {
			t.Fatal(err, enabled)
		}
	}
}
