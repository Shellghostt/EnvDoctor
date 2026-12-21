package fix

import (
	"path/filepath"
	"runtime"
	"strings"
)

func OpenTarget(home string, spec TargetSpec) (Target, error) {
	if spec.Kind == "registry" {
		return openRegistry(spec)
	}
	if spec.Kind != "profile" || len(spec.Path) > 4096 {
		return nil, ErrScope
	}
	path, err := filepath.Abs(spec.Path)
	if err != nil {
		return nil, ErrScope
	}
	root, _, err := containedParent(home, path)
	if err != nil {
		return nil, err
	}
	_ = root.Close()
	return ProfileTarget{Home: home, Path: path}, nil
}

func DefaultTarget(home, profile, shell string) (Target, error) {
	if profile == "" && runtime.GOOS == "windows" {
		return openRegistry(TargetSpec{Kind: "registry", Path: `HKCU\Environment\Path`})
	}
	if profile == "" {
		switch strings.ToLower(filepath.Base(shell)) {
		case "bash":
			profile = filepath.Join(home, ".bashrc")
		case "zsh":
			profile = filepath.Join(home, ".zshrc")
		case "sh", "dash":
			profile = filepath.Join(home, ".profile")
		default:
			return nil, ErrManual
		}
	}
	return OpenTarget(home, TargetSpec{Kind: "profile", Path: profile})
}
