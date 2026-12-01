//go:build darwin && !ios && !cgo

package dialog

import (
	"path/filepath"
	"strings"
)

// Without cgo (cross-compiled tools, vet) Finder's favorites cannot be read.
func nativeBookmarks(string) []bookmark { return nil }
func userDirs(string) map[string]string { return nil }

// packageExtensions are common package kinds, for builds without cgo where
// Launch Services cannot be asked.
var packageExtensions = map[string]bool{
	".app": true, ".bundle": true, ".framework": true, ".plugin": true, ".kext": true,
	".photoslibrary": true, ".musiclibrary": true, ".tvlibrary": true, ".imovielibrary": true,
	".fcpbundle": true, ".logicx": true, ".band": true, ".pkg": true, ".mpkg": true,
	".rtfd": true, ".pages": true, ".numbers": true, ".key": true, ".xcodeproj": true,
	".xcworkspace": true, ".playground": true, ".scptd": true, ".prefpane": true,
	".sparsebundle": true, ".xcarchive": true, ".appex": true, ".xpc": true,
}

// isPackageDir reports whether the folder is a package by its extension.
func isPackageDir(_, name string) bool {
	return packageExtensions[strings.ToLower(filepath.Ext(name))]
}
