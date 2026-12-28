package files

import (
	"context"
	"errors"
	"os"
)

var (
	ErrDigestMismatch = errors.New("file does not match its digest")
	ErrFileChanged    = errors.New("file changed while opening")
	errUnimplemented  = errors.New("store operation is not implemented")
)

func OpenDirectory(root *os.Root, name string) (*os.Root, error) {
	return nil, errUnimplemented
}

func OpenFile(root *os.Root, name string) (*os.File, error) {
	return nil, errUnimplemented
}

func Stage(root *os.Root, name string, write func(*os.File) error) error {
	return errUnimplemented
}

func Publish(root *os.Root, stagedName, name, digest string) (bool, error) {
	return false, errUnimplemented
}

func Measure(root *os.Root, name string, check func() error) (string, int64, error) {
	return "", 0, errUnimplemented
}

func Verify(root *os.Root, name, digest string) error {
	return errUnimplemented
}

func Copy(ctx context.Context, source *os.Root, sourceName string, dest *os.Root, destName, digest string) (int64, error) {
	return 0, errUnimplemented
}

func Replace(root *os.Root, name string, write func(*os.File) error) error {
	return errUnimplemented
}
