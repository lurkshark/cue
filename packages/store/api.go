// Package store manages files relative to an open directory. Digests are
// lowercase hexadecimal SHA-256 values. Operations that require an existing
// name report a missing path with an error matching fs.ErrNotExist.
package store

import (
	"context"
	"os"

	"github.com/lurkshark/cue/packages/store/internal/files"
)

var (
	// ErrDigestMismatch identifies a file whose bytes differ from the expected digest.
	ErrDigestMismatch = files.ErrDigestMismatch
	// ErrFileChanged identifies a file or directory that was swapped while opening.
	ErrFileChanged = files.ErrFileChanged
)

// OpenDirectory opens a real subdirectory. The caller closes the returned root.
func OpenDirectory(root *os.Root, name string) (*os.Root, error) {
	return files.OpenDirectory(root, name)
}

// OpenFile opens a regular stored file for reading. The caller closes the file.
func OpenFile(root *os.Root, name string) (*os.File, error) {
	return files.OpenFile(root, name)
}

// Stage creates a new read-only file from write's output.
func Stage(root *os.Root, name string, write func(*os.File) error) error {
	return files.Stage(root, name, write)
}

// Publish gives a staged file its final name and reports whether it created
// that name. An existing file with the expected digest is accepted.
func Publish(root *os.Root, stagedName, name, digest string) (created bool, err error) {
	return files.Publish(root, stagedName, name, digest)
}

// PublishDirectory renames a staged directory and its contents in one step.
// The caller must sync the files first and serialize writers to the final name.
// An occupied name returns an error matching fs.ErrExist.
func PublishDirectory(root *os.Root, stagedName, name string) error {
	return files.PublishDirectory(root, stagedName, name)
}

// Measure returns the digest and size in bytes. A nonnil check can stop the read.
func Measure(root *os.Root, name string, check func() error) (digest string, size int64, err error) {
	return files.Measure(root, name, check)
}

// Verify compares the full file's digest with the expected digest.
func Verify(root *os.Root, name, digest string) error {
	return files.Verify(root, name, digest)
}

// Copy publishes an independent, verified copy and returns its size in bytes.
// Canceling ctx stops the copy.
func Copy(ctx context.Context, source *os.Root, sourceName string, dest *os.Root, destName, digest string) (int64, error) {
	return files.Copy(ctx, source, sourceName, dest, destName, digest)
}

// CheckReplaceable checks an existing name against Replace's file rules
// without modifying it. A missing name returns an error matching fs.ErrNotExist.
func CheckReplaceable(root *os.Root, name string) error {
	return files.CheckReplaceable(root, name)
}

// Replace atomically installs private contents from write under name.
func Replace(root *os.Root, name string, write func(*os.File) error) error {
	return files.Replace(root, name, write)
}
