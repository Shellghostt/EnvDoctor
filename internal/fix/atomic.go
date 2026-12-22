package fix

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
)

type stageKey struct{}
type stageIdentity struct{ ID, Direction string }

func newID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", ErrTarget
	}
	return hex.EncodeToString(id[:]), nil
}

func atomicImage(ctx context.Context, root *os.Root, name string, before *Image, after Image, limit int, private bool, beforeReplace func() error) error {
	if len(after.Data) > limit {
		return ErrBounds
	}
	id, err := newID()
	if err != nil {
		return err
	}
	temp := ".envdoctor-fix-" + id + ".tmp"
	owned := private
	if private {
		temp = ".fixes.log.stage"
	} else if step, ok := ctx.Value(stageKey{}).(stageIdentity); ok && validID(step.ID) && (step.Direction == "apply" || step.Direction == "undo") {
		temp = ".envdoctor-fix-" + step.ID + "-" + step.Direction + ".tmp"
		owned = true
	}
	if owned {
		if _, e := root.Lstat(temp); e == nil {
			old, e := readRootImage(ctx, root, temp, limit)
			if e != nil {
				return e
			}
			if private {
				if !privateMetadata(old, false) {
					return ErrScope
				}
			} else {
				prefix := len(old.Data) <= len(after.Data) && bytes.Equal(old.Data, after.Data[:len(old.Data)])
				if !prefix || !privateMetadata(old, false) && (!bytes.Equal(old.Data, after.Data) || !sameMetadata(old, after)) {
					return ErrConflict
				}
			}
			if e = root.Remove(temp); e != nil {
				return ErrTarget
			}
		} else if !os.IsNotExist(e) {
			return ErrTarget
		}
	}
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
	if err = file.Sync(); err != nil {
		return ErrTarget
	}
	if beforeReplace != nil {
		if err = beforeReplace(); err != nil {
			return err
		}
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
