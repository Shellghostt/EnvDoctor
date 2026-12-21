//go:build windows

package fix

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/sys/windows/registry"
)

type registryTarget struct{ keyPath string }

func openRegistry(spec TargetSpec) (Target, error) {
	if spec.Path != `HKCU\Environment\Path` {
		return nil, ErrScope
	}
	return registryTarget{keyPath: `Environment`}, nil
}
func (t registryTarget) Spec() TargetSpec {
	return TargetSpec{Kind: "registry", Path: `HKCU\` + t.keyPath + `\Path`}
}
func registryBytes(value string) []byte {
	words := utf16.Encode([]rune(value))
	out := make([]byte, (len(words)+1)*2)
	for n, w := range words {
		binary.LittleEndian.PutUint16(out[2*n:], w)
	}
	return out
}
func (t registryTarget) Read(ctx context.Context) (Image, error) {
	if ctx.Err() != nil {
		return Image{}, ctx.Err()
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, t.keyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return Image{}, nil
	}
	if err != nil {
		return Image{}, ErrTarget
	}
	defer func() { _ = key.Close() }()
	n, kind, err := key.GetValue("Path", nil)
	if errors.Is(err, registry.ErrNotExist) {
		return Image{}, nil
	}
	if err != nil {
		return Image{}, ErrTarget
	}
	if kind != registry.SZ && kind != registry.EXPAND_SZ {
		return Image{}, ErrManual
	}
	if n < 2 || n > MaxPath*2+2 || n%2 != 0 {
		return Image{}, ErrBounds
	}
	data := make([]byte, n)
	count, kindAfter, err := key.GetValue("Path", data)
	if err != nil || count != n || kindAfter != kind {
		return Image{}, ErrConflict
	}
	words := make([]uint16, n/2)
	for p := range words {
		words[p] = binary.LittleEndian.Uint16(data[p*2:])
	}
	if words[len(words)-1] != 0 {
		return Image{}, ErrManual
	}
	value := string(utf16.Decode(words[:len(words)-1]))
	if strings.ContainsRune(value, 0) || !bytes.Equal(registryBytes(value), data) {
		return Image{}, ErrManual
	}
	if len(value) > MaxPath {
		return Image{}, ErrBounds
	}
	return Image{Present: true, Data: []byte(value), ValueType: kind}, ctx.Err()
}
func (t registryTarget) Value(i Image) (string, error) {
	if !i.Present {
		return "", nil
	}
	if i.ValueType != registry.SZ && i.ValueType != registry.EXPAND_SZ || !utf8.Valid(i.Data) {
		return "", ErrJournal
	}
	return string(i.Data), nil
}
func (t registryTarget) WithValue(i Image, value string) (Image, error) {
	if !i.Present || len(value) > MaxPath || strings.ContainsRune(value, 0) {
		return Image{}, ErrBounds
	}
	i.Data = []byte(value)
	return i, nil
}
func (t registryTarget) Swap(ctx context.Context, before, after Image) error {
	if !before.Present || !after.Present || !sameMetadata(before, after) {
		return ErrJournal
	}
	current, err := t.Read(ctx)
	if err != nil {
		return err
	}
	if !current.Equal(before) {
		return ErrConflict
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, t.keyPath, registry.SET_VALUE)
	if err != nil {
		return ErrTarget
	}
	defer func() { _ = key.Close() }()
	if after.ValueType == registry.EXPAND_SZ {
		err = key.SetExpandStringValue("Path", string(after.Data))
	} else {
		err = key.SetStringValue("Path", string(after.Data))
	}
	if err != nil {
		return ErrTarget
	}
	return nil
}
