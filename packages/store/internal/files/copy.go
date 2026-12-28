package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
)

func Copy(ctx context.Context, source *os.Root, sourceName string, dest *os.Root, destName, digest string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	input, err := OpenFile(source, sourceName)
	if err != nil {
		return 0, err
	}
	defer input.Close()

	verifySource := func(input io.Reader) (int64, error) {
		actual, size, err := measure(input, ctx.Err)
		if err != nil {
			return 0, err
		}
		if err := matchDigest(sourceName, actual, digest); err != nil {
			return 0, err
		}
		return size, ctx.Err()
	}

	// A matching destination can be reused even if its directory is read-only.
	if _, err := dest.Lstat(destName); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return 0, err
		}
		if _, err := verify(dest, destName, digest, ctx.Err); err != nil {
			return 0, err
		}
		return verifySource(input)
	}

	stage := stageName(destName)
	cloned, err := cloneFile(dest, stage, input)
	if err != nil {
		return 0, err
	}
	var size int64
	if cloned {
		size, err = verifyClone(dest, stage, verifySource)
	} else {
		err = Stage(dest, stage, func(out *os.File) error {
			var err error
			size, err = verifySource(io.TeeReader(input, out))
			return err
		})
	}
	if err != nil {
		return 0, err
	}
	defer dest.Remove(stage)
	if _, err := publish(dest, stage, destName, digest, ctx.Err); err != nil {
		return 0, err
	}
	return size, nil
}

func verifyClone(root *os.Root, name string, verify func(io.Reader) (int64, error)) (int64, error) {
	file, err := OpenFile(root, name)
	if err != nil {
		return 0, errors.Join(err, root.Remove(name))
	}
	size, err := verify(file)
	return size, finishStage(root, name, file, err)
}
