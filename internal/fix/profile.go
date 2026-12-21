package fix

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode/utf8"
)

var shellAssignment = regexp.MustCompile(`^[ \t]*(?:export[ \t]+)?([A-Za-z_][A-Za-z0-9_]*)='([^']*)'[ \t]*(?:#.*)?$`)
var powershellAssignment = regexp.MustCompile(`(?i)^[ \t]*\$env:([A-Z_][A-Z0-9_]*)[ \t]*=[ \t]*'((?:[^']|'')*)'[ \t]*(?:#.*)?$`)

type ProfileTarget struct {
	Home, Path    string
	beforeReplace func() error
}

func (t ProfileTarget) Spec() TargetSpec { return TargetSpec{Kind: "profile", Path: t.Path} }

// containedParent rejects links and pins the selected parent for rooted I/O.
func containedParent(home, path string) (*os.Root, string, error) {
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, "", ErrScope
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, "", ErrScope
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return nil, "", ErrScope
	}
	first := strings.Split(rel, string(os.PathSeparator))[0]
	if strings.EqualFold(first, ".envdoctor") {
		return nil, "", ErrScope
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, "", ErrTarget
	}
	parts := strings.Split(rel, string(os.PathSeparator))
	walk := ""
	for _, part := range parts {
		walk = filepath.Join(walk, part)
		info, e := root.Lstat(walk)
		if e != nil || info.Mode()&os.ModeSymlink != 0 {
			_ = root.Close()
			return nil, "", ErrScope
		}
		if e = rejectReparse(root.Name(), walk, info); e != nil {
			_ = root.Close()
			return nil, "", e
		}
	}
	parent, err := root.OpenRoot(filepath.Dir(rel))
	_ = root.Close()
	if err != nil {
		return nil, "", ErrTarget
	}
	return parent, filepath.Base(rel), nil
}

func readRootImage(ctx context.Context, root *os.Root, name string, limit int) (Image, error) {
	if ctx.Err() != nil {
		return Image{}, ctx.Err()
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return Image{}, ErrTarget
	}
	if info.Size() > int64(limit) {
		return Image{}, ErrBounds
	}
	if err = rejectReparse(root.Name(), name, info); err != nil {
		return Image{}, err
	}
	file, err := root.Open(name)
	if err != nil {
		return Image{}, ErrTarget
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return Image{}, ErrConflict
	}
	image, err := fileMetadata(file, opened)
	if err != nil {
		return Image{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return Image{}, ErrTarget
	}
	if len(data) > limit {
		return Image{}, ErrBounds
	}
	after, err := file.Stat()
	if err != nil || after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return Image{}, ErrConflict
	}
	if ctx.Err() != nil {
		return Image{}, ctx.Err()
	}
	image.Data = data
	return image, nil
}

func (t ProfileTarget) Read(ctx context.Context) (Image, error) {
	root, name, err := containedParent(t.Home, t.Path)
	if err != nil {
		return Image{}, err
	}
	defer func() { _ = root.Close() }()
	parent, err := root.Stat(".")
	if err != nil {
		return Image{}, ErrTarget
	}
	if parent.Mode().Perm()&0200 == 0 {
		return Image{}, ErrScope
	}
	image, err := readRootImage(ctx, root, name, MaxProfile)
	if err == nil && image.Mode&0200 == 0 {
		return Image{}, ErrScope
	}
	return image, err
}

// profileSpan accepts a static assignment-only profile, never a shell program.
// Every other noncomment line must also be a simple literal assignment.
func profileSpan(data []byte) (int, int, string, error) {
	if len(data) > MaxProfile {
		return 0, 0, "", ErrBounds
	}
	if bytes.Count(data, []byte("\n")) > 4096 {
		return 0, 0, "", ErrBounds
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return 0, 0, "", ErrManual
	}
	pattern := shellAssignment
	if runtime.GOOS == "windows" {
		pattern = powershellAssignment
	}
	found := false
	start, end, offset := 0, 0, 0
	value := ""
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		body := bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		trim := bytes.TrimSpace(body)
		if len(trim) == 0 || trim[0] == '#' {
			offset += len(line)
			continue
		}
		match := pattern.FindSubmatchIndex(body)
		if match == nil {
			return 0, 0, "", ErrManual
		}
		name := string(body[match[2]:match[3]])
		isPath := name == "PATH"
		if runtime.GOOS == "windows" {
			isPath = strings.EqualFold(name, "PATH")
		}
		if isPath {
			if found {
				return 0, 0, "", ErrManual
			}
			found = true
			start, end = offset+match[4], offset+match[5]
			value = string(data[start:end])
			if runtime.GOOS == "windows" {
				value = strings.ReplaceAll(value, "''", "'")
			}
		}
		offset += len(line)
	}
	if !found {
		return 0, 0, "", ErrManual
	}
	return start, end, value, nil
}

func (t ProfileTarget) Value(i Image) (string, error) { _, _, v, e := profileSpan(i.Data); return v, e }
func (t ProfileTarget) WithValue(i Image, value string) (Image, error) {
	a, b, _, err := profileSpan(i.Data)
	if err != nil {
		return Image{}, err
	}
	encoded := value
	if runtime.GOOS == "windows" {
		encoded = strings.ReplaceAll(value, "'", "''")
	} else if strings.Contains(value, "'") {
		return Image{}, ErrManual
	}
	data := make([]byte, 0, len(i.Data)+len(encoded))
	data = append(data, i.Data[:a]...)
	data = append(data, encoded...)
	data = append(data, i.Data[b:]...)
	i.Data = data
	return i, nil
}

func (t ProfileTarget) Swap(ctx context.Context, before, after Image) error {
	root, name, err := containedParent(t.Home, t.Path)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if !sameMetadata(before, after) {
		return ErrJournal
	}
	return atomicImage(ctx, root, name, &before, after, MaxProfile, false, t.beforeReplace)
}
