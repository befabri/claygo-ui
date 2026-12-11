//go:build !unix

package runtime

import "os"

func openNonBlocking(file string) (*os.File, error) {
	return os.Open(file)
}
