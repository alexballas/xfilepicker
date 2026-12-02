//go:build !android && !ios && (!flatpak || windows || wasm || js)

package dialog

func fileOpenOSOverride(_ *fileDialog) bool {
	return false
}
