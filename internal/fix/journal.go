package fix

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type history struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
}
type stateStore struct {
	root *os.Root
	lock *os.File
	raw  *Image
	held bool
}

func openState(home string, write bool) (*stateStore, error) {
	parent, err := os.OpenRoot(home)
	if err != nil {
		return nil, ErrTarget
	}
	defer func() { _ = parent.Close() }()
	info, err := parent.Lstat(".envdoctor")
	if os.IsNotExist(err) {
		if !write {
			return nil, nil
		}
		if err = parent.Mkdir(".envdoctor", 0700); err != nil && !os.IsExist(err) {
			return nil, ErrTarget
		}
		info, err = parent.Lstat(".envdoctor")
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrScope
	}
	if err = rejectReparse(parent.Name(), ".envdoctor", info); err != nil {
		return nil, err
	}
	if write {
		if err = privateDirectory(filepath.Join(parent.Name(), ".envdoctor")); err != nil {
			return nil, ErrTarget
		}
	}
	root, err := parent.OpenRoot(".envdoctor")
	if err != nil {
		return nil, ErrTarget
	}
	store := &stateStore{root: root}
	dir, err := root.Open(".")
	if err != nil {
		store.close()
		return nil, ErrTarget
	}
	dirInfo, err := dir.Stat()
	if err != nil {
		_ = dir.Close()
		store.close()
		return nil, ErrTarget
	}
	meta, err := fileMetadata(dir, dirInfo)
	_ = dir.Close()
	if err != nil || !privateMetadata(meta, true) {
		store.close()
		return nil, ErrScope
	}
	if !write {
		return store, nil
	}
	if lockInfo, e := root.Lstat("fix.lock"); e == nil {
		if !lockInfo.Mode().IsRegular() || rejectReparse(root.Name(), "fix.lock", lockInfo) != nil {
			store.close()
			return nil, ErrScope
		}
	} else if !os.IsNotExist(e) {
		store.close()
		return nil, ErrTarget
	}
	lock, err := root.OpenFile("fix.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		store.close()
		return nil, ErrTarget
	}
	store.lock = lock
	opened, err := lock.Stat()
	if err != nil {
		store.close()
		return nil, ErrTarget
	}
	current, err := root.Lstat("fix.lock")
	if err != nil || !os.SameFile(opened, current) {
		store.close()
		return nil, ErrConflict
	}
	if err = privateFile(lock); err != nil {
		store.close()
		return nil, ErrTarget
	}
	if err = lockFile(lock); err != nil {
		store.close()
		return nil, err
	}
	store.held = true
	return store, nil
}

func (s *stateStore) close() {
	if s == nil {
		return
	}
	if s.lock != nil {
		if s.held {
			unlockFile(s.lock)
		}
		_ = s.lock.Close()
		s.lock = nil
		s.held = false
	}
	if s.root != nil {
		_ = s.root.Close()
		s.root = nil
	}
}

func validateRecord(r Record) bool {
	if r.Version != 1 || !validID(r.ID) || r.RuleID != "ENV003" || r.CreatedAt.IsZero() || len(r.Target.Path) > 4096 || r.Target.Path == "" || r.Target.Kind != "profile" && r.Target.Kind != "registry" {
		return false
	}
	if r.State != "prepared" && r.State != "applied" && r.State != "undo-prepared" && r.State != "undone" {
		return false
	}
	if !r.Before.Present || !r.After.Present || r.Before.Equal(r.After) || !sameMetadata(r.Before, r.After) {
		return false
	}
	limit := MaxProfile
	if r.Target.Kind == "registry" {
		limit = MaxPath
	}
	if len(r.Before.Data) > limit || len(r.After.Data) > limit {
		return false
	}
	var before, after string
	if r.Target.Kind == "profile" {
		a, b, v, e := profileSpan(r.Before.Data)
		if e != nil {
			return false
		}
		c, d, w, e := profileSpan(r.After.Data)
		if e != nil {
			return false
		}
		if !bytes.Equal(r.Before.Data[:a], r.After.Data[:c]) || !bytes.Equal(r.Before.Data[b:], r.After.Data[d:]) {
			return false
		}
		before, after = v, w
	} else {
		if r.Before.ValueType != 1 && r.Before.ValueType != 2 || r.Before.Mode != 0 || r.Before.Group != 0 || r.Before.ACL != "" {
			return false
		}
		before, after = string(r.Before.Data), string(r.After.Data)
	}
	if !validRemoval(before, after) {
		return false
	}
	return r.Digest == recordDigest(r)
}

func validRemoval(before, after string) bool {
	if len(before) > MaxPath || len(after) > MaxPath || !utf8.ValidString(before) || !utf8.ValidString(after) {
		return false
	}
	for _, v := range []string{before, after} {
		for _, r := range v {
			if r < 32 || r == 127 {
				return false
			}
		}
	}
	original := strings.Split(before, string(os.PathListSeparator))
	kept := strings.Split(after, string(os.PathListSeparator))
	if len(original) > MaxEntries || len(kept) > len(original) {
		return false
	}
	index := 0
	removed := false
	hasLiteral := false
	for _, entry := range original {
		if index < len(kept) && entry == kept[index] {
			index++
			if _, ok := literalPath(entry); ok {
				hasLiteral = true
			}
			continue
		}
		if _, ok := literalPath(entry); !ok {
			return false
		}
		removed = true
	}
	return index == len(kept) && removed && hasLiteral
}

func (s *stateStore) load(ctx context.Context) ([]Record, error) {
	if s == nil {
		return []Record{}, nil
	}
	if _, err := s.root.Lstat("fixes.log"); os.IsNotExist(err) {
		return []Record{}, nil
	} else if err != nil {
		return nil, ErrJournal
	}
	image, err := readRootImage(ctx, s.root, "fixes.log", MaxJournal)
	if err != nil {
		return nil, ErrJournal
	}
	if !privateMetadata(image, false) {
		return nil, ErrScope
	}
	var document history
	decoder := json.NewDecoder(bytes.NewReader(image.Data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&document) != nil || document.Version != 1 || document.Records == nil || len(document.Records) > MaxRecords {
		return nil, ErrJournal
	}
	canonical, err := json.Marshal(document)
	if err != nil || !bytes.Equal(bytes.TrimSpace(image.Data), canonical) {
		return nil, ErrJournal
	}
	ids := map[string]bool{}
	for _, r := range document.Records {
		if !validateRecord(r) || ids[r.ID] {
			return nil, ErrJournal
		}
		ids[r.ID] = true
	}
	s.raw = &image
	return document.Records, nil
}

func (s *stateStore) save(ctx context.Context, records []Record) error {
	if len(records) > MaxRecords {
		return ErrBounds
	}
	encodedImages := 0
	ids := map[string]bool{}
	for _, r := range records {
		if len(r.Before.Data) > MaxProfile || len(r.After.Data) > MaxProfile || len(r.Before.ACL) > 64<<10 || len(r.Target.Path) > 4096 {
			return ErrBounds
		}
		encodedImages += 4*((len(r.Before.Data)+2)/3) + 4*((len(r.After.Data)+2)/3)
		if encodedImages > MaxJournal {
			return ErrBounds
		}
		if ids[r.ID] {
			return ErrJournal
		}
		ids[r.ID] = true
	}
	for i := range records {
		records[i].Digest = recordDigest(records[i])
		if !validateRecord(records[i]) {
			return ErrJournal
		}
	}
	data, err := json.Marshal(history{Version: 1, Records: records})
	if err != nil {
		return ErrJournal
	}
	data = append(data, '\n')
	if len(data) > MaxJournal {
		return ErrBounds
	}
	if err = atomicImage(ctx, s.root, "fixes.log", s.raw, Image{Data: data}, MaxJournal, true, nil); err != nil {
		return err
	}
	image, err := readRootImage(ctx, s.root, "fixes.log", MaxJournal)
	if err != nil || !bytes.Equal(image.Data, data) {
		return ErrJournal
	}
	s.raw = &image
	return nil
}
