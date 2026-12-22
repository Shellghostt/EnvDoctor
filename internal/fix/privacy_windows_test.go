//go:build windows

package fix

import (
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestM5HistoryHasProtectedCurrentUserAndSystemOnlyACL(t *testing.T) {
	home, target, _, _ := testProfile(t)
	m := Manager{Home: home}
	if _, err := m.Apply(t.Context(), target, planFor(t, target)); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(home, ".envdoctor"), filepath.Join(home, ".envdoctor", "fixes.log"), filepath.Join(home, ".envdoctor", "fix.lock")} {
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		flags, _, err := sd.Control()
		if err != nil || flags&windows.SE_DACL_PROTECTED == 0 {
			t.Fatal("unprotected state ACL", err)
		}
		dacl, _, err := sd.DACL()
		if err != nil || dacl == nil || dacl.AceCount != 2 {
			t.Fatal("private state must have exactly two ACEs", err)
		}
		seenUser, seenSystem := false, false
		for n := uint32(0); n < uint32(dacl.AceCount); n++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, n, &ace); err != nil {
				t.Fatal(err)
			}
			const fileAllAccess = windows.STANDARD_RIGHTS_REQUIRED | windows.SYNCHRONIZE | 0x1ff
			if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&windows.INHERITED_ACE != 0 || ace.Mask != fileAllAccess {
				t.Fatal("unexpected private state ACE type, flags or rights")
			}
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			switch {
			case sid.Equals(user.User.Sid):
				seenUser = true
			case sid.IsWellKnown(windows.WinLocalSystemSid):
				seenSystem = true
			default:
				t.Fatal("unexpected principal in private state ACL")
			}
		}
		if !seenUser || !seenSystem {
			t.Fatal("private state must allow the current user and SYSTEM")
		}
	}
}
