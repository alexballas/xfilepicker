//go:build android || ios || js || wasm

package dialog

// Mobile and browser platforms have no file manager bookmarks or standard
// folder settings to read.
func nativeBookmarks(string) []bookmark { return nil }
func userDirs(string) map[string]string { return nil }
