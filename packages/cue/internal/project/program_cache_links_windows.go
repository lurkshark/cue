package project

import (
	"io/fs"
	"os"
	"syscall"

	"github.com/lurkshark/cue/packages/store"
)

func cacheFileHasHardLinks(root *os.Root, name string, _ fs.FileInfo) (bool, error) {
	file, err := store.OpenFile(root, name)
	if err != nil {
		return false, err
	}
	defer file.Close()
	var info syscall.ByHandleFileInformation
	err = syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &info)
	return info.NumberOfLinks > 1, err
}
