//go:build windows && !cgo

package dialog

// Without cgo the Quick Access pins cannot be read.
func nativeBookmarks(string) []bookmark { return nil }
