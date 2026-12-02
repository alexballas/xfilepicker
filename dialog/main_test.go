package dialog

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	// List folders and look up the sidebar's locations inline, so tests can
	// assert on them right after a navigation or Show. Tests of the
	// asynchronous paths replace startAsync themselves.
	startAsync = func(fn func()) { fn() }
	startSidebarProbe = func(fn func()) { fn() }
	// Folder changes are checked by calling checkFolder, not on a timer.
	folderWatchInterval = 0

	// Keep the thumbnail disk cache out of the user's real cache folder
	// (os.UserCacheDir honours XDG_CACHE_HOME on Linux and the BSDs).
	cache, err := os.MkdirTemp("", "xfilepicker-test-cache-")
	if err == nil {
		_ = os.Setenv("XDG_CACHE_HOME", cache)
	}
	code := m.Run()
	if cache != "" {
		_ = os.RemoveAll(cache)
	}
	os.Exit(code)
}
