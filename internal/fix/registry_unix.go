//go:build !windows

package fix

func openRegistry(TargetSpec) (Target, error) { return nil, ErrScope }
