package result

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

func FuzzNight30C55Numeric(f *testing.F) {
	for _, seed := range [][3]string{
		{"9007199254740993", "9007199254740992", "0.10000000000000001"},
		{"-0", "0.00", "-0e100"},
		{"1e" + strings.Repeat("9", 1000), "9.9e" + strings.Repeat("9", 1000), "-1e-1000"},
		{"NaN", "Inf", "0x10"},
		{"1.2.3", "", "1p4"},
	} {
		f.Add(seed[0], seed[1], seed[2])
	}
	f.Fuzz(func(t *testing.T, a, b, c string) {
		if len(a)+len(b)+len(c) > 2048 {
			t.Skip()
		}
		cells := []core.Cell{{Value: a, Text: a}, {Value: b, Text: b}, {Value: c, Text: c}}
		for _, x := range cells {
			for _, y := range cells {
				xy := CompareCells(x, y, "numeric")
				if xy != -CompareCells(y, x, "numeric") {
					t.Fatalf("antisymmetry failed for %q/%q", x.Text, y.Text)
				}
				for _, z := range cells {
					if xy <= 0 && CompareCells(y, z, "numeric") <= 0 && CompareCells(x, z, "numeric") > 0 {
						t.Fatalf("transitivity failed for %q/%q/%q", x.Text, y.Text, z.Text)
					}
				}
			}
		}
	})
}
