package sharedlib

import (
	"os"

	"golang.org/x/sys/unix"
)

// atSecure is AT_SECURE, which the kernel sets for setuid, setgid and file
// capability programs, as glibc reads it to ignore LD_LIBRARY_PATH.
const atSecure = 23

func secureMode() bool {
	auxv, err := unix.Auxv()
	if err != nil {
		return os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid()
	}
	return secureFromAuxv(auxv)
}

func secureFromAuxv(auxv [][2]uintptr) bool {
	for _, entry := range auxv {
		if entry[0] == atSecure {
			return entry[1] != 0
		}
	}
	return os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid()
}
