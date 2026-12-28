package files

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

func Stage(root *os.Root, name string, write func(*os.File) error) error {
	file, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return err
	}
	return finishStage(root, name, file, write(file))
}

func finishStage(root *os.Root, name string, file *os.File, err error) error {
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

func Publish(root *os.Root, stagedName, name, digest string) (bool, error) {
	return publish(root, stagedName, name, digest, nil)
}

func publish(root *os.Root, stagedName, name, digest string, check func() error) (bool, error) {
	if _, err := regularFileInfo(root, stagedName); err != nil {
		return false, err
	}
	if check != nil {
		if err := check(); err != nil {
			return false, err
		}
	}
	// Linking publishes the complete file and lets only one writer claim the name.
	switch err := root.Link(stagedName, name); {
	case errors.Is(err, fs.ErrExist):
		_, err := verify(root, name, digest, check)
		if err == nil && check != nil {
			err = check()
		}
		return false, err
	case err != nil:
		return false, err
	}
	err := syncDirectory(root, parentPath(name))
	if err == nil && check != nil {
		err = check()
	}
	if err != nil {
		return false, errors.Join(err, root.Remove(name))
	}
	return true, nil
}

func syncDirectory(root *os.Root, name string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func parentPath(name string) string {
	dir, _ := filepath.Split(name)
	if dir == "" {
		return "."
	}
	return dir
}

func stageName(name string) string {
	dir, _ := filepath.Split(name)
	return dir + "stage-" + rand.Text()
}
