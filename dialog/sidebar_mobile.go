//go:build android || ios || wasm || js

package dialog

// Mobile and web apps reach files through their own storage and the
// platform's pickers, so the sidebar has no devices.

func computerRows() []sidebarRow { return nil }

func deviceCandidates() []placeCandidate { return nil }

// Mobile and browser platforms have no file manager bookmarks or standard
// folder settings to read.
func nativeBookmarks(string) []bookmark { return nil }
func userDirs(string) map[string]string { return nil }
