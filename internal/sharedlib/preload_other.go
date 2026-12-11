//go:build !windows

package sharedlib

var (
	preload        func(path string) (release func(), err error)
	restrictSearch func() error
)
