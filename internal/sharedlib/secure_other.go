//go:build !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd

package sharedlib

import "os"

func secureMode() bool {
	return os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid()
}
