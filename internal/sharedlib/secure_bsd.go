//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package sharedlib

import "golang.org/x/sys/unix"

func secureMode() bool { return unix.Issetugid() }
