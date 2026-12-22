//go:build windows

package ocihook

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestPipeAndMappingACL(t *testing.T) {
	name := pipeNameFor(os.Getpid(), 0, "acl")
	ep, err := createPipeEndpoint(name)
	if err != nil {
		t.Fatal(err)
	}
	defer ep.close()
	sddl, err := objectSDDL(ep.handle)
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := currentUserSID()
	if !sddlHasCurrentUserOnly(sddl) || !strings.Contains(strings.ToUpper(sddl), strings.ToUpper(sid)) {
		t.Fatalf("pipe ACL not current-user only: %s", sddl)
	}
	ctrl, err := createControlPipeEndpoint(controlPipeNameFor(name))
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.close()
	sddl, err = objectSDDL(ctrl.handle)
	if err != nil {
		t.Fatal(err)
	}
	if !sddlHasCurrentUserOnly(sddl) {
		t.Fatalf("control pipe ACL not current-user only: %s", sddl)
	}
	bootName := fmt.Sprintf(`Local\OpsTool.OCIBoot.test.%d`, os.Getpid())
	boot, err := createBootRegionNamed(bootName, 0, name)
	if err != nil {
		t.Fatal(err)
	}
	defer boot.close()
	sddl, err = objectSDDL(boot.mapping)
	if err != nil {
		t.Fatal(err)
	}
	if !sddlHasCurrentUserOnly(sddl) {
		t.Fatalf("boot mapping ACL not current-user only: %s", sddl)
	}
	// A second mapping with the same target-local name must be rejected rather
	// than silently inheriting an existing object's security descriptor.
	if dup, err := createBootRegionNamed(bootName, 0, name); err == nil {
		dup.close()
		t.Fatal("duplicate boot mapping name was accepted")
	}
}
