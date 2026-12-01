//go:build windows

package dialog

import (
	"io/fs"
	"syscall"
)

// hasHiddenAttribute reports whether Windows marks the file as hidden, which
// Explorer honours in addition to the dot-prefix convention.
func hasHiddenAttribute(info fs.FileInfo) bool {
	if info == nil {
		return false
	}
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return data.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
	}
	return false
}
