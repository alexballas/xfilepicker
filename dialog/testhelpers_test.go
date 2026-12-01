package dialog

// Helpers only the tests use.

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/alexballas/refyne/v2"
)

// generateCacheKey returns the disk cache key for path's current version.
func (m *ThumbnailManager) generateCacheKey(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	key, _ := m.cacheKey(path, info)
	return key, nil
}

// pendingCount reports how many jobs are queued or running.
func (m *ThumbnailManager) pendingCount() int {
	m.reqLock.Lock()
	defer m.reqLock.Unlock()
	return len(m.pending)
}

// usage reports the bytes and number of cached thumbnails.
func (c *thumbLRU) usage() (int64, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes, c.order.Len()
}

func loadAudioArtwork(path string) (image.Image, error) {
	candidates, err := scanAudioArtwork(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	return loadAudioArtworkFrom(path, candidates)
}

// setFiles replaces the listing with plain URIs. Their metadata is looked up
// lazily (with synchronous I/O) by entry; the dialog uses setEntries instead.
func (f *fileList) setFiles(files []fyne.URI) {
	f.entries = make(map[string]*fileEntry, len(files))
	f.showListing(files)
}

// refreshDir navigates to dir; see loadDir.
func (f *fileDialog) refreshDir(dir fyne.ListableURI) {
	if dir == nil {
		return
	}
	f.loadDir(dir, loadRequest{kind: loadNavigate})
}

// nativePath is u's path in the platform's own form ("C:\Users\..." on
// Windows, where URI paths read "C:/Users/..."), for comparing with paths
// built with filepath.
func nativePath(u fyne.URI) string {
	if u == nil {
		return ""
	}
	return filepath.FromSlash(u.Path())
}

// closeReaders is an open callback that closes what the dialog opened, so
// Windows can delete the test's temporary files afterwards.
func closeReaders(rs []fyne.URIReadCloser, _ error) {
	for _, r := range rs {
		_ = r.Close()
	}
}

// setHome points the user's home folder at dir for the test: HOME on Unix,
// USERPROFILE on Windows (what os.UserHomeDir reads there).
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
