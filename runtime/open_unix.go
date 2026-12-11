//go:build unix

package runtime

import (
	"os"
	"syscall"
)

// openNonBlocking opens file for reading without waiting for a writer, as
// opening a fifo otherwise would.
func openNonBlocking(file string) (*os.File, error) {
	return os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
