// Package uitest provides UI invariants shared by framework and application tests.
package uitest

import (
	"fmt"
	"strings"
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
