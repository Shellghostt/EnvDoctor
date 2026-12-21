//go:build windows

package fix

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func fileMetadata(file *os.File, info os.FileInfo) (Image, error) {
	sd, err := windows.GetSecurityInfo(windows.Handle(file.Fd()), windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return Image{}, ErrTarget
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return Image{}, ErrTarget
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return Image{}, ErrTarget
	}
	if owner.String() != user.User.Sid.String() && (!windows.GetCurrentProcessToken().IsElevated() || !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid)) {
		return Image{}, ErrScope
	}
	return Image{Present: true, Mode: uint32(info.Mode().Perm()), ACL: sd.String()}, nil
}

func restoreMetadata(file *os.File, i Image) error {
	sd, err := windows.SecurityDescriptorFromString(i.ACL)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	flags := windows.SECURITY_INFORMATION(windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
	if control&windows.SE_DACL_PROTECTED != 0 {
		flags = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	if err = windows.SetNamedSecurityInfo(file.Name(), windows.SE_FILE_OBJECT, flags, owner, nil, dacl, nil); err != nil {
		return err
	}
	return file.Chmod(os.FileMode(i.Mode))
}

func protectPath(path string, directory bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	inherit := ""
	if directory {
		inherit = "OICI"
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;" + inherit + ";FA;;;SY)(A;" + inherit + ";FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}
func privateFile(file *os.File) error    { return protectPath(file.Name(), false) }
func privateDirectory(path string) error { return protectPath(path, true) }

func privateMetadata(i Image, directory bool) bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	inherit := ""
	if directory {
		inherit = "OICI"
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;" + inherit + ";FA;;;SY)(A;" + inherit + ";FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return false
	}
	start := strings.Index(i.ACL, "D:")
	if start < 0 {
		return false
	}
	actual := i.ACL[start:]
	aceStart := strings.Index(actual, "(")
	if aceStart < 0 {
		return false
	}
	// Windows may retain the informational auto-inherited/requested flags even
	// after protecting a DACL. Require protection and exactly our two ACEs.
	flags := strings.ReplaceAll(strings.ReplaceAll(actual[2:aceStart], "AI", ""), "AR", "")
	return flags == "P" && "D:P"+actual[aceStart:] == sd.String()
}
func rejectReparse(parent, name string, info os.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrScope
	}
	path, err := windows.UTF16PtrFromString(filepath.Join(parent, name))
	if err != nil {
		return ErrScope
	}
	attrs, err := windows.GetFileAttributes(path)
	if err != nil {
		return ErrTarget
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrScope
	}
	return nil
}
func lockFile(file *os.File) error {
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return ErrBusy
	}
	if err != nil {
		return ErrTarget
	}
	return nil
}
func unlockFile(file *os.File) {
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &windows.Overlapped{})
}
