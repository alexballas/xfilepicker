//go:build windows

package dialog

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"github.com/alexballas/refyne/v2/lang"

	"github.com/alexballas/refyne/v2"
	"github.com/alexballas/refyne/v2/storage"
	"github.com/alexballas/refyne/v2/theme"
)

var (
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalDrives      = kernel32.NewProc("GetLogicalDrives")
	procGetVolumeInformationW = kernel32.NewProc("GetVolumeInformationW")
	procGetDriveTypeW         = kernel32.NewProc("GetDriveTypeW")
	procWNetGetConnectionW    = syscall.NewLazyDLL("mpr.dll").NewProc("WNetGetConnectionW")
	procSHGetKnownFolderPath  = syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath")
	procCoTaskMemFree         = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")
)

// Drive types from GetDriveTypeW.
const (
	driveRemovable = 2
	driveFixed     = 3
	driveRemote    = 4
	driveCDROM     = 5
)

// driveType is the drive's kind. It reads no disk, so it never blocks.
func driveType(root string) uint32 {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0
	}
	t, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(p)))
	return uint32(t)
}

// networkShare is the UNC path a mapped drive ("X:") points at, such as
// \\server\share. Windows keeps it even while the share is unreachable.
func networkShare(drive string) string {
	local, err := syscall.UTF16PtrFromString(drive)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	const errorConnectionUnavail = 1201 // disconnected, but the name is filled in
	ret, _, _ := procWNetGetConnectionW.Call(uintptr(unsafe.Pointer(local)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ret != 0 && ret != errorConnectionUnavail {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func listDrives() []string {
	mask, _, err := procGetLogicalDrives.Call()
	if mask == 0 {
		fyne.LogError("Error calling GetLogicalDrives", err)
		return nil
	}

	var drives []string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) != 0 {
			drives = append(drives, string(rune('A'+i))+":")
		}
	}
	return drives
}

// volumeLabel is the drive's label ("System", "Backup"), or "" when it has
// none or cannot be read. It can block on a network or removable drive, so
// it is only called from the background probes.
func volumeLabel(root string) string {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	buf := make([]uint16, syscall.MAX_PATH+1)
	ok, _, _ := procGetVolumeInformationW.Call(uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0, 0, 0, 0)
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// Windows has no single root, so the drives are the devices.
func computerRows() []sidebarRow { return nil }

// deviceCandidates are the drives, named as Explorer names them: by label
// ("Backup (D:)"), else by kind ("Local Disk (C:)", "USB Drive (E:)"), and
// a network drive by its share ("Media (X:)"). The kind and share need no
// disk access, so a drive that does not answer (an empty card reader, an
// unreachable share) keeps a meaningful name while it is shown muted.
func deviceCandidates() []placeCandidate {
	drives := listDrives()
	out := make([]placeCandidate, 0, len(drives))
	for _, drive := range drives {
		root := drive + string(os.PathSeparator)
		kind := driveType(root)
		share := ""
		if kind == driveRemote {
			share = networkShare(drive)
		}
		out = append(out, placeCandidate{
			row: sidebarRow{kind: rowDevice, title: driveTitle(drive, kind, share, ""), icon: theme.StorageIcon(), uri: storage.NewFileURI(root)},
			probe: func(r *sidebarRow) error {
				if _, err := os.Stat(root); err != nil {
					return err
				}
				if kind != driveRemote {
					r.title = driveTitle(drive, kind, share, volumeLabel(root))
				}
				return nil
			},
		})
	}
	return out
}

// driveTitle names a drive for the sidebar the way Explorer does.
func driveTitle(drive string, kind uint32, share, label string) string {
	name := label
	if name == "" {
		switch kind {
		case driveRemote:
			// \\server\share\sub -> "sub"; Explorer's tooltip has the rest.
			name = share[strings.LastIndexAny(share, `\/`)+1:]
		case driveRemovable:
			name = lang.L("USB Drive")
		case driveCDROM:
			name = lang.L("CD Drive")
		case driveFixed:
			name = lang.L("Local Disk")
		}
	}
	if name == "" {
		return drive
	}
	return fmt.Sprintf("%s (%s)", name, drive)
}

// knownFolders are the Windows Known Folder IDs of the standard places.
var knownFolders = map[string]syscall.GUID{
	"DESKTOP":   {Data1: 0xB4BFCC3A, Data2: 0xDB2C, Data3: 0x424C, Data4: [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}},
	"DOCUMENTS": {Data1: 0xFDD39AD0, Data2: 0x238F, Data3: 0x46AF, Data4: [8]byte{0xAD, 0xB4, 0x6C, 0x85, 0x48, 0x03, 0x69, 0xC7}},
	"DOWNLOAD":  {Data1: 0x374DE290, Data2: 0x123F, Data3: 0x4565, Data4: [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B}},
	"MUSIC":     {Data1: 0x4BD8D571, Data2: 0x6D19, Data3: 0x48D3, Data4: [8]byte{0xBE, 0x97, 0x42, 0x22, 0x20, 0x08, 0x0E, 0x43}},
	"PICTURES":  {Data1: 0x33E28130, Data2: 0x4E1E, Data3: 0x4676, Data4: [8]byte{0x83, 0x5A, 0x98, 0x39, 0x5C, 0x3B, 0xC3, 0xBB}},
	"VIDEOS":    {Data1: 0x18989B1D, Data2: 0x99B5, Data3: 0x455B, Data4: [8]byte{0x84, 0x1C, 0xAB, 0x7C, 0x74, 0xE4, 0xDD, 0xFC}},
}

// userDirs are where Windows keeps the standard folders, which follows a
// move (Properties > Location) or OneDrive's folder backup
// (C:\Users\me\OneDrive\Desktop).
func userDirs(string) map[string]string {
	dirs := map[string]string{}
	for key, id := range knownFolders {
		var p *uint16
		if hr, _, _ := procSHGetKnownFolderPath.Call(uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&p))); hr != 0 {
			continue
		}
		dirs[key] = windowsString(p)
		procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	}
	return dirs
}

// windowsString copies a NUL-terminated UTF-16 string.
func windowsString(p *uint16) string {
	if p == nil {
		return ""
	}
	n := 0
	for ptr := unsafe.Pointer(p); *(*uint16)(ptr) != 0; ptr = unsafe.Add(ptr, 2) {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}
