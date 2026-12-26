//go:build windows

package ocihook

import "testing"

func TestCompatTargetArchForMixedBitness(t *testing.T) {
	cases := []struct {
		name              string
		goarch            string
		targetWow, host64 bool
		want              targetArch
	}{
		{"amd64 host native target", "amd64", false, false, archAMD64},
		{"amd64 host wow target", "amd64", true, false, arch386},
		{"386 on 32bit OS all target 386", "386", false, false, arch386},
		{"386 on x64 host 32bit target", "386", true, true, arch386},
		{"386 on x64 host native64 target", "386", false, true, archAMD64},
	}
	for _, tc := range cases {
		if got := targetArchFor(tc.goarch, tc.targetWow, tc.host64); got != tc.want {
			t.Fatalf("%s: targetArchFor=%v want %v", tc.name, got, tc.want)
		}
	}
}
