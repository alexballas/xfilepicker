//go:build !windows

package dialog

import "io/fs"

// hasHiddenAttribute reports whether the platform marks the file as hidden
// beyond the dot-prefix convention. Only Windows has such an attribute.
func hasHiddenAttribute(fs.FileInfo) bool {
	return false
}
