//go:build windows

package fix

import (
	"path/filepath"
	"strings"
	"testing"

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
		sddl := sd.String()
		if strings.Count(sddl, "(") != 2 || !strings.Contains(sddl, ";;;SY)") || !strings.Contains(sddl, ";;;"+user.User.Sid.String()+")") {
			t.Fatal("unexpected principals in private state ACL")
		}
	}
}
