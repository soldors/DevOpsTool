// Command releasecheck rejects build outputs that Windows would run below
// medium integrity, independent of the display language of icacls.
package main

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func checkLabel(path string) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.LABEL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := sd.SACL()
	if err == windows.ERROR_OBJECT_NOT_FOUND {
		return nil
	} // No explicit label defaults to medium.
	if err != nil || acl == nil {
		return err
	}
	const mandatoryLabel = 0x11
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceType != mandatoryLabel {
			continue
		}
		// SYSTEM_MANDATORY_LABEL_ACE has the same header, mask and inline SID.
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !sid.IsValid() || sid.SubAuthorityCount() != 1 {
			return fmt.Errorf("invalid integrity label")
		}
		if sid.SubAuthority(0) < 0x2000 {
			return fmt.Errorf("low integrity (%s), use scripts/build.ps1 -Release from a trusted checkout", sid.String())
		}
	}
	return nil
}

func main() {
	for _, path := range os.Args[1:] {
		if err := checkLabel(path); err != nil {
			fmt.Fprintf(os.Stderr, "Output check failed for %s: %v\n", path, err)
			os.Exit(1)
		}
	}
}
