package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

func Replace(root *os.Root, name string, write func(*os.File) error) error {
	if err := checkReplaceable(root, name, true); err != nil {
		return err
	}
	stage := stageName(name)
	file, err := root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(write(file), file.Close()); err != nil {
		return errors.Join(err, root.Remove(stage))
	}
	if err := checkReplaceable(root, name, true); err != nil {
		return errors.Join(err, root.Remove(stage))
	}
	if err := root.Rename(stage, name); err != nil {
		return errors.Join(err, root.Remove(stage))
	}
	return nil
}

func CheckReplaceable(root *os.Root, name string) error {
	return checkReplaceable(root, name, false)
}

func checkReplaceable(root *os.Root, name string, allowMissing bool) error {
	info, err := regularFileInfo(root, name)
	if allowMissing && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	linked, err := hasHardLinks(root, name, info)
	if err != nil {
		return err
	}
	if linked {
		return fmt.Errorf("refusing to replace hard-linked file %q", name)
	}
	return nil
}
