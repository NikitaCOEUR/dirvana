package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// maxFileSize is far above any real config, and below what would fill the
// memory
const maxFileSize = 10 << 20

var errNotAFile = errors.New("it is not a regular file")

// readFile reads a config file. A repository can hold a link to anything:
// /dev/zero never ends, and a pipe waits for ever.
func readFile(path string) ([]byte, error) {
	// Without waiting for the other end of a pipe
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, errNotAFile)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("%s: it is larger than %d MB", path, maxFileSize>>20)
	}
	return data, nil
}
