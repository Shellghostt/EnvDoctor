//go:build !windows

package fix

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func fileMetadata(_ *os.File, info os.FileInfo) (Image, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return Image{}, ErrScope
	}
	return Image{Present: true, Mode: uint32(info.Mode().Perm()), Group: int(stat.Gid)}, nil
}
func restoreMetadata(file *os.File, i Image) error {
	if err := file.Chown(-1, i.Group); err != nil {
		return err
	}
	return file.Chmod(os.FileMode(i.Mode))
}
func privateFile(file *os.File) error    { return file.Chmod(0600) }
func privateDirectory(path string) error { return os.Chmod(path, 0700) }

func privateMetadata(i Image, _ bool) bool { return i.Mode&0077 == 0 }
func rejectReparse(_, _ string, info os.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrScope
	}
	return nil
}
func lockFile(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return ErrBusy
	}
	if err != nil {
		return ErrTarget
	}
	return nil
}
func unlockFile(file *os.File) { _ = unix.Flock(int(file.Fd()), unix.LOCK_UN) }
