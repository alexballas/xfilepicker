//go:build !windows && !darwin && !android && !ios && !js && !wasm

package dialog

// nativeBookmarks are the GTK bookmarks, shared by Nautilus, the GTK file
// chooser and most Linux and BSD file managers.
func nativeBookmarks(home string) []bookmark { return readGTKBookmarks(home) }

// userDirs are the folders the XDG user-dirs file names (Desktop, Downloads,
// ... possibly localised or moved).
func userDirs(home string) map[string]string { return readUserDirs(home) }
