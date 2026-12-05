package drives

import (
	"fmt"

	"golang.org/x/sys/windows"
)

const (
	ioctlStorageEjectMedia = 0x2D4808
	ioctlStorageLoadMedia  = 0x2D480C
)

// List returns every optical drive, with the disc in it if there is one.
func List() []Drive {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var found []Drive
	for letter := 0; letter < 26; letter++ {
		if mask&(1<<letter) == 0 {
			continue
		}
		root := fmt.Sprintf("%c:\\", 'A'+letter)
		rootPtr, _ := windows.UTF16PtrFromString(root)
		if windows.GetDriveType(rootPtr) != windows.DRIVE_CDROM {
			continue
		}
		drive := Drive{ID: fmt.Sprintf("%c:", 'A'+letter)}
		var label [windows.MAX_PATH + 1]uint16
		// Fails while the drive is empty or still reading the disc.
		if err := windows.GetVolumeInformation(rootPtr, &label[0], uint32(len(label)), nil, nil, nil, nil, 0); err == nil {
			drive.HasDisc = true
			drive.Label = windows.UTF16ToString(label[:])
			drive.Title = bluRayTitle(root)
		}
		found = append(found, drive)
	}
	return found
}

// Eject opens the tray of the drive, e.g. "E:".
func Eject(id string) error { return control(id, ioctlStorageEjectMedia) }

// CloseTray pulls the tray of the drive in. Drives that cannot (no motor, slot loaders) ignore it.
func CloseTray(id string) error { return control(id, ioctlStorageLoadMedia) }

func control(id string, code uint32) error {
	path, err := windows.UTF16PtrFromString(`\\.\` + id)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	var returned uint32
	return windows.DeviceIoControl(handle, code, nil, 0, nil, 0, &returned, nil)
}
