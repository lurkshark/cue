package files

import (
	"io/fs"
	"os"
	"syscall"
)

const readOnlyFlags = os.O_RDONLY

func hasHardLinks(root *os.Root, name string, _ fs.FileInfo) (bool, error) {
	file, err := OpenFile(root, name)
	if err != nil {
		return false, err
	}
	defer file.Close()
	var info syscall.ByHandleFileInformation
	err = syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &info)
	return info.NumberOfLinks > 1, err
}
