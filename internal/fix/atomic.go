package fix

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
)

func newID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", ErrTarget
	}
	return hex.EncodeToString(id[:]), nil
}

func atomicImage(ctx context.Context, root *os.Root, name string, before *Image, after Image, limit int, private bool) error {
	if len(after.Data) > limit {
		return ErrBounds
	}
	id, err := newID()
	if err != nil {
		return err
	}
	temp := ".envdoctor-fix-" + id + ".tmp"
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return ErrTarget
	}
	defer func() { _ = file.Close(); _ = root.Remove(temp) }()
	if err = privateFile(file); err != nil {
		return ErrTarget
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if n, e := file.Write(after.Data); e != nil || n != len(after.Data) {
		return ErrTarget
	}
	if !private {
		if err = restoreMetadata(file, after); err != nil {
			return ErrTarget
		}
	}
	if err = file.Sync(); err != nil {
		return ErrTarget
	}
	if err = file.Close(); err != nil {
		return ErrTarget
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if before != nil {
		current, e := readRootImage(ctx, root, name, limit)
		if e != nil {
			return e
		}
		if !current.Equal(*before) {
			return ErrConflict
		}
	} else {
		if _, e := root.Lstat(name); e == nil || !os.IsNotExist(e) {
			return ErrConflict
		}
	}
	if err = root.Rename(temp, name); err != nil {
		return ErrTarget
	}
	// Filesystem-specific directory sync is best effort; power-loss durability
	// beyond supporting local atomic replacement is not a product guarantee.
	if directory, e := root.Open("."); e == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}
