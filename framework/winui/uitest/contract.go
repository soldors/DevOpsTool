// Package uitest provides UI invariants shared by framework and application tests.
package uitest

import (
	"fmt"
	"strings"
	"time"
)

// CheckFont checks the realized GDI font, not just its requested LOGFONT.
func CheckFont(face string, weight int32, quality byte) error {
	name := strings.ToLower(strings.TrimSpace(face))
	if name == "" || strings.Contains(name, "simsun") || strings.Contains(name, "宋体") {
		return fmt.Errorf("unexpected font face %q", face)
	}
	if (weight != 400 && weight != 700) || quality < 4 || quality > 6 {
		return fmt.Errorf("unexpected weight %d or quality %d for %s", weight, quality, face)
	}
	return nil
}

// StableHandleBaseline samples idle process-wide GDI and USER counts after
// the controls have been warmed up. Native edit initialization can outlive
// the first window. Never wait for stabilization after the measured work.
func StableHandleBaseline(count func() (int, int)) (int, int, error) {
	g, u := count()
	start := time.Now()
	stable := start
	for time.Since(start) < 3*time.Second {
		time.Sleep(25 * time.Millisecond)
		ng, nu := count()
		if ng != g || nu != u {
			g, u, stable = ng, nu, time.Now()
			continue
		}
		if g > 0 && u > 0 && time.Since(start) >= 400*time.Millisecond && time.Since(stable) >= 250*time.Millisecond {
			return g, u, nil
		}
	}
	return 0, 0, fmt.Errorf("handle baseline did not settle: GDI %d USER %d", g, u)
}
