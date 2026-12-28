package files

import (
	"errors"
	"os"
)

func PublishDirectory(root *os.Root, stagedName, name string) error {
	return errors.New("directory publishing not implemented")
}

func CheckReplaceable(root *os.Root, name string) error {
	return errors.New("file check not implemented")
}
