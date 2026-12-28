package files

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
)

var ErrDigestMismatch = errors.New("file does not match its digest")

func Measure(root *os.Root, name string, check func() error) (string, int64, error) {
	file, err := OpenFile(root, name)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	return measure(file, check)
}

func Verify(root *os.Root, name, digest string) error {
	_, err := verify(root, name, digest, nil)
	return err
}

func verify(root *os.Root, name, digest string, check func() error) (int64, error) {
	actual, size, err := Measure(root, name, check)
	if err != nil {
		return 0, err
	}
	return size, matchDigest(name, actual, digest)
}

func matchDigest(name, actual, expected string) error {
	if actual != expected {
		return fmt.Errorf("%q: %w", name, ErrDigestMismatch)
	}
	return nil
}

func measure(input io.Reader, check func() error) (string, int64, error) {
	hash := sha256.New()
	var buffer [32 << 10]byte
	var size int64
	for {
		if check != nil {
			if err := check(); err != nil {
				return "", 0, err
			}
		}
		n, err := input.Read(buffer[:])
		hash.Write(buffer[:n])
		size += int64(n)
		switch err {
		case nil:
			continue
		case io.EOF:
			return fmt.Sprintf("%x", hash.Sum(nil)), size, nil
		default:
			return "", 0, err
		}
	}
}
