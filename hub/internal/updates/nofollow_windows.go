//go:build windows

package updates

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// Windows has no O_NOFOLLOW: refuseLink and pinDir do its job for the
// update helper, which runs as LocalSystem and reads the Hub's update
// folder (writable by NT SERVICE\PosternHub).
const noFollow = 0

func rootOwned(os.FileInfo) bool { return false }

// refuseLink fails when path is a symlink, junction or other reparse point.
func refuseLink(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return nil // the open that follows reports it
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("%s is a link; the update helper doesn't follow links", path)
	}
	return nil
}

// pinDir opens the folder path so that it can't be renamed, deleted or
// replaced by a junction while the helper works in it, and refuses it if it
// is a link already. The returned func lets go of it.
func pinDir(path string) (func(), error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// FILE_LIST_DIRECTORY: a handle with attribute access only doesn't take
	// part in sharing, and then the missing FILE_SHARE_DELETE wouldn't hold.
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("%s is not a plain folder; the update helper doesn't follow links", path)
	}
	return func() { windows.CloseHandle(h) }, nil
}
