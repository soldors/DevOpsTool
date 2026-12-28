package uitest

import (
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/soldors/winui/gfx"
)

// Compile the example outside the module. Go's internal-package boundaries
// and module resolution must hold without any help from a parent workspace.
func TestWinUIExternalConsumer(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	mod := fmt.Sprintf(`module example.org/chart

go 1.26.0

require github.com/soldors/winui v0.0.0
replace github.com/soldors/winui => %q
`, filepath.ToSlash(root))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(root, "examples", "hello", "main_windows.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), src, 0600); err != nil {
		t.Fatal(err)
	}

	// Use the same SDK (including the Win7 patch) and architecture as this test.
	goExe := filepath.Join(runtime.GOROOT(), "bin", "go.exe")
	cmd := exec.CommandContext(t.Context(), goExe, "run", "-mod=mod", ".", "-dark")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off",
		"CGO_ENABLED=0", "GOOS=windows", "GOARCH="+runtime.GOARCH)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build/run external consumer: %v\n%s", err, out)
	}
	f, err := os.Open(filepath.Join(dir, "hello.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	theme := gfx.DefaultTheme(true)
	check := func(x, y int, want gfx.Color) {
		t.Helper()
		r, g, b, a := img.At(x, y).RGBA()
		if got := gfx.RGB(byte(r>>8), byte(g>>8), byte(b>>8)); got != want || a != 65535 {
			t.Fatalf("pixel (%d,%d) RGB=%06x alpha=%d, want opaque %06x", x, y, got, a, want)
		}
	}
	check(0, 0, theme.CardSurface)
	check(48, 79, theme.Accent)
	check(300, 20, theme.Success)
	for _, region := range []struct {
		name        string
		left, right int
	}{{"icon", 16, 32}, {"label", 40, 108}} {
		drawn := false
		for y := 10; y < 34; y++ {
			for x := region.left; x < region.right; x++ {
				if img.At(x, y) != img.At(0, 0) {
					drawn = true
					break
				}
			}
		}
		if !drawn {
			t.Errorf("external example did not render %s", region.name)
		}
	}
}
